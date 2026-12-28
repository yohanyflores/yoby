package commands

import (
	"context"
	"encoding/json"
	"github.com/yohanyflores/yoby/internal/target"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

const importRepoURL = "git@example.com:org/api.git"

// importFixture es un catálogo con git: el proyecto api (principal `api`), el
// workspace api-fix en el target local `laptop` y otro proyecto `web` con su
// workspace web-fix. El checkout de api-fix vive en checkout.
type importFixture struct {
	catalogDir string
	localFile  string
	rootDir    string
	checkout   string
	deps       miseImportDeps
}

func newImportFixture(t *testing.T, files map[string]string) *importFixture {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	rootDir := t.TempDir()
	catDir := filepath.Join(xdg, "yoby", "catalog")
	base := map[string]string{
		"yoby.toml":                    "format = 1\n",
		"identities/cliente.toml":      "",
		"targets/laptop.toml":          "id = \"laptop\"\nroot = \"" + rootDir + "\"\n",
		"targets/servidor.toml":        "id = \"servidor\"\nssh = \"servidor\"\n",
		"projects/api/project.toml":    "identities = [\"cliente\"]\nrepositories = [{ url = \"" + importRepoURL + "\" }]\n",
		"projects/web/project.toml":    "identities = [\"cliente\"]\nrepositories = [{ url = \"git@example.com:org/web.git\" }]\n",
		"workspaces/api-fix.toml":      "project = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
		"workspaces/api-remoto.toml":   "project = \"api\"\ntarget = \"servidor\"\nidentity = \"cliente\"\n",
		"targets/otra.toml":            "id = \"otra\"\n",
		"workspaces/api-otra.toml":     "project = \"api\"\ntarget = \"otra\"\nidentity = \"cliente\"\n",
		"workspaces/web-fix.toml":      "project = \"web\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
		"workspaces/api-sin-repo.toml": "project = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
	}
	for k, v := range files {
		if v == "" {
			delete(base, k)
			continue
		}
		base[k] = v
	}
	writeTree(t, catDir, base)
	runGit(t, catDir, "init", "-q")
	runGit(t, catDir, "add", "-A")
	runGit(t, catDir, "commit", "-q", "-m", "inicial")
	localFile := filepath.Join(xdg, "yoby", "local.toml")
	if err := os.WriteFile(localFile, []byte("this_target = \"laptop\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkout := filepath.Join(rootDir, "workspaces", "api-fix", "repositories", "api")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	return &importFixture{
		catalogDir: catDir,
		localFile:  localFile,
		rootDir:    rootDir,
		checkout:   checkout,
		deps:       miseImportDeps{applier: local.NewExecutor(), ownerUID: os.Getuid()},
	}
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (fx *importFixture) source(t *testing.T, files map[string]string) {
	t.Helper()
	writeTree(t, fx.checkout, files)
}

func (fx *importFixture) run(opts ProjectImportMiseOptions) (MiseImportResult, error) {
	if opts.Project == "" {
		opts.Project = "api"
	}
	return importMiseAt(context.Background(), fx.catalogDir, fx.localFile, opts, fx.deps)
}

func (fx *importFixture) head(t *testing.T) string {
	t.Helper()
	return runGit(t, fx.catalogDir, "rev-parse", "HEAD")
}

func (fx *importFixture) record(t *testing.T) (string, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fx.catalogDir, "projects", "api", "mise-imports.toml"))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data), true
}

func entryNames(entries []MiseImportEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Kind+":"+e.Name)
	}
	return out
}

const importSource = `[env]
DEL_REPO = "1"

[settings]
experimental = true

[hooks]
enter = "echo hola"

[tools]
node = "22"
jq = ["1.7.1"]
"aqua:BurntSushi/ripgrep" = "14"
python = "path:./tools/python"

[tasks.test]
run = "npm test"
dir = "web"

[tasks.build]
file = "scripts/build.sh"
depends = ["test"]

[tasks.deploy]
run = "echo {{env.X}}"
`

func importSourceFiles() map[string]string {
	return map[string]string{
		"mise.toml":        importSource,
		"web/package.json": "{}",
		"scripts/build.sh": "#!/bin/sh\necho build\n",
	}
}

