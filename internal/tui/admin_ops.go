package tui

import (
	"context"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// targetCheck es la prueba de conexión de un servidor en esta sesión: en
// curso, o su último resultado (design.md, decisión 3).
type targetCheck struct {
	running bool
	cancel  context.CancelFunc
	seq     uint64
	// res es el resultado de la última prueba, también si falló; fail, el
	// error de una que no llegó a comprobar nada.
	res  *commands.TargetCheckResult
	fail *failure
	// stale dice que la prueba en curso se cortó porque ya no vale (se
	// editó o se borró el servidor): su resultado no se muestra.
	stale bool
}

// checkedMsg es el resultado de una prueba de conexión.
type checkedMsg struct {
	target string
	seq    uint64
	res    commands.TargetCheckResult
	err    error
}

// checking dice si se está probando el servidor id.
func (m *model) checking(id string) bool {
	c := m.checks[id]
	return c != nil && c.running
}

// startCheck prueba la conexión de id en segundo plano, sin preguntas, o
// con la terminal cedida. Una segunda prueba a la vez no se lanza.
func (m *model) startCheck(id string, ceded bool) tea.Cmd {
	if id == "" || m.checking(id) {
		return nil
	}
	m.seq++
	ctx, cancel := context.WithCancel(m.ctx)
	c := &targetCheck{running: true, cancel: cancel, seq: m.seq}
	if old := m.checks[id]; old != nil {
		c.res, c.fail = old.res, old.fail
	}
	m.checks[id] = c
	seq, cmds := m.seq, m.cmds
	if !ceded {
		ctx = commands.WithoutPrompts(ctx)
		return m.background(func() tea.Msg {
			defer cancel()
			res, err := cmds.TargetCheck(ctx, commands.TargetCheckOptions{ID: id})
			return checkedMsg{target: id, seq: seq, res: res, err: err}
		})
	}
	run := &cededRun{intro: fmt.Sprintf("yoby: probando la conexión con %s en esta terminal; Ctrl+C la cancela.\n", id), ceding: m.ceding, cancel: cancel}
	var res commands.TargetCheckResult
	var err error
	run.run = func(io.Writer) { res, err = cmds.TargetCheck(ctx, commands.TargetCheckOptions{ID: id}) }
	return tea.Exec(run, func(error) tea.Msg {
		cancel()
		return checkedMsg{target: id, seq: seq, res: res, err: err}
	})
}

func (m *model) checked(msg checkedMsg) {
	c := m.checks[msg.target]
	if c == nil || c.seq != msg.seq {
		return
	}
	// Una respuesta de un servidor que ya no está a la vista, o de una
	// prueba que ya no vale, no se muestra.
	if c.stale || !m.admTargetShown(msg.target) {
		delete(m.checks, msg.target)
		return
	}
	c.running, c.res, c.fail = false, nil, nil
	res := msg.res
	if msg.err != nil {
		if e, ok := commands.AsError(msg.err); ok {
			if d, ok := e.Details.(commands.TargetCheckResult); ok {
				res = d
			}
		}
	}
	if len(res.Checks) > 0 {
		c.res = &res
		return
	}
	if msg.err != nil {
		c.fail = newFailure("", msg.err, false, nil)
	}
}

// cancelChecks corta las pruebas en curso.
func (m *model) cancelChecks() {
	for _, c := range m.checks {
		if c.running {
			c.cancel()
		}
	}
}

// checkFailed es la comprobación que falló primero, si hay una.
func checkFailed(res *commands.TargetCheckResult) (commands.TargetCheckItem, bool) {
	if res == nil {
		return commands.TargetCheckItem{}, false
	}
	for _, c := range res.Checks {
		if c.Status == commands.TargetCheckFailed {
			return c, true
		}
	}
	return commands.TargetCheckItem{}, false
}

// canCheckInTerminal dice si t sirve: la última prueba de id falló en la
// conexión SSH, que puede pedir algo por la terminal.
func (m *model) canCheckInTerminal(id string) bool {
	c := m.checks[id]
	if c == nil || c.running {
		return false
	}
	if f, ok := checkFailed(c.res); ok {
		return f.Name == commands.TargetCheckConnection && f.Code == "target.ssh_failed"
	}
	return c.fail != nil && c.fail.code == "target.ssh_failed"
}

// targetStatus es el estado de un servidor en la lista: el de la última
// prueba o, sin prueba, el de la última consulta de sus workspaces.
func (m *model) targetStatus(id string) (mark, text string, st lipgloss.Style) {
	if c := m.checks[id]; c != nil {
		switch {
		case c.running:
			return "◐", "probando…", sInfo
		case c.res != nil:
			f, failed := checkFailed(c.res)
			switch {
			case !failed:
				return "●", "listo", sOK
			case f.Name == commands.TargetCheckConnection:
				return "✕", "no responde", sDanger
			}
			return "◑", "incompleto", sWarn
		case c.fail != nil:
			return "✕", "no responde", sDanger
		}
	}
	if st := m.targets[id]; st != nil && st.err != nil {
		return "✕", "no responde", sDanger
	} else if st != nil && st.answered {
		return "○", "responde", sOK
	}
	return "·", "sin consultar", sMuted
}

// adminBusy dice si se está guardando o borrando la fila id de la entidad
// elegida.
func (m *model) adminBusy(id string) bool {
	return m.form != nil && m.form.busy && m.form.edit == id
}

// adminConfirm es el borrado de un servidor o una identidad que se
// confirma: empieza en «cancelar».
type adminConfirm struct {
	kind   adminKind
	id     string
	filter string
	yes    bool
	// labels son las del proyecto que se borra: su resultado se juzga con
	// ellas, aunque ya no esté en los datos releídos.
	labels []string
}

// adminDeletedMsg es el resultado de borrar un servidor o una identidad.
type adminDeletedMsg struct {
	kind    adminKind
	id      string
	filter  string
	target  commands.TargetDeleteResult
	ident   commands.IdentityDeleteResult
	project commands.ProjectDeleteResult
	labels  []string
	err     error
}

func (m *model) keyAdminConfirm(k tea.KeyPressMsg) tea.Cmd {
	c := m.admConfirm
	switch k.String() {
	case "esc", "q":
		m.admConfirm = nil
		m.mode = m.home()
	case "left", "right", "h", "l", "tab":
		c.yes = !c.yes
	case "enter":
		m.admConfirm = nil
		m.mode = m.home()
		if c.yes {
			return m.startAdminDelete(c)
		}
	case "ctrl+c":
		m.admConfirm = nil
		m.mode = m.home()
		return m.askQuit()
	}
	return nil
}

// startAdminDelete borra en segundo plano: ni target delete ni identity
// delete se conectan a nada (decisión 9).
func (m *model) startAdminDelete(c *adminConfirm) tea.Cmd {
	m.admOps++
	ctx, cmds := m.ctx, m.cmds
	return m.background(func() tea.Msg {
		msg := adminDeletedMsg{kind: c.kind, id: c.id, filter: c.filter, labels: c.labels}
		switch c.kind {
		case kindTargets:
			msg.target, msg.err = cmds.TargetDelete(ctx, commands.TargetDeleteOptions{ID: c.id})
		case kindProjects:
			msg.project, msg.err = cmds.ProjectDelete(ctx, commands.ProjectDeleteOptions{ID: c.id})
		default:
			msg.ident, msg.err = cmds.IdentityDelete(ctx, commands.IdentityDeleteOptions{ID: c.id})
		}
		return msg
	})
}

func (m *model) adminDeleted(msg adminDeletedMsg) tea.Cmd {
	m.admOps--
	if msg.err != nil {
		m.showInfo("borrar", true, func(m *model) []string { return m.deletedLines(msg) })
		return m.loadAdmin()
	}
	if msg.kind == kindTargets {
		m.dropCheck(msg.id)
	}
	m.notice = msg.kind.singular() + " borrado"
	if msg.kind == kindIdentities {
		m.notice = "identidad borrada"
	}
	m.showInfo("borrado", false, func(m *model) []string { return m.deletedLines(msg) })
	if msg.kind == kindProjects {
		// No tiene workspaces, así que ninguna fila lo nombra: sus labels ya
		// no se ofrecen en el filtro.
		delete(m.projects, msg.id)
		return tea.Batch(m.loadAdmin(), m.reloadProjects())
	}
	return m.loadAdmin()
}

// deletedLines es lo que dice la ventana del resultado de un borrado, con
// el filtro de ahora: si cambió desde que se confirmó, también mientras la
// ventana espera o está a la vista, lo borrado ya no se nombra.
func (m *model) deletedLines(msg adminDeletedMsg) []string {
	// Lo borrado se nombra si el filtro es el mismo con que se confirmó, o
	// si ya no hay filtro.
	named := msg.filter == m.filterKey() || len(m.filter) == 0
	if msg.kind == kindProjects {
		// Con las labels que tenía al confirmarlo: ya no está en el catálogo.
		named = named || inFilter(&project{id: msg.id, labels: msg.labels}, m.filter)
	}
	article := map[adminKind]string{kindTargets: "un servidor", kindIdentities: "una identidad", kindProjects: "un proyecto"}[msg.kind]
	if msg.err != nil {
		var lines []string
		if text, ok := m.inUseText(msg.kind, msg.id, msg.err, named); ok {
			lines = append(lines, text)
		} else {
			code, text, catalog := errorCode(msg.err), errorText(msg.err), false
			if e, ok := commands.AsError(msg.err); ok {
				catalog = catalogError(e)
			}
			cli := map[adminKind]string{kindTargets: "yoby target delete", kindIdentities: "yoby identity delete", kindProjects: "yoby project delete"}[msg.kind]
			if named {
				lines = append(lines, m.adminPrivate(text, code, catalog, cli+" "+msg.id))
			} else {
				// Ni el detalle ni la línea para verlo nombran lo oculto.
				hint := "el detalle puede nombrar algo que el filtro oculta: se ve con `" + cli + "` y su nombre"
				if code != "" {
					hint = code + "; " + hint
				}
				lines = append(lines, hint)
			}
		}
		title := "No se pudo borrar " + msg.id
		if !named {
			title = "No se pudo borrar " + article
		}
		return append([]string{title}, lines...)
	}
	var lines []string
	switch msg.kind {
	case kindProjects:
		r := msg.project
		if !named {
			lines = append(lines, "Se borró un proyecto fuera del filtro; ninguna máquina se tocó.")
			if r.Leftover != "" {
				lines = append(lines, "Quedó en el catálogo una carpeta que no se pudo limpiar: la borra el siguiente borrado de ese proyecto.")
			}
			return lines
		}
		lines = append(lines, "Proyecto "+r.ID+" borrado del catálogo, con sus capas de mise; ninguna máquina se tocó.")
		lines = append(lines, r.Notices...)
	case kindTargets:
		r := msg.target
		if !named {
			return []string{"Se borró un servidor del catálogo; su máquina no se tocó."}
		}
		lines = append(lines, fmt.Sprintf("Servidor %s borrado del catálogo.", r.ID))
		if r.ThisMachineCleared {
			lines = append(lines, "local.toml ya no lo declara como esta máquina.")
		}
		lines = append(lines, fmt.Sprintf("En esa máquina quedan, sin tocar, su raíz de yoby (%s) y la copia del binario (%s): bórralas a mano si ya no las usas.", r.Remains.Root, r.Remains.Binaries))
	case kindIdentities:
		r := msg.ident
		targets := make([]string, 0, len(r.Remains))
		for _, t := range r.Remains {
			targets = append(targets, t.Target)
		}
		visible, hidden := split(targets, m.admTargetShown)
		if !named {
			lines = append(lines, "Se borró una identidad del catálogo.")
			if len(targets) > 0 {
				lines = append(lines, "Pueden quedar sus carpetas en "+namedCount(visible, hidden)+".")
			}
			return lines
		}
		lines = append(lines, fmt.Sprintf("Identidad %s borrada del catálogo.", r.ID))
		if len(r.RemovedKeys) > 0 {
			lines = append(lines, "Se quitaron de local.toml sus llaves, que siguen en esta máquina: "+strings.Join(r.RemovedKeys, ", ")+".")
		}
		if len(targets) > 0 {
			lines = append(lines, "En cada servidor pueden quedar sus carpetas; bórralas a mano si ya no las usas:")
			for _, t := range r.Remains {
				if m.admTargetShown(t.Target) {
					lines = append(lines, "  "+t.Target+": "+strings.Join(t.Dirs, ", "))
				}
			}
			if hidden > 0 {
				lines = append(lines, "  y en "+namedCount(nil, hidden)+".")
			}
		}
		lines = append(lines, r.Notices...)
	}
	return lines
}

// inUseText es el error de algo que está en uso, armado con sus detalles:
// nombra lo que está a la vista y cuenta lo que el filtro oculta.
func (m *model) inUseText(kind adminKind, id string, err error, named bool) (string, bool) {
	uses, ok := m.inUseParts(kind, err)
	if !ok {
		return "", false
	}
	subject := id
	if !named {
		subject = map[adminKind]string{kindTargets: "ese servidor", kindIdentities: "esa identidad", kindProjects: "ese proyecto"}[kind]
	}
	return "No se puede borrar " + subject + ": " + strings.Join(uses, " y ") + ".", true
}

// inUseParts son los usos de un error target.in_use o identity.in_use, con
// lo oculto contado.
func (m *model) inUseParts(kind adminKind, err error) ([]string, bool) {
	e, ok := commands.AsError(err)
	if !ok || (e.Code != "target.in_use" && e.Code != "identity.in_use" && e.Code != "project.in_use") {
		return nil, false
	}
	d, _ := e.Details.(map[string][]string)
	var uses []string
	if ps := d["projects"]; len(ps) > 0 {
		v, h := split(ps, func(p string) bool { return inFilter(m.admProject(p), m.filter) })
		uses = append(uses, "la permiten "+namedCount(v, h))
	}
	if ws := d["workspaces"]; len(ws) > 0 {
		v, h := split(ws, m.admWsShown)
		verb := "tiene los workspaces "
		if kind == kindIdentities {
			verb = "la usan los workspaces "
		}
		uses = append(uses, verb+namedCount(v, h))
	}
	return uses, true
}

// infoWindow es lo que dejó una acción de administrar, hasta cerrarlo. Sus
// filas se arman al dibujarla, con el filtro de ese momento: una ventana
// que espera detrás de otra no nombra lo que el filtro pasó a ocultar.
type infoWindow struct {
	title string
	bad   bool
	build func(m *model) []string
	// top es la primera fila a la vista, si no entran todas.
	top int
}

// showInfo muestra la ventana ahora, si no hay otra abierta; si no, al
// cerrarse la que está.
func (m *model) showInfo(title string, bad bool, build func(m *model) []string) {
	m.info = &infoWindow{title: title, bad: bad, build: build}
	switch m.mode {
	case modeAdmin, modeList, modeFicha:
		m.mode = modeInfo
	}
}

func (m *model) keyInfo(k tea.KeyPressMsg) tea.Cmd {
	in := m.info
	switch k.String() {
	case "enter", "esc", "q", "space":
		m.info = nil
		m.mode = m.home()
	case "down", "j", "ctrl+n":
		in.top++
	case "up", "k", "ctrl+p":
		in.top = max(0, in.top-1)
	case "pgdown":
		in.top += max(1, m.height/2)
	case "pgup":
		in.top = max(0, in.top-max(1, m.height/2))
	case "ctrl+c":
		m.info = nil
		m.mode = m.home()
		return m.askQuit()
	}
	return nil
}

// infoLines son las filas de la ventana de lo que dejó una acción, de bw de
// ancho, en una pantalla de h filas: si no entran, se recorren con ↑↓.
func (m *model) infoLines(bw, h int) (title string, lines []string) {
	in := m.info
	for i, l := range in.build(m) {
		st := sSub
		if i == 0 {
			st = sBold
			if in.bad {
				st = sDanger
			}
		}
		for _, w := range wrap(l, bw-4) {
			lines = append(lines, st.Render(w))
		}
	}
	room := max(3, h-6)
	if len(lines)+2 <= room {
		in.top = 0
		return in.title, append(lines, "", sMuted.Render("⏎ cierra"))
	}
	inner := room - 1
	in.top = min(max(in.top, 0), len(lines)-inner)
	view := append([]string{}, lines[in.top:in.top+inner]...)
	tail := "↑ vuelve arriba · ⏎ cierra"
	if rest := len(lines) - in.top - inner; rest > 0 {
		tail = fmt.Sprintf("↓ %d más · ⏎ cierra", rest)
	}
	return in.title, append(view, sMuted.Render(tail))
}

// confirmLines son las filas de la confirmación de un borrado.
func (m *model) confirmLines(bw int) (title string, lines []string) {
	c := m.admConfirm
	what := "el servidor"
	text := "Se borra del catálogo; no toca la máquina: su raíz de yoby y la copia del binario quedan allí."
	switch c.kind {
	case kindIdentities:
		what = "la identidad"
		text = "Se borra del catálogo y se quitan sus llaves de local.toml; no toca ninguna máquina: los archivos de las llaves y sus carpetas en cada servidor quedan."
	case kindProjects:
		what = "el proyecto"
		text = "Se borra del catálogo con sus capas de mise; no toca ninguna máquina."
	}
	lines = append(lines, sBold.Render("¿Borrar "+what+" "+c.id+"?"), "")
	for _, l := range wrap(text, bw-4) {
		lines = append(lines, sSub.Render(l))
	}
	no, yes := sSub.Render("[ cancelar ]"), sSub.Render("[ borrar ]")
	if c.yes {
		yes = pill("borrar", cDanger)
	} else {
		no = pill("cancelar", cBrand)
	}
	return "borrar", append(lines, "", no+"  "+yes)
}

// adminSavedMsg es el resultado de guardar un servidor o una identidad.
type adminSavedMsg struct {
	seq    uint64
	kind   adminKind
	id     string
	create bool
	filter string
	ssh    string
	// changed dice que cambió el alias, la raíz o si es esta máquina: la
	// prueba anterior ya no vale.
	changed bool
	notices []string
	// project es el resultado de guardar un proyecto: sus avisos se arman al
	// mostrarlos, con el filtro de ese momento.
	project commands.ProjectEditResult
	err     error
}

// savedNotices son los avisos de lo guardado, con el filtro de ahora.
func (m *model) savedNotices(msg adminSavedMsg) []string {
	if msg.kind == kindProjects {
		return m.projectNotices(msg.project)
	}
	return msg.notices
}

// adminSaved cierra el formulario si se guardó, o deja el error en su
// campo.
func (m *model) adminSaved(msg adminSavedMsg) tea.Cmd {
	m.admOps--
	f := m.form
	mine := f != nil && f.seq == msg.seq
	if msg.err != nil {
		if mine {
			f.busy = false
			m.adminFormError(f, msg.err)
		}
		return nil
	}
	if mine {
		m.form = nil
		if m.mode != modeQuit {
			m.mode = m.home()
		}
	}
	if msg.changed {
		m.dropCheck(msg.id)
	}
	what := msg.kind.singular()
	cmds := []tea.Cmd{m.loadAdmin()}
	if m.savedShown(msg) || msg.create && len(m.filter) == 0 {
		// Una búsqueda que lo dejaría fuera se quita, para que quede elegido.
		if q := strings.ToLower(strings.TrimSpace(m.adm.query)); q != "" && msg.kind == m.adm.kind && !strings.Contains(strings.ToLower(msg.id), q) {
			m.adm.query = ""
		}
		m.adm.sel[msg.kind] = msg.id
		m.adm.pick = &adminPick{kind: msg.kind, id: msg.id}
		m.notice = what + " " + msg.id + " " + savedVerb(msg)
		if len(m.savedNotices(msg)) > 0 {
			m.showInfo(what+" "+savedVerb(msg), false, func(m *model) []string { return m.savedLines(msg) })
		}
		// No se prueba si se está saliendo: la salida no espera una
		// conexión nueva. Si se está preguntando, se prueba al desistir.
		if msg.create && msg.kind == kindTargets && msg.ssh != "" && !m.quitting {
			if m.mode == modeQuit {
				m.checkLater = msg.id
			} else {
				cmds = append(cmds, m.startCheck(msg.id, false))
			}
		}
	} else {
		m.showInfo(what+" "+savedVerb(msg), false, func(m *model) []string { return m.savedLines(msg) })
	}
	// El día a día muestra su ícono y sus labels.
	if msg.kind == kindProjects {
		cmds = append(cmds, m.reloadProjects())
	}
	return tea.Batch(cmds...)
}

// savedShown dice si lo guardado queda a la vista con el filtro de ahora. Un
// proyecto se juzga con las labels que guardó: los datos de administrar
// todavía tienen las de antes.
func (m *model) savedShown(msg adminSavedMsg) bool {
	if msg.kind == kindProjects && msg.project.ID != "" {
		return inFilter(&project{id: msg.project.ID, labels: msg.project.Labels}, m.filter)
	}
	return m.adminShown(msg.kind, msg.id)
}

// savedVerb es «creado», «guardado» o su femenino, para una identidad.
func savedVerb(msg adminSavedMsg) string {
	verb := "guardado"
	if msg.create {
		verb = "creado"
	}
	if msg.kind == kindIdentities {
		verb = strings.TrimSuffix(verb, "o") + "a"
	}
	return verb
}

// adminShown dice si la fila id de la entidad k está a la vista con el
// filtro.
func (m *model) adminShown(k adminKind, id string) bool {
	switch k {
	case kindWorkspaces:
		return m.admWsShown(id)
	case kindProjects:
		return m.admProjectShown(id)
	case kindTargets:
		return m.admTargetShown(id)
	case kindAgents, kindProfile:
		// Son definiciones, o uno solo sin labels: el filtro no los oculta.
		return true
	}
	return m.admIdentityShown(id)
}

// savedLines es lo que dice la ventana de lo guardado, con el filtro de
// ahora: nombra lo guardado solo si está a la vista o si el filtro es el
// mismo con que se guardó.
func (m *model) savedLines(msg adminSavedMsg) []string {
	what, verb := msg.kind.singular(), savedVerb(msg)
	switch {
	case m.savedShown(msg) || len(m.filter) == 0:
		return append([]string{strings.ToUpper(what[:1]) + what[1:] + " " + msg.id + " " + verb + "."}, m.savedNotices(msg)...)
	case msg.filter == m.filterKey():
		return []string{fmt.Sprintf("%s %s %s; queda fuera del filtro, así que la lista no lo muestra.", strings.ToUpper(what[:1])+what[1:], msg.id, verb)}
	}
	article := map[adminKind]string{kindTargets: "un servidor", kindIdentities: "una identidad", kindProjects: "un proyecto"}[msg.kind]
	return []string{"Se guardó " + article + " que queda fuera del filtro."}
}

// dropCheck olvida la prueba de id, que ya no vale: si está en curso, la
// corta, y sigue contando como en curso hasta que termina, así que no se
// lanza otra a la vez.
func (m *model) dropCheck(id string) {
	c := m.checks[id]
	if c == nil {
		return
	}
	if !c.running {
		delete(m.checks, id)
		return
	}
	c.cancel()
	c.stale, c.res, c.fail = true, nil, nil
}
