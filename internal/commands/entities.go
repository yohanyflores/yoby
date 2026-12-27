package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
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
	// GitName y GitEmail, si se piden, van juntos: la tabla [git] del perfil.
	GitName  *string
	GitEmail *string
}

// IdentityAddResult describe el resultado de yoby identity add.
type IdentityAddResult struct {
	ID   string   `json:"id"`
	Path string   `json:"path"`
	Keys []string `json:"keys,omitempty"`
	// Git es la identidad de git del perfil, si se pidió.
	Git *GitIdentitySummary `json:"git,omitempty"`
}

// GitIdentitySummary es la identidad de git de un perfil.
type GitIdentitySummary struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Text devuelve la representación legible de IdentityAddResult.
func (r IdentityAddResult) Text() string {
	text := fmt.Sprintf("Identidad %s registrada en %s", r.ID, r.Path)
	if len(r.Keys) > 0 {
		text += fmt.Sprintf(" (%d llave(s) en local.toml)", len(r.Keys))
	}
	if r.Git != nil {
		text += fmt.Sprintf("\n  Git: %s <%s>", r.Git.Name, r.Git.Email)
	}
	return text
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
	Labels     []string
	// SetIcon dice si se pidió Icon; sin él, el proyecto lleva el ícono por
	// defecto.
	SetIcon bool
	Icon    string
	// Check valida como el comando, con los mismos errores, sin escribir ni
	// commitear: el resultado dice lo que se crearía.
	Check bool
}

// ProjectCreateResult describe el resultado de yoby project create.
type ProjectCreateResult struct {
	ID           string               `json:"id"`
	Path         string               `json:"path"`
	Identities   []string             `json:"identities,omitempty"`
	Repositories []ProjectRepoSummary `json:"repositories,omitempty"`
	Labels       []string             `json:"labels,omitempty"`
	Icon         string               `json:"icon"`
}

// Text devuelve la representación legible de ProjectCreateResult.
func (r ProjectCreateResult) Text() string {
	return fmt.Sprintf("Proyecto %s creado en %s", r.ID, r.Path)
}

