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
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// LaneOpenOptions agrupa los parámetros de `yoby lane open <ws> <nombre>`.
type LaneOpenOptions struct {
	Workspace string
	Lane      string
	From      string
	Resume    bool
	Here      bool
	Progress  io.Writer
}

// LaneOpenResult describe el resultado exitoso de `yoby lane open`.
type LaneOpenResult struct {
	Workspace   string                          `json:"workspace"`
	Target      string                          `json:"target"`
	Lane        string                          `json:"lane"`
	Session     string                          `json:"session"`
	Mode        string                          `json:"mode"`
	Container   OpenContainerResult             `json:"container"`
	Worktrees   []workspace.LanePlannedWorktree `json:"worktrees"`
	ClonedRepos []string                        `json:"cloned_repositories"`
	Terminal    string                          `json:"terminal,omitempty"`
	Warnings    []string                        `json:"warnings"`
	here        bool
}

func (r LaneOpenResult) Text() string {
	if r.here {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Lane %s abierta en el workspace %s (target %s)", r.Lane, r.Workspace, r.Target)
	fmt.Fprintf(&b, "\nSesión: %s", r.Session)
	for _, wt := range r.Worktrees {
		fmt.Fprintf(&b, "\n  - %s: %s (%s)", wt.Repository, wt.Path, wt.Branch)
	}
	if r.Terminal != "" {
		fmt.Fprintf(&b, "\nTerminal: %s", r.Terminal)
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "\nAviso: %s", w)
	}
	return b.String()
}

// LaneListOptions agrupa los parámetros de `yoby lane list <ws>`.
type LaneListOptions struct {
	Workspace string
}

// LaneListResult describe el resultado de `yoby lane list <ws>`.
type LaneListResult struct {
	Workspace string                  `json:"workspace"`
	Target    string                  `json:"target"`
	Lanes     []workspace.LaneSummary `json:"lanes"`
}

func (r LaneListResult) Text() string {
	if len(r.Lanes) == 0 {
		return fmt.Sprintf("No hay lanes activas en %s", r.Workspace)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Lanes en %s (target %s):", r.Workspace, r.Target)
	for _, lane := range r.Lanes {
		status := "completa"
		if lane.Status != workspace.LaneStatusComplete {
			status = "incompleta"
		}
		if lane.Integration != "" {
			fmt.Fprintf(&b, "\n- %s [%s] (integración: %s)", lane.Name, status, lane.Integration)
		} else {
			fmt.Fprintf(&b, "\n- %s [%s]", lane.Name, status)
		}
		for _, wt := range lane.Worktrees {
			ref := wt.Branch
			if wt.Detached {
				ref = "HEAD separado"
			}
			extra := ""
			if wt.Integration != "" {
				extra += fmt.Sprintf(" [%s]", wt.Integration)
			}
			if wt.Prunable || wt.Missing {
				extra += " (checkout ausente)"
			}
			if wt.Locked {
				extra += " (bloqueado)"
			}
			fmt.Fprintf(&b, "\n    %s: %s (%s)%s", wt.Repository, wt.Path, ref, extra)
		}
		if len(lane.MissingRepositories) > 0 {
			fmt.Fprintf(&b, "\n    faltan repos: %s", strings.Join(lane.MissingRepositories, ", "))
		}
	}
	return b.String()
}

// LaneCloseOptions agrupa los parámetros de `yoby lane close <ws> <nombre>`.
type LaneCloseOptions struct {
	Workspace string
	Lane      string
}

// LaneCloseWorktree describe un worktree retirado, pendiente o con rama conservada.
type LaneCloseWorktree struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	HEAD       string `json:"head,omitempty"`
}

// LaneCloseResult describe el resultado del cierre de una lane (completo o parcial en detalles de error).
type LaneCloseResult struct {
	Workspace         string              `json:"workspace"`
	Target            string              `json:"target"`
	Lane              string              `json:"lane"`
	SessionStopped    bool                `json:"session_stopped"`
	RemovedWorktrees  []LaneCloseWorktree `json:"removed_worktrees"`
	PendingWorktrees  []LaneCloseWorktree `json:"pending_worktrees,omitempty"`
	PreservedBranches []LaneCloseWorktree `json:"preserved_branches"`
}

func (r LaneCloseResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Lane %s cerrada en %s (target %s)", r.Lane, r.Workspace, r.Target)
	if r.SessionStopped {
		b.WriteString("\nSesión detenida")
	}
	for _, wt := range r.RemovedWorktrees {
		fmt.Fprintf(&b, "\n  - retirado %s (%s); rama %s conservada", wt.Repository, wt.Path, wt.Branch)
	}
	return b.String()
}

// GitRelayHiddenSubcommand es el subcomando interno oculto que ejecuta el
// servidor del relevo Git dentro del contenedor desechable (ADR-0021).
const GitRelayHiddenSubcommand = local.GitRelayHiddenSubcommand

// ServeGitRelay ejecuta el servidor del relevo Git sobre in y out.
func ServeGitRelay(ctx context.Context, in io.Reader, out io.Writer) error {
	return local.ServeGitRelay(ctx, in, out)
}

// LaneOpen crea o retoma una lane dentro de un workspace local y abre su sesión.
func LaneOpen(ctx context.Context, opts LaneOpenOptions) (LaneOpenResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LaneOpenResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return laneOpenAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

// LaneList consulta las lanes registradas en Git para un workspace local sin
// arrancar ni necesitar Docker.
func LaneList(ctx context.Context, opts LaneListOptions) (LaneListResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LaneListResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return laneListAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

// LaneClose verifica seguridad, detiene la sesión de la lane si está activa y
// retira los worktrees conservando siempre las ramas.
func LaneClose(ctx context.Context, opts LaneCloseOptions) (LaneCloseResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LaneCloseResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return laneCloseAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultOpenDeps())
}

func withLaneDefaults(deps openDeps) openDeps {
	if deps.dockerExec == nil {
		deps.dockerExec = local.DockerExec
	}
	if deps.readGlobalGitIdentity == nil {
		deps.readGlobalGitIdentity = local.ReadGlobalGitIdentity
	}
	if deps.openGitRelay == nil {
		deps.openGitRelay = local.OpenGitRelaySession
	}
	if deps.gitListWorktrees == nil {
		deps.gitListWorktrees = local.GitListWorktrees
	}
	if deps.gitResolveCommit == nil {
		deps.gitResolveCommit = local.GitResolveCommit
	}
	if deps.gitLookupRef == nil {
		deps.gitLookupRef = local.GitLookupRef
	}
	if deps.gitInspectStatus == nil {
		deps.gitInspectStatus = local.GitInspectWorktreeStatus
	}
	if deps.gitInspectPaths == nil {
		deps.gitInspectPaths = local.GitInspectWorktreeGitPaths
	}
	if deps.gitWorktreeMissing == nil {
		deps.gitWorktreeMissing = local.GitWorktreeCheckoutMissing
	}
	if deps.readyWaitTimeout == 0 {
		deps.readyWaitTimeout = 65 * time.Second
	}
	if deps.readyPollInterval == 0 {
		deps.readyPollInterval = 200 * time.Millisecond
	}
	if deps.sessionStopTimeout == 0 {
		deps.sessionStopTimeout = 5 * time.Second
	}
	if deps.sessionPollInterval == 0 {
		deps.sessionPollInterval = 50 * time.Millisecond
	}
	return deps
}

type laneContext struct {
	cat            catalog.Catalog
	localCfg       config.LocalConfig
	wsID           catalog.ID
	ws             catalog.Workspace
	proj           catalog.Project
	resolvedTarget target.Resolved
	homeDir        string
	wsDir          string
}

func loadLaneContext(catalogDir, localFile, workspaceName string) (laneContext, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return laneContext{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return laneContext{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return laneContext{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	wsID, err := catalog.ParseID(workspaceName)
	if err != nil {
		return laneContext{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", workspaceName))
	}
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return laneContext{}, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", workspaceName))
	}
	proj := cat.Projects()[ws.Project()]
	tgt := cat.Targets()[ws.Target()]

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return laneContext{}, WrapError(CategoryGeneral, "config.paths_error",
			fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}
	resolvedTarget := target.Resolve(tgt, localCfg, homeDir)
	switch resolvedTarget.Kind {
	case target.KindRemote:
		return laneContext{}, NewError(CategoryGeneral, "target.remote_unsupported", resolvedTarget.Reason)
	case target.KindUnreachable:
		return laneContext{}, NewError(CategoryGeneral, "target.unreachable", resolvedTarget.Reason)
	}
	if err := checkRootFormat(localTarget{}, resolvedTarget.RootDir); err != nil {
		return laneContext{}, err
	}
	return laneContext{
		cat:            cat,
		localCfg:       localCfg,
		wsID:           wsID,
		ws:             ws,
		proj:           proj,
		resolvedTarget: resolvedTarget,
		homeDir:        homeDir,
		wsDir:          resolvedTarget.WorkspaceDir(wsID),
	}, nil
}

func checkTargetRootAndPaths(rootDir string, wsID catalog.ID) error {
	if info, statErr := os.Stat(rootDir); statErr == nil && info.IsDir() {
		if err := workspace.ValidateRootObservation(rootDir, true, true, info.Mode().Perm()); err != nil {
			return WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
	}
	if err := workspace.CheckWorkspacePaths(rootDir, wsID); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	return nil
}

func mapLaneError(err error) error {
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	if errors.Is(err, local.ErrGitRelay) {
		return WrapError(CategoryGeneral, "lane.git_container_failed",
			fmt.Sprintf("falló el contenedor de Git de la lane: %v", err), err)
	}
	var le *workspace.LaneError
	if errors.As(err, &le) {
		return WrapError(CategoryGeneral, le.Code, le.Message, err)
	}
	if errors.Is(err, local.ErrGitIncompatible) {
		return WrapError(CategoryGeneral, "lane.git_incompatible",
			fmt.Sprintf("la imagen del contenedor de Git no admite worktrees relativos (%v)", err), err)
	}
	return WrapError(CategoryGeneral, "lane.error", err.Error(), err)
}

func mapLaneRelayError(ctx context.Context, sess *local.GitRelaySession, err error) error {
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	if errors.Is(err, local.ErrGitRelay) {
		classified := err
		if sess != nil {
			classified = sess.ClassifyError(ctx, err)
		}
		cleanup := laneCleanupFailuresSuffix(err, classified)
		if errors.Is(classified, local.ErrDockerUnavailable) {
			return WrapError(CategoryGeneral, "docker.unavailable", classified.Error()+cleanup, classified)
		}
		return WrapError(CategoryGeneral, "lane.git_container_failed",
			fmt.Sprintf("falló el contenedor de Git de la lane: %v%s", classified, cleanup), classified)
	}
	return mapLaneError(err)
}

// laneCleanupFailuresSuffix devuelve "; además falló la limpieza de: …" si
// err trae un *local.RollbackError que la clasificación perdió (por ejemplo,
// al cancelarse la consulta al daemon), para informar lo que quedó (spec
// lanes, "Fallos y recuperación de una lane"). Si classified todavía lo
// contiene, su mensaje ya lo informa y devuelve "", para no repetirlo.
func laneCleanupFailuresSuffix(err, classified error) string {
	var rbErr *local.RollbackError
	if !errors.As(err, &rbErr) {
		return ""
	}
	var kept *local.RollbackError
	if errors.As(classified, &kept) {
		return ""
	}
	return "; además falló la limpieza de: " + formatRollbackFailures(rbErr)
}

func openLaneGitRelaySession(
	ctx context.Context,
	deps openDeps,
	lc laneContext,
	paths workspaceStructurePaths,
	wsObs workspace.AnchoredObserver,
	imageID string,
) (*local.GitRelaySession, error) {
	mountRepos, mountLanes, mountWorktrees, err := relayMounts(wsObs)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	id, err := deps.readGlobalGitIdentity(ctx)
	if err != nil {
		// Todavía no hay contenedor: el fallo es del Git del target (design.md,
		// "El Git que sigue en el target").
		return nil, WrapError(CategoryGeneral, "git.check_failed",
			fmt.Sprintf("no se pudo leer la identidad global de Git en el target: %v", err), err)
	}
	sess, err := deps.openGitRelay(ctx, local.GitRelaySessionOptions{
		Image:             imageID,
		RootDir:           lc.resolvedTarget.RootDir,
		Workspace:         lc.wsID.String(),
		WorkspaceDir:      paths.wsDir,
		RepositoriesDir:   paths.reposDir,
		MountRepositories: mountRepos,
		LanesDir:          paths.lanesDir,
		MountLanes:        mountLanes,
		WorktreesDir:      paths.worktreesDir,
		MountWorktrees:    mountWorktrees,
		UID:               deps.ownerUID,
		GID:               deps.ownerGID,
		Identity:          id,
	})
	if err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return nil, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		return nil, WrapError(CategoryGeneral, "lane.git_container_failed",
			fmt.Sprintf("no se pudo iniciar el contenedor de Git de la lane: %v", err), err)
	}
	return sess, nil
}

func resolveStructurePath(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, 1+len(tail))
			parts = append(parts, filepath.Clean(resolved))
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...)
		}
	}
}

