package catalog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/plan"
)

// ErrCatalogExists indica que la ubicación del catálogo ya existe y no está vacía.
var ErrCatalogExists = errors.New("el catálogo ya existe")

// CatalogExistsError envuelve ErrCatalogExists indicando la ruta existente.
type CatalogExistsError struct {
	Path string
}

func (e *CatalogExistsError) Error() string {
	return fmt.Sprintf("la ubicación del catálogo ya existe y no está vacía: %s", e.Path)
}

func (e *CatalogExistsError) Unwrap() error {
	return ErrCatalogExists
}

// InitTargetState describe el estado observado de la ubicación del catálogo
// antes de ejecutar yoby init.
type InitTargetState struct {
	Existed bool
}

// ObserveInitTarget observa el disco sin modificarlo y falla con *CatalogExistsError
// si catalogDir ya existe y no está vacío (o no es un directorio).
// Cuando devuelve nil, catalogDir no existía (Existed=false) o era un directorio vacío (Existed=true).
func ObserveInitTarget(catalogDir string) (InitTargetState, error) {
	info, err := os.Stat(catalogDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return InitTargetState{Existed: false}, nil
		}
		return InitTargetState{}, err
	}
	if !info.IsDir() {
		return InitTargetState{}, &CatalogExistsError{Path: catalogDir}
	}
	entries, err := os.ReadDir(catalogDir)
	if err != nil {
		return InitTargetState{}, err
	}
	if len(entries) > 0 {
		return InitTargetState{}, &CatalogExistsError{Path: catalogDir}
	}
	return InitTargetState{Existed: true}, nil
}

// CheckTargetEmpty observa el disco sin modificarlo y falla con *CatalogExistsError
// si catalogDir ya existe y no está vacío (o no es un directorio).
func CheckTargetEmpty(catalogDir string) error {
	_, err := ObserveInitTarget(catalogDir)
	return err
}

// PlanInit construye el plan puro (sin efectos) para crear un catálogo nuevo:
// directorios de entidades con .gitkeep, yoby.toml, git init y primer commit local.
func PlanInit(catalogDir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: catalogDir})

	for _, dir := range EntityDirs {
		p.Add(plan.MkdirStep{Path: filepath.Join(catalogDir, dir)})
	}

	p.Add(plan.GitInitStep{Dir: catalogDir})
	p.Add(plan.WriteFileStep{
		Path:    filepath.Join(catalogDir, "yoby.toml"),
		Content: fmt.Sprintf("format = %d\n", FormatVersion),
	})

	commitFiles := make([]string, 0, 1+len(EntityDirs))
	commitFiles = append(commitFiles, "yoby.toml")

	for _, dir := range EntityDirs {
		p.Add(plan.WriteFileStep{
			Path:    filepath.Join(catalogDir, dir, ".gitkeep"),
			Content: "",
		})
		commitFiles = append(commitFiles, dir+"/.gitkeep")
	}

	p.Add(plan.GitCommitStep{
		Dir:     catalogDir,
		Files:   commitFiles,
		Message: "chore: inicializar catálogo de yoby",
	})

	return p
}

// PlanClone construye el plan puro (sin efectos) para clonar un catálogo desde url.
func PlanClone(url, catalogDir string) plan.Plan {
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Dir(catalogDir)},
		plan.GitCloneStep{URL: url, Dir: catalogDir},
	)
	return p
}
