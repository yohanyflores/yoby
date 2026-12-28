package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/commands"
)

// miseFakeProjs es projsFake con herramientas: pagos declara jq (fijada) y
// yq (sin fijar), con lockfile; infra (globex) declara go sin lockfile;
// facturas no declara nada.
func miseFakeProjs() *fake {
	f := projsFake()
	for i := range f.projects {
		switch f.projects[i].ID {
		case "pagos":
			f.projects[i].Tools = []commands.ProjectTool{{Name: "jq", Origin: "manual", InLock: true}, {Name: "yq", Origin: "manual"}}
			f.projects[i].Lock = commands.ProjectLockState{Path: "projects/pagos/mise.lock", Exists: true}
		case "infra":
			f.projects[i].Tools = []commands.ProjectTool{{Name: "go", Origin: "manual"}}
			f.projects[i].Lock = commands.ProjectLockState{Path: "projects/infra/mise.lock"}
		default:
			f.projects[i].Lock = commands.ProjectLockState{Path: "projects/" + f.projects[i].ID + "/mise.lock", Complete: true}
		}
	}
	return f
}

// toProjectTools abre la pestaña herramientas del proyecto id.
func (h *harness) toProjectTools(id string) {
	h.t.Helper()
	h.toAdmin(kindProjects)
	h.settle()
	h.adminPick(id)
	h.keys("right", "right", "right", "right")
	if h.m.adm.col != 2 || h.m.adm.tab != 3 {
		h.t.Fatalf("no se abrió herramientas: columna %d, pestaña %d", h.m.adm.col, h.m.adm.tab)
	}
}

// importShows exige cada texto en la ventana de importar, aunque esté
// partido en filas.
func (h *harness) importShows(subs ...string) {
	h.t.Helper()
	if h.m.imp == nil {
		h.t.Fatalf("la ventana de importar no está abierta: modo %v", h.m.mode)
	}
	text := h.importText()
	for _, sub := range subs {
		if !strings.Contains(text, sub) {
			h.t.Fatalf("la ventana no muestra %q:\n%s", sub, text)
		}
	}
}

