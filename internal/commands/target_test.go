package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
)

// targetCatalog es un catálogo commiteado con laptop (esta máquina, con
// notas-local), vps-1 (api-pagos de acme e infra-ws de globex), vps-2 (solo
// globex) y acme-nuevo (sin workspaces). Devuelve el catálogo y local.toml.
func targetCatalog(t *testing.T) (catDir, localFile string) {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	if _, err := InitCatalog(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	catDir = filepath.Join(xdg, "yoby", "catalog")
	localFile = filepath.Join(xdg, "yoby", "local.toml")
	writeCommitted(t, catDir, map[string]string{
		"identities/cliente.toml":     "id = \"cliente\"\n",
		"targets/laptop.toml":         "id = \"laptop\"\n",
		"targets/vps-1.toml":          "# Servidor de pruebas\nid = \"vps-1\"\nssh = \"vps-1\" # alias\n",
		"targets/vps-2.toml":          "id = \"vps-2\"\nssh = \"vps-2\"\nroot = \"/srv/yoby\"\n",
		"targets/acme-nuevo.toml":     "id = \"acme-nuevo\"\nssh = \"acme-nuevo\"\n",
		"projects/pagos/project.toml": "id = \"pagos\"\nidentities = [\"cliente\"]\nlabels = [\"acme\", \"interno\"]\n",
		"projects/infra/project.toml": "id = \"infra\"\nidentities = [\"cliente\"]\nlabels = [\"globex\"]\n",
		"projects/notas/project.toml": "id = \"notas\"\nidentities = [\"cliente\"]\n",
		"workspaces/api-pagos.toml":   "id = \"api-pagos\"\nproject = \"pagos\"\ntarget = \"vps-1\"\nidentity = \"cliente\"\n",
		"workspaces/infra-ws.toml":    "id = \"infra-ws\"\nproject = \"infra\"\ntarget = \"vps-1\"\nidentity = \"cliente\"\n",
		"workspaces/infra-2.toml":     "id = \"infra-2\"\nproject = \"infra\"\ntarget = \"vps-2\"\nidentity = \"cliente\"\n",
		"workspaces/notas-local.toml": "id = \"notas-local\"\nproject = \"notas\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
	})
	if err := os.WriteFile(localFile, []byte("# Esta máquina\nthis_target = \"laptop\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return catDir, localFile
}

// writeCommitted escribe los archivos en el catálogo y los commitea.
func writeCommitted(t *testing.T, catDir string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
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
}

func TestTargetList(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	list := func(labels ...string) (TargetListResult, string) {
		t.Helper()
		res, err := targetListAt(catDir, localFile, TargetListOptions{Labels: labels})
		if err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return res, string(out)
	}

	res, out := list()
	const want = `{"targets":[` +
		`{"id":"acme-nuevo","ssh":"acme-nuevo","root":"~/.local/share/yoby","this_machine":false,"workspaces":[]},` +
		`{"id":"laptop","ssh":"","root":"~/.local/share/yoby","this_machine":true,"workspaces":["notas-local"]},` +
		`{"id":"vps-1","ssh":"vps-1","root":"~/.local/share/yoby","this_machine":false,"workspaces":["api-pagos","infra-ws"]},` +
		`{"id":"vps-2","ssh":"vps-2","root":"/srv/yoby","this_machine":false,"workspaces":["infra-2"]}]}`
	if out != want {
		t.Errorf("json =\n%s\nesperaba\n%s", out, want)
	}
	if !strings.Contains(res.Text(), "laptop (esta máquina)") {
		t.Errorf("el texto no marca esta máquina:\n%s", res.Text())
	}

	res, out = list("acme")
	if want := `{"targets":[{"id":"vps-1","ssh":"vps-1","root":"~/.local/share/yoby","this_machine":false,"workspaces":["api-pagos"]}]}`; out != want {
		t.Errorf("con acme, json =\n%s\nesperaba\n%s", out, want)
	}
	for _, secret := range []string{"infra", "vps-2", "acme-nuevo", "globex", "laptop", "notas", "interno"} {
		if strings.Contains(res.Text()+out, secret) {
			t.Errorf("con acme se nombra %q:\n%s\n%s", secret, res.Text(), out)
		}
	}

	res, _ = list("otra")
	if len(res.Targets) != 0 || !strings.Contains(res.Text(), "otra") {
		t.Errorf("sin resultados = %+v, %q", res.Targets, res.Text())
	}

	if _, err := targetListAt(catDir, localFile, TargetListOptions{Labels: []string{"Acme SA"}}); !IsCategory(err, CategoryGeneral) {
		t.Errorf("label inválida = %v, esperaba código 1", err)
	}
}

func TestTargetListEmptyAndHidden(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	if _, err := InitCatalog(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")
	res, err := targetListAt(catDir, localFile, TargetListOptions{})
	if err != nil || len(res.Targets) != 0 || res.Text() != "No hay targets en el catálogo." {
		t.Fatalf("catálogo vacío = %+v, %v", res, err)
	}
	if out, _ := json.Marshal(res); string(out) != `{"targets":[]}` {
		t.Errorf("json = %s", out)
	}

	// Un error del catálogo puede nombrar a otro cliente: con un filtro se oculta.
	writeCommitted(t, catDir, map[string]string{"projects/infra/project.toml": "id = \"infra\"\nlabels = [\"globex\", \"globex\"]\n"})
	_, err = targetListAt(catDir, localFile, TargetListOptions{Labels: []string{"acme"}})
	if !isCode(err, "catalog.invalid") || strings.Contains(err.Error(), "globex") || !strings.Contains(err.Error(), "yoby catalog validate") {
		t.Errorf("error con filtro = %v", err)
	}
}

// realApplier aplica los planes de verdad.
func realApplier() planApplier { return local.NewExecutor() }

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTargetEdit(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	ctx := context.Background()
	exec := realApplier()
	commits := func() string { return runGit(t, catDir, "rev-list", "--count", "HEAD") }
	vps1 := filepath.Join(catDir, "targets", "vps-1.toml")
	edit := func(opts TargetEditOptions) (TargetEditResult, error) {
		return targetEditAt(ctx, catDir, localFile, opts, exec)
	}

	res, err := edit(TargetEditOptions{ID: "vps-1", SetSSH: true, SSH: "vps-1-nuevo"})
	if err != nil || !res.Changed || res.SSH != "vps-1-nuevo" {
		t.Fatalf("editar el alias = %+v, %v", res, err)
	}
	if got, want := readFile(t, vps1), "# Servidor de pruebas\nid = \"vps-1\"\nssh = \"vps-1-nuevo\" # alias\n"; got != want {
		t.Errorf("vps-1.toml = %q, esperaba %q", got, want)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "targets/vps-1.toml" {
		t.Errorf("archivos del commit = %q", files)
	}

	// Sin cambios: ni commit ni escritura.
	before := commits()
	res, err = edit(TargetEditOptions{ID: "vps-1", SetSSH: true, SSH: "vps-1-nuevo"})
	if err != nil || res.Changed || !strings.Contains(res.Text(), "nada que cambiar") || commits() != before {
		t.Errorf("sin cambios = %+v, %v", res, err)
	}

	// Una edición cortada antes del commit se completa al repetirla.
	if err := os.WriteFile(vps1, []byte("id = \"vps-1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = edit(TargetEditOptions{ID: "vps-1", NoSSH: true})
	if err != nil || !res.Changed || commits() == before || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("edición cortada = %+v, %v; status %q", res, err, runGit(t, catDir, "status", "--porcelain"))
	}

	// La raíz de un target sin workspaces cambia; la anterior no se toca.
	res, err = edit(TargetEditOptions{ID: "acme-nuevo", SetRoot: true, Root: "/srv/yoby"})
	if err != nil || res.PreviousRoot != "~/.local/share/yoby" || !strings.Contains(res.Text(), "queda como estaba") {
		t.Errorf("raíz sin workspaces = %+v, %v", res, err)
	}
	if got := readFile(t, filepath.Join(catDir, "targets", "acme-nuevo.toml")); !strings.Contains(got, "root = \"/srv/yoby\"\n") {
		t.Errorf("acme-nuevo.toml = %q", got)
	}
}

func TestTargetEditThisMachine(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	ctx := context.Background()
	commits := runGit(t, catDir, "rev-list", "--count", "HEAD")
	edit := func(id string) (TargetEditResult, error) {
		return targetEditAt(ctx, catDir, localFile, TargetEditOptions{ID: id, ThisMachine: true}, realApplier())
	}

	// Otra máquina ya declarada: conflicto sin tocar nada.
	_, err := edit("vps-1")
	if !isCode(err, "target.this_machine_conflict") || !strings.Contains(err.Error(), "laptop") {
		t.Errorf("conflicto = %v", err)
	}

	// PC nueva: sin this_target, lo declara sin commit.
	if err := os.WriteFile(localFile, []byte("# comentario\nterminal = \"kitty\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := edit("vps-2")
	if err != nil || !res.Changed || !res.ThisMachine {
		t.Fatalf("declarar = %+v, %v", res, err)
	}
	if got, want := readFile(t, localFile), "this_target = \"vps-2\"\n\n# comentario\nterminal = \"kitty\"\n"; got != want {
		t.Errorf("local.toml = %q, esperaba %q", got, want)
	}

	// Un this_target huérfano se reemplaza.
	if err := os.WriteFile(localFile, []byte("this_target = \"vieja\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := edit("vps-2"); err != nil || readFile(t, localFile) != "this_target = \"vps-2\"\n" {
		t.Errorf("huérfano = %v, local.toml %q", err, readFile(t, localFile))
	}

	// Repetirlo no cambia nada.
	if res, err := edit("vps-2"); err != nil || res.Changed {
		t.Errorf("repetir = %+v, %v", res, err)
	}
	if got := runGit(t, catDir, "rev-list", "--count", "HEAD"); got != commits {
		t.Errorf("--this-machine no debía commitear: %s commits, antes %s", got, commits)
	}
}

func TestTargetEditRejected(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	writeCommitted(t, catDir, map[string]string{"targets/raro.toml": "id = \"raro\"\nroot = \"\"\"\n/srv/raro\"\"\"\n"})
	head, localBefore := runGit(t, catDir, "rev-parse", "HEAD"), readFile(t, localFile)
	for name, c := range map[string]struct {
		opts     TargetEditOptions
		category ErrorCategory
		code     string
	}{
		"nada que editar":           {TargetEditOptions{ID: "vps-1"}, CategoryUsage, "cli.usage"},
		"ssh y no-ssh":              {TargetEditOptions{ID: "vps-1", SetSSH: true, SSH: "x", NoSSH: true}, CategoryUsage, "cli.usage"},
		"no existe":                 {TargetEditOptions{ID: "nada", NoSSH: true}, CategoryGeneral, "target.not_found"},
		"id inválido":               {TargetEditOptions{ID: "../vps-1", NoSSH: true}, CategoryGeneral, "target.not_found"},
		"alias vacío":               {TargetEditOptions{ID: "vps-1", SetSSH: true}, CategoryGeneral, "target.invalid"},
		"alias con espacios":        {TargetEditOptions{ID: "vps-1", SetSSH: true, SSH: "a b"}, CategoryGeneral, "target.invalid"},
		"raíz relativa":             {TargetEditOptions{ID: "acme-nuevo", SetRoot: true, Root: "yoby"}, CategoryGeneral, "target.invalid"},
		"raíz con workspaces":       {TargetEditOptions{ID: "vps-1", SetRoot: true, Root: "/srv/yoby"}, CategoryGeneral, "target.in_use"},
		"misma raíz con workspaces": {TargetEditOptions{ID: "vps-1", SetRoot: true, Root: "~/.local/share/yoby", NoSSH: true}, CategoryGeneral, "target.in_use"},
		"forma que no sabe editar":  {TargetEditOptions{ID: "raro", SetRoot: true, Root: "/srv/otra"}, CategoryGeneral, "target.edit_unsupported"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := targetEditAt(context.Background(), catDir, localFile, c.opts, realApplier())
			if !isCode(err, c.code) || !IsCategory(err, c.category) {
				t.Fatalf("error = %v", err)
			}
			if c.code == "target.in_use" {
				e, _ := AsError(err)
				if d, ok := e.Details.(map[string][]string); !ok || strings.Join(d["workspaces"], ",") != "api-pagos,infra-ws" || !strings.Contains(err.Error(), "api-pagos") {
					t.Errorf("detalles = %#v, %v", e.Details, err)
				}
			}
			if c.code == "target.edit_unsupported" && !strings.Contains(err.Error(), "raro.toml") {
				t.Errorf("debía indicar el archivo: %v", err)
			}
		})
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" || readFile(t, localFile) != localBefore {
		t.Error("un rechazo no debía cambiar nada")
	}
}

// failCommits hace fallar los commits del catálogo con un hook.
func failCommits(t *testing.T, catDir string) {
	t.Helper()
	hook := filepath.Join(catDir, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(hook) })
}

func TestTargetDelete(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	ctx := context.Background()
	del := func(id string) (TargetDeleteResult, error) {
		return targetDeleteAt(ctx, catDir, localFile, TargetDeleteOptions{ID: id}, realApplier())
	}

	// Sin workspaces: se borra con un commit y el resultado dice lo que queda.
	res, err := del("acme-nuevo")
	if err != nil || !res.Deleted || res.ThisMachineCleared {
		t.Fatalf("borrar = %+v, %v", res, err)
	}
	if res.Remains != (TargetRemains{Root: "~/.local/share/yoby", Binaries: "~/.cache/yoby/bin/"}) || !strings.Contains(res.Text(), "~/.local/share/yoby") {
		t.Errorf("lo que queda = %+v\n%s", res.Remains, res.Text())
	}
	if _, err := os.Stat(filepath.Join(catDir, "targets", "acme-nuevo.toml")); !os.IsNotExist(err) {
		t.Errorf("la ficha sigue: %v", err)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "targets/acme-nuevo.toml" {
		t.Errorf("archivos del commit = %q", files)
	}
	if _, err := del("acme-nuevo"); !isCode(err, "target.not_found") {
		t.Errorf("repetir después del commit = %v", err)
	}

	// En uso: nombra sus workspaces y no cambia nada.
	head := runGit(t, catDir, "rev-parse", "HEAD")
	_, err = del("vps-1")
	e, _ := AsError(err)
	if !isCode(err, "target.in_use") || !strings.Contains(err.Error(), "api-pagos") {
		t.Fatalf("en uso = %v", err)
	}
	if d, ok := e.Details.(map[string][]string); !ok || strings.Join(d["workspaces"], ",") != "api-pagos,infra-ws" {
		t.Errorf("detalles = %#v", e.Details)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head {
		t.Error("en uso no debía commitear")
	}
}

func TestTargetDeleteThisMachine(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	writeCommitted(t, catDir, map[string]string{"workspaces/notas-local.toml": "id = \"notas-local\"\nproject = \"notas\"\ntarget = \"vps-2\"\nidentity = \"cliente\"\n"})
	if err := os.WriteFile(localFile, []byte("# Esta máquina\nthis_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\"~/.ssh/c\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := targetDeleteAt(context.Background(), catDir, localFile, TargetDeleteOptions{ID: "laptop"}, realApplier())
	if err != nil || !res.ThisMachineCleared || !strings.Contains(res.Text(), "local.toml ya no lo declara") {
		t.Fatalf("borrar esta máquina = %+v, %v", res, err)
	}
	if got, want := readFile(t, localFile), "# Esta máquina\n\n[identities.cliente]\nkeys = [\"~/.ssh/c\"]\n"; got != want {
		t.Errorf("local.toml = %q, esperaba %q", got, want)
	}
}

func TestTargetDeleteCommitFails(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	writeCommitted(t, catDir, map[string]string{"workspaces/notas-local.toml": "id = \"notas-local\"\nproject = \"notas\"\ntarget = \"vps-2\"\nidentity = \"cliente\"\n"})
	localBefore := readFile(t, localFile)
	failCommits(t, catDir)
	_, err := targetDeleteAt(context.Background(), catDir, localFile, TargetDeleteOptions{ID: "laptop"}, realApplier())
	if !isCode(err, "catalog.write_failed") {
		t.Fatalf("error = %v", err)
	}
	if readFile(t, localFile) != localBefore || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("quedó a medias: local.toml %q, status %q", readFile(t, localFile), runGit(t, catDir, "status", "--porcelain"))
	}
}

func TestTargetDeleteCut(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	writeCommitted(t, catDir, map[string]string{"workspaces/infra-2.toml": "id = \"infra-2\"\nproject = \"infra\"\ntarget = \"vps-1\"\nidentity = \"cliente\"\n"})
	// Un borrado cortado después de quitar la ficha y antes del commit.
	if err := os.Remove(filepath.Join(catDir, "targets", "vps-2.toml")); err != nil {
		t.Fatal(err)
	}

	res, err := targetDeleteAt(context.Background(), catDir, localFile, TargetDeleteOptions{ID: "vps-2"}, realApplier())
	if err != nil || res.Remains.Root != "/srv/yoby" {
		t.Fatalf("repetir el borrado cortado = %+v, %v", res, err)
	}
	if runGit(t, catDir, "status", "--porcelain") != "" || runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD") != "targets/vps-2.toml" {
		t.Errorf("el borrado no quedó registrado: %q", runGit(t, catDir, "status", "--porcelain"))
	}
}

func TestTargetDeleteRejected(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	for name, c := range map[string]struct{ id, code string }{
		"no existe":   {"nada", "target.not_found"},
		"id inválido": {"../vps-1", "target.not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := targetDeleteAt(context.Background(), catDir, localFile, TargetDeleteOptions{ID: c.id}, realApplier()); !isCode(err, c.code) {
				t.Errorf("error = %v", err)
			}
		})
	}

	// Con el catálogo inválido, código 3 sin tocar nada.
	writeCommitted(t, catDir, map[string]string{"workspaces/roto.toml": "id = \"roto\"\nproject = \"nada\"\ntarget = \"acme-nuevo\"\nidentity = \"cliente\"\n"})
	if _, err := targetDeleteAt(context.Background(), catDir, localFile, TargetDeleteOptions{ID: "acme-nuevo"}, realApplier()); !IsCategory(err, CategoryCatalogInvalid) {
		t.Errorf("catálogo inválido = %v", err)
	}
	if _, err := os.Stat(filepath.Join(catDir, "targets", "acme-nuevo.toml")); err != nil {
		t.Errorf("la ficha debía seguir: %v", err)
	}
}

func TestTargetDeleteUncommitted(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	ctx := context.Background()
	localBefore := readFile(t, localFile)

	pc := filepath.Join(catDir, "targets", "pc.toml")
	if err := os.WriteFile(pc, []byte("id = \"pc\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := targetDeleteAt(ctx, catDir, localFile, TargetDeleteOptions{ID: "pc"}, realApplier()); !isCode(err, "catalog.uncommitted") || !strings.Contains(err.Error(), "targets/pc.toml") {
		t.Errorf("ficha sin registrar = %v", err)
	}
	if _, err := os.Stat(pc); err != nil {
		t.Errorf("la ficha debía seguir: %v", err)
	}
	if err := os.Remove(pc); err != nil {
		t.Fatal(err)
	}

	// infra-2 pasa de vps-2 a vps-1 sin commit: el commit dejaría a infra-2
	// apuntando a vps-2.
	if err := os.WriteFile(filepath.Join(catDir, "workspaces", "infra-2.toml"), []byte("id = \"infra-2\"\nproject = \"infra\"\ntarget = \"vps-1\"\nidentity = \"cliente\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	head := runGit(t, catDir, "rev-parse", "HEAD")
	if _, err := targetDeleteAt(ctx, catDir, localFile, TargetDeleteOptions{ID: "vps-2"}, realApplier()); !isCode(err, "catalog.uncommitted") || !strings.Contains(err.Error(), "workspaces/") {
		t.Errorf("referencia cambiada sin commit = %v", err)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || readFile(t, localFile) != localBefore {
		t.Error("un rechazo no debía cambiar nada")
	}
}

// checkPort es un puerto del target con las cuatro comprobaciones a elección.
type checkPort struct {
	targetPort
	docker, compose, git error
	closed               *bool
}

func (p checkPort) DockerCheck(context.Context) error        { return p.docker }
func (p checkPort) DockerCheckCompose(context.Context) error { return p.compose }
func (p checkPort) GitCheck(context.Context) error           { return p.git }
func (p checkPort) Close() error {
	if p.closed != nil {
		*p.closed = true
	}
	return nil
}

func TestTargetCheck(t *testing.T) {
	catDir, localFile := targetCatalog(t)
	writeCommitted(t, catDir, map[string]string{"targets/desktop.toml": "id = \"desktop\"\n"})
	cutErr := NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target vps-1: se cortó")
	statuses := func(r TargetCheckResult) string {
		var s []string
		for _, c := range r.Checks {
			s = append(s, c.Name+"="+c.Status)
		}
		return strings.Join(s, " ")
	}
	for name, c := range map[string]struct {
		id         string
		connectErr error
		port       checkPort
		code       string
		want       string
		noConnect  bool
	}{
		"listo":                  {id: "vps-1", want: "conexión=ok docker=ok compose=ok git=ok"},
		"no existe":              {id: "nada", code: "target.not_found", noConnect: true},
		"otra máquina sin alias": {id: "desktop", code: "target.unreachable", noConnect: true},
		"apagado": {id: "vps-1", connectErr: NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target vps-1"),
			code: "target.ssh_failed", want: "conexión=failed docker=skipped compose=skipped git=skipped"},
		"sin compose": {id: "laptop", port: checkPort{compose: fmt.Errorf("%w: falta", local.ErrDockerComposeUnavailable)},
			code: "docker.compose_unavailable", want: "conexión=ok docker=ok compose=failed git=ok"},
		"docker no responde": {id: "vps-1", port: checkPort{docker: fmt.Errorf("%w: no responde", local.ErrDockerUnavailable)},
			code: "docker.unavailable", want: "conexión=ok docker=failed compose=skipped git=ok"},
		"sin git": {id: "vps-1", port: checkPort{git: fmt.Errorf("%w: no está en el PATH", local.ErrGitUnavailable)},
			code: "git.unavailable", want: "conexión=ok docker=ok compose=ok git=failed"},
		"corte después de docker": {id: "vps-1", port: checkPort{docker: fmt.Errorf("%w: no responde", local.ErrDockerUnavailable), git: cutErr},
			code: "target.ssh_failed", want: "conexión=failed docker=failed compose=skipped git=skipped"},
		"corte en compose": {id: "vps-1", port: checkPort{compose: cutErr},
			code: "target.ssh_failed", want: "conexión=failed docker=ok compose=skipped git=skipped"},
	} {
		t.Run(name, func(t *testing.T) {
			connected, closed := false, false
			deps := defaultLifecycleDeps()
			deps.connect = func(ctx context.Context, r target.Resolved, _ localTarget) (targetPort, target.Resolved, error) {
				connected = true
				if connectTimeout(ctx) != listConnectTimeout {
					t.Errorf("plazo de conexión = %v", connectTimeout(ctx))
				}
				if c.connectErr != nil {
					return nil, r, c.connectErr
				}
				p := c.port
				p.closed = &closed
				return p, r, nil
			}
			res, err := targetCheckAt(context.Background(), catDir, localFile, TargetCheckOptions{ID: c.id}, deps)
			if c.noConnect && connected {
				t.Error("no debía conectarse")
			}
			if connected && c.connectErr == nil && !closed {
				t.Error("no cerró la conexión")
			}
			if c.code == "" {
				if err != nil || statuses(res) != c.want || !strings.Contains(res.Text(), "git       pasó") {
					t.Fatalf("resultado = %s, %v\n%s", statuses(res), err, res.Text())
				}
				return
			}
			if !isCode(err, c.code) {
				t.Fatalf("error = %v", err)
			}
			if c.want == "" {
				return
			}
			e, _ := AsError(err)
			details, ok := e.Details.(TargetCheckResult)
			if !ok || statuses(details) != c.want || statuses(res) != c.want {
				t.Fatalf("detalles = %#v; resultado = %s", e.Details, statuses(res))
			}
			for _, ch := range details.Checks {
				if !strings.Contains(err.Error(), ch.Name) {
					t.Errorf("el mensaje no resume %s:\n%s", ch.Name, err)
				}
			}
		})
	}
}

// En la salida legible, el error resume las cuatro comprobaciones, con el
// mensaje de la que falló.
func TestTargetCheckSummary(t *testing.T) {
	res := TargetCheckResult{ID: "laptop", Checks: []TargetCheckItem{
		{Name: TargetCheckConnection, Status: TargetCheckOK},
		{Name: TargetCheckDocker, Status: TargetCheckOK},
		{Name: TargetCheckCompose, Status: TargetCheckFailed, Code: "docker.compose_unavailable", Message: "el plugin de compose de Docker no está disponible"},
		{Name: TargetCheckGit, Status: TargetCheckOK},
	}}
	const want = "El target laptop no tiene todo lo que yoby necesita:\n" +
		"  conexión  pasó\n  docker    pasó\n  compose   falló: el plugin de compose de Docker no está disponible\n  git       pasó"
	if err := targetCheckError(res); err == nil || err.Error() != want {
		t.Errorf("mensaje =\n%v\nesperaba\n%s", err, want)
	}
}
