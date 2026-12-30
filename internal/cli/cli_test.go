package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/yohanyflores/yoby/internal/commands"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

type dummyResult struct {
	Greeting string `json:"greeting"`
}

func (r dummyResult) Text() string {
	return r.Greeting
}

func newTestApp(stdout, stderr *bytes.Buffer) *App {
	app := NewApp(stdout, stderr, "dev")
	app.root.AddCommand(
		&cobra.Command{
			Use:  "ok",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return app.runResult(func() (commands.Result, error) {
					return dummyResult{Greeting: "hola mundo"}, nil
				})
			},
		},
		&cobra.Command{
			Use:  "fail-general",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return app.runResult(func() (commands.Result, error) {
					return nil, commands.NewError(commands.CategoryGeneral, "op.failed", "falló la operación")
				})
			},
		},
		&cobra.Command{
			Use:  "fail-plain",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return app.runResult(func() (commands.Result, error) {
					return nil, errors.New("error sin envolver")
				})
			},
		},
		&cobra.Command{
			Use:  "fail-usage",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return app.runResult(func() (commands.Result, error) {
					return nil, commands.NewError(commands.CategoryUsage, "cli.usage", "argumento inválido")
				})
			},
		},
		&cobra.Command{
			Use:  "fail-catalog",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return app.runResult(func() (commands.Result, error) {
					return nil, commands.NewError(commands.CategoryCatalogInvalid, "catalog.invalid", "catálogo con errores")
				})
			},
		},
	)
	return app
}

func TestOutputTextAndJSON(t *testing.T) {
	t.Run("texto por defecto", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		app := newTestApp(&stdout, &stderr)

		code := app.Execute([]string{"ok"})
		if code != ExitOK {
			t.Fatalf("código = %d, esperaba %d", code, ExitOK)
		}
		if stdout.String() != "hola mundo\n" {
			t.Errorf("stdout = %q, esperaba %q", stdout.String(), "hola mundo\n")
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr inesperado: %q", stderr.String())
		}
	})

	t.Run("salida estructurada con --json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		app := newTestApp(&stdout, &stderr)

		code := app.Execute([]string{"ok", "--json"})
		if code != ExitOK {
			t.Fatalf("código = %d, esperaba %d", code, ExitOK)
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr inesperado: %q", stderr.String())
		}

		var decoded map[string]any
		dec := json.NewDecoder(&stdout)
		if err := dec.Decode(&decoded); err != nil {
			t.Fatalf("stdout no es JSON válido: %v (raw=%q)", err, stdout.String())
		}
		if decoded["greeting"] != "hola mundo" {
			t.Errorf("greeting = %v, esperaba %q", decoded["greeting"], "hola mundo")
		}
		// Verificar que no queda nada después del único documento JSON.
		var extra any
		if err := dec.Decode(&extra); err == nil {
			t.Fatalf("stdout contiene más de un documento JSON: extra=%v", extra)
		}
	})
}

