package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

// GlobalIdentity contiene únicamente los campos de identidad (nombre y correo
// de user, author y committer) leídos de la configuración global de Git en el
// target para pasarlos en el saludo del relevo (ADR-0021).
type GlobalIdentity struct {
	UserName       string
	UserEmail      string
	AuthorName     string
	AuthorEmail    string
	CommitterName  string
	CommitterEmail string
}

// ReadGlobalIdentity lee la identidad global del usuario en el target usando el
// ejecutor del target desde `/` y con el entorno limpio (`--null`), tomando
// únicamente nombre y correo de `user`, `author` y `committer`. Por clave vale
// la última coincidencia, y el código de salida 1 cuenta como identidad vacía.
//
// `--includes` hace falta porque con `--global` Git no sigue los `include`, y la
// identidad suele vivir en un archivo incluido. Un `includeIf "gitdir:…"` no se
// puede evaluar desde `/`: la identidad que dependa de la carpeta del repo no
// se aplica, y la de la config del propio repo sí (design.md).
func ReadGlobalIdentity(ctx context.Context) (GlobalIdentity, error) {
	out, err := runGit(ctx, "", "config", "--global", "--includes", "--null", "--get-regexp", `^(user|author|committer)\.(name|email)$`)
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config --global", 1); allowed {
			return GlobalIdentity{}, nil
		} else {
			return GlobalIdentity{}, ferr
		}
	}
	return parseGlobalIdentityNull(out), nil
}

// ReadHostIdentity lee el user.name y el user.email que Git usa en esta
// máquina fuera de un repositorio, sin la configuración de sistema: las dos
// fuentes globales en su orden ($XDG_CONFIG_HOME/git/config y después
// ~/.gitconfig, que gana), o solo GIT_CONFIG_GLOBAL si está definida, con sus
// include. `--global` no sirve: si existe ~/.gitconfig, Git no lee la otra.
// Corre desde `/`, donde no hay configuración local (ADR-0027).
func ReadHostIdentity(ctx context.Context) (name, email string, err error) {
	out, err := runGitWithOpts(ctx, "", map[string]string{"GIT_CONFIG_NOSYSTEM": "1"}, false, nil,
		"config", "--includes", "--null", "--get-regexp", `^user\.(name|email)$`)
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config", 1); allowed {
			return "", "", nil
		} else {
			return "", "", ferr
		}
	}
	id := parseGlobalIdentityNull(out)
	return id.UserName, id.UserEmail, nil
}

func parseGlobalIdentityNull(out string) GlobalIdentity {
	var id GlobalIdentity
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		key, val, _ := strings.Cut(entry, "\n")
		switch strings.ToLower(key) {
		case "user.name":
			id.UserName = val
		case "user.email":
			id.UserEmail = val
		case "author.name":
			id.AuthorName = val
		case "author.email":
			id.AuthorEmail = val
		case "committer.name":
			id.CommitterName = val
		case "committer.email":
			id.CommitterEmail = val
		}
	}
	return id
}

// CheckIdentity verifica si git tiene configurados user.name y user.email en el
// entorno o configuración global/sistema del usuario, sin leer el .git/config
// del directorio de trabajo actual.
func CheckIdentity(ctx context.Context) error {
	return ensureIdentity(ctx, "")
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
	if _, err := runGitWithOpts(ctx, "", extraEnv, hasTerminal, nil, "-c", "protocol.ext.allow=never", "clone", "--", url, dir); err != nil {
		if extraEnv["GIT_SSH_COMMAND"] != "" && isSSHConnectionFailure(err.Error()) {
			return fmt.Errorf("git clone %s: %w (nota: el clonado de yoby usa una configuración SSH aislada por perfil y no lee ~/.ssh/config)", RedactCredentials(url), err)
		}
		return fmt.Errorf("git clone %s: %w", RedactCredentials(url), err)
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
		if errors.Is(err, ErrTargetNotAllowed) || errors.Is(err, ErrRelay) || ctx.Err() != nil {
			return fmt.Errorf("git check-ref-format: %w", err)
		}
		return fmt.Errorf("nombre de rama inválido %q: %w", branch, err)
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
	} else if errors.Is(err, ErrTargetNotAllowed) || errors.Is(err, ErrRelay) || ctx.Err() != nil {
		return fmt.Errorf("git show-ref: %w", err)
	}

	if _, err := runGit(ctx, dir, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+branch); err == nil {
		if _, swErr := runGit(ctx, dir, "switch", "-c", branch, "--track", "origin/"+branch); swErr != nil {
			return fmt.Errorf("git switch -c %s --track origin/%s: %w", branch, branch, swErr)
		}
		return nil
	} else if errors.Is(err, ErrTargetNotAllowed) || errors.Is(err, ErrRelay) || ctx.Err() != nil {
		return fmt.Errorf("git show-ref: %w", err)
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
	if errors.Is(err, ErrTargetNotAllowed) || errors.Is(err, ErrRelay) || ctx.Err() != nil {
		return "", fmt.Errorf("git symbolic-ref HEAD en %s: %w", dir, err)
	}
	out, err = runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD en %s: %w", dir, err)
	}
	return strings.TrimSpace(out), nil
}

