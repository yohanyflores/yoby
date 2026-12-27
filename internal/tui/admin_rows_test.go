package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// rowLines son las líneas de cada fila de la lista de administrar, según
// sus zonas del mouse; falla si no son todas iguales.
func (h *harness) rowLines() int {
	h.t.Helper()
	h.screen()
	per := 0
	for _, z := range h.m.hits {
		if z.kind != "arow" {
			continue
		}
		if n := z.y1 - z.y0 + 1; per == 0 {
			per = n
		} else if n != per {
			h.t.Fatalf("filas de %d y de %d líneas", per, n)
		}
	}
	if per == 0 {
		h.t.Fatal("la lista no tiene filas")
	}
	return per
}

// listLines son las líneas de la lista de administrar, sin bordes y con un
// solo espacio entre palabras.
func (h *harness) listLines() []string {
	h.t.Helper()
	nw, lw, _ := adminWidths(h.m.width)
	var out []string
	for _, l := range strings.Split(h.screen(), "\n") {
		r := []rune(l)
		if len(r) < nw+lw {
			continue
		}
		out = append(out, strings.Join(strings.Fields(string(r[nw+1:nw+lw-1])), " "))
	}
	return out
}

// rowAt son las dos líneas de la fila cuya primera línea empieza, después
// del ícono, con top.
func (h *harness) rowAt(top string) (string, string) {
	h.t.Helper()
	lines := h.listLines()
	for i, l := range lines[:len(lines)-1] {
		if strings.HasPrefix(strings.TrimLeft(l, "▌█ "), top) {
			return l, lines[i+1]
		}
	}
	h.t.Fatalf("la lista no tiene una fila %q:\n%s", top, strings.Join(lines, "\n"))
	return "", ""
}

// manyProjects agrega proyectos hasta tener n, con un workspace cada uno.
func manyProjects(f *fake, n int) {
	for i := len(f.projects); i < n; i++ {
		id := fmt.Sprintf("p%02d", i)
		f.project(id, "acme")
	}
}

// La forma de la lista: dos líneas si entra entera así o si la terminal es
// alta; buscar no la cambia; servidores, siempre en una.
func TestAdminRowsShape(t *testing.T) {
	t.Run("120x36 con 12 proyectos", func(t *testing.T) {
		f := dayFake()
		manyProjects(f, 12)
		h := newHarness(t, f, 120, 36)
		h.toAdmin(kindProjects)
		if per := h.rowLines(); per != 2 {
			t.Fatalf("líneas por fila = %d", per)
		}
		h.mustShow("12 de 12")
		h.mustNotShow("↑ ", "↓ ")
	})
	t.Run("80x24 con 12 proyectos", func(t *testing.T) {
		f := dayFake()
		manyProjects(f, 12)
		h := newHarness(t, f, 80, 24)
		h.toAdmin(kindProjects)
		if per := h.rowLines(); per != 1 {
			t.Fatalf("líneas por fila = %d", per)
		}
		// Buscar deja menos filas y no cambia la forma.
		h.keys("/")
		h.typeText("pa")
		h.mustShow("1 de 12")
		if per := h.rowLines(); per != 1 {
			t.Fatalf("buscando, líneas por fila = %d", per)
		}
	})
	t.Run("80x24 con 5 workspaces", func(t *testing.T) {
		h := newHarness(t, dayFake(), 80, 24)
		h.toAdmin(kindWorkspaces)
		if per := h.rowLines(); per != 2 {
			t.Fatalf("líneas por fila = %d", per)
		}
	})
	t.Run("120x36 con 4 servidores", func(t *testing.T) {
		f := dayFake()
		f.extraTargets = []string{"nas", "vps-2"}
		h := newHarness(t, f, 120, 36)
		h.toAdmin(kindTargets)
		h.mustShow("4 de 4")
		if per := h.rowLines(); per != 1 {
			t.Fatalf("líneas por fila = %d", per)
		}
	})
}