type workspaceStructurePaths struct {
	wsDir        string
	reposDir     string
	lanesDir     string
	worktreesDir string
}

func resolveWorkspaceStructurePaths(rawWsDir string) workspaceStructurePaths {
	resolvedWs := resolveStructurePath(rawWsDir)
	return workspaceStructurePaths{
		wsDir:        resolvedWs,
		reposDir:     resolveStructurePath(filepath.Join(resolvedWs, "repositories")),
		lanesDir:     resolveStructurePath(filepath.Join(resolvedWs, "lanes")),
		worktreesDir: resolveStructurePath(filepath.Join(resolvedWs, "worktrees")),
	}
}

// observer es el observador anclado de las tres carpetas de repositorios
// expuestos del workspace.
func (p workspaceStructurePaths) observer() workspace.AnchoredObserver {
	obs := workspace.NewAnchoredObserver(p.reposDir, p.lanesDir)
	obs.WorktreesDir = filepath.Clean(p.worktreesDir)
	return obs
}

// relayMounts dice qué carpetas existen y monta el relevo de Git: las que
// faltan no se montan ni se crean (ADR-0021, ADR-0046).
func relayMounts(obs workspace.AnchoredObserver) (repos, lanes, worktrees bool, err error) {
	if repos, err = obs.ReposDirExists(); err != nil {
		return false, false, false, err
	}
	if lanes, err = obs.LanesDirExists(); err != nil {
		return false, false, false, err
	}
	if worktrees, err = obs.WorktreesDirExists(); err != nil {
		return false, false, false, err
	}
	return repos, lanes, worktrees, nil
}

func canonicalLanesDir(wsDir string) string {
	return resolveStructurePath(filepath.Join(wsDir, "lanes"))
}

func listObservedRepoDirs(obs workspace.AnchoredObserver, proj catalog.Project) ([]string, map[string]bool, error) {
	declared := make(map[string]bool, len(proj.Repositories()))
	var ordered []string
	seen := map[string]bool{}
	for _, r := range proj.Repositories() {
		declared[r.Name()] = true
		ordered = append(ordered, r.Name())
		seen[r.Name()] = true
	}
	entries, err := obs.ListRepos()
	if err != nil {
		return nil, nil, err
	}
	var extras []string
	for _, e := range entries {
		if !e.IsDir || e.IsSymlink || seen[e.Name] {
			continue
		}
		extras = append(extras, e.Name)
	}
	slices.Sort(extras)
	return append(ordered, extras...), declared, nil
}

func observeLaneDirEntries(obs workspace.AnchoredObserver, lane catalog.ID) (exists, isDir bool, entries []workspace.LaneDirEntry, err error) {
	return obs.ListLaneEntries(lane.String())
}

func worktreeCheckoutMissing(ctx context.Context, deps openDeps, wtPath, repoDir string, prunable bool, wsDir, canonLanes string) (bool, error) {
	if prunable {
		return true, nil
	}
	if _, _, inHost := workspace.SplitHostLaneWorktreePath(wtPath, wsDir, canonLanes); !inHost {
		return false, nil
	}
	missingFn := deps.gitWorktreeMissing
	if missingFn == nil {
		missingFn = local.GitWorktreeCheckoutMissing
	}
	return missingFn(ctx, repoDir, wtPath)
}

func toWorkspaceWorktrees(ctx context.Context, deps openDeps, entries []local.WorktreeEntry, repoDir, wsDir, canonLanes string) ([]workspace.LaneWorktreeEntry, error) {
	out := make([]workspace.LaneWorktreeEntry, 0, len(entries))
	for _, e := range entries {
		missing, err := worktreeCheckoutMissing(ctx, deps, e.Path, repoDir, e.Prunable, wsDir, canonLanes)
		if err != nil {
			return nil, err
		}
		out = append(out, workspace.LaneWorktreeEntry{
			Path:           e.Path,
			HEAD:           e.HEAD,
			Branch:         e.Branch,
			Detached:       e.Detached,
			Bare:           e.Bare,
			Locked:         e.Locked,
			LockedReason:   e.LockedReason,
			Prunable:       e.Prunable,
			PrunableReason: e.PrunableReason,
			Missing:        missing,
		})
	}
	return out, nil
}

// observeMainRepoAvailable comprueba mediante el observador anclado (O_NOFOLLOW)
// que `repositories/<name>` y `repositories/<name>/.git` existen como
// directorios reales. Si faltan o son enlaces simbólicos, devuelve (false, nil)
// para tratarlos como repositorio no disponible (igual que un clon ausente, sin
// seguir enlaces ni emitir workspace.symlink).
func observeMainRepoAvailable(obs workspace.AnchoredObserver, name string) (bool, error) {
	st, err := obs.StatRepo(name)
	if err != nil {
		return false, err
	}
	if !st.Exists || st.IsSymlink || !st.IsDir {
		return false, nil
	}
	gitSt, err := obs.StatRepoGit(name)
	if err != nil {
		if errors.Is(err, workspace.ErrCheckoutSymlink) || errors.Is(err, workspace.ErrCheckoutNotDir) {
			return false, nil
		}
		return false, err
	}
	if !gitSt.Exists || gitSt.IsSymlink || !gitSt.IsDir {
		return false, nil
	}
	return true, nil
}

func observeLaneRepos(ctx context.Context, deps openDeps, paths workspaceStructurePaths, obs workspace.AnchoredObserver, proj catalog.Project, lane catalog.ID, from string, needBase bool, relaySess *local.GitRelaySession) ([]workspace.LaneRepoObservation, error) {
	names, declared, err := listObservedRepoDirs(obs, proj)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	primaryName := ""
	if repos := proj.Repositories(); len(repos) > 0 {
		primaryName = repos[0].Name()
	}
	expectedRef := workspace.LaneFullRef(lane)
	out := make([]workspace.LaneRepoObservation, 0, len(names))
	for _, name := range names {
		repoDir := filepath.Join(paths.reposDir, name)
		avail, statErr := observeMainRepoAvailable(obs, name)
		if statErr != nil {
			return nil, WrapError(CategoryGeneral, "workspace.observe_failed", statErr.Error(), statErr)
		}
		if !avail {
			if declared[name] {
				out = append(out, workspace.LaneRepoObservation{
					Name:      name,
					RepoDir:   repoDir,
					IsPrimary: name == primaryName,
					Declared:  true,
				})
			}
			continue
		}
		wts, err := deps.gitListWorktrees(ctx, repoDir)
		if err != nil {
			return nil, mapLaneRelayError(ctx, relaySess, err)
		}
		wsWorktrees, err := toWorkspaceWorktrees(ctx, deps, wts, repoDir, paths.wsDir, paths.lanesDir)
		if err != nil {
			return nil, mapLaneRelayError(ctx, relaySess, err)
		}
		repoObs := workspace.LaneRepoObservation{
			Name:      name,
			RepoDir:   repoDir,
			IsPrimary: name == primaryName,
			Declared:  declared[name],
			Worktrees: wsWorktrees,
		}
		if declared[name] {
			oid, exists, err := deps.gitLookupRef(ctx, repoDir, expectedRef)
			if err != nil {
				return nil, mapLaneRelayError(ctx, relaySess, err)
			}
			repoObs.LaneBranchExists = exists
			repoObs.LaneBranchOID = oid

			_, prefixExists, err := deps.gitLookupRef(ctx, repoDir, "refs/heads/lane")
			if err != nil {
				return nil, mapLaneRelayError(ctx, relaySess, err)
			}
			repoObs.LanePrefixRefExists = prefixExists

			if needBase {
				rev := "HEAD"
				if repoObs.IsPrimary && from != "" {
					rev = from
				}
				repoObs.BaseRev = rev
				commitOID, revErr := deps.gitResolveCommit(ctx, repoDir, rev)
				if revErr != nil {
					// Una cancelación no es una base ausente (B2-B4).
					if errors.Is(revErr, local.ErrGitIncompatible) || errors.Is(revErr, local.ErrGitRelay) || errors.Is(revErr, local.ErrDockerUnavailable) || ctx.Err() != nil {
						return nil, mapLaneRelayError(ctx, relaySess, revErr)
					}
					repoObs.BaseMissing = true
				} else {
					repoObs.BaseCommit = commitOID
				}
			}
		}
		out = append(out, repoObs)
	}
	return out, nil
}

