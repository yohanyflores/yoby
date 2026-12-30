package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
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
	// records son los reenvíos vivos que ve el fixture; stopped y opened,
	// lo que se detuvo y se abrió.
	records map[uint16]local.ForwardRecord
	stopped []int
	opened  []string

	mu        sync.Mutex
	container local.ContainerInfo
	// services son los contenedores de los servicios.
	services []local.ContainerInfo
	// hangFind hace que la búsqueda del contenedor no conteste hasta que se
	// cancele su contexto; finding avisa que llegó ahí.
	hangFind bool
	finding  chan struct{}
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
	// stopFails cuenta, por PID, cuántas detenciones más fallan.
	stopFails map[int]int
	// silent hace que las órdenes en el contenedor no contesten hasta que
	// se cancele su contexto, como una conexión sin EOF.
	silent bool
	// onStart corre (sin el candado) después de cada arranque de un puente.
	onStart func()
	// observeCut hace que solo la observación falle como un corte.
	observeCut bool
	cancelRun  context.CancelFunc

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
	f.finding = make(chan struct{}, 10)
	sf.deps.open.dockerFindContainers = func(ctx context.Context, _ map[string]string) ([]local.ContainerInfo, error) {
		f.mu.Lock()
		if f.hangFind {
			f.mu.Unlock()
			f.finding <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		defer f.mu.Unlock()
		if f.gone {
			return nil, nil
		}
		return append([]local.ContainerInfo{f.container}, f.services...), nil
	}
	sf.deps.open.services.volumes = func(context.Context, string) ([]local.VolumeInfo, error) { return nil, nil }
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
		tickTimeout: forwardTickTimeout,
		listRecords: func(string, string) map[uint16]local.ForwardRecord { return f.records },
		stopForward: func(r local.ForwardRecord) error { f.stopped = append(f.stopped, r.PID); return nil },
		openURL:     func(_ context.Context, u string) error { f.opened = append(f.opened, u); return nil },
		pid:         4242,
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

func (f *portsFixture) exec(ctx context.Context, container, user, _ string, _ map[string]string, args ...string) (string, error) {
	f.mu.Lock()
	if f.silent {
		f.mu.Unlock()
		<-ctx.Done()
		return "", ctx.Err()
	}
	out, err := f.execLocked(container, user, args...)
	hook := f.onStart
	f.mu.Unlock()
	if hook != nil && len(args) > 2 && args[2] == startScriptArg && err == nil {
		hook()
	}
	return out, err
}

func (f *portsFixture) execLocked(container, user string, args ...string) (string, error) {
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
		if f.cut || f.observeCut {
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
		// Pares <PID> <línea de comandos>: como el guion, solo detiene si la
		// línea coincide, y falla si alguno no muere.
		var pids []int
		failed := false
		for i := 4; i+1 < len(args); i += 2 {
			p, _ := strconv.Atoi(args[i])
			pids = append(pids, p)
			k := slices.IndexFunc(f.bridges, func(b *fakeBridge) bool { return b.pid == p })
			if k < 0 || strings.Join(f.bridges[k].args, " ") != args[i+1] {
				continue
			}
			if f.stopFails[p] > 0 {
				f.stopFails[p]--
				failed = true
				continue
			}
			f.bridges = slices.Delete(f.bridges, k, k+1)
		}
		f.stops = append(f.stops, pids)
		if failed {
			return "", &local.CommandError{Op: "docker exec", ExitCode: 1, Output: "no se pudo detener el puente"}
		}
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
	f.mu.Lock()
	f.cancelRun = cancel
	f.mu.Unlock()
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
	runtime := t.TempDir()
	f.sf.env["XDG_RUNTIME_DIR"] = runtime
	f.setApps("127.0.0.1:5173")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	if err != nil {
		t.Fatal(err)
	}
	locals := slices.Clone(f.ready.Ports)
	// El registro dice el estado: listo, reintentando durante el corte y
	// listo otra vez al reconectar (ADR-0044).
	state := func() string {
		data, err := os.ReadFile(filepath.Join(runtime, "yoby", "forwards", "api-fix", "5173.json"))
		if err != nil {
			return "sin registro: " + err.Error()
		}
		var rec local.ForwardRecord
		if json.Unmarshal(data, &rec) != nil {
			return "roto"
		}
		return rec.State
	}
	if s := state(); s != local.ForwardReady {
		t.Fatalf("estado al arrancar = %q", s)
	}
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
	if s := state(); s != local.ForwardRetrying {
		t.Fatalf("estado durante el corte = %q", s)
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
	if s := state(); s != local.ForwardReady {
		t.Fatalf("estado al reconectar = %q", s)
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
	// Reenvíos vivos: el 5173 listo, y el 3000, que ya no escucha,
	// reintentando.
	f.records = map[uint16]local.ForwardRecord{
		5173: {Port: 5173, Local: 5174, PID: 7, State: local.ForwardReady},
		3000: {Port: 3000, Local: 3000, PID: 8, State: local.ForwardRetrying},
	}
	res, err := forwardListAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, "api-fix", f.deps)
	if err != nil {
		t.Fatal(err)
	}
	def := PortConfig{OnAppear: "notify"}
	want := []ListenedPort{
		{Port: 3000, Scope: "none", Config: def, Forward: &LiveForward{Port: 3000, Local: 3000, PID: 8, State: "retrying"}},
		{Port: 5173, Scope: "localhost", Listening: true, Reachable: true, Config: def, Forward: &LiveForward{Port: 5173, Local: 5174, PID: 7, State: "ready"}},
		{Port: 7000, Scope: "container", Listening: true, Reachable: true, Config: def},
		{Port: 8000, Scope: "all", Listening: true, Reachable: true, Config: def},
		{Port: 9000, Scope: "other", Listening: true, Config: def},
	}
	if res.Workspace != "api-fix" || !reflect.DeepEqual(res.Ports, want) {
		t.Fatalf("listado = %+v", res)
	}
	if st := []string{res.Ports[0].Status(), res.Ports[1].Status(), res.Ports[2].Status()}; !slices.Equal(st, []string{PortStatusRetrying, PortStatusOK, PortStatusIdle}) {
		t.Fatalf("estados = %v", st)
	}
	if (ListenedPort{Forward: &LiveForward{State: "ready"}}).Status() != PortStatusNoApp {
		t.Fatal("reenviado sin aplicación detrás no es amarillo")
	}
	if (ListenedPort{Config: PortConfig{Declared: true}}).Status() != PortStatusDown {
		t.Fatal("definido sin reenviar no es rojo")
	}
	if (ListenedPort{Listening: true, Reachable: true}).Status() != PortStatusIdle {
		t.Fatal("escuchando sin definir ni reenviar tiene color")
	}
	if (ListenedPort{Listening: true, Forward: &LiveForward{State: "ready"}}).Status() != PortStatusBroken {
		t.Fatal("reenviado a donde forward no llega no es rojo")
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

// listenSSH es un ssh falso que abre cada -L en 127.0.0.1, como el real, y
// los suelta al terminar. Con only, abre solo esos puertos y sigue vivo.
type listenSSH struct {
	mu     sync.Mutex
	starts [][]string
	procs  []*listenProc
	only   map[uint16]bool
}

type listenProc struct {
	r      *io.PipeReader
	w      *io.PipeWriter
	lns    []net.Listener
	code   int
	stderr string
	once   sync.Once
	killed atomic.Bool
}

func (s *listenSSH) Run(context.Context, []string, io.Reader) (remote.Result, error) {
	return remote.Result{}, errors.New("no se usa")
}

func (s *listenSSH) Start(_ context.Context, args []string) (remote.Proc, error) {
	s.mu.Lock()
	s.starts = append(s.starts, slices.Clone(args))
	s.mu.Unlock()
	pr, pw := io.Pipe()
	p := &listenProc{r: pr, w: pw}
	s.mu.Lock()
	s.procs = append(s.procs, p)
	s.mu.Unlock()
	for i, a := range args {
		if a != "-L" {
			continue
		}
		parts := strings.SplitN(args[i+1], ":", 3)
		l, _ := strconv.Atoi(parts[1])
		if s.only != nil && !s.only[uint16(l)] {
			continue
		}
		ln, err := net.Listen("tcp4", "127.0.0.1:"+parts[1])
		if err != nil {
			p.code, p.stderr = 255, "bind [127.0.0.1]:"+parts[1]+": Address already in use"
			p.Kill()
			return p, nil
		}
		p.lns = append(p.lns, ln)
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}()
	}
	return p, nil
}

func (s *listenSSH) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.starts) }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func (p *listenProc) Stdin() io.WriteCloser { return nopWriteCloser{io.Discard} }
func (p *listenProc) Stdout() io.Reader     { return p.r }
func (p *listenProc) Wait() (int, error)    { return p.code, nil }
func (p *listenProc) Stderr() string        { return p.stderr }
func (p *listenProc) Terminate()            { p.Kill() }

func (p *listenProc) Kill() {
	p.killed.Store(true)
	p.once.Do(func() {
		for _, ln := range p.lns {
			_ = ln.Close()
		}
		_ = p.w.Close()
	})
}

// accepts dice si 127.0.0.1:port acepta conexiones.
func accepts(port uint16) bool {
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(int(port)), time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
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
		tr := &sshTransport{runner: &listenSSH{}, alias: "srv", ports: []uint16{5173, 8000}, locals: []uint16{a, b}, after: shortAfter}
		defer tr.Stop()
		if err := tr.Start(context.Background(), ip); err != nil {
			t.Fatal(err)
		}
		if !accepts(a) || !accepts(b) {
			t.Fatal("los puertos locales no aceptan")
		}
	})
	t.Run("el segundo no confirma: sin listo", func(t *testing.T) {
		a, b := freeLoopbackPort(t), freeLoopbackPort(t)
		tr := &sshTransport{runner: &listenSSH{only: map[uint16]bool{a: true}}, alias: "srv", ports: []uint16{5173, 8000}, locals: []uint16{a, b}, after: shortAfter}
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
	t.Run("la pausa suelta los puertos y Start los retoma", func(t *testing.T) {
		// Sin destino observado (contenedor ausente, corte), el ssh termina:
		// ninguna conexión va a una IP que Docker puede haber reasignado.
		a := freeLoopbackPort(t)
		ssh := &listenSSH{}
		tr := &sshTransport{runner: ssh, alias: "srv", ports: []uint16{5173}, locals: []uint16{a}, after: shortAfter}
		defer tr.Stop()
		if err := tr.Start(context.Background(), ip); err != nil {
			t.Fatal(err)
		}
		tr.Pause()
		if accepts(a) {
			t.Fatal("en pausa, el puerto local sigue aceptando hacia la IP anterior")
		}
		if tr.Done() != nil {
			t.Fatal("en pausa no hay reenvío que esperar")
		}
		other := netip.MustParseAddr("172.23.0.9")
		if err := tr.Start(context.Background(), other); err != nil {
			t.Fatal(err)
		}
		if !accepts(a) || ssh.count() != 2 || !slices.Contains(ssh.starts[1], "127.0.0.1:"+strconv.Itoa(int(a))+":172.23.0.9:5173") {
			t.Fatalf("relanzado: %v", ssh.starts)
		}
	})
	t.Run("un Start que no confirma termina su ssh", func(t *testing.T) {
		// Si no, el ssh seguiría vivo hacia una IP que se deja de observar y
		// un puerto que escucha tarde abriría el reenvío a esa IP.
		a := freeLoopbackPort(t)
		ssh := &listenSSH{only: map[uint16]bool{}}
		tr := &sshTransport{runner: ssh, alias: "srv", ports: []uint16{5173}, locals: []uint16{a}, after: shortAfter}
		defer tr.Stop()
		requireCode(t, tr.Start(context.Background(), ip), "target.ssh_failed", CategoryGeneral)
		if !ssh.procs[0].killed.Load() || tr.fwd != nil {
			t.Fatal("el ssh que no confirmó sigue vivo")
		}
	})
	t.Run("Start atiende la señal", func(t *testing.T) {
		a := freeLoopbackPort(t)
		ssh := &listenSSH{only: map[uint16]bool{}}
		tr := &sshTransport{runner: ssh, alias: "srv", ports: []uint16{5173}, locals: []uint16{a},
			after: func(d time.Duration) <-chan time.Time {
				if d == forwardReadyTimeout {
					return make(chan time.Time)
				}
				return time.After(5 * time.Millisecond)
			}}
		defer tr.Stop()
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		if err := tr.Start(ctx, ip); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
		if !ssh.procs[0].killed.Load() {
			t.Fatal("el ssh sigue vivo")
		}
	})
	t.Run("puerto tomado durante la pausa", func(t *testing.T) {
		// Otro proceso escucha en el puerto liberado: no se lanza ssh ni se
		// da por bueno a ese proceso.
		a := freeLoopbackPort(t)
		ssh := &listenSSH{}
		tr := &sshTransport{runner: ssh, alias: "srv", ports: []uint16{5173}, locals: []uint16{a}, after: shortAfter}
		defer tr.Stop()
		if err := tr.Start(context.Background(), ip); err != nil {
			t.Fatal(err)
		}
		tr.Pause()
		listenLoopback(t, a)
		requireCode(t, tr.Start(context.Background(), ip), "forward.port_busy", CategoryGeneral)
		if ssh.count() != 1 {
			t.Fatalf("se lanzó ssh con el puerto ocupado: %v", ssh.starts)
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

func TestForwardSilencio(t *testing.T) {
	t.Run("una vuelta sin respuesta cuenta como corte", func(t *testing.T) {
		// La conexión no contesta ni da EOF: al plazo de la vuelta, corte,
		// pausa y reconexión con espera.
		f := newPortsFixture(t)
		f.deps.tickTimeout = 100 * time.Millisecond
		f.setApps("0.0.0.0:8000")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.silent = true
		f.mu.Unlock()
		if d := r.step(t); d != time.Second {
			t.Fatalf("espera %v; quería la de reconexión", d)
		}
		if !slices.Contains(f.eventCodes(), "forward.disconnected") || f.transport.paused == 0 {
			t.Fatalf("avisos = %v, pausas = %d", f.eventCodes(), f.transport.paused)
		}
		f.mu.Lock()
		f.silent = false
		f.mu.Unlock()
		if d := r.step(t); d != forwardInterval {
			t.Fatalf("espera %v después de reconectar", d)
		}
		_ = r.stop(t)
	})
	t.Run("Ctrl+C con una reconexión sin respuesta", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("0.0.0.0:8000")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.cut = true
		f.mu.Unlock()
		if d := r.step(t); d != time.Second {
			t.Fatalf("espera %v", d)
		}
		// El siguiente intento abre la sesión y no recibe respuesta.
		f.mu.Lock()
		f.cut, f.silent = false, true
		f.mu.Unlock()
		r.f.tick <- time.Time{}
		time.Sleep(50 * time.Millisecond)
		begin := time.Now()
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if time.Since(begin) > 5*time.Second {
			t.Fatal("la señal esperó a la reconexión colgada")
		}
		if slices.Contains(f.eventCodes(), "forward.reconnected") {
			t.Fatalf("avisos = %v", f.eventCodes())
		}
	})
	t.Run("Ctrl+C con una vuelta sin respuesta", func(t *testing.T) {
		f := newPortsFixture(t)
		f.setApps("0.0.0.0:8000")
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}})
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.silent = true
		f.mu.Unlock()
		r.f.tick <- time.Time{}
		time.Sleep(50 * time.Millisecond)
		begin := time.Now()
		if err := r.stop(t); err != nil {
			t.Fatal(err)
		}
		if time.Since(begin) > 5*time.Second {
			t.Fatal("la señal esperó a la vuelta colgada")
		}
		if slices.Contains(f.eventCodes(), "forward.disconnected") {
			t.Fatalf("la señal no es un corte: %v", f.eventCodes())
		}
	})
}

func TestForwardPuentePendiente(t *testing.T) {
	// La conexión se corta (también por Ctrl+C) después de que la orden de
	// arranque devolvió el PID y antes de confirmar el puente: la limpieza lo
	// detiene por una conexión nueva, y no se anuncia listo.
	t.Run("Ctrl+C sin corte", func(t *testing.T) {
		// La señal llega al recibir el PID y la conexión sigue bien: el
		// arranque termina, pero no se anuncia listo y el puente se detiene.
		f := newPortsFixture(t)
		f.setApps("127.0.0.1:5173")
		f.onStart = func() {
			f.mu.Lock()
			cancel := f.cancelRun
			f.mu.Unlock()
			cancel()
		}
		r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
		if r != nil || err != nil {
			t.Fatalf("quedó listo o falló: %v", err)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.ready != nil || len(f.bridges) != 0 {
			t.Fatalf("listo = %v, puentes = %v", f.ready, f.bridges)
		}
	})
	for _, signal := range []bool{true, false} {
		name := "corte"
		if signal {
			name = "Ctrl+C"
		}
		t.Run(name, func(t *testing.T) {
			f := newPortsFixture(t)
			f.setApps("127.0.0.1:5173")
			f.onStart = func() {
				f.mu.Lock()
				f.observeCut, f.stopCuts = true, 1
				cancel := f.cancelRun
				f.mu.Unlock()
				if signal {
					cancel()
				}
			}
			r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
			if r != nil {
				t.Fatal("quedó listo")
			}
			if signal {
				if err != nil {
					t.Fatalf("con Ctrl+C termina sin error: %v", err)
				}
			} else {
				requireCode(t, err, "target.ssh_failed", CategoryGeneral)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.ready != nil || len(f.bridges) != 0 || len(f.stops) == 0 {
				t.Fatalf("listo = %v, puentes = %v, detenciones = %v", f.ready, f.bridges, f.stops)
			}
		})
	}
}

func TestForwardPuenteAnteriorNoMuere(t *testing.T) {
	// Un puente anterior que la detención no logra terminar: no se arranca
	// otro encima ni se toma el viejo como propio.
	f := newPortsFixture(t)
	f.setApps("127.0.0.1:5173")
	old := f.addOrphan(5173, "127.0.0.1")
	f.stopFails = map[int]int{old: 99}
	_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	e := requireCode(t, err, "forward.bridge_unavailable", CategoryGeneral)
	if !strings.Contains(e.Message, "no se pudo detener el puente anterior") {
		t.Fatalf("mensaje = %q", e.Message)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bridges) != 1 || f.bridges[0].pid != old {
		t.Fatalf("puentes = %v", f.bridges)
	}
}

func TestForwardSocatDelUsuario(t *testing.T) {
	// Un socat del usuario, líder de su grupo, que escucha en localhost con
	// otro destino: es una app como cualquiera, no un puente de yoby.
	f := newPortsFixture(t)
	f.mu.Lock()
	f.nextPID++
	user := f.nextPID
	f.bridges = append(f.bridges, &fakeBridge{pid: user, port: 5173, bind: "127.0.0.1", listening: true,
		args: []string{"socat", "TCP-LISTEN:5173,bind=127.0.0.1,fork,reuseaddr", "TCP:127.0.0.1:3000"}})
	f.mu.Unlock()

	res, err := forwardListAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, "api-fix", f.deps)
	if err != nil || !reflect.DeepEqual(res.Ports, []ListenedPort{{Port: 5173, Scope: "localhost", Listening: true, Reachable: true, Config: PortConfig{OnAppear: "notify"}}}) {
		t.Fatalf("listado = %+v, %v", res, err)
	}
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	if err != nil {
		t.Fatal(err)
	}
	if !f.ready.Ports[0].Bridge {
		t.Fatalf("listo = %+v", f.ready)
	}
	_ = r.stop(t)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bridges) != 1 || f.bridges[0].pid != user {
		t.Fatalf("puentes al terminar = %v", f.bridges)
	}
	for _, s := range f.stops {
		if slices.Contains(s, user) {
			t.Fatalf("se intentó detener el socat del usuario: %v", f.stops)
		}
	}
}

func TestForwardPuenteSinConfirmarSeReintenta(t *testing.T) {
	// Un puente que no quedó escuchando y que tampoco se pudo detener en ese
	// momento se vuelve a detener al terminar.
	f := newPortsFixture(t)
	f.setApps("127.0.0.1:5173")
	f.bindFails = true
	f.stopFails = map[int]int{f.nextPID + 1: 1}
	_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	e := requireCode(t, err, "forward.bridge_unavailable", CategoryGeneral)
	if !strings.Contains(e.Message, "tampoco se pudo detener") {
		t.Fatalf("mensaje = %q", e.Message)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bridges) != 0 || len(f.stops) != 2 {
		t.Fatalf("puentes = %v, detenciones = %v", f.bridges, f.stops)
	}
}

// TestForwardReconexionConDockerColgado: al reconectar, Docker deja de
// contestar cuando ya se tomó la exclusión. El intento vence, la suelta y se
// vuelve a reintentar; con Ctrl+C, termina.
func TestForwardReconexionConDockerColgado(t *testing.T) {
	for _, remoto := range []bool{false, true} {
		for _, signal := range []bool{false, true} {
			t.Run(fmt.Sprintf("remoto=%v señal=%v", remoto, signal), func(t *testing.T) {
				f := newPortsFixture(t)
				ws, project := "api-fix", testProject
				if remoto {
					f.remote(t)
					ws, project = "api-remoto", "yoby-1000-api-remoto"
				}
				if !signal {
					f.deps.tickTimeout = 300 * time.Millisecond
				}
				f.setApps("0.0.0.0:8000")
				r, err := f.start(t, ForwardOptions{Workspace: ws, Ports: []string{"8000"}})
				if err != nil {
					t.Fatal(err)
				}
				set := func(cut, hang bool) {
					f.mu.Lock()
					f.cut, f.hangFind = cut, hang
					f.mu.Unlock()
				}
				set(true, false)
				if d := r.step(t); d != time.Second {
					t.Fatalf("espera %v", d)
				}
				set(false, true)
				if signal {
					f.tick <- time.Time{}
					<-f.finding
					begin := time.Now()
					if err := r.stop(t); err != nil {
						t.Fatal(err)
					}
					if time.Since(begin) > 5*time.Second {
						t.Fatal("la señal esperó a Docker")
					}
				} else if d := r.step(t); d != 2*time.Second {
					t.Fatalf("espera %v; quería un nuevo intento", d)
				}
				release, err := f.deps.open.localTarget().LockWorkspace(project)
				if err != nil {
					t.Fatalf("la exclusión quedó tomada: %v", err)
				}
				release()
				if signal {
					return
				}
				set(false, false)
				if d := r.step(t); d != forwardInterval {
					t.Fatalf("espera %v después de reconectar", d)
				}
				_ = r.stop(t)
			})
		}
	}
}

// TestForwardRecreacionRepiteElEstado: si la recreación se nota como un corte
// (el contenedor falta en una vuelta) y vuelve otro contenedor, el estado de
// cada puerto se avisa de nuevo aunque sea el mismo: «reconectado» a secas
// hace creer que la app responde.
func TestForwardRecreacionRepiteElEstado(t *testing.T) {
	f := newPortsFixture(t)
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	if err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		for _, c := range f.eventCodes() {
			if c == "forward.not_listening" {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("avisos al empezar = %v", f.eventCodes())
	}
	f.mu.Lock()
	f.gone = true
	f.mu.Unlock()
	if d := r.step(t); d != time.Second {
		t.Fatalf("espera %v", d)
	}
	f.mu.Lock()
	f.gone = false
	f.container.ID = strings.Repeat("e", 64)
	f.mu.Unlock()
	if d := r.step(t); d != forwardInterval {
		t.Fatalf("espera %v después de reconectar", d)
	}
	if count() != 2 {
		t.Fatalf("avisos tras recrear = %v", f.eventCodes())
	}
	// Con el mismo contenedor no se repite.
	r.step(t)
	if count() != 2 {
		t.Fatalf("aviso repetido: %v", f.eventCodes())
	}
	_ = r.stop(t)
}

// windowRecorder registra los planes del host sin ejecutar nada.
type windowRecorder struct {
	plans []plan.Plan
	err   error
}

func (w *windowRecorder) Apply(_ context.Context, p plan.Plan) error {
	w.plans = append(w.plans, p)
	return w.err
}

func TestForwardWindow(t *testing.T) {
	// Ningún binario del sistema al alcance: si algo intentara lanzar una
	// terminal de verdad, fallaría (AGENTS.md §4, kitty).
	isolatedPath := t.TempDir()
	setup := func(t *testing.T) (*portsFixture, *windowRecorder) {
		t.Helper()
		f := newPortsFixture(t)
		t.Setenv("PATH", isolatedPath)
		rec := &windowRecorder{}
		f.deps.open.hostApplier = rec
		f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{KittyPath: "/fake/kitty"} }
		f.deps.open.executable = func() (string, error) { return "/abs/yoby", nil }
		f.deps.getenv = func(k string) string {
			if k == "XDG_RUNTIME_DIR" {
				return "/run/user/1000"
			}
			return ""
		}
		f.deps.findKittySocket = func(dir, ws string) (string, bool) {
			if dir == "/run/user/1000/yoby/kitty" && ws == "api-fix" {
				return "/run/user/1000/yoby/kitty/api-fix-42.sock", true
			}
			return "", false
		}
		return f, rec
	}

	t.Run("una pestaña en la ventana del workspace", func(t *testing.T) {
		f, rec := setup(t)
		res, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps)
		if err != nil {
			t.Fatal(err)
		}
		if res.Workspace != "api-fix" || res.Terminal != "kitty" || res.Place != ForwardInTab || !slices.Equal(res.Ports, []string{"5173"}) {
			t.Fatalf("resultado = %+v", res)
		}
		if !strings.Contains(res.Text(), "un panel de la pestaña de reenvíos de la ventana de api-fix") {
			t.Errorf("texto = %q", res.Text())
		}
		if len(rec.plans) != 1 || len(rec.plans[0].Steps) != 1 {
			t.Fatalf("planes = %+v", rec.plans)
		}
		step := rec.plans[0].Steps[0].(plan.KittyTabStep)
		if step.Binary != "/fake/kitty" || step.Socket != "/run/user/1000/yoby/kitty/api-fix-42.sock" || step.Title != "reenvío 5173" || step.Group != "forwards" || step.GroupTitle != "🔌 reenvíos" ||
			!slices.Equal(step.Args, []string{"/abs/yoby", "forward", "--workspace", "api-fix", "--keep", "5173"}) || step.Env["YOBY_WORKSPACE"] != "api-fix" {
			t.Fatalf("paso = %+v", step)
		}
		// No se conecta al target: el estado del contenedor lo comprueba la pestaña.
		if len(f.execs) != 0 {
			t.Fatalf("ejecutó en el contenedor: %q", f.execs)
		}
	})

	t.Run("sin la ventana del workspace", func(t *testing.T) {
		f, rec := setup(t)
		f.deps.findKittySocket = func(string, string) (string, bool) { return "", false }
		_, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps)
		requireCode(t, err, "forward.no_window", CategoryGeneral)
		if !strings.Contains(err.Error(), "yoby open api-fix") || len(rec.plans) != 0 {
			t.Fatalf("error = %v, planes = %d", err, len(rec.plans))
		}
	})

	t.Run("ghostty: una ventana aparte", func(t *testing.T) {
		f, rec := setup(t)
		f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{GhosttyPath: "/fake/ghostty"} }
		res, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps)
		if err != nil || res.Place != ForwardInWindow {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		step := rec.plans[0].Steps[0].(plan.TerminalLaunchStep)
		if step.Binary != "/fake/ghostty" || !slices.Contains(step.Args, "--keep") || !slices.Contains(step.Args, "--class=dev.yoby.ws-api-fix") {
			t.Fatalf("paso = %+v", step)
		}
	})

	t.Run("puerto inválido sin lanzar nada", func(t *testing.T) {
		f, rec := setup(t)
		_, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"70000"}}, f.deps)
		requireCode(t, err, "forward.invalid_port", CategoryUsage)
		if len(rec.plans) != 0 {
			t.Fatalf("lanzó %+v", rec.plans)
		}
	})

	t.Run("sin terminal", func(t *testing.T) {
		f, rec := setup(t)
		f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{} }
		_, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps)
		var cmdErr *Error
		if !errors.As(err, &cmdErr) || !strings.HasPrefix(cmdErr.Code, "terminal.") || len(rec.plans) != 0 {
			t.Fatalf("error = %v, planes = %d", err, len(rec.plans))
		}
	})

	t.Run("workspace inexistente sin lanzar nada", func(t *testing.T) {
		f, rec := setup(t)
		_, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "nada", Ports: []string{"5173"}}, f.deps)
		requireCode(t, err, "workspace.not_found", CategoryGeneral)
		if len(rec.plans) != 0 {
			t.Fatalf("lanzó %+v", rec.plans)
		}
	})

	t.Run("kitty no abrió la pestaña", func(t *testing.T) {
		f, rec := setup(t)
		rec.err = errors.New("kitty no abrió la pestaña")
		_, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps)
		requireCode(t, err, "terminal.launch_failed", CategoryGeneral)
	})
}

