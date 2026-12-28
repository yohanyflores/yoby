package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/local"
)

func strp(s string) *string { return &s }

func portWorkspace(catDir string, opts WorkspacePortOptions) (WorkspacePortResult, error) {
	opts.Workspace = "pagos-local"
	return workspacePortAt(context.Background(), catDir, opts, local.NewExecutor())
}

// Cambiar el puerto local de un workspace: solo su tabla, con un commit, y
// el resto de la ficha intacto; el proyecto aporta el nombre.
func TestWorkspacePort(t *testing.T) {
	catDir := projectCatalog(t)
	writeFixture(t, filepath.Join(catDir, "projects", "pagos", "ports.toml"), "[ports.5173]\nlabel = \"web\"\non_appear = \"open\"\n", 0o644)
	runGit(t, catDir, "add", "-A")
	runGit(t, catDir, "commit", "-qm", "receta")
	card := readWorkspaceCard(t, catDir, "pagos-local")

	res, err := portWorkspace(catDir, WorkspacePortOptions{Port: "5173", Local: strp("9000")})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.Port != 5173 || res.Config.Local != 9000 || res.Config.LocalFrom != "workspace" ||
		res.Config.Label != "web" || res.Config.LabelFrom != "project" || res.Config.OnAppear != "open" || !res.Config.InWorkspace {
		t.Fatalf("resultado = %+v", res)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card+"\n[ports.5173]\nlocal = 9000\n" {
		t.Errorf("ficha:\n%s", got)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:%s", "--name-only", "HEAD"); files != "feat(catalog): puerto 5173 de pagos-local\nworkspaces/pagos-local.toml" {
		t.Errorf("commit = %q", files)
	}
	if !strings.Contains(res.Text(), "Puerto local: 9000 (del workspace)") || !strings.Contains(res.Text(), "web (del proyecto)") {
		t.Errorf("texto = %q", res.Text())
	}

	// Lo mismo otra vez: sin commit.
	head := runGit(t, catDir, "rev-parse", "HEAD")
	if res, err := portWorkspace(catDir, WorkspacePortOptions{Port: "5173", Local: strp("9000")}); err != nil || res.Changed {
		t.Fatalf("repetido: %+v, %v", res, err)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head {
		t.Error("hizo un commit sin cambios")
	}

	// Nombre propio y quitar el puerto local.
	res, err = portWorkspace(catDir, WorkspacePortOptions{Port: "5173", Label: strp("front"), Local: strp("")})
	if err != nil || res.Config.Label != "front" || res.Config.LabelFrom != "workspace" || res.Config.Local != 0 {
		t.Fatalf("nombre: %+v, %v", res, err)
	}
	// --reset deja solo lo del proyecto.
	res, err = portWorkspace(catDir, WorkspacePortOptions{Port: "5173", Reset: true})
	if err != nil || res.Config.Label != "web" || res.Config.InWorkspace {
		t.Fatalf("reset: %+v, %v", res, err)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card {
		t.Errorf("ficha tras reset:\n%s", got)
	}

	// Sin nada que cambiar, define el puerto en el workspace, aunque nada
	// escuche; repetirlo no hace nada, y --reset lo quita.
	res, err = portWorkspace(catDir, WorkspacePortOptions{Port: "3000"})
	if err != nil || !res.Changed || !res.Config.Declared || !res.Config.InWorkspace {
		t.Fatalf("definir: %+v, %v", res, err)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card+"\n[ports.3000]\n" {
		t.Errorf("ficha tras definir:\n%s", got)
	}
	if res, err := portWorkspace(catDir, WorkspacePortOptions{Port: "3000"}); err != nil || res.Changed {
		t.Fatalf("definir otra vez: %+v, %v", res, err)
	}
	// Vaciar su único campo lo deja definido.
	if _, err := portWorkspace(catDir, WorkspacePortOptions{Port: "3000", Label: strp("x")}); err != nil {
		t.Fatal(err)
	}
	if res, err := portWorkspace(catDir, WorkspacePortOptions{Port: "3000", Label: strp("")}); err != nil || !res.Config.Declared {
		t.Fatalf("vaciar: %+v, %v", res, err)
	}
	if res, err := portWorkspace(catDir, WorkspacePortOptions{Port: "3000", Reset: true}); err != nil || res.Config.Declared {
		t.Fatalf("quitar: %+v, %v", res, err)
	}
	if got := readWorkspaceCard(t, catDir, "pagos-local"); got != card {
		t.Errorf("ficha tras quitar:\n%s", got)
	}
}

func TestWorkspacePortInvalid(t *testing.T) {
	catDir := projectCatalog(t)
	for _, c := range []struct {
		name string
		opts WorkspacePortOptions
		code string
	}{
		{"reset combinado", WorkspacePortOptions{Port: "5173", Reset: true, Label: strp("x")}, "cli.usage"},
		{"puerto", WorkspacePortOptions{Port: "70000", Label: strp("x")}, "forward.invalid_port"},
		{"local", WorkspacePortOptions{Port: "5173", Local: strp("0")}, "port.invalid"},
		{"al aparecer", WorkspacePortOptions{Port: "5173", OnAppear: strp("siempre")}, "port.invalid"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := portWorkspace(catDir, c.opts)
			requireCode(t, err, c.code, CategoryUsage)
		})
	}
	_, err := workspacePortAt(context.Background(), catDir, WorkspacePortOptions{Workspace: "nada", Port: "5173", Label: strp("x")}, local.NewExecutor())
	requireCode(t, err, "workspace.not_found", CategoryGeneral)
}

// La receta del proyecto: un archivo nuevo empieza con el ejemplo; guardarlo
// tal cual no crea nada, y uno inválido se rechaza.
func TestProjectEditPorts(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	var seen string
	opened := 0
	deps.edit = func(_ context.Context, file string) error {
		opened++
		data, _ := os.ReadFile(file)
		seen = string(data)
		return nil
	}
	res, err := portsEditAt(context.Background(), cat, "api", deps)
	if err != nil || res.Status != MiseEditUnchanged || !strings.Contains(seen, "[ports.5173]") {
		t.Fatalf("sin cambios: %+v, %v, %q", res, err, seen)
	}
	if _, err := os.Stat(filepath.Join(cat, "projects/api/ports.toml")); !os.IsNotExist(err) {
		t.Fatalf("creó el archivo: %v", err)
	}

	opened = 0
	deps.edit = editWith(&opened, "[ports.8000]\nlabel = \"api\"\n")
	res, err = portsEditAt(context.Background(), cat, "api", deps)
	if err != nil || res.Status != MiseEditSaved || res.Path != "projects/api/ports.toml" {
		t.Fatalf("guardar: %+v, %v", res, err)
	}
	if got := runGit(t, cat, "show", "--name-status", "--format=%s", "HEAD"); got != "feat(catalog): editar ports.toml de api\n\nA\tprojects/api/ports.toml" {
		t.Errorf("commit = %q", got)
	}

	opened = 0
	deps.edit = editWith(&opened, "[ports.8000]\non_appear = \"siempre\"\n")
	var problem string
	deps.again = func(_ context.Context, p string) bool { problem = p; return false }
	res, err = portsEditAt(context.Background(), cat, "api", deps)
	if err != nil || res.Status != MiseEditDiscarded || !strings.Contains(problem, "on_appear") {
		t.Fatalf("inválido: %+v, %v, %q", res, err, problem)
	}

	_, err = portsEditAt(context.Background(), cat, "nada", deps)
	requireCode(t, err, "project.not_found", CategoryGeneral)
}
