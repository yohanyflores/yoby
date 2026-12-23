// Prueba desechable (v2): el manager y el panel de un workspace de yoby, con
// la dirección de htop, btop, yazi y zellij. Datos falsos, ninguna llamada real.
// Se guarda como referencia; ver docs/exploraciones/tui/README.md.
//
//	go run .          el manager
//	go run . panel    el panel de yoby-main
//	go run . vacio    el manager sin workspaces
//	go run . dump     imprime una pantalla con color, sin terminal
package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// ---------------------------------------------------------------------------
// Tema de yoby: un solo lugar con todos los colores.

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

var projColors = map[string]lipgloss.Color{
	"yoby":    cBrand,
	"pagos":   cInfo,
	"landing": lipgloss.Color("#CBA6F7"),
	"infra":   lipgloss.Color("#94E2D5"),
	"notas":   cWarn,
}

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	sText   = fg(cText)
	sSub    = fg(cSub)
	sMuted  = fg(cMuted)
	sBrand  = fg(cBrand)
	sOK     = fg(cOK)
	sWarn   = fg(cWarn)
	sDanger = fg(cDanger)
	sBold   = fg(cText).Bold(true)
)

func projColor(p string) lipgloss.Color {
	if c, ok := projColors[p]; ok {
		return c
	}
	return cSub
}

func pill(t string, bg, f lipgloss.Color) string {
	return lipgloss.NewStyle().Background(bg).Foreground(f).Bold(true).Render(" " + t + " ")
}

// ---------------------------------------------------------------------------
// Dibujo: segmentos, barras, paneles.

type seg struct {
	t   string
	st  lipgloss.Style
	own bool // ya viene renderizado, con su propio fondo
}

func S(t string, st lipgloss.Style) seg { return seg{t: t, st: st} }
func P(rendered string) seg             { return seg{t: rendered, own: true} }

func segsWidth(segs []seg) int {
	n := 0
	for _, s := range segs {
		n += lipgloss.Width(s.t)
	}
	return n
}

// paint dibuja segmentos en un ancho fijo, con fondo bg ("" = sin fondo).
func paint(w int, bg lipgloss.Color, segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		if s.own {
			b.WriteString(s.t)
			continue
		}
		st := s.st
		if bg != "" {
			st = st.Background(bg)
		}
		b.WriteString(st.Render(s.t))
	}
	out := b.String()
	used := lipgloss.Width(out)
	if used > w {
		return ansi.Truncate(out, w, "…")
	}
	fill := strings.Repeat(" ", w-used)
	if bg != "" {
		fill = lipgloss.NewStyle().Background(bg).Render(fill)
	}
	return out + fill
}

func bar(w int, bg lipgloss.Color, left, right []seg) string {
	rw := min(segsWidth(right), w)
	return paint(w-rw, bg, left...) + paint(rw, bg, right...)
}

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	t := ansi.Truncate(s, w, "…")
	return t + strings.Repeat(" ", max(0, w-lipgloss.Width(t)))
}

// box dibuja un panel con borde redondeado, título incrustado arriba y una
// etiqueta abajo a la derecha, como btop y zellij.
func box(title, tag string, body []string, w, h int, bc, tc lipgloss.Color) string {
	b := fg(bc)
	inner := w - 2
	tw := lipgloss.Width(title)
	dash := inner - 3 - tw
	top := b.Render("╭─ ") + fg(tc).Bold(true).Render(title) + b.Render(" "+strings.Repeat("─", max(0, dash))+"╮")
	if dash < 0 {
		top = b.Render("╭" + strings.Repeat("─", inner) + "╮")
	}
	out := []string{top}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(body) {
			l = body[i]
		}
		out = append(out, b.Render("│")+fit(l, inner)+b.Render("│"))
	}
	bottom := b.Render("╰" + strings.Repeat("─", inner) + "╯")
	if tag != "" && lipgloss.Width(tag)+4 < inner {
		d := inner - lipgloss.Width(tag) - 3
		bottom = b.Render("╰"+strings.Repeat("─", d)+" ") + sMuted.Render(tag) + b.Render(" ─╯")
	}
	return strings.Join(append(out, bottom), "\n")
}

// row es una fila de lista: con selección lleva fondo y una marca de color.
func row(w int, sel bool, segs ...seg) string {
	mark := S(" ", sText)
	bg := lipgloss.Color("")
	if sel {
		mark, bg = S("▌", sBrand), cSel
	}
	return paint(w, bg, append([]seg{mark}, segs...)...)
}

func centered(w, h int, lines ...string) []string {
	out := make([]string, max(0, (h-len(lines))/2))
	for _, l := range lines {
		pad := max(0, (w-lipgloss.Width(l))/2)
		out = append(out, strings.Repeat(" ", pad)+l)
	}
	return out
}

func wrap(s string, w int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && lipgloss.Width(line)+1+lipgloss.Width(word) > w {
			out, line = append(out, line), ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(out, line)
}

func grad(x float64) lipgloss.Color {
	x = math.Max(0, math.Min(1, x))
	type rgb struct{ r, g, b float64 }
	g, y, r := rgb{166, 227, 161}, rgb{249, 226, 175}, rgb{243, 139, 168}
	a, b, t := g, y, x*2
	if x > 0.5 {
		a, b, t = y, r, (x-0.5)*2
	}
	l := func(p, q float64) int { return int(p + (q-p)*t) }
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", l(a.r, b.r), l(a.g, b.g), l(a.b, b.b)))
}

func meter(pct float64, cells int) string {
	var b strings.Builder
	filled := int(math.Round(pct * float64(cells)))
	for i := 0; i < cells; i++ {
		if i < filled {
			b.WriteString(fg(grad(float64(i) / float64(max(1, cells-1)))).Render("■"))
		} else {
			b.WriteString(fg(cSel).Render("■"))
		}
	}
	return b.String()
}

func spark(hist []float64, cells int) string {
	chars := []rune("▁▂▃▄▅▆▇█")
	if len(hist) > cells {
		hist = hist[len(hist)-cells:]
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", cells-len(hist)))
	for _, v := range hist {
		b.WriteString(fg(grad(v)).Render(string(chars[int(math.Round(v*7))])))
	}
	return b.String()
}

// graph dibuja un historial de varias filas de alto, como btop.
func graph(hist []float64, cells, rows int) []string {
	chars := []rune(" ▁▂▃▄▅▆▇█")
	if len(hist) > cells {
		hist = hist[len(hist)-cells:]
	}
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		var b strings.Builder
		b.WriteString(strings.Repeat(" ", cells-len(hist)))
		lo := float64(rows-1-r) / float64(rows)
		for _, v := range hist {
			f := (v - lo) * float64(rows)
			f = math.Max(0, math.Min(1, f))
			b.WriteString(fg(grad(v)).Render(string(chars[int(math.Round(f*8))])))
		}
		out[r] = b.String()
	}
	return out
}

func hint(k, label string) []seg {
	return []seg{
		P(lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true).Render(" " + k + " ")),
		S(" "+label+"  ", sSub),
	}
}

