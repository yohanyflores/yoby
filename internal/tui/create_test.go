package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// createWS abre el formulario de workspace con n, escribe la rama y, si se
// da, el nombre, y acepta.
func (h *harness) createWS(branch, name string) {
	h.t.Helper()
	h.keys("n")
	h.keys("tab", "tab")
	if got := h.fieldAt(); got != "rama" {
		h.t.Fatalf("campo = %s, quiero rama", got)
	}
	h.typeText(branch)
	h.keys("tab")
	if name != "" {
		for range len([]rune(h.m.form.get("nombre"))) {
			h.keys("backspace")
		}
		h.typeText(name)
	}
	h.acceptForm()
}

// acceptForm va a «crear», pasando por el ícono y la semilla, y acepta.
func (h *harness) acceptForm() {
	h.t.Helper()
	for i := 0; h.fieldAt() != "crear"; i++ {
		if i > 20 {
			h.t.Fatal("no se llega a crear")
		}
		h.keys("tab")
	}
	h.keys("enter")
}

func actionIDs(m *model) []string {
	var out []string
	for _, a := range m.actions() {
		out = append(out, a.id)
	}
	return out
}

// Valores sugeridos: el proyecto del elegido, el target de esta máquina, la
// identidad fija si es una sola y el nombre con la rama; escrito a mano, el
// nombre ya no sigue a la rama.
func TestCreateSuggestions(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.keys("n")
	f := h.m.form
	if f.get("proyecto") != "pagos" || f.get("target") != "laptop" || f.get("identidad") != "trabajo" || !f.field("identidad").fixed {
		t.Fatalf("sugeridos = %v", f.values())
	}
	h.keys("tab", "tab")
	h.typeText("login")
	if got := f.get("nombre"); got != "pagos-login" {
		t.Fatalf("nombre = %q, quiero pagos-login", got)
	}
	h.keys("tab")
	for range len("pagos-login") {
		h.keys("backspace")
	}
	h.typeText("pruebas")
	h.keys("shift+tab")
	h.typeText("-2")
	if got := f.get("nombre"); got != "pruebas" {
		t.Fatalf("nombre = %q, quiero pruebas", got)
	}
}

// Un proyecto que no permite ninguna identidad lo dice y no se acepta; sin
// servidores que ofrecer, se nombra yoby target add.
func TestCreateBlocked(t *testing.T) {
	f := dayFake()
	f.project("docs2", "acme")
	f.projects[len(f.projects)-1].Identities = nil
	h := newHarness(t, f, 120, 36)
	h.keys("n")
	for h.m.form.get("proyecto") != "docs2" {
		h.keys("right")
	}
	h.mustShow("El proyecto docs2 no permite ninguna identidad.")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if len(f.list(&f.checks)) != 0 || h.m.form == nil {
		t.Fatalf("se aceptó: checks %v", f.list(&f.checks))
	}

	f2 := newFake()
	f2.project("pagos", "acme")
	f2.thisMachine = ""
	h = newHarness(t, f2, 120, 36)
	h.keys("n")
	h.mustShow("No hay servidores que ofrecer", "`yoby", "target add`")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if len(f2.list(&f2.checks)) != 0 {
		t.Fatalf("se aceptó sin targets")
	}
}

// Sin proyectos, n empieza por el de proyecto y al crearlo sigue el de
// workspace con ese proyecto puesto.
func TestCreateWithoutProjects(t *testing.T) {
	f := newFake()
	f.extraTargets = []string{"laptop"}
	h := newHarness(t, f, 120, 36)
	h.keys("n")
	if h.m.form == nil || h.m.form.kind != formProject {
		t.Fatalf("n sin proyectos: form %+v", h.m.form)
	}
	h.typeText("pagos")
	h.keys("tab", "tab", "space")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if h.m.form == nil || h.m.form.kind != formWorkspace || h.m.form.get("proyecto") != "pagos" {
		t.Fatalf("no siguió el de workspace con pagos: %+v", h.m.form)
	}
}

