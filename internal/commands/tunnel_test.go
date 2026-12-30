package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

const twoTunnels = `[tunnels.panel]
command = ["bash", "scripts/tunel.sh"]
port = 18080

[tunnels.pedidos]
via = "deploy@bastion"
to = "db.interna:5432"
port = 15432
production = true
`

// tunnelsWorld simula la sesión de zellij del contenedor y los envoltorios de
// los túneles, sobre el Docker falso.
type tunnelsWorld struct {
	*lifecycleFixture
	t        *testing.T
	clients  string
	instance string
	// noSession: no hay una sesión que mirar.
	noSession bool
	panes     []workspace.SessionPane
	nextID    int
	// notes es lo anotado por cada envoltorio; alive, si vive.
	notes map[string]string
	alive map[string]bool
	// ports son los que escuchan en 127.0.0.1; public, en la IP del
	// contenedor.
	ports, public []uint16
	// bound es el puerto con que se abrió cada túnel; lingers, los que siguen
	// escuchando después de cerrar su panel.
	bound   map[string]uint16
	lingers map[string]bool
	// failing son los túneles que no conectan, y dropPanes hace que zellij no
	// cree paneles.
	failing   map[string]bool
	dropPanes bool
	// onPane corre al abrir un panel.
	onPane  func(name string)
	actions [][]string
	ended   int
	execs   int
	// stuckFocus: zellij no puede enfocar el panel.
	stuckFocus bool
	// asking son los túneles cuyo comando espera una respuesta, y trying, los
	// segundos que lleva cada intento.
	asking map[string]bool
	trying int
}

func newTunnelsWorld(t *testing.T, f *lifecycleFixture, declared string) *tunnelsWorld {
	t.Helper()
	runningServices(t, f, "")
	if err := os.Remove(filepath.Join(f.fx.catalogDir, "projects", "api", "services.yaml")); err != nil {
		t.Fatal(err)
	}
	w := &tunnelsWorld{lifecycleFixture: f, t: t, clients: oneClient, instance: "inst1", nextID: 10,
		panes: []workspace.SessionPane{{ID: 0, TabID: 0, TabName: f.ws}},
		notes: map[string]string{}, alive: map[string]bool{}, failing: map[string]bool{}, bound: map[string]uint16{}, lingers: map[string]bool{}}
	c := &f.docker.containers[len(f.docker.containers)-1]
	c.Mounts = append(c.Mounts, local.ContainerMount{Type: "bind", Source: filepath.Join(f.wsDir, "ssh"), Destination: workspace.ContainerSSHConfigDir})
	f.setDocker(func(d *openDeps) { d.dockerExec = w.exec })
	f.docker.onExec = w.action
	w.declare(declared)
	wait, poll, free := tunnelUpWait, tunnelUpPoll, tunnelFreeWait
	tunnelUpWait, tunnelUpPoll, tunnelFreeWait = 30*time.Millisecond, time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { tunnelUpWait, tunnelUpPoll, tunnelFreeWait = wait, poll, free })
	return w
}

func bothTunnelWorlds(t *testing.T, declared string, fn func(t *testing.T, w *tunnelsWorld)) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) { fn(t, newTunnelsWorld(t, f, declared)) })
}

func (w *tunnelsWorld) declare(content string) {
	w.t.Helper()
	writeFixture(w.t, filepath.Join(w.fx.catalogDir, "projects", "api", "tunnels.toml"), content, 0o644)
}

func (w *tunnelsWorld) exec(_ context.Context, _, _, _ string, _ map[string]string, args ...string) (string, error) {
	w.docker.mu.Lock()
	defer w.docker.mu.Unlock()
	w.execs++
	switch {
	case slices.Contains(args, workspace.SessionInstanceScript):
		if w.noSession {
			return "", nil
		}
		return w.instance + "\n", nil
	case slices.Contains(args, "list-clients"):
		return w.clients, nil
	case slices.Contains(args, "list-panes"):
		if w.noSession {
			return "", errors.New("There is no active session!")
		}
		data, _ := json.Marshal(w.panes)
		return string(data), nil
	case slices.Contains(args, workspace.TunnelObserveScript):
		var b strings.Builder
		for name, note := range w.notes {
			fmt.Fprintf(&b, "@file %s\n%s\n", name, note)
			if w.alive[name] {
				fmt.Fprintf(&b, "@alive 555 %d\n", 1000+w.trying)
			}
		}
		b.WriteString("@tcp\n  sl  local_address rem_address   st\n")
		for _, p := range w.ports {
			fmt.Fprintf(&b, "   0: 0100007F:%04X 00000000:0000 0A 0\n", p)
		}
		for _, p := range w.public {
			fmt.Fprintf(&b, "   0: 020011AC:%04X 00000000:0000 0A 0\n", p)
		}
		return b.String(), nil
	}
	return "", nil
}

// action hace lo que hace zellij con una acción de un plan, o el script que
// termina un túnel. Corre con el candado del Docker falso.
func (w *tunnelsWorld) action(e plan.ExecStep) error {
	if slices.Contains(e.Args, workspace.TunnelEndScript) {
		w.ended++
		return nil
	}
	i := slices.Index(e.Args, "action")
	if i < 0 {
		return nil
	}
	a := e.Args[i+1:]
	w.actions = append(w.actions, a)
	switch a[0] {
	case "new-tab", "new-pane":
		if w.dropPanes {
			return nil
		}
		tab := w.nextID
		if a[0] == "new-pane" {
			tab, _ = strconv.Atoi(a[slices.Index(a, "--tab-id")+1])
		}
		wrapper := a[slices.Index(a, "--")+1:]
		w.panes = append(w.panes, workspace.SessionPane{ID: w.nextID, TabID: tab, TabName: workspace.TunnelTab, Command: strings.Join(wrapper, " ")})
		// sh -c <script> yoby-tunnel <instancia> <túnel> …
		w.bound[wrapper[5]] = tunnelPortIn(wrapper)
		w.start(wrapper[5], w.nextID)
		w.nextID++
	case "close-pane":
		id, _ := strconv.Atoi(a[2])
		w.closePane(id)
	case "focus-pane-id":
		// Como zellij: enfocar el que ya tiene el foco es un error.
		if slices.Equal(workspace.SessionFocusedPanes(w.clients), []string{"terminal_" + a[1]}) {
			return fmt.Errorf("exit status 2: Pane Terminal(%s) is already focused!", a[1])
		}
		if w.stuckFocus {
			return errors.New("exit status 2: Pane not found")
		}
		w.clients = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n4          terminal_" + a[1] + "     N/A\n"
	}
	return nil
}

