package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/local"
)

// «Cambiar cuándo arranca un servicio, sin editor».
func TestProjectService(t *testing.T) {
	const rel = "projects/api/services.yaml"
	const fragment = "services:\n  # la de siempre\n  postgres:\n    image: postgres:17\n  app:\n    image: app\n    depends_on: [postgres]\n"
	dir, _ := miseEditFixture(t, map[string]string{rel: fragment})
	run := func(service, start string) (ProjectServiceResult, error) {
		return projectServiceAt(context.Background(), dir, ProjectServiceOptions{Project: "api", Service: service, Start: start}, local.NewExecutor())
	}
	read := func() string {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	res, err := run("postgres", ServiceStartsManual)
	want := strings.Replace(fragment, "postgres:17\n", "postgres:17\n    x-yoby: {start: manual}\n", 1)
	if err != nil || !res.Changed || read() != want {
		t.Fatalf("a pedido = %+v, %v\n%s", res, err, read())
	}
	// app arranca con el workspace y lo necesita: se enciende igual.
	if text := res.Text(); !strings.Contains(text, "a pedido") || !strings.Contains(text, "app arranca con el workspace y depende de postgres") {
		t.Errorf("texto = %q", text)
	}
	if got := runGit(t, dir, "show", "--name-status", "--format=%s", "HEAD"); got != "feat(catalog): postgres de api arranca a pedido\n\nM\t"+rel {
		t.Errorf("commit = %q", got)
	}
	head := runGit(t, dir, "rev-parse", "HEAD")
	if res, err = run("postgres", ServiceStartsManual); err != nil || res.Changed || runGit(t, dir, "rev-parse", "HEAD") != head {
		t.Errorf("repetido = %+v, %v", res, err)
	}
	if res, err = run("postgres", ServiceStartsAuto); err != nil || !res.Changed || len(res.NeededBy) != 0 || read() != strings.Replace(want, "manual", "auto", 1) {
		t.Errorf("con el workspace = %+v, %v\n%s", res, err, read())
	}

	before := read()
	for _, tc := range []struct {
		project, service, start, code string
		category                      ErrorCategory
	}{
		{"api", "postgres", "nunca", "cli.usage", CategoryUsage},
		{"api", "otro", ServiceStartsManual, "service.not_found", CategoryGeneral},
		{"nada", "postgres", ServiceStartsManual, "project.not_found", CategoryGeneral},
	} {
		_, err := projectServiceAt(context.Background(), dir, ProjectServiceOptions{Project: tc.project, Service: tc.service, Start: tc.start}, local.NewExecutor())
		requireCode(t, err, tc.code, tc.category)
	}
	if read() != before {
		t.Errorf("un error cambió el archivo:\n%s", read())
	}
}

// Un servicio escrito en una línea no se reescribe: dice cómo cambiarlo.
func TestProjectServiceUnsupported(t *testing.T) {
	const rel = "projects/api/services.yaml"
	const fragment = "services:\n  postgres: {image: postgres:17}\n"
	dir, _ := miseEditFixture(t, map[string]string{rel: fragment})
	_, err := projectServiceAt(context.Background(), dir, ProjectServiceOptions{Project: "api", Service: "postgres", Start: ServiceStartsManual}, local.NewExecutor())
	requireCode(t, err, "services.edit_unsupported", CategoryGeneral)
	if !strings.Contains(err.Error(), "yoby project edit-services api") {
		t.Errorf("error = %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, rel)); string(data) != fragment {
		t.Errorf("cambió: %q", data)
	}
}
