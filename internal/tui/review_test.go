package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Los tests de este archivo reproducen lo que encontró la primera revisión
// independiente (handoff.md, «Revisión»): cada uno fallaba antes del arreglo.

// Una passphrase pedida por algo que el filtro ya oculta no cede la
// terminal: el aviso de la terminal lo nombraría.
func TestHiddenPassphraseDoesNotCede(t *testing.T) {
	f := dayFake()
	delete(f.down, "vps")
	f.openErr["infra"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
	h := newHarness(t, f, 80, 24)
	h.choose("infra")
	f.gate("open:infra")
	h.keys("enter")
	h.keys("f", "space", "enter") // solo acme
	f.release("open:infra")
	h.settle()
	if h.execs != 0 {
		t.Fatalf("se cedió la terminal %d veces para lo que el filtro oculta", h.execs)
	}
	if e := h.m.entries["infra"]; e.action != nil || e.failure == nil {
		t.Fatalf("infra: %+v", e)
	}
}

// Con un filtro recordado, un catálogo que no se lee no muestra su detalle:
// puede nombrar un proyecto que el filtro oculta.
func TestCatalogProblemWithRememberedFilter(t *testing.T) {
	for _, remembered := range [][]string{{"acme"}, nil} {
		f := dayFake()
		f.loadErr = cmdErr("catalog.invalid", "projects/infra/project.toml: identities vacío")
		f.remembered = remembered
		h := newHarness(t, f, 80, 24)
		h.mustShow("El catálogo no es válido", "yoby catalog validate")
		if remembered != nil {
			h.mustNotShow("infra")
			h.mustShow("el detalle no se muestra")
		} else {
			h.mustShow("projects/infra/project.toml")
		}
	}
}

// Un error que nombra un target fuera del filtro no se muestra entero.
func TestFailureNamingHiddenTarget(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"acme"}
	f.openErr["notas"] = cmdErr("target.unreachable", `el target "lejos" es otra máquina (esta máquina es "vps") y no declara alias SSH`)
	h := newHarness(t, f, 120, 36)
	h.choose("notas")
	h.keys("enter")
	if h.m.entries["notas"].failure == nil {
		t.Fatal("la apertura de notas no falló")
	}
	h.mustNotShow("vps")
	h.mustShow("target.unreachable", "el detalle", "open notas`")
}

// Después de un apagado que falló por SSH, t conecta con el target: nunca
// abre.
func TestTerminalAfterStopFailure(t *testing.T) {
	f := dayFake()
	f.stopErr["api"] = cmdErr("target.ssh_failed", "ssh: Connection refused")
	h := newHarness(t, f, 80, 24)
	h.keys("space", "x", "enter", "enter")
	if e := h.m.entries["api"]; e.failure == nil || e.failure.kind != actionStop {
		t.Fatalf("api: %+v", e)
	}
	h.keys("t")
	if h.execs != 1 {
		t.Fatalf("t pidió la terminal %d veces", h.execs)
	}
	if e := h.m.entries["api"]; e.action != nil || len(f.list(&f.opened)) != 0 {
		t.Fatalf("t abrió api: %+v, aperturas %v", e.action, f.list(&f.opened))
	}
	if st := h.m.targets["laptop"]; st == nil || !st.querying {
		t.Fatal("t no conectó con laptop")
	}
}

// Con el menú abierto, la respuesta de otro target no cambia lo elegido,
// aunque todavía siguiera al primero.
func TestMenuFreezesSelection(t *testing.T) {
	f := newFake()
	f.project("p")
	f.workspace("a", "p", "t1", commands.WorkspaceRunning, hoursAgo(2))
	f.workspace("b", "p", "t2", commands.WorkspaceRunning, hoursAgo(1))
	f.gate("q:t2")
	h := newHarness(t, f, 80, 24)
	if h.m.selected != "a" {
		t.Fatalf("antes del menú, elegido = %q", h.m.selected)
	}
	h.keys("space")
	f.release("q:t2")
	h.settle()
	if h.m.selected != "a" {
		t.Fatalf("con el menú abierto, lo elegido pasó a %q", h.m.selected)
	}
	if it, _ := h.m.menuSelected(); it.name != "abrir a" {
		t.Fatalf("en el menú: %q", it.name)
	}
}

