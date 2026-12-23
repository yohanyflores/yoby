package main

import (
	"embed"
	"encoding/base64"
	"fmt"
	"image/color"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// Paleta propia de yoby: naranja marca + superficie oscura limpia + señales semánticas.
var (
	cBrand   = lipgloss.Color("#FF8F5A")
	cText    = lipgloss.Color("#CDD6F4")
	cSub     = lipgloss.Color("#A6ADC8")
	cMuted   = lipgloss.Color("#6C7086")
	cBorder  = lipgloss.Color("#45475A")
	cSel     = lipgloss.Color("#313244")
	cBar     = lipgloss.Color("#1E1E2E")
	cSurface = lipgloss.Color("#181825")
	cDark    = lipgloss.Color("#11111B")
	cOK      = lipgloss.Color("#A6E3A1")
	cWarn    = lipgloss.Color("#F9E2AF")
	cDanger  = lipgloss.Color("#F38BA8")
	cInfo    = lipgloss.Color("#89B4FA")
	cMauve   = lipgloss.Color("#CBA6F7")
	cTeal    = lipgloss.Color("#94E2D5")
	cSky     = lipgloss.Color("#89DCEB")
)

func fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	sText   = fg(cText)
	sSub    = fg(cSub)
	sMuted  = fg(cMuted)
	sBrand  = fg(cBrand)
	sOK     = fg(cOK)
	sWarn   = fg(cWarn)
	sDanger = fg(cDanger)
	sInfo   = fg(cInfo)
	sBold   = fg(cText).Bold(true)
)

//go:embed iconos/*.png
var iconsFS embed.FS

const iconW, iconH = 8, 4

var (
	iconFiles  = []string{"yoby", "pagos", "landing", "infra", "notas", "facturas"}
	iconColors = []color.Color{cBrand, cInfo, cMauve, cTeal, cWarn, cSky}
)

func projectColor(iconIdx int) color.Color {
	if iconIdx < 1 || iconIdx > len(iconColors) {
		return cSub
	}
	return iconColors[iconIdx-1]
}

func projectIconName(iconIdx int) string {
	if iconIdx < 1 || iconIdx > len(iconFiles) {
		return "shapes:default"
	}
	return "rings:" + iconFiles[iconIdx-1]
}

func supportsKittyGraphics() bool {
	term := os.Getenv("TERM")
	return os.Getenv("ZELLIJ") == "" && (strings.Contains(term, "kitty") || strings.Contains(term, "ghostty"))
}

func sendIcons() string {
	var b strings.Builder
	for i, name := range iconFiles {
		png, err := iconsFS.ReadFile("iconos/" + name + ".png")
		if err != nil {
			continue
		}
		data := base64.StdEncoding.EncodeToString(png)
		head := fmt.Sprintf("a=T,U=1,f=100,q=2,i=%d,c=%d,r=%d,", i+1, iconW, iconH)
		for len(data) > 0 {
			n := min(4096, len(data))
			more := 0
			if n < len(data) {
				more = 1
			}
			fmt.Fprintf(&b, "\x1b_G%sm=%d;%s\x1b\\", head, more, data[:n])
			data, head = data[n:], "q=2,"
		}
	}
	return b.String()
}

func dropIcons() string {
	var b strings.Builder
	for i := range iconFiles {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", i+1)
	}
	return b.String()
}

func iconRow(iconIdx, y int, gfx bool) string {
	if !gfx || iconIdx < 1 || iconIdx > len(iconFiles) {
		return fg(projectColor(iconIdx)).Render(strings.Repeat("█", iconW))
	}
	var b strings.Builder
	for x := range iconW {
		b.WriteRune(kitty.Placeholder)
		b.WriteRune(kitty.Diacritic(y))
		b.WriteRune(kitty.Diacritic(x))
	}
	return fg(color.RGBA{B: uint8(iconIdx), A: 255}).Render(b.String())
}

// ---------------------------------------------------------------------------
// Primitivas de composición

type seg struct {
	t   string
	st  lipgloss.Style
	own bool
}

func S(t string, st lipgloss.Style) seg { return seg{t: t, st: st} }
func P(t string) seg                    { return seg{t: t, own: true} }

