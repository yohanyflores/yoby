package tui

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// hitOf es la zona kind/id de la pantalla actual.
func (h *harness) hitOf(kind, id string) hit {
	h.t.Helper()
	h.screen()
	for _, z := range h.m.hits {
		if z.kind == kind && z.id == id {
			return z
		}
	}
	h.t.Fatalf("la pantalla no tiene %s %q: %+v", kind, id, h.m.hits)
	return hit{}
}

// clickOn hace clic en el medio de la zona kind/id.
func (h *harness) clickOn(kind, id string) {
	h.t.Helper()
	z := h.hitOf(kind, id)
	h.click((z.x0+z.x1)/2, z.y0)
}

func (h *harness) click(x, y int) {
	h.t.Helper()
	h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// Elegir y abrir con el mouse: un clic elige sin abrir, el doble clic abre.
func TestMouseSelectAndOpen(t *testing.T) {
	for _, size := range sizes {
		f := dayFake()
		h := newHarness(t, f, size[0], size[1])
		clock := now
		h.m.cmds.Now = func() time.Time { return clock }
		h.clickOn("row", "web")
		if h.m.selected != "web" || len(f.list(&f.opened)) != 0 {
			t.Fatalf("%v: un clic: elegido %q, aperturas %v", size, h.m.selected, f.list(&f.opened))
		}
		// Dos clics separados no son un doble clic.
		clock = clock.Add(time.Second)
		h.clickOn("row", "web")
		if len(f.list(&f.opened)) != 0 {
			t.Fatalf("%v: dos clics separados abrieron", size)
		}
		clock = clock.Add(100 * time.Millisecond)
		h.clickOn("row", "web")
		if got := f.list(&f.opened); !slices.Equal(got, []string{"web"}) {
			t.Fatalf("%v: doble clic: aperturas %v", size, got)
		}
	}
}

// La rueda mueve lo elegido, como las flechas.
func TestMouseWheel(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	if v := h.m.View(); v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("la pantalla no pide el mouse: %v", v.MouseMode)
	}
	first := h.m.selected
	h.send(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown})
	if h.m.selected == first || h.m.selected != h.rowIDs()[1] {
		t.Fatalf("rueda abajo: elegido %q", h.m.selected)
	}
	h.send(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelUp})
	if h.m.selected != first {
		t.Fatalf("rueda arriba: elegido %q", h.m.selected)
	}
}

// Apagar con el mouse: espacio en la barra, «apagar api» en el menú, y
// pregunta; un clic fuera de la ventana es esc.
func TestMouseStopAsks(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.clickOn("key", "espacio")
	if h.m.mode != modeMenu {
		t.Fatalf("clic en espacio: modo %v", h.m.mode)
	}
	h.clickOn("menu", "act:stop")
	if h.m.mode != modeConfirmStop || len(f.list(&f.stopped)) != 0 {
		t.Fatalf("clic en apagar: modo %v, apagados %v", h.m.mode, f.list(&f.stopped))
	}
	h.mustShow("¿Apagar api?")
	h.click(0, 2) // fuera de la ventana
	if h.m.mode != modeList || len(f.list(&f.stopped)) != 0 {
		t.Fatalf("clic fuera: modo %v, apagados %v", h.m.mode, f.list(&f.stopped))
	}
	if h.m.entries["api"].state != commands.WorkspaceRunning {
		t.Fatal("api dejó de estar en marcha")
	}
	// Y confirmar con la tecla de la barra.
	h.clickOn("key", "espacio")
	h.clickOn("menu", "act:stop")
	h.clickOn("key", "enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("apagados = %v", got)
	}
}

// El filtro con el mouse: un clic marca la label y ⏎ de la barra aplica.
func TestMouseFilter(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.clickOn("key", "f")
	if h.m.mode != modeFilter {
		t.Fatalf("clic en f: modo %v", h.m.mode)
	}
	h.clickOn("label", "globex")
	if !h.m.marked["globex"] {
		t.Fatal("el clic no marcó globex")
	}
	h.clickOn("key", "enter")
	if !slices.Equal(h.m.filter, []string{"globex"}) || !slices.Equal(h.rowIDs(), []string{"infra"}) {
		t.Fatalf("filtro %v, filas %v", h.m.filter, h.rowIDs())
	}
}

