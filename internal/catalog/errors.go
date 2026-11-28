package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrNotFound indica que el directorio del catálogo no existe en disco.
var ErrNotFound = errors.New("catálogo no encontrado")

// NotFoundError envuelve ErrNotFound indicando la ruta esperada y cómo crearlo.
type NotFoundError struct {
	Path string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("no existe el catálogo en %s; ejecute `yoby init` para crearlo o clonarlo", e.Path)
}

func (e *NotFoundError) Unwrap() error {
	return ErrNotFound
}

// Problem describe un error puntual encontrado al cargar o validar el catálogo.
type Problem struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// String formatea el problema con archivo, línea (si aplica), campo (si aplica) y mensaje.
func (p Problem) String() string {
	loc := p.File
	if p.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, p.Line)
	}
	if p.Field != "" {
		return fmt.Sprintf("%s (%s): %s", loc, p.Field, p.Message)
	}
	if loc != "" {
		return fmt.Sprintf("%s: %s", loc, p.Message)
	}
	return p.Message
}

// ValidationError agrupa todos los problemas detectados al validar un catálogo.
type ValidationError struct {
	Problems []Problem
}

// Error devuelve una lista legible de todos los problemas encontrados.
func (e *ValidationError) Error() string {
	if e == nil || len(e.Problems) == 0 {
		return "catálogo inválido"
	}
	lines := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		lines = append(lines, p.String())
	}
	return strings.Join(lines, "\n")
}

func sortProblems(problems []Problem) {
	slices.SortFunc(problems, func(a, b Problem) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			if a.Line < b.Line {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.Field, b.Field); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
}