func pill(t string, bg color.Color) string {
	return lipgloss.NewStyle().Background(bg).Foreground(cDark).Bold(true).Render(" " + t + " ")
}

func chip(t string, fgCol color.Color) string {
	return lipgloss.NewStyle().Background(cSel).Foreground(fgCol).Bold(true).Render(" " + t + " ")
}

func keyCap(k string, c color.Color) string {
	return lipgloss.NewStyle().Background(cSel).Foreground(c).Bold(true).Render(" " + k + " ")
}

func segWidth(segs []seg) int {
	n := 0
	for _, s := range segs {
		n += lipgloss.Width(s.t)
	}
	return n
}

func paintBar(w int, bg color.Color, segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		if s.own {
			b.WriteString(s.t)
			continue
		}
		st := s.st
		if bg != nil {
			st = st.Background(bg)
		}
		b.WriteString(st.Render(s.t))
	}
	out := b.String()
	if lipgloss.Width(out) > w {
		return ansi.Truncate(out, max(0, w), "…")
	}
	pad := strings.Repeat(" ", max(0, w-lipgloss.Width(out)))
	if bg != nil {
		pad = lipgloss.NewStyle().Background(bg).Render(pad)
	}
	return out + pad
}

func bar(w int, left, right []seg) string {
	rw := min(segWidth(right), w)
	return paintBar(w-rw, cBar, left...) + paintBar(rw, cBar, right...)
}

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	t := ansi.Truncate(s, w, "…")
	return t + strings.Repeat(" ", max(0, w-lipgloss.Width(t)))
}

func tail(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 && lipgloss.Width("…"+string(rs)) > w {
		rs = rs[1:]
	}
	return "…" + string(rs)
}

func box(title, tag string, body []string, w, h int, bc, tc color.Color) string {
	if w < 4 || h < 2 {
		return ""
	}
	b := fg(bc)
	inner := w - 2
	title = ansi.Truncate(title, max(0, inner-4), "…")
	topFill := max(0, inner-3-lipgloss.Width(title))
	top := b.Render("╭─ ") + fg(tc).Bold(true).Render(title) + b.Render(" "+strings.Repeat("─", topFill)+"╮")
	out := make([]string, 0, h)
	out = append(out, top)
	for i := range h - 2 {
		l := ""
		if i < len(body) {
			l = body[i]
		}
		out = append(out, b.Render("│")+fit(l, inner)+b.Render("│"))
	}
	bottom := b.Render("╰" + strings.Repeat("─", inner) + "╯")
	if tag != "" && lipgloss.Width(tag)+4 <= inner {
		bottom = b.Render("╰"+strings.Repeat("─", inner-lipgloss.Width(tag)-3)+" ") + sMuted.Render(tag) + b.Render(" ─╯")
	}
	out = append(out, bottom)
	return strings.Join(out, "\n")
}

func section(title, note string, iw int) string {
	n := iw - lipgloss.Width(title) - lipgloss.Width(note) - 6
	if note == "" {
		n = iw - lipgloss.Width(title) - 5
		return "  " + sSub.Bold(true).Render(title) + " " + fg(cBorder).Render(strings.Repeat("─", max(0, n)))
	}
	return "  " + sSub.Bold(true).Render(title) + " " + fg(cBorder).Render(strings.Repeat("─", max(0, n))) + " " + sMuted.Render(note)
}

// rowLine pinta una fila de tabla o lista al estilo htop/yazi con marca lateral.
func rowLine(w int, selected, focused bool, accent color.Color, segs ...seg) string {
	var bg color.Color
	mark := S("  ", sMuted)
	if selected {
		if focused {
			bg = cSel
			mark = S("▌ ", fg(accent).Bold(true))
		} else {
			mark = S("▎ ", fg(cMuted))
		}
	}
	all := make([]seg, 0, len(segs)+1)
	all = append(all, mark)
	all = append(all, segs...)
	return paintBar(w, bg, all...)
}