// statusBar: modo a la izquierda (como zellij), atajos y un aviso a la derecha.
func statusBar(w int, mode string, modeColor lipgloss.Color, hints [][2]string, fl flash) string {
	left := []seg{P(pill(mode, modeColor, cDark)), S(" ", sText)}
	var right []seg
	if fl.text != "" {
		right = []seg{S(fl.text+" ", fl.st)}
	}
	room := w - segsWidth(left) - segsWidth(right) - 1
	for _, h := range hints {
		hs := hint(h[0], h[1])
		if segsWidth(hs) > room {
			break
		}
		left = append(left, hs...)
		room -= segsWidth(hs)
	}
	return bar(w, cBar, left, right)
}

// ---------------------------------------------------------------------------
// Datos falsos con la forma de lo que dan (o podrían dar) los comandos.

type state int

const (
	running state = iota
	stopped
	failed
	unknown
	stopping
)

type repo struct{ name, branch, status string }

type workspace struct {
	name, project, target, identity, branch, path, since string
	st                                                   state
	note                                                 string
	risk                                                 string
	ignored                                              int
	repos                                                []repo
	cpu, mem                                             float64
}

type target struct{ id, addr, err string }

type project struct {
	id     string
	idents []string
	repo   string
}

var targets = []target{
	{id: "local", addr: "esta máquina"},
	{id: "srv-casa", addr: "ssh srv-casa"},
	{id: "vps-1", err: "ssh: connect to host vps-1 port 22: Connection timed out"},
}

var projects = []project{
	{"yoby", []string{"personal"}, "yohanyflores/yoby"},
	{"pagos", []string{"trabajo"}, "acme/pagos-api"},
	{"landing", []string{"trabajo", "personal"}, "acme/landing"},
	{"infra", []string{"trabajo"}, "acme/infra"},
	{"notas", []string{"personal"}, "yohanyflores/notas"},
}

func sampleWorkspaces() []workspace {
	return []workspace{
		{name: "yoby-main", project: "yoby", target: "local", identity: "personal", branch: "main", since: "hace 3 h",
			path: "~/.local/share/yoby/workspaces/yoby-main", st: running, ignored: 2, cpu: .23, mem: .31,
			repos: []repo{{"yoby", "main", "ok"}, {"yoby-docs", "main", "ok"}}},
		{name: "yoby-tui", project: "yoby", target: "local", identity: "personal", branch: "tui", since: "desde ayer",
			path: "~/.local/share/yoby/workspaces/yoby-tui", st: stopped, ignored: 1,
			repos: []repo{{"yoby", "tui", "ok"}}},
		{name: "notas", project: "notas", target: "local", identity: "personal", branch: "main", since: "hace 2 días",
			path: "~/.local/share/yoby/workspaces/notas", st: running, cpu: .04, mem: .08,
			repos: []repo{{"notas", "main", "ok"}}},
		{name: "api-pagos", project: "pagos", target: "srv-casa", identity: "trabajo", branch: "develop", since: "hace 5 h",
			path: "/srv/yoby/workspaces/api-pagos", st: running, ignored: 3, cpu: .67, mem: .58,
			risk:  "2 commits sin subir en pagos-api y 1 stash",
			repos: []repo{{"pagos-api", "develop", "↑2 · 1 stash"}, {"pagos-sdk", "main", "ok"}}},
		{name: "web-landing", project: "landing", target: "srv-casa", identity: "trabajo", branch: "main", since: "hace 20 min",
			path: "/srv/yoby/workspaces/web-landing", st: failed, note: "el contenedor terminó (exit 137, sin memoria)",
			repos: []repo{{"landing", "main", "ok"}}},
		{name: "infra", project: "infra", target: "vps-1", identity: "trabajo", branch: "main",
			path: "/opt/yoby/workspaces/infra", st: unknown,
			repos: []repo{{"infra", "main", "?"}}},
	}
}

func targetOf(id string) target {
	for _, t := range targets {
		if t.id == id {
			return t
		}
	}
	return target{id: id}
}

// ---------------------------------------------------------------------------
// Modelo

type screen int

const (
	scrManager screen = iota
	scrCreate
	scrProgress
	scrPanel
)

type mgrMode int

const (
	modeNormal mgrMode = iota
	modeFilter
	modeConfirm
)

type flash struct {
	text string
	st   lipgloss.Style
}

type model struct {
	w, h int
	scr  screen
	wss  []workspace

	cursor     int
	filter     string
	mode       mgrMode
	input      string
	confirmIdx int
	flash      flash

	cf   createForm
	prog progress
	p    panel
}

type stopDoneMsg struct{ name string }
type stepMsg struct{}
type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m model) Init() tea.Cmd { return tick() }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		if m.scr == scrPanel && m.p.ws.st == running {
			m.p.sample()
		}
		return m, tick()
	case stopDoneMsg:
		if i := m.find(msg.name); i >= 0 {
			m.wss[i].st, m.wss[i].since = stopped, "ahora"
		}
		if m.scr == scrManager {
			m.flash = flash{msg.name + " apagado; sus datos no cambian", sOK}
		}
	case stepMsg:
		return m.advance()
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.scr {
		case scrManager:
			return m.keyManager(msg)
		case scrCreate:
			return m.keyCreate(msg)
		case scrProgress:
			return m.keyProgress(msg)
		case scrPanel:
			return m.keyPanel(msg)
		}
	}
	return m, nil
}

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	if m.scr == scrPanel {
		return m.viewPanel()
	}
	return m.viewManager()
}

func (m model) find(name string) int {
	for i, w := range m.wss {
		if w.name == name {
			return i
		}
	}
	return -1
}

func stateShort(s state) (string, lipgloss.Style) {
	switch s {
	case running:
		return "● corriendo", sOK
	case stopped:
		return "○ apagado", sMuted
	case failed:
		return "✗ falló", sDanger
	case stopping:
		return "◌ apagando…", sWarn
	}
	return "? sin datos", sWarn
}

func stateLong(w workspace) (string, lipgloss.Style) {
	t, st := stateShort(w.st)
	switch w.st {
	case running, stopped, failed:
		return t + " · " + w.since, st
	case unknown:
		return "? " + w.target + " no responde", st
	}
	return t, st
}

// ---------------------------------------------------------------------------
// Manager

func (m model) visible() []int {
	var out []int
	for _, t := range targets {
		for i, w := range m.wss {
			if w.target == t.id && (m.filter == "" || strings.Contains(w.name+" "+w.project, m.filter)) {
				out = append(out, i)
			}
		}
	}
	return out
}

