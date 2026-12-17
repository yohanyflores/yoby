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

func workspaceCreateAt(ctx context.Context, catalogDir, localFile string, opts WorkspaceCreateOptions, applier planApplier) (WorkspaceCreateResult, error) {
	// Fase 1: comprobaciones previas sin tocar el disco.
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return WorkspaceCreateResult{}, err
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if err := catalog.ValidateLocalRefs(cat, localCfg); err != nil {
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

	// Resolver target (flag --target o this_target de local.toml).
	rawTarget := opts.Target
	if rawTarget == "" {
		if localCfg.ThisTarget == "" {
			return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.not_declared",
				"no se indicó --target y local.toml no declara this_target; ejecuta `yoby target add <id> --this-machine`")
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

	resolvedTarget := target.Resolve(tgt, localCfg, homeDir)
	switch resolvedTarget.Kind {
	case target.KindRemote:
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.remote_unsupported", resolvedTarget.Reason)
	case target.KindUnreachable:
		return WorkspaceCreateResult{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}

	// Resolver identidad (flag --identity o única permitida por el proyecto).
	identID, err := resolveWorkspaceIdentity(cat, proj, opts.Identity)
	if err != nil {
		return WorkspaceCreateResult{}, err
	}

	// Comprobaciones previas del perfil de identidad: largo del socket y llaves utilizables.
	agentDir := resolvedTarget.IdentityAgentDir(identID)
	_, linkPath, err := identity.ValidateSocketPath(agentDir)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
	}

	// Exigir siempre llaves declaradas y existentes en local.toml, incluso si ya hay
	// un agente respondiendo en agent.sock (spec "Perfil sin llaves utilizables").
	expandedKeys, keyErr := identity.ResolveKeys(identID, localCfg, homeDir)
	if keyErr != nil {
		if errors.Is(keyErr, identity.ErrNoKeys) {
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "identity.no_keys", keyErr.Error(), keyErr)
		}
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "identity.invalid", keyErr.Error(), keyErr)
	}
	if err := checkIdentityKeys(identID, expandedKeys); err != nil {
		return WorkspaceCreateResult{}, err
	}

	agentAlive := local.AgentIsAlive(ctx, linkPath)

	// Observar la raíz y la carpeta del workspace en el target.
	wsDir := resolvedTarget.WorkspaceDir(wsID)
	obs, err := workspace.ObserveTarget(resolvedTarget.RootDir, wsDir)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}

	sshConfigDir := filepath.Join(os.TempDir(), "yoby-ssh-"+randomSuffix())

	// Orígenes de clonado: un local relativo se resuelve contra la carpeta
	// actual y uno dentro de workspaces/ se rechaza antes de ejecutar Git.
	origins, err := resolveCloneOrigins(proj.Repositories(), func(string) bool { return true }, resolvedTarget.RootDir)
	if err != nil {
		return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
	}

	// Fase 2 y 3: armar el plan puro y aplicarlo (con AlwaysSteps y deshacer ante fallo).
	planRes, err := workspace.PlanCreate(workspace.CreatePlanInput{
		CatalogDir:   catalogDir,
		WorkspaceID:  wsID,
		Project:      proj,
		Target:       resolvedTarget,
		IdentityID:   identID,
		Branch:       opts.Branch,
		Observation:  obs,
		AgentAlive:   agentAlive,
		IdentityKeys: expandedKeys,
		SSHConfigDir: sshConfigDir,
		HomeDir:      homeDir,
		Origins:      origins,
		CloneNonce:   randomSuffix(),
	})
	if err != nil {
		switch {
		case errors.Is(err, workspace.ErrInsecureRoot):
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		case errors.Is(err, workspace.ErrWorkspaceDirExists):
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.dir_exists", err.Error(), err)
		case errors.Is(err, identity.ErrSocketPathTooLong):
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
		default:
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
	}

	// La rama de cada repo la lee el ejecutor en la carpeta privada, antes de
	// publicarlo (ADR-0021).
	branches := map[string]string{}
	applyCtx := local.WithClonedBranchObserver(ctx, func(repo, branch string) { branches[repo] = branch })

	var warnings []string
	if err := applier.Apply(applyCtx, planRes.Plan); err != nil {
		var cleanErr *local.CleanupError
		if errors.As(err, &cleanErr) {
			// El workspace ya quedó creado y commiteado: informar como aviso sin fallar.
			warnings = append(warnings, cleanErr.Error())
		} else {
			if errors.Is(err, local.ErrPassphraseRequired) {
				return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "identity.passphrase_required", formatWorkspaceApplyError(err), err)
			}
			if errors.Is(err, local.ErrMissingGitIdentity) {
				msg := local.ErrMissingGitIdentity.Error()
				// Con fallos de limpieza, el mensaje los informa con la
				// causa: el workspace puede haber quedado a medias (B3R2-M1).
				var rbErr *local.RollbackError
				if errors.As(err, &rbErr) {
					msg = formatWorkspaceApplyError(err)
				}
				return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "git.identity_missing", msg, err)
			}
			// Otro `create` reservó la carpeta después de observarla libre.
			if errors.Is(err, local.ErrDirExists) {
				return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.dir_exists", formatWorkspaceApplyError(err), err)
			}
			return WorkspaceCreateResult{}, WrapError(CategoryGeneral, "workspace.create_failed", formatWorkspaceApplyError(err), err)
		}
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
		Path:         planRes.WorkspaceDir,
		CatalogPath:  planRes.CatalogFile,
		Repositories: repoResults,
		Warnings:     warnings,
	}, nil
}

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
