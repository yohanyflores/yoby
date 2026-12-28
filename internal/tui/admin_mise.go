package tui

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Herramientas de mise en administrar (design.md, decisiones 2, 4 y 5): la
// pestaña `herramientas` de un proyecto sale de project list; fijar,
// importar y retirar llaman a la capa de comandos, de a una operación por
// proyecto y una para el perfil.

// Los pasos de una operación de mise.
const (
	miseLock        = "lock"
	miseReview      = "review"
	miseSecond      = "second"
	miseApply       = "apply"
	miseClearReview = "clear-review"
	miseClear       = "clear"
)

// miseOp es la operación de mise de un proyecto o del perfil: en curso, o
// el resultado de la última vez que se fijó.
type miseOp struct {
	kind    string
	running bool
	cancel  context.CancelFunc
	seq     uint64
	lock    *commands.LockResult
	fail    *failure
}

// miseKey es la clave de la operación de un proyecto, o del perfil si
// project está vacío.
func miseKey(project string) string {
	if project == "" {
		return "profile"
	}
	return "project:" + project
}

// miseRunning dice si hay una operación de mise en curso sobre key.
func (m *model) miseRunning(key string) bool {
	op := m.miseOps[key]
	return op != nil && op.running
}

// miseBusy cuenta las operaciones de mise en curso.
func (m *model) miseBusy() int {
	n := 0
	for _, op := range m.miseOps {
		if op.running {
			n++
		}
	}
	return n
}

// cancelMise corta las operaciones de mise en curso.
func (m *model) cancelMise() {
	for _, op := range m.miseOps {
		if op.running {
			op.cancel()
		}
	}
}

// lockDoneMsg es el resultado de fijar las herramientas de un proyecto, o
// del perfil si project está vacío.
type lockDoneMsg struct {
	project string
	seq     uint64
	res     commands.LockResult
	err     error
}

// canLock dice si se ofrece fijar las herramientas de project: declara
// alguna o tiene lockfile, y no hay otra operación en curso.
func (m *model) canLock(project string) bool {
	if m.miseRunning(miseKey(project)) {
		return false
	}
	if project == "" {
		return m.profile != nil && m.profile.res != nil && m.profile.res.ConfigExists
	}
	p := m.admProjectItem(project)
	return p != nil && (len(p.Tools) > 0 || p.Lock.Exists)
}

// startLock fija las herramientas en segundo plano. Fijar no se conecta a
// ningún servidor: no hay nada que repetir con la terminal.
func (m *model) startLock(project string) tea.Cmd {
	key := miseKey(project)
	if m.miseRunning(key) {
		return nil
	}
	m.seq++
	ctx, cancel := context.WithCancel(m.ctx)
	m.miseOps[key] = &miseOp{kind: miseLock, running: true, cancel: cancel, seq: m.seq}
	seq, cmds := m.seq, m.cmds
	return m.background(func() tea.Msg {
		defer cancel()
		msg := lockDoneMsg{project: project, seq: seq}
		if project == "" {
			msg.res, msg.err = cmds.ProfileLock(ctx, commands.ProfileLockOptions{})
		} else {
			msg.res, msg.err = cmds.ProjectLock(ctx, commands.ProjectLockOptions{Project: project})
		}
		return msg
	})
}

func (m *model) lockDone(msg lockDoneMsg) tea.Cmd {
	key := miseKey(msg.project)
	op := m.miseOps[key]
	if op == nil || op.seq != msg.seq {
		return nil
	}
	// Con el filtro de ahora: un proyecto oculto no se nombra.
	if msg.project != "" && !m.admProjectShown(msg.project) {
		delete(m.miseOps, key)
		m.notice = "se fijaron las herramientas de un proyecto fuera del filtro"
		if msg.err != nil {
			m.notice = "no se pudieron fijar las herramientas de un proyecto fuera del filtro"
		}
		return m.reloadAdmin()
	}
	op.running = false
	what := "del perfil"
	if msg.project != "" {
		what = "de " + msg.project
	}
	if msg.err != nil {
		op.fail = newFailure("", msg.err, false, nil)
		m.notice = "no se pudieron fijar las herramientas " + what
	} else {
		res := msg.res
		op.lock = &res
		m.notice = "lockfile " + what + ": " + lockVerb(res)
	}
	if msg.project == "" {
		return m.loadProfile()
	}
	return m.reloadAdmin()
}

