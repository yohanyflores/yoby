package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

const fwdIP = "172.23.0.2"

// fakeBridge es un puente arrancado en el contenedor falso.
type fakeBridge struct {
	pid       int
	args      []string
	port      uint16
	bind      string
	listening bool
}

// fakeTransport es el transporte de `forward` sin red.
type fakeTransport struct {
	mu       sync.Mutex
	starts   []netip.Addr
	paused   int
	stopped  bool
	startErr error
	done     chan struct{}
}

func (t *fakeTransport) Start(_ context.Context, ip netip.Addr) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.starts = append(t.starts, ip)
	return t.startErr
}
func (t *fakeTransport) Pause()                { t.mu.Lock(); t.paused++; t.mu.Unlock() }
func (t *fakeTransport) Done() <-chan struct{} { return t.done }
func (t *fakeTransport) Stop()                 { t.mu.Lock(); t.stopped = true; t.mu.Unlock() }

// fakeListener ocupa un puerto local sin red.
type fakeListener struct {
	port   uint16
	closed chan struct{}
	once   sync.Once
}

func (l *fakeListener) Accept() (net.Conn, error) { <-l.closed; return nil, net.ErrClosed }
func (l *fakeListener) Close() error              { l.once.Do(func() { close(l.closed) }); return nil }
func (l *fakeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(l.port)}
}

// portsFixture es un workspace listo con un contenedor falso que entiende
// las órdenes de forward, un transporte falso y un reloj por pasos.
type portsFixture struct {
	sf   *sendFixture
	deps forwardDeps

	mu        sync.Mutex
	container local.ContainerInfo
	// gone hace que el contenedor no aparezca.
	gone    bool
	apps    []interaction.Listener
	socat   bool
	bridges []*fakeBridge
	nextPID int
	// bindFails hace que un puente arrancado no quede escuchando.
	bindFails bool
	// cut hace que las órdenes en el contenedor fallen como un corte; stopCuts
	// cuenta cuántas detenciones fallan así.
	cut      bool
	stopCuts int
	execs    [][]string
	stops    [][]int

	busyLocal map[uint16]bool
	taken     []uint16

	transport *fakeTransport
	waiting   chan time.Duration
	tick      chan time.Time

	events []ForwardEvent
	ready  *ForwardResult
}

func newPortsFixture(t *testing.T) *portsFixture {
	t.Helper()
	sf := newSendFixture(t)
	f := &portsFixture{sf: sf, socat: true, nextPID: 100, busyLocal: map[uint16]bool{},
		transport: &fakeTransport{}, waiting: make(chan time.Duration), tick: make(chan time.Time)}
	f.container = inboxContainer(sf.fx.wsDir)
	f.container.Networks = map[string]string{testProject + "_default": fwdIP, "otra": "10.9.0.4"}
	sf.deps.open.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.gone {
			return nil, nil
		}
		return []local.ContainerInfo{f.container}, nil
	}
	sf.deps.open.dockerExec = f.exec
	f.deps = forwardDeps{
		open:   sf.deps.open,
		getenv: sf.deps.getenv,
		listen: func(p uint16) (net.Listener, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.busyLocal[p] {
				return nil, errors.New("address already in use")
			}
			f.busyLocal[p] = true
			f.taken = append(f.taken, p)
			return &fakeListener{port: p, closed: make(chan struct{})}, nil
		},
		newTransport: func(targetPort, []uint16, []uint16, []net.Listener) (forwardTransport, error) {
			return f.transport, nil
		},
		after: func(d time.Duration) <-chan time.Time {
			if d < time.Second {
				ch := make(chan time.Time, 1)
				ch <- time.Time{}
				return ch
			}
			f.waiting <- d
			return f.tick
		},
	}
	return f
}

// procAddr escribe una dirección como en /proc/net/tcp*.
func procAddr(a netip.Addr, port uint16) string {
	b := a.AsSlice()
	var s strings.Builder
	for w := 0; w < len(b); w += 4 {
		fmt.Fprintf(&s, "%02X%02X%02X%02X", b[w+3], b[w+2], b[w+1], b[w])
	}
	return fmt.Sprintf("%s:%04X", s.String(), port)
}

