package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Servicios del proyecto de compose de un workspace (ADR-0049).

// fragmentProject es el nombre de proyecto con que se lee un fragmento: solo
// sirve para que compose no lo tome de la carpeta.
const fragmentProject = "yoby-fragment"

// ComposeConfigArgs construye los argumentos de `docker compose … config`
// sobre un archivo que llega por la entrada: con una carpeta de proyecto
// vacía y sin archivo de entorno.
func ComposeConfigArgs(project, emptyDir string, args ...string) []string {
	return append([]string{
		"compose",
		"-p", project,
		"--project-directory", emptyDir,
		"-f", "-",
		"--env-file", os.DevNull,
		"config",
	}, args...)
}

// ComposeConfigJSON convierte un fragmento de compose en su forma canónica en
// JSON, sin interpolar las variables. Si compose no lo acepta, el error es un
// *CommandError con su diagnóstico.
func ComposeConfigJSON(ctx context.Context, fragment []byte) ([]byte, error) {
	return composeConfig(ctx, fragmentProject, fragment, "--no-interpolate", "--format", "json")
}

// ComposeConfigCheck valida un archivo de compose completo, interpolando.
func ComposeConfigCheck(ctx context.Context, project string, file []byte) error {
	_, err := composeConfig(ctx, project, file, "-q")
	return err
}

func composeConfig(ctx context.Context, project string, input []byte, args ...string) ([]byte, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	// Vacía, para que nada del fragmento encuentre un archivo al lado.
	dir, err := os.MkdirTemp("", "yoby-compose-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, "docker", ComposeConfigArgs(project, dir, args...)...)
	cmd.Env = composeEnv(os.Environ())
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	const op = "docker compose config"
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", op, ctx.Err())
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	// Sin el plugin, la CLI dice que `compose` no es un comando o que no
	// conoce `-p`: no es un problema del fragmento.
	if checkErr := CheckCompose(ctx); checkErr != nil {
		return nil, checkErr
	}
	return nil, &CommandError{Op: op, ExitCode: exitErr.ExitCode(), Output: stderr.String(), Err: err}
}

// ServiceUpOptions agrupa los parámetros con que se levanta un servicio.
type ServiceUpOptions struct {
	Project    string
	File       string
	EnvFile    string
	ProjectDir string
	Service    string
	// Recreate reemplaza el contenedor; si no, se conserva el que haya.
	Recreate bool
}

// ServiceUpArgs construye los argumentos que levantan solo ese servicio: sin
// sus dependencias, sin descargar y sin tocar los demás contenedores del
// proyecto (nunca --remove-orphans).
func ServiceUpArgs(opts ServiceUpOptions) []string {
	recreate := "--no-recreate"
	if opts.Recreate {
		recreate = "--force-recreate"
	}
	return []string{
		"compose",
		"-p", opts.Project,
		"-f", opts.File,
		"--env-file", opts.EnvFile,
		"--project-directory", opts.ProjectDir,
		"up", "-d", "--no-deps", "--pull", "never", recreate,
		opts.Service,
	}
}

// ServiceUp levanta un servicio, sin esperar su healthcheck. Sus errores son
// como los de ComposeUp.
func ServiceUp(ctx context.Context, opts ServiceUpOptions) error {
	// El contenedor del workspace es del mismo proyecto y no está en este
	// archivo: el aviso de huérfanos taparía el diagnóstico.
	env := append(composeEnv(os.Environ()), "COMPOSE_IGNORE_ORPHANS=true")
	return composeUp(ctx, env, ServiceUpArgs(opts))
}

// VolumeInfo es un volumen de Docker con sus etiquetas.
type VolumeInfo struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"`
}

// labelComposeProject es la etiqueta del proyecto que pone compose.
const labelComposeProject = "com.docker.compose.project"