// «nuevo proyecto…» al final del campo proyecto: pasar por ella no la abre,
// la barra dice que ⏎ la abre, no se acepta con ella puesta, y al crear el
// proyecto vuelve el formulario con él puesto y sin perder la rama.
func TestCreateNewProjectFromWorkspaceForm(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.keys("n", "tab", "tab")
	h.typeText("login")
	h.keys("shift+tab", "shift+tab")
	for h.m.form.get("proyecto") != newProjectOpt {
		h.keys("right")
	}
	if h.m.form.kind != formWorkspace {
		t.Fatal("pasar por la opción abrió el formulario de proyecto")
	}
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "⏎ nuevo proyecto") {
		t.Fatalf("barra = %q", bottom)
	}
	// Aceptar con ella puesta no crea.
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if got := h.fieldAt(); got != "proyecto" || len(f.list(&f.checks)) != 0 {
		t.Fatalf("se aceptó con nuevo proyecto: campo %s", got)
	}
	h.keys("enter")
	if h.m.form.kind != formProject || h.m.form.back == nil {
		t.Fatalf("⏎ no abrió el de proyecto: %+v", h.m.form)
	}
	// Cancelar vuelve sin cambios.
	h.keys("esc")
	if h.m.form.kind != formWorkspace || h.m.form.get("rama") != "login" {
		t.Fatalf("esc no volvió al de workspace: %+v", h.m.form.values())
	}
	h.keys("enter")
	h.typeText("cobros")
	h.keys("tab", "tab", "space")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	fm := h.m.form
	if fm == nil || fm.kind != formWorkspace || fm.get("proyecto") != "cobros" || fm.get("rama") != "login" || fm.get("nombre") != "cobros-login" {
		t.Fatalf("no volvió con cobros: %+v", fm)
	}
}

// Crear sin bloquear: la búsqueda se quita, la fila nueva aparece elegida
// diciendo que se crea, sin otras acciones, el usuario sigue usando el
// manager y al terminar se abre su ventana.
func TestCreateAndOpen(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.keys("/")
	h.typeText("ap")
	h.keys("down", "up")
	if h.m.search == "" || h.m.selected != "api" {
		t.Fatalf("búsqueda %q, elegido %q", h.m.search, h.m.selected)
	}
	h.createWS("login", "")
	if h.m.search != "" {
		t.Fatalf("la búsqueda sigue: %q", h.m.search)
	}
	if h.m.selected != "pagos-login" {
		t.Fatalf("elegido = %q", h.m.selected)
	}
	h.mustShow("pagos-login", "creándose…", "creando", "lleva")
	for _, id := range actionIDs(h.m) {
		if slices.Contains([]string{"act:open", "act:open-new", "act:stop", "act:delete", "act:accounts", "act:inbox", "act:settings", "act:reform", "act:dismiss"}, id) {
			t.Fatalf("la fila que se crea ofrece %s", id)
		}
	}
	h.keys("right")
	if h.m.ficha != nil {
		t.Fatal("→ abrió la ficha de una fila que se crea")
	}
	if got := f.list(&f.creates); !slices.Equal(got, []string{"pagos-login"}) {
		t.Fatalf("creates = %v", got)
	}
	// Mientras tanto, abrir otro.
	h.choose("web")
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"web"}) {
		t.Fatalf("aperturas = %v", got)
	}
	f.release("create:pagos-login")
	h.settle()
	if got := f.list(&f.opened); !slices.Equal(got, []string{"web", "pagos-login"}) {
		t.Fatalf("aperturas al terminar = %v", got)
	}
	if e := h.m.entries["pagos-login"]; e == nil || e.pending != nil || e.state != commands.WorkspaceRunning {
		t.Fatalf("pagos-login = %+v", e)
	}
}

