package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// spot es dónde va la vista previa del inbox.
type spot int

const (
	spotNone spot = iota
	spotSide
	spotBelow
)

const (
	// previewSideW es el ancho de la pestaña desde el que va al lado.
	previewSideW = 60
	// Debajo, las filas mínimas de la lista y de la vista previa.
	previewListH, previewMinH = 4, 6
)

// previewSpot es dónde entra la vista previa en una pestaña de w×room celdas.
func previewSpot(w, room int) spot {
	switch {
	case w >= previewSideW:
		return spotSide
	case room >= previewListH+previewMinH:
		return spotBelow
	}
	return spotNone
}

// paneSize es el tamaño del cuerpo de la pestaña a la vista.
func (m *model) paneSize() (w, room int) {
	if m.control {
		return m.width, max(1, m.height-ctlHead-1)
	}
	bw := m.width * 9 / 20
	if m.adminOn {
		_, _, bw = adminWidths(m.width)
	}
	return bw - 3, m.bodyRoom()
}

// tabPane dibuja el cuerpo de la pestaña a la vista en w×room celdas, con su
// esquina en (x, y) de la pantalla; sus filas responden a un clic. En el
// inbox, con la vista previa del archivo elegido.
func (m *model) tabPane(w, room, x, y int) ([]string, []tea.Image) {
	at := spotNone
	if m.inboxFile() != nil {
		at = previewSpot(w, room)
	}
	switch at {
	case spotSide:
		pw := w / 2
		lw := w - pw
		list := m.tabList(lw, room, x, y)
		prev, img := m.previewLines(pw-2, room, x+lw+2, y)
		out := make([]string, room)
		for i := range out {
			l, p := strings.Repeat(" ", lw), strings.Repeat(" ", pw-2)
			if i < len(list) {
				l = list[i]
			}
			if i < len(prev) {
				p = prev[i]
			}
			out[i] = l + sMuted.Render("│ ") + p
		}
		return out, img
	case spotBelow:
		ph := max(previewMinH, room/2)
		out := m.tabList(w, room-ph, x, y)
		for len(out) < room-ph {
			out = append(out, strings.Repeat(" ", w))
		}
		out = append(out, sMuted.Render(strings.Repeat("─", w)))
		prev, img := m.previewLines(w, ph-1, x, y+len(out))
		return append(out, prev...), img
	}
	return m.tabList(w, room, x, y), nil
}

// tabList son las filas de la pestaña. En el inbox, lo que dejó la última
// acción queda fijo arriba mientras la lista se recorre; si no entra, se
// corta, y repág lo muestra entero.
func (m *model) tabList(w, room, x, y int) []string {
	f := m.ficha
	head, body := m.tabNotices(w-2), m.tabBody(w-2)
	var out []string
	if f.tab == tabInbox && f.cur().loaded && f.follow && len(head) > max(1, room-2) {
		head = append(slices.Clone(head[:max(1, room-3)]), plain(sMuted, "…"))
	}
	if f.tab == tabInbox && f.cur().loaded && len(head) > 0 && len(head)+2 <= room {
		for _, bl := range head {
			out = append(out, paint(w, nil, append([]seg{{" ", sText}}, bl.segs...)...))
		}
		room, y = room-len(head), y+len(head)
	} else {
		body = append(head, body...)
	}
	from, to, more := m.fichaWindow(body, room)
	for i, bl := range body[from:to] {
		var bg color.Color
		mark := seg{" ", sText}
		if bl.row >= 0 {
			m.addHit(x-1, x+w, y+i, y+i, "frow", strconv.Itoa(bl.row))
			if bl.row == f.row && bl.head {
				mark, bg = seg{"▌", sBrand}, cSel
			}
		}
		out = append(out, paint(w, bg, append([]seg{mark}, bl.segs...)...))
	}
	if more != "" {
		out = append(out, fit(sMuted.Render(more), w))
	}
	return out
}

