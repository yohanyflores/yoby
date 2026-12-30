package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// ctlServices es api con postgres encendido, oracle a pedido y s3 con dos
// puertos.
func ctlServices() *fake {
	f := ctlFakeAPI()
	c := f.ctlf()
	c.services = []commands.ServiceInfo{
		{Name: "postgres", Image: "postgres:17", Ports: []uint16{5432}, Auto: true, Declared: true, State: "running", Data: true},
		{Name: "oracle", Image: "gvenzl/oracle-free:23", Ports: []uint16{}, Declared: true, State: "stopped"},
		{Name: "s3", Image: "minio/minio", Ports: []uint16{9000, 9001}, Auto: true, Declared: true, State: "running"},
	}
	c.output["postgres"] = "arrancando\nlisto para conexiones\n"
	return f
}

// toServices va a la sección y elige name.
func (h *ctlHarness) toServices(name string) {
	h.t.Helper()
	h.keys("6")
	if h.c.sec != secServices {
		h.t.Fatalf("sección = %v", h.c.sec)
	}
	i := slices.IndexFunc(h.c.svcs.res.Services, func(s commands.ServiceInfo) bool { return s.Name == name })
	if i < 0 {
		h.t.Fatalf("no está %s: %+v", name, h.c.svcs.res)
	}
	h.c.rows[secServices] = i
}

// did son las acciones de servicios y túneles que corrió el control.
func (h *ctlHarness) did() []string {
	var out []string
	for _, c := range h.calls() {
		switch verb, _, _ := strings.Cut(c, " "); verb {
		case "start", "stop", "restart", "logs", "reset", "compose", "up", "down", "focus":
			out = append(out, c)
		}
	}
	return out
}

func (h *ctlHarness) mustDo(want ...string) {
	h.t.Helper()
	if got := h.did(); !slices.Equal(got, want) {
		h.t.Fatalf("acciones = %q, quiero %q", got, want)
	}
	if got := h.f.list(&h.f.ctlf().prompts); len(got) != 0 {
		h.t.Fatalf("corrieron con preguntas: %q", got)
	}
}

// «Encender uno a pedido»: la fila dice que arranca mientras el resto del
// control sigue, y después, que está encendido.
func TestControlServiceStart(t *testing.T) {
	f := ctlServices()
	f.gate("start:oracle")
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("oracle")
	h.mustShow("● postgres", "encendido", "○ oracle", "apagado", "a pedido", "postgres:17 · puerto 5432", "puertos 9000, 9001")
	h.keys("enter")
	h.mustShow("oracle arrancando…")
	// Sin bloquear: otra acción de la misma sección, y otras secciones. La
	// misma no se repite.
	h.keys("enter")
	h.keys("esc")
	h.toServices("postgres")
	h.keys("s")
	h.mustDo("start oracle", "logs oracle", "stop postgres")
	h.keys("1", "6")
	f.release("start:oracle")
	h.settle()
	h.mustShow("● oracle", "○ postgres", "Encendido en api: oracle.")
	h.toServices("oracle")
	h.keys("R")
	h.mustDo("start oracle", "logs oracle", "stop postgres", "restart oracle")
}

// La sección se vuelve a consultar cada 5 s; con fallas o desactualizado se
// distingue por la forma y el color, y sin servicios dice cómo declararlos.
func TestControlServiceStates(t *testing.T) {
	f := ctlServices()
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("postgres")
	code := 3
	f.mu.Lock()
	c := f.ctlfLocked()
	c.services[0].State, c.services[0].Code = "failed", &code
	c.services[2].Outdated = true
	c.services[1].StaleData = true
	c.services = append(c.services, commands.ServiceInfo{Name: "viejo", Image: "redis:7", State: "starting"})
	f.mu.Unlock()
	h.tick()
	h.mustShow("✕ postgres", "con fallas (código 3)", "◆ s3", "encendido, desactualizado", "◐ viejo", "ya no está declarado", "otra contraseña")
	marks := map[string]bool{}
	for _, s := range h.c.svcs.res.Services {
		d := serviceDot(s)
		marks[d.t+fmt.Sprint(d.st.GetForeground())] = true
	}
	if len(marks) != 4 {
		t.Errorf("marcas = %v", marks)
	}
	// Uno que ya no se declara no se enciende ni se vacía.
	h.toServices("viejo")
	for _, a := range h.c.serviceActions() {
		if strings.HasPrefix(a.id, "svc:start") || strings.HasPrefix(a.id, "svc:reset") || strings.HasPrefix(a.id, "svc:restart") {
			t.Errorf("ofrece %s", a.id)
		}
	}
	f.mu.Lock()
	f.ctlfLocked().services = nil
	f.mu.Unlock()
	h.tick()
	h.mustShow("no declara servicios", "Pulsa e")

	// Una consulta que falla lo dice, y no deja actuar sobre lo de antes.
	f.mu.Lock()
	f.ctlfLocked().errs["services"] = cmdErr("target.ssh_failed", "no se pudo conectar")
	f.mu.Unlock()
	h.tick()
	h.mustShow("No se pudieron leer los servicios", "no se pudo conectar")
}

