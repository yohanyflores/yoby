package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La ficha del workspace elegido (design.md, decisión 1): su vista previa
// convertida en pestañas que consultan y cambian lo suyo.

// fichaTab es una pestaña de la ficha.
type fichaTab int

const (
	tabAccounts fichaTab = iota
	tabExperience
	tabNetwork
	tabInbox
	tabSettings
)

// fichaTabs son las pestañas, en orden: las entregas siguientes suman aquí.
var fichaTabs = []fichaTab{tabAccounts, tabExperience, tabNetwork, tabInbox, tabSettings}

func (t fichaTab) String() string {
	return [...]string{"cuentas", "experiencia", "puertos", "inbox", "ajustes"}[t]
}

// label es el nombre de la pestaña en la ficha; short, el corto, para cuando
// no entran todas (80 columnas).
func (t fichaTab) label(short bool) string {
	if short && t == tabExperience {
		return "exp"
	}
	return t.String()
}

// ficha es la ficha abierta: de qué workspace, en qué visita, qué pestaña y
// fila, y lo consultado en cada pestaña durante esta visita.
type ficha struct {
	ws    string
	visit uint64
	tab   fichaTab
	// row es la fila elegida de la pestaña; top, la primera a la vista. Con
	// follow, la vista sigue a la fila; avpág y repág la sueltan.
	row    int
	top    int
	follow bool
	tabs   map[fichaTab]*tabState
	// dlg es la ventana abierta sobre la ficha: elegir, escribir o confirmar.
	dlg *dialog
}

// tabState es lo que se sabe de una pestaña en esta visita.
type tabState struct {
	// seq es el número de la última consulta: otra respuesta se descarta.
	seq     uint64
	loading bool
	loaded  bool
	// err es el fallo de la última consulta.
	err      *failure
	accounts commands.AgentAccountListResult
	inbox    commands.InboxListResult
	settings commands.WorkspaceSettingsResult
	// ports son los puertos que escuchan en el contenedor (pestaña puertos).
	ports commands.ForwardListResult
	// off dice que la pestaña puertos no consultó porque el manager sabe el workspace
	// apagado: `r` consulta igual.
	off bool
	// listening son los puertos que escuchaban en la consulta anterior de
	// puertos, la base de «al aparecer»; fresh, los que aparecieron con notify.
	listening map[uint16]bool
	fresh     map[uint16]bool
	// pendingOpen son los puertos que aparecieron con open mientras su
	// reenvío reintentaba o no llegaba: se abren cuando quede listo.
	pendingOpen map[uint16]bool
	// selPort es el puerto elegido en puertos, para volver a él tras un corte.
	selPort uint16
	// experience es la revisión de upgrade del workspace; back, la de
	// volver a la anterior, que se pide al elegir esa fila.
	experience commands.ExperienceResult
	back       *backReview
	// acting dice que corre una acción de la pestaña.
	acting bool
	// notice es lo que dejó la última acción, con textos del manager.
	notice []note
	// retry es la última acción, si falló en la conexión con el target.
	retry *tabRetry
	// selFile es el archivo elegido del inbox, para seguirlo cuando cambia la
	// lista; pick, el nombre de lo recién subido, que queda elegido.
	selFile *commands.InboxFile
	pick    string
}

// note es una línea de un aviso. Lo que puede nombrar algo que el filtro
// oculta se guarda en sus campos y se arma al mostrarlo, con el filtro de ese
// momento (decisión 7).
type note struct {
	st   lipgloss.Style
	text string
	kind noteKind
	// fail es el error de un noteError o un noteWarn.
	fail *failure
	// ids son los workspaces de un noteChanged o un noteSignedOut.
	ids []string
}

type noteKind int

const (
	notePlain noteKind = iota
	noteError
	noteWarn
	noteChanged
	noteSignedOut
)

func errNote(err error) note {
	return note{st: sDanger, kind: noteError, fail: plainFailure(err)}
}

// loginWait es la espera de un inicio de sesión de `use --new` (decisión 5).
type loginWait struct {
	agent, account string
	cancel         context.CancelFunc
	// signedOut dice que el agente ya quedó sin sesión: recién entonces se
	// dice cómo iniciar la otra.
	signedOut bool
	previous  string
	also      []string
	// stopped dice que el usuario dejó de esperar.
	stopped bool
}

func (w *loginWait) stop() {
	w.stopped = true
	w.cancel()
}

