package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/identity"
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
	Workspace        string              `json:"workspace"`
	Target           string              `json:"target"`
	Container        OpenContainerResult `json:"container"`
	ClonedRepos      []string            `json:"cloned_repositories"`
	RuntimeInstalled bool                `json:"runtime_installed"`
	Terminal         string              `json:"terminal,omitempty"`
	Warnings         []string            `json:"warnings"`
	here             bool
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
	if r.RuntimeInstalled {
		fmt.Fprintf(&b, "\nRuntime instalado en el target")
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

// AttachOptions agrupa los parámetros de `yoby attach <ws>`.
type AttachOptions struct {
	Workspace string
}

// AttachResult es el resultado vacío de `yoby attach` (termina con código 0 sin salida extra).
type AttachResult struct{}

func (AttachResult) Text() string { return "" }

// openDeps centraliza las observaciones y aplicadores de Open y Attach para poder
// probar toda la orquestación sin Docker ni terminales reales.
type openDeps struct {
	targetApplier        planApplier
	hostApplier          planApplier
	hasInteractiveTTY    func() bool
	detectTerminals      func() local.InstalledTerminals
	dockerCheck          func(ctx context.Context) error
	dockerInspectImage   func(ctx context.Context, imageRef string) (string, error)
	dockerFindContainers func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error)
	agentIsAlive         func(ctx context.Context, socketPath string) bool
	executable           func() (string, error)
	runtimeSpec          target.RuntimeSpec
	arch                 string
	ownerUID             int
	imageRef             string
	downloadsCacheDir    func() (string, error)
}

