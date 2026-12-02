package local

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/docker"
)

// Re-exportaciones de Docker para que internal/commands observe
// y traduzca errores sin importar directamente los adaptadores hoja.
var (
	ErrDockerUnavailable        = docker.ErrUnavailable
	ErrDockerImageMissing       = docker.ErrImageMissing
	ErrDockerComposeUnavailable = docker.ErrComposeUnavailable
)

type ContainerInfo = docker.ContainerInfo
type AttachError = docker.AttachError

// DockerCheckAvailable verifica que docker esté en el PATH y que el daemon responda.
func DockerCheckAvailable(ctx context.Context) error {
	return docker.CheckAvailable(ctx)
}

// DockerInspectImageID devuelve el ID local de imageRef o ErrDockerImageMissing.
func DockerInspectImageID(ctx context.Context, imageRef string) (string, error) {
	return docker.InspectImageID(ctx, imageRef)
}

// DockerCheckCompose verifica que responda el plugin de compose.
func DockerCheckCompose(ctx context.Context) error {
	return docker.CheckCompose(ctx)
}

// DockerImageLabels devuelve las etiquetas de una imagen local o ErrDockerImageMissing.
func DockerImageLabels(ctx context.Context, imageRef string) (map[string]string, error) {
	return docker.ImageLabels(ctx, imageRef)
}

// DockerFindContainersByLabels lista e inspecciona los contenedores que coinciden con labels.
func DockerFindContainersByLabels(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	return docker.FindContainersByLabels(ctx, labels)
}

func runComposeUpStep(ctx context.Context, s plan.ComposeUpStep) error {
	return docker.ComposeUp(ctx, docker.ComposeUpOptions{
		Project:    s.Project,
		File:       s.File,
		EnvFile:    s.EnvFile,
		ProjectDir: s.ProjectDir,
		Recreate:   s.Recreate,
	})
}

func runContainerRemoveStep(ctx context.Context, s plan.ContainerRemoveStep) error {
	return docker.RemoveContainer(ctx, s.Container)
}

// runImageRemoveStep quita la referencia solo si todavía apunta a uno de los
// IDs observados al planificar. Devuelve un aviso (y ningún error) si la
// referencia fue reasignada, si otro contenedor usa la imagen o si Docker
// rechazó la inspección o el borrado por cualquier otro motivo; nada si Docker
// declara que ya no existe. Es un paso de limpieza: solo corta el plan si Docker
// no está disponible o si se canceló el contexto.
//
// Entre `image inspect` y `image rm` queda una ventana en la que la referencia
// podría reasignarse: sin el SDK no hay un `rm` condicionado al ID. Se acepta
// porque el paso corre bajo el lock del workspace, las referencias `vsc-…` solo
// las creaba el motor anterior (H2b) y, en el peor caso, Docker se niega a borrar
// una imagen en uso.
func runImageRemoveStep(ctx context.Context, s plan.ImageRemoveStep) (warning string, err error) {
	id, err := docker.InspectImageID(ctx, s.ImageRef)
	if err != nil {
		if errors.Is(err, docker.ErrImageMissing) && ctx.Err() == nil {
			return "", nil
		}
		return imageRemoveFailure(ctx, s.ImageRef, err)
	}
	if !slices.Contains(s.ImageIDs, id) {
		return fmt.Sprintf("no se quitó la referencia %s: ahora apunta a otra imagen (%s, se esperaba %s)",
			s.ImageRef, id, strings.Join(s.ImageIDs, " o ")), nil
	}
	err = docker.RemoveImageRef(ctx, s.ImageRef)
	switch {
	case err == nil:
		return "", nil
	case ctx.Err() != nil:
		return imageRemoveFailure(ctx, s.ImageRef, err)
	case errors.Is(err, docker.ErrImageMissing):
		return "", nil
	case errors.Is(err, docker.ErrImageInUse):
		return fmt.Sprintf("se conservó la imagen %s porque otro contenedor la usa", s.ImageRef), nil
	}
	return imageRemoveFailure(ctx, s.ImageRef, err)
}

// imageRemoveFailure convierte un fallo de la limpieza en aviso, salvo que
// Docker no esté disponible o que el contexto se haya cancelado.
func imageRemoveFailure(ctx context.Context, ref string, err error) (string, error) {
	if errors.Is(err, docker.ErrUnavailable) || ctx.Err() != nil {
		return "", err
	}
	return fmt.Sprintf("no se pudo quitar la referencia %s: %v", ref, err), nil
}

// runAttachStep conecta la terminal a zellij con `docker exec`.
func runAttachStep(s plan.AttachStep) error {
	return docker.Attach(docker.ExecOptions{
		Container: s.Container,
		User:      s.User,
		WorkDir:   s.WorkDir,
		Command:   []string{"zellij", "attach", "--create", s.SessionName},
	})
}
