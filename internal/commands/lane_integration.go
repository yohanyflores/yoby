package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// LaneDiffOptions agrupa los parámetros de `yoby lane diff <ws> <nombre>`.
type LaneDiffOptions struct {
	Workspace string
	Lane      string
	Base      []string // cada entrada tiene la forma `<repo>=<revisión>`
}

// LaneDiffResult describe el resultado de `yoby lane diff <ws> <nombre>`.
type LaneDiffResult struct {
	Workspace string                         `json:"workspace"`
	Target    string                         `json:"target"`
	Lane      string                         `json:"lane"`
	Repos     []workspace.LaneDiffRepoResult `json:"repos"`
}

func (r LaneDiffResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Integración de la lane %s en %s (target %s):", r.Lane, r.Workspace, r.Target)
	for _, repo := range r.Repos {
		if repo.Code != "" {
			fmt.Fprintf(&b, "\n- %s [%s] (%s)", repo.Repository, repo.Status, repo.Code)
		} else {
			fmt.Fprintf(&b, "\n- %s [%s]", repo.Repository, repo.Status)
		}
		if repo.TargetDetached {
			fmt.Fprintf(&b, "\n    destino: HEAD separado (%s)", shortOID(repo.TargetOID))
		} else if repo.TargetBranch != "" {
			fmt.Fprintf(&b, "\n    destino: %s (%s)", repo.TargetBranch, shortOID(repo.TargetOID))
		}
		if repo.BaseCommit != "" {
			containsBase := "no"
			if repo.TargetContainsBase {
				containsBase = "sí"
			}
			inLane := "no"
			if repo.TargetContainedInLane {
				inLane = "sí"
			}
			fmt.Fprintf(&b, "\n    base: %s (%s) · destino contiene base: %s · destino en lane: %s",
				shortOID(repo.BaseCommit), repo.BaseSource, containsBase, inLane)
		}
		if repo.Message != "" {
			fmt.Fprintf(&b, "\n    detalle: %s", repo.Message)
		}
		if repo.Suggestion != "" {
			fmt.Fprintf(&b, "\n    sugerencia: %s", repo.Suggestion)
		}
		if len(repo.Commits) > 0 {
			b.WriteString("\n    commits:")
			for _, c := range repo.Commits {
				if c.IsMerge {
					fmt.Fprintf(&b, "\n      %s [merge] %s", shortOID(c.OID), c.Subject)
				} else {
					fmt.Fprintf(&b, "\n      %s %s", shortOID(c.OID), c.Subject)
				}
			}
		}
		if len(repo.Files) > 0 {
			b.WriteString("\n    archivos:")
			for _, f := range repo.Files {
				if f.OldPath != "" {
					fmt.Fprintf(&b, "\n      %s %s -> %s", f.Status, f.OldPath, f.Path)
				} else {
					fmt.Fprintf(&b, "\n      %s %s", f.Status, f.Path)
				}
			}
		}
		if len(repo.Conflicts) > 0 {
			b.WriteString("\n    conflictos:")
			for _, c := range repo.Conflicts {
				paths := strings.Join(c.Paths, ", ")
				switch {
				case paths != "" && c.Message != "":
					fmt.Fprintf(&b, "\n      %s: %s (%s)", c.Type, paths, c.Message)
				case paths != "":
					fmt.Fprintf(&b, "\n      %s: %s", c.Type, paths)
				case c.Message != "":
					fmt.Fprintf(&b, "\n      %s: %s", c.Type, c.Message)
				default:
					fmt.Fprintf(&b, "\n      %s", c.Type)
				}
			}
		}
		if len(repo.Gitlinks) > 0 {
			fmt.Fprintf(&b, "\n    submódulos: %s", strings.Join(repo.Gitlinks, ", "))
		}
	}
	return b.String()
}

// LaneApplyOptions agrupa los parámetros de `yoby lane apply <ws> <nombre>`.
type LaneApplyOptions struct {
	Workspace string
	Lane      string
	Message   string
	Strict    bool
	Base      []string // cada entrada tiene la forma `<repo>=<revisión>`
}

// LaneAppliedRepo resume un repositorio integrado exitosamente por `lane apply`.
type LaneAppliedRepo struct {
	Repository   string `json:"repository"`
	TargetBranch string `json:"target_branch"`
	Commit       string `json:"commit"`
	BaseCommit   string `json:"base_commit"`
	LaneTipOID   string `json:"lane_tip_oid"`
}

// LaneUnverifiedRepo es un repositorio cuya rama de destino pudo avanzar al
// commit de integración sin que yoby lo verificara, porque falló el contenedor
// de Git (ADR-0021).
type LaneUnverifiedRepo struct {
	Repository   string `json:"repository"`
	TargetBranch string `json:"target_branch"`
	Commit       string `json:"commit,omitempty"`
}

// LaneApplyResult describe el resultado de `yoby lane apply <ws> <nombre>`
// (tanto en éxito como en detalles de `lane.partial_apply`, `lane.publish_failed`
// o fallo del contenedor de Git).
type LaneApplyResult struct {
	Workspace    string                           `json:"workspace"`
	Target       string                           `json:"target"`
	Lane         string                           `json:"lane"`
	Applied      []LaneAppliedRepo                `json:"applied"`
	Unverified   []LaneUnverifiedRepo             `json:"unverified,omitempty"`
	Pending      []string                         `json:"pending,omitempty"`
	Skipped      []workspace.LaneApplySkipped     `json:"skipped"`
	Warnings     []string                         `json:"warnings"`
	PublishError *local.LaneIntegratePublishError `json:"publish_error,omitempty"`
}

func (r LaneApplyResult) Text() string {
	var b strings.Builder
	if len(r.Applied) == 0 {
		fmt.Fprintf(&b, "No hay cambios pendientes por integrar de la lane %s en %s (target %s)", r.Lane, r.Workspace, r.Target)
	} else {
		fmt.Fprintf(&b, "Lane %s integrada en %s (target %s):", r.Lane, r.Workspace, r.Target)
		for _, a := range r.Applied {
			fmt.Fprintf(&b, "\n  - %s -> %s (%s)", a.Repository, a.TargetBranch, shortOID(a.Commit))
		}
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "\n  - %s omitido (%s)", s.Repository, s.Status)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "\nAviso: %s", w)
	}
	return b.String()
}