func (f *portsFixture) observeOutput() string {
	var tcp, tcp6, bridges strings.Builder
	tcp.WriteString("  sl  local_address rem_address   st\n")
	tcp6.WriteString("  sl  local_address rem_address   st\n")
	line := func(l interaction.Listener) {
		out := &tcp
		if l.Addr.Is6() {
			out = &tcp6
		}
		fmt.Fprintf(out, "   0: %s %s 0A 00000000:00000000\n", procAddr(l.Addr, l.Port), procAddr(netip.IPv4Unspecified(), 0))
	}
	for _, l := range f.apps {
		line(l)
	}
	// Una conexión establecida no es una escucha.
	fmt.Fprintf(&tcp, "   9: %s %s 01 00000000:00000000\n", procAddr(netip.MustParseAddr("127.0.0.1"), 5173), procAddr(netip.MustParseAddr("127.0.0.1"), 50000))
	for _, b := range f.bridges {
		if b.listening {
			line(interaction.Listener{Addr: netip.MustParseAddr(b.bind), Port: b.port})
		}
		fmt.Fprintf(&bridges, "%d %d %s\n", b.pid, b.pid, strings.Join(b.args, " "))
		// El hijo de una conexión: misma línea de comandos, otro PID.
		fmt.Fprintf(&bridges, "%d %d %s\n", b.pid+1000, b.pid, strings.Join(b.args, " "))
	}
	socat := "no"
	if f.socat {
		socat = "yes"
	}
	return "@@yoby tcp\n" + tcp.String() + "@@yoby tcp6\n" + tcp6.String() + "@@yoby bridges\n" + bridges.String() + "@@yoby socat " + socat + "\n"
}

var (
	observeScriptArg = interaction.ObserveArgs()[2]
	startScriptArg   = interaction.StartBridgeArgs(1, netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("127.0.0.1"))[2]
	stopScriptArg    = interaction.StopBridgesArgs(nil)[2]
)

func (f *portsFixture) exec(_ context.Context, container, user, _ string, _ map[string]string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execs = append(f.execs, append([]string{container, user}, args...))
	if user != workspace.ContainerRemoteUser || container != f.container.ID {
		return "", fmt.Errorf("orden en %s como %s", container, user)
	}
	cut := NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target: se cortó")
	if len(args) < 3 || args[0] != "sh" || args[1] != "-c" {
		return "", fmt.Errorf("orden inesperada %q", args)
	}
	switch args[2] {
	case observeScriptArg:
		if f.cut {
			return "", cut
		}
		return f.observeOutput(), nil
	case startScriptArg:
		if f.cut {
			return "", cut
		}
		if !f.socat {
			return "", &local.CommandError{Op: "docker exec", ExitCode: interaction.ExitNoSocat}
		}
		socat := args[4:]
		listen := strings.TrimPrefix(socat[1], "TCP-LISTEN:")
		portText, opts, _ := strings.Cut(listen, ",")
		port, _ := strconv.Atoi(portText)
		bind := strings.TrimPrefix(strings.Split(opts, ",")[0], "bind=")
		f.nextPID++
		f.bridges = append(f.bridges, &fakeBridge{pid: f.nextPID, args: slices.Clone(socat), port: uint16(port), bind: bind, listening: !f.bindFails})
		return strconv.Itoa(f.nextPID) + "\n", nil
	case stopScriptArg:
		if f.cut || f.stopCuts > 0 {
			f.stopCuts--
			return "", cut
		}
		var pids []int
		for _, a := range args[4:] {
			p, _ := strconv.Atoi(a)
			pids = append(pids, p)
		}
		f.stops = append(f.stops, pids)
		f.bridges = slices.DeleteFunc(f.bridges, func(b *fakeBridge) bool { return slices.Contains(pids, b.pid) })
		return "", nil
	}
	return "", fmt.Errorf("guion inesperado %q", args[2])
}

func (f *portsFixture) setApps(ls ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apps = nil
	for _, l := range ls {
		f.apps = append(f.apps, interaction.Listener{Addr: netip.MustParseAddrPort(l).Addr(), Port: netip.MustParseAddrPort(l).Port()})
	}
}

// addOrphan deja un puente de un forward anterior en el contenedor.
func (f *portsFixture) addOrphan(port uint16, target string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextPID++
	args := interaction.SocatArgs(port, netip.MustParseAddr(fwdIP), netip.MustParseAddr(target))
	f.bridges = append(f.bridges, &fakeBridge{pid: f.nextPID, args: args, port: port, bind: fwdIP, listening: true})
	return f.nextPID
}