func (h *harness) importText() string {
	top, _, _ := h.m.importWindow(h.m.width, h.m.height)
	var parts []string
	for _, l := range strings.Split(ansi.Strip(top), "\n") {
		parts = append(parts, strings.Trim(l, "│╭╰─╮╯ "))
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// screenText es la pantalla con los espacios juntos, para buscar textos
// partidos en filas.
func (h *harness) screenText() string {
	var parts []string
	for _, l := range strings.Split(h.screen(), "\n") {
		parts = append(parts, strings.Trim(l, "│╭╰─╮╯ "))
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// tabText es la pestaña elegida de la ficha de administrar entera, con el
// ancho de la pantalla y los espacios juntos: lo que se ve al recorrerla.
func (h *harness) tabText() string {
	_, _, dw := adminWidths(h.m.width)
	var parts []string
	for _, l := range h.m.adminTabBody(dw - 5) {
		parts = append(parts, ansi.Strip(l))
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func (h *harness) tabHas(subs ...string) {
	h.t.Helper()
	text := h.tabText()
	for _, sub := range subs {
		if !strings.Contains(text, sub) {
			h.t.Fatalf("la pestaña no dice %q:\n%s", sub, text)
		}
	}
}

func (h *harness) tabHasNot(subs ...string) {
	h.t.Helper()
	text := h.tabText()
	for _, sub := range subs {
		if strings.Contains(text, sub) {
			h.t.Fatalf("la pestaña dice %q:\n%s", sub, text)
		}
	}
}

func (h *harness) screenHas(subs ...string) {
	h.t.Helper()
	text := h.screenText()
	for _, sub := range subs {
		if !strings.Contains(text, sub) {
			h.t.Fatalf("la pantalla no muestra %q:\n%s", sub, h.screen())
		}
	}
}

// La pestaña herramientas: el lockfile, cada herramienta con si está
// fijada, las importadas con su versión y las tareas con su descripción.
func TestProjectToolsTab(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := miseFakeProjs()
			for i := range f.projects {
				if f.projects[i].ID == "pagos" {
					f.projects[i].Tools = append(f.projects[i].Tools, commands.ProjectTool{Name: "node", Origin: "imported", Versions: []string{"22"}})
					f.projects[i].Import = &commands.ProjectMiseImport{
						Repository: "api",
						Tools:      []commands.ProjectImportedTool{{Name: "node", Versions: []string{"22"}}, {Name: "jq", Versions: []string{"1.7"}}},
						Tasks:      []commands.ProjectImportedTask{{Name: "test", Description: "corre los tests"}, {Name: "e2e", Depends: []string{"build"}}},
						Displaced:  []catalog.MiseDisplaced{{Kind: "tool", Name: "jq", By: "jq"}},
						Excluded:   []catalog.MiseExcluded{{Task: "e2e", Dependency: "build"}},
					}
				}
			}
			h := newHarness(t, f, size[0], size[1])
			h.toProjectTools("pagos")
			h.mustShow("herramientas")
			h.tabHas("hay herramientas sin fijar", "jq manual · fijada", "yq manual · sin fijar", "node 22 · importada · sin fijar",
				"tareas importadas de api", "test corre los tests",
				"desplazada: herramienta jq, la declara mise.toml (jq)", "fuera: la tarea e2e necesita build, que no está", "Las tareas escritas a mano en mise.toml no se listan.")
		})
	}
	h := newHarness(t, miseFakeProjs(), 120, 36)
	h.toProjectTools("facturas")
	h.tabHas("No declara herramientas ni tareas importadas.", "Las tareas escritas a mano en mise.toml no se listan.")
	// Abrir la pestaña no se conecta a nada.
	if n := importCount(h.f); n != 0 {
		t.Fatalf("se conectó: %d llamadas", n)
	}
}

// Fijar: corre en segundo plano, no se ofrece otra vez mientras corre, y al
// terminar dice que el lockfile se actualizó y muestra yq fijada.
func TestProjectLock(t *testing.T) {
	f := miseFakeProjs()
	f.gate("lock:pagos")
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:lock")
	h.tabHas("fijando las herramientas…")
	// El manager sigue respondiendo, y no ofrece otra operación de mise.
	h.keys("left")
	h.keys("space")
	if h.menuHas("adm:lock") || h.menuHas("adm:import") {
		t.Fatalf("ofrece otra operación con una en curso: %v", h.m.menu())
	}
	h.keys("esc")
	if cmd := h.m.startLock("pagos"); cmd != nil {
		t.Fatal("una segunda operación sobre pagos se lanzó")
	}
	f.release("lock:pagos")
	h.settle()
	if h.m.notice != "lockfile de pagos: actualizado" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	h.keys("right")
	h.tabHas("Lockfile actualizado.", "yq manual · fijada", "lockfile completo")
	if got := f.list(&f.misef().lockCalls); !slices.Equal(got, []string{"project pagos"}) {
		t.Fatalf("fijados: %v", got)
	}
}

// Docker no responde: el error con su causa.
func TestProjectLockDockerDown(t *testing.T) {
	f := miseFakeProjs()
	f.misef().lockErr = map[string]error{"project pagos": cmdErr("docker.unavailable", "Docker no responde en este host")}
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:lock")
	h.settle()
	h.tabHas("No se pudieron fijar las herramientas: Docker no responde en este host", "yq manual · sin fijar")
}

// Sin herramientas ni lockfile no se ofrece fijar.
func TestProjectLockNothing(t *testing.T) {
	h := newHarness(t, miseFakeProjs(), 120, 36)
	h.toProjectTools("facturas")
	h.keys("space")
	if h.menuHas("adm:lock") {
		t.Fatalf("ofrece fijar facturas: %v", h.m.menu())
	}
	if !h.menuHas("adm:import") || h.menuHas("adm:clear-import") {
		t.Fatalf("menú de facturas: %v", h.m.menu())
	}
}

// El resultado de fijar con otro filtro no nombra el proyecto.
func TestProjectLockOtherFilter(t *testing.T) {
	f := miseFakeProjs()
	f.gate("lock:infra")
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("infra")
	h.keys("space")
	h.pickMenu("adm:lock")
	h.filterTo("acme")
	f.release("lock:infra")
	h.settle()
	if h.m.notice != "se fijaron las herramientas de un proyecto fuera del filtro" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	h.mustNotShow("infra")
}

// importSource es un origen de import-mise para el fake: lo que revisa y
// aplica según la selección.
type importSource struct {
	// entries son las entradas compatibles del origen (tipo:nombre), y
	// approved, las ya importadas.
	entries  []string
	approved []string
	// skipped responde la revisión de una selección: si devuelve algo, la
	// selección no se puede aplicar.
	skipped func(tools, tasks []string) []catalog.MiseSkipped
	// conflicts son las entradas que repiten una declaración manual.
	conflicts []string
	// applied anota la selección aplicada.
	applied []string
	// failApply falla la aplicación sin la terminal.
	failApply error
}

func split2(e string) (kind, name string) {
	kind, name, _ = strings.Cut(e, ":")
	return kind, name
}

// respond es la respuesta de import-mise sobre src.
func (src *importSource) respond(f *fake) func(opts commands.ProjectImportMiseOptions) (commands.MiseImportResult, error) {
	return func(opts commands.ProjectImportMiseOptions) (commands.MiseImportResult, error) {
		r := commands.MiseImportResult{Project: opts.Project, Status: commands.MiseImportReviewed, Path: "projects/" + opts.Project + "/mise-import.toml"}
		entry := func(e string) commands.MiseImportEntry {
			k, n := split2(e)
			me := commands.MiseImportEntry{Kind: k, Name: n}
			if k == "tool" {
				me.Versions = []string{"22"}
			} else {
				me.Description = "corre " + n
			}
			return me
		}
		if opts.Clear {
			r.Mode = "clear"
			for _, e := range src.approved {
				r.Removed = append(r.Removed, entry(e))
			}
			if opts.Yes {
				r.Status = commands.MiseImportRemoved
				src.approved = nil
				f.mu.Lock()
				for i := range f.projects {
					if f.projects[i].ID == opts.Project {
						f.projects[i].Import = nil
						f.projects[i].Tools = slices.DeleteFunc(f.projects[i].Tools, func(t commands.ProjectTool) bool { return t.Origin == "imported" })
					}
				}
				f.mu.Unlock()
			}
			return r, nil
		}
		r.Origin = &commands.MiseImportOrigin{Workspace: opts.From, Repository: "api", File: "mise.toml"}
		selected := src.entries
		explicit := len(opts.Tools)+len(opts.Tasks) > 0
		if explicit {
			selected = nil
			for _, n := range opts.Tools {
				selected = append(selected, "tool:"+n)
			}
			for _, n := range opts.Tasks {
				selected = append(selected, "task:"+n)
			}
		}
		r.Explicit = explicit
		for _, e := range selected {
			k, n := split2(e)
			// Como el comando: un conflicto también figura en el diff.
			if slices.Contains(src.conflicts, e) {
				r.Conflicts = append(r.Conflicts, catalog.MiseConflict{Kind: k, Name: n, Manual: n})
			}
			switch {
			case slices.Contains(src.approved, e):
				r.Unchanged = append(r.Unchanged, e)
				r.UnchangedEntries = append(r.UnchangedEntries, catalog.MiseEntryRef{Kind: k, Name: n})
			default:
				r.Added = append(r.Added, entry(e))
			}
		}
		for _, e := range src.approved {
			if !slices.Contains(selected, e) {
				r.Removed = append(r.Removed, entry(e))
			}
		}
		if src.skipped != nil {
			r.Skipped = src.skipped(opts.Tools, opts.Tasks)
		}
		if !opts.Yes {
			return r, nil
		}
		if r.Blocked() {
			return r, cmdErr("mise.import_incompatible", "la selección no se puede aplicar")
		}
		f.mu.Lock()
		ceded := f.mise.lastCeded
		f.mu.Unlock()
		if src.failApply != nil && !ceded {
			return r, src.failApply
		}
		src.applied = slices.Clone(selected)
		src.approved = slices.Clone(selected)
		r.Status = commands.MiseImportCreated
		f.mu.Lock()
		for i := range f.projects {
			if f.projects[i].ID != opts.Project {
				continue
			}
			imp := &commands.ProjectMiseImport{Repository: "api"}
			tools := slices.DeleteFunc(f.projects[i].Tools, func(t commands.ProjectTool) bool { return t.Origin == "imported" })
			for _, e := range selected {
				k, n := split2(e)
				if k == "tool" {
					imp.Tools = append(imp.Tools, commands.ProjectImportedTool{Name: n, Versions: []string{"22"}})
					tools = append(tools, commands.ProjectTool{Name: n, Origin: "imported", Versions: []string{"22"}})
				} else {
					imp.Tasks = append(imp.Tasks, commands.ProjectImportedTask{Name: n, Description: "corre " + n})
				}
			}
			f.projects[i].Tools, f.projects[i].Import = tools, imp
		}
		f.mu.Unlock()
		return r, nil
	}
}

// startImport abre importar de pagos y elige el workspace ws.
func (h *harness) startImport(project, ws string) {
	h.t.Helper()
	h.toProjectTools(project)
	h.keys("space")
	h.pickMenu("adm:import")
	h.importShows("¿Desde qué workspace?")
	for h.m.imp.wss[h.m.imp.at] != ws {
		h.keys("down")
	}
	h.keys("enter")
	h.settle()
}

// boxTo lleva la casilla elegida a la de label y la marca o desmarca.
func (h *harness) boxTo(name string) {
	h.t.Helper()
	im := h.m.imp
	i := slices.IndexFunc(im.boxes, func(b importBox) bool { return b.name == name })
	if i < 0 {
		h.t.Fatalf("no hay casilla de %s: %+v", name, im.boxes)
	}
	for im.at < i {
		h.keys("down")
	}
	for im.at > i {
		h.keys("up")
	}
	h.keys("space")
}

func lastImport(f *fake) commands.ProjectImportMiseOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mise.importCalls[len(f.mise.importCalls)-1]
}

func importCount(f *fake) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mise == nil {
		return 0
	}
	return len(f.mise.importCalls)
}

func importFake(src *importSource) *fake {
	f := miseFakeProjs()
	f.misef().imports = src.respond(f)
	return f
}

// Importar dos de tres: la segunda revisión, con la selección explícita,
// muestra las altas; confirmarla las aplica y avisa que falta fijar.
func TestImportTwoOfThree(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			src := &importSource{entries: []string{"tool:node", "tool:jq", "task:test"}}
			f := importFake(src)
			h := newHarness(t, f, size[0], size[1])
			h.startImport("pagos", "api")
			h.importShows("Desde api: repositorio api, mise.toml", "[x] + herramienta node: 22", "[x] + herramienta jq: 22", "[x] + tarea test")
			if o := lastImport(f); o.From != "api" || len(o.Tools)+len(o.Tasks) != 0 || o.Yes {
				t.Fatalf("primera revisión: %+v", o)
			}
			h.boxTo("jq")
			h.importShows("[ ] + herramienta jq")
			h.keys("enter")
			h.settle()
			o := lastImport(f)
			if !slices.Equal(o.Tools, []string{"node"}) || !slices.Equal(o.Tasks, []string{"test"}) || o.Yes {
				t.Fatalf("segunda revisión: %+v", o)
			}
			h.importShows("Con la selección quedaría:", "+ herramienta node: 22", "+ tarea test")
			if strings.Contains(h.importText(), "jq") {
				t.Fatalf("la segunda revisión nombra jq: %s", h.importText())
			}
			h.keys("enter")
			h.settle()
			o = lastImport(f)
			if !o.Yes || !slices.Equal(o.Tools, []string{"node"}) || !slices.Equal(o.Tasks, []string{"test"}) {
				t.Fatalf("aplicación: %+v", o)
			}
			if h.m.imp != nil || h.m.mode != modeInfo {
				t.Fatalf("después de aplicar: ventana %+v, modo %v", h.m.imp, h.m.mode)
			}
			h.screenHas("Importación de mise de pagos guardada.", "falta fijarlas")
			h.keys("enter")
			h.tabHas("node 22 · importada", "test corre test")
			h.tabHasNot("jq 22")
		})
	}
}

