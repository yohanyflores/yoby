package remote

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// AttachArgs son los argumentos de `ssh -t` que conectan la terminal del host
// con la sesión de un workspace en el target (design.md decisión 7): una
// conexión propia, sin la maestra ni el agente, que ejecuta la copia de
// yoby (copyPath) con su subcomando de attach y el paso codificado. Un 255
// de la copia sale como 1 (serverScript), así que un 255 de `ssh` es de SSH.
func AttachArgs(alias, copyPath, subcommand, encoded string) ([]string, error) {
	cmd, err := RemoteCommand(serverScript, copyPath, subcommand, encoded)
	if err != nil {
		return nil, err
	}
	return []string{"-t", "-a", "-o", "ControlPath=none", "--", alias, cmd}, nil
}

// AttachExitError indica que la sesión remota terminó con un código distinto
// de 0 y de 255: el de la copia de yoby del target.
type AttachExitError struct {
	Code int
	Err  error
}

func (e *AttachExitError) Error() string {
	return fmt.Sprintf("la sesión terminó con código %d", e.Code)
}

func (e *AttachExitError) Unwrap() error { return e.Err }

// Attach ejecuta `ssh` con args y la terminal de yoby. Un 255, o un `ssh`
// que no arranca, es *Error con ErrSSHFailed; otro código distinto de 0,
// *AttachExitError.
func Attach(alias string, args []string) error {
	code, err := runInteractive("ssh", args, os.Stdin, os.Stdout, os.Stderr)
	switch {
	case err == nil && code == 0:
		return nil
	case err == nil && code != 255:
		return &AttachExitError{Code: code, Err: fmt.Errorf("ssh terminó con código %d", code)}
	case err == nil:
		err = errors.New("ssh terminó con código 255")
	}
	return &Error{Kind: ErrSSHFailed, Message: fmt.Sprintf("falló la conexión SSH con el target %s", alias), Err: err}
}

// runInteractive ejecuta binary con la terminal de yoby y devuelve su código
// de salida, o un error si no arrancó. Como `docker exec -it` en sys/docker,
// no ata el hijo a un contexto: reenvía SIGTERM y SIGHUP, e ignora SIGINT en
// el padre, que le llega al hijo por la terminal.
func runInteractive(binary string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	sigCh := make(chan os.Signal, 8)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	defer signal.Stop(sigCh)

	cmd := exec.Command(binary, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	done := make(chan struct{})
	fwdDone := make(chan struct{})
	go func() {
		defer close(fwdDone)
		for {
			select {
			case sig := <-sigCh:
				if sig == syscall.SIGTERM || sig == syscall.SIGHUP {
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	<-fwdDone
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			return exitErr.ExitCode(), nil
		}
		return 0, err
	}
	return 0, nil
}