// Mensajes de la ficha.
type (
	// fichaReadMsg es la respuesta de la consulta de una pestaña.
	fichaReadMsg struct {
		ws       string
		visit    uint64
		tab      fichaTab
		seq      uint64
		accounts commands.AgentAccountListResult
		inbox    commands.InboxListResult
		settings commands.WorkspaceSettingsResult
		ports    commands.ForwardListResult
		// experience es la revisión de upgrade.
		experience commands.ExperienceResult
		err        error
	}
	// fichaDoneMsg es el resultado de una acción de una pestaña: notice ya
	// dice qué pasó.
	fichaDoneMsg struct {
		ws     string
		visit  uint64
		tab    fichaTab
		notice []note
		// Lo del inbox. keep dice que la pestaña no se vuelve a consultar;
		// changed, que la lista cambió; pick es lo que se subió, y confirm,
		// los archivos que hay que confirmar: los del portapapeles o el
		// enlace link, elegido con el selector.
		keep, changed bool
		pick          string
		confirm       []commands.ClipboardFile
		link          string
		// retry es la acción, si se puede repetir en la terminal.
		retry *tabRetry
	}
	signedOutMsg struct {
		ws   string
		wait *loginWait
		res  commands.AgentAccountResult
	}
	loginDoneMsg struct {
		ws   string
		wait *loginWait
		res  commands.AgentAccountResult
		err  error
	}
)

func (f *ficha) state(t fichaTab) *tabState {
	st := f.tabs[t]
	if st == nil {
		st = &tabState{}
		f.tabs[t] = st
	}
	return st
}

func (f *ficha) cur() *tabState { return f.state(f.tab) }

// canAccounts dice si se ofrece `c` para e: no si la última consulta de su
// target falló (decisión 2).
func (m *model) canAccounts(e *entry) bool {
	if e == nil {
		return false
	}
	st := m.targets[e.target]
	return st == nil || st.err == nil
}

// openFicha abre la ficha del elegido en tab o, si ya está abierta, cambia
// de pestaña.
func (m *model) openFicha(tab fichaTab) tea.Cmd {
	e := m.selectedEntry()
	if e == nil || e.pending != nil {
		return nil
	}
	m.mode, m.notice = modeFicha, ""
	if m.ficha != nil && m.ficha.ws == e.id {
		return m.showTab(tab)
	}
	// Una ronda de estados no mueve lo elegido mientras la ficha está abierta.
	m.chosen = true
	m.visits++
	m.ficha = &ficha{ws: e.id, visit: m.visits, tabs: map[fichaTab]*tabState{}}
	return m.showTab(tab)
}

// closeFicha cierra la ficha: lo que responda después ya no se muestra.
func (m *model) closeFicha() {
	// El selector que abrió la ficha se cierra con ella.
	if m.picker != nil && m.picker.ficha {
		m.picker = nil
	}
	m.ficha = nil
	// En administrar, se vuelve a la ficha del servidor desde la que se
	// abrió, o a la lista.
	if m.adminOn {
		if m.adm.jump != nil {
			m.adm.jump = nil
		} else if m.adm.kind == kindWorkspaces && m.adm.col == 2 {
			m.adm.col = 1
		}
	}
	if m.mode == modeFicha {
		m.mode = m.home()
	}
}

// checkFicha cierra la ficha si su workspace ya no es el elegido a la vista:
// se borró, el filtro lo dejó fuera o se eligió otro (decisión 1).
func (m *model) checkFicha() {
	if m.ficha == nil {
		return
	}
	if e := m.selectedEntry(); e != nil && e.id == m.ficha.ws {
		return
	}
	m.closeFicha()
}

// showTab muestra tab desde arriba y la vuelve a consultar.
func (m *model) showTab(tab fichaTab) tea.Cmd {
	f := m.ficha
	f.tab, f.row, f.top, f.follow, f.dlg = tab, 0, 0, true, nil
	old := f.tabs[tab]
	st := &tabState{}
	if old != nil {
		// Lo que dijo la última acción sigue a la vista en esta visita.
		st.notice, st.acting, st.retry, st.pick, st.selFile = old.notice, old.acting, old.retry, old.pick, old.selFile
	}
	f.tabs[tab] = st
	// Red no se conecta sola a un workspace que el manager sabe apagado.
	if tab == tabNetwork && m.knownOff(f.ws) {
		st.off = true
		// Sigue mirando: si enciende, consulta sola.
		return m.scheduleNet(st.seq)
	}
	return m.readTab(tab, false)
}

// knownOff dice si el último estado que el manager conoce de ws es apagado:
// detenido o sin crear (design.md, decisión 3).
func (m *model) knownOff(ws string) bool {
	e := m.entries[ws]
	return e != nil && (e.state == commands.WorkspaceStopped || e.state == commands.WorkspaceNotCreated)
}

