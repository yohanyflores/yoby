package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func send(m model, ks ...string) model {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		nm, _ := m.Update(msg)
		m = nm.(model)
		_ = m.View()
	}
	return m
}

func TestFlows(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {120, 34}, {200, 50}} {
		base := model{w: sz[0], h: sz[1], wss: sampleWorkspaces()}
		m := send(base, "j", "j", "j", "d", "x", "enter", "d", "a", "p", "i", "-", "p", "a", "g", "o", "s", "enter")
		if len(m.wss) != 5 {
			t.Fatal("debía borrar api-pagos")
		}
		m = send(base, "j", "d", "s", "/", "z", "z", "enter", "j", "d", "esc", "G", "enter", "s", "d")
		m = send(base, "n", "tab", "right", "right", "enter", "right", "tab", "tab", "x", "enter")
		for i := 0; i < 5; i++ {
			nm, _ := m.Update(stepMsg{})
			m = nm.(model)
			_ = m.View()
		}
		m = send(m, "enter")
		if m.scr != scrPanel {
			t.Fatal("debía abrir el panel")
		}
		m = send(base, "enter", "z", "z", "z", "z", "z", "f", "8", "0", "8", "0", "enter", "x", "3", "j", "c", "s",
			"4", "j", "u", "5", "enter", "enter", "enter", "enter", "enter", "j", "enter", "tab", "s", "o", "i", "esc")
		for i := 0; i < 200; i++ {
			nm, _ := m.Update(tickMsg{})
			m = nm.(model)
		}
		send(model{w: sz[0], h: sz[1]}, "j", "d", "enter", "s", "a", "/", "x", "esc", "n", "esc")
	}
}
