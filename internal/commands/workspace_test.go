package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	_ "unsafe" // go:linkname de los ganchos de prueba de sys/local

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

func createBareRepo(t *testing.T, dir, name string, extraBranches ...string) string {
	t.Helper()
	bareDir := filepath.Join(dir, name+".git")
	runGit(t, dir, "init", "--bare", bareDir)

	workDir := filepath.Join(dir, name+"-seed")
	runGit(t, dir, "clone", bareDir, workDir)
	if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, workDir, "add", "README.md")
	runGit(t, workDir, "commit", "-m", "init "+name)
	runGit(t, workDir, "push", "-u", "origin", "HEAD")

	for _, br := range extraBranches {
		runGit(t, workDir, "switch", "-c", br)
		if err := os.WriteFile(filepath.Join(workDir, br+".txt"), []byte(br+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, workDir, "add", br+".txt")
		runGit(t, workDir, "commit", "-m", "branch "+br)
		runGit(t, workDir, "push", "-u", "origin", br)
		runGit(t, workDir, "switch", "main")
	}
	return "file://" + bareDir
}

func generateSSHKey(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, name)
	cmd := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-C", name, "-f", keyPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen falló: %v\n%s", err, out)
	}
	return keyPath
}

func newShortTargetRoot(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("", "yb-ws-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "r")
}

func TestWorkspaceCreateEndToEndAndBranches(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	catDir := filepath.Join(xdg, "yoby", "catalog")

	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}

	targetRoot := newShortTargetRoot(t)
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
		t.Fatal(err)
	}

	sshDir := filepath.Join(os.Getenv("HOME"), ".ssh")
	generateSSHKey(t, sshDir, "cliente")
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}}); err != nil {
		t.Fatal(err)
	}

	reposBase := t.TempDir()
	apiURL := createBareRepo(t, reposBase, "api", "fix-login")
	sharedURL := createBareRepo(t, reposBase, "shared")

	if _, err := ProjectCreate(ctx, ProjectCreateOptions{
		ID:         "api",
		Identities: []string{"cliente"},
		Repos:      []string{apiURL, sharedURL},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Crear workspace sin --target ni --identity, con rama remota existente.
	res, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{
		ID:      "api-fix",
		Project: "api",
		Branch:  "fix-login",
	})
	if err != nil {
		t.Fatalf("WorkspaceCreate falló: %v", err)
	}
	if res.Workspace != "api-fix" || res.Target != "laptop" || res.Identity != "cliente" {
		t.Errorf("resultado inesperado: %+v", res)
	}
	if len(res.Repositories) != 2 {
		t.Fatalf("esperaba 2 repositorios, obtuvo %+v", res.Repositories)
	}
	if res.Repositories[0].Name != "api" || res.Repositories[0].Branch != "fix-login" {
		t.Errorf("repo principal = %+v, esperaba api en fix-login", res.Repositories[0])
	}
	if res.Repositories[1].Name != "shared" || res.Repositories[1].Branch != "main" {
		t.Errorf("repo auxiliar = %+v, esperaba shared en main", res.Repositories[1])
	}

	// Verificar tracking de la rama remota.
	upstream := runGit(t, res.Repositories[0].Path, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if upstream != "origin/fix-login" {
		t.Errorf("upstream = %q, esperaba origin/fix-login", upstream)
	}

	// Verificar permisos 700 de la raíz, de la carpeta del perfil y de la de
	// su agente SSH, fuera de la del perfil (ADR-0022), y las subcarpetas.
	rootInfo, err := os.Stat(targetRoot)
	if err != nil || rootInfo.Mode().Perm() != 0o700 {
		t.Errorf("raíz perm = %v (err=%v), esperaba 0700", rootInfo.Mode().Perm(), err)
	}
	for _, dir := range []string{
		filepath.Join(targetRoot, "user", "identities", "cliente"),
		filepath.Join(targetRoot, "user", "ssh-agents", "cliente"),
	} {
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: err=%v, esperaba 0700", dir, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(targetRoot, "user", "identities", "cliente", "agent")); !os.IsNotExist(err) {
		t.Errorf("la carpeta vieja del agente no debe existir: %v", err)
	}
	for _, sub := range workspace.WorkspaceSubdirs {
		if info, err := os.Stat(filepath.Join(res.Path, sub)); err != nil || !info.IsDir() {
			t.Errorf("falta subcarpeta %s: %v", sub, err)
		}
	}

	// Commit del catálogo incluye solo workspaces/api-fix.toml.
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "workspaces/api-fix.toml" {
		t.Errorf("archivos en commit = %q, esperaba workspaces/api-fix.toml", files)
	}

	// 2. Rama por defecto explícita (--branch main).
	resMain, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{
		ID:      "api-main",
		Project: "api",
		Branch:  "main",
	})
	if err != nil {
		t.Fatalf("WorkspaceCreate con rama por defecto falló: %v", err)
	}
	if resMain.Repositories[0].Branch != "main" {
		t.Errorf("rama = %q, esperaba main", resMain.Repositories[0].Branch)
	}

	// 3. Rama nueva local (sin push al remoto).
	resNew, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{
		ID:      "api-nueva",
		Project: "api",
		Branch:  "feat-nueva",
	})
	if err != nil {
		t.Fatalf("WorkspaceCreate con rama nueva falló: %v", err)
	}
	if resNew.Repositories[0].Branch != "feat-nueva" {
		t.Errorf("rama = %q, esperaba feat-nueva", resNew.Repositories[0].Branch)
	}
	remoteHeads := runGit(t, filepath.Join(reposBase, "api.git"), "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if strings.Contains(remoteHeads, "feat-nueva") {
		t.Errorf("no debió hacer push de la rama nueva; refs remotas: %s", remoteHeads)
	}
}

