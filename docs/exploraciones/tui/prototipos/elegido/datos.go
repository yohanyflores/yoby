package main

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

// Datos falsos y lo que cada entidad muestra: una fila, una cabecera y
// secciones. Las dos mezclas las acomodan distinto.

type kind int

const (
	kWs kind = iota
	kProj
	kSrv
	kID
	kAgent
	kPerf
	kinds
)

var (
	plural   = []string{"workspaces", "proyectos", "servidores", "identidades", "agentes", "perfil"}
	singular = []string{"workspace", "proyecto", "servidor", "identidad", "agente", "perfil"}
	newTitle = []string{"nuevo workspace", "nuevo proyecto", "nuevo servidor", "nueva identidad", "instalar un agente", ""}
)

// groups ordena las entidades por lo que son. Solo entra lo que tiene vida
// propia: lo que es de un workspace o de un proyecto (puertos, inbox, servicios,
// túneles) va en una pestaña suya, y así esta lista no crece con cada función.
var groups = []struct {
	name  string
	kinds []kind
}{
	{"trabajo", []kind{kWs, kProj}},
	{"máquinas", []kind{kSrv, kAgent}},
	{"tuyo", []kind{kID, kPerf}},
}

func navOrder() (out []kind) {
	for _, g := range groups {
		out = append(out, g.kinds...)
	}
	return out
}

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
	for _, x := range []struct {
		n         int
		one, many string
	}{{r.changes, "archivo sin commitear", "archivos sin commitear"}, {r.unpushed, "commit sin subir", "commits sin subir"}, {r.stashes, "stash", "stashes"}} {
		if x.n == 1 {
			out = append(out, "1 "+x.one)
		} else if x.n > 1 {
			out = append(out, fmt.Sprintf("%d %s", x.n, x.many))
		}
	}
	return out
}

type workspace struct {
	id, project, server, ident string
	st                         state
	windows, used              int // used: minutos desde la última vez
	repos                      []repo
	openIn, downloads          string
	steps                      []string
	step                       int
	creating                   bool
	err, failAt                string
	exp, prev                  string // experiencia actual y anterior
	ports                      []port // los que escuchan en el contenedor
	inbox                      []file
	busyOnce                   bool // para la prueba: lo tiene otro comando la primera vez
}

// turnOff apaga el workspace: con él se van sus ventanas y sus reenvíos.
func (w *workspace) turnOff() {
	w.st, w.windows = stopped, 0
	w.ports = slices.Clone(w.ports)
	for i := range w.ports {
		w.ports[i].on = false
	}
}

func (w workspace) busy() bool { return len(w.steps) > 0 && w.err == "" }
func (w workspace) atRisk() bool {
	return slices.ContainsFunc(w.repos, func(r repo) bool { return len(r.risks()) > 0 })
}

type file struct {
	name string
	days int
}

type port struct {
	n    int
	what string
	on   bool // reenviado a esta máquina
}

type project struct {
	id     string
	icon   int
	labels []string
	idents []string
	repos  []string
}

func (p project) color() color.Color {
	if p.icon < 1 {
		return cSub
	}
	return iconColors[p.icon-1]
}

type server struct {
	id, ssh, root, err string
	asking             bool
}

type identity struct {
	id, gitName, gitMail string
	keys                 []string
}

type store struct {
	ws       []workspace
	proj     []project
	srv      []server
	ids      []identity
	labels   []string
	agents   []agent
	accounts []account
}

