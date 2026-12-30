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
	"time"
)

var (
	// ErrUnavailable indica que docker no está en el PATH o que su daemon no responde.
	ErrUnavailable = errors.New("docker no está disponible")

	// ErrImageMissing indica que la imagen solicitada no existe en el Docker local.
	ErrImageMissing = errors.New("la imagen no existe en Docker")

	// ErrPullFailed indica que `docker pull` falló con el daemon en marcha: sin
	// red, sin acceso al registro o con una referencia que no existe.
	ErrPullFailed = errors.New("no se pudo descargar la imagen")
)

// ContainerInfo resume los metadatos relevantes de un contenedor observado en Docker.
type ContainerInfo struct {
	ID       string
	ImageID  string
	ImageRef string
	Mounts   []ContainerMount
	// Health es el estado del healthcheck (starting, healthy, unhealthy), o
	// vacío si el contenedor no tiene healthcheck.
	Health        string
	Labels        map[string]string
	Running       bool
	Status        string
	RestartPolicy string
	// StartedAt es la hora de su último arranque, tal como la da Docker: con
	// el ID identifica un arranque (ADR-0050).
	StartedAt string
	// ExitCode es el código con que terminó, si no está en marcha.
	ExitCode int
	// Networks son las redes del contenedor con una IP asignada: nombre de la
	// red → IPv4 (o, sin ella, IPv6 global). Un contenedor detenido conserva
	// sus redes con la IP vacía: no aparecen.
	Networks map[string]string
}