// readTab consulta tab en segundo plano, sin preguntas, o con la terminal
// cedida (decisión 3).
func (m *model) readTab(tab fichaTab, ceded bool) tea.Cmd {
	f := m.ficha
	st := f.state(tab)
	m.seq++
	st.seq, st.loading, st.off = m.seq, true, false
	ws, visit, seq, cmds := f.ws, f.visit, m.seq, m.cmds
	target := ""
	if e := m.entries[ws]; e != nil {
		target = e.target
	}
	read := func(ctx context.Context) fichaReadMsg {
		msg := fichaReadMsg{ws: ws, visit: visit, tab: tab, seq: seq}
		switch tab {
		case tabAccounts:
			msg.accounts, msg.err = cmds.AccountList(ctx, ws)
		case tabInbox:
			msg.inbox, msg.err = cmds.InboxList(ctx, commands.InboxOptions{Workspace: ws})
		case tabSettings:
			msg.settings, msg.err = cmds.Settings(ctx, commands.WorkspaceSettingsOptions{Workspace: ws})
		case tabNetwork:
			msg.ports, msg.err = cmds.ForwardList(ctx, ws)
		case tabExperience:
			msg.experience, msg.err = cmds.ExperienceUpgrade(ctx, commands.ExperienceOptions{Workspaces: []string{ws}, Target: target})
		}
		return msg
	}
	if !ceded {
		ctx := commands.WithoutPrompts(m.ctx)
		return m.background(func() tea.Msg { return read(ctx) })
	}
	ctx, cancel := context.WithCancel(m.ctx)
	run := &cededRun{intro: fmt.Sprintf("yoby: conectando con %s en esta terminal; Ctrl+C lo cancela.\n", target), ceding: m.ceding, cancel: cancel}
	var msg fichaReadMsg
	run.run = func(io.Writer) { msg = read(ctx) }
	return tea.Exec(run, func(error) tea.Msg {
		cancel()
		return msg
	})
}

// fichaRead guarda la respuesta de una pestaña, si es de lo que está a la
// vista: la misma visita y la última consulta.
func (m *model) fichaRead(msg fichaReadMsg) tea.Cmd {
	f := m.ficha
	if f == nil || f.ws != msg.ws || f.visit != msg.visit {
		return nil
	}
	st := f.tabs[msg.tab]
	if st == nil || st.seq != msg.seq {
		return nil
	}
	st.loading = false
	if msg.err != nil {
		if msg.tab == tabNetwork && msg.tab == f.tab {
			if r, ok := m.selectedRow(); ok && r.port != nil {
				st.selPort = r.port.Port
			}
		}
		st.err, st.loaded = newFailure("", msg.err, false, nil), false
		if msg.tab == tabNetwork {
			// Puede estar arrancando, o ser un corte pasajero: se sigue mirando.
			return m.scheduleNet(st.seq)
		}
		return nil
	}
	// En puertos, la fila elegida sigue al puerto, aunque cambie su lugar.
	var keep uint16
	if msg.tab == tabNetwork && msg.tab == f.tab {
		keep = st.selPort
		if r, ok := m.selectedRow(); ok && r.port != nil {
			keep = r.port.Port
		}
	}
	st.err, st.loaded = nil, true
	st.accounts, st.inbox, st.settings, st.experience, st.ports = msg.accounts, msg.inbox, msg.settings, msg.experience, msg.ports
	if msg.tab == tabInbox {
		m.inboxListed(st)
	}
	if msg.tab == f.tab {
		for i, r := range m.tabRows() {
			if keep != 0 && r.port != nil && r.port.Port == keep {
				f.row = i
			}
		}
		f.row = min(f.row, max(0, len(m.tabRows())-1))
		if r, ok := m.selectedRow(); ok && r.port != nil {
			st.selPort = r.port.Port
		}
	}
	if msg.tab == tabNetwork {
		return m.networkRead(st)
	}
	return nil
}

// fichaDone muestra lo que dejó una acción y vuelve a consultar la pestaña.
func (m *model) fichaDone(msg fichaDoneMsg) tea.Cmd {
	f := m.ficha
	if f == nil || f.ws != msg.ws || f.visit != msg.visit {
		return nil
	}
	st := f.state(msg.tab)
	st.acting, st.notice, st.retry = false, msg.notice, msg.retry
	if len(msg.confirm) > 0 {
		m.confirmUpload(msg.confirm, msg.link)
	}
	if msg.pick != "" {
		// Lo subido, elegido en la lista nueva, también si se ve otra cosa.
		st.pick = msg.pick
		return m.readTab(msg.tab, false)
	}
	if msg.tab != f.tab && msg.changed {
		// El control no vuelve a leer una sección al mostrarla.
		return m.readTab(msg.tab, false)
	}
	if msg.tab != f.tab || msg.keep {
		return nil
	}
	// Lo que dejó la acción, a la vista: la pestaña desde arriba.
	f.top, f.follow = 0, false
	return m.readTab(msg.tab, false)
}

// act corre una acción de la pestaña tab en segundo plano.
func (m *model) act(tab fichaTab, run func(ctx context.Context) []note) tea.Cmd {
	f := m.ficha
	st := f.state(tab)
	st.acting, st.notice, st.retry = true, nil, nil
	ws, visit := f.ws, f.visit
	ctx := commands.WithoutPrompts(m.ctx)
	return m.background(func() tea.Msg {
		return fichaDoneMsg{ws: ws, visit: visit, tab: tab, notice: run(ctx)}
	})
}

