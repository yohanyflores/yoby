// Prueba desechable (v1, rechazada): cómo podrían verse el manager y el panel de
// un workspace de yoby. Datos falsos, ninguna llamada real. Se guarda como
// ejemplo de lo que no queremos; ver docs/exploraciones/tui/README.md.
//
//	go run .          el manager
//	go run . panel    el panel de yoby-main
//	go run . vacio    el manager sin workspaces
//	go run . dump     imprime las pantallas sin terminal (para revisar)
package main

import (
	"fmt"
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
// Tema: solo los 16 colores ANSI de la terminal, con roles. Ningún hex.

var (
	sBold   = lipgloss.NewStyle().Bold(true)
	sMuted  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	sAccent = lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
	sOK     = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	sWarn   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	sDanger = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	sPlain  = lipgloss.NewStyle()
)

// Glifos permitidos: ● ○ ✗ ? ! ▲ ▸ ✓ • → ·

// ---------------------------------------------------------------------------
// Datos falsos con la forma de lo que dan los comandos.

type state int

const (
	running state = iota
	stopped
	failed
	unknown
	stopping
)

type workspace struct {
	name, project, target, identity, branch, path string
	st                                            state
	note                                          string // aviso del comando
	risk                                          string // trabajo en riesgo al borrar
	ignored                                       int    // entradas ignoradas por Git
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
	{id: "vps-1", err: "no responde: ssh: connect to host vps-1 port 22: Connection timed out"},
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
		{name: "yoby-main", project: "yoby", target: "local", identity: "personal", branch: "main", path: "~/.local/share/yoby/workspaces/yoby-main", st: running, ignored: 2},
		{name: "yoby-tui", project: "yoby", target: "local", identity: "personal", branch: "tui", path: "~/.local/share/yoby/workspaces/yoby-tui", st: stopped, ignored: 1},
		{name: "notas", project: "notas", target: "local", identity: "personal", branch: "main", path: "~/.local/share/yoby/workspaces/notas", st: running},
		{name: "api-pagos", project: "pagos", target: "srv-casa", identity: "trabajo", branch: "develop", path: "/srv/yoby/workspaces/api-pagos", st: running, risk: "2 commits sin subir en pagos-api y 1 stash", ignored: 3},
		{name: "web-landing", project: "landing", target: "srv-casa", identity: "trabajo", branch: "main", path: "/srv/yoby/workspaces/web-landing", st: failed, note: "el contenedor terminó (exit 137)"},
		{name: "infra", project: "infra", target: "vps-1", identity: "trabajo", branch: "main", path: "/opt/yoby/workspaces/infra", st: unknown},
	}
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
	help       bool

	cf   createForm
	prog progress
	p    panel
}

