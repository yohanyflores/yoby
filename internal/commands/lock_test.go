package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

const resolvedLockJQ = "# @generated\nlockfile_version = 5\n\n[[tools.jq]]\nversion = \"1.7.1\"\n"

// lockFixture es un catálogo con git (proyecto api, sin archivos de mise) y
// sus dependencias falsas: Docker responde, la imagen cumple el contrato y
// `mise lock` deja mise.lock con el contenido de lockOutput, salvo que
// lockErr no sea nil. Los demás pasos se aplican de verdad.
type lockFixture struct {
	catalogDir string
	localFile  string
	tmpBase    string
	deps       lockDeps
	lockOutput string
	lockErr    error
	lockSteps  []plan.MiseLockStep
	configs    []string
	pulls      []string
	docker     int
	// onPull corre mientras «descarga» la imagen; afterLock, recién escrito
	// el lockfile, antes del commit.
	onPull    func()
	afterLock func()
}

func newLockFixture(t *testing.T, files map[string]string) *lockFixture {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	catDir := filepath.Join(xdg, "yoby", "catalog")
	base := map[string]string{
		"yoby.toml":                 "format = 1\n",
		"identities/cliente.toml":   "",
		"projects/api/project.toml": "identities = [\"cliente\"]\n",
	}
	for k, v := range files {
		base[k] = v
	}
	for rel, content := range base {
		full := filepath.Join(catDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, catDir, "init", "-q")
	runGit(t, catDir, "add", "-A")
	runGit(t, catDir, "commit", "-q", "-m", "inicial")

	fx := &lockFixture{catalogDir: catDir, localFile: filepath.Join(xdg, "yoby", "local.toml"), tmpBase: t.TempDir(), lockOutput: resolvedLockJQ}
	realExec := local.NewExecutor()
	fx.deps = lockDeps{
		applier: &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			var rest plan.Plan
			var lockStep *plan.MiseLockStep
			for _, s := range p.Steps {
				if ls, ok := s.(plan.MiseLockStep); ok {
					lockStep = &ls
					continue
				}
				// La descarga de la imagen nunca llega a Docker real.
				if pull, ok := s.(plan.ImagePullStep); ok {
					fx.pulls = append(fx.pulls, pull.Image)
					if fx.onPull != nil {
						fx.onPull()
					}
					continue
				}
				if w, ok := s.(plan.WriteFileStep); ok && strings.HasSuffix(w.Path, "/.mise/config.toml") {
					fx.configs = append(fx.configs, w.Content)
				}
				rest.Add(s)
			}
			rest.AlwaysSteps = p.AlwaysSteps
			if err := realExec.Apply(ctx, rest); err != nil {
				return err
			}
			if lockStep == nil {
				return nil
			}
			fx.lockSteps = append(fx.lockSteps, *lockStep)
			if fx.lockErr != nil {
				return &local.StepError{Index: len(p.Steps) - 1, Step: *lockStep, Err: fx.lockErr}
			}
			if err := os.WriteFile(catalog.MiseLockResultPath(lockStep.Dir), []byte(fx.lockOutput), 0o600); err != nil {
				return err
			}
			if fx.afterLock != nil {
				fx.afterLock()
			}
			return nil
		}},
		dockerCheck: func(ctx context.Context) error { fx.docker++; return nil },
		dockerInspectImage: func(ctx context.Context, imageRef string) (string, error) {
			return testExperienceID, nil
		},
		dockerImageDetails: func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{experience.ContractLabel: experience.ContractVersion, experience.ToolsLabel: "git,mise,zellij", experience.DotfilesLabel: ""}}, nil
		},
		dockerReadImageFile: testReadExperienceLockfile,
		tempDir:             func() string { return fx.tmpBase },
		ownerUID:            1000,
		ownerGID:            1000,
	}
	return fx
}