// cliOf es el comando que muestra lo de la pestaña: solo nombra el
// workspace a la vista (decisión 7).
func cliOf(tab fichaTab, ws string) string {
	switch tab {
	case tabAccounts:
		return "yoby agent account list --workspace " + ws
	case tabInbox:
		return "yoby inbox list " + ws
	case tabExperience:
		return "yoby experience upgrade " + ws
	case tabNetwork:
		return "yoby forward --list --workspace " + ws
	}
	return "yoby workspace settings " + ws
}

// sharedText nombra los otros workspaces que comparten las cuentas: sin
// filtro, todos; con filtro, solo los que deja a la vista, y «otros fuera del
// filtro», sin cuántos, si hay más (decisión 7). "" si no hay ninguno.
func (m *model) sharedText(ids []string) string {
	if len(m.filter) == 0 {
		return strings.Join(ids, ", ")
	}
	var shown []string
	hidden := false
	for _, id := range ids {
		// Uno que no está en la lista se creó después de cargarla: cuenta
		// como oculto.
		if e := m.entries[id]; e != nil && inFilter(m.projects[e.project], m.filter) {
			shown = append(shown, id)
		} else {
			hidden = true
		}
	}
	switch {
	case !hidden:
		return strings.Join(shown, ", ")
	case len(shown) == 0:
		return "workspaces fuera del filtro"
	}
	return strings.Join(shown, ", ") + " y otros fuera del filtro"
}

// frow es una fila elegible de la pestaña.
type frow struct {
	kind    string // agent, account, file, openin, downloads, upgrade, rollback, port
	agent   *commands.AgentAccounts
	account *commands.AgentAccountEntry
	file    *commands.InboxFile
	port    *commands.ListenedPort
}

// tabRows son las filas elegibles de la pestaña a la vista.
func (m *model) tabRows() []frow {
	f := m.ficha
	st := f.cur()
	if !st.loaded {
		return nil
	}
	var out []frow
	switch f.tab {
	case tabAccounts:
		for i := range st.accounts.Agents {
			a := &st.accounts.Agents[i]
			out = append(out, frow{kind: "agent", agent: a})
			for j := range a.Accounts {
				out = append(out, frow{kind: "account", agent: a, account: &a.Accounts[j]})
			}
		}
	case tabInbox:
		for i := range st.inbox.Files {
			out = append(out, frow{kind: "file", file: &st.inbox.Files[i]})
		}
	case tabSettings:
		out = append(out, frow{kind: "openin"}, frow{kind: "downloads"})
	case tabExperience:
		out = append(out, m.experienceRows()...)
	case tabNetwork:
		for _, i := range sortedPorts(st.ports.Ports) {
			out = append(out, frow{kind: "port", port: &st.ports.Ports[i]})
		}
	}
	return out
}

// selectedRow es la fila elegida, si hay.
func (m *model) selectedRow() (frow, bool) {
	rows := m.tabRows()
	if m.ficha.row < 0 || m.ficha.row >= len(rows) {
		return frow{}, false
	}
	return rows[m.ficha.row], true
}

// waiting dice si se espera un inicio de sesión en el workspace de la ficha.
func (m *model) waiting() bool { return m.waits[m.ficha.ws] != nil }

// accountsIdle dice si cuentas acepta una acción: sin otra en curso ni una
// espera en el workspace (decisión 5).
func (m *model) accountsIdle() bool {
	return m.ficha.tab == tabAccounts && !m.ficha.cur().acting && !m.waiting()
}

// canUse dice si ⏎ deja activa la cuenta de r.
func (m *model) canUse(r frow) bool {
	return r.kind == "account" && m.accountsIdle() && !r.account.Active && !r.account.Damaged && !r.agent.Unsaved
}

// canSave dice si `s` guarda la sesión del agente de r.
func (m *model) canSave(r frow) bool {
	return r.agent != nil && m.accountsIdle() && r.agent.Unsaved
}

// canAdd dice si `+` agrega otra cuenta del agente de r.
func (m *model) canAdd(r frow) bool {
	return r.agent != nil && m.accountsIdle() && !r.agent.Unsaved
}

// enterLabel es lo que hace ⏎ en la fila elegida, para la barra; "" si nada.
func (m *model) enterLabel() string {
	r, ok := m.selectedRow()
	if !ok || m.ficha.cur().acting {
		return ""
	}
	switch r.kind {
	case "account":
		if m.canUse(r) {
			return "usar"
		}
	case "file":
		return "abrir"
	case "openin", "downloads":
		return "cambiar…"
	case "upgrade":
		return "actualizar…"
	case "rollback":
		return "volver…"
	case "port":
		switch {
		case r.port.Forward != nil:
			return "abrir"
		case forwardable(*r.port):
			return "reenviar"
		}
	}
	return ""
}

