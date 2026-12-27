package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// targetsFake es dayFake con vps-2, un servidor sin workspaces.
func targetsFake() *fake {
	f := dayFake()
	f.extraTargets = []string{"vps-2"}
	f.admin().targetInfo["vps"] = &fakeTarget{ssh: "vps", root: "~/yoby"}
	return f
}

// admCalls son las llamadas de administrar que empiezan con prefix.
func admCalls(f *fake, prefix string) []string {
	var out []string
	for _, c := range f.list(&f.admin().admCalls) {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// Estados de la lista: sin consultar sin conectarse, y no responde si la
// consulta de sus workspaces falló.
func TestAdminTargetStatus(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps-2")
	h.mustShow("vps-2", "sin consultar")
	if slices.Contains(f.list(&f.queried), "vps-2") || len(admCalls(f, "target check")) > 0 {
		t.Fatalf("se conectó a vps-2: consultas %v, pruebas %v", f.list(&f.queried), admCalls(f, "target check"))
	}
	if _, text, _ := h.m.targetStatus("vps"); text != "no responde" {
		t.Fatalf("vps = %q", text)
	}
	if _, text, _ := h.m.targetStatus("laptop"); text != "responde" {
		t.Fatalf("laptop = %q", text)
	}
}

// r prueba en segundo plano: probando…, sin una segunda a la vez, y las
// cuatro comprobaciones al terminar.
func TestAdminTargetCheck(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	f.gate("check:laptop")
	h.keys("r")
	h.mustShow("probando…")
	h.keys("right", "r")
	if got := admCalls(f, "target check"); len(got) != 1 {
		t.Fatalf("pruebas = %v", got)
	}
	f.release("check:laptop")
	h.settle()
	h.mustShow("✓ conexión", "✓ docker", "✓ compose", "✓ git", "listo")
	if c := h.m.checks["laptop"]; c == nil || c.running {
		t.Fatalf("la prueba no terminó: %+v", c)
	}
}

// Sin plugin de compose: conexión, docker y git pasan, compose falla, y el
// servidor queda incompleto.
func TestAdminTargetCheckIncomplete(t *testing.T) {
	f := targetsFake()
	res := allChecks("laptop")
	res.Checks[2] = commands.TargetCheckItem{Name: commands.TargetCheckCompose, Status: commands.TargetCheckFailed, Code: "compose.unavailable", Message: "Docker no tiene el plugin de compose"}
	f.admin().checkRes["laptop"] = res
	f.admin().checkErrs["laptop"] = cmdErr("compose.unavailable", "El target laptop no tiene todo lo que yoby necesita")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("r")
	h.mustShow("✓ conexión", "✓ docker", "✕ compose", "Docker no tiene el plugin de compose", "✓ git", "incompleto")
}

// Con una passphrase, la prueba falla y ofrece t, que la repite con la
// terminal cedida.
func TestAdminTargetCheckTerminal(t *testing.T) {
	f := targetsFake()
	res := commands.TargetCheckResult{ID: "vps", Checks: []commands.TargetCheckItem{
		{Name: commands.TargetCheckConnection, Status: commands.TargetCheckFailed, Code: "target.ssh_failed", Message: "ssh no pudo conectarse a vps: falta la passphrase"},
		{Name: commands.TargetCheckDocker, Status: commands.TargetCheckSkipped},
		{Name: commands.TargetCheckCompose, Status: commands.TargetCheckSkipped},
		{Name: commands.TargetCheckGit, Status: commands.TargetCheckSkipped},
	}}
	f.admin().checkRes["vps"] = res
	f.admin().checkErrs["vps"] = cmdErr("target.ssh_failed", "El target vps no tiene todo lo que yoby necesita")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("r")
	h.mustShow("✕ conexión", "falta la passphrase", "no responde", "t la repite con la terminal")
	if !h.m.canCheckInTerminal("vps") {
		t.Fatal("no ofrece t")
	}
	h.keys("t")
	if h.execs != 1 {
		t.Fatalf("t no cedió la terminal: %d", h.execs)
	}
}

// Una respuesta que llega cuando el servidor ya no está a la vista no se
// muestra.
func TestAdminTargetCheckLate(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	f.gate("check:vps")
	h.keys("r")
	h.filterTo("acme")
	f.release("check:vps")
	h.settle()
	if h.m.checks["vps"] != nil {
		t.Fatalf("quedó la prueba de un servidor oculto: %+v", h.m.checks["vps"])
	}
	h.mustNotShow("vps")
}

// En la pestaña workspaces, ⏎ lleva a la ficha del workspace y esc vuelve.
func TestAdminTargetToWorkspace(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("laptop")
	h.keys("right", "right")
	h.mustShow("api", "docs", "notas", "web", "No se puede borrar mientras tenga workspaces")
	h.keys("j", "enter")
	if h.m.mode != modeFicha || h.m.ficha.ws != "docs" {
		t.Fatalf("⏎ no abrió la ficha de docs: modo %v", h.m.mode)
	}
	h.keys("esc")
	if h.m.mode != modeAdmin || h.m.adm.col != 2 || h.m.adm.tab != 1 || h.m.adminSel() != "laptop" {
		t.Fatalf("esc: modo %v, columna %d, pestaña %d, elegido %q", h.m.mode, h.m.adm.col, h.m.adm.tab, h.m.adminSel())
	}
	// Sin workspaces, la pestaña lo dice.
	h.keys("esc")
	h.adminPick("vps-2")
	h.keys("right", "right")
	h.mustShow("No tiene workspaces.")
}

// typeField escribe en el campo key, después de borrar lo que tenía.
func (h *harness) typeField(key, text string) {
	h.t.Helper()
	f := h.m.form
	for i := 0; f.current() == nil || f.current().key != key; i++ {
		if i > 20 {
			h.t.Fatalf("el formulario no tiene el campo %s", key)
		}
		h.keys("tab")
	}
	for range []rune(f.current().value) {
		h.keys("backspace")
	}
	h.typeText(text)
}

// Servidor nuevo: se crea con target add, queda elegido y se prueba.
func TestAdminTargetNew(t *testing.T) {
	f := targetsFake()
	f.admin().hosts = []string{"vps-1", "vps-3", "otro"}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("n")
	if h.m.mode != modeForm || h.m.form.kind != formTarget {
		t.Fatalf("n no abrió el formulario: modo %v", h.m.mode)
	}
	h.mustShow("nuevo servidor", "alias SSH", "raíz")
	h.typeField("nombre", "vps-3")
	h.typeField("ssh", "vps")
	h.mustShow("vps-1", "vps-3")
	h.mustNotShow("otro")
	h.keys("down", "down", "enter")
	if got := h.m.form.get("ssh"); got != "vps-3" {
		t.Fatalf("la sugerencia elegida dejó %q", got)
	}
	f.gate("check:vps-3")
	h.acceptForm()
	if got := admCalls(f, "target add"); !slices.Equal(got, []string{"target add vps-3 ssh=vps-3 root="}) {
		t.Fatalf("llamadas = %v", got)
	}
	if h.m.form != nil || h.m.adminSel() != "vps-3" {
		t.Fatalf("form %v, elegido %q", h.m.form != nil, h.m.adminSel())
	}
	h.keys("right")
	h.mustShow("probando…")
	f.release("check:vps-3")
	h.settle()
}

// Un alias que empieza con «-»: el error en su campo, y nada escrito.
func TestAdminTargetInvalidAlias(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("n")
	h.typeField("nombre", "vps-4")
	h.typeField("ssh", "-oProxyCommand=x")
	h.acceptForm()
	fm := h.m.form
	if fm == nil || fm.field("ssh").err == "" || fm.current().key != "ssh" {
		t.Fatalf("el error no quedó en el alias: %+v", fm)
	}
	h.mustShow("no puede empezar con «-»")
	if slices.Contains(f.extraTargets, "vps-4") {
		t.Fatal("se creó vps-4")
	}
}

// Cambiar la raíz de un servidor con workspaces: el error en la raíz, con
// los workspaces a la vista y los ocultos contados.
func TestAdminTargetRootInUse(t *testing.T) {
	f := targetsFake()
	f.workspace("api-pagos", "pagos", "vps", commands.WorkspaceRunning, hoursAgo(1))
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("e")
	h.mustShow("editar vps")
	h.typeField("raíz", "/srv/otra")
	h.acceptForm()
	x := h.m.form.field("raíz")
	if !strings.Contains(x.err, "api-pagos y uno más fuera del filtro") {
		t.Fatalf("error de la raíz = %q", x.err)
	}
	h.mustNotShow("infra")
}

// Editar sin cambios cierra sin llamar al comando; cambiar el alias olvida
// la prueba.
func TestAdminTargetEdit(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("e")
	if h.m.form.field("nombre").fixed != true {
		t.Fatal("el nombre no es fijo al editar")
	}
	h.acceptForm()
	if h.m.form != nil || len(admCalls(f, "target edit")) != 0 {
		t.Fatalf("una edición sin cambios llamó al comando: %v", admCalls(f, "target edit"))
	}
	h.mustShow("no había nada que cambiar en vps")
	h.keys("r")
	if _, text, _ := h.m.targetStatus("vps"); text != "listo" {
		t.Fatalf("vps = %q después de probar", text)
	}
	h.keys("e")
	h.typeField("ssh", "vps-nuevo")
	h.acceptForm()
	if got := admCalls(f, "target edit"); !slices.Equal(got, []string{"target edit vps ssh=vps-nuevo"}) {
		t.Fatalf("llamadas = %v", got)
	}
	if _, text, _ := h.m.targetStatus("vps"); text == "listo" {
		t.Fatal("cambiar el alias no olvidó la prueba")
	}
	h.keys("right")
	h.mustShow("sin probar", "alias SSH vps-nuevo")
}

// «Esta máquina» solo si local.toml no declara otra; una declarada no se
// desmarca.
func TestAdminTargetThisMachine(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("n")
	if h.m.form.field("esta") != nil {
		t.Fatal("ofrece «esta máquina» con laptop declarada")
	}
	h.keys("esc")
	h.keys("e")
	if x := h.m.form.field("esta"); x == nil || !x.fixed || x.value != "sí" {
		t.Fatalf("laptop: campo esta máquina = %+v", x)
	}
	h.keys("esc")

	// Sin máquina declarada, se ofrece y se puede marcar.
	f = targetsFake()
	f.thisMachine = ""
	h = newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("n")
	if x := h.m.form.field("esta"); x == nil || x.fixed || x.value != "no" {
		t.Fatalf("sin máquina declarada: campo = %+v", x)
	}
}

// Sin filtro sugiere los Host; con uno, nada.
func TestAdminTargetSuggestFilter(t *testing.T) {
	f := targetsFake()
	f.admin().hosts = []string{"globex-prod"}
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindTargets)
	h.keys("n")
	h.typeField("ssh", "g")
	if x := h.m.form.field("ssh"); len(x.opts) > 0 {
		t.Fatalf("con un filtro sugiere %v", x.opts)
	}
	h.mustNotShow("globex-prod")
}

// Crear con un filtro un servidor que queda fuera: se dice nombrándolo, la
// lista no lo muestra y no se prueba.
func TestAdminTargetNewHidden(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindTargets)
	h.keys("n")
	h.typeField("nombre", "vps-3")
	h.typeField("ssh", "vps-3")
	h.acceptForm()
	h.mustShow("vps-3 creado; queda fuera del filtro")
	if len(admCalls(f, "target check")) != 0 {
		t.Fatalf("probó un servidor oculto: %v", admCalls(f, "target check"))
	}
	h.keys("enter")
	h.mustNotShow("vps-3")
}