func defaultOpenDeps() openDeps {
	exec := local.NewExecutor()
	return openDeps{
		targetApplier:        exec,
		hostApplier:          exec,
		hasInteractiveTTY:    local.HasInteractiveTerminal,
		detectTerminals:      local.DetectTerminals,
		dockerCheck:          local.DockerCheckAvailable,
		dockerInspectImage:   local.DockerInspectImageID,
		dockerFindContainers: local.DockerFindContainersByLabels,
		agentIsAlive:         local.AgentIsAlive,
		executable:           os.Executable,
		runtimeSpec:          target.DefaultRuntimeSpec(),
		arch:                 runtime.GOARCH,
		ownerUID:             os.Getuid(),
		imageRef:             experience.DefaultImageRef,
		downloadsCacheDir:    config.DefaultDownloadsCacheDir,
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
	agentDir := resolvedTarget.IdentityAgentDir(ws.Identity())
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
		for _, k := range keys {
			info, statErr := os.Stat(k)
			if statErr != nil {
				return OpenResult{}, WrapError(CategoryGeneral, "identity.key_not_found",
					fmt.Sprintf("no existe la llave privada %s declarada para la identidad %q", k, ws.Identity()), statErr)
			}
			if info.IsDir() {
				return OpenResult{}, NewError(CategoryGeneral, "identity.invalid_key",
					fmt.Sprintf("la ruta de llave %s es un directorio, no un archivo", k))
			}
		}
		expandedKeys = keys
		agentAlive = deps.agentIsAlive(ctx, linkPath)
	}

	// 8. Docker responde.
	if err := deps.dockerCheck(ctx); err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return OpenResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	// 9. Imagen de experiencia existe localmente (nunca hace pull).
	imageRef := deps.imageRef
	if imageRef == "" {
		imageRef = experience.DefaultImageRef
	}
	imageID, err := deps.dockerInspectImage(ctx, imageRef)
	if err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return OpenResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		if errors.Is(err, local.ErrDockerImageMissing) {
			return OpenResult{}, WrapError(CategoryGeneral, "experience.image_missing",
				fmt.Sprintf("no existe la imagen de experiencia %s en Docker; constrúyela con `experience/build.sh`", imageRef), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	// 10. Arquitectura del runtime (comprobación pura antes de modificar nada).
	rtPaths, nodeArt, err := target.ResolveRuntimePaths(resolvedTarget.RootDir, deps.arch, deps.runtimeSpec)
	if err != nil {
		var archErr *target.UnsupportedArchError
		if errors.As(err, &archErr) {
			return OpenResult{}, WrapError(CategoryGeneral, "runtime.unsupported_arch", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "runtime.error", err.Error(), err)
	}

	cacheDir, err := deps.downloadsCacheDir()
	if err != nil {
		return OpenResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}

	// Tomar el lock exclusivo no bloqueante del workspace en el host antes de modificar nada.
	lockFile, err := acquireWorkspaceLock(ws.Target().String(), wsID.String(), deps.ownerUID)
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

	// Observar contenedor actual (antes de aplicar) y estado del runtime.
	idLabels := workspace.ContainerIDLabels(wsID, proj.ID(), deps.ownerUID)
	beforeContainers, err := deps.dockerFindContainers(ctx, idLabels)
	if err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return OpenResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		return OpenResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}
	existing := pickWorkspaceContainer(beforeContainers)

	rtState := target.ObserveRuntime(rtPaths)
	runtimeSteps, runtimeWillInstall := target.PlanRuntimeInstall(rtPaths, rtState, deps.runtimeSpec, nodeArt, cacheDir)

	sshConfigDir := filepath.Join(os.TempDir(), "yoby-ssh-"+randomSuffix())

	planRes, err := workspace.PlanOpen(workspace.OpenPlanInput{
		Workspace:    ws,
		Project:      proj,
		Target:       resolvedTarget,
		Observation:  obs,
		RuntimePaths: rtPaths,
		RuntimeSteps: runtimeSteps,
		OwnerUID:     deps.ownerUID,
		ImageRef:     imageRef,
		ImageID:      imageID,
		AgentAlive:   agentAlive,
		IdentityKeys: expandedKeys,
		SSHConfigDir: sshConfigDir,
		HomeDir:      homeDir,
		Recreate:     opts.Recreate,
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

	warnings := []string{}
	// Aviso de contenedor desactualizado comparando SOLO etiquetas yoby.image y yoby.config
	// (nunca container.Image, que cambia cuando updateRemoteUserUID deriva una imagen).
	if !opts.Recreate && existing != nil {
		if existing.Labels[workspace.LabelImage] != imageID || existing.Labels[workspace.LabelConfig] != planRes.ConfigHash {
			warnings = append(warnings, fmt.Sprintf(
				"el contenedor de %s está desactualizado respecto a la imagen o configuración actual; ejecuta `yoby open %s --recreate` para recrearlo",
				wsID, wsID,
			))
		}
	}

	// Mensajes breves por fase en la salida de error estándar (si se configuró).
	if opts.Progress != nil {
		if runtimeWillInstall {
			_, _ = fmt.Fprintln(opts.Progress, "Instalando runtime en el target...")
		}
		if len(planRes.ClonedRepos) > 0 {
			_, _ = fmt.Fprintln(opts.Progress, "Clonando repositorios faltantes...")
		}
		_, _ = fmt.Fprintln(opts.Progress, "Levantando contenedor del workspace...")
	}

	// Aplicar plan del target.
	if err := deps.targetApplier.Apply(ctx, planRes.Plan); err != nil {
		var cleanErr *local.CleanupError
		if errors.As(err, &cleanErr) {
			warnings = append(warnings, cleanErr.Error())
		} else {
			return OpenResult{}, mapTargetApplyError(err)
		}
	}

	// Determinar ID y estado final del contenedor.
	afterContainers, findErr := deps.dockerFindContainers(ctx, idLabels)
	finalContainer := existing
	if findErr == nil {
		if picked := pickWorkspaceContainer(afterContainers); picked != nil {
			finalContainer = picked
		}
	}
	containerID := ""
	if finalContainer != nil {
		containerID = finalContainer.ID
	}
	containerState := "created"
	if !opts.Recreate && existing != nil {
		if existing.Running {
			containerState = "running"
		} else {
			containerState = "started"
		}
	}

	clonedNames := make([]string, 0, len(planRes.ClonedRepos))
	for _, r := range planRes.ClonedRepos {
		clonedNames = append(clonedNames, r.Name)
	}

	// Plan del host: conectarse en la terminal actual (--here) o abrir ventana nueva.
	if opts.Here {
		// Soltar el lock antes de bloquear en la sesión interactiva de zellij.
		releaseLock()
		hostPlan := workspace.PlanAttach(wsID, proj.ID(), wsDir, rtPaths, deps.ownerUID)
		if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
			return OpenResult{}, WrapError(CategoryGeneral, "workspace.attach_failed", formatWorkspaceApplyError(err), err)
		}
		return OpenResult{
			Workspace:        wsID.String(),
			Target:           ws.Target().String(),
			Container:        OpenContainerResult{ID: containerID, State: containerState},
			ClonedRepos:      clonedNames,
			RuntimeInstalled: runtimeWillInstall,
			Warnings:         warnings,
			here:             true,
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
		Workspace:        wsID.String(),
		Target:           ws.Target().String(),
		Container:        OpenContainerResult{ID: containerID, State: containerState},
		ClonedRepos:      clonedNames,
		RuntimeInstalled: runtimeWillInstall,
		Terminal:         string(termChoice.Name),
		Warnings:         warnings,
	}, nil
}

func attachAt(ctx context.Context, catalogDir, localFile string, opts AttachOptions, deps openDeps) (AttachResult, error) {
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

	// 6. Contenedor en marcha.
	idLabels := workspace.ContainerIDLabels(wsID, proj.ID(), deps.ownerUID)
	containers, err := deps.dockerFindContainers(ctx, idLabels)
	if err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return AttachResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		return AttachResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}
	running := pickRunningContainer(containers)
	if running == nil {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha; ejecuta `yoby open %s` primero", wsID, wsID))
	}

	// 7. Configuración generada y runtime presentes (si falta cualquiera, workspace.not_running).
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	cfgPath := workspace.DevcontainerConfigPath(wsDir)
	if info, statErr := os.Stat(cfgPath); statErr != nil || info.IsDir() {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("falta la configuración generada de %s (%s); ejecuta `yoby open %s` primero", wsID, cfgPath, wsID))
	}
	rtPaths, _, err := target.ResolveRuntimePaths(resolvedTarget.RootDir, deps.arch, deps.runtimeSpec)
	if err != nil || !target.ObserveRuntime(rtPaths).Installed() {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("falta el runtime del target para %s; ejecuta `yoby open %s` primero", wsID, wsID))
	}

	hostPlan := workspace.PlanAttach(wsID, proj.ID(), wsDir, rtPaths, deps.ownerUID)
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "workspace.attach_failed", formatWorkspaceApplyError(err), err)
	}
	return AttachResult{}, nil
}

