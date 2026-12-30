package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Administrar (design.md, decisiones 1, 2 y 8): un modo aparte del día a día,
// con un panel de entidades, la lista de la elegida y su ficha. Cada modo
// conserva lo suyo: lo elegido y la búsqueda.

// adminKind es una entidad de administrar.
type adminKind int

// Las entidades van en el orden del panel: J K las recorren así.
const (
	kindWorkspaces adminKind = iota
	kindProjects
	kindTargets
	kindAgents
	kindIdentities
	kindProfile
)

// adminGroups son los grupos del panel, en orden.
var adminGroups = []struct {
	name  string
	kinds []adminKind
}{
	{"trabajo", []adminKind{kindWorkspaces, kindProjects}},
	{"máquinas", []adminKind{kindTargets, kindAgents}},
	{"tuyo", []adminKind{kindIdentities, kindProfile}},
}

// adminKinds son las entidades en el orden del panel.
func adminKinds() []adminKind {
	var out []adminKind
	for _, g := range adminGroups {
		out = append(out, g.kinds...)
	}
	return out
}

func (k adminKind) String() string {
	return [...]string{"workspaces", "proyectos", "servidores", "agentes", "identidades", "perfil"}[k]
}

// singular es el nombre de una fila de la entidad.
func (k adminKind) singular() string {
	return [...]string{"workspace", "proyecto", "servidor", "agente", "identidad", "perfil"}[k]
}

// adminTabs son las pestañas de la ficha de un proyecto, un servidor, un
// agente o una identidad.
func (k adminKind) tabs() []string {
	switch k {
	case kindProjects:
		return []string{"repositorios", "identidades", "workspaces", "herramientas"}
	case kindTargets:
		return []string{"conexión", "workspaces"}
	case kindAgents:
		return []string{"servidores"}
	case kindIdentities:
		return []string{"llaves", "proyectos"}
	case kindProfile:
		return []string{"herramientas", "dotfiles", "carpetas"}
	}
	return nil
}

// shortTabs son los nombres cortos de las pestañas, para cuando no entran
// todas (80 columnas); nil si no hacen falta.
func (k adminKind) shortTabs() []string {
	if k == kindProjects {
		return []string{"repos", "ident.", "ws", "herramientas"}
	}
	return nil
}

// rowTab dice si la pestaña tab de la ficha elige filas con ↑↓: los
// workspaces de un servidor o de un proyecto, y los servidores de un agente.
func (k adminKind) rowTab(tab int) bool {
	return k == kindTargets && tab == 1 || k == kindProjects && tab == 2 || k == kindAgents && tab == 0
}

// adminState es lo de administrar: la entidad, la columna, lo elegido y la
// búsqueda de cada entidad, y la ficha.
type adminState struct {
	kind adminKind
	// col es la columna: 0 el panel, 1 la lista, 2 la ficha.
	col int
	sel map[adminKind]string
	top int
	// query es lo que se busca en la lista; searching, si se escribe.
	query     string
	queryBack int
	searching bool
	before    string
	// tab y row son la pestaña y la fila de la ficha de un servidor o una
	// identidad.
	tab, row int
	// jump es el workspace abierto desde la ficha de un servidor: esc
	// vuelve a ella.
	jump *adminJump
	// pick es lo recién guardado, que queda elegido cuando llega la
	// lectura siguiente.
	pick *adminPick
}

// adminJump es el workspace abierto desde la ficha de from, de la entidad
// kind: esc vuelve a ella.
type adminJump struct {
	ws, from string
	kind     adminKind
}

type adminPick struct {
	kind adminKind
	id   string
}

// adminData son los servidores, las identidades y los proyectos del
// catálogo, sin filtro: el manager filtra (decisión 8).
type adminData struct {
	loaded, loading bool
	seq             uint64
	// err es por qué no se pudo leer; su texto se arma al dibujar, con el
	// filtro de ese momento.
	err  error
	opts formOptions
	// agents son los agentes definidos, de yoby y del catálogo.
	agents []commands.AgentListEntry
}