// CommitFiles deja en el índice el estado de los archivos indicados (rutas
// relativas a dir) y crea un commit local únicamente con ellos (`git commit
// --only`), sin alterar otros cambios del usuario estén o no en el stage. Un
// archivo que existe se agrega; uno que no existe se quita del índice, así su
// borrado queda registrado si estaba en HEAD, y no falla si git no lo conocía.
// Si después de eso los archivos no difieren de HEAD, no hay nada que
// registrar y no se crea el commit. Si el commit falla (por ejemplo, un hook lo
// rechaza), el índice de esos archivos vuelve a como estaba, incluida una
// versión preparada distinta de la del árbol.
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

	// Las entradas previas del índice, con rutas desde la raíz del repositorio,
	// que es como las lee `update-index --index-info`.
	lsArgs := append([]string{"ls-files", "-s", "-z", "--full-name", "--"}, files...)
	prevIndex, err := runGit(ctx, dir, lsArgs...)
	if err != nil {
		return fmt.Errorf("git ls-files: %w", err)
	}

	var present, missing []string
	for _, f := range files {
		if _, statErr := os.Lstat(filepath.Join(dir, f)); errors.Is(statErr, fs.ErrNotExist) {
			missing = append(missing, f)
		} else {
			present = append(present, f)
		}
	}
	// Sin cancelación desde aquí: cortar a mitad dejaría el índice cambiado.
	stageCtx := context.WithoutCancel(ctx)
	restore := func() error { return restoreIndex(stageCtx, dir, files, prevIndex) }
	if len(present) > 0 {
		if _, err := runGit(stageCtx, dir, append([]string{"add", "--"}, present...)...); err != nil {
			_ = restore()
			return fmt.Errorf("git add: %w", err)
		}
	}
	if len(missing) > 0 {
		rmArgs := append([]string{"rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, missing...)
		if _, err := runGit(stageCtx, dir, rmArgs...); err != nil {
			_ = restore()
			return fmt.Errorf("git rm --cached: %w", err)
		}
	}

	// Sin HEAD, `diff --cached` compara con el árbol vacío.
	diffArgs := append([]string{"diff", "--cached", "--name-only", "--"}, files...)
	changed, err := runGit(stageCtx, dir, diffArgs...)
	if err != nil {
		_ = restore()
		return fmt.Errorf("git diff --cached: %w", err)
	}
	if strings.TrimSpace(changed) == "" {
		return nil
	}

	commitArgs := append([]string{"commit", "--only", "-m", message, "--"}, files...)
	if _, err := runGit(stageCtx, dir, commitArgs...); err != nil {
		commitErr := fmt.Errorf("git commit: %w", err)
		if !errors.Is(err, ErrRelay) && !errors.Is(err, ErrTargetNotAllowed) && isIdentityError(err) {
			commitErr = ErrMissingIdentity
		}
		if restoreErr := restore(); restoreErr != nil {
			return fmt.Errorf("%w (y no se pudo restaurar el índice: %w)", commitErr, restoreErr)
		}
		return commitErr
	}
	return nil
}

// FileAtHead lee el archivo rel, relativo a dir, del último commit. ok es false
// si no hay commits o el archivo no está en el último.
func FileAtHead(ctx context.Context, dir, rel string) (data []byte, ok bool, err error) {
	if _, err := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		var exit *ExitError
		if errors.As(err, &exit) && exit.Code == 1 {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	listed, err := runGit(ctx, dir, "ls-tree", "--name-only", "HEAD", "--", rel)
	if err != nil {
		return nil, false, fmt.Errorf("git ls-tree HEAD: %w", err)
	}
	if strings.TrimSpace(listed) == "" {
		return nil, false, nil
	}
	out, err := runGit(ctx, dir, "cat-file", "blob", "HEAD:./"+rel)
	if err != nil {
		return nil, false, fmt.Errorf("git cat-file: %w", err)
	}
	return []byte(out), true, nil
}

// FilesAtHead lista los archivos bajo rel, relativo a dir, en el último
// commit. Sin commits, la lista está vacía.
func FilesAtHead(ctx context.Context, dir, rel string) ([]string, error) {
	if _, err := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		var exit *ExitError
		if errors.As(err, &exit) && exit.Code == 1 {
			return nil, nil
		}
		return nil, fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	out, err := runGit(ctx, dir, "ls-tree", "-r", "-z", "--name-only", "HEAD", "--", rel)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree HEAD: %w", err)
	}
	return splitNUL(out), nil
}

// UntrackedFiles lista los archivos sin seguimiento bajo rel, relativo a dir,
// incluidos los que git ignora.
func UntrackedFiles(ctx context.Context, dir, rel string) ([]string, error) {
	out, err := runGit(ctx, dir, "ls-files", "-z", "--others", "--", rel)
	if err != nil {
		return nil, fmt.Errorf("git ls-files --others: %w", err)
	}
	return splitNUL(out), nil
}

// splitNUL separa una salida de git con -z; vacía, no hay elementos.
func splitNUL(out string) []string {
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files
}

// FileDiffersFromHead dice si el archivo rel, relativo a dir, no está en el
// último commit o su contenido en el árbol es otro según Git, que tiene en
// cuenta la conversión de saltos de línea. No toca el índice.
func FileDiffersFromHead(ctx context.Context, dir, rel string) (bool, error) {
	if _, ok, err := FileAtHead(ctx, dir, rel); err != nil || !ok {
		return true, err
	}
	_, err := runGit(ctx, dir, "diff", "--quiet", "--no-ext-diff", "HEAD", "--", rel)
	var exit *ExitError
	if errors.As(err, &exit) && exit.Code == 1 {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("git diff HEAD: %w", err)
	}
	return false, nil
}

// PathsDifferFromHead dice si algún archivo bajo rels, relativos a dir, tiene
// cambios que no están en el último commit (modificado o borrado, en el árbol
// o preparado en el índice; los archivos sin registrar no cuentan). Mira los
// dos: un archivo preparado puede volver a coincidir con HEAD en el árbol. No
// toca el índice.
func PathsDifferFromHead(ctx context.Context, dir string, rels ...string) (bool, error) {
	for _, cached := range []bool{false, true} {
		args := []string{"diff", "--quiet", "--no-ext-diff"}
		if cached {
			args = append(args, "--cached")
		}
		_, err := runGit(ctx, dir, append(append(args, "HEAD", "--"), rels...)...)
		var exit *ExitError
		if errors.As(err, &exit) && exit.Code == 1 {
			return true, nil
		}
		if err != nil {
			return false, fmt.Errorf("git diff HEAD: %w", err)
		}
	}
	return false, nil
}

// restoreIndex devuelve el índice de files a las entradas que dio
// `git ls-files -s -z --full-name` antes de prepararlos: primero los quita y
// después vuelve a cargar las que había.
func restoreIndex(ctx context.Context, dir string, files []string, prevIndex string) error {
	rmArgs := append([]string{"rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, files...)
	if _, err := runGit(ctx, dir, rmArgs...); err != nil {
		return fmt.Errorf("git rm --cached: %w", err)
	}
	if prevIndex == "" {
		return nil
	}
	if _, err := runGitWithOpts(ctx, dir, nil, false, []byte(prevIndex), "update-index", "-z", "--index-info"); err != nil {
		return fmt.Errorf("git update-index --index-info: %w", err)
	}
	return nil
}

func ensureIdentity(ctx context.Context, dir string) error {
	name, err := gitConfigGet(ctx, dir, "user.name")
	if err != nil {
		return err
	}
	email, err := gitConfigGet(ctx, dir, "user.email")
	if err != nil {
		return err
	}
	hasName := name != "" ||
		(strings.TrimSpace(os.Getenv("GIT_AUTHOR_NAME")) != "" && strings.TrimSpace(os.Getenv("GIT_COMMITTER_NAME")) != "")
	hasEmail := email != "" ||
		strings.TrimSpace(os.Getenv("EMAIL")) != "" ||
		(strings.TrimSpace(os.Getenv("GIT_AUTHOR_EMAIL")) != "" && strings.TrimSpace(os.Getenv("GIT_COMMITTER_EMAIL")) != "")

	if !hasName || !hasEmail {
		return ErrMissingIdentity
	}
	return nil
}

func gitConfigGet(ctx context.Context, dir, key string) (string, error) {
	out, err := runGit(ctx, dir, "config", "--get", key)
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config --get", 1); allowed {
			return "", nil
		} else {
			return "", ferr
		}
	}
	return strings.TrimSpace(out), nil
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
	return runGitWithOpts(ctx, dir, nil, false, nil, args...)
}

// runGitWithOpts ejecuta git en el target (clonado, catálogo, identidad, validación
// de ramas). Requiere permiso explícito en el contexto vía AllowTargetExecution.
// Sin terminal, stdin (si no es nil) es su entrada estándar; con terminal, la
// entrada es la del proceso.
func runGitWithOpts(ctx context.Context, dir string, extraEnv map[string]string, hasTerminal bool, stdin []byte, args ...string) (string, error) {
	return TargetRunner().Run(ctx, RunOptions{
		Dir:         dir,
		Args:        args,
		ExtraEnv:    extraEnv,
		Stdin:       stdin,
		HasTerminal: hasTerminal,
	})
}
