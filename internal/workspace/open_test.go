package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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

const (
	testImageID1 = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	testImageID2 = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

// checkGolden compara got con el archivo de referencia; con YOBY_UPDATE_GOLDEN=1 lo reescribe.
func checkGolden(t *testing.T, path, got string) {
	t.Helper()
	if os.Getenv("YOBY_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("leer golden %s: %v\ngenerado:\n%s", path, err, got)
	}
	if got != string(want) {
		t.Errorf("contenido generado difiere de %s:\nobtuvo:\n%s\nesperaba:\n%s", path, got, want)
	}
}

func TestRenderComposeJSONMatchesGolden(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	cases := []struct {
		name, wsID, projID, root, golden string
	}{
		{"proyecto sin repositorios", "vacio-dev", "vacio", "/tmp/yb", "testdata/compose_no_repos.golden.json"},
		{"proyecto con dos repositorios", "api-fix", "api", "/tmp/yb", "testdata/compose_two_repos.golden.json"},
		{"raíz con $", "api-fix", "api", "/tmp/y$HOME${X}b", "testdata/compose_dollar_root.golden.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wsID, _ := catalog.ParseID(tc.wsID)
			projID, _ := catalog.ParseID(tc.projID)
			in := ComposeConfigInput{
				WorkspaceID:  wsID,
				Project:      cat.Projects()[projID],
				WorkspaceDir: tc.root + "/workspaces/" + tc.wsID,
				AgentDir:     tc.root + "/user/identities/cliente/agent",
				ImageRef:     experience.DefaultImageRef,
				OwnerUID:     1000,
				OwnerGID:     1000,
			}
			got, hash, err := RenderComposeJSON(in)
			if err != nil {
				t.Fatalf("RenderComposeJSON: %v", err)
			}
			checkGolden(t, tc.golden, got)

			var doc struct {
				Services map[string]struct {
					Volumes []struct {
						Source string `json:"source"`
						Bind   struct {
							CreateHostPath *bool `json:"create_host_path"`
						} `json:"bind"`
					} `json:"volumes"`
					Labels map[string]string `json:"labels"`
				} `json:"services"`
			}
			if err := json.Unmarshal([]byte(got), &doc); err != nil {
				t.Fatalf("compose.json no es JSON válido: %v", err)
			}
			svc, ok := doc.Services[ComposeService]
			if !ok || len(doc.Services) != 1 {
				t.Fatalf("esperaba un único servicio %q, obtuvo %v", ComposeService, doc.Services)
			}
			if len(svc.Volumes) != 5 {
				t.Errorf("esperaba los cinco montajes, obtuvo %d", len(svc.Volumes))
			}
			for _, v := range svc.Volumes {
				if v.Bind.CreateHostPath == nil || *v.Bind.CreateHostPath {
					t.Errorf("el montaje %s debe llevar create_host_path: false", v.Source)
				}
				if strings.Contains(strings.ReplaceAll(v.Source, "$$", ""), "$") {
					t.Errorf("el montaje %s tiene un $ sin escapar", v.Source)
				}
			}
			if svc.Labels[LabelConfig] != hash {
				t.Errorf("la etiqueta %s = %q, esperaba el hash %q", LabelConfig, svc.Labels[LabelConfig], hash)
			}

			// El hash es determinista. No depende del ID de la imagen porque
			// ComposeConfigInput ni siquiera lo recibe: solo la referencia.
			if _, again, _ := RenderComposeJSON(in); again != hash {
				t.Errorf("el hash debe ser determinista: %q vs %q", hash, again)
			}

			// Sí depende del UID y del GID del usuario del target.
			in2 := in
			in2.OwnerGID = 1234
			_, hash2, _ := RenderComposeJSON(in2)
			if hash2 == hash {
				t.Errorf("el hash debe cambiar si cambia el GID del usuario del target")
			}
		})
	}
}

