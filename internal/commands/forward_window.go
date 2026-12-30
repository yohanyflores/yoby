package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/terminal"
)

// chooseTerminal elige la terminal del host con la que yoby abre ventanas,
// según local.toml y lo instalado.
func chooseTerminal(localCfg config.LocalConfig, deps openDeps) (terminal.Choice, error) {
	installed := deps.detectTerminals()
	choice, err := terminal.Choose(localCfg.Terminal, terminal.Installed{
		KittyPath:   installed.KittyPath,
		GhosttyPath: installed.GhosttyPath,
	})
	if err == nil {
		return choice, nil
	}
	var nf *terminal.NotFoundError
	if errors.As(err, &nf) {
		return terminal.Choice{}, WrapError(CategoryGeneral, "terminal.not_found", err.Error(), err)
	}
	var nc *terminal.NotConfiguredError
	if errors.As(err, &nc) {
		return terminal.Choice{}, WrapError(CategoryGeneral, "terminal.not_configured", err.Error(), err)
	}
	return terminal.Choice{}, WrapError(CategoryGeneral, "terminal.error", err.Error(), err)
}

// Dónde quedó el reenvío de `forward --window` (ADR-0043).
const (
	ForwardInTab    = "tab"
	ForwardInWindow = "window"
)

// ForwardWindowResult es el resultado de `yoby forward --window`: el reenvío
// corre en un panel de la pestaña de reenvíos de la ventana del workspace
// (kitty) o en una ventana aparte (ghostty).
type ForwardWindowResult struct {
	Workspace string   `json:"workspace"`
	Ports     []string `json:"ports"`
	Terminal  string   `json:"terminal"`
	Place     string   `json:"place"`
	// Live son los pedidos que ya se reenviaban: no se lanzan otra vez.
	// Ports son los que se lanzaron; vacía si todos se reenviaban.
	Live []LiveForward `json:"live,omitempty"`
	// Focused dice que, con todos ya reenviados, se enfocó su panel.
	Focused bool `json:"focused,omitempty"`
}

// Text devuelve la representación legible del resultado.
func (r ForwardWindowResult) Text() string {
	where, closing := "un panel de la pestaña de reenvíos de la ventana de "+r.Workspace, "su panel"
	if r.Place == ForwardInWindow {
		where, closing = "una ventana aparte de "+r.Terminal+" ("+r.Workspace+")", "la ventana"
	}
	var live string
	if len(r.Live) > 0 {
		addrs := make([]string, len(r.Live))
		for i, l := range r.Live {
			addrs[i] = fmt.Sprintf("%s → 127.0.0.1:%d", interaction.PortLabel(l.Service, l.Port), l.Local)
		}
		live = strings.Join(addrs, ", ")
	}
	switch {
	case len(r.Ports) == 0 && r.Focused:
		return fmt.Sprintf("Ya se reenvía (%s): enfocado su panel en la ventana de %s.", live, r.Workspace)
	case len(r.Ports) == 0:
		return fmt.Sprintf("Ya se reenvía (%s).", live)
	}
	text := fmt.Sprintf("Reenvío de %s en %s: se vuelve a levantar si se cae, y termina al cerrar %s.",
		strings.Join(r.Ports, ", "), where, closing)
	if live != "" {
		text += fmt.Sprintf(" Ya se reenviaba: %s.", live)
	}
	return text
}

// ForwardWindow abre en una ventana nueva de la terminal configurada el
// reenvío de opts.Ports y termina en cuanto la lanza. Los puertos, el
// workspace, la terminal y el binario de yoby se resuelven antes de lanzar;
// el estado del contenedor lo comprueba el reenvío, dentro de la ventana.
func ForwardWindow(ctx context.Context, opts ForwardOptions) (ForwardWindowResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ForwardWindowResult, error) {
		return forwardWindowAt(ctx, catalogDir, localFile, opts, defaultForwardDeps())
	})
}

