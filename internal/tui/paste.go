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
			in.text, in.back = insertText(in.text, in.back, text)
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
		x.value, x.back = insertText(x.value, x.back, text)
		x.err = ""
		m.typed(f, x)
		return m.loadFormIcon()
	case modeDelete:
		if d := m.del; d != nil && d.review != nil && d.review.AtRisk {
			d.typed, d.typedBack = insertText(d.typed, d.typedBack, text)
			d.wrong = false
		}
	case modeFicha:
		if f := m.ficha; f != nil && f.dlg != nil && f.dlg.kind == dlgInput {
			f.dlg.text, f.dlg.back = insertText(f.dlg.text, f.dlg.back, text)
		}
	case modeSearch:
		m.search, m.searchBack = insertText(m.search, m.searchBack, text)
		if rows := m.rows(); len(rows) > 0 {
			m.selected, m.selectedAt, m.chosen = rows[0].id, 0, true
		}
	case modeMenu:
		m.menuText, m.menuBack = insertText(m.menuText, m.menuBack, text)
		m.menuReset()
	case modeAdmin:
		if a := &m.adm; a.searching {
			a.query, a.queryBack = insertText(a.query, a.queryBack, text)
			if rows := m.adminRows(a.kind); len(rows) > 0 {
				a.sel[a.kind] = rows[0]
			}
		}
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
