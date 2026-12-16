package git

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
)

// oPath es O_PATH de Linux (igual en amd64 y arm64).
const oPath = 0x200000

const maxGitFileBytes = 64 * 1024

// UndoWorktreeAddOptions reúne los parámetros para revertir un `git worktree add`
// dentro del ejecutor (contenedor del relevo o target en pruebas).
type UndoWorktreeAddOptions struct {
	RepoDir      string `json:"repo_dir"`
	WorktreeDir  string `json:"worktree_dir"`
	Branch       string `json:"branch"`
	ExpectedOID  string `json:"expected_oid,omitempty"`
	DeleteBranch bool   `json:"delete_branch,omitempty"`
	UnsetBase    bool   `json:"unset_base,omitempty"`
	PinHandle    uint64 `json:"-"`
}

// RepoFileRunner extiende Runner con las operaciones con nombre sobre archivos
// de repositorios expuestos que deben correr en el relevo (ADR-0021).
type RepoFileRunner interface {
	PinWorktreeIdentity(ctx context.Context, repoDir, worktreeDir string) (uint64, error)
	ReleaseWorktreePin(ctx context.Context, handle uint64) error
	UndoWorktreeAdd(ctx context.Context, opts UndoWorktreeAddOptions) error
	WorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error)
	PathExistsLstat(ctx context.Context, path string) (bool, error)
	CheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error)
	DetectInProgressOps(ctx context.Context, gitDir string) ([]string, error)
	ReadIndexHash(ctx context.Context, repoDir string) (hashHex string, exists bool, err error)
	WriteIndexTree(ctx context.Context, repoDir string) (string, error)
	AllowedGitDirs(ctx context.Context, repoDir string) ([]string, error)
	StatCheckoutPair(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (repoID, gitDirID string, err error)
	VerifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (repoID, gitDirID string, err error)
}

var _ RepoFileRunner = targetRunner{}

func repoFileRunner(ctx context.Context) (RepoFileRunner, error) {
	r, err := exposedRunner(ctx)
	if err != nil {
		return nil, err
	}
	fr, ok := r.(RepoFileRunner)
	if !ok {
		return nil, fmt.Errorf("%w: el ejecutor no implementa operaciones sobre archivos del repositorio", ErrMissingRunner)
	}
	return fr, nil
}

// --- API pública (despachada al ejecutor en ctx) ---

// PinWorktreeIdentity fija con descriptores O_PATH (O_NOFOLLOW) el checkout, su
// puntero `.git` y su directorio administrativo bajo `<repoDir>/.git/worktrees/`,
// devolviendo un handle que se libera con ReleaseWorktreePin o al cerrar la sesión.
func PinWorktreeIdentity(ctx context.Context, repoDir, worktreeDir string) (uint64, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return 0, err
	}
	return fr.PinWorktreeIdentity(ctx, repoDir, worktreeDir)
}

// ReleaseWorktreePin libera el handle creado por PinWorktreeIdentity.
func ReleaseWorktreePin(ctx context.Context, handle uint64) error {
	if handle == 0 {
		return nil
	}
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return err
	}
	return fr.ReleaseWorktreePin(ctx, handle)
}

// UndoWorktreeAdd revierte de forma segura un worktree creado en la ejecución
// actual, operando sobre el handle fijado por PinWorktreeIdentity.
func UndoWorktreeAdd(ctx context.Context, opts UndoWorktreeAddOptions) error {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return err
	}
	return fr.UndoWorktreeAdd(ctx, opts)
}

// WorktreeCheckoutMissing comprueba dentro del ejecutor si el checkout de un
// worktree en worktreeDir falta o tiene su puntero `.git` o registro dañado.
func WorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return false, err
	}
	return fr.WorktreeCheckoutMissing(ctx, repoDir, worktreeDir)
}

// PathExistsLstat informa mediante Lstat dentro del ejecutor si path existe.
func PathExistsLstat(ctx context.Context, path string) (bool, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return false, err
	}
	return fr.PathExistsLstat(ctx, path)
}

// ReadIndexHash devuelve el hash SHA-256 de `.git/index` en repoDir leído sin
// seguir enlaces. Devuelve ("", false, nil) si el índice no existe.
func ReadIndexHash(ctx context.Context, repoDir string) (string, bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("leer hash del índice: el directorio no puede estar vacío")
	}
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return "", false, err
	}
	return fr.ReadIndexHash(ctx, repoDir)
}

// AllowedGitDirs consulta el gitdir reportado por Git y su EvalSymlinks dentro
// del ejecutor (usado por MergeFFOnly para validar rutas de bloqueo).
func AllowedGitDirs(ctx context.Context, repoDir string) ([]string, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return nil, err
	}
	return fr.AllowedGitDirs(ctx, repoDir)
}

// StatCheckoutPair comprueba mediante openat(O_DIRECTORY|O_NOFOLLOW) + fstat
// que repoDir y repoDir/.git son directorios reales y coinciden con wantRepoID/wantGitDirID.
func StatCheckoutPair(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return "", "", err
	}
	return fr.StatCheckoutPair(ctx, repoDir, wantRepoID, wantGitDirID)
}

// VerifyRepoCheckoutIdentity comprueba dentro del ejecutor la identidad dev:ino
// anclada de repoDir y repoDir/.git y que toplevel/gitdir/commondir de Git
// coinciden con repoDir (como texto limpio, sin EvalSymlinks), revalidando al volver.
func VerifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	fr, err := repoFileRunner(ctx)
	if err != nil {
		return "", "", err
	}
	return fr.VerifyRepoCheckoutIdentity(ctx, repoDir, wantRepoID, wantGitDirID)
}

// --- Implementación de RepoFileRunner en targetRunner (para tests y puente 1.1–2.2) ---

var (
	targetPinsMu   sync.Mutex
	targetPinsNext uint64
	targetPins     = make(map[uint64]*PinnedWorktree)
)

func (targetRunner) PinWorktreeIdentity(ctx context.Context, repoDir, worktreeDir string) (uint64, error) {
	if !isTargetExecutionAllowed(ctx) {
		return 0, ErrTargetNotAllowed
	}
	pin, err := PinWorktreeIdentityLocal(repoDir, worktreeDir)
	if err != nil {
		return 0, err
	}
	targetPinsMu.Lock()
	targetPinsNext++
	id := targetPinsNext
	targetPins[id] = pin
	targetPinsMu.Unlock()
	return id, nil
}

