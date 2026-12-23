// Prueba desechable (v3): solo el manager, con el detalle acordado el
// 2026-12-23 y el ícono del proyecto. Usa Bubble Tea v2. Datos falsos, ninguna
// llamada real. Ver docs/exploraciones/tui/README.md.
//
//	go run .                             el manager
//	go run . v4                          variante centrada en workspaces
//	go run . v5                          manager con panel lateral
//	go run . dump <pantalla> [an al]     imprime una pantalla, sin terminal
package main

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// ---------------------------------------------------------------------------
// Tema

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
)

func pill(t string, bg color.Color) string {
	return lipgloss.NewStyle().Background(bg).Foreground(cDark).Bold(true).Render(" " + t + " ")
}

// ---------------------------------------------------------------------------
// Ícono del proyecto: el PNG se envía una vez con el protocolo de gráficos de
// kitty y se dibuja con celdas de texto que lo referencian por su color.

//go:embed iconos/*.png
var icons embed.FS

const iconW, iconH = 8, 4

// iconFiles son los íconos disponibles; el color del proyecto sale del suyo.
var (
	iconFiles  = []string{"yoby", "pagos", "landing", "infra", "notas", "facturas"}
	iconColors = []color.Color{cBrand, cInfo, lipgloss.Color("#CBA6F7"), lipgloss.Color("#94E2D5"), cWarn, lipgloss.Color("#89DCEB")}
)

type project struct {
	id     string
	icon   int
	label  string
	idents []string
	repos  []string // el primero es el principal
}

func (p project) color() color.Color {
	if p.icon < 1 {
		return cSub
	}
	return iconColors[p.icon-1]
}

func sampleProjects() []project {
	return []project{
		{"yoby", 1, "personal", []string{"personal"}, []string{"yohanyflores/yoby", "yohanyflores/yoby-docs"}},
		{"pagos", 2, "acme", []string{"trabajo"}, []string{"acme/pagos-api", "acme/pagos-sdk"}},
		{"facturas", 6, "acme", []string{"trabajo", "personal"}, []string{"acme/facturas"}},
		{"landing", 3, "acme", []string{"trabajo"}, []string{"acme/landing"}},
		{"infra", 4, "globex", []string{"trabajo"}, []string{"globex/infra"}},
		{"notas", 5, "personal", []string{"personal"}, []string{"yohanyflores/notas"}},
	}
}

func (m model) projectOf(id string) project {
	for _, p := range m.projects {
		if p.id == id {
			return p
		}
	}
	return project{id: id}
}

func graphics() bool {
	term := os.Getenv("TERM")
	return os.Getenv("ZELLIJ") == "" && (strings.Contains(term, "kitty") || strings.Contains(term, "ghostty"))
}