func (fx *lockFixture) head(t *testing.T) string {
	t.Helper()
	return runGit(t, fx.catalogDir, "rev-parse", "HEAD")
}

func (fx *lockFixture) assertTmpClean(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(fx.tmpBase)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("la carpeta temporal debía borrarse: %v", entries)
	}
}

func requireCode(t *testing.T, err error, code string, category ErrorCategory) *Error {
	t.Helper()
	cmdErr, ok := AsError(err)
	if !ok || cmdErr.Code != code || cmdErr.Category != category {
		t.Fatalf("error = %#v, esperaba %s", err, code)
	}
	return cmdErr
}

// "Fijar las herramientas de un proyecto" y "Resultado de fijar herramientas".
func TestProjectLock(t *testing.T) {
	t.Run("lockfile nuevo: commit solo con ese archivo, en 0644, y resultado", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil {
			t.Fatalf("lockAt: %v", err)
		}
		if res.Project != "api" || res.Path != "projects/api/mise.lock" || res.Status != catalog.LockCreated {
			t.Errorf("resultado = %+v", res)
		}
		data, err := json.Marshal(res)
		if err != nil || string(data) != `{"project":"api","path":"projects/api/mise.lock","status":"created"}` {
			t.Errorf("JSON = %s, %v", data, err)
		}
		if got := runGit(t, fx.catalogDir, "show", "--name-status", "--format=", "HEAD"); got != "A\tprojects/api/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
		lockPath := filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")
		content, _ := os.ReadFile(lockPath)
		info, _ := os.Stat(lockPath)
		if string(content) != resolvedLockJQ || info.Mode().Perm() != 0o644 {
			t.Errorf("lockfile %q con %o", content, info.Mode().Perm())
		}
		// mise lock recibió la configuración, el UID y los tokens por nombre.
		if len(fx.lockSteps) != 1 {
			t.Fatalf("se esperaba un mise lock, hubo %d", len(fx.lockSteps))
		}
		ls := fx.lockSteps[0]
		if ls.UID != 1000 || ls.GID != 1000 || ls.Image != testExperienceID ||
			!strings.HasPrefix(ls.Dir, fx.tmpBase+"/yoby-lock-") || strings.Join(ls.PassEnv, ",") != "GITHUB_TOKEN,MISE_GITHUB_TOKEN" {
			t.Errorf("MiseLockStep = %+v", ls)
		}
		fx.assertTmpClean(t)
		if res.Text() != "Lockfile projects/api/mise.lock creado" {
			t.Errorf("Text() = %q", res.Text())
		}
	})

	t.Run("sin cambios: código 0 y ningún commit nuevo", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": resolvedLockJQ,
		})
		before := fx.head(t)
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockUnchanged {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if fx.head(t) != before {
			t.Error("no debía haber commit nuevo")
		}
		fx.assertTmpClean(t)
	})

	t.Run("lockfile actualizado", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": "[[tools.jq]]\nversion = \"1.6\"\n",
		})
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockUpdated {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if got := runGit(t, fx.catalogDir, "show", "--name-status", "--format=", "HEAD"); got != "M\tprojects/api/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
	})

	t.Run("mise no puede resolver: mise.lock_failed con el diagnóstico, catálogo sin cambios y carpeta temporal borrada", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"9.9.9\"\n"})
		fx.lockErr = &local.CommandError{Op: "docker run", ExitCode: 1, Output: "mise ERROR no se encontró jq@9.9.9\n"}
		before := fx.head(t)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		cmdErr := requireCode(t, err, "mise.lock_failed", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "no se encontró jq@9.9.9") || !strings.Contains(cmdErr.Message, "GITHUB_TOKEN") {
			t.Errorf("mensaje = %q", cmdErr.Message)
		}
		if fx.head(t) != before || runGit(t, fx.catalogDir, "status", "--porcelain") != "" {
			t.Error("el catálogo no debía cambiar")
		}
		fx.assertTmpClean(t)
	})
}

