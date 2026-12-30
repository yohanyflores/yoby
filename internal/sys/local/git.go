package local

import (
	"context"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

// Re-exportaciones de observación de Git para que internal/commands observe
// worktrees y estado a través del ejecutor adjunto en el contexto (relevo) sin
// importar directamente el adaptador hoja.
var (
	ErrGitIncompatible     = git.ErrIncompatible
	ErrGitRevisionNotFound = git.ErrRevisionNotFound
	ErrGitRelay            = git.ErrRelay
	ErrGitMissingRunner    = git.ErrMissingRunner
	ErrGitUnavailable      = git.ErrUnavailable
)

// GitCheckAvailable comprueba que git esté instalado y responda en esta
// máquina.
func GitCheckAvailable(ctx context.Context) error { return git.CheckAvailable(ctx) }

type WorktreeEntry = git.WorktreeEntry
type WorktreeStatus = git.WorktreeStatus
type WorktreeGitPaths = git.WorktreeGitPaths
type CommitSummary = git.CommitSummary
type LaneMark = git.LaneMark
type MergeConflict = git.MergeConflict
type GitCheckoutReview = git.CheckoutReview
type GitRefsReview = git.RefsReview
type GitUnpushedBranch = git.UnpushedBranch
type MergeTreeResult = git.MergeTreeResult
type FileChange = git.FileChange

func GitListWorktrees(ctx context.Context, repoDir string) ([]WorktreeEntry, error) {
	return git.ListWorktrees(ctx, repoDir)
}

func GitResolveCommit(ctx context.Context, repoDir, rev string) (string, error) {
	return git.ResolveCommit(ctx, repoDir, rev)
}

func GitLookupRef(ctx context.Context, repoDir, fullRef string) (string, bool, error) {
	return git.LookupRef(ctx, repoDir, fullRef)
}

func GitInspectWorktreeStatus(ctx context.Context, worktreeDir string) (WorktreeStatus, error) {
	return git.InspectWorktreeStatus(ctx, worktreeDir)
}

func GitInspectWorktreeGitPaths(ctx context.Context, worktreeDir string) (WorktreeGitPaths, error) {
	return git.InspectWorktreeGitPaths(ctx, worktreeDir)
}

// GitReviewCheckout y GitReviewRefs revisan qué se perdería al borrar un
// checkout y las referencias de su repositorio (ADR-0033).
func GitReviewCheckout(ctx context.Context, dir string) (GitCheckoutReview, error) {
	return git.ReviewCheckout(ctx, dir)
}

func GitReviewRefs(ctx context.Context, dir string) (GitRefsReview, error) {
	return git.ReviewRefs(ctx, dir)
}

func GitCountUnpushed(ctx context.Context, dir, oid string) (int, error) {
	return git.CountUnpushed(ctx, dir, oid)
}

// GitPathExists consulta por el relevo si path existe, sin seguirlo.
func GitPathExists(ctx context.Context, path string) (bool, error) {
	return git.PathExistsLstat(ctx, path)
}

func GitReadLaneBase(ctx context.Context, repoDir, branch string) (string, bool, error) {
	return git.ReadLaneBase(ctx, repoDir, branch)
}

func GitReadBranchCreationBase(ctx context.Context, repoDir, fullRef string) (string, bool, error) {
	return git.ReadBranchCreationBase(ctx, repoDir, fullRef)
}

func GitReadHeadSymbolicRef(ctx context.Context, repoDir string) (string, bool, error) {
	return git.ReadHeadSymbolicRef(ctx, repoDir)
}

func GitReadOriginDefaultBranch(ctx context.Context, repoDir string) (string, bool, error) {
	return git.ReadOriginDefaultBranch(ctx, repoDir)
}

func GitResolveTree(ctx context.Context, repoDir, rev string) (string, error) {
	return git.ResolveTree(ctx, repoDir, rev)
}

func GitWriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	return git.WriteIndexTree(ctx, repoDir)
}

func GitIsAncestor(ctx context.Context, repoDir, ancestorOID, descendantOID string) (bool, error) {
	return git.IsAncestor(ctx, repoDir, ancestorOID, descendantOID)
}

func GitIsCommitAncestor(ctx context.Context, repoDir, ancestorOID, descendantOID string) (bool, error) {
	return git.IsCommitAncestor(ctx, repoDir, ancestorOID, descendantOID)
}

func GitMergeBases(ctx context.Context, repoDir, aOID, bOID string) ([]string, error) {
	return git.MergeBases(ctx, repoDir, aOID, bOID)
}

func GitListMergeCommits(ctx context.Context, repoDir, includeOID string, excludeOIDs []string) ([]string, error) {
	return git.ListMergeCommits(ctx, repoDir, includeOID, excludeOIDs)
}

func GitListCommits(ctx context.Context, repoDir, includeOID string, excludeOIDs []string) ([]CommitSummary, error) {
	return git.ListCommits(ctx, repoDir, includeOID, excludeOIDs)
}

func GitListLaneMarks(ctx context.Context, repoDir, targetOID, baseOID, laneName string) ([]LaneMark, error) {
	return git.ListLaneMarks(ctx, repoDir, targetOID, baseOID, laneName)
}

func GitCheckCommitIdentity(ctx context.Context, repoDir string) error {
	return git.CheckCommitIdentity(ctx, repoDir)
}

func GitCreateVirtualTarget(ctx context.Context, repoDir, targetOID string, extraParents []string) (string, error) {
	return git.CreateVirtualTarget(ctx, repoDir, targetOID, extraParents)
}

func GitMergeTree(ctx context.Context, repoDir, targetOID, laneOID string) (MergeTreeResult, error) {
	return git.MergeTree(ctx, repoDir, targetOID, laneOID)
}

func GitDiffTreeNameStatus(ctx context.Context, repoDir, targetOID, treeOID string) ([]FileChange, error) {
	return git.DiffTreeNameStatus(ctx, repoDir, targetOID, treeOID)
}

func GitFindGitlinks(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	return git.FindGitlinks(ctx, repoDir, targetOID, treeOID)
}

func GitCheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	return git.CheckTargetCollisions(ctx, repoDir, targetOID, treeOID)
}

func GitWorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	return git.WorktreeCheckoutMissing(ctx, repoDir, worktreeDir)
}

// Worktrees del workspace (ADR-0046), por el relevo.

func GitReadWorktreeMark(ctx context.Context, repoDir, branch string) (string, bool, error) {
	return git.ReadWorktreeMark(ctx, repoDir, branch)
}

func GitListWorktreeMarks(ctx context.Context, repoDir, name string) ([]string, error) {
	return git.ListWorktreeMarks(ctx, repoDir, name)
}

func GitHeadCommit(ctx context.Context, repoDir string) (string, bool, error) {
	return git.HeadCommit(ctx, repoDir)
}

func GitFirstBranchUnder(ctx context.Context, repoDir, prefix string) (string, error) {
	return git.FirstBranchUnder(ctx, repoDir, prefix)
}

func GitListAllWorktreeMarks(ctx context.Context, repoDir string) (map[string]string, error) {
	return git.ListAllWorktreeMarks(ctx, repoDir)
}

func GitInProgressOps(ctx context.Context, dir string) ([]string, error) {
	return git.InProgressOps(ctx, dir)
}

func GitDirHasEntries(ctx context.Context, path string) (bool, error) {
	return git.DirHasEntries(ctx, path)
}

func GitCountOnlyOnBranch(ctx context.Context, dir, branch string) (int, error) {
	return git.CountOnlyOnBranch(ctx, dir, branch)
}
