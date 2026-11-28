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
	if strings.TrimSpace(url) == "" {
		return errors.New("git clone: la URL no puede estar vacía")
	}
	if strings.TrimSpace(dir) == "" {
		return errors.New("git clone: el directorio destino no puede estar vacío")
	}
	if _, err := runGit(ctx, "", "clone", "--", url, dir); err != nil {
		return fmt.Errorf("git clone %s: %w", RedactCredentials(url), err)
	}
	return nil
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

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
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
