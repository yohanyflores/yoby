package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Revisión de los repositorios antes de borrar un workspace (ADR-0033): qué
// se perdería en un checkout y en las referencias de su repositorio. Una
// lectura incompleta nunca pasa por limpia: Git termina con 0 aunque no haya
// podido leer una carpeta o una rama, así que cualquier aviso suyo es un error.

// CheckoutReview es lo que se perdería al borrar un checkout.
type CheckoutReview struct {
	// CommonDir es el directorio de Git del repositorio, que comparten sus
	// worktrees.
	CommonDir string
	// Changes son los archivos sin commitear, incluidos los sin rastrear.
	Changes int
	// Hidden son los archivos marcados en el índice para que Git no mire sus
	// cambios.
	Hidden int
	// Ignored son las entradas ignoradas; una carpeta ignorada entera es una.
	Ignored int
	// Branch es la rama actual (nombre corto); vacía con HEAD separado.
	Branch string
	// Detached dice que HEAD no está en una rama, y DetachedUnpushed cuántos
	// commits suyos no están en ninguna rama remota conocida.
	Detached         bool
	DetachedUnpushed int
}

// UnpushedBranch es una rama local con commits que no están en ninguna rama
// remota conocida.
type UnpushedBranch struct {
	Branch  string
	Commits int
}

// RefsReview es lo que se perdería de las referencias de un repositorio.
type RefsReview struct {
	Unpushed []UnpushedBranch
	Stashes  int
	// Worktrees son los worktrees registrados, también los que ya no están
	// en el disco.
	Worktrees []WorktreeEntry
}

// warningsRunner anota lo que Git avisa cuando termina con 0.
type warningsRunner struct {
	StderrRunner
	RepoFileRunner
	warnings []string
}

func (r *warningsRunner) Run(ctx context.Context, opts RunOptions) (string, error) {
	stdout, stderr, err := r.RunStderr(ctx, opts)
	if s := strings.TrimSpace(stderr); s != "" {
		r.warnings = append(r.warnings, s)
	}
	return stdout, err
}

func (r *warningsRunner) err() error {
	if len(r.warnings) == 0 {
		return nil
	}
	first, _, _ := strings.Cut(r.warnings[0], "\n")
	return fmt.Errorf("Git avisó de un problema: %s", first)
}

func withWarnings(ctx context.Context) (context.Context, *warningsRunner, error) {
	r, err := exposedRunner(ctx)
	if err != nil {
		return nil, nil, err
	}
	sr, ok := r.(StderrRunner)
	if !ok {
		return nil, nil, fmt.Errorf("%w: el ejecutor no devuelve la salida de errores", ErrMissingRunner)
	}
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return nil, nil, err
	}
	w := &warningsRunner{StderrRunner: sr, RepoFileRunner: fr}
	return WithRunner(ctx, w), w, nil
}

// ReviewCheckout revisa el checkout dir. Devuelve un error si no se puede
// revisar entero: está dañado, no es un repositorio, su configuración apunta a
// otra carpeta, tiene una operación a medias, submódulos con contenido o
// archivos con un filtro, o Git avisó de algo. Un fallo del relevo envuelve
// ErrRelay.
func ReviewCheckout(ctx context.Context, dir string) (CheckoutReview, error) {
	ctx, warnings, err := withWarnings(ctx)
	if err != nil {
		return CheckoutReview{}, err
	}
	paths, err := InspectWorktreeGitPaths(ctx, dir)
	if err != nil {
		return CheckoutReview{}, err
	}
	// Las operaciones sobre archivos viajan al relevo como texto: una ruta que
	// no es UTF-8 llegaría cambiada y parecería ausente.
	for _, p := range []string{dir, paths.GitDir, paths.CommonDir} {
		if !utf8.ValidString(p) {
			return CheckoutReview{}, fmt.Errorf("su ruta %q no es texto UTF-8", p)
		}
	}
	res := CheckoutReview{CommonDir: filepath.Clean(paths.CommonDir)}
	if top := filepath.Clean(paths.TopLevel); top != filepath.Clean(dir) {
		return res, fmt.Errorf("Git trabaja sobre otra carpeta (%s)", top)
	}

	st, err := InspectWorktreeStatus(ctx, dir)
	if err != nil {
		return res, err
	}
	res.Changes, res.Hidden, res.Ignored = len(st.DirtyFiles), len(st.IndexFlagFiles), len(st.IgnoredFiles)

	if res.Branch, res.Detached, res.DetachedUnpushed, err = reviewHead(ctx, dir); err != nil {
		return res, err
	}
	if err := checkInProgress(ctx, paths, st.InProgressOps); err != nil {
		return res, err
	}
	tracked, err := ListTrackedFiles(ctx, dir)
	if err != nil {
		return res, err
	}
	if err := checkSubmodules(ctx, dir, paths, tracked); err != nil {
		return res, err
	}
	if err := checkFilters(ctx, dir, tracked); err != nil {
		return res, err
	}
	return res, warnings.err()
}

