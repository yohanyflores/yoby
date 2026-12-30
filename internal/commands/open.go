package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/icon"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// OpenOptions agrupa los parámetros de `yoby open <ws> [--here] [--recreate] [--new-window]`.
type OpenOptions struct {
	Workspace string
	Here      bool
	Recreate  bool
	// NewWindow abre otra ventana aunque el workspace ya tenga una (ADR-0041).
	NewWindow bool
	Progress  io.Writer
}

// Lo que hizo `yoby open` con la ventana del workspace (ADR-0041).
const (
	// WindowOpened: abrió una ventana.
	WindowOpened = "opened"
	// WindowFocused: fue a la ventana que ya estaba abierta.
	WindowFocused = "focused"
	// WindowTabOpened: la ventana abierta había quedado solo con el control;
	// se enfocó y se le abrió el tab del workspace (ADR-0045).
	WindowTabOpened = "tab_opened"
)

// OpenContainerResult resume el contenedor resultante de `yoby open`.
type OpenContainerResult struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// OpenResult describe el resultado exitoso de `yoby open`. Con Window
// WindowFocused no hay contenedor, repositorios clonados ni terminal: no se
// tocó el workspace.
type OpenResult struct {
	Workspace   string
	Target      string
	Window      string
	Container   *OpenContainerResult
	ClonedRepos []string
	Terminal    string
	Warnings    []string
	here        bool
}

// MarshalJSON da el documento de `--json`: al abrir una ventana, el de
// siempre más `window`; al ir a la que estaba, solo el workspace, el target,
// `window` y los avisos.
func (r OpenResult) MarshalJSON() ([]byte, error) {
	if r.Window == WindowFocused {
		return json.Marshal(struct {
			Workspace string   `json:"workspace"`
			Target    string   `json:"target"`
			Window    string   `json:"window"`
			Warnings  []string `json:"warnings"`
		}{r.Workspace, r.Target, r.Window, r.Warnings})
	}
	return json.Marshal(struct {
		Workspace   string               `json:"workspace"`
		Target      string               `json:"target"`
		Window      string               `json:"window,omitempty"`
		Container   *OpenContainerResult `json:"container,omitempty"`
		ClonedRepos []string             `json:"cloned_repositories"`
		Terminal    string               `json:"terminal,omitempty"`
		Warnings    []string             `json:"warnings"`
	}{r.Workspace, r.Target, r.Window, r.Container, r.ClonedRepos, r.Terminal, r.Warnings})
}

// Text devuelve la representación legible para personas del resultado de `yoby open`.
// Con --here, la terminal ya volvió de la sesión interactiva y no se imprime resumen extra.
func (r OpenResult) Text() string {
	if r.here {
		return ""
	}
	var b strings.Builder
	if r.Window == WindowFocused {
		fmt.Fprintf(&b, "%s (en %s) ya tenía una ventana: se enfocó.", r.Workspace, r.Target)
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "\nAviso: %s", w)
		}
		return b.String()
	}
	var container OpenContainerResult
	if r.Container != nil {
		container = *r.Container
	}
	stateDesc := container.State
	switch container.State {
	case "created":
		stateDesc = "creado"
	case "started":
		stateDesc = "arrancado"
	case "running":
		stateDesc = "en marcha"
	}
	fmt.Fprintf(&b, "Workspace %s abierto en el target %s", r.Workspace, r.Target)
	if r.Window == WindowTabOpened {
		b.WriteString(", en un tab nuevo de su ventana")
	}
	if container.ID != "" {
		shortID := container.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		fmt.Fprintf(&b, "\nContenedor: %s (%s)", shortID, stateDesc)
	}
	if len(r.ClonedRepos) > 0 {
		fmt.Fprintf(&b, "\nRepositorios clonados: %s", strings.Join(r.ClonedRepos, ", "))
	}
	if r.Terminal != "" {
		fmt.Fprintf(&b, "\nTerminal: %s", r.Terminal)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "\nAviso: %s", w)
	}
	return b.String()
}

// AttachOptions agrupa los parámetros de `yoby attach <ws> [--lane <nombre>]`.
type AttachOptions struct {
	Workspace string
	Lane      string
	// Worktree conecta a la sesión propia de ese worktree (ADR-0046).
	Worktree string
	// AgentHandoff es la marca del `yoby open` que lanzó esta ventana: al
	// tomar su referencia al agente SSH, la ventana se la confirma (ADR-0035).
	AgentHandoff string
	Progress     io.Writer
}

// AttachResult es el resultado vacío de `yoby attach` (termina con código 0 sin salida extra).
type AttachResult struct{}

func (AttachResult) Text() string { return "" }

// openDeps centraliza las observaciones y aplicadores de Open, Attach y Lanes
// para poder probar toda la orquestación sin Docker ni terminales reales.
type openDeps struct {
	targetApplier        planApplier
	hostApplier          planApplier
	hasInteractiveTTY    func() bool
	detectTerminals      func() local.InstalledTerminals
	dockerCheck          func(ctx context.Context) error
	dockerCheckCompose   func(ctx context.Context) error
	dockerInspectImage   func(ctx context.Context, imageRef string) (string, error)
	dockerImageDetails   func(ctx context.Context, imageRef string) (local.ImageInfo, error)
	dockerReadImageFile  func(ctx context.Context, imageRef, file string) ([]byte, error)
	dockerFindContainers func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error)
	dockerExec           func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error)
	dockerExecStream     func(ctx context.Context, container, user, workDir string, env map[string]string, stdout io.Writer, args ...string) error
	// services son las consultas a Docker de los servicios del workspace; las
	// que faltan (tests que no las inyectan) responden que no hay ninguno.
	services              serviceDocker
	readGlobalGitIdentity func(ctx context.Context) (local.GitRelayIdentity, error)
	// readHostGitIdentity lee la identidad global de git de la máquina que
	// ejecuta yoby (ADR-0027); nil equivale a un host sin identidad.
	readHostGitIdentity func(ctx context.Context) (local.HostGitIdentity, error)
	// terminalEnv lee el TERM y el COLORTERM de la terminal que se conecta a la
	// sesión (spec workspaces, «Entorno de la terminal en la sesión»); nil no
	// agrega nada al paso de conexión.
	terminalEnv         func() workspace.TerminalEnv
	openGitRelay        func(ctx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error)
	gitListWorktrees    func(ctx context.Context, repoDir string) ([]local.WorktreeEntry, error)
	gitResolveCommit    func(ctx context.Context, repoDir, rev string) (string, error)
	gitLookupRef        func(ctx context.Context, repoDir, fullRef string) (string, bool, error)
	gitInspectStatus    func(ctx context.Context, worktreeDir string) (local.WorktreeStatus, error)
	gitInspectPaths     func(ctx context.Context, worktreeDir string) (local.WorktreeGitPaths, error)
	gitWorktreeMissing  func(ctx context.Context, repoDir, worktreeDir string) (bool, error)
	agentIsReady        agentReadyFunc
	executable          func() (string, error)
	ownerUID            int
	ownerGID            int
	publishedImage      string
	workspaceLockBase   string
	readyWaitTimeout    time.Duration
	readyPollInterval   time.Duration
	sessionStopTimeout  time.Duration
	sessionPollInterval time.Duration
	// target es el puerto del target que conectó el comando en curso; sin
	// él, los ayudantes usan la versión local (las lanes).
	target targetPort
	// hostState guarda la última apertura de cada workspace (ADR-0038).
	hostState hostState
	// windows lista las ventanas del escritorio (ADR-0041): sin Hyprland,
	// desktop.ErrUnavailable. nil equivale a no tener Hyprland.
	windows func(ctx context.Context) ([]terminal.Window, error)
	// dataDir es la carpeta de datos del usuario en este host, donde va la
	// entrada de escritorio de la ventana (ADR-0041).
	dataDir func() (string, error)
	// runtimeDir es XDG_RUNTIME_DIR, donde viven los sockets de las ventanas
	// de kitty (ADR-0043).
	runtimeDir func() string
	// controlRunning dice si el workspace tiene un control vivo en este host
	// (ADR-0045). nil equivale a que no lo tiene.
	controlRunning func(ws string) (bool, error)
	// liveSocket dice si un socket Unix acepta conexiones; kittyTabs lee los
	// tabs de una ventana de kitty por su socket.
	liveSocket func(path string) bool
	// kittySockets lista los sockets vivos de las ventanas de kitty de un
	// workspace, para cerrarlas al apagarlo (ADR-0045); nil, los de verdad.
	kittySockets func(dir, ws string) []string
	// kittyClassWindows lee las ventanas de una instancia de kitty en una
	// ventana del SO de una clase; nil, las de verdad.
	kittyClassWindows func(ctx context.Context, binary, socket, class string) ([]int, error)
	kittyTabs         func(ctx context.Context, binary, socket string) ([]terminal.KittyTabInfo, error)
}