func (targetRunner) ReleaseWorktreePin(ctx context.Context, handle uint64) error {
	if !isTargetExecutionAllowed(ctx) {
		return ErrTargetNotAllowed
	}
	targetPinsMu.Lock()
	pin, ok := targetPins[handle]
	if ok {
		delete(targetPins, handle)
	}
	targetPinsMu.Unlock()
	if !ok {
		return nil
	}
	return pin.Release()
}

func (targetRunner) UndoWorktreeAdd(ctx context.Context, opts UndoWorktreeAddOptions) error {
	if !isTargetExecutionAllowed(ctx) {
		return ErrTargetNotAllowed
	}
	targetPinsMu.Lock()
	pin, ok := targetPins[opts.PinHandle]
	targetPinsMu.Unlock()
	if !ok {
		return fmt.Errorf("handle de worktree desconocido (%d); se conserva %s y la rama %s", opts.PinHandle, opts.WorktreeDir, opts.Branch)
	}
	return UndoWorktreeAddLocal(ctx, opts, pin)
}

func (targetRunner) WorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return false, ErrTargetNotAllowed
	}
	return WorktreeCheckoutMissingLocal(ctx, repoDir, worktreeDir)
}

func (targetRunner) PathExistsLstat(ctx context.Context, path string) (bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return false, ErrTargetNotAllowed
	}
	return PathExistsLstatLocal(path)
}

func (targetRunner) CheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}
	return CheckTargetCollisionsLocal(ctx, repoDir, targetOID, treeOID)
}

func (targetRunner) DetectInProgressOps(ctx context.Context, gitDir string) ([]string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}
	return DetectInProgressOpsLocal(gitDir), nil
}

func (targetRunner) ReadIndexHash(ctx context.Context, repoDir string) (string, bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", false, ErrTargetNotAllowed
	}
	return ReadIndexHashLocal(ctx, repoDir)
}

func (targetRunner) WriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", ErrTargetNotAllowed
	}
	return WriteIndexTreeLocal(ctx, repoDir)
}

func (targetRunner) AllowedGitDirs(ctx context.Context, repoDir string) ([]string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}
	return AllowedGitDirsLocal(ctx, repoDir)
}

func (targetRunner) StatCheckoutPair(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", "", ErrTargetNotAllowed
	}
	return StatCheckoutPairLocal(repoDir, wantRepoID, wantGitDirID)
}

func (targetRunner) VerifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", "", ErrTargetNotAllowed
	}
	return VerifyRepoCheckoutIdentityLocal(ctx, repoDir, wantRepoID, wantGitDirID)
}

// --- Implementaciones locales (ejecutadas dentro del relevo o en targetRunner) ---

type inodeIdentity struct {
	dev uint64
	ino uint64
}

// PinnedWorktree mantiene abiertos los descriptores O_PATH del checkout, su
// archivo `.git` y su registro administrativo bajo `.git/worktrees/` para
// impedir la reutilización de inodos hasta Release.
type PinnedWorktree struct {
	dirFD    int
	gitFD    int
	adminFD  int
	dir      inodeIdentity
	gitFile  inodeIdentity
	adminDir string
	admin    inodeIdentity

	closeOnce sync.Once
}

// Release cierra los descriptores O_PATH retenidos. Es seguro llamarlo más de una vez.
func (p *PinnedWorktree) Release() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		if p.adminFD >= 0 {
			_ = syscall.Close(p.adminFD)
			p.adminFD = -1
		}
		if p.gitFD >= 0 {
			_ = syscall.Close(p.gitFD)
			p.gitFD = -1
		}
		if p.dirFD >= 0 {
			_ = syscall.Close(p.dirFD)
			p.dirFD = -1
		}
	})
	return nil
}

func splitPathComponents(cleanAbs string) []string {
	trimmed := strings.Trim(cleanAbs, string(filepath.Separator))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, string(filepath.Separator))
}

func isDirectChildPath(base, target string) bool {
	cleanBase := filepath.Clean(base)
	cleanTarget := filepath.Clean(target)
	if !filepath.IsAbs(cleanBase) || !filepath.IsAbs(cleanTarget) {
		return false
	}
	baseParts := splitPathComponents(cleanBase)
	targetParts := splitPathComponents(cleanTarget)
	if len(targetParts) != len(baseParts)+1 {
		return false
	}
	for i := range baseParts {
		if targetParts[i] != baseParts[i] {
			return false
		}
	}
	child := targetParts[len(baseParts)]
	return child != "" && child != "." && child != ".."
}