// checkInProgress falla si hay un rebase, un merge u otra operación a medias:
// guardan trabajo fuera de las ramas y de los stashes, como los cambios que
// apartó --autostash.
func checkInProgress(ctx context.Context, paths WorktreeGitPaths, ops []string) error {
	if len(ops) > 0 {
		return fmt.Errorf("tiene una operación de Git a medias (%s)", strings.Join(ops, ", "))
	}
	exists, err := PathExistsLstat(ctx, filepath.Join(paths.GitDir, "MERGE_AUTOSTASH"))
	if err != nil {
		return fmt.Errorf("detectar operaciones en curso: %w", err)
	}
	if exists {
		return errors.New("tiene cambios apartados por un merge a medias (MERGE_AUTOSTASH)")
	}
	return nil
}

// checkFilters falla si algún archivo rastreado tiene el atributo `filter`: el
// filtro decide qué ve Git, así que puede dar por limpio un cambio. Cuenta
// aunque aquí no esté configurado, porque Git pudo haberlo dado por limpio
// antes, dentro del workspace, y dejarlo anotado en el índice.
func checkFilters(ctx context.Context, dir string, tracked []TrackedEntry) error {
	if len(tracked) == 0 {
		return nil
	}
	var in strings.Builder
	for _, e := range tracked {
		in.WriteString(e.Path + "\x00")
	}
	out, err := runGitSafeWithOpts(ctx, dir, nil, []byte(in.String()), "--no-optional-locks", "check-attr", "--stdin", "-z", "filter")
	if err != nil {
		return classifyGitError("git check-attr", err)
	}
	// Tres campos por archivo: ruta, atributo y valor.
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(fields) != 3*len(tracked) {
		return fmt.Errorf("git check-attr: salida inesperada (%d campos para %d archivos)", len(fields), len(tracked))
	}
	for i := 2; i < len(fields); i += 3 {
		if v := fields[i]; v != "unspecified" && v != "unset" {
			return fmt.Errorf("tiene archivos con un filtro de Git (%s), que puede ocultar cambios", v)
		}
	}
	return nil
}

// reviewHead lee la rama actual de dir o, con HEAD separado, cuántos de sus
// commits no están en ninguna rama remota conocida.
func reviewHead(ctx context.Context, dir string) (branch string, detached bool, unpushed int, err error) {
	ref, err := runGitSafe(ctx, dir, "--no-optional-locks", "symbolic-ref", "-q", "HEAD")
	if err != nil {
		if notSymbolic, ferr := isAllowedExit(ctx, err, "git symbolic-ref", 1); !notSymbolic {
			return "", false, 0, ferr
		}
	}
	if b, ok := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/"); ok {
		return b, false, 0, nil
	}
	oid, err := ResolveCommit(ctx, dir, "HEAD")
	if err != nil {
		return "", true, 0, err
	}
	n, err := CountUnpushed(ctx, dir, oid)
	return "", true, n, err
}

// checkSubmodules falla si el checkout tiene un submódulo con contenido o el
// directorio de Git guarda alguno: no se revisan por dentro (ADR-0033).
func checkSubmodules(ctx context.Context, dir string, paths WorktreeGitPaths, tracked []TrackedEntry) error {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return err
	}
	candidates := []string{filepath.Join(paths.GitDir, "modules"), filepath.Join(paths.CommonDir, "modules")}
	for _, e := range tracked {
		if e.Mode == "160000" {
			if !utf8.ValidString(e.Path) {
				return fmt.Errorf("la ruta del submódulo %q no es texto UTF-8", e.Path)
			}
			candidates = append(candidates, filepath.Join(dir, e.Path))
		}
	}
	for _, c := range candidates {
		has, err := fr.DirHasEntries(ctx, c)
		if err != nil {
			return fmt.Errorf("revisar submódulos: %w", err)
		}
		if has {
			return errors.New("tiene submódulos con contenido, que no se revisan")
		}
	}
	return nil
}

