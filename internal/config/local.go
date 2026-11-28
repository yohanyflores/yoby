package config

import (
	"errors"
	"fmt"
	"os"

	"github.com/pelletier/go-toml/v2"
)

// LocalConfig representa la configuración propia de la máquina (~/.config/yoby/local.toml).
type LocalConfig struct {
	Path   string
	Exists bool
	Values map[string]any
}

// LocalConfigError describe un problema al leer o parsear local.toml,
// incluyendo el archivo y, cuando aplica, la línea del error.
type LocalConfigError struct {
	File    string
	Line    int
	Column  int
	Message string
	Err     error
}

func (e *LocalConfigError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.File, e.Message)
}

func (e *LocalConfigError) Unwrap() error {
	return e.Err
}

// LoadLocal carga el archivo local.toml de la ruta indicada.
// Si el archivo no existe, devuelve una configuración vacía por defecto sin error.
// Si existe y contiene TOML inválido, devuelve un *LocalConfigError con archivo y línea.
func LoadLocal(path string) (LocalConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return LocalConfig{
				Path:   path,
				Exists: false,
				Values: map[string]any{},
			}, nil
		}
		return LocalConfig{}, &LocalConfigError{
			File:    path,
			Message: err.Error(),
			Err:     err,
		}
	}

	values := map[string]any{}
	if err := toml.Unmarshal(data, &values); err != nil {
		var decodeErr *toml.DecodeError
		if errors.As(err, &decodeErr) {
			line, col := decodeErr.Position()
			return LocalConfig{}, &LocalConfigError{
				File:    path,
				Line:    line,
				Column:  col,
				Message: decodeErr.Error(),
				Err:     err,
			}
		}
		return LocalConfig{}, &LocalConfigError{
			File:    path,
			Message: err.Error(),
			Err:     err,
		}
	}

	return LocalConfig{
		Path:   path,
		Exists: true,
		Values: values,
	}, nil
}
