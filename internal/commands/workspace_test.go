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
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	_ "unsafe" // go:linkname de los ganchos de prueba de sys/local

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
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
		if err == nil || !IsCategory(err, CategoryGeneral) || !strings.Contains(err.Error(), "yoby target add") || !strings.Contains(err.Error(), "yoby target edit") || !strings.Contains(err.Error(), "--this-machine") {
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

		// Servidor apagado: sin conectar al ssh real.
		dialed := ""
		remoteDial = func(_ context.Context, r target.Resolved) (*remoteTarget, error) {
			dialed = r.SSH
			return nil, NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target server: Connection refused")
		}
		t.Cleanup(func() { remoteDial = dialRemoteTarget })
		_, err := WorkspaceCreate(ctx, WorkspaceCreateOptions{ID: "ws-rem", Project: "api", Target: "server"})
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "target.ssh_failed" || dialed != "server" {
			t.Fatalf("esperaba target.ssh_failed con el alias server, obtuvo: %#v (alias %q)", err, dialed)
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
	return a.real.Apply(ctx, p)
}

// ApplyRetained retiene el plan del target; al confirmarlo, sus pasos
// finales fallan después de que el commit terminó.
func (a cleanupFailApplier) ApplyRetained(ctx context.Context, p plan.Plan) (*local.Retained, error) {
	p.AddAlways(plan.RemoveStep{Path: "/proc/version/atascado"})
	return a.real.ApplyRetained(ctx, p)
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
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "/proc/version/atascado") {
		t.Errorf("esperaba aviso mencionando /proc/version/atascado, obtuvo: %v", res.Warnings)
	}
	if !strings.Contains(res.Text(), "/proc/version/atascado") {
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

// Con Check, workspace create da los errores de sus comprobaciones previas sin
// conectarse al target ni escribir nada.
func TestWorkspaceCreateCheck(t *testing.T) {
	ctx, catDir, localFile, targetRoot := createOriginEnv(t)
	// Un servidor que no existe: conectarse fallaría.
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "vps", SSH: "no-existe.invalid"}); err != nil {
		t.Fatal(err)
	}
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "personal"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "docs"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(catDir, "workspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catDir, "workspaces", "api-fix.toml"), []byte("id = \"api-fix\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "add", "-A")
	runGit(t, catDir, "commit", "-q", "-m", "api-fix")
	head := runGit(t, catDir, "rev-parse", "HEAD")

	for code, opts := range map[string]WorkspaceCreateOptions{
		"workspace.invalid":        {ID: "Mi API", Project: "api"},
		"workspace.exists":         {ID: "api-fix", Project: "api"},
		"workspace.invalid_branch": {ID: "api-x", Project: "api", Branch: "rama..mala"},
		"project.not_found":        {ID: "api-x", Project: "otro"},
		"target.not_found":         {ID: "api-x", Project: "api", Target: "otro"},
		"identity.not_found":       {ID: "api-x", Project: "api", Identity: "nadie"},
		"identity.not_allowed":     {ID: "api-x", Project: "api", Identity: "personal"},
		"identity.none_allowed":    {ID: "api-x", Project: "docs"},
	} {
		opts.Check = true
		rec := &recordingApplier{real: local.NewExecutor()}
		if _, err := workspaceCreateAt(ctx, catDir, localFile, opts, rec); !isCode(err, code) {
			t.Errorf("%s: error = %v", code, err)
		}
		if len(rec.plans) != 0 {
			t.Errorf("%s: se aplicaron %d planes", code, len(rec.plans))
		}
	}

	// Lo válido, en esta máquina y en el servidor, sin tocar nada.
	for _, tgt := range []string{"", "vps"} {
		rec := &recordingApplier{real: local.NewExecutor()}
		res, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-login", Project: "api", Target: tgt, Branch: "login", Check: true}, rec)
		if err != nil {
			t.Fatalf("target %q: %v", tgt, err)
		}
		want := tgt
		if want == "" {
			want = "laptop"
		}
		if res.Workspace != "api-login" || res.Target != want || res.Identity != "cliente" {
			t.Errorf("target %q: resultado = %+v", tgt, res)
		}
		if len(rec.plans) != 0 {
			t.Errorf("target %q: se aplicaron %d planes", tgt, len(rec.plans))
		}
	}
	if _, err := os.Stat(targetRoot); !os.IsNotExist(err) {
		t.Errorf("se creó la raíz del target %s", targetRoot)
	}
	if got := runGit(t, catDir, "rev-parse", "HEAD"); got != head {
		t.Error("el catálogo tiene un commit nuevo")
	}
	if status := runGit(t, catDir, "status", "--porcelain"); status != "" {
		t.Errorf("el catálogo cambió:\n%s", status)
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
	realExec := local.NewExecutor()

	// El primero queda detenido dentro de su plan, con la exclusión tomada.
	firstPlanned := make(chan struct{})
	firstGo := make(chan struct{})
	firstDone := make(chan error, 1)
	var once sync.Once
	first := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		once.Do(func() {
			close(firstPlanned)
			<-firstGo
		})
		return realExec.Apply(ctx, withoutAgent(p))
	}}
	go func() {
		_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, first)
		firstDone <- err
	}()
	<-firstPlanned

	// El segundo falla al instante, sin aplicar nada ni esperar al primero.
	second := &openRecordingApplier{}
	start := time.Now()
	_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, second)
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if len(second.plans) != 0 {
		t.Errorf("el perdedor no debía aplicar nada: %d planes", len(second.plans))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("el perdedor debía fallar sin esperar: %v", d)
	}
	close(firstGo)
	if err := <-firstDone; err != nil {
		t.Fatalf("el primer create debía ganar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetRoot, "workspaces", "api-fix", "repositories", "api", "README.md")); err != nil {
		t.Errorf("api debía publicarse: %v", err)
	}
}

