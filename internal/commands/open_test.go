package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/icon"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

const (
	testExperienceID      = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	testOtherExperienceID = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

func testReadExperienceLockfile(context.Context, string, string) ([]byte, error) {
	return []byte("lockfile_version = 5\n"), nil
}

type openRecordingApplier struct {
	plans []plan.Plan
	fn    func(ctx context.Context, p plan.Plan) error
}

func (r *openRecordingApplier) Apply(ctx context.Context, p plan.Plan) error {
	r.plans = append(r.plans, p)
	if r.fn != nil {
		return r.fn(ctx, p)
	}
	return nil
}

type openFixture struct {
	catalogDir string
	localFile  string
	rootDir    string
	wsDir      string
}

func setupOpenFixture(t *testing.T, localTOML string, projectTOML string, branch string) openFixture {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	// El usuario ya conoce el servidor de los repositorios del fixture. Solo
	// aquí, que acaba de aislar HOME: setupOpenFixtureFiles no lo garantiza.
	writeKnownHosts(t, "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5\n")
	return setupOpenFixtureFiles(t, xdg, localTOML, projectTOML, branch)
}

// realHome es el HOME con que arrancó el proceso de los tests: el del usuario.
var realHome = os.Getenv("HOME")

// writeKnownHosts escribe el known_hosts del HOME aislado del test. Falla si
// HOME sigue siendo el del usuario: escribir ahí borraría el suyo.
func writeKnownHosts(t *testing.T, content string) {
	t.Helper()
	home := os.Getenv("HOME")
	if home == "" || home == realHome {
		t.Fatalf("HOME no está aislado (%q): no se escribe known_hosts", home)
	}
	writeFixture(t, filepath.Join(home, ".ssh", "known_hosts"), content, 0o600)
}

// setupOpenFixtureFiles escribe el catálogo, local.toml y la raíz del fixture
// bajo xdg sin tocar el entorno del proceso, para los subtests en paralelo que
// heredan el entorno aislado de su padre (setupIsolatedEnv).
func setupOpenFixtureFiles(t *testing.T, xdg, localTOML, projectTOML, branch string) openFixture {
	t.Helper()
	// Directorio corto en /tmp para respetar el límite de 107 bytes de los sockets Unix.
	shortBase, err := os.MkdirTemp("", "yb-open-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	rootDir := filepath.Join(shortBase, "r")

	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")
	if projectTOML == "" {
		projectTOML = "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n"
	}
	wsTOML := "id = \"api-fix\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n"
	if branch != "" {
		wsTOML += "branch = \"" + branch + "\"\n"
	}

	files := map[string]string{
		"yoby.toml":                  "format = 1\n",
		"identities/cliente.toml":    "id = \"cliente\"\n",
		"targets/laptop.toml":        "id = \"laptop\"\nroot = \"" + rootDir + "\"\n",
		"targets/remoto.toml":        "id = \"remoto\"\nssh = \"srv-remoto\"\n",
		"projects/api/project.toml":  projectTOML,
		"workspaces/api-fix.toml":    wsTOML,
		"workspaces/api-remoto.toml": "id = \"api-remoto\"\nproject = \"api\"\ntarget = \"remoto\"\nidentity = \"cliente\"\n",
	}
	for rel, content := range files {
		full := filepath.Join(catDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if localTOML == "" {
		localTOML = "this_target = \"laptop\"\n"
	}
	if err := os.MkdirAll(filepath.Dir(localFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localFile, []byte(localTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	return openFixture{
		catalogDir: catDir,
		localFile:  localFile,
		rootDir:    rootDir,
		wsDir:      filepath.Join(rootDir, "workspaces", "api-fix"),
	}
}

const testProject = "yoby-1000-api-fix"

// projectContainer es un contenedor del proyecto de compose de api-fix.
func projectContainer(id string, running bool, health string) local.ContainerInfo {
	return local.ContainerInfo{
		ID:      id,
		ImageID: testExperienceID,
		Running: running,
		Health:  health,
		Labels: map[string]string{
			workspace.LabelWorkspace:      "api-fix",
			workspace.LabelProject:        "api",
			workspace.LabelOwner:          "1000",
			workspace.LabelComposeProject: testProject,
		},
	}
}

// findSequence devuelve una observación por llamada (la última se repite).
func findSequence(wsDir string, lists ...[]local.ContainerInfo) func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
	calls := 0
	return func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		project := labels[workspace.LabelComposeProject]
		want := map[string]string{
			workspace.LabelComposeProject: project,
			workspace.LabelComposeService: workspace.ComposeService,
		}
		if !maps.Equal(labels, want) || !strings.HasSuffix(project, "-api-fix") {
			return nil, fmt.Errorf("búsqueda de contenedores con %v, se esperaba %v", labels, want)
		}
		i := min(calls, len(lists)-1)
		calls++
		infos := slices.Clone(lists[i])
		for j := range infos {
			if infos[j].Mounts == nil {
				infos[j].Mounts = []local.ContainerMount{{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir}}
			}
		}
		return infos, nil
	}
}

// windowApplier es el aplicador del host de los tests: al lanzar la ventana,
// confirma el traspaso del agente como lo haría su `yoby attach`.
type windowApplier struct {
	planApplier
	lockBase string
}

func (a windowApplier) Apply(ctx context.Context, p plan.Plan) error {
	if err := a.planApplier.Apply(ctx, p); err != nil {
		return err
	}
	if mark := launchedHandoff(p); mark != "" {
		return agentPlace{lockBase: a.lockBase}.confirmHandoff(mark)
	}
	return nil
}

// launchedHandoff es la marca del traspaso de la ventana, o del tab del
// workspace (ADR-0045), que lanza p, o vacío.
func launchedHandoff(p plan.Plan) string {
	for _, s := range p.Steps {
		if k, ok := s.(plan.KittyTabStep); ok {
			if i := slices.Index(k.Args, "--agent-handoff"); i >= 0 {
				return k.Args[i+1]
			}
		}
		if l, ok := s.(plan.TerminalLaunchStep); ok {
			if i := slices.Index(l.Args, "--agent-handoff"); i >= 0 {
				return l.Args[i+1]
			}
			// En kitty, el comando va en la sesión, con cada palabra entre
			// comillas (ADR-0041).
			if _, rest, ok := strings.Cut(l.Stdin, "'--agent-handoff' '"); ok {
				mark, _, _ := strings.Cut(rest, "'")
				return mark
			}
		}
	}
	return ""
}

// launches cuenta los planes que lanzan una ventana.
func launches(plans []plan.Plan) int {
	n := 0
	for _, p := range plans {
		if hasStep(p, plan.KindTerminalLaunch) {
			n++
		}
	}
	return n
}

// planWith devuelve el último plan aplicado con un paso de tipo kind.
func planWith(t *testing.T, plans []plan.Plan, kind plan.StepKind) plan.Plan {
	t.Helper()
	for i := len(plans) - 1; i >= 0; i-- {
		if hasStep(plans[i], kind) {
			return plans[i]
		}
	}
	t.Fatalf("no se aplicó ningún plan con %s", kind)
	return plan.Plan{}
}

func makeTestDeps(fx openFixture, targetApplier, hostApplier planApplier) openDeps {
	lockBase := filepath.Join(filepath.Dir(fx.rootDir), "runtime")
	if hostApplier != nil {
		hostApplier = windowApplier{hostApplier, lockBase}
	}
	return openDeps{
		targetApplier:     targetApplier,
		hostApplier:       hostApplier,
		hasInteractiveTTY: func() bool { return true },
		detectTerminals: func() local.InstalledTerminals {
			return local.InstalledTerminals{KittyPath: "/fake/kitty"}
		},
		dockerCheck:        func(ctx context.Context) error { return nil },
		dockerCheckCompose: func(ctx context.Context) error { return nil },
		dockerInspectImage: func(ctx context.Context, imageRef string) (string, error) {
			return testExperienceID, nil
		},
		dockerImageDetails: func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel: experience.ContractVersion,
				experience.ToolsLabel:    "git,mise,zellij",
				experience.DotfilesLabel: "~/.config/lazygit/config.yml",
			}}, nil
		},
		dockerReadImageFile: testReadExperienceLockfile,
		// Sin contenedor antes de aplicar; uno nuevo y listo después.
		dockerFindContainers: findSequence(fx.wsDir, nil, []local.ContainerInfo{projectContainer("cid-new", true, "healthy")}),
		// Un agente del perfil ya en marcha: lo que hace open sin él se prueba en
		// attach_agent_test.go, con agentes reales.
		agentIsReady:      func(ctx context.Context, socketPath string) (bool, error) { return true, nil },
		executable:        func() (string, error) { return "/abs/yoby", nil },
		ownerUID:          1000,
		ownerGID:          1000,
		workspaceLockBase: lockBase,
		// El entorno ya está aislado (setupIsolatedEnv).
		hostState: defaultHostState(),
		// Sin Hyprland: los tests de ir a la ventana ponen el suyo.
		windows: func(context.Context) ([]terminal.Window, error) { return nil, desktop.ErrUnavailable },
		// Ni los sockets de las ventanas de kitty del usuario, que apagar
		// cerraría (ADR-0045).
		kittySockets: func(string, string) []string { return nil },
		dataDir:      config.DefaultDataDir,
	}
}

// readyFixture prepara api-fix con su repositorio ya clonado y la raíz con 0700.
func readyFixture(t *testing.T) openFixture {
	t.Helper()
	fx := setupOpenFixture(t, "", "", "")
	if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return fx
}

func TestOpenPreflightOrderAndErrors(t *testing.T) {
	t.Run("workspace inexistente devuelve workspace.not_found", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)

		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "nada"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.not_found" || cmdErr.Category != CategoryGeneral {
			t.Fatalf("error = %#v, esperaba workspace.not_found", err)
		}
		if len(applier.plans) != 0 {
			t.Errorf("no debía aplicar ningún plan")
		}
	})

	t.Run("terminal antes que Docker (falla con terminal.not_configured sin consultar Docker)", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{} }
		dockerCalled := false
		deps.dockerCheck = func(ctx context.Context) error {
			dockerCalled = true
			return local.ErrDockerUnavailable
		}

		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "terminal.not_configured" {
			t.Fatalf("error = %#v, esperaba terminal.not_configured", err)
		}
		if dockerCalled {
			t.Error("Docker no debía comprobarse antes de la terminal")
		}
	})

	t.Run("llaves faltantes con repositorios por clonar falla con identity.no_keys sin crear nada", func(t *testing.T) {
		fx := setupOpenFixture(t, "this_target = \"laptop\"\n", "", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)

		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "identity.no_keys" {
			t.Fatalf("error = %#v, esperaba identity.no_keys", err)
		}
		if _, statErr := os.Stat(fx.rootDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("no debía crear %s al fallar por falta de llaves", fx.rootDir)
		}
		if len(applier.plans) != 0 {
			t.Errorf("no debía aplicar ningún plan")
		}
	})

	// Spec identidades, «Abrir sin poder cargar las llaves».
	t.Run("sin repositorios que clonar no exige llaves ni inicia agente: avisa", func(t *testing.T) {
		fx := setupOpenFixture(t, "this_target = \"laptop\"\n", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}

		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.dockerFindContainers = findSequence(fx.wsDir, nil, []local.ContainerInfo{projectContainer("cid-new-1234", true, "healthy")})
		deps.agentIsReady = func(context.Context, string) (bool, error) { return false, nil }

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt sin repos faltantes falló: %v", err)
		}
		if res.Container.ID != "cid-new-1234" || res.Container.State != "created" || res.Terminal != "kitty" {
			t.Fatalf("OpenResult inesperado: %+v", res)
		}
		for _, p := range targetApp.plans {
			if hasStep(p, plan.KindAgentStart) || len(p.AlwaysSteps) != 0 {
				t.Errorf("no debía iniciar ningún agente sin llaves: %+v", p)
			}
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "sin el agente SSH de cliente") {
			t.Errorf("debía avisar que la ventana queda sin agente: %q", res.Warnings)
		}
		if mark := launchedHandoff(hostApp.plans[0]); mark != "" {
			t.Errorf("sin agente no hay traspaso: %q", mark)
		}
	})
}

func TestOpenSecondCloneFailurePreservesFirstAndStructure(t *testing.T) {
	// Crear un repo git real local para api y una URL inválida para shared.
	srcRepo := filepath.Join(t.TempDir(), "api.git")
	if err := os.MkdirAll(srcRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, srcRepo, "init")
	if err := os.WriteFile(filepath.Join(srcRepo, "README.md"), []byte("hola\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, srcRepo, "add", "README.md")
	runGit(t, srcRepo, "commit", "-m", "inicial")

	badRepo := filepath.Join(t.TempDir(), "no-existe.git")

	// Crear llave ficticia para satisfacer la validación de llaves de local.toml.
	keyFile := filepath.Join(t.TempDir(), "fake_key")
	if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}

	projTOML := "id = \"api\"\nidentities = [\"cliente\"]\n\n" +
		"[[repositories]]\nname = \"api\"\nurl = \"" + srcRepo + "\"\n\n" +
		"[[repositories]]\nname = \"shared\"\nurl = \"" + badRepo + "\"\n"
	localTOML := "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\"" + keyFile + "\"]\n"

	fx := setupOpenFixture(t, localTOML, projTOML, "")

	if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Ejecutor que aplica de verdad todos los pasos salvo los del agente (el repo
	// es una ruta local, no SSH). El fallo llega en el segundo clonado, antes de
	// compose up, así que Docker no se usa.
	realExec := local.NewExecutor()
	var filteredApplier openRecordingApplier
	filteredApplier.fn = func(ctx context.Context, p plan.Plan) error {
		var cleanPlan plan.Plan
		for _, s := range p.Steps {
			switch s.Kind() {
			case plan.KindAgentStart, plan.KindAgentAddKey, plan.KindSymlink:
				continue
			case plan.KindGitClone:
				gc := s.(plan.GitCloneStep)
				gc.Env = nil
				cleanPlan.Add(gc)
			default:
				cleanPlan.Add(s)
			}
		}
		for _, a := range p.AlwaysSteps {
			if a.Kind() == plan.KindAgentStop {
				continue
			}
			cleanPlan.AddAlways(a)
		}
		return realExec.Apply(ctx, cleanPlan)
	}

	hostApp := &openRecordingApplier{}
	deps := makeTestDeps(fx, &filteredApplier, hostApp)

	_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
	if err == nil {
		t.Fatal("esperaba error al fallar el segundo clonado")
	}

	// El primer repositorio y la estructura deben conservarse; el segundo no debe existir.
	if _, statErr := os.Stat(filepath.Join(fx.wsDir, "repositories", "api", "README.md")); statErr != nil {
		t.Errorf("el primer repositorio clonado (api) debía conservarse: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(fx.wsDir, "repositories", "shared")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("el clon parcial de shared debía eliminarse (stat=%v)", statErr)
	}
	// El clon fallido no queda en la carpeta privada (ADR-0021).
	if entries, _ := os.ReadDir(workspace.ClonesDir(fx.wsDir)); len(entries) != 0 {
		t.Errorf(".yoby/clones debía quedar sin clones: %v", entries)
	}
	if len(hostApp.plans) != 0 {
		t.Errorf("no debía abrir ventana ni conectarse tras fallo en clonado")
	}

	// Un segundo intento debe planificar clonar SOLO shared.
	retryTarget := &openRecordingApplier{}
	retryDeps := makeTestDeps(fx, retryTarget, hostApp)
	if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, retryDeps); err != nil {
		t.Fatalf("reintento con aplicador de prueba falló: %v", err)
	}
	var clonedDirs []string
	for _, s := range planWith(t, retryTarget.plans, plan.KindGitClone).Steps {
		if gc, ok := s.(plan.GitCloneStep); ok {
			clonedDirs = append(clonedDirs, filepath.Base(gc.Dir))
		}
	}
	if len(clonedDirs) != 1 || !strings.HasPrefix(clonedDirs[0], "shared-") {
		t.Errorf("en el reintento debía clonar solo shared, obtuvo %v", clonedDirs)
	}
}

func TestOpenBusyLockAndOutdatedAndDerivedUIDAndJSON(t *testing.T) {
	t.Run("dos aperturas a la vez: la segunda falla con workspace.busy", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}

		// Mantener el lock abierto desde otro descriptor mientras corre el segundo open.
		lock, err := acquireWorkspaceLock(filepath.Join(filepath.Dir(fx.rootDir), "runtime"), testProject, os.Getuid())
		if err != nil {
			t.Fatalf("acquireWorkspaceLock: %v", err)
		}
		defer func() { _ = lock.Close() }()

		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		_, err = openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.busy" || cmdErr.Category != CategoryGeneral {
			t.Fatalf("error = %#v, esperaba workspace.busy", err)
		}
		if len(applier.plans) != 0 {
			t.Errorf("no debía ejecutar ningún plan cuando el workspace está ocupado")
		}
	})

	t.Run("UID distinto del de la imagen no da aviso; otra imagen sí", func(t *testing.T) {
		fx := readyFixture(t)

		// Calcular el hash exacto de la configuración actual, con un UID y un
		// GID del usuario del target distintos de los de la imagen (1000).
		cat, err := catalog.Load(fx.catalogDir)
		if err != nil {
			t.Fatal(err)
		}
		wsID, _ := catalog.ParseID("api-fix")
		ws := cat.Workspaces()[wsID]
		proj := cat.Projects()[ws.Project()]
		_, cfgHash, err := workspace.RenderComposeJSON(workspace.ComposeConfigInput{
			WorkspaceID:  wsID,
			Project:      proj,
			RootDir:      fx.rootDir,
			WorkspaceDir: fx.wsDir,
			Identity:     ws.Identity(),
			IdentityDir:  filepath.Join(fx.rootDir, "user", "identities", "cliente"),
			AgentDir:     filepath.Join(fx.rootDir, "user", "ssh-agents", "cliente"),
			ImageRef:     testExperienceID,
			OwnerUID:     1234,
			OwnerGID:     1234,
		})
		if err != nil {
			t.Fatal(err)
		}

		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.ownerUID, deps.ownerGID = 1234, 1234
		existing := projectContainer("cid-existing", true, "healthy")
		existing.Labels[workspace.LabelOwner] = "1234"
		existing.Labels[workspace.LabelComposeProject] = "yoby-1234-api-fix"
		existing.Labels[workspace.LabelConfig] = cfgHash
		deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{existing})

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt falló: %v", err)
		}
		if len(res.Warnings) != 0 {
			t.Errorf("no debía avisar con la misma imagen y configuración, obtuvo: %v", res.Warnings)
		}
		if res.Container.State != "running" || res.Container.ID != "cid-existing" {
			t.Errorf("Container = %+v, esperaba cid-existing running", res.Container)
		}

		// Un contenedor con otra imagen que la registrada requiere --recreate.
		storeTestExperience(t, fx, testOtherExperienceID, "")
		deps.dockerInspectImage = func(context.Context, string) (string, error) { return testOtherExperienceID, nil }
		res2, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt con imagen nueva falló: %v", err)
		}
		// Avisa que está desactualizado y que las capas no se aplicaron
		// (spec capas, "Contenedor con la imagen anterior").
		if len(res2.Warnings) != 2 || !strings.Contains(res2.Warnings[0], "desactualizado") ||
			!strings.Contains(res2.Warnings[1], "capas de mise no se aplicaron") ||
			!strings.Contains(res2.Warnings[1], "yoby open api-fix --recreate") {
			t.Errorf("esperaba los avisos de desactualizado y de las capas sugiriendo --recreate, obtuvo: %v", res2.Warnings)
		}
		if res2.Container.ID != "cid-existing" {
			t.Errorf("debía usar el mismo contenedor, obtuvo %q", res2.Container.ID)
		}
	})

	t.Run("resultado en JSON incluye todos los campos de la spec", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}

		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerFindContainers = findSequence(fx.wsDir,
			[]local.ContainerInfo{projectContainer("cid-json-1", false, "")},
			[]local.ContainerInfo{projectContainer("cid-json-1", true, "healthy")},
		)

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt falló: %v", err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"workspace", "target", "window", "container", "cloned_repositories", "terminal", "warnings"} {
			if _, ok := doc[key]; !ok {
				t.Errorf("falta el campo %q en el JSON: %s", key, string(raw))
			}
		}
		for key := range doc {
			if strings.Contains(key, "runtime") {
				t.Errorf("el JSON no debe incluir datos de runtime (%q): %s", key, string(raw))
			}
		}
		if res.Container.State != "started" {
			t.Errorf("Container.State = %q, esperaba started", res.Container.State)
		}
	})

	t.Run("--here no busca terminal gráfica ni planifica TerminalLaunchStep", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}

		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.detectTerminals = func() local.InstalledTerminals {
			t.Fatal("--here no debe buscar ninguna terminal gráfica")
			return local.InstalledTerminals{}
		}

		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps)
		if err != nil {
			t.Fatalf("openAt --here falló: %v", err)
		}
		if len(hostApp.plans) != 1 || len(hostApp.plans[0].Steps) != 1 {
			t.Fatalf("plan del host inesperado: %#v", hostApp.plans)
		}
		if st, ok := hostApp.plans[0].Steps[0].(plan.AttachStep); !ok || st.Container != "cid-new" {
			t.Errorf("esperaba AttachStep con el contenedor listo, obtuvo %#v", hostApp.plans[0].Steps[0])
		}
	})
}

func TestOpenErrorMappings(t *testing.T) {
	t.Run("avisos del plan del target", func(t *testing.T) {
		t.Run("CleanupError pasa a Warnings sin fallar open", func(t *testing.T) {
			fx := setupOpenFixture(t, "", "", "")
			if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(fx.rootDir, 0o700); err != nil {
				t.Fatal(err)
			}
			targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
				if !hasStep(p, plan.KindComposeUp) {
					return nil // el plan de las capas
				}
				return &local.CleanupError{Failures: []local.RollbackFailure{{Path: "/tmp/ssh-cfg", Err: errors.New("EACCES")}}}
			}}
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, targetApp, hostApp)

			res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			if err != nil {
				t.Fatalf("CleanupError no debe hacer fallar open: %v", err)
			}
			if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "/tmp/ssh-cfg") {
				t.Errorf("esperaba CleanupError en Warnings, obtuvo: %v", res.Warnings)
			}
		})
	})
}

func TestOpenComposeEngineChecks(t *testing.T) {
	t.Run("Docker antes que compose: sin Docker no se consulta el plugin", func(t *testing.T) {
		fx := readyFixture(t)
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerCheck = func(ctx context.Context) error { return local.ErrDockerUnavailable }
		deps.dockerCheckCompose = func(ctx context.Context) error {
			t.Fatal("no debe comprobar compose si Docker no responde")
			return nil
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "docker.unavailable" {
			t.Fatalf("esperaba docker.unavailable, obtuvo %#v", err)
		}
	})

	t.Run("Docker sin el plugin de compose: falla antes de la imagen y sin crear nada", func(t *testing.T) {
		// Proyecto sin repositorios, para no exigir llaves; la raíz no debe crearse.
		fx := setupOpenFixture(t, "", "id = \"api\"\nidentities = [\"cliente\"]\n", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerCheckCompose = func(ctx context.Context) error {
			return fmt.Errorf("%w: docker: 'compose' is not a docker command", local.ErrDockerComposeUnavailable)
		}
		deps.dockerInspectImage = func(ctx context.Context, imageRef string) (string, error) {
			t.Fatal("no debe comprobar la imagen si falta compose")
			return "", nil
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "docker.compose_unavailable" || cmdErr.Category != CategoryGeneral {
			t.Fatalf("esperaba docker.compose_unavailable, obtuvo %#v", err)
		}
		if n := strings.Count(cmdErr.Message, "no está disponible"); n != 1 || !strings.Contains(cmdErr.Message, "'compose' is not a docker command") {
			t.Errorf("el mensaje debe decir una sola vez que falta el plugin y llevar el detalle de Docker; obtuvo %q", cmdErr.Message)
		}
		if len(applier.plans) != 0 {
			t.Errorf("no debía aplicar ningún plan")
		}
		if _, statErr := os.Stat(fx.rootDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("no debía crear %s", fx.rootDir)
		}
	})

	t.Run("cancelación al comprobar compose: docker.error, no compose_unavailable", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "id = \"api\"\nidentities = [\"cliente\"]\n", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerCheckCompose = func(ctx context.Context) error {
			return fmt.Errorf("docker compose version: %w", context.Canceled)
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "docker.error" {
			t.Fatalf("esperaba docker.error, obtuvo %#v", err)
		}
		if !errors.Is(err, context.Canceled) || strings.Contains(cmdErr.Message, "no está disponible") {
			t.Errorf("debe conservar la cancelación sin hablar del plugin; obtuvo %q", cmdErr.Message)
		}
		if len(applier.plans) != 0 {
			t.Errorf("no debía aplicar ningún plan")
		}
	})

	t.Run("imagen ausente: experience.image_missing sin leer el contrato", func(t *testing.T) {
		fx := readyFixture(t)
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerInspectImage = func(ctx context.Context, imageRef string) (string, error) {
			return "", local.ErrDockerImageMissing
		}
		deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
			t.Fatal("el contrato se comprueba después de la imagen")
			return local.ImageInfo{}, nil
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "experience.image_missing" {
			t.Fatalf("esperaba experience.image_missing, obtuvo %#v", err)
		}
	})

	// Un fallo de lectura del almacén o la negativa de un plugin al leer el ID o
	// las etiquetas no es una imagen ausente: docker.error con el detalle, sin
	// sugerir construirla y sin aplicar ningún plan.
	for _, failing := range []string{"ID", "etiquetas"} {
		t.Run("fallo genérico al leer "+failing+" de la imagen: docker.error sin aplicar planes", func(t *testing.T) {
			fx := readyFixture(t)
			applier := &openRecordingApplier{}
			deps := makeTestDeps(fx, applier, applier)
			cause := errors.New("docker image inspect localhost/yoby/experience:dev: exit status 1: Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected")
			if failing == "ID" {
				deps.dockerInspectImage = func(ctx context.Context, imageRef string) (string, error) {
					return "", cause
				}
			} else {
				deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
					return local.ImageInfo{}, cause
				}
			}
			deps.dockerFindContainers = func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
				return nil, nil
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Code != "docker.error" || !strings.Contains(cmdErr.Message, "authorization denied by plugin") {
				t.Fatalf("esperaba docker.error con el detalle de Docker, obtuvo %#v", err)
			}
			if len(applier.plans) != 0 {
				t.Errorf("no debía aplicar ningún plan; aplicó %d", len(applier.plans))
			}
		})
	}

	for name, labels := range map[string]map[string]string{
		"imagen sin la versión del contrato":           {},
		"imagen con otra versión del contrato":         {experience.ContractLabel: "99"},
		"contrato actual sin la lista de herramientas": {experience.ContractLabel: experience.ContractVersion, experience.DotfilesLabel: ""},
		"contrato actual con la lista de herramientas incompleta": {
			experience.ContractLabel: experience.ContractVersion,
			experience.ToolsLabel:    "git,mise",
			experience.DotfilesLabel: "",
		},
		"contrato actual sin la etiqueta de dotfiles": {
			experience.ContractLabel: experience.ContractVersion,
			experience.ToolsLabel:    "git,mise,zellij",
		},
	} {
		t.Run(name+": experience.image_incompatible sin tocar contenedores", func(t *testing.T) {
			fx := readyFixture(t)
			applier := &openRecordingApplier{}
			deps := makeTestDeps(fx, applier, applier)
			deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
				return local.ImageInfo{Labels: labels}, nil
			}
			deps.dockerFindContainers = func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
				return nil, nil
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps)
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Code != "experience.image_incompatible" || !strings.Contains(cmdErr.Message, "experience/build.sh") {
				t.Fatalf("esperaba experience.image_incompatible sugiriendo experience/build.sh, obtuvo %#v", err)
			}
			if len(applier.plans) != 0 {
				t.Errorf("no debía aplicar ningún plan")
			}
		})
	}

	t.Run("recrear y conectarse: --here --recreate usa el contenedor nuevo", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.dockerFindContainers = findSequence(fx.wsDir,
			[]local.ContainerInfo{projectContainer("cid-old", true, "healthy")},
			[]local.ContainerInfo{projectContainer("cid-new2", true, "healthy")},
		)

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true, Recreate: true}, deps)
		if err != nil {
			t.Fatalf("openAt --here --recreate falló: %v", err)
		}
		publish := planWith(t, targetApp.plans, plan.KindComposeUp)
		up := publish.Steps[len(publish.Steps)-1].(plan.ComposeUpStep)
		if !up.Recreate || up.Project != testProject {
			t.Errorf("ComposeUpStep = %+v, esperaba Recreate en %s", up, testProject)
		}
		want := []plan.Step{plan.AttachStep{Container: "cid-new2", User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix"}}
		if len(hostApp.plans) != 1 || !reflect.DeepEqual(hostApp.plans[0].Steps, want) {
			t.Fatalf("plan del host = %#v, esperaba %#v", hostApp.plans, want)
		}
		if res.Container.ID != "cid-new2" {
			t.Errorf("el resultado debe llevar el contenedor nuevo, obtuvo %q", res.Container.ID)
		}
	})

	for name, tc := range map[string]struct {
		find     func(string) func(context.Context, map[string]string) ([]local.ContainerInfo, error)
		recreate bool
	}{
		"ningún contenedor listo": {find: func(dir string) func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return findSequence(dir, nil, []local.ContainerInfo{projectContainer("cid-start", true, "starting")})
		}},
		"falla la observación": {find: func(string) func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			calls := 0
			return func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
				calls++
				if calls == 1 {
					return nil, nil
				}
				return nil, errors.New("docker inspect: boom")
			}
		}},
		// Con --recreate nunca se vuelve al contenedor anterior, aunque estuviera
		// sano y el nuevo siga arrancando.
		"con --recreate, solo el nuevo y arrancando": {
			find: func(dir string) func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
				return findSequence(dir, []local.ContainerInfo{projectContainer("cid-old", true, "healthy")}, []local.ContainerInfo{projectContainer("cid-new", true, "starting")})
			},
			recreate: true,
		},
	} {
		t.Run("después de levantarlo, "+name+": docker.error sin conectarse", func(t *testing.T) {
			fx := readyFixture(t)
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
			deps.dockerFindContainers = tc.find(fx.wsDir)
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true, Recreate: tc.recreate}, deps)
			if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "docker.error" {
				t.Fatalf("esperaba docker.error, obtuvo %#v", err)
			}
			if len(hostApp.plans) != 0 {
				t.Errorf("no debía conectarse sin un contenedor listo")
			}
		})
	}

	t.Run("Docker deja de responder durante el plan: docker.unavailable con la limpieza", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			return &local.RollbackError{
				Cause: &local.StepError{
					Index: len(p.Steps) - 1,
					Step:  p.Steps[len(p.Steps)-1],
					Err:   fmt.Errorf("%w: failed to connect to the docker API at unix:///var/run/docker.sock", local.ErrDockerUnavailable),
				},
				Failures: []local.RollbackFailure{{Path: "/w/.yoby/agent.sock", Err: errors.New("device or resource busy")}},
			}
		}}
		deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "docker.unavailable" {
			t.Fatalf("esperaba docker.unavailable, obtuvo %#v", err)
		}
		for _, want := range []string{"failed to connect to the docker API", "device or resource busy"} {
			if !strings.Contains(cmdErr.Message, want) {
				t.Errorf("el mensaje debe llevar %q; obtuvo %q", want, cmdErr.Message)
			}
		}
	})

	t.Run("Docker deja de responder al observar después de levantarlo: docker.unavailable sin conectarse", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		calls := 0
		deps.dockerFindContainers = func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
			calls++
			if calls == 1 {
				return nil, nil
			}
			return nil, fmt.Errorf("%w: failed to connect to the docker API", local.ErrDockerUnavailable)
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "docker.unavailable" {
			t.Fatalf("esperaba docker.unavailable, obtuvo %#v", err)
		}
		if len(hostApp.plans) != 0 {
			t.Errorf("no debía conectarse")
		}
	})

	t.Run("si además falla la limpieza, el error lleva la causa y el fallo de limpieza", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			return &local.RollbackError{
				Cause: &local.StepError{
					Index: len(p.Steps) - 1,
					Step:  p.Steps[len(p.Steps)-1],
					Err:   errors.New("dependency failed to start: container is unhealthy"),
				},
				Failures: []local.RollbackFailure{{Path: "/w/.yoby/agent.sock", Err: errors.New("device or resource busy")}},
			}
		}}
		deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.open_failed" {
			t.Fatalf("esperaba workspace.open_failed, obtuvo %#v", err)
		}
		for _, want := range []string{"container is unhealthy", "/w/.yoby/agent.sock", "device or resource busy"} {
			if !strings.Contains(cmdErr.Message, want) {
				t.Errorf("el mensaje debe llevar %q; obtuvo %q", want, cmdErr.Message)
			}
		}
	})

	t.Run("contenedor reemplazado por fuera de yoby entre las dos observaciones: created", func(t *testing.T) {
		fx := readyFixture(t)
		deps := makeTestDeps(fx, &openRecordingApplier{}, &openRecordingApplier{})
		deps.dockerFindContainers = findSequence(fx.wsDir,
			[]local.ContainerInfo{projectContainer("cid-before", true, "healthy")},
			[]local.ContainerInfo{projectContainer("cid-other", true, "healthy")},
		)
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if res.Container.ID != "cid-other" || res.Container.State != "created" {
			t.Errorf("Container = %+v, esperaba cid-other created", res.Container)
		}
	})
}