func forwardWindowAt(ctx context.Context, catalogDir, localFile string, opts ForwardOptions, deps forwardDeps) (ForwardWindowResult, error) {
	specs, err := ParseForwardPorts(opts.Ports)
	if err != nil {
		return ForwardWindowResult{}, err
	}
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return ForwardWindowResult{}, err
	}
	cat, wsID, _, localCfg, err := resolveTransferTargetLocal(catalogDir, localFile, name)
	if err != nil {
		return ForwardWindowResult{}, err
	}
	// Como forward: sin un local, el configurado. Así se compara con el
	// reenvío vivo lo mismo que se pediría.
	applyConfiguredLocals(cat, wsID, specs)
	choice, err := chooseTerminal(localCfg, deps.open)
	if err != nil {
		return ForwardWindowResult{}, err
	}
	yobyExec, err := deps.open.executable()
	if err != nil {
		return ForwardWindowResult{}, WrapError(CategoryGeneral, "terminal.launch_failed",
			fmt.Sprintf("no se pudo determinar la ruta del ejecutable yoby: %v", err), err)
	}
	// Lo que ya se reenvía no se lanza otra vez (tomaría otro puerto local
	// y pisaría su registro): se lanza solo lo nuevo, y si no hay nada
	// nuevo, se enfoca el panel del primero (ADR-0044, ADR-0045).
	records := deps.liveForwards(wsID.String(), specs[0].Service)
	var ports []string
	var live []LiveForward
	for i, s := range specs {
		r, ok := records[s.Port]
		if !ok {
			ports = append(ports, opts.Ports[i])
			continue
		}
		if s.LocalGiven && s.Local != r.Local {
			return ForwardWindowResult{}, alreadyForwarded(wsID, s.Service, s.Port, r.Local)
		}
		live = append(live, LiveForward{Service: r.Service, Port: r.Port, Local: r.Local, PID: r.PID, State: r.State})
	}
	res := ForwardWindowResult{Workspace: wsID.String(), Ports: ports, Terminal: string(choice.Name), Place: ForwardInWindow, Live: live}
	if len(ports) == 0 {
		res.Place = ""
		if choice.Name == config.TerminalKitty {
			if socket, ok := deps.findKittySocket(terminal.KittySocketDir(deps.getenv("XDG_RUNTIME_DIR")), wsID.String()); ok {
				focus := terminal.PlanFocusForwardTab(choice, socket, []string{interaction.PortLabel(live[0].Service, live[0].Port)})
				if deps.open.hostApplier.Apply(ctx, focus) == nil {
					res.Place, res.Focused = ForwardInTab, true
				}
			}
		}
		return res, nil
	}
	// ghostty no tiene control remoto: una ventana aparte. kitty, un panel de
	// la pestaña de reenvíos de la ventana del workspace, que tiene que estar
	// abierta con su socket (ADR-0045).
	p := terminal.PlanForwardLaunch(choice, wsID, ports, yobyExec, opts.OpenBrowser)
	if choice.Name == config.TerminalKitty {
		socket, ok := deps.findKittySocket(terminal.KittySocketDir(deps.getenv("XDG_RUNTIME_DIR")), wsID.String())
		if !ok {
			return ForwardWindowResult{}, NewError(CategoryGeneral, "forward.no_window", fmt.Sprintf(
				"la ventana de %s no está abierta, o se abrió con una versión anterior de yoby: ábrela con `yoby open %s` (si está abierta, ciérrala antes) y vuelve a reenviar", wsID, wsID))
		}
		p, res.Place = terminal.PlanForwardTab(choice, socket, wsID, ports, yobyExec, opts.OpenBrowser), ForwardInTab
	}
	if err := deps.open.hostApplier.Apply(ctx, p); err != nil {
		return ForwardWindowResult{}, WrapError(CategoryGeneral, "terminal.launch_failed", formatWorkspaceApplyError(err), err)
	}
	return res, nil
}

// ForwardRetryDelay es la espera de `forward --keep` antes de volver a
// levantar un reenvío que se cayó.
const ForwardRetryDelay = 5 * time.Second

// terminateContext cancela ctx con SIGTERM (`forward --stop`) o SIGHUP
// (cerrar la terminal), para que forward termine limpio, deteniendo sus
// puentes, en vez de morir de golpe.
func terminateContext(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	sigs := make(chan os.Signal, 1)
	watched := []os.Signal{syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		watched = append(watched, syscall.SIGHUP)
	}
	signal.Notify(sigs, watched...)
	done := make(chan struct{})
	go func() {
		select {
		case <-sigs:
			cancel()
		case <-done:
		}
	}()
	return ctx, func() {
		signal.Stop(sigs)
		close(done)
		cancel()
	}
}

