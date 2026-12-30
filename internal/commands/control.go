package commands

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/terminal"
)

// Lo que hizo `yoby control --toggle` (ADR-0045).
const (
	// ControlFocused: enfocó el tab del control.
	ControlFocused = "focused"
	// ControlReturned: el control tenía el foco; volvió al tab anterior.
	ControlReturned = "returned"
	// ControlOpened: abrió el control en un tab nuevo.
	ControlOpened = "opened"
	// ControlElsewhere: el control vive en otra ventana; solo lo avisó.
	ControlElsewhere = "elsewhere"
)

// ControlToggleResult es el resultado de `yoby control --toggle`.
type ControlToggleResult struct {
	Workspace string `json:"workspace"`
	Action    string `json:"action"`
}

// Text describe lo que hizo el atajo.
func (r ControlToggleResult) Text() string {
	switch r.Action {
	case ControlFocused:
		return fmt.Sprintf("Control de %s enfocado.", r.Workspace)
	case ControlReturned:
		return fmt.Sprintf("De vuelta del control de %s.", r.Workspace)
	case ControlOpened:
		return fmt.Sprintf("Control de %s abierto en un tab nuevo.", r.Workspace)
	default:
		return controlElsewhereText(r.Workspace)
	}
}

func controlElsewhereText(ws string) string {
	return fmt.Sprintf("El control de %s está en otra ventana.", ws)
}

// controlDeps son las dependencias del atajo del control.
type controlDeps struct {
	getenv          func(string) string
	ppid            func() int
	detectTerminals func() local.InstalledTerminals
	liveSocket      func(path string) bool
	kittyTabs       func(ctx context.Context, binary, socket string) ([]terminal.KittyTabInfo, error)
	controlRunning  func(ws string) (bool, error)
	executable      func() (string, error)
	hostApplier     planApplier
	notify          func(ctx context.Context, summary, body string, critical bool) error
}

func defaultControlDeps() controlDeps {
	return controlDeps{
		getenv:          os.Getenv,
		ppid:            os.Getppid,
		detectTerminals: local.DetectTerminals,
		liveSocket:      local.LiveSocket,
		kittyTabs:       kittyTabsOf,
		controlRunning: func(ws string) (bool, error) {
			return local.ControlRunning(local.DefaultControlBase(os.Getuid()), os.Getuid(), ws)
		},
		executable:  os.Executable,
		hostApplier: local.NewExecutor(),
		notify:      clipboard.Notify,
	}
}

// ControlToggle es `yoby control --toggle`, el atajo del control (ADR-0045):
// en la ventana de kitty de yoby que lo lanzó, enfoca el control, vuelve al
// tab anterior si el control ya tenía el foco o, si la ventana no tiene
// control y el workspace no tiene otro vivo, lo abre en un tab nuevo. Si el
// control vive en otra ventana, lo avisa con una notificación. Un error
// también se notifica: el atajo corre sin terminal.
func ControlToggle(ctx context.Context) (ControlToggleResult, error) {
	return controlToggleWith(ctx, defaultControlDeps())
}

func controlToggleWith(ctx context.Context, deps controlDeps) (ControlToggleResult, error) {
	res, err := controlToggle(ctx, deps)
	if err != nil && deps.notify != nil {
		_ = deps.notify(ctx, withWorkspace("No se pudo alternar el control", deps.getenv("YOBY_WORKSPACE")), sentence(err.Error()), true)
	}
	return res, err
}

func controlToggle(ctx context.Context, deps controlDeps) (ControlToggleResult, error) {
	noWindow := func(why string) error {
		return NewError(CategoryGeneral, "control.no_window",
			"`yoby control --toggle` actúa sobre una ventana de kitty de yoby con control remoto: "+why)
	}
	raw := deps.getenv("YOBY_WORKSPACE")
	if raw == "" {
		return ControlToggleResult{}, noWindow("esta terminal no la abrió yoby")
	}
	wsID, err := catalog.ParseID(raw)
	if err != nil {
		return ControlToggleResult{}, noWindow(fmt.Sprintf("YOBY_WORKSPACE no es un workspace válido (%v)", err))
	}
	// El atajo corre en segundo plano, como hijo del kitty de la ventana:
	// su socket lleva el PID de ese proceso.
	socket := terminal.KittyWindowSocket(terminal.KittySocketDir(deps.getenv("XDG_RUNTIME_DIR")), wsID, deps.ppid())
	if socket == "" || !deps.liveSocket(socket) {
		return ControlToggleResult{}, noWindow("la ventana no tiene un socket que responda")
	}
	kitty := deps.detectTerminals().KittyPath
	if kitty == "" {
		return ControlToggleResult{}, noWindow("kitty no está instalado")
	}
	tabs, err := deps.kittyTabs(ctx, kitty, socket)
	if err != nil {
		return ControlToggleResult{}, noWindow(fmt.Sprintf("kitty no respondió (%v)", err))
	}
	choice := terminal.Choice{Name: "kitty", BinaryPath: kitty}
	res := ControlToggleResult{Workspace: wsID.String()}
	apply := func(p plan.Plan, action string) (ControlToggleResult, error) {
		if err := deps.hostApplier.Apply(ctx, p); err != nil {
			return ControlToggleResult{}, WrapError(CategoryGeneral, "control.toggle_failed", formatWorkspaceApplyError(err), err)
		}
		res.Action = action
		return res, nil
	}
	for _, t := range tabs {
		if t.Vars[terminal.TabVar] != terminal.TabControl {
			continue
		}
		if t.Active {
			return apply(terminal.PlanPreviousTab(choice, socket), ControlReturned)
		}
		return apply(terminal.PlanFocusControlTab(choice, socket), ControlFocused)
	}
	running, err := deps.controlRunning(wsID.String())
	if err != nil {
		return ControlToggleResult{}, WrapError(CategoryGeneral, "control.toggle_failed",
			fmt.Sprintf("no se pudo saber si %s ya tiene un control: %v", wsID, err), err)
	}
	if running {
		res.Action = ControlElsewhere
		if deps.notify != nil {
			_ = deps.notify(ctx, withWorkspace("Control", wsID.String()), controlElsewhereText(wsID.String()), false)
		}
		return res, nil
	}
	yoby, err := deps.executable()
	if err != nil {
		return ControlToggleResult{}, WrapError(CategoryGeneral, "control.toggle_failed",
			fmt.Sprintf("no se pudo determinar la ruta del ejecutable yoby: %v", err), err)
	}
	return apply(terminal.PlanControlTab(choice, socket, wsID, yoby), ControlOpened)
}