func TestAttachPreflightChecksAndNotRunning(t *testing.T) {
	t.Run("comprobaciones previas en orden: workspace, target, terminal, Docker, contenedor detenido", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)

		// 1. Workspace inexistente
		_, err := attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "nada"}, deps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "workspace.not_found" {
			t.Fatalf("esperaba workspace.not_found, obtuvo %#v", err)
		}

		// 2. Target remoto con el servidor apagado
		stubRemoteDialDown(t)
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-remoto"}, deps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "target.ssh_failed" {
			t.Fatalf("esperaba target.ssh_failed, obtuvo %#v", err)
		}

		// 3. Sin terminal interactiva (antes que Docker)
		noTTYDeps := deps
		noTTYDeps.hasInteractiveTTY = func() bool { return false }
		noTTYDeps.dockerCheck = func(ctx context.Context) error {
			t.Fatal("Docker no debe consultarse si no hay terminal interactiva")
			return nil
		}
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, noTTYDeps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "terminal.required" {
			t.Fatalf("esperaba terminal.required, obtuvo %#v", err)
		}

		// 4. Docker no disponible
		noDockerDeps := deps
		noDockerDeps.dockerCheck = func(ctx context.Context) error { return local.ErrDockerUnavailable }
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, noDockerDeps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "docker.unavailable" {
			t.Fatalf("esperaba docker.unavailable, obtuvo %#v", err)
		}

		// 5. Contenedor detenido -> workspace.not_running sugiriendo yoby open
		stoppedDeps := deps
		stoppedDeps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{projectContainer("cid-1", false, "")})
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, stoppedDeps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "workspace.not_running" || !strings.Contains(cmdErr.Message, "yoby open api-fix") {
			t.Fatalf("esperaba workspace.not_running sugiriendo yoby open api-fix, obtuvo %#v", err)
		}
	})

	t.Run("contenedor arrancando, sin healthcheck o detenido da workspace.not_running sin ejecutar nada", func(t *testing.T) {
		for name, containers := range map[string][]local.ContainerInfo{
			"arrancando":        {projectContainer("cid-start", true, "starting")},
			"sin healthcheck":   {projectContainer("cid-nohc", true, "")},
			"detenido y sano":   {projectContainer("cid-stop", false, "healthy")},
			"ningún contenedor": nil,
		} {
			t.Run(name, func(t *testing.T) {
				fx := setupOpenFixture(t, "", "", "")
				hostApp := &openRecordingApplier{}
				deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
				deps.dockerFindContainers = findSequence(fx.wsDir, containers)

				_, err := attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
				cmdErr, ok := AsError(err)
				if !ok || cmdErr.Code != "workspace.not_running" || !strings.Contains(cmdErr.Message, "yoby open api-fix") {
					t.Fatalf("esperaba workspace.not_running sugiriendo yoby open api-fix, obtuvo %#v", err)
				}
				if len(hostApp.plans) != 0 {
					t.Errorf("no debía ejecutar nada en el contenedor")
				}
			})
		}
	})

	t.Run("contenedor listo: un solo AttachStep, sin configuración generada", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{
			projectContainer("cid-start", true, "starting"),
			projectContainer("cid-ready", true, "healthy"),
		})

		if _, err := attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("attachAt falló: %v", err)
		}
		want := []plan.Step{plan.AttachStep{Container: "cid-ready", User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix"}}
		if len(hostApp.plans) != 1 || !reflect.DeepEqual(hostApp.plans[0].Steps, want) {
			t.Fatalf("plan de attach = %#v, esperaba %#v", hostApp.plans, want)
		}
	})
}

func TestAcquireWorkspaceLockFallbackValidation(t *testing.T) {
	uid := os.Getuid()

	t.Run("rechaza enlace simbólico en <TempDir>/yoby-<uid> sin modificar nada", func(t *testing.T) {
		tmp := t.TempDir()
		realTarget := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("TMPDIR", tmp)

		baseDir := filepath.Join(tmp, "yoby-"+strconv.Itoa(uid))
		if err := os.Symlink(realTarget, baseDir); err != nil {
			t.Fatal(err)
		}

		_, err := acquireWorkspaceLock(filepath.Join(tmp, "yoby-"+strconv.Itoa(uid)), testProject, uid)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.lock_failed" || cmdErr.Category != CategoryGeneral {
			t.Fatalf("error = %#v, esperaba workspace.lock_failed", err)
		}
		entries, readErr := os.ReadDir(realTarget)
		if readErr != nil || len(entries) != 0 {
			t.Errorf("no debía crear nada dentro del destino del enlace simbólico: err=%v entries=%v", readErr, entries)
		}
	})

	t.Run("rechaza permisos abiertos en <TempDir>/yoby-<uid> sin modificarlos", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("TMPDIR", tmp)

		baseDir := filepath.Join(tmp, "yoby-"+strconv.Itoa(uid))
		if err := os.Mkdir(baseDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(baseDir, 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := acquireWorkspaceLock(filepath.Join(tmp, "yoby-"+strconv.Itoa(uid)), testProject, uid)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.lock_failed" || cmdErr.Category != CategoryGeneral {
			t.Fatalf("error = %#v, esperaba workspace.lock_failed", err)
		}
		info, statErr := os.Lstat(baseDir)
		if statErr != nil || info.Mode().Perm() != 0o755 {
			t.Errorf("no debía modificar los permisos de %s: err=%v perm=%04o", baseDir, statErr, info.Mode().Perm())
		}
		if _, statErr := os.Stat(filepath.Join(baseDir, "locks")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("no debía crear locks/ dentro de un directorio con permisos abiertos")
		}
	})

	t.Run("rechaza dueño distinto en <TempDir>/yoby-<uid>", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("TMPDIR", tmp)

		otherUID := uid + 1
		baseDir := filepath.Join(tmp, "yoby-"+strconv.Itoa(otherUID))
		if err := os.Mkdir(baseDir, 0o700); err != nil {
			t.Fatal(err)
		}

		_, err := acquireWorkspaceLock(baseDir, testProject, otherUID)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.lock_failed" {
			t.Fatalf("error = %#v, esperaba workspace.lock_failed por dueño distinto", err)
		}
	})

	t.Run("crea y reutiliza <TempDir>/yoby-<uid> con permisos 0700 cuando es válido", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("TMPDIR", tmp)

		f, err := acquireWorkspaceLock(filepath.Join(tmp, "yoby-"+strconv.Itoa(uid)), testProject, uid)
		if err != nil {
			t.Fatalf("acquireWorkspaceLock falló: %v", err)
		}
		_ = f.Close()

		info, err := os.Lstat(filepath.Join(tmp, "yoby-"+strconv.Itoa(uid)))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatalf("directorio de respaldo inválido: err=%v info=%v", err, info)
		}
	})
}

func hasStep(p plan.Plan, kind plan.StepKind) bool {
	for _, s := range p.Steps {
		if s.Kind() == kind {
			return true
		}
	}
	return false
}

// writeCatalog escribe archivos extra en el catálogo de la fixture.
func writeCatalog(t *testing.T, fx openFixture, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(fx.catalogDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	lockJQ = "[[tools.jq]]\nversion = \"1.7.1\"\n"
	lockFD = "[[tools.fd]]\nversion = \"10.2.0\"\n"
)

// Comprobaciones de las capas de mise antes de modificar nada (spec capas,
// "Perfil sin herramientas de la experiencia" y "Lockfile al día").
func TestOpenMiseLayerChecks(t *testing.T) {
	// persistLabels es una experiencia que prepara las cuatro bases persistibles.
	persistLabels := func(dotfiles string) map[string]string {
		return map[string]string{
			experience.ContractLabel:     experience.ContractVersion,
			experience.ToolsLabel:        "git,mise,zellij",
			experience.DotfilesLabel:     dotfiles,
			experience.PersistBasesLabel: "~/.config,~/.local/share,~/.local/state,~/.cache",
		}
	}
	cases := []struct {
		name     string
		files    map[string]string
		labels   map[string]string
		code     string
		contains []string
	}{
		{
			name:     "Experiencia anterior a las carpetas persistentes: profile.persist_unsupported",
			files:    map[string]string{"profile/yoby.toml": "[persist]\n\"~/.local/state/nvim\" = \"workspace\"\n"},
			code:     "profile.persist_unsupported",
			contains: []string{"profile/yoby.toml", "~/.local/state/nvim", "`yoby experience upgrade api-fix`"},
		},
		{
			name:     "Carpeta con defaults de la experiencia: profile.persist_conflict",
			files:    map[string]string{"profile/yoby.toml": "[persist]\n\"~/.config/lazygit\" = \"workspace\"\n"},
			labels:   persistLabels("~/.config/lazygit/config.yml"),
			code:     "profile.persist_conflict",
			contains: []string{"~/.config/lazygit", "~/.config/lazygit/config.yml"},
		},
		{
			name:     "Carpeta igual a un archivo con defaults: profile.persist_conflict",
			files:    map[string]string{"profile/yoby.toml": "[persist]\n\"~/.config/starship.toml\" = \"user\"\n"},
			labels:   persistLabels("~/.config/lazygit/config.yml,~/.config/starship.toml"),
			code:     "profile.persist_conflict",
			contains: []string{"~/.config/starship.toml"},
		},
		{
			name: "carpeta sin soporte y con defaults: primero profile.persist_unsupported",
			files: map[string]string{
				"profile/yoby.toml": "[persist]\n\"~/.config/lazygit\" = \"workspace\"\n",
			},
			code:     "profile.persist_unsupported",
			contains: []string{"~/.config/lazygit"},
		},
		{
			name: "dotfile en conflicto y carpeta sin soporte: primero profile.dotfile_conflict",
			files: map[string]string{
				"profile/config.toml": "[dotfiles]\n\"~/.config/lazygit/config.yml\" = \"lazygit.yml\"\n",
				"profile/yoby.toml":   "[persist]\n\"~/.cache/nvim\" = \"user\"\n",
			},
			code:     "profile.dotfile_conflict",
			contains: []string{"lazygit"},
		},
		{
			name: "carpeta sin soporte y proyecto sin lockfile: primero profile.persist_unsupported",
			files: map[string]string{
				"profile/yoby.toml":      "[persist]\n\"~/.cache/nvim\" = \"user\"\n",
				"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			},
			code:     "profile.persist_unsupported",
			contains: []string{"~/.cache/nvim"},
		},
		{
			name: "perfil que redeclara zellij, sin su lockfile: profile.experience_tool",
			files: map[string]string{
				"profile/config.toml": "[tools]\n\"aqua:zellij-org/zellij\" = \"0.40.0\"\n",
			},
			code:     "profile.experience_tool",
			contains: []string{"zellij", "profile/config.toml", "; quítala del perfil"},
		},
		{
			name: "perfil que redeclara dos herramientas de la experiencia: el mensaje va en plural",
			files: map[string]string{
				"profile/config.toml": "[tools]\ngit = \"2.47.0\"\nzellij = \"0.40.0\"\n",
			},
			code:     "profile.experience_tool",
			contains: []string{"git, zellij", "; quítalas del perfil"},
		},
		{
			name: "Perfil que reemplaza la configuración de lazygit: profile.dotfile_conflict",
			files: map[string]string{
				"profile/config.toml": "[dotfiles.\"~/.config/lazygit/config.yml\"]\nsource = \"lazygit.yml\"\n",
			},
			code:     "profile.dotfile_conflict",
			contains: []string{"profile/config.toml", "~/.config/lazygit/config.yml", `"<archivo>/<id>" = { source = …, merge = true }`},
		},
		{
			name: "herramienta de la experiencia y dotfile en conflicto: primero profile.experience_tool",
			files: map[string]string{
				"profile/config.toml": "[tools]\nzellij = \"0.40.0\"\n[dotfiles]\n\"~/.config/lazygit/config.yml\" = \"lazygit.yml\"\n",
			},
			code:     "profile.experience_tool",
			contains: []string{"zellij"},
		},
		{
			name: "dotfile en conflicto y proyecto sin lockfile: primero profile.dotfile_conflict",
			files: map[string]string{
				"profile/config.toml":    "[dotfiles]\n\"/home/yoby/.config/lazygit/config.yml\" = { mode = \"absent\" }\n",
				"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			},
			code:     "profile.dotfile_conflict",
			contains: []string{"lazygit"},
		},
		{
			name:     "proyecto sin lockfile",
			files:    map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"},
			code:     "mise.lock_missing",
			contains: []string{"projects/api/mise.lock", "jq", "yoby project lock api"},
		},
		{
			name: "herramienta agregada sin actualizar el lockfile",
			files: map[string]string{
				"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\nyq = \"4.44.3\"\n",
				"projects/api/mise.lock": lockJQ,
			},
			code:     "mise.lock_missing",
			contains: []string{"yq", "yoby project lock api"},
		},
		{
			name:     "perfil sin lockfile",
			files:    map[string]string{"profile/config.toml": "[tools]\nfd = \"10.2.0\"\n"},
			code:     "mise.lock_missing",
			contains: []string{"profile/mise.lock", "fd", "yoby profile lock"},
		},
		{
			name: "proyecto y perfil sin lockfile: los dos en el mensaje",
			files: map[string]string{
				"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
				"profile/config.toml":    "[tools]\nfd = \"10.2.0\"\n",
			},
			code:     "mise.lock_missing",
			contains: []string{"yoby project lock api", "yoby profile lock"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := readyFixture(t)
			writeCatalog(t, fx, c.files)
			applier := &openRecordingApplier{}
			deps := makeTestDeps(fx, applier, applier)
			if c.labels != nil {
				deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
					return local.ImageInfo{Labels: c.labels}, nil
				}
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Code != c.code || cmdErr.Category != CategoryGeneral {
				t.Fatalf("error = %#v, esperaba %s", err, c.code)
			}
			for _, want := range c.contains {
				if !strings.Contains(cmdErr.Message, want) {
					t.Errorf("el mensaje %q debe incluir %q", cmdErr.Message, want)
				}
			}
			if len(applier.plans) != 0 {
				t.Error("no debía aplicar ningún plan")
			}
			for _, dir := range []string{filepath.Join(fx.rootDir, "user"), filepath.Join(fx.wsDir, "mise"), filepath.Join(fx.wsDir, "home")} {
				if _, statErr := os.Stat(dir); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("no debía crear %s", dir)
				}
			}
		})
	}

	// Spec workspaces, «Prefijo que no es la misma carpeta».
	t.Run("Prefijo que no es la misma carpeta", func(t *testing.T) {
		fx := readyFixture(t)
		writeCatalog(t, fx, map[string]string{"profile/yoby.toml": "[persist]\n\"~/.config/lazy\" = \"user\"\n"})
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: persistLabels("~/.config/lazygit/config.yml")}, nil
		}
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("~/.config/lazy no contiene ~/.config/lazygit/config.yml: %v", err)
		}
	})
}

// Spec workspaces, «Sugerencia en un target remoto».
func TestOpenRemotePersistUnsupportedSuggestsTarget(t *testing.T) {
	e := newRemoteOpenEnv(t, "", "")
	writeCatalog(t, e.fx, map[string]string{"profile/yoby.toml": "[persist]\n\"~/.local/share/nvim\" = \"user\"\n"})
	if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	before := rootTree(t, e.rootDir)
	_, err := e.open(t, OpenOptions{})
	cmdErr, ok := AsError(err)
	if !ok || cmdErr.Code != "profile.persist_unsupported" {
		t.Fatalf("error = %#v, esperaba profile.persist_unsupported", err)
	}
	if !strings.Contains(cmdErr.Message, "`yoby experience upgrade api-fix --target remoto`") {
		t.Errorf("la sugerencia debía repetir el target: %q", cmdErr.Message)
	}
	if after := rootTree(t, e.rootDir); !slices.Equal(before, after) {
		t.Errorf("no debía modificar el target:\nantes %v\ndespués %v", before, after)
	}
}

// Dos aperturas de workspaces distintos comparten user/profile/: mientras
// otra tiene el candado del perfil (y puede tener a medias una escritura
// atómica, con su temporal en la carpeta), open no observa ni modifica nada
// ahí. Al soltarlo, observa lo que dejó la otra.
func TestOpenProfileSyncWaitsForProfileLock(t *testing.T) {
	fx := readyFixture(t)
	writeCatalog(t, fx, map[string]string{"profile/bashrc": "# perfil\n"})
	deps0UID := makeTestDeps(fx, nil, nil).ownerUID
	profileDir := filepath.Join(fx.rootDir, "user", "profile")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// La otra apertura: toma el candado y deja el temporal de su escritura.
	other, err := acquireSharedLock(context.Background(), makeTestDeps(fx, nil, nil).workspaceLockBase, fx.rootDir, profileLockName, deps0UID)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tmp := filepath.Join(profileDir, ".yoby-atomic-123.tmp")
	if err := os.WriteFile(tmp, []byte("# perfil\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	applied := make(chan plan.Plan, 8)
	targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		applied <- p
		return nil
	}}
	deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
	done := make(chan error, 1)
	go func() {
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		done <- err
	}()

	select {
	case p := <-applied:
		t.Fatalf("con el candado del perfil tomado por otra apertura no debía aplicar nada: %#v", p.Steps)
	case err := <-done:
		t.Fatalf("open terminó sin esperar el candado del perfil: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	// La otra apertura termina su rename y suelta el candado.
	if err := os.Rename(tmp, filepath.Join(profileDir, "bashrc")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("openAt: %v", err)
	}
	profilePlan := <-applied
	for _, st := range profilePlan.Steps {
		switch st := st.(type) {
		case plan.RemoveStep:
			t.Errorf("no debía borrar nada de lo que dejó la otra apertura: %s", st.Path)
		case plan.WriteBytesStep:
			t.Errorf("bashrc ya estaba al día; no debía escribirse: %s", st.Path)
		}
	}
}

// Capas aplicadas con el contenedor listo, antes de conectar la terminal.
func storeTestExperience(t *testing.T, fx openFixture, id, digest string) {
	t.Helper()
	image, err := experience.ParseIdentity(id, digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(experienceRecordPath(fx.wsDir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorkspaceExperience(context.Background(), local.NewExecutor(), fx.wsDir, (experience.Record{}).Upgrade(image)); err != nil {
		t.Fatal(err)
	}
}

func TestOpenExcludesTheSameComposeProjectAcrossTargets(t *testing.T) {
	first := readyFixture(t)
	plans := &openRecordingApplier{}
	firstDeps := makeTestDeps(first, plans, plans)
	lock, err := acquireWorkspaceLock(firstDeps.workspaceLockBase, testProject, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	second := readyFixture(t)
	t.Setenv("TMPDIR", t.TempDir())
	writeCatalog(t, second, map[string]string{
		"targets/otra.toml":       "id = \"otra\"\nroot = \"" + second.rootDir + "\"\n",
		"workspaces/api-fix.toml": "id = \"api-fix\"\nproject = \"api\"\ntarget = \"otra\"\nidentity = \"cliente\"\n",
	})
	if err := os.WriteFile(second.localFile, []byte("this_target = \"otra\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := makeTestDeps(second, plans, plans)
	deps.workspaceLockBase = firstDeps.workspaceLockBase
	deps.dockerCheck = func(context.Context) error {
		t.Fatal("open consultó Docker con el candado tomado por otra raíz")
		return nil
	}
	_, err = openAt(context.Background(), second.catalogDir, second.localFile, OpenOptions{Workspace: "api-fix"}, deps)
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if len(plans.plans) != 0 {
		t.Fatalf("se aplicaron planes con el workspace ocupado: %+v", plans.plans)
	}
}

func TestOpenAndAttachRejectForeignContainers(t *testing.T) {
	for _, tc := range []struct {
		name           string
		catalogProject string
		registered     bool
		recreate       bool
	}{
		{"mismo proyecto sin registro", "api", false, false},
		{"otro proyecto sin registro con recreate", "web", false, true},
		{"otro proyecto con registro", "web", true, false},
		{"mismo proyecto con registro y recreate", "api", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := readyFixture(t)
			if tc.registered {
				storeTestExperience(t, fx, testExperienceID, "")
			}
			recordPath := experienceRecordPath(fx.wsDir)
			before, _ := os.ReadFile(recordPath)
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			foreign := projectContainer("cid-ajeno", true, "healthy")
			foreign.Labels[workspace.LabelProject] = tc.catalogProject
			foreign.Mounts = []local.ContainerMount{{Type: "bind", Source: t.TempDir(), Destination: workspace.ContainerRepositoriesDir}}
			deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{foreign})
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: tc.recreate}, deps)
			requireCode(t, err, "workspace.foreign_container", CategoryGeneral)
			_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
			requireCode(t, err, "workspace.foreign_container", CategoryGeneral)
			if len(app.plans) != 0 {
				t.Fatalf("se aplicaron planes contra un contenedor ajeno: %+v", app.plans)
			}
			after, err := os.ReadFile(recordPath)
			if (tc.registered && (err != nil || string(before) != string(after))) ||
				(!tc.registered && !errors.Is(err, os.ErrNotExist)) {
				t.Fatalf("el registro del workspace cambió: %q, %v", after, err)
			}
		})
	}
}

// legacyMountsContainer es un contenedor propio con los montajes de antes del
// ADR-0022: la carpeta del agente SSH dentro de la del perfil, que se monta con
// escritura.
func legacyMountsContainer(fx openFixture, id string, running bool) local.ContainerInfo {
	health := ""
	if running {
		health = "healthy"
	}
	c := projectContainer(id, running, health)
	identityDir := filepath.Join(fx.rootDir, "user", "identities", "cliente")
	c.Mounts = []local.ContainerMount{
		{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
		{Type: "bind", Source: filepath.Join(identityDir, "agent"), Destination: "/run/yoby/agent", RW: true},
		{Type: "bind", Source: identityDir, Destination: "/persistent/identities/cliente", RW: true},
	}
	return c
}

func TestOpenRejectsUnsafeMounts(t *testing.T) {
	for _, running := range []bool{true, false} {
		t.Run(fmt.Sprintf("en marcha %v", running), func(t *testing.T) {
			fx := readyFixture(t)
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{legacyMountsContainer(fx, "cid-viejo", running)})
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr := requireCode(t, err, "workspace.unsafe_mounts", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") || !strings.Contains(cmdErr.Message, "/run/yoby/agent") {
				t.Errorf("el mensaje %q debe nombrar el montaje y sugerir yoby open api-fix --recreate", cmdErr.Message)
			}
			if len(app.plans) != 0 {
				t.Fatalf("se aplicaron planes con montajes anidados: %+v", app.plans)
			}
			if _, err := os.Stat(experienceRecordPath(fx.wsDir)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("no debía registrar la experiencia: %v", err)
			}

			// --recreate lo reemplaza con compose up --force-recreate.
			app = &openRecordingApplier{}
			deps = makeTestDeps(fx, app, app)
			deps.dockerFindContainers = findSequence(fx.wsDir,
				[]local.ContainerInfo{legacyMountsContainer(fx, "cid-viejo", running)},
				[]local.ContainerInfo{projectContainer("cid-nuevo", true, "healthy")},
			)
			res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps)
			if err != nil {
				t.Fatalf("open --recreate: %v", err)
			}
			var ups []plan.ComposeUpStep
			for _, p := range app.plans {
				for _, s := range p.Steps {
					if up, ok := s.(plan.ComposeUpStep); ok {
						ups = append(ups, up)
					}
				}
			}
			if len(ups) != 1 || !ups[0].Recreate {
				t.Fatalf("compose up = %+v, esperaba uno con Recreate", ups)
			}
			if res.Container.ID != "cid-nuevo" {
				t.Errorf("el resultado debe llevar el contenedor nuevo, obtuvo %q", res.Container.ID)
			}
		})
	}
}

func TestOpenKeepsConfirmedExperienceAfterFailure(t *testing.T) {
	for _, failure := range []string{"compose", "capas", "contenedor ajeno"} {
		t.Run(failure, func(t *testing.T) {
			fx := readyFixture(t)
			own := projectContainer("cid-propio", true, "healthy")
			own.ImageRef = experience.LocalImageRef
			host := &openRecordingApplier{}
			executor := local.NewExecutor()
			first := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
				switch {
				case hasStep(p, plan.KindComposeUp):
					id, _ := catalog.ParseID("api-fix")
					record, err := readWorkspaceExperience(fx.wsDir, id)
					if err != nil || record.Current().ID() != testExperienceID || record.Current().Digest() != "" {
						t.Fatalf("registro antes de compose = %+v, %v", record, err)
					}
					if failure == "compose" {
						return errors.New("compose falló")
					}
					return nil
				case hasStep(p, plan.KindExec):
					if failure == "capas" {
						return errors.New("mise falló")
					}
					t.Fatal("se ejecutaron las capas con un contenedor ajeno")
					return nil
				default:
					return executor.Apply(ctx, p)
				}
			}}
			deps := makeTestDeps(fx, first, host)
			deps.publishedImage = "ghcr.io/yohanyflores/yoby-experience@" + testOtherExperienceID
			details := deps.dockerImageDetails
			deps.dockerImageDetails = func(ctx context.Context, ref string) (local.ImageInfo, error) {
				info, err := details(ctx, ref)
				info.RepoDigests = []string{"localhost/yoby/experience@" + testExperienceID}
				return info, err
			}
			observed := own
			if failure == "contenedor ajeno" {
				observed = projectContainer("cid-ajeno", true, "healthy")
				observed.Mounts = []local.ContainerMount{{Type: "bind", Source: t.TempDir(), Destination: workspace.ContainerRepositoriesDir}}
			}
			deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{own}, []local.ContainerInfo{observed})
			deps.dockerInspectImage = func(context.Context, string) (string, error) {
				t.Fatal("no se debe resolver el canal al adoptar un contenedor")
				return "", nil
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			if err == nil {
				t.Fatal("open debía fallar")
			}
			if failure == "contenedor ajeno" {
				requireCode(t, err, "workspace.foreign_container", CategoryGeneral)
			}
			if len(host.plans) != 0 {
				t.Fatal("open se conectó después del fallo")
			}
			retry := &openRecordingApplier{}
			deps.targetApplier = retry
			deps.dockerFindContainers = findSequence(fx.wsDir, nil, []local.ContainerInfo{own})
			if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps); err != nil {
				t.Fatal(err)
			}
			if !composeUses(retry.plans, testExperienceID) || len(pulledImages(retry.plans)) != 0 {
				t.Fatalf("el reintento no conservó el ID adoptado: %+v", retry.plans)
			}
		})
	}
}