func TestExperienceCLIPassesConfirmationAndReportsPartialFailure(t *testing.T) {
	for _, mode := range []string{"texto", "JSON"} {
		t.Run(mode, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			app := NewApp(&stdout, &stderr, "dev")
			original, _, err := app.root.Find([]string{"experience"})
			if err != nil {
				t.Fatal(err)
			}
			app.root.RemoveCommand(original)
			upgrade := func(_ context.Context, opts commands.ExperienceOptions) (commands.ExperienceResult, error) {
				if !opts.Yes || strings.Join(opts.Workspaces, ",") != "api-fix,web" {
					t.Fatalf("opciones de upgrade = %+v", opts)
				}
				if (opts.Progress == nil) != (mode == "JSON") {
					t.Fatalf("progreso para %s = %v", mode, opts.Progress)
				}
				result := commands.ExperienceResult{Workspaces: []commands.ExperienceWorkspaceResult{
					{Workspace: "api-fix", Status: "updated"},
					{Workspace: "web", Status: "failed"},
				}}
				return result, commands.NewError(commands.CategoryGeneral, "experience.upgrade_failed",
					"Workspaces actualizados [api-fix]. Workspaces fallidos [web]").WithDetails(result)
			}
			app.root.AddCommand(app.newExperienceCmd(upgrade, commands.ExperienceRollback))
			args := []string{"experience", "upgrade", "api-fix", "web", "--yes"}
			if mode == "JSON" {
				args = append(args, "--json")
			}
			if code := app.Execute(args); code != ExitError {
				t.Fatalf("código = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
			}
			if mode == "texto" {
				if stdout.Len() != 0 || !strings.Contains(stderr.String(), "actualizados [api-fix]") ||
					!strings.Contains(stderr.String(), "fallidos [web]") {
					t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
				}
				return
			}
			var wire struct {
				Error struct {
					Code    string                    `json:"code"`
					Details commands.ExperienceResult `json:"details"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &wire); err != nil || stderr.Len() != 0 ||
				wire.Error.Code != "experience.upgrade_failed" || len(wire.Error.Details.Workspaces) != 2 ||
				wire.Error.Details.Workspaces[0].Status != "updated" || wire.Error.Details.Workspaces[1].Status != "failed" {
				t.Fatalf("stdout = %q, stderr = %q, decode = %v", stdout.String(), stderr.String(), err)
			}
		})
	}
}

func TestExperienceCLIConfirmationAppliesOnlyToTheCurrentInvocation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	original, _, err := app.root.Find([]string{"experience"})
	if err != nil {
		t.Fatal(err)
	}
	app.root.RemoveCommand(original)
	var confirmations []bool
	execute := func(_ context.Context, opts commands.ExperienceOptions) (commands.ExperienceResult, error) {
		confirmations = append(confirmations, opts.Yes)
		return commands.ExperienceResult{}, nil
	}
	app.root.AddCommand(app.newExperienceCmd(execute, execute))
	if code := app.Execute([]string{"experience", "rollback", "--yes"}); code != ExitUsage {
		t.Fatalf("rollback sin workspace = %d", code)
	}
	if code := app.Execute([]string{"experience", "upgrade", "api-fix"}); code != ExitOK {
		t.Fatalf("revisión = %d, %s", code, stderr.String())
	}
	if code := app.Execute([]string{"experience", "rollback", "api-fix", "--yes"}); code != ExitOK {
		t.Fatalf("rollback confirmado = %d, %s", code, stderr.String())
	}
	if code := app.Execute([]string{"experience", "rollback", "api-fix"}); code != ExitOK {
		t.Fatalf("revisión del rollback = %d, %s", code, stderr.String())
	}
	if len(confirmations) != 3 || confirmations[0] || !confirmations[1] || confirmations[2] {
		t.Fatalf("confirmaciones por invocación = %v", confirmations)
	}
}

func TestExitCodesAndErrorFormatting(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{
			name:     "comando inexistente",
			args:     []string{"no-existe"},
			wantCode: ExitUsage,
			wantErr:  "cli.usage",
		},
		{
			name:     "opción desconocida",
			args:     []string{"ok", "--bandera-falsa"},
			wantCode: ExitUsage,
			wantErr:  "cli.usage",
		},
		{
			name:     "argumentos de más",
			args:     []string{"ok", "extra"},
			wantCode: ExitUsage,
			wantErr:  "cli.usage",
		},
		{
			name:     "error de uso desde comando",
			args:     []string{"fail-usage"},
			wantCode: ExitUsage,
			wantErr:  "cli.usage",
		},
		{
			name:     "error general tipado",
			args:     []string{"fail-general"},
			wantCode: ExitError,
			wantErr:  "op.failed",
		},
		{
			name:     "error general sin envolver",
			args:     []string{"fail-plain"},
			wantCode: ExitError,
			wantErr:  "internal.error",
		},
		{
			name:     "catálogo inválido",
			args:     []string{"fail-catalog"},
			wantCode: ExitCatalogInvalid,
			wantErr:  "catalog.invalid",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+" sin --json", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			app := newTestApp(&stdout, &stderr)

			code := app.Execute(tc.args)
			if code != tc.wantCode {
				t.Fatalf("código = %d, esperaba %d (stderr=%q)", code, tc.wantCode, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout debe estar vacío ante un error sin --json, obtuvo %q", stdout.String())
			}
			if strings.TrimSpace(stderr.String()) == "" {
				t.Errorf("stderr no debe estar vacío ante un error sin --json")
			}
		})

		t.Run(tc.name+" con --json", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			app := newTestApp(&stdout, &stderr)

			args := append(append([]string{}, tc.args...), "--json")
			code := app.Execute(args)
			if code != tc.wantCode {
				t.Fatalf("código = %d, esperaba %d (stdout=%q stderr=%q)", code, tc.wantCode, stdout.String(), stderr.String())
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr debe estar vacío con --json, obtuvo %q", stderr.String())
			}

			var env struct {
				Error *struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
				t.Fatalf("stdout no es JSON válido: %v (raw=%q)", err, stdout.String())
			}
			if env.Error == nil {
				t.Fatalf("falta campo error en JSON: %q", stdout.String())
			}
			if env.Error.Code != tc.wantErr {
				t.Errorf("error.code = %q, esperaba %q", env.Error.Code, tc.wantErr)
			}
			if env.Error.Message == "" {
				t.Errorf("error.message no debe estar vacío")
			}
		})
	}
}

func TestVersionCommand(t *testing.T) {
	t.Run("por defecto dev en texto", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"version"}, &stdout, &stderr, "")
		if code != ExitOK {
			t.Fatalf("código = %d, esperaba %d (stderr=%q)", code, ExitOK, stderr.String())
		}
		if stdout.String() != "yoby dev\n" {
			t.Errorf("stdout = %q, esperaba %q", stdout.String(), "yoby dev\n")
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr inesperado: %q", stderr.String())
		}
	})

	t.Run("con --json produce un único objeto con version", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"version", "--json"}, &stdout, &stderr, "1.2.3")
		if code != ExitOK {
			t.Fatalf("código = %d, esperaba %d (stderr=%q)", code, ExitOK, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr inesperado: %q", stderr.String())
		}

		raw := strings.TrimSpace(stdout.String())
		if raw != `{"version":"1.2.3"}` {
			t.Errorf("stdout = %q, esperaba exactamente %q", raw, `{"version":"1.2.3"}`)
		}

		dec := json.NewDecoder(&stdout)
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil {
			t.Fatalf("JSON inválido: %v", err)
		}
		if len(obj) != 1 || obj["version"] != "1.2.3" {
			t.Errorf("objeto JSON = %v, esperaba solo version=1.2.3", obj)
		}
		var extra any
		if err := dec.Decode(&extra); err == nil {
			t.Errorf("se encontró contenido adicional tras el objeto JSON: %v", extra)
		}
	})
}

func setupIsolatedCLIEnv(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	globalCfg := filepath.Join(base, "gitconfig")
	content := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(globalCfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	xdg := filepath.Join(base, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", base)
	// Ni las ventanas ni el ícono del escritorio del usuario (ADR-0041), ni
	// los sockets de sus ventanas de kitty, que apagar cerraría (ADR-0045).
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "run"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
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
	return xdg
}

func TestInitAndCatalogValidateCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)

	// 1. yoby init --json
	var stdout, stderr bytes.Buffer
	code := Run([]string{"init", "--json"}, &stdout, &stderr, "dev")
	if code != ExitOK {
		t.Fatalf("init --json código = %d, esperaba 0 (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
	var initObj map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &initObj); err != nil {
		t.Fatalf("init --json no devolvió JSON válido: %v", err)
	}
	wantCat := filepath.Join(xdg, "yoby", "catalog")
	if initObj["path"] != wantCat {
		t.Errorf("path = %v, esperaba %q", initObj["path"], wantCat)
	}

	// 2. yoby catalog validate (texto)
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"catalog", "validate"}, &stdout, &stderr, "dev")
	if code != ExitOK {
		t.Fatalf("validate código = %d, esperaba 0 (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), wantCat) {
		t.Errorf("stdout de validate = %q, esperaba ruta %q", stdout.String(), wantCat)
	}

	// 3. Introducir dos problemas distintos en el catálogo y validar (código 3 y lista completa).
	if err := os.WriteFile(filepath.Join(wantCat, "targets", "README.md"), []byte("hola\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wantCat, "workspaces", "api-fix.toml"), []byte("project = \"api\"\ntarget = \"t\"\nidentity = \"i\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Texto (stderr)
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"catalog", "validate"}, &stdout, &stderr, "dev")
	if code != ExitCatalogInvalid {
		t.Fatalf("validate roto código = %d, esperaba %d", code, ExitCatalogInvalid)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout debe estar vacío ante error sin --json, obtuvo %q", stdout.String())
	}
	errText := stderr.String()
	if !strings.Contains(errText, "targets/README.md") || !strings.Contains(errText, "workspaces/api-fix.toml") {
		t.Errorf("stderr debe listar todos los problemas, obtuvo:\n%s", errText)
	}

	// JSON (stdout)
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"catalog", "validate", "--json"}, &stdout, &stderr, "dev")
	if code != ExitCatalogInvalid {
		t.Fatalf("validate roto --json código = %d, esperaba %d", code, ExitCatalogInvalid)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr debe estar vacío con --json, obtuvo %q", stderr.String())
	}
	var errEnv struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details []any  `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &errEnv); err != nil {
		t.Fatalf("JSON de error inválido: %v (raw=%q)", err, stdout.String())
	}
	if errEnv.Error.Code != "catalog.invalid" {
		t.Errorf("error.code = %q, esperaba catalog.invalid", errEnv.Error.Code)
	}
	if len(errEnv.Error.Details) < 2 {
		t.Errorf("esperaba al menos 2 detalles en error.details, obtuvo %d", len(errEnv.Error.Details))
	}
}

func TestCatalogValidateLocalTomlErrorCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"init"}, &stdout, &stderr, "dev"); code != ExitOK {
		t.Fatalf("init código = %d, esperaba 0 (stderr=%q)", code, stderr.String())
	}

	localFile := filepath.Join(xdg, "yoby", "local.toml")
	if err := os.WriteFile(localFile, []byte("this_targt = \"laptop\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Texto: código 1, indica local.toml y el campo this_targt.
	stdout.Reset()
	stderr.Reset()
	code := Run([]string{"catalog", "validate"}, &stdout, &stderr, "dev")
	if code != ExitError {
		t.Fatalf("validate código = %d, esperaba %d (stderr=%q)", code, ExitError, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout debe estar vacío ante error sin --json, obtuvo %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "local.toml") || !strings.Contains(stderr.String(), "this_targt") {
		t.Errorf("stderr = %q, debe indicar local.toml y this_targt", stderr.String())
	}

	// JSON: código 1 y error.code = config.local_invalid (no 3).
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"catalog", "validate", "--json"}, &stdout, &stderr, "dev")
	if code != ExitError {
		t.Fatalf("validate --json código = %d, esperaba %d (stdout=%q stderr=%q)", code, ExitError, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr debe estar vacío con --json, obtuvo %q", stderr.String())
	}
	var errEnv struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &errEnv); err != nil {
		t.Fatalf("JSON inválido: %v (raw=%q)", err, stdout.String())
	}
	if errEnv.Error.Code != "config.local_invalid" {
		t.Errorf("error.code = %q, esperaba config.local_invalid", errEnv.Error.Code)
	}
	if !strings.Contains(errEnv.Error.Message, "local.toml") || !strings.Contains(errEnv.Error.Message, "this_targt") {
		t.Errorf("error.message = %q, debe indicar local.toml y this_targt", errEnv.Error.Message)
	}
}

// `yoby project import-mise`: combinaciones inválidas (código 2) y el detalle
// de un error de aplicación, que lleva la revisión completa.
func TestProjectImportMiseCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Run(args, &stdout, &stderr, "dev")
		return code, stdout.String(), stderr.String()
	}
	for _, args := range [][]string{
		{"init"},
		{"target", "add", "laptop", "--root", root, "--this-machine"},
		{"identity", "add", "cliente"},
		{"project", "create", "api", "--identity", "cliente", "--repo", "git@example.com:org/api.git"},
	} {
		if code, _, stderr := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s", args, code, stderr)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")
	checkout := filepath.Join(root, "workspaces", "api-fix", "repositories", "api")
	for path, content := range map[string]string{
		filepath.Join(cat, "workspaces", "api-fix.toml"):   "project = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
		filepath.Join(cat, "projects", "api", "mise.toml"): "[tasks.test]\nrun = \"make test\"\n",
		filepath.Join(checkout, "mise.toml"):               "[tools]\nnode = \"22\"\n\n[tasks.test]\nrun = \"npm test\"\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	invalid := [][]string{
		{"project", "import-mise", "api"},
		{"project", "import-mise", "api", "--clear", "--from", "api-fix"},
		{"project", "import-mise", "api", "--clear", "--tool", "node"},
		{"project", "import-mise", "api", "--clear", "--task", "test", "--yes"},
		{"project", "import-mise", "api", "--tool", "node"},
		{"project", "import-mise", "--from", "api-fix"},
		{"project", "import-mise", "api", "--from", ""},
		{"project", "import-mise", "api", "--clear", "--from="},
		{"project", "import-mise", "api", "--clear", "--from=", "--yes"},
	}
	for _, args := range invalid {
		code, stdout, _ := run(append(args, "--json")...)
		if code != ExitUsage || !strings.Contains(stdout, `"code":"cli.usage"`) {
			t.Errorf("%v: código %d, salida %s", args, code, stdout)
		}
	}

	code, stdout, _ := run("project", "import-mise", "api", "--from", "api-fix", "--yes", "--json")
	if code != ExitError {
		t.Fatalf("conflicto: código %d: %s", code, stdout)
	}
	var env struct {
		Error struct {
			Code    string                    `json:"code"`
			Details commands.MiseImportResult `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("JSON inválido: %v: %s", err, stdout)
	}
	if env.Error.Code != "mise.import_conflict" || len(env.Error.Details.Conflicts) != 1 ||
		env.Error.Details.Conflicts[0].Name != "test" || env.Error.Details.Conflicts[0].Manual != "test" {
		t.Errorf("error = %+v", env.Error)
	}
	if _, err := os.Stat(filepath.Join(cat, "projects", "api", "mise-imports.toml")); !os.IsNotExist(err) {
		t.Error("no debe escribirse el registro")
	}
	code, _, stderr := run("project", "import-mise", "api", "--from", "api-fix", "--yes")
	if code != ExitError || !strings.Contains(stderr, "tarea test") || !strings.Contains(stderr, "projects/api/mise.toml") {
		t.Errorf("texto: código %d: %s", code, stderr)
	}
}

// Los flags no pasan de una ejecución a la siguiente en la misma App: una
// revisión después de un --yes no aplica nada (revisión de la
// implementación, hallazgo 6).
func TestImportMiseFlagsResetBetweenExecutions(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(args ...string) (int, string) {
		stdout.Reset()
		stderr.Reset()
		code := app.Execute(args)
		return code, stdout.String() + stderr.String()
	}
	for _, args := range [][]string{
		{"init"},
		{"target", "add", "laptop", "--root", root, "--this-machine"},
		{"identity", "add", "cliente"},
		{"project", "create", "api", "--identity", "cliente", "--repo", "git@example.com:org/api.git"},
	} {
		if code, out := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s", args, code, out)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")
	checkout := filepath.Join(root, "workspaces", "api-fix", "repositories", "api")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(cat, "workspaces", "api-fix.toml"), "project = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n")
	write(filepath.Join(checkout, "mise.toml"), "[tools]\nnode = \"22\"\njq = \"1.7\"\n")

	if code, out := run("project", "import-mise", "api", "--from", "api-fix", "--tool", "node", "--yes", "--json"); code != ExitOK || !strings.Contains(out, `"status":"created"`) {
		t.Fatalf("aplicar: %d %s", code, out)
	}
	record := filepath.Join(cat, "projects", "api", "mise-imports.toml")
	before, _ := os.ReadFile(record)

	write(filepath.Join(checkout, "mise.toml"), "[tools]\nnode = \"24\"\njq = \"1.7\"\n")
	code, out := run("project", "import-mise", "api", "--from", "api-fix", "--json")
	if code != ExitOK || !strings.Contains(out, `"status":"review"`) || !strings.Contains(out, `"explicit_selection":false`) {
		t.Fatalf("la revisión no debe heredar --yes ni --tool: %d %s", code, out)
	}
	if after, _ := os.ReadFile(record); string(after) != string(before) {
		t.Errorf("la revisión modificó el registro:\n%s", after)
	}
	if code, out := run("project", "import-mise", "api", "--clear"); code != ExitOK || !strings.Contains(out, "--clear --yes") {
		t.Errorf("--clear sin --yes solo revisa: %d %s", code, out)
	}
	if _, err := os.Stat(record); err != nil {
		t.Error("el registro debe seguir")
	}
}

// project edit con identidades y repositorios, y project delete, en texto y
// en --json; las opciones no pasan de una ejecución a la siguiente.
func TestProjectEditAndDeleteCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(args ...string) (int, string) {
		stdout.Reset()
		stderr.Reset()
		code := app.Execute(args)
		return code, stdout.String() + stderr.String()
	}
	for _, args := range [][]string{
		{"init"},
		{"target", "add", "laptop", "--root", t.TempDir(), "--this-machine"},
		{"identity", "add", "cliente"},
		{"identity", "add", "personal"},
		{"project", "create", "api", "--identity", "cliente", "--repo", "git@example.com:org/api.git"},
		{"project", "create", "viejo"},
	} {
		if code, out := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s", args, code, out)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")

	code, out := run("project", "edit", "api")
	if code != ExitUsage || !strings.Contains(out, "--identity") || !strings.Contains(out, "--no-repos") {
		t.Errorf("sin opciones: %d %s", code, out)
	}
	if code, out := run("project", "edit", "api", "--repo", "git@example.com:org/a.git", "--no-repos"); code != ExitUsage {
		t.Errorf("--repo con --no-repos: %d %s", code, out)
	}
	code, out = run("project", "edit", "api", "--identity", "personal", "--repo", "git@example.com:org/api.git", "--repo", "git@example.com:org/shared.git", "--json")
	if code != ExitOK || !strings.Contains(out, `"identities":["personal"]`) || !strings.Contains(out, `{"name":"shared","url":"git@example.com:org/shared.git"}`) {
		t.Fatalf("editar: %d %s", code, out)
	}
	code, out = run("project", "edit", "api", "--no-repos")
	if code != ExitOK || !strings.Contains(out, "Repositorios: -") || !strings.Contains(out, "Identidades: personal") {
		t.Errorf("sin repositorios: %d %s", code, out)
	}
	// --no-repos no sigue en la ejecución siguiente.
	if code, out := run("project", "edit", "api", "--label", "acme"); code != ExitOK || strings.Contains(out, "nada que cambiar") {
		t.Errorf("label: %d %s", code, out)
	}
	code, out = run("project", "edit", "api", "--identity", "nadie", "--json")
	if code != ExitError || !strings.Contains(out, `"code":"project.invalid_identity"`) || !strings.Contains(out, `"field":"identities"`) {
		t.Errorf("identidad que no existe: %d %s", code, out)
	}

	if code, out := run("project", "delete", "viejo"); code != ExitOK || !strings.Contains(out, "Proyecto viejo borrado del catálogo.") {
		t.Errorf("borrar: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(cat, "projects", "viejo")); !os.IsNotExist(err) {
		t.Errorf("quedó projects/viejo: %v", err)
	}
	if code, out := run("project", "delete", "viejo", "--json"); code != ExitError || !strings.Contains(out, `"code":"project.not_found"`) {
		t.Errorf("borrar otra vez: %d %s", code, out)
	}
	if code, out := run("project", "delete", "api", "--json"); code != ExitOK || !strings.Contains(out, `"deleted":true`) {
		t.Errorf("borrar en --json: %d %s", code, out)
	}
}

func TestLaneCLIUsageAndEmptyListJSON(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(args ...string) (int, string, string) {
		stdout.Reset()
		stderr.Reset()
		code := app.Execute(args)
		return code, stdout.String(), stderr.String()
	}
	for _, args := range [][]string{
		{"init"},
		{"target", "add", "laptop", "--root", root, "--this-machine"},
		{"identity", "add", "cliente"},
		{"project", "create", "api", "--identity", "cliente", "--repo", "git@example.com:org/api.git"},
	} {
		if code, out, errOut := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s %s", args, code, out, errOut)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")
	wsToml := filepath.Join(cat, "workspaces", "api-fix.toml")
	if err := os.MkdirAll(filepath.Dir(wsToml), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wsToml, []byte("project = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Flags incompatibles y nombres inválidos -> código 2 y cli.usage.
	usageCases := [][]string{
		{"lane", "open", "api-fix", "fix-1", "--here", "--json"},
		{"lane", "open", "api-fix", "fix-1", "--resume", "--from", "main", "--json"},
		{"lane", "open", "api-fix", "../fix-1", "--json"},
		{"attach", "api-fix", "--lane", "fix-1", "--json"},
		{"lane", "close", "api-fix", "../bad", "--json"},
	}
	for _, args := range usageCases {
		code, out, _ := run(args...)
		if code != ExitUsage || !strings.Contains(out, `"code":"cli.usage"`) {
			t.Errorf("%v: código %d, stdout=%s", args, code, out)
		}
	}

	// El subcomando oculto del relevo no debe listarse en la ayuda.
	helpCode, helpOut, _ := run("--help")
	if helpCode != ExitOK || strings.Contains(helpOut, commands.GitRelayHiddenSubcommand) {
		t.Fatalf("--help no debe listar %q: code=%d out=%q", commands.GitRelayHiddenSubcommand, helpCode, helpOut)
	}

	// lane list vacío con JSON usando manejador inyectado en newLaneCmd.
	origLane, _, err := app.root.Find([]string{"lane"})
	if err != nil {
		t.Fatal(err)
	}
	app.root.RemoveCommand(origLane)
	var gotListOpts commands.LaneListOptions
	app.root.AddCommand(app.newLaneCmd(laneHandlers{
		open:  commands.LaneOpen,
		close: commands.LaneClose,
		diff:  commands.LaneDiff,
		apply: commands.LaneApply,
		list: func(_ context.Context, opts commands.LaneListOptions) (commands.LaneListResult, error) {
			gotListOpts = opts
			return commands.LaneListResult{
				Workspace: opts.Workspace,
				Target:    "laptop",
			}, nil
		},
	}))

	code, out, errOut := run("lane", "list", "api-fix", "--json")
	if code != ExitOK {
		t.Fatalf("lane list --json falló (%d): %s %s", code, out, errOut)
	}
	if gotListOpts.Workspace != "api-fix" {
		t.Fatalf("LaneListOptions = %+v", gotListOpts)
	}
	var listDoc struct {
		Workspace string `json:"workspace"`
		Target    string `json:"target"`
	}
	if err := json.Unmarshal([]byte(out), &listDoc); err != nil {
		t.Fatalf("JSON inválido: %v (%s)", err, out)
	}
	if listDoc.Workspace != "api-fix" || listDoc.Target != "laptop" {
		t.Errorf("lane list vacío inesperado: %+v (%s)", listDoc, out)
	}
}

func TestLaneDiffAndApplyCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(args ...string) (int, string, string) {
		stdout.Reset()
		stderr.Reset()
		code := app.Execute(args)
		return code, stdout.String(), stderr.String()
	}
	for _, args := range [][]string{
		{"init"},
		{"target", "add", "laptop", "--root", root, "--this-machine"},
		{"identity", "add", "cliente"},
		{"project", "create", "api", "--identity", "cliente", "--repo", "git@example.com:org/api.git", "--repo", "git@example.com:org/shared.git"},
	} {
		if code, out, errOut := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s %s", args, code, out, errOut)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")
	wsToml := filepath.Join(cat, "workspaces", "lane-int-unit.toml")
	if err := os.MkdirAll(filepath.Dir(wsToml), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wsToml, []byte("project = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Errores de uso (código 2 y cli.usage): --base mal formado, repo ajeno, repetido y -m con Yoby-Lane:.
	usageCases := [][]string{
		{"lane", "diff", "lane-int-unit", "fix-1", "--base", "api", "--json"},
		{"lane", "diff", "lane-int-unit", "fix-1", "--base", "=HEAD", "--json"},
		{"lane", "diff", "lane-int-unit", "fix-1", "--base", "api=", "--json"},
		{"lane", "diff", "lane-int-unit", "fix-1", "--base", "ajeno=HEAD", "--json"},
		{"lane", "diff", "lane-int-unit", "fix-1", "--base", "api=HEAD", "--base", "api=HEAD", "--json"},
		{"lane", "apply", "lane-int-unit", "fix-1", "--base", "api", "--json"},
		{"lane", "apply", "lane-int-unit", "fix-1", "--base", "ajeno=HEAD", "--json"},
		{"lane", "apply", "lane-int-unit", "fix-1", "--base", "api=HEAD", "--base", "api=HEAD", "--json"},
		{"lane", "apply", "lane-int-unit", "fix-1", "-m", "titulo\n\nYoby-Lane: falsa a b", "--json"},
	}
	for _, args := range usageCases {
		code, out, errOut := run(args...)
		if code != ExitUsage || !strings.Contains(out, `"code":"cli.usage"`) || errOut != "" {
			t.Errorf("%v: código=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}

	// Verificar que el error de -m reservado en texto va por stderr con código 2 y stdout vacío.
	code, out, errOut := run("lane", "apply", "lane-int-unit", "fix-1", "-m", "Yoby-Lane: reservada")
	if code != ExitUsage || out != "" || !strings.Contains(errOut, "Yoby-Lane:") {
		t.Errorf("-m reservado en texto: código=%d stdout=%q stderr=%q", code, out, errOut)
	}

	// Reset de flags entre invocaciones en la misma App y serialización JSON de diff/apply
	// con manejadores inyectados en newLaneCmd.
	origLane, _, err := app.root.Find([]string{"lane"})
	if err != nil {
		t.Fatal(err)
	}
	app.root.RemoveCommand(origLane)
	var diffCalls []commands.LaneDiffOptions
	var applyCalls []commands.LaneApplyOptions
	app.root.AddCommand(app.newLaneCmd(laneHandlers{
		open:  commands.LaneOpen,
		list:  commands.LaneList,
		close: commands.LaneClose,
		diff: func(_ context.Context, opts commands.LaneDiffOptions) (commands.LaneDiffResult, error) {
			diffCalls = append(diffCalls, opts)
			return commands.LaneDiffResult{
				Workspace: opts.Workspace,
				Target:    "laptop",
				Lane:      opts.Lane,
			}, nil
		},
		apply: func(_ context.Context, opts commands.LaneApplyOptions) (commands.LaneApplyResult, error) {
			applyCalls = append(applyCalls, opts)
			return commands.LaneApplyResult{
				Workspace: opts.Workspace,
				Target:    "laptop",
				Lane:      opts.Lane,
				Applied:   []commands.LaneAppliedRepo{},
			}, nil
		},
	}))

	code, out, errOut = run("lane", "diff", "lane-int-unit", "fix-1", "--base", "api=HEAD", "--base", "shared=main", "--json")
	if code != ExitOK || errOut != "" || !strings.Contains(out, `"lane":"fix-1"`) {
		t.Fatalf("diff #1: código=%d stdout=%q stderr=%q", code, out, errOut)
	}
	code, out, errOut = run("lane", "diff", "lane-int-unit", "fix-2", "--json")
	if code != ExitOK || errOut != "" || !strings.Contains(out, `"lane":"fix-2"`) {
		t.Fatalf("diff #2: código=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if len(diffCalls) != 2 || len(diffCalls[0].Base) != 2 || len(diffCalls[1].Base) != 0 {
		t.Fatalf("reset de --base en diff falló: %+v", diffCalls)
	}

	code, out, errOut = run("lane", "apply", "lane-int-unit", "fix-1", "--strict", "-m", "mensaje", "--base", "api=HEAD", "--json")
	if code != ExitOK || errOut != "" || !strings.Contains(out, `"lane":"fix-1"`) {
		t.Fatalf("apply #1: código=%d stdout=%q stderr=%q", code, out, errOut)
	}
	code, out, errOut = run("lane", "apply", "lane-int-unit", "fix-2", "--json")
	if code != ExitOK || errOut != "" || !strings.Contains(out, `"lane":"fix-2"`) {
		t.Fatalf("apply #2: código=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if len(applyCalls) != 2 || !applyCalls[0].Strict || applyCalls[0].Message != "mensaje" || len(applyCalls[0].Base) != 1 ||
		applyCalls[1].Strict || applyCalls[1].Message != "" || len(applyCalls[1].Base) != 0 {
		t.Fatalf("reset de flags en apply falló: %+v", applyCalls)
	}
}

// Los subcomandos ocultos del target remoto no aparecen en la ayuda y se
// pueden invocar: el servidor saluda y termina con la entrada vacía, y el
// attach rechaza lo que no es un único paso attach.
func TestTargetHiddenSubcommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(stdin string, args ...string) (int, string, string) {
		stdout.Reset()
		stderr.Reset()
		app.root.SetIn(strings.NewReader(stdin))
		code := app.Execute(args)
		return code, stdout.String(), stderr.String()
	}

	code, help, _ := run("", "--help")
	if code != ExitOK {
		t.Fatalf("--help: código %d", code)
	}
	for _, hidden := range []string{commands.TargetServeHiddenSubcommand, commands.TargetAttachHiddenSubcommand,
		commands.TargetSendHiddenSubcommand, commands.TargetReceiveHiddenSubcommand} {
		if strings.Contains(help, hidden) {
			t.Errorf("--help no debe listar %q:\n%s", hidden, help)
		}
	}

	code, out, errOut := run("", commands.TargetServeHiddenSubcommand)
	if code != ExitOK {
		t.Fatalf("servidor: código %d, stderr=%s", code, errOut)
	}
	client, err := remote.NewClient(strings.NewReader(out), io.Discard)
	if err != nil {
		t.Fatalf("el servidor no saludó: %v (salida %q)", err, out)
	}
	hello := client.Hello()
	home, _ := os.UserHomeDir()
	if len(hello.Fingerprint) != 64 || hello.Home != home || hello.UID != os.Getuid() || hello.OS == "" || hello.Arch == "" {
		t.Fatalf("saludo = %+v", hello)
	}

	mkdir, _ := plan.MarshalStep(plan.MkdirStep{Path: "/tmp/x"})
	for name, arg := range map[string]string{
		"no es base64url": "%%%",
		"no es un paso":   base64.RawURLEncoding.EncodeToString([]byte(`{"kind":"nada"}`)),
		"otro paso":       base64.RawURLEncoding.EncodeToString(mkdir),
	} {
		code, out, _ := run("", commands.TargetAttachHiddenSubcommand, arg, "--json")
		if code != ExitUsage || !strings.Contains(out, `"code":"target.attach_invalid"`) {
			t.Errorf("attach %s: código %d, stdout=%s", name, code, out)
		}
	}
	if code, _, _ := run("", commands.TargetAttachHiddenSubcommand); code != ExitUsage {
		t.Errorf("attach sin paso: código %d", code)
	}

	// Las transferencias escriben la marca y, sin pedido, responden con un
	// error tipado enmarcado.
	for _, sub := range []string{commands.TargetSendHiddenSubcommand, commands.TargetReceiveHiddenSubcommand} {
		code, out, errOut := run("", sub)
		if code != ExitOK || !strings.HasPrefix(out, remote.Marker) || !strings.Contains(out, "target.transfer_invalid") {
			t.Errorf("%s sin pedido: código %d, stdout=%q, stderr=%s", sub, code, out, errOut)
		}
	}
}

// `yoby target check` falla sin conectarse con un target que no existe o que
// no se puede alcanzar, en texto y en --json.
func TestTargetCheckCLI(t *testing.T) {
	setupIsolatedCLIEnv(t)
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Run(args, &stdout, &stderr, "dev")
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := run("init"); code != ExitOK {
		t.Fatalf("init = %d: %s", code, stderr)
	}
	if code, _, stderr := run("target", "add", "laptop", "--this-machine"); code != ExitOK {
		t.Fatalf("target add laptop = %d: %s", code, stderr)
	}
	if code, _, stderr := run("target", "add", "desktop"); code != ExitOK {
		t.Fatalf("target add desktop = %d: %s", code, stderr)
	}

	code, stdout, _ := run("target", "check", "nada", "--json")
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || code != ExitError || env.Error.Code != "target.not_found" {
		t.Errorf("target check nada = %d, %q", code, stdout)
	}
	code, _, stderr := run("target", "check", "desktop")
	if code != ExitError || !strings.Contains(stderr, "alias") {
		t.Errorf("target check desktop = %d, %q", code, stderr)
	}
	if code, _, _ := run("target", "check"); code != ExitUsage {
		t.Errorf("target check sin id = %d", code)
	}
}

func TestProfileShowAndProjectListCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(args ...string) (int, string) {
		stdout.Reset()
		stderr.Reset()
		code := app.Execute(args)
		return code, stdout.String() + stderr.String()
	}
	for _, args := range [][]string{{"init"}, {"project", "create", "api"}} {
		if code, out := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s", args, code, out)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")

	// Sin perfil.
	if code, out := run("profile", "show"); code != ExitOK || !strings.Contains(out, "no declara herramientas, dotfiles ni carpetas") {
		t.Errorf("sin perfil: %d %s", code, out)
	}
	if err := os.WriteFile(filepath.Join(cat, "profile", "config.toml"), []byte("[tools]\nfd = \"10\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := run("profile", "show", "--json"); code != ExitOK || !strings.Contains(out, `"tools":[{"name":"fd","in_lock":false}]`) {
		t.Errorf("--json: %d %s", code, out)
	}
	if code, out := run("profile", "show"); code != ExitOK || !strings.Contains(out, "fd") || !strings.Contains(out, "sin fijar") {
		t.Errorf("texto: %d %s", code, out)
	}
	if err := os.WriteFile(filepath.Join(cat, "profile", "config.toml"), []byte("[tools\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := run("profile", "show"); code != ExitCatalogInvalid {
		t.Errorf("catálogo inválido: %d %s", code, out)
	}
	if err := os.Remove(filepath.Join(cat, "profile", "config.toml")); err != nil {
		t.Fatal(err)
	}

	// El texto de project list no cambia; el JSON suma herramientas y lockfile.
	if err := os.WriteFile(filepath.Join(cat, "projects", "api", "mise.toml"), []byte("[tools]\njq = \"1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := run("project", "list")
	if code != ExitOK || out != "PROYECTO  LABELS  PERFILES  REPOSITORIOS  WORKSPACES\napi       -       -         -             -\n" {
		t.Errorf("texto: %d %q", code, out)
	}
	if code, out := run("project", "list", "--json"); code != ExitOK || !strings.Contains(out, `"tools":[{"name":"jq","origin":"manual","in_lock":false}]`) ||
		!strings.Contains(out, `"lock":{"path":"projects/api/mise.lock","exists":false,"complete":false}`) {
		t.Errorf("json: %d %s", code, out)
	}
}

func TestEditMiseCLI(t *testing.T) {
	xdg := setupIsolatedCLIEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	run := func(args ...string) (int, string) {
		stdout.Reset()
		stderr.Reset()
		code := app.Execute(args)
		return code, stdout.String() + stderr.String()
	}
	for _, args := range [][]string{{"init"}, {"project", "create", "api"}} {
		if code, out := run(args...); code != ExitOK {
			t.Fatalf("%v: código %d: %s", args, code, out)
		}
	}
	cat := filepath.Join(xdg, "yoby", "catalog")
	// Un editor falso, por ruta absoluta: no se busca en el PATH.
	editor := func(body string) string {
		p := filepath.Join(t.TempDir(), "ed")
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv("EDITOR", "")
	t.Setenv("VISUAL", editor(`printf '[tools]\nyq = "4"\n' > "$1"`))
	if code, out := run("project", "edit-mise", "api"); code != ExitOK || !strings.Contains(out, "guardado") || !strings.Contains(out, "yoby project lock api") {
		t.Fatalf("project edit-mise: %d %s", code, out)
	}
	if data, _ := os.ReadFile(filepath.Join(cat, "projects", "api", "mise.toml")); string(data) != "[tools]\nyq = \"4\"\n" {
		t.Errorf("mise.toml = %q", data)
	}
	t.Setenv("VISUAL", editor("exit 0"))
	if code, out := run("profile", "edit-mise"); code != ExitOK || !strings.Contains(out, "sin cambios") {
		t.Errorf("profile edit-mise: %d %s", code, out)
	}
	for _, args := range [][]string{{"profile", "edit-mise", "--json"}, {"project", "edit-mise", "api", "--json"}} {
		if code, out := run(args...); code != ExitUsage || !strings.Contains(out, "cli.usage") {
			t.Errorf("%v: %d %s", args, code, out)
		}
	}
}