// ControlLease es el control tomado: el candado del workspace en el host,
// que se suelta con Release o al terminar el proceso (ADR-0045).
type ControlLease struct {
	Workspace string
	lock      interface{ Release() }
}

// Release suelta el candado del control.
func (l *ControlLease) Release() {
	if l != nil && l.lock != nil {
		l.lock.Release()
	}
}

// controlStartDeps son las comprobaciones de `yoby control <ws>`.
type controlStartDeps struct {
	getenv            func(string) string
	hasInteractiveTTY func() bool
	acquire           func(ws string) (interface{ Release() }, error)
}

func defaultControlStartDeps() controlStartDeps {
	return controlStartDeps{
		getenv:            os.Getenv,
		hasInteractiveTTY: local.HasInteractiveTerminal,
		acquire: func(ws string) (interface{ Release() }, error) {
			return local.AcquireControlLock(local.DefaultControlBase(os.Getuid()), os.Getuid(), ws)
		},
	}
}

// ControlStart hace las comprobaciones de `yoby control <ws>` y toma el
// candado del control: el workspace existe en el catálogo, la terminal es
// interactiva y de kitty, y el workspace no tiene otro control vivo en el
// host (ADR-0045).
func ControlStart(ctx context.Context, ws string) (*ControlLease, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return nil, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return controlStartAt(paths.CatalogDir, ws, defaultControlStartDeps())
}

func controlStartAt(catalogDir, ws string, deps controlStartDeps) (*ControlLease, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return nil, err
	}
	wsID, err := catalog.ParseID(ws)
	if err == nil {
		_, ok := cat.Workspaces()[wsID]
		if !ok {
			err = errors.New("no existe")
		}
	}
	if err != nil {
		return nil, unknownExperienceWorkspace(ws)
	}
	if !deps.hasInteractiveTTY() {
		return nil, NewError(CategoryGeneral, "terminal.required",
			"el control necesita una terminal interactiva en la entrada y la salida estándar")
	}
	// kitty deja KITTY_WINDOW_ID en cada ventana; ghostty y las demás, no.
	if deps.getenv("KITTY_WINDOW_ID") == "" {
		return nil, NewError(CategoryGeneral, "control.kitty_required",
			"el control corre en una ventana de kitty: ábrelo con `yoby open "+wsID.String()+"` en kitty")
	}
	lock, err := deps.acquire(wsID.String())
	if errors.Is(err, local.ErrControlRunning) {
		return nil, NewError(CategoryGeneral, "control.already_running",
			fmt.Sprintf("%s ya tiene un control vivo en este host; ctrl+alt+y lo enfoca desde su ventana", wsID))
	}
	if err != nil {
		return nil, WrapError(CategoryGeneral, "control.lock_failed", err.Error(), err)
	}
	return &ControlLease{Workspace: wsID.String(), lock: lock}, nil
}

// ControlAlive dice si ws tiene un control vivo en este host. Si no se puede
// saber, dice que no.
func ControlAlive(ws string) bool {
	running, err := local.ControlRunning(local.DefaultControlBase(os.Getuid()), os.Getuid(), ws)
	return err == nil && running
}

// ControlNotify muestra una notificación del escritorio del control de ws:
// lo que hizo con un puerto que apareció, que el usuario puede no ver si está
// en otro tab (ADR-0045). Sin notify-send, nada.
func ControlNotify(ctx context.Context, ws, body string, critical bool) error {
	return clipboard.Notify(ctx, "yoby · "+ws, body, critical)
}

// ControlTabColor pinta de rojo los tabs que abrió yoby en las ventanas de
// kitty de ws, o les devuelve su color: la señal de un túnel de producción
// (ADR-0050). Sin una ventana, nada.
func ControlTabColor(ctx context.Context, ws string, red bool) error {
	return controlTabColor(ctx, ws, red, defaultOpenDeps())
}

func controlTabColor(ctx context.Context, ws string, red bool, deps openDeps) error {
	wsID, err := catalog.ParseID(ws)
	if err != nil {
		return unknownExperienceWorkspace(ws)
	}
	kitty, sockets := kittyWindows(deps, wsID)
	if len(sockets) == 0 {
		return nil
	}
	return deps.hostApplier.Apply(ctx, terminal.PlanWorkspaceTabColor(kitty, sockets, red))
}