func TestComposeProjectNameAndPaths(t *testing.T) {
	wsID, _ := catalog.ParseID("api-fix")
	if got := ComposeProjectName(1000, wsID); got != "yoby-1000-api-fix" {
		t.Errorf("ComposeProjectName = %q", got)
	}
	if got := ComposeFilePath("/r/workspaces/api-fix"); got != "/r/workspaces/api-fix/.yoby/compose.json" {
		t.Errorf("ComposeFilePath = %q", got)
	}
	if got := ComposeEnvPath("/r/workspaces/api-fix"); got != "/r/workspaces/api-fix/.yoby/compose.env" {
		t.Errorf("ComposeEnvPath = %q", got)
	}
}

func composeOpenFixture(t *testing.T) (catalog.Workspace, catalog.Project, target.Resolved) {
	t.Helper()
	cat := loadOpenTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{ThisTarget: "laptop"}, "/home/ana")
	return cat.Workspaces()[wsID], cat.Projects()[projID], resolved
}

func stepKinds(p plan.Plan) []plan.StepKind {
	kinds := make([]plan.StepKind, 0, len(p.Steps))
	for _, s := range p.Steps {
		kinds = append(kinds, s.Kind())
	}
	return kinds
}

func TestPlanOpenComposeOrder(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)

	res, err := PlanOpenCompose(ComposeOpenPlanInput{
		Workspace:    ws,
		Project:      proj,
		Target:       resolved,
		Observation:  OpenObservation{ExistingRepos: map[string]bool{}},
		OwnerUID:     1000,
		OwnerGID:     1000,
		ImageRef:     experience.DefaultImageRef,
		IdentityKeys: []string{"/home/ana/.ssh/cliente"},
		SSHConfigDir: "/tmp/yoby-ssh-test",
		HomeDir:      "/home/ana",
	})
	if err != nil {
		t.Fatalf("PlanOpenCompose: %v", err)
	}

	first, ok := res.Plan.Steps[0].(plan.MkdirStep)
	if !ok || first.Path != resolved.RootDir || first.Perm != 0o700 {
		t.Fatalf("primer paso = %#v, esperaba MkdirStep(%s, 0700)", res.Plan.Steps[0], resolved.RootDir)
	}

	// Desde el checkpoint de estructura: agente, clonado con sus checkpoints,
	// parada del agente, configuración de compose y compose up. Sin runtime.
	kinds := stepKinds(res.Plan)
	start := -1
	for i, s := range res.Plan.Steps {
		if cp, ok := s.(plan.CheckpointStep); ok && cp.Label == "estructura" {
			start = i
		}
	}
	if start < 0 {
		t.Fatal("falta el checkpoint de estructura")
	}
	// Hitos del plan: los detalles internos del agente (sockets, enlace, llave
	// y config SSH temporal) se prueban en internal/identity.
	yobyDir := resolved.WorkspaceDir(ws.ID()) + "/.yoby/"
	var tail []plan.StepKind
	for _, s := range res.Plan.Steps[start+1:] {
		switch st := s.(type) {
		case plan.AgentStartStep, plan.GitCloneStep, plan.GitSwitchBranchStep, plan.CheckpointStep,
			plan.AgentStopStep, plan.ContainerRemoveStep, plan.ImageRemoveStep, plan.ComposeUpStep:
			tail = append(tail, s.Kind())
		case plan.WriteFileStep:
			if strings.HasPrefix(st.Path, yobyDir) {
				tail = append(tail, s.Kind())
			}
		}
	}
	want := []plan.StepKind{
		plan.KindAgentStart,
		plan.KindGitClone, plan.KindGitSwitchBranch, plan.KindCheckpoint,
		plan.KindGitClone, plan.KindCheckpoint,
		plan.KindAgentStop,
		plan.KindWriteFile, plan.KindWriteFile,
		plan.KindComposeUp,
	}
	if !reflect.DeepEqual(tail, want) {
		t.Fatalf("orden de pasos tras la estructura:\n got  %v\n want %v", tail, want)
	}
	for _, k := range kinds {
		switch k {
		case plan.KindRuntimeInstall, plan.KindDevcontainerUp, plan.KindContainerRemove, plan.KindImageRemove:
			t.Errorf("el plan no debe incluir %s", k)
		}
	}

	n := len(res.Plan.Steps)
	cfg := res.Plan.Steps[n-3].(plan.WriteFileStep)
	env := res.Plan.Steps[n-2].(plan.WriteFileStep)
	up := res.Plan.Steps[n-1].(plan.ComposeUpStep)
	wsDir := resolved.WorkspaceDir(ws.ID())
	if cfg.Path != wsDir+"/.yoby/compose.json" || !cfg.Atomic || cfg.Content == "" {
		t.Errorf("escritura de compose.json = %+v", cfg)
	}
	if env.Path != wsDir+"/.yoby/compose.env" || !env.Atomic || env.Content != "" {
		t.Errorf("escritura de compose.env = %+v", env)
	}
	wantUp := plan.ComposeUpStep{
		Project:    "yoby-1000-api-fix",
		File:       wsDir + "/.yoby/compose.json",
		EnvFile:    wsDir + "/.yoby/compose.env",
		ProjectDir: wsDir + "/.yoby",
	}
	if up != wantUp {
		t.Errorf("ComposeUpStep = %+v, esperaba %+v", up, wantUp)
	}
	if res.ProjectName != "yoby-1000-api-fix" || res.ConfigHash == "" || len(res.ClonedRepos) != 2 {
		t.Errorf("resultado = %+v", res)
	}
	if len(res.Plan.AlwaysSteps) == 0 {
		t.Errorf("esperaba AlwaysSteps para detener el agente y limpiar el config SSH")
	}
}

