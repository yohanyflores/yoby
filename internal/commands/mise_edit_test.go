package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// editWith es un editor falso que escribe, en cada vuelta, el contenido
// siguiente de contents; anota cuántas veces se abrió.
func editWith(opened *int, contents ...string) func(context.Context, string) error {
	return func(_ context.Context, file string) error {
		*opened++
		if *opened > len(contents) {
			return fmt.Errorf("el editor se abrió %d veces", *opened)
		}
		return os.WriteFile(file, []byte(contents[*opened-1]), 0o600)
	}
}

func miseEditFixture(t *testing.T, files map[string]string) (string, miseEditDeps) {
	t.Helper()
	fx := newLockFixture(t, files)
	return fx.catalogDir, miseEditDeps{
		applier: local.NewExecutor(),
		again:   func(context.Context, string) bool { t.Fatal("preguntó sin un error"); return false },
	}
}

func TestMiseEditAddTool(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7\"\n"})
	var opened int
	next := "[tools]\njq = \"1.7\"\nyq = \"4\"\n"
	deps.edit = editWith(&opened, next)
	res, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if err != nil {
		t.Fatalf("miseEditAt: %v", err)
	}
	if res.Status != MiseEditSaved || !res.ToolsChanged || res.Path != "projects/api/mise.toml" || res.Project != "api" {
		t.Fatalf("resultado = %+v", res)
	}
	if !strings.Contains(res.Text(), "yoby project lock api") {
		t.Errorf("texto = %q", res.Text())
	}
	if got := runGit(t, cat, "show", "--name-status", "--format=%s", "HEAD"); got != "feat(catalog): editar mise.toml de api\n\nM\tprojects/api/mise.toml" {
		t.Errorf("commit = %q", got)
	}
	if data, _ := os.ReadFile(filepath.Join(cat, "projects/api/mise.toml")); string(data) != next {
		t.Errorf("archivo = %q", data)
	}
}

// Cambiar solo una versión no cambia las herramientas declaradas.
func TestMiseEditSameTools(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"profile/config.toml": "[tools]\nfd = \"10\"\n"})
	var opened int
	deps.edit = editWith(&opened, "[tools]\nfd = \"10.2.0\"\n")
	res, err := miseEditAt(context.Background(), cat, "", false, deps)
	if err != nil {
		t.Fatalf("miseEditAt: %v", err)
	}
	if res.Status != MiseEditSaved || res.ToolsChanged || res.Project != "" || res.Path != "profile/config.toml" {
		t.Fatalf("resultado = %+v", res)
	}
	if got := runGit(t, cat, "log", "-1", "--format=%s"); got != "feat(catalog): editar la configuración de mise del perfil" {
		t.Errorf("commit = %q", got)
	}
}

// Un proyecto sin mise.toml empieza con una copia vacía y lo crea.
func TestMiseEditNewFile(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	var opened int
	deps.edit = func(ctx context.Context, file string) error {
		if data, _ := os.ReadFile(file); len(data) != 0 || filepath.Base(file) != "mise.toml" {
			t.Errorf("copia = %s %q", file, data)
		}
		return editWith(&opened, "[tools]\njq = \"1.7\"\n")(ctx, file)
	}
	res, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if err != nil || res.Status != MiseEditSaved || !res.ToolsChanged {
		t.Fatalf("resultado = %+v, %v", res, err)
	}
	if got := runGit(t, cat, "show", "--name-status", "--format=", "HEAD"); got != "A\tprojects/api/mise.toml" {
		t.Errorf("commit = %q", got)
	}
}

func TestMiseEditUnchanged(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"profile/config.toml": "[tools]\nfd = \"10\"\n"})
	head := runGit(t, cat, "rev-parse", "HEAD")
	var opened int
	deps.edit = editWith(&opened, "[tools]\nfd = \"10\"\n")
	res, err := miseEditAt(context.Background(), cat, "", false, deps)
	if err != nil || res.Status != MiseEditUnchanged {
		t.Fatalf("resultado = %+v, %v", res, err)
	}
	if !strings.Contains(res.Text(), "sin cambios") {
		t.Errorf("texto = %q", res.Text())
	}
	if runGit(t, cat, "rev-parse", "HEAD") != head {
		t.Error("hubo un commit")
	}
}

