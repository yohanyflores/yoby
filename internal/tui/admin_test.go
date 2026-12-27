package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// toAdmin pasa a administrar y elige la entidad k con J K, como el usuario.
func (h *harness) toAdmin(k adminKind) {
	h.t.Helper()
	if !h.m.adminOn {
		h.keys("tab")
	}
	if h.m.mode != modeAdmin {
		h.t.Fatalf("tab no llevó a administrar: modo %v", h.m.mode)
	}
	for h.m.adm.kind < k {
		h.keys("J")
	}
	for h.m.adm.kind > k {
		h.keys("K")
	}
}

// adminPick elige id en la lista de administrar con las flechas.
func (h *harness) adminPick(id string) {
	h.t.Helper()
	rows := h.m.adminRows(h.m.adm.kind)
	to := slices.Index(rows, id)
	if to < 0 {
		h.t.Fatalf("%s no está en la lista de %s: %v", id, h.m.adm.kind, rows)
	}
	if h.m.adm.col != 1 {
		h.t.Fatalf("la lista no tiene el foco: columna %d", h.m.adm.col)
	}
	for from := slices.Index(rows, h.m.adminSel()); from != to; {
		if from < to {
			h.keys("j")
			from++
		} else {
			h.keys("k")
			from--
		}
	}
	if h.m.adminSel() != id {
		h.t.Fatalf("elegido = %q, quiero %q", h.m.adminSel(), id)
	}
}

// Ir y volver: cada modo conserva lo elegido.
func TestAdminToggle(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.choose("web")
	h.toAdmin(kindTargets)
	h.mustShow("ADMIN", "admin", "trabajo", "máquinas", "tuyo", "servidores", "laptop", "vps")
	h.keys("tab")
	if h.m.mode != modeList || h.m.selected != "web" {
		t.Fatalf("al volver: modo %v, elegido %q", h.m.mode, h.m.selected)
	}
	h.mustShow("DÍA")
	h.keys("tab")
	if h.m.adm.kind != kindTargets || h.m.mode != modeAdmin {
		t.Fatalf("otro tab: entidad %v, modo %v", h.m.adm.kind, h.m.mode)
	}
	h.mustShow("servidores", "laptop")
}

// El panel no muestra cantidades; la lista dice cuántos muestra.
func TestAdminPanelAndCount(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.toAdmin(kindWorkspaces)
	h.mustShow("5 de 5")
	panel := strings.Split(h.screen(), "\n")
	for _, l := range panel[1 : len(panel)-1] {
		cell := []rune(l)[:16]
		if strings.ContainsAny(string(cell), "0123456789") {
			t.Fatalf("el panel muestra una cantidad: %q", string(cell))
		}
	}
	h.keys("/")
	h.typeText("do")
	h.mustShow("1 de 5", "docs")
}

// Sin proyectos ni workspaces, administrar muestra los servidores.
func TestAdminEmptyCatalog(t *testing.T) {
	f := newFake()
	f.extraTargets = []string{"laptop"}
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.mustShow("laptop", "esta máquina")
}

// Teclas: J K cambian de entidad desde la lista; h l y ← → de columna; ⏎
// del panel a la lista; esc vuelve y, desde el panel, al día a día.
func TestAdminKeys(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.toAdmin(kindTargets)
	h.keys("J")
	if h.m.adm.kind != kindAgents || h.m.adminSel() != "claude" || h.m.adm.col != 1 {
		t.Fatalf("J: entidad %v, elegido %q, columna %d", h.m.adm.kind, h.m.adminSel(), h.m.adm.col)
	}
	h.keys("K")
	if h.m.adm.kind != kindTargets || h.m.adminSel() != "laptop" {
		t.Fatalf("K: entidad %v, elegido %q", h.m.adm.kind, h.m.adminSel())
	}
	h.keys("h")
	if h.m.adm.col != 0 {
		t.Fatalf("h: columna %d", h.m.adm.col)
	}
	h.keys("j")
	if h.m.adm.kind != kindAgents {
		t.Fatalf("j en el panel: entidad %v", h.m.adm.kind)
	}
	h.keys("k", "enter")
	if h.m.adm.col != 1 || h.m.adm.kind != kindTargets {
		t.Fatalf("⏎ en el panel: columna %d, entidad %v", h.m.adm.col, h.m.adm.kind)
	}
	h.keys("right")
	if h.m.adm.col != 2 || h.m.adm.tab != 0 {
		t.Fatalf("→ en la lista: columna %d", h.m.adm.col)
	}
	h.keys("l")
	if h.m.adm.tab != 1 {
		t.Fatalf("l en la ficha: pestaña %d", h.m.adm.tab)
	}
	h.keys("left", "left")
	if h.m.adm.col != 1 {
		t.Fatalf("← en la primera pestaña: columna %d", h.m.adm.col)
	}
	h.keys("esc")
	if h.m.adm.col != 0 {
		t.Fatalf("esc en la lista: columna %d", h.m.adm.col)
	}
	h.keys("esc")
	if h.m.adminOn || h.m.mode != modeList {
		t.Fatalf("esc en el panel: administra %v, modo %v", h.m.adminOn, h.m.mode)
	}
}

