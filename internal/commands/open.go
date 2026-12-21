package commands

import (
	"context"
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
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// OpenOptions agrupa los parámetros de `yoby open <ws> [--here] [--recreate]`.
type OpenOptions struct {
	Workspace string
	Here      bool
	Recreate  bool
	Progress  io.Writer
}

// OpenContainerResult resume el contenedor resultante de `yoby open`.
type OpenContainerResult struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// OpenResult describe el resultado exitoso de `yoby open`.
type OpenResult struct {
	Workspace   string              `json:"workspace"`
	Target      string              `json:"target"`
	Container   OpenContainerResult `json:"container"`
	ClonedRepos []string            `json:"cloned_repositories"`
	Terminal    string              `json:"terminal,omitempty"`
	Warnings    []string            `json:"warnings"`
	here        bool
}

// Text devuelve la representación legible para personas del resultado de `yoby open`.
// Con --here, la terminal ya volvió de la sesión interactiva y no se imprime resumen extra.
func (r OpenResult) Text() string {
	if r.here {
		return ""
	}
	var b strings.Builder
	stateDesc := r.Container.State
	switch r.Container.State {
	case "created":
		stateDesc = "creado"
	case "started":
		stateDesc = "arrancado"
	case "running":
		stateDesc = "en marcha"
	}
	fmt.Fprintf(&b, "Workspace %s abierto en el target %s", r.Workspace, r.Target)
	if r.Container.ID != "" {
		shortID := r.Container.ID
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
}

// AttachResult es el resultado vacío de `yoby attach` (termina con código 0 sin salida extra).
type AttachResult struct{}

func (AttachResult) Text() string { return "" }

// openDeps centraliza las observaciones y aplicadores de Open, Attach y Lanes
// para poder probar toda la orquestación sin Docker ni terminales reales.
type openDeps struct {
	targetApplier         planApplier
	hostApplier           planApplier
	hasInteractiveTTY     func() bool
	detectTerminals       func() local.InstalledTerminals
	dockerCheck           func(ctx context.Context) error
	dockerCheckCompose    func(ctx context.Context) error
	dockerInspectImage    func(ctx context.Context, imageRef string) (string, error)
	dockerImageDetails    func(ctx context.Context, imageRef string) (local.ImageInfo, error)
	dockerReadImageFile   func(ctx context.Context, imageRef, file string) ([]byte, error)
	dockerFindContainers  func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error)
	dockerExec            func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error)
	dockerExecStream      func(ctx context.Context, container, user, workDir string, env map[string]string, stdout io.Writer, args ...string) error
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
	agentIsAlive        func(ctx context.Context, socketPath string) bool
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
	if err := catalog.ValidateLocalRefs(cat, localCfg); err != nil {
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

	// 4. La terminal (ANTES que Docker, según specs/workspaces "Comprobaciones antes de abrir").
	var termChoice terminal.Choice
	if opts.Here {
		if !deps.hasInteractiveTTY() {
			return OpenResult{}, NewError(CategoryGeneral, "terminal.required",
				"se requiere una terminal interactiva en la entrada y la salida estándar para usar --here")
		}
	} else {
		installed := deps.detectTerminals()
		choice, termErr := terminal.Choose(localCfg.Terminal, terminal.Installed{
			KittyPath:   installed.KittyPath,
			GhosttyPath: installed.GhosttyPath,
		})
		if termErr != nil {
			var nf *terminal.NotFoundError
			if errors.As(termErr, &nf) {
				return OpenResult{}, WrapError(CategoryGeneral, "terminal.not_found", termErr.Error(), termErr)
			}
			var nc *terminal.NotConfiguredError
			if errors.As(termErr, &nc) {
				return OpenResult{}, WrapError(CategoryGeneral, "terminal.not_configured", termErr.Error(), termErr)
			}
			return OpenResult{}, WrapError(CategoryGeneral, "terminal.error", termErr.Error(), termErr)
		}
		termChoice = choice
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
	var linkPath string
	if !isRemote {
		if _, linkPath, err = identity.ValidateSocketPath(agentDir); err != nil {
			return OpenResult{}, WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
		}
	}

	// 7. Llaves del perfil (SOLO si faltan repositorios por clonar).
	var expandedKeys []string
	missingRepos := obs.MissingReposCount(proj)
	if missingRepos > 0 {
		// En remoto, el largo del socket del host va antes que las llaves
		// («Comprobaciones antes de abrir»).
		if isRemote {
			if err := checkHostAgentSocket(deps.hostAgentDeps(), ws.Identity()); err != nil {
				return OpenResult{}, err
			}
		}
		keys, keyErr := identity.ResolveKeys(ws.Identity(), localCfg, homeDir)
		if keyErr != nil {
			if errors.Is(keyErr, identity.ErrNoKeys) {
				return OpenResult{}, WrapError(CategoryGeneral, "identity.no_keys", keyErr.Error(), keyErr)
			}
			return OpenResult{}, WrapError(CategoryGeneral, "identity.invalid", keyErr.Error(), keyErr)
		}
		if err := checkIdentityKeys(ws.Identity(), keys); err != nil {
			return OpenResult{}, err
		}
		expandedKeys = keys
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
	if err := checkOpenLanesCompatibility(ctx, deps, wsID, wsDir, repoFormat, image, existing, opts.Recreate); err != nil {
		return OpenResult{}, err
	}

	// 12. Capas de mise (ADR-0014), antes de modificar nada: el perfil no
	// redeclara herramientas de la experiencia, los lockfiles están al día y,
	// si el perfil y el proyecto comparten herramientas, se avisa.
	warnings := []string{}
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

	sshConfigDir := filepath.Join(port.TempDir(), "yoby-ssh-"+randomSuffix())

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

	// El candado del agente, con espera y después de la exclusión del
	// workspace, cubre desde observar si el agente vive hasta que la
	// preparación lo detiene (design.md decisión 6).
	// En remoto, la sesión del agente del host (con su candado) y el
	// reenvío hacia el target cubren el clonado.
	agentAlive := false
	releaseAgent := func() {}
	var cloneEnv map[string]string
	var hostAgent *hostAgentSession
	var fwd *agentForward
	closeAgent := func() error {
		var err error
		if fwd != nil {
			err = fwd.Close()
			fwd = nil
		}
		if hostAgent != nil {
			_ = hostAgent.Close()
			hostAgent = nil
		}
		return err
	}
	defer func() { _ = closeAgent() }()
	if missingRepos > 0 && isRemote {
		rt, _ := port.(*remoteTarget)
		if hostAgent, err = startHostAgentSession(ctx, deps.hostAgentDeps(), ws.Identity(), expandedKeys); err != nil {
			return OpenResult{}, mapTargetApplyError(err)
		}
		if fwd, err = openAgentForward(ctx, port, rt.runner, rt.alias, hostAgent.LinkPath); err != nil {
			return OpenResult{}, err
		}
		cloneEnv = fwd.Dir.GitEnv
	} else if missingRepos > 0 {
		release, err := port.LockShared(ctx, agentDir, agentLockName)
		if err != nil {
			return OpenResult{}, err
		}
		agentReleased := false
		releaseAgent = func() {
			if !agentReleased {
				agentReleased = true
				release()
			}
		}
		defer releaseAgent()
		agentAlive = deps.agentIsAlive(ctx, linkPath)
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
		AgentAlive:     agentAlive,
		IdentityKeys:   expandedKeys,
		SSHConfigDir:   sshConfigDir,
		HomeDir:        targetHome,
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

	// Primera fase: estructura (y el registro de la experiencia, si faltaba) y
	// clonado de los repositorios que faltan. Si un clon falla, no se publica
	// la capa nueva ni se levanta compose.
	prepare := plan.Plan{Steps: planRes.Plan.Steps[:planRes.PrepareSteps], AlwaysSteps: planRes.Plan.AlwaysSteps}
	if stored.Current().ID() == "" {
		structure := plan.Plan{Steps: prepare.Steps[:planRes.StructureSteps]}
		if err := port.Apply(ctx, structure); err != nil {
			return OpenResult{}, mapTargetApplyError(err)
		}
		if err := writeWorkspaceExperience(ctx, port, wsDir, stored.Upgrade(image.Identity)); err != nil {
			return OpenResult{}, invalidWorkspaceExperience(wsID, err)
		}
		prepare.Steps = prepare.Steps[planRes.StructureSteps:]
	}
	if len(prepare.Steps) > 0 || len(prepare.AlwaysSteps) > 0 {
		applyPrepare := func(ctx context.Context) error { return applyTargetPlan(ctx, deps, prepare, &warnings) }
		var err error
		if fwd != nil {
			err = fwd.Run(ctx, applyPrepare)
		} else {
			err = applyPrepare(ctx)
		}
		if err != nil {
			return OpenResult{}, err
		}
	}
	// El reenvío, el agente del host y el candado del agente terminan con el
	// clonado, antes de Compose. Un corte al cerrar el reenvío se informa
	// como tal.
	closeErr := findTransport(closeAgent())
	releaseAgent()
	if closeErr != nil {
		return OpenResult{}, closeErr
	}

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
	}))
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}
	if err := applyTargetPlan(ctx, deps, publish, &warnings); err != nil {
		return OpenResult{}, err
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
			return OpenResult{}, mapLayersError(err, wsID, proj)
		}
	} else {
		warnings = append(warnings, fmt.Sprintf(
			"las capas de mise no se aplicaron porque el contenedor de %s usa otra imagen de experiencia; ejecuta `yoby open %s --recreate` para recrearlo",
			wsID, wsID,
		))
	}

	clonedNames := make([]string, 0, len(planRes.ClonedRepos))
	for _, r := range planRes.ClonedRepos {
		clonedNames = append(clonedNames, r.Name)
	}

	// Plan del host: conectarse en la terminal actual (--here) o abrir ventana nueva.
	if opts.Here {
		// Los avisos de la importación de mise y los de la identidad de git
		// (lectura del host y experiencia que no la incluye), antes de la
		// sesión interactiva.
		if opts.Progress != nil {
			for _, w := range importWarnings {
				_, _ = fmt.Fprintln(opts.Progress, "Aviso: "+w)
			}
			for _, w := range envWarnings {
				_, _ = fmt.Fprintln(opts.Progress, "Aviso: "+w)
			}
			if gitWarning != "" {
				_, _ = fmt.Fprintln(opts.Progress, "Aviso: "+gitWarning)
			}
		}
		// Soltar el lock antes de bloquear en la sesión interactiva de zellij.
		releaseLock()
		if err := attachWorkspace(ctx, deps, port, workspace.PlanAttach(ready.ID, wsID, proj, cat.Profile().DeploysZellijConfig(), deps.hostTerminalEnv())); err != nil {
			return OpenResult{}, err
		}
		return OpenResult{
			Workspace:   wsID.String(),
			Target:      ws.Target().String(),
			Container:   OpenContainerResult{ID: ready.ID, State: containerState},
			ClonedRepos: clonedNames,
			Warnings:    warnings,
			here:        true,
		}, nil
	}

	yobyExec, err := deps.executable()
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "terminal.launch_failed",
			fmt.Sprintf("no se pudo determinar la ruta del ejecutable yoby: %v", err), err)
	}
	hostPlan := terminal.PlanLaunch(termChoice, wsID, yobyExec, pathKeys(localCfg.Interaction))
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "terminal.launch_failed", formatWorkspaceApplyError(err), err)
	}

	return OpenResult{
		Workspace:   wsID.String(),
		Target:      ws.Target().String(),
		Container:   OpenContainerResult{ID: ready.ID, State: containerState},
		ClonedRepos: clonedNames,
		Terminal:    string(termChoice.Name),
		Warnings:    warnings,
	}, nil
}