// canRetryTab dice si `t` sirve en la pestaña: su consulta falló en la
// conexión SSH.
func (m *model) canRetryTab() bool {
	st := m.ficha.cur()
	return !st.loading && st.err != nil && st.err.code == "target.ssh_failed"
}

// bodyRoom es cuántas filas de la pestaña entran en la ficha.
func (m *model) bodyRoom() int { return max(1, m.height-2-2-fichaHead) }

func (m *model) keyFicha(k tea.KeyPressMsg) tea.Cmd {
	f := m.ficha
	if f.dlg != nil {
		return m.keyDialog(k)
	}
	m.notice = ""
	switch k.String() {
	case "right", "l":
		if i := slices.Index(fichaTabs, f.tab); i < len(fichaTabs)-1 {
			return m.showTab(fichaTabs[i+1])
		}
	case "left", "h":
		if i := slices.Index(fichaTabs, f.tab); i > 0 {
			return m.showTab(fichaTabs[i-1])
		}
		m.closeFicha()
	case "esc":
		// Con una espera en cuentas, esc la corta; ← vuelve a la lista.
		if f.tab == tabAccounts && m.waiting() {
			m.waits[f.ws].stop()
			return nil
		}
		m.closeFicha()
	case "down", "j":
		m.fichaMove(1)
	case "up", "k":
		m.fichaMove(-1)
	case "pgdown":
		f.top, f.follow = f.top+m.bodyRoom()/2, false
	case "pgup":
		f.top, f.follow = max(0, f.top-m.bodyRoom()/2), false
	case "enter":
		return m.fichaEnter()
	case "r":
		return m.readTab(f.tab, false)
	case "t":
		if m.canRetryTab() {
			return m.readTab(f.tab, true)
		}
		if m.canRepeat() {
			return m.cedeTab(f.cur().retry)
		}
	case "y", "Y", "u", "p":
		return m.keyInbox(k.String())
	case "s":
		if r, ok := m.selectedRow(); ok && m.canSave(r) {
			agent := r.agent.Agent
			f.dlg = &dialog{kind: dlgInput, purpose: "save", agent: agent, title: "guardar la sesión",
				intro: []string{"Nombre para la sesión de " + agent + " (vacío cancela):"}}
		}
	case "+":
		if r, ok := m.selectedRow(); ok && m.canAdd(r) {
			f.dlg = m.addDialog(r.agent)
		}
	case "c":
		if f.tab != tabAccounts && m.canAccounts(m.entries[f.ws]) {
			return m.showTab(tabAccounts)
		}
	case "space":
		m.mode, m.menuText = modeMenu, ""
		m.menuReset()
	case "f":
		return m.do("act:filter")
	case "?":
		return m.do("act:help")
	case "tab":
		return m.toggleAdmin()
	case "q", "ctrl+c":
		return m.askQuit()
	}
	return nil
}

// fichaMove elige la fila delta más abajo, y la vista la sigue.
func (m *model) fichaMove(delta int) {
	f := m.ficha
	n := len(m.tabRows())
	if n == 0 {
		return
	}
	f.row, f.follow = min(max(f.row+delta, 0), n-1), true
}

// fichaEnter hace lo que dice la barra para la fila elegida.
func (m *model) fichaEnter() tea.Cmd {
	f := m.ficha
	r, ok := m.selectedRow()
	if !ok || f.cur().acting {
		return nil
	}
	switch r.kind {
	case "account":
		if m.canUse(r) {
			return m.useAccount(r.agent.Agent, r.account.Name)
		}
	case "file":
		return m.openInboxFile(*r.file)
	case "openin":
		st := f.cur().settings
		d := &dialog{kind: dlgChoice, purpose: "openin", title: "abrir rutas en",
			intro: []string{"Dónde abre `yoby view` las rutas de " + f.ws + ":"}}
		for _, v := range commands.OpenInChoices {
			d.options = append(d.options, option{id: v, name: openInNames[v] + " (" + v + ")"})
			if v == st.OpenIn.Value {
				d.at = len(d.options) - 1
			}
		}
		if st.OpenIn.Origin == "workspace" {
			d.options = append(d.options, option{id: commands.SettingInherit, name: "heredar"})
		}
		f.dlg = d
	case "upgrade":
		f.dlg = m.upgradeDialog(false)
	case "rollback":
		return m.reviewRollback()
	case "port":
		switch {
		case r.port.Forward != nil:
			return m.openForward(r.port.Port)
		case forwardable(*r.port):
			return m.forwardPort(r.port.Port, strconv.Itoa(int(r.port.Port)))
		}
	case "downloads":
		if f.cur().settings.Downloads.Origin == "workspace" {
			f.dlg = &dialog{kind: dlgChoice, purpose: "downloads", title: "descargas", options: []option{
				{id: "pick", name: "elegir otra carpeta"}, {id: commands.SettingInherit, name: "heredar"},
			}}
		} else {
			return m.pickDownloads()
		}
	}
	return nil
}