func (f *portsFixture) bridgeTargets() map[uint16]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[uint16]string{}
	for _, b := range f.bridges {
		out[b.port] = b.args[2]
	}
	return out
}

func (f *portsFixture) eventCodes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, e := range f.events {
		out = append(out, e.Code)
	}
	return out
}

// running es un forward en curso.
type running struct {
	f      *portsFixture
	cancel context.CancelFunc
	done   chan error
}

// start corre forward hasta que falla o queda en la primera espera de la
// observación (listo y reenviando).
func (f *portsFixture) start(t *testing.T, opts ForwardOptions) (*running, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{f: f, cancel: cancel, done: make(chan error, 1)}
	go func() {
		r.done <- forwardAt(ctx, f.sf.fx.catalogDir, f.sf.fx.localFile, opts, f.deps,
			func(res ForwardResult) { f.mu.Lock(); f.ready = &res; f.mu.Unlock() },
			func(e ForwardEvent) { f.mu.Lock(); f.events = append(f.events, e); f.mu.Unlock() })
	}()
	select {
	case d := <-f.waiting:
		if d != forwardInterval {
			t.Fatalf("primera espera %v, esperaba %v", d, forwardInterval)
		}
		return r, nil
	case err := <-r.done:
		cancel()
		return nil, err
	case <-time.After(10 * time.Second):
		t.Fatal("forward no quedó listo")
	}
	return nil, nil
}

