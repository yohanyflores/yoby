package local

import (
	"context"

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

// runAttachStep conecta la terminal a zellij con `docker exec`.
func runAttachStep(s plan.AttachStep) error {
	return docker.Attach(docker.ExecOptions{
		Container: s.Container,
		User:      s.User,
		WorkDir:   s.WorkDir,
		Command:   []string{"zellij", "attach", "--create", s.SessionName},
	})
}
