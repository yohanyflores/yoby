package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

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
		ID:       id,
		ImageID:  "sha256:baseimage111",
		ImageRef: experience.DefaultImageRef,
		Running:  running,
		Health:   health,
		Labels: map[string]string{
			workspace.LabelWorkspace:      "api-fix",
			workspace.LabelProject:        "api",
			workspace.LabelOwner:          "1000",
			workspace.LabelComposeProject: testProject,
		},
	}
}

// legacyContainer es un contenedor de api-fix creado por el motor anterior.
func legacyContainer(id string, running bool, imageRef string) local.ContainerInfo {
	return local.ContainerInfo{
		ID:       id,
		ImageID:  "sha256:derived999",
		ImageRef: imageRef,
		Running:  running,
		Labels: map[string]string{
			workspace.LabelWorkspace: "api-fix",
			workspace.LabelProject:   "api",
			workspace.LabelOwner:     "1000",
		},
	}
}

// findSequence devuelve una observación por llamada (la última se repite).
func findSequence(lists ...[]local.ContainerInfo) func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
	calls := 0
	return func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		i := calls
		if i >= len(lists) {
			i = len(lists) - 1
		}
		calls++
		return lists[i], nil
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
			return "sha256:baseimage111", nil
		},
		dockerImageLabels: func(ctx context.Context, imageRef string) (map[string]string, error) {
			return map[string]string{experience.ContractLabel: experience.ContractVersion}, nil
		},
		// Sin contenedor antes de aplicar; uno nuevo y listo después.
		dockerFindContainers: findSequence(nil, []local.ContainerInfo{projectContainer("cid-new", true, "healthy")}),
		agentIsAlive:         func(ctx context.Context, socketPath string) bool { return false },
		executable:           func() (string, error) { return "/abs/yoby", nil },
		ownerUID:             1000,
		ownerGID:             1000,
		imageRef:             experience.DefaultImageRef,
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
		deps.dockerFindContainers = findSequence(nil, []local.ContainerInfo{projectContainer("cid-new-1234", true, "healthy")})

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt sin repos faltantes falló: %v", err)
		}
		if res.Container.ID != "cid-new-1234" || res.Container.State != "created" || res.Terminal != "kitty" {
			t.Fatalf("OpenResult inesperado: %+v", res)
		}
		if len(targetApp.plans) != 1 || len(targetApp.plans[0].AlwaysSteps) != 0 {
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
	for _, s := range retryTarget.plans[0].Steps {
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
		lock, err := acquireWorkspaceLock("laptop", "api-fix", 1000)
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
			WorkspaceDir: fx.wsDir,
			AgentDir:     filepath.Join(fx.rootDir, "user", "identities", "cliente", "agent"),
			ImageRef:     experience.DefaultImageRef,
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
		deps.dockerFindContainers = findSequence([]local.ContainerInfo{existing})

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

		// Imagen reconstruida: sí avisa sugiriendo --recreate, y usa el mismo contenedor.
		deps.dockerInspectImage = func(ctx context.Context, imageRef string) (string, error) {
			return "sha256:baseimage222", nil
		}
		res2, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt con imagen nueva falló: %v", err)
		}
		if len(res2.Warnings) != 1 || !strings.Contains(res2.Warnings[0], "--recreate") {
			t.Errorf("esperaba aviso sugiriendo --recreate, obtuvo: %v", res2.Warnings)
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
		deps.dockerFindContainers = findSequence(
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
		deps.dockerImageLabels = func(ctx context.Context, imageRef string) (map[string]string, error) {
			t.Fatal("el contrato se comprueba después de la imagen")
			return nil, nil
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
				deps.dockerImageLabels = func(ctx context.Context, imageRef string) (map[string]string, error) {
					return nil, cause
				}
			}
			deps.dockerFindContainers = func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
				t.Fatal("con un fallo al leer la imagen no debe llegar a observar contenedores")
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
		"imagen de una versión anterior (sin contrato)": {},
		"imagen con otra versión del contrato":          {experience.ContractLabel: "99"},
	} {
		t.Run(name+": experience.image_incompatible sin tocar el contenedor anterior", func(t *testing.T) {
			fx := readyFixture(t)
			applier := &openRecordingApplier{}
			deps := makeTestDeps(fx, applier, applier)
			deps.dockerImageLabels = func(ctx context.Context, imageRef string) (map[string]string, error) {
				return labels, nil
			}
			deps.dockerFindContainers = func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
				t.Fatal("con una imagen incompatible no debe llegar a observar ni modificar contenedores")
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

	for name, running := range map[string]bool{"en marcha": true, "detenido": false} {
		t.Run("contenedor anterior "+name+" sin --recreate: workspace.legacy_container", func(t *testing.T) {
			fx := readyFixture(t)
			applier := &openRecordingApplier{}
			deps := makeTestDeps(fx, applier, applier)
			deps.dockerFindContainers = findSequence([]local.ContainerInfo{legacyContainer("cid-legacy", running, "vsc-yoby-abc-uid")})

			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Code != "workspace.legacy_container" || !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
				t.Fatalf("esperaba workspace.legacy_container sugiriendo --recreate, obtuvo %#v", err)
			}
			if len(applier.plans) != 0 {
				t.Errorf("no debía aplicar ningún plan")
			}
		})
	}

	t.Run("reemplazar el contenedor anterior con --recreate", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.dockerFindContainers = findSequence(
			[]local.ContainerInfo{legacyContainer("cid-legacy", true, "vsc-yoby-abc-uid")},
			[]local.ContainerInfo{projectContainer("cid-new", true, "healthy")},
		)

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Recreate: true}, deps)
		if err != nil {
			t.Fatalf("openAt --recreate falló: %v", err)
		}
		steps := targetApp.plans[0].Steps
		tail := steps[len(steps)-3:]
		want := []plan.Step{
			plan.ContainerRemoveStep{Container: "cid-legacy"},
			plan.ImageRemoveStep{ImageRef: "vsc-yoby-abc-uid", ImageIDs: []string{"sha256:derived999"}},
		}
		if !reflect.DeepEqual(tail[:2], want) || tail[2].Kind() != plan.KindComposeUp {
			t.Fatalf("final del plan del target = %#v", tail)
		}
		if res.Container.ID != "cid-new" || res.Container.State != "created" {
			t.Errorf("Container = %+v, esperaba cid-new created", res.Container)
		}
	})

	t.Run("recrear y conectarse: --here --recreate usa el contenedor nuevo", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{}
		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, targetApp, hostApp)
		deps.dockerFindContainers = findSequence(
			[]local.ContainerInfo{projectContainer("cid-old", true, "healthy")},
			[]local.ContainerInfo{projectContainer("cid-new2", true, "healthy")},
		)

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true, Recreate: true}, deps)
		if err != nil {
			t.Fatalf("openAt --here --recreate falló: %v", err)
		}
		up := targetApp.plans[0].Steps[len(targetApp.plans[0].Steps)-1].(plan.ComposeUpStep)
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
		find     func(context.Context, map[string]string) ([]local.ContainerInfo, error)
		recreate bool
	}{
		"ningún contenedor listo": {find: findSequence(nil, []local.ContainerInfo{projectContainer("cid-start", true, "starting")})},
		"falla la observación": {find: func() func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			calls := 0
			return func(ctx context.Context, l map[string]string) ([]local.ContainerInfo, error) {
				calls++
				if calls == 1 {
					return nil, nil
				}
				return nil, errors.New("docker inspect: boom")
			}
		}()},
		// Con --recreate nunca se vuelve al contenedor anterior, aunque estuviera
		// sano y el nuevo siga arrancando.
		"con --recreate, solo el nuevo y arrancando": {
			find: findSequence(
				[]local.ContainerInfo{projectContainer("cid-old", true, "healthy")},
				[]local.ContainerInfo{projectContainer("cid-new", true, "starting")},
			),
			recreate: true,
		},
	} {
		t.Run("después de levantarlo, "+name+": docker.error sin conectarse", func(t *testing.T) {
			fx := readyFixture(t)
			hostApp := &openRecordingApplier{}
			deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
			deps.dockerFindContainers = tc.find
			_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix", Here: true, Recreate: tc.recreate}, deps)
			if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "docker.error" {
				t.Fatalf("esperaba docker.error, obtuvo %#v", err)
			}
			if len(hostApp.plans) != 0 {
				t.Errorf("no debía conectarse sin un contenedor listo")
			}
		})
	}

	t.Run("avisos del ejecutor pasan al resultado", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			return &local.WarningsError{Warnings: []string{"se conservó la imagen vsc-yoby-abc-uid porque otro contenedor la usa"}}
		}}
		deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("un aviso no debe hacer fallar open: %v", err)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "otro contenedor la usa") {
			t.Errorf("Warnings = %v", res.Warnings)
		}
	})

	t.Run("Docker deja de responder durante el plan: docker.unavailable con los avisos y la limpieza", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			return &local.RollbackError{
				Cause: &local.StepError{
					Index:    len(p.Steps) - 1,
					Step:     p.Steps[len(p.Steps)-1],
					Err:      fmt.Errorf("%w: failed to connect to the docker API at unix:///var/run/docker.sock", local.ErrDockerUnavailable),
					Warnings: []string{"se conservó la imagen vsc-yoby-abc-uid porque otro contenedor la usa"},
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
		for _, want := range []string{"failed to connect to the docker API", "otro contenedor la usa", "device or resource busy"} {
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

	t.Run("si falla un paso posterior, el error conserva los avisos anteriores", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			return &local.StepError{
				Index:    len(p.Steps) - 1,
				Step:     p.Steps[len(p.Steps)-1],
				Err:      errors.New("dependency failed to start: container is unhealthy"),
				Warnings: []string{"se conservó la imagen vsc-yoby-abc-uid porque otro contenedor la usa"},
			}
		}}
		deps := makeTestDeps(fx, targetApp, &openRecordingApplier{})
		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.open_failed" {
			t.Fatalf("esperaba workspace.open_failed, obtuvo %#v", err)
		}
		if !strings.Contains(cmdErr.Message, "container is unhealthy") || !strings.Contains(cmdErr.Message, "otro contenedor la usa") {
			t.Errorf("el mensaje debe llevar la causa y el aviso; obtuvo %q", cmdErr.Message)
		}
	})

	t.Run("si además falla la limpieza, el error lleva la causa, el aviso y el fallo de limpieza", func(t *testing.T) {
		fx := readyFixture(t)
		targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			return &local.RollbackError{
				Cause: &local.StepError{
					Index:    len(p.Steps) - 1,
					Step:     p.Steps[len(p.Steps)-1],
					Err:      errors.New("dependency failed to start: container is unhealthy"),
					Warnings: []string{"se conservó la imagen vsc-yoby-abc-uid porque otro contenedor la usa"},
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
		for _, want := range []string{"container is unhealthy", "otro contenedor la usa", "/w/.yoby/agent.sock", "device or resource busy"} {
			if !strings.Contains(cmdErr.Message, want) {
				t.Errorf("el mensaje debe llevar %q; obtuvo %q", want, cmdErr.Message)
			}
		}
	})

	t.Run("contenedor reemplazado por fuera de yoby entre las dos observaciones: created", func(t *testing.T) {
		fx := readyFixture(t)
		deps := makeTestDeps(fx, &openRecordingApplier{}, &openRecordingApplier{})
		deps.dockerFindContainers = findSequence(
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
		stoppedDeps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{ID: "cid-1", Running: false}}, nil
		}
		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, stoppedDeps)
		if cmdErr, ok := AsError(err); !ok || cmdErr.Code != "workspace.not_running" || !strings.Contains(cmdErr.Message, "yoby open api-fix") {
			t.Fatalf("esperaba workspace.not_running sugiriendo yoby open api-fix, obtuvo %#v", err)
		}
	})

	t.Run("contenedor arrancando o solo del motor anterior da workspace.not_running sin ejecutar nada", func(t *testing.T) {
		for name, containers := range map[string][]local.ContainerInfo{
			"arrancando":        {projectContainer("cid-start", true, "starting")},
			"motor anterior":    {legacyContainer("cid-legacy", true, "vsc-yoby-abc-uid")},
			"sin healthcheck":   {projectContainer("cid-nohc", true, "")},
			"detenido y sano":   {projectContainer("cid-stop", false, "healthy")},
			"ningún contenedor": nil,
		} {
			t.Run(name, func(t *testing.T) {
				fx := setupOpenFixture(t, "", "", "")
				hostApp := &openRecordingApplier{}
				deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
				deps.dockerFindContainers = findSequence(containers)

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
		deps.dockerFindContainers = findSequence([]local.ContainerInfo{
			legacyContainer("cid-legacy", true, "vsc-yoby-abc-uid"),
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

		_, err := acquireWorkspaceLock("laptop", "api-fix", uid)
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

		_, err := acquireWorkspaceLock("laptop", "api-fix", uid)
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

		_, err := acquireWorkspaceLock("laptop", "api-fix", otherUID)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.lock_failed" {
			t.Fatalf("error = %#v, esperaba workspace.lock_failed por dueño distinto", err)
		}
	})

	t.Run("crea y reutiliza <TempDir>/yoby-<uid> con permisos 0700 cuando es válido", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", "")
		t.Setenv("TMPDIR", tmp)

		f, err := acquireWorkspaceLock("laptop", "api-fix", uid)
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