func TestOpenStoredExperienceRecovery(t *testing.T) {
	const digest = "ghcr.io/yohanyflores/yoby-experience@" + testExperienceID
	for _, tc := range []struct {
		name      string
		digest    string
		wantError string
	}{
		{"la publicada se recupera", digest, ""},
		{"la local falta", "", "experience.image_missing"},
		{"el contrato debe ser compatible", digest, "experience.image_incompatible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := readyFixture(t)
			storeTestExperience(t, fx, testExperienceID, tc.digest)
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.publishedImage = digest
			details := deps.dockerImageDetails
			deps.dockerImageDetails = func(ctx context.Context, ref string) (local.ImageInfo, error) {
				if tc.wantError == "experience.image_incompatible" {
					return local.ImageInfo{Labels: map[string]string{experience.ContractLabel: "99"}}, nil
				}
				if len(pulledImages(app.plans)) == 0 {
					return local.ImageInfo{}, local.ErrDockerImageMissing
				}
				return details(ctx, ref)
			}
			deps.dockerInspectImage = func(ctx context.Context, ref string) (string, error) {
				if ref != digest {
					t.Fatalf("ref de recuperación = %q", ref)
				}
				return testExperienceID, nil
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			if tc.wantError != "" {
				cmdErr := requireCode(t, err, tc.wantError, CategoryGeneral)
				if !strings.Contains(cmdErr.Message, "yoby experience upgrade api-fix") || len(app.plans) != 0 {
					t.Fatalf("fallo de open = %v; planes = %+v", err, app.plans)
				}
				return
			}
			if err != nil || !slices.Equal(pulledImages(app.plans), []string{digest}) || !composeUses(app.plans, digest) {
				t.Fatalf("recuperación = %v, planes = %+v", err, app.plans)
			}
		})
	}
}

func TestOpenNoticesAnotherExperienceWithoutPullingIt(t *testing.T) {
	const oldDigest = "ghcr.io/yohanyflores/yoby-experience@" + testExperienceID
	const newDigest = "ghcr.io/yohanyflores/yoby-experience@" + testOtherExperienceID
	for _, tc := range []struct {
		name    string
		channel string
		localID string
		notice  bool
	}{
		{"pin nuevo sin consultar Docker por él", "", "", true},
		{"main disponible en Docker", "main", testOtherExperienceID, true},
		{"main ausente en Docker", "main", "", false},
		{"construcción local nueva", "local", testOtherExperienceID, true},
		{"misma construcción local", "local", testExperienceID, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := readyFixture(t)
			if tc.channel != "" {
				if err := os.WriteFile(fx.localFile, []byte("this_target = \"laptop\"\nexperience = \""+tc.channel+"\"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			storeTestExperience(t, fx, testExperienceID, oldDigest)
			app := &openRecordingApplier{}
			deps := makeTestDeps(fx, app, app)
			deps.publishedImage = newDigest
			deps.dockerInspectImage = func(_ context.Context, ref string) (string, error) {
				if tc.channel == "" || !strings.HasSuffix(ref, ":"+map[string]string{"local": "dev", "main": "main"}[tc.channel]) {
					t.Fatalf("consulta inesperada de imagen: %s", ref)
				}
				if tc.localID == "" {
					return "", local.ErrDockerImageMissing
				}
				return tc.localID, nil
			}
			result, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			if err != nil {
				t.Fatal(err)
			}
			found := slices.ContainsFunc(result.Warnings, func(w string) bool {
				return strings.Contains(w, "otra experiencia disponible") && strings.Contains(w, "experience upgrade api-fix")
			})
			if found != tc.notice || len(pulledImages(app.plans)) != 0 || !composeUses(app.plans, oldDigest) {
				t.Fatalf("avisos = %v, planes = %+v", result.Warnings, app.plans)
			}
			if !slices.ContainsFunc(app.plans, func(p plan.Plan) bool { return hasStep(p, plan.KindExec) }) {
				t.Fatal("faltaron las capas de la experiencia registrada")
			}
		})
	}
}

func TestOpenAppliesMiseLayers(t *testing.T) {
	t.Run("plan de las capas, aviso de perfil y proyecto y perfil sincronizado", func(t *testing.T) {
		fx := readyFixture(t)
		writeCatalog(t, fx, map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": lockJQ,
			"profile/config.toml":    "[tools]\njq = \"1.6\"\n",
			"profile/mise.lock":      "[[tools.jq]]\nversion = \"1.6\"\n",
			"profile/.gitkeep":       "",
			"profile/nvim/init.lua":  "-- init\n",
		})
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		var progress strings.Builder
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Progress: &progress}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if len(targetApp.plans) != 7 {
			t.Fatalf("se esperaban los planes del perfil, la estructura, el registro, el agente, la capa de los servicios, compose y las capas, hubo %d", len(targetApp.plans))
		}
		ready := workspace.Container{ID: "cid-new", ImageID: testExperienceID}
		wantLayers, _ := workspace.LayersPlan(ready, testExperienceID)
		if layers := targetApp.plans[len(targetApp.plans)-1]; !reflect.DeepEqual(layers, wantLayers) {
			t.Errorf("plan de las capas:\n got  %#v\n want %#v", layers, wantLayers)
		}
		if launches(hostApp.plans) != 1 {
			t.Error("después de las capas se conecta la terminal")
		}
		if !strings.Contains(progress.String(), "Aplicando las capas de mise…") {
			t.Errorf("progreso = %q", progress.String())
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "jq") || !strings.Contains(res.Warnings[0], "proyecto") {
			t.Errorf("se esperaba el aviso de perfil y proyecto que nombra jq: %v", res.Warnings)
		}

		// El perfil del catálogo, sin .gitkeep, se copia a user/profile/ en
		// un plan propio, antes del de open.
		profileDir := filepath.Join(fx.rootDir, "user", "profile")
		var written []string
		for _, s := range targetApp.plans[0].Steps {
			if w, ok := s.(plan.WriteBytesStep); ok && strings.HasPrefix(w.Path, profileDir+"/") {
				written = append(written, strings.TrimPrefix(w.Path, profileDir+"/"))
			}
		}
		if !reflect.DeepEqual(written, []string{"config.toml", "mise.lock", "nvim/init.lua"}) {
			t.Errorf("archivos del perfil escritos: %v", written)
		}
	})

	t.Run("contenedor con otra imagen: sin ejecutar mise, con el aviso", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		old := projectContainer("cid-old", true, "healthy")
		old.ImageID = testOtherExperienceID
		storeTestExperience(t, fx, testExperienceID, "")
		deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{old})
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		for _, p := range targetApp.plans {
			if hasStep(p, plan.KindExec) {
				t.Fatal("no debía ejecutar mise en un contenedor de otra imagen")
			}
		}
		if launches(hostApp.plans) != 1 {
			t.Error("debía conectar la terminal igual")
		}
		found := false
		for _, w := range res.Warnings {
			if strings.Contains(w, "capas de mise no se aplicaron") && strings.Contains(w, "yoby open api-fix --recreate") {
				found = true
			}
		}
		if !found {
			t.Errorf("falta el aviso de las capas: %v", res.Warnings)
		}
	})

	failures := []struct {
		name, code string
		index      int
		contains   []string
	}{
		{"falla la instalación: mise.install_failed", "mise.install_failed", workspace.LayersInstallStep,
			[]string{"jq@1.7.1 is not in the lockfile", "yoby project lock api", "yoby profile lock"}},
		{"fallan los dotfiles: mise.apply_failed", "mise.apply_failed", workspace.LayersApplyStep,
			[]string{"jq@1.7.1 is not in the lockfile"}},
	}
	for _, f := range failures {
		t.Run(f.name, func(t *testing.T) {
			fx := readyFixture(t)
			secret := workspace.NewServicesSecret()
			writeServicesSecret(t, fx.wsDir, secret)
			targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
				if !hasStep(p, plan.KindExec) {
					return nil
				}
				return &local.StepError{Index: f.index, Step: p.Steps[f.index], Err: &local.CommandError{
					Op: "docker exec", ExitCode: 1,
					Output: "mise ✗ jq@1.7.1 " + secret.Password + "\nmise ERROR jq@1.7.1 is not in the lockfile\n",
				}}
			}}
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, targetApp, hostApp)
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			if err == nil || strings.Contains(err.Error(), secret.Password) {
				t.Errorf("el error cita la contraseña de los servicios: %v", err)
			}
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Code != f.code || cmdErr.Category != CategoryGeneral {
				t.Fatalf("error = %#v, esperaba %s", err, f.code)
			}
			for _, want := range f.contains {
				if !strings.Contains(cmdErr.Message, want) {
					t.Errorf("el mensaje %q debe incluir %q", cmdErr.Message, want)
				}
			}
			if len(hostApp.plans) != 0 {
				t.Error("no debía conectar la terminal")
			}
		})
	}
}

// readyChannelFixture es readyFixture con local.toml propio.
func readyChannelFixture(t *testing.T, localTOML string) openFixture {
	t.Helper()
	fx := setupOpenFixture(t, localTOML, "", "")
	if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return fx
}

// pulledImages devuelve las imágenes que descargaron los planes aplicados.
func pulledImages(plans []plan.Plan) []string {
	var out []string
	for _, p := range plans {
		for _, s := range p.Steps {
			if pull, ok := s.(plan.ImagePullStep); ok {
				out = append(out, pull.Image)
			}
		}
	}
	return out
}

// composeUses dice si algún plan escribe una configuración de compose que usa ref.
func composeUses(plans []plan.Plan, ref string) bool {
	for _, p := range plans {
		for _, s := range p.Steps {
			if w, ok := s.(plan.WriteFileStep); ok && strings.HasSuffix(w.Path, "compose.json") && strings.Contains(w.Content, `"`+ref+`"`) {
				return true
			}
		}
	}
	return false
}

func TestExperienceImageResolvesAnImmutableReference(t *testing.T) {
	const repo = "ghcr.io/yohanyflores/yoby-experience"
	const publishedDigest = repo + "@" + testExperienceID
	const localDigest = "localhost/yoby/experience@" + testExperienceID
	for _, tc := range []struct {
		channel config.ExperienceChannel
		tag     string
		digests []string
		want    string
	}{
		{"main", experience.MainImageRef, []string{localDigest, repo + "@" + testOtherExperienceID, publishedDigest}, publishedDigest},
		{"main", experience.MainImageRef, []string{localDigest}, testExperienceID},
		{"local", experience.LocalImageRef, []string{localDigest, publishedDigest}, testExperienceID},
		{"", repo + ":experience-v1@" + testOtherExperienceID, []string{publishedDigest}, repo + "@" + testOtherExperienceID},
	} {
		t.Run(tc.tag+tc.want, func(t *testing.T) {
			var inspected []string
			deps := imageDeps{
				applier: &openRecordingApplier{},
				inspect: func(_ context.Context, ref string) (string, error) {
					inspected = append(inspected, ref)
					return testExperienceID, nil
				},
				details: func(_ context.Context, id string) (local.ImageInfo, error) {
					inspected = append(inspected, id)
					return local.ImageInfo{RepoDigests: tc.digests, Labels: map[string]string{
						experience.ContractLabel: experience.ContractVersion,
						experience.ToolsLabel:    "git,mise,zellij,jq",
						experience.DotfilesLabel: "",
					}}, nil
				},
				readFile: func(_ context.Context, id, file string) ([]byte, error) {
					inspected = append(inspected, id)
					if file != experienceLockfile {
						t.Fatalf("ruta del lockfile = %s", file)
					}
					return []byte("[[tools.jq]]\nversion = \"1.8\"\n"), nil
				},
				published: tc.tag,
			}
			result, err := ensureExperienceImage(context.Background(), deps, tc.channel)
			if err != nil {
				t.Fatal(err)
			}
			if result.Identity.Ref() != tc.want || !slices.Equal(result.Versions["jq"], []string{"1.8"}) {
				t.Fatalf("identidad y versiones = %+v", result)
			}
			if want := []string{tc.tag, testExperienceID, testExperienceID}; !slices.Equal(inspected, want) {
				t.Fatalf("observaciones = %v, se esperaba %v", inspected, want)
			}
		})
	}
}

// Spec experiencia: canales, descarga de la imagen e imagen compatible.
func TestOpenExperienceChannels(t *testing.T) {
	const pinned = "ghcr.io/yohanyflores/yoby-experience@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	// presence simula la imagen en Docker: ausente hasta que un plan la descarga.
	presence := func(present bool, applier *openRecordingApplier) func(context.Context, string) (string, error) {
		return func(ctx context.Context, ref string) (string, error) {
			if present || len(pulledImages(applier.plans)) > 0 {
				return testExperienceID, nil
			}
			return "", local.ErrDockerImageMissing
		}
	}

	// La imagen se inspecciona una vez si está presente, y una vez después de
	// descargarla; el canal main no la inspecciona antes de descargarla. Antes
	// de cada descarga, y solo entonces, open avisa en Progress con la imagen.
	t.Run("inspecciones de la imagen", func(t *testing.T) {
		for _, c := range []struct {
			name, localTOML string
			present         bool
			want            []string
		}{
			{"fijada y presente", "this_target = \"laptop\"\n", true, []string{"inspect"}},
			{"fijada y ausente", "this_target = \"laptop\"\n", false, []string{"inspect", "aviso", "pull", "inspect"}},
			{"canal main", "this_target = \"laptop\"\nexperience = \"main\"\n", true, []string{"aviso", "pull", "inspect"}},
			{"canal local", "this_target = \"laptop\"\nexperience = \"local\"\n", true, []string{"inspect"}},
		} {
			t.Run(c.name, func(t *testing.T) {
				fx := readyChannelFixture(t, c.localTOML)
				var calls []string
				applier := &openRecordingApplier{}
				applier.fn = func(ctx context.Context, p plan.Plan) error {
					if len(pulledImages([]plan.Plan{p})) > 0 {
						calls = append(calls, "pull")
					}
					return nil
				}
				deps := makeTestDeps(fx, applier, applier)
				deps.publishedImage = pinned
				inspect := presence(c.present, applier)
				deps.dockerInspectImage = func(ctx context.Context, ref string) (string, error) {
					calls = append(calls, "inspect")
					return inspect(ctx, ref)
				}
				var notices []string
				progress := writerFunc(func(b []byte) (int, error) {
					if line := string(b); strings.HasPrefix(line, "Descargando la imagen de la experiencia ") {
						calls = append(calls, "aviso")
						notices = append(notices, line)
					}
					return len(b), nil
				})
				if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Progress: progress}, deps); err != nil {
					t.Fatalf("openAt: %v", err)
				}
				for _, n := range notices {
					pulled := pulledImages(applier.plans)
					if len(pulled) == 0 {
						t.Errorf("avisó %q sin descargar ninguna imagen", n)
						continue
					}
					if want := fmt.Sprintf("Descargando la imagen de la experiencia %s…\n", pulled[0]); n != want {
						t.Errorf("aviso = %q, se esperaba %q", n, want)
					}
				}
				if !slices.Equal(calls, c.want) {
					t.Errorf("llamadas = %v, se esperaba %v", calls, c.want)
				}
			})
		}
	})

	t.Run("Imagen del contenedor: sin canal usa la imagen fijada por digest, presente, sin descargarla", func(t *testing.T) {
		fx := readyFixture(t)
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.publishedImage = pinned
		deps.dockerInspectImage = presence(true, applier)
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if got := pulledImages(applier.plans); len(got) != 0 {
			t.Errorf("una imagen fijada por digest y presente no se descarga; descargó %v", got)
		}
		if !composeUses(applier.plans, pinned) {
			t.Error("el contenedor debe usar la imagen fijada por digest")
		}
	})

	t.Run("Primera apertura: la imagen fijada ausente se descarga antes de modificar nada", func(t *testing.T) {
		fx := readyFixture(t)
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.publishedImage = pinned
		deps.dockerInspectImage = presence(false, applier)
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if got := pulledImages(applier.plans); len(got) != 1 || got[0] != pinned {
			t.Fatalf("esperaba descargar %s una vez, descargó %v", pinned, got)
		}
		if first := applier.plans[0].Steps; len(first) != 1 || first[0].Kind() != plan.KindImagePull {
			t.Errorf("la descarga debe ser el primer plan, solo: %v", first)
		}
	})

	t.Run("Sin red: experience.pull_failed sin crear ninguna carpeta", func(t *testing.T) {
		fx := readyFixture(t)
		applier := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if len(pulledImages([]plan.Plan{p})) > 0 {
				return fmt.Errorf("%w ghcr.io/x: dial tcp: lookup ghcr.io: no such host", local.ErrDockerPullFailed)
			}
			t.Fatal("después de una descarga fallida no se aplica ningún otro plan")
			return nil
		}}
		deps := makeTestDeps(fx, applier, applier)
		deps.publishedImage = pinned
		deps.dockerInspectImage = func(context.Context, string) (string, error) { return "", local.ErrDockerImageMissing }
		deps.dockerFindContainers = func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
			return nil, nil
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "experience.pull_failed" || !strings.Contains(cmdErr.Message, pinned) {
			t.Fatalf("esperaba experience.pull_failed indicando la imagen, obtuvo %#v", err)
		}
		if _, statErr := os.Stat(filepath.Join(fx.wsDir, ".yoby")); !errors.Is(statErr, os.ErrNotExist) {
			t.Error("no debía crear .yoby/")
		}
	})

	t.Run("Canal main: se descarga en cada uso y el contenedor usa el ID si falta el digest", func(t *testing.T) {
		fx := readyChannelFixture(t, "this_target = \"laptop\"\nexperience = \"main\"\n")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.publishedImage = pinned
		deps.dockerInspectImage = presence(true, applier)
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if got := pulledImages(applier.plans); len(got) != 1 || got[0] != experience.MainImageRef {
			t.Fatalf("esperaba descargar %s, descargó %v", experience.MainImageRef, got)
		}
		if !composeUses(applier.plans, testExperienceID) {
			t.Error("el contenedor debe usar la imagen del canal main")
		}
	})

	t.Run("Canal main con otro contrato: sugiere actualizar yoby o quitar el canal", func(t *testing.T) {
		fx := readyChannelFixture(t, "this_target = \"laptop\"\nexperience = \"main\"\n")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{experience.ContractLabel: "99"}}, nil
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "experience.image_incompatible" ||
			!strings.Contains(cmdErr.Message, "actualiza yoby") || !strings.Contains(cmdErr.Message, "local.toml") ||
			strings.Contains(cmdErr.Message, "build.sh") {
			t.Fatalf("esperaba experience.image_incompatible sugiriendo actualizar yoby o quitar el canal, obtuvo %#v", err)
		}
	})

	t.Run("Imagen local ausente: experience.image_missing sin descargar nada", func(t *testing.T) {
		for _, localTOML := range []string{"this_target = \"laptop\"\nexperience = \"local\"\n", "this_target = \"laptop\"\n"} {
			fx := readyChannelFixture(t, localTOML)
			applier := &openRecordingApplier{}
			deps := makeTestDeps(fx, applier, applier)
			deps.dockerInspectImage = func(context.Context, string) (string, error) { return "", local.ErrDockerImageMissing }
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Code != "experience.image_missing" || !strings.Contains(cmdErr.Message, "experience/build.sh") {
				t.Fatalf("%q: esperaba experience.image_missing sugiriendo experience/build.sh, obtuvo %#v", localTOML, err)
			}
			if len(applier.plans) != 0 {
				t.Errorf("%q: no debía aplicar ningún plan (ni descargar)", localTOML)
			}
		}
	})

	t.Run("canal desconocido: config.local_invalid sin Docker", func(t *testing.T) {
		fx := readyChannelFixture(t, "this_target = \"laptop\"\nexperience = \"beta\"\n")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerCheck = func(context.Context) error { t.Fatal("no debe consultar Docker"); return nil }
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "config.local_invalid" || !strings.Contains(cmdErr.Message, "experience") {
			t.Fatalf("esperaba config.local_invalid, obtuvo %#v", err)
		}
	})
}

// Spec capas, "Perfil que ajusta la configuración de lazygit": con merge =
// true, open no falla por los dotfiles del perfil.
func TestOpenProfileDotfileMerge(t *testing.T) {
	fx := readyFixture(t)
	writeCatalog(t, fx, map[string]string{
		"profile/config.toml": "[dotfiles.\"~/.config/lazygit/config.yml/perfil\"]\nsource = \"lazygit.yml\"\nmerge = true\n",
		"profile/lazygit.yml": "git: {}\n",
	})
	applier := &openRecordingApplier{}
	deps := makeTestDeps(fx, applier, applier)
	if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
		t.Fatalf("openAt: %v", err)
	}
}

// writerFunc adapta una función a io.Writer, para observar lo que un comando
// escribe en Progress.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// --- Importación de mise en `open` (ADR-0019).

const openImportURL = "git@github.com:org/api.git"

const openImportScript = "#!/bin/sh\necho prueba \"$@\"\n"

func openImportRecord(body string) string {
	return "format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
		catalog.URLFingerprint(openImportURL) + "\"\nfile = \"mise.toml\"\n\n" + body
}

// openImportBody aprueba node, la tarea test (script en web/) y la tarea ci,
// que depende de test y de la tarea manual lint.
var openImportBody = `[tools]
node = "22"

[tasks.test]
file = "scripts/test.sh"
file_sha256 = "` + catalog.SHA256Hex([]byte(openImportScript)) + `"
dir = "web"

[tasks.ci]
run = ["npm ci", "npm test"]
depends = ["test", "lint"]
`

const openImportSource = `[tools]
node = "22"

[tasks.test]
file = "scripts/test.sh"
dir = "web"

[tasks.ci]
run = ["npm ci", "npm test"]
depends = ["test", "lint"]
`

func openImportCheckout() map[string]string {
	return map[string]string{
		"mise.toml":       openImportSource,
		"scripts/test.sh": openImportScript,
		"web/.keep":       "",
	}
}