// step deja pasar la espera actual y devuelve la siguiente.
func (r *running) step(t *testing.T) time.Duration {
	t.Helper()
	select {
	case r.f.tick <- time.Time{}:
	case err := <-r.done:
		t.Fatalf("forward terminó: %v", err)
	}
	select {
	case d := <-r.f.waiting:
		return d
	case err := <-r.done:
		t.Fatalf("forward terminó: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("forward no volvió a esperar")
	}
	return 0
}

// stop simula Ctrl+C y espera el final.
func (r *running) stop(t *testing.T) error {
	t.Helper()
	r.cancel()
	select {
	case err := <-r.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("forward no terminó")
	}
	return nil
}

func TestForwardWorkspace(t *testing.T) {
	t.Run("sin workspace", func(t *testing.T) {
		f := newPortsFixture(t)
		_, err := f.start(t, ForwardOptions{Ports: []string{"8000"}})
		requireCode(t, err, "workspace.not_specified", CategoryGeneral)
	})
	t.Run("YOBY_WORKSPACE", func(t *testing.T) {
		f := newPortsFixture(t)
		f.sf.env["YOBY_WORKSPACE"] = "api-fix"
		f.setApps("0.0.0.0:8000")
		r, err := f.start(t, ForwardOptions{Ports: []string{"8000"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if f.ready == nil || f.ready.Workspace != "api-fix" {
			t.Fatalf("listo = %+v", f.ready)
		}
	})
	t.Run("puerto inválido, antes del catálogo", func(t *testing.T) {
		f := newPortsFixture(t)
		for _, p := range []string{"70000", "abc", "0", "5173:"} {
			_, err := f.start(t, ForwardOptions{Workspace: "no-existe", Ports: []string{p}})
			requireCode(t, err, "forward.invalid_port", CategoryUsage)
		}
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix"})
		requireCode(t, err, "forward.invalid_port", CategoryUsage)
	})
}

func TestForwardTodasLasInterfaces(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("0.0.0.0:8000", "[::]:9000")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000", "9000"}})
	if err != nil {
		t.Fatal(err)
	}
	// Listo con la correspondencia, sin puentes, y el transporte hacia la IP
	// de la red del proyecto (no la de la otra red).
	want := ForwardResult{Workspace: "api-fix", Ports: []ForwardedPort{{Port: 8000, Local: 8000}, {Port: 9000, Local: 9000}}}
	if f.ready == nil || !slices.Equal(f.ready.Ports, want.Ports) {
		t.Fatalf("listo = %+v", f.ready)
	}
	if !slices.Equal(f.transport.starts, []netip.Addr{netip.MustParseAddr(fwdIP)}) {
		t.Fatalf("transporte: %v", f.transport.starts)
	}
	if len(f.bridges) != 0 {
		t.Fatalf("no hacía falta un puente: %+v", f.bridges)
	}
	if err := r.stop(t); err != nil {
		t.Fatal(err)
	}
	if !f.transport.stopped {
		t.Fatal("el transporte no se detuvo")
	}
}

func TestForwardPuenteLocalhost(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("127.0.0.1:5173", "0.0.0.0:8000")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173", "8000", "3000", "9000"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.bridgeTargets(); got[5173] != "TCP:127.0.0.1:5173" || len(got) != 1 {
		t.Fatalf("puentes = %v", got)
	}
	if !f.ready.Ports[0].Bridge || f.ready.Ports[1].Bridge {
		t.Fatalf("listo = %+v", f.ready)
	}
	codes := f.eventCodes()
	if !slices.Contains(codes, "forward.not_listening") || !slices.Contains(codes, "forward.bridge") {
		t.Fatalf("avisos = %v", codes)
	}
	// 9000 en otra dirección: se avisa y no se arranca nada.
	f.setApps("127.0.0.1:5173", "0.0.0.0:8000", "127.0.0.2:9000")
	r.step(t)
	if !slices.Contains(f.eventCodes(), "forward.unreachable_address") {
		t.Fatalf("avisos = %v", f.eventCodes())
	}
	// Un aviso por cambio, no uno por vuelta.
	n := len(f.eventCodes())
	r.step(t)
	if len(f.eventCodes()) != n {
		t.Fatalf("avisos repetidos: %v", f.eventCodes())
	}
	pid := f.bridges[0].pid
	if err := r.stop(t); err != nil {
		t.Fatal(err)
	}
	if len(f.bridges) != 0 || !slices.Equal(f.stops[len(f.stops)-1], []int{pid}) {
		t.Fatalf("al terminar quedan %+v (detenidos %v)", f.bridges, f.stops)
	}
}

// Al empezar, sin estado previo: un puente huérfano en la IP del contenedor
// junto a la app en [::1]. Se descuenta, la app cuenta como solo localhost,
// el huérfano se detiene y se arranca uno hacia [::1].
func TestForwardHuerfanoAlEmpezar(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("[::1]:5173")
	orphan := f.addOrphan(5173, "127.0.0.1")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(f.stops, func(p []int) bool { return slices.Contains(p, orphan) }) {
		t.Fatalf("el huérfano no se detuvo: %v", f.stops)
	}
	if got := f.bridgeTargets(); got[5173] != "TCP6:[::1]:5173" {
		t.Fatalf("puentes = %v", got)
	}
	_ = r.stop(t)
}

func TestForwardFallasAlEmpezar(t *testing.T) {
	t.Run("puente que no queda escuchando", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		f.bindFails = true
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		requireCode(t, err, "forward.bridge_unavailable", CategoryGeneral)
		if f.ready != nil || len(f.transport.starts) != 0 {
			t.Fatalf("listo = %+v, transporte = %v", f.ready, f.transport.starts)
		}
		// El puente que no quedó escuchando también se detiene.
		if len(f.bridges) != 0 {
			t.Fatalf("quedó %+v", f.bridges)
		}
	})
	t.Run("ssh que termina antes de confirmar", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("0.0.0.0:8000")
		f.transport.startErr = NewError(CategoryGeneral, "target.ssh_failed", "falló el reenvío de puertos: Permission denied")
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000", "8001"}})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if f.ready != nil {
			t.Fatalf("no debía avisar listo: %+v", f.ready)
		}
	})
	t.Run("sin socat al empezar", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		f.socat = false
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		e := requireCode(t, err, "forward.bridge_unavailable", CategoryGeneral)
		if !strings.Contains(e.Message, "yoby experience upgrade api-fix`") {
			t.Fatalf("mensaje = %q", e.Message)
		}
		if f.ready != nil || len(f.transport.starts) != 0 {
			t.Fatal("no debía reenviar")
		}
	})
	t.Run("contenedor ausente", func(t *testing.T) {
		f := newPortsFixture(t)
		f.gone = true
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		requireCode(t, err, "workspace.not_running", CategoryGeneral)
		if len(f.execs) != 0 {
			t.Fatalf("ejecutó %q", f.execs)
		}
	})
	t.Run("contenedor no listo", func(t *testing.T) {
		f := newPortsFixture(t)
		f.container.Health = "starting"
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		requireCode(t, err, "workspace.not_running", CategoryGeneral)
	})
	t.Run("contenedor sin IP", func(t *testing.T) {
		f := newPortsFixture(t)
		f.container.Networks = nil
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		requireCode(t, err, "workspace.not_running", CategoryGeneral)
	})
	t.Run("contenedor de otra raíz", func(t *testing.T) {
		f := newPortsFixture(t)
		f.container.Mounts[0].Source = "/otra/raiz/repositories"
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		requireCode(t, err, "workspace.foreign_container", CategoryGeneral)
		if len(f.execs) != 0 {
			t.Fatalf("ejecutó %q", f.execs)
		}
	})
}