func observeLaneSession(ctx context.Context, deps openDeps, container string, lane catalog.ID) (socketDir string, state workspace.ZellijSessionState, liveCount int, err error) {
	return observePrivateSession(ctx, deps.dockerExec, container, workspace.LaneSession(catalog.Project{}, lane), "de la lane "+lane.String())
}

// containerExec ejecuta un comando en el contenedor y devuelve su salida, como
// DockerExec del puerto del target.
type containerExec func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error)

// observePrivateSession lee la referencia de la sesión privada s y su estado
// en ese ZELLIJ_SOCKET_DIR (ADR-0017, ADR-0046). label nombra la sesión en los
// errores («de la lane x»).
func observePrivateSession(ctx context.Context, exec containerExec, container string, s workspace.PrivateSession, label string) (socketDir string, state workspace.ZellijSessionState, liveCount int, err error) {
	rawDir, execErr := exec(ctx, container, workspace.ContainerRemoteUser, "", nil,
		"sh", "-c", s.ReadStateScript(), "sh", s.StateFile)
	if execErr != nil {
		return "", workspace.SessionAbsent, 0, execErr
	}
	socketDir = strings.TrimSpace(rawDir)
	if socketDir == "" {
		return "", workspace.SessionAbsent, 0, nil
	}
	if !workspace.IsValidLaneSocketDir(socketDir) {
		return "", workspace.SessionAbsent, 0, fmt.Errorf(
			"referencia de sesión %s inválida (%q): debe pertenecer a %s/",
			label, socketDir, workspace.LaneSocketBaseDir)
	}
	out, listErr := exec(ctx, container, workspace.ContainerRemoteUser, "",
		map[string]string{"ZELLIJ_SOCKET_DIR": socketDir},
		"zellij", "list-sessions", "--no-formatting")
	if listErr != nil {
		// zellij list-sessions sale con código 1 cuando no hay sesiones en ese
		// directorio; cualquier error de Docker sí se propaga.
		if errors.Is(listErr, local.ErrDockerUnavailable) || ctx.Err() != nil {
			return socketDir, workspace.SessionAbsent, 0, listErr
		}
		var cmdErr *local.CommandError
		if errors.As(listErr, &cmdErr) {
			out = cmdErr.Output
			lower := strings.ToLower(out)
			if strings.Contains(lower, "no active zellij sessions") || strings.Contains(lower, "no sessions") || strings.TrimSpace(out) == "" {
				return socketDir, workspace.SessionAbsent, 0, nil
			}
		}
		return socketDir, workspace.SessionAbsent, 0, listErr
	}
	state, liveCount = workspace.ParseZellijSessions(out, s.Name)
	return socketDir, state, liveCount, nil
}

func mapLaneSessionError(err error, wsID, laneID catalog.ID, detail string) error {
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	msg := detail
	if err != nil {
		msg = fmt.Sprintf("%s: %v", detail, err)
	}
	return WrapError(CategoryGeneral, "lane.session_failed", msg, err)
}

func waitForReadyContainer(ctx context.Context, deps openDeps, project, wsDir string, wsID catalog.ID) (workspace.Container, error) {
	deadline := time.Now().Add(deps.readyWaitTimeout)
	for {
		containers, err := observeWorkspaceContainers(ctx, deps, project, wsDir, wsID)
		if err != nil {
			return workspace.Container{}, err
		}
		if ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), project); ok {
			return ready, nil
		}
		current := pickCurrentContainer(containers)
		if current == nil || !current.Running {
			return workspace.Container{}, NewError(CategoryGeneral, "docker.error",
				fmt.Sprintf("el contenedor de %s se detuvo antes de quedar listo", wsID))
		}
		if time.Now().After(deadline) {
			return workspace.Container{}, NewError(CategoryGeneral, "docker.error",
				fmt.Sprintf("el contenedor de %s no quedó listo dentro del plazo esperado", wsID))
		}
		select {
		case <-ctx.Done():
			return workspace.Container{}, WrapError(CategoryGeneral, "docker.error", ctx.Err().Error(), ctx.Err())
		case <-time.After(deps.readyPollInterval):
		}
	}
}