// forward --keep: una caída se repite con los mismos puertos locales; un
// error de uso no se repite; cancelar termina sin error.
func TestForwardKeep(t *testing.T) {
	t.Run("repite con los puertos locales de la primera vez", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var calls [][]string
		var retries []string
		run := func(_ context.Context, o ForwardOptions, ready func(ForwardResult), _ func(ForwardEvent)) error {
			calls = append(calls, o.Ports)
			switch len(calls) {
			case 1:
				ready(ForwardResult{Workspace: "api", Ports: []ForwardedPort{{Port: 5173, Local: 5174, Changed: true}}})
				return NewError(CategoryGeneral, "target.ssh_failed", "se cortó")
			case 2:
				return NewError(CategoryGeneral, "workspace.not_running", "el contenedor no está en marcha")
			default:
				cancel()
				return nil
			}
		}
		var waited []time.Duration
		after := func(d time.Duration) <-chan time.Time {
			waited = append(waited, d)
			ch := make(chan time.Time, 1)
			ch <- time.Time{}
			return ch
		}
		var readies int
		err := forwardKeep(ctx, ForwardOptions{Workspace: "api", Ports: []string{"5173"}}, run, after, keepHooks{},
			func(ForwardResult) { readies++ }, func(ForwardEvent) {}, func(e error, _ time.Duration) { retries = append(retries, e.Error()) })
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if len(calls) != 3 || !slices.Equal(calls[0], []string{"5173"}) || !slices.Equal(calls[1], []string{"5173:5174"}) || !slices.Equal(calls[2], []string{"5173:5174"}) {
			t.Fatalf("llamadas = %v", calls)
		}
		if len(retries) != 2 || readies != 1 || len(waited) != 2 || waited[0] != ForwardRetryDelay {
			t.Fatalf("reintentos = %v, listos = %d, esperas = %v", retries, readies, waited)
		}
	})
	t.Run("un error de uso no se repite", func(t *testing.T) {
		calls := 0
		run := func(context.Context, ForwardOptions, func(ForwardResult), func(ForwardEvent)) error {
			calls++
			return NewError(CategoryUsage, "forward.invalid_port", "puerto inválido")
		}
		err := forwardKeep(context.Background(), ForwardOptions{Ports: []string{"x"}}, run, time.After, keepHooks{},
			func(ForwardResult) {}, func(ForwardEvent) {}, func(error, time.Duration) { t.Fatal("reintentó") })
		requireCode(t, err, "forward.invalid_port", CategoryUsage)
		if calls != 1 {
			t.Fatalf("llamadas = %d", calls)
		}
	})
	t.Run("cancelar durante la espera termina sin error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		run := func(context.Context, ForwardOptions, func(ForwardResult), func(ForwardEvent)) error {
			return NewError(CategoryGeneral, "target.ssh_failed", "se cortó")
		}
		err := forwardKeep(ctx, ForwardOptions{Ports: []string{"5173"}}, run, func(time.Duration) <-chan time.Time { return nil }, keepHooks{},
			func(ForwardResult) {}, func(ForwardEvent) {}, func(error, time.Duration) { cancel() })
		if err != nil {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("marca reintentando, abre el navegador una vez y borra al terminar", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rec := &fakeKeepRecords{}
		var urls []string
		calls := 0
		run := func(_ context.Context, o ForwardOptions, ready func(ForwardResult), _ func(ForwardEvent)) error {
			calls++
			if calls <= 2 {
				ready(ForwardResult{Ports: []ForwardedPort{{Port: 5173, Local: 5174}}})
				return NewError(CategoryGeneral, "target.ssh_failed", "se cortó")
			}
			cancel()
			return nil
		}
		now := func(time.Duration) <-chan time.Time { ch := make(chan time.Time, 1); ch <- time.Time{}; return ch }
		hooks := keepHooks{records: rec, openURL: func(_ context.Context, u string) error { urls = append(urls, u); return nil }}
		if err := forwardKeep(ctx, ForwardOptions{Ports: []string{"5173"}, OpenBrowser: true}, run, now, hooks,
			func(ForwardResult) {}, func(ForwardEvent) {}, func(error, time.Duration) {}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(urls, []string{"http://127.0.0.1:5174"}) {
			t.Fatalf("navegador = %v", urls)
		}
		if !slices.Equal(rec.log, []string{"retrying 5173:5174", "retrying 5173:5174", "remove 5173:5174"}) {
			t.Fatalf("registros = %v", rec.log)
		}
	})
}

