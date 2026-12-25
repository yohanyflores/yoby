package tui

import (
	"image"
	"image/color"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func testIcon() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := range 16 {
		for y := range 16 {
			img.Set(x, y, color.RGBA{R: 0x89, G: 0xB4, B: 0xFA, A: 0xFF})
		}
	}
	return img
}

// cells es el texto de la pantalla en la fila y, de la columna x, n celdas.
func cells(h *harness, y, x, n int) string {
	content, _ := h.m.render()
	line := strings.Split(content, "\n")[y]
	return ansi.Strip(ansi.Cut(line, x, x+n))
}

func images(h *harness) []tea.Image {
	_, imgs := h.m.render()
	return imgs
}

// Con imágenes de verdad: el grande en la vista previa y uno chico por
// fila, cada uno sobre celdas vacías, justo donde va.
func TestIconsAsImages(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	var big, small []tea.Image
	for _, img := range images(h) {
		if img.Width == bigW {
			big = append(big, img)
		} else {
			small = append(small, img)
		}
	}
	if len(big) != 1 || big[0].Key != "big-pagos" || big[0].Height != bigH {
		t.Fatalf("ícono grande = %+v", big)
	}
	if len(small) != len(h.rowIDs()) {
		t.Fatalf("íconos chicos = %d, filas = %d", len(small), len(h.rowIDs()))
	}
	// El grande, a la izquierda del nombre del workspace elegido.
	b := big[0]
	if got := cells(h, b.Y, b.X, bigW); got != strings.Repeat(" ", bigW) {
		t.Fatalf("debajo del ícono grande hay %q", got)
	}
	if got := cells(h, b.Y, b.X+bigW, 6); got != "  api " {
		t.Fatalf("al lado del ícono grande hay %q", got)
	}
	// Cada chico, entre el workspace y su proyecto.
	for _, s := range small {
		if got := cells(h, s.Y, s.X, smallW); got != "  " {
			t.Fatalf("debajo del ícono chico en %d,%d hay %q", s.X, s.Y, got)
		}
		after := strings.TrimSpace(cells(h, s.Y, s.X+smallW, 10))
		if !strings.HasPrefix(after, "pagos") && !strings.HasPrefix(after, "landing") && !strings.HasPrefix(after, "infra") {
			t.Fatalf("al lado del ícono chico en %d,%d hay %q", s.X, s.Y, after)
		}
	}
}

// Terminal sin imágenes: el grande en bloques de color (los dibuja Bubble
// Tea con medios bloques), el chico, un cuadro del color.
func TestIconsWithoutImages(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	h := newHarness(t, f, 80, 24)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks})
	imgs := images(h)
	if len(imgs) != 1 || imgs[0].Width != bigW {
		t.Fatalf("imágenes = %+v, quiero solo el ícono grande", imgs)
	}
	if !strings.Contains(h.screen(), "■ ") {
		t.Fatal("la lista no tiene los cuadros de color")
	}
}

// Sin rsvg-convert, cada proyecto es un cuadro de su color, y el manager
// abre igual.
func TestIconsWithoutRsvg(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	if imgs := images(h); len(imgs) != 0 {
		t.Fatalf("imágenes sin dibujo = %+v", imgs)
	}
	h.mustShow("████████", "■")
	content, _ := h.m.render()
	if !strings.Contains(content, "38;2;137;180;250") {
		t.Fatal("los cuadros no tienen el color del proyecto")
	}
}

// Los íconos no demoran la lista: mientras no llegan, se ve el cuadro.
func TestIconsDoNotDelayTheList(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	f.gate("icon")
	h := newHarness(t, f, 80, 24)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	if got := len(h.rowIDs()); got != 5 {
		t.Fatalf("filas = %d con los íconos pendientes", got)
	}
	if imgs := images(h); len(imgs) != 0 {
		t.Fatalf("imágenes antes de que lleguen = %d", len(imgs))
	}
	h.mustShow("████████", "■", "en marcha")
	f.release("icon")
	h.settle()
	if imgs := images(h); len(imgs) == 0 {
		t.Fatal("los íconos no llegaron")
	}
}

// underWindow son las imágenes que la ventana del manager tapa, aunque sea
// en parte: quedarían encima de ella.
func underWindow(h *harness) []tea.Image {
	var out []tea.Image
	for _, img := range images(h) {
		c := h.m.cover
		if c.x1 != 0 && img.X < c.x1 && img.X+img.Width > c.x0 && img.Y < c.y1 && img.Y+img.Height > c.y0 {
			out = append(out, img)
		}
	}
	return out
}