func sendIcons() string {
	var b strings.Builder
	for i, name := range iconFiles {
		png, err := icons.ReadFile("iconos/" + name + ".png")
		if err != nil {
			panic(err)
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

// iconRow es una fila del ícono; sin gráficos, un bloque del color del proyecto.
func iconRow(p project, y int, gfx bool) string {
	if !gfx || p.icon < 1 {
		return fg(p.color()).Render(strings.Repeat("█", iconW))
	}
	var b strings.Builder
	for x := range iconW {
		b.WriteRune(kitty.Placeholder)
		b.WriteRune(kitty.Diacritic(y))
		b.WriteRune(kitty.Diacritic(x))
	}
	return fg(color.RGBA{B: uint8(p.icon), A: 255}).Render(b.String())
}

// ---------------------------------------------------------------------------
// Dibujo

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
		return ansi.Truncate(out, w, "…")
	}
	fill := strings.Repeat(" ", w-lipgloss.Width(out))
	if bg != nil {
		fill = lipgloss.NewStyle().Background(bg).Render(fill)
	}
	return out + fill
}

func bar(w int, left, right []seg) string {
	rw := min(width(right), w)
	return paint(w-rw, cBar, left...) + paint(rw, cBar, right...)
}

func fit(s string, w int) string {
	t := ansi.Truncate(s, max(0, w), "…")
	return t + strings.Repeat(" ", max(0, w-lipgloss.Width(t)))
}

func box(title, tag string, body []string, w, h int, bc, tc color.Color) string {
	b, inner := fg(bc), w-2
	title = ansi.Truncate(title, inner-4, "…")
	out := []string{b.Render("╭─ ") + fg(tc).Bold(true).Render(title) +
		b.Render(" "+strings.Repeat("─", max(0, inner-3-lipgloss.Width(title)))+"╮")}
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

func wrap(s string, w int) []string { return strings.Split(ansi.Wordwrap(s, w, ""), "\n") }

func section(t, note string, iw int) string {
	n := iw - lipgloss.Width(t) - lipgloss.Width(note) - 6
	return "  " + sSub.Bold(true).Render(t) + " " + fg(cBorder).Render(strings.Repeat("─", max(0, n))) + " " + sMuted.Render(note)
}

// ---------------------------------------------------------------------------
// Datos falsos, con lo que dan los comandos o daría `workspace status`.

type state int

const (
	running state = iota
	stopped
	unknown
)

type repo struct {
	name, branch               string
	changes, unpushed, stashes int
}

func (r repo) risks() (out []string) {
	add := func(n int, one, many string) {
		if n == 1 {
			out = append(out, "1 "+one)
		} else if n > 1 {
			out = append(out, fmt.Sprintf("%d %s", n, many))
		}
	}
	add(r.changes, "archivo sin commitear", "archivos sin commitear")
	add(r.unpushed, "commit sin subir", "commits sin subir")
	add(r.stashes, "stash", "stashes")
	return out
}

type workspace struct {
	name, project, target, identity string
	st                              state
	windows                         int
	reviewed                        string
	repos                           []repo
	used                            int // minutos desde que se abrió por última vez

	// Lo que está en curso: abrir o crear.
	steps    []string
	step     int
	creating bool
	asking   bool  // se vuelve a consultar su servidor
	form     *form // para corregir una creación que falló
	err      string
	failAt   string // para la prueba: el paso que falla la primera vez
}

func (w workspace) busy() bool { return len(w.steps) > 0 && w.err == "" }

func ago(min int) string {
	switch {
	case min < 1:
		return "ahora"
	case min < 60:
		return fmt.Sprintf("%d min", min)
	case min < 24*60:
		return fmt.Sprintf("%d h", min/60)
	case min < 48*60:
		return "ayer"
	}
	return fmt.Sprintf("%d d", min/60/24)
}

func (w workspace) atRisk() bool {
	for _, r := range w.repos {
		if len(r.risks()) > 0 {
			return true
		}
	}
	return false
}

func sampleLabels() []string { return []string{"acme", "globex", "personal"} }

// chip dibuja una label elegida como etiqueta de puntas redondeadas. kitty y
// ghostty dibujan esas puntas ellos mismos, sin depender de la fuente.
func chip(l string) string {
	end := fg(cBorder).Background(cBar)
	return end.Render("\ue0b6") + lipgloss.NewStyle().Background(cBorder).Foreground(cText).Render(l) + end.Render("\ue0b4")
}

type server struct{ id, addr, err string }

var targets = []server{
	{"laptop", "esta máquina", ""},
	{"srv-casa", "por ssh", ""},
	{"vps-1", "", "ssh: connect to host vps-1 port 22: Connection timed out"},
}

func targetErr(id string) string {
	for _, t := range targets {
		if t.id == id {
			return t.err
		}
	}
	return ""
}

func sample() []workspace {
	return []workspace{
		{"yoby-main", "yoby", "laptop", "personal", running, 1, "hace 1 min", []repo{{"yoby", "main", 0, 0, 0}, {"yoby-docs", "main", 0, 0, 0}}, 4, nil, 0, false, false, nil, "", ""},
		{"yoby-tui", "yoby", "laptop", "personal", stopped, 0, "hace 9 min", []repo{{"yoby", "tui", 1, 0, 0}}, 1500, nil, 0, false, false, nil, "", ""},
		{"notas", "notas", "laptop", "personal", running, 0, "hace 4 min", []repo{{"notas", "main", 0, 0, 0}}, 3000, nil, 0, false, false, nil, "", ""},
		{"api-pagos", "pagos", "srv-casa", "trabajo", running, 0, "hace 2 min", []repo{{"pagos-api", "develop", 3, 2, 1}, {"pagos-sdk", "main", 0, 0, 0}}, 130, nil, 0, false, false, nil, "", ""},
		{"web-landing", "landing", "srv-casa", "trabajo", stopped, 0, "hace 6 min", []repo{{"landing", "main", 0, 0, 0}}, 7300, nil, 0, false, false, nil, "", "levantar el contenedor"},
		{"pagos-local", "pagos", "laptop", "trabajo", stopped, 0, "hace 1 h", []repo{{"pagos-api", "fix-iva", 0, 1, 0}, {"pagos-sdk", "main", 0, 0, 0}}, 1700, nil, 0, false, false, nil, "", ""},
		{"infra", "infra", "vps-1", "trabajo", unknown, 0, "", nil, 20000, nil, 0, false, false, nil, "", ""},
	}
}

// ---------------------------------------------------------------------------
// Modelo

type model struct {
	w, h     int
	gfx      bool
	v4       bool // comparar las dos vistas con los mismos datos y selección
	v5       bool
	drawer   drawer
	wss      []workspace
	projects []project
	known    []string // las labels que hay
	form     *form
	stop     bool   // se pregunta si apagar
	yes      bool   // en el borrado, la opción elegida es borrar
	lost     bool   // las labels guardadas ya no existen: no se muestra nada
	draft    uint   // labels marcadas mientras se eligen
	touched  bool   // se marcó alguna
	flashOf  string // proyecto del aviso: no se muestra si el filtro lo deja fuera
	before   *place // adónde vuelve esc desde una búsqueda
	help     bool
	focus    int  // panel activo
	labels   bool // el panel de proyectos muestra las labels para elegirlas
	from     int  // panel al que volver si se cancela la elección de labels
	atLabel  int
	on       uint   // labels elegidas, un bit por cada una; 0 son todas
	project  string // proyecto elegido; vacío son todos
	server   string // servidor elegido; vacío son todos
	cursor   int    // posición en visible()
	typing   bool
	filter   string // búsqueda en workspaces
	pfilter  string // búsqueda en proyectos, mientras se escribe
	confirm  bool
	input    string
	flash    string
	path     string // dónde se guarda el último filtro; vacío no guarda
}

// Los paneles de la izquierda van en cascada: el proyecto decide qué
// servidores se ven, y los dos, qué workspaces.
const (
	panProjects = iota
	panServers
	panWorkspaces
	panels
)

type place struct {
	focus           int
	project, server string
	chosen          string
}

func (m model) here() *place {
	p := &place{focus: m.focus, project: m.project, server: m.server}
	if i := m.selected(); i >= 0 {
		p.chosen = m.wss[i].name
	}
	return p
}

func (m model) back() model {
	m.typing, m.filter, m.pfilter = false, "", ""
	m.focus, m.project, m.server = m.before.focus, m.before.project, m.before.server
	return m.follow(m.before.chosen)
}

// settled quita de la selección lo que ya no existe.
func (m model) settled() model {
	if !slices.Contains(m.projectIDs(), m.project) {
		m.project = ""
	}
	if !slices.Contains(m.serverIDs(), m.server) {
		m.server = ""
	}
	m.cursor = max(0, min(m.cursor, len(m.visible())-1))
	return m
}

func (m model) labelOn(label string) bool {
	if m.lost {
		return false
	}
	for i, l := range m.known {
		if m.on&(1<<i) != 0 && label == l {
			return true
		}
	}
	return m.on == 0
}

// projectIDs son los proyectos de las labels elegidas, también los que no
// tienen workspaces; el primero, vacío, son todos.
func (m model) projectIDs() []string {
	out := []string{""}
	for _, p := range m.projects {
		if m.labelOn(p.label) {
			out = append(out, p.id)
		}
	}
	return out
}

// listedProjects son los del panel: con una búsqueda, solo los que coinciden.
func (m model) listedProjects() (out []string) {
	for _, id := range m.projectIDs() {
		if m.pfilter == "" || id != "" && matches(id, m.pfilter) {
			out = append(out, id)
		}
	}
	return out
}

func (m model) inProject(w workspace) bool {
	if m.pfilter != "" && m.project == "" {
		return false // ningún proyecto coincide
	}
	return m.labelOn(m.projectOf(w.project).label) && (m.project == "" || w.project == m.project)
}

// serverIDs son los servidores del proyecto elegido; el primero, vacío, son
// todos. Los demás no se nombran: podrían delatar a otro cliente.
func (m model) serverIDs() []string {
	out := []string{""}
	for _, t := range targets {
		if slices.ContainsFunc(m.wss, func(w workspace) bool { return w.target == t.id && m.inProject(w) }) {
			out = append(out, t.id)
		}
	}
	return out
}

// visible son los índices de los workspaces que se ven.
func (m model) visible() (out []int) {
	for i, w := range m.wss {
		if m.inProject(w) && (m.server == "" || w.target == m.server) && matches(w.name+" "+w.project+" "+w.target, m.filter) {
			out = append(out, i)
		}
	}
	// Lo último que se usó, primero.
	slices.SortStableFunc(out, func(a, b int) int { return m.wss[a].used - m.wss[b].used })
	return out
}

// follow deja elegido el workspace name, que pudo cambiar de lugar.
func (m model) follow(name string) model {
	if i := slices.IndexFunc(m.visible(), func(i int) bool { return m.wss[i].name == name }); i >= 0 {
		m.cursor = i
	}
	return m
}

type stepMsg struct{ name string }

func tickStep(name string) tea.Cmd {
	return tea.Tick(700*time.Millisecond, func(time.Time) tea.Msg { return stepMsg{name} })
}

// begin abre o crea el workspace i por pasos, sin bloquear lo demás.
func (m model) begin(i int, creating bool) (tea.Model, tea.Cmd) {
	m.wss = slices.Clone(m.wss)
	w := &m.wss[i]
	w.steps, w.step, w.err, w.creating = nil, 0, "", creating
	if w.target != targets[0].id {
		w.steps = append(w.steps, "conectar con "+w.target)
	}
	if creating {
		for _, r := range w.repos {
			w.steps = append(w.steps, "clonar "+r.name)
		}
		w.steps = append(w.steps, "guardar en el catálogo")
	} else {
		if w.st != running {
			w.steps = append(w.steps, "levantar el contenedor")
		}
		w.steps = append(w.steps, "abrir la ventana")
	}
	return m.follow(w.name), tickStep(w.name)
}

func (m model) advance(name string) (tea.Model, tea.Cmd) {
	i := m.find(name)
	if i < 0 || !m.wss[i].busy() {
		return m, nil
	}
	chosen := ""
	if sel := m.selected(); sel >= 0 {
		chosen = m.wss[sel].name
	}
	m.wss = slices.Clone(m.wss)
	w := &m.wss[i]
	if e := targetErr(w.target); e != "" {
		w.err = e
	} else if w.steps[w.step] == w.failAt {
		w.err, w.failAt = "Docker no respondió a tiempo en "+w.target, ""
	}
	m.flashOf = w.project
	if w.err != "" {
		m.flash = "no se pudo abrir " + name
		if w.creating {
			m.flash = "no se pudo crear " + name
		}
		return m, nil
	}
	if w.step++; w.step < len(w.steps) {
		return m, tickStep(name)
	}
	if w.creating {
		w.reviewed, m.flash = "ahora", name+" creado"
	} else {
		w.st, w.used = running, 0
		w.windows++
		m.flash = "se abrió la ventana de " + name
	}
	w.steps, w.creating = nil, false
	return m.follow(chosen), nil
}

// matches dice si cada palabra de la búsqueda aparece en s.
func matches(s, filter string) bool {
	for _, f := range strings.Fields(strings.ToLower(filter)) {
		if !strings.Contains(s, f) {
			return false
		}
	}
	return true
}

// selected es el índice del workspace elegido, o -1.
func (m model) selected() int {
	if vis := m.visible(); m.cursor < len(vis) {
		return vis[m.cursor]
	}
	return -1
}

type reviewedMsg struct{ name string }

// Kitty guarda las imágenes de cada pantalla por separado: los íconos se envían
// cuando la alterna ya está activa. Esperar un plazo basta para una prueba.
type sendIconsMsg struct{}

func (m model) Init() tea.Cmd {
	if m.gfx {
		return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return sendIconsMsg{} })
	}
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	nm, cmd := m.update(msg)
	return nm.(model).settled(), cmd
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case sendIconsMsg:
		return m, tea.Raw(sendIcons())
	case stepMsg:
		return m.advance(msg.name)
	case reviewedMsg:
		for i := range m.wss {
			if w := &m.wss[i]; w.name == msg.name && w.asking {
				w.asking, m.flash, m.flashOf = false, w.target+" sigue sin responder", w.project
			} else if w.name == msg.name {
				w.reviewed = "ahora"
			}
		}
	case tea.KeyPressMsg:
		m.flash, m.flashOf = "", ""
		switch {
		case msg.String() == "ctrl+c":
			return m, m.quit()
		case m.help:
			m.help = false
			return m, nil
		case m.v5 && !m.stop && !m.confirm && !m.typing:
			return m.deskKey(msg)
		case m.form != nil:
			return m.keyForm(msg)
		case m.stop:
			return m.keyStop(msg), nil
		case m.confirm:
			return m.keyConfirm(msg), nil
		case m.typing:
			return m.keySearch(msg)
		case m.labels:
			return m.keyLabels(msg)
		}
		return m.key(msg)
	}
	return m, nil
}

