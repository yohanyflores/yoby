package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// TargetAddOptions agrupa los parámetros de yoby target add.
type TargetAddOptions struct {
	ID          string
	SSH         string
	Root        string
	ThisMachine bool
}

// TargetAddResult describe el resultado de yoby target add.
type TargetAddResult struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	SSH         string `json:"ssh,omitempty"`
	Root        string `json:"root"`
	ThisMachine bool   `json:"this_machine"`
}

// Text devuelve la representación legible de TargetAddResult.
func (r TargetAddResult) Text() string {
	if r.ThisMachine {
		return fmt.Sprintf("Target %s registrado en %s (marcado como esta máquina)", r.ID, r.Path)
	}
	return fmt.Sprintf("Target %s registrado en %s", r.ID, r.Path)
}

// IdentityAddOptions agrupa los parámetros de yoby identity add.
type IdentityAddOptions struct {
	ID   string
	Keys []string
}

// IdentityAddResult describe el resultado de yoby identity add.
type IdentityAddResult struct {
	ID   string   `json:"id"`
	Path string   `json:"path"`
	Keys []string `json:"keys,omitempty"`
}

// Text devuelve la representación legible de IdentityAddResult.
func (r IdentityAddResult) Text() string {
	if len(r.Keys) > 0 {
		return fmt.Sprintf("Identidad %s registrada en %s (%d llave(s) en local.toml)", r.ID, r.Path, len(r.Keys))
	}
	return fmt.Sprintf("Identidad %s registrada en %s", r.ID, r.Path)
}

// ProjectRepoSummary resume un repositorio creado en un proyecto.
type ProjectRepoSummary struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ProjectCreateOptions agrupa los parámetros de yoby project create.
type ProjectCreateOptions struct {
	ID         string
	Identities []string
	Repos      []string
}

// ProjectCreateResult describe el resultado de yoby project create.
type ProjectCreateResult struct {
	ID           string               `json:"id"`
	Path         string               `json:"path"`
	Identities   []string             `json:"identities,omitempty"`
	Repositories []ProjectRepoSummary `json:"repositories,omitempty"`
}

// Text devuelve la representación legible de ProjectCreateResult.
func (r ProjectCreateResult) Text() string {
	return fmt.Sprintf("Proyecto %s creado en %s", r.ID, r.Path)
}

// loadValidCatalog carga el catálogo y traduce los errores al contrato de salida:
// código 3 (catalog.invalid) si el catálogo es inválido, código 1 si no existe o falla lectura.
func loadValidCatalog(catalogDir string) (catalog.Catalog, error) {
	cat, err := catalog.Load(catalogDir)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			return catalog.Catalog{}, WrapError(CategoryGeneral, "catalog.not_found", err.Error(), err)
		}
		var valErr *catalog.ValidationError
		if errors.As(err, &valErr) {
			return catalog.Catalog{}, WrapError(CategoryCatalogInvalid, "catalog.invalid", valErr.Error(), valErr).
				WithDetails(valErr.Problems)
		}
		return catalog.Catalog{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	return cat, nil
}

// checkGitIdentityIn verifica user.name y user.email antes de modificar el catálogo.
func checkGitIdentityIn(ctx context.Context, catalogDir string) error {
	if err := local.CheckGitIdentityIn(ctx, catalogDir); err != nil {
		if errors.Is(err, local.ErrMissingGitIdentity) {
			return WrapError(CategoryGeneral, "git.identity_missing", local.ErrMissingGitIdentity.Error(), err)
		}
		return WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
	}
	return nil
}

// preflightCatalogMutation ejecuta las comprobaciones comunes de todo comando que
// modifica el catálogo: catálogo previamente válido (código 3 si no) e identidad git (código 1).
func preflightCatalogMutation(ctx context.Context, catalogDir string) (catalog.Catalog, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return catalog.Catalog{}, err
	}
	if err := checkGitIdentityIn(ctx, catalogDir); err != nil {
		return catalog.Catalog{}, err
	}
	return cat, nil
}

// TargetAdd registra un target nuevo en el catálogo por defecto y opcionalmente
// actualiza this_target en local.toml.
func TargetAdd(ctx context.Context, opts TargetAddOptions) (TargetAddResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return TargetAddResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return TargetAddAt(ctx, paths.CatalogDir, paths.LocalFile, opts)
}

// TargetAddAt registra un target en catalogDir y opcionalmente en localFile.
func TargetAddAt(ctx context.Context, catalogDir, localFile string, opts TargetAddOptions) (TargetAddResult, error) {
	return targetAddAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
}