// LaneDiff consulta el estado de integración de una lane sin modificar ningún
// repositorio y sin invocar Docker.
func LaneDiff(ctx context.Context, opts LaneDiffOptions) (LaneDiffResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LaneDiffResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return laneDiffAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

// LaneApply integra los cambios pendientes de una lane en los checkouts de
// `repositories/` bajo el candado del proyecto Compose y sin invocar Docker.
func LaneApply(ctx context.Context, opts LaneApplyOptions) (LaneApplyResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LaneApplyResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return laneApplyAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

// ParseLaneBaseFlags valida y parsea las opciones `--base <repo>=<revisión>`
// antes de tocar ningún repositorio (error `cli.usage`, código de salida 2).
func ParseLaneBaseFlags(raw []string, proj catalog.Project) (map[string]string, error) {
	parsed, err := parseLaneBaseSyntax(raw)
	if err != nil {
		return nil, err
	}
	if len(parsed) == 0 {
		return parsed, nil
	}
	known := make(map[string]bool, len(proj.Repositories()))
	for _, r := range proj.Repositories() {
		known[r.Name()] = true
	}
	for repo := range parsed {
		if !known[repo] {
			return nil, NewError(CategoryUsage, "cli.usage",
				fmt.Sprintf("el repositorio %q indicado en --base no pertenece al proyecto %s", repo, proj.ID()))
		}
	}
	return parsed, nil
}

func parseLaneBaseSyntax(raw []string) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	for _, entry := range raw {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 || idx == len(entry)-1 {
			return nil, NewError(CategoryUsage, "cli.usage",
				fmt.Sprintf("valor inválido para --base (%q): debe tener la forma <repo>=<revisión>", entry))
		}
		repo := strings.TrimSpace(entry[:idx])
		rev := strings.TrimSpace(entry[idx+1:])
		if repo == "" || rev == "" || repo != entry[:idx] || rev != entry[idx+1:] {
			return nil, NewError(CategoryUsage, "cli.usage",
				fmt.Sprintf("valor inválido para --base (%q): debe tener la forma <repo>=<revisión> sin espacios extra", entry))
		}
		if _, dup := out[repo]; dup {
			return nil, NewError(CategoryUsage, "cli.usage",
				fmt.Sprintf("el repositorio %q se repitió en --base", repo))
		}
		out[repo] = rev
	}
	return out, nil
}

func laneDiffAt(ctx context.Context, catalogDir, localFile string, opts LaneDiffOptions, deps openDeps) (LaneDiffResult, error) {
	deps = withLaneDefaults(deps)

	laneID, err := workspace.ParseLaneName(opts.Lane)
	if err != nil {
		return LaneDiffResult{}, NewError(CategoryUsage, "cli.usage", err.Error())
	}
	if _, err := parseLaneBaseSyntax(opts.Base); err != nil {
		return LaneDiffResult{}, err
	}
	lc, err := loadLaneContext(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return LaneDiffResult{}, err
	}
	baseOverrides, err := ParseLaneBaseFlags(opts.Base, lc.proj)
	if err != nil {
		return LaneDiffResult{}, err
	}
	if err := checkTargetRootAndPaths(lc.resolvedTarget.RootDir, lc.wsID); err != nil {
		return LaneDiffResult{}, err
	}

	project := workspace.ComposeProjectName(deps.ownerUID, lc.wsID)
	relayImg, err := resolveLaneGitImage(ctx, deps, project, lc.wsDir, lc.wsID, nil, false)
	if err != nil {
		return LaneDiffResult{}, err
	}

	paths := resolveWorkspaceStructurePaths(lc.wsDir)
	wsObs := workspace.NewAnchoredObserver(paths.reposDir, paths.lanesDir)
	relaySess, err := openLaneGitRelaySession(ctx, deps, lc, paths, wsObs, relayImg.ID)
	if err != nil {
		return LaneDiffResult{}, err
	}
	defer func() { _ = relaySess.Close() }()
	relayCtx := relaySess.WithContext(ctx)

	observations, err := observeReposForIntegration(relayCtx, deps, paths, wsObs, lc.proj, laneID, baseOverrides, false, relaySess)
	if err != nil {
		return LaneDiffResult{}, err
	}
	diffRes, err := workspace.BuildLaneDiff(workspace.LaneDiffInput{
		Lane:  laneID,
		Repos: observations,
	})
	if err != nil {
		var applyErr *workspace.LaneApplyError
		if errors.As(err, &applyErr) {
			msg := applyErr.Message
			if applyErr.Suggestion != "" {
				msg = fmt.Sprintf("%s; %s", msg, applyErr.Suggestion)
			}
			return LaneDiffResult{}, WrapError(CategoryGeneral, applyErr.Code, msg, err).WithDetails(applyErr)
		}
		return LaneDiffResult{}, mapLaneRelayError(ctx, relaySess, err)
	}
	return LaneDiffResult{
		Workspace: lc.wsID.String(),
		Target:    lc.ws.Target().String(),
		Lane:      diffRes.Lane,
		Repos:     diffRes.Repos,
	}, nil
}

func laneApplyAt(ctx context.Context, catalogDir, localFile string, opts LaneApplyOptions, deps openDeps) (LaneApplyResult, error) {
	deps = withLaneDefaults(deps)

	laneID, err := workspace.ParseLaneName(opts.Lane)
	if err != nil {
		return LaneApplyResult{}, NewError(CategoryUsage, "cli.usage", err.Error())
	}
	if opts.Message != "" {
		if err := workspace.ValidateLaneCommitMessage(opts.Message); err != nil {
			return LaneApplyResult{}, NewError(CategoryUsage, "cli.usage", err.Error())
		}
	}
	if _, err := parseLaneBaseSyntax(opts.Base); err != nil {
		return LaneApplyResult{}, err
	}

	lc, err := loadLaneContext(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return LaneApplyResult{}, err
	}
	baseOverrides, err := ParseLaneBaseFlags(opts.Base, lc.proj)
	if err != nil {
		return LaneApplyResult{}, err
	}
	if err := checkTargetRootAndPaths(lc.resolvedTarget.RootDir, lc.wsID); err != nil {
		return LaneApplyResult{}, err
	}

	// Candado compartido del proyecto Compose (el mismo que lane open / lane close).
	project := workspace.ComposeProjectName(deps.ownerUID, lc.wsID)
	lockFile, err := acquireWorkspaceLock(deps.workspaceLockBase, project, os.Getuid())
	if err != nil {
		return LaneApplyResult{}, err
	}
	defer releaseWorkspaceLock(lockFile)

	relayImg, err := resolveLaneGitImage(ctx, deps, project, lc.wsDir, lc.wsID, nil, false)
	if err != nil {
		return LaneApplyResult{}, err
	}

	paths := resolveWorkspaceStructurePaths(lc.wsDir)
	wsObs := workspace.NewAnchoredObserver(paths.reposDir, paths.lanesDir)
	relaySess, err := openLaneGitRelaySession(ctx, deps, lc, paths, wsObs, relayImg.ID)
	if err != nil {
		return LaneApplyResult{}, err
	}
	defer func() { _ = relaySess.Close() }()
	relayCtx := relaySess.WithContext(ctx)

	observations, err := observeReposForIntegration(relayCtx, deps, paths, wsObs, lc.proj, laneID, baseOverrides, true, relaySess)
	if err != nil {
		return LaneApplyResult{}, err
	}

	planRes, err := workspace.PlanLaneApply(workspace.LaneApplyInput{
		Lane:    laneID,
		Message: opts.Message,
		Strict:  opts.Strict,
		Repos:   observations,
	})
	if err != nil {
		var applyErr *workspace.LaneApplyError
		if errors.As(err, &applyErr) {
			msg := applyErr.Message
			if applyErr.Suggestion != "" {
				msg = fmt.Sprintf("%s; %s", msg, applyErr.Suggestion)
			}
			return LaneApplyResult{}, WrapError(CategoryGeneral, applyErr.Code, msg, err).WithDetails(applyErr)
		}
		var laneErr *workspace.LaneError
		if errors.As(err, &laneErr) && laneErr.Code == "cli.usage" {
			return LaneApplyResult{}, WrapError(CategoryUsage, "cli.usage", laneErr.Message, err)
		}
		return LaneApplyResult{}, mapLaneRelayError(ctx, relaySess, err)
	}

	applied := make([]LaneAppliedRepo, 0, len(planRes.Targets))
	skipped := nonNilSkipped(planRes.Skipped)
	warnings := nonNilStrings(planRes.Warnings)

	for i, tgt := range planRes.Targets {
		step := tgt.Step

		var createdCommit string
		stepCtx := local.WithLaneIntegrateCommitRecorder(relayCtx, func(_, oid string) {
			createdCommit = strings.TrimSpace(oid)
		})

		var stepPlan plan.Plan
		stepPlan.Add(step)
		if applyErr := deps.targetApplier.Apply(stepCtx, stepPlan); applyErr != nil {
			// Regla de ErrRelay: comprobar ANTES de clasificar PublishError/PrecheckError.
			if errors.Is(applyErr, local.ErrGitRelay) || errors.Is(applyErr, local.ErrDockerUnavailable) {
				classified := relaySess.ClassifyError(ctx, applyErr)
				var unvErr *local.LaneIntegrateUnverifiedRelayError
				isUnverified := errors.As(applyErr, &unvErr)

				var unverified []LaneUnverifiedRepo
				pendingStart := i
				if isUnverified {
					unverified = []LaneUnverifiedRepo{{
						Repository:   tgt.Repository,
						TargetBranch: tgt.TargetBranch,
						Commit:       unvErr.CreatedCommit,
					}}
					pendingStart = i + 1
				}
				pending := make([]string, 0, len(planRes.Targets)-pendingStart)
				for _, rem := range planRes.Targets[pendingStart:] {
					pending = append(pending, rem.Repository)
				}
				details := LaneApplyResult{
					Workspace:  lc.wsID.String(),
					Target:     lc.ws.Target().String(),
					Lane:       laneID.String(),
					Applied:    applied,
					Unverified: unverified,
					Pending:    pending,
					Skipped:    skipped,
					Warnings:   warnings,
				}
				causeLabel := fmt.Sprintf("fallo en el contenedor de Git: %v", classified)
				if errors.Is(classified, local.ErrDockerUnavailable) {
					causeLabel = fmt.Sprintf("Docker no disponible: %v", classified)
				}
				if len(applied) > 0 {
					msg := formatPartialApplyMessage(tgt.Repository, applied, pending, causeLabel)
					if isUnverified {
						msg = fmt.Sprintf("%s; %s quedó sin verificar: revisa su estado con `yoby lane diff %s %s`",
							msg, tgt.Repository, lc.wsID, laneID)
					}
					return LaneApplyResult{}, WrapError(CategoryGeneral, "lane.partial_apply", msg, classified).WithDetails(details)
				}
				code := "lane.git_container_failed"
				if errors.Is(classified, local.ErrDockerUnavailable) {
					code = "docker.unavailable"
				}
				msg := fmt.Sprintf("%s: %s", tgt.Repository, causeLabel)
				if isUnverified {
					msg = fmt.Sprintf("%s quedó sin verificar tras %s; revisa su estado con `yoby lane diff %s %s`",
						tgt.Repository, causeLabel, lc.wsID, laneID)
				}
				return LaneApplyResult{}, WrapError(CategoryGeneral, code, msg, classified).WithDetails(details)
			}

			pending := make([]string, 0, len(planRes.Targets)-i)
			for _, rem := range planRes.Targets[i:] {
				pending = append(pending, rem.Repository)
			}

			var pubErr *local.LaneIntegratePublishError
			if errors.As(applyErr, &pubErr) {
				details := LaneApplyResult{
					Workspace:    lc.wsID.String(),
					Target:       lc.ws.Target().String(),
					Lane:         laneID.String(),
					Applied:      applied,
					Pending:      pending,
					Skipped:      skipped,
					Warnings:     warnings,
					PublishError: pubErr,
				}
				return LaneApplyResult{}, WrapError(CategoryGeneral, "lane.publish_failed",
					formatPublishFailedMessage(tgt.Repository, applied, pending, pubErr), applyErr).WithDetails(details)
			}

			var preErr *local.LaneIntegratePrecheckError
			if errors.As(applyErr, &preErr) {
				details := LaneApplyResult{
					Workspace: lc.wsID.String(),
					Target:    lc.ws.Target().String(),
					Lane:      laneID.String(),
					Applied:   applied,
					Pending:   pending,
					Skipped:   skipped,
					Warnings:  warnings,
				}
				if len(applied) == 0 {
					code := preErr.Code
					if code == "" {
						code = "lane.target_dirty"
					}
					return LaneApplyResult{}, WrapError(CategoryGeneral, code,
						fmt.Sprintf("%s: %s", tgt.Repository, preErr.Message), applyErr).WithDetails(details)
				}
				return LaneApplyResult{}, WrapError(CategoryGeneral, "lane.partial_apply",
					formatPartialApplyMessage(tgt.Repository, applied, pending, preErr.Message), applyErr).WithDetails(details)
			}

			if len(applied) > 0 {
				details := LaneApplyResult{
					Workspace: lc.wsID.String(),
					Target:    lc.ws.Target().String(),
					Lane:      laneID.String(),
					Applied:   applied,
					Pending:   pending,
					Skipped:   skipped,
					Warnings:  warnings,
				}
				return LaneApplyResult{}, WrapError(CategoryGeneral, "lane.partial_apply",
					formatPartialApplyMessage(tgt.Repository, applied, pending, formatWorkspaceApplyError(applyErr)), applyErr).WithDetails(details)
			}
			return LaneApplyResult{}, WrapError(CategoryGeneral, "lane.apply_failed",
				fmt.Sprintf("%s: %s", tgt.Repository, formatWorkspaceApplyError(applyErr)), applyErr)
		}

		// El ejecutor entrega el OID verificado directamente en memoria (A2, R2-M2),
		// nunca inferido de una relectura posterior ni dependiente de archivos temporales.
		if createdCommit == "" {
			pending := make([]string, 0, len(planRes.Targets)-i)
			for _, rem := range planRes.Targets[i:] {
				pending = append(pending, rem.Repository)
			}
			pubErr := &local.LaneIntegratePublishError{
				RepoDir:        tgt.RepoDir,
				ExpectedBranch: tgt.TargetBranch,
				Message:        fmt.Sprintf("el ejecutor no devolvió el OID verificado tras integrar %s", tgt.Repository),
			}
			details := LaneApplyResult{
				Workspace:    lc.wsID.String(),
				Target:       lc.ws.Target().String(),
				Lane:         laneID.String(),
				Applied:      applied,
				Pending:      pending,
				Skipped:      skipped,
				Warnings:     warnings,
				PublishError: pubErr,
			}
			return LaneApplyResult{}, WrapError(CategoryGeneral, "lane.publish_failed",
				formatPublishFailedMessage(tgt.Repository, applied, pending, pubErr), pubErr).WithDetails(details)
		}
		applied = append(applied, LaneAppliedRepo{
			Repository:   tgt.Repository,
			TargetBranch: tgt.TargetBranch,
			Commit:       createdCommit,
			BaseCommit:   tgt.BaseCommit,
			LaneTipOID:   tgt.LaneTipOID,
		})
	}

	return LaneApplyResult{
		Workspace: lc.wsID.String(),
		Target:    lc.ws.Target().String(),
		Lane:      laneID.String(),
		Applied:   applied,
		Skipped:   skipped,
		Warnings:  warnings,
	}, nil
}

// verifyExpectedMainRepo comprueba que `repositories/<repo>` es un directorio real
// (sin enlaces simbólicos), contiene su propio `.git/` y su toplevel y gitdir de
// Git coinciden con la ruta esperada del workspace, devolviendo sus identidades
// `dev:ino` ancladas para verificarlas al ejecutar cada paso (A3).
func verifyExpectedMainRepo(ctx context.Context, deps openDeps, obs workspace.AnchoredObserver, repoName, repoDir string, relaySess *local.GitRelaySession) (ok bool, repoID, gitDirID, reason string, err error) {
	info, statErr := obs.StatRepo(repoName)
	if statErr != nil {
		return false, "", "", statErr.Error(), nil
	}
	if !info.Exists {
		return false, "", "", "el clon no existe en repositories/", nil
	}
	if info.IsSymlink {
		return false, "", "", "la ruta en repositories/ es un enlace simbólico", nil
	}
	if !info.IsDir {
		return false, "", "", "la ruta en repositories/ no es un directorio", nil
	}
	repoID = info.DevIno

	gitEntry := filepath.Join(repoDir, ".git")
	ginfo, gstatErr := obs.StatRepoGit(repoName)
	if gstatErr != nil {
		if errors.Is(gstatErr, workspace.ErrCheckoutSymlink) {
			return false, "", "", "la ruta en repositories/ es un enlace simbólico", nil
		}
		if errors.Is(gstatErr, workspace.ErrCheckoutNotDir) {
			return false, "", "", "la ruta en repositories/ no es un directorio", nil
		}
		return false, "", "", gstatErr.Error(), nil
	}
	if !ginfo.Exists {
		return false, "", "", "no contiene un repositorio Git (.git ausente)", nil
	}
	if ginfo.IsSymlink {
		return false, "", "", ".git es un enlace simbólico", nil
	}
	if !ginfo.IsDir {
		return false, "", "", ".git no es el directorio de un clon principal", nil
	}
	gitDirID = ginfo.DevIno

	paths, inspErr := deps.gitInspectPaths(ctx, repoDir)
	if inspErr != nil {
		if errors.Is(inspErr, local.ErrGitIncompatible) || errors.Is(inspErr, local.ErrGitRelay) || errors.Is(inspErr, local.ErrDockerUnavailable) {
			return false, "", "", "", mapLaneRelayError(ctx, relaySess, inspErr)
		}
		return false, "", "", fmt.Sprintf("no se pudo inspeccionar el repositorio Git: %v", inspErr), nil
	}
	cleanRepoDir := filepath.Clean(repoDir)
	if filepath.Clean(paths.TopLevel) != cleanRepoDir {
		return false, "", "", fmt.Sprintf("el toplevel de Git (%s) no coincide con %s", paths.TopLevel, repoDir), nil
	}
	wantGitDir := filepath.Clean(gitEntry)
	if filepath.Clean(paths.GitDir) != wantGitDir || filepath.Clean(paths.CommonDir) != wantGitDir {
		return false, "", "", fmt.Sprintf("el directorio Git (%s) no coincide con %s", paths.GitDir, gitEntry), nil
	}
	return true, repoID, gitDirID, "", nil
}

func markRepoUnavailableOrFatal(ctx context.Context, relaySess *local.GitRelaySession, obs *workspace.LaneIntegrationRepoObservation, detail string, err error) (bool, error) {
	if err == nil {
		return false, nil
	}
	if errors.Is(err, local.ErrGitIncompatible) || errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) || ctx.Err() != nil {
		return false, mapLaneRelayError(ctx, relaySess, err)
	}
	obs.RepoUnavailable = true
	obs.RepoUnavailableReason = fmt.Sprintf("%s: %v", detail, err)
	return true, nil
}