// saved es el último filtro usado: el manager arranca con él, para no mostrar
// de entrada los nombres de todos los clientes. Las labels van por nombre.
type saved struct {
	Labels  []string `json:"labels"`
	Project string   `json:"project"`
	Server  string   `json:"server"`
}

func savedPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "yoby-prototipo-v3.json")
}

func (m model) save() {
	f := saved{Project: m.project, Server: m.server}
	for i, l := range m.known {
		if m.on&(1<<i) != 0 {
			f.Labels = append(f.Labels, l)
		}
	}
	if data, err := json.Marshal(f); err == nil && m.path != "" {
		_ = os.WriteFile(m.path, data, 0o600)
	}
}

func (m model) load() model {
	var f saved
	data, err := os.ReadFile(m.path)
	if err != nil || json.Unmarshal(data, &f) != nil {
		return m
	}
	for i, l := range m.known {
		if slices.Contains(f.Labels, l) {
			m.on |= 1 << i
		}
	}
	m.lost = len(f.Labels) > 0 && m.on == 0
	m.project, m.server = f.Project, f.Server
	return m.settled()
}

func (m model) quit() tea.Cmd {
	if m.gfx {
		return tea.Sequence(tea.Raw(dropIcons()),
			tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return nil }), tea.Quit)
	}
	return tea.Quit
}

// step mueve la selección d lugares en ids.
func step(ids []string, cur string, d int) string {
	return ids[max(0, min(slices.Index(ids, cur)+d, len(ids)-1))]
}