// tunnelPortIn es el puerto que escucharía el comando de un envoltorio; el de
// un comando propio es el 18080.
func tunnelPortIn(wrapper []string) uint16 {
	for _, a := range wrapper {
		var port uint16
		if _, err := fmt.Sscanf(a, "127.0.0.1:%d:", &port); err == nil {
			return port
		}
		if _, err := fmt.Sscanf(a, "TCP-LISTEN:%d,", &port); err == nil {
			return port
		}
	}
	return 18080
}

func (w *tunnelsWorld) start(name string, pane int) {
	w.alive[name] = true
	w.notes[name] = fmt.Sprintf("start %d 555 %s %d\nrun 1000 -", 100+pane, w.instance, pane)
	if w.failing[name] {
		w.notes[name] = fmt.Sprintf("start %d 555 %s %d\nwait 1000 255", 100+pane, w.instance, pane)
	} else if !w.asking[name] {
		w.ports = append(w.ports, w.bound[name])
	}
	if w.onPane != nil {
		w.onPane(name)
	}
}

func (w *tunnelsWorld) closePane(id int) {
	w.panes = slices.DeleteFunc(w.panes, func(p workspace.SessionPane) bool {
		if p.ID != id {
			return false
		}
		for name, note := range w.notes {
			if strings.Contains(note, fmt.Sprintf(" %s %d\n", w.instance, id)) {
				w.alive[name] = false
				if !w.failing[name] && !w.lingers[name] {
					w.ports = slices.DeleteFunc(w.ports, func(p uint16) bool { return p == w.bound[name] })
				}
			}
		}
		return true
	})
}

// closeByHand cierra el panel de un túnel como lo haría el usuario.
func (w *tunnelsWorld) closeByHand(name string) {
	w.docker.mu.Lock()
	defer w.docker.mu.Unlock()
	live, _ := workspace.TunnelPanes(w.panes, w.instance)
	w.closePane(live[name].ID)
}

// reboot vuelve a arrancar el contenedor: el mismo id, otra hora y sin paneles.
func (w *tunnelsWorld) reboot(id string) {
	w.docker.mu.Lock()
	defer w.docker.mu.Unlock()
	c := &w.docker.containers[len(w.docker.containers)-1]
	c.Running, c.StartedAt, c.Health = true, c.StartedAt+"+", workspace.HealthHealthy
	if id != "" {
		c.ID = id
	}
	w.instance += "x"
	w.panes, w.ports, w.alive = w.panes[:1], nil, map[string]bool{}
}

func (w *tunnelsWorld) up(name string, yes bool) (TunnelResult, error) {
	return tunnelUpAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: name, Yes: yes}, w.deps)
}

func (w *tunnelsWorld) down(name string) (TunnelResult, error) {
	return tunnelDownAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: name}, w.deps)
}

func (w *tunnelsWorld) mustUp(name string) TunnelResult {
	w.t.Helper()
	res, err := w.up(name, true)
	if err != nil || res.Action != TunnelDidOpen {
		w.t.Fatalf("tunnel up %s = %+v, %v", name, res, err)
	}
	return res
}

func (w *tunnelsWorld) list() map[string]TunnelInfo {
	w.t.Helper()
	res, err := tunnelListAt(context.Background(), w.fx.catalogDir, w.fx.localFile, w.ws, w.deps)
	if err != nil {
		w.t.Fatalf("tunnel list: %v", err)
	}
	out := map[string]TunnelInfo{}
	for _, i := range res.Tunnels {
		out[i.Name] = i
	}
	return out
}

func (w *tunnelsWorld) registry() workspace.OpenTunnels {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.wsDir, ".yoby", workspace.TunnelsFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		w.t.Fatal(err)
	}
	open, err := workspace.ParseOpenTunnels(data)
	if err != nil {
		w.t.Fatal(err)
	}
	return open
}

func (w *tunnelsWorld) states() string {
	var out []string
	for name, i := range w.list() {
		out = append(out, name+"="+i.State)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// «Abrir un túnel», «Un panel por túnel» y «Cerrar uno de dos».
func TestTunnelUpAndDown(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		if got := w.states(); got != "panel=closed pedidos=closed" || w.execs != 0 {
			t.Fatalf("al empezar = %s, con %d consultas al contenedor", got, w.execs)
		}
		res := w.mustUp("panel")
		if res.State != workspace.TunnelOpen || res.Port != 18080 || len(res.Warnings) != 0 || !strings.Contains(res.Text(), "127.0.0.1:18080: abierto") {
			t.Fatalf("panel = %+v", res)
		}
		// La contraparte de «sin cambiar la pestaña con foco».
		if a := w.actions[0]; a[0] != "new-tab" || !slices.Contains(a, "--no-focus") || a[slices.Index(a, "-c")+1] != workspace.ContainerRepositoriesDir+"/api" ||
			!slices.Equal(a[len(a)-2:], []string{"bash", "scripts/tunel.sh"}) {
			t.Fatalf("acción = %q", a)
		}
		w.mustUp("pedidos")
		if tabs := []int{w.panes[1].TabID, w.panes[2].TabID}; tabs[0] != tabs[1] || len(w.panes) != 3 {
			t.Fatalf("paneles = %+v", w.panes)
		}
		if got := w.states(); got != "panel=open pedidos=open" {
			t.Fatalf("abiertos = %s", got)
		}
		reg := w.registry()
		if !reg["pedidos"].Production || reg["panel"].Production || reg["pedidos"].StartedAt == "" || reg["pedidos"].Destination != "db.interna:5432 por deploy@bastion:22" {
			t.Fatalf("registro = %+v", reg)
		}
		if info, err := os.Stat(filepath.Join(w.wsDir, ".yoby", workspace.TunnelsFile)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("permisos del registro = %v, %v", info.Mode(), err)
		}
		// Otra vez: dice su estado y no abre nada.
		if res, err := w.up("panel", false); err != nil || res.Action != TunnelWasOpen || res.State != workspace.TunnelOpen || len(w.panes) != 3 {
			t.Fatalf("otra vez = %+v, %v", res, err)
		}
		res, err := w.down("pedidos")
		if err != nil || res.Action != TunnelDidClose || res.Port != 15432 {
			t.Fatalf("down = %+v, %v", res, err)
		}
		if got := w.states(); got != "panel=open pedidos=closed" || len(w.registry()) != 1 || w.ended != 1 {
			t.Fatalf("después de cerrar = %s, %+v, %d", got, w.registry(), w.ended)
		}
		if res, err := w.down("pedidos"); err != nil || res.Action != TunnelWasClosed || !strings.Contains(res.Text(), "no estaba abierto") {
			t.Fatalf("cerrar otra vez = %+v, %v", res, err)
		}
		if _, err := w.down("nada"); !isCode(err, "tunnel.not_found") {
			t.Fatalf("cerrar uno que no existe = %v", err)
		}
		focus, err := tunnelFocusAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: "panel"}, w.deps)
		if last := w.actions[len(w.actions)-1]; err != nil || focus.Action != TunnelDidFocus || last[0] != "focus-pane-id" {
			t.Fatalf("enfocar = %+v, %v, %q", focus, err, last)
		}
		if _, err := tunnelFocusAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: "pedidos"}, w.deps); !isCode(err, "tunnel.not_open") {
			t.Fatalf("enfocar uno cerrado = %v", err)
		}
	})
}