// La reserva exclusiva del ejecutor, sin la exclusión del workspace: dos
// planes de create del mismo workspace en carrera; el segundo no toca la
// carpeta privada del primero y falla con la carpeta ya reservada.
func TestWorkspaceCreatePlansRaceWithoutExclusion(t *testing.T) {
	reposBase := t.TempDir()
	ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, reposBase, "api"))
	clonesDir := filepath.Join(targetRoot, "workspaces", "api-fix", ".yoby", "clones")
	realExec := local.NewExecutor()
	errCaptured := errors.New("plan capturado")
	capture := func() plan.Plan {
		// Graba los tres planes sin aplicarlos y falla en el del host.
		rec := &openRecordingApplier{fn: func(_ context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindGitCommit) {
				return errCaptured
			}
			return nil
		}}
		if _, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, rec); !errors.Is(err, errCaptured) {
			t.Fatalf("capturar el plan: %v", err)
		}
		var all plan.Plan
		for _, p := range rec.plans {
			p = withoutAgent(p)
			all.Add(p.Steps...)
			all.AddAlways(p.AlwaysSteps...)
		}
		return all
	}
	firstPlan, secondPlan := capture(), capture()

	cut := len(firstPlan.Steps)
	for i, s := range firstPlan.Steps {
		if s.Kind() == plan.KindPublishRepo {
			cut = i
			break
		}
	}
	if err := realExec.Apply(ctx, plan.Plan{Steps: firstPlan.Steps[:cut]}); err != nil {
		t.Fatal(err)
	}
	// Con el clon del primero en la carpeta privada, corre el segundo.
	secondErr := realExec.Apply(ctx, secondPlan)
	if !errors.Is(secondErr, local.ErrDirExists) {
		t.Fatalf("el segundo debía fallar con la carpeta reservada: %v", secondErr)
	}
	entries, _ := os.ReadDir(clonesDir)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "api-") {
		t.Errorf("el segundo no debía tocar .yoby/clones del primero: %v", entries)
	}
	if err := realExec.Apply(ctx, plan.Plan{Steps: firstPlan.Steps[cut:], AlwaysSteps: firstPlan.AlwaysSteps}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(targetRoot, "workspaces", "api-fix", "repositories", "api", "README.md")); err != nil {
		t.Errorf("api debía publicarse: %v", err)
	}

	// Si otro reservó la carpeta después de observarla libre, create lo
	// informa como workspace.dir_exists.
	reserved := &openRecordingApplier{fn: func(context.Context, plan.Plan) error {
		return &local.StepError{Index: 0, Step: plan.MkdirStep{Path: "/x"}, Err: fmt.Errorf("%w: /x", local.ErrDirExists)}
	}}
	_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-otro", Project: "api"}, reserved)
	requireCode(t, err, "workspace.dir_exists", CategoryGeneral)
}

// phaseApplier aplica de verdad (sin el agente) y deja intervenir en cada
// fase de create: la raíz compartida, el plan del target retenido y el del
// host.
type phaseApplier struct {
	real *local.Executor
	// shared, target y host, si no son nil, corren antes de aplicar su plan;
	// si devuelven un error, el plan falla con él.
	shared, host func(p plan.Plan) error
	// failSharedAfter agrega a la raíz compartida un paso que falla al final.
	failSharedAfter bool
	// afterHost corre después de aplicar el plan del host, con el del
	// target todavía retenido.
	afterHost func()
	// breakClone hace fallar el primer clonado del plan del target.
	breakClone bool
	// agentPlans cuenta los planes que arrancan un agente o le agregan
	// llaves (ssh-agent y ssh-add).
	agentPlans int
}

func isSharedPlan(p plan.Plan) bool {
	for _, s := range p.Steps {
		if w, ok := s.(plan.WriteFileStep); ok && w.IfMissing && strings.HasSuffix(w.Path, "/yoby.toml") {
			return true
		}
	}
	return false
}

func (a *phaseApplier) Apply(ctx context.Context, p plan.Plan) error {
	if hasStep(p, plan.KindAgentStart) || hasStep(p, plan.KindAgentAddKey) {
		a.agentPlans++
	}
	p = withoutAgent(p)
	switch {
	case isSharedPlan(p):
		if a.shared != nil {
			if err := a.shared(p); err != nil {
				return err
			}
		}
		if a.failSharedAfter {
			p.Add(plan.WriteBytesStep{Path: "/proc/version/no-es-carpeta", Data: []byte("x")})
		}
	case hasStep(p, plan.KindGitCommit):
		if a.host != nil {
			if err := a.host(p); err != nil {
				return err
			}
		}
		if err := a.real.Apply(ctx, p); err != nil {
			return err
		}
		if a.afterHost != nil {
			a.afterHost()
		}
		return nil
	}
	return a.real.Apply(ctx, p)
}

func (a *phaseApplier) ApplyRetained(ctx context.Context, p plan.Plan) (*local.Retained, error) {
	if hasStep(p, plan.KindAgentStart) || hasStep(p, plan.KindAgentAddKey) {
		a.agentPlans++
	}
	p = withoutAgent(p)
	if a.breakClone {
		for i, s := range p.Steps {
			if c, ok := s.(plan.GitCloneStep); ok {
				c.URL = "/no/existe/api.git"
				p.Steps[i] = c
				break
			}
		}
	}
	return a.real.ApplyRetained(ctx, p)
}