func targetAddAt(ctx context.Context, catalogDir, localFile string, opts TargetAddOptions, applier planApplier) (TargetAddResult, error) {
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return TargetAddResult{}, err
	}

	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return TargetAddResult{}, WrapError(CategoryGeneral, "target.invalid", err.Error(), err)
	}
	if _, exists := cat.Targets()[id]; exists {
		return TargetAddResult{}, NewError(CategoryGeneral, "target.exists", fmt.Sprintf("el target %q ya existe en el catálogo", id))
	}
	if opts.Root != "" && !config.IsAbsOrHome(opts.Root) {
		return TargetAddResult{}, NewError(CategoryGeneral, "target.invalid", fmt.Sprintf("la raíz %q debe ser absoluta o empezar con ~/", opts.Root))
	}

	var localUpdate *localFileUpdate
	if opts.ThisMachine {
		prev, existed, readErr := readOptionalFile(localFile)
		if readErr != nil {
			return TargetAddResult{}, WrapError(CategoryGeneral, "config.local_invalid", readErr.Error(), readErr)
		}
		updated, fmtErr := config.FormatSetThisTarget(prev, id.String())
		if fmtErr != nil {
			var localErr *config.LocalConfigError
			if errors.As(fmtErr, &localErr) {
				return TargetAddResult{}, WrapError(CategoryGeneral, "config.local_invalid", fmtErr.Error(), fmtErr)
			}
			return TargetAddResult{}, WrapError(CategoryGeneral, "target.this_machine_conflict", fmtErr.Error(), fmtErr)
		}
		localUpdate = &localFileUpdate{
			path:    localFile,
			existed: existed,
			prev:    prev,
			next:    updated,
		}
	}

	relPath := fmt.Sprintf("targets/%s.toml", id)
	content := catalog.FormatTargetTOML(id, opts.SSH, opts.Root)
	commitMsg := fmt.Sprintf("feat(catalog): agregar target %s", id)

	if err := applyEntityAndLocal(ctx, catalogDir, relPath, content, commitMsg, localUpdate, applier); err != nil {
		return TargetAddResult{}, err
	}

	effectiveRoot := opts.Root
	if effectiveRoot == "" {
		effectiveRoot = catalog.DefaultTargetRoot
	}
	return TargetAddResult{
		ID:          id.String(),
		Path:        filepath.Join(catalogDir, filepath.FromSlash(relPath)),
		SSH:         opts.SSH,
		Root:        effectiveRoot,
		ThisMachine: opts.ThisMachine,
	}, nil
}

// IdentityAdd registra una identidad nueva en el catálogo por defecto y opcionalmente
// guarda sus llaves en local.toml.
func IdentityAdd(ctx context.Context, opts IdentityAddOptions) (IdentityAddResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return IdentityAddResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return IdentityAddAt(ctx, paths.CatalogDir, paths.LocalFile, opts)
}

// IdentityAddAt registra una identidad en catalogDir y opcionalmente sus llaves en localFile.
func IdentityAddAt(ctx context.Context, catalogDir, localFile string, opts IdentityAddOptions) (IdentityAddResult, error) {
	return identityAddAt(ctx, catalogDir, localFile, opts, local.NewExecutor())
}