type fakeKeepRecords struct{ log []string }

func (f *fakeKeepRecords) retrying(ports []ForwardedPort) {
	for _, p := range ports {
		f.log = append(f.log, fmt.Sprintf("retrying %d:%d", p.Port, p.Local))
	}
}

func (f *fakeKeepRecords) remove(ports []ForwardedPort) {
	for _, p := range ports {
		f.log = append(f.log, fmt.Sprintf("remove %d:%d", p.Port, p.Local))
	}
}

// El puerto local configurado se usa como si se indicara, y mientras vive el
// reenvío queda su registro, que se borra al terminar (ADR-0044).
func TestForwardConfiguredLocalAndRecord(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("0.0.0.0:5173")
	card := filepath.Join(f.sf.fx.catalogDir, "workspaces", "api-fix.toml")
	data, err := os.ReadFile(card)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(card, append(data, []byte("\n[ports.5173]\nlocal = 9100\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	runtime := t.TempDir()
	f.sf.env["XDG_RUNTIME_DIR"] = runtime
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}})
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	ready := f.ready
	f.mu.Unlock()
	if ready == nil || len(ready.Ports) != 1 || ready.Ports[0].Local != 9100 {
		t.Fatalf("listo = %+v", ready)
	}
	rec := filepath.Join(runtime, "yoby", "forwards", "api-fix", "5173.json")
	got, err := os.ReadFile(rec)
	var gotRec local.ForwardRecord
	if err != nil || json.Unmarshal(got, &gotRec) != nil || gotRec.Port != 5173 || gotRec.Local != 9100 || gotRec.PID != 4242 || gotRec.State != local.ForwardReady {
		t.Fatalf("registro = %s, %v", got, err)
	}
	if err := r.stop(t); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rec); !os.IsNotExist(err) {
		t.Fatalf("el registro quedó: %v", err)
	}

	// Con otro forward vivo del 5173 (otro proceso), no se reenvía otra
	// vez: pisaría su registro.
	f.records = map[uint16]local.ForwardRecord{5173: {Port: 5173, Local: 9100, PID: 77, State: local.ForwardReady}}
	err = forwardAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps,
		func(ForwardResult) { t.Error("anunció listo") }, nil)
	requireCode(t, err, "forward.already_forwarded", CategoryGeneral)

	// --window compara con el local configurado: el vivo en otro local no
	// es lo que se pediría.
	t.Setenv("PATH", t.TempDir())
	f.deps.open.hostApplier = &windowRecorder{}
	f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{KittyPath: "/fake/kitty"} }
	f.deps.open.executable = func() (string, error) { return "/abs/yoby", nil }
	f.deps.findKittySocket = func(string, string) (string, bool) { return "/run/s.sock", true }
	f.records = map[uint16]local.ForwardRecord{5173: {Port: 5173, Local: 5174, PID: 77, State: local.ForwardReady}}
	_, err = forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"5173"}}, f.deps)
	requireCode(t, err, "forward.already_forwarded", CategoryGeneral)
}

