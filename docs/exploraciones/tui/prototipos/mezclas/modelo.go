package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Lo que hacen las dos mezclas: las mismas acciones, formularios y
// confirmaciones. Cada una decide cómo se llega a ellas.

type overlay int

const (
	ovNone overlay = iota
	ovMenu
	ovLabels
	ovStop
	ovDelete
	ovForm
	ovHelp
)

type model struct {
	b      bool // mezcla B
	w, h   int
	gfx    bool
	s      store
	on     uint // labels elegidas
	admin  bool // modalidad: día a día o administrar
	kind   kind
	cur    [kinds]string // lo elegido de cada tipo, por nombre
	q      string        // búsqueda
	typing bool
	page   bool // A: la ficha de una entidad, a pantalla completa
	col    int  // B: columna activa en administrar
	tab    int  // B: pestaña del detalle
	at     int  // B: fila del lanzador

	ov      overlay
	draft   uint
	touched bool
	row     int // en la lista de labels
	input   string
	yes     bool
	form    *form
	flash   string
	flashOf string // proyecto del aviso: no se muestra si el filtro lo deja fuera
}

type iconsMsg struct{}
type stepMsg struct{ id string }
type askMsg struct{ id string }

func (m model) Init() tea.Cmd {
	if m.gfx {
		return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return iconsMsg{} })
	}
	return nil
}

func (m model) quit() tea.Cmd {
	if m.gfx {
		return tea.Sequence(tea.Raw(dropIcons()), tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return nil }), tea.Quit)
	}
	return tea.Quit
}

func (m model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen, v.WindowTitle = true, "yoby"
	return v
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case iconsMsg:
		return m, tea.Raw(sendIcons())
	case stepMsg:
		m, cmd = m.advance(msg.id)
	case askMsg:
		if s := m.srv(msg.id); s != nil {
			s.asking = false
			m.flash = s.id + " responde"
			if s.err != "" {
				m.flash = s.id + " sigue sin responder"
			}
		}
	case tea.KeyPressMsg:
		m.flash, m.flashOf = "", ""
		if msg.String() == "ctrl+c" {
			return m, m.quit()
		}
		switch {
		case m.ov != ovNone:
			m, cmd = m.keyOverlay(msg)
		case m.b:
			m, cmd = m.keyB(msg)
		default:
			m, cmd = m.keyA(msg)
		}
	}
	return m.settled(), cmd
}

// settled deja elegido algo que exista.
func (m model) settled() model {
	for k := range kinds {
		q := ""
		if k == m.kind {
			q = m.q
		}
		if ids := m.ids(k, q); !slices.Contains(ids, m.cur[k]) {
			m.cur[k] = ""
			if len(ids) > 0 {
				m.cur[k] = ids[0]
			}
			if k == kWs && !m.admin && m.q == "" {
				if d := m.day(); len(d) > 0 {
					m.cur[k] = d[0]
				}
			}
		}
	}
	if m.page && m.cur[m.kind] == "" {
		m.page = false
	}
	if m.b && !m.admin && m.q == "" {
		// La fila sigue a su workspace aunque cambie de lugar.
		m.at = max(0, slices.Index(m.day(), m.cur[kWs]))
	}
	return m
}

// day son los workspaces del día a día: los encendidos y después los demás,
// cada grupo por último uso.
func (m model) day() []string {
	on, rest := m.dayGroups()
	return append(on, rest...)
}

func (m model) dayGroups() (on, rest []string) {
	for _, id := range m.ids(kWs, m.q) {
		if w := m.ws(id); w.st == running || w.busy() {
			on = append(on, id)
		} else {
			rest = append(rest, id)
		}
	}
	return on, rest
}

func (m model) move(ids []string, k kind, d int) model {
	if len(ids) > 0 {
		m.cur[k] = ids[max(0, min(slices.Index(ids, m.cur[k])+d, len(ids)-1))]
	}
	return m
}

// ---------------------------------------------------------------------------
// Acciones. Una sola lista alimenta el menú de espacio, la barra y la paleta.

type action struct{ key, name, id string }