// «Reenviar la base»: en la pestaña de reenvíos, y la fila muestra dónde.
func TestControlServiceForward(t *testing.T) {
	f := ctlServices()
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("postgres")
	h.keys("f")
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api postgres:5432") {
		t.Fatalf("reenvíos = %v", got)
	}
	f.mu.Lock()
	f.ctlfLocked().services[0].Forwards = []commands.LiveForward{{Service: "postgres", Port: 5432, Local: 5433, State: "ready"}}
	f.mu.Unlock()
	h.tick()
	h.mustShow("5432 → 127.0.0.1:5433")
}

// «Dos puertos»: pregunta cuál; sin ninguno conocido, pide el número.
func TestControlServiceForwardAsks(t *testing.T) {
	f := ctlServices()
	h := newCtlHarness(t, f, 100, 30)
	windows := func() []string {
		return slices.DeleteFunc(f.list(&f.misef().fwdCalls), func(c string) bool { return !strings.HasPrefix(c, "window") })
	}
	h.toServices("s3")
	h.keys("f")
	h.mustShow("qué puerto de s3", "reenviar el 9000", "reenviar el 9001")
	if len(windows()) != 0 {
		t.Fatalf("reenvió sin preguntar: %v", windows())
	}
	h.keys("down", "enter")
	if got := windows(); !slices.Equal(got, []string{"window api s3:9001"}) {
		t.Fatalf("reenvíos = %v", got)
	}

	f.mu.Lock()
	f.ctlfLocked().services[1].State = "running"
	f.mu.Unlock()
	h.tick()
	h.toServices("oracle")
	h.keys("f")
	h.mustShow("no conoce los puertos de oracle")
	h.keys("enter") // vacío cancela
	h.keys("f")
	h.typeText("99999")
	h.keys("enter")
	h.mustShow("Eso no es un puerto")
	// Con el cursor: se corrige en el medio.
	h.keys("f")
	h.typeText("151")
	h.keys("left")
	h.typeText("2")
	h.keys("enter")
	if got := windows(); !slices.Equal(got, []string{"window api s3:9001", "window api oracle:1521"}) {
		t.Fatalf("reenvíos = %v", got)
	}
}

// La salida, con las últimas líneas al día y sin dejar de vigilar lo demás.
// «Producción mientras se ve una salida».
func TestControlServiceLogs(t *testing.T) {
	f := ctlServices()
	f.ctlf().tunnels = []commands.TunnelInfo{{Name: "pedidos", Port: 15432, Destination: "db.interna:5432", Production: true, Declared: true, State: "closed"}}
	h := newCtlHarness(t, f, 100, 24)
	h.toServices("postgres")
	h.keys("enter")
	h.mustShow("salida de postgres", "listo para conexiones")
	h.mustNotShow("PRODUCCIÓN")

	var long strings.Builder
	for i := range 200 {
		fmt.Fprintf(&long, "línea %d\n", i)
	}
	f.mu.Lock()
	f.ctlfLocked().output["postgres"] = long.String() + "\x1b[31mrojo\x1b[0m\tfin\n"
	f.ctlfLocked().tunnels[0].State = "open"
	f.mu.Unlock()
	h.tick()
	h.mustShow("PRODUCCIÓN: pedidos", "línea 199", `\x1b[31mrojo\x1b[0m fin`)
	h.mustNotShow("línea 100")
	h.keys("up")
	h.mustNotShow("fin ")
	h.keys("home")
	h.mustShow("al día cada 5 s\n\nlínea 0\nlínea 1\n")
	h.keys("end")
	h.mustShow("línea 199")

	// Los puertos se siguen vigilando.
	f.mu.Lock()
	f.misefLocked().ports["api"] = append(f.misefLocked().ports["api"],
		commands.ListenedPort{Port: 5173, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}})
	f.mu.Unlock()
	h.tickNet()
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api 5173") {
		t.Fatalf("reenvíos = %v", got)
	}
	h.keys("esc")
	h.mustNotShow("salida de postgres")
	n := len(h.did())
	h.tick()
	if len(h.did()) != n {
		t.Errorf("sigue leyendo la salida: %q", h.did())
	}
	h.toServices("oracle")
	h.keys("o")
	h.mustShow("oracle todavía no se encendió en api")
}