func sample() store {
	w := func(id, project, server, ident string, st state, windows, used int, repos ...repo) workspace {
		return workspace{id: id, project: project, server: server, ident: ident, st: st, windows: windows, used: used, repos: repos,
			openIn: "panel flotante", downloads: "~/Downloads/yoby/" + id, exp: latest}
	}
	s := store{
		labels: []string{"acme", "globex", "personal"},
		proj: []project{
			{"yoby", 1, []string{"personal"}, []string{"personal"}, []string{"git@github.com:yohanyflores/yoby.git", "git@github.com:yohanyflores/yoby-docs.git"}},
			{"pagos", 2, []string{"acme"}, []string{"trabajo"}, []string{"git@github.com:acme/pagos-api.git", "git@github.com:acme/pagos-sdk.git"}},
			{"facturas", 6, []string{"acme"}, []string{"trabajo", "acme-ops"}, []string{"git@github.com:acme/facturas.git"}},
			{"landing", 3, []string{"acme"}, []string{"trabajo"}, []string{"git@github.com:acme/landing.git"}},
			{"infra", 4, []string{"globex"}, []string{"globex"}, []string{"git@gitlab.com:globex/infra.git"}},
			{"notas", 5, []string{"personal"}, []string{"personal"}, nil},
		},
		srv: []server{
			{id: "laptop", root: "~/.local/share/yoby"},
			{id: "srv-casa", ssh: "srv-casa", root: "~/yoby"},
			{id: "vps-1", ssh: "vps-1", root: "/opt/yoby", err: "ssh: connect to host vps-1 port 22: Connection timed out"},
		},
		ids: []identity{
			{"personal", "Yohany", "yo@personal.dev", []string{"~/.ssh/id_ed25519"}},
			{"trabajo", "Yohany Flores", "yohany@acme.com", []string{"~/.ssh/acme"}},
			{"acme-ops", "Acme Ops", "ops@acme.com", []string{"~/.ssh/acme-ops"}},
			{"globex", "Y. Flores", "yflores@globex.io", []string{"~/.ssh/globex"}},
		},
		ws: []workspace{
			w("yoby-main", "yoby", "laptop", "personal", running, 1, 4, repo{"yoby", "main", 0, 0, 0}, repo{"yoby-docs", "main", 0, 0, 0}),
			w("api-pagos", "pagos", "srv-casa", "trabajo", running, 0, 130, repo{"pagos-api", "develop", 3, 2, 1}, repo{"pagos-sdk", "main", 0, 0, 0}),
			w("yoby-tui", "yoby", "laptop", "personal", stopped, 0, 1500, repo{"yoby", "tui", 1, 0, 0}),
			w("pagos-local", "pagos", "laptop", "trabajo", stopped, 0, 1700, repo{"pagos-api", "fix-iva", 0, 1, 0}, repo{"pagos-sdk", "main", 0, 0, 0}),
			w("notas", "notas", "laptop", "personal", running, 0, 3000),
			w("web-landing", "landing", "srv-casa", "trabajo", stopped, 0, 7300, repo{"landing", "main", 0, 0, 0}),
			w("infra-prod", "infra", "vps-1", "globex", unknown, 0, 20000),
		},
	}
	s.ws[5].failAt = "levantar el contenedor"
	for _, i := range []int{1, 5, 6} {
		s.ws[i].exp, s.ws[i].prev = "v5", "v4"
	}
	s.ws[0].ports = []port{{8080, "docs", true}}
	s.ws[1].ports = []port{{5173, "vite", true}, {9229, "node inspector", false}}
	s.ws[1].inbox = []file{{"captura.png", 0}, {"query.sql", 1}, {"volcado.csv", 12}}
	s.ws[5].busyOnce = true
	s.agents = []agent{{"claude", "laptop", "2.1.4", false}, {"codex", "laptop", "0.99.1", false}, {"claude", "srv-casa", "2.1.2", false}, {"codex", "srv-casa", "0.98.0", false}, {"claude", "vps-1", "2.0.9", false}}
	s.accounts = []account{
		{"claude", "laptop", "personal", "yohany-max", true}, {"codex", "laptop", "personal", "personal-plus", true}, {"codex", "laptop", "personal", "personal-team", false},
		{"claude", "srv-casa", "trabajo", "acme-pro", true}, {"claude", "srv-casa", "trabajo", "acme-backup", false}, {"codex", "srv-casa", "trabajo", "acme-codex", true},
		{"claude", "laptop", "trabajo", "acme-pro", true}, {"claude", "vps-1", "globex", "globex-corp", true},
	}
	return s
}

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

func matches(s, q string) bool {
	for _, f := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(strings.ToLower(s), f) {
			return false
		}
	}
	return true
}

