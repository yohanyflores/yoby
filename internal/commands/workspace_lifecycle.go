package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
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
	// git aplica, con el contexto del relevo, el Git de los worktrees; nil,
	// el ejecutor local (ADR-0046).
	git planApplier
}

// gitApplier es el ejecutor del Git de los worktrees.
func (d lifecycleDeps) gitApplier() planApplier {
	if d.git != nil {
		return d.git
	}
	return local.NewExecutor()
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
	// Services son los servicios que este comando apagó (ADR-0049).
	Services []string `json:"services,omitempty"`
	// WindowsClosed dice que se cerraron ventanas del workspace en este host:
	// la principal con su control y sus reenvíos, y las demás (ADR-0045).
	WindowsClosed bool `json:"windows_closed,omitempty"`
	// Warnings son los avisos de lo que no se pudo cerrar.
	Warnings []string `json:"warnings,omitempty"`
}

func (r WorkspaceStopResult) Text() string {
	var text string
	switch r.Previous {
	case WorkspaceNotCreated:
		text = fmt.Sprintf("El workspace %s no tiene contenedor en %s: no había nada que apagar.", r.Workspace, r.Target)
	case WorkspaceStopped:
		text = fmt.Sprintf("El workspace %s ya estaba apagado en %s.", r.Workspace, r.Target)
	default:
		text = fmt.Sprintf("Workspace %s apagado en %s. Se cerraron sus sesiones y los procesos que tenía.", r.Workspace, r.Target)
	}
	if len(r.Services) > 0 {
		text += fmt.Sprintf(" Servicios apagados: %s.", strings.Join(r.Services, ", "))
	}
	if r.WindowsClosed {
		text += " Se cerraron sus ventanas en este host."
	}
	for _, w := range r.Warnings {
		text += "\nAviso: " + w
	}
	if r.Previous == WorkspaceRunning {
		text += fmt.Sprintf("\n`yoby open %s` lo vuelve a arrancar.", r.Workspace)
	}
	return text
}

// kittyWindows es el binario de kitty y los sockets vivos de las ventanas de
// wsID en este host, del más reciente al más viejo; sin kitty, nada.
func kittyWindows(deps openDeps, wsID catalog.ID) (kitty string, sockets []string) {
	if deps.detectTerminals != nil {
		kitty = deps.detectTerminals().KittyPath
	}
	dir := terminal.KittySocketDir(runtimeDirOf(deps))
	if kitty == "" || dir == "" {
		return kitty, nil
	}
	list := local.KittySockets
	if deps.kittySockets != nil {
		list = deps.kittySockets
	}
	return kitty, list(dir, wsID.String())
}

// closeWorkspaceWindows cierra las ventanas de wsID en este host al apagarlo
// (ADR-0045): las de kitty por su socket, y con Hyprland, las demás de su
// clase. closed dice que había alguna; warning, lo que no se pudo cerrar.
func closeWorkspaceWindows(ctx context.Context, deps openDeps, wsID catalog.ID) (closed bool, warning string) {
	kitty, live := kittyWindows(deps, wsID)
	classWindows := local.KittyClassWindows
	if deps.kittyClassWindows != nil {
		classWindows = deps.kittyClassWindows
	}
	// Solo las instancias que conservan una ventana del workspace: si el
	// usuario la cerró y quedó otra suya, no hay nada que cerrar ahí.
	var sockets []string
	for _, s := range live {
		if ids, err := classWindows(ctx, kitty, s, terminal.WindowClass(wsID)); err == nil && len(ids) > 0 {
			sockets = append(sockets, s)
		}
	}
	var windows []terminal.Window
	var warnings []string
	if deps.windows != nil {
		// Sin Hyprland no hay ventanas que listar: solo las de kitty.
		found, err := deps.windows(ctx)
		if err != nil && !errors.Is(err, desktop.ErrUnavailable) {
			warnings = append(warnings, fmt.Sprintf("no se pudieron listar las ventanas del escritorio: %v", err))
		}
		windows = found
	}
	p, shared := terminal.PlanCloseWindows(wsID, kitty, sockets, windows)
	if shared > 0 {
		warnings = append(warnings, fmt.Sprintf("%d terminal(es) con ventanas de %s y otras quedaron abiertas: ciérralas a mano", shared, wsID))
	}
	if len(p.Steps) > 0 {
		if err := deps.hostApplier.Apply(ctx, p); err != nil {
			warnings = append(warnings, fmt.Sprintf("no se pudieron cerrar todas las ventanas: %v", err))
		} else {
			closed = true
		}
	}
	if len(warnings) > 0 {
		warning = fmt.Sprintf("ventanas de %s en este host: %s", wsID, strings.Join(warnings, "; "))
	}
	return closed, warning
}

// WorkspaceStop detiene el contenedor del workspace y los de sus servicios, sin
// eliminarlos ni tocar sus datos.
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
	services, err := c.servicesState(ctx)
	if err != nil {
		return WorkspaceStopResult{}, err
	}
	res := WorkspaceStopResult{Workspace: wsID.String(), Target: cat.Workspaces()[wsID].Target().String(), Previous: containerState(containers)}
	// Los servicios, también si el contenedor del workspace ya no corre: uno
	// pudo quedar encendido (ADR-0049).
	stop := stopPlan(containers)
	if err := settleTunnels(ctx, c.port, c.root, c.dir, wsID, containers); err != nil {
		return WorkspaceStopResult{}, err
	}
	stopServices, stopped := services.PlanStopServices(nil, nil)
	stop.Add(stopServices.Steps...)
	if len(stop.Steps) > 0 {
		if err := c.port.Apply(ctx, stop); err != nil {
			return WorkspaceStopResult{}, WrapError(CategoryGeneral, "workspace.stop_failed",
				fmt.Sprintf("no se pudo apagar el workspace %s: %s", wsID, formatWorkspaceApplyError(err)), err)
		}
	}
	res.Stopped, res.Services = res.Previous == WorkspaceRunning, stopped
	// Apagado, sus ventanas en este host se cierran: el control y los
	// reenvíos no tienen nada que hacer (ADR-0045). También si ya estaba
	// apagado, por las que quedaron abiertas.
	closed, warning := closeWorkspaceWindows(ctx, deps.open, wsID)
	res.WindowsClosed = closed
	if warning != "" {
		res.Warnings = append(res.Warnings, warning)
	}
	return res, nil
}
