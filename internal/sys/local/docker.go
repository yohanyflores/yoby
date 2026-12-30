package local

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/docker"
)

// Re-exportaciones de Docker para que internal/commands observe
// y traduzca errores sin importar directamente los adaptadores hoja.
var (
	ErrDockerUnavailable               = docker.ErrUnavailable
	ErrDockerImageMissing              = docker.ErrImageMissing
	ErrDockerComposeUnavailable        = docker.ErrComposeUnavailable
	ErrDockerPullFailed                = docker.ErrPullFailed
	ErrDockerTemporaryContainerCleanup = docker.ErrTemporaryContainerCleanup
	ErrDockerUnsupportedEngine         = docker.ErrUnsupportedEngine
)

type ContainerInfo = docker.ContainerInfo
type ContainerMount = docker.ContainerMount
type VolumeInfo = docker.VolumeInfo
type ImageInfo = docker.ImageInfo
type AttachError = docker.AttachError

// CommandError es el error de un comando no interactivo de Docker (ExecStep o
// MiseLockStep) que terminó con un código distinto de 0; lleva su salida.
type CommandError = docker.CommandError

// MiseLockMount es la carpeta del contenedor efímero de `mise lock` donde se
// monta la carpeta temporal del host (ADR-0014).
const MiseLockMount = "/lock"