// adminLoadedMsg es la lectura de los datos de administrar.
type adminLoadedMsg struct {
	seq    uint64
	opts   formOptions
	agents []commands.AgentListEntry
	err    error
}

// toggleAdmin pasa del día a día a administrar y vuelve, conservando en
// cada uno lo elegido y su búsqueda.
func (m *model) toggleAdmin() tea.Cmd {
	m.closeFicha()
	m.notice = ""
	if m.adminOn {
		m.adminOn, m.adm.jump, m.adm.searching = false, nil, false
		m.adm.col = min(m.adm.col, 1)
		m.mode = modeList
		m.fixSelection()
		return nil
	}
	m.adminOn = true
	if m.adm.sel == nil {
		m.adm.sel = map[adminKind]string{}
		m.adm.col = 1
	}
	m.mode = modeAdmin
	m.adminFix()
	return tea.Batch(m.loadAdmin(), m.enterKind())
}

// loadAdmin lee los servidores, las identidades y los proyectos en segundo
// plano.
func (m *model) loadAdmin() tea.Cmd {
	m.seq++
	m.ad.seq, m.ad.loading = m.seq, true
	seq, ctx, cmds := m.seq, m.ctx, m.cmds
	return m.background(func() tea.Msg {
		var o formOptions
		projects, err := cmds.Projects(ctx)
		if err != nil {
			return adminLoadedMsg{seq: seq, err: err}
		}
		targets, err := cmds.TargetList(ctx)
		if err != nil {
			return adminLoadedMsg{seq: seq, err: err}
		}
		idents, err := cmds.IdentityList(ctx)
		if err != nil {
			return adminLoadedMsg{seq: seq, err: err}
		}
		// Los agentes definidos, sin conectarse a ningún servidor.
		agents, err := cmds.AgentList(ctx, commands.AgentListOptions{NoState: true})
		if err != nil {
			return adminLoadedMsg{seq: seq, err: err}
		}
		o.projects, o.targets, o.identities = projects.Projects, targets.Targets, idents.Identities
		return adminLoadedMsg{seq: seq, opts: o, agents: agents.Agents}
	})
}

// adminErrText es por qué no se pudo leer el catálogo, sin nombrar lo que
// el filtro de ahora oculta.
func (m *model) adminErrText() string {
	code, text, catalog := "", m.ad.err.Error(), false
	if e, ok := commands.AsError(m.ad.err); ok {
		code, text, catalog = e.Code, e.Message, catalogError(e)
	}
	return "No se pudo leer el catálogo: " + m.adminPrivate(text, code, catalog, "yoby catalog validate")
}

// reloadAdmin vuelve a leer los datos de administrar, si está a la vista.
func (m *model) reloadAdmin() tea.Cmd {
	if !m.adminOn {
		return nil
	}
	return m.loadAdmin()
}

func (m *model) adminLoaded(msg adminLoadedMsg) tea.Cmd {
	if msg.seq != m.ad.seq {
		return nil
	}
	m.ad.loading = false
	if msg.err != nil {
		m.ad.err = msg.err
		return nil
	}
	m.ad.loaded, m.ad.err, m.ad.opts, m.ad.agents = true, nil, msg.opts, msg.agents
	if p := m.adm.pick; p != nil {
		m.adm.pick = nil
		if slices.Contains(m.adminRows(p.kind), p.id) {
			m.adm.sel[p.kind] = p.id
			if p.kind == m.adm.kind {
				m.adm.tab, m.adm.row = 0, 0
			}
		}
	}
	m.adminFix()
	// Los íconos de los proyectos sin workspaces, y las versiones de los
	// agentes en los servidores que todavía no se consultaron.
	cmds := []tea.Cmd{m.loadProjectIcons()}
	if m.adm.kind == kindAgents {
		cmds = append(cmds, m.queryAgents(false))
	}
	return tea.Batch(cmds...)
}

// Visibilidad de administrar (decisión 8): la regla de --label, sin la
// excepción de los formularios.

