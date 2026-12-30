package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

var errExperienceManagementDir = errors.New("carpeta .yoby inválida")

// readStoredExperience lee el registro de la experiencia del workspace por el
// puerto del target.
func readStoredExperience(port targetPort, dir string, id catalog.ID) (experience.Record, error) {
	data, err := port.ReadExperienceRecord(dir)
	if err != nil {
		return experience.Record{}, invalidWorkspaceExperience(id, err)
	}
	if data == nil {
		return experience.Record{}, nil
	}
	record, err := experience.ParseRecord(data)
	if err != nil {
		return experience.Record{}, invalidWorkspaceExperience(id, err)
	}
	return record, nil
}

func experienceRecordPath(dir string) string {
	return filepath.Join(dir, ".yoby", "experience.json")
}

func invalidWorkspaceExperience(id catalog.ID, err error) error {
	return WrapError(CategoryGeneral, "workspace.invalid", fmt.Sprintf("experiencia de %s: %v", id, err), err)
}

func writeWorkspaceExperience(ctx context.Context, applier planApplier, dir string, record experience.Record) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	var p plan.Plan
	p.Add(plan.WriteFileStep{Path: experienceRecordPath(dir), Content: string(data) + "\n", Perm: 0o600, Atomic: true})
	return applier.Apply(ctx, p)
}

func observeWorkspaceContainers(ctx context.Context, deps openDeps, project, dir string, id catalog.ID) ([]local.ContainerInfo, error) {
	port := deps.port()
	infos, err := port.DockerFindContainers(ctx, map[string]string{
		workspace.LabelComposeProject: project,
		workspace.LabelComposeService: workspace.ComposeService,
	})
	if err != nil {
		return nil, mapContainerLookupError(err)
	}
	expected := filepath.Join(dir, "repositories")
	for _, info := range infos {
		owns, err := ownsWorkspaceContainer(port, info, expected)
		if err != nil {
			return nil, err
		}
		if !owns {
			return nil, NewError(CategoryGeneral, "workspace.foreign_container",
				fmt.Sprintf("el contenedor %s del proyecto %s pertenece a otra raíz del workspace %s", info.ID, project, id))
		}
	}
	return infos, nil
}

// rejectUnsafeMounts rechaza los contenedores del workspace, en marcha o
// detenidos, que montan una carpeta dentro de otra que montan con escritura,
// como los creados antes del ADR-0022: arrancarlos haría que Docker volviera a
// resolver una fuente que el contenedor pudo reemplazar por un enlace. Solo lo
// usan `open` y `lane open`, que arrancan el contenedor, antes de aplicar
// ningún paso; `open --recreate` lo reemplaza sin arrancarlo.
func rejectUnsafeMounts(containers []local.ContainerInfo, id catalog.ID) error {
	for _, info := range containers {
		var binds []workspace.BindMount
		for _, m := range info.Mounts {
			if m.Type == "bind" {
				binds = append(binds, workspace.BindMount{Source: m.Source, Target: m.Destination, Writable: m.RW})
			}
		}
		nested := workspace.NestedMounts(binds)
		if len(nested) == 0 {
			continue
		}
		targets := make([]string, 0, len(nested))
		for _, m := range nested {
			targets = append(targets, fmt.Sprintf("%s (%s)", m.Target, m.Source))
		}
		return NewError(CategoryGeneral, "workspace.unsafe_mounts", fmt.Sprintf(
			"el contenedor %s de %s monta %s dentro de otra carpeta que monta con escritura; ejecuta `yoby open %s --recreate`",
			info.ID, id, strings.Join(targets, ", "), id))
	}
	return nil
}

// ownsWorkspaceContainer dice si el contenedor monta repositories. Un error
// (por ejemplo, el corte de SSH) no es «no»: vuelve tal cual.
func ownsWorkspaceContainer(port targetPort, container local.ContainerInfo, repositories string) (bool, error) {
	for _, mount := range container.Mounts {
		if mount.Type == "bind" && mount.Destination == workspace.ContainerRepositoriesDir {
			return port.MountMatches(mount.Source, repositories)
		}
	}
	return false, nil
}

// hasValidLanesMount comprueba que el contenedor monte `/workspace/lanes`
// como bind escribible cuyo origen real coincide con `lanes/` de workspaceDir.
func hasValidLanesMount(port targetPort, container local.ContainerInfo, workspaceDir string) (bool, error) {
	return hasWritableMount(port, container, filepath.Join(workspaceDir, "lanes"), workspace.ContainerLanesDir)
}

