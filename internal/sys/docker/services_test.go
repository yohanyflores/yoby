package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// loggingDocker instala un `docker` con el cuerpo de shell body, que anota sus
// argumentos en $LOG, una llamada por línea.
func loggingDocker(t *testing.T, body string) (log func() []string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "log")
	script := "#!/bin/sh\nPATH=/usr/bin:/bin\necho \"$*\" >> \"$SCRIPT_LOG\"\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SCRIPT_LOG", path)
	return func() []string {
		data, _ := os.ReadFile(path)
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
}

func TestComposeConfig(t *testing.T) {
	dir := fakeDocker(t)
	t.Setenv("COMPOSE_FILE", "/otro.yaml")
	t.Setenv("FAKE_DOCKER_STDOUT", "{}")
	out, err := ComposeConfigJSON(context.Background(), []byte("services: {}"))
	if err != nil || string(out) != "{}" {
		t.Fatalf("ComposeConfigJSON = %q, %v", out, err)
	}
	args := fakeArgs(t, dir)
	i := slices.Index(args, "--project-directory")
	if i < 0 {
		t.Fatalf("argumentos = %q", args)
	}
	project := args[i+1]
	if want := ComposeConfigArgs("yoby-fragment", project, "--no-interpolate", "--format", "json"); !slices.Equal(args, want) {
		t.Errorf("argumentos = %q\n se esperaba %q", args, want)
	}
	if _, err := os.Stat(project); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("la carpeta temporal %s sigue: %v", project, err)
	}
	if env, _ := os.ReadFile(filepath.Join(dir, "env")); strings.Contains(string(env), "COMPOSE_") {
		t.Errorf("el entorno tiene variables COMPOSE_*:\n%s", env)
	}

	if err := ComposeConfigCheck(context.Background(), "yoby-1000-ws", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	args = fakeArgs(t, dir)
	if args[2] != "yoby-1000-ws" || args[len(args)-1] != "-q" || slices.Contains(args, "--no-interpolate") {
		t.Errorf("argumentos = %q", args)
	}
}

// El fragmento llega por la entrada, con una carpeta de proyecto vacía.
func TestComposeConfigStdinAndEmptyDir(t *testing.T) {
	log := loggingDocker(t, `ls -A "$5" | sed 's/^/adentro: /' >> "$SCRIPT_LOG"; cat`)
	out, err := ComposeConfigJSON(context.Background(), []byte("hola"))
	if err != nil || string(out) != "hola" || len(log()) != 1 {
		t.Errorf("salida = %q, %v; llamadas = %q", out, err, log())
	}
}

