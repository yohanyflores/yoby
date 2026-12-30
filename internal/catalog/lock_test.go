package catalog_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

const lockJQ = "[[tools.jq]]\nversion = \"1.7.1\"\n"

// lockCatalog crea un catálogo con git, el proyecto api y los archivos extra
// indicados (relativos al catálogo), todo commiteado.
func lockCatalog(t *testing.T, extra map[string]string) string {
	t.Helper()
	setupIsolatedGit(t)
	dir := t.TempDir()
	files := map[string]string{
		"yoby.toml":                 "format = 1\n",
		"identities/dev.toml":       "",
		"projects/api/project.toml": "identities = [\"dev\"]\n",
	}
	for k, v := range extra {
		files[k] = v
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
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", "inicial")
	return dir
}

func projectMise(t *testing.T, dir string) catalog.MiseLayer {
	t.Helper()
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for id, p := range cat.Projects() {
		if id.String() == "api" {
			return p.Mise()
		}
	}
	t.Fatal("no está el proyecto api")
	return catalog.MiseLayer{}
}

func TestPlanMiseLockResolve(t *testing.T) {
	dir := lockCatalog(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
	layer := projectMise(t, dir)

	got, err := catalog.PlanMiseLockResolve("/tmp/yoby-lock-1", layer, "localhost/yoby/experience:dev", 1000, 1001)
	if err != nil {
		t.Fatal(err)
	}
	want := plan.Plan{Steps: []plan.Step{
		plan.MkdirStep{Path: "/tmp/yoby-lock-1", Perm: 0o700},
		plan.MkdirStep{Path: "/tmp/yoby-lock-1/.mise", Perm: 0o700},
		plan.WriteFileStep{Path: "/tmp/yoby-lock-1/.mise/config.toml", Content: "[tools]\njq = \"1.7.1\"\n", Perm: 0o600},
		plan.CheckpointStep{Label: "mise lock"},
		plan.MiseLockStep{Image: "localhost/yoby/experience:dev", Dir: "/tmp/yoby-lock-1", UID: 1000, GID: 1001, PassEnv: []string{"GITHUB_TOKEN", "MISE_GITHUB_TOKEN"},
			// La contraseña ficticia de los servicios (ADR-0049).
			Env: map[string]string{"YOBY_PASSWORD": catalog.ServicesPasswordStandIn}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan:\n got  %#v\n want %#v", got, want)
	}
	if len(got.AlwaysSteps) != 0 {
		t.Error("la primera fase no debe usar AlwaysSteps: correrían antes de leer el lockfile")
	}
	if p := catalog.MiseLockResultPath("/tmp/yoby-lock-1"); p != "/tmp/yoby-lock-1/.mise/mise.lock" {
		t.Errorf("MiseLockResultPath = %q", p)
	}

	if _, err := catalog.PlanMiseLockResolve("relativa", layer, "img", 1, 1); err == nil {
		t.Error("se esperaba error con una carpeta temporal relativa")
	}
	empty := projectMise(t, lockCatalog(t, map[string]string{"projects/api/mise.toml": "[tasks.x]\nrun = \"true\"\n"}))
	if _, err := catalog.PlanMiseLockResolve("/tmp/x", empty, "img", 1, 1); err == nil {
		t.Error("se esperaba error sin herramientas declaradas")
	}
}

func TestPlanMiseLockCleanup(t *testing.T) {
	want := plan.Plan{Steps: []plan.Step{plan.RemoveStep{Path: "/tmp/yoby-lock-1", Recursive: true}}}
	if got := catalog.PlanMiseLockCleanup("/tmp/yoby-lock-1"); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %#v", got)
	}
}

func applyPlan(t *testing.T, p plan.Plan) {
	t.Helper()
	if err := local.NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}

func lastCommitFiles(t *testing.T, dir string) string {
	t.Helper()
	return runGit(t, dir, "show", "--name-status", "--format=", "HEAD")
}

func TestPlanMiseLockStore(t *testing.T) {
	t.Run("lockfile nuevo: solo ese archivo en el commit, en 0644", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n"})
		// Un cambio del usuario sin commitear que no debe entrar en el commit.
		if err := os.WriteFile(filepath.Join(dir, "projects/api/project.toml"), []byte("identities = [\"dev\"]\n# cambio\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p, status, err := catalog.PlanMiseLockStore(dir, projectMise(t, dir), []byte(lockJQ))
		if err != nil || status != catalog.LockCreated {
			t.Fatalf("status = %q, err = %v", status, err)
		}
		applyPlan(t, p)
		if got := lastCommitFiles(t, dir); got != "A\tprojects/api/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
		if runGit(t, dir, "status", "--porcelain") != "M projects/api/project.toml" {
			t.Errorf("el cambio del usuario debe quedar sin commitear: %q", runGit(t, dir, "status", "--porcelain"))
		}
		info, err := os.Stat(filepath.Join(dir, "projects/api/mise.lock"))
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Errorf("permiso del lockfile: %v, %v", info, err)
		}
	})

	t.Run("lockfile actualizado: pasa de 0600 a 0644", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": "[[tools.jq]]\nversion = \"1.6\"\n",
		})
		if err := os.Chmod(filepath.Join(dir, "projects/api/mise.lock"), 0o600); err != nil {
			t.Fatal(err)
		}
		p, status, err := catalog.PlanMiseLockStore(dir, projectMise(t, dir), []byte(lockJQ))
		if err != nil || status != catalog.LockUpdated {
			t.Fatalf("status = %q, err = %v", status, err)
		}
		applyPlan(t, p)
		if got := lastCommitFiles(t, dir); got != "M\tprojects/api/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
		info, _ := os.Stat(filepath.Join(dir, "projects/api/mise.lock"))
		if info.Mode().Perm() != 0o644 {
			t.Errorf("permiso = %o", info.Mode().Perm())
		}
	})

	t.Run("sin cambios: plan vacío", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": lockJQ,
		})
		p, status, err := catalog.PlanMiseLockStore(dir, projectMise(t, dir), []byte(lockJQ))
		if err != nil || status != catalog.LockUnchanged || len(p.Steps) != 0 {
			t.Fatalf("status = %q, pasos = %d, err = %v", status, len(p.Steps), err)
		}
	})

	t.Run("sin herramientas ni lockfile: plan vacío", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{"projects/api/mise.toml": "[tasks.x]\nrun = \"true\"\n"})
		p, status, err := catalog.PlanMiseLockStore(dir, projectMise(t, dir), nil)
		if err != nil || status != catalog.LockUnchanged || len(p.Steps) != 0 {
			t.Fatalf("status = %q, pasos = %d, err = %v", status, len(p.Steps), err)
		}
	})

	t.Run("se quitaron las herramientas: borra el lockfile con su commit", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{
			"projects/api/mise.toml": "[tasks.x]\nrun = \"true\"\n",
			"projects/api/mise.lock": lockJQ,
		})
		p, status, err := catalog.PlanMiseLockStore(dir, projectMise(t, dir), nil)
		if err != nil || status != catalog.LockRemoved {
			t.Fatalf("status = %q, err = %v", status, err)
		}
		applyPlan(t, p)
		if got := lastCommitFiles(t, dir); got != "D\tprojects/api/mise.lock" {
			t.Errorf("el commit incluye %q", got)
		}
		if _, err := os.Stat(filepath.Join(dir, "projects/api/mise.lock")); !os.IsNotExist(err) {
			t.Errorf("el lockfile debía borrarse: %v", err)
		}
	})

	t.Run("lockfile sin rastrear: lo borra sin commit nuevo", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{"projects/api/mise.toml": "[tasks.x]\nrun = \"true\"\n"})
		if err := os.WriteFile(filepath.Join(dir, "projects/api/mise.lock"), []byte(lockJQ), 0o644); err != nil {
			t.Fatal(err)
		}
		head := runGit(t, dir, "rev-parse", "HEAD")
		p, status, err := catalog.PlanMiseLockStore(dir, projectMise(t, dir), nil)
		if err != nil || status != catalog.LockRemoved {
			t.Fatalf("status = %q, err = %v", status, err)
		}
		applyPlan(t, p)
		if runGit(t, dir, "rev-parse", "HEAD") != head {
			t.Error("no debía haber commit nuevo")
		}
		if _, err := os.Stat(filepath.Join(dir, "projects/api/mise.lock")); !os.IsNotExist(err) {
			t.Errorf("el lockfile debía borrarse: %v", err)
		}
	})

	t.Run("perfil", func(t *testing.T) {
		dir := lockCatalog(t, map[string]string{"profile/config.toml": "[tools]\nfd = \"10.2.0\"\n"})
		cat, err := catalog.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		p, status, err := catalog.PlanMiseLockStore(dir, cat.Profile().Mise(), []byte("[[tools.fd]]\n"))
		if err != nil || status != catalog.LockCreated {
			t.Fatalf("status = %q, err = %v", status, err)
		}
		applyPlan(t, p)
		if got := lastCommitFiles(t, dir); !strings.Contains(got, "profile/mise.lock") || strings.Count(got, "\n") != 0 {
			t.Errorf("el commit incluye %q", got)
		}
	})
}