// hasWritableMount dice si el contenedor monta source con escritura en dest.
func hasWritableMount(port targetPort, container local.ContainerInfo, source, dest string) (bool, error) {
	for _, mount := range container.Mounts {
		if mount.Type == "bind" && mount.Destination == dest {
			if !mount.RW {
				return false, nil
			}
			return port.MountMatches(mount.Source, source)
		}
	}
	return false, nil
}

// checkLanesMount comprueba el bind mount `/workspace/lanes` tanto en los
// metadatos de Docker como, si el contenedor está en marcha, comparando la
// identidad (`dev:ino`) de la carpeta en el host y dentro del contenedor para
// detectar montajes obsoletos tras reemplazar `lanes/` en el host.
func checkLanesMount(ctx context.Context, deps openDeps, container local.ContainerInfo, workspaceDir string, wsID catalog.ID) error {
	lanesDir := filepath.Join(workspaceDir, "lanes")
	port := deps.port()
	valid, err := hasValidLanesMount(port, container, workspaceDir)
	if err != nil {
		return err
	}
	if !valid {
		return NewError(CategoryGeneral, "lane.mount_missing", fmt.Sprintf(
			"el contenedor de %s no monta %s de forma escribible desde %s; ejecuta `yoby open %s --recreate`",
			wsID, workspace.ContainerLanesDir, lanesDir, wsID))
	}
	if !container.Running {
		return nil
	}
	wantID, ok, err := port.DirIdentity(lanesDir)
	if cut := findTransport(err); cut != nil {
		return cut
	}
	if err != nil {
		return WrapError(CategoryGeneral, "lane.mount_missing", fmt.Sprintf(
			"el montaje %s del contenedor de %s apunta a un directorio inexistente u obsoleto de %s; ejecuta `yoby open %s --recreate`",
			workspace.ContainerLanesDir, wsID, lanesDir, wsID), err)
	}
	if !ok {
		return nil
	}
	gotOut, execErr := port.DockerExec(ctx, container.ID, workspace.ContainerRemoteUser, "", nil,
		"stat", "-c", "%d:%i", workspace.ContainerLanesDir)
	if errors.Is(execErr, errNoDockerExec) {
		return nil
	}
	if execErr != nil {
		if errors.Is(execErr, local.ErrDockerUnavailable) {
			return WrapError(CategoryGeneral, "docker.unavailable", execErr.Error(), execErr)
		}
		return WrapError(CategoryGeneral, "lane.mount_missing", fmt.Sprintf(
			"no se pudo verificar el montaje activo %s en el contenedor de %s; ejecuta `yoby open %s --recreate`",
			workspace.ContainerLanesDir, wsID, wsID), execErr)
	}
	if strings.TrimSpace(gotOut) != wantID {
		return NewError(CategoryGeneral, "lane.mount_missing", fmt.Sprintf(
			"el montaje %s del contenedor de %s apunta a un directorio obsoleto de %s; ejecuta `yoby open %s --recreate`",
			workspace.ContainerLanesDir, wsID, lanesDir, wsID))
	}
	return nil
}

