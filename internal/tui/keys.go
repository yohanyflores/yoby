package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// menuItem es una fila del menú de espacio. id la identifica aunque el menú
// cambie: «act:<acción>» o «ws:<workspace>».
type menuItem struct {
	id, key, name string
}

// primary es lo que hace ⏎ o un doble clic sobre lo elegido: volver al
// formulario de una creación fallida, o abrir.
func (m *model) primary() tea.Cmd {
	if failedCreate(m.selectedEntry()) {
		return m.do("act:reform")
	}
	return m.do("act:open")
}

// actions son las acciones que se pueden hacer ahora, con su tecla: las del
// modo base.
func (m *model) actions() []menuItem {
	if m.adminOn {
		return m.adminActions()
	}
	return m.dayActions()
}

// dayActions son las acciones del día a día sobre el workspace elegido.
func (m *model) dayActions() []menuItem {
	// En las pestañas puertos e inbox, primero lo del puerto o el archivo elegido.
	out := append(m.portActions(), m.inboxActions()...)
	e := m.selectedEntry()
	if failedCreate(e) {
		out = append(out, menuItem{id: "act:reform", key: "enter", name: "volver al formulario de " + e.id})
	}
	if m.canOpen(e) {
		name := "abrir " + e.id
		if m.openRetry(e) {
			name = "reintentar abrir " + e.id
		}
		out = append(out, menuItem{id: "act:open", key: "enter", name: name})
		out = append(out, menuItem{id: "act:open-new", key: "o", name: "abrir otra ventana de " + e.id})
	}
	if m.canRetryInTerminal(e) {
		out = append(out, menuItem{id: "act:terminal", key: "t", name: "conectar en la terminal"})
	}
	if m.canStop(e) {
		out = append(out, menuItem{id: "act:stop", key: "x", name: "apagar " + e.id})
	}
	if m.canDelete(e) {
		out = append(out, menuItem{id: "act:delete", key: "d", name: "borrar " + e.id})
	}
	if failedCreate(e) {
		out = append(out, menuItem{id: "act:dismiss", name: "quitar " + e.id + " de la lista"})
	}
	// Lo de a varios: mientras corre, solo ver su progreso; con un resultado,
	// verlo, hasta cerrarlo o empezar otra.
	if b := m.batch; b != nil && b.phase == phaseRunning {
		out = append(out, menuItem{id: "act:batch", name: "ver el progreso de " + b.title()})
	} else if b != nil && b.phase == phaseDone {
		out = append(out, menuItem{id: "act:batch", name: "ver el resultado de " + b.title()})
	}
	if m.canStopAll() {
		out = append(out, menuItem{id: "act:stop-all", key: "X", name: "apagar todos los encendidos"})
	}
	if m.canUpgradeAll() {
		out = append(out, menuItem{id: "act:upgrade-all", key: "U", name: "actualizar la experiencia de todos"})
	}
	out = append(out, menuItem{id: "act:new", key: "n", name: "nuevo workspace"}, menuItem{id: "act:new-project", name: "nuevo proyecto"})
	if m.hasRows() || m.search != "" {
		out = append(out, menuItem{id: "act:search", key: "/", name: "buscar"})
	}
	if m.canFilter() {
		out = append(out, menuItem{id: "act:filter", key: "f", name: "filtrar por labels"})
	}
	if m.canRefresh() {
		out = append(out, menuItem{id: "act:refresh", key: "r", name: "actualizar los estados"})
	}
	if e != nil && e.pending == nil {
		if m.canAccounts(e) {
			out = append(out, menuItem{id: "act:accounts", key: "c", name: "cuentas de " + e.id})
		}
		out = append(out, menuItem{id: "act:experience", name: "experiencia de " + e.id},
			menuItem{id: "act:network", name: "puertos de " + e.id},
			menuItem{id: "act:inbox", name: "inbox de " + e.id}, menuItem{id: "act:settings", name: "ajustes de " + e.id})
	}
	out = append(out, menuItem{id: "act:help", key: "?", name: "ayuda"})
	return append(out, menuItem{id: "act:quit", key: "q", name: "salir"})
}

