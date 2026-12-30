package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// clickOn hace clic en el medio de la zona kind/id del control.
func (h *ctlHarness) clickOn(kind, id string) {
	h.t.Helper()
	h.screen()
	for _, z := range h.c.in.hits {
		if z.kind == kind && z.id == id {
			h.send(tea.MouseClickMsg{X: (z.x0 + z.x1) / 2, Y: z.y0, Button: tea.MouseLeft})
			return
		}
	}
	h.t.Fatalf("el control no tiene %s %q: %+v", kind, id, h.c.in.hits)
}

// Abrir un worktree con el mouse: clic en la sección, doble clic en la fila.
func TestControlMouseOpenWorktree(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.clickOn("csec", "2")
	if h.c.sec != secWorktrees {
		t.Fatalf("sección = %v", h.c.sec)
	}
	h.clickOn("crow", "0")
	if slices.ContainsFunc(h.calls(), func(c string) bool { return strings.HasPrefix(c, "open") }) {
		t.Fatalf("un clic abrió: %v", h.calls())
	}
	h.clickOn("crow", "0")
	if !slices.Contains(h.calls(), "open fix-login") {
		t.Fatalf("el doble clic no abrió: %v", h.calls())
	}
}

// Borrar con el mouse: la tecla d de la barra muestra la revisión, y nada se
// borra hasta confirmar con el teclado; un clic fuera la cierra.
func TestControlMouseDeleteNeedsKeyboard(t *testing.T) {
	f := ctlFakeAPI()
	f.ctlf().reviewJSON = `{"target":"laptop","repositories":[],"at_risk":false}`
	h := newCtlHarness(t, f, 100, 30)
	h.clickOn("csec", "2")
	h.clickOn("key", "d")
	h.mustShow("borrar el worktree fix-login")
	h.send(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if h.c.dlg != nil || slices.ContainsFunc(h.calls(), func(c string) bool { return strings.HasPrefix(c, "delete") }) {
		t.Fatalf("ventana %v, llamadas %v", h.c.dlg, h.calls())
	}
}

// La rueda mueve la fila elegida; en red, un doble clic reenvía como ⏎, y
// el menú del puerto se elige con un clic.
func TestControlMouseWheelAndPorts(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.clickOn("csec", "1")
	h.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if h.c.rows[secTasks] != 1 {
		t.Fatalf("fila = %d", h.c.rows[secTasks])
	}
	h.clickOn("csec", "0")
	h.clickOn("frow", "0")
	h.clickOn("frow", "0")
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api 8000") {
		t.Fatalf("llamadas %v", got)
	}
	h.clickOn("key", "m")
	if h.c.dlg == nil || h.c.dlg.purpose != "menu" {
		t.Fatalf("ventana = %+v", h.c.dlg)
	}
	h.clickOn("copt", "0")
	if h.c.dlg != nil {
		t.Fatalf("la opción no se eligió: %+v", h.c.dlg)
	}
}

// En el inbox del control, el menú, la barra y el doble clic hacen lo de las
// teclas; un clic no confirma los archivos del portapapeles.
func TestControlMouseInbox(t *testing.T) {
	f := ctlFakeAPI()
	f.setInbox(commands.InboxFile{Name: "captura.png", Size: 2048, ModTime: now})
	h := newCtlHarness(t, f, 140, 30)
	h.clickOn("csec", "4")
	h.clickOn("frow", "0")
	h.clickOn("frow", "0")
	h.clickOn("key", "Y")
	h.clickOn("key", "m")
	h.clickOn("copt", "1")
	if got := inboxCalls(f); !slices.Equal(got, []string{"abrir api /workspace/inbox/captura.png", "ruta local api captura.png", "ruta interna api captura.png"}) {
		t.Fatalf("acciones = %v", got)
	}
	f.inboxf().clip = commands.HostClipboardResult{Files: []commands.ClipboardFile{{Listed: "/home/u/a.pdf", Real: "/home/u/a.pdf"}}}
	h.clickOn("key", "p")
	h.mustShow("/home/u/a.pdf")
	h.clickOn("key", "⏎")
	if len(inboxCalls(f)) != 3 {
		t.Fatalf("un clic subió: %v", inboxCalls(f))
	}
	h.clickOn("key", "p")
	h.keys("enter")
	h.mustShow("Subido: /workspace/inbox/a.pdf")
}