func TestForwardStopOpen(t *testing.T) {
	f := newPortsFixture(t)
	f.records = map[uint16]local.ForwardRecord{5173: {Port: 5173, Local: 5174, PID: 77, State: local.ForwardReady}}
	opts := ForwardTargetOptions{Workspace: "api-fix", Port: "5173"}
	res, err := forwardStopAt(f.deps, opts)
	if err != nil || res.Local != 5174 || !slices.Equal(f.stopped, []int{77}) {
		t.Fatalf("stop = %+v, %v, %v", res, err, f.stopped)
	}
	o, err := forwardOpenAt(context.Background(), f.deps, opts)
	if err != nil || o.URL != "http://127.0.0.1:5174" || !slices.Equal(f.opened, []string{"http://127.0.0.1:5174"}) {
		t.Fatalf("open = %+v, %v", o, err)
	}
	_, err = forwardStopAt(f.deps, ForwardTargetOptions{Workspace: "api-fix", Port: "8000"})
	requireCode(t, err, "forward.not_forwarded", CategoryGeneral)
	_, err = forwardOpenAt(context.Background(), f.deps, ForwardTargetOptions{Workspace: "api-fix", Port: "x"})
	requireCode(t, err, "forward.invalid_port", CategoryUsage)
	f.deps.stopForward = func(local.ForwardRecord) error { return local.ErrNotForwarding }
	_, err = forwardStopAt(f.deps, opts)
	requireCode(t, err, "forward.not_forwarded", CategoryGeneral)
	// Un workspace que no es un nombre del catálogo no llega al registro.
	_, err = forwardStopAt(f.deps, ForwardTargetOptions{Workspace: "../otro", Port: "5173"})
	requireCode(t, err, "cli.usage", CategoryUsage)
}

