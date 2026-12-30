package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// ProjectLockOptions agrupa los parámetros de `yoby project lock <proyecto>`.
type ProjectLockOptions struct {
	Project string
	// Progress recibe el aviso de la descarga de la imagen; nil lo calla (--json).
	Progress io.Writer
}

// ProfileLockOptions agrupa los parámetros de `yoby profile lock`.
type ProfileLockOptions struct {
	// Progress recibe el aviso de la descarga de la imagen; nil lo calla (--json).
	Progress io.Writer
}

// LockResult describe el resultado de `yoby project lock` y `yoby profile lock`.
type LockResult struct {
	Project string             `json:"project,omitempty"`
	Path    string             `json:"path"`
	Status  catalog.LockStatus `json:"status"`
}

// Text devuelve la representación legible del resultado.
func (r LockResult) Text() string {
	switch r.Status {
	case catalog.LockCreated:
		return fmt.Sprintf("Lockfile %s creado", r.Path)
	case catalog.LockUpdated:
		return fmt.Sprintf("Lockfile %s actualizado", r.Path)
	case catalog.LockRemoved:
		return fmt.Sprintf("Lockfile %s borrado: la configuración no declara herramientas", r.Path)
	}
	return fmt.Sprintf("Lockfile %s sin cambios", r.Path)
}

// lockDeps centraliza las observaciones y el aplicador de los comandos de
// lockfile, para probarlos sin Docker.
type lockDeps struct {
	applier             planApplier
	dockerCheck         func(ctx context.Context) error
	dockerInspectImage  func(ctx context.Context, imageRef string) (string, error)
	dockerImageDetails  func(ctx context.Context, imageRef string) (local.ImageInfo, error)
	dockerReadImageFile func(ctx context.Context, imageRef, file string) ([]byte, error)
	tempDir             func() string
	ownerUID            int
	ownerGID            int
	publishedImage      string
	progress            io.Writer
	// afterResolve corre entre la resolución y el candado del proyecto
	// (pruebas de cambios concurrentes).
	afterResolve func()
}

func defaultLockDeps() lockDeps {
	return lockDeps{
		applier:             local.NewExecutor(),
		dockerCheck:         local.DockerCheckAvailable,
		dockerInspectImage:  local.DockerInspectImageID,
		dockerImageDetails:  local.DockerInspectImage,
		dockerReadImageFile: local.DockerReadImageFile,
		tempDir:             os.TempDir,
		ownerUID:            os.Getuid(),
		ownerGID:            os.Getgid(),
		publishedImage:      experience.PublishedImage,
	}
}

// ProjectLock fija las herramientas de un proyecto en projects/<id>/mise.lock.
func ProjectLock(ctx context.Context, opts ProjectLockOptions) (LockResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LockResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	deps := defaultLockDeps()
	deps.progress = opts.Progress
	return lockAt(ctx, paths.CatalogDir, paths.LocalFile, opts.Project, true, deps)
}

// ProfileLock fija las herramientas del perfil en profile/mise.lock.
func ProfileLock(ctx context.Context, opts ProfileLockOptions) (LockResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return LockResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	deps := defaultLockDeps()
	deps.progress = opts.Progress
	return lockAt(ctx, paths.CatalogDir, paths.LocalFile, "", false, deps)
}

// lockAt implementa los dos comandos (spec capas, "Comprobaciones antes de
// fijar herramientas"): catálogo y local.toml válidos, proyecto existente (solo
// con isProject), configuración existente e identidad de git; y Docker, la
// imagen y su contrato solo si la configuración declara herramientas.
func lockAt(ctx context.Context, catalogDir, localFile, projectArg string, isProject bool, deps lockDeps) (LockResult, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return LockResult{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return LockResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return LockResult{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}

	var layer catalog.MiseLayer
	var projectID catalog.ID
	result := LockResult{}
	fix := "yoby profile lock"
	if isProject {
		id, parseErr := catalog.ParseID(projectArg)
		proj, ok := cat.Projects()[id]
		if parseErr != nil || !ok {
			return LockResult{}, NewError(CategoryGeneral, "project.not_found",
				fmt.Sprintf("el proyecto %q no existe en el catálogo", projectArg))
		}
		// La capa efectiva: el TOML manual más la importación aprobada, la
		// misma que publica `open` (ADR-0019). No necesita el checkout.
		effective, err := effectiveProjectMise(proj, nil)
		if err != nil {
			return LockResult{}, err
		}
		layer = effective.Layer()
		projectID = id
		result.Project = id.String()
		fix = "yoby project lock " + id.String()
	} else {
		layer = cat.Profile().Mise()
	}
	result.Path = layer.LockPath()

	// Sin configuración no hay nada que fijar, salvo retirar el lockfile
	// huérfano de un proyecto cuya importación se retiró.
	orphan := isProject && !layer.Config().Exists() && layer.Lock().Exists()
	if !layer.Config().Exists() && !orphan {
		return LockResult{}, NewError(CategoryGeneral, "mise.no_config",
			fmt.Sprintf("no existe %s: declara ahí las herramientas antes de ejecutar `%s`", layer.ConfigPath(), fix))
	}
	if err := checkGitIdentityIn(ctx, catalogDir); err != nil {
		return LockResult{}, err
	}

	// Sin herramientas no hay nada que resolver: no se ejecuta Docker.
	var newLock []byte
	if layer.DeclaresTools() {
		newLock, err = resolveLock(ctx, layer, localCfg.Experience, deps)
		if err != nil {
			return LockResult{}, err
		}
	}

	if isProject {
		// Con el candado del proyecto que toma la confirmación de una
		// importación, se relee la capa efectiva: si sus herramientas
		// cambiaron mientras se resolvía, el lockfile no corresponde.
		if deps.afterResolve != nil {
			deps.afterResolve()
		}
		release, err := acquireProjectLock(projectID, os.Getuid())
		if err != nil {
			return LockResult{}, err
		}
		defer release()
		current, err := currentProjectMise(catalogDir, projectID)
		if err != nil {
			return LockResult{}, err
		}
		if !catalog.SameToolRequests(layer, current) {
			return LockResult{}, NewError(CategoryGeneral, "mise.lock_stale", fmt.Sprintf(
				"las herramientas de %s cambiaron mientras se fijaban; vuelve a ejecutar `%s`", projectID, fix))
		}
		layer = current
	}

	storePlan, status, err := catalog.PlanMiseLockStore(catalogDir, layer, newLock)
	if err != nil {
		return LockResult{}, WrapError(CategoryGeneral, "catalog.write_failed", err.Error(), err)
	}
	if len(storePlan.Steps) > 0 {
		if err := applyCatalogPlan(ctx, deps.applier, storePlan); err != nil {
			return LockResult{}, err
		}
	}
	result.Status = status
	return result, nil
}

// currentProjectMise relee el catálogo y devuelve la capa efectiva actual del
// proyecto.
func currentProjectMise(catalogDir string, id catalog.ID) (catalog.MiseLayer, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return catalog.MiseLayer{}, err
	}
	proj, ok := cat.Projects()[id]
	if !ok {
		return catalog.MiseLayer{}, NewError(CategoryGeneral, "project.not_found",
			fmt.Sprintf("el proyecto %q no existe en el catálogo", id))
	}
	effective, err := effectiveProjectMise(proj, nil)
	if err != nil {
		return catalog.MiseLayer{}, err
	}
	return effective.Layer(), nil
}

