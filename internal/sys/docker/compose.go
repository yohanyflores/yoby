package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

var (
	// ErrComposeUnavailable indica que el plugin de compose de Docker no responde.
	ErrComposeUnavailable = errors.New("el plugin de compose de Docker no está disponible")

	// ErrImageInUse indica que Docker se negó a quitar la última referencia de
	// una imagen porque un contenedor la usa.
	ErrImageInUse = errors.New("la imagen la usa un contenedor")
)

// CheckCompose verifica que responda el plugin de compose (`docker compose version`).
func CheckCompose(ctx context.Context) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	_, stderr, err := runDockerEnv(ctx, composeEnv(os.Environ()), "compose", "version")
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker compose version: %w", ctx.Err())
		}
		if detail := strings.TrimSpace(stderr); detail != "" {
			return fmt.Errorf("%w: %s", ErrComposeUnavailable, detail)
		}
		return fmt.Errorf("%w: %v", ErrComposeUnavailable, err)
	}
	return nil
}

// ComposeUpOptions agrupa los parámetros de `docker compose up` para el
// proyecto de un workspace (ADR-0013).
type ComposeUpOptions struct {
	Project    string
	File       string
	EnvFile    string
	ProjectDir string
	// Recreate usa --force-recreate; si no, --no-recreate, que crea el
	// contenedor si falta, arranca uno detenido y deja en paz uno en marcha.
	Recreate bool
}

// ComposeUpArgs construye los argumentos de `docker compose ... up`.
func ComposeUpArgs(opts ComposeUpOptions) []string {
	args := []string{
		"compose",
		"-p", opts.Project,
		"-f", opts.File,
		"--env-file", opts.EnvFile,
		"--project-directory", opts.ProjectDir,
		"up", "-d", "--wait",
	}
	if opts.Recreate {
		return append(args, "--force-recreate")
	}
	return append(args, "--no-recreate")
}

// ComposeUp ejecuta `docker compose up -d --wait` sin las variables COMPOSE_*
// del entorno, para que no cambien el proyecto. Espera a que el healthcheck
// del contenedor pase.
//
// Si falla, no interpreta la redacción de compose para saber si Docker dejó de
// responder: compose mezcla líneas de progreso con el diagnóstico y lo envuelve
// según su versión (v2 antepone "unable to get image '…': "; v5 no). En su lugar
// se lo pregunta al daemon (probeDaemon, con un plazo propio), y solo si no
// responde el error es ErrUnavailable. Si el contexto se cancela antes o
// durante la consulta, el error es el del contexto; si la consulta agota su
// plazo, queda el error de compose.
func ComposeUp(ctx context.Context, opts ComposeUpOptions) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	stdout, stderr, err := runDockerEnv(ctx, composeEnv(os.Environ()), ComposeUpArgs(opts)...)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("docker compose up: %w", ctx.Err())
	}
	failure := fmt.Errorf("docker compose up falló: %w", err)
	if tail := lastLines(stderr, stdout, 10); tail != "" {
		failure = fmt.Errorf("docker compose up falló (%v):\n%s", err, tail)
	}
	if probeErr := probeDaemon(ctx); probeErr != nil {
		if errors.Is(probeErr, ErrUnavailable) {
			return fmt.Errorf("%w\n%v", probeErr, failure)
		}
		return fmt.Errorf("docker compose up: %w", probeErr)
	}
	return failure
}

// RemoveContainer elimina un contenedor, en marcha o detenido (`docker rm -f`).
func RemoveContainer(ctx context.Context, id string) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	_, stderr, err := runDocker(ctx, "rm", "-f", id)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("docker rm %s: %w", id, ctx.Err())
		}
		if looksLikeDaemonError(stderr) {
			return fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr))
		}
		return fmt.Errorf("docker rm %s: %w: %s", id, err, strings.TrimSpace(stderr))
	}
	return nil
}

// RemoveImageRef quita una referencia de imagen sin forzar (`docker image rm`).
// Si la imagen tiene otras referencias, Docker solo quita esta; si era la
// última, borra la imagen. Devuelve ErrImageInUse si es la última y un
// contenedor la usa, y ErrImageMissing si la referencia no existe.
func RemoveImageRef(ctx context.Context, ref string) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	_, stderr, err := runDocker(ctx, "image", "rm", ref)
	if err != nil {
		return imageError(ctx, "docker image rm", ref, stderr, err, true)
	}
	return nil
}

// ImageLabels devuelve las etiquetas de una imagen local (vacío si no tiene),
// o ErrImageMissing si no existe. Cualquier otro fallo conserva su causa (ver
// imageError). Nunca descarga imágenes.
func ImageLabels(ctx context.Context, ref string) (map[string]string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	stdout, stderr, err := runDocker(ctx, "image", "inspect", ref)
	if err != nil {
		return nil, imageError(ctx, "docker image inspect", ref, stderr, err, false)
	}
	return parseImageLabels([]byte(stdout))
}

func parseImageLabels(data []byte) (map[string]string, error) {
	var raw []struct {
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"Config"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsear salida de docker image inspect: %w", err)
	}
	if len(raw) != 1 {
		return nil, fmt.Errorf("docker image inspect devolvió %d imágenes, se esperaba 1", len(raw))
	}
	labels := map[string]string{}
	for k, v := range raw[0].Config.Labels {
		labels[k] = v
	}
	return labels, nil
}

// composeEnv quita del entorno las variables COMPOSE_*, que cambiarían el
// proyecto (por ejemplo, COMPOSE_PROFILES o COMPOSE_FILE).
func composeEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if strings.HasPrefix(kv, "COMPOSE_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// lastLines devuelve las últimas maxLines líneas no vacías de stderr, o de
// stdout si stderr está vacío.
func lastLines(stderr, stdout string, maxLines int) string {
	collect := func(raw string) []string {
		var lines []string
		for _, line := range strings.Split(raw, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
		return lines
	}
	lines := collect(stderr)
	if len(lines) == 0 {
		lines = collect(stdout)
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}
