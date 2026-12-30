package target

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/plan"
)

// Formato de la raíz de yoby de un target (design.md decisión 9): la raíz
// declara en yoby.toml la versión de su formato. Una raíz sin declaración es
// de formato 1. El formato 2 lo declara el primer worktree de la raíz, para
// que un yoby que no revisa worktrees/ al borrar no la use (ADR-0046).
const (
	// RootFormatFile es el archivo de la declaración, en la raíz.
	RootFormatFile = "yoby.toml"
	// InitialRootFormat es el formato con que nace una raíz.
	InitialRootFormat = 1
	// WorktreesRootFormat es el formato de una raíz con worktrees.
	WorktreesRootFormat = 2
	// MaxRootFormat es el formato más nuevo que entiende este binario.
	MaxRootFormat = WorktreesRootFormat
	// MaxRootFormatSize acota lo que se lee de la declaración.
	MaxRootFormatSize = 64 * 1024
)

var (
	// ErrRootFormatInvalid indica una declaración que no se puede
	// interpretar.
	ErrRootFormatInvalid = errors.New("declaración de formato de la raíz inválida")
	// ErrRootFormatUnsupported indica un formato más nuevo que el del binario.
	ErrRootFormatUnsupported = errors.New("formato de la raíz más nuevo que el de este yoby")
)

// RootFormatPath devuelve la ruta de la declaración de la raíz.
func RootFormatPath(rootDir string) string {
	return filepath.Join(rootDir, RootFormatFile)
}

// rootFormatContent es la declaración del formato f.
func rootFormatContent(f int) string {
	return fmt.Sprintf("# Formato de la raíz de yoby. No lo edites.\nformat = %d\n", f)
}

// RootFormatStep escribe la declaración del formato inicial si la raíz
// todavía no tiene una; nunca reemplaza otra.
func RootFormatStep(rootDir string) plan.WriteFileStep {
	return plan.WriteFileStep{
		Path:      RootFormatPath(rootDir),
		Content:   rootFormatContent(InitialRootFormat),
		Perm:      0o600,
		IfMissing: true,
	}
}

// RootFormatUpgradeStep decide la subida de la raíz al formato to, con su
// declaración actual data (nil si no hay): reemplaza de forma atómica una
// declaración de formato 1, o su ausencia, por la de to. Si la raíz ya
// declara to, no hay nada que escribir (ok false). Cualquier otra
// declaración no se toca: es un error.
func RootFormatUpgradeStep(rootDir string, data []byte, to int) (step plan.WriteFileStep, ok bool, err error) {
	current, err := ParseRootFormat(data)
	if err != nil {
		return plan.WriteFileStep{}, false, err
	}
	switch current {
	case to:
		return plan.WriteFileStep{}, false, nil
	case InitialRootFormat:
		return plan.WriteFileStep{
			Path:    RootFormatPath(rootDir),
			Content: rootFormatContent(to),
			Perm:    0o600,
			Atomic:  true,
		}, true, nil
	default:
		return plan.WriteFileStep{}, false, fmt.Errorf("%w: la raíz declara el formato %d y yoby solo sube el 1 al %d", ErrRootFormatUnsupported, current, to)
	}
}

// ParseRootFormat interpreta la declaración. Sin declaración (data nil), el
// formato es 1.
func ParseRootFormat(data []byte) (int, error) {
	return parseRootFormat(data, MaxRootFormat)
}

// parseRootFormat interpreta la declaración para un lector que entiende
// hasta el formato max.
func parseRootFormat(data []byte, max int) (int, error) {
	if data == nil {
		return 1, nil
	}
	if len(data) > MaxRootFormatSize {
		return 0, fmt.Errorf("%w: supera %d bytes", ErrRootFormatInvalid, MaxRootFormatSize)
	}
	var doc struct {
		Format *int64 `toml:"format"`
	}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrRootFormatInvalid, err)
	}
	if doc.Format == nil || *doc.Format < 1 {
		return 0, fmt.Errorf("%w: falta format o no es un entero positivo", ErrRootFormatInvalid)
	}
	if *doc.Format > int64(max) {
		return 0, fmt.Errorf("%w: la raíz es de formato %d y este yoby entiende hasta el %d", ErrRootFormatUnsupported, *doc.Format, max)
	}
	return int(*doc.Format), nil
}