// Ir al panel que ya tiene el foco no es un error, aunque zellij lo responda
// así; no poder enfocarlo, sí.
func TestTunnelFocusAlreadyFocused(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("panel")
		w.mustUp("pedidos")
		focus := func(name string) (TunnelResult, error) {
			return tunnelFocusAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: name}, w.deps)
		}
		for range 2 {
			if res, err := focus("panel"); err != nil || res.Action != TunnelDidFocus {
				t.Fatalf("enfocar = %+v, %v", res, err)
			}
		}
		w.stuckFocus = true
		if _, err := focus("pedidos"); !isCode(err, "tunnel.focus_failed") {
			t.Fatalf("sin poder enfocarlo = %v", err)
		}
	})
}

// «Abrirlo otra vez mientras reintenta» y «Bastión caído».
func TestTunnelRetrying(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.failing["pedidos"] = true
		res := w.mustUp("pedidos")
		if res.State != workspace.TunnelRetrying || *res.Code != 255 || len(res.Warnings) != 1 || !strings.Contains(res.Text(), "pestaña túneles") {
			t.Fatalf("up = %+v", res)
		}
		// Sin --yes: ya está abierto, así que no confirma nada.
		again, err := w.up("pedidos", false)
		if err != nil || again.Action != TunnelWasOpen || !strings.Contains(again.Text(), "reintentando (código 255)") || len(w.panes) != 2 {
			t.Fatalf("otra vez = %+v, %v", again, err)
		}
		if i := w.list()["pedidos"]; i.State != workspace.TunnelRetrying || i.Code == nil || *i.Code != 255 || !i.Live() {
			t.Fatalf("list = %+v", i)
		}
		// El panel se cierra mientras up espera.
		w.onPane = func(name string) { w.alive[name] = false }
		if res := w.mustUp("panel"); res.State != workspace.TunnelClosed || !strings.Contains(res.Text(), "se cerró antes de conectar") {
			t.Fatalf("cerrado mientras conectaba = %+v", res)
		}
	})
}

// «Clave de un bastión nuevo»: a los 5 s sin conectar, la lista dice que puede
// esperar una respuesta, y quien lo abre mirando la lista no espera más.
func TestTunnelWaiting(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.asking = map[string]bool{"pedidos": true}
		w.trying = 4
		if res := w.mustUp("pedidos"); res.State != workspace.TunnelConnecting || res.Waiting || len(res.Warnings) != 1 {
			t.Fatalf("up a los 4 s = %+v", res)
		}
		if i := w.list()["pedidos"]; i.Waiting || i.State != workspace.TunnelConnecting {
			t.Fatalf("list a los 4 s = %+v", i)
		}
		w.trying = 5
		if i := w.list()["pedidos"]; !i.Waiting || i.State != workspace.TunnelConnecting {
			t.Fatalf("list a los 5 s = %+v", i)
		}
		res, err := tunnelListAt(context.Background(), w.fx.catalogDir, w.fx.localFile, w.ws, w.deps)
		if err != nil || !strings.Contains(res.Text(), "conectando\t127.0.0.1:15432") || !strings.Contains(res.Text(), TunnelWaitingNotice) {
			t.Fatalf("tunnel list = %q, %v", res.Text(), err)
		}
		if _, err := w.down("pedidos"); err != nil {
			t.Fatal(err)
		}
		if i := w.list()["pedidos"]; i.Waiting {
			t.Fatalf("cerrado = %+v", i)
		}

		tunnelUpWait = time.Hour
		up, err := tunnelUpAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: "pedidos", Yes: true, Attended: true}, w.deps)
		if err != nil || !up.Waiting || up.State != workspace.TunnelConnecting || len(up.Warnings) != 0 {
			t.Fatalf("up mirando la lista = %+v, %v", up, err)
		}
		// Uno que escucha no espera nada, aunque lleve rato abierto.
		if up := w.mustUp("panel"); up.Waiting || w.list()["panel"].Waiting {
			t.Fatalf("panel = %+v", up)
		}
	})
}

func TestTunnelUpErrors(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		nothing := func(what string, err error, code string) {
			t.Helper()
			if !isCode(err, code) {
				t.Errorf("%s = %v", what, err)
			}
			if len(w.panes) != 1 || len(w.registry()) != 0 {
				t.Errorf("%s: abrió algo: %+v, %+v", what, w.panes, w.registry())
			}
		}
		_, err := w.up("nada", true)
		nothing("inexistente", err, "tunnel.not_found")

		w.ports = []uint16{18080}
		_, err = w.up("panel", true)
		nothing("puerto ocupado", err, "tunnel.port_in_use")
		if err != nil && !strings.Contains(err.Error(), "18080") {
			t.Errorf("no nombra el puerto: %v", err)
		}
		w.ports = nil

		w.clients = "CLIENT_ID ZELLIJ_PANE_ID RUNNING_COMMAND\n"
		_, err = w.up("panel", true)
		nothing("sin ventana", err, "tunnel.no_session")
		if err != nil && !strings.Contains(err.Error(), "yoby open "+w.ws) {
			t.Errorf("no sugiere abrir: %v", err)
		}
		w.clients = oneClient

		w.dropPanes = true
		_, err = w.up("panel", true)
		nothing("zellij no lo abre", err, "tunnel.open_failed")
		w.dropPanes = false

		release, err := localTarget{workspaceLockBase: w.lockBase()}.LockWorkspace("yoby-1000-" + w.ws)
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.up("panel", true)
		nothing("ocupado", err, "workspace.busy")
		release()

		w.docker.containers[0].Running = false
		_, err = w.up("panel", true)
		nothing("apagado", err, "workspace.not_running")
		if _, err := w.down("panel"); !isCode(err, "workspace.not_running") {
			t.Errorf("down apagado = %v", err)
		}
		// Un puente de `yoby forward` escucha en la IP del contenedor: no ocupa
		// el puerto del túnel.
		w.docker.containers[0].Running = true
		w.public = []uint16{18080}
		w.mustUp("panel")
	})
}

