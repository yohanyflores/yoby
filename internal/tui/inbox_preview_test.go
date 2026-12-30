package tui

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
)

// toInbox abre la ficha del elegido en su inbox.
func (h *harness) toInbox() {
	h.t.Helper()
	h.keys("right")
	h.clickOn("tab", "inbox")
}

// previewAsked son los archivos cuya vista previa se pidió, en orden.
func previewAsked(f *fake) []string {
	var out []string
	for _, r := range f.list(&f.reads) {
		if name, ok := strings.CutPrefix(r, "preview:"); ok {
			out = append(out, name)
		}
	}
	return out
}

// previewImages son las imágenes de la vista previa del inbox en images.
func previewImages(images []tea.Image) []tea.Image {
	return slices.DeleteFunc(slices.Clone(images), func(i tea.Image) bool { return !strings.HasPrefix(i.Key, "inbox-") })
}

// previewShows comprueba el texto de la vista previa, en filas seguidas aunque
// tenga la lista al lado.
func (h *harness) previewShows(subs ...string) {
	h.t.Helper()
	h.screen()
	w, room := h.m.paneSize()
	if previewSpot(w, room) == spotSide {
		w = w/2 - 2
	} else {
		room = max(previewMinH, room/2) - 1
	}
	lines, _ := h.m.previewLines(w, room, 0, 0)
	text := strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, " "))), " ")
	for _, sub := range subs {
		if !strings.Contains(text, sub) {
			h.t.Fatalf("la vista previa no muestra %q: %q", sub, text)
		}
	}
}

// setInbox cambia los archivos del inbox de api.
func (f *fake) setInbox(files ...commands.InboxFile) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inbox["api"] = files
}

// Llega un archivo nuevo: sigue elegido el mismo, con su vista previa, que
// no se vuelve a pedir.
func TestInboxSelectionFollows(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	h.keys("down")
	h.mustShow("contenido de query.sql")
	asked := len(previewAsked(f))
	f.setInbox(append([]commands.InboxFile{{Name: "foto.png", Size: 9, ModTime: now}}, f.inbox["api"]...)...)
	h.keys("r")
	h.mustShow("foto.png", "contenido de query.sql")
	if r, _ := h.m.selectedRow(); r.file == nil || r.file.Name != "query.sql" || h.m.ficha.row != 2 {
		t.Fatalf("fila %d: %+v", h.m.ficha.row, r.file)
	}
	if got := previewAsked(f); len(got) != asked {
		t.Fatalf("volvió a pedir la vista previa: %v", got)
	}
	// Uno que se borró deja elegida la fila de su lugar.
	f.setInbox(f.inbox["api"][0], f.inbox["api"][1])
	h.keys("r")
	if r, _ := h.m.selectedRow(); r.file == nil || r.file.Name != "captura.png" {
		t.Fatalf("sin el elegido: %+v", r.file)
	}
}

// Recorrer la lista: la respuesta demorada de otro archivo no se muestra, y
// su pedido se corta.
func TestInboxPreviewLate(t *testing.T) {
	f := fichaFake()
	f.gate("preview:captura.png")
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	h.mustShow("leyendo…")
	h.keys("down")
	h.mustShow("contenido de query.sql", "texto · 300 B")
	f.release("preview:captura.png")
	h.settle()
	h.mustShow("contenido de query.sql")
	if _, images := h.m.render(); len(previewImages(images)) != 0 {
		t.Fatalf("apareció la imagen de otro archivo: %+v", images)
	}
	// Una respuesta vieja que igual llega se descarta.
	h.send(previewMsg{seq: h.m.pre.seq - 1, res: commands.InboxPreviewResult{Kind: commands.PreviewText, Lines: []string{"ajeno"}}})
	h.mustNotShow("ajeno")
}