func TestWorkspaceCreateValidationsAndDefaults(t *testing.T) {
	t.Run("sin this_target sugiere yoby target add --this-machine", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
			t.Fatal(err)
		}

		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "api-1", Project: "api"})
		if err == nil || !IsCategory(err, CategoryGeneral) || !strings.Contains(err.Error(), "yoby target add") || !strings.Contains(err.Error(), "--this-machine") {
			t.Fatalf("esperaba error sugiriendo yoby target add <id> --this-machine, obtuvo: %v", err)
		}
	})

	t.Run("proyecto sin identidades da código 1 y con dos identidades da código 2", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		targetRoot := newShortTargetRoot(t)
		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
			t.Fatal(err)
		}
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "personal"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "sin-id"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "dos-ids", Identities: []string{"cliente", "personal"}}); err != nil {
			t.Fatal(err)
		}

		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "ws-0", Project: "sin-id"})
		if err == nil || !IsCategory(err, CategoryGeneral) {
			t.Fatalf("esperaba código 1 (general) para proyecto sin identidades, obtuvo: %v", err)
		}

		_, err = WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "ws-2", Project: "dos-ids"})
		if err == nil || !IsCategory(err, CategoryUsage) {
			t.Fatalf("esperaba código 2 (usage) para proyecto con dos identidades, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), "cliente") || !strings.Contains(err.Error(), "personal") {
			t.Errorf("el error %q debe listar cliente y personal", err.Error())
		}
	})

	t.Run("perfil sin llaves en local.toml da identity.no_keys sin tocar nada", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		targetRoot := newShortTargetRoot(t)
		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
			t.Fatal(err)
		}

		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "api-1", Project: "api"})
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryGeneral || cmdErr.Code != "identity.no_keys" {
			t.Fatalf("esperaba identity.no_keys (general), obtuvo: %#v", err)
		}
		if _, statErr := os.Stat(targetRoot); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse la raíz %s", targetRoot)
		}
		if _, statErr := os.Stat(filepath.Join(xdg, "yoby", "catalog", "workspaces", "api-1.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse workspaces/api-1.toml")
		}
	})

	t.Run("sin identidad de git falla con git.identity_missing sin crear nada", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		targetRoot := newShortTargetRoot(t)
		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
			t.Fatal(err)
		}
		generateSSHKey(t, filepath.Join(os.Getenv("HOME"), ".ssh"), "cliente")
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
			t.Fatal(err)
		}

		emptyGitCfg := filepath.Join(t.TempDir(), "empty-gitconfig")
		if err := os.WriteFile(emptyGitCfg, []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", emptyGitCfg)

		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "api-1", Project: "api"})
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "git.identity_missing" {
			t.Fatalf("esperaba git.identity_missing, obtuvo: %#v", err)
		}
		if _, statErr := os.Stat(targetRoot); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse la raíz %s", targetRoot)
		}
	})

	t.Run("falla el segundo clonado deshace todo lo nuevo y conserva lo preexistente", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		catDir := filepath.Join(xdg, "yoby", "catalog")
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		targetRoot := newShortTargetRoot(t)
		// Crear raíz y user/ previamente para comprobar que NO se borran al deshacer.
		if err := os.MkdirAll(filepath.Join(targetRoot, "user"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(targetRoot, 0o700); err != nil {
			t.Fatal(err)
		}

		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
			t.Fatal(err)
		}
		generateSSHKey(t, filepath.Join(os.Getenv("HOME"), ".ssh"), "cliente")
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}}); err != nil {
			t.Fatal(err)
		}
		reposBase := t.TempDir()
		goodURL := createBareRepo(t, reposBase, "api")
		badURL := "file://" + filepath.Join(reposBase, "roto-inexistente.git")
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{
			ID:         "api",
			Identities: []string{"cliente"},
			Repos:      []string{goodURL, badURL},
		}); err != nil {
			t.Fatal(err)
		}

		commitsBefore := runGit(t, catDir, "rev-list", "--count", "HEAD")

		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "api-fail", Project: "api"})
		if err == nil {
			t.Fatal("esperaba error al fallar el segundo clonado")
		}

		if _, statErr := os.Stat(filepath.Join(targetRoot, "workspaces", "api-fail")); !os.IsNotExist(statErr) {
			t.Errorf("la carpeta del workspace debió eliminarse al fallar el segundo clonado")
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "workspaces", "api-fail.toml")); !os.IsNotExist(statErr) {
			t.Errorf("workspaces/api-fail.toml no debe existir")
		}
		if after := runGit(t, catDir, "rev-list", "--count", "HEAD"); after != commitsBefore {
			t.Errorf("commits = %s, esperaba %s (sin commit nuevo)", after, commitsBefore)
		}
		// Lo preexistente (raíz y user/) sigue existiendo.
		if _, statErr := os.Stat(filepath.Join(targetRoot, "user")); statErr != nil {
			t.Errorf("user/ preexistente no debió eliminarse: %v", statErr)
		}
		if _, err := catalog.Load(catDir); err != nil {
			t.Errorf("el catálogo debe seguir válido: %v", err)
		}
	})

	t.Run("target remoto e inalcanzable devuelven los códigos de error esperados", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "desktop", ThisMachine: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "server", SSH: "server"}); err != nil {
			t.Fatal(err)
		}
		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "otra"}); err != nil {
			t.Fatal(err)
		}
		if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
			t.Fatal(err)
		}

		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "ws-rem", Project: "api", Target: "server"})
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "target.remote_unsupported" {
			t.Fatalf("esperaba target.remote_unsupported, obtuvo: %#v", err)
		}

		_, err = WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "ws-unr", Project: "api", Target: "otra"})
		cmdErr, ok = AsError(err)
		if !ok || cmdErr.Code != "target.unreachable" {
			t.Fatalf("esperaba target.unreachable, obtuvo: %#v", err)
		}
	})
}