func (m model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch s := k.String(); s {
	case "v":
		m.v4 = !m.v4
		m.focus = panWorkspaces
		return m, nil
	case "q":
		return m, m.quit()
	case "1", "2", "3":
		m.focus = int(s[0] - '1')
		return m, nil
	case "tab", "l", "right":
		m.focus = (m.focus + 1) % panels
		return m, nil
	case "shift+tab", "h", "left":
		m.focus = (m.focus + panels - 1) % panels
		return m, nil
	case "?":
		m.help = true
		return m, nil
	case "f":
		m.from = m.focus
		m.focus, m.labels, m.atLabel, m.draft, m.touched = panProjects, true, 0, m.on, false
		return m, nil
	case "/":
		// Busca en el panel activo; en los workspaces, en todos los proyectos de
		// las labels elegidas.
		if m.focus == panProjects {
			m.before = m.here()
			m.typing, m.pfilter, m.project, m.server, m.cursor, m.filter = true, "", "", "", 0, ""
			return m, nil
		}
		m.before = m.here()
		m.focus, m.typing, m.filter, m.project, m.server, m.cursor = panWorkspaces, true, "", "", "", 0
		return m, nil
	}
	d := 0
	switch k.String() {
	case "j", "down":
		d = 1
	case "k", "up":
		d = -1
	}
	switch m.focus {
	case panProjects:
		switch {
		case d != 0:
			m.project, m.server, m.cursor, m.filter = step(m.projectIDs(), m.project, d), "", 0, ""
			m.save()
		case k.String() == "enter":
			m.focus = panWorkspaces
		case k.String() == "n":
			m.form = m.projectForm("")
		case k.String() == "e" && m.project != "":
			m.form = m.projectForm(m.project)
		}
		return m, nil
	case panServers:
		switch {
		case d != 0:
			m.server, m.cursor = step(m.serverIDs(), m.server, d), 0
			m.save()
		case k.String() == "enter":
			m.focus = panWorkspaces
		}
		return m, nil
	}
	if d != 0 {
		m.cursor = max(0, min(m.cursor+d, len(m.visible())-1))
		return m, nil
	}
	if k.String() == "n" {
		if len(m.projectIDs()) == 1 {
			m.form, m.flash = m.projectForm(""), "un workspace necesita un proyecto"
		} else {
			m.form = m.workspaceForm()
		}
		return m, nil
	}
	sel := m.selected()
	if sel < 0 {
		return m, nil
	}
	w := &m.wss[sel]
	if w.busy() {
		m.flash = w.name + " está en curso"
		return m, nil
	}
	if w.creating { // no se creó: no hay nada que borrar
		switch k.String() {
		case "enter":
			return m.begin(sel, true)
		case "e":
			m.form = w.form
			m.wss = slices.Delete(slices.Clone(m.wss), sel, sel+1)
		case "d":
			m.flash, m.flashOf = w.name+" descartado", w.project
			m.wss = slices.Delete(slices.Clone(m.wss), sel, sel+1)
		}
		return m, nil
	}
	switch k.String() {
	case "enter":
		switch {
		case w.st == unknown:
			m.flash = w.target + " no responde"
		case w.windows > 0:
			m.flash = "te lleva a la ventana de " + w.name
		default:
			return m.begin(sel, false)
		}
	case "o", "ctrl+enter":
		if w.st != unknown {
			return m.begin(sel, false)
		}
	case "s":
		if w.st == running {
			m.stop = true
		}
	case "d":
		if w.st != unknown {
			m.confirm, m.input, m.yes = true, "", false
		}
	case "r":
		w.reviewed, w.asking = "revisando…", w.st == unknown
		name := w.name
		return m, tea.Tick(time.Second, func(time.Time) tea.Msg { return reviewedMsg{name} })
	}
	return m, nil
}

// toApply son las labels que aplicaría enter: las marcadas o, si no se marcó
// nada, la de la fila.
func (m model) toApply() uint {
	switch {
	case m.touched:
		return m.draft
	case m.atLabel == 0:
		return 0
	}
	return 1 << (m.atLabel - 1)
}

// keyLabels elige las labels a mostrar. La primera fila quita el filtro.
func (m model) keyLabels(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch s := k.String(); s {
	case "q":
		return m, m.quit()
	case "j", "down":
		m.atLabel = min(m.atLabel+1, len(m.known))
	case "k", "up":
		m.atLabel = max(m.atLabel-1, 0)
	case "f", "esc":
		m.labels = false
		if m.v4 {
			m.focus = m.from
		}
	case "space":
		m.touched = true
		if m.atLabel == 0 {
			m.draft = 0
		} else {
			m.draft ^= 1 << (m.atLabel - 1)
		}
	case "enter":
		m.on, m.labels, m.lost = m.toApply(), false, false
		m.project, m.server, m.cursor = "", "", 0
		if m.v4 {
			m.focus = panWorkspaces
		}
		m.save()
	}
	return m, nil
}

// keySearch escribe la búsqueda. Enter abre lo elegido sin pasos intermedios.
func (m model) keySearch(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.focus == panProjects {
		return m.keySearchProject(k)
	}
	switch k.String() {
	case "esc":
		return m.back(), nil
	case "enter", "ctrl+enter":
		sel := m.selected()
		if sel < 0 {
			return m, nil
		}
		m.typing, m.filter = false, ""
		return m.follow(m.wss[sel].name).key(k)
	case "down":
		m.cursor = max(0, min(m.cursor+1, len(m.visible())-1))
	case "up":
		m.cursor = max(m.cursor-1, 0)
	case "backspace":
		m.filter, m.cursor = m.filter[:max(0, len(m.filter)-1)], 0
	default:
		if len(k.Text) == 1 {
			m.filter, m.cursor = m.filter+k.Text, 0
		}
	}
	return m, nil
}

// keySearchProject busca un proyecto. Enter pasa a sus workspaces.
func (m model) keySearchProject(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	ids := m.listedProjects()
	switch k.String() {
	case "esc":
		return m.back(), nil
	case "enter":
		if len(ids) == 0 {
			return m, nil
		}
		m.typing, m.pfilter, m.focus = false, "", panWorkspaces
		m.save()
		return m, nil
	case "down", "up":
		if len(ids) > 0 {
			d := 1
			if k.String() == "up" {
				d = -1
			}
			m.project, m.server, m.cursor = step(ids, m.project, d), "", 0
		}
		return m, nil
	case "backspace":
		m.pfilter = m.pfilter[:max(0, len(m.pfilter)-1)]
	default:
		if len(k.Text) == 1 {
			m.pfilter += k.Text
		}
	}
	m.project, m.server, m.cursor = "", "", 0
	if ids := m.listedProjects(); len(ids) > 0 {
		m.project = ids[0]
	}
	return m, nil
}

func (m model) keyStop(k tea.KeyPressMsg) model {
	switch k.String() {
	case "enter": // no s: dos toques seguidos apagarían sin querer
		w := &m.wss[m.selected()]
		w.st, w.windows, m.stop, m.flash = stopped, 0, false, w.name+" apagado"
	case "n", "esc":
		m.stop = false
	}
	return m
}

func (m model) keyConfirm(k tea.KeyPressMsg) model {
	at := m.selected()
	w := m.wss[at]
	del := false
	switch s := k.String(); {
	case s == "esc":
		m.confirm = false
	case !w.atRisk() && slices.Contains([]string{"left", "right", "tab", "h", "l"}, s):
		m.yes = !m.yes
	case !w.atRisk() && s == "enter":
		del = m.yes
		m.confirm = m.yes
	case !w.atRisk():
	case s == "enter":
		del = m.input == w.name
	case s == "backspace":
		m.input = m.input[:max(0, len(m.input)-1)]
	case len(k.Text) == 1:
		m.input += k.Text
	}
	if del {
		m.wss = append(append([]workspace{}, m.wss[:at]...), m.wss[at+1:]...)
		if !slices.Contains(m.serverIDs(), m.server) {
			m.server = ""
		}
		m.cursor, m.confirm, m.flash = max(0, min(m.cursor, len(m.visible())-1)), false, w.name+" borrado"
	}
	return m
}

// ---------------------------------------------------------------------------
// Pantalla

func (m model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "yoby"
	return v
}

