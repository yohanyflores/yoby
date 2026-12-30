package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// testTargetFileRunner envuelve targetRunner solo en pruebas unitarias de
// `internal/sys/git` para ejercitar las operaciones de RepoFileRunner sin
// exponer RepoFileRunner en el ejecutor del target de producción (B1-M6).
type testTargetFileRunner struct {
	targetRunner
}

var (
	testTargetPinsMu   sync.Mutex
	testTargetPinsNext uint64
	testTargetPins     = make(map[uint64]*PinnedWorktree)
)

func (testTargetFileRunner) PinWorktreeIdentity(ctx context.Context, repoDir, worktreeDir string) (uint64, error) {
	if !isTargetExecutionAllowed(ctx) {
		return 0, ErrTargetNotAllowed
	}
	pin, err := PinWorktreeIdentityLocal(repoDir, worktreeDir)
	if err != nil {
		return 0, err
	}
	testTargetPinsMu.Lock()
	testTargetPinsNext++
	id := testTargetPinsNext
	testTargetPins[id] = pin
	testTargetPinsMu.Unlock()
	return id, nil
}

func (testTargetFileRunner) ReleaseWorktreePin(ctx context.Context, handle uint64) error {
	if !isTargetExecutionAllowed(ctx) {
		return ErrTargetNotAllowed
	}
	testTargetPinsMu.Lock()
	pin, ok := testTargetPins[handle]
	if ok {
		delete(testTargetPins, handle)
	}
	testTargetPinsMu.Unlock()
	if !ok {
		return nil
	}
	return pin.Release()
}

func (testTargetFileRunner) UndoWorktreeAdd(ctx context.Context, opts UndoWorktreeAddOptions) error {
	if !isTargetExecutionAllowed(ctx) {
		return ErrTargetNotAllowed
	}
	testTargetPinsMu.Lock()
	pin, ok := testTargetPins[opts.PinHandle]
	testTargetPinsMu.Unlock()
	if !ok {
		return fmt.Errorf("handle de worktree desconocido (%d); se conserva %s y la rama %s", opts.PinHandle, opts.WorktreeDir, opts.Branch)
	}
	return UndoWorktreeAddLocal(ctx, opts, pin)
}

func (testTargetFileRunner) WorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return false, ErrTargetNotAllowed
	}
	return WorktreeCheckoutMissingLocal(ctx, repoDir, worktreeDir)
}

func (testTargetFileRunner) PathExistsLstat(ctx context.Context, path string) (bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return false, ErrTargetNotAllowed
	}
	return PathExistsLstatLocal(path)
}

func (testTargetFileRunner) DirHasEntries(ctx context.Context, path string) (bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return false, ErrTargetNotAllowed
	}
	return DirHasEntriesLocal(path)
}

func (testTargetFileRunner) UnreadablePath(ctx context.Context, paths []string) (string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", ErrTargetNotAllowed
	}
	return UnreadablePathLocal(paths), nil
}

func (testTargetFileRunner) CheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}
	return CheckTargetCollisionsLocal(ctx, repoDir, targetOID, treeOID)
}

func (testTargetFileRunner) DetectInProgressOps(ctx context.Context, gitDir string) ([]string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}
	return DetectInProgressOpsLocal(gitDir), nil
}

func (testTargetFileRunner) ReadIndexHash(ctx context.Context, repoDir string) (string, bool, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", false, ErrTargetNotAllowed
	}
	return ReadIndexHashLocal(ctx, repoDir)
}

func (testTargetFileRunner) WriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", ErrTargetNotAllowed
	}
	return WriteIndexTreeLocal(ctx, repoDir)
}

func (testTargetFileRunner) AllowedGitDirs(ctx context.Context, repoDir string) ([]string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return nil, ErrTargetNotAllowed
	}
	return AllowedGitDirsLocal(ctx, repoDir)
}

func (testTargetFileRunner) StatCheckoutPair(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", "", ErrTargetNotAllowed
	}
	return StatCheckoutPairLocal(repoDir, wantRepoID, wantGitDirID)
}

func (testTargetFileRunner) VerifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	if !isTargetExecutionAllowed(ctx) {
		return "", "", ErrTargetNotAllowed
	}
	return VerifyRepoCheckoutIdentityLocal(ctx, repoDir, wantRepoID, wantGitDirID)
}

func testTargetCtx() context.Context {
	return WithRunner(AllowTargetExecution(context.Background()), testTargetFileRunner{})
}

func isolateGitConfig(t *testing.T, withIdentity bool) {
	t.Helper()

	cfgDir := t.TempDir()
	globalCfg := filepath.Join(cfgDir, "gitconfig")
	content := "[init]\n\tdefaultBranch = main\n"
	if withIdentity {
		content += "[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	}
	if err := os.WriteFile(globalCfg, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile gitconfig: %v", err)
	}

	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", cfgDir)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	for _, k := range []string{
		"GIT_AUTHOR_NAME",
		"GIT_AUTHOR_EMAIL",
		"GIT_COMMITTER_NAME",
		"GIT_COMMITTER_EMAIL",
		"EMAIL",
	} {
		unsetEnv(t, k)
	}
}

