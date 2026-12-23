package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

type planApplier interface {
	Apply(ctx context.Context, p plan.Plan) error
}

// InitResult describe el resultado de yoby init [url].
type InitResult struct {
	Path   string `json:"path"`
	Cloned bool   `json:"cloned"`
	URL    string `json:"url,omitempty"`
}

// Text devuelve la representación legible del resultado de init.
func (r InitResult) Text() string {
	if r.Cloned {
		return fmt.Sprintf("Catálogo clonado desde %s en %s", r.URL, r.Path)
	}
	return fmt.Sprintf("Catálogo inicializado en %s", r.Path)
}

// ValidateCounts resume la cantidad de entidades válidas encontradas en el catálogo.
type ValidateCounts struct {
	Identities int `json:"identities"`
	Targets    int `json:"targets"`
	Projects   int `json:"projects"`
	Workspaces int `json:"workspaces"`
}

// ValidateResult describe el resultado exitoso de yoby catalog validate.
type ValidateResult struct {
	Valid  bool           `json:"valid"`
	Path   string         `json:"path"`
	Format int            `json:"format"`
	Counts ValidateCounts `json:"counts"`
	// Warnings son las referencias huérfanas de local.toml, que se ignoran
	// (ADR-0040).
	Warnings []string `json:"warnings,omitempty"`
}

// Text devuelve la representación legible de una validación exitosa.
func (r ValidateResult) Text() string {
	text := fmt.Sprintf("Catálogo válido en %s (formato %d)", r.Path, r.Format)
	for _, w := range r.Warnings {
		text += "\nAviso: local.toml: " + w
	}
	return text
}

// InitCatalog crea un catálogo nuevo en la ubicación XDG por defecto, o lo clona
// desde url si se indica, validándolo al terminar.
func InitCatalog(ctx context.Context, url string) (InitResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return InitResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return InitCatalogAt(ctx, paths.CatalogDir, url)
}

// InitCatalogAt crea o clona un catálogo en catalogDir aplicando el plan con el ejecutor local.
func InitCatalogAt(ctx context.Context, catalogDir, url string) (InitResult, error) {
	return initCatalogAt(ctx, catalogDir, url, local.NewExecutor())
}

func initCatalogAt(ctx context.Context, catalogDir, url string, applier planApplier) (InitResult, error) {
	state, err := catalog.ObserveInitTarget(catalogDir)
	if err != nil {
		if errors.Is(err, catalog.ErrCatalogExists) {
			return InitResult{}, WrapError(CategoryGeneral, "catalog.exists", err.Error(), err)
		}
		return InitResult{}, WrapError(CategoryGeneral, "catalog.check_failed", err.Error(), err)
	}

	cleanup := func() error {
		return local.CleanupCatalogDir(catalogDir, state.Existed)
	}

	url = strings.TrimSpace(url)

	if url == "" {
		if err := local.CheckGitIdentity(ctx); err != nil {
			if errors.Is(err, local.ErrMissingGitIdentity) {
				return InitResult{}, WrapError(CategoryGeneral, "git.identity_missing", local.ErrMissingGitIdentity.Error(), err)
			}
			return InitResult{}, WrapError(CategoryGeneral, "catalog.init_failed", err.Error(), err)
		}

		p := catalog.PlanInit(catalogDir)
		if err := applier.Apply(ctx, p); err != nil {
			cleanupErr := cleanup()
			if errors.Is(err, local.ErrMissingGitIdentity) {
				return InitResult{}, initFailure("git.identity_missing", local.ErrMissingGitIdentity.Error(), err, cleanupErr, catalogDir)
			}
			return InitResult{}, initFailure("catalog.init_failed", describeFailedStep(err, "inicializar el catálogo"), err, cleanupErr, catalogDir)
		}
		return InitResult{Path: catalogDir, Cloned: false}, nil
	}

	// Git corre desde `/`, así que un origen local relativo se resuelve aquí
	// contra la carpeta actual (ADR-0021).
	cloneURL, _, _, err := absoluteLocalOrigin(url, os.Getwd)
	if err != nil {
		return InitResult{}, WrapError(CategoryGeneral, "catalog.clone_failed", err.Error(), err)
	}
	p := catalog.PlanClone(cloneURL, catalogDir)
	if err := applier.Apply(ctx, p); err != nil {
		cleanupErr := cleanup()
		return InitResult{}, initFailure("catalog.clone_failed", describeFailedStep(err, "clonar el catálogo desde "+local.RedactCredentials(url)), err, cleanupErr, catalogDir)
	}

	if _, err := loadCatalog(catalogDir); err != nil {
		if cleanupErr := cleanup(); cleanupErr != nil {
			// El catálogo clonado es inválido y además no se pudo eliminar: lo que
			// queda a medias es lo más urgente, así que se informa como fallo general.
			return InitResult{}, initFailure("catalog.init_failed", "el catálogo clonado no es válido: "+err.Error(), err, cleanupErr, catalogDir)
		}
		var valErr *catalog.ValidationError
		if errors.As(err, &valErr) {
			return InitResult{}, WrapError(CategoryCatalogInvalid, "catalog.invalid", valErr.Error(), valErr).
				WithDetails(valErr.Problems)
		}
		return InitResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}

	return InitResult{Path: catalogDir, Cloned: true, URL: local.RedactCredentials(url)}, nil
}

