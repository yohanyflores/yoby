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
)

type GitVersion = git.GitVersion
type WorktreeEntry = git.WorktreeEntry
type WorktreeStatus = git.WorktreeStatus
type WorktreeGitPaths = git.WorktreeGitPaths

func GitVersionInfo(ctx context.Context) (GitVersion, error) {
	return git.Version(ctx)
}

func GitCheckRelativeWorktreesSupport(ctx context.Context) (GitVersion, error) {
	return git.CheckRelativeWorktreesSupport(ctx)
}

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