// Con una ventana del manager encima, ninguna imagen queda debajo de ella,
// y al cerrarla vuelven todas.
func TestIconsNotUnderWindows(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	all := len(images(h))
	for _, keys := range [][]string{{"space"}, {"f"}, {"space", "x", "enter"}, {"?"}} {
		h.keys(keys...)
		if images(h); h.m.cover.x1 == 0 {
			t.Fatalf("con %v no hay ventana", keys)
		}
		if under := underWindow(h); len(under) != 0 {
			t.Errorf("con %v abierto hay imágenes debajo: %+v", keys, under)
		}
		for h.m.mode != modeList {
			h.keys("esc")
		}
	}
	// Con una ventana, el fondo se apaga y sus íconos se quitan, como en el
	// prototipo: también los que la ventana no tapa.
	h.keys("space")
	if got := images(h); len(got) != 0 {
		t.Errorf("con el menú quedan %d imágenes detrás", len(got))
	}
	h.keys("esc")
	f.gate("open:notas")
	h.choose("notas")
	h.keys("enter", "q")
	if under := underWindow(h); len(under) != 0 {
		t.Errorf("con la pregunta de salir hay imágenes debajo: %+v", under)
	}
	h.keys("esc")
	if got := len(images(h)); got != all {
		t.Errorf("al cerrar la ventana hay %d imágenes, antes %d", got, all)
	}
	f.release("open:notas")
	h.settle()
}

// Una ventana que tapa parte del ícono grande deja ver el resto, recortado:
// no lo cambia por el bloque de color.
func TestIconsCutByWindow(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	var big tea.Image
	for _, img := range images(h) {
		if img.Width == bigW {
			big = img
		}
	}
	// Una ventana que tapa las dos filas de abajo del ícono, de lado a lado.
	h.m.mode = modeList
	m := h.m
	cover := rect{big.X - 3, big.Y + 2, big.X + bigW + 3, big.Y + 10}
	m.cover = cover
	m.hits = m.hits[:0]
	rows, img := m.bigIcon("pagos", big.X, big.Y-1)
	if img == nil || img.Height != 2 || img.Width != bigW || img.X != big.X || img.Y != big.Y-1 {
		t.Fatalf("recorte = %+v", img)
	}
	if b := img.Image.Bounds(); b.Dy() != 8 || b.Dx() != 16 {
		t.Fatalf("píxeles del recorte = %v, quiero la mitad de arriba", b)
	}
	if img.Key == "big-pagos" {
		t.Fatal("el recorte usa la clave del ícono entero")
	}
	if strings.Contains(strings.Join(rows, ""), "█") {
		t.Fatal("con el recorte también dibuja el bloque")
	}
	// Tapado entero: el bloque, debajo de la ventana.
	m.cover = rect{big.X - 3, big.Y - 3, big.X + bigW + 3, big.Y + 10}
	if _, img := m.bigIcon("pagos", big.X, big.Y-1); img != nil {
		t.Fatalf("tapado entero, imagen = %+v", img)
	}
	// Una esquina tapada no deja un rectángulo: el bloque.
	m.cover = rect{big.X + 4, big.Y + 2, big.X + 20, big.Y + 10}
	if _, img := m.bigIcon("pagos", big.X, big.Y-1); img != nil {
		t.Fatalf("esquina tapada, imagen = %+v", img)
	}
	m.cover = rect{}
}

// En la ficha, el ícono grande sigue siendo imagen en cada pestaña; con un
// diálogo encima, nada queda debajo de él.
func TestIconsInFicha(t *testing.T) {
	f := fichaFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	all := len(images(h))
	for _, k := range []string{"right", "right", "right"} {
		h.keys(k)
		if got := len(images(h)); got != all {
			t.Fatalf("en la pestaña %v hay %d imágenes, en la lista %d", h.m.ficha.tab, got, all)
		}
		var big []tea.Image
		for _, img := range images(h) {
			if img.Width == bigW && img.Height == bigH {
				big = append(big, img)
			}
		}
		if len(big) != 1 || big[0].Key != "big-pagos" {
			t.Fatalf("en la pestaña %v, ícono grande = %+v", h.m.ficha.tab, big)
		}
		if got := cells(h, big[0].Y, big[0].X+bigW, 6); got != "  api " {
			t.Fatalf("al lado del ícono grande hay %q", got)
		}
	}
	h.keys("left", "enter")
	if h.m.ficha.dlg == nil {
		t.Fatal("⏎ en el inbox no abrió el diálogo")
	}
	if under := underWindow(h); len(under) != 0 {
		t.Errorf("con el diálogo hay imágenes debajo: %+v", under)
	}
	h.keys("esc")
	if got := len(images(h)); got != all {
		t.Errorf("al cerrar el diálogo hay %d imágenes, antes %d", got, all)
	}
}