// requireNotCreated exige que no quede nada del workspace ni commit nuevo.
func requireNotCreated(t *testing.T, catDir, targetRoot, head string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(targetRoot, "workspaces", "api-fix")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no debía quedar la carpeta del workspace: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(catDir, "workspaces", "api-fix.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no debía quedar la ficha: %v", err)
	}
	if got := strings.TrimSpace(runGit(t, catDir, "rev-parse", "HEAD")); got != head {
		t.Errorf("no debía haber commit nuevo: %s, antes %s", got, head)
	}
}

// requireSharedRoot exige la raíz con su formato y las carpetas de user/.
func requireSharedRoot(t *testing.T, targetRoot string) {
	t.Helper()
	for _, rel := range []string{"yoby.toml", "user/mise", "user/profile", "user/agents", "user/identities/cliente", "user/ssh-agents/cliente"} {
		if _, err := os.Stat(filepath.Join(targetRoot, rel)); err != nil {
			t.Errorf("la raíz compartida debía quedar: %v", err)
		}
	}
}

// Diseño, decisión 12, en la máquina actual: create en fases.
func TestWorkspaceCreatePhasesLocal(t *testing.T) {
	opts := WorkspaceCreateOptions{ID: "api-fix", Project: "api"}

	t.Run("Falla en una raíz nueva: la raíz compartida queda", func(t *testing.T) {
		ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, t.TempDir(), "api"))
		head := strings.TrimSpace(runGit(t, catDir, "rev-parse", "HEAD"))
		if _, err := os.Lstat(targetRoot); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("la raíz debía ser nueva: %v", err)
		}
		_, err := workspaceCreateAt(ctx, catDir, localFile, opts, &phaseApplier{real: local.NewExecutor(), breakClone: true})
		requireCode(t, err, "workspace.create_failed", CategoryGeneral)
		requireNotCreated(t, catDir, targetRoot, head)
		requireSharedRoot(t, targetRoot)
	})

	t.Run("un fallo en la preparación compartida se deshace", func(t *testing.T) {
		ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, t.TempDir(), "api"))
		head := strings.TrimSpace(runGit(t, catDir, "rev-parse", "HEAD"))
		_, err := workspaceCreateAt(ctx, catDir, localFile, opts, &phaseApplier{real: local.NewExecutor(), failSharedAfter: true})
		requireCode(t, err, "workspace.create_failed", CategoryGeneral)
		requireNotCreated(t, catDir, targetRoot, head)
		if _, err := os.Lstat(targetRoot); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("la raíz nueva debía deshacerse: %v", err)
		}
	})

	t.Run("el commit falla: el target se revierte", func(t *testing.T) {
		ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, t.TempDir(), "api"))
		head := strings.TrimSpace(runGit(t, catDir, "rev-parse", "HEAD"))
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error {
			return &local.StepError{Index: 2, Step: plan.GitCommitStep{Dir: catDir}, Err: errors.New("git commit falló")}
		}}
		_, err := workspaceCreateAt(ctx, catDir, localFile, opts, app)
		requireCode(t, err, "workspace.create_failed", CategoryGeneral)
		requireNotCreated(t, catDir, targetRoot, head)
		requireSharedRoot(t, targetRoot)
	})

	t.Run("la ficha a medio escribir no queda y create se puede repetir", func(t *testing.T) {
		ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, t.TempDir(), "api"))
		head := strings.TrimSpace(runGit(t, catDir, "rev-parse", "HEAD"))
		// Un corte durante la escritura atómica deja, como mucho, el temporal.
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error {
			writeFixture(t, filepath.Join(catDir, "workspaces", ".yoby-atomic-123.tmp"), "id = \"api", 0o644)
			return errors.New("corte durante la escritura de la ficha")
		}}
		_, err := workspaceCreateAt(ctx, catDir, localFile, opts, app)
		requireCode(t, err, "workspace.create_failed", CategoryGeneral)
		requireNotCreated(t, catDir, targetRoot, head)
		if _, err := loadValidCatalog(catDir); err != nil {
			t.Fatalf("el catálogo debía cargar: %v", err)
		}
		res, err := workspaceCreateAt(ctx, catDir, localFile, opts, &phaseApplier{real: local.NewExecutor()})
		if err != nil || res.Workspace != "api-fix" {
			t.Fatalf("repetir create: %+v, %v", res, err)
		}
	})

	t.Run("un open del mismo workspace durante la retención falla con workspace.busy", func(t *testing.T) {
		ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, t.TempDir(), "api"))
		var openErr error
		app := &phaseApplier{real: local.NewExecutor()}
		app.afterHost = func() {
			// Barrera: la ficha ya está en el catálogo y el plan del target
			// sigue retenido, con la exclusión tomada.
			deps := defaultOpenDeps()
			deps.workspaceLockBase = workspaceCreateLockBase()
			deps.hasInteractiveTTY = func() bool { return true }
			_, openErr = openAt(ctx, catDir, localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps)
		}
		if _, err := workspaceCreateAt(ctx, catDir, localFile, opts, app); err != nil {
			t.Fatal(err)
		}
		requireCode(t, openErr, "workspace.busy", CategoryGeneral)
		if _, err := os.Stat(filepath.Join(targetRoot, "workspaces", "api-fix", "repositories", "api", "README.md")); err != nil {
			t.Errorf("create debía terminar: %v", err)
		}
	})
}

