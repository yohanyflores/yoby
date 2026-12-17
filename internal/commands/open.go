package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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
	readGlobalGitIdentity func(ctx context.Context) (local.GitRelayIdentity, error)
	openGitRelay          func(ctx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error)
	gitListWorktrees      func(ctx context.Context, repoDir string) ([]local.WorktreeEntry, error)
	gitResolveCommit      func(ctx context.Context, repoDir, rev string) (string, error)
	gitLookupRef          func(ctx context.Context, repoDir, fullRef string) (string, bool, error)
	gitInspectStatus      func(ctx context.Context, worktreeDir string) (local.WorktreeStatus, error)
	gitInspectPaths       func(ctx context.Context, worktreeDir string) (local.WorktreeGitPaths, error)
	gitWorktreeMissing    func(ctx context.Context, repoDir, worktreeDir string) (bool, error)
	agentIsAlive          func(ctx context.Context, socketPath string) bool
	executable            func() (string, error)
	ownerUID              int
	ownerGID              int
	publishedImage        string
	workspaceLockBase     string
	readyWaitTimeout      time.Duration
	readyPollInterval     time.Duration
	sessionStopTimeout    time.Duration
	sessionPollInterval   time.Duration
}

func defaultOpenDeps() openDeps {
	exec := local.NewExecutor()
	return openDeps{
		targetApplier:         exec,
		hostApplier:           exec,
		hasInteractiveTTY:     local.HasInteractiveTerminal,
		detectTerminals:       local.DetectTerminals,
		dockerCheck:           local.DockerCheckAvailable,
		dockerCheckCompose:    local.DockerCheckCompose,
		dockerInspectImage:    local.DockerInspectImageID,
		dockerImageDetails:    local.DockerInspectImage,
		dockerReadImageFile:   local.DockerReadImageFile,
		dockerFindContainers:  local.DockerFindContainersByLabels,
		dockerExec:            local.DockerExec,
		readGlobalGitIdentity: local.ReadGlobalGitIdentity,
		openGitRelay:          local.OpenGitRelaySession,
		gitListWorktrees:      local.GitListWorktrees,
		gitResolveCommit:      local.GitResolveCommit,
		gitLookupRef:          local.GitLookupRef,
		gitInspectStatus:      local.GitInspectWorktreeStatus,
		gitInspectPaths:       local.GitInspectWorktreeGitPaths,
		gitWorktreeMissing:    local.GitWorktreeCheckoutMissing,
		agentIsAlive:          local.AgentIsAlive,
		executable:            os.Executable,
		ownerUID:              os.Getuid(),
		ownerGID:              os.Getgid(),
		publishedImage:        experience.PublishedImage,
		workspaceLockBase:     filepath.Join("/tmp", fmt.Sprintf("yoby-%d", os.Getuid())),
		readyWaitTimeout:      65 * time.Second,
		readyPollInterval:     200 * time.Millisecond,
		sessionStopTimeout:    5 * time.Second,
		sessionPollInterval:   50 * time.Millisecond,
	}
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

func openAt(ctx context.Context, catalogDir, localFile string, opts OpenOptions, deps openDeps) (OpenResult, error) {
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

	// 3. El target es la máquina actual.
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "config.paths_error",
			fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}
	resolvedTarget := target.Resolve(tgt, localCfg, homeDir)
	switch resolvedTarget.Kind {
	case target.KindRemote:
		return OpenResult{}, NewError(CategoryGeneral, "target.remote_unsupported", resolvedTarget.Reason)
	case target.KindUnreachable:
		return OpenResult{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}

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

	// 5. Permisos de la raíz y observación de repositorios faltantes (solo lectura).
	// Primero los permisos de la raíz, que no dependen de lo que haya dentro.
	if info, statErr := os.Stat(resolvedTarget.RootDir); statErr == nil && info.IsDir() {
		if err := workspace.ValidateRootObservation(resolvedTarget.RootDir, true, true, info.Mode().Perm()); err != nil {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
	}
	// Antes de observar los repositorios, las carpetas del workspace no pueden ser enlaces ni archivos: la preparación, el
	// clonado y .yoby/ escriben por ruta (ADR-0019). El contenedor no controla las carpetas madre de esos puntos de
	// montaje, así que no puede dejar ahí un enlace (ADR-0022, «Alcance»).
	if err := workspace.CheckWorkspacePaths(resolvedTarget.RootDir, wsID); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	obs, err := workspace.ObserveForOpen(resolvedTarget.RootDir, wsDir, proj)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := workspace.ValidateRootObservation(resolvedTarget.RootDir, obs.RootExists, obs.RootIsDir, obs.RootPerm); err != nil {
		if errors.Is(err, workspace.ErrInsecureRoot) {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.invalid_root", err.Error(), err)
	}

	// 6. Largo de la ruta del socket del agente.
	agentDir := resolvedTarget.SSHAgentDir(ws.Identity())
	_, linkPath, err := identity.ValidateSocketPath(agentDir)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
	}

	// 7. Llaves del perfil (SOLO si faltan repositorios por clonar).
	var expandedKeys []string
	agentAlive := false
	missingRepos := obs.MissingReposCount(proj)
	if missingRepos > 0 {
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
		agentAlive = deps.agentIsAlive(ctx, linkPath)
	}

	// Tomar el lock exclusivo no bloqueante del workspace en el host antes de modificar nada.
	project := workspace.ComposeProjectName(deps.ownerUID, wsID)
	lockFile, err := acquireWorkspaceLock(deps.workspaceLockBase, project, os.Getuid())
	if err != nil {
		return OpenResult{}, err
	}
	lockReleased := false
	releaseLock := func() {
		if !lockReleased && lockFile != nil {
			lockReleased = true
			_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
			_ = lockFile.Close()
		}
	}
	defer releaseLock()

	stored, err := readWorkspaceExperience(wsDir, wsID)
	if err != nil {
		return OpenResult{}, err
	}

	// 8. Docker responde.
	if err := deps.dockerCheck(ctx); err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return OpenResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	// 9. El plugin de compose responde.
	if err := deps.dockerCheckCompose(ctx); err != nil {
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
	image, err := workspaceExperienceForOpen(ctx, imageDeps{
		applier:   deps.targetApplier,
		inspect:   deps.dockerInspectImage,
		details:   deps.dockerImageDetails,
		readFile:  deps.dockerReadImageFile,
		published: deps.publishedImage,
		progress:  opts.Progress,
	}, localCfg.Experience, wsID, stored, existing)
	if err != nil {
		return OpenResult{}, err
	}
	imageRef, imageID, imageLabels := image.Identity.Ref(), image.Identity.ID(), image.Labels

	// Compatibilidad del contenedor y de la experiencia con worktrees relativos
	// y el montaje `/workspace/lanes` (ADR-0017), antes de sincronizar el perfil,
	// confirmar el registro o arrancar Compose.
	repoFormat, err := observeWorkspaceReposFormat(resolvedTarget.RootDir, wsID)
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
	layerWarnings, err := checkMiseLayers(cat, proj, imageLabels)
	if err != nil {
		return OpenResult{}, err
	}
	warnings = append(warnings, layerWarnings...)
	if (stored.Current().ID() != "" || existing != nil) && anotherExperienceAvailable(ctx, deps, localCfg.Experience, image.Identity) {
		warnings = append(warnings, fmt.Sprintf(
			"hay otra experiencia disponible para %s; ejecuta `yoby experience upgrade %s` para revisarla", wsID, wsID))
	}
	profileCatalog, err := workspace.ObserveTree(filepath.Join(catalogDir, catalog.ProfileDir), workspace.SkipGitkeep)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}

	sshConfigDir := filepath.Join(os.TempDir(), "yoby-ssh-"+randomSuffix())

	// Orígenes de los repos que faltan: un local relativo se resuelve contra
	// la carpeta actual y uno dentro de workspaces/ se rechaza antes de
	// modificar nada (ADR-0021).
	origins, err := resolveCloneOrigins(proj.Repositories(), func(name string) bool { return !obs.ExistingRepos[name] }, resolvedTarget.RootDir)
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}

	// Copia del perfil en user/profile/, que comparten todos los workspaces
	// del target: se observa y se aplica con el candado del perfil tomado.
	if err := syncProfile(ctx, deps, ws.Target().String(), resolvedTarget.RootDir, profileCatalog); err != nil {
		return OpenResult{}, err
	}

	legacyRef := ""
	if existing != nil {
		legacyRef = existing.ImageRef
	}
	planRes, err := workspace.PlanOpen(workspace.OpenPlanInput{
		Workspace:      ws,
		Project:        proj,
		Target:         resolvedTarget,
		Observation:    obs,
		OwnerUID:       deps.ownerUID,
		OwnerGID:       deps.ownerGID,
		ImageRef:       imageRef,
		LegacyImageRef: legacyRef,
		AgentAlive:     agentAlive,
		IdentityKeys:   expandedKeys,
		SSHConfigDir:   sshConfigDir,
		HomeDir:        homeDir,
		Recreate:       opts.Recreate,
		Origins:        origins,
		CloneNonce:     randomSuffix(),
	})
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
		if err := deps.targetApplier.Apply(ctx, structure); err != nil {
			return OpenResult{}, mapTargetApplyError(err)
		}
		if err := writeWorkspaceExperience(ctx, deps.targetApplier, wsDir, stored.Upgrade(image.Identity)); err != nil {
			return OpenResult{}, invalidWorkspaceExperience(wsID, err)
		}
		prepare.Steps = prepare.Steps[planRes.StructureSteps:]
	}
	if len(prepare.Steps) > 0 || len(prepare.AlwaysSteps) > 0 {
		if err := applyTargetPlan(ctx, deps, prepare, &warnings); err != nil {
			return OpenResult{}, err
		}
	}

	// Segunda fase: con el checkout ya clonado, se observa la importación de
	// mise y se publican las capas y compose.
	projectMise, importWarnings, err := openProjectMise(resolvedTarget.RootDir, wsID, proj)
	if err != nil {
		return OpenResult{}, err
	}
	warnings = append(warnings, importWarnings...)
	publish, err := workspace.PlanOpenPublish(workspace.OpenPlanInput{
		Workspace:      ws,
		Project:        proj,
		Target:         resolvedTarget,
		OwnerUID:       deps.ownerUID,
		OwnerGID:       deps.ownerGID,
		ImageRef:       imageRef,
		LegacyImageRef: legacyRef,
		Recreate:       opts.Recreate,
		Mise:           &projectMise,
	})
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
		if err := deps.targetApplier.Apply(ctx, layersPlan); err != nil {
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
		// Los avisos de la importación de mise, antes de la sesión interactiva.
		if opts.Progress != nil {
			for _, w := range importWarnings {
				_, _ = fmt.Fprintln(opts.Progress, "Aviso: "+w)
			}
		}
		// Soltar el lock antes de bloquear en la sesión interactiva de zellij.
		releaseLock()
		hostPlan := workspace.PlanAttach(ready.ID, wsID, proj)
		if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.attach_failed", formatWorkspaceApplyError(err), err)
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
	hostPlan := terminal.PlanLaunch(termChoice, wsID, yobyExec)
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

func attachAt(ctx context.Context, catalogDir, localFile string, opts AttachOptions, deps openDeps) (AttachResult, error) {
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
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "config.paths_error",
			fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}
	resolvedTarget := target.Resolve(tgt, localCfg, homeDir)
	switch resolvedTarget.Kind {
	case target.KindRemote:
		return AttachResult{}, NewError(CategoryGeneral, "target.remote_unsupported", resolvedTarget.Reason)
	case target.KindUnreachable:
		return AttachResult{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}

	// 4. Terminal interactiva (stdin y stdout).
	if !deps.hasInteractiveTTY() {
		return AttachResult{}, NewError(CategoryGeneral, "terminal.required",
			"se requiere una terminal interactiva en la entrada y la salida estándar para conectarse a un workspace")
	}

	// 5. Docker disponible.
	if err := deps.dockerCheck(ctx); err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return AttachResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		return AttachResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	// 6. Contenedor propio, en marcha y listo.
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	project := workspace.ComposeProjectName(deps.ownerUID, wsID)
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

	hostPlan := workspace.PlanAttach(ready.ID, wsID, proj)
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "workspace.attach_failed", formatWorkspaceApplyError(err), err)
	}
	return AttachResult{}, nil
}

