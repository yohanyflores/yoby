package git

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var (
	// ErrIncompatible indica que el Git que opera los repos expuestos (el del
	// contenedor de Git, ADR-0021) rechazó un repositorio con
	// `extensions.relativeWorktrees`: la imagen no admite worktrees relativos.
	ErrIncompatible = errors.New("git no admite worktrees relativos")

	// ErrRevisionNotFound indica que una revisión no resuelve a un commit válido.
	ErrRevisionNotFound = errors.New("la revisión no resuelve a un commit válido")
)

// WorktreeEntry describe un worktree devuelto por `git worktree list --porcelain -z`.
type WorktreeEntry struct {
	Path           string
	HEAD           string
	Branch         string // ref completa, p. ej. refs/heads/lane/fix-login; vacío si detached/bare
	Detached       bool
	Bare           bool
	Locked         bool
	LockedReason   string
	Prunable       bool
	PrunableReason string
}

// ShortBranch devuelve el nombre corto de la rama si Branch empieza por refs/heads/.
func (e WorktreeEntry) ShortBranch() string {
	return strings.TrimPrefix(e.Branch, "refs/heads/")
}

// runGitSafe invoca git sobre un checkout del target anulando callbacks y
// hooks controlados por la configuración del repositorio (ADR-0017).
func runGitSafe(ctx context.Context, dir string, args ...string) (string, error) {
	return runGitSafeWithOpts(ctx, dir, nil, nil, args...)
}

// runGitSafeWithOpts comparte las mismas anulaciones de seguridad que
// runGitSafe, permitiendo inyectar entorno adicional y entrada estándar.
// Exige un ejecutor explícito en el contexto (repositorios expuestos, ADR-0021).
func runGitSafeWithOpts(ctx context.Context, dir string, extraEnv map[string]string, stdin []byte, args ...string) (string, error) {
	r, err := exposedRunner(ctx)
	if err != nil {
		return "", err
	}
	safe := make([]string, 0, 14+len(args))
	safe = append(safe,
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "core.sshCommand=false",
		"-c", "core.pager=cat",
		"-c", "core.editor=false",
		"-c", "diff.external=",
		"-c", "protocol.ext.allow=never",
	)
	safe = append(safe, args...)
	return r.Run(ctx, RunOptions{
		Dir:      dir,
		Args:     safe,
		ExtraEnv: extraEnv,
		Stdin:    stdin,
	})
}

// ListWorktrees ejecuta `git worktree list --porcelain -z` en repoDir.
func ListWorktrees(ctx context.Context, repoDir string) ([]WorktreeEntry, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git worktree list: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, classifyGitError("git worktree list", err)
	}
	return parseWorktreePorcelainZ(out), nil
}

func parseWorktreePorcelainZ(out string) []WorktreeEntry {
	var entries []WorktreeEntry
	var cur *WorktreeEntry
	flush := func() {
		if cur != nil {
			entries = append(entries, *cur)
			cur = nil
		}
	}
	tokens := strings.Split(out, "\x00")
	for _, tok := range tokens {
		if tok == "" {
			flush()
			continue
		}
		if p, ok := strings.CutPrefix(tok, "worktree "); ok {
			flush()
			cur = &WorktreeEntry{Path: p}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(tok, "HEAD "):
			cur.HEAD = strings.TrimPrefix(tok, "HEAD ")
		case strings.HasPrefix(tok, "branch "):
			cur.Branch = strings.TrimPrefix(tok, "branch ")
		case tok == "detached":
			cur.Detached = true
		case tok == "bare":
			cur.Bare = true
		case tok == "locked":
			cur.Locked = true
		case strings.HasPrefix(tok, "locked "):
			cur.Locked = true
			cur.LockedReason = strings.TrimPrefix(tok, "locked ")
		case tok == "prunable":
			cur.Prunable = true
		case strings.HasPrefix(tok, "prunable "):
			cur.Prunable = true
			cur.PrunableReason = strings.TrimPrefix(tok, "prunable ")
		}
	}
	flush()
	return entries
}