// openInNames son los lugares de `view` por su nombre en español.
var openInNames = map[string]string{"floating": "panel flotante", "right": "panel derecho", "down": "panel abajo", "tab": "pestaña"}

// originNames son los orígenes de un ajuste.
var originNames = map[string]string{"default": "por defecto", "local": "de este host", "workspace": "del workspace"}

// useAccount deja activa una cuenta guardada.
func (m *model) useAccount(agent, account string) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.act(tabAccounts, func(ctx context.Context) []note {
		res, err := cmds.AccountUse(ctx, commands.AgentAccountOptions{Agent: agent, Account: account, Workspace: ws})
		return accountNotes(agent, res, err)
	})
}

// accountNotes dice, con textos del manager, cómo terminó un cambio de cuenta.
// Corre fuera de Update: no lee el modelo.
func accountNotes(agent string, res commands.AgentAccountResult, err error) []note {
	if err != nil {
		return []note{errNote(err)}
	}
	var out []note
	switch res.Status {
	case "activated":
		out = append(out, note{st: sOK, text: agent + " usa la cuenta " + res.Account + "."})
	case "unchanged":
		out = append(out, note{st: sOK, text: agent + " ya usaba la cuenta " + res.Account + "."})
	case "saved", "updated":
		out = append(out, note{st: sOK, text: "La cuenta " + res.Account + " de " + agent + " quedó guardada y activa."})
	}
	if len(res.AlsoAffected) > 0 {
		out = append(out, note{st: sSub, kind: noteChanged, ids: res.AlsoAffected})
	}
	if res.Notice != "" {
		out = append(out, note{st: sSub, text: res.Notice})
	}
	for _, w := range res.Warnings {
		out = append(out, note{st: sWarn, kind: noteWarn, fail: &failure{message: w}})
	}
	return out
}

// noteText es el texto de una línea de aviso, con la regla del filtro
// aplicada al mostrarla: los errores, los avisos y los otros workspaces
// pueden nombrar lo que el filtro oculta (decisión 7).
func (m *model) noteText(tab fichaTab, ws string, n note) string {
	switch n.kind {
	case noteError, noteWarn:
		cli := cliOf(tab, ws)
		if n.fail.catalog {
			cli = "yoby catalog validate"
		}
		text := m.private(n.fail.message, n.fail.code, n.fail.catalog, cli)
		if n.kind == noteWarn {
			return "Aviso: " + text
		}
		return text
	case noteChanged:
		return "También cambió en: " + m.sharedText(n.ids) + "."
	case noteSignedOut:
		return "También quedó sin sesión en: " + m.sharedText(n.ids) + "."
	}
	return n.text
}

// addDialog pide el nombre de otra cuenta, diciendo antes el alcance
// previsto con lo que dio la lista (decisión 5).
func (m *model) addDialog(a *commands.AgentAccounts) *dialog {
	f := m.ficha
	intro := []string{}
	if a.Session == "complete" {
		where := "Al aceptar, " + a.Agent + " queda sin sesión aquí"
		if shared := m.sharedText(f.cur().accounts.SharedWith); shared != "" {
			where += " y en " + shared
		}
		intro = append(intro, where+", hasta que inicies la otra.")
	}
	intro = append(intro, "Nombre de la cuenta nueva de "+a.Agent+" (vacío cancela):")
	return &dialog{kind: dlgInput, purpose: "add", agent: a.Agent, title: "agregar otra cuenta", intro: intro}
}

// startAdd agrega una cuenta: `use --new` con la espera pedida por el
// manager. La espera es del modelo (decisión 5).
func (m *model) startAdd(agent, name string) tea.Cmd {
	ws, cmds, send := m.ficha.ws, m.cmds, m.send
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	w := &loginWait{agent: agent, account: name, cancel: cancel}
	m.waits[ws] = w
	m.ficha.state(tabAccounts).notice = nil
	// Lo que dice la espera, a la vista: la pestaña desde arriba.
	m.ficha.top, m.ficha.follow = 0, false
	return m.background(func() tea.Msg {
		defer cancel()
		res, err := cmds.AccountUse(ctx, commands.AgentAccountOptions{
			Agent: agent, Account: name, Workspace: ws, New: true, WaitLogin: true,
			SignedOut: func(r commands.AgentAccountResult) {
				if send != nil {
					send(signedOutMsg{ws: ws, wait: w, res: r})
				}
			},
		})
		return loginDoneMsg{ws: ws, wait: w, res: res, err: err}
	})
}

