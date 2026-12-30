package workspace

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

func TestNestedMounts(t *testing.T) {
	cases := []struct {
		name   string
		mounts []BindMount
		want   []string
	}{
		{"hermanas", []BindMount{
			{Source: "/r/user/identities/c", Writable: true},
			{Source: "/r/user/ssh-agents/c"},
		}, nil},
		{"dentro de una con escritura", []BindMount{
			{Source: "/r/user/identities/c", Writable: true},
			{Source: "/r/user/identities/c/agent", Writable: true},
		}, []string{"/r/user/identities/c/agent"}},
		{"dentro de una de solo lectura", []BindMount{
			{Source: "/r/user/profile"},
			{Source: "/r/user/profile/x", Writable: true},
		}, nil},
		{"igual a una con escritura", []BindMount{
			{Source: "/r/a", Writable: true},
			{Source: "/r/a/", Target: "/otro"},
		}, []string{"/r/a/"}},
		{"dos iguales con escritura", []BindMount{
			{Source: "/r/a", Writable: true},
			{Source: "/r/a", Target: "/otro", Writable: true},
		}, []string{"/r/a", "/r/a"}},
		{"prefijo que no es un componente", []BindMount{
			{Source: "/r/user/identities/c", Writable: true},
			{Source: "/r/user/identities/cliente"},
		}, nil},
		{"sin limpiar", []BindMount{
			{Source: "/r/w", Writable: true},
			{Source: "/r/x/../w/y"},
		}, []string{"/r/x/../w/y"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, m := range NestedMounts(tc.mounts) {
				got = append(got, m.Source)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("NestedMounts = %v, esperaba %v", got, tc.want)
			}
		})
	}
}

// Clasificación de cada tipo de paso por las rutas del target que escribe
// (ADR-0022, «Regla de escrituras»).

// byPathWrites son los pasos que escriben siguiendo la ruta: devuelven las
// rutas que tocan. gitDir marca las que son la carpeta de trabajo de Git, que
// escribe dentro.
var byPathWrites = map[plan.StepKind]func(plan.Step) (paths []string, gitDir bool){
	plan.KindMkdir:      func(s plan.Step) ([]string, bool) { return []string{s.(plan.MkdirStep).Path}, false },
	plan.KindWriteFile:  func(s plan.Step) ([]string, bool) { return []string{s.(plan.WriteFileStep).Path}, false },
	plan.KindWriteBytes: func(s plan.Step) ([]string, bool) { return []string{s.(plan.WriteBytesStep).Path}, false },
	plan.KindRemove:     func(s plan.Step) ([]string, bool) { return []string{s.(plan.RemoveStep).Path}, false },
	plan.KindRename: func(s plan.Step) ([]string, bool) {
		return []string{s.(plan.RenameStep).From, s.(plan.RenameStep).To}, false
	},
	plan.KindSymlink:    func(s plan.Step) ([]string, bool) { return []string{s.(plan.SymlinkStep).Link}, false },
	plan.KindAgentStart: func(s plan.Step) ([]string, bool) { return []string{s.(plan.AgentStartStep).SocketPath}, false },
	plan.KindAgentStop: func(s plan.Step) ([]string, bool) {
		return []string{s.(plan.AgentStopStep).SocketPath}, false
	},
	plan.KindAgentReady:      func(s plan.Step) ([]string, bool) { return []string{s.(plan.AgentReadyStep).SocketPath}, false },
	plan.KindAgentVersion:    func(s plan.Step) ([]string, bool) { return []string{s.(plan.AgentVersionStep).Output}, false },
	plan.KindGitInit:         func(s plan.Step) ([]string, bool) { return []string{s.(plan.GitInitStep).Dir}, true },
	plan.KindGitClone:        func(s plan.Step) ([]string, bool) { return []string{s.(plan.GitCloneStep).Dir}, true },
	plan.KindGitSwitchBranch: func(s plan.Step) ([]string, bool) { return []string{s.(plan.GitSwitchBranchStep).Dir}, true },
	plan.KindGitCommit:       func(s plan.Step) ([]string, bool) { return []string{s.(plan.GitCommitStep).Dir}, true },
}

