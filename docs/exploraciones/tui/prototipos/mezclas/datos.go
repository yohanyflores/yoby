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
	kinds
)

var (
	plural   = []string{"workspaces", "proyectos", "servidores", "identidades"}
	singular = []string{"workspace", "proyecto", "servidor", "identidad"}
	newTitle = []string{"nuevo workspace", "nuevo proyecto", "nuevo servidor", "nueva identidad"}
)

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
}

func (w workspace) busy() bool { return len(w.steps) > 0 && w.err == "" }
func (w workspace) atRisk() bool {
	return slices.ContainsFunc(w.repos, func(r repo) bool { return len(r.risks()) > 0 })
}

type project struct {
	id     string
	icon   int
	label  string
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
	ws     []workspace
	proj   []project
	srv    []server
	ids    []identity
	labels []string
}

func sample() store {
	w := func(id, project, server, ident string, st state, windows, used int, repos ...repo) workspace {
		return workspace{id: id, project: project, server: server, ident: ident, st: st, windows: windows, used: used, repos: repos,
			openIn: "panel flotante", downloads: "~/Downloads/yoby/" + id}
	}
	s := store{
		labels: []string{"acme", "globex", "personal"},
		proj: []project{
			{"yoby", 1, "personal", []string{"personal"}, []string{"git@github.com:yohanyflores/yoby.git", "git@github.com:yohanyflores/yoby-docs.git"}},
			{"pagos", 2, "acme", []string{"trabajo"}, []string{"git@github.com:acme/pagos-api.git", "git@github.com:acme/pagos-sdk.git"}},
			{"facturas", 6, "acme", []string{"trabajo", "acme-ops"}, []string{"git@github.com:acme/facturas.git"}},
			{"landing", 3, "acme", []string{"trabajo"}, []string{"git@github.com:acme/landing.git"}},
			{"infra", 4, "globex", []string{"globex"}, []string{"git@gitlab.com:globex/infra.git"}},
			{"notas", 5, "personal", []string{"personal"}, nil},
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
	i := slices.Index(m.s.labels, p.label)
	return i >= 0 && m.on&(1<<i) != 0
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
			if m.projOn(p) && matches(p.id+" "+p.label, q) {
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

// columns son los títulos y anchos de la tabla de cada tipo; el último ancho se
// queda con lo que sobra.
func columns(k kind) ([]string, []int) {
	switch k {
	case kWs:
		return []string{"WORKSPACE", "ESTADO", "PROYECTO", "SERVIDOR", "USO", ""}, []int{17, 14, 13, 11, 8, 14}
	case kProj:
		return []string{"PROYECTO", "LABEL", "IDENTIDADES", "REPOS", "WORKSPACES"}, []int{17, 12, 20, 8, 10}
	case kSrv:
		return []string{"SERVIDOR", "ESTADO", "SSH", "RAÍZ", "WORKSPACES"}, []int{15, 17, 13, 22, 10}
	}
	return []string{"IDENTIDAD", "CORREO DE GIT", "LLAVES", "PROYECTOS"}, []int{15, 22, 20, 18}
}

func (m model) cells(k kind, id string, cur bool) []seg {
	count := func(n int) string {
		if n == 0 {
			return "–"
		}
		return fmt.Sprint(n)
	}
	switch k {
	case kWs:
		w := *m.ws(id)
		note := S("", sText)
		if w.atRisk() {
			note = S("! sin subir", sWarn)
		} else if w.windows > 0 {
			note = S("▣ ventana", sInfo)
		}
		return []seg{S(id, name(cur)), stateText(w), S(w.project, sSub), m.srvSeg(w.server), S(ago(w.used), sMuted), note}
	case kProj:
		p := m.proj(id)
		return []seg{S("■ "+id, fg(p.color())), S(p.label, sSub), S(strings.Join(p.idents, ", "), sSub), S(count(len(p.repos)), sSub),
			S(count(len(m.wsOf(func(w workspace) bool { return w.project == id }))), sSub)}
	case kSrv:
		s := *m.srv(id)
		ssh := s.ssh
		if ssh == "" {
			ssh = "esta máquina"
		}
		return []seg{S(id, name(cur)), srvState(s), S(ssh, sSub), S(s.root, sSub), S(count(len(m.wsOf(func(w workspace) bool { return w.server == id }))), sSub)}
	}
	i := *m.ident(id)
	var used []string
	for _, p := range m.s.proj {
		if m.projOn(p) && slices.Contains(p.idents, id) {
			used = append(used, p.id)
		}
	}
	return []seg{S(id, name(cur)), S(i.gitMail, sSub), S(strings.Join(i.keys, ", "), sSub), S(strings.Join(used, ", "), sSub)}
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
			win = sInfo.Render("  ▣ con ventana")
		} else if w.windows > 1 {
			win = sInfo.Render(fmt.Sprintf("  ▣ %d ventanas", w.windows))
		}
		text = []string{"", r(stateText(w)) + win, sText.Render(w.project) + sMuted.Render(" en ") + r(m.srvSeg(w.server)), sMuted.Render("identidad ") + sText.Render(w.ident)}
	case kProj:
		p := m.proj(id)
		icon, c = p.icon, p.color()
		text = []string{"", sMuted.Render("label ") + sText.Render(or(p.label, "ninguna")), sMuted.Render("identidad ") + sText.Render(strings.Join(p.idents, ", ")), ""}
	case kSrv:
		s := *m.srv(id)
		text = []string{"", r(srvState(s)), sMuted.Render("ssh ") + sText.Render(or(s.ssh, "no hace falta: es esta máquina")), sMuted.Render("raíz ") + sText.Render(s.root)}
	case kID:
		i := *m.ident(id)
		text = []string{"", sText.Render(i.gitName), sText.Render(i.gitMail), ""}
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

type section struct {
	title string
	lines []string
}

func (m model) sections(k kind, id string, iw int) (out []section) {
	add := func(title string, lines ...string) { out = append(out, section{title, lines}) }
	wsList := func(ids []string) (lines []string) {
		for _, id := range ids {
			w := *m.ws(id)
			d, st := dot(w)
			lines = append(lines, paint(iw, nil, S("  "+d+" ", st), S(fmt.Sprintf("%-16s", id), sText), S(w.server, sMuted)))
		}
		if len(lines) == 0 {
			lines = append(lines, "  "+sMuted.Render("ninguno todavía"))
		}
		return lines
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
			add("repositorios", lines...)
		}
		add("ajustes", kv("último uso", ago(w.used)), kv("abrir rutas en", w.openIn), kv("descargas", w.downloads))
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
		add("repositorios", lines...)
		add("workspaces", wsList(m.wsOf(func(w workspace) bool { return w.project == id }))...)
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
		add("workspaces", wsList(m.wsOf(func(w workspace) bool { return w.server == id }))...)
	case kID:
		i := *m.ident(id)
		var keys, projs []string
		for _, k := range i.keys {
			keys = append(keys, "  "+sText.Render(k))
		}
		for _, p := range m.s.proj {
			if m.projOn(p) && slices.Contains(p.idents, id) {
				projs = append(projs, "  "+fg(p.color()).Render("■ ")+sText.Render(p.id))
			}
		}
		add("llaves ssh en esta máquina", keys...)
		add("proyectos que la usan", projs...)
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
	for _, s := range m.sections(k, id, iw) {
		lines = append(append(append(lines, rule(s.title, iw)), s.lines...), "")
	}
	return lines
}

func or(s, empty string) string {
	if s == "" {
		return empty
	}
	return s
}
