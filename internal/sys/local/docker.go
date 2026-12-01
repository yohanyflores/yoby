package local

import (
	"context"
	"errors"
	"fmt"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/devcontainer"
	"github.com/yohanyflores/yoby/internal/sys/docker"
)

// Re-exportaciones de Docker y devcontainer para que internal/commands observe
// y traduzca errores sin importar directamente los adaptadores hoja.
var (
	ErrDockerUnavailable        = docker.ErrUnavailable
	ErrDockerImageMissing       = docker.ErrImageMissing
	ErrDockerComposeUnavailable = docker.ErrComposeUnavailable
)

type ContainerInfo = docker.ContainerInfo
type AttachError = devcontainer.AttachError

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

func runDevcontainerUpStep(ctx context.Context, s plan.DevcontainerUpStep) error {
	_, err := devcontainer.Up(ctx, devcontainer.UpOptions{
		NodeBin:         s.NodeBin,
		CLIScript:       s.CLIScript,
		WorkspaceFolder: s.WorkspaceFolder,
		OverrideConfig:  s.OverrideConfig,
		IDLabels:        s.IDLabels,
		Recreate:        s.Recreate,
	})
	return err
}

func runAttachStep(s plan.AttachStep) error {
	return devcontainer.Attach(devcontainer.ExecOptions{
		NodeBin:         s.NodeBin,
		CLIScript:       s.CLIScript,
		WorkspaceFolder: s.WorkspaceFolder,
		OverrideConfig:  s.OverrideConfig,
		IDLabels:        s.IDLabels,
		Command:         []string{"zellij", "attach", "--create", s.SessionName},
	})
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

// runImageRemoveStep quita la referencia solo si todavía apunta al ID observado
// al planificar. Devuelve un aviso (y ningún error) si la referencia fue
// reasignada o si otro contenedor usa la imagen; nada si ya no existe.
func runImageRemoveStep(ctx context.Context, s plan.ImageRemoveStep) (warning string, err error) {
	id, err := docker.InspectImageID(ctx, s.ImageRef)
	if errors.Is(err, docker.ErrImageMissing) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if id != s.ImageID {
		return fmt.Sprintf("no se quitó la referencia %s: ahora apunta a otra imagen (%s, se esperaba %s)", s.ImageRef, id, s.ImageID), nil
	}
	err = docker.RemoveImageRef(ctx, s.ImageRef)
	switch {
	case errors.Is(err, docker.ErrImageInUse):
		return fmt.Sprintf("se conservó la imagen %s porque otro contenedor la usa", s.ImageRef), nil
	case errors.Is(err, docker.ErrImageMissing):
		return "", nil
	}
	return "", err
}

// runContainerAttachStep conecta la terminal a zellij con `docker exec`. Por
// ahora traduce el error al AttachError de devcontainer, que es el que
// re-exporta este paquete mientras conviven los dos motores.
func runContainerAttachStep(s plan.ContainerAttachStep) error {
	err := docker.Attach(docker.ExecOptions{
		Container: s.Container,
		User:      s.User,
		WorkDir:   s.WorkDir,
		Command:   []string{"zellij", "attach", "--create", s.SessionName},
	})
	var attachErr *docker.AttachError
	if errors.As(err, &attachErr) {
		return &devcontainer.AttachError{ExitCode: attachErr.ExitCode, Err: attachErr.Err}
	}
	return err
}
