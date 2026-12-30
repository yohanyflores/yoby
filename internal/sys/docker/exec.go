package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
)

// CommandError indica que un comando no interactivo de Docker (`docker exec` o
// `docker run`) terminó con un código distinto de 0. Output tiene la salida
// estándar y la de error intercaladas, para el diagnóstico.
type CommandError struct {
	Op       string
	ExitCode int
	Output   string
	Err      error
}

func (e *CommandError) Error() string {
	msg := fmt.Sprintf("%s terminó con código %d", e.Op, e.ExitCode)
	if tail := e.Tail(1); tail != "" {
		msg += ": " + tail
	}
	return msg
}

func (e *CommandError) Unwrap() error { return e.Err }

// Tail devuelve las últimas n líneas no vacías de la salida, separadas por saltos de línea.
func (e *CommandError) Tail(n int) string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(e.Output, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, " \t\r"))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// RunOptions agrupa los parámetros de un comando no interactivo en un contenedor en marcha.
type RunOptions struct {
	Container string
	User      string
	WorkDir   string
	Env       map[string]string
	Args      []string
}

// ExecRunArgs construye los argumentos de
// `docker exec --user <u> [-w <dir>] [-e K=V…] <contenedor> <args…>`, sin -i ni -t.
func ExecRunArgs(opts RunOptions) []string {
	args := []string{"exec", "--user", opts.User}
	if opts.WorkDir != "" {
		args = append(args, "-w", opts.WorkDir)
	}
	for _, k := range slices.Sorted(maps.Keys(opts.Env)) {
		args = append(args, "-e", k+"="+opts.Env[k])
	}
	args = append(args, opts.Container)
	return append(args, opts.Args...)
}

// Exec ejecuta un comando no interactivo en un contenedor en marcha y captura
// su salida. Si el comando termina con un código distinto de 0 devuelve
// *CommandError con la salida; si Docker no responde, un error que envuelve
// ErrUnavailable. Ante un fallo que no tiene la forma de un error del daemon,
// le pregunta al daemon (probeDaemon): si no responde, el error envuelve
// ErrUnavailable y también el *CommandError.
func Exec(ctx context.Context, opts RunOptions) (string, error) {
	return runCaptured(ctx, "docker exec", ExecRunArgs(opts))
}

// Mount es un bind mount de una carpeta del host en un contenedor efímero.
type Mount struct {
	Source   string
	Target   string
	ReadOnly bool
}

// EphemeralOptions agrupa los parámetros de un contenedor efímero
// (`docker run --rm`). PassEnv son nombres de variables que se pasan desde el
// entorno del proceso por nombre (`-e NOMBRE`), sin escribir su valor en los
// argumentos; las que no están definidas se omiten.
type EphemeralOptions struct {
	Image      string
	Entrypoint string
	User       string
	WorkDir    string
	Env        map[string]string
	PassEnv    []string
	Mounts     []Mount
	Args       []string
}

// RunEphemeralArgs construye los argumentos de `docker run --rm --pull never …`
// para lookupEnv como fuente de las variables de PassEnv.
func RunEphemeralArgs(opts EphemeralOptions, lookupEnv func(string) (string, bool)) []string {
	args := []string{"run", "--rm", "--pull", "never"}
	if opts.Entrypoint != "" {
		args = append(args, "--entrypoint", opts.Entrypoint)
	}
	if opts.User != "" {
		args = append(args, "--user", opts.User)
	}
	for _, k := range slices.Sorted(maps.Keys(opts.Env)) {
		args = append(args, "-e", k+"="+opts.Env[k])
	}
	for _, name := range opts.PassEnv {
		if _, ok := lookupEnv(name); ok {
			args = append(args, "-e", name)
		}
	}
	for _, m := range opts.Mounts {
		spec := m.Source + ":" + m.Target
		if m.ReadOnly {
			spec += ":ro"
		}
		args = append(args, "-v", spec)
	}
	if opts.WorkDir != "" {
		args = append(args, "-w", opts.WorkDir)
	}
	args = append(args, opts.Image)
	return append(args, opts.Args...)
}