type cleanupFailApplier struct {
	real *local.Executor
}

func (a cleanupFailApplier) Apply(ctx context.Context, p plan.Plan) error {
	if err := a.real.Apply(ctx, p); err != nil {
		return err
	}
	return &local.CleanupError{
		Failures: []local.RollbackFailure{{
			Path: "/tmp/yoby-ssh-atascado",
			Err:  os.ErrPermission,
		}},
	}
}

func TestWorkspaceCreateWarnsInsteadOfFailingOnPostCommitCleanupError(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")

	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	targetRoot := newShortTargetRoot(t)
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
		t.Fatal(err)
	}
	generateSSHKey(t, filepath.Join(os.Getenv("HOME"), ".ssh"), "cliente")
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
		t.Fatal(err)
	}

	res, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{
		ID:      "ws-warn",
		Project: "api",
	}, cleanupFailApplier{real: local.NewExecutor()})
	if err != nil {
		t.Fatalf("workspaceCreateAt no debe fallar si el commit tuvo éxito y solo falló AlwaysSteps: %v", err)
	}
	if res.Workspace != "ws-warn" {
		t.Errorf("Workspace = %q, esperaba ws-warn", res.Workspace)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "/tmp/yoby-ssh-atascado") {
		t.Errorf("esperaba aviso mencionando /tmp/yoby-ssh-atascado, obtuvo: %v", res.Warnings)
	}
	if !strings.Contains(res.Text(), "/tmp/yoby-ssh-atascado") {
		t.Errorf("Text() debe incluir el aviso de limpieza: %q", res.Text())
	}
}

