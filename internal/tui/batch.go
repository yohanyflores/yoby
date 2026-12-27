package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Las acciones de a varios (design.md, decisiones 2 a 5): apagar todos los
// encendidos y actualizar la experiencia de todos. Una sola a la vez, en una
// ventana con la confirmación, el progreso y el balance.

type batchKind int

const (
	batchStop batchKind = iota
	batchUpgrade
)

type batchPhase int

const (
	// phaseConfirm pregunta si apagar todos.
	phaseConfirm batchPhase = iota
	// phaseReviewing revisa la experiencia, por target.
	phaseReviewing
	// phaseReviewed muestra la revisión y pregunta si aplicar.
	phaseReviewed
	phaseRunning
	phaseDone
)

type itemState int

const (
	itemWaiting itemState = iota
	itemRunning
	itemDone
	itemFailed
	// itemSkipped no se aplica: la revisión lo dio al día, o su target no
	// se puede tocar.
	itemSkipped
)

// batchItem es un workspace de la acción.
type batchItem struct {
	ws, target string
	state      itemState
	fail       *failure
	// review es lo último que se sabe de su experiencia: la revisión y,
	// después de aplicar, el resultado.
	review   commands.ExperienceWorkspaceResult
	reviewed bool
}

// batchTarget es lo que se sabe de un target en la experiencia de todos.
type batchTarget struct {
	id        string
	reviewing bool
	reviewErr *failure
	applying  bool
	// applyErr es el error del target al aplicar, que se muestra aunque
	// todos hayan quedado hechos (design.md, decisión 3).
	applyErr *failure
	warnings []string
	act      *action
}

// batch es la acción de a varios en curso o con un resultado para ver.
type batch struct {
	kind  batchKind
	phase batchPhase
	seq   uint64
	items []*batchItem
	// targets son los de la experiencia, por identificador.
	targets []*batchTarget
	// down son los targets a la vista que no se pueden tocar: su última
	// consulta falló.
	down []string
	// cancel corta la revisión en curso.
	cancel context.CancelFunc
	// act es el apagado en curso.
	act *action
	// halted dice que se canceló: no empieza ningún apagado más.
	halted bool
	// top es la primera fila a la vista; more, que no entra todo.
	top  int
	more bool
}

type (
	batchReviewedMsg struct {
		seq    uint64
		target string
		res    commands.ExperienceResult
		err    error
	}
	batchAppliedMsg struct {
		seq      uint64
		target   string
		act      *action
		res      commands.ExperienceResult
		err      error
		canceled bool
	}
)

func (b *batch) title() string {
	if b.kind == batchStop {
		return "apagar todos"
	}
	return "actualizar la experiencia de todos"
}

func (b *batch) target(id string) *batchTarget {
	for _, t := range b.targets {
		if t.id == id {
			return t
		}
	}
	return nil
}

// blocked dice si la experiencia del target t no se aplica: su revisión
// falló o choca con el perfil.
func (b *batch) blocked(t *batchTarget) bool {
	if t.reviewErr != nil {
		return true
	}
	return slices.ContainsFunc(b.items, func(it *batchItem) bool {
		return it.target == t.id && it.reviewed && it.review.HasConflicts()
	})
}

// toApply son los que la revisión dio para actualizar, en targets que se
// pueden tocar.
func (b *batch) toApply() []*batchItem {
	var out []*batchItem
	for _, it := range b.items {
		if it.reviewed && it.review.Status == commands.ExperiencePending && it.review.Error == nil {
			if t := b.target(it.target); t != nil && !b.blocked(t) {
				out = append(out, it)
			}
		}
	}
	return out
}

// running dice si hay una acción de a varios en curso.
func (m *model) batchRunning() bool { return m.batch != nil && m.batch.phase == phaseRunning }

