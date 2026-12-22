package sshagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Archivos de estado que viven junto al socket propio del agente (ADR-0035).
// Ninguno es secreto: en la máquina actual, el contenedor los ve en solo
// lectura.
const (
	// PIDFileName guarda el PID del agente, para detenerlo desde otro proceso.
	PIDFileName = "agent.pid"
	// ReadyFileName existe solo si el agente se arrancó sin vencimiento y se
	// cargaron todas sus llaves.
	ReadyFileName = "agent.ready"
)

// ErrPassphraseRequired indica que una llave privada requiere passphrase y no hay terminal interactiva.
var ErrPassphraseRequired = errors.New("la llave privada requiere su passphrase y no hay terminal interactiva disponible")

var agentPIDPattern = regexp.MustCompile(`SSH_AGENT_PID=([0-9]+)`)

// IsAlive dice si un agente SSH responde en socketPath. Un fallo al
// comprobarlo cuenta como que no; para decidir si se reemplaza, IsReady lo
// distingue.
func IsAlive(ctx context.Context, socketPath string) bool {
	alive, err := probe(ctx, socketPath)
	return alive && err == nil
}

// probe comprueba con `ssh-add -l` si un agente responde en socketPath. Las
// salidas 0 (con llaves) y 1 (sin llaves) significan que responde; 2, que no se
// pudo contactar. Cualquier otra cosa (ssh-add no arranca, lo corta una señal,
// termina ctx) no dice nada del agente: es un error.
func probe(ctx context.Context, socketPath string) (bool, error) {
	if strings.TrimSpace(socketPath) == "" {
		return false, nil
	}
	if _, err := os.Lstat(socketPath); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}

	cmd := exec.CommandContext(ctx, "ssh-add", "-l")
	cmd.Env = withEnv(os.Environ(), map[string]string{
		"SSH_AUTH_SOCK":       socketPath,
		"SSH_ASKPASS_REQUIRE": "never",
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil

	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.As(err, &exitErr) && exitErr.ExitCode() == 1:
		return true, nil
	case errors.As(err, &exitErr) && exitErr.ExitCode() == 2:
		return false, nil
	}
	return false, fmt.Errorf("no se pudo comprobar el agente de %s: ssh-add -l: %w", socketPath, err)
}

// IsReady comprueba si el agente que responde en socketPath quedó listo para
// reutilizarse: sin vencimiento y con todas sus llaves cargadas (MarkReady).
// Uno que responde sin la marca es una carga cortada o un temporal huérfano. Un
// error significa que no se pudo saber: quien llama no debe reemplazarlo.
func IsReady(ctx context.Context, socketPath string) (bool, error) {
	if strings.TrimSpace(socketPath) == "" {
		return false, nil
	}
	info, err := os.Lstat(sibling(socketPath, ReadyFileName))
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return probe(ctx, socketPath)
}

