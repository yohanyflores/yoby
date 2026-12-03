package local

import (
	"context"
	"fmt"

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

// CommandError es el error de un comando no interactivo de Docker (ExecStep o
// MiseLockStep) que terminó con un código distinto de 0; lleva su salida.
type CommandError = docker.CommandError

// MiseLockMount es la carpeta del contenedor efímero de `mise lock` donde se
// monta la carpeta temporal del host (ADR-0014).
const MiseLockMount = "/lock"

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

// runExecStep ejecuta un comando no interactivo en el contenedor con `docker exec`.
func runExecStep(ctx context.Context, s plan.ExecStep) error {
	_, err := docker.Exec(ctx, docker.RunOptions{
		Container: s.Container,
		User:      s.User,
		WorkDir:   s.WorkDir,
		Env:       s.Env,
		Args:      s.Args,
	})
	return err
}

// runMiseLockStep ejecuta `mise lock` en un contenedor efímero de la imagen de
// experiencia, sin su entrypoint, con el UID y el GID del usuario y HOME=/tmp,
// sobre la carpeta temporal montada en /lock (ADR-0014).
func runMiseLockStep(ctx context.Context, s plan.MiseLockStep) error {
	_, err := docker.RunEphemeral(ctx, docker.EphemeralOptions{
		Image:      s.Image,
		Entrypoint: "mise",
		User:       fmt.Sprintf("%d:%d", s.UID, s.GID),
		WorkDir:    MiseLockMount,
		Env: map[string]string{
			"HOME":                      "/tmp",
			"MISE_TRUSTED_CONFIG_PATHS": MiseLockMount,
		},
		PassEnv: s.PassEnv,
		Mounts:  []docker.Mount{{Source: s.Dir, Target: MiseLockMount}},
		Args:    []string{"lock"},
	})
	return err
}