func (m model) viewManager() string {
	W, H := m.w, m.h
	vis := m.visible()
	sel := -1
	if len(vis) > 0 && m.cursor < len(vis) {
		sel = vis[m.cursor]
	}

	var right []seg
	for _, t := range targets {
		dot, st := "●", sOK
		if t.err != "" {
			dot, st = "✗", sDanger
		}
		right = append(right, S(dot+" ", st), S(t.id+"   ", sSub))
	}
	head := bar(W, cBar, []seg{P(pill("yoby", cBrand, cDark)), S("  workspaces", sText),
		S(fmt.Sprintf("  %d", len(m.wss)), sMuted)}, right)

	bodyH := H - 2
	lw := max(46, W*11/20)
	rw := W - lw
	tgH := len(targets) + 3
	listH := bodyH - tgH

	iw := lw - 2
	lines, selLine := m.listLines(iw, sel, vis)
	avail := listH - 2
	if selLine >= avail {
		lines = lines[selLine-avail+1:]
	}
	title := "¹ workspaces"
	if m.filter != "" || m.mode == modeFilter {
		title += "  /" + m.filter
		if m.mode == modeFilter {
			title += "█"
		}
	}
	tag := ""
	if len(vis) > 0 {
		tag = fmt.Sprintf("%d/%d", m.cursor+1, len(vis))
	}
	left := lipgloss.JoinVertical(lipgloss.Left,
		box(title, tag, lines, lw, listH, cBrand, cText),
		box("³ targets", "", m.targetLines(iw), lw, tgH, cBorder, cSub))

	var rightPane string
	switch {
	case m.scr == scrCreate:
		rightPane = box("nuevo workspace", "", m.formLines(rw-2), rw, bodyH, cBrand, cBrand)
	case m.scr == scrProgress:
		rightPane = box("creando "+m.prog.ws.name, "", m.progressLines(rw-2), rw, bodyH, cBrand, cBrand)
	case m.mode == modeConfirm:
		w := m.wss[m.confirmIdx]
		rightPane = box("borrar "+w.name, "", m.confirmLines(rw-2), rw, bodyH, cDanger, cDanger)
	case sel >= 0:
		w := m.wss[sel]
		pc := projColor(w.project)
		rightPane = box("² detalle", w.project, m.detailLines(w, rw-2), rw, bodyH, pc, pc)
	default:
		rightPane = box("² catálogo", "", centered(rw-2, bodyH-2,
			sText.Render(fmt.Sprintf("%d proyectos · %d targets", len(projects), len(targets))),
			"", sMuted.Render("n crea un workspace")), rw, bodyH, cBorder, cSub)
	}

	return head + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, left, rightPane) + "\n" + m.statusManager(W)
}

func (m model) listLines(iw, sel int, vis []int) ([]string, int) {
	if len(m.wss) == 0 {
		return centered(iw, 10, sText.Render("No hay workspaces"), "", sMuted.Render("n crea el primero")), 0
	}
	cols := func(a, b, c string) string { return fit(a, 16) + fit(b, 12) + c }
	lines := []string{paint(iw, "", S("  "+cols("WORKSPACE", "PROYECTO", "ESTADO"), sMuted.Bold(true)))}
	selLine := 0
	for _, t := range targets {
		var rows []int
		for _, i := range vis {
			if m.wss[i].target == t.id {
				rows = append(rows, i)
			}
		}
		if len(rows) == 0 && m.filter != "" {
			continue
		}
		lines = append(lines, "")
		if t.err != "" {
			lines = append(lines, paint(iw, "", S(" ✗ ", sDanger), S(t.id, sDanger.Bold(true)), S("  sin respuesta", sMuted)))
		} else {
			lines = append(lines, paint(iw, "", S(" ● ", sOK), S(t.id, sBold), S("  "+t.addr, sMuted)))
		}
		for _, i := range rows {
			w := m.wss[i]
			stt, sst := stateShort(w.st)
			nameSt := sText
			if i == sel {
				nameSt = sBold
				selLine = len(lines)
			}
			lines = append(lines, row(iw, i == sel,
				S(" "+fit(w.name, 15), nameSt),
				S("■ ", fg(projColor(w.project))),
				S(fit(w.project, 10), sSub),
				S(stt, sst)))
		}
	}
	if len(vis) == 0 {
		lines = append(lines, "", paint(iw, "", S("  nada coincide con «"+m.filter+"»", sMuted)))
	}
	return lines, selLine
}

func (m model) targetLines(iw int) []string {
	disk := map[string]float64{"local": .41, "srv-casa": .78}
	docker := map[string]string{"local": "docker 29.1", "srv-casa": "docker 28.4"}
	lines := []string{""}
	for _, t := range targets {
		n := 0
		for _, w := range m.wss {
			if w.target == t.id {
				n++
			}
		}
		if t.err != "" {
			lines = append(lines, " "+sDanger.Render("✗ ")+sDanger.Bold(true).Render(fit(t.id, 10))+sMuted.Render("sin respuesta · timeout tras 5 s"))
			continue
		}
		cells := max(4, iw-46)
		lines = append(lines, " "+sOK.Render("● ")+sBold.Render(fit(t.id, 10))+sSub.Render("disco ")+meter(disk[t.id], cells)+
			sText.Render(fmt.Sprintf(" %3.0f%%", disk[t.id]*100))+sMuted.Render(fmt.Sprintf("  %s · %d ws", docker[t.id], n)))
	}
	return lines
}

func kv(k string, v ...seg) string {
	out := sMuted.Render("  " + fit(k, 13))
	for _, x := range v {
		out += x.st.Render(x.t)
	}
	return out
}

func section(t string, iw int) string {
	return "  " + sSub.Bold(true).Render(t) + " " + sMuted.Render(strings.Repeat("─", max(0, iw-lipgloss.Width(t)-4)))
}

func (m model) detailLines(w workspace, iw int) []string {
	pc := projColor(w.project)
	stt, sst := stateLong(w)
	t := targetOf(w.target)
	lines := []string{"",
		"  " + fg(pc).Bold(true).Render(w.name),
		"  " + sst.Render(stt), ""}
	if w.note != "" {
		for _, l := range wrap(w.note, iw-4) {
			lines = append(lines, "  "+sDanger.Render(l))
		}
		lines = append(lines, "")
	}
	if t.err != "" {
		for _, l := range wrap(t.err, iw-4) {
			lines = append(lines, "  "+sWarn.Render(l))
		}
		lines = append(lines, "  "+sMuted.Render("los datos vienen del catálogo"), "")
	}
	addr := t.addr
	if addr == "" {
		addr = "sin respuesta"
	}
	lines = append(lines,
		kv("proyecto", S("■ ", fg(pc)), S(w.project, sText)),
		kv("identidad", S(w.identity, sText)),
		kv("target", S(w.target, sText), S(" · "+addr, sMuted)),
		kv("rama", S(w.branch, sText)),
		kv("ruta", S(w.path, sText)),
		kv("experiencia", S("estable", sText), S(" · sha256:4f2a9c1e", sMuted)),
		"", section("repositorios", iw))
	for _, r := range w.repos {
		st := S("✓ limpio", sOK)
		switch r.status {
		case "ok":
		case "?":
			st = S("? sin datos", sWarn)
		default:
			st = S(r.status, sWarn)
		}
		lines = append(lines, paint(iw, "", S("  "+fit(r.name, 14), sText), S(fit(r.branch, 10), sSub), st))
	}
	if w.st == running {
		cells := max(6, iw-24)
		lines = append(lines, "", section("recursos", iw),
			"  "+sSub.Render(fit("cpu", 6))+meter(w.cpu, cells)+sText.Render(fmt.Sprintf(" %3.0f%%", w.cpu*100)),
			"  "+sSub.Render(fit("mem", 6))+meter(w.mem, cells)+sText.Render(fmt.Sprintf(" %.1f/8G", w.mem*8)))
	}
	return lines
}

