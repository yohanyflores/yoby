package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/yohanyflores/yoby/internal/sys/local"
)

// fakeCompose hace lo que usa yoby de `docker compose config`: las formas
// cortas pasan a las largas, y una dependencia que falta es un error.
type fakeCompose struct {
	configErr error
	checkErr  error
	configs   int
	checked   []string
}

func (f *fakeCompose) ComposeConfig(_ context.Context, fragment []byte) ([]byte, error) {
	f.configs++
	if f.configErr != nil {
		return nil, f.configErr
	}
	return fakeComposeConfig(fragment)
}

func (f *fakeCompose) ComposeCheck(_ context.Context, _ string, file []byte) error {
	f.checked = append(f.checked, string(file))
	return f.checkErr
}

func composeRejects(output string) error {
	return &local.CommandError{Op: "docker compose config", ExitCode: 1, Output: output, Err: errors.New("exit status 1")}
}

func fakeComposeConfig(fragment []byte) ([]byte, error) {
	var file map[string]any
	if err := yaml.Unmarshal(fragment, &file); err != nil {
		return nil, composeRejects(err.Error())
	}
	services, _ := file["services"].(map[string]any)
	for name, v := range services {
		svc, _ := v.(map[string]any)
		if list, ok := svc["depends_on"].([]any); ok {
			long := map[string]any{}
			for _, d := range list {
				long[d.(string)] = map[string]any{"condition": "service_started"}
			}
			svc["depends_on"] = long
		}
		deps, _ := svc["depends_on"].(map[string]any)
		for d := range deps {
			if _, ok := services[d]; !ok {
				return nil, composeRejects(`service "` + name + `" depends on undefined service "` + d + `": invalid compose project`)
			}
		}
		for _, key := range []string{"volumes", "ports"} {
			list, _ := svc[key].([]any)
			for i, item := range list {
				text, ok := item.(string)
				if !ok {
					continue
				}
				parts := strings.Split(text, ":")
				if key == "volumes" {
					list[i] = map[string]any{"type": "volume", "source": parts[0], "target": parts[1], "volume": map[string]any{}}
					continue
				}
				n, _ := strconv.Atoi(parts[len(parts)-1])
				list[i] = map[string]any{"target": n, "protocol": "tcp"}
			}
		}
	}
	return json.Marshal(file)
}

const postgresFragment = `services:
  postgres:
    image: postgres:17
    environment:
      POSTGRES_PASSWORD: ${YOBY_PASSWORD}
    volumes: ["pg:/var/lib/postgresql/data"]
volumes:
  pg: {}
`

// "Declarar servicios": agregar una base.
func TestProjectEditServices(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	compose := &fakeCompose{}
	var seen string
	deps.edit = func(_ context.Context, file string) error {
		data, _ := os.ReadFile(file)
		seen = string(data)
		if filepath.Base(file) != "services.yaml" {
			t.Errorf("el editor abre %s", file)
		}
		return nil
	}
	res, err := servicesEditAt(context.Background(), cat, "api", compose, deps)
	if err != nil || res.Status != MiseEditUnchanged || !strings.Contains(seen, "${YOBY_PASSWORD}") || !strings.Contains(seen, "start: manual") {
		t.Fatalf("sin cambios: %+v, %v, %q", res, err, seen)
	}
	if _, err := os.Stat(filepath.Join(cat, "projects/api/services.yaml")); !os.IsNotExist(err) {
		t.Fatalf("creó el archivo: %v", err)
	}

	opened := 0
	deps.edit = editWith(&opened, postgresFragment)
	res, err = servicesEditAt(context.Background(), cat, "api", compose, deps)
	if err != nil || res.Status != MiseEditSaved || res.Path != "projects/api/services.yaml" || len(res.Warnings) != 0 {
		t.Fatalf("guardar: %+v, %v", res, err)
	}
	if got := runGit(t, cat, "show", "--name-status", "--format=%s", "HEAD"); got != "feat(catalog): editar services.yaml de api\n\nA\tprojects/api/services.yaml" {
		t.Errorf("commit = %q", got)
	}
	// El archivo que se comprueba entero lleva una contraseña ficticia.
	if len(compose.checked) != 1 || !strings.Contains(compose.checked[0], serviceSecretStandIn.Password) {
		t.Errorf("comprobado = %q", compose.checked)
	}

	opened = 0
	deps.edit = editWith(&opened, strings.Replace(postgresFragment, "    image:", "    container_name: pg\n    ports: [\"5432:5432\"]\n    image:", 1))
	res, err = servicesEditAt(context.Background(), cat, "api", compose, deps)
	if err != nil || res.Status != MiseEditSaved || len(res.Warnings) != 1 {
		t.Fatalf("con claves quitadas: %+v, %v", res, err)
	}
	for _, want := range []string{"postgres", "container_name", "ports"} {
		if !strings.Contains(res.Text(), want) {
			t.Errorf("al aviso le falta %q: %q", want, res.Text())
		}
	}

	_, err = servicesEditAt(context.Background(), cat, "nada", compose, deps)
	requireCode(t, err, "project.not_found", CategoryGeneral)
}