// ResolveCommit resuelve rev a un OID de commit mediante
// `git rev-parse --verify --end-of-options <rev>^{commit}`.
func ResolveCommit(ctx context.Context, repoDir, rev string) (string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", errors.New("git rev-parse: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(rev) == "" {
		return "", fmt.Errorf("%w: revisión vacía", ErrRevisionNotFound)
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		classified := classifyGitError("git rev-parse", err)
		if errors.Is(classified, ErrRelay) || errors.Is(classified, ErrMissingRunner) || errors.Is(classified, ErrTargetNotAllowed) || errors.Is(classified, ErrIncompatible) || ctx.Err() != nil {
			return "", classified
		}
		return "", fmt.Errorf("%w: %s (%w)", ErrRevisionNotFound, rev, err)
	}
	oid := strings.TrimSpace(out)
	if oid == "" {
		return "", fmt.Errorf("%w: %s", ErrRevisionNotFound, rev)
	}
	return oid, nil
}

// LookupRef consulta la existencia exacta de una referencia completa (p. ej.
// `refs/heads/lane/fix-login` o `refs/heads/lane`) sin ambigüedad entre ausencia
// real y una referencia corrupta o simbólica colgante (R2-M3).
func LookupRef(ctx context.Context, repoDir, fullRef string) (oid string, exists bool, err error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git for-each-ref: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "for-each-ref", "--format=%(objectname)%00%(refname)", "--", fullRef)
	if err != nil {
		return "", false, classifyGitError("git for-each-ref", err)
	}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		id, name, ok := strings.Cut(line, "\x00")
		if ok && name == fullRef {
			return id, true, nil
		}
	}
	// `for-each-ref` omite silenciosamente referencias rotas (p. ej. truncadas) o
	// simbólicas colgantes. Comprobar con `show-ref --exists`: solo salida 2
	// confirma ausencia real; 0 indica simbólica colgante y 1 referencia dañada.
	if _, showErr := runGitSafe(ctx, repoDir, "--no-optional-locks", "show-ref", "--exists", "--", fullRef); showErr != nil {
		if absent, ferr := isAllowedExit(ctx, showErr, "git show-ref --exists", 2); absent {
			return "", false, nil
		} else {
			return "", false, ferr
		}
	}
	return "", false, fmt.Errorf("la referencia %s existe en el repositorio pero está rota o es simbólica colgante", fullRef)
}

// WorktreeStatus resume el estado de seguridad de un worktree antes de retirarlo.
type WorktreeStatus struct {
	DirtyFiles     []string
	IgnoredFiles   []string
	IndexFlagFiles []string
	InProgressOps  []string
}

// Clean informa si el worktree está completamente limpio, sin archivos
// ignorados, sin marcas de índice que oculten cambios y sin operaciones Git en curso.
func (s WorktreeStatus) Clean() bool {
	return len(s.DirtyFiles) == 0 && len(s.IgnoredFiles) == 0 &&
		len(s.IndexFlagFiles) == 0 && len(s.InProgressOps) == 0
}

// CleanIgnoringIgnored informa si el worktree está limpio sin considerar
// archivos ignorados (útil para validar el destino de una integración, donde
// los ignorados ajenos no bloquean y las colisiones se comprueban aparte).
func (s WorktreeStatus) CleanIgnoringIgnored() bool {
	return len(s.DirtyFiles) == 0 && len(s.IndexFlagFiles) == 0 && len(s.InProgressOps) == 0
}

