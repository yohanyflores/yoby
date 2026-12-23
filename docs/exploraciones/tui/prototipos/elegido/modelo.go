package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Las acciones, los formularios y las confirmaciones, comunes a las dos
// modalidades.

type overlay int

const (
	ovNone overlay = iota
	ovMenu
	ovLabels
	ovStop
	ovAccounts
	ovUpgrade
	ovInbox
	ovResult
	ovDelete
	ovForm
	ovHelp
)

type model struct {
	w, h   int
	gfx    bool
	s      store
	on     uint // labels elegidas
	admin  bool // modalidad: día a día o administrar
	kind   kind
	cur    [kinds]string // lo elegido de cada tipo, por nombre
	q      string        // búsqueda
	typing bool
	col    int     // columna activa al administrar: 0 entidades, 1 lista, 2 detalle
	tab    int     // pestaña del detalle
	sub    int     // fila de la pestaña, si lleva a algo
	hist   []place // por dónde se llegó: esc vuelve un paso
	peek   bool    // en el día a día, el foco está en la ficha de la derecha

	ov      overlay
	draft   uint
	touched bool
	row     int           // en las listas de las ventanas
	mq      string        // lo escrito en el menú de espacio
	pick    string        // la acción elegida en el menú, por nombre y no por lugar
	undo    [kinds]string // lo elegido antes de buscar: esc lo devuelve
	results []result
	redo    string   // qué se reintenta desde el balance
	batch   []string // sobre qué workspaces se confirma
	to      string   // experiencia a la que se pasa
	input   string
	yes     bool
	form    *form
	flash   string
	flashOf string // proyecto del aviso: no se muestra si el filtro lo deja fuera
}

// result es cómo le fue a cada workspace en una acción de a varios.
type result struct{ id, err string }

type place struct {
	admin         bool
	kind          kind
	cur           [kinds]string
	col, tab, sub int
	peek          bool
	row           string // la fila elegida del detalle, por lo que es
}

// visit va a una entidad y recuerda de dónde vino.
func (m model) visit(k kind, id string) model {
	m.hist = append(slices.Clone(m.hist), place{m.admin, m.kind, m.cur, m.col, m.tab, m.sub, m.peek, m.rowKey()})
	m.admin, m.kind, m.col, m.tab, m.sub, m.q, m.typing, m.peek = true, k, 1, 0, 0, "", false, false
	if id != "" {
		m.cur[k] = id
	}
	return m
}

// back deshace el último paso: del detalle a la lista, de ahí a donde se estaba.
func (m model) back() model {
	switch {
	case m.col == 2:
		m.col, m.sub = 1, 0
	case len(m.hist) > 0:
		p := m.hist[len(m.hist)-1]
		m.hist = m.hist[:len(m.hist)-1]
		m.admin, m.kind, m.cur, m.col, m.tab, m.sub, m.peek = p.admin, p.kind, p.cur, p.col, p.tab, p.sub, p.peek
		m = m.toRow(p.row)
	default:
		m.admin = false
	}
	return m
}

// rowKey es la fila elegida del detalle, y toRow la vuelve a encontrar aunque la
// lista se haya reordenado.
func (m model) rowKey() string {
	if secs, tab := m.pane(40); len(secs) > 0 && m.sub < len(secs[tab].links) {
		return secs[tab].links[max(0, m.sub)].key()
	}
	return ""
}

func (m model) toRow(key string) model {
	if secs, tab := m.pane(40); len(secs) > 0 && key != "" {
		m.sub = max(0, slices.IndexFunc(secs[tab].links, func(l link) bool { return l.key() == key }))
	}
	return m
}

// say deja un aviso solo si es de algo que el filtro deja ver: las respuestas
// tardías pueden llegar cuando ya cambió.
func (m model) say(visible bool, text string) model {
	m.flash = ""
	if visible {
		m.flash = text
	}
	return m
}

type iconsMsg struct{}
type stepMsg struct{ id string }

// doneMsg avisa que terminó una operación larga.
type doneMsg struct{ text string }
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

