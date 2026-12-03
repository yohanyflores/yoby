package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
	ctx := context.Background()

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
	ctx := context.Background()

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
	ctx := context.Background()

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

			ctx := context.Background()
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
	err := Clone(context.Background(), "https://usuario:s3cr3t-token@127.0.0.1:9/repo.git", filepath.Join(t.TempDir(), "dst"))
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
	err := Clone(context.Background(), "https://127.0.0.1:9/repo.git?access_token=s3cr3t-token", filepath.Join(t.TempDir(), "dst"))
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
	ctx := context.Background()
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
