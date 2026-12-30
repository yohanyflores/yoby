package tui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// doubleClick es lo más que puede tardar el segundo clic de un doble clic.
const doubleClick = 500 * time.Millisecond

// hit es una zona de la última pantalla que responde a un clic: una fila de
// la lista («row»), una del menú («menu»), una label del filtro («label»),
// una tecla de la barra de abajo («key») o la ventana abierta («box»).
type hit struct {
	x0, x1, y0, y1 int
	kind, id       string
}

func (m *model) addHit(x0, x1, y0, y1 int, kind, id string) {
	m.hits = append(m.hits, hit{x0: x0, x1: x1, y0: y0, y1: y1, kind: kind, id: id})
}

// hitAt es la zona de tipo kind bajo (x, y), si hay una.
func (m *model) hitAt(x, y int, kind string) (hit, bool) {
	for _, h := range m.hits {
		if h.kind == kind && x >= h.x0 && x < h.x1 && y >= h.y0 && y <= h.y1 {
			return h, true
		}
	}
	return hit{}, false
}

// mouse responde a la rueda y al botón izquierdo: lo mismo que las teclas.
func (m *model) mouse(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		// Lo que pasa entre dos clics los separa.
		m.lastClick.id = ""
		// En el selector, la rueda mueve la fila.
		if m.picking() {
			p := m.picker
			if msg.Button == tea.MouseWheelUp {
				p.at = max(0, p.at-3)
			} else {
				p.at = max(0, min(p.at+3, len(p.rows)-1))
			}
			return nil
		}
		// En lo de a varios, la rueda recorre la ventana.
		if m.mode == modeBatch {
			if msg.Button == tea.MouseWheelUp {
				m.batch.top = max(0, m.batch.top-3)
			} else {
				m.batch.top += 3
			}
			return nil
		}
		// En la ficha, la rueda la recorre.
		if m.mode == modeFicha {
			delta := 3
			if msg.Button == tea.MouseWheelUp {
				delta = -3
			}
			if d := m.ficha.dlg; d != nil {
				d.top = max(0, d.top+delta)
			} else {
				m.ficha.top, m.ficha.follow = max(0, m.ficha.top+delta), false
			}
			return nil
		}
		// En administrar, la rueda recorre la lista bajo el puntero.
		if m.mode == modeAdmin {
			nw, lw, _ := adminWidths(m.width)
			if msg.X >= nw && msg.X < nw+lw {
				m.adm.searching = false
				if msg.Button == tea.MouseWheelUp {
					m.adminMove(-1)
				} else {
					m.adminMove(1)
				}
				m.closeAdminWsFicha()
			} else if msg.X >= nw+lw && m.adm.kind == kindWorkspaces && m.ficha == nil {
				if msg.Button == tea.MouseWheelUp {
					m.scrollPreview(-3)
				} else {
					m.scrollPreview(3)
				}
			}
			return nil
		}
		// Sobre la vista previa, la recorre.
		if m.mode == modeList && msg.X >= m.width-m.width*9/20 {
			switch msg.Button {
			case tea.MouseWheelUp:
				m.scrollPreview(-3)
			case tea.MouseWheelDown:
				m.scrollPreview(3)
			}
			return nil
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			return m.key(tea.KeyPressMsg{Code: tea.KeyUp})
		case tea.MouseWheelDown:
			return m.key(tea.KeyPressMsg{Code: tea.KeyDown})
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return m.click(msg.X, msg.Y)
		}
	}
	return nil
}