// Cortar mientras arranca, con Docker sin contestar: termina sin error y
// sin anunciar listo, en vez de quedar colgado.
func TestForwardCancelWhileStarting(t *testing.T) {
	f := newPortsFixture(t)
	f.setApps("0.0.0.0:8000")
	f.hangFind = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- forwardAt(ctx, f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}}, f.deps,
			func(ForwardResult) { t.Error("anunció listo") }, nil)
	}()
	select {
	case <-f.finding:
	case <-time.After(10 * time.Second):
		t.Fatal("no llegó a buscar el contenedor")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("quedó colgado tras cortar")
	}
}

// --window sobre un puerto que ya se reenvía: no lanza otro, solo enfoca
// su pestaña.
func TestForwardWindowAlreadyForwarded(t *testing.T) {
	f := newPortsFixture(t)
	t.Setenv("PATH", t.TempDir())
	rec := &windowRecorder{}
	f.deps.open.hostApplier = rec
	f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{KittyPath: "/fake/kitty"} }
	f.deps.open.executable = func() (string, error) { return "/abs/yoby", nil }
	f.deps.findKittySocket = func(string, string) (string, bool) { return "/run/s.sock", true }
	f.records = map[uint16]local.ForwardRecord{8000: {Port: 8000, Local: 8001, PID: 9, State: local.ForwardReady}}
	res, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}}, f.deps)
	if err != nil || len(res.Live) != 1 || res.Live[0].Local != 8001 || len(res.Ports) != 0 || !res.Focused ||
		res.Text() != "Ya se reenvía (8000 → 127.0.0.1:8001): enfocado su panel en la ventana de api-fix." {
		t.Fatalf("resultado = %+v, %v, %q", res, err, res.Text())
	}
	if len(rec.plans) != 1 {
		t.Fatalf("planes = %+v", rec.plans)
	}
	if step := rec.plans[0].Steps[0].(plan.KittyTabStep); !step.FocusOnly || step.Mark != "8000" {
		t.Fatalf("paso = %+v", step)
	}
	// Uno nuevo junto a uno vivo: se lanza solo el nuevo, y el vivo no se
	// toca (su registro sigue siendo del primero).
	rec.plans = nil
	res, err = forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000", "5173"}}, f.deps)
	if err != nil || len(res.Live) != 1 || !slices.Equal(res.Ports, []string{"5173"}) || len(rec.plans) != 1 {
		t.Fatalf("mezcla = %+v, %v, %+v", res, err, rec.plans)
	}
	if step := rec.plans[0].Steps[0].(plan.KittyTabStep); step.FocusOnly || step.Mark != "5173" || !strings.Contains(res.Text(), "Ya se reenviaba: 8000 → 127.0.0.1:8001.") {
		t.Fatalf("paso = %+v, %q", step, res.Text())
	}
	// Otro puerto local para el que ya se reenvía: no se lanza, y lo dice.
	rec.plans = nil
	_, err = forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000:9000"}}, f.deps)
	requireCode(t, err, "forward.already_forwarded", CategoryGeneral)
	if len(rec.plans) != 0 {
		t.Fatalf("otro local lanzó: %+v", rec.plans)
	}
	// El mismo local, como si nada: enfoca.
	if res, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000:8001"}}, f.deps); err != nil || !res.Focused {
		t.Fatalf("mismo local = %+v, %v", res, err)
	}
	// Sin la ventana abierta (sin socket), no dice que enfocó nada.
	f.deps.findKittySocket = func(string, string) (string, bool) { return "", false }
	res, err = forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{"8000"}}, f.deps)
	if err != nil || res.Focused || res.Text() != "Ya se reenvía (8000 → 127.0.0.1:8001)." {
		t.Fatalf("sin socket = %+v, %v, %q", res, err, res.Text())
	}
}