func (m model) statusManager(W int) string {
	switch m.scr {
	case scrCreate:
		h := [][2]string{{"←→", "elegir"}, {"tab", "campo"}, {"⏎", "crear"}, {"esc", "cancelar"}}
		if m.cf.field >= 3 {
			h[0] = [2]string{"abc", "escribir"}
		}
		return statusBar(W, "NUEVO", cBrand, h, m.flash)
	case scrProgress:
		if m.prog.done >= len(m.prog.steps) {
			return statusBar(W, "LISTO", cOK, [][2]string{{"⏎", "abrir"}, {"esc", "volver"}}, m.flash)
		}
		return statusBar(W, "CREANDO", cBrand, [][2]string{{"ctrl+c", "cortar"}}, m.flash)
	}
	switch m.mode {
	case modeFilter:
		return statusBar(W, "FILTRO", cInfo, [][2]string{{"⏎", "listo"}, {"esc", "quitar"}}, m.flash)
	case modeConfirm:
		if m.wss[m.confirmIdx].risk == "" {
			return statusBar(W, "BORRAR", cDanger, [][2]string{{"s", "borrar"}, {"n", "cancelar"}}, m.flash)
		}
		return statusBar(W, "BORRAR", cDanger, [][2]string{{"⏎", "confirmar"}, {"esc", "cancelar"}}, m.flash)
	}
	return statusBar(W, "NORMAL", cBrand, [][2]string{{"⏎", "abrir"}, {"n", "nuevo"}, {"s", "apagar"},
		{"d", "borrar"}, {"a", "adjuntar"}, {"/", "filtrar"}, {"q", "salir"}}, m.flash)
}

func (m model) confirmLines(iw int) []string {
	w := m.wss[m.confirmIdx]
	lines := []string{""}
	for _, l := range wrap("Se borran su contenedor, su carpeta y su registro en el catálogo. No se puede deshacer.", iw-4) {
		lines = append(lines, "  "+sText.Render(l))
	}
	lines = append(lines, "")
	if w.risk != "" {
		lines = append(lines, "  "+sWarn.Bold(true).Render("! trabajo en riesgo"))
		for _, l := range wrap(w.risk, iw-4) {
			lines = append(lines, "  "+sWarn.Render(l))
		}
	} else {
		lines = append(lines, "  "+sOK.Render("✓ los repositorios están a salvo"))
	}
	lines = append(lines, "  "+sMuted.Render(fmt.Sprintf("lo ignorado por Git se borra: %d entradas", w.ignored)), "")
	if w.risk != "" {
		lines = append(lines, "  "+sText.Render("escribe ")+sBold.Render(w.name)+sText.Render(" para confirmar"),
			"  "+paint(iw-4, cSel, S(" "+m.input, sText), S("█", sBrand)))
	} else {
		lines = append(lines, "  "+sText.Render("¿Borrar "+w.name+"?  ")+pill("s", cDanger, cDark)+sSub.Render(" sí   ")+
			pill("n", cSel, cText)+sSub.Render(" no"))
	}
	return lines
}

func (m model) keyManager(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.mode {
	case modeFilter:
		switch k.String() {
		case "esc":
			m.filter, m.mode = "", modeNormal
		case "enter":
			m.mode = modeNormal
		case "backspace":
			m.filter = dropLast(m.filter)
		default:
			if k.Type == tea.KeyRunes {
				m.filter += string(k.Runes)
			}
		}
		m.cursor = 0
		return m, nil
	case modeConfirm:
		w := m.wss[m.confirmIdx]
		if w.risk == "" {
			switch k.String() {
			case "s", "y":
				return m.doDelete(), nil
			case "n", "esc":
				m.mode, m.flash = modeNormal, flash{"no se borró nada", sMuted}
			}
			return m, nil
		}
		switch k.String() {
		case "esc":
			m.mode, m.input, m.flash = modeNormal, "", flash{"no se borró nada", sMuted}
		case "enter":
			if m.input == w.name {
				return m.doDelete(), nil
			}
			m.mode, m.input, m.flash = modeNormal, "", flash{"el nombre no coincide; no se borró nada", sDanger}
		case "backspace":
			m.input = dropLast(m.input)
		default:
			if k.Type == tea.KeyRunes {
				m.input += string(k.Runes)
			}
		}
		return m, nil
	}

	vis := m.visible()
	var cur *workspace
	if len(vis) > 0 {
		cur = &m.wss[vis[m.cursor]]
	}
	m.flash = flash{}
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "j", "down":
		if m.cursor < len(vis)-1 {
			m.cursor++
		}
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "g", "home":
		m.cursor = 0
	case "G", "end":
		m.cursor = max(0, len(vis)-1)
	case "/":
		m.mode = modeFilter
	case "n":
		m.cf = m.newForm()
		m.scr = scrCreate
	case "enter":
		if cur == nil {
			break
		}
		if cur.st == unknown {
			m.flash = flash{cur.target + " no responde: no se puede abrir " + cur.name, sWarn}
			break
		}
		note := "prueba: este sería el tab de control de " + cur.name
		if cur.st != running {
			note = "prueba: yoby open arrancó " + cur.name
			cur.st, cur.note, cur.since, cur.cpu, cur.mem = running, "", "ahora", .12, .2
		}
		m.p = newPanel(*cur)
		m.p.flash = flash{note, sMuted}
		m.scr = scrPanel
	case "a":
		if cur != nil {
			m.flash = flash{"prueba: correría yoby attach " + cur.name + " en esta terminal", sMuted}
		}
	case "s":
		if cur == nil {
			break
		}
		switch cur.st {
		case running, failed:
			cur.st, cur.note = stopping, ""
			name := cur.name
			return m, tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg { return stopDoneMsg{name} })
		case unknown:
			m.flash = flash{cur.target + " no responde", sWarn}
		default:
			m.flash = flash{cur.name + " ya está apagado", sMuted}
		}
	case "d":
		if cur == nil {
			break
		}
		if cur.st == unknown {
			m.flash = flash{cur.target + " no responde: no se puede revisar su trabajo", sWarn}
			break
		}
		m.mode, m.confirmIdx, m.input = modeConfirm, vis[m.cursor], ""
	}
	return m, nil
}

func (m model) doDelete() model {
	name := m.wss[m.confirmIdx].name
	m.wss = append(m.wss[:m.confirmIdx:m.confirmIdx], m.wss[m.confirmIdx+1:]...)
	m.mode, m.input = modeNormal, ""
	m.flash = flash{name + " borrado", sOK}
	if n := len(m.visible()); m.cursor >= n {
		m.cursor = max(0, n-1)
	}
	return m
}

