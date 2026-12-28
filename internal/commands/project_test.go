package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// projectCatalog es un catálogo con pagos y facturas (acme), infra (globex) y
// notas (sin label), todo commiteado.
func projectCatalog(t *testing.T) string {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	if _, err := InitCatalog(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")
	for rel, content := range map[string]string{
		"identities/cliente.toml":        "id = \"cliente\"\n",
		"identities/personal.toml":       "id = \"personal\"\n",
		"targets/vps.toml":               "id = \"vps\"\nssh = \"vps\"\n",
		"projects/pagos/project.toml":    "id = \"pagos\"\nidentities = [\"cliente\"]\nlabels = [\"acme\", \"interno\"]\n\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/api.git\"\n\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\n",
		"projects/facturas/project.toml": "id = \"facturas\"\nlabels = [\"acme\"]\nicon = \"rings:fact\"\n",
		"projects/infra/project.toml":    "id = \"infra\"\nidentities = [\"cliente\"]\nlabels = [\n  \"globex\",\n]\n",
		"projects/notas/project.toml":    "id = \"notas\"\n",
		"workspaces/pagos-local.toml":    "id = \"pagos-local\"\nproject = \"pagos\"\ntarget = \"vps\"\nidentity = \"cliente\"\n",
		"workspaces/api-pagos.toml":      "id = \"api-pagos\"\nproject = \"pagos\"\ntarget = \"vps\"\nidentity = \"cliente\"\n",
	} {
		full := filepath.Join(catDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, catDir, "add", ".")
	runGit(t, catDir, "commit", "-m", "catálogo de prueba")
	return catDir
}

func TestProjectList(t *testing.T) {
	catDir := projectCatalog(t)
	list := func(labels ...string) (ProjectListResult, string) {
		t.Helper()
		res, err := projectListAt(catDir, ProjectListOptions{Labels: labels})
		if err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return res, string(out)
	}

	_, out := list()
	const want = `{"projects":[` +
		`{"id":"facturas","labels":["acme"],"icon":"rings:fact","identities":[],"repositories":[],"workspaces":[],"tools":[],"import":null,"lock":{"path":"projects/facturas/mise.lock","exists":false,"complete":true}},` +
		`{"id":"infra","labels":["globex"],"icon":"shapes:infra","identities":["cliente"],"repositories":[],"workspaces":[],"tools":[],"import":null,"lock":{"path":"projects/infra/mise.lock","exists":false,"complete":true}},` +
		`{"id":"notas","labels":[],"icon":"shapes:notas","identities":[],"repositories":[],"workspaces":[],"tools":[],"import":null,"lock":{"path":"projects/notas/mise.lock","exists":false,"complete":true}},` +
		`{"id":"pagos","labels":["acme","interno"],"icon":"shapes:pagos","identities":["cliente"],` +
		`"repositories":[{"name":"api","url":"git@h:o/api.git"},{"name":"sdk","url":"git@h:o/sdk.git"}],"workspaces":["api-pagos","pagos-local"],"tools":[],"import":null,"lock":{"path":"projects/pagos/mise.lock","exists":false,"complete":true}}]}`
	if out != want {
		t.Errorf("json =\n%s\nesperaba\n%s", out, want)
	}

	res, out := list("acme")
	for _, s := range []string{"pagos", "facturas", "acme", "api-pagos, pagos-local"} {
		if !strings.Contains(res.Text(), s) {
			t.Errorf("falta %q en:\n%s", s, res.Text())
		}
	}
	for _, secret := range []string{"interno", "globex", "infra", "notas"} {
		if strings.Contains(res.Text()+out, secret) {
			t.Errorf("con acme se nombra %q:\n%s\n%s", secret, res.Text(), out)
		}
	}
	if res, _ := list("globex", "interno"); len(res.Projects) != 2 {
		t.Errorf("cualquiera de las dos = %+v", res.Projects)
	}
	if res, out := list("otra"); out != `{"projects":[]}` || res.Text() != "Ningún proyecto tiene la label otra." {
		t.Errorf("sin resultados = %s, %q", out, res.Text())
	}
}

// pagosImport es un registro de importación del repositorio api de pagos.
func pagosImport(body string) string {
	return "format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
		catalog.URLFingerprint("git@h:o/api.git") + "\"\nfile = \"mise.toml\"\n\n" + body
}

func writeCatalogFile(t *testing.T, catDir, rel, content string) {
	t.Helper()
	full := filepath.Join(catDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listedProject(t *testing.T, catDir, id string) ProjectListItem {
	t.Helper()
	res, err := projectListAt(catDir, ProjectListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Projects {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no se listó %s", id)
	return ProjectListItem{}
}

func TestProjectListMise(t *testing.T) {
	t.Run("herramienta sin fijar", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "projects/pagos/mise.toml", "[tools]\njq = \"1.7.1\"\nyq = \"4\"\n")
		writeCatalogFile(t, catDir, "projects/pagos/mise.lock", "[[tools.jq]]\nversion = \"1.7.1\"\n")
		p := listedProject(t, catDir, "pagos")
		want := []ProjectTool{{Name: "jq", Origin: "manual", InLock: true}, {Name: "yq", Origin: "manual"}}
		if fmt.Sprint(p.Tools) != fmt.Sprint(want) || p.Import != nil {
			t.Errorf("herramientas = %+v, importación = %+v", p.Tools, p.Import)
		}
		if p.Lock != (ProjectLockState{Path: "projects/pagos/mise.lock", Exists: true}) {
			t.Errorf("lockfile = %+v", p.Lock)
		}
	})

	t.Run("herramientas y tareas importadas", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "projects/pagos/mise-imports.toml",
			pagosImport("[tools]\nnode = \"22\"\n\n[tasks.test]\ndescription = \"Corre los tests\"\nrun = [\"npm test\"]\n"))
		p := listedProject(t, catDir, "pagos")
		out, _ := json.Marshal(p)
		for _, s := range []string{
			`"tools":[{"name":"node","origin":"imported","versions":["22"],"in_lock":false}]`,
			`"import":{"repository":"api","tools":[{"name":"node","versions":["22"]}],"tasks":[{"name":"test","description":"Corre los tests"}],"displaced":[],"excluded":[]}`,
			`"lock":{"path":"projects/pagos/mise.lock","exists":false,"complete":false}`,
		} {
			if !strings.Contains(string(out), s) {
				t.Errorf("falta %s en\n%s", s, out)
			}
		}
	})

	t.Run("proyecto sin herramientas", func(t *testing.T) {
		p := listedProject(t, projectCatalog(t), "notas")
		if len(p.Tools) != 0 || p.Tools == nil || p.Import != nil || !p.Lock.Complete || p.Lock.Exists {
			t.Errorf("notas = %+v", p)
		}
	})

	t.Run("importación desplazada por completo", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "projects/pagos/mise-imports.toml", pagosImport("[tools]\nnode = \"22\"\n"))
		writeCatalogFile(t, catDir, "projects/pagos/mise.toml", "[tools]\nnode = \"20\"\n")
		p := listedProject(t, catDir, "pagos")
		if len(p.Tools) != 1 || p.Tools[0].Origin != "manual" || p.Tools[0].Versions != nil {
			t.Errorf("herramientas = %+v", p.Tools)
		}
		if p.Import == nil || len(p.Import.Displaced) != 1 || p.Import.Displaced[0].Name != "node" || len(p.Import.Tools) != 1 {
			t.Errorf("importación = %+v", p.Import)
		}
	})

	t.Run("configuración que open no puede combinar", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "projects/pagos/mise.toml", "tasks = 1\n")
		writeCatalogFile(t, catDir, "projects/pagos/mise-imports.toml", pagosImport("[tools]\nnode = \"22\"\n\n[tasks.test]\nrun = [\"t\"]\n"))
		cat, err := loadValidCatalog(catDir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := effectiveProjectMise(cat.Projects()[mustID(t, "pagos")], nil); err == nil {
			t.Fatal("open debía fallar al combinar")
		}
		p := listedProject(t, catDir, "pagos")
		if len(p.Tools) != 1 || p.Import == nil || len(p.Import.Tasks) != 1 {
			t.Errorf("pagos = %+v", p)
		}
	})

	t.Run("versión cambiada con la misma clave sigue completa", func(t *testing.T) {
		catDir := projectCatalog(t)
		writeCatalogFile(t, catDir, "projects/pagos/mise.toml", "[tools]\njq = \"1.8\"\n")
		writeCatalogFile(t, catDir, "projects/pagos/mise.lock", "[[tools.jq]]\nversion = \"1.7.1\"\n")
		if p := listedProject(t, catDir, "pagos"); !p.Lock.Complete || !p.Tools[0].InLock {
			t.Errorf("pagos = %+v", p)
		}
	})

	t.Run("complete coincide con lo que decide open", func(t *testing.T) {
		cases := map[string]map[string]string{
			"manual sin fijar":    {"projects/pagos/mise.toml": "[tools]\njq = \"1\"\n"},
			"manual fijada":       {"projects/pagos/mise.toml": "[tools]\njq = \"1\"\n", "projects/pagos/mise.lock": "[[tools.jq]]\nversion = \"1\"\n"},
			"importada sin fijar": {"projects/pagos/mise-imports.toml": pagosImport("[tools]\nnode = \"22\"\n"), "projects/pagos/mise.lock": "[[tools.jq]]\nversion = \"1\"\n"},
			"importada fijada":    {"projects/pagos/mise-imports.toml": pagosImport("[tools]\nnode = \"22\"\n"), "projects/pagos/mise.lock": "[[tools.node]]\nversion = \"22\"\n"},
			"manual por nombre":   {"projects/pagos/mise.toml": "[tools]\n\"aqua:jqlang/jq\" = \"1\"\n", "projects/pagos/mise.lock": "[[tools.jq]]\nversion = \"1\"\n"},
			"desplazada":          {"projects/pagos/mise-imports.toml": pagosImport("[tools]\nnode = \"22\"\n"), "projects/pagos/mise.toml": "[tools]\nnode = \"20\"\n", "projects/pagos/mise.lock": "[[tools.node]]\nversion = \"20\"\n"},
			"sin herramientas":    {},
		}
		for name, files := range cases {
			t.Run(name, func(t *testing.T) {
				catDir := projectCatalog(t)
				for rel, content := range files {
					writeCatalogFile(t, catDir, rel, content)
				}
				cat, err := loadValidCatalog(catDir)
				if err != nil {
					t.Fatal(err)
				}
				_, err = checkMiseLayers(cat, cat.Projects()[mustID(t, "pagos")], nil, mustID(t, "pagos-local"), "")
				var cmdErr *Error
				openMissing := errors.As(err, &cmdErr) && cmdErr.Code == "mise.lock_missing"
				if err != nil && !openMissing {
					t.Fatal(err)
				}
				if p := listedProject(t, catDir, "pagos"); p.Lock.Complete == openMissing {
					t.Errorf("complete = %v, open lock_missing = %v", p.Lock.Complete, openMissing)
				}
			})
		}
	})
}