// loadValidCatalog carga el catálogo y traduce los errores al contrato de salida:
// código 3 (catalog.invalid) si el catálogo es inválido, código 1 si no existe o falla lectura.
func loadValidCatalog(catalogDir string) (catalog.Catalog, error) {
	cat, err := loadCatalog(catalogDir)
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
		return TargetAddResult{}, WrapError(CategoryGeneral, "target.invalid", err.Error(), err).WithDetails(fieldDetails("id"))
	}
	if _, exists := cat.Targets()[id]; exists {
		return TargetAddResult{}, NewError(CategoryGeneral, "target.exists", fmt.Sprintf("el target %q ya existe en el catálogo", id)).WithDetails(fieldDetails("id"))
	}
	if err := catalog.ValidateSSHAlias(opts.SSH); err != nil {
		return TargetAddResult{}, WrapError(CategoryGeneral, "target.invalid", err.Error(), err).WithDetails(fieldDetails("ssh"))
	}
	if opts.Root != "" {
		if err := config.ValidateAbsOrHome(opts.Root); err != nil {
			return TargetAddResult{}, WrapError(CategoryGeneral, "target.invalid", err.Error(), err).WithDetails(fieldDetails("root"))
		}
	}

	var localUpdate *localFileUpdate
	if opts.ThisMachine {
		prev, readErr := readOptionalFile(localFile)
		if readErr != nil {
			return TargetAddResult{}, WrapError(CategoryGeneral, "config.local_invalid", readErr.Error(), readErr)
		}
		updated, fmtErr := config.FormatDeclareThisTarget(prev, id.String(), orphanTarget(cat))
		if fmtErr != nil {
			var localErr *config.LocalConfigError
			if errors.As(fmtErr, &localErr) {
				return TargetAddResult{}, WrapError(CategoryGeneral, "config.local_invalid", fmtErr.Error(), fmtErr)
			}
			return TargetAddResult{}, WrapError(CategoryGeneral, "target.this_machine_conflict", fmtErr.Error(), fmtErr)
		}
		localUpdate = &localFileUpdate{
			path: localFile,
			next: updated,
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
	switch {
	case opts.GitName != nil && opts.GitEmail == nil:
		return IdentityAddResult{}, NewError(CategoryUsage, "cli.usage", "--git-name va con --git-email: indica los dos")
	case opts.GitEmail != nil && opts.GitName == nil:
		return IdentityAddResult{}, NewError(CategoryUsage, "cli.usage", "--git-email va con --git-name: indica los dos")
	}
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return IdentityAddResult{}, err
	}

	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return IdentityAddResult{}, WrapError(CategoryGeneral, "identity.invalid", err.Error(), err).WithDetails(fieldDetails("id"))
	}
	if _, exists := cat.Identities()[id]; exists {
		return IdentityAddResult{}, NewError(CategoryGeneral, "identity.exists", fmt.Sprintf("la identidad %q ya existe en el catálogo", id)).WithDetails(fieldDetails("id"))
	}
	content := catalog.FormatIdentityTOML(id)
	var gitSummary *GitIdentitySummary
	if opts.GitName != nil {
		git, err := catalog.ParseGitIdentity(*opts.GitName, *opts.GitEmail)
		if err != nil {
			return IdentityAddResult{}, WrapError(CategoryGeneral, "identity.invalid", err.Error(), err).WithDetails(fieldDetails("git"))
		}
		content += catalog.FormatIdentityGit(git)
		gitSummary = &GitIdentitySummary{Name: git.Name(), Email: git.Email()}
	}

	var localUpdate *localFileUpdate
	if len(opts.Keys) > 0 {
		if err := validateIdentityKeys(opts.Keys); err != nil {
			return IdentityAddResult{}, err
		}

		prev, readErr := readOptionalFile(localFile)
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
			path: localFile,
			next: updated,
		}
	}

	relPath := fmt.Sprintf("identities/%s.toml", id)
	commitMsg := fmt.Sprintf("feat(catalog): agregar identidad %s", id)

	if err := applyEntityAndLocal(ctx, catalogDir, relPath, content, commitMsg, localUpdate, applier); err != nil {
		return IdentityAddResult{}, err
	}

	return IdentityAddResult{
		ID:   id.String(),
		Path: filepath.Join(catalogDir, filepath.FromSlash(relPath)),
		Keys: slices.Clone(opts.Keys),
		Git:  gitSummary,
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

	repos, repoSummaries, err := parseProjectRepos(opts.Repos, nil)
	if err != nil {
		return ProjectCreateResult{}, err
	}

	labels, err := parseProjectLabels(opts.Labels)
	if err != nil {
		return ProjectCreateResult{}, err
	}
	var icon *catalog.Icon
	if opts.SetIcon {
		parsed, err := parseProjectIcon(opts.Icon)
		if err != nil {
			return ProjectCreateResult{}, err
		}
		icon = &parsed
	}

	relPath := projectFile(id)
	if !opts.Check {
		content := catalog.FormatProjectTOML(id, identIDs, repos, labels, icon)
		commitMsg := fmt.Sprintf("feat(catalog): crear proyecto %s", id)
		if err := applyEntityAndLocal(ctx, catalogDir, relPath, content, commitMsg, nil, applier); err != nil {
			return ProjectCreateResult{}, err
		}
	}

	return ProjectCreateResult{
		ID:           id.String(),
		Path:         filepath.Join(catalogDir, filepath.FromSlash(relPath)),
		Identities:   identStrs,
		Repositories: repoSummaries,
		Labels:       idStrings(labels),
		Icon:         effectiveIcon(id, icon).String(),
	}, nil
}

// CheckProjectRepos valida la lista de repositorios de un proyecto como
// `project create` y `project edit`: cada URL y que no se repita un nombre.
// existing son los nombres de las URLs que ya tenía el proyecto (url → name),
// que se conservan; vacío para uno nuevo. El manager la usa al agregar uno al
// formulario.
func CheckProjectRepos(repos []string, existing map[string]string) error {
	_, _, err := parseProjectRepos(repos, existing)
	return err
}

