package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// credentialsPattern reconoce la parte `usuario:clave@` (o `token@`) de una URL con esquema.
var credentialsPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s]*@`)

// queryPattern reconoce la consulta de una URL con esquema: el grupo 1 llega hasta el `?`
// inclusive y el grupo 2 es la consulta, que termina en un espacio, una comilla o el `#`.
var queryPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^\s?#'"]*\?)([^\s#'"]*)`)

// RedactCredentials quita las credenciales de las URLs con esquema que aparezcan en s:
// `usuario:clave@` o `token@` de la autoridad, y los valores de la consulta
// (`?access_token=…` queda `?access_token=`; un parámetro sin `=` se quita entero).
// Es seguro aplicarla a texto arbitrario.
func RedactCredentials(s string) string {
	s = credentialsPattern.ReplaceAllString(s, "${1}")
	return queryPattern.ReplaceAllStringFunc(s, func(m string) string {
		sub := queryPattern.FindStringSubmatch(m)
		return sub[1] + redactQuery(sub[2])
	})
}

// redactQuery conserva las claves de una consulta y quita sus valores. Los
// separadores `&` y `;` se normalizan a `&`.
func redactQuery(q string) string {
	var keys []string
	for _, param := range strings.FieldsFunc(q, func(r rune) bool { return r == '&' || r == ';' }) {
		if key, _, ok := strings.Cut(param, "="); ok {
			keys = append(keys, key+"=")
		}
	}
	return strings.Join(keys, "&")
}

// ErrMissingIdentity indica que git no tiene configurados user.name o user.email.
var ErrMissingIdentity = errors.New(
	"falta configurar la identidad de git (user.name y user.email); ejecute:\n" +
		"  git config --global user.name \"Tu Nombre\"\n" +
		"  git config --global user.email \"tu@correo.com\"",
)

// CheckIdentity verifica si git tiene configurados user.name y user.email en el
// entorno o configuración global/sistema del usuario, sin leer el .git/config
// del directorio de trabajo actual.
func CheckIdentity(ctx context.Context) error {
	return ensureIdentity(ctx, os.TempDir())
}

// CheckIdentityIn verifica si git tiene configurados user.name y user.email
// tomando en cuenta la configuración del repositorio en dir (además de global y entorno).
func CheckIdentityIn(ctx context.Context, dir string) error {
	return ensureIdentity(ctx, dir)
}

// Init inicializa un repositorio git en dir.
func Init(ctx context.Context, dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("git init: el directorio no puede estar vacío")
	}
	if _, err := runGit(ctx, "", "init", dir); err != nil {
		return fmt.Errorf("git init %s: %w", dir, err)
	}
	return nil
}

// Clone clona el repositorio remoto o local indicado por url en dir.
func Clone(ctx context.Context, url, dir string) error {
	return CloneWithEnv(ctx, url, dir, nil, false)
}

// CloneWithEnv clona el repositorio indicado por url en dir inyectando extraEnv.
// Siempre define SSH_ASKPASS_REQUIRE=never; cuando hasTerminal es false ejecuta
// git en una sesión nueva (Setsid) y con GIT_TERMINAL_PROMPT=0.
func CloneWithEnv(ctx context.Context, url, dir string, extraEnv map[string]string, hasTerminal bool) error {
	if strings.TrimSpace(url) == "" {
		return errors.New("git clone: la URL no puede estar vacía")
	}
	if strings.TrimSpace(dir) == "" {
		return errors.New("git clone: el directorio destino no puede estar vacío")
	}
	if _, err := runGitWithOpts(ctx, "", extraEnv, hasTerminal, "clone", "--", url, dir); err != nil {
		msg := fmt.Sprintf("git clone %s: %v", RedactCredentials(url), err)
		if extraEnv["GIT_SSH_COMMAND"] != "" && isSSHConnectionFailure(err.Error()) {
			msg += " (nota: el clonado de yoby usa una configuración SSH aislada por perfil y no lee ~/.ssh/config)"
		}
		return errors.New(msg)
	}
	return nil
}

// CheckBranchName verifica mediante `git check-ref-format --branch` que branch sea
// un nombre de rama git válido y sin caracteres de control ni guion inicial.
func CheckBranchName(ctx context.Context, branch string) error {
	if branch == "" {
		return nil
	}
	if !utf8.ValidString(branch) {
		return fmt.Errorf("nombre de rama inválido: contiene bytes UTF-8 inválidos")
	}
	for _, r := range branch {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("nombre de rama inválido: contiene caracteres de control")
		}
	}
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("nombre de rama inválido %q: no puede empezar con '-'", branch)
	}
	if _, err := runGit(ctx, "", "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("nombre de rama inválido %q", branch)
	}
	return nil
}