// "Revisar una importación de mise" y "Herramientas importables" / "Tareas importables".
func TestImportMiseReview(t *testing.T) {
	t.Run("revisar el checkout de un workspace no cambia nada", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, importSourceFiles())
		before := fx.head(t)
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
		if err != nil {
			t.Fatalf("revisión: %v", err)
		}
		if res.Project != "api" || res.Origin == nil || res.Origin.Workspace != "api-fix" || res.Origin.Repository != "api" || res.Origin.File != "mise.toml" {
			t.Errorf("origen = %+v", res.Origin)
		}
		if got := entryNames(res.Added); !slices.Equal(got, []string{"tool:jq", "tool:node", "task:build", "task:test"}) {
			t.Errorf("altas = %v", got)
		}
		var skipped []string
		for _, s := range res.Skipped {
			if s.Selected {
				t.Errorf("sin selección explícita nada es incompatible: %+v", s)
			}
			skipped = append(skipped, s.Kind+":"+s.Name)
		}
		if !slices.Equal(skipped, []string{"task:deploy", "tool:aqua:BurntSushi/ripgrep", "tool:python"}) {
			t.Errorf("omitidas = %v", res.Skipped)
		}
		if !slices.Equal(res.Ignored, []string{"env", "hooks", "settings"}) {
			t.Errorf("secciones ignoradas = %v", res.Ignored)
		}
		if res.Status != MiseImportReviewed || fx.head(t) != before {
			t.Error("la revisión no debe crear commits")
		}
		if _, ok := fx.record(t); ok {
			t.Error("la revisión no debe escribir el registro")
		}
		build := res.Added[2]
		if build.File != "scripts/build.sh" || build.FileSHA256 != catalog.SHA256Hex([]byte("#!/bin/sh\necho build\n")) {
			t.Errorf("build = %+v", build)
		}
		text := res.Text()
		for _, want := range []string{"api-fix", "+ herramienta node: 22", "omitida tarea deploy", "env, hooks, settings", "--yes"} {
			if !strings.Contains(text, want) {
				t.Errorf("el texto debe incluir %q:\n%s", want, text)
			}
		}
		// El JSON distingue cada grupo con listas, nunca null.
		data, _ := json.Marshal(res)
		for _, want := range []string{`"added":[`, `"changed":[]`, `"removed":[]`, `"conflicts":[]`, `"empty_selection":false`} {
			if !strings.Contains(string(data), want) {
				t.Errorf("el JSON debe incluir %s: %s", want, data)
			}
		}
	})

	t.Run("selección explícita", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, importSourceFiles())
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Tools: []string{"node"}, Tasks: []string{"test"}})
		if err != nil {
			t.Fatal(err)
		}
		if got := entryNames(res.Added); !slices.Equal(got, []string{"tool:node", "task:test"}) || !res.Explicit {
			t.Errorf("altas = %v", got)
		}
	})

	t.Run("selector inexistente con o sin --yes", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, importSourceFiles())
		for _, yes := range []bool{false, true} {
			_, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Tools: []string{"node"}, Tasks: []string{"inexistente"}, Yes: yes})
			cmdErr := requireCode(t, err, "mise.import_selection_invalid", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "inexistente") {
				t.Errorf("mensaje = %q", cmdErr.Message)
			}
			details := cmdErr.Details.(map[string][]string)
			if !slices.Equal(details["tasks"], []string{"inexistente"}) || len(details["tools"]) != 0 {
				t.Errorf("detalle = %v", details)
			}
		}
		if _, ok := fx.record(t); ok {
			t.Error("no debe aplicarse ninguna entrada")
		}
	})

	t.Run("dependencia ausente en una selección explícita", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, importSourceFiles())
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Tasks: []string{"build"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Skipped) != 1 || !res.Skipped[0].Selected || !strings.Contains(res.Skipped[0].Reason, "--task test") {
			t.Errorf("omitidas = %+v", res.Skipped)
		}
		_, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Tasks: []string{"build"}, Yes: true})
		cmdErr := requireCode(t, err, "mise.import_incompatible", CategoryGeneral)
		if _, ok := cmdErr.Details.(MiseImportResult); !ok {
			t.Errorf("el detalle debe ser la revisión: %#v", cmdErr.Details)
		}
		if _, ok := fx.record(t); ok {
			t.Error("no debe escribirse el registro")
		}
	})

	t.Run("formato incompatible elegido por nombre", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, importSourceFiles())
		_, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Tools: []string{"python", "node"}, Yes: true})
		requireCode(t, err, "mise.import_incompatible", CategoryGeneral)
		_, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Tasks: []string{"deploy"}, Yes: true})
		requireCode(t, err, "mise.import_incompatible", CategoryGeneral)
	})

	t.Run("rutas con escape, enlaces y dependencias cíclicas", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{
			"mise.toml": `[tasks.fuera]
file = "../secreto.sh"

[tasks.enlace]
file = "scripts/enlace.sh"

[tasks.dir-enlace]
run = "ls"
dir = "otro"

[tasks.sin-dir]
run = "ls"
dir = "no-existe"

[tasks.a]
run = "a"
depends = ["b"]

[tasks.b]
run = "b"
depends = ["a"]

[tasks.falta]
run = "x"
depends = ["nadie"]

[tasks.ok]
run = "ok"

[tasks.atajo]
file = "ausente/../scripts/real.sh"

[tasks.dir-atajo]
run = "ls"
dir = "ausente/../real"
`,
			"scripts/real.sh": "echo real\n",
			"real/x":          "",
		})
		if err := os.Symlink("real.sh", filepath.Join(fx.checkout, "scripts", "enlace.sh")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("real", filepath.Join(fx.checkout, "otro")); err != nil {
			t.Fatal(err)
		}
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		reasons := map[string]string{}
		for _, s := range res.Skipped {
			reasons[s.Name] = s.Reason
		}
		want := map[string]string{
			"fuera":      "escapa",
			"enlace":     "enlace simbólico",
			"dir-enlace": "enlace simbólico",
			"sin-dir":    "no existe",
			"a":          "ciclo",
			"b":          "ciclo",
			"falta":      "nadie",
			"atajo":      "componentes `..`",
			"dir-atajo":  "componentes `..`",
		}
		for name, frag := range want {
			if !strings.Contains(reasons[name], frag) {
				t.Errorf("%s: motivo %q, se esperaba %q", name, reasons[name], frag)
			}
		}
		if got := entryNames(res.Added); !slices.Equal(got, []string{"task:ok"}) {
			t.Errorf("altas = %v", got)
		}
	})

	origins := []struct {
		name, from, code, want string
		setup                  func(t *testing.T, fx *importFixture)
	}{
		{"workspace de otro proyecto", "web-fix", "mise.import_source_invalid", "proyecto web", nil},
		{"target inalcanzable", "api-otra", "mise.import_source_invalid", "no declara alias SSH", nil},
		{"sin checkout", "api-sin-repo", "mise.import_source_invalid", "falta mise.toml", nil},
		{"workspace inexistente", "nadie", "workspace.not_found", "nadie", nil},
		{"mise.toml que no es regular", "api-fix", "mise.import_source_invalid", "no es un archivo regular", func(t *testing.T, fx *importFixture) {
			if err := os.Mkdir(filepath.Join(fx.checkout, "mise.toml"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"mise.toml enlazado", "api-fix", "mise.import_source_invalid", "enlace simbólico", func(t *testing.T, fx *importFixture) {
			fx.source(t, map[string]string{"otro.toml": "[tools]\nnode = \"22\"\n"})
			if err := os.Symlink("otro.toml", filepath.Join(fx.checkout, "mise.toml")); err != nil {
				t.Fatal(err)
			}
		}},
		{"checkout enlazado", "api-fix", "mise.import_source_invalid", "enlace simbólico", func(t *testing.T, fx *importFixture) {
			real := t.TempDir()
			writeTree(t, real, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
			if err := os.Remove(fx.checkout); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, fx.checkout); err != nil {
				t.Fatal(err)
			}
		}},
		{"mise.toml inválido", "api-fix", "mise.import_source_invalid", "TOML", func(t *testing.T, fx *importFixture) {
			fx.source(t, map[string]string{"mise.toml": "[tools\n"})
		}},
	}
	for _, c := range origins {
		t.Run("origen inválido: "+c.name, func(t *testing.T) {
			fx := newImportFixture(t, nil)
			if c.setup != nil {
				c.setup(t, fx)
			}
			before := fx.head(t)
			for _, yes := range []bool{false, true} {
				_, err := fx.run(ProjectImportMiseOptions{From: c.from, Yes: yes})
				cmdErr := requireCode(t, err, c.code, CategoryGeneral)
				if !strings.Contains(cmdErr.Message, c.want) || !strings.Contains(cmdErr.Message, c.from) {
					t.Errorf("mensaje = %q, se esperaba %q", cmdErr.Message, c.want)
				}
			}
			if fx.head(t) != before {
				t.Error("no debe haber commits")
			}
		})
	}
}

// "Aplicar o retirar una importación de mise", "Selección vacía y
// confirmaciones sin cambios" y "Registro de cambios de una importación".
func TestImportMiseApply(t *testing.T) {
	t.Run("confirmar la primera importación, repetirla y cambiar una tarea", func(t *testing.T) {
		fx := newImportFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\nyq = \"4\"\n"})
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n\n[tasks.test]\nrun = \"npm test\"\n"})
		before := fx.head(t)
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		if err != nil {
			t.Fatalf("aplicar: %v", err)
		}
		if res.Status != MiseImportCreated || len(res.Added) != 2 {
			t.Errorf("resultado = %+v", res)
		}
		if fx.head(t) == before {
			t.Fatal("se esperaba un commit")
		}
		files := runGit(t, fx.catalogDir, "show", "--name-only", "--format=", "HEAD")
		if files != "projects/api/mise-imports.toml" {
			t.Errorf("el commit debe incluir solo el registro: %q", files)
		}
		manual, _ := os.ReadFile(filepath.Join(fx.catalogDir, "projects", "api", "mise.toml"))
		if string(manual) != "[tools]\nyq = \"4\"\n" {
			t.Errorf("el TOML manual cambió: %q", manual)
		}
		if _, err := os.Stat(filepath.Join(fx.catalogDir, "projects", "api", "mise.lock")); !os.IsNotExist(err) {
			t.Error("la importación no escribe el lockfile")
		}
		if _, err := loadValidCatalog(fx.catalogDir); err != nil {
			t.Fatalf("el catálogo debe seguir válido: %v", err)
		}

		// Aplicación repetida: al día, sin commit.
		head := fx.head(t)
		res, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		if err != nil || res.Status != MiseImportUnchanged || fx.head(t) != head {
			t.Fatalf("repetida: %+v, %v", res, err)
		}
		if !strings.Contains(res.Text(), "al día") {
			t.Errorf("texto = %s", res.Text())
		}

		// Una tarea cambia: la revisión muestra ambos comandos.
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n\n[tasks.test]\nrun = \"npm run test:ci\"\n"})
		res, err = fx.run(ProjectImportMiseOptions{From: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Changed) != 1 || res.Changed[0].Name != "test" ||
			!slices.Equal(res.Changed[0].Before.Run, []string{"npm test"}) || !slices.Equal(res.Changed[0].After.Run, []string{"npm run test:ci"}) {
			t.Errorf("cambios = %+v", res.Changed)
		}
		if text := res.Text(); !strings.Contains(text, "npm test") || !strings.Contains(text, "npm run test:ci") {
			t.Errorf("el texto debe mostrar ambos comandos:\n%s", text)
		}

		// Una nueva importación sustituye la anterior: lo que sale se lista.
		res, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Tools: []string{"node"}, Yes: true})
		if err != nil || res.Status != MiseImportUpdated {
			t.Fatalf("reimportar: %+v, %v", res, err)
		}
		if got := entryNames(res.Removed); !slices.Equal(got, []string{"task:test"}) {
			t.Errorf("bajas = %v", got)
		}
	})

	t.Run("colisión con una declaración manual, también por alias", func(t *testing.T) {
		manual := "[tools]\n\"aqua:nodejs/node\" = \"20\"\n\n[tasks.lint]\nrun = \"make lint\"\nalias = \"fmt\"\n\n[tasks.check]\nrun = \"make\"\nalias = [\"verify\", \"ci\"]\n"
		fx := newImportFixture(t, map[string]string{"projects/api/mise.toml": manual})
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\njq = \"1.7\"\n\n[tasks.fmt]\nrun = \"x\"\n\n[tasks.ci]\nrun = \"y\"\n\n[tasks.ok]\nrun = \"z\"\n"})
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		var conflicts []string
		for _, c := range res.Conflicts {
			conflicts = append(conflicts, c.Name+"="+c.Manual)
		}
		if !slices.Equal(conflicts, []string{"node=aqua:nodejs/node", "ci=check (alias ci)", "fmt=lint (alias fmt)"}) {
			t.Errorf("conflictos = %v", conflicts)
		}
		before := fx.head(t)
		_, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		requireCode(t, err, "mise.import_conflict", CategoryGeneral)
		if _, ok := fx.record(t); ok || fx.head(t) != before {
			t.Error("no debe importarse ninguna entrada")
		}
		// Sin las entradas en conflicto, se puede aplicar.
		res, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Tools: []string{"jq"}, Tasks: []string{"ok"}, Yes: true})
		if err != nil || res.Status != MiseImportCreated {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("selección vacía", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
			t.Fatal(err)
		}
		prev, _ := fx.record(t)
		head := fx.head(t)
		fx.source(t, map[string]string{"mise.toml": "[env]\nA = \"1\"\n[tools]\npython = \"path:./x\"\n"})
		res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
		if err != nil || !res.Empty || !strings.Contains(res.Text(), "vacía") {
			t.Fatalf("revisión: %+v, %v", res, err)
		}
		_, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		requireCode(t, err, "mise.import_empty", CategoryGeneral)
		if got, _ := fx.record(t); got != prev || fx.head(t) != head {
			t.Error("la importación anterior debe conservarse")
		}
	})

	t.Run("retiro: revisión sin checkout, aplicación y retiro repetido", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n[tasks.test]\nrun = \"t\"\n"})
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(fx.checkout); err != nil {
			t.Fatal(err)
		}
		head := fx.head(t)
		res, err := fx.run(ProjectImportMiseOptions{Clear: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := entryNames(res.Removed); !slices.Equal(got, []string{"tool:node", "task:test"}) || res.Status != MiseImportReviewed {
			t.Errorf("revisión del retiro = %+v", res)
		}
		if _, ok := fx.record(t); !ok || fx.head(t) != head {
			t.Fatal("la revisión no debe retirar el registro")
		}
		res, err = fx.run(ProjectImportMiseOptions{Clear: true, Yes: true})
		if err != nil || res.Status != MiseImportRemoved {
			t.Fatalf("retiro: %+v, %v", res, err)
		}
		if _, ok := fx.record(t); ok {
			t.Error("el registro debía retirarse")
		}
		if files := runGit(t, fx.catalogDir, "show", "--name-only", "--format=", "HEAD"); files != "projects/api/mise-imports.toml" {
			t.Errorf("el commit debe incluir solo el registro: %q", files)
		}
		head = fx.head(t)
		res, err = fx.run(ProjectImportMiseOptions{Clear: true, Yes: true})
		if err != nil || res.Status != MiseImportUnchanged || fx.head(t) != head {
			t.Fatalf("retiro repetido: %+v, %v", res, err)
		}
	})

	t.Run("sin identidad de git la revisión funciona y la aplicación falla", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		noIdentity := filepath.Join(t.TempDir(), "gitconfig")
		if err := os.WriteFile(noIdentity, []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", noIdentity)
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix"}); err != nil {
			t.Fatalf("la revisión debe funcionar sin identidad: %v", err)
		}
		_, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		requireCode(t, err, "git.identity_missing", CategoryGeneral)
		if _, ok := fx.record(t); ok {
			t.Error("no debe escribirse el registro")
		}
		// Retiro sin registro previo: sin cambios, no hace falta identidad.
		if res, err := fx.run(ProjectImportMiseOptions{Clear: true, Yes: true}); err != nil || res.Status != MiseImportUnchanged {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("un fallo del commit conserva el estado anterior", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
			t.Fatal(err)
		}
		prev, _ := fx.record(t)
		head := fx.head(t)
		hook := filepath.Join(fx.catalogDir, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"24\"\n"})
		_, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		requireCode(t, err, "catalog.write_failed", CategoryGeneral)
		if got, _ := fx.record(t); got != prev || fx.head(t) != head {
			t.Errorf("el registro debía restaurarse:\n%s", got)
		}
		_, err = fx.run(ProjectImportMiseOptions{Clear: true, Yes: true})
		requireCode(t, err, "catalog.write_failed", CategoryGeneral)
		if got, ok := fx.record(t); !ok || got != prev {
			t.Error("el retiro fallido debe restaurar el registro")
		}
		if status := runGit(t, fx.catalogDir, "status", "--porcelain"); status != "" {
			t.Errorf("el catálogo debe quedar limpio: %q", status)
		}
	})

	t.Run("confirmaciones concurrentes se serializan", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\njq = \"1.7\"\n"})
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, tool := range []string{"node", "jq"} {
			wg.Add(1)
			go func(i int, tool string) {
				defer wg.Done()
				_, errs[i] = fx.run(ProjectImportMiseOptions{From: "api-fix", Tools: []string{tool}, Yes: true})
			}(i, tool)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("confirmación concurrente: %v", err)
			}
		}
		if n := runGit(t, fx.catalogDir, "rev-list", "--count", "HEAD"); n != "3" {
			t.Errorf("se esperaban dos commits sobre el inicial, hay %s", n)
		}
		if status := runGit(t, fx.catalogDir, "status", "--porcelain"); status != "" {
			t.Errorf("el catálogo debe quedar limpio: %q", status)
		}
	})

	t.Run("cambio del origen entre la revisión y el candado", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		fx.deps.afterReview = func() {
			fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"24\"\n"})
		}
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
			t.Fatal(err)
		}
		got, _ := fx.record(t)
		if !strings.Contains(got, `node = ["24"]`) {
			t.Errorf("se aplica la observación tomada bajo el candado:\n%s", got)
		}
	})

	t.Run("el origen registrado ya no coincide con el proyecto", func(t *testing.T) {
		fx := newImportFixture(t, nil)
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
			t.Fatal(err)
		}
		writeTree(t, fx.catalogDir, map[string]string{
			"projects/api/project.toml": "identities = [\"cliente\"]\nrepositories = [{ url = \"git@example.com:otra/api.git\" }]\n",
		})
		runGit(t, fx.catalogDir, "commit", "-qam", "otra url")
		if _, err := loadValidCatalog(fx.catalogDir); err != nil {
			t.Fatalf("el catálogo debe seguir válido: %v", err)
		}
		res, err := fx.run(ProjectImportMiseOptions{Clear: true, Yes: true})
		if err != nil || res.Status != MiseImportRemoved {
			t.Fatalf("retirar: %+v, %v", res, err)
		}
	})
}

