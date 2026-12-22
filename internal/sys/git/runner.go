package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	// ErrRelay indica un fallo de transporte, protocolo o proceso del relevo de Git
	// (contenedor desechable o servidor del relevo). Nunca se traduce a un estado
	// del repositorio ni a ErrRevisionNotFound.
	ErrRelay = errors.New("fallo en el relevo de git")

	// ErrMissingRunner indica que se invocó una operación de Git sobre un
	// repositorio expuesto sin un ejecutor adjunto en el contexto.
	ErrMissingRunner = errors.New("falta el ejecutor de git en el contexto")

	// ErrTargetNotAllowed indica que se intentó ejecutar el Git del target sin
	// el permiso explícito en el contexto.
	ErrTargetNotAllowed = errors.New("ejecución de git en el target no autorizada en el contexto")

	// ErrDirNotFound indica que el directorio de trabajo pedido para una
	// operación de Git no existe (en el contenedor del relevo o en el target).
	// No es un fallo del relevo (ErrRelay): el repo figura como no disponible.
	ErrDirNotFound = errors.New("directorio de repositorio ausente")
)

// DirNotFoundError representa la ausencia del directorio de trabajo pedido a
// Git. Desenvuelve tanto a ErrDirNotFound como a os.ErrNotExist.
type DirNotFoundError struct {
	Dir string
}

func (e *DirNotFoundError) Error() string {
	return fmt.Sprintf("%s: %s", ErrDirNotFound.Error(), e.Dir)
}

func (e *DirNotFoundError) Is(target error) bool {
	return target == ErrDirNotFound || target == os.ErrNotExist
}

// ExitError indica que un proceso git terminó con un código de salida distinto
// de cero, tanto si corrió en el target como a través del relevo.
type ExitError struct {
	Code   int
	Detail string
}

func (e *ExitError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("exit status %d: %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

// RunOptions describe una invocación puntual de `git`.
type RunOptions struct {
	Dir         string
	Args        []string
	ExtraEnv    map[string]string
	Stdin       []byte
	HasTerminal bool
}

// ProcOptions describe el arranque de un proceso interactivo de `git`
// (por ejemplo, `git update-ref --stdin`).
type ProcOptions struct {
	Dir      string
	Args     []string
	ExtraEnv map[string]string
}

// ProcWaitResult recoge el resto de stdout y stderr al finalizar un proceso interactivo.
type ProcWaitResult struct {
	Stdout string
	Stderr string
}

// Proc representa un proceso interactivo de `git` en ejecución.
type Proc interface {
	Write(ctx context.Context, data []byte) error
	Read(ctx context.Context) ([]byte, error)
	CloseStdin(ctx context.Context) error
	Wait(ctx context.Context) (ProcWaitResult, error)
	Kill(ctx context.Context) error
}

// Runner ejecuta invocaciones puntuales e interactivas de `git`
// (en el target o a través del relevo en contenedor).
type Runner interface {
	Run(ctx context.Context, opts RunOptions) (stdout string, err error)
	StartProc(ctx context.Context, opts ProcOptions) (Proc, error)
}

// StderrRunner es un Runner que además devuelve la salida de errores de git
// cuando terminó con 0: Git sale 0 aunque no haya podido leer una parte del
// repositorio, y solo lo dice ahí (ADR-0033).
type StderrRunner interface {
	Runner
	RunStderr(ctx context.Context, opts RunOptions) (stdout, stderr string, err error)
}

type runnerContextKey struct{}
type targetAllowedContextKey struct{}

// WithRunner adjunta r al contexto para las operaciones de Git sobre repos expuestos.
func WithRunner(ctx context.Context, r Runner) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, runnerContextKey{}, r)
}

// RunnerFromContext devuelve el ejecutor adjunto en ctx, o nil si no hay ninguno.
func RunnerFromContext(ctx context.Context) Runner {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(runnerContextKey{}).(Runner)
	return r
}

// AllowTargetExecution otorga permiso explícito en ctx para ejecutar el binario
// `git` del target. Solo deben llamarlo las operaciones autorizadas (clonado,
// identidad global y catálogo).
func AllowTargetExecution(ctx context.Context) context.Context {
	return context.WithValue(ctx, targetAllowedContextKey{}, true)
}

func isTargetExecutionAllowed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	allowed, _ := ctx.Value(targetAllowedContextKey{}).(bool)
	return allowed
}

func exposedRunner(ctx context.Context) (Runner, error) {
	r := RunnerFromContext(ctx)
	if r == nil {
		return nil, ErrMissingRunner
	}
	return r, nil
}

// TargetRunner devuelve el ejecutor que invoca el binario `git` del target.
// Exige que el contexto tenga permiso explícito mediante AllowTargetExecution.
func TargetRunner() Runner {
	return targetRunner{}
}

type targetRunner struct{}

func (r targetRunner) Run(ctx context.Context, opts RunOptions) (string, error) {
	stdout, _, err := r.RunStderr(ctx, opts)
	return stdout, err
}

