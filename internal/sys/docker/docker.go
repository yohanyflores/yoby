package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
)

var (
	// ErrUnavailable indica que docker no está en el PATH o que su daemon no responde.
	ErrUnavailable = errors.New("docker no está disponible")

	// ErrImageMissing indica que la imagen solicitada no existe en el Docker local.
	ErrImageMissing = errors.New("la imagen no existe en Docker")
)

// ContainerInfo resume los metadatos relevantes de un contenedor observado en Docker.
type ContainerInfo struct {
	ID      string
	ImageID string
	// ImageRef es la referencia con la que se creó el contenedor (Config.Image),
	// por ejemplo `vsc-yoby-…-uid` en un contenedor del motor anterior.
	ImageRef string
	// Health es el estado del healthcheck (starting, healthy, unhealthy), o
	// vacío si el contenedor no tiene healthcheck.
	Health        string
	Labels        map[string]string
	Running       bool
	Status        string
	RestartPolicy string
}

// CheckAvailable verifica que el binario docker exista en el PATH y que el daemon responda.
func CheckAvailable(ctx context.Context) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	_, stderr, err := runDocker(ctx, "info", "--format", "{{.ServerVersion}}")
	if err != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("%w: el daemon de Docker no responde: %s", ErrUnavailable, detail)
		}
		return fmt.Errorf("%w: el daemon de Docker no responde: %v", ErrUnavailable, err)
	}
	return nil
}

// InspectImageID devuelve el ID (sha256:...) de imageRef en el Docker local,
// o ErrImageMissing si no existe. Nunca descarga imágenes.
func InspectImageID(ctx context.Context, imageRef string) (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	stdout, stderr, err := runDocker(ctx, "image", "inspect", "--format", "{{.Id}}", imageRef)
	if err != nil {
		if looksLikeDaemonError(stderr) {
			return "", fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr))
		}
		return "", fmt.Errorf("%w: %s", ErrImageMissing, imageRef)
	}
	id := strings.TrimSpace(stdout)
	if id == "" {
		return "", fmt.Errorf("%w: %s", ErrImageMissing, imageRef)
	}
	return id, nil
}

// FindContainersByLabels busca todos los contenedores (en marcha o detenidos) que
// coincidan con todas las etiquetas indicadas y devuelve su inspección completa.
func FindContainersByLabels(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	args := []string{"ps", "-a", "-q", "--no-trunc"}
	for _, k := range slices.Sorted(maps.Keys(labels)) {
		args = append(args, "--filter", fmt.Sprintf("label=%s=%s", k, labels[k]))
	}
	stdout, stderr, err := runDocker(ctx, args...)
	if err != nil {
		if looksLikeDaemonError(stderr) {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr))
		}
		return nil, fmt.Errorf("docker ps: %w: %s", err, strings.TrimSpace(stderr))
	}

	var ids []string
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}

	inspectArgs := append([]string{"inspect"}, ids...)
	inspectOut, inspectErr, err := runDocker(ctx, inspectArgs...)
	if err != nil {
		if looksLikeDaemonError(inspectErr) {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(inspectErr))
		}
		return nil, fmt.Errorf("docker inspect: %w: %s", err, strings.TrimSpace(inspectErr))
	}
	return parseInspectOutput([]byte(inspectOut))
}

type rawContainerInspect struct {
	ID    string `json:"Id"`
	Image string `json:"Image"`
	State struct {
		Status  string `json:"Status"`
		Running bool   `json:"Running"`
		Health  *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
}

func parseInspectOutput(data []byte) ([]ContainerInfo, error) {
	var raw []rawContainerInspect
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsear salida de docker inspect: %w", err)
	}
	out := make([]ContainerInfo, 0, len(raw))
	for _, c := range raw {
		labels := make(map[string]string, len(c.Config.Labels))
		maps.Copy(labels, c.Config.Labels)
		health := ""
		if c.State.Health != nil {
			health = c.State.Health.Status
		}
		out = append(out, ContainerInfo{
			ID:            c.ID,
			ImageID:       c.Image,
			ImageRef:      c.Config.Image,
			Health:        health,
			Labels:        labels,
			Running:       c.State.Running,
			Status:        c.State.Status,
			RestartPolicy: c.HostConfig.RestartPolicy.Name,
		})
	}
	return out, nil
}

func runDocker(ctx context.Context, args ...string) (string, string, error) {
	return runDockerEnv(ctx, nil, args...)
}

// runDockerEnv ejecuta docker con el entorno indicado (nil hereda el del proceso).
func runDockerEnv(ctx context.Context, env []string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func looksLikeDaemonError(stderr string) bool {
	lower := strings.ToLower(stderr)
	return strings.Contains(lower, "cannot connect to the docker daemon") ||
		strings.Contains(lower, "is the docker daemon running") ||
		strings.Contains(lower, "permission denied while trying to connect to the docker daemon") ||
		strings.Contains(lower, "error during connect")
}