// DockerCheckAvailable verifica que docker esté en el PATH, que el daemon
// responda y que no sea un motor no soportado (rootless o Podman).
func DockerCheckAvailable(ctx context.Context) error {
	if err := docker.CheckAvailable(ctx); err != nil {
		return err
	}
	return docker.CheckEngine(ctx)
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

// DockerInspectImage observa las etiquetas y los RepoDigests de una imagen.
func DockerInspectImage(ctx context.Context, image string) (ImageInfo, error) {
	return docker.InspectImage(ctx, image)
}

// DockerReadImageFile lee un archivo de una imagen sin arrancar un contenedor.
func DockerReadImageFile(ctx context.Context, image, file string) ([]byte, error) {
	return docker.ReadImageFile(ctx, image, file)
}

// DockerFindContainersByLabels lista e inspecciona los contenedores que coinciden con labels.
func DockerFindContainersByLabels(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	return docker.FindContainersByLabels(ctx, labels)
}

// DockerComposeConfig convierte un fragmento de compose en su forma canónica.
func DockerComposeConfig(ctx context.Context, fragment []byte) ([]byte, error) {
	return docker.ComposeConfigJSON(ctx, fragment)
}

// DockerComposeCheck valida un archivo de compose completo.
func DockerComposeCheck(ctx context.Context, project string, file []byte) error {
	return docker.ComposeConfigCheck(ctx, project, file)
}

// DockerProjectVolumes lista los volúmenes de un proyecto de compose.
func DockerProjectVolumes(ctx context.Context, project string) ([]VolumeInfo, error) {
	return docker.ProjectVolumes(ctx, project)
}

// DockerLogs devuelve las últimas líneas de la salida de un contenedor.
func DockerLogs(ctx context.Context, container string, tail int) (string, error) {
	return docker.Logs(ctx, container, tail)
}

// DockerFollowLogs sigue la salida de un contenedor hasta que termina, ctx se
// cancela o w falla.
func DockerFollowLogs(ctx context.Context, container string, tail int, w io.Writer) error {
	return docker.FollowLogs(ctx, container, tail, w)
}

// RootHash es la identidad de una raíz de yoby en las etiquetas `yoby.root`
// de sus contenedores y volúmenes (ADR-0021, ADR-0049).
func RootHash(rootDir string) string {
	return docker.RelayRootHash(resolveStructurePathForRelay(rootDir))
}

// DockerExec ejecuta un comando no interactivo de observación en un contenedor
// en marcha y devuelve su salida.
func DockerExec(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
	return docker.Exec(ctx, docker.RunOptions{
		Container: container,
		User:      user,
		WorkDir:   workDir,
		Env:       env,
		Args:      args,
	})
}

// DockerExecStream ejecuta un comando no interactivo en un contenedor en
// marcha con su salida estándar en stdout, como flujo, y la salida de errores
// aparte (ADR-0028).
func DockerExecStream(ctx context.Context, container, user, workDir string, env map[string]string, stdout io.Writer, args ...string) error {
	return docker.ExecStream(ctx, docker.RunOptions{
		Container: container,
		User:      user,
		WorkDir:   workDir,
		Env:       env,
		Args:      args,
	}, stdout)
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

// runAttachStep conecta la terminal a zellij con `docker exec`. Con LiveOnly
// usa `zellij attach --index 0` sin `--create` ni nombre para conectarse solo
// a la sesión viva de esa instancia de socket (ADR-0017).
func runAttachStep(s plan.AttachStep) error {
	cmd := []string{"zellij", "attach", "--create", s.SessionName}
	if s.LiveOnly {
		cmd = []string{"zellij", "attach", "--index", "0"}
	}
	return docker.Attach(docker.ExecOptions{
		Container: s.Container,
		User:      s.User,
		WorkDir:   s.WorkDir,
		Env:       s.Env,
		Command:   cmd,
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
	env := maps.Clone(s.Env)
	if env == nil {
		env = map[string]string{}
	}
	env["HOME"] = "/tmp"
	env["MISE_TRUSTED_CONFIG_PATHS"] = MiseLockMount
	_, err := docker.RunEphemeral(ctx, docker.EphemeralOptions{
		Image:      s.Image,
		Entrypoint: "mise",
		User:       fmt.Sprintf("%d:%d", s.UID, s.GID),
		WorkDir:    MiseLockMount,
		Env:        env,
		PassEnv:    s.PassEnv,
		Mounts:     []docker.Mount{{Source: s.Dir, Target: MiseLockMount}},
		Args:       []string{"lock"},
	})
	return err
}

// runImagePullStep descarga una imagen con `docker pull`: la de experiencia
// (ADR-0016) o la de un servicio (ADR-0049).
func runImagePullStep(ctx context.Context, s plan.ImagePullStep) error {
	return docker.PullPlatform(ctx, s.Image, s.Platform)
}

func runContainerRemoveStep(ctx context.Context, s plan.ContainerRemoveStep) error {
	if s.Volumes {
		return docker.RemoveContainerAndVolumes(ctx, s.Container)
	}
	return docker.RemoveContainer(ctx, s.Container)
}

func runImageRemoveStep(ctx context.Context, s plan.ImageRemoveStep) error {
	return docker.RemoveImage(ctx, s.Image)
}

// agentMounts arma los montajes de un contenedor efímero de agentes: la
// carpeta de la versión (escribible o no) y los de solo lectura.
func agentMounts(dir, at string, writable bool, ro []plan.Mount) []docker.Mount {
	mounts := []docker.Mount{{Source: dir, Target: at, ReadOnly: !writable}}
	for _, m := range ro {
		mounts = append(mounts, docker.Mount{Source: m.Source, Target: m.Target, ReadOnly: true})
	}
	return mounts
}

// runAgentInstallStep ejecuta el instalador oficial de un agente en un
// contenedor efímero de la imagen de experiencia, sin su entrypoint, con el
// UID del usuario y exactamente el entorno del paso (ADR-0015). Solo la
// carpeta de la versión nueva tiene escritura. pipefail hace que un `curl`
// fallido en `curl … | bash` haga fallar la instalación.
func runAgentInstallStep(ctx context.Context, s plan.AgentInstallStep) error {
	_, err := docker.RunEphemeral(ctx, docker.EphemeralOptions{
		Image:      s.Image,
		Entrypoint: "/bin/bash",
		User:       fmt.Sprintf("%d:%d", s.UID, s.GID),
		WorkDir:    s.MountAt,
		Env:        s.Env,
		Mounts:     agentMounts(s.Dir, s.MountAt, true, s.ReadOnly),
		Args:       []string{"-c", "set -o pipefail\n" + s.Script},
	})
	return err
}

// runAgentVersionStep ejecuta `<agente> --version` con la carpeta de la
// versión en solo lectura y guarda su salida en s.Output (0600).
func runAgentVersionStep(ctx context.Context, s plan.AgentVersionStep) error {
	if len(s.Args) == 0 {
		return fmt.Errorf("el paso %s no tiene comando", plan.KindAgentVersion)
	}
	out, err := docker.RunEphemeral(ctx, docker.EphemeralOptions{
		Image:      s.Image,
		Entrypoint: s.Args[0],
		User:       fmt.Sprintf("%d:%d", s.UID, s.GID),
		WorkDir:    "/tmp",
		Env:        s.Env,
		Mounts:     agentMounts(s.Dir, s.MountAt, false, s.ReadOnly),
		Args:       s.Args[1:],
	})
	if err != nil {
		return err
	}
	return os.WriteFile(s.Output, []byte(out), 0o600)
}
