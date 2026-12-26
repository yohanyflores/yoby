package commands

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// WorkspaceCreateOptions agrupa los parámetros de yoby workspace create.
type WorkspaceCreateOptions struct {
	ID       string
	Project  string
	Target   string
	Identity string
	Branch   string
	// SetIcon dice si se pidió un ícono con Icon; un Icon igual al de por
	// defecto no se escribe (ADR-0042).
	SetIcon bool
	Icon    string
	// Check corre las comprobaciones previas del comando, con sus errores,
	// sin conectarse al target ni escribir nada.
	Check bool
}

// WorkspaceRepoResult describe un repositorio clonado dentro del workspace.
type WorkspaceRepoResult struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// WorkspaceCreateResult describe el resultado exitoso de yoby workspace create.
type WorkspaceCreateResult struct {
	Workspace    string                `json:"workspace"`
	Project      string                `json:"project"`
	Target       string                `json:"target"`
	Identity     string                `json:"identity"`
	Icon         string                `json:"icon"`
	Path         string                `json:"path"`
	CatalogPath  string                `json:"catalog_path"`
	Repositories []WorkspaceRepoResult `json:"repositories"`
	Warnings     []string              `json:"warnings,omitempty"`
}

// Text devuelve la representación legible del resultado de workspace create.
func (r WorkspaceCreateResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Workspace %s creado en el target %s\n", r.Workspace, r.Target)
	fmt.Fprintf(&b, "Ruta: %s", r.Path)
	for _, repo := range r.Repositories {
		fmt.Fprintf(&b, "\n  - %s: %s (rama %s)", repo.Name, repo.Path, repo.Branch)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "\nAviso: %s", w)
	}
	return b.String()
}

// WorkspaceCreate crea un workspace nuevo usando las rutas XDG por defecto.
func WorkspaceCreate(ctx context.Context, opts WorkspaceCreateOptions) (WorkspaceCreateResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return WorkspaceCreateAt(ctx, paths.CatalogDir, paths.LocalFile, opts)
}

// WorkspaceCreateAt crea un workspace usando catalogDir y localFile.
func WorkspaceCreateAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceCreateOptions) (WorkspaceCreateResult, error) {
	return workspaceCreateAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
}

func workspaceCreateAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceCreateOptions, applier planApplier) (_ WorkspaceCreateResult, err error) {
	defer func() { err = preferTransport(err) }()
	// Fase 1: comprobaciones previas sin tocar el disco.
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return WorkspaceCreateResult{}, err
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}

	if err := checkGitIdentityIn(ctx, catalogDir); err != nil {
		return WorkspaceCreateResult{}, err
	}

	wsID, err := catalog.ParseID(opts.ID)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.invalid", err.Error(), err)
	}
	if _, exists := cat.Workspaces()[wsID]; exists {
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "workspace.exists",
			fmt.Sprintf("el workspace %q ya existe en el catálogo (workspaces/%s.toml)", wsID, wsID))
	}

	if opts.Branch != "" {
		if err := local.CheckBranchName(ctx, opts.Branch); err != nil {
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.invalid_branch", err.Error(), err)
		}
	}

	projID, err := catalog.ParseID(opts.Project)
	if err != nil {
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "project.not_found",
			fmt.Sprintf("el proyecto %q no existe en el catálogo", opts.Project))
	}
	proj, ok := cat.Projects()[projID]
	if !ok {
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "project.not_found",
			fmt.Sprintf("el proyecto %q no existe en el catálogo", opts.Project))
	}

	// El ícono: uno igual al de por defecto no se declara, para que siga al
	// proyecto (ADR-0042).
	icon := catalog.DefaultWorkspaceIcon(wsID, proj)
	var declaredIcon *catalog.Icon
	if opts.SetIcon {
		next, err := catalog.ParseIcon(opts.Icon)
		if err != nil {
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.invalid_icon", err.Error(), err)
		}
		if next != icon {
			icon, declaredIcon = next, &next
		}
	}

	// Resolver target (flag --target o this_target de local.toml).
	rawTarget := opts.Target
	if rawTarget == "" {
		if localCfg.ThisTarget == "" {
			return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.not_declared",
				"no se indicó --target y local.toml no declara this_target; ejecuta `yoby target edit <id> --this-machine`, o `yoby target add <id> --this-machine` si el target no existe")
		}
		rawTarget = localCfg.ThisTarget
	}
	tgtID, err := catalog.ParseID(rawTarget)
	if err != nil {
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.not_found",
			fmt.Sprintf("el target %q no existe en el catálogo", rawTarget))
	}
	tgt, ok := cat.Targets()[tgtID]
	if !ok {
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.not_found",
			fmt.Sprintf("el target %q no existe en el catálogo", rawTarget))
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "config.paths_error",
			fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}

	resolvedTarget := target.Classify(tgt, localCfg)
	if resolvedTarget.Kind == target.KindUnreachable {
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}
	isRemote := resolvedTarget.Kind == target.KindRemote

	// Resolver identidad (flag --identity o única permitida por el proyecto).
	identID, err := resolveWorkspaceIdentity(cat, proj, opts.Identity)
	if err != nil {
		return WorkspaceCreateResult{}, err
	}

	// En un target remoto, un origen local relativo se rechaza antes de
	// conectarse (design.md decisión 13).
	clones := clonesOf(proj.Repositories(), func(string) bool { return true })
	if isRemote {
		if err := rejectRelativeOrigins(clones); err != nil {
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
	}
	if opts.Check {
		return WorkspaceCreateResult{Workspace: wsID.String(), Project: projID.String(), Target: tgtID.String(), Identity: identID.String(), Icon: icon.String()}, nil
	}

	port, resolvedTarget, err := connectAnyTarget(ctx, resolvedTarget, localTarget{
		info: targetInfo{UID: os.Getuid(), GID: os.Getgid()}, applier: applier, workspaceLockBase: workspaceCreateLockBase(),
	})
	if err != nil {
		return WorkspaceCreateResult{}, err
	}
	defer port.Close()

	// Comprobaciones previas del perfil de identidad: largo del socket (en
	// la máquina actual; en remoto, el del host) y llaves utilizables.
	agent := newLocalAgent(applier, workspaceCreateLockBase(), resolvedTarget.SSHAgentDir(identID), local.AgentIsReady)
	if isRemote {
		agent = newHostAgent(applier, workspaceCreateLockBase(), os.Getenv("XDG_RUNTIME_DIR"), identID, local.AgentIsReady)
	} else if err := agent.checkSocket(); err != nil {
		return WorkspaceCreateResult{}, err
	}

	// Exigir siempre llaves declaradas y existentes en local.toml, incluso si ya hay
	// un agente en marcha (spec "Perfil sin llaves utilizables").
	expandedKeys, err := profileKeys(identID, localCfg, homeDir)
	if err != nil {
		return WorkspaceCreateResult{}, err
	}

	// La exclusión del workspace, en el target, durante toda la creación
	// (design.md decisiones 6, 8 y 12).
	unlock, err := port.LockWorkspace(workspace.ComposeProjectName(port.Info().UID, wsID))
	if err != nil {
		return WorkspaceCreateResult{}, err
	}
	defer unlock()
	// Y la de su ficha en este host, hasta el commit o la reversión: una
	// edición no puede escribirla a medio crear (ADR-0042, design.md). Se toma
	// antes de tocar el target, así que si está ocupada no hay nada que
	// deshacer.
	unlockCard, err := acquireWorkspaceCardLock(wsID, os.Getuid())
	if err != nil {
		return WorkspaceCreateResult{}, err
	}
	defer unlockCard()

	// Observar la raíz y la carpeta del workspace en el target.
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	obs, err := port.ObserveTarget(resolvedTarget.RootDir, wsDir)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}

	// Orígenes de clonado: un local relativo se resuelve contra la carpeta
	// actual y uno dentro de workspaces/ se rechaza antes de ejecutar Git.
	origins, err := port.ResolveCloneOrigins(clones, resolvedTarget.RootDir)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}

	planInput := workspace.CreatePlanInput{
		CatalogDir:  catalogDir,
		WorkspaceID: wsID,
		Project:     proj,
		Target:      resolvedTarget,
		IdentityID:  identID,
		Branch:      opts.Branch,
		Icon:        declaredIcon,
		Observation: obs,
		Origins:     origins,
		CloneNonce:  randomSuffix(),
	}

	// Fase 1: la raíz compartida, aplicada y cerrada antes de exponer el
	// agente y antes del plan retenido. El plan es puro: esta primera
	// construcción valida la raíz y la carpeta del workspace sin el agente
	// ni el reenvío, que todavía no existen. Si falla se deshace; una vez
	// cerrada no se revierte aunque después falle la creación (design.md
	// decisión 12).
	prePlan, err := workspace.PlanCreate(planInput)
	if err != nil {
		return WorkspaceCreateResult{}, mapPlanCreateError(err)
	}
	if err := port.Apply(ctx, prePlan.Shared); err != nil {
		return WorkspaceCreateResult{}, remoteCreateError(port, wsID, mapCreateApplyError(err), false)
	}

	// El agente del perfil, temporal y por su socket propio, si hay algo que
	// clonar. En remoto, una sesión en el host y el reenvío hacia el target
	// (ADR-0035).
	var warnings []string
	var clone *localClone
	var hostAgent *agentSession
	var fwd *agentForward
	// closeAgent devuelve el error de cerrar el reenvío: un corte ahí se
	// informa como tal (design.md decisión 12).
	closeAgent := func() error {
		warnings = append(warnings, clone.Close()...)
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
	switch {
	case len(clones) == 0:
	case isRemote:
		rt, _ := port.(*remoteTarget)
		if hostAgent, err = agent.startTemporary(ctx, expandedKeys); err != nil {
			return WorkspaceCreateResult{}, mapCreateApplyError(err)
		}
		if fwd, err = openAgentForward(ctx, port, rt.runner, rt.alias, hostAgent.SocketPath); err != nil {
			return WorkspaceCreateResult{}, err
		}
		planInput.CloneEnv = fwd.Dir.GitEnv
	default:
		ssh := newCloneSSH(port.TempDir(), agent.socket(), port.Info().Home)
		if clone, err = openLocalClone(ctx, agent, expandedKeys, ssh); err != nil {
			return WorkspaceCreateResult{}, mapCreateApplyError(err)
		}
		planInput.CloneEnv = ssh.Env
	}

	// Los planes del target y del host, ahora con el entorno del clonado.
	planRes, err := workspace.PlanCreate(planInput)
	if err != nil {
		return WorkspaceCreateResult{}, mapPlanCreateError(err)
	}

	// Fase 2: el plan del target, retenido. La rama de cada repo la lee el
	// ejecutor en la carpeta privada, antes de publicarlo (ADR-0021). En
	// remoto, con el reenvío supervisado.
	branches := map[string]string{}
	applyCtx := local.WithClonedBranchObserver(ctx, func(repo, branch string) { branches[repo] = branch })
	var retained retainedPlan
	applyTarget := func(ctx context.Context) error {
		var err error
		retained, err = port.ApplyRetained(ctx, planRes.Target, wsID.String())
		return err
	}
	if fwd != nil {
		err = fwd.Run(applyCtx, applyTarget)
	} else {
		err = applyTarget(applyCtx)
	}
	// El agente y su reenvío terminan con el clonado. Un corte al
	// cerrar el reenvío detiene la creación antes del plan del host: se
	// pide la reversión, que el servidor hace igual al recibir EOF si el
	// canal ya no responde.
	if closeErr := findTransport(closeAgent()); closeErr != nil && err == nil {
		if retained != nil {
			_ = retained.Revert(closeErr)
		}
		err = closeErr
	}
	if err != nil {
		return WorkspaceCreateResult{}, remoteCreateError(port, wsID, mapCreateApplyError(err), false)
	}

	// Fase 3: el plan del host (la ficha y el commit). El commit decide el
	// resultado: si falla, el target se revierte.
	if err := applier.Apply(ctx, planRes.Host); err != nil {
		if revertErr := retained.Revert(err); revertErr != nil {
			var rb *local.RollbackError
			if errors.As(revertErr, &rb) {
				err = revertErr
			} else if e, ok := AsError(revertErr); ok && e.Code == "target.ssh_failed" {
				return WorkspaceCreateResult{}, remoteCreateError(port, wsID, revertErr, false)
			}
		}
		return WorkspaceCreateResult{}, mapCreateApplyError(err)
	}

	// Fase 4: confirmar en el target. Un fallo de los pasos finales es un
	// aviso: el workspace ya quedó creado y commiteado.
	if err := retained.Confirm(); err != nil {
		var cleanErr *local.CleanupError
		if !errors.As(err, &cleanErr) {
			return WorkspaceCreateResult{}, remoteCreateError(port, wsID, err, true)
		}
		warnings = append(warnings, cleanErr.Error())
	}

	repoResults := make([]WorkspaceRepoResult, 0, len(planRes.Repositories))
	for _, r := range planRes.Repositories {
		repoResults = append(repoResults, WorkspaceRepoResult{
			Name:   r.Name,
			Path:   r.Dir,
			Branch: branches[r.Name],
		})
	}

	return WorkspaceCreateResult{
		Workspace:    wsID.String(),
		Project:      projID.String(),
		Target:       tgtID.String(),
		Identity:     identID.String(),
		Icon:         icon.String(),
		Path:         planRes.WorkspaceDir,
		CatalogPath:  planRes.CatalogFile,
		Repositories: repoResults,
		Warnings:     warnings,
	}, nil
}

