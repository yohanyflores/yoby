package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// deletion es la ventana del borrado de un workspace: revisa, muestra lo que
// se borraría y pide confirmar (design.md, decisiones 1 y 11).
type deletion struct {
	ws  string
	seq uint64
	// cancel corta la revisión en curso.
	cancel context.CancelFunc
	// review es lo que se borraría; nil mientras revisa o si falló.
	review *commands.WorkspaceDeleteResult
	err    string
	// yes dice que está elegida «borrar»; de entrada, «cancelar».
	yes bool
	// typed es el nombre escrito, con trabajo en riesgo; wrong, que no
	// coincidió.
	typed string
	// typedBack es el cursor de typed (textedit.go).
	typedBack int
	wrong     bool
	top       int
	// more dice que la revisión no entra y se recorre.
	more bool
}

type (
	reviewedMsg struct {
		seq uint64
		res commands.WorkspaceDeleteResult
		err error
	}
	deletedMsg struct {
		ws       string
		act      *action
		res      commands.WorkspaceDeleteResult
		err      error
		canceled bool
	}
)

// canDelete: un workspace del catálogo sin nada en curso.
func (m *model) canDelete(e *entry) bool {
	return e != nil && e.pending == nil && e.action == nil
}

// startReview abre la ventana del borrado diciendo que revisa, y revisa sin
// borrar: JSON sin Yes devuelve la revisión sin preguntar.
func (m *model) startReview(e *entry) tea.Cmd {
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	m.seq++
	m.del = &deletion{ws: e.id, seq: m.seq, cancel: cancel}
	m.mode = modeDelete
	seq, id, cmds := m.seq, e.id, m.cmds
	return m.background(func() tea.Msg {
		defer cancel()
		res, err := cmds.WorkspaceDelete(ctx, commands.WorkspaceDeleteOptions{Workspace: id, JSON: true})
		return reviewedMsg{seq: seq, res: res, err: err}
	})
}

func (m *model) reviewed(msg reviewedMsg) {
	d := m.del
	if d == nil || d.seq != msg.seq {
		return
	}
	if msg.err != nil {
		code, text, catalog := "", msg.err.Error(), false
		if e, ok := commands.AsError(msg.err); ok {
			code, text = e.Code, e.Message
			catalog = catalogError(e)
		}
		cli := "yoby workspace delete " + d.ws
		if catalog {
			cli = "yoby catalog validate"
		}
		d.err = m.private(text, code, catalog, cli)
		return
	}
	res := msg.res
	d.review = &res
}

// closeDelete cierra la ventana del borrado y corta la revisión en curso.
func (m *model) closeDelete() {
	if m.del != nil {
		m.del.cancel()
	}
	m.del = nil
	if m.mode == modeDelete {
		m.mode = m.home()
	}
}

// checkDelete cierra la ventana si el workspace dejó de verse, sin nombrarlo.
func (m *model) checkDelete() {
	if m.del == nil {
		return
	}
	if e := m.entries[m.del.ws]; e != nil && m.isShown(e) && e.action == nil {
		return
	}
	m.closeDelete()
}

func (m *model) keyDelete(k tea.KeyPressMsg) tea.Cmd {
	d := m.del
	s := k.String()
	switch s {
	case "ctrl+c":
		m.closeDelete()
		return m.askQuit()
	case "esc":
		m.closeDelete()
		return nil
	case "k", "j":
		if d.review != nil && d.review.AtRisk {
			break // se escribe el nombre
		}
		if s == "k" {
			d.top = max(0, d.top-1)
		} else {
			d.top++
		}
		return nil
	case "up", "pgup":
		step := 1
		if s == "pgup" {
			step = max(1, m.height/2)
		}
		d.top = max(0, d.top-step)
		return nil
	case "down", "pgdown":
		step := 1
		if s == "pgdown" {
			step = max(1, m.height/2)
		}
		d.top += step
		return nil
	}
	if d.review == nil {
		// Revisando, o la revisión falló: ⏎ cierra.
		if d.err != "" && s == "enter" {
			m.closeDelete()
		}
		return nil
	}
	if !d.review.AtRisk {
		switch s {
		case "left", "right", "h", "l", "tab":
			d.yes = !d.yes
		case "enter":
			if !d.yes {
				m.closeDelete()
				return nil
			}
			return m.confirmDelete(false)
		}
		return nil
	}
	switch s {
	case "enter":
		if d.typed == d.ws {
			return m.confirmDelete(true)
		}
		d.wrong = d.typed != ""
	default:
		var changed bool
		if d.typed, d.typedBack, _, changed = editText(d.typed, d.typedBack, k); changed {
			d.wrong = false
		}
	}
	return nil
}