func isSymlinkAt(dirfd int, name string) bool {
	fd, err := syscall.Openat(dirfd, name, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return errors.Is(err, syscall.ELOOP)
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	return syscall.Fstat(fd, &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFLNK
}

func readCappedRegularAtWithStat(dirfd int, name string, maxBytes int64) ([]byte, syscall.Stat_t, error) {
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, syscall.Stat_t{}, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, syscall.Stat_t{}, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, syscall.Stat_t{}, fmt.Errorf("%s no es un archivo regular", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, syscall.Stat_t{}, err
	}
	if int64(len(data)) > maxBytes {
		return nil, syscall.Stat_t{}, fmt.Errorf("%s supera el tamaño máximo permitido (%d bytes)", name, maxBytes)
	}
	return data, st, nil
}

func readCappedRegularAt(dirfd int, name string, maxBytes int64) ([]byte, error) {
	data, _, err := readCappedRegularAtWithStat(dirfd, name, maxBytes)
	return data, err
}

// resolveWorktreeAdminDir lee `<worktreeDir>/.git` sin seguir enlaces y exige
// que el `gitdir:` resuelto quede como hijo directo bajo `<repoDir>/.git/worktrees/`,
// comparando por componentes tras filepath.Clean (ADR-0021).
func resolveWorktreeAdminDir(repoDir, worktreeDir string) (string, error) {
	cleanWT := filepath.Clean(worktreeDir)
	wtFD, err := syscall.Open(cleanWT, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer syscall.Close(wtFD)
	return resolveWorktreeAdminDirFromFD(repoDir, cleanWT, wtFD, nil)
}

func resolveWorktreeAdminDirFromFD(repoDir, cleanWT string, wtFD int, wantGitSt *syscall.Stat_t) (string, error) {
	cleanRepo := filepath.Clean(repoDir)
	raw, readSt, err := readCappedRegularAtWithStat(wtFD, ".git", maxGitFileBytes)
	if err != nil {
		return "", err
	}
	if wantGitSt != nil && (readSt.Dev != wantGitSt.Dev || readSt.Ino != wantGitSt.Ino) {
		return "", fmt.Errorf(".git de %s cambió mientras se fijaba su identidad", cleanWT)
	}
	line := strings.TrimRight(string(raw), "\r\n")
	if strings.ContainsAny(line, "\r\n") {
		return "", fmt.Errorf("formato .git inválido en %s", cleanWT)
	}
	target, ok := strings.CutPrefix(line, "gitdir: ")
	if !ok || target == "" {
		return "", fmt.Errorf("puntero gitdir inválido en %s", cleanWT)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(cleanWT, target)
	}
	cleanTarget := filepath.Clean(target)
	worktreesRoot := filepath.Join(cleanRepo, ".git", "worktrees")
	if !isDirectChildPath(worktreesRoot, cleanTarget) {
		return "", fmt.Errorf("puntero gitdir %q fuera de %s", cleanTarget, worktreesRoot)
	}
	return cleanTarget, nil
}

// openConfinedAdminDir abre adminDir desde repoDir recorriendo `.git`,
// `worktrees` y el componente único restante estrictamente con O_DIRECTORY|O_NOFOLLOW.
func openConfinedAdminDir(repoDir, adminDir string) (int, error) {
	cleanRepo := filepath.Clean(repoDir)
	cleanAdmin := filepath.Clean(adminDir)
	worktreesRoot := filepath.Join(cleanRepo, ".git", "worktrees")
	if !isDirectChildPath(worktreesRoot, cleanAdmin) {
		return -1, fmt.Errorf("registro administrativo %q fuera de %s", cleanAdmin, worktreesRoot)
	}
	rel, err := filepath.Rel(cleanRepo, cleanAdmin)
	if err != nil {
		return -1, err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	fd, err := syscall.Open(cleanRepo, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			_ = syscall.Close(fd)
			return -1, fmt.Errorf("componente inválido %q en ruta administrativa", part)
		}
		next, oErr := syscall.Openat(fd, part, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		_ = syscall.Close(fd)
		if oErr != nil {
			return -1, oErr
		}
		fd = next
	}
	return fd, nil
}

// PinWorktreeIdentityLocal fija con descriptores O_PATH sin seguir enlaces el
// checkout, su archivo `.git` y su registro administrativo confinado bajo
// `<repoDir>/.git/worktrees/`.
func PinWorktreeIdentityLocal(repoDir, worktreeDir string) (*PinnedWorktree, error) {
	cleanWT := filepath.Clean(worktreeDir)
	dirFD, err := syscall.Open(cleanWT, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var dirSt syscall.Stat_t
	if err := syscall.Fstat(dirFD, &dirSt); err != nil {
		_ = syscall.Close(dirFD)
		return nil, err
	}
	gitFD, err := syscall.Openat(dirFD, ".git", oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = syscall.Close(dirFD)
		return nil, err
	}
	var gitSt syscall.Stat_t
	if err := syscall.Fstat(gitFD, &gitSt); err != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return nil, err
	}
	if gitSt.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return nil, fmt.Errorf(".git de %s no es un archivo regular", worktreeDir)
	}
	adminDir, err := resolveWorktreeAdminDirFromFD(repoDir, cleanWT, dirFD, &gitSt)
	if err != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return nil, err
	}
	adminFD, err := openConfinedAdminDir(repoDir, adminDir)
	if err != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return nil, err
	}
	var adminSt syscall.Stat_t
	if err := syscall.Fstat(adminFD, &adminSt); err != nil {
		_ = syscall.Close(adminFD)
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return nil, err
	}
	return &PinnedWorktree{
		dirFD:    dirFD,
		gitFD:    gitFD,
		adminFD:  adminFD,
		dir:      inodeIdentity{dev: uint64(dirSt.Dev), ino: uint64(dirSt.Ino)},
		gitFile:  inodeIdentity{dev: uint64(gitSt.Dev), ino: uint64(gitSt.Ino)},
		adminDir: adminDir,
		admin:    inodeIdentity{dev: uint64(adminSt.Dev), ino: uint64(adminSt.Ino)},
	}, nil
}

func randomUndoToken() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d", os.Getpid())
}

func matchesInode(p string, want inodeIdentity) bool {
	info, err := os.Lstat(p)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return uint64(st.Dev) == want.dev && uint64(st.Ino) == want.ino
}

type fileSnapshot struct {
	dev        uint64
	ino        uint64
	size       int64
	mode       fs.FileMode
	mtimeSec   int64
	mtimeNsec  int64
	sha256Hex  string
	linkTarget string
}

func snapshotWorktreeFile(p string) (fileSnapshot, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return fileSnapshot{}, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileSnapshot{}, fmt.Errorf("stat sin identidad de sistema para %s", p)
	}
	snap := fileSnapshot{
		dev:       uint64(st.Dev),
		ino:       uint64(st.Ino),
		size:      info.Size(),
		mode:      info.Mode(),
		mtimeSec:  int64(st.Mtim.Sec),
		mtimeNsec: int64(st.Mtim.Nsec),
	}
	switch {
	case info.Mode().IsRegular():
		fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			return fileSnapshot{}, err
		}
		f := os.NewFile(uintptr(fd), p)
		defer f.Close()
		var fst syscall.Stat_t
		if err := syscall.Fstat(fd, &fst); err != nil {
			return fileSnapshot{}, err
		}
		if uint64(fst.Dev) != snap.dev || uint64(fst.Ino) != snap.ino {
			return fileSnapshot{}, fmt.Errorf("%s cambió mientras se leía", p)
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return fileSnapshot{}, err
		}
		snap.sha256Hex = hex.EncodeToString(h.Sum(nil))
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(p)
		if err != nil {
			return fileSnapshot{}, err
		}
		snap.linkTarget = target
	default:
		return fileSnapshot{}, fmt.Errorf("tipo de archivo inesperado en %s (%v)", p, info.Mode())
	}
	return snap, nil
}