func isWorkspaceCleanWithoutIgnored(st workspace.LaneWorktreeStatus) bool {
	return len(st.DirtyFiles) == 0 && len(st.IndexFlagFiles) == 0 && len(st.InProgressOps) == 0
}

func isBaseErrorCodeCmd(code string) bool {
	return code == "lane.base_not_found" || code == "lane.base_unknown" || code == "lane.base_invalid"
}

func observeReposForIntegration(ctx context.Context, deps openDeps, paths workspaceStructurePaths, wsObs workspace.AnchoredObserver, proj catalog.Project, laneID catalog.ID, baseOverrides map[string]string, forApply bool, relaySess *local.GitRelaySession) ([]workspace.LaneIntegrationRepoObservation, error) {
	repos := proj.Repositories()
	out := make([]workspace.LaneIntegrationRepoObservation, 0, len(repos))
	for i, r := range repos {
		obs, err := observeSingleRepoForIntegration(ctx, deps, paths, wsObs, r.Name(), i == 0, laneID, baseOverrides, forApply, relaySess)
		if err != nil {
			return nil, err
		}
		out = append(out, obs)
	}
	return out, nil
}

func observeSingleRepoForIntegration(ctx context.Context, deps openDeps, paths workspaceStructurePaths, wsObs workspace.AnchoredObserver, repoName string, isPrimary bool, laneID catalog.ID, baseOverrides map[string]string, forApply bool, relaySess *local.GitRelaySession) (workspace.LaneIntegrationRepoObservation, error) {
	repoDir := filepath.Join(paths.reposDir, repoName)
	expectedBranch := workspace.LaneBranch(laneID)
	expectedFullRef := workspace.LaneFullRef(laneID)

	obs := workspace.LaneIntegrationRepoObservation{
		Repository: repoName,
		RepoDir:    repoDir,
		IsPrimary:  isPrimary,
	}

	ok, repoID, gitDirID, reason, err := verifyExpectedMainRepo(ctx, deps, wsObs, repoName, repoDir, relaySess)
	if err != nil {
		return obs, err
	}
	if !ok {
		obs.RepoUnavailable = true
		obs.RepoUnavailableReason = reason
		return obs, nil
	}
	obs.RepoIdentity = repoID
	obs.GitDirIdentity = gitDirID

	// M1: comprobar la ruta esperada de la lane sin seguir enlaces simbólicos.
	laneDir := filepath.Join(paths.lanesDir, laneID.String())
	if linfo, lerr := wsObs.StatLane(laneID.String()); lerr != nil {
		obs.WorktreeIncomplete = true
		obs.WorktreeIncompleteReason = fmt.Sprintf("no se pudo inspeccionar la ruta de la lane %s: %v", laneDir, lerr)
		return obs, nil
	} else if linfo.Exists && (linfo.IsSymlink || !linfo.IsDir) {
		obs.WorktreeIncomplete = true
		obs.WorktreeIncompleteReason = fmt.Sprintf("la ruta de la lane %s es un enlace simbólico o no es un directorio", laneDir)
		return obs, nil
	}

	expectedWTPath := filepath.Join(laneDir, repoName)
	expectedWTExistsAsDir := false
	if winfo, werr := wsObs.StatLaneRepo(laneID.String(), repoName); werr != nil {
		if errors.Is(werr, workspace.ErrCheckoutSymlink) || errors.Is(werr, workspace.ErrCheckoutNotDir) {
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = fmt.Sprintf("la ruta de la lane %s es un enlace simbólico o no es un directorio", laneDir)
			return obs, nil
		}
		obs.WorktreeIncomplete = true
		obs.WorktreeIncompleteReason = fmt.Sprintf("no se pudo inspeccionar el worktree %s: %v", expectedWTPath, werr)
		return obs, nil
	} else if winfo.Exists {
		if winfo.IsSymlink || !winfo.IsDir {
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = fmt.Sprintf("la ruta del worktree %s es un enlace simbólico o no es un directorio", expectedWTPath)
			return obs, nil
		}
		expectedWTExistsAsDir = true
	}

	// Inspeccionar los worktrees registrados para detectar lanes abiertas o alteradas,
	// cruzando tanto la ruta esperada como la rama `refs/heads/lane/<nombre>` (M1).
	wts, err := deps.gitListWorktrees(ctx, repoDir)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron listar los worktrees", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	cleanRepoDir := filepath.Clean(repoDir)
	var openWTPath string
	var matchedWTCount int
	for _, wt := range wts {
		if filepath.Clean(wt.Path) == cleanRepoDir {
			continue
		}
		ln, _, isLaneWT := workspace.SplitLaneWorktreePath(wt.Path, paths.wsDir, paths.lanesDir)
		isTargetLanePath := isLaneWT && ln == laneID.String()
		isTargetLaneBranch := !wt.Detached && wt.Branch == expectedFullRef
		if !isTargetLanePath && !isTargetLaneBranch {
			continue
		}
		matchedWTCount++
		if isTargetLaneBranch && !isTargetLanePath {
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = fmt.Sprintf("la rama %s está abierta en un worktree fuera de la ruta esperada (%s)", expectedBranch, wt.Path)
			continue
		}
		hostLane, hostRel, inHost := workspace.SplitHostLaneWorktreePath(wt.Path, paths.wsDir, paths.lanesDir)
		missing, missErr := worktreeCheckoutMissing(ctx, deps, wt.Path, repoDir, wt.Prunable, paths.wsDir, paths.lanesDir)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo comprobar el checkout del worktree", missErr); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		switch {
		case matchedWTCount > 1:
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = "hay más de un worktree registrado para esta lane"
		case !inHost || hostLane != laneID.String() || hostRel != repoName:
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = fmt.Sprintf("worktree registrado en ruta inesperada (%s)", wt.Path)
		case missing:
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = "falta el checkout del worktree de la lane o su enlace .git está dañado"
		case wt.Detached:
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = "el worktree de la lane está en HEAD separado"
		case wt.Branch != expectedFullRef:
			actualBranch := strings.TrimPrefix(wt.Branch, "refs/heads/")
			obs.WorktreeIncomplete = true
			obs.WorktreeIncompleteReason = fmt.Sprintf("el worktree de la lane está en la rama %q en lugar de %q", actualBranch, expectedBranch)
		default:
			obs.LaneWorktreeOpen = true
			openWTPath = wt.Path
		}
	}
	if !obs.WorktreeIncomplete && expectedWTExistsAsDir && matchedWTCount == 0 {
		obs.WorktreeIncomplete = true
		obs.WorktreeIncompleteReason = fmt.Sprintf("existe %s en disco pero no está registrado como worktree de la lane", expectedWTPath)
	}
	if obs.WorktreeIncomplete {
		return obs, nil
	}

	// Rama de la lane en el clon principal.
	laneTipOID, hasLaneBranch, err := deps.gitLookupRef(ctx, repoDir, expectedFullRef)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo consultar la rama de la lane", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	obs.HasLaneBranch = hasLaneBranch
	obs.LaneTipOID = laneTipOID
	if !hasLaneBranch {
		return obs, nil
	}
	// Verificar que el objeto commit de la punta exista realmente (M4).
	if _, err := deps.gitResolveCommit(ctx, repoDir, laneTipOID); err != nil {
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "el objeto commit de la punta de la lane no es accesible", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
	}

	// En `apply`, revisar trabajo sin commit en el worktree abierto de la lane
	// y en el destino de todo repo con rama antes de cualquier cortocircuito (M3).
	if forApply {
		if obs.LaneWorktreeOpen {
			st, stErr := deps.gitInspectStatus(ctx, openWTPath)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo inspeccionar el estado del worktree de la lane", stErr); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			obs.LaneStatus = toWorkspaceWorktreeStatus(st)
		}
		tst, tstErr := deps.gitInspectStatus(ctx, repoDir)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo inspeccionar el estado del checkout destino", tstErr); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		obs.TargetStatus = toWorkspaceWorktreeStatus(tst)
	}

	// Destino actual de repositories/<repo>.
	headRef, headSym, err := local.GitReadHeadSymbolicRef(ctx, repoDir)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo leer HEAD del destino", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	if headSym {
		obs.TargetBranch = strings.TrimPrefix(headRef, "refs/heads/")
		targetOID, exists, err := deps.gitLookupRef(ctx, repoDir, headRef)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo resolver la rama destino", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		if !exists {
			obs.RepoUnavailable = true
			obs.RepoUnavailableReason = fmt.Sprintf("la rama destino %q no tiene commits", obs.TargetBranch)
			return obs, nil
		}
		obs.TargetOID = targetOID
	} else {
		obs.TargetDetached = true
		targetOID, err := deps.gitResolveCommit(ctx, repoDir, "HEAD")
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo resolver HEAD del destino", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		obs.TargetOID = targetOID
	}

	targetTreeOID, err := local.GitResolveTree(ctx, repoDir, obs.TargetOID)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo resolver el árbol del destino", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	obs.TargetTreeOID = targetTreeOID

	if !isPrimary {
		originDef, ok, err := local.GitReadOriginDefaultBranch(ctx, repoDir)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo consultar refs/remotes/origin/HEAD", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		obs.OriginDefaultBranchKnown = ok
		obs.OriginDefaultBranch = originDef
	}

	// Fuentes de base de origen: --base > yobyBase > reflog.
	histIn := workspace.LaneHistoryInput{
		Repository:   repoName,
		Lane:         laneID,
		TargetBranch: obs.TargetBranch,
		TargetOID:    obs.TargetOID,
		LaneTipOID:   laneTipOID,
	}
	if baseRev, hasFlag := baseOverrides[repoName]; hasFlag {
		histIn.BaseFlagSet = true
		histIn.BaseFlagRev = baseRev
		oid, resErr := deps.gitResolveCommit(ctx, repoDir, baseRev)
		if resErr != nil {
			if errors.Is(resErr, local.ErrGitIncompatible) || errors.Is(resErr, local.ErrGitRelay) || errors.Is(resErr, local.ErrDockerUnavailable) || ctx.Err() != nil {
				return obs, mapLaneRelayError(ctx, relaySess, resErr)
			}
			histIn.BaseFlagMissing = true
		} else {
			histIn.BaseFlagCommit = oid
		}
	} else {
		regRaw, regFound, err := local.GitReadLaneBase(ctx, repoDir, expectedBranch)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo leer la base registrada", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		if regFound {
			histIn.RegisteredBaseSet = true
			oid, resErr := deps.gitResolveCommit(ctx, repoDir, regRaw)
			if resErr != nil {
				if errors.Is(resErr, local.ErrGitIncompatible) || errors.Is(resErr, local.ErrGitRelay) || errors.Is(resErr, local.ErrDockerUnavailable) || ctx.Err() != nil {
					return obs, mapLaneRelayError(ctx, relaySess, resErr)
				}
				histIn.RegisteredBaseInvalid = true
			} else {
				histIn.RegisteredBaseCommit = oid
			}
		} else {
			reflogOID, reflogFound, err := local.GitReadBranchCreationBase(ctx, repoDir, expectedFullRef)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo leer el reflog de creación", err); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			if reflogFound {
				histIn.ReflogBaseSet = true
				oid, resErr := deps.gitResolveCommit(ctx, repoDir, reflogOID)
				if resErr != nil {
					if errors.Is(resErr, local.ErrGitIncompatible) || errors.Is(resErr, local.ErrGitRelay) || errors.Is(resErr, local.ErrDockerUnavailable) || ctx.Err() != nil {
						return obs, mapLaneRelayError(ctx, relaySess, resErr)
					}
					histIn.ReflogBaseInvalid = true
				} else {
					histIn.ReflogBaseCommit = oid
				}
			}
		}
	}

	resolvedBase := workspace.ResolveLaneBase(histIn)
	if resolvedBase.Blocked != nil {
		obs.History = workspace.AnalyzeLaneHistory(histIn)
		return obs, nil
	}

	// Relaciones de ascendencia y marcas en la historia del destino.
	baseAncLane, err := local.GitIsAncestor(ctx, repoDir, resolvedBase.Commit, laneTipOID)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo comprobar la ascendencia de la base", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	histIn.BaseIsAncestorOfLane = baseAncLane
	if !baseAncLane {
		obs.History = workspace.AnalyzeLaneHistory(histIn)
		return obs, nil
	}

	targetContainsBase, err := local.GitIsAncestor(ctx, repoDir, resolvedBase.Commit, obs.TargetOID)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo comprobar si el destino contiene la base", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	histIn.TargetContainsBase = targetContainsBase

	laneInTarget, err := local.GitIsAncestor(ctx, repoDir, laneTipOID, obs.TargetOID)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo comprobar si la lane está en el destino", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	histIn.LaneIsAncestorOfTarget = laneInTarget

	targetInLane, err := local.GitIsAncestor(ctx, repoDir, obs.TargetOID, laneTipOID)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo comprobar si el destino está en la lane", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	obs.TargetContainedInLane = targetInLane

	rawMarks, err := local.GitListLaneMarks(ctx, repoDir, obs.TargetOID, resolvedBase.Commit, laneID.String())
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron leer las marcas de integración", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	var pendingLaneCommits []string
	tipMarkedValid := false
	for _, m := range rawMarks {
		if m.Lane != laneID.String() || m.BaseCommit != resolvedBase.Commit {
			continue
		}
		laneCommitAnc, err := local.GitIsCommitAncestor(ctx, repoDir, m.LaneCommit, laneTipOID)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo validar una marca de integración", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		integInLane := false
		if laneCommitAnc {
			if m.LaneCommit == laneTipOID {
				tipMarkedValid = true
			}
			integInLane, err = local.GitIsCommitAncestor(ctx, repoDir, m.IntegrationCommit, laneTipOID)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo comprobar la incorporación de una marca", err); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			if !integInLane {
				pendingLaneCommits = append(pendingLaneCommits, m.LaneCommit)
			}
		}
		histIn.Marks = append(histIn.Marks, workspace.LaneMarkObservation{
			IntegrationCommit:    m.IntegrationCommit,
			Lane:                 m.Lane,
			LaneCommit:           m.LaneCommit,
			BaseCommit:           m.BaseCommit,
			LaneCommitIsAncestor: laneCommitAnc,
			IntegrationIsInLane:  integInLane,
		})
	}

	// Cortocircuito: sin_cambios (punta == base) o integrada (marca válida o contención).
	if laneTipOID == resolvedBase.Commit || tipMarkedValid || laneInTarget {
		obs.History = workspace.AnalyzeLaneHistory(histIn)
		return obs, nil
	}

	// Merge-bases y consultas de ascendencia requeridas por el núcleo puro.
	mbs, err := local.GitMergeBases(ctx, repoDir, obs.TargetOID, laneTipOID)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron calcular las bases comunes", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	histIn.TargetLaneMergeBases = mbs

	queries := workspace.RequiredLaneAncestryQueries(resolvedBase.Commit, mbs, pendingLaneCommits)
	for _, q := range queries {
		isAnc, err := local.GitIsAncestor(ctx, repoDir, q.Ancestor, q.Descendant)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo consultar la ascendencia en la historia", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		if isAnc {
			histIn.Ancestry = append(histIn.Ancestry, q)
		}
	}

	// En caso B, evaluar la linealidad del tramo nuevo incluso si hay ambigüedad
	// para que `lane.unsupported` (nivel 8) prevalezca sobre `lane.ambiguous` (nivel 9, M5).
	analysis := workspace.AnalyzeLaneHistory(histIn)
	if analysis.ShortCircuit == "" && analysis.Case == workspace.LaneMergeCaseB && !(analysis.Blocked != nil && isBaseErrorCodeCmd(analysis.Blocked.Code)) {
		merges, err := local.GitListMergeCommits(ctx, repoDir, laneTipOID, analysis.LinearityExcludeOIDs)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron listar los merges del tramo", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		histIn.CaseBMergeCommits = merges
		analysis = workspace.AnalyzeLaneHistory(histIn)
	}
	obs.History = analysis

	// Commits que trae la lane (para `diff` y para el mensaje por defecto de `apply`).
	commits, err := local.GitListCommits(ctx, repoDir, laneTipOID, analysis.CommitListExcludeOIDs)
	if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron listar los commits de la lane", err); fatal != nil {
		return obs, fatal
	} else if unavail {
		return obs, nil
	}
	if len(commits) > 0 {
		obs.Commits = make([]workspace.LaneIntegrationCommit, 0, len(commits))
		for _, c := range commits {
			obs.Commits = append(obs.Commits, workspace.LaneIntegrationCommit{
				OID:     c.OID,
				Subject: c.Subject,
				IsMerge: c.IsMerge,
			})
		}
	}

	// Destino virtual y merge-tree si el preflight de historia no bloqueó.
	if analysis.Blocked == nil && analysis.ShortCircuit == "" {
		mergeTargetOID := obs.TargetOID
		if analysis.NeedsVirtualTarget {
			vtOID, err := local.GitCreateVirtualTarget(ctx, repoDir, obs.TargetOID, analysis.VirtualTargetExtraParents)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo construir el destino virtual", err); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			mergeTargetOID = vtOID
		}

		mt, err := local.GitMergeTree(ctx, repoDir, mergeTargetOID, laneTipOID)
		if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo calcular merge-tree", err); fatal != nil {
			return obs, fatal
		} else if unavail {
			return obs, nil
		}
		if mt.HasConflicts {
			obs.HasConflicts = true
			obs.Conflicts = make([]workspace.LaneIntegrationConflict, 0, len(mt.Conflicts))
			for _, c := range mt.Conflicts {
				obs.Conflicts = append(obs.Conflicts, workspace.LaneIntegrationConflict{
					Type:    c.Type,
					Paths:   c.Paths,
					Message: c.Message,
				})
			}
		} else {
			obs.FinalTreeOID = mt.TreeOID
			gitlinks, err := local.GitFindGitlinks(ctx, repoDir, obs.TargetOID, obs.FinalTreeOID)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron inspeccionar submódulos", err); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			obs.Gitlinks = gitlinks

			if obs.FinalTreeOID != obs.TargetTreeOID {
				changes, err := local.GitDiffTreeNameStatus(ctx, repoDir, obs.TargetOID, obs.FinalTreeOID)
				if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron calcular los archivos cambiados", err); fatal != nil {
					return obs, fatal
				} else if unavail {
					return obs, nil
				}
				obs.Files = make([]workspace.LaneIntegrationFile, 0, len(changes))
				for _, ch := range changes {
					obs.Files = append(obs.Files, workspace.LaneIntegrationFile{
						Status:  ch.Status,
						Path:    ch.Path,
						OldPath: ch.OldPath,
					})
				}
			}
		}
	}

	// Comprobaciones exclusivas de `apply` para repos con cambios efectivos
	// (árbol del índice solo si el destino está limpio para evitar fallos con UU,
	// colisiones en disco e identidad de autor/committer; M2).
	noEffectiveChanges := !obs.HasConflicts && analysis.Blocked == nil && len(obs.Gitlinks) == 0 &&
		obs.FinalTreeOID != "" && obs.TargetTreeOID != "" && obs.FinalTreeOID == obs.TargetTreeOID
	if forApply && !noEffectiveChanges {
		if isWorkspaceCleanWithoutIgnored(obs.TargetStatus) {
			idxTree, err := local.GitWriteIndexTree(ctx, repoDir)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudo leer el árbol del índice", err); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			obs.TargetIndexTreeOID = idxTree
		}

		if !obs.HasConflicts && obs.FinalTreeOID != "" && obs.FinalTreeOID != obs.TargetTreeOID {
			collisions, err := local.GitCheckTargetCollisions(ctx, repoDir, obs.TargetOID, obs.FinalTreeOID)
			if unavail, fatal := markRepoUnavailableOrFatal(ctx, relaySess, &obs, "no se pudieron comprobar colisiones en el destino", err); fatal != nil {
				return obs, fatal
			} else if unavail {
				return obs, nil
			}
			obs.TargetCollisions = collisions
		}

		if idErr := local.GitCheckCommitIdentity(ctx, repoDir); idErr != nil {
			if errors.Is(idErr, local.ErrGitIncompatible) || errors.Is(idErr, local.ErrGitRelay) || errors.Is(idErr, local.ErrDockerUnavailable) || ctx.Err() != nil {
				return obs, mapLaneRelayError(ctx, relaySess, idErr)
			}
			obs.IdentityMissing = true
		}
	}

	return obs, nil
}

