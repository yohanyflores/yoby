package commands

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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

	// Verificar permisos 700 de raíz y agent/, y las 7 subcarpetas.
	rootInfo, err := os.Stat(targetRoot)
	if err != nil || rootInfo.Mode().Perm() != 0o700 {
		t.Errorf("raíz perm = %v (err=%v), esperaba 0700", rootInfo.Mode().Perm(), err)
	}
	agentDir := filepath.Join(targetRoot, "user", "identities", "cliente", "agent")
	agentInfo, err := os.Stat(agentDir)
	if err != nil || agentInfo.Mode().Perm() != 0o700 {
		t.Errorf("agentDir perm = %v (err=%v), esperaba 0700", agentInfo.Mode().Perm(), err)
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
	agentDir := filepath.Join(targetRoot, "user", "identities", "cliente", "agent")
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