// ---------------------------------------------------------------------------
// Crear un workspace (en el panel derecho del manager)

type createForm struct {
	field            int // 0 proyecto, 1 target, 2 identidad, 3 rama, 4 nombre
	proj, tgt, ident int
	branch, name     string
	nameEdited       bool
	err              string
}

func (m model) newForm() createForm { return createForm{name: m.defaultName(projects[0].id)} }

func (m model) defaultName(p string) string {
	if m.find(p) < 0 {
		return p
	}
	for n := 2; ; n++ {
		if c := fmt.Sprintf("%s-%d", p, n); m.find(c) < 0 {
			return c
		}
	}
}

func (f createForm) command() string {
	p := projects[f.proj]
	s := "yoby workspace create " + f.name + " --project " + p.id
	if f.tgt != 0 {
		s += " --target " + targets[f.tgt].id
	}
	if len(p.idents) > 1 {
		s += " --identity " + p.idents[f.ident]
	}
	if f.branch != "" {
		s += " --branch " + f.branch
	}
	return s
}

func (m model) formLines(iw int) []string {
	f := m.cf
	p := projects[f.proj]
	pc := projColor(p.id)
	lines := []string{""}
	field := func(i int, label string, val ...seg) {
		ls := S("  "+fit(label, 11), sMuted)
		if f.field == i {
			ls = S("  "+fit(label, 11), sBrand.Bold(true))
		}
		lines = append(lines, row(iw, f.field == i, append([]seg{ls}, val...)...), "")
	}
	choices := func(opts []string, sel int, color lipgloss.Color, notes map[int]string) []seg {
		var out []seg
		for i, o := range opts {
			if i == sel {
				out = append(out, P(pill(o, color, cDark)))
			} else {
				out = append(out, S(" "+o+" ", sSub))
			}
			if n, ok := notes[i]; ok {
				out = append(out, S(n, sMuted))
			}
			out = append(out, S(" ", sText))
		}
		return out
	}
	var pids, tids []string
	for _, x := range projects {
		pids = append(pids, x.id)
	}
	for _, x := range targets {
		tids = append(tids, x.id)
	}
	tc := cOK
	if targets[f.tgt].err != "" {
		tc = cDanger
	}
	field(0, "proyecto", choices(pids, f.proj, pc, nil)...)
	field(1, "target", choices(tids, f.tgt, tc, map[int]string{2: "✗"})...)
	if len(p.idents) == 1 {
		field(2, "identidad", P(pill(p.idents[0], cSub, cDark)), S("  la única de "+p.id, sMuted))
	} else {
		field(2, "identidad", choices(p.idents, f.ident, cSub, nil)...)
	}
	text := func(i int, v, placeholder string) []seg {
		if f.field == i {
			return []seg{S(v, sText), S("█", sBrand)}
		}
		if v == "" {
			return []seg{S(placeholder, sMuted)}
		}
		return []seg{S(v, sText)}
	}
	field(3, "rama", text(3, f.branch, "la de "+p.repo)...)
	field(4, "nombre", text(4, f.name, "")...)
	lines = append(lines, section("comando", iw))
	for _, l := range wrap(f.command(), iw-6) {
		lines = append(lines, "  "+sMuted.Render("$ ")+sSub.Render(l))
	}
	if f.err != "" {
		lines = append(lines, "", "  "+sDanger.Render("✗ "+f.err))
	}
	return lines
}

func (m model) keyCreate(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := &m.cf
	f.err = ""
	switch k.String() {
	case "esc":
		m.scr = scrManager
		return m, nil
	case "tab", "down":
		f.field = (f.field + 1) % 5
		return m, nil
	case "shift+tab", "up":
		f.field = (f.field + 4) % 5
		return m, nil
	case "enter":
		return m.submit()
	}
	if f.field >= 3 {
		s := &f.branch
		if f.field == 4 {
			s = &f.name
			f.nameEdited = true
		}
		switch {
		case k.String() == "backspace":
			*s = dropLast(*s)
		case k.Type == tea.KeyRunes:
			*s += string(k.Runes)
		}
		return m, nil
	}
	d := 0
	switch k.String() {
	case "left", "h":
		d = -1
	case "right", "l":
		d = 1
	}
	if d == 0 {
		return m, nil
	}
	switch f.field {
	case 0:
		f.proj = (f.proj + d + len(projects)) % len(projects)
		f.ident = 0
		if !f.nameEdited {
			f.name = m.defaultName(projects[f.proj].id)
		}
	case 1:
		f.tgt = (f.tgt + d + len(targets)) % len(targets)
	case 2:
		n := len(projects[f.proj].idents)
		f.ident = (f.ident + d + n) % n
	}
	return m, nil
}