// resolveLock comprueba Docker y la imagen, y ejecuta `mise lock` en un
// contenedor efímero sobre una carpeta temporal (primera fase, ADR-0014).
// Devuelve el lockfile que generó mise.
func resolveLock(ctx context.Context, layer catalog.MiseLayer, channel config.ExperienceChannel, deps lockDeps) ([]byte, error) {
	if err := deps.dockerCheck(ctx); err != nil {
		return nil, mapContainerLookupError(err)
	}
	image, err := ensureExperienceImage(ctx, imageDeps{
		applier:   deps.applier,
		inspect:   deps.dockerInspectImage,
		details:   deps.dockerImageDetails,
		readFile:  deps.dockerReadImageFile,
		published: deps.publishedImage,
		progress:  deps.progress,
	}, channel)
	if err != nil {
		return nil, err
	}
	imageRef := image.Identity.Ref()

	// commands elige solo el nombre; el plan crea la carpeta, y el plan de
	// limpieza la borra siempre, después de leer el lockfile.
	tmpDir := filepath.Join(deps.tempDir(), "yoby-lock-"+randomSuffix())
	defer func() {
		_ = deps.applier.Apply(context.WithoutCancel(ctx), catalog.PlanMiseLockCleanup(tmpDir))
	}()

	resolvePlan, err := catalog.PlanMiseLockResolve(tmpDir, layer, imageRef, deps.ownerUID, deps.ownerGID)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "mise.lock_failed", err.Error(), err)
	}
	if err := deps.applier.Apply(ctx, resolvePlan); err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return nil, WrapError(CategoryGeneral, "docker.unavailable", formatWorkspaceApplyError(err), err)
		}
		diagnostic := formatWorkspaceApplyError(err)
		var cmdErr *local.CommandError
		if errors.As(err, &cmdErr) {
			if tail := cmdErr.Tail(layersDiagnosticLines); tail != "" {
				diagnostic = tail
			}
		}
		if usesPasswordStandIn(diagnostic) {
			return nil, lockUsesPassword(layer)
		}
		return nil, WrapError(CategoryGeneral, "mise.lock_failed", fmt.Sprintf(
			"mise no pudo resolver las herramientas de %s:\n%s\n"+
				"Sin GITHUB_TOKEN, GitHub limita las consultas sin autenticar; si el diagnóstico lo menciona, defínelo y vuelve a intentarlo.",
			layer.ConfigPath(), diagnostic), err)
	}

	data, err := os.ReadFile(catalog.MiseLockResultPath(tmpDir))
	if err != nil {
		return nil, WrapError(CategoryGeneral, "mise.lock_failed",
			fmt.Sprintf("mise lock terminó sin dejar el lockfile de %s: %v", layer.ConfigPath(), err), err)
	}
	if usesPasswordStandIn(string(data)) {
		return nil, lockUsesPassword(layer)
	}
	return data, nil
}

// usesPasswordStandIn dice si s cita la contraseña ficticia de los servicios:
// la versión de una herramienta depende de ella (ADR-0049).
func usesPasswordStandIn(s string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(catalog.ServicesPasswordStandIn))
}

func lockUsesPassword(layer catalog.MiseLayer) error {
	return NewError(CategoryGeneral, "mise.lock_failed", fmt.Sprintf(
		"la versión de una herramienta de %s depende de %s, que es distinta en cada workspace: no se puede fijar", layer.ConfigPath(), catalog.ServicesPasswordVar))
}

// applyCatalogPlan aplica un plan que modifica el catálogo y traduce sus
// errores como los demás comandos que lo modifican.
func applyCatalogPlan(ctx context.Context, applier planApplier, p plan.Plan) error {
	if err := applier.Apply(ctx, p); err != nil {
		if errors.Is(err, local.ErrMissingGitIdentity) {
			return WrapError(CategoryGeneral, "git.identity_missing", local.ErrMissingGitIdentity.Error(), err)
		}
		return WrapError(CategoryGeneral, "catalog.write_failed", formatWorkspaceApplyError(err), err)
	}
	return nil
}