func TestProjectEdit(t *testing.T) {
	catDir := projectCatalog(t)
	ctx := context.Background()
	commits := func() string { return runGit(t, catDir, "rev-list", "--count", "HEAD") }

	res, err := ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Labels: []string{"globex", "urgente", "globex"}, SetIcon: true, Icon: "glass:pagos"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || strings.Join(res.Labels, " ") != "globex urgente" || res.Icon != "glass:pagos" {
		t.Errorf("resultado = %+v", res)
	}
	const want = "id = \"pagos\"\nidentities = [\"cliente\"]\nlabels = [\"globex\", \"urgente\"]\nicon = \"glass:pagos\"\n\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/api.git\"\n\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\n"
	if got := readProject(t, catDir, "pagos"); got != want {
		t.Errorf("project.toml =\n%s", got)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "projects/pagos/project.toml" {
		t.Errorf("archivos del commit = %q", files)
	}

	// Nada que cambiar: ni con lo mismo, ni con el ícono que ya le toca.
	before := commits()
	for _, opts := range []ProjectEditOptions{
		{ID: "pagos", Labels: []string{"globex", "urgente"}, SetIcon: true, Icon: "glass:pagos"},
		{ID: "notas", NoLabels: true, SetIcon: true, Icon: "shapes:notas"},
	} {
		res, err := ProjectEdit(ctx, opts)
		if err != nil || res.Changed || !strings.Contains(res.Text(), "nada que cambiar") {
			t.Errorf("%+v: %+v, %v", opts, res, err)
		}
	}
	if commits() != before {
		t.Error("sin cambios no hay commit")
	}

	if _, err := ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", NoLabels: true}); err != nil {
		t.Fatal(err)
	}
	if got := readProject(t, catDir, "pagos"); strings.Contains(got, "labels") || !strings.Contains(got, "glass:pagos") {
		t.Errorf("sin labels =\n%s", got)
	}
}