// Varias teclas seguidas piden una sola vista previa, y volver a un archivo
// ya visto no la pide otra vez.
func TestInboxPreviewWaitAndCache(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	h.m.previewWait = 30 * time.Millisecond
	h.process(keyMsg("down"))
	h.process(keyMsg("down"))
	h.settle()
	if got := previewAsked(f); !slices.Equal(got, []string{"captura.png", "volcado.csv"}) {
		t.Fatalf("pedidos = %v", got)
	}
	h.keys("up", "up", "down", "down")
	h.mustShow("contenido de volcado.csv")
	if got := previewAsked(f); !slices.Equal(got, []string{"captura.png", "volcado.csv", "query.sql"}) {
		t.Fatalf("volver a uno ya visto: %v", got)
	}
	// Otra visita empieza de nuevo.
	h.keys("esc")
	h.toInbox()
	if got := previewAsked(f); len(got) != 4 {
		t.Fatalf("otra visita: %v", got)
	}
	// Se guardan hasta 20.
	var many []commands.InboxFile
	for i := range previewCache + 5 {
		many = append(many, commands.InboxFile{Name: fmt.Sprintf("a%02d.txt", i), Size: 1, ModTime: now})
	}
	f.setInbox(many...)
	h.keys("r")
	for range many {
		h.keys("down")
	}
	if n := len(h.m.pre.cache); n != previewCache {
		t.Fatalf("guardadas = %d", n)
	}
}

// Un archivo reemplazado después de listarse lo dice, y r lo resuelve; otro
// fallo queda en la vista previa, y la lista sigue sirviendo.
func TestInboxPreviewFails(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	f.mu.Lock()
	f.inbox["api"][1].Size = 999
	f.mu.Unlock()
	h.keys("down")
	h.previewShows("El archivo cambió desde que se listó: r vuelve a consultar.")
	h.keys("r")
	h.previewShows("999 B", "contenido de query.sql")

	f.mu.Lock()
	f.readErr["preview:volcado.csv"] = &commands.Error{Code: "target.ssh_failed", Message: "no se pudo conectar con laptop"}
	f.mu.Unlock()
	h.keys("down")
	h.previewShows("No se pudo leer: no se pudo conectar con laptop")
	h.mustShow("captura.png")
	// Un fallo no se guarda.
	f.mu.Lock()
	delete(f.readErr, "preview:volcado.csv")
	f.mu.Unlock()
	h.keys("r")
	h.previewShows("contenido de volcado.csv")
}

// Lo que se ve de cada clase.
func TestInboxPreviewKinds(t *testing.T) {
	f := fichaFake()
	f.setInbox(commands.InboxFile{Name: "mapa.png", Size: 25 << 20, ModTime: now}, commands.InboxFile{Name: "log.txt", Size: 5000, ModTime: now},
		commands.InboxFile{Name: "x.bin", Size: 3, ModTime: now}, commands.InboxFile{Name: "vacio.txt", ModTime: now},
		commands.InboxFile{Name: "dibujo.svg", Size: 6, ModTime: now})
	ib := f.inboxf()
	ib.previews["mapa.png"] = commands.InboxPreviewResult{Kind: commands.PreviewOther, Type: "imagen PNG", Size: 25 << 20, Reason: "no se dibuja: pesa más de 10 MiB"}
	ib.previews["log.txt"] = commands.InboxPreviewResult{Kind: commands.PreviewText, Size: 5000, Lines: []string{`\x1b[31mrojo`, strings.Repeat("x", 300)}, More: true}
	ib.previews["dibujo.svg"] = commands.InboxPreviewResult{Kind: commands.PreviewText, Lines: []string{"<svg/>"}, Reason: "no se dibuja: falta rsvg-convert en este host"}
	ib.previews["x.bin"] = commands.InboxPreviewResult{Kind: commands.PreviewOther, Size: 3}
	ib.previews["vacio.txt"] = commands.InboxPreviewResult{Kind: commands.PreviewText}
	for _, size := range [][2]int{{120, 40}, {200, 50}} {
		h := newHarness(t, f, size[0], size[1])
		h.toInbox()
		h.previewShows("imagen PNG · 25.0 MB", "No se dibuja: pesa más de 10 MiB.")
		h.keys("down")
		h.previewShows("texto · 4.9 KB", `\x1b[31mrojo`, "… sigue")
		h.keys("down")
		h.previewShows("tipo desconocido · 3 B", "Sin vista previa para este tipo de archivo.")
		h.keys("down")
		h.previewShows("texto · 0 B", "está vacío")
		h.keys("down")
		h.previewShows("No se dibuja: falta rsvg-convert en este host.", "<svg/>")
	}
}

