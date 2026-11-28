package catalog

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
)

// FileWrite describe un archivo dentro del catálogo (ruta relativa a la raíz del catálogo).
type FileWrite struct {
	RelPath string
	Content string
}

// PlanWriteFiles construye el plan puro (sin efectos) para escribir archivos del
// catálogo y registrar únicamente esos archivos en un commit local.
// Nunca programa operaciones de push ni pull.
func PlanWriteFiles(catalogDir string, files []FileWrite, message string) (plan.Plan, error) {
	if strings.TrimSpace(catalogDir) == "" {
		return plan.Plan{}, errors.New("el directorio del catálogo no puede estar vacío")
	}
	if len(files) == 0 {
		return plan.Plan{}, errors.New("debe indicar al menos un archivo para escribir")
	}
	if strings.TrimSpace(message) == "" {
		return plan.Plan{}, errors.New("el mensaje del commit no puede estar vacío")
	}

	var p plan.Plan
	var seenDirs []string
	commitFiles := make([]string, 0, len(files))

	for _, f := range files {
		rel, err := normalizeCatalogRelPath(f.RelPath)
		if err != nil {
			return plan.Plan{}, err
		}

		fullPath := filepath.Join(catalogDir, filepath.FromSlash(rel))
		parent := filepath.Dir(fullPath)
		if parent != filepath.Clean(catalogDir) && !slices.Contains(seenDirs, parent) {
			seenDirs = append(seenDirs, parent)
			p.Add(plan.MkdirStep{Path: parent})
		}

		p.Add(plan.WriteFileStep{
			Path:    fullPath,
			Content: f.Content,
		})
		commitFiles = append(commitFiles, rel)
	}

	p.Add(plan.GitCommitStep{
		Dir:     catalogDir,
		Files:   commitFiles,
		Message: message,
	})

	return p, nil
}

func normalizeCatalogRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("la ruta relativa del archivo no puede estar vacía")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("la ruta %q debe ser relativa al catálogo", raw)
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(trimmed)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("la ruta %q escapa del directorio del catálogo", raw)
	}
	return clean, nil
}