func TestProjectEditRejected(t *testing.T) {
	catDir := projectCatalog(t)
	head, infra := runGit(t, catDir, "rev-parse", "HEAD"), readProject(t, catDir, "infra")
	for name, c := range map[string]struct {
		opts     ProjectEditOptions
		category ErrorCategory
		code     string
	}{
		"nada que editar":        {ProjectEditOptions{ID: "pagos"}, CategoryUsage, "cli.usage"},
		"label y no-labels":      {ProjectEditOptions{ID: "pagos", Labels: []string{"a"}, NoLabels: true}, CategoryUsage, "cli.usage"},
		"repo y no-repos":        {ProjectEditOptions{ID: "pagos", Repos: []string{"git@h:o/a.git"}, NoRepos: true}, CategoryUsage, "cli.usage"},
		"no existe":              {ProjectEditOptions{ID: "nada", NoLabels: true}, CategoryGeneral, "project.not_found"},
		"id inválido":            {ProjectEditOptions{ID: "../pagos", NoLabels: true}, CategoryGeneral, "project.not_found"},
		"label inválida":         {ProjectEditOptions{ID: "pagos", Labels: []string{"Acme SA"}}, CategoryGeneral, "project.invalid_label"},
		"ícono inválido":         {ProjectEditOptions{ID: "pagos", SetIcon: true, Icon: "acuarela:x"}, CategoryGeneral, "project.invalid_icon"},
		"ícono vacío":            {ProjectEditOptions{ID: "pagos", SetIcon: true}, CategoryGeneral, "project.invalid_icon"},
		"labels en varias filas": {ProjectEditOptions{ID: "infra", Labels: []string{"acme"}}, CategoryGeneral, "project.edit_unsupported"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ProjectEdit(context.Background(), c.opts)
			if !isCode(err, c.code) || !IsCategory(err, c.category) {
				t.Fatalf("error = %v", err)
			}
			if name == "nada que editar" {
				for _, flag := range []string{"--label", "--no-labels", "--icon", "--identity", "--repo", "--no-repos"} {
					if !strings.Contains(err.Error(), flag) {
						t.Errorf("no nombra %s: %v", flag, err)
					}
				}
			}
			if e, _ := AsError(err); strings.HasPrefix(c.code, "project.invalid_") && !hasField(e, map[string]string{"project.invalid_label": "labels", "project.invalid_icon": "icon"}[c.code]) {
				t.Errorf("sin details.field: %v", err)
			}
			if c.code == "project.edit_unsupported" && !strings.Contains(err.Error(), filepath.Join(catDir, "projects", "infra", "project.toml")) {
				t.Errorf("debía indicar el archivo: %v", err)
			}
			// Se pidió cambiar un solo campo: el error es de ese campo.
			if e, _ := AsError(err); name == "labels en varias filas" && !hasField(e, "labels") {
				t.Errorf("sin details.field: %v", err)
			}
		})
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" || readProject(t, catDir, "infra") != infra {
		t.Error("un rechazo no debía cambiar nada")
	}
}

