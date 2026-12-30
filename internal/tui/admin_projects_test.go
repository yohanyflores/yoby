package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// projsFake es dayFake con pagos en acme y globex, dos repositorios en
// pagos, facturas (acme) sin workspaces, pr-32 que permite prueba y las
// identidades cliente, personal, prueba y trabajo. api usa cliente.
func projsFake() *fake {
	f := dayFake()
	f.idents = []string{"cliente", "personal", "prueba", "trabajo"}
	for i := range f.projects {
		if f.projects[i].ID == "pagos" {
			f.projects[i].Labels = []string{"acme", "globex"}
			f.projects[i].Identities = []string{"cliente", "trabajo"}
			f.projects[i].Repositories = []commands.ProjectRepoSummary{
				{Name: "api", URL: "git@example.com:pagos/api.git"},
				{Name: "shared", URL: "git@example.com:pagos/shared.git"},
			}
		}
	}
	for i := range f.items {
		if f.items[i].Workspace == "api" {
			f.items[i].Identity = "cliente"
		}
	}
	f.project("facturas", "acme")
	f.project("pr-32", "acme")
	f.projects[len(f.projects)-1].Identities = []string{"prueba"}
	return f
}

// toggle marca o desmarca opt en el campo de varias key.
func (h *harness) toggle(key, opt string) {
	h.t.Helper()
	f := h.m.form
	for i := 0; f.current() == nil || f.current().key != key; i++ {
		if i > 20 {
			h.t.Fatalf("el formulario no tiene el campo %s", key)
		}
		h.keys("tab")
	}
	x := f.current()
	to := slices.Index(x.opts, opt)
	if to < 0 {
		h.t.Fatalf("%s no ofrece %s: %v", key, opt, x.opts)
	}
	for x.at < to {
		h.keys("down")
	}
	for x.at > to {
		h.keys("up")
	}
	h.keys("space")
}

// El panel, en el orden de la spec.
func TestAdminPanelOrder(t *testing.T) {
	h := newHarness(t, projsFake(), 120, 36)
	h.toAdmin(kindWorkspaces)
	var at []int
	for _, name := range []string{" workspaces", " proyectos", " servidores", " agentes", " identidades", " perfil"} {
		at = append(at, h.lineOf(name))
	}
	if !slices.IsSorted(at) || at[0] < 0 {
		t.Fatalf("orden del panel = %v\n%s", at, h.screen())
	}
	if got := adminKinds(); !slices.Equal(got, []adminKind{kindWorkspaces, kindProjects, kindTargets, kindAgents, kindIdentities, kindProfile}) {
		t.Fatalf("J K recorren %v", got)
	}
}

// La lista sin filtro: facturas sin workspaces; con acme, sin infra y sin
// nombrar globex.
func TestAdminProjectList(t *testing.T) {
	h := newHarness(t, projsFake(), 120, 36)
	h.toAdmin(kindProjects)
	if got := h.m.adminRows(kindProjects); !slices.Equal(got, []string{"facturas", "infra", "landing", "pagos", "pr-32"}) {
		t.Fatalf("proyectos = %v", got)
	}
	// Cinco proyectos en 120×36: dos líneas por fila.
	h.mustShow("facturas 0 ws", "acme · 1 repo", "pagos 2 ws", "acme, globex · 2 rep", "5 de 5")
	h.filterTo("acme")
	if got := h.m.adminRows(kindProjects); !slices.Equal(got, []string{"facturas", "landing", "pagos", "pr-32"}) {
		t.Fatalf("con acme = %v", got)
	}
	h.adminPick("pagos")
	h.mustShow("pagos 2 ws", "acme · 2 repos")
	h.keys("right")
	h.mustShow("acme", "tiene 2 workspaces")
	h.mustNotShow("globex", "infra")
}

