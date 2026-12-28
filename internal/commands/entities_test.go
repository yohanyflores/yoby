package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

func TestPreflightCatalogMutation(t *testing.T) {
	t.Run("catálogo previo inválido falla con código 3 sin crear archivo ni commit", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")
		if err := os.WriteFile(filepath.Join(catDir, "workspaces", "roto.toml"), []byte("project = \"fantasma\"\ntarget = \"t\"\nidentity = \"i\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		commitsBefore := runGit(t, catDir, "rev-list", "--count", "HEAD")

		_, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop"})
		if err == nil {
			t.Fatal("esperaba error por catálogo inválido")
		}
		if !IsCategory(err, CategoryCatalogInvalid) {
			t.Errorf("categoría = %q, esperaba %q (err=%v)", CategoryOf(err), CategoryCatalogInvalid, err)
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "targets", "laptop.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse targets/laptop.toml")
		}
		if after := runGit(t, catDir, "rev-list", "--count", "HEAD"); after != commitsBefore {
			t.Errorf("commits = %s, esperaba %s", after, commitsBefore)
		}
	})

	t.Run("identidad de git faltante falla con git.identity_missing sin modificar nada", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")
		// Quitar identidad de git después de init.
		emptyGitCfg := filepath.Join(t.TempDir(), "empty-gitconfig")
		if err := os.WriteFile(emptyGitCfg, []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", emptyGitCfg)

		_, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", ThisMachine: true})
		if err == nil {
			t.Fatal("esperaba error por falta de identidad git")
		}
		cmdErr, ok := AsError(err)
		if !ok || cmdErr.Category != CategoryGeneral || cmdErr.Code != "git.identity_missing" {
			t.Fatalf("error = %#v, esperaba CategoryGeneral y git.identity_missing", err)
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "targets", "laptop.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse targets/laptop.toml")
		}
		if _, statErr := os.Stat(filepath.Join(xdg, "yoby", "local.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse local.toml")
		}
	})
}

func TestTargetAdd(t *testing.T) {
	t.Run("registra target con ssh y commit aislado, y rechaza repetido", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")

		res, err := TargetAdd(ctx, TargetAddOptions{ID: "server", SSH: "server"})
		if err != nil {
			t.Fatalf("TargetAdd falló: %v", err)
		}
		if res.ID != "server" || res.SSH != "server" || res.Root != catalog.DefaultTargetRoot {
			t.Errorf("resultado inesperado: %+v", res)
		}

		// Commit incluye solo targets/server.toml.
		files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD")
		if files != "targets/server.toml" {
			t.Errorf("archivos en el commit = %q, esperaba targets/server.toml", files)
		}

		// Repetido falla sin cambiar el archivo.
		before, _ := os.ReadFile(res.Path)
		_, err = TargetAdd(ctx, TargetAddOptions{ID: "server", SSH: "otro"})
		if !IsCategory(err, CategoryGeneral) {
			t.Fatalf("esperaba error general por target repetido, obtuvo: %v", err)
		}
		after, _ := os.ReadFile(res.Path)
		if string(after) != string(before) {
			t.Errorf("targets/server.toml cambió tras error por repetido")
		}
	})

	t.Run("this-machine declara la primera máquina y rechaza una segunda", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")
		localFile := filepath.Join(xdg, "yoby", "local.toml")

		if _, err := TargetAdd(ctx, TargetAddOptions{ID: "laptop", ThisMachine: true}); err != nil {
			t.Fatalf("TargetAdd --this-machine falló: %v", err)
		}
		cfg, err := config.LoadLocal(localFile)
		if err != nil || cfg.ThisTarget != "laptop" {
			t.Fatalf("local.toml inesperado: cfg=%+v err=%v", cfg, err)
		}

		beforeLocal, _ := os.ReadFile(localFile)
		_, err = TargetAdd(ctx, TargetAddOptions{ID: "desktop", ThisMachine: true})
		if err == nil {
			t.Fatal("esperaba error por otro this_target ya declarado")
		}
		if !strings.Contains(err.Error(), "laptop") {
			t.Errorf("el error %q debe indicar que esta máquina ya es laptop", err.Error())
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "targets", "desktop.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse targets/desktop.toml")
		}
		afterLocal, _ := os.ReadFile(localFile)
		if string(afterLocal) != string(beforeLocal) {
			t.Errorf("local.toml cambió tras rechazo")
		}
	})

	t.Run("falla el commit deshace targets/<id>.toml y borra local.toml si no existía", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")
		localFile := filepath.Join(xdg, "yoby", "local.toml")

		hookPath := filepath.Join(catDir, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := TargetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "laptop", ThisMachine: true})
		if err == nil {
			t.Fatal("esperaba error por hook pre-commit fallido")
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "targets", "laptop.toml")); !os.IsNotExist(statErr) {
			t.Errorf("targets/laptop.toml debió borrarse al fallar el commit")
		}
		if _, statErr := os.Stat(localFile); !os.IsNotExist(statErr) {
			t.Errorf("local.toml debió borrarse al fallar el commit cuando no existía antes")
		}
	})

	t.Run("falla el commit restaura local.toml si ya existía", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")
		localFile := filepath.Join(xdg, "yoby", "local.toml")
		original := "# comentario\n[identities.personal]\nkeys = [\"~/.ssh/id_ed25519\"]\n"
		if err := os.WriteFile(localFile, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}

		hookPath := filepath.Join(catDir, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := TargetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "laptop", ThisMachine: true})
		if err == nil {
			t.Fatal("esperaba error por hook pre-commit fallido")
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "targets", "laptop.toml")); !os.IsNotExist(statErr) {
			t.Errorf("targets/laptop.toml debió borrarse")
		}
		got, readErr := os.ReadFile(localFile)
		if readErr != nil || string(got) != original {
			t.Errorf("local.toml = %q (err=%v), esperaba restaurado a %q", string(got), readErr, original)
		}
	})
}