// Si el commit falla, el archivo queda como estaba.
func TestProjectEditCommitFails(t *testing.T) {
	catDir := projectCatalog(t)
	before := readProject(t, catDir, "pagos")
	hook := filepath.Join(catDir, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := projectEditAt(context.Background(), catDir, ProjectEditOptions{ID: "pagos", Labels: []string{"globex"}}, local.NewExecutor())
	if !isCode(err, "catalog.write_failed") {
		t.Fatalf("error = %v", err)
	}
	if got := readProject(t, catDir, "pagos"); got != before || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("quedó a medias:\n%s\n%s", got, runGit(t, catDir, "status", "--porcelain"))
	}
}

// Una edición que se cortó entre escribir y commitear se recupera repitiéndola.
func TestProjectEditInterruptedBeforeCommit(t *testing.T) {
	catDir := projectCatalog(t)
	file := filepath.Join(catDir, "projects", "facturas", "project.toml")
	if err := os.WriteFile(file, []byte("id = \"facturas\"\nlabels = [\"globex\"]\nicon = \"rings:fact\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := ProjectEditOptions{ID: "facturas", Labels: []string{"globex"}}
	if res, err := ProjectEdit(context.Background(), opts); err != nil || !res.Changed {
		t.Fatalf("debía registrarlo: %+v, %v", res, err)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "projects/facturas/project.toml" || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("commit = %q, pendiente = %q", files, runGit(t, catDir, "status", "--porcelain"))
	}
	if res, err := ProjectEdit(context.Background(), opts); err != nil || res.Changed {
		t.Errorf("la segunda vez no hay nada que hacer: %+v, %v", res, err)
	}
}

// `labels = []` también se quita, una sola vez.
func TestProjectEditRemovesEmptyList(t *testing.T) {
	catDir := projectCatalog(t)
	if err := os.WriteFile(filepath.Join(catDir, "projects", "notas", "project.toml"), []byte("id = \"notas\"\nlabels = []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "commit", "-am", "lista vacía")
	for i, want := range []bool{true, false} {
		if res, err := ProjectEdit(context.Background(), ProjectEditOptions{ID: "notas", NoLabels: true}); err != nil || res.Changed != want {
			t.Errorf("vez %d = %+v, %v", i+1, res, err)
		}
	}
	if got := readProject(t, catDir, "notas"); got != "id = \"notas\"\n" {
		t.Errorf("quedó:\n%s", got)
	}
}

func TestProjectEditIdentities(t *testing.T) {
	catDir := projectCatalog(t)
	ctx := context.Background()
	head := runGit(t, catDir, "rev-parse", "HEAD")

	// pagos tiene dos workspaces con cliente: no se puede dejar fuera.
	_, err := ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Identities: []string{"personal"}})
	e, ok := AsError(err)
	if !ok || e.Code != "project.identity_in_use" {
		t.Fatalf("error = %v", err)
	}
	out, _ := json.Marshal(e.Details)
	if string(out) != `{"field":"identities","workspaces":["api-pagos","pagos-local"]}` {
		t.Errorf("details = %s", out)
	}
	_, err = ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Identities: []string{"nadie"}})
	if e, ok := AsError(err); !ok || e.Code != "project.invalid_identity" || !hasField(e, "identities") {
		t.Errorf("identidad que no existe = %v", err)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Fatal("un rechazo no debía cambiar nada")
	}

	// Sumar una identidad sí, y dejar fuera una que nadie usa.
	res, err := ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Identities: []string{"cliente", "personal", "cliente"}})
	if err != nil || !res.Changed || strings.Join(res.Identities, " ") != "cliente personal" {
		t.Fatalf("%+v, %v", res, err)
	}
	if got := readProject(t, catDir, "pagos"); !strings.Contains(got, "identities = [\"cliente\", \"personal\"]\n") || !strings.Contains(got, "# El principal va primero.") {
		t.Errorf("project.toml =\n%s", got)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "projects/pagos/project.toml" {
		t.Errorf("archivos del commit = %q", files)
	}
	if res, err := ProjectEdit(ctx, ProjectEditOptions{ID: "notas", Identities: []string{"personal"}}); err != nil || !res.Changed || len(res.Notices) > 0 {
		t.Errorf("proyecto sin identidades = %+v, %v", res, err)
	}
}