// batchScope son los workspaces que toca una acción de a varios: las filas
// registradas a la vista, con el filtro y la búsqueda, sin nada en curso, y
// los targets a la vista cuya última consulta falló, que no se tocan
// (design.md, decisión 2).
func (m *model) batchScope(kind batchKind) (items []*batchItem, down []string) {
	for _, t := range m.visibleTargets() {
		if st := m.targets[t]; st != nil && st.err != nil && !st.querying {
			down = append(down, t)
		}
	}
	for _, e := range m.rows() {
		if e.pending != nil || e.action != nil || slices.Contains(down, e.target) {
			continue
		}
		if kind == batchStop && e.state != commands.WorkspaceRunning {
			continue
		}
		items = append(items, &batchItem{ws: e.id, target: e.target})
	}
	slices.SortStableFunc(items, func(a, b *batchItem) int { return cmp.Compare(a.target, b.target) })
	return items, down
}

func (m *model) canStopAll() bool {
	items, _ := m.batchScope(batchStop)
	return !m.batchRunning() && len(items) > 0
}

func (m *model) canUpgradeAll() bool {
	items, _ := m.batchScope(batchUpgrade)
	return !m.batchRunning() && len(items) > 0
}

// startStopAll pregunta si apagar todos los encendidos.
func (m *model) startStopAll() {
	items, down := m.batchScope(batchStop)
	m.dropBatch()
	m.batch = &batch{kind: batchStop, phase: phaseConfirm, items: items, down: down}
	m.mode = modeBatch
}

// startUpgradeAll revisa la experiencia de los workspaces a la vista, por
// target y sin Yes.
func (m *model) startUpgradeAll() tea.Cmd {
	items, down := m.batchScope(batchUpgrade)
	m.dropBatch()
	m.batch = &batch{kind: batchUpgrade, items: items, down: down}
	m.mode = modeBatch
	return m.reviewBatch()
}

// dropBatch descarta la acción de a varios que no corre: su revisión se
// corta.
func (m *model) dropBatch() {
	if b := m.batch; b != nil && b.phase != phaseRunning {
		if b.cancel != nil {
			b.cancel()
		}
		m.batch = nil
	}
}

// reviewBatch revisa, por target, los workspaces de la experiencia de todos.
func (m *model) reviewBatch() tea.Cmd {
	b := m.batch
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	m.seq++
	b.seq, b.cancel, b.phase, b.targets = m.seq, cancel, phaseReviewing, nil
	var cmds []tea.Cmd
	for _, it := range b.items {
		if b.target(it.target) != nil {
			continue
		}
		t := &batchTarget{id: it.target, reviewing: true}
		b.targets = append(b.targets, t)
		var names []string
		for _, other := range b.items {
			if other.target == t.id {
				names = append(names, other.ws)
			}
		}
		seq, id, run := b.seq, t.id, m.cmds.ExperienceUpgrade
		cmds = append(cmds, m.background(func() tea.Msg {
			res, err := run(ctx, commands.ExperienceOptions{Workspaces: names, Target: id})
			return batchReviewedMsg{seq: seq, target: id, res: res, err: err}
		}))
	}
	return tea.Batch(cmds...)
}

// batchReviewed guarda la revisión de un target. Con error, el target no se
// aplica aunque traiga filas (design.md, decisión 3).
func (m *model) batchReviewed(msg batchReviewedMsg) {
	b := m.batch
	if b == nil || b.seq != msg.seq || b.phase != phaseReviewing {
		return
	}
	t := b.target(msg.target)
	if t == nil {
		return
	}
	t.reviewing = false
	if msg.err != nil {
		t.reviewErr = newFailure("", msg.err, false, nil)
	}
	for _, r := range msg.res.Workspaces {
		for _, it := range b.items {
			if it.ws == r.Workspace && it.target == msg.target {
				it.review, it.reviewed = r, true
			}
		}
	}
	if !slices.ContainsFunc(b.targets, func(t *batchTarget) bool { return t.reviewing }) {
		b.phase = phaseReviewed
		b.cancel()
	}
}

