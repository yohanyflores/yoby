package tui

import (
	"image"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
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
	// El del workspace elegido, no el de su proyecto (ADR-0042).
	if len(big) != 1 || big[0].Key != "big-shapes:api" || big[0].Height != bigH {
		t.Fatalf("ícono grande = %+v", big)
	}
	// Dos por fila (workspace y proyecto) y el del proyecto en la vista previa.
	if len(small) != 2*len(h.rowIDs())+1 {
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
	// Cada chico, delante del nombre de un workspace o de su proyecto, con
	// la imagen de su ícono.
	rows := h.rowIDs()
	for _, s := range small {
		if got := cells(h, s.Y, s.X, smallW); got != "  " {
			t.Fatalf("debajo del ícono chico en %d,%d hay %q", s.X, s.Y, got)
		}
		after := strings.Fields(cells(h, s.Y, s.X+smallW, 14))
		if len(after) == 0 {
			t.Fatalf("al lado del ícono chico en %d,%d no hay nada", s.X, s.Y)
		}
		name := after[0]
		var want []string
		for _, id := range rows {
			e := h.m.entries[id]
			want = append(want, "small-shapes:"+e.id+"="+e.id, "small-"+h.m.projectIcon(e.project)+"="+e.project)
		}
		if !slices.Contains(want, s.Key+"="+name) {
			t.Fatalf("el ícono chico %s está al lado de %q", s.Key, name)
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
	rows, img := m.bigIcon("shapes:api", big.X, big.Y-1)
	if img == nil || img.Height != 2 || img.Width != bigW || img.X != big.X || img.Y != big.Y-1 {
		t.Fatalf("recorte = %+v", img)
	}
	if b := img.Image.Bounds(); b.Dy() != 8 || b.Dx() != 16 {
		t.Fatalf("píxeles del recorte = %v, quiero la mitad de arriba", b)
	}
	if img.Key == "big-shapes:api" {
		t.Fatal("el recorte usa la clave del ícono entero")
	}
	if strings.Contains(strings.Join(rows, ""), "█") {
		t.Fatal("con el recorte también dibuja el bloque")
	}
	// Tapado entero: el bloque, debajo de la ventana.
	m.cover = rect{big.X - 3, big.Y - 3, big.X + bigW + 3, big.Y + 10}
	if _, img := m.bigIcon("shapes:api", big.X, big.Y-1); img != nil {
		t.Fatalf("tapado entero, imagen = %+v", img)
	}
	// Una esquina tapada no deja un rectángulo: el bloque.
	m.cover = rect{big.X + 4, big.Y + 2, big.X + 20, big.Y + 10}
	if _, img := m.bigIcon("shapes:api", big.X, big.Y-1); img != nil {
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
		if len(big) != 1 || big[0].Key != "big-"+h.m.wsIcon(h.m.entries[h.m.ficha.ws]) {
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
	// El ícono que tendrá el workspace: la familia del proyecto y el nombre.
	if len(imgs) != 1 || imgs[0].Key != "form-shapes:"+h.m.form.get("nombre") || imgs[0].Width != bigW {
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
	if len(imgs) != 1 || imgs[0].Key != "form-shapes:proyecto" {
		t.Fatalf("imágenes del de proyecto = %+v", imgs)
	}
}

// prFake tiene dos workspaces del mismo proyecto, dogs:pr-32, sin ícono propio
// (ADR-0042).
func prFake() *fake {
	f := newFake()
	f.project("pr-32", "acme")
	f.projects[0].Icon = "dogs:pr-32"
	f.workspace("pr-32", "pr-32", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("pr-32-srv", "pr-32", "laptop", commands.WorkspaceStopped, hoursAgo(2))
	return f
}

// Cada fila lleva el ícono de su workspace delante de su nombre y el del
// proyecto junto al nombre del proyecto; la caché comparte la imagen de los
// íconos iguales (pr-32 y su proyecto) y la pide una vez.
func TestIconsTwoPerRow(t *testing.T) {
	f := prFake()
	f.icon = testIcon()
	h := newHarness(t, f, 80, 24)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	keys := map[string]bool{}
	for _, img := range images(h) {
		keys[img.Key] = true
	}
	for _, k := range []string{"small-dogs:pr-32", "small-dogs:pr-32-srv", "big-dogs:pr-32"} {
		if !keys[k] {
			t.Errorf("falta la imagen %s: %v", k, keys)
		}
	}
	asked := f.list(&f.iconsAsked)
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"dogs:pr-32", "dogs:pr-32-srv"}) {
		t.Errorf("íconos pedidos = %v", asked)
	}
	for _, img := range images(h) {
		if img.Width != smallW || img.Y < 2 {
			continue
		}
		// El del workspace, delante de su nombre; el del proyecto, delante de pr-32.
		after := strings.Fields(cells(h, img.Y, img.X+smallW, 12))
		if len(after) == 0 || !strings.HasPrefix(after[0], "pr-32") {
			t.Errorf("al lado de %s hay %q", img.Key, after)
		}
	}
	// La vista previa cambia de ícono con lo elegido.
	h.choose("pr-32-srv")
	for _, img := range images(h) {
		if img.Width == bigW && img.Key != "big-dogs:pr-32-srv" {
			t.Errorf("ícono grande de pr-32-srv = %s", img.Key)
		}
	}
}

// Sin imágenes, dos cuadros de color por fila: el del workspace y el de su
// proyecto.
func TestIconsTwoSquaresWithoutImages(t *testing.T) {
	f := prFake()
	f.icon = testIcon()
	h := newHarness(t, f, 80, 24)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks})
	line := h.lineOf("pr-32-srv")
	row := strings.Split(h.screen(), "\n")[line]
	if strings.Count(row, "■") < 2 {
		t.Fatalf("la fila no tiene dos cuadros: %q", row)
	}
}

// Un ícono que cambia fuera del manager (workspace edit) se ve en la
// siguiente consulta.
func TestIconsFollowRefresh(t *testing.T) {
	f := prFake()
	h := newHarness(t, f, 80, 24)
	f.mu.Lock()
	f.items[1].Icon = "rings:remoto"
	// El proyecto cambia de familia (project edit): su ícono y el de pr-32,
	// que no declara uno propio.
	f.projects[0].Icon = "cats:pr-32"
	f.items[0].Icon = "cats:pr-32"
	f.mu.Unlock()
	h.keys("r")
	h.settle()
	if got := h.m.wsIcon(h.m.entries["pr-32-srv"]); got != "rings:remoto" {
		t.Fatalf("ícono = %q", got)
	}
	if got := h.m.projectIcon("pr-32"); got != "cats:pr-32" {
		t.Fatalf("ícono del proyecto = %q", got)
	}
	if !slices.Contains(f.list(&f.iconsAsked), "cats:pr-32") {
		t.Errorf("no se pidió la imagen del proyecto: %v", f.list(&f.iconsAsked))
	}
	if !slices.Contains(f.list(&f.iconsAsked), "rings:remoto") {
		t.Errorf("no se pidió la imagen nueva: %v", f.list(&f.iconsAsked))
	}
}

// En la vista previa y en la ficha, el ícono chico del proyecto va separado
// de su nombre por un espacio, como en la fila.
func TestProjectIconSpacedFromName(t *testing.T) {
	f := prFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	check := func(where string) {
		t.Helper()
		found := false
		for _, img := range images(h) {
			// El de la vista previa o la ficha: el chico de más a la derecha.
			if img.Width != smallW || img.X < 50 {
				continue
			}
			found = true
			if got := cells(h, img.Y, img.X+smallW, 6); got != " pr-32" {
				t.Errorf("%s: al lado del ícono del proyecto hay %q", where, got)
			}
		}
		if !found {
			t.Fatalf("%s: no está el ícono del proyecto", where)
		}
	}
	check("vista previa")
	h.keys("right")
	if h.m.ficha == nil {
		t.Fatal("no se abrió la ficha")
	}
	check("ficha")
}

// El ícono intermedio: con imágenes de verdad, la imagen de 4×2 sobre celdas
// vacías; tapado en parte por una ventana, recortado; tapado entero, el
// bloque de su color en las dos líneas.
func TestMidIconAsImage(t *testing.T) {
	f := dayFake()
	f.icon = testIcon()
	h := newHarness(t, f, 120, 36)
	h.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty})
	m := h.m
	rows, img := m.midIcon("shapes:api", 30, 5)
	if img == nil || img.Width != midW || img.Height != midH || img.X != 30 || img.Y != 5 || img.Key != "mid-shapes:api" {
		t.Fatalf("imagen = %+v", img)
	}
	for _, r := range rows {
		if r.t != strings.Repeat(" ", midW) {
			t.Fatalf("debajo de la imagen hay %q", r.t)
		}
	}
	// Una ventana que tapa la línea de abajo, de lado a lado (la barra de
	// arriba corre una fila).
	m.cover = rect{28, 7, 40, 12}
	rows, img = m.midIcon("shapes:api", 30, 5)
	if img == nil || img.Width != midW || img.Height != 1 || img.Y != 5 {
		t.Fatalf("recorte = %+v", img)
	}
	if b := img.Image.Bounds(); b.Dy() != 8 || b.Dx() != 16 {
		t.Fatalf("píxeles del recorte = %v, quiero la mitad de arriba", b)
	}
	if img.Key == "mid-shapes:api" || strings.Contains(rows[0].t+rows[1].t, "█") {
		t.Fatalf("recorte con clave %q y filas %q %q", img.Key, rows[0].t, rows[1].t)
	}
	// Tapado entero: el bloque.
	m.cover = rect{28, 4, 40, 12}
	rows, img = m.midIcon("shapes:api", 30, 5)
	if img != nil || rows[0].t != "████" || rows[1].t != "████" {
		t.Fatalf("tapado entero: filas %q %q, imagen %+v", rows[0].t, rows[1].t, img)
	}
	m.cover = rect{}
}

// Sin imágenes nítidas (medios bloques) o sin rsvg-convert, el intermedio es
// un bloque de su color en las dos líneas.
func TestMidIconWithoutImages(t *testing.T) {
	for _, c := range []struct {
		name  string
		icon  image.Image
		proto tea.ImageProtocol
	}{
		{"medios bloques", testIcon(), tea.ImageProtocolHalfBlocks},
		{"sin rsvg-convert", nil, tea.ImageProtocolKitty},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := dayFake()
			if c.icon != nil {
				f.icon = c.icon
			}
			h := newHarness(t, f, 120, 36)
			h.send(tea.ImageSupportMsg{Protocol: c.proto})
			rows, img := h.m.midIcon("shapes:api", 30, 5)
			if img != nil {
				t.Fatalf("imagen = %+v", img)
			}
			for _, r := range rows {
				if r.t != "████" || !strings.Contains(r.st.Render(r.t), "38;2;137;180;250") {
					t.Fatalf("fila = %q, quiero un bloque del color del ícono", r.st.Render(r.t))
				}
			}
		})
	}
}