func TestWorkspaceCreateRequiresLocalKeysEvenWithLiveAgent(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")

	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	targetRoot := newShortTargetRoot(t)
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
		t.Fatal(err)
	}

	// Arrancar un ssh-agent real en el agent.sock del perfil, pero SIN llaves en local.toml.
	agentDir := filepath.Join(targetRoot, "user", "ssh-agents", "cliente")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(targetRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(agentDir, "agent-local.sock")
	linkPath := filepath.Join(agentDir, "agent.sock")
	out, err := exec.Command("ssh-agent", "-s", "-a", sockPath, "-t", "300").CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-agent falló: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		for _, line := range strings.Split(string(out), "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "SSH_AGENT_PID="); ok {
				pidStr, _, _ := strings.Cut(rest, ";")
				killCmd := exec.Command("ssh-agent", "-k")
				killCmd.Env = append(os.Environ(), "SSH_AGENT_PID="+pidStr)
				_ = killCmd.Run()
			}
		}
	})
	if err := os.Symlink("agent-local.sock", linkPath); err != nil {
		t.Fatal(err)
	}
	if !local.AgentIsAlive(ctx, linkPath) {
		t.Fatal("precondición: el agente debería estar vivo")
	}

	// R5: aunque haya un agente vivo, local.toml sin llaves debe fallar con identity.no_keys.
	_, err = WorkspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{
		ID:      "ws-sin-llaves",
		Project: "api",
	})
	cmdErr, ok := AsError(err)
	if !ok || cmdErr.Code != "identity.no_keys" {
		t.Fatalf("esperaba identity.no_keys aun con agente vivo, obtuvo: %#v", err)
	}
}

func TestWorkspaceCreateRejectsInvalidBranchBeforeTouchingDisk(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")

	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	targetRoot := newShortTargetRoot(t)
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
		t.Fatal(err)
	}
	generateSSHKey(t, filepath.Join(os.Getenv("HOME"), ".ssh"), "cliente")
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
		t.Fatal(err)
	}

	for _, badBranch := range []string{"rama..invalida", "con espacios", "-bad", "a\ab"} {
		rec := &recordingApplier{real: local.NewExecutor()}
		_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{
			ID:      "ws-rama-mala",
			Project: "api",
			Branch:  badBranch,
		}, rec)
		if !IsCategory(err, CategoryGeneral) {
			t.Errorf("branch %q: esperaba error general (código 1), obtuvo: %v", badBranch, err)
		}
		if len(rec.plans) != 0 {
			t.Errorf("branch %q: no debió ejecutarse ningún plan en disco (ejecutó %d)", badBranch, len(rec.plans))
		}
	}
	if _, err := catalog.Load(catDir); err != nil {
		t.Fatalf("el catálogo quedó inválido tras rechazar ramas: %v", err)
	}
}

// createOriginEnv prepara catálogo, target, identidad y un proyecto `api` con
// los repos indicados.
func createOriginEnv(t *testing.T, repos ...string) (ctx context.Context, catDir, localFile, targetRoot string) {
	t.Helper()
	return createOriginEnvAt(t, newShortTargetRoot(t), repos...)
}

// createOriginEnvAt es createOriginEnv con la raíz del target en targetRoot.
func createOriginEnvAt(t *testing.T, targetRoot string, repos ...string) (ctx context.Context, catDir, localFile, _ string) {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	ctx = context.Background()
	catDir = filepath.Join(xdg, "yoby", "catalog")
	localFile = filepath.Join(xdg, "yoby", "local.toml")
	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", Root: targetRoot, ThisMachine: true}); err != nil {
		t.Fatal(err)
	}
	generateSSHKey(t, filepath.Join(os.Getenv("HOME"), ".ssh"), "cliente")
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}, Repos: repos}); err != nil {
		t.Fatal(err)
	}
	return ctx, catDir, localFile, targetRoot
}