// checkMiseLayers hace las comprobaciones de las capas de mise de `yoby open`,
// en orden: profile.experience_tool, con la lista de herramientas de la
// etiqueta de la imagen, y mise.lock_missing, del proyecto y del perfil.
// Devuelve el aviso de las herramientas que comparten el perfil y el proyecto.
func checkMiseLayers(cat catalog.Catalog, proj catalog.Project, imageLabels map[string]string) ([]string, error) {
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
func openProjectMise(rootDir string, wsID catalog.ID, proj catalog.Project) (workspace.ProjectMise, []string, error) {
	obs := workspace.ObserveImport(rootDir, wsID, proj)
	assessment := workspace.AssessImport(wsID, proj, obs)
	eff, err := effectiveProjectMise(proj, assessment.Unavailable)
	if err != nil {
		return workspace.ProjectMise{}, nil, err
	}
	existing, err := workspace.ObserveImportedDir(rootDir, wsID)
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
}

func detectProfileExperienceConflicts(profile catalog.Profile, labels map[string]string) profileExperienceConflicts {
	dotfiles, _ := experience.Dotfiles(labels)
	return profileExperienceConflicts{
		Tools:    workspace.ProfileExperienceConflicts(profile.Mise().Config().Tools(), experience.Tools(labels)),
		Dotfiles: profileDotfileConflicts(profile.Dotfiles(), dotfiles),
	}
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
	if err := deps.targetApplier.Apply(ctx, p); err != nil {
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

func workspaceLockPath(targetID, wsID string, uid int) (lockPath string, fallbackBaseDir string) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		locksDir := filepath.Join(filepath.Clean(xdg), "yoby", "locks")
		return filepath.Join(locksDir, fmt.Sprintf("%s-%s.lock", targetID, wsID)), ""
	}
	baseDir := filepath.Join(os.TempDir(), fmt.Sprintf("yoby-%d", uid))
	locksDir := filepath.Join(baseDir, "locks")
	return filepath.Join(locksDir, fmt.Sprintf("%s-%s.lock", targetID, wsID)), baseDir
}

// ensureOwnedPrivateDir verifica con Lstat que dir sea un directorio real (no un enlace),
// propiedad de uid y con permisos exactos 0700; si no existe, lo crea con 0700.
func ensureOwnedPrivateDir(dir string, uid int) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return WrapError(CategoryGeneral, "workspace.lock_failed",
				fmt.Sprintf("no se pudo inspeccionar el directorio de locks %s: %v", dir, err), err)
		}
		if mkErr := os.Mkdir(dir, 0o700); mkErr != nil {
			if !errors.Is(mkErr, os.ErrExist) {
				return WrapError(CategoryGeneral, "workspace.lock_failed",
					fmt.Sprintf("no se pudo crear el directorio de locks %s: %v", dir, mkErr), mkErr)
			}
			// Otra ejecución lo creó en paralelo: validar lo que quedó en disco.
			info, err = os.Lstat(dir)
			if err != nil {
				return WrapError(CategoryGeneral, "workspace.lock_failed",
					fmt.Sprintf("no se pudo inspeccionar el directorio de locks %s: %v", dir, err), err)
			}
		} else {
			return nil
		}
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("el directorio de respaldo de locks %s no puede ser un enlace simbólico", dir))
	}
	if !info.IsDir() {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("la ruta de respaldo de locks %s no es un directorio", dir))
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != uid {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("el directorio de respaldo de locks %s no pertenece al usuario actual (UID %d)", dir, uid))
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("el directorio de respaldo de locks %s tiene permisos %04o (debe ser 0700)", dir, perm))
	}
	return nil
}