// UndoWorktreeAddLocal revierte únicamente un worktree creado en esta ejecución
// dentro del sistema de archivos del ejecutor (contenedor del relevo).
func UndoWorktreeAddLocal(ctx context.Context, opts UndoWorktreeAddOptions, wantID *PinnedWorktree) error {
	if wantID == nil {
		return fmt.Errorf("identidad de worktree ausente; se conserva %s y la rama %s", opts.WorktreeDir, opts.Branch)
	}
	worktreesRoot := filepath.Join(filepath.Clean(opts.RepoDir), ".git", "worktrees")
	if !isDirectChildPath(worktreesRoot, wantID.adminDir) {
		return fmt.Errorf("registro administrativo %q fuera de %s; se conserva %s y la rama %s", wantID.adminDir, worktreesRoot, opts.WorktreeDir, opts.Branch)
	}
	if !matchesInode(opts.WorktreeDir, wantID.dir) ||
		!matchesInode(filepath.Join(opts.WorktreeDir, ".git"), wantID.gitFile) ||
		!matchesInode(wantID.adminDir, wantID.admin) {
		return fmt.Errorf("%s fue reemplazado por otra instancia; se conserva el worktree y la rama %s", opts.WorktreeDir, opts.Branch)
	}
	entries, err := ListWorktrees(ctx, opts.RepoDir)
	if err != nil {
		return fmt.Errorf("no se pudo consultar los worktrees de %s al revertir: %w", opts.RepoDir, err)
	}
	wantPath := filepath.Clean(opts.WorktreeDir)
	wantBranch := "refs/heads/" + opts.Branch
	matched := false
	for _, entry := range entries {
		if filepath.Clean(entry.Path) == wantPath {
			if entry.Locked || entry.Detached || entry.Branch != wantBranch || (opts.ExpectedOID != "" && entry.HEAD != opts.ExpectedOID) {
				return fmt.Errorf("%s cambió de estado, rama o commit; se conserva el worktree y la rama %s", opts.WorktreeDir, opts.Branch)
			}
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("%s ya no figura registrado como worktree de %s", opts.WorktreeDir, opts.RepoDir)
	}

	parentDir := filepath.Dir(opts.WorktreeDir)
	qWT := filepath.Join(parentDir, ".yoby-undo-"+randomUndoToken())
	if err := os.Rename(opts.WorktreeDir, qWT); err != nil {
		return fmt.Errorf("no se pudo aislar %s para revertirlo: %w", opts.WorktreeDir, err)
	}
	restoreWT := func() string {
		if err := os.Rename(qWT, opts.WorktreeDir); err != nil {
			return fmt.Sprintf(" (conservado en cuarentena en %s: %v)", qWT, err)
		}
		return ""
	}

	if !matchesInode(qWT, wantID.dir) ||
		!matchesInode(filepath.Join(qWT, ".git"), wantID.gitFile) ||
		!matchesInode(wantID.adminDir, wantID.admin) {
		extra := restoreWT()
		return fmt.Errorf("%s fue reemplazado antes de aislarlo; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}
	headRefRaw, err := os.ReadFile(filepath.Join(wantID.adminDir, "HEAD"))
	if err != nil || strings.TrimSpace(string(headRefRaw)) != "ref: "+wantBranch {
		extra := restoreWT()
		return fmt.Errorf("%s cambió de rama antes de revertirlo; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}

	lockPath := filepath.Join(wantID.adminDir, "locked")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		extra := restoreWT()
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s fue bloqueado antes de revertirlo; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
		}
		return fmt.Errorf("no se pudo proteger el registro de %s antes de revertir: %w%s", opts.WorktreeDir, err, extra)
	}
	_, _ = lockFile.WriteString("yoby rollback\n")
	_ = lockFile.Close()
	unlockAdmin := func() {
		_ = os.Remove(lockPath)
	}

	tracked, err := ListTrackedFiles(ctx, qWT)
	if err != nil {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("no se pudieron listar los archivos rastreados de %s: %w%s", opts.WorktreeDir, err, extra)
	}
	filePaths := []string{".git"}
	dirSet := make(map[string]struct{})
	for _, te := range tracked {
		if te.Stage != "0" {
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("%s tiene entradas en conflicto (%s); se conserva el worktree y la rama %s%s", opts.WorktreeDir, te.Path, opts.Branch, extra)
		}
		cleanRel := filepath.Clean(filepath.FromSlash(te.Path))
		if filepath.IsAbs(cleanRel) || cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("ruta rastreada inválida %q en %s; se conserva el worktree y la rama %s%s", te.Path, opts.WorktreeDir, opts.Branch, extra)
		}
		switch te.Mode {
		case "100644", "100755", "120000":
			filePaths = append(filePaths, te.Path)
			for d := filepath.Dir(cleanRel); d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
				dirSet[filepath.ToSlash(d)] = struct{}{}
			}
		case "160000":
			dirSet[filepath.ToSlash(cleanRel)] = struct{}{}
			for d := filepath.Dir(cleanRel); d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
				dirSet[filepath.ToSlash(d)] = struct{}{}
			}
		default:
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("modo rastreado no soportado %q en %s; se conserva el worktree y la rama %s%s", te.Mode, opts.WorktreeDir, opts.Branch, extra)
		}
	}
	dirs := make([]string, 0, len(dirSet))
	for d := range dirSet {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		di := strings.Count(dirs[i], "/")
		dj := strings.Count(dirs[j], "/")
		if di != dj {
			return di > dj
		}
		return dirs[i] > dirs[j]
	})

	beforeSnaps := make([]fileSnapshot, len(filePaths))
	for i, rel := range filePaths {
		snap, snapErr := snapshotWorktreeFile(filepath.Join(qWT, filepath.FromSlash(rel)))
		if snapErr != nil {
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("no se pudo inspeccionar %s en %s antes de revertir: %w%s", rel, opts.WorktreeDir, snapErr, extra)
		}
		beforeSnaps[i] = snap
	}

	st, err := InspectWorktreeStatus(ctx, qWT)
	if err != nil {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("no se pudo comprobar el estado de %s antes de revertir: %w%s", opts.WorktreeDir, err, extra)
	}
	if !st.Clean() {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s ya tiene cambios locales; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}
	if headOID, err := ResolveCommit(ctx, qWT, "HEAD"); err != nil || (opts.ExpectedOID != "" && headOID != opts.ExpectedOID) {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s cambió de commit antes de revertirlo; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}
	if !matchesInode(qWT, wantID.dir) ||
		!matchesInode(filepath.Join(qWT, ".git"), wantID.gitFile) ||
		!matchesInode(wantID.adminDir, wantID.admin) {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s cambió de identidad antes de retirarlo; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}
	if headRefRaw, err := os.ReadFile(filepath.Join(wantID.adminDir, "HEAD")); err != nil || strings.TrimSpace(string(headRefRaw)) != "ref: "+wantBranch {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s cambió de rama antes de retirarlo; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}

	qStage := filepath.Join(parentDir, ".yoby-undo-stage-"+randomUndoToken())
	if err := os.Mkdir(qStage, 0o700); err != nil {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("no se pudo preparar el staging de reversión para %s: %w%s", opts.WorktreeDir, err, extra)
	}
	type stagedFile struct {
		src  string
		dst  string
		snap fileSnapshot
	}
	staged := make([]stagedFile, 0, len(filePaths))
	var removedDirs []string
	rollbackStage := func() string {
		for i := len(removedDirs) - 1; i >= 0; i-- {
			_ = os.Mkdir(removedDirs[i], 0o755)
		}
		for i := len(staged) - 1; i >= 0; i-- {
			sf := staged[i]
			if _, lerr := os.Lstat(sf.src); errors.Is(lerr, os.ErrNotExist) {
				_ = os.Rename(sf.dst, sf.src)
			} else {
				_ = os.Remove(sf.dst)
			}
		}
		_ = syscall.Rmdir(qStage)
		unlockAdmin()
		return restoreWT()
	}

	for i, rel := range filePaths {
		src := filepath.Join(qWT, filepath.FromSlash(rel))
		dst := filepath.Join(qStage, fmt.Sprintf("%d", i))
		if err := os.Rename(src, dst); err != nil {
			extra := rollbackStage()
			return fmt.Errorf("no se pudo aislar %s en %s: %w%s", rel, opts.WorktreeDir, err, extra)
		}
		staged = append(staged, stagedFile{src: src, dst: dst, snap: beforeSnaps[i]})
		afterSnap, snapErr := snapshotWorktreeFile(dst)
		if snapErr != nil || afterSnap != beforeSnaps[i] {
			extra := rollbackStage()
			return fmt.Errorf("%s cambió durante la reversión en %s; se conserva el worktree y la rama %s%s", rel, opts.WorktreeDir, opts.Branch, extra)
		}
	}

	for _, relDir := range dirs {
		d := filepath.Join(qWT, filepath.FromSlash(relDir))
		if err := syscall.Rmdir(d); err != nil {
			extra := rollbackStage()
			return fmt.Errorf("%s recibió cambios concurrentes en %s; se conserva el worktree y la rama %s%s", opts.WorktreeDir, relDir, opts.Branch, extra)
		}
		removedDirs = append(removedDirs, d)
	}

	if err := syscall.Rmdir(qWT); err != nil {
		extra := rollbackStage()
		return fmt.Errorf("%s recibió archivos nuevos durante la reversión; se conserva el worktree y la rama %s%s", opts.WorktreeDir, opts.Branch, extra)
	}

	stageDirty := false
	for _, sf := range staged {
		afterSnap, snapErr := snapshotWorktreeFile(sf.dst)
		if snapErr != nil || afterSnap != sf.snap {
			stageDirty = true
			break
		}
	}
	if stageDirty {
		unlockAdmin()
		return fmt.Errorf("un archivo rastreado de %s cambió mientras se retiraba; copia conservada en %s y rama %s intacta", opts.WorktreeDir, qStage, opts.Branch)
	}
	if err := os.RemoveAll(qStage); err != nil {
		unlockAdmin()
		return fmt.Errorf("no se pudo limpiar el staging temporal %s: %w", qStage, err)
	}

	var branchErr error
	if opts.DeleteBranch {
		if !matchesInode(wantID.adminDir, wantID.admin) {
			branchErr = fmt.Errorf("el registro de %s cambió antes de borrar la rama %s; se conserva la rama", opts.WorktreeDir, opts.Branch)
		} else if qHeadRaw, err := os.ReadFile(filepath.Join(wantID.adminDir, "HEAD")); err != nil || strings.TrimSpace(string(qHeadRaw)) != "ref: "+wantBranch {
			branchErr = fmt.Errorf("%s cambió de rama antes de borrar %s; se conserva la rama", opts.WorktreeDir, opts.Branch)
		} else {
			findOtherUser := func() (string, error) {
				afterEntries, listErr := ListWorktrees(ctx, opts.RepoDir)
				if listErr != nil {
					return "", listErr
				}
				for _, e := range afterEntries {
					if filepath.Clean(e.Path) != wantPath && !e.Detached && e.Branch == wantBranch {
						return e.Path, nil
					}
				}
				return "", nil
			}
			inUseElsewhere, listErr := findOtherUser()
			if listErr != nil {
				branchErr = fmt.Errorf("se retiró %s pero no se pudo comprobar si otra copia usa la rama %s: %w", opts.WorktreeDir, opts.Branch, listErr)
			} else if inUseElsewhere != "" {
				branchErr = fmt.Errorf("se retiró %s pero la rama %s está en uso en %s; se conserva la rama", opts.WorktreeDir, opts.Branch, inUseElsewhere)
			} else if err := DeleteBranchIfAtOID(ctx, opts.RepoDir, opts.Branch, opts.ExpectedOID); err != nil {
				branchErr = fmt.Errorf("se retiró %s pero no se pudo borrar la rama %s: %w", opts.WorktreeDir, opts.Branch, err)
			} else {
				postUser, postErr := findOtherUser()
				if postErr != nil || postUser != "" {
					restoreErr := CreateBranchIfMissing(ctx, opts.RepoDir, opts.Branch, opts.ExpectedOID)
					if postUser != "" {
						if restoreErr != nil {
							branchErr = fmt.Errorf("la rama %s fue tomada por %s durante la reversión y no se pudo restaurar en %s: %w", opts.Branch, postUser, opts.ExpectedOID, restoreErr)
						} else {
							branchErr = fmt.Errorf("se retiró %s pero la rama %s fue tomada por %s durante la reversión; se restauró en %s", opts.WorktreeDir, opts.Branch, postUser, opts.ExpectedOID)
						}
					} else {
						if restoreErr != nil {
							branchErr = fmt.Errorf("no se pudo confirmar el uso de la rama %s tras borrarla (%v) ni restaurarla en %s: %w", opts.Branch, postErr, opts.ExpectedOID, restoreErr)
						} else {
							branchErr = fmt.Errorf("no se pudo confirmar el uso de la rama %s tras borrarla (%v); se restauró en %s", opts.Branch, postErr, opts.ExpectedOID)
						}
					}
				} else if opts.UnsetBase {
					if unsetErr := UnsetLaneBase(ctx, opts.RepoDir, opts.Branch); unsetErr != nil {
						branchErr = fmt.Errorf("se borró la rama %s pero no se pudo quitar su registro de base: %w", opts.Branch, unsetErr)
					}
				}
			}
		}
	}

	qAdmin := filepath.Join(filepath.Dir(wantID.adminDir), ".yoby-undo-admin-"+randomUndoToken())
	if matchesInode(wantID.adminDir, wantID.admin) {
		if err := os.Rename(wantID.adminDir, qAdmin); err != nil {
			unlockAdmin()
			if branchErr != nil {
				return fmt.Errorf("%w; además no se pudo aislar el registro de %s: %w", branchErr, opts.WorktreeDir, err)
			}
			return fmt.Errorf("no se pudo aislar el registro de %s: %w", opts.WorktreeDir, err)
		}
		if !matchesInode(qAdmin, wantID.admin) {
			_ = os.Rename(qAdmin, wantID.adminDir)
			if branchErr != nil {
				return branchErr
			}
			return fmt.Errorf("el registro de %s fue reemplazado; se conserva el registro", opts.WorktreeDir)
		}
		if err := os.RemoveAll(qAdmin); err != nil {
			if branchErr != nil {
				return fmt.Errorf("%w; además no se pudo borrar el registro administrativo de %s: %w", branchErr, opts.WorktreeDir, err)
			}
			return fmt.Errorf("no se pudo borrar el registro administrativo de %s: %w", opts.WorktreeDir, err)
		}
		_ = syscall.Rmdir(filepath.Dir(wantID.adminDir))
	}
	return branchErr
}