// importRecordFor arma un registro de importación del repo api con el cuerpo dado.
func importRecordFor(body string) string {
	return "format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
		catalog.URLFingerprint("git@example.com:org/api.git") + "\"\nfile = \"mise.toml\"\n\n" + body
}

func effectiveMise(t *testing.T, dir string) catalog.MiseLayer {
	t.Helper()
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for id, p := range cat.Projects() {
		if id.String() == "api" {
			eff, err := catalog.ComposeProjectMise(p, nil, func(task catalog.ImportedTask) map[string]any {
				return map[string]any{"file": "/no/existe/" + task.Name()}
			})
			if err != nil {
				t.Fatal(err)
			}
			return eff.Layer()
		}
	}
	t.Fatal("no está el proyecto api")
	return catalog.MiseLayer{}
}

// "Fijar las herramientas de un proyecto": la primera fase recibe la capa
// efectiva, con las herramientas importadas aunque falte el TOML manual.
func TestPlanMiseLockResolveEffective(t *testing.T) {
	dir := lockCatalog(t, map[string]string{
		"projects/api/project.toml":      "identities = [\"dev\"]\nrepositories = [{ url = \"git@example.com:org/api.git\" }]\n",
		"projects/api/mise-imports.toml": importRecordFor("[tools]\nnode = \"22\"\n\n[tasks.test]\nfile = \"scripts/test.sh\"\nfile_sha256 = \"" + strings.Repeat("a", 64) + "\"\n"),
	})
	layer := effectiveMise(t, dir)
	if !layer.DeclaresTools() || layer.ConfigPath() != "projects/api/mise.toml" {
		t.Fatalf("capa = %+v", layer)
	}
	p, err := catalog.PlanMiseLockResolve("/tmp/yoby-lock-x", layer, "img", 1000, 1000)
	if err != nil {
		t.Fatal(err)
	}
	cfg := p.Steps[2].(plan.WriteFileStep)
	if !strings.Contains(cfg.Content, `node = '22'`) && !strings.Contains(cfg.Content, `node = "22"`) {
		t.Errorf("la configuración copiada debe incluir la herramienta importada:\n%s", cfg.Content)
	}
	if !strings.Contains(cfg.Content, "/no/existe/test") {
		t.Errorf("la configuración copiada es la misma capa efectiva, con sus tareas:\n%s", cfg.Content)
	}
}