// Lo que se borró o se creó fuera del manager desaparece o aparece en la
// siguiente consulta, y lo borrado deja de estar elegido.
func TestChangesOutsideTheCatalog(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.choose("notas")
	f.mu.Lock()
	f.items = slices.DeleteFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "notas" })
	f.items = append(f.items, commands.WorkspaceListItem{Workspace: "nuevo", Project: "pagos", Labels: []string{"acme"}, Target: "laptop", Identity: "trabajo"})
	f.state["nuevo"] = commands.WorkspaceStopped
	f.mu.Unlock()
	h.send(tickMsg{})
	rows := h.rowIDs()
	if slices.Contains(rows, "notas") || !slices.Contains(rows, "nuevo") {
		t.Fatalf("filas = %v", rows)
	}
	if h.m.selected == "notas" || h.m.selectedEntry() == nil {
		t.Fatalf("elegido = %q", h.m.selected)
	}
	// El de un target que no respondió sigue: no se sabe si se borró.
	if !slices.Contains(rows, "infra") {
		t.Fatalf("infra desapareció con su target caído: %v", rows)
	}
}

// Escribir en el menú el nombre del elegido lleva a «ir a», que no abre.
func TestMenuNameOfSelectedDoesNotOpen(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.choose("web")
	h.keys("space")
	h.typeText("web")
	if it, _ := h.m.menuSelected(); it.id != "ws:web" {
		t.Fatalf("primera fila del menú con «web» = %+v", it)
	}
	h.keys("enter")
	if got := f.list(&f.opened); len(got) != 0 {
		t.Fatalf("abrió %v", got)
	}
	if h.m.selected != "web" || h.m.mode != modeList {
		t.Fatalf("elegido %q, modo %v", h.m.selected, h.m.mode)
	}
}

// Una apertura cancelada cuenta como cancelada aunque el error no lo diga.
func TestCancelledWithProcessError(t *testing.T) {
	f := stoppedPair()
	f.cancelErr["api"] = fmt.Errorf("ssh-add: signal: killed")
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter", "q", "c")
	h.until("salir después de cancelar", func() bool { return h.quit })
	if fl := h.m.entries["api"].failure; fl == nil || !fl.cancelled {
		t.Fatalf("fallo = %+v", fl)
	}
}

// Elegir esperar y salir no descarta la passphrase que pide la apertura.
func TestWaitingQuitStillAsksPassphrase(t *testing.T) {
	f := stoppedPair()
	f.openErrOnce["api"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter", "q", "e")
	f.release("open:api")
	h.settle()
	if h.quit {
		t.Fatal("salió sin preguntar la passphrase")
	}
	if h.execs != 1 || h.m.entries["api"].action == nil || !h.m.entries["api"].action.ceded {
		t.Fatalf("pedidos de la terminal = %d, api %+v", h.execs, h.m.entries["api"].action)
	}
}

// La última apertura es la hora en que se lanzó, no la de la respuesta; y la
// que anotó yoby la reemplaza aunque sea anterior.
func TestLastOpenedIsLaunchTime(t *testing.T) {
	f := stoppedPair()
	h := newHarness(t, f, 80, 24)
	t0 := now.Add(time.Hour)
	clock := t0
	h.m.cmds.Now = func() time.Time { return clock }
	f.gate("open:api")
	h.choose("api")
	h.keys("enter")
	clock = t0.Add(time.Minute)
	h.choose("web")
	h.keys("enter")
	clock = t0.Add(2 * time.Minute)
	f.release("open:api")
	h.settle()
	if got := strings.Join(h.rowIDs(), " "); got != "web api" {
		t.Fatalf("orden = %q: api abrió antes que web", got)
	}
	if e := h.m.entries["api"]; !e.lastOpened.Equal(t0) || !e.estimated {
		t.Fatalf("api: %v, estimada %v", e.lastOpened, e.estimated)
	}
	real := t0.Add(-time.Second)
	f.mu.Lock()
	for i := range f.items {
		if f.items[i].Workspace == "api" {
			f.items[i].LastOpened = &real
		}
	}
	f.mu.Unlock()
	h.send(tickMsg{})
	if e := h.m.entries["api"]; !e.lastOpened.Equal(real) || e.estimated {
		t.Fatalf("después de consultar, api: %v, estimada %v", e.lastOpened, e.estimated)
	}
}

// A 80×24, un error largo se lee entero: va antes de repositorios y ajustes.
func TestPreviewShowsTheWholeError(t *testing.T) {
	f := dayFake()
	msg := strings.Repeat("el clonado de pagos-repo falló porque el servidor cerró la conexión ", 3) + "FIN-DEL-ERROR"
	f.openErr["notas"] = cmdErr("clone.failed", msg)
	h := newHarness(t, f, 80, 24)
	h.choose("notas")
	h.keys("enter")
	h.mustShow("FIN-DEL-ERROR")
}

// Con un filtro recordado y ninguna label en el catálogo, f lo quita.
func TestFilterWithoutLabels(t *testing.T) {
	f := newFake()
	f.project("pagos")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 80, 24)
	h.mustShow("Pulsa", "f")
	h.keys("f")
	if h.m.mode != modeFilter {
		t.Fatalf("f no abrió el filtro: modo %v", h.m.mode)
	}
	h.mustShow("El catálogo ya no tiene labels", "⏎ quita el filtro")
	h.keys("enter")
	if len(h.m.forgotten) != 0 || len(h.m.filter) != 0 || !slices.Equal(h.rowIDs(), []string{"api"}) {
		t.Fatalf("filtro %v, olvidado %v, filas %v", h.m.filter, h.m.forgotten, h.rowIDs())
	}
}