// «Confirmar un túnel de producción».
func TestTunnelConfirmation(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		if _, err := w.up("pedidos", false); !isCode(err, "tunnel.confirmation_required") || !strings.Contains(err.Error(), "db.interna:5432") || len(w.panes) != 1 {
			t.Fatalf("sin terminal = %v", err)
		}
		w.deps.interactive = func() bool { return true }
		if _, err := tunnelUpAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: "pedidos", JSON: true}, w.deps); !isCode(err, "tunnel.confirmation_required") {
			t.Fatalf("con --json = %v", err)
		}
		answer, prompt := "n", ""
		w.deps.ask = func(p string) (string, error) { prompt = p; return answer, nil }
		res, err := w.up("pedidos", false)
		if err != nil || res.Action != TunnelDidCancel || len(w.panes) != 1 || len(w.registry()) != 0 {
			t.Fatalf("que no = %+v, %v", res, err)
		}
		if !strings.Contains(prompt, "pedidos") || !strings.Contains(prompt, "db.interna:5432 por deploy@bastion") {
			t.Errorf("pregunta = %q", prompt)
		}
		answer = "s"
		if res, err := w.up("pedidos", false); err != nil || res.Action != TunnelDidOpen {
			t.Fatalf("que sí = %+v, %v", res, err)
		}
		// Uno que no es de producción no pregunta.
		prompt = ""
		if _, err := w.up("panel", false); err != nil || prompt != "" {
			t.Fatalf("panel = %v, preguntó %q", err, prompt)
		}
	})
}

// El registro va antes del panel: un corte nunca deja uno de producción sin
// señal; y si no llegó a abrirse, la próxima consulta lo limpia.
func TestTunnelUpCut(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		seen := false
		w.onPane = func(string) { seen = w.registry()["pedidos"].Production }
		w.mustUp("pedidos")
		if !seen {
			t.Error("el panel se abrió antes de anotarlo")
		}
		w.onPane = nil
		w.closeByHand("pedidos")
		// Un corte entre anotarlo y abrir el panel.
		reg := w.registry()
		if len(reg) != 1 {
			t.Fatalf("registro = %+v", reg)
		}
		// Con la exclusión de otro comando, no se limpia: puede ser él.
		release, err := localTarget{workspaceLockBase: w.lockBase()}.LockWorkspace("yoby-1000-" + w.ws)
		if err != nil {
			t.Fatal(err)
		}
		if i := w.list()["pedidos"]; i.State != workspace.TunnelConnecting || !i.Production || len(w.registry()) != 1 {
			t.Fatalf("mientras se abre = %+v", i)
		}
		release()
		if i := w.list()["pedidos"]; i.State != workspace.TunnelClosed || len(w.registry()) != 0 {
			t.Fatalf("después = %+v, %+v", i, w.registry())
		}
	})
}

// «Llave y servidor de un túnel»: las claves del target, en cada up.
func TestTunnelHostKeys(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		home := os.Getenv("HOME")
		if w.remote != nil {
			home = w.remote.targetHome
		} else {
			writeKnownHosts(t, "")
		}
		file := func(suffix string) string {
			data, err := os.ReadFile(filepath.Join(w.wsDir, "ssh", "tunnel-pedidos."+suffix))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		w.mustUp("pedidos")
		if c := file("config"); !strings.Contains(c, "StrictHostKeyChecking ask") || !strings.Contains(c, "/home/yoby/.ssh/known_hosts") || file("known_hosts") != "" {
			t.Errorf("sin conocerlo = %s", c)
		}
		// «Túnel agregado con el workspace abierto»: sin volver a abrirlo.
		if _, err := w.down("pedidos"); err != nil {
			t.Fatal(err)
		}
		key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
		writeFixture(t, filepath.Join(home, ".ssh", "known_hosts"), "bastion "+key+"\notro "+key+"\n", 0o600)
		w.mustUp("pedidos")
		if c := file("config"); !strings.Contains(c, "StrictHostKeyChecking yes") || strings.Contains(c, "/home/yoby/.ssh") || file("known_hosts") != "bastion "+key+"\n" {
			t.Errorf("conocido = %s, %q", c, file("known_hosts"))
		}
		// Un contenedor que no monta ssh/ no puede leerlo.
		if _, err := w.down("pedidos"); err != nil {
			t.Fatal(err)
		}
		w.docker.containers[0].Mounts = w.docker.containers[0].Mounts[:1]
		if _, err := w.up("pedidos", true); !isCode(err, "tunnel.open_failed") || !strings.Contains(err.Error(), "--recreate") {
			t.Errorf("sin el montaje = %v", err)
		}
		if _, err := w.up("panel", true); err != nil {
			t.Errorf("un comando propio no lo necesita: %v", err)
		}
	})
}

// «Quitarlo del proyecto» y la producción que se mantiene.
func TestTunnelDeclarationChanged(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos")
		w.declare(strings.Replace(twoTunnels, "production = true", "", 1))
		if i := w.list()["pedidos"]; !i.Production || i.State != workspace.TunnelOpen {
			t.Fatalf("lo era al abrirlo = %+v", i)
		}
		w.declare(strings.Replace(strings.Replace(twoTunnels, "[tunnels.pedidos]", "[tunnels.otro]", 1), "15432", "15433", 1))
		i := w.list()["pedidos"]
		if i.Declared || !i.Production || i.State != workspace.TunnelOpen || i.Port != 15432 || i.Destination == "" {
			t.Fatalf("sin declarar = %+v", i)
		}
		if res, err := w.down("pedidos"); err != nil || res.Action != TunnelDidClose || res.Port != 15432 {
			t.Fatalf("down = %+v, %v", res, err)
		}
		if _, still := w.list()["pedidos"]; still {
			t.Error("sigue en la lista")
		}
		// Lo es en la declaración aunque no lo fuera al abrirlo.
		w.mustUp("panel")
		w.declare(twoTunnels + "\n")
		w.declare(strings.Replace(twoTunnels, "port = 18080", "port = 18080\nproduction = true", 1))
		if i := w.list()["panel"]; !i.Production {
			t.Errorf("declarado después = %+v", i)
		}
	})
}