// withoutAgent quita del plan los pasos del agente: los orígenes son locales.
func withoutAgent(p plan.Plan) plan.Plan {
	var out plan.Plan
	for _, s := range p.Steps {
		switch st := s.(type) {
		case plan.AgentStartStep, plan.AgentAddKeyStep, plan.SymlinkStep:
		case plan.GitCloneStep:
			st.Env = nil
			out.Add(st)
		default:
			out.Add(s)
		}
	}
	for _, a := range p.AlwaysSteps {
		if a.Kind() != plan.KindAgentStop {
			out.AddAlways(a)
		}
	}
	return out
}

// Fallo después de publicar: el workspace no queda a medio crear y
// repositories/api, publicado, se retira con la carpeta privada.
func TestWorkspaceCreateUndoesPublishedRepoOnLaterFailure(t *testing.T) {
	reposBase := t.TempDir()
	ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, reposBase, "api"))

	blocker := filepath.Join(t.TempDir(), "archivo")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	realExec := local.NewExecutor()
	published := false
	applier := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		var withFailure plan.Plan
		for _, s := range withoutAgent(p).Steps {
			withFailure.Add(s)
			if _, ok := s.(plan.PublishRepoStep); ok {
				published = true
				// Un paso posterior que falla: crear una carpeta bajo un archivo.
				withFailure.Add(plan.MkdirStep{Path: filepath.Join(blocker, "sub")})
			}
		}
		withFailure.AlwaysSteps = withoutAgent(p).AlwaysSteps
		return realExec.Apply(ctx, withFailure)
	}}
	_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, applier)
	requireCode(t, err, "workspace.create_failed", CategoryGeneral)
	if !published {
		t.Fatal("el plan debía publicar api antes del fallo")
	}
	wsDir := filepath.Join(targetRoot, "workspaces", "api-fix")
	if _, err := os.Lstat(wsDir); !errors.Is(err, os.ErrNotExist) {
		entries, _ := os.ReadDir(wsDir)
		t.Errorf("el workspace no debía quedar a medio crear: %v %v", err, entries)
	}
	if _, err := os.Stat(filepath.Join(catDir, "workspaces", "api-fix.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no debía registrarse en el catálogo: %v", err)
	}
}

// Ganchos de prueba de la reversión de la publicación (sys/local,
// clones.go), nil fuera de los tests. No son exportados: este test los
// alcanza con go:linkname para provocar una reposición imposible en un
// `create` real sin agregar API de producción.
//
//go:linkname unpublishBeforeRetireHook github.com/yohanyflores/yoby/internal/sys/local.unpublishBeforeRetireHook
var unpublishBeforeRetireHook func()

//go:linkname unpublishAfterRetireHook github.com/yohanyflores/yoby/internal/sys/local.unpublishAfterRetireHook
var unpublishAfterRetireHook func()