// Al lado, debajo o en ninguna parte, según lo que entra; la imagen queda en
// su lugar, sin tapar la lista, y los clics en la lista siguen respondiendo.
func TestInboxPreviewLayout(t *testing.T) {
	for _, c := range []struct {
		w, h int
		at   spot
	}{{80, 24, spotBelow}, {120, 40, spotBelow}, {200, 50, spotSide}} {
		for _, proto := range []tea.ImageProtocol{tea.ImageProtocolHalfBlocks, tea.ImageProtocolKitty} {
			f := fichaFake()
			h := newHarness(t, f, c.w, c.h)
			h.send(tea.ImageSupportMsg{Protocol: proto})
			h.toInbox()
			if got := previewSpot(h.m.paneSize()); got != c.at {
				t.Fatalf("%dx%d: va en %v, no en %v", c.w, c.h, got, c.at)
			}
			h.screen()
			_, images := h.m.render()
			prev := previewImages(images)
			if len(prev) != 1 || prev[0].Fit != tea.FitContain || prev[0].Image.Bounds() != image.Rect(0, 0, 40, 20) {
				t.Fatalf("%dx%d: imágenes %+v", c.w, c.h, prev)
			}
			img := prev[0]
			box := image.Rect(img.X, img.Y, img.X+img.Width, img.Y+img.Height)
			if !box.In(image.Rect(0, 1, c.w-1, c.h-2)) {
				t.Fatalf("%dx%d: la imagen se sale: %v", c.w, c.h, box)
			}
			for i := range 3 {
				z := h.hitOf("frow", fmt.Sprint(i))
				if box.Overlaps(image.Rect(z.x0, z.y0, z.x1, z.y1+1)) {
					t.Fatalf("%dx%d: la imagen %v tapa la fila %d %+v", c.w, c.h, box, i, z)
				}
			}
			h.mustShow("imagen PNG · 2.0 KB")
			h.clickOn("frow", "1")
			h.mustShow("contenido de query.sql")
			// Una ventana la quita, y vuelve al cerrarla.
			h.keys("up", "space")
			if _, images := h.m.render(); len(previewImages(images)) != 0 {
				t.Fatalf("%dx%d: imagen debajo del menú", c.w, c.h)
			}
			h.keys("esc")
			if _, images := h.m.render(); len(previewImages(images)) != 1 {
				t.Fatalf("%dx%d: la imagen no volvió", c.w, c.h)
			}
		}
	}
	// Al agrandar la terminal pasa al lado; sin lugar, no hay ni se pide.
	if previewSpot(59, 9) != spotNone || previewSpot(59, 10) != spotBelow || previewSpot(60, 3) != spotSide {
		t.Fatal("los límites de la vista previa")
	}
}

// En el control, al lado desde 60 columnas y debajo con menos; en una
// terminal muy baja no hay ni se pide.
func TestControlInboxPreview(t *testing.T) {
	for _, c := range []struct {
		w, h int
		at   spot
	}{{80, 24, spotSide}, {120, 40, spotSide}, {200, 50, spotSide}, {50, 24, spotBelow}, {50, 14, spotNone}} {
		f := ctlFakeAPI()
		f.setInbox(commands.InboxFile{Name: "captura.png", Size: 2048, ModTime: now}, commands.InboxFile{Name: "query.sql", Size: 300, ModTime: now.Add(-time.Hour)})
		h := newCtlHarness(t, f, c.w, c.h)
		if len(previewAsked(f)) != 0 {
			t.Fatal("pidió la vista previa sin ver el inbox")
		}
		h.keys("5")
		h.screen()
		if got := previewSpot(h.c.in.paneSize()); got != c.at {
			t.Fatalf("%dx%d: va en %v, no en %v", c.w, c.h, got, c.at)
		}
		_, images := h.c.render()
		prev := previewImages(images)
		if c.at == spotNone {
			if len(prev) != 0 || len(previewAsked(f)) != 0 {
				t.Fatalf("%dx%d: %+v, pedidos %v", c.w, c.h, prev, previewAsked(f))
			}
			continue
		}
		if len(prev) != 1 {
			t.Fatalf("%dx%d: imágenes %+v", c.w, c.h, images)
		}
		box := image.Rect(prev[0].X, prev[0].Y, prev[0].X+prev[0].Width, prev[0].Y+prev[0].Height)
		if !box.In(image.Rect(0, ctlHead, c.w, c.h-1)) {
			t.Fatalf("%dx%d: la imagen se sale: %v", c.w, c.h, box)
		}
		h.clickOn("frow", "1")
		h.mustShow("contenido de query.sql")
		h.keys("up", "m")
		if _, images := h.c.render(); len(previewImages(images)) != 0 {
			t.Fatalf("%dx%d: imagen debajo del menú", c.w, c.h)
		}
	}
}