func (m model) submit() (tea.Model, tea.Cmd) {
	f := &m.cf
	t := targets[f.tgt]
	switch {
	case t.err != "":
		f.err = t.id + " no responde; elige otro target"
	case f.name == "":
		f.err = "el nombre no puede ser vacío"
	case strings.Trim(f.name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "":
		f.err = "solo minúsculas, dígitos y guiones"
	case m.find(f.name) >= 0:
		f.err = "ya existe un workspace " + f.name
	}
	if f.err != "" {
		return m, nil
	}
	p := projects[f.proj]
	br := f.branch
	if br == "" {
		br = "main"
	}
	m.prog = progress{
		ws: workspace{name: f.name, project: p.id, target: t.id, identity: p.idents[f.ident], branch: br, since: "ahora",
			path: "~/.local/share/yoby/workspaces/" + f.name, st: stopped, repos: []repo{{p.id, br, "ok"}}},
		// Pasos inventados para la prueba: los reales saldrían del progreso del comando.
		steps: []string{"registrar en el catálogo", "preparar la carpeta en " + t.id, "clonar " + p.repo,
			"traer la imagen de la experiencia", "aplicar las capas de mise"},
	}
	m.scr = scrProgress
	return m, stepTick()
}

type progress struct {
	ws    workspace
	steps []string
	done  int
}

func stepTick() tea.Cmd {
	return tea.Tick(700*time.Millisecond, func(time.Time) tea.Msg { return stepMsg{} })
}

func (m model) advance() (tea.Model, tea.Cmd) {
	if m.scr != scrProgress {
		return m, nil
	}
	m.prog.done++
	if m.prog.done < len(m.prog.steps) {
		return m, stepTick()
	}
	m.wss = append(m.wss, m.prog.ws)
	return m, nil
}

func (m model) progressLines(iw int) []string {
	pr := m.prog
	n := len(pr.steps)
	pct := float64(pr.done) / float64(n)
	lines := []string{"",
		"  " + meter(pct, max(6, iw-12)) + sText.Render(fmt.Sprintf(" %3.0f%%", pct*100)), ""}
	for i, s := range pr.steps {
		switch {
		case i < pr.done:
			lines = append(lines, "  "+sOK.Render("✓ ")+sText.Render(s))
		case i == pr.done:
			lines = append(lines, "  "+sBrand.Render("• ")+sBold.Render(s+"…"))
		default:
			lines = append(lines, "    "+sMuted.Render(s))
		}
	}
	if pr.done >= n {
		lines = append(lines, "", "  "+sOK.Bold(true).Render(pr.ws.name+" está listo"))
	}
	return lines
}

func (m model) keyProgress(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.prog.done < len(m.prog.steps) {
		return m, nil
	}
	i := m.find(m.prog.ws.name)
	switch k.String() {
	case "esc":
		m.scr = scrManager
		for c, v := range m.visible() {
			if v == i {
				m.cursor = c
			}
		}
		m.flash = flash{"$ " + m.cf.command(), sMuted}
	case "enter":
		m.wss[i].st, m.wss[i].cpu, m.wss[i].mem = running, .1, .15
		m.p = newPanel(m.wss[i])
		m.p.flash = flash{"prueba: yoby open arrancó " + m.wss[i].name, sMuted}
		m.scr = scrPanel
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// Panel del workspace (el tab de control de su ventana)

type sigKind int

const (
	sigProd sigKind = iota // prioridad: producción > agente esperando > tarea fallida
	sigAgent
	sigTask
)

type signal struct {
	kind  sigKind
	where string
}

type fwd struct {
	remote, local int
	note          string
}

type file struct{ name, size, age string }
type agent struct{ name, version, update string }

var openInVals = []string{"floating", "right", "down", "tab"}

const (
	paneFwd = iota + 2
	paneInbox
	paneAgents
	paneSettings
)

type panel struct {
	ws        workspace
	signals   []signal
	sigStep   int
	fwds      []fwd
	inbox     []file
	agents    []agent
	openIn    int
	openInWS  bool
	downloads string

	focus            int
	cur              [6]int
	mode             int // 0 normal, 1 agregando reenvío, 2 confirmar limpiar inbox
	input            string
	flash            flash
	cpu, mem         []float64
	baseCPU, baseMem float64
	activity         []event
}

type event struct {
	at, text string
	st       lipgloss.Style
}

func newPanel(w workspace) panel {
	p := panel{
		ws:        w,
		fwds:      []fwd{{remote: 5173, local: 5173}, {remote: 5432, local: 15432, note: "5432 ocupado en el host"}},
		inbox:     []file{{"captura-error.png", "1.1 MB", "hace 2 h"}, {"query.sql", "212 B", "hace 5 min"}, {"notas-reunion.md", "3.4 KB", "ayer"}},
		agents:    []agent{{"claude", "2.1.4", ""}, {"codex", "0.98.0", "0.99.1"}, {"gemini", "1.4.0", ""}},
		downloads: "~/Descargas",
		focus:     paneFwd,
		activity: []event{
			{"14:02", "claude espera tu respuesta en la lane principal", sWarn},
			{"13:58", "tarea test pasó en 41 s", sOK},
			{"13:40", "reenvío 5432 → localhost:15432 (5432 ocupado)", sWarn},
			{"13:12", "tarea test falló: 2 pruebas en rojo", sDanger},
			{"12:47", "query.sql llegó al inbox", sSub},
			{"12:30", "captura-error.png llegó al inbox", sSub},
			{"11:05", "codex 0.99.1 disponible", sBrand},
			{"11:02", "yoby open: contenedor arrancado", sOK},
		},
	}
	if w.name == "yoby-main" {
		p.signals = []signal{{sigAgent, "claude · lane principal · hace 3 min"}}
		p.sigStep = 1
	}
	p.baseCPU, p.baseMem = math.Max(w.cpu, .08), math.Max(w.mem, .1)
	p.cpu, p.mem = []float64{p.baseCPU}, []float64{p.baseMem}
	for i := 0; i < 80; i++ {
		p.sample()
	}
	return p
}

func (p *panel) sample() {
	next := func(h []float64, base, jitter float64) []float64 {
		v := h[len(h)-1]
		v += (base-v)*.25 + (rand.Float64()-.5)*jitter
		if rand.Float64() < .06 {
			v += .35 * rand.Float64()
		}
		h = append(h, math.Max(.02, math.Min(.97, v)))
		if len(h) > 120 {
			h = h[1:]
		}
		return h
	}
	p.cpu = next(p.cpu, p.baseCPU, .18)
	p.mem = next(p.mem, p.baseMem, .02)
}

func (p panel) sorted() []signal {
	s := append([]signal(nil), p.signals...)
	sort.SliceStable(s, func(a, b int) bool { return s[a].kind < s[b].kind })
	return s
}

func (p panel) count(pane int) int {
	switch pane {
	case paneFwd:
		return len(p.fwds)
	case paneInbox:
		return len(p.inbox)
	case paneAgents:
		return len(p.agents)
	case paneSettings:
		return 2
	}
	return 0
}

func (p *panel) clamp() {
	for pane := paneFwd; pane <= paneSettings; pane++ {
		if n := p.count(pane); p.cur[pane] >= n {
			p.cur[pane] = max(0, n-1)
		}
	}
}

func (m model) viewPanel() string {
	W, H := m.w, m.h
	p := m.p
	pc := projColor(p.ws.project)
	stt, sst := stateLong(p.ws)
	head := bar(W, cBar,
		[]seg{P(pill("yoby", cBrand, cDark)), S(" ", sText), P(pill(p.ws.name, pc, cDark)),
			S("  "+p.ws.project+" · "+p.ws.target+" · "+p.ws.identity, sSub)},
		[]seg{S(stt+"  ", sst)})
	out := []string{head}
	if len(p.signals) > 0 {
		out = append(out, p.banner(W))
	}
	avail := H - len(out) - 1
	lw := W / 2
	rw := W - lw
	running := p.ws.st == running

	resH := 9
	fwdH := max(5, len(p.fwds)+4)
	inH := avail - resH - fwdH
	setH := 4
	agH := len(p.agents) + 2
	actH := avail - setH - agH

	bc := func(pane int) (lipgloss.Color, lipgloss.Color) {
		if p.focus == pane {
			return cBrand, cBrand
		}
		return cBorder, cSub
	}
	off := func(iw, ih int) []string {
		return centered(iw, ih, sMuted.Render("contenedor apagado"), "", sMuted.Render("o lo arranca"))
	}

	var res, fw, in, ag []string
	if running {
		res, fw, in, ag = p.resLines(lw-2), p.fwdLines(lw-2), p.inboxLines(rw-2), p.agentLines(rw-2)
	} else {
		res, fw, in, ag = off(lw-2, resH-2), off(lw-2, fwdH-2), off(lw-2, inH-2), off(rw-2, agH-2)
	}
	b2, t2 := bc(paneFwd)
	b3, t3 := bc(paneInbox)
	b4, t4 := bc(paneAgents)
	b5, t5 := bc(paneSettings)
	leftCol := lipgloss.JoinVertical(lipgloss.Left,
		box("¹ recursos", "cada 1 s", res, lw, resH, cBorder, cSub),
		box("² reenvíos", fmt.Sprintf("%d", len(p.fwds)), fw, lw, fwdH, b2, t2),
		box("³ inbox", fmt.Sprintf("%d archivos", len(p.inbox)), in, lw, inH, b3, t3))
	rightCol := lipgloss.JoinVertical(lipgloss.Left,
		box("actividad", "hoy", p.activityLines(rw-2), rw, actH, cBorder, cSub),
		box("⁴ agentes", "", ag, rw, agH, b4, t4),
		box("⁵ ajustes", "", p.settingLines(rw-2), rw, setH, b5, t5))
	out = append(out, lipgloss.JoinHorizontal(lipgloss.Top, leftCol, rightCol), m.statusPanel(W))
	return strings.Join(out, "\n")
}

func (p panel) banner(W int) string {
	s := p.sorted()
	top := s[0]
	bg := cWarn
	if top.kind != sigAgent {
		bg = cDanger
	}
	label := map[sigKind]string{sigProd: "▲ TÚNEL A PRODUCCIÓN", sigAgent: "! AGENTE ESPERANDO", sigTask: "✗ TAREA FALLIDA"}[top.kind]
	st := lipgloss.NewStyle().Foreground(cDark)
	var right []seg
	if len(s) > 1 {
		right = append(right, S(fmt.Sprintf("+%d más   ", len(s)-1), st))
	}
	right = append(right, S("i", st.Bold(true)), S(" ir  ", st))
	return bar(W, bg, []seg{S(" "+label+"  ", st.Bold(true)), S(top.where, st)}, right)
}

func (p panel) activityLines(iw int) []string {
	var lines []string
	for _, e := range p.activity {
		lines = append(lines, " "+sMuted.Render(e.at+"  ")+e.st.Render("│ ")+sText.Render(e.text))
	}
	return lines
}

func (p panel) sel(pane, i int) bool { return p.focus == pane && p.cur[pane] == i }

func (p panel) resLines(iw int) []string {
	cells := max(6, iw-20)
	cpu, mem := p.cpu[len(p.cpu)-1], p.mem[len(p.mem)-1]
	lines := []string{" " + sSub.Render(fit("cpu", 7)) + meter(cpu, cells) + sText.Render(fmt.Sprintf(" %5.0f%%", cpu*100))}
	for _, g := range graph(p.cpu, cells, 3) {
		lines = append(lines, " "+fit("", 7)+g)
	}
	return append(lines,
		" "+sSub.Render(fit("mem", 7))+meter(mem, cells)+sText.Render(fmt.Sprintf(" %.1f/8G", mem*8)),
		" "+sSub.Render(fit("disco", 7))+sText.Render("3.4 GiB")+sMuted.Render(" en el workspace"),
		" "+sSub.Render(fit("zellij", 7))+sText.Render("2 sesiones")+sMuted.Render(" · 1 cliente"))
}

func (p panel) fwdLines(iw int) []string {
	lines := []string{paint(iw, "", S("  "+fit("PUERTO", 9)+fit("EN EL HOST", 19)+"ESTADO", sMuted.Bold(true)))}
	if len(p.fwds) == 0 {
		return append(lines, "", paint(iw, "", S("  sin reenvíos · f agrega uno", sMuted)))
	}
	for i, f := range p.fwds {
		st := S("● activo", sOK)
		if f.note != "" {
			st = S("! "+f.note, sWarn)
		}
		nameSt := sText
		if p.sel(paneFwd, i) {
			nameSt = sBold
		}
		lines = append(lines, row(iw, p.sel(paneFwd, i),
			S(" "+fit(strconv.Itoa(f.remote), 6), nameSt), S("→  ", sMuted),
			S(fit(fmt.Sprintf("localhost:%d", f.local), 19), sText), st))
	}
	return lines
}

func (p panel) inboxLines(iw int) []string {
	if len(p.inbox) == 0 {
		return []string{"", paint(iw, "", S("  vacío", sMuted))}
	}
	var lines []string
	for i, f := range p.inbox {
		nameSt := sText
		if p.sel(paneInbox, i) {
			nameSt = sBold
		}
		lines = append(lines, row(iw, p.sel(paneInbox, i),
			S(" "+fit(f.name, max(8, iw-24)), nameSt), S(fit(f.size, 9), sSub), S(f.age, sMuted)))
	}
	return lines
}

func (p panel) agentLines(iw int) []string {
	var lines []string
	for i, a := range p.agents {
		st := S("✓ al día", sOK)
		if a.update != "" {
			st = S("↑ "+a.update+" disponible", sBrand)
		}
		nameSt := sText
		if p.sel(paneAgents, i) {
			nameSt = sBold
		}
		lines = append(lines, row(iw, p.sel(paneAgents, i),
			S(" "+fit(a.name, 10), nameSt), S(fit(a.version, 10), sSub), st))
	}
	return lines
}

func (p panel) settingLines(iw int) []string {
	origin := "por defecto"
	if p.openInWS {
		origin = "este workspace"
	}
	return []string{
		row(iw, p.sel(paneSettings, 0), S(" "+fit("view abre en", 15), sSub), S(fit(openInVals[p.openIn], 14), sBrand.Bold(true)), S(origin, sMuted)),
		row(iw, p.sel(paneSettings, 1), S(" "+fit("descargas", 15), sSub), S(fit(p.downloads, 14), sBrand.Bold(true)), S("local.toml", sMuted)),
	}
}

func (m model) statusPanel(W int) string {
	p := m.p
	switch p.mode {
	case 1:
		return bar(W, cBar, []seg{P(pill("REENVIAR", cInfo, cDark)), S("  puerto[:local]  ", sMuted),
			S(p.input, sText), S("█", sBrand)}, []seg{S("⏎ reenviar  esc cancelar ", sMuted)})
	case 2:
		return statusBar(W, "LIMPIAR", cDanger, [][2]string{{"s", fmt.Sprintf("borrar los %d archivos", len(p.inbox))}, {"n", "cancelar"}}, p.flash)
	}
	var h [][2]string
	if p.ws.st == running {
		switch p.focus {
		case paneFwd:
			h = append(h, [2]string{"f", "reenviar"}, [2]string{"x", "quitar"})
		case paneInbox:
			h = append(h, [2]string{"⏎", "ver"}, [2]string{"c", "limpiar"})
		case paneAgents:
			h = append(h, [2]string{"u", "actualizar"})
		}
	}
	if p.focus == paneSettings {
		h = append(h, [2]string{"⏎", "cambiar"})
	}
	h = append(h, [2]string{"tab", "panel"})
	if p.ws.st == running {
		h = append(h, [2]string{"s", "apagar"})
	} else {
		h = append(h, [2]string{"o", "arrancar"})
	}
	h = append(h, [2]string{"esc", "volver"}, [2]string{"z", "señal (prueba)"}, [2]string{"q", "salir"})
	return statusBar(W, "NORMAL", cBrand, h, p.flash)
}

func (m model) keyPanel(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := &m.p
	switch p.mode {
	case 1:
		switch k.String() {
		case "esc":
			p.mode, p.input = 0, ""
		case "enter":
			p.addForward()
		case "backspace":
			p.input = dropLast(p.input)
		default:
			if k.Type == tea.KeyRunes {
				p.input += string(k.Runes)
			}
		}
		return m, nil
	case 2:
		switch k.String() {
		case "s", "y":
			n := len(p.inbox)
			p.inbox, p.mode = nil, 0
			p.flash = flash{fmt.Sprintf("inbox limpio: %d archivos borrados", n), sOK}
			p.clamp()
		case "n", "esc":
			p.mode, p.flash = 0, flash{"no se borró nada", sMuted}
		}
		return m, nil
	}

	p.flash = flash{}
	pane, i := p.focus, p.cur[p.focus]
	run := p.ws.st == running
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "esc":
		m.scr = scrManager
		m.flash = flash{"prueba: en yoby, esc volvería al tab anterior de la ventana", sMuted}
	case "tab":
		p.focus = paneFwd + (p.focus-paneFwd+1)%4
	case "shift+tab":
		p.focus = paneFwd + (p.focus-paneFwd+3)%4
	case "2", "3", "4", "5":
		p.focus = int(k.String()[0] - '0')
	case "j", "down":
		if p.cur[pane] < p.count(pane)-1 {
			p.cur[pane]++
		}
	case "k", "up":
		if p.cur[pane] > 0 {
			p.cur[pane]--
		}
	case "z":
		p.sigStep = (p.sigStep + 1) % 4
		all := []signal{{sigAgent, "claude · lane principal · hace 3 min"}, {sigTask, "test · lane principal · ahora"},
			{sigProd, "srv-prod:5432 → localhost:15432"}}
		p.signals = all[:p.sigStep]
		if len(p.signals) == 0 {
			p.flash = flash{"prueba: el tab de kitty vuelve a su color", sMuted}
		} else {
			color := "amarillo"
			if p.sorted()[0].kind != sigAgent {
				color = "rojo"
			}
			p.flash = flash{"prueba: el tab de kitty se pinta de " + color, sMuted}
		}
	case "i":
		if len(p.signals) > 0 {
			p.flash = flash{"prueba: saltaría al tab de la lane principal", sMuted}
		}
	case "f":
		if run {
			p.focus, p.mode, p.input = paneFwd, 1, ""
		}
	case "s":
		if run {
			p.ws.st, p.ws.since = stopped, "ahora"
			m.setState(p.ws.name, stopped)
			p.flash = flash{"apagado: se cerraron sus sesiones; sus datos no cambian", sOK}
		}
	case "o":
		if !run {
			p.ws.st, p.ws.since = running, "ahora"
			m.setState(p.ws.name, running)
			p.flash = flash{"arrancado · yoby open " + p.ws.name, sOK}
		}
	case "x":
		if run && pane == paneFwd && len(p.fwds) > 0 {
			f := p.fwds[i]
			p.fwds = append(p.fwds[:i:i], p.fwds[i+1:]...)
			p.flash = flash{fmt.Sprintf("dejó de reenviar el %d", f.remote), sOK}
			p.clamp()
		}
	case "c":
		if run && len(p.inbox) > 0 {
			p.mode = 2
		}
	case "u":
		if run && pane == paneAgents && p.agents[i].update != "" {
			a := &p.agents[i]
			p.flash = flash{"yoby agent upgrade " + a.name + ": " + a.version + " → " + a.update, sOK}
			a.version, a.update = a.update, ""
		}
	case "enter":
		switch {
		case run && pane == paneInbox && len(p.inbox) > 0:
			p.flash = flash{"prueba: yoby view /workspace/inbox/" + p.inbox[i].name, sMuted}
		case pane == paneSettings && i == 0:
			if !p.openInWS {
				p.openInWS, p.openIn = true, 1
			} else if p.openIn == len(openInVals)-1 {
				p.openInWS, p.openIn = false, 0
			} else {
				p.openIn++
			}
			v := "inherit"
			if p.openInWS {
				v = openInVals[p.openIn]
			}
			p.flash = flash{"yoby workspace settings " + p.ws.name + " --open-in " + v, sMuted}
		case pane == paneSettings:
			p.flash = flash{"prueba: pediría la carpeta", sMuted}
		}
	}
	return m, nil
}

func (m *model) setState(name string, s state) {
	if i := m.find(name); i >= 0 {
		m.wss[i].st, m.wss[i].since = s, "ahora"
	}
}

func (p *panel) addForward() {
	parts := strings.SplitN(p.input, ":", 2)
	remote, err := strconv.Atoi(parts[0])
	local := remote
	if err == nil && len(parts) == 2 {
		local, err = strconv.Atoi(parts[1])
	}
	p.mode, p.input = 0, ""
	if err != nil || remote <= 0 || remote > 65535 || local <= 0 || local > 65535 {
		p.flash = flash{"puerto no válido: usa 8080 o 8080:9090", sDanger}
		return
	}
	for _, f := range p.fwds {
		if f.remote == remote {
			p.flash = flash{fmt.Sprintf("ya se reenvía el %d", remote), sWarn}
			return
		}
	}
	note := ""
	if local == 8080 && len(parts) == 1 {
		local, note = 18080, "8080 ocupado en el host"
	}
	p.fwds = append(p.fwds, fwd{remote, local, note})
	p.cur[paneFwd] = len(p.fwds) - 1
	p.flash = flash{fmt.Sprintf("reenviando %d → localhost:%d", remote, local), sOK}
}

func dropLast(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

// ---------------------------------------------------------------------------

func main() {
	m := model{wss: sampleWorkspaces()}
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	switch arg {
	case "panel":
		m.p = newPanel(m.wss[0])
		m.scr = scrPanel
	case "vacio":
		m.wss = nil
	case "dump":
		dump(m, os.Args[2:])
		return
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// dump imprime una pantalla con color, sin terminal: dump <pantalla> [ancho alto].
func dump(m model, args []string) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	m.w, m.h = 120, 34
	if len(args) >= 3 {
		m.w, _ = strconv.Atoi(args[1])
		m.h, _ = strconv.Atoi(args[2])
	}
	which := "manager"
	if len(args) > 0 {
		which = args[0]
	}
	switch which {
	case "crear":
		m.cf = m.newForm()
		m.scr = scrCreate
	case "borrar":
		m.cursor, m.mode, m.confirmIdx = 3, modeConfirm, 3
		m.input = "api-pa"
	case "caido":
		m.cursor = 5
	case "panel":
		m.p = newPanel(m.wss[0])
		m.scr = scrPanel
	case "panel-prod":
		m.p = newPanel(m.wss[0])
		m.p.signals = append(m.p.signals, signal{sigProd, "srv-prod:5432 → localhost:15432"})
		m.p.focus = paneInbox
		m.scr = scrPanel
	case "vacio":
		m.wss = nil
	}
	fmt.Print(m.View())
}