// "Fijar las herramientas del perfil".
func TestProfileLock(t *testing.T) {
	t.Run("lockfile del perfil", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"profile/config.toml": "[tools]\nfd = \"10.2.0\"\n"})
		fx.lockOutput = "[[tools.fd]]\nversion = \"10.2.0\"\n"
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "", false, fx.deps)
		if err != nil {
			t.Fatalf("lockAt: %v", err)
		}
		if res.Project != "" || res.Path != "profile/mise.lock" || res.Status != catalog.LockCreated {
			t.Errorf("resultado = %+v", res)
		}
		data, _ := json.Marshal(res)
		if string(data) != `{"path":"profile/mise.lock","status":"created"}` {
			t.Errorf("JSON = %s", data)
		}
		if got := runGit(t, fx.catalogDir, "show", "--name-status", "--format=", "HEAD"); got != "A\tprofile/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
	})

	t.Run("sin profile/config.toml: mise.no_config sin ejecutar Docker", func(t *testing.T) {
		fx := newLockFixture(t, nil)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "", false, fx.deps)
		cmdErr := requireCode(t, err, "mise.no_config", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "profile/config.toml") || fx.docker != 0 {
			t.Errorf("mensaje = %q, Docker consultado %d veces", cmdErr.Message, fx.docker)
		}
	})
}

// "Comprobaciones antes de fijar herramientas", en su orden.
func TestLockPreflight(t *testing.T) {
	t.Run("catálogo inválido: código 3 sin cambios", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"profile/config.toml":     "[tools]\nfd = \"10.2.0\"\n",
			"workspaces/api-fix.toml": "project = \"api\"\ntarget = \"no-existe\"\nidentity = \"cliente\"\n",
		})
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "", false, fx.deps)
		requireCode(t, err, "catalog.invalid", CategoryCatalogInvalid)
		if fx.docker != 0 {
			t.Error("no debía consultar Docker")
		}
	})

	t.Run("proyecto inexistente: project.not_found sin Docker", func(t *testing.T) {
		fx := newLockFixture(t, nil)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "apu", true, fx.deps)
		requireCode(t, err, "project.not_found", CategoryGeneral)
		if fx.docker != 0 {
			t.Error("no debía consultar Docker")
		}
	})

	t.Run("proyecto sin mise.toml: mise.no_config sin cambios", func(t *testing.T) {
		fx := newLockFixture(t, nil)
		before := fx.head(t)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		cmdErr := requireCode(t, err, "mise.no_config", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "projects/api/mise.toml") || fx.docker != 0 || fx.head(t) != before {
			t.Errorf("mensaje = %q, Docker %d", cmdErr.Message, fx.docker)
		}
	})

	t.Run("sin identidad de git: git.identity_missing, sin lockfile ni commit, antes de Docker", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		before := fx.head(t)
		emptyGitCfg := filepath.Join(t.TempDir(), "empty-gitconfig")
		if err := os.WriteFile(emptyGitCfg, []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", emptyGitCfg)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "git.identity_missing", CategoryGeneral)
		if _, statErr := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); !errors.Is(statErr, os.ErrNotExist) {
			t.Error("no debía crearse el lockfile")
		}
		if fx.head(t) != before || fx.docker != 0 {
			t.Errorf("commit nuevo o Docker consultado (%d)", fx.docker)
		}
	})

	t.Run("Docker no disponible: docker.unavailable", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		fx.deps.dockerCheck = func(ctx context.Context) error { return local.ErrDockerUnavailable }
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
	})

	t.Run("imagen con otro contrato: experience.image_incompatible", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		fx.deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{experience.ContractLabel: "1"}}, nil
		}
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "experience.image_incompatible", CategoryGeneral)
		if len(fx.lockSteps) != 0 {
			t.Error("no debía ejecutar mise lock")
		}
	})
}