func (m model) render() string {
	if m.w == 0 {
		return ""
	}
	if m.v5 {
		return m.deskView()
	}
	var right []seg
	for _, id := range m.serverIDs() {
		if targetErr(id) != "" && (m.server == "" || m.server == id) {
			right = append(right, S("✗ "+id+" no responde  ", sDanger.Bold(true)))
		}
	}
	// Arriba va el filtro puesto: solo lo elegido, nunca las otras opciones.
	left := []seg{P(pill("yoby", cBrand)), S("  ", sText)}
	for i, l := range m.known {
		if m.on&(1<<i) != 0 {
			left = append(left, P(chip(l)), S(" ", sText))
		}
	}

	if m.help {
		return bar(m.w, left, right) + "\n" + box("ayuda", "", helpLines(m.h > 24), m.w, m.h-2, cBrand, cBrand) + "\n" + m.status()
	}
	h := m.h - 2
	lw := max(42, m.w/2)
	rw := m.w - lw
	if m.v4 && m.focus == panWorkspaces {
		return m.workspaceView(lw, rw, h, right)
	}
	return bar(m.w, left, right) + "\n" +
		lipgloss.JoinHorizontal(lipgloss.Top, m.column(lw, h), m.right(rw, h)) + "\n" + m.status()
}

// column son los tres paneles. El de servidores ocupa una línea, con el
// elegido, y se abre solo cuando se entra en él.
func (m model) column(w, h int) string {
	border := func(p int) color.Color {
		if m.focus == p && !m.confirm && !m.stop && m.form == nil {
			return cBrand
		}
		return cBorder
	}
	iw := w - 2

	top, topAt, title := m.projectList(iw), max(0, slices.Index(m.listedProjects(), m.project)), "¹ proyectos"
	if m.typing && m.focus == panProjects {
		title += "  / " + tail(m.pfilter, w-26) + "█"
	}
	if m.labels {
		top, topAt, title = m.labelList(iw), m.atLabel, "¹ labels a mostrar"
	}
	srv, srvAt := m.serverList(iw), slices.Index(m.serverIDs(), m.server)
	if m.focus != panServers {
		srv, srvAt = srv[srvAt:srvAt+1], 0
	}
	// Los de arriba miden lo que tienen, hasta un tope; el resto es para los
	// workspaces.
	sh := min(len(srv), 6) + 2
	ptag := "f labels"
	if m.labels {
		ptag = ""
	}
	ph := min(len(top)+2, max(6, (h-sh)/2))

	lines, tag := m.workspaceList(iw), ""
	if n := len(m.visible()); n > 0 {
		tag = fmt.Sprintf("%d/%d", m.cursor+1, n)
	}
	at := m.cursor
	wtitle := "³ workspaces"
	if m.typing && m.focus == panWorkspaces || m.filter != "" {
		wtitle += "  / " + tail(m.filter, w-26)
		if m.typing && m.focus == panWorkspaces {
			wtitle += "█"
		}
	}
	wh := h - ph - sh
	return box(title, ptag, window(top, topAt, ph-2), w, ph, border(panProjects), cText) + "\n" +
		box("² servidores", "", window(srv, srvAt, sh-2), w, sh, border(panServers), cText) + "\n" +
		box(wtitle, tag, window(lines, at, wh-2), w, wh, border(panWorkspaces), cText)
}

// window son las n líneas alrededor de at.
func window(lines []string, at, n int) []string {
	if at >= n {
		return lines[at-n+1:]
	}
	return lines
}

func (m model) right(w, h int) string {
	sel := m.selected()
	switch {
	case m.form != nil:
		title := "proyecto nuevo"
		if m.form.workspace {
			title = "workspace nuevo"
		} else if m.form.edit != "" {
			title = "editar proyecto"
		}
		lines, at := m.formLines(w - 2)
		return box(title, "", window(lines, at, h-2), w, h, cBrand, cBrand)
	case m.stop:
		return box("apagar", "", append(m.header(m.wss[sel], w-2),
			"  "+sText.Render("Se cierran sus sesiones y todo lo"), "  "+sText.Render("que esté corriendo. Los archivos"), "  "+sText.Render("no cambian."), "",
			"  "+pill("⏎", cWarn)+sSub.Render(" apagar   ")+pill("esc", cSub)+sSub.Render(" cancelar")), w, h, cWarn, cWarn)
	case m.confirm:
		return box("borrar", "", m.confirmLines(m.wss[sel], w-2, h-2), w, h, cDanger, cDanger)
	case m.labels:
		m.on, m.lost = m.toApply(), false
		return box("se verían", "", append([]string{""}, m.projectRows(m.projectIDs()[1:])...), w, h, cBorder, cSub)
	case m.focus == panProjects && m.project != "":
		p := m.projectOf(m.project)
		return box("proyecto", "", m.projectDetail(p, w-2), w, h, p.color(), p.color())
	case m.focus == panServers && m.server != "":
		return box("servidor", "", m.serverDetail(w-2), w, h, cBorder, cSub)
	case sel >= 0:
		c := m.projectOf(m.wss[sel].project).color()
		title := "workspace"
		if m.v5 {
			title = "detalle"
		}
		return box(title, "", m.detail(m.wss[sel], w-2), w, h, c, c)
	case m.pfilter != "" && m.project == "":
		return box("proyecto", "", []string{"", "  " + sMuted.Render("ningún proyecto coincide")}, w, h, cBorder, cSub)
	case m.lost:
		return box("workspace", "", []string{"", "  " + sText.Render("Tu última label ya no existe."), "", "  " + pill("f", cBrand) + sSub.Render(" elige otra")}, w, h, cBorder, cSub)
	case m.filter != "":
		return box("workspace", "", []string{"", "  " + sMuted.Render("ningún workspace coincide")}, w, h, cBorder, cSub)
	}
	return box("workspace", "", []string{"", "  " + sMuted.Render("ninguno todavía: n crea el primero")}, w, h, cBorder, cSub)
}

// line es una fila de un panel. La elegida lleva fondo solo en el panel activo.
func line(iw int, cur, active bool, segs ...seg) string {
	mark, bg := S(" ", sText), color.Color(nil)
	if cur {
		mark = S("▌", sMuted)
		if active {
			mark, bg = S("▌", sBrand), cSel
		}
	}
	return paint(iw, bg, append([]seg{mark}, segs...)...)
}

func name(cur bool) lipgloss.Style {
	if cur {
		return sBold
	}
	return sText
}

func (m model) count(project string) (n int) {
	for _, w := range m.wss {
		if w.project == project {
			n++
		}
	}
	return n
}