// WorktreeCheckoutMissingLocal comprueba en el sistema de archivos local (del
// relevo) si el worktree en worktreeDir falta o tiene su enlace `.git` o
// registro administrativo roto. Compara rutas con filepath.Clean sin EvalSymlinks.
func WorktreeCheckoutMissingLocal(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	cleanWT := filepath.Clean(worktreeDir)
	info, err := os.Lstat(cleanWT)
	if err != nil || !info.IsDir() {
		return true, nil
	}
	gitPtrPath := filepath.Join(cleanWT, ".git")
	gitInfo, err := os.Lstat(gitPtrPath)
	if err != nil || !gitInfo.Mode().IsRegular() {
		return true, nil
	}
	paths, err := InspectWorktreeGitPaths(ctx, cleanWT)
	if err != nil {
		if errors.Is(err, ErrRelay) || errors.Is(err, ErrMissingRunner) || errors.Is(err, ErrTargetNotAllowed) || errors.Is(err, ErrIncompatible) || ctx.Err() != nil {
			return false, err
		}
		return true, nil
	}
	if filepath.Clean(paths.TopLevel) != cleanWT {
		return true, nil
	}
	target := filepath.Clean(paths.GitDir)
	targetInfo, err := os.Lstat(target)
	if err != nil || !targetInfo.IsDir() {
		return true, nil
	}
	if repoDir != "" {
		cleanRepo := filepath.Clean(repoDir)
		wantCommon := filepath.Join(cleanRepo, ".git")
		if filepath.Clean(paths.CommonDir) != wantCommon {
			return true, nil
		}
		wantRoot := filepath.Join(cleanRepo, ".git", "worktrees")
		if filepath.Dir(target) != wantRoot || target == wantRoot {
			return true, nil
		}
	}
	targetFD, err := syscall.Open(target, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return true, nil
	}
	defer syscall.Close(targetFD)

	backRaw, err := readCappedRegularAt(targetFD, "gitdir", maxGitFileBytes)
	if err != nil {
		return true, nil
	}
	backLine := strings.TrimRight(string(backRaw), "\r\n")
	if backLine == "" || strings.ContainsAny(backLine, "\r\n") {
		return true, nil
	}
	backPath := backLine
	if !filepath.IsAbs(backPath) {
		backPath = filepath.Join(target, backPath)
	}
	backInfo, err := os.Lstat(filepath.Clean(backPath))
	if err != nil || !backInfo.Mode().IsRegular() || !os.SameFile(gitInfo, backInfo) {
		return true, nil
	}
	return false, nil
}