func TestPlanOpenComposeWithoutMissingRepos(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	res, err := PlanOpenCompose(ComposeOpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		HomeDir:     "/home/ana",
	})
	if err != nil {
		t.Fatalf("PlanOpenCompose: %v", err)
	}
	for _, k := range stepKinds(res.Plan) {
		switch k {
		case plan.KindAgentStart, plan.KindAgentAddKey, plan.KindAgentStop, plan.KindGitClone, plan.KindGitSwitchBranch:
			t.Errorf("no debía incluir %s cuando todos los repositorios existen", k)
		}
	}
	if len(res.Plan.AlwaysSteps) != 0 || len(res.ClonedRepos) != 0 {
		t.Errorf("sin repositorios faltantes: AlwaysSteps=%d ClonedRepos=%d", len(res.Plan.AlwaysSteps), len(res.ClonedRepos))
	}
	if last := res.Plan.Steps[len(res.Plan.Steps)-1]; last.Kind() != plan.KindComposeUp {
		t.Errorf("el último paso debe ser compose_up, es %s", last.Kind())
	}
}

func TestPlanOpenComposeLegacyContainer(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	base := ComposeOpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		HomeDir:     "/home/ana",
	}
	derived := Container{ID: "legacy1", ImageID: testImageID1, ImageRef: "vsc-yoby-abc-uid", Labels: map[string]string{LabelWorkspace: "api-fix"}}
	plain := Container{ID: "legacy2", ImageID: testImageID2, ImageRef: experience.DefaultImageRef, Labels: map[string]string{LabelWorkspace: "api-fix"}}

	t.Run("sin --recreate es un error", func(t *testing.T) {
		in := base
		in.Legacy = []Container{derived}
		if _, err := PlanOpenCompose(in); !errors.Is(err, ErrLegacyContainer) {
			t.Fatalf("esperaba ErrLegacyContainer, obtuvo %v", err)
		}
	})

	tail := func(t *testing.T, in ComposeOpenPlanInput, n int) []plan.Step {
		t.Helper()
		res, err := PlanOpenCompose(in)
		if err != nil {
			t.Fatalf("PlanOpenCompose: %v", err)
		}
		steps := res.Plan.Steps
		if len(steps) < n {
			t.Fatalf("plan demasiado corto: %v", stepKinds(res.Plan))
		}
		return steps[len(steps)-n:]
	}

	t.Run("referencia vsc-: quita el contenedor y la referencia antes de compose up", func(t *testing.T) {
		in := base
		in.Recreate = true
		in.Legacy = []Container{derived}
		got := tail(t, in, 4)
		if w, ok := got[0].(plan.WriteFileStep); !ok || !strings.HasSuffix(w.Path, "compose.env") {
			t.Fatalf("antes de quitar el contenedor deben escribirse compose.json y compose.env; obtuvo %#v", got[0])
		}
		if got[1] != (plan.ContainerRemoveStep{Container: "legacy1"}) {
			t.Errorf("paso = %#v, esperaba ContainerRemoveStep(legacy1)", got[1])
		}
		if !reflect.DeepEqual(got[2], plan.ImageRemoveStep{ImageRef: "vsc-yoby-abc-uid", ImageIDs: []string{testImageID1}}) {
			t.Errorf("paso = %#v, esperaba ImageRemoveStep con la referencia y el ID observados", got[2])
		}
		if up, ok := got[3].(plan.ComposeUpStep); !ok || !up.Recreate {
			t.Errorf("último paso = %#v, esperaba ComposeUpStep con Recreate", got[3])
		}
	})

	t.Run("otra referencia: quita el contenedor pero no la imagen", func(t *testing.T) {
		in := base
		in.Recreate = true
		in.Legacy = []Container{plain}
		got := tail(t, in, 2)
		if got[0] != (plan.ContainerRemoveStep{Container: "legacy2"}) {
			t.Errorf("paso = %#v, esperaba ContainerRemoveStep(legacy2)", got[0])
		}
		res, _ := PlanOpenCompose(in)
		for _, k := range stepKinds(res.Plan) {
			if k == plan.KindImageRemove {
				t.Errorf("no debe quitar una imagen que no es vsc-…")
			}
		}
	})

	t.Run("varios contenedores con la misma referencia: primero todos los contenedores, después un solo paso con cada ID", func(t *testing.T) {
		// legacy3 se creó con la misma referencia después de reasignarla
		// (otro ID); legacy4 la comparte con legacy1 (mismo ID).
		reassigned := Container{ID: "legacy3", ImageID: testImageID2, ImageRef: "vsc-yoby-abc-uid", Labels: map[string]string{LabelWorkspace: "api-fix"}}
		sameID := Container{ID: "legacy4", ImageID: testImageID1, ImageRef: "vsc-yoby-abc-uid", Labels: map[string]string{LabelWorkspace: "api-fix"}}
		in := base
		in.Recreate = true
		in.Legacy = []Container{derived, reassigned, sameID}
		got := tail(t, in, 5)
		want := []plan.Step{
			plan.ContainerRemoveStep{Container: "legacy1"},
			plan.ContainerRemoveStep{Container: "legacy3"},
			plan.ContainerRemoveStep{Container: "legacy4"},
			plan.ImageRemoveStep{ImageRef: "vsc-yoby-abc-uid", ImageIDs: []string{testImageID1, testImageID2}},
		}
		if !reflect.DeepEqual(got[:4], want) {
			t.Fatalf("pasos = %#v, esperaba %#v", got[:4], want)
		}
		if got[4].Kind() != plan.KindComposeUp {
			t.Errorf("último paso = %#v, esperaba ComposeUpStep", got[4])
		}
	})

	t.Run("--recreate sin contenedor anterior", func(t *testing.T) {
		in := base
		in.Recreate = true
		res, err := PlanOpenCompose(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range stepKinds(res.Plan) {
			if k == plan.KindContainerRemove || k == plan.KindImageRemove {
				t.Errorf("sin contenedor anterior no debe incluir %s", k)
			}
		}
		if up := res.Plan.Steps[len(res.Plan.Steps)-1].(plan.ComposeUpStep); !up.Recreate {
			t.Errorf("ComposeUpStep.Recreate = false con --recreate")
		}
	})
}