func (m model) projectList(iw int) (lines []string) {
	for _, id := range m.listedProjects() {
		cur, active := id == m.project, m.focus == panProjects
		if id == "" {
			lines = append(lines, line(iw, cur, active, S(" ∗ ", sMuted), S("todos", name(cur))))
			continue
		}
		n := S(strconv.Itoa(m.count(id)), sMuted)
		if m.count(id) == 0 {
			n = S("sin workspaces", sMuted)
		}
		lines = append(lines, line(iw, cur, active, S(" ■ ", fg(m.projectOf(id).color())), S(fit(id, 18), name(cur)), n))
	}
	if len(lines) == 0 {
		lines = append(lines, "   "+sMuted.Render("nada coincide"))
	}
	return lines
}

func (m model) labelList(iw int) (lines []string) {
	for i, l := range append([]string{"todas"}, m.known...) {
		check := S(" ○ ", sMuted)
		if i == 0 && m.draft == 0 || i > 0 && m.draft&(1<<(i-1)) != 0 {
			check = S(" ● ", sBrand)
		}
		lines = append(lines, line(iw, i == m.atLabel, true, check, S(l, name(i == m.atLabel))))
	}
	return lines
}

func (m model) serverList(iw int) (lines []string) {
	for _, id := range m.serverIDs() {
		cur, active := id == m.server, m.focus == panServers
		if id == "" {
			lines = append(lines, line(iw, cur, active, S(" ∗ ", sMuted), S("todos", name(cur))))
			continue
		}
		mark, note := S(" ● ", sOK), S("", sMuted)
		if targetErr(id) != "" {
			mark, note = S(" ✗ ", sDanger), S("no responde", sDanger)
		}
		lines = append(lines, line(iw, cur, active, mark, S(fit(id, 18), name(cur)), note))
	}
	return lines
}

// workspaceList dice el proyecto de cada uno solo si no hay uno elegido.
func (m model) workspaceList(iw int) (lines []string) {
	extra := max(0, min(10, iw-40))
	for pos, i := range m.visible() {
		w := m.wss[i]
		cur := pos == m.cursor
		risk, win := S(" ", sText), S("  ", sText)
		if w.atRisk() {
			risk = S("!", sWarn.Bold(true))
		}
		if w.windows > 0 {
			win = S("▣ ", sInfo)
		}
		d, dst := dot(w)
		segs := []seg{S(" "+d+" ", dst), S(fit(w.name, 12+extra/2), name(cur)), risk, win}
		if m.project == "" {
			segs = append(segs, S("■ ", fg(m.projectOf(w.project).color())), S(fit(w.project, 9+extra/2), sSub))
		}
		when := ""
		if iw >= 54 {
			when = "  " + ago(w.used)
			if w.creating {
				when = ""
			}
		}
		where := sMuted
		if targetErr(w.target) != "" {
			where = sDanger
		}
		lines = append(lines, line(iw, cur, m.focus == panWorkspaces, append(segs, S(fit(w.target, 9), where), S(when, sMuted))...))
	}
	return lines
}

func dot(w workspace) (string, lipgloss.Style) {
	switch {
	case w.busy(), w.asking:
		return "◌", sBrand
	case w.err != "":
		return "✗", sDanger
	}
	switch w.st {
	case running:
		return "●", sOK
	case stopped:
		return "○", sMuted
	}
	return "?", sWarn
}

func (m model) projectRows(ids []string) (lines []string) {
	for _, id := range ids {
		lines = append(lines, "  "+fg(m.projectOf(id).color()).Render("■ ")+sText.Render(fit(id, 16))+sMuted.Render(strconv.Itoa(m.count(id))))
	}
	return lines
}

func (m model) projectDetail(p project, iw int) []string {
	text := []string{fg(p.color()).Bold(true).Render(p.id), sMuted.Render("label ") + sText.Render(p.label),
		sMuted.Render("identidad ") + sText.Render(strings.Join(p.idents, ", ")), ""}
	if m.v5 && len(p.idents) > 1 {
		text[2], text[3] = sSub.Render("perfiles"), sText.Render(strings.Join(p.idents, ", "))
	}
	lines := []string{""}
	for y := range iconH {
		lines = append(lines, "  "+iconRow(p, y, m.gfx)+"  "+fit(text[y], iw-iconW-4))
	}
	lines = append(lines, "", section("repositorios", "", iw), "")
	for i, r := range p.repos {
		note := ""
		if i == 0 && len(p.repos) > 1 {
			note = "  principal"
		}
		lines = append(lines, "  "+sText.Render(r)+sMuted.Render(note))
	}
	return lines
}

func (m model) serverDetail(iw int) []string {
	t := targets[slices.IndexFunc(targets, func(t server) bool { return t.id == m.server })]
	if t.err == "" {
		return []string{"", "  " + sBold.Render(t.id), "  " + sOK.Render("● responde") + sMuted.Render("  "+t.addr)}
	}
	lines := []string{"", "  " + sDanger.Bold(true).Render(t.id+" no responde")}
	for _, l := range wrap(t.err, iw-4) {
		lines = append(lines, "  "+sSub.Render(l))
	}
	return lines
}

// header es el ícono del proyecto con el nombre, el estado y el origen al lado.
func (m model) header(w workspace, iw int) []string {
	p := m.projectOf(w.project)
	stt := sOK.Render("● en marcha")
	switch {
	case w.busy() && w.creating:
		stt = sBrand.Render("◌ creando…")
	case w.busy():
		stt = sBrand.Render("◌ abriendo…")
	case w.asking:
		stt = sBrand.Render("◌ consultando…")
	case w.creating:
		stt = sDanger.Render("✗ no se creó")
	case w.err != "":
		stt = sDanger.Render("✗ no se abrió")
	case w.st == stopped:
		stt = sMuted.Render("○ apagado")
	case w.st == unknown:
		stt = sWarn.Render("? sin datos")
	}
	switch {
	case len(w.steps) > 0:
	case w.windows == 1:
		stt += sInfo.Render("  ▣  con ventana")
	case w.windows > 1:
		stt += sInfo.Render(fmt.Sprintf("  ▣  %d ventanas", w.windows))
	case w.st == running:
		stt += sMuted.Render("  sin ventana")
	}
	text := []string{fg(p.color()).Bold(true).Render(w.name), stt,
		sText.Render(w.project) + sMuted.Render(" en ") + sText.Render(w.target),
		sMuted.Render("identidad ") + sText.Render(w.identity)}
	lines := []string{""}
	for y := range iconH {
		lines = append(lines, "  "+iconRow(p, y, m.gfx)+"  "+fit(text[y], iw-iconW-4))
	}
	return append(lines, "")
}

func stepLines(w workspace, iw int) (lines []string) {
	for i, t := range w.steps {
		switch {
		case i < w.step:
			lines = append(lines, "  "+sOK.Render("✓ ")+sSub.Render(t))
		case i == w.step && w.err != "":
			lines = append(lines, "  "+sDanger.Render("✗ ")+sBold.Render(t))
			for _, l := range wrap(w.err, iw-6) {
				lines = append(lines, "    "+sDanger.Render(l))
			}
		case i == w.step:
			lines = append(lines, "  "+sBrand.Render("◌ ")+sBold.Render(t+"…"))
		default:
			lines = append(lines, "  "+sMuted.Render("· "+t))
		}
	}
	if w.err != "" {
		lines = append(lines, "", "  "+pill("⏎", cWarn)+sSub.Render(" reintentar"))
	}
	return lines
}