func TestIdentityAdd(t *testing.T) {
	t.Run("registra identidad con llave ~/ y rechaza ruta relativa o inexistente", func(t *testing.T) {
		xdg := setupIsolatedEnv(t)
		ctx := context.Background()
		if _, err := InitCatalog(ctx, ""); err != nil {
			t.Fatal(err)
		}
		catDir := filepath.Join(xdg, "yoby", "catalog")
		localFile := filepath.Join(xdg, "yoby", "local.toml")
		home := os.Getenv("HOME")
		sshDir := filepath.Join(home, ".ssh")
		if err := os.MkdirAll(sshDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sshDir, "cliente"), []byte("dummy-key\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		// Ruta relativa -> falla sin crear nada.
		_, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{".ssh/cliente"}})
		if err == nil || !strings.Contains(err.Error(), "~/") {
			t.Fatalf("esperaba error indicando ruta absoluta o ~/, obtuvo: %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "identities", "cliente.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse identities/cliente.toml")
		}

		// Llave inexistente -> falla indicando la ruta sin crear nada.
		_, err = IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/nada"}})
		if err == nil || !strings.Contains(err.Error(), "~/.ssh/nada") {
			t.Fatalf("esperaba error indicando ~/.ssh/nada, obtuvo: %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(catDir, "identities", "cliente.toml")); !os.IsNotExist(statErr) {
			t.Errorf("no debió crearse identities/cliente.toml")
		}

		// Llave existente con ~/ -> guarda tal como se indicó.
		res, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}})
		if err != nil {
			t.Fatalf("IdentityAdd falló: %v", err)
		}
		if res.ID != "cliente" {
			t.Errorf("ID = %q, esperaba cliente", res.ID)
		}
		cfg, err := config.LoadLocal(localFile)
		if err != nil {
			t.Fatal(err)
		}
		keys := cfg.Identities["cliente"].Keys
		if len(keys) != 1 || keys[0] != "~/.ssh/cliente" {
			t.Errorf("keys en local.toml = %v, esperaba [~/.ssh/cliente]", keys)
		}
		if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "identities/cliente.toml" {
			t.Errorf("archivos en commit = %q, esperaba identities/cliente.toml", files)
		}
	})
}

