// Pruebas desechables: dos mezclas del manager de yoby, con dos modalidades, el
// día a día y administrar todas las entidades. Datos falsos, ninguna llamada
// real. Ver docs/exploraciones/tui/README.md.
//
//	go run . a                              mesa: listas, tablas y menú de espacio
//	go run . b                              lanzador: escribir y enter; tres columnas
//	go run . dump <a|b> <teclas> [an al]    imprime la pantalla tras pulsar <teclas>
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func newModel(b bool, w, h int, gfx bool) model {
	return model{b: b, w: w, h: h, gfx: gfx, s: sample()}.settled()
}

func (m model) render() string {
	if m.w == 0 {
		return ""
	}
	if m.b {
		return m.viewB()
	}
	return m.viewA()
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

// press aplica teclas separadas por espacios; «+texto» se escribe letra a letra.
func press(m model, keys string) model {
	for _, k := range strings.Fields(keys) {
		one := []string{k}
		if t, ok := strings.CutPrefix(k, "+"); ok {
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
	if len(args) >= 3 && args[0] == "dump" {
		w, h := 120, 30
		if len(args) >= 5 {
			w, _ = strconv.Atoi(args[3])
			h, _ = strconv.Atoi(args[4])
		}
		m := press(newModel(args[1] == "b", w, h, true), args[2])
		fmt.Print(m.render())
		return
	}
	if len(args) != 1 || args[0] != "a" && args[0] != "b" {
		fmt.Fprintln(os.Stderr, "uso: go run . a    (mesa)\n     go run . b    (lanzador)")
		os.Exit(2)
	}
	if _, err := tea.NewProgram(newModel(args[0] == "b", 0, 0, graphics())).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