// loginDone termina una espera y, si la ficha de su workspace está abierta,
// dice cómo terminó.
func (m *model) loginDone(msg loginDoneMsg) tea.Cmd {
	w := msg.wait
	if m.waits[msg.ws] == w {
		delete(m.waits, msg.ws)
	}
	var notes []note
	switch {
	case msg.err == nil:
		notes = accountNotes(w.agent, msg.res, nil)
		if w.previous != "" {
			notes = append(notes, note{st: sSub, text: "La anterior, " + w.previous + ", quedó guardada."})
		}
	case w.stopped || errors.Is(msg.err, context.Canceled):
		notes = append(notes, note{st: sWarn, text: "Se dejó de esperar el inicio de sesión de " + w.agent + "."})
		if w.previous != "" {
			notes = append(notes, note{st: sSub, text: "⏎ sobre " + w.previous + " la vuelve a activar."})
		}
		if w.signedOut {
			notes = append(notes, note{st: sSub, text: "Si llegaste a iniciar la otra sesión, s la guarda."})
		}
	default:
		notes = append(notes, errNote(msg.err))
	}
	f := m.ficha
	if f == nil || f.ws != msg.ws {
		return nil
	}
	f.state(tabAccounts).notice = notes
	if f.tab != tabAccounts {
		return nil
	}
	f.top, f.follow = 0, false
	return m.readTab(tabAccounts, false)
}

// inboxDialog ofrece las dos limpiezas, con los archivos de la lista a la
// vista: primero los viejos, y sin una opción vacía (decisión 8).
func (m *model) inboxDialog() *dialog {
	files := m.ficha.cur().inbox.Files
	cutoff := m.now().Add(-commands.DefaultInboxAge)
	var old []commands.InboxFile
	for _, file := range files {
		if file.ModTime.Before(cutoff) {
			old = append(old, file)
		}
	}
	d := &dialog{kind: dlgChoice, purpose: "inbox", title: "limpiar el inbox"}
	if len(old) > 0 {
		d.options = append(d.options, option{id: "old", name: "más de 7 días: " + filesCount(old), files: old})
	}
	if len(files) > 0 {
		d.options = append(d.options, option{id: "all", name: "todos: " + filesCount(files), files: slices.Clone(files)})
	}
	if len(d.options) == 0 {
		return nil
	}
	return d
}

// filesCount dice cuántos archivos son y cuánto suman.
func filesCount(files []commands.InboxFile) string {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	what := "archivos"
	if len(files) == 1 {
		what = "archivo"
	}
	return fmt.Sprintf("%d %s (%s)", len(files), what, humanSize(total))
}

// humanSize es un tamaño en B, KB, MB o GB.
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, units := float64(n)/unit, []string{"KB", "MB", "GB", "TB"}
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// cleanInbox borra lo confirmado, y nada más (decisión 8).
func (m *model) cleanInbox(files []commands.InboxFile) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.inboxAct("limpiar el inbox", func(ctx context.Context) (fichaDoneMsg, error) {
		res, err := cmds.InboxClean(ctx, commands.InboxOptions{Workspace: ws, Yes: true, Files: files})
		if err != nil && errorCode(err) != "inbox.clean_failed" {
			return fichaDoneMsg{}, err
		}
		removed := 0
		var out []note
		for _, f := range res.Files {
			name := commands.InboxDisplayName(f.Name)
			switch f.Status {
			case commands.InboxRemoved:
				removed++
			case commands.InboxSkipped:
				out = append(out, note{st: sWarn, text: "Omitido " + name + ": " + reasonOr(f.Reason, "ya no es el mismo archivo") + "."})
			case commands.InboxFailed:
				// El motivo viene del target: pasa por la regla del filtro.
				out = append(out, note{st: sDanger, kind: noteError,
					fail: &failure{message: noControls("No se pudo borrar " + name + ": " + reasonOr(f.Reason, "sin motivo") + ".")}})
			}
		}
		what := fmt.Sprintf("Se borraron %d archivos.", removed)
		if removed == 1 {
			what = "Se borró 1 archivo."
		}
		return fichaDoneMsg{changed: true, notice: append([]note{{st: sOK, text: what}}, out...)}, nil
	})
}

func reasonOr(reason, fallback string) string {
	if reason == "" {
		return fallback
	}
	return reason
}

// changeSetting cambia un ajuste del workspace.
func (m *model) changeSetting(opts commands.WorkspaceSettingsOptions) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	opts.Workspace = ws
	return m.act(tabSettings, func(ctx context.Context) []note {
		res, err := cmds.Settings(ctx, opts)
		if err != nil {
			return []note{errNote(err)}
		}
		if !res.Changed {
			return []note{{st: sSub, text: "No cambió nada."}}
		}
		return []note{{st: sOK, text: "Guardado en local.toml."}}
	})
}

