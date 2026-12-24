package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// enter va a la ventana que ya estaba: el estado de la fila y lo que diga
// una consulta en curso quedan como estaban, la última apertura se
// actualiza y no hay aviso propio (ADR-0041).
func TestEnterGoesToTheWindow(t *testing.T) {
	f := stoppedPair()
	f.windows["api"] = true
	h := newHarness(t, f, 120, 36)
	e := h.m.entries["api"]
	changed := e.changed

	// Una consulta empezó antes y responde después, con la hora vieja.
	f.gate("q:laptop")
	h.keys("r")
	h.keys("enter")
	if got := f.list(&f.openNew); len(got) != 0 {
		t.Fatalf("enter no pide otra ventana: %v", got)
	}
	if e.action != nil || e.failure != nil || e.changed != changed || e.state != commands.WorkspaceStopped {
		t.Fatalf("ir a la ventana tocó la fila: %+v", e)
	}
	if !e.lastOpened.Equal(now) || e.estimated {
		t.Fatalf("última apertura = %v, estimada %v", e.lastOpened, e.estimated)
	}
	if h.m.notice != "" {
		t.Fatalf("aviso propio: %q", h.m.notice)
	}
	f.release("q:laptop")
	h.settle()
	if !e.lastOpened.Equal(now) {
		t.Fatalf("la consulta pisó la última apertura: %v", e.lastOpened)
	}
}

// o abre otra ventana, desde la tecla y desde el menú.
func TestOOpensAnotherWindow(t *testing.T) {
	f := stoppedPair()
	f.windows["api"] = true
	h := newHarness(t, f, 120, 36)
	h.keys("o")
	if got := f.list(&f.openNew); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("aperturas con otra ventana = %v", got)
	}
	if e := h.m.entries["api"]; e.state != commands.WorkspaceRunning || e.action != nil {
		t.Fatalf("después de abrir otra: %+v", e)
	}
	if !slices.ContainsFunc(h.m.actions(), func(a menuItem) bool { return a.id == "act:open-new" && a.key == "o" }) {
		t.Fatalf("el menú no tiene act:open-new: %+v", h.m.actions())
	}
	h.keys("space")
	h.typeText("otra")
	h.keys("enter")
	if got := f.list(&f.openNew); !slices.Equal(got, []string{"api", "api"}) {
		t.Fatalf("desde el menú, aperturas con otra ventana = %v", got)
	}
	if !slices.ContainsFunc(helpKeys, func(k [2]string) bool { return k[0] == "o" }) {
		t.Fatal("la ayuda no nombra o")
	}
}

// Reintentar una apertura de o, con la passphrase o en la terminal tras
// fallar SSH, sigue abriendo otra ventana.
func TestRetriesKeepNewWindow(t *testing.T) {
	t.Run("passphrase", func(t *testing.T) {
		f := stoppedPair()
		f.openErrOnce["api"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
		h := newHarness(t, f, 80, 24)
		h.keys("o")
		e := h.m.entries["api"]
		if h.execs != 1 || e.action == nil || !e.action.ceded || !e.action.newWindow {
			t.Fatalf("api no quedó abriendo otra ventana con la terminal cedida: %+v", e.action)
		}
	})
	t.Run("SSH en la terminal", func(t *testing.T) {
		f := stoppedPair()
		f.openErrOnce["api"] = cmdErr("target.ssh_failed", "Permission denied (publickey)")
		h := newHarness(t, f, 80, 24)
		h.keys("o")
		e := h.m.entries["api"]
		if e.failure == nil || e.failure.code != "target.ssh_failed" {
			t.Fatalf("debía fallar por SSH: %+v", e.failure)
		}
		h.keys("t")
		if h.execs != 1 || e.action == nil || !e.action.ceded || !e.action.newWindow {
			t.Fatalf("t no repitió la apertura de otra ventana: %+v", e.action)
		}
	})
}

// rowOf es la fila de id en la lista, sin la vista previa.
func rowOf(h *harness, id string) string {
	h.t.Helper()
	i := h.lineOf(" " + id + " ")
	if i < 0 {
		h.t.Fatalf("no está la fila de %s:\n%s", id, h.screen())
	}
	line := strings.Split(h.screen(), "\n")[i]
	row, _, _ := strings.Cut(line, "││")
	return row
}

// ▣ marca los workspaces con ventana en este host, en la fila y en la
// vista previa; una consulta posterior lo quita si ya no la tienen
// (ADR-0041).
func TestWindowSignal(t *testing.T) {
	f := stoppedPair()
	f.hyprland = true
	f.state["api"] = commands.WorkspaceRunning
	f.windows["api"] = true
	h := newHarness(t, f, 120, 36)
	if !strings.Contains(rowOf(h, "api"), "▣") || strings.Contains(rowOf(h, "web"), "▣") {
		t.Fatalf("filas:\n%s\n%s", rowOf(h, "api"), rowOf(h, "web"))
	}
	h.choose("api")
	h.mustShow("● en marcha", "▣ con ventana")

	// En una terminal chica, la forma corta, sin cortarla.
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(h.screen(), "● en marcha  ▣ ventana │") {
		t.Fatalf("a 80×24:\n%s", h.screen())
	}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 36})

	// Se cerró afuera: al volver a consultar, ya no está.
	f.mu.Lock()
	f.windows["api"] = false
	f.mu.Unlock()
	h.keys("r")
	if strings.Contains(rowOf(h, "api"), "▣") || strings.Contains(h.screen(), "con ventana") {
		t.Fatalf("▣ debía quitarse:\n%s", h.screen())
	}
}

// Una apertura que terminó bien pone ▣, y una consulta que empezó antes
// no lo quita; sin Hyprland, la lista no dice nada y queda lo que se sabía.
func TestWindowSignalAfterOpen(t *testing.T) {
	f := stoppedPair()
	f.hyprland = true
	h := newHarness(t, f, 120, 36)
	f.gate("q:laptop")
	h.keys("r")
	h.choose("web")
	h.keys("enter")
	if !strings.Contains(rowOf(h, "web"), "▣") {
		t.Fatalf("después de abrir, la fila de web: %q", rowOf(h, "web"))
	}
	f.release("q:laptop")
	h.settle()
	if !strings.Contains(rowOf(h, "web"), "▣") {
		t.Fatalf("la consulta vieja quitó ▣: %q", rowOf(h, "web"))
	}

	f.mu.Lock()
	f.hyprland = false
	f.mu.Unlock()
	h.keys("r")
	if !strings.Contains(rowOf(h, "web"), "▣") {
		t.Fatalf("sin respuesta sobre las ventanas, ▣ debía quedar: %q", rowOf(h, "web"))
	}
}