// profileLockName es el nombre del candado del perfil del target en la carpeta
// de locks (<target>-_perfil.lock). El guion bajo no es válido en un ID, así
// que no choca con el lock de ningún workspace.
const profileLockName = "_perfil"

// syncProfile deja user/profile/ igual que el perfil del catálogo. Toma el
// candado del perfil del target (esperando a que lo suelte otra apertura),
// observa user/profile/ y aplica el plan, todo antes de soltarlo: sin él, una
// apertura de otro workspace podría ver el temporal de una escritura atómica y
// fallar al leerlo o borrarlo antes de su rename.
func syncProfile(ctx context.Context, deps openDeps, targetID, rootDir string, want workspace.Tree) error {
	lockFile, err := acquireLockFile(targetID, profileLockName, deps.ownerUID, true)
	if err != nil {
		return err
	}
	defer func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}()
	have, err := workspace.ObserveTree(workspace.ProfileDir(rootDir), nil)
	if err != nil {
		return WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := deps.targetApplier.Apply(ctx, workspace.PlanProfileSync(rootDir, want, have)); err != nil {
		return mapTargetApplyError(err)
	}
	return nil
}

// releaseWorkspaceLock suelta el candado que tomó acquireWorkspaceLock y
// cierra su archivo.
func releaseWorkspaceLock(lockFile *os.File) {
	if lockFile == nil {
		return
	}
	_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
	_ = lockFile.Close()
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

// fileDevIno devuelve el `dev:ino` de info, si el sistema lo informa.
func fileDevIno(info os.FileInfo) (string, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), true
}