func TestComposeConfigErrors(t *testing.T) {
	loggingDocker(t, `[ "$2" = version ] && exit 0
echo 'validating -: services.pg Additional property x is not allowed' >&2; exit 15`)
	_, err := ComposeConfigJSON(context.Background(), nil)
	var ce *CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 15 || !strings.Contains(ce.Tail(1), "Additional property x") {
		t.Errorf("rechazo = %v", err)
	}
	loggingDocker(t, `echo "unknown shorthand flag: 'p' in -p" >&2; exit 125`)
	if _, err := ComposeConfigJSON(context.Background(), nil); !errors.Is(err, ErrComposeUnavailable) {
		t.Errorf("sin plugin = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := ComposeConfigJSON(context.Background(), nil); !errors.Is(err, ErrUnavailable) {
		t.Errorf("sin docker = %v", err)
	}
}

func TestServiceUp(t *testing.T) {
	dir := fakeDocker(t)
	opts := ServiceUpOptions{Project: "p", File: "/f.json", EnvFile: "/e", ProjectDir: "/d", Service: "postgres"}
	base := []string{"compose", "-p", "p", "-f", "/f.json", "--env-file", "/e", "--project-directory", "/d",
		"up", "-d", "--no-deps", "--pull", "never"}
	for recreate, flag := range map[bool]string{false: "--no-recreate", true: "--force-recreate"} {
		opts.Recreate = recreate
		if err := ServiceUp(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		got := fakeArgs(t, dir)
		if want := append(slices.Clone(base), flag, "postgres"); !slices.Equal(got, want) {
			t.Errorf("argumentos = %q\n se esperaba %q", got, want)
		}
		if slices.Contains(got, "--remove-orphans") {
			t.Error("--remove-orphans borraría el contenedor del workspace")
		}
	}
	if env, _ := os.ReadFile(filepath.Join(dir, "env")); !strings.Contains(string(env), "COMPOSE_IGNORE_ORPHANS") {
		t.Error("falta COMPOSE_IGNORE_ORPHANS")
	}
}

func TestProjectVolumes(t *testing.T) {
	log := loggingDocker(t, `case "$2" in
ls) case "$5" in label=*) printf 'p_redis\np_pg\n';; *) printf 'x-p_otro\np_pg\np_ajeno\n';; esac;;
inspect) echo '[{"Name":"p_redis","Labels":null},{"Name":"p_pg","Labels":{"yoby.service":"postgres"}}]';;
esac`)
	got, err := ProjectVolumes(context.Background(), "p")
	if err != nil || len(got) != 2 || got[0].Name != "p_pg" || got[0].Labels["yoby.service"] != "postgres" {
		t.Errorf("volúmenes = %+v, %v", got, err)
	}
	if want := []string{"volume ls -q --filter label=com.docker.compose.project=p", "volume ls -q --filter name=p_", "volume inspect -- p_redis p_pg p_ajeno"}; !slices.Equal(log(), want) {
		t.Errorf("llamadas = %q", log())
	}
	log = loggingDocker(t, "")
	if got, err := ProjectVolumes(context.Background(), "p"); err != nil || got != nil || len(log()) != 2 {
		t.Errorf("sin volúmenes = %+v, %v", got, err)
	}
}

func TestRemoveVolume(t *testing.T) {
	const body = `case "$2" in
ls) printf 'p_pg2\np_pg\n';;
inspect) echo '[{"Name":"p_pg","Labels":{"yoby.root":"a"}}]';;
esac`
	log := loggingDocker(t, body)
	if err := RemoveVolume(context.Background(), "p_pg", map[string]string{"yoby.root": "a"}); err != nil {
		t.Fatal(err)
	}
	if calls := log(); calls[len(calls)-1] != "volume rm -- p_pg" {
		t.Errorf("llamadas = %q", calls)
	}
	log = loggingDocker(t, body)
	if err := RemoveVolume(context.Background(), "p_pg", map[string]string{"yoby.root": "b"}); err == nil {
		t.Error("borró un volumen de otra raíz")
	}
	if err := RemoveVolume(context.Background(), "p_p", nil); err != nil {
		t.Errorf("uno que no está = %v", err)
	}
	if strings.Contains(strings.Join(log(), "\n"), "volume rm") {
		t.Errorf("llamadas = %q", log())
	}
}

func TestRemoveContainerAndVolumes(t *testing.T) {
	log := loggingDocker(t, "")
	if err := RemoveContainerAndVolumes(context.Background(), "abc"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"rm --force --volumes -- abc"}; !slices.Equal(log(), want) {
		t.Errorf("llamadas = %q", log())
	}
}

func TestExposedPorts(t *testing.T) {
	got := exposedPorts(map[string]struct{}{"5432/tcp": {}, "53/udp": {}, "80": {}, "x/tcp": {}, "0/tcp": {}})
	if !slices.Equal(got, []uint16{80, 5432}) {
		t.Errorf("puertos = %v", got)
	}
}

func TestLogs(t *testing.T) {
	log := loggingDocker(t, "echo uno; echo dos >&2")
	out, err := Logs(context.Background(), "abc", 20)
	if err != nil || !strings.Contains(out, "uno\n") || !strings.Contains(out, "dos\n") {
		t.Errorf("Logs = %q, %v", out, err)
	}
	if want := []string{"logs --tail 20 -- abc"}; !slices.Equal(log(), want) {
		t.Errorf("llamadas = %q", log())
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestFollowLogs(t *testing.T) {
	log := loggingDocker(t, "echo uno; echo dos >&2")
	var out strings.Builder
	if err := FollowLogs(context.Background(), "abc", 5, &out); err != nil || !strings.Contains(out.String(), "uno\n") {
		t.Errorf("FollowLogs = %q, %v", out.String(), err)
	}
	if want := []string{"logs --follow --tail 5 -- abc"}; !slices.Equal(log(), want) {
		t.Errorf("llamadas = %q", log())
	}

	// Quien la lee se fue: termina sin esperar otra línea.
	loggingDocker(t, "echo uno; exec sleep 30")
	gone := errors.New("se fue")
	start := time.Now()
	if err := FollowLogs(context.Background(), "abc", 5, failingWriter{gone}); !errors.Is(err, gone) {
		t.Errorf("salida cerrada = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := FollowLogs(ctx, "abc", 5, &out); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("cancelado = %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("tardó %v", time.Since(start))
	}
}

// Con el compose real y, si YOBY_MIN_COMPOSE nombra una carpeta de
// configuración de Docker con el plugin 2.24.0, también con el mínimo del
// ADR-0013. No necesita el daemon.
func TestIntegrationComposeConfig(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	const fragment = `services:
  postgres:
    image: postgres:17
    environment: {POSTGRES_PASSWORD: "${YOBY_PASSWORD}"}
    volumes: ["pg:/var/lib/postgresql/data"]
    configs: [{source: init, target: /init.sql}]
    x-yoby: {start: manual}
volumes: {pg: }
configs: {init: {content: "select '$$x' ${YOBY_PASSWORD};"}}
`
	check := func(t *testing.T) {
		out, err := ComposeConfigJSON(context.Background(), []byte(fragment))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"${YOBY_PASSWORD}"`, `select '$$x' ${YOBY_PASSWORD};`, `"source"`, `"postgres:17"`} {
			if !strings.Contains(string(out), want) {
				t.Errorf("falta %s en:\n%s", want, out)
			}
		}
		if err := ComposeConfigCheck(context.Background(), "p", out); err != nil {
			t.Errorf("la salida no vale como entrada: %v", err)
		}
		var ce *CommandError
		if _, err := ComposeConfigJSON(context.Background(), []byte("services: {a: {image: x, inventada: 1}}")); !errors.As(err, &ce) {
			t.Errorf("clave inventada = %v", err)
		}
		if err := ComposeConfigCheck(context.Background(), "p", []byte(`{"services":{"a":{"image":"x","healthcheck":{"test":"x","interval":"5 lunas"}}}}`)); !errors.As(err, &ce) {
			t.Errorf("intervalo inválido = %v", err)
		}
	}
	t.Run("instalado", check)
	t.Run("mínimo", func(t *testing.T) {
		dir := os.Getenv("YOBY_MIN_COMPOSE")
		if dir == "" {
			t.Skip("define YOBY_MIN_COMPOSE con una carpeta que tenga cli-plugins/docker-compose 2.24.0")
		}
		t.Setenv("DOCKER_CONFIG", dir)
		check(t)
	})
}