// anchoredRoots son los pasos anclados o que no reemplazan lo que encuentran:
// devuelven su Root, que se abre por ruta. Rel se recorre sin seguir enlaces.
var anchoredRoots = map[plan.StepKind]func(plan.Step) string{
	plan.KindAnchoredMkdir:  func(s plan.Step) string { return s.(plan.AnchoredMkdirStep).Root },
	plan.KindAnchoredWrite:  func(s plan.Step) string { return s.(plan.AnchoredWriteStep).Root },
	plan.KindAnchoredRemove: func(s plan.Step) string { return s.(plan.AnchoredRemoveStep).Root },
	plan.KindAnchoredRmdir:  func(s plan.Step) string { return s.(plan.AnchoredRmdirStep).Root },
	plan.KindPrepareClones:  func(s plan.Step) string { return s.(plan.PrepareClonesStep).Root },
	plan.KindPublishRepo:    func(s plan.Step) string { return s.(plan.PublishRepoStep).Root },
	plan.KindAgentLink:      func(s plan.Step) string { return s.(plan.AgentLinkStep).Dir },
	plan.KindDiscardDir:     func(s plan.Step) string { return s.(plan.DiscardDirStep).Root },
	// Cuentas de los agentes (ADR-0036).
	plan.KindAgentAccountSave:     func(s plan.Step) string { return s.(plan.AgentAccountSaveStep).Root },
	plan.KindAgentAccountRename:   func(s plan.Step) string { return s.(plan.AgentAccountRenameStep).Root },
	plan.KindAgentAccountActivate: func(s plan.Step) string { return s.(plan.AgentAccountActivateStep).Root },
	plan.KindAgentAccountSignOut:  func(s plan.Step) string { return s.(plan.AgentAccountSignOutStep).Root },
	plan.KindAgentAccountLabel:    func(s plan.Step) string { return s.(plan.AgentAccountLabelStep).Root },
}

// noTargetWrites son los pasos que no escriben por ruta en el target: usan un
// agente, Docker, un contenedor efímero con sus montajes o el relevo de Git.
var noTargetWrites = []plan.StepKind{
	plan.KindAgentAddKey,
	plan.KindCheckpoint,
	plan.KindTerminalLaunch,
	// Enfoca una ventana del host (ADR-0041).
	plan.KindWindowFocus,
	// Cierra las ventanas del workspace en el host al apagarlo (ADR-0045).
	plan.KindWindowsClose,
	// Abre o enfoca un panel de la pestaña de reenvíos de la ventana del workspace (ADR-0043, ADR-0045).
	plan.KindKittyTab,
	// Pinta las pestañas de esa ventana con un túnel de producción (ADR-0050).
	plan.KindKittyTabColor,
	plan.KindComposeUp,
	plan.KindAttach,
	plan.KindExec,
	plan.KindMiseLock,
	plan.KindImagePull,
	plan.KindAgentInstall,
	plan.KindContainerRemove,
	plan.KindContainerStop,
	plan.KindNetworkRemove,
	plan.KindComposeServiceUp,
	plan.KindVolumeRemove,
	plan.KindImageRemove,
	plan.KindGitWorktreeAdd,
	plan.KindGitWorktreeRemove,
	plan.KindGitWorktreeMark,
	plan.KindGitWorktreeUnmark,
	plan.KindGitBranchDelete,
	plan.KindGitLaneIntegrate,
}

// TestStepKindsClassified exige que cada constante StepKind declarada en
// internal/plan esté en exactamente una de las tres listas, aunque ningún
// plan de prueba la emita.
func TestStepKindsClassified(t *testing.T) {
	declared := declaredStepKinds(t, filepath.Join("..", "plan", "plan.go"))
	if err := checkStepKindsClassified(declared); err != nil {
		t.Fatal(err)
	}
}

func checkStepKindsClassified(declared []plan.StepKind) error {
	count := map[plan.StepKind]int{}
	for k := range byPathWrites {
		count[k]++
	}
	for k := range anchoredRoots {
		count[k]++
	}
	for _, k := range noTargetWrites {
		count[k]++
	}
	var problems []string
	for _, k := range declared {
		switch count[k] {
		case 0:
			problems = append(problems, fmt.Sprintf("%s no está clasificado", k))
		case 1:
		default:
			problems = append(problems, fmt.Sprintf("%s está en más de una lista", k))
		}
		delete(count, k)
	}
	for k := range count {
		problems = append(problems, fmt.Sprintf("%s está clasificado pero no existe", k))
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return fmt.Errorf("clasificación de los tipos de paso: %s", strings.Join(problems, "; "))
	}
	return nil
}