// Otro arranque del contenedor, el mismo o uno nuevo: quedan por reabrir
// hasta reabrirlos o cerrarlos.
func TestTunnelReopen(t *testing.T) {
	for _, id := range []string{"", "cid-nuevo"} {
		bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
			w.mustUp("panel")
			w.mustUp("pedidos")
			w.reboot(id)
			if got := w.states(); got != "panel=reopen pedidos=reopen" || len(w.registry()) != 2 {
				t.Fatalf("otro arranque = %s", got)
			}
			if i := w.list()["pedidos"]; i.Live() || !i.Production {
				t.Errorf("pedidos = %+v", i)
			}
			w.mustUp("panel")
			res, err := w.down("pedidos")
			if err != nil || res.Action != TunnelDidForget {
				t.Fatalf("olvidar = %+v, %v", res, err)
			}
			if got := w.states(); got != "panel=open pedidos=closed" {
				t.Fatalf("al final = %s", got)
			}
			// Apagado, cerrados; el registro sigue.
			w.docker.containers[0].Running = false
			if got := w.states(); got != "panel=closed pedidos=closed" || len(w.registry()) != 1 {
				t.Fatalf("apagado = %s, %+v", got, w.registry())
			}
		})
	}
}

// «Panel de una sesión anterior»: up lo cierra y abre el suyo.
func TestTunnelStalePane(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.panes = append(w.panes, workspace.SessionPane{ID: 3, TabID: 2, TabName: workspace.TunnelTab,
			Command: "sh -c x yoby-tunnel inst0 pedidos " + w.ws + " " + workspace.TunnelStateDir + "/pedidos ssh"})
		w.mustUp("pedidos")
		if len(w.panes) != 2 || w.panes[1].ID == 3 || w.panes[1].TabID != 2 {
			t.Fatalf("paneles = %+v", w.panes)
		}
	})
}

// «Cerrado a mano y apagado después»: antes de apagar, el registro se limpia;
// sin poder mirar los paneles, no se borra nada.
func TestWorkspaceStopSettlesTunnels(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("panel")
		w.mustUp("pedidos")
		w.closeByHand("panel")
		if _, err := w.stop(); err != nil {
			t.Fatal(err)
		}
		w.reboot("")
		if got := w.states(); got != "panel=closed pedidos=reopen" {
			t.Fatalf("después de apagar = %s", got)
		}
		w.mustUp("pedidos")
		w.noSession = true
		if _, err := w.stop(); err != nil {
			t.Fatal(err)
		}
		if len(w.registry()) != 1 {
			t.Errorf("borró sin mirar: %+v", w.registry())
		}
	})
}

// Sin una sesión que mirar no se borra nada del registro.
func TestTunnelListWithoutSession(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos")
		w.noSession = true
		if i := w.list()["pedidos"]; i.State != workspace.TunnelOpen {
			t.Errorf("con el envoltorio vivo = %+v", i)
		}
		w.alive["pedidos"], w.ports = false, nil
		if i := w.list()["pedidos"]; i.State != workspace.TunnelClosed || len(w.registry()) != 1 {
			t.Errorf("sin sesión = %+v, %+v", i, w.registry())
		}
	})
}

// `open --recreate` y `experience upgrade` también limpian el registro antes de
// quitar el contenedor.
func TestOpenRecreateSettlesTunnels(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("remoto=%v", remote), func(t *testing.T) {
			o := newOpenServices(t, remote, postgresFragment, "postgres:17")
			w := newTunnelsWorld(t, o.lifecycleFixture, twoTunnels)
			w.docker.containers[0].ImageID = testExperienceID
			w.mustUp("panel")
			w.mustUp("pedidos")
			w.closeByHand("panel")
			o.open(t, OpenOptions{Recreate: true})
			w.docker.mu.Lock()
			w.panes, w.instance = w.panes[:1], "inst2"
			w.docker.mu.Unlock()
			if got := w.states(); got != "panel=closed pedidos=reopen" {
				t.Fatalf("recreado = %s, %+v", got, w.registry())
			}
		})
	}
}

func TestApplyWorkspaceExperienceSettlesTunnels(t *testing.T) {
	f := newLifecycleFixture(t, false)
	w := newTunnelsWorld(t, f, twoTunnels)
	w.mustUp("panel")
	w.mustUp("pedidos")
	w.closeByHand("panel")
	c := w.docker.containers[0]
	change := &workspaceExperienceChange{root: filepath.Dir(filepath.Dir(w.wsDir)), dir: w.wsDir, id: mustID(t, w.ws), project: "yoby-1000-" + w.ws, observed: &c}
	// El registro de la experiencia no importa aquí: solo lo que pasa antes de
	// quitar el contenedor.
	_ = applyWorkspaceExperience(context.Background(), f.deps.open, change, change.effective)
	if reg := w.registry(); len(reg) != 1 || reg["pedidos"].Port != 15432 {
		t.Fatalf("registro = %+v", reg)
	}
	if len(w.docker.containers) != 0 {
		t.Error("no quitó el contenedor")
	}
}

// Un registro ilegible se dice en list, y no impide apagar.
func TestTunnelRegistryBroken(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		writeFixture(t, filepath.Join(w.wsDir, ".yoby", workspace.TunnelsFile), "{", 0o600)
		if _, err := tunnelListAt(context.Background(), w.fx.catalogDir, w.fx.localFile, w.ws, w.deps); !isCode(err, "workspace.invalid") {
			t.Errorf("list = %v", err)
		}
		if _, err := w.stop(); err != nil {
			t.Errorf("stop = %v", err)
		}
	})
}

func TestTunnelListText(t *testing.T) {
	code := 255
	text := TunnelListResult{Workspace: "api-fix", Project: "api", Tunnels: []TunnelInfo{
		{Name: "pedidos", Port: 15432, Destination: "db:5432 por b", Production: true, State: workspace.TunnelRetrying, Code: &code},
	}}.Text()
	for _, want := range []string{"pedidos", "127.0.0.1:15432", "reintentando (código 255)", "producción", "ya no está declarado"} {
		if !strings.Contains(text, want) {
			t.Errorf("falta %q en %q", want, text)
		}
	}
	if text := (TunnelListResult{Project: "api"}).Text(); !strings.Contains(text, "yoby project edit-tunnels api") {
		t.Errorf("sin túneles = %q", text)
	}
}