// workspaceCreateLockBase es la carpeta de los candados del target de
// workspace create. Los tests la apuntan a una carpeta propia.
var workspaceCreateLockBase = defaultWorkspaceLockBase

// remoteCreateError completa un target.ssh_failed de create en un target
// remoto: la limpieza del target no se pudo confirmar, si el workspace quedó
// registrado (y entonces `yoby open`) y el registro del servidor (design.md
// decisión 12). Cualquier otro error vuelve igual.
func remoteCreateError(port targetPort, wsID catalog.ID, err error, registered bool) error {
	e, ok := AsError(err)
	rt, remote := port.(*remoteTarget)
	if !ok || !remote || e.Code != "target.ssh_failed" {
		return err
	}
	logPath := filepath.Join(rt.Info().Home, serverLogRel)
	msg := e.Message + fmt.Sprintf("\nla limpieza del target %s no se pudo confirmar; si falló, el detalle queda en %s de %s", rt.alias, logPath, rt.alias)
	if registered {
		msg += fmt.Sprintf("\nel workspace %s quedó registrado en el catálogo; ejecuta `yoby open %s` para completar su estructura y sus repositorios", wsID, wsID)
	} else {
		msg += fmt.Sprintf("\nel workspace %s no quedó registrado en el catálogo", wsID)
	}
	return WrapError(CategoryGeneral, "target.ssh_failed", msg, err)
}