// admProject es el proyecto id, con sus labels.
func (m *model) admProject(id string) *project {
	for _, p := range m.ad.opts.projects {
		if p.ID == id {
			return &project{id: p.ID, labels: p.Labels}
		}
	}
	return m.projects[id]
}

// admWsProject es el proyecto del workspace ws.
func (m *model) admWsProject(ws string) string {
	for _, p := range m.ad.opts.projects {
		if slices.Contains(p.Workspaces, ws) {
			return p.ID
		}
	}
	if e := m.entries[ws]; e != nil {
		return e.project
	}
	return ""
}

// admWsShown dice si el workspace ws está a la vista con el filtro.
func (m *model) admWsShown(ws string) bool {
	if len(m.filter) == 0 {
		return true
	}
	return inFilter(m.admProject(m.admWsProject(ws)), m.filter)
}

func (m *model) admTarget(id string) *commands.TargetListItem {
	for i := range m.ad.opts.targets {
		if m.ad.opts.targets[i].ID == id {
			return &m.ad.opts.targets[i]
		}
	}
	return nil
}

func (m *model) admIdentity(id string) *commands.IdentityListItem {
	for i := range m.ad.opts.identities {
		if m.ad.opts.identities[i].ID == id {
			return &m.ad.opts.identities[i]
		}
	}
	return nil
}

// admTargetShown: sin filtro, todos; con uno, los que tienen un workspace a
// la vista.
func (m *model) admTargetShown(id string) bool {
	if len(m.filter) == 0 {
		return true
	}
	t := m.admTarget(id)
	return t != nil && slices.ContainsFunc(t.Workspaces, m.admWsShown)
}

// admIdentityShown: sin filtro, todas; con uno, las que permite un proyecto
// a la vista.
func (m *model) admIdentityShown(id string) bool {
	if len(m.filter) == 0 {
		return true
	}
	i := m.admIdentity(id)
	return i != nil && slices.ContainsFunc(i.Projects, func(p string) bool { return inFilter(m.admProject(p), m.filter) })
}

// split separa los nombres a la vista de cuántos oculta el filtro.
func split(names []string, shown func(string) bool) (visible []string, hidden int) {
	for _, n := range names {
		if shown(n) {
			visible = append(visible, n)
		} else {
			hidden++
		}
	}
	slices.Sort(visible)
	return visible, hidden
}

// namedCount nombra los visibles y cuenta los ocultos: «a, b y 1 más fuera
// del filtro».
func namedCount(visible []string, hidden int) string {
	text := strings.Join(visible, ", ")
	switch {
	case hidden == 0:
		return text
	case len(visible) == 0 && hidden == 1:
		return "uno fuera del filtro"
	case len(visible) == 0:
		return itoa(hidden) + " fuera del filtro"
	case hidden == 1:
		return text + " y uno más fuera del filtro"
	}
	return text + " y " + itoa(hidden) + " más fuera del filtro"
}

// adminPrivate es msg, salvo que nombre algo que el filtro oculta en
// administrar: entonces dice el código y con qué comando verlo.
func (m *model) adminPrivate(msg, code string, catalog bool, cli string) string {
	if len(m.filter) == 0 {
		return msg
	}
	hide := func(what string) string {
		if code != "" {
			what = code + "; " + what
		}
		return what + ": se ve con `" + cli + "`"
	}
	if catalog {
		return hide("el detalle puede nombrar algo que el filtro oculta")
	}
	var hidden []string
	for _, p := range m.ad.opts.projects {
		if !inFilter(&project{id: p.ID, labels: p.Labels}, m.filter) {
			hidden = append(hidden, p.ID)
			hidden = append(hidden, p.Workspaces...)
		}
		for _, l := range p.Labels {
			if !slices.Contains(m.filter, l) {
				hidden = append(hidden, l)
			}
		}
	}
	for _, e := range m.entries {
		if !m.admWsShown(e.id) {
			hidden = append(hidden, e.id, e.project)
		}
	}
	for _, t := range m.ad.opts.targets {
		if !m.admTargetShown(t.ID) {
			hidden = append(hidden, t.ID)
		}
	}
	for _, i := range m.ad.opts.identities {
		if !m.admIdentityShown(i.ID) {
			hidden = append(hidden, i.ID)
		}
	}
	scan := yobyCommand.ReplaceAllString(msg, "$1$2")
	for _, name := range hidden {
		if name != "" && names(scan, name) {
			return hide("el detalle nombra algo que el filtro oculta")
		}
	}
	return msg
}