// ProjectVolumes lista los volúmenes de un proyecto de compose, por nombre: los
// que llevan su etiqueta y los que solo tienen el nombre que compose les daría,
// que montaría aunque no los haya creado.
func ProjectVolumes(ctx context.Context, project string) ([]VolumeInfo, error) {
	stdout, stderr, err := runDocker(ctx, "volume", "ls", "-q", "--filter", "label="+labelComposeProject+"="+project)
	if err != nil {
		return nil, dockerOperationError(ctx, "docker volume ls", stderr, err)
	}
	names := strings.Fields(stdout)
	prefix := project + "_"
	stdout, stderr, err = runDocker(ctx, "volume", "ls", "-q", "--filter", "name="+prefix)
	if err != nil {
		return nil, dockerOperationError(ctx, "docker volume ls", stderr, err)
	}
	// El filtro por nombre también acepta los que lo contienen.
	for _, name := range strings.Fields(stdout) {
		if strings.HasPrefix(name, prefix) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	return inspectVolumes(ctx, names)
}

func inspectVolumes(ctx context.Context, names []string) ([]VolumeInfo, error) {
	stdout, stderr, err := runDocker(ctx, append([]string{"volume", "inspect", "--"}, names...)...)
	if err != nil {
		return nil, dockerOperationError(ctx, "docker volume inspect", stderr, err)
	}
	var raw []struct {
		Name   string            `json:"Name"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		return nil, fmt.Errorf("parsear salida de docker volume inspect: %w", err)
	}
	out := make([]VolumeInfo, 0, len(raw))
	for _, v := range raw {
		out = append(out, VolumeInfo{Name: v.Name, Labels: v.Labels})
	}
	slices.SortFunc(out, func(a, b VolumeInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// RemoveVolume borra un volumen si lleva todas las etiquetas de want; uno que
// no está no es un error, y uno con otras etiquetas no se toca.
func RemoveVolume(ctx context.Context, name string, want map[string]string) error {
	stdout, stderr, err := runDocker(ctx, "volume", "ls", "-q", "--filter", "name="+name)
	if err != nil {
		return dockerOperationError(ctx, "docker volume ls", stderr, err)
	}
	// El filtro por nombre también acepta los que lo contienen.
	if !slices.Contains(strings.Fields(stdout), name) {
		return nil
	}
	infos, err := inspectVolumes(ctx, []string{name})
	if err != nil {
		return err
	}
	for k, v := range want {
		if len(infos) != 1 || infos[0].Labels[k] != v {
			return fmt.Errorf("el volumen %s no es de este workspace: no se borró", name)
		}
	}
	if _, stderr, err := runDocker(ctx, "volume", "rm", "--", name); err != nil {
		return dockerOperationError(ctx, "docker volume rm "+name, stderr, err)
	}
	return nil
}

// maxLogs acota lo que Logs guarda en memoria.
const maxLogs = 1 << 20

// Logs devuelve las últimas tail líneas de la salida de un contenedor, en
// marcha o terminado, con la de errores intercalada.
func Logs(ctx context.Context, id string, tail int) (string, error) {
	out, err := runCaptured(ctx, "docker logs", []string{"logs", "--tail", strconv.Itoa(tail), "--", id})
	if err != nil {
		return "", err
	}
	if len(out) > maxLogs {
		out = out[len(out)-maxLogs:]
		if _, rest, ok := strings.Cut(out, "\n"); ok {
			out = rest
		}
	}
	return out, nil
}

// FollowLogs escribe en w la salida de un contenedor y la sigue hasta que el
// contenedor termina, ctx se cancela o w falla.
func FollowLogs(ctx context.Context, id string, tail int, w io.Writer) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "logs", "--follow", "--tail", strconv.Itoa(tail), "--", id)
	// Un solo escritor para las dos salidas: os/exec las copia en orden. Si w
	// falla, se termina el cliente: sin eso esperaría la próxima línea.
	out := &cancelingWriter{w: w, cancel: cancel}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	switch {
	case out.err != nil:
		return out.err
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return fmt.Errorf("docker logs: %w", err)
	}
	return nil
}

type cancelingWriter struct {
	w      io.Writer
	cancel context.CancelFunc
	err    error
}

func (c *cancelingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if err != nil {
		c.err = err
		c.cancel()
	}
	return n, err
}
