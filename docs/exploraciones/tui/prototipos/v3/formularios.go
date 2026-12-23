package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Formularios de proyecto y de workspace, en el panel derecho.

type fieldKind int

const (
	text   fieldKind = iota
	choice           // se cambia con ← →
	list             // enter agrega otro; vacío, pasa al siguiente
)

type field struct {
	key, label, hint string
	kind             fieldKind
	val              string
	opts             []string
	items            []string
	fixed            bool
}

type form struct {
	workspace bool   // si no, es de proyecto
	edit      string // proyecto que se edita; vacío es uno nuevo
	fields    []field
	at        int
	err       string
	named     bool // el nombre lo escribió la persona: no se sugiere más
}

func (f *form) get(key string) string {
	for _, x := range f.fields {
		if x.key == key {
			return strings.TrimSpace(x.val)
		}
	}
	return ""
}

func (f *form) icon() int {
	n, _ := strconv.Atoi(f.get("icono"))
	return n
}

func (f *form) field(key string) *field {
	for i := range f.fields {
		if f.fields[i].key == key {
			return &f.fields[i]
		}
	}
	return nil
}

var identities = []string{"personal", "trabajo"}

func (m model) projectForm(edit string) *form {
	p := project{icon: 1 + len(m.projects)%len(iconFiles), idents: identities[:1]}
	for i, l := range m.known {
		if p.label == "" && m.on&(1<<i) != 0 {
			p.label = l
		}
	}
	// Por defecto, la identidad de los proyectos que se están viendo.
	if ids := m.projectIDs(); len(ids) > 1 {
		p.idents = m.projectOf(ids[1]).idents[:1]
	}
	if edit != "" {
		p = m.projectOf(edit)
	}
	idents := identities
	if m.on != 0 {
		idents = slices.Clone(p.idents)
		for _, id := range m.projectIDs()[1:] {
			for _, x := range m.projectOf(id).idents {
				if !slices.Contains(idents, x) {
					idents = append(idents, x)
				}
			}
		}
	}
	var numbers []string
	for i := range iconFiles {
		numbers = append(numbers, strconv.Itoa(i+1))
	}
	f := &form{edit: edit, fields: []field{
		{key: "nombre", label: "nombre", val: p.id, fixed: edit != ""},
		{key: "label", label: "label", val: p.label, hint: "por ejemplo, el cliente"},
		{key: "identidad", label: "identidad", kind: choice, val: p.idents[0], opts: idents},
		{key: "repos", label: "repositorios", kind: list, items: slices.Clone(p.repos), hint: "opcional; ⏎ agrega otro"},
		{key: "icono", label: "ícono", kind: choice, val: strconv.Itoa(p.icon), opts: numbers},
	}}
	if edit != "" {
		f.at = 1
	}
	return f
}

func (m model) workspaceForm() *form {
	ids := m.projectIDs()[1:]
	p, srv := m.project, m.server
	if sel := m.selected(); p == "" && sel >= 0 {
		p = m.wss[sel].project
	}
	if p == "" {
		p = ids[0]
	}
	// Con un filtro, esta máquina y los servidores que ya usan sus proyectos.
	servers := []string{targets[0].id}
	all := m
	all.project = ""
	for _, t := range targets[1:] {
		if m.on == 0 || slices.Contains(all.serverIDs(), t.id) {
			servers = append(servers, t.id)
		}
	}
	if srv == "" {
		srv = servers[0]
	}
	f := &form{workspace: true, fields: []field{
		{key: "proyecto", label: "proyecto", kind: choice, val: p, opts: ids},
		{key: "servidor", label: "servidor", kind: choice, val: srv, opts: servers},
		{key: "identidad", label: "identidad", kind: choice},
		{key: "rama", label: "rama", hint: "opcional: la principal"},
		{key: "nombre", label: "nombre"},
	}}
	if m.project != "" {
		f.at = 1
	}
	m.suggest(f)
	return f
}