func (m model) ws(id string) *workspace {
	if i := slices.IndexFunc(m.s.ws, func(x workspace) bool { return x.id == id }); i >= 0 {
		return &m.s.ws[i]
	}
	return nil
}

func (m model) proj(id string) project {
	if i := slices.IndexFunc(m.s.proj, func(x project) bool { return x.id == id }); i >= 0 {
		return m.s.proj[i]
	}
	return project{id: id}
}

func (m model) srv(id string) *server {
	if i := slices.IndexFunc(m.s.srv, func(x server) bool { return x.id == id }); i >= 0 {
		return &m.s.srv[i]
	}
	return nil
}

func (m model) ident(id string) *identity {
	if i := slices.IndexFunc(m.s.ids, func(x identity) bool { return x.id == id }); i >= 0 {
		return &m.s.ids[i]
	}
	return nil
}

// Lo que las labels dejan ver. Un servidor o una identidad no tienen label: se
// ven si los usa algo que se ve.
func (m model) projOn(p project) bool {
	if m.on == 0 {
		return true
	}
	return slices.ContainsFunc(p.labels, m.labelOn)
}

func (m model) labelOn(l string) bool {
	i := slices.Index(m.s.labels, l)
	return i >= 0 && m.on&(1<<i) != 0
}

// shownLabels son las del proyecto que se pueden nombrar, y cuántas quedan fuera
// del filtro.
func (m model) shownLabels(p project) (shown []string, hidden int) {
	for _, l := range p.labels {
		if m.on == 0 || m.labelOn(l) {
			shown = append(shown, l)
		} else {
			hidden++
		}
	}
	return shown, hidden
}

func (m model) wsOn(w workspace) bool { return m.projOn(m.proj(w.project)) }

func (m model) srvOn(s server) bool {
	return m.on == 0 || s.ssh == "" || slices.ContainsFunc(m.s.ws, func(w workspace) bool { return w.server == s.id && m.wsOn(w) })
}

func (m model) identOn(i identity) bool {
	return m.on == 0 || slices.ContainsFunc(m.s.proj, func(p project) bool { return m.projOn(p) && slices.Contains(p.idents, i.id) })
}

// ids son las entidades de un tipo que se ven con las labels y la búsqueda q.
func (m model) ids(k kind, q string) (out []string) {
	switch k {
	case kWs:
		for _, w := range m.s.ws {
			if m.wsOn(w) && matches(w.id+" "+w.project+" "+w.server, q) {
				out = append(out, w.id)
			}
		}
		slices.SortStableFunc(out, func(a, b string) int { return m.ws(a).used - m.ws(b).used })
	case kProj:
		for _, p := range m.s.proj {
			if m.projOn(p) && matches(p.id, q) {
				out = append(out, p.id)
			}
		}
	case kSrv:
		for _, s := range m.s.srv {
			if m.srvOn(s) && matches(s.id+" "+s.ssh, q) {
				out = append(out, s.id)
			}
		}
	case kID:
		for _, i := range m.s.ids {
			if m.identOn(i) && matches(i.id+" "+i.gitMail, q) {
				out = append(out, i.id)
			}
		}
	case kPerf:
		for _, id := range []string{"herramientas", "dotfiles", "carpetas"} {
			if matches(id, q) {
				out = append(out, id)
			}
		}
	case kAgent:
		for _, a := range m.s.agents {
			if s := m.srv(a.server); s != nil && m.srvOn(*s) && matches(a.id(), q) {
				out = append(out, a.id())
			}
		}
	}
	return out
}

func (m model) wsOf(ok func(workspace) bool) (out []string) {
	for _, id := range m.ids(kWs, "") {
		if ok(*m.ws(id)) {
			out = append(out, id)
		}
	}
	return out
}

// usedBy es lo que impide borrar una entidad.
func (m model) usedBy(k kind, id string) (out []string) {
	for _, w := range m.s.ws {
		if k == kProj && w.project == id || k == kSrv && w.server == id || k == kID && w.ident == id {
			out = append(out, "workspace "+w.id)
		}
	}
	for _, p := range m.s.proj {
		if k == kID && slices.Contains(p.idents, id) {
			out = append(out, "proyecto "+p.id)
		}
	}
	return out
}