// importOpenFixture es api-fix con el repositorio clonado (con los archivos
// del checkout dados), el TOML manual con la tarea lint y la importación
// aprobada, con node en el lockfile.
func importOpenFixture(t *testing.T, manual string, checkout map[string]string) openFixture {
	t.Helper()
	fx := readyFixture(t)
	if manual == "" {
		manual = "[tasks.lint]\nrun = \"make lint\"\n"
	}
	writeCatalog(t, fx, map[string]string{
		"projects/api/mise.toml":         manual,
		"projects/api/mise.lock":         "[[tools.node]]\nversion = \"22.1.0\"\n",
		"projects/api/mise-imports.toml": openImportRecord(openImportBody),
	})
	repo := filepath.Join(fx.wsDir, "repositories", "api")
	for rel, content := range checkout {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return fx
}

// publishedMise devuelve, del plan que levanta compose, el config.toml del
// proyecto y los archivos escritos en imported/.
func publishedMise(t *testing.T, fx openFixture, plans []plan.Plan) (string, map[string]string, []string) {
	t.Helper()
	for _, p := range plans {
		if !hasStep(p, plan.KindComposeUp) {
			continue
		}
		config := ""
		artifacts := map[string]string{}
		var removed []string
		imported := workspace.ImportedDir(fx.wsDir) + "/"
		full := func(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
		for _, s := range p.Steps {
			switch st := s.(type) {
			case plan.AnchoredWriteStep:
				path := full(st.Root, st.Rel)
				if path == filepath.Join(fx.wsDir, "mise", "config.toml") {
					config = string(st.Data)
				}
				if strings.HasPrefix(path, imported) {
					artifacts[strings.TrimPrefix(path, imported)] = string(st.Data)
				}
			case plan.AnchoredRemoveStep:
				if path := full(st.Root, st.Rel); strings.HasPrefix(path, imported) {
					removed = append(removed, strings.TrimPrefix(path, imported))
				}
			case plan.WriteBytesStep, plan.RemoveStep:
				if strings.Contains(fmt.Sprint(st), "/mise/") {
					t.Errorf("la capa se publica solo con pasos anclados: %#v", st)
				}
			}
		}
		return config, artifacts, removed
	}
	t.Fatal("no se aplicó el plan que levanta compose")
	return "", nil, nil
}

func taskNames(t *testing.T, config string) []string {
	t.Helper()
	var doc struct {
		Tasks map[string]any `toml:"tasks"`
	}
	if err := toml.Unmarshal([]byte(config), &doc); err != nil {
		t.Fatalf("config.toml no es TOML: %v\n%s", err, config)
	}
	return slices.Sorted(maps.Keys(doc.Tasks))
}

func catalogSnapshot(t *testing.T, fx openFixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range []string{"mise.toml", "mise.lock", "mise-imports.toml"} {
		data, err := os.ReadFile(filepath.Join(fx.catalogDir, "projects", "api", name))
		if err == nil {
			out[name] = string(data)
		}
	}
	return out
}

func runImportOpen(t *testing.T, fx openFixture, opts OpenOptions) (OpenResult, *openRecordingApplier, *openRecordingApplier, error) {
	t.Helper()
	targetApp := &openRecordingApplier{}
	hostApp := &openRecordingApplier{}
	deps := makeTestDeps(fx, targetApp, hostApp)
	opts.Workspace = "api-fix"
	before := catalogSnapshot(t, fx)
	res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, opts, deps)
	if after := catalogSnapshot(t, fx); !maps.Equal(before, after) {
		t.Errorf("open no debe alterar lo aprobado:\nantes %v\ndespués %v", before, after)
	}
	return res, targetApp, hostApp, err
}

func warningsWith(warnings []string, frag string) int {
	n := 0
	for _, w := range warnings {
		if strings.Contains(w, frag) {
			n++
		}
	}
	return n
}

// "Aviso de desincronización de mise", "Presentación de avisos de
// importación", "Prioridad de la configuración manual de mise",
// "Disponibilidad de las tareas de mise importadas" y "Rutas de una
// importación de mise".
func TestOpenWithMiseImport(t *testing.T) {
	t.Run("checkout al día: capa efectiva con las copias verificadas y sin avisos", func(t *testing.T) {
		fx := importOpenFixture(t, "", openImportCheckout())
		if err := os.MkdirAll(workspace.ImportedDir(fx.wsDir), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"script-0123456789abcdef", "notas.txt"} {
			if err := os.WriteFile(filepath.Join(workspace.ImportedDir(fx.wsDir), name), []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if warningsWith(res.Warnings, "import") != 0 {
			t.Errorf("avisos = %v", res.Warnings)
		}
		config, artifacts, removed := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"ci", "lint", "test"}) {
			t.Errorf("tareas = %v\n%s", got, config)
		}
		if !strings.Contains(config, "node") || !strings.Contains(config, "/workspace/repositories/api/web") {
			t.Errorf("config.toml = %s", config)
		}
		copyName := "script-" + catalog.SHA256Hex([]byte(openImportScript))[:16]
		if artifacts[copyName] != openImportScript || len(artifacts) != 3 {
			t.Errorf("artefactos = %v", slices.Sorted(maps.Keys(artifacts)))
		}
		if !slices.Equal(removed, []string{"script-0123456789abcdef"}) {
			t.Errorf("solo se limpian los artefactos de yoby que sobran: %v", removed)
		}
	})

	t.Run("el principal se clona en la misma apertura", func(t *testing.T) {
		keyFile := filepath.Join(t.TempDir(), "fake_key")
		if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
			t.Fatal(err)
		}
		fx := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+keyFile+"\"]\n", "", "")
		if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeCatalog(t, fx, map[string]string{
			"projects/api/mise.toml":         "[tasks.lint]\nrun = \"make lint\"\n",
			"projects/api/mise.lock":         "[[tools.node]]\nversion = \"22.1.0\"\n",
			"projects/api/mise-imports.toml": openImportRecord(openImportBody),
		})
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			for _, s := range p.Steps {
				// El clon aparece en repositories/ al publicarse (ADR-0021).
				if pub, ok := s.(plan.PublishRepoStep); ok {
					for rel, content := range openImportCheckout() {
						full := filepath.Join(fx.wsDir, "repositories", pub.Name, filepath.FromSlash(rel))
						if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
							return err
						}
						if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
							return err
						}
					}
				}
			}
			return nil
		}}
		hostApp := &openRecordingApplier{}
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, hostApp))
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if !slices.Equal(res.ClonedRepos, []string{"api"}) || warningsWith(res.Warnings, "import") != 0 {
			t.Errorf("resultado = %+v", res)
		}
		config, artifacts, _ := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"ci", "lint", "test"}) || len(artifacts) != 3 {
			t.Errorf("tareas = %v, artefactos = %d", got, len(artifacts))
		}
	})

	t.Run("un fallo de clonado no publica la capa ni levanta compose", func(t *testing.T) {
		keyFile := filepath.Join(t.TempDir(), "fake_key")
		if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
			t.Fatal(err)
		}
		fx := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+keyFile+"\"]\n", "", "")
		if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeCatalog(t, fx, map[string]string{"projects/api/mise-imports.toml": openImportRecord("[tasks.t]\nrun = [\"x\"]\n")})
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindGitClone) {
				return &local.StepError{Index: 0, Step: p.Steps[0], Err: errors.New("clone falló")}
			}
			return nil
		}}
		hostApp := &openRecordingApplier{}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, hostApp))
		requireCode(t, err, "workspace.open_failed", CategoryGeneral)
		for _, p := range targetApp.plans {
			if hasStep(p, plan.KindComposeUp) {
				t.Error("no debe levantarse compose")
			}
			for _, s := range p.Steps {
				switch st := s.(type) {
				case plan.AnchoredWriteStep:
					t.Errorf("no debe publicarse la capa: %s", s.Describe())
				case plan.AnchoredMkdirStep:
					if strings.Contains(st.Rel, "/mise") {
						t.Errorf("no debe publicarse la capa: %s", s.Describe())
					}
				}
			}
		}
		if len(hostApp.plans) != 0 {
			t.Error("no debe abrirse una terminal")
		}
	})

	t.Run("otra rama cambia una versión aprobada", func(t *testing.T) {
		checkout := openImportCheckout()
		checkout["mise.toml"] = strings.Replace(openImportSource, `node = "22"`, `node = "24"`, 1)
		fx := importOpenFixture(t, "", checkout)
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if warningsWith(res.Warnings, "node pide 24 y lo aprobado es 22") != 1 {
			t.Errorf("avisos = %v", res.Warnings)
		}
		config, _, _ := publishedMise(t, fx, targetApp.plans)
		if !strings.Contains(config, "'22'") && !strings.Contains(config, `"22"`) {
			t.Errorf("se mantiene la solicitud aprobada:\n%s", config)
		}
	})

	t.Run("el script cambia: la tarea y sus dependientes quedan fuera", func(t *testing.T) {
		checkout := openImportCheckout()
		checkout["scripts/test.sh"] = "echo otro\n"
		fx := importOpenFixture(t, "", checkout)
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if warningsWith(res.Warnings, "scripts/test.sh cambió") != 1 || warningsWith(res.Warnings, "ci (necesita test)") != 1 {
			t.Errorf("avisos = %v", res.Warnings)
		}
		config, artifacts, _ := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"lint"}) || len(artifacts) != 0 {
			t.Errorf("tareas = %v, artefactos = %v", got, slices.Sorted(maps.Keys(artifacts)))
		}
		data, _ := json.Marshal(res)
		if !strings.Contains(string(data), `scripts/test.sh cambió`) {
			t.Errorf("el aviso debe estar en el JSON: %s", data)
		}
	})

	t.Run("script y directorio ausentes o con escape", func(t *testing.T) {
		checkout := openImportCheckout()
		delete(checkout, "scripts/test.sh")
		fx := importOpenFixture(t, "", checkout)
		res, _, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil || warningsWith(res.Warnings, "scripts/test.sh no existe") != 1 {
			t.Fatalf("script ausente: %v, %v", res.Warnings, err)
		}

		checkout = openImportCheckout()
		delete(checkout, "web/.keep")
		checkout["fuera/.keep"] = ""
		fx = importOpenFixture(t, "", checkout)
		if err := os.Symlink("fuera", filepath.Join(fx.wsDir, "repositories", "api", "web")); err != nil {
			t.Fatal(err)
		}
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil || warningsWith(res.Warnings, "enlace simbólico") != 1 {
			t.Fatalf("directorio redirigido: %v, %v", res.Warnings, err)
		}
		config, _, _ := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"lint"}) {
			t.Errorf("tareas = %v", got)
		}
	})

	t.Run("origen no verificable y solo cambios de formato", func(t *testing.T) {
		checkout := openImportCheckout()
		delete(checkout, "mise.toml")
		fx := importOpenFixture(t, "", checkout)
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil || warningsWith(res.Warnings, "no se puede verificar el origen") != 1 ||
			warningsWith(res.Warnings, "sin contrastar las herramientas node y las tareas ci, test") != 1 {
			t.Fatalf("origen no verificable: %v, %v", res.Warnings, err)
		}
		config, artifacts, _ := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"ci", "lint", "test"}) || len(artifacts) != 3 {
			t.Errorf("se siguen usando las entradas verificables: %v", got)
		}

		checkout = openImportCheckout()
		checkout["mise.toml"] = "# reordenado\n[tasks.nueva]\nrun = \"x\"\n\n[tasks.ci]\ndepends = [\"test\", \"lint\"]\nrun = [\"npm ci\", \"npm test\"]\n\n[tasks.test]\ndir = \"web/\"\nfile = \"./scripts/test.sh\"\n\n[tools]\nnode = [\"22\"]\n"
		fx = importOpenFixture(t, "", checkout)
		res, _, _, err = runImportOpen(t, fx, OpenOptions{})
		if err != nil || warningsWith(res.Warnings, "import") != 0 || warningsWith(res.Warnings, "difiere") != 0 {
			t.Fatalf("formato: %v, %v", res.Warnings, err)
		}
	})

	t.Run("origen reemplazado: la tarea no ejecuta contenido del repositorio nuevo", func(t *testing.T) {
		fx := importOpenFixture(t, "", openImportCheckout())
		writeCatalog(t, fx, map[string]string{
			"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:otra/api.git\"\n",
		})
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if warningsWith(res.Warnings, "ya no es el principal") != 1 {
			t.Errorf("avisos = %v", res.Warnings)
		}
		config, artifacts, _ := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"lint"}) || len(artifacts) != 0 || !strings.Contains(config, "node") {
			t.Errorf("tareas = %v, artefactos = %d\n%s", got, len(artifacts), config)
		}
	})

	t.Run("una tarea manual desplaza a la importada por alias y una dependencia manual borrada", func(t *testing.T) {
		fx := importOpenFixture(t, "[tasks.pruebas]\nrun = \"make test\"\nalias = [\"t\", \"test\"]\n", openImportCheckout())
		res, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if warningsWith(res.Warnings, "la tarea test (por pruebas (alias test))") != 1 {
			t.Errorf("avisos = %v", res.Warnings)
		}
		// ci depende de test (resuelta por el alias manual) y de lint, que ya no existe.
		if warningsWith(res.Warnings, "ci (necesita lint)") != 1 {
			t.Errorf("avisos = %v", res.Warnings)
		}
		config, _, _ := publishedMise(t, fx, targetApp.plans)
		if got := taskNames(t, config); !slices.Equal(got, []string{"pruebas"}) {
			t.Errorf("tareas = %v", got)
		}
	})

	t.Run("herramienta importada sin lockfile", func(t *testing.T) {
		fx := importOpenFixture(t, "", openImportCheckout())
		writeCatalog(t, fx, map[string]string{"projects/api/mise.lock": lockJQ})
		_, targetApp, _, err := runImportOpen(t, fx, OpenOptions{})
		cmdErr := requireCode(t, err, "mise.lock_missing", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "node") || !strings.Contains(cmdErr.Message, "yoby project lock api") ||
			!strings.Contains(cmdErr.Message, "projects/api/mise-imports.toml") {
			t.Errorf("mensaje = %q", cmdErr.Message)
		}
		if len(targetApp.plans) != 0 {
			t.Error("no debe modificarse nada")
		}
	})

	t.Run("el perfil declara una herramienta importada", func(t *testing.T) {
		fx := importOpenFixture(t, "", openImportCheckout())
		writeCatalog(t, fx, map[string]string{
			"profile/config.toml": "[tools]\nnode = \"20\"\n",
			"profile/mise.lock":   "[[tools.node]]\nversion = \"20.1.0\"\n",
		})
		res, _, _, err := runImportOpen(t, fx, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if warningsWith(res.Warnings, "el perfil y el proyecto api declaran node") != 1 {
			t.Errorf("avisos = %v", res.Warnings)
		}
	})

	t.Run("con --here, los avisos salen por stderr antes de conectar", func(t *testing.T) {
		checkout := openImportCheckout()
		checkout["scripts/test.sh"] = "echo otro\n"
		fx := importOpenFixture(t, "[tasks.ci]\nrun = \"make ci\"\n", checkout)
		var stderr strings.Builder
		targetApp := &openRecordingApplier{}
		seenBeforeAttach := ""
		hostApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			seenBeforeAttach = stderr.String()
			return nil
		}}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile,
			OpenOptions{Workspace: "api-fix", Here: true, Progress: &stderr}, makeTestDeps(fx, targetApp, hostApp))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"scripts/test.sh cambió", "desplaza entradas importadas: la tarea ci"} {
			if !strings.Contains(seenBeforeAttach, "Aviso: ") || !strings.Contains(seenBeforeAttach, want) {
				t.Errorf("stderr antes de conectar debe incluir %q:\n%s", want, seenBeforeAttach)
			}
		}
	})
}

// Con --here, el aviso de origen reemplazado sale por stderr antes de conectar.
func TestOpenHereReplacedOriginWarning(t *testing.T) {
	fx := importOpenFixture(t, "", openImportCheckout())
	writeCatalog(t, fx, map[string]string{
		"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:otra/api.git\"\n",
	})
	var stderr strings.Builder
	seen := ""
	hostApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		seen = stderr.String()
		return nil
	}}
	_, err := openAt(context.Background(), fx.catalogDir, fx.localFile,
		OpenOptions{Workspace: "api-fix", Here: true, Progress: &stderr}, makeTestDeps(fx, &openRecordingApplier{}, hostApp))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seen, "Aviso: ") || !strings.Contains(seen, "ya no es el principal") {
		t.Errorf("stderr antes de conectar:\n%s", seen)
	}
}

// Una carpeta del workspace enlazada hace fallar `open` antes de preparar,
// clonar o escribir .yoby/ (tercera revisión, hallazgo 1).
func TestOpenRejectsLinkedWorkspaceDir(t *testing.T) {
	fx := setupOpenFixture(t, "", "", "")
	if err := os.MkdirAll(filepath.Join(fx.rootDir, "workspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, fx.wsDir); err != nil {
		t.Fatal(err)
	}
	targetApp := &openRecordingApplier{}
	hostApp := &openRecordingApplier{}
	_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, hostApp))
	cmdErr := requireCode(t, err, "workspace.symlink", CategoryGeneral)
	if !strings.Contains(cmdErr.Message, fx.wsDir) {
		t.Errorf("mensaje = %q", cmdErr.Message)
	}
	if len(targetApp.plans)+len(hostApp.plans) != 0 {
		t.Error("no debe aplicarse ningún plan")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("no debe escribirse nada en el destino del enlace: %v", entries)
	}
}

// Un workspaces/, workspaces/<ws> o repositories/ que es un archivo da el
// mismo error antes de observar (cuarta revisión, hallazgo 5).
func TestOpenRejectsFileInWorkspacePath(t *testing.T) {
	for _, rel := range []string{"workspaces", "workspaces/api-fix", "workspaces/api-fix/repositories"} {
		t.Run(rel, func(t *testing.T) {
			fx := setupOpenFixture(t, "", "", "")
			full := filepath.Join(fx.rootDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(fx.rootDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			targetApp := &openRecordingApplier{}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{}))
			cmdErr := requireCode(t, err, "workspace.symlink", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, full) || len(targetApp.plans) != 0 {
				t.Errorf("mensaje = %q, planes = %d", cmdErr.Message, len(targetApp.plans))
			}
		})
	}
}

// Con la raíz insegura y una carpeta del workspace enlazada, gana el error de
// la raíz (quinta revisión).
func TestOpenInsecureRootBeforeWorkspacePaths(t *testing.T) {
	fx := setupOpenFixture(t, "", "", "")
	if err := os.MkdirAll(filepath.Join(fx.rootDir, "workspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fx.rootDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), fx.wsDir); err != nil {
		t.Fatal(err)
	}
	targetApp := &openRecordingApplier{}
	_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{}))
	requireCode(t, err, "workspace.insecure_root", CategoryGeneral)
	if len(targetApp.plans) != 0 {
		t.Error("no debe aplicarse ningún plan")
	}
}

func TestOpenAndAttachLanesCompatibilityAndMounts(t *testing.T) {
	const (
		oldImageID = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		newImageID = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	)
	oldLabels := map[string]string{
		experience.ContractLabel: experience.ContractVersion,
		experience.ToolsLabel:    "git,mise,zellij",
		experience.DotfilesLabel: "~/.config/lazygit/config.yml",
	}
	newLabels := map[string]string{
		experience.ContractLabel:          experience.ContractVersion,
		experience.ToolsLabel:             "git,mise,zellij",
		experience.DotfilesLabel:          "~/.config/lazygit/config.yml",
		experience.RelativeWorktreesLabel: "true",
	}

	setup := func(t *testing.T, withRelative, withLane bool, storedID string, container *local.ContainerInfo) (openFixture, openDeps, *openRecordingApplier, *openRecordingApplier) {
		t.Helper()
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api", ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "lanes"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if withRelative {
			cfg := "[core]\n\trepositoryformatversion = 1\n[extensions]\n\trelativeWorktrees = true\n"
			if err := os.WriteFile(filepath.Join(fx.wsDir, "repositories", "api", ".git", "config"), []byte(cfg), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if withLane {
			wtDir := filepath.Join(fx.wsDir, "repositories", "api", ".git", "worktrees", "api")
			if err := os.MkdirAll(wtDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(wtDir, "gitdir"), []byte("../../../../../lanes/fix-login/api/.git\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if storedID != "" {
			if err := os.MkdirAll(filepath.Join(fx.wsDir, ".yoby"), 0o755); err != nil {
				t.Fatal(err)
			}
			rec := fmt.Sprintf("{\"current\":{\"id\":%q}}\n", storedID)
			if err := os.WriteFile(filepath.Join(fx.wsDir, ".yoby", "experience.json"), []byte(rec), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.dockerInspectImage = func(ctx context.Context, imageRef string) (string, error) {
			if storedID != "" {
				return storedID, nil
			}
			return oldImageID, nil
		}
		deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
			if imageRef == newImageID {
				return local.ImageInfo{Labels: newLabels}, nil
			}
			return local.ImageInfo{Labels: oldLabels}, nil
		}
		if container != nil {
			c := *container
			wsID, _ := catalog.ParseID("api-fix")
			projID, _ := catalog.ParseID("api")
			c.Labels = workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID)
			deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
				return []local.ContainerInfo{c}, nil
			}
		}
		return fx, deps, targetApp, hostApp
	}

	t.Run("open rechaza imagen seleccionada incompatible cuando un repo usa worktrees relativos", func(t *testing.T) {
		fx, deps, targetApp, hostApp := setup(t, true, false, oldImageID, nil)
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr := requireCode(t, err, "lane.git_incompatible", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby experience upgrade api-fix") {
			t.Errorf("mensaje = %q", cmdErr.Message)
		}
		if len(targetApp.plans)+len(hostApp.plans) != 0 {
			t.Error("no debe aplicarse ningún plan")
		}
	})

	t.Run("imagen observada antigua con registro compatible falla en open y attach sugiriendo recreate", func(t *testing.T) {
		fx, deps, targetApp, hostApp := setup(t, true, false, newImageID, &local.ContainerInfo{
			ID:      "cid-old",
			ImageID: oldImageID,
			Running: true,
			Health:  workspace.HealthHealthy,
			Mounts: []local.ContainerMount{
				{Type: "bind", Source: filepath.Join("placeholder"), Destination: workspace.ContainerRepositoriesDir, RW: true},
			},
		})
		// Ajustar mount real al wsDir del fixture.
		origFind := deps.dockerFindContainers
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			list, _ := origFind(ctx, labels)
			list[0].Mounts = []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
				{Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
			}
			return list, nil
		}

		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr := requireCode(t, err, "lane.git_incompatible", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
			t.Errorf("open mensaje = %q", cmdErr.Message)
		}
		if len(targetApp.plans)+len(hostApp.plans) != 0 {
			t.Error("open no debe tocar el contenedor ni el registro")
		}

		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
		cmdErr = requireCode(t, err, "lane.git_incompatible", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
			t.Errorf("attach mensaje = %q", cmdErr.Message)
		}
		if len(hostApp.plans) != 0 {
			t.Error("attach no debe conectar")
		}
	})

	// ADR-0046: con worktrees y ninguna lane, la misma comprobación da
	// worktree.git_incompatible; con lanes y worktrees, lane.git_incompatible.
	// Un contenedor reutilizado sin el montaje de worktrees/ da
	// worktree.needs_recreate en open y attach.
	worktreeMounts := func(wsDir string, withWorktrees bool) []local.ContainerMount {
		m := []local.ContainerMount{
			{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
			{Type: "bind", Source: filepath.Join(wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
		}
		if withWorktrees {
			m = append(m, local.ContainerMount{Type: "bind", Source: filepath.Join(wsDir, "worktrees"), Destination: workspace.ContainerWorktreesDir, RW: true})
		}
		return m
	}
	worktreeCases := []struct {
		name          string
		lane          bool
		image         string
		withWorktrees bool
		code          string
	}{
		{"imagen observada antigua con un worktree", false, oldImageID, true, "worktree.git_incompatible"},
		{"imagen observada antigua con lanes y worktrees", true, oldImageID, true, "lane.git_incompatible"},
		{"contenedor sin el montaje de worktrees", false, newImageID, false, "worktree.needs_recreate"},
	}
	for _, tc := range worktreeCases {
		t.Run(tc.name, func(t *testing.T) {
			fx, deps, targetApp, hostApp := setup(t, true, tc.lane, newImageID, &local.ContainerInfo{
				ID: "cid-wt", ImageID: tc.image, Running: true, Health: workspace.HealthHealthy,
			})
			writeFixture(t, filepath.Join(fx.wsDir, "worktrees", "fix-login", "api", "README.md"), "x", 0o644)
			origFind := deps.dockerFindContainers
			deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
				list, _ := origFind(ctx, labels)
				list[0].Mounts = worktreeMounts(fx.wsDir, tc.withWorktrees)
				return list, nil
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr := requireCode(t, err, tc.code, CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
				t.Errorf("open mensaje = %q", cmdErr.Message)
			}
			if len(targetApp.plans)+len(hostApp.plans) != 0 {
				t.Error("open no debe tocar el contenedor ni el registro")
			}
			_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
			requireCode(t, err, tc.code, CategoryGeneral)
			if len(hostApp.plans) != 0 {
				t.Error("attach no debe conectar")
			}
		})
	}

	mountCases := []struct {
		name  string
		mount func(wsDir string) []local.ContainerMount
	}{
		{"sin montaje de lanes", func(wsDir string) []local.ContainerMount {
			return []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
			}
		}},
		{"lanes en solo lectura", func(wsDir string) []local.ContainerMount {
			return []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
				{Type: "bind", Source: filepath.Join(wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: false},
			}
		}},
		{"lanes de otra raíz", func(wsDir string) []local.ContainerMount {
			return []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
				{Type: "bind", Source: t.TempDir(), Destination: workspace.ContainerLanesDir, RW: true},
			}
		}},
	}
	for _, tc := range mountCases {
		t.Run("montaje inválido con lanes registradas: "+tc.name, func(t *testing.T) {
			fx, deps, targetApp, hostApp := setup(t, true, true, newImageID, &local.ContainerInfo{
				ID:      "cid-badmount",
				ImageID: newImageID,
				Running: true,
				Health:  workspace.HealthHealthy,
			})
			origFind := deps.dockerFindContainers
			deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
				list, _ := origFind(ctx, labels)
				list[0].Mounts = tc.mount(fx.wsDir)
				return list, nil
			}

			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr := requireCode(t, err, "lane.mount_missing", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
				t.Errorf("open mensaje = %q", cmdErr.Message)
			}
			if len(targetApp.plans)+len(hostApp.plans) != 0 {
				t.Error("open sin --recreate no debe recrear ni mutar")
			}

			_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
			cmdErr = requireCode(t, err, "lane.mount_missing", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
				t.Errorf("attach mensaje = %q", cmdErr.Message)
			}
		})
	}

	t.Run("open --recreate reemplaza contenedor con montaje inválido y conserva lanes", func(t *testing.T) {
		fx, deps, targetApp, _ := setup(t, true, true, newImageID, &local.ContainerInfo{
			ID:      "cid-oldmount",
			ImageID: newImageID,
			Running: true,
			Health:  workspace.HealthHealthy,
		})
		calls := 0
		origFind := deps.dockerFindContainers
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			calls++
			list, _ := origFind(ctx, labels)
			if calls == 1 {
				list[0].Mounts = []local.ContainerMount{
					{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
				}
			} else {
				list[0].ID = "cid-recreated"
				list[0].Mounts = []local.ContainerMount{
					{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
					{Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
				}
			}
			return list, nil
		}
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps)
		if err != nil {
			t.Fatalf("open --recreate falló: %v", err)
		}
		if res.Container.ID != "cid-recreated" || res.Container.State != "created" {
			t.Errorf("resultado = %+v", res.Container)
		}
		var hasRecreate bool
		for _, p := range targetApp.plans {
			for _, s := range p.Steps {
				if up, ok := s.(plan.ComposeUpStep); ok && up.Recreate {
					hasRecreate = true
				}
			}
		}
		if !hasRecreate {
			t.Error("esperaba ComposeUpStep con Recreate=true")
		}
	})

	t.Run("lanes enlazado es rechazado en open y attach", func(t *testing.T) {
		fx, deps, targetApp, hostApp := setup(t, false, false, newImageID, &local.ContainerInfo{
			ID:      "cid-ok",
			ImageID: newImageID,
			Running: true,
			Health:  workspace.HealthHealthy,
		})
		lanesPath := filepath.Join(fx.wsDir, "lanes")
		if err := os.Remove(lanesPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), lanesPath); err != nil {
			t.Fatal(err)
		}
		origFind := deps.dockerFindContainers
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			list, _ := origFind(ctx, labels)
			list[0].Mounts = []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
			}
			return list, nil
		}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "workspace.symlink", CategoryGeneral)
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "workspace.symlink", CategoryGeneral)
		if len(targetApp.plans)+len(hostApp.plans) != 0 {
			t.Error("no debe aplicarse ningún plan con lanes enlazado")
		}
	})
}

// localCloneFixture prepara un `open` que clona de verdad dos repos locales
// (api, con la rama fix-login, y shared) sin agente: las URL son rutas.
func localCloneFixture(t *testing.T, apiURL string) (openFixture, string) {
	t.Helper()
	srcAPI := filepath.Join(t.TempDir(), "api")
	initTestRepo(t, srcAPI, "main")
	runGit(t, srcAPI, "branch", "fix-login")
	srcShared := filepath.Join(t.TempDir(), "shared")
	initTestRepo(t, srcShared, "main")
	if apiURL == "" {
		apiURL = srcAPI
	}
	keyFile := filepath.Join(t.TempDir(), "fake_key")
	if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	projTOML := fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = %q\n\n[[repositories]]\nname = \"shared\"\nurl = %q\n", apiURL, srcShared)
	localTOML := "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\"" + keyFile + "\"]\n"
	fx := setupOpenFixture(t, localTOML, projTOML, "fix-login")
	if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return fx, srcAPI
}

// cloneOnlyApplier aplica de verdad la estructura y el clonado (sin agente)
// e ignora el resto (capas, compose). Antes de cada PublishRepoStep llama a
// beforePublish, con lo anterior ya aplicado, para observar o tocar el disco
// como lo haría el contenedor.
func cloneOnlyApplier(beforePublish func(plan.PublishRepoStep)) *openRecordingApplier {
	realExec := local.NewExecutor()
	return &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		var chunk plan.Plan
		for _, s := range p.Steps {
			switch st := s.(type) {
			case plan.MkdirStep, plan.AnchoredMkdirStep, plan.CheckpointStep, plan.PrepareClonesStep, plan.GitSwitchBranchStep:
				chunk.Add(s)
			case plan.GitCloneStep:
				st.Env = nil
				chunk.Add(st)
			case plan.PublishRepoStep:
				if err := realExec.Apply(ctx, chunk); err != nil {
					return err
				}
				chunk = plan.Plan{}
				if beforePublish != nil {
					beforePublish(st)
				}
				chunk.Add(st)
			}
		}
		return realExec.Apply(ctx, chunk)
	}}
}