func identityAddAt(ctx context.Context, catalogDir, localFile string, opts IdentityAddOptions, applier planApplier) (IdentityAddResult, error) {
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return IdentityAddResult{}, err
	}

	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return IdentityAddResult{}, WrapError(CategoryGeneral, "identity.invalid", err.Error(), err)
	}
	if _, exists := cat.Identities()[id]; exists {
		return IdentityAddResult{}, NewError(CategoryGeneral, "identity.exists", fmt.Sprintf("la identidad %q ya existe en el catálogo", id))
	}

	var localUpdate *localFileUpdate
	if len(opts.Keys) > 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			return IdentityAddResult{}, WrapError(CategoryGeneral, "config.paths_error", fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
		}
		for _, rawKey := range opts.Keys {
			if !config.IsAbsOrHome(rawKey) {
				return IdentityAddResult{}, NewError(CategoryGeneral, "identity.invalid_key",
					fmt.Sprintf("la ruta de llave %q debe ser absoluta o empezar con ~/", rawKey))
			}
			expanded := config.ExpandHome(rawKey, home)
			info, statErr := os.Stat(expanded)
			if statErr != nil {
				return IdentityAddResult{}, WrapError(CategoryGeneral, "identity.key_not_found",
					fmt.Sprintf("no existe la llave %q (%s)", rawKey, expanded), statErr)
			}
			if info.IsDir() {
				return IdentityAddResult{}, NewError(CategoryGeneral, "identity.invalid_key",
					fmt.Sprintf("la ruta de llave %q es un directorio, no un archivo", rawKey))
			}
		}

		prev, existed, readErr := readOptionalFile(localFile)
		if readErr != nil {
			return IdentityAddResult{}, WrapError(CategoryGeneral, "config.local_invalid", readErr.Error(), readErr)
		}
		updated, fmtErr := config.FormatAddIdentityKeys(prev, id.String(), opts.Keys)
		if fmtErr != nil {
			var localErr *config.LocalConfigError
			if errors.As(fmtErr, &localErr) {
				return IdentityAddResult{}, WrapError(CategoryGeneral, "config.local_invalid", fmtErr.Error(), fmtErr)
			}
			return IdentityAddResult{}, WrapError(CategoryGeneral, "identity.keys_exist", fmtErr.Error(), fmtErr)
		}
		localUpdate = &localFileUpdate{
			path:    localFile,
			existed: existed,
			prev:    prev,
			next:    updated,
		}
	}

	relPath := fmt.Sprintf("identities/%s.toml", id)
	content := catalog.FormatIdentityTOML(id)
	commitMsg := fmt.Sprintf("feat(catalog): agregar identidad %s", id)

	if err := applyEntityAndLocal(ctx, catalogDir, relPath, content, commitMsg, localUpdate, applier); err != nil {
		return IdentityAddResult{}, err
	}

	return IdentityAddResult{
		ID:   id.String(),
		Path: filepath.Join(catalogDir, filepath.FromSlash(relPath)),
		Keys: slices.Clone(opts.Keys),
	}, nil
}

// ProjectCreate crea un proyecto nuevo en el catálogo por defecto.
func ProjectCreate(ctx context.Context, opts ProjectCreateOptions) (ProjectCreateResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectCreateResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return ProjectCreateAt(ctx, paths.CatalogDir, opts)
}

// ProjectCreateAt crea un proyecto nuevo en catalogDir.
func ProjectCreateAt(ctx context.Context, catalogDir string, opts ProjectCreateOptions) (ProjectCreateResult, error) {
	return projectCreateAt(ctx, catalogDir, opts, local.NewExecutor())
}

func projectCreateAt(ctx context.Context, catalogDir string, opts ProjectCreateOptions, applier planApplier) (ProjectCreateResult, error) {
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return ProjectCreateResult{}, err
	}

	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return ProjectCreateResult{}, WrapError(CategoryGeneral, "project.invalid", err.Error(), err)
	}
	if _, exists := cat.Projects()[id]; exists {
		return ProjectCreateResult{}, NewError(CategoryGeneral, "project.exists", fmt.Sprintf("el proyecto %q ya existe en el catálogo", id))
	}

	identIDs := make([]catalog.ID, 0, len(opts.Identities))
	identStrs := make([]string, 0, len(opts.Identities))
	for _, rawIdent := range opts.Identities {
		identID, err := catalog.ParseID(rawIdent)
		if err != nil {
			return ProjectCreateResult{}, NewError(CategoryGeneral, "project.invalid_identity",
				fmt.Sprintf("la identidad %q no existe en el catálogo", rawIdent))
		}
		if _, ok := cat.Identities()[identID]; !ok {
			return ProjectCreateResult{}, NewError(CategoryGeneral, "project.invalid_identity",
				fmt.Sprintf("la identidad %q no existe en el catálogo", rawIdent))
		}
		if !slices.Contains(identIDs, identID) {
			identIDs = append(identIDs, identID)
			identStrs = append(identStrs, identID.String())
		}
	}

	repos := make([]catalog.Repository, 0, len(opts.Repos))
	repoSummaries := make([]ProjectRepoSummary, 0, len(opts.Repos))
	seenRepoNames := make(map[string]bool, len(opts.Repos))
	for _, rawURL := range opts.Repos {
		repo, err := catalog.ParseRepository("", rawURL)
		if err != nil {
			return ProjectCreateResult{}, WrapError(CategoryGeneral, "project.invalid_repo", err.Error(), err)
		}
		if seenRepoNames[repo.Name()] {
			return ProjectCreateResult{}, NewError(CategoryGeneral, "project.invalid_repo",
				fmt.Sprintf("nombre de repositorio repetido %q", repo.Name()))
		}
		seenRepoNames[repo.Name()] = true
		repos = append(repos, repo)
		repoSummaries = append(repoSummaries, ProjectRepoSummary{
			Name: repo.Name(),
			URL:  repo.URL(),
		})
	}

	relPath := fmt.Sprintf("projects/%s/project.toml", id)
	content := catalog.FormatProjectTOML(id, identIDs, repos)
	commitMsg := fmt.Sprintf("feat(catalog): crear proyecto %s", id)

	if err := applyEntityAndLocal(ctx, catalogDir, relPath, content, commitMsg, nil, applier); err != nil {
		return ProjectCreateResult{}, err
	}

	return ProjectCreateResult{
		ID:           id.String(),
		Path:         filepath.Join(catalogDir, filepath.FromSlash(relPath)),
		Identities:   identStrs,
		Repositories: repoSummaries,
	}, nil
}

