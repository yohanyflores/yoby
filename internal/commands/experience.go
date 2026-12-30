package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// ExperienceOptions describe una revisión o aplicación sobre los workspaces
// nombrados. Sin nombres, upgrade considera los del target de la operación.
type ExperienceOptions struct {
	Workspaces []string
	// Target es el target de --target; vacío, la máquina actual.
	Target   string
	Yes      bool
	Progress io.Writer
	// SourceOnly devuelve solo la experiencia actual de cada workspace, sin
	// resolver ni descargar la de destino: la consulta del control (ADR-0045).
	// No va con Yes ni con la vuelta atrás.
	SourceOnly bool
}

// ExperienceWorkspaceResult describe las imágenes y el contenedor de un
// workspace durante una actualización o vuelta a la imagen anterior.
type ExperienceWorkspaceResult struct {
	Workspace   string                     `json:"workspace"`
	Status      string                     `json:"status"`
	Source      *experience.Identity       `json:"source"`
	Destination *experience.Identity       `json:"destination"`
	Diff        *experience.Diff           `json:"diff,omitempty"`
	Conflicts   ProfileExperienceConflicts `json:"conflicts"`
	Container   *ExperienceContainer       `json:"container"`
	Error       *Error                     `json:"error,omitempty"`
}

// ExperienceContainer describe el contenedor que eliminaría la aplicación.
type ExperienceContainer struct {
	ID      string `json:"id"`
	Running bool   `json:"running"`
}

// ExperienceResult informa la revisión o el resultado de la aplicación del lote.
type ExperienceResult struct {
	Workspaces    []ExperienceWorkspaceResult `json:"workspaces"`
	DeletedImages []string                    `json:"deleted_images"`
	Warnings      []string                    `json:"warnings"`
}

const (
	ExperienceUpToDate = "up_to_date"
	ExperiencePending  = "pending"
	ExperienceUpdated  = "updated"
	ExperienceFailed   = "failed"
)

type experienceContext struct {
	catalog  catalog.Catalog
	channel  config.ExperienceChannel
	target   target.Resolved
	selected []catalog.ID
}