// Un archivo inválido no se guarda: descartar deja el catálogo igual, y
// volver al editor sigue con lo escrito.
func TestMiseEditInvalid(t *testing.T) {
	t.Run("descartar", func(t *testing.T) {
		orig := "[tools]\njq = \"1.7\"\n"
		cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": orig})
		head := runGit(t, cat, "rev-parse", "HEAD")
		var opened int
		var problem string
		deps.edit = editWith(&opened, "[tools\n")
		deps.again = func(_ context.Context, p string) bool { problem = p; return false }
		res, err := miseEditAt(context.Background(), cat, "api", true, deps)
		if err != nil || res.Status != MiseEditDiscarded {
			t.Fatalf("resultado = %+v, %v", res, err)
		}
		if !strings.Contains(problem, "projects/api/mise.toml") {
			t.Errorf("problema = %q", problem)
		}
		if runGit(t, cat, "rev-parse", "HEAD") != head {
			t.Error("hubo un commit")
		}
		if data, _ := os.ReadFile(filepath.Join(cat, "projects/api/mise.toml")); string(data) != orig {
			t.Errorf("archivo = %q", data)
		}
	})
	t.Run("volver al editor", func(t *testing.T) {
		cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7\"\n"})
		var opened, asked int
		var second string
		deps.edit = func(ctx context.Context, file string) error {
			if opened == 1 {
				data, _ := os.ReadFile(file)
				second = string(data)
			}
			return editWith(&opened, "[tools\n", "[tools]\nyq = \"4\"\n")(ctx, file)
		}
		deps.again = func(context.Context, string) bool { asked++; return true }
		res, err := miseEditAt(context.Background(), cat, "api", true, deps)
		if err != nil || res.Status != MiseEditSaved || asked != 1 || opened != 2 {
			t.Fatalf("resultado = %+v, %v, preguntas %d, vueltas %d", res, err, asked, opened)
		}
		if second != "[tools\n" {
			t.Errorf("la segunda vuelta no empezó con lo escrito: %q", second)
		}
	})
	t.Run("no se combina con la importación", func(t *testing.T) {
		cat := projectCatalog(t)
		writeCatalogFile(t, cat, "projects/pagos/mise-imports.toml", pagosImport("[tools]\nnode = \"22\"\n\n[tasks.test]\nrun = [\"t\"]\n"))
		runGit(t, cat, "add", ".")
		runGit(t, cat, "commit", "-m", "importación")
		var opened int
		var problem string
		deps := miseEditDeps{applier: local.NewExecutor(), edit: editWith(&opened, "tasks = 1\n")}
		deps.again = func(_ context.Context, p string) bool { problem = p; return false }
		res, err := miseEditAt(context.Background(), cat, "pagos", true, deps)
		if err != nil || res.Status != MiseEditDiscarded || problem == "" {
			t.Fatalf("resultado = %+v, %v, problema %q", res, err, problem)
		}
	})
}

