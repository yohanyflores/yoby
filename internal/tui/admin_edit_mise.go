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
	// file es el archivo del proyecto que se editó; nil, el de mise.
	file *projectFile
	// warnings son lo que se guardó sin validar, o lo que yoby va a ignorar.
	warnings []string
	res      commands.MiseEditResult
	err      error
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

// projectFile es un archivo del proyecto con su propio comando de edición.
type projectFile struct {
	name, cli string
	edit      func(c Commands, ctx context.Context, project string) (commands.ProjectFileEditResult, error)
}

// Los puertos (ADR-0044), los servicios (ADR-0049) y los túneles (ADR-0050).
var (
	portsFile = &projectFile{name: "ports.toml", cli: "edit-ports",
		edit: func(c Commands, ctx context.Context, project string) (commands.ProjectFileEditResult, error) {
			res, err := c.ProjectEditPorts(ctx, project)
			return commands.ProjectFileEditResult{Project: res.Project, Path: res.Path, Status: res.Status}, err
		}}
	servicesFile = &projectFile{name: "services.yaml", cli: "edit-services",
		edit: func(c Commands, ctx context.Context, project string) (commands.ProjectFileEditResult, error) {
			return c.ProjectEditServices(ctx, project)
		}}
	tunnelsFile = &projectFile{name: "tunnels.toml", cli: "edit-tunnels",
		edit: func(c Commands, ctx context.Context, project string) (commands.ProjectFileEditResult, error) {
			return c.ProjectEditTunnels(ctx, project)
		}}
)

// startEditFile cede la terminal al comando que edita file, como
// startEditMise.
func (m *model) startEditFile(project string, file *projectFile) tea.Cmd {
	if m.miseRunning(miseKey(project)) {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	cr := &cededRun{intro: fmt.Sprintf("yoby: editando projects/%s/%s; al cerrar el editor se valida y se guarda.\n", project, file.name),
		ceding: m.ceding, cancel: cancel}
	var res commands.ProjectFileEditResult
	var err error
	cmds := m.cmds
	cr.run = func(io.Writer) { res, err = file.edit(cmds, ctx, project) }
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
		return editMiseDoneMsg{project: project, file: file, warnings: res.Warnings,
			res: commands.MiseEditResult{Project: project, Path: res.Path, Status: res.Status}, err: err}
	})
}

// editMiseDone dice qué pasó y relee la ficha. El aviso es corto, porque
// la barra le da a lo sumo la mitad del ancho: lo importante, primero.
func (m *model) editMiseDone(msg editMiseDoneMsg) tea.Cmd {
	file, short, cli := miseFileName(msg.project), "config.toml del perfil", "yoby profile edit-mise"
	reload := m.reloadAdmin
	switch {
	case msg.file != nil:
		file, short, cli = "projects/"+msg.project+"/"+msg.file.name, msg.file.name+" de "+msg.project, "yoby project "+msg.file.cli+" "+msg.project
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
	if len(msg.warnings) > 0 {
		m.showInfo("editar "+file, false, func(m *model) []string {
			out := []string{m.notice}
			for _, w := range msg.warnings {
				out = append(out, "Aviso: "+commands.DisplayText(m.adminPrivate(w, "", false, cli)))
			}
			return out
		})
	}
	return reload()
}