// RunEphemeral ejecuta un contenedor efímero que se borra al terminar, nunca
// descarga la imagen y captura su salida. Los errores son como los de Exec.
func RunEphemeral(ctx context.Context, opts EphemeralOptions) (string, error) {
	return runCaptured(ctx, "docker run", RunEphemeralArgs(opts, os.LookupEnv))
}

// Pull descarga imageRef con `docker pull --quiet`. Si el daemon no responde,
// el error envuelve ErrUnavailable; si falla con el daemon en marcha (sin red,
// por ejemplo), envuelve ErrPullFailed y el *CommandError con la salida. Como
// en Exec, ante un fallo ambiguo le pregunta al daemon.
func Pull(ctx context.Context, imageRef string) error { return PullPlatform(ctx, imageRef, "") }

// PullPlatform es Pull con la plataforma indicada; vacía, la del motor.
func PullPlatform(ctx context.Context, imageRef, platform string) error {
	args := []string{"pull", "--quiet"}
	if platform != "" {
		args = append(args, "--platform", platform)
	}
	_, err := runCaptured(ctx, "docker pull", append(args, imageRef))
	if err == nil || ctx.Err() != nil || errors.Is(err, ErrUnavailable) {
		return err
	}
	return fmt.Errorf("%w %s: %w", ErrPullFailed, imageRef, err)
}

func runCaptured(ctx context.Context, op string, args []string) (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	combined := &lockedBuffer{}
	var stderr bytes.Buffer
	cmd.Stdout = combined
	cmd.Stderr = io.MultiWriter(combined, &stderr)
	err := cmd.Run()
	out := combined.String()
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return out, fmt.Errorf("%s: %w", op, ctx.Err())
	}
	if looksLikeDaemonError(stderr.String()) {
		return out, fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr.String()))
	}
	var failure error = fmt.Errorf("%s: %w", op, err)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		failure = &CommandError{Op: op, ExitCode: exitErr.ExitCode(), Output: out, Err: err}
	}
	// El código de salida no distingue un fallo del comando de un cliente
	// que perdió la conexión a mitad (un EOF no tiene la forma de un error del
	// daemon): se le pregunta al daemon, con un plazo propio, como en
	// ComposeUp.
	if probeErr := probeDaemon(ctx); probeErr != nil {
		if errors.Is(probeErr, ErrUnavailable) {
			return out, fmt.Errorf("%w\n%w", probeErr, failure)
		}
		return out, fmt.Errorf("%s: %w", op, probeErr)
	}
	return out, failure
}

// lockedBuffer junta la salida estándar y la de error, que os/exec copia desde
// dos goroutines. Sin ReadFrom: io.Copy usaría el de bytes.Buffer, que trunca
// lo que la otra goroutine escribe mientras tanto.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// maxStreamStderr acota lo que se guarda de la salida de errores de
// ExecStream.
const maxStreamStderr = 64 * 1024

// ExecStream ejecuta un comando no interactivo en un contenedor en marcha con
// su salida estándar en stdout, como un flujo que no se acumula en memoria, y
// la salida de errores aparte, acotada (ADR-0028). Si el comando termina con
// un código distinto de 0 devuelve *CommandError con la salida de errores;
// los demás errores son como los de Exec.
func ExecStream(ctx context.Context, opts RunOptions, stdout io.Writer) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("%w: no se encontró el binario docker en el PATH", ErrUnavailable)
	}
	const op = "docker exec"
	cmd := exec.CommandContext(ctx, "docker", ExecRunArgs(opts)...)
	stderr := &cappedBuffer{max: maxStreamStderr}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", op, ctx.Err())
	}
	if looksLikeDaemonError(stderr.String()) {
		return fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(stderr.String()))
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		// Falló la escritura en stdout (quien lee cortó) u otro error de E/S.
		return fmt.Errorf("%s: %w", op, err)
	}
	failure := &CommandError{Op: op, ExitCode: exitErr.ExitCode(), Output: stderr.String(), Err: err}
	if probeErr := probeDaemon(ctx); probeErr != nil {
		if errors.Is(probeErr, ErrUnavailable) {
			return fmt.Errorf("%w\n%w", probeErr, failure)
		}
		return fmt.Errorf("%s: %w", op, probeErr)
	}
	return failure
}

// cappedBuffer guarda hasta max bytes y descarta el resto.
type cappedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.max - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