// Las búsquedas son aparte: la del día a día sigue al volver.
func TestAdminSeparateSearch(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.keys("/")
	h.typeText("api")
	h.keys("tab")
	if !h.m.adminOn || h.m.adm.query != "" {
		t.Fatalf("tab desde la búsqueda: administra %v, búsqueda %q", h.m.adminOn, h.m.adm.query)
	}
	h.keys("/")
	h.typeText("docs")
	h.keys("enter")
	if got := h.m.adminRows(kindWorkspaces); !slices.Equal(got, []string{"docs"}) {
		t.Fatalf("lista de administrar = %v", got)
	}
	h.keys("tab")
	if h.m.search != "api" || !slices.Equal(h.rowIDs(), []string{"api"}) {
		t.Fatalf("al volver: búsqueda %q, filas %v", h.m.search, h.rowIDs())
	}
	h.keys("tab")
	if h.m.adm.query != "docs" {
		t.Fatalf("al volver a administrar: búsqueda %q", h.m.adm.query)
	}
}

// Los workspaces de administrar: todos los del catálogo, por nombre, sin
// las creaciones sin registrar; → muestra la ficha y esc vuelve.
func TestAdminWorkspaces(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindWorkspaces)
	if got, want := h.m.adminRows(kindWorkspaces), []string{"api", "docs", "infra", "notas", "web"}; !slices.Equal(got, want) {
		t.Fatalf("workspaces = %v, quiero %v", got, want)
	}
	h.adminPick("docs")
	h.keys("right")
	if h.m.mode != modeFicha || h.m.ficha == nil || h.m.ficha.ws != "docs" {
		t.Fatalf("→ no abrió la ficha de docs: modo %v", h.m.mode)
	}
	h.mustShow("cuentas", "docs")
	h.keys("esc")
	if h.m.mode != modeAdmin || h.m.ficha != nil || h.m.adm.col != 1 {
		t.Fatalf("esc: modo %v, columna %d", h.m.mode, h.m.adm.col)
	}
	// Una creación sin registrar no está en administrar.
	h.m.entries["nuevo"] = &entry{id: "nuevo", project: "pagos", target: "laptop", pending: &pendingCreate{}}
	if slices.Contains(h.m.adminRows(kindWorkspaces), "nuevo") {
		t.Fatal("administrar lista una creación sin registrar")
	}
}

// Apagar desde administrar apaga lo elegido allí, no lo del día a día.
func TestAdminStop(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	if h.m.selected != "api" {
		t.Fatalf("elegido en el día a día = %q", h.m.selected)
	}
	h.toAdmin(kindWorkspaces)
	h.adminPick("web")
	h.keys("space", "x", "enter")
	h.mustShow("¿Apagar web?")
	h.keys("enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"web"}) {
		t.Fatalf("apagados = %v", got)
	}
	if h.m.mode != modeAdmin {
		t.Fatalf("después de apagar: modo %v", h.m.mode)
	}
	h.keys("tab")
	if h.m.selected != "api" {
		t.Fatalf("en el día a día quedó elegido %q", h.m.selected)
	}
}

// espacio en administrar: solo lo de la entidad; lo de a varios, en el día.
func TestAdminMenu(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.toAdmin(kindTargets)
	h.keys("space")
	var ids []string
	for _, it := range h.m.menu() {
		ids = append(ids, it.id)
	}
	for _, want := range []string{"adm:check", "adm:edit", "adm:new"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("el menú no ofrece %s: %v", want, ids)
		}
	}
	for _, not := range []string{"act:stop-all", "act:upgrade-all", "act:batch", "adm:delete"} {
		if slices.Contains(ids, not) {
			t.Fatalf("el menú ofrece %s: %v", not, ids)
		}
	}
	h.mustShow("probar la conexión de laptop", "editar laptop", "nuevo servidor")
	h.mustNotShow("apagar todos")
	h.keys("esc")
	// En workspaces, sin lo de a varios.
	h.toAdmin(kindWorkspaces)
	h.keys("space")
	for _, it := range h.m.menu() {
		if it.id == "act:stop-all" || it.id == "act:upgrade-all" {
			t.Fatalf("el menú de workspaces ofrece %s", it.id)
		}
	}
}