// suggest pone lo que depende del proyecto: sus identidades y un nombre libre.
func (m model) suggest(f *form) {
	if !f.workspace {
		return
	}
	id := f.field("identidad")
	id.opts = m.projectOf(f.get("proyecto")).idents
	id.fixed = len(id.opts) == 1
	if id.fixed {
		id.val = id.opts[0]
	} else if !slices.Contains(id.opts, id.val) {
		id.val = "" // con varias, la elige la persona
	}
	if f.named {
		return
	}
	base := f.get("proyecto")
	if b := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(f.get("rama")), "-"), "-"); b != "" {
		base += "-" + b
	}
	name := base
	for n := 2; m.find(name) >= 0; n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	f.field("nombre").val = name
}

func (m model) find(name string) int {
	return slices.IndexFunc(m.wss, func(w workspace) bool { return w.name == name })
}

// move lleva el foco al campo editable siguiente (d = 1) o anterior (d = -1).
func (f *form) move(d int) bool {
	for i := f.at + d; i >= 0 && i < len(f.fields); i += d {
		if !f.fields[i].fixed {
			f.at = i
			return true
		}
	}
	return false
}

func (m model) keyForm(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	x := &f.fields[f.at]
	f.err = ""
	switch k.String() {
	case "esc":
		m.form = nil
		return m, nil
	case "ctrl+s":
		return m.submit()
	case "tab", "down":
		f.move(1)
	case "shift+tab", "up":
		f.move(-1)
	case "enter":
		if x.kind == list && strings.TrimSpace(x.val) != "" {
			x.items, x.val = append(x.items, strings.TrimSpace(x.val)), ""
		} else if !f.move(1) {
			return m.submit()
		}
	case "left", "right":
		if x.kind == choice {
			d := 1
			if k.String() == "left" {
				d = len(x.opts) - 1
			}
			x.val = x.opts[(slices.Index(x.opts, x.val)+d)%len(x.opts)]
			m.suggest(f)
		}
	case "backspace":
		if x.kind == list && x.val == "" && len(x.items) > 0 {
			x.val, x.items = x.items[len(x.items)-1], x.items[:len(x.items)-1]
		} else if r := []rune(x.val); x.kind != choice && len(r) > 0 {
			x.val = string(r[:len(r)-1])
			f.named = f.named || x.key == "nombre"
			m.suggest(f)
		}
	default:
		if x.kind != choice && k.Text != "" {
			x.val += k.Text
			f.named = f.named || x.key == "nombre"
			m.suggest(f)
		}
	}
	return m, nil
}

