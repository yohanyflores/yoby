package commands

import (
	"context"
	"fmt"
	"os"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Ciclo de vida de un workspace: apagarlo, listarlos y borrarlo (ADR-0033).
// Aquí, lo que comparten; `stop` y `list` completos, y `delete` aparte.

// Estados del contenedor de un workspace.
const (
	WorkspaceRunning    = "running"
	WorkspaceStopped    = "stopped"
	WorkspaceNotCreated = "not_created"
	// WorkspaceForeign: el contenedor que hay es de otra raíz de yoby.
	WorkspaceForeign = "foreign"
	// WorkspaceUnknown: no se pudo consultar el target.
	WorkspaceUnknown = "unknown"
	// WorkspaceUnchecked: no se consultó el target (`workspace list
	// --no-state`).
	WorkspaceUnchecked = "unchecked"
)

var stateText = map[string]string{
	WorkspaceRunning:    "en marcha",
	WorkspaceStopped:    "apagado",
	WorkspaceNotCreated: "sin contenedor",
	WorkspaceForeign:    "de otra raíz",
	WorkspaceUnknown:    "desconocido",
	WorkspaceUnchecked:  "sin consultar",
}

// lifecycleDeps son los bordes de los tres comandos, para probarlos sin
// terminal ni conexiones.
type lifecycleDeps struct {
	open openDeps
	// connect se conecta con el target del workspace (connectAnyTarget).
	connect     func(ctx context.Context, resolved target.Resolved, t localTarget) (targetPort, target.Resolved, error)
	interactive func() bool
	// ask pregunta y devuelve la línea tal cual; el fin de la entrada es un
	// error, aunque haya llegado parte de la respuesta.
	ask func(prompt string) (string, error)
}

func defaultLifecycleDeps() lifecycleDeps {
	return lifecycleDeps{
		open:        defaultOpenDeps(),
		connect:     connectAnyTarget,
		interactive: clipboard.InteractiveTerminal,
		ask: func(prompt string) (string, error) {
			return clipboard.TerminalAsk(os.Stdin, os.Stderr, prompt)
		},
	}
}

// withDefaultPaths corre fn con las rutas XDG por defecto.
func withDefaultPaths[R any](fn func(catalogDir, localFile string) (R, error)) (R, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		var none R
		return none, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return fn(paths.CatalogDir, paths.LocalFile)
}

// connectedWorkspace es un workspace con su target conectado y su exclusión
// tomada.
type connectedWorkspace struct {
	port    targetPort
	id      catalog.ID
	root    string
	dir     string
	project string
	deps    openDeps
}

// connectWorkspace se conecta con el target, comprueba Docker y toma la
// exclusión del workspace. close las suelta.
func connectWorkspace(ctx context.Context, deps lifecycleDeps, wsID catalog.ID, resolved target.Resolved) (_ connectedWorkspace, close func(), err error) {
	port, resolved, err := deps.connect(ctx, resolved, deps.open.localTarget())
	if err != nil {
		return connectedWorkspace{}, nil, err
	}
	defer func() {
		if err != nil {
			_ = port.Close()
		}
	}()
	if err := port.DockerCheck(ctx); err != nil {
		return connectedWorkspace{}, nil, mapContainerLookupError(err)
	}
	c := connectedWorkspace{port: port, id: wsID, root: resolved.RootDir, dir: resolved.WorkspaceDir(wsID),
		project: workspace.ComposeProjectName(port.Info().UID, wsID), deps: deps.open}
	c.deps.target = port
	release, err := port.LockWorkspace(c.project)
	if err != nil {
		return connectedWorkspace{}, nil, err
	}
	return c, func() {
		release()
		_ = port.Close()
	}, nil
}

// containers observa el contenedor del workspace; uno ajeno es un error.
func (c connectedWorkspace) containers(ctx context.Context) ([]local.ContainerInfo, error) {
	return observeWorkspaceContainers(ctx, c.deps, c.project, c.dir, c.id)
}

// stopPlan detiene los contenedores que están en marcha.
func stopPlan(containers []local.ContainerInfo) plan.Plan {
	var p plan.Plan
	for _, info := range containers {
		if info.Running {
			p.Add(plan.ContainerStopStep{Container: info.ID})
		}
	}
	return p
}

func containerState(containers []local.ContainerInfo) string {
	current := pickCurrentContainer(containers)
	switch {
	case current == nil:
		return WorkspaceNotCreated
	case current.Running:
		return WorkspaceRunning
	}
	return WorkspaceStopped
}

// WorkspaceStopOptions son los parámetros de `yoby workspace stop <ws>`.
type WorkspaceStopOptions struct {
	Workspace string
}

// WorkspaceStopResult es el resultado de `yoby workspace stop`.
type WorkspaceStopResult struct {
	Workspace string `json:"workspace"`
	Target    string `json:"target"`
	// Previous es el estado que tenía: running, stopped o not_created.
	Previous string `json:"previous"`
	// Stopped dice si este comando lo apagó.
	Stopped bool `json:"stopped"`
}

func (r WorkspaceStopResult) Text() string {
	switch r.Previous {
	case WorkspaceNotCreated:
		return fmt.Sprintf("El workspace %s no tiene contenedor en %s: no había nada que apagar.", r.Workspace, r.Target)
	case WorkspaceStopped:
		return fmt.Sprintf("El workspace %s ya estaba apagado en %s.", r.Workspace, r.Target)
	}
	return fmt.Sprintf("Workspace %s apagado en %s. Se cerraron sus sesiones y los procesos que tenía.\n`yoby open %s` lo vuelve a arrancar.",
		r.Workspace, r.Target, r.Workspace)
}

// WorkspaceStop detiene el contenedor del workspace sin eliminarlo ni tocar sus
// datos.
func WorkspaceStop(ctx context.Context, opts WorkspaceStopOptions) (WorkspaceStopResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (WorkspaceStopResult, error) {
		return workspaceStopAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func workspaceStopAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceStopOptions, deps lifecycleDeps) (_ WorkspaceStopResult, err error) {
	defer func() { err = preferTransport(err) }()
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return WorkspaceStopResult{}, err
	}
	c, closeAll, err := connectWorkspace(ctx, deps, wsID, resolved)
	if err != nil {
		return WorkspaceStopResult{}, err
	}
	defer closeAll()
	containers, err := c.containers(ctx)
	if err != nil {
		return WorkspaceStopResult{}, err
	}
	res := WorkspaceStopResult{Workspace: wsID.String(), Target: cat.Workspaces()[wsID].Target().String(), Previous: containerState(containers)}
	if res.Previous != WorkspaceRunning {
		return res, nil
	}
	if err := c.port.Apply(ctx, stopPlan(containers)); err != nil {
		return WorkspaceStopResult{}, WrapError(CategoryGeneral, "workspace.stop_failed",
			fmt.Sprintf("no se pudo apagar el workspace %s: %s", wsID, formatWorkspaceApplyError(err)), err)
	}
	res.Stopped = true
	return res, nil
}
