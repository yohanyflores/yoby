package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

func TestParseVersionAndSupport(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"git version 2.47.3", false},
		{"git version 2.47.0.windows.1", false},
		{"git version 2.48.0", true},
		{"git version 2.53.0", true},
		{"git version 3.0.1", true},
	} {
		v, err := ParseVersion(tc.raw)
		if err != nil {
			t.Fatalf("ParseVersion(%q) falló: %v", tc.raw, err)
		}
		if v.SupportsRelativeWorktrees() != tc.want {
			t.Errorf("ParseVersion(%q).SupportsRelativeWorktrees() = %v, esperaba %v", tc.raw, v.SupportsRelativeWorktrees(), tc.want)
		}
	}
	if _, err := ParseVersion("no es git"); err == nil {
		t.Error("esperaba error para salida inválida")
	}
}

func TestWorktreeObservationAndOperations(t *testing.T) {
	ctx := context.Background()
	v, err := CheckRelativeWorktreesSupport(ctx)
	if err != nil {
		t.Skipf("el Git del entorno no admite worktrees relativos (%v)", err)
	}
	if !v.SupportsRelativeWorktrees() {
		t.Fatalf("versión inesperada: %+v", v)
	}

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
	ctx := context.Background()

	if _, err := CheckRelativeWorktreesSupport(ctx); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("CheckRelativeWorktreesSupport = %v, esperaba ErrIncompatible", err)
	}
	if _, err := ListWorktrees(ctx, t.TempDir()); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("ListWorktrees con Git antiguo = %v, esperaba ErrIncompatible", err)
	}
	if _, err := ResolveCommit(ctx, t.TempDir(), "HEAD"); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("ResolveCommit con Git antiguo = %v, esperaba ErrIncompatible", err)
	}
}