// keepPick deja el menú sobre la misma acción aunque la lista cambie; si ya no
// está, no queda ninguna elegida.
func (m model) keepPick() model {
	if m.ov == ovMenu && m.pick != "" {
		m.row = slices.IndexFunc(m.menu(), func(a action) bool { return a.id+a.name == m.pick })
	}
	return m
}

func (m model) Update(msg tea.Msg) (out tea.Model, done tea.Cmd) {
	var cmd tea.Cmd
	if _, key := msg.(tea.KeyPressMsg); !key {
		// Lo que termina en segundo plano reordena listas: lo elegido se conserva.
		row := m.rowKey()
		defer func() {
			if n, ok := out.(model); ok {
				out = n.toRow(row).keepPick()
			}
		}()
	}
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
			m = m.say(m.srvOn(*s), s.id+map[bool]string{true: " responde", false: " sigue sin responder"}[s.err == ""])
		}
	case doneMsg:
		m.flash = msg.text
	case updatedMsg:
		if a := m.agent(msg.id); a != nil {
			a.updating, a.version = false, bump(a.version)
			m = m.say(m.srvOn(*m.srv(a.server)), a.name+" "+a.version+" en "+a.server)
		}
	case loginMsg:
		m.s.accounts = append(slices.Clone(m.s.accounts), msg.a)
		m = m.use(msg.a)
		m = m.say(m.identOn(*m.ident(msg.a.ident)), m.flash)
	case tea.KeyPressMsg:
		m.flash, m.flashOf = "", ""
		if msg.String() == "ctrl+c" {
			return m, m.quit()
		}
		switch {
		case m.ov != ovNone:
			m, cmd = m.keyOverlay(msg)
		case m.typing:
			m, cmd = m.keySearch(msg)
		case m.admin:
			m, cmd = m.keyAdmin(msg)
		default:
			m, cmd = m.keyDay(msg)
		}
	}
	return m.settled(), cmd
}

