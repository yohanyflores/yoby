package commands

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

func setupIsolatedEnv(t *testing.T) (xdgDir string) {
	t.Helper()

	cfgDir := t.TempDir()
	globalGitCfg := filepath.Join(cfgDir, "gitconfig")
	content := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(globalGitCfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	xdgDir = filepath.Join(cfgDir, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	// El estado del host (ADR-0038), también fuera del HOME del usuario.
	t.Setenv("XDG_STATE_HOME", filepath.Join(cfgDir, "state"))
	// Las entradas de escritorio (ADR-0041), también, y sin Hyprland: ningún
	// test busca ni enfoca las ventanas del usuario.
	t.Setenv("XDG_DATA_HOME", filepath.Join(cfgDir, "data"))
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	t.Setenv("GIT_CONFIG_GLOBAL", globalGitCfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", cfgDir)
	// Los candados del host (como el de la ficha de un workspace, ADR-0042),
	// fuera del XDG_RUNTIME_DIR del usuario. Una carpeta corta, porque ahí
	// también van sockets (máximo 108 bytes).
	run, err := os.MkdirTemp("", "yr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	t.Setenv("XDG_RUNTIME_DIR", run)
	// El candado de la ficha vive en la base estable de los candados del
	// workspace: en los tests, una propia.
	cardLocks, err := os.MkdirTemp("", "yc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cardLocks) })
	prevCard := workspaceCardLockBase
	workspaceCardLockBase = func() string { return cardLocks }
	t.Cleanup(func() { workspaceCardLockBase = prevCard })

	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		prev, had := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		key := k
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(key, prev)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
	return xdgDir
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v falló: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestInitCatalogNewAndExisting(t *testing.T) {
	t.Run("crea catálogo nuevo con estructura, primer commit y pasa validación", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		res, err := InitCatalog(ctx, "")
		if err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}

		wantPath := filepath.Join(xdg, "yoby", "catalog")
		if res.Path != wantPath || res.Cloned {
			t.Fatalf("InitResult inesperado: %+v", res)
		}

		if _, err := os.Stat(filepath.Join(wantPath, "yoby.toml")); err != nil {
			t.Fatalf("falta yoby.toml: %v", err)
		}
		for _, d := range catalog.EntityDirs {
			keep := filepath.Join(wantPath, d, ".gitkeep")
			if _, err := os.Stat(keep); err != nil {
				t.Errorf("falta %s: %v", keep, err)
			}
		}

		if count := runGit(t, wantPath, "rev-list", "--count", "HEAD"); count != "1" {
			t.Errorf("commits = %s, esperaba 1", count)
		}

		valRes, err := ValidateCatalog()
		if err != nil {
			t.Fatalf("ValidateCatalog tras init falló: %v", err)
		}
		if !valRes.Valid || valRes.Format != 1 {
			t.Errorf("ValidateResult inesperado: %+v", valRes)
		}
	})

	t.Run("rechaza ubicación existente no vacía sin modificarla", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		catDir := filepath.Join(xdg, "yoby", "catalog")
		if err := os.MkdirAll(catDir, 0o755); err != nil {
			t.Fatal(err)
		}
		sentinel := filepath.Join(catDir, "existente.txt")
		if err := os.WriteFile(sentinel, []byte("no tocar\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		_, err := InitCatalog(ctx, "")
		if err == nil {
			t.Fatal("esperaba error cuando el catálogo ya existe")
		}
		if !IsCategory(err, CategoryGeneral) {
			t.Errorf("categoría = %q, esperaba %q", CategoryOf(err), CategoryGeneral)
		}
		if !strings.Contains(err.Error(), catDir) {
			t.Errorf("el error %q debe indicar la ruta existente %s", err.Error(), catDir)
		}

		// Verificar que no se modificó el contenido ni se creó yoby.toml.
		data, readErr := os.ReadFile(sentinel)
		if readErr != nil || string(data) != "no tocar\n" {
			t.Errorf("el archivo existente se modificó: err=%v data=%q", readErr, string(data))
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "yoby.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse yoby.toml en una ubicación existente")
		}
	})
}

func TestInitCatalogCloneScenarios(t *testing.T) {
	t.Run("un origen local relativo se resuelve contra la carpeta actual", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()
		base := t.TempDir()
		if _, err := InitCatalogAt(ctx, filepath.Join(base, "origen"), ""); err != nil {
			t.Fatalf("InitCatalogAt origen falló: %v", err)
		}
		t.Chdir(base)
		dst := filepath.Join(t.TempDir(), "clon")
		rec := &recordingApplier{real: local.NewExecutor()}
		res, err := initCatalogAt(ctx, dst, "origen", rec)
		if err != nil {
			t.Fatalf("init con origen relativo falló: %v", err)
		}
		if !res.Cloned {
			t.Errorf("InitResult inesperado: %+v", res)
		}
		if _, err := os.Stat(filepath.Join(dst, "yoby.toml")); err != nil {
			t.Errorf("el catálogo debía clonarse: %v", err)
		}
		for _, st := range rec.plans[0].Steps {
			if c, ok := st.(plan.GitCloneStep); ok && c.URL != filepath.Join(base, "origen") {
				t.Errorf("el origen debía llegar absoluto al plan: %s", c.URL)
			}
		}
	})

	t.Run("clonado de catálogo recién creado sin entidades conserva los cinco directorios", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()

		src := filepath.Join(t.TempDir(), "origen")
		if _, err := InitCatalogAt(ctx, src, ""); err != nil {
			t.Fatalf("InitCatalogAt origen falló: %v", err)
		}

		dst := filepath.Join(t.TempDir(), "clon")
		res, err := InitCatalogAt(ctx, dst, src)
		if err != nil {
			t.Fatalf("InitCatalogAt clone falló: %v", err)
		}
		if !res.Cloned || res.URL != src || res.Path != dst {
			t.Errorf("InitResult inesperado: %+v", res)
		}

		for _, d := range catalog.EntityDirs {
			info, err := os.Stat(filepath.Join(dst, d))
			if err != nil || !info.IsDir() {
				t.Errorf("falta directorio %s en el clon: %v", d, err)
			}
		}
	})

	t.Run("clonado de catálogo válido con entidades", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()

		src := filepath.Join(t.TempDir(), "origen-con-entidades")
		if _, err := InitCatalogAt(ctx, src, ""); err != nil {
			t.Fatalf("InitCatalogAt origen falló: %v", err)
		}
		writeFiles := map[string]string{
			"identities/personal.toml":  "",
			"targets/dev-01.toml":       "",
			"projects/api/project.toml": "identities = [\"personal\"]\n",
			"workspaces/api-main.toml":  "project = \"api\"\ntarget = \"dev-01\"\nidentity = \"personal\"\nbranch = \"main\"\n",
		}
		for rel, content := range writeFiles {
			full := filepath.Join(src, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		runGit(t, src, "add", ".")
		runGit(t, src, "commit", "-m", "feat: agregar entidades")

		dst := filepath.Join(t.TempDir(), "clon-valido")
		if _, err := InitCatalogAt(ctx, dst, src); err != nil {
			t.Fatalf("InitCatalogAt clone válido falló: %v", err)
		}

		val, err := ValidateCatalogAt(dst, filepath.Join(t.TempDir(), "local.toml"))
		if err != nil {
			t.Fatalf("ValidateCatalogAt falló: %v", err)
		}
		if val.Counts.Workspaces != 1 || val.Counts.Projects != 1 {
			t.Errorf("conteos inesperados: %+v", val.Counts)
		}
	})

	t.Run("clonado de catálogo inválido falla con categoría CategoryCatalogInvalid, limpia el clon y permite reintentar", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()

		validSrc := filepath.Join(t.TempDir(), "origen-valido")
		if _, err := InitCatalogAt(ctx, validSrc, ""); err != nil {
			t.Fatalf("InitCatalogAt origen válido falló: %v", err)
		}

		src := filepath.Join(t.TempDir(), "origen-invalido")
		if _, err := InitCatalogAt(ctx, src, ""); err != nil {
			t.Fatalf("InitCatalogAt origen falló: %v", err)
		}
		broken := filepath.Join(src, "workspaces", "roto.toml")
		if err := os.WriteFile(broken, []byte("project = \"inexistente\"\ntarget = \"t\"\nidentity = \"i\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, src, "add", "workspaces/roto.toml")
		runGit(t, src, "commit", "-m", "chore: agregar workspace roto")

		// Caso 1: destino inexistente -> tras el fallo vuelve a no existir y reintento válido funciona.
		dst := filepath.Join(t.TempDir(), "clon-invalido")
		_, err := InitCatalogAt(ctx, dst, src)
		if err == nil {
			t.Fatal("esperaba error de validación tras clonar catálogo inválido")
		}
		if !IsCategory(err, CategoryCatalogInvalid) {
			t.Errorf("categoría = %q, esperaba %q (err=%v)", CategoryOf(err), CategoryCatalogInvalid, err)
		}
		if !strings.Contains(err.Error(), "workspaces/roto.toml") {
			t.Errorf("el error %q debe informar workspaces/roto.toml", err.Error())
		}
		if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
			t.Fatalf("el clon inválido %s debió eliminarse (stat=%v)", dst, statErr)
		}
		if _, err := InitCatalogAt(ctx, dst, validSrc); err != nil {
			t.Fatalf("reintento con URL válida tras clon inválido falló: %v", err)
		}

		// Caso 2: destino existente vacío -> tras el fallo sigue existiendo vacío y reintento válido funciona.
		emptyDst := filepath.Join(t.TempDir(), "clon-vacio")
		if err := os.MkdirAll(emptyDst, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := InitCatalogAt(ctx, emptyDst, src); !IsCategory(err, CategoryCatalogInvalid) {
			t.Fatalf("esperaba CategoryCatalogInvalid sobre destino vacío, obtuvo: %v", err)
		}
		entries, readErr := os.ReadDir(emptyDst)
		if readErr != nil {
			t.Fatalf("el directorio vacío previo %s no debió eliminarse: %v", emptyDst, readErr)
		}
		if len(entries) != 0 {
			t.Fatalf("el directorio %s debía quedar vacío, contiene %d entradas", emptyDst, len(entries))
		}
		if _, err := InitCatalogAt(ctx, emptyDst, validSrc); err != nil {
			t.Fatalf("reintento válido sobre destino vacío falló: %v", err)
		}
	})
}

func TestValidateCatalogLocalToml(t *testing.T) {
	t.Run("sintaxis inválida devuelve config.local_invalid con archivo y línea", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}

		localFile := filepath.Join(xdg, "yoby", "local.toml")
		if err := os.WriteFile(localFile, []byte("this_target = \"laptop\"\nmal = [sin cerrar\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, err := ValidateCatalog()
		if err == nil {
			t.Fatal("esperaba error por local.toml inválido")
		}
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryGeneral || cmdErr.Code != "config.local_invalid" {
			t.Fatalf("error = %#v, esperaba CategoryGeneral y config.local_invalid", err)
		}
		if !strings.Contains(err.Error(), "local.toml") || !strings.Contains(err.Error(), ":2:") {
			t.Errorf("el error %q debe indicar local.toml y la línea 2", err.Error())
		}
	})

	t.Run("campo desconocido con catálogo válido devuelve config.local_invalid", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}

		localFile := filepath.Join(xdg, "yoby", "local.toml")
		if err := os.WriteFile(localFile, []byte("this_targt = \"laptop\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, err := ValidateCatalog()
		if err == nil {
			t.Fatal("esperaba error por campo desconocido en local.toml")
		}
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryGeneral || cmdErr.Code != "config.local_invalid" {
			t.Fatalf("error = %#v, esperaba CategoryGeneral y config.local_invalid", err)
		}
		if !strings.Contains(cmdErr.Message, "local.toml") || !strings.Contains(cmdErr.Message, "this_targt") {
			t.Errorf("el error %q debe indicar local.toml y this_targt", cmdErr.Message)
		}
	})

	t.Run("llave con ruta relativa devuelve config.local_invalid", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}

		localFile := filepath.Join(xdg, "yoby", "local.toml")
		if err := os.WriteFile(localFile, []byte("[identities.cliente]\nkeys = [\".ssh/cliente\"]\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, err := ValidateCatalog()
		if err == nil {
			t.Fatal("esperaba error por ruta relativa en local.toml")
		}
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryGeneral || cmdErr.Code != "config.local_invalid" {
			t.Fatalf("error = %#v, esperaba CategoryGeneral y config.local_invalid", err)
		}
		if !strings.Contains(cmdErr.Message, "local.toml") || !strings.Contains(cmdErr.Message, "identities.cliente.keys") {
			t.Errorf("el error %q debe indicar local.toml y identities.cliente.keys", cmdErr.Message)
		}
	})

	// ADR-0040: pudo borrarse desde otro host; se avisa sin fallar.
	t.Run("this_target inexistente es un aviso con código 0", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}

		localFile := filepath.Join(xdg, "yoby", "local.toml")
		if err := os.WriteFile(localFile, []byte("this_target = \"laptop\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		res, err := ValidateCatalog()
		if err != nil {
			t.Fatalf("ValidateCatalog = %v", err)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "laptop") {
			t.Errorf("Warnings = %q, esperaba un aviso que nombre laptop", res.Warnings)
		}
		if !strings.Contains(res.Text(), "Aviso: local.toml") {
			t.Errorf("Text() = %q, esperaba el aviso", res.Text())
		}
	})

	t.Run("catálogo roto con local.toml también roto da código 3 (catalog.invalid)", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}

		brokenWS := filepath.Join(xdg, "yoby", "catalog", "workspaces", "roto.toml")
		if err := os.WriteFile(brokenWS, []byte("project = \"no-existe\"\ntarget = \"t\"\nidentity = \"i\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		localFile := filepath.Join(xdg, "yoby", "local.toml")
		if err := os.WriteFile(localFile, []byte("campo_roto = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		_, err := ValidateCatalog()
		if err == nil {
			t.Fatal("esperaba error por catálogo roto")
		}
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryCatalogInvalid || cmdErr.Code != "catalog.invalid" {
			t.Fatalf("error = %#v, esperaba CategoryCatalogInvalid y catalog.invalid (código 3)", err)
		}
	})

	t.Run("terminal válida en local.toml pasa catalog validate", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()

		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("InitCatalog falló: %v", err)
		}
		localFile := filepath.Join(xdg, "yoby", "local.toml")
		if err := os.WriteFile(localFile, []byte("terminal = \"ghostty\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		res, err := ValidateCatalog()
		if err != nil {
			t.Fatalf("ValidateCatalog falló con terminal válida: %v", err)
		}
		if !res.Valid {
			t.Errorf("ValidateCatalog esperaba Valid=true, obtuvo %+v", res)
		}
	})

	t.Run("terminal desconocida o vacía en local.toml devuelve config.local_invalid", func(t *testing.T) {
		for _, bad := range []string{"alacritty", ""} {
			xdg := setupIsolatedEnv(t)
			ctx := context.Background()

			if _, err := InitCatalog(ctx, ""); err != nil {
				t.Fatalf("InitCatalog falló: %v", err)
			}
			localFile := filepath.Join(xdg, "yoby", "local.toml")
			if err := os.WriteFile(localFile, []byte("terminal = \""+bad+"\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			_, err := ValidateCatalog()
			if err == nil {
				t.Fatalf("esperaba error para terminal = %q", bad)
			}
			cmdErr, ok := AsError(err)
			if !ok || cmdErr.Category != CategoryGeneral || cmdErr.Code != "config.local_invalid" {
				t.Fatalf("error = %#v, esperaba CategoryGeneral y config.local_invalid", err)
			}
			for _, want := range []string{"local.toml", "terminal", "kitty", "ghostty"} {
				if !strings.Contains(cmdErr.Message, want) {
					t.Errorf("mensaje %q debe mencionar %q", cmdErr.Message, want)
				}
			}
		}
	})
}

func TestInitCatalogMissingGitIdentityLeavesTargetUntouched(t *testing.T) {
	setupWithoutIdentity := func(t *testing.T) (xdgDir, globalGitCfg string) {
		t.Helper()
		cfgDir := t.TempDir()
		globalGitCfg = filepath.Join(cfgDir, "gitconfig")
		if err := os.WriteFile(globalGitCfg, []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		xdgDir = filepath.Join(cfgDir, "xdg")
		t.Setenv("XDG_CONFIG_HOME", xdgDir)
		t.Setenv("GIT_CONFIG_GLOBAL", globalGitCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		t.Setenv("HOME", cfgDir)
		for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
			prev, had := os.LookupEnv(k)
			_ = os.Unsetenv(k)
			key := k
			t.Cleanup(func() {
				if had {
					_ = os.Setenv(key, prev)
				} else {
					_ = os.Unsetenv(key)
				}
			})
		}
		return xdgDir, globalGitCfg
	}

	t.Run("ubicación inexistente permanece inexistente y reintento tras configurar funciona", func(t *testing.T) {
		xdg, globalGitCfg := setupWithoutIdentity(t)
		ctx := context.Background()
		catDir := filepath.Join(xdg, "yoby", "catalog")

		_, err := InitCatalog(ctx, "")
		if err == nil {
			t.Fatal("esperaba error por falta de identidad git")
		}
		if !IsCategory(err, CategoryGeneral) {
			t.Errorf("categoría = %q, esperaba %q", CategoryOf(err), CategoryGeneral)
		}
		if !strings.Contains(err.Error(), "git config --global user.name") || !strings.Contains(err.Error(), "git config --global user.email") {
			t.Errorf("el error %q debe explicar cómo configurar la identidad", err.Error())
		}
		if _, statErr := os.Stat(catDir); !os.IsNotExist(statErr) {
			t.Fatalf("la ubicación %s no debía crearse al faltar la identidad git (stat=%v)", catDir, statErr)
		}

		// Configurar identidad y reintentar: debe crear el catálogo completo con 1 commit.
		cfgWithIdent := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
		if err := os.WriteFile(globalGitCfg, []byte(cfgWithIdent), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatalf("reintento de InitCatalog falló: %v", err)
		}
		if count := runGit(t, catDir, "rev-list", "--count", "HEAD"); count != "1" {
			t.Errorf("commits = %s, esperaba 1", count)
		}
	})

	t.Run("ubicación existente vacía permanece vacía", func(t *testing.T) {
		xdg, _ := setupWithoutIdentity(t)
		ctx := context.Background()
		catDir := filepath.Join(xdg, "yoby", "catalog")
		if err := os.MkdirAll(catDir, 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := InitCatalog(ctx, "")
		if err == nil {
			t.Fatal("esperaba error por falta de identidad git")
		}
		entries, readErr := os.ReadDir(catDir)
		if readErr != nil {
			t.Fatalf("ReadDir(%s): %v", catDir, readErr)
		}
		if len(entries) != 0 {
			t.Errorf("la ubicación %s debía seguir vacía, contiene %d entradas", catDir, len(entries))
		}
	})
}

type failOnCommitApplier struct {
	real *local.Executor
}

func (f failOnCommitApplier) Apply(ctx context.Context, p plan.Plan) error {
	for _, s := range p.Steps {
		if s.Kind() == plan.KindGitCommit {
			return errors.New("fallo simulado en paso de commit")
		}
		if err := f.real.Apply(ctx, plan.Plan{Steps: []plan.Step{s}}); err != nil {
			return err
		}
	}
	return nil
}

func TestInitCatalogCleansUpOnMidStepFailure(t *testing.T) {
	t.Run("ubicación inexistente se limpia por completo tras fallo posterior", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()

		catDir := filepath.Join(t.TempDir(), "yoby", "catalog")
		_, err := initCatalogAt(ctx, catDir, "", failOnCommitApplier{real: local.NewExecutor()})
		if err == nil {
			t.Fatal("esperaba error en el paso de commit")
		}
		if _, statErr := os.Stat(catDir); !os.IsNotExist(statErr) {
			t.Fatalf("tras el fallo posterior, %s no debe existir (stat=%v)", catDir, statErr)
		}

		// Reintentar con el ejecutor normal funciona sin residuos.
		if _, err := InitCatalogAt(ctx, catDir, ""); err != nil {
			t.Fatalf("reintento tras fallo posterior falló: %v", err)
		}
	})

	t.Run("ubicación existente vacía vuelve a quedar vacía tras fallo posterior", func(t *testing.T) {
		setupIsolatedEnv(t)
		ctx := context.Background()

		catDir := filepath.Join(t.TempDir(), "yoby", "catalog")
		if err := os.MkdirAll(catDir, 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := initCatalogAt(ctx, catDir, "", failOnCommitApplier{real: local.NewExecutor()})
		if err == nil {
			t.Fatal("esperaba error en el paso de commit")
		}
		entries, readErr := os.ReadDir(catDir)
		if readErr != nil {
			t.Fatalf("el directorio %s que existía vacío no debió borrarse: %v", catDir, readErr)
		}
		if len(entries) != 0 {
			t.Fatalf("el directorio %s debía quedar vacío tras el fallo, tiene %d entradas", catDir, len(entries))
		}

		if _, err := InitCatalogAt(ctx, catDir, ""); err != nil {
			t.Fatalf("reintento sobre directorio vacío falló: %v", err)
		}
	})
}

func TestInitCatalogFailureMessageIsUserFacing(t *testing.T) {
	setupIsolatedEnv(t)
	ctx := context.Background()

	catDir := filepath.Join(t.TempDir(), "yoby", "catalog")
	_, err := initCatalogAt(ctx, catDir, "", failOnCommitApplier{real: local.NewExecutor()})
	if err == nil {
		t.Fatal("esperaba error en el paso de commit")
	}
	cmdErr, ok := AsError(err)
	if !ok || cmdErr.Code != "catalog.init_failed" || cmdErr.Category != CategoryGeneral {
		t.Fatalf("error = %#v, esperaba catalog.init_failed de categoría general", err)
	}
	msg := cmdErr.Message
	// El fallo simulado no es un *StepError; con uno real el mensaje no debe exponer el plan.
	if !strings.Contains(msg, "fallo simulado en paso de commit") || !strings.Contains(msg, "No quedó nada creado en "+catDir) {
		t.Errorf("mensaje sin causa o sin la indicación de que no quedó nada: %q", msg)
	}

	// Con un fallo real del ejecutor (StepError), el mensaje habla en términos del usuario.
	stepErr := &local.StepError{Index: 13, Step: plan.GitCommitStep{Dir: catDir, Files: []string{"yoby.toml"}, Message: "m"}, Err: errors.New("git commit: exit status 1: hook falló")}
	got := describeFailedStep(stepErr, "inicializar el catálogo")
	if !strings.Contains(got, "no se pudo crear el primer commit del catálogo") || !strings.Contains(got, "hook falló") {
		t.Errorf("describeFailedStep = %q", got)
	}
	for _, internal := range []string{"paso 14", "git_commit"} {
		if strings.Contains(got, internal) {
			t.Errorf("el mensaje expone detalles internos (%q): %q", internal, got)
		}
	}
}

// failAfterMkdirApplier crea el directorio del catálogo y su padre queda sin permiso de
// escritura, de modo que la limpieza posterior no puede eliminar nada.
type failAfterMkdirApplier struct {
	parent string
}

func (f failAfterMkdirApplier) Apply(ctx context.Context, p plan.Plan) error {
	if err := local.NewExecutor().Apply(ctx, plan.Plan{Steps: p.Steps[:1]}); err != nil {
		return err
	}
	if err := os.Chmod(f.parent, 0o500); err != nil {
		return err
	}
	return errors.New("fallo simulado después de crear la ubicación")
}

func TestInitCatalogReportsCleanupFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root los permisos de directorio no impiden borrar")
	}
	setupIsolatedEnv(t)
	ctx := context.Background()

	parent := filepath.Join(t.TempDir(), "yoby")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	catDir := filepath.Join(parent, "catalog")

	_, err := initCatalogAt(ctx, catDir, "", failAfterMkdirApplier{parent: parent})
	if err == nil {
		t.Fatal("esperaba error")
	}
	cmdErr, ok := AsError(err)
	if !ok || cmdErr.Category != CategoryGeneral {
		t.Fatalf("error = %#v, esperaba categoría general (código 1)", err)
	}
	for _, want := range []string{"fallo simulado después de crear la ubicación", catDir, "bórrala a mano"} {
		if !strings.Contains(cmdErr.Message, want) {
			t.Errorf("el mensaje no contiene %q: %q", want, cmdErr.Message)
		}
	}
	if strings.Contains(cmdErr.Message, "No quedó nada creado") {
		t.Errorf("no debe afirmar que no quedó nada si la limpieza falló: %q", cmdErr.Message)
	}
}

func TestValidateCatalogNotFoundVsMissingYobyToml(t *testing.T) {
	t.Run("catálogo inexistente devuelve catalog.not_found con categoría general (código 1)", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		wantPath := filepath.Join(xdg, "yoby", "catalog")

		_, err := ValidateCatalog()
		if err == nil {
			t.Fatal("esperaba error cuando el catálogo no existe")
		}
		if !IsCategory(err, CategoryGeneral) {
			t.Errorf("categoría = %q, esperaba %q", CategoryOf(err), CategoryGeneral)
		}
		cmdErr, ok := AsError(err)
		if !ok {
			t.Fatalf("esperaba *commands.Error, obtuvo %T", err)
		}
		if cmdErr.Code != "catalog.not_found" {
			t.Errorf("Code = %q, esperaba catalog.not_found", cmdErr.Code)
		}
		if !strings.Contains(cmdErr.Message, wantPath) || !strings.Contains(cmdErr.Message, "yoby init") {
			t.Errorf("Message = %q debe indicar la ruta %s y sugerir yoby init", cmdErr.Message, wantPath)
		}
	})

	t.Run("directorio existente sin yoby.toml sigue devolviendo catalog.invalid (código 3)", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		catDir := filepath.Join(xdg, "yoby", "catalog")
		if err := os.MkdirAll(catDir, 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := ValidateCatalog()
		if err == nil {
			t.Fatal("esperaba error cuando falta yoby.toml")
		}
		if !IsCategory(err, CategoryCatalogInvalid) {
			t.Errorf("categoría = %q, esperaba %q", CategoryOf(err), CategoryCatalogInvalid)
		}
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Code != "catalog.invalid" {
			t.Errorf("esperaba Code=catalog.invalid, obtuvo %+v", cmdErr)
		}
	})
}

// lockParentAfterApplier aplica el plan de verdad y después deja sin permiso de escritura
// el directorio padre, de modo que la limpieza posterior no puede eliminar la ubicación.
type lockParentAfterApplier struct {
	parent string
}

func (l lockParentAfterApplier) Apply(ctx context.Context, p plan.Plan) error {
	if err := local.NewExecutor().Apply(ctx, p); err != nil {
		return err
	}
	return os.Chmod(l.parent, 0o500)
}

func TestInitCatalogInvalidCloneAndCleanupFailureIsGeneralError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root los permisos de directorio no impiden borrar")
	}
	setupIsolatedEnv(t)
	ctx := context.Background()

	src := filepath.Join(t.TempDir(), "origen-invalido")
	if _, err := InitCatalogAt(ctx, src, ""); err != nil {
		t.Fatalf("InitCatalogAt origen falló: %v", err)
	}
	broken := filepath.Join(src, "workspaces", "roto.toml")
	if err := os.WriteFile(broken, []byte("project = \"inexistente\"\ntarget = \"t\"\nidentity = \"i\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, src, "add", "workspaces/roto.toml")
	runGit(t, src, "commit", "-m", "chore: agregar workspace roto")

	parent := filepath.Join(t.TempDir(), "yoby")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	catDir := filepath.Join(parent, "catalog")

	_, err := initCatalogAt(ctx, catDir, src, lockParentAfterApplier{parent: parent})
	if err == nil {
		t.Fatal("esperaba error")
	}
	cmdErr, ok := AsError(err)
	if !ok {
		t.Fatalf("error = %#v, esperaba *Error", err)
	}
	if cmdErr.Category != CategoryGeneral || cmdErr.Code != "catalog.init_failed" {
		t.Errorf("categoría/código = %q/%q, esperaba general (código 1) y catalog.init_failed, no catalog.invalid (código 3)", cmdErr.Category, cmdErr.Code)
	}
	for _, want := range []string{"workspaces/roto.toml", catDir, "bórrala a mano"} {
		if !strings.Contains(cmdErr.Message, want) {
			t.Errorf("el mensaje no contiene %q: %q", want, cmdErr.Message)
		}
	}
}

func TestInitCatalogCloneFailureDoesNotLeakCredentials(t *testing.T) {
	setupIsolatedEnv(t)
	ctx := context.Background()

	// Puerto 9 (discard) cerrado: el clonado falla sin salir a la red.
	const url = "https://usuario:s3cr3t-token@127.0.0.1:9/repo.git"
	catDir := filepath.Join(t.TempDir(), "yoby", "catalog")
	_, err := InitCatalogAt(ctx, catDir, url)
	if err == nil {
		t.Fatal("esperaba error al clonar de un puerto cerrado")
	}
	cmdErr, ok := AsError(err)
	if !ok {
		t.Fatalf("error = %#v, esperaba *Error", err)
	}
	if cmdErr.Code != "catalog.clone_failed" || cmdErr.Category != CategoryGeneral {
		t.Errorf("código/categoría = %q/%q, esperaba catalog.clone_failed y general", cmdErr.Code, cmdErr.Category)
	}
	for _, secret := range []string{"s3cr3t-token", "usuario"} {
		if strings.Contains(cmdErr.Message, secret) {
			t.Errorf("el mensaje filtra %q: %q", secret, cmdErr.Message)
		}
	}
}

// Spec catalogo, "Identificador de un agente incorporado": la regla la aplica
// el validador común de commands, y sus problemas se informan junto con los de
// catalog.Load.
func TestCatalogReservedAgentIDs(t *testing.T) {
	newCatalog := func(t *testing.T, files map[string]string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "catalogo")
		if _, err := InitCatalogAt(context.Background(), dir, ""); err != nil {
			t.Fatalf("InitCatalogAt: %v", err)
		}
		for rel, content := range files {
			full := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	requireReserved := func(t *testing.T, err error, alsoFile string) {
		t.Helper()
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryCatalogInvalid || cmdErr.Code != "catalog.invalid" {
			t.Fatalf("error = %#v, esperaba catalog.invalid", err)
		}
		if !strings.Contains(cmdErr.Message, "agents/claude.toml") || !strings.Contains(cmdErr.Message, "incorporado") {
			t.Errorf("el mensaje %q debe indicar agents/claude.toml y que claude es incorporado", cmdErr.Message)
		}
		if alsoFile != "" && !strings.Contains(cmdErr.Message, alsoFile) {
			t.Errorf("el mensaje %q debe informar también %s", cmdErr.Message, alsoFile)
		}
	}
	claude := "install = \"curl -fsSL https://ejemplo.dev/i.sh | bash\"\nbin = \"bin/claude\"\n"

	t.Run("catalog validate, junto con otro problema", func(t *testing.T) {
		setupIsolatedEnv(t)
		dir := newCatalog(t, map[string]string{
			"agents/claude.toml":   claude,
			"workspaces/roto.toml": "project = \"nada\"\ntarget = \"nada\"\nidentity = \"nada\"\n",
		})
		_, err := ValidateCatalogAt(dir, filepath.Join(t.TempDir(), "local.toml"))
		requireReserved(t, err, "workspaces/roto.toml")
	})

	t.Run("loadValidCatalog", func(t *testing.T) {
		setupIsolatedEnv(t)
		dir := newCatalog(t, map[string]string{"agents/claude.toml": claude})
		_, err := loadValidCatalog(dir)
		requireReserved(t, err, "")
	})

	t.Run("init al clonar rechaza el clon y lo limpia", func(t *testing.T) {
		setupIsolatedEnv(t)
		src := newCatalog(t, map[string]string{"agents/claude.toml": claude})
		runGit(t, src, "add", ".")
		runGit(t, src, "commit", "-m", "feat: agente")
		dst := filepath.Join(t.TempDir(), "clon")
		_, err := InitCatalogAt(context.Background(), dst, src)
		requireReserved(t, err, "")
		if _, statErr := os.Stat(dst); !errors.Is(statErr, os.ErrNotExist) {
			t.Error("el clon inválido debía borrarse")
		}
	})

	t.Run("un agente propio con otro identificador es válido", func(t *testing.T) {
		setupIsolatedEnv(t)
		dir := newCatalog(t, map[string]string{"agents/mi-claude.toml": claude})
		if _, err := ValidateCatalogAt(dir, filepath.Join(t.TempDir(), "local.toml")); err != nil {
			t.Fatalf("ValidateCatalogAt: %v", err)
		}
	})

	// Un agente se guarda en user/agents/<id>/ y su sesión en
	// user/identities/<perfil>/<id>/: no puede llamarse como las carpetas que
	// yoby ya usa ahí.
	t.Run("carpetas de yoby", func(t *testing.T) {
		for _, id := range []string{"bin", "runtimes", "agent"} {
			t.Run(id, func(t *testing.T) {
				setupIsolatedEnv(t)
				dir := newCatalog(t, map[string]string{"agents/" + id + ".toml": claude})
				_, err := ValidateCatalogAt(dir, filepath.Join(t.TempDir(), "local.toml"))
				cmdErr, ok := AsError(err)
				if !ok || cmdErr.Code != "catalog.invalid" {
					t.Fatalf("error = %#v, esperaba catalog.invalid", err)
				}
				if !strings.Contains(cmdErr.Message, "agents/"+id+".toml") || !strings.Contains(cmdErr.Message, "carpeta") {
					t.Errorf("el mensaje %q debe indicar agents/%s.toml y que es una carpeta de yoby", cmdErr.Message, id)
				}
			})
		}
	})

	t.Run("los nombres reservados son las carpetas reales", func(t *testing.T) {
		l := agent.NewLayout("/raiz")
		reserved := agent.ReservedIDs()
		for _, dir := range []string{filepath.Dir(l.Wrapper("x")), filepath.Dir(l.NodeDir())} {
			if rel, _ := filepath.Rel(l.Dir, dir); reserved[rel] == "" {
				t.Errorf("user/agents/%s no está reservado", rel)
			}
		}
		// La carpeta vieja del agente SSH, user/identities/<perfil>/agent/, sigue
		// en las máquinas que ya existían (ADR-0022): el literal queda reservado
		// aunque el agente SSH viva ahora en user/ssh-agents/<perfil>/.
		if agent.LegacySSHAgentDir != "agent" || !strings.Contains(reserved["agent"], "user/identities/<perfil>/agent/") {
			t.Errorf("la carpeta vieja del agente SSH no está reservada: %q", reserved["agent"])
		}
	})
}