// DirHasEntriesLocal dice si path es una carpeta real con algo adentro. Que no
// exista, o que no sea una carpeta, es false.
func DirHasEntriesLocal(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	names, err := f.Readdirnames(1)
	if len(names) > 0 {
		return true, nil
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return false, nil
}

// UnreadablePathLocal recorre paths sin seguir enlaces y devuelve la primera
// ruta que no se puede leer, o "". Lo que no existe no cuenta.
func UnreadablePathLocal(paths []string) string {
	for _, p := range paths {
		if bad := unreadablePath(p); bad != "" {
			return bad
		}
	}
	return ""
}

func unreadablePath(p string) string {
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
		return p
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		return p
	}
	defer f.Close()
	if !info.IsDir() {
		return ""
	}
	names, err := f.Readdirnames(-1)
	if err != nil {
		return p
	}
	for _, name := range names {
		if bad := unreadablePath(filepath.Join(p, name)); bad != "" {
			return bad
		}
	}
	return ""
}

// checkRefsReadable falla si no se pueden recorrer las referencias y los
// worktrees registrados: Git omite sin avisar lo que hay en una carpeta que no
// puede leer.
func checkRefsReadable(ctx context.Context, dir string) error {
	paths, err := InspectWorktreeGitPaths(ctx, dir)
	if err != nil {
		return err
	}
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return err
	}
	var check []string
	for _, name := range []string{"refs", "packed-refs", "reftable", "worktrees"} {
		check = append(check, filepath.Join(paths.CommonDir, name))
	}
	bad, err := fr.UnreadablePath(ctx, check)
	if err != nil {
		return fmt.Errorf("recorrer las referencias: %w", err)
	}
	if bad != "" {
		return fmt.Errorf("no se pudo leer %s", bad)
	}
	return nil
}

// CountUnpushed cuenta los commits de oid que no están en ninguna rama remota
// conocida, sin conectarse a los remotos.
func CountUnpushed(ctx context.Context, dir, oid string) (int, error) {
	out, err := runGitSafe(ctx, dir, "--no-optional-locks", "rev-list", "--count", oid, "--not", "--remotes", "--")
	if err != nil {
		return 0, classifyGitError("git rev-list", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list: salida inesperada %q", out)
	}
	return n, nil
}

// CountOnlyOnBranch cuenta los commits de la rama local branch que no están
// en ninguna rama remota ni en otra rama local: los que se pierden al
// borrarla (ADR-0046).
func CountOnlyOnBranch(ctx context.Context, dir, branch string) (int, error) {
	// Con --branches, --exclude compara el nombre sin refs/heads/.
	out, err := runGitSafe(ctx, dir, "--no-optional-locks", "rev-list", "--count", "refs/heads/"+branch, "--not", "--remotes", "--exclude="+branch, "--branches", "--")
	if err != nil {
		return 0, classifyGitError("git rev-list", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list: salida inesperada %q", out)
	}
	return n, nil
}

// ReviewRefs revisa las ramas locales, los stashes y los worktrees del
// repositorio de dir. Falla, como ReviewCheckout, si no puede leer todo.
func ReviewRefs(ctx context.Context, dir string) (RefsReview, error) {
	ctx, warnings, err := withWarnings(ctx)
	if err != nil {
		return RefsReview{}, err
	}
	var res RefsReview
	if res.Worktrees, err = ListWorktrees(ctx, dir); err != nil {
		return res, err
	}
	out, err := runGitSafe(ctx, dir, "--no-optional-locks", "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads/", "refs/stash")
	if err != nil {
		return res, classifyGitError("git for-each-ref", err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		oid, ref, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if ref == "refs/stash" {
			count, err := runGitSafe(ctx, dir, "--no-optional-locks", "rev-list", "--walk-reflogs", "--count", "refs/stash", "--")
			if err != nil {
				return res, classifyGitError("git rev-list refs/stash", err)
			}
			n, err := strconv.Atoi(strings.TrimSpace(count))
			if err != nil {
				return res, fmt.Errorf("git rev-list refs/stash: salida inesperada %q", count)
			}
			// Sin su registro queda, al menos, el que apunta la referencia.
			res.Stashes = max(n, 1)
			continue
		}
		n, err := CountUnpushed(ctx, dir, oid)
		if err != nil {
			return res, err
		}
		if n > 0 {
			res.Unpushed = append(res.Unpushed, UnpushedBranch{Branch: strings.TrimPrefix(ref, "refs/heads/"), Commits: n})
		}
	}
	if err := checkRefsReadable(ctx, dir); err != nil {
		return res, err
	}
	return res, warnings.err()
}
