package tui

import (
	"context"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La pestaña experiencia de la ficha (design.md, decisión 6): la revisión de
// upgrade al mostrarse, y volver a la anterior revisado al elegirlo.

// backReview es la revisión de volver a la anterior.
type backReview struct {
	seq     uint64
	loading bool
	// none dice que no hay una experiencia anterior.
	none bool
	err  *failure
	res  *commands.ExperienceWorkspaceResult
}

type (
	// expReviewedMsg es la revisión de volver a la anterior.
	expReviewedMsg struct {
		ws    string
		visit uint64
		seq   uint64
		res   commands.ExperienceResult
		err   error
	}
	// expAppliedMsg es cómo terminó actualizar o volver.
	expAppliedMsg struct {
		ws       string
		act      *action
		rollback bool
		res      commands.ExperienceResult
		err      error
		canceled bool
	}
)

// itemOf es el resultado de ws en res, si está.
func itemOf(res commands.ExperienceResult, ws string) (commands.ExperienceWorkspaceResult, bool) {
	for _, r := range res.Workspaces {
		if r.Workspace == ws {
			return r, true
		}
	}
	return commands.ExperienceWorkspaceResult{}, false
}

// expItem es la revisión de upgrade del workspace de la ficha.
func (m *model) expItem() (commands.ExperienceWorkspaceResult, bool) {
	st := m.ficha.state(tabExperience)
	if !st.loaded {
		return commands.ExperienceWorkspaceResult{}, false
	}
	return itemOf(st.experience, m.ficha.ws)
}

// expBusy dice si el workspace de la ficha tiene algo en curso: mientras,
// la pestaña no ofrece cambiar su experiencia.
func (m *model) expBusy() bool {
	e := m.entries[m.ficha.ws]
	return e == nil || e.action != nil || e.pending != nil
}

// canUpgrade dice si se ofrece actualizar: hay una pendiente, sin choques.
func (m *model) canUpgrade() bool {
	r, ok := m.expItem()
	return ok && !m.expBusy() && r.Status == commands.ExperiencePending && r.Error == nil && !r.HasConflicts()
}

// experienceRows son las filas elegibles: actualizar, si se puede, y volver.
func (m *model) experienceRows() []frow {
	if m.expBusy() {
		return nil
	}
	var out []frow
	if m.canUpgrade() {
		out = append(out, frow{kind: "upgrade"})
	}
	return append(out, frow{kind: "rollback"})
}

// expContainerText dice qué pasa con el contenedor de r al aplicar.
func expContainerText(r commands.ExperienceWorkspaceResult) string {
	switch {
	case r.Container == nil:
		return "No tiene contenedor."
	case r.Container.Running:
		return "Su contenedor está en marcha: al aplicar se elimina y se cierran sus sesiones; se crea de nuevo al abrirlo."
	}
	return "Su contenedor está apagado: al aplicar se elimina; se crea de nuevo al abrirlo."
}

// experienceLines son la revisión de upgrade y las filas de actualizar y
// volver.
func (m *model) experienceLines(w int) []bline {
	f := m.ficha
	ws := f.ws
	cli := cliOf(tabExperience, ws)
	r, ok := m.expItem()
	var out []bline
	if !ok {
		return append(out, wrapped(sSub, "La revisión no trajo "+ws+": se ve con `"+cli+"`.", w)...)
	}
	switch r.Status {
	case commands.ExperienceUpToDate:
		out = append(out, wrapped(sOK, "Al día con la experiencia de yoby ("+shortImage(r.DestinationText())+").", w)...)
	case commands.ExperiencePending:
		out = append(out, wrapped(sBold, "Hay una experiencia nueva: "+shortImage(r.SourceText())+" → "+shortImage(r.DestinationText()), w)...)
	case commands.ExperienceFailed:
		if r.Error != nil {
			fail := newFailure("", r.Error, false, nil)
			out = append(out, wrapped(sDanger, m.private(fail.message, fail.code, fail.catalog, cli), w)...)
		}
	}
	out = append(out, plain(sText, ""))
	if m.expBusy() {
		out = append(out, plain(sMuted, "cambiando la experiencia…"))
	} else {
		out = append(out, m.experienceActionLines(r, w)...)
	}
	// El detalle, debajo de lo que se puede hacer.
	var detail []bline
	if r.HasConflicts() {
		detail = append(detail, wrapped(sWarn, "Choca con el perfil; no se actualiza hasta resolverlo:", w)...)
		for _, l := range r.ConflictLines() {
			detail = append(detail, wrapped(sWarn, "  "+m.private(l, "", false, cli), w)...)
		}
	}
	if r.Status == commands.ExperiencePending {
		detail = append(detail, wrapped(sSub, expContainerText(r), w)...)
	}
	if diff := r.DiffLines(); len(diff) > 0 {
		detail = append(detail, plain(sMuted, "cambios"))
		for _, l := range diff {
			detail = append(detail, wrapped(sSub, "  "+l, w)...)
		}
	}
	if len(detail) > 0 {
		out = append(append(out, plain(sText, "")), detail...)
	}
	return out
}

// experienceActionLines son las filas de actualizar y volver, con la
// revisión de volver debajo de su fila.
func (m *model) experienceActionLines(r commands.ExperienceWorkspaceResult, w int) []bline {
	f := m.ficha
	ws := f.ws
	var out []bline
	row := 0
	if m.canUpgrade() {
		out = append(out, bline{row: row, head: true, segs: []seg{{"actualizar a " + shortImage(r.DestinationText()), sText}}})
		row++
	}
	out = append(out, bline{row: row, head: true, segs: []seg{{"volver a la anterior", sText}}})
	back := f.state(tabExperience).back
	if back == nil {
		return out
	}
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w-2) {
			out = append(out, bline{row: row, segs: []seg{{"  " + l, st}}})
		}
	}
	switch {
	case back.loading:
		add(sMuted, "revisando la anterior… (puede descargarla)")
	case back.none:
		add(sSub, ws+" no tiene una experiencia anterior.")
	case back.err != nil:
		add(sDanger, "No se pudo revisar la anterior: "+m.private(back.err.message, back.err.code, back.err.catalog, "yoby experience rollback "+ws))
	case back.res != nil:
		b := *back.res
		add(sSub, "Volvería de "+shortImage(b.SourceText())+" a "+shortImage(b.DestinationText())+".")
		if b.HasConflicts() {
			add(sWarn, "La anterior choca con el perfil; no se puede volver hasta resolverlo:")
			for _, l := range b.ConflictLines() {
				add(sWarn, m.private(l, "", false, "yoby experience rollback "+ws))
			}
		}
	}
	return out
}