// hookPort es el puerto de la máquina "remota" con ganchos en el plan
// retenido: después de aplicarlo y después de confirmarlo en el servidor.
type hookPort struct {
	localTarget
	afterApply, afterConfirm func()
	// beforeApply, si no es nil, reemplaza la aplicación por su error.
	beforeApply func(ctx context.Context) error
	// beforeClone, si no es nil, corre antes de aplicar (sin retener) un
	// plan que clona; si devuelve un error, el plan falla con él.
	beforeClone func(ctx context.Context) error
	// beforeRemoveForward, si no es nil, corre en el servidor antes de
	// borrar una carpeta de reenvío.
	beforeRemoveForward func()
	// beforeMountQuery, si no es nil, corre en el servidor antes de
	// MountMatches ("mount") y de DirIdentity ("dir").
	beforeMountQuery func(op string)
}

func (h hookPort) MountMatches(source, want string) (bool, error) {
	if h.beforeMountQuery != nil {
		h.beforeMountQuery("mount")
	}
	return h.localTarget.MountMatches(source, want)
}

func (h hookPort) DirIdentity(dir string) (string, bool, error) {
	if h.beforeMountQuery != nil {
		h.beforeMountQuery("dir")
	}
	return h.localTarget.DirIdentity(dir)
}

func (h hookPort) RemoveForward(dir string) error {
	if h.beforeRemoveForward != nil {
		h.beforeRemoveForward()
	}
	return h.localTarget.RemoveForward(dir)
}

func (h hookPort) Apply(ctx context.Context, p plan.Plan) error {
	if h.beforeClone != nil && hasStep(p, plan.KindGitClone) {
		if err := h.beforeClone(ctx); err != nil {
			return err
		}
	}
	return h.localTarget.Apply(ctx, p)
}

func (h hookPort) ApplyRetained(ctx context.Context, p plan.Plan, ws string) (retainedPlan, error) {
	if h.beforeApply != nil {
		return nil, h.beforeApply(ctx)
	}
	r, err := h.localTarget.ApplyRetained(ctx, p, ws)
	if err != nil {
		return nil, err
	}
	if h.afterApply != nil {
		h.afterApply()
	}
	return hookRetained{retainedPlan: r, afterConfirm: h.afterConfirm}, nil
}

type hookRetained struct {
	retainedPlan
	afterConfirm func()
}

func (h hookRetained) Confirm() error {
	err := h.retainedPlan.Confirm()
	if h.afterConfirm != nil {
		h.afterConfirm()
	}
	return err
}

// remoteCreateEnv es un catálogo con el target remoto server (raíz ~/yoby)
// y un servidor del target en el proceso, con su propio home.
type remoteCreateEnv struct {
	ctx                 context.Context
	catDir, localFile   string
	targetHome, rootDir string
	head                string
	conn                *remoteConn
	port                *hookPort
	dials               int
	fwd                 *forwardRunner
	branch              string
}

func newRemoteCreateEnv(t *testing.T, repos ...string) *remoteCreateEnv {
	t.Helper()
	ctx, catDir, localFile, _ := createOriginEnv(t, repos...)
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "server", SSH: "server", Root: "~/yoby"}); err != nil {
		t.Fatal(err)
	}
	run, err := os.MkdirTemp("", "yb-run-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	t.Setenv("XDG_RUNTIME_DIR", run)
	targetHome := t.TempDir()
	e := &remoteCreateEnv{
		ctx: ctx, catDir: catDir, localFile: localFile,
		targetHome: targetHome, rootDir: filepath.Join(targetHome, "yoby"),
		head: strings.TrimSpace(runGit(t, catDir, "rev-parse", "HEAD")),
		fwd:  &forwardRunner{},
	}
	lt := localTarget{applier: local.NewExecutor(), workspaceLockBase: filepath.Join(run, "target-locks")}
	lt.info = targetInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, UID: os.Getuid(), GID: os.Getgid(), Home: targetHome}
	e.port = &hookPort{localTarget: lt}
	remoteDial = func(_ context.Context, r target.Resolved) (*remoteTarget, error) {
		e.dials++
		e.conn = connectRemote(t, e.port)
		rt := e.conn.port
		rt.runner = e.fwd
		rt.closeConn = func() error {
			_ = e.conn.toSrv.Close()
			<-e.conn.done
			return nil
		}
		return rt, nil
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	return e
}

func (e *remoteCreateEnv) create(t *testing.T, app *phaseApplier) (WorkspaceCreateResult, error) {
	t.Helper()
	res, err := workspaceCreateAt(e.ctx, e.catDir, e.localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api", Target: "server", Branch: e.branch}, app)
	if e.conn != nil {
		select {
		case <-e.conn.done:
		case <-time.After(10 * time.Second):
			t.Fatal("el servidor no terminó")
		}
	}
	return res, err
}

func (e *remoteCreateEnv) wsDir() string { return filepath.Join(e.rootDir, "workspaces", "api-fix") }

func (e *remoteCreateEnv) requireNotRegistered(t *testing.T) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(e.catDir, "workspaces", "api-fix.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no debía quedar la ficha: %v", err)
	}
	if got := strings.TrimSpace(runGit(t, e.catDir, "rev-parse", "HEAD")); got != e.head {
		t.Errorf("no debía haber commit nuevo")
	}
}