// InspectWorktreeStatus observa el worktree sin operaciones opcionales de
// escritura, anulando la configuración que oculte archivos sin rastrear,
// ignorados o submódulos, y comprueba marcas de índice y operaciones en curso.
func InspectWorktreeStatus(ctx context.Context, worktreeDir string) (WorktreeStatus, error) {
	if strings.TrimSpace(worktreeDir) == "" {
		return WorktreeStatus{}, errors.New("git status: el directorio no puede estar vacío")
	}

	// Comprobar primero marcas del índice (`assume-unchanged`, `skip-worktree`)
	// que pueden ocultar cambios del árbol de trabajo, y ejecutar `git status`
	// al final para que el escaneo del árbol de trabajo sea la última lectura
	// de subproceso en `InspectWorktreeStatus` (R6-A1).
	lsOut, err := runGitSafe(ctx, worktreeDir, "--no-optional-locks", "ls-files", "-v", "-z")
	if err != nil {
		return WorktreeStatus{}, classifyGitError("git ls-files -v", err)
	}

	statusOut, err := runGitSafe(ctx, worktreeDir,
		"-c", "core.filemode=true",
		"-c", "core.symlinks=true",
		// Con estas, Git no vería un archivo sin rastrear que solo difiere en
		// mayúsculas, ni un cambio que conserva el tamaño y la fecha.
		"-c", "core.ignorecase=false",
		"-c", "core.trustctime=true",
		"-c", "core.checkStat=default",
		"-c", "core.untrackedCache=false",
		"--no-optional-locks",
		"status", "--porcelain=v1", "-z",
		"--untracked-files=all",
		"--ignored=matching",
		"--ignore-submodules=none",
	)
	if err != nil {
		return WorktreeStatus{}, classifyGitError("git status", err)
	}
	st := parseStatusPorcelainV1Z(statusOut)
	st.IndexFlagFiles = parseIndexFlagFilesZ(lsOut)

	// Comprobar operaciones de Git en curso (merge, rebase, bisect, cherry-pick, revert)
	// dentro del ejecutor (relevo), sin leer gitDir en el target.
	gitDirOut, err := runGitSafe(ctx, worktreeDir, "--no-optional-locks", "rev-parse", "--git-dir")
	if err != nil {
		return WorktreeStatus{}, classifyGitError("git rev-parse --git-dir", err)
	}
	gitDir := strings.TrimSpace(gitDirOut)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(worktreeDir, gitDir)
	}
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return WorktreeStatus{}, classifyGitError("detectar operaciones en curso", err)
	}
	ops, err := fr.DetectInProgressOps(ctx, filepath.Clean(gitDir))
	if err != nil {
		return WorktreeStatus{}, classifyGitError("detectar operaciones en curso", err)
	}
	st.InProgressOps = ops
	return st, nil
}

func parseStatusPorcelainV1Z(out string) WorktreeStatus {
	var st WorktreeStatus
	tokens := strings.Split(out, "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) < 3 {
			continue
		}
		xy := tok[:2]
		filePath := tok[3:]
		// En porcelain v1 con -z, las entradas de rename/copy llevan un segundo
		// token NUL con la ruta de origen.
		if xy[0] == 'R' || xy[0] == 'C' || xy[1] == 'R' || xy[1] == 'C' {
			i++
		}
		if xy == "!!" {
			st.IgnoredFiles = append(st.IgnoredFiles, filePath)
		} else {
			st.DirtyFiles = append(st.DirtyFiles, filePath)
		}
	}
	return st
}

func parseIndexFlagFilesZ(out string) []string {
	var flagged []string
	for _, tok := range strings.Split(out, "\x00") {
		if len(tok) < 3 || tok[1] != ' ' {
			continue
		}
		tag := tok[0]
		// Letras minúsculas indican assume-unchanged; 'S' indica skip-worktree.
		if (tag >= 'a' && tag <= 'z') || tag == 'S' {
			flagged = append(flagged, tok[2:])
		}
	}
	return flagged
}

// WorktreeAddOptions describe los parámetros para crear o reabrir un worktree.
type WorktreeAddOptions struct {
	RepoDir      string
	WorktreeDir  string
	Branch       string
	CreateBranch bool
	StartCommit  string
}

// WorktreeAdd habilita `worktree.useRelativePaths=true` en RepoDir y agrega el
// worktree en WorktreeDir con rutas relativas y sin seguimiento remoto.
func WorktreeAdd(ctx context.Context, opts WorktreeAddOptions) error {
	if strings.TrimSpace(opts.RepoDir) == "" || strings.TrimSpace(opts.WorktreeDir) == "" {
		return errors.New("git worktree add: repo_dir y worktree_dir son obligatorios")
	}
	if strings.TrimSpace(opts.Branch) == "" {
		return errors.New("git worktree add: la rama es obligatoria")
	}
	if _, err := runGitSafe(ctx, opts.RepoDir, "config", "worktree.useRelativePaths", "true"); err != nil {
		return classifyGitError("git config worktree.useRelativePaths", err)
	}
	var args []string
	if opts.CreateBranch {
		if strings.TrimSpace(opts.StartCommit) == "" {
			return errors.New("git worktree add: falta el commit inicial para crear la rama")
		}
		args = []string{"worktree", "add", "--no-track", "--relative-paths", "-b", opts.Branch, "--", opts.WorktreeDir, opts.StartCommit}
	} else {
		args = []string{"worktree", "add", "--relative-paths", "--", opts.WorktreeDir, opts.Branch}
	}
	if _, err := runGitSafe(ctx, opts.RepoDir, args...); err != nil {
		return classifyGitError("git worktree add", err)
	}
	return nil
}