// Buscando, un clic en una fila deja de escribir con la lista reducida.
func TestMouseWhileSearching(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("/")
	h.typeText("o")
	h.clickOn("row", "docs")
	if h.m.mode != modeList || h.m.search != "o" || h.m.selected != "docs" {
		t.Fatalf("modo %v, búsqueda %q, elegido %q", h.m.mode, h.m.search, h.m.selected)
	}
	if len(f.list(&f.opened)) != 0 {
		t.Fatal("el clic abrió")
	}
}

// La ficha con el mouse: clic en una pestaña la muestra, clic en una fila la
// elige y doble clic hace lo de ⏎; borrar del inbox siempre pide confirmar.
func TestMouseFicha(t *testing.T) {
	for _, size := range sizes {
		f := fichaFake()
		h := newHarness(t, f, size[0], size[1])
		clock := now
		h.m.cmds.Now = func() time.Time { return clock }
		// → de la barra abre la ficha.
		h.clickOn("key", "→")
		if h.m.mode != modeFicha {
			t.Fatalf("%v: → de la barra: modo %v", size, h.m.mode)
		}
		h.clickOn("tab", "inbox")
		if h.m.ficha.tab != tabInbox {
			t.Fatalf("%v: clic en inbox: %v", size, h.m.ficha.tab)
		}
		h.clickOn("tab", "cuentas")
		// Doble clic en trabajo: la usa.
		h.clickOn("frow", "2")
		if r, _ := h.m.selectedRow(); r.account == nil || r.account.Name != "trabajo" || len(f.list(&f.used)) != 0 {
			t.Fatalf("%v: un clic: fila %+v, cambios %v", size, r, f.list(&f.used))
		}
		clock = clock.Add(100 * time.Millisecond)
		h.clickOn("frow", "2")
		if got := f.list(&f.used); !slices.Equal(got, []string{"api claude trabajo"}) {
			t.Fatalf("%v: doble clic: cambios %v", size, got)
		}
		// Inbox: el doble clic en un archivo lo abre, y en una opción de
		// limpiar no borra.
		h.clickOn("tab", "inbox")
		clock = clock.Add(time.Second)
		h.clickOn("frow", "0")
		clock = clock.Add(100 * time.Millisecond)
		h.clickOn("frow", "0")
		if got := f.list(&f.inboxf().calls); !slices.Equal(got, []string{"abrir api /workspace/inbox/captura.png"}) || h.m.ficha.dlg != nil {
			t.Fatalf("%v: doble clic en un archivo: %v, ventana %+v", size, got, h.m.ficha.dlg)
		}
		h.menuDo("limpiar")
		clock = clock.Add(time.Second)
		h.clickOn("fopt", "0")
		clock = clock.Add(100 * time.Millisecond)
		h.clickOn("fopt", "0")
		if h.m.ficha.dlg == nil || h.m.ficha.dlg.kind != dlgConfirm || len(f.list(&f.cleaned)) != 0 {
			t.Fatalf("%v: doble clic en una opción: %+v, borrados %v", size, h.m.ficha.dlg, f.list(&f.cleaned))
		}
		// Confirmar es la tecla de la barra.
		h.clickOn("key", "enter")
		if got := f.list(&f.cleaned); len(got) != 1 {
			t.Fatalf("%v: ⏎ de la barra: borrados %v", size, got)
		}
		// ← de la barra cambia de pestaña.
		h.clickOn("key", "←")
		if h.m.ficha.tab != tabNetwork {
			t.Fatalf("%v: ← de la barra: %v", size, h.m.ficha.tab)
		}
		h.clickOn("key", "→")
		if h.m.ficha.tab != tabInbox {
			t.Fatalf("%v: → de la barra: %v", size, h.m.ficha.tab)
		}
		// Clic en otra fila de la lista: cierra la ficha y la elige.
		h.clickOn("row", "web")
		if h.m.ficha != nil || h.m.mode != modeList || h.m.selected != "web" {
			t.Fatalf("%v: clic en web: ficha %+v, modo %v, elegido %q", size, h.m.ficha, h.m.mode, h.m.selected)
		}
	}
}