// Si la llave pide su passphrase, se repite con la terminal cedida; no si
// el workspace ya no está a la vista.
func TestCreatePassphrase(t *testing.T) {
	f := dayFake()
	f.createErrOnce["pagos-login"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	e := h.m.entries["pagos-login"]
	if h.execs != 1 || e == nil || e.action == nil || !e.action.ceded {
		t.Fatalf("terminal cedida %d veces, fila %+v", h.execs, e)
	}

	f = dayFake()
	f.createErrOnce["pagos-login"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
	f.gate("create:pagos-login")
	h = newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.filterTo("globex")
	f.release("create:pagos-login")
	h.settle()
	if h.execs != 0 {
		t.Fatalf("se cedió la terminal por lo oculto: %d", h.execs)
	}
	h.mustNotShow("pagos-login")
}

// createOn crea un workspace del proyecto elegido en target, con nombre name.
func (h *harness) createOn(target, name string) {
	h.t.Helper()
	h.keys("n", "tab")
	for i := 0; h.m.form.get("target") != target; i++ {
		if i > 10 {
			h.t.Fatalf("el formulario no ofrece %s: %v", target, h.m.form.field("target").opts)
		}
		h.keys("right")
	}
	h.keys("tab", "tab")
	for range len([]rune(h.m.form.get("nombre"))) {
		h.keys("backspace")
	}
	h.typeText(name)
	h.acceptForm()
	if h.m.entries[name] == nil {
		h.t.Fatalf("no empezó la creación de %s", name)
	}
}

// filterTo pone el filtro con solo label.
func (h *harness) filterTo(labels ...string) {
	h.t.Helper()
	h.keys("f")
	for i, l := range h.m.catalogLabels() {
		h.m.labelAt = i
		if h.m.marked[l] != slices.Contains(labels, l) {
			h.keys("space")
		}
	}
	h.keys("enter")
}

// Si cambia el filtro mientras se crea, al terminar no se abre nada, no se
// cede la terminal y la pantalla no lo nombra.
func TestCreateFilterChangesWhileCreating(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.filterTo("globex")
	h.mustNotShow("pagos-login")
	f.release("create:pagos-login")
	h.settle()
	if got := f.list(&f.opened); len(got) != 0 || h.execs != 0 {
		t.Fatalf("aperturas %v, terminal %d", got, h.execs)
	}
	h.mustNotShow("pagos-login")
	// Quedó creado: al quitar el filtro se ve.
	h.filterTo()
	h.mustShow("pagos-login")
}

// Una creación sin registrar en un servidor que solo tiene workspaces de otro
// cliente no se ve con el filtro, ni mientras se crea ni después del fallo:
// no se nombra, no se consulta su target y vuelve al quitar el filtro.
func TestCreateUnregisteredAndFilter(t *testing.T) {
	t.Run("servidor de otro cliente mientras se crea", func(t *testing.T) {
		f := newFake()
		f.project("pagos", "acme")
		f.project("infra", "globex")
		f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
		f.workspace("infra", "infra", "vps", commands.WorkspaceRunning, hoursAgo(2))
		f.gate("create:pagos-vps")
		f.createErrOnce["pagos-vps"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
		h := newHarness(t, f, 120, 36)
		h.choose("api")
		h.createOn("vps", "pagos-vps")
		before := len(f.list(&f.queried))
		h.filterTo("acme")
		h.mustNotShow("pagos-vps", "vps")
		if got := f.list(&f.queried)[before:]; slices.Contains(got, "vps") {
			t.Fatalf("se consultó vps con el filtro: %v", got)
		}
		// Falla pidiendo la passphrase: oculta, no se cede la terminal.
		f.release("create:pagos-vps")
		h.settle()
		if h.execs != 0 {
			t.Fatalf("se cedió la terminal por lo oculto: %d", h.execs)
		}
		h.mustNotShow("pagos-vps", "vps")
		h.filterTo()
		h.mustShow("pagos-vps")
	})
	t.Run("servidor de otro cliente después del fallo", func(t *testing.T) {
		f := newFake()
		f.project("pagos", "acme")
		f.project("infra", "globex")
		f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
		f.workspace("infra", "infra", "vps", commands.WorkspaceRunning, hoursAgo(2))
		f.createErr["pagos-vps"] = cmdErr("workspace.create_failed", "no se pudo clonar pagos-repo")
		h := newHarness(t, f, 120, 36)
		h.choose("api")
		h.createOn("vps", "pagos-vps")
		if e := h.m.entries["pagos-vps"]; !failedCreate(e) {
			t.Fatalf("pagos-vps = %+v", e)
		}
		h.filterTo("acme")
		h.mustNotShow("pagos-vps", "vps")
		h.filterTo()
		h.choose("pagos-vps")
		h.mustShow("pagos-vps", "no se pudo clonar")
	})
	t.Run("proyecto oculto mientras se crea", func(t *testing.T) {
		f := dayFake()
		f.gate("create:pagos-login")
		h := newHarness(t, f, 120, 36)
		h.createWS("login", "")
		h.filterTo("globex")
		h.mustNotShow("pagos-login")
		if slices.Contains(actionIDs(h.m), "act:reform") {
			t.Fatal("se ofrece volver al formulario de lo oculto")
		}
		f.release("create:pagos-login")
		h.settle()
	})
}

// Creación fallida sin registrar: el error en la vista previa, ⏎ vuelve al
// formulario con los mismos datos, espacio la quita, y ninguna otra acción.
// Reintentar con el mismo nombre reemplaza la fila.
func TestCreateFailed(t *testing.T) {
	f := dayFake()
	f.createErrOnce["pagos-login"] = cmdErr("workspace.create_failed", "no se pudo clonar pagos-repo: repository not found")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	e := h.m.entries["pagos-login"]
	if !failedCreate(e) {
		t.Fatalf("pagos-login = %+v", e)
	}
	h.mustShow("No se pudo crear", "repository not found", "⏎ vuelve al formulario")
	if slices.ContainsFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "pagos-login" }) {
		t.Fatal("quedó en el catálogo")
	}
	acts := actionIDs(h.m)
	for _, id := range []string{"act:open", "act:open-new", "act:stop", "act:delete", "act:accounts", "act:inbox", "act:settings", "act:terminal"} {
		if slices.Contains(acts, id) {
			t.Fatalf("la fila fallida ofrece %s: %v", id, acts)
		}
	}
	if !slices.Contains(acts, "act:reform") || !slices.Contains(acts, "act:dismiss") {
		t.Fatalf("acciones = %v", acts)
	}
	h.keys("enter")
	fm := h.m.form
	if fm == nil || fm.get("proyecto") != "pagos" || fm.get("target") != "laptop" || fm.get("rama") != "login" || fm.get("nombre") != "pagos-login" {
		t.Fatalf("⏎ no volvió con los datos: %+v", fm)
	}
	// Reintentar con el mismo nombre.
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if got := f.list(&f.creates); !slices.Equal(got, []string{"pagos-login", "pagos-login"}) {
		t.Fatalf("creates = %v", got)
	}
	n := 0
	for id := range h.m.entries {
		if id == "pagos-login" {
			n++
		}
	}
	if e := h.m.entries["pagos-login"]; n != 1 || e.pending != nil {
		t.Fatalf("pagos-login = %+v", e)
	}
}

// Quitarla de la lista: sale y queda elegido otro.
func TestCreateFailedDismiss(t *testing.T) {
	f := dayFake()
	f.createErr["pagos-login"] = cmdErr("workspace.create_failed", "no se pudo clonar")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.menuDo("quitar")
	if h.m.entries["pagos-login"] != nil || h.m.selected == "pagos-login" || h.m.selectedEntry() == nil {
		t.Fatalf("no se quitó: elegido %q", h.m.selected)
	}
}

// Una conexión SSH que falla se repite con t, en la terminal.
func TestCreateFailedSSH(t *testing.T) {
	f := dayFake()
	f.createErr["pagos-login"] = cmdErr("target.ssh_failed", "ssh: connect to host laptop: Connection refused")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	if !slices.Contains(actionIDs(h.m), "act:terminal") {
		t.Fatalf("no ofrece t: %v", actionIDs(h.m))
	}
	h.keys("t")
	if h.execs != 1 {
		t.Fatalf("terminal cedida %d veces", h.execs)
	}
}

// Si se cortó después de registrarse, es la fila del catálogo con el error y
// cómo completarlo, sin quitar ni volver al formulario.
func TestCreateRegisteredFailure(t *testing.T) {
	f := dayFake()
	f.registerOnErr["pagos-login"] = true
	f.createErr["pagos-login"] = cmdErr("target.ssh_failed", "se cortó la conexión\nel workspace pagos-login quedó registrado en el catálogo; ejecuta `yoby open pagos-login` para completar su estructura y sus repositorios")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	e := h.m.entries["pagos-login"]
	if e == nil || e.pending != nil || e.failure == nil {
		t.Fatalf("pagos-login = %+v", e)
	}
	h.mustShow("La creación no terminó", "quedó registrado")
	acts := actionIDs(h.m)
	if slices.Contains(acts, "act:reform") || slices.Contains(acts, "act:dismiss") || !slices.Contains(acts, "act:open") {
		t.Fatalf("acciones = %v", acts)
	}
	// Una consulta posterior no la quita.
	h.keys("r")
	if h.m.entries["pagos-login"] == nil {
		t.Fatal("la consulta quitó la fila registrada")
	}
}

// Una recarga no quita la fila mientras se crea ni con un fallo de creación.
func TestCreateSurvivesRefresh(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.keys("r")
	if h.m.entries["pagos-login"] == nil {
		t.Fatal("la consulta quitó la fila que se crea")
	}
	f.createErr["pagos-login"] = cmdErr("workspace.create_failed", "no se pudo clonar")
	f.release("create:pagos-login")
	h.settle()
	h.keys("r")
	if !failedCreate(h.m.entries["pagos-login"]) {
		t.Fatal("la consulta quitó la creación fallida")
	}
}

// Salir con una creación en curso: esperar no la abre al terminar; cancelar
// espera el resultado, no abre nada y lo sin registrar no queda.
func TestCreateQuit(t *testing.T) {
	for _, key := range []string{"e", "c"} {
		f := dayFake()
		f.gate("create:pagos-login")
		h := newHarness(t, f, 120, 36)
		h.createWS("login", "")
		h.keys("q")
		if h.m.mode != modeQuit || h.quit {
			t.Fatalf("%s: q no preguntó: modo %v", key, h.m.mode)
		}
		h.mustShow("Hay 1 en curso")
		h.keys(key)
		if key == "e" {
			if h.quit {
				t.Fatal("e: salió sin esperar")
			}
			f.release("create:pagos-login")
		}
		h.until("salir", func() bool { return h.quit })
		if got := f.list(&f.opened); len(got) != 0 || h.execs != 0 {
			t.Fatalf("%s: aperturas %v, terminal %d", key, got, h.execs)
		}
		registered := slices.ContainsFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "pagos-login" })
		if registered != (key == "e") {
			t.Fatalf("%s: registrado = %v", key, registered)
		}
	}
}