// "Lo que un servicio no admite" y "Fragmento inválido" al editar: falla con
// su código, y el catálogo no cambia.
func TestProjectEditServicesRejected(t *testing.T) {
	cases := []struct {
		name, content string
		compose       *fakeCompose
		code          string
		want          []string
	}{
		{"carpeta montada", "services:\n  postgres:\n    image: postgres:17\n    volumes: [\"./init:/docker-entrypoint-initdb.d\"]\n",
			&fakeCompose{}, "services.unsupported", []string{"postgres", "./init", "configs", "content"}},
		{"build", "services:\n  postgres:\n    build: .\n", &fakeCompose{}, "services.unsupported", []string{"postgres", "build"}},
		{"dependencia que no existe", "services:\n  postgres:\n    image: postgres:17\n    depends_on: [cache]\n",
			&fakeCompose{}, "services.invalid", []string{"postgres", "cache"}},
		{"YAML inválido", "services: [\n", &fakeCompose{}, "services.invalid", []string{"services.yaml", "YAML"}},
		{"el resultado no vale", postgresFragment, &fakeCompose{checkErr: composeRejects("services.postgres.healthcheck.interval: bad\x1b[31m")},
			"services.invalid", []string{"healthcheck.interval", `\x1b[31m`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cat, deps := miseEditFixture(t, nil)
			opened, problem := 0, ""
			deps.edit = editWith(&opened, c.content)
			deps.again = func(_ context.Context, p string) bool { problem = p; return false }
			head := runGit(t, cat, "rev-parse", "HEAD")
			_, err := servicesEditAt(context.Background(), cat, "api", c.compose, deps)
			got := requireCode(t, err, c.code, CategoryGeneral)
			for _, want := range c.want {
				if !strings.Contains(got.Message, want) {
					t.Errorf("al error le falta %q: %q", want, got.Message)
				}
			}
			if problem != got.Message || opened != 1 {
				t.Errorf("pregunta = %q, abierto %d veces", problem, opened)
			}
			if strings.Contains(got.Message, "\x1b") {
				t.Errorf("con controles: %q", got.Message)
			}
			if after := runGit(t, cat, "rev-parse", "HEAD"); after != head {
				t.Error("hubo un commit")
			}
			if _, err := os.Stat(filepath.Join(cat, "projects/api/services.yaml")); !os.IsNotExist(err) {
				t.Errorf("escribió el archivo: %v", err)
			}
		})
	}
}

// Sin Docker en el host se guarda con un aviso; las claves se comprueban
// igual.
func TestProjectEditServicesWithoutDocker(t *testing.T) {
	for name, missing := range map[string]error{"sin docker": local.ErrDockerUnavailable, "sin compose": local.ErrDockerComposeUnavailable} {
		t.Run(name, func(t *testing.T) {
			cat, deps := miseEditFixture(t, nil)
			opened := 0
			deps.edit = editWith(&opened, strings.Replace(postgresFragment, "    image:", "    restart: always\n    image:", 1))
			res, err := servicesEditAt(context.Background(), cat, "api", &fakeCompose{configErr: missing}, deps)
			if err != nil || res.Status != MiseEditSaved || len(res.Warnings) != 2 {
				t.Fatalf("%+v, %v", res, err)
			}
			if text := res.Text(); !strings.Contains(text, "sin validarlo") || !strings.Contains(text, "restart") {
				t.Errorf("texto = %q", text)
			}

			opened = 0
			deps.edit = editWith(&opened, "services:\n  postgres:\n    build: .\n")
			deps.again = func(context.Context, string) bool { return false }
			_, err = servicesEditAt(context.Background(), cat, "api", &fakeCompose{configErr: missing}, deps)
			requireCode(t, err, "services.unsupported", CategoryGeneral)
		})
	}
}

// "Declarar túneles": agregar uno, y una declaración inválida.
func TestProjectEditTunnels(t *testing.T) {
	cat, deps := miseEditFixture(t, nil)
	opened := 0
	deps.edit = editWith(&opened, "[tunnels.pedidos]\nvia = \"deploy@bastion\"\nto = \"db.interna:5432\"\nport = 15432\n")
	res, err := tunnelsEditAt(context.Background(), cat, "api", deps)
	if err != nil || res.Status != MiseEditSaved || res.Path != "projects/api/tunnels.toml" {
		t.Fatalf("guardar: %+v, %v", res, err)
	}
	if got := runGit(t, cat, "show", "--name-status", "--format=%s", "HEAD"); got != "feat(catalog): editar tunnels.toml de api\n\nA\tprojects/api/tunnels.toml" {
		t.Errorf("commit = %q", got)
	}

	var problem string
	opened = 0
	deps.edit = editWith(&opened, "[tunnels.pedidos]\nvia = \"deploy@bastion\"\ncommand = [\"sh\"]\nport = 15432\n")
	deps.again = func(_ context.Context, p string) bool { problem = p; return false }
	res, err = tunnelsEditAt(context.Background(), cat, "api", deps)
	if err != nil || res.Status != MiseEditDiscarded || !strings.Contains(problem, "projects/api/tunnels.toml") || !strings.Contains(problem, "pedidos") {
		t.Fatalf("inválido: %+v, %v, %q", res, err, problem)
	}
}