// "Configuración sin herramientas".
func TestLockWithoutTools(t *testing.T) {
	noDocker := func(ctx context.Context) error {
		return errors.New("no debía consultar Docker")
	}

	t.Run("sin herramientas ni lockfile, y sin Docker: código 0 sin commit", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tasks.saludo]\nrun = \"echo hola\"\n"})
		fx.deps.dockerCheck = noDocker
		before := fx.head(t)
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockUnchanged {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if fx.head(t) != before {
			t.Error("no debía haber commit nuevo")
		}
		if _, statErr := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); !errors.Is(statErr, os.ErrNotExist) {
			t.Error("no debía crearse el lockfile")
		}
	})

	t.Run("se quitaron todas las herramientas: borra el lockfile con su commit", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/mise.toml": "[tasks.saludo]\nrun = \"echo hola\"\n",
			"projects/api/mise.lock": resolvedLockJQ,
		})
		fx.deps.dockerCheck = noDocker
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockRemoved {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if got := runGit(t, fx.catalogDir, "show", "--name-status", "--format=", "HEAD"); got != "D\tprojects/api/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
	})

	t.Run("un hook rechaza el commit del borrado: el lockfile y el índice vuelven, y el reintento lo borra", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/mise.toml": "[tasks.saludo]\nrun = \"echo hola\"\n",
			"projects/api/mise.lock": resolvedLockJQ,
		})
		fx.deps.dockerCheck = noDocker
		// Una versión distinta de la de HEAD, preparada en el índice.
		lockPath := filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")
		staged := resolvedLockJQ + "# preparada\n"
		if err := os.WriteFile(lockPath, []byte(staged), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, fx.catalogDir, "add", "--", "projects/api/mise.lock")
		hook := filepath.Join(fx.catalogDir, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		before := fx.head(t)
		indexBefore := runGit(t, fx.catalogDir, "ls-files", "-s", "--", "projects/api/mise.lock")
		statusBefore := runGit(t, fx.catalogDir, "status", "--porcelain")
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "catalog.write_failed", CategoryGeneral)
		if data, readErr := os.ReadFile(lockPath); readErr != nil || string(data) != staged {
			t.Fatalf("el lockfile debía volver al fallar el commit: %q, %v", data, readErr)
		}
		if fx.head(t) != before {
			t.Error("no debía haber commit nuevo")
		}
		if got := runGit(t, fx.catalogDir, "ls-files", "-s", "--", "projects/api/mise.lock"); got != indexBefore {
			t.Errorf("el índice debía conservar la versión preparada:\nantes:   %q\ndespués: %q", indexBefore, got)
		}
		if got := runGit(t, fx.catalogDir, "status", "--porcelain"); got != statusBefore {
			t.Errorf("el estado cambió: antes %q, después %q", statusBefore, got)
		}

		if err := os.Remove(hook); err != nil {
			t.Fatal(err)
		}
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockRemoved {
			t.Fatalf("reintento = %+v, %v", res, err)
		}
		if got := runGit(t, fx.catalogDir, "show", "--name-status", "--format=", "HEAD"); got != "D\tprojects/api/mise.lock" {
			t.Errorf("el commit del reintento incluye %q", got)
		}
		if got := runGit(t, fx.catalogDir, "status", "--porcelain"); got != "" {
			t.Errorf("el catálogo debía quedar limpio: %q", got)
		}
	})

	t.Run("lockfile solo en el índice: se borra del disco y del índice, sin commit", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tasks.saludo]\nrun = \"echo hola\"\n"})
		fx.deps.dockerCheck = noDocker
		lockPath := filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")
		if err := os.WriteFile(lockPath, []byte(resolvedLockJQ), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, fx.catalogDir, "add", "--", "projects/api/mise.lock")
		before := fx.head(t)
		res, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockRemoved {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if fx.head(t) != before {
			t.Error("no debía haber commit nuevo")
		}
		if _, statErr := os.Stat(lockPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Error("el lockfile debía borrarse")
		}
		if got := runGit(t, fx.catalogDir, "status", "--porcelain"); got != "" {
			t.Errorf("no debía quedar el alta preparada: %q", got)
		}
		res, err = lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockUnchanged {
			t.Fatalf("reintento = %+v, %v", res, err)
		}
	})
}