// B3R4-M2: un workspace creado antes de las lanes, con repos pendientes y un
// `.yoby/clones` anterior que no es una carpeta. open falla al preparar los
// clones y la reversión conserva el archivo (spec workspaces, "Workspace
// creado antes de las lanes").
func TestOpenWithoutLanesKeepsClonesFile(t *testing.T) {
	fx, _ := localCloneFixture(t, "")
	for _, sub := range workspace.WorkspaceSubdirs {
		if sub == "lanes" {
			continue
		}
		if err := os.MkdirAll(filepath.Join(fx.wsDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	clones := workspace.ClonesDir(fx.wsDir)
	if err := os.WriteFile(clones, []byte("anterior"), 0o644); err != nil {
		t.Fatal(err)
	}

	targetApp := cloneOnlyApplier(nil)
	_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{}))
	if err == nil || !strings.Contains(err.Error(), "no es una carpeta real") {
		t.Fatalf("open debía fallar al preparar .yoby/clones: %v", err)
	}
	var prepared bool
	for _, p := range targetApp.plans {
		for _, s := range p.Steps {
			if _, ok := s.(plan.PrepareClonesStep); ok {
				prepared = true
			}
		}
	}
	if !prepared {
		t.Fatal("el plan debía preparar .yoby/clones: los repos estaban pendientes")
	}
	fi, lerr := os.Lstat(clones)
	if lerr != nil {
		t.Fatalf("%s debía sobrevivir: %v", clones, lerr)
	}
	if data, rerr := os.ReadFile(clones); !fi.Mode().IsRegular() || rerr != nil || string(data) != "anterior" {
		t.Errorf("el archivo debía conservarse igual: %v %q %v", fi.Mode(), data, rerr)
	}
}

// Clonado aislado del contenedor (ADR-0021): el repo aparece en
// repositories/ solo completo y en su rama.
func TestOpenClonesPrivatelyAndPublishesComplete(t *testing.T) {
	fx, _ := localCloneFixture(t, "")
	var checked []string
	targetApp := cloneOnlyApplier(func(pub plan.PublishRepoStep) {
		checked = append(checked, pub.Name)
		if _, err := os.Lstat(filepath.Join(fx.wsDir, "repositories", pub.Name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("repositories/%s no debía verse antes de publicar: %v", pub.Name, err)
		}
		clone := filepath.Join(workspace.ClonesDir(fx.wsDir), pub.Clone)
		if !strings.HasPrefix(pub.Clone, pub.Name+"-") {
			t.Errorf("clon privado con nombre inesperado: %s", pub.Clone)
		}
		want := "main"
		if pub.Name == "api" {
			want = "fix-login"
		}
		if got := runGit(t, clone, "symbolic-ref", "--short", "HEAD"); got != want {
			t.Errorf("antes de publicar, %s debía estar en %s en la carpeta privada, está en %s", pub.Name, want, got)
		}
	})
	res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{}))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !slices.Equal(checked, []string{"api", "shared"}) || !slices.Equal(res.ClonedRepos, []string{"api", "shared"}) {
		t.Fatalf("publicados = %v, ClonedRepos = %v", checked, res.ClonedRepos)
	}
	if got := runGit(t, filepath.Join(fx.wsDir, "repositories", "api"), "symbolic-ref", "--short", "HEAD"); got != "fix-login" {
		t.Errorf("repositories/api en %s, esperaba fix-login", got)
	}
	if entries, _ := os.ReadDir(workspace.ClonesDir(fx.wsDir)); len(entries) != 0 {
		t.Errorf(".yoby/clones debía quedar vacía: %v", entries)
	}
	info, err := os.Stat(workspace.ClonesDir(fx.wsDir))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf(".yoby/clones debía tener 0700: %v %v", info, err)
	}
}

// Destino ocupado durante el clonado: falla con código 1, conserva lo que
// encontró y elimina el clon privado.
func TestOpenPublishKeepsOccupiedDestination(t *testing.T) {
	fx, _ := localCloneFixture(t, "")
	marker := filepath.Join(fx.wsDir, "repositories", "shared", "ajeno")
	targetApp := cloneOnlyApplier(func(pub plan.PublishRepoStep) {
		if pub.Name != "shared" {
			return
		}
		if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(marker, []byte("del contenedor"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{}))
	cmdErr := requireCode(t, err, "workspace.open_failed", CategoryGeneral)
	if !strings.Contains(cmdErr.Message, "repositories/shared") {
		t.Errorf("el mensaje debía nombrar el destino: %s", cmdErr.Message)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "del contenedor" {
		t.Errorf("lo encontrado en repositories/shared debía conservarse: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(fx.wsDir, "repositories", "shared", "README.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("el clon no debía entrar en el destino: %v", err)
	}
	entries, _ := os.ReadDir(workspace.ClonesDir(fx.wsDir))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "shared-") {
			t.Errorf("el clon privado de shared debía eliminarse: %s", e.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(fx.wsDir, "repositories", "api", ".git")); err != nil {
		t.Errorf("api, publicado antes, debía conservarse: %v", err)
	}
}

// Origen local dentro de workspaces/: workspace.plan_failed antes de
// ejecutar Git sobre él, también por un enlace, con file://, con una ruta que
// no existe y con un `:` después de `/`.
func TestOpenRejectsLocalOriginInsideWorkspaces(t *testing.T) {
	cases := []struct {
		name   string
		origin func(t *testing.T, rootDir string) string
	}{
		{"ruta directa", func(t *testing.T, rootDir string) string {
			dir := filepath.Join(rootDir, "workspaces", "otro", "repositories", "api")
			initTestRepo(t, dir, "main")
			return dir
		}},
		{"a través de un enlace", func(t *testing.T, rootDir string) string {
			dir := filepath.Join(rootDir, "workspaces", "otro", "repositories", "api")
			initTestRepo(t, dir, "main")
			link := filepath.Join(t.TempDir(), "enlace")
			if err := os.Symlink(filepath.Join(rootDir, "workspaces", "otro"), link); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(link, "repositories", "api")
		}},
		{"file://", func(t *testing.T, rootDir string) string {
			dir := filepath.Join(rootDir, "workspaces", "otro", "repositories", "api")
			initTestRepo(t, dir, "main")
			return "file://" + dir
		}},
		{"ruta que no existe", func(t *testing.T, rootDir string) string {
			return filepath.Join(rootDir, "workspaces", "fantasma", "repo.git")
		}},
		{"dos puntos después de una barra", func(t *testing.T, rootDir string) string {
			return filepath.Join(rootDir, "workspaces", "a:b")
		}}, // B3-M2: relativo a la carpeta actual, con un enlace seguido de `..`.
		// Limpiada de forma léxica, la ruta saldría de workspaces/.
		{"relativo con un enlace seguido de ..", func(t *testing.T, rootDir string) string {
			initTestRepo(t, filepath.Join(rootDir, "workspaces", "otro", "repositories", "api"), "main")
			if err := os.MkdirAll(filepath.Join(rootDir, "workspaces", "otro", "repositories", "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			cwd := t.TempDir()
			if err := os.Symlink(filepath.Join(rootDir, "workspaces", "otro", "repositories", "sub"), filepath.Join(cwd, "enlace")); err != nil {
				t.Fatal(err)
			}
			t.Chdir(cwd)
			return "enlace/../api"
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx, _ := localCloneFixture(t, "")
			if err := os.MkdirAll(filepath.Join(fx.rootDir, "workspaces"), 0o755); err != nil {
				t.Fatal(err)
			}
			origin := c.origin(t, fx.rootDir)
			srcShared := filepath.Join(t.TempDir(), "shared")
			initTestRepo(t, srcShared, "main")
			writeCatalog(t, fx, map[string]string{
				"projects/api/project.toml": fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = %q\n\n[[repositories]]\nname = \"shared\"\nurl = %q\n", origin, srcShared),
			})
			targetApp := &openRecordingApplier{}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{}))
			requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
			for _, p := range targetApp.plans {
				for _, s := range p.Steps {
					if s.Kind() == plan.KindGitClone {
						t.Errorf("no debía planearse ningún clonado: %+v", s)
					}
				}
			}
		})
	}
}

// Un origen local relativo se resuelve contra la carpeta actual y llega
// absoluto al plan.
func TestOpenResolvesRelativeLocalOrigin(t *testing.T) {
	base := t.TempDir()
	initTestRepo(t, filepath.Join(base, "src", "api"), "main")
	runGit(t, filepath.Join(base, "src", "api"), "branch", "fix-login")
	fx, _ := localCloneFixture(t, "src/api")
	t.Chdir(base)
	targetApp := cloneOnlyApplier(nil)
	if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, makeTestDeps(fx, targetApp, &openRecordingApplier{})); err != nil {
		t.Fatalf("open con origen relativo: %v", err)
	}
	if got := runGit(t, filepath.Join(fx.wsDir, "repositories", "api"), "symbolic-ref", "--short", "HEAD"); got != "fix-login" {
		t.Errorf("repositories/api en %s, esperaba fix-login", got)
	}
	var urls []string
	for _, p := range targetApp.plans {
		for _, s := range p.Steps {
			if c, ok := s.(plan.GitCloneStep); ok {
				urls = append(urls, c.URL)
			}
		}
	}
	if len(urls) == 0 || urls[0] != filepath.Join(base, "src", "api") {
		t.Fatalf("el origen relativo debía llegar absoluto al plan: %v", urls)
	}
}

// Los candados del target van bajo /tmp/yoby-<uid>/locks/ aunque cambien
// XDG_RUNTIME_DIR y TMPDIR (design.md decisión 8).
func TestTargetLockPathsIgnoreEnv(t *testing.T) {
	want := filepath.Join("/tmp", "yoby-"+strconv.Itoa(os.Getuid()))
	for _, env := range [][2]string{{"", ""}, {filepath.Join(t.TempDir(), "run"), filepath.Join(t.TempDir(), "tmp")}} {
		t.Setenv("XDG_RUNTIME_DIR", env[0])
		t.Setenv("TMPDIR", env[1])
		if got := defaultWorkspaceLockBase(); got != want {
			t.Fatalf("con XDG_RUNTIME_DIR=%q y TMPDIR=%q, base = %q, esperaba %q", env[0], env[1], got, want)
		}
		if got := sharedLockPath(want, "/srv/yoby/", profileLockName); !strings.HasPrefix(got, want+"/locks/"+profileLockName+"-") {
			t.Fatalf("candado del perfil = %q", got)
		}
	}
	if sharedLockPath("/b", "/srv/yoby", "x") != sharedLockPath("/b", "/srv/yoby/", "x") {
		t.Fatal("la raíz limpia y la que termina en barra deben dar el mismo candado")
	}
}

// Dos open del mismo workspace: el segundo falla con workspace.busy con o
// sin las variables, porque el candado no depende de ellas.
func TestOpenBusyWithAndWithoutRuntimeVars(t *testing.T) {
	for name, env := range map[string][2]string{
		"sin variables": {"", ""},
		"con variables": {"run", "tmp"},
	} {
		t.Run(name, func(t *testing.T) {
			fx := setupOpenFixture(t, "", "", "")
			if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(fx.rootDir, 0o700); err != nil {
				t.Fatal(err)
			}
			deps := makeTestDeps(fx, &openRecordingApplier{}, &openRecordingApplier{})
			// El primer open tomó el candado sin las variables.
			t.Setenv("XDG_RUNTIME_DIR", "")
			t.Setenv("TMPDIR", "")
			first, err := deps.localTarget().LockWorkspace(testProject)
			if err != nil {
				t.Fatal(err)
			}
			defer first()
			if env[0] != "" {
				t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), env[0]))
				t.Setenv("TMPDIR", filepath.Join(t.TempDir(), env[1]))
			}
			_, err = openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			requireCode(t, err, "workspace.busy", CategoryGeneral)
		})
	}
}

// Los candados del perfil de dos raíces no se excluyen; los de la misma
// raíz, sí, y la espera de un flock real ocupado se cancela con el contexto.
func TestSharedLocksTwoRootsAndCancel(t *testing.T) {
	base := filepath.Join(t.TempDir(), "yoby")
	port := localTarget{info: targetInfo{UID: os.Getuid()}, workspaceLockBase: base}
	ctx := context.Background()
	r1, err := port.LockShared(ctx, "/srv/uno", profileLockName)
	if err != nil {
		t.Fatal(err)
	}
	defer r1()
	quick, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	r2, err := port.LockShared(quick, "/srv/dos", profileLockName)
	if err != nil {
		t.Fatalf("la otra raíz no debía esperar: %v", err)
	}
	r2()

	waiting, cancelWait := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := port.LockShared(waiting, "/srv/uno", profileLockName)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("la misma raíz no esperó: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	cancelWait()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("espera cancelada = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("la espera no terminó al cancelar el contexto")
	}
}

// Con --here, el candado del workspace se suelta antes de conectar la
// terminal: el AttachStep corre con el candado libre.
func TestOpenHereReleasesLockBeforeAttach(t *testing.T) {
	fx := setupOpenFixture(t, "", "", "")
	if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var deps openDeps
	freeAtAttach := false
	hostApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		if hasStep(p, plan.KindAttach) {
			release, err := deps.localTarget().LockWorkspace(testProject)
			if err == nil {
				freeAtAttach = true
				release()
			}
		}
		return nil
	}}
	deps = makeTestDeps(fx, &openRecordingApplier{}, hostApp)
	deps.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{} }
	if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps); err != nil {
		t.Fatalf("openAt --here: %v", err)
	}
	if !freeAtAttach {
		t.Fatal("el candado del workspace seguía tomado al conectar la terminal")
	}
}

// openFormatFixture es un workspace listo para abrir con --here.
func openFormatFixture(t *testing.T) (openFixture, *openRecordingApplier, openDeps) {
	t.Helper()
	fx := setupOpenFixture(t, "", "", "")
	if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	targetApp := &openRecordingApplier{}
	deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
	deps.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{} }
	return fx, targetApp, deps
}

// Spec targets, «Formato de la raíz del target», en la máquina actual.
func TestOpenRootFormat(t *testing.T) {
	for name, c := range map[string]struct{ content, code string }{
		"Raíz de una versión más nueva": {"format = 3\n", "target.format_unsupported"},
		"Declaración inválida":          {"format = \"uno\"\n", "target.format_invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			fx, targetApp, deps := openFormatFixture(t)
			decl := filepath.Join(fx.rootDir, "yoby.toml")
			if err := os.WriteFile(decl, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps)
			requireCode(t, err, c.code, CategoryGeneral)
			if len(targetApp.plans) != 0 {
				t.Errorf("no debía aplicar nada: %d planes", len(targetApp.plans))
			}
			if got, _ := os.ReadFile(decl); string(got) != c.content {
				t.Errorf("la declaración cambió: %q", got)
			}
		})
	}
	t.Run("Raíz anterior a la declaración", func(t *testing.T) {
		fx, targetApp, deps := openFormatFixture(t)
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		// Se trata como formato 1 y la preparación escribe la declaración.
		want := target.RootFormatStep(fx.rootDir)
		found := false
		for _, p := range targetApp.plans {
			for _, s := range p.Steps {
				if s == plan.Step(want) {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("la preparación debía declarar el formato de la raíz")
		}
	})
}

// Dos procesos que crean la raíz a la vez escriben la declaración una sola
// vez y ninguno falla; una declaración que ya existe no se reemplaza.
func TestRootFormatConcurrentCreation(t *testing.T) {
	for i := 0; i < 20; i++ {
		root := filepath.Join(t.TempDir(), "yoby")
		p := plan.Plan{Steps: []plan.Step{plan.MkdirStep{Path: root, Perm: 0o700}, target.RootFormatStep(root)}}
		errs := make(chan error, 2)
		for j := 0; j < 2; j++ {
			go func() { errs <- local.NewExecutor().Apply(context.Background(), p) }()
		}
		for j := 0; j < 2; j++ {
			if err := <-errs; err != nil {
				t.Fatalf("creación concurrente: %v", err)
			}
		}
		data, err := os.ReadFile(target.RootFormatPath(root))
		if err != nil {
			t.Fatal(err)
		}
		if f, err := target.ParseRootFormat(data); err != nil || f != target.InitialRootFormat {
			t.Fatalf("declaración = %q: %d, %v", data, f, err)
		}
	}
	root := t.TempDir()
	other := "format = 1\n# escrita por otro proceso\n"
	if err := os.WriteFile(target.RootFormatPath(root), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := local.NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{target.RootFormatStep(root)}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target.RootFormatPath(root)); string(got) != other {
		t.Fatalf("se reemplazó la declaración: %q", got)
	}
	// Un plan que falla después de escribirla la retira al deshacer.
	fresh := filepath.Join(t.TempDir(), "yoby")
	failing := plan.Plan{Steps: []plan.Step{plan.MkdirStep{Path: fresh, Perm: 0o700}, target.RootFormatStep(fresh),
		plan.MkdirStep{Path: filepath.Join(fresh, "a", "b"), Perm: 0o700, Exclusive: true}, plan.MkdirStep{Path: filepath.Join(fresh, "a", "b"), Perm: 0o700, Exclusive: true}}}
	if err := local.NewExecutor().Apply(context.Background(), failing); err == nil {
		t.Fatal("el plan debía fallar")
	}
	if _, err := os.Stat(target.RootFormatPath(fresh)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("la declaración debía retirarse al deshacer: %v", err)
	}
}

// agentFixture es api-fix con su repositorio por clonar y llaves declaradas,
// y un segundo workspace, api-otro, del mismo perfil.
func agentOpenFixture(t *testing.T) openFixture {
	t.Helper()
	keyFile := filepath.Join(t.TempDir(), "fake_key")
	if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	fx := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+keyFile+"\"]\n", "", "")
	if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, fx, map[string]string{
		"workspaces/api-otro.toml": "id = \"api-otro\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
	})
	return fx
}

func agentDirOf(fx openFixture) string {
	return filepath.Join(fx.rootDir, "user", "ssh-agents", "cliente")
}

// Diseño, decisiones 6 y 8: la exclusión del workspace va antes de observar
// y antes del candado del agente.
func TestOpenWorkspaceExclusionFirst(t *testing.T) {
	t.Run("un segundo open falla con workspace.busy sin esperar al agente", func(t *testing.T) {
		fx := agentOpenFixture(t)
		targetApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
		ws, err := acquireWorkspaceLock(deps.workspaceLockBase, testProject, os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		defer releaseWorkspaceLock(ws)
		releaseAgent, err := acquireSharedLock(context.Background(), deps.workspaceLockBase, agentDirOf(fx), agentLockName, os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		defer releaseWorkspaceLock(releaseAgent)
		observed := false
		deps.agentIsReady = func(context.Context, string) (bool, error) { observed = true; return false, nil }
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err = openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "workspace.busy", CategoryGeneral)
		if observed || len(targetApp.plans) != 0 {
			t.Errorf("no debía observar el agente ni aplicar nada: observado %v, %d planes", observed, len(targetApp.plans))
		}
	})

	t.Run("el workspace desaparece del catálogo antes de la exclusión", func(t *testing.T) {
		fx := agentOpenFixture(t)
		targetApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
		docker := 0
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			docker++
			return nil, nil
		}
		openBeforeLockHook = func() {
			if err := os.Remove(filepath.Join(fx.catalogDir, "workspaces", "api-fix.toml")); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(func() { openBeforeLockHook = nil })
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "workspace.not_found", CategoryGeneral)
		if len(targetApp.plans) != 0 || docker != 0 {
			t.Errorf("sin clones ni Compose: %d planes, %d consultas a Docker", len(targetApp.plans), docker)
		}
		if _, err := os.Stat(fx.wsDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía crearse la carpeta del workspace: %v", err)
		}
	})
}