// adminAll son las filas de la entidad a la vista con el filtro, sin la
// búsqueda, por identificador.
func (m *model) adminAll(k adminKind) []string {
	var out []string
	switch k {
	case kindWorkspaces:
		// Sin las creaciones sin registrar: son del día a día.
		for _, e := range m.shown() {
			if e.pending == nil {
				out = append(out, e.id)
			}
		}
	case kindTargets:
		for _, t := range m.ad.opts.targets {
			if m.admTargetShown(t.ID) {
				out = append(out, t.ID)
			}
		}
	case kindIdentities:
		for _, i := range m.ad.opts.identities {
			if m.admIdentityShown(i.ID) {
				out = append(out, i.ID)
			}
		}
	case kindProjects:
		for _, p := range m.ad.opts.projects {
			if m.admProjectShown(p.ID) {
				out = append(out, p.ID)
			}
		}
	case kindAgents:
		// Son definiciones: el filtro no las oculta.
		for _, a := range m.ad.agents {
			out = append(out, a.ID)
		}
	case kindProfile:
		// Uno solo, sin labels: se ve con cualquier filtro.
		out = append(out, profileRow)
	}
	slices.Sort(out)
	return out
}

// adminRows son las filas de la entidad con la búsqueda, por identificador.
func (m *model) adminRows(k adminKind) []string {
	q := strings.ToLower(strings.TrimSpace(m.adm.query))
	var out []string
	for _, id := range m.adminAll(k) {
		if q == "" || strings.Contains(strings.ToLower(id), q) {
			out = append(out, id)
		}
	}
	return out
}

// adminSel es la fila elegida de la entidad a la vista, si está.
func (m *model) adminSel() string {
	id := m.adm.sel[m.adm.kind]
	if slices.Contains(m.adminRows(m.adm.kind), id) {
		return id
	}
	return ""
}

// adminWs es el workspace elegido en administrar: el que se abrió desde la
// ficha de un servidor, o el elegido de la lista de workspaces.
func (m *model) adminWs() string {
	if j := m.adm.jump; j != nil {
		return j.ws
	}
	if m.adm.kind == kindWorkspaces {
		return m.adminSel()
	}
	return ""
}

// adminFix deja elegida una fila a la vista en cada entidad, y la ficha de
// un servidor o una identidad solo si sigue estando.
func (m *model) adminFix() {
	if !m.adminOn {
		return
	}
	for _, k := range adminKinds() {
		rows := m.adminRows(k)
		if len(rows) == 0 {
			continue
		}
		if !slices.Contains(rows, m.adm.sel[k]) {
			m.adm.sel[k] = rows[0]
		}
	}
	// Una pestaña que elige filas no queda con la elegida fuera de su lista.
	if m.adm.kind.rowTab(m.adm.tab) {
		if n := len(m.adminFichaRows()); n > 0 && m.adm.row >= n {
			m.adm.row = n - 1
		}
	}
	if j := m.adm.jump; j != nil && (!m.adminShown(j.kind, j.from) || !m.admWsShown(j.ws)) {
		m.adm.jump = nil
	}
	if m.adm.col == 2 && m.adm.kind != kindWorkspaces && m.adminSel() == "" {
		m.adm.col = 1
	}
	// El menú es de lo elegido: si ya no está, se cierra.
	if m.mode == modeMenu && m.adm.kind != kindWorkspaces && m.adminSel() == "" {
		m.mode, m.menuText, m.menuSel = modeAdmin, "", ""
	}
}