type stopDoneMsg struct{ name string }
type stepMsg struct{}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case stopDoneMsg:
		if i := m.find(msg.name); i >= 0 {
			m.wss[i].st = stopped
		}
		if m.scr == scrManager {
			m.flash = flash{msg.name + " apagado. Sus datos no cambian; enter lo vuelve a abrir.", sPlain}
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
	switch m.scr {
	case scrCreate:
		return m.viewCreate()
	case scrProgress:
		return m.viewProgress()
	case scrPanel:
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

// ---------------------------------------------------------------------------
// Manager

func (m model) visible() []int {
	var out []int
	for _, t := range targets {
		for i, w := range m.wss {
			if w.target != t.id {
				continue
			}
			if m.filter != "" && !strings.Contains(w.name+" "+w.project, m.filter) {
				continue
			}
			out = append(out, i)
		}
	}
	return out
}

func stateText(s state) string {
	switch s {
	case running:
		return sOK.Render(pad("● corriendo", 14))
	case stopped:
		return sMuted.Render(pad("○ apagado", 14))
	case failed:
		return sDanger.Render(pad("✗ falló", 14))
	case stopping:
		return sMuted.Render(pad("○ apagando…", 14))
	}
	return sWarn.Render(pad("? desconocido", 14))
}

func (m model) viewManager() string {
	vis := m.visible()
	sel := -1
	if len(vis) > 0 {
		sel = vis[m.cursor]
	}
	left := sBold.Render("yoby") + "  " + sMuted.Render("workspaces")
	right := sMuted.Render(fmt.Sprintf("%d workspaces · %d targets", len(m.wss), len(targets)))
	lines := []string{spread(left, right, m.w), ""}

	if len(m.wss) == 0 {
		lines = append(lines,
			"  No hay workspaces.",
			"  "+sBold.Render("n")+" crea uno"+sMuted.Render(fmt.Sprintf(" · el catálogo tiene %d proyectos", len(projects))))
		return frame(lines, m.footerManager(), m.w, m.h)
	}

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
		head := "  " + sBold.Render(t.id) + "  " + sMuted.Render(t.addr)
		if t.err != "" {
			head = "  " + sBold.Render(t.id) + "  " + sWarn.Render(t.err)
		}
		lines = append(lines, head)
		for _, i := range rows {
			lines = append(lines, m.row(i, i == sel))
		}
		lines = append(lines, "")
	}
	if len(vis) == 0 {
		lines = append(lines, "  "+sMuted.Render("nada coincide con «"+m.filter+"»"), "")
	}
	if sel >= 0 {
		w := m.wss[sel]
		lines = append(lines, "  "+sMuted.Render(w.path+" · rama "+w.branch))
	}
	return frame(lines, m.footerManager(), m.w, m.h)
}

func (m model) row(i int, sel bool) string {
	w := m.wss[i]
	mark, name := "  ", pad(w.name, 16)
	if sel {
		mark, name = sAccent.Render("▸ "), sBold.Render(name)
	}
	return "  " + mark + name + sMuted.Render(pad(w.project, 10)+pad(w.identity, 11)) + stateText(w.st) + sMuted.Render(w.note)
}

func (m model) footerManager() []string {
	var f []string
	if m.flash.text != "" {
		f = append(f, "  "+m.flash.st.Render(m.flash.text))
	}
	switch m.mode {
	case modeFilter:
		f = append(f, "  "+sAccent.Render("/")+" "+m.filter+"█", keys("enter", "listo", "esc", "quitar filtro"))
		return f
	case modeConfirm:
		w := m.wss[m.confirmIdx]
		ign := fmt.Sprintf("lo ignorado por Git (%d entradas) se borra", w.ignored)
		if w.risk == "" {
			f = append(f, "  "+sDanger.Render("borrar "+w.name)+": los repositorios están a salvo; "+ign+".",
				"  ¿Borrar? "+sBold.Render("s")+"/"+sBold.Render("n"))
		} else {
			f = append(f, "  "+sDanger.Render("borrar "+w.name)+": "+w.risk+"; "+ign+".",
				"  escribe "+sBold.Render(w.name)+" para confirmar: "+m.input+"█",
				keys("enter", "confirmar", "esc", "cancelar"))
		}
		return f
	}
	f = append(f, keysW(m.w, "enter", "abrir", "a", "adjuntar", "n", "nuevo", "s", "apagar", "d", "borrar", "/", "filtrar", "?", "más", "q", "salir")...)
	if m.help {
		f = append(f, keys("j/k", "mover", "g/G", "inicio/fin", "r", "refrescar"),
			"  "+sMuted.Render("prueba: enter muestra el panel del workspace; esc vuelve aquí"))
	}
	return f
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
	case "?":
		m.help = !m.help
	case "r":
		m.flash = flash{"lista actualizada (prueba: datos fijos)", sMuted}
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
		note := "(prueba) este sería el tab de control de la ventana de " + cur.name
		if cur.st != running {
			note = "(prueba) yoby open arrancó " + cur.name + "; este sería el tab de control de su ventana"
		}
		cur.st, cur.note = running, ""
		m.p = newPanel(*cur)
		m.p.flash = flash{note, sMuted}
		m.scr = scrPanel
	case "a":
		if cur != nil {
			m.flash = flash{"(prueba) saldría de aquí y correría yoby attach " + cur.name + " en esta terminal", sMuted}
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
			m.flash = flash{cur.target + " no responde: no se puede apagar " + cur.name, sWarn}
		default:
			m.flash = flash{cur.name + " ya está apagado", sMuted}
		}
	case "d":
		if cur == nil {
			break
		}
		if cur.st == unknown {
			m.flash = flash{cur.target + " no responde: no se puede revisar si " + cur.name + " tiene trabajo en riesgo", sWarn}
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
	m.flash = flash{name + " borrado", sPlain}
	if n := len(m.visible()); m.cursor >= n {
		m.cursor = max(0, n-1)
	}
	return m
}

// ---------------------------------------------------------------------------
// Crear un workspace

type createForm struct {
	field            int // 0 proyecto, 1 target, 2 identidad, 3 rama, 4 nombre
	proj, tgt, ident int
	branch, name     string
	nameEdited       bool
	err              string
}

func (m model) newForm() createForm {
	f := createForm{}
	f.name = m.defaultName(projects[0].id)
	return f
}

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

func (m model) viewCreate() string {
	f := m.cf
	p := projects[f.proj]
	lines := []string{"  " + sBold.Render("yoby") + "  " + sMuted.Render("nuevo workspace"), ""}

	label := func(i int, s string) string {
		if f.field == i {
			return "  " + sAccent.Render("▸ ") + sBold.Render(pad(s, 11))
		}
		return "    " + pad(s, 11)
	}
	choices := func(opts []string, sel int, extra map[int]string) string {
		var out []string
		for i, o := range opts {
			t := o
			if e, ok := extra[i]; ok {
				t += " " + e
			}
			if i == sel {
				out = append(out, sBold.Render(t))
			} else {
				out = append(out, sMuted.Render(t))
			}
		}
		return strings.Join(out, "   ")
	}

	var pids, tids []string
	for _, x := range projects {
		pids = append(pids, x.id)
	}
	for _, x := range targets {
		tids = append(tids, x.id)
	}
	lines = append(lines, label(0, "proyecto")+choices(pids, f.proj, nil))
	lines = append(lines, label(1, "target")+choices(tids, f.tgt, map[int]string{0: "(por defecto)", 2: "(no responde)"}))
	if len(p.idents) == 1 {
		lines = append(lines, label(2, "identidad")+p.idents[0]+sMuted.Render("   la única que permite "+p.id))
	} else {
		lines = append(lines, label(2, "identidad")+choices(p.idents, f.ident, nil))
	}
	br := f.branch
	if br == "" && f.field != 3 {
		br = sMuted.Render("la rama por defecto de " + p.repo)
	} else if f.field == 3 {
		br += "█"
	}
	lines = append(lines, label(3, "rama")+br)
	nm := f.name
	if f.field == 4 {
		nm += "█"
	}
	lines = append(lines, label(4, "nombre")+nm, "")
	lines = append(lines, "  "+sMuted.Render("$ "+f.command()))
	if f.err != "" {
		lines = append(lines, "", "  "+sDanger.Render(f.err))
	}

	var foot []string
	if f.field <= 2 {
		foot = append(foot, keys("←/→", "elegir", "tab", "siguiente", "enter", "crear", "esc", "cancelar"))
	} else {
		foot = append(foot, keys("escribe", "", "tab", "siguiente", "enter", "crear", "esc", "cancelar"))
	}
	return frame(lines, foot, m.w, m.h)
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
	if f.field >= 3 { // campos de texto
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
		f.err = "el nombre solo admite minúsculas, dígitos y guiones"
	case m.find(f.name) >= 0:
		f.err = "ya existe un workspace " + f.name
	}
	if f.err != "" {
		return m, nil
	}
	p := projects[f.proj]
	m.prog = progress{
		ws: workspace{name: f.name, project: p.id, target: t.id, identity: p.idents[f.ident], branch: f.branch,
			path: "~/.local/share/yoby/workspaces/" + f.name, st: stopped},
		// Pasos inventados para la prueba: los reales saldrían del progreso del comando.
		steps: []string{
			"registrar " + f.name + " en el catálogo",
			"preparar su carpeta en " + t.id,
			"clonar " + p.repo,
			"traer la imagen de la experiencia (canal estable)",
			"aplicar las capas de mise",
		},
	}
	if m.prog.ws.branch == "" {
		m.prog.ws.branch = "main"
	}
	m.scr = scrProgress
	return m, stepTick()
}

// ---------------------------------------------------------------------------
// Progreso de la creación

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

func (m model) viewProgress() string {
	pr := m.prog
	lines := []string{"  " + sBold.Render("yoby") + "  " + sMuted.Render("creando "+pr.ws.name+" en "+pr.ws.target), ""}
	for i, s := range pr.steps {
		switch {
		case i < pr.done:
			lines = append(lines, "  "+sOK.Render("✓")+" "+s)
		case i == pr.done:
			lines = append(lines, "  "+sAccent.Render("•")+" "+s+"…")
		default:
			lines = append(lines, "    "+sMuted.Render(s))
		}
	}
	var foot []string
	if pr.done >= len(pr.steps) {
		lines = append(lines, "", "  "+pr.ws.name+" está listo.")
		foot = append(foot, keys("enter", "abrir", "esc", "volver a la lista"))
	} else {
		foot = append(foot, keys("ctrl+c", "cortar (queda recuperable)"))
	}
	return frame(lines, foot, m.w, m.h)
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
		m.wss[i].st = running
		m.p = newPanel(m.wss[i])
		m.p.flash = flash{"(prueba) yoby open arrancó " + m.wss[i].name + "; este sería el tab de control de su ventana", sMuted}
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

type panel struct {
	ws        workspace
	signals   []signal
	fwds      []fwd
	inbox     []file
	agents    []agent
	openIn    int
	openInWS  bool
	downloads string

	cursor int
	mode   int // 0 normal, 1 agregando reenvío, 2 confirmar limpiar inbox
	input  string
	flash  flash
	help   bool
}

func newPanel(w workspace) panel {
	p := panel{
		ws:        w,
		fwds:      []fwd{{remote: 5173, local: 5173}},
		inbox:     []file{{"captura-error.png", "1.1 MB", "hace 2 h"}, {"query.sql", "212 B", "hace 5 min"}},
		agents:    []agent{{"claude", "2.1.4", ""}, {"codex", "0.98.0", "0.99.1"}},
		downloads: "~/Descargas",
	}
	if w.name == "yoby-main" {
		p.signals = []signal{{sigAgent, "claude · lane principal · hace 3 min"}}
	}
	return p
}

type item struct {
	sec string
	i   int
}

func (p panel) items() []item {
	var out []item
	for i := range p.sorted() {
		out = append(out, item{"sig", i})
	}
	if p.ws.st == running {
		for i := range p.fwds {
			out = append(out, item{"fwd", i})
		}
		for i := range p.inbox {
			out = append(out, item{"inbox", i})
		}
		for i := range p.agents {
			out = append(out, item{"agent", i})
		}
	}
	out = append(out, item{"set", 0}, item{"set", 1})
	return out
}

func (p panel) sorted() []signal {
	s := append([]signal(nil), p.signals...)
	sort.SliceStable(s, func(a, b int) bool { return s[a].kind < s[b].kind })
	return s
}

func (p panel) current() item {
	it := p.items()
	if p.cursor < len(it) {
		return it[p.cursor]
	}
	return item{}
}

func sigText(k sigKind) string {
	switch k {
	case sigProd:
		return sDanger.Render(pad("▲ túnel a producción abierto", 30))
	case sigAgent:
		return sWarn.Render(pad("! agente esperando", 30))
	}
	return sDanger.Render(pad("✗ tarea fallida", 30))
}

func (m model) viewPanel() string {
	p := m.p
	cur := p.current()
	selRow := func(it item, text string) string {
		if it == cur {
			return "  " + sAccent.Render("▸ ") + text
		}
		return "    " + text
	}
	section := func(title, summary string) string {
		return "  " + sBold.Render(title) + "  " + sMuted.Render(summary)
	}

	left := sBold.Render(p.ws.name) + "  " + sMuted.Render(p.ws.project+" · "+p.ws.target+" · "+p.ws.identity)
	lines := []string{spread(left, strings.TrimRight(stateText(p.ws.st), " "), m.w), ""}

	sigs := p.sorted()
	if len(sigs) == 0 {
		lines = append(lines, "    "+sMuted.Render("nada pendiente"))
	}
	for i, s := range sigs {
		lines = append(lines, selRow(item{"sig", i}, sigText(s.kind)+sMuted.Render(s.where)))
	}
	lines = append(lines, "")

	if p.ws.st != running {
		lines = append(lines, "    El contenedor está apagado. "+sBold.Render("o")+sMuted.Render(" lo arranca (yoby open)."), "")
	} else {
		lines = append(lines, section("reenvíos", ""))
		if len(p.fwds) == 0 {
			lines = append(lines, "    "+sMuted.Render("ninguno"))
		}
		for i, f := range p.fwds {
			t := fmt.Sprintf("%5d → localhost:%-6d", f.remote, f.local)
			lines = append(lines, selRow(item{"fwd", i}, t+sMuted.Render(f.note)))
		}
		lines = append(lines, "")

		sum := fmt.Sprintf("%d archivos", len(p.inbox))
		if len(p.inbox) == 0 {
			sum = "vacío"
		}
		lines = append(lines, section("inbox", sum))
		for i, f := range p.inbox {
			lines = append(lines, selRow(item{"inbox", i}, pad(f.name, 24)+sMuted.Render(pad(f.size, 9)+f.age)))
		}
		lines = append(lines, "")

		lines = append(lines, section("agentes", ""))
		for i, a := range p.agents {
			up := ""
			if a.update != "" {
				up = sAccent.Render(a.update + " disponible")
			}
			lines = append(lines, selRow(item{"agent", i}, pad(a.name, 10)+sMuted.Render(pad(a.version, 10))+up))
		}
		lines = append(lines, "")
	}

	lines = append(lines, section("ajustes", ""))
	origin := "por defecto"
	if p.openInWS {
		origin = "este workspace"
	}
	lines = append(lines, selRow(item{"set", 0}, pad("view abre en", 15)+pad(openInVals[p.openIn], 14)+sMuted.Render(origin)))
	lines = append(lines, selRow(item{"set", 1}, pad("descargas", 15)+pad(p.downloads, 14)+sMuted.Render("local.toml")))

	return frame(lines, m.footerPanel(), m.w, m.h)
}

func (m model) footerPanel() []string {
	p := m.p
	var f []string
	if p.flash.text != "" {
		f = append(f, "  "+p.flash.st.Render(p.flash.text))
	}
	switch p.mode {
	case 1:
		return append(f, "  reenviar "+sMuted.Render("puerto[:local]")+" "+p.input+"█", keys("enter", "reenviar", "esc", "cancelar"))
	case 2:
		return append(f, fmt.Sprintf("  ¿Borrar los %d archivos del inbox? ", len(p.inbox))+sBold.Render("s")+"/"+sBold.Render("n"))
	}
	var ctx []string
	switch c := p.current(); c.sec {
	case "sig":
		ctx = []string{"enter", "ir"}
	case "fwd":
		ctx = []string{"x", "dejar de reenviar"}
	case "inbox":
		ctx = []string{"enter", "ver", "c", "limpiar inbox"}
	case "agent":
		if p.agents[c.i].update != "" {
			ctx = []string{"u", "actualizar"}
		}
	case "set":
		ctx = []string{"enter", "cambiar"}
	}
	gen := []string{"f", "reenviar puerto", "s", "apagar"}
	if p.ws.st != running {
		gen = []string{"o", "arrancar"}
	}
	all := append(append(append([]string{}, ctx...), gen...), "esc", "volver", "?", "más")
	f = append(f, keysW(m.w, all...)...)
	if p.help {
		f = append(f, keys("j/k", "mover", "q", "salir"),
			"  "+sMuted.Render("prueba: 1 agente esperando  2 tarea fallida  3 túnel a producción  0 sin señales"))
	}
	return f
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
			p.flash = flash{fmt.Sprintf("inbox limpio: %d archivos borrados · yoby inbox clean %s", n, p.ws.name), sPlain}
			p.clamp()
		case "n", "esc":
			p.mode, p.flash = 0, flash{"no se borró nada", sMuted}
		}
		return m, nil
	}

	p.flash = flash{}
	cur := p.current()
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "esc":
		m.scr = scrManager
		m.flash = flash{"(prueba) en yoby, esc volvería al tab anterior de la ventana", sMuted}
	case "?":
		p.help = !p.help
	case "j", "down":
		if p.cursor < len(p.items())-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "1", "2", "3":
		kind := map[string]sigKind{"1": sigAgent, "2": sigTask, "3": sigProd}[k.String()]
		where := map[sigKind]string{sigAgent: "claude · lane principal · ahora", sigTask: "test · lane principal · ahora", sigProd: "srv-prod:5432 → localhost:15432"}[kind]
		p.signals = append(p.signals, signal{kind, where})
		color := "amarillo"
		if p.sorted()[0].kind != sigAgent {
			color = "rojo"
		}
		p.flash = flash{"(prueba) el tab de kitty se pintaría de " + color + " y sonaría la campana", sMuted}
	case "0":
		p.signals = nil
		p.clamp()
		p.flash = flash{"(prueba) el tab de kitty volvería a su color", sMuted}
	case "f":
		if p.ws.st == running {
			p.mode, p.input = 1, ""
		}
	case "s":
		if p.ws.st == running {
			p.ws.st = stopped
			m.setState(p.ws.name, stopped)
			p.flash = flash{"apagado: se cerraron sus sesiones; sus datos no cambian", sPlain}
			p.clamp()
		}
	case "o":
		if p.ws.st != running {
			p.ws.st = running
			m.setState(p.ws.name, running)
			p.flash = flash{"arrancado · yoby open " + p.ws.name, sPlain}
		}
	case "x":
		if cur.sec == "fwd" {
			f := p.fwds[cur.i]
			p.fwds = append(p.fwds[:cur.i:cur.i], p.fwds[cur.i+1:]...)
			p.flash = flash{fmt.Sprintf("dejó de reenviar el %d", f.remote), sPlain}
			p.clamp()
		}
	case "c":
		if p.ws.st == running && len(p.inbox) > 0 {
			p.mode = 2
		}
	case "u":
		if cur.sec == "agent" && p.agents[cur.i].update != "" {
			a := &p.agents[cur.i]
			p.flash = flash{"yoby agent upgrade " + a.name + ": " + a.version + " → " + a.update, sPlain}
			a.version, a.update = a.update, ""
		}
	case "enter":
		switch cur.sec {
		case "sig":
			p.flash = flash{"(prueba) saltaría al tab de la lane principal", sMuted}
		case "inbox":
			p.flash = flash{"(prueba) yoby view /workspace/inbox/" + p.inbox[cur.i].name + ": se abriría en el editor del workspace", sMuted}
		case "set":
			if cur.i == 0 {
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
			} else {
				p.flash = flash{"(prueba) pediría la carpeta, absoluta o con ~/", sMuted}
			}
		}
	}
	return m, nil
}

