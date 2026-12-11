package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

func loadTestCatalog(t *testing.T) (string, catalog.Catalog) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"yoby.toml":               "format = 1\n",
		"identities/cliente.toml": "id = \"cliente\"\n",
		"targets/laptop.toml":     "id = \"laptop\"\nroot = \"/tmp/yb\"\n",
		"projects/api/project.toml": `id = "api"
identities = ["cliente"]

[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "git@github.com:org/shared.git"
`,
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatalf("catalog.Load falló: %v", err)
	}
	return dir, cat
}

func TestObserveTargetFollowsSymlinkOnRoot(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "real-root")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(base, "link-root")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatal(err)
	}

	obs, err := ObserveTarget(linkRoot, filepath.Join(linkRoot, "workspaces", "ws-1"))
	if err != nil {
		t.Fatalf("ObserveTarget falló: %v", err)
	}
	if !obs.RootExists || !obs.RootIsDir {
		t.Fatalf("esperaba raíz existente como directorio, obtuvo %+v", obs)
	}
	if obs.RootPerm != 0o755 {
		t.Errorf("RootPerm = %04o, esperaba 0755 (os.Stat debe seguir el enlace simbólico)", obs.RootPerm)
	}
	if obs.WorkspaceExists {
		t.Errorf("WorkspaceExists = true, esperaba false")
	}
}

func TestPlanCreatePureAndOrdered(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")

	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	// Verificar que PlanCreate no toca el disco (ni crea /tmp/yb ni workspaces/api-fix.toml).
	res, err := PlanCreate(CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		Branch:       "fix-login",
		Observation:  TargetObservation{},
		AgentAlive:   false,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatalf("PlanCreate falló: %v", err)
	}

	if _, statErr := os.Stat(res.CatalogFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("PlanCreate no debe tocar el disco; %s existe", res.CatalogFile)
	}

	// El último paso del plan debe ser GitCommitStep con solo workspaces/api-fix.toml.
	if len(res.Plan.Steps) == 0 {
		t.Fatal("el plan no tiene pasos")
	}
	last := res.Plan.Steps[len(res.Plan.Steps)-1]
	commitStep, ok := last.(plan.GitCommitStep)
	if !ok {
		t.Fatalf("el último paso debe ser GitCommitStep, obtuvo %T", last)
	}
	if len(commitStep.Files) != 1 || commitStep.Files[0] != "workspaces/api-fix.toml" {
		t.Errorf("commit files = %v, esperaba [workspaces/api-fix.toml]", commitStep.Files)
	}

	// Debe tener pasos Always para detener agente y borrar config SSH temporal.
	var hasStop, hasRemoveSSH bool
	for _, s := range res.Plan.AlwaysSteps {
		if s.Kind() == plan.KindAgentStop {
			hasStop = true
		}
		if rm, ok := s.(plan.RemoveStep); ok && rm.Path == "/tmp/yoby-ssh-test" {
			hasRemoveSSH = true
		}
	}
	if !hasStop || !hasRemoveSSH {
		t.Errorf("AlwaysSteps incompletos: hasStop=%v hasRemoveSSH=%v", hasStop, hasRemoveSSH)
	}

	// Solo el principal recibe GitSwitchBranchStep.
	switchCount := 0
	for _, s := range res.Plan.Steps {
		if sw, ok := s.(plan.GitSwitchBranchStep); ok {
			switchCount++
			if !strings.HasSuffix(sw.Dir, "/repositories/api") || sw.Branch != "fix-login" {
				t.Errorf("GitSwitchBranchStep inesperado: %+v", sw)
			}
		}
	}
	if switchCount != 1 {
		t.Errorf("esperaba 1 GitSwitchBranchStep (solo principal), obtuvo %d", switchCount)
	}

	// lanes/ debe crearse anclada a la raíz del target con permisos 0755.
	var hasAnchoredLanes bool
	for _, s := range res.Plan.Steps {
		if am, ok := s.(plan.AnchoredMkdirStep); ok &&
			am.Root == resolved.RootDir && am.Rel == "workspaces/api-fix/lanes" && am.Perm == 0o755 {
			hasAnchoredLanes = true
		}
	}
	if !hasAnchoredLanes {
		t.Errorf("el plan de creación debe crear workspaces/api-fix/lanes con AnchoredMkdirStep(0755)")
	}
}

func TestPlanCreateRejectsInsecureRootAndExistingDir(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")

	t.Run("raíz accesible por otros falla con ErrInsecureRoot", func(t *testing.T) {
		_, err := PlanCreate(CreatePlanInput{
			CatalogDir:   catDir,
			WorkspaceID:  wsID,
			Project:      cat.Projects()[projID],
			Target:       resolved,
			IdentityID:   identID,
			Observation:  TargetObservation{RootExists: true, RootIsDir: true, RootPerm: 0o755},
			SSHConfigDir: "/tmp/ssh-1",
			HomeDir:      "/home/ana",
		})
		if !errors.Is(err, ErrInsecureRoot) {
			t.Fatalf("esperaba ErrInsecureRoot, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), "/tmp/yb") || !strings.Contains(err.Error(), "755") {
			t.Errorf("el error %q debe indicar la raíz y los permisos 755", err.Error())
		}
	})

	t.Run("carpeta de workspace ya existente falla con ErrWorkspaceDirExists", func(t *testing.T) {
		_, err := PlanCreate(CreatePlanInput{
			CatalogDir:   catDir,
			WorkspaceID:  wsID,
			Project:      cat.Projects()[projID],
			Target:       resolved,
			IdentityID:   identID,
			Observation:  TargetObservation{RootExists: true, RootIsDir: true, RootPerm: 0o700, WorkspaceExists: true},
			SSHConfigDir: "/tmp/ssh-1",
			HomeDir:      "/home/ana",
		})
		if !errors.Is(err, ErrWorkspaceDirExists) {
			t.Fatalf("esperaba ErrWorkspaceDirExists, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), "api-fix") {
			t.Errorf("el error %q debe indicar la ruta existente", err.Error())
		}
	})

	t.Run("raíz demasiado larga falla con ErrSocketPathTooLong", func(t *testing.T) {
		longRoot := "/" + strings.Repeat("r", 80)
		resolvedLong := target.Resolved{
			Target:  cat.Targets()[tgtID],
			Kind:    target.KindThisMachine,
			RootDir: longRoot,
		}
		_, err := PlanCreate(CreatePlanInput{
			CatalogDir:   catDir,
			WorkspaceID:  wsID,
			Project:      cat.Projects()[projID],
			Target:       resolvedLong,
			IdentityID:   identID,
			Observation:  TargetObservation{},
			SSHConfigDir: "/tmp/ssh-1",
			HomeDir:      "/home/ana",
		})
		if !errors.Is(err, identity.ErrSocketPathTooLong) {
			t.Fatalf("esperaba ErrSocketPathTooLong, obtuvo: %v", err)
		}
	})
}

// user/mise/, user/profile/ y user/agents/ son parte de la estructura con 0700
// (spec workspaces, "Estructura del workspace").
func TestPlanCreateUserDirs(t *testing.T) {
	catDir, cat := loadTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	identID, _ := catalog.ParseID("cliente")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
	resolved.RootDir = filepath.Join(t.TempDir(), "yb")
	res, err := PlanCreate(CreatePlanInput{
		CatalogDir:   catDir,
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		Target:       resolved,
		IdentityID:   identID,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatal(err)
	}
	applyUserDirs(t, res.Plan, resolved.RootDir)
}
