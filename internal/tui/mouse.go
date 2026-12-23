package tui

import (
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
		if k, ok := pressOf(h.id); ok {
			return m.key(k)
		}
		return nil
	}
	switch m.mode {
	case modeMenu, modeFilter, modeConfirmStop, modeQuit, modeHelp:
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
		return m.do("act:open")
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
	case "espacio", "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, true
	case "↑":
		return tea.KeyPressMsg{Code: tea.KeyUp}, true
	case "↓":
		return tea.KeyPressMsg{Code: tea.KeyDown}, true
	}
	if r := []rune(key); len(r) == 1 && !strings.ContainsAny(key, "↑↓") {
		return tea.KeyPressMsg{Code: r[0], Text: key}, true
	}
	return tea.KeyPressMsg{}, false
}