func (m model) detail(w workspace, iw int) []string {
	lines := m.header(w, iw)
	if (m.v4 || m.v5) && m.focus == panWorkspaces && len(w.steps) == 0 && !w.asking {
		lines = m.sessionHeader(w, iw)
	}
	if len(w.steps) > 0 {
		return append(lines, stepLines(w, iw)...)
	}
	if e := targetErr(w.target); e != "" && !w.asking {
		lines = append(lines, "  "+sDanger.Bold(true).Render(w.target+" no responde"))
		for _, l := range wrap(e, iw-4) {
			lines = append(lines, "  "+sSub.Render(l))
		}
		return append(lines, "", "  "+pill("r", cWarn)+sSub.Render(" reintentar"))
	}
	if w.asking {
		return lines
	}
	lines = append(lines, section("repositorios", w.reviewed, iw), "")
	lines = append(lines, repoLines(w, iw)...)
	if len(w.repos) == 0 {
		lines = append(lines, "  "+sMuted.Render("el proyecto no tiene"))
	}
	return lines
}

func repoLines(w workspace, iw int) (lines []string) {
	nameW := max(13, min(18, iw-23))
	for i, r := range w.repos {
		if i > 0 && len(w.repos[i-1].risks()) > 0 {
			lines = append(lines, "")
		}
		risks := r.risks()
		st := S("✓ al día", sOK)
		if len(risks) > 0 {
			st = S("! sin subir", sWarn.Bold(true))
		}
		lines = append(lines, paint(iw, nil, S("  "+fit(r.name, nameW), sBold), S(fit(r.branch, 10), sSub), st))
		for _, x := range risks {
			lines = append(lines, "    "+sWarn.Render(x))
		}
	}
	return lines
}

// confirmLines pide confirmar el borrado. La pregunta va siempre a la vista: si
// lo que se perdería no cabe, se resume.
func (m model) confirmLines(w workspace, iw, h int) []string {
	lines := m.header(w, iw)
	for _, l := range wrap("Se borran su contenedor, su carpeta y su registro en el catálogo.", iw-4) {
		lines = append(lines, "  "+sText.Render(l))
	}
	lines = append(lines, "")
	if !w.atRisk() {
		no, yes := "  cancelar  ", "  borrar  "
		off := lipgloss.NewStyle().Background(cSel).Foreground(cSub)
		if m.yes {
			no, yes = off.Render(no), lipgloss.NewStyle().Background(cDanger).Foreground(cDark).Bold(true).Render(yes)
		} else {
			no, yes = lipgloss.NewStyle().Background(cSub).Foreground(cDark).Bold(true).Render(no), off.Render(yes)
		}
		return append(lines, "  "+sOK.Render("✓ no hay trabajo sin subir"), "", "  "+no+"  "+yes)
	}
	var loss []string
	for _, r := range w.repos {
		if risks := r.risks(); len(risks) > 0 {
			loss = append(loss, "  "+sBold.Render(fit(r.name, iw-4)))
			for _, x := range risks {
				loss = append(loss, "    "+sWarn.Render(x))
			}
		}
	}
	ask := []string{""}
	for _, l := range wrap("Para borrarlo, escribe "+w.name, iw-4) {
		ask = append(ask, "  "+sText.Render(l))
	}
	ask = append(ask, "  "+paint(iw-4, cSel, S(" "+tail(m.input, iw-7), sText), S("█", sBrand)))
	lines = append(lines, section("se perdería", "", iw))
	if room := h - len(lines) - len(ask); len(loss) > room {
		loss = append(loss[:room-1], "  "+sWarn.Render(fmt.Sprintf("… y %d líneas más", len(loss)-room+1)))
	}
	return append(append(lines, loss...), ask...)
}

// tail deja las últimas n letras de lo que se escribe.
func tail(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return "…" + string(r[len(r)-n+1:])
	}
	return s
}

func (m model) status() string {
	mode, c := "NORMAL", color.Color(cBrand)
	common := [][2]string{{"/", "buscar"}, {"f", "labels"}}
	var hints [][2]string
	sel := m.selected()
	switch {
	case m.help:
		mode, c, hints = "AYUDA", cInfo, [][2]string{{"esc", "cerrar"}}
	case m.form != nil:
		mode, hints = "NUEVO", [][2]string{{"⏎", "siguiente"}, {"ctrl+s", "guardar"}, {"esc", "cancelar"}}
		if m.form.edit != "" {
			mode = "EDITAR"
		}
		if m.form.fields[m.form.at].kind == choice {
			hints = append([][2]string{{"←→", "elegir"}}, hints...)
		}
	case m.stop:
		mode, c, hints = "APAGAR", cWarn, [][2]string{{"⏎", "apagar"}, {"esc", "cancelar"}}
	case m.confirm:
		mode, c, hints = "BORRAR", cDanger, [][2]string{{"⏎", "confirmar"}, {"esc", "cancelar"}}
		if !m.wss[sel].atRisk() {
			hints = append([][2]string{{"←→", "elegir"}}, hints...)
		}
	case m.typing && m.focus == panProjects:
		mode, c, hints = "BUSCAR", cInfo, [][2]string{{"⏎", "sus workspaces"}, {"↑↓", "elegir"}, {"esc", "quitar"}}
	case m.typing:
		mode, c, hints = "BUSCAR", cInfo, [][2]string{{"⏎", "abrir"}, {"↑↓", "elegir"}, {"esc", "quitar"}}
	case m.labels:
		mode, c, hints = "LABELS", cInfo, [][2]string{{"espacio", "marcar"}, {"⏎", "aplicar"}, {"esc", "volver"}}
	case m.focus == panProjects:
		hints = [][2]string{{"⏎", "sus workspaces"}, {"n", "nuevo proyecto"}}
		if m.project != "" {
			hints = append(hints, [2]string{"e", "editar"})
		}
		hints = append(hints, common...)
	case m.focus == panServers:
		hints = append([][2]string{{"↑↓", "elegir"}, {"⏎", "sus workspaces"}}, common...)
	case sel < 0:
		hints = append([][2]string{{"n", "nuevo workspace"}}, common...)
	default:
		// Las teclas dicen lo que harían con el workspace elegido.
		w := m.wss[sel]
		switch {
		case w.busy():
			hints = append([][2]string{{"n", "nuevo"}}, common...)
			w.st = unknown
		case w.err != "":
			hints = append(hints, [2]string{"⏎", "reintentar"})
			if w.creating {
				hints = append(append(hints, [2]string{"e", "corregir"}, [2]string{"d", "descartar"}), common...)
			}
		case w.st == unknown:
			hints = append(hints, [2]string{"r", "reintentar"})
		case w.windows > 0:
			hints = append(hints, [2]string{"⏎", "ir a ventana"}, [2]string{"o", "otra"})
		case w.st == running:
			hints = append(hints, [2]string{"⏎", "abrir ventana"})
		default:
			hints = append(hints, [2]string{"⏎", "arrancar y abrir"})
		}
		if w.busy() || w.creating {
			break
		}
		if w.st == running {
			hints = append(hints, [2]string{"s", "apagar"})
		}
		if w.st != unknown {
			hints = append(hints, [2]string{"d", "borrar"})
		}
		hints = append(append(hints, [2]string{"n", "nuevo"}), common...)
	}
	if mode == "NORMAL" && m.v4 && m.focus == panWorkspaces {
		// Las labels ya tienen su tecla arriba. Dar prioridad a buscar
		// frente al mantenimiento, incluso en 80 columnas.
		var primary, secondary [][2]string
		for _, hint := range hints {
			switch hint[0] {
			case "⏎", "o", "r", "e":
				primary = append(primary, hint)
			case "/", "f":
			default:
				secondary = append(secondary, hint)
			}
		}
		primary = append(primary, [2]string{"/", "buscar"}, [2]string{"v", "vista"})
		hints = append(primary, secondary...)
	}
	return m.keyBar(mode, c, hints)
}