func laneOpenAt(ctx context.Context, catalogDir, localFile string, opts LaneOpenOptions, deps openDeps) (LaneOpenResult, error) {
	deps = withLaneDefaults(deps)

	// 1. Validar flags incompatibles y nombre de lane antes de tocar nada.
	if opts.Resume && opts.From != "" {
		return LaneOpenResult{}, NewError(CategoryUsage, "cli.usage",
			"las opciones --resume y --from no se pueden usar juntas")
	}
	laneID, err := workspace.ParseLaneName(opts.Lane)
	if err != nil {
		return LaneOpenResult{}, NewError(CategoryUsage, "cli.usage", err.Error())
	}

	lc, err := loadLaneContext(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return LaneOpenResult{}, err
	}
	if len(lc.proj.Repositories()) == 0 {
		return LaneOpenResult{}, NewError(CategoryGeneral, "lane.no_repositories",
			fmt.Sprintf("el proyecto %s no declara repositorios para crear lanes", lc.proj.ID()))
	}

	// 2. Validar terminal antes de Docker y antes de tocar Git.
	var termChoice terminal.Choice
	if opts.Here {
		if !deps.hasInteractiveTTY() {
			return LaneOpenResult{}, NewError(CategoryGeneral, "terminal.required",
				"se requiere una terminal interactiva en la entrada y la salida estándar para usar --here")
		}
	} else {
		choice, err := chooseTerminal(lc.localCfg, deps)
		if err != nil {
			return LaneOpenResult{}, err
		}
		termChoice = choice
	}

	// 3. Permisos de raíz, rutas del workspace y observación de clones faltantes.
	if err := checkTargetRootAndPaths(lc.resolvedTarget.RootDir, lc.wsID); err != nil {
		return LaneOpenResult{}, err
	}
	obs, err := workspace.ObserveForOpen(lc.resolvedTarget.RootDir, lc.wsDir, lc.proj)
	if err != nil {
		return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := workspace.ValidateRootObservation(lc.resolvedTarget.RootDir, obs.RootExists, obs.RootIsDir, obs.RootPerm); err != nil {
		if errors.Is(err, workspace.ErrInsecureRoot) {
			return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.insecure_root", err.Error(), err)
		}
		return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.invalid_root", err.Error(), err)
	}

	agent := deps.localAgent(lc.resolvedTarget.SSHAgentDir(lc.ws.Identity()))
	if err := agent.checkSocket(); err != nil {
		return LaneOpenResult{}, err
	}
	var expandedKeys []string
	missingRepos := obs.MissingReposCount(lc.proj)
	if missingRepos > 0 {
		if expandedKeys, err = profileKeys(lc.ws.Identity(), lc.localCfg, lc.homeDir); err != nil {
			return LaneOpenResult{}, err
		}
	}

	// 4. Candado compartido del workspace.
	project := workspace.ComposeProjectName(deps.ownerUID, lc.wsID)
	lockFile, err := acquireWorkspaceLock(deps.workspaceLockBase, project, os.Getuid())
	if err != nil {
		return LaneOpenResult{}, err
	}
	lockReleased := false
	releaseLock := func() {
		if !lockReleased && lockFile != nil {
			lockReleased = true
			releaseWorkspaceLock(lockFile)
		}
	}
	defer releaseLock()

	stored, err := readWorkspaceExperience(lc.wsDir, lc.wsID)
	if err != nil {
		return LaneOpenResult{}, err
	}
	if err := deps.dockerCheck(ctx); err != nil {
		return LaneOpenResult{}, mapContainerLookupError(err)
	}
	if err := deps.dockerCheckCompose(ctx); err != nil {
		switch {
		case errors.Is(err, local.ErrDockerUnavailable):
			return LaneOpenResult{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		case errors.Is(err, local.ErrDockerComposeUnavailable):
			return LaneOpenResult{}, WrapError(CategoryGeneral, "docker.compose_unavailable", err.Error(), err)
		}
		return LaneOpenResult{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	beforeContainers, err := observeWorkspaceContainers(ctx, deps, project, lc.wsDir, lc.wsID)
	if err != nil {
		return LaneOpenResult{}, err
	}
	// Tampoco se entra en la red de los servicios de otra raíz (ADR-0049).
	if _, err := observeServicesState(ctx, deps.port(), lc.resolvedTarget.RootDir, project, lc.wsID); err != nil {
		return LaneOpenResult{}, err
	}
	// Un contenedor con montajes anidados no se usa ni se arranca (ADR-0022).
	if err := rejectUnsafeMounts(beforeContainers, lc.wsID); err != nil {
		return LaneOpenResult{}, err
	}
	existing := pickCurrentContainer(beforeContainers)
	image, err := workspaceExperienceForOpen(ctx, imageDeps{
		applier:   deps.targetApplier,
		inspect:   deps.dockerInspectImage,
		details:   deps.dockerImageDetails,
		readFile:  deps.dockerReadImageFile,
		published: deps.publishedImage,
		progress:  opts.Progress,
	}, lc.localCfg.Experience, lc.wsID, stored, existing)
	if err != nil {
		return LaneOpenResult{}, err
	}

	// lane open comprueba siempre la imagen seleccionada y, si reutiliza un
	// contenedor existente, su imagen real y el montaje escribible de lanes/.
	if !experience.SupportsRelativeWorktrees(image.Labels) {
		return LaneOpenResult{}, NewError(CategoryGeneral, "lane.git_incompatible", fmt.Sprintf(
			"la experiencia %s de %s no admite worktrees relativos; ejecuta `yoby experience upgrade %s`",
			image.Identity.Ref(), lc.wsID, lc.wsID))
	}
	if existing != nil {
		existingLabels, err := inspectContainerImageLabels(ctx, deps, existing.ImageID, image)
		if err != nil {
			return LaneOpenResult{}, err
		}
		if !experience.SupportsRelativeWorktrees(existingLabels) {
			return LaneOpenResult{}, NewError(CategoryGeneral, "lane.git_incompatible", fmt.Sprintf(
				"el contenedor actual de %s usa una experiencia (%s) que no admite worktrees relativos; ejecuta `yoby open %s --recreate`",
				lc.wsID, existing.ImageID, lc.wsID))
		}
		if err := checkLanesMount(ctx, deps, *existing, lc.wsDir, lc.wsID); err != nil {
			return LaneOpenResult{}, err
		}
	}

	warnings := []string{}
	layerWarnings, err := checkMiseLayers(lc.cat, lc.proj, image.Labels, lc.wsID, "")
	if err != nil {
		return LaneOpenResult{}, err
	}
	warnings = append(warnings, layerWarnings...)
	// Carpetas persistentes e identidad de git, iguales en todas las fases
	// del arranque, como en open (diseño, decisión 3).
	env, envWarnings := resolveOpenEnvironment(ctx, deps, lc.cat, lc.ws)
	warnings = append(warnings, envWarnings...)
	if (stored.Current().ID() != "" || existing != nil) && anotherExperienceAvailable(ctx, deps, lc.localCfg.Experience, image.Identity) {
		warnings = append(warnings, fmt.Sprintf(
			"hay otra experiencia disponible para %s; ejecuta `yoby experience upgrade %s` para revisarla", lc.wsID, lc.wsID))
	}

	// Preparar clones faltantes antes del preflight de Git (incluso si el
	// contenedor ya está listo), sin sincronizar perfil ni escribir registro aún.
	var clonedNames []string
	var preparePlanRes *workspace.OpenPlanResult
	structurePrepared := false
	legacyRef := ""
	if existing != nil {
		legacyRef = existing.ImageRef
	}
	if missingRepos > 0 {
		// Orígenes de los repos que faltan: un local relativo se resuelve
		// contra la carpeta actual y uno dentro de workspaces/ se rechaza
		// antes de clonar (ADR-0021).
		origins, err := resolveCloneOrigins(lc.proj.Repositories(), func(name string) bool { return !obs.ExistingRepos[name] }, lc.resolvedTarget.RootDir)
		if err != nil {
			return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
		ssh := newCloneSSH(os.TempDir(), agent.socket(), lc.homeDir)
		planRes, err := workspace.PlanOpen(env.planInput(workspace.OpenPlanInput{
			Workspace:      lc.ws,
			Project:        lc.proj,
			Target:         lc.resolvedTarget,
			Observation:    obs,
			OwnerUID:       deps.ownerUID,
			OwnerGID:       deps.ownerGID,
			ImageRef:       image.Identity.Ref(),
			LegacyImageRef: legacyRef,
			Origins:        origins,
			CloneNonce:     randomSuffix(),
			CloneEnv:       ssh.Env,
		}))
		if err != nil {
			return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
		preparePlanRes = &planRes
		if opts.Progress != nil && len(planRes.ClonedRepos) > 0 {
			_, _ = fmt.Fprintln(opts.Progress, "Clonando repositorios faltantes...")
		}
		structure := plan.Plan{Steps: planRes.Plan.Steps[:planRes.StructureSteps]}
		if err := applyTargetPlan(ctx, deps, structure, &warnings); err != nil {
			return LaneOpenResult{}, err
		}
		// Un agente temporal, por su socket propio y sin tocar el selector: la
		// ventana de una lane no lo sostiene (ADR-0035).
		clone, err := openLocalClone(ctx, agent, expandedKeys, ssh)
		if err != nil {
			return LaneOpenResult{}, mapTargetApplyError(err)
		}
		clones := plan.Plan{Steps: planRes.Plan.Steps[planRes.StructureSteps:planRes.PrepareSteps]}
		err = applyTargetPlan(ctx, deps, clones, &warnings)
		warnings = append(warnings, clone.Close()...)
		if err != nil {
			return LaneOpenResult{}, err
		}
		structurePrepared = true
		for _, r := range planRes.ClonedRepos {
			clonedNames = append(clonedNames, r.Name)
		}
	}

	// Asegurar `lanes/` con escrituras ancladas antes de abrir el relevo Git,
	// para que el contenedor desechable monte tanto `repositories/` como `lanes/`.
	paths := resolveWorkspaceStructurePaths(lc.wsDir)
	wsObs := paths.observer()
	hasLanes, lanesErr := wsObs.LanesDirExists()
	if lanesErr != nil {
		return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", lanesErr.Error(), lanesErr)
	}
	if !hasLanes {
		var lanesPlan plan.Plan
		lanesPlan.Add(plan.AnchoredMkdirStep{
			Root: lc.resolvedTarget.RootDir,
			Rel:  filepath.Join("workspaces", lc.wsID.String(), "lanes"),
			Perm: 0o755,
		})
		if err := deps.targetApplier.Apply(ctx, lanesPlan); err != nil {
			return LaneOpenResult{}, mapTargetApplyError(err)
		}
		paths = resolveWorkspaceStructurePaths(lc.wsDir)
		wsObs = paths.observer()
	}

	relaySess, err := openLaneGitRelaySession(ctx, deps, lc, paths, wsObs, image.Identity.ID())
	if err != nil {
		return LaneOpenResult{}, err
	}
	closeRelay := func() {
		if relaySess != nil {
			_ = relaySess.Close()
		}
	}
	defer closeRelay()
	relayCtx := relaySess.WithContext(ctx)

	// Preflight de Git ANTES de sincronizar perfil, confirmar registro, arrancar Compose o ejecutar mise.
	planLane := func() (workspace.LaneOpenPlanResult, error) {
		curPaths := resolveWorkspaceStructurePaths(lc.wsDir)
		curObs := curPaths.observer()
		repos, err := observeLaneRepos(relayCtx, deps, curPaths, curObs, lc.proj, laneID, opts.From, !opts.Resume, relaySess)
		if err != nil {
			return workspace.LaneOpenPlanResult{}, err
		}
		dirExists, dirIsDir, dirEntries, err := observeLaneDirEntries(curObs, laneID)
		if err != nil {
			return workspace.LaneOpenPlanResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
		}
		res, err := workspace.PlanLaneOpen(workspace.LaneOpenPlanInput{
			RootDir:           lc.resolvedTarget.RootDir,
			WorkspaceID:       lc.wsID,
			WorkspaceDir:      curPaths.wsDir,
			CanonicalLanesDir: curPaths.lanesDir,
			Project:           lc.proj,
			Lane:              laneID,
			From:              opts.From,
			Resume:            opts.Resume,
			Repos:             repos,
			LaneDirExists:     dirExists,
			LaneDirIsDir:      dirIsDir,
			LaneDirEntries:    dirEntries,
		})
		if err != nil {
			return workspace.LaneOpenPlanResult{}, mapLaneRelayError(ctx, relaySess, err)
		}
		return res, nil
	}
	lanePlan, err := planLane()
	if err != nil {
		return LaneOpenResult{}, err
	}

	// Asegurar contenedor listo (reutilizar listo, esperar si arrancando o arrancar con flujo de open).
	var ready workspace.Container
	containerState := "running"
	// startServices enciende los servicios si aquí arranca el workspace.
	startServices := func() []string { return nil }
	switch {
	case existing != nil && existing.Running && existing.Health == workspace.HealthHealthy:
		ready = toWorkspaceContainer(*existing)
		containerState = "running"
	case existing != nil && existing.Running:
		ready, err = waitForReadyContainer(ctx, deps, project, lc.wsDir, lc.wsID)
		if err != nil {
			return LaneOpenResult{}, err
		}
		containerState = "running"
	default:
		profileCatalog, err := workspace.ObserveTree(filepath.Join(catalogDir, catalog.ProfileDir), workspace.SkipGitkeep)
		if err != nil {
			return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
		}
		if err := syncProfile(ctx, deps, lc.ws.Target().String(), lc.resolvedTarget.RootDir, profileCatalog); err != nil {
			return LaneOpenResult{}, err
		}
		var planRes workspace.OpenPlanResult
		if preparePlanRes != nil {
			planRes = *preparePlanRes
		} else {
			planRes, err = workspace.PlanOpen(env.planInput(workspace.OpenPlanInput{
				Workspace:      lc.ws,
				Project:        lc.proj,
				Target:         lc.resolvedTarget,
				Observation:    obs,
				OwnerUID:       deps.ownerUID,
				OwnerGID:       deps.ownerGID,
				ImageRef:       image.Identity.Ref(),
				LegacyImageRef: legacyRef,
			}))
			if err != nil {
				return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
			}
		}
		if existing != nil && workspace.IsStale(toWorkspaceContainer(*existing), image.Identity.ID(), planRes.ConfigHash, planRes.LegacyConfigHash) {
			warnings = append(warnings, fmt.Sprintf(
				"el contenedor de %s está desactualizado respecto a la imagen o configuración actual; ejecuta `yoby open %s --recreate` para recrearlo",
				lc.wsID, lc.wsID))
		}
		if opts.Progress != nil {
			_, _ = fmt.Fprintln(opts.Progress, "Levantando contenedor del workspace...")
		}
		if !structurePrepared {
			structure := plan.Plan{Steps: planRes.Plan.Steps[:planRes.StructureSteps]}
			if err := deps.targetApplier.Apply(ctx, structure); err != nil {
				return LaneOpenResult{}, mapTargetApplyError(err)
			}
		}
		if stored.Current().ID() == "" {
			if err := writeWorkspaceExperience(ctx, deps.targetApplier, lc.wsDir, stored.Upgrade(image.Identity)); err != nil {
				return LaneOpenResult{}, invalidWorkspaceExperience(lc.wsID, err)
			}
		}
		projectMise, importWarnings, err := openProjectMise(deps.port(), lc.resolvedTarget.RootDir, lc.wsID, lc.proj)
		if err != nil {
			return LaneOpenResult{}, err
		}
		warnings = append(warnings, importWarnings...)
		publish, err := workspace.PlanOpenPublish(env.planInput(workspace.OpenPlanInput{
			Workspace:      lc.ws,
			Project:        lc.proj,
			Target:         lc.resolvedTarget,
			OwnerUID:       deps.ownerUID,
			OwnerGID:       deps.ownerGID,
			ImageRef:       image.Identity.Ref(),
			LegacyImageRef: legacyRef,
			Mise:           &projectMise,
		}))
		if err != nil {
			return LaneOpenResult{}, WrapError(CategoryGeneral, "workspace.plan_failed", err.Error(), err)
		}
		// La contraseña de los servicios, antes que las capas que la usan.
		secret, err := publishServicesSecret(ctx, deps.port(), lc.resolvedTarget.RootDir, lc.wsDir, lc.wsID, lc.proj.Services().Declared())
		if err != nil {
			return LaneOpenResult{}, err
		}
		if err := applyTargetPlan(ctx, deps, publish, &warnings); err != nil {
			return LaneOpenResult{}, hidePassword(err, secret)
		}
		afterContainers, err := observeWorkspaceContainers(ctx, deps, project, lc.wsDir, lc.wsID)
		if err != nil {
			return LaneOpenResult{}, err
		}
		var ok bool
		ready, ok = workspace.ReadyContainer(toWorkspaceContainers(afterContainers), project)
		if !ok {
			return LaneOpenResult{}, NewError(CategoryGeneral, "docker.error",
				fmt.Sprintf("el contenedor de %s no quedó en marcha y listo después de levantarlo", lc.wsID))
		}
		containerState = "created"
		if existing != nil && existing.ID == ready.ID {
			if existing.Running {
				containerState = "running"
			} else {
				containerState = "started"
			}
		}
		// Al arrancar el workspace, sus servicios, como en `open` (ADR-0049).
		if containerState != "running" {
			boot := bootOfContainer(afterContainers, ready.ID)
			startServices = func() []string {
				releaseLock()
				return startServicesOnOpen(ctx, connectedWorkspace{port: deps.port(), id: lc.wsID, root: lc.resolvedTarget.RootDir, dir: lc.wsDir, project: project, deps: deps},
					lc.proj, secret, boot, opts.Progress)
			}
		}
		if layersPlan, ok := workspace.LayersPlan(ready, image.Identity.ID()); ok {
			if opts.Progress != nil {
				_, _ = fmt.Fprintln(opts.Progress, "Aplicando las capas de mise…")
			}
			if err := deps.targetApplier.Apply(ctx, layersPlan); err != nil {
				return LaneOpenResult{}, hidePassword(mapLayersError(err, lc.wsID, lc.proj), secret)
			}
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"las capas de mise no se aplicaron porque el contenedor de %s usa otra imagen de experiencia; ejecuta `yoby open %s --recreate` para recrearlo",
				lc.wsID, lc.wsID))
		}
	}

	// Con el contenedor listo: revalidar rutas y refs para obtener el modo
	// definitivo ANTES de comprobar/limpiar sesión huérfana y aplicar Git.
	lanePlan, err = planLane()
	if err != nil {
		return LaneOpenResult{}, err
	}
	if lanePlan.NeedsCleanSession {
		prevSock, prevState, _, sessErr := observeLaneSession(ctx, deps, ready.ID, laneID)
		if sessErr != nil {
			return LaneOpenResult{}, mapLaneSessionError(sessErr, lc.wsID, laneID,
				fmt.Sprintf("no se pudo observar la sesión previa de la lane %s", laneID))
		}
		switch prevState {
		case workspace.SessionAlive:
			return LaneOpenResult{}, NewError(CategoryGeneral, "lane.session_failed",
				fmt.Sprintf("existe una sesión viva %s sin worktrees para la lane %s; revísala o detén la sesión antes de crear la lane",
					workspace.LaneSessionName(laneID), laneID))
		case workspace.SessionExited:
			if delErr := deps.targetApplier.Apply(ctx, workspace.PlanLaneDeleteSession(ready.ID, laneID, prevSock)); delErr != nil {
				return LaneOpenResult{}, mapLaneSessionError(delErr, lc.wsID, laneID,
					fmt.Sprintf("no se pudo limpiar el registro resucitable de la sesión %s", workspace.LaneSessionName(laneID)))
			}
			_, verifyState, _, verifyErr := observeLaneSession(ctx, deps, ready.ID, laneID)
			if verifyErr != nil || verifyState != workspace.SessionAbsent {
				return LaneOpenResult{}, mapLaneSessionError(verifyErr, lc.wsID, laneID,
					fmt.Sprintf("el registro resucitable de la sesión %s sigue presente tras la limpieza", workspace.LaneSessionName(laneID)))
			}
		}
		if prevSock != "" {
			if clrErr := deps.targetApplier.Apply(ctx, workspace.PlanLaneClearSessionRef(ready.ID, laneID, prevSock)); clrErr != nil {
				return LaneOpenResult{}, mapLaneSessionError(clrErr, lc.wsID, laneID,
					fmt.Sprintf("no se pudo limpiar la referencia de sesión previa de %s", laneID))
			}
		}
	}

	if len(lanePlan.Plan.Steps) > 0 {
		if err := deps.targetApplier.Apply(relayCtx, lanePlan.Plan); err != nil {
			if errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) {
				return LaneOpenResult{}, mapLaneRelayError(ctx, relaySess, err)
			}
			return LaneOpenResult{}, WrapError(CategoryGeneral, "lane.open_failed", formatWorkspaceApplyError(err), err)
		}
	}

	// Cerrar la sesión del relevo apenas se crean los worktrees, antes de
	// preparar la sesión de zellij o conectar/lanzar la terminal (ADR-0021).
	closeRelay()

	// Preparar o reutilizar la sesión viva de la lane. Un fallo desde aquí
	// conserva los worktrees recién completados.
	var socketDir string
	if !lanePlan.NeedsCleanSession {
		curSock, curState, curLive, sessErr := observeLaneSession(ctx, deps, ready.ID, laneID)
		if sessErr != nil {
			return LaneOpenResult{}, mapLaneSessionError(sessErr, lc.wsID, laneID,
				fmt.Sprintf("no se pudo observar la sesión de la lane %s", laneID))
		}
		if curState == workspace.SessionAlive && curLive == 1 {
			socketDir = curSock
		} else {
			if curState == workspace.SessionExited {
				if delErr := deps.targetApplier.Apply(ctx, workspace.PlanLaneDeleteSession(ready.ID, laneID, curSock)); delErr != nil {
					return LaneOpenResult{}, mapLaneSessionError(delErr, lc.wsID, laneID,
						fmt.Sprintf("no se pudo limpiar la sesión terminada de %s", laneID))
				}
			}
			if curSock != "" {
				_ = deps.targetApplier.Apply(ctx, workspace.PlanLaneClearSessionRef(ready.ID, laneID, curSock))
			}
		}
	}
	if socketDir == "" {
		socketDir = workspace.LaneSocketDir(randomSuffix()[:8])
		if err := deps.targetApplier.Apply(ctx, workspace.PlanLanePrepareSession(ready.ID, lc.proj, laneID, socketDir, lc.cat.Profile().DeploysZellijConfig())); err != nil {
			return LaneOpenResult{}, mapLaneSessionError(err, lc.wsID, laneID,
				fmt.Sprintf("no se pudo iniciar la sesión de zellij %s", workspace.LaneSessionName(laneID)))
		}
		_, st, live, err := observeLaneSession(ctx, deps, ready.ID, laneID)
		if err != nil || st != workspace.SessionAlive || live != 1 {
			return LaneOpenResult{}, mapLaneSessionError(err, lc.wsID, laneID,
				fmt.Sprintf("la sesión %s no quedó activa tras crearla; intenta `yoby lane open %s %s`",
					workspace.LaneSessionName(laneID), lc.wsID, laneID))
		}
	}

	if clonedNames == nil {
		clonedNames = []string{}
	}
	result := LaneOpenResult{
		Workspace:   lc.wsID.String(),
		Target:      lc.ws.Target().String(),
		Lane:        laneID.String(),
		Session:     workspace.LaneSessionName(laneID),
		Mode:        string(lanePlan.Mode),
		Container:   OpenContainerResult{ID: ready.ID, State: containerState},
		Worktrees:   lanePlan.Worktrees,
		ClonedRepos: clonedNames,
		Warnings:    warnings,
	}

	// Conectar terminal actual (--here) o abrir ventana gráfica.
	if opts.Here {
		if opts.Progress != nil {
			for _, w := range warnings {
				_, _ = fmt.Fprintln(opts.Progress, "Aviso: "+w)
			}
		}
		// Soltar el candado antes de bloquear en la sesión interactiva,
		// conservando el socketDir verificado de esta instancia.
		releaseLock()
		for _, w := range startServices() {
			printWarning(opts.Progress, w)
			result.Warnings = append(result.Warnings, w)
		}
		hostPlan := workspace.PlanLaneAttach(ready.ID, lc.proj, laneID, socketDir, lc.cat.Profile().DeploysZellijConfig())
		if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
			return LaneOpenResult{}, WrapError(CategoryGeneral, "lane.session_failed", fmt.Sprintf(
				"no se pudo conectar a la sesión viva de la lane %s; ejecuta `yoby lane open %s %s`: %s",
				laneID, lc.wsID, laneID, formatWorkspaceApplyError(err)), err)
		}
		result.here = true
		return result, nil
	}

	yobyExec, err := deps.executable()
	if err != nil {
		return LaneOpenResult{}, WrapError(CategoryGeneral, "terminal.launch_failed",
			fmt.Sprintf("no se pudo determinar la ruta del ejecutable yoby: %v", err), err)
	}
	hostPlan := terminal.PlanLaneLaunch(termChoice, lc.wsID, laneID, yobyExec)
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return LaneOpenResult{}, WrapError(CategoryGeneral, "terminal.launch_failed", formatWorkspaceApplyError(err), err)
	}
	result.Terminal = string(termChoice.Name)
	result.Warnings = append(result.Warnings, startServices()...)
	return result, nil
}

func attachLaneAt(ctx context.Context, catalogDir, localFile string, opts AttachOptions, deps openDeps) (AttachResult, error) {
	deps = withLaneDefaults(deps)

	laneID, err := workspace.ParseLaneName(opts.Lane)
	if err != nil {
		return AttachResult{}, NewError(CategoryUsage, "cli.usage", err.Error())
	}
	lc, err := loadLaneContext(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return AttachResult{}, err
	}
	if !deps.hasInteractiveTTY() {
		return AttachResult{}, NewError(CategoryGeneral, "terminal.required",
			"se requiere una terminal interactiva en la entrada y la salida estándar para conectarse a una lane")
	}
	if err := checkTargetRootAndPaths(lc.resolvedTarget.RootDir, lc.wsID); err != nil {
		return AttachResult{}, err
	}
	if err := deps.dockerCheck(ctx); err != nil {
		return AttachResult{}, mapContainerLookupError(err)
	}

	project := workspace.ComposeProjectName(deps.ownerUID, lc.wsID)
	containers, err := observeWorkspaceContainers(ctx, deps, project, lc.wsDir, lc.wsID)
	if err != nil {
		return AttachResult{}, err
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), project)
	if !ok {
		return AttachResult{}, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha y listo; ejecuta `yoby lane open %s %s` primero",
				lc.wsID, lc.wsID, laneID))
	}
	var readyInfo local.ContainerInfo
	for _, c := range containers {
		if c.ID == ready.ID {
			readyInfo = c
			break
		}
	}

	// Resolver la imagen del contenedor de Git de la lane (registro o contenedor)
	// y comprobar además la imagen y el montaje del contenedor en marcha.
	relayImg, err := resolveLaneGitImage(ctx, deps, project, lc.wsDir, lc.wsID, &readyInfo, true)
	if err != nil {
		return AttachResult{}, err
	}
	if readyInfo.ImageID != relayImg.ID {
		readyLabels, err := inspectContainerImageLabels(ctx, deps, readyInfo.ImageID, experienceImage{})
		if err != nil {
			return AttachResult{}, err
		}
		if !experience.SupportsRelativeWorktrees(readyLabels) {
			return AttachResult{}, NewError(CategoryGeneral, "lane.git_incompatible", fmt.Sprintf(
				"el contenedor actual de %s usa una experiencia (%s) que no admite worktrees relativos; ejecuta `yoby open %s --recreate`",
				lc.wsID, readyInfo.ImageID, lc.wsID))
		}
	}
	if err := checkLanesMount(ctx, deps, readyInfo, lc.wsDir, lc.wsID); err != nil {
		return AttachResult{}, err
	}

	// Validar que la lane exista y siga completa en las ramas esperadas mediante el relevo Git.
	paths := resolveWorkspaceStructurePaths(lc.wsDir)
	wsObs := paths.observer()
	relaySess, err := openLaneGitRelaySession(ctx, deps, lc, paths, wsObs, relayImg.ID)
	if err != nil {
		return AttachResult{}, err
	}
	closeRelay := func() {
		if relaySess != nil {
			_ = relaySess.Close()
		}
	}
	defer closeRelay()
	relayCtx := relaySess.WithContext(ctx)

	repos, err := observeLaneRepos(relayCtx, deps, paths, wsObs, lc.proj, laneID, "", false, relaySess)
	if err != nil {
		return AttachResult{}, err
	}
	dirExists, dirIsDir, dirEntries, err := observeLaneDirEntries(wsObs, laneID)
	if err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if _, err := workspace.ValidateLaneForAttach(workspace.LaneOpenPlanInput{
		RootDir:           lc.resolvedTarget.RootDir,
		WorkspaceID:       lc.wsID,
		WorkspaceDir:      paths.wsDir,
		CanonicalLanesDir: paths.lanesDir,
		Project:           lc.proj,
		Lane:              laneID,
		Repos:             repos,
		LaneDirExists:     dirExists,
		LaneDirIsDir:      dirIsDir,
		LaneDirEntries:    dirEntries,
	}); err != nil {
		return AttachResult{}, mapLaneRelayError(ctx, relaySess, err)
	}

	// Cerrar la sesión del relevo antes de consultar la sesión de zellij y de PlanLaneAttach.
	closeRelay()

	// Comprobar que la sesión de la lane está viva en su instancia actual.
	socketDir, state, liveCount, err := observeLaneSession(ctx, deps, readyInfo.ID, laneID)
	if err != nil {
		return AttachResult{}, mapLaneSessionError(err, lc.wsID, laneID,
			fmt.Sprintf("no se pudo comprobar la sesión viva de la lane %s", laneID))
	}
	if socketDir == "" || state != workspace.SessionAlive || liveCount != 1 {
		return AttachResult{}, NewError(CategoryGeneral, "lane.session_failed", fmt.Sprintf(
			"la sesión de la lane %s no está activa; ejecuta `yoby lane open %s %s`",
			laneID, lc.wsID, laneID))
	}

	hostPlan := workspace.PlanLaneAttach(readyInfo.ID, lc.proj, laneID, socketDir, lc.cat.Profile().DeploysZellijConfig())
	if err := deps.hostApplier.Apply(ctx, hostPlan); err != nil {
		return AttachResult{}, WrapError(CategoryGeneral, "lane.session_failed", fmt.Sprintf(
			"no se pudo conectar a la sesión viva de la lane %s; ejecuta `yoby lane open %s %s`: %s",
			laneID, lc.wsID, laneID, formatWorkspaceApplyError(err)), err)
	}
	return AttachResult{}, nil
}