func attachAt(ctx context.Context, catalogDir, localFile string, opts AttachOptions, deps openDeps) (_ AttachResult, err error) {
	defer func() { err = preferTransport(err) }()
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
	if err := catalog.ValidateLocalRefs(cat, localCfg); err != nil {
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

	port, resolvedTarget, err := connectAnyTarget(ctx, resolvedTarget, deps.localTarget())
	if err != nil {
		return AttachResult{}, err
	}
	defer port.Close()
	deps.target = port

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

	if err := attachWorkspace(ctx, deps, port, workspace.PlanAttach(ready.ID, wsID, proj, cat.Profile().DeploysZellijConfig(), deps.hostTerminalEnv())); err != nil {
		return AttachResult{}, err
	}
	return AttachResult{}, nil
}

// attachWorkspace conecta la terminal con la sesión del workspace: en la
// máquina actual, con el plan del host; en un target remoto, cierra antes la
// conexión del protocolo y se conecta por `ssh -t` (design.md decisión 7).
func attachWorkspace(ctx context.Context, deps openDeps, port targetPort, hostPlan plan.Plan) error {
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

// hostAgentDeps son las dependencias del agente del host de un clonado
// remoto, con el aplicador y los candados de la máquina actual.
func (d openDeps) hostAgentDeps() hostAgentDeps {
	base := d.workspaceLockBase
	if base == "" {
		base = defaultWorkspaceLockBase()
	}
	return hostAgentDeps{
		applier:    d.hostApplier,
		lockBase:   base,
		runtimeDir: os.Getenv("XDG_RUNTIME_DIR"),
		uid:        os.Getuid(),
		alive:      d.agentIsAlive,
	}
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

type profileExperienceConflicts struct {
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

func detectProfileExperienceConflicts(profile catalog.Profile, labels map[string]string) profileExperienceConflicts {
	dotfiles, _ := experience.Dotfiles(labels)
	unsupported, conflicts := profilePersistConflicts(profile.Persist(), experience.PersistBases(labels), dotfiles)
	return profileExperienceConflicts{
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
func persistConflictsError(conflicts profileExperienceConflicts, upgrade string) *Error {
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