var validName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (m model) submit() (tea.Model, tea.Cmd) {
	f := m.form
	name := f.get("nombre")
	taken := f.workspace && m.find(name) >= 0 ||
		!f.workspace && f.edit == "" && slices.ContainsFunc(m.projects, func(p project) bool { return p.id == name })
	switch {
	case !validName.MatchString(name):
		f.err = "el nombre lleva minúsculas, números y guiones"
	case taken:
		f.err = "ya existe " + name
	}
	if f.err == "" && f.get("identidad") == "" {
		f.err = "elige una identidad"
		f.at = slices.IndexFunc(f.fields, func(x field) bool { return x.key == "identidad" })
		return m, nil
	}
	if f.err != "" {
		f.at = slices.IndexFunc(f.fields, func(x field) bool { return x.key == "nombre" })
		return m, nil
	}
	m.form = nil
	if f.workspace {
		w := workspace{name: name, project: f.get("proyecto"), target: f.get("servidor"), identity: f.get("identidad"), st: stopped, form: f}
		branch := f.get("rama")
		if branch == "" {
			branch = "main"
		}
		for i, r := range m.projectOf(w.project).repos {
			b := "main"
			if i == 0 {
				b = branch
			}
			w.repos = append(w.repos, repo{name: r[strings.LastIndex(r, "/")+1:], branch: b})
		}
		m.wss = append(slices.Clone(m.wss), w)
		if m.project != w.project {
			m.project = ""
		}
		if m.server != w.target {
			m.server = ""
		}
		m.filter, m.focus = "", panWorkspaces
		return m.begin(len(m.wss)-1, true)
	}
	p := project{id: name, label: f.get("label"), idents: []string{f.get("identidad")}, icon: f.icon()}
	x := f.field("repos")
	p.repos = x.items
	if v := strings.TrimSpace(x.val); v != "" {
		p.repos = append(p.repos, v)
	}
	if p.label != "" && !slices.Contains(m.known, p.label) {
		m.known = append(slices.Clone(m.known), p.label)
	}
	if f.edit != "" {
		old := m.projectOf(name)
		if len(old.idents) > 1 {
			p.idents = append(p.idents, slices.DeleteFunc(slices.Clone(old.idents), func(s string) bool { return s == p.idents[0] })...)
		}
		m.projects = slices.Clone(m.projects)
		m.projects[slices.IndexFunc(m.projects, func(q project) bool { return q.id == name })] = p
		m.flash = name + " guardado"
	} else {
		m.projects = append(slices.Clone(m.projects), p)
		m.flash = name + " creado"
	}
	m.focus = panProjects
	if !m.labelOn(p.label) { // guardar no cambia el filtro
		m.flash += ", fuera del filtro"
		return m, nil
	}
	m.project, m.server, m.cursor = name, "", 0
	return m, nil
}

// formLines dibuja el formulario y dice en qué línea está el campo activo.
func (m model) formLines(iw int) (lines []string, at int) {
	f := m.form
	p := project{id: f.get("nombre"), label: f.get("label"), icon: f.icon()}
	sub := p.label
	if f.workspace {
		p = m.projectOf(f.get("proyecto"))
		sub = p.id + " en " + f.get("servidor")
	}
	title := f.get("nombre")
	if title == "" {
		title = "sin nombre"
	}
	side := []string{fg(p.color()).Bold(true).Render(title), sSub.Render(sub), "", ""}
	lines = []string{""}
	for y := range iconH {
		lines = append(lines, "  "+iconRow(p, y, m.gfx)+"  "+fit(side[y], iw-iconW-4))
	}
	lines = append(lines, "")
	for i, x := range f.fields {
		cur := i == f.at
		st := sSub
		if cur {
			st = sBrand.Bold(true)
		}
		label := st.Render("  " + fit(x.label, 14))
		vw := iw - 18
		for j, it := range x.items {
			if j > 0 {
				label = strings.Repeat(" ", 16)
			}
			lines = append(lines, label+sText.Render(" "+tail(it, vw-2)))
			label = strings.Repeat(" ", 16)
		}
		switch {
		case x.fixed:
			lines = append(lines, label+sMuted.Render(" "+x.val))
		case x.kind == choice && cur:
			lines = append(lines, label+paint(vw, cSel, S("‹ ", sBrand), S(or(x.val, "elige"), sBold), S(" ›", sBrand)))
		case x.kind == choice:
			lines = append(lines, label+sText.Render(" "+or(x.val, "–")))
		case cur:
			v := tail(x.val, vw-3)
			hint := S("", sText)
			if len(v) == 0 {
				hint = S(" "+x.hint, fg(lipgloss.Color("#7F849C")))
			}
			lines = append(lines, label+paint(vw, cSel, S(" "+v, sBold), S("█", sBrand), hint))
		case x.val == "" && len(x.items) == 0:
			lines = append(lines, label+sMuted.Render(" –"))
		case x.val != "":
			lines = append(lines, label+sText.Render(" "+tail(x.val, vw-2)))
		}
		if cur {
			at = len(lines) - 1
		}
	}
	if f.err != "" {
		lines = append(lines, "", "  "+sDanger.Render("✗ "+f.err))
		at = len(lines) - 1
	}
	return lines, at
}

func or(s, empty string) string {
	if s == "" {
		return empty
	}
	return s
}