func laneListAt(ctx context.Context, catalogDir, localFile string, opts LaneListOptions, deps openDeps) (LaneListResult, error) {
	deps = withLaneDefaults(deps)

	lc, err := loadLaneContext(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return LaneListResult{}, err
	}
	if err := checkTargetRootAndPaths(lc.resolvedTarget.RootDir, lc.wsID); err != nil {
		return LaneListResult{}, err
	}

	project := workspace.ComposeProjectName(deps.ownerUID, lc.wsID)
	relayImg, err := resolveLaneGitImage(ctx, deps, project, lc.wsDir, lc.wsID, nil, false)
	if err != nil {
		return LaneListResult{}, err
	}

	paths := resolveWorkspaceStructurePaths(lc.wsDir)
	wsObs := paths.observer()
	relaySess, err := openLaneGitRelaySession(ctx, deps, lc, paths, wsObs, relayImg.ID)
	if err != nil {
		return LaneListResult{}, err
	}
	defer func() { _ = relaySess.Close() }()
	relayCtx := relaySess.WithContext(ctx)

	names, declared, err := listObservedRepoDirs(wsObs, lc.proj)
	if err != nil {
		return LaneListResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	var repos []workspace.LaneRepoObservation
	for _, name := range names {
		repoDir := filepath.Join(paths.reposDir, name)
		avail, statErr := observeMainRepoAvailable(wsObs, name)
		if statErr != nil {
			return LaneListResult{}, WrapError(CategoryGeneral, "workspace.observe_failed", statErr.Error(), statErr)
		}
		if !avail {
			continue
		}
		wts, err := deps.gitListWorktrees(relayCtx, repoDir)
		if err != nil {
			return LaneListResult{}, mapLaneRelayError(ctx, relaySess, err)
		}
		wsWorktrees, err := toWorkspaceWorktrees(relayCtx, deps, wts, repoDir, paths.wsDir, paths.lanesDir)
		if err != nil {
			return LaneListResult{}, mapLaneRelayError(ctx, relaySess, err)
		}
		repos = append(repos, workspace.LaneRepoObservation{
			Name:      name,
			RepoDir:   repoDir,
			Declared:  declared[name],
			Worktrees: wsWorktrees,
		})
	}
	lanes := workspace.BuildLaneList(workspace.LaneListInput{
		WorkspaceDir:      paths.wsDir,
		CanonicalLanesDir: paths.lanesDir,
		Project:           lc.proj,
		Repos:             repos,
	})
	lanes, err = observeLaneListIntegration(relayCtx, deps, paths, wsObs, lanes, relaySess)
	if err != nil {
		return LaneListResult{}, err
	}
	return LaneListResult{
		Workspace: lc.wsID.String(),
		Target:    lc.ws.Target().String(),
		Lanes:     lanes,
	}, nil
}

func observeAndPlanLaneClose(ctx context.Context, deps openDeps, lc laneContext, laneID catalog.ID, relaySess *local.GitRelaySession) (workspace.LaneClosePlanResult, []LaneCloseWorktree, error) {
	paths := resolveWorkspaceStructurePaths(lc.wsDir)
	wsObs := paths.observer()
	names, _, err := listObservedRepoDirs(wsObs, lc.proj)
	if err != nil {
		return workspace.LaneClosePlanResult{}, nil, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	var closeObs []workspace.LaneCloseObservation
	var observedWorktrees []LaneCloseWorktree

	for _, name := range names {
		repoDir := filepath.Join(paths.reposDir, name)
		avail, statErr := observeMainRepoAvailable(wsObs, name)
		if statErr != nil {
			return workspace.LaneClosePlanResult{}, nil, WrapError(CategoryGeneral, "workspace.observe_failed", statErr.Error(), statErr)
		}
		if !avail {
			continue
		}
		wts, err := deps.gitListWorktrees(ctx, repoDir)
		if err != nil {
			return workspace.LaneClosePlanResult{}, nil, mapLaneRelayError(ctx, relaySess, err)
		}
		for _, wt := range wts {
			laneName, _, ok := workspace.SplitLaneWorktreePath(wt.Path, paths.wsDir, paths.lanesDir)
			if !ok || laneName != laneID.String() {
				continue
			}
			hostLane, hostRel, inHost := workspace.SplitHostLaneWorktreePath(wt.Path, paths.wsDir, paths.lanesDir)
			missing, missErr := worktreeCheckoutMissing(ctx, deps, wt.Path, repoDir, wt.Prunable, paths.wsDir, paths.lanesDir)
			if missErr != nil {
				return workspace.LaneClosePlanResult{}, nil, mapLaneRelayError(ctx, relaySess, missErr)
			}
			var wsStatus workspace.LaneWorktreeStatus
			// Solo invocar git status sobre checkouts existentes dentro de la ruta
			// esperada del workspace en el host; cualquier ruta ajena o ausente la
			// clasifica PlanLaneClose como lane.path_conflict / lane.incomplete.
			if inHost && hostLane == laneID.String() && hostRel == name && !missing {
				st, stErr := deps.gitInspectStatus(ctx, wt.Path)
				if stErr != nil {
					return workspace.LaneClosePlanResult{}, nil, mapLaneRelayError(ctx, relaySess, stErr)
				}
				wsStatus = workspace.LaneWorktreeStatus{
					DirtyFiles:     st.DirtyFiles,
					IgnoredFiles:   st.IgnoredFiles,
					IndexFlagFiles: st.IndexFlagFiles,
					InProgressOps:  st.InProgressOps,
				}
			}
			entry := workspace.LaneWorktreeEntry{
				Path:           wt.Path,
				HEAD:           wt.HEAD,
				Branch:         wt.Branch,
				Detached:       wt.Detached,
				Bare:           wt.Bare,
				Locked:         wt.Locked,
				LockedReason:   wt.LockedReason,
				Prunable:       wt.Prunable,
				PrunableReason: wt.PrunableReason,
				Missing:        missing,
			}
			closeObs = append(closeObs, workspace.LaneCloseObservation{
				Repository: name,
				RepoDir:    repoDir,
				Entry:      entry,
				Status:     wsStatus,
			})
			observedWorktrees = append(observedWorktrees, LaneCloseWorktree{
				Repository: name,
				Path:       wt.Path,
				Branch:     strings.TrimPrefix(wt.Branch, "refs/heads/"),
				HEAD:       wt.HEAD,
			})
		}
	}

	dirExists, dirIsDir, dirEntries, err := observeLaneDirEntries(wsObs, laneID)
	if err != nil {
		return workspace.LaneClosePlanResult{}, observedWorktrees, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	res, err := workspace.PlanLaneClose(workspace.LaneClosePlanInput{
		RootDir:           lc.resolvedTarget.RootDir,
		WorkspaceID:       lc.wsID,
		WorkspaceDir:      paths.wsDir,
		CanonicalLanesDir: paths.lanesDir,
		Project:           lc.proj,
		Lane:              laneID,
		Worktrees:         closeObs,
		LaneDirExists:     dirExists,
		LaneDirIsDir:      dirIsDir,
		LaneDirEntries:    dirEntries,
	})
	if err != nil {
		return workspace.LaneClosePlanResult{}, observedWorktrees, mapLaneRelayError(ctx, relaySess, err)
	}
	return res, observedWorktrees, nil
}

func stopAndCleanLaneSession(ctx context.Context, deps openDeps, container string, wsID, laneID catalog.ID) (stopped bool, err error) {
	sockDir, state, _, err := observeLaneSession(ctx, deps, container, laneID)
	if err != nil {
		return false, mapLaneSessionError(err, wsID, laneID,
			fmt.Sprintf("no se pudo observar la sesión de la lane %s antes de cerrarla", laneID))
	}
	if state == workspace.SessionAlive {
		if err := deps.targetApplier.Apply(ctx, workspace.PlanLaneKillSession(container, laneID, sockDir)); err != nil {
			return false, mapLaneSessionError(err, wsID, laneID,
				fmt.Sprintf("no se pudo detener la sesión viva %s", workspace.LaneSessionName(laneID)))
		}
		// Esperar con un plazo a que la sesión deje de estar viva antes de
		// limpiar la caché y revalidar los worktrees (ADR-0017).
		deadline := time.Now().Add(deps.sessionStopTimeout)
		for {
			_, state, _, err = observeLaneSession(ctx, deps, container, laneID)
			if err != nil {
				return false, mapLaneSessionError(err, wsID, laneID,
					fmt.Sprintf("no se pudo confirmar el cierre de la sesión %s", workspace.LaneSessionName(laneID)))
			}
			if state != workspace.SessionAlive {
				stopped = true
				break
			}
			if time.Now().After(deadline) {
				return false, NewError(CategoryGeneral, "lane.session_failed",
					fmt.Sprintf("la sesión %s no terminó dentro del plazo esperado", workspace.LaneSessionName(laneID)))
			}
			select {
			case <-ctx.Done():
				return false, mapLaneSessionError(ctx.Err(), wsID, laneID,
					fmt.Sprintf("interrumpido esperando el cierre de la sesión %s", workspace.LaneSessionName(laneID)))
			case <-time.After(deps.sessionPollInterval):
			}
		}
	}
	if state == workspace.SessionExited {
		if err := deps.targetApplier.Apply(ctx, workspace.PlanLaneDeleteSession(container, laneID, sockDir)); err != nil {
			return stopped, mapLaneSessionError(err, wsID, laneID,
				fmt.Sprintf("no se pudo retirar el registro resucitable de la sesión %s", workspace.LaneSessionName(laneID)))
		}
		_, afterState, _, err := observeLaneSession(ctx, deps, container, laneID)
		if err != nil || afterState != workspace.SessionAbsent {
			return stopped, mapLaneSessionError(err, wsID, laneID,
				fmt.Sprintf("el registro resucitable de la sesión %s persistió tras su borrado", workspace.LaneSessionName(laneID)))
		}
	}
	if sockDir != "" {
		if err := deps.targetApplier.Apply(ctx, workspace.PlanLaneClearSessionRef(container, laneID, sockDir)); err != nil {
			return stopped, mapLaneSessionError(err, wsID, laneID,
				fmt.Sprintf("no se pudo limpiar la referencia de sesión de la lane %s", laneID))
		}
	}
	return stopped, nil
}

func laneCloseAt(ctx context.Context, catalogDir, localFile string, opts LaneCloseOptions, deps openDeps) (LaneCloseResult, error) {
	deps = withLaneDefaults(deps)

	laneID, err := workspace.ParseLaneName(opts.Lane)
	if err != nil {
		return LaneCloseResult{}, NewError(CategoryUsage, "cli.usage", err.Error())
	}
	lc, err := loadLaneContext(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return LaneCloseResult{}, err
	}
	if err := checkTargetRootAndPaths(lc.resolvedTarget.RootDir, lc.wsID); err != nil {
		return LaneCloseResult{}, err
	}

	// Candado compartido del workspace.
	project := workspace.ComposeProjectName(deps.ownerUID, lc.wsID)
	lockFile, err := acquireWorkspaceLock(deps.workspaceLockBase, project, os.Getuid())
	if err != nil {
		return LaneCloseResult{}, err
	}
	defer releaseWorkspaceLock(lockFile)

	// Comprobar Docker y pertenencia del contenedor sin arrancarlo.
	if err := deps.dockerCheck(ctx); err != nil {
		return LaneCloseResult{}, mapContainerLookupError(err)
	}
	containers, err := observeWorkspaceContainers(ctx, deps, project, lc.wsDir, lc.wsID)
	if err != nil {
		return LaneCloseResult{}, err
	}
	existing := pickCurrentContainer(containers)
	relayImg, err := resolveLaneGitImage(ctx, deps, project, lc.wsDir, lc.wsID, existing, true)
	if err != nil {
		return LaneCloseResult{}, err
	}

	closePaths := resolveWorkspaceStructurePaths(lc.wsDir)
	closeObs := closePaths.observer()
	relaySess, err := openLaneGitRelaySession(ctx, deps, lc, closePaths, closeObs, relayImg.ID)
	if err != nil {
		return LaneCloseResult{}, err
	}
	defer func() { _ = relaySess.Close() }()
	relayCtx := relaySess.WithContext(ctx)

	wrapCloseRelayErr := func(partial LaneCloseResult, detail string, rawErr error) error {
		mapped := mapLaneRelayError(ctx, relaySess, rawErr)
		if typed, ok := AsError(mapped); ok {
			return WrapError(typed.Category, typed.Code, fmt.Sprintf("%s: %s", detail, typed.Message), rawErr).WithDetails(partial)
		}
		return WrapError(CategoryGeneral, "lane.git_container_failed", fmt.Sprintf("%s: %v", detail, rawErr), rawErr).WithDetails(partial)
	}

	// Fase 1: observar y validar TODOS los worktrees y entradas ajenas ANTES de detener la sesión.
	closePlan, _, err := observeAndPlanLaneClose(relayCtx, deps, lc, laneID, relaySess)
	if err != nil {
		return LaneCloseResult{}, err
	}
	buildTargets := func(p workspace.LaneClosePlanResult) []LaneCloseWorktree {
		targets := make([]LaneCloseWorktree, 0, len(p.Targets))
		for _, t := range p.Targets {
			targets = append(targets, LaneCloseWorktree{
				Repository: t.Repository,
				Path:       t.WorktreeDir,
				Branch:     t.Branch,
				HEAD:       t.HEAD,
			})
		}
		return targets
	}
	allTargets := buildTargets(closePlan)

	// Fase 2: si el contenedor está en marcha, detener solo la sesión de esta lane y esperar su cierre.
	sessionStopped := false
	if existing != nil && existing.Running {
		sessionStopped, err = stopAndCleanLaneSession(ctx, deps, existing.ID, lc.wsID, laneID)
		if err != nil {
			if sessionStopped {
				partial := LaneCloseResult{
					Workspace:         lc.wsID.String(),
					Target:            lc.ws.Target().String(),
					Lane:              laneID.String(),
					SessionStopped:    true,
					RemovedWorktrees:  []LaneCloseWorktree{},
					PendingWorktrees:  slices.Clone(allTargets),
					PreservedBranches: slices.Clone(allTargets),
				}
				if typed, ok := AsError(err); ok {
					return partial, WrapError(typed.Category, typed.Code,
						"la sesión de la lane quedó detenida, pero falló su limpieza posterior; se conservan los worktrees y las ramas: "+typed.Message, err).WithDetails(partial)
				}
				return partial, WrapError(CategoryGeneral, "lane.session_failed",
					fmt.Sprintf("la sesión de la lane quedó detenida, pero falló su limpieza posterior; se conservan los worktrees y las ramas: %v", err), err).WithDetails(partial)
			}
			return LaneCloseResult{}, err
		}
		// Revalidar todos los worktrees después de detener la sesión.
		if sessionStopped {
			var pending []LaneCloseWorktree
			closePlan, pending, err = observeAndPlanLaneClose(relayCtx, deps, lc, laneID, relaySess)
			if err != nil {
				if len(pending) == 0 {
					pending = slices.Clone(allTargets)
				}
				partial := LaneCloseResult{
					Workspace:         lc.wsID.String(),
					Target:            lc.ws.Target().String(),
					Lane:              laneID.String(),
					SessionStopped:    true,
					RemovedWorktrees:  []LaneCloseWorktree{},
					PendingWorktrees:  pending,
					PreservedBranches: slices.Clone(allTargets),
				}
				if typed, ok := AsError(err); ok {
					return partial, WrapError(typed.Category, typed.Code,
						"la sesión de la lane quedó detenida, pero se canceló el retiro de worktrees: "+typed.Message, err).WithDetails(partial)
				}
				return partial, WrapError(CategoryGeneral, "lane.close_failed",
					fmt.Sprintf("la sesión de la lane quedó detenida, pero falló la revalidación: %v", err), err).WithDetails(partial)
			}
			allTargets = buildTargets(closePlan)
		}
	}

	// Fase 3: retirar cada worktree en su turno, revalidando ruta, rama y estado justo antes de retirar.
	closePaths = resolveWorkspaceStructurePaths(lc.wsDir)
	expectedRef := workspace.LaneFullRef(laneID)
	expectedBranch := workspace.LaneBranch(laneID)
	removed := []LaneCloseWorktree{}
	for i, target := range closePlan.Targets {
		makePartial := func(currentOverride *LaneCloseWorktree) LaneCloseResult {
			pending := slices.Clone(allTargets[i:])
			if currentOverride != nil && len(pending) > 0 {
				pending[0] = *currentOverride
			}
			return LaneCloseResult{
				Workspace:         lc.wsID.String(),
				Target:            lc.ws.Target().String(),
				Lane:              laneID.String(),
				SessionStopped:    sessionStopped,
				RemovedWorktrees:  slices.Clone(removed),
				PendingWorktrees:  pending,
				PreservedBranches: slices.Clone(allTargets),
			}
		}

		wts, listErr := deps.gitListWorktrees(relayCtx, target.RepoDir)
		if listErr != nil {
			partial := makePartial(nil)
			if errors.Is(listErr, local.ErrGitRelay) || errors.Is(listErr, local.ErrDockerUnavailable) {
				return partial, wrapCloseRelayErr(partial, fmt.Sprintf("falló la comprobación de worktrees de %s antes de retirarlo", target.Repository), listErr)
			}
			return partial, WrapError(CategoryGeneral, "lane.close_failed",
				fmt.Sprintf("falló la comprobación de worktrees de %s antes de retirarlo: %v", target.Repository, listErr), listErr).WithDetails(partial)
		}
		var matched *local.WorktreeEntry
		for idx := range wts {
			wt := &wts[idx]
			laneName, rel, ok := workspace.SplitHostLaneWorktreePath(wt.Path, closePaths.wsDir, closePaths.lanesDir)
			if ok && laneName == laneID.String() && rel == target.Repository {
				matched = wt
				break
			}
		}
		var matchedMissing bool
		if matched != nil {
			var missErr error
			matchedMissing, missErr = worktreeCheckoutMissing(relayCtx, deps, matched.Path, target.RepoDir, matched.Prunable, closePaths.wsDir, closePaths.lanesDir)
			if missErr != nil {
				partial := makePartial(nil)
				if errors.Is(missErr, local.ErrGitRelay) || errors.Is(missErr, local.ErrDockerUnavailable) {
					return partial, wrapCloseRelayErr(partial, fmt.Sprintf("falló la comprobación del checkout de %s antes de retirarlo", target.Repository), missErr)
				}
				return partial, WrapError(CategoryGeneral, "lane.close_failed",
					fmt.Sprintf("falló la comprobación del checkout de %s antes de retirarlo: %v", target.Repository, missErr), missErr).WithDetails(partial)
			}
		}
		if matched == nil || matchedMissing {
			partial := makePartial(nil)
			return partial, NewError(CategoryGeneral, "lane.incomplete",
				fmt.Sprintf("el worktree de %s en %s desapareció o quedó ausente antes de retirarlo; revísalo manualmente sin podarlo automáticamente", target.Repository, target.WorktreeDir)).WithDetails(partial)
		}
		observedCurrent := LaneCloseWorktree{
			Repository: target.Repository,
			Path:       matched.Path,
			Branch:     strings.TrimPrefix(matched.Branch, "refs/heads/"),
			HEAD:       matched.HEAD,
		}
		if matched.Locked {
			partial := makePartial(&observedCurrent)
			return partial, NewError(CategoryGeneral, "lane.dirty",
				fmt.Sprintf("el worktree de %s en %s quedó bloqueado antes de retirarlo; se conservan los worktrees pendientes y las ramas", target.Repository, matched.Path)).WithDetails(partial)
		}
		if matched.Detached {
			observedCurrent.Branch = ""
			partial := makePartial(&observedCurrent)
			return partial, NewError(CategoryGeneral, "lane.dirty",
				fmt.Sprintf("el worktree de %s en %s cambió a HEAD separado antes de retirarlo; se conservan los worktrees pendientes y las ramas", target.Repository, matched.Path)).WithDetails(partial)
		}
		if matched.Branch != expectedRef {
			partial := makePartial(&observedCurrent)
			return partial, NewError(CategoryGeneral, "lane.dirty",
				fmt.Sprintf("el worktree de %s en %s cambió a la rama %q en lugar de %q antes de retirarlo; se conservan los worktrees pendientes y las ramas", target.Repository, matched.Path, observedCurrent.Branch, expectedBranch)).WithDetails(partial)
		}
		allTargets[i].HEAD = matched.HEAD

		st, stErr := deps.gitInspectStatus(relayCtx, target.WorktreeDir)
		if stErr != nil || !st.Clean() {
			partial := makePartial(&observedCurrent)
			if stErr != nil {
				if errors.Is(stErr, local.ErrGitRelay) || errors.Is(stErr, local.ErrDockerUnavailable) {
					return partial, wrapCloseRelayErr(partial, fmt.Sprintf("falló la comprobación de %s antes de retirarlo", target.Repository), stErr)
				}
				return partial, WrapError(CategoryGeneral, "lane.close_failed",
					fmt.Sprintf("falló la comprobación de %s antes de retirarlo: %v", target.Repository, stErr), stErr).WithDetails(partial)
			}
			return partial, NewError(CategoryGeneral, "lane.dirty",
				fmt.Sprintf("el worktree de %s cambió antes de retirarlo; se conservan los worktrees pendientes y las ramas", target.Repository)).WithDetails(partial)
		}
		var stepPlan plan.Plan
		stepPlan.Add(target.Step)
		if err := deps.targetApplier.Apply(relayCtx, stepPlan); err != nil {
			partial := makePartial(&observedCurrent)
			if errors.Is(err, local.ErrGitRelay) || errors.Is(err, local.ErrDockerUnavailable) {
				// El retiro pudo ocurrir y su respuesta perderse con el relevo.
				// Sin relevo, lo único que se puede mirar es, con una lectura
				// anclada en el target, si el checkout sigue en
				// lanes/<lane>/<repo>: antes de retirarlo existía, y
				// `git worktree remove` borra el checkout antes que su registro.
				// El código sigue siendo el del contenedor de Git.
				if st, obsErr := closeObs.StatLaneRepo(laneID.String(), target.Repository); obsErr == nil && !st.Exists {
					removed = append(removed, allTargets[i])
					partial.RemovedWorktrees = slices.Clone(removed)
					partial.PendingWorktrees = slices.Clone(allTargets[i+1:])
					return partial, wrapCloseRelayErr(partial, fmt.Sprintf("se retiró el worktree de %s (%s), pero falló el contenedor de Git antes de confirmarlo", target.Repository, target.WorktreeDir), err)
				}
				return partial, wrapCloseRelayErr(partial, fmt.Sprintf("no se pudo retirar el worktree de %s (%s)", target.Repository, target.WorktreeDir), err)
			}
			return partial, WrapError(CategoryGeneral, "lane.close_failed",
				fmt.Sprintf("no se pudo retirar el worktree de %s (%s): %s", target.Repository, target.WorktreeDir, formatWorkspaceApplyError(err)), err).WithDetails(partial)
		}
		removed = append(removed, allTargets[i])
	}

	// Fase 4: retirar la carpeta de la lane solo si quedó vacía.
	var cleanupPlan plan.Plan
	cleanupPlan.Add(closePlan.CleanupDirStep)
	_ = deps.targetApplier.Apply(ctx, cleanupPlan)

	return LaneCloseResult{
		Workspace:         lc.wsID.String(),
		Target:            lc.ws.Target().String(),
		Lane:              laneID.String(),
		SessionStopped:    sessionStopped,
		RemovedWorktrees:  removed,
		PreservedBranches: slices.Clone(allTargets),
	}, nil
}
