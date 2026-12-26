package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

func readWorkspaceCard(t *testing.T, catDir, ws string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(catDir, "workspaces", ws+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func editWorkspace(catDir string, opts WorkspaceEditOptions) (WorkspaceEditResult, error) {
	return workspaceEditAt(context.Background(), catDir, opts, local.NewExecutor())
}

func workspaceIconIn(t *testing.T, catDir, ws string) string {
	t.Helper()
	cat, err := loadValidCatalog(catDir)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := catalog.ParseID(ws)
	w := cat.Workspaces()[id]
	return w.Icon(cat.Projects()[w.Project()]).String()
}

func TestWorkspaceEdit(t *testing.T) {
	catDir := projectCatalog(t)
	// Un comentario y el orden se conservan.
	card := "# en el servidor\nid = \"pagos-local\"\nproject = \"pagos\"\ntarget = \"vps\" # el de siempre\nidentity = \"cliente\"\n"
	writeFixture(t, filepath.Join(catDir, "workspaces", "pagos-local.toml"), card, 0o644)
	runGit(t, catDir, "commit", "-qam", "comentarios")

	// Cambiar el ícono: un commit con solo ese archivo.
	res, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:remoto"})
	if err != nil || !res.Changed || res.Icon != "rings:remoto" || !res.Declared {
		t.Fatalf("--icon: %+v, %v", res, err)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card+"icon = \"rings:remoto\"\n" {
		t.Errorf("ficha:\n%s", got)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "workspaces/pagos-local.toml" || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("commit = %q, pendiente = %q", files, runGit(t, catDir, "status", "--porcelain"))
	}
	if !strings.Contains(res.Text(), "rings:remoto") {
		t.Errorf("texto = %q", res.Text())
	}

	// Sin cambios: código 0, sin commit.
	head := runGit(t, catDir, "rev-parse", "HEAD")
	if res, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:remoto"}); err != nil || res.Changed {
		t.Fatalf("sin cambios: %+v, %v", res, err)
	} else if !strings.Contains(res.Text(), "nada que cambiar") {
		t.Errorf("texto = %q", res.Text())
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head {
		t.Error("no debía haber commit")
	}

	// Elegir el de por defecto lo quita, y vuelve a seguir al proyecto.
	res, err = editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "shapes:pagos-local"})
	if err != nil || !res.Changed || res.Declared || res.Icon != "shapes:pagos-local" {
		t.Fatalf("el de por defecto: %+v, %v", res, err)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card {
		t.Errorf("ficha:\n%s", got)
	}

	// --no-icon también.
	if _, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "api-pagos", SetIcon: true, Icon: "cats:x"}); err != nil {
		t.Fatal(err)
	}
	res, err = editWorkspace(catDir, WorkspaceEditOptions{ID: "api-pagos", NoIcon: true})
	if err != nil || !res.Changed || res.Declared {
		t.Fatalf("--no-icon: %+v, %v", res, err)
	}
	if strings.Contains(readWorkspaceCard(t, catDir, "api-pagos"), "icon") || workspaceIconIn(t, catDir, "api-pagos") != "shapes:api-pagos" {
		t.Errorf("ficha:\n%s", readWorkspaceCard(t, catDir, "api-pagos"))
	}
	if runGit(t, catDir, "status", "--porcelain") != "" {
		t.Error("quedó algo sin commitear")
	}
}

// Una edición que se cortó entre escribir y commitear se recupera repitiéndola.
func TestWorkspaceEditInterruptedBeforeCommit(t *testing.T) {
	catDir := projectCatalog(t)
	file := filepath.Join(catDir, "workspaces", "pagos-local.toml")
	writeFixture(t, file, readWorkspaceCard(t, catDir, "pagos-local")+"icon = \"rings:remoto\"\n", 0o644)
	opts := WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:remoto"}
	if res, err := editWorkspace(catDir, opts); err != nil || !res.Changed {
		t.Fatalf("debía registrarlo: %+v, %v", res, err)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "workspaces/pagos-local.toml" || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("commit = %q", files)
	}
	if res, err := editWorkspace(catDir, opts); err != nil || res.Changed {
		t.Errorf("la segunda vez no hay nada que cambiar: %+v, %v", res, err)
	}
}

