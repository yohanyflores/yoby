package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// AnchoredEntry describe los metadatos de una entrada bajo `repositories/` o
// `lanes/` observada sin seguir enlaces simbólicos (O_NOFOLLOW).
type AnchoredEntry struct {
	Exists    bool
	IsDir     bool
	IsSymlink bool
	IsRegular bool
	DevIno    string
}

// AnchoredDirEntry describe una entrada listada dentro de un directorio anclado.
type AnchoredDirEntry struct {
	Name      string
	IsDir     bool
	IsSymlink bool
}

// AnchoredObserver realiza lecturas ancladas debajo de `repositories/` y
// `lanes/` de un workspace (ADR-0021). Abre `ReposDir` y `LanesDir` por su ruta
// resuelta (estructura del workspace) y debajo recorre cada componente con
// `O_NOFOLLOW` sobre `openAnchored`.
type AnchoredObserver struct {
	ReposDir string
	LanesDir string
	// WorktreesDir es la ruta resuelta de `worktrees/` (ADR-0046); vacía si
	// el comando no la observa.
	WorktreesDir string
}

// NewAnchoredObserver crea un observador anclado para las rutas resueltas de
// `repositories/` y `lanes/`.
func NewAnchoredObserver(resolvedReposDir, resolvedLanesDir string) AnchoredObserver {
	return AnchoredObserver{
		ReposDir: filepath.Clean(resolvedReposDir),
		LanesDir: filepath.Clean(resolvedLanesDir),
	}
}

func validateSingleName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("nombre de entrada inválido %q", name)
	}
	return nil
}

func statAtNoFollow(dirfd int, name string) (AnchoredEntry, error) {
	if err := validateSingleName(name); err != nil {
		return AnchoredEntry{}, err
	}
	fd, err := syscall.Openat(dirfd, name, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return AnchoredEntry{}, nil
		}
		if errors.Is(err, syscall.ELOOP) {
			return AnchoredEntry{Exists: true, IsSymlink: true}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(fd)

	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return AnchoredEntry{}, err
	}
	kind := st.Mode & syscall.S_IFMT
	return AnchoredEntry{
		Exists:    true,
		IsDir:     kind == syscall.S_IFDIR,
		IsSymlink: kind == syscall.S_IFLNK,
		IsRegular: kind == syscall.S_IFREG,
		DevIno:    fmt.Sprintf("%d:%d", st.Dev, st.Ino),
	}, nil
}

func openStructureDir(dir string) (int, error) {
	if strings.TrimSpace(dir) == "" {
		return -1, fs.ErrNotExist
	}
	clean := filepath.Clean(dir)
	parent := filepath.Dir(clean)
	base := filepath.Base(clean)
	if parent == clean || base == "" || base == "." || base == string(filepath.Separator) {
		return openAnchored(clean, nil, clean, nil)
	}
	return openAnchored(parent, nil, clean, []string{base})
}

func readAnchoredDirEntries(pathFD int, label string) ([]fs.DirEntry, error) {
	readFD, err := syscall.Openat(pathFD, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", label, err)
	}
	f := os.NewFile(uintptr(readFD), label)
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", label, err)
	}
	return entries, nil
}

// ReposDirExists informa si `repositories/` existe como directorio real.
func (o AnchoredObserver) ReposDirExists() (bool, error) {
	return structureDirExists(o.ReposDir)
}

// LanesDirExists informa si `lanes/` existe como directorio real.
func (o AnchoredObserver) LanesDirExists() (bool, error) {
	return structureDirExists(o.LanesDir)
}

// WorktreesDirExists informa si `worktrees/` existe como directorio real;
// false si el observador no la conoce.
func (o AnchoredObserver) WorktreesDirExists() (bool, error) {
	if o.WorktreesDir == "" {
		return false, nil
	}
	return structureDirExists(o.WorktreesDir)
}

func structureDirExists(dir string) (bool, error) {
	fd, err := openStructureDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return false, nil
		}
		return false, err
	}
	_ = syscall.Close(fd)
	return true, nil
}

// ListRepos lista las entradas directas de `repositories/` sin seguir enlaces.
// Si `repositories/` no existe, devuelve (nil, nil).
func (o AnchoredObserver) ListRepos() ([]AnchoredDirEntry, error) {
	return listStructureDir(o.ReposDir)
}

// ListLanes lista las entradas directas de `lanes/`, como ListRepos.
func (o AnchoredObserver) ListLanes() ([]AnchoredDirEntry, error) {
	return listStructureDir(o.LanesDir)
}

func listStructureDir(dir string) ([]AnchoredDirEntry, error) {
	fd, err := openStructureDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return nil, nil
		}
		return nil, err
	}
	defer syscall.Close(fd)

	raw, err := readAnchoredDirEntries(fd, dir)
	if err != nil {
		return nil, err
	}
	out := make([]AnchoredDirEntry, 0, len(raw))
	for _, e := range raw {
		st, stErr := statAtNoFollow(fd, e.Name())
		if stErr != nil {
			return nil, stErr
		}
		if !st.Exists {
			continue
		}
		out = append(out, AnchoredDirEntry{
			Name:      e.Name(),
			IsDir:     st.IsDir,
			IsSymlink: st.IsSymlink,
		})
	}
	return out, nil
}

