package local

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

const (
	defaultDirPerm  fs.FileMode = 0o755
	defaultFilePerm fs.FileMode = 0o644
)

// ErrMissingGitIdentity re-exporta el error de identidad git faltante para la capa de comandos.
var ErrMissingGitIdentity = git.ErrMissingIdentity

// CheckGitIdentity verifica antes de modificar el disco si git tiene configurados
// user.name y user.email.
func CheckGitIdentity(ctx context.Context) error {
	return git.CheckIdentity(ctx)
}

// RedactCredentials re-exporta la función que quita `usuario:clave@` y los valores de la
// consulta (`?access_token=…`) de las URLs en un texto,
// para que la capa de comandos no muestre credenciales.
func RedactCredentials(s string) string {
	return git.RedactCredentials(s)
}

// CleanupCatalogDir revierte lo creado en dir durante un yoby init fallido.
// Si existedEmpty es false elimina dir por completo; si existedEmpty es true
// borra solo su contenido y conserva el directorio vacío que ya existía antes.
func CleanupCatalogDir(dir string, existedEmpty bool) error {
	if !existedEmpty {
		return os.RemoveAll(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// StepError indica qué paso de un plan falló durante su ejecución local.
type StepError struct {
	Index int
	Step  plan.Step
	Err   error
}

func (e *StepError) Error() string {
	desc := "<desconocido>"
	if e.Step != nil {
		desc = e.Step.Describe()
	}
	return fmt.Sprintf("paso %d (%s): %v", e.Index+1, desc, e.Err)
}

func (e *StepError) Unwrap() error {
	return e.Err
}

// Executor aplica los pasos de un plan directamente en la máquina local.
type Executor struct{}

// NewExecutor construye un ejecutor local de planes.
func NewExecutor() *Executor {
	return &Executor{}
}

// Apply ejecuta cada paso del plan en orden y se detiene en el primer error,
// devolviendo un *StepError que identifica el paso fallido.
func (e *Executor) Apply(ctx context.Context, p plan.Plan) error {
	for i, step := range p.Steps {
		if err := e.applyStep(ctx, step); err != nil {
			return &StepError{
				Index: i,
				Step:  step,
				Err:   err,
			}
		}
	}
	return nil
}

func (e *Executor) applyStep(ctx context.Context, step plan.Step) error {
	switch s := step.(type) {
	case plan.MkdirStep:
		perm := s.Perm
		if perm == 0 {
			perm = defaultDirPerm
		}
		return os.MkdirAll(s.Path, perm)

	case plan.WriteFileStep:
		perm := s.Perm
		if perm == 0 {
			perm = defaultFilePerm
		}
		return os.WriteFile(s.Path, []byte(s.Content), perm)

	case plan.GitInitStep:
		return git.Init(ctx, s.Dir)

	case plan.GitCloneStep:
		return git.Clone(ctx, s.URL, s.Dir)

	case plan.GitCommitStep:
		return git.CommitFiles(ctx, s.Dir, s.Files, s.Message)

	default:
		return fmt.Errorf("paso no soportado por el ejecutor local: %T", step)
	}
}