func (e *remoteCreateEnv) requireRegistered(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(e.catDir, "workspaces", "api-fix.toml")); err != nil {
		t.Errorf("la ficha debía quedar: %v", err)
	}
	if got := strings.TrimSpace(runGit(t, e.catDir, "rev-parse", "HEAD")); got == e.head {
		t.Errorf("el commit debía quedar")
	}
}

// requireNoForward exige que no queden carpetas ni procesos del reenvío.
func (e *remoteCreateEnv) requireNoForward(t *testing.T) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(e.port.workspaceLockBase, "fwd"))
	if len(entries) != 0 {
		t.Errorf("quedó una carpeta de reenvío: %v", entries)
	}
	for _, cmd := range e.fwd.cmds {
		if cmd.ProcessState == nil {
			t.Errorf("el reenvío %d no terminó", cmd.Process.Pid)
		}
	}
}

// requireBranchInTOML exige la rama declarada en la ficha.
func (e *remoteCreateEnv) requireBranchInTOML(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.catDir, "workspaces", "api-fix.toml"))
	if err != nil || !strings.Contains(string(data), fmt.Sprintf("branch = %q", e.branch)) {
		t.Errorf("la ficha debía declarar la rama %s: %q, %v", e.branch, data, err)
	}
}

func readServerLog(t *testing.T, e *remoteCreateEnv) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.targetHome, serverLogRel))
	if err != nil {
		t.Fatalf("el registro del servidor: %v", err)
	}
	return string(data)
}

