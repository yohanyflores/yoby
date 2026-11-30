package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

func loadOpenTestCatalog(t *testing.T) catalog.Catalog {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"yoby.toml":               "format = 1\n",
		"identities/cliente.toml": "id = \"cliente\"\n",
		"targets/laptop.toml":     "id = \"laptop\"\nroot = \"/tmp/yb\"\n",
		"projects/vacio/project.toml": `id = "vacio"
identities = ["cliente"]
`,
		"projects/api/project.toml": `id = "api"
identities = ["cliente"]

[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "git@github.com:org/shared.git"
`,
		"workspaces/vacio-dev.toml": `id = "vacio-dev"
project = "vacio"
target = "laptop"
identity = "cliente"
`,
		"workspaces/api-fix.toml": `id = "api-fix"
project = "api"
target = "laptop"
identity = "cliente"
branch = "fix-login"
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
	return cat
}

func TestRenderDevcontainerJSONMatchesGolden(t *testing.T) {
	cat := loadOpenTestCatalog(t)

	cases := []struct {
		name       string
		wsID       string
		projID     string
		goldenFile string
	}{
		{
			name:       "proyecto sin repositorios",
			wsID:       "vacio-dev",
			projID:     "vacio",
			goldenFile: "testdata/devcontainer_no_repos.golden.json",
		},
		{
			name:       "proyecto con dos repositorios",
			wsID:       "api-fix",
			projID:     "api",
			goldenFile: "testdata/devcontainer_two_repos.golden.json",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wsID, _ := catalog.ParseID(tc.wsID)
			projID, _ := catalog.ParseID(tc.projID)
			proj := cat.Projects()[projID]

			got, hash1, err := RenderDevcontainerJSON(DevcontainerConfigInput{
				WorkspaceID:  wsID,
				Project:      proj,
				WorkspaceDir: "/tmp/yb/workspaces/" + tc.wsID,
				AgentDir:     "/tmp/yb/user/identities/cliente/agent",
				ImageRef:     experience.DefaultImageRef,
				ImageID:      "sha256:1111111111111111111111111111111111111111111111111111111111111111",
			})
			if err != nil {
				t.Fatalf("RenderDevcontainerJSON falló: %v", err)
			}

			// El hash de configuración no debe depender de ImageID.
			_, hash2, err := RenderDevcontainerJSON(DevcontainerConfigInput{
				WorkspaceID:  wsID,
				Project:      proj,
				WorkspaceDir: "/tmp/yb/workspaces/" + tc.wsID,
				AgentDir:     "/tmp/yb/user/identities/cliente/agent",
				ImageRef:     experience.DefaultImageRef,
				ImageID:      "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			})
			if err != nil {
				t.Fatal(err)
			}
			if hash1 != hash2 {
				t.Errorf("ConfigHash cambió al variar solo ImageID: %q vs %q", hash1, hash2)
			}

			wantBytes, err := os.ReadFile(tc.goldenFile)
			if err != nil {
				t.Fatalf("leer golden %s: %v\ngenerado:\n%s", tc.goldenFile, err, got)
			}
			if got != string(wantBytes) {
				t.Errorf("JSON generado difiere de %s:\nobtuvo:\n%s\nesperaba:\n%s", tc.goldenFile, got, string(wantBytes))
			}
		})
	}
}

func TestPlanOpenOrderAndCheckpoints(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")

	ws := cat.Workspaces()[wsID]
	proj := cat.Projects()[projID]
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{ThisTarget: "laptop"}, "/home/ana")
	rtPaths, _, err := target.ResolveRuntimePaths(resolved.RootDir, "amd64", target.DefaultRuntimeSpec())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("orden completo con runtime faltante y dos repositorios faltantes", func(t *testing.T) {
		res, err := PlanOpen(OpenPlanInput{
			Workspace:    ws,
			Project:      proj,
			Target:       resolved,
			Observation:  OpenObservation{ExistingRepos: map[string]bool{}},
			RuntimePaths: rtPaths,
			RuntimeSteps: []plan.Step{
				plan.MkdirStep{Path: rtPaths.RuntimeDir, Perm: 0o755},
				plan.RuntimeInstallStep{Name: "node", URL: "https://example/node.tgz", Checksum: "sha256:00", CacheFile: "/c/n", DestDir: rtPaths.NodeDir},
			},
			OwnerUID:     1000,
			ImageRef:     experience.DefaultImageRef,
			ImageID:      "sha256:abc",
			IdentityKeys: []string{"/home/ana/.ssh/cliente"},
			SSHConfigDir: "/tmp/yoby-ssh-test",
			HomeDir:      "/home/ana",
			Recreate:     true,
		})
		if err != nil {
			t.Fatalf("PlanOpen falló: %v", err)
		}

		// Paso 0: raíz con 0700 antes que el runtime.
		first, ok := res.Plan.Steps[0].(plan.MkdirStep)
		if !ok || first.Path != resolved.RootDir || first.Perm != 0o700 {
			t.Fatalf("primer paso = %#v, esperaba MkdirStep(%s, 0700)", res.Plan.Steps[0], resolved.RootDir)
		}

		// Verificar el orden relativo de hitos clave.
		idxStructCP := -1
		idxRuntime := -1
		idxRuntimeCP := -1
		idxAgent := -1
		idxClone1 := -1
		idxBranch := -1
		idxRepo1CP := -1
		idxClone2 := -1
		idxRepo2CP := -1
		idxAgentStop := -1
		idxWriteCfg := -1
		idxUp := -1

		for i, s := range res.Plan.Steps {
			switch st := s.(type) {
			case plan.CheckpointStep:
				switch st.Label {
				case "estructura":
					idxStructCP = i
				case "runtime":
					idxRuntimeCP = i
				case "repo:api":
					idxRepo1CP = i
				case "repo:shared":
					idxRepo2CP = i
				}
			case plan.RuntimeInstallStep:
				idxRuntime = i
			case plan.AgentStartStep:
				idxAgent = i
			case plan.AgentStopStep:
				idxAgentStop = i
			case plan.GitCloneStep:
				if strings.HasSuffix(st.Dir, "/api") {
					idxClone1 = i
				} else if strings.HasSuffix(st.Dir, "/shared") {
					idxClone2 = i
				}
			case plan.GitSwitchBranchStep:
				idxBranch = i
			case plan.WriteFileStep:
				if st.Path == res.DevcontainerPath && st.Atomic {
					idxWriteCfg = i
				}
			case plan.DevcontainerUpStep:
				idxUp = i
				if !st.Recreate {
					t.Errorf("DevcontainerUpStep.Recreate = false, esperaba true")
				}
			}
		}

		order := []struct {
			name string
			idx  int
		}{
			{"checkpoint estructura", idxStructCP},
			{"runtime install", idxRuntime},
			{"checkpoint runtime", idxRuntimeCP},
			{"agent start", idxAgent},
			{"clone api", idxClone1},
			{"switch branch api", idxBranch},
			{"checkpoint repo:api", idxRepo1CP},
			{"clone shared", idxClone2},
			{"checkpoint repo:shared", idxRepo2CP},
			{"agent stop antes de devcontainer up", idxAgentStop},
			{"write devcontainer.json", idxWriteCfg},
			{"devcontainer up", idxUp},
		}
		for i, cur := range order {
			if cur.idx < 0 {
				t.Fatalf("falta %s en el plan", cur.name)
			}
			if i > 0 && cur.idx <= order[i-1].idx {
				t.Errorf("orden incorrecto: %s (idx %d) debe ir después de %s (idx %d)", cur.name, cur.idx, order[i-1].name, order[i-1].idx)
			}
		}
		if len(res.Plan.AlwaysSteps) == 0 {
			t.Errorf("esperaba AlwaysSteps para detener el agente y limpiar el config SSH")
		}
	})

	t.Run("sin repositorios faltantes no incluye agente ni clonado", func(t *testing.T) {
		res, err := PlanOpen(OpenPlanInput{
			Workspace:    ws,
			Project:      proj,
			Target:       resolved,
			Observation:  OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
			RuntimePaths: rtPaths,
			OwnerUID:     1000,
			ImageRef:     experience.DefaultImageRef,
			ImageID:      "sha256:abc",
			HomeDir:      "/home/ana",
		})
		if err != nil {
			t.Fatalf("PlanOpen sin repos faltantes falló: %v", err)
		}
		if len(res.ClonedRepos) != 0 {
			t.Errorf("esperaba 0 repos clonados, obtuvo %d", len(res.ClonedRepos))
		}
		if len(res.Plan.AlwaysSteps) != 0 {
			t.Errorf("no debía tener AlwaysSteps sin agente, obtuvo %d", len(res.Plan.AlwaysSteps))
		}
		for _, s := range res.Plan.Steps {
			switch s.Kind() {
			case plan.KindAgentStart, plan.KindAgentAddKey, plan.KindAgentStop, plan.KindGitClone, plan.KindGitSwitchBranch:
				t.Errorf("no debía incluir paso %s cuando todos los repos existen", s.Kind())
			}
		}
	})

	t.Run("si solo falta el segundo repositorio no toca ni cambia rama del principal", func(t *testing.T) {
		res, err := PlanOpen(OpenPlanInput{
			Workspace:    ws,
			Project:      proj,
			Target:       resolved,
			Observation:  OpenObservation{ExistingRepos: map[string]bool{"api": true}},
			RuntimePaths: rtPaths,
			OwnerUID:     1000,
			ImageRef:     experience.DefaultImageRef,
			ImageID:      "sha256:abc",
			IdentityKeys: []string{"/home/ana/.ssh/cliente"},
			SSHConfigDir: "/tmp/yoby-ssh-test",
			HomeDir:      "/home/ana",
		})
		if err != nil {
			t.Fatalf("PlanOpen falló: %v", err)
		}
		if len(res.ClonedRepos) != 1 || res.ClonedRepos[0].Name != "shared" {
			t.Fatalf("ClonedRepos = %+v, esperaba solo shared", res.ClonedRepos)
		}
		for _, s := range res.Plan.Steps {
			if s.Kind() == plan.KindGitSwitchBranch {
				t.Errorf("no debía cambiar de rama si el principal ya existía")
			}
		}
	})
}