func acquireWorkspaceLock(baseDir, project string, uid int) (*os.File, error) {
	if err := ensureOwnedPrivateDir(baseDir, uid); err != nil {
		return nil, err
	}
	dir := filepath.Join(baseDir, "locks")
	if err := ensureOwnedPrivateDir(dir, uid); err != nil {
		return nil, err
	}
	return acquireFlock(filepath.Join(dir, project+".lock"), project, false)
}

// acquireLockFile toma el lock exclusivo <target>-<name>.lock. Sin wait falla
// con workspace.busy si otro proceso lo tiene; con wait, espera a que lo suelte.
func acquireLockFile(targetID, name string, uid int, wait bool) (*os.File, error) {
	lockPath, fallbackBaseDir := workspaceLockPath(targetID, name, uid)
	locksDir := filepath.Dir(lockPath)
	if fallbackBaseDir != "" {
		if err := ensureOwnedPrivateDir(fallbackBaseDir, uid); err != nil {
			return nil, err
		}
		if err := ensureOwnedPrivateDir(locksDir, uid); err != nil {
			return nil, err
		}
	} else {
		if err := os.MkdirAll(locksDir, 0o700); err != nil {
			return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
				fmt.Sprintf("no se pudo crear el directorio de locks %s: %v", locksDir, err), err)
		}
	}
	return acquireFlock(lockPath, name, wait)
}

func acquireFlock(lockPath, name string, wait bool) (*os.File, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo abrir el lock %s: %v", lockPath, err), err)
	}
	how := syscall.LOCK_EX | syscall.LOCK_NB
	if wait {
		how = syscall.LOCK_EX
	}
	err = syscall.Flock(int(f.Fd()), how)
	// La espera puede cortarla una señal del runtime de Go.
	for wait && errors.Is(err, syscall.EINTR) {
		err = syscall.Flock(int(f.Fd()), how)
	}
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, NewError(CategoryGeneral, "workspace.busy",
				fmt.Sprintf("el workspace %q está ocupado por otra ejecución", name))
		}
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo tomar el lock %s: %v", lockPath, err), err)
	}
	return f, nil
}