// Un clic en un campo del formulario lo elige; en uno fijo, no.
func TestMouseFormField(t *testing.T) {
	for _, size := range sizes {
		h := newHarness(t, dayFake(), size[0], size[1])
		h.keys("n")
		h.clickOn("ffield", "4")
		if got := h.fieldAt(); got != "nombre" {
			t.Fatalf("%v: clic en nombre eligió %s", size, got)
		}
		// identidad es fija: el clic no la elige.
		h.clickOn("ffield", "2")
		if got := h.fieldAt(); got != "nombre" {
			t.Fatalf("%v: clic en un campo fijo eligió %s", size, got)
		}
		// A 80×24 el formulario se recorre: bajar con tab deja «crear» a la
		// vista, y el clic lo elige desde la semilla.
		for i := 0; !slices.ContainsFunc(h.m.hits, func(z hit) bool { return z.kind == "ffield" && z.id == "7" }); i++ {
			if i > 10 {
				t.Fatalf("%v: «crear» nunca queda a la vista", size)
			}
			h.keys("tab")
			h.screen()
		}
		if h.fieldAt() == "crear" {
			h.keys("shift+tab")
			h.screen()
		}
		h.clickOn("ffield", "7")
		if got := h.fieldAt(); got != "crear" {
			t.Fatalf("%v: clic en crear eligió %s", size, got)
		}
		if h.m.mode != modeForm {
			t.Fatalf("%v: el clic cerró el formulario", size)
		}
	}
}

// «borrar» desde el menú con un clic abre la revisión; un clic en la ventana
// no borra, y uno afuera la cierra: se confirma solo con el teclado.
func TestMouseDeleteAsks(t *testing.T) {
	for _, size := range sizes {
		f := dayFake()
		h := newHarness(t, f, size[0], size[1])
		h.choose("api")
		h.keys("space")
		h.clickOn("menu", "act:delete")
		if h.m.mode != modeDelete {
			t.Fatalf("%v: el clic no abrió la revisión: modo %v", size, h.m.mode)
		}
		h.mustShow("No hay trabajo en riesgo.")
		h.click(h.m.cover.x0+2, h.m.cover.y0+2)
		if h.m.mode != modeDelete {
			t.Fatalf("%v: un clic en la ventana la cerró", size)
		}
		h.click(0, h.m.height-2)
		if h.m.mode != modeList {
			t.Fatalf("%v: un clic afuera no la cerró: modo %v", size, h.m.mode)
		}
		if got := f.list(&f.deletes); !slices.Equal(got, []string{"review:api"}) {
			t.Fatalf("%v: llamadas = %v", size, got)
		}
		// Las teclas de la barra no confirman; esc sí cierra.
		h.keys("space")
		h.clickOn("menu", "act:delete")
		h.clickOn("key", "→")
		h.clickOn("key", "enter")
		if h.m.del == nil || h.m.del.yes || h.m.entries["api"].action != nil {
			t.Fatalf("%v: la barra confirmó con el mouse", size)
		}
		h.clickOn("key", "esc")
		if h.m.mode != modeList {
			t.Fatalf("%v: esc de la barra no cerró", size)
		}
		h.keys("space")
		h.clickOn("menu", "act:delete")
		h.keys("right", "enter")
		if h.m.entries["api"] != nil {
			t.Fatalf("%v: el teclado no borró", size)
		}
	}
}

// 2.ª ronda: un clic en «espacio x» de la barra marca, en el filtro y en un
// formulario.
func TestMouseFooterMark(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.keys("f")
	h.clickOn("key", "espacio x")
	if !h.m.marked["acme"] {
		t.Fatalf("el clic no marcó en el filtro: %v", h.m.marked)
	}
	h.keys("esc")
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab")
	h.clickOn("key", "espacio x")
	if got := h.m.form.field("labels").items; !slices.Equal(got, []string{"acme"}) {
		t.Fatalf("el clic no marcó en el formulario: %v", got)
	}
}