// previewLines es la vista previa del archivo elegido, en w×h celdas con su
// esquina en (x, y): qué es, y debajo su contenido.
func (m *model) previewLines(w, h, x, y int) ([]string, []tea.Image) {
	p := &m.pre
	file := m.inboxFile()
	var body []string
	add := func(st func(...string) string, text string) {
		for _, l := range wrap(text, w) {
			body = append(body, fit(st(l), w))
		}
	}
	finish := func(caption string) []string {
		out := append([]string{fit(sMuted.Render(col(caption, w)), w)}, body...)
		if len(out) > h {
			out = out[:h]
		}
		return out
	}
	sentence := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] + "." }
	size := humanSize(file.Size)
	// Hasta que llega la suya no se ve la de otro archivo.
	if !p.on || !p.file.SameFile(*file) || !p.done {
		add(sMuted.Render, "leyendo…")
		return finish(size), nil
	}
	if p.err != nil {
		if p.err.code == "inbox.changed" {
			add(sWarn.Render, "El archivo cambió desde que se listó: r vuelve a consultar.")
			return finish(size), nil
		}
		add(sDanger.Render, "No se pudo leer: "+m.private(p.err.message, p.err.code, p.err.catalog, cliOf(tabInbox, m.ficha.ws)))
		return finish(size), nil
	}
	res := p.res
	what := res.Type
	if res.Kind == commands.PreviewText {
		what = "texto"
	}
	if what == "" {
		what = "tipo desconocido"
	}
	caption := what + " · " + humanSize(res.Size)
	if res.Width > 0 {
		caption += fmt.Sprintf(" · %d×%d", res.Width, res.Height)
	}
	switch res.Kind {
	case commands.PreviewImage:
		ih := h - 1
		if ih < 1 {
			return finish(caption), nil
		}
		for range ih {
			body = append(body, strings.Repeat(" ", w))
		}
		// Entera, con su proporción y centrada en su lugar. Con una ventana
		// abierta, quien dibuja la pantalla la quita con las demás.
		return finish(caption), []tea.Image{{Image: res.Image, Key: fmt.Sprintf("inbox-%d", p.seq), X: x, Y: y + 1, Width: w, Height: ih, Fit: tea.FitContain}}
	case commands.PreviewText:
		if len(res.Lines) == 0 {
			add(sMuted.Render, "está vacío")
			return finish(caption), nil
		}
		if res.Reason != "" {
			add(sSub.Render, sentence(res.Reason))
		}
		room := max(1, h-1)
		more := res.More
		for _, l := range res.Lines {
			if len(body) > room {
				break
			}
			add(sText.Render, l)
		}
		if len(body) > room {
			body, more = body[:room], true
		}
		if more {
			tail := fit(sMuted.Render("… sigue"), w)
			if len(body) >= room {
				body = body[:room-1]
			}
			body = append(body, tail)
		}
		return finish(caption), nil
	}
	text := "Sin vista previa para este tipo de archivo."
	if res.Reason != "" {
		text = sentence(res.Reason)
	}
	add(sSub.Render, text)
	return finish(caption), nil
}

// uploadLines es la ventana que confirma los archivos por subir, en bw×h de
// pantalla: la pregunta y las rutas enteras, que avpág y repág recorren si no
// entran. ok es false si la terminal no deja ver las rutas: entonces no se
// puede confirmar.
func (m *model) uploadLines(d *dialog, bw, h int) (lines []string, ok bool) {
	w := bw - 4
	for _, l := range d.intro {
		for _, p := range wrap(l, w) {
			lines = append(lines, sSub.Render(p))
		}
	}
	var all []string
	for _, f := range d.clip {
		for i, l := range wrap(f.Display(), w-2) {
			mark := "• "
			if i > 0 {
				mark = "  "
			}
			all = append(all, sBrand.Render(mark)+sText.Render(l))
		}
	}
	// Los bordes de la ventana, la fila de arriba y la barra. Si queda muy
	// poco, las rutas ocupan también las filas en blanco y la de las teclas,
	// que ya están en la barra.
	const extras = 3
	left := h - 4 - len(lines)
	room, roomy := left-extras, true
	if room < min(3, len(all)) {
		room, roomy = left, false
	}
	if w < 12 || room < min(2, len(all)) {
		return wrap("La terminal es muy chica para ver qué se subiría: agrándala. esc no sube nada.", max(1, w)), false
	}
	if roomy {
		lines = append(lines, "")
	}
	if len(all) <= room {
		d.top = 0
		lines = append(lines, all...)
	} else {
		show := room - 1
		d.top = min(max(d.top, 0), len(all)-show)
		more := "  ↑ repág vuelve arriba"
		if rest := len(all) - d.top - show; rest > 0 {
			more = fmt.Sprintf("  ↓ %d más: avpág", rest)
		}
		lines = append(append(lines, all[d.top:d.top+show]...), sMuted.Render(more))
	}
	if roomy {
		lines = append(lines, "", sMuted.Render("⏎ sube exactamente esto; esc no sube nada."))
	}
	return lines, true
}