// «Vaciar»: la ventana nombra el servicio y lo que se borra; solo ⏎ lo hace.
func TestControlServiceReset(t *testing.T) {
	f := ctlServices()
	f.ctlf().reset = commands.ServiceResetResult{Volumes: []string{"yoby-api-postgres-data"}, Running: true}
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("postgres")
	h.keys("v")
	h.mustShow("vaciar postgres", "yoby-api-postgres-data", "Se borran los datos de postgres en api")
	h.keys("esc")
	h.mustDo("reset postgres")
	h.keys("v", "enter")
	h.mustDo("reset postgres", "reset postgres", "reset postgres yes")
	// Lo que se borra es lo que mostró la ventana.
	if r := f.ctlf().resetReviewed; r == nil || !slices.Equal(r.Volumes, []string{"yoby-api-postgres-data"}) {
		t.Fatalf("revisado = %+v", r)
	}

	// Un corte al vaciar no se repite solo: t vuelve a revisar.
	f.mu.Lock()
	f.ctlfLocked().errs["reset"] = cmdErr("target.ssh_failed", "se cortó")
	f.mu.Unlock()
	h.keys("v")
	h.mustShow("se cortó", "revisar los datos de postgres")
	if h.c.dlg != nil || h.c.busy[serviceKey("postgres")] != "" {
		t.Fatalf("ventana %+v, en curso %v", h.c.dlg, h.c.busy)
	}
}

// Una acción que falla se dice, y la fila deja de estar en curso.
func TestControlServiceFails(t *testing.T) {
	f := ctlServices()
	f.ctlf().errs["start"] = cmdErr("service.start_failed", "oracle terminó con código 1")
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("oracle")
	h.keys("enter")
	h.mustShow("oracle terminó con código 1", "○ oracle")
	if h.c.busy[serviceKey("oracle")] != "" {
		t.Fatal("quedó en curso")
	}
	// Con el contenedor apagado no enciende, y lo dice.
	h.c.entry().state = commands.WorkspaceStopped
	n := len(h.did())
	h.keys("enter")
	if len(h.did()) != n {
		t.Fatalf("encendió con el workspace apagado: %q", h.did())
	}
}

// La barra de siete secciones entra en 80 columnas, con sus números.
func TestControlSevenSections(t *testing.T) {
	f := ctlServices()
	h := newCtlHarness(t, f, 80, 24)
	h.mustShow("1 puertos", "2 tareas", "3 wt", "4 repos", "5 inbox", "6 servicios", "7 túneles")
	for i, s := range ctlSections {
		h.keys(fmt.Sprint(i + 1))
		if h.c.sec != s {
			t.Fatalf("%d → %v", i+1, h.c.sec)
		}
		h.screen()
	}
	h.keys("right")
	if h.c.sec != ctlSections[0] {
		t.Fatalf("→ desde la última = %v", h.c.sec)
	}
	// Con « ajustes » no entran los nombres completos.
	h.keys("a")
	h.mustShow("1 puertos", "2 tareas", "3 wt", "4 repos", "5 inbox", "6 serv", "7 túneles", "ajustes")
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.mustShow("3 worktrees", "6 servicios", "7 túneles")
}

func TestHardWrap(t *testing.T) {
	if got := hardWrap("  ab  cd", 4); !slices.Equal(got, []string{"  ab", "  cd"}) {
		t.Errorf("tramos = %q", got)
	}
	if got := hardWrap("", 4); !slices.Equal(got, []string{""}) {
		t.Errorf("vacía = %q", got)
	}
}