// adminMove elige la fila delta más abajo en la lista.
func (m *model) adminMove(delta int) {
	rows := m.adminRows(m.adm.kind)
	if len(rows) == 0 {
		return
	}
	i := slices.Index(rows, m.adm.sel[m.adm.kind])
	i = min(max(i+delta, 0), len(rows)-1)
	m.adm.sel[m.adm.kind] = rows[i]
	m.adm.tab, m.adm.row = 0, 0
}

// adminTurn cambia a la entidad delta más abajo en el panel, con la primera
// fila elegida.
func (m *model) adminTurn(delta int) tea.Cmd {
	kinds := adminKinds()
	i := min(max(slices.Index(kinds, m.adm.kind)+delta, 0), len(kinds)-1)
	return m.adminKind(kinds[i])
}

// adminKind elige la entidad k: su lista empieza en la primera fila.
func (m *model) adminKind(k adminKind) tea.Cmd {
	if k == m.adm.kind {
		return nil
	}
	m.closeFicha()
	m.adm.kind, m.adm.query, m.adm.searching, m.adm.top, m.adm.tab, m.adm.row = k, "", false, 0, 0, 0
	if rows := m.adminRows(k); len(rows) > 0 {
		m.adm.sel[k] = rows[0]
	}
	return m.enterKind()
}

// enterKind es lo que se hace al entrar en la entidad elegida: en agentes,
// consultar los servidores a la vista.
func (m *model) enterKind() tea.Cmd {
	switch m.adm.kind {
	case kindAgents:
		return m.queryAgents(true)
	case kindProfile:
		return m.loadProfile()
	}
	return nil
}

// keyAdmin atiende las teclas de administrar, sin ventana abierta.
func (m *model) keyAdmin(k tea.KeyPressMsg) tea.Cmd {
	a := &m.adm
	if a.searching {
		return m.keyAdminSearch(k)
	}
	m.notice = ""
	s := k.String()
	switch s {
	case "tab":
		return m.toggleAdmin()
	case "q", "ctrl+c":
		return m.askQuit()
	case "?":
		return m.do("act:help")
	case "f":
		return m.do("act:filter")
	case "space":
		m.mode, m.menuText = modeMenu, ""
		m.menuReset()
		return nil
	case "/":
		return m.do("act:search")
	case "J":
		a.col = 1
		return m.adminTurn(1)
	case "K":
		a.col = 1
		return m.adminTurn(-1)
	case "n":
		switch a.kind {
		case kindWorkspaces:
			return m.do("act:new")
		case kindProjects:
			return m.do("adm:new-project")
		}
		return m.do("adm:new")
	case "e":
		return m.do("adm:edit")
	case "r":
		switch a.kind {
		case kindTargets:
			return m.do("adm:check")
		case kindAgents:
			return m.doAgent("adm:agents")
		}
		return m.do("act:refresh")
	case "t":
		if a.kind == kindAgents {
			return m.doAgent("adm:agent-term")
		}
		return m.do("adm:check-term")
	case "x":
		if a.kind == kindWorkspaces && m.canStop(m.selectedEntry()) {
			m.notice = "para apagar: espacio x enter"
		}
		return nil
	case "d":
		if m.canAdminDelete() || a.kind == kindWorkspaces && m.canDelete(m.selectedEntry()) {
			m.notice = "para borrar: espacio d enter"
		}
		return nil
	}
	switch a.col {
	case 0:
		switch s {
		case "j", "down":
			return m.adminTurn(1)
		case "k", "up":
			return m.adminTurn(-1)
		case "enter", "l", "right":
			a.col = 1
		case "esc":
			return m.toggleAdmin()
		}
	case 1:
		switch s {
		case "j", "down":
			m.adminMove(1)
		case "k", "up":
			m.adminMove(-1)
		case "home", "g":
			m.adminMove(-len(m.adminRows(a.kind)))
		case "end", "G":
			m.adminMove(len(m.adminRows(a.kind)))
		case "enter", "l", "right":
			return m.adminOpenFicha()
		case "esc":
			if a.query != "" {
				a.query = ""
				m.adminFix()
				return nil
			}
			a.col = 0
		case "h", "left":
			a.col = 0
		}
	case 2:
		tabs := a.kind.tabs()
		switch s {
		case "l", "right":
			if a.tab < len(tabs)-1 {
				a.tab, a.row = a.tab+1, 0
			}
		case "h", "left":
			if a.tab > 0 {
				a.tab, a.row = a.tab-1, 0
				return nil
			}
			a.col = 1
		case "esc":
			a.col = 1
		case "j", "down":
			if n := len(m.adminFichaRows()); n > 0 {
				a.row = min(a.row+1, n-1)
			} else if !a.kind.rowTab(a.tab) {
				// Recorre la pestaña; la vista no pasa de la última fila.
				a.row++
			}
		case "k", "up":
			a.row = max(a.row-1, 0)
		case "enter":
			return m.adminFichaEnter()
		}
	}
	return nil
}