// WorktreeRemove retira worktreeDir sin forzar (`git worktree remove`).
func WorktreeRemove(ctx context.Context, repoDir, worktreeDir string) error {
	if strings.TrimSpace(repoDir) == "" || strings.TrimSpace(worktreeDir) == "" {
		return errors.New("git worktree remove: repo_dir y worktree_dir son obligatorios")
	}
	if _, err := runGitSafe(ctx, repoDir, "worktree", "remove", "--", worktreeDir); err != nil {
		return classifyGitError("git worktree remove", err)
	}
	return nil
}

// WorktreeRemoveLocked retira worktreeDir aunque esté bloqueado, descartando
// sus cambios (`git worktree remove --force --force`): el registro de un
// `git worktree add` que no terminó, en un solo comando.
func WorktreeRemoveLocked(ctx context.Context, repoDir, worktreeDir string) error {
	if strings.TrimSpace(repoDir) == "" || strings.TrimSpace(worktreeDir) == "" {
		return errors.New("git worktree remove: repo_dir y worktree_dir son obligatorios")
	}
	if _, err := runGitSafe(ctx, repoDir, "worktree", "remove", "--force", "--force", "--", worktreeDir); err != nil {
		return classifyGitError("git worktree remove --force --force", err)
	}
	return nil
}

// WorktreeRemoveForce retira worktreeDir descartando sus cambios
// (`git worktree remove --force`). Un worktree bloqueado no se fuerza.
func WorktreeRemoveForce(ctx context.Context, repoDir, worktreeDir string) error {
	if strings.TrimSpace(repoDir) == "" || strings.TrimSpace(worktreeDir) == "" {
		return errors.New("git worktree remove: repo_dir y worktree_dir son obligatorios")
	}
	if _, err := runGitSafe(ctx, repoDir, "worktree", "remove", "--force", "--", worktreeDir); err != nil {
		return classifyGitError("git worktree remove --force", err)
	}
	return nil
}

// InProgressOps devuelve las operaciones de Git a medias del checkout de dir
// (merge, rebase, bisect, cherry-pick, revert), leídas en el ejecutor.
func InProgressOps(ctx context.Context, dir string) ([]string, error) {
	gitDirOut, err := runGitSafe(ctx, dir, "--no-optional-locks", "rev-parse", "--git-dir")
	if err != nil {
		return nil, classifyGitError("git rev-parse --git-dir", err)
	}
	gitDir := strings.TrimSpace(gitDirOut)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return nil, classifyGitError("detectar operaciones en curso", err)
	}
	ops, err := fr.DetectInProgressOps(ctx, filepath.Clean(gitDir))
	if err != nil {
		return nil, classifyGitError("detectar operaciones en curso", err)
	}
	return ops, nil
}

// DirHasEntries dice, leyendo en el ejecutor, si la carpeta path tiene algo.
func DirHasEntries(ctx context.Context, path string) (bool, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return false, err
	}
	return fr.DirHasEntries(ctx, path)
}

// DeleteBranchIfAtOID borra `refs/heads/<branch>` solo si sigue apuntando a
// expectedOID mediante `git update-ref -d`.
func DeleteBranchIfAtOID(ctx context.Context, repoDir, branch, expectedOID string) error {
	if strings.TrimSpace(repoDir) == "" || strings.TrimSpace(branch) == "" || strings.TrimSpace(expectedOID) == "" {
		return errors.New("git update-ref: repo_dir, rama y OID esperado son obligatorios")
	}
	if _, err := runGitSafe(ctx, repoDir, "update-ref", "-d", "refs/heads/"+branch, expectedOID); err != nil {
		return classifyGitError("git update-ref -d", err)
	}
	return nil
}

