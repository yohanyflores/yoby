package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// paste pega texto en la entrada que se está escribiendo, si hay una. Con el
// pegado entre corchetes de la terminal (kitty, ghostty y casi todas), lo
// pegado no llega como teclas sino de una vez; fuera de una entrada no hace
// nada, para que un texto pegado no se tome por atajos.
func (m *model) paste(msg tea.PasteMsg) tea.Cmd {
	text := pasteText(msg.Content)
	if text == "" || m.quitting || !m.listReady() || m.tooSmall() || len(m.forgotten) > 0 {
		// Como con las teclas: con un aviso en pantalla no se escribe
		// detrás de él.
		return nil
	}
	if m.picking() {
		if in := m.picker.input; in != nil {
			in.text += text
		}
		return nil
	}
	switch m.mode {
	case modeForm:
		f := m.form
		if f == nil || !f.loaded || f.busy {
			return nil
		}
		x := f.current()
		if x == nil || x.kind == fieldChoice || x.kind == fieldMulti && !x.open || x.fixed {
			return nil
		}
		if x.kind == fieldMulti && x.at < len(x.opts) {
			// Como al escribir: pasa a la fila de una nueva.
			x.at = len(x.opts)
		}
		x.value += text
		x.err = ""
		m.typed(f, x)
		return m.loadFormIcon()
	case modeDelete:
		if d := m.del; d != nil && d.review != nil && d.review.AtRisk {
			d.typed += text
			d.wrong = false
		}
	case modeFicha:
		if f := m.ficha; f != nil && f.dlg != nil && f.dlg.kind == dlgInput {
			f.dlg.text += text
		}
	case modeSearch:
		m.search += text
		if rows := m.rows(); len(rows) > 0 {
			m.selected, m.selectedAt, m.chosen = rows[0].id, 0, true
		}
	case modeMenu:
		m.menuText += text
		m.menuReset()
	}
	return nil
}

// pasteText es lo pegado en una sola línea: los saltos y las tabulaciones
// pasan a espacios, los demás caracteres de control se quitan, y sin los
// espacios de los bordes (un URL copiado suele traer el salto final).
func pasteText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteRune(' ')
		case r < ' ' || r == 0x7f:
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