func (m *model) setState(name string, s state) {
	if i := m.find(name); i >= 0 {
		m.wss[i].st = s
	}
}

func (p *panel) clamp() {
	if n := len(p.items()); p.cursor >= n {
		p.cursor = max(0, n-1)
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
	if local == 8080 && len(parts) == 1 { // simula un puerto ocupado en el host
		local, note = 18080, "el 8080 del host estaba ocupado"
	}
	p.fwds = append(p.fwds, fwd{remote, local, note})
	p.flash = flash{fmt.Sprintf("reenviando %d → localhost:%d · yoby forward %d", remote, local, remote), sPlain}
}

// ---------------------------------------------------------------------------
// Utilidades de dibujo

func keys(pairs ...string) string { return strings.Join(keysW(1<<30, pairs...), "\n") }

// keysW reparte las teclas en tantas líneas como pida el ancho.
func keysW(w int, pairs ...string) []string {
	var lines []string
	line := "  "
	for i := 0; i+1 < len(pairs); i += 2 {
		t := sBold.Render(pairs[i])
		if pairs[i+1] != "" {
			t += " " + sMuted.Render(pairs[i+1])
		}
		if line != "  " && lipgloss.Width(line)+3+lipgloss.Width(t) > w {
			lines, line = append(lines, line), "  "
		}
		if line != "  " {
			line += "   "
		}
		line += t
	}
	return append(lines, line)
}

func pad(s string, n int) string {
	if r := n - lipgloss.Width(s); r > 0 {
		return s + strings.Repeat(" ", r)
	}
	return s + " "
}

func spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if gap < 2 {
		gap = 2
	}
	return "  " + left + strings.Repeat(" ", gap) + right
}

// frame pone el cuerpo arriba y el pie abajo, recortando al ancho.
func frame(body, foot []string, w, h int) string {
	avail := h - len(foot)
	if len(body) > avail {
		body = body[:max(0, avail)]
	}
	for len(body) < avail {
		body = append(body, "")
	}
	all := append(body, foot...)
	for i, l := range all {
		all[i] = ansi.Truncate(l, w, "…")
	}
	return strings.Join(all, "\n")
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
	m := model{w: 100, h: 30, wss: sampleWorkspaces()}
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
		dump(m)
		return
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func dump(m model) {
	lipgloss.SetColorProfile(termenv.ANSI)
	show := func(title string, v string) {
		fmt.Printf("===== %s =====\n%s\n", title, v)
	}
	for _, size := range [][2]int{{100, 26}, {80, 24}} {
		m.w, m.h = size[0], size[1]
		t := fmt.Sprintf(" %dx%d", size[0], size[1])
		m.scr = scrManager
		show("manager"+t, m.View())
		m.cf = m.newForm()
		m.scr = scrCreate
		show("crear"+t, m.View())
		m.p = newPanel(m.wss[0])
		m.scr = scrPanel
		show("panel"+t, m.View())
	}
}