// settled deja elegido algo que exista.
func (m model) settled() model {
	for k := range kinds {
		q := ""
		if k == m.active() {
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
	if m.cur[kWs] == "" {
		m.peek = false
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
// Acciones. Una sola lista alimenta el menú de espacio y la barra.

type action struct{ key, name, id string }

// group dice de qué clase es una acción, para encontrarla en el menú sin leerlo
// entero.
func (a action) group(sel string) string {
	switch {
	case strings.HasSuffix(a.id, "-all"):
		return "todos"
	case strings.HasPrefix(a.id, "new"):
		return "crear"
	case strings.HasPrefix(a.id, "go"), strings.HasPrefix(a.id, "to"):
		return "ir a"
	case a.id == "labels", a.id == "help", a.id == "quit", a.id == "validate":
		return "yoby"
	}
	return sel
}

// here son las acciones sobre lo elegido.
func (m model) here() (out []action) {
	add := func(key, name, id string) { out = append(out, action{key, name, id}) }
	k := m.active()
	id := m.cur[k]
	if id == "" {
		if k != kPerf {
			add("n", newTitle[k], "new")
		}
		return out
	}
	switch k {
	case kWs:
		w := *m.ws(id)
		if !w.busy() && !w.creating {
			switch {
			case w.st == unknown:
				add("r", "volver a consultar "+w.server, "ask")
			case w.windows > 0:
				add("enter", "ir a su ventana", "open")
				add("o", "abrir otra ventana", "other")
			case w.st == running:
				add("enter", "abrir ventana", "open")
			default:
				add("enter", "arrancar y abrir", "open")
			}
		} else if w.creating && !w.busy() {
			add("enter", "reintentar", "open")
			add("d", "descartar", "delete")
		}
		add("p", "ir a su proyecto", "project")
		if !w.busy() && !w.creating {
			if w.st != unknown {
				add("c", "cuentas de sus agentes", "accounts")
			}
			add("", "puertos", "tab-red")
			add("", "inbox", "tab-inbox")
			if len(w.inbox) > 0 {
				add("", "limpiar su inbox…", "inbox-clean")
			}
			if w.st == running {
				add("x", "apagar", "stop")
			}
			if w.st != unknown {
				if w.exp != latest {
					add("u", "actualizar experiencia a "+latest, "upgrade")
				} else if w.prev != "" {
					add("", "volver a la experiencia "+w.prev, "rollback")
				}
			}
			add("e", "ajustes", "edit")
			if w.st != unknown {
				add("d", "borrar", "delete")
			}
		}
	case kPerf:
		add("enter", "ver", "enter")
		add("", "fijar las herramientas del perfil", "profile-lock")
		return out
	case kAgent:
		a := *m.agent(id)
		add("enter", "ver sus cuentas", "enter")
		add("u", "actualizar "+a.name, "update")
		if slices.Contains(withAccounts, a.name) {
			add("s", "guardar la cuenta en uso", "acc-save")
			add("+", "agregar otra cuenta", "acc-new")
		}
	default:
		add("enter", map[kind]string{kProj: "sus workspaces", kSrv: "sus workspaces", kID: "sus proyectos"}[k], "enter")
		if k == kSrv {
			add("r", "probar conexión", "ask")
		}
		add("e", "editar", "edit")
		if k == kProj {
			add("", "fijar sus herramientas", "project-lock")
			add("", "importar herramientas del repositorio", "import-mise")
		}
		add("d", "borrar", "delete")
	}
	add("n", newTitle[k], "new")
	return out
}

// menu son las filas del menú de espacio. Escribir filtra: si es la tecla de una
// acción, esa va primero; también encuentra cualquier entidad por su nombre.
func (m model) menu() (out []action) {
	all := m.here()
	k := m.active()
	for i := range kinds {
		if i != k && i != kPerf {
			all = append(all, action{"", newTitle[i], "new" + fmt.Sprint(int(i))})
		}
	}
	if n := len(m.outdated()); n > 0 {
		all = append(all, action{"U", fmt.Sprintf("actualizar la experiencia de todos (%d)", n), "upgrade-all"})
	}
	if n := len(m.lit()); n > 1 {
		all = append(all, action{"X", fmt.Sprintf("apagar todos los encendidos (%d)", n), "stop-all"})
	}
	for _, i := range navOrder() {
		all = append(all, action{"", "ir a " + plural[i], "go" + fmt.Sprint(int(i))})
	}
	all = append(all, action{"", "revisar el catálogo", "validate"})
	all = append(all, action{"f", "elegir labels", "labels"}, action{"?", "ayuda", "help"}, action{"q", "salir", "quit"})
	q := strings.TrimSpace(m.mq)
	if q == "" {
		return all
	}
	for _, a := range all {
		if a.key == q {
			out = append(out, a)
		}
	}
	for _, a := range all {
		if a.key != q && matches(a.name, q) {
			out = append(out, a)
		}
	}
	for i := range kinds {
		for _, id := range m.ids(i, "") {
			if name := singular[i] + " " + id; matches(name, q) {
				out = append(out, action{"", name, "to" + fmt.Sprint(int(i)) + id})
			}
		}
	}
	return out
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
	if strings.HasPrefix(id, "to") {
		to := kind(id[2] - '0')
		if to == kWs && !m.admin {
			m.cur[kWs] = id[3:]
			return m, nil
		}
		return m.visit(to, id[3:]), nil
	}
	if strings.HasPrefix(id, "go") {
		return m.visit(kind(id[2]-'0'), ""), nil
	}
	if len(id) == 4 && strings.HasPrefix(id, "new") {
		return m.newForm(kind(id[3]-'0'), "")
	}
	if tab, ok := strings.CutPrefix(id, "tab-"); ok && k == kWs && sel != "" {
		// En el día a día se ve ahí mismo; al administrar, en el detalle.
		m.col, m.sub, m.peek = 2, 0, !m.admin
		m.tab = max(0, slices.IndexFunc(m.sections(kWs, sel, 40), func(s section) bool { return s.title == tab }))
		return m, nil
	}
	long := func(now, then string) (model, tea.Cmd) {
		m.flash = now + "…"
		return m, tea.Tick(1200*time.Millisecond, func(time.Time) tea.Msg { return doneMsg{then} })
	}
	switch id {
	case "validate":
		return long("revisando el catálogo", "el catálogo es válido")
	case "profile-lock":
		return long("fijando las herramientas del perfil", "herramientas del perfil fijadas")
	case "project-lock":
		return long("fijando las herramientas de "+sel, "herramientas de "+sel+" fijadas")
	case "import-mise":
		return long("leyendo el mise.toml de "+sel, sel+" ya tiene las herramientas de su repositorio")
	case "inbox-clean":
		if w := m.ws(sel); w != nil && len(w.inbox) > 0 {
			m.ov, m.row = ovInbox, 0
		}
	case "quit":
		return m, m.quit()
	case "help":
		m.ov = ovHelp
	case "labels":
		m.ov, m.draft, m.touched, m.row = ovLabels, m.on, false, 0
	case "new":
		return m.newForm(k, "")
	case "edit":
		if sel != "" && k != kAgent {
			return m.newForm(k, sel)
		}
	case "enter":
		return m.enter()
	case "project":
		if w := m.ws(sel); w != nil {
			return m.visit(kProj, w.project), nil
		}
	case "accounts":
		if w := m.ws(sel); w != nil {
			if w.st == unknown {
				m.flash = w.server + " no responde: r vuelve a consultar"
				return m, nil
			}
			m.ov, m.row = ovAccounts, max(0, slices.IndexFunc(m.accountsOf(*w), func(a account) bool { return !a.active }))
		}
	case "acc-save", "acc-new":
		return m.accountForm(id == "acc-new")
	case "update":
		return m.updateAgent(sel)
	case "upgrade", "rollback", "upgrade-all":
		m.batch, m.to = []string{sel}, latest
		if id == "rollback" {
			m.to = m.ws(sel).prev
		} else if id == "upgrade-all" {
			m.batch = m.outdated()
			if len(m.batch) == 0 {
				return m, nil
			}
		}
		m.ov = ovUpgrade
	case "stop", "stop-all":
		m.batch = []string{sel}
		if id == "stop-all" {
			m.batch = m.lit()
			if len(m.batch) == 0 {
				return m, nil
			}
		} else if w := m.ws(sel); w == nil || w.st != running || w.busy() {
			break
		}
		m.ov = ovStop
	case "delete":
		if sel == "" || k == kAgent {
			break
		}
		if w := m.ws(sel); k == kWs && w.creating {
			m.flash, m.flashOf = sel+" descartado", w.project
			return m.remove(k, sel), nil
		}
		m.ov, m.input, m.yes = ovDelete, "", false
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

// enter entra en lo elegido: abre un workspace; de lo demás, va a lo que contiene
// y, si a un proyecto o a un servidor le falta el primer workspace, lo propone.
func (m model) enter() (model, tea.Cmd) {
	id := m.cur[m.kind]
	if id == "" {
		return m.newForm(m.kind, "")
	}
	if m.kind == kWs {
		return m.do("open")
	}
	if m.kind == kPerf {
		m.col, m.tab = 2, 0
		return m, nil
	}
	want := map[kind]string{kProj: "workspaces", kSrv: "workspaces", kID: "proyectos", kAgent: "cuentas"}[m.kind]
	secs := m.sections(m.kind, id, 40)
	i := slices.IndexFunc(secs, func(s section) bool { return s.title == want })
	if len(secs[i].links) == 0 {
		switch m.kind {
		case kProj, kSrv:
			return m.newForm(kWs, "")
		case kAgent:
			if slices.Contains(withAccounts, m.agent(id).name) {
				return m.accountForm(false)
			}
		}
		m.flash = "no hay nada que ver"
		return m, nil
	}
	m.col, m.tab, m.sub = 2, i, 0
	return m, nil
}

// follow usa la fila elegida del detalle.
func (m model) follow(l link) (model, tea.Cmd) {
	if l.use.name != "" {
		return m.use(l.use), nil
	}
	if l.port > 0 {
		w := m.ws(m.cur[kWs])
		w.ports = slices.Clone(w.ports)
		for i := range w.ports {
			if p := &w.ports[i]; p.n == l.port {
				p.on = !p.on
				m.flash = fmt.Sprintf("localhost:%d ya no llega a %s", p.n, w.id)
				if p.on {
					m.flash = fmt.Sprintf("localhost:%d llega a %s", p.n, w.id)
				}
			}
		}
		return m, nil
	}
	if l.kind == kWs {
		m = m.visit(kWs, l.id)
		return m.do("open")
	}
	return m.visit(l.kind, l.id), nil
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

// runBatch apaga o actualiza de a varios. Si uno falla sigue con los demás, y al
// final dice cómo le fue a cada uno. Los que no se pueden consultar no se tocan.
func (m model) runBatch(what string) model {
	m.results, m.redo, m.ov, m.flash = nil, what, ovNone, ""
	for _, id := range m.batch {
		w := m.ws(id)
		if w == nil {
			continue
		}
		if len(m.batch) > 1 && w.busyOnce {
			w.busyOnce = false
			m.results = append(m.results, result{id, "lo está usando otro comando"})
			continue
		}
		if what == "stop" {
			w.turnOff()
		} else {
			w.prev, w.exp = w.exp, m.to
			if w.st == running {
				w.turnOff()
			}
		}
		m.results = append(m.results, result{id, ""})
	}
	if len(m.batch) > 1 {
		m.ov = ovResult
		return m
	}
	m.flash = m.batch[0] + " apagado"
	if what != "stop" {
		m.flash = m.batch[0] + " usa la experiencia " + m.to + " al abrirlo"
	}
	return m
}

func (m model) pending() (out []string) {
	for _, r := range m.results {
		if r.err != "" {
			out = append(out, r.id)
		}
	}
	return out
}

// lost son los workspaces a la vista que no se pueden consultar: una acción de a
// varios no los incluye, y hay que decirlo.
func (m model) lostWs() []string {
	return m.wsOf(func(w workspace) bool { return w.st == unknown })
}

func inboxOld(files []file) (old, all int) {
	for _, f := range files {
		if f.days > 7 {
			old++
		}
	}
	return old, len(files)
}

// aliases son los de ~/.ssh/config, sin los de servidores que el filtro oculta.
func (m model) aliases() (out []string) {
	for _, a := range []string{"srv-casa", "vps-1", "vps-2", "nas"} {
		if !slices.ContainsFunc(m.s.srv, func(s server) bool { return s.ssh == a && !m.srvOn(s) }) {
			out = append(out, a)
		}
	}
	return out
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
		rows := m.menu()
		switch s {
		case "esc":
			m.ov = ovNone
		case "down", "ctrl+n", "ctrl+j":
			m.row = max(0, min(m.row+1, len(rows)-1))
		case "up", "ctrl+p", "ctrl+k":
			m.row = max(m.row-1, 0)
		case "enter":
			if m.row >= 0 && m.row < len(rows) {
				return m.do(rows[m.row].id)
			}
		case "backspace":
			if r := []rune(m.mq); len(r) > 0 {
				m.mq, m.row = string(r[:len(r)-1]), 0
			} else {
				m.ov = ovNone
			}
		default:
			if k.Text != "" {
				m.mq, m.row = m.mq+k.Text, 0
			}
		}
		if rows := m.menu(); m.row >= 0 && m.row < len(rows) {
			m.pick = rows[m.row].id + rows[m.row].name
		}
	case ovAccounts:
		accs := m.accountsOf(*m.ws(m.cur[kWs]))
		switch s {
		case "esc", "c":
			m.ov = ovNone
		case "j", "down":
			m.row = max(0, min(m.row+1, len(accs)-1))
		case "k", "up":
			m.row = max(m.row-1, 0)
		case "enter":
			if m.row < len(accs) {
				m.ov = ovNone
				return m.use(accs[m.row]), nil
			}
		case "s", "+", "n":
			return m.accountForm(s != "s")
		}
	case ovInbox:
		w := m.ws(m.cur[kWs])
		old, all := inboxOld(w.inbox)
		switch s {
		case "esc":
			m.ov = ovNone
		case "j", "down", "k", "up", "tab":
			m.row = 1 - m.row
		case "enter":
			m.ov = ovNone
			n := all
			if m.row == 0 {
				n = old
				w.inbox = slices.DeleteFunc(slices.Clone(w.inbox), func(f file) bool { return f.days > 7 })
			} else {
				w.inbox = nil
			}
			m.flash, m.flashOf = fmt.Sprintf("%d de %d archivos borrados del inbox de %s", n, all, w.id), w.project
		}
	case ovResult:
		switch s {
		case "enter":
			if pending := m.pending(); len(pending) > 0 {
				m.batch = pending
				m = m.runBatch(m.redo)
				break
			}
			m.ov = ovNone
		case "esc":
			m.ov = ovNone
		}
	case ovUpgrade:
		switch s {
		case "enter":
			m = m.runBatch("upgrade")
		case "esc", "n":
			m.ov = ovNone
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
			m.ov, m.q, m.typing, m.hist, m.col, m.sub, m.peek = ovNone, "", false, nil, min(m.col, 1), 0, false
		}
	case ovStop:
		switch s {
		case "enter":
			m = m.runBatch("stop")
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
			m.col, m.sub = min(m.col, 1), 0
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
	multi            // espacio marca; escribir agrega, si no está cerrada
)

type field struct {
	key, label, hint string
	kind             fieldKind
	val              string
	opts             []string
	items            []string
	fixed            bool
	closed           bool // multi: solo entre las opciones
	sub              int  // multi: la opción a la vista
	note             string
}

type form struct {
	kind   kind
	edit   string
	fields []field
	at     int
	err    string
	named  bool
	from   overlay // la ventana desde la que se abrió
	what   string  // en los agentes: «guardar» o «agregar» una cuenta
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
	if k == kPerf {
		return m, nil
	}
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
			p, f.at = m.cur[kProj], 1 // ya está elegido: se empieza por el servidor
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
			if m.on&(1<<i) != 0 {
				p.labels = append(p.labels, l)
			}
		}
		if fixed {
			p = m.proj(edit)
		}
		labels, hiddenLabels := m.shownLabels(p)
		var idents []string
		for _, id := range p.idents {
			if slices.Contains(m.ids(kID, ""), id) {
				idents = append(idents, id)
			}
		}
		labelOpts := m.s.labels
		if m.on != 0 {
			labelOpts = slices.DeleteFunc(slices.Clone(m.s.labels), func(l string) bool { return !m.labelOn(l) })
		}
		note := ""
		if hiddenLabels > 0 {
			note = fmt.Sprintf("y %d fuera del filtro, que se conservan", hiddenLabels)
		}
		f.fields = []field{{key: "nombre", label: "nombre", val: p.id, fixed: fixed}, {key: "labels", label: "labels", kind: multi, items: labels, opts: slices.Clone(labelOpts), hint: "escribe una nueva", note: note},
			{key: "identidad", label: "identidades", kind: multi, items: idents, opts: m.ids(kID, ""), closed: true},
			{key: "repos", label: "repositorios", kind: list, items: slices.Clone(p.repos), hint: "⏎ agrega otro"},
			{key: "icono", label: "ícono", kind: choice, val: fmt.Sprint(p.icon), opts: []string{"1", "2", "3", "4", "5", "6"}}}
	case kSrv:
		s := server{root: "~/yoby"}
		if fixed {
			s = *m.srv(edit)
		}
		// Los alias salen de ~/.ssh/config: no hay que saberlos de memoria.
		f.fields = []field{{key: "nombre", label: "nombre", val: s.id, fixed: fixed},
			{key: "ssh", label: "alias ssh", kind: choice, val: s.ssh, opts: m.aliases(), fixed: fixed && s.ssh == ""},
			{key: "raiz", label: "raíz", val: s.root}}
	case kAgent:
		srvs := m.ids(kSrv, "")
		srv := srvs[0]
		if a := m.agent(m.cur[kAgent]); a != nil && m.admin && m.kind == kAgent {
			srv = a.server
		}
		f.fields = []field{{key: "nombre", label: "agente", kind: choice, val: "claude", opts: []string{"claude", "codex", "agy", "opencode", "pi"}}, {key: "servidor", label: "servidor", kind: choice, val: srv, opts: srvs}}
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

// accountForm guarda la cuenta en uso o agrega otra, que espera a que se inicie
// sesión en un workspace de esa identidad.
func (m model) accountForm(add bool) (model, tea.Cmd) {
	srv, ident, agents, name := "", "", withAccounts, ""
	if k := m.active(); k == kWs && m.cur[kWs] != "" {
		w := m.ws(m.cur[kWs])
		srv, ident, name = w.server, w.ident, "claude"
		if accs := m.accountsOf(*w); m.ov == ovAccounts && m.row < len(accs) {
			name = accs[m.row].agent
		}
	} else if a := m.agent(m.cur[kAgent]); k == kAgent && a != nil {
		srv, name = a.server, a.name
		if accs := m.accounts(func(x account) bool { return x.agent == a.name && x.server == a.server }); len(accs) > 0 {
			ident = accs[min(m.sub, len(accs)-1)].ident
		}
	}
	if srv == "" {
		return m, nil
	}
	// Una cuenta se guarda y se cambia a través de un workspace: solo valen las
	// identidades que tienen uno en ese servidor.
	var idents []string
	for _, id := range m.ids(kID, "") {
		if slices.ContainsFunc(m.s.ws, func(w workspace) bool { return w.server == srv && w.ident == id && m.wsOn(w) }) {
			idents = append(idents, id)
		}
	}
	if len(idents) == 0 {
		m.flash = "hace falta un workspace en " + srv
		return m, nil
	}
	if !slices.Contains(idents, ident) {
		ident = idents[0]
	}
	what := "guardar"
	if add {
		what = "agregar"
	}
	m.form = &form{kind: kAgent, what: what, from: m.ov, at: 3, fields: []field{{key: "agente", label: "agente", kind: choice, val: name, opts: agents}, {key: "servidor", label: "servidor", val: srv, fixed: true},
		{key: "identidad", label: "identidad", kind: choice, val: ident, opts: idents}, {key: "nombre", label: "cuenta", hint: "un nombre para reconocerla"}}}
	m.ov = ovForm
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
		back := ovNone
		if f.from == ovAccounts {
			back = ovAccounts
		}
		m.form, m.ov = nil, back
	case "ctrl+s":
		return m.save()
	case "tab", "down":
		f.step(1)
	case "shift+tab", "up":
		f.step(-1)
	case "enter":
		if x.kind == list && strings.TrimSpace(x.val) != "" {
			x.items, x.val = append(x.items, strings.TrimSpace(x.val)), ""
		} else if x.kind == multi && strings.TrimSpace(x.val) != "" {
			l := strings.TrimSpace(x.val)
			if !slug.MatchString(l) {
				f.err = "minúsculas, números y guiones"
				return m, nil
			}
			if !slices.Contains(x.opts, l) {
				x.opts = append(x.opts, l)
			}
			if !slices.Contains(x.items, l) {
				x.items = append(x.items, l)
			}
			x.val = ""
		} else if !f.step(1) {
			return m.save()
		}
	case "left", "right":
		if x.kind == multi && len(x.opts) > 0 {
			x.sub = (x.sub + map[string]int{"left": len(x.opts) - 1, "right": 1}[s]) % len(x.opts)
		}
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
	case "space":
		switch {
		case x.kind == multi && x.val == "" && len(x.opts) > 0:
			o := x.opts[min(x.sub, len(x.opts)-1)]
			if i := slices.Index(x.items, o); i >= 0 {
				x.items = slices.Delete(slices.Clone(x.items), i, i+1)
			} else {
				x.items = append(slices.Clone(x.items), o)
			}
		case x.kind == text:
			x.val += " "
		}
	default:
		if x.kind != choice && !(x.kind == multi && x.closed) && k.Text != "" {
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
	exists := f.kind < kAgent && []bool{m.ws(id) != nil, m.proj(id).icon > 0, m.srv(id) != nil, m.ident(id) != nil, false}[f.kind]
	switch {
	case f.edit == "" && !slug.MatchString(id):
		return fail("nombre", "minúsculas, números y guiones")
	case f.edit == "" && exists:
		return fail("nombre", "ya existe "+id)
	case f.kind == kProj && len(f.field("identidad").items) == 0 || f.kind == kWs && f.edit == "" && f.get("identidad") == "":
		return fail("identidad", "elige una identidad")
	case f.what != "" && f.get("identidad") == "":
		return fail("identidad", "elige una identidad")
	case f.what != "" && slices.ContainsFunc(m.s.accounts, func(a account) bool {
		return a.agent == f.get("agente") && a.server == f.get("servidor") && a.ident == f.get("identidad") && a.name == id
	}):
		return fail("nombre", "ya hay una cuenta "+id)
	case f.kind == kAgent && f.what == "" && m.agent(id+" · "+f.get("servidor")) != nil:
		return fail("servidor", id+" ya está instalado ahí")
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
		w := workspace{id: id, project: f.get("proyecto"), server: f.get("servidor"), ident: f.get("identidad"), st: stopped, openIn: "panel flotante", downloads: "~/Downloads/yoby/" + id, exp: latest}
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
			m.kind, m.col, m.tab, m.sub = kWs, 1, 0, 0
		}
		return m.begin(id, true)
	case kProj:
		p := project{id: id, labels: f.all("labels"), repos: f.all("repos"), idents: slices.Clone(f.field("identidad").items)}
		fmt.Sscan(f.get("icono"), &p.icon)
		if old := m.proj(id); f.edit != "" {
			// Lo que el filtro no muestra se conserva: reemplazar el conjunto con lo
			// que se ve lo borraría.
			for _, x := range old.idents {
				if !slices.Contains(m.ids(kID, ""), x) {
					p.idents = append(p.idents, x)
				}
			}
			for _, l := range old.labels {
				if m.on != 0 && !m.labelOn(l) {
					p.labels = append(p.labels, l)
				}
			}
		}
		for _, l := range p.labels {
			if !slices.Contains(m.s.labels, l) {
				m.s.labels = append(slices.Clone(m.s.labels), l)
			}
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
		m.srv(id).asking = true
		if m.srvOn(s) {
			m.cur[kSrv] = id
		}
		if m.on != 0 && !m.srvOn(s) {
			m.flash += ", fuera del filtro"
		}
		return m, tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg { return askMsg{id} })
	case kAgent:
		srv := f.get("servidor")
		if f.what == "" {
			a := agent{name: id, server: srv, version: "1.0.0"}
			m.s.agents = append(slices.Clone(m.s.agents), a)
			m.cur[kAgent] = a.id()
			return m.updateAgent(a.id())
		}
		a := account{f.get("agente"), srv, f.get("identidad"), id, true}
		if f.what == "guardar" {
			// Guardar otra vez la misma sesión le cambia el nombre.
			m.s.accounts = slices.Clone(m.s.accounts)
			if i := slices.IndexFunc(m.s.accounts, func(x account) bool {
				return x.active && x.agent == a.agent && x.server == a.server && x.ident == a.ident
			}); i >= 0 {
				m.flash = m.s.accounts[i].name + " ahora se llama " + a.name
				m.s.accounts[i].name = a.name
				return m, nil
			}
			m.s.accounts = append(m.s.accounts, a)
			m.flash = "cuenta " + a.name + " guardada"
			return m, nil
		}
		m.flash = "inicia sesión con " + id + " en " + m.affected(a) + "…"
		return m, tea.Tick(2500*time.Millisecond, func(time.Time) tea.Msg { return loginMsg{a} })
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