// "Uso del comando de importación" en la fachada.
func TestImportMiseUsage(t *testing.T) {
	fx := newImportFixture(t, nil)
	cases := []ProjectImportMiseOptions{
		{},
		{Clear: true, From: "api-fix"},
		{Clear: true, Tools: []string{"node"}},
		{Clear: true, Tasks: []string{"test"}},
		{Tools: []string{"node"}},
		{Clear: true, FromSet: true},
		{FromSet: true},
		{FromSet: true, Tools: []string{"node"}},
	}
	for _, opts := range cases {
		_, err := fx.run(opts)
		requireCode(t, err, "cli.usage", CategoryUsage)
	}
	_, err := fx.run(ProjectImportMiseOptions{Project: "nadie", Clear: true})
	requireCode(t, err, "project.not_found", CategoryGeneral)
}

// Las exclusiones por dependencia y por ciclo se resuelven en cascada antes
// de proponer (revisión de la implementación, hallazgo 5).
func TestImportMiseReviewCascade(t *testing.T) {
	source := `[tasks.a]
run = "a"
depends = ["b"]

[tasks.b]
run = "b"
depends = ["a"]

[tasks.c]
run = "c"
depends = ["a"]

[tasks.d]
run = "d"
depends = ["c"]

[tasks.x]
run = "x"
depends = ["y"]

[tasks.y]
run = "y"
depends = ["x"]

[tasks.z]
run = "z"
depends = ["plantilla"]

[tasks.plantilla]
run = "echo {{env.HOME}}"

[tasks.ok]
run = "ok"
`
	fx := newImportFixture(t, nil)
	fx.source(t, map[string]string{"mise.toml": source})
	res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
	if err != nil {
		t.Fatalf("dos ciclos independientes no deben abortar la revisión: %v", err)
	}
	if got := entryNames(res.Added); !slices.Equal(got, []string{"task:ok"}) {
		t.Errorf("la propuesta solo tiene tareas activables: %v", got)
	}
	reasons := map[string]string{}
	for _, s := range res.Skipped {
		reasons[s.Name] = s.Reason
	}
	for name, frag := range map[string]string{"a": "ciclo", "b": "ciclo", "x": "ciclo", "y": "ciclo", "c": `"a"`, "d": `"c"`, "z": `"plantilla"`, "plantilla": "plantilla"} {
		if !strings.Contains(reasons[name], frag) {
			t.Errorf("%s: motivo %q, se esperaba %q", name, reasons[name], frag)
		}
	}
	// Aplicar la propuesta implícita guarda solo lo activable.
	if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := fx.record(t); strings.Contains(got, "[tasks.c]") || !strings.Contains(got, "[tasks.ok]") {
		t.Errorf("registro:\n%s", got)
	}

	// Con selección explícita, la dependencia elegida que quedó fuera bloquea.
	_, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Tasks: []string{"c", "a", "b"}, Yes: true})
	cmdErr := requireCode(t, err, "mise.import_incompatible", CategoryGeneral)
	details := cmdErr.Details.(MiseImportResult)
	for _, s := range details.Skipped {
		if s.Name == "c" && !strings.Contains(s.Reason, "quedó fuera") {
			t.Errorf("c: %q", s.Reason)
		}
	}
}