// Sin proyectos, n crea el primero.
func TestAdminProjectsEmpty(t *testing.T) {
	f := newFake()
	f.idents = []string{"personal"}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.mustShow("No hay proyectos a la", "n crea el primero")
	h.keys("n")
	h.settle()
	if h.m.mode != modeForm || h.m.form.kind != formProject || h.m.form.edit != "" {
		t.Fatalf("n: modo %v", h.m.mode)
	}
	h.mustShow("nuevo proyecto")
}

// La ficha: el principal marcado, las identidades y los workspaces; ⏎ abre
// el del workspace y esc vuelve. No se conecta a nada.
func TestAdminProjectFicha(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	queried := len(f.list(&f.queried))
	h.keys("right")
	h.mustShow("api principal", "git@example.com:pagos/api.git", "shared", "git@example.com:pagos/shared.git")
	if strings.Contains(collapse(h.screen()), "shared principal") {
		t.Fatal("shared figura como principal")
	}
	h.keys("l")
	h.mustShow("cliente", "trabajo")
	h.keys("l")
	h.mustShow("api", "laptop · en marcha", "notas", "No se puede borrar mientras tenga workspaces.")
	if got := len(f.list(&f.queried)); got != queried {
		t.Fatalf("la ficha consultó %d targets", got-queried)
	}
	h.keys("enter")
	if h.m.ficha == nil || h.m.ficha.ws != "api" {
		t.Fatal("⏎ no abrió la ficha de api")
	}
	h.keys("esc")
	if h.m.ficha != nil || h.m.adm.kind != kindProjects || h.m.adminSel() != "pagos" || h.m.adm.col != 2 || h.m.adm.tab != 2 {
		t.Fatalf("esc: entidad %v, elegido %q, columna %d, pestaña %d", h.m.adm.kind, h.m.adminSel(), h.m.adm.col, h.m.adm.tab)
	}
}

// Cambiar la identidad permitida: se manda solo eso.
func TestAdminProjectEditIdentity(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pr-32")
	h.keys("e")
	if x := h.m.form.field("nombre"); !x.fixed || x.value != "pr-32" {
		t.Fatalf("nombre = %+v", x)
	}
	h.toggle("identidades", "prueba")
	h.toggle("identidades", "personal")
	h.acceptForm()
	h.settle()
	if got := admCalls(f, "project edit"); !slices.Equal(got, []string{"project edit pr-32 identities=personal"}) {
		t.Fatalf("llamadas = %v", got)
	}
	if h.m.form != nil {
		t.Fatal("el formulario sigue abierto")
	}
	if p := h.m.admProjectItem("pr-32"); p == nil || !slices.Equal(p.Identities, []string{"personal"}) {
		t.Fatalf("pr-32 = %+v", p)
	}
}

// Una identidad en uso: el error en su campo, nombrando el workspace.
func TestAdminProjectIdentityInUse(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.toggle("identidades", "cliente")
	h.acceptForm()
	h.settle()
	x := h.m.form.field("identidades")
	if !strings.Contains(x.err, "api") || h.m.form.current() != x {
		t.Fatalf("error de identidades = %q", x.err)
	}
	if p := h.m.admProjectItem("pagos"); !slices.Equal(p.Identities, []string{"cliente", "trabajo"}) {
		t.Fatalf("pagos cambió: %v", p.Identities)
	}
}

// Sin identidades no se guarda; un proyecto sin ninguna que no se toca
// guarda lo demás.
func TestAdminProjectNoIdentities(t *testing.T) {
	f := projsFake()
	f.projects = append(f.projects, commands.ProjectListItem{ID: "suelto", Labels: []string{"acme"}, Icon: "shapes:suelto"})
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pr-32")
	h.keys("e")
	h.toggle("identidades", "prueba")
	h.acceptForm()
	if x := h.m.form.field("identidades"); !strings.Contains(x.err, "al menos una identidad") {
		t.Fatalf("error = %q", x.err)
	}
	h.keys("esc")
	h.adminPick("suelto")
	h.keys("e")
	h.typeField("repositorios", "git@example.com:suelto.git")
	h.keys("enter")
	h.acceptForm()
	h.settle()
	if got := admCalls(f, "project edit"); !slices.Equal(got, []string{"project edit suelto repos=git@example.com:suelto.git"}) {
		t.Fatalf("llamadas = %v", got)
	}
}