func observeWorkspaceReposFormat(port targetPort, rootDir string, wsID catalog.ID) (workspace.WorkspaceReposFormat, error) {
	format, err := port.ObserveReposFormat(rootDir, wsID)
	if err != nil {
		if errors.Is(err, workspace.ErrCheckoutSymlink) {
			return workspace.WorkspaceReposFormat{}, WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return workspace.WorkspaceReposFormat{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	return format, nil
}

func inspectContainerImageLabels(ctx context.Context, deps openDeps, imageID string, cached experienceImage) (map[string]string, error) {
	if cached.Identity.ID() != "" && imageID == cached.Identity.ID() {
		return cached.Labels, nil
	}
	details, err := deps.port().DockerImageDetails(ctx, imageID)
	if err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return nil, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		if errors.Is(err, local.ErrDockerImageMissing) {
			return nil, nil
		}
		return nil, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}
	return details.Labels, nil
}

func checkOpenLanesCompatibility(ctx context.Context, deps openDeps, rootDir string, wsID catalog.ID, wsDir string, format workspace.WorkspaceReposFormat, selected experienceImage, existing *local.ContainerInfo, recreate bool) error {
	worktrees, code, err := worktreeCompatCode(deps.port(), rootDir, wsID, format)
	if err != nil {
		return err
	}
	if format.UsesRelativeWorktrees {
		if !experience.SupportsRelativeWorktrees(selected.Labels) {
			return NewError(CategoryGeneral, code, fmt.Sprintf(
				"la experiencia %s de %s no admite worktrees relativos usados por %s; ejecuta `yoby experience upgrade %s`",
				selected.Identity.Ref(), wsID, strings.Join(format.RelativeRepos, ", "), wsID))
		}
		if !recreate && existing != nil {
			existingLabels, err := inspectContainerImageLabels(ctx, deps, existing.ImageID, selected)
			if err != nil {
				return err
			}
			if !experience.SupportsRelativeWorktrees(existingLabels) {
				return NewError(CategoryGeneral, code, fmt.Sprintf(
					"el contenedor actual de %s usa una experiencia (%s) incompatible con los worktrees relativos de %s; ejecuta `yoby open %s --recreate`",
					wsID, existing.ImageID, strings.Join(format.RelativeRepos, ", "), wsID))
			}
		}
	}
	if format.HasRegisteredLanes && !recreate && existing != nil {
		if err := checkLanesMount(ctx, deps, *existing, wsDir, wsID); err != nil {
			return err
		}
	}
	if worktrees && !recreate && existing != nil {
		return checkWorktreesMountOf(deps.port(), *existing, wsDir, wsID)
	}
	return nil
}

func checkAttachLanesCompatibility(ctx context.Context, deps openDeps, rootDir, wsDir string, wsID catalog.ID, ready local.ContainerInfo) error {
	port := deps.port()
	if err := port.CheckWorkspacePaths(rootDir, wsID); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceLink) {
			return WrapError(CategoryGeneral, "workspace.symlink", err.Error(), err)
		}
		return WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	format, err := observeWorkspaceReposFormat(port, rootDir, wsID)
	if err != nil {
		return err
	}
	worktrees, code, err := worktreeCompatCode(port, rootDir, wsID, format)
	if err != nil {
		return err
	}
	if format.UsesRelativeWorktrees {
		readyLabels, err := inspectContainerImageLabels(ctx, deps, ready.ImageID, experienceImage{})
		if err != nil {
			return err
		}
		if !experience.SupportsRelativeWorktrees(readyLabels) {
			fix := fmt.Sprintf("ejecuta `yoby experience upgrade %s`", wsID)
			if stored, readErr := readStoredExperience(port, wsDir, wsID); readErr == nil &&
				stored.Current().ID() != "" && stored.Current().ID() != ready.ImageID {
				storedLabels, storedErr := inspectContainerImageLabels(ctx, deps, stored.Current().ID(), experienceImage{})
				if storedErr != nil {
					return storedErr
				}
				if experience.SupportsRelativeWorktrees(storedLabels) {
					fix = fmt.Sprintf("ejecuta `yoby open %s --recreate`", wsID)
				}
			}
			return NewError(CategoryGeneral, code, fmt.Sprintf(
				"el contenedor actual de %s usa una experiencia (%s) incompatible con los worktrees relativos de %s; %s",
				wsID, ready.ImageID, strings.Join(format.RelativeRepos, ", "), fix))
		}
	}
	if format.HasRegisteredLanes {
		if err := checkLanesMount(ctx, deps, ready, wsDir, wsID); err != nil {
			return err
		}
	}
	if worktrees {
		return checkWorktreesMountOf(port, ready, wsDir, wsID)
	}
	return nil
}

func workspaceExperienceForOpen(ctx context.Context, deps imageDeps, channel config.ExperienceChannel, wsID catalog.ID, stored experience.Record, existing *local.ContainerInfo) (experienceImage, error) {
	if stored.Current().ID() != "" {
		return loadStoredExperience(ctx, deps, wsID, stored.Current())
	}
	if existing == nil {
		return ensureExperienceImage(ctx, deps, channel)
	}
	src := experience.Image{Ref: existing.ImageRef, Local: existing.ImageRef == experience.LocalImageRef}
	details, err := deps.details(ctx, existing.ImageID)
	if err != nil {
		return experienceImage{}, mapWorkspaceImageError(wsID, existing.ImageID, err, deps.targetFlag)
	}
	adopted, err := experience.ResolveIdentity(existing.ImageID, src, details.RepoDigests)
	if err != nil {
		return experienceImage{}, mapImageError(err, src)
	}
	return validateWorkspaceExperience(wsID, adopted, details.Labels, deps.targetFlag)
}

func loadStoredExperience(ctx context.Context, deps imageDeps, wsID catalog.ID, stored experience.Identity) (experienceImage, error) {
	id := stored.ID()
	details, err := deps.details(ctx, id)
	if errors.Is(err, local.ErrDockerImageMissing) && stored.Digest() != "" {
		published := experience.Image{Ref: stored.Digest()}
		if err := pullExperienceImage(ctx, deps, published); err != nil {
			return experienceImage{}, err
		}
		id, err = deps.inspect(ctx, stored.Digest())
		if err == nil {
			details, err = deps.details(ctx, id)
		}
	}
	if err != nil {
		return experienceImage{}, mapWorkspaceImageError(wsID, stored.Ref(), err, deps.targetFlag)
	}
	identity, err := experience.ParseIdentity(id, stored.Digest())
	if err != nil {
		return experienceImage{}, mapImageError(err, experience.Image{Ref: stored.Ref()})
	}
	return validateWorkspaceExperience(wsID, identity, details.Labels, deps.targetFlag)
}

func validateWorkspaceExperience(wsID catalog.ID, identity experience.Identity, labels map[string]string, targetFlag string) (experienceImage, error) {
	if err := checkImageContract(experience.Image{Ref: identity.Ref()}, labels); err != nil {
		return experienceImage{}, WrapError(CategoryGeneral, "experience.image_incompatible",
			fmt.Sprintf("la experiencia %s de %s es incompatible; ejecuta `yoby experience upgrade %s%s`", identity.Ref(), wsID, wsID, targetFlag), err)
	}
	return experienceImage{Identity: identity, Labels: labels}, nil
}

// mapWorkspaceImageError traduce el fallo de leer la imagen de un workspace.
// targetFlag repite el target en la sugerencia, en un target remoto.
func mapWorkspaceImageError(wsID catalog.ID, reference string, err error, targetFlag string) error {
	if errors.Is(err, local.ErrDockerImageMissing) {
		return WrapError(CategoryGeneral, "experience.image_missing",
			fmt.Sprintf("falta la experiencia %s de %s; ejecuta `yoby experience upgrade %s%s`", reference, wsID, wsID, targetFlag), err)
	}
	return mapImageError(err, experience.Image{Ref: reference})
}

// anotherExperienceAvailable solo usa el pin de yoby y el almacén local.
func anotherExperienceAvailable(ctx context.Context, deps openDeps, channel config.ExperienceChannel, current experience.Identity) bool {
	image, err := experience.Resolve(experience.Channel(channel), deps.publishedImage)
	if err != nil {
		return false
	}
	if image.Pull == experience.PullIfMissing {
		target, err := experience.ResolveIdentity(current.ID(), image, nil)
		return err == nil && target.Digest() != "" && target.Digest() != current.Digest()
	}
	id, err := deps.port().DockerInspectImageID(ctx, image.Ref)
	return err == nil && id != current.ID()
}

type laneGitImage struct {
	ID     string
	Ref    string
	Labels map[string]string
}

// resolveLaneGitImage resuelve la imagen del contenedor de Git para `lane list`,
// `diff`, `apply`, `close` y `attach --lane` mirando solo el Docker local:
//  1. La experiencia registrada en `.yoby/experience.json`, por su ID.
//  2. Si no hay registro, la imagen del contenedor propio del workspace
//     observado con `observeWorkspaceContainers`.
//  3. Si no hay ninguna, `experience.image_missing` sugiriendo `yoby open <ws>`.
//
// Nunca descarga imágenes, nunca llama `observeExperienceVersions` y solo exige
// la capacidad `relative-worktrees`, no el contrato completo del motor.
func resolveLaneGitImage(
	ctx context.Context,
	deps openDeps,
	project string,
	wsDir string,
	wsID catalog.ID,
	existing *local.ContainerInfo,
	containersObserved bool,
) (laneGitImage, error) {
	port := deps.port()
	if !containersObserved {
		if err := port.DockerCheck(ctx); err != nil {
			return laneGitImage{}, mapContainerLookupError(err)
		}
	}

	stored, err := readStoredExperience(port, wsDir, wsID)
	if err != nil {
		return laneGitImage{}, err
	}

	var (
		imageID   string
		imageRef  string
		hasDigest bool
	)
	if cur := stored.Current(); cur.ID() != "" {
		imageID = cur.ID()
		imageRef = cur.Ref()
		hasDigest = cur.Digest() != ""
	} else {
		if !containersObserved {
			containers, err := observeWorkspaceContainers(ctx, deps, project, wsDir, wsID)
			if err != nil {
				return laneGitImage{}, err
			}
			existing = pickCurrentContainer(containers)
		}
		if existing == nil || strings.TrimSpace(existing.ImageID) == "" {
			return laneGitImage{}, NewError(CategoryGeneral, "experience.image_missing",
				fmt.Sprintf("el workspace %s no tiene experiencia registrada ni contenedor; ejecuta `yoby open %s` primero", wsID, wsID))
		}
		imageID = existing.ImageID
		imageRef = existing.ImageID
		if existing.ImageRef != "" {
			src := experience.Image{Ref: existing.ImageRef, Local: existing.ImageRef == experience.LocalImageRef}
			if adopted, adoptErr := experience.ResolveIdentity(existing.ImageID, src, nil); adoptErr == nil && adopted.Digest() != "" {
				hasDigest = true
				imageRef = adopted.Ref()
			}
		}
	}

	details, err := port.DockerImageDetails(ctx, imageID)
	if err != nil {
		if errors.Is(err, local.ErrDockerUnavailable) {
			return laneGitImage{}, WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
		}
		if errors.Is(err, local.ErrDockerImageMissing) {
			if hasDigest {
				return laneGitImage{}, WrapError(CategoryGeneral, "experience.image_missing",
					fmt.Sprintf("falta la experiencia %s de %s en Docker; ejecuta `yoby open %s` para recuperarla", imageRef, wsID, wsID), err)
			}
			return laneGitImage{}, WrapError(CategoryGeneral, "experience.image_missing",
				fmt.Sprintf("falta la experiencia %s de %s en Docker; ejecuta `yoby experience upgrade %s`", imageRef, wsID, wsID), err)
		}
		return laneGitImage{}, WrapError(CategoryGeneral, "docker.error", err.Error(), err)
	}

	if !experience.SupportsRelativeWorktrees(details.Labels) {
		return laneGitImage{}, NewError(CategoryGeneral, "lane.git_incompatible", fmt.Sprintf(
			"la experiencia %s de %s no admite worktrees relativos; ejecuta `yoby experience upgrade %s`",
			imageRef, wsID, wsID))
	}

	return laneGitImage{
		ID:     imageID,
		Ref:    imageRef,
		Labels: details.Labels,
	}, nil
}

// worktreeCompatCode dice si el workspace tiene worktrees y con qué código
// falla la comprobación de los worktrees relativos de open y attach:
// worktree.git_incompatible si tiene worktrees y ninguna lane, y si no,
// lane.git_incompatible (ADR-0046).
func worktreeCompatCode(port targetPort, rootDir string, wsID catalog.ID, format workspace.WorkspaceReposFormat) (bool, string, error) {
	dirs, err := port.ListWorktreeDirs(rootDir, wsID)
	if err != nil {
		return false, "", err
	}
	if len(dirs) > 0 && !format.HasRegisteredLanes {
		return true, "worktree.git_incompatible", nil
	}
	return len(dirs) > 0, "lane.git_incompatible", nil
}

// checkWorktreesMountOf falla con worktree.needs_recreate si el contenedor
// no monta worktrees/ con escritura (ADR-0046).
func checkWorktreesMountOf(port targetPort, container local.ContainerInfo, wsDir string, wsID catalog.ID) error {
	ok, err := hasWritableMount(port, container, filepath.Join(wsDir, "worktrees"), workspace.ContainerWorktreesDir)
	if cut := findTransport(err); cut != nil {
		return cut
	}
	if err != nil || !ok {
		return WrapError(CategoryGeneral, "worktree.needs_recreate", fmt.Sprintf(
			"el contenedor de %s no monta %s con escritura y el workspace tiene worktrees; recréalo con `yoby open %s --recreate`",
			wsID, workspace.ContainerWorktreesDir, wsID), err)
	}
	return nil
}