// Spec capas: "Canal inválido en local.toml", y la imagen del canal de
// local.toml en `mise lock` (spec experiencia).
func TestLockExperienceChannel(t *testing.T) {
	writeLocal := func(t *testing.T, fx *lockFixture, content string) {
		t.Helper()
		if err := os.WriteFile(fx.localFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("canal inválido: config.local_invalid sin Docker ni cambios", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		writeLocal(t, fx, "experience = \"beta\"\n")
		before := fx.head(t)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		cmdErr := requireCode(t, err, "config.local_invalid", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "experience") {
			t.Errorf("el mensaje debe indicar el campo: %q", cmdErr.Message)
		}
		if fx.docker != 0 || len(fx.pulls) != 0 || fx.head(t) != before {
			t.Errorf("no debía consultar Docker (%d), descargar (%v) ni commitear", fx.docker, fx.pulls)
		}
	})
	t.Run("canal main: descarga la imagen y mise lock la usa", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		writeLocal(t, fx, "experience = \"main\"\n")
		if _, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil {
			t.Fatalf("lockAt: %v", err)
		}
		if len(fx.pulls) != 1 || fx.pulls[0] != experience.MainImageRef {
			t.Errorf("esperaba descargar %s, descargó %v", experience.MainImageRef, fx.pulls)
		}
		if len(fx.lockSteps) != 1 || fx.lockSteps[0].Image != testExperienceID {
			t.Errorf("mise lock debía usar %s: %+v", testExperienceID, fx.lockSteps)
		}
	})
	t.Run("imagen local ausente: experience.image_missing sin descargar", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		writeLocal(t, fx, "experience = \"local\"\n")
		fx.deps.dockerInspectImage = func(context.Context, string) (string, error) { return "", local.ErrDockerImageMissing }
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		cmdErr := requireCode(t, err, "experience.image_missing", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "experience/build.sh") || len(fx.pulls) != 0 {
			t.Errorf("mensaje %q, descargas %v", cmdErr.Message, fx.pulls)
		}
	})
}

const lockImportProject = "identities = [\"cliente\"]\nrepositories = [{ url = \"git@example.com:org/api.git\" }]\n"

func lockImportRecord(body string) string {
	return "format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
		catalog.URLFingerprint("git@example.com:org/api.git") + "\"\nfile = \"mise.toml\"\n\n" + body
}