func TestProjectEditRepos(t *testing.T) {
	catDir := projectCatalog(t)
	ctx := context.Background()

	// pagos tiene api y sdk, y dos workspaces.
	res, err := ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Repos: []string{"git@h:o/api.git", "git@h:o/shared.git"}})
	if err != nil || !res.Changed {
		t.Fatalf("%+v, %v", res, err)
	}
	out, _ := json.Marshal(res)
	for _, s := range []string{`"repos_added":["shared"]`, `"repos_removed":["sdk"]`, `"workspaces":["api-pagos","pagos-local"]`, `"repositories":[{"name":"api","url":"git@h:o/api.git"},{"name":"shared","url":"git@h:o/shared.git"}]`} {
		if !strings.Contains(string(out), s) {
			t.Errorf("falta %s en %s", s, out)
		}
	}
	if len(res.Notices) != 1 || !strings.Contains(res.Notices[0], "shared se clona al abrir api-pagos y pagos-local") || !strings.Contains(res.Notices[0], "sdk sigue en repositories/") {
		t.Errorf("avisos = %q", res.Notices)
	}
	if !strings.Contains(res.Text(), res.Notices[0]) {
		t.Errorf("el texto no tiene el aviso:\n%s", res.Text())
	}
	if got := readProject(t, catDir, "pagos"); !strings.HasSuffix(got, "# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/api.git\"\n\n[[repositories]]\nurl = \"git@h:o/shared.git\"\n") {
		t.Errorf("project.toml =\n%s", got)
	}

	// Una URL nueva con el mismo nombre conserva el clon anterior.
	res, err = ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Repos: []string{"git@h:nueva/api.git", "git@h:o/shared.git"}})
	if err != nil || len(res.Notices) != 1 || !strings.Contains(res.Notices[0], "api-pagos y pagos-local conserva su carpeta api con el clon anterior") {
		t.Errorf("url cambiada = %+v, %v", res, err)
	}

	// Solo reordenarlos no cambia ninguna carpeta de los workspaces: sin aviso.
	res, err = ProjectEdit(ctx, ProjectEditOptions{ID: "pagos", Repos: []string{"git@h:o/shared.git", "git@h:nueva/api.git"}})
	if err != nil || !res.Changed || len(res.Notices) != 0 || len(res.Workspaces) != 0 || res.Repositories[0].Name != "shared" {
		t.Errorf("reordenar = %+v, %v", res, err)
	}

	// El nombre propio se conserva, y un nombre nuevo igual a otro que se deduce
	// no choca con él.
	if err := os.WriteFile(filepath.Join(catDir, "projects", "facturas", "project.toml"),
		[]byte("id = \"facturas\"\nlabels = [\"acme\"]\n\n[[repositories]]\nname = \"backend\" # el viejo\nurl = \"git@h:o/api.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "commit", "-am", "nombre propio")
	res, err = ProjectEdit(ctx, ProjectEditOptions{ID: "facturas", Repos: []string{"git@h:o/api.git", "git@h:otro/api.git"}})
	if err != nil || len(res.Repositories) != 2 || res.Repositories[0].Name != "backend" || res.Repositories[1].Name != "api" {
		t.Fatalf("nombre propio = %+v, %v", res, err)
	}
	if len(res.Notices) != 1 || !strings.Contains(res.Notices[0], "comentarios") || !res.LostComments || len(res.Workspaces) > 0 {
		t.Errorf("sin workspaces solo se avisa de los comentarios: %q", res.Notices)
	}
	if got := readProject(t, catDir, "facturas"); !strings.Contains(got, "url = \"git@h:o/api.git\"\nname = \"backend\"\n\n[[repositories]]\nurl = \"git@h:otro/api.git\"\n") {
		t.Errorf("project.toml =\n%s", got)
	}

	// Rechazos, sin cambiar nada.
	head := runGit(t, catDir, "rev-parse", "HEAD")
	for name, c := range map[string]struct {
		opts ProjectEditOptions
		code string
	}{
		"url inválida":          {ProjectEditOptions{ID: "facturas", Repos: []string{"no es una url"}}, "project.invalid_repo"},
		"colisión real":         {ProjectEditOptions{ID: "facturas", Repos: []string{"git@h:o/web.git", "git@h:otro/web.git"}}, "project.invalid_repo"},
		"colisión con el viejo": {ProjectEditOptions{ID: "facturas", Repos: []string{"git@h:o/api.git", "git@h:x/backend.git"}}, "project.invalid_repo"},
	} {
		_, err := ProjectEdit(ctx, c.opts)
		if e, ok := AsError(err); !ok || e.Code != c.code || !hasField(e, "repositories") {
			t.Errorf("%s = %v", name, err)
		}
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Fatal("un rechazo de los repositorios no debía cambiar nada")
	}
	if err := os.WriteFile(filepath.Join(catDir, "projects", "notas", "project.toml"),
		[]byte("id = \"notas\"\n\n[[repositories]]\nurl = \"git@h:o/a.git\"\n\n[[repositories]]\nname = \"b\"\nurl = \"git@h:o/a.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "commit", "-am", "url repetida")
	head = runGit(t, catDir, "rev-parse", "HEAD")
	if _, err := ProjectEdit(ctx, ProjectEditOptions{ID: "notas", NoRepos: true}); !isCode(err, "project.edit_unsupported") {
		t.Errorf("url repetida = %v", err)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Fatal("un rechazo no debía cambiar nada")
	}

	// Quitarlos todos.
	res, err = ProjectEdit(ctx, ProjectEditOptions{ID: "facturas", NoRepos: true})
	if err != nil || !res.Changed || len(res.Repositories) != 0 {
		t.Fatalf("sin repositorios = %+v, %v", res, err)
	}
	if got := readProject(t, catDir, "facturas"); got != "id = \"facturas\"\nlabels = [\"acme\"]\n" {
		t.Errorf("project.toml = %q", got)
	}
}

func hasField(e *Error, field string) bool {
	out, _ := json.Marshal(e.Details)
	return strings.Contains(string(out), `"field":"`+field+`"`)
}

func TestListRejectsInvalidLabel(t *testing.T) {
	catDir := projectCatalog(t)
	if _, err := projectListAt(catDir, ProjectListOptions{Labels: []string{"Acme SA"}}); !isCode(err, "project.invalid_label") {
		t.Errorf("project list = %v", err)
	}
	if _, err := workspaceListAt(context.Background(), catDir, filepath.Join(filepath.Dir(catDir), "local.toml"), WorkspaceListOptions{Labels: []string{"Acme SA"}}, defaultLifecycleDeps()); !isCode(err, "project.invalid_label") {
		t.Errorf("workspace list = %v", err)
	}
}

// Sin cambios según Git no hay commit ni se toca lo que el usuario preparó,
// aunque el árbol y el último commit difieran en los saltos de línea.
func TestProjectEditUnchangedAccordingToGit(t *testing.T) {
	catDir := projectCatalog(t)
	if err := os.WriteFile(filepath.Join(catDir, ".gitattributes"), []byte("*.toml text eol=crlf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "add", ".")
	runGit(t, catDir, "commit", "-m", "crlf")
	const rel = "projects/facturas/project.toml"
	if err := os.Remove(filepath.Join(catDir, rel)); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "checkout", "--", rel)
	head := readProject(t, catDir, "facturas")
	if !strings.Contains(head, "\r\n") {
		t.Fatalf("la preparación debía dejar CRLF: %q", head)
	}
	if err := os.WriteFile(filepath.Join(catDir, rel), []byte(head+"# preparado\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "add", rel)
	runGit(t, catDir, "restore", "--source=HEAD", "--worktree", "--", rel)

	res, err := ProjectEdit(context.Background(), ProjectEditOptions{ID: "facturas", Labels: []string{"acme"}})
	if err != nil || res.Changed {
		t.Errorf("no había nada que cambiar: %+v, %v", res, err)
	}
	if staged := runGit(t, catDir, "diff", "--cached", "--", rel); !strings.Contains(staged, "# preparado") {
		t.Errorf("se perdió lo preparado: %q", staged)
	}
}

// Con un filtro, un catálogo o un local.toml inválidos no nombran lo que queda
// fuera; sin él, el error lo dice todo.
func TestListErrorsHideFiltered(t *testing.T) {
	catDir := projectCatalog(t)
	localFile := filepath.Join(filepath.Dir(catDir), "local.toml")
	workspaces := func(labels ...string) error {
		_, err := workspaceListAt(context.Background(), catDir, localFile, WorkspaceListOptions{Labels: labels}, defaultLifecycleDeps())
		return err
	}
	projects := func(labels ...string) error {
		_, err := projectListAt(catDir, ProjectListOptions{Labels: labels})
		return err
	}
	check := func(name, code string, category ErrorCategory, secret string, list func(...string) error) {
		t.Helper()
		if err := list(); !isCode(err, code) || !strings.Contains(err.Error(), secret) {
			t.Errorf("%s sin filtro = %v", name, err)
		}
		err := list("acme")
		e, ok := AsError(err)
		if !ok || e.Code != code || e.Category != category || e.Details != nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "yoby catalog validate") {
			t.Errorf("%s con filtro = %#v", name, err)
		}
	}

	if err := os.WriteFile(localFile, []byte("this_target = \"PC_Globex\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("local.toml", "config.local_invalid", CategoryGeneral, "PC_Globex", workspaces)

	if err := os.WriteFile(filepath.Join(catDir, "projects", "infra", "project.toml"), []byte("id = \"infra\"\nlabels = [\"globex\", \"globex\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("project list", "catalog.invalid", CategoryCatalogInvalid, "globex", projects)
	check("workspace list", "catalog.invalid", CategoryCatalogInvalid, "globex", workspaces)
}

// failingCleanup aplica el primer plan y hace fallar los siguientes: la
// limpieza de la carpeta oculta.
type failingCleanup struct{ calls int }

func (f *failingCleanup) Apply(ctx context.Context, p plan.Plan) error {
	f.calls++
	if f.calls > 1 {
		return errors.New("disco de solo lectura")
	}
	return local.NewExecutor().Apply(ctx, p)
}

func TestProjectDelete(t *testing.T) {
	catDir := projectCatalog(t)
	ctx := context.Background()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(catDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(rel string) bool {
		_, err := os.Lstat(filepath.Join(catDir, filepath.FromSlash(rel)))
		return err == nil
	}
	write("projects/facturas/mise/años.toml", "[tools]\n")
	runGit(t, catDir, "add", ".")
	runGit(t, catDir, "commit", "-m", "capa con tilde")

	res, err := ProjectDelete(ctx, ProjectDeleteOptions{ID: "facturas"})
	if err != nil || !res.Deleted || res.Leftover != "" || res.Text() != "Proyecto facturas borrado del catálogo." {
		t.Fatalf("%+v, %v", res, err)
	}
	if exists("projects/facturas") || exists("projects/.borrado-facturas") {
		t.Error("quedó la carpeta")
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "-z", "HEAD"); files != "projects/facturas/mise/años.toml\x00projects/facturas/project.toml\x00" {
		t.Errorf("archivos del commit = %q", files)
	}
	if runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("quedó algo pendiente: %s", runGit(t, catDir, "status", "--porcelain"))
	}

	// Rechazos sin cambiar nada.
	head := runGit(t, catDir, "rev-parse", "HEAD")
	_, err = ProjectDelete(ctx, ProjectDeleteOptions{ID: "pagos"})
	if e, ok := AsError(err); !ok || e.Code != "project.in_use" || !strings.Contains(fmt.Sprint(e.Details), "api-pagos pagos-local") {
		t.Errorf("en uso = %v", err)
	}
	for _, raw := range []string{"facturas", "nada", "../pagos"} {
		if _, err := ProjectDelete(ctx, ProjectDeleteOptions{ID: raw}); !isCode(err, "project.not_found") {
			t.Errorf("%s = %v", raw, err)
		}
	}
	for name, c := range map[string]struct {
		prepare, undo func()
	}{
		"archivo sin registrar": {func() { write("projects/notas/notas.md", "x") }, func() { os.Remove(filepath.Join(catDir, "projects/notas/notas.md")) }},
		"archivo ignorado": {func() { write(".git/info/exclude", "*.env\n"); write("projects/notas/privado.env", "s") },
			func() { os.Remove(filepath.Join(catDir, "projects/notas/privado.env")) }},
		"cambio sin registrar": {func() { write("projects/notas/project.toml", "id = \"notas\"\nlabels = [\"x\"]\n") },
			func() { runGit(t, catDir, "checkout", "--", "projects/notas/project.toml") }},
		"workspace sin registrar": {func() {
			write("workspaces/notas-a.toml", "id = \"notas-a\"\nproject = \"pagos\"\ntarget = \"vps\"\nidentity = \"cliente\"\n")
		},
			func() { os.Remove(filepath.Join(catDir, "workspaces/notas-a.toml")) }},
		"proyecto sin commit": {func() { write("projects/nuevo/project.toml", "id = \"nuevo\"\n") }, func() { os.RemoveAll(filepath.Join(catDir, "projects/nuevo")) }},
	} {
		c.prepare()
		id := "notas"
		if name == "proyecto sin commit" {
			id = "nuevo"
		}
		if _, err := ProjectDelete(ctx, ProjectDeleteOptions{ID: id}); !isCode(err, "catalog.uncommitted") {
			t.Errorf("%s = %v", name, err)
		}
		if !exists("projects/"+id+"/project.toml") || exists("projects/.borrado-"+id) {
			t.Errorf("%s: la carpeta cambió", name)
		}
		c.undo()
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("un rechazo no debía cambiar nada: %s", runGit(t, catDir, "status", "--porcelain"))
	}
}

// Un borrado cortado se termina repitiéndolo, sin dejar el catálogo inválido
// en ningún momento.
func TestProjectDeleteInterrupted(t *testing.T) {
	catDir := projectCatalog(t)
	ctx := context.Background()
	aside := filepath.Join(catDir, "projects", ".borrado-notas")
	commits := func() string { return runGit(t, catDir, "rev-list", "--count", "HEAD") }

	// Cortado entre mover y commitear: el catálogo carga, y repetirlo registra
	// el borrado y limpia.
	if err := os.Rename(filepath.Join(catDir, "projects", "notas"), aside); err != nil {
		t.Fatal(err)
	}
	if _, err := loadValidCatalog(catDir); err != nil {
		t.Fatalf("el catálogo no carga con la carpeta movida: %v", err)
	}
	before := commits()
	if res, err := ProjectDelete(ctx, ProjectDeleteOptions{ID: "notas"}); err != nil || !res.Deleted {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, err := os.Lstat(aside); !os.IsNotExist(err) || commits() == before {
		t.Errorf("debía commitear y limpiar: %v", err)
	}

	// Cortado después del commit: repetirlo da project.not_found y borra lo que
	// quedó.
	if err := os.MkdirAll(aside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aside, "project.toml"), []byte("id = \"notas\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadValidCatalog(catDir); err != nil {
		t.Fatalf("el catálogo no carga con la carpeta oculta: %v", err)
	}
	if _, err := ProjectDelete(ctx, ProjectDeleteOptions{ID: "notas"}); !isCode(err, "project.not_found") {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Lstat(aside); !os.IsNotExist(err) {
		t.Error("debía borrar la carpeta oculta")
	}

	// Cortado antes del commit, y un workspace quitado a mano sin commit.
	if err := os.Remove(filepath.Join(catDir, "workspaces", "api-pagos.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(catDir, "workspaces", "pagos-local.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(catDir, "projects", "pagos"), filepath.Join(catDir, "projects", ".borrado-pagos")); err != nil {
		t.Fatal(err)
	}
	before = commits()
	if _, err := ProjectDelete(ctx, ProjectDeleteOptions{ID: "pagos"}); !isCode(err, "catalog.uncommitted") || commits() != before {
		t.Errorf("error = %v", err)
	}
}

// Si la limpieza falla o se cancela después del commit, el borrado queda
// registrado, el comando termina bien y dice lo que quedó.
func TestProjectDeleteCleanupFails(t *testing.T) {
	catDir := projectCatalog(t)
	aside := filepath.Join(catDir, "projects", ".borrado-notas")
	res, err := projectDeleteAt(context.Background(), catDir, ProjectDeleteOptions{ID: "notas"}, &failingCleanup{})
	if err != nil || !res.Deleted || res.Leftover != aside || !strings.Contains(res.Text(), "yoby project delete notas") {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(aside, "project.toml")); err != nil {
		t.Errorf("la carpeta oculta debía quedar: %v", err)
	}
	if strings.Contains(runGit(t, catDir, "ls-files"), "projects/notas") {
		t.Error("el borrado debía quedar registrado")
	}

	// Cancelado durante el commit: el commit termina y la limpieza no corre.
	marker := filepath.Join(t.TempDir(), "empezó")
	hook := filepath.Join(catDir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+marker+"'\nsleep 0.3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for range 300 {
			if _, err := os.Stat(marker); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	res, err = ProjectDelete(ctx, ProjectDeleteOptions{ID: "infra"})
	if err != nil || !res.Deleted || res.Leftover == "" {
		t.Fatalf("cancelado = %+v, %v", res, err)
	}
	if strings.Contains(runGit(t, catDir, "ls-files"), "projects/infra") {
		t.Error("el commit debía terminar")
	}
}