func scrollWindow(rows []string, cursor, height int) []string {
	if height <= 0 || len(rows) <= height {
		return rows
	}
	start := max(0, cursor-height/2)
	if start+height > len(rows) {
		start = len(rows) - height
	}
	return rows[start : start+height]
}

func keyBar(w int, mode string, modeCol color.Color, hints [][2]string, flash string, flashDanger bool) string {
	left := []seg{P(pill(mode, modeCol))}
	var right []seg
	if flash != "" {
		st := sOK
		if flashDanger {
			st = sDanger
		}
		right = []seg{S(" "+flash+" ", st)}
	}
	room := w - segWidth(left) - segWidth(right)
	for _, h := range hints {
		pair := []seg{S(" ", sSub), P(keyCap(h[0], cBrand)), S(" "+h[1], sSub)}
		if room-segWidth(pair) < 0 {
			break
		}
		room -= segWidth(pair)
		left = append(left, pair...)
	}
	return bar(w, left, right)
}

func wsStateBadge(w workspace) seg {
	if w.isBusy() {
		return S("◌ "+w.busy, sInfo)
	}
	if w.err != "" {
		return S("✗ falló", sDanger)
	}
	switch w.state {
	case wsRunning:
		if w.windows > 0 {
			return S("● en marcha", sOK)
		}
		return S("● en marcha", sOK)
	case wsStopped:
		return S("○ apagado", sMuted)
	default:
		return S("? sin datos", sWarn)
	}
}

func wsWindowBadge(w workspace) seg {
	if w.windows > 1 {
		return S(fmt.Sprintf("▣  ×%d", w.windows), sInfo)
	}
	if w.windows == 1 {
		return S("▣  ventana", sInfo)
	}
	return S("· sin ventana", sMuted)
}

func wsStateDot(w workspace) seg {
	if w.isBusy() {
		return S("◌", sInfo)
	}
	if w.err != "" {
		return S("✗", sDanger)
	}
	switch w.state {
	case wsRunning:
		return S("●", sOK)
	case wsStopped:
		return S("○", sMuted)
	default:
		return S("?", sWarn)
	}
}

func targetStateSeg(t target) seg {
	if t.retrying {
		return S("◌ probando…", sInfo)
	}
	if t.state == tgOnline {
		return S("● en línea", sOK)
	}
	return S("✗ sin respuesta", sDanger)
}

// headerWithIcon dibuja el ícono DiceBear (4 filas) junto a líneas de texto.
func headerWithIcon(iconIdx int, gfx bool, meta []string, iw int) []string {
	out := make([]string, 0, max(iconH, len(meta)))
	for y := range max(iconH, len(meta)) {
		left := strings.Repeat(" ", iconW)
		if y < iconH {
			left = iconRow(iconIdx, y, gfx)
		}
		right := ""
		if y < len(meta) {
			right = meta[y]
		}
		out = append(out, "  "+left+"  "+fit(right, max(0, iw-iconW-4)))
	}
	return out
}

// overlayCenter coloca un cuadro modal centrado sobre una pantalla ya renderizada.
func overlayCenter(bgView, modal string, w, h int) string {
	bgLines := strings.Split(bgView, "\n")
	for len(bgLines) < h {
		bgLines = append(bgLines, strings.Repeat(" ", w))
	}
	mLines := strings.Split(modal, "\n")
	mh := len(mLines)
	mw := 0
	for _, l := range mLines {
		mw = max(mw, lipgloss.Width(l))
	}
	top := max(1, (h-mh)/2)
	left := max(1, (w-mw)/2)
	for i, ml := range mLines {
		y := top + i
		if y >= len(bgLines) {
			break
		}
		// Fondo limpio detrás del modal para legibilidad total.
		prefix := ansi.Truncate(bgLines[y], left, "")
		if pw := lipgloss.Width(prefix); pw < left {
			prefix += strings.Repeat(" ", left-pw)
		}
		restStart := left + lipgloss.Width(ml)
		suffix := ""
		if restStart < w {
			// Tomar el borde derecho solo como espacio tenue para evitar basura ANSI.
			suffix = strings.Repeat(" ", w-restStart)
		}
		bgLines[y] = prefix + ml + suffix
	}
	return strings.Join(bgLines[:h], "\n")
}