// fakeKittyWindows deja dos ventanas de kitty del workspace, sin lanzar nada.
func (w *tunnelsWorld) fakeKittyWindows() *windowRecorder {
	rec := &windowRecorder{}
	d := &w.deps.open
	d.hostApplier = rec
	d.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{KittyPath: "/x/kitty"} }
	d.runtimeDir = func() string { return "/run/user/1000" }
	d.kittySockets = func(_, ws string) []string { return []string{"/s/" + ws + "-2.sock", "/s/" + ws + "-1.sock"} }
	return rec
}

// ⏎ sobre un túnel abierto lleva a su panel: enfoca también el tab de la
// sesión, en la ventana más reciente.
func TestTunnelFocusWindow(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("panel")
		opts := TunnelOptions{Workspace: w.ws, Tunnel: "panel"}
		if res, err := tunnelFocusAt(context.Background(), w.fx.catalogDir, w.fx.localFile, opts, w.deps); err != nil || len(res.Warnings) != 1 {
			t.Fatalf("sin ventana = %+v, %v", res, err)
		}
		rec := w.fakeKittyWindows()
		res, err := tunnelFocusAt(context.Background(), w.fx.catalogDir, w.fx.localFile, opts, w.deps)
		if err != nil || len(res.Warnings) != 0 || len(rec.plans) != 1 {
			t.Fatalf("con ventana = %+v, %v, %+v", res, err, rec.plans)
		}
		if s, ok := rec.plans[0].Steps[0].(plan.KittyTabStep); !ok || !s.FocusOnly || s.MarkVar != "yoby_tab" || s.Mark != "workspace" || s.Socket != "/s/"+w.ws+"-2.sock" {
			t.Fatalf("paso = %+v", rec.plans[0].Steps)
		}
	})
}

// Pinta los tabs con las marcas de yoby en todas las ventanas del workspace, y
// los devuelve a su color. Sin una ventana, nada.
func TestControlTabColor(t *testing.T) {
	w := newTunnelsWorld(t, newLifecycleFixture(t, false), twoTunnels)
	rec := w.fakeKittyWindows()
	for _, red := range []bool{true, false} {
		rec.plans = nil
		if err := controlTabColor(context.Background(), w.ws, red, w.deps.open); err != nil {
			t.Fatal(err)
		}
		if len(rec.plans) != 1 || len(rec.plans[0].Steps) != 2 {
			t.Fatalf("planes = %+v", rec.plans)
		}
		for _, step := range rec.plans[0].Steps {
			if s, ok := step.(plan.KittyTabColorStep); !ok || s.Red != red || !slices.Equal(s.Vars, []string{"yoby_tab", "yoby_worktree"}) {
				t.Fatalf("paso = %+v", step)
			}
		}
	}
	rec.plans = nil
	w.deps.open.kittySockets = func(string, string) []string { return nil }
	if err := controlTabColor(context.Background(), w.ws, true, w.deps.open); err != nil || len(rec.plans) != 0 {
		t.Fatalf("sin ventana = %v, %+v", err, rec.plans)
	}
}

// Uno que era de producción al abrirlo y quedó por reabrir se confirma y se
// señala aunque ya no se declare así.
func TestTunnelReopenKeepsProduction(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos")
		w.reboot("")
		w.declare(strings.Replace(twoTunnels, "production = true", "", 1))
		if _, err := w.up("pedidos", false); !isCode(err, "tunnel.confirmation_required") {
			t.Fatalf("sin confirmar = %v", err)
		}
		w.mustUp("pedidos")
		if !w.list()["pedidos"].Production || !w.registry()["pedidos"].Production {
			t.Fatalf("perdió la señal: %+v", w.registry())
		}
		// Cerrado, vuelve a valer solo lo que declara.
		if _, err := w.down("pedidos"); err != nil {
			t.Fatal(err)
		}
		if res, err := w.up("pedidos", false); err != nil || res.Action != TunnelDidOpen || w.registry()["pedidos"].Production {
			t.Fatalf("después de cerrarlo = %+v, %v", res, err)
		}
	})
}

// La confirmación de una ventana vale para el destino que mostró.
func TestTunnelUpOnlyReviewed(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		shown := w.list()["pedidos"]
		up := func() (TunnelResult, error) {
			return tunnelUpAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: "pedidos", Yes: true, JSON: true, Reviewed: &shown}, w.deps)
		}
		w.declare(strings.Replace(twoTunnels, "db.interna:5432", "otra.interna:5432", 1))
		if _, err := up(); !isCode(err, "tunnel.changed") || !strings.Contains(err.Error(), "otra.interna:5432") || len(w.registry()) != 0 {
			t.Fatalf("otro destino = %v, %+v", err, w.registry())
		}
		w.declare(twoTunnels)
		if res, err := up(); err != nil || res.Action != TunnelDidOpen {
			t.Fatalf("el mismo = %+v, %v", res, err)
		}
	})
}

// Un panel del usuario que nombra el envoltorio en sus argumentos no se toca.
func TestTunnelLeavesOtherPanes(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.panes = append(w.panes, workspace.SessionPane{ID: 77, TabName: "trabajo", Command: "nvim yoby-tunnel README.md go.mod x y z"})
		w.mustUp("panel")
		if !slices.ContainsFunc(w.panes, func(p workspace.SessionPane) bool { return p.ID == 77 }) {
			t.Fatalf("cerró el panel del usuario: %q", w.actions)
		}
	})
}

// Tres destinos para el 15432, y uno en otro puerto.
const sharedTunnels = `[tunnels.pedidos-local]
to = "postgres:5432"
port = 15432

[tunnels.pedidos-qa]
via = "deploy@bastion"
to = "qa.interna:5432"
port = 15432

[tunnels.pedidos-prod]
via = "deploy@bastion"
to = "prod.interna:5432"
port = 15432
production = true

[tunnels.panel]
command = ["bash", "scripts/tunel.sh"]
port = 18080
`