// Open prepara el workspace, levanta su contenedor y abre su terminal (o se conecta con --here).
func Open(ctx context.Context, opts OpenOptions) (OpenResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return openAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

// Attach conecta la terminal interactiva actual a la sesión de zellij de un workspace en marcha.
func Attach(ctx context.Context, opts AttachOptions) (AttachResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return attachAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

func openAt(ctx context.Context, catalogDir, localFile string, opts OpenOptions, deps openDeps) (_ OpenResult, err error) {
	defer func() { err = preferTransport(err) }()
	// 1. Catálogo y local.toml válidos.
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return OpenResult{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}

	// 2. El workspace existe.
	wsID, err := catalog.ParseID(opts.Workspace)
	if err != nil {
		return OpenResult{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	}
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return OpenResult{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	}
	proj := cat.Projects()[ws.Project()]
	tgt := cat.Targets()[ws.Target()]

	// 3. El target es la máquina actual. El home del host sirve para las
	// llaves; el del target, para la raíz.
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "config.paths_error",
			fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}
	resolvedTarget := target.Classify(tgt, localCfg)
	if resolvedTarget.Kind == target.KindUnreachable {
		return OpenResult{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}
	isRemote := resolvedTarget.Kind == target.KindRemote

	// Ir a la ventana abierta, antes de todo lo demás: no se conecta al
	// target, no toma la exclusión ni consulta Docker (ADR-0041).
	var windowWarnings []string
	entryTried := false
	// recoverSocket es el socket de la ventana abierta a la que le falta el tab
	// del workspace (ADR-0045): se sigue con el arranque normal y, al final,
	// se le abre ese tab en vez de otra ventana.
	var (
		recoverSocket string
		recoverChoice terminal.Choice
		recoverWindow terminal.Window
	)
	if !opts.NewWindow && !opts.Here && !opts.Recreate {
		w, found, searchWarnings := findOpenWindow(ctx, deps, wsID)
		recoverWindow = w
		windowWarnings = append(windowWarnings, searchWarnings...)
		if found {
			recoverSocket, recoverChoice = windowMissingWorkspaceTab(ctx, deps, wsID, w)
		}
		if found && recoverSocket == "" {
			windowWarnings = append(windowWarnings, applyDesktopEntry(ctx, deps, wsID, ws.Icon(proj), "")...)
			entryTried = true
			if err := deps.hostApplier.Apply(ctx, terminal.PlanFocus(w)); err != nil {
				windowWarnings = append(windowWarnings, fmt.Sprintf(
					"no se pudo ir a la ventana abierta de %s (%s); se abre otra", wsID, formatWorkspaceApplyError(err)))
			} else {
				windowWarnings = append(windowWarnings, recordOpenedWarning(deps.hostState, wsID)...)
				return OpenResult{
					Workspace: wsID.String(),
					Target:    ws.Target().String(),
					Window:    WindowFocused,
					Warnings:  append([]string{}, windowWarnings...),
				}, nil
			}
		}
	}

	// 4. La terminal (ANTES que Docker, según specs/workspaces "Comprobaciones antes de abrir").
	var termChoice terminal.Choice
	if opts.Here {
		if !deps.hasInteractiveTTY() {
			return OpenResult{}, NewError(CategoryGeneral, "terminal.required",
				"se requiere una terminal interactiva en la entrada y la salida estándar para usar --here")
		}
	} else {
		choice, err := chooseTerminal(localCfg, deps)
		if err != nil {
			return OpenResult{}, err
		}
		termChoice = choice
		if recoverSocket != "" {
			termChoice = recoverChoice
		}
	}

	// El puerto del target, después de las comprobaciones que no lo necesitan.
	port, resolvedTarget, err := connectAnyTarget(ctx, resolvedTarget, deps.localTarget())
	if err != nil {
		return OpenResult{}, err
	}
	defer port.Close()
	deps.target = port
	targetHome := port.Info().Home
	ownerUID, ownerGID := port.Info().UID, port.Info().GID

	// La exclusión del workspace, no bloqueante, antes de observarlo
	// (design.md decisión 6): un segundo open o un create en curso del mismo
	// workspace falla al instante con workspace.busy, y todo lo que sigue se
	// decide con observaciones hechas bajo ella.
	project := workspace.ComposeProjectName(ownerUID, wsID)
	if openBeforeLockHook != nil {
		openBeforeLockHook()
	}
	unlock, err := port.LockWorkspace(project)
	if err != nil {
		return OpenResult{}, err
	}
	lockReleased := false
	releaseLock := func() {
		if !lockReleased {
			lockReleased = true
			unlock()
		}
	}
	defer releaseLock()

	// Bajo la exclusión se vuelve a leer el catálogo: el workspace pudo
	// desaparecer mientras tanto.
	if cat, err = loadValidCatalog(catalogDir); err != nil {
		return OpenResult{}, err
	}
	if ws, ok = cat.Workspaces()[wsID]; !ok {
		return OpenResult{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	}
	proj = cat.Projects()[ws.Project()]

	// 5. Permisos de la raíz y observación de repositorios faltantes (solo lectura).
	// Primero los permisos de la raíz, que no dependen de lo que haya dentro.
	if info, statErr := port.Stat(resolvedTarget.RootDir); statErr == nil && info.IsDir {
		if err := workspace.ValidateRootObservation(resolvedTarget.RootDir, true, true, info.Perm); err != nil {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
	}
	// Antes de observar los repositorios, las carpetas del workspace no pueden ser enlaces ni archivos: la preparación, el
	// clonado y .yoby/ escriben por ruta (ADR-0019). El contenedor no controla las carpetas madre de esos puntos de
	// montaje, así que no puede dejar ahí un enlace (ADR-0022, «Alcance»).
	if err := port.CheckWorkspacePaths(resolvedTarget.RootDir, wsID); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	obs, err := port.ObserveForOpen(resolvedTarget.RootDir, wsDir, repoNames(proj))
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := workspace.ValidateRootObservation(resolvedTarget.RootDir, obs.RootExists, obs.RootIsDir, obs.RootPerm); err != nil {
		if errors.Is(err, workspace.ErrInsecureRoot) {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.invalid_root", err.Error(), err)
	}

	// 6. Largo de la ruta del socket del agente: en la máquina actual, el de
	// la raíz; en remoto, el del host, solo si hay que clonar (decisión 6).
	agentDir := resolvedTarget.SSHAgentDir(ws.Identity())
	agent := deps.localAgent(agentDir)
	if isRemote {
		agent = deps.hostAgent(ws.Identity())
	}
	missingRepos := obs.MissingReposCount(proj)
	if !isRemote || missingRepos > 0 {
		if err := agent.checkSocket(); err != nil {
			return OpenResult{}, err
		}
	}

	// 7. Llaves del perfil. Si faltan repositorios por clonar, son un
	// requisito; si no, sin ellas la ventana queda sin agente (ADR-0035).
	expandedKeys, keysErr := profileKeys(ws.Identity(), localCfg, homeDir)
	if missingRepos > 0 && keysErr != nil {
		return OpenResult{}, keysErr
	}

	stored, err := readStoredExperience(port, wsDir, wsID)
	if err != nil {
		return OpenResult{}, err
	}

	// 8. Docker responde.
	if err := port.DockerCheck(ctx); err != nil {
		return OpenResult{}, mapContainerLookupError(err)
	}

	// 9. El plugin de compose responde.
	if err := port.DockerCheckCompose(ctx); err != nil {
		switch {
		case errors.Is(err, local.ErrDockerUnavailable):
			return OpenResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		case errors.Is(err, local.ErrDockerComposeUnavailable):
			// El error del adaptador ya empieza con "el plugin de compose de
			// Docker no está disponible".
			return OpenResult{}, WrapError(CategoryGeneral, "docker.compose_unavailable", err.Error(), err)
		}
		// Cualquier otro error, como una cancelación, no dice nada del plugin.
		return OpenResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	// Observar antes de adoptar una imagen o permitir que compose use el contenedor.
	beforeContainers, err := observeWorkspaceContainers(ctx, deps, project, wsDir, wsID)
	if err != nil {
		return OpenResult{}, err
	}
	// Tampoco se entra en la red de los servicios de otra raíz, aunque este
	// proyecto no declare ninguno (ADR-0049).
	if _, err := observeServicesState(ctx, port, resolvedTarget.RootDir, project, wsID); err != nil {
		return OpenResult{}, err
	}
	// Un contenedor con montajes anidados no se usa ni se arranca (ADR-0022);
	// --recreate lo reemplaza sin arrancarlo.
	if !opts.Recreate {
		if err := rejectUnsafeMounts(beforeContainers, wsID); err != nil {
			return OpenResult{}, err
		}
	}
	existing := pickCurrentContainer(beforeContainers)
	// En un servidor, las sugerencias de experience upgrade repiten su
	// target: sin él, el comando rechazaría un workspace de otro target.
	upgradeTarget := ""
	if isRemote {
		upgradeTarget = targetFlagSuffix(resolvedTarget.Target.ID().String())
	}
	imgDeps := portImageDeps(port, deps.publishedImage, opts.Progress)
	imgDeps.targetFlag = upgradeTarget
	image, err := workspaceExperienceForOpen(ctx, imgDeps, localCfg.Experience, wsID, stored, existing)
	if err != nil {
		return OpenResult{}, err
	}
	imageRef, imageID, imageLabels := image.Identity.Ref(), image.Identity.ID(), image.Labels

	// Compatibilidad del contenedor y de la experiencia con worktrees relativos
	// y el montaje `/workspace/lanes` (ADR-0017), antes de sincronizar el perfil,
	// confirmar el registro o arrancar Compose.
	repoFormat, err := observeWorkspaceReposFormat(port, resolvedTarget.RootDir, wsID)
	if err != nil {
		return OpenResult{}, err
	}
	if err := checkOpenLanesCompatibility(ctx, deps, resolvedTarget.RootDir, wsID, wsDir, repoFormat, image, existing, opts.Recreate); err != nil {
		return OpenResult{}, err
	}

	// 12. Capas de mise (ADR-0014), antes de modificar nada: el perfil no
	// redeclara herramientas de la experiencia, los lockfiles están al día y,
	// si el perfil y el proyecto comparten herramientas, se avisa.
	warnings := append([]string{}, windowWarnings...)
	layerWarnings, err := checkMiseLayers(cat, proj, imageLabels, wsID, upgradeTarget)
	if err != nil {
		return OpenResult{}, err
	}
	warnings = append(warnings, layerWarnings...)
	// Carpetas persistentes e identidad de git, iguales en las dos fases.
	env, envWarnings := resolveOpenEnvironment(ctx, deps, cat, ws)
	warnings = append(warnings, envWarnings...)
	gitWarning := env.gitIdentityWarning(wsID, imageLabels, upgradeTarget)
	if gitWarning != "" {
		warnings = append(warnings, gitWarning)
	}
	if (stored.Current().ID() != "" || existing != nil) && anotherExperienceAvailable(ctx, deps, localCfg.Experience, image.Identity) {
		warnings = append(warnings, fmt.Sprintf(
			"hay otra experiencia disponible para %s; ejecuta `yoby experience upgrade %s%s` para revisarla", wsID, wsID, upgradeTarget))
	}
	profileCatalog, err := observeCatalogProfile(catalogDir)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}

	// Orígenes de los repos que faltan: un local relativo se resuelve contra
	// la carpeta actual y uno dentro de workspaces/ se rechaza antes de
	// modificar nada (ADR-0021). En remoto, uno relativo se rechaza: en el
	// target no hay una carpeta actual que tenga sentido (decisión 13).
	missingClones := clonesOf(proj.Repositories(), func(name string) bool { return !obs.ExistingRepos[name] })
	if isRemote {
		if err := rejectRelativeOrigins(missingClones); err != nil {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
	}
	origins, err := port.ResolveCloneOrigins(missingClones, resolvedTarget.RootDir)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}

	// Copia del perfil en user/profile/, que comparten todos los workspaces
	// del target: se observa y se aplica con el candado del perfil tomado.
	if err := syncProfile(ctx, deps, ws.Target().String(), resolvedTarget.RootDir, profileCatalog); err != nil {
		return OpenResult{}, err
	}

	// La referencia al agente, después de la exclusión del workspace: una
	// ventana que se cierra mientras este open trabaja no lo detiene
	// (ADR-0035). Desde aquí, cerrar la terminal cancela en vez de terminar
	// el proceso, para alcanzar a soltarla.
	ctx, stopHangup := hangupContext(ctx)
	defer stopHangup()
	ref, err := agent.hold(ctx)
	if err != nil {
		return OpenResult{}, err
	}
	agentStarted, agentReady := false, false
	defer func() {
		// Si open falla, no deja el agente que arrancó ni el que quedó sin
		// ventanas entretanto. Uno que ya estaba huérfano sigue como estaba.
		printWarning(opts.Progress, stopAgentWarning(ws.Identity(), wsID, ref.release(context.Background(), agentStarted || !ref.alone)))
	}()
	// ensureAgent deja listo el agente. Sin nada que clonar, un problema no
	// impide abrir: la ventana queda sin agente, con un aviso. Con la marca
	// de WithoutPrompts, una passphrase sí lo impide: quien la puso puede
	// repetir el comando con la terminal (ADR-0038).
	agentWarnings := []string{}
	ensureAgent := func() error {
		if isRemote && missingRepos == 0 {
			if err := checkPublicationPath(agentDir); err != nil {
				agentWarnings = append(agentWarnings, windowAgentWarning(ws, localCfg, err))
				return nil
			}
		}
		started, err := agent.ensure(ctx, expandedKeys, keysErr)
		agentStarted, agentReady = started, err == nil
		if err == nil || missingRepos > 0 || ctx.Err() != nil {
			return err
		}
		if local.PromptsDisabled(ctx) && errors.Is(err, local.ErrPassphraseRequired) {
			return err
		}
		if !needsNoAgent(ws.Identity(), localCfg, proj) {
			agentWarnings = append(agentWarnings, windowAgentWarning(ws, localCfg, err))
		}
		return nil
	}

	// Lo que el clonado tiene abierto: en remoto, el reenvío del agente del
	// host; en la máquina actual, el config SSH con el socket propio.
	var cloneEnv map[string]string
	var ssh cloneSSH
	var clone *localClone
	var fwd *agentForward
	closeClone := func() error {
		warnings = append(warnings, clone.Close()...)
		if fwd == nil {
			return nil
		}
		err := fwd.Close()
		fwd = nil
		return err
	}
	defer func() { _ = closeClone() }()
	if isRemote {
		if err := ensureAgent(); err != nil {
			return OpenResult{}, mapTargetApplyError(err)
		}
	}
	switch {
	case missingRepos > 0 && isRemote:
		rt, _ := port.(*remoteTarget)
		if fwd, err = openAgentForward(ctx, port, rt.runner, rt.alias, agent.socket()); err != nil {
			return OpenResult{}, err
		}
		cloneEnv = fwd.Dir.GitEnv
	case missingRepos > 0:
		ssh = newCloneSSH(port.TempDir(), agent.socket(), targetHome)
		cloneEnv = ssh.Env
	}

	legacyRef := ""
	if existing != nil {
		legacyRef = existing.ImageRef
	}
	planRes, err := workspace.PlanOpen(env.planInput(workspace.OpenPlanInput{
		Workspace:      ws,
		Project:        proj,
		Target:         resolvedTarget,
		Observation:    obs,
		OwnerUID:       ownerUID,
		OwnerGID:       ownerGID,
		ImageRef:       imageRef,
		LegacyImageRef: legacyRef,
		Recreate:       opts.Recreate,
		Origins:        origins,
		CloneNonce:     randomSuffix(),
		CloneEnv:       cloneEnv,
	}))
	if err != nil {
		switch {
		case errors.Is(err, workspace.ErrInsecureRoot):
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		case errors.Is(err, identity.ErrSocketPathTooLong):
			return OpenResult{}, WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
		default:
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
	}

	// Aviso de contenedor desactualizado: otra imagen de experiencia u otra
	// configuración generada (ADR-0013).
	if !opts.Recreate && existing != nil && workspace.IsStale(toWorkspaceContainer(*existing), imageID, planRes.ConfigHash, planRes.LegacyConfigHash) {
		warnings = append(warnings, fmt.Sprintf(
			"el contenedor de %s está desactualizado respecto a la imagen o configuración actual; ejecuta `yoby open %s --recreate` para recrearlo",
			wsID, wsID,
		))
	}

	// Mensajes breves por fase en la salida de error estándar (si se configuró).
	if opts.Progress != nil {
		if len(planRes.ClonedRepos) > 0 {
			_, _ = fmt.Fprintln(opts.Progress, "Clonando repositorios faltantes...")
		}
		_, _ = fmt.Fprintln(opts.Progress, "Levantando contenedor del workspace...")
	}

	// Primera fase: estructura (y el registro de la experiencia, si faltaba),
	// el agente y el clonado de los repositorios que faltan. Si un clon falla,
	// no se publica la capa nueva ni se levanta compose.
	structure := plan.Plan{Steps: planRes.Plan.Steps[:planRes.StructureSteps]}
	if err := applyTargetPlan(ctx, deps, structure, &warnings); err != nil {
		return OpenResult{}, err
	}
	if stored.Current().ID() == "" {
		if err := writeWorkspaceExperience(ctx, port, wsDir, stored.Upgrade(image.Identity)); err != nil {
			return OpenResult{}, invalidWorkspaceExperience(wsID, err)
		}
	}
	if !isRemote {
		if err := ensureAgent(); err != nil {
			return OpenResult{}, mapTargetApplyError(err)
		}
		if missingRepos > 0 {
			if clone, err = applyCloneSSH(ctx, agent.applier, ssh); err != nil {
				return OpenResult{}, mapTargetApplyError(err)
			}
		}
	}
	if clones := (plan.Plan{Steps: planRes.Plan.Steps[planRes.StructureSteps:planRes.PrepareSteps]}); len(clones.Steps) > 0 {
		applyClones := func(ctx context.Context) error { return applyTargetPlan(ctx, deps, clones, &warnings) }
		if fwd != nil {
			err = fwd.Run(ctx, applyClones)
		} else {
			err = applyClones(ctx)
		}
		if err != nil {
			return OpenResult{}, err
		}
	}
	// El reenvío y el config SSH terminan con el clonado, antes de Compose. Un
	// corte al cerrar el reenvío se informa como tal.
	if closeErr := findTransport(closeClone()); closeErr != nil {
		return OpenResult{}, closeErr
	}
	// En remoto, la ventana publica el agente por su conexión; open solo limpia
	// lo que dejó una que terminó de golpe.
	if isRemote {
		if err := cleanPublications(ctx, port, agentDir); err != nil {
			if findTransport(err) != nil {
				return OpenResult{}, err
			}
			agentWarnings = append(agentWarnings, windowAgentWarning(ws, localCfg, err))
		}
	}
	warnings = append(warnings, agentWarnings...)

	// Claves de los servidores Git del proyecto, del known_hosts del target.
	knownHosts, hostWarnings, err := observeKnownHosts(ctx, port, proj, resolvedTarget.Target.ID())
	if err != nil {
		return OpenResult{}, err
	}
	warnings = append(warnings, hostWarnings...)

	// Segunda fase: con el checkout ya clonado, se observa la importación de
	// mise y se publican las capas y compose.
	projectMise, importWarnings, err := openProjectMise(port, resolvedTarget.RootDir, wsID, proj)
	if err != nil {
		return OpenResult{}, err
	}
	warnings = append(warnings, importWarnings...)
	publish, err := workspace.PlanOpenPublish(env.planInput(workspace.OpenPlanInput{
		Workspace:      ws,
		Project:        proj,
		Target:         resolvedTarget,
		OwnerUID:       ownerUID,
		OwnerGID:       ownerGID,
		ImageRef:       imageRef,
		LegacyImageRef: legacyRef,
		Recreate:       opts.Recreate,
		Mise:           &projectMise,
		KnownHosts:     &knownHosts,
	}))
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}
	// La contraseña de los servicios, antes que las capas que la usan.
	secret, err := publishServicesSecret(ctx, port, resolvedTarget.RootDir, wsDir, wsID, proj.Services().Declared())
	if err != nil {
		return OpenResult{}, err
	}
	if opts.Recreate {
		if err := settleTunnels(ctx, port, resolvedTarget.RootDir, wsDir, wsID, beforeContainers); err != nil {
			return OpenResult{}, err
		}
	}
	if err := applyTargetPlan(ctx, deps, publish, &warnings); err != nil {
		return OpenResult{}, hidePassword(err, secret)
	}

	afterContainers, err := observeWorkspaceContainers(ctx, deps, project, wsDir, wsID)
	if err != nil {
		return OpenResult{}, err
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(afterContainers), project)
	if !ok {
		return OpenResult{}, NewError(CategoryGeneral, "docker.error",
			fmt.Sprintf("el contenedor de %s no quedó en marcha y listo después de levantarlo", wsID))
	}
	// "running" o "started" solo si el contenedor listo es el que había antes:
	// si otro proceso lo reemplazó por fuera del lock de yoby, es uno nuevo.
	containerState := "created"
	if !opts.Recreate && existing != nil && existing.ID == ready.ID {
		if existing.Running {
			containerState = "running"
		} else {
			containerState = "started"
		}
	}

	// Capas de mise con el contenedor listo y antes de conectar la terminal.
	// Con otra imagen (que puede no traer mise) no se aplican, y se avisa.
	if layersPlan, ok := workspace.LayersPlan(ready, imageID); ok {
		if opts.Progress != nil {
			_, _ = fmt.Fprintln(opts.Progress, "Aplicando las capas de mise…")
		}
		if err := port.Apply(ctx, layersPlan); err != nil {
			return OpenResult{}, hidePassword(mapLayersError(err, wsID, proj), secret)
		}
	} else {
		warnings = append(warnings, fmt.Sprintf(
			"las capas de mise no se aplicaron porque el contenedor de %s usa otra imagen de experiencia; ejecuta `yoby open %s --recreate` para recrearlo",
			wsID, wsID,
		))
	}

	// Los servicios se encienden al final, sin la exclusión: la ventana no los
	// espera (ADR-0049).
	startServices := func() []string {
		releaseLock()
		return startServicesOnOpen(ctx, connectedWorkspace{port: port, id: wsID, root: resolvedTarget.RootDir, dir: wsDir, project: project, deps: deps},
			proj, secret, bootOfContainer(afterContainers, ready.ID), opts.Progress)
	}

	clonedNames := make([]string, 0, len(planRes.ClonedRepos))
	for _, r := range planRes.ClonedRepos {
		clonedNames = append(clonedNames, r.Name)
	}

	// Plan del host: conectarse en la terminal actual (--here) o abrir ventana nueva.
	if opts.Here {
		// Abrió bien: queda la sesión, que puede durar horas. La apertura se
		// anota ahora, y su aviso va con los demás.
		prevOpened := deps.hostState.lastOpened(wsID)
		ourOpened, openedWarnings := recordOpenedAt(deps.hostState, wsID)
		warnings = append(warnings, openedWarnings...)
		// Los avisos de la importación de mise y los de la identidad de git
		// (lectura del host y experiencia que no la incluye), antes de la
		// sesión interactiva.
		// Los del agente y de los servidores Git también: después de la sesión
		// ya no sirven.
		for _, w := range slices.Concat(importWarnings, envWarnings, []string{gitWarning}, agentWarnings, hostWarnings, openedWarnings) {
			printWarning(opts.Progress, w)
		}
		// Soltar el lock antes de bloquear en la sesión interactiva de zellij.
		releaseLock()
		// Quien se conecta aquí mismo los espera: la terminal es esta.
		for _, w := range startServices() {
			printWarning(opts.Progress, w)
			warnings = append(warnings, w)
		}
		// Este open es la ventana: conserva su referencia, y en remoto publica
		// el agente por su propia conexión.
		window := &agentWindow{place: agent, ref: ref}
		defer func() { printWarning(opts.Progress, stopAgentWarning(ws.Identity(), wsID, window.end())) }()
		if isRemote && agentReady {
			if err := window.publish(ctx, port, agentDir); err != nil {
				printWarning(opts.Progress, windowAgentWarning(ws, localCfg, err))
			}
		}
		if err := attachWorkspace(ctx, deps, port, workspace.PlanAttach(ready.ID, wsID, proj, cat.Profile().DeploysZellijConfig(), deps.hostTerminalEnv())); err != nil {
			// No se conectó bien: la última apertura vuelve a la de antes,
			// salvo que otra apertura ya haya anotado la suya.
			if len(openedWarnings) == 0 {
				_ = deps.hostState.restoreOpened(wsID, prevOpened, ourOpened)
			}
			return OpenResult{}, err
		}
		return OpenResult{
			Workspace:   wsID.String(),
			Target:      ws.Target().String(),
			Container:   &OpenContainerResult{ID: ready.ID, State: containerState},
			ClonedRepos: clonedNames,
			Warnings:    warnings,
			here:        true,
		}, nil
	}

	// Al recrear, el tab del workspace se fue con su contenedor, y su ventana
	// sigue si tiene el control: se le devuelve ese tab, en vez de abrir otra.
	if opts.Recreate && !opts.NewWindow {
		w, socket, choice, searchWarnings := windowAfterRecreate(ctx, deps, wsID)
		warnings = append(warnings, searchWarnings...)
		if socket != "" {
			recoverWindow, recoverSocket, termChoice = w, socket, choice
		}
	}

	yobyExec, err := deps.executable()
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "terminal.launch_failed",
			fmt.Sprintf("no se pudo determinar la ruta del ejecutable yoby: %v", err), err)
	}
	// La entrada de escritorio, antes de lanzar la ventana, para que la barra
	// ya la encuentre cuando aparece (ADR-0041).
	if !entryTried {
		warnings = append(warnings, applyDesktopEntry(ctx, deps, wsID, ws.Icon(proj), yobyExec)...)
	}
	handoff := ""
	if agentReady {
		handoff = randomSuffix()
	}
	window := WindowOpened
	var hostPlan plan.Plan
	if recoverSocket != "" {
		// La ventana abierta quedó solo con el control: se le abre el tab
		// del workspace y se la enfoca (ADR-0045).
		window = WindowTabOpened
		hostPlan = terminal.PlanWorkspaceTab(termChoice, recoverSocket, wsID, yobyExec, handoff)
	} else {
		// En kitty, con el socket de control remoto donde se abren las
		// pestañas de los reenvíos (ADR-0043) y, si el workspace no tiene un
		// control vivo en este host, con el tab del control (ADR-0045).
		hostPlan = terminal.PlanWorkspaceWindow(termChoice, wsID, yobyExec, pathKeys(localCfg.Interaction), terminal.WindowOptions{
			AgentHandoff: handoff,
			SocketDir:    terminal.KittySocketDir(runtimeDirOf(deps)),
			Control:      !controlAlive(deps, wsID),
		})
	}
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "terminal.launch_failed", formatWorkspaceApplyError(err), err)
	}
	if recoverSocket != "" {
		if err := deps.hostApplier.Apply(ctx, terminal.PlanFocus(recoverWindow)); err != nil {
			warnings = append(warnings, fmt.Sprintf("se abrió el tab de %s en su ventana, pero no se pudo enfocarla (%s)",
				wsID, formatWorkspaceApplyError(err)))
		}
	}
	warnings = append(warnings, recordOpenedWarning(deps.hostState, wsID)...)
	// Sostener el agente hasta que la ventana tome su referencia, ya sin la
	// exclusión del workspace: otro comando puede usarlo entretanto.
	if agentReady {
		releaseLock()
		if !agent.awaitHandoff(ctx, handoff) {
			warnings = append(warnings, fmt.Sprintf(
				"la ventana de %s no se conectó a tiempo y puede quedar sin el agente SSH de %s; si se abrió, ciérrala y ejecuta `yoby open %s` otra vez",
				wsID, ws.Identity(), wsID))
		}
	}
	if w := stopAgentWarning(ws.Identity(), wsID, ref.release(context.Background(), agentReady || !ref.alone)); w != "" {
		warnings = append(warnings, w)
	}

	warnings = append(warnings, startServices()...)

	return OpenResult{
		Workspace:   wsID.String(),
		Target:      ws.Target().String(),
		Window:      window,
		Container:   &OpenContainerResult{ID: ready.ID, State: containerState},
		ClonedRepos: clonedNames,
		Terminal:    string(termChoice.Name),
		Warnings:    warnings,
	}, nil
}

// runtimeDirOf es XDG_RUNTIME_DIR, o lo que dé deps.runtimeDir.
func runtimeDirOf(deps openDeps) string {
	if deps.runtimeDir != nil {
		return deps.runtimeDir()
	}
	return os.Getenv("XDG_RUNTIME_DIR")
}

// controlAlive dice si wsID tiene un control vivo en este host (ADR-0045).
// Si no se puede saber, cuenta como vivo: una ventana sin el tab del control
// se arregla con el atajo, y dos controles no pueden convivir.
func controlAlive(deps openDeps, wsID catalog.ID) bool {
	if deps.controlRunning == nil {
		return false
	}
	running, err := deps.controlRunning(wsID.String())
	return running || err != nil
}

// windowMissingWorkspaceTab dice si a la ventana principal w de wsID le falta
// el tab del workspace (ADR-0045): es de kitty, su socket responde y tiene el
// tab `control` sin el del workspace. Devuelve su socket y la terminal con
// que se le habla, o "" si no le falta o no se puede saber (solo se enfoca).
func windowMissingWorkspaceTab(ctx context.Context, deps openDeps, wsID catalog.ID, w terminal.Window) (string, terminal.Choice) {
	socket, choice, tabs := windowTabs(ctx, deps, wsID, w)
	if !terminal.NeedsWorkspaceTab(tabs) {
		return "", terminal.Choice{}
	}
	return socket, choice
}

// recreatedTabWait es lo que `open --recreate` espera a que se cierre el tab
// del workspace, que termina con el contenedor viejo.
var recreatedTabWait = 5 * time.Second

// windowAfterRecreate es la ventana de wsID que quedó solo con el control al
// recrear su contenedor; sin socket, no hay y se abre otra.
func windowAfterRecreate(ctx context.Context, deps openDeps, wsID catalog.ID) (terminal.Window, string, terminal.Choice, []string) {
	for deadline := time.Now().Add(recreatedTabWait); ; {
		w, found, warnings := findOpenWindow(ctx, deps, wsID)
		if !found {
			return terminal.Window{}, "", terminal.Choice{}, warnings
		}
		socket, choice, tabs := windowTabs(ctx, deps, wsID, w)
		if terminal.NeedsWorkspaceTab(tabs) {
			return w, socket, choice, warnings
		}
		// Sin tabs del workspace, no hay nada que esperar.
		if !slices.ContainsFunc(tabs, func(t terminal.KittyTabInfo) bool { return t.Vars[terminal.TabVar] == terminal.TabWorkspace }) ||
			!time.Now().Before(deadline) {
			return terminal.Window{}, "", terminal.Choice{}, warnings
		}
		select {
		case <-ctx.Done():
			return terminal.Window{}, "", terminal.Choice{}, warnings
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// windowTabs son los tabs de la ventana w de wsID, con su socket y la terminal
// con que se le habla; sin tabs si no es de kitty o su socket no responde.
func windowTabs(ctx context.Context, deps openDeps, wsID catalog.ID, w terminal.Window) (string, terminal.Choice, []terminal.KittyTabInfo) {
	if deps.liveSocket == nil || deps.kittyTabs == nil || deps.detectTerminals == nil {
		return "", terminal.Choice{}, nil
	}
	socket := terminal.KittyWindowSocket(terminal.KittySocketDir(runtimeDirOf(deps)), wsID, w.PID)
	if socket == "" || !deps.liveSocket(socket) {
		return "", terminal.Choice{}, nil
	}
	kitty := deps.detectTerminals().KittyPath
	if kitty == "" {
		return "", terminal.Choice{}, nil
	}
	tabs, err := deps.kittyTabs(ctx, kitty, socket)
	if err != nil {
		return "", terminal.Choice{}, nil
	}
	return socket, terminal.Choice{Name: config.TerminalKitty, BinaryPath: kitty}, tabs
}

// findOpenWindow busca la ventana principal de wsID. Sin Hyprland no hay
// nada que buscar ni que avisar; si la búsqueda falla, se avisa y se abre
// otra (ADR-0041).
func findOpenWindow(ctx context.Context, deps openDeps, wsID catalog.ID) (terminal.Window, bool, []string) {
	if deps.windows == nil {
		return terminal.Window{}, false, nil
	}
	windows, err := deps.windows(ctx)
	if errors.Is(err, desktop.ErrUnavailable) {
		return terminal.Window{}, false, nil
	}
	if err != nil {
		return terminal.Window{}, false, []string{fmt.Sprintf(
			"no se pudo buscar la ventana abierta de %s (%v); se abre otra", wsID, err)}
	}
	w, ok := terminal.MainWindow(wsID, windows)
	return w, ok, nil
}

// removeDesktopEntry borra de este host la entrada de escritorio de la
// ventana de wsID y su ícono; si no están, no hay nada que hacer, y si no se
// pueden borrar, devuelve un aviso (ADR-0041).
func removeDesktopEntry(ctx context.Context, deps openDeps, wsID catalog.ID) []string {
	if deps.dataDir == nil {
		return nil
	}
	fail := func(err error) []string {
		return []string{fmt.Sprintf("no se pudo quitar el ícono de la ventana de %s en este host: %v", wsID, err)}
	}
	dataDir, err := deps.dataDir()
	if err != nil {
		return fail(err)
	}
	p, err := terminal.PlanRemoveDesktopEntry(wsID, dataDir)
	if err != nil {
		return fail(err)
	}
	if err := deps.hostApplier.Apply(ctx, p); err != nil {
		return fail(errors.New(formatWorkspaceApplyError(err)))
	}
	return nil
}

// applyDesktopEntry deja en este host la entrada de escritorio de la ventana
// de wsID con su ícono ic (el del workspace, ADR-0042), en su propio plan: si falla, devuelve un
// aviso y open sigue (ADR-0041). yobyExec vacío se pide a deps.
func applyDesktopEntry(ctx context.Context, deps openDeps, wsID catalog.ID, ic catalog.Icon, yobyExec string) []string {
	fail := func(err error) []string {
		return []string{fmt.Sprintf("no se pudo dejar el ícono de la ventana de %s: %v", wsID, err)}
	}
	if deps.dataDir == nil {
		return nil
	}
	if yobyExec == "" && deps.executable != nil {
		// Sin la ruta, la entrada usa `yoby` a secas.
		yobyExec, _ = deps.executable()
	}
	svg, err := icon.SVG(ic.Style(), ic.Seed(), 256)
	if err != nil {
		return fail(err)
	}
	dataDir, err := deps.dataDir()
	if err != nil {
		return fail(err)
	}
	p, err := terminal.PlanDesktopEntry(wsID, svg, yobyExec, dataDir)
	if err != nil {
		return fail(err)
	}
	if err := deps.hostApplier.Apply(ctx, p); err != nil {
		return fail(errors.New(formatWorkspaceApplyError(err)))
	}
	return nil
}

func attachAt(ctx context.Context, catalogDir, localFile string, opts AttachOptions, deps openDeps) (_ AttachResult, err error) {
	defer func() { err = preferTransport(err) }()
	if opts.Lane != "" && opts.Worktree != "" {
		return AttachResult{}, NewError(CategoryUsage, "cli.usage", "--lane y --worktree no se pueden usar juntos")
	}
	if opts.Lane != "" {
		return attachLaneAt(ctx, catalogDir, localFile, opts, deps)
	}
	// 1. Catálogo y local.toml válidos.
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return AttachResult{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}

	// 2. El workspace existe.
	wsID, err := catalog.ParseID(opts.Workspace)
	if err != nil {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	}
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	}
	proj := cat.Projects()[ws.Project()]
	tgt := cat.Targets()[ws.Target()]

	// 3. El target es la máquina actual.
	resolvedTarget := target.Classify(tgt, localCfg)
	switch resolvedTarget.Kind {
	case target.KindUnreachable:
		return AttachResult{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}

	// 4. Terminal interactiva (stdin y stdout).
	if !deps.hasInteractiveTTY() {
		return AttachResult{}, NewError(CategoryGeneral, "terminal.required",
			"se requiere una terminal interactiva en la entrada y la salida estándar para conectarse a un workspace")
	}

	// La referencia al agente SSH, lo antes posible: el `open` que lanzó esta
	// ventana la espera para soltar la suya. Hasta soltarla, cerrar la terminal
	// cancela en vez de terminar el proceso (ADR-0035).
	ctx, stopHangup := hangupContext(ctx)
	defer stopHangup()
	var window *agentWindow
	defer func() { printWarning(opts.Progress, stopAgentWarning(ws.Identity(), wsID, window.end())) }()
	isRemote := resolvedTarget.Kind == target.KindRemote
	if isRemote {
		window = beginAgentWindow(ctx, deps.hostAgent(ws.Identity()), opts.AgentHandoff)
	}
	port, resolvedTarget, err := connectAnyTarget(ctx, resolvedTarget, deps.localTarget())
	if err != nil {
		return AttachResult{}, err
	}
	defer port.Close()
	deps.target = port
	agentDir := resolvedTarget.SSHAgentDir(ws.Identity())
	if !isRemote {
		window = beginAgentWindow(ctx, deps.localAgent(agentDir), opts.AgentHandoff)
	}

	// 5. Docker disponible.
	if err := port.DockerCheck(ctx); err != nil {
		return AttachResult{}, mapContainerLookupError(err)
	}

	// 6. Contenedor propio, en marcha y listo.
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	project := workspace.ComposeProjectName(port.Info().UID, wsID)
	containers, err := observeWorkspaceContainers(ctx, deps, project, wsDir, wsID)
	if err != nil {
		return AttachResult{}, err
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), project)
	if !ok {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha y listo; ejecuta `yoby open %s` primero", wsID, wsID))
	}
	var readyInfo local.ContainerInfo
	for _, c := range containers {
		if c.ID == ready.ID {
			readyInfo = c
			break
		}
	}
	if err := checkAttachLanesCompatibility(ctx, deps, resolvedTarget.RootDir, wsDir, wsID, readyInfo); err != nil {
		return AttachResult{}, err
	}
	hostPlan := workspace.PlanAttach(ready.ID, wsID, proj, cat.Profile().DeploysZellijConfig(), deps.hostTerminalEnv())
	if opts.Worktree != "" {
		if hostPlan, err = prepareWorktreeSession(ctx, port, worktreeSessionTarget{
			root: resolvedTarget.RootDir, wsDir: wsDir, wsID: wsID, project: project, proj: proj,
			container: readyInfo, ownZellij: cat.Profile().DeploysZellijConfig(),
		}, opts.Worktree); err != nil {
			return AttachResult{}, err
		}
	}

	// El agente, antes de conectar la terminal: después, la pantalla es de la
	// sesión.
	if err := window.publish(ctx, port, agentDir); err != nil {
		if !errors.Is(err, errNoWindowAgent) || !needsNoAgent(ws.Identity(), localCfg, proj) {
			printWarning(opts.Progress, windowAgentWarning(ws, localCfg, err))
		}
	}

	if err := attachWorkspace(ctx, deps, port, hostPlan); err != nil {
		return AttachResult{}, err
	}
	return AttachResult{}, nil
}

// attachWorkspace conecta la terminal con la sesión del workspace: en la
// máquina actual, con el plan del host; en un target remoto, cierra antes la
// conexión del protocolo y se conecta por `ssh -t` (design.md decisión 7).
func attachWorkspace(ctx context.Context, deps openDeps, port targetPort, hostPlan plan.Plan) error {
	if err := ctx.Err(); err != nil {
		return WrapError(CategoryGeneral, "workspace.attach_failed", err.Error(), err)
	}
	if rt, ok := port.(*remoteTarget); ok {
		_ = rt.Close()
		return rt.attach(hostPlan)
	}
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return WrapError(CategoryGeneral, "workspace.attach_failed", formatWorkspaceApplyError(err), err)
	}
	return nil
}

// hostTerminalEnv es el entorno de la terminal que se conecta, leído en la
// máquina que ejecuta yoby: en remoto viaja dentro del paso de conexión.
func (d openDeps) hostTerminalEnv() workspace.TerminalEnv {
	if d.terminalEnv == nil {
		return workspace.TerminalEnv{}
	}
	return d.terminalEnv()
}

// localAgent es el agente SSH del perfil en la máquina actual, y hostAgent, el
// que usan sus ventanas en los targets remotos (ADR-0035).
func (d openDeps) localAgent(agentDir string) agentPlace {
	return newLocalAgent(d.targetApplier, d.workspaceLockBase, agentDir, d.agentIsReady)
}

func (d openDeps) hostAgent(identityID catalog.ID) agentPlace {
	return newHostAgent(d.hostApplier, d.workspaceLockBase, os.Getenv("XDG_RUNTIME_DIR"), identityID, d.agentIsReady)
}

// cleanPublications quita de la carpeta de publicación de un target los
// sockets muertos y el selector roto.
func cleanPublications(ctx context.Context, port targetPort, agentDir string) error {
	release, err := port.LockShared(ctx, agentDir, agentLockName)
	if err != nil {
		return err
	}
	defer release()
	return port.Apply(ctx, linkPlan(agentDir, "", ""))
}

// observeKnownHosts arma ssh/known_hosts del workspace con las claves que el
// usuario del target ya conoce de los servidores Git del proyecto, y un aviso
// por cada servidor que no conoce.
func observeKnownHosts(ctx context.Context, port targetPort, proj catalog.Project, targetID catalog.ID) (string, []string, error) {
	patterns := workspace.SSHHostPatterns(proj.Repositories())
	if len(patterns) == 0 {
		return "", nil, nil
	}
	found, err := port.ObserveKnownHosts(ctx, patterns)
	if err != nil {
		return "", nil, WrapError(CategoryGeneral, "workspace.observe_failed",
			fmt.Sprintf("no se pudo leer el known_hosts del target %s: %v", targetID, err), err)
	}
	matches := make([]workspace.KnownHostMatch, 0, len(found))
	for _, m := range found {
		matches = append(matches, workspace.KnownHostMatch(m))
	}
	content, missing := workspace.RenderKnownHosts(matches)
	var warnings []string
	for _, host := range missing {
		warnings = append(warnings, fmt.Sprintf(
			"%s no está en el known_hosts del target %s, así que ssh lo rechazará dentro del workspace; conéctate una vez a él desde el target (`%s`), verifica su clave y vuelve a abrir",
			host, targetID, sshCommandFor(host)))
	}
	return content, warnings, nil
}

// sshCommandFor es el comando para conectarse a un servidor escrito como en
// known_hosts: `host` o `[host]:puerto`.
func sshCommandFor(pattern string) string {
	if host, port, ok := strings.Cut(strings.TrimPrefix(pattern, "["), "]:"); ok {
		return "ssh -p " + port + " -T git@" + host
	}
	return "ssh -T git@" + pattern
}

// checkMiseLayers hace las comprobaciones de las capas de mise de `yoby open`,
// en orden: profile.experience_tool, con la lista de herramientas de la
// etiqueta de la imagen; profile.dotfile_conflict; las carpetas persistentes
// (profile.persist_unsupported y profile.persist_conflict), y
// mise.lock_missing, del proyecto y del perfil. upgradeTarget es el sufijo
// --target de la sugerencia de `experience upgrade` en un target remoto.
// Devuelve el aviso de las herramientas que comparten el perfil y el proyecto.
func checkMiseLayers(cat catalog.Catalog, proj catalog.Project, imageLabels map[string]string, wsID catalog.ID, upgradeTarget string) ([]string, error) {
	profile := cat.Profile().Mise()
	effective, err := effectiveProjectMise(proj, nil)
	if err != nil {
		return nil, err
	}
	projectMise := effective.Layer()
	conflicts := detectProfileExperienceConflicts(cat.Profile(), imageLabels)

	if len(conflicts.Tools) > 0 {
		remove := "quítala"
		if len(conflicts.Tools) > 1 {
			remove = "quítalas"
		}
		return nil, NewError(CategoryGeneral, "profile.experience_tool", fmt.Sprintf(
			"%s declara %s, que ya fija la experiencia; %s del perfil",
			profile.ConfigPath(), strings.Join(conflicts.Tools, ", "), remove))
	}

	// Después de las herramientas, los dotfiles (ADR-0016): el perfil no puede
	// reemplazar por completo un archivo al que la experiencia aplica defaults.
	if len(conflicts.Dotfiles) > 0 {
		return nil, NewError(CategoryGeneral, "profile.dotfile_conflict", fmt.Sprintf(
			"%s reemplaza por completo %s, al que la experiencia aplica defaults; para fijar solo tus claves, decláralo como edición: `\"<archivo>/<id>\" = { source = …, merge = true }`",
			profile.ConfigPath(), strings.Join(conflicts.Dotfiles, ", ")))
	}
	if err := persistConflictsError(conflicts, "yoby experience upgrade "+wsID.String()+upgradeTarget); err != nil {
		return nil, err
	}

	var missing []string
	describe := func(layer catalog.MiseLayer, source string, tools []string, fix string) string {
		if !layer.Lock().Exists() {
			return fmt.Sprintf("%s declara %s y no existe %s; ejecuta `%s`",
				source, strings.Join(tools, ", "), layer.LockPath(), fix)
		}
		return fmt.Sprintf("%s no tiene %s, que declara %s; ejecuta `%s`",
			layer.LockPath(), strings.Join(tools, ", "), source, fix)
	}
	if tools := workspace.MissingFromLock(projectMise); len(tools) > 0 {
		missing = append(missing, describe(projectMise, projectMiseSource(proj, effective, tools), tools, "yoby project lock "+proj.ID().String()))
	}
	if tools := workspace.MissingFromLock(profile); len(tools) > 0 {
		missing = append(missing, describe(profile, profile.ConfigPath(), tools, "yoby profile lock"))
	}
	if len(missing) > 0 {
		return nil, NewError(CategoryGeneral, "mise.lock_missing",
			"faltan herramientas en los lockfiles: "+strings.Join(missing, "; "))
	}

	var warnings []string
	if shared := workspace.SharedTools(profile.Config().Tools(), projectMise.Config().Tools()); len(shared) > 0 {
		warnings = append(warnings, fmt.Sprintf(
			"el perfil y el proyecto %s declaran %s; bajo /workspace se usa la versión del proyecto",
			proj.ID(), strings.Join(shared, ", ")))
	}
	return warnings, nil
}

// effectiveProjectMise compone la capa efectiva del proyecto (ADR-0019) con
// las tareas importadas renderizadas para el contenedor. unavailable son las
// tareas que no se pueden activar; `project lock` y las comprobaciones pasan
// nil porque solo miran las herramientas.
func effectiveProjectMise(proj catalog.Project, unavailable map[string]bool) (catalog.EffectiveProjectMise, error) {
	repo := proj.MiseImport().Source().Repository()
	eff, err := catalog.ComposeProjectMise(proj, unavailable, workspace.RenderImportedTask(repo))
	if err != nil {
		return catalog.EffectiveProjectMise{}, WrapError(CategoryGeneral, "mise.config_invalid", err.Error(), err)
	}
	return eff, nil
}

// projectMiseSource nombra de dónde vienen las herramientas: el TOML manual,
// el registro de la importación, o ambos.
func projectMiseSource(proj catalog.Project, eff catalog.EffectiveProjectMise, tools []string) string {
	imported := map[string]bool{}
	for _, t := range eff.Tools() {
		imported[t.Key()] = true
	}
	fromImport, fromManual := false, false
	for _, k := range tools {
		if imported[k] {
			fromImport = true
		} else {
			fromManual = true
		}
	}
	switch {
	case fromImport && fromManual:
		return proj.Mise().ConfigPath() + " con " + proj.MiseImport().Path()
	case fromImport:
		return proj.MiseImport().Path()
	}
	return proj.Mise().ConfigPath()
}

// openProjectMise observa el checkout del workspace, ya preparado y clonado, y
// arma la capa efectiva que publica `open`, con los archivos de imported/ y
// los avisos de la importación. Nunca modifica lo aprobado.
func openProjectMise(port targetPort, rootDir string, wsID catalog.ID, proj catalog.Project) (workspace.ProjectMise, []string, error) {
	obs := observeImport(port, rootDir, wsID, proj)
	assessment := workspace.AssessImport(wsID, proj, obs)
	eff, err := effectiveProjectMise(proj, assessment.Unavailable)
	if err != nil {
		return workspace.ProjectMise{}, nil, err
	}
	existing, err := port.ObserveImportedDir(rootDir, wsID)
	if err != nil {
		return workspace.ProjectMise{}, nil, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	repo := proj.MiseImport().Source().Repository()
	warnings := append(assessment.Warnings, workspace.ImportLayerWarnings(proj, eff)...)
	return workspace.ProjectMise{
		Layer:     eff.Layer(),
		Artifacts: workspace.ImportedArtifacts(repo, eff.Tasks(), assessment.Scripts),
		Existing:  existing,
	}, warnings, nil
}

type ProfileExperienceConflicts struct {
	Tools    []string `json:"tools,omitempty"`
	Dotfiles []string `json:"dotfiles,omitempty"`
	// PersistUnsupported son las carpetas persistentes del perfil cuya base
	// la experiencia no declara que prepara (ADR-0026).
	PersistUnsupported []string `json:"persist_unsupported,omitempty"`
	// PersistConflicts son las carpetas persistentes que son o contienen un
	// archivo con defaults de la experiencia.
	PersistConflicts []persistConflict `json:"persist_conflicts,omitempty"`
}

// persistConflict es una carpeta persistente del perfil y los archivos con
// defaults de la experiencia que coinciden con ella o están dentro.
type persistConflict struct {
	Dir      string   `json:"dir"`
	Defaults []string `json:"defaults"`
}

func (c persistConflict) String() string {
	return fmt.Sprintf("%s (con %s)", c.Dir, strings.Join(c.Defaults, ", "))
}

func detectProfileExperienceConflicts(profile catalog.Profile, labels map[string]string) ProfileExperienceConflicts {
	dotfiles, _ := experience.Dotfiles(labels)
	unsupported, conflicts := profilePersistConflicts(profile.Persist(), experience.PersistBases(labels), dotfiles)
	return ProfileExperienceConflicts{
		Tools:              workspace.ProfileExperienceConflicts(profile.Mise().Config().Tools(), experience.Tools(labels)),
		Dotfiles:           profileDotfileConflicts(profile.Dotfiles(), dotfiles),
		PersistUnsupported: unsupported,
		PersistConflicts:   conflicts,
	}
}

// profilePersistConflicts devuelve las carpetas persistentes cuya base la
// experiencia no prepara y las que son o contienen un archivo con defaults de
// la experiencia, comparando por componentes: ~/.config/lazy no contiene
// ~/.config/lazygit/config.yml (ADR-0026).
func profilePersistConflicts(dirs []catalog.PersistDir, bases, experienceDotfiles []string) ([]string, []persistConflict) {
	var unsupported []string
	var conflicts []persistConflict
	for _, d := range dirs {
		if !slices.Contains(bases, d.Base()) {
			unsupported = append(unsupported, d.Path())
		}
		dir := d.ContainerPath()
		var defaults []string
		for _, f := range experienceDotfiles {
			target := catalog.NormalizeDotfileTarget(f)
			if target == dir || strings.HasPrefix(target, dir+"/") {
				defaults = append(defaults, f)
			}
		}
		if len(defaults) > 0 {
			conflicts = append(conflicts, persistConflict{Dir: d.Path(), Defaults: defaults})
		}
	}
	return unsupported, conflicts
}

// persistConflictsError convierte los choques de las carpetas persistentes en
// profile.persist_unsupported o profile.persist_conflict, en ese orden.
// upgrade es el comando sugerido para actualizar la experiencia.
func persistConflictsError(conflicts ProfileExperienceConflicts, upgrade string) *Error {
	file := catalog.ProfileDir + "/" + catalog.ProfileYobyFile
	if len(conflicts.PersistUnsupported) > 0 {
		return NewError(CategoryGeneral, "profile.persist_unsupported", fmt.Sprintf(
			"%s declara %s como persistente, y la experiencia del workspace no prepara su base; ejecuta `%s`",
			file, strings.Join(conflicts.PersistUnsupported, ", "), upgrade))
	}
	if len(conflicts.PersistConflicts) > 0 {
		return NewError(CategoryGeneral, "profile.persist_conflict", fmt.Sprintf(
			"%s declara como persistente %s, donde la experiencia aplica defaults que quedarían pegados; quita esa carpeta del perfil o persiste otra",
			file, joinStrings(conflicts.PersistConflicts)))
	}
	return nil
}

func joinStrings[T fmt.Stringer](items []T) string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.String()
	}
	return strings.Join(out, ", ")
}

// profileDotfileConflicts devuelve, como los escribió el perfil, los archivos
// que el perfil reemplaza por completo y a los que la experiencia aplica
// defaults (spec capas, "Dotfiles del perfil sobre los defaults de la
// experiencia").
func profileDotfileConflicts(profile []catalog.Dotfile, experienceDotfiles []string) []string {
	defaults := map[string]bool{}
	for _, d := range experienceDotfiles {
		defaults[catalog.NormalizeDotfileTarget(d)] = true
	}
	var out []string
	for _, d := range profile {
		if d.Kind() == catalog.DotfileReplace && defaults[d.Target()] {
			out = append(out, d.DisplayTarget())
		}
	}
	return out
}

// layersDiagnosticLines es cuántas líneas de la salida de mise lleva el
// mensaje de un fallo al aplicar las capas.
const layersDiagnosticLines = 10

// mapLayersError traduce el fallo del plan de las capas: el paso de la
// instalación da mise.install_failed y el de los dotfiles mise.apply_failed,
// con las últimas líneas de la salida de mise.
func mapLayersError(err error, wsID catalog.ID, proj catalog.Project) error {
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", formatWorkspaceApplyError(err), err)
	}
	diagnostic := formatWorkspaceApplyError(err)
	var cmdErr *local.CommandError
	if errors.As(err, &cmdErr) {
		if tail := cmdErr.Tail(layersDiagnosticLines); tail != "" {
			diagnostic = tail
		}
	}
	var stepErr *local.StepError
	if errors.As(err, &stepErr) && stepErr.Index == workspace.LayersApplyStep {
		return WrapError(CategoryGeneral, "mise.apply_failed", fmt.Sprintf(
			"no se pudieron aplicar los dotfiles del perfil en %s:\n%s", wsID, diagnostic), err)
	}
	return WrapError(CategoryGeneral, "mise.install_failed", fmt.Sprintf(
		"no se pudieron instalar las herramientas de las capas de mise en %s:\n%s\n"+
			"Si a un lockfile le falta una herramienta, ejecuta `yoby project lock %s` o `yoby profile lock`.",
		wsID, diagnostic, proj.ID()), err)
}

// applyTargetPlan aplica un plan del target de `open`: un fallo de la
// limpieza posterior (CleanupError) no lo hace fallar y queda como aviso.
func applyTargetPlan(ctx context.Context, deps openDeps, p plan.Plan, warnings *[]string) error {
	if err := deps.port().Apply(ctx, p); err != nil {
		var cleanErr *local.CleanupError
		if !errors.As(err, &cleanErr) {
			return mapTargetApplyError(err)
		}
		*warnings = append(*warnings, cleanErr.Error())
	}
	return nil
}

func mapTargetApplyError(err error) error {
	if errors.Is(err, local.ErrPassphraseRequired) {
		return WrapError(CategoryGeneral, "identity.passphrase_required", formatWorkspaceApplyError(err), err)
	}
	// Docker dejó de responder durante compose up: el mensaje conserva los
	// fallos de limpieza.
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", formatWorkspaceApplyError(err), err)
	}
	return WrapError(CategoryGeneral, "workspace.open_failed", formatWorkspaceApplyError(err), err)
}