// adminOpenFicha va de la lista a la ficha de la fila elegida: la del día a
// día en un workspace.
func (m *model) adminOpenFicha() tea.Cmd {
	if m.adminSel() == "" {
		return nil
	}
	if m.adm.kind == kindWorkspaces {
		m.adm.col = 2
		return m.openFicha(tabAccounts)
	}
	m.adm.col, m.adm.tab, m.adm.row = 2, 0, 0
	return nil
}

// adminFichaRows son las filas a la vista de una pestaña que las elige: los
// workspaces de un servidor o de un proyecto, que abre ⏎, o los servidores
// de un agente.
func (m *model) adminFichaRows() []string {
	if !m.adm.kind.rowTab(m.adm.tab) {
		return nil
	}
	var all []string
	shown := m.admWsShown
	switch m.adm.kind {
	case kindTargets:
		t := m.admTarget(m.adminSel())
		if t == nil {
			return nil
		}
		all = t.Workspaces
	case kindProjects:
		p := m.admProjectItem(m.adminSel())
		if p == nil {
			return nil
		}
		all = p.Workspaces
	case kindAgents:
		for _, t := range m.ad.opts.targets {
			all = append(all, t.ID)
		}
		shown = m.admTargetShown
	}
	visible, _ := split(all, shown)
	return visible
}

// adminFichaEnter abre, desde la pestaña `workspaces` de un servidor, la
// ficha del workspace elegido; esc vuelve.
func (m *model) adminFichaEnter() tea.Cmd {
	rows := m.adminFichaRows()
	if m.adm.row >= len(rows) {
		return nil
	}
	if m.adm.kind == kindAgents {
		return nil
	}
	ws := rows[m.adm.row]
	if e := m.entries[ws]; e == nil || e.pending != nil {
		return nil
	}
	m.adm.jump = &adminJump{ws: ws, from: m.adminSel(), kind: m.adm.kind}
	return m.openFicha(tabAccounts)
}

func (m *model) keyAdminSearch(k tea.KeyPressMsg) tea.Cmd {
	a := &m.adm
	switch k.String() {
	case "tab":
		a.searching = false
		return m.toggleAdmin()
	case "esc":
		a.searching, a.query = false, ""
		a.sel[a.kind] = a.before
		m.adminFix()
		return nil
	case "enter", "up", "down", "ctrl+p", "ctrl+n":
		a.searching = false
		switch k.String() {
		case "up", "ctrl+p":
			m.adminMove(-1)
		case "down", "ctrl+n":
			m.adminMove(1)
		}
		return nil
	default:
		var changed bool
		if a.query, a.queryBack, _, changed = editText(a.query, a.queryBack, k); !changed {
			return nil
		}
	}
	// Lo que se escribe elige el primero que coincide.
	if rows := m.adminRows(a.kind); len(rows) > 0 {
		a.sel[a.kind] = rows[0]
	}
	return nil
}

// adminSearch empieza a buscar en la lista de administrar.
func (m *model) adminSearch() {
	m.closeFicha()
	a := &m.adm
	a.col, a.searching = 1, true
	if a.query == "" {
		a.before = a.sel[a.kind]
	}
}