// ForwardKeep es `forward --keep`: el reenvío de la pestaña o la ventana de
// `--window`, que se vuelve a levantar solo (ADR-0043). Si Forward termina
// con error, onRetry lo recibe y, tras ForwardRetryDelay, vuelve a empezar
// con los puertos locales que tuvo la primera vez que quedó listo; mientras
// espera, sus registros dicen que reintenta (ADR-0044). Un error de uso o un
// workspace que no existe no se repiten. Con opts.OpenBrowser abre el
// navegador la primera vez que queda listo. Ctrl+C, cerrar la terminal
// (SIGHUP) o `forward --stop` (SIGTERM) lo terminan con nil, limpiando los
// puentes.
func ForwardKeep(ctx context.Context, opts ForwardOptions, onReady func(ForwardResult), onEvent func(ForwardEvent), onRetry func(error, time.Duration)) error {
	ctx, stop := terminateContext(ctx)
	defer stop()
	deps := defaultForwardDeps()
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return err
	}
	return forwardKeep(ctx, opts, Forward, time.After, keepHooks{
		records: recordsHook{dir: deps.recordsDir(), ws: name, pid: deps.pid},
		openURL: deps.openURL,
	}, onReady, onEvent, onRetry)
}

type forwardRun func(context.Context, ForwardOptions, func(ForwardResult), func(ForwardEvent)) error

// keepHooks son los efectos de forwardKeep fuera del reenvío.
type keepHooks struct {
	records interface {
		retrying(ports []ForwardedPort)
		remove(ports []ForwardedPort)
	}
	openURL func(ctx context.Context, url string) error
}

// recordsHook marca y borra los registros de reenvíos vivos.
type recordsHook struct {
	dir, ws string
	pid     int
}

func (h recordsHook) retrying(ports []ForwardedPort) {
	for _, p := range ports {
		_ = local.WriteForwardRecord(h.dir, h.ws, local.ForwardRecord{Service: p.Service, Port: p.Port, Local: p.Local, PID: h.pid, State: local.ForwardRetrying})
	}
}

func (h recordsHook) remove(ports []ForwardedPort) {
	for _, p := range ports {
		local.RemoveForwardRecord(h.dir, h.ws, p.Service, p.Port, h.pid)
	}
}

// LocalURL es la dirección del puerto local reenviado.
func LocalURL(local uint16) string { return fmt.Sprintf("http://127.0.0.1:%d", local) }

func forwardKeep(ctx context.Context, opts ForwardOptions, run forwardRun, after func(time.Duration) <-chan time.Time,
	hooks keepHooks, onReady func(ForwardResult), onEvent func(ForwardEvent), onRetry func(error, time.Duration)) error {
	ports := slices.Clone(opts.Ports)
	var last []ForwardedPort
	opened := !opts.OpenBrowser
	defer func() {
		if hooks.records != nil {
			hooks.records.remove(last)
		}
	}()
	for {
		ready := func(r ForwardResult) {
			// Los mismos puertos locales al volver: lo que estaba conectado
			// sigue en la misma dirección.
			fixed := make([]string, len(r.Ports))
			for i, p := range r.Ports {
				fixed[i] = fmt.Sprintf("%s:%d", interaction.PortLabel(p.Service, p.Port), p.Local)
			}
			ports, last = fixed, r.Ports
			onReady(r)
			if !opened && len(r.Ports) > 0 && hooks.openURL != nil {
				opened = true
				if err := hooks.openURL(ctx, LocalURL(r.Ports[0].Local)); err != nil && onEvent != nil {
					onEvent(ForwardEvent{Code: "forward.open_failed", Port: r.Ports[0].Port, Message: "no se pudo abrir el navegador: " + err.Error()})
				}
			}
		}
		err := run(ctx, ForwardOptions{Workspace: opts.Workspace, Ports: ports}, ready, onEvent)
		if err == nil || ctx.Err() != nil {
			return nil
		}
		var e *Error
		if errors.As(err, &e) && (e.Category == CategoryUsage || e.Code == "workspace.not_found" || e.Code == "forward.invalid_port") {
			return err
		}
		if hooks.records != nil {
			hooks.records.retrying(last)
		}
		onRetry(err, ForwardRetryDelay)
		select {
		case <-ctx.Done():
			return nil
		case <-after(ForwardRetryDelay):
		}
	}
}