// menu son las filas del menú con lo escrito: primero la acción cuya tecla
// es lo escrito, después las acciones y los workspaces que lo contienen.
func (m *model) menu() []menuItem {
	typed := strings.TrimSpace(m.menuText)
	q := strings.ToLower(typed)
	acts := m.actions()
	if q == "" {
		return acts
	}
	// Una acción coincide por lo que hace, no por el workspace que nombra:
	// escribir su nombre lleva a «ir a», que elige sin abrir.
	sel := ""
	if e := m.selectedEntry(); e != nil {
		sel = e.id
	}
	var first, rest []menuItem
	for _, a := range acts {
		name := strings.ToLower(a.name)
		if sel != "" {
			name = strings.ReplaceAll(name, strings.ToLower(sel), "")
		}
		switch {
		// La tecla distingue mayúsculas: x apaga uno, X apaga todos.
		case a.key == typed:
			first = append(first, a)
		case strings.Contains(name, q):
			rest = append(rest, a)
		}
	}
	for _, e := range m.rows() {
		// «ir a» elige en la lista del día a día.
		if m.adminOn {
			break
		}
		if matches(e, q) && !slices.ContainsFunc(acts, func(a menuItem) bool { return a.id == "ws:"+e.id }) {
			rest = append(rest, menuItem{id: "ws:" + e.id, name: "ir a " + e.id})
		}
	}
	return append(first, rest...)
}

// menuSelected es la fila elegida del menú, si sigue en él.
func (m *model) menuSelected() (menuItem, bool) {
	for _, it := range m.menu() {
		if it.id == m.menuSel {
			return it, true
		}
	}
	return menuItem{}, false
}

func (m *model) menuMove(delta int) {
	items := m.menu()
	if len(items) == 0 {
		return
	}
	i := slices.IndexFunc(items, func(it menuItem) bool { return it.id == m.menuSel })
	if i < 0 {
		i = 0
		if delta < 0 {
			i = len(items) - 1
		}
	} else {
		i = min(max(i+delta, 0), len(items)-1)
	}
	m.menuSel = items[i].id
}

// menuReset elige la primera fila del menú: al abrirlo y al escribir.
func (m *model) menuReset() {
	m.menuSel = ""
	if items := m.menu(); len(items) > 0 {
		m.menuSel = items[0].id
	}
}

func (m *model) key(k tea.KeyPressMsg) tea.Cmd {
	if !m.listReady() || m.tooSmall() || len(m.forgotten) > 0 {
		// Sin lista no hay nada elegido: solo salir y, si el filtro
		// recordado ya no existe, elegir otro.
		switch s := k.String(); {
		case m.mode == modeQuit:
			// También con la terminal chica: la pregunta se ve en el aviso.
			return m.keyQuit(k)
		case s == "q" || s == "ctrl+c":
			return m.askQuit()
		case s == "f" && m.mode == modeList && len(m.forgotten) > 0 && !m.tooSmall():
			return m.do("act:filter")
		case m.mode == modeFilter:
			return m.keyFilter(k)
		}
		return nil
	}
	if m.picking() {
		return m.keyPicker(k)
	}
	switch m.mode {
	case modeSearch:
		return m.keySearch(k)
	case modeMenu:
		return m.keyMenu(k)
	case modeFilter:
		return m.keyFilter(k)
	case modeConfirmStop:
		return m.keyConfirm(k)
	case modeQuit:
		return m.keyQuit(k)
	case modeHelp:
		switch s := k.String(); s {
		case "esc", "?", "q":
			m.mode = m.home()
		case "up", "k":
			m.helpTop = max(0, m.helpTop-1)
		case "down", "j":
			m.helpTop++
		case "pgup":
			m.helpTop = max(0, m.helpTop-max(1, m.height/2))
		case "pgdown":
			m.helpTop += max(1, m.height/2)
		}
		return nil
	case modeFicha:
		return m.keyFicha(k)
	case modeForm:
		return m.keyForm(k)
	case modeDelete:
		return m.keyDelete(k)
	case modeBatch:
		return m.keyBatch(k)
	case modeAdmin:
		return m.keyAdmin(k)
	case modeAdminConfirm:
		return m.keyAdminConfirm(k)
	case modeInfo:
		return m.keyInfo(k)
	case modeImport:
		return m.keyImport(k)
	case modeTunnels:
		return m.keyTunnels(k)
	}
	return m.keyList(k)
}