func TestIdentityAddGit(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")
	str := func(s string) *string { return &s }
	cliente := filepath.Join(catDir, "identities", "cliente.toml")

	for name, c := range map[string]struct {
		opts     IdentityAddOptions
		category ErrorCategory
		code     string
		mention  string
	}{
		"solo el nombre":  {IdentityAddOptions{ID: "cliente", GitName: str("Ana")}, CategoryUsage, "cli.usage", "--git-email"},
		"solo el correo":  {IdentityAddOptions{ID: "cliente", GitEmail: str("ana@x.com")}, CategoryUsage, "cli.usage", "--git-name"},
		"nombre vacío":    {IdentityAddOptions{ID: "cliente", GitName: str(""), GitEmail: str("ana@x.com")}, CategoryGeneral, "identity.invalid", ""},
		"control en mail": {IdentityAddOptions{ID: "cliente", GitName: str("Ana"), GitEmail: str("ana@x.com\n")}, CategoryGeneral, "identity.invalid", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := IdentityAdd(ctx, c.opts)
			if !isCode(err, c.code) || !IsCategory(err, c.category) || !strings.Contains(err.Error(), c.mention) {
				t.Fatalf("error = %v", err)
			}
			if _, statErr := os.Stat(cliente); !os.IsNotExist(statErr) {
				t.Error("no debía crearse identities/cliente.toml")
			}
		})
	}

	res, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente", GitName: str("Ana Pérez"), GitEmail: str("ana@cliente.com")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Git == nil || *res.Git != (GitIdentitySummary{Name: "Ana Pérez", Email: "ana@cliente.com"}) || !strings.Contains(res.Text(), "Ana Pérez <ana@cliente.com>") {
		t.Errorf("resultado = %+v\n%s", res, res.Text())
	}
	data, err := os.ReadFile(cliente)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalog.Load(catDir)
	if err != nil {
		t.Fatalf("el catálogo debía ser válido: %v\n%s", err, data)
	}
	id, _ := catalog.ParseID("cliente")
	if g, ok := cat.Identities()[id].Git(); !ok || g.Name() != "Ana Pérez" || g.Email() != "ana@cliente.com" {
		t.Errorf("[git] = %+v, %v\n%s", g, ok, data)
	}
}