// Con un filtro, las labels ocultas no se ven y se conservan.
func TestAdminProjectHiddenLabels(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	if x := h.m.form.field("labels"); slices.Contains(x.opts, "globex") || slices.Contains(x.items, "globex") {
		t.Fatalf("labels ofrece globex: %+v", x)
	}
	h.mustNotShow("globex")
	h.typeField("icono", "")
	h.keys("right")
	style := h.m.form.get("icono")
	h.acceptForm()
	h.settle()
	if got := admCalls(f, "project edit"); !slices.Equal(got, []string{"project edit pagos icon=" + style + ":pagos"}) {
		t.Fatalf("llamadas = %v", got)
	}
	if p := h.m.admProjectItem("pagos"); !slices.Equal(p.Labels, []string{"acme", "globex"}) {
		t.Fatalf("labels = %v", p.Labels)
	}
}

// Quitar la label del filtro no se guarda.
func TestAdminProjectFilterLabel(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.toggle("labels", "acme")
	h.acceptForm()
	if x := h.m.form.field("labels"); !strings.Contains(x.err, "label del filtro") {
		t.Fatalf("error = %q", x.err)
	}
	if got := admCalls(f, "project edit"); len(got) > 0 {
		t.Fatalf("se llamó: %v", got)
	}
}

// Sin cambios, dice que no había nada que cambiar.
func TestAdminProjectEditNothing(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.acceptForm()
	if h.m.form != nil || h.m.notice != "no había nada que cambiar en pagos" {
		t.Fatalf("aviso = %q", h.m.notice)
	}
	if got := admCalls(f, "project edit"); len(got) > 0 {
		t.Fatalf("se llamó: %v", got)
	}
}

// Un repositorio nuevo en un proyecto con workspaces: el aviso de lo que se
// clona al abrir, y el nombre que ya tenía cada URL se conserva al validar.
func TestAdminProjectReposNotice(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	if got := h.m.form.repoNames; got["git@example.com:pagos/api.git"] != "api" {
		t.Fatalf("repoNames = %v", got)
	}
	h.typeField("repositorios", "git@example.com:pagos/web.git")
	h.keys("enter")
	h.acceptForm()
	h.settle()
	if got := admCalls(f, "project edit"); len(got) != 1 || !strings.Contains(got[0], "repos=git@example.com:pagos/api.git,git@example.com:pagos/shared.git,git@example.com:pagos/web.git") {
		t.Fatalf("llamadas = %v", got)
	}
	h.mustShow("Proyecto pagos guardado.", "web se", "clona al abrir api y notas")
}

// Un error que nombra un workspace oculto lo cuenta (la identidad en uso
// con un workspace de otro cliente).
func TestAdminProjectInUseHidden(t *testing.T) {
	f := projsFake()
	f.admin().admErr["project edit"] = cmdErrWith("project.identity_in_use", "no se puede dejar fuera una identidad que usan workspaces de pagos (infra)",
		map[string]any{"field": "identities", "workspaces": []string{"api", "infra"}})
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.toggle("identidades", "trabajo")
	h.acceptForm()
	h.settle()
	x := h.m.form.field("identidades")
	if !strings.Contains(x.err, "api y uno más fuera del filtro") || strings.Contains(x.err, "infra") {
		t.Fatalf("error = %q", x.err)
	}
}

// Guardar con otro filtro al llegar el resultado no nombra el proyecto.
func TestAdminProjectEditOtherFilter(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("infra")
	h.keys("e")
	h.typeField("repositorios", "git@example.com:infra/otro.git")
	h.keys("enter")
	f.gate("save:infra")
	h.acceptForm()
	h.m.applyFilter([]string{"acme"})
	f.release("save:infra")
	h.settle()
	h.mustShow("Se guardó un proyecto que queda fuera del filtro.")
	h.mustNotShow("infra", "otro")
}