// PathExistsLstatLocal comprueba con os.Lstat si path existe.
func PathExistsLstatLocal(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// DetectInProgressOpsLocal inspecciona gitDir sin seguir enlaces en busca de
// operaciones Git en curso (merge, rebase, bisect, cherry-pick, revert, sequencer).
func DetectInProgressOpsLocal(gitDir string) []string {
	var ops []string
	exists := func(name string) bool {
		_, err := os.Lstat(filepath.Join(gitDir, name))
		return err == nil
	}
	if exists("MERGE_HEAD") {
		ops = append(ops, "merge")
	}
	if exists("rebase-merge") || exists("rebase-apply") {
		ops = append(ops, "rebase")
	}
	if exists("BISECT_LOG") || exists("BISECT_START") {
		ops = append(ops, "bisect")
	}
	hasCherryOrRevert := false
	if exists("CHERRY_PICK_HEAD") {
		ops = append(ops, "cherry-pick")
		hasCherryOrRevert = true
	}
	if exists("REVERT_HEAD") {
		ops = append(ops, "revert")
		hasCherryOrRevert = true
	}
	if !hasCherryOrRevert && (exists("sequencer/todo") || exists("sequencer/head") || exists("sequencer/opts") || exists("sequencer")) {
		ops = append(ops, "sequencer")
	}
	return ops
}

func openRepoGitDirNoFollow(ctx context.Context, repoDir string) (int, error) {
	cleanRepo := filepath.Clean(repoDir)
	repoFD, err := syscall.Open(cleanRepo, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	defer syscall.Close(repoFD)

	gitFD, err := syscall.Openat(repoFD, ".git", oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err == nil {
		return gitFD, nil
	}
	// Si `.git` es un archivo regular (worktree), preguntar su gitdir a Git.
	if errors.Is(err, syscall.ENOTDIR) && !isSymlinkAt(repoFD, ".git") {
		paths, pErr := InspectWorktreeGitPaths(ctx, cleanRepo)
		if pErr != nil {
			return -1, pErr
		}
		return syscall.Open(filepath.Clean(paths.GitDir), oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	}
	return -1, err
}

// ReadIndexHashLocal lee `.git/index` en repoDir sin seguir enlaces y devuelve
// su hash SHA-256 en hexadecimal. Devuelve ("", false, nil) si no existe.
func ReadIndexHashLocal(ctx context.Context, repoDir string) (string, bool, error) {
	gitFD, err := openRepoGitDirNoFollow(ctx, repoDir)
	if err != nil {
		return "", false, err
	}
	defer syscall.Close(gitFD)

	idxFD, err := syscall.Openat(gitFD, "index", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return "", false, nil
		}
		return "", false, err
	}
	f := os.NewFile(uintptr(idxFD), filepath.Join(repoDir, ".git", "index"))
	defer f.Close()

	var st syscall.Stat_t
	if err := syscall.Fstat(idxFD, &st); err != nil {
		return "", false, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return "", false, fmt.Errorf("el índice de %s no es un archivo regular", repoDir)
	}

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(h.Sum(nil)), true, nil
}

// WriteIndexTreeLocal copia `.git/index` a un directorio temporal en /tmp y
// ejecuta `git write-tree` contra esa copia (`GIT_INDEX_FILE`), devolviendo el OID.
func WriteIndexTreeLocal(ctx context.Context, repoDir string) (string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", errors.New("git write-tree: el directorio no puede estar vacío")
	}

	gitFD, err := openRepoGitDirNoFollow(ctx, repoDir)
	if err != nil {
		return "", fmt.Errorf("git write-tree: abrir gitdir de %s: %w", repoDir, err)
	}
	defer syscall.Close(gitFD)

	var (
		rawIdx    []byte
		hasIndex  bool
		idxErrMsg error
	)
	idxFD, openErr := syscall.Openat(gitFD, "index", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if openErr != nil {
		if !errors.Is(openErr, syscall.ENOENT) {
			idxErrMsg = openErr
		}
	} else {
		f := os.NewFile(uintptr(idxFD), filepath.Join(repoDir, ".git", "index"))
		var st syscall.Stat_t
		if fErr := syscall.Fstat(idxFD, &st); fErr != nil {
			idxErrMsg = fErr
		} else if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
			idxErrMsg = fmt.Errorf("el índice de %s no es un archivo regular", repoDir)
		} else {
			rawIdx, idxErrMsg = io.ReadAll(f)
			hasIndex = idxErrMsg == nil
		}
		_ = f.Close()
	}
	if idxErrMsg != nil {
		return "", fmt.Errorf("git write-tree: leer índice de %s: %w", repoDir, idxErrMsg)
	}

	tmpDir, err := os.MkdirTemp("", "yoby-index-*")
	if err != nil {
		return "", fmt.Errorf("git write-tree: crear directorio temporal para índice: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpIndex := filepath.Join(tmpDir, "index")
	if hasIndex {
		if err := os.WriteFile(tmpIndex, rawIdx, 0o600); err != nil {
			return "", fmt.Errorf("git write-tree: copiar índice temporal: %w", err)
		}
	}

	out, err := runGitSafeWithOpts(ctx, repoDir, map[string]string{"GIT_INDEX_FILE": tmpIndex}, nil, "--no-optional-locks", "write-tree")
	if err != nil {
		return "", classifyGitError("git write-tree", err)
	}
	oid := strings.TrimSpace(out)
	if !isHexOID(oid) {
		return "", fmt.Errorf("git write-tree: salida inesperada %q", out)
	}
	return oid, nil
}

// AllowedGitDirsLocal devuelve el gitdir reportado por Git y su EvalSymlinks
// dentro del entorno del ejecutor.
func AllowedGitDirsLocal(ctx context.Context, repoDir string) ([]string, error) {
	paths, err := InspectWorktreeGitPaths(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(paths.GitDir) == "" {
		return nil, nil
	}
	cleanDir := filepath.Clean(paths.GitDir)
	dirs := []string{cleanDir}
	if resolved, rErr := filepath.EvalSymlinks(cleanDir); rErr == nil {
		resolved = filepath.Clean(resolved)
		if resolved != cleanDir {
			dirs = append(dirs, resolved)
		}
	}
	return dirs, nil
}

// StatCheckoutPairLocal abre parent, repoDir y repoDir/.git mediante
// openat(O_DIRECTORY|O_NOFOLLOW) y lee sus identidades dev:ino con fstat.
func StatCheckoutPairLocal(repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	cleanRepo := filepath.Clean(repoDir)
	parentPath := filepath.Dir(cleanRepo)
	baseName := filepath.Base(cleanRepo)

	parentFD, err := syscall.Open(parentPath, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
			return "", "", fmt.Errorf("el directorio padre de %s es un enlace simbólico o no es un directorio", repoDir)
		}
		return "", "", fmt.Errorf("no se puede inspeccionar el directorio padre de %s: %w", repoDir, err)
	}
	defer syscall.Close(parentFD)

	repoFD, err := syscall.Openat(parentFD, baseName, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENOTDIR) && isSymlinkAt(parentFD, baseName):
			return "", "", fmt.Errorf("el repositorio %s fue reemplazado por un enlace simbólico", repoDir)
		case errors.Is(err, syscall.ENOTDIR):
			return "", "", fmt.Errorf("la ruta del repositorio %s no es un directorio", repoDir)
		default:
			return "", "", fmt.Errorf("no se puede acceder al repositorio %s: %w", repoDir, err)
		}
	}
	defer syscall.Close(repoFD)

	var repoSt syscall.Stat_t
	if err := syscall.Fstat(repoFD, &repoSt); err != nil {
		return "", "", fmt.Errorf("fstat sobre %s: %w", repoDir, err)
	}
	gotRepoID := fmt.Sprintf("%d:%d", repoSt.Dev, repoSt.Ino)
	if wantRepoID != "" && gotRepoID != wantRepoID {
		return "", "", fmt.Errorf("el checkout %s cambió de identidad (%s != %s)", repoDir, gotRepoID, wantRepoID)
	}

	gitEntry := filepath.Join(cleanRepo, ".git")
	gitFD, err := syscall.Openat(repoFD, ".git", oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENOTDIR) && isSymlinkAt(repoFD, ".git"):
			return "", "", fmt.Errorf("%s es un enlace simbólico", gitEntry)
		case errors.Is(err, syscall.ENOTDIR):
			return "", "", fmt.Errorf("%s no es el directorio de un clon principal", gitEntry)
		default:
			return "", "", fmt.Errorf("no se puede acceder a %s: %w", gitEntry, err)
		}
	}
	defer syscall.Close(gitFD)

	var gitSt syscall.Stat_t
	if err := syscall.Fstat(gitFD, &gitSt); err != nil {
		return "", "", fmt.Errorf("fstat sobre %s: %w", gitEntry, err)
	}
	gotGitDirID := fmt.Sprintf("%d:%d", gitSt.Dev, gitSt.Ino)
	if wantGitDirID != "" && gotGitDirID != wantGitDirID {
		return "", "", fmt.Errorf("el directorio .git de %s cambió de identidad (%s != %s)", repoDir, gotGitDirID, wantGitDirID)
	}
	return gotRepoID, gotGitDirID, nil
}