func TestForwardPuertosLocales(t *testing.T) {
	t.Run("ocupado y cambiado", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("0.0.0.0:5173")
		f.busyLocal[5173] = true
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		if err != nil {
			t.Fatal(err)
		}
		if p := f.ready.Ports[0]; p.Local != 5174 || !p.Changed {
			t.Fatalf("listo = %+v", f.ready)
		}
		if !slices.Contains(f.eventCodes(), "forward.port_changed") {
			t.Fatalf("avisos = %v", f.eventCodes())
		}
		_ = r.stop(t)
	})
	t.Run("indicado y ocupado: sin conectarse", func(t *testing.T) {
		f := newPortsFixture(t)
		f.busyLocal[15173] = true
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173:15173"}})
		requireCode(t, err, "forward.port_busy", CategoryGeneral)
		if len(f.execs) != 0 {
			t.Fatalf("se conectó: %q", f.execs)
		}
	})
}

func TestForwardExclusion(t *testing.T) {
	t.Run("ocupado al empezar", func(t *testing.T) {
		f := newPortsFixture(t)
		release, err := f.deps.open.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		requireCode(t, err, "workspace.busy", CategoryGeneral)
		if len(f.execs) != 0 {
			t.Fatalf("ejecutó %q", f.execs)
		}
	})
	t.Run("suelta mientras reenvía y observa; espera si otro la tiene", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("0.0.0.0:8000")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"3000"}})
		if err != nil {
			t.Fatal(err)
		}
		// Mientras reenvía, otro comando toma la exclusión.
		release, err := f.deps.open.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatalf("forward retiene la exclusión: %v", err)
		}
		// La app aparece en localhost: hace falta un puente, y la exclusión
		// está tomada: se espera.
		f.setApps("127.0.0.1:3000")
		r.step(t)
		if len(f.bridgeTargets()) != 0 {
			t.Fatal("arrancó un puente sin la exclusión")
		}
		release()
		r.step(t)
		if f.bridgeTargets()[3000] != "TCP:127.0.0.1:3000" {
			t.Fatalf("puentes = %v", f.bridgeTargets())
		}
		// Y la vuelve a soltar.
		release, err = f.deps.open.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatalf("forward retiene la exclusión después del puente: %v", err)
		}
		release()
		_ = r.stop(t)
	})
}

func TestForwardCambiosConTransporteVivo(t *testing.T) {
	f := newPortsFixture(t)
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000", "3000"}})
	if err != nil {
		t.Fatal(err)
	}
	// La app de 3000 arranca después, en localhost, entre varios reenvíos.
	f.setApps("0.0.0.0:8000", "127.0.0.1:3000")
	r.step(t)
	if got := f.bridgeTargets(); got[3000] != "TCP:127.0.0.1:3000" || len(got) != 1 {
		t.Fatalf("puentes = %v", got)
	}
	// Vuelve en [::1]: se cambia el puente.
	f.setApps("0.0.0.0:8000", "[::1]:3000")
	r.step(t)
	if got := f.bridgeTargets(); got[3000] != "TCP6:[::1]:3000" || len(got) != 1 {
		t.Fatalf("puentes = %v", got)
	}
	// Recreado con otra IP, sin ningún fallo de conexión: el transporte va a
	// la IP nueva y el puente se rearma allí.
	f.mu.Lock()
	f.container.ID = "cid-nuevo"
	f.container.Networks = map[string]string{testProject + "_default": "172.23.0.9"}
	f.bridges = nil
	f.mu.Unlock()
	r.step(t)
	if got := f.transport.starts; len(got) != 2 || got[1] != netip.MustParseAddr("172.23.0.9") {
		t.Fatalf("transporte: %v", got)
	}
	f.mu.Lock()
	b := f.bridges
	f.mu.Unlock()
	if len(b) != 1 || b[0].bind != "172.23.0.9" {
		t.Fatalf("puente no rearmado en la IP nueva: %+v", b)
	}
	if !slices.Contains(f.eventCodes(), "forward.container_changed") {
		t.Fatalf("avisos = %v", f.eventCodes())
	}
	// La app deja de escuchar: se quita el puente.
	f.setApps("0.0.0.0:8000")
	r.step(t)
	if len(f.bridgeTargets()) != 0 {
		t.Fatalf("puentes = %v", f.bridgeTargets())
	}
	_ = r.stop(t)
}