// Spec targets y workspaces: workspace create en un target remoto.
func TestWorkspaceCreateRemote(t *testing.T) {
	t.Run("Workspace en un target remoto", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		// El reenvío y el agente del host terminan con el clonado, antes
		// del plan del host.
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error {
			if entries, _ := os.ReadDir(filepath.Join(e.port.workspaceLockBase, "fwd")); len(entries) != 0 {
				t.Errorf("el reenvío debía cerrarse antes del commit: %v", entries)
			}
			return nil
		}}
		res, err := e.create(t, app)
		if err != nil {
			t.Fatal(err)
		}
		if res.Path != e.wsDir() || len(res.Repositories) != 1 || res.Repositories[0].Branch != "main" {
			t.Errorf("resultado = %+v", res)
		}
		if _, err := os.Stat(filepath.Join(e.wsDir(), "repositories", "api", "README.md")); err != nil {
			t.Errorf("el repositorio debía quedar en la raíz del target: %v", err)
		}
		if data, err := os.ReadFile(filepath.Join(e.rootDir, "yoby.toml")); err != nil || !strings.Contains(string(data), "format = 1") {
			t.Errorf("la raíz del target debía declarar su formato: %q, %v", data, err)
		}
		if entries, _ := os.ReadDir(filepath.Join(e.rootDir, "user", "ssh-agents", "cliente")); len(entries) != 0 {
			t.Errorf("la carpeta del agente del target queda vacía: %v", entries)
		}
		e.requireRegistered(t)
		e.requireNoForward(t)
		if len(e.fwd.cmds) != 1 {
			t.Errorf("el clonado debía usar un reenvío: %d", len(e.fwd.cmds))
		}
	})

	t.Run("Origen relativo en un servidor: falla antes de conectarse", func(t *testing.T) {
		e := newRemoteCreateEnv(t, "../api.git")
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
		if e.dials != 0 {
			t.Errorf("no debía conectarse: %d", e.dials)
		}
	})

	t.Run("Origen que apunta a un workspace del servidor", func(t *testing.T) {
		mirror := filepath.Join(t.TempDir(), "espejo")
		e := newRemoteCreateEnv(t, mirror)
		other := filepath.Join(e.rootDir, "workspaces", "otro", "repositories", "api")
		if err := os.MkdirAll(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, mirror); err != nil {
			t.Fatal(err)
		}
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
		if _, err := os.Lstat(e.wsDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía crearse nada: %v", err)
		}
	})

	t.Run("Corte durante el clonado", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.port.afterApply = func() { e.conn.cut() }
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "no quedó registrado", serverLogRel) {
			t.Errorf("mensaje = %v", err)
		}
		e.requireNotRegistered(t)
		if _, err := os.Lstat(e.wsDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el target debía revertirse: %v", err)
		}
		e.requireNoForward(t)
	})

	t.Run("El reenvío se corta durante el clonado", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		cut := filepath.Join(t.TempDir(), "cortar")
		e.fwd.env = []string{"YOBY_TEST_FORWARD_CUT_FILE=" + cut}
		e.port.beforeApply = func(ctx context.Context) error {
			writeFixture(t, cut, "", 0o600)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
			return errors.New("fatal: Could not read from remote repository")
		}
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "Broken pipe", "no quedó registrado") || strings.Contains(err.Error(), "Could not read") {
			t.Errorf("debía informarse el corte del reenvío: %v", err)
		}
		e.requireNotRegistered(t)
		e.requireNoForward(t)
	})

	t.Run("Corte al cerrar el reenvío, antes del plan del host", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.port.beforeRemoveForward = func() { e.conn.cut() }
		hostRan := false
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error { hostRan = true; return nil }}
		_, err := e.create(t, app)
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "no quedó registrado", serverLogRel) {
			t.Errorf("mensaje = %v", err)
		}
		if hostRan {
			t.Error("el plan del host no debía correr después del corte")
		}
		e.requireNotRegistered(t)
		if _, err := os.Lstat(e.wsDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el servidor debía revertir el target: %v", err)
		}
		e.requireNoForward(t)

		// Reintento: la misma orden completa la creación.
		e.port.beforeRemoveForward = nil
		if _, err := e.create(t, &phaseApplier{real: local.NewExecutor()}); err != nil {
			t.Fatalf("reintento: %v", err)
		}
		e.requireRegistered(t)
		e.requireNoForward(t)
	})

	// La raíz y la carpeta del workspace se validan antes de exponer el
	// agente: sin ssh-add ni reenvío (design.md decisión 12).
	for _, tc := range []struct{ name, code string }{
		{"raíz insegura", "workspace.insecure_root"},
		{"carpeta ocupada", "workspace.dir_exists"},
	} {
		t.Run(tc.name+": sin agente ni reenvío", func(t *testing.T) {
			e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
			perm := os.FileMode(0o700)
			if tc.code == "workspace.insecure_root" {
				perm = 0o777
			} else if err := os.MkdirAll(e.wsDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(e.rootDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(e.rootDir, perm); err != nil {
				t.Fatal(err)
			}
			app := &phaseApplier{real: local.NewExecutor()}
			_, err := e.create(t, app)
			requireCode(t, err, tc.code, CategoryGeneral)
			if app.agentPlans != 0 || len(e.fwd.cmds) != 0 {
				t.Errorf("no debía exponer el agente: %d planes del agente, %d reenvíos", app.agentPlans, len(e.fwd.cmds))
			}
			e.requireNotRegistered(t)
		})
	}

	t.Run("Corte mientras se hace el commit, y el commit termina", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.branch = "fix/corte"
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error { e.conn.cut(); return nil }}
		_, err := e.create(t, app)
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "quedó registrado", "yoby open api-fix") {
			t.Errorf("mensaje = %v", err)
		}
		e.requireRegistered(t)
		e.requireBranchInTOML(t)
		if _, err := os.Lstat(e.wsDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("sin confirmar, el target debía revertirse: %v", err)
		}
	})

	t.Run("Acuse de la confirmación perdido", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.branch = "fix/acuse"
		e.port.afterConfirm = func() { e.conn.cut() }
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !strings.Contains(err.Error(), "yoby open api-fix") {
			t.Errorf("mensaje = %v", err)
		}
		e.requireRegistered(t)
		e.requireBranchInTOML(t)
		repo := filepath.Join(e.wsDir(), "repositories", "api")
		if got := strings.TrimSpace(runGit(t, repo, "rev-parse", "--abbrev-ref", "HEAD")); got != "fix/acuse" {
			t.Errorf("el servidor ya había confirmado el repo en fix/acuse: %q", got)
		}
	})

	t.Run("El commit falla: sin restos en el target", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error { return errors.New("git commit falló") }}
		_, err := e.create(t, app)
		requireCode(t, err, "workspace.create_failed", CategoryGeneral)
		e.requireNotRegistered(t)
		if _, err := os.Lstat(e.wsDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el target debía revertirse: %v", err)
		}
	})

	t.Run("Reversión que falla con canal: causa, ruta y acción", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.port.afterApply = func() { writeFixture(t, filepath.Join(e.wsDir(), "ajeno"), "x", 0o600) }
		app := &phaseApplier{real: local.NewExecutor(), host: func(plan.Plan) error { return errors.New("git commit falló") }}
		_, err := e.create(t, app)
		requireCode(t, err, "workspace.create_failed", CategoryGeneral)
		if !containsAll(err.Error(), "git commit falló", e.wsDir(), "aparta") {
			t.Errorf("mensaje = %v", err)
		}
		e.requireNotRegistered(t)
	})

	t.Run("Limpieza que falla después de un corte", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.port.afterApply = func() {
			writeFixture(t, filepath.Join(e.wsDir(), "ajeno"), "lo que el usuario dejó", 0o600)
			e.conn.cut()
		}
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "no quedó registrado", filepath.Join(e.targetHome, serverLogRel)) {
			t.Errorf("mensaje = %v", err)
		}
		e.requireNotRegistered(t)
		log := readServerLog(t, e)
		if !containsAll(log, "causa:", "antes de confirmar", e.wsDir(), "yoby open api-fix", "aparta") {
			t.Errorf("registro:\n%s", log)
		}
		// Recuperación: apartar la carpeta y repetir la orden original.
		aside := e.wsDir() + "-apartado"
		if err := os.Rename(e.wsDir(), aside); err != nil {
			t.Fatal(err)
		}
		e.port.afterApply = nil
		if _, err := e.create(t, &phaseApplier{real: local.NewExecutor()}); err != nil {
			t.Fatalf("repetir create: %v", err)
		}
		if data, _ := os.ReadFile(filepath.Join(aside, "ajeno")); string(data) != "lo que el usuario dejó" {
			t.Errorf("lo apartado debía conservarse: %q", data)
		}
	})

	t.Run("Limpieza que falla después del commit", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		e.port.afterApply = func() { writeFixture(t, filepath.Join(e.wsDir(), "ajeno"), "x", 0o600) }
		app := &phaseApplier{real: local.NewExecutor(), afterHost: func() { e.conn.cut() }}
		_, err := e.create(t, app)
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "quedó registrado", "yoby open api-fix") || strings.Contains(err.Error(), "no quedó") {
			t.Errorf("mensaje = %v", err)
		}
		e.requireRegistered(t)
	})

	t.Run("Socket del host demasiado largo", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		long := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
		if err := os.MkdirAll(long, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_RUNTIME_DIR", long)
		_, err := e.create(t, &phaseApplier{real: local.NewExecutor()})
		requireCode(t, err, "identity.socket_path_too_long", CategoryGeneral)
		if !containsAll(err.Error(), long, "XDG_RUNTIME_DIR") || strings.Contains(err.Error(), "raíz") {
			t.Errorf("debía sugerir otro XDG_RUNTIME_DIR, no otra raíz: %v", err)
		}
		e.requireNotRegistered(t)
		if _, err := os.Lstat(e.wsDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía clonarse nada: %v", err)
		}
	})

	t.Run("Agente local del servidor: agent.sock no cambia", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		agents := filepath.Join(e.rootDir, "user", "ssh-agents", "cliente")
		if err := os.MkdirAll(agents, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("agent-local.sock", filepath.Join(agents, "agent.sock")); err != nil {
			t.Fatal(err)
		}
		if _, err := e.create(t, &phaseApplier{real: local.NewExecutor()}); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(filepath.Join(agents, "agent.sock")); err != nil || got != "agent-local.sock" {
			t.Errorf("agent.sock debía seguir igual: %q, %v", got, err)
		}
		if entries, _ := os.ReadDir(agents); len(entries) != 1 {
			t.Errorf("la carpeta del agente del servidor no debía cambiar: %v", entries)
		}
	})

	t.Run("Raíz larga en un servidor", func(t *testing.T) {
		e := newRemoteCreateEnv(t, createBareRepo(t, t.TempDir(), "api"))
		long := filepath.Join(e.targetHome, strings.Repeat("r", 100))
		if _, err := TargetAdd(e.ctx, TargetAddOptions{ID: "largo", SSH: "largo", Root: long}); err != nil {
			t.Fatal(err)
		}
		_, err := workspaceCreateAt(e.ctx, e.catDir, e.localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api", Target: "largo"}, &phaseApplier{real: local.NewExecutor()})
		if err != nil {
			t.Fatalf("la raíz larga del target no limita el socket del host: %v", err)
		}
		<-e.conn.done
		if _, err := os.Stat(filepath.Join(long, "workspaces", "api-fix", "repositories", "api")); err != nil {
			t.Errorf("el repositorio debía clonarse: %v", err)
		}
	})
}