// B3R2-M1: si el commit de `create` falla por identidad y la reversión no
// puede limpiar, el error conserva git.identity_missing pero informa, en texto
// y en JSON, la causa, la ruta conservada en `.yoby/retirados/` y el fallo de
// limpieza de `.yoby`.
func TestWorkspaceCreateIdentityFailureReportsCleanupFailures(t *testing.T) {
	reposBase := t.TempDir()
	ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, reposBase, "api"))
	// user.name está configurado (pasa la comprobación previa), pero el autor
	// vacío hace fallar el commit del catálogo.
	t.Setenv("GIT_AUTHOR_NAME", "")

	wsDir := filepath.Join(targetRoot, "workspaces", "api-fix")
	dest := filepath.Join(wsDir, "repositories", "api")
	plant := func(mark string) {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dest, "ajeno.txt"), []byte(mark), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Reposición imposible: la entrada cambia entre la comprobación y el
	// retiro, y el destino se vuelve a ocupar antes de reponerla.
	unpublishBeforeRetireHook = func() {
		if err := os.Rename(dest, filepath.Join(wsDir, "repositories", "apartado")); err != nil {
			t.Fatal(err)
		}
		plant("primero")
	}
	unpublishAfterRetireHook = func() { plant("segundo") }
	t.Cleanup(func() { unpublishBeforeRetireHook, unpublishAfterRetireHook = nil, nil })

	_, err := WorkspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"})
	cmdErr, ok := AsError(err)
	if !ok || cmdErr.Code != "git.identity_missing" {
		t.Fatalf("esperaba git.identity_missing, obtuvo %#v", err)
	}
	var rbErr *local.RollbackError
	if !errors.As(err, &rbErr) {
		t.Fatalf("la reversión debía fallar: %v", err)
	}
	retired, _ := filepath.Glob(filepath.Join(wsDir, ".yoby", "retirados", "api-*"))
	if len(retired) != 1 {
		t.Fatalf("esperaba la entrada ajena en .yoby/retirados: %v", retired)
	}
	if data, err := os.ReadFile(filepath.Join(retired[0], "ajeno.txt")); err != nil || string(data) != "primero" {
		t.Errorf("la entrada ajena debía conservarse en %s: %q, %v", retired[0], data, err)
	}

	raw, err := json.Marshal(ErrorEnvelope{Error: cmdErr})
	if err != nil {
		t.Fatal(err)
	}
	var decoded ErrorEnvelope
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	yobyDir := filepath.Join(wsDir, ".yoby")
	for name, msg := range map[string]string{"texto": cmdErr.Message, "JSON": decoded.Error.Message} {
		for _, want := range []string{
			local.ErrMissingGitIdentity.Error(), // la causa
			retired[0],                          // la ruta conservada
			yobyDir + " (",                      // el fallo de limpieza de .yoby
			"directory not empty",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("el mensaje (%s) debía contener %q:\n%s", name, want, msg)
			}
		}
	}
	if decoded.Error.Code != "git.identity_missing" {
		t.Errorf("el código en JSON debía ser git.identity_missing: %s", raw)
	}
}

// Origen local dentro de un workspace: workspace.plan_failed antes de
// ejecutar Git sobre él.
func TestWorkspaceCreateRejectsLocalOriginInsideWorkspaces(t *testing.T) {
	reposBase := t.TempDir()
	// El origen se fija después de conocer la raíz del target.
	ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, reposBase, "shared"))
	inside := filepath.Join(targetRoot, "workspaces", "otro", "repositories", "api")
	writeProjectTOML(t, catDir, fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = %q\n", inside))

	rec := &recordingApplier{real: local.NewExecutor()}
	_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, rec)
	requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
	if len(rec.plans) != 0 {
		t.Errorf("no debía aplicarse ningún plan: %d", len(rec.plans))
	}
}