// mapPlanCreateError traduce el fallo de construir el plan de create.
func mapPlanCreateError(err error) error {
	switch {
	case errors.Is(err, workspace.ErrInsecureRoot):
		return WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
	case errors.Is(err, workspace.ErrWorkspaceDirExists):
		return WrapError(CategoryGeneral, "workspace.dir_exists", err.Error(), err)
	case errors.Is(err, identity.ErrSocketPathTooLong):
		return WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
	default:
		return WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}
}

// mapCreateApplyError traduce el fallo de un plan de create a su error.
func mapCreateApplyError(err error) error {
	if _, ok := AsError(err); ok {
		return err
	}
	if errors.Is(err, local.ErrPassphraseRequired) {
		return WrapError(CategoryGeneral, "identity.passphrase_required", formatWorkspaceApplyError(err), err)
	}
	var rbErr *local.RollbackError
	hasRollback := errors.As(err, &rbErr)
	if errors.Is(err, local.ErrMissingGitIdentity) {
		msg := local.ErrMissingGitIdentity.Error()
		// Con fallos de limpieza, el mensaje los informa con la causa: el
		// workspace puede haber quedado a medias (B3R2-M1).
		if hasRollback {
			msg = formatWorkspaceApplyError(err) + createRecovery
		}
		return WrapError(CategoryGeneral, "git.identity_missing", msg, err)
	}
	msg := formatWorkspaceApplyError(err)
	if hasRollback {
		msg += createRecovery
	}
	// Otro proceso reservó la carpeta después de observarla libre.
	if errors.Is(err, local.ErrDirExists) {
		return WrapError(CategoryGeneral, "workspace.dir_exists", msg, err)
	}
	return WrapError(CategoryGeneral, "workspace.create_failed", msg, err)
}