// VerifyRepoCheckoutIdentityLocal comprueba que repoDir y repoDir/.git son
// directorios reales (sin enlaces simbólicos), conservan su identidad dev:ino
// anclada y coinciden con toplevel/gitdir/commondir de Git (por filepath.Clean,
// sin EvalSymlinks), revalidando las identidades al volver de rev-parse.
func VerifyRepoCheckoutIdentityLocal(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	gotRepoID, gotGitDirID, err := StatCheckoutPairLocal(repoDir, wantRepoID, wantGitDirID)
	if err != nil {
		return "", "", err
	}

	cleanRepo := filepath.Clean(repoDir)
	gitEntry := filepath.Join(cleanRepo, ".git")
	paths, err := InspectWorktreeGitPaths(ctx, cleanRepo)
	if err != nil {
		return "", "", fmt.Errorf("no se pudo inspeccionar el repositorio Git %s: %w", repoDir, err)
	}
	if filepath.Clean(paths.TopLevel) != cleanRepo {
		return "", "", fmt.Errorf("el toplevel de Git (%s) no coincide con %s", paths.TopLevel, repoDir)
	}
	if filepath.Clean(paths.GitDir) != gitEntry || filepath.Clean(paths.CommonDir) != gitEntry {
		return "", "", fmt.Errorf("el directorio Git (%s) no coincide con %s", paths.GitDir, gitEntry)
	}

	if _, _, err := StatCheckoutPairLocal(cleanRepo, gotRepoID, gotGitDirID); err != nil {
		return "", "", err
	}
	return gotRepoID, gotGitDirID, nil
}