// declaredStepKinds lee con go/parser los valores de las constantes de tipo
// StepKind declaradas en el archivo.
func declaredStepKinds(t *testing.T, file string) []plan.StepKind {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []plan.StepKind
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != "StepKind" {
				// Una constante Kind… debe declarar el tipo StepKind de forma
				// explícita: con el tipo inferido, esta lectura no la vería.
				for _, name := range vs.Names {
					if strings.HasPrefix(name.Name, "Kind") {
						t.Fatalf("la constante %s de %s no declara el tipo StepKind de forma explícita", name.Name, file)
					}
				}
				continue
			}
			for _, v := range vs.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Fatalf("constante StepKind sin un literal de texto: %#v", v)
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				kinds = append(kinds, plan.StepKind(s))
			}
		}
	}
	if len(kinds) == 0 {
		t.Fatalf("no se encontró ninguna constante StepKind en %s", file)
	}
	return kinds
}

// TestMountAndWriteRule comprueba la regla del ADR-0022 sobre la configuración
// de compose y los planes que genera yoby para el mismo workspace y perfil:
// ninguna fuente de montaje está dentro de una con escritura, y ningún paso
// escribe por ruta dentro de una.
func TestMountAndWriteRule(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	tgtID, _ := catalog.ParseID("laptop")
	laneID, _ := catalog.ParseID("fix-login")
	for _, root := range []string{"/tmp/yb", "/tmp/y$HOME${X}b"} {
		for _, wsName := range []string{"api-fix", "vacio-dev"} {
			t.Run(wsName+" en "+root, func(t *testing.T) {
				wsID, _ := catalog.ParseID(wsName)
				ws := cat.Workspaces()[wsID]
				proj := cat.Projects()[ws.Project()]
				resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{ThisTarget: "laptop"}, "/home/ana")
				resolved.RootDir = root
				plans, composes := mountRulePlans(t, ws, proj, resolved, laneID)
				for name, compose := range composes {
					if err := checkMountRule(compose, plans); err != nil {
						t.Fatalf("compose.json de %s: %v", name, err)
					}
					if err := checkAccountsNotMounted(compose, root); err != nil {
						t.Fatalf("compose.json de %s: %v", name, err)
					}
				}
			})
		}
	}
}

