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

	"github.com/yohanyflores/yoby/internal/catalog"
)

// WorkspaceReposFormat resume lo observado de forma segura y anclada sobre los
// clones presentes en `repositories/` de un workspace (incluidos los que dejó
// de declarar el proyecto), sin invocar `git`.
type WorkspaceReposFormat struct {
	UsesRelativeWorktrees bool
	RelativeRepos         []string
	HasRegisteredLanes    bool
	LaneRepos             []string
}

// ObserveWorkspaceReposFormat inspecciona la configuración de Git y los
// registros de worktrees de todos los clones en `workspaces/<ws>/repositories/`
// sin seguir enlaces simbólicos bajo `rootDir` y sin ejecutar `git`, de modo
// que funciona incluso con un Git antiguo en el target o después de cerrar la
// última lane (ADR-0017).
func ObserveWorkspaceReposFormat(rootDir string, wsID catalog.ID) (WorkspaceReposFormat, error) {
	if _, err := os.Stat(rootDir); errors.Is(err, os.ErrNotExist) {
		return WorkspaceReposFormat{}, nil
	} else if err != nil {
		return WorkspaceReposFormat{}, fmt.Errorf("no se pudo inspeccionar la raíz %s: %w", rootDir, err)
	}

	wsDir := filepath.Join(rootDir, "workspaces", wsID.String())
	realWsDir := wsDir
	if resolvedRoot, err := filepath.EvalSymlinks(rootDir); err == nil {
		realWsDir = filepath.Join(resolvedRoot, "workspaces", wsID.String())
	}

	reposFd, err := openAnchoredReadDir(rootDir, []string{"workspaces", wsID.String(), "repositories"}, "repositories de "+wsID.String())
	if errors.Is(err, fs.ErrNotExist) {
		return WorkspaceReposFormat{}, nil
	}
	if err != nil {
		return WorkspaceReposFormat{}, err
	}
	reposFile := os.NewFile(uintptr(reposFd), filepath.Join(wsDir, "repositories"))
	defer reposFile.Close()

	entries, err := reposFile.ReadDir(-1)
	if err != nil {
		return WorkspaceReposFormat{}, fmt.Errorf("no se pudo listar repositories de %s: %w", wsID, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)

	laneBases := uniqueCleanPaths(
		filepath.Join(wsDir, "lanes"),
		filepath.Join(realWsDir, "lanes"),
		ContainerLanesDir,
	)

	var out WorkspaceReposFormat
	for _, repoName := range names {
		repoFd, err := openDirAt(reposFd, repoName, "el repositorio "+repoName)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrCheckoutNotDir) {
			continue
		}
		if err != nil {
			return WorkspaceReposFormat{}, err
		}
		usesRel, hasLane, err := inspectRepoFormatAt(repoFd, wsDir, repoName, laneBases)
		syscall.Close(repoFd)
		if err != nil {
			return WorkspaceReposFormat{}, err
		}
		if usesRel {
			out.UsesRelativeWorktrees = true
			out.RelativeRepos = append(out.RelativeRepos, repoName)
		}
		if hasLane {
			out.HasRegisteredLanes = true
			out.LaneRepos = append(out.LaneRepos, repoName)
		}
	}
	return out, nil
}

// openAnchoredReadDir abre la última carpeta de parts con O_RDONLY|O_DIRECTORY
// sin seguir enlaces simbólicos en ningún componente bajo root.
func openAnchoredReadDir(root string, parts []string, what string) (int, error) {
	if len(parts) == 0 {
		return -1, fmt.Errorf("ruta anclada vacía para %s", what)
	}
	parentFd, err := openAnchored(root, parts[:len(parts)-1], what, nil)
	if err != nil {
		return -1, err
	}
	defer syscall.Close(parentFd)
	last := parts[len(parts)-1]
	fd, err := syscall.Openat(parentFd, last, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err == nil {
		return fd, nil
	}
	switch {
	case errors.Is(err, syscall.ENOENT):
		return -1, fmt.Errorf("%s no existe: %w", what, fs.ErrNotExist)
	case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENOTDIR) && isSymlinkAt(parentFd, last):
		return -1, fmt.Errorf("%s %w", what, ErrCheckoutSymlink)
	case errors.Is(err, syscall.ENOTDIR):
		return -1, fmt.Errorf("%s %w", what, ErrCheckoutNotDir)
	}
	return -1, fmt.Errorf("no se pudo abrir %s: %w", what, err)
}

