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

// Tema, dibujo e íconos, comunes a las dos mezclas.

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
	sBold, sTitle               = fg(cText).Bold(true), fg(cSub).Bold(true)
)

func pill(t string, bg color.Color) string {
	return lipgloss.NewStyle().Background(bg).Foreground(cDark).Bold(true).Render(" " + t + " ")
}

func keycap(k string) string {
	return lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true).Render(" " + k + " ")
}

func chip(l string) string {
	end := fg(cBorder).Background(cBar)
	return end.Render("\ue0b6") + lipgloss.NewStyle().Background(cBorder).Foreground(cText).Render(l) + end.Render("\ue0b4")
}

// seg es un texto con estilo; own ya viene dibujado.
type seg struct {
	t   string
	st  lipgloss.Style
	own bool
}

func S(t string, st lipgloss.Style) seg { return seg{t: t, st: st} }
func P(t string) seg                    { return seg{t: t, own: true} }

func width(segs []seg) (n int) {
	for _, s := range segs {
		n += lipgloss.Width(s.t)
	}
	return n
}

func paint(w int, bg color.Color, segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		if s.own {
			b.WriteString(s.t)
			continue
		}
		if bg != nil {
			s.st = s.st.Background(bg)
		}
		b.WriteString(s.st.Render(s.t))
	}
	out := b.String()
	if lipgloss.Width(out) > w {
		out = ansi.Truncate(out, max(0, w), "…")
	}
	fill := strings.Repeat(" ", max(0, w-lipgloss.Width(out)))
	if bg != nil {
		fill = lipgloss.NewStyle().Background(bg).Render(fill)
	}
	return out + fill
}

func bar(w int, left, right []seg) string {
	rw := min(width(right), w)
	return paint(w-rw, cBar, left...) + paint(rw, cBar, right...)
}

func fit(s string, w int) string { return paint(max(0, w), nil, P(s)) }

// line es una fila elegible.
func line(w int, cur, active bool, segs ...seg) string {
	mark, bg := S(" ", sText), color.Color(nil)
	if cur {
		mark = S("▌", sMuted)
		if active {
			mark, bg = S("▌", sBrand), cSel
		}
	}
	return paint(w, bg, append([]seg{mark}, segs...)...)
}

func name(cur bool) lipgloss.Style {
	if cur {
		return sBold
	}
	return sText
}

func box(title, tag string, body []string, w, h int, bc, tc color.Color) string {
	b, inner := fg(bc), w-2
	title = ansi.Truncate(title, max(0, inner-4), "…")
	top := b.Render("╭" + strings.Repeat("─", inner) + "╮")
	if title != "" {
		top = b.Render("╭─ ") + fg(tc).Bold(true).Render(title) + b.Render(" "+strings.Repeat("─", max(0, inner-3-lipgloss.Width(title)))+"╮")
	}
	out := []string{top}
	for i := range h - 2 {
		l := ""
		if i < len(body) {
			l = body[i]
		}
		out = append(out, b.Render("│")+fit(l, inner)+b.Render("│"))
	}
	bottom := b.Render("╰" + strings.Repeat("─", inner) + "╯")
	if tag != "" {
		bottom = b.Render("╰"+strings.Repeat("─", max(0, inner-lipgloss.Width(tag)-3))+" ") + sMuted.Render(tag) + b.Render(" ─╯")
	}
	return strings.Join(append(out, bottom), "\n")
}

// over dibuja top encima de base, con la esquina en (x, y).
func over(base, top string, x, y, w int) string {
	lines := strings.Split(base, "\n")
	for i, t := range strings.Split(top, "\n") {
		if y+i < 0 || y+i >= len(lines) {
			continue
		}
		l := lines[y+i]
		lines[y+i] = ansi.Cut(l, 0, x) + "\x1b[m" + t + "\x1b[m" + ansi.Cut(l, x+lipgloss.Width(t), w)
	}
	return strings.Join(lines, "\n")
}

func window(lines []string, at, n int) []string {
	if at >= n {
		return lines[at-n+1:]
	}
	return lines
}

func wrap(s string, w int) []string { return strings.Split(ansi.Wordwrap(s, w, ""), "\n") }

func tail(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return "…" + string(r[len(r)-n+1:])
	}
	return s
}

// ---------------------------------------------------------------------------

//go:embed iconos/*.png
var icons embed.FS

const iconW, iconH = 8, 4

var (
	iconFiles  = []string{"yoby", "pagos", "landing", "infra", "notas", "facturas"}
	iconColors = []color.Color{cBrand, cInfo, lipgloss.Color("#CBA6F7"), lipgloss.Color("#94E2D5"), cWarn, lipgloss.Color("#89DCEB")}
)

func graphics() bool {
	term := os.Getenv("TERM")
	return os.Getenv("ZELLIJ") == "" && (strings.Contains(term, "kitty") || strings.Contains(term, "ghostty"))
}

func sendIcons() string {
	var b strings.Builder
	for i, f := range iconFiles {
		png, err := icons.ReadFile("iconos/" + f + ".png")
		if err != nil {
			panic(err)
		}
		// Dos veces: grande para la ficha y de dos celdas para las listas.
		for _, z := range [][3]int{{i + 1, iconW, iconH}, {i + 1 + smallIcon, 2, 1}} {
			data := base64.StdEncoding.EncodeToString(png)
			head := fmt.Sprintf("a=T,U=1,f=100,q=2,i=%d,c=%d,r=%d,", z[0], z[1], z[2])
			for len(data) > 0 {
				n, more := min(4096, len(data)), 0
				if n < len(data) {
					more = 1
				}
				fmt.Fprintf(&b, "\x1b_G%sm=%d;%s\x1b\\", head, more, data[:n])
				data, head = data[n:], "q=2,"
			}
		}
	}
	return b.String()
}

func dropIcons() string {
	var b strings.Builder
	for i := range iconFiles {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,q=2,i=%d\x1b\\\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", i+1, i+1+smallIcon)
	}
	return b.String()
}

// smallIcon separa los números de las imágenes chicas de los de las grandes.
const smallIcon = 100

// mini es el ícono en dos celdas de una lista; sin gráficos, el cuadrito de color.
func mini(p project, bg color.Color, gfx bool) seg {
	st := fg(p.color())
	if bg != nil {
		st = st.Background(bg)
	}
	if !gfx || p.icon < 1 {
		return P(st.Render("■ "))
	}
	st = st.Foreground(color.RGBA{B: uint8(p.icon + smallIcon), A: 255})
	var b strings.Builder
	for x := range 2 {
		b.WriteRune(kitty.Placeholder)
		b.WriteRune(kitty.Diacritic(0))
		b.WriteRune(kitty.Diacritic(x))
	}
	return P(st.Render(b.String()))
}

func iconRow(icon, y int, gfx bool) string {
	if !gfx || icon < 1 {
		c := color.Color(cSub)
		if icon > 0 {
			c = iconColors[icon-1]
		}
		return fg(c).Render(strings.Repeat("█", iconW))
	}
	var b strings.Builder
	for x := range iconW {
		b.WriteRune(kitty.Placeholder)
		b.WriteRune(kitty.Diacritic(y))
		b.WriteRune(kitty.Diacritic(x))
	}
	return fg(color.RGBA{B: uint8(icon), A: 255}).Render(b.String())
}
