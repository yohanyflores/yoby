// Prueba desechable: el manager con lo que el usuario eligió de cada versión.
// Datos falsos, ninguna llamada real. Ver README.md.
//
//	go run .                              el manager
//	go run . dump <teclas> [ancho alto]   imprime la pantalla tras esas teclas
package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func newModel(w, h int, gfx bool) model {
	return model{w: w, h: h, gfx: gfx, s: sample()}.settled()
}

func (m model) render() string {
	if m.w == 0 {
		return ""
	}
	if m.admin {
		return m.viewAdmin()
	}
	return m.viewDay()
}

// key convierte «enter», «ctrl+s» o una letra en una tecla.
func key(s string) tea.KeyPressMsg {
	special := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight, "backspace": tea.KeyBackspace}
	if r, ok := special[s]; ok {
		return tea.KeyPressMsg{Code: r}
	}
	if s == "space" {
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	if c, ok := strings.CutPrefix(s, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// press aplica teclas separadas por espacios; «+texto» se escribe letra a letra y
// «@proyectos» va a esa entidad.
func press(m model, keys string) model {
	for _, k := range strings.Fields(keys) {
		if to, ok := strings.CutPrefix(k, "@"); ok && slices.Contains(plural, to) {
			m, _ = m.do("go" + strconv.Itoa(slices.Index(plural, to)))
			m = m.settled()
			continue
		}
		one := []string{k}
		if t, ok := strings.CutPrefix(k, "+"); ok && t != "" {
			one = strings.Split(t, "")
		}
		for _, s := range one {
			nm, _ := m.Update(key(s))
			m = nm.(model)
		}
	}
	return m
}

func main() {
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "dump" {
		w, h := 120, 30
		if len(args) >= 4 {
			w, _ = strconv.Atoi(args[2])
			h, _ = strconv.Atoi(args[3])
		}
		fmt.Print(press(newModel(w, h, true), args[1]).render())
		return
	}
	if _, err := tea.NewProgram(newModel(0, 0, graphics())).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