// confirmBatch sigue con lo confirmado: apagar, o aplicar lo revisado.
func (m *model) confirmBatch() tea.Cmd {
	b := m.batch
	switch {
	case b.phase == phaseConfirm:
		b.phase = phaseRunning
		return m.nextStop()
	case b.phase == phaseReviewed && len(b.toApply()) > 0:
		return m.applyBatch()
	}
	return nil
}

// nextStop apaga el siguiente que falta, de a uno; cancelado, no empieza
// ninguno más (design.md, decisión 4).
func (m *model) nextStop() tea.Cmd {
	b := m.batch
	for _, it := range b.items {
		if it.state != itemWaiting || b.halted {
			continue
		}
		e := m.entries[it.ws]
		switch {
		case e == nil:
			it.state, it.fail = itemFailed, &failure{message: "ya no está en el catálogo"}
			continue
		case e.action != nil || e.pending != nil:
			it.state, it.fail = itemFailed, &failure{message: "tiene otra acción en curso"}
			continue
		}
		it.state = itemRunning
		cmd := m.startStop(e)
		b.act = e.action
		return cmd
	}
	return m.finishBatch()
}

// batchStopped anota cómo terminó el apagado en curso y sigue.
func (m *model) batchStopped(msg stoppedMsg) tea.Cmd {
	b := m.batch
	if b == nil || b.kind != batchStop || b.phase != phaseRunning || b.act != msg.act {
		return nil
	}
	b.act = nil
	for _, it := range b.items {
		if it.ws != msg.ws || it.state != itemRunning {
			continue
		}
		if msg.err != nil {
			it.state, it.fail = itemFailed, newFailure(actionStop, msg.err, msg.canceled, msg.act)
		} else {
			it.state = itemDone
		}
	}
	return m.nextStop()
}

// applyBatch aplica, por target y con Yes, solo lo que la revisión dio para
// actualizar. Cada workspace queda en curso en su fila.
func (m *model) applyBatch() tea.Cmd {
	b := m.batch
	apply := b.toApply()
	b.phase = phaseRunning
	for _, it := range b.items {
		if !slices.Contains(apply, it) {
			it.state = itemSkipped
		}
	}
	m.seq++
	b.seq = m.seq
	var cmds []tea.Cmd
	for _, t := range b.targets {
		var names []string
		ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
		act := &action{kind: actionUpgrade, cancel: cancel, started: m.now()}
		for _, it := range apply {
			if it.target != t.id {
				continue
			}
			e := m.entries[it.ws]
			switch {
			case e == nil:
				it.state, it.fail = itemFailed, &failure{message: "ya no está en el catálogo"}
				continue
			case e.action != nil || e.pending != nil:
				it.state, it.fail = itemFailed, &failure{message: "tiene otra acción en curso"}
				continue
			}
			it.state = itemRunning
			e.action, e.failure, e.warnings = act, nil, nil
			names = append(names, it.ws)
		}
		if len(names) == 0 {
			cancel()
			continue
		}
		t.applying, t.act = true, act
		seq, id, run := b.seq, t.id, m.cmds.ExperienceUpgrade
		cmds = append(cmds, m.background(func() tea.Msg {
			defer cancel()
			res, err := run(ctx, commands.ExperienceOptions{Workspaces: names, Target: id, Yes: true})
			return batchAppliedMsg{seq: seq, target: id, act: act, res: res, err: err, canceled: ctx.Err() != nil}
		}))
	}
	if len(cmds) == 0 {
		return m.finishBatch()
	}
	return tea.Batch(append(cmds, m.secondTick())...)
}

