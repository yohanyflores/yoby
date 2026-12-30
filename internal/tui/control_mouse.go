package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
)

// mouse responde a la rueda y al botón izquierdo en el control: lo mismo que
// las teclas, como en la ficha.
func (c *controlModel) mouse(msg tea.Msg) tea.Cmd {
	in := c.in
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		in.lastClick.id = ""
		key := tea.KeyPressMsg{Code: tea.KeyDown}
		if msg.Button == tea.MouseWheelUp {
			key = tea.KeyPressMsg{Code: tea.KeyUp}
		}
		switch {
		case c.dlg != nil:
			// Recorre la revisión del borrado o el menú del puerto.
			return c.keyDialog(key)
		case in.mode == modeForm && !in.picking():
			return c.key(key)
		case in.picking(), in.ficha.dlg != nil, c.fichaSection():
			return in.mouse(msg)
		}
		return c.key(key)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			return c.click(msg.X, msg.Y)
		}
	}
	return nil
}

func (c *controlModel) click(x, y int) tea.Cmd {
	in := c.in
	// Las zonas de la pantalla tal como está ahora.
	c.render()
	// Las ventanas, primero: un clic en una opción la elige, y fuera, la
	// cierra.
	if d := c.dlg; d != nil {
		in.lastClick.id = ""
		if h, ok := in.hitAt(x, y, "copt"); ok && d.purpose == "menu" {
			d.at, _ = strconv.Atoi(h.id)
			return c.keyDialog(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if _, inside := in.hitAt(x, y, "box"); !inside {
			c.dlg = nil
		}
		return nil
	}
	if in.picking() {
		return in.clickPicker(x, y)
	}
	if in.ficha.dlg != nil {
		cmd, _ := in.clickFicha(x, y)
		return cmd
	}
	if in.mode == modeForm {
		in.lastClick.id = ""
		if h, ok := in.hitAt(x, y, "key"); ok {
			if k, ok := ctlPress(h.id); ok {
				return c.key(k)
			}
			return nil
		}
		return in.clickForm(x, y)
	}
	if h, ok := in.hitAt(x, y, "key"); ok {
		in.lastClick.id = ""
		if k, ok := ctlPress(h.id); ok {
			return c.key(k)
		}
		return nil
	}
	if h, ok := in.hitAt(x, y, "csec"); ok {
		in.lastClick.id = ""
		i, _ := strconv.Atoi(h.id)
		return c.show(ctlSections[i])
	}
	if c.fichaSection() {
		// Una fila de puertos, inbox o ajustes, como en la ficha.
		cmd, _ := in.clickFicha(x, y)
		return cmd
	}
	h, ok := in.hitAt(x, y, "crow")
	if !ok {
		in.lastClick.id = ""
		return nil
	}
	i, _ := strconv.Atoi(h.id)
	c.rows[c.sec] = i
	id := "crow:" + c.sec.String() + ":" + h.id
	now := in.now()
	double := in.lastClick.id == id && now.Sub(in.lastClick.at) < doubleClick
	in.lastClick.id, in.lastClick.at = id, now
	if double {
		in.lastClick.id = ""
		return c.enter()
	}
	return nil
}

// ctlPress es la tecla de la barra de abajo del control, como se escribe en
// ella.
func ctlPress(key string) (tea.KeyPressMsg, bool) {
	switch key {
	case "⏎":
		return tea.KeyPressMsg{Code: tea.KeyEnter}, true
	case "←→":
		return tea.KeyPressMsg{Code: tea.KeyRight}, true
	case "↑↓":
		return tea.KeyPressMsg{Code: tea.KeyDown}, true
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, true
	}
	return pressOf(key)
}