// ctrl+c con el formulario abierto y una creación en curso: pregunta, y lo
// que valida después no reabre el formulario ni pisa la pregunta.
func TestCreateCtrlCInForm(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	// Otro formulario, con su validación retenida.
	f.gate("check:pagos-otra")
	h.keys("n", "tab", "tab")
	h.typeText("otra")
	h.acceptForm()
	if got := f.list(&f.checks); !slices.Contains(got, "pagos-otra") || !h.m.form.busy {
		t.Fatalf("no se validó: %v", got)
	}
	// Validando, esc no cancela a medias.
	h.keys("esc")
	if h.m.form == nil {
		t.Fatal("esc cerró el formulario mientras valida")
	}
	h.send(keyMsgCtrl('c'))
	if h.m.mode != modeQuit || h.m.form != nil {
		t.Fatalf("modo %v, form %v", h.m.mode, h.m.form)
	}
	// La validación termina con la pregunta abierta: no la pisa ni crea.
	f.release("check:pagos-otra")
	h.settle()
	if h.m.mode != modeQuit || h.m.form != nil || h.m.entries["pagos-otra"] != nil {
		t.Fatalf("la validación tardía: modo %v, form %v", h.m.mode, h.m.form)
	}
	h.keys("esc")
	if h.m.mode != modeList {
		t.Fatalf("esc: modo %v", h.m.mode)
	}
	f.release("create:pagos-login")
	h.settle()
}