// serviceWorld agrega al fixture el servicio name, en marcha con ip.
func (f *portsFixture) serviceWorld(name, ip string) {
	project := f.container.Labels[workspace.LabelComposeProject]
	root := filepath.Dir(filepath.Dir(f.container.Mounts[0].Source))
	root = filepath.Dir(root)
	svc := local.ContainerInfo{ID: name + "-1", Running: true, Networks: map[string]string{project + "_default": ip},
		Labels: map[string]string{workspace.LabelComposeProject: project, workspace.LabelComposeService: name, workspace.LabelServiceRoot: local.RootHash(root)}}
	f.services = append(f.services, svc)
}

func (f *portsFixture) setService(i int, fn func(*local.ContainerInfo)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.services[i])
}

// «Reenviar un servicio»: a la IP de su contenedor, sin puentes ni healthcheck,
// y siguiéndolo si se recrea.
func TestForwardService(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("remoto=%v", remote), func(t *testing.T) {
			f := newPortsFixture(t)
			ws := "api-fix"
			if remote {
				f.remote(t)
				ws = "api-remoto"
			}
			f.serviceWorld("mi-pg", "10.0.0.7")
			runtime := t.TempDir()
			f.sf.env["XDG_RUNTIME_DIR"] = runtime
			r, err := f.start(t, ForwardOptions{Workspace: ws, Ports: []string{"mi-pg:5432:15432"}})
			if err != nil {
				t.Fatal(err)
			}
			f.transport.mu.Lock()
			first := slices.Clone(f.transport.starts)
			f.transport.mu.Unlock()
			if len(first) != 1 || first[0].String() != "10.0.0.7" || len(f.execs) != 0 {
				t.Fatalf("destinos = %v, órdenes = %v", first, f.execs)
			}
			if p := f.ready.Ports[0]; p.Service != "mi-pg" || p.Port != 5432 || p.Local != 15432 || !strings.Contains(f.ready.Text(), "mi-pg:5432 → 127.0.0.1:15432") {
				t.Fatalf("listo = %+v", f.ready)
			}
			rec := filepath.Join(runtime, "yoby", "forwards", ws, "mi-pg_5432.json")
			if !pathExists(rec) {
				t.Error("no quedó su registro")
			}
			// Apagado: un corte que se reintenta. Recreado con otra IP: lo sigue.
			f.setService(0, func(c *local.ContainerInfo) { c.Running = false })
			r.step(t)
			f.setService(0, func(c *local.ContainerInfo) {
				c.ID, c.Running, c.Networks = "mi-pg-2", true, map[string]string{f.container.Labels[workspace.LabelComposeProject] + "_default": "10.0.0.9"}
			})
			for range 20 {
				r.step(t)
				f.transport.mu.Lock()
				last := f.transport.starts[len(f.transport.starts)-1]
				f.transport.mu.Unlock()
				if last.String() == "10.0.0.9" {
					break
				}
			}
			f.transport.mu.Lock()
			last := f.transport.starts[len(f.transport.starts)-1]
			f.transport.mu.Unlock()
			if last.String() != "10.0.0.9" {
				t.Fatalf("no siguió al servicio: %v", f.transport.starts)
			}
			if err := r.stop(t); err != nil {
				t.Fatal(err)
			}
			if pathExists(rec) {
				t.Error("el registro quedó")
			}
		})
	}
}