func TestForwardSinSocatDespues(t *testing.T) {
	f := newPortsFixture(t)
	f.socat = false
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"3000"}})
	if err != nil {
		t.Fatal(err)
	}
	f.setApps("127.0.0.1:3000")
	r.step(t)
	var msg string
	for _, e := range f.events {
		if e.Code == "forward.bridge_unavailable" {
			msg = e.Message
		}
	}
	if !strings.Contains(msg, "yoby experience upgrade api-fix`") {
		t.Fatalf("avisos = %+v", f.events)
	}
	// Sigue corriendo.
	r.step(t)
	if err := r.stop(t); err != nil {
		t.Fatal(err)
	}
}

func TestForwardCorte(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("127.0.0.1:5173")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	if err != nil {
		t.Fatal(err)
	}
	locals := slices.Clone(f.ready.Ports)
	f.mu.Lock()
	f.cut = true
	f.mu.Unlock()
	// La observación falla: se espera 1 s, 2 s, 4 s… mientras el corte
	// sigue, y durante el corte no se manda nada a la IP anterior.
	if d := r.step(t); d != time.Second {
		t.Fatalf("primera espera %v", d)
	}
	if f.transport.paused == 0 {
		t.Fatal("el transporte siguió mandando a la IP anterior")
	}
	if d := r.step(t); d != 2*time.Second {
		t.Fatalf("segunda espera %v", d)
	}
	// Un intento con la exclusión tomada por otro comando cuenta como fallido.
	f.mu.Lock()
	f.cut = false
	f.mu.Unlock()
	release, err := f.deps.open.localTarget().LockWorkspace(testProject)
	if err != nil {
		t.Fatal(err)
	}
	if d := r.step(t); d != 4*time.Second {
		t.Fatalf("tercera espera %v", d)
	}
	release()
	// Y uno con el contenedor ausente.
	f.mu.Lock()
	f.gone = true
	f.mu.Unlock()
	if d := r.step(t); d != 8*time.Second {
		t.Fatalf("cuarta espera %v", d)
	}
	f.mu.Lock()
	f.gone = false
	f.mu.Unlock()
	for i := 0; i < 3; i++ {
		// El tope de la espera es 30 s.
		if d := r.step(t); d == forwardInterval {
			break
		} else if d > forwardBackoffMax {
			t.Fatalf("espera %v sobre el tope", d)
		}
	}
	if !slices.Contains(f.eventCodes(), "forward.reconnected") {
		t.Fatalf("avisos = %v", f.eventCodes())
	}
	// Los mismos puertos locales: el transporte se reanuda con la misma IP.
	if last := f.transport.starts[len(f.transport.starts)-1]; last != netip.MustParseAddr(fwdIP) {
		t.Fatalf("transporte: %v", f.transport.starts)
	}
	if f.bridgeTargets()[5173] != "TCP:127.0.0.1:5173" {
		t.Fatalf("puentes = %v", f.bridgeTargets())
	}
	if !slices.Equal(locals, f.ready.Ports) || len(f.taken) != 1 {
		t.Fatalf("cambiaron los puertos locales: %v, %v", f.ready.Ports, f.taken)
	}
	_ = r.stop(t)
}

func TestForwardSenal(t *testing.T) {
	t.Run("la limpieza va por la conexión abierta", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if len(f.bridges) != 0 || len(f.stops) != 1 {
			t.Fatalf("quedan %+v", f.bridges)
		}
	})
	t.Run("la orden falla por la conexión: conexión nueva", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.stopCuts = 1
		f.mu.Unlock()
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if len(f.bridges) != 0 {
			t.Fatalf("quedan %+v", f.bridges)
		}
		if slices.Contains(f.eventCodes(), "forward.cleanup_failed") {
			t.Fatalf("avisos = %v", f.eventCodes())
		}
	})
	t.Run("otro contenedor con el mismo proyecto: no se toca", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.stopCuts = 1
		f.container.ID = "cid-otro"
		f.mu.Unlock()
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if len(f.stops) != 0 {
			t.Fatalf("detuvo en otro contenedor: %v", f.stops)
		}
	})
	t.Run("el target no responde: aviso y código 0", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.stopCuts = 2
		f.mu.Unlock()
		if err := r.stop(t); err != nil {
			t.Fatalf("debía terminar sin error: %v", err)
		}
		if !slices.Contains(f.eventCodes(), "forward.cleanup_failed") {
			t.Fatalf("avisos = %v", f.eventCodes())
		}
	})
}

