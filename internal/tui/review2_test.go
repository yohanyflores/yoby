package tui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Ronda 2 de la revisión independiente: cada test reproduce un escenario del
// revisor.

// Con un filtro, un error del catálogo al abrir no muestra su detalle, y uno
// que nombra un proyecto sin workspaces o una label de otro cliente tampoco.
func TestCatalogErrorWhileFiltered(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"catálogo inválido", &commands.Error{Code: "catalog.invalid", Category: commands.CategoryCatalogInvalid, Message: "projects/nuevo/project.toml: label repetida"}},
		{"proyecto sin workspaces", cmdErr("project.invalid", "projects/secreto/project.toml: label repetida")},
		{"label de otro cliente", cmdErr("project.invalid", "la label globex está repetida")},
		// Un workspace creado después de leer la lista, que el manager no
		// conoce, nombrado por local.toml.
		{"configuración local", cmdErr("config.local_invalid", `interaction.workspaces.nomina.open_in: "x" no es un lugar`)},
	} {
		for _, stop := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, apagar %v", tc.name, stop), func(t *testing.T) {
				f := dayFake()
				f.project("secreto", "globex")
				f.remembered = []string{"acme"}
				f.openErr["api"], f.stopErr["api"] = tc.err, tc.err
				h := newHarness(t, f, 120, 36)
				h.choose("api")
				if stop {
					h.keys("space", "x", "enter", "enter")
				} else {
					h.keys("enter")
				}
				if h.m.entries["api"].failure == nil {
					t.Fatal("api no falló")
				}
				h.mustNotShow("secreto", "globex", "nuevo", "nomina")
				h.mustShow("filtro oculta")
			})
		}
	}
}

// Aplicar otro filtro quita la búsqueda escrita antes.
func TestFilterClearsSearch(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("/", "i", "n", "f", "r", "a", "down")
	if h.m.search != "infra" {
		t.Fatalf("búsqueda = %q", h.m.search)
	}
	h.keys("f")
	for h.m.labelAt < len(h.m.catalogLabels()) && h.m.catalogLabels()[h.m.labelAt] != "acme" {
		h.keys("down")
	}
	h.keys("space", "enter")
	if h.m.search != "" {
		t.Fatalf("la búsqueda %q sigue puesta con otro filtro", h.m.search)
	}
	h.mustNotShow("⌕ infra")
	h.mustShow("api")
}

// Filtro recordado sin labels en el catálogo: moverse y marcar no rompen nada,
// y la barra dice cómo quitarlo.
func TestEmptyFilterKeys(t *testing.T) {
	f := newFake()
	f.project("p")
	f.workspace("a", "p", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 80, 24)
	h.keys("f", "down", "space", "up", "space")
	h.mustShow("ya no tiene labels")
	// La barra dice cómo quitarlo, y responde al clic.
	h.clickOn("key", "enter")
	if len(h.m.filter) != 0 || len(h.m.forgotten) != 0 || h.m.mode != modeList {
		t.Fatalf("filtro %v, olvidado %v, modo %v", h.m.filter, h.m.forgotten, h.m.mode)
	}
}

// Las labels recordadas desaparecen pero quedan otras: la barra del filtro
// dice cómo aplicar.
func TestForgottenFilterWithOtherLabels(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"viejo"}
	h := newHarness(t, f, 80, 24)
	h.keys("f")
	h.mustShow("aplicar")
	h.keys("space", "enter")
	if len(h.m.filter) != 1 {
		t.Fatalf("filtro = %v", h.m.filter)
	}
}

// Con el menú sobre api, si api desaparece (borrado fuera), el menú queda sin
// acción elegida: el enter que iba a abrir api no abre otro.
func TestMenuOfVanishedWorkspace(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.choose("api")
	h.keys("space")
	f.mu.Lock()
	f.items = slices.DeleteFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "api" })
	f.mu.Unlock()
	h.send(tickMsg{})
	h.mustShow("api ya no está")
	h.keys("enter")
	if got := f.list(&f.opened); len(got) != 0 {
		t.Fatalf("abrió %v sin que nadie lo eligiera", got)
	}
}

// En una lista larga, dos clics en la misma fila la abren aunque el primero
// la haya traído a la vista.
func TestDoubleClickInLongList(t *testing.T) {
	f := newFake()
	f.project("p")
	name := func(i int) string { return fmt.Sprintf("w%02d", i) }
	for i := range 30 {
		f.workspace(name(i), "p", "laptop", commands.WorkspaceStopped, hoursAgo(i+1))
	}
	h := newHarness(t, f, 80, 24)
	clock := now
	h.m.cmds.Now = func() time.Time { return clock }
	h.keys("G")
	z := h.hitOf("row", name(20))
	h.click(3, z.y0)
	if h.m.selected != name(20) {
		t.Fatalf("el primer clic eligió %s", h.m.selected)
	}
	clock = clock.Add(100 * time.Millisecond)
	h.click(3, z.y0)
	if got := f.list(&f.opened); !slices.Equal(got, []string{name(20)}) {
		t.Fatalf("aperturas = %v, elegido %s", got, h.m.selected)
	}
}

// Un clic, la rueda y otro clic en la misma fila no son un doble clic.
func TestWheelBreaksDoubleClick(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	clock := now
	h.m.cmds.Now = func() time.Time { return clock }
	h.clickOn("row", "web")
	h.send(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown})
	h.send(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelUp})
	clock = clock.Add(100 * time.Millisecond)
	h.clickOn("row", "web")
	if got := f.list(&f.opened); len(got) != 0 {
		t.Fatalf("abrió %v", got)
	}
}