// B3R4-M1: la ruta de un file:// se comprueba decodificada, como la usa Git.
// Con una raíz con un espacio, un file:// con `%20` o con `localhost` que
// apunta dentro de workspaces/ se rechaza antes de ejecutar Git, igual que
// otra autoridad. Un origen permitido con espacios se clona, y Git recibe un
// file:// reconstruido desde la ruta comprobada.
func TestWorkspaceCreateFileOriginDecoded(t *testing.T) {
	spacedRoot := func(t *testing.T) string {
		return filepath.Join(filepath.Dir(newShortTargetRoot(t)), "r local")
	}
	projectWith := func(origin string) string {
		return fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = %q\n", origin)
	}

	for _, c := range []struct {
		name   string
		origin func(bareDir string) string
		cause  error
	}{
		{"file:// con %20", func(bareDir string) string { return (&url.URL{Scheme: "file", Path: bareDir}).String() }, errOriginInWorkspaces},
		{"file://localhost", func(bareDir string) string {
			return (&url.URL{Scheme: "file", Host: "localhost", Path: bareDir}).String()
		}, errOriginInWorkspaces},
		{"file://otrohost", func(bareDir string) string {
			return (&url.URL{Scheme: "file", Host: "otrohost", Path: bareDir}).String()
		}, workspace.ErrInvalidFileOrigin},
	} {
		t.Run("rechaza "+c.name, func(t *testing.T) {
			root := spacedRoot(t)
			ctx, catDir, localFile, _ := createOriginEnvAt(t, root)
			// Un repo válido dentro de otro workspace: sin la comprobación
			// decodificada, Git lo clonaría.
			reposDir := filepath.Join(root, "workspaces", "anterior", "repositories")
			if err := os.MkdirAll(reposDir, 0o755); err != nil {
				t.Fatal(err)
			}
			// La raíz segura: así lo único que puede detener el create es
			// la comprobación del origen.
			if err := os.Chmod(root, 0o700); err != nil {
				t.Fatal(err)
			}
			createBareRepo(t, reposDir, "api")
			origin := c.origin(filepath.Join(reposDir, "api.git"))
			if !strings.Contains(origin, "r%20local") {
				t.Fatalf("el origen debía llevar el espacio codificado: %s", origin)
			}
			writeProjectTOML(t, catDir, projectWith(origin))

			rec := &recordingApplier{real: local.NewExecutor()}
			_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, rec)
			requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
			if !errors.Is(err, c.cause) {
				t.Errorf("la causa debía ser %q: %v", c.cause, err)
			}
			if len(rec.plans) != 0 {
				t.Errorf("no debía aplicarse ningún plan: %d", len(rec.plans))
			}
			if _, statErr := os.Stat(filepath.Join(root, "workspaces", "api-fix")); !os.IsNotExist(statErr) {
				t.Errorf("no debía crearse el workspace: %v", statErr)
			}
		})
	}

	for _, c := range []struct {
		name   string
		origin func(bareDir string) string
	}{
		{"como ruta", func(bareDir string) string { return bareDir }},
		{"como file://", func(bareDir string) string { return (&url.URL{Scheme: "file", Path: bareDir}).String() }},
		// Estas dos formas difieren de la URL reconstruida: Git debe recibir
		// la reconstruida, no la original.
		{"como file://localhost", func(bareDir string) string {
			return (&url.URL{Scheme: "file", Host: "localhost", Path: bareDir}).String()
		}},
		{"como file:// sin codificar", func(bareDir string) string { return "file://" + bareDir }},
	} {
		t.Run("acepta un origen con espacios "+c.name, func(t *testing.T) {
			root := spacedRoot(t)
			reposBase := filepath.Join(t.TempDir(), "origenes con espacio")
			if err := os.MkdirAll(reposBase, 0o755); err != nil {
				t.Fatal(err)
			}
			createBareRepo(t, reposBase, "api")
			bareDir := filepath.Join(reposBase, "api.git")
			ctx, catDir, localFile, _ := createOriginEnvAt(t, root)
			origin := c.origin(bareDir)
			writeProjectTOML(t, catDir, projectWith(origin))

			trace := filepath.Join(t.TempDir(), "trace2.json")
			t.Setenv("GIT_TRACE2_EVENT", trace)
			rec := &openRecordingApplier{}
			realExec := local.NewExecutor()
			rec.fn = func(ctx context.Context, p plan.Plan) error { return realExec.Apply(ctx, withoutAgent(p)) }
			if _, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, rec); err != nil {
				t.Fatalf("create con origen %q: %v", origin, err)
			}
			if _, err := os.Stat(filepath.Join(root, "workspaces", "api-fix", "repositories", "api", "README.md")); err != nil {
				t.Errorf("api debía clonarse desde %q: %v", origin, err)
			}

			// Lo que recibe Git: una ruta, igual; un file://, reconstruido
			// desde la ruta decodificada.
			want := origin
			if strings.HasPrefix(origin, "file://") {
				want = "file://" + strings.ReplaceAll(bareDir, " ", "%20")
			}
			if got := traceCloneURLs(t, trace); len(got) != 1 || got[0] != want {
				t.Errorf("git clone recibió %q, esperaba [%q]", got, want)
			}
		})
	}
}