func TestProjectCreate(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")

	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
		t.Fatal(err)
	}

	// Identidad inexistente -> código 1 sin crear projects/api/.
	_, err := ProjectCreate(ctx, ProjectCreateOptions{
		ID:         "api",
		Identities: []string{"inexistente"},
	})
	if err == nil || !IsCategory(err, CategoryGeneral) || !strings.Contains(err.Error(), "inexistente") {
		t.Fatalf("esperaba error general indicando inexistente, obtuvo: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(catDir, "projects", "api")); !os.IsNotExist(statErr) {
		t.Errorf("no debió crearse projects/api/")
	}

	// Proyecto válido con dos repositorios.
	res, err := ProjectCreate(ctx, ProjectCreateOptions{
		ID:         "api",
		Identities: []string{"cliente"},
		Repos: []string{
			"git@github.com:org/api.git",
			"git@github.com:org/shared.git",
		},
	})
	if err != nil {
		t.Fatalf("ProjectCreate falló: %v", err)
	}
	if len(res.Repositories) != 2 || res.Repositories[0].Name != "api" || res.Repositories[1].Name != "shared" {
		t.Errorf("repositorios inesperados: %+v", res.Repositories)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "projects/api/project.toml" {
		t.Errorf("archivos en commit = %q, esperaba projects/api/project.toml", files)
	}

	// Verificar recargando el catálogo.
	cat, err := catalog.Load(catDir)
	if err != nil {
		t.Fatalf("catalog.Load tras project create falló: %v", err)
	}
	projID, _ := catalog.ParseID("api")
	proj := cat.Projects()[projID]
	primary, ok := proj.PrimaryRepository()
	if !ok || primary.Name() != "api" {
		t.Errorf("PrimaryRepository = (%+v, %v), esperaba api", primary, ok)
	}
	// Sin labels ni ícono, el archivo no los menciona.
	const plain = "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nurl = \"git@github.com:org/shared.git\"\n"
	if got := readProject(t, catDir, "api"); got != plain {
		t.Errorf("project.toml =\n%s", got)
	}

	// Con labels (una repetida) e ícono.
	res, err = ProjectCreate(ctx, ProjectCreateOptions{ID: "pagos", Identities: []string{"cliente"}, Labels: []string{"acme", "interno", "acme"}, SetIcon: true, Icon: "rings:pagos"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Labels, " ") != "acme interno" || res.Icon != "rings:pagos" {
		t.Errorf("resultado = %+v", res)
	}
	if got := readProject(t, catDir, "pagos"); got != "id = \"pagos\"\nidentities = [\"cliente\"]\nlabels = [\"acme\", \"interno\"]\nicon = \"rings:pagos\"\n" {
		t.Errorf("project.toml =\n%s", got)
	}
	if _, err := catalog.Load(catDir); err != nil {
		t.Error(err)
	}

	for code, opts := range map[string]ProjectCreateOptions{
		"project.invalid_label": {ID: "malo", Labels: []string{"Acme SA"}},
		"project.invalid_icon":  {ID: "malo", SetIcon: true},
		"project.exists":        {ID: "pagos", Labels: []string{"otra"}},
	} {
		commits := runGit(t, catDir, "rev-list", "--count", "HEAD")
		if _, err := ProjectCreate(ctx, opts); !isCode(err, code) || !IsCategory(err, CategoryGeneral) {
			t.Errorf("%s: error = %v", code, err)
		}
		if !strings.Contains(readProject(t, catDir, "pagos"), "acme") {
			t.Errorf("%s: cambió un proyecto que ya existía", code)
		}
		if _, err := os.Stat(filepath.Join(catDir, "projects", "malo")); !os.IsNotExist(err) || runGit(t, catDir, "rev-list", "--count", "HEAD") != commits {
			t.Errorf("%s: no debía crear nada", code)
		}
	}
}

// Con Check, ProjectCreate da los mismos errores sin escribir ni commitear, y
// la validación de los repositorios es la misma que usa el comando.
func TestProjectCreateCheck(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "cliente"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "api", Identities: []string{"cliente"}}); err != nil {
		t.Fatal(err)
	}
	var commits string
	unchanged := func(what string) {
		t.Helper()
		if status := runGit(t, catDir, "status", "--porcelain"); status != "" {
			t.Errorf("%s: el catálogo cambió:\n%s", what, status)
		}
		if n := runGit(t, catDir, "rev-list", "--count", "HEAD"); n != commits {
			t.Errorf("%s: commits = %s, quiero %s", what, n, commits)
		}
		if _, err := os.Stat(filepath.Join(catDir, "projects", "pagos")); !os.IsNotExist(err) {
			t.Errorf("%s: se creó projects/pagos", what)
		}
	}
	commits = runGit(t, catDir, "rev-list", "--count", "HEAD")

	for code, opts := range map[string]ProjectCreateOptions{
		"project.exists":           {ID: "api", Identities: []string{"cliente"}},
		"project.invalid":          {ID: "Mi API"},
		"project.invalid_identity": {ID: "pagos", Identities: []string{"inexistente"}},
		"project.invalid_repo":     {ID: "pagos", Repos: []string{"git@host:org/api.git", "https://otro/api"}},
		"project.invalid_label":    {ID: "pagos", Labels: []string{"Acme SA"}},
		"project.invalid_icon":     {ID: "pagos", SetIcon: true, Icon: "no-existe:pagos"},
	} {
		opts.Check = true
		if _, err := ProjectCreate(ctx, opts); !isCode(err, code) {
			t.Errorf("%s: error = %v", code, err)
		}
		unchanged(code)
	}
	// Una URL que no sirve.
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "pagos", Repos: []string{"no es una url"}, Check: true}); !isCode(err, "project.invalid_repo") {
		t.Errorf("url no válida: error = %v", err)
	}

	// Lo válido dice lo que se crearía, sin crearlo.
	res, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "pagos", Identities: []string{"cliente"}, Labels: []string{"acme"}, Repos: []string{"git@host:org/pagos.git"}, SetIcon: true, Icon: "rings:pagos", Check: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != "pagos" || res.Icon != "rings:pagos" || len(res.Repositories) != 1 || res.Repositories[0].Name != "pagos" {
		t.Errorf("resultado = %+v", res)
	}
	unchanged("válido")

	// CheckProjectRepos: la misma regla que el comando.
	if err := CheckProjectRepos([]string{"git@host:org/api.git", "https://otro/api"}, nil); !isCode(err, "project.invalid_repo") || !strings.Contains(err.Error(), `ya hay un repositorio "api"`) {
		t.Errorf("repetido: %v", err)
	}
	if err := CheckProjectRepos([]string{"no es una url"}, nil); !isCode(err, "project.invalid_repo") {
		t.Errorf("url no válida: %v", err)
	}
	if err := CheckProjectRepos([]string{"git@host:org/api.git", "/srv/src/web"}, nil); err != nil {
		t.Errorf("válidos: %v", err)
	}
	if err := CheckProjectRepos(nil, nil); err != nil {
		t.Errorf("sin repositorios: %v", err)
	}
}