// mountRulePlans arma los planes de create, open (con y sin repositorios por
// clonar), del agente, de la publicación de open y de lane open, y
// devuelve también, por plan, el compose.json que escriben PlanOpen y
// PlanOpenPublish, que es el que aplican `open` y `lane open`.
func mountRulePlans(t *testing.T, ws catalog.Workspace, proj catalog.Project, resolved target.Resolved, laneID catalog.ID) (map[string]plan.Plan, map[string]string) {
	t.Helper()
	plans := map[string]plan.Plan{}
	composes := map[string]string{}
	wsDir := resolved.WorkspaceDir(ws.ID())
	composeOf := func(name string, p plan.Plan, path string) {
		for _, s := range p.Steps {
			if w, ok := s.(plan.WriteFileStep); ok && w.Path == path {
				composes[name] = w.Content
				return
			}
		}
		t.Fatalf("el plan %s no escribe %s", name, path)
	}
	// El agente del perfil en la máquina actual: el que deja open, el temporal
	// de create y lane open, y su detención (ADR-0035).
	agentDir := resolved.SSHAgentDir(ws.Identity())
	for name, in := range map[string]identity.AgentPlanInput{
		"agente persistente": {AgentDir: agentDir, Keys: []string{"/home/ana/.ssh/cliente"}, Publish: true},
		"agente listo":       {AgentDir: agentDir, Ready: true, Publish: true},
		"agente temporal":    {AgentDir: agentDir, Keys: []string{"/home/ana/.ssh/cliente"}, Temporary: true},
	} {
		plans[name] = identity.BuildAgentPlan(in)
	}
	plans["detención del agente"] = identity.StopAgentPlan(agentDir, true)
	// Las cuentas del perfil (ADR-0036): cambiar, renombrar y quitar la sesión.
	scope := agent.AccountScope{Root: resolved.RootDir, Identity: ws.Identity(), Agent: "claude"}
	personal, _ := catalog.ParseID("personal")
	work, _ := catalog.ParseID("trabajo")
	other, _ := catalog.ParseID("otra")
	accounts := agent.Accounts{
		Session: agent.Session{State: agent.SessionComplete, Print: "p"},
		Stored:  []agent.StoredAccount{{Name: personal, Print: "p"}, {Name: work, Print: "t"}},
	}
	for name, decide := range map[string]func() (agent.AccountDecision, *agent.AccountError){
		"account use":       func() (agent.AccountDecision, *agent.AccountError) { return scope.DecideUse(accounts, work) },
		"account save":      func() (agent.AccountDecision, *agent.AccountError) { return scope.DecideSave(accounts, other) },
		"account use --new": func() (agent.AccountDecision, *agent.AccountError) { return scope.DecideSignOut(accounts, other) },
	} {
		d, err := decide()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		plans[name], plans[name+", etiqueta"] = d.Plan, d.Label
	}
	for _, missing := range []bool{false, true} {
		existing := map[string]bool{}
		for _, r := range proj.Repositories() {
			existing[r.Name()] = !missing
		}
		in := OpenPlanInput{
			Workspace:   ws,
			Project:     proj,
			Target:      resolved,
			Observation: OpenObservation{ExistingRepos: existing},
			OwnerUID:    1000,
			OwnerGID:    1000,
			ImageRef:    experience.LocalImageRef,
			CloneNonce:  "n0",
			// Carpetas persistentes de los tres niveles (ADR-0026 y ADR-0032).
			Persist: persistOfAllLevels(t),
		}
		variant := fmt.Sprintf("(faltan repos %v)", missing)
		res, err := PlanOpen(in)
		if err != nil {
			t.Fatalf("PlanOpen: %v", err)
		}
		plans["open "+variant] = res.Plan
		composeOf("open "+variant, res.Plan, res.ComposePath)
		publish, err := PlanOpenPublish(in)
		if err != nil {
			t.Fatalf("PlanOpenPublish: %v", err)
		}
		plans["publicación de open "+variant] = publish
		composeOf("publicación de open "+variant, publish, ComposeFilePath(wsDir))

		created, err := PlanCreate(CreatePlanInput{
			CatalogDir:  "/tmp/catalogo",
			WorkspaceID: ws.ID(),
			Project:     proj,
			Target:      resolved,
			IdentityID:  ws.Identity(),
			Branch:      ws.Branch(),
			CloneNonce:  "n0",
		})
		if err != nil {
			t.Fatalf("PlanCreate: %v", err)
		}
		for phase, cp := range createPhases(created) {
			plans["create, "+phase] = cp
		}
	}
	// En un target remoto, el plan del target clona con el agente reenviado.
	remoteTarget := resolved
	remoteTarget.Kind = target.KindRemote
	remoteCreated, err := PlanCreate(CreatePlanInput{
		CatalogDir:  "/tmp/catalogo",
		WorkspaceID: ws.ID(),
		Project:     proj,
		Target:      remoteTarget,
		IdentityID:  ws.Identity(),
		Branch:      ws.Branch(),
		CloneNonce:  "n0",
		CloneEnv:    map[string]string{"SSH_AUTH_SOCK": "/tmp/yoby-1000/fwd/ab/agent.sock"},
	})
	if err != nil {
		t.Fatalf("PlanCreate remoto: %v", err)
	}
	for phase, cp := range createPhases(remoteCreated) {
		plans["create remoto, "+phase] = cp
	}
	if repos := proj.Repositories(); len(repos) > 0 {
		var obs []LaneRepoObservation
		for i, r := range repos {
			obs = append(obs, LaneRepoObservation{
				Name:       r.Name(),
				RepoDir:    filepath.Join(wsDir, "repositories", r.Name()),
				IsPrimary:  i == 0,
				Declared:   true,
				BaseCommit: strings.Repeat(strconv.Itoa(i+1), 40),
				BaseRev:    "HEAD",
			})
		}
		lane, err := PlanLaneOpen(LaneOpenPlanInput{
			RootDir:           resolved.RootDir,
			WorkspaceID:       ws.ID(),
			WorkspaceDir:      wsDir,
			CanonicalLanesDir: filepath.Join(wsDir, "lanes"),
			Project:           proj,
			Lane:              laneID,
			Repos:             obs,
		})
		if err != nil {
			t.Fatalf("PlanLaneOpen: %v", err)
		}
		plans["lane open"] = lane.Plan
	}
	return plans, composes
}