// batchApplied lee el resultado de un target por workspace aunque traiga un
// error: lo pedido que falta o sigue pendiente sin error propio recibe el
// error del target (design.md, decisión 3).
func (m *model) batchApplied(msg batchAppliedMsg) tea.Cmd {
	results := map[string]commands.ExperienceWorkspaceResult{}
	for _, r := range msg.res.Workspaces {
		results[r.Workspace] = r
	}
	var targetErr error = msg.err
	m.seq++
	for _, e := range m.entries {
		if e.action != msg.act {
			continue
		}
		e.action, e.changed = nil, m.seq
		r, ok := results[e.id]
		switch {
		case ok && (r.Status == commands.ExperienceUpdated || r.Status == commands.ExperienceUpToDate):
			if r.Status == commands.ExperienceUpdated && r.Container != nil {
				e.state = commands.WorkspaceNotCreated
			}
		case ok && r.Status == commands.ExperienceFailed && r.Error != nil:
			e.failure = newFailure(actionUpgrade, r.Error, msg.canceled, msg.act)
		default:
			err := targetErr
			if err == nil {
				err = fmt.Errorf("no se aplicó la experiencia de %s", e.id)
			}
			e.failure = newFailure(actionUpgrade, err, msg.canceled, msg.act)
		}
	}
	m.fixSelection()
	b := m.batch
	if b == nil || b.seq != msg.seq || b.kind != batchUpgrade {
		return nil
	}
	t := b.target(msg.target)
	if t == nil {
		return nil
	}
	t.applying, t.act = false, nil
	t.warnings = msg.res.Warnings
	// El resumen del lote repite los errores de cada workspace.
	if msg.err != nil && errorCode(msg.err) != "experience.upgrade_failed" {
		t.applyErr = newFailure("", msg.err, msg.canceled, msg.act)
	}
	for _, it := range b.items {
		if it.target != msg.target || it.state != itemRunning {
			continue
		}
		r, ok := results[it.ws]
		switch {
		case ok && (r.Status == commands.ExperienceUpdated || r.Status == commands.ExperienceUpToDate):
			it.state, it.review = itemDone, r
		case ok && r.Status == commands.ExperienceFailed && r.Error != nil:
			it.state, it.fail, it.review = itemFailed, newFailure(actionUpgrade, r.Error, msg.canceled, msg.act), r
		default:
			err := targetErr
			if err == nil {
				err = fmt.Errorf("no se aplicó la experiencia de %s", it.ws)
			}
			it.state, it.fail = itemFailed, newFailure(actionUpgrade, err, msg.canceled, msg.act)
		}
	}
	if !slices.ContainsFunc(b.targets, func(t *batchTarget) bool { return t.applying }) {
		return m.finishBatch()
	}
	return nil
}

// finishBatch deja el balance y vuelve a consultar los targets tocados que
// siguen a la vista.
func (m *model) finishBatch() tea.Cmd {
	b := m.batch
	b.phase, b.act = phaseDone, nil
	if m.quitting {
		return nil
	}
	visible := m.visibleTargets()
	var cmds []tea.Cmd
	seen := map[string]bool{}
	for _, it := range b.items {
		if it.state == itemSkipped || seen[it.target] || !slices.Contains(visible, it.target) {
			continue
		}
		seen[it.target] = true
		if st := m.targets[it.target]; st == nil || !st.querying {
			cmds = append(cmds, m.queryTarget(it.target, false))
		}
	}
	return tea.Batch(cmds...)
}

// retryItems son los no hechos que siguen a la vista y libres: reintentar
// nunca incluye lo oculto.
func (m *model) retryItems() []*batchItem {
	b := m.batch
	if b == nil || b.phase != phaseDone {
		return nil
	}
	var out []*batchItem
	for _, it := range b.items {
		if it.state != itemFailed && it.state != itemWaiting {
			continue
		}
		if e := m.entries[it.ws]; e != nil && m.isShown(e) && e.pending == nil && e.action == nil {
			out = append(out, &batchItem{ws: it.ws, target: it.target})
		}
	}
	return out
}

// retryBatch intenta de nuevo lo no hecho: apagar, directamente; la
// experiencia, con una revisión nueva antes de aplicar.
func (m *model) retryBatch() tea.Cmd {
	items := m.retryItems()
	if len(items) == 0 {
		return nil
	}
	_, down := m.batchScope(m.batch.kind)
	kind := m.batch.kind
	m.batch = &batch{kind: kind, items: items, down: down}
	if kind == batchStop {
		m.batch.phase = phaseRunning
		return m.nextStop()
	}
	return m.reviewBatch()
}