// CheckTargetCollisionsLocal ejecuta la detección de colisiones de rutas no
// rastreadas en el sistema de archivos local del ejecutor.
func CheckTargetCollisionsLocal(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	entries, err := diffTreeRaw(ctx, repoDir, targetOID, treeOID)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for _, e := range entries {
		if e.status == "A" || e.status == "T" {
			candidates = append(candidates, e.path)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	trackedFiles, trackedDirs, err := listTreeTrackedPaths(ctx, repoDir, targetOID)
	if err != nil {
		return nil, err
	}

	collisionSet := map[string]bool{}
	for _, rel := range candidates {
		parts := strings.Split(rel, "/")
		skipLeaf := false
		for depth := 1; depth < len(parts); depth++ {
			parent := strings.Join(parts[:depth], "/")
			info, lerr := os.Lstat(filepath.Join(repoDir, filepath.FromSlash(parent)))
			if errors.Is(lerr, fs.ErrNotExist) {
				skipLeaf = true
				break
			}
			if lerr != nil {
				return nil, fmt.Errorf("comprobar colisión en %s: %w", parent, lerr)
			}
			if info.IsDir() {
				continue
			}
			if trackedFiles[parent] {
				skipLeaf = true
				break
			}
			collisionSet[parent] = true
			skipLeaf = true
			break
		}
		if skipLeaf {
			continue
		}

		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		info, lerr := os.Lstat(full)
		if errors.Is(lerr, fs.ErrNotExist) {
			continue
		}
		if lerr != nil {
			return nil, fmt.Errorf("comprobar colisión en %s: %w", rel, lerr)
		}
		if !info.IsDir() {
			if !trackedFiles[rel] {
				collisionSet[rel] = true
			}
			continue
		}
		if !trackedDirs[rel] {
			collisionSet[rel] = true
			continue
		}
		if err := collectUntrackedUnderDir(repoDir, rel, trackedFiles, trackedDirs, collisionSet); err != nil {
			return nil, err
		}
	}

	if len(collisionSet) == 0 {
		return nil, nil
	}
	collisions := make([]string, 0, len(collisionSet))
	for p := range collisionSet {
		collisions = append(collisions, p)
	}
	slices.Sort(collisions)
	return collisions, nil
}

func collectUntrackedUnderDir(repoDir, relDir string, trackedFiles, trackedDirs, out map[string]bool) error {
	entries, err := os.ReadDir(filepath.Join(repoDir, filepath.FromSlash(relDir)))
	if err != nil {
		return fmt.Errorf("leer directorio %s: %w", relDir, err)
	}
	for _, entry := range entries {
		childRel := relDir + "/" + entry.Name()
		if entry.Type()&fs.ModeDir != 0 {
			if !trackedDirs[childRel] {
				out[childRel] = true
				continue
			}
			if err := collectUntrackedUnderDir(repoDir, childRel, trackedFiles, trackedDirs, out); err != nil {
				return err
			}
			continue
		}
		if !trackedFiles[childRel] {
			out[childRel] = true
		}
	}
	return nil
}