func (m *model) keyList(k tea.KeyPressMsg) tea.Cmd {
	m.notice = ""
	switch k.String() {
	case "esc":
		// Quita la búsqueda puesta; lo elegido sigue elegido.
		if m.search != "" {
			m.search = ""
			m.fixSelection()
		}
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pgdown":
		m.scrollPreview(m.height / 2)
	case "pgup":
		m.scrollPreview(-m.height / 2)
	case "home", "g":
		m.move(-len(m.entries))
	case "end", "G":
		m.move(len(m.entries))
	case "space":
		// Con el menú abierto lo elegido ya no sigue al primero.
		m.chosen = true
		m.mode, m.menuText = modeMenu, ""
		m.menuReset()
	case "right", "l":
		return m.openFicha(tabAccounts)
	case "c":
		return m.do("act:accounts")
	case "enter":
		return m.primary()
	case "n":
		return m.do("act:new")
	case "o":
		return m.do("act:open-new")
	case "t":
		return m.do("act:terminal")
	case "/":
		return m.do("act:search")
	case "f":
		return m.do("act:filter")
	case "r":
		return m.do("act:refresh")
	case "?":
		return m.do("act:help")
	case "x":
		// Lo que corta no está a un toque.
		if m.canStop(m.selectedEntry()) {
			m.notice = "para apagar: espacio x enter"
		}
	case "d":
		if m.canDelete(m.selectedEntry()) {
			m.notice = "para borrar: espacio d enter"
		}
	case "X":
		if m.canStopAll() {
			m.notice = "para apagar todos: espacio X enter"
		}
	case "U":
		if m.canUpgradeAll() {
			m.notice = "para actualizar todos: espacio U enter"
		}
	case "tab":
		return m.toggleAdmin()
	case "q", "ctrl+c":
		return m.askQuit()
	}
	return nil
}

// do hace la acción id sobre lo elegido, si se puede ahora.
func (m *model) do(id string) tea.Cmd {
	if !slices.ContainsFunc(m.actions(), func(a menuItem) bool { return a.id == id }) {
		return nil
	}
	if strings.HasPrefix(id, "adm:") {
		return m.doAdmin(id)
	}
	if strings.HasPrefix(id, "port:") {
		return m.doPort(id)
	}
	if strings.HasPrefix(id, "inbox:") {
		return m.doInbox(id)
	}
	e := m.selectedEntry()
	switch id {
	case "act:open":
		m.chosen = true
		return m.startOpen(e, false, false)
	case "act:open-new":
		m.chosen = true
		return m.startOpen(e, false, true)
	case "act:terminal":
		return m.retryInTerminal(e)
	case "act:stop":
		m.mode, m.confirm = modeConfirmStop, e.id
	case "act:delete":
		return m.startReview(e)
	case "act:reform":
		return m.reform(e)
	case "act:dismiss":
		m.dismiss(e)
	case "act:new":
		return m.newWorkspaceForm(nil, false, "")
	case "act:new-project":
		return m.newProjectForm()
	case "act:stop-all":
		m.startStopAll()
	case "act:upgrade-all":
		return m.startUpgradeAll()
	case "act:batch":
		m.mode = modeBatch
	case "act:experience":
		return m.openFicha(tabExperience)
	case "act:accounts":
		return m.openFicha(tabAccounts)
	case "act:network":
		return m.openFicha(tabNetwork)
	case "act:inbox":
		return m.openFicha(tabInbox)
	case "act:settings":
		return m.openFicha(tabSettings)
	case "act:search":
		if m.adminOn {
			m.adminSearch()
			return nil
		}
		// La búsqueda es de la lista: deja la ficha.
		m.closeFicha()
		// Con una búsqueda puesta, se sigue escribiendo en ella.
		if m.search != "" {
			m.mode = modeSearch
			return nil
		}
		m.before.selected, m.before.chosen = m.selected, m.chosen
		m.mode = modeSearch
	case "act:filter":
		m.mode, m.labelAt = modeFilter, 0
		m.marked = map[string]bool{}
		for _, l := range m.filter {
			m.marked[l] = true
		}
	case "act:refresh":
		if m.adminOn && m.adm.kind == kindProfile {
			return tea.Batch(m.reloadProjects(), m.loadAdmin(), m.loadProfile())
		}
		if m.adminOn {
			return tea.Batch(m.reloadProjects(), m.loadAdmin())
		}
		return m.reloadProjects()
	case "act:help":
		m.mode, m.helpTop = modeHelp, 0
	case "act:quit":
		return m.askQuit()
	}
	return nil
}