func mapTargetApplyError(err error) error {
	var sumErr *local.ChecksumError
	if errors.As(err, &sumErr) {
		return WrapError(CategoryGeneral, "runtime.checksum_mismatch", sumErr.Error(), err)
	}
	var dlErr *local.DownloadError
	if errors.As(err, &dlErr) {
		return WrapError(CategoryGeneral, "runtime.download_failed", dlErr.Error(), err)
	}
	if errors.Is(err, local.ErrPassphraseRequired) {
		return WrapError(CategoryGeneral, "identity.passphrase_required", formatWorkspaceApplyError(err), err)
	}
	return WrapError(CategoryGeneral, "workspace.open_failed", formatWorkspaceApplyError(err), err)
}

func pickWorkspaceContainer(containers []local.ContainerInfo) *local.ContainerInfo {
	if len(containers) == 0 {
		return nil
	}
	if running := pickRunningContainer(containers); running != nil {
		return running
	}
	c := containers[0]
	return &c
}

func pickRunningContainer(containers []local.ContainerInfo) *local.ContainerInfo {
	for i := range containers {
		if containers[i].Running {
			c := containers[i]
			return &c
		}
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

func acquireWorkspaceLock(targetID, wsID string, uid int) (*os.File, error) {
	lockPath, fallbackBaseDir := workspaceLockPath(targetID, wsID, uid)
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
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo abrir el lock %s: %v", lockPath, err), err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, NewError(CategoryGeneral, "workspace.busy",
				fmt.Sprintf("el workspace %q ya se está abriendo en otra ejecución", wsID))
		}
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo tomar el lock de %s: %v", wsID, err), err)
	}
	return f, nil
}