// here son las acciones sobre lo elegido; goes, los lugares adonde ir.
func (m model) here() (out []action) {
	add := func(key, name, id string) { out = append(out, action{key, name, id}) }
	k := m.active()
	if id := m.cur[k]; id != "" {
		switch k {
		case kWs:
			w := *m.ws(id)
			switch {
			case w.busy():
			case w.creating:
				add("enter", "reintentar", "open")
				add("d", "descartar", "delete")
			default:
				switch {
				case w.st == unknown:
					add("r", "reintentar", "ask")
				case w.windows > 0:
					add("enter", "ir a su ventana", "open")
					add("o", "abrir otra ventana", "other")
				case w.st == running:
					add("enter", "abrir ventana", "open")
				default:
					add("enter", "arrancar y abrir", "open")
				}
				if w.st == running {
					add("x", "apagar", "stop")
				}
				add("e", "ajustes", "edit")
				if w.st != unknown {
					add("d", "borrar", "delete")
				}
			}
		case kSrv:
			add("r", "probar conexión", "ask")
			add("e", "editar", "edit")
			add("d", "borrar", "delete")
		default:
			add("e", "editar", "edit")
			add("d", "borrar", "delete")
		}
	}
	add("n", newTitle[k], "new")
	return out
}

func (m model) goes() []action {
	return []action{{"w", "workspaces", "go0"}, {"p", "proyectos", "go1"}, {"s", "servidores", "go2"}, {"i", "identidades", "go3"},
		{"f", "elegir labels", "labels"}, {"?", "ayuda", "help"}, {"q", "salir", "quit"}}
}

// active es el tipo sobre el que actúan las teclas.
func (m model) active() kind {
	if m.admin {
		return m.kind
	}
	return kWs
}

func (m model) do(id string) (model, tea.Cmd) {
	k := m.active()
	sel := m.cur[k]
	m.ov = ovNone
	switch id {
	case "quit":
		return m, m.quit()
	case "help":
		m.ov = ovHelp
	case "labels":
		m.ov, m.draft, m.touched, m.row = ovLabels, m.on, false, 0
	case "go0", "go1", "go2", "go3":
		m.admin, m.kind, m.page, m.q, m.typing, m.tab, m.col = true, kind(id[2]-'0'), false, "", false, 0, 1
	case "new0", "new1", "new2", "new3":
		return m.newForm(kind(id[3]-'0'), "")
	case "new":
		return m.newForm(k, "")
	case "edit":
		if sel != "" {
			return m.newForm(k, sel)
		}
	case "delete":
		if sel == "" {
			break
		}
		if w := m.ws(sel); k == kWs && w.creating {
			m.flash, m.flashOf = sel+" descartado", w.project
			return m.remove(k, sel), nil
		}
		m.ov, m.input, m.yes = ovDelete, "", false
	case "stop":
		if w := m.ws(sel); w != nil && w.st == running && !w.busy() {
			m.ov = ovStop
		}
	case "ask":
		s := m.srv(sel)
		if k == kWs && sel != "" {
			s = m.srv(m.ws(sel).server)
		}
		if s != nil && !s.asking {
			s.asking = true
			id := s.id
			m.flash = "consultando " + id + "…"
			return m, tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg { return askMsg{id} })
		}
	case "open", "other":
		w := m.ws(sel)
		switch {
		case w == nil || w.busy():
		case w.creating:
			return m.begin(sel, true)
		case w.st == unknown:
			m.flash = w.server + " no responde"
		case id == "open" && w.windows > 0:
			m.flash = "te lleva a la ventana de " + sel
		default:
			return m.begin(sel, false)
		}
	}
	return m, nil
}

func tick(id string) tea.Cmd {
	return tea.Tick(700*time.Millisecond, func(time.Time) tea.Msg { return stepMsg{id} })
}