// lockVerb es lo que pasó con el lockfile.
func lockVerb(r commands.LockResult) string {
	switch string(r.Status) {
	case "created":
		return "creado"
	case "updated":
		return "actualizado"
	case "removed":
		return "borrado: no hay herramientas"
	}
	return "sin cambios"
}

// lockLine es el estado del lockfile de una capa.
func lockLine(l commands.ProjectLockState) (string, lipgloss.Style) {
	switch {
	case l.Complete && l.Exists:
		return "lockfile completo", sOK
	case l.Complete:
		return "sin lockfile: no hace falta, no hay herramientas", sMuted
	case l.Exists:
		return "hay herramientas sin fijar", sWarn
	}
	return "sin lockfile: hay herramientas sin fijar", sWarn
}

// pairLines es un nombre con su detalle en una fila, o, si no entran, el
// nombre partido y el detalle debajo: nada se corta.
func pairLines(lead, name, info string, leadSt, nameSt, infoSt lipgloss.Style, w int) []string {
	if lipgloss.Width(lead+name+"  "+info) <= w {
		return []string{leadSt.Render(lead) + nameSt.Render(name) + infoSt.Render("  "+info)}
	}
	var out []string
	pad := strings.Repeat(" ", lipgloss.Width(lead))
	for i, l := range wrap(name, max(1, w-len(pad))) {
		if i == 0 {
			out = append(out, leadSt.Render(lead)+nameSt.Render(l))
		} else {
			out = append(out, pad+nameSt.Render(l))
		}
	}
	for _, l := range wrap(info, max(1, w-len(pad)-2)) {
		out = append(out, pad+"  "+infoSt.Render(l))
	}
	return out
}

// toolLines son las filas de las herramientas de una capa: su origen, las
// versiones de las importadas y si están fijadas.
func toolLines(tools []commands.ProjectTool, w int) []string {
	var out []string
	for _, t := range tools {
		mark, st, state := "✓ ", sOK, "fijada"
		if !t.InLock {
			mark, st, state = "! ", sWarn, "sin fijar"
		}
		var info []string
		if len(t.Versions) > 0 {
			info = append(info, commands.DisplayText(strings.Join(t.Versions, ", ")))
		}
		switch t.Origin {
		case "imported":
			info = append(info, "importada")
		case "manual":
			info = append(info, "manual")
		}
		info = append(info, state)
		out = append(out, pairLines(mark, commands.DisplayText(t.Name), strings.Join(info, " · "), st, sText, sMuted, w)...)
	}
	return out
}