func TestMiseEditUncommitted(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7\"\n"})
	if err := os.WriteFile(filepath.Join(cat, "projects/api/mise.toml"), []byte("[tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var opened int
	deps.edit = editWith(&opened)
	_, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if code := errorCode(err); code != "catalog.uncommitted" || opened != 0 {
		t.Fatalf("error = %v (%s), editor abierto %d", err, code, opened)
	}
}

func TestMiseEditEditorMissing(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	deps.edit = func(context.Context, string) error { return fmt.Errorf("%w: micro", local.ErrEditorMissing) }
	_, err := miseEditAt(context.Background(), cat, "", false, deps)
	if code := errorCode(err); code != "mise.editor_missing" || !strings.Contains(err.Error(), "micro") {
		t.Fatalf("error = %v (%s)", err, code)
	}
}

// Si el archivo cambió en el catálogo mientras se editaba, no se pisa.
func TestMiseEditConflict(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7\"\n"})
	var opened int
	deps.edit = editWith(&opened, "[tools]\nyq = \"4\"\n")
	deps.beforeSave = func() {
		if err := os.WriteFile(filepath.Join(cat, "projects/api/mise.toml"), []byte("[tools]\nfd = \"1\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if code := errorCode(err); code != "mise.edit_conflict" {
		t.Fatalf("error = %v (%s)", err, code)
	}
	if data, _ := os.ReadFile(filepath.Join(cat, "projects/api/mise.toml")); string(data) != "[tools]\nfd = \"1\"\n" {
		t.Errorf("archivo = %q", data)
	}
}

func TestMiseEditProjectNotFound(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	_, err := miseEditAt(context.Background(), cat, "nada", true, deps)
	if code := errorCode(err); code != "project.not_found" {
		t.Fatalf("error = %v (%s)", err, code)
	}
}

func errorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestAskEditAgain(t *testing.T) {
	for in, want := range map[string]bool{"e": true, "\n": true, "xd": false, "zz\r": true, "": false} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(in))
		w.Close()
		var out strings.Builder
		if got := askEditAgain(context.Background(), r, &out, "projects/api/mise.toml: línea 1"); got != want {
			t.Errorf("%q: %v", in, got)
		}
		r.Close()
		if !strings.Contains(out.String(), "projects/api/mise.toml: línea 1") || !strings.Contains(out.String(), "d: descartar") {
			t.Errorf("%q: salida %q", in, out.String())
		}
	}
}

// Un mise.toml que es un enlace no se edita: ni descartar ni guardar
// escriben en el archivo al que apunta.
func TestMiseEditSymlink(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"projects/api/shared.toml": "[tools]\njq = \"1.7\"\n"})
	shared := filepath.Join(cat, "projects/api/shared.toml")
	if err := os.Symlink(shared, filepath.Join(cat, "projects/api/mise.toml")); err != nil {
		t.Fatal(err)
	}
	runGit(t, cat, "add", ".")
	runGit(t, cat, "commit", "-q", "-m", "enlace")
	var opened int
	deps.edit = editWith(&opened, "[tools\n")
	_, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if code := errorCode(err); code != "mise.edit_unsupported" || opened != 0 {
		t.Fatalf("error = %v (%s), editor abierto %d", err, code, opened)
	}
	if data, _ := os.ReadFile(shared); string(data) != "[tools]\njq = \"1.7\"\n" {
		t.Errorf("shared.toml = %q", data)
	}
}

// La validación no sigue los enlaces de su copia: un enlace absoluto del
// catálogo apunta al catálogo real, y escribir encima lo cambiaría.
func TestMiseEditValidationDoesNotFollowLinks(t *testing.T) {
	cat, _ := miseEditFixture(t, map[string]string{"projects/api/shared.toml": "[tools]\njq = \"1.7\"\n"})
	shared := filepath.Join(cat, "projects/api/shared.toml")
	if err := os.Symlink(shared, filepath.Join(cat, "projects/api/mise.toml")); err != nil {
		t.Fatal(err)
	}
	if err := validateCatalogEdit(cat, "projects/api/mise.toml", []byte("[tools\n"), func(catalog.Catalog) error { return nil }); err == nil {
		t.Fatal("validó un archivo inválido")
	}
	if data, _ := os.ReadFile(shared); string(data) != "[tools]\njq = \"1.7\"\n" {
		t.Errorf("shared.toml = %q", data)
	}
}

