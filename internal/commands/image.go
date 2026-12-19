package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// imageDeps son las observaciones y el aplicador que necesitan los comandos que
// usan la imagen de experiencia (ADR-0016), para probarlos sin Docker.
type imageDeps struct {
	applier  planApplier
	inspect  func(ctx context.Context, imageRef string) (string, error)
	details  func(ctx context.Context, imageRef string) (local.ImageInfo, error)
	readFile func(ctx context.Context, imageRef, file string) ([]byte, error)
	// published es la imagen que esta versión de yoby trae fijada
	// (experience.PublishedImage); los tests la cambian.
	published string
	// progress recibe el aviso de la descarga, que puede tardar minutos; nil
	// lo calla (con --json).
	progress io.Writer
	// targetFlag repite el target en las sugerencias (" --target <id>"),
	// en un target remoto; vacío en la máquina actual.
	targetFlag string
}

// experienceImage es la imagen de experiencia lista para usar: presente en el
// Docker del target y compatible con esta versión de yoby.
type experienceImage struct {
	Identity experience.Identity
	Labels   map[string]string
	Versions map[string][]string
}

// portImageDeps arma las dependencias de la imagen con el puerto del target.
func portImageDeps(port targetPort, published string, progress io.Writer) imageDeps {
	return imageDeps{
		applier:   port,
		inspect:   port.DockerInspectImageID,
		details:   port.DockerImageDetails,
		readFile:  port.DockerReadImageFile,
		published: published,
		progress:  progress,
	}
}

const experienceLockfile = "/etc/mise/mise.lock"