// observeLaneListIntegration consulta el estado de integración por commits de
// cada lane abierta para `yoby lane list`, sin `merge-tree` ni arrancar el workspace.
func observeLaneListIntegration(ctx context.Context, deps openDeps, paths workspaceStructurePaths, wsObs workspace.AnchoredObserver, lanes []workspace.LaneSummary, relaySess *local.GitRelaySession) ([]workspace.LaneSummary, error) {
	if len(lanes) == 0 {
		return lanes, nil
	}
	byLane := make(map[string]map[string]workspace.LaneListRepoIntegrationInput, len(lanes))
	for _, lane := range lanes {
		repoNames := make([]string, 0, len(lane.Worktrees)+len(lane.MissingRepositories))
		seen := map[string]bool{}
		for _, wt := range lane.Worktrees {
			if !seen[wt.Repository] {
				seen[wt.Repository] = true
				repoNames = append(repoNames, wt.Repository)
			}
		}
		for _, missing := range lane.MissingRepositories {
			if !seen[missing] {
				seen[missing] = true
				repoNames = append(repoNames, missing)
			}
		}

		repoInputs := make(map[string]workspace.LaneListRepoIntegrationInput, len(repoNames))
		expectedBranch := "lane/" + lane.Name
		expectedFullRef := "refs/heads/" + expectedBranch

		for _, repoName := range repoNames {
			in, err := observeSingleRepoForListIntegration(ctx, deps, paths, wsObs, repoName, lane.Name, expectedBranch, expectedFullRef, relaySess)
			if err != nil {
				return nil, err
			}
			repoInputs[repoName] = in
		}
		byLane[lane.Name] = repoInputs
	}
	return workspace.ApplyLaneListIntegration(lanes, byLane), nil
}