func readProject(t *testing.T, catDir, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(catDir, "projects", id, "project.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEntityCommandsRejectControlCharsWithoutCorruptingCatalog(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")

	// R2: --ssh con carácter de control (\a) debe fallar con código 1 sin corromper el catálogo.
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "bad-ssh", SSH: "a\ab"}); !IsCategory(err, CategoryGeneral) {
		t.Fatalf("TargetAdd --ssh con \\a: esperaba error general, obtuvo %v", err)
	}
	if _, err := TargetAdd(ctx, TargetAddOptions{ID: "bad-root", Root: "/tmp/a\ab"}); !IsCategory(err, CategoryGeneral) {
		t.Fatalf("TargetAdd --root con \\a: esperaba error general, obtuvo %v", err)
	} else if !strings.Contains(err.Error(), "caracteres de control") || strings.Contains(err.Error(), "debe ser absoluta") {
		t.Errorf("TargetAdd --root con \\a debe indicar caracteres de control, no ruta absoluta: %q", err.Error())
	}
	if _, err := IdentityAdd(ctx, IdentityAddOptions{ID: "bad-key", Keys: []string{"/tmp/a\ab"}}); !IsCategory(err, CategoryGeneral) {
		t.Fatalf("IdentityAdd --key con \\a: esperaba error general, obtuvo %v", err)
	} else if !strings.Contains(err.Error(), "caracteres de control") || strings.Contains(err.Error(), "debe ser absoluta") {
		t.Errorf("IdentityAdd --key con \\a debe indicar caracteres de control, no ruta absoluta: %q", err.Error())
	}
	if _, err := ProjectCreate(ctx, ProjectCreateOptions{ID: "bad-repo", Repos: []string{"https://host/org/a\ab.git"}}); !IsCategory(err, CategoryGeneral) {
		t.Fatalf("ProjectCreate --repo con \\a: esperaba error general, obtuvo %v", err)
	}

	// El catálogo debe seguir completamente válido (código 0, no código 3).
	if _, err := catalog.Load(catDir); err != nil {
		t.Fatalf("el catálogo quedó corrupto tras rechazar caracteres de control: %v", err)
	}
}

type recordingApplier struct {
	plans []plan.Plan
	real  *local.Executor
}

func (r *recordingApplier) Apply(ctx context.Context, p plan.Plan) error {
	r.plans = append(r.plans, p)
	return r.real.Apply(ctx, p)
}