func (m *model) keySearch(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "tab":
		// Deja de escribir, con la búsqueda puesta para la vuelta.
		m.mode = modeList
		return m.toggleAdmin()
	case "esc":
		m.mode, m.search = modeList, ""
		m.selected, m.chosen = m.before.selected, m.before.chosen
		m.fixSelection()
		return nil
	case "enter":
		if !m.hasRows() {
			return nil
		}
		m.fixSelection()
		// La búsqueda se quita antes: la acción puede abrir otro modo,
		// como el formulario de una creación fallida.
		m.mode, m.search = modeList, ""
		m.fixSelection()
		return m.primary()
	case "up", "ctrl+p", "down", "ctrl+n":
		// Moverse deja de escribir: la lista sigue reducida y vuelven
		// todas las teclas.
		m.mode = modeList
		if s := k.String(); s == "up" || s == "ctrl+p" {
			m.move(-1)
		} else {
			m.move(1)
		}
		return nil
	default:
		var changed bool
		if m.search, m.searchBack, _, changed = editText(m.search, m.searchBack, k); !changed {
			return nil
		}
	}
	// Lo que se escribe elige el primero que coincide.
	if rows := m.rows(); len(rows) > 0 {
		m.selected, m.selectedAt, m.chosen = rows[0].id, 0, true
	}
	return nil
}

func (m *model) keyMenu(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.mode = m.home()
	case "up", "ctrl+p":
		m.menuMove(-1)
	case "down", "ctrl+n":
		m.menuMove(1)
	case "enter":
		it, ok := m.menuSelected()
		if !ok {
			return nil
		}
		m.mode = m.home()
		if id, found := strings.CutPrefix(it.id, "ws:"); found && !m.adminOn {
			m.selected, m.chosen = id, true
			m.fixSelection()
			return nil
		}
		return m.do(it.id)
	default:
		var changed bool
		if m.menuText, m.menuBack, _, changed = editText(m.menuText, m.menuBack, k); changed {
			m.menuReset()
		}
	}
	return nil
}

func (m *model) keyFilter(k tea.KeyPressMsg) tea.Cmd {
	labels := m.catalogLabels()
	switch k.String() {
	case "esc":
		m.mode = m.home()
	case "j", "down":
		m.labelAt = max(0, min(m.labelAt+1, len(labels)-1))
	case "k", "up":
		m.labelAt = max(m.labelAt-1, 0)
	case "space", "x":
		if m.labelAt >= 0 && m.labelAt < len(labels) {
			l := labels[m.labelAt]
			m.marked[l] = !m.marked[l]
		}
	case "enter":
		var chosen []string
		for _, l := range labels {
			if m.marked[l] {
				chosen = append(chosen, l)
			}
		}
		m.mode = m.home()
		return m.applyFilter(chosen)
	}
	return nil
}

func (m *model) keyConfirm(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		m.mode, m.confirm = m.home(), ""
	case "enter":
		e := m.entries[m.confirm]
		m.mode, m.confirm = m.home(), ""
		// Lo elegido en el modo desde el que se pidió, no en el otro.
		if sel := m.selectedEntry(); m.canStop(e) && sel != nil && e.id == sel.id {
			return m.startStop(e)
		}
	}
	return nil
}

// askQuit sale, o pregunta qué hacer con lo que está en curso.
func (m *model) askQuit() tea.Cmd {
	if !m.busy() {
		m.quitting = true
		return nil
	}
	m.mode = modeQuit
	return nil
}

func (m *model) keyQuit(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		if !m.quitting {
			m.mode = m.home()
			// El servidor creado mientras se preguntaba se prueba ahora,
			// si sigue a la vista.
			if id := m.checkLater; id != "" {
				m.checkLater = ""
				if m.admTargetShown(id) {
					return m.startCheck(id, false)
				}
			}
		}
	case "e", "enter":
		m.quitting = true
	case "c":
		m.quitting = true
		// Lo de a varios no empieza nada más.
		m.haltBatch()
		for _, e := range m.entries {
			if e.action != nil {
				e.action.cancel()
			}
		}
		for _, w := range m.waits {
			w.stop()
		}
		// Las pruebas de conexión y lo de los agentes se cortan; un
		// guardado o un borrado del catálogo no se corta a medias: se
		// espera.
		m.cancelChecks()
		m.cancelAgents()
		m.cancelMise()
	}
	return nil
}