func TestSameToolRequests(t *testing.T) {
	base := map[string]string{
		"projects/api/project.toml": "identities = [\"dev\"]\nrepositories = [{ url = \"git@example.com:org/api.git\" }]\n",
	}
	layerWith := func(extra map[string]string) catalog.MiseLayer {
		files := map[string]string{}
		for k, v := range base {
			files[k] = v
		}
		for k, v := range extra {
			files[k] = v
		}
		return effectiveMise(t, lockCatalog(t, files))
	}
	a := layerWith(map[string]string{"projects/api/mise-imports.toml": importRecordFor("[tools]\nnode = \"22\"\n\n[tasks.t]\nrun = [\"x\"]\n")})
	sameTools := layerWith(map[string]string{"projects/api/mise-imports.toml": importRecordFor("[tools]\nnode = \"22\"\n\n[tasks.t]\nrun = [\"y\"]\n")})
	otherVersion := layerWith(map[string]string{"projects/api/mise-imports.toml": importRecordFor("[tools]\nnode = \"24\"\n")})
	manualOnly := layerWith(map[string]string{"projects/api/mise.toml": "[tools]\nnode = \"22\"\n"})
	none := layerWith(nil)
	if !catalog.SameToolRequests(a, sameTools) {
		t.Error("las tareas no cuentan")
	}
	if catalog.SameToolRequests(a, otherVersion) {
		t.Error("otra versión cambia las solicitudes")
	}
	if !catalog.SameToolRequests(a, manualOnly) {
		t.Error("misma herramienta y solicitud, venga de donde venga")
	}
	withNaN := layerWith(map[string]string{"projects/api/mise.toml": "[tools]\njq = { version = \"1.7\", option = nan }\n"})
	if !catalog.SameToolRequests(withNaN, layerWith(map[string]string{"projects/api/mise.toml": "[tools]\njq = { version = \"1.7\", option = nan }\n"})) {
		t.Error("dos solicitudes idénticas con NaN son iguales")
	}
	// Una solicitud con plantilla depende de [vars]: cambiar la variable cambia
	// lo que se fija (cuarta revisión, hallazgo 3).
	vars1 := layerWith(map[string]string{"projects/api/mise.toml": "[vars]\nrequested = \"1.7\"\n[tools]\njq = \"{{vars.requested}}\"\n"})
	vars2 := layerWith(map[string]string{"projects/api/mise.toml": "[vars]\nrequested = \"1.6\"\n[tools]\njq = \"{{vars.requested}}\"\n"})
	if catalog.SameToolRequests(vars1, vars2) {
		t.Error("un cambio en [vars] cambia lo que se fija")
	}
	if catalog.SameToolRequests(a, none) || !catalog.SameToolRequests(none, layerWith(map[string]string{"projects/api/mise.toml": "[tasks.t]\nrun = \"x\"\n"})) {
		t.Error("sin herramientas, las solicitudes son vacías")
	}
}