// Un cambio de procedencia con las mismas entradas no está al día (segunda
// revisión, hallazgo 7).
func TestImportMiseSourceChange(t *testing.T) {
	fx := newImportFixture(t, nil)
	fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
	if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
		t.Fatal(err)
	}
	writeTree(t, fx.catalogDir, map[string]string{
		"projects/api/project.toml": "identities = [\"cliente\"]\nrepositories = [{ url = \"git@example.com:otra/api.git\" }]\n",
	})
	runGit(t, fx.catalogDir, "commit", "-qam", "otra url")
	res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.SourceChanged || res.Source == nil || res.PreviousSource == nil ||
		res.Source.URLSHA256 != catalog.URLFingerprint("git@example.com:otra/api.git") ||
		res.PreviousSource.URLSHA256 != catalog.URLFingerprint(importRepoURL) {
		t.Errorf("procedencia = %+v → %+v (%v)", res.PreviousSource, res.Source, res.SourceChanged)
	}
	text := res.Text()
	if strings.Contains(text, "al día") || !strings.Contains(text, "procedencia") || !strings.Contains(text, "--yes") {
		t.Errorf("texto:\n%s", text)
	}
	data, _ := json.Marshal(res)
	if !strings.Contains(string(data), `"source_changed":true`) {
		t.Errorf("JSON: %s", data)
	}
	head := fx.head(t)
	res, err = fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
	if err != nil || res.Status != MiseImportUpdated || fx.head(t) == head {
		t.Fatalf("aplicar: %+v, %v", res, err)
	}
	res, err = fx.run(ProjectImportMiseOptions{From: "api-fix"})
	if err != nil || res.SourceChanged || !strings.Contains(res.Text(), "al día") {
		t.Errorf("después de aplicar: %+v, %v", res, err)
	}
}