// tunnelNames son los paneles de túneles abiertos.
func (w *tunnelsWorld) tunnelNames() string {
	live, _ := workspace.TunnelPanes(w.panes, w.instance)
	var out []string
	for name := range live {
		out = append(out, name)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// «Un solo túnel por puerto».
func TestTunnelReplace(t *testing.T) {
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("panel")
		if res := w.mustUp("pedidos-local"); res.Replaced != "" {
			t.Fatalf("sin nada que reemplazar = %+v", res)
		}
		// «De la base local a QA».
		res := w.mustUp("pedidos-qa")
		if res.Replaced != "pedidos-local" || res.State != workspace.TunnelOpen || !strings.Contains(res.Text(), "Reemplazó a pedidos-local") {
			t.Fatalf("a QA = %+v", res)
		}
		if got := w.states(); got != "panel=open pedidos-local=closed pedidos-prod=closed pedidos-qa=open" {
			t.Fatalf("en QA = %s", got)
		}
		if reg := w.registry(); len(reg) != 2 || reg["pedidos-qa"].Destination != "qa.interna:5432 por deploy@bastion:22" || w.ended != 1 {
			t.Fatalf("registro = %+v, %d", reg, w.ended)
		}
		// «Decir que no a producción»: la pregunta dice qué se cierra.
		w.deps.interactive = func() bool { return true }
		answer, prompt := "n", ""
		w.deps.ask = func(p string) (string, error) { prompt = p; return answer, nil }
		before := len(w.actions)
		if res, err := w.up("pedidos-prod", false); err != nil || res.Action != TunnelDidCancel || len(w.actions) != before || w.tunnelNames() != "panel pedidos-qa" {
			t.Fatalf("que no = %+v, %v, %s", res, err, w.tunnelNames())
		}
		for _, want := range []string{"127.0.0.1:15432 a prod.interna:5432", "Reemplaza a pedidos-qa", TunnelProductionNotice} {
			if !strings.Contains(prompt, want) {
				t.Errorf("falta %q en %q", want, prompt)
			}
		}
		answer = "s"
		if res, err := w.up("pedidos-prod", false); err != nil || res.Replaced != "pedidos-qa" {
			t.Fatalf("a producción = %+v, %v", res, err)
		}
		// «Salir de producción»: sin preguntar.
		prompt = ""
		if res, err := w.up("pedidos-qa", false); err != nil || prompt != "" || res.Replaced != "pedidos-prod" {
			t.Fatalf("salir = %+v, %v, %q", res, err, prompt)
		}
		if i := w.list(); i["pedidos-prod"].Live() || w.registry()["pedidos-prod"].Production {
			t.Fatalf("quedó señalado: %+v", w.registry())
		}
	})
}

// El anterior se cierra aunque reintente, y el nuevo sigue intentando si no
// conecta: yoby no vuelve al anterior.
func TestTunnelReplaceRetrying(t *testing.T) {
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.failing["pedidos-qa"], w.failing["pedidos-prod"] = true, true
		w.mustUp("pedidos-qa")
		res := w.mustUp("pedidos-prod")
		if res.State != workspace.TunnelRetrying || res.Replaced != "pedidos-qa" || w.tunnelNames() != "pedidos-prod" {
			t.Fatalf("prod = %+v, %s", res, w.tunnelNames())
		}
		// El puerto lo tiene otro programa, y no el que reintenta: no se cierra.
		w.ports = []uint16{15432}
		if _, err := w.up("pedidos-local", true); !isCode(err, "tunnel.port_in_use") || w.tunnelNames() != "pedidos-prod" {
			t.Fatalf("de otro programa = %v, %s", err, w.tunnelNames())
		}
	})
}

// Lo que falla después de cerrar el anterior lo dice, y repetir el comando
// alcanza.
func TestTunnelReplaceCut(t *testing.T) {
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos-local")
		w.dropPanes = true
		_, err := w.up("pedidos-qa", true)
		if !isCode(err, "tunnel.open_failed") || !strings.Contains(err.Error(), "se cerró pedidos-local") {
			t.Fatalf("sin panel = %v", err)
		}
		if got := w.states(); strings.Contains(got, "open") || len(w.registry()) != 0 {
			t.Fatalf("después = %s, %+v", got, w.registry())
		}
		w.dropPanes = false
		w.mustUp("pedidos-qa")
		// El puerto no queda libre.
		w.lingers["pedidos-qa"] = true
		if _, err := w.up("pedidos-local", true); !isCode(err, "tunnel.port_in_use") || !strings.Contains(err.Error(), "se cerró pedidos-qa") || w.tunnelNames() != "" {
			t.Fatalf("sigue en uso = %v, %s", err, w.tunnelNames())
		}
	})
}

// El que se reemplaza se busca por el puerto con que se abrió, y de los que
// quedaron por reabrir solo sigue uno por puerto.
func TestTunnelReplaceByOpenedPort(t *testing.T) {
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos-local")
		w.declare(strings.Replace(sharedTunnels, "to = \"postgres:5432\"\nport = 15432", "to = \"postgres:5432\"\nport = 15555", 1))
		if i := w.list()["pedidos-local"]; !i.Changed || i.Port != 15432 || i.State != workspace.TunnelOpen {
			t.Fatalf("puerto cambiado = %+v", i)
		}
		if res := w.mustUp("pedidos-qa"); res.Replaced != "pedidos-local" {
			t.Fatalf("a QA = %+v", res)
		}
		// Ahora son de puertos distintos.
		if res := w.mustUp("pedidos-local"); res.Replaced != "" || res.Port != 15555 {
			t.Fatalf("en otro puerto = %+v", res)
		}
		w.reboot("")
		w.mustUp("pedidos-prod")
		if got := w.states(); got != "panel=closed pedidos-local=reopen pedidos-prod=open pedidos-qa=closed" {
			t.Fatalf("después de reabrir = %s", got)
		}
	})
}

// «Cambiar el destino de uno abierto».
func TestTunnelChangedDeclaration(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos")
		w.declare(strings.Replace(twoTunnels, "db.interna", "otra.interna", 1))
		i := w.list()["pedidos"]
		if !i.Changed || i.Destination != "db.interna:5432 por deploy@bastion:22" || !strings.Contains(strings.Join(i.Notes(), " "), "ábrelo otra vez") {
			t.Fatalf("list = %+v", i)
		}
		if res, err := w.up("pedidos", false); err != nil || res.Action != TunnelWasOpen || !strings.Contains(res.Text(), "cambió") {
			t.Fatalf("up = %+v, %v", res, err)
		}
		if _, err := w.down("pedidos"); err != nil {
			t.Fatal(err)
		}
		w.mustUp("pedidos")
		if i := w.list()["pedidos"]; i.Changed || !strings.Contains(i.Destination, "otra.interna") {
			t.Fatalf("abierto otra vez = %+v", i)
		}
	})
}

