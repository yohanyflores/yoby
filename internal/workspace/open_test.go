package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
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
	cliente, _ := catalog.ParseID("cliente")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wsID, _ := catalog.ParseID(tc.wsID)
			projID, _ := catalog.ParseID(tc.projID)
			in := ComposeConfigInput{
				WorkspaceID:  wsID,
				Project:      cat.Projects()[projID],
				RootDir:      tc.root,
				WorkspaceDir: tc.root + "/workspaces/" + tc.wsID,
				Identity:     cliente,
				IdentityDir:  tc.root + "/user/identities/cliente",
				AgentDir:     tc.root + "/user/ssh-agents/cliente",
				ImageRef:     experience.LocalImageRef,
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
						Source   string `json:"source"`
						Target   string `json:"target"`
						ReadOnly bool   `json:"read_only"`
						Bind     struct {
							CreateHostPath *bool `json:"create_host_path"`
						} `json:"bind"`
					} `json:"volumes"`
					Labels      map[string]string `json:"labels"`
					Environment map[string]string `json:"environment"`
				} `json:"services"`
			}
			if err := json.Unmarshal([]byte(got), &doc); err != nil {
				t.Fatalf("compose.json no es JSON válido: %v", err)
			}
			svc, ok := doc.Services[ComposeService]
			if !ok || len(doc.Services) != 1 {
				t.Fatalf("esperaba un único servicio %q, obtuvo %v", ComposeService, doc.Services)
			}
			if len(svc.Volumes) != 14 {
				t.Errorf("esperaba los nueve montajes, los tres de las capas de mise y los dos de los agentes, obtuvo %d", len(svc.Volumes))
			}
			// Mise ignora los repositorios, las lanes y los worktrees aunque la
			// imagen sea anterior a los worktrees (ADR-0046).
			for _, k := range []string{"MISE_IGNORED_CONFIG_PATHS", "MISE_TASK_DISABLE_PATHS"} {
				if got := svc.Environment[k]; got != "/workspace/repositories:/workspace/lanes:/workspace/worktrees" {
					t.Errorf("%s = %q, esperaba las tres carpetas", k, got)
				}
			}
			// Montajes de las capas de mise: instalaciones escribibles, el
			// proyecto y el perfil en solo lectura. Los de los agentes: las
			// instalaciones en solo lectura y la sesión del perfil escribible.
			// El agente SSH, fuera de la carpeta del perfil y en solo lectura
			// (ADR-0022).
			wantMise := map[string]struct {
				source   string
				readOnly bool
			}{
				"/workspace/lanes":                    {composeLiteral(tc.root + "/workspaces/" + tc.wsID + "/lanes"), false},
				"/workspace/worktrees":                {composeLiteral(tc.root + "/workspaces/" + tc.wsID + "/worktrees"), false},
				"/home/yoby/.local/share/mise":        {composeLiteral(tc.root + "/user/mise"), false},
				"/workspace/.mise":                    {composeLiteral(tc.root + "/workspaces/" + tc.wsID + "/mise"), true},
				"/home/yoby/.config/mise":             {composeLiteral(tc.root + "/user/profile"), true},
				"/home/yoby/.local/share/yoby/agents": {composeLiteral(tc.root + "/user/agents"), true},
				"/persistent/identities/cliente":      {composeLiteral(tc.root + "/user/identities/cliente"), false},
				"/run/yoby/agent":                     {composeLiteral(tc.root + "/user/ssh-agents/cliente"), true},
				"/etc/yoby/git":                       {composeLiteral(tc.root + "/workspaces/" + tc.wsID + "/git"), true},
				"/etc/ssh/ssh_config.d":               {composeLiteral(tc.root + "/workspaces/" + tc.wsID + "/ssh"), true},
			}
			for _, v := range svc.Volumes {
				w, ok := wantMise[v.Target]
				if !ok {
					if v.ReadOnly {
						t.Errorf("el montaje %s no debe ser de solo lectura", v.Target)
					}
					continue
				}
				delete(wantMise, v.Target)
				if v.Source != w.source || v.ReadOnly != w.readOnly {
					t.Errorf("montaje %s: origen %q (solo lectura %v), esperaba %q (%v)", v.Target, v.Source, v.ReadOnly, w.source, w.readOnly)
				}
			}
			if len(wantMise) != 0 {
				t.Errorf("faltan montajes de las capas de mise o de los agentes: %v", wantMise)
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

func TestPlanOpenOrder(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	cloneEnv := map[string]string{"SSH_AUTH_SOCK": "/tmp/yb/user/ssh-agents/cliente/agent-local.sock"}

	res, err := PlanOpen(OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		ImageRef:    experience.LocalImageRef,
		CloneEnv:    cloneEnv,
	})
	if err != nil {
		t.Fatalf("PlanOpen: %v", err)
	}

	first, ok := res.Plan.Steps[0].(plan.MkdirStep)
	if !ok || first.Path != resolved.RootDir || first.Perm != 0o700 {
		t.Fatalf("primer paso = %#v, esperaba MkdirStep(%s, 0700)", res.Plan.Steps[0], resolved.RootDir)
	}

	// Desde el checkpoint de estructura: clonado con sus checkpoints,
	// configuración de compose y compose up. El agente va en su propia sesión
	// (ADR-0035).
	start := -1
	for i, s := range res.Plan.Steps {
		if cp, ok := s.(plan.CheckpointStep); ok && cp.Label == "estructura" {
			start = i
		}
	}
	if start < 0 {
		t.Fatal("falta el checkpoint de estructura")
	}
	yobyDir := resolved.WorkspaceDir(ws.ID()) + "/.yoby/"
	var tail []plan.StepKind
	for _, s := range res.Plan.Steps[start+1:] {
		switch st := s.(type) {
		case plan.AgentStartStep, plan.AgentAddKeyStep, plan.AgentReadyStep, plan.AgentLinkStep, plan.AgentStopStep,
			plan.CheckpointStep, plan.ComposeUpStep:
			tail = append(tail, s.Kind())
		case plan.PrepareClonesStep:
			if st.Root != resolved.RootDir || st.Rel != "workspaces/api-fix" {
				t.Errorf("PrepareClonesStep = %+v", st)
			}
			tail = append(tail, s.Kind())
		case plan.GitCloneStep:
			if !strings.HasPrefix(st.Dir, yobyDir+"clones/") || !reflect.DeepEqual(st.Env, cloneEnv) {
				t.Errorf("el clon debe ir en .yoby/clones/ con CloneEnv: %+v", st)
			}
			tail = append(tail, s.Kind())
		case plan.GitSwitchBranchStep:
			if !strings.HasPrefix(st.Dir, yobyDir+"clones/api-") {
				t.Errorf("la rama inicial debe cambiarse en la carpeta privada: %+v", st)
			}
			tail = append(tail, s.Kind())
		case plan.PublishRepoStep:
			if st.Root != resolved.RootDir || st.Rel != "workspaces/api-fix" || !strings.HasPrefix(st.Clone, st.Name+"-") {
				t.Errorf("PublishRepoStep = %+v", st)
			}
			tail = append(tail, s.Kind())
		case plan.WriteFileStep:
			if strings.HasPrefix(st.Path, yobyDir) {
				tail = append(tail, s.Kind())
			}
		}
	}
	want := []plan.StepKind{
		plan.KindPrepareClones,
		plan.KindGitClone, plan.KindGitSwitchBranch, plan.KindPublishRepo, plan.KindCheckpoint,
		plan.KindGitClone, plan.KindPublishRepo, plan.KindCheckpoint,
		plan.KindWriteFile, plan.KindWriteFile,
		plan.KindComposeUp,
	}
	if !reflect.DeepEqual(tail, want) {
		t.Fatalf("orden de pasos tras la estructura:\n got  %v\n want %v", tail, want)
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
	if len(res.Plan.AlwaysSteps) != 0 {
		t.Errorf("la limpieza del agente es de su sesión: %v", res.Plan.AlwaysSteps)
	}
}

func TestPlanOpenWithoutMissingRepos(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	res, err := PlanOpen(OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
	})
	if err != nil {
		t.Fatalf("PlanOpen: %v", err)
	}
	for _, k := range stepKinds(res.Plan) {
		switch k {
		case plan.KindAgentStart, plan.KindAgentAddKey, plan.KindAgentStop, plan.KindGitClone, plan.KindGitSwitchBranch,
			plan.KindPrepareClones, plan.KindPublishRepo:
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

// Si el repositorio principal ya existe, solo se clona el que falta y no se
// cambia la rama del principal.
func TestPlanOpenOnlySecondRepoMissing(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	res, err := PlanOpen(OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		ImageRef:    experience.LocalImageRef,
	})
	if err != nil {
		t.Fatalf("PlanOpen: %v", err)
	}
	if len(res.ClonedRepos) != 1 || res.ClonedRepos[0].Name != "shared" {
		t.Fatalf("ClonedRepos = %+v, esperaba solo shared", res.ClonedRepos)
	}
	for _, s := range res.Plan.Steps {
		if s.Kind() == plan.KindGitSwitchBranch {
			t.Errorf("no debía cambiar de rama si el principal ya existía")
		}
	}
}

// Sin seguir enlaces (ADR-0021): un enlace en el lugar de un repo, aunque
// apunte a algo que no existe, ocupa ese lugar y no se planea su clonado.
func TestObserveForOpenDoesNotFollowRepoLinks(t *testing.T) {
	ws, proj, _ := composeOpenFixture(t)
	root := t.TempDir()
	wsDir := filepath.Join(root, "workspaces", ws.ID().String())
	if err := os.MkdirAll(filepath.Join(wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "no-existe"), filepath.Join(wsDir, "repositories", "shared")); err != nil {
		t.Fatal(err)
	}
	obs, err := ObserveForOpen(root, wsDir, proj)
	if err != nil {
		t.Fatalf("ObserveForOpen: %v", err)
	}
	if !obs.ExistingRepos["api"] || !obs.ExistingRepos["shared"] {
		t.Errorf("ExistingRepos = %v, esperaba api y shared (enlace colgante, sin seguirlo)", obs.ExistingRepos)
	}
	if n := obs.MissingReposCount(proj); n != 0 {
		t.Errorf("MissingReposCount = %d, esperaba 0", n)
	}
}

// B3-M3: si `repositories/` se reemplaza por un enlace después de
// CheckWorkspacePaths, ObserveForOpen no observa los repos de la carpeta a la
// que apunta: falla, anclada desde la raíz.
func TestObserveForOpenAnchorsRepositories(t *testing.T) {
	ws, proj, _ := composeOpenFixture(t)
	root := t.TempDir()
	wsDir := filepath.Join(root, "workspaces", ws.ID().String())
	if err := os.MkdirAll(filepath.Join(wsDir, "repositories"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckWorkspacePaths(root, ws.ID()); err != nil {
		t.Fatalf("CheckWorkspacePaths con la estructura real: %v", err)
	}
	other := t.TempDir()
	for _, name := range []string{"api", "shared"} {
		if err := os.MkdirAll(filepath.Join(other, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(wsDir, "repositories")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(wsDir, "repositories")); err != nil {
		t.Fatal(err)
	}
	obs, err := ObserveForOpen(root, wsDir, proj)
	if len(obs.ExistingRepos) != 0 {
		t.Errorf("no debía observar los repos de %s a través del enlace: %v", other, obs.ExistingRepos)
	}
	if !errors.Is(err, ErrCheckoutSymlink) {
		t.Errorf("esperaba ErrCheckoutSymlink, obtuvo %v", err)
	}
}

func TestPlanOpenRecreate(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	res, err := PlanOpen(OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		Recreate:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if up := res.Plan.Steps[len(res.Plan.Steps)-1].(plan.ComposeUpStep); !up.Recreate {
		t.Errorf("ComposeUpStep.Recreate = false con --recreate")
	}
}

func TestPlanAttach(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	for _, tc := range []struct{ ws, proj, workDir string }{
		{"api-fix", "api", "/workspace/repositories/api"},
		{"vacio-dev", "vacio", "/workspace/repositories"},
	} {
		wsID, _ := catalog.ParseID(tc.ws)
		projID, _ := catalog.ParseID(tc.proj)
		p := PlanAttach("c0ffee", wsID, cat.Projects()[projID], false, TerminalEnv{})
		want := []plan.Step{plan.AttachStep{Container: "c0ffee", User: "yoby", WorkDir: tc.workDir, SessionName: tc.ws}}
		if !reflect.DeepEqual(p.Steps, want) || len(p.AlwaysSteps) != 0 {
			t.Errorf("%s: plan = %#v, esperaba %#v", tc.ws, p.Steps, want)
		}
	}

	// Spec experiencia: "Configuración de zellij del perfil" (ADR-0025).
	t.Run("con configuración de zellij del perfil", func(t *testing.T) {
		wsID, _ := catalog.ParseID("api-fix")
		projID, _ := catalog.ParseID("api")
		p := PlanAttach("c0ffee", wsID, cat.Projects()[projID], true, TerminalEnv{})
		want := []plan.Step{plan.AttachStep{
			Container: "c0ffee", User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix",
			Env: map[string]string{"ZELLIJ_CONFIG_FILE": "/home/yoby/.config/zellij/config.kdl"},
		}}
		if !reflect.DeepEqual(p.Steps, want) {
			t.Errorf("plan = %#v, esperaba %#v", p.Steps, want)
		}
	})

	// Spec workspaces, «Entorno de la terminal en la sesión».
	t.Run("con el entorno de la terminal", func(t *testing.T) {
		wsID, _ := catalog.ParseID("api-fix")
		projID, _ := catalog.ParseID("api")
		p := PlanAttach("c0ffee", wsID, cat.Projects()[projID], true, ParseTerminalEnv("xterm-kitty", "truecolor"))
		want := map[string]string{
			"ZELLIJ_CONFIG_FILE": "/home/yoby/.config/zellij/config.kdl",
			"TERM":               "xterm-kitty",
			"COLORTERM":          "truecolor",
		}
		if got := p.Steps[0].(plan.AttachStep).Env; !reflect.DeepEqual(got, want) {
			t.Errorf("Env = %v, esperaba %v", got, want)
		}
	})
}

// Spec workspaces, «Entorno de la terminal en la sesión»: TERM ausente o
// inválido y COLORTERM que no indica color real.
func TestParseTerminalEnv(t *testing.T) {
	cases := []struct {
		term, colorTerm string
		want            map[string]string
	}{
		{"xterm-kitty", "truecolor", map[string]string{"TERM": "xterm-kitty", "COLORTERM": "truecolor"}},
		{"xterm-ghostty", "24bit", map[string]string{"TERM": "xterm-ghostty", "COLORTERM": "24bit"}},
		{"screen.xterm-256color", "", map[string]string{"TERM": "screen.xterm-256color"}},
		{"rxvt-unicode+x", "yes", map[string]string{"TERM": "rxvt-unicode+x"}},
		{"", "truecolor", map[string]string{"TERM": DefaultTerm, "COLORTERM": "truecolor"}},
		{"dumb", "", map[string]string{"TERM": "xterm-256color"}},
		{"xterm kitty", "", map[string]string{"TERM": DefaultTerm}},
		{"xterm\nx", "", map[string]string{"TERM": DefaultTerm}},
		{"xterm/../x", "TRUECOLOR", map[string]string{"TERM": DefaultTerm}},
	}
	for _, c := range cases {
		if got := ParseTerminalEnv(c.term, c.colorTerm).vars(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseTerminalEnv(%q, %q) = %v, se esperaba %v", c.term, c.colorTerm, got, c.want)
		}
	}
}

func TestProjectContainerLabels(t *testing.T) {
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	got := ProjectContainerLabels(wsID, projID, 1000)
	want := map[string]string{
		LabelWorkspace:      "api-fix",
		LabelProject:        "api",
		LabelOwner:          "1000",
		LabelComposeProject: "yoby-1000-api-fix",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ProjectContainerLabels = %v, esperaba %v", got, want)
	}
}

func TestReadyContainer(t *testing.T) {
	const project = "yoby-1000-api-fix"
	labels := func(proj string) map[string]string {
		return map[string]string{LabelWorkspace: "api-fix", LabelProject: "api", LabelOwner: "1000", LabelComposeProject: proj}
	}
	ready := Container{ID: "ready", Labels: labels(project), Running: true, Health: HealthHealthy}
	starting := Container{ID: "starting", Labels: labels(project), Running: true, Health: "starting"}
	stopped := Container{ID: "stopped", Labels: labels(project), Running: false, Health: HealthHealthy}
	otherProject := Container{ID: "other", Labels: labels("yoby-1000-otro"), Running: true, Health: HealthHealthy}

	for _, tc := range []struct {
		name string
		in   []Container
		want string
	}{
		{"listo", []Container{ready}, "ready"},
		{"en marcha pero arrancando", []Container{starting}, ""},
		{"detenido", []Container{stopped}, ""},
		{"de otro proyecto, aunque esté sano", []Container{otherProject}, ""},
		{"elige el listo entre varios", []Container{starting, otherProject, ready}, "ready"},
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
	cliente, _ := catalog.ParseID("cliente")
	cat := loadOpenTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	in := ComposeConfigInput{
		WorkspaceID: wsID, Project: cat.Projects()[projID],
		WorkspaceDir: "/tmp/yb/workspaces/api-fix", Identity: cliente,
		IdentityDir: "/tmp/yb/user/identities/cliente", AgentDir: "/tmp/yb/user/ssh-agents/cliente",
		// UID y GID del usuario del target distintos de los de la imagen (1000).
		OwnerUID: 1234, OwnerGID: 1234,
	}
	_, hash, err := RenderComposeJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	c := Container{ID: "x", ImageID: testImageID1, Labels: map[string]string{LabelConfig: hash}}

	if IsStale(c, testImageID1, hash, "") {
		t.Errorf("con la misma imagen y configuración no está desactualizado, aunque el UID no sea el de la imagen")
	}
	if !IsStale(c, testImageID2, hash, "") {
		t.Errorf("con otra imagen de experiencia está desactualizado")
	}
	in.OwnerGID = 1000
	_, other, _ := RenderComposeJSON(in)
	if !IsStale(c, testImageID1, other, "") {
		t.Errorf("con otra configuración está desactualizado")
	}
	if !IsStale(Container{ImageID: testImageID1}, testImageID1, hash, "") {
		t.Errorf("sin la etiqueta yoby.config está desactualizado")
	}

	// ADR-0046: un contenedor creado sin el montaje de worktrees/ queda
	// desactualizado, con la misma imagen.
	content, _, err := RenderComposeJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	var file composeFile
	if err := json.Unmarshal([]byte(content), &file); err != nil {
		t.Fatal(err)
	}
	svc := file.Services[ComposeService]
	newHash := svc.Labels[LabelConfig]
	delete(svc.Labels, LabelConfig)
	svc.Image = "" // el hash no incluye la imagen
	if h, _ := composeConfigHash(svc); h != newHash {
		t.Fatalf("el hash del servicio sin la etiqueta = %s, quería %s", h, newHash)
	}
	svc.Volumes = slices.DeleteFunc(slices.Clone(svc.Volumes), func(v composeVolume) bool { return v.Target == ContainerWorktreesDir })
	oldHash, _ := composeConfigHash(svc)
	old := Container{ID: "x", ImageID: testImageID1, Labels: map[string]string{LabelConfig: oldHash}}
	if !IsStale(old, testImageID1, newHash, "") {
		t.Errorf("un contenedor sin el montaje de worktrees/ debía quedar desactualizado")
	}
}

func TestLegacyComposeHashUsesContainerImageReference(t *testing.T) {
	cliente, _ := catalog.ParseID("cliente")
	cat := loadOpenTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projectID, _ := catalog.ParseID("api")
	in := ComposeConfigInput{
		WorkspaceID: wsID, Project: cat.Projects()[projectID],
		WorkspaceDir: "/tmp/yb/workspaces/api-fix", Identity: cliente,
		IdentityDir: "/tmp/yb/user/identities/cliente", AgentDir: "/tmp/yb/user/ssh-agents/cliente",
		ImageRef: "localhost/yoby/experience:dev", OwnerUID: 1234, OwnerGID: 1234,
	}
	_, originalHash, legacy, err := renderComposeJSON(in, in.ImageRef)
	if err != nil {
		t.Fatal(err)
	}
	oldRef := in.ImageRef
	in.ImageRef = testImageID1
	_, newHash, legacyForContainer, err := renderComposeJSON(in, oldRef)
	if err != nil || newHash != originalHash || legacyForContainer != legacy || legacy == newHash {
		t.Fatalf("hash actual = %q, anterior = %q, error = %v", newHash, legacyForContainer, err)
	}
	container := Container{ImageID: testImageID1, Labels: map[string]string{LabelConfig: legacy}}
	if IsStale(container, testImageID1, newHash, legacyForContainer) {
		t.Fatal("la adopción de la misma imagen no cambia la configuración")
	}
	in.OwnerGID++
	_, updatedHash, updatedLegacy, err := renderComposeJSON(in, oldRef)
	if err != nil || !IsStale(container, testImageID1, updatedHash, updatedLegacy) {
		t.Fatalf("el cambio real debe notarse; error = %v", err)
	}
}

// `open` también crea las carpetas de user/ con 0700 si faltan.
func TestPlanOpenUserDirs(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	resolved.RootDir = filepath.Join(t.TempDir(), "yb")
	res, err := PlanOpen(OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	applyUserDirs(t, res.Plan, resolved, ws.Identity())
}

// Entre el clonado y compose: las capas del proyecto y del workspace en
// mise/. La copia del perfil no va en este plan (PlanProfileSync).
func TestPlanOpenMiseLayers(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	wsDir := resolved.WorkspaceDir(ws.ID())
	profile := ProfileDir(resolved.RootDir)
	res, err := PlanOpen(OpenPlanInput{
		Workspace: ws,
		Project:   proj,
		Target:    resolved,
		Observation: OpenObservation{
			ExistingRepos: map[string]bool{"api": true, "shared": true},
		},
		OwnerUID: 1000,
		OwnerGID: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range res.Plan.Steps {
		var path string
		switch st := s.(type) {
		case plan.RemoveStep:
			path = st.Path
		case plan.WriteBytesStep:
			path = st.Path
		}
		if strings.HasPrefix(path, profile+"/") {
			t.Errorf("el plan de open no debe tocar el contenido de user/profile/: %#v", s)
		}
		switch st := s.(type) {
		case plan.AnchoredRemoveStep:
			got = append(got, "remove "+st.Root+"/"+st.Rel)
		case plan.AnchoredWriteStep:
			got = append(got, "write "+st.Root+"/"+st.Rel)
		case plan.AnchoredMkdirStep:
			got = append(got, "mkdir "+st.Root+"/"+st.Rel)
		case plan.CheckpointStep:
			got = append(got, "checkpoint "+st.Label)
		case plan.ComposeUpStep:
			got = append(got, "compose_up")
		}
	}
	want := []string{
		"mkdir " + wsDir + "/lanes",
		"mkdir " + wsDir + "/worktrees",
		"checkpoint estructura",
		"mkdir " + wsDir + "/mise",
		"write " + wsDir + "/mise/config.toml",
		"remove " + wsDir + "/mise/mise.lock",
		"write " + wsDir + "/mise/config.local.toml",
		"compose_up",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pasos de las capas:\n got  %q\n want %q", got, want)
	}
}

// `open` se aplica en dos fases: la preparación (estructura y clonado) y,
// después de observar el checkout, la publicación de las capas y compose.
func TestPlanOpenPrepareAndPublish(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	mise := ProjectMise{Layer: proj.Mise(), Artifacts: map[string][]byte{"guard-x": []byte("g")}}
	in := OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": false, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		ImageRef:    "img",
		Mise:        &mise,
	}
	res, err := PlanOpen(in)
	if err != nil {
		t.Fatal(err)
	}
	prepare := res.Plan.Steps[:res.PrepareSteps]
	if res.PrepareSteps <= res.StructureSteps {
		t.Fatalf("la preparación debe incluir el clonado: %d <= %d", res.PrepareSteps, res.StructureSteps)
	}
	for _, s := range prepare {
		if s.Kind() == plan.KindComposeUp {
			t.Fatal("la preparación no levanta compose")
		}
		if w, ok := s.(plan.WriteBytesStep); ok && strings.Contains(w.Path, "/mise/") {
			t.Fatalf("la preparación no publica capas: %#v", w)
		}
	}
	if last := prepare[len(prepare)-1]; last.Kind() != plan.KindCheckpoint {
		t.Errorf("la preparación termina en el punto de control del último clon: %#v", last)
	}
	publish, err := PlanOpenPublish(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(publish.Steps, res.Plan.Steps[res.PrepareSteps:]) {
		t.Errorf("PlanOpenPublish debe dar la segunda parte del plan:\n got  %#v\n want %#v", publish.Steps, res.Plan.Steps[res.PrepareSteps:])
	}
	if w, ok := publish.Steps[2].(plan.AnchoredWriteStep); !ok || w.Root != resolved.RootDir || w.Rel != "workspaces/api-fix/mise/imported/guard-x" {
		t.Errorf("la publicación empieza por imported/, anclada a la raíz: %#v", publish.Steps[:3])
	}
	if len(publish.AlwaysSteps) != 0 {
		t.Error("la publicación no lleva pasos de limpieza del agente")
	}
}

// `open` rechaza, antes de modificar nada, carpetas del workspace que sean
// enlaces (tercera revisión, hallazgo 1).
func TestCheckWorkspacePaths(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	t.Run("nada creado o carpetas reales", func(t *testing.T) {
		root := t.TempDir()
		if err := CheckWorkspacePaths(root, ws); err != nil {
			t.Fatal(err)
		}
		for _, sub := range WorkspaceSubdirs {
			if err := os.MkdirAll(filepath.Join(root, "workspaces", "api-fix", sub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := CheckWorkspacePaths(root, ws); err != nil {
			t.Fatal(err)
		}
	})
	for _, rel := range []string{"workspaces", "workspaces/api-fix", "workspaces/api-fix/.yoby", "workspaces/api-fix/repositories", "workspaces/api-fix/lanes", "workspaces/api-fix/worktrees", "workspaces/api-fix/mise"} {
		t.Run("enlace: "+rel, func(t *testing.T) {
			root := t.TempDir()
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), full); err != nil {
				t.Fatal(err)
			}
			if err := CheckWorkspacePaths(root, ws); !errors.Is(err, ErrWorkspaceLink) {
				t.Errorf("err = %v", err)
			}
		})
	}
	t.Run("archivo en lugar de carpeta", func(t *testing.T) {
		root := t.TempDir()
		full := filepath.Join(root, "workspaces", "api-fix", "state")
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := CheckWorkspacePaths(root, ws); !errors.Is(err, ErrWorkspaceLink) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestObserveWorkspaceReposFormat(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	writeFile := func(t *testing.T, p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("sin carpeta o sin repos convertidos", func(t *testing.T) {
		root := t.TempDir()
		got, err := ObserveWorkspaceReposFormat(root, ws)
		if err != nil {
			t.Fatal(err)
		}
		if got.UsesRelativeWorktrees || got.HasRegisteredLanes {
			t.Fatalf("esperaba vacío, obtuvo %+v", got)
		}

		writeFile(t, filepath.Join(root, "workspaces", "api-fix", "repositories", "api", ".git", "config"),
			"[core]\n\trepositoryformatversion = 0\n")
		got, err = ObserveWorkspaceReposFormat(root, ws)
		if err != nil {
			t.Fatal(err)
		}
		if got.UsesRelativeWorktrees || got.HasRegisteredLanes {
			t.Fatalf("esperaba sin formato relativo ni lanes, obtuvo %+v", got)
		}
	})

	t.Run("detecta extensión en repo no declarado y sin worktrees activos", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "workspaces", "api-fix", "repositories", "legacy-removed", ".git", "config"),
			"[core]\n\trepositoryformatversion = 1\n[extensions]\n\trelativeWorktrees = true\n")
		got, err := ObserveWorkspaceReposFormat(root, ws)
		if err != nil {
			t.Fatal(err)
		}
		if !got.UsesRelativeWorktrees || !reflect.DeepEqual(got.RelativeRepos, []string{"legacy-removed"}) {
			t.Fatalf("esperaba legacy-removed relativo, obtuvo %+v", got)
		}
		if got.HasRegisteredLanes {
			t.Fatalf("no hay worktrees registrados, obtuvo %+v", got)
		}
	})

	t.Run("detecta worktrees registrados en lanes con rutas relativas, absolutas o de contenedor e ignora externos", func(t *testing.T) {
		root := t.TempDir()
		wsDir := filepath.Join(root, "workspaces", "api-fix")
		// Externo: no cuenta como lane.
		writeFile(t, filepath.Join(wsDir, "repositories", "ext", ".git", "worktrees", "other", "gitdir"),
			filepath.Join(t.TempDir(), "otro", ".git")+"\n")
		// Relativo bajo lanes/.
		writeFile(t, filepath.Join(wsDir, "repositories", "api", ".git", "worktrees", "api-1", "gitdir"),
			"../../../../../lanes/fix-login/api/.git\n")
		// Absoluto del contenedor bajo /workspace/lanes/.
		writeFile(t, filepath.Join(wsDir, "repositories", "shared", ".git", "worktrees", "shared-1", "gitdir"),
			"/workspace/lanes/fix-login/shared/.git\n")

		got, err := ObserveWorkspaceReposFormat(root, ws)
		if err != nil {
			t.Fatal(err)
		}
		if !got.HasRegisteredLanes || !reflect.DeepEqual(got.LaneRepos, []string{"api", "shared"}) {
			t.Fatalf("esperaba [api shared] con lanes, obtuvo %+v", got)
		}
	})

	t.Run("rechaza enlaces simbólicos en el recorrido", func(t *testing.T) {
		root := t.TempDir()
		wsDir := filepath.Join(root, "workspaces", "api-fix")
		repoGit := filepath.Join(wsDir, "repositories", "api", ".git")
		if err := os.MkdirAll(repoGit, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "cfg")
		if err := os.WriteFile(outside, []byte("[extensions]\n\trelativeWorktrees = true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(repoGit, "config")); err != nil {
			t.Fatal(err)
		}
		if _, err := ObserveWorkspaceReposFormat(root, ws); !errors.Is(err, ErrCheckoutSymlink) {
			t.Fatalf("esperaba ErrCheckoutSymlink, obtuvo %v", err)
		}
	})
}

func TestLaneSessionPlansAndParser(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	projID, _ := catalog.ParseID("api")
	laneID, _ := catalog.ParseID("fix-login")
	proj := cat.Projects()[projID]
	sockDir := LaneSocketDir("abcd1234")

	if got := ContainerLaneWorkDir(proj, laneID); got != "/workspace/lanes/fix-login/api" {
		t.Errorf("ContainerLaneWorkDir = %q", got)
	}

	attachPlan := PlanLaneAttach("cid-1", proj, laneID, sockDir, false)
	if len(attachPlan.Steps) != 1 {
		t.Fatalf("esperaba 1 paso, obtuvo %d", len(attachPlan.Steps))
	}
	att := attachPlan.Steps[0].(plan.AttachStep)
	if !att.LiveOnly || att.WorkDir != "/workspace/lanes/fix-login/api" || att.Env["ZELLIJ_SOCKET_DIR"] != sockDir {
		t.Errorf("AttachStep de lane inesperado: %+v", att)
	}

	prep := PlanLanePrepareSession("cid-1", proj, laneID, sockDir, false)
	if len(prep.Steps) != 2 {
		t.Fatalf("esperaba 2 pasos en PlanLanePrepareSession, obtuvo %d", len(prep.Steps))
	}
	createStep := prep.Steps[1].(plan.ExecStep)
	if createStep.WorkDir != "/workspace/lanes/fix-login/api" || createStep.Env["ZELLIJ_SOCKET_DIR"] != sockDir ||
		!reflect.DeepEqual(createStep.Args, []string{"zellij", "attach", "--create-background", "lane--fix-login"}) {
		t.Errorf("paso create-background inesperado: %+v", createStep)
	}
	if _, ok := att.Env["ZELLIJ_CONFIG_FILE"]; ok || len(att.Env) != 1 || len(createStep.Env) != 1 {
		t.Errorf("sin configuración propia, Env de lane = %v y %v; esperaba solo ZELLIJ_SOCKET_DIR", att.Env, createStep.Env)
	}

	// Spec experiencia: "Configuración de zellij del perfil" (ADR-0025): las
	// lanes agregan ZELLIJ_CONFIG_FILE sin perder su ZELLIJ_SOCKET_DIR.
	wantOwnEnv := map[string]string{"ZELLIJ_SOCKET_DIR": sockDir, "ZELLIJ_CONFIG_FILE": "/home/yoby/.config/zellij/config.kdl"}
	ownAttach := PlanLaneAttach("cid-1", proj, laneID, sockDir, true).Steps[0].(plan.AttachStep)
	if !reflect.DeepEqual(ownAttach.Env, wantOwnEnv) || !ownAttach.LiveOnly {
		t.Errorf("AttachStep de lane con configuración propia: %+v", ownAttach)
	}
	ownPrep := PlanLanePrepareSession("cid-1", proj, laneID, sockDir, true)
	if env := ownPrep.Steps[1].(plan.ExecStep).Env; !reflect.DeepEqual(env, wantOwnEnv) {
		t.Errorf("create-background con configuración propia: Env = %v, esperaba %v", env, wantOwnEnv)
	}
	if env := ownPrep.Steps[0].(plan.ExecStep).Env; len(env) != 0 {
		t.Errorf("el paso que reserva el socket no lanza zellij y no lleva Env: %v", env)
	}

	// ParseZellijSessions distingue viva, cacheada (EXITED), prefijo parecido y ausente.
	if st, n := ParseZellijSessions("No active zellij sessions found.\n", "lane--fix"); st != SessionAbsent || n != 0 {
		t.Errorf("vacío = %q, %d", st, n)
	}
	if st, n := ParseZellijSessions("lane--fix-extra [Created 1s ago]\n", "lane--fix"); st != SessionAbsent || n != 1 {
		t.Errorf("prefijo parecido = %q, %d", st, n)
	}
	if st, n := ParseZellijSessions("lane--fix [Created 1s ago] (EXITED - attach to resurrect)\n", "lane--fix"); st != SessionExited || n != 0 {
		t.Errorf("exited = %q, %d", st, n)
	}
	if st, n := ParseZellijSessions("lane--fix [Created 1s ago]\n", "lane--fix"); st != SessionAlive || n != 1 {
		t.Errorf("alive = %q, %d", st, n)
	}

	// IsValidLaneSocketDir y PlanLaneClearSessionRef rechazan rutas fuera de /tmp/yl/<id>.
	if !IsValidLaneSocketDir(sockDir) {
		t.Errorf("IsValidLaneSocketDir(%q) = false, esperaba true", sockDir)
	}
	for _, bad := range []string{
		"",
		"/tmp/yl",
		"/tmp/yl/",
		"/tmp/yl/.",
		"/tmp/yl/..",
		"/tmp/yl/../../workspace/repositories",
		"/tmp/yl/a/b",
		"/workspace/repositories",
		"/persistent/identities/cliente",
		"/tmp/yl/a b",
	} {
		if IsValidLaneSocketDir(bad) {
			t.Errorf("IsValidLaneSocketDir(%q) = true, debía rechazarse", bad)
		}
		clearPlan := PlanLaneClearSessionRef("cid-1", laneID, bad)
		step := clearPlan.Steps[0].(plan.ExecStep)
		if len(step.Args) < 6 || step.Args[5] != "" {
			t.Errorf("PlanLaneClearSessionRef(%q) pasó $2=%q; debía omitir cualquier borrado fuera de /tmp/yl/<id>", bad, step.Args)
		}
	}
	validClear := PlanLaneClearSessionRef("cid-1", laneID, sockDir)
	validStep := validClear.Steps[0].(plan.ExecStep)
	if len(validStep.Args) < 6 || validStep.Args[5] != sockDir || !strings.Contains(validStep.Args[2], "! -L") || !strings.HasPrefix(validStep.Args[2], "set -e;") {
		t.Errorf("PlanLaneClearSessionRef válido inesperado: %+v", validStep)
	}
}

// Spec workspaces, «Workspace creado antes de las carpetas persistentes»: la
// estructura de open crea home/, git/, user/home/ y user/identity-home/<perfil>/ sin
// tocar el resto.
func TestPlanOpenCreatesEnvironmentDirsKeepingContent(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	// Una raíz corta: la ruta del socket del agente tiene un tope.
	short, err := os.MkdirTemp("", "yb-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	resolved.RootDir = filepath.Join(short, "yb")
	wsDir := resolved.WorkspaceDir(ws.ID())
	for _, sub := range WorkspaceSubdirs {
		if sub == "home" || sub == "git" {
			continue
		}
		if err := os.MkdirAll(filepath.Join(wsDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(resolved.RootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(wsDir, "sandbox", "notas.txt")
	if err := os.WriteFile(keep, []byte("hola\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := PlanOpen(OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{RootExists: true, RootIsDir: true, RootPerm: 0o700, ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	structure := plan.Plan{Steps: res.Plan.Steps[:res.StructureSteps]}
	if err := local.NewExecutor().Apply(context.Background(), structure); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{WorkspaceHomeDir(wsDir), GitIdentityDir(wsDir), UserHomeDir(resolved.RootDir), IdentityHomeDir(resolved.RootDir, ws.Identity())} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Errorf("open debía crear %s: %v", dir, err)
		}
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "hola\n" {
		t.Errorf("el contenido de sandbox/ cambió: %q, %v", data, err)
	}
}

func mustPersist(t *testing.T, dir, level string) catalog.PersistDir {
	t.Helper()
	d, err := catalog.ParsePersistDir(dir, level)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Spec workspaces, «Montajes con carpetas persistentes» y «Declaración
// cambiada con el contenedor en marcha» (ADR-0026).
func TestRenderComposeJSONPersistMounts(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	cliente, _ := catalog.ParseID("cliente")
	base := ComposeConfigInput{
		WorkspaceID:  wsID,
		Project:      cat.Projects()[projID],
		RootDir:      "/tmp/yb",
		WorkspaceDir: "/tmp/yb/workspaces/api-fix",
		Identity:     cliente,
		IdentityDir:  "/tmp/yb/user/identities/cliente",
		AgentDir:     "/tmp/yb/user/ssh-agents/cliente",
		ImageRef:     experience.LocalImageRef,
		OwnerUID:     1000,
		OwnerGID:     1000,
	}
	share := mustPersist(t, "~/.local/share/nvim", "user")
	state := mustPersist(t, "~/.local/state/nvim", "workspace")
	gh := mustPersist(t, "~/.config/gh", "identity")
	type volume struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		ReadOnly bool   `json:"read_only"`
	}
	volumes := func(t *testing.T, in ComposeConfigInput) ([]volume, string) {
		t.Helper()
		content, hash, err := RenderComposeJSON(in)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Services map[string]struct {
				Volumes []volume `json:"volumes"`
			} `json:"services"`
		}
		if err := json.Unmarshal([]byte(content), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Services[ComposeService].Volumes, hash
	}

	without, hashWithout := volumes(t, base)
	with := base
	with.Persist = []catalog.PersistDir{state, share, gh}
	got, hash := volumes(t, with)
	if len(got) != len(without)+3 {
		t.Fatalf("montajes = %d, se esperaban %d más tres", len(got), len(without))
	}
	extra := got[len(without):]
	want := []volume{
		{Source: "/tmp/yb/user/identity-home/cliente/.config/gh", Target: "/home/yoby/.config/gh"},
		{Source: "/tmp/yb/user/home/.local/share/nvim", Target: "/home/yoby/.local/share/nvim"},
		{Source: "/tmp/yb/workspaces/api-fix/home/.local/state/nvim", Target: "/home/yoby/.local/state/nvim"},
	}
	if !reflect.DeepEqual(extra, want) {
		t.Errorf("montajes de las carpetas persistentes = %+v, se esperaba %+v", extra, want)
	}

	reordered := base
	reordered.Persist = []catalog.PersistDir{gh, share, state}
	if _, again := volumes(t, reordered); again != hash {
		t.Errorf("el hash no debe depender del orden de la declaración: %s vs %s", hash, again)
	}
	for _, d := range []catalog.PersistDir{share, state, gh} {
		one := base
		one.Persist = []catalog.PersistDir{d}
		if _, h := volumes(t, one); h == hashWithout {
			t.Errorf("agregar solo %s (%s) debe cambiar el hash", d.Path(), d.Level())
		}
	}

	// Otro perfil de identidad guarda la misma carpeta aparte (ADR-0032).
	personal, _ := catalog.ParseID("personal")
	other := base
	other.Identity = personal
	other.Persist = []catalog.PersistDir{gh}
	gotOther, _ := volumes(t, other)
	if last := gotOther[len(gotOther)-1]; last.Source != "/tmp/yb/user/identity-home/personal/.config/gh" {
		t.Errorf("fuente identity de otro perfil = %q", last.Source)
	}

	var mounts []BindMount
	for _, v := range got {
		mounts = append(mounts, BindMount{Source: v.Source, Target: v.Target, Writable: !v.ReadOnly})
	}
	if nested := NestedMounts(mounts); len(nested) != 0 {
		t.Errorf("montajes anidados: %+v", nested)
	}

	// Un `$` en el nombre se escapa en los dos lados del montaje: si no,
	// Compose interpolaría el destino y lo escrito se perdería al recrear.
	dollar := base
	dollar.Persist = []catalog.PersistDir{mustPersist(t, "~/.cache/$USER", "workspace")}
	gotDollar, _ := volumes(t, dollar)
	wantDollar := volume{Source: "/tmp/yb/workspaces/api-fix/home/.cache/$$USER", Target: "/home/yoby/.cache/$$USER"}
	if last := gotDollar[len(gotDollar)-1]; last != wantDollar {
		t.Errorf("montaje con $ = %+v, se esperaba %+v", last, wantDollar)
	}
}

// PlanOpen crea la carpeta de cada carpeta persistente en su nivel, antes del
// punto de control de la estructura, y las dos fases publican la misma
// configuración.
func TestPlanOpenPersistDirs(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	in := OpenPlanInput{
		Workspace:   ws,
		Project:     proj,
		Target:      resolved,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
		OwnerUID:    1000,
		OwnerGID:    1000,
		Persist: []catalog.PersistDir{
			mustPersist(t, "~/.local/state/nvim", "workspace"),
			mustPersist(t, "~/.local/share/nvim", "user"),
			mustPersist(t, "~/.config/gh", "identity"),
		},
	}
	res, err := PlanOpen(in)
	if err != nil {
		t.Fatal(err)
	}
	wsDir := resolved.WorkspaceDir(ws.ID())
	var mkdirs []string
	for _, s := range res.Plan.Steps[:res.StructureSteps] {
		if mk, ok := s.(plan.MkdirStep); ok && (strings.Contains(mk.Path, "/home/.local/") || strings.Contains(mk.Path, "/identity-home/cliente/")) {
			mkdirs = append(mkdirs, mk.Path)
		}
	}
	want := []string{
		resolved.RootDir + "/user/identity-home/cliente/.config/gh",
		resolved.RootDir + "/user/home/.local/share/nvim",
		wsDir + "/home/.local/state/nvim",
	}
	if !reflect.DeepEqual(mkdirs, want) {
		t.Errorf("carpetas persistentes creadas = %v, se esperaba %v", mkdirs, want)
	}
	publish, err := PlanOpenPublish(in)
	if err != nil {
		t.Fatal(err)
	}
	var planned, published string
	for _, s := range res.Plan.Steps {
		if w, ok := s.(plan.WriteFileStep); ok && w.Path == res.ComposePath {
			planned = w.Content
		}
	}
	for _, s := range publish.Steps {
		if w, ok := s.(plan.WriteFileStep); ok && w.Path == res.ComposePath {
			published = w.Content
		}
	}
	if planned == "" || planned != published {
		t.Error("PlanOpen y PlanOpenPublish deben publicar la misma configuración")
	}
	if !strings.Contains(published, res.ConfigHash) || !strings.Contains(published, "/home/yoby/.local/share/nvim") {
		t.Error("la configuración publicada debe llevar el hash de PlanOpen y los montajes persistentes")
	}
}

// ADR-0027: el render de git/config.
func TestRenderGitIdentity(t *testing.T) {
	cases := []struct {
		name string
		in   GitIdentity
		want string
	}{
		{"sin identidad", GitIdentity{}, ""},
		{"nombre y correo", GitIdentity{Name: "Ana Pérez", Email: "ana@cliente.com"}, "[user]\n\tname = \"Ana Pérez\"\n\temail = \"ana@cliente.com\"\n"},
		{"solo el correo", GitIdentity{Email: "ana@cliente.com"}, "[user]\n\temail = \"ana@cliente.com\"\n"},
		{"comillas y barra", GitIdentity{Name: `Ana "la" \ Pérez`, Email: "a@b"}, "[user]\n\tname = \"Ana \\\"la\\\" \\\\ Pérez\"\n\temail = \"a@b\"\n"},
		{"caracteres de control", GitIdentity{Name: "Ana\n[core]", Email: "a@b\x00"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RenderGitIdentity(tc.in); got != tc.want {
				t.Errorf("RenderGitIdentity() = %q, se esperaba %q", got, tc.want)
			}
		})
	}
}

// La publicación escribe git/config siempre, de forma atómica, antes de
// levantar Compose; también vacío sin identidad.
func TestPlanOpenPublishWritesGitIdentity(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	wsDir := resolved.WorkspaceDir(ws.ID())
	for _, id := range []GitIdentity{{Name: "Ana", Email: "ana@cliente.com"}, {}} {
		publish, err := PlanOpenPublish(OpenPlanInput{
			Workspace:   ws,
			Project:     proj,
			Target:      resolved,
			OwnerUID:    1000,
			OwnerGID:    1000,
			GitIdentity: id,
		})
		if err != nil {
			t.Fatal(err)
		}
		writeAt, upAt := -1, -1
		for i, s := range publish.Steps {
			switch st := s.(type) {
			case plan.WriteFileStep:
				if st.Path == wsDir+"/git/config" {
					writeAt = i
					if !st.Atomic || st.Content != RenderGitIdentity(id) {
						t.Errorf("escritura de git/config = %+v", st)
					}
				}
			case plan.ComposeUpStep:
				upAt = i
			}
		}
		if writeAt < 0 || upAt < writeAt {
			t.Errorf("git/config debía escribirse antes de compose up (%+v): escritura %d, compose %d", id, writeAt, upAt)
		}
	}
}

// ADR-0035: open escribe ssh/ con pasos anclados antes de Compose, sin cambiar
// el hash; lane open (KnownHosts nil) no lo toca, y las dos aseguran la carpeta
// con la estructura.
func TestPlanOpenPublishWritesKnownHosts(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	in := OpenPlanInput{
		Workspace: ws, Project: proj, Target: resolved, OwnerUID: 1000, OwnerGID: 1000, ImageRef: experience.LocalImageRef,
		Observation: OpenObservation{ExistingRepos: map[string]bool{"api": true, "shared": true}},
	}
	publishWith := func(content *string) (map[string]plan.AnchoredWriteStep, string) {
		t.Helper()
		in.KnownHosts = content
		p, err := PlanOpenPublish(in)
		if err != nil {
			t.Fatal(err)
		}
		writes := map[string]plan.AnchoredWriteStep{}
		compose := ""
		for _, s := range p.Steps {
			switch st := s.(type) {
			case plan.AnchoredWriteStep:
				if strings.HasPrefix(st.Rel, "workspaces/api-fix/ssh/") {
					if compose != "" {
						t.Error("las claves van antes de la configuración de Compose")
					}
					writes[filepath.Base(st.Rel)] = st
				}
			case plan.WriteFileStep:
				if strings.HasSuffix(st.Path, "/compose.json") {
					compose = st.Content
				}
			}
		}
		return writes, compose
	}
	one, two, none := "github.com ssh-ed25519 AAAA\n", "github.com ssh-ed25519 BBBB\n", ""
	first, firstCompose := publishWith(&one)
	want := map[string]plan.AnchoredWriteStep{
		"known_hosts": {Root: resolved.RootDir, Rel: "workspaces/api-fix/ssh/known_hosts", Data: []byte(one), Perm: 0o644},
		"yoby.conf":   {Root: resolved.RootDir, Rel: "workspaces/api-fix/ssh/yoby.conf", Data: []byte(RenderSSHConfig()), Perm: 0o644},
	}
	if !reflect.DeepEqual(first, want) {
		t.Errorf("escrituras = %+v", first)
	}
	if _, second := publishWith(&two); second != firstCompose {
		t.Error("otra clave no debe cambiar la configuración del contenedor")
	}
	if writes, _ := publishWith(&none); len(writes) != 2 || len(writes["known_hosts"].Data) != 0 {
		t.Errorf("sin servidores se escribe un known_hosts vacío: %+v", writes)
	}
	if writes, lane := publishWith(nil); len(writes) != 0 || lane != firstCompose {
		t.Errorf("sin KnownHosts no se toca ssh/ y la configuración es la misma: %+v", writes)
	}
	res, err := PlanOpen(in)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Plan.Steps[:res.StructureSteps], plan.Step(plan.MkdirStep{Path: SSHDir(res.WorkspaceDir), Perm: 0o755})) {
		t.Error("la estructura debía crear ssh/")
	}
	// Un contenedor creado antes del montaje queda desactualizado.
	const beforeSSH = "656f647ed0728efe860717688d7318aeee20120d7bcd03ef9872f44a46401966"
	created := Container{ImageID: "sha256:x", Labels: map[string]string{LabelConfig: beforeSSH}}
	if !IsStale(created, "sha256:x", res.ConfigHash, res.LegacyConfigHash) {
		t.Error("un contenedor sin el montaje de ssh/ debía darse por desactualizado")
	}
}

func TestSessionFocusedPanes(t *testing.T) {
	cases := map[string][]string{
		"CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n":                                            nil,
		"CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n1          terminal_0     N/A            \n": {"terminal_0"},
		"CLIENT_ID ZELLIJ_PANE_ID RUNNING_COMMAND\n1 terminal_0 N/A\n2 plugin_3 strider\n":       {"terminal_0", "plugin_3"},
		"CLIENT_ID ZELLIJ_PANE_ID\n7\n":                                                          {""},
		"":                                                                                       nil,
	}
	for out, want := range cases {
		if got := SessionFocusedPanes(out); !slices.Equal(got, want) {
			t.Errorf("SessionFocusedPanes(%q) = %q, esperaba %q", out, got, want)
		}
	}
}
