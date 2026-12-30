package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// El tema del prototipo elegido (docs/exploraciones/tui/prototipos/elegido).
// Cómo se usa cada color está en docs/ESTILO-TUI.md.
var (
	cBrand  = lipgloss.Color("#FF8F5A")
	cText   = lipgloss.Color("#CDD6F4")
	cSub    = lipgloss.Color("#A6ADC8")
	cMuted  = lipgloss.Color("#6C7086")
	cBorder = lipgloss.Color("#45475A")
	cSel    = lipgloss.Color("#313244")
	cBar    = lipgloss.Color("#1E1E2E")
	cDark   = lipgloss.Color("#11111B")
	cOK     = lipgloss.Color("#A6E3A1")
	cWarn   = lipgloss.Color("#F9E2AF")
	cDanger = lipgloss.Color("#F38BA8")
	cInfo   = lipgloss.Color("#89B4FA")
)

func fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	sText, sSub, sMuted, sBrand = fg(cText), fg(cSub), fg(cMuted), fg(cBrand)
	sOK, sWarn, sDanger, sInfo  = fg(cOK), fg(cWarn), fg(cDanger), fg(cInfo)
	sBold                       = fg(cText).Bold(true)
	sTitle                      = fg(cSub).Bold(true)
)

// La guía que une las filas de un grupo bajo su título, y las líneas de debajo
// de cada una.
const (
	groupItem, groupLast       = "├─ ", "└─ "
	groupBelow, groupBelowLast = "│  ", "   "
)

// pill es una etiqueta con fondo, como el nombre de yoby o el modo.
func pill(t string, bg color.Color) string {
	return lipgloss.NewStyle().Background(bg).Foreground(cDark).Bold(true).Render(" " + t + " ")
}

// keycap es una tecla en la barra inferior.
func keycap(k string) string {
	return lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true).Render(" " + k + " ")
}