// closeBatch cierra la ventana. Lo que corre sigue; lo demás se descarta.
func (m *model) closeBatch() {
	m.dropBatch()
	if m.mode == modeBatch {
		m.mode = m.home()
	}
}

// haltBatch cancela la acción de a varios: no empieza nada más.
func (m *model) haltBatch() {
	if b := m.batch; b != nil {
		b.halted = true
		if b.cancel != nil {
			b.cancel()
		}
	}
}

func (m *model) keyBatch(k tea.KeyPressMsg) tea.Cmd {
	b := m.batch
	s := k.String()
	switch s {
	case "esc":
		m.closeBatch()
	case "enter":
		switch b.phase {
		case phaseConfirm:
			return m.confirmBatch()
		case phaseReviewed:
			if len(b.toApply()) > 0 {
				return m.confirmBatch()
			}
			m.closeBatch()
		case phaseDone:
			m.closeBatch()
		}
	case "r":
		if len(m.retryItems()) > 0 {
			return m.retryBatch()
		}
	case "up", "k":
		b.top = max(0, b.top-1)
	case "down", "j":
		b.top++
	case "pgup":
		b.top = max(0, b.top-max(1, m.height/2))
	case "pgdown":
		b.top += max(1, m.height/2)
	case "q", "ctrl+c":
		m.closeBatch()
		return m.askQuit()
	}
	return nil
}

// shortImage es una imagen como la muestra el manager: los primeros 12
// dígitos de su ID o digest.
func shortImage(text string) string {
	if i := strings.LastIndex(text, "@"); i >= 0 {
		text = text[i+1:]
	}
	if h, ok := strings.CutPrefix(text, "sha256:"); ok && len(h) >= 12 {
		return h[:12]
	}
	return text
}

// containerNote dice qué le pasa al contenedor de r al aplicar.
func containerNote(r commands.ExperienceWorkspaceResult) string {
	switch {
	case r.Container == nil:
		return "sin contenedor"
	case r.Container.Running:
		return "en marcha: se elimina su contenedor y se cierran sus sesiones"
	}
	return "se elimina su contenedor apagado"
}

// batchShown dice si el workspace de it se puede nombrar con el filtro.
func (m *model) batchShown(it *batchItem) bool {
	e := m.entries[it.ws]
	return e != nil && m.isShown(e)
}

// batchCLI es el comando que muestra lo de it.
func (b *batch) cli(ws string) string {
	if b.kind == batchStop {
		return "yoby workspace stop " + ws
	}
	return "yoby experience upgrade " + ws
}