// confirmDelete borra el workspace de la ventana, sin bloquear el manager.
// Con riesgo, el nombre escrito descarta todo, también lo posterior.
func (m *model) confirmDelete(discard bool) tea.Cmd {
	id, reviewed := m.del.ws, m.del.review
	m.closeDelete()
	e := m.entries[id]
	if !m.canDelete(e) || !m.isShown(e) {
		return nil
	}
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	act := &action{kind: actionDelete, cancel: cancel, started: m.now()}
	e.action, e.failure, e.warnings = act, nil, nil
	opts := commands.WorkspaceDeleteOptions{Workspace: id, JSON: true, Yes: true, Reviewed: reviewed}
	if discard {
		opts.Discard, opts.DiscardWork = true, id
	}
	cmds := m.cmds
	return tea.Batch(m.background(func() tea.Msg {
		defer cancel()
		res, err := cmds.WorkspaceDelete(ctx, opts)
		return deletedMsg{ws: id, act: act, res: res, err: err, canceled: ctx.Err() != nil}
	}), m.secondTick())
}

func (m *model) deletedDone(msg deletedMsg) {
	e := m.entries[msg.ws]
	if e == nil || e.action != msg.act {
		return
	}
	e.action = nil
	m.seq++
	if msg.err == nil && msg.res.Deleted {
		// Una consulta que empezó antes no lo devuelve (decisión 3).
		delete(m.entries, msg.ws)
		m.deleted[msg.ws] = m.seq
		m.empty = len(m.entries) == 0
		if inFilter(m.projects[e.project], m.filter) {
			m.notice = msg.ws + " borrado"
			if len(msg.res.Warnings) > 0 {
				m.notice += ". Aviso: " + strings.Join(msg.res.Warnings, "; ")
			}
		}
		m.fixSelection()
		return
	}
	e.changed = m.seq
	err := msg.err
	if err == nil {
		err = fmt.Errorf("no se borró %s", msg.ws)
	}
	e.failure = newFailure(actionDelete, err, msg.canceled, msg.act)
	if ce, ok := commands.AsError(err); ok && ce.Code == "workspace.unsaved_work" {
		if r, ok := ce.Details.(commands.WorkspaceDeleteResult); ok {
			if r.Container != "" {
				e.state = r.Container
			}
			e.failure.message = unsavedText(msg.ws, r)
		}
	}
	m.fixSelection()
}

// unsavedText dice por qué no se borró: el trabajo que apareció y cómo quedó
// el contenedor.
func unsavedText(ws string, r commands.WorkspaceDeleteResult) string {
	var risks []string
	for _, c := range r.Checkouts {
		for _, risk := range c.Risks() {
			risks = append(risks, c.Label()+": "+risk)
		}
	}
	text := "No se borró " + ws + ": apareció trabajo que se perdería"
	if len(risks) > 0 {
		text += " (" + strings.Join(risks, "; ") + ")"
	}
	return text + ". Su contenedor quedó " + containerText(r.Container) + "."
}

func containerText(state string) string {
	switch state {
	case commands.WorkspaceRunning:
		return "en marcha"
	case commands.WorkspaceStopped:
		return "apagado"
	case commands.WorkspaceNotCreated:
		return "sin crear"
	}
	return state
}

