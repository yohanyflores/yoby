package local

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

func runGitWorktreeAddStep(ctx context.Context, state *runState, s plan.GitWorktreeAddStep, recordUndo bool) error {
	if s.RecordBase && !s.CreateBranch {
		return errors.New("git worktree add: record_base solo es válido al crear la rama")
	}
	expectedOID := s.StartCommit
	branchExistedBefore := false
	if recordUndo {
		oid, exists, err := git.LookupRef(ctx, s.RepoDir, "refs/heads/"+s.Branch)
		if err != nil {
			return err
		}
		branchExistedBefore = exists
		if !s.CreateBranch && exists {
			expectedOID = oid
		}
	}
	worktreeExistedBefore, existsErr := git.PathExistsLstat(ctx, s.WorktreeDir)
	if existsErr != nil && errors.Is(existsErr, git.ErrRelay) {
		return existsErr
	}
	if err := git.WorktreeAdd(ctx, git.WorktreeAddOptions{
		RepoDir:      s.RepoDir,
		WorktreeDir:  s.WorktreeDir,
		Branch:       s.Branch,
		CreateBranch: s.CreateBranch,
		StartCommit:  s.StartCommit,
	}); err != nil {
		if recordUndo && !errors.Is(err, git.ErrRelay) {
			stepCopy := s
			wtBefore := worktreeExistedBefore
			brBefore := branchExistedBefore
			undoCtx := context.WithoutCancel(ctx)
			state.undo = append(state.undo, undoAction{
				path: stepCopy.WorktreeDir,
				fn: func() error {
					return reportPartialGitWorktreeAdd(undoCtx, stepCopy, wtBefore, brBefore)
				},
			})
		}
		return err
	}
	if recordUndo {
		stepCopy := s
		oidCopy := expectedOID
		deleteBranch := s.CreateBranch && !branchExistedBefore
		unsetBase := deleteBranch && s.RecordBase
		undoCtx := context.WithoutCancel(ctx)
		pinHandle, pinErr := git.PinWorktreeIdentity(ctx, s.RepoDir, s.WorktreeDir)
		if pinErr != nil && errors.Is(pinErr, git.ErrRelay) {
			return pinErr
		}
		if pinHandle != 0 {
			h := pinHandle
			state.release = append(state.release, func() {
				_ = git.ReleaseWorktreePin(undoCtx, h)
			})
		}
		state.undo = append(state.undo, undoAction{
			path: stepCopy.WorktreeDir,
			fn: func() error {
				if pinErr != nil {
					return fmt.Errorf("no se pudo fijar la identidad de %s al crearlo (%w); se conserva el worktree y la rama %s", stepCopy.WorktreeDir, pinErr, stepCopy.Branch)
				}
				err := git.UndoWorktreeAdd(undoCtx, git.UndoWorktreeAddOptions{
					RepoDir:      stepCopy.RepoDir,
					WorktreeDir:  stepCopy.WorktreeDir,
					Branch:       stepCopy.Branch,
					ExpectedOID:  oidCopy,
					DeleteBranch: deleteBranch,
					UnsetBase:    unsetBase,
					PinHandle:    pinHandle,
				})
				if err != nil {
					// El fallo nombra la rama, que puede haber quedado
					// aunque se retirara el worktree (spec lanes, "Fallo
					// en el segundo worktree").
					return fmt.Errorf("%w (rama %s)", err, stepCopy.Branch)
				}
				return nil
			},
		})
	}
	if s.CreateBranch && s.RecordBase {
		if err := git.WriteLaneBase(ctx, s.RepoDir, s.Branch, s.StartCommit); err != nil {
			return err
		}
	}
	return nil
}

// runGitWorktreeMarkStep escribe la marca de la rama; al deshacer la quita
// solo si no estaba.
func runGitWorktreeMarkStep(ctx context.Context, state *runState, s plan.GitWorktreeMarkStep, recordUndo bool) error {
	_, existed, err := git.ReadWorktreeMark(ctx, s.RepoDir, s.Branch)
	if err != nil {
		return err
	}
	if err := git.WriteWorktreeMark(ctx, s.RepoDir, s.Branch, s.Worktree); err != nil {
		return err
	}
	if recordUndo && !existed {
		undoCtx := context.WithoutCancel(ctx)
		state.undo = append(state.undo, undoAction{
			path: s.RepoDir,
			fn: func() error {
				// Si la rama quedó (un worktree a medio crear la conserva),
				// conserva también la marca: una rama de yoby nunca queda sin
				// ella, y `worktree delete` termina de quitarla (ADR-0046).
				if _, exists, err := git.LookupRef(undoCtx, s.RepoDir, "refs/heads/"+s.Branch); err != nil || exists {
					if err != nil {
						return err
					}
					return fmt.Errorf("se conserva la marca de la rama %s en %s, que quedó a medio crear", s.Branch, s.RepoDir)
				}
				return git.UnsetWorktreeMark(undoCtx, s.RepoDir, s.Branch)
			},
		})
	}
	return nil
}

func runGitWorktreeRemoveStep(ctx context.Context, s plan.GitWorktreeRemoveStep) error {
	if s.Locked {
		return git.WorktreeRemoveLocked(ctx, s.RepoDir, s.WorktreeDir)
	}
	if s.Force {
		return git.WorktreeRemoveForce(ctx, s.RepoDir, s.WorktreeDir)
	}
	return git.WorktreeRemove(ctx, s.RepoDir, s.WorktreeDir)
}

// reportPartialGitWorktreeAdd comprueba, sin borrar nada y dentro del relevo,
// si tras un `git worktree add` fallido apareció una entrada en s.WorktreeDir
// o una rama nueva en refs/heads/<branch>. Conserva todo intacto e informa lo
// que quedó pendiente.
func reportPartialGitWorktreeAdd(ctx context.Context, s plan.GitWorktreeAddStep, worktreeExistedBefore, branchExistedBefore bool) error {
	var leftovers []string
	if !worktreeExistedBefore {
		exists, err := git.PathExistsLstat(ctx, s.WorktreeDir)
		if errors.Is(err, git.ErrRelay) {
			return err
		}
		if err == nil && exists {
			leftovers = append(leftovers, fmt.Sprintf("ruta %s conservada sin borrar por autoría no demostrable", s.WorktreeDir))
		}
	}
	if s.CreateBranch && !branchExistedBefore {
		oid, exists, err := git.LookupRef(ctx, s.RepoDir, "refs/heads/"+s.Branch)
		if errors.Is(err, git.ErrRelay) {
			return err
		}
		if err == nil && exists {
			leftovers = append(leftovers, fmt.Sprintf("rama %s (%s) conservada sin borrar por autoría no demostrable; si pertenece a este intento, retírala con `git -C %q branch -D %s`", s.Branch, oid, s.RepoDir, s.Branch))
		}
	}
	if len(leftovers) == 0 {
		return nil
	}
	return errors.New(strings.Join(leftovers, "; "))
}
