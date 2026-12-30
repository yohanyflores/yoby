package docker

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ImageInfo contiene las etiquetas y los digests observados en el almacén local.
type ImageInfo struct {
	Labels      map[string]string
	RepoDigests []string
	// Ports son los puertos TCP que declara la imagen, ordenados.
	Ports []uint16
}

// InspectImage observa los metadatos de una imagen local, sin descargarla.
func InspectImage(ctx context.Context, ref string) (ImageInfo, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return ImageInfo{}, fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	stdout, stderr, err := runDocker(ctx, "image", "inspect", ref)
	if err != nil {
		return ImageInfo{}, imageError(ctx, "docker image inspect", ref, stderr, err)
	}
	var raw []struct {
		RepoDigests []string `json:"RepoDigests"`
		Config      struct {
			Labels       map[string]string   `json:"Labels"`
			ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		} `json:"Config"`
	}
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		return ImageInfo{}, fmt.Errorf("parsear salida de docker image inspect: %w", err)
	}
	if len(raw) != 1 {
		return ImageInfo{}, fmt.Errorf("docker image inspect devolvió %d imágenes, se esperaba 1", len(raw))
	}
	labels := raw[0].Config.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	return ImageInfo{Labels: labels, RepoDigests: raw[0].RepoDigests, Ports: exposedPorts(raw[0].Config.ExposedPorts)}, nil
}

// ErrTemporaryContainerCleanup distingue un fallo al limpiar un contenedor de
// lectura de un archivo que falta o no se puede leer.
var ErrTemporaryContainerCleanup = errors.New("no se pudo eliminar el contenedor temporal de experiencia")

// ReadImageFile copia un archivo de la imagen sin ejecutar su contenedor ni
// descargar la imagen. La limpieza tiene su propio contexto.
func ReadImageFile(ctx context.Context, image, file string) (data []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := "yoby-experience-read-" + rand.Text()
	createCtx, cancelCreate := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancelCreate()
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_, stderr, removeErr := runDocker(cleanupCtx, "rm", "--force", "--volumes", "--", name)
		if removeErr != nil {
			msg, _ := daemonMessage(stderr)
			if !strings.HasPrefix(msg, "no such container:") {
				err = errors.Join(err, fmt.Errorf("%w: %w", ErrTemporaryContainerCleanup, dockerOperationError(cleanupCtx, "docker rm "+name, stderr, removeErr)))
			}
		}
	}()
	_, stderr, err := runDocker(createCtx, "create", "--pull", "never", "--name", name, "--label", "dev.yoby.experience.read=true", "--", image)
	if err != nil {
		return nil, imageError(createCtx, "docker create", image, stderr, err)
	}
	out, stderr, err := runDocker(ctx, "cp", "--", name+":"+file, "-")
	if err != nil {
		return nil, dockerOperationError(ctx, "docker cp "+file, stderr, err)
	}
	reader := tar.NewReader(strings.NewReader(out))
	header, err := reader.Next()
	if err != nil {
		return nil, fmt.Errorf("leer %s de docker cp: %w", file, err)
	}
	if header.Typeflag != tar.TypeReg {
		return nil, fmt.Errorf("%s en la imagen no es un archivo regular", file)
	}
	return io.ReadAll(reader)
}

// exposedPorts convierte `5432/tcp` en 5432; los de otro protocolo no cuentan.
func exposedPorts(raw map[string]struct{}) []uint16 {
	var out []uint16
	for spec := range raw {
		number, proto, _ := strings.Cut(spec, "/")
		if proto != "" && proto != "tcp" {
			continue
		}
		if n, err := strconv.ParseUint(number, 10, 16); err == nil && n > 0 {
			out = append(out, uint16(n))
		}
	}
	slices.Sort(out)
	return out
}

// RemoveContainer elimina solo el contenedor identificado, conservando su red.
func RemoveContainer(ctx context.Context, id string) error {
	return removeContainer(ctx, id, "rm", "--force", "--", id)
}

// RemoveContainerAndVolumes es RemoveContainer, y además borra sus volúmenes
// anónimos: los que declara la imagen sin que nadie los nombre.
func RemoveContainerAndVolumes(ctx context.Context, id string) error {
	return removeContainer(ctx, id, "rm", "--force", "--volumes", "--", id)
}

func removeContainer(ctx context.Context, id string, args ...string) error {
	_, stderr, err := runDocker(ctx, args...)
	if err != nil {
		return dockerOperationError(ctx, "docker rm "+id, stderr, err)
	}
	return nil
}

// StopContainer detiene el contenedor identificado, sin eliminarlo.
func StopContainer(ctx context.Context, id string) error {
	_, stderr, err := runDocker(ctx, "stop", "--", id)
	if err != nil {
		return dockerOperationError(ctx, "docker stop "+id, stderr, err)
	}
	return nil
}

// RemoveProjectNetwork elimina la red por defecto del proyecto de compose, que
// `docker rm` conserva. Si no existe no hace nada, y una red con ese nombre que
// no lleva la etiqueta del proyecto no se toca.
func RemoveProjectNetwork(ctx context.Context, project string) error {
	name := project + "_default"
	const label = "com.docker.compose.project"
	stdout, stderr, err := runDocker(ctx, "network", "ls", "--no-trunc",
		"--filter", "name="+name, "--filter", "label="+label+"="+project,
		"--format", "{{.ID}}\t{{.Name}}")
	if err != nil {
		return dockerOperationError(ctx, "docker network ls", stderr, err)
	}
	for _, line := range strings.Split(stdout, "\n") {
		// El filtro por nombre también acepta los que lo contienen.
		id, got, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || got != name {
			continue
		}
		if _, stderr, err := runDocker(ctx, "network", "rm", id); err != nil {
			return dockerOperationError(ctx, "docker network rm "+name, stderr, err)
		}
	}
	return nil
}

// RemoveImage pide a Docker que elimine solo esta imagen, sin forzar ni podar.
func RemoveImage(ctx context.Context, id string) error {
	_, stderr, err := runDocker(ctx, "image", "rm", "--no-prune", "--", id)
	if err != nil {
		return imageError(ctx, "docker image rm", id, stderr, err)
	}
	return nil
}

func dockerOperationError(ctx context.Context, op, stderr string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", op, ctx.Err())
	}
	if looksLikeDaemonError(stderr) {
		return fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr))
	}
	return fmt.Errorf("%s: %w: %s", op, err, strings.TrimSpace(stderr))
}