var apc = regexp.MustCompile("\x1b_G([^;\x1b]*)(?:;[^\x1b]*)?\x1b\\\\")

// kittyIDs son las imágenes que se mandaron y las que se borraron.
func kittyIDs(raw string) (sent, deleted map[string]int) {
	sent, deleted = map[string]int{}, map[string]int{}
	for _, m := range apc.FindAllStringSubmatchIndex(raw, -1) {
		params := map[string]string{}
		for _, kv := range strings.Split(raw[m[2]:m[3]], ",") {
			if k, v, ok := strings.Cut(kv, "="); ok {
				params[k] = v
			}
		}
		id := params["i"]
		if id == "" || id == "7577" {
			continue
		}
		switch params["a"] {
		case "T", "t":
			sent[id] = m[0]
		case "d":
			deleted[id] = m[0]
		}
	}
	return sent, deleted
}

// Al salir no quedan imágenes: en una terminal que responde como kitty,
// cada imagen que se mandó se borra después.
func TestIconsLeaveNothingOnExit(t *testing.T) {
	c := startChild(t, "icons")
	// Responder como kitty: la consulta de imágenes y los atributos.
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(c.p.raw(), "i=7577") {
				_, _ = c.p.master.Write([]byte("\x1b_Gi=7577;OK\x1b\\\x1b[6;20;10t\x1b[?62;22c"))
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	c.p.waitFor(0, "vista previa")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if sent, _ := kittyIDs(c.p.raw()); len(sent) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no se mandó ninguna imagen:\n%q", c.p.raw())
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.p.write("q")
	c.wait()
	c.restored()
	sent, deleted := kittyIDs(c.p.raw())
	for id, at := range sent {
		if d, ok := deleted[id]; !ok || d < at {
			t.Errorf("la imagen %s quedó en la terminal", id)
		}
	}
	c.restored()
}

// Dentro de zellij no se usan las imágenes de kitty aunque la consulta
// responda que sí: zellij contesta por la terminal pero no las dibuja. El
// ícono grande va en bloques de color, y el chico, como un cuadro.
func TestIconsInsideZellij(t *testing.T) {
	c := startChild(t, "icons-zellij")
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(c.p.raw(), "i=7577") {
				_, _ = c.p.master.Write([]byte("\x1b_Gi=7577;OK\x1b\\\x1b[6;20;10t\x1b[?62;22c"))
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	c.p.waitFor(0, "vista previa")
	// Los bloques del ícono grande dicen que ya se decidió cómo dibujar.
	deadline := time.Now().Add(10 * time.Second)
	for !strings.ContainsAny(c.p.raw(), "▀▄") {
		if time.Now().After(deadline) {
			t.Fatalf("el ícono no se dibujó en bloques:\n%q", c.p.raw())
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.p.write("q")
	c.wait()
	c.restored()
	if sent, _ := kittyIDs(c.p.raw()); len(sent) > 0 {
		t.Fatalf("dentro de zellij se mandaron imágenes de kitty: %v", sent)
	}
}

// La cabecera del formulario lleva el ícono como imagen, encima de la
// ventana; el fondo se queda sin las suyas.
func TestIconsInFormHeader(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	h.keys("n")
	imgs := images(h)
	if len(imgs) != 1 || imgs[0].Key != "form-pagos" || imgs[0].Width != bigW {
		t.Fatalf("imágenes = %+v", imgs)
	}
	c := h.m.cover
	if img := imgs[0]; img.X < c.x0 || img.X+img.Width > c.x1 || img.Y < c.y0 || img.Y+img.Height > c.y1 {
		t.Fatalf("el ícono %+v no está dentro de la ventana %+v", img, c)
	}
	h.keys("esc")
	h.menuDo("nuevo proy")
	h.settle()
	imgs = images(h)
	if len(imgs) != 1 || imgs[0].Key != "form-raw:shapes:proyecto" {
		t.Fatalf("imágenes del de proyecto = %+v", imgs)
	}
}