func observeSingleRepoForListIntegration(ctx context.Context, deps openDeps, paths workspaceStructurePaths, wsObs workspace.AnchoredObserver, repoName, laneName, expectedBranch, expectedFullRef string, relaySess *local.GitRelaySession) (workspace.LaneListRepoIntegrationInput, error) {
	repoDir := filepath.Join(paths.reposDir, repoName)
	ok, _, _, _, err := verifyExpectedMainRepo(ctx, deps, wsObs, repoName, repoDir, relaySess)
	if err != nil {
		return workspace.LaneListRepoIntegrationInput{}, err
	}
	if !ok {
		return workspace.LaneListRepoIntegrationInput{RepoUnavailable: true}, nil
	}

	isFatal := func(e error) bool {
		return errors.Is(e, local.ErrGitIncompatible) || errors.Is(e, local.ErrGitRelay) || errors.Is(e, local.ErrDockerUnavailable) || ctx.Err() != nil
	}

	laneTipOID, hasBranch, err := deps.gitLookupRef(ctx, repoDir, expectedFullRef)
	if err != nil {
		if isFatal(err) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return workspace.LaneListRepoIntegrationInput{RepoUnavailable: true}, nil
	}
	if !hasBranch {
		return workspace.LaneListRepoIntegrationInput{HasLaneBranch: false}, nil
	}

	// Destino actual (rama o HEAD separado).
	var targetOID string
	headRef, headSym, err := local.GitReadHeadSymbolicRef(ctx, repoDir)
	if err != nil {
		if isFatal(err) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return workspace.LaneListRepoIntegrationInput{RepoUnavailable: true}, nil
	}
	if headSym {
		oid, exists, err := deps.gitLookupRef(ctx, repoDir, headRef)
		if err != nil {
			if isFatal(err) {
				return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
			}
			return workspace.LaneListRepoIntegrationInput{RepoUnavailable: true}, nil
		}
		if !exists {
			return workspace.LaneListRepoIntegrationInput{RepoUnavailable: true}, nil
		}
		targetOID = oid
	} else {
		oid, err := deps.gitResolveCommit(ctx, repoDir, "HEAD")
		if err != nil {
			if isFatal(err) {
				return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
			}
			return workspace.LaneListRepoIntegrationInput{RepoUnavailable: true}, nil
		}
		targetOID = oid
	}

	// Base de origen: yobyBase > reflog.
	var baseOID string
	regRaw, regFound, err := local.GitReadLaneBase(ctx, repoDir, expectedBranch)
	if err != nil {
		if isFatal(err) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return workspace.LaneListRepoIntegrationInput{HasLaneBranch: true, LaneTipOID: laneTipOID}, nil
	}
	if regFound {
		if oid, resErr := deps.gitResolveCommit(ctx, repoDir, regRaw); resErr == nil {
			baseOID = oid
		} else if isFatal(resErr) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, resErr)
		}
	} else {
		reflogOID, reflogFound, err := local.GitReadBranchCreationBase(ctx, repoDir, expectedFullRef)
		if err != nil {
			if isFatal(err) {
				return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
			}
			return workspace.LaneListRepoIntegrationInput{HasLaneBranch: true, LaneTipOID: laneTipOID}, nil
		}
		if reflogFound {
			if oid, resErr := deps.gitResolveCommit(ctx, repoDir, reflogOID); resErr == nil {
				baseOID = oid
			} else if isFatal(resErr) {
				return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, resErr)
			}
		}
	}

	in := workspace.LaneListRepoIntegrationInput{
		HasLaneBranch: true,
		BaseCommit:    baseOID,
		LaneTipOID:    laneTipOID,
	}
	if baseOID == "" {
		return in, nil
	}

	baseAncLane, err := local.GitIsAncestor(ctx, repoDir, baseOID, laneTipOID)
	if err != nil {
		if isFatal(err) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return in, nil
	}
	in.BaseIsAncestorOfLane = baseAncLane
	if !baseAncLane || laneTipOID == baseOID {
		return in, nil
	}

	laneInTarget, err := local.GitIsAncestor(ctx, repoDir, laneTipOID, targetOID)
	if err != nil {
		if isFatal(err) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return in, nil
	}
	in.LaneIsAncestorOfTarget = laneInTarget
	if laneInTarget {
		return in, nil
	}

	rawMarks, err := local.GitListLaneMarks(ctx, repoDir, targetOID, baseOID, laneName)
	if err != nil {
		if isFatal(err) {
			return workspace.LaneListRepoIntegrationInput{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return in, nil
	}
	for _, m := range rawMarks {
		if m.Lane == laneName && m.BaseCommit == baseOID && m.LaneCommit == laneTipOID {
			in.TipMarkedValid = true
			break
		}
	}
	return in, nil
}

func toWorkspaceWorktreeStatus(st local.WorktreeStatus) workspace.LaneWorktreeStatus {
	return workspace.LaneWorktreeStatus{
		DirtyFiles:     st.DirtyFiles,
		IgnoredFiles:   st.IgnoredFiles,
		IndexFlagFiles: st.IndexFlagFiles,
		InProgressOps:  st.InProgressOps,
	}
}

func shortOID(oid string) string {
	if len(oid) > 12 {
		return oid[:12]
	}
	return oid
}

func nonNilSkipped(in []workspace.LaneApplySkipped) []workspace.LaneApplySkipped {
	if in == nil {
		return []workspace.LaneApplySkipped{}
	}
	return in
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func formatPartialApplyMessage(failedRepo string, applied []LaneAppliedRepo, pending []string, cause string) string {
	appliedNames := make([]string, 0, len(applied))
	for _, a := range applied {
		appliedNames = append(appliedNames, a.Repository)
	}
	return fmt.Sprintf("integración parcial: falló %s (%s); integrados: %s; pendientes: %s (los commits ya creados se conservaron)",
		failedRepo, cause, strings.Join(appliedNames, ", "), strings.Join(pending, ", "))
}

func formatPublishFailedMessage(failedRepo string, applied []LaneAppliedRepo, pending []string, pubErr *local.LaneIntegratePublishError) string {
	if len(applied) == 0 {
		return fmt.Sprintf("%s: %s", failedRepo, pubErr.Message)
	}
	appliedNames := make([]string, 0, len(applied))
	for _, a := range applied {
		appliedNames = append(appliedNames, a.Repository)
	}
	return fmt.Sprintf("%s: %s; integrados previos: %s; pendientes: %s",
		failedRepo, pubErr.Message, strings.Join(appliedNames, ", "), strings.Join(pending, ", "))
}