// CreateBranchIfMissing crea `refs/heads/<branch>` en oid únicamente si la
// referencia no existe (`git update-ref refs/heads/<branch> <oid> ""`).
func CreateBranchIfMissing(ctx context.Context, repoDir, branch, oid string) error {
	if strings.TrimSpace(repoDir) == "" || strings.TrimSpace(branch) == "" || strings.TrimSpace(oid) == "" {
		return errors.New("git update-ref: repo_dir, rama y OID son obligatorios")
	}
	if _, err := runGitSafe(ctx, repoDir, "update-ref", "refs/heads/"+branch, oid, ""); err != nil {
		return classifyGitError("git update-ref", err)
	}
	return nil
}

// WorktreeGitPaths reúne las rutas absolutas resueltas por Git al abrir un checkout.
type WorktreeGitPaths struct {
	GitDir    string
	CommonDir string
	TopLevel  string
}

// InspectWorktreeGitPaths consulta a Git en modo de solo lectura las rutas
// efectivas (`--git-dir`, `--git-common-dir`, `--show-toplevel`) de worktreeDir.
func InspectWorktreeGitPaths(ctx context.Context, worktreeDir string) (WorktreeGitPaths, error) {
	if strings.TrimSpace(worktreeDir) == "" {
		return WorktreeGitPaths{}, errors.New("git rev-parse: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, worktreeDir, "--no-optional-locks", "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return WorktreeGitPaths{}, classifyGitError("git rev-parse", err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 3 || lines[0] == "" || lines[1] == "" || lines[2] == "" {
		return WorktreeGitPaths{}, fmt.Errorf("git rev-parse: salida inesperada %q", out)
	}
	return WorktreeGitPaths{
		GitDir:    strings.TrimSuffix(lines[0], "\r"),
		CommonDir: strings.TrimSuffix(lines[1], "\r"),
		TopLevel:  strings.TrimSuffix(lines[2], "\r"),
	}, nil
}

// TrackedEntry representa una entrada del índice devuelta por `git ls-files -s -z`.
type TrackedEntry struct {
	Mode  string
	OID   string
	Stage string
	Path  string
}

// ListTrackedFiles devuelve todas las entradas rastreadas del índice de worktreeDir.
func ListTrackedFiles(ctx context.Context, worktreeDir string) ([]TrackedEntry, error) {
	if strings.TrimSpace(worktreeDir) == "" {
		return nil, errors.New("git ls-files: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, worktreeDir, "ls-files", "-s", "-z")
	if err != nil {
		return nil, classifyGitError("git ls-files", err)
	}
	if out == "" {
		return nil, nil
	}
	records := strings.Split(out, "\x00")
	entries := make([]TrackedEntry, 0, len(records))
	for _, rec := range records {
		if rec == "" {
			continue
		}
		meta, path, ok := strings.Cut(rec, "\t")
		if !ok || path == "" {
			return nil, fmt.Errorf("git ls-files: entrada inesperada %q", rec)
		}
		fields := strings.Fields(meta)
		if len(fields) != 3 {
			return nil, fmt.Errorf("git ls-files: metadatos inesperados %q", meta)
		}
		entries = append(entries, TrackedEntry{
			Mode:  fields[0],
			OID:   fields[1],
			Stage: fields[2],
			Path:  path,
		})
	}
	return entries, nil
}

// classifyGitError reconoce errores de Git antiguo al observar un repositorio
// que usa `extensions.relativeWorktrees` y los envuelve en ErrIncompatible.
// Nunca reclasifica ErrRelay ni errores de ejecutor/permiso.
func classifyGitError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrRelay) || errors.Is(err, ErrMissingRunner) || errors.Is(err, ErrTargetNotAllowed) {
		return fmt.Errorf("%s: %w", op, err)
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "unknown repository extension") && strings.Contains(lower, "relativeworktrees") {
		return fmt.Errorf("%w: %s: %w", ErrIncompatible, op, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}