func TestTargetAddThisMachineRunsSinglePlanThroughExecutor(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	ctx := context.Background()
	if _, err := InitCatalog(ctx, ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")

	rec := &recordingApplier{real: local.NewExecutor()}
	if _, err := targetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "laptop", ThisMachine: true}, rec); err != nil {
		t.Fatalf("targetAddAt falló: %v", err)
	}

	if len(rec.plans) != 1 {
		t.Fatalf("esperaba 1 solo plan enviado al ejecutor, obtuvo %d", len(rec.plans))
	}
	var sawEntity, sawLocal, sawCommit bool
	for _, s := range rec.plans[0].Steps {
		if wf, ok := s.(plan.WriteFileStep); ok {
			if strings.HasSuffix(wf.Path, filepath.Join("targets", "laptop.toml")) {
				sawEntity = true
			}
			if wf.Path == localFile {
				sawLocal = true
			}
		}
		if s.Kind() == plan.KindGitCommit {
			sawCommit = true
		}
	}
	if !sawEntity || !sawLocal || !sawCommit {
		t.Errorf("el plan debe incluir entidad, local.toml y commit (entity=%v local=%v commit=%v)", sawEntity, sawLocal, sawCommit)
	}
}

// Los rechazos de un valor dicen en details.field cuál fue, sin cambiar el
// código: el manager muestra el error en ese campo.
func TestRejectedValueField(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	ctx := context.Background()
	empty := ""
	for name, c := range map[string]struct {
		run         func() error
		code, field string
	}{
		"target add id": {func() error {
			_, err := targetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "../x"}, realApplier())
			return err
		}, "target.invalid", "id"},
		"target add repetido": {func() error {
			_, err := targetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "vps-1"}, realApplier())
			return err
		}, "target.exists", "id"},
		"target add alias": {func() error {
			_, err := targetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "vps-3", SSH: "-oProxyCommand=x"}, realApplier())
			return err
		}, "target.invalid", "ssh"},
		"target add raíz": {func() error {
			_, err := targetAddAt(ctx, catDir, localFile, TargetAddOptions{ID: "vps-4", Root: "yoby"}, realApplier())
			return err
		}, "target.invalid", "root"},
		"target edit alias vacío": {func() error {
			_, err := targetEditAt(ctx, catDir, localFile, TargetEditOptions{ID: "vps-1", SetSSH: true}, realApplier())
			return err
		}, "target.invalid", "ssh"},
		"target edit alias": {func() error {
			_, err := targetEditAt(ctx, catDir, localFile, TargetEditOptions{ID: "vps-1", SetSSH: true, SSH: "a b"}, realApplier())
			return err
		}, "target.invalid", "ssh"},
		"target edit raíz vacía": {func() error {
			_, err := targetEditAt(ctx, catDir, localFile, TargetEditOptions{ID: "acme-nuevo", SetRoot: true}, realApplier())
			return err
		}, "target.invalid", "root"},
		"identity add id": {func() error {
			_, err := identityAddAt(ctx, catDir, localFile, IdentityAddOptions{ID: "Mal"}, realApplier())
			return err
		}, "identity.invalid", "id"},
		"identity add repetida": {func() error {
			_, err := identityAddAt(ctx, catDir, localFile, IdentityAddOptions{ID: "cliente"}, realApplier())
			return err
		}, "identity.exists", "id"},
		"identity add git": {func() error {
			_, err := identityAddAt(ctx, catDir, localFile, IdentityAddOptions{ID: "nueva", GitName: strPtr("Ana"), GitEmail: &empty}, realApplier())
			return err
		}, "identity.invalid", "git"},
		"identity edit git": {func() error {
			_, err := identityEditAt(ctx, catDir, localFile, IdentityEditOptions{ID: "cliente", GitName: strPtr("Ana"), GitEmail: &empty}, realApplier())
			return err
		}, "identity.invalid", "git"},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.run()
			e, ok := AsError(err)
			if !ok || e.Code != c.code {
				t.Fatalf("error = %v", err)
			}
			if d, ok := e.Details.(map[string]string); !ok || d["field"] != c.field {
				t.Errorf("details = %#v, esperaba field %q", e.Details, c.field)
			}
		})
	}
}