// cloneSpy aplica de verdad y anota, en el momento de clonar, el entorno de
// Git y las llaves del agente que ese entorno nombra.
type cloneSpy struct {
	planApplier
	real  *local.Executor
	env   map[string]string
	keys  []string
	ready bool
}

func newCloneSpy(inner planApplier) *cloneSpy {
	return &cloneSpy{planApplier: inner, real: local.NewExecutor()}
}

func (c *cloneSpy) observe(p plan.Plan) {
	for _, s := range p.Steps {
		if g, ok := s.(plan.GitCloneStep); ok {
			c.env = g.Env
			c.keys = agentKeys(g.Env["SSH_AUTH_SOCK"])
			c.ready = agentReady(g.Env["SSH_AUTH_SOCK"])
		}
	}
}

func (c *cloneSpy) Apply(ctx context.Context, p plan.Plan) error {
	c.observe(p)
	return c.planApplier.Apply(ctx, p)
}

func (c *cloneSpy) ApplyRetained(ctx context.Context, p plan.Plan) (*local.Retained, error) {
	c.observe(p)
	return c.real.ApplyRetained(ctx, p)
}

// requireTemporaryClone exige que el clonado haya usado el agente propio, con
// la llave de local.toml y por su socket, y que al terminar no quede nada de él.
func requireTemporaryClone(t *testing.T, spy *cloneSpy, agentDir string) {
	t.Helper()
	socket := filepath.Join(agentDir, "agent-local.sock")
	if spy.env["SSH_AUTH_SOCK"] != socket || !strings.HasPrefix(spy.env["GIT_SSH_COMMAND"], "ssh -F ") {
		t.Errorf("entorno del clonado = %v, esperaba el socket propio", spy.env)
	}
	if !slices.Equal(spy.keys, []string{"cliente"}) || spy.ready {
		t.Errorf("durante el clonado: llaves %q, listo %v; esperaba solo cliente en un agente temporal", spy.keys, spy.ready)
	}
	for _, name := range []string{"agent-local.sock", "agent.pid", "agent.ready"} {
		if _, err := os.Lstat(filepath.Join(agentDir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía quedar %s: %v", name, err)
		}
	}
	config := strings.TrimSuffix(strings.TrimPrefix(spy.env["GIT_SSH_COMMAND"], "ssh -F '"), "'")
	if _, err := os.Lstat(filepath.Dir(config)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no debía quedar el config SSH %s: %v", config, err)
	}
}

// Spec identidades, «Clonado temporal con la publicación de otro host» y
// «Clonado temporal sin publicación», con `workspace create`.
func TestWorkspaceCreateTemporaryAgent(t *testing.T) {
	for _, foreign := range []bool{true, false} {
		t.Run(fmt.Sprintf("publicación ajena viva: %v", foreign), func(t *testing.T) {
			ctx, catDir, localFile, targetRoot := createOriginEnv(t, createBareRepo(t, t.TempDir(), "api"))
			agentDir := filepath.Join(targetRoot, "user", "ssh-agents", "cliente")
			want := ""
			if foreign {
				want, _ = foreignPublication(t, agentDir)
				if err := os.Chmod(targetRoot, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			spy := newCloneSpy(local.NewExecutor())
			if _, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "web-fix", Project: "api"}, spy); err != nil {
				t.Fatal(err)
			}
			requireTemporaryClone(t, spy, agentDir)
			if got := linkOf(t, filepath.Join(agentDir, "agent.sock")); got != want {
				t.Errorf("agent.sock -> %q, esperaba %q sin cambios", got, want)
			}
		})
	}
}

// El ícono de workspace create (ADR-0042): se valida antes de crear nada, Check
// devuelve el resuelto y la ficha solo lo declara si no es el de por defecto.
func TestWorkspaceCreateIcon(t *testing.T) {
	ctx, catDir, localFile, targetRoot := createOriginEnv(t)
	writeProjectTOML(t, catDir, "id = \"api\"\nidentities = [\"cliente\"]\nicon = \"dogs:api\"\n")
	runGit(t, catDir, "commit", "-q", "-am", "ícono del proyecto")
	head := runGit(t, catDir, "rev-parse", "HEAD")

	for name, raw := range map[string]string{"estilo no admitido": "acuarela:web", "vacío": "", "semilla inválida": "rings:Mi Semilla"} {
		for _, check := range []bool{true, false} {
			rec := &recordingApplier{real: local.NewExecutor()}
			_, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "web", Project: "api", SetIcon: true, Icon: raw, Check: check}, rec)
			requireCode(t, err, "workspace.invalid_icon", CategoryGeneral)
			if name == "estilo no admitido" && !strings.Contains(err.Error(), "shapes, ") {
				t.Errorf("%s: el error no lista los estilos: %v", name, err)
			}
			if len(rec.plans) != 0 {
				t.Errorf("%s: se aplicaron %d planes", name, len(rec.plans))
			}
		}
	}
	if _, err := os.Stat(targetRoot); !os.IsNotExist(err) {
		t.Errorf("se creó la raíz del target %s", targetRoot)
	}
	if got := runGit(t, catDir, "rev-parse", "HEAD"); got != head {
		t.Error("el catálogo tiene un commit nuevo")
	}

	for _, c := range []struct {
		name, id string
		setIcon  bool
		icon     string
		want     string
		declared bool
	}{
		{name: "sin --icon", id: "api-srv", want: "dogs:api-srv"},
		{name: "el de por defecto", id: "api-def", setIcon: true, icon: "dogs:api-def", want: "dogs:api-def"},
		{name: "uno propio", id: "api-otro", setIcon: true, icon: "rings:remoto", want: "rings:remoto", declared: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			opts := WorkspaceCreateOptions{ID: c.id, Project: "api", SetIcon: c.setIcon, Icon: c.icon}
			opts.Check = true
			res, err := workspaceCreateAt(ctx, catDir, localFile, opts, &recordingApplier{real: local.NewExecutor()})
			if err != nil || res.Icon != c.want {
				t.Fatalf("Check: %+v, %v", res, err)
			}
			opts.Check = false
			if res, err = workspaceCreateAt(ctx, catDir, localFile, opts, &phaseApplier{real: local.NewExecutor()}); err != nil || res.Icon != c.want {
				t.Fatalf("create: %+v, %v", res, err)
			}
			data, err := os.ReadFile(filepath.Join(catDir, "workspaces", c.id+".toml"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(data), "icon = "); got != c.declared {
				t.Errorf("la ficha declara icon = %v, esperaba %v:\n%s", got, c.declared, data)
			}
			cat, err := loadValidCatalog(catDir)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := catalog.ParseID(c.id)
			ws := cat.Workspaces()[id]
			if got := ws.Icon(cat.Projects()[ws.Project()]).String(); got != c.want {
				t.Errorf("ícono = %q, esperaba %q", got, c.want)
			}
		})
	}
}

