package tui

import (
	"context"
	"errors"
	"fmt"
	"io"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// editMiseDoneMsg es el resultado de editar la configuración de mise de un
// proyecto, o del perfil con project vacío.
type editMiseDoneMsg struct {
	project string
	// ports dice que se editó ports.toml del proyecto (ADR-0044).
	ports bool
	res   commands.MiseEditResult
	err   error
}

// miseFileName es el archivo que se edita.
func miseFileName(project string) string {
	if project == "" {
		return "profile/config.toml"
	}
	return "projects/" + project + "/mise.toml"
}

// startEditMise cede la terminal a `edit-mise`: el editor y la pregunta tras
// un error usan la terminal real (design.md, decisión 6).
func (m *model) startEditMise(project string) tea.Cmd {
	if m.miseRunning(miseKey(project)) {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	cr := &cededRun{intro: fmt.Sprintf("yoby: editando %s; al cerrar el editor se valida y se guarda.\n", miseFileName(project)),
		ceding: m.ceding, cancel: cancel}
	var res commands.MiseEditResult
	var err error
	cmds := m.cmds
	cr.run = func(io.Writer) {
		if project == "" {
			res, err = cmds.ProfileEditMise(ctx)
		} else {
			res, err = cmds.ProjectEditMise(ctx, project)
		}
	}
	exec := m.execRun
	if exec == nil {
		exec = tea.Exec
	}
	return exec(cr, func(execErr error) tea.Msg {
		cancel()
		// Si no se pudo ceder la terminal, el comando no corrió: no hay
		// resultado que contar.
		if err == nil && (execErr != nil || res.Status == "") {
			err = execErr
			if err == nil {
				err = errors.New("no se pudo ceder la terminal al editor")
			}
		}
		return editMiseDoneMsg{project: project, res: res, err: err}
	})
}

// startEditPorts cede la terminal a `project edit-ports`, como
// startEditMise.
func (m *model) startEditPorts(project string) tea.Cmd {
	if m.miseRunning(miseKey(project)) {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	file := "projects/" + project + "/ports.toml"
	cr := &cededRun{intro: fmt.Sprintf("yoby: editando %s; al cerrar el editor se valida y se guarda.\n", file),
		ceding: m.ceding, cancel: cancel}
	var res commands.PortsEditResult
	var err error
	cmds := m.cmds
	cr.run = func(io.Writer) { res, err = cmds.ProjectEditPorts(ctx, project) }
	exec := m.execRun
	if exec == nil {
		exec = tea.Exec
	}
	return exec(cr, func(execErr error) tea.Msg {
		cancel()
		if err == nil && (execErr != nil || res.Status == "") {
			err = execErr
			if err == nil {
				err = errors.New("no se pudo ceder la terminal al editor")
			}
		}
		return editMiseDoneMsg{project: project, ports: true, res: commands.MiseEditResult{Project: project, Path: res.Path, Status: res.Status}, err: err}
	})
}

// editMiseDone dice qué pasó y relee la ficha. El aviso es corto, porque
// la barra le da a lo sumo la mitad del ancho: lo importante, primero.
func (m *model) editMiseDone(msg editMiseDoneMsg) tea.Cmd {
	file, short, cli := miseFileName(msg.project), "config.toml del perfil", "yoby profile edit-mise"
	reload := m.reloadAdmin
	switch {
	case msg.ports:
		file, short, cli = "projects/"+msg.project+"/ports.toml", "ports.toml de "+msg.project, "yoby project edit-ports "+msg.project
	case msg.project == "":
		reload = m.loadProfile
	default:
		short, cli = "mise.toml de "+msg.project, "yoby project edit-mise "+msg.project
	}
	if msg.err != nil {
		f := newFailure("", msg.err, false, nil)
		m.showInfo("editar "+file, true, func(m *model) []string {
			return []string{"No se pudo editar " + file, commands.DisplayText(m.adminPrivate(f.message, f.code, f.catalog, cli))}
		})
		return reload()
	}
	// El resultado primero: el nombre puede ser largo y la barra lo corta.
	switch msg.res.Status {
	case commands.MiseEditSaved:
		m.notice = "guardado: " + short
		if msg.res.ToolsChanged {
			m.notice = "falta fijar: " + short
		}
	case commands.MiseEditDiscarded:
		m.notice = "descartado: " + short
	default:
		m.notice = "sin cambios: " + short
	}
	return reload()
}