// hostAgentTest es el agente del host con el ejecutor real y una carpeta de
// ejecución corta.
func hostAgentTest(t *testing.T) agentPlace {
	t.Helper()
	run, err := os.MkdirTemp("", "yb-run-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	a := newHostAgent(local.NewExecutor(), filepath.Join(run, "locks"), run, catalogID(t, "cliente"), local.AgentIsReady)
	if want := filepath.Join(run, "yoby", "agents", "cliente"); a.dir != want {
		t.Fatalf("carpeta del agente = %s, esperaba %s", a.dir, want)
	}
	t.Cleanup(func() { _ = a.stop(context.Background()) })
	return a
}

// Spec identidades, «Agente del perfil para un target remoto» y «Agente
// temporal»: la sesión con que clonan `workspace create` y `lane open`.
func TestTemporaryAgentSession(t *testing.T) {
	ctx := context.Background()

	t.Run("el cierre detiene el agente que arrancó la sesión", func(t *testing.T) {
		a := hostAgentTest(t)
		key := generateSSHKey(t, t.TempDir(), "cliente")
		s, err := a.startTemporary(ctx, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		if s.SocketPath != filepath.Join(a.dir, "agent-local.sock") || !local.AgentIsAlive(ctx, s.SocketPath) {
			t.Fatalf("el agente debía vivir en %s: %+v", a.dir, s)
		}
		if agentReady(s.SocketPath) {
			t.Error("un agente temporal nunca queda listo para otro comando")
		}
		if _, err := os.Lstat(filepath.Join(a.dir, "agent.sock")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("una sesión temporal no crea el selector: %v", err)
		}
		// El candado de la carpeta del agente queda tomado mientras dura.
		lctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		if release, err := a.lock(lctx); err == nil {
			release()
			t.Fatal("el candado del agente debía estar tomado durante la sesión")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if local.AgentIsAlive(ctx, s.SocketPath) {
			t.Fatal("el cierre debía detener el agente temporal")
		}
		release, err := a.lock(ctx)
		if err != nil {
			t.Fatalf("el cierre debía soltar el candado: %v", err)
		}
		release()
	})

	t.Run("Dos clonados del mismo perfil a la vez", func(t *testing.T) {
		a := hostAgentTest(t)
		key := generateSSHKey(t, t.TempDir(), "cliente")
		first, err := a.startTemporary(ctx, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		type result struct {
			s   *agentSession
			err error
		}
		started := make(chan result, 1)
		go func() {
			s, err := a.startTemporary(ctx, []string{key})
			started <- result{s, err}
		}()
		select {
		case <-started:
			t.Fatal("el segundo no debía usar el agente mientras el primero clona")
		case <-time.After(300 * time.Millisecond):
		}
		if !local.AgentIsAlive(ctx, first.SocketPath) {
			t.Fatal("el agente del primero debía seguir vivo")
		}
		if err := first.Close(); err != nil {
			t.Fatal(err)
		}
		second := <-started
		if second.err != nil {
			t.Fatalf("el segundo debía terminar bien: %v", second.err)
		}
		if !local.AgentIsAlive(ctx, second.s.SocketPath) {
			t.Fatal("el segundo debía tener su agente")
		}
		if err := second.s.Close(); err != nil {
			t.Fatal(err)
		}
		if local.AgentIsAlive(ctx, second.s.SocketPath) {
			t.Fatal("al terminar los dos no debía quedar el agente que yoby arrancó")
		}
	})

	t.Run("un agente listo se reutiliza y sigue en marcha", func(t *testing.T) {
		a := hostAgentTest(t)
		key := generateSSHKey(t, t.TempDir(), "cliente")
		if started, err := a.ensure(ctx, []string{key}, nil); err != nil || !started {
			t.Fatalf("ensure = %v, %v", started, err)
		}
		s, err := a.startTemporary(ctx, []string{"/no/se/usa"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if !agentReady(a.socket()) {
			t.Error("el agente que no arrancó la sesión debía seguir en marcha")
		}
	})

	t.Run("un ssh-add que falla detiene el agente", func(t *testing.T) {
		a := hostAgentTest(t)
		bad := filepath.Join(t.TempDir(), "rota")
		if err := os.WriteFile(bad, []byte("no es una llave"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := a.startTemporary(ctx, []string{bad})
		var stepErr *local.StepError
		if !errors.As(err, &stepErr) || stepErr.Step.Kind() != plan.KindAgentAddKey {
			t.Fatalf("debía fallar ssh-add: %v", err)
		}
		if local.AgentIsAlive(ctx, a.socket()) {
			t.Fatal("el agente debía detenerse")
		}
		if _, err := os.Lstat(a.socket()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía quedar el socket: %v", err)
		}
		release, err := a.lock(ctx)
		if err != nil {
			t.Fatalf("el fallo debía soltar el candado: %v", err)
		}
		release()
	})

	t.Run("socket del host de más de 107 bytes", func(t *testing.T) {
		runtimeDir := "/run/" + strings.Repeat("x", 90)
		a := newHostAgent(local.NewExecutor(), t.TempDir(), runtimeDir, catalogID(t, "cliente"), local.AgentIsReady)
		_, err := a.startTemporary(ctx, nil)
		requireCode(t, err, "identity.socket_path_too_long", CategoryGeneral)
		if !strings.Contains(err.Error(), runtimeDir) || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
			t.Errorf("debía indicar la ruta y sugerir XDG_RUNTIME_DIR: %v", err)
		}
	})
}

// stubRemoteDialDown simula un servidor apagado: la conexión falla sin
// ejecutar el ssh real.
func stubRemoteDialDown(t *testing.T) {
	t.Helper()
	remoteDial = func(_ context.Context, r target.Resolved) (*remoteTarget, error) {
		return nil, NewError(CategoryGeneral, "target.ssh_failed",
			fmt.Sprintf("falló la conexión SSH con el target %s\nssh: connect to host %s port 22: Connection refused", r.SSH, r.SSH))
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
}

// dockerlessKinds son los pasos que en los tests remotos no se ejecutan: los
// de Docker del target.
var dockerlessKinds = map[plan.StepKind]bool{
	plan.KindComposeUp: true, plan.KindExec: true, plan.KindMiseLock: true,
	plan.KindImagePull: true, plan.KindContainerRemove: true, plan.KindImageRemove: true,
	plan.KindContainerStop: true, plan.KindNetworkRemove: true,
	plan.KindComposeServiceUp: true, plan.KindVolumeRemove: true,
}

func dockerless(p plan.Plan) plan.Plan {
	keep := func(steps []plan.Step) []plan.Step {
		var out []plan.Step
		for _, s := range steps {
			if !dockerlessKinds[s.Kind()] {
				out = append(out, s)
			}
		}
		return out
	}
	return plan.Plan{Steps: keep(p.Steps), AlwaysSteps: keep(p.AlwaysSteps)}
}

// serverApplier es el aplicador del target en los tests remotos: anota cada
// plan y lo aplica de verdad, sin los pasos de Docker.
type serverApplier struct {
	real  *local.Executor
	mu    sync.Mutex
	plans []plan.Plan
	// onCompose corre al aplicar el plan que levanta Compose.
	onCompose func()
	// onApply, si no es nil, corre antes de aplicar cada plan sin retener.
	onApply func(p plan.Plan)
}

func (a *serverApplier) record(p plan.Plan) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.plans = append(a.plans, p)
}

func (a *serverApplier) Apply(ctx context.Context, p plan.Plan) error {
	a.record(p)
	if a.onApply != nil {
		a.onApply(p)
	}
	if a.onCompose != nil && hasStep(p, plan.KindComposeUp) {
		a.onCompose()
	}
	return a.real.Apply(ctx, dockerless(p))
}

func (a *serverApplier) ApplyRetained(ctx context.Context, p plan.Plan) (*local.Retained, error) {
	a.record(p)
	return a.real.ApplyRetained(ctx, dockerless(p))
}

func (a *serverApplier) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.plans)
}

// remoteOpenEnv es api-fix en el target remoto «remoto» (alias srv-remoto,
// raíz ~/yoby), con un servidor del target en el proceso, su propio home y
// Docker simulado, y el `ssh -t` del attach reemplazado.
type remoteOpenEnv struct {
	fx                  openFixture
	deps                openDeps
	host                *openRecordingApplier
	srv                 *serverApplier
	srvDeps             openDeps
	port                *hookPort
	conn                *remoteConn
	fwd                 *forwardRunner
	targetHome, rootDir string
	wsDir               string
	dials               int
	attachArgs          [][]string
	attachErr           error
	onAttach            func()
	// pub publica el agente de las ventanas; sessions son las sesiones que
	// corren los próximos attach (attach_agent_test.go).
	pub      *publishRunner
	sessions chan func()
}

func newRemoteOpenEnv(t *testing.T, projectTOML, branch string) *remoteOpenEnv {
	t.Helper()
	keyFile := filepath.Join(t.TempDir(), "fake_key")
	if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	fx := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+keyFile+"\"]\n", projectTOML, "")
	run, err := os.MkdirTemp("", "yb-run-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	t.Setenv("XDG_RUNTIME_DIR", run)
	wsTOML := "id = \"api-fix\"\nproject = \"api\"\ntarget = \"remoto\"\nidentity = \"cliente\"\n"
	if branch != "" {
		wsTOML += "branch = \"" + branch + "\"\n"
	}
	writeCatalog(t, fx, map[string]string{
		"targets/remoto.toml":     "id = \"remoto\"\nssh = \"srv-remoto\"\nroot = \"~/yoby\"\n",
		"workspaces/api-fix.toml": wsTOML,
	})
	// Corto: la carpeta del agente del target lleva sockets Unix.
	targetHome, err := os.MkdirTemp("", "yb-tgt-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(targetHome) })
	e := &remoteOpenEnv{
		sessions: make(chan func(), 8),
		fx:       fx, host: &openRecordingApplier{}, srv: &serverApplier{real: local.NewExecutor()},
		fwd: &forwardRunner{}, targetHome: targetHome, rootDir: filepath.Join(targetHome, "yoby"),
	}
	e.wsDir = filepath.Join(e.rootDir, "workspaces", "api-fix")
	e.deps = makeTestDeps(fx, &openRecordingApplier{}, e.host)
	e.deps.workspaceLockBase = filepath.Join(run, "host-locks")
	e.deps.hostApplier = windowApplier{e.host, e.deps.workspaceLockBase}
	srvFx := fx
	srvFx.rootDir, srvFx.wsDir = e.rootDir, e.wsDir
	e.srvDeps = makeTestDeps(srvFx, e.srv, nil)
	e.srvDeps.workspaceLockBase = filepath.Join(run, "target-locks")
	e.pub = &publishRunner{lockBase: e.srvDeps.workspaceLockBase}
	lt := e.srvDeps.localTarget()
	lt.info = targetInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, UID: 1000, GID: 1000, Home: targetHome}
	e.port = &hookPort{localTarget: lt}
	remoteDial = func(_ context.Context, r target.Resolved) (*remoteTarget, error) {
		e.dials++
		e.conn = connectRemote(t, e.port)
		conn := e.conn
		rt := conn.port
		rt.alias, rt.copyPath, rt.runner = r.SSH, "/home/u/.cache/yoby/bin/yoby-ab", &relayAwareRunner{Runner: e.fwd, uid: e.port.info.UID}
		rt.publishRunner = e.pub
		var once sync.Once
		rt.closeConn = func() error {
			once.Do(func() {
				_ = conn.toSrv.Close()
				<-conn.done
			})
			return nil
		}
		rt.attachRun = func(alias string, args []string) error {
			e.attachArgs = append(e.attachArgs, args)
			if e.onAttach != nil {
				e.onAttach()
			}
			select {
			case session := <-e.sessions:
				session()
			default:
			}
			return e.attachErr
		}
		return rt, nil
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	return e
}

// setDocker cambia el Docker simulado del target (el puerto ya armado).
func (e *remoteOpenEnv) setDocker(fn func(d *openDeps)) {
	fn(&e.srvDeps)
	lt := e.srvDeps.localTarget()
	lt.info = e.port.info
	e.port.localTarget = lt
}

func (e *remoteOpenEnv) open(t *testing.T, opts OpenOptions) (OpenResult, error) {
	t.Helper()
	if opts.Workspace == "" {
		opts.Workspace = "api-fix"
	}
	res, err := openAt(context.Background(), e.fx.catalogDir, e.fx.localFile, opts, e.deps)
	e.waitServer(t)
	return res, err
}

func (e *remoteOpenEnv) waitServer(t *testing.T) {
	t.Helper()
	if e.conn == nil {
		return
	}
	select {
	case <-e.conn.done:
	case <-time.After(10 * time.Second):
		t.Fatal("el servidor no terminó")
	}
}

// rootTree lista la raíz del target, para comprobar que no cambió.
func rootTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// Spec workspaces, «Abrir un workspace en un target remoto» y «Conectarse a
// un workspace de un target remoto»; spec targets, los escenarios de open.
func TestOpenRemote(t *testing.T) {
	bareProject := func(t *testing.T, url string) string {
		return "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"" + url + "\"\n"
	}

	t.Run("Abrir en un servidor: clona con el reenvío y abre la ventana en el host", func(t *testing.T) {
		bare := createBareRepo(t, t.TempDir(), "api")
		e := newRemoteOpenEnv(t, bareProject(t, bare), "fix/x")
		e.srv.onCompose = func() {
			if entries, _ := os.ReadDir(filepath.Join(e.srvDeps.workspaceLockBase, "fwd")); len(entries) != 0 {
				t.Errorf("el reenvío debía cerrarse antes de Compose: %v", entries)
			}
		}
		res, err := e.open(t, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Terminal != "kitty" || res.Container.ID != "cid-new" || !slices.Equal(res.ClonedRepos, []string{"api"}) {
			t.Errorf("resultado = %+v", res)
		}
		repo := filepath.Join(e.wsDir, "repositories", "api")
		if got := strings.TrimSpace(runGit(t, repo, "rev-parse", "--abbrev-ref", "HEAD")); got != "fix/x" {
			t.Errorf("la rama del workspace debía quedar: %q", got)
		}
		if _, err := os.Stat(filepath.Join(e.wsDir, ".yoby", "compose.json")); err != nil {
			t.Errorf("la configuración de Compose va en el target: %v", err)
		}
		if _, err := os.Stat(e.fx.wsDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("nada del workspace en la máquina actual: %v", err)
		}
		if entries, err := os.ReadDir(filepath.Join(e.rootDir, "user", "ssh-agents", "cliente")); err != nil || len(entries) != 0 {
			t.Errorf("la carpeta del agente del target se crea vacía: %v, %v", entries, err)
		}
		if len(e.fwd.cmds) != 1 {
			t.Errorf("el clonado debía usar un reenvío: %d", len(e.fwd.cmds))
		}
		if entries, _ := os.ReadDir(filepath.Join(e.srvDeps.workspaceLockBase, "fwd")); len(entries) != 0 {
			t.Errorf("no debía quedar la carpeta del reenvío: %v", entries)
		}
		// Git clona con el config SSH del reenvío.
		fwdPrefix := filepath.Join(e.srvDeps.workspaceLockBase, "fwd") + "/"
		cloned := false
		for _, p := range e.srv.plans {
			for _, st := range p.Steps {
				if c, ok := st.(plan.GitCloneStep); ok {
					cloned = true
					if !strings.Contains(fmt.Sprint(c.Env), fwdPrefix) {
						t.Errorf("el clon debía usar el entorno del reenvío (%s): %v", fwdPrefix, c.Env)
					}
				}
			}
		}
		if !cloned {
			t.Error("debía haber un clon")
		}
		// El clon va antes de Compose.
		cloneAt, composeAt := -1, -1
		for i, p := range e.srv.plans {
			if hasStep(p, plan.KindGitClone) && cloneAt < 0 {
				cloneAt = i
			}
			if hasStep(p, plan.KindComposeUp) {
				composeAt = i
			}
		}
		if cloneAt < 0 || composeAt < cloneAt {
			t.Errorf("el clonado debía ir antes de Compose: clon %d, compose %d", cloneAt, composeAt)
		}
		// La ventana ejecuta `yoby attach api-fix` en el host.
		if len(e.host.plans) == 0 || !hasStep(e.host.plans[len(e.host.plans)-1], plan.KindTerminalLaunch) {
			t.Errorf("la ventana se abre en el host: %+v", e.host.plans)
		}
		if len(e.attachArgs) != 0 {
			t.Errorf("sin --here no hay ssh -t: %v", e.attachArgs)
		}
	})

	t.Run("Abrir en la terminal actual: ssh -t sin la conexión ni la exclusión", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		e.onAttach = func() {
			select {
			case <-e.conn.done:
			default:
				t.Error("la conexión del protocolo debía cerrarse antes del attach")
			}
			f, err := acquireWorkspaceLock(e.srvDeps.workspaceLockBase, testProject, os.Getuid())
			if err != nil {
				t.Errorf("la exclusión del workspace debía soltarse antes del attach: %v", err)
				return
			}
			releaseWorkspaceLock(f)
		}
		// Spec workspaces, «Entorno de la terminal en la sesión», escenario
		// «Target remoto»: los valores se leen en el host y viajan en el paso.
		terminal := workspace.ParseTerminalEnv("xterm-ghostty", "truecolor")
		e.deps.terminalEnv = func() workspace.TerminalEnv { return terminal }
		if _, err := e.open(t, OpenOptions{Here: true}); err != nil {
			t.Fatal(err)
		}
		if len(e.attachArgs) != 1 {
			t.Fatalf("un ssh -t: %v", e.attachArgs)
		}
		step := workspace.PlanAttach("cid-new", catalogID(t, "api-fix"), apiProject(t, e), false, terminal).Steps[0].(plan.AttachStep)
		if step.Env["TERM"] != "xterm-ghostty" || step.Env["COLORTERM"] != "truecolor" {
			t.Fatalf("Env del paso = %v", step.Env)
		}
		if got := decodeRemoteAttach(t, e.attachArgs[0]); got.Env["TERM"] != "xterm-ghostty" || got.Env["COLORTERM"] != "truecolor" {
			t.Errorf("Env recibido en el target = %v", got.Env)
		}
		enc, err := encodeAttachStep(step)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := remote.AttachArgs("srv-remoto", "/home/u/.cache/yoby/bin/yoby-ab", TargetAttachHiddenSubcommand, enc)
		if !slices.Equal(e.attachArgs[0], want) {
			t.Errorf("args = %q\nwant %q", e.attachArgs[0], want)
		}
		if len(e.fwd.cmds) != 0 {
			t.Errorf("sin repos que clonar no hay reenvío")
		}
	})

	t.Run("Conectarse a un servidor y los códigos del ssh -t", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  error
			code string
		}{
			{"código 0", nil, ""},
			{"255 de SSH", &remote.Error{Kind: remote.ErrSSHFailed, Message: "falló la conexión SSH con el target srv-remoto"}, "target.ssh_failed"},
			{"255 del paso, que la copia devuelve como 1", &remote.AttachExitError{Code: 1}, "workspace.attach_failed"},
			{"otro código", &remote.AttachExitError{Code: 2}, "workspace.attach_failed"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newRemoteOpenEnv(t, "", "")
				e.attachErr = tc.err
				e.setDocker(func(d *openDeps) {
					d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{projectContainer("cid-ready", true, "healthy")})
				})
				_, err := attachAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix"}, e.deps)
				e.waitServer(t)
				if tc.code == "" {
					if err != nil {
						t.Fatal(err)
					}
				} else {
					requireCode(t, err, tc.code, CategoryGeneral)
					if ae := (*remote.AttachExitError)(nil); errors.As(tc.err, &ae) && !strings.Contains(err.Error(), fmt.Sprintf("código %d", ae.Code)) {
						t.Errorf("el mensaje debía dar el código: %v", err)
					}
				}
				if len(e.attachArgs) != 1 || e.attachArgs[0][0] != "-t" {
					t.Errorf("args = %v", e.attachArgs)
				}
			})
		}
	})

	t.Run("Contenedor detenido en el servidor", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{projectContainer("cid", false, "")})
		})
		_, err := attachAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix"}, e.deps)
		e.waitServer(t)
		requireCode(t, err, "workspace.not_running", CategoryGeneral)
		if len(e.attachArgs) != 0 {
			t.Errorf("no debía conectarse")
		}
	})

	t.Run("Docker no disponible en el servidor: la raíz no cambia", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		if err := os.MkdirAll(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		before := rootTree(t, e.rootDir)
		e.setDocker(func(d *openDeps) { d.dockerCheck = func(context.Context) error { return local.ErrDockerUnavailable } })
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		if after := rootTree(t, e.rootDir); !slices.Equal(before, after) {
			t.Errorf("la raíz cambió:\nantes %v\ndespués %v", before, after)
		}
	})

	t.Run("Corte durante una consulta a Docker", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
				e.conn.cut()
				return nil, errors.New("docker ps: la consulta no terminó")
			}
		})
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
	})

	t.Run("Corte al comparar el montaje del contenedor: no es un contenedor ajeno", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{projectContainer("cid", true, "healthy")})
		})
		e.port.beforeMountQuery = func(op string) {
			if op == "mount" {
				e.conn.cut()
			}
		}
		_, err := attachAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix"}, e.deps)
		e.waitServer(t)
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
	})

	t.Run("Corte al comparar el montaje de las lanes: sin diagnóstico de montaje", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		container := projectContainer("cid", true, "healthy")
		container.Mounts = []local.ContainerMount{{Type: "bind", Source: filepath.Join(e.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true}}
		if err := os.MkdirAll(filepath.Join(e.wsDir, "lanes"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"mount", "dir"} {
			conn := connectRemote(t, e.port)
			e.port.beforeMountQuery = func(got string) {
				if got == op {
					conn.cut()
				}
			}
			deps := e.srvDeps
			deps.target = conn.port
			wsID, _ := catalog.ParseID("api-fix")
			err := checkLanesMount(context.Background(), deps, container, e.wsDir, wsID)
			requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		}
	})

	t.Run("Primera operación sobre una raíz incompatible", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		writeFixture(t, filepath.Join(e.rootDir, "yoby.toml"), "format = 3\n", 0o600)
		before := rootTree(t, e.rootDir)
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "target.format_unsupported", CategoryGeneral)
		if after := rootTree(t, e.rootDir); !slices.Equal(before, after) {
			t.Errorf("la raíz cambió: %v", after)
		}
	})

	t.Run("Reapertura después de un create interrumpido: clona con la rama antes de Compose", func(t *testing.T) {
		bare := createBareRepo(t, t.TempDir(), "api")
		e := newRemoteOpenEnv(t, bareProject(t, bare), "fix/reabre")
		// Lo que dejó la limpieza que no pudo borrar la carpeta.
		writeFixture(t, filepath.Join(e.wsDir, "ajeno"), "lo que el usuario dejó", 0o600)
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := e.open(t, OpenOptions{}); err != nil {
			t.Fatal(err)
		}
		repo := filepath.Join(e.wsDir, "repositories", "api")
		if got := strings.TrimSpace(runGit(t, repo, "rev-parse", "--abbrev-ref", "HEAD")); got != "fix/reabre" {
			t.Errorf("rama = %q", got)
		}
		if data, _ := os.ReadFile(filepath.Join(e.wsDir, "ajeno")); string(data) != "lo que el usuario dejó" {
			t.Errorf("lo ajeno debía conservarse: %q", data)
		}
	})

	t.Run("El reenvío se corta durante el clonado", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, createBareRepo(t, t.TempDir(), "api")), "")
		cut := filepath.Join(t.TempDir(), "cortar")
		e.fwd.env = []string{"YOBY_TEST_FORWARD_CUT_FILE=" + cut}
		e.port.beforeClone = func(ctx context.Context) error {
			writeFixture(t, cut, "", 0o600)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
			return errors.New("fatal: Could not read from remote repository")
		}
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !strings.Contains(err.Error(), "Broken pipe") || strings.Contains(err.Error(), "Could not read") {
			t.Errorf("debía informarse el corte del reenvío: %v", err)
		}
		for _, p := range e.srv.plans {
			if hasStep(p, plan.KindComposeUp) {
				t.Error("no debía levantar Compose")
			}
		}
		if entries, _ := os.ReadDir(filepath.Join(e.srvDeps.workspaceLockBase, "fwd")); len(entries) != 0 {
			t.Errorf("no debía quedar la carpeta del reenvío: %v", entries)
		}
	})

	t.Run("Corte al cerrar el reenvío: no sigue a Compose", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, createBareRepo(t, t.TempDir(), "api")), "")
		if err := os.MkdirAll(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		e.port.beforeRemoveForward = func() { e.conn.cut() }
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		for _, p := range e.srv.plans {
			if hasStep(p, plan.KindComposeUp) {
				t.Error("no debía levantar Compose después del corte")
			}
		}
		if entries, _ := os.ReadDir(filepath.Join(e.srvDeps.workspaceLockBase, "fwd")); len(entries) != 0 {
			t.Errorf("el servidor debía borrar la carpeta del reenvío al cerrar: %v", entries)
		}
	})

	t.Run("Origen relativo de un repositorio ya clonado: se abre", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, "../api.git"), "")
		if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := e.open(t, OpenOptions{}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Origen relativo de un repositorio que falta: falla sin Git", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, "../api.git"), "")
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
		for _, p := range e.srv.plans {
			if hasStep(p, plan.KindGitClone) {
				t.Error("no debía clonar")
			}
		}
		if len(e.fwd.cmds) != 0 {
			t.Error("no debía abrir el reenvío")
		}
	})

	t.Run("Una ruta y un file:// con %20 se resuelven en el target", func(t *testing.T) {
		// Sin t.TempDir(): su nombre sale del test y tiene un %20 propio.
		dir, err := os.MkdirTemp("", "yb-pct-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		seed := func(name, text string) string {
			bare := filepath.Join(dir, name)
			runGit(t, dir, "init", "--bare", bare)
			work := filepath.Join(t.TempDir(), "w")
			runGit(t, dir, "clone", bare, work)
			writeFixture(t, filepath.Join(work, "ORIGEN"), text, 0o644)
			runGit(t, work, "add", "ORIGEN")
			runGit(t, work, "commit", "-m", text)
			runGit(t, work, "push", "origin", "HEAD")
			return bare
		}
		literal := seed("a%20b.git", "literal")
		seed("a b.git", "decodificado")
		proj := "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"uno\"\nurl = \"" + literal + "\"\n\n[[repositories]]\nname = \"dos\"\nurl = \"file://" + literal + "\"\n"
		e := newRemoteOpenEnv(t, proj, "")
		if _, err := e.open(t, OpenOptions{}); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"uno": "literal", "dos": "decodificado"} {
			data, err := os.ReadFile(filepath.Join(e.wsDir, "repositories", name, "ORIGEN"))
			if err != nil || string(data) != want {
				t.Errorf("%s debía venir de %s: %q, %v", name, want, data, err)
			}
		}
	})

	t.Run("Socket del host demasiado largo", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, createBareRepo(t, t.TempDir(), "api")), "")
		long := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
		if err := os.MkdirAll(long, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_RUNTIME_DIR", long)
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "identity.socket_path_too_long", CategoryGeneral)
		if !containsAll(err.Error(), long, "XDG_RUNTIME_DIR") || strings.Contains(err.Error(), "raíz") {
			t.Errorf("mensaje = %v", err)
		}
		if n := e.srv.count(); n != 0 {
			t.Errorf("no debía aplicar nada en el target: %d planes", n)
		}
	})

	t.Run("Socket del host demasiado largo y perfil sin llaves: primero el socket", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, createBareRepo(t, t.TempDir(), "api")), "")
		if err := os.WriteFile(e.fx.localFile, []byte("this_target = \"laptop\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		long := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
		if err := os.MkdirAll(long, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_RUNTIME_DIR", long)
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "identity.socket_path_too_long", CategoryGeneral)
	})

	t.Run("Raíz larga en un servidor", func(t *testing.T) {
		e := newRemoteOpenEnv(t, bareProject(t, createBareRepo(t, t.TempDir(), "api")), "")
		long := filepath.Join(e.targetHome, strings.Repeat("r", 100))
		writeCatalog(t, e.fx, map[string]string{"targets/remoto.toml": "id = \"remoto\"\nssh = \"srv-remoto\"\nroot = \"" + long + "\"\n"})
		e.wsDir = filepath.Join(long, "workspaces", "api-fix")
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = findSequence(e.wsDir, nil, []local.ContainerInfo{projectContainer("cid-new", true, "healthy")})
		})
		if _, err := e.open(t, OpenOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(e.wsDir, "repositories", "api")); err != nil {
			t.Errorf("el repositorio debía clonarse: %v", err)
		}
	})

	t.Run("Abrir desde la laptop y en el servidor a la vez", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		f, err := acquireWorkspaceLock(e.srvDeps.workspaceLockBase, testProject, os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		defer releaseWorkspaceLock(f)
		_, err = e.open(t, OpenOptions{})
		requireCode(t, err, "workspace.busy", CategoryGeneral)
	})
}

func catalogID(t *testing.T, s string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func apiProject(t *testing.T, e *remoteOpenEnv) catalog.Project {
	t.Helper()
	cat, err := loadValidCatalog(e.fx.catalogDir)
	if err != nil {
		t.Fatal(err)
	}
	return cat.Projects()[catalogID(t, "api")]
}

// Diseño, decisión 7: un AttachStep con espacios y comillas llega igual a la
// copia del target a través de la shell de login.
func TestRemoteAttachStepArrivesIntact(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "paso")
	copyPath := filepath.Join(dir, "copia")
	if err := os.WriteFile(copyPath, []byte("#!/bin/sh\nprintf '%s' \"$2\" > "+out+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	step := plan.AttachStep{
		Container: "cid", User: "yoby", WorkDir: "/workspace/mi repo",
		Env:         map[string]string{"SALUDO": `hola "mundo" y 'todos' $HOME \n`},
		SessionName: "api fix",
	}
	var captured []string
	rt := &remoteTarget{alias: "srv", copyPath: copyPath, attachRun: func(_ string, args []string) error {
		captured = args
		return exec.Command("sh", "-c", args[len(args)-1]).Run()
	}}
	if err := rt.attach(plan.Plan{Steps: []plan.Step{step}}); err != nil {
		t.Fatal(err)
	}
	if len(captured) == 0 || captured[0] != "-t" {
		t.Fatalf("args = %q", captured)
	}
	encoded, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	rec := &openRecordingApplier{}
	if err := targetAttach(context.Background(), string(encoded), rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.plans) != 1 || !reflect.DeepEqual(rec.plans[0].Steps[0], step) {
		t.Fatalf("llegó %+v, se envió %+v", rec.plans, step)
	}
}

// Spec targets, «Motor de Docker soportado»: rootless o Podman, en la
// máquina actual y en un servidor, fallan sin crear ningún contenedor.
func TestOpenUnsupportedEngine(t *testing.T) {
	unsupported := fmt.Errorf("%w: Docker corre en modo rootless", local.ErrDockerUnsupportedEngine)
	noCompose := func(t *testing.T, plans []plan.Plan) {
		t.Helper()
		for _, p := range plans {
			if hasStep(p, plan.KindComposeUp) {
				t.Error("no debía levantar ningún contenedor")
			}
		}
	}
	t.Run("en la máquina actual", func(t *testing.T) {
		fx := readyFixture(t)
		target := &openRecordingApplier{}
		deps := makeTestDeps(fx, target, &openRecordingApplier{})
		deps.dockerCheck = func(context.Context) error { return unsupported }
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "docker.unsupported_engine", CategoryGeneral)
		noCompose(t, target.plans)
	})
	t.Run("en un servidor", func(t *testing.T) {
		e := newRemoteOpenEnv(t, "", "")
		e.setDocker(func(d *openDeps) { d.dockerCheck = func(context.Context) error { return unsupported } })
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "docker.unsupported_engine", CategoryGeneral)
		noCompose(t, e.srv.plans)
		if !strings.Contains(err.Error(), "rootless") {
			t.Errorf("el mensaje debía decir el motor: %v", err)
		}
	})
}

// --- Configuración de zellij del perfil (spec experiencia, ADR-0025).

// profileZellijFiles es un perfil que despliega su propia configuración de
// zellij como reemplazo completo.
var profileZellijFiles = map[string]string{
	"profile/config.toml":       "[dotfiles]\n\"~/.config/zellij/config.kdl\" = { source = \"zellij/config.kdl\" }\n",
	"profile/zellij/config.kdl": "default_shell \"fish\"\n",
}

// profileZellijEnv es el Env del AttachStep del workspace con la
// configuración de zellij del perfil.
var profileZellijEnv = map[string]string{"ZELLIJ_CONFIG_FILE": "/home/yoby/.config/zellij/config.kdl"}

func TestProfileZellijConfigAttach(t *testing.T) {
	wantStep := func(container string, env map[string]string) []plan.Step {
		return []plan.Step{plan.AttachStep{
			Container: container, User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix", Env: env,
		}}
	}

	t.Run("local: open --here crea la sesión con la configuración del perfil", func(t *testing.T) {
		fx := readyFixture(t)
		writeCatalog(t, fx, profileZellijFiles)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.dockerFindContainers = findSequence(fx.wsDir,
			[]local.ContainerInfo{projectContainer("cid-ready", true, "healthy")},
			[]local.ContainerInfo{projectContainer("cid-ready", true, "healthy")},
		)
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps); err != nil {
			t.Fatalf("openAt --here: %v", err)
		}
		if len(hostApp.plans) != 1 || !reflect.DeepEqual(hostApp.plans[0].Steps, wantStep("cid-ready", profileZellijEnv)) {
			t.Fatalf("plan del host = %#v", hostApp.plans)
		}
	})

	t.Run("local: attach con la configuración del perfil, y sin ella cuando el perfil deja de declararla", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		writeCatalog(t, fx, profileZellijFiles)
		attach := func() []plan.Plan {
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
			deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{projectContainer("cid-ready", true, "healthy")})
			if _, err := attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps); err != nil {
				t.Fatalf("attachAt: %v", err)
			}
			return hostApp.plans
		}
		if plans := attach(); len(plans) != 1 || !reflect.DeepEqual(plans[0].Steps, wantStep("cid-ready", profileZellijEnv)) {
			t.Fatalf("con configuración propia, plan = %#v", plans)
		}
		// Escenario «Perfil que deja de declararla»: lo decide el perfil del
		// catálogo, no lo que quedó en el home del contenedor.
		writeCatalog(t, fx, map[string]string{"profile/config.toml": "[tools]\n"})
		if plans := attach(); len(plans) != 1 || !reflect.DeepEqual(plans[0].Steps, wantStep("cid-ready", nil)) {
			t.Fatalf("sin configuración propia, plan = %#v", plans)
		}
	})

	t.Run("remoto: open --here y attach llevan ZELLIJ_CONFIG_FILE en el paso del ssh -t", func(t *testing.T) {
		wantArgs := func(t *testing.T, container string) []string {
			t.Helper()
			enc, err := encodeAttachStep(wantStep(container, profileZellijEnv)[0].(plan.AttachStep))
			if err != nil {
				t.Fatal(err)
			}
			want, _ := remote.AttachArgs("srv-remoto", "/home/u/.cache/yoby/bin/yoby-ab", TargetAttachHiddenSubcommand, enc)
			return want
		}

		e := newRemoteOpenEnv(t, "", "")
		writeCatalog(t, e.fx, profileZellijFiles)
		if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(e.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := e.open(t, OpenOptions{Here: true}); err != nil {
			t.Fatal(err)
		}
		if len(e.attachArgs) != 1 || !slices.Equal(e.attachArgs[0], wantArgs(t, "cid-new")) {
			t.Fatalf("open --here: args = %q", e.attachArgs)
		}

		a := newRemoteOpenEnv(t, "", "")
		writeCatalog(t, a.fx, profileZellijFiles)
		a.setDocker(func(d *openDeps) {
			d.dockerFindContainers = findSequence(a.wsDir, []local.ContainerInfo{projectContainer("cid-ready", true, "healthy")})
		})
		_, err := attachAt(context.Background(), a.fx.catalogDir, a.fx.localFile, AttachOptions{Workspace: "api-fix"}, a.deps)
		a.waitServer(t)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.attachArgs) != 1 || !slices.Equal(a.attachArgs[0], wantArgs(t, "cid-ready")) {
			t.Fatalf("attach: args = %q", a.attachArgs)
		}
	})
}

const (
	envPersistTOML = "[persist]\n\"~/.local/share/prueba\" = \"user\"\n\"~/.config/gh\" = \"identity\"\n\"~/.local/state/prueba\" = \"workspace\"\n"
	envIdentityGit = "id = \"cliente\"\n[git]\nname = \"Ana Pérez\"\nemail = \"ana@cliente.com\"\n"
	envGitConfig   = "[user]\n\tname = \"Ana Pérez\"\n\temail = \"ana@cliente.com\"\n"
)

// envLabels es una experiencia con bases persistibles y la identidad de git.
func envLabels() map[string]string {
	return map[string]string{
		experience.ContractLabel:          experience.ContractVersion,
		experience.ToolsLabel:             "git,mise,zellij",
		experience.DotfilesLabel:          "~/.config/lazygit/config.yml",
		experience.RelativeWorktreesLabel: "true",
		experience.PersistBasesLabel:      "~/.config,~/.local/share,~/.local/state,~/.cache",
		experience.GitIdentityLabel:       "true",
	}
}