func inspectRepoFormatAt(repoFd int, wsDir, repoName string, laneBases []string) (usesRel, hasLane bool, err error) {
	gitFd, err := openDirAt(repoFd, ".git", filepath.Join(repoName, ".git"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrCheckoutNotDir) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	defer syscall.Close(gitFd)

	cfgData, err := readRegularAt(gitFd, "config", filepath.Join(repoName, ".git", "config"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, false, err
	}
	if err == nil && gitConfigUsesRelativeWorktrees(cfgData) {
		usesRel = true
	}

	wtFd, err := syscall.Openat(gitFd, "worktrees", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, syscall.ENOENT):
			return usesRel, false, nil
		case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENOTDIR) && isSymlinkAt(gitFd, "worktrees"):
			return false, false, fmt.Errorf("%s %w", filepath.Join(repoName, ".git", "worktrees"), ErrCheckoutSymlink)
		case errors.Is(err, syscall.ENOTDIR):
			return false, false, fmt.Errorf("%s %w", filepath.Join(repoName, ".git", "worktrees"), ErrCheckoutNotDir)
		default:
			return false, false, fmt.Errorf("no se pudo abrir %s: %w", filepath.Join(repoName, ".git", "worktrees"), err)
		}
	}
	wtDirFile := os.NewFile(uintptr(wtFd), filepath.Join(repoName, ".git", "worktrees"))
	defer wtDirFile.Close()

	wtEntries, err := wtDirFile.ReadDir(-1)
	if err != nil {
		return false, false, fmt.Errorf("no se pudo listar %s: %w", filepath.Join(repoName, ".git", "worktrees"), err)
	}
	for _, entry := range wtEntries {
		name := entry.Name()
		entryFd, err := openDirAt(wtFd, name, filepath.Join(repoName, ".git", "worktrees", name))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrCheckoutNotDir) {
			continue
		}
		if err != nil {
			return false, false, err
		}
		gitdirData, readErr := readRegularAt(entryFd, "gitdir", filepath.Join(repoName, ".git", "worktrees", name, "gitdir"))
		syscall.Close(entryFd)
		if errors.Is(readErr, fs.ErrNotExist) {
			continue
		}
		if readErr != nil {
			return false, false, readErr
		}
		target := strings.TrimRight(string(gitdirData), "\r\n")
		if target == "" {
			continue
		}
		entryDir := filepath.Join(wsDir, "repositories", repoName, ".git", "worktrees", name)
		resolved := target
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(entryDir, resolved)
		}
		resolved = filepath.Clean(resolved)
		if filepath.Base(resolved) == ".git" {
			resolved = filepath.Dir(resolved)
		}
		if isPathStrictlyInsideAny(resolved, laneBases) {
			hasLane = true
			break
		}
	}
	return usesRel, hasLane, nil
}

// maxGitMetaFile es el tamaño máximo que se lee de `.git/config` y de un
// `gitdir` de `.git/worktrees/`, que el contenedor puede escribir (ADR-0021).
const maxGitMetaFile = 1 << 20

func readRegularAt(dirfd int, name, what string) ([]byte, error) {
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, syscall.ENOENT):
			return nil, fmt.Errorf("%s no existe: %w", what, fs.ErrNotExist)
		case errors.Is(err, syscall.ELOOP):
			return nil, fmt.Errorf("%s %w", what, ErrCheckoutSymlink)
		}
		return nil, fmt.Errorf("no se pudo leer %s: %w", what, err)
	}
	f := os.NewFile(uintptr(fd), what)
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s %w", what, ErrCheckoutNotRegular)
	}
	return readAllCapped(f, maxGitMetaFile, what)
}

func uniqueCleanPaths(paths ...string) []string {
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if !slices.Contains(out, clean) {
			out = append(out, clean)
		}
	}
	return out
}

func isPathStrictlyInsideAny(target string, bases []string) bool {
	for _, base := range bases {
		rel, err := filepath.Rel(base, target)
		if err != nil {
			continue
		}
		if rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// gitConfigUsesRelativeWorktrees lee el formato de `.git/config` e informa si
// `extensions.relativeWorktrees` queda habilitada.
func gitConfigUsesRelativeWorktrees(data []byte) bool {
	lines := joinGitConfigLines(string(data))
	inExtensions := false
	enabled := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			end := strings.IndexByte(line, ']')
			if end < 0 {
				continue
			}
			header := strings.TrimSpace(line[1:end])
			// Solo [extensions] sin subsección.
			inExtensions = strings.EqualFold(header, "extensions")
			rest := strings.TrimSpace(line[end+1:])
			if rest == "" || rest[0] == '#' || rest[0] == ';' {
				continue
			}
			line = rest
		}
		if !inExtensions {
			continue
		}
		key, val, hasVal := parseGitConfigKV(line)
		if strings.EqualFold(key, "relativeworktrees") {
			if !hasVal {
				enabled = true
			} else if b, ok := parseGitBool(val); ok {
				enabled = b
			}
		}
	}
	return enabled
}

func joinGitConfigLines(s string) []string {
	rawLines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var out []string
	var cur strings.Builder
	for _, line := range rawLines {
		if strings.HasSuffix(line, `\`) && !hasEvenTrailingBackslashes(line) {
			cur.WriteString(line[:len(line)-1])
			continue
		}
		cur.WriteString(line)
		out = append(out, cur.String())
		cur.Reset()
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func hasEvenTrailingBackslashes(s string) bool {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 0
}

func parseGitConfigKV(line string) (key, val string, hasVal bool) {
	eq := strings.IndexByte(line, '=')
	if eq < 0 {
		// Sin '=': eliminar comentarios al final.
		for i := 0; i < len(line); i++ {
			if line[i] == '#' || line[i] == ';' {
				line = line[:i]
				break
			}
		}
		return strings.TrimSpace(line), "", false
	}
	key = strings.TrimSpace(line[:eq])
	rest := line[eq+1:]
	var b strings.Builder
	inQuote := false
	escaped := false
	for i := 0; i < len(rest); i++ {
		ch := rest[i]
		if escaped {
			switch ch {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			default:
				b.WriteByte(ch)
			}
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '#' || ch == ';') {
			break
		}
		b.WriteByte(ch)
	}
	return key, strings.TrimSpace(b.String()), true
}

func parseGitBool(val string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "yes", "on", "1":
		return true, true
	case "false", "no", "off", "0", "":
		return false, true
	default:
		return false, false
	}
}
