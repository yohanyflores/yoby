package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		`{"id":"facturas","labels":["acme"],"icon":"rings:fact","identities":[],"repositories":[],"workspaces":[]},` +
		`{"id":"infra","labels":["globex"],"icon":"shapes:infra","identities":["cliente"],"repositories":[],"workspaces":[]},` +
		`{"id":"notas","labels":[],"icon":"shapes:notas","identities":[],"repositories":[],"workspaces":[]},` +
		`{"id":"pagos","labels":["acme","interno"],"icon":"shapes:pagos","identities":["cliente"],` +
		`"repositories":[{"name":"api","url":"git@h:o/api.git"},{"name":"sdk","url":"git@h:o/sdk.git"}],"workspaces":["api-pagos","pagos-local"]}]}`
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
			if c.code == "project.edit_unsupported" && !strings.Contains(err.Error(), filepath.Join(catDir, "projects", "infra", "project.toml")) {
				t.Errorf("debía indicar el archivo: %v", err)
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

	if err := os.WriteFile(localFile, []byte("this_target = \"pc-globex\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("local.toml", "config.local_invalid", CategoryGeneral, "pc-globex", workspaces)

	if err := os.WriteFile(filepath.Join(catDir, "projects", "infra", "project.toml"), []byte("id = \"infra\"\nlabels = [\"globex\", \"globex\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("project list", "catalog.invalid", CategoryCatalogInvalid, "globex", projects)
	check("workspace list", "catalog.invalid", CategoryCatalogInvalid, "globex", workspaces)
}