// Con todas marcadas, la selección va explícita: una entrada que aparece
// en el origen después de revisar no se importa.
func TestImportNewEntryAfterReview(t *testing.T) {
	src := &importSource{entries: []string{"tool:node"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	f.mu.Lock()
	src.entries = append(src.entries, "tool:go")
	f.mu.Unlock()
	h.keys("enter")
	h.settle()
	h.keys("enter")
	h.settle()
	if o := lastImport(f); !o.Yes || !slices.Equal(o.Tools, []string{"node"}) {
		t.Fatalf("aplicación: %+v", o)
	}
	if !slices.Equal(src.applied, []string{"tool:node"}) {
		t.Fatalf("se aplicó %v", src.applied)
	}
}

// Nada marcado: no llama al comando y sugiere retirar.
func TestImportNothingMarked(t *testing.T) {
	src := &importSource{entries: []string{"tool:node", "task:test"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	h.boxTo("node")
	h.boxTo("test")
	h.keys("enter")
	h.settle()
	h.importShows("No hay nada marcado", "retira la importación")
	if n := importCount(f); n != 1 {
		t.Fatalf("llamadas: %d", n)
	}
}

// Una tarea marcada con su dependencia desmarcada no se puede confirmar,
// aunque haya otras entradas válidas; esc vuelve a las casillas.
func TestImportUnmarkedDependency(t *testing.T) {
	src := &importSource{entries: []string{"tool:node", "task:build", "task:test"}}
	src.skipped = func(tools, tasks []string) []catalog.MiseSkipped {
		if slices.Contains(tasks, "test") && !slices.Contains(tasks, "build") {
			return []catalog.MiseSkipped{{Kind: "task", Name: "test", Reason: "depende de build, que no está en la selección", Selected: true}}
		}
		return nil
	}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	h.boxTo("build")
	h.keys("enter")
	h.settle()
	h.importShows("! incompatible tarea test: depende de build", "No se puede aplicar")
	n := importCount(f)
	h.keys("enter")
	h.settle()
	if importCount(f) != n {
		t.Fatal("⏎ llamó al comando con una selección incompatible")
	}
	h.keys("esc")
	if h.m.imp == nil || h.m.imp.step != impBoxes {
		t.Fatalf("esc no volvió a las casillas: %+v", h.m.imp)
	}
	h.importShows("[ ] + tarea build", "[x] + tarea test")
}

// La dependencia la declara mise.toml: la revisión no la omite, y se puede
// confirmar.
func TestImportDependencyInManual(t *testing.T) {
	src := &importSource{entries: []string{"task:build", "task:test"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	h.boxTo("build")
	h.keys("enter")
	h.settle()
	h.importShows("+ tarea test", "⏎ la aplica")
	h.keys("enter")
	h.settle()
	if o := lastImport(f); !o.Yes || !slices.Equal(o.Tasks, []string{"test"}) {
		t.Fatalf("aplicación: %+v", o)
	}
}

// Las ya importadas sin cambios llevan casilla, marcada; desmarcar una
// muestra su baja antes de aplicar. Un nombre de tarea con «:» va entero.
func TestImportUnchangedEntries(t *testing.T) {
	src := &importSource{entries: []string{"tool:node", "tool:jq", "task:test:ci"}, approved: []string{"tool:node", "tool:jq", "task:test:ci"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	h.importShows("[x] = herramienta node: ya importada", "[x] = herramienta jq", "[x] = tarea test:ci")
	h.boxTo("jq")
	h.keys("enter")
	h.settle()
	if o := lastImport(f); !slices.Equal(o.Tools, []string{"node"}) || !slices.Equal(o.Tasks, []string{"test:ci"}) || o.Yes {
		t.Fatalf("segunda revisión: %+v", o)
	}
	h.importShows("- herramienta jq: 22 (sale)")
	if src.applied != nil {
		t.Fatal("se aplicó algo antes de confirmar")
	}
}

// Un conflicto con una herramienta manual: aceptar con ella marcada no
// aplica y dice por qué.
func TestImportConflict(t *testing.T) {
	src := &importSource{entries: []string{"tool:node", "task:test"}, conflicts: []string{"tool:node"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	h.importShows("[x] ! herramienta node: 22; conflicto, ya la declara mise.toml (node)")
	if n := len(h.m.imp.boxes); n != 2 {
		t.Fatalf("casillas: %+v", h.m.imp.boxes)
	}
	h.keys("enter")
	h.settle()
	h.importShows("No se puede aplicar")
	h.keys("enter")
	h.settle()
	if src.applied != nil || lastImport(f).Yes {
		t.Fatal("aplicó con un conflicto")
	}
}

// La aplicación necesita la terminal: t la repite con la misma selección.
func TestImportApplyInTerminal(t *testing.T) {
	src := &importSource{entries: []string{"tool:node", "tool:jq"}, failApply: cmdErr("target.ssh_failed", "ssh: Host key verification failed.")}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	h.boxTo("jq")
	h.keys("enter")
	h.settle()
	h.keys("enter")
	h.settle()
	h.importShows("Host key verification failed", "t lo repite con la terminal")
	if !h.barHas("t", "terminal") {
		t.Fatalf("barra: %q", lastLine(h.screen()))
	}
	// Lo cedido corre de verdad: con la terminal, el comando puede preguntar.
	h.m.execRun = func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	h.keys("t")
	h.settle()
	o := lastImport(f)
	if !o.Yes || o.From != "api" || !slices.Equal(o.Tools, []string{"node"}) || len(o.Tasks) != 0 {
		t.Fatalf("repetición: %+v", o)
	}
	if got := f.list(&f.misef().importCeded); !slices.Equal(got, []string{"pagos"}) {
		t.Fatalf("con la terminal: %v", got)
	}
	if !slices.Equal(src.applied, []string{"tool:node"}) {
		t.Fatalf("aplicado: %v", src.applied)
	}
	h.screenHas("Importación de mise de pagos guardada.")
}

// Sin workspaces, dice que hace falta uno y no llama a nada.
func TestImportNoWorkspaces(t *testing.T) {
	f := importFake(&importSource{})
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("facturas")
	h.keys("space")
	h.pickMenu("adm:import")
	h.importShows("Hace falta un workspace del proyecto para leer su repositorio")
	h.keys("enter")
	if h.m.imp != nil || importCount(f) != 0 {
		t.Fatalf("ventana %+v, llamadas %d", h.m.imp, importCount(f))
	}
}

// Solo se ofrecen los workspaces a la vista.
func TestImportPickVisible(t *testing.T) {
	f := importFake(&importSource{})
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:import")
	if got := h.m.imp.wss; !slices.Equal(got, []string{"api", "notas"}) {
		t.Fatalf("workspaces: %v", got)
	}
}

// Una importación en curso no deja fijar el mismo proyecto.
func TestImportBlocksLock(t *testing.T) {
	src := &importSource{entries: []string{"tool:node"}}
	f := importFake(src)
	f.gate("import:pagos")
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:import")
	h.keys("enter")
	h.importShows("Leyendo el mise.toml de api")
	if h.m.canLock("pagos") {
		t.Fatal("ofrece fijar con una importación en curso")
	}
	h.keys("esc")
	f.release("import:pagos")
	h.settle()
	if h.m.imp == nil || h.m.imp.step != impPick || h.m.imp.first != nil {
		t.Fatalf("cancelar la revisión: %+v", h.m.imp)
	}
}

// Retirar: la confirmación empieza en cancelar; confirmar retira y avisa que
// falta fijar.
func TestImportClear(t *testing.T) {
	src := &importSource{approved: []string{"tool:node", "task:test"}}
	f := importFake(src)
	for i := range f.projects {
		if f.projects[i].ID == "pagos" {
			f.projects[i].Tools = append(f.projects[i].Tools, commands.ProjectTool{Name: "node", Origin: "imported", Versions: []string{"22"}})
			f.projects[i].Import = &commands.ProjectMiseImport{Repository: "api",
				Tools: []commands.ProjectImportedTool{{Name: "node", Versions: []string{"22"}}},
				Tasks: []commands.ProjectImportedTask{{Name: "test", Description: "corre test"}}}
		}
	}
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.tabHas("node 22 · importada", "test corre test")
	h.keys("space")
	h.pickMenu("adm:clear-import")
	h.settle()
	h.importShows("¿Retirar la importación de mise de pagos?", "- herramienta node: 22 (sale)", "- tarea test:", `description "corre test" (sale)`)
	// Empieza en cancelar: ⏎ no retira.
	h.keys("enter")
	if h.m.imp != nil || src.approved == nil || lastImport(f).Yes {
		t.Fatal("⏎ en cancelar retiró")
	}
	h.keys("space")
	h.pickMenu("adm:clear-import")
	h.settle()
	h.keys("right", "enter")
	h.settle()
	if o := lastImport(f); !o.Clear || !o.Yes {
		t.Fatalf("retirar: %+v", o)
	}
	h.screenHas("Importación de mise de pagos retirada.", "falta fijarlas")
	h.keys("enter")
	h.tabHasNot("node 22", "corre test")
}

// Retirar se ofrece aunque todas las entradas estén desplazadas.
func TestImportClearDisplaced(t *testing.T) {
	f := importFake(&importSource{})
	for i := range f.projects {
		if f.projects[i].ID == "pagos" {
			f.projects[i].Import = &commands.ProjectMiseImport{Repository: "api",
				Tools:     []commands.ProjectImportedTool{{Name: "jq", Versions: []string{"1.7"}}},
				Displaced: []catalog.MiseDisplaced{{Kind: "tool", Name: "jq", By: "jq"}}}
		}
	}
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.tabHas("desplazada: herramienta jq")
	h.keys("space")
	if !h.menuHas("adm:clear-import") {
		t.Fatalf("no ofrece retirar: %v", h.m.menu())
	}
}

// Una aplicación cuya ventana se cerró termina con otro filtro: el
// resultado no nombra el proyecto.
func TestImportResultOtherFilter(t *testing.T) {
	src := &importSource{entries: []string{"tool:node"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("infra", "infra")
	h.keys("enter")
	h.settle()
	f.gate("import:infra")
	h.keys("enter")
	h.importShows("Aplicando la selección")
	h.keys("esc")
	if h.m.imp != nil {
		t.Fatal("esc no cerró la ventana mientras aplicaba")
	}
	h.filterTo("acme")
	f.release("import:infra")
	h.settle()
	if h.m.notice != "terminó una importación de mise en un proyecto fuera del filtro" {
		t.Fatalf("aviso: %q", h.m.notice)
	}
	if h.m.info == nil || !slices.Equal(h.m.info.build(h.m), []string{"Terminó una importación de mise en un proyecto fuera del filtro.", "Cambiaron sus herramientas: falta fijarlas."}) {
		t.Fatalf("ventana: %+v", h.m.info)
	}
	h.mustNotShow("infra")
	if !slices.Equal(src.applied, []string{"tool:node"}) {
		t.Fatalf("aplicado: %v", src.applied)
	}
}

// Una tarea del repositorio que también declara mise.toml, de la que
// depende otra: es una sola casilla, y desmarcarla la saca de la selección.
func TestImportConflictDependency(t *testing.T) {
	src := &importSource{entries: []string{"task:build", "task:test"}, conflicts: []string{"task:build"}}
	f := importFake(src)
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	if n := len(h.m.imp.boxes); n != 2 {
		t.Fatalf("casillas: %+v", h.m.imp.boxes)
	}
	h.boxTo("build")
	h.keys("enter")
	h.settle()
	if o := lastImport(f); !slices.Equal(o.Tasks, []string{"test"}) || len(o.Tools) != 0 {
		t.Fatalf("segunda revisión: %+v", o)
	}
	h.importShows("+ tarea test", "⏎ la aplica")
	h.keys("enter")
	h.settle()
	if !slices.Equal(src.applied, []string{"task:test"}) {
		t.Fatalf("aplicado: %v", src.applied)
	}
}

// q con una revisión en curso pregunta; esc desiste, y q con c sale.
func TestImportQuitWhileReviewing(t *testing.T) {
	src := &importSource{entries: []string{"tool:node"}}
	f := importFake(src)
	f.gate("import:pagos")
	h := newHarness(t, f, 120, 36)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:import")
	h.keys("enter")
	h.keys("q")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.keys("esc")
	if h.m.mode != modeImport || h.m.imp.running != miseReview {
		t.Fatalf("esc: modo %v, %+v", h.m.mode, h.m.imp)
	}
	h.keys("q", "c")
	h.until("salir", func() bool { return h.quit })
}

// A 80×24, un valor largo se parte en filas y avpág llega hasta la última
// omitida, aunque la casilla elegida quede arriba.
func TestImportLongReview(t *testing.T) {
	src := &importSource{entries: []string{"task:" + strings.Repeat("larga", 6)}}
	src.skipped = func(_, _ []string) []catalog.MiseSkipped {
		var out []catalog.MiseSkipped
		for i := range 30 {
			out = append(out, catalog.MiseSkipped{Kind: "task", Name: fmt.Sprintf("t%02d", i), Reason: "usa una clave que no se importa"})
		}
		return out
	}
	f := importFake(src)
	h := newHarness(t, f, 80, 24)
	h.startImport("pagos", "api")
	// La descripción entera, partida.
	h.importShows("corre " + strings.Repeat("larga", 6))
	for range 10 {
		h.keys("pgdown")
	}
	h.importShows("omitida tarea t29")
	if h.m.imp.at != 0 {
		t.Fatalf("avpág movió la casilla: %d", h.m.imp.at)
	}
	// Moverse trae la casilla otra vez a la vista.
	h.keys("up")
	h.importShows("[x] + tarea larga")
}

// Un error con texto del repositorio se muestra escapado.
func TestImportErrorEscaped(t *testing.T) {
	f := miseFakeProjs()
	f.misef().imports = func(commands.ProjectImportMiseOptions) (commands.MiseImportResult, error) {
		return commands.MiseImportResult{}, cmdErr("mise.config_invalid", "clave duplicada \x1b[31mroja")
	}
	h := newHarness(t, f, 120, 36)
	h.startImport("pagos", "api")
	top, _, _ := h.m.importWindow(h.m.width, h.m.height)
	if strings.Contains(top, "\x1b[31mroja") {
		t.Fatal("la secuencia de escape llegó a la pantalla")
	}
	h.importShows(`\x1b[31mroja`)
}