func TestPlanAttachExec(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	for _, tc := range []struct{ ws, proj, workDir string }{
		{"api-fix", "api", "/workspace/repositories/api"},
		{"vacio-dev", "vacio", "/workspace/repositories"},
	} {
		wsID, _ := catalog.ParseID(tc.ws)
		projID, _ := catalog.ParseID(tc.proj)
		p := PlanAttachExec("c0ffee", wsID, cat.Projects()[projID])
		want := []plan.Step{plan.ContainerAttachStep{Container: "c0ffee", User: "yoby", WorkDir: tc.workDir, SessionName: tc.ws}}
		if !reflect.DeepEqual(p.Steps, want) || len(p.AlwaysSteps) != 0 {
			t.Errorf("%s: plan = %#v, esperaba %#v", tc.ws, p.Steps, want)
		}
	}
}

func TestClassifyAndReadyContainers(t *testing.T) {
	const project = "yoby-1000-api-fix"
	labels := func(proj string) map[string]string {
		l := map[string]string{LabelWorkspace: "api-fix", LabelProject: "api", LabelOwner: "1000"}
		if proj != "" {
			l[LabelComposeProject] = proj
		}
		return l
	}
	ready := Container{ID: "ready", Labels: labels(project), Running: true, Health: HealthHealthy}
	starting := Container{ID: "starting", Labels: labels(project), Running: true, Health: "starting"}
	stopped := Container{ID: "stopped", Labels: labels(project), Running: false, Health: HealthHealthy}
	legacyNoProject := Container{ID: "legacy-dc", Labels: labels(""), Running: true}
	legacyOtherProject := Container{ID: "legacy-other", Labels: labels("yoby-1000-otro"), Running: true, Health: HealthHealthy}

	current, legacy := ClassifyContainers([]Container{ready, legacyNoProject, legacyOtherProject}, project)
	if len(current) != 1 || current[0].ID != "ready" {
		t.Errorf("del proyecto = %v", current)
	}
	if len(legacy) != 2 || legacy[0].ID != "legacy-dc" || legacy[1].ID != "legacy-other" {
		t.Errorf("del motor anterior = %v", legacy)
	}
	if c, l := ClassifyContainers(nil, project); c != nil || l != nil {
		t.Errorf("sin contenedores: %v %v", c, l)
	}

	for _, tc := range []struct {
		name string
		in   []Container
		want string
	}{
		{"listo", []Container{ready}, "ready"},
		{"en marcha pero arrancando", []Container{starting}, ""},
		{"detenido", []Container{stopped}, ""},
		{"del motor anterior, aunque esté sano", []Container{legacyOtherProject}, ""},
		{"elige el listo entre varios", []Container{starting, legacyNoProject, ready}, "ready"},
		{"ninguno", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := ReadyContainer(tc.in, project)
			if ok != (tc.want != "") || c.ID != tc.want {
				t.Errorf("ReadyContainer = (%q, %v), esperaba %q", c.ID, ok, tc.want)
			}
		})
	}
}

func TestIsStale(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	in := ComposeConfigInput{
		WorkspaceID: wsID, Project: cat.Projects()[projID],
		WorkspaceDir: "/tmp/yb/workspaces/api-fix", AgentDir: "/tmp/yb/user/identities/cliente/agent",
		// UID y GID del usuario del target distintos de los de la imagen (1000).
		OwnerUID: 1234, OwnerGID: 1234,
	}
	_, hash, err := RenderComposeJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	c := Container{ID: "x", ImageID: testImageID1, Labels: map[string]string{LabelConfig: hash}}

	if IsStale(c, testImageID1, hash) {
		t.Errorf("con la misma imagen y configuración no está desactualizado, aunque el UID no sea el de la imagen")
	}
	if !IsStale(c, testImageID2, hash) {
		t.Errorf("con otra imagen de experiencia está desactualizado")
	}
	in.OwnerGID = 1000
	_, other, _ := RenderComposeJSON(in)
	if !IsStale(c, testImageID1, other) {
		t.Errorf("con otra configuración está desactualizado")
	}
	if !IsStale(Container{ImageID: testImageID1}, testImageID1, hash) {
		t.Errorf("sin la etiqueta yoby.config está desactualizado")
	}
}