// Una edición mientras create ya escribió la ficha y no hizo su commit:
// workspace.busy, y la ficha queda como la escribió create (ADR-0042).
func TestWorkspaceEditWhileCreating(t *testing.T) {
	ctx, catDir, localFile, _ := createOriginEnv(t)
	card := filepath.Join(catDir, "workspaces", "api-fix.toml")
	var editErr error
	var written string
	app := &phaseApplier{real: local.NewExecutor(), host: func(p plan.Plan) error {
		// La ficha escrita y sin commit: el paso de escritura del plan.
		for _, s := range p.Steps {
			if w, ok := s.(plan.WriteFileStep); ok && w.Path == card {
				written = w.Content
				writeFixture(t, card, w.Content, 0o644)
			}
		}
		_, editErr = workspaceEditAt(ctx, catDir, WorkspaceEditOptions{ID: "api-fix", SetIcon: true, Icon: "rings:x"}, local.NewExecutor())
		return nil
	}}
	if _, err := workspaceCreateAt(ctx, catDir, localFile, WorkspaceCreateOptions{ID: "api-fix", Project: "api"}, app); err != nil {
		t.Fatal(err)
	}
	requireCode(t, editErr, "workspace.busy", CategoryGeneral)
	data, err := os.ReadFile(card)
	if err != nil || written == "" || string(data) != written {
		t.Errorf("ficha = %q, esperaba %q (%v)", data, written, err)
	}
	if status := runGit(t, catDir, "status", "--porcelain"); status != "" {
		t.Errorf("el catálogo quedó con cambios:\n%s", status)
	}
	// Terminada la creación, se edita.
	if res, err := workspaceEditAt(ctx, catDir, WorkspaceEditOptions{ID: "api-fix", SetIcon: true, Icon: "rings:x"}, local.NewExecutor()); err != nil || !res.Changed {
		t.Errorf("después de crear: %+v, %v", res, err)
	}
}