// parseProjectRepos lee los repositorios de un proyecto, en orden. Una URL que
// está en existing conserva su nombre; las demás toman el que se deduce. La
// unicidad se comprueba después de resolver los nombres.
func parseProjectRepos(raw []string, existing map[string]string) ([]catalog.Repository, []ProjectRepoSummary, error) {
	repos := make([]catalog.Repository, 0, len(raw))
	summaries := make([]ProjectRepoSummary, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, rawURL := range raw {
		repo, err := catalog.ParseRepository(existing[rawURL], rawURL)
		if err != nil {
			return nil, nil, WrapError(CategoryGeneral, "project.invalid_repo", err.Error(), err).WithDetails(fieldDetails("repositories"))
		}
		if seen[repo.Name()] {
			return nil, nil, NewError(CategoryGeneral, "project.invalid_repo",
				fmt.Sprintf("ya hay un repositorio %q", repo.Name())).WithDetails(fieldDetails("repositories"))
		}
		seen[repo.Name()] = true
		repos = append(repos, repo)
		summaries = append(summaries, ProjectRepoSummary{Name: repo.Name(), URL: repo.URL()})
	}
	return repos, summaries, nil
}

// orphanTarget dice si un this_target nombra un target que no está en el
// catálogo: pudo borrarse desde otro host y se reemplaza (ADR-0040). Uno que no
// es un identificador no es huérfano: es un error de local.toml.
func orphanTarget(cat catalog.Catalog) func(string) bool {
	return func(raw string) bool {
		id, err := catalog.ParseID(raw)
		if err != nil {
			return false
		}
		_, ok := cat.Targets()[id]
		return !ok
	}
}

type localFileUpdate struct {
	path string
	next []byte
}

// fieldDetails indica en `error.details.field` qué valor se rechazó, para que
// el manager muestre el error en su campo.
func fieldDetails(field string) map[string]string { return map[string]string{"field": field} }

func readOptionalFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return data, nil
}

// validateIdentityKeys comprueba que cada llave sea una ruta absoluta o con
// `~/` a un archivo que existe en esta máquina.
func validateIdentityKeys(keys []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return WrapError(CategoryGeneral, "config.paths_error", fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}
	for _, rawKey := range keys {
		if err := config.ValidateAbsOrHome(rawKey); err != nil {
			return WrapError(CategoryGeneral, "identity.invalid_key", err.Error(), err)
		}
		expanded := config.ExpandHome(rawKey, home)
		info, statErr := os.Stat(expanded)
		if statErr != nil {
			return WrapError(CategoryGeneral, "identity.key_not_found",
				fmt.Sprintf("no existe la llave %q (%s)", rawKey, expanded), statErr)
		}
		if info.IsDir() {
			return NewError(CategoryGeneral, "identity.invalid_key",
				fmt.Sprintf("la ruta de llave %q es un directorio, no un archivo", rawKey))
		}
	}
	return nil
}

// applyEntityAndLocal arma un único plan puro (entidad + local.toml atómico opcional + commit)
// y lo ejecuta mediante applier, delegando todo el deshacer al ejecutor (ADR-0009).
func applyEntityAndLocal(
	ctx context.Context,
	catalogDir, relPath, content, commitMsg string,
	localUpd *localFileUpdate,
	applier planApplier,
) error {
	var localPath, localContent string
	if localUpd != nil {
		localPath = localUpd.path
		localContent = string(localUpd.next)
	}

	p, err := catalog.PlanWriteEntityAndLocal(catalogDir, catalog.FileWrite{
		RelPath: relPath,
		Content: content,
	}, localPath, localContent, commitMsg)
	if err != nil {
		return WrapError(CategoryGeneral, "catalog.write_plan_failed", err.Error(), err)
	}

	return applyCatalogPlan(ctx, applier, p)
}

// loadCatalog es el validador común del catálogo (catalog validate, init al
// clonar y loadValidCatalog): catalog.Load más los identificadores de agente
// que reserva yoby (los incorporados y las carpetas con las que chocarían), que
// el catálogo no conoce (ADR-0015). Los problemas de los dos se informan juntos.
func loadCatalog(catalogDir string) (catalog.Catalog, error) {
	return catalog.LoadReservingAgents(catalogDir, agent.ReservedIDs())
}
