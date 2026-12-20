package docker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"
	"time"
)

// ExecOptions agrupa los parámetros de una sesión interactiva con `docker exec`.
type ExecOptions struct {
	Container string
	User      string
	WorkDir   string
	Env       map[string]string
	Command   []string
}

// AttachError indica que la sesión interactiva terminó con un código distinto de cero.
type AttachError struct {
	ExitCode int
	Err      error
}

func (e *AttachError) Error() string {
	if e.ExitCode != 0 {
		return fmt.Sprintf("la sesión interactiva terminó con código %d: %v", e.ExitCode, e.Err)
	}
	return fmt.Sprintf("falló la sesión interactiva: %v", e.Err)
}

func (e *AttachError) Unwrap() error {
	return e.Err
}

// ExecArgs construye los argumentos de `docker exec -it --user <u> [-w <dir>] [-e K=V…] <contenedor> <comando...>`.
func ExecArgs(opts ExecOptions) []string {
	args := []string{"exec", "-it", "--user", opts.User}
	if opts.WorkDir != "" {
		args = append(args, "-w", opts.WorkDir)
	}
	for _, k := range slices.Sorted(maps.Keys(opts.Env)) {
		args = append(args, "-e", k+"="+opts.Env[k])
	}
	args = append(args, opts.Container)
	return append(args, opts.Command...)
}

// AttachIDEnv es la variable que marca el proceso que abre cada Attach dentro
// del contenedor, para encontrarlo si el cliente de docker se corta.
const AttachIDEnv = "YOBY_ATTACH_ID"

// Attach ejecuta una sesión interactiva con `docker exec`, heredando stdin,
// stdout y stderr de yoby. No ata el proceso hijo al ctx del comando: suscribe
// SIGTERM, SIGHUP y os.Interrupt, reenvía solo SIGTERM y SIGHUP al hijo, ignora
// SIGINT en el padre (le llega al hijo por la terminal) y traduce cualquier
// salida distinta de 0 a *AttachError.
//
// Cortar el cliente de docker (cerrar la ventana, una conexión SSH que se
// cae) no termina el proceso de adentro: queda vivo y conectado a la sesión.
// Por eso, si la sesión no termina con 0, Attach le manda SIGHUP al proceso
// que abrió, marcado con AttachIDEnv.
func Attach(opts ExecOptions) error {
	id, err := newAttachID()
	if err != nil {
		return &AttachError{Err: err}
	}
	// Mientras dura la limpieza, una segunda señal no corta a yoby.
	hold := make(chan os.Signal, 1)
	signal.Notify(hold, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(hold)

	marked := opts
	marked.Env = maps.Clone(opts.Env)
	if marked.Env == nil {
		marked.Env = map[string]string{}
	}
	marked.Env[AttachIDEnv] = id
	err = runInteractive("docker", ExecArgs(marked), os.Stdin, os.Stdout, os.Stderr)
	if err != nil {
		reapAttach(opts.Container, opts.User, id)
	}
	return err
}

func newAttachID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// reapAttachScript manda SIGHUP, dentro del contenedor, al proceso que abrió
// un `docker exec` con la marca $1: el que la tiene en su entorno y no tiene
// padre en el contenedor (PPid 0). Los procesos que lo heredan (el servidor
// de zellij que creó la sesión y sus paneles) tienen otro padre.
const reapAttachScript = `t="` + AttachIDEnv + `=$1"
for d in /proc/[0-9]*; do
  grep -qx 'PPid:[[:space:]]*0' "$d/status" 2>/dev/null || continue
  tr '\0' '\n' < "$d/environ" 2>/dev/null | grep -qxF "$t" || continue
  kill -HUP "${d#/proc/}" 2>/dev/null
done
exit 0`

// reapAttach corre reapAttachScript con un plazo propio; un fallo no se
// informa: la sesión ya terminó con su propio error.
func reapAttach(container, user, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = Exec(ctx, RunOptions{Container: container, User: user, Args: []string{"sh", "-c", reapAttachScript, "sh", id}})
}

func runInteractive(binary string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	sigCh := make(chan os.Signal, 8)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	defer signal.Stop(sigCh)

	cmd := exec.Command(binary, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return &AttachError{Err: err}
	}

	done := make(chan struct{})
	fwdDone := make(chan struct{})
	go func() {
		defer close(fwdDone)
		for {
			select {
			case sig := <-sigCh:
				if sig == syscall.SIGTERM || sig == syscall.SIGHUP {
					if cmd.Process != nil {
						_ = cmd.Process.Signal(sig)
					}
				}
				// os.Interrupt (SIGINT) se ignora en el padre: llega al hijo por la terminal.
			case <-done:
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	close(done)
	<-fwdDone

	if waitErr != nil {
		code := 1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		}
		return &AttachError{ExitCode: code, Err: waitErr}
	}
	return nil
}