func (targetRunner) RunStderr(ctx context.Context, opts RunOptions) (string, string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", "", ErrTargetNotAllowed
	}

	cmd := exec.CommandContext(ctx, "git", opts.Args...)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	} else {
		cmd.Dir = "/"
	}

	overrides := map[string]string{
		"SSH_ASKPASS_REQUIRE": "never",
	}
	if !opts.HasTerminal {
		overrides["GIT_TERMINAL_PROMPT"] = "0"
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdin = nil
		if opts.Stdin != nil {
			cmd.Stdin = bytes.NewReader(opts.Stdin)
		}
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			// Con Setsid, git lidera su propio grupo de procesos: matar todo el árbol (git + ssh/ext).
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			return cmd.Process.Kill()
		}
	} else {
		cmd.Stdin = os.Stdin
	}
	cmd.WaitDelay = 2 * time.Second
	for k, v := range opts.ExtraEnv {
		overrides[k] = v
	}
	cmd.Env = sanitizeTargetGitEnv(os.Environ(), overrides)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.String(), "", fmt.Errorf("operación interrumpida: %w", ctxErr)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		// La salida de git puede repetir la URL con sus credenciales.
		detail = RedactCredentials(detail)
		var execErr *exec.ExitError
		if errors.As(err, &execErr) {
			return stdout.String(), "", &ExitError{Code: execErr.ExitCode(), Detail: detail}
		}
		if detail != "" {
			return stdout.String(), "", fmt.Errorf("%w: %s", err, detail)
		}
		return stdout.String(), "", err
	}
	return stdout.String(), RedactCredentials(stderr.String()), nil
}

func (targetRunner) StartProc(ctx context.Context, opts ProcOptions) (Proc, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}

	cmd := exec.CommandContext(ctx, "git", opts.Args...)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	} else {
		cmd.Dir = "/"
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 2 * time.Second

	overrides := map[string]string{
		"SSH_ASKPASS_REQUIRE": "never",
		"GIT_TERMINAL_PROMPT": "0",
	}
	for k, v := range opts.ExtraEnv {
		overrides[k] = v
	}
	cmd.Env = sanitizeTargetGitEnv(os.Environ(), overrides)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("abrir stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("abrir stdout: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}

	return &localProc{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		stderr: &stderr,
	}, nil
}

type localProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *bytes.Buffer

	closeMu     sync.Mutex
	stdinClosed bool

	waitOnce sync.Once
	waitRes  ProcWaitResult
	waitErr  error
}

func (p *localProc) Write(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("operación interrumpida: %w", err)
	}
	_, err := p.stdin.Write(data)
	return err
}

func (p *localProc) Read(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("operación interrumpida: %w", err)
	}
	buf := make([]byte, 4096)
	n, err := p.stdout.Read(buf)
	if n > 0 {
		return buf[:n], err
	}
	return nil, err
}

func (p *localProc) CloseStdin(context.Context) error {
	p.closeMu.Lock()
	defer p.closeMu.Unlock()
	if p.stdinClosed {
		return nil
	}
	p.stdinClosed = true
	return p.stdin.Close()
}

func (p *localProc) Wait(ctx context.Context) (ProcWaitResult, error) {
	p.waitOnce.Do(func() {
		rem, _ := io.ReadAll(p.stdout)
		waitErr := p.cmd.Wait()
		stderrStr := p.stderr.String()
		p.waitRes = ProcWaitResult{
			Stdout: string(rem),
			Stderr: stderrStr,
		}
		if waitErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				p.waitErr = fmt.Errorf("operación interrumpida: %w", ctxErr)
				return
			}
			detail := RedactCredentials(strings.TrimSpace(stderrStr))
			var execErr *exec.ExitError
			if errors.As(waitErr, &execErr) {
				p.waitErr = &ExitError{Code: execErr.ExitCode(), Detail: detail}
				return
			}
			p.waitErr = waitErr
		}
	})
	return p.waitRes, p.waitErr
}

func (p *localProc) Kill(context.Context) error {
	if p.cmd.Process == nil {
		return nil
	}
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	err := p.cmd.Process.Kill()
	if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

// isStrippedGitEnvKey identifica las variables de entorno de Git que se quitan
// del entorno heredado al invocar Git en el target, para no redirigir hacia
// repos expuestos ni inyectar configuración o protocolos (ADR-0021).
// Se conservan GIT_CONFIG_GLOBAL, GIT_CONFIG_SYSTEM, GIT_CONFIG_NOSYSTEM y GIT_TEMPLATE_DIR.
func isStrippedGitEnvKey(key string) bool {
	switch key {
	case "GIT_DIR",
		"GIT_WORK_TREE",
		"GIT_COMMON_DIR",
		"GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_NAMESPACE",
		"GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT",
		"GIT_CONFIG",
		"GIT_ALLOW_PROTOCOL":
		return true
	}
	return strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_")
}

func sanitizeTargetGitEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			if isStrippedGitEnvKey(key) {
				continue
			}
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
