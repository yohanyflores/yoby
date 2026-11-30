package devcontainer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
)

// UpOptions agrupa los parámetros para invocar `devcontainer up`.
type UpOptions struct {
	NodeBin         string
	CLIScript       string
	WorkspaceFolder string
	OverrideConfig  string
	IDLabels        map[string]string
	Recreate        bool
}

// UpResult resume la salida JSON estructurada de `devcontainer up`.
type UpResult struct {
	Outcome               string `json:"outcome"`
	ContainerID           string `json:"containerId"`
	RemoteUser            string `json:"remoteUser"`
	RemoteWorkspaceFolder string `json:"remoteWorkspaceFolder"`
}

// ExecOptions agrupa los parámetros para invocar `devcontainer exec`.
type ExecOptions struct {
	NodeBin         string
	CLIScript       string
	WorkspaceFolder string
	OverrideConfig  string
	IDLabels        map[string]string
	Command         []string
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

// UpArgs construye los argumentos para `node <CLIScript> up ...`.
func UpArgs(opts UpOptions) []string {
	args := []string{
		opts.CLIScript,
		"up",
		"--workspace-folder", opts.WorkspaceFolder,
		"--override-config", opts.OverrideConfig,
		"--mount-workspace-git-root", "false",
		"--log-format", "json",
	}
	for _, k := range slices.Sorted(maps.Keys(opts.IDLabels)) {
		args = append(args, "--id-label", fmt.Sprintf("%s=%s", k, opts.IDLabels[k]))
	}
	if opts.Recreate {
		args = append(args, "--remove-existing-container")
	}
	return args
}

// ExecArgs construye los argumentos para `node <CLIScript> exec ...`.
func ExecArgs(opts ExecOptions) []string {
	args := []string{
		opts.CLIScript,
		"exec",
		"--workspace-folder", opts.WorkspaceFolder,
		"--override-config", opts.OverrideConfig,
	}
	for _, k := range slices.Sorted(maps.Keys(opts.IDLabels)) {
		args = append(args, "--id-label", fmt.Sprintf("%s=%s", k, opts.IDLabels[k]))
	}
	args = append(args, opts.Command...)
	return args
}

// Up ejecuta `devcontainer up` con el runtime fijado y devuelve el containerId resultante.
func Up(ctx context.Context, opts UpOptions) (UpResult, error) {
	cmd := exec.CommandContext(ctx, opts.NodeBin, UpArgs(opts)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		tail := summarizeLogTail(stderr.String(), stdout.String(), 10)
		if tail != "" {
			return UpResult{}, fmt.Errorf("devcontainer up falló (%v):\n%s", err, tail)
		}
		return UpResult{}, fmt.Errorf("devcontainer up falló: %w", err)
	}

	res, parseErr := parseUpOutput(stdout.Bytes())
	if parseErr != nil {
		tail := summarizeLogTail(stderr.String(), stdout.String(), 10)
		return UpResult{}, fmt.Errorf("no se pudo leer la salida de devcontainer up (%w):\n%s", parseErr, tail)
	}
	if res.Outcome != "" && res.Outcome != "success" {
		tail := summarizeLogTail(stderr.String(), stdout.String(), 10)
		return UpResult{}, fmt.Errorf("devcontainer up devolvió outcome=%q:\n%s", res.Outcome, tail)
	}
	if res.ContainerID == "" {
		return UpResult{}, errors.New("devcontainer up no devolvió containerId")
	}
	return res, nil
}

// Exec ejecuta un comando no interactivo dentro del contenedor mediante `devcontainer exec`.
func Exec(ctx context.Context, opts ExecOptions) (string, string, error) {
	cmd := exec.CommandContext(ctx, opts.NodeBin, ExecArgs(opts)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// Attach ejecuta una sesión interactiva heredando stdin, stdout y stderr de yoby.
// No ata el proceso hijo al ctx del comando: suscribe SIGTERM, SIGHUP y os.Interrupt,
// reenvía solo SIGTERM y SIGHUP al hijo, ignora SIGINT en el padre (le llega al hijo
// por la terminal) y traduce cualquier salida distinta de 0 a *AttachError.
func Attach(opts ExecOptions) error {
	return runInteractive(opts.NodeBin, ExecArgs(opts), os.Stdin, os.Stdout, os.Stderr)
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

func parseUpOutput(data []byte) (UpResult, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return UpResult{}, errors.New("salida vacía")
	}
	var res UpResult
	if err := json.Unmarshal(trimmed, &res); err == nil && (res.ContainerID != "" || res.Outcome != "") {
		return res, nil
	}
	// Buscar el último objeto JSON válido línea por línea.
	lines := strings.Split(string(trimmed), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var candidate UpResult
		if err := json.Unmarshal([]byte(line), &candidate); err == nil && (candidate.ContainerID != "" || candidate.Outcome != "") {
			return candidate, nil
		}
	}
	return UpResult{}, fmt.Errorf("no se encontró JSON con containerId en %q", string(trimmed))
}

func summarizeLogTail(stderr, stdout string, maxLines int) string {
	var messages []string
	collect := func(raw string) {
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var entry struct {
				Text string `json:"text"`
			}
			if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &entry) == nil {
				text := strings.TrimSpace(entry.Text)
				if text != "" {
					messages = append(messages, text)
				}
				continue
			}
			messages = append(messages, line)
		}
	}
	collect(stderr)
	if len(messages) == 0 {
		collect(stdout)
	}
	if len(messages) > maxLines {
		messages = messages[len(messages)-maxLines:]
	}
	return strings.Join(messages, "\n")
}
