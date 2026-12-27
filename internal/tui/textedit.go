package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Edición de una línea de texto, la misma en los formularios, el selector de
// carpetas y los diálogos de la ficha: un cursor que ← → mueven, inicio y
// fin (también ctrl+a y ctrl+e), lo escrito entra en el cursor, ⌫ borra lo
// de antes y supr lo de después.
//
// El cursor se guarda como back, cuántos caracteres quedan después de él:
// 0 es el final, así que un valor puesto por el programa deja el cursor al
// final sin tocar nada más.

// textSplit es lo de antes y lo de después del cursor, con back ajustado.
func textSplit(value string, back int) (before, after []rune, b int) {
	r := []rune(value)
	b = min(max(back, 0), len(r))
	return r[:len(r)-b], r[len(r)-b:], b
}

// printable dice si s es texto que se escribe, sin teclas de control.
func printable(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// insertText escribe text en el cursor: lo escrito con el teclado o pegado.
func insertText(value string, back int, text string) (string, int) {
	before, after, b := textSplit(value, back)
	return string(before) + text + string(after), b
}

// editText aplica la tecla k a value con el cursor en back. handled dice si
// la tecla es de edición; changed, si cambió el texto.
func editText(value string, back int, k tea.KeyPressMsg) (out string, newBack int, handled, changed bool) {
	before, after, b := textSplit(value, back)
	switch k.String() {
	case "left":
		return value, min(b+1, len(before)+len(after)), true, false
	case "right":
		return value, max(b-1, 0), true, false
	case "home", "ctrl+a":
		return value, len(before) + len(after), true, false
	case "end", "ctrl+e":
		return value, 0, true, false
	case "backspace":
		if len(before) == 0 {
			return value, b, true, false
		}
		return string(before[:len(before)-1]) + string(after), b, true, true
	case "delete", "ctrl+d":
		if len(after) == 0 {
			return value, b, true, false
		}
		return string(before) + string(after[1:]), b - 1, true, true
	}
	if printable(k.Text) {
		out, b = insertText(value, b, k.Text)
		return out, b, true, true
	}
	return value, b, false, false
}

// textSegs dibuja value con el cursor en back, en w celdas: el carácter bajo
// el cursor resaltado, o un bloque al final. Si no entra, se ve la parte
// del cursor.
func textSegs(value string, back, w int, st lipgloss.Style, cursor color.Color) []seg {
	before, after, _ := textSplit(value, back)
	under := " "
	rest := ""
	if len(after) > 0 {
		under, rest = string(after[0]), string(after[1:])
	}
	block := lipgloss.NewStyle().Background(cursor).Foreground(cDark)
	w = max(1, w)
	left := fitLeft(string(before), max(0, w-lipgloss.Width(under)))
	room := w - lipgloss.Width(left) - lipgloss.Width(under)
	right := ""
	if room > 0 && rest != "" {
		right = col(rest, room)
		right = strings.TrimRight(right, " ")
		if lipgloss.Width(rest) > room {
			right = fitRight(rest, room)
		}
	}
	return []seg{{left, st}, {under, block}, {right, st}}
}

// fitRight corta s por la derecha a w celdas, con «…» si no entra.
func fitRight(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)+"…") > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// textMark es value con el cursor como marca, sin estilos, para un título:
// «▏» dentro del texto, o «█» al final; si no entra en w, se ve la parte del
// cursor.
func textMark(value string, back, w int) string {
	before, after, _ := textSplit(value, back)
	if len(after) == 0 {
		return fitLeft(string(before), max(1, w-1)) + "█"
	}
	left := fitLeft(string(before), max(1, w/2))
	return left + "▏" + fitRight(string(after), max(1, w-lipgloss.Width(left)-1))
}