// La capa que quedaría con lo propuesto se compone antes del commit (segunda
// revisión, hallazgo 3).
func TestImportMiseChecksEffectiveLayer(t *testing.T) {
	t.Run("forma del TOML manual que no admite tareas", func(t *testing.T) {
		fx := newImportFixture(t, map[string]string{"projects/api/mise.toml": "tasks = 1\n"})
		fx.source(t, map[string]string{"mise.toml": "[tasks.test]\nrun = \"npm test\"\n"})
		head := fx.head(t)
		_, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true})
		cmdErr := requireCode(t, err, "mise.config_invalid", CategoryGeneral)
		if _, ok := cmdErr.Details.(MiseImportResult); !ok {
			t.Errorf("detalle = %#v", cmdErr.Details)
		}
		if _, ok := fx.record(t); ok || fx.head(t) != head {
			t.Error("no debe escribirse el registro")
		}
	})

	t.Run("tabla en línea con coma final en el TOML manual", func(t *testing.T) {
		fx := newImportFixture(t, map[string]string{"projects/api/mise.toml": "tools = { yq = \"4\", }\n"})
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		if res, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil || res.Status != MiseImportCreated {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("herramientas con claves con puntos en el TOML manual", func(t *testing.T) {
		fx := newImportFixture(t, map[string]string{"projects/api/mise.toml": "tools.yq = \"4\"\n"})
		fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
			t.Fatal(err)
		}
		cat, err := loadValidCatalog(fx.catalogDir)
		if err != nil {
			t.Fatal(err)
		}
		eff, err := effectiveProjectMise(cat.Projects()[mustProjectID(t, "api")], nil)
		if err != nil || !slices.Equal(eff.Layer().Config().Tools(), []string{"node", "yq"}) {
			t.Errorf("capa efectiva: %v, %v", eff.Layer().Config().Tools(), err)
		}
	})
}

func mustProjectID(t *testing.T, raw string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// readHookPort corta la conexión al leer del checkout, si onRead lo pide.
type readHookPort struct {
	localTarget
	onRead func(rel string)
}

func (p readHookPort) CheckoutReadFile(root string, ws catalog.ID, repo, rel string) ([]byte, error) {
	if p.onRead != nil {
		p.onRead(rel)
	}
	return p.localTarget.CheckoutReadFile(root, ws, repo, rel)
}

// remoteImport prepara api-remoto en el target `servidor` (alias SSH
// servidor, raíz por defecto) con un servidor en el proceso; cada lectura es una
// conexión nueva.
func remoteImport(t *testing.T) (fx *importFixture, checkout string, dials *atomic.Int32, onRead *func(string)) {
	t.Helper()
	fx = newImportFixture(t, nil)
	home := t.TempDir()
	checkout = filepath.Join(home, ".local", "share", "yoby", "workspaces", "api-remoto", "repositories", "api")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	dials = &atomic.Int32{}
	var hook func(string)
	onRead = &hook
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		dials.Add(1)
		lt := fx.deps.localTarget()
		lt.info = targetInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, UID: os.Getuid(), GID: os.Getgid(), Home: home}
		var conn *remoteConn
		port := readHookPort{localTarget: lt, onRead: func(rel string) {
			if hook != nil && conn != nil {
				hook(rel)
			}
		}}
		conn = connectRemote(t, port)
		c := conn
		var once sync.Once
		c.port.closeConn = func() error {
			once.Do(func() { _ = c.toSrv.Close(); <-c.done })
			return nil
		}
		lastConn = c
		return c.port, nil
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget; lastConn = nil })
	return fx, checkout, dials, onRead
}

