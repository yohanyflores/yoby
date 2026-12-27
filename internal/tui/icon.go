package tui

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// iconState es un ícono: se pide una vez y llega cuando está.
type iconState struct {
	res  commands.IconResult
	done bool
}

// iconMsg es la imagen de un ícono; key es su clave en m.icons.
type iconMsg struct {
	key string
	res commands.IconResult
}

// iconKey es la clave de un ícono (<estilo>:<semilla>) en m.icons, la única
// forma de armarla: dos workspaces, o un workspace y su proyecto, con el mismo
// ícono comparten la imagen (ADR-0042).
func iconKey(raw string) string { return "raw:" + raw }

// requestIcon pide la imagen de raw si falta. No bloquea: hasta que llega,
// el cuadro de color.
func (m *model) requestIcon(raw string) tea.Cmd {
	if raw == "" || m.icons[iconKey(raw)] != nil {
		return nil
	}
	key := iconKey(raw)
	m.icons[key] = &iconState{}
	ctx, icon := m.ctx, m.cmds.Icon
	return func() tea.Msg {
		return iconMsg{key: key, res: icon(ctx, raw, iconPixels)}
	}
}

// projectIcon es el ícono del proyecto id, o "" si no se conoce.
func (m *model) projectIcon(id string) string {
	if p := m.projects[id]; p != nil {
		return p.icon
	}
	return ""
}

// wsIcon es el ícono del workspace de e: el que dio `workspace list` o la
// validación al crearlo; sin él, el de su proyecto.
func (m *model) wsIcon(e *entry) string {
	if e.icon != "" {
		return e.icon
	}
	return m.projectIcon(e.project)
}

// Tamaños en celdas: el grande de la vista previa, el intermedio de las
// filas de dos líneas y el chico de la lista.
const (
	bigW, bigH     = 8, 4
	midW, midH     = 4, 2
	smallW, smallH = 2, 1
)

// loadIcons pide los íconos que faltan de los workspaces a la vista y de sus
// proyectos. No demoran la lista: mientras no llegan, se ve el cuadro de
// color.
func (m *model) loadIcons() tea.Cmd {
	var cmds []tea.Cmd
	for _, e := range m.shown() {
		cmds = append(cmds, m.requestIcon(m.wsIcon(e)), m.requestIcon(m.projectIcon(e.project)))
	}
	return tea.Batch(cmds...)
}

// iconOf es la imagen del ícono raw, o nada si no llegó.
func (m *model) iconOf(raw string) (commands.IconResult, bool) {
	st := m.icons[iconKey(raw)]
	if raw == "" || st == nil || !st.done {
		return commands.IconResult{}, false
	}
	return st.res, true
}

// iconColor es el color de un ícono: el de su imagen, o el de reserva.
func (m *model) iconColor(raw string) color.Color {
	if res, ok := m.iconOf(raw); ok && res.Color != "" {
		return lipgloss.Color(res.Color)
	}
	return cSub
}

// rect es un rectángulo de la pantalla, en celdas: x0 ≤ x < x1, y0 ≤ y < y1.
// El vacío (x1 = 0) no tapa nada.
type rect struct{ x0, y0, x1, y1 int }

// images dice si se dibuja una imagen de w×h celdas en (x, y) del cuerpo: no
// si la tapa la ventana del manager, que quedaría debajo de ella.
func (m *model) images(x, y, w, h int) bool {
	v, ok := m.visible(x, y, w, h)
	return ok && v == rect{0, 0, w, h}
}

// visible es la parte de una imagen de w×h celdas en (x, y) del cuerpo que
// la ventana del manager no tapa, en celdas de la imagen. ok es falso si no
// queda nada a la vista o si lo que queda no es un rectángulo.
func (m *model) visible(x, y, w, h int) (rect, bool) {
	c := m.cover
	full := rect{0, 0, w, h}
	if c.x1 == 0 {
		return full, true
	}
	// La ventana, en celdas de la imagen (la barra de arriba corre una fila).
	c = rect{c.x0 - x, c.y0 - y - 1, c.x1 - x, c.y1 - y - 1}
	if c.x1 <= 0 || c.x0 >= w || c.y1 <= 0 || c.y0 >= h {
		return full, true
	}
	across, down := c.x0 <= 0 && c.x1 >= w, c.y0 <= 0 && c.y1 >= h
	switch {
	case across && c.y0 > 0 && c.y1 >= h:
		return rect{0, 0, w, c.y0}, true
	case across && c.y1 < h && c.y0 <= 0:
		return rect{0, c.y1, w, h}, true
	case down && c.x0 > 0 && c.x1 >= w:
		return rect{0, 0, c.x0, h}, true
	case down && c.x1 < w && c.x0 <= 0:
		return rect{c.x1, 0, w, h}, true
	}
	return rect{}, false
}