// initFailure arma el error de un yoby init que falló después de empezar a
// modificar el disco. summary explica la causa en términos del usuario. Si la
// limpieza salió bien, informa que no quedó nada creado; si falló, informa la
// causa original y la ruta que quedó a medias, con la indicación de borrarla a mano.
func initFailure(code, summary string, cause, cleanupErr error, catalogDir string) *Error {
	if cleanupErr == nil {
		return WrapError(CategoryGeneral, code,
			fmt.Sprintf("%s. No quedó nada creado en %s.", summary, catalogDir), cause)
	}
	return WrapError(CategoryGeneral, code,
		fmt.Sprintf("%s. Además, no se pudo eliminar lo que se había creado (%v): quedó a medias %s; bórrala a mano antes de volver a ejecutar yoby init.",
			summary, cleanupErr, catalogDir),
		errors.Join(cause, cleanupErr))
}

// describeFailedStep traduce un fallo del ejecutor a una frase para el usuario,
// sin exponer el índice ni la descripción interna del paso del plan.
func describeFailedStep(err error, action string) string {
	var stepErr *local.StepError
	if !errors.As(err, &stepErr) {
		return fmt.Sprintf("no se pudo %s: %v", action, err)
	}
	what := "no se pudo " + action
	if stepErr.Step != nil {
		switch stepErr.Step.Kind() {
		case plan.KindGitCommit:
			what = "no se pudo crear el primer commit del catálogo"
		case plan.KindGitInit:
			what = "no se pudo inicializar el repositorio git del catálogo"
		case plan.KindGitClone:
			what = "no se pudo clonar el repositorio del catálogo"
		case plan.KindMkdir, plan.KindWriteFile:
			what = "no se pudieron crear los archivos del catálogo"
		}
	}
	return fmt.Sprintf("%s: %v", what, stepErr.Err)
}

// ValidateCatalog valida local.toml (opcional) y el catálogo ubicado en la ruta XDG por defecto.
func ValidateCatalog() (ValidateResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ValidateResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return ValidateCatalogAt(paths.CatalogDir, paths.LocalFile)
}

// ValidateCatalogAt valida el catálogo en catalogDir y después localFile (opcional)
// junto con sus referencias al catálogo.
func ValidateCatalogAt(catalogDir, localFile string) (ValidateResult, error) {
	cat, err := loadCatalog(catalogDir)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			return ValidateResult{}, WrapError(CategoryGeneral, "catalog.not_found", err.Error(), err)
		}
		var valErr *catalog.ValidationError
		if errors.As(err, &valErr) {
			return ValidateResult{}, WrapError(CategoryCatalogInvalid, "catalog.invalid", valErr.Error(), valErr).
				WithDetails(valErr.Problems)
		}
		return ValidateResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}

	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return ValidateResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if _, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return ValidateResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}

	return ValidateResult{
		Warnings: catalog.LocalOrphans(cat, localCfg),
		Valid:    true,
		Path:     catalogDir,
		Format:   cat.Format(),
		Counts: ValidateCounts{
			Identities: len(cat.Identities()),
			Targets:    len(cat.Targets()),
			Projects:   len(cat.Projects()),
			Workspaces: len(cat.Workspaces()),
		},
	}, nil
}

// WriteCatalogFilesAt aplica un plan de escritura y commit local únicamente sobre
// los archivos indicados, sin ejecutar push ni pull.
func WriteCatalogFilesAt(ctx context.Context, catalogDir string, files []catalog.FileWrite, message string) error {
	p, err := catalog.PlanWriteFiles(catalogDir, files, message)
	if err != nil {
		return WrapError(CategoryGeneral, "catalog.write_plan_failed", err.Error(), err)
	}
	if err := local.NewExecutor().Apply(ctx, p); err != nil {
		if errors.Is(err, local.ErrMissingGitIdentity) {
			return WrapError(CategoryGeneral, "git.identity_missing", local.ErrMissingGitIdentity.Error(), err)
		}
		return WrapError(CategoryGeneral, "catalog.write_failed", err.Error(), err)
	}
	return nil
}