// deleteWindow es la ventana del borrado.
func (m *model) deleteWindow(w, h int) (top string, x, y int) {
	d := m.del
	bw := min(64, w-8)
	iw := bw - 4
	title := "borrar " + d.ws
	var body, tail []string
	text := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, iw) {
			body = append(body, st.Render(l))
		}
	}
	switch {
	case d.err != "":
		text(sDanger, "No se pudo revisar "+d.ws+": "+d.err)
		body = append(body, "")
		text(sSub, "No se borró nada.")
		tail = append(tail, "", keycap("⏎")+sSub.Render(" cerrar"))
	case d.review == nil:
		text(sSub, "Revisando qué se borraría…")
		tail = append(tail, "", keycap("esc")+sSub.Render(" cancela la revisión"))
	default:
		body = append(body, m.reviewLines(d.review, iw)...)
		if !d.review.AtRisk {
			no := " cancelar "
			yes := " borrar "
			on := lipgloss.NewStyle().Background(cSub).Foreground(cDark).Bold(true)
			danger := lipgloss.NewStyle().Background(cDanger).Foreground(cDark).Bold(true)
			off := sSub
			buttons := on.Render(no) + "  " + off.Render(yes)
			if d.yes {
				buttons = off.Render(no) + "  " + danger.Render(yes)
			}
			tail = append(tail, "")
			for _, l := range wrap("Se borran su contenedor, su carpeta y su registro en el catálogo.", iw) {
				tail = append(tail, sSub.Render(l))
			}
			tail = append(tail, "", buttons)
		} else {
			tail = append(tail, "")
			for _, l := range wrap("Escribir el nombre descarta todo, también lo que aparezca después de revisar.", iw) {
				tail = append(tail, sWarn.Render(l))
			}
			tail = append(tail, "", sSub.Render("Para borrarlo, escribe su nombre ("+d.ws+") y ⏎:"))
			tail = append(tail, paint(iw, nil, append([]seg{{"› ", sBrand}}, textSegs(d.typed, d.typedBack, iw-3, sText, cBrand)...)...))
			if d.wrong {
				tail = append(tail, sDanger.Render("No coincide: no se borró nada."))
			}
		}
	}
	// La revisión se recorre; lo de confirmar queda siempre a la vista.
	room := max(3, h-4-len(tail))
	view := body
	d.more = len(body) > room
	if d.more {
		inner := room - 1
		d.top = min(max(d.top, 0), len(body)-inner)
		view = append([]string{}, body[d.top:d.top+inner]...)
		rest := len(body) - d.top - inner
		more := "  ↑ vuelve arriba"
		if rest > 0 {
			more = fmt.Sprintf("  ↓ %d más", rest)
		}
		view = append(view, sMuted.Render(more))
	} else {
		d.top = 0
	}
	lines := append(append([]string{}, view...), tail...)
	return m.placeWindow(title, lines, nil, bw, w, h)
}

// reviewLines es lo que se borraría y lo que se perdería, como la revisión
// del CLI.
func (m *model) reviewLines(r *commands.WorkspaceDeleteResult, w int) []string {
	var out []string
	line := func(name string, items []string) {
		if len(items) == 0 {
			return
		}
		for i, l := range wrap(name+": "+strings.Join(items, ", "), w) {
			if i == 0 {
				out = append(out, sMuted.Render(name+":")+sText.Render(strings.TrimPrefix(l, name+":")))
			} else {
				out = append(out, sText.Render("  "+l))
			}
		}
	}
	line("Contenedor", []string{containerText(r.Container)})
	var repos, ignored, risks []string
	laneRepos := map[string][]string{}
	for _, c := range r.Checkouts {
		label := c.Label()
		if c.Lane == "" {
			repos = append(repos, label)
		} else {
			laneRepos[c.Lane] = append(laneRepos[c.Lane], c.Repository)
		}
		if c.Ignored > 0 {
			ignored = append(ignored, fmt.Sprintf("%s: %d", label, c.Ignored))
		}
		for _, risk := range c.Risks() {
			risks = append(risks, label+": "+risk)
		}
	}
	line("Repositorios", repos)
	var lanes []string
	for _, l := range r.Lanes {
		text := l
		if in := laneRepos[l]; len(in) > 0 {
			text += " (" + strings.Join(in, ", ") + ")"
		}
		lanes = append(lanes, text)
	}
	line("Lanes", lanes)
	line("Entradas ignoradas por Git", ignored)
	var folders []string
	if r.Inbox > 0 {
		folders = append(folders, fmt.Sprintf("inbox/ (%d)", r.Inbox))
	}
	if r.Sandbox {
		folders = append(folders, "sandbox/")
	}
	if r.Services {
		folders = append(folders, "services/")
	}
	line("Datos de sus servicios", r.ServicesData)
	line("Carpetas con contenido", folders)
	if r.Leftover {
		for _, l := range wrap("Quedan restos de un borrado anterior que se cortó: también se borran.", w) {
			out = append(out, sWarn.Render(l))
		}
	}
	out = append(out, "")
	if len(risks) == 0 {
		out = append(out, sOK.Render("No hay trabajo en riesgo."))
		return out
	}
	out = append(out, sDanger.Bold(true).Render("Trabajo que se perdería:"))
	for _, risk := range risks {
		for i, l := range wrap(risk, w-2) {
			lead := "- "
			if i > 0 {
				lead = "  "
			}
			out = append(out, sDanger.Render(lead+l))
		}
	}
	return out
}