// «Túnel directo a un servicio».
func TestTunnelToService(t *testing.T) {
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		// Sin declarar postgres no es un servicio, y no se avisa nada.
		if res := w.mustUp("pedidos-local"); len(res.Warnings) != 0 {
			t.Fatalf("sin servicios = %+v", res)
		}
		if a := w.actions[0]; !slices.Equal(a[len(a)-3:], []string{"socat", "TCP-LISTEN:15432,bind=127.0.0.1,fork,reuseaddr", "TCP:postgres:5432"}) {
			t.Fatalf("comando = %q", a)
		}
		if _, err := os.Stat(filepath.Join(w.wsDir, "ssh", "tunnel-pedidos-local.config")); err == nil {
			t.Error("escribió una configuración de ssh")
		}
		w.docker.images["postgres:17"] = []uint16{5432}
		w.declareServices(t, postgresFragment)
		i := w.list()["pedidos-local"]
		if i.Service != "postgres" || !i.ServiceOff || i.State != workspace.TunnelOpen || !strings.Contains(strings.Join(i.Notes(), " "), "postgres está apagado") {
			t.Fatalf("apagado = %+v", i)
		}
		if i := w.list()["pedidos-qa"]; i.Service != "" || i.ServiceOff {
			t.Errorf("por un bastión = %+v", i)
		}
		if _, err := w.down("pedidos-local"); err != nil {
			t.Fatal(err)
		}
		for range 2 { // Al abrirlo y con su panel ya abierto.
			if res, err := w.up("pedidos-local", false); err != nil || !strings.Contains(res.Text(), "yoby service start "+w.ws+" postgres") {
				t.Fatalf("up = %+v, %v", res, err)
			}
		}
		if w.serviceRunning("postgres") {
			t.Error("encendió el servicio")
		}
		if _, err := w.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		if i := w.list()["pedidos-local"]; i.Service != "postgres" || i.ServiceOff || i.State != workspace.TunnelOpen {
			t.Fatalf("encendido = %+v", i)
		}
	})
}

func TestTunnelReplaces(t *testing.T) {
	r := TunnelListResult{Tunnels: []TunnelInfo{
		{Name: "a", Port: 1, State: workspace.TunnelOpen}, {Name: "b", Port: 1, State: workspace.TunnelClosed}, {Name: "c", Port: 2, State: workspace.TunnelReopen},
		{Name: "d", Port: 2, State: workspace.TunnelClosed}}}
	for name, want := range map[string]string{"a": "", "b": "a", "c": "", "d": "", "nada": ""} {
		if got := r.Replaces(name); got != want {
			t.Errorf("%s reemplaza a %q, no a %q", name, got, want)
		}
	}
}

// Dos comandos que solo difieren en dónde se parten sus argumentos son
// distintos: la confirmación de uno no abre el otro, y la lista lo dice.
func TestTunnelReviewedArguments(t *testing.T) {
	const first = "[tunnels.guion]\ncommand = [\"bash\", \"tunel.sh\", \"equipo qa\", \"prod\"]\nport = 18080\nproduction = true\n"
	second := strings.Replace(first, `"equipo qa", "prod"`, `"equipo", "qa prod"`, 1)
	bothTunnelWorlds(t, first, func(t *testing.T, w *tunnelsWorld) {
		shown := w.list()["guion"]
		up := func() error {
			_, err := tunnelUpAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: "guion", Yes: true, JSON: true, Reviewed: &shown}, w.deps)
			return err
		}
		w.declare(second)
		if err := up(); !isCode(err, "tunnel.changed") || len(w.registry()) != 0 {
			t.Fatalf("otros argumentos = %v", err)
		}
		w.declare(first)
		if err := up(); err != nil {
			t.Fatal(err)
		}
		w.declare(second)
		if i := w.list()["guion"]; !i.Changed || i.Destination != shown.Destination {
			t.Errorf("cambiado = %+v", i)
		}
	})
}

// Volver a abrir solo lo pendiente nunca deshace lo que el usuario eligió
// después para ese puerto.
func TestTunnelReopenKeepsChoice(t *testing.T) {
	reopen := func(w *tunnelsWorld, name string) TunnelResult {
		w.t.Helper()
		res, err := tunnelUpAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TunnelOptions{Workspace: w.ws, Tunnel: name, JSON: true, Reopen: true}, w.deps)
		if err != nil {
			w.t.Fatal(err)
		}
		return res
	}
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.mustUp("pedidos-local")
		w.mustUp("panel")
		w.reboot("")
		if res := reopen(w, "panel"); res.Action != TunnelDidOpen {
			t.Fatalf("pendiente = %+v", res)
		}
		w.mustUp("pedidos-qa")
		if res := reopen(w, "pedidos-local"); res.Action != TunnelDidCancel || w.tunnelNames() != "panel pedidos-qa" {
			t.Fatalf("con otro elegido = %+v, %s", res, w.tunnelNames())
		}
		// Pendiente en otro puerto, y ahora declarado en el del elegido.
		w.reboot("")
		w.declare(strings.Replace(sharedTunnels, "18080", "15432", 1))
		w.mustUp("pedidos-qa")
		if res := reopen(w, "panel"); res.Action != TunnelDidCancel || w.tunnelNames() != "pedidos-qa" {
			t.Fatalf("con otro puerto = %+v, %s", res, w.tunnelNames())
		}
	})
}

// Un túnel abierto a un servicio apagado lo sigue diciendo si su declaración
// cambia o desaparece: lleva adonde se abrió.
func TestTunnelServiceOffAfterChange(t *testing.T) {
	bothTunnelWorlds(t, sharedTunnels, func(t *testing.T, w *tunnelsWorld) {
		w.docker.images["postgres:17"] = []uint16{5432}
		w.declareServices(t, postgresFragment)
		w.mustUp("pedidos-local")
		for _, declared := range []string{strings.Replace(sharedTunnels, "postgres:5432", "otro:5432", 1), strings.Replace(sharedTunnels, "pedidos-local", "otro-nombre", 1)} {
			w.declare(declared)
			if i := w.list()["pedidos-local"]; i.Service != "postgres" || !i.ServiceOff || i.Destination != "postgres:5432" {
				t.Errorf("abierto = %+v", i)
			}
		}
	})
}