func mapContainerLookupError(err error) error {
	if errors.Is(err, local.ErrDockerUnsupportedEngine) {
		return WrapError(CategoryGeneral, "docker.unsupported_engine", err.Error(), err)
	}
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	return WrapError(CategoryGeneral, "docker.error", err.Error(), err)
}

// toWorkspaceContainers convierte lo observado en Docker al tipo del núcleo.
func toWorkspaceContainers(infos []local.ContainerInfo) []workspace.Container {
	out := make([]workspace.Container, 0, len(infos))
	for _, c := range infos {
		out = append(out, toWorkspaceContainer(c))
	}
	return out
}

func toWorkspaceContainer(c local.ContainerInfo) workspace.Container {
	return workspace.Container{ID: c.ID, ImageID: c.ImageID, Labels: c.Labels, Running: c.Running, Health: c.Health}
}

// pickCurrentContainer elige, entre los contenedores del proyecto, uno en
// marcha o, si no hay, el primero.
func pickCurrentContainer(containers []local.ContainerInfo) *local.ContainerInfo {
	for i := range containers {
		if containers[i].Running {
			return &containers[i]
		}
	}
	if len(containers) > 0 {
		return &containers[0]
	}
	return nil
}

// profileLockName es el nombre del candado del perfil del target en la carpeta
// de locks (<target>-_perfil.lock). El guion bajo no es válido en un ID, así
// que no choca con el lock de ningún workspace.
const profileLockName = "_perfil"

