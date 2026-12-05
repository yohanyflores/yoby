package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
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

func makeTestDeps(fx openFixture, targetApplier, hostApplier planApplier) openDeps {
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
		agentIsAlive:         func(ctx context.Context, socketPath string) bool { return false },
		executable:           func() (string, error) { return "/abs/yoby", nil },
		ownerUID:             1000,
		ownerGID:             1000,
		workspaceLockBase:    filepath.Join(filepath.Dir(fx.rootDir), "runtime"),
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

	t.Run("sin repositorios que clonar no exige llaves ni inicia agente", func(t *testing.T) {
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

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt sin repos faltantes falló: %v", err)
		}
		if res.Container.ID != "cid-new-1234" || res.Container.State != "created" || res.Terminal != "kitty" {
			t.Fatalf("OpenResult inesperado: %+v", res)
		}
		if len(targetApp.plans) != 5 || len(targetApp.plans[3].AlwaysSteps) != 0 {
			t.Errorf("no debía iniciar ningún agente cuando todos los repos existen")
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
	for _, s := range retryTarget.plans[1].Steps {
		if gc, ok := s.(plan.GitCloneStep); ok {
			clonedDirs = append(clonedDirs, filepath.Base(gc.Dir))
		}
	}
	if len(clonedDirs) != 1 || clonedDirs[0] != "shared" {
		t.Errorf("en el reintento debía clonar solo [shared], obtuvo %v", clonedDirs)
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
			AgentDir:     filepath.Join(fx.rootDir, "user", "identities", "cliente", "agent"),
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
		for _, key := range []string{"workspace", "target", "container", "cloned_repositories", "terminal", "warnings"} {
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
		up := targetApp.plans[3].Steps[len(targetApp.plans[3].Steps)-1].(plan.ComposeUpStep)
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

		// 2. Target remoto
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-remoto"}, deps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "target.remote_unsupported" {
			t.Fatalf("esperaba target.remote_unsupported, obtuvo %#v", err)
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
	cases := []struct {
		name     string
		files    map[string]string
		code     string
		contains []string
	}{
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
			for _, dir := range []string{filepath.Join(fx.rootDir, "user"), filepath.Join(fx.wsDir, "mise")} {
				if _, statErr := os.Stat(dir); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("no debía crear %s", dir)
				}
			}
		})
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
	lockPath, _ := workspaceLockPath("laptop", profileLockName, deps0UID)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	other, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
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
		if len(targetApp.plans) != 5 {
			t.Fatalf("se esperaban los planes del perfil, la estructura, el registro, compose y las capas, hubo %d", len(targetApp.plans))
		}
		ready := workspace.Container{ID: "cid-new", ImageID: testExperienceID}
		wantLayers, _ := workspace.LayersPlan(ready, testExperienceID)
		if !reflect.DeepEqual(targetApp.plans[4], wantLayers) {
			t.Errorf("plan de las capas:\n got  %#v\n want %#v", targetApp.plans[4], wantLayers)
		}
		if len(hostApp.plans) != 1 {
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
		if len(hostApp.plans) != 1 {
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
			targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
				if !hasStep(p, plan.KindExec) {
					return nil
				}
				return &local.StepError{Index: f.index, Step: p.Steps[f.index], Err: &local.CommandError{
					Op: "docker exec", ExitCode: 1,
					Output: "mise ✗ jq@1.7.1\nmise ERROR jq@1.7.1 is not in the lockfile\n",
				}}
			}}
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, targetApp, hostApp)
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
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