// saveSession guarda la sesión sin guardar de un agente, sin renombrar una
// cuenta que ya esté guardada (decisión 5).
func (m *model) saveSession(agent, name string) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.act(tabAccounts, func(ctx context.Context) []note {
		res, err := cmds.AccountSave(ctx, commands.AgentAccountOptions{Agent: agent, Account: name, Workspace: ws, OnlyUnsaved: true})
		if err == nil && res.Status == "unchanged" {
			return []note{{st: sSub, text: "La sesión de " + agent + " ya estaba guardada como " + res.Account + "."}}
		}
		return accountNotes(agent, res, err)
	})
}

// dialogKind es qué pide una ventana de la ficha.
type dialogKind int

const (
	dlgChoice dialogKind = iota
	dlgInput
	dlgConfirm
)

// option es una opción de una ventana de elegir.
type option struct {
	id, name string
	files    []commands.InboxFile
}

// dialog es una ventana sobre la ficha.
type dialog struct {
	kind    dialogKind
	purpose string
	title   string
	intro   []string
	options []option
	at      int
	text    string
	back    int // el cursor de text (textedit.go)
	// top es la primera fila a la vista de una lista de archivos.
	top   int
	agent string
	files []commands.InboxFile
	// clip son los archivos que se confirman para subirlos, y clipWhat, cómo
	// se nombran.
	clip     []commands.ClipboardFile
	clipWhat string
	// port es el puerto de una ventana de la pestaña puertos.
	port uint16
}

func (m *model) keyDialog(k tea.KeyPressMsg) tea.Cmd {
	f := m.ficha
	d := f.dlg
	switch k.String() {
	case "esc":
		f.dlg = nil
		return nil
	case "pgdown":
		d.top += max(1, m.dialogRoom()/2)
		return nil
	case "pgup":
		d.top = max(0, d.top-max(1, m.dialogRoom()/2))
		return nil
	}
	switch d.kind {
	case dlgChoice:
		switch k.String() {
		case "down", "j", "ctrl+n":
			d.at, d.top = min(d.at+1, len(d.options)-1), 0
		case "up", "k", "ctrl+p":
			d.at, d.top = max(d.at-1, 0), 0
		case "enter":
			return m.chooseOption()
		}
	case dlgInput:
		switch k.String() {
		case "enter":
			return m.submitText()
		default:
			d.text, d.back, _, _ = editText(d.text, d.back, k)
		}
	case dlgConfirm:
		if k.String() == "enter" {
			if d.purpose == "upload" {
				// Sin ver qué se sube no se confirma.
				if _, ok := m.uploadLines(d, windowWidth(m.width), m.height); !ok {
					return nil
				}
			}
			f.dlg = nil
			switch d.purpose {
			case "upgrade":
				return m.applyExperience(false)
			case "rollback":
				return m.applyExperience(true)
			case "upload":
				// Exactamente los que se mostraron.
				return m.upload("subir "+d.clipWhat, commands.SendOptions{Confirmed: d.clip})
			}
			return m.cleanInbox(d.files)
		}
	}
	return nil
}

// chooseOption sigue con la opción elegida.
func (m *model) chooseOption() tea.Cmd {
	f := m.ficha
	d := f.dlg
	if d.at < 0 || d.at >= len(d.options) {
		return nil
	}
	o := d.options[d.at]
	f.dlg = nil
	switch d.purpose {
	case "inbox":
		// Confirmar es un paso aparte, con los archivos de la opción.
		f.dlg = &dialog{kind: dlgConfirm, purpose: "confirm", title: "borrar del inbox", files: o.files,
			intro: []string{"¿Borrar de inbox/ de " + f.ws + " " + filesCount(o.files) + "?"}}
	case "openin":
		return m.changeSetting(commands.WorkspaceSettingsOptions{OpenIn: o.id})
	case "appear":
		v := o.id
		return m.setPort(commands.WorkspacePortOptions{Port: strconv.Itoa(int(d.port)), OnAppear: &v})
	case "downloads":
		if o.id == "pick" {
			return m.pickDownloads()
		}
		return m.changeSetting(commands.WorkspaceSettingsOptions{Downloads: commands.SettingInherit})
	}
	return nil
}

// submitText sigue con lo escrito; vacío cancela.
func (m *model) submitText() tea.Cmd {
	f := m.ficha
	d := f.dlg
	text := strings.TrimSpace(d.text)
	f.dlg = nil
	if text == "" {
		return nil
	}
	switch d.purpose {
	case "fwd-local", "label", "local", "port-add":
		return m.submitPort(d, text)
	case "save":
		return m.saveSession(d.agent, text)
	case "add":
		// Entre pedir el nombre y aceptarlo pudo empezar otra espera.
		if m.waiting() {
			return nil
		}
		return m.startAdd(d.agent, text)
	}
	return nil
}

// dialogRoom es cuántas filas de archivos entran en una ventana.
func (m *model) dialogRoom() int { return max(3, m.height-14) }