type localFileUpdate struct {
	path    string
	existed bool
	prev    []byte
	next    []byte
}

func readOptionalFile(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

// applyEntityAndLocal aplica la creación de un archivo de entidad en el catálogo,
// opcionalmente actualiza local.toml, y realiza el commit local como último paso.
// Si cualquier paso falla, deshace el archivo de entidad (y sus directorios nuevos)
// y restaura o elimina local.toml según su estado previo.
func applyEntityAndLocal(
	ctx context.Context,
	catalogDir, relPath, content, commitMsg string,
	localUpd *localFileUpdate,
	applier planApplier,
) error {
	fullPlan, err := catalog.PlanWriteFiles(catalogDir, []catalog.FileWrite{{
		RelPath: relPath,
		Content: content,
	}}, commitMsg)
	if err != nil {
		return WrapError(CategoryGeneral, "catalog.write_plan_failed", err.Error(), err)
	}

	// Separar los pasos previos al commit del commit final para mantener
	// atomicidad entre el archivo del catálogo y local.toml.
	var writePlan, commitPlan plan.Plan
	for _, s := range fullPlan.Steps {
		if s.Kind() == plan.KindGitCommit {
			commitPlan.Add(s)
		} else {
			writePlan.Add(s)
		}
	}

	fullPath := filepath.Join(catalogDir, filepath.FromSlash(relPath))
	// Registrar qué directorios padres del archivo todavía no existen dentro de catalogDir.
	createdDirs := missingParentDirs(catalogDir, fullPath)

	cleanupEntity := func() error {
		var errs []error
		if err := os.Remove(fullPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
		// Borrar en orden inverso (del más profundo al más cercano a catalogDir) solo si quedaron vacíos.
		for i := len(createdDirs) - 1; i >= 0; i-- {
			if err := os.Remove(createdDirs[i]); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}

	rollbackLocal := func() error {
		if localUpd == nil {
			return nil
		}
		if localUpd.existed {
			return config.WriteLocalAtomic(localUpd.path, localUpd.prev)
		}
		if err := os.Remove(localUpd.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}

	if err := applier.Apply(ctx, writePlan); err != nil {
		cleanErr := cleanupEntity()
		return mutationFailure("catalog.write_failed", err, cleanErr, fullPath)
	}

	if localUpd != nil {
		if err := config.WriteLocalAtomic(localUpd.path, localUpd.next); err != nil {
			cleanErr := cleanupEntity()
			return mutationFailure("config.local_write_failed", err, cleanErr, fullPath)
		}
	}

	if err := applier.Apply(ctx, commitPlan); err != nil {
		cleanErr := errors.Join(cleanupEntity(), rollbackLocal())
		if errors.Is(err, local.ErrMissingGitIdentity) {
			return mutationFailure("git.identity_missing", local.ErrMissingGitIdentity, cleanErr, fullPath)
		}
		return mutationFailure("catalog.commit_failed", err, cleanErr, fullPath)
	}

	return nil
}

func missingParentDirs(rootDir, filePath string) []string {
	cleanRoot := filepath.Clean(rootDir)
	var missing []string
	for cur := filepath.Dir(filePath); cur != cleanRoot && cur != "." && cur != string(filepath.Separator); cur = filepath.Dir(cur) {
		if !strings.HasPrefix(cur, cleanRoot+string(filepath.Separator)) {
			break
		}
		if _, err := os.Stat(cur); errors.Is(err, os.ErrNotExist) {
			missing = append(missing, cur)
		}
	}
	slices.Reverse(missing)
	return missing
}

func mutationFailure(code string, cause, cleanupErr error, path string) *Error {
	if cleanupErr == nil {
		return WrapError(CategoryGeneral, code, cause.Error(), cause)
	}
	return WrapError(CategoryGeneral, code,
		fmt.Sprintf("%v (además, falló la limpieza de %s: %v)", cause, path, cleanupErr),
		errors.Join(cause, cleanupErr))
}
