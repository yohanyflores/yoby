package local

import (
	"context"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/devcontainer"
	"github.com/yohanyflores/yoby/internal/sys/docker"
)

// Re-exportaciones de Docker y devcontainer para que internal/commands observe
// y traduzca errores sin importar directamente los adaptadores hoja.
var (
	ErrDockerUnavailable  = docker.ErrUnavailable
	ErrDockerImageMissing = docker.ErrImageMissing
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