func TestForwardServiceErrors(t *testing.T) {
	f := newPortsFixture(t)
	f.serviceWorld("postgres", "10.0.0.7")
	for _, ports := range [][]string{{"postgres:5432", "8000"}, {"8000", "postgres:5432"}, {"postgres:5432", "redis:6379"}} {
		_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: ports})
		requireCode(t, err, "cli.usage", CategoryUsage)
	}
	_, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"redis:6379"}})
	requireCode(t, err, "service.not_running", CategoryGeneral)
	f.services[0].Running = false
	_, err = f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"postgres:5432"}})
	requireCode(t, err, "service.not_running", CategoryGeneral)
	f.services[0].Running, f.services[0].Labels[workspace.LabelServiceRoot] = true, "otra"
	_, err = f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"postgres:5432"}})
	requireCode(t, err, "workspace.foreign_container", CategoryGeneral)
}

// «El mismo puerto en dos servicios»: el puerto local que ports.toml fija para
// el workspace no alcanza a un servicio, y --window, --stop y --open lo
// distinguen.
func TestForwardServiceOptions(t *testing.T) {
	f := newPortsFixture(t)
	writeFixture(t, filepath.Join(f.sf.fx.catalogDir, "projects", "api", "ports.toml"), "[ports.5432]\nlocal = 9100\n", 0o644)
	f.serviceWorld("postgres", "10.0.0.7")
	r, err := f.start(t, ForwardOptions{Workspace: "api-fix", Ports: []string{"postgres:5432"}})
	if err != nil {
		t.Fatal(err)
	}
	if f.ready.Ports[0].Local != 5432 {
		t.Fatalf("usó el local del workspace: %+v", f.ready)
	}
	if err := r.stop(t); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", t.TempDir())
	rec := &windowRecorder{}
	f.deps.open.hostApplier = rec
	f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{KittyPath: "/fake/kitty"} }
	f.deps.open.executable = func() (string, error) { return "/abs/yoby", nil }
	f.deps.findKittySocket = func(string, string) (string, bool) { return "/run/s.sock", true }
	records := []local.ForwardRecord{{Service: "postgres", Port: 5432, Local: 5432, PID: 7, State: local.ForwardReady}}
	f.deps.serviceRecords = func(string, string) []local.ForwardRecord { return records }
	window := func(port string) ForwardWindowResult {
		t.Helper()
		rec.plans = nil
		res, err := forwardWindowAt(context.Background(), f.sf.fx.catalogDir, f.sf.fx.localFile, ForwardOptions{Workspace: "api-fix", Ports: []string{port}}, f.deps)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := window("reportes:5432"); len(res.Live) != 0 || rec.plans[0].Steps[0].(plan.KittyTabStep).Mark != "reportes_5432" {
		t.Fatalf("otro servicio = %+v, %+v", res, rec.plans)
	}
	if res := window("postgres:5432"); len(res.Live) != 1 || !res.Focused || res.Text() != "Ya se reenvía (postgres:5432 → 127.0.0.1:5432): enfocado su panel en la ventana de api-fix." {
		t.Fatalf("vivo = %+v, %q", res, res.Text())
	}
	if res := window("5432"); len(res.Live) != 0 {
		t.Fatalf("el del workspace no es el del servicio: %+v", res)
	}
	records = append(records, local.ForwardRecord{Service: "reportes", Port: 5432, Local: 15432, PID: 8, State: local.ForwardReady})
	stop, err := forwardStopAt(f.deps, ForwardTargetOptions{Workspace: "api-fix", Port: "reportes:5432"})
	if err != nil || stop.Service != "reportes" || !slices.Equal(f.stopped, []int{8}) {
		t.Fatalf("stop = %+v, %v, %v", stop, err, f.stopped)
	}
	if open, err := forwardOpenAt(context.Background(), f.deps, ForwardTargetOptions{Workspace: "api-fix", Port: "postgres:5432"}); err != nil || open.URL != "http://127.0.0.1:5432" {
		t.Fatalf("open = %+v, %v", open, err)
	}
	_, err = forwardStopAt(f.deps, ForwardTargetOptions{Workspace: "api-fix", Port: "5432"})
	requireCode(t, err, "forward.not_forwarded", CategoryGeneral)
	_, err = forwardStopAt(f.deps, ForwardTargetOptions{Workspace: "api-fix", Port: "postgres:5432:1"})
	requireCode(t, err, "forward.invalid_port", CategoryUsage)

	// --keep vuelve al mismo servicio y al mismo local.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls [][]string
	run := func(_ context.Context, o ForwardOptions, ready func(ForwardResult), _ func(ForwardEvent)) error {
		calls = append(calls, o.Ports)
		if len(calls) == 1 {
			ready(ForwardResult{Ports: []ForwardedPort{{Service: "postgres", Port: 5432, Local: 5433}}})
			return NewError(CategoryGeneral, "service.not_running", "apagado")
		}
		cancel()
		return nil
	}
	now := func(time.Duration) <-chan time.Time { ch := make(chan time.Time, 1); ch <- time.Time{}; return ch }
	if err := forwardKeep(ctx, ForwardOptions{Ports: []string{"postgres:5432"}}, run, now, keepHooks{}, func(ForwardResult) {}, func(ForwardEvent) {}, func(error, time.Duration) {}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || !slices.Equal(calls[1], []string{"postgres:5432:5433"}) {
		t.Fatalf("keep = %v", calls)
	}
}