// ContainerMount es un montaje observado, con su origen, destino y modo de
// escritura reales.
type ContainerMount struct {
	Type string `json:"Type"`
	// Name es el nombre del volumen; vacío en un bind.
	Name        string `json:"Name,omitempty"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
	RW          bool   `json:"RW"`
}

// CheckAvailable verifica que el binario docker exista en el PATH y que el daemon responda.
// Si se cancela el contexto, devuelve su error y no ErrUnavailable.
func CheckAvailable(ctx context.Context) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	_, stderr, err := runDocker(ctx, "info", "--format", "{{.ServerVersion}}")
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker info: %w", ctx.Err())
		}
		// La CLI de Podman con el nombre docker (podman-docker) no tiene
		// ServerVersion: si se identifica, el motor no está soportado.
		if podmanCLI(ctx) {
			return fmt.Errorf("%w: la CLI docker es Podman; yoby necesita Docker", ErrUnsupportedEngine)
		}
		if ctx.Err() != nil {
			return fmt.Errorf("docker info: %w", ctx.Err())
		}
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("%w: el daemon de Docker no responde: %s", ErrUnavailable, detail)
		}
		return fmt.Errorf("%w: el daemon de Docker no responde: %v", ErrUnavailable, err)
	}
	return nil
}

// daemonProbeTimeout es el plazo propio de probeDaemon: la consulta corre en
// la ruta de error, con el lock del workspace tomado, y no debe demorar el
// diagnóstico original. Es una variable para los tests.
var daemonProbeTimeout = 5 * time.Second

// probeDaemon pregunta al daemon si responde (CheckAvailable) cuando un comando
// falló con un diagnóstico que no basta para saberlo. Devuelve el error del
// contexto padre si se canceló durante la consulta, el error de CheckAvailable
// (que envuelve ErrUnavailable) si el daemon no responde, y nil si responde o si
// la consulta agotó su plazo: en ese caso no se sabe, y quien llama conserva su
// diagnóstico original.
func probeDaemon(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, daemonProbeTimeout)
	defer cancel()
	err := CheckAvailable(probeCtx)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case probeCtx.Err() != nil:
		return nil
	case errors.Is(err, ErrUnavailable):
		return err
	}
	return nil
}

// InspectImageID devuelve el ID (sha256:...) de imageRef en el Docker local,
// o ErrImageMissing si no existe. Cualquier otro fallo conserva su causa (ver
// imageError). Nunca descarga imágenes.
func InspectImageID(ctx context.Context, imageRef string) (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	stdout, stderr, err := runDocker(ctx, "image", "inspect", "--format", "{{.Id}}", imageRef)
	if err != nil {
		return "", imageError(ctx, "docker image inspect", imageRef, stderr, err)
	}
	id := strings.TrimSpace(stdout)
	if id == "" {
		return "", fmt.Errorf("docker image inspect %s no devolvió el ID de la imagen", imageRef)
	}
	return id, nil
}

// imageError clasifica el fallo de un comando de imagen, en este orden: el
// contexto cancelado, Docker no disponible, una ausencia que Docker declara y,
// por último, cualquier otro fallo con su causa y el stderr completo. Solo
// decide el diagnóstico principal (ver primaryDiagnostic), y la ausencia se
// reconoce por la forma del mensaje del daemon, no por subcadenas: un fallo de
// lectura del almacén o la negativa de un plugin de autorización no pueden pasar
// por una imagen ausente aunque su detalle contenga esas palabras o esas líneas.
func imageError(ctx context.Context, op, ref, stderr string, err error) error {
	detail := strings.TrimSpace(stderr)
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%s %s: %w", op, ref, ctx.Err())
	case looksLikeDaemonError(stderr):
		return fmt.Errorf("%w: %s", ErrUnavailable, detail)
	case isNoSuchImage(stderr):
		return fmt.Errorf("%w: %s", ErrImageMissing, ref)
	case detail == "":
		return fmt.Errorf("%s %s: %w", op, ref, err)
	}
	return fmt.Errorf("%s %s: %w: %s", op, ref, err, detail)
}

// primaryDiagnostic devuelve, en minúsculas, la primera línea no vacía de
// stderr que no sea un aviso del cliente ("WARNING: …"). El cliente escribe ahí
// su diagnóstico; las líneas siguientes son su continuación (por ejemplo, el
// mensaje libre de un plugin de autorización, que Moby interpola en la
// denegación y puede ocupar varias líneas) y nunca deciden la clasificación.
func primaryDiagnostic(stderr string) string {
	for _, line := range strings.Split(strings.ToLower(stderr), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "warning:") {
			continue
		}
		return line
	}
	return ""
}

// daemonMessage devuelve el diagnóstico principal sin el prefijo de una
// respuesta del daemon ("Error response from daemon: …"), y false si no es una
// respuesta del daemon. El cliente anterior a 23 escribía "Error: No such
// image: …" en `image inspect`, que también se acepta.
func daemonMessage(stderr string) (string, bool) {
	line := primaryDiagnostic(stderr)
	for _, prefix := range []string{"error response from daemon: ", "error: "} {
		if msg, ok := strings.CutPrefix(line, prefix); ok {
			return msg, true
		}
	}
	return "", false
}

// isNoSuchImage reconoce "Error response from daemon: No such image: <ref>".
// Un mensaje que solo contiene esas palabras (por ejemplo, la negativa de un
// plugin que menciona "No such image in policy inventory") no cuenta.
func isNoSuchImage(stderr string) bool {
	msg, ok := daemonMessage(stderr)
	return ok && (msg == "no such image" || strings.HasPrefix(msg, "no such image: "))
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
		if ctx.Err() != nil {
			return nil, fmt.Errorf("docker ps: %w", ctx.Err())
		}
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
		detail := strings.TrimSpace(inspectErr)
		if ctx.Err() != nil {
			return nil, fmt.Errorf("docker inspect: %w", ctx.Err())
		}
		if looksLikeDaemonError(inspectErr) {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, detail)
		}
		failure := fmt.Errorf("docker inspect: %w: %s", err, detail)
		// Con varios IDs, Docker junta un diagnóstico por referencia: el del
		// primero (por ejemplo, un contenedor que desapareció después de `ps`)
		// puede tapar la desconexión del segundo. El diagnóstico principal no
		// alcanza, así que se le pregunta al daemon.
		if len(ids) > 1 {
			if probeErr := probeDaemon(ctx); probeErr != nil {
				if errors.Is(probeErr, ErrUnavailable) {
					return nil, fmt.Errorf("%w\n%v", probeErr, failure)
				}
				return nil, fmt.Errorf("docker inspect: %w", probeErr)
			}
		}
		return nil, failure
	}
	return parseInspectOutput([]byte(inspectOut))
}

type rawContainerInspect struct {
	ID     string           `json:"Id"`
	Image  string           `json:"Image"`
	Mounts []ContainerMount `json:"Mounts"`
	State  struct {
		Status    string `json:"Status"`
		Running   bool   `json:"Running"`
		StartedAt string `json:"StartedAt"`
		ExitCode  int    `json:"ExitCode"`
		Health    *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	Config struct {
		Labels map[string]string `json:"Labels"`
		Image  string            `json:"Image"`
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress         string `json:"IPAddress"`
			GlobalIPv6Address string `json:"GlobalIPv6Address"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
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
		var networks map[string]string
		for name, n := range c.NetworkSettings.Networks {
			ip := n.IPAddress
			if ip == "" {
				ip = n.GlobalIPv6Address
			}
			if ip == "" {
				continue
			}
			if networks == nil {
				networks = map[string]string{}
			}
			networks[name] = ip
		}
		out = append(out, ContainerInfo{
			ID:            c.ID,
			ImageID:       c.Image,
			ImageRef:      c.Config.Image,
			Mounts:        c.Mounts,
			Health:        health,
			Labels:        labels,
			Running:       c.State.Running,
			Status:        c.State.Status,
			StartedAt:     c.State.StartedAt,
			ExitCode:      c.State.ExitCode,
			RestartPolicy: c.HostConfig.RestartPolicy.Name,
			Networks:      networks,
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

// looksLikeDaemonError reconoce los mensajes con que el cliente dice que no
// pudo hablar con el daemon: no responde ("Cannot connect to the Docker daemon
// at …" en clientes anteriores, "failed to connect to the docker API at …" en el
// 29), niega el acceso al socket ("permission denied while trying to connect to
// the Docker daemon socket …" o "… to the docker API …" en el 29) o falla la
// conexión remota ("error during connect: …"). Solo mira el diagnóstico
// principal (ver primaryDiagnostic): una respuesta del daemon ("Error response
// from daemon: …") nunca es indisponibilidad, aunque su continuación mencione
// esas palabras. No sirve para `docker compose`, que mezcla líneas de progreso
// y envuelve el diagnóstico según su versión (ver ComposeUp).
func looksLikeDaemonError(stderr string) bool {
	line := primaryDiagnostic(stderr)
	line = strings.TrimPrefix(line, "docker: ")
	for _, prefix := range daemonErrorPrefixes {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

var daemonErrorPrefixes = []string{
	"cannot connect to the docker daemon",
	"failed to connect to the docker api",
	"permission denied while trying to connect to the docker",
	"error during connect",
}