// traceCloneURLs devuelve el origen de cada `git clone` del registro de
// GIT_TRACE2_EVENT: el argumento que sigue a `--`.
func traceCloneURLs(t *testing.T, trace string) []string {
	t.Helper()
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, line := range strings.Split(string(data), "\n") {
		var ev struct {
			Event string   `json:"event"`
			Argv  []string `json:"argv"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Event != "start" || !slices.Contains(ev.Argv, "clone") {
			continue
		}
		if i := slices.Index(ev.Argv, "--"); i >= 0 && i+1 < len(ev.Argv) {
			urls = append(urls, ev.Argv[i+1])
		}
	}
	return urls
}

// Un origen local relativo sigue funcionando: se resuelve contra la carpeta
// actual, aunque Git corra desde `/`.
func TestWorkspaceCreateResolvesRelativeLocalOrigin(t *testing.T) {
	reposBase := t.TempDir()
	createBareRepo(t, reposBase, "api")
	ctx, catDir, localFile, targetRoot := createOriginEnv(t)
	writeProjectTOML(t, catDir, "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = \"api.git\"\n")
	t.Chdir(reposBase)

	rec := &openRecordingApplier{}
	realExec := local.NewExecutor()
	rec.fn = func(ctx context.Context, p plan.Plan) error { return realExec.Apply(ctx, withoutAgent(p)) }
	res, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, rec)
	if err != nil {
		t.Fatalf("create con origen relativo: %v", err)
	}
	if len(res.Repositories) != 1 || res.Repositories[0].Branch != "main" {
		t.Errorf("repositorios = %+v", res.Repositories)
	}
	if _, err := os.Stat(filepath.Join(targetRoot, "workspaces", "api-fix", "repositories", "api", "README.md")); err != nil {
		t.Errorf("api debía clonarse desde el origen relativo: %v", err)
	}
	for _, s := range rec.plans[0].Steps {
		if c, ok := s.(plan.GitCloneStep); ok && c.URL != filepath.Join(reposBase, "api.git") {
			t.Errorf("el origen debía llegar absoluto al plan: %s", c.URL)
		}
	}
}

func writeProjectTOML(t *testing.T, catDir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(catDir, "projects", "api", "project.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// B3-M1: dos `create` del mismo ID a la vez. El segundo planifica con la
// carpeta todavía libre y aplica mientras el primero clona: uno gana y el otro
// da workspace.dir_exists sin tocar `.yoby/clones` del primero.
func TestWorkspaceCreateConcurrentSameID(t *testing.T) {
	reposBase := t.TempDir()
	ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, reposBase, "api"))
	clonesDir := filepath.Join(targetRoot, "workspaces", "api-fix", ".yoby", "clones")
	realExec := local.NewExecutor()

	secondPlanned := make(chan struct{})
	secondGo := make(chan struct{})
	secondDone := make(chan error, 1)
	second := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		close(secondPlanned)
		<-secondGo
		return realExec.Apply(ctx, withoutAgent(p))
	}}
	go func() {
		_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, second)
		secondDone <- err
	}()
	<-secondPlanned

	var secondErr error
	var clonesDuringRace []string
	first := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		p = withoutAgent(p)
		cut := len(p.Steps)
		for i, s := range p.Steps {
			if s.Kind() == plan.KindPublishRepo {
				cut = i
				break
			}
		}
		if err := realExec.Apply(ctx, plan.Plan{Steps: p.Steps[:cut]}); err != nil {
			return err
		}
		// Con el clon del primero en la carpeta privada, corre el segundo.
		close(secondGo)
		secondErr = <-secondDone
		entries, _ := os.ReadDir(clonesDir)
		for _, e := range entries {
			clonesDuringRace = append(clonesDuringRace, e.Name())
		}
		return realExec.Apply(ctx, plan.Plan{Steps: p.Steps[cut:], AlwaysSteps: p.AlwaysSteps})
	}}
	res, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, first)
	if err != nil {
		t.Fatalf("el primer create debía ganar: %v", err)
	}
	requireCode(t, secondErr, "workspace.dir_exists", CategoryGeneral)
	if len(clonesDuringRace) != 1 || !strings.HasPrefix(clonesDuringRace[0], "api-") {
		t.Errorf("el segundo no debía tocar .yoby/clones del primero: %v", clonesDuringRace)
	}
	if len(res.Repositories) != 1 || res.Repositories[0].Branch != "main" {
		t.Errorf("repositorios = %+v", res.Repositories)
	}
	if _, err := os.Stat(filepath.Join(targetRoot, "workspaces", "api-fix", "repositories", "api", "README.md")); err != nil {
		t.Errorf("api debía publicarse: %v", err)
	}
}