// lastConn es la última conexión de remoteImport, para cortarla.
var lastConn *remoteConn

// Spec capas, «Revisar el checkout de un workspace remoto» y «Aplicar la
// importación desde un workspace remoto».
func TestImportMiseRemote(t *testing.T) {
	t.Run("revisar y aplicar desde un servidor", func(t *testing.T) {
		fx, checkout, dials, _ := remoteImport(t)
		writeTree(t, checkout, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		tree := rootTree(t, checkout)
		head := fx.head(t)
		res, err := fx.run(ProjectImportMiseOptions{From: "api-remoto"})
		if err != nil {
			t.Fatal(err)
		}
		if got := entryNames(res.Added); !slices.Equal(got, []string{"tool:node"}) {
			t.Fatalf("altas = %v", got)
		}
		if fx.head(t) != head {
			t.Fatal("la revisión no debía tocar el catálogo")
		}
		res, err = fx.run(ProjectImportMiseOptions{From: "api-remoto", Yes: true})
		if err != nil || res.Status != MiseImportCreated || fx.head(t) == head {
			t.Fatalf("aplicar: %+v, %v", res, err)
		}
		if rec, ok := fx.record(t); !ok || !strings.Contains(rec, "node") {
			t.Fatalf("registro: %q", rec)
		}
		if after := rootTree(t, checkout); !slices.Equal(tree, after) {
			t.Errorf("el checkout del servidor cambió: %v", after)
		}
		if n := dials.Load(); n != 3 {
			t.Errorf("revisión + dos lecturas de --yes: %d conexiones", n)
		}
	})

	t.Run("carpeta que existe en el host y no en el target", func(t *testing.T) {
		fx, checkout, _, _ := remoteImport(t)
		writeTree(t, checkout, map[string]string{"mise.toml": "[tasks.web]\nrun = \"npm start\"\ndir = \"web\"\n"})
		hostCheckout := filepath.Join(fx.rootDir, "workspaces", "api-remoto", "repositories", "api")
		writeTree(t, hostCheckout, map[string]string{"web/package.json": "{}"})
		res, err := fx.run(ProjectImportMiseOptions{From: "api-remoto"})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Added) != 0 || !strings.Contains(res.Text(), "directorio de trabajo") {
			t.Fatalf("la tarea debía quedar no importable: %+v\n%s", res.Added, res.Text())
		}
	})

	t.Run("enlace en el checkout del target", func(t *testing.T) {
		fx, checkout, _, _ := remoteImport(t)
		writeTree(t, checkout, map[string]string{
			"mise.toml":       "[tasks.build]\nfile = \"scripts/build.sh\"\n",
			"scripts/real.sh": "#!/bin/sh\necho build\n",
		})
		if err := os.Symlink("real.sh", filepath.Join(checkout, "scripts", "build.sh")); err != nil {
			t.Fatal(err)
		}
		res, err := fx.run(ProjectImportMiseOptions{From: "api-remoto"})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Added) != 0 || !strings.Contains(res.Text(), "enlace simbólico") {
			t.Fatalf("el script enlazado no debía importarse: %+v\n%s", res.Added, res.Text())
		}
	})

	t.Run("cambio entre las dos lecturas", func(t *testing.T) {
		fx, checkout, _, _ := remoteImport(t)
		writeTree(t, checkout, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n"})
		fx.deps.afterReview = func() {
			writeTree(t, checkout, map[string]string{"mise.toml": "[tools]\nnode = \"24\"\n"})
		}
		res, err := fx.run(ProjectImportMiseOptions{From: "api-remoto", Yes: true})
		if err != nil {
			t.Fatal(err)
		}
		rec, _ := fx.record(t)
		if !strings.Contains(rec, `"24"`) || strings.Contains(rec, `"22"`) {
			t.Fatalf("debía registrar la segunda lectura: %+v\n%s", res, rec)
		}
	})

	t.Run("corte durante la lectura", func(t *testing.T) {
		fx, checkout, _, onRead := remoteImport(t)
		writeTree(t, checkout, map[string]string{
			"mise.toml":        "[tasks.build]\nfile = \"scripts/build.sh\"\n",
			"scripts/build.sh": "#!/bin/sh\necho build\n",
		})
		*onRead = func(rel string) {
			if rel == "scripts/build.sh" {
				lastConn.cut()
			}
		}
		head := fx.head(t)
		_, err := fx.run(ProjectImportMiseOptions{From: "api-remoto", Yes: true})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if fx.head(t) != head {
			t.Error("no debía haber commit")
		}
	})
}