func dot(w workspace) (string, lipgloss.Style) {
	switch {
	case w.busy():
		return "◌", sBrand
	case w.err != "":
		return "✗", sDanger
	case w.st == running:
		return "●", sOK
	case w.st == stopped:
		return "○", sMuted
	}
	return "?", sWarn
}

func stateText(w workspace) seg {
	d, st := dot(w)
	t := []string{"en marcha", "apagado", "sin datos"}[w.st]
	switch {
	case w.busy() && w.creating:
		t = "creando…"
	case w.busy():
		t = "abriendo…"
	case w.creating:
		t = "no se creó"
	case w.err != "":
		t = "no se abrió"
	}
	return S(d+" "+t, st)
}

func srvState(s server) seg {
	switch {
	case s.asking:
		return S("◌ consultando…", sBrand)
	case s.err != "":
		return S("✗ no responde", sDanger)
	}
	return S("● responde", sOK)
}

func (m model) srvSeg(id string) seg {
	if s := m.srv(id); s != nil && s.err != "" {
		return S(id, sDanger)
	}
	return S(id, sSub)
}

// header es el nombre y lo esencial, con el ícono si la entidad tiene uno.
func (m model) header(k kind, id string, iw int) []string {
	var text []string
	icon, c := 0, color.Color(cText)
	r := func(s seg) string { return s.st.Render(s.t) }
	switch k {
	case kWs:
		w := *m.ws(id)
		p := m.proj(w.project)
		icon, c = p.icon, p.color()
		win := ""
		if w.windows == 1 {
			win = sInfo.Render("  ▣ ventana")
		} else if w.windows > 1 {
			win = sInfo.Render(fmt.Sprintf("  ▣ %d ventanas", w.windows))
		}
		if w.windows == 0 && w.st == running && !w.busy() && iw >= 40 {
			win = sMuted.Render("  sin ventana")
		}
		// La rama distingue a dos workspaces del mismo proyecto.
		who := sMuted.Render("identidad ") + sText.Render(w.ident)
		if len(w.repos) > 0 {
			who = sText.Render(w.repos[0].branch) + sMuted.Render(" · ") + sText.Render(w.ident)
		}
		text = []string{"", r(stateText(w)) + win, sText.Render(w.project) + sMuted.Render(" en ") + r(m.srvSeg(w.server)), who}
	case kProj:
		p := m.proj(id)
		icon, c = p.icon, p.color()
		labels, _ := m.shownLabels(p)
		text = []string{"", sMuted.Render("labels ") + sText.Render(or(strings.Join(labels, ", "), "ninguna")), sMuted.Render("identidad ") + sText.Render(strings.Join(p.idents, ", ")), ""}
	case kSrv:
		s := *m.srv(id)
		text = []string{"", r(srvState(s)), sMuted.Render("ssh ") + sText.Render(or(s.ssh, "no hace falta: es esta máquina")), sMuted.Render("raíz ") + sText.Render(s.root)}
	case kID:
		i := *m.ident(id)
		text = []string{"", sText.Render(i.gitName), sText.Render(i.gitMail), ""}
	case kPerf:
		text = []string{"", sMuted.Render("de tu perfil: valen en todos los workspaces"), "", ""}
	case kAgent:
		a := *m.agent(id)
		v := "versión " + a.version
		if a.updating {
			v = sBrand.Render("◌ actualizando…")
		}
		text = []string{"", sText.Render(v), sMuted.Render("en ") + r(m.srvSeg(a.server)), ""}
	}
	text[0] = fg(c).Bold(true).Render(id)
	lines := []string{""}
	for y := range iconH {
		if icon > 0 {
			lines = append(lines, "  "+iconRow(icon, y, m.gfx)+"  "+fit(text[y], iw-iconW-4))
		} else {
			lines = append(lines, "  "+text[y])
		}
	}
	return append(lines, "")
}

// section es una parte del detalle. Si sus filas llevan a algo, links tiene una
// por línea.
type section struct {
	title string
	lines []string
	links []link
}

// key identifica una fila aunque cambie de lugar.
func (l link) key() string {
	return fmt.Sprint(l.kind, l.id, l.port, l.use.agent, l.use.ident, l.use.name)
}