// upgradeDialog pide confirmar actualizar o volver, con lo que cambia y lo
// que pasa con el contenedor.
func (m *model) upgradeDialog(rollback bool) *dialog {
	f := m.ficha
	r, ok := m.expItem()
	purpose, title, what := "upgrade", "actualizar la experiencia", "¿Actualizar la experiencia de "
	if rollback {
		if b := f.cur().back; b != nil && b.res != nil {
			r, ok = *b.res, true
		}
		purpose, title, what = "rollback", "volver a la anterior", "¿Volver la experiencia de "
	}
	if !ok {
		return nil
	}
	intro := []string{what + f.ws + " de " + shortImage(r.SourceText()) + " a " + shortImage(r.DestinationText()) + "?"}
	diff := r.DiffLines()
	room := max(3, m.height-16)
	if len(diff) > room {
		rest := len(diff) - (room - 1)
		diff = append(diff[:room-1], fmt.Sprintf("y %d cambios más, en la pestaña", rest))
	}
	for _, l := range diff {
		intro = append(intro, "  "+l)
	}
	if r.Container != nil {
		intro = append(intro, expContainerText(r))
	}
	return &dialog{kind: dlgConfirm, purpose: purpose, title: title, intro: intro}
}

// reviewRollback revisa volver a la anterior: puede descargarla, por eso
// solo al elegir esa fila.
func (m *model) reviewRollback() tea.Cmd {
	f := m.ficha
	e := m.entries[f.ws]
	if e == nil || m.expBusy() {
		return nil
	}
	st := f.cur()
	m.seq++
	st.back = &backReview{seq: m.seq, loading: true}
	ws, visit, seq, target, run := f.ws, f.visit, m.seq, e.target, m.cmds.ExperienceRollback
	ctx := commands.WithoutPrompts(m.ctx)
	return m.background(func() tea.Msg {
		res, err := run(ctx, commands.ExperienceOptions{Workspaces: []string{ws}, Target: target})
		return expReviewedMsg{ws: ws, visit: visit, seq: seq, res: res, err: err}
	})
}