// Si el filtro cambia antes del resultado y oculta lo guardado, el aviso no
// lo nombra.
func TestAdminTargetEditOtherFilter(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("e")
	h.typeField("ssh", "globex-prod")
	f.gate("save:vps")
	h.acceptForm()
	// El formulario está guardando: el filtro cambia por otro lado.
	h.m.applyFilter([]string{"acme"})
	f.release("save:vps")
	h.settle()
	h.mustShow("Se guardó un servidor que queda fuera del filtro")
	h.mustNotShow("vps", "globex-prod")
}

// Borrar un servidor sin workspaces: la confirmación empieza en «cancelar»
// y al final dice lo que queda.
func TestAdminTargetDelete(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("space")
	for _, it := range h.m.menu() {
		if it.id == "adm:delete" {
			t.Fatal("ofrece borrar laptop, que tiene workspaces")
		}
	}
	h.keys("esc")
	h.adminPick("vps-2")
	h.keys("space", "d", "enter")
	h.mustShow("¿Borrar el servidor vps-2?", "no toca la máquina")
	if h.m.admConfirm == nil || h.m.admConfirm.yes {
		t.Fatal("la confirmación no empieza en cancelar")
	}
	h.keys("enter")
	if len(admCalls(f, "target delete")) != 0 {
		t.Fatal("cancelar borró")
	}
	h.keys("space", "d", "enter", "right", "enter")
	if got := admCalls(f, "target delete"); !slices.Equal(got, []string{"target delete vps-2"}) {
		t.Fatalf("llamadas = %v", got)
	}
	h.mustShow("Servidor vps-2 borrado", "/srv/yoby-vps-2")
	h.keys("enter")
	if slices.Contains(h.m.adminRows(kindTargets), "vps-2") {
		t.Fatal("la lista sigue mostrando vps-2")
	}
}