// sharpImages dice si la terminal dibuja imágenes de verdad, no con bloques.
func (m *model) sharpImages() bool {
	return m.imagesKnow && m.imageProto != tea.ImageProtocolHalfBlocks
}

// bigIcon son las filas del ícono grande raw, y la imagen que va encima si
// la hay. Sin imagen, un bloque de su color.
func (m *model) bigIcon(raw string, x, y int) ([]string, *tea.Image) {
	res, ok := m.iconOf(raw)
	if ok && res.Image != nil {
		if img, ok := m.cut(res.Image, "big-"+raw, x, y, bigW, bigH); ok {
			rows := make([]string, bigH)
			for i := range rows {
				rows[i] = strings.Repeat(" ", bigW)
			}
			return rows, img
		}
	}
	block := fg(m.iconColor(raw)).Render(strings.Repeat("█", bigW))
	rows := make([]string, bigH)
	for i := range rows {
		rows[i] = block
	}
	return rows, nil
}

// cut es la imagen de w×h celdas en (x, y), o la parte que la ventana del
// manager deja a la vista.
func (m *model) cut(src image.Image, key string, x, y, w, h int) (*tea.Image, bool) {
	v, ok := m.visible(x, y, w, h)
	if !ok {
		return nil, false
	}
	img := &tea.Image{Image: src, Key: key, X: x, Y: y, Width: w, Height: h}
	if v == (rect{0, 0, w, h}) {
		return img, true
	}
	sub, ok := src.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, false
	}
	b := src.Bounds()
	px := func(c, n, size int) int { return c * size / n }
	part := image.Rect(
		b.Min.X+px(v.x0, w, b.Dx()), b.Min.Y+px(v.y0, h, b.Dy()),
		b.Min.X+px(v.x1, w, b.Dx()), b.Min.Y+px(v.y1, h, b.Dy()))
	img.Image = sub.SubImage(part)
	img.Key = fmt.Sprintf("%s-%d-%d-%d-%d", key, v.x0, v.y0, v.x1, v.y1)
	img.X, img.Y, img.Width, img.Height = x+v.x0, y+v.y0, v.x1-v.x0, v.y1-v.y0
	return img, true
}

// midIcon es el ícono intermedio raw en las dos líneas de una fila, y la
// imagen que va encima si la terminal la dibuja de verdad, entera o
// recortada por la ventana del manager. Si no, un bloque de su color.
func (m *model) midIcon(raw string, x, y int) ([midH]seg, *tea.Image) {
	res, ok := m.iconOf(raw)
	if ok && res.Image != nil && m.sharpImages() {
		if img, ok := m.cut(res.Image, "mid-"+raw, x, y, midW, midH); ok {
			blank := seg{strings.Repeat(" ", midW), sText}
			return [midH]seg{blank, blank}, img
		}
	}
	block := seg{strings.Repeat("█", midW), fg(m.iconColor(raw))}
	return [midH]seg{block, block}, nil
}

// smallIcon es el ícono chico raw en una fila, y la imagen si la terminal la
// dibuja de verdad. Si no, un cuadro de su color.
func (m *model) smallIcon(raw string, x, y int) (seg, *tea.Image) {
	res, ok := m.iconOf(raw)
	if ok && res.Image != nil && m.images(x, y, smallW, smallH) && m.sharpImages() {
		return seg{strings.Repeat(" ", smallW), sText}, &tea.Image{Image: res.Image, Key: "small-" + raw, X: x, Y: y, Width: smallW, Height: smallH}
	}
	return seg{"■ ", fg(m.iconColor(raw))}, nil
}