// agentLockName es el candado del agente de un perfil: su clave es la
// carpeta del agente (design.md decisiones 6 y 8).
const agentLockName = "_agente"

// openBeforeLockHook, si no es nil, corre justo antes de que open tome la
// exclusión del workspace. Solo para tests.
var openBeforeLockHook func()

// syncProfile deja user/profile/ igual que el perfil del catálogo. Toma el
// candado del perfil del target (esperando a que lo suelte otra apertura),
// observa user/profile/ y aplica el plan, todo antes de soltarlo: sin él, una
// apertura de otro workspace podría ver el temporal de una escritura atómica y
// fallar al leerlo o borrarlo antes de su rename.
func syncProfile(ctx context.Context, deps openDeps, targetID, rootDir string, want workspace.Tree) error {
	port := deps.port()
	release, err := port.LockShared(ctx, rootDir, profileLockName)
	if err != nil {
		return err
	}
	defer release()
	have, err := port.ObserveProfile(rootDir)
	if err != nil {
		return WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := port.Apply(ctx, workspace.PlanProfileSync(rootDir, want, have)); err != nil {
		return mapTargetApplyError(err)
	}
	return nil
}

// observeCatalogProfile lee el perfil del catálogo, en el host.
func observeCatalogProfile(catalogDir string) (workspace.Tree, error) {
	return workspace.ObserveTree(filepath.Join(catalogDir, catalog.ProfileDir), workspace.SkipGitkeep)
}

// checkIdentityKeys comprueba que cada llave privada del perfil exista y sea
// un archivo, con los diagnósticos `identity.key_not_found` e
// `identity.invalid_key`.
func checkIdentityKeys(identityID catalog.ID, keys []string) error {
	for _, k := range keys {
		info, statErr := os.Stat(k)
		if statErr != nil {
			return WrapError(CategoryGeneral, "identity.key_not_found",
				fmt.Sprintf("no existe la llave privada %s declarada para la identidad %q", k, identityID), statErr)
		}
		if info.IsDir() {
			return NewError(CategoryGeneral, "identity.invalid_key",
				fmt.Sprintf("la ruta de llave %s es un directorio, no un archivo", k))
		}
	}
	return nil
}

// pathKeys son los atajos de rutas de la ventana de kitty, ya resueltos con
// los valores por defecto (ADR-0031): uno vacío está desactivado.
func pathKeys(i config.Interaction) map[config.KeyAction]config.KittyKey {
	out := make(map[config.KeyAction]config.KittyKey, len(config.KeyActions))
	for _, a := range config.KeyActions {
		out[a] = i.Key(a)
	}
	return out
}