func TestForwardList(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("0.0.0.0:8000", "127.0.0.1:5173", "127.0.0.2:9000", "127.0.0.11:39623", fwdIP+":7000")
	f.addOrphan(5173, "127.0.0.1")
	// Con otro comando en curso: no toma la exclusión.
	release, err := f.deps.open.localTarget().LockWorkspace(testProject)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	res, err := forwardListAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, "api-fix", f.deps)
	if err != nil {
		t.Fatal(err)
	}
	want := []ListenedPort{
		{Port: 5173, Scope: "localhost", Reachable: true},
		{Port: 7000, Scope: "container", Reachable: true},
		{Port: 8000, Scope: "all", Reachable: true},
		{Port: 9000, Scope: "other"},
	}
	if res.Workspace != "api-fix" || !slices.Equal(res.Ports, want) {
		t.Fatalf("listado = %+v", res)
	}
	for _, e := range f.execs {
		if e[4] != observeScriptArg {
			t.Fatalf("--list ejecutó %q", e)
		}
	}
	text := res.Text()
	for _, s := range []string{"todas las interfaces", "solo localhost", "otra dirección"} {
		if !strings.Contains(text, s) {
			t.Fatalf("texto sin %q:\n%s", s, text)
		}
	}
	f.sf.env["YOBY_WORKSPACE"] = ""
	_, err = forwardListAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, "", f.deps)
	requireCode(t, err, "workspace.not_specified", CategoryGeneral)
}

// remote pasa el fixture al workspace api-remoto de un target remoto, con el
// protocolo por tuberías hacia un servidor que usa el mismo contenedor
// falso. Devuelve cuántas conexiones se abrieron y la última.
func (f *portsFixture) remote(t *testing.T) (dials *int, last **remoteTarget) {
	t.Helper()
	inbox := remoteSendFixture(t, f.sf)
	srvWs := inbox[:len(inbox)-len("/inbox")]
	f.container = inboxContainer(srvWs)
	f.container.Labels[workspace.LabelComposeProject] = "yoby-1000-api-remoto"
	f.container.Labels[workspace.LabelWorkspace] = "api-remoto"
	f.container.Networks = map[string]string{"yoby-1000-api-remoto_default": fwdIP}
	find := f.deps.open.dockerFindContainers
	f.sf.deps.open.dockerFindContainers = find
	n := 0
	var rt *remoteTarget
	orig := remoteDial
	remoteDial = func(ctx context.Context, r target.Resolved) (*remoteTarget, error) {
		n++
		port, err := orig(ctx, r)
		rt = port
		return port, err
	}
	return &n, &rt
}

func TestForwardRemoto(t *testing.T) {
	t.Run("ocupado al empezar", func(t *testing.T) {
		f := newPortsFixture(t)
		f.remote(t)
		release, err := f.deps.open.localTarget().LockWorkspace("yoby-1000-api-remoto")
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = f.start(t, ForwardOptions{Workspace: "api-remoto", Ports: []string{"8000"}})
		requireCode(t, err, "workspace.busy", CategoryGeneral)
	})
	t.Run("sin socat: la sugerencia lleva el target", func(t *testing.T) {
		f := newPortsFixture(t)
		f.remote(t)
		f.setApps("127.0.0.1:5173")
		f.socat = false
		_, err := f.start(t, ForwardOptions{Workspace: "api-remoto", Ports: []string{"5173"}})
		e := requireCode(t, err, "forward.bridge_unavailable", CategoryGeneral)
		if !strings.Contains(e.Message, "yoby experience upgrade api-remoto --target remoto`") {
			t.Fatalf("mensaje = %q", e.Message)
		}
	})
	t.Run("Ctrl+C con la conexión del protocolo caída", func(t *testing.T) {
		f := newPortsFixture(t)
		dials, last := f.remote(t)
		f.setApps("127.0.0.1:5173")
		r, err := f.start(t, ForwardOptions{Workspace: "api-remoto", Ports: []string{"5173"}})
		if err != nil {
			t.Fatal(err)
		}
		if f.bridgeTargets()[5173] != "TCP:127.0.0.1:5173" {
			t.Fatalf("puentes = %v", f.bridgeTargets())
		}
		// El ssh del protocolo recibió la señal y terminó (255).
		_ = (*last).Close()
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if *dials != 2 || len(f.bridges) != 0 {
			t.Fatalf("conexiones %d, quedan %+v", *dials, f.bridges)
		}
	})
}