// Uno con fallas que sigue corriendo se puede apagar y reiniciar; uno que
// terminó, o apagado con otra configuración, reiniciar.
func TestControlServiceFailedActions(t *testing.T) {
	f := ctlServices()
	code := 1
	c := f.ctlf()
	c.services[0].State, c.services[0].Running = "failed", true
	c.services[1].State, c.services[1].Code = "failed", &code
	c.services[2].State, c.services[2].Outdated = "stopped", true
	h := newCtlHarness(t, f, 100, 30)
	for name, want := range map[string]string{"postgres": "enter f s R v p e c", "oracle": "enter o R v p e c", "s3": "enter o R v p e c"} {
		h.toServices(name)
		var keys []string
		for _, a := range h.c.serviceActions() {
			keys = append(keys, a.key)
		}
		if got := strings.Join(keys, " "); got != want {
			t.Errorf("%s = %q, quiero %q", name, got, want)
		}
	}
	h.toServices("postgres")
	h.keys("s")
	h.mustDo("stop postgres")
}

// «Editar los servicios desde el control»: abre el editor con la terminal
// cedida, también sin ningún servicio, y cuenta cómo terminó.
func TestControlServicesEdit(t *testing.T) {
	f := ctlServices()
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("postgres")
	h.mustShow("e editar")
	f.misef().editFileWarn = []string{"yoby decide por su cuenta ports del servicio postgres"}
	seq := h.c.svcs.seq
	h.keys("e")
	if got := f.list(&f.misef().editCalls); !slices.Equal(got, []string{"services:pagos"}) {
		t.Fatalf("ediciones = %q", got)
	}
	h.mustShow("Guardado projects/pagos/services", "Aviso: yoby decide por su cuenta ports")
	if h.c.svcs.seq == seq {
		t.Error("no volvió a leer los servicios")
	}
	f.misef().editFileWarn, f.misef().editFileErr = nil, commands.NewError(commands.CategoryGeneral, "services.unsupported", "postgres: build no se admite")
	h.keys("m")
	h.mustShow("editar services.yaml de pagos")
	h.keys("esc", "e")
	h.mustShow("build no se admite")

	f.mu.Lock()
	f.ctlfLocked().services = nil
	f.misefLocked().editFileErr = nil
	f.mu.Unlock()
	h.keys("r")
	h.mustShow("no declara servicios", "e editar")
	h.keys("e")
	if got := f.list(&f.misef().editCalls); len(got) != 3 {
		t.Errorf("sin servicios = %q", got)
	}
	// Solo en esta sección.
	h.keys("4", "e")
	if got := f.list(&f.misef().editCalls); len(got) != 3 {
		t.Errorf("en otra sección = %q", got)
	}
}

// «Cambiar cuándo arranca un servicio desde el control»: sin editor, y sin
// encenderlo ni apagarlo.
func TestControlServiceStartMode(t *testing.T) {
	f := ctlServices()
	h := newCtlHarness(t, f, 100, 30)
	h.toServices("postgres")
	h.keys("p")
	h.mustShow("postgres de pagos es a pedido", "a pedido")
	h.toServices("oracle")
	h.keys("m")
	h.mustShow("arrancar oracle con el workspace")
	h.keys("esc", "p")
	h.mustShow("oracle de pagos arranca con el workspace")
	if got, want := h.saved(), []string{"service pagos postgres manual", "service pagos oracle auto"}; !slices.Equal(got, want) {
		t.Fatalf("guardado = %q, quiero %q", got, want)
	}
	h.mustDo()

	// Uno que ya no se declara no lo tiene, y un error no cambia nada.
	f.mu.Lock()
	c := f.ctlfLocked()
	c.services[2].Declared = false
	c.errs["project-service"] = commands.NewError(commands.CategoryGeneral, "services.edit_unsupported", "usa yoby project edit-services pagos")
	f.mu.Unlock()
	h.keys("r")
	h.toServices("s3")
	h.keys("p")
	h.toServices("oracle")
	h.keys("p")
	h.mustShow("usa yoby project edit-services pagos")
	if got := h.saved(); len(got) != 2 {
		t.Errorf("guardado = %q", got)
	}
}