// Una creación que termina con la pregunta de salir abierta no abre su
// ventana ni cede la terminal, tampoco para la passphrase.
func TestCreateEndsWhileAskingToQuit(t *testing.T) {
	for _, pass := range []bool{false, true} {
		f := dayFake()
		f.gate("create:pagos-login")
		if pass {
			f.createErrOnce["pagos-login"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
		}
		h := newHarness(t, f, 120, 36)
		h.createWS("login", "")
		h.keys("q")
		if h.m.mode != modeQuit {
			t.Fatalf("q: modo %v", h.m.mode)
		}
		f.release("create:pagos-login")
		h.settle()
		if got := f.list(&f.opened); len(got) != 0 || h.execs != 0 {
			t.Fatalf("passphrase %v: aperturas %v, terminal %d", pass, got, h.execs)
		}
		if h.m.mode != modeQuit {
			t.Fatalf("passphrase %v: la pregunta se cerró", pass)
		}
	}
}

// Si después del fallo no se puede leer el catálogo, no se sabe si quedó
// registrada: no se ofrece repetir ni quitar, y la consulta lo resuelve.
func TestCreateRegistrationUnknown(t *testing.T) {
	for _, registered := range []bool{true, false} {
		f := dayFake()
		f.registerOnErr["pagos-login"] = registered
		f.createErr["pagos-login"] = cmdErr("target.ssh_failed", "se cortó la conexión")
		h := newHarness(t, f, 120, 36)
		f.mu.Lock()
		f.rereadErr = cmdErr("catalog.load_failed", "no se pudo leer el catálogo")
		f.mu.Unlock()
		h.createWS("login", "")
		e := h.m.entries["pagos-login"]
		if e == nil || e.pending == nil || !e.pending.unknown {
			t.Fatalf("registrado %v: pagos-login = %+v", registered, e)
		}
		acts := actionIDs(h.m)
		for _, id := range []string{"act:reform", "act:dismiss", "act:terminal", "act:open"} {
			if slices.Contains(acts, id) {
				t.Fatalf("registrado %v: con el registro incierto ofrece %s", registered, id)
			}
		}
		h.mustShow("r vuelve a consultar")
		h.keys("enter")
		if h.m.form != nil {
			t.Fatal("⏎ volvió al formulario con el registro incierto")
		}
		h.keys("r")
		e = h.m.entries["pagos-login"]
		if registered {
			if e == nil || e.pending != nil || e.failure == nil {
				t.Fatalf("la consulta no lo hizo fila del catálogo: %+v", e)
			}
			if acts := actionIDs(h.m); slices.Contains(acts, "act:reform") || slices.Contains(acts, "act:dismiss") {
				t.Fatalf("acciones = %v", acts)
			}
		} else if !failedCreate(e) {
			t.Fatalf("la consulta no confirmó que no quedó: %+v", e)
		}
	}
}

// Un doble clic en una creación fallida hace lo de ⏎: vuelve al formulario.
func TestCreateFailedDoubleClick(t *testing.T) {
	f := dayFake()
	f.createErr["pagos-login"] = cmdErr("workspace.create_failed", "no se pudo clonar")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.clickOn("row", "pagos-login")
	h.clickOn("row", "pagos-login")
	if h.m.form == nil || h.m.form.get("rama") != "login" {
		t.Fatalf("el doble clic no volvió al formulario: %+v", h.m.form)
	}
}

// Con un filtro que no deja filas, el aviso de lo que ya no está no nombra
// la creación oculta.
func TestCreateHiddenNotNamed(t *testing.T) {
	f := newFake()
	f.project("pagos", "acme")
	f.project("vacio", "globex")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.filterTo("globex")
	h.keys("space")
	f.release("create:pagos-login")
	h.settle()
	h.mustNotShow("pagos-login", "api")
}

// ctrl+c desde el selector del formulario y esc a la pregunta: vuelve al
// formulario con lo escrito, sin dejarlo huérfano.
func TestPickerCtrlCKeepsForm(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab", "tab", "tab")
	h.send(keyMsgCtrl('f'))
	h.send(keyMsgCtrl('c'))
	if h.m.mode != modeQuit {
		t.Fatalf("modo %v", h.m.mode)
	}
	h.keys("esc", "esc")
	if h.m.mode != modeForm || h.m.form == nil || h.m.form.get("nombre") != "cobros" || h.m.picking() {
		t.Fatalf("modo %v, form %+v", h.m.mode, h.m.form)
	}
	f.release("create:pagos-login")
	h.settle()
}

// 2.ª ronda: ⏎ desde la búsqueda sobre una creación fallida abre su
// formulario, a la vista.
func TestCreateFailedFromSearch(t *testing.T) {
	f := dayFake()
	f.createErr["pagos-login"] = cmdErr("workspace.create_failed", "no se pudo clonar")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.keys("/")
	h.typeText("pagos-log")
	h.keys("enter")
	if h.m.form == nil || h.m.mode != modeForm || h.m.search != "" {
		t.Fatalf("formulario %v, modo %v, búsqueda %q", h.m.form != nil, h.m.mode, h.m.search)
	}
	h.mustShow("nuevo workspace")
}

// La fila que se crea muestra el ícono que devolvió la validación, y al
// reintentar una creación fallida se conservan la familia y la semilla
// elegidas (ADR-0042).
func TestCreateKeepsChosenIcon(t *testing.T) {
	f := prFake()
	f.createErrOnce["pr-32-x"] = cmdErr("workspace.create_failed", "no se pudo clonar")
	h := newHarness(t, f, 120, 36)
	h.keys("n")
	fm := h.m.form
	for h.fieldAt() != "nombre" {
		h.keys("tab")
	}
	for range len(fm.get("nombre")) {
		h.keys("backspace")
	}
	h.typeText("pr-32-x")
	h.keys("tab", "right")
	style := fm.get("icono")
	h.keys("tab")
	for range len(fm.get("semilla")) {
		h.keys("backspace")
	}
	h.typeText("remoto")
	h.acceptForm()
	h.settle()
	e := h.m.entries["pr-32-x"]
	if !failedCreate(e) || e.icon != style+":remoto" {
		t.Fatalf("fila = %+v", e)
	}
	// Reintentar vuelve al formulario con lo elegido.
	if cmd := h.m.reform(e); cmd != nil {
		h.do(cmd)
	}
	h.settle()
	fm = h.m.form
	if fm == nil || fm.get("icono") != style || fm.get("semilla") != "remoto" || !fm.styled || !fm.seeded {
		t.Fatalf("formulario = %+v", fm)
	}
	h.keys("right")
	if fm.get("icono") != style {
		t.Fatal("la familia elegida siguió al proyecto")
	}
}