// batchWindow es la ventana de lo de a varios, con el filtro vigente: lo
// oculto se cuenta sin nombrarlo.
func (m *model) batchWindow(w, h int) (top string, x, y int) {
	b := m.batch
	bw := min(72, w-8)
	iw := bw - 4
	var body, tail []string
	text := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, iw) {
			body = append(body, st.Render(l))
		}
	}
	tailText := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, iw) {
			tail = append(tail, st.Render(l))
		}
	}
	visible := m.visibleTargets()
	hidden := 0
	var shown []*batchItem
	for _, it := range b.items {
		if m.batchShown(it) {
			shown = append(shown, it)
		} else if it.state != itemSkipped {
			// Lo que no se aplicó (al día o en un servidor con choques) no
			// figura en el balance de los visibles, así que tampoco se cuenta.
			hidden++
		}
	}
	hiddenNote := func() {
		if hidden > 0 {
			text(sMuted, fmt.Sprintf("Y %d más fuera del filtro.", hidden))
		}
	}
	downNote := func() {
		var down []string
		for _, t := range b.down {
			if slices.Contains(visible, t) {
				down = append(down, t)
			}
		}
		if len(down) > 0 {
			text(sWarn, "No puede tocar los de "+strings.Join(down, ", ")+": su última consulta falló.")
		}
	}
	names := func(items []*batchItem) string {
		var out []string
		for _, it := range items {
			out = append(out, it.ws)
		}
		return strings.Join(out, ", ")
	}
	switch b.phase {
	case phaseConfirm:
		n := len(b.items)
		what := fmt.Sprintf("¿Apagar los %d encendidos?", n)
		if n == 1 {
			what = "¿Apagar el encendido?"
		}
		text(sBold, what)
		if len(shown) > 0 {
			text(sText, names(shown))
		}
		hiddenNote()
		body = append(body, "")
		text(sSub, "Se cierran sus sesiones y se corta lo que esté corriendo en ellos. Lo guardado en sus carpetas queda.")
		downNote()
		tail = append(tail, "")
		tailText(sMuted, "⏎ los apaga de a uno; esc no apaga ninguno.")
	case phaseReviewing:
		text(sSub, fmt.Sprintf("Revisando la experiencia de %d workspaces…", len(b.items)))
		for _, t := range b.targets {
			if t.reviewing && slices.Contains(visible, t.id) {
				text(sMuted, "  "+t.id+": revisando, puede descargar la experiencia nueva")
			}
		}
		downNote()
		tail = append(tail, "")
		tailText(sMuted, "esc deja de revisar sin cambiar nada.")
	case phaseReviewed:
		body = append(body, m.batchReviewLines(b, iw)...)
		hiddenNote()
		downNote()
		tail = append(tail, "")
		if n := len(b.toApply()); n > 0 {
			tailText(sMuted, fmt.Sprintf("⏎ actualiza %d; esc no cambia nada.", n))
		} else {
			tailText(sMuted, "No hay nada que actualizar. ⏎ cierra.")
		}
	default:
		body = append(body, m.batchProgressLines(b, shown, iw)...)
		hiddenNote()
		if b.phase == phaseRunning {
			tail = append(tail, "")
			tailText(sMuted, "esc cierra la ventana; sigue en curso y espacio la vuelve a mostrar.")
		} else {
			tail = append(tail, "")
			if n := len(m.retryItems()); n > 0 {
				tailText(sMuted, fmt.Sprintf("r reintenta lo no hecho (%d); ⏎ cierra.", n))
			} else {
				tailText(sMuted, "⏎ cierra.")
			}
		}
	}
	room := max(3, h-4-len(tail))
	view := body
	b.more = len(body) > room
	if b.more {
		inner := room - 1
		b.top = min(max(b.top, 0), len(body)-inner)
		view = append([]string{}, body[b.top:b.top+inner]...)
		rest := len(body) - b.top - inner
		more := "  ↑ vuelve arriba"
		if rest > 0 {
			more = fmt.Sprintf("  ↓ %d más", rest)
		}
		view = append(view, sMuted.Render(more))
	} else {
		b.top = 0
	}
	lines := append(append([]string{}, view...), tail...)
	return m.placeWindow(b.title(), lines, nil, bw, w, h)
}

