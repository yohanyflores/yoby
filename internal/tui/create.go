package tui

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// createdMsg es el resultado de una creación. registered dice si el
// workspace quedó en el catálogo, aunque haya fallado (design.md, decisión
// 3).
type createdMsg struct {
	ws         string
	act        *action
	res        commands.WorkspaceCreateResult
	err        error
	canceled   bool
	registered regState
}

// secondMsg vuelve a dibujar el tiempo que lleva una creación o un borrado.
type secondMsg struct{}

// startCreate pone la fila nueva, elegida, y crea el workspace sin bloquear
// el manager (decisiones 2 y 3). retry es la fila fallida que reemplaza.
// icon es el ícono resuelto por la validación (ADR-0042).
func (m *model) startCreate(pc *pendingCreate, icon, retry string) tea.Cmd {
	opts := pc.opts
	// Lo buscado podría dejar fuera la fila nueva.
	m.search = ""
	if old := m.entries[retry]; retry != "" && old != nil && old.pending != nil && old.action == nil {
		delete(m.entries, retry)
	}
	ident := opts.Identity
	e := &entry{
		id: opts.ID, project: opts.Project, icon: icon, target: opts.Target, identity: ident, state: commands.WorkspaceUnchecked,
		pending: pc,
	}
	m.entries[e.id] = e
	m.empty = false
	// La creación sin registrar es del día a día: queda elegida allí, y
	// desde administrar se avisa dónde seguirla.
	m.selected, m.chosen = e.id, true
	m.fixSelection()
	if m.adminOn {
		pc.fromAdmin, pc.admSel = true, m.adm.sel[kindWorkspaces]
		m.notice = "creando " + e.id + ": se sigue en el día a día (tab)"
	}
	return tea.Batch(m.runCreate(e, false), m.secondTick(), m.loadIcons())
}

// secondTick dibuja de nuevo cada segundo mientras se crea o se borra algo.
func (m *model) secondTick() tea.Cmd {
	if m.every == 0 {
		return nil
	}
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return secondMsg{} })
}

// ticking dice si hay una creación, un borrado o un cambio de experiencia
// en curso.
func (m *model) ticking() bool {
	for _, e := range m.entries {
		if e.action != nil && (e.action.kind == actionCreate || e.action.kind == actionDelete || e.action.kind == actionUpgrade) {
			return true
		}
	}
	return false
}

// runCreate crea e, sin preguntas o con la terminal cedida.
func (m *model) runCreate(e *entry, ceded bool) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	act := &action{kind: actionCreate, cancel: cancel, ceded: ceded, started: m.now()}
	if e.action != nil {
		act.started = e.action.started
	}
	e.action, e.failure, e.warnings = act, nil, nil
	id, cmds, opts := e.id, m.cmds, e.pending.opts
	// Después de un fallo, si quedó en el catálogo: se lee sin cancelar.
	registered := func(err error) regState {
		if err == nil {
			return regYes
		}
		list, lerr := cmds.Workspaces(context.WithoutCancel(ctx), commands.WorkspaceListOptions{NoState: true})
		switch {
		case lerr != nil:
			return regUnknown
		case slices.ContainsFunc(list.Workspaces, func(w commands.WorkspaceListItem) bool { return w.Workspace == id }):
			return regYes
		}
		return regNo
	}
	if !ceded {
		ctx = commands.WithoutPrompts(ctx)
		return m.background(func() tea.Msg {
			defer cancel()
			res, err := cmds.WorkspaceCreate(ctx, opts)
			return createdMsg{ws: id, act: act, res: res, err: err, canceled: ctx.Err() != nil, registered: registered(err)}
		})
	}
	run := &cededRun{intro: fmt.Sprintf("yoby: crear %s necesita lo que se pide abajo; Ctrl+C lo cancela.\n", id), ceding: m.ceding, cancel: cancel, act: act}
	var res commands.WorkspaceCreateResult
	var err error
	var reg regState
	run.run = func(io.Writer) {
		res, err = cmds.WorkspaceCreate(ctx, opts)
		reg = registered(err)
	}
	return tea.Exec(run, func(error) tea.Msg {
		canceled := ctx.Err() != nil
		cancel()
		return createdMsg{ws: id, act: act, res: res, err: err, canceled: canceled, registered: reg}
	})
}

// mayCede dice si se puede ceder la terminal o abrir por e: sigue a la vista,
// no se canceló, no se está saliendo ni preguntando si salir (decisión 2).
func (m *model) mayCede(e *entry) bool {
	return m.isShown(e) && !m.quitting && m.mode != modeQuit && m.ctx.Err() == nil
}

func (m *model) created(msg createdMsg) tea.Cmd {
	e := m.entries[msg.ws]
	if e == nil || e.action != msg.act {
		return nil
	}
	canceled := msg.canceled || msg.act.interrupted
	// La llave pide su passphrase: el mismo comando, con la terminal.
	if msg.err != nil && msg.registered == regNo && !msg.act.ceded && !canceled &&
		errorCode(msg.err) == "identity.passphrase_required" && m.mayCede(e) {
		return m.runCreate(e, true)
	}
	e.action = nil
	m.seq++
	e.changed = m.seq
	if msg.registered != regYes {
		e.failure = newFailure(actionCreate, msg.err, canceled, msg.act)
		if msg.registered == regUnknown {
			e.pending.unknown = true
			e.failure.message += "\nNo se pudo leer el catálogo para saber si quedó registrado: r vuelve a consultar."
		}
		m.fixSelection()
		return nil
	}
	// Quedó en el catálogo: desde ahora es una fila del catálogo, también
	// de administrar. Si se pidió desde allí y nada se eligió después ni
	// hay una ficha abierta, queda elegida (lo elegido no cambia solo).
	pc := e.pending
	e.pending = nil
	if m.adminOn && pc.fromAdmin && m.isShown(e) && m.adm.sel[kindWorkspaces] == pc.admSel && m.ficha == nil && m.adm.jump == nil {
		m.adm.sel[kindWorkspaces] = e.id
	}
	if msg.err != nil {
		e.failure = newFailure(actionCreate, msg.err, canceled, msg.act)
		m.fixSelection()
		return nil
	}
	if msg.res.Identity != "" {
		e.identity = msg.res.Identity
	}
	if msg.res.Target != "" {
		e.target = msg.res.Target
	}
	m.fixSelection()
	if !canceled && m.mayCede(e) {
		cmd := m.startOpen(e, false, false)
		e.warnings = msg.res.Warnings
		return cmd
	}
	e.warnings = msg.res.Warnings
	return nil
}

// failedCreate dice si e es una creación fallida que, con certeza, no quedó
// en el catálogo.
func failedCreate(e *entry) bool {
	return e != nil && e.pending != nil && !e.pending.unknown && e.action == nil && e.failure != nil
}

// regState es lo que se sabe del registro de una creación que falló.
type regState int

const (
	regNo regState = iota
	regYes
	regUnknown
)

// reform vuelve al formulario con los datos de la creación fallida.
func (m *model) reform(e *entry) tea.Cmd {
	return m.openForm(&form{kind: formWorkspace, want: e.pending.values, named: e.pending.named,
		styled: e.pending.styled, seeded: e.pending.seeded, retry: e.id})
}

// dismiss quita de la lista una creación fallida; queda elegido otro.
func (m *model) dismiss(e *entry) {
	delete(m.entries, e.id)
	m.empty = len(m.entries) == 0
	m.fixSelection()
}