// unsetEnv elimina la variable en lugar de fijarla a "": en git,
// GIT_AUTHOR_NAME="" pisa user.name de gitconfig y falla con "empty ident name".
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("Unsetenv(%s): %v", key, err)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, prev)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v falló: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestInitAndCommitFiles(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repo := filepath.Join(t.TempDir(), "catalog")
	if err := Init(ctx, repo); err != nil {
		t.Fatalf("Init falló: %v", err)
	}

	yobyFile := filepath.Join(repo, "yoby.toml")
	if err := os.WriteFile(yobyFile, []byte("format = 1\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := CommitFiles(ctx, repo, []string{"yoby.toml"}, "chore: inicializar catálogo"); err != nil {
		t.Fatalf("CommitFiles inicial falló: %v", err)
	}

	if count := gitOutput(t, repo, "rev-list", "--count", "HEAD"); count != "1" {
		t.Fatalf("cantidad de commits = %s, esperaba 1", count)
	}
	if msg := gitOutput(t, repo, "log", "-1", "--pretty=%s"); msg != "chore: inicializar catálogo" {
		t.Errorf("mensaje = %q, esperaba %q", msg, "chore: inicializar catálogo")
	}
}

func TestCommitFilesOnlyLeavesUserChangesUntouched(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repo := filepath.Join(t.TempDir(), "catalog")
	if err := Init(ctx, repo); err != nil {
		t.Fatalf("Init falló: %v", err)
	}

	// Commit base con un archivo del usuario.
	if err := os.WriteFile(filepath.Join(repo, "yoby.toml"), []byte("format = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "user.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitFiles(ctx, repo, []string{"yoby.toml", "user.txt"}, "base"); err != nil {
		t.Fatalf("commit base falló: %v", err)
	}

	// El usuario modifica un archivo en el working tree y deja otro en stage.
	if err := os.WriteFile(filepath.Join(repo, "user.txt"), []byte("v2 sin stage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "staged.txt"), []byte("cambio del usuario en stage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOutput(t, repo, "add", "staged.txt")

	// Yoby escribe y commitea solo su propio archivo.
	if err := os.WriteFile(filepath.Join(repo, "managed.toml"), []byte("ok = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitFiles(ctx, repo, []string{"managed.toml"}, "feat: cambio de yoby"); err != nil {
		t.Fatalf("CommitFiles falló: %v", err)
	}

	// El último commit debe incluir solo managed.toml.
	committed := gitOutput(t, repo, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD")
	if committed != "managed.toml" {
		t.Errorf("archivos en el commit = %q, esperaba solo %q", committed, "managed.toml")
	}

	// Los cambios del usuario (en stage y sin stage) siguen pendientes.
	status := gitOutput(t, repo, "status", "--porcelain")
	if !strings.Contains(status, "A  staged.txt") {
		t.Errorf("staged.txt debería seguir en stage, status:\n%s", status)
	}
	if !strings.Contains(status, " M user.txt") {
		t.Errorf("user.txt debería seguir modificado sin stage, status:\n%s", status)
	}
}

func TestClone(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	src := filepath.Join(t.TempDir(), "src")
	if err := Init(ctx, src); err != nil {
		t.Fatalf("Init src falló: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "yoby.toml"), []byte("format = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitFiles(ctx, src, []string{"yoby.toml"}, "inicial"); err != nil {
		t.Fatalf("CommitFiles src falló: %v", err)
	}

	dst := filepath.Join(t.TempDir(), "dst")
	if err := Clone(ctx, src, dst); err != nil {
		t.Fatalf("Clone falló: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dst, "yoby.toml"))
	if err != nil {
		t.Fatalf("ReadFile en destino clonado: %v", err)
	}
	if string(data) != "format = 1\n" {
		t.Errorf("contenido clonado = %q, esperaba %q", string(data), "format = 1\n")
	}
}

func TestCommitMissingIdentityGivesFriendlyError(t *testing.T) {
	cases := []struct {
		name      string
		extraCfg  string
		wantError bool
	}{
		{name: "sin user.name ni user.email", extraCfg: "", wantError: true},
		{name: "solo user.name sin user.email", extraCfg: "[user]\n\tname = Solo Nombre\n", wantError: true},
		{name: "solo user.email sin user.name", extraCfg: "[user]\n\temail = solo@example.com\n", wantError: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateGitConfig(t, false)
			if tc.extraCfg != "" {
				cfgPath := os.Getenv("GIT_CONFIG_GLOBAL")
				f, err := os.OpenFile(cfgPath, os.O_APPEND|os.O_WRONLY, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = f.WriteString(tc.extraCfg)
				_ = f.Close()
			}

			ctx := testTargetCtx()
			repo := filepath.Join(t.TempDir(), "catalog")
			if err := Init(ctx, repo); err != nil {
				t.Fatalf("Init falló: %v", err)
			}
			if err := os.WriteFile(filepath.Join(repo, "yoby.toml"), []byte("format = 1\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			err := CommitFiles(ctx, repo, []string{"yoby.toml"}, "inicial")
			if err == nil {
				t.Fatal("esperaba error por identidad git faltante")
			}
			if !errors.Is(err, ErrMissingIdentity) {
				t.Fatalf("esperaba ErrMissingIdentity, obtuvo: %v", err)
			}

			msg := err.Error()
			if !strings.Contains(msg, "git config --global user.name") || !strings.Contains(msg, "git config --global user.email") {
				t.Errorf("el error debe explicar cómo configurar user.name y user.email, obtuvo:\n%s", msg)
			}
			for _, rawGit := range []string{"Author identity unknown", "Please tell me who you are", "fatal:", "exit status"} {
				if strings.Contains(msg, rawGit) {
					t.Errorf("el error no debe mostrar el mensaje crudo de git (%q), obtuvo:\n%s", rawGit, msg)
				}
			}
		})
	}
}

func TestRedactCredentials(t *testing.T) {
	cases := map[string]string{
		"https://usuario:token@host/repo.git":                "https://host/repo.git",
		"https://solo-token@host/repo.git":                   "https://host/repo.git",
		"ssh://git:clave@host:22/repo.git":                   "ssh://host:22/repo.git",
		"https://u:p@ss@host/repo.git":                       "https://host/repo.git",
		"https://host/repo.git":                              "https://host/repo.git",
		"git@github.com:org/repo.git":                        "git@github.com:org/repo.git",
		"/ruta/local/con@arroba":                             "/ruta/local/con@arroba",
		"fatal: no se pudo acceder a 'https://u:t@h/r.git/'": "fatal: no se pudo acceder a 'https://h/r.git/'",
		"https://host/ruta/con@arroba":                       "https://host/ruta/con@arroba",
		// Valores de la consulta: se conservan las claves y se quitan los valores.
		"https://host/repo.git?access_token=tok":                        "https://host/repo.git?access_token=",
		"https://host/repo.git?a=1&private_token=tok;b=2":               "https://host/repo.git?a=&private_token=&b=",
		"https://host/repo.git?tok":                                     "https://host/repo.git?",
		"https://u:p@host/repo.git?access_token=tok#ref":                "https://host/repo.git?access_token=#ref",
		"https://host?access_token=tok":                                 "https://host?access_token=",
		"fatal: no se pudo acceder a 'https://h/r.git?access_token=t/'": "fatal: no se pudo acceder a 'https://h/r.git?access_token='",
		"\"https://h/r.git?t=a\" y https://h/s.git?t=b":                 "\"https://h/r.git?t=\" y https://h/s.git?t=",
		"/ruta/local?con=consulta":                                      "/ruta/local?con=consulta",
	}
	for in, want := range cases {
		if got := RedactCredentials(in); got != want {
			t.Errorf("RedactCredentials(%q) = %q, esperaba %q", in, got, want)
		}
	}
}

func TestCloneErrorDoesNotLeakCredentials(t *testing.T) {
	isolateGitConfig(t, true)

	// Puerto 9 (discard) cerrado: el clonado falla sin salir a la red.
	err := Clone(testTargetCtx(), "https://usuario:s3cr3t-token@127.0.0.1:9/repo.git", filepath.Join(t.TempDir(), "dst"))
	if err == nil {
		t.Fatal("esperaba error al clonar de un puerto cerrado")
	}
	for _, secret := range []string{"s3cr3t-token", "usuario"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("el error filtra %q: %v", secret, err)
		}
	}
}

func TestCloneErrorDoesNotLeakQueryToken(t *testing.T) {
	isolateGitConfig(t, true)

	// Puerto 9 (discard) cerrado: el clonado falla sin salir a la red.
	err := Clone(testTargetCtx(), "https://127.0.0.1:9/repo.git?access_token=s3cr3t-token", filepath.Join(t.TempDir(), "dst"))
	if err == nil {
		t.Fatal("esperaba error al clonar de un puerto cerrado")
	}
	if strings.Contains(err.Error(), "s3cr3t-token") {
		t.Errorf("el error filtra el token de la consulta: %v", err)
	}
}

// CommitFiles y el índice: borrados, archivos que git no conocía, nada que
// registrar y el índice intacto si un hook rechaza el commit.
func TestCommitFilesIndex(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()
	newRepo := func(t *testing.T) string {
		t.Helper()
		repo := filepath.Join(t.TempDir(), "catalog")
		if err := Init(ctx, repo); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "base.lock"), []byte("v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := CommitFiles(ctx, repo, []string{"base.lock"}, "chore: base"); err != nil {
			t.Fatal(err)
		}
		return repo
	}
	git := func(t *testing.T, repo string, args ...string) string {
		t.Helper()
		out, err := runGit(ctx, repo, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}

	t.Run("borrado de un archivo de HEAD: commit con el borrado", func(t *testing.T) {
		repo := newRepo(t)
		if err := os.Remove(filepath.Join(repo, "base.lock")); err != nil {
			t.Fatal(err)
		}
		if err := CommitFiles(ctx, repo, []string{"base.lock"}, "chore: borrar"); err != nil {
			t.Fatal(err)
		}
		if got := git(t, repo, "show", "--name-status", "--format=", "HEAD"); got != "D\tbase.lock" {
			t.Errorf("commit = %q", got)
		}
	})

	t.Run("borrado de un archivo solo preparado: lo quita del índice sin commit", func(t *testing.T) {
		repo := newRepo(t)
		head := git(t, repo, "rev-parse", "HEAD")
		if err := os.WriteFile(filepath.Join(repo, "nuevo.lock"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "--", "nuevo.lock")
		if err := os.Remove(filepath.Join(repo, "nuevo.lock")); err != nil {
			t.Fatal(err)
		}
		if err := CommitFiles(ctx, repo, []string{"nuevo.lock"}, "chore: borrar"); err != nil {
			t.Fatal(err)
		}
		if git(t, repo, "rev-parse", "HEAD") != head {
			t.Error("no debía haber commit nuevo")
		}
		if got := git(t, repo, "status", "--porcelain"); got != "" {
			t.Errorf("no debía quedar el alta preparada: %q", got)
		}
	})

	t.Run("archivo que git no conocía y no existe: sin error ni commit", func(t *testing.T) {
		repo := newRepo(t)
		head := git(t, repo, "rev-parse", "HEAD")
		if err := CommitFiles(ctx, repo, []string{"nada.lock"}, "chore: borrar"); err != nil {
			t.Fatal(err)
		}
		if git(t, repo, "rev-parse", "HEAD") != head {
			t.Error("no debía haber commit nuevo")
		}
	})

	t.Run("sin diferencias con HEAD: sin commit", func(t *testing.T) {
		repo := newRepo(t)
		head := git(t, repo, "rev-parse", "HEAD")
		if err := CommitFiles(ctx, repo, []string{"base.lock"}, "chore: igual"); err != nil {
			t.Fatal(err)
		}
		if git(t, repo, "rev-parse", "HEAD") != head {
			t.Error("no debía haber commit nuevo")
		}
	})

	t.Run("un hook rechaza el commit: el índice conserva la versión preparada", func(t *testing.T) {
		repo := newRepo(t)
		if err := os.WriteFile(filepath.Join(repo, "base.lock"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "--", "base.lock")
		if err := os.Remove(filepath.Join(repo, "base.lock")); err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		indexBefore := git(t, repo, "ls-files", "-s", "--", "base.lock")
		if err := CommitFiles(ctx, repo, []string{"base.lock"}, "chore: borrar"); err == nil {
			t.Fatal("el hook debía rechazar el commit")
		}
		if got := git(t, repo, "ls-files", "-s", "--", "base.lock"); got != indexBefore {
			t.Errorf("índice: antes %q, después %q", indexBefore, got)
		}
	})

	t.Run("un hook rechaza el alta de un archivo nuevo: no queda preparado", func(t *testing.T) {
		repo := newRepo(t)
		if err := os.WriteFile(filepath.Join(repo, "nuevo.lock"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := CommitFiles(ctx, repo, []string{"nuevo.lock"}, "chore: agregar"); err == nil {
			t.Fatal("el hook debía rechazar el commit")
		}
		if got := git(t, repo, "status", "--porcelain"); got != "?? nuevo.lock" {
			t.Errorf("estado = %q", got)
		}
	})

	t.Run("archivo en una subcarpeta: el índice vuelve con su ruta completa", func(t *testing.T) {
		repo := newRepo(t)
		sub := filepath.Join(repo, "projects", "api")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "mise.lock"), []byte("v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := CommitFiles(ctx, repo, []string{"projects/api/mise.lock"}, "chore: agregar"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "mise.lock"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "--", "projects/api/mise.lock")
		if err := os.WriteFile(filepath.Join(sub, "mise.lock"), []byte("v3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		indexBefore := git(t, repo, "ls-files", "-s")
		if err := CommitFiles(ctx, repo, []string{"projects/api/mise.lock"}, "chore: actualizar"); err == nil {
			t.Fatal("el hook debía rechazar el commit")
		}
		if got := git(t, repo, "ls-files", "-s"); got != indexBefore {
			t.Errorf("índice:\nantes   %q\ndespués %q", indexBefore, got)
		}
	})
}

// requireHostGitRelativeWorktrees salta el test si el Git del entorno, que
// hace de relevo en el proceso, no admite worktrees relativos (>= 2.48).
func requireHostGitRelativeWorktrees(t *testing.T) {
	t.Helper()
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		t.Skipf("git no disponible en el entorno: %v", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 3 {
		t.Skipf("salida de git --version inesperada: %q", string(out))
	}
	parts := strings.Split(fields[2], ".")
	if len(parts) < 2 {
		t.Skipf("versión de git inesperada: %q", fields[2])
	}
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	if major < 2 || (major == 2 && minor < 48) {
		t.Skipf("Git del entorno (%s) no admite worktrees relativos", fields[2])
	}
}

func TestWorktreeObservationAndOperations(t *testing.T) {
	requireHostGitRelativeWorktrees(t)
	ctx := testTargetCtx()

	run := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.test",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.test",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v falló: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	base := t.TempDir()
	// Ruta con espacios para comprobar parsing con -z.
	repo := filepath.Join(base, "repo con espacio")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-m", "c1")
	c1 := run(t, repo, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "commit", "-am", "c2")
	c2 := run(t, repo, "rev-parse", "HEAD")

	// ResolveCommit con revisión válida y con guion inicial.
	if got, err := ResolveCommit(ctx, repo, "HEAD~1"); err != nil || got != c1 {
		t.Fatalf("ResolveCommit(HEAD~1) = %q, %v; esperaba %q", got, err, c1)
	}
	if _, err := ResolveCommit(ctx, repo, "-flag-invalido"); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatalf("ResolveCommit con guion inicial = %v, esperaba ErrRevisionNotFound", err)
	}

	// Alta de worktree relativo con espacio en ruta, sin seguimiento remoto.
	wt1 := filepath.Join(base, "lanes con espacio", "fix-uno", "api")
	if err := os.MkdirAll(filepath.Dir(wt1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WorktreeAdd(ctx, WorktreeAddOptions{
		RepoDir:      repo,
		WorktreeDir:  wt1,
		Branch:       "lane/fix-uno",
		CreateBranch: true,
		StartCommit:  c2,
	}); err != nil {
		t.Fatalf("WorktreeAdd falló: %v", err)
	}
	gitPtr, err := os.ReadFile(filepath.Join(wt1, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(gitPtr), "gitdir: ../") {
		t.Errorf("esperaba puntero gitdir relativo, obtuvo %q", string(gitPtr))
	}
	if got := run(t, repo, "config", "--get", "worktree.useRelativePaths"); got != "true" {
		t.Errorf("worktree.useRelativePaths = %q", got)
	}
	if cmd := exec.Command("git", "-C", repo, "config", "--get", "branch.lane/fix-uno.remote"); cmd.Run() == nil {
		t.Error("la rama de la lane no debe configurar seguimiento remoto")
	}

	// LookupRef exacto: refs/heads/lane/fix-uno existe, refs/heads/lane no.
	if oid, ok, err := LookupRef(ctx, repo, "refs/heads/lane/fix-uno"); err != nil || !ok || oid != c2 {
		t.Fatalf("LookupRef(lane/fix-uno) = %q, %v, %v", oid, ok, err)
	}
	if _, ok, err := LookupRef(ctx, repo, "refs/heads/lane"); err != nil || ok {
		t.Fatalf("LookupRef(refs/heads/lane) = %v, %v; esperaba ausente", ok, err)
	}

	// Worktrees extra: detached, locked, prunable y externo.
	wtDetached := filepath.Join(base, "wt detached")
	run(t, repo, "worktree", "add", "--detach", wtDetached, c1)
	wtLocked := filepath.Join(base, "wt locked")
	run(t, repo, "worktree", "add", "--lock", "--reason", "en uso externo", "-b", "ext-lock", wtLocked, c2)
	wtPrunable := filepath.Join(base, "wt prunable")
	run(t, repo, "worktree", "add", "-b", "ext-prune", wtPrunable, c2)
	if err := os.RemoveAll(wtPrunable); err != nil {
		t.Fatal(err)
	}

	entries, err := ListWorktrees(ctx, repo)
	if err != nil {
		t.Fatalf("ListWorktrees falló: %v", err)
	}
	byPath := map[string]WorktreeEntry{}
	for _, e := range entries {
		byPath[filepath.Clean(e.Path)] = e
	}
	if e := byPath[filepath.Clean(wt1)]; e.Branch != "refs/heads/lane/fix-uno" || e.Detached || e.Locked || e.Prunable {
		t.Errorf("entrada wt1 inesperada: %+v", e)
	}
	if e := byPath[filepath.Clean(wtDetached)]; !e.Detached || e.Branch != "" || e.HEAD != c1 {
		t.Errorf("entrada detached inesperada: %+v", e)
	}
	if e := byPath[filepath.Clean(wtLocked)]; !e.Locked || e.LockedReason != "en uso externo" {
		t.Errorf("entrada locked inesperada: %+v", e)
	}
	if e := byPath[filepath.Clean(wtPrunable)]; !e.Prunable {
		t.Errorf("entrada prunable inesperada: %+v", e)
	}

	// InspectWorktreeStatus: limpio, ignorado oculto por config, marca de índice y bisect limpio.
	st, err := InspectWorktreeStatus(ctx, wt1)
	if err != nil || !st.Clean() {
		t.Fatalf("esperaba wt1 limpio, obtuvo %+v, %v", st, err)
	}

	// Configurar status.showUntrackedFiles=no y crear archivo sin rastrear + ignorado.
	run(t, wt1, "config", "status.showUntrackedFiles", "no")
	if err := os.WriteFile(filepath.Join(wt1, "nuevo.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt1, "cache.ignored"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = InspectWorktreeStatus(ctx, wt1)
	if err != nil {
		t.Fatal(err)
	}
	if st.Clean() || len(st.DirtyFiles) == 0 || len(st.IgnoredFiles) == 0 {
		t.Fatalf("debía detectar sin rastrear e ignorados con showUntrackedFiles=no: %+v", st)
	}
	_ = os.Remove(filepath.Join(wt1, "nuevo.txt"))
	_ = os.Remove(filepath.Join(wt1, "cache.ignored"))

	// Marca de índice assume-unchanged.
	run(t, wt1, "update-index", "--assume-unchanged", "a.txt")
	st, err = InspectWorktreeStatus(ctx, wt1)
	if err != nil || st.Clean() || len(st.IndexFlagFiles) != 1 || st.IndexFlagFiles[0] != "a.txt" {
		t.Fatalf("debía detectar assume-unchanged: %+v, %v", st, err)
	}
	run(t, wt1, "update-index", "--no-assume-unchanged", "a.txt")

	// Operación Git en curso (bisect con árbol limpio).
	run(t, wt1, "bisect", "start", c2, c1)
	st, err = InspectWorktreeStatus(ctx, wt1)
	if err != nil || st.Clean() || len(st.InProgressOps) == 0 || st.InProgressOps[0] != "bisect" {
		t.Fatalf("debía detectar bisect en curso: %+v, %v", st, err)
	}
	run(t, wt1, "bisect", "reset")

	// Operación Git en curso: cherry-pick --no-commit interrumpido con sequencer/todo
	// sin CHERRY_PICK_HEAD y con el árbol limpio (R2).
	run(t, wt1, "checkout", "-b", "cp-src", c1)
	if err := os.WriteFile(filepath.Join(wt1, "a.txt"), []byte("conflict-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, wt1, "commit", "-am", "cp1")
	cp1 := run(t, wt1, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(wt1, "b.txt"), []byte("cp2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, wt1, "add", "b.txt")
	run(t, wt1, "commit", "-m", "cp2")
	cp2 := run(t, wt1, "rev-parse", "HEAD")
	run(t, wt1, "checkout", "lane/fix-uno")
	// cherry-pick --no-commit de dos commits donde cp1 entra en conflicto con c2:
	// Git crea sequencer/todo sin CHERRY_PICK_HEAD.
	if _, err := runGit(ctx, wt1, "cherry-pick", "--no-commit", cp1, cp2); err == nil {
		t.Fatal("esperaba conflicto en cherry-pick --no-commit")
	}
	// Limpiar el árbol e índice sin abortar el sequencer (estado limpio con sequencer/todo).
	run(t, wt1, "reset", "--hard", "HEAD")
	wtGitDir := run(t, wt1, "rev-parse", "--git-dir")
	if !filepath.IsAbs(wtGitDir) {
		wtGitDir = filepath.Join(wt1, wtGitDir)
	}
	if _, err := os.Stat(filepath.Join(wtGitDir, "CHERRY_PICK_HEAD")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("esperaba ausencia de CHERRY_PICK_HEAD en cherry-pick --no-commit, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(wtGitDir, "sequencer", "todo")); err != nil {
		t.Fatalf("esperaba sequencer/todo tras cherry-pick --no-commit interrumpido: %v", err)
	}
	st, err = InspectWorktreeStatus(ctx, wt1)
	if err != nil || st.Clean() || len(st.DirtyFiles) != 0 || !slices.Contains(st.InProgressOps, "sequencer") {
		t.Fatalf("debía detectar sequencer en curso con árbol limpio: %+v, %v", st, err)
	}
	run(t, wt1, "cherry-pick", "--abort")
	run(t, repo, "branch", "-D", "cp-src")

	// Cambio de bit ejecutable bajo core.filemode=false (Codex M3): debe detectarse.
	run(t, wt1, "config", "core.filemode", "false")
	if err := os.Chmod(filepath.Join(wt1, "a.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, err = InspectWorktreeStatus(ctx, wt1)
	if err != nil || st.Clean() || len(st.DirtyFiles) == 0 {
		t.Fatalf("debía detectar cambio de bit ejecutable bajo core.filemode=false: %+v, %v", st, err)
	}
	if err := os.Chmod(filepath.Join(wt1, "a.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, wt1, "config", "--unset", "core.filemode")

	// Cambio de symlink a archivo regular bajo core.symlinks=false (Alta Pi): debe detectarse.
	if err := os.Symlink("a.txt", filepath.Join(wt1, "link.txt")); err != nil {
		t.Fatal(err)
	}
	run(t, wt1, "add", "link.txt")
	run(t, wt1, "commit", "-m", "add symlink")
	cLink := run(t, wt1, "rev-parse", "HEAD")
	if err := os.Remove(filepath.Join(wt1, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt1, "link.txt"), []byte("a.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, wt1, "config", "core.symlinks", "false")
	st, err = InspectWorktreeStatus(ctx, wt1)
	if err != nil || st.Clean() || len(st.DirtyFiles) == 0 {
		t.Fatalf("debía detectar reemplazo de symlink bajo core.symlinks=false: %+v, %v", st, err)
	}
	run(t, wt1, "config", "--unset", "core.symlinks")
	run(t, wt1, "reset", "--hard", c2)
	_ = cLink

	// Hooks del repositorio (post-checkout en .git/hooks y core.hooksPath propio) NO se ejecutan en el target (Codex A3).
	marker := filepath.Join(t.TempDir(), "hook-ran")
	customHooks := filepath.Join(t.TempDir(), "custom-hooks")
	if err := os.MkdirAll(customHooks, 0o755); err != nil {
		t.Fatal(err)
	}
	hookBody := "#!/bin/sh\necho RAN > '" + marker + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "post-checkout"), []byte(hookBody), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(customHooks, "post-checkout"), []byte(hookBody), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "config", "core.hooksPath", customHooks)
	wtNoHook := filepath.Join(base, "lanes", "no-hook", "api")
	if err := os.MkdirAll(filepath.Dir(wtNoHook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WorktreeAdd(ctx, WorktreeAddOptions{
		RepoDir:      repo,
		WorktreeDir:  wtNoHook,
		Branch:       "lane/no-hook",
		CreateBranch: true,
		StartCommit:  c2,
	}); err != nil {
		t.Fatalf("WorktreeAdd no debía ejecutar post-checkout del repositorio: %v", err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("el hook post-checkout del repositorio se ejecutó en el target: %v", err)
	}
	if err := WorktreeRemove(ctx, repo, wtNoHook); err != nil {
		t.Fatalf("WorktreeRemove(wtNoHook): %v", err)
	}
	if err := DeleteBranchIfAtOID(ctx, repo, "lane/no-hook", c2); err != nil {
		t.Fatalf("DeleteBranchIfAtOID(lane/no-hook): %v", err)
	}
	run(t, repo, "config", "--unset", "core.hooksPath")

	// Retiro limpio y DeleteBranchIfAtOID (falla si el OID no coincide, borra si coincide).
	if err := WorktreeRemove(ctx, repo, wt1); err != nil {
		t.Fatalf("WorktreeRemove falló: %v", err)
	}
	if err := DeleteBranchIfAtOID(ctx, repo, "lane/fix-uno", c1); err == nil {
		t.Fatal("DeleteBranchIfAtOID debía fallar con OID distinto")
	}
	if err := DeleteBranchIfAtOID(ctx, repo, "lane/fix-uno", c2); err != nil {
		t.Fatalf("DeleteBranchIfAtOID con OID correcto falló: %v", err)
	}
}

func TestOldGitDiagnosesIncompatibleRepoAndVersion(t *testing.T) {
	fakeBin := t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "git version 2.47.3"
  exit 0
fi
echo "fatal: unknown repository extensions found:" >&2
echo "	relativeworktrees" >&2
exit 128
`
	if err := os.WriteFile(filepath.Join(fakeBin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)
	ctx := testTargetCtx()

	if _, err := ListWorktrees(ctx, t.TempDir()); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("ListWorktrees con Git antiguo = %v, esperaba ErrIncompatible", err)
	}
	if _, err := ResolveCommit(ctx, t.TempDir(), "HEAD"); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("ResolveCommit con Git antiguo = %v, esperaba ErrIncompatible", err)
	}
}

// --- Tests de la tarea 1.2: lecturas del preflight, destino virtual y merge-tree ---

func laneGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return laneGitWithEnv(t, dir, nil, args...)
}

func laneGitWithEnv(t *testing.T, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=Tester",
		"GIT_AUTHOR_EMAIL=tester@example.test",
		"GIT_COMMITTER_NAME=Tester",
		"GIT_COMMITTER_EMAIL=tester@example.test",
	)
	env = append(env, extraEnv...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v falló en %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initLaneTestRepo(t *testing.T, branch string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	laneGit(t, repo, "init", "-b", branch)
	return repo
}

func writeRepoFiles(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func commitFilesMap(t *testing.T, repo string, files map[string]string, msg string) string {
	t.Helper()
	writeRepoFiles(t, repo, files)
	laneGit(t, repo, "add", "-A")
	laneGit(t, repo, "commit", "--allow-empty", "-m", msg)
	return laneGit(t, repo, "rev-parse", "HEAD")
}

func treeFileContent(t *testing.T, repo, treeOID, path string) string {
	t.Helper()
	return laneGit(t, repo, "show", fmt.Sprintf("%s:%s", treeOID, path))
}

func treeHasPath(t *testing.T, repo, treeOID, path string) bool {
	t.Helper()
	cmd := exec.Command("git", "cat-file", "-e", fmt.Sprintf("%s:%s", treeOID, path))
	cmd.Dir = repo
	return cmd.Run() == nil
}

type repoSnapshot struct {
	refs      string
	headSym   string
	headOID   string
	index     string
	indexRaw  []byte
	configRaw []byte
	files     map[string][]byte
}

func captureRepoSnapshot(t *testing.T, repo string, watchFiles []string) repoSnapshot {
	t.Helper()
	cfgRaw, err := os.ReadFile(filepath.Join(repo, ".git", "config"))
	if err != nil {
		t.Fatalf("ReadFile .git/config: %v", err)
	}
	idxRaw, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("ReadFile .git/index: %v", err)
	}
	headSymCmd := exec.Command("git", "symbolic-ref", "-q", "HEAD")
	headSymCmd.Dir = repo
	headSymOut, _ := headSymCmd.CombinedOutput()
	files := make(map[string][]byte, len(watchFiles))
	for _, rel := range watchFiles {
		data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("ReadFile %s: %v", rel, err)
		}
		files[rel] = data
	}
	return repoSnapshot{
		refs:      laneGit(t, repo, "for-each-ref"),
		headSym:   strings.TrimSpace(string(headSymOut)),
		headOID:   laneGit(t, repo, "rev-parse", "HEAD"),
		index:     laneGit(t, repo, "ls-files", "-s"),
		indexRaw:  idxRaw,
		configRaw: cfgRaw,
		files:     files,
	}
}

func assertRepoSnapshotUnchanged(t *testing.T, repo string, before repoSnapshot, watchFiles []string) {
	t.Helper()
	after := captureRepoSnapshot(t, repo, watchFiles)
	if after.refs != before.refs {
		t.Errorf("las refs cambiaron:\nantes:\n%s\ndespués:\n%s", before.refs, after.refs)
	}
	if after.headSym != before.headSym || after.headOID != before.headOID {
		t.Errorf("HEAD cambió: antes (%q, %q), después (%q, %q)", before.headSym, before.headOID, after.headSym, after.headOID)
	}
	if after.index != before.index {
		t.Errorf("el índice cambió:\nantes:\n%s\ndespués:\n%s", before.index, after.index)
	}
	if !bytes.Equal(after.indexRaw, before.indexRaw) {
		t.Errorf("los bytes de .git/index cambiaron (%d -> %d bytes)", len(before.indexRaw), len(after.indexRaw))
	}
	if !bytes.Equal(after.configRaw, before.configRaw) {
		t.Errorf(".git/config cambió:\nantes:\n%s\ndespués:\n%s", before.configRaw, after.configRaw)
	}
	for _, rel := range watchFiles {
		if !bytes.Equal(after.files[rel], before.files[rel]) {
			t.Errorf("el archivo %q cambió: antes %q, después %q", rel, before.files[rel], after.files[rel])
		}
	}
}

func TestLanePreflightBaseReflogOriginHeadHomonymousTagAndRoot(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	repo := initLaneTestRepo(t, "develop")
	rootCommit := commitFilesMap(t, repo, map[string]string{"a.txt": "root\n"}, "commit raíz")
	c2 := commitFilesMap(t, repo, map[string]string{"a.txt": "v2\n"}, "segundo commit")

	// Commit raíz en ListCommits: IsMerge debe ser false.
	rootList, err := ListCommits(ctx, repo, rootCommit, nil)
	if err != nil {
		t.Fatalf("ListCommits raíz: %v", err)
	}
	if len(rootList) != 1 || rootList[0].OID != rootCommit || rootList[0].Subject != "commit raíz" || rootList[0].IsMerge {
		t.Fatalf("ListCommits raíz inesperado: %+v", rootList)
	}

	// Base registrada ausente y presente.
	if got, ok, err := ReadLaneBase(ctx, repo, "lane/fix"); err != nil || ok || got != "" {
		t.Fatalf("ReadLaneBase ausente = (%q, %v, %v)", got, ok, err)
	}
	laneGit(t, repo, "config", LaneBaseConfigKey("lane/fix"), rootCommit)
	if got, ok, err := ReadLaneBase(ctx, repo, "lane/fix"); err != nil || !ok || got != rootCommit {
		t.Fatalf("ReadLaneBase presente = (%q, %v, %v), esperaba %q", got, ok, err, rootCommit)
	}

	// Rama creada con reflog y commit posterior; reflog de creación devuelve rootCommit.
	laneGit(t, repo, "branch", "lane/fix", rootCommit)
	laneGit(t, repo, "checkout", "lane/fix")
	l1 := commitFilesMap(t, repo, map[string]string{"lane.txt": "uno\n"}, "cambio de lane")
	laneGit(t, repo, "checkout", "develop")

	if got, ok, err := ReadBranchCreationBase(ctx, repo, "refs/heads/lane/fix"); err != nil || !ok || got != rootCommit {
		t.Fatalf("ReadBranchCreationBase(lane/fix) = (%q, %v, %v), esperaba %q", got, ok, err, rootCommit)
	}

	// Tag homónimo con el nombre de las ramas `develop` y `lane/fix` apuntando a commits distintos.
	laneGit(t, repo, "tag", "develop", rootCommit)
	laneGit(t, repo, "tag", "lane/fix", rootCommit)

	if ref, sym, err := ReadHeadSymbolicRef(ctx, repo); err != nil || !sym || ref != "refs/heads/develop" {
		t.Fatalf("ReadHeadSymbolicRef = (%q, %v, %v)", ref, sym, err)
	}
	if oid, ok, err := LookupRef(ctx, repo, "refs/heads/develop"); err != nil || !ok || oid != c2 {
		t.Fatalf("LookupRef(refs/heads/develop) con tag homónimo = (%q, %v, %v), esperaba %q", oid, ok, err, c2)
	}
	if oid, ok, err := LookupRef(ctx, repo, "refs/heads/lane/fix"); err != nil || !ok || oid != l1 {
		t.Fatalf("LookupRef(refs/heads/lane/fix) con tag homónimo = (%q, %v, %v), esperaba %q", oid, ok, err, l1)
	}
	if got, ok, err := ReadBranchCreationBase(ctx, repo, "refs/heads/lane/fix"); err != nil || !ok || got != rootCommit {
		t.Fatalf("ReadBranchCreationBase con tag homónimo = (%q, %v, %v)", got, ok, err)
	}
	if mbs, err := MergeBases(ctx, repo, c2, l1); err != nil || !slices.Equal(mbs, []string{rootCommit}) {
		t.Fatalf("MergeBases con commit raíz = (%v, %v), esperaba [%s]", mbs, err, rootCommit)
	}
	if res, err := MergeTree(ctx, repo, c2, l1); err != nil || res.HasConflicts {
		t.Fatalf("MergeTree con base raíz = (%+v, %v)", res, err)
	} else if got := treeFileContent(t, repo, res.TreeOID, "lane.txt"); got != "uno" {
		t.Fatalf("lane.txt en merge desde raíz = %q", got)
	}

	// Reflog ausente: por expiración y por creación con update-ref sin mensaje.
	laneGit(t, repo, "update-ref", "refs/heads/lane/manual", c2)
	if got, ok, err := ReadBranchCreationBase(ctx, repo, "refs/heads/lane/manual"); err != nil || ok || got != "" {
		t.Fatalf("ReadBranchCreationBase sin 'Created from' = (%q, %v, %v)", got, ok, err)
	}
	laneGit(t, repo, "reflog", "expire", "--expire=now", "--all")
	if got, ok, err := ReadBranchCreationBase(ctx, repo, "refs/heads/lane/fix"); err != nil || ok || got != "" {
		t.Fatalf("ReadBranchCreationBase con reflog expirado = (%q, %v, %v)", got, ok, err)
	}

	// HEAD separado.
	laneGit(t, repo, "checkout", "--detach", c2)
	if ref, sym, err := ReadHeadSymbolicRef(ctx, repo); err != nil || sym || ref != "" {
		t.Fatalf("ReadHeadSymbolicRef detached = (%q, %v, %v)", ref, sym, err)
	}
	laneGit(t, repo, "checkout", "refs/heads/develop")

	// refs/remotes/origin/HEAD ausente, simbólica (simple y con barra) y directa.
	if br, ok, err := ReadOriginDefaultBranch(ctx, repo); err != nil || ok || br != "" {
		t.Fatalf("ReadOriginDefaultBranch ausente = (%q, %v, %v)", br, ok, err)
	}
	laneGit(t, repo, "update-ref", "refs/remotes/origin/main", c2)
	laneGit(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if br, ok, err := ReadOriginDefaultBranch(ctx, repo); err != nil || !ok || br != "main" {
		t.Fatalf("ReadOriginDefaultBranch(main) = (%q, %v, %v)", br, ok, err)
	}
	laneGit(t, repo, "update-ref", "refs/remotes/origin/release/1.2", c2)
	laneGit(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/release/1.2")
	if br, ok, err := ReadOriginDefaultBranch(ctx, repo); err != nil || !ok || br != "release/1.2" {
		t.Fatalf("ReadOriginDefaultBranch(release/1.2) = (%q, %v, %v)", br, ok, err)
	}
	laneGit(t, repo, "update-ref", "--no-deref", "refs/remotes/origin/HEAD", c2)
	if br, ok, err := ReadOriginDefaultBranch(ctx, repo); err != nil || ok || br != "" {
		t.Fatalf("ReadOriginDefaultBranch directa = (%q, %v, %v)", br, ok, err)
	}
}

func TestLaneMarks(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	t.Run("párrafo propio, recreada, incorporada por merge y marcas A1 A2 X", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b1 := commitFilesMap(t, repo, map[string]string{"base.txt": "0\n"}, "B1")

		// Crear commits de la lane A1 -> A2 y rama incomparable X.
		laneGit(t, repo, "checkout", "-b", "lane/fix", b1)
		a1 := commitFilesMap(t, repo, map[string]string{"a.txt": "1\n"}, "A1")
		a2 := commitFilesMap(t, repo, map[string]string{"a.txt": "2\n"}, "A2")
		laneGit(t, repo, "checkout", "-b", "tmp-x", b1)
		xCommit := commitFilesMap(t, repo, map[string]string{"x.txt": "1\n"}, "X")
		laneGit(t, repo, "checkout", "lane/fix")
		laneGit(t, repo, "merge", "--no-ff", "-m", "une X", "tmp-x")
		laneTip := laneGit(t, repo, "rev-parse", "HEAD")

		// En develop: marcas mal formadas sin párrafo propio que NO deben contar.
		laneGit(t, repo, "checkout", "develop")
		commitFilesMap(t, repo, map[string]string{"bad1.txt": "1\n"}, fmt.Sprintf("Sin línea en blanco\nYoby-Lane: fix %s %s", a1, b1))
		commitFilesMap(t, repo, map[string]string{"bad2.txt": "1\n"}, fmt.Sprintf("Yoby-Lane: fix %s %s", a1, b1))
		commitFilesMap(t, repo, map[string]string{"bad3.txt": "1\n"}, fmt.Sprintf("Asunto\n\nTexto normal\nYoby-Lane: fix %s %s", a1, b1))
		commitFilesMap(t, repo, map[string]string{"bad4.txt": "1\n"}, fmt.Sprintf("Asunto\n\nYoby-Lane: fix %s %s\n\nPárrafo final ajeno", a1, b1))

		// Ninguna de las anteriores es válida.
		devTip := laneGit(t, repo, "rev-parse", "HEAD")
		marks, err := ListLaneMarks(ctx, repo, devTip, b1, "fix")
		if err != nil {
			t.Fatalf("ListLaneMarks sin válidas: %v", err)
		}
		if len(marks) != 0 {
			t.Fatalf("las marcas sin párrafo propio no debían contarse: %+v", marks)
		}

		// Marcas válidas: A1 en develop, A2 con otro trailer en el párrafo final, y X incorporada por un merge.
		sA1 := commitFilesMap(t, repo, map[string]string{"s1.txt": "1\n"}, fmt.Sprintf("Integra A1\n\nYoby-Lane: fix %s %s", a1, b1))
		sA2 := commitFilesMap(t, repo, map[string]string{"s2.txt": "1\n"}, fmt.Sprintf("Integra A2\n\nSigned-off-by: Ana <ana@example.test>\nYoby-Lane: fix %s %s", a2, b1))

		laneGit(t, repo, "checkout", "-b", "side-merge", b1)
		sX := commitFilesMap(t, repo, map[string]string{"sx.txt": "1\n"}, fmt.Sprintf("Integra X en rama lateral\n\nYoby-Lane: fix %s %s", xCommit, b1))
		laneGit(t, repo, "checkout", "develop")
		laneGit(t, repo, "merge", "--no-ff", "-m", "merge side-merge", "side-merge")
		devTip = laneGit(t, repo, "rev-parse", "HEAD")

		marks, err = ListLaneMarks(ctx, repo, devTip, b1, "fix")
		if err != nil {
			t.Fatalf("ListLaneMarks válidas: %v", err)
		}
		gotByInt := map[string]LaneMark{}
		for _, m := range marks {
			gotByInt[m.IntegrationCommit] = m
		}
		if len(gotByInt) != 3 || gotByInt[sA1].LaneCommit != a1 || gotByInt[sA2].LaneCommit != a2 || gotByInt[sX].LaneCommit != xCommit {
			t.Fatalf("esperaba marcas A1, A2 y X (incorporada por merge), obtuvo: %+v", marks)
		}
		if ok, err := IsCommitAncestor(ctx, repo, a1, a2); err != nil || !ok {
			t.Fatalf("IsCommitAncestor(A1, A2) = (%v, %v)", ok, err)
		}
		if ok, err := IsCommitAncestor(ctx, repo, a2, xCommit); err != nil || ok {
			t.Fatalf("IsCommitAncestor(A2, X) = (%v, %v)", ok, err)
		}
		if ok, err := IsCommitAncestor(ctx, repo, xCommit, a2); err != nil || ok {
			t.Fatalf("IsCommitAncestor(X, A2) = (%v, %v)", ok, err)
		}
		if ok, err := IsCommitAncestor(ctx, repo, a2, laneTip); err != nil || !ok {
			t.Fatalf("IsCommitAncestor(A2, laneTip) = (%v, %v)", ok, err)
		}

		// Lane recreada desde otra base B2 (tanto posterior a las marcas como hermana anterior a ellas):
		// las marcas con base B1 no deben contar.
		b2After := devTip
		if m2, err := ListLaneMarks(ctx, repo, devTip, b2After, "fix"); err != nil || len(m2) != 0 {
			t.Fatalf("lane recreada posterior debía tener 0 marcas, obtuvo %+v, %v", m2, err)
		}
		laneGit(t, repo, "checkout", "-b", "other-base", b1)
		b2Sibling := commitFilesMap(t, repo, map[string]string{"ob.txt": "1\n"}, "B2 hermana")
		if m3, err := ListLaneMarks(ctx, repo, devTip, b2Sibling, "fix"); err != nil || len(m3) != 0 {
			t.Fatalf("lane recreada con base distinta debía ignorar marcas de B1, obtuvo %+v, %v", m3, err)
		}

		// IsCommitAncestor con un OID inexistente (p. ej. rama vieja recolectada por GC) devuelve false sin error.
		if ok, err := IsCommitAncestor(ctx, repo, "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", laneTip); err != nil || ok {
			t.Fatalf("IsCommitAncestor con OID ausente = (%v, %v), esperaba (false, nil)", ok, err)
		}
	})

	t.Run("destino sin ancestro común busca en toda la historia", func(t *testing.T) {
		repo := initLaneTestRepo(t, "release")
		rBase := commitFilesMap(t, repo, map[string]string{"r.txt": "1\n"}, "R1")
		l1 := commitFilesMap(t, repo, map[string]string{"h.txt": "1\n"}, "H1")

		laneGit(t, repo, "checkout", "--orphan", "develop")
		laneGit(t, repo, "rm", "-rf", ".")
		dRoot := commitFilesMap(t, repo, map[string]string{"d.txt": "1\n"}, fmt.Sprintf("Integra H1 en raíz huérfana\n\nYoby-Lane: hotfix %s %s", l1, rBase))
		dTip := commitFilesMap(t, repo, map[string]string{"d2.txt": "2\n"}, "D2")

		mbs, err := MergeBases(ctx, repo, dTip, rBase)
		if err != nil {
			t.Fatalf("MergeBases sin ancestro común: %v", err)
		}
		if len(mbs) != 0 {
			t.Fatalf("esperaba 0 merge-bases en historias disjuntas, obtuvo %v", mbs)
		}
		marks, err := ListLaneMarks(ctx, repo, dTip, rBase, "hotfix")
		if err != nil {
			t.Fatalf("ListLaneMarks sin ancestro común: %v", err)
		}
		if len(marks) != 1 || marks[0].IntegrationCommit != dRoot || marks[0].LaneCommit != l1 || marks[0].BaseCommit != rBase {
			t.Fatalf("esperaba encontrar la marca en el commit raíz de develop, obtuvo: %+v", marks)
		}
	})
}

func TestLaneMergeTreeRenamesConflictsAndSpaces(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	t.Run("renombre contra borrado con merge.renames=false y diff.renames=false", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		commitFilesMap(t, repo, map[string]string{
			"auth.go": "package auth\nfunc A() {}\nfunc B() {}\nfunc C() {}\nfunc D() {}\n",
		}, "base")
		laneGit(t, repo, "checkout", "-b", "lane/fix")
		laneGit(t, repo, "mv", "auth.go", "login.go")
		laneGit(t, repo, "commit", "-m", "renombra auth a login")
		laneOID := laneGit(t, repo, "rev-parse", "HEAD")

		laneGit(t, repo, "checkout", "develop")
		laneGit(t, repo, "rm", "auth.go")
		laneGit(t, repo, "commit", "-m", "borra auth")
		devOID := laneGit(t, repo, "rev-parse", "HEAD")

		// Desactivar detección de renombres en la configuración del repo.
		laneGit(t, repo, "config", "merge.renames", "false")
		laneGit(t, repo, "config", "diff.renames", "false")

		res, err := MergeTree(ctx, repo, devOID, laneOID)
		if err != nil {
			t.Fatalf("MergeTree: %v", err)
		}
		if !res.HasConflicts {
			t.Fatalf("esperaba conflicto rename/delete pese a merge.renames=false y diff.renames=false")
		}
		found := false
		for _, c := range res.Conflicts {
			if c.Type == "rename/delete" && slices.Contains(c.Paths, "auth.go") && slices.Contains(c.Paths, "login.go") {
				found = true
			}
		}
		if !found {
			t.Fatalf("esperaba conflicto rename/delete con auth.go y login.go, obtuvo: %+v", res.Conflicts)
		}
	})

	t.Run("renombre doble revertido conserva edición del destino", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		commitFilesMap(t, repo, map[string]string{
			"a.go": "line1\nline2\nline3\nline4\nline5\n",
		}, "base")
		laneGit(t, repo, "checkout", "-b", "lane/fix")
		laneGit(t, repo, "mv", "a.go", "b.go")
		laneGit(t, repo, "commit", "-m", "a->b")
		laneGit(t, repo, "mv", "b.go", "a.go")
		laneGit(t, repo, "commit", "-m", "b->a")
		laneOID := laneGit(t, repo, "rev-parse", "HEAD")

		laneGit(t, repo, "checkout", "develop")
		devOID := commitFilesMap(t, repo, map[string]string{
			"a.go": "line1\ncambiado en destino\nline3\nline4\nline5\n",
		}, "edita a.go en destino")

		res, err := MergeTree(ctx, repo, devOID, laneOID)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree renombre doble revertido = (%+v, %v)", res, err)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "a.go"); !strings.Contains(got, "cambiado en destino") {
			t.Fatalf("el cambio del destino se perdió: %q", got)
		}
	})

	t.Run("rutas con espacios y salida -z en merge-tree y diff", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		base := commitFilesMap(t, repo, map[string]string{
			"dir con espacio/viejo nombre.go": "l1\nl2\nl3\nl4\nl5\n",
			"dir con espacio/conflicto 1.txt": "a\nmedio\nz\n",
		}, "base")
		laneGit(t, repo, "checkout", "-b", "lane/espacios", base)
		laneGit(t, repo, "mv", "dir con espacio/viejo nombre.go", "dir con espacio/nuevo nombre.go")
		writeRepoFiles(t, repo, map[string]string{
			"dir con espacio/archivo \"uno\".txt": "hola\n",
			"dir con espacio/conflicto 1.txt":     "a\nlane\nz\n",
		})
		laneGit(t, repo, "add", "-A")
		laneGit(t, repo, "commit", "-m", "cambios con espacios")
		laneOID := laneGit(t, repo, "rev-parse", "HEAD")

		// Diff limpio respecto de la base con -z y detección de renombres forzada.
		laneGit(t, repo, "config", "diff.renames", "false")
		laneTree, err := ResolveTree(ctx, repo, laneOID)
		if err != nil {
			t.Fatalf("ResolveTree: %v", err)
		}
		changes, err := DiffTreeNameStatus(ctx, repo, base, laneTree)
		if err != nil {
			t.Fatalf("DiffTreeNameStatus: %v", err)
		}
		var sawRename, sawQuote bool
		for _, ch := range changes {
			if ch.Status == "R" && ch.OldPath == "dir con espacio/viejo nombre.go" && ch.Path == "dir con espacio/nuevo nombre.go" {
				sawRename = true
			}
			if ch.Status == "A" && ch.Path == `dir con espacio/archivo "uno".txt` {
				sawQuote = true
			}
		}
		if !sawRename || !sawQuote {
			t.Fatalf("DiffTreeNameStatus con espacios/comillas inesperado: %+v", changes)
		}

		// Conflicto de contenido sobre ruta con espacios en merge-tree -z.
		laneGit(t, repo, "checkout", "develop")
		devOID := commitFilesMap(t, repo, map[string]string{
			"dir con espacio/conflicto 1.txt": "a\ndestino\nz\n",
		}, "destino cambia conflicto 1")
		res, err := MergeTree(ctx, repo, devOID, laneOID)
		if err != nil {
			t.Fatalf("MergeTree con espacios: %v", err)
		}
		if !res.HasConflicts || !slices.Equal(res.ConflictedPaths, []string{"dir con espacio/conflicto 1.txt"}) {
			t.Fatalf("MergeTree con espacios = %+v", res)
		}
		if len(res.Conflicts) == 0 || res.Conflicts[0].Type != "content" || !slices.Equal(res.Conflicts[0].Paths, []string{"dir con espacio/conflicto 1.txt"}) {
			t.Fatalf("conflicto de contenido inesperado: %+v", res.Conflicts)
		}
	})

	t.Run("conflicto estructural sin rutas individuales", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		commitFilesMap(t, repo, map[string]string{
			"old/f1.txt": "c1\nl2\nl3\n",
			"old/f2.txt": "c2\nl2\nl3\n",
			"old/f3.txt": "c3\nl2\nl3\n",
			"old/f4.txt": "c4\nl2\nl3\n",
		}, "base")
		laneGit(t, repo, "checkout", "-b", "lane/dirsplit")
		laneOID := commitFilesMap(t, repo, map[string]string{"old/added.txt": "nuevo\n"}, "agrega en old")

		laneGit(t, repo, "checkout", "develop")
		if err := os.MkdirAll(filepath.Join(repo, "dirA"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(repo, "dirB"), 0o755); err != nil {
			t.Fatal(err)
		}
		laneGit(t, repo, "mv", "old/f1.txt", "dirA/f1.txt")
		laneGit(t, repo, "mv", "old/f2.txt", "dirA/f2.txt")
		laneGit(t, repo, "mv", "old/f3.txt", "dirB/f3.txt")
		laneGit(t, repo, "mv", "old/f4.txt", "dirB/f4.txt")
		laneGit(t, repo, "commit", "-m", "divide old entre dirA y dirB")
		devOID := laneGit(t, repo, "rev-parse", "HEAD")

		res, err := MergeTree(ctx, repo, devOID, laneOID)
		if err != nil {
			t.Fatalf("MergeTree estructural: %v", err)
		}
		if !res.HasConflicts {
			t.Fatalf("esperaba conflicto estructural (directory rename split)")
		}
		if len(res.ConflictedPaths) != 0 {
			t.Fatalf("esperaba sin rutas individuales en name-only, obtuvo %v", res.ConflictedPaths)
		}
		if len(res.Conflicts) == 0 || !strings.Contains(res.Conflicts[0].Type, "directory rename") {
			t.Fatalf("esperaba conflicto estructural de directory rename, obtuvo %+v", res.Conflicts)
		}
	})
}

func TestLaneVirtualTargetAndMergeHistories(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	t.Run("merges cruzados con dos bases y un borrado en el destino", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repo, map[string]string{"b.txt": "b0\n"}, "B")

		// Dos ramas A y Z desde B, luego merges cruzados para obtener dos bases reales.
		// only-a.txt solo se introduce en A (no existe en B ni en Z): elegir solo Z como base
		// resucitaría only-a.txt en el resultado.
		laneGit(t, repo, "checkout", "-b", "branch-a", b)
		aCommit := commitFilesMap(t, repo, map[string]string{"only-a.txt": "1\n"}, "A")
		laneGit(t, repo, "checkout", "-b", "branch-z", b)
		zCommit := commitFilesMap(t, repo, map[string]string{"only-z.txt": "1\n"}, "Z")

		// develop une A y Z, luego borra only-a.txt (introducido solo en A).
		laneGit(t, repo, "checkout", "-B", "develop", aCommit)
		laneGit(t, repo, "merge", "--no-ff", "-m", "dev une Z", zCommit)
		laneGit(t, repo, "rm", "only-a.txt")
		laneGit(t, repo, "commit", "-m", "dev borra only-a.txt")
		devOID := laneGit(t, repo, "rev-parse", "HEAD")

		// lane une Z y A, luego cambia b.txt.
		laneGit(t, repo, "checkout", "-b", "lane/criss", zCommit)
		laneGit(t, repo, "merge", "--no-ff", "-m", "lane une A", aCommit)
		laneOID := commitFilesMap(t, repo, map[string]string{"b.txt": "b1\n"}, "lane edita b")

		mbs, err := MergeBases(ctx, repo, devOID, laneOID)
		if err != nil {
			t.Fatalf("MergeBases: %v", err)
		}
		if len(mbs) != 2 {
			t.Fatalf("esperaba 2 merge-bases cruzadas, obtuvo %v", mbs)
		}

		// Control positivo: si se forzara solo Z como base, only-a.txt resucitaría.
		wrongTree := laneGit(t, repo, "merge-tree", "--write-tree", "--merge-base="+zCommit, devOID, laneOID)
		if !treeHasPath(t, repo, wrongTree, "only-a.txt") {
			t.Fatalf("control positivo: elegir solo Z debía resucitar only-a.txt")
		}

		res, err := MergeTree(ctx, repo, devOID, laneOID)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree merges cruzados = (%+v, %v)", res, err)
		}
		if treeHasPath(t, repo, res.TreeOID, "only-a.txt") {
			t.Fatalf("only-a.txt no debía resucitar tras los merges cruzados")
		}
		if got := treeFileContent(t, repo, res.TreeOID, "b.txt"); got != "b1" {
			t.Fatalf("b.txt = %q, esperaba b1", got)
		}
	})

	t.Run("tres marcas no ordenables A2 X Y", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repo, map[string]string{"f1.txt": "0\n", "f2.txt": "0\n", "f3.txt": "0\n"}, "B")

		laneGit(t, repo, "checkout", "-b", "br-a", b)
		_ = commitFilesMap(t, repo, map[string]string{"f1.txt": "a1\n"}, "A1")
		a2 := commitFilesMap(t, repo, map[string]string{"f1.txt": "a2\n"}, "A2")

		laneGit(t, repo, "checkout", "-b", "br-x", b)
		x := commitFilesMap(t, repo, map[string]string{"f2.txt": "x1\n"}, "X")

		laneGit(t, repo, "checkout", "-b", "br-y", b)
		y := commitFilesMap(t, repo, map[string]string{"f3.txt": "y1\n"}, "Y")

		// La lane une A2, X e Y y agrega un commit final propio sin incorporar las integraciones.
		laneGit(t, repo, "checkout", "-b", "lane/tres", a2)
		laneGit(t, repo, "merge", "--no-ff", "-m", "une X", x)
		laneGit(t, repo, "merge", "--no-ff", "-m", "une Y", y)
		laneTip := commitFilesMap(t, repo, map[string]string{"nuevo.txt": "final\n"}, "L_final")

		// El destino integró A2, X e Y por separado y después cambió f1, f2 y f3.
		laneGit(t, repo, "checkout", "develop")
		commitFilesMap(t, repo, map[string]string{"f1.txt": "a2\n"}, fmt.Sprintf("Integra A2\n\nYoby-Lane: tres %s %s", a2, b))
		commitFilesMap(t, repo, map[string]string{"f2.txt": "x1\n"}, fmt.Sprintf("Integra X\n\nYoby-Lane: tres %s %s", x, b))
		commitFilesMap(t, repo, map[string]string{"f3.txt": "y1\n"}, fmt.Sprintf("Integra Y\n\nYoby-Lane: tres %s %s", y, b))
		devTip := commitFilesMap(t, repo, map[string]string{"f1.txt": "dev1\n", "f2.txt": "dev2\n", "f3.txt": "dev3\n"}, "develop actualiza f1 f2 f3")

		vt, err := CreateVirtualTarget(ctx, repo, devTip, []string{a2, x, y})
		if err != nil {
			t.Fatalf("CreateVirtualTarget: %v", err)
		}
		res, err := MergeTree(ctx, repo, vt, laneTip)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree con tres marcas no ordenables = (%+v, %v)", res, err)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f1.txt"); got != "dev1" {
			t.Errorf("f1.txt = %q, esperaba dev1", got)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f2.txt"); got != "dev2" {
			t.Errorf("f2.txt = %q, esperaba dev2", got)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f3.txt"); got != "dev3" {
			t.Errorf("f3.txt = %q, esperaba dev3", got)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "nuevo.txt"); got != "final" {
			t.Errorf("nuevo.txt = %q, esperaba final", got)
		}
	})

	t.Run("caso B sin la base como padre da conflicto y con ella queda limpio", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b0 := commitFilesMap(t, repo, map[string]string{"shared.txt": "inicial\n"}, "B0")

		laneGit(t, repo, "checkout", "-b", "release", b0)
		_ = commitFilesMap(t, repo, map[string]string{"rel.txt": "r1\n"}, "R1")
		r2 := commitFilesMap(t, repo, map[string]string{"shared.txt": "release\n"}, "R2")

		laneGit(t, repo, "checkout", "develop")
		d1 := commitFilesMap(t, repo, map[string]string{"shared.txt": "develop\n"}, "D1")

		laneGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
		h1 := commitFilesMap(t, repo, map[string]string{"fix.txt": "parche\n"}, "H1")

		// Confirmar caso B: R2 no es ancestro de D1.
		if anc, err := IsAncestor(ctx, repo, r2, d1); err != nil || anc {
			t.Fatalf("IsAncestor(R2, D1) = (%v, %v), esperaba false", anc, err)
		}

		// Sin R2 como padre -> conflicto en shared.txt.
		withoutBase, err := MergeTree(ctx, repo, d1, h1)
		if err != nil {
			t.Fatalf("MergeTree sin base: %v", err)
		}
		if !withoutBase.HasConflicts || !slices.Contains(withoutBase.ConflictedPaths, "shared.txt") {
			t.Fatalf("esperaba conflicto en shared.txt sin R2 como padre, obtuvo %+v", withoutBase)
		}

		// Con R2 como padre del destino virtual -> limpio, sin rel.txt y shared.txt queda como develop.
		vt, err := CreateVirtualTarget(ctx, repo, d1, []string{r2})
		if err != nil {
			t.Fatalf("CreateVirtualTarget: %v", err)
		}
		withBase, err := MergeTree(ctx, repo, vt, h1)
		if err != nil || withBase.HasConflicts {
			t.Fatalf("MergeTree con R2 como padre = (%+v, %v)", withBase, err)
		}
		if got := treeFileContent(t, repo, withBase.TreeOID, "shared.txt"); got != "develop" {
			t.Errorf("shared.txt = %q, esperaba develop", got)
		}
		if got := treeFileContent(t, repo, withBase.TreeOID, "fix.txt"); got != "parche" {
			t.Errorf("fix.txt = %q, esperaba parche", got)
		}
		if treeHasPath(t, repo, withBase.TreeOID, "rel.txt") {
			t.Errorf("rel.txt de release no debía entrar en develop")
		}
	})

	t.Run("H1 y H2 en los dos órdenes de git log en caso B", func(t *testing.T) {
		for _, reverseLogOrder := range []bool{false, true} {
			name := "S2_antes_que_S1"
			if reverseLogOrder {
				name = "S1_antes_que_S2"
			}
			t.Run(name, func(t *testing.T) {
				repo := initLaneTestRepo(t, "develop")
				b0 := commitFilesMap(t, repo, map[string]string{"shared.txt": "0\n", "hot.txt": "0\n"}, "B0")

				laneGit(t, repo, "checkout", "-b", "release", b0)
				r2 := commitFilesMap(t, repo, map[string]string{"shared.txt": "release\n"}, "R2")

				laneGit(t, repo, "checkout", "-b", "lane/hotfix", r2)
				h1 := commitFilesMap(t, repo, map[string]string{"hot.txt": "h1\n"}, "H1")
				h2 := commitFilesMap(t, repo, map[string]string{"hot.txt": "h2\n"}, "H2")
				h3 := commitFilesMap(t, repo, map[string]string{"h3.txt": "h3\n"}, "H3")

				laneGit(t, repo, "checkout", "develop")
				d1 := commitFilesMap(t, repo, map[string]string{"shared.txt": "develop\n"}, "D1")

				var devTip string
				if !reverseLogOrder {
					// Orden habitual: S1 luego S2 (git log lista S2 antes que S1).
					commitFilesMap(t, repo, map[string]string{"hot.txt": "h1\n"}, fmt.Sprintf("Integra H1\n\nYoby-Lane: hotfix %s %s", h1, r2))
					devTip = commitFilesMap(t, repo, map[string]string{"hot.txt": "h2-dev\n"}, fmt.Sprintf("Integra H2\n\nYoby-Lane: hotfix %s %s", h2, r2))
				} else {
					// Merge donde S1 tiene fecha más reciente que S2: git log lista S1 antes que S2.
					laneGit(t, repo, "checkout", "-b", "br-s2", d1)
					writeRepoFiles(t, repo, map[string]string{"hot.txt": "h2-dev\n"})
					laneGit(t, repo, "add", "-A")
					laneGitWithEnv(t, repo, []string{
						"GIT_AUTHOR_DATE=2025-01-01T00:00:00Z",
						"GIT_COMMITTER_DATE=2025-01-01T00:00:00Z",
					}, "commit", "-m", fmt.Sprintf("Integra H2\n\nYoby-Lane: hotfix %s %s", h2, r2))
					s2BranchTip := laneGit(t, repo, "rev-parse", "HEAD")

					laneGit(t, repo, "checkout", "develop")
					writeRepoFiles(t, repo, map[string]string{"s1-only.txt": "1\n"})
					laneGit(t, repo, "add", "-A")
					laneGitWithEnv(t, repo, []string{
						"GIT_AUTHOR_DATE=2025-01-02T00:00:00Z",
						"GIT_COMMITTER_DATE=2025-01-02T00:00:00Z",
					}, "commit", "-m", fmt.Sprintf("Integra H1\n\nYoby-Lane: hotfix %s %s", h1, r2))
					laneGitWithEnv(t, repo, []string{
						"GIT_AUTHOR_DATE=2025-01-03T00:00:00Z",
						"GIT_COMMITTER_DATE=2025-01-03T00:00:00Z",
					}, "merge", "--no-ff", "-m", "une S2", s2BranchTip)
					devTip = laneGit(t, repo, "rev-parse", "HEAD")
				}

				marks, err := ListLaneMarks(ctx, repo, devTip, r2, "hotfix")
				if err != nil {
					t.Fatalf("ListLaneMarks: %v", err)
				}
				if len(marks) != 2 {
					t.Fatalf("esperaba 2 marcas (H1 y H2), obtuvo %+v", marks)
				}
				if reverseLogOrder && marks[0].LaneCommit != h1 {
					t.Fatalf("esperaba H1 primero en git log, obtuvo %+v", marks)
				}
				if !reverseLogOrder && marks[0].LaneCommit != h2 {
					t.Fatalf("esperaba H2 primero en git log, obtuvo %+v", marks)
				}

				extraParents := []string{r2, marks[0].LaneCommit, marks[1].LaneCommit}
				merges, err := ListMergeCommits(ctx, repo, h3, append([]string{devTip}, extraParents...))
				if err != nil || len(merges) != 0 {
					t.Fatalf("ListMergeCommits tramo lineal = (%v, %v)", merges, err)
				}
				vt, err := CreateVirtualTarget(ctx, repo, devTip, extraParents)
				if err != nil {
					t.Fatalf("CreateVirtualTarget: %v", err)
				}
				res, err := MergeTree(ctx, repo, vt, h3)
				if err != nil || res.HasConflicts {
					t.Fatalf("MergeTree H1/H2 (%s) = (%+v, %v)", name, res, err)
				}
				if got := treeFileContent(t, repo, res.TreeOID, "hot.txt"); got != "h2-dev" {
					t.Errorf("hot.txt = %q, esperaba h2-dev", got)
				}
				if got := treeFileContent(t, repo, res.TreeOID, "shared.txt"); got != "develop" {
					t.Errorf("shared.txt = %q, esperaba develop", got)
				}
				if got := treeFileContent(t, repo, res.TreeOID, "h3.txt"); got != "h3" {
					t.Errorf("h3.txt = %q, esperaba h3", got)
				}
			})
		}
	})
}

func TestLaneAmbiguityReproductions(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	t.Run("una integración incorporada y otra no (directo, ronda 5)", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "B")

		laneGit(t, repo, "checkout", "-b", "lane/r5", b)
		l1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "L1")
		l2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "L2")

		laneGit(t, repo, "checkout", "develop")
		s1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: r5 %s %s", l1, b))
		s2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: r5 %s %s", l2, b))
		dF1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "D vuelve f=1")

		// La lane une L1 con S1, luego une ese merge con L2 (ambos limpios), y agrega g en L3.
		laneGit(t, repo, "checkout", "-B", "lane/r5", l1)
		laneGit(t, repo, "merge", "--no-ff", "-m", "une S1 en L1", s1)
		laneGit(t, repo, "merge", "--no-ff", "-m", "une L2", l2)
		l3 := commitFilesMap(t, repo, map[string]string{"g": "1\n"}, "L3")

		// Observación para el predicado: base común = [S1], S1 recibida, S2 pendiente; S1 no es ancestro ni de B ni de L2.
		mbs, err := MergeBases(ctx, repo, dF1, l3)
		if err != nil || !slices.Equal(mbs, []string{s1}) {
			t.Fatalf("MergeBases(D_f1, L3) = (%v, %v), esperaba [%s]", mbs, err, s1)
		}
		if s1Rec, _ := IsAncestor(ctx, repo, s1, l3); !s1Rec {
			t.Fatal("S1 debía ser ancestro de L3")
		}
		if s2Rec, _ := IsAncestor(ctx, repo, s2, l3); s2Rec {
			t.Fatal("S2 no debía ser ancestro de L3")
		}
		if s1AncB, _ := IsAncestor(ctx, repo, s1, b); s1AncB {
			t.Fatal("S1 no debía ser ancestro de B")
		}
		if s1AncL2, _ := IsAncestor(ctx, repo, s1, l2); s1AncL2 {
			t.Fatal("S1 no debía ser ancestro de L2")
		}

		// Sin la regla de ambigüedad, el merge-tree sale limpio con f=0 (el fallo que el predicado bloquea).
		vt, err := CreateVirtualTarget(ctx, repo, dF1, []string{l2})
		if err != nil {
			t.Fatalf("CreateVirtualTarget: %v", err)
		}
		res, err := MergeTree(ctx, repo, vt, l3)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree sin guarda = (%+v, %v)", res, err)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f"); got != "0" {
			t.Fatalf("sin la regla de ambigüedad, f debía quedar en 0; obtuvo %q", got)
		}
	})

	t.Run("integración incorporada a través de una rama lateral X (ronda 6)", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "B")

		laneGit(t, repo, "checkout", "-b", "lane/r6", b)
		l1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "L1")
		l2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "L2")

		laneGit(t, repo, "checkout", "develop")
		s1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: r6 %s %s", l1, b))
		s2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: r6 %s %s", l2, b))

		// X nace desde S1 y solo agrega x; se integra sobre S2 como Sx; después develop vuelve a f=1.
		laneGit(t, repo, "checkout", "-b", "side-x", s1)
		xCommit := commitFilesMap(t, repo, map[string]string{"x": "1\n"}, "X")
		laneGit(t, repo, "checkout", "develop")
		sx := commitFilesMap(t, repo, map[string]string{"x": "1\n"}, fmt.Sprintf("Sx\n\nYoby-Lane: r6 %s %s", xCommit, b))
		dF1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "D vuelve f=1")

		// La lane une L1 con X, luego con L2 (ambos limpios) y agrega g en L3.
		laneGit(t, repo, "checkout", "-B", "lane/r6", l1)
		laneGit(t, repo, "merge", "--no-ff", "-m", "une X", xCommit)
		laneGit(t, repo, "merge", "--no-ff", "-m", "une L2", l2)
		l3 := commitFilesMap(t, repo, map[string]string{"g": "1\n"}, "L3")

		mbs, err := MergeBases(ctx, repo, dF1, l3)
		if err != nil || !slices.Equal(mbs, []string{s1}) {
			t.Fatalf("MergeBases(D_f1, L3) = (%v, %v), esperaba [%s]", mbs, err, s1)
		}
		// S2 y Sx son pendientes; sus commits L2 y X son máximos incomparables.
		// S1 es ancestro de X pero NO de L2 (el predicado exige TODOS los máximos pendientes).
		if s2Rec, _ := IsAncestor(ctx, repo, s2, l3); s2Rec {
			t.Fatal("S2 no debía estar en L3")
		}
		if sxRec, _ := IsAncestor(ctx, repo, sx, l3); sxRec {
			t.Fatal("Sx no debía estar en L3")
		}
		if ancX, _ := IsAncestor(ctx, repo, s1, xCommit); !ancX {
			t.Fatal("S1 debía ser ancestro de X")
		}
		if ancL2, _ := IsAncestor(ctx, repo, s1, l2); ancL2 {
			t.Fatal("S1 no debía ser ancestro de L2")
		}

		// Sin la regla de ambigüedad, f queda en 0.
		vt, err := CreateVirtualTarget(ctx, repo, dF1, []string{l2, xCommit})
		if err != nil {
			t.Fatalf("CreateVirtualTarget: %v", err)
		}
		res, err := MergeTree(ctx, repo, vt, l3)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree rama lateral X sin guarda = (%+v, %v)", res, err)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f"); got != "0" {
			t.Fatalf("sin la regla de ambigüedad con rama lateral X, f debía quedar en 0; obtuvo %q", got)
		}
	})

	t.Run("integración recibida antes del commit siguiente no es ambigua", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "B")

		laneGit(t, repo, "checkout", "-b", "lane/ok", b)
		l1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "L1")

		laneGit(t, repo, "checkout", "develop")
		s1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: ok %s %s", l1, b))

		// La lane recibe S1 ANTES de crear L2.
		laneGit(t, repo, "checkout", "lane/ok")
		laneGit(t, repo, "merge", "--no-ff", "-m", "recibe S1", s1)
		l2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "L2")
		l3 := commitFilesMap(t, repo, map[string]string{"g": "1\n"}, "L3")

		laneGit(t, repo, "checkout", "develop")
		_ = commitFilesMap(t, repo, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: ok %s %s", l2, b))
		dF1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "D vuelve f=1")

		mbs, err := MergeBases(ctx, repo, dF1, l3)
		if err != nil || !slices.Equal(mbs, []string{s1}) {
			t.Fatalf("MergeBases = (%v, %v), esperaba [%s]", mbs, err, s1)
		}
		if ancL2, _ := IsAncestor(ctx, repo, s1, l2); !ancL2 {
			t.Fatal("S1 debía ser ancestro de L2 (no ambiguo)")
		}
		vt, err := CreateVirtualTarget(ctx, repo, dF1, []string{l2})
		if err != nil {
			t.Fatalf("CreateVirtualTarget: %v", err)
		}
		res, err := MergeTree(ctx, repo, vt, l3)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree = (%+v, %v)", res, err)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f"); got != "1" {
			t.Errorf("f = %q, esperaba 1", got)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "g"); got != "1" {
			t.Errorf("g = %q, esperaba 1", got)
		}
	})

	t.Run("rama nacida en L1 unida al destino tras S2 (ronda 7) y merge de salida", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "B")

		laneGit(t, repo, "checkout", "-b", "lane/r7", b)
		l1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "L1")
		l2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, "L2")

		// Rama nacida en L1 que solo agrega x.
		laneGit(t, repo, "checkout", "-b", "side-l1", l1)
		xFromL1 := commitFilesMap(t, repo, map[string]string{"x": "1\n"}, "X desde L1")

		laneGit(t, repo, "checkout", "develop")
		s1 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: r7 %s %s", l1, b))
		s2 := commitFilesMap(t, repo, map[string]string{"f": "0\n"}, fmt.Sprintf("S2\n\nYoby-Lane: r7 %s %s", l2, b))
		_ = commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "D vuelve f=1")
		laneGit(t, repo, "merge", "--no-ff", "-m", "develop une rama nacida en L1", xFromL1)
		dMerge := laneGit(t, repo, "rev-parse", "HEAD")

		// La lane une L2 con S2 (limpio) y agrega g en L3.
		laneGit(t, repo, "checkout", "lane/r7")
		laneGit(t, repo, "merge", "--no-ff", "-m", "lane une S2", s2)
		l3 := commitFilesMap(t, repo, map[string]string{"g": "1\n"}, "L3")

		// Bases reales = {S2, L1} (más de una), dos marcas recibidas (S1 y S2) y ninguna pendiente.
		mbs, err := MergeBases(ctx, repo, dMerge, l3)
		if err != nil {
			t.Fatalf("MergeBases: %v", err)
		}
		if len(mbs) != 2 || !slices.Contains(mbs, s2) || !slices.Contains(mbs, l1) {
			t.Fatalf("esperaba bases {S2, L1}, obtuvo %v", mbs)
		}
		if s1Rec, _ := IsAncestor(ctx, repo, s1, l3); !s1Rec {
			t.Fatal("S1 debía estar recibida en L3")
		}
		if s2Rec, _ := IsAncestor(ctx, repo, s2, l3); !s2Rec {
			t.Fatal("S2 debía estar recibida en L3")
		}

		// Sin la guarda de bases cruzadas, merge-tree sale limpio con f=0.
		res, err := MergeTree(ctx, repo, dMerge, l3)
		if err != nil || res.HasConflicts {
			t.Fatalf("MergeTree sin guarda = (%+v, %v)", res, err)
		}
		if got := treeFileContent(t, repo, res.TreeOID, "f"); got != "0" {
			t.Fatalf("sin la guarda de bases cruzadas, f debía quedar en 0; obtuvo %q", got)
		}

		// El merge del destino en la lane también es limpio y deja f=0.
		laneGit(t, repo, "merge", "--no-ff", "-m", "lane incorpora develop", dMerge)
		fAfterMerge, err := os.ReadFile(filepath.Join(repo, "f"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(fAfterMerge)) != "0" {
			t.Fatalf("git merge develop en la lane debía dejar f=0 sin conflicto, obtuvo %q", string(fAfterMerge))
		}

		// Tras revisar y corregir f=1, queda una sola base y el resultado conserva f=1, g y x.
		l4 := commitFilesMap(t, repo, map[string]string{"f": "1\n"}, "corrige f=1 tras revisar el merge")
		mbsAfter, err := MergeBases(ctx, repo, dMerge, l4)
		if err != nil || !slices.Equal(mbsAfter, []string{dMerge}) {
			t.Fatalf("tras incorporar destino esperaba una sola base [%s], obtuvo %v (%v)", dMerge, mbsAfter, err)
		}
		resFixed, err := MergeTree(ctx, repo, dMerge, l4)
		if err != nil || resFixed.HasConflicts {
			t.Fatalf("MergeTree tras corregir f=1 = (%+v, %v)", resFixed, err)
		}
		if got := treeFileContent(t, repo, resFixed.TreeOID, "f"); got != "1" {
			t.Errorf("f = %q, esperaba 1", got)
		}
		if got := treeFileContent(t, repo, resFixed.TreeOID, "g"); got != "1" {
			t.Errorf("g = %q, esperaba 1", got)
		}
		if got := treeFileContent(t, repo, resFixed.TreeOID, "x"); got != "1" {
			t.Errorf("x = %q, esperaba 1", got)
		}
	})

	t.Run("rama compartida Y (bloqueo y salida) frente a hotfix B con bases cruzadas y solo pendientes", func(t *testing.T) {
		// Parte 1: rama compartida Y nacida antes de S1.
		repoY := initLaneTestRepo(t, "develop")
		b := commitFilesMap(t, repoY, map[string]string{"base.txt": "0\n"}, "B")

		laneGit(t, repoY, "checkout", "-b", "shared-y", b)
		y1 := commitFilesMap(t, repoY, map[string]string{"y.txt": "1\n"}, "Y1")

		laneGit(t, repoY, "checkout", "-b", "lane/con-y", b)
		l1 := commitFilesMap(t, repoY, map[string]string{"a.txt": "1\n"}, "L1")

		laneGit(t, repoY, "checkout", "develop")
		s1 := commitFilesMap(t, repoY, map[string]string{"a.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: con-y %s %s", l1, b))
		laneGit(t, repoY, "merge", "--no-ff", "-m", "develop une Y", y1)
		dY := laneGit(t, repoY, "rev-parse", "HEAD")

		laneGit(t, repoY, "checkout", "lane/con-y")
		laneGit(t, repoY, "merge", "--no-ff", "-m", "lane une S1", s1)
		laneGit(t, repoY, "merge", "--no-ff", "-m", "lane une Y", y1)
		l2 := commitFilesMap(t, repoY, map[string]string{"b.txt": "1\n"}, "L2")

		// Bloqueo de más: 2 bases {S1, Y1} y 1 marca recibida (S1).
		mbsY, err := MergeBases(ctx, repoY, dY, l2)
		if err != nil {
			t.Fatalf("MergeBases(D_Y, L2): %v", err)
		}
		if len(mbsY) != 2 || !slices.Contains(mbsY, s1) || !slices.Contains(mbsY, y1) {
			t.Fatalf("esperaba bases {S1, Y1}, obtuvo %v", mbsY)
		}
		if s1Rec, _ := IsAncestor(ctx, repoY, s1, l2); !s1Rec {
			t.Fatal("S1 debía ser marca recibida en L2")
		}

		// Salida: incorporar develop actual. Siguen existiendo varios ancestros comunes (S1, Y1, B, D_Y),
		// pero merge-base --all devuelve una sola base [D_Y] y la integración queda limpia.
		laneGit(t, repoY, "merge", "--no-ff", "-m", "lane incorpora develop actual", dY)
		l3 := laneGit(t, repoY, "rev-parse", "HEAD")
		mbsYAfter, err := MergeBases(ctx, repoY, dY, l3)
		if err != nil || !slices.Equal(mbsYAfter, []string{dY}) {
			t.Fatalf("tras incorporar destino esperaba una sola base [%s], obtuvo %v (%v)", dY, mbsYAfter, err)
		}
		resY, err := MergeTree(ctx, repoY, dY, l3)
		if err != nil || resY.HasConflicts {
			t.Fatalf("MergeTree salida de Y = (%+v, %v)", resY, err)
		}
		if got := treeFileContent(t, repoY, resY.TreeOID, "b.txt"); got != "1" {
			t.Errorf("b.txt = %q, esperaba 1", got)
		}

		// Parte 2: hotfix del caso B con bases cruzadas entre release y destino, y solo marcas pendientes.
		repoB := initLaneTestRepo(t, "develop")
		b0 := commitFilesMap(t, repoB, map[string]string{"base.txt": "0\n"}, "B0")

		laneGit(t, repoB, "checkout", "-b", "m-left", b0)
		m1 := commitFilesMap(t, repoB, map[string]string{"m1.txt": "1\n"}, "M1")
		laneGit(t, repoB, "checkout", "-b", "m-right", b0)
		m2 := commitFilesMap(t, repoB, map[string]string{"m2.txt": "1\n"}, "M2")

		// release une M1 y M2 y diverge en shared.txt.
		laneGit(t, repoB, "checkout", "-b", "release", m1)
		laneGit(t, repoB, "merge", "--no-ff", "-m", "release une M2", m2)
		r2 := commitFilesMap(t, repoB, map[string]string{"shared.txt": "release\n"}, "R2")

		// develop une M2 y M1 y diverge en shared.txt.
		laneGit(t, repoB, "checkout", "-B", "develop", m2)
		laneGit(t, repoB, "merge", "--no-ff", "-m", "develop une M1", m1)
		_ = commitFilesMap(t, repoB, map[string]string{"shared.txt": "develop\n"}, "D2")

		// hotfix lineal desde R2: H1, H2, H3.
		laneGit(t, repoB, "checkout", "-b", "lane/hotfix", r2)
		h1 := commitFilesMap(t, repoB, map[string]string{"h1.txt": "1\n"}, "H1")
		h2 := commitFilesMap(t, repoB, map[string]string{"h2.txt": "1\n"}, "H2")
		h3 := commitFilesMap(t, repoB, map[string]string{"h3.txt": "1\n"}, "H3")

		// develop integra H1 y H2 (marcas pendientes: ninguna está en la lane) y luego cambia h1.txt y h2.txt.
		laneGit(t, repoB, "checkout", "develop")
		s1B := commitFilesMap(t, repoB, map[string]string{"h1.txt": "1\n"}, fmt.Sprintf("S1\n\nYoby-Lane: hotfix %s %s", h1, r2))
		s2B := commitFilesMap(t, repoB, map[string]string{"h2.txt": "1\n"}, fmt.Sprintf("S2\n\nYoby-Lane: hotfix %s %s", h2, r2))
		devTip := commitFilesMap(t, repoB, map[string]string{"h1.txt": "dev-h1\n", "h2.txt": "dev-h2\n"}, "develop cambia h1 y h2")

		// Hay 2 bases {M1, M2}, ambas ancestros de R2, y 0 marcas recibidas (solo pendientes) -> NO bloquea.
		mbsB, err := MergeBases(ctx, repoB, devTip, h3)
		if err != nil {
			t.Fatalf("MergeBases caso B cruzado: %v", err)
		}
		if len(mbsB) != 2 || !slices.Contains(mbsB, m1) || !slices.Contains(mbsB, m2) {
			t.Fatalf("esperaba 2 bases cruzadas {M1, M2}, obtuvo %v", mbsB)
		}
		for _, mb := range mbsB {
			if anc, err := IsAncestor(ctx, repoB, mb, r2); err != nil || !anc {
				t.Fatalf("base cruzada %s debía ser ancestro de R2 (%v, %v)", mb, anc, err)
			}
		}
		if s1Rec, _ := IsAncestor(ctx, repoB, s1B, h3); s1Rec {
			t.Fatal("S1 no debía ser recibida en H3")
		}
		if s2Rec, _ := IsAncestor(ctx, repoB, s2B, h3); s2Rec {
			t.Fatal("S2 no debía ser recibida en H3")
		}
		vtB, err := CreateVirtualTarget(ctx, repoB, devTip, []string{r2, h1, h2})
		if err != nil {
			t.Fatalf("CreateVirtualTarget caso B cruzado: %v", err)
		}
		resB, err := MergeTree(ctx, repoB, vtB, h3)
		if err != nil || resB.HasConflicts {
			t.Fatalf("MergeTree caso B cruzado = (%+v, %v)", resB, err)
		}
		if got := treeFileContent(t, repoB, resB.TreeOID, "h3.txt"); got != "1" {
			t.Errorf("h3.txt = %q, esperaba 1", got)
		}
		if got := treeFileContent(t, repoB, resB.TreeOID, "h1.txt"); got != "dev-h1" {
			t.Errorf("h1.txt = %q, esperaba dev-h1", got)
		}
		if got := treeFileContent(t, repoB, resB.TreeOID, "shared.txt"); got != "develop" {
			t.Errorf("shared.txt = %q, esperaba develop", got)
		}
	})
}

func TestLaneGitlinksCollisionsAndIdentity(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	t.Run("gitlinks agregados, movidos y agregado-y-quitado", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		base := commitFilesMap(t, repo, map[string]string{"a.txt": "1\n"}, "base")
		otherCommit := commitFilesMap(t, repo, map[string]string{"a.txt": "2\n"}, "c2")

		// Submódulo agregado en la lane.
		laneGit(t, repo, "checkout", "-b", "lane/sub", base)
		laneGit(t, repo, "update-index", "--add", "--cacheinfo", fmt.Sprintf("160000,%s,vendor/lib", base))
		laneGit(t, repo, "commit", "-m", "agrega submódulo")
		subAddedTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}
		links, err := FindGitlinks(ctx, repo, base, subAddedTree)
		if err != nil || !slices.Equal(links, []string{"vendor/lib"}) {
			t.Fatalf("FindGitlinks agregado = (%v, %v), esperaba [vendor/lib]", links, err)
		}

		// Submódulo quitado después dentro de la misma lane: no debe aparecer en el árbol final.
		laneGit(t, repo, "rm", "--cached", "vendor/lib")
		laneGit(t, repo, "commit", "-m", "quita submódulo")
		subRemovedTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}
		links, err = FindGitlinks(ctx, repo, base, subRemovedTree)
		if err != nil || len(links) != 0 {
			t.Fatalf("submódulo agregado y quitado no debía aparecer: (%v, %v)", links, err)
		}

		// Submódulo movido entre commits.
		laneGit(t, repo, "checkout", "develop")
		laneGit(t, repo, "update-index", "--add", "--cacheinfo", fmt.Sprintf("160000,%s,vendor/lib", base))
		laneGit(t, repo, "commit", "-m", "destino con submódulo")
		devWithSub := laneGit(t, repo, "rev-parse", "HEAD")

		laneGit(t, repo, "checkout", "-b", "lane/sub-move", devWithSub)
		laneGit(t, repo, "update-index", "--cacheinfo", fmt.Sprintf("160000,%s,vendor/lib", otherCommit))
		laneGit(t, repo, "commit", "-m", "mueve submódulo")
		movedTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}
		links, err = FindGitlinks(ctx, repo, devWithSub, movedTree)
		if err != nil || !slices.Equal(links, []string{"vendor/lib"}) {
			t.Fatalf("FindGitlinks movido = (%v, %v), esperaba [vendor/lib]", links, err)
		}
	})

	t.Run("colisiones en disco: slot/, padre no directorio, ignorados y src/ compatible", func(t *testing.T) {
		repo := initLaneTestRepo(t, "develop")
		base := commitFilesMap(t, repo, map[string]string{
			".gitignore": "local.log\nslot/\npfile\nnode_modules/\n*.ignored\n",
			"src/old.go": "package src\n",
			"swap":       "soy archivo rastreado\n",
			"tdir/a.txt": "rastreado en dir\n",
		}, "base")

		// 1. Compatible: agrega src/nuevo.go y reemplaza el archivo rastreado `swap` por `swap/child.go`,
		//    con src/ existente y node_modules/ ignorado.
		laneGit(t, repo, "checkout", "-b", "lane/ok", base)
		laneGit(t, repo, "rm", "swap")
		commitFilesMap(t, repo, map[string]string{
			"src/nuevo.go":  "package src\n",
			"swap/child.go": "package swap\n",
		}, "agrega en src y reemplaza swap")
		okTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}

		// 2. Colisión: archivo `slot` contra directorio ignorado `slot/`.
		laneGit(t, repo, "checkout", "-b", "lane/slot", base)
		writeRepoFiles(t, repo, map[string]string{"slot": "soy archivo\n"})
		laneGit(t, repo, "add", "-f", "slot")
		laneGit(t, repo, "commit", "-m", "agrega slot")
		slotTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}

		// 3. Colisión: padre ignorado que no es directorio (`pfile` archivo ignorado, lane agrega `pfile/sub.go`).
		laneGit(t, repo, "checkout", "-b", "lane/pfile", base)
		writeRepoFiles(t, repo, map[string]string{"pfile/sub.go": "package pfile\n"})
		laneGit(t, repo, "add", "-f", "pfile/sub.go")
		laneGit(t, repo, "commit", "-m", "agrega pfile/sub.go")
		pfileTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}

		// 4. Colisión: archivo ignorado `local.log` y archivo sin rastrear `untracked.txt`.
		laneGit(t, repo, "checkout", "-b", "lane/files", base)
		writeRepoFiles(t, repo, map[string]string{
			"local.log":     "rastreable\n",
			"untracked.txt": "rastreable\n",
		})
		laneGit(t, repo, "add", "-f", "local.log", "untracked.txt")
		laneGit(t, repo, "commit", "-m", "agrega local.log y untracked.txt")
		filesTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}

		// 5. Colisión: directorio rastreado `tdir/` reemplazado por archivo `tdir` cuando contiene `tdir/extra.ignored`.
		laneGit(t, repo, "checkout", "-b", "lane/tdir", base)
		laneGit(t, repo, "rm", "-r", "tdir")
		writeRepoFiles(t, repo, map[string]string{"tdir": "ahora soy archivo\n"})
		laneGit(t, repo, "add", "tdir")
		laneGit(t, repo, "commit", "-m", "reemplaza tdir por archivo")
		tdirTree, err := ResolveTree(ctx, repo, laneGit(t, repo, "rev-parse", "HEAD"))
		if err != nil {
			t.Fatal(err)
		}

		laneGit(t, repo, "checkout", "develop")
		// Preparar el disco del destino: node_modules/ ignorado, slot/ directorio ignorado con contenido,
		// pfile archivo regular ignorado, local.log ignorado, untracked.txt sin rastrear, y tdir/extra.ignored.
		writeRepoFiles(t, repo, map[string]string{
			"node_modules/pkg/index.js": "module.exports = {}\n",
			"slot/contenido.txt":        "conservame\n",
			"pfile":                     "no soy directorio\n",
			"local.log":                 "log local\n",
			"untracked.txt":             "sin rastrear\n",
			"tdir/extra.ignored":        "ignorado dentro de dir rastreado\n",
		})

		if cols, err := CheckTargetCollisions(ctx, repo, base, okTree); err != nil || len(cols) != 0 {
			t.Fatalf("src/ existente, swap rastreado y node_modules/ ignorado no debían colisionar: (%v, %v)", cols, err)
		}
		if cols, err := CheckTargetCollisions(ctx, repo, base, slotTree); err != nil || !slices.Equal(cols, []string{"slot"}) {
			t.Fatalf("slot contra directorio ignorado slot/ = (%v, %v), esperaba [slot]", cols, err)
		}
		if cols, err := CheckTargetCollisions(ctx, repo, base, pfileTree); err != nil || !slices.Equal(cols, []string{"pfile"}) {
			t.Fatalf("padre ignorado no directorio = (%v, %v), esperaba [pfile]", cols, err)
		}
		if cols, err := CheckTargetCollisions(ctx, repo, base, filesTree); err != nil || !slices.Equal(cols, []string{"local.log", "untracked.txt"}) {
			t.Fatalf("ignorados y sin rastrear = (%v, %v), esperaba [local.log untracked.txt]", cols, err)
		}
		if cols, err := CheckTargetCollisions(ctx, repo, base, tdirTree); err != nil || !slices.Equal(cols, []string{"tdir/extra.ignored"}) {
			t.Fatalf("archivo sobre directorio rastreado con ignorado = (%v, %v), esperaba [tdir/extra.ignored]", cols, err)
		}
	})

	t.Run("identidad de autor inválida con committer válido", func(t *testing.T) {
		isolateGitConfig(t, false)
		repo := initLaneTestRepo(t, "develop")
		laneGit(t, repo, "config", "user.useConfigOnly", "true")
		laneGit(t, repo, "config", "committer.name", "Committer Valido")
		laneGit(t, repo, "config", "committer.email", "committer@example.test")
		laneGit(t, repo, "config", "author.name", "")
		laneGit(t, repo, "config", "author.email", "author@example.test")

		if err := CheckCommitIdentity(ctx, repo); !errors.Is(err, ErrMissingIdentity) {
			t.Fatalf("CheckCommitIdentity con autor inválido = %v, esperaba ErrMissingIdentity", err)
		}

		// Ahora autor válido y committer inválido.
		laneGit(t, repo, "config", "author.name", "Autor Valido")
		laneGit(t, repo, "config", "committer.name", "")
		if err := CheckCommitIdentity(ctx, repo); !errors.Is(err, ErrMissingIdentity) {
			t.Fatalf("CheckCommitIdentity con committer inválido = %v, esperaba ErrMissingIdentity", err)
		}

		// Ambos válidos.
		laneGit(t, repo, "config", "committer.name", "Committer Valido")
		if err := CheckCommitIdentity(ctx, repo); err != nil {
			t.Fatalf("CheckCommitIdentity con ambos válidos falló: %v", err)
		}
	})
}

func TestLaneReadsAndVirtualTargetHaveNoSideEffectsAndNeedNoUserIdentity(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()

	repo := initLaneTestRepo(t, "develop")
	b := commitFilesMap(t, repo, map[string]string{
		"a.txt": "base\n",
		"c.txt": "base\n",
	}, "B")

	laneGit(t, repo, "checkout", "-b", "lane/clean", b)
	lClean := commitFilesMap(t, repo, map[string]string{"clean.txt": "1\n"}, "L clean")

	laneGit(t, repo, "checkout", "-b", "lane/conflict", b)
	lConflict := commitFilesMap(t, repo, map[string]string{"c.txt": "lane\n"}, "L conflict")

	laneGit(t, repo, "checkout", "develop")
	devOID := commitFilesMap(t, repo, map[string]string{"c.txt": "destino\n"}, "D conflict")
	laneGit(t, repo, "config", LaneBaseConfigKey("lane/clean"), b)

	// Sin identidad de usuario, con useConfigOnly y gpgSign activos, y con el checkout sucio.
	laneGit(t, repo, "config", "user.useConfigOnly", "true")
	laneGit(t, repo, "config", "commit.gpgSign", "true")
	laneGit(t, repo, "config", "gpg.program", "false")
	writeRepoFiles(t, repo, map[string]string{"a.txt": "sucio sin commit\n"})

	watch := []string{"a.txt", "c.txt"}
	before := captureRepoSnapshot(t, repo, watch)

	// Ejecutar todas las lecturas + destino virtual + merge-tree (limpio y con conflicto).
	if _, _, err := ReadLaneBase(ctx, repo, "lane/clean"); err != nil {
		t.Fatalf("ReadLaneBase: %v", err)
	}
	if _, _, err := ReadBranchCreationBase(ctx, repo, "refs/heads/lane/clean"); err != nil {
		t.Fatalf("ReadBranchCreationBase: %v", err)
	}
	if _, _, err := ReadHeadSymbolicRef(ctx, repo); err != nil {
		t.Fatalf("ReadHeadSymbolicRef: %v", err)
	}
	if _, _, err := ReadOriginDefaultBranch(ctx, repo); err != nil {
		t.Fatalf("ReadOriginDefaultBranch: %v", err)
	}
	if _, err := MergeBases(ctx, repo, devOID, lClean); err != nil {
		t.Fatalf("MergeBases: %v", err)
	}
	if _, err := IsAncestor(ctx, repo, b, devOID); err != nil {
		t.Fatalf("IsAncestor: %v", err)
	}
	if _, err := ListMergeCommits(ctx, repo, lClean, []string{devOID, b}); err != nil {
		t.Fatalf("ListMergeCommits: %v", err)
	}
	if _, err := ListCommits(ctx, repo, lClean, []string{devOID, b}); err != nil {
		t.Fatalf("ListCommits: %v", err)
	}
	if _, err := ListLaneMarks(ctx, repo, devOID, b, "clean"); err != nil {
		t.Fatalf("ListLaneMarks: %v", err)
	}

	// Destino virtual sin identidad de usuario: caso limpio.
	vtClean, err := CreateVirtualTarget(ctx, repo, devOID, []string{b})
	if err != nil {
		t.Fatalf("CreateVirtualTarget sin identidad (limpio): %v", err)
	}
	resClean, err := MergeTree(ctx, repo, vtClean, lClean)
	if err != nil || resClean.HasConflicts {
		t.Fatalf("MergeTree limpio sin identidad = (%+v, %v)", resClean, err)
	}
	if _, err := DiffTreeNameStatus(ctx, repo, devOID, resClean.TreeOID); err != nil {
		t.Fatalf("DiffTreeNameStatus: %v", err)
	}
	if _, err := FindGitlinks(ctx, repo, devOID, resClean.TreeOID); err != nil {
		t.Fatalf("FindGitlinks: %v", err)
	}
	if _, err := CheckTargetCollisions(ctx, repo, devOID, resClean.TreeOID); err != nil {
		t.Fatalf("CheckTargetCollisions: %v", err)
	}

	// Destino virtual sin identidad de usuario: caso con conflicto.
	vtConflict, err := CreateVirtualTarget(ctx, repo, devOID, []string{b})
	if err != nil {
		t.Fatalf("CreateVirtualTarget sin identidad (conflicto): %v", err)
	}
	resConflict, err := MergeTree(ctx, repo, vtConflict, lConflict)
	if err != nil || !resConflict.HasConflicts {
		t.Fatalf("MergeTree conflicto sin identidad = (%+v, %v)", resConflict, err)
	}

	// CheckCommitIdentity debe detectar la falta de identidad sin tocar nada.
	if err := CheckCommitIdentity(ctx, repo); !errors.Is(err, ErrMissingIdentity) {
		t.Fatalf("CheckCommitIdentity = %v, esperaba ErrMissingIdentity", err)
	}

	// Ninguna operación de lectura, destino virtual o merge-tree debió alterar refs, índice, checkout ni config.
	assertRepoSnapshotUnchanged(t, repo, before, watch)

	// M2: tras `git add local.txt` (invalida cache-tree), WriteIndexTree no debe
	// alterar ni un solo byte de `.git/index`.
	if err := os.WriteFile(filepath.Join(repo, "local.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	laneGit(t, repo, "add", "local.txt")
	beforeStaged := captureRepoSnapshot(t, repo, append(watch, "local.txt"))
	if _, err := WriteIndexTree(ctx, repo); err != nil {
		t.Fatalf("WriteIndexTree tras git add: %v", err)
	}
	assertRepoSnapshotUnchanged(t, repo, beforeStaged, append(watch, "local.txt"))

	// R2-M3: LookupRef distingue ausencia real (exit 2) de una ref truncada ("invalid")
	// o simbólica colgante (ambas deben devolver error, no absent=false).
	if oid, ok, err := LookupRef(ctx, repo, "refs/heads/lane/no-existe"); err != nil || ok || oid != "" {
		t.Fatalf("ref ausente debía devolver (\"\", false, nil), obtuvo (%q, %v, %v)", oid, ok, err)
	}
	badRef := filepath.Join(repo, ".git", "refs", "heads", "lane", "rota")
	if err := os.MkdirAll(filepath.Dir(badRef), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badRef, []byte("invalid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LookupRef(ctx, repo, "refs/heads/lane/rota"); err == nil {
		t.Fatalf("R2-M3: LookupRef debía devolver error ante una ref truncada a 'invalid'")
	}
	danglingRef := filepath.Join(repo, ".git", "refs", "heads", "lane", "colgante")
	if err := os.WriteFile(danglingRef, []byte("ref: refs/heads/inexistente\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LookupRef(ctx, repo, "refs/heads/lane/colgante"); err == nil {
		t.Fatalf("R2-M3: LookupRef debía devolver error ante una ref simbólica colgante")
	}

	// R2-A1 / R3-A1: extractLockedRef clasifica el bloqueo con la ruta exacta respecto del gitdir verificado.
	if got, ok := extractLockedRef("fatal: cannot lock ref 'refs/heads/develop2': File exists.", "/tmp/r/.git"); !ok || got != "refs/heads/develop2" {
		t.Fatalf("extractLockedRef directo = (%q, %v), esperaba refs/heads/develop2", got, ok)
	}
	if got, ok := extractLockedRef("fatal: update_ref failed for ref 'HEAD': cannot lock ref 'HEAD': Unable to create '/tmp/r/.git/refs/heads/develop2.lock': File exists.", "/tmp/r/.git"); !ok || got != "refs/heads/develop2" {
		t.Fatalf("extractLockedRef vía HEAD = (%q, %v), esperaba refs/heads/develop2", got, ok)
	}
	if got, ok := extractLockedRef("fatal: update_ref failed for ref 'HEAD': cannot lock ref 'HEAD': Unable to create '/proc/self/fd/3/refs/heads/topic/refs/heads/develop.lock': File exists.", "/proc/self/fd/3"); !ok || got != "refs/heads/topic/refs/heads/develop" {
		t.Fatalf("R3-A1: extractLockedRef no debía recortar topic/refs/heads/develop, obtuvo (%q, %v)", got, ok)
	}
	if _, ok := extractLockedRef("fatal: update_ref failed for ref 'HEAD': cannot lock ref 'HEAD': Unable to create '/otro/repo/.git/refs/heads/develop.lock': File exists.", "/tmp/r/.git"); ok {
		t.Fatalf("R3-A1: extractLockedRef debía rechazar un lock fuera del gitdir verificado")
	}
	if _, ok := extractLockedRef("fatal: update_ref failed for ref 'HEAD': cannot lock ref 'HEAD': Unable to create '/tmp/r/.git/refs/heads/develop.lock': File exists."); ok {
		t.Fatalf("R3-A1: extractLockedRef vía HEAD sin gitdir verificado debía rechazarse")
	}
	if _, ok := extractLockedRef("fatal: cannot lock ref 'HEAD': Unable to create '/tmp/r/.git/HEAD.lock': File exists.", "/tmp/r/.git"); ok {
		t.Fatalf("extractLockedRef debía rechazar HEAD.lock sin ref concreta")
	}
	if _, ok := extractLockedRef("fatal: cannot lock ref 'refs/heads/a': x\nfatal: cannot lock ref 'refs/heads/b': y", "/tmp/r/.git"); ok {
		t.Fatalf("extractLockedRef debía rechazar múltiples refs distintas")
	}
	if _, ok := extractLockedRef("fatal: cannot lock ref 'HEAD': Unable to create '/tmp/r/.git/refs/heads/develop.lock'\nUnable to create '/tmp/r/.git/refs/heads/other.lock'", "/tmp/r/.git"); ok {
		t.Fatalf("R3-A1: extractLockedRef debía rechazar múltiples Unable to create en el mismo bloque")
	}
	// R4-A1: rama con apóstrofo (`develop.lock'foo`) y formato directo con ruta ajena o duplicada.
	if _, ok := extractLockedRef("fatal: update_ref failed for ref 'HEAD': cannot lock ref 'HEAD': Unable to create '/proc/self/fd/3/refs/heads/develop.lock'foo.lock': File exists.", "/proc/self/fd/3"); ok {
		t.Fatalf("R4-A1: extractLockedRef no debía confundir develop.lock'foo.lock con develop.lock")
	}
	if _, ok := extractLockedRef("fatal: cannot lock ref 'refs/heads/develop': Unable to create '/otro/repo/.git/refs/heads/develop.lock': File exists.", "/proc/self/fd/3"); ok {
		t.Fatalf("R4-A1: formato directo con ruta fuera del gitdir verificado debía rechazarse")
	}
	if _, ok := extractLockedRef("fatal: cannot lock ref 'refs/heads/develop': Unable to create '/proc/self/fd/3/refs/heads/develop.lock': File exists.\nUnable to create '/proc/self/fd/3/refs/heads/other.lock': File exists.", "/proc/self/fd/3"); ok {
		t.Fatalf("R4-A1: formato directo con dos Unable to create debía rechazarse")
	}
	if got, ok := extractLockedRef("fatal: cannot lock ref 'refs/heads/develop': Unable to create '/proc/self/fd/3/refs/heads/develop.lock': File exists.", "/proc/self/fd/3"); !ok || got != "refs/heads/develop" {
		t.Fatalf("R4-A1: formato directo coherente debía aceptarse, obtuvo (%q, %v)", got, ok)
	}
	if _, ok := extractLockedRef("Unable to create '/proc/self/fd/3/refs/heads/other.lock': File exists.\nfatal: cannot lock ref 'refs/heads/develop': File exists.", "/proc/self/fd/3"); ok {
		t.Fatalf("R4-A1: Unable to create huérfano previo debía rechazarse")
	}
	// R5-B1: línea directa repetida dos veces idénticas debe rechazarse por unicidad global.
	if _, ok := extractLockedRef(
		"fatal: cannot lock ref 'refs/heads/develop': Unable to create '/proc/self/fd/3/refs/heads/develop.lock': File exists.\n"+
			"fatal: cannot lock ref 'refs/heads/develop': Unable to create '/proc/self/fd/3/refs/heads/develop.lock': File exists.",
		"/proc/self/fd/3",
	); ok {
		t.Fatalf("R5-B1: dos líneas directas repetidas con Unable to create debían rechazarse")
	}

	// R3-A3 y R4-A2: UpdateRefCASIfHead y VerifyHeadLocked retienen los locks bajo prepare.
	casRepo := initLaneTestRepo(t, "develop")
	casBase := commitFilesMap(t, casRepo, map[string]string{"a.txt": "1\n"}, "base")
	laneGit(t, casRepo, "branch", "other", casBase)
	laneGit(t, casRepo, "checkout", "-b", "lane/tmp", casBase)
	casNew := commitFilesMap(t, casRepo, map[string]string{"a.txt": "2\n"}, "nuevo")
	laneGit(t, casRepo, "checkout", "other")
	if err := UpdateRefCASIfHead(ctx, casRepo, "refs/heads/develop", casNew, casBase, nil); err == nil {
		t.Fatalf("R3-A3: UpdateRefCASIfHead debía abortar cuando HEAD está en other")
	}
	if got := laneGit(t, casRepo, "rev-parse", "refs/heads/develop"); got != casBase {
		t.Fatalf("R3-A3: develop no debía avanzar tras abortar bajo prepare: %q vs %q", got, casBase)
	}
	laneGit(t, casRepo, "checkout", "develop")
	if err := UpdateRefCASIfHead(ctx, casRepo, "refs/heads/develop", casNew, casBase, nil); err != nil {
		t.Fatalf("R3-A3: UpdateRefCASIfHead en develop debía confirmar: %v", err)
	}
	if got := laneGit(t, casRepo, "rev-parse", "refs/heads/develop"); got != casNew {
		t.Fatalf("R3-A3: develop debía avanzar a %q, obtuvo %q", casNew, got)
	}

	// R4-A2: VerifyHeadLocked bloquea HEAD.lock y develop.lock impidiendo `git switch other` bajo prepare.
	var switchBlocked bool
	vRef, vSym, vErr := VerifyHeadLocked(ctx, casRepo, casNew, func(context.Context) error {
		cmd := exec.Command("git", "-C", casRepo, "switch", "other")
		if err := cmd.Run(); err != nil {
			switchBlocked = true
		}
		return nil
	})
	if vErr != nil || !vSym || vRef != "refs/heads/develop" {
		t.Fatalf("R4-A2: VerifyHeadLocked = (%q, %v, %v), esperaba refs/heads/develop", vRef, vSym, vErr)
	}
	if !switchBlocked {
		t.Fatalf("R4-A2: git switch other debía quedar bloqueado por HEAD.lock bajo VerifyHeadLocked")
	}
	if _, err := os.Stat(filepath.Join(casRepo, ".git", "HEAD.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("R4-A2: HEAD.lock debía limpiarse tras abortar VerifyHeadLocked")
	}
	if _, _, err := VerifyHeadLocked(ctx, casRepo, casBase, nil); err == nil {
		t.Fatalf("R4-A2: VerifyHeadLocked debía fallar si HEAD no coincide con expectedOID")
	}

	// R5-A2: si el proceso `git update-ref --stdin` muere por SIGTERM antes de `abort: ok`,
	// VerifyHeadLocked debe devolver error y no aceptar el cierre.
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shimBin := t.TempDir()
	pidFile := filepath.Join(shimBin, "updateref.pid")
	shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" update-ref --stdin"*)
    exec 9<&0
    %q "$@" <&9 &
    pid=$!
    printf '%%s' "$pid" > %q
    wait "$pid"
    exit $?
    ;;
esac
exec %q "$@"
`, realGit, pidFile, realGit)
	if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	callbackRan := false
	if _, _, err := VerifyHeadLocked(ctx, casRepo, casNew, func(context.Context) error {
		callbackRan = true
		if _, statErr := os.Stat(filepath.Join(casRepo, ".git", "HEAD.lock")); statErr != nil {
			return fmt.Errorf("esperaba HEAD.lock activo bajo prepare: %w", statErr)
		}
		rawPID, rErr := os.ReadFile(pidFile)
		if rErr != nil {
			return fmt.Errorf("leer pid de update-ref: %w", rErr)
		}
		pid, pErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
		if pErr != nil {
			return fmt.Errorf("parsear pid %q: %w", string(rawPID), pErr)
		}
		_ = syscall.Kill(pid, syscall.SIGTERM)
		// Esperar a que desaparezca HEAD.lock tras SIGTERM.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, statErr := os.Stat(filepath.Join(casRepo, ".git", "HEAD.lock")); errors.Is(statErr, os.ErrNotExist) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil
	}); err == nil {
		t.Fatalf("R5-A2: VerifyHeadLocked debía fallar cuando git update-ref muere por SIGTERM sin abort: ok")
	}
	if !callbackRan {
		t.Fatalf("R5-A2: el callback bajo prepare debía haberse ejecutado antes de SIGTERM")
	}
}

// Trabajo en riesgo de un repositorio antes de borrar el workspace (ADR-0033).
func TestReviewCheckoutAndRefs(t *testing.T) {
	requireHostGitRelativeWorktrees(t)
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	// pushed devuelve un repositorio con un commit que ya está en su remoto.
	pushed := func(t *testing.T) string {
		t.Helper()
		repo := initLaneTestRepo(t, "main")
		commitFilesMap(t, repo, map[string]string{"a.txt": "v1\n", ".gitignore": "node_modules/\n.env\n"}, "c1")
		origin := filepath.Join(t.TempDir(), "origin.git")
		laneGit(t, repo, "init", "-q", "--bare", origin)
		laneGit(t, repo, "remote", "add", "origin", origin)
		laneGit(t, repo, "push", "-q", "origin", "main")
		return repo
	}
	checkout := func(t *testing.T, dir string) CheckoutReview {
		t.Helper()
		res, err := ReviewCheckout(ctx, dir)
		if err != nil {
			t.Fatalf("ReviewCheckout: %v", err)
		}
		return res
	}
	refs := func(t *testing.T, dir string) RefsReview {
		t.Helper()
		res, err := ReviewRefs(ctx, dir)
		if err != nil {
			t.Fatalf("ReviewRefs: %v", err)
		}
		return res
	}
	// incomplete exige que la revisión falle sin que parezca del relevo.
	incomplete := func(t *testing.T, err error, want string) {
		t.Helper()
		if err == nil || errors.Is(err, ErrRelay) || !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, esperaba uno con %q", err, want)
		}
	}

	t.Run("limpio y subido", func(t *testing.T) {
		repo := pushed(t)
		res := checkout(t, repo)
		if res.Changes != 0 || res.Hidden != 0 || res.Ignored != 0 || res.Detached || res.Branch == "" || res.CommonDir != filepath.Join(repo, ".git") {
			t.Fatalf("checkout = %+v", res)
		}
		if r := refs(t, repo); len(r.Unpushed) != 0 || r.Stashes != 0 || len(r.Worktrees) != 1 {
			t.Fatalf("refs = %+v", r)
		}
	})

	t.Run("cambios, ignorados y archivos ocultos en el índice", func(t *testing.T) {
		repo := pushed(t)
		commitFilesMap(t, repo, map[string]string{"b.txt": "b\n"}, "c2")
		laneGit(t, repo, "push", "-q", "origin", "main")
		laneGit(t, repo, "config", "status.showUntrackedFiles", "no")
		laneGit(t, repo, "update-index", "--assume-unchanged", "b.txt")
		writeRepoFiles(t, repo, map[string]string{
			"a.txt": "v2\n", "nuevo/x": "x", "nuevo/y": "y", "b.txt": "oculto\n",
			"node_modules/p": "1", "node_modules/q": "2", ".env": "SECRETO=1\n",
		})
		res := checkout(t, repo)
		// node_modules/ entera es una entrada.
		if res.Changes != 3 || res.Hidden != 1 || res.Ignored != 2 {
			t.Fatalf("checkout = %+v", res)
		}
	})

	t.Run("commits de cada rama, stashes y etiqueta sin rama", func(t *testing.T) {
		repo := pushed(t)
		laneGit(t, repo, "switch", "-q", "-c", "arreglo-login")
		commitFilesMap(t, repo, map[string]string{"c.txt": "1"}, "c2")
		commitFilesMap(t, repo, map[string]string{"c.txt": "2"}, "c3")
		laneGit(t, repo, "switch", "-q", "-c", "descartada", "main")
		commitFilesMap(t, repo, map[string]string{"d.txt": "1"}, "c4")
		laneGit(t, repo, "tag", "vieja")
		laneGit(t, repo, "switch", "-q", "main")
		laneGit(t, repo, "branch", "-q", "-D", "descartada")
		for _, v := range []string{"uno\n", "dos\n"} {
			writeRepoFiles(t, repo, map[string]string{"a.txt": v})
			laneGit(t, repo, "stash", "-q")
		}
		r := refs(t, repo)
		if !slices.Equal(r.Unpushed, []UnpushedBranch{{Branch: "arreglo-login", Commits: 2}}) || r.Stashes != 2 {
			t.Fatalf("refs = %+v", r)
		}
		// Un stash sin su registro sigue contando.
		if err := os.Remove(filepath.Join(repo, ".git", "logs", "refs", "stash")); err != nil {
			t.Fatal(err)
		}
		if r := refs(t, repo); r.Stashes != 1 {
			t.Fatalf("stash sin registro: %+v", r)
		}
	})

	t.Run("sin remoto y sin commits", func(t *testing.T) {
		repo := initLaneTestRepo(t, "main")
		if res := checkout(t, repo); res.Changes != 0 || res.Detached {
			t.Fatalf("sin commits: %+v", res)
		}
		if r := refs(t, repo); len(r.Unpushed) != 0 {
			t.Fatalf("sin commits: %+v", r)
		}
		commitFilesMap(t, repo, map[string]string{"a.txt": "v1\n"}, "c1")
		if r := refs(t, repo); !slices.Equal(r.Unpushed, []UnpushedBranch{{Branch: "main", Commits: 1}}) {
			t.Fatalf("sin remoto: %+v", r)
		}
	})

	t.Run("HEAD separado", func(t *testing.T) {
		repo := pushed(t)
		laneGit(t, repo, "switch", "-q", "--detach")
		if res := checkout(t, repo); !res.Detached || res.DetachedUnpushed != 0 || res.Branch != "" {
			t.Fatalf("en un commit subido: %+v", res)
		}
		commitFilesMap(t, repo, map[string]string{"s.txt": "1"}, "suelto")
		if res := checkout(t, repo); !res.Detached || res.DetachedUnpushed != 1 {
			t.Fatalf("con un commit propio: %+v", res)
		}
		if r := refs(t, repo); len(r.Unpushed) != 0 {
			t.Fatalf("refs = %+v", r)
		}
	})

	t.Run("rama usada por un worktree", func(t *testing.T) {
		repo := pushed(t)
		wt := filepath.Join(filepath.Dir(repo), "lane")
		laneGit(t, repo, "worktree", "add", "-q", "--relative-paths", "-b", "lane/x", wt)
		commitFilesMap(t, wt, map[string]string{"w.txt": "1"}, "de la lane")
		writeRepoFiles(t, wt, map[string]string{"sin-rastrear": "1"})
		res := checkout(t, wt)
		if res.Changes != 1 || res.Detached || res.Branch != "lane/x" || res.CommonDir != filepath.Join(repo, ".git") {
			t.Fatalf("worktree = %+v", res)
		}
		if res := checkout(t, repo); res.Changes != 0 {
			t.Fatalf("principal = %+v", res)
		}
		r := refs(t, repo)
		if !slices.Equal(r.Unpushed, []UnpushedBranch{{Branch: "lane/x", Commits: 1}}) || len(r.Worktrees) != 2 {
			t.Fatalf("refs = %+v", r)
		}
	})

	t.Run("dañado y sin repositorio", func(t *testing.T) {
		repo := pushed(t)
		if err := os.Remove(filepath.Join(repo, ".git", "HEAD")); err != nil {
			t.Fatal(err)
		}
		_, err := ReviewCheckout(ctx, repo)
		incomplete(t, err, "not a git repository")
		_, err = ReviewCheckout(ctx, t.TempDir())
		incomplete(t, err, "not a git repository")
	})

	t.Run("carpeta ilegible", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root lee cualquier carpeta")
		}
		repo := pushed(t)
		priv := filepath.Join(repo, "privada")
		writeRepoFiles(t, repo, map[string]string{"privada/x": "1"})
		if err := os.Chmod(priv, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(priv, 0o755)
		_, err := ReviewCheckout(ctx, repo)
		incomplete(t, err, "privada")
	})

	t.Run("rama dañada", func(t *testing.T) {
		repo := pushed(t)
		writeRepoFiles(t, repo, map[string]string{".git/refs/heads/rota": "basura\n"})
		_, err := ReviewRefs(ctx, repo)
		incomplete(t, err, "refs/heads/rota")
	})

	t.Run("core.worktree hacia otra copia", func(t *testing.T) {
		repo := pushed(t)
		other := filepath.Join(t.TempDir(), "copia")
		laneGit(t, repo, "clone", "-q", repo, other)
		writeRepoFiles(t, repo, map[string]string{"a.txt": "cambio\n"})
		laneGit(t, repo, "config", "core.worktree", other)
		_, err := ReviewCheckout(ctx, repo)
		incomplete(t, err, "otra carpeta")
	})

	t.Run("submódulo con una rama sin subir", func(t *testing.T) {
		lib := pushed(t)
		repo := pushed(t)
		laneGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", lib, "lib")
		laneGit(t, repo, "commit", "-qm", "submódulo")
		laneGit(t, repo, "push", "-q", "origin", "main")
		sub := filepath.Join(repo, "lib")
		laneGit(t, sub, "switch", "-q", "-c", "local")
		commitFilesMap(t, sub, map[string]string{"l.txt": "1"}, "sin subir")
		laneGit(t, sub, "switch", "-q", "main")
		if out := laneGit(t, repo, "status", "--porcelain"); out != "" {
			t.Fatalf("el padre debía estar limpio: %q", out)
		}
		_, err := ReviewCheckout(ctx, repo)
		incomplete(t, err, "submódulos")

		// Un clon que no descargó el submódulo está limpio.
		clone := filepath.Join(t.TempDir(), "clon")
		laneGit(t, repo, "clone", "-q", repo, clone)
		if res := checkout(t, clone); res.Changes != 0 {
			t.Fatalf("clon sin el submódulo: %+v", res)
		}
	})

	t.Run("un fallo del relevo no es un repositorio sin revisar", func(t *testing.T) {
		if _, err := ReviewCheckout(context.Background(), pushed(t)); !errors.Is(err, ErrMissingRunner) {
			t.Fatalf("sin ejecutor: %v", err)
		}
	})
}

// FilesAtHead y UntrackedFiles leen nombres con -z: una tilde no llega
// entrecomillada, y los archivos ignorados se ven.
func TestFilesAtHeadAndUntracked(t *testing.T) {
	isolateGitConfig(t, false)
	ctx := testTargetCtx()
	repo := initLaneTestRepo(t, "main")

	if files, err := FilesAtHead(ctx, repo, "projects/viejo"); err != nil || len(files) != 0 {
		t.Fatalf("sin commits = %q, %v", files, err)
	}
	if files, err := UntrackedFiles(ctx, repo, "projects/viejo"); err != nil || len(files) != 0 {
		t.Fatalf("sin archivos = %q, %v", files, err)
	}
	commitFilesMap(t, repo, map[string]string{
		"projects/viejo/project.toml":   "id = \"viejo\"\n",
		"projects/viejo/mise/años.toml": "x\n",
		"projects/viejo2/project.toml":  "id = \"viejo2\"\n",
		".gitignore":                    "*.env\n",
	}, "catálogo")
	writeRepoFiles(t, repo, map[string]string{"projects/viejo/privado.env": "s\n", "projects/viejo/notas ñ.md": "n\n", "projects/otro/x": "x\n"})

	files, err := FilesAtHead(ctx, repo, "projects/viejo")
	if err != nil || strings.Join(files, "|") != "projects/viejo/mise/años.toml|projects/viejo/project.toml" {
		t.Errorf("en el último commit = %q, %v", files, err)
	}
	untracked, err := UntrackedFiles(ctx, repo, "projects/viejo")
	if err != nil || strings.Join(untracked, "|") != "projects/viejo/notas ñ.md|projects/viejo/privado.env" {
		t.Errorf("sin seguimiento = %q, %v", untracked, err)
	}
	if files, err := FilesAtHead(ctx, repo, "projects/nada"); err != nil || len(files) != 0 {
		t.Errorf("ruta que no está = %q, %v", files, err)
	}
}