// A 80×24, lo elegido en el menú y en el filtro sigue a la vista al bajar.
func TestOverlaysScroll(t *testing.T) {
	f := newFake()
	var labels []string
	for i := range 25 {
		labels = append(labels, fmt.Sprintf("cliente-%02d", i))
	}
	f.project("p", labels...)
	for i := range 15 {
		f.workspace(fmt.Sprintf("w%02d", i), "p", "laptop", commands.WorkspaceStopped, nil)
	}
	h := newHarness(t, f, 80, 24)
	h.keys("space")
	h.typeText("w")
	for range 20 {
		h.keys("down")
	}
	it, _ := h.m.menuSelected()
	if it.id != "ws:w14" {
		t.Fatalf("al bajar, elegido en el menú = %q", it.id)
	}
	h.mustShow("ir a w14")
	h.keys("esc", "f")
	for range 30 {
		h.keys("down")
	}
	h.mustShow("cliente-24")
	h.keys("space")
	h.mustShow("[x] cliente-24")
}

// Con la terminal chica, la pregunta de salir se ve y responde.
func TestQuitWhileTooSmall(t *testing.T) {
	f := stoppedPair()
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter")
	h.send(tea.WindowSizeMsg{Width: 79, Height: 24})
	h.keys("q")
	h.mustShow("Hay 1 en curso", "no salir")
	h.keys("esc")
	if h.m.mode != modeList || h.quit {
		t.Fatalf("esc: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.keys("q", "c")
	h.until("salir después de cancelar", func() bool { return h.quit })
}

// Una consulta que empezó antes de una apertura que salió bien no anuncia
// que su target no responde.
func TestOldQueryFailureAfterOpen(t *testing.T) {
	f := dayFake()
	delete(f.down, "vps")
	h := newHarness(t, f, 80, 24)
	h.choose("notas")
	f.mu.Lock()
	f.down["laptop"] = "target.ssh_failed"
	f.mu.Unlock()
	f.gate("q:laptop")
	h.send(tickMsg{})
	f.mu.Lock()
	delete(f.down, "laptop")
	f.mu.Unlock()
	h.keys("enter")
	f.release("q:laptop")
	h.settle()
	if e := h.m.entries["notas"]; e.state != commands.WorkspaceRunning {
		t.Fatalf("notas = %q", e.state)
	}
	if st := h.m.targets["laptop"]; st.err != nil {
		t.Fatalf("laptop quedó como que no responde: %+v", st.err)
	}
	h.mustNotShow("no responde")
}