// Sin servidores, la lista ofrece n.
func TestAdminTargetEmpty(t *testing.T) {
	f := newFake()
	f.thisMachine = ""
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.mustShow("No hay servidores a", "la vista.", "n crea el primero")
	h.keys("n")
	if h.m.form == nil || h.m.form.kind != formTarget {
		t.Fatal("n no abrió el formulario de servidor")
	}
}

// Editar el alias mientras se prueba corta esa prueba, que ya no vale, y
// no deja lanzar otra hasta que termina.
func TestAdminTargetEditWhileChecking(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	f.gate("check:vps")
	h.keys("r")
	h.keys("e")
	h.typeField("ssh", "vps-nuevo")
	h.acceptForm()
	// Sin cortarla, seguiría esperando en su compuerta.
	h.until("la prueba anterior termina", func() bool { return h.m.checks["vps"] == nil })
	h.settle()
	if n := f.blocked.Load(); n != 0 {
		t.Fatalf("la prueba anterior no se cortó: %d esperando", n)
	}
	f.release("check:vps")
	h.keys("r")
	h.settle()
	if got := admCalls(f, "target check"); len(got) != 2 {
		t.Fatalf("pruebas = %v", got)
	}
	if _, text, _ := h.m.targetStatus("vps"); text != "listo" {
		t.Fatalf("vps = %q", text)
	}
}