// publishedConfigHash lee la etiqueta yoby.config del compose.json publicado.
func publishedConfigHash(t *testing.T, wsDir string) string {
	t.Helper()
	data, err := os.ReadFile(workspace.ComposeFilePath(wsDir))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Labels map[string]string `json:"labels"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	hash := doc.Services[workspace.ComposeService].Labels[workspace.LabelConfig]
	if hash == "" {
		t.Fatal("compose.json sin yoby.config")
	}
	return hash
}

// requireEnvironment comprueba las carpetas persistentes de los tres niveles,
// creadas y publicadas como fuente de un montaje, y git/config.
func requireEnvironment(t *testing.T, rootDir, wsDir, gitConfig string) {
	t.Helper()
	compose, err := os.ReadFile(workspace.ComposeFilePath(wsDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		filepath.Join(rootDir, "user", "home", ".local", "share", "prueba"),
		filepath.Join(rootDir, "user", "identity-home", "cliente", ".config", "gh"),
		filepath.Join(wsDir, "home", ".local", "state", "prueba"),
	} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Errorf("falta la carpeta persistente %s: %v", dir, err)
		}
		if !strings.Contains(string(compose), `"source": "`+dir+`"`) {
			t.Errorf("compose.json no monta la carpeta persistente %s", dir)
		}
	}
	data, err := os.ReadFile(workspace.GitIdentityPath(wsDir))
	if err != nil || string(data) != gitConfig {
		t.Errorf("git/config = %q (%v), se esperaba %q", data, err, gitConfig)
	}
}

func hasStaleWarning(warnings []string) bool {
	for _, w := range warnings {
		if strings.Contains(w, "desactualizado") {
			return true
		}
	}
	return false
}

// Diseño, decisión 3: las dos fases de open reciben las mismas carpetas
// persistentes e identidad. Spec workspaces, «Declaración cambiada con el
// contenedor en marcha» y «Cambio sin recrear».
func TestOpenEnvironmentLocal(t *testing.T) {
	fx := readyFixture(t)
	writeCatalog(t, fx, map[string]string{
		"profile/yoby.toml":       envPersistTOML,
		"identities/cliente.toml": envIdentityGit,
	})
	realExec := local.NewExecutor()
	applier := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		return realExec.Apply(ctx, dockerless(p))
	}}
	deps := makeTestDeps(fx, applier, &openRecordingApplier{})
	deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return local.ImageInfo{Labels: envLabels()}, nil
	}
	open := func(t *testing.T) OpenResult {
		t.Helper()
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		return res
	}
	open(t)
	requireEnvironment(t, fx.rootDir, fx.wsDir, envGitConfig)

	// Con el contenedor creado con la configuración publicada, el hash de
	// PlanOpen coincide: no hay aviso.
	running := projectContainer("cid-new", true, "healthy")
	running.Labels[workspace.LabelConfig] = publishedConfigHash(t, fx.wsDir)
	deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{running})
	if res := open(t); hasStaleWarning(res.Warnings) {
		t.Errorf("el hash de PlanOpen debía ser el publicado: %v", res.Warnings)
	}

	// Cambiar solo el correo no da el aviso y reescribe git/config.
	writeCatalog(t, fx, map[string]string{"identities/cliente.toml": strings.Replace(envIdentityGit, "ana@cliente.com", "ana@nuevo.com", 1)})
	if res := open(t); hasStaleWarning(res.Warnings) {
		t.Errorf("cambiar el correo no debía dar el aviso: %v", res.Warnings)
	}
	requireEnvironment(t, fx.rootDir, fx.wsDir, strings.Replace(envGitConfig, "ana@cliente.com", "ana@nuevo.com", 1))

	// Agregar una carpeta persistente sí lo da.
	writeCatalog(t, fx, map[string]string{"profile/yoby.toml": envPersistTOML + "\"~/.cache/prueba\" = \"user\"\n"})
	if res := open(t); !hasStaleWarning(res.Warnings) {
		t.Errorf("agregar una carpeta persistente debía dar el aviso: %v", res.Warnings)
	}
}

// Lo mismo en un target remoto: la identidad se resuelve en el host y el
// archivo y las carpetas se crean en el target.
func TestOpenEnvironmentRemote(t *testing.T) {
	e := newRemoteOpenEnv(t, "", "")
	writeCatalog(t, e.fx, map[string]string{
		"profile/yoby.toml":       envPersistTOML,
		"identities/cliente.toml": envIdentityGit,
	})
	if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.setDocker(func(d *openDeps) {
		d.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: envLabels()}, nil
		}
	})
	if _, err := e.open(t, OpenOptions{}); err != nil {
		t.Fatalf("open remoto: %v", err)
	}
	requireEnvironment(t, e.rootDir, e.wsDir, envGitConfig)

	running := projectContainer("cid-new", true, "healthy")
	running.Labels[workspace.LabelConfig] = publishedConfigHash(t, e.wsDir)
	e.setDocker(func(d *openDeps) {
		d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{running})
	})
	res, err := e.open(t, OpenOptions{})
	if err != nil {
		t.Fatalf("segundo open remoto: %v", err)
	}
	if hasStaleWarning(res.Warnings) {
		t.Errorf("el hash de PlanOpen debía ser el publicado: %v", res.Warnings)
	}
}

// envOpenFixture es api-fix listo para abrir, con un aplicador que escribe
// de verdad (sin Docker) y la identidad global del host dada.
func envOpenFixture(t *testing.T, host local.HostGitIdentity, labels map[string]string) (openFixture, openDeps) {
	t.Helper()
	fx := readyFixture(t)
	realExec := local.NewExecutor()
	applier := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		return realExec.Apply(ctx, dockerless(p))
	}}
	deps := makeTestDeps(fx, applier, &openRecordingApplier{})
	deps.readHostGitIdentity = func(context.Context) (local.HostGitIdentity, error) { return host, nil }
	deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return local.ImageInfo{Labels: labels}, nil
	}
	return fx, deps
}

func gitIdentityWarnings(warnings []string) []string {
	var out []string
	for _, w := range warnings {
		if strings.Contains(w, "identidad de git") {
			out = append(out, w)
		}
	}
	return out
}

// Spec workspaces, «Origen de la identidad de git del workspace», «Identidad
// retirada» y «Experiencia que no incluye la identidad de git».
func TestOpenGitIdentity(t *testing.T) {
	host := local.HostGitIdentity{Name: "Yo", Email: "yo@personal.dev"}
	hostConfig := "[user]\n\tname = \"Yo\"\n\temail = \"yo@personal.dev\"\n"
	open := func(t *testing.T, fx openFixture, deps openDeps, opts OpenOptions) OpenResult {
		t.Helper()
		opts.Workspace = "api-fix"
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, opts, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		return res
	}
	gitConfig := func(t *testing.T, fx openFixture) string {
		t.Helper()
		data, err := os.ReadFile(workspace.GitIdentityPath(fx.wsDir))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	t.Run("el perfil de identidad gana sobre el host", func(t *testing.T) {
		fx, deps := envOpenFixture(t, host, envLabels())
		writeCatalog(t, fx, map[string]string{"identities/cliente.toml": envIdentityGit})
		res := open(t, fx, deps, OpenOptions{})
		if got := gitConfig(t, fx); got != envGitConfig {
			t.Errorf("git/config = %q, se esperaba %q", got, envGitConfig)
		}
		if w := gitIdentityWarnings(res.Warnings); len(w) != 0 {
			t.Errorf("con la etiqueta no debía avisar: %v", w)
		}
	})

	t.Run("la del host sin [git] en el perfil", func(t *testing.T) {
		fx, deps := envOpenFixture(t, host, envLabels())
		open(t, fx, deps, OpenOptions{})
		if got := gitConfig(t, fx); got != hostConfig {
			t.Errorf("git/config = %q, se esperaba %q", got, hostConfig)
		}
	})

	t.Run("sin ninguna: archivo vacío y sin aviso", func(t *testing.T) {
		labels := envLabels()
		delete(labels, experience.GitIdentityLabel)
		fx, deps := envOpenFixture(t, local.HostGitIdentity{}, labels)
		res := open(t, fx, deps, OpenOptions{})
		if got := gitConfig(t, fx); got != "" {
			t.Errorf("git/config = %q, se esperaba vacío", got)
		}
		if w := gitIdentityWarnings(res.Warnings); len(w) != 0 {
			t.Errorf("sin identidad no debía avisar: %v", w)
		}
	})

	t.Run("identidad retirada", func(t *testing.T) {
		fx, deps := envOpenFixture(t, local.HostGitIdentity{}, envLabels())
		writeCatalog(t, fx, map[string]string{"identities/cliente.toml": envIdentityGit})
		open(t, fx, deps, OpenOptions{})
		writeCatalog(t, fx, map[string]string{"identities/cliente.toml": "id = \"cliente\"\n"})
		open(t, fx, deps, OpenOptions{})
		if got := gitConfig(t, fx); got != "" {
			t.Errorf("git/config = %q, se esperaba vacío al retirar la identidad", got)
		}
	})

	t.Run("aviso con una experiencia sin la etiqueta", func(t *testing.T) {
		labels := envLabels()
		delete(labels, experience.GitIdentityLabel)
		fx, deps := envOpenFixture(t, host, labels)
		res := open(t, fx, deps, OpenOptions{})
		w := gitIdentityWarnings(res.Warnings)
		if len(w) != 1 || !strings.Contains(w[0], "no se aplica") || !strings.Contains(w[0], "`yoby experience upgrade api-fix`") {
			t.Errorf("aviso = %v", w)
		}
		if got := gitConfig(t, fx); got != hostConfig {
			t.Errorf("git/config se escribe igual: %q", got)
		}
	})

	t.Run("aviso con --here, en la salida de error antes de conectar", func(t *testing.T) {
		labels := envLabels()
		delete(labels, experience.GitIdentityLabel)
		fx, deps := envOpenFixture(t, host, labels)
		var progress strings.Builder
		var atAttach string
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindAttach) {
				atAttach = progress.String()
			}
			return nil
		}}
		open(t, fx, deps, OpenOptions{Here: true, Progress: &progress})
		if !strings.Contains(atAttach, "Aviso: la identidad de git de api-fix no se aplica") {
			t.Errorf("el aviso debía estar en la salida de error antes de conectar:\n%s", atAttach)
		}
	})

	t.Run("error del lector del host con --here, en la salida de error antes de conectar", func(t *testing.T) {
		fx, deps := envOpenFixture(t, local.HostGitIdentity{}, envLabels())
		deps.readHostGitIdentity = func(context.Context) (local.HostGitIdentity, error) {
			return local.HostGitIdentity{}, errors.New("bad config line 3")
		}
		var progress strings.Builder
		var atAttach string
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindAttach) {
				atAttach = progress.String()
			}
			return nil
		}}
		open(t, fx, deps, OpenOptions{Here: true, Progress: &progress})
		if !strings.Contains(atAttach, "Aviso: no se pudo leer la identidad global de git de esta máquina") || !strings.Contains(atAttach, "bad config line 3") {
			t.Errorf("el aviso debía estar en la salida de error antes de conectar:\n%s", atAttach)
		}
		if got := gitConfig(t, fx); got != "" {
			t.Errorf("git/config = %q, se esperaba vacío", got)
		}
	})

	t.Run("experiencia anterior conservada al recrear", func(t *testing.T) {
		withoutIdentity := map[string]string{
			experience.ContractLabel: experience.ContractVersion,
			experience.ToolsLabel:    "git,mise,zellij",
			experience.DotfilesLabel: "~/.config/lazygit/config.yml",
		}
		for _, identity := range []bool{true, false} {
			fx, deps := envOpenFixture(t, local.HostGitIdentity{}, envLabels())
			if identity {
				writeCatalog(t, fx, map[string]string{"identities/cliente.toml": envIdentityGit})
			}
			storeTestExperience(t, fx, testOtherExperienceID, "")
			deps.dockerImageDetails = func(_ context.Context, ref string) (local.ImageInfo, error) {
				if ref == testOtherExperienceID {
					return local.ImageInfo{Labels: withoutIdentity}, nil
				}
				return local.ImageInfo{Labels: envLabels()}, nil
			}
			res := open(t, fx, deps, OpenOptions{Recreate: true})
			compose, err := os.ReadFile(workspace.ComposeFilePath(fx.wsDir))
			if err != nil || !strings.Contains(string(compose), testOtherExperienceID) {
				t.Errorf("el contenedor nuevo debía usar la experiencia registrada: %v", err)
			}
			if w := gitIdentityWarnings(res.Warnings); len(w) != map[bool]int{true: 1, false: 0}[identity] {
				t.Errorf("identidad %v: avisos de identidad = %v", identity, w)
			}
		}
	})
}

// Spec workspaces, «Experiencia que no incluye la identidad de git» en un
// target remoto: la sugerencia repite el target.
func TestOpenRemoteGitIdentityWarningSuggestsTarget(t *testing.T) {
	e := newRemoteOpenEnv(t, "", "")
	writeCatalog(t, e.fx, map[string]string{"identities/cliente.toml": envIdentityGit})
	if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := e.open(t, OpenOptions{})
	if err != nil {
		t.Fatalf("open remoto: %v", err)
	}
	w := gitIdentityWarnings(res.Warnings)
	if len(w) != 1 || !strings.Contains(w[0], "`yoby experience upgrade api-fix --target remoto`") {
		t.Errorf("aviso = %v", w)
	}
	data, err := os.ReadFile(workspace.GitIdentityPath(e.wsDir))
	if err != nil || string(data) != envGitConfig {
		t.Errorf("git/config en el target = %q, %v", data, err)
	}
}

// Spec workspaces, «Entorno de la terminal en la sesión», escenario «Terminal
// con color real»: attach y open --here pasan TERM y COLORTERM a la conexión.
func TestAttachTerminalEnv(t *testing.T) {
	attachEnv := func(t *testing.T, plans []plan.Plan) map[string]string {
		t.Helper()
		for _, p := range plans {
			for _, s := range p.Steps {
				if a, ok := s.(plan.AttachStep); ok {
					return a.Env
				}
			}
		}
		t.Fatalf("no hubo paso de conexión: %+v", plans)
		return nil
	}
	terminal := func() workspace.TerminalEnv { return workspace.ParseTerminalEnv("xterm-kitty", "truecolor") }
	want := map[string]string{"TERM": "xterm-kitty", "COLORTERM": "truecolor"}

	t.Run("attach", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{projectContainer("cid-ok", true, "healthy")})
		deps.terminalEnv = terminal
		if _, err := attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatal(err)
		}
		if got := attachEnv(t, hostApp.plans); !reflect.DeepEqual(got, want) {
			t.Errorf("Env = %v, se esperaba %v", got, want)
		}
	})

	t.Run("open --here", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.dockerFindContainers = findSequence(fx.wsDir,
			[]local.ContainerInfo{projectContainer("cid-here", false, "")},
			[]local.ContainerInfo{projectContainer("cid-here", true, "healthy")},
		)
		deps.terminalEnv = terminal
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps); err != nil {
			t.Fatal(err)
		}
		if got := attachEnv(t, hostApp.plans); !reflect.DeepEqual(got, want) {
			t.Errorf("Env = %v, se esperaba %v", got, want)
		}
	})
}

// decodeRemoteAttach decodifica el paso que recibiría el yoby del target a
// partir de los argumentos reales de `ssh -t`, como lo hace targetAttach.
func decodeRemoteAttach(t *testing.T, sshArgs []string) plan.AttachStep {
	t.Helper()
	fields := strings.Fields(sshArgs[len(sshArgs)-1])
	encoded := strings.Trim(fields[len(fields)-1], "'")
	rec := &openRecordingApplier{}
	if err := targetAttach(context.Background(), encoded, rec); err != nil {
		t.Fatalf("decodificar el paso: %v", err)
	}
	if len(rec.plans) != 1 || len(rec.plans[0].Steps) != 1 {
		t.Fatalf("planes = %+v", rec.plans)
	}
	return rec.plans[0].Steps[0].(plan.AttachStep)
}

// Spec workspaces, «Entorno de la terminal en la sesión», escenario «Target
// remoto»: `yoby attach` de un workspace del servidor envía TERM y COLORTERM
// leídos en el host, y el yoby del target los recibe en el paso.
func TestRemoteAttachTerminalEnv(t *testing.T) {
	e := newRemoteOpenEnv(t, "", "")
	if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.setDocker(func(d *openDeps) {
		d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{projectContainer("cid-ok", true, "healthy")})
	})
	e.deps.terminalEnv = func() workspace.TerminalEnv { return workspace.ParseTerminalEnv("xterm-ghostty", "truecolor") }
	_, err := attachAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix"}, e.deps)
	e.waitServer(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.attachArgs) != 1 {
		t.Fatalf("un ssh -t: %v", e.attachArgs)
	}
	got := decodeRemoteAttach(t, e.attachArgs[0])
	if got.Env["TERM"] != "xterm-ghostty" || got.Env["COLORTERM"] != "truecolor" {
		t.Errorf("Env recibido en el target = %v", got.Env)
	}
}

// Spec workspaces, «Claves de los servidores Git del workspace», «Host que
// falta en el known_hosts del target» y «Claves aplicadas sin recrear».
func TestOpenKnownHosts(t *testing.T) {
	const keyA, keyB = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAfuCHKVTjquxvt6CM6tdG4SLp1Btn/nOeHHE5UOzRdf"
	known := func(t *testing.T, content string) {
		t.Helper()
		writeKnownHosts(t, content)
	}
	// container es el contenedor que quedó de la configuración publicada.
	run := func(t *testing.T, fx openFixture, published bool) (OpenResult, error) {
		t.Helper()
		container := projectContainer("cid", true, "healthy")
		if published {
			container.Labels[workspace.LabelConfig] = publishedConfigHash(t, fx.wsDir)
		}
		deps := makeTestDeps(fx, &serverApplier{real: local.NewExecutor()}, &openRecordingApplier{})
		deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{container})
		return openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
	}
	file := func(fx openFixture) string {
		data, _ := os.ReadFile(filepath.Join(fx.wsDir, "ssh", "known_hosts"))
		return string(data)
	}

	t.Run("solo los servidores del proyecto, y una clave nueva se aplica sin recrear", func(t *testing.T) {
		fx := readyFixture(t)
		known(t, "github.com,privado.example "+keyA+" nota\ngitlab.com "+keyB+"\n")
		if _, err := run(t, fx, false); err != nil {
			t.Fatal(err)
		}
		if got := file(fx); got != "github.com "+keyA+"\n" {
			t.Errorf("known_hosts = %q", got)
		}
		if conf, _ := os.ReadFile(filepath.Join(fx.wsDir, "ssh", "yoby.conf")); string(conf) != workspace.RenderSSHConfig() {
			t.Errorf("yoby.conf = %q", conf)
		}
		known(t, "github.com "+keyB+"\n")
		res, err := run(t, fx, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := file(fx); got != "github.com "+keyB+"\n" {
			t.Errorf("known_hosts después de cambiar la clave = %q", got)
		}
		if hasStaleWarning(res.Warnings) {
			t.Errorf("no debía avisar de un contenedor desactualizado: %q", res.Warnings)
		}
	})

	t.Run("host que falta sin nada que clonar: código 0 con aviso", func(t *testing.T) {
		fx := readyFixture(t)
		writeCatalog(t, fx, map[string]string{"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = \"ssh://git@git.cliente.com:2222/org/api.git\"\n"})
		res, err := run(t, fx, false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(res.Warnings, func(w string) bool {
			return strings.Contains(w, "[git.cliente.com]:2222") && strings.Contains(w, "ssh -p 2222 -T git@git.cliente.com")
		}) {
			t.Errorf("avisos = %q", res.Warnings)
		}
		if got := file(fx); got != "" {
			t.Errorf("known_hosts = %q, esperaba vacío", got)
		}
	})

	t.Run("host que falta con un clonado pendiente: falla el clonado", func(t *testing.T) {
		fx := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+clienteKey(t)+"\"]\n", "", "")
		// Un ssh que responde como el de verdad ante un host desconocido.
		bin := t.TempDir()
		writeFixture(t, filepath.Join(bin, "ssh"), "#!/bin/sh\necho 'Host key verification failed.' >&2\nexit 255\n", 0o700)
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		known(t, "")
		_, err := run(t, fx, false)
		requireCode(t, err, "workspace.open_failed", CategoryGeneral)
		if !strings.Contains(err.Error(), "Host key verification failed") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("sin repositorios SSH: sin avisos y sin claves", func(t *testing.T) {
		fx := readyFixture(t)
		writeCatalog(t, fx, map[string]string{"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"https://github.com/org/api.git\"\n"})
		res, err := run(t, fx, false)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "known_hosts") }) || file(fx) != "" {
			t.Errorf("avisos = %q, known_hosts = %q", res.Warnings, file(fx))
		}
	})
}

// Spec workspaces, «Última apertura»: se anota solo al abrir bien, en una
// ventana o con --here, y no poder anotarla es un aviso.
func TestOpenRecordsLastOpened(t *testing.T) {
	when := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	api := mustID(t, "api-fix")
	t.Run("fallo al clonar", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		failing := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindGitClone) {
				return errors.New("clonado roto")
			}
			return nil
		}}
		deps := makeTestDeps(fx, failing, &openRecordingApplier{})
		if _, err := deps.hostState.recordOpened(api); err != nil {
			t.Fatal(err)
		}
		before := deps.hostState.lastOpened(api)
		deps.hostState.now = func() time.Time { return when }
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err == nil {
			t.Fatal("el clonado debía fallar")
		}
		if got := deps.hostState.lastOpened(api); !got.Equal(before) {
			t.Errorf("un fallo cambió la última apertura: %v → %v", before, got)
		}
	})
	t.Run("ventana", func(t *testing.T) {
		fx := readyFixture(t)
		deps := makeTestDeps(fx, &openRecordingApplier{}, &openRecordingApplier{})
		deps.hostState.now = func() time.Time { return when }
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatal(err)
		}
		if got := deps.hostState.lastOpened(api); !got.Equal(when) {
			t.Errorf("última apertura = %v", got)
		}
		for _, w := range res.Warnings {
			if strings.Contains(w, "última apertura") {
				t.Errorf("aviso de más: %q", w)
			}
		}
		// Va al estado del host, no al catálogo.
		if _, err := os.Stat(filepath.Join(os.Getenv("XDG_STATE_HOME"), "yoby", "opened", "api-fix")); err != nil {
			t.Error(err)
		}
	})
	t.Run("--here, antes de la sesión", func(t *testing.T) {
		fx, _, deps := openFormatFixture(t)
		deps.hostState.now = func() time.Time { return when }
		atAttach := time.Time{}
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindAttach) {
				atAttach = deps.hostState.lastOpened(api)
			}
			return nil
		}}
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps); err != nil {
			t.Fatal(err)
		}
		if !atAttach.Equal(when) {
			t.Errorf("al conectar, la última apertura era %v", atAttach)
		}
	})
	t.Run("--here que no conecta", func(t *testing.T) {
		for _, prev := range []bool{true, false} {
			fx, _, deps := openFormatFixture(t)
			var before time.Time
			if prev {
				deps.hostState.now = func() time.Time { return when.Add(-48 * time.Hour) }
				if _, err := deps.hostState.recordOpened(api); err != nil {
					t.Fatal(err)
				}
				before = deps.hostState.lastOpened(api)
			}
			deps.hostState.now = func() time.Time { return when }
			deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
				if hasStep(p, plan.KindAttach) {
					return errors.New("docker exec no arrancó")
				}
				return nil
			}}
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps)
			if !isCode(err, "workspace.attach_failed") {
				t.Fatalf("error = %v", err)
			}
			if got := deps.hostState.lastOpened(api); !got.Equal(before) {
				t.Errorf("con apertura previa %v: la última apertura quedó en %v, y era %v", prev, got, before)
			}
		}
	})
	t.Run("--here que se corta después de otra apertura: queda la otra", func(t *testing.T) {
		fx, _, deps := openFormatFixture(t)
		later := when.Add(time.Hour)
		deps.hostState.now = func() time.Time { return when }
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindAttach) {
				// Mientras dura la sesión, otra apertura anota la suya.
				other := deps.hostState
				other.now = func() time.Time { return later }
				if _, err := other.recordOpened(api); err != nil {
					t.Fatal(err)
				}
				return errors.New("la sesión se cortó")
			}
			return nil
		}}
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps)
		if !isCode(err, "workspace.attach_failed") {
			t.Fatalf("error = %v", err)
		}
		if got := deps.hostState.lastOpened(api); !got.Equal(later) {
			t.Errorf("la última apertura quedó en %v; la otra apertura anotó %v", got, later)
		}
	})
	t.Run("sin poder anotarla", func(t *testing.T) {
		fx := readyFixture(t)
		deps := makeTestDeps(fx, &openRecordingApplier{}, &openRecordingApplier{})
		deps.hostState = hostState{err: errors.New("sin HOME")}
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(res.Warnings, "no se pudo anotar la última apertura de api-fix en este host: sin HOME") {
			t.Errorf("avisos = %q", res.Warnings)
		}

		fx2, _, here := openFormatFixture(t)
		here.hostState = hostState{err: errors.New("sin HOME")}
		var progress strings.Builder
		if _, err := openAt(context.Background(), fx2.catalogDir, fx2.localFile, OpenOptions{Workspace: "api-fix", Here: true, Progress: &progress}, here); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(progress.String(), "no se pudo anotar la última apertura de api-fix") {
			t.Errorf("--here no lo avisó:\n%s", progress.String())
		}
	})
}

// mainWindowOf es la ventana principal de ws, como la da Hyprland.
func mainWindowOf(ws, address string, focusHistory int) terminal.Window {
	return terminal.Window{Address: address, Class: "dev.yoby.ws-" + ws, Title: "yoby · " + ws, FocusHistoryID: focusHistory}
}

// entryPlans son los planes del host que escriben la entrada de escritorio.
func entryPlans(plans []plan.Plan) []plan.Plan {
	var out []plan.Plan
	for _, p := range plans {
		for _, s := range p.Steps {
			if w, ok := s.(plan.WriteFileStep); ok && strings.HasSuffix(w.Path, ".desktop") {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// Ir a la ventana abierta (spec terminal, «Ir a la ventana abierta», y
// ADR-0041).
func TestOpenGoesToWindow(t *testing.T) {
	ctx := context.Background()

	t.Run("ventana encontrada: sin terminal, sin candado, sin Docker y sin tocar el target", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.windows = func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{
				mainWindowOf("api-fix", "0xa", 5),
				{Address: "0xb", Class: "dev.yoby.ws-api-fix", Title: "yoby · api-fix · fix", FocusHistoryID: 0},
				mainWindowOf("api-fix", "0xc", 2),
			}, nil
		}
		deps.detectTerminals = func() local.InstalledTerminals {
			t.Error("no debía buscar la terminal")
			return local.InstalledTerminals{}
		}
		deps.dockerCheck = func(context.Context) error {
			t.Error("no debía consultar Docker")
			return local.ErrDockerUnavailable
		}
		// Una actualización tiene el candado del workspace.
		release, err := deps.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		api := mustID(t, "api-fix")
		before := time.Now()

		res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if res.Window != WindowFocused || res.Container != nil || res.ClonedRepos != nil || res.Terminal != "" || res.Target != "laptop" {
			t.Fatalf("resultado: %+v", res)
		}
		if len(targetApp.plans) != 0 {
			t.Fatalf("no debía aplicar nada en el target: %#v", targetApp.plans)
		}
		// La entrada de escritorio, en su propio plan, antes del foco.
		if len(hostApp.plans) != 2 || len(entryPlans(hostApp.plans[:1])) != 1 {
			t.Fatalf("planes del host: %#v", hostApp.plans)
		}
		if focus := hostApp.plans[1]; len(focus.Steps) != 1 || focus.Steps[0] != (plan.WindowFocusStep{Address: "0xc"}) {
			t.Fatalf("plan del foco: %#v", focus.Steps)
		}
		data := os.Getenv("XDG_DATA_HOME")
		steps := hostApp.plans[0].Steps
		entry := steps[len(steps)-1].(plan.WriteFileStep)
		svg := steps[len(steps)-3].(plan.WriteFileStep)
		if entry.Path != filepath.Join(data, "applications", "dev.yoby.ws-api-fix.desktop") ||
			filepath.Dir(svg.Path) != filepath.Join(data, "yoby", "icons", "dev.yoby.ws-api-fix") ||
			!strings.Contains(entry.Content, "\nIcon="+svg.Path+"\n") ||
			!strings.Contains(entry.Content, "\nExec=/abs/yoby open api-fix\n") {
			t.Fatalf("entrada: %#v", entry)
		}
		if !strings.HasPrefix(svg.Content, "<svg") {
			t.Fatalf("ícono: %.40q", svg.Content)
		}
		if got := deps.hostState.lastOpened(api); got.Before(before) {
			t.Errorf("la última apertura debía actualizarse: %v", got)
		}
		if got := res.Text(); got != "api-fix (en laptop) ya tenía una ventana: se enfocó." {
			t.Errorf("Text() = %q", got)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != `{"workspace":"api-fix","target":"laptop","window":"focused","warnings":[]}` {
			t.Errorf("JSON: %s", raw)
		}
	})

	// opensWith abre api-fix con las ventanas dadas y comprueba que lanzó
	// una ventana, sin enfocar ninguna.
	opensWith := func(t *testing.T, opts OpenOptions, windows func(context.Context) ([]terminal.Window, error), hostFn func(context.Context, plan.Plan) error) (OpenResult, *openRecordingApplier) {
		t.Helper()
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{fn: hostFn}
		deps := makeTestDeps(fx, targetApp, hostApp)
		if windows != nil {
			deps.windows = windows
		}
		opts.Workspace = "api-fix"
		res, err := openAt(ctx, fx.catalogDir, fx.localFile, opts, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if res.Window != WindowOpened || res.Container == nil || launches(hostApp.plans) != 1 {
			t.Fatalf("debía abrir una ventana: %+v, planes del host %#v", res, hostApp.plans)
		}
		// La entrada de escritorio, una sola vez y antes del lanzamiento.
		if entries := entryPlans(hostApp.plans); len(entries) != 1 || !hasStep(hostApp.plans[len(hostApp.plans)-1], plan.KindTerminalLaunch) {
			t.Fatalf("planes del host: %#v", hostApp.plans)
		}
		return res, hostApp
	}
	noWindowWarnings := func(t *testing.T, res OpenResult) {
		t.Helper()
		for _, w := range res.Warnings {
			if strings.Contains(w, "ventana") || strings.Contains(w, "ícono") {
				t.Errorf("aviso inesperado: %q", w)
			}
		}
	}

	t.Run("solo una ventana de lane: abre la principal", func(t *testing.T) {
		res, _ := opensWith(t, OpenOptions{}, func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{{Address: "0xb", Class: "dev.yoby.ws-api-fix", Title: "yoby · api-fix · fix"}}, nil
		}, nil)
		noWindowWarnings(t, res)
	})

	t.Run("la ventana de un workspace que empieza igual no cuenta", func(t *testing.T) {
		res, _ := opensWith(t, OpenOptions{}, func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{mainWindowOf("api-fix-remoto", "0xd", 0)}, nil
		}, nil)
		noWindowWarnings(t, res)
	})

	t.Run("sin Hyprland abre sin aviso", func(t *testing.T) {
		res, _ := opensWith(t, OpenOptions{}, nil, nil)
		noWindowWarnings(t, res)
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"window":"opened"`) || !strings.Contains(string(raw), `"cloned_repositories":[]`) {
			t.Errorf("JSON: %s", raw)
		}
	})

	t.Run("la búsqueda falla: abre con un aviso", func(t *testing.T) {
		res, _ := opensWith(t, OpenOptions{}, func(context.Context) ([]terminal.Window, error) {
			return nil, errors.New("hyprctl no respondió en 1s")
		}, nil)
		if !slices.ContainsFunc(res.Warnings, func(w string) bool {
			return strings.Contains(w, "no se pudo buscar la ventana abierta de api-fix") && strings.Contains(w, "hyprctl no respondió")
		}) {
			t.Fatalf("avisos: %v", res.Warnings)
		}
	})

	t.Run("el foco falla: abre otra con un aviso y la entrada una sola vez", func(t *testing.T) {
		res, hostApp := opensWith(t, OpenOptions{}, func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{mainWindowOf("api-fix", "0xa", 0)}, nil
		}, func(_ context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindWindowFocus) {
				return errors.New("No such window found")
			}
			return nil
		})
		if !hasStep(hostApp.plans[1], plan.KindWindowFocus) {
			t.Fatalf("debía intentar el foco: %#v", hostApp.plans)
		}
		if !slices.ContainsFunc(res.Warnings, func(w string) bool {
			return strings.Contains(w, "no se pudo ir a la ventana abierta de api-fix") && strings.Contains(w, "No such window")
		}) {
			t.Fatalf("avisos: %v", res.Warnings)
		}
	})

	t.Run("la entrada no se puede escribir: abre igual con un aviso", func(t *testing.T) {
		res, _ := opensWith(t, OpenOptions{}, nil, func(_ context.Context, p plan.Plan) error {
			if len(entryPlans([]plan.Plan{p})) > 0 {
				return errors.New("permission denied")
			}
			return nil
		})
		if !slices.ContainsFunc(res.Warnings, func(w string) bool {
			return strings.Contains(w, "no se pudo dejar el ícono de la ventana de api-fix") && strings.Contains(w, "permission denied")
		}) {
			t.Fatalf("avisos: %v", res.Warnings)
		}
	})

	t.Run("una carpeta de datos que no sirve: abre igual con un aviso", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.dataDir = func() (string, error) { return "/datos\nraros", nil }
		res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if len(entryPlans(hostApp.plans)) != 0 || !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "ícono") }) {
			t.Fatalf("avisos: %v, planes %#v", res.Warnings, hostApp.plans)
		}
	})

	for _, tc := range []struct {
		name string
		opts OpenOptions
	}{
		{"--new-window abre otra", OpenOptions{NewWindow: true}},
		{"--recreate --new-window abre otra", OpenOptions{Recreate: true, NewWindow: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, _ := opensWith(t, tc.opts, func(context.Context) ([]terminal.Window, error) {
				t.Error("no debía buscar la ventana")
				return []terminal.Window{mainWindowOf("api-fix", "0xa", 0)}, nil
			}, nil)
			noWindowWarnings(t, res)
		})
	}

	t.Run("--here no busca ni escribe la entrada", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.windows = func(context.Context) ([]terminal.Window, error) {
			t.Error("no debía buscar la ventana")
			return nil, nil
		}
		if _, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if len(entryPlans(hostApp.plans)) != 0 {
			t.Fatalf("no debía escribir la entrada: %#v", hostApp.plans)
		}
	})
}