// Con el mouse: clic en el panel, en una fila y en una pestaña; la rueda
// recorre la lista.
func TestAdminMouse(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := newHarness(t, dayFake(), size[0], size[1])
			h.keys("tab")
			h.clickOn("akind", strconv.Itoa(int(kindIdentities)))
			if h.m.adm.kind != kindIdentities {
				t.Fatalf("clic en identidades: entidad %v", h.m.adm.kind)
			}
			h.mustShow("identidades", "trabajo")
			h.clickOn("akind", strconv.Itoa(int(kindTargets)))
			h.clickOn("arow", "vps")
			if h.m.adminSel() != "vps" {
				t.Fatalf("clic en vps: elegido %q", h.m.adminSel())
			}
			h.clickOn("atab", "1")
			if h.m.adm.col != 2 || h.m.adm.tab != 1 {
				t.Fatalf("clic en la pestaña: columna %d, pestaña %d", h.m.adm.col, h.m.adm.tab)
			}
			nw, _, _ := adminWidths(size[0])
			h.send(tea.MouseWheelMsg{X: nw + 2, Y: 5, Button: tea.MouseWheelUp})
			if h.m.adminSel() != "laptop" {
				t.Fatalf("rueda arriba: elegido %q", h.m.adminSel())
			}
		})
	}
}

// Con un filtro, la regla de --label: los servidores con algún workspace a
// la vista y las identidades que permite algún proyecto a la vista.
func TestAdminFilter(t *testing.T) {
	f := dayFake()
	f.idents = []string{"personal", "trabajo"}
	a := f.admin()
	a.identProjects["personal"] = []string{"infra"}
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindTargets)
	if got := h.m.adminRows(kindTargets); !slices.Equal(got, []string{"laptop"}) {
		t.Fatalf("servidores con el filtro = %v", got)
	}
	h.mustNotShow("vps")
	h.keys("J")
	if got := h.m.adminRows(kindIdentities); !slices.Equal(got, []string{"trabajo"}) {
		t.Fatalf("identidades con el filtro = %v", got)
	}
	h.mustNotShow("personal", "infra", "globex")
	h.keys("K", "K")
	if got := h.m.adminRows(kindWorkspaces); !slices.Equal(got, []string{"api", "docs", "notas", "web"}) {
		t.Fatalf("workspaces con el filtro = %v", got)
	}
	// Al quitar el filtro vuelve lo oculto.
	h.filterTo()
	if got := h.m.adminRows(kindTargets); !slices.Equal(got, []string{"laptop", "vps"}) {
		t.Fatalf("servidores sin filtro = %v", got)
	}
	_ = commands.TargetCheckOK
}

// La ficha de un workspace abierta desde la de un servidor: espacio ofrece
// las acciones del workspace, no las del servidor.
func TestAdminJumpMenu(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("laptop")
	h.keys("right", "right", "enter")
	if h.m.mode != modeFicha || h.m.ficha.ws != "api" {
		t.Fatalf("⏎ no abrió la ficha de api: modo %v", h.m.mode)
	}
	h.keys("space")
	h.mustShow("ajustes de api")
	h.mustNotShow("probar la conexión de laptop", "editar laptop")
}

// n en workspaces abre el formulario de un workspace nuevo, como dice la
// barra.
func TestAdminWorkspaceNew(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.toAdmin(kindWorkspaces)
	h.keys("n")
	if h.m.mode != modeForm || h.m.form.kind != formWorkspace {
		t.Fatalf("n no abrió el formulario: modo %v", h.m.mode)
	}
}

// Borrar un workspace desde administrar vuelve a leer lo que usa cada
// servidor: la ficha de su servidor ya no lo nombra.
func TestAdminWorkspaceDeleteReloads(t *testing.T) {
	f := targetsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	if !slices.Contains(h.m.admTarget("vps").Workspaces, "infra") {
		t.Fatalf("vps no tiene infra: %v", h.m.admTarget("vps").Workspaces)
	}
	h.toAdmin(kindWorkspaces)
	h.adminPick("infra")
	h.keys("space", "d", "enter")
	h.settle()
	if h.m.mode != modeDelete {
		t.Fatalf("no abrió el borrado: modo %v", h.m.mode)
	}
	h.keys("right", "enter")
	h.settle()
	// En el catálogo de prueba, vps sale de sus workspaces: sin infra, o
	// ya no está o no lo nombra.
	if tg := h.m.admTarget("vps"); tg != nil && slices.Contains(tg.Workspaces, "infra") {
		t.Fatalf("vps sigue nombrando infra: %v", tg.Workspaces)
	}
}