// Las flechas de la barra del filtro mueven la selección.
func TestFooterArrows(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("f")
	at := h.m.labelAt
	h.clickOn("key", "↓")
	if h.m.labelAt != at+1 {
		t.Fatalf("↓ dejó la label en %d", h.m.labelAt)
	}
	h.clickOn("key", "↑")
	if h.m.labelAt != at {
		t.Fatalf("↑ dejó la label en %d", h.m.labelAt)
	}
}

// Un URL largo en un fallo se parte en filas: no se pierde en «…».
func TestLongWordInPreview(t *testing.T) {
	f := dayFake()
	url := "https://git.example.org/organizacion/producto/subproyecto/backend.git"
	f.openErr["api"] = cmdErr("clone.failed", "no se pudo clonar "+url+": el servidor no responde")
	h := newHarness(t, f, 80, 24)
	h.choose("api")
	h.keys("enter")
	// Partido en filas: cada trozo, entero.
	h.mustShow("https://git.example.org/organiza", "subproyecto/backen", "d.git: el servidor no responde")
}

// Un fallo viejo del target, una consulta que falla tarde y una apertura que
// salió bien entretanto: no queda «no responde».
func TestOldTargetErrorClearedByFreshOpen(t *testing.T) {
	f := dayFake()
	f.down["laptop"] = "target.ssh_failed"
	h := newHarness(t, f, 80, 24)
	if st := h.m.targets["laptop"]; st == nil || st.err == nil {
		t.Fatal("laptop no quedó con su fallo")
	}
	f.gate("q:laptop")
	h.keys("r")
	f.mu.Lock()
	delete(f.down, "laptop")
	f.mu.Unlock()
	h.choose("api")
	h.keys("enter")
	f.mu.Lock()
	f.down["laptop"] = "target.ssh_failed"
	f.mu.Unlock()
	f.release("q:laptop")
	h.settle()
	if st := h.m.targets["laptop"]; st.err != nil {
		t.Fatalf("laptop sigue con %+v", st.err)
	}
}

// La respuesta de una consulta vieja, llegada después de la de una más
// nueva, no pisa lo que dijo la nueva.
func TestOlderQueryAfterNewer(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	st := h.m.targets["laptop"]
	old := st.started
	h.m.seq++
	st.started = h.m.seq
	h.send(targetMsg{target: "laptop", seq: st.started, res: commands.WorkspaceListResult{Workspaces: []commands.WorkspaceListItem{
		{Workspace: "api", Project: "pagos", Target: "laptop", State: commands.WorkspaceStopped},
	}}})
	h.send(targetMsg{target: "laptop", seq: old, res: commands.WorkspaceListResult{Workspaces: []commands.WorkspaceListItem{
		{Workspace: "api", Project: "pagos", Target: "laptop", State: commands.WorkspaceRunning},
	}}})
	if got := h.m.entries["api"].state; got != commands.WorkspaceStopped {
		t.Fatalf("api = %s", got)
	}
}

// El menú sobre el único workspace, que desaparece: el menú se cierra.
func TestMenuOfLastWorkspace(t *testing.T) {
	f := newFake()
	f.project("p")
	f.workspace("a", "p", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	h := newHarness(t, f, 80, 24)
	h.keys("space")
	f.mu.Lock()
	f.items = nil
	f.mu.Unlock()
	h.send(tickMsg{})
	if h.m.mode == modeMenu {
		t.Fatal("el menú sigue abierto sin workspaces")
	}
}

// Un error que no entra a 80×24 se recorre hasta el final, con avpág y con
// la rueda sobre la vista previa.
func TestLongErrorScrolls(t *testing.T) {
	msg := "Cloning into 'backend'... git@git.example.org: Permission denied (publickey). fatal: Could not read from remote repository. " +
		"Please make sure you have the correct access rights and the repository exists. " +
		"yoby: la llave del perfil no tiene acceso a git@git.example.org:organizacion/producto/subproyecto/backend.git; " +
		"revisa que esté cargada en el agente y que ~/.ssh/config no elija otra para ese servidor. Al final: FIN-DEL-ERROR"
	for _, wheel := range []bool{false, true} {
		f := dayFake()
		f.openErr["api"] = cmdErr("clone.failed", msg)
		h := newHarness(t, f, 80, 24)
		h.choose("api")
		h.keys("enter")
		h.mustShow("más: avpág")
		h.mustNotShow("FIN-DEL-ERROR")
		for range 10 {
			if wheel {
				h.send(tea.MouseWheelMsg{X: 70, Y: 10, Button: tea.MouseWheelDown})
			} else {
				h.keys("pgdown")
			}
		}
		h.mustShow("FIN-DEL-ERROR", "repág vuelve arriba")
		if h.m.selected != "api" {
			t.Fatalf("rueda %v: recorrer la vista previa eligió %s", wheel, h.m.selected)
		}
		// Y de vuelta arriba.
		for range 10 {
			if wheel {
				h.send(tea.MouseWheelMsg{X: 70, Y: 10, Button: tea.MouseWheelUp})
			} else {
				h.keys("pgup")
			}
		}
		h.mustShow("más: avpág")
		h.mustNotShow("FIN-DEL-ERROR")
		h.keys("pgdown")
		// Elegir otro la vuelve al principio.
		h.keys("down", "up")
		h.mustNotShow("FIN-DEL-ERROR")
	}
}