// Lo preparado en el índice cuenta como pendiente, aunque el árbol coincida
// con HEAD, y queda intacto.
func TestMiseEditStagedChange(t *testing.T) {
	orig := "[tools]\njq = \"1.7\"\n"
	cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": orig})
	file := filepath.Join(cat, "projects/api/mise.toml")
	if err := os.WriteFile(file, []byte("[tools]\nfd = \"1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, cat, "add", "projects/api/mise.toml")
	if err := os.WriteFile(file, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	var opened int
	deps.edit = editWith(&opened)
	_, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if code := errorCode(err); code != "catalog.uncommitted" || opened != 0 {
		t.Fatalf("error = %v (%s), editor abierto %d", err, code, opened)
	}
	if staged := runGit(t, cat, "show", ":projects/api/mise.toml"); staged != "[tools]\nfd = \"1\"" {
		t.Errorf("índice = %q", staged)
	}
}

// Un archivo a medio editar, inválido, es catalog.uncommitted, no
// catalog.invalid: en un proyecto y en el perfil.
func TestMiseEditUncommittedInvalid(t *testing.T) {
	for _, c := range []struct{ project, rel string }{{"api", "projects/api/mise.toml"}, {"", "profile/config.toml"}} {
		cat, deps := miseEditFixture(t, map[string]string{c.rel: "[tools]\n"})
		if err := os.WriteFile(filepath.Join(cat, c.rel), []byte("[tools\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var opened int
		deps.edit = editWith(&opened)
		_, err := miseEditAt(context.Background(), cat, c.project, c.project != "", deps)
		if code := errorCode(err); code != "catalog.uncommitted" || opened != 0 {
			t.Fatalf("%s: error = %v (%s)", c.rel, err, code)
		}
	}
}

// Un archivo vacío que se borra mientras se edita es un conflicto: no se
// recrea.
func TestMiseEditDeletedWhileEditing(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"profile/config.toml": ""})
	file := filepath.Join(cat, "profile/config.toml")
	var opened int
	deps.edit = editWith(&opened, "[tools]\nfd = \"1\"\n")
	deps.beforeSave = func() {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	_, err := miseEditAt(context.Background(), cat, "", false, deps)
	if code := errorCode(err); code != "mise.edit_conflict" {
		t.Fatalf("error = %v (%s)", err, code)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("el archivo se recreó: %v", err)
	}
}

// Una carpeta enlazada del camino tampoco se edita: guardar escribiría
// fuera del catálogo, y git no registra archivos debajo de un enlace.
func TestMiseEditLinkedDirectory(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	outside := t.TempDir()
	orig := "[tools]\njq = \"1.7\"\n"
	if err := os.MkdirAll(filepath.Join(outside, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"project.toml": "identities = [\"cliente\"]\n", "mise.toml": orig} {
		if err := os.WriteFile(filepath.Join(outside, "api", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(cat, "projects")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(cat, "projects")); err != nil {
		t.Fatal(err)
	}
	runGit(t, cat, "add", "-A")
	runGit(t, cat, "commit", "-q", "-m", "projects enlazado")
	var opened int
	deps.edit = editWith(&opened, "[tools]\nyq = \"4\"\n")
	_, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if code := errorCode(err); code != "mise.edit_unsupported" || opened != 0 || !strings.Contains(err.Error(), "projects") {
		t.Fatalf("error = %v (%s), editor abierto %d", err, code, opened)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "api", "mise.toml")); string(data) != orig {
		t.Fatalf("el archivo de destino cambió: %q", data)
	}
}

// Si una carpeta del camino pasa a ser un enlace mientras se edita, no se
// guarda.
func TestMiseEditLinkedWhileEditing(t *testing.T) {
	cat, deps := miseEditFixture(t, map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7\"\n"})
	outside := t.TempDir()
	var opened int
	deps.edit = editWith(&opened, "[tools]\nyq = \"4\"\n")
	deps.beforeSave = func() {
		dir := filepath.Join(cat, "projects", "api")
		if err := os.Rename(dir, filepath.Join(outside, "api")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "api"), dir); err != nil {
			t.Fatal(err)
		}
	}
	_, err := miseEditAt(context.Background(), cat, "api", true, deps)
	if code := errorCode(err); code != "mise.edit_unsupported" {
		t.Fatalf("error = %v (%s)", err, code)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "api", "mise.toml")); string(data) != "[tools]\njq = \"1.7\"\n" {
		t.Fatalf("el archivo cambió: %q", data)
	}
}