func (fx *lockFixture) write(t *testing.T, rel, content string) {
	t.Helper()
	full := filepath.Join(fx.catalogDir, filepath.FromSlash(rel))
	if content == "" {
		if err := os.Remove(full); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// "Fijar las herramientas de un proyecto" y "Cambio de importación durante
// project lock" con una importación aprobada (ADR-0019).
func TestProjectLockWithImport(t *testing.T) {
	ctx := context.Background()

	t.Run("herramientas solo importadas, sin TOML manual ni checkout", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml":      lockImportProject,
			"projects/api/mise-imports.toml": lockImportRecord("[tools]\njq = \"1.7.1\"\n\n[tasks.test]\nfile = \"scripts/test.sh\"\nfile_sha256 = \"" + strings.Repeat("b", 64) + "\"\n"),
		})
		res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil {
			t.Fatalf("lockAt: %v", err)
		}
		if res.Status != catalog.LockCreated || len(fx.configs) != 1 {
			t.Fatalf("resultado = %+v, configuraciones = %d", res, len(fx.configs))
		}
		cfg := fx.configs[0]
		if !strings.Contains(cfg, "jq") || !strings.Contains(cfg, "/workspace/.mise/imported/task-") {
			t.Errorf("mise lock debe recibir la capa efectiva, con la tarea de archivo:\n%s", cfg)
		}
		if _, err := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); err != nil {
			t.Errorf("el lockfile debía crearse: %v", err)
		}
	})

	t.Run("la herramienta manual desplaza a la importada", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml":      lockImportProject,
			"projects/api/mise.toml":         "[tools]\nJQ = \"1.6\"\n",
			"projects/api/mise-imports.toml": lockImportRecord("[tools]\njq = \"1.7.1\"\n"),
		})
		if _, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil {
			t.Fatal(err)
		}
		if cfg := fx.configs[0]; !strings.Contains(cfg, "1.6") || strings.Contains(cfg, "1.7.1") {
			t.Errorf("solo debe pedirse la versión manual:\n%s", cfg)
		}
	})

	t.Run("la importación cambia antes de publicar el lockfile", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml":      lockImportProject,
			"projects/api/mise-imports.toml": lockImportRecord("[tools]\njq = \"1.7.1\"\n"),
		})
		before := fx.head(t)
		fx.deps.afterResolve = func() {
			fx.write(t, "projects/api/mise-imports.toml", lockImportRecord("[tools]\njq = \"1.8\"\n"))
		}
		_, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		cmdErr := requireCode(t, err, "mise.lock_stale", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby project lock api") {
			t.Errorf("mensaje = %q", cmdErr.Message)
		}
		if _, err := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); !os.IsNotExist(err) {
			t.Error("no debe escribirse el lockfile")
		}
		if fx.head(t) != before {
			t.Error("no debe haber commit")
		}
		fx.assertTmpClean(t)

		// Reintentar con la importación nueva fija la versión nueva.
		fx.deps.afterResolve = nil
		if _, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil {
			t.Fatalf("reintento: %v", err)
		}
	})

	t.Run("una reimportación que solo cambia tareas no invalida el lockfile", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml":      lockImportProject,
			"projects/api/mise-imports.toml": lockImportRecord("[tools]\njq = \"1.7.1\"\n"),
		})
		fx.deps.afterResolve = func() {
			fx.write(t, "projects/api/mise-imports.toml", lockImportRecord("[tools]\njq = \"1.7.1\"\n\n[tasks.t]\nrun = [\"x\"]\n"))
		}
		if res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil || res.Status != catalog.LockCreated {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("retirar el lockfile huérfano de un proyecto que solo tenía herramientas importadas", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml": lockImportProject,
			"projects/api/mise.lock":    resolvedLockJQ,
		})
		before := fx.head(t)
		res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockRemoved {
			t.Fatalf("%+v, %v", res, err)
		}
		if fx.docker != 0 || len(fx.lockSteps) != 0 {
			t.Error("retirar el lockfile no ejecuta Docker")
		}
		if fx.head(t) == before {
			t.Fatal("se esperaba un commit")
		}
		if files := runGit(t, fx.catalogDir, "show", "--name-only", "--format=", "HEAD"); files != "projects/api/mise.lock" {
			t.Errorf("el commit debe incluir solo el lockfile: %q", files)
		}
	})

	t.Run("una importación nueva durante el retiro del lockfile", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml": lockImportProject,
			"projects/api/mise.lock":    resolvedLockJQ,
		})
		fx.deps.afterResolve = func() {
			fx.write(t, "projects/api/mise-imports.toml", lockImportRecord("[tools]\njq = \"1.7.1\"\n"))
		}
		_, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "mise.lock_stale", CategoryGeneral)
		if _, err := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); err != nil {
			t.Error("el lockfile debe conservarse")
		}
	})

	t.Run("se retira la última herramienta importada y queda el TOML manual con tareas", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml":      lockImportProject,
			"projects/api/mise.toml":         "[tasks.saludo]\nrun = \"echo hola\"\n",
			"projects/api/mise-imports.toml": lockImportRecord("[tools]\njq = \"1.7.1\"\n"),
		})
		if _, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil {
			t.Fatal(err)
		}
		fx.write(t, "projects/api/mise-imports.toml", "")
		runGit(t, fx.catalogDir, "commit", "-qam", "retirar la importación")
		res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if err != nil || res.Status != catalog.LockRemoved {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("cambia una variable que usa una solicitud con plantilla", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml": lockImportProject,
			"projects/api/mise.toml":    "[vars]\nrequested = \"1.7.1\"\n[tools]\njq = \"{{vars.requested}}\"\n",
		})
		fx.deps.afterResolve = func() {
			fx.write(t, "projects/api/mise.toml", "[vars]\nrequested = \"1.6\"\n[tools]\njq = \"{{vars.requested}}\"\n")
		}
		_, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "mise.lock_stale", CategoryGeneral)
		if _, err := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); !os.IsNotExist(err) {
			t.Error("no debe escribirse el lockfile")
		}
	})

	t.Run("una opción NaN idéntica antes y después no es un cambio", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{
			"projects/api/project.toml":      lockImportProject,
			"projects/api/mise.toml":         "[tools]\njq = { version = \"1.7.1\", option = nan }\n",
			"projects/api/mise-imports.toml": lockImportRecord("[tools]\nnode = \"22\"\n"),
		})
		if res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil || res.Status != catalog.LockCreated {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("sin TOML manual, importación ni lockfile", func(t *testing.T) {
		fx := newLockFixture(t, map[string]string{"projects/api/project.toml": lockImportProject})
		_, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
		requireCode(t, err, "mise.no_config", CategoryGeneral)
	})
}