// adminActions son las acciones de `espacio` en administrar: las de la
// entidad elegida y su fila. Las de a varios quedan en el día a día.
func (m *model) adminActions() []menuItem {
	var out []menuItem
	a := &m.adm
	id := m.adminSel()
	kind := a.kind
	// La ficha de un workspace abierta desde la de un servidor es de ese
	// workspace: sus acciones, no las del servidor.
	if a.jump != nil {
		kind = kindWorkspaces
	}
	switch kind {
	case kindWorkspaces:
		dayOnly := map[string]bool{"act:batch": true, "act:stop-all": true, "act:upgrade-all": true, "act:new-project": true,
			"act:reform": true, "act:dismiss": true, "act:search": true, "act:filter": true, "act:refresh": true, "act:help": true, "act:quit": true}
		for _, it := range m.dayActions() {
			if !dayOnly[it.id] {
				out = append(out, it)
			}
		}
	case kindTargets:
		if id != "" {
			if !m.checking(id) {
				out = append(out, menuItem{id: "adm:check", key: "r", name: "probar la conexión de " + id})
			}
			if m.canCheckInTerminal(id) {
				out = append(out, menuItem{id: "adm:check-term", key: "t", name: "probar con la terminal"})
			}
			out = append(out, menuItem{id: "adm:edit", key: "e", name: "editar " + id})
			if m.canAdminDelete() {
				out = append(out, menuItem{id: "adm:delete", key: "d", name: "borrar " + id})
			}
		}
		out = append(out, menuItem{id: "adm:new", key: "n", name: "nuevo servidor"})
	case kindIdentities:
		if id != "" {
			out = append(out, menuItem{id: "adm:edit", key: "e", name: "editar " + id})
			if m.canAdminDelete() {
				out = append(out, menuItem{id: "adm:delete", key: "d", name: "borrar " + id})
			}
		}
		out = append(out, menuItem{id: "adm:new", key: "n", name: "nueva identidad"})
	case kindProjects:
		if id != "" {
			out = append(out, menuItem{id: "adm:edit", key: "e", name: "editar " + id})
			if m.canAdminDelete() {
				out = append(out, menuItem{id: "adm:delete", key: "d", name: "borrar " + id})
			}
		}
		if p := m.admProjectItem(id); p != nil && !m.miseRunning(miseKey(id)) {
			if m.canLock(id) {
				out = append(out, menuItem{id: "adm:lock", name: "fijar las herramientas de " + id})
			}
			out = append(out, menuItem{id: "adm:edit-mise", name: "editar mise.toml de " + id})
			out = append(out, menuItem{id: "adm:edit-ports", name: "editar ports.toml de " + id})
			out = append(out, menuItem{id: "adm:tunnels", name: "túneles de " + id})
			out = append(out, menuItem{id: "adm:edit-services", name: "editar services.yaml de " + id})
			out = append(out, menuItem{id: "adm:edit-tunnels", name: "editar tunnels.toml de " + id})
			out = append(out, menuItem{id: "adm:import", name: "importar de mise desde un workspace"})
			if p.Import != nil {
				out = append(out, menuItem{id: "adm:clear-import", name: "retirar la importación de mise"})
			}
		}
		out = append(out, menuItem{id: "adm:new-project", key: "n", name: "nuevo proyecto"})
	case kindProfile:
		if !m.miseRunning(miseKey("")) {
			out = append(out, menuItem{id: "adm:edit-mise", name: "editar profile/config.toml"})
		}
		if m.canLock("") {
			out = append(out, menuItem{id: "adm:lock", name: "fijar las herramientas del perfil"})
		}
	case kindAgents:
		out = append(out, m.agentActions()...)
	}
	if len(m.adminAll(a.kind)) > 0 || a.query != "" {
		out = append(out, menuItem{id: "act:search", key: "/", name: "buscar"})
	}
	if m.canFilter() {
		out = append(out, menuItem{id: "act:filter", key: "f", name: "filtrar por labels"})
	}
	out = append(out, menuItem{id: "act:refresh", name: "volver a leer el catálogo"})
	out = append(out, menuItem{id: "act:help", key: "?", name: "ayuda"})
	return append(out, menuItem{id: "act:quit", key: "q", name: "salir"})
}