// La entrada de escritorio lleva el ícono del workspace (ADR-0042): el estilo
// de su proyecto con su nombre como semilla, o el que declara.
func TestOpenDesktopEntryUsesWorkspaceIcon(t *testing.T) {
	entrySVG := func(t *testing.T, fx openFixture) string {
		t.Helper()
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		if _, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		for _, p := range entryPlans(hostApp.plans) {
			for _, s := range p.Steps {
				if w, ok := s.(plan.WriteFileStep); ok && strings.HasSuffix(w.Path, ".svg") {
					return w.Content
				}
			}
		}
		t.Fatalf("sin entrada: %#v", hostApp.plans)
		return ""
	}
	want := func(t *testing.T, style, seed string) string {
		t.Helper()
		svg, err := icon.SVG(style, seed, 256)
		if err != nil {
			t.Fatal(err)
		}
		return svg
	}
	fx := readyFixture(t)
	card := "id = \"api-fix\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n"
	project, err := os.ReadFile(filepath.Join(fx.catalogDir, "projects", "api", "project.toml"))
	if err != nil {
		t.Fatal(err)
	}
	withIcon := func(icon string) string { return "icon = \"" + icon + "\"\n" + string(project) }

	writeCatalog(t, fx, map[string]string{"projects/api/project.toml": withIcon("dogs:api"), "workspaces/api-fix.toml": card})
	if got := entrySVG(t, fx); got != want(t, "dogs", "api-fix") || got == want(t, "dogs", "api") {
		t.Error("sin ícono propio debía ser dogs:api-fix, no el del proyecto")
	}
	writeCatalog(t, fx, map[string]string{"projects/api/project.toml": withIcon("cats:api")})
	if entrySVG(t, fx) != want(t, "cats", "api-fix") {
		t.Error("debía seguir al estilo del proyecto")
	}
	writeCatalog(t, fx, map[string]string{"workspaces/api-fix.toml": card + "icon = \"rings:remoto\"\n"})
	if entrySVG(t, fx) != want(t, "rings", "remoto") {
		t.Error("debía usar el ícono declarado")
	}
}

// La ventana de kitty con el tab del control, y la ventana abierta que quedó
// solo con él (ADR-0045).
func TestOpenControlTab(t *testing.T) {
	ctx := context.Background()
	launchStep := func(t *testing.T, plans []plan.Plan) plan.TerminalLaunchStep {
		t.Helper()
		for _, p := range plans {
			for _, s := range p.Steps {
				if l, ok := s.(plan.TerminalLaunchStep); ok {
					return l
				}
			}
		}
		t.Fatalf("sin lanzamiento: %#v", plans)
		return plan.TerminalLaunchStep{}
	}
	const controlTab = "new_tab ⚙️ control\nlaunch --var yoby_tab=control '/abs/yoby' 'control' 'api-fix'\n"

	t.Run("primera ventana: con el control y el foco en el workspace", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.runtimeDir = func() string { return "/run/user/1000" }
		deps.controlRunning = func(ws string) (bool, error) {
			if ws != "api-fix" {
				t.Errorf("consultó el control de %q", ws)
			}
			return false, nil
		}
		res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		l := launchStep(t, hostApp.plans)
		if res.Window != WindowOpened || !strings.Contains(l.Stdin, controlTab) ||
			!strings.Contains(l.Stdin, "os_window_title yoby · api-fix\n") || !strings.HasSuffix(l.Stdin, "focus\n") ||
			!strings.Contains(l.Stdin, "new_tab 💻 api-fix\nlaunch --var yoby_tab=workspace '/abs/yoby' 'attach' 'api-fix'") {
			t.Fatalf("sesión:\n%s", l.Stdin)
		}
		if !slices.Contains(l.Args, "map ctrl+alt+y launch --type=background /abs/yoby control --toggle") {
			t.Fatalf("sin el atajo del control: %q", l.Args)
		}
	})

	for _, tc := range []struct {
		name    string
		running func(string) (bool, error)
	}{
		{"segunda ventana: el control ya está vivo", func(string) (bool, error) { return true, nil }},
		{"no se puede saber si hay control: sin el tab", func(string) (bool, error) { return false, errors.New("permission denied") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := readyFixture(t)
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
			deps.runtimeDir = func() string { return "/run/user/1000" }
			deps.controlRunning = tc.running
			if _, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", NewWindow: true}, deps); err != nil {
				t.Fatalf("openAt: %v", err)
			}
			l := launchStep(t, hostApp.plans)
			if strings.Contains(l.Stdin, "control") || !strings.Contains(l.Stdin, "launch --var yoby_tab=workspace") {
				t.Fatalf("sesión:\n%s", l.Stdin)
			}
		})
	}

	t.Run("ghostty: sin el control", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.runtimeDir = func() string { return "/run/user/1000" }
		deps.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{GhosttyPath: "/fake/ghostty"} }
		if _, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		l := launchStep(t, hostApp.plans)
		if l.Stdin != "" || slices.ContainsFunc(l.Args, func(a string) bool { return strings.Contains(a, "control") }) {
			t.Fatalf("ghostty: %+v", l)
		}
	})

	t.Run("sin socket: sin el control ni el atajo", func(t *testing.T) {
		fx := readyFixture(t)
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.runtimeDir = func() string { return "" }
		if _, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("openAt: %v", err)
		}
		l := launchStep(t, hostApp.plans)
		if strings.Contains(l.Stdin, "control") || slices.ContainsFunc(l.Args, func(a string) bool { return strings.Contains(a, "control --toggle") }) {
			t.Fatalf("sin socket: %+v", l)
		}
	})

	// withWindow prepara api-fix con su ventana principal abierta, de PID
	// 4242, con los tabs dados y un socket que responde o no.
	withWindow := func(t *testing.T, tabs []terminal.KittyTabInfo, tabsErr error, live bool) (openFixture, openDeps, *openRecordingApplier, *openRecordingApplier) {
		t.Helper()
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.runtimeDir = func() string { return "/run/user/1000" }
		w := mainWindowOf("api-fix", "0xa", 1)
		w.PID = 4242
		deps.windows = func(context.Context) ([]terminal.Window, error) { return []terminal.Window{w}, nil }
		socket := "/run/user/1000/yoby/kitty/api-fix-4242.sock"
		deps.liveSocket = func(p string) bool {
			if p != socket {
				t.Errorf("socket = %q, esperaba %q", p, socket)
			}
			return live
		}
		deps.kittyTabs = func(_ context.Context, bin, s string) ([]terminal.KittyTabInfo, error) {
			if bin != "/fake/kitty" || s != socket {
				t.Errorf("kitty @ ls con %q en %q", bin, s)
			}
			return tabs, tabsErr
		}
		return fx, deps, targetApp, hostApp
	}
	tab := func(v string, active bool) terminal.KittyTabInfo {
		return terminal.KittyTabInfo{Active: active, Vars: map[string]string{"yoby_tab": v}}
	}

	t.Run("ventana con solo el control: abre el tab del workspace y la enfoca", func(t *testing.T) {
		fx, deps, targetApp, hostApp := withWindow(t, []terminal.KittyTabInfo{tab("control", true)}, nil, true)
		res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if res.Window != WindowTabOpened || res.Container == nil || res.Terminal != "kitty" || launches(hostApp.plans) != 0 {
			t.Fatalf("resultado %+v, planes del host %#v", res, hostApp.plans)
		}
		if len(targetApp.plans) == 0 {
			t.Fatal("debía hacer el arranque normal en el target")
		}
		n := len(hostApp.plans)
		tabStep, ok := hostApp.plans[n-2].Steps[0].(plan.KittyTabStep)
		if !ok || tabStep.Mark != "workspace" || tabStep.MarkVar != "yoby_tab" || tabStep.Binary != "/fake/kitty" ||
			!strings.HasSuffix(tabStep.Socket, "/yoby/kitty/api-fix-4242.sock") ||
			!slices.Equal(tabStep.Args[:3], []string{"/abs/yoby", "attach", "api-fix"}) {
			t.Fatalf("plan del tab: %#v", hostApp.plans[n-2])
		}
		if f := hostApp.plans[n-1]; len(f.Steps) != 1 || f.Steps[0] != (plan.WindowFocusStep{Address: "0xa"}) {
			t.Fatalf("plan del foco: %#v", f)
		}
		if got := res.Text(); !strings.HasPrefix(got, "Workspace api-fix abierto en el target laptop, en un tab nuevo de su ventana") {
			t.Errorf("Text() = %q", got)
		}
		if slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "no se conectó a tiempo") }) {
			t.Errorf("el tab debía confirmar el agente: %v", res.Warnings)
		}
		raw, _ := json.Marshal(res)
		if !strings.Contains(string(raw), `"window":"tab_opened"`) {
			t.Errorf("JSON: %s", raw)
		}
	})

	// Al recrear, el tab del workspace tarda en irse con su contenedor.
	t.Run("recrear con el control abierto: sigue en la misma ventana", func(t *testing.T) {
		fx, deps, targetApp, hostApp := withWindow(t, nil, nil, true)
		looks := 0
		deps.kittyTabs = func(context.Context, string, string) ([]terminal.KittyTabInfo, error) {
			if len(targetApp.plans) == 0 {
				t.Error("miró la ventana antes de recrear")
			}
			if looks++; looks < 3 {
				return []terminal.KittyTabInfo{tab("control", false), tab("workspace", true)}, nil
			}
			return []terminal.KittyTabInfo{tab("control", true)}, nil
		}
		res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps)
		if err != nil {
			t.Fatalf("openAt: %v", err)
		}
		if res.Window != WindowTabOpened || launches(hostApp.plans) != 0 || res.Container == nil || res.Container.State != "created" {
			t.Fatalf("resultado %+v, planes del host %#v", res, hostApp.plans)
		}
		n := len(hostApp.plans)
		if s, ok := hostApp.plans[n-2].Steps[0].(plan.KittyTabStep); !ok || s.Mark != "workspace" {
			t.Fatalf("plan del tab: %#v", hostApp.plans[n-2])
		}
		if f := hostApp.plans[n-1]; len(f.Steps) != 1 || f.Steps[0] != (plan.WindowFocusStep{Address: "0xa"}) {
			t.Fatalf("plan del foco: %#v", f)
		}
	})

	for _, tc := range []struct {
		name string
		tabs []terminal.KittyTabInfo
		live bool
	}{
		{"recrear sin el control: abre otra ventana", []terminal.KittyTabInfo{{Vars: map[string]string{}}}, true},
		{"recrear, y el tab del workspace no se cierra: abre otra ventana", []terminal.KittyTabInfo{tab("control", false), tab("workspace", true)}, true},
		{"recrear, y el socket no responde: abre otra ventana", []terminal.KittyTabInfo{tab("control", true)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wait := recreatedTabWait
			recreatedTabWait = 150 * time.Millisecond
			defer func() { recreatedTabWait = wait }()
			fx, deps, _, hostApp := withWindow(t, tc.tabs, nil, tc.live)
			res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps)
			if err != nil || res.Window != WindowOpened || launches(hostApp.plans) != 1 {
				t.Fatalf("resultado %+v, %v, planes %#v", res, err, hostApp.plans)
			}
		})
	}

	t.Run("recuperar el tab durante una actualización: workspace.busy sin tocar nada", func(t *testing.T) {
		fx, deps, targetApp, hostApp := withWindow(t, []terminal.KittyTabInfo{tab("control", true)}, nil, true)
		release, err := deps.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		var ce *Error
		if !errors.As(err, &ce) || ce.Code != "workspace.busy" {
			t.Fatalf("err = %v, esperaba workspace.busy", err)
		}
		if len(targetApp.plans) != 0 {
			t.Fatalf("no debía aplicar nada en el target: %#v", targetApp.plans)
		}
		for _, p := range hostApp.plans {
			if hasStep(p, plan.KindKittyTab) || hasStep(p, plan.KindTerminalLaunch) {
				t.Fatalf("no debía abrir nada: %#v", hostApp.plans)
			}
		}
	})

	for _, tc := range []struct {
		name    string
		tabs    []terminal.KittyTabInfo
		tabsErr error
		live    bool
	}{
		{"ventana normal con el control enfocado: solo se enfoca", []terminal.KittyTabInfo{tab("control", true), tab("workspace", false)}, nil, true},
		{"ventana abierta antes del control: solo se enfoca", []terminal.KittyTabInfo{{Active: true, Vars: map[string]string{}}}, nil, true},
		{"el socket no responde: solo se enfoca", []terminal.KittyTabInfo{tab("control", true)}, nil, false},
		{"kitty @ ls falla: solo se enfoca", nil, errors.New("timeout"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, deps, targetApp, hostApp := withWindow(t, tc.tabs, tc.tabsErr, tc.live)
			// Una actualización tiene el candado: ir a la ventana no lo toma.
			release, err := deps.localTarget().LockWorkspace(testProject)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			res, err := openAt(ctx, fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			if err != nil {
				t.Fatalf("openAt: %v", err)
			}
			if res.Window != WindowFocused || len(targetApp.plans) != 0 || launches(hostApp.plans) != 0 {
				t.Fatalf("resultado %+v, planes %#v", res, hostApp.plans)
			}
			for _, p := range hostApp.plans {
				if hasStep(p, plan.KindKittyTab) {
					t.Fatalf("no debía abrir un tab: %#v", hostApp.plans)
				}
			}
		})
	}
}

// openServices prepara api-fix con sus servicios, sin contenedor, y su ventana
// en opened: cuántas se abrieron, y si ya corría algún servicio al abrirla.
type openServices struct {
	*lifecycleFixture
	host *openRecordingApplier
	// startedBefore son los servicios encendidos al abrir la ventana o al
	// conectarse.
	startedBefore int
}

func newOpenServices(t *testing.T, remote bool, fragment string, images ...string) *openServices {
	t.Helper()
	o := &openServices{lifecycleFixture: newLifecycleFixture(t, remote)}
	contract := makeTestDeps(o.fx, nil, nil).dockerImageDetails
	o.setDocker(func(d *openDeps) { d.dockerImageDetails = contract })
	runningServices(t, o.lifecycleFixture, fragment, images...)
	o.docker.containers = nil
	if err := os.MkdirAll(filepath.Join(o.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	o.host = &openRecordingApplier{fn: func(context.Context, plan.Plan) error {
		o.startedBefore = len(o.docker.ups)
		return nil
	}}
	o.deps.open.hostApplier = windowApplier{o.host, o.deps.open.workspaceLockBase}
	return o
}

func (o *openServices) open(t *testing.T, opts OpenOptions) OpenResult {
	t.Helper()
	opts.Workspace = o.ws
	res, err := openAt(context.Background(), o.fx.catalogDir, o.fx.localFile, opts, o.deps.open)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return res
}

// «Encender al abrir» y «Abrir sin esperar a los servicios»: la ventana,
// primero; un servicio roto es un aviso, y uno que corre no se recrea.
func TestOpenStartsServices(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("remoto=%v", remote), func(t *testing.T) {
			fragment := strings.Replace(stackFragment, "    expose: [5432]\n", "", 1)
			fragment = strings.Replace(fragment, "volumes:\n  pg: {}", "  redis:\n    image: redis:7\nvolumes:\n  pg: {}", 1)
			o := newOpenServices(t, remote, fragment, "mock:1", "redis:7")
			o.docker.health["postgres"] = "healthy"
			o.docker.exit["redis"] = 1
			o.docker.logs["redis"] = "configuración rota\n"
			var progress strings.Builder
			res := o.open(t, OpenOptions{Progress: &progress})
			if launches(o.host.plans) != 1 || o.startedBefore != 0 {
				t.Errorf("la ventana esperó a los servicios: %d ventanas, %d encendidos antes", launches(o.host.plans), o.startedBefore)
			}
			if !o.serviceRunning("postgres") || !o.serviceRunning("mock") || o.service("oracle") != nil {
				t.Fatalf("contenedores = %+v", o.docker.containers)
			}
			if !strings.Contains(progress.String(), "Descargando la imagen de postgres") || !strings.Contains(progress.String(), "Encendiendo postgres") {
				t.Errorf("progreso = %q", progress.String())
			}
			if warningsWith(res.Warnings, "redis no quedó listo: terminó con código 1\nconfiguración rota") != 1 || warningsWith(res.Warnings, "redis") != 1 || warningsWith(res.Warnings, "postgres") != 0 {
				t.Errorf("avisos = %q", res.Warnings)
			}
			// La capa del proyecto puede usar la contraseña.
			if data, err := os.ReadFile(filepath.Join(o.wsDir, "mise", filepath.FromSlash(workspace.ServicesLayerRel))); err != nil || !strings.Contains(string(data), "YOBY_PASSWORD") {
				t.Errorf("capa = %q, %v", data, err)
			}

			// Al abrir otra vez, lo que corre sigue igual, y lo que falló se
			// vuelve a intentar.
			id, password := o.service("postgres").ID, o.secret(t)
			delete(o.docker.exit, "redis")
			if res = o.open(t, OpenOptions{}); o.service("postgres").ID != id || !o.serviceRunning("redis") || warningsWith(res.Warnings, "redis") != 0 {
				t.Fatalf("otra vez = %+v, %+v", res, o.docker.containers)
			}
			// Recrear el workspace no toca ni los servicios ni la contraseña.
			res = o.open(t, OpenOptions{Recreate: true})
			if o.service("postgres").ID != id || o.secret(t) != password {
				t.Fatalf("recrear = %+v", res)
			}

			// Apagar detiene todos, también uno a pedido, y sus datos siguen.
			if _, err := o.serviceStart("oracle"); err != nil {
				t.Fatal(err)
			}
			volumes := len(o.docker.volumes)
			stop, err := o.stop()
			if err != nil || !slices.Equal(stop.Services, []string{"mock", "oracle", "postgres", "redis"}) || o.serviceRunning("oracle") || len(o.docker.volumes) != volumes {
				t.Fatalf("stop = %+v, %v", stop, err)
			}
		})
	}
}

// Con --here, los servicios se encienden antes de conectarse.
func TestOpenHereStartsServicesFirst(t *testing.T) {
	o := newOpenServices(t, false, postgresFragment, "postgres:17")
	res := o.open(t, OpenOptions{Here: true})
	if o.startedBefore != 1 || !o.serviceRunning("postgres") || len(res.Warnings) != 0 {
		t.Fatalf("--here = %+v, %d encendidos antes", res, o.startedBefore)
	}
}

// Un fragmento que no vale es un aviso con su código, y nada se enciende. Sin
// servicios, ni la capa ni services.json existen.
func TestOpenWithoutUsableServices(t *testing.T) {
	o := newOpenServices(t, false, "services: [", "postgres:17")
	res := o.open(t, OpenOptions{})
	if warningsWith(res.Warnings, "services.invalid") != 1 || len(o.docker.ups) != 0 {
		t.Fatalf("inválido = %+v", res)
	}
	o.declareServices(t, "services:\n  postgres:\n    build: .\n")
	if res = o.open(t, OpenOptions{}); warningsWith(res.Warnings, "services.unsupported") != 1 || len(o.docker.ups) != 0 {
		t.Fatalf("no admitido = %+v", res)
	}
	if err := os.Remove(filepath.Join(o.fx.catalogDir, "projects", "api", "services.yaml")); err != nil {
		t.Fatal(err)
	}
	if res = o.open(t, OpenOptions{}); warningsWith(res.Warnings, "servicio") != 0 {
		t.Fatalf("sin servicios = %+v", res)
	}
	for _, p := range []string{filepath.Join(o.wsDir, "mise", filepath.FromSlash(workspace.ServicesLayerRel)), workspace.ServicesFilePath(o.wsDir)} {
		if pathExists(p) {
			t.Errorf("quedó %s", p)
		}
	}
}

// «Abrir junto a los servicios de otra raíz»: falla sin crear nada, también si
// el proyecto no declara servicios.
func TestOpenNextToForeignServices(t *testing.T) {
	for _, remote := range []bool{false, true} {
		o := newOpenServices(t, remote, "")
		o.docker.containers = []local.ContainerInfo{{ID: "ajeno", Running: true, Labels: map[string]string{
			workspace.LabelComposeProject: "yoby-1000-" + o.ws, workspace.LabelComposeService: "postgres", workspace.LabelServiceRoot: "otra"}}}
		o.docker.steps = nil
		_, err := openAt(context.Background(), o.fx.catalogDir, o.fx.localFile, OpenOptions{Workspace: o.ws}, o.deps.open)
		if !isCode(err, "workspace.foreign_container") || !strings.Contains(err.Error(), "postgres") || len(o.docker.steps) != 0 || len(o.docker.containers) != 1 {
			t.Errorf("remoto=%v: %v, %v", remote, err, o.docker.steps)
		}
	}
}

// «Datos de un borrado viejo»: dos aperturas seguidas dejan el viejo apagado y
// encienden el nuevo.
func TestOpenKeepsStaleServiceData(t *testing.T) {
	o := newOpenServices(t, false, strings.Replace(postgresFragment, "volumes:\n  pg", "  redis:\n    image: redis:7\nvolumes:\n  pg", 1), "postgres:17", "redis:7")
	o.docker.volumes = []local.VolumeInfo{{Name: workspace.ServiceVolumeName(testProject, "pg"), Labels: map[string]string{
		workspace.LabelComposeProject: testProject, workspace.LabelService: "postgres",
		workspace.LabelServiceRoot: local.RootHash(o.fx.rootDir), workspace.LabelServicePassword: "vieja"}}}
	for range 2 {
		res := o.open(t, OpenOptions{})
		if warningsWith(res.Warnings, "yoby service reset api-fix postgres") != 1 || o.service("postgres") != nil || !o.serviceRunning("redis") || len(o.docker.volumes) != 1 {
			t.Fatalf("con datos viejos = %+v", res)
		}
	}
}

// La ventana queda abierta aunque se corte el encendido: es un aviso.
func TestOpenServicesInterrupted(t *testing.T) {
	o := newOpenServices(t, false, postgresFragment)
	ctx, cancel := context.WithCancel(context.Background())
	o.docker.onPull = func(string) { cancel() }
	res, err := openAt(ctx, o.fx.catalogDir, o.fx.localFile, OpenOptions{Workspace: o.ws}, o.deps.open)
	if err != nil || warningsWith(res.Warnings, "se interrumpió el encendido") != 1 || o.service("postgres") != nil {
		t.Fatalf("cortado = %+v, %v", res, err)
	}
}

// writeServicesSecret deja en el workspace la contraseña de sus servicios.
func writeServicesSecret(t *testing.T, wsDir string, secret workspace.ServicesSecret) {
	t.Helper()
	for _, s := range workspace.PlanServicesSecret(filepath.Dir(filepath.Dir(wsDir)), testWsID(filepath.Base(wsDir)), secret, true).Steps {
		if w, ok := s.(plan.AnchoredWriteStep); ok && filepath.Base(w.Rel) == workspace.ServicesSecretFile {
			writeFixture(t, workspace.ServicesSecretPath(wsDir), string(w.Data), 0o600)
			return
		}
	}
	t.Fatal("el plan no escribe la contraseña")
}
