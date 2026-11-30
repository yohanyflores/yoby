package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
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
	cacheDir   string
	runtimeDir string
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
	cacheDir := filepath.Join(t.TempDir(), "cache")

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
		cacheDir:   cacheDir,
		runtimeDir: filepath.Join(rootDir, "user", "runtime"),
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
		dockerCheck: func(ctx context.Context) error { return nil },
		dockerInspectImage: func(ctx context.Context, imageRef string) (string, error) {
			return "sha256:baseimage111", nil
		},
		dockerFindContainers: func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return nil, nil
		},
		agentIsAlive:      func(ctx context.Context, socketPath string) bool { return false },
		executable:        func() (string, error) { return "/abs/yoby", nil },
		runtimeSpec:       target.DefaultRuntimeSpec(),
		arch:              "amd64",
		ownerUID:          1000,
		imageRef:          experience.DefaultImageRef,
		downloadsCacheDir: func() (string, error) { return fx.cacheDir, nil },
	}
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
		calls := 0
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			calls++
			if calls == 1 {
				return nil, nil
			}
			return []local.ContainerInfo{{ID: "cid-new-1234", Running: true}}, nil
		}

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

	// Pre-instalar runtime falso para que no descargue nada.
	rtPaths, _, err := target.ResolveRuntimePaths(fx.rootDir, "amd64", target.DefaultRuntimeSpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(rtPaths.NodeBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(rtPaths.CLIScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rtPaths.NodeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rtPaths.CLIScript, []byte("// fake\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Ejecutor que aplica de verdad todos los pasos salvo AgentStart/AgentAddKey/AgentStop/DevcontainerUp
	// (porque el repo es una ruta local, no SSH, y no usamos Docker aquí).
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

	_, err = openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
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

	t.Run("UID distinto con imagen derivada NO emite aviso de contenedor desactualizado", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}

		// Calcular el hash esperado exacto de la configuración actual.
		cat, err := catalog.Load(fx.catalogDir)
		if err != nil {
			t.Fatal(err)
		}
		wsID, _ := catalog.ParseID("api-fix")
		ws := cat.Workspaces()[wsID]
		proj := cat.Projects()[ws.Project()]
		_, cfgHash, err := workspace.RenderDevcontainerJSON(workspace.DevcontainerConfigInput{
			WorkspaceID:  wsID,
			Project:      proj,
			WorkspaceDir: fx.wsDir,
			AgentDir:     filepath.Join(fx.rootDir, "user", "identities", "cliente", "agent"),
			ImageRef:     experience.DefaultImageRef,
			ImageID:      "sha256:baseimage111",
		})
		if err != nil {
			t.Fatal(err)
		}

		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		// container.Image es una imagen derivada (vsc-...-uid), distinta de baseimage111,
		// pero las etiquetas yoby.image y yoby.config coinciden.
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{
				ID:      "cid-existing",
				ImageID: "sha256:vsc-derived-uid-9999",
				Running: true,
				Labels: map[string]string{
					workspace.LabelImage:  "sha256:baseimage111",
					workspace.LabelConfig: cfgHash,
				},
			}}, nil
		}

		res, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("openAt falló: %v", err)
		}
		if len(res.Warnings) != 0 {
			t.Errorf("no debía emitir aviso con imagen derivada y etiquetas coincidentes, obtuvo: %v", res.Warnings)
		}
		if res.Container.State != "running" {
			t.Errorf("Container.State = %q, esperaba running", res.Container.State)
		}

		// Si la imagen base cambia, sí debe avisar sugiriendo --recreate.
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
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{ID: "cid-json-1", Running: false}}, nil
		}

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
		for _, key := range []string{"workspace", "target", "container", "cloned_repositories", "runtime_installed", "terminal", "warnings"} {
			if _, ok := doc[key]; !ok {
				t.Errorf("falta el campo %q en el JSON: %s", key, string(raw))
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
		if hostApp.plans[0].Steps[0].Kind() != plan.KindAttach {
			t.Errorf("esperaba AttachStep en --here, obtuvo %s", hostApp.plans[0].Steps[0].Kind())
		}
	})
}

func TestOpenErrorMappings(t *testing.T) {
	t.Run("runtime.unsupported_arch antes de tocar nada", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}

		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.arch = "mips64"

		_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "runtime.unsupported_arch" {
			t.Fatalf("error = %#v, esperaba runtime.unsupported_arch", err)
		}
		if len(applier.plans) != 0 {
			t.Error("no debía aplicar ningún plan para arquitectura no soportada")
		}
	})

	t.Run("mapeo de runtime.checksum_mismatch, runtime.download_failed y CleanupError a Warnings", func(t *testing.T) {
		cases := []struct {
			name     string
			applyErr error
			wantCode string
		}{
			{
				name:     "checksum mismatch",
				applyErr: &local.StepError{Index: 1, Err: &local.ChecksumError{URL: "https://example/node.tgz", Expected: "sha256:aa", Actual: "sha256:bb"}},
				wantCode: "runtime.checksum_mismatch",
			},
			{
				name:     "download failed",
				applyErr: &local.StepError{Index: 1, Err: &local.DownloadError{URL: "https://example/node.tgz", Err: errors.New("sin red")}},
				wantCode: "runtime.download_failed",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fx := setupOpenFixture(t, "", "", "")
				if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(fx.rootDir, 0o700); err != nil {
					t.Fatal(err)
				}
				targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error { return tc.applyErr }}
				hostApp := &openRecordingApplier{}
				deps := makeTestDeps(fx, targetApp, hostApp)

				_, err := openAt(context.Background(), fx.catalogDir, fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
				cmdErr, ok := AsError(err)
				if !ok || cmdErr.Code != tc.wantCode {
					t.Fatalf("error = %#v, esperaba %s", err, tc.wantCode)
				}
			})
		}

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

	t.Run("contenedor en marcha pero sin .yoby/devcontainer.json da workspace.not_running", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		applier := &openRecordingApplier{}
		deps := makeTestDeps(fx, applier, applier)
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{ID: "cid-run", Running: true}}, nil
		}

		_, err := attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "workspace.not_running" || !strings.Contains(cmdErr.Message, "yoby open api-fix") {
			t.Fatalf("esperaba workspace.not_running por falta de devcontainer.json, obtuvo %#v", err)
		}
	})

	t.Run("contenedor en marcha con configuración y runtime aplica AttachStep", func(t *testing.T) {
		fx := setupOpenFixture(t, "", "", "")
		cfgPath := workspace.DevcontainerConfigPath(fx.wsDir)
		if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rtPaths, _, err := target.ResolveRuntimePaths(fx.rootDir, "amd64", target.DefaultRuntimeSpec())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(rtPaths.NodeBin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(rtPaths.CLIScript), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rtPaths.NodeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rtPaths.CLIScript, []byte("// fake\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		hostApp := &openRecordingApplier{}
		deps := makeTestDeps(fx, &openRecordingApplier{}, hostApp)
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{ID: "cid-run", Running: true}}, nil
		}

		_, err = attachAt(context.Background(), fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("attachAt falló: %v", err)
		}
		if len(hostApp.plans) != 1 || len(hostApp.plans[0].Steps) != 1 || hostApp.plans[0].Steps[0].Kind() != plan.KindAttach {
			t.Fatalf("plan de attach inesperado: %#v", hostApp.plans)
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