// Exists dice si queda algo de un agente de socketPath: su socket o su PID.
func Exists(socketPath string) bool {
	for _, p := range []string{socketPath, sibling(socketPath, PIDFileName)} {
		if _, err := os.Lstat(p); err == nil || !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

// MarkReady deja constancia de que el agente de socketPath terminó de cargar
// sus llaves.
func MarkReady(socketPath string) error {
	return os.WriteFile(sibling(socketPath, ReadyFileName), nil, 0o600)
}

func sibling(socketPath, name string) string {
	return filepath.Join(filepath.Dir(socketPath), name)
}

// Start inicia un ssh-agent dedicado escuchando en socketPath, escribe su PID
// en agent.pid junto al socket y lo devuelve. Con lifetimeSeconds mayor que 0,
// las llaves vencen (-t); con 0, no. Quita un agent.ready anterior: el agente
// nuevo no está listo hasta MarkReady.
func Start(ctx context.Context, socketPath string, lifetimeSeconds int) (int, error) {
	if strings.TrimSpace(socketPath) == "" {
		return 0, errors.New("ssh-agent: la ruta del socket no puede estar vacía")
	}
	if lifetimeSeconds < 0 {
		return 0, fmt.Errorf("ssh-agent: tiempo de vida inválido %d", lifetimeSeconds)
	}
	if err := removeIfExists(sibling(socketPath, ReadyFileName)); err != nil {
		return 0, err
	}

	args := []string{"-s", "-a", socketPath}
	if lifetimeSeconds > 0 {
		args = append(args, "-t", strconv.Itoa(lifetimeSeconds))
	}
	cmd := exec.CommandContext(ctx, "ssh-agent", args...)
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
	if err := os.WriteFile(sibling(socketPath, PIDFileName), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		// Sin su PID, otro proceso no podría detenerlo.
		return 0, errors.Join(fmt.Errorf("ssh-agent: no se pudo guardar el PID: %w", err), stopAgent(context.Background(), socketPath, pid))
	}
	return pid, nil
}

// StopTracked detiene el agente pid, que arrancó quien llama, con las mismas
// reglas que StopBySocket.
func StopTracked(ctx context.Context, socketPath string, pid int) error {
	return stopAgent(ctx, socketPath, pid)
}

// StopBySocket detiene el agente de socketPath que arrancó otro proceso, con
// el PID de agent.pid, y borra su socket, agent.pid y agent.ready. Solo toca
// el proceso si es `ssh-agent -a <socketPath>`: con un PID ajeno o reutilizado,
// o sin agent.pid, solo limpia los archivos.
func StopBySocket(ctx context.Context, socketPath string) error {
	if strings.TrimSpace(socketPath) == "" {
		return errors.New("ssh-agent: la ruta del socket no puede estar vacía")
	}
	pid, _ := readPID(sibling(socketPath, PIDFileName))
	return stopAgent(ctx, socketPath, pid)
}

// stopAgent termina el agente pid de socketPath y borra sus archivos. Si
// `ssh-agent -k` falla o no alcanza, lo termina con SIGKILL. Si aun así sigue
// vivo, conserva el socket y agent.pid para que otro comando lo reintente, sin
// agent.ready para que nadie lo reutilice, y devuelve el error.
func stopAgent(ctx context.Context, socketPath string, pid int) error {
	if isAgentOf(pid, socketPath) {
		stopErr := Stop(ctx, pid)
		if isAgentOf(pid, socketPath) {
			if err := killProcess(pid); err != nil {
				stopErr = errors.Join(stopErr, err)
			}
			for deadline := time.Now().Add(killWait); isAgentOf(pid, socketPath) && time.Now().Before(deadline); {
				time.Sleep(10 * time.Millisecond)
			}
		}
		if isAgentOf(pid, socketPath) {
			return errors.Join(fmt.Errorf("el agente de %s (pid %d) sigue en marcha", socketPath, pid), stopErr,
				removeIfExists(sibling(socketPath, ReadyFileName)))
		}
	}
	return removeFiles(socketPath)
}

// killWait es cuánto se espera después de SIGKILL.
const killWait = 2 * time.Second

// killProcess manda SIGKILL. Los tests lo reemplazan.
var killProcess = func(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }

func readPID(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid, err == nil && pid > 1
}

// isAgentOf dice si pid es un ssh-agent que escucha en socketPath, según
// /proc/<pid>/cmdline (Linux, ADR-0002).
func isAgentOf(pid int, socketPath string) bool {
	if pid <= 1 {
		return false
	}
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return false
	}
	argv := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	if filepath.Base(argv[0]) != "ssh-agent" {
		return false
	}
	for i := 1; i+1 < len(argv); i++ {
		if argv[i] == "-a" {
			return argv[i+1] == socketPath
		}
	}
	return false
}

// removeFiles borra el socket del agente y sus archivos de estado.
func removeFiles(socketPath string) error {
	return errors.Join(
		removeIfExists(sibling(socketPath, ReadyFileName)),
		removeIfExists(socketPath),
		removeIfExists(sibling(socketPath, PIDFileName)),
	)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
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
	return fmt.Errorf("ssh-agent -k (pid %d): el proceso no terminó", pid)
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
		strings.Contains(lower, "askpass")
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