// unchanged_entries separa el tipo y el nombre, también en una tarea con `:`.
func TestImportMiseUnchangedEntries(t *testing.T) {
	fx := newImportFixture(t, nil)
	fx.source(t, map[string]string{"mise.toml": "[tools]\nnode = \"22\"\n\n[tasks.\"test:ci\"]\nrun = \"npm test\"\n"})
	if _, err := fx.run(ProjectImportMiseOptions{From: "api-fix", Yes: true}); err != nil {
		t.Fatal(err)
	}
	res, err := fx.run(ProjectImportMiseOptions{From: "api-fix"})
	if err != nil {
		t.Fatal(err)
	}
	want := []catalog.MiseEntryRef{{Kind: "tool", Name: "node"}, {Kind: "task", Name: "test:ci"}}
	if !slices.Equal(res.UnchangedEntries, want) || !slices.Equal(res.Unchanged, []string{"tool:node", "task:test:ci"}) {
		t.Fatalf("sin cambios = %+v / %v", res.UnchangedEntries, res.Unchanged)
	}
	out, _ := json.Marshal(res)
	if !strings.Contains(string(out), `"unchanged_entries":[{"kind":"tool","name":"node"},{"kind":"task","name":"test:ci"}]`) {
		t.Fatalf("json = %s", out)
	}
}