// canAdminDelete dice si se ofrece borrar el servidor o la identidad
// elegida: solo si nada la usa, contando lo que el filtro oculta.
func (m *model) canAdminDelete() bool {
	id := m.adminSel()
	if id == "" || m.adminBusy(id) {
		return false
	}
	switch m.adm.kind {
	case kindTargets:
		t := m.admTarget(id)
		return t != nil && len(t.Workspaces) == 0
	case kindIdentities:
		i := m.admIdentity(id)
		return i != nil && len(i.Projects) == 0 && len(i.Workspaces) == 0
	case kindProjects:
		// Los workspaces ocultos también cuentan.
		p := m.admProjectItem(id)
		return p != nil && len(p.Workspaces) == 0
	}
	return false
}

// doAdmin hace una acción de administrar sobre la fila elegida.
func (m *model) doAdmin(id string) tea.Cmd {
	sel := m.adminSel()
	switch id {
	case "adm:check":
		return m.startCheck(sel, false)
	case "adm:check-term":
		return m.startCheck(sel, true)
	case "adm:new":
		return m.openAdminForm(m.adm.kind, "")
	case "adm:new-project":
		return m.newProjectForm()
	case "adm:lock":
		if m.adm.kind == kindProfile {
			return m.startLock("")
		}
		return m.startLock(sel)
	case "adm:import":
		return m.openImport(sel)
	case "adm:edit-mise":
		if m.adm.kind == kindProfile {
			return m.startEditMise("")
		}
		return m.startEditMise(sel)
	case "adm:edit-ports":
		return m.startEditFile(sel, portsFile)
	case "adm:tunnels":
		return m.openTunnels(sel)
	case "adm:edit-services":
		return m.startEditFile(sel, servicesFile)
	case "adm:edit-tunnels":
		return m.startEditFile(sel, tunnelsFile)
	case "adm:clear-import":
		return m.openClear(sel)
	case "adm:agents", "adm:agent-install", "adm:agent-upgrade", "adm:agent-term":
		return m.doAgent(id)
	case "adm:edit":
		return m.openAdminForm(m.adm.kind, sel)
	case "adm:delete":
		m.admConfirm = &adminConfirm{kind: m.adm.kind, id: sel, filter: m.filterKey()}
		if p := m.admProjectItem(sel); p != nil && m.adm.kind == kindProjects {
			m.admConfirm.labels = slices.Clone(p.Labels)
		}
		m.mode = modeAdminConfirm
	}
	return nil
}

// filterKey es el filtro como texto, para comparar el de dos momentos.
func (m *model) filterKey() string { return strings.Join(m.filter, ",") }

// adminHelpKeys son las teclas de administrar, para la ayuda: solo teclas.
var adminHelpKeys = [][2]string{
	{"tab", "volver al día a día"},
	{"↑↓  j k", "mover dentro de la columna"},
	{"← → h l", "cambiar de columna; en la ficha, de pestaña"},
	{"⏎", "del panel a la lista, de la lista a la ficha"},
	{"J K", "cambiar de entidad sin salir de la lista"},
	{"/", "buscar en la lista por el identificador"},
	{"esc", "volver a la columna anterior; desde el panel, al día a día"},
	{"n", "crear un proyecto, un servidor o una identidad"},
	{"e", "editar el proyecto, el servidor o la identidad elegida"},
	{"r", "probar la conexión del servidor elegido; en agentes, volver a consultar"},
	{"t", "repetir con la terminal, si la conexión pidió algo"},
	{"espacio", "las acciones de lo elegido; borrar, editar mise.toml, fijar e importar están ahí"},
	{"f", "filtrar por labels"},
	{"mouse", "clic elige; la rueda recorre la lista"},
	{"?", "esta ayuda"},
	{"q", "salir"},
}