// link lleva a una entidad, usa una cuenta o reenvía un puerto.
type link struct {
	kind kind
	id   string
	use  account
	port int
}

func (m model) sections(k kind, id string, iw int) (out []section) {
	add := func(title string, lines ...string) { out = append(out, section{title: title, lines: lines}) }
	linked := func(title string, lines []string, links []link, empty string) {
		if len(lines) == 0 {
			lines = []string{"  " + sMuted.Render(empty)}
		}
		out = append(out, section{title, lines, links})
	}
	wsList := func(ids []string) {
		var lines []string
		var links []link
		for _, id := range ids {
			w := *m.ws(id)
			d, st := dot(w)
			lines = append(lines, paint(iw, nil, S("  "+d+" ", st), S(fmt.Sprintf("%-16s", id), sText), S(w.server, sMuted)))
			links = append(links, link{kind: kWs, id: id})
		}
		linked("workspaces", lines, links, "ninguno todavía: ⏎ crea el primero")
	}
	kv := func(k, v string) string { return "  " + sMuted.Render(fmt.Sprintf("%-15s", k)) + sText.Render(v) }
	switch k {
	case kWs:
		w := *m.ws(id)
		if len(w.steps) > 0 {
			title := "abriendo"
			if w.creating {
				title = "creando"
			}
			add(title, stepLines(w, iw)...)
			return out
		}
		if s := m.srv(w.server); s != nil && s.err != "" {
			var lines []string
			for _, l := range wrap(s.err, iw-4) {
				lines = append(lines, "  "+sDanger.Render(l))
			}
			add(w.server+" no responde", lines...)
		} else {
			var lines []string
			for _, r := range w.repos {
				st := S("✓ al día", sOK)
				if len(r.risks()) > 0 {
					st = S("! sin subir", sWarn)
					if iw < 40 {
						st = S("!", sWarn)
					}
				}
				lines = append(lines, paint(iw, nil, S("  "+fmt.Sprintf("%-12s ", r.name), sBold), S(fmt.Sprintf("%-9s ", r.branch), sSub), st))
				for _, x := range r.risks() {
					lines = append(lines, "    "+sWarn.Render(x))
				}
			}
			if len(lines) == 0 {
				lines = append(lines, "  "+sMuted.Render("el proyecto no tiene"))
			}
			add("repos", lines...)
		}
		lines, links := m.accountLines(m.accountsOf(w), iw, true)
		linked("cuentas", lines, links, "ninguna guardada")
		exp := []string{kv("en uso", w.exp)}
		if w.exp != latest {
			exp = []string{"  " + sText.Render(w.exp) + sBrand.Render("  ↑ "+latest+" disponible") + sMuted.Render("  u")}
		} else if w.prev != "" {
			exp = append(exp, kv("anterior", w.prev))
		}
		add("experiencia", exp...)
		var ports []string
		var plinks []link
		for _, p := range w.ports {
			if w.st != running {
				break
			}
			mark, state := S("  ○ ", sMuted), S("", sText)
			if p.on {
				mark, state = S("  ● ", sOK), S("→ aquí", sInfo)
			}
			ports = append(ports, paint(iw, nil, mark, S(fmt.Sprintf("%-6d", p.n), sText), S(fmt.Sprintf("%-15s", p.what), sSub), state))
			plinks = append(plinks, link{port: p.n})
		}
		linked("red", ports, plinks, map[bool]string{true: "ningún puerto escucha", false: "apagado: no hay puertos"}[w.st == running])
		var files []string
		for _, f := range w.inbox {
			files = append(files, paint(iw, nil, S(fmt.Sprintf("  %-16s", f.name), sText), S(map[bool]string{true: "hoy", false: fmt.Sprintf("hace %d d", f.days)}[f.days == 0], sMuted)))
		}
		if len(files) == 0 {
			files = []string{"  " + sMuted.Render("vacío")}
		} else {
			files = append(files, "", "  "+sMuted.Render("⏎ para limpiarlo"))
		}
		add("inbox", files...)
		add("ajustes", kv("identidad", w.ident), kv("último uso", ago(w.used)), kv("abrir rutas en", w.openIn), kv("descargas", w.downloads))
	case kProj:
		p := m.proj(id)
		var lines []string
		for i, r := range p.repos {
			short := strings.TrimSuffix(r[strings.LastIndex(r, ":")+1:], ".git")
			note := ""
			if i == 0 && len(p.repos) > 1 {
				note = "  principal"
			}
			lines = append(lines, "  "+sText.Render(short)+sMuted.Render(note))
		}
		if len(lines) == 0 {
			lines = append(lines, "  "+sMuted.Render("ninguno"))
		}
		add("repos", lines...)
		wsList(m.wsOf(func(w workspace) bool { return w.project == id }))
		add("herramientas", kv("go", "1.27.4"), kv("node", "24.2.0"), "", "  "+sOK.Render("✓ fijadas"))
	case kSrv:
		s := *m.srv(id)
		if s.err != "" && !s.asking {
			var lines []string
			for _, l := range wrap(s.err, iw-4) {
				lines = append(lines, "  "+sDanger.Render(l))
			}
			add("conexión", lines...)
		} else if !s.asking {
			add("conexión", "  "+sOK.Render("✓")+sText.Render(" ssh"), "  "+sOK.Render("✓")+sText.Render(" docker con compose"), "  "+sOK.Render("✓")+sText.Render(" git"))
		}
		wsList(m.wsOf(func(w workspace) bool { return w.server == id }))
	case kID:
		i := *m.ident(id)
		var keys, projs []string
		var links []link
		for _, k := range i.keys {
			keys = append(keys, "  "+sText.Render(k))
		}
		for _, p := range m.s.proj {
			if m.projOn(p) && slices.Contains(p.idents, id) {
				projs = append(projs, "  "+mini(p, nil, m.gfx).t+" "+sText.Render(p.id))
				links = append(links, link{kind: kProj, id: p.id})
			}
		}
		add("llaves", keys...)
		linked("proyectos", projs, links, "ninguno la usa")
	case kPerf:
		switch id {
		case "herramientas":
			add("versiones", kv("gh", "2.83.0"), kv("neovim", "0.12.1"), kv("lazygit", "0.68.0"), "", "  "+sOK.Render("✓ fijadas"))
		case "dotfiles":
			add("archivos", kv("nvim", "~/.config/nvim"), kv("zellij", "~/.config/zellij/config.kdl"), kv("git", "~/.gitconfig"))
		default:
			add("persistentes", kv("por identidad", "~/.config/gh"), kv("por workspace", "~/.local/state/nvim"))
		}
	case kAgent:
		a := *m.agent(id)
		if !slices.Contains(withAccounts, a.name) {
			add("cuentas", "  "+sMuted.Render("este agente no las admite"))
		} else {
			lines, links := m.accountLines(m.accounts(func(x account) bool { return x.agent == a.name && x.server == a.server }), iw, false)
			linked("cuentas", lines, links, "ninguna guardada: s guarda la que está en uso")
		}
		wsList(m.wsOf(func(w workspace) bool { return w.server == a.server }))
	}
	return out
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
		lines = append(lines, "", "  "+keycap("⏎")+sSub.Render(" reintentar"))
	}
	return lines
}

func rule(title string, iw int) string {
	return "  " + sTitle.Render(title) + " " + fg(cBorder).Render(strings.Repeat("─", max(0, iw-lipgloss.Width(title)-5)))
}

// stacked es la cabecera y todas las secciones, una debajo de otra.
func (m model) stacked(k kind, id string, iw int) []string {
	lines := m.header(k, id, iw)
	tight := m.h <= 26 // sin aire entre secciones, para que cada señal de la lista tenga su explicación
	for _, s := range m.sections(k, id, iw) {
		if s.title == "red" || s.title == "inbox" {
			continue // en la vista previa no caben: están en su ficha
		}
		lines = append(append(lines, rule(s.title, iw)), s.lines...)
		if !tight {
			lines = append(lines, "")
		}
	}
	return lines
}

func or(s, empty string) string {
	if s == "" {
		return empty
	}
	return s
}