// createRecovery es la acción ante una limpieza que falla en create.
const createRecovery = "; aparta lo que quedó (renómbralo, sin sobrescribir nada) y repite `yoby workspace create`"

func resolveWorkspaceIdentity(cat catalog.Catalog, proj catalog.Project, rawIdentity string) (catalog.ID, error) {
	if rawIdentity == "" {
		allowed := proj.Identities()
		switch len(allowed) {
		case 0:
			return catalog.ID{}, NewError(CategoryGeneral, "identity.none_allowed",
				fmt.Sprintf("el proyecto %q no permite ninguna identidad", proj.ID()))
		case 1:
			return allowed[0], nil
		default:
			names := make([]string, len(allowed))
			for i, id := range allowed {
				names[i] = id.String()
			}
			return catalog.ID{}, NewError(CategoryUsage, "identity.ambiguous",
				fmt.Sprintf("el proyecto %q permite varias identidades (%s); indica --identity", proj.ID(), strings.Join(names, ", ")))
		}
	}

	identID, err := catalog.ParseID(rawIdentity)
	if err != nil {
		return catalog.ID{}, NewError(CategoryGeneral, "identity.not_found",
			fmt.Sprintf("la identidad %q no existe en el catálogo", rawIdentity))
	}
	if _, ok := cat.Identities()[identID]; !ok {
		return catalog.ID{}, NewError(CategoryGeneral, "identity.not_found",
			fmt.Sprintf("la identidad %q no existe en el catálogo", rawIdentity))
	}
	if !proj.AllowsIdentity(identID) {
		return catalog.ID{}, NewError(CategoryGeneral, "identity.not_allowed",
			fmt.Sprintf("la identidad %q no está permitida por el proyecto %q", identID, proj.ID()))
	}
	return identID, nil
}

func formatWorkspaceApplyError(err error) string {
	var rbErr *local.RollbackError
	if errors.As(err, &rbErr) {
		cause := formatWorkspaceStepError(rbErr.Cause)
		return fmt.Sprintf("%s; además falló la limpieza de: %s", cause, formatRollbackFailures(rbErr))
	}
	return formatWorkspaceStepError(err)
}

// formatRollbackFailures devuelve solo los fallos de la limpieza de rbErr:
// la ruta y el error de cada uno, separados por "; ".
func formatRollbackFailures(rbErr *local.RollbackError) string {
	parts := make([]string, 0, len(rbErr.Failures))
	for _, f := range rbErr.Failures {
		if f.Path != "" {
			parts = append(parts, fmt.Sprintf("%s (%v)", f.Path, f.Err))
		} else {
			parts = append(parts, f.Err.Error())
		}
	}
	return strings.Join(parts, "; ")
}

// formatWorkspaceStepError devuelve la causa del paso que falló.
func formatWorkspaceStepError(err error) string {
	var stepErr *local.StepError
	if !errors.As(err, &stepErr) {
		return err.Error()
	}
	return stepErr.Err.Error()
}

func randomSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", os.Getpid())
	}
	return hex.EncodeToString(b[:])
}