// createPhases son los tres planes de create, por nombre.
func createPhases(r CreatePlanResult) map[string]plan.Plan {
	return map[string]plan.Plan{"raíz compartida": r.Shared, "target": r.Target, "host": r.Host}
}

// La regla alcanza a cada fase de create: una escritura bajo un montaje con
// escritura en cualquiera de los tres planes se detecta.
func TestMountRuleCoversCreatePhases(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	tgtID, _ := catalog.ParseID("laptop")
	laneID, _ := catalog.ParseID("fix-login")
	wsID, _ := catalog.ParseID("api-fix")
	ws := cat.Workspaces()[wsID]
	proj := cat.Projects()[ws.Project()]
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{ThisTarget: "laptop"}, "/home/ana")
	resolved.RootDir = "/tmp/yb"
	plans, composes := mountRulePlans(t, ws, proj, resolved, laneID)
	compose := composes["open (faltan repos false)"]
	if compose == "" {
		t.Fatalf("sin compose de open: %v", slices.Sorted(maps.Keys(composes)))
	}
	bad := plan.WriteFileStep{Path: filepath.Join(resolved.IdentityDir(ws.Identity()), "plantado"), Content: "x"}
	for _, phase := range []string{"raíz compartida", "target", "host"} {
		for _, prefix := range []string{"create, " + phase, "create remoto, " + phase} {
			mutated := maps.Clone(plans)
			p := mutated[prefix]
			p.Steps = append(slices.Clone(p.Steps), bad)
			mutated[prefix] = p
			err := checkMountRule(compose, mutated)
			if err == nil || !strings.Contains(err.Error(), prefix+": ") {
				t.Errorf("%s: la escritura bajo un montaje debía detectarse: %v", prefix, err)
			}
		}
	}
}

// Las carpetas de nivel identity van fuera de user/identities/<perfil>/, que se
// monta entera con escritura (ADR-0032): dentro de ella, la regla falla.
func TestMountRuleIdentityHome(t *testing.T) {
	cat := loadOpenTestCatalog(t)
	tgtID, _ := catalog.ParseID("laptop")
	laneID, _ := catalog.ParseID("fix-login")
	wsID, _ := catalog.ParseID("api-fix")
	ws := cat.Workspaces()[wsID]
	proj := cat.Projects()[ws.Project()]
	resolved := target.Resolve(cat.Targets()[tgtID], config.LocalConfig{ThisTarget: "laptop"}, "/home/ana")
	resolved.RootDir = "/tmp/yb"
	plans, composes := mountRulePlans(t, ws, proj, resolved, laneID)
	compose := composes["open (faltan repos false)"]
	source := filepath.Join(IdentityHomeDir(resolved.RootDir, ws.Identity()), ".config", "gh")
	if !strings.Contains(compose, strconv.Quote(source)) {
		t.Fatalf("compose.json no monta la carpeta identity %s:\n%s", source, compose)
	}
	if err := checkMountRule(compose, plans); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(resolved.IdentityDir(ws.Identity()), "home", ".config", "gh")
	bad := strings.Replace(compose, strconv.Quote(source), strconv.Quote(moved), 1)
	if err := checkMountRule(bad, plans); err == nil || !strings.Contains(err.Error(), moved) {
		t.Errorf("una carpeta identity dentro de user/identities/ debía detectarse: %v", err)
	}
}

// Las cuentas guardadas no las ve ningún contenedor (ADR-0036): falla si
// compose monta su carpeta, algo de adentro o una que la contiene.
func TestAccountsNotMounted(t *testing.T) {
	mount := func(source string) string {
		return fmt.Sprintf(`{"services":{"w":{"volumes":[{"type":"bind","source":%q,"target":"/x","read_only":true}]}}}`, source)
	}
	for source, ok := range map[string]bool{
		"/r/user/agent-accounts":                false,
		"/r/user/agent-accounts/cliente/claude": false,
		"/r/user":                               false,
		"/r":                                    false,
		"/r/user/agents":                        true,
		"/r/user/identities/cliente":            true,
	} {
		if err := checkAccountsNotMounted(mount(source), "/r"); (err == nil) != ok {
			t.Errorf("%s: %v", source, err)
		}
	}
}