// La prueba que dejó de valer corta su conexión y cuenta como en curso
// hasta que termina: r no lanza una segunda a la vez.
func TestAdminTargetDropCheckBusy(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	f.gate("check:vps")
	h.keys("r")
	h.m.dropCheck("vps")
	if !h.m.checking("vps") {
		t.Fatal("la prueba cortada dejó de contar como en curso antes de terminar")
	}
	h.keys("r")
	if got := admCalls(f, "target check"); len(got) != 1 {
		t.Fatalf("pruebas = %v", got)
	}
	h.until("la prueba cortada termina", func() bool { return h.m.checks["vps"] == nil })
}

// Desistir de salir mientras se guarda deja el formulario, y su error
// llega a él.
func TestAdminTargetSaveQuitBack(t *testing.T) {
	f := targetsFake()
	f.admin().admErr["target edit"] = cmdErrWith("target.invalid", "el alias otro no sirve", map[string]string{"field": "ssh"})
	f.gate("save:vps")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("e")
	h.typeField("ssh", "otro")
	h.acceptForm()
	h.keys("q")
	if h.m.mode != modeQuit {
		t.Fatalf("q: modo %v", h.m.mode)
	}
	h.keys("esc")
	if h.m.mode != modeForm || h.m.form == nil || h.m.form.get("ssh") != "otro" {
		t.Fatalf("esc no volvió al formulario: modo %v", h.m.mode)
	}
	f.release("save:vps")
	h.settle()
	if h.m.mode != modeForm || h.m.form == nil {
		t.Fatalf("el error no llegó al formulario: modo %v", h.m.mode)
	}
	h.mustShow("el alias otro no sirve")
}

// Un servidor creado con una búsqueda que lo deja fuera queda elegido: la
// búsqueda se quita.
func TestAdminTargetNewSearch(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.keys("/")
	h.typeText("lap")
	h.keys("enter")
	h.keys("n")
	h.typeField("nombre", "nuevo")
	h.acceptForm()
	h.settle()
	if h.m.adm.query != "" || h.m.adminSel() != "nuevo" {
		t.Fatalf("búsqueda %q, elegido %q", h.m.adm.query, h.m.adminSel())
	}
}