func (m model) keyBar(mode string, c color.Color, hints [][2]string) string {
	hinted := func(h [2]string) []seg {
		if m.v5 && m.w < 100 {
			return []seg{S(" "+h[0]+" ", sBrand.Bold(true)), S(h[1]+" ", sSub)}
		}
		return []seg{P(lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true).Render(" " + h[0] + " ")), S(" "+h[1]+"  ", sSub)}
	}
	left := []seg{P(pill(mode, c))}
	if !m.v5 || m.w >= 100 {
		left = append(left, S(" ", sText))
	}
	var right, help []seg
	if m.flash != "" && (m.flashOf == "" || m.labelOn(m.projectOf(m.flashOf).label)) {
		right = []seg{S(m.flash+" ", sOK)}
	}
	if mode == "NORMAL" { // la ayuda siempre cabe: dice las teclas que no
		help = hinted([2]string{"?", "ayuda"})
	}
	room := m.w - width(left) - width(right) - width(help)
	for _, h := range hints {
		hs := hinted(h)
		if room -= width(hs); room < 0 {
			break
		}
		left = append(left, hs...)
	}
	return bar(m.w, append(left, help...), right)
}

func helpLines(roomy bool) (lines []string) {
	if roomy {
		lines = append(lines, "")
	}
	add := func(title string, keys ...[2]string) {
		lines = append(lines, "  "+sBrand.Bold(true).Render(title))
		for _, k := range keys {
			lines = append(lines, "    "+sBold.Render(fit(k[0], 14))+sSub.Render(k[1]))
		}
	}
	add("moverse", [2]string{"1 2 3", "ir a un panel; h l o tab para cambiar"}, [2]string{"v", "alternar vistas de workspaces (v3 / v4)"}, [2]string{"j k", "bajar y subir"},
		[2]string{"/", "buscar en proyectos o en workspaces"}, [2]string{"f", "elegir qué labels mostrar"})
	add("en un workspace", [2]string{"enter", "ir a su ventana, o abrirla"}, [2]string{"o", "abrir otra ventana"}, [2]string{"s  d", "apagar, borrar"}, [2]string{"r", "revisar sus repositorios"})
	add("crear", [2]string{"n", "un proyecto o un workspace, según el panel"}, [2]string{"e", "editar el proyecto"})
	add("señales", [2]string{"● ○", "en marcha, apagado"}, [2]string{"◌ ✗", "en curso, falló"}, [2]string{"!", "tiene trabajo sin subir"}, [2]string{"▣", "tiene una ventana abierta"})
	return append(lines, "  "+sBold.Render(fit("q", 16))+sSub.Render("salir; las ventanas abiertas siguen"))
}

func main() {
	m := model{wss: sample(), projects: sampleProjects(), known: sampleLabels(), gfx: graphics(), focus: panWorkspaces}
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "v4" || args[0] == "v5") {
		m.v4, m.v5, args = args[0] == "v4", args[0] == "v5", args[1:]
	}
	if len(args) > 1 && args[0] == "dump" {
		m.w, m.h, m.gfx = 120, 30, true
		if len(args) > 3 {
			m.w, _ = strconv.Atoi(args[2])
			m.h, _ = strconv.Atoi(args[3])
		}
		on := func(name string) int {
			return slices.IndexFunc(m.visible(), func(i int) bool { return m.wss[i].name == name })
		}
		switch args[1] {
		case "filtros", "proyectos", "proyecto-vacio", "filtrado":
			m.cursor = on("api-pagos")
			m = m.deskSample(args[1])
		case "pendiente":
			m.cursor = on("api-pagos")
		case "caido":
			m.cursor = on("infra")
		case "borrar":
			m.cursor, m.confirm, m.input = on("api-pagos"), true, "api-pa"
		case "borrar-limpio":
			m.cursor, m.confirm = on("notas"), true
		case "label":
			m.on = 1
		case "apagar":
			m.cursor, m.stop = on("api-pagos"), true
		case "ayuda":
			m.help = true
		case "abriendo", "fallo":
			nm, _ := m.begin(m.find("web-landing"), false)
			m = nm.(model)
			for range map[string]int{"abriendo": 1, "fallo": 2}[args[1]] {
				nm, _ = m.advance("web-landing")
				m = nm.(model)
			}
			m.flash = ""
		case "crear-proyecto":
			m.on, m.form = 1, model{projects: m.projects, known: m.known, on: 1}.projectForm("")
			m.form.fields[0].val, m.form.fields[2].val = "inventario", "trabajo"
			m.form.fields[3].items, m.form.at = []string{"git@github.com:acme/inventario-api.git"}, 3
			m.form.fields[3].val = "git@github.com:acme/inventario-web.git"
			m.focus = panProjects
		case "crear-workspace":
			m.on, m.project = 1, "pagos"
			m.form = m.workspaceForm()
			m.form.fields[1].val, m.form.fields[3].val, m.form.at = "srv-casa", "fix/login", 3
			m.suggest(m.form)
		case "labels":
			m.focus, m.labels, m.on, m.draft, m.atLabel = panProjects, true, 1, 1, 1
		case "proyecto":
			m.focus, m.on, m.project = panProjects, 1, "pagos"
		case "servidor":
			m.focus, m.on, m.project, m.server = panServers, 1, "pagos", "srv-casa"
		case "buscar-proyecto":
			m.focus, m.typing, m.pfilter, m.project = panProjects, true, "fac", "facturas"
		case "buscar":
			m.on, m.typing, m.filter = 1, true, "pag"
		}
		fmt.Print(m.render())
		return
	}
	m.path = savedPath()
	if _, err := tea.NewProgram(m.load()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