func checkAccountsNotMounted(compose, root string) error {
	mounts, err := composeMounts(compose)
	if err != nil {
		return err
	}
	dir := agent.AccountsDir(root)
	for _, m := range mounts {
		if PathWithin(m.Source, dir) || PathWithin(dir, m.Source) {
			return fmt.Errorf("el montaje %s (%s) deja a la vista las cuentas guardadas de %s (ADR-0036)", m.Target, m.Source, dir)
		}
	}
	return nil
}

// composeMounts lee los montajes de la configuración de compose, con los
// valores escapados por composeLiteral.
func composeMounts(compose string) ([]BindMount, error) {
	var doc struct {
		Services map[string]struct {
			Volumes []struct {
				Type     string `json:"type"`
				Source   string `json:"source"`
				Target   string `json:"target"`
				ReadOnly bool   `json:"read_only"`
			} `json:"volumes"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(compose), &doc); err != nil {
		return nil, fmt.Errorf("compose.json: %w", err)
	}
	var mounts []BindMount
	for _, svc := range doc.Services {
		for _, v := range svc.Volumes {
			if v.Type != "bind" {
				return nil, fmt.Errorf("montaje %s de tipo %q", v.Target, v.Type)
			}
			mounts = append(mounts, BindMount{
				Source:   strings.ReplaceAll(v.Source, "$$", "$"),
				Target:   v.Target,
				Writable: !v.ReadOnly,
			})
		}
	}
	if len(mounts) == 0 {
		return nil, fmt.Errorf("compose.json sin montajes")
	}
	return mounts, nil
}

// checkMountRule aplica las dos reglas del ADR-0022 a la configuración de
// compose y a los planes.
func checkMountRule(compose string, plans map[string]plan.Plan) error {
	mounts, err := composeMounts(compose)
	if err != nil {
		return err
	}
	var problems []string
	for _, m := range NestedMounts(mounts) {
		problems = append(problems, fmt.Sprintf("la fuente de %s (%s) está dentro de una fuente con escritura", m.Target, m.Source))
	}
	var writable []string
	for _, m := range mounts {
		if m.Writable {
			writable = append(writable, filepath.Clean(m.Source))
		}
	}
	names := make([]string, 0, len(plans))
	for name := range plans {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		p := plans[name]
		for _, s := range append(slices.Clone(p.Steps), p.AlwaysSteps...) {
			problems = append(problems, stepWriteProblems(name, s, writable)...)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("regla de montajes y escrituras (ADR-0022):\n%s", strings.Join(problems, "\n"))
	}
	return nil
}

func stepWriteProblems(planName string, s plan.Step, writable []string) []string {
	var problems []string
	if f, ok := byPathWrites[s.Kind()]; ok {
		paths, gitDir := f(s)
		for _, p := range paths {
			if p == "" {
				continue
			}
			for _, w := range writable {
				if !PathWithin(p, w) {
					continue
				}
				// Crear el propio punto de montaje está permitido: su madre no
				// se monta. Git, en cambio, escribe dentro de su carpeta.
				if mk, ok := s.(plan.MkdirStep); ok && !gitDir && filepath.Clean(mk.Path) == w {
					continue
				}
				problems = append(problems, fmt.Sprintf("%s: %s escribe por ruta en %s, dentro del montaje con escritura %s", planName, s.Kind(), p, w))
			}
		}
		return problems
	}
	if f, ok := anchoredRoots[s.Kind()]; ok {
		root := f(s)
		for _, w := range writable {
			if PathWithin(root, w) {
				problems = append(problems, fmt.Sprintf("%s: %s abre su raíz %s dentro del montaje con escritura %s", planName, s.Kind(), root, w))
			}
		}
		return problems
	}
	if slices.Contains(noTargetWrites, s.Kind()) {
		return nil
	}
	return []string{fmt.Sprintf("%s: el tipo de paso %s no está clasificado", planName, s.Kind())}
}

// persistOfAllLevels son carpetas persistentes de los tres niveles y de las
// cuatro bases.
func persistOfAllLevels(t *testing.T) []catalog.PersistDir {
	t.Helper()
	var out []catalog.PersistDir
	for dir, level := range map[string]string{
		"~/.config/git-ai-commit": "user",
		"~/.local/share/nvim":     "user",
		"~/.config/gh":            "identity",
		"~/.local/state/nvim":     "workspace",
		"~/.cache/zoxide":         "workspace",
	} {
		d, err := catalog.ParsePersistDir(dir, level)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}