// Borrar: solo sin workspaces; la confirmación empieza en «cancelar».
func TestAdminProjectDelete(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("space")
	for _, it := range h.m.menu() {
		if it.id == "adm:delete" {
			t.Fatal("ofrece borrar pagos, que tiene workspaces")
		}
	}
	h.keys("esc")
	h.mustShow("tiene 2 workspaces")
	h.adminPick("facturas")
	h.keys("space", "d", "enter")
	h.mustShow("¿Borrar el proyecto facturas?", "capas de mise", "ninguna máquina", "[ borrar ]")
	if c := h.m.admConfirm; c == nil || c.yes {
		t.Fatal("la confirmación no empieza en cancelar")
	}
	h.keys("enter")
	if got := admCalls(f, "project delete"); len(got) > 0 {
		t.Fatalf("borró sin confirmar: %v", got)
	}
	h.keys("space", "d", "enter", "right", "enter")
	h.settle()
	h.mustShow("Proyecto facturas borrado del catálogo")
	h.keys("enter")
	if slices.Contains(h.m.adminRows(kindProjects), "facturas") {
		t.Fatal("la lista sigue mostrando facturas")
	}
}

// Un workspace en un servidor que no responde también impide borrar, y la
// ficha lo dice.
func TestAdminProjectDeleteUnreachable(t *testing.T) {
	f := projsFake()
	f.workspace("api-fix", "facturas", "vps", commands.WorkspaceStopped, nil)
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("facturas")
	h.keys("space")
	for _, it := range h.m.menu() {
		if it.id == "adm:delete" {
			t.Fatal("ofrece borrar facturas, que tiene un workspace")
		}
	}
	h.keys("esc")
	h.mustShow("tiene un workspace")
}

// Borrar con otro filtro al llegar el resultado no nombra el proyecto.
func TestAdminProjectDeleteOtherFilter(t *testing.T) {
	f := projsFake()
	f.project("viejo", "globex")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("viejo")
	f.gate("delete:viejo")
	h.keys("space", "d", "enter", "right", "enter")
	h.m.applyFilter([]string{"acme"})
	f.release("delete:viejo")
	h.settle()
	h.mustShow("Se borró un proyecto fuera del filtro")
	h.mustNotShow("viejo")
}

// La ficha de un proyecto lleva su ícono grande, sobre celdas vacías y a
// la izquierda de su nombre, como la vista previa de un workspace.
func TestAdminProjectFichaIcon(t *testing.T) {
	f := projsFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.settle()
	var big []tea.Image
	for _, img := range images(h) {
		if img.Width == bigW {
			big = append(big, img)
		}
	}
	if len(big) != 1 || big[0].Key != "big-shapes:pagos" || big[0].Height != bigH {
		t.Fatalf("ícono grande = %+v", big)
	}
	b := big[0]
	if got := cells(h, b.Y, b.X, bigW); got != strings.Repeat(" ", bigW) {
		t.Fatalf("debajo del ícono grande hay %q", got)
	}
	if got := cells(h, b.Y, b.X+bigW, 8); got != "  pagos " {
		t.Fatalf("al lado del ícono grande hay %q", got)
	}
	// Sin imágenes, el cuadro de color en el mismo lugar.
	h2 := newHarness(t, projsFake(), 120, 36)
	h2.toAdmin(kindProjects)
	h2.adminPick("pagos")
	h2.mustShow("████████ pagos")
}

// Un borrado que termina después de poner un filtro que lo muestra lo
// nombra, también después de releer el catálogo.
func TestAdminProjectDeleteSameFilter(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("facturas")
	f.gate("delete:facturas")
	h.keys("space", "d", "enter", "right", "enter")
	h.m.applyFilter([]string{"acme"})
	f.release("delete:facturas")
	h.settle()
	h.mustShow("Proyecto facturas borrado del catálogo")
}

