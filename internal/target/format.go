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
// de formato 1.
const (
	// RootFormatFile es el archivo de la declaración, en la raíz.
	RootFormatFile = "yoby.toml"
	// RootFormat es el formato que escribe y entiende este binario.
	RootFormat = 1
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

// RootFormatStep escribe la declaración del formato de este binario si la
// raíz todavía no tiene una; nunca reemplaza otra.
func RootFormatStep(rootDir string) plan.WriteFileStep {
	return plan.WriteFileStep{
		Path:      RootFormatPath(rootDir),
		Content:   fmt.Sprintf("# Formato de la raíz de yoby. No lo edites.\nformat = %d\n", RootFormat),
		Perm:      0o600,
		IfMissing: true,
	}
}

// ParseRootFormat interpreta la declaración. Sin declaración (data nil), el
// formato es 1.
func ParseRootFormat(data []byte) (int, error) {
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
	if *doc.Format > RootFormat {
		return 0, fmt.Errorf("%w: la raíz es de formato %d y este yoby entiende hasta el %d", ErrRootFormatUnsupported, *doc.Format, RootFormat)
	}
	return int(*doc.Format), nil
}