func (m model) begin(id string, creating bool) (model, tea.Cmd) {
	w := m.ws(id)
	w.steps, w.step, w.err, w.creating = nil, 0, "", creating
	if s := m.srv(w.server); s != nil && s.ssh != "" {
		w.steps = append(w.steps, "conectar con "+w.server)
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
	return m, tick(id)
}

func (m model) advance(id string) (model, tea.Cmd) {
	w := m.ws(id)
	if w == nil || !w.busy() {
		return m, nil
	}
	m.flashOf = w.project
	if s := m.srv(w.server); s != nil && s.err != "" {
		w.err = s.err
	} else if w.steps[w.step] == w.failAt {
		w.err, w.failAt = "Docker no respondió a tiempo en "+w.server, ""
	}
	if w.err != "" {
		m.flash = map[bool]string{true: "no se pudo crear ", false: "no se pudo abrir "}[w.creating] + id
		return m, nil
	}
	if w.step++; w.step < len(w.steps) {
		return m, tick(id)
	}
	if w.creating {
		m.flash = id + " creado"
	} else {
		w.st, w.used = running, 0
		w.windows++
		m.flash = "se abrió la ventana de " + id
	}
	w.steps, w.creating = nil, false
	return m, nil
}

func (m model) remove(k kind, id string) model {
	switch k {
	case kWs:
		m.s.ws = slices.DeleteFunc(slices.Clone(m.s.ws), func(x workspace) bool { return x.id == id })
	case kProj:
		m.s.proj = slices.DeleteFunc(slices.Clone(m.s.proj), func(x project) bool { return x.id == id })
	case kSrv:
		m.s.srv = slices.DeleteFunc(slices.Clone(m.s.srv), func(x server) bool { return x.id == id })
	case kID:
		m.s.ids = slices.DeleteFunc(slices.Clone(m.s.ids), func(x identity) bool { return x.id == id })
	}
	return m
}

// ---------------------------------------------------------------------------
// Ventanas encima: menú, labels, confirmaciones y formularios.

func (m model) keyOverlay(k tea.KeyPressMsg) (model, tea.Cmd) {
	s := k.String()
	switch m.ov {
	case ovHelp:
		m.ov = ovNone
	case ovMenu:
		m.ov = ovNone
		for _, a := range append(m.here(), m.goes()...) {
			if a.key == s {
				return m.do(a.id)
			}
		}
	case ovLabels:
		switch s {
		case "esc", "f":
			m.ov = ovNone
		case "j", "down":
			m.row = min(m.row+1, len(m.s.labels))
		case "k", "up":
			m.row = max(m.row-1, 0)
		case "space":
			m.touched = true
			if m.row == 0 {
				m.draft = 0
			} else {
				m.draft ^= 1 << (m.row - 1)
			}
		case "enter":
			switch {
			case m.touched:
				m.on = m.draft
			case m.row == 0:
				m.on = 0
			default:
				m.on = 1 << (m.row - 1)
			}
			m.ov, m.q, m.typing, m.page, m.at = ovNone, "", false, false, 0
		}
	case ovStop:
		switch s {
		case "enter":
			w := m.ws(m.cur[kWs])
			w.st, w.windows, m.ov, m.flash, m.flashOf = stopped, 0, ovNone, w.id+" apagado", w.project
		case "esc", "n":
			m.ov = ovNone
		}
	case ovDelete:
		kd := m.active()
		id := m.cur[kd]
		del := false
		typed := kd == kWs && m.ws(id).atRisk()
		switch {
		case s == "esc", len(m.usedBy(kd, id)) > 0:
			m.ov = ovNone
		case typed && s == "enter":
			del = m.input == id
		case typed && s == "backspace":
			m.input = m.input[:max(0, len(m.input)-1)]
		case typed && len(k.Text) == 1:
			m.input += k.Text
		case typed:
		case s == "left", s == "right", s == "tab", s == "h", s == "l":
			m.yes = !m.yes
		case s == "enter":
			del, m.ov = m.yes, ovNone
		}
		if del {
			m.ov, m.flash = ovNone, id+" borrado"
			m = m.remove(kd, id)
			m.page = false
		}
	case ovForm:
		return m.keyForm(k)
	}
	return m, nil
}

type fieldKind int

const (
	text   fieldKind = iota
	choice           // ← → cambia
	list             // enter agrega otro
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
	kind   kind
	edit   string
	fields []field
	at     int
	err    string
	named  bool
}

func (f *form) field(key string) *field {
	return &f.fields[slices.IndexFunc(f.fields, func(x field) bool { return x.key == key })]
}
func (f *form) get(key string) string { return strings.TrimSpace(f.field(key).val) }

func (f *form) all(key string) []string {
	x := f.field(key)
	if v := strings.TrimSpace(x.val); v != "" {
		return append(slices.Clone(x.items), v)
	}
	return x.items
}

func (m model) newForm(k kind, edit string) (model, tea.Cmd) {
	f := &form{kind: k, edit: edit}
	fixed := edit != ""
	switch k {
	case kWs:
		if fixed {
			w := m.ws(edit)
			f.fields = []field{{key: "nombre", label: "nombre", val: edit, fixed: true},
				{key: "abrir", label: "abrir rutas en", kind: choice, val: w.openIn, opts: []string{"panel flotante", "panel derecho", "panel abajo", "pestaña"}},
				{key: "descargas", label: "descargas", val: w.downloads}}
			break
		}
		projs := m.ids(kProj, "")
		if len(projs) == 0 {
			m, cmd := m.newForm(kProj, "")
			m.flash = "un workspace necesita un proyecto"
			return m, cmd
		}
		p := projs[0]
		if m.admin && m.kind == kProj && m.cur[kProj] != "" {
			p = m.cur[kProj]
		} else if id := m.cur[kWs]; id != "" {
			p = m.ws(id).project
		}
		srvs := m.ids(kSrv, "")
		srv := srvs[0]
		if m.admin && m.kind == kSrv && m.cur[kSrv] != "" {
			srv = m.cur[kSrv]
		}
		f.fields = []field{{key: "proyecto", label: "proyecto", kind: choice, val: p, opts: projs}, {key: "servidor", label: "servidor", kind: choice, val: srv, opts: srvs},
			{key: "identidad", label: "identidad", kind: choice}, {key: "rama", label: "rama", hint: "opcional"}, {key: "nombre", label: "nombre"}}
		m.suggest(f)
	case kProj:
		p := project{icon: 1 + len(m.s.proj)%len(iconFiles)}
		for i, l := range m.s.labels {
			if p.label == "" && m.on&(1<<i) != 0 {
				p.label = l
			}
		}
		if fixed {
			p = m.proj(edit)
		}
		ident := ""
		if len(p.idents) > 0 {
			ident = p.idents[0]
		}
		f.fields = []field{{key: "nombre", label: "nombre", val: p.id, fixed: fixed}, {key: "label", label: "label", val: p.label, hint: "p. ej. el cliente"},
			{key: "identidad", label: "identidad", kind: choice, val: ident, opts: m.ids(kID, "")},
			{key: "repos", label: "repositorios", kind: list, items: slices.Clone(p.repos), hint: "⏎ agrega otro"},
			{key: "icono", label: "ícono", kind: choice, val: fmt.Sprint(p.icon), opts: []string{"1", "2", "3", "4", "5", "6"}}}
	case kSrv:
		s := server{root: "~/yoby"}
		if fixed {
			s = *m.srv(edit)
		}
		// Los alias salen de ~/.ssh/config: no hay que saberlos de memoria.
		f.fields = []field{{key: "nombre", label: "nombre", val: s.id, fixed: fixed},
			{key: "ssh", label: "alias ssh", kind: choice, val: s.ssh, opts: []string{"srv-casa", "vps-1", "vps-2", "nas"}, fixed: fixed && s.ssh == ""},
			{key: "raiz", label: "raíz", val: s.root}}
	case kID:
		i := identity{}
		if fixed {
			i = *m.ident(edit)
		}
		f.fields = []field{{key: "nombre", label: "nombre", val: i.id, fixed: fixed}, {key: "git", label: "nombre en git", val: i.gitName}, {key: "correo", label: "correo en git", val: i.gitMail},
			{key: "llaves", label: "llaves ssh", kind: list, items: slices.Clone(i.keys), hint: "~/.ssh/…"}}
	}
	if f.fields[0].fixed {
		f.at = 1
	}
	m.form, m.ov = f, ovForm
	return m, nil
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// suggest completa lo que depende del proyecto.
func (m model) suggest(f *form) {
	if f.kind != kWs || f.edit != "" {
		return
	}
	id := f.field("identidad")
	id.opts = m.proj(f.get("proyecto")).idents
	id.fixed = len(id.opts) == 1
	if id.fixed {
		id.val = id.opts[0]
	} else if !slices.Contains(id.opts, id.val) {
		id.val = ""
	}
	if f.named {
		return
	}
	base := f.get("proyecto")
	if b := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(f.get("rama")), "-"), "-"); b != "" {
		base += "-" + b
	}
	name := base
	for n := 2; m.ws(name) != nil; n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	f.field("nombre").val = name
}