// ToolsChanged y Blocked, que usa el manager para avisar que falta fijar y
// para no ofrecer aplicar.
func TestMiseImportResultHelpers(t *testing.T) {
	task := MiseImportEntry{Kind: catalog.MiseEntryTask, Name: "test"}
	tool := MiseImportEntry{Kind: catalog.MiseEntryTool, Name: "node"}
	for _, c := range []struct {
		name string
		r    MiseImportResult
		want bool
	}{
		{"nada", MiseImportResult{}, false},
		{"solo tareas", MiseImportResult{Added: []MiseImportEntry{task}, Removed: []MiseImportEntry{task}}, false},
		{"alta", MiseImportResult{Added: []MiseImportEntry{tool}}, true},
		{"cambio", MiseImportResult{Changed: []MiseImportChange{{Kind: catalog.MiseEntryTool, Name: "node"}}}, true},
		{"baja", MiseImportResult{Removed: []MiseImportEntry{tool}}, true},
	} {
		if got := c.r.ToolsChanged(); got != c.want {
			t.Errorf("%s: ToolsChanged = %v", c.name, got)
		}
	}
	if (MiseImportResult{Skipped: []catalog.MiseSkipped{{Kind: "task", Name: "test"}}}).Blocked() {
		t.Error("una omitida sin elegir no bloquea")
	}
	if !(MiseImportResult{Skipped: []catalog.MiseSkipped{{Kind: "task", Name: "test", Selected: true}}}).Blocked() {
		t.Error("una elegida incompatible bloquea")
	}
	if !(MiseImportResult{Conflicts: []catalog.MiseConflict{{Kind: "tool", Name: "node"}}}).Blocked() {
		t.Error("un conflicto bloquea")
	}
}