// «Ver el compose final»: los dos archivos, desde el principio y para
// recorrerlos, con lo que falta aplicar; se leen al abrirlos y con r.
func TestControlServicesCompose(t *testing.T) {
	f := ctlServices()
	var long strings.Builder
	for i := range 60 {
		fmt.Fprintf(&long, "      VAR_%d: \"%d\"\n", i, i)
	}
	f.ctlf().compose = commands.ServiceConfigResult{Workspace: "api", Project: "pagos",
		Files: []commands.ComposeFileView{
			{Name: "compose.json", Path: "/r/workspaces/api/.yoby/compose.json", About: "el contenedor del workspace", YAML: "services:\n  workspace:\n    init: true\n"},
			{Name: "services.json", Path: "/r/workspaces/api/.yoby/services.json", About: "los servicios", YAML: "services:\n  postgres:\n    environment:\n      POSTGRES_PASSWORD: ${YOBY_PASSWORD}\n" + long.String()},
		},
		Warnings: []string{"postgres se creó con otra configuración"}}
	h := newCtlHarness(t, f, 80, 24)
	h.toServices("postgres")
	h.keys("c")
	h.mustShow("Aviso: postgres se creó con otra configuración", "compose.json el contenedor del workspace",
		"/r/workspaces/api/.yoby/compose.json", "workspace:\ninit: true", "services.json los servicios", "POSTGRES_PASSWORD: ${YOBY_PASSWORD}")
	h.mustNotShow("VAR_59", "oracle")
	h.keys("end")
	h.mustShow("VAR_59")
	h.mustNotShow("Aviso:")
	h.keys("up")
	h.mustNotShow("VAR_59")
	h.keys("home")
	h.mustShow("Aviso:")
	// Ni solo ni con las teclas del servicio que quedó debajo.
	h.tick()
	h.keys("s", "R", "enter")
	h.mustDo("compose")
	h.keys("r")
	h.mustDo("compose", "compose")
	h.keys("esc")
	h.mustShow("○ oracle")

	// Desde el menú, y también sin servicios declarados.
	f.mu.Lock()
	f.ctlfLocked().services = nil
	f.mu.Unlock()
	h.tick()
	h.keys("m")
	h.mustShow("ver el compose final de api")
	h.keys("down", "enter")
	h.mustShow("compose.json el contenedor del workspace")

	h.keys("esc")
	f.mu.Lock()
	f.ctlfLocked().errs["compose"] = cmdErr("services.invalid", "oracle: build no se admite")
	f.mu.Unlock()
	h.keys("c")
	h.mustShow("No se pudo armar el compose: oracle: build no se admite")
}

// Copiar la salida o el compose enteros, sin secuencias de control: el control
// captura el mouse.
func TestControlServicesCopy(t *testing.T) {
	f := ctlServices()
	var long strings.Builder
	for i := range 100 {
		fmt.Fprintf(&long, "línea %d\n", i)
	}
	f.ctlf().output["postgres"] = long.String() + "\x1b[31mrojo\n"
	f.ctlf().compose = commands.ServiceConfigResult{Workspace: "api", Files: []commands.ComposeFileView{{Name: "compose.json", About: "el workspace", YAML: "services: {}\n"}}}
	h := newCtlHarness(t, f, 80, 24)
	copied := func() string {
		t.Helper()
		got := f.list(&f.ctlf().copied)
		if len(got) == 0 {
			t.Fatal("no copió nada")
		}
		return got[len(got)-1]
	}
	h.toServices("postgres")
	h.keys("enter")
	h.mustShow("y copiar")
	h.keys("y")
	h.mustShow("Copiado: la salida de postgres.", "rojo")
	if got := copied(); got != long.String()+`\x1b[31mrojo`+"\n" {
		t.Fatalf("copió %q", got)
	}
	h.keys("up")
	h.mustNotShow("Copiado")
	h.keys("esc", "c", "y")
	h.mustShow("Copiado: el compose de api.", "compose.json el workspace")
	if got := copied(); got != "# compose.json: el workspace\nservices: {}\n" {
		t.Fatalf("copió %q", got)
	}
	f.mu.Lock()
	f.ctlfLocked().noClipboard = true
	f.mu.Unlock()
	h.keys("y")
	h.mustShow("No se copió: este host no tiene un portapapeles")

	// Sin salida, no toca el portapapeles.
	n := len(f.list(&f.ctlf().copied))
	h.keys("esc")
	h.toServices("oracle")
	h.keys("o", "y")
	h.mustNotShow("Copiado")
	if len(f.list(&f.ctlf().copied)) != n {
		t.Error("copió una salida vacía")
	}
}
