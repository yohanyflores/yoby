package local

import (
	"context"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

// Git del target sobre el catálogo: crearlo y commitear sus archivos. Es uno
// de los pocos archivos donde se da permiso al ejecutor del target
// (ADR-0021, regla de archtest).

func runGitInitStep(ctx context.Context, s plan.GitInitStep) error {
	return git.Init(git.AllowTargetExecution(ctx), s.Dir)
}

// runGitCommitStep corre sin cancelación: el commit es corto y el último
// paso, y así se evita un SIGKILL en medio de git commit (que podría dejar
// .git/index.lock) y que se corte el git reset si falla un hook.
func runGitCommitStep(ctx context.Context, s plan.GitCommitStep) error {
	return git.CommitFiles(git.AllowTargetExecution(context.WithoutCancel(ctx)), s.Dir, s.Files, s.Message)
}

// CatalogFileAtHead lee el archivo rel del último commit del catálogo. ok es
// false si el catálogo no tiene commits o el archivo no está en el último.
func CatalogFileAtHead(ctx context.Context, dir, rel string) (data []byte, ok bool, err error) {
	return git.FileAtHead(git.AllowTargetExecution(ctx), dir, rel)
}

// CatalogPathsUncommitted dice si algún archivo bajo rels del catálogo tiene
// cambios sin registrar en el último commit.
func CatalogPathsUncommitted(ctx context.Context, dir string, rels ...string) (bool, error) {
	return git.PathsDifferFromHead(git.AllowTargetExecution(ctx), dir, rels...)
}

// CatalogFilesAtHead lista los archivos bajo rel del catálogo en el último
// commit; vacía sin commits.
func CatalogFilesAtHead(ctx context.Context, dir, rel string) ([]string, error) {
	return git.FilesAtHead(git.AllowTargetExecution(ctx), dir, rel)
}

// CatalogUntracked lista los archivos sin seguimiento bajo rel del catálogo,
// también los que git ignora.
func CatalogUntracked(ctx context.Context, dir, rel string) ([]string, error) {
	return git.UntrackedFiles(git.AllowTargetExecution(ctx), dir, rel)
}

// CatalogFileUncommitted dice si el archivo rel del catálogo tiene algo que no
// está en el último commit.
func CatalogFileUncommitted(ctx context.Context, dir, rel string) (bool, error) {
	return git.FileDiffersFromHead(git.AllowTargetExecution(ctx), dir, rel)
}