// shRunner ejecuta como ssh un guion de sh fijo.
type shRunner struct{ script string }

func (r shRunner) Run(context.Context, []string, io.Reader) (remote.Result, error) {
	return remote.Result{}, errors.New("no se usa")
}

func (r shRunner) Start(_ context.Context, _ []string) (remote.Proc, error) {
	return remote.StartProc(exec.Command("sh", "-c", r.script))
}

func freeLoopbackPort(t *testing.T) uint16 {
	t.Helper()
	ln, err := local.ListenLoopback(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return netip.MustParseAddrPort(ln.Addr().String()).Port()
}

func listenLoopback(t *testing.T, port uint16) net.Listener {
	t.Helper()
	ln, err := local.ListenLoopback(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return ln
}

func TestForwardSSHTransport(t *testing.T) {
	ip := netip.MustParseAddr(fwdIP)
	shortAfter := func(d time.Duration) <-chan time.Time {
		if d == forwardReadyTimeout {
			return time.After(300 * time.Millisecond)
		}
		return time.After(5 * time.Millisecond)
	}
	t.Run("listo cuando escuchan los dos", func(t *testing.T) {
		a, b := freeLoopbackPort(t), freeLoopbackPort(t)
		listenLoopback(t, a)
		listenLoopback(t, b)
		tr := &sshTransport{runner: shRunner{"sleep 30"}, alias: "srv", ports: []uint16{5173, 8000}, locals: []uint16{a, b}, after: shortAfter}
		defer tr.Stop()
		if err := tr.Start(context.Background(), ip); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("el segundo no confirma: sin listo", func(t *testing.T) {
		a, b := freeLoopbackPort(t), freeLoopbackPort(t)
		listenLoopback(t, a)
		tr := &sshTransport{runner: shRunner{"sleep 30"}, alias: "srv", ports: []uint16{5173, 8000}, locals: []uint16{a, b}, after: shortAfter}
		defer tr.Stop()
		err := tr.Start(context.Background(), ip)
		e := requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !strings.Contains(e.Message, strconv.Itoa(int(b))) {
			t.Fatalf("mensaje = %q", e.Message)
		}
	})
	t.Run("ssh termina antes de confirmar", func(t *testing.T) {
		a := freeLoopbackPort(t)
		tr := &sshTransport{runner: shRunner{"echo 'Permission denied (publickey).' >&2; exit 255"}, alias: "srv",
			ports: []uint16{5173}, locals: []uint16{a}, after: func(time.Duration) <-chan time.Time { return make(chan time.Time) }}
		defer tr.Stop()
		err := tr.Start(context.Background(), ip)
		e := requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !strings.Contains(e.Message, "Permission denied") || !strings.Contains(e.Message, "255") {
			t.Fatalf("mensaje = %q", e.Message)
		}
	})
	t.Run("otro proceso tomó el puerto local", func(t *testing.T) {
		a := freeLoopbackPort(t)
		fwd, err := remote.StartPortForward(shRunner{"exit 255"}, "srv", []remote.PortForward{{Local: a, Host: ip, Port: 5173}})
		if err != nil {
			t.Fatal(err)
		}
		<-fwd.Done()
		tr := &sshTransport{alias: "srv", ports: []uint16{5173}, locals: []uint16{a}}
		// Sin nadie en el puerto, es el fallo de ssh.
		requireCode(t, tr.failure(fwd), "target.ssh_failed", CategoryGeneral)
		listenLoopback(t, a)
		requireCode(t, tr.failure(fwd), "forward.port_busy", CategoryGeneral)
	})
}

func TestForwardLocalIndicadoNoCambia(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("0.0.0.0:8000")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000:18000"}})
	if err != nil {
		t.Fatal(err)
	}
	if p := f.ready.Ports[0]; p.Local != 18000 || p.Changed {
		t.Fatalf("listo = %+v", f.ready)
	}
	if slices.Contains(f.eventCodes(), "forward.port_changed") {
		t.Fatalf("avisos = %v", f.eventCodes())
	}
	_ = r.stop(t)
}