// StatRepo observa `repositories/<repoName>` sin seguir enlaces.
func (o AnchoredObserver) StatRepo(repoName string) (AnchoredEntry, error) {
	if err := validateSingleName(repoName); err != nil {
		return AnchoredEntry{}, err
	}
	fd, err := openStructureDir(o.ReposDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(fd)
	return statAtNoFollow(fd, repoName)
}

// StatRepoGit observa `repositories/<repoName>/.git` sin seguir enlaces ni en
// `<repoName>` ni en `.git`.
func (o AnchoredObserver) StatRepoGit(repoName string) (AnchoredEntry, error) {
	if err := validateSingleName(repoName); err != nil {
		return AnchoredEntry{}, err
	}
	reposFD, err := openStructureDir(o.ReposDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(reposFD)

	repoFD, err := openDirAt(reposFD, repoName, repoName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(repoFD)
	return statAtNoFollow(repoFD, ".git")
}

// StatLane observa `lanes/<laneName>` sin seguir enlaces.
func (o AnchoredObserver) StatLane(laneName string) (AnchoredEntry, error) {
	if err := validateSingleName(laneName); err != nil {
		return AnchoredEntry{}, err
	}
	fd, err := openStructureDir(o.LanesDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(fd)
	return statAtNoFollow(fd, laneName)
}

// ListLaneEntries observa `lanes/<laneName>` sin seguir enlaces y, si es un
// directorio real, lista sus entradas sobre el descriptor abierto.
func (o AnchoredObserver) ListLaneEntries(laneName string) (exists, isDir bool, entries []LaneDirEntry, err error) {
	return listGroupEntries(o.LanesDir, laneName)
}

// ListWorktrees lista las entradas directas de `worktrees/`, como ListRepos
// (ADR-0046).
func (o AnchoredObserver) ListWorktrees() ([]AnchoredDirEntry, error) {
	if o.WorktreesDir == "" {
		return nil, nil
	}
	return listStructureDir(o.WorktreesDir)
}

// ListWorktreeEntries observa `worktrees/<name>` como ListLaneEntries.
func (o AnchoredObserver) ListWorktreeEntries(name string) (exists, isDir bool, entries []LaneDirEntry, err error) {
	if o.WorktreesDir == "" {
		return false, false, nil, validateSingleName(name)
	}
	return listGroupEntries(o.WorktreesDir, name)
}

// StatWorktree observa `worktrees/<name>` sin seguir enlaces.
func (o AnchoredObserver) StatWorktree(name string) (AnchoredEntry, error) {
	if err := validateSingleName(name); err != nil {
		return AnchoredEntry{}, err
	}
	if o.WorktreesDir == "" {
		return AnchoredEntry{}, nil
	}
	fd, err := openStructureDir(o.WorktreesDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(fd)
	return statAtNoFollow(fd, name)
}

// listGroupEntries observa `<base>/<name>` (una lane o un worktree) sin
// seguir enlaces y, si es un directorio real, lista sus entradas sobre el
// descriptor abierto.
func listGroupEntries(base, laneName string) (exists, isDir bool, entries []LaneDirEntry, err error) {
	if err := validateSingleName(laneName); err != nil {
		return false, false, nil, err
	}
	lanesFD, err := openStructureDir(base)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return false, false, nil, nil
		}
		return false, false, nil, err
	}
	defer syscall.Close(lanesFD)

	st, err := statAtNoFollow(lanesFD, laneName)
	if err != nil {
		return false, false, nil, err
	}
	if !st.Exists {
		return false, false, nil, nil
	}
	if st.IsSymlink || !st.IsDir {
		return true, false, nil, nil
	}

	laneFD, err := openDirAt(lanesFD, laneName, laneName)
	if err != nil {
		if errors.Is(err, ErrCheckoutSymlink) || errors.Is(err, ErrCheckoutNotDir) {
			return true, false, nil, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return false, false, nil, nil
		}
		return false, false, nil, err
	}
	defer syscall.Close(laneFD)

	lanePath := filepath.Join(base, laneName)
	raw, err := readAnchoredDirEntries(laneFD, lanePath)
	if err != nil {
		return true, true, nil, err
	}
	out := make([]LaneDirEntry, 0, len(raw))
	for _, e := range raw {
		out = append(out, LaneDirEntry{
			Name: e.Name(),
			Path: filepath.Join(lanePath, e.Name()),
		})
	}
	slices.SortFunc(out, func(a, b LaneDirEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return true, true, out, nil
}

// StatLaneRepo observa `lanes/<laneName>/<repoName>` sin seguir enlaces en
// ninguno de los dos niveles.
func (o AnchoredObserver) StatLaneRepo(laneName, repoName string) (AnchoredEntry, error) {
	if err := validateSingleName(laneName); err != nil {
		return AnchoredEntry{}, err
	}
	if err := validateSingleName(repoName); err != nil {
		return AnchoredEntry{}, err
	}
	lanesFD, err := openStructureDir(o.LanesDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(lanesFD)

	laneFD, err := openDirAt(lanesFD, laneName, laneName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return AnchoredEntry{}, nil
		}
		return AnchoredEntry{}, err
	}
	defer syscall.Close(laneFD)
	return statAtNoFollow(laneFD, repoName)
}
