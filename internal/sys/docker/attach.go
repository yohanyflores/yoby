package docker

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"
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

// Attach ejecuta una sesión interactiva con `docker exec`, heredando stdin,
// stdout y stderr de yoby. No ata el proceso hijo al ctx del comando: suscribe
// SIGTERM, SIGHUP y os.Interrupt, reenvía solo SIGTERM y SIGHUP al hijo, ignora
// SIGINT en el padre (le llega al hijo por la terminal) y traduce cualquier
// salida distinta de 0 a *AttachError.
func Attach(opts ExecOptions) error {
	return runInteractive("docker", ExecArgs(opts), os.Stdin, os.Stdout, os.Stderr)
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
