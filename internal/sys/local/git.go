package local

import (
	"context"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

// Re-exportaciones de observación de Git para que internal/commands observe
// worktrees, versiones y estado sin importar directamente el adaptador hoja.
var (
	ErrGitIncompatible     = git.ErrIncompatible
	ErrGitRevisionNotFound = git.ErrRevisionNotFound
	ErrGitRelay            = git.ErrRelay
)

type GitVersion = git.GitVersion
type WorktreeEntry = git.WorktreeEntry
type WorktreeStatus = git.WorktreeStatus
type WorktreeGitPaths = git.WorktreeGitPaths
type CommitSummary = git.CommitSummary
type LaneMark = git.LaneMark
type MergeConflict = git.MergeConflict
type MergeTreeResult = git.MergeTreeResult
type FileChange = git.FileChange

// ensureLaneGitRunner adjunta temporalmente el ejecutor del target cuando el
// contexto aún no trae un ejecutor (relevo), para mantener en verde los tests
// existentes hasta la tarea 2.3 (apertura del relevo en commands).
// TODO(git-en-contenedor 2.3): eliminar este puente al conectar el relevo.
func ensureLaneGitRunner(ctx context.Context) context.Context {
	if git.RunnerFromContext(ctx) != nil {
		return ctx
	}
	return git.WithRunner(git.AllowTargetExecution(ctx), git.TargetRunner())
}

func GitVersionInfo(ctx context.Context) (GitVersion, error) {
	return git.Version(git.AllowTargetExecution(ctx))
}

func GitCheckRelativeWorktreesSupport(ctx context.Context) (GitVersion, error) {
	return git.CheckRelativeWorktreesSupport(git.AllowTargetExecution(ctx))
}

func GitListWorktrees(ctx context.Context, repoDir string) ([]WorktreeEntry, error) {
	return git.ListWorktrees(ensureLaneGitRunner(ctx), repoDir)
}

func GitResolveCommit(ctx context.Context, repoDir, rev string) (string, error) {
	return git.ResolveCommit(ensureLaneGitRunner(ctx), repoDir, rev)
}

func GitLookupRef(ctx context.Context, repoDir, fullRef string) (string, bool, error) {
	return git.LookupRef(ensureLaneGitRunner(ctx), repoDir, fullRef)
}

func GitInspectWorktreeStatus(ctx context.Context, worktreeDir string) (WorktreeStatus, error) {
	return git.InspectWorktreeStatus(ensureLaneGitRunner(ctx), worktreeDir)
}

func GitInspectWorktreeGitPaths(ctx context.Context, worktreeDir string) (WorktreeGitPaths, error) {
	return git.InspectWorktreeGitPaths(ensureLaneGitRunner(ctx), worktreeDir)
}

func GitReadLaneBase(ctx context.Context, repoDir, branch string) (string, bool, error) {
	return git.ReadLaneBase(ensureLaneGitRunner(ctx), repoDir, branch)
}

func GitReadBranchCreationBase(ctx context.Context, repoDir, fullRef string) (string, bool, error) {
	return git.ReadBranchCreationBase(ensureLaneGitRunner(ctx), repoDir, fullRef)
}

func GitReadHeadSymbolicRef(ctx context.Context, repoDir string) (string, bool, error) {
	return git.ReadHeadSymbolicRef(ensureLaneGitRunner(ctx), repoDir)
}

func GitReadOriginDefaultBranch(ctx context.Context, repoDir string) (string, bool, error) {
	return git.ReadOriginDefaultBranch(ensureLaneGitRunner(ctx), repoDir)
}

func GitResolveTree(ctx context.Context, repoDir, rev string) (string, error) {
	return git.ResolveTree(ensureLaneGitRunner(ctx), repoDir, rev)
}

func GitWriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	return git.WriteIndexTree(ensureLaneGitRunner(ctx), repoDir)
}

func GitIsAncestor(ctx context.Context, repoDir, ancestorOID, descendantOID string) (bool, error) {
	return git.IsAncestor(ensureLaneGitRunner(ctx), repoDir, ancestorOID, descendantOID)
}

func GitIsCommitAncestor(ctx context.Context, repoDir, ancestorOID, descendantOID string) (bool, error) {
	return git.IsCommitAncestor(ensureLaneGitRunner(ctx), repoDir, ancestorOID, descendantOID)
}

func GitMergeBases(ctx context.Context, repoDir, aOID, bOID string) ([]string, error) {
	return git.MergeBases(ensureLaneGitRunner(ctx), repoDir, aOID, bOID)
}

func GitListMergeCommits(ctx context.Context, repoDir, includeOID string, excludeOIDs []string) ([]string, error) {
	return git.ListMergeCommits(ensureLaneGitRunner(ctx), repoDir, includeOID, excludeOIDs)
}

func GitListCommits(ctx context.Context, repoDir, includeOID string, excludeOIDs []string) ([]CommitSummary, error) {
	return git.ListCommits(ensureLaneGitRunner(ctx), repoDir, includeOID, excludeOIDs)
}

func GitListLaneMarks(ctx context.Context, repoDir, targetOID, baseOID, laneName string) ([]LaneMark, error) {
	return git.ListLaneMarks(ensureLaneGitRunner(ctx), repoDir, targetOID, baseOID, laneName)
}

func GitCheckCommitIdentity(ctx context.Context, repoDir string) error {
	return git.CheckCommitIdentity(ensureLaneGitRunner(ctx), repoDir)
}

func GitCreateVirtualTarget(ctx context.Context, repoDir, targetOID string, extraParents []string) (string, error) {
	return git.CreateVirtualTarget(ensureLaneGitRunner(ctx), repoDir, targetOID, extraParents)
}

func GitMergeTree(ctx context.Context, repoDir, targetOID, laneOID string) (MergeTreeResult, error) {
	return git.MergeTree(ensureLaneGitRunner(ctx), repoDir, targetOID, laneOID)
}

func GitDiffTreeNameStatus(ctx context.Context, repoDir, targetOID, treeOID string) ([]FileChange, error) {
	return git.DiffTreeNameStatus(ensureLaneGitRunner(ctx), repoDir, targetOID, treeOID)
}

func GitFindGitlinks(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	return git.FindGitlinks(ensureLaneGitRunner(ctx), repoDir, targetOID, treeOID)
}

func GitCheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	return git.CheckTargetCollisions(ensureLaneGitRunner(ctx), repoDir, targetOID, treeOID)
}

func GitWorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	return git.WorktreeCheckoutMissing(ensureLaneGitRunner(ctx), repoDir, worktreeDir)
}