func (m *model) click(x, y int) tea.Cmd {
	// Las zonas de la pantalla tal como está ahora.
	m.render()
	if h, ok := m.hitAt(x, y, "key"); ok {
		m.lastClick.id = ""
		// Borrar y lo de a varios se confirman con el teclado: de su
		// barra, solo esc y las flechas.
		if m.mode == modeDelete && h.id != "esc" {
			return nil
		}
		if m.mode == modeBatch && h.id != "esc" && h.id != "↑" && h.id != "↓" {
			return nil
		}
		// Subir los archivos del portapapeles, también (ADR-0048).
		if m.mode == modeFicha && m.ficha.dlg != nil && m.ficha.dlg.purpose == "upload" && h.id == "enter" {
			return nil
		}
		if k, ok := pressOf(h.id); ok {
			return m.key(k)
		}
		return nil
	}
	// Los modos de la barra de arriba, donde tab cambia de modo.
	// Con una ventana abierta, el clic sigue al trato de las ventanas.
	if h, ok := m.hitAt(x, y, "mode"); ok && (m.mode == modeList || m.mode == modeAdmin || m.mode == modeFicha) {
		m.lastClick.id = ""
		if h.id == "tab" || (h.id == "admin") != m.adminOn {
			return m.toggleAdmin()
		}
		return nil
	}
	if m.picking() {
		return m.clickPicker(x, y)
	}
	if m.mode == modeFicha {
		if cmd, done := m.clickFicha(x, y); done {
			return cmd
		}
	}
	if m.adminOn && (m.mode == modeAdmin || m.mode == modeFicha) {
		cmd, _ := m.adminClick(x, y)
		return cmd
	}
	switch m.mode {
	case modeMenu, modeFilter, modeConfirmStop, modeQuit, modeHelp, modeForm, modeDelete, modeBatch, modeAdminConfirm, modeInfo, modeImport:
		// Un clic en un campo del formulario lo elige.
		if h, ok := m.hitAt(x, y, "ffield"); ok && m.mode == modeForm {
			if f := m.form; f != nil && f.loaded && !f.busy {
				if i, err := strconv.Atoi(h.id); err == nil && (i == len(f.fields) || i < len(f.fields) && !f.fields[i].fixed) {
					f.at = i
				}
			}
			return nil
		}
		if h, ok := m.hitAt(x, y, "menu"); ok && m.mode == modeMenu {
			m.menuSel = h.id
			return m.keyMenu(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if h, ok := m.hitAt(x, y, "label"); ok && m.mode == modeFilter {
			for i, l := range m.catalogLabels() {
				if l == h.id {
					m.labelAt = i
				}
			}
			return m.keyFilter(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		}
		if _, inside := m.hitAt(x, y, "box"); !inside {
			return m.key(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
		return nil
	}
	h, ok := m.hitAt(x, y, "row")
	if !ok {
		m.lastClick.id = ""
		return nil
	}
	now := m.now()
	double := m.lastClick.id == h.id && now.Sub(m.lastClick.at) < doubleClick
	m.lastClick.id, m.lastClick.at = h.id, now
	// Como las flechas: deja de escribir, con la búsqueda puesta.
	if m.mode == modeSearch {
		m.mode = modeList
	}
	m.notice = ""
	m.selected, m.chosen = h.id, true
	m.fixSelection()
	if double {
		m.lastClick.id = ""
		return m.primary()
	}
	return nil
}

// pressOf es la tecla de la barra de abajo, como se escribe en ella.
func pressOf(key string) (tea.KeyPressMsg, bool) {
	switch key {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}, true
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}, true
	case "espacio", "space", "espacio x":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, true
	case "↑":
		return tea.KeyPressMsg{Code: tea.KeyUp}, true
	case "↓":
		return tea.KeyPressMsg{Code: tea.KeyDown}, true
	case "←":
		return tea.KeyPressMsg{Code: tea.KeyLeft}, true
	case "→":
		return tea.KeyPressMsg{Code: tea.KeyRight}, true
	case "avpág":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}, true
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}, true
	case "⌫":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}, true
	case "ctrl+f":
		return tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}, true
	}
	if r := []rune(key); len(r) == 1 && !strings.ContainsAny(key, "↑↓←→") {
		return tea.KeyPressMsg{Code: r[0], Text: key}, true
	}
	return tea.KeyPressMsg{}, false
}

// clickPicker responde a un clic con el selector abierto: un clic elige la
// fila, un doble clic hace lo de ⏎, y fuera de la ventana la cierra.
func (m *model) clickPicker(x, y int) tea.Cmd {
	p := m.picker
	if h, ok := m.hitAt(x, y, "prow"); ok && p.input == nil {
		i, _ := strconv.Atoi(h.id)
		p.at = i
		now := m.now()
		double := m.lastClick.id == "prow:"+h.id && now.Sub(m.lastClick.at) < doubleClick
		m.lastClick.id, m.lastClick.at = "prow:"+h.id, now
		if double {
			m.lastClick.id = ""
			return m.pickEnter(true)
		}
		return nil
	}
	m.lastClick.id = ""
	if _, inside := m.hitAt(x, y, "box"); !inside {
		m.picker = nil
	}
	return nil
}

// clickFicha responde a un clic en la ficha o en su ventana; done dice si lo
// atendió. Un clic en la lista sigue como siempre: elegir otro workspace
// cierra la ficha.
func (m *model) clickFicha(x, y int) (tea.Cmd, bool) {
	f := m.ficha
	double := func(id string) bool {
		now := m.now()
		d := m.lastClick.id == id && now.Sub(m.lastClick.at) < doubleClick
		m.lastClick.id, m.lastClick.at = id, now
		if d {
			m.lastClick.id = ""
		}
		return d
	}
	if d := f.dlg; d != nil {
		if h, ok := m.hitAt(x, y, "fopt"); ok && d.kind == dlgChoice {
			i, _ := strconv.Atoi(h.id)
			if i != d.at {
				d.at, d.top = i, 0
			}
			// Un doble clic elige: en el inbox, lleva a confirmar.
			if double("fopt:" + h.id) {
				return m.chooseOption(), true
			}
			return nil, true
		}
		if _, inside := m.hitAt(x, y, "box"); !inside {
			f.dlg = nil
		}
		return nil, true
	}
	if h, ok := m.hitAt(x, y, "tab"); ok {
		m.lastClick.id = ""
		for _, t := range fichaTabs {
			if t.String() == h.id && t != f.tab {
				return m.showTab(t), true
			}
		}
		return nil, true
	}
	if h, ok := m.hitAt(x, y, "frow"); ok {
		i, _ := strconv.Atoi(h.id)
		f.row, f.follow = i, true
		if double("frow:" + h.id) {
			return m.fichaEnter(), true
		}
		return nil, true
	}
	return nil, false
}