// ensureExperienceImage resuelve la imagen del canal de local.toml, la descarga
// si su política lo pide y comprueba que cumple el contrato (spec experiencia).
// Una imagen fijada por digest que ya está presente no se vuelve a descargar, y
// la del canal local nunca se descarga.
func ensureExperienceImage(ctx context.Context, deps imageDeps, channel config.ExperienceChannel) (experienceImage, error) {
	img, err := experience.Resolve(experience.Channel(channel), deps.published)
	if err != nil {
		return experienceImage{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}

	// Con PullAlways se descarga sin mirar antes; si no, se descarga solo si
	// falta, y el id de la imagen presente sirve tal cual.
	var id string
	pull := img.Pull == experience.PullAlways
	if !pull {
		id, err = deps.inspect(ctx, img.Ref)
		switch {
		case err == nil:
		case !errors.Is(err, local.ErrDockerImageMissing):
			return experienceImage{}, mapImageError(err, img)
		case img.Pull == experience.PullIfMissing:
			pull = true
		default:
			return experienceImage{}, imageMissingError(img, local.ErrDockerImageMissing)
		}
	}
	if pull {
		if err := pullExperienceImage(ctx, deps, img); err != nil {
			return experienceImage{}, err
		}
		if id, err = deps.inspect(ctx, img.Ref); err != nil {
			return experienceImage{}, mapImageError(err, img)
		}
	}
	details, err := deps.details(ctx, id)
	if err != nil {
		return experienceImage{}, mapImageError(err, img)
	}
	if err := checkImageContract(img, details.Labels); err != nil {
		return experienceImage{}, err
	}
	identity, err := experience.ResolveIdentity(id, img, details.RepoDigests)
	if err != nil {
		return experienceImage{}, mapImageError(err, img)
	}
	if !img.Local && identity.Digest() == "" && deps.progress != nil {
		_, _ = fmt.Fprintf(deps.progress, "Aviso: la imagen de experiencia %s solo se puede usar por su ID %s y no se podrá volver a descargar.\n", img.Ref, id)
	}
	versions, err := observeExperienceVersions(ctx, deps, id)
	if err != nil {
		return experienceImage{}, mapImageError(err, img)
	}
	return experienceImage{Identity: identity, Labels: details.Labels, Versions: versions}, nil
}

func pullExperienceImage(ctx context.Context, deps imageDeps, image experience.Image) error {
	if deps.progress != nil {
		_, _ = fmt.Fprintf(deps.progress, "Descargando la imagen de la experiencia %s…\n", image.Ref)
	}
	var p plan.Plan
	p.Add(plan.ImagePullStep{Image: image.Ref})
	if err := deps.applier.Apply(ctx, p); err != nil {
		return mapPullError(err, image)
	}
	return nil
}

// observeExperienceVersions trata un lockfile ausente o ilegible como versiones
// desconocidas. Una cancelación, un corte de SSH o un fallo de limpieza sí se
// propaga.
func observeExperienceVersions(ctx context.Context, deps imageDeps, id string) (map[string][]string, error) {
	data, err := deps.readFile(ctx, id, experienceLockfile)
	if cut := findTransport(err); cut != nil {
		return nil, cut
	}
	switch {
	case err == nil:
		versions, _ := experience.ParseToolVersions(data)
		return versions, nil
	case errors.Is(err, local.ErrDockerTemporaryContainerCleanup), errors.Is(err, local.ErrDockerUnavailable):
		return nil, err
	case ctx.Err() != nil:
		return nil, ctx.Err()
	default:
		return nil, nil
	}
}

// checkImageContract comprueba que la imagen declara la versión del contrato
// que espera esta versión de yoby, la lista de herramientas con las que siempre
// trae y la etiqueta de dotfiles (ADR-0013, ADR-0014 y ADR-0016).
func checkImageContract(img experience.Image, labels map[string]string) error {
	if got := labels[experience.ContractLabel]; got != experience.ContractVersion {
		declared := "no declara la versión del contrato"
		if got != "" {
			declared = fmt.Sprintf("declara la versión %q del contrato", got)
		}
		return incompatibleImage(img, fmt.Sprintf("%s y esta versión de yoby espera la %q", declared, experience.ContractVersion))
	}
	// La lista de herramientas es parte del contrato (ADR-0014): sin ella, la
	// comprobación profile.experience_tool no tendría con qué comparar.
	tools := experience.Tools(labels)
	var missing []string
	for _, t := range experience.RequiredTools {
		if !slices.Contains(tools, t) {
			missing = append(missing, t)
		}
	}
	if len(missing) > 0 {
		return incompatibleImage(img, fmt.Sprintf("declara la versión %q del contrato, pero su etiqueta %s no incluye %s",
			experience.ContractVersion, experience.ToolsLabel, strings.Join(missing, ", ")))
	}
	// Y la de dotfiles (ADR-0016): sin ella, profile.dotfile_conflict no
	// tendría con qué comparar.
	if _, ok := experience.Dotfiles(labels); !ok {
		return incompatibleImage(img, fmt.Sprintf("declara la versión %q del contrato, pero no tiene la etiqueta %s",
			experience.ContractVersion, experience.DotfilesLabel))
	}
	return nil
}

// incompatibleImage arma experience.image_incompatible con la sugerencia que
// corresponde al canal: reconstruir la imagen local, o actualizar yoby (y, con
// el canal main, quitarlo de local.toml).
func incompatibleImage(img experience.Image, detail string) error {
	var fix string
	switch {
	case img.Local:
		fix = "reconstrúyela con `experience/build.sh`"
	case img.Channel == experience.ChannelMain:
		fix = "actualiza yoby, o quita `experience` de local.toml para usar la imagen que trae fijada"
	default:
		fix = "actualiza yoby"
	}
	return NewError(CategoryGeneral, "experience.image_incompatible",
		fmt.Sprintf("la imagen de experiencia %s %s; %s", img.Ref, detail, fix))
}

// imageMissingError explica que falta la imagen local: con el canal local hay
// que construirla, y sin el canal, esta versión de yoby todavía no trae una
// imagen publicada.
func imageMissingError(img experience.Image, err error) error {
	msg := fmt.Sprintf("no existe la imagen de experiencia %s en Docker; constrúyela con `experience/build.sh`", img.Ref)
	if img.Channel == experience.ChannelDefault {
		msg += ", o declara `experience = \"main\"` en local.toml: esta versión de yoby todavía no trae una imagen publicada"
	}
	return WrapError(CategoryGeneral, "experience.image_missing", msg, err)
}

func mapImageError(err error, img experience.Image) error {
	switch {
	case errors.Is(err, local.ErrDockerUnavailable):
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	case errors.Is(err, local.ErrDockerImageMissing):
		return imageMissingError(img, err)
	}
	return WrapError(CategoryGeneral, "docker.error", err.Error(), err)
}

func mapPullError(err error, img experience.Image) error {
	switch {
	case errors.Is(err, local.ErrDockerUnavailable):
		return WrapError(CategoryGeneral, "docker.unavailable", formatWorkspaceApplyError(err), err)
	case errors.Is(err, local.ErrDockerPullFailed):
		diagnostic := formatWorkspaceApplyError(err)
		var cmdErr *local.CommandError
		if errors.As(err, &cmdErr) {
			if tail := cmdErr.Tail(layersDiagnosticLines); tail != "" {
				diagnostic = tail
			}
		}
		return WrapError(CategoryGeneral, "experience.pull_failed",
			fmt.Sprintf("no se pudo descargar la imagen de experiencia %s:\n%s", img.Ref, diagnostic), err)
	}
	return WrapError(CategoryGeneral, "docker.error", formatWorkspaceApplyError(err), err)
}
