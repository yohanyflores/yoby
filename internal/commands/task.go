package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Tareas de mise en tabs de la sesión de zellij del workspace (ADR-0047).

// TaskListOptions son los argumentos de `yoby task list`.
type TaskListOptions struct {
	Workspace string
}

// TaskListItem es una tarea con su último resultado en el contenedor actual.
type TaskListItem struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Last        *workspace.TaskResult `json:"last"`
}

// TaskListResult son las tareas que ve el workspace.
type TaskListResult struct {
	Workspace string         `json:"workspace"`
	Tasks     []TaskListItem `json:"tasks"`
}

func (r TaskListResult) Text() string {
	if len(r.Tasks) == 0 {
		return fmt.Sprintf("%s no tiene tareas de mise.", r.Workspace)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Tareas de %s:", r.Workspace)
	for _, t := range r.Tasks {
		b.WriteString("\n  " + t.Name)
		if t.Description != "" {
			b.WriteString(" — " + t.Description)
		}
		if t.Last != nil {
			b.WriteString(" · " + describeTaskResult(*t.Last))
		}
	}
	return b.String()
}

func describeTaskResult(r workspace.TaskResult) string {
	when := r.Start.Local().Format("2006-01-02 15:04")
	switch r.State {
	case workspace.TaskRunning:
		return "corriendo desde " + when
	case workspace.TaskFinished:
		return fmt.Sprintf("terminó con %d en %s (%s)", *r.Code, (time.Duration(*r.Seconds) * time.Second).String(), when)
	default:
		return "interrumpida (" + when + ")"
	}
}

// TaskList lista las tareas de mise del workspace.
func TaskList(ctx context.Context, opts TaskListOptions) (TaskListResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return TaskListResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return taskListAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

func taskListAt(ctx context.Context, catalogDir, localFile string, opts TaskListOptions, deps openDeps) (_ TaskListResult, err error) {
	defer func() { err = preferTransport(err) }()
	// Solo lee: no toma el candado del workspace.
	s, dir, err := openTaskSession(ctx, catalogDir, localFile, opts.Workspace, deps, false)
	if err != nil {
		return TaskListResult{}, err
	}
	defer s.Close()
	res := TaskListResult{Workspace: s.wsID.String(), Tasks: []TaskListItem{}}
	tasks, err := listWorkspaceTasks(ctx, s, dir)
	if err != nil {
		return res, err
	}
	records, err := readTaskRecords(ctx, s)
	if err != nil {
		return res, err
	}
	for _, t := range tasks {
		item := TaskListItem{Name: t.Name, Description: t.Description}
		if r, ok := records[t.Name]; ok {
			item.Last = &r
		}
		res.Tasks = append(res.Tasks, item)
	}
	return res, nil
}

// TaskRunOptions son los argumentos de `yoby task run`.
type TaskRunOptions struct {
	Workspace string
	Task      string
}

// TaskRunResult dice qué hizo `task run`: abrir el tab de la tarea, enfocarlo
// porque ya corría, o reemplazar el tab de una ejecución terminada.
type TaskRunResult struct {
	Workspace string `json:"workspace"`
	Task      string `json:"task"`
	Action    string `json:"action"`
	Tab       string `json:"tab"`
}

func (r TaskRunResult) Text() string {
	switch r.Action {
	case workspace.TaskFocus:
		return fmt.Sprintf("%s ya corre en %s: tab enfocado.", r.Task, r.Tab)
	default:
		return fmt.Sprintf("%s corre en el tab %s de %s.", r.Task, r.Tab, r.Workspace)
	}
}

// TaskRun corre una tarea en un tab de la sesión del workspace.
func TaskRun(ctx context.Context, opts TaskRunOptions) (TaskRunResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return TaskRunResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return taskRunAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

func taskRunAt(ctx context.Context, catalogDir, localFile string, opts TaskRunOptions, deps openDeps) (_ TaskRunResult, err error) {
	defer func() { err = preferTransport(err) }()
	// El candado, mientras decide y hasta que el tab existe; no espera a la
	// tarea.
	s, dir, err := openTaskSession(ctx, catalogDir, localFile, opts.Workspace, deps, true)
	if err != nil {
		return TaskRunResult{}, err
	}
	defer s.Close()
	res := TaskRunResult{Workspace: s.wsID.String(), Task: opts.Task, Tab: workspace.TaskTabName(opts.Task)}

	tasks, err := listWorkspaceTasks(ctx, s, dir)
	if err != nil {
		return res, err
	}
	known := false
	for _, t := range tasks {
		known = known || t.Name == opts.Task
	}
	if !known {
		return res, NewError(CategoryGeneral, "task.not_found", fmt.Sprintf(
			"%s no ve ninguna tarea %q; mira las que hay con `yoby task list %s`", s.wsID, opts.Task, s.wsID))
	}

	// Sin un cliente, zellij pierde la acción en silencio (spike).
	out, err := sessionAction(ctx, s, "list-clients")
	if t := findTransport(err); t != nil {
		return res, t
	}
	if err != nil || len(workspace.SessionFocusedPanes(out)) == 0 {
		return res, NewError(CategoryGeneral, "task.no_session", fmt.Sprintf(
			"nadie está conectado a la sesión de %s; abre su ventana con `yoby open %s`", s.wsID, s.wsID))
	}

	records, err := readTaskRecords(ctx, s)
	if err != nil {
		return res, err
	}
	in := workspace.TaskRunInput{Task: opts.Task}
	if r, ok := records[opts.Task]; ok {
		in.Result = &r
	}
	if in.Instance, err = sessionInstance(ctx, s); err != nil {
		return res, err
	}
	if in.Panes, err = taskSessionPanes(ctx, s); err != nil {
		return res, err
	}
	decision := workspace.DecideTaskRun(in)
	if decision.Action == workspace.TaskTabInUse {
		return res, NewError(CategoryGeneral, "task.tab_in_use", fmt.Sprintf(
			"el tab de %s en %s no es solo el de su última ejecución (tiene otros paneles o es de otra sesión); ciérralo a mano y vuelve a intentarlo",
			opts.Task, s.wsID))
	}
	res.Action = decision.Action
	p := workspace.PlanTaskRun(s.wsID, s.ownZellijConfig, s.container.ID, opts.Task, dir, decision)
	if err := s.port.Apply(ctx, p); err != nil {
		if t := findTransport(err); t != nil {
			return res, t
		}
		return res, WrapError(CategoryGeneral, "task.run_failed", fmt.Sprintf("no se pudo abrir el tab de %s en %s: %v", opts.Task, s.wsID, err), err)
	}
	if decision.Action == workspace.TaskFocus {
		return res, nil
	}
	// El tab existe antes de soltar el candado.
	panes, err := taskSessionPanes(ctx, s)
	if err != nil {
		return res, err
	}
	for _, pane := range panes {
		if pane.TabName == res.Tab && !pane.IsPlugin {
			return res, nil
		}
	}
	return res, NewError(CategoryGeneral, "task.run_failed", fmt.Sprintf(
		"zellij no abrió el tab de %s en %s; vuelve a intentarlo con la ventana del workspace abierta", opts.Task, s.wsID))
}

// openTaskSession se conecta con el workspace en marcha, con o sin su
// candado, y devuelve la carpeta en que corren las tareas: el repositorio
// principal, o /workspace/repositories sin repositorios.
func openTaskSession(ctx context.Context, catalogDir, localFile, name string, deps openDeps, lock bool) (*transferSession, string, error) {
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return nil, "", err
	}
	s, err := connectTransferSession(ctx, deps, cat, wsID, resolved)
	if err != nil {
		return nil, "", err
	}
	if err := s.prepareWith(ctx, deps, false, lock); err != nil {
		s.Close()
		return nil, "", err
	}
	return s, taskWorkDir(cat, wsID), nil
}

func taskWorkDir(cat catalog.Catalog, wsID catalog.ID) string {
	ws := cat.Workspaces()[wsID]
	return workspace.ContainerWorkDir(cat.Projects()[ws.Project()])
}

// listWorkspaceTasks corre `mise tasks ls --json` en el contenedor, en la
// carpeta de las tareas: lo que ven las capas del perfil, el proyecto y el
// workspace, sin las de los repositorios, que mise ignora.
func listWorkspaceTasks(ctx context.Context, s *transferSession, dir string) ([]workspace.Task, error) {
	out, err := s.port.DockerExec(ctx, s.container.ID, workspace.ContainerRemoteUser, dir, nil, "mise", "tasks", "ls", "--json")
	if t := findTransport(err); t != nil {
		return nil, t
	}
	if err != nil {
		return nil, s.hidePassword(WrapError(CategoryGeneral, "task.list_failed", fmt.Sprintf("mise no pudo listar las tareas de %s: %v", s.wsID, err), err))
	}
	tasks, err := workspace.ParseMiseTasks(out)
	if err != nil {
		return nil, s.hidePassword(WrapError(CategoryGeneral, "task.list_failed", err.Error(), err))
	}
	return tasks, nil
}

// hidePassword oculta la contraseña de los servicios en un error que cita a un
// programa del contenedor, que la tiene en su entorno. Si no se puede leer, no
// se sabe qué ocultar: el error queda sin la cita.
func (s *transferSession) hidePassword(err error) error {
	secret, readErr := readServicesSecret(s.port, s.wsDir, s.wsID)
	if readErr == nil && secret.Zero() && s.services {
		// Su archivo se perdió, y la capa de mise puede tenerla todavía.
		readErr = errors.New("falta su archivo; `yoby open` lo vuelve a crear")
	}
	if readErr != nil {
		if t := findTransport(readErr); t != nil {
			return t
		}
		if e, ok := AsError(err); ok {
			return NewError(e.Category, e.Code, fmt.Sprintf("falló un programa en %s, y su mensaje no se muestra porque no se pudo leer la contraseña de sus servicios: %v", s.wsID, readErr))
		}
		return err
	}
	return hidePassword(err, secret)
}

// readTaskRecords lee el último resultado de cada tarea en el contenedor.
func readTaskRecords(ctx context.Context, s *transferSession) (map[string]workspace.TaskResult, error) {
	out, err := s.port.DockerExec(ctx, s.container.ID, workspace.ContainerRemoteUser, "", nil,
		"sh", "-c", workspace.TaskRecordsScript, "sh", workspace.TaskStateDir)
	if t := findTransport(err); t != nil {
		return nil, t
	}
	if err != nil {
		return nil, WrapError(CategoryGeneral, "task.list_failed", fmt.Sprintf("no se pudo leer el registro de tareas de %s: %v", s.wsID, err), err)
	}
	return workspace.ParseTaskRecords(out), nil
}

// sessionInstance es la instancia viva de la sesión del workspace, o "" si
// no se pudo saber.
func sessionInstance(ctx context.Context, s *transferSession) (string, error) {
	out, err := s.port.DockerExec(ctx, s.container.ID, workspace.ContainerRemoteUser, "", nil,
		"sh", "-c", workspace.SessionInstanceScript, "sh", s.wsID.String())
	if t := findTransport(err); t != nil {
		return "", t
	}
	if err != nil {
		return "", nil
	}
	return workspace.ParseSessionInstance(out), nil
}

// taskSessionPanes son los paneles de la sesión. Un corte es un error; una
// salida ilegible, también, porque sin ella no se puede decidir.
func taskSessionPanes(ctx context.Context, s *transferSession) ([]workspace.SessionPane, error) {
	out, err := sessionAction(ctx, s, "list-panes", "-a", "-j")
	if t := findTransport(err); t != nil {
		return nil, t
	}
	if err != nil {
		return nil, WrapError(CategoryGeneral, "task.run_failed", fmt.Sprintf("no se pudieron listar los paneles de %s: %v", s.wsID, err), err)
	}
	panes, err := workspace.ParseSessionPanes(out)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "task.run_failed", err.Error(), err)
	}
	return panes, nil
}