func TestProfileShow(t *testing.T) {
	t.Run("perfil completo", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "profile/config.toml", "[tools]\nfd = \"10\"\nripgrep = \"14\"\n\n[dotfiles]\n"+
			"\"~/.config/nvim/init.lua\" = { content = \"-- nvim\" }\n"+
			"\"~/.bashrc/alias\" = { block = \"alias ll='ls -l'\" }\n"+
			"\"~/.bashrc/path\" = { line = \"export A=1\" }\n")
		writeCatalogFile(t, catDir, "profile/mise.lock", "[[tools.fd]]\nversion = \"10\"\n")
		writeCatalogFile(t, catDir, "profile/yoby.toml", "[persist]\n\"~/.local/share/atuin\" = \"user\"\n")
		res, err := profileShowAt(catDir)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(res)
		const want = `{"config_path":"profile/config.toml","config_exists":true,` +
			`"tools":[{"name":"fd","in_lock":true},{"name":"ripgrep","in_lock":false}],` +
			`"lock":{"path":"profile/mise.lock","exists":true,"complete":false},` +
			`"dotfiles":[{"target":"~/.bashrc","kind":"edit"},{"target":"~/.config/nvim/init.lua","kind":"replace"}],` +
			`"persist":[{"path":"~/.local/share/atuin","level":"user"}]}`
		if string(out) != want {
			t.Errorf("json =\n%s\nesperaba\n%s", out, want)
		}
		for _, s := range []string{"ripgrep", "sin fijar", "incompleto", "~/.bashrc", "lo edita", "lo reemplaza", "~/.local/share/atuin"} {
			if !strings.Contains(res.Text(), s) {
				t.Errorf("falta %q en:\n%s", s, res.Text())
			}
		}
	})

	t.Run("sin perfil", func(t *testing.T) {
		res, err := profileShowAt(projectCatalog(t))
		if err != nil {
			t.Fatal(err)
		}
		if res.ConfigExists || len(res.Tools)+len(res.Dotfiles)+len(res.Persist) != 0 || res.Tools == nil || res.Dotfiles == nil || res.Persist == nil {
			t.Errorf("resultado = %+v", res)
		}
		if res.Text() != "El perfil no declara herramientas, dotfiles ni carpetas persistentes.\nConfiguración de mise profile/config.toml: no existe\nLockfile profile/mise.lock: no existe; no hace falta, no hay herramientas" {
			t.Errorf("texto = %q", res.Text())
		}
	})

	// Una configuración sin herramientas no es lo mismo que no tenerla, y un
	// lockfile que sobra se dice.
	t.Run("configuración vacía con lockfile", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "profile/config.toml", "[tools]\n")
		writeCatalogFile(t, catDir, "profile/mise.lock", "")
		res, err := profileShowAt(catDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"Configuración de mise profile/config.toml: existe", "Lockfile profile/mise.lock: sobra: no hay herramientas", "Herramientas: ninguna"} {
			if !strings.Contains(res.Text(), s) {
				t.Errorf("falta %q en:\n%s", s, res.Text())
			}
		}
	})

	t.Run("lockfile sin configuración", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "profile/mise.lock", "")
		res, err := profileShowAt(catDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"Configuración de mise profile/config.toml: no existe", "Lockfile profile/mise.lock: sobra"} {
			if !strings.Contains(res.Text(), s) {
				t.Errorf("falta %q en:\n%s", s, res.Text())
			}
		}
	})

	t.Run("catálogo inválido", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "profile/config.toml", "[tools\n")
		if _, err := profileShowAt(catDir); !IsCategory(err, CategoryCatalogInvalid) {
			t.Errorf("error = %v", err)
		}
	})
}