// Cancelar `project lock` deja el catálogo como antes o con el commit del
// lockfile completo (design.md, decisión 5).
func TestProjectLockCancelled(t *testing.T) {
	for _, name := range []string{"durante la descarga", "con el lockfile resuelto, antes de guardarlo"} {
		t.Run(name, func(t *testing.T) {
			fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
			if err := os.WriteFile(fx.localFile, []byte("experience = \"main\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := fx.head(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hit := false
			hook := func() { hit = true; cancel() }
			if name == "durante la descarga" {
				fx.onPull = hook
			} else {
				fx.afterLock = hook
			}
			res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
			if !hit {
				t.Fatal("no llegó al punto que cancela")
			}
			if status := runGit(t, fx.catalogDir, "status", "--porcelain"); status != "" {
				t.Fatalf("el catálogo quedó a medias: %q (err = %v)", status, err)
			}
			_, statErr := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock"))
			switch after := fx.head(t); {
			case after == before:
				if err == nil || statErr == nil {
					t.Fatalf("como antes, pero err = %v, lockfile = %v", err, statErr)
				}
			default:
				files := runGit(t, fx.catalogDir, "show", "--name-only", "--format=", "HEAD")
				if err != nil || res.Status != catalog.LockCreated || files != "projects/api/mise.lock" || statErr != nil {
					t.Fatalf("commit = %q, resultado = %+v, err = %v", files, res, err)
				}
			}
			fx.assertTmpClean(t)
		})
	}
}

// Cancelar mientras git commitea: el commit termina completo.
// cancelWhen es un contexto que se cancela en cuanto alguien pregunta por su
// error y cond se cumple: el ejecutor lo pregunta antes de cada paso.
type cancelWhen struct {
	context.Context
	cond   func() bool
	cancel context.CancelFunc
	hit    bool
}

func (c *cancelWhen) Err() error {
	if !c.hit && c.cond() {
		c.hit = true
		c.cancel()
	}
	return c.Context.Err()
}

// Cancelar con el lockfile ya escrito en el catálogo, antes del commit,
// revierte la escritura: el catálogo queda como antes.
func TestProjectLockCancelledBeforeCommit(t *testing.T) {
	fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
	lockPath := filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")
	inner, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &cancelWhen{Context: inner, cancel: cancel, cond: func() bool {
		_, err := os.Stat(lockPath)
		return err == nil
	}}
	before := fx.head(t)
	_, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
	if !ctx.hit {
		t.Fatal("no llegó a escribir el lockfile en el catálogo")
	}
	if err == nil || fx.head(t) != before {
		t.Fatalf("err = %v, HEAD cambió: %v", err, fx.head(t) != before)
	}
	if status := runGit(t, fx.catalogDir, "status", "--porcelain"); status != "" {
		t.Fatalf("el catálogo quedó a medias: %q", status)
	}
	if _, statErr := os.Stat(lockPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("el lockfile quedó: %v", statErr)
	}
	fx.assertTmpClean(t)
}

func TestProjectLockCancelledInsideCommit(t *testing.T) {
	fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
	marks := t.TempDir()
	started, proceed := filepath.Join(marks, "started"), filepath.Join(marks, "proceed")
	hook := "#!/bin/sh\ntouch '" + started + "'\nwhile [ ! -f '" + proceed + "' ]; do sleep 0.01; done\n"
	if err := os.WriteFile(filepath.Join(fx.catalogDir, ".git", "hooks", "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for {
			if _, err := os.Stat(started); err == nil {
				cancel()
				_ = os.WriteFile(proceed, nil, 0o644)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	before := fx.head(t)
	res, err := lockAt(ctx, fx.catalogDir, fx.localFile, "api", true, fx.deps)
	if _, statErr := os.Stat(started); statErr != nil {
		t.Skip("git no corrió el hook pre-commit: este caso no se puede provocar")
	}
	if err != nil || res.Status != catalog.LockCreated || fx.head(t) == before {
		t.Fatalf("resultado = %+v, err = %v", res, err)
	}
	if status := runGit(t, fx.catalogDir, "status", "--porcelain"); status != "" {
		t.Fatalf("el catálogo quedó a medias: %q", status)
	}
}

// «Fijar herramientas con la contraseña de los servicios»: el valor ficticio no
// llega al lockfile.
func TestProjectLockServicesPassword(t *testing.T) {
	files := map[string]string{"projects/api/mise.toml": "[tools]\njq = \"{{ env.YOBY_PASSWORD }}\"\n"}
	for _, broken := range []func(fx *lockFixture){
		func(fx *lockFixture) {
			fx.lockOutput = strings.Replace(resolvedLockJQ, "1.7.1", strings.ToLower(catalog.ServicesPasswordStandIn), 1)
		},
		func(fx *lockFixture) {
			fx.lockErr = &local.CommandError{Op: "docker run", ExitCode: 1, Output: "no existe jq@" + catalog.ServicesPasswordStandIn}
		},
	} {
		fx := newLockFixture(t, files)
		before := fx.head(t)
		broken(fx)
		_, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps)
		if e := requireCode(t, err, "mise.lock_failed", CategoryGeneral); !strings.Contains(e.Message, "YOBY_PASSWORD") || strings.Contains(e.Message, catalog.ServicesPasswordStandIn) {
			t.Errorf("mensaje = %q", e.Message)
		}
		if fx.head(t) != before || pathExists(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")) {
			t.Error("cambió el lockfile")
		}
	}
	fx := newLockFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1\"\n[env]\nDATABASE_URL = \"x:{{ env.YOBY_PASSWORD }}\"\n"})
	if _, err := lockAt(context.Background(), fx.catalogDir, fx.localFile, "api", true, fx.deps); err != nil {
		t.Fatal(err)
	}
	if got := fx.lockSteps[0].Env["YOBY_PASSWORD"]; got != catalog.ServicesPasswordStandIn {
		t.Errorf("YOBY_PASSWORD = %q", got)
	}
}
