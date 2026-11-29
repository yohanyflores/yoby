package sshagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DefaultLifetimeSeconds es el tiempo de vida de las llaves en el agente temporal (15 min).
const DefaultLifetimeSeconds = 900

// ErrPassphraseRequired indica que una llave privada requiere passphrase y no hay terminal interactiva.
var ErrPassphraseRequired = errors.New("la llave privada requiere su passphrase y no hay terminal interactiva disponible")

var agentPIDPattern = regexp.MustCompile(`SSH_AGENT_PID=([0-9]+)`)

// IsAlive comprueba mediante `ssh-add -l` si un agente SSH responde en socketPath.
// Las salidas 0 (con llaves) o 1 (sin llaves) significan que responde; 2 o error, que no.
func IsAlive(ctx context.Context, socketPath string) bool {
	if strings.TrimSpace(socketPath) == "" {
		return false
	}
	if _, err := os.Lstat(socketPath); err != nil {
		return false
	}

	cmd := exec.CommandContext(ctx, "ssh-add", "-l")
	cmd.Env = withEnv(os.Environ(), map[string]string{
		"SSH_AUTH_SOCK":       socketPath,
		"SSH_ASKPASS_REQUIRE": "never",
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil

	err := cmd.Run()
	if err == nil {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return true
	}
	return false
}

// Start inicia un ssh-agent dedicado escuchando en socketPath con -t lifetimeSeconds
// y devuelve su PID leído de la salida del proceso.
func Start(ctx context.Context, socketPath string, lifetimeSeconds int) (int, error) {
	if strings.TrimSpace(socketPath) == "" {
		return 0, errors.New("ssh-agent: la ruta del socket no puede estar vacía")
	}
	if lifetimeSeconds <= 0 {
		lifetimeSeconds = DefaultLifetimeSeconds
	}

	cmd := exec.CommandContext(ctx, "ssh-agent", "-s", "-a", socketPath, "-t", strconv.Itoa(lifetimeSeconds))
	cmd.Env = withEnv(os.Environ(), map[string]string{
		"SSH_ASKPASS_REQUIRE": "never",
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail != "" {
			return 0, fmt.Errorf("ssh-agent -a %s: %w: %s", socketPath, err, detail)
		}
		return 0, fmt.Errorf("ssh-agent -a %s: %w", socketPath, err)
	}

	m := agentPIDPattern.FindStringSubmatch(stdout.String())
	if len(m) != 2 {
		return 0, fmt.Errorf("ssh-agent: no se pudo leer SSH_AGENT_PID de la salida: %q", strings.TrimSpace(stdout.String()))
	}
	pid, err := strconv.Atoi(m[1])
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("ssh-agent: PID inválido %q", m[1])
	}
	return pid, nil
}

// AddKey carga keyPath en el agente que escucha en socketPath.
// Siempre define SSH_ASKPASS_REQUIRE=never. Si hasTerminal es false, lanza ssh-add
// en una sesión nueva (Setsid) sin terminal de control para que nunca se cuelgue en /dev/tty.
func AddKey(ctx context.Context, socketPath, keyPath string, hasTerminal bool) error {
	if strings.TrimSpace(socketPath) == "" {
		return errors.New("ssh-add: la ruta del socket no puede estar vacía")
	}
	if strings.TrimSpace(keyPath) == "" {
		return errors.New("ssh-add: la ruta de la llave no puede estar vacía")
	}

	cmd := exec.CommandContext(ctx, "ssh-add", keyPath)
	cmd.Env = withEnv(os.Environ(), map[string]string{
		"SSH_AUTH_SOCK":       socketPath,
		"SSH_ASKPASS_REQUIRE": "never",
	})
	if !hasTerminal {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdin = nil
	} else {
		cmd.Stdin = os.Stdin
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if !hasTerminal && isPassphraseFailure(detail) {
			return fmt.Errorf("%w (%s): %s", ErrPassphraseRequired, keyPath, detail)
		}
		if detail != "" {
			return fmt.Errorf("ssh-add %s: %w: %s", keyPath, err, detail)
		}
		return fmt.Errorf("ssh-add %s: %w", keyPath, err)
	}
	return nil
}

// Stop detiene el ssh-agent indicado por pid mediante `ssh-agent -k`.
func Stop(ctx context.Context, pid int) error {
	if pid <= 0 {
		return nil
	}

	cmd := exec.CommandContext(ctx, "ssh-agent", "-k")
	cmd.Env = withEnv(os.Environ(), map[string]string{
		"SSH_AGENT_PID":       strconv.Itoa(pid),
		"SSH_ASKPASS_REQUIRE": "never",
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// Si el proceso ya no existe, no es un error de detención.
		if killErr := syscall.Kill(pid, 0); errors.Is(killErr, syscall.ESRCH) {
			return nil
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail != "" {
			return fmt.Errorf("ssh-agent -k (pid %d): %w: %s", pid, err, detail)
		}
		return fmt.Errorf("ssh-agent -k (pid %d): %w", pid, err)
	}

	// ssh-agent -k envía SIGTERM y retorna sin esperar a que el daemon termine.
	// Esperar brevemente hasta confirmar que el proceso salió para evitar carreras
	// al limpiar el socket o el directorio del agente.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if killErr := syscall.Kill(pid, 0); errors.Is(killErr, syscall.ESRCH) {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

// ListKeys devuelve las líneas de `ssh-add -l` del agente en socketPath (vacío si no tiene llaves).
func ListKeys(ctx context.Context, socketPath string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "ssh-add", "-l")
	cmd.Env = withEnv(os.Environ(), map[string]string{
		"SSH_AUTH_SOCK":       socketPath,
		"SSH_ASKPASS_REQUIRE": "never",
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return nil, nil
		}
		return nil, fmt.Errorf("ssh-add -l: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines, nil
}

func isPassphraseFailure(detail string) bool {
	lower := strings.ToLower(detail)
	return strings.Contains(lower, "passphrase") ||
		strings.Contains(lower, "/dev/tty") ||
		strings.Contains(lower, "askpass") ||
		strings.Contains(lower, "error loading key")
}

func withEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, skip := overrides[key]; skip {
				continue
			}
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}