// Un proyecto guardado se juzga con las labels que guardó: si se le quitó
// la del filtro puesto mientras tanto, no se nombra.
func TestAdminProjectSavedNewLabels(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.toggle("labels", "acme")
	f.gate("save:pagos")
	h.acceptForm()
	h.m.applyFilter([]string{"acme"})
	f.release("save:pagos")
	h.settle()
	h.mustShow("Se guardó un proyecto que queda fuera del filtro.")
	h.mustNotShow("pagos guardado")
}

// Un proyecto borrado deja de ofrecer sus labels en el filtro.
func TestAdminProjectDeleteLabels(t *testing.T) {
	f := projsFake()
	f.project("notas", "interno")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("notas")
	h.keys("space", "d", "enter", "right", "enter")
	h.settle()
	if slices.Contains(h.m.catalogLabels(), "interno") {
		t.Fatalf("labels = %v", h.m.catalogLabels())
	}
}

// Al quitar el filtro en administrar se piden los íconos de los proyectos
// sin workspaces que aparecen.
func TestAdminProjectIconsOnFilter(t *testing.T) {
	f := projsFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	h.filterTo("globex")
	h.toAdmin(kindProjects)
	h.settle()
	if slices.Contains(f.list(&f.iconsAsked), "shapes:facturas") {
		t.Fatal("pidió el ícono de un proyecto oculto")
	}
	h.filterTo()
	h.settle()
	if !slices.Contains(f.list(&f.iconsAsked), "shapes:facturas") {
		t.Fatalf("íconos pedidos = %v", f.list(&f.iconsAsked))
	}
}

// Crear un proyecto escribe en el catálogo: salir lo espera.
func TestQuitProjectCreateWait(t *testing.T) {
	f := dayFake()
	f.gate("project:cobros")
	h := newHarness(t, f, 120, 36)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab", "space", "enter", "space", "tab", "tab", "tab", "enter")
	h.keys("q")
	if h.quit || h.m.mode != modeQuit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.keys("c")
	if h.quit {
		t.Fatal("salió con una creación en curso")
	}
	f.release("project:cobros")
	h.until("salir", func() bool { return h.quit })
}

// Un repositorio con nombre propio lo conserva al validar y al guardar: otra
// URL que deduce el nombre que tendría sin él no choca.
func TestAdminProjectRepoOwnName(t *testing.T) {
	f := projsFake()
	for i := range f.projects {
		if f.projects[i].ID == "pagos" {
			f.projects[i].Repositories[0].Name = "backend"
		}
	}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.typeField("repositorios", "git@example.com:otro/api.git")
	h.keys("enter")
	if fl := h.m.form.field("repositorios"); h.m.form.err != "" || fl.err != "" {
		t.Fatalf("error al validar: %q %q", h.m.form.err, fl.err)
	}
	h.acceptForm()
	h.settle()
	var names []string
	for _, p := range f.projects {
		if p.ID == "pagos" {
			for _, r := range p.Repositories {
				names = append(names, r.Name)
			}
		}
	}
	if !slices.Equal(names, []string{"backend", "shared", "api"}) {
		t.Fatalf("repositorios guardados = %v", names)
	}
}

// Editar services.yaml y tunnels.toml desde administrar cede la terminal, y
// al volver muestra los avisos y los errores. «Fragmento que no se admite».
func TestEditServicesAndTunnelsProject(t *testing.T) {
	f := miseFakeProjs()
	h := newHarness(t, f, 120, 36)
	h.runCeded()
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:edit-tunnels")
	h.settle()
	if h.m.notice != "guardado: tunnels.toml de pagos" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	f.mu.Lock()
	f.mise.editFileWarn = []string{"no se validó con Docker"}
	f.mu.Unlock()
	h.keys("space")
	h.pickMenu("adm:edit-services")
	h.settle()
	h.mustShow("guardado: services.yaml de pagos", "Aviso: no se validó con Docker")
	h.keys("esc")

	f.mu.Lock()
	f.mise.editFileErr = cmdErr("services.unsupported", "postgres: build no se admite")
	f.mu.Unlock()
	h.keys("space")
	h.pickMenu("adm:edit-services")
	h.settle()
	h.mustShow("No se pudo editar projects/pagos/services.yaml", "postgres: build no se admite")
	h.keys("esc")
	if got := f.list(&f.misef().editCalls); !slices.Equal(got, []string{"tunnels:pagos", "services:pagos", "services:pagos"}) {
		t.Fatalf("ediciones: %v", got)
	}
}