func TestWorkspaceEditRefusals(t *testing.T) {
	catDir := projectCatalog(t)
	multiline := "id = \"api-pagos\"\nproject = \"pagos\"\ntarget = \"vps\"\nidentity = \"cliente\"\nicon = \"\"\"\nrings:remoto\"\"\"\n"
	writeFixture(t, filepath.Join(catDir, "workspaces", "api-pagos.toml"), multiline, 0o644)
	runGit(t, catDir, "commit", "-qam", "en varias líneas")
	head := runGit(t, catDir, "rev-parse", "HEAD")
	before := readWorkspaceCard(t, catDir, "pagos-local")

	for name, c := range map[string]struct {
		opts     WorkspaceEditOptions
		code     string
		category ErrorCategory
		want     string
	}{
		"nada que editar":            {WorkspaceEditOptions{ID: "pagos-local"}, "cli.usage", CategoryUsage, "--icon o --no-icon"},
		"las dos":                    {WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:x", NoIcon: true}, "cli.usage", CategoryUsage, "--no-icon"},
		"no existe":                  {WorkspaceEditOptions{ID: "nada", SetIcon: true, Icon: "rings:x"}, "workspace.not_found", CategoryGeneral, "nada"},
		"id inválido":                {WorkspaceEditOptions{ID: "Mi WS", SetIcon: true, Icon: "rings:x"}, "workspace.not_found", CategoryGeneral, "Mi WS"},
		"estilo no admitido":         {WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "acuarela:x"}, "workspace.invalid_icon", CategoryGeneral, "shapes, "},
		"--icon vacío":               {WorkspaceEditOptions{ID: "pagos-local", SetIcon: true}, "workspace.invalid_icon", CategoryGeneral, "<estilo>:<semilla>"},
		"en varias líneas":           {WorkspaceEditOptions{ID: "api-pagos", SetIcon: true, Icon: "rings:x"}, "workspace.edit_unsupported", CategoryGeneral, "api-pagos.toml"},
		"en varias líneas, el mismo": {WorkspaceEditOptions{ID: "api-pagos", SetIcon: true, Icon: "rings:remoto"}, "workspace.edit_unsupported", CategoryGeneral, "api-pagos.toml"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := editWorkspace(catDir, c.opts)
			requireCode(t, err, c.code, c.category)
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, esperaba %q", err, c.want)
			}
		})
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" ||
		readWorkspaceCard(t, catDir, "pagos-local") != before || readWorkspaceCard(t, catDir, "api-pagos") != multiline {
		t.Error("un rechazo no debía cambiar nada")
	}
}

// Otro comando de este host con la ficha tomada: workspace.busy, sin escribirla.
func TestWorkspaceEditBusy(t *testing.T) {
	catDir := projectCatalog(t)
	head := runGit(t, catDir, "rev-parse", "HEAD")
	before := readWorkspaceCard(t, catDir, "pagos-local")
	id, _ := catalog.ParseID("pagos-local")
	unlock, err := acquireWorkspaceCardLock(id, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	_, err = editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:x"})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if readWorkspaceCard(t, catDir, "pagos-local") != before || runGit(t, catDir, "rev-parse", "HEAD") != head {
		t.Error("la ficha no debía cambiar")
	}
	// Otro workspace no comparte el candado.
	if _, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "api-pagos", SetIcon: true, Icon: "rings:x"}); err != nil {
		t.Errorf("otro workspace: %v", err)
	}
	unlock()
	if res, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:x"}); err != nil || !res.Changed {
		t.Errorf("después de soltarlo: %+v, %v", res, err)
	}
}

// Pedir el ícono que la ficha ya declara no la reescribe, aunque esté con
// otro formato: ni bytes nuevos ni commit.
func TestWorkspaceEditSameIconKeepsBytes(t *testing.T) {
	catDir := projectCatalog(t)
	card := "id = \"pagos-local\"\nproject = \"pagos\"\ntarget = \"vps\"\nidentity = \"cliente\"\nicon='rings:remoto'   # mi icono\n"
	writeFixture(t, filepath.Join(catDir, "workspaces", "pagos-local.toml"), card, 0o644)
	runGit(t, catDir, "commit", "-qam", "a mano")
	head := runGit(t, catDir, "rev-parse", "HEAD")
	res, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:remoto"})
	if err != nil || res.Changed || !res.Declared {
		t.Fatalf("%+v, %v", res, err)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card || runGit(t, catDir, "rev-parse", "HEAD") != head {
		t.Errorf("cambió la ficha:\n%s", got)
	}
}

// El candado de la ficha no depende de XDG_RUNTIME_DIR: una sesión sin esa
// variable ve el que tomó otra con ella.
func TestWorkspaceCardLockIgnoresRuntimeDir(t *testing.T) {
	// La base de producción, antes de que setupIsolatedEnv la cambie: la
	// misma con y sin XDG_RUNTIME_DIR.
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	with := workspaceCardLockBase()
	t.Setenv("XDG_RUNTIME_DIR", "")
	if without := workspaceCardLockBase(); with != without {
		t.Fatalf("la base del candado cambia con XDG_RUNTIME_DIR: %q y %q", with, without)
	}

	catDir := projectCatalog(t)
	id, _ := catalog.ParseID("pagos-local")
	unlock, err := acquireWorkspaceCardLock(id, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	t.Setenv("XDG_RUNTIME_DIR", "")
	_, err = editWorkspace(catDir, WorkspaceEditOptions{ID: "pagos-local", SetIcon: true, Icon: "rings:x"})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
}

// Una declaración en varias líneas igual a lo pedido, sin commitear (una
// edición a mano): se rechaza igual, sin commit.
func TestWorkspaceEditMultilineSamePending(t *testing.T) {
	catDir := projectCatalog(t)
	head := runGit(t, catDir, "rev-parse", "HEAD")
	multiline := "id = \"api-pagos\"\nproject = \"pagos\"\ntarget = \"vps\"\nidentity = \"cliente\"\nicon = \"\"\"\nrings:remoto\"\"\"\n"
	writeFixture(t, filepath.Join(catDir, "workspaces", "api-pagos.toml"), multiline, 0o644)
	_, err := editWorkspace(catDir, WorkspaceEditOptions{ID: "api-pagos", SetIcon: true, Icon: "rings:remoto"})
	requireCode(t, err, "workspace.edit_unsupported", CategoryGeneral)
	if runGit(t, catDir, "rev-parse", "HEAD") != head || readWorkspaceCard(t, catDir, "api-pagos") != multiline {
		t.Error("no debía commitear ni cambiar la ficha")
	}
}