// Lo que dice cada fila de dos líneas, sin imágenes: el bloque de color del
// ícono intermedio a la izquierda.
func TestAdminRowsTwoLines(t *testing.T) {
	t.Run("workspace", func(t *testing.T) {
		f := dayFake()
		f.hyprland = true
		f.windows["api"] = true
		h := newHarness(t, f, 120, 36)
		h.toAdmin(kindWorkspaces)
		top, bottom := h.rowAt("● api")
		if top != "▌ ████ ● api ▣" || bottom != "▌ ████ pagos · laptop" {
			t.Fatalf("fila de api = %q / %q", top, bottom)
		}
	})
	t.Run("proyecto", func(t *testing.T) {
		// 140 columnas: la lista mide 34 y la segunda línea entra entera.
		h := newHarness(t, projsFake(), 140, 40)
		h.toAdmin(kindProjects)
		top, bottom := h.rowAt("pagos")
		if top != "████ pagos 2 ws" || bottom != "████ acme, globex · 2 repos" {
			t.Fatalf("fila de pagos = %q / %q", top, bottom)
		}
		// La cuenta, contra el borde derecho de la lista.
		found := false
		for _, l := range strings.Split(h.screen(), "\n") {
			if strings.Contains(l, " pagos ") && strings.Contains(l, "████") {
				found = true
				nw, lw, _ := adminWidths(140)
				if r := []rune(l); string(r[nw+lw-6:nw+lw-1]) != " 2 ws" {
					t.Fatalf("la cuenta no va a la derecha: %q", string(r[nw:nw+lw]))
				}
			}
		}
		if !found {
			t.Fatal("la pantalla no tiene la primera línea de pagos")
		}
	})
	t.Run("proyecto sin repositorios", func(t *testing.T) {
		f := dayFake()
		f.project("notas")
		f.projects[len(f.projects)-1].Repositories = nil
		h := newHarness(t, f, 80, 24)
		h.toAdmin(kindProjects)
		top, bottom := h.rowAt("notas")
		if top != "████ notas 0 ws" || bottom != "████ sin repos" {
			t.Fatalf("fila de notas = %q / %q", top, bottom)
		}
	})
	t.Run("nombres largos en 80 columnas", func(t *testing.T) {
		f := dayFake()
		f.project("portal-clientes")
		f.project("portal-clientes-internos")
		h := newHarness(t, f, 80, 24)
		h.toAdmin(kindProjects)
		// Sin lugar junto al nombre, la cuenta va al final de la segunda.
		top, bottom := h.rowAt("portal-clientes")
		if top != "████ portal-clientes" || bottom != "████ 1 repo 0 ws" {
			t.Fatalf("fila de portal-clientes = %q / %q", top, bottom)
		}
		// Lo que no entra, cortado con «…».
		top, _ = h.rowAt("portal-cliente…")
		if top != "████ portal-cliente…" {
			t.Fatalf("fila de portal-clientes-internos = %q", top)
		}
	})
	t.Run("labels con un filtro", func(t *testing.T) {
		h := newHarness(t, projsFake(), 140, 40)
		h.filterTo("acme")
		h.toAdmin(kindProjects)
		if _, bottom := h.rowAt("pagos"); bottom != "████ acme · 2 repos" {
			t.Fatalf("segunda línea de pagos = %q", bottom)
		}
		h.mustNotShow("globex")
	})
}

// Al bajar hasta el último con dos líneas, el elegido siempre está a la
// vista, marcado en sus dos líneas, y la lista entra en la pantalla.
func TestAdminRowsTwoLinesScroll(t *testing.T) {
	f := dayFake()
	manyProjects(f, 20)
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindProjects)
	if per := h.rowLines(); per != 2 {
		t.Fatalf("líneas por fila = %d", per)
	}
	rows := h.m.adminRows(kindProjects)
	for i, id := range rows {
		if i > 0 {
			h.keys("j")
		}
		if h.m.adminSel() != id {
			t.Fatalf("elegido = %q, quiero %q", h.m.adminSel(), id)
		}
		z := h.hitOf("arow", id)
		// La caja corta lo que no entra: la fila termina antes de su borde
		// de abajo, que está sobre la barra de teclas.
		if z.y1 > h.m.height-3 {
			t.Fatalf("%s: la fila llega a la línea %d, fuera de la lista", id, z.y1)
		}
		lines := strings.Split(h.screen(), "\n")
		nw, _, _ := adminWidths(120)
		for y := z.y0; y <= z.y1; y++ {
			if r := []rune(lines[y]); r[nw+1] != '▌' {
				t.Fatalf("%s: la línea %d de la fila no tiene la marca: %q", id, y, lines[y])
			}
		}
	}
	h.mustShow("↑ 5 más")
	h.mustNotShow("↓ ")
}

// Un clic en la segunda línea elige la fila, y el doble clic abre su ficha.
func TestAdminRowsClickSecondLine(t *testing.T) {
	h := newHarness(t, dayFake(), 80, 24)
	clock := now
	h.m.cmds.Now = func() time.Time { return clock }
	h.toAdmin(kindWorkspaces)
	z := h.hitOf("arow", "web")
	if z.y1 != z.y0+1 {
		t.Fatalf("la zona de web = %+v, quiero dos líneas", z)
	}
	h.click((z.x0+z.x1)/2, z.y1)
	if h.m.adminSel() != "web" || h.m.ficha != nil {
		t.Fatalf("clic: elegido %q, ficha %v", h.m.adminSel(), h.m.ficha != nil)
	}
	clock = clock.Add(100 * time.Millisecond)
	h.click((z.x0+z.x1)/2, z.y1)
	h.settle()
	if h.m.ficha == nil || h.m.ficha.ws != "web" {
		t.Fatal("el doble clic en la segunda línea no abrió la ficha de web")
	}
}

// Con imágenes de verdad, cada fila de dos líneas lleva la imagen del ícono
// intermedio sobre celdas vacías, delante de su nombre.
func TestAdminRowsMidIconImages(t *testing.T) {
	f := projsFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	h.toAdmin(kindProjects)
	var mids []tea.Image
	for _, img := range images(h) {
		if strings.HasPrefix(img.Key, "mid-") {
			mids = append(mids, img)
		}
	}
	rows := h.m.adminRows(kindProjects)
	if len(mids) != len(rows) {
		t.Fatalf("íconos intermedios = %d, filas = %d", len(mids), len(rows))
	}
	for _, img := range mids {
		if img.Width != midW || img.Height != midH {
			t.Fatalf("tamaño de %s = %d×%d", img.Key, img.Width, img.Height)
		}
		for dy := range midH {
			if got := cells(h, img.Y+dy, img.X, midW); got != "    " {
				t.Fatalf("debajo de %s, en la línea %d, hay %q", img.Key, dy, got)
			}
		}
		name := strings.Fields(cells(h, img.Y, img.X+midW, 16))
		if len(name) == 0 || "mid-shapes:"+name[0] != img.Key {
			t.Fatalf("al lado de %s está %v", img.Key, name)
		}
	}
}