func (h *harness) clickWin(kind, id string) {
	h.t.Helper()
	h.screen()
	for _, z := range h.m.hits {
		if z.kind == kind && z.id == id {
			h.send(tea.MouseClickMsg{X: (z.x0 + z.x1) / 2, Y: z.y0, Button: tea.MouseLeft})
			return
		}
	}
	h.t.Fatalf("no hay %s %q", kind, id)
}

// «Agregar el de QA»: la ventana de los túneles de un proyecto crea, edita y
// borra con el mismo formulario, y no los abre ni los cierra.
func TestAdminProjectTunnels(t *testing.T) {
	f := projsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("space")
	h.pickMenu("adm:tunnels")
	h.settle()
	h.mustShow("túneles de pagos", "No declara túneles: n crea uno.", "Se abren y se cierran")
	h.keys("n")
	h.settle()
	h.mustShow("nuevo túnel de pagos", "por un bastión")
	h.typeText("pedidos-qa")
	h.keys("tab")
	h.typeText("15432")
	h.keys("tab", "tab")
	h.typeText("yo@bastion")
	h.keys("tab")
	h.typeText("qa:5432")
	h.keys("tab", "tab", "enter")
	h.settle()
	h.mustShow("túneles de pagos", "Túnel pedidos-qa de pagos", "pedidos-qa", "qa:5432 por yo@bastion")

	// Editar con ⏎, y esc vuelve a la lista.
	h.keys("enter")
	h.settle()
	h.mustShow("editar pedidos-qa")
	h.keys("esc")
	if h.m.mode != modeTunnels {
		t.Fatalf("modo = %v", h.m.mode)
	}
	h.clickWin("trow", "0")
	h.clickWin("trow", "0")
	h.settle()
	h.mustShow("editar pedidos-qa")
	h.keys("esc")

	// Borrar, solo con el teclado.
	h.keys("x")
	h.mustShow("¿Borrar pedidos-qa de pagos?", "sigue así hasta que lo cierres")
	h.clickWin("key", "enter")
	h.settle()
	h.mustShow("¿Borrar pedidos-qa de pagos?")
	h.keys("esc")
	h.mustNotShow("¿Borrar")
	h.keys("x", "enter")
	h.settle()
	h.mustShow("Túnel pedidos-qa borrado de pagos", "No declara túneles")
	if got := f.list(&f.ctlf().saved); !slices.Equal(got, []string{"create pedidos-qa 15432 qa:5432 por yo@bastion false", "delete pedidos-qa"}) {
		t.Fatalf("guardado = %q", got)
	}
	if got := f.list(&f.ctlf().calls); len(got) != 0 {
		t.Fatalf("tocó un workspace: %q", got)
	}

	// Un fallo al borrar o al leer se muestra.
	f.mu.Lock()
	f.ctlfLocked().declared = []commands.ProjectTunnelInfo{{Name: "panel", Port: 1, Destination: "x:1", To: "x:1"}}
	f.ctlfLocked().errs["project-tunnel"] = cmdErr("catalog.dirty", "hay cambios sin commitear")
	f.mu.Unlock()
	h.keys("esc")
	if h.m.mode != modeAdmin || h.m.tunnels != nil {
		t.Fatalf("modo = %v", h.m.mode)
	}
	h.keys("space")
	h.pickMenu("adm:tunnels")
	h.settle()
	h.keys("x", "enter")
	h.settle()
	h.mustShow("hay cambios sin commitear", "panel")
}