// expReviewed muestra la revisión de volver y, si se puede, pide confirmar.
func (m *model) expReviewed(msg expReviewedMsg) {
	f := m.ficha
	if f == nil || f.ws != msg.ws || f.visit != msg.visit {
		return
	}
	st := f.state(tabExperience)
	b := st.back
	if b == nil || b.seq != msg.seq {
		return
	}
	b.loading = false
	if msg.err != nil {
		if errorCode(msg.err) == "experience.no_previous" {
			b.none = true
		} else {
			b.err = newFailure("", msg.err, false, nil)
		}
		return
	}
	r, ok := itemOf(msg.res, msg.ws)
	if !ok {
		b.err = &failure{message: "la revisión no trajo " + msg.ws}
		return
	}
	b.res = &r
	if r.HasConflicts() || r.Error != nil {
		return
	}
	if f.tab == tabExperience && f.dlg == nil && m.mode == modeFicha {
		f.dlg = m.upgradeDialog(true)
	}
}

// applyExperience actualiza o vuelve sin bloquear. Se sigue en la entrada del
// workspace, no en la ficha: cuenta al salir y refresca el target aunque la
// ficha se cierre.
func (m *model) applyExperience(rollback bool) tea.Cmd {
	f := m.ficha
	e := m.entries[f.ws]
	if e == nil || m.expBusy() {
		return nil
	}
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	act := &action{kind: actionUpgrade, cancel: cancel, started: m.now()}
	e.action, e.failure, e.warnings = act, nil, nil
	st := f.state(tabExperience)
	st.notice, st.back = nil, nil
	f.row = 0
	run := m.cmds.ExperienceUpgrade
	if rollback {
		run = m.cmds.ExperienceRollback
	}
	ws, opts := e.id, commands.ExperienceOptions{Workspaces: []string{e.id}, Target: e.target, Yes: true}
	return tea.Batch(m.background(func() tea.Msg {
		defer cancel()
		res, err := run(ctx, opts)
		return expAppliedMsg{ws: ws, act: act, rollback: rollback, res: res, err: err, canceled: ctx.Err() != nil}
	}), m.secondTick())
}

// expApplied dice cómo terminó y, con éxito o con error, vuelve a consultar
// la pestaña y el target: un fallo puede dejar estados intermedios.
func (m *model) expApplied(msg expAppliedMsg) tea.Cmd {
	e := m.entries[msg.ws]
	if e == nil || e.action != msg.act {
		return nil
	}
	e.action = nil
	m.seq++
	e.changed = m.seq
	var notes []note
	r, ok := itemOf(msg.res, msg.ws)
	if ok && r.Status == commands.ExperienceUpdated {
		text := msg.ws + " pasó de " + shortImage(r.SourceText()) + " a " + shortImage(r.DestinationText()) + "."
		if msg.rollback {
			text = msg.ws + " volvió a " + shortImage(r.DestinationText()) + "."
		}
		notes = append(notes, note{st: sOK, text: text})
		if r.Container != nil {
			e.state = commands.WorkspaceNotCreated
			notes = append(notes, note{st: sSub, text: "Su contenedor se eliminó; se crea de nuevo la próxima vez que se abra."})
		}
	}
	// El error del workspace trae la causa; el del comando, en un fallo
	// parcial, solo la resume.
	err := msg.err
	if ok && r.Status == commands.ExperienceFailed && r.Error != nil {
		err = r.Error
	}
	if err != nil {
		e.failure = newFailure(actionUpgrade, err, msg.canceled, msg.act)
		notes = append(notes, errNote(err))
	}
	for _, w := range msg.res.Warnings {
		notes = append(notes, note{st: sWarn, kind: noteWarn, fail: &failure{message: w}})
	}
	m.fixSelection()
	var cmds []tea.Cmd
	if st := m.targets[e.target]; !m.quitting && slices.Contains(m.visibleTargets(), e.target) && (st == nil || !st.querying) {
		cmds = append(cmds, m.queryTarget(e.target, false))
	}
	if f := m.ficha; f != nil && f.ws == msg.ws {
		st := f.state(tabExperience)
		st.notice, st.back = notes, nil
		if f.tab == tabExperience {
			f.top, f.follow = 0, false
			cmds = append(cmds, m.readTab(tabExperience, false))
		}
	}
	return tea.Batch(cmds...)
}