// Pegar en la búsqueda de administrar escribe donde está el cursor.
func TestAdminSearchPaste(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.toAdmin(kindWorkspaces)
	h.keys("/")
	h.typeText("ap")
	h.keys("left")
	h.send(pasted("x"))
	if h.m.adm.query != "axp" {
		t.Fatalf("búsqueda = %q", h.m.adm.query)
	}
}

// Un error al leer el catálogo se arma al dibujar: si después cambia el
// filtro, no nombra lo que el filtro pasó a ocultar.
func TestAdminLoadErrorFilter(t *testing.T) {
	f := targetsFake()
	f.admin().listErr = &commands.Error{Code: "target.invalid", Message: "el target vps de infra no es válido"}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindTargets)
	h.mustShow("No se pudo leer el", "infra no es válido")
	h.filterTo("acme")
	h.mustShow("No se pudo leer el", "target.invalid")
	h.mustNotShow("infra", "vps")
}

// Una creación pedida desde el día a día que termina mientras se mira la
// ficha de otro workspace en administrar no cambia lo elegido ni la cierra.
func TestAdminCreateKeepsSelection(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.createWS("login", "")
	h.toAdmin(kindWorkspaces)
	h.adminPick("web")
	h.keys("enter")
	if h.m.ficha == nil || h.m.ficha.ws != "web" {
		t.Fatal("⏎ no abrió la ficha de web")
	}
	f.release("create:pagos-login")
	h.settle()
	if h.m.adminSel() != "web" || h.m.ficha == nil || h.m.ficha.ws != "web" {
		t.Fatalf("elegido %q, ficha %v", h.m.adminSel(), h.m.ficha != nil)
	}
}

// Pedida desde administrar, sin elegir otra cosa mientras tanto, queda
// elegida allí al registrarse.
func TestAdminCreateSelects(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-login")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindWorkspaces)
	h.createWS("login", "")
	h.mustShow("se sigue en el día a día")
	f.release("create:pagos-login")
	h.settle()
	if h.m.adminSel() != "pagos-login" {
		t.Fatalf("elegido %q", h.m.adminSel())
	}
}

// Un clic en `administrar` o `día a día` de la barra de arriba pasa a ese
// modo, como tab; un clic en el modo a la vista no cambia nada, y en tab,
// pasa al otro.
func TestAdminModeClick(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.choose("web")
	if z := h.hitOf("mode", "admin"); z.y0 != 0 || !strings.Contains(collapse(h.screen()), "día a día administrar tab") {
		t.Fatalf("zona de administrar = %+v", z)
	}
	h.clickOn("mode", "day")
	if h.m.adminOn {
		t.Fatal("un clic en día a día pasó a administrar")
	}
	h.clickOn("mode", "admin")
	if !h.m.adminOn || h.m.mode != modeAdmin {
		t.Fatalf("clic en administrar: modo %v", h.m.mode)
	}
	h.mustShow("ADMIN")
	h.clickOn("mode", "admin")
	if !h.m.adminOn {
		t.Fatal("un clic en administrar volvió al día a día")
	}
	h.clickOn("mode", "day")
	if h.m.adminOn || h.m.mode != modeList || h.m.selected != "web" {
		t.Fatalf("clic en día a día: modo %v, elegido %q", h.m.mode, h.m.selected)
	}
	h.clickOn("mode", "tab")
	if !h.m.adminOn {
		t.Fatal("un clic en tab no pasó a administrar")
	}
	// Desde la ficha de un workspace en administrar, también.
	h.toAdmin(kindWorkspaces)
	h.keys("right")
	if h.m.ficha == nil {
		t.Fatal("no abrió la ficha")
	}
	h.clickOn("mode", "day")
	if h.m.adminOn || h.m.ficha != nil {
		t.Fatalf("clic en día a día desde la ficha: administrar %v, ficha %v", h.m.adminOn, h.m.ficha != nil)
	}
	// Con una ventana abierta (el menú), la barra no cambia de modo.
	h.keys("space")
	h.clickOn("mode", "admin")
	if h.m.adminOn {
		t.Fatal("cambió de modo con el menú abierto")
	}
	// Es un clic fuera de la ventana: la cierra, como esc.
	if h.m.mode == modeMenu {
		t.Fatal("el clic en la barra no cerró el menú")
	}
}
