package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

func pasted(s string) tea.PasteMsg { return tea.PasteMsg{Content: s} }

// Pegar con la terminal (llega de una vez, no como teclas) escribe en la
// entrada del formulario: un URL copiado, con su salto final, se agrega con ⏎.
func TestPasteInForm(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.menuDo("nuevo proy")
	h.send(pasted("cobros\n"))
	if got := h.m.form.get("nombre"); got != "cobros" {
		t.Fatalf("nombre = %q", got)
	}
	h.keys("tab", "tab", "tab")
	h.send(pasted("git@github.com:org/cobros.git\r\n"))
	h.keys("enter")
	if got := h.m.form.field("repositorios").items; !slices.Equal(got, []string{"git@github.com:org/cobros.git"}) {
		t.Fatalf("repositorios = %v", got)
	}
	// En una elección no escribe nada.
	h.keys("tab")
	before := h.m.form.get("icono")
	h.send(pasted("rings"))
	if got := h.m.form.get("icono"); got != before {
		t.Fatalf("ícono = %q", got)
	}
}

// Fuera de una entrada, lo pegado no se toma por atajos.
func TestPasteOutsideInput(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.send(pasted("q"))
	h.send(pasted("x\n"))
	if h.quit || h.m.mode != modeList || len(f.list(&f.stopped)) != 0 {
		t.Fatalf("salir %v, modo %v, apagados %v", h.quit, h.m.mode, f.list(&f.stopped))
	}
}

// En la búsqueda, el nombre a escribir para borrar, y la entrada del
// selector.
func TestPasteElsewhere(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.keys("/")
	h.send(pasted("web"))
	if h.m.search != "web" || h.m.selected != "web" {
		t.Fatalf("búsqueda %q, elegido %q", h.m.search, h.m.selected)
	}
	h.keys("esc")

	f.review["api"] = atRisk()
	h.choose("api")
	h.menuDo("borrar")
	h.send(pasted("api\n"))
	h.keys("enter")
	if got := f.list(&f.deletes); !slices.Contains(got, "delete:api discard") {
		t.Fatalf("borrados = %v", got)
	}

	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.menuDo("nuevo proy")
	h.keys("tab", "tab", "tab")
	h.send(keyMsgCtrl('f'))
	h.keys("e")
	for range 30 {
		h.keys("backspace")
	}
	h.send(pasted("~/src/pegado"))
	h.keys("enter")
	if got := h.m.form.field("repositorios").items; !slices.Equal(got, []string{filepath.Join(home, "src", "pegado")}) {
		t.Fatalf("repositorios = %v", got)
	}
}

// Con un filtro y un proyecto oculto que se llama yoby, un error que sugiere
// un comando de yoby se ve entero; uno que nombra el proyecto, no.
func TestPrivateYobyCommand(t *testing.T) {
	f := newFake()
	f.project("pr-32", "yoniko")
	f.project("yoby", "personal")
	f.workspace("mig", "pr-32", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("yoby", "yoby", "laptop", commands.WorkspaceRunning, hoursAgo(2))
	f.remembered = []string{"yoniko"}
	h := newHarness(t, f, 120, 36)
	msg := "no se pudo clonar git@github.com:org/sga.git: Permission denied; aparta lo que quedó y repite `yoby workspace create`"
	if got := h.m.private(msg, "workspace.create_failed", false, "yoby workspace create"); got != msg {
		t.Fatalf("se ocultó un error que solo nombra el comando: %q", got)
	}
	for _, leak := range []string{"el workspace yoby ya existe", "ejecuta `yoby open yoby`", "yoby", "yoby list-prod falló", "yoby agent-1"} {
		if got := h.m.private(leak, "x", false, "yoby workspace create"); got == leak {
			t.Errorf("no se ocultó %q", leak)
		}
	}
}

// 2.ª ronda: con la terminal demasiado chica, pegar no escribe detrás del
// aviso.
func TestPasteTooSmall(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.keys("/")
	h.send(tea.WindowSizeMsg{Width: 40, Height: 10})
	h.send(pasted("web"))
	if h.m.search != "" {
		t.Fatalf("se pegó detrás del aviso: %q", h.m.search)
	}
}
