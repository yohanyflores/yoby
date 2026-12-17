package local

import (
	"context"
	"os"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

// Git del target para clonar: el clonado y la rama inicial corren en la
// carpeta privada `.yoby/clones/` (o en la del catálogo), nunca en un
// repositorio expuesto. Es uno de los pocos archivos donde se da permiso al
// ejecutor del target (ADR-0021, regla de archtest).

// CheckBranchName valida que branch sea un nombre de rama git válido antes de tocar el disco.
func CheckBranchName(ctx context.Context, branch string) error {
	return git.CheckBranchName(git.AllowTargetExecution(ctx), branch)
}

func runGitCloneStep(ctx context.Context, s plan.GitCloneStep, state *runState, recordUndo bool) error {
	_, statErr := os.Stat(s.Dir)
	existed := statErr == nil
	if recordUndo && !existed {
		dir := s.Dir
		state.undo = append(state.undo, undoAction{
			path: dir,
			fn: func() error {
				return os.RemoveAll(dir)
			},
		})
	}
	return git.CloneWithEnv(git.AllowTargetExecution(ctx), s.URL, s.Dir, s.Env, state.hasTTY)
}

func runGitSwitchBranchStep(ctx context.Context, s plan.GitSwitchBranchStep) error {
	return git.SwitchBranch(git.AllowTargetExecution(ctx), s.Dir, s.Branch)
}