func (f *form) step(d int) bool {
	for i := f.at + d; i >= 0 && i < len(f.fields); i += d {
		if !f.fields[i].fixed {
			f.at = i
			return true
		}
	}
	return false
}

func (m model) keyForm(k tea.KeyPressMsg) (model, tea.Cmd) {
	f := m.form
	x := &f.fields[f.at]
	f.err = ""
	switch s := k.String(); s {
	case "esc":
		m.form, m.ov = nil, ovNone
	case "ctrl+s":
		return m.save()
	case "tab", "down":
		f.step(1)
	case "shift+tab", "up":
		f.step(-1)
	case "enter":
		if x.kind == list && strings.TrimSpace(x.val) != "" {
			x.items, x.val = append(x.items, strings.TrimSpace(x.val)), ""
		} else if !f.step(1) {
			return m.save()
		}
	case "left", "right":
		if x.kind == choice && len(x.opts) > 0 {
			i := slices.Index(x.opts, x.val) + 1
			if s == "left" {
				i = max(0, i-1) + len(x.opts) - 1
			}
			x.val = x.opts[i%len(x.opts)]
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

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (m model) save() (model, tea.Cmd) {
	f := m.form
	fail := func(key, msg string) (model, tea.Cmd) {
		f.err = msg
		f.at = slices.IndexFunc(f.fields, func(x field) bool { return x.key == key })
		return m, nil
	}
	id := f.get("nombre")
	exists := []bool{m.ws(id) != nil, m.proj(id).icon > 0, m.srv(id) != nil, m.ident(id) != nil}[f.kind]
	switch {
	case f.edit == "" && !slug.MatchString(id):
		return fail("nombre", "minúsculas, números y guiones")
	case f.edit == "" && exists:
		return fail("nombre", "ya existe "+id)
	case (f.kind == kProj || f.kind == kWs && f.edit == "") && f.get("identidad") == "":
		return fail("identidad", "elige una identidad")
	case f.kind == kSrv && !f.field("ssh").fixed && f.get("ssh") == "":
		return fail("ssh", "elige un alias de ~/.ssh/config")
	}
	m.form, m.ov = nil, ovNone
	verb := map[bool]string{true: " guardado", false: " creado"}[f.edit != ""]
	m.flash = id + verb
	switch f.kind {
	case kWs:
		if f.edit != "" {
			w := m.ws(id)
			w.openIn, w.downloads = f.get("abrir"), f.get("descargas")
			break
		}
		w := workspace{id: id, project: f.get("proyecto"), server: f.get("servidor"), ident: f.get("identidad"), st: stopped, openIn: "panel flotante", downloads: "~/Downloads/yoby/" + id}
		for i, r := range m.proj(w.project).repos {
			b := "main"
			if i == 0 {
				b = or(f.get("rama"), "main")
			}
			w.repos = append(w.repos, repo{name: strings.TrimSuffix(r[strings.LastIndex(r, "/")+1:], ".git"), branch: b})
		}
		m.s.ws = append(slices.Clone(m.s.ws), w)
		m.cur[kWs], m.q, m.flash = id, "", ""
		if m.admin {
			m.kind, m.page = kWs, false
		}
		return m.begin(id, true)
	case kProj:
		p := project{id: id, label: f.get("label"), repos: f.all("repos"), idents: []string{f.get("identidad")}}
		fmt.Sscan(f.get("icono"), &p.icon)
		if old := m.proj(id); f.edit != "" {
			for _, x := range old.idents {
				if !slices.Contains(p.idents, x) {
					p.idents = append(p.idents, x)
				}
			}
		}
		if p.label != "" && !slices.Contains(m.s.labels, p.label) {
			m.s.labels = append(slices.Clone(m.s.labels), p.label)
		}
		if f.edit != "" {
			m.s.proj = slices.Clone(m.s.proj)
			m.s.proj[slices.IndexFunc(m.s.proj, func(x project) bool { return x.id == id })] = p
		} else {
			m.s.proj = append(slices.Clone(m.s.proj), p)
		}
		if !m.projOn(p) {
			m.flash += ", fuera del filtro"
		} else {
			m.cur[kProj] = id
		}
	case kSrv:
		s := server{id: id, ssh: f.get("ssh"), root: f.get("raiz")}
		if s.ssh == "vps-1" {
			s.err = "ssh: connect to host vps-1 port 22: Connection timed out"
		}
		if f.edit != "" {
			*m.srv(id) = s
		} else {
			m.s.srv = append(slices.Clone(m.s.srv), s)
		}
		// Guardar prueba la conexión: enterarse ahora, no al crear el workspace.
		m.srv(id).asking, m.cur[kSrv] = true, id
		if m.on != 0 && !m.srvOn(s) {
			m.flash += ", fuera del filtro"
		}
		return m, tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg { return askMsg{id} })
	case kID:
		i := identity{id: id, gitName: f.get("git"), gitMail: f.get("correo"), keys: f.all("llaves")}
		if f.edit != "" {
			*m.ident(id) = i
		} else {
			m.s.ids = append(slices.Clone(m.s.ids), i)
		}
		if m.on != 0 && !m.identOn(i) {
			m.flash += ", fuera del filtro"
		}
		m.cur[kID] = id
	}
	return m, nil
}