// SwitchBranch posiciona el repositorio en dir sobre branch sin llamadas a la red:
// 1. Si ya existe refs/heads/<branch>, permanece en ella.
// 2. Si existe refs/remotes/origin/<branch>, crea la rama local siguiéndola.
// 3. Si no, crea la rama local nueva desde la rama por defecto, sin push.
func SwitchBranch(ctx context.Context, dir, branch string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("git switch: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(branch) == "" {
		return nil
	}

	if _, err := runGit(ctx, dir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		if _, swErr := runGit(ctx, dir, "switch", branch); swErr != nil {
			return fmt.Errorf("git switch %s: %w", branch, swErr)
		}
		return nil
	}

	if _, err := runGit(ctx, dir, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+branch); err == nil {
		if _, swErr := runGit(ctx, dir, "switch", "-c", branch, "--track", "origin/"+branch); swErr != nil {
			return fmt.Errorf("git switch -c %s --track origin/%s: %w", branch, branch, swErr)
		}
		return nil
	}

	if _, swErr := runGit(ctx, dir, "switch", "-c", branch); swErr != nil {
		return fmt.Errorf("git switch -c %s: %w", branch, swErr)
	}
	return nil
}

// CurrentBranch devuelve el nombre de la rama actual del repositorio en dir.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, "symbolic-ref", "--short", "HEAD")
	if err == nil {
		return strings.TrimSpace(out), nil
	}
	out, err = runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD en %s: %w", dir, err)
	}
	return strings.TrimSpace(out), nil
}

// CommitFiles agrega los archivos indicados y crea un commit local únicamente
// con esos archivos (`git add -- ...` y `git commit --only -m ... -- ...`),
// sin alterar otros cambios del usuario estén o no en el stage.
// No ejecuta ni expone operaciones de push ni pull.
func CommitFiles(ctx context.Context, dir string, files []string, message string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("git commit: el directorio no puede estar vacío")
	}
	if len(files) == 0 {
		return errors.New("git commit: debe indicar al menos un archivo")
	}
	if strings.TrimSpace(message) == "" {
		return errors.New("git commit: el mensaje no puede estar vacío")
	}

	if err := ensureIdentity(ctx, dir); err != nil {
		return err
	}

	addArgs := append([]string{"add", "--"}, files...)
	if _, err := runGit(ctx, dir, addArgs...); err != nil {
		return fmt.Errorf("git add: %w", err)
	}

	commitArgs := append([]string{"commit", "--only", "-m", message, "--"}, files...)
	if _, err := runGit(ctx, dir, commitArgs...); err != nil {
		// Revertir el stage de los archivos agregados sin cancelación para no dejar basura en el índice.
		resetCtx := context.WithoutCancel(ctx)
		resetArgs := append([]string{"reset", "-q", "HEAD", "--"}, files...)
		if _, resetErr := runGit(resetCtx, dir, resetArgs...); resetErr != nil {
			rmArgs := append([]string{"rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, files...)
			_, _ = runGit(resetCtx, dir, rmArgs...)
		}
		if isIdentityError(err) {
			return ErrMissingIdentity
		}
		return fmt.Errorf("git commit: %w", err)
	}
	return nil
}

func ensureIdentity(ctx context.Context, dir string) error {
	hasName := strings.TrimSpace(gitConfigGet(ctx, dir, "user.name")) != "" ||
		(strings.TrimSpace(os.Getenv("GIT_AUTHOR_NAME")) != "" && strings.TrimSpace(os.Getenv("GIT_COMMITTER_NAME")) != "")
	hasEmail := strings.TrimSpace(gitConfigGet(ctx, dir, "user.email")) != "" ||
		strings.TrimSpace(os.Getenv("EMAIL")) != "" ||
		(strings.TrimSpace(os.Getenv("GIT_AUTHOR_EMAIL")) != "" && strings.TrimSpace(os.Getenv("GIT_COMMITTER_EMAIL")) != "")

	if !hasName || !hasEmail {
		return ErrMissingIdentity
	}
	return nil
}

func gitConfigGet(ctx context.Context, dir, key string) string {
	out, err := runGit(ctx, dir, "config", "--get", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func isIdentityError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "author identity unknown") ||
		strings.Contains(msg, "please tell me who you are") ||
		strings.Contains(msg, "unable to auto-detect email") ||
		strings.Contains(msg, "empty ident name")
}

func isSSHConnectionFailure(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "could not resolve hostname") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "host key verification failed") ||
		strings.Contains(lower, "could not read from remote repository")
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return runGitWithOpts(ctx, dir, nil, false, args...)
}

func runGitWithOpts(ctx context.Context, dir string, extraEnv map[string]string, hasTerminal bool, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}

	overrides := map[string]string{
		"SSH_ASKPASS_REQUIRE": "never",
	}
	if !hasTerminal {
		overrides["GIT_TERMINAL_PROMPT"] = "0"
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdin = nil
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
	for k, v := range extraEnv {
		overrides[k] = v
	}
	cmd.Env = mergeEnv(os.Environ(), overrides)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.String(), fmt.Errorf("operación interrumpida: %w", ctxErr)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		// La salida de git puede repetir la URL con sus credenciales.
		detail = RedactCredentials(detail)
		if detail != "" {
			return stdout.String(), fmt.Errorf("%w: %s", err, detail)
		}
		return stdout.String(), err
	}
	return stdout.String(), nil
}

func mergeEnv(base []string, overrides map[string]string) []string {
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