// opLines son las filas de la operación de mise de key: en curso, su
// resultado o su error.
func (m *model) opLines(key, cli string, w int) []string {
	op := m.miseOps[key]
	if op == nil {
		return nil
	}
	var out []string
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	switch {
	case op.running && op.kind == miseLock:
		add(sInfo, "◐ fijando las herramientas…")
	case op.running:
		add(sInfo, "◐ hay una importación de mise en curso…")
	case op.fail != nil:
		add(sDanger, "No se pudieron fijar las herramientas: "+m.adminPrivate(op.fail.message, op.fail.code, op.fail.catalog, cli))
	case op.lock != nil:
		add(sOK, "Lockfile "+lockVerb(*op.lock)+".")
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	return out
}

// projectToolsBody es la pestaña `herramientas` de un proyecto, sin
// conectarse: lo que dio project list.
func (m *model) projectToolsBody(p *commands.ProjectListItem, w int) []string {
	out := m.opLines(miseKey(p.ID), "yoby project lock "+p.ID, w)
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	imp := p.Import
	if len(p.Tools) == 0 && (imp == nil || len(imp.Tasks) == 0 && len(imp.Tools) == 0) {
		add(sSub, "No declara herramientas ni tareas importadas.")
		if p.Lock.Exists {
			add(sWarn, "Tiene un lockfile que ya no hace falta: fijar lo borra.")
		}
	} else {
		text, st := lockLine(p.Lock)
		add(st, text)
		out = append(out, "")
		out = append(out, toolLines(p.Tools, w)...)
		if imp != nil {
			if len(imp.Tasks) > 0 {
				out = append(out, "")
				add(sMuted, "tareas importadas de "+commands.DisplayText(imp.Repository))
				for _, t := range imp.Tasks {
					if t.Description == "" {
						add(sText, commands.DisplayText(t.Name))
						continue
					}
					out = append(out, pairLines("", commands.DisplayText(t.Name), commands.DisplayText(t.Description), sText, sText, sMuted, w)...)
				}
			}
			for _, d := range imp.Displaced {
				add(sWarn, fmt.Sprintf("desplazada: %s %s, la declara mise.toml (%s)", kindName(d.Kind), commands.DisplayText(d.Name), commands.DisplayText(d.By)))
			}
			for _, x := range imp.Excluded {
				add(sWarn, fmt.Sprintf("fuera: la tarea %s necesita %s, que no está", commands.DisplayText(x.Task), commands.DisplayText(x.Dependency)))
			}
		}
		out = append(out, "")
		add(sMuted, "«Fijada» es que figura en el lockfile, como lo comprueba open, sin mirar la versión.")
	}
	add(sMuted, "Las tareas escritas a mano en mise.toml no se listan.")
	out = append(out, "")
	add(sMuted, "espacio edita mise.toml con tu editor, fija, importa de un workspace o retira la importación.")
	return out
}

// short es el comienzo de una huella, como la muestra el CLI.
func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// kindName es «herramienta» o «tarea».
func kindName(kind string) string {
	if kind == "tool" {
		return "herramienta"
	}
	return "tarea"
}

// Importar y retirar (decisión 4): una ventana con los pasos de
// import-mise. La revisión y la aplicación corren en segundo plano; la
// ventana dice qué corre.

type importStep int

const (
	impPick importStep = iota
	impBoxes
	impSecond
	impClear
)

// importBox es una entrada compatible de la revisión, con su casilla.
type importBox struct {
	kind, name, label string
	on                bool
}

// importState es la ventana de importar o retirar la importación de un
// proyecto.
type importState struct {
	project string
	clear   bool
	step    importStep
	wss     []string
	at      int
	ws      string
	first   *commands.MiseImportResult
	second  *commands.MiseImportResult
	boxes   []importBox
	// running es el paso que corre; vacío si ninguno.
	running string
	seq     uint64
	// fail es el error del paso failed: t lo repite con la terminal si fue la
	// conexión.
	fail   *failure
	failed string
	note   string
	yes    bool
	top    int
	// shownAt es la casilla que se llevó a la vista la última vez: solo
	// cuando el cursor se mueve se vuelve a llevar; avpág y repág recorren
	// libres.
	shownAt int
}

// importDoneMsg es el resultado de un paso de import-mise.
type importDoneMsg struct {
	project, step string
	seq           uint64
	res           commands.MiseImportResult
	err           error
}

// openImport abre la ventana de importar: primero el workspace, entre los
// del proyecto a la vista.
func (m *model) openImport(project string) tea.Cmd {
	p := m.admProjectItem(project)
	if p == nil || m.miseRunning(miseKey(project)) {
		return nil
	}
	wss, _ := split(p.Workspaces, m.admWsShown)
	m.imp = &importState{project: project, wss: wss}
	m.mode = modeImport
	return nil
}

// openClear abre la ventana de retirar la importación, que empieza por
// revisar lo que sale.
func (m *model) openClear(project string) tea.Cmd {
	p := m.admProjectItem(project)
	if p == nil || p.Import == nil || m.miseRunning(miseKey(project)) {
		return nil
	}
	m.imp = &importState{project: project, clear: true, step: impClear}
	m.mode = modeImport
	return m.runImport(miseClearReview, false)
}

// marked son las herramientas y las tareas marcadas.
func (im *importState) marked() (tools, tasks []string) {
	for _, b := range im.boxes {
		if !b.on {
			continue
		}
		if b.kind == "tool" {
			tools = append(tools, b.name)
		} else {
			tasks = append(tasks, b.name)
		}
	}
	return tools, tasks
}

// runImport corre un paso de import-mise en segundo plano, sin preguntas, o
// con la terminal cedida.
func (m *model) runImport(step string, ceded bool) tea.Cmd {
	im := m.imp
	key := miseKey(im.project)
	if m.miseRunning(key) {
		return nil
	}
	m.seq++
	ctx, cancel := context.WithCancel(m.ctx)
	m.miseOps[key] = &miseOp{kind: step, running: true, cancel: cancel, seq: m.seq}
	im.running, im.seq, im.fail, im.failed, im.note, im.top = step, m.seq, nil, "", "", 0
	opts := commands.ProjectImportMiseOptions{Project: im.project}
	switch step {
	case miseReview:
		opts.From, opts.FromSet = im.ws, true
	case miseSecond, miseApply:
		// La selección explícita, también si están todas: una entrada nueva
		// en el origen no se importa sin haberla visto.
		opts.From, opts.FromSet = im.ws, true
		opts.Tools, opts.Tasks = im.marked()
		opts.Yes = step == miseApply
	case miseClearReview, miseClear:
		opts.Clear, opts.Yes = true, step == miseClear
	}
	seq, cmds, project := m.seq, m.cmds, im.project
	done := func(res commands.MiseImportResult, err error) importDoneMsg {
		return importDoneMsg{project: project, step: step, seq: seq, res: res, err: err}
	}
	if !ceded {
		ctx = commands.WithoutPrompts(ctx)
		return m.background(func() tea.Msg {
			defer cancel()
			return done(cmds.ProjectImportMise(ctx, opts))
		})
	}
	cr := &cededRun{intro: fmt.Sprintf("yoby: leyendo el mise.toml de %s en esta terminal; Ctrl+C lo cancela.\n", im.ws), ceding: m.ceding, cancel: cancel}
	var res commands.MiseImportResult
	var err error
	cr.run = func(io.Writer) { res, err = cmds.ProjectImportMise(ctx, opts) }
	exec := m.execRun
	if exec == nil {
		exec = tea.Exec
	}
	return exec(cr, func(error) tea.Msg {
		cancel()
		return done(res, err)
	})
}

func (m *model) importDone(msg importDoneMsg) tea.Cmd {
	key := miseKey(msg.project)
	op := m.miseOps[key]
	if op == nil || op.seq != msg.seq {
		return nil
	}
	delete(m.miseOps, key)
	im := m.imp
	mine := im != nil && im.seq == msg.seq && im.running == msg.step
	if mine {
		im.running = ""
	}
	final := msg.step == miseApply || msg.step == miseClear
	if msg.err != nil {
		f := newFailure("", msg.err, false, nil)
		if mine && !f.cancelled {
			im.fail, im.failed = f, msg.step
		}
		if !mine && final && !f.cancelled {
			// La ventana se cerró mientras aplicaba: el error va aparte, con
			// el filtro de ahora.
			m.showInfo("importar de mise", true, func(m *model) []string { return m.importFailLines(msg, f) })
		}
		if final {
			return m.reloadAdmin()
		}
		return nil
	}
	res := msg.res
	if final {
		if mine {
			m.imp = nil
			if m.mode == modeImport {
				m.mode = m.home()
			}
		}
		changed := res.ToolsChanged()
		if !changed && mine && im.second != nil && msg.step == miseApply {
			changed = im.second.ToolsChanged()
		}
		if !m.admProjectShown(msg.project) {
			m.notice = "terminó una importación de mise en un proyecto fuera del filtro"
		} else {
			m.notice = importNotice(msg.project, res)
		}
		m.showInfo("importar de mise", false, func(m *model) []string { return m.importDoneLines(msg, changed) })
		return m.reloadAdmin()
	}
	if !mine {
		return nil
	}
	switch msg.step {
	case miseReview:
		im.first, im.second, im.step, im.at, im.shownAt = &res, nil, impBoxes, 0, -1
		im.boxes = importBoxes(res)
	case miseSecond:
		im.second, im.step = &res, impSecond
	case miseClearReview:
		im.first, im.yes = &res, false
	}
	return nil
}

// importNotice es el aviso corto del resultado de aplicar o retirar.
func importNotice(project string, r commands.MiseImportResult) string {
	switch r.Status {
	case commands.MiseImportRemoved:
		return "importación de mise de " + project + " retirada"
	case commands.MiseImportUnchanged:
		return "la importación de mise de " + project + " ya estaba al día"
	}
	return "importación de mise de " + project + " guardada"
}

// importDoneLines es lo que dice la ventana del resultado, con el filtro de
// ahora: un proyecto oculto no se nombra.
func (m *model) importDoneLines(msg importDoneMsg, changed bool) []string {
	if !m.admProjectShown(msg.project) {
		lines := []string{"Terminó una importación de mise en un proyecto fuera del filtro."}
		if msg.step == miseClear {
			lines = []string{"Se retiró la importación de mise de un proyecto fuera del filtro."}
		}
		if changed {
			lines = append(lines, "Cambiaron sus herramientas: falta fijarlas.")
		}
		return lines
	}
	n := importNotice(msg.project, msg.res)
	lines := []string{strings.ToUpper(n[:1]) + n[1:] + "."}
	if changed {
		lines = append(lines, "Cambiaron las herramientas: falta fijarlas, con espacio → fijar o con `yoby project lock "+msg.project+"`.")
	}
	return lines
}

// importFailLines es el error de una aplicación cuya ventana se cerró.
func (m *model) importFailLines(msg importDoneMsg, f *failure) []string {
	if !m.admProjectShown(msg.project) {
		hint := "el detalle puede nombrar algo que el filtro oculta: se ve con `yoby project import-mise` y su nombre"
		if f.code != "" {
			hint = f.code + "; " + hint
		}
		return []string{"No se pudo importar en un proyecto fuera del filtro", hint}
	}
	return []string{"No se pudo importar en " + msg.project, commands.DisplayText(m.adminPrivate(f.message, f.code, f.catalog, "yoby project import-mise "+msg.project))}
}

// importBoxes son las casillas de la primera revisión, marcadas: altas,
// cambios, las ya importadas sin cambios (omitirlas las daría de baja) y los
// conflictos.
func importBoxes(r commands.MiseImportResult) []importBox {
	var out []importBox
	label := func(kind, name string) string { return kindName(kind) + " " + commands.DisplayText(name) }
	for _, e := range r.Added {
		out = append(out, importBox{kind: e.Kind, name: e.Name, on: true, label: "+ " + label(e.Kind, e.Name) + ": " + commands.DisplayText(e.Value())})
	}
	for _, c := range r.Changed {
		out = append(out, importBox{kind: c.Kind, name: c.Name, on: true, label: "~ " + label(c.Kind, c.Name) + ": " + commands.DisplayText(c.Before.Value()) + " → " + commands.DisplayText(c.After.Value())})
	}
	for _, u := range r.UnchangedEntries {
		out = append(out, importBox{kind: u.Kind, name: u.Name, on: true, label: "= " + label(u.Kind, u.Name) + ": ya importada, sin cambios"})
	}
	// Una entrada en conflicto también figura en el diff: es la misma
	// casilla, con el conflicto dicho.
	for _, c := range r.Conflicts {
		note := "conflicto, ya la declara mise.toml (" + commands.DisplayText(c.Manual) + ")"
		i := slices.IndexFunc(out, func(b importBox) bool { return b.kind == c.Kind && b.name == c.Name })
		if i < 0 {
			out = append(out, importBox{kind: c.Kind, name: c.Name, on: true, label: "! " + label(c.Kind, c.Name) + ": " + note})
			continue
		}
		out[i].label = "!" + out[i].label[1:] + "; " + note
	}
	return out
}

// inConflict dice si la entrada kind:name está en conflicto en r.
func inConflict(r *commands.MiseImportResult, kind, name string) bool {
	for _, c := range r.Conflicts {
		if c.Kind == kind && c.Name == name {
			return true
		}
	}
	return false
}

// reviewRest son las filas de una revisión que no llevan casilla: las bajas,
// las omitidas y las secciones que no se importan; con all, también las
// altas, los cambios y los conflictos (la segunda revisión).
func reviewRest(r *commands.MiseImportResult, all bool, w int) []string {
	var out []string
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	label := func(kind, name string) string { return kindName(kind) + " " + commands.DisplayText(name) }
	if r.SourceChanged && r.Source != nil && r.PreviousSource != nil {
		add(sWarn, "~ procedencia: repositorio "+commands.DisplayText(r.PreviousSource.Repository)+" (URL "+short(r.PreviousSource.URLSHA256)+") → repositorio "+
			commands.DisplayText(r.Source.Repository)+" (URL "+short(r.Source.URLSHA256)+")")
	}
	if all {
		// Lo que está en conflicto se dice una vez, como conflicto.
		for _, e := range r.Added {
			if !inConflict(r, e.Kind, e.Name) {
				add(sOK, "+ "+label(e.Kind, e.Name)+": "+commands.DisplayText(e.Value()))
			}
		}
		for _, c := range r.Changed {
			if !inConflict(r, c.Kind, c.Name) {
				add(sInfo, "~ "+label(c.Kind, c.Name)+": "+commands.DisplayText(c.Before.Value())+" → "+commands.DisplayText(c.After.Value()))
			}
		}
	}
	for _, e := range r.Removed {
		add(sDanger, "- "+label(e.Kind, e.Name)+": "+commands.DisplayText(e.Value())+" (sale)")
	}
	if all {
		for _, c := range r.Conflicts {
			add(sDanger, "! "+label(c.Kind, c.Name)+": conflicto, ya la declara mise.toml ("+commands.DisplayText(c.Manual)+")")
		}
	}
	for _, s := range r.Skipped {
		mark, st := "· omitida ", sMuted
		if s.Selected {
			mark, st = "! incompatible ", sDanger
		}
		add(st, mark+label(s.Kind, s.Name)+": "+commands.DisplayText(s.Reason))
	}
	if len(r.Ignored) > 0 {
		add(sMuted, "· secciones que no se importan: "+commands.DisplayText(strings.Join(r.Ignored, ", ")))
	}
	return out
}

func (m *model) keyImport(k tea.KeyPressMsg) tea.Cmd {
	im := m.imp
	s := k.String()
	if s == "ctrl+c" || s == "q" && im.running != "" {
		return m.askQuit()
	}
	if im.running != "" {
		if s != "esc" {
			return nil
		}
		switch im.running {
		case miseApply, miseClear:
			// Aplicar no se corta a medias desde aquí: sigue en segundo plano
			// y su resultado se muestra al llegar.
			m.imp = nil
			m.mode = m.home()
		default:
			if op := m.miseOps[miseKey(im.project)]; op != nil && op.running {
				op.cancel()
			}
			// Cancelar la revisión vuelve a elegir el workspace, la de la
			// selección a las casillas, y la de retirar cierra.
			running := im.running
			im.running, im.seq = "", 0
			if running == miseClearReview {
				m.imp = nil
				m.mode = m.home()
			}
		}
		return nil
	}
	if im.fail != nil {
		switch s {
		case "t":
			if im.fail.code == "target.ssh_failed" {
				return m.runImport(im.failed, true)
			}
		case "esc", "enter":
			// Vuelve al paso desde el que se pidió: elegir el workspace, las
			// casillas, la segunda revisión o la confirmación de retirar.
			im.fail = nil
			if im.failed == miseClearReview {
				m.imp = nil
				m.mode = m.home()
			}
		}
		return nil
	}
	switch s {
	case "pgdown":
		im.top += max(1, m.height/2)
		return nil
	case "pgup":
		im.top = max(0, im.top-max(1, m.height/2))
		return nil
	}
	switch im.step {
	case impPick:
		switch s {
		case "up", "k", "ctrl+p":
			im.at = max(0, im.at-1)
		case "down", "j", "ctrl+n":
			im.at = min(max(0, len(im.wss)-1), im.at+1)
		case "enter":
			if len(im.wss) == 0 {
				m.imp = nil
				m.mode = m.home()
				return nil
			}
			im.ws = im.wss[im.at]
			return m.runImport(miseReview, false)
		case "esc", "q":
			m.imp = nil
			m.mode = m.home()
		}
	case impBoxes:
		// Moverse trae la casilla elegida a la vista otra vez.
		im.shownAt = -1
		switch s {
		case "up", "k", "ctrl+p":
			im.at = max(0, im.at-1)
		case "down", "j", "ctrl+n":
			im.at = min(max(0, len(im.boxes)-1), im.at+1)
		case "space", "x":
			if im.at < len(im.boxes) {
				im.boxes[im.at].on = !im.boxes[im.at].on
				im.note = ""
			}
		case "enter":
			if len(im.boxes) == 0 {
				m.imp = nil
				m.mode = m.home()
				return nil
			}
			if tools, tasks := im.marked(); len(tools)+len(tasks) == 0 {
				// Una selección vacía es la implícita, que lo importa todo: no
				// se llama al comando.
				im.note = "No hay nada marcado: no se importa nada. Para quitar todo, retira la importación."
				return nil
			}
			return m.runImport(miseSecond, false)
		case "esc", "q":
			m.imp = nil
			m.mode = m.home()
		}
	case impSecond:
		switch s {
		case "enter":
			if im.second != nil && !im.second.Blocked() {
				return m.runImport(miseApply, false)
			}
		case "esc", "q":
			im.step, im.second, im.top, im.shownAt = impBoxes, nil, 0, -1
		}
	case impClear:
		switch s {
		case "left", "right", "h", "l", "tab":
			im.yes = !im.yes
		case "enter":
			if im.yes && im.first != nil && len(im.first.Removed) > 0 {
				return m.runImport(miseClear, false)
			}
			m.imp = nil
			m.mode = m.home()
		case "esc", "q":
			m.imp = nil
			m.mode = m.home()
		}
	}
	return nil
}

// importKeys son las teclas de la barra con la ventana de importar.
func (m *model) importKeys() [][2]string {
	im := m.imp
	switch {
	case im.running == miseApply || im.running == miseClear:
		return [][2]string{{"esc", "cerrar"}}
	case im.running != "":
		return [][2]string{{"esc", "cancelar"}}
	case im.fail != nil:
		keys := [][2]string{{"esc", "volver"}}
		if im.fail.code == "target.ssh_failed" {
			keys = append(keys, [2]string{"t", "terminal"})
		}
		return keys
	}
	switch im.step {
	case impPick:
		if len(im.wss) == 0 {
			return [][2]string{{"enter", "cerrar"}}
		}
		return [][2]string{{"↑↓", "elegir"}, {"enter", "revisar"}, {"esc", "cancelar"}}
	case impBoxes:
		return [][2]string{{"↑↓", "elegir"}, {"espacio", "marcar"}, {"enter", "revisar la selección"}, {"esc", "cancelar"}}
	case impSecond:
		if im.second != nil && !im.second.Blocked() {
			return [][2]string{{"enter", "aplicar"}, {"esc", "casillas"}}
		}
		return [][2]string{{"esc", "casillas"}}
	}
	what := "cancelar"
	if im.yes {
		what = "retirar"
	}
	return [][2]string{{"←→", "elegir"}, {"enter", what}, {"esc", "cancelar"}}
}

// importWindow es la ventana de importar o retirar: lo que la revisión
// dice se recorre; lo de decidir queda a la vista.
func (m *model) importWindow(w, h int) (top string, x, y int) {
	im := m.imp
	bw := min(72, w-8)
	iw := bw - 4
	title := "importar de mise · " + im.project
	if im.clear {
		title = "retirar la importación · " + im.project
	}
	var body, tail []string
	cursor := -1
	text := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, iw) {
			body = append(body, st.Render(l))
		}
	}
	foot := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, iw) {
			tail = append(tail, st.Render(l))
		}
	}
	switch {
	case im.running != "":
		what := map[string]string{
			miseReview:      "Leyendo el mise.toml de " + im.ws + "…",
			miseSecond:      "Revisando la selección…",
			miseApply:       "Aplicando la selección: se vuelve a leer el origen…",
			miseClearReview: "Revisando qué sale…",
			miseClear:       "Retirando la importación…",
		}[im.running]
		text(sInfo, what)
		if im.running == miseApply || im.running == miseClear {
			foot(sMuted, "esc cierra esta ventana; sigue en segundo plano.")
		} else {
			foot(sMuted, "esc cancela.")
		}
	case im.fail != nil:
		// El detalle puede traer texto del repositorio: escapado.
		text(sDanger, "No se pudo: "+commands.DisplayText(m.adminPrivate(im.fail.message, im.fail.code, im.fail.catalog, "yoby project import-mise "+im.project)))
		body = append(body, "")
		text(sSub, "No se aplicó nada.")
		if im.fail.code == "target.ssh_failed" {
			foot(sSub, "t lo repite con la terminal, por si la conexión pide algo.")
		}
		foot(sMuted, "esc vuelve.")
	case im.step == impPick:
		if len(im.wss) == 0 {
			text(sSub, "Hace falta un workspace del proyecto para leer su repositorio, y no tiene ninguno a la vista.")
			foot(sMuted, "⏎ cierra.")
			break
		}
		text(sSub, "¿Desde qué workspace? Se lee el mise.toml de su repositorio principal.")
		body = append(body, "")
		for i, ws := range im.wss {
			if i == im.at {
				cursor = len(body)
				body = append(body, paint(iw, cSel, seg{"▌ ", sBrand}, seg{ws, sText}))
				continue
			}
			body = append(body, "  "+sText.Render(ws))
		}
	case im.step == impBoxes:
		if o := im.first.Origin; o != nil {
			text(sSub, "Desde "+o.Workspace+": repositorio "+commands.DisplayText(o.Repository)+", "+commands.DisplayText(o.File))
			body = append(body, "")
		}
		if len(im.boxes) == 0 {
			text(sSub, "El origen no tiene nada compatible que importar.")
		}
		for i, b := range im.boxes {
			check := seg{"[ ] ", sMuted}
			if b.on {
				check = seg{"[x] ", sBrand}
			}
			var bg = cSel
			cur := seg{"▌ ", sBrand}
			if i != im.at {
				bg, cur = nil, seg{"  ", sText}
			} else {
				cursor = len(body)
			}
			st := sText
			if strings.HasPrefix(b.label, "!") {
				st = sDanger
			}
			// Un valor largo se parte en varias filas: nada se corta.
			for j, l := range wrap(b.label, max(1, iw-6)) {
				if j == 0 {
					body = append(body, paint(iw, bg, cur, check, seg{l, st}))
				} else {
					body = append(body, paint(iw, bg, seg{"      ", sText}, seg{l, st}))
				}
			}
		}
		if rest := reviewRest(im.first, false, iw); len(rest) > 0 {
			body = append(body, "")
			body = append(body, rest...)
		}
		if im.note != "" {
			foot(sWarn, im.note)
		}
		foot(sMuted, "espacio marca o desmarca; ⏎ revisa la selección sin aplicar nada.")
	case im.step == impSecond:
		text(sSub, "Con la selección quedaría:")
		body = append(body, "")
		r := im.second
		rest := reviewRest(r, true, iw)
		body = append(body, rest...)
		if len(r.Added)+len(r.Changed)+len(r.Removed) == 0 && !r.SourceChanged && !r.Blocked() {
			text(sSub, "La importación está al día.")
		}
		if r.Blocked() {
			foot(sDanger, "No se puede aplicar: resuelve los conflictos o las entradas incompatibles, o cambia la selección.")
			foot(sMuted, "esc vuelve a las casillas.")
		} else {
			foot(sMuted, "⏎ la aplica (vuelve a leer el origen); esc vuelve a las casillas.")
		}
	default:
		r := im.first
		if r == nil {
			break
		}
		if len(r.Removed) == 0 {
			text(sSub, "El proyecto no tiene una importación aprobada.")
			foot(sMuted, "⏎ cierra.")
			break
		}
		text(sBold, "¿Retirar la importación de mise de "+im.project+"?")
		body = append(body, "")
		text(sSub, "Sale todo lo importado:")
		body = append(body, reviewRest(r, false, iw)...)
		no, yes := sSub.Render("[ cancelar ]"), sSub.Render("[ retirar ]")
		if im.yes {
			yes = pill("retirar", cDanger)
		} else {
			no = pill("cancelar", cBrand)
		}
		tail = append(tail, no+"  "+yes)
	}
	if len(tail) > 0 {
		tail = append([]string{""}, tail...)
	}
	// La revisión se recorre, con la casilla elegida siempre a la vista.
	room := max(3, h-4-len(tail))
	view := body
	if len(body) > room {
		inner := room - 1
		if cursor >= 0 && im.at != im.shownAt {
			im.shownAt = im.at
			if cursor < im.top {
				im.top = cursor
			} else if cursor >= im.top+inner {
				im.top = cursor - inner + 1
			}
		}
		im.top = min(max(im.top, 0), len(body)-inner)
		view = append([]string{}, body[im.top:im.top+inner]...)
		more := "  ↑ vuelve arriba"
		if rest := len(body) - im.top - inner; rest > 0 {
			more = fmt.Sprintf("  ↓ %d más", rest)
		}
		view = append(view, sMuted.Render(more))
	} else {
		im.top = 0
	}
	lines := append(append([]string{}, view...), tail...)
	return m.placeWindow(title, lines, nil, bw, w, h)
}