// loadExperienceContext hace las comprobaciones hasta los permisos de la
// raíz. El target y los workspaces nombrados se validan antes de conectarse
// (design.md decisión 11). El llamador cierra deps.target.
func loadExperienceContext(ctx context.Context, catalogDir, localFile, rawTarget string, names []string, deps *openDeps) (experienceContext, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return experienceContext{}, err
	}
	cfg, err := config.LoadLocal(localFile)
	if err != nil {
		return experienceContext{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if cfg, err = catalog.ValidateLocalRefs(cat, cfg); err != nil {
		return experienceContext{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	targetID, resolvedTarget, err := resolveTargetFlag(cat, cfg, rawTarget)
	if err != nil {
		return experienceContext{}, err
	}
	selected := make(map[catalog.ID]bool)
	workspaces := cat.Workspaces()
	if len(names) == 0 {
		for _, ws := range workspaces {
			if ws.Target() == targetID {
				selected[ws.ID()] = true
			}
		}
	}
	for _, name := range names {
		id, err := catalog.ParseID(name)
		if err != nil {
			return experienceContext{}, unknownExperienceWorkspace(name)
		}
		if _, ok := workspaces[id]; !ok {
			return experienceContext{}, unknownExperienceWorkspace(name)
		}
		selected[id] = true
	}
	ids := slices.SortedFunc(maps.Keys(selected), func(a, b catalog.ID) int {
		return strings.Compare(a.String(), b.String())
	})
	for _, id := range ids {
		if other := workspaces[id].Target(); other != targetID {
			return experienceContext{}, NewError(CategoryGeneral, "workspace.other_target", fmt.Sprintf(
				"el workspace %q está en el target %q, no en %q; usa `--target %s`", id, other, targetID, other))
		}
	}
	port, resolved, err := connectAnyTarget(ctx, resolvedTarget, deps.localTarget())
	if err != nil {
		return experienceContext{}, err
	}
	deps.target = port
	root := resolved.RootDir
	obs, err := port.ObserveTarget(root, root)
	if err != nil {
		return experienceContext{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	if err := workspace.ValidateRootObservation(root, obs.RootExists, obs.RootIsDir, obs.RootPerm); err != nil {
		code := "workspace.invalid_root"
		if errors.Is(err, workspace.ErrInsecureRoot) {
			code = "workspace.insecure_root"
		}
		return experienceContext{}, WrapError(CategoryGeneral, code, err.Error(), err)
	}
	return experienceContext{catalog: cat, channel: cfg.Experience, target: resolved, selected: ids}, nil
}

func unknownExperienceWorkspace(name string) error {
	return NewError(CategoryGeneral, "workspace.not_found", fmt.Sprintf("el workspace %q no existe en el catálogo", name))
}

func checkExperienceDocker(ctx context.Context, deps openDeps) error {
	port := deps.port()
	if err := port.DockerCheck(ctx); err != nil {
		return mapContainerLookupError(err)
	}
	if err := port.DockerCheckCompose(ctx); err != nil {
		if errors.Is(err, local.ErrDockerComposeUnavailable) {
			return WrapError(CategoryGeneral, "docker.compose_unavailable", err.Error(), err)
		}
		return mapContainerLookupError(err)
	}
	return nil
}

func experienceImageDeps(deps openDeps, progress io.Writer) imageDeps {
	return portImageDeps(deps.port(), deps.publishedImage, progress)
}

type workspaceExperienceChange struct {
	root      string
	dir       string
	id        catalog.ID
	project   string
	stored    experience.Record
	effective experience.Record
	observed  *local.ContainerInfo
	output    ExperienceWorkspaceResult
}

func (c *workspaceExperienceChange) fail(err error) {
	c.output.Status = ExperienceFailed
	if typed, ok := AsError(err); ok {
		c.output.Error = typed
	} else {
		c.output.Error = WrapError(CategoryGeneral, "experience.apply_failed", err.Error(), err)
	}
}

func reviewWorkspaceExperience(ctx context.Context, deps openDeps, work *workspaceExperienceChange) error {
	stored, err := readStoredExperience(deps.port(), work.dir, work.id)
	if err != nil {
		return err
	}
	infos, err := observeWorkspaceContainers(ctx, deps, work.project, work.dir, work.id)
	if err != nil {
		return err
	}
	work.stored = stored
	work.observed = pickCurrentContainer(infos)
	var adopted experience.Identity
	if work.observed != nil {
		work.output.Container = &ExperienceContainer{ID: work.observed.ID, Running: work.observed.Running}
		if stored.Current().ID() == "" {
			observed := work.observed
			src := experience.Image{Ref: observed.ImageRef, Local: observed.ImageRef == experience.LocalImageRef}
			// Sin detalles, la identidad se resuelve sin digest; un corte
			// no se degrada así.
			info, err := deps.port().DockerImageDetails(ctx, observed.ImageID)
			if cut := findTransport(err); cut != nil {
				return cut
			}
			adopted, err = experience.ResolveIdentity(observed.ImageID, src, info.RepoDigests)
			if err != nil {
				return mapImageError(err, src)
			}
		}
	}
	work.effective = experience.EffectiveRecord(stored, adopted)
	if current := work.effective.Current(); current.ID() != "" {
		work.output.Source = &current
	}
	return nil
}

func observeExperienceOrigin(ctx context.Context, deps imageDeps, id string) (experience.Metadata, error) {
	details, err := deps.details(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return experience.Metadata{}, ctx.Err()
		}
		if cut := findTransport(err); cut != nil {
			return experience.Metadata{}, cut
		}
		return experience.Metadata{}, nil
	}
	versions, err := observeExperienceVersions(ctx, deps, id)
	if !errors.Is(err, local.ErrDockerTemporaryContainerCleanup) && errors.Is(err, local.ErrDockerUnavailable) {
		return metadataForDiff(details.Labels, nil), nil
	}
	if err != nil {
		return experience.Metadata{}, err
	}
	return metadataForDiff(details.Labels, versions), nil
}

func metadataForDiff(labels map[string]string, versions map[string][]string) experience.Metadata {
	var tools []string
	if _, ok := labels[experience.ToolsLabel]; ok {
		tools = append([]string{}, experience.Tools(labels)...)
	}
	return experience.Metadata{Contract: labels[experience.ContractLabel], Tools: tools, Versions: versions}
}

func checkExperienceDestinationCompatibility(port targetPort, rootDir string, wsID catalog.ID, destination experienceImage) error {
	format, err := observeWorkspaceReposFormat(port, rootDir, wsID)
	if err != nil {
		return err
	}
	if format.UsesRelativeWorktrees && !experience.SupportsRelativeWorktrees(destination.Labels) {
		return NewError(CategoryGeneral, "experience.image_incompatible", fmt.Sprintf(
			"la imagen de destino %s no admite los worktrees relativos usados en %s (%s)",
			destination.Identity.Ref(), wsID, strings.Join(format.RelativeRepos, ", ")))
	}
	return nil
}

func describeExperienceChange(ctx context.Context, port targetPort, deps imageDeps, rootDir string, cat catalog.Catalog, change *workspaceExperienceChange, destination experienceImage, rollback bool) error {
	change.output.Destination = &destination.Identity
	if err := checkExperienceDestinationCompatibility(port, rootDir, change.id, destination); err != nil {
		return err
	}
	// Los choques se informan también con el workspace al día: open fallaría
	// igual con esa imagen, y con --yes bloquean el lote.
	change.output.Conflicts = detectProfileExperienceConflicts(cat.Profile(), destination.Labels)
	if !rollback && (change.output.Source == nil || change.output.Source.ID() == destination.Identity.ID()) {
		change.output.Status = ExperienceUpToDate
		return nil
	}
	origin, err := observeExperienceOrigin(ctx, deps, change.output.Source.ID())
	if err != nil {
		return mapContainerLookupError(err)
	}
	diff := experience.Compare(origin, metadataForDiff(destination.Labels, destination.Versions))
	change.output.Diff = &diff
	change.output.Status = ExperiencePending
	return nil
}

func experienceOutput(changes []workspaceExperienceChange) ExperienceResult {
	result := ExperienceResult{
		Workspaces:    make([]ExperienceWorkspaceResult, 0, len(changes)),
		DeletedImages: []string{}, Warnings: []string{},
	}
	for _, change := range changes {
		result.Workspaces = append(result.Workspaces, change.output)
	}
	return result
}

// ExperienceUpgrade revisa la experiencia actual de yoby para los workspaces y,
// con confirmación, la registra.
func ExperienceUpgrade(ctx context.Context, opts ExperienceOptions) (ExperienceResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ExperienceResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return experienceChangeAt(ctx, paths.CatalogDir, paths.LocalFile, opts, false, defaultOpenDeps())
}

// ExperienceRollback revisa o aplica el intercambio con la imagen anterior.
func ExperienceRollback(ctx context.Context, opts ExperienceOptions) (ExperienceResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ExperienceResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return experienceChangeAt(ctx, paths.CatalogDir, paths.LocalFile, opts, true, defaultOpenDeps())
}

func experienceChangeAt(ctx context.Context, catalogDir, localFile string, opts ExperienceOptions, rollback bool, deps openDeps) (_ ExperienceResult, err error) {
	if rollback && len(opts.Workspaces) != 1 {
		return ExperienceResult{}, NewError(CategoryUsage, "experience.rollback_workspace", "indica un workspace para volver a su experiencia anterior")
	}
	defer func() { err = preferTransport(err) }()
	scope, err := loadExperienceContext(ctx, catalogDir, localFile, opts.Target, opts.Workspaces, &deps)
	if deps.target != nil {
		defer deps.target.Close()
	}
	if err != nil {
		return ExperienceResult{}, err
	}
	if opts.Yes {
		release, err := takeExperienceWorkspaceLocks(deps, scope.selected)
		if err != nil {
			return ExperienceResult{}, err
		}
		defer release()
	}
	if err := checkExperienceDocker(ctx, deps); err != nil {
		return ExperienceResult{}, err
	}
	imageIO := experienceImageDeps(deps, opts.Progress)
	imageIO.targetFlag = targetFlagSuffix(opts.Target)
	changes, reviewErr := collectExperienceChanges(ctx, scope, deps, opts.Yes)
	if reviewErr != nil {
		result := experienceOutput(changes)
		return result, experienceReviewError(reviewErr, result)
	}
	if rollback && changes[0].output.Error != nil {
		result := experienceOutput(changes)
		return result, experienceReviewError(changes[0].output.Error, result)
	}
	if opts.SourceOnly && !rollback && !opts.Yes {
		return experienceOutput(changes), nil
	}
	var destination experienceImage
	if rollback {
		destination, err = rollbackDestination(ctx, imageIO, &changes[0])
	} else {
		destination, err = ensureExperienceImage(ctx, imageIO, scope.channel)
	}
	if err != nil {
		if rollback {
			changes[0].fail(err)
		}
		result := experienceOutput(changes)
		return result, experienceReviewError(err, result)
	}
	var firstReviewErr error
	for i := range changes {
		change := &changes[i]
		if change.output.Error != nil {
			continue
		}
		err := describeExperienceChange(ctx, deps.port(), imageIO, scope.target.RootDir, scope.catalog, change, destination, rollback)
		if err != nil {
			change.fail(err)
			if change.output.Error != nil && (change.output.Error.Code == "docker.unavailable" || change.output.Error.Code == "docker.error") {
				result := experienceOutput(changes)
				return result, experienceReviewError(err, result)
			}
			if firstReviewErr == nil {
				firstReviewErr = err
			}
		}
	}
	if !opts.Yes {
		result := experienceOutput(changes)
		if firstReviewErr != nil {
			return result, experienceReviewError(firstReviewErr, result)
		}
		return result, nil
	}
	if (rollback || len(changes) == 1) && firstReviewErr != nil {
		result := experienceOutput(changes)
		return result, experienceReviewError(firstReviewErr, result)
	}
	return applyExperienceChanges(ctx, deps, scope, changes, destination, rollback)
}

func collectExperienceChanges(ctx context.Context, scope experienceContext, deps openDeps, applying bool) ([]workspaceExperienceChange, error) {
	changes := make([]workspaceExperienceChange, 0, len(scope.selected))
	var firstError error
	for _, id := range scope.selected {
		change := workspaceExperienceChange{
			id: id, root: scope.target.RootDir, dir: scope.target.WorkspaceDir(id), project: workspace.ComposeProjectName(deps.port().Info().UID, id),
			output: ExperienceWorkspaceResult{Workspace: id.String(), Status: ExperiencePending},
		}
		if err := reviewWorkspaceExperience(ctx, deps, &change); err != nil {
			change.fail(err)
			perWorkspace := applying && (change.output.Error.Code == "workspace.foreign_container" || errors.Is(err, errExperienceManagementDir))
			if firstError == nil && !perWorkspace {
				firstError = change.output.Error
			}
		}
		changes = append(changes, change)
	}
	return changes, firstError
}

func experienceReviewError(err error, result ExperienceResult) error {
	if typed, ok := AsError(err); ok {
		return WrapError(typed.Category, typed.Code, typed.Message, err).WithDetails(result)
	}
	return WrapError(CategoryGeneral, "experience.review_failed", err.Error(), err).WithDetails(result)
}

func rollbackDestination(ctx context.Context, deps imageDeps, change *workspaceExperienceChange) (experienceImage, error) {
	previous := change.stored.Previous()
	if previous.ID() == "" {
		return experienceImage{}, NewError(CategoryGeneral, "experience.no_previous",
			fmt.Sprintf("%s no tiene una experiencia anterior", change.id))
	}
	change.output.Destination = &previous
	image, err := loadStoredExperience(ctx, deps, change.id, previous)
	if typed, ok := AsError(err); ok && typed.Code == "experience.image_incompatible" {
		return experienceImage{}, WrapError(CategoryGeneral, typed.Code, fmt.Sprintf(
			"no se puede volver a %s en %s con esta versión de yoby", previous.Ref(), change.id), err)
	}
	if err != nil {
		return experienceImage{}, err
	}
	image.Versions, err = observeExperienceVersions(ctx, deps, image.Identity.ID())
	if err != nil {
		return experienceImage{}, mapContainerLookupError(err)
	}
	return image, nil
}