// batchReviewLines es la revisión de todos: cuántos están al día, cuáles se
// actualizarían y qué pasa con su contenedor, y qué impide hacerlo en cada
// target.
func (m *model) batchReviewLines(b *batch, w int) []string {
	var out []string
	add := func(st lipgloss.Style, s string, indent string) {
		for i, l := range wrap(s, w-len(indent)) {
			lead := indent
			if i > 0 {
				lead = indent + "  "
			}
			out = append(out, st.Render(lead+l))
		}
	}
	visible := m.visibleTargets()
	upToDate, total := 0, 0
	for _, it := range b.items {
		if !m.batchShown(it) {
			continue
		}
		total++
		if it.reviewed && it.review.Status == commands.ExperienceUpToDate {
			upToDate++
		}
	}
	apply := b.toApply()
	switch {
	case total > 0 && upToDate == total:
		add(sOK, "Todos están al día.", "")
	case upToDate > 0:
		add(sOK, fmt.Sprintf("Al día: %d.", upToDate), "")
	}
	// Lo que falló en la revisión de cada workspace, y los targets que no se
	// pueden tocar.
	for _, it := range b.items {
		if it.reviewed && it.review.Error != nil && m.batchShown(it) {
			f := newFailure("", it.review.Error, false, nil)
			add(sDanger, it.ws+": "+m.private(f.message, f.code, f.catalog, b.cli(it.ws)), "")
		}
	}
	for _, t := range b.targets {
		if !b.blocked(t) || !slices.Contains(visible, t.id) {
			continue
		}
		out = append(out, "")
		add(sDanger, "En "+t.id+" no se actualiza ninguno:", "")
		if f := t.reviewErr; f != nil {
			cli := "yoby experience upgrade --target " + t.id
			if f.catalog {
				cli = "yoby catalog validate"
			}
			add(sDanger, m.private(f.message, f.code, f.catalog, cli), "  ")
		}
		for _, it := range b.items {
			if it.target != t.id || !it.reviewed || !m.batchShown(it) {
				continue
			}
			for _, line := range it.review.ConflictLines() {
				add(sWarn, it.ws+": "+m.private(line, "", false, b.cli(it.ws)), "  ")
			}
		}
	}
	// Lo que se actualizaría va al final: lo que lo impide, arriba, no se
	// pierde debajo de una lista larga.
	var applyShown []*batchItem
	for _, it := range apply {
		if m.batchShown(it) {
			applyShown = append(applyShown, it)
		}
	}
	if len(applyShown) > 0 {
		out = append(out, "")
		add(sBold, "Se actualizarían:", "")
		for _, it := range applyShown {
			r := it.review
			add(sText, it.ws+"  "+shortImage(r.SourceText())+" → "+shortImage(r.DestinationText())+" · "+containerNote(r), "  ")
		}
	}
	return out
}

// batchProgressLines es cómo le va a cada workspace: hecho, en curso, sin
// empezar o con su error; y, en la experiencia, los errores y avisos de cada
// target.
func (m *model) batchProgressLines(b *batch, shown []*batchItem, w int) []string {
	var out []string
	add := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, w) {
			out = append(out, st.Render(l))
		}
	}
	done := map[batchKind]string{batchStop: "apagado", batchUpgrade: "actualizado"}[b.kind]
	doing := map[batchKind]string{batchStop: "apagando…", batchUpgrade: "actualizando…"}[b.kind]
	for _, it := range shown {
		switch it.state {
		case itemSkipped:
		case itemDone:
			what := done
			if b.kind == batchUpgrade && it.review.Status == commands.ExperienceUpToDate {
				what = "al día"
			}
			add(sOK, "✓ "+it.ws+"  "+what)
		case itemRunning:
			add(sInfo, "◐ "+it.ws+"  "+doing)
		case itemWaiting:
			add(sMuted, "· "+it.ws+"  sin empezar")
		case itemFailed:
			f := it.fail
			cli := b.cli(it.ws)
			if f.catalog {
				cli = "yoby catalog validate"
			}
			msg := m.private(f.message, f.code, f.catalog, cli)
			if f.cancelled {
				msg = "cancelado"
			}
			add(sDanger, "✕ "+it.ws+"  "+msg)
		}
	}
	visible := m.visibleTargets()
	for _, t := range b.targets {
		if !slices.Contains(visible, t.id) {
			continue
		}
		cli := "yoby experience upgrade --target " + t.id
		if f := t.applyErr; f != nil {
			c := cli
			if f.catalog {
				c = "yoby catalog validate"
			}
			add(sDanger, "Error en "+t.id+": "+m.private(f.message, f.code, f.catalog, c))
		}
		for _, wn := range t.warnings {
			add(sWarn, "Aviso en "+t.id+": "+m.private(wn, "", false, cli))
		}
	}
	return out
}
