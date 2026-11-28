package catalog_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

func setupIsolatedGit(t *testing.T) {
	t.Helper()
	cfgDir := t.TempDir()
	globalCfg := filepath.Join(cfgDir, "gitconfig")
	content := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(globalCfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", cfgDir)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		prev, had := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		key := k
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(key, prev)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v falló: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPlanWriteFilesRejectsPathEscape(t *testing.T) {
	base := t.TempDir()
	if _, err := catalog.PlanWriteFiles(base, []catalog.FileWrite{{RelPath: "../fuera.toml", Content: ""}}, "msg"); err == nil {
		t.Fatal("esperaba error por ruta que escapa del catálogo")
	}
	if _, err := catalog.PlanWriteFiles(base, []catalog.FileWrite{{RelPath: "/abs.toml", Content: ""}}, "msg"); err == nil {
		t.Fatal("esperaba error por ruta absoluta")
	}
}

func TestWriteFilesCommitOnlyYobyChanges(t *testing.T) {
	setupIsolatedGit(t)
	ctx := context.Background()
	execLocal := local.NewExecutor()

	catDir := filepath.Join(t.TempDir(), "catalog")
	if err := execLocal.Apply(ctx, catalog.PlanInit(catDir)); err != nil {
		t.Fatalf("PlanInit falló: %v", err)
	}

	// El usuario tiene cambios sin commitear (uno en stage y otro sin stage).
	userUnstaged := filepath.Join(catDir, "identities", "usuario-sin-stage.toml")
	if err := os.WriteFile(userUnstaged, []byte("# borrador\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	userStaged := filepath.Join(catDir, "identities", "usuario-en-stage.toml")
	if err := os.WriteFile(userStaged, []byte("# en stage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "add", "identities/usuario-en-stage.toml")

	// Yoby modifica/crea solo su archivo.
	p, err := catalog.PlanWriteFiles(catDir, []catalog.FileWrite{
		{RelPath: "targets/dev-01.toml", Content: ""},
	}, "feat(catalog): agregar target dev-01")
	if err != nil {
		t.Fatalf("PlanWriteFiles falló: %v", err)
	}
	if err := execLocal.Apply(ctx, p); err != nil {
		t.Fatalf("Apply falló: %v", err)
	}

	// El commit de yoby contiene solo targets/dev-01.toml.
	committed := runGit(t, catDir, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD")
	if committed != "targets/dev-01.toml" {
		t.Errorf("archivos en el commit = %q, esperaba solo targets/dev-01.toml", committed)
	}
	if msg := runGit(t, catDir, "log", "-1", "--pretty=%s"); msg != "feat(catalog): agregar target dev-01" {
		t.Errorf("mensaje = %q", msg)
	}

	// Los cambios del usuario siguen sin commitear.
	status := runGit(t, catDir, "status", "--porcelain")
	if !strings.Contains(status, "A  identities/usuario-en-stage.toml") {
		t.Errorf("usuario-en-stage.toml debería seguir en stage, status:\n%s", status)
	}
	if !strings.Contains(status, "?? identities/usuario-sin-stage.toml") {
		t.Errorf("usuario-sin-stage.toml debería seguir sin seguimiento, status:\n%s", status)
	}
}

func TestWriteFilesNeverPushesOrPullsRemote(t *testing.T) {
	setupIsolatedGit(t)
	ctx := context.Background()
	execLocal := local.NewExecutor()

	// Crear un remoto bare y un catálogo conectado a él.
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, filepath.Dir(remoteDir), "init", "--bare", remoteDir)

	catDir := filepath.Join(t.TempDir(), "catalog")
	if err := execLocal.Apply(ctx, catalog.PlanInit(catDir)); err != nil {
		t.Fatalf("PlanInit falló: %v", err)
	}
	runGit(t, catDir, "remote", "add", "origin", remoteDir)
	runGit(t, catDir, "push", "-u", "origin", "main")

	// Otra copia sube un commit extra al remoto para detectar si hubiera algún pull.
	otherDir := filepath.Join(t.TempDir(), "other")
	runGit(t, filepath.Dir(otherDir), "clone", remoteDir, otherDir)
	if err := os.WriteFile(filepath.Join(otherDir, "identities", "remota.toml"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, otherDir, "add", "identities/remota.toml")
	runGit(t, otherDir, "commit", "-m", "commit remoto")
	runGit(t, otherDir, "push", "origin", "main")
	remoteHeadBefore := runGit(t, remoteDir, "rev-parse", "refs/heads/main")

	// Yoby registra un cambio local en el catálogo.
	p, err := catalog.PlanWriteFiles(catDir, []catalog.FileWrite{
		{RelPath: "targets/local.toml", Content: ""},
	}, "feat(catalog): agregar target local")
	if err != nil {
		t.Fatalf("PlanWriteFiles falló: %v", err)
	}
	if err := execLocal.Apply(ctx, p); err != nil {
		t.Fatalf("Apply falló: %v", err)
	}

	// El remoto no cambió (no hubo push).
	remoteHeadAfter := runGit(t, remoteDir, "rev-parse", "refs/heads/main")
	if remoteHeadAfter != remoteHeadBefore {
		t.Errorf("el remoto cambió (%s -> %s); yoby no debe hacer push", remoteHeadBefore, remoteHeadAfter)
	}

	// El archivo del remoto no apareció localmente (no hubo pull).
	if _, statErr := os.Stat(filepath.Join(catDir, "identities", "remota.toml")); !os.IsNotExist(statErr) {
		t.Errorf("identities/remota.toml no debió traerse; yoby no debe hacer pull")
	}
}
