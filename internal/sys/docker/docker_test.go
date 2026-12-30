package docker

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCheckAvailableMissingDockerBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	err := CheckAvailable(context.Background())
	if err == nil {
		t.Fatal("esperaba error cuando docker no está en el PATH")
	}
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("esperaba ErrUnavailable, obtuvo: %v", err)
	}
}

func TestParseInspectOutput(t *testing.T) {
	raw := `[
		{
			"Id": "abc123",
			"Image": "sha256:derived",
			"Mounts": [
				{"Type": "bind", "Source": "/r/ws/repositories", "Destination": "/workspace/repositories", "RW": true},
				{"Type": "bind", "Source": "/r/ws/lanes", "Destination": "/workspace/lanes", "RW": false},
				{"Type": "volume", "Source": "/var/lib/docker/volumes/v/_data", "Destination": "/data", "RW": true}
			],
			"State": {"Status": "running", "Running": true},
			"Config": {"Image": "localhost/yoby/experience:dev", "Labels": {"yoby.workspace": "api-fix", "yoby.image": "sha256:base", "yoby.config": "deadbeef"}},
			"HostConfig": {"RestartPolicy": {"Name": "no"}}
		},
		{
			"Id": "def456",
			"Image": "sha256:exp",
			"State": {"Status": "running", "Running": true, "Health": {"Status": "starting", "FailingStreak": 0}},
			"Config": {"Image": "localhost/yoby/experience:dev", "Labels": {"com.docker.compose.project": "yoby-1000-api-fix"}},
			"HostConfig": {"RestartPolicy": {"Name": "no"}}
		}
	]`
	got, err := parseInspectOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseInspectOutput falló: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, esperaba 2", len(got))
	}
	c := got[0]
	if c.ID != "abc123" || c.ImageID != "sha256:derived" || !c.Running || c.Status != "running" || c.RestartPolicy != "no" {
		t.Fatalf("ContainerInfo inesperado: %+v", c)
	}
	if c.Labels["yoby.image"] != "sha256:base" || c.Labels["yoby.config"] != "deadbeef" {
		t.Fatalf("etiquetas inesperadas: %+v", c.Labels)
	}
	if c.Health != "" {
		t.Errorf("sin healthcheck, Health = %q, esperaba vacío", c.Health)
	}
	wantMounts := []ContainerMount{
		{Type: "bind", Source: "/r/ws/repositories", Destination: "/workspace/repositories", RW: true},
		{Type: "bind", Source: "/r/ws/lanes", Destination: "/workspace/lanes", RW: false},
		{Type: "volume", Source: "/var/lib/docker/volumes/v/_data", Destination: "/data", RW: true},
	}
	if !slices.Equal(c.Mounts, wantMounts) {
		t.Errorf("Mounts = %+v, esperaba %+v", c.Mounts, wantMounts)
	}
	h := got[1]
	if h.Health != "starting" {
		t.Errorf("con healthcheck: Health=%q", h.Health)
	}
}

// TestParseInspectNetworks lee la IP de cada red, como la da `docker
// inspect` para un contenedor de compose (tarea 1.2 de puertos).
func TestParseInspectNetworks(t *testing.T) {
	raw := `[
		{"Id": "una", "NetworkSettings": {"Networks": {"yoby-1000-api_default": {"IPAddress": "172.23.0.2", "GlobalIPv6Address": ""}}}},
		{"Id": "varias", "NetworkSettings": {"Networks": {
			"yoby-1000-api_default": {"IPAddress": "172.23.0.2"},
			"otra": {"IPAddress": "10.9.0.4"},
			"solo6": {"IPAddress": "", "GlobalIPv6Address": "fd00::2"}}}},
		{"Id": "detenido", "NetworkSettings": {"Networks": {"yoby-1000-api_default": {"IPAddress": "", "GlobalIPv6Address": ""}}}},
		{"Id": "sin-redes", "NetworkSettings": {"Networks": {}}}
	]`
	got, err := parseInspectOutput([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{
		{"yoby-1000-api_default": "172.23.0.2"},
		{"yoby-1000-api_default": "172.23.0.2", "otra": "10.9.0.4", "solo6": "fd00::2"},
		nil,
		nil,
	}
	for i, c := range got {
		if !maps.Equal(c.Networks, want[i]) {
			t.Errorf("%s: Networks = %v, esperaba %v", c.ID, c.Networks, want[i])
		}
	}
}

// fakeDocker instala un `docker` falso como único binario del PATH. Guarda sus
// argumentos (uno por línea) en <dir>/args y su entorno en <dir>/env, escribe
// FAKE_DOCKER_STDOUT y FAKE_DOCKER_STDERR, y sale con FAKE_DOCKER_EXIT.
func fakeDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// Con FAKE_INFO_EXIT definido, `docker info` responde aparte (sale con ese
	// código y FAKE_INFO_STDERR, o se queda esperando con FAKE_INFO_HANG=1) y no
	// pisa los argumentos anotados del comando anterior: así se prueba la
	// consulta al daemon después de un fallo. Con FAKE_PS_STDOUT definido, `ps`
	// lo escribe y termina bien, para probar el `inspect` posterior.
	script := `#!/bin/sh
if [ "$1" = info ] && [ -n "$FAKE_INFO_EXIT" ]; then
  echo info >> "$FAKE_DOCKER_DIR/probes"
  [ "$FAKE_INFO_HANG" = 1 ] && exec /bin/sleep 5
  [ -n "$FAKE_INFO_STDERR" ] && printf '%s' "$FAKE_INFO_STDERR" >&2
  exit "$FAKE_INFO_EXIT"
fi
if [ "$1" = ps ] && [ -n "$FAKE_PS_STDOUT" ]; then
  printf '%s' "$FAKE_PS_STDOUT"
  exit 0
fi
printf '%s\n' "$@" > "$FAKE_DOCKER_DIR/args"
export -p > "$FAKE_DOCKER_DIR/env"
[ -n "$FAKE_DOCKER_STDOUT" ] && printf '%s' "$FAKE_DOCKER_STDOUT"
[ -n "$FAKE_DOCKER_STDERR" ] && printf '%s' "$FAKE_DOCKER_STDERR" >&2
[ -n "$FAKE_DOCKER_HANG" ] && exec /bin/sleep 5
exit "${FAKE_DOCKER_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_DOCKER_DIR", dir)
	return dir
}

func fakeArgs(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatalf("el docker falso no se ejecutó: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestComposeUpArgs(t *testing.T) {
	opts := ComposeUpOptions{
		Project:    "yoby-1000-api-fix",
		File:       "/r/ws/api-fix/.yoby/compose.json",
		EnvFile:    "/r/ws/api-fix/.yoby/compose.env",
		ProjectDir: "/r/ws/api-fix/.yoby",
	}
	base := []string{"compose", "-p", "yoby-1000-api-fix", "-f", "/r/ws/api-fix/.yoby/compose.json",
		"--env-file", "/r/ws/api-fix/.yoby/compose.env", "--project-directory", "/r/ws/api-fix/.yoby",
		"up", "-d", "--wait"}
	if got, want := ComposeUpArgs(opts), append(slices.Clone(base), "--no-recreate"); !slices.Equal(got, want) {
		t.Errorf("sin Recreate:\n got  %q\n want %q", got, want)
	}
	opts.Recreate = true
	if got, want := ComposeUpArgs(opts), append(slices.Clone(base), "--force-recreate"); !slices.Equal(got, want) {
		t.Errorf("con Recreate:\n got  %q\n want %q", got, want)
	}
	// Los servicios van en otro archivo: para compose son huérfanos, y quitarlos
	// borraría la base del usuario (ADR-0049).
	for _, args := range [][]string{ComposeUpArgs(opts), ServiceUpArgs(ServiceUpOptions{Project: "p", File: "f", Service: "postgres"})} {
		if slices.Contains(args, "--remove-orphans") {
			t.Errorf("quita los servicios: %q", args)
		}
	}
}

func TestComposeUpWithoutComposeEnv(t *testing.T) {
	dir := fakeDocker(t)
	t.Setenv("COMPOSE_PROFILES", "db")
	t.Setenv("COMPOSE_FILE", "/otro/compose.yaml")
	t.Setenv("COMPOSE_PROJECT_NAME", "otro")
	t.Setenv("YOBY_TEST_KEEP", "si")

	opts := ComposeUpOptions{Project: "yoby-1000-ws", File: "/w/.yoby/compose.json", EnvFile: "/w/.yoby/compose.env", ProjectDir: "/w/.yoby"}
	if err := ComposeUp(context.Background(), opts); err != nil {
		t.Fatalf("ComposeUp: %v", err)
	}
	if got := fakeArgs(t, dir); !slices.Equal(got, ComposeUpArgs(opts)) {
		t.Errorf("argumentos = %q, esperaba %q", got, ComposeUpArgs(opts))
	}
	env, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(env), "COMPOSE_") {
		t.Errorf("el entorno de compose up no debe tener variables COMPOSE_*:\n%s", env)
	}
	if !strings.Contains(string(env), "YOBY_TEST_KEEP") {
		t.Errorf("el entorno de compose up debe conservar las demás variables:\n%s", env)
	}
}

func TestComposeUpFailureShowsStderr(t *testing.T) {
	fakeDocker(t)
	t.Setenv("FAKE_INFO_EXIT", "0")
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: invalid mount config for type \"bind\": bind source path does not exist: /w/inbox\n")
	err := ComposeUp(context.Background(), ComposeUpOptions{Project: "p", File: "f", EnvFile: "e", ProjectDir: "d"})
	if err == nil || !strings.Contains(err.Error(), "bind source path does not exist") {
		t.Fatalf("esperaba el error de compose en el mensaje, obtuvo: %v", err)
	}
	if errors.Is(err, ErrUnavailable) {
		t.Errorf("un error de compose no es ErrUnavailable: %v", err)
	}
}

// Compose escribe la desconexión según su versión: v5 con el prefijo directo
// del cliente, v2 envuelta en "unable to get image '…': ", y mezclada con líneas
// de progreso. ComposeUp no interpreta esa redacción: le pregunta al daemon.
func TestComposeUpUnavailableAsksTheDaemon(t *testing.T) {
	opts := ComposeUpOptions{Project: "p", File: "f", EnvFile: "e", ProjectDir: "d"}
	const v29Down = "failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running: dial unix /var/run/docker.sock: connect: no such file or directory"
	stderrs := map[string]string{
		"compose v5, prefijo directo": v29Down + "\n",
		"compose v2, envuelto":        "unable to get image 'localhost/yoby/experience:dev': " + v29Down + "\n",
		"compose v2, desconexión durante la inspección": " Container yoby-1000-ws-workspace-1  Recreate\n" +
			"unable to get image 'localhost/yoby/experience:dev': error during connect: Get \"http://%2Fvar%2Frun%2Fdocker.sock/v1.47/images/localhost/yoby/experience:dev/json\": EOF\n",
		"compose v2, denegación envuelta": "unable to get image 'localhost/yoby/experience:dev': permission denied while trying to connect to the docker API at unix:///var/run/docker.sock\n",
	}
	for name, stderr := range stderrs {
		t.Run(name+", daemon caído: ErrUnavailable", func(t *testing.T) {
			dir := fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")
			t.Setenv("FAKE_DOCKER_STDERR", stderr)
			t.Setenv("FAKE_INFO_EXIT", "1")
			t.Setenv("FAKE_INFO_STDERR", v29Down+"\n")
			err := ComposeUp(context.Background(), opts)
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("esperaba ErrUnavailable, obtuvo %v", err)
			}
			if !strings.Contains(err.Error(), strings.TrimSpace(strings.Split(strings.TrimSpace(stderr), "\n")[0])) {
				t.Errorf("el error debe conservar la salida de compose; obtuvo %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "probes")); statErr != nil {
				t.Errorf("debía preguntarle al daemon con docker info")
			}
		})
		t.Run(name+", el daemon responde: error de compose", func(t *testing.T) {
			fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")
			t.Setenv("FAKE_DOCKER_STDERR", stderr)
			t.Setenv("FAKE_INFO_EXIT", "0")
			err := ComposeUp(context.Background(), opts)
			if err == nil || errors.Is(err, ErrUnavailable) {
				t.Fatalf("con el daemon respondiendo no es ErrUnavailable; obtuvo %v", err)
			}
		})
	}

	t.Run("contexto cancelado: no consulta el daemon", func(t *testing.T) {
		dir := fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", v29Down+"\n")
		t.Setenv("FAKE_INFO_EXIT", "1")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := ComposeUp(ctx, opts)
		if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba context.Canceled y no ErrUnavailable, obtuvo %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "probes")); statErr == nil {
			t.Errorf("con el contexto cancelado no debía consultar el daemon")
		}
	})

	t.Run("contexto cancelado durante la consulta: context.Canceled", func(t *testing.T) {
		dir := fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", v29Down+"\n")
		t.Setenv("FAKE_INFO_EXIT", "1")
		t.Setenv("FAKE_INFO_HANG", "1")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// Cancela en cuanto `docker info` arrancó.
		go func() {
			for ctx.Err() == nil {
				if _, err := os.Stat(filepath.Join(dir, "probes")); err == nil {
					cancel()
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		err := ComposeUp(ctx, opts)
		if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba context.Canceled y no ErrUnavailable, obtuvo %v", err)
		}
	})

	t.Run("consulta sin respuesta: agota su plazo y queda el error de compose", func(t *testing.T) {
		fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", v29Down+"\n")
		t.Setenv("FAKE_INFO_EXIT", "1")
		t.Setenv("FAKE_INFO_HANG", "1")
		setProbeTimeout(t, 200*time.Millisecond)
		start := time.Now()
		err := ComposeUp(context.Background(), opts)
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("la consulta debía cortarse a su plazo; tardó %v", elapsed)
		}
		if err == nil || errors.Is(err, ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "failed to connect to the docker API") {
			t.Fatalf("esperaba el error original de compose, obtuvo %v", err)
		}
	})
}

func setProbeTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := daemonProbeTimeout
	daemonProbeTimeout = d
	t.Cleanup(func() { daemonProbeTimeout = old })
}

// Con varios IDs, `docker inspect` junta un diagnóstico por referencia: el de
// un contenedor que desapareció después de `ps` puede tapar la desconexión del
// siguiente. FindContainersByLabels le pregunta al daemon en ese caso.
func TestFindContainersGroupedInspectFailure(t *testing.T) {
	labels := map[string]string{"yoby.workspace": "api-fix"}
	grouped := "error: no such object: one\nerror during connect: Get \"http://%2Fvar%2Frun%2Fdocker.sock/v1.52/containers/two/json\": EOF\n"
	// Un 403 de varias líneas cuya continuación parece una desconexión.
	denied := "Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected:\nerror during connect: EOF\n"

	setup := func(t *testing.T, ps, stderr, infoExit string) string {
		dir := fakeDocker(t)
		t.Setenv("FAKE_PS_STDOUT", ps)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", stderr)
		t.Setenv("FAKE_INFO_EXIT", infoExit)
		return dir
	}

	t.Run("dos IDs y el daemon caído: ErrUnavailable", func(t *testing.T) {
		setup(t, "one\ntwo\n", grouped, "1")
		_, err := FindContainersByLabels(context.Background(), labels)
		if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "no such object: one") {
			t.Fatalf("esperaba ErrUnavailable con el diagnóstico de inspect, obtuvo %v", err)
		}
	})
	t.Run("dos IDs y el daemon responde: error genérico", func(t *testing.T) {
		setup(t, "one\ntwo\n", grouped, "0")
		_, err := FindContainersByLabels(context.Background(), labels)
		if err == nil || errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba un error genérico, obtuvo %v", err)
		}
	})
	t.Run("dos IDs y un 403 con continuación de desconexión: error genérico", func(t *testing.T) {
		setup(t, "one\ntwo\n", denied, "0")
		_, err := FindContainersByLabels(context.Background(), labels)
		if err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "authorization denied") {
			t.Fatalf("esperaba el error genérico de la denegación, obtuvo %v", err)
		}
	})
	t.Run("un solo ID: decide el diagnóstico principal, sin consultar", func(t *testing.T) {
		dir := setup(t, "one\n", "error: no such object: one\n", "1")
		_, err := FindContainersByLabels(context.Background(), labels)
		if err == nil || errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba un error genérico, obtuvo %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "probes")); statErr == nil {
			t.Errorf("con un solo ID no debía consultar el daemon")
		}
	})
	t.Run("dos IDs y cancelación durante la consulta: context.Canceled", func(t *testing.T) {
		dir := setup(t, "one\ntwo\n", grouped, "1")
		t.Setenv("FAKE_INFO_HANG", "1")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for ctx.Err() == nil {
				if _, err := os.Stat(filepath.Join(dir, "probes")); err == nil {
					cancel()
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		_, err := FindContainersByLabels(ctx, labels)
		if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba context.Canceled y no ErrUnavailable, obtuvo %v", err)
		}
	})
}

func TestCheckCompose(t *testing.T) {
	dir := fakeDocker(t)
	t.Setenv("COMPOSE_PROFILES", "db")
	if err := CheckCompose(context.Background()); err != nil {
		t.Fatalf("CheckCompose: %v", err)
	}
	if got := fakeArgs(t, dir); !slices.Equal(got, []string{"compose", "version"}) {
		t.Errorf("argumentos = %q", got)
	}
	env, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(env), "COMPOSE_") {
		t.Errorf("el entorno de compose version no debe tener variables COMPOSE_*:\n%s", env)
	}

	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_DOCKER_STDERR", "docker: 'compose' is not a docker command.\n")
	err = CheckCompose(context.Background())
	if !errors.Is(err, ErrComposeUnavailable) || !strings.Contains(err.Error(), "is not a docker command") {
		t.Fatalf("esperaba ErrComposeUnavailable con el detalle, obtuvo: %v", err)
	}
}

// Con Ctrl-C, ninguna operación del adaptador puede informar que Docker o su
// plugin no están disponibles: el error es el del contexto, aunque el docker
// falso ya haya escrito un diagnóstico de indisponibilidad.
func TestCancellationIsNotUnavailability(t *testing.T) {
	const down = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?\n"
	ops := map[string]func(context.Context) error{
		"CheckAvailable": CheckAvailable,
		"CheckCompose":   CheckCompose,
		"FindContainersByLabels": func(ctx context.Context) error {
			_, err := FindContainersByLabels(ctx, map[string]string{"yoby.workspace": "api-fix"})
			return err
		},
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			fakeDocker(t)
			t.Setenv("FAKE_DOCKER_STDERR", down)
			t.Setenv("FAKE_DOCKER_HANG", "1")
			ctx, cancel := context.WithCancel(context.Background())
			timer := time.AfterFunc(200*time.Millisecond, cancel)
			err := op(ctx)
			timer.Stop()
			cancel()
			if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnavailable) || errors.Is(err, ErrComposeUnavailable) {
				t.Fatalf("esperaba solo context.Canceled, obtuvo %v", err)
			}
		})
	}
}

func TestImageLabels(t *testing.T) {
	dir := fakeDocker(t)
	t.Setenv("FAKE_DOCKER_STDOUT", `[{"Id":"sha256:x","Config":{"User":"root","Labels":{"dev.yoby.experience.contract":"1"}}}]`)
	labels, err := ImageLabels(context.Background(), "localhost/yoby/experience:dev")
	if err != nil {
		t.Fatalf("ImageLabels: %v", err)
	}
	if labels["dev.yoby.experience.contract"] != "1" {
		t.Errorf("etiquetas = %v", labels)
	}
	if got := fakeArgs(t, dir); !slices.Equal(got, []string{"image", "inspect", "localhost/yoby/experience:dev"}) {
		t.Errorf("argumentos = %q", got)
	}

	// Imagen sin etiquetas, como la de H2b: Config sin Labels.
	t.Setenv("FAKE_DOCKER_STDOUT", `[{"Id":"sha256:x","Config":{"User":"yoby"}}]`)
	labels, err = ImageLabels(context.Background(), "localhost/yoby/experience:dev")
	if err != nil || len(labels) != 0 {
		t.Errorf("imagen sin etiquetas: labels=%v err=%v", labels, err)
	}

	t.Setenv("FAKE_DOCKER_STDOUT", "")
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: No such image: localhost/yoby/experience:dev\n")
	if _, err := ImageLabels(context.Background(), "localhost/yoby/experience:dev"); !errors.Is(err, ErrImageMissing) {
		t.Errorf("imagen ausente: esperaba ErrImageMissing, obtuvo %v", err)
	}
}

// Solo una ausencia que Docker declara es ErrImageMissing. Un fallo de lectura
// del almacén, la negativa de un plugin de autorización o la cancelación no
// pueden pasar por una imagen ausente: conservan su causa y el detalle.
func TestImageCommandsErrorClassification(t *testing.T) {
	const ref = "localhost/yoby/experience:dev"
	commands := map[string]func(context.Context) error{
		"InspectImageID": func(ctx context.Context) error { _, err := InspectImageID(ctx, ref); return err },
		"ImageLabels":    func(ctx context.Context) error { _, err := ImageLabels(ctx, ref); return err },
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")

			t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: No such image: "+ref+"\n")
			if err := run(context.Background()); !errors.Is(err, ErrImageMissing) {
				t.Errorf("ausencia explícita: esperaba ErrImageMissing, obtuvo %v", err)
			}

			for _, stderr := range []string{
				"Error response from daemon: failed to get image " + ref + ": read /var/lib/docker/containerd/...: input/output error\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected\n",
				// Negativas con las palabras de la ausencia o de la
				// indisponibilidad dentro del detalle: no son ninguna de las dos.
				"Error response from daemon: authorization denied by plugin opa-docker-authz: No such image in policy inventory\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: policy conflict: user is using a restricted context\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: cannot connect to the docker daemon policy store\n",
				// Denegaciones de varias líneas (Moby interpola el mensaje libre del
				// plugin): la continuación nunca decide, aunque tenga la forma exacta
				// de una ausencia o de una desconexión.
				"Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected:\nError response from daemon: No such image: " + ref + "\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected:\nfailed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running\n",
			} {
				t.Setenv("FAKE_DOCKER_STDERR", stderr)
				err := run(context.Background())
				if err == nil || errors.Is(err, ErrImageMissing) || errors.Is(err, ErrUnavailable) {
					t.Errorf("fallo genérico %q: obtuvo %v", stderr, err)
					continue
				}
				if !strings.Contains(err.Error(), strings.TrimSpace(stderr)) {
					t.Errorf("el error debe conservar el detalle de Docker; obtuvo %v", err)
				}
			}

			for _, stderr := range []string{
				// Acceso denegado y socket inexistente, tal como los escribe el cliente 29.
				"permission denied while trying to connect to the docker API at unix:///var/run/docker.sock\n",
				"failed to connect to the docker API at unix:///run/docker.sock; check if the path is correct and if the daemon is running: dial unix /run/docker.sock: connect: no such file or directory\n",
				// La indisponibilidad gana aunque la ruta del socket contenga las
				// palabras de la ausencia.
				"permission denied while trying to connect to the docker API at unix:///tmp/No such image: x/docker.sock\n",
			} {
				t.Setenv("FAKE_DOCKER_STDERR", stderr)
				if err := run(context.Background()); !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrImageMissing) {
					t.Errorf("daemon no disponible %q: esperaba solo ErrUnavailable, obtuvo %v", stderr, err)
				}
			}

			// Un aviso del cliente antes del diagnóstico no lo tapa.
			t.Setenv("FAKE_DOCKER_STDERR", "WARNING: Error loading config file: /home/u/.docker/config.json: permission denied\nError response from daemon: No such image: "+ref+"\n")
			if err := run(context.Background()); !errors.Is(err, ErrImageMissing) {
				t.Errorf("ausencia después de un aviso del cliente: esperaba ErrImageMissing, obtuvo %v", err)
			}

			// La cancelación gana sobre cualquier diagnóstico, también sobre la
			// desconexión. El docker falso escribe el diagnóstico y se queda
			// esperando, y el contexto se cancela mientras corre: así el stderr
			// llega a clasificarse.
			t.Setenv("FAKE_DOCKER_HANG", "1")
			for _, stderr := range []string{
				"Error response from daemon: No such image: " + ref + "\n",
				"failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running\n",
			} {
				t.Setenv("FAKE_DOCKER_STDERR", stderr)
				ctx, cancel := context.WithCancel(context.Background())
				timer := time.AfterFunc(200*time.Millisecond, cancel)
				err := run(ctx)
				timer.Stop()
				cancel()
				if !errors.Is(err, context.Canceled) || errors.Is(err, ErrImageMissing) || errors.Is(err, ErrUnavailable) {
					t.Errorf("contexto cancelado con %q: esperaba solo context.Canceled, obtuvo %v", stderr, err)
				}
			}
		})
	}
}

func TestAttachUsesDockerExec(t *testing.T) {
	dir := fakeDocker(t)
	opts := ExecOptions{
		Container: "abc123",
		User:      "yoby",
		WorkDir:   "/workspace/repositories/api",
		Command:   []string{"zellij", "attach", "--create", "api-fix"},
	}
	if err := Attach(opts); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	got := fakeArgs(t, dir)
	// La marca es aleatoria: se comprueba su forma y se compara el resto.
	if len(got) < 8 || got[6] != "-e" || !regexp.MustCompile(`^YOBY_ATTACH_ID=[0-9a-f]{24}$`).MatchString(got[7]) {
		t.Fatalf("falta la marca del attach: %q", got)
	}
	got = slices.Delete(slices.Clone(got), 6, 8)
	want := []string{"exec", "-it", "--user", "yoby", "-w", "/workspace/repositories/api", "abc123", "zellij", "attach", "--create", "api-fix"}
	if !slices.Equal(got, want) {
		t.Errorf("argumentos:\n got  %q\n want %q", got, want)
	}
}

// fakeDockerLog instala un `docker` falso que anota cada llamada (una línea
// por argumento, tras `---`) y sale con FAKE_DOCKER_EXIT solo en `exec -it`.
func fakeDockerLog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := `#!/bin/sh
echo --- >> "$FAKE_LOG"
for a in "$@"; do printf '%s\n' "$a" >> "$FAKE_LOG"; done
[ "$2" = -it ] && exit "${FAKE_DOCKER_EXIT:-0}"
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_LOG", log)
	return log
}

// Si la sesión no termina con 0 (el cliente de docker se cortó), Attach le
// manda SIGHUP al proceso que abrió, con la misma marca; un detach normal no
// limpia nada.
func TestAttachLimpiaAlCortarse(t *testing.T) {
	calls := func(t *testing.T, log string) [][]string {
		data, _ := os.ReadFile(log)
		var out [][]string
		for _, block := range strings.Split(string(data), "---\n")[1:] {
			out = append(out, strings.Split(strings.TrimSuffix(block, "\n"), "\n"))
		}
		return out
	}
	opts := ExecOptions{Container: "abc", User: "yoby", Env: map[string]string{"TERM": "xterm"}, Command: []string{"zellij", "attach"}}

	log := fakeDockerLog(t)
	if err := Attach(opts); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, log); len(got) != 1 {
		t.Fatalf("un detach normal no limpia: %q", got)
	}
	if len(opts.Env) != 1 {
		t.Fatalf("Attach modificó el entorno del llamador: %v", opts.Env)
	}

	log = fakeDockerLog(t)
	t.Setenv("FAKE_DOCKER_EXIT", "129")
	if err := Attach(opts); err == nil {
		t.Fatal("esperaba el error de la sesión")
	}
	got := calls(t, log)
	if len(got) != 2 {
		t.Fatalf("llamadas = %q", got)
	}
	var mark string
	for i, a := range got[0] {
		if strings.HasPrefix(a, "YOBY_ATTACH_ID=") && got[0][i-1] == "-e" {
			mark = strings.TrimPrefix(a, "YOBY_ATTACH_ID=")
		}
	}
	reap := got[1]
	if mark == "" || reap[0] != "exec" || slices.Contains(reap, "-it") || !slices.Contains(reap, "abc") ||
		reap[len(reap)-1] != mark || !slices.Contains(reap, "yoby") {
		t.Fatalf("limpieza: %q (marca %q)", reap, mark)
	}
}

// El script de limpieza solo alcanza al proceso con la marca y sin padre en
// el contenedor: se corre sobre un /proc falso.
func TestReapAttachScript(t *testing.T) {
	proc := t.TempDir()
	write := func(pid, ppid, env string) {
		d := filepath.Join(proc, pid)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(d, "status"), []byte("Name:\tx\nPPid:\t"+ppid+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(d, "environ"), []byte(env), 0o644)
	}
	write("7", "0", "TERM=x\x00YOBY_ATTACH_ID=abc\x00") // el cliente de este attach
	write("8", "1", "YOBY_ATTACH_ID=abc\x00")           // el servidor de zellij
	write("9", "8", "YOBY_ATTACH_ID=abc\x00")           // un panel
	write("10", "0", "YOBY_ATTACH_ID=abcd\x00")         // otro attach
	write("11", "0", "X=YOBY_ATTACH_ID=abc\x00")        // otra variable
	script := strings.ReplaceAll(reapAttachScript, "/proc/", proc+"/")
	script = strings.ReplaceAll(script, `kill -HUP "${d#`+proc+`/}"`, `echo "${d#`+proc+`/}"`)
	out, err := exec.Command("sh", "-c", script, "sh", "abc").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "7" {
		t.Fatalf("procesos alcanzados: %q, err %v", out, err)
	}
}

func TestAttachNonZeroExitReturnsAttachError(t *testing.T) {
	fakeDocker(t)
	t.Setenv("FAKE_DOCKER_EXIT", "42")
	err := Attach(ExecOptions{Container: "abc", User: "yoby", Command: []string{"true"}})
	var attachErr *AttachError
	if !errors.As(err, &attachErr) {
		t.Fatalf("esperaba *AttachError, obtuvo %T: %v", err, err)
	}
	if attachErr.ExitCode != 42 {
		t.Errorf("ExitCode = %d, esperaba 42", attachErr.ExitCode)
	}
}

// fakeDockerTrapping instala un `docker` falso que avisa que arrancó y, al
// recibir SIGTERM o SIGHUP, escribe el nombre de la señal y sale con 0.
func fakeDockerTrapping(t *testing.T) (ready, got string) {
	t.Helper()
	dir := t.TempDir()
	ready = filepath.Join(dir, "ready")
	got = filepath.Join(dir, "got")
	script := fmt.Sprintf(`#!/bin/sh
trap 'echo TERM > %[1]q; exit 0' TERM
trap 'echo HUP > %[1]q; exit 0' HUP
echo READY > %[2]q
while true; do
  /bin/sleep 0.05
done
`, got, ready)
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return ready, got
}

func TestAttachForwardsSignals(t *testing.T) {
	for _, tc := range []struct {
		sig  syscall.Signal
		want string
	}{
		{syscall.SIGTERM, "TERM"},
		{syscall.SIGHUP, "HUP"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			ready, got := fakeDockerTrapping(t)
			errCh := make(chan error, 1)
			go func() {
				errCh <- runInteractive("docker", ExecArgs(ExecOptions{Container: "c", User: "yoby", Command: []string{"zellij"}}), nil, nil, nil)
			}()
			waitForFile(t, ready, 3*time.Second)
			if err := syscall.Kill(os.Getpid(), tc.sig); err != nil {
				t.Fatalf("kill %v: %v", tc.sig, err)
			}
			select {
			case err := <-errCh:
				if err != nil {
					t.Fatalf("runInteractive devolvió error tras %v manejada por el hijo: %v", tc.sig, err)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("timeout esperando a que el hijo recibiera %v", tc.sig)
			}
			data, err := os.ReadFile(got)
			if err != nil || strings.TrimSpace(string(data)) != tc.want {
				t.Fatalf("el hijo no recibió %v: err=%v data=%q", tc.sig, err, data)
			}
		})
	}
}

func TestAttachIgnoresSIGINTInParent(t *testing.T) {
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	done := filepath.Join(dir, "done")
	script := fmt.Sprintf(`#!/bin/sh
trap '' INT
echo READY > %q
/bin/sleep 0.35
echo DONE > %q
`, ready, done)
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	errCh := make(chan error, 1)
	go func() { errCh <- runInteractive("docker", nil, nil, nil, nil) }()
	waitForFile(t, ready, 3*time.Second)
	for range 2 {
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runInteractive devolvió error inesperado: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout esperando fin del hijo tras dos SIGINT")
	}
	if data, err := os.ReadFile(done); err != nil || strings.TrimSpace(string(data)) != "DONE" {
		t.Fatalf("el hijo no terminó normalmente: err=%v data=%q", err, data)
	}
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout esperando archivo %s", path)
}

func TestIntegrationDockerAdapter(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	ctx := context.Background()
	if err := CheckAvailable(ctx); err != nil {
		t.Skipf("Docker no disponible: %v", err)
	}

	// El arnés del CLI mueve :dev durante sus pruebas. Esperar al mismo
	// candado también cuando Go ejecuta los dos paquetes en paralelo.
	fd, err := syscall.Open("/tmp/yoby-integration-dev.lock", syscall.O_CREAT|syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		t.Fatalf("abrir el candado de integración: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		t.Fatalf("tomar el candado de integración: %v", err)
	}

	const imageRef = "localhost/yoby/experience:dev"
	imgID, err := InspectImageID(ctx, imageRef)
	if err != nil {
		t.Fatalf("InspectImageID(%q) falló (ejecuta experience/build.sh antes): %v", imageRef, err)
	}
	if !strings.HasPrefix(imgID, "sha256:") {
		t.Errorf("ID de imagen inesperado: %q", imgID)
	}

	if _, err := InspectImageID(ctx, "localhost/yoby/no-existe:never"); !errors.Is(err, ErrImageMissing) {
		t.Errorf("imagen ausente debía devolver ErrImageMissing, obtuvo: %v", err)
	}

	wsLabel := fmt.Sprintf("docker-test-%d", time.Now().UnixNano())
	createCmd := exec.CommandContext(ctx, "docker", "create",
		"--label", "yoby.workspace="+wsLabel,
		"--label", "yoby.project=test",
		"--label", "yoby.owner=1000",
		"--label", "yoby.image="+imgID,
		"--label", "yoby.config=testhash",
		imageRef, "sleep", "30",
	)
	out, err := createCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker create falló: %v\n%s", err, out)
	}
	cid := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", cid).Run()
	})

	labels := map[string]string{
		"yoby.workspace": wsLabel,
		"yoby.project":   "test",
		"yoby.owner":     "1000",
	}
	found, err := FindContainersByLabels(ctx, labels)
	if err != nil {
		t.Fatalf("FindContainersByLabels falló: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("esperaba 1 contenedor, obtuvo %d", len(found))
	}
	if found[0].ID != cid {
		t.Errorf("ID = %q, esperaba %q", found[0].ID, cid)
	}
	if found[0].Running {
		t.Errorf("el contenedor recién creado no debía estar corriendo")
	}
	if found[0].Labels["yoby.image"] != imgID || found[0].Labels["yoby.config"] != "testhash" {
		t.Errorf("etiquetas inesperadas: %+v", found[0].Labels)
	}
	// El Image del contenedor y el Id de `docker image inspect` deben coincidir
	// (también con el almacén de containerd): de eso depende el aviso de
	// contenedor desactualizado.
	if found[0].ImageID != imgID {
		t.Errorf("ImageID del contenedor = %q, esperaba el Id de la imagen %q", found[0].ImageID, imgID)
	}
	if found[0].Health != "" {
		t.Errorf("sin healthcheck, Health = %q, esperaba vacío", found[0].Health)
	}
	if labels, err := ImageLabels(ctx, imageRef); err != nil || labels == nil {
		t.Errorf("ImageLabels(%q): labels=%v err=%v", imageRef, labels, err)
	}
	if _, err := ImageLabels(ctx, "localhost/yoby/no-existe:never"); !errors.Is(err, ErrImageMissing) {
		t.Errorf("ImageLabels de una imagen ausente: esperaba ErrImageMissing, obtuvo %v", err)
	}
	if err := CheckCompose(ctx); err != nil {
		t.Errorf("CheckCompose: %v", err)
	}
	if found[0].RestartPolicy != "" && found[0].RestartPolicy != "no" {
		t.Errorf("política de reinicio inesperada: %q", found[0].RestartPolicy)
	}

	if startOut, err := exec.CommandContext(ctx, "docker", "start", cid).CombinedOutput(); err != nil {
		t.Fatalf("docker start falló: %v\n%s", err, startOut)
	}
	found, err = FindContainersByLabels(ctx, labels)
	if err != nil {
		t.Fatalf("FindContainersByLabels tras start falló: %v", err)
	}
	if len(found) != 1 || !found[0].Running {
		t.Errorf("esperaba contenedor corriendo tras start, obtuvo: %+v", found)
	}
}

// Comandos no interactivos de las capas de mise (ADR-0014).

func TestExecArgsUserDirAndEnv(t *testing.T) {
	dir := fakeDocker(t)
	t.Setenv("FAKE_DOCKER_STDOUT", "mise all tools are installed\n")
	out, err := Exec(context.Background(), RunOptions{
		Container: "c0ffee",
		User:      "yoby",
		WorkDir:   "/workspace",
		Env:       map[string]string{"B": "2", "A": "1"},
		Args:      []string{"mise", "install", "--locked"},
	})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	want := []string{"exec", "--user", "yoby", "-w", "/workspace", "-e", "A=1", "-e", "B=2", "c0ffee", "mise", "install", "--locked"}
	if got := fakeArgs(t, dir); !slices.Equal(got, want) {
		t.Errorf("argumentos:\n got  %q\n want %q", got, want)
	}
	if out != "mise all tools are installed\n" {
		t.Errorf("salida = %q", out)
	}
}

func TestExecFailureReturnsOutput(t *testing.T) {
	fakeDocker(t)
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_INFO_EXIT", "0")
	// El orden entre las dos salidas no es determinista: Tail se comprueba
	// con líneas que van todas a la salida de error, y la salida estándar se
	// comprueba aparte.
	t.Setenv("FAKE_DOCKER_STDOUT", "mise by @jdx – installing 1 tool\n")
	t.Setenv("FAKE_DOCKER_STDERR", "mise ✗ jq@1.6\nmise ERROR Failed to install aqua:jqlang/jq@1.6: jq@1.6 is not in the lockfile\nmise ERROR Run with --verbose\n")
	_, err := Exec(context.Background(), RunOptions{Container: "c", User: "yoby", Args: []string{"mise", "install", "--locked"}})
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) {
		t.Fatalf("esperaba *CommandError, obtuvo %T: %v", err, err)
	}
	if cmdErr.ExitCode != 1 || !strings.Contains(cmdErr.Output, "installing 1 tool") || !strings.Contains(cmdErr.Output, "is not in the lockfile") {
		t.Errorf("CommandError = %+v", cmdErr)
	}
	t.Setenv("FAKE_DOCKER_STDOUT", "")
	_, err = Exec(context.Background(), RunOptions{Container: "c", User: "yoby", Args: []string{"mise", "install", "--locked"}})
	if !errors.As(err, &cmdErr) {
		t.Fatalf("esperaba *CommandError, obtuvo %T: %v", err, err)
	}
	if got := cmdErr.Tail(2); got != "mise ERROR Failed to install aqua:jqlang/jq@1.6: jq@1.6 is not in the lockfile\nmise ERROR Run with --verbose" {
		t.Errorf("Tail(2) = %q", got)
	}
	if errors.Is(err, ErrUnavailable) {
		t.Error("un comando que falla no es Docker no disponible")
	}
}

func TestExecDaemonUnavailable(t *testing.T) {
	fakeDocker(t)
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_DOCKER_STDERR", "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?\n")
	_, err := Exec(context.Background(), RunOptions{Container: "c", User: "yoby", Args: []string{"true"}})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("esperaba ErrUnavailable, obtuvo %v", err)
	}
}

// Un cliente que pierde la conexión a mitad (EOF) sale con 1, como un comando
// que falla, y su mensaje no tiene la forma de un error del daemon: Exec y
// RunEphemeral le preguntan al daemon.
func TestCapturedAmbiguousFailureProbesDaemon(t *testing.T) {
	// El stream del exec se corta y el cliente solo informa el EOF.
	eof := "unexpected EOF\n"
	runs := map[string]func() error{
		"exec": func() error {
			_, err := Exec(context.Background(), RunOptions{Container: "c", User: "yoby", Args: []string{"mise", "install"}})
			return err
		},
		"run": func() error {
			_, err := RunEphemeral(context.Background(), EphemeralOptions{Image: "img", Args: []string{"lock"}})
			return err
		},
	}
	for name, run := range runs {
		t.Run(name+": daemon caído", func(t *testing.T) {
			dir := fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")
			t.Setenv("FAKE_DOCKER_STDERR", eof)
			t.Setenv("FAKE_INFO_EXIT", "1")
			err := run()
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("esperaba ErrUnavailable, obtuvo %v", err)
			}
			var cmdErr *CommandError
			if !errors.As(err, &cmdErr) || !strings.Contains(cmdErr.Output, "EOF") {
				t.Errorf("el error debe conservar el *CommandError con la salida: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "probes")); statErr != nil {
				t.Error("no se consultó al daemon")
			}
		})
		t.Run(name+": daemon en marcha", func(t *testing.T) {
			fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")
			t.Setenv("FAKE_DOCKER_STDERR", eof)
			t.Setenv("FAKE_INFO_EXIT", "0")
			err := run()
			var cmdErr *CommandError
			if errors.Is(err, ErrUnavailable) || !errors.As(err, &cmdErr) {
				t.Fatalf("esperaba solo *CommandError, obtuvo %v", err)
			}
		})
		t.Run(name+": la consulta agota su plazo", func(t *testing.T) {
			fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")
			t.Setenv("FAKE_DOCKER_STDERR", eof)
			t.Setenv("FAKE_INFO_EXIT", "1")
			t.Setenv("FAKE_INFO_HANG", "1")
			setProbeTimeout(t, 200*time.Millisecond)
			err := run()
			var cmdErr *CommandError
			if errors.Is(err, ErrUnavailable) || !errors.As(err, &cmdErr) {
				t.Fatalf("esperaba el *CommandError original, obtuvo %v", err)
			}
		})
	}
}

func TestRunEphemeralArgsAndTokenByName(t *testing.T) {
	dir := fakeDocker(t)
	t.Setenv("GITHUB_TOKEN", "ghp_secreto")
	os.Unsetenv("MISE_GITHUB_TOKEN")
	opts := EphemeralOptions{
		Image:      "localhost/yoby/experience:dev",
		Entrypoint: "mise",
		User:       "1000:1000",
		WorkDir:    "/lock",
		Env:        map[string]string{"HOME": "/tmp", "MISE_TRUSTED_CONFIG_PATHS": "/lock"},
		PassEnv:    []string{"GITHUB_TOKEN", "MISE_GITHUB_TOKEN"},
		Mounts:     []Mount{{Source: "/tmp/yoby-lock-1", Target: "/lock"}},
		Args:       []string{"lock"},
	}
	if _, err := RunEphemeral(context.Background(), opts); err != nil {
		t.Fatalf("RunEphemeral: %v", err)
	}
	want := []string{"run", "--rm", "--pull", "never", "--entrypoint", "mise", "--user", "1000:1000",
		"-e", "HOME=/tmp", "-e", "MISE_TRUSTED_CONFIG_PATHS=/lock", "-e", "GITHUB_TOKEN",
		"-v", "/tmp/yoby-lock-1:/lock", "-w", "/lock", "localhost/yoby/experience:dev", "lock"}
	got := fakeArgs(t, dir)
	if !slices.Equal(got, want) {
		t.Errorf("argumentos:\n got  %q\n want %q", got, want)
	}
	if strings.Contains(strings.Join(got, " "), "ghp_secreto") {
		t.Error("el valor del token no debe ir en los argumentos")
	}
	env, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "ghp_secreto") {
		t.Error("docker debe recibir el token por su entorno para pasarlo por nombre")
	}
}

func TestRunEphemeralFailureReturnsOutput(t *testing.T) {
	fakeDocker(t)
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_INFO_EXIT", "0")
	t.Setenv("FAKE_DOCKER_STDERR", "mise ERROR GitHub API rate limit exceeded\n")
	_, err := RunEphemeral(context.Background(), EphemeralOptions{Image: "img", Args: []string{"lock"}})
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) || !strings.Contains(cmdErr.Output, "rate limit") || cmdErr.Op != "docker run" {
		t.Fatalf("esperaba *CommandError con la salida, obtuvo %T: %v", err, err)
	}
}

func TestPull(t *testing.T) {
	const ref = "ghcr.io/yohanyflores/yoby-experience:main"
	t.Run("descarga", func(t *testing.T) {
		dir := fakeDocker(t)
		if err := Pull(context.Background(), ref); err != nil {
			t.Fatalf("Pull: %v", err)
		}
		if got, want := fakeArgs(t, dir), []string{"pull", "--quiet", ref}; !slices.Equal(got, want) {
			t.Errorf("argumentos = %q, se esperaba %q", got, want)
		}
	})
	t.Run("sin red con el daemon en marcha", func(t *testing.T) {
		fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_INFO_EXIT", "0")
		t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: Get \"https://ghcr.io/v2/\": dial tcp: lookup ghcr.io: no such host\n")
		err := Pull(context.Background(), ref)
		if !errors.Is(err, ErrPullFailed) || errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba ErrPullFailed, obtuvo %v", err)
		}
		var cmdErr *CommandError
		if !errors.As(err, &cmdErr) || !strings.Contains(cmdErr.Output, "no such host") {
			t.Errorf("el error debe conservar la salida de docker pull: %v", err)
		}
		if !strings.Contains(err.Error(), ref) {
			t.Errorf("el error debe indicar la imagen: %v", err)
		}
	})
	t.Run("daemon caído", func(t *testing.T) {
		fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?\n")
		err := Pull(context.Background(), ref)
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrPullFailed) {
			t.Fatalf("esperaba ErrUnavailable, obtuvo %v", err)
		}
	})
	t.Run("fallo ambiguo con el daemon caído", func(t *testing.T) {
		fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", "unexpected EOF\n")
		t.Setenv("FAKE_INFO_EXIT", "1")
		err := Pull(context.Background(), ref)
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrPullFailed) {
			t.Fatalf("esperaba ErrUnavailable, obtuvo %v", err)
		}
	})
}

func TestRunEphemeralArgsReadOnlyMount(t *testing.T) {
	args := RunEphemeralArgs(EphemeralOptions{
		Image:  "img",
		Mounts: []Mount{{Source: "/a", Target: "/b"}, {Source: "/n", Target: "/m", ReadOnly: true}},
	}, func(string) (string, bool) { return "", false })
	want := []string{"run", "--rm", "--pull", "never", "-v", "/a:/b", "-v", "/n:/m:ro", "img"}
	if !slices.Equal(args, want) {
		t.Fatalf("argumentos = %q, se esperaba %q", args, want)
	}
}

func TestRelayRunArgs(t *testing.T) {
	rootHash := RelayRootHash("/tmp/real-root")

	t.Run("argumentos exactos con ruta con comas, espacios y comillas", func(t *testing.T) {
		wsBase := `/tmp/mi, "raíz" rara/workspaces/api-fix`
		reposDir := wsBase + `/repositories`
		lanesDir := wsBase + `/lanes`
		binPath := `/usr/local/bin/yoby, "static"`

		args, err := RelayRunArgs(RelayRunOptions{
			Image:           "sha256:exp123",
			Workspace:       "api-fix",
			WorkspaceDir:    wsBase,
			RootHash:        rootHash,
			UID:             1000,
			GID:             1001,
			RepositoriesDir: reposDir,
			LanesDir:        lanesDir,
			BinaryPath:      binPath,
			PID:             4242,
			PIDStart:        "987654321",
			PIDNS:           "4026531836",
			ContainerName:   "yoby-relay-api-fix-abc123",
		})
		if err != nil {
			t.Fatalf("RelayRunArgs: %v", err)
		}

		want := []string{
			"run",
			"-i",
			"--rm",
			"--pull", "never",
			"--init",
			"--network", "none",
			"--user", "1000:1001",
			"--read-only",
			"--tmpfs", "/tmp",
			"--cap-drop", "ALL",
			"--security-opt", "no-new-privileges",
			"--mount", `type=bind,"src=/tmp/mi, ""raíz"" rara/workspaces/api-fix/repositories","dst=/tmp/mi, ""raíz"" rara/workspaces/api-fix/repositories"`,
			"--mount", `type=bind,"src=/tmp/mi, ""raíz"" rara/workspaces/api-fix/lanes","dst=/tmp/mi, ""raíz"" rara/workspaces/api-fix/lanes"`,
			"--mount", `type=bind,"src=/usr/local/bin/yoby, ""static""",dst=/opt/yoby/yoby-relay,readonly`,
			"-e", "GIT_CONFIG_NOSYSTEM=1",
			"-e", "LC_ALL=C",
			"-e", "GIT_TERMINAL_PROMPT=0",
			"-e", "TMPDIR=/tmp",
			"--label", "yoby.pid=4242",
			"--label", "yoby.pid_ns=4026531836",
			"--label", "yoby.pid_start=987654321",
			"--label", "yoby.relay=1",
			"--label", "yoby.root=" + rootHash,
			"--label", "yoby.workspace=api-fix",
			"--name", "yoby-relay-api-fix-abc123",
			"--entrypoint", "/opt/yoby/yoby-relay",
			"sha256:exp123",
			RelayHiddenSubcommand,
		}
		if !slices.Equal(args, want) {
			t.Fatalf("argumentos difieren:\nobtuvo: %q\nquería: %q", args, want)
		}

		// Verificar que encoding/csv decodifica cada --mount de vuelta a las rutas exactas.
		var mountVals []string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--mount" {
				mountVals = append(mountVals, args[i+1])
			}
		}
		if len(mountVals) != 3 {
			t.Fatalf("esperaba 3 --mount, obtuvo %d", len(mountVals))
		}
		gotRepos, err := csv.NewReader(strings.NewReader(mountVals[0])).Read()
		if err != nil || !slices.Equal(gotRepos, []string{"type=bind", "src=" + reposDir, "dst=" + reposDir}) {
			t.Fatalf("CSV repositories = (%q, %v)", gotRepos, err)
		}
		gotLanes, err := csv.NewReader(strings.NewReader(mountVals[1])).Read()
		if err != nil || !slices.Equal(gotLanes, []string{"type=bind", "src=" + lanesDir, "dst=" + lanesDir}) {
			t.Fatalf("CSV lanes = (%q, %v)", gotLanes, err)
		}
		gotBin, err := csv.NewReader(strings.NewReader(mountVals[2])).Read()
		if err != nil || !slices.Equal(gotBin, []string{"type=bind", "src=" + binPath, "dst=" + RelayBinaryMountPath, "readonly"}) {
			t.Fatalf("CSV binary = (%q, %v)", gotBin, err)
		}
	})

	// ADR-0033: la revisión de `workspace delete` monta los dos árboles en
	// solo lectura; lo demás no cambia.
	t.Run("solo lectura", func(t *testing.T) {
		opts := RelayRunOptions{
			Image: "img", Workspace: "ws", WorkspaceDir: "/home/u/ws", RootHash: rootHash, UID: 1000, GID: 1000,
			RepositoriesDir: "/home/u/ws/repositories", LanesDir: "/home/u/ws/lanes", WorktreesDir: "/home/u/ws/worktrees",
			BinaryPath: "/usr/local/bin/yoby", PID: 10, PIDStart: "100", PIDNS: "200", ContainerName: "yoby-relay-ws-3",
		}
		writable, err := RelayRunArgs(opts)
		if err != nil {
			t.Fatal(err)
		}
		opts.ReadOnly = true
		got, err := RelayRunArgs(opts)
		if err != nil {
			t.Fatal(err)
		}
		want := slices.Clone(writable)
		for i, a := range want {
			if strings.HasSuffix(a, "dst=/home/u/ws/repositories") || strings.HasSuffix(a, "dst=/home/u/ws/lanes") || strings.HasSuffix(a, "dst=/home/u/ws/worktrees") {
				want[i] = a + ",readonly"
			}
		}
		if slices.Equal(want, writable) || !slices.Equal(got, want) {
			t.Fatalf("argumentos en solo lectura = %q, quería %q", got, want)
		}
	})

	// ADR-0046: worktrees/ se monta en su misma ruta, después de lanes/.
	t.Run("con worktrees/", func(t *testing.T) {
		args, err := RelayRunArgs(RelayRunOptions{
			Image: "img", Workspace: "ws", WorkspaceDir: "/home/u/ws", RootHash: rootHash, UID: 1000, GID: 1000,
			RepositoriesDir: "/home/u/ws/repositories", LanesDir: "/home/u/ws/lanes", WorktreesDir: "/home/u/ws/worktrees",
			BinaryPath: "/usr/local/bin/yoby", PID: 10, PIDStart: "100", PIDNS: "200", ContainerName: "yoby-relay-ws-4",
		})
		if err != nil {
			t.Fatal(err)
		}
		var mounts []string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--mount" {
				mounts = append(mounts, args[i+1])
			}
		}
		wantMounts := []string{
			"type=bind,src=/home/u/ws/repositories,dst=/home/u/ws/repositories",
			"type=bind,src=/home/u/ws/lanes,dst=/home/u/ws/lanes",
			"type=bind,src=/home/u/ws/worktrees,dst=/home/u/ws/worktrees",
			"type=bind,src=/usr/local/bin/yoby,dst=/opt/yoby/yoby-relay,readonly",
		}
		if !slices.Equal(mounts, wantMounts) {
			t.Fatalf("montajes con worktrees = %q, quería %q", mounts, wantMounts)
		}
		if _, err := RelayRunArgs(RelayRunOptions{
			Image: "img", Workspace: "ws", WorkspaceDir: "/home/u/ws", RootHash: rootHash, UID: 1000, GID: 1000,
			WorktreesDir: "relativa/worktrees",
			BinaryPath:   "/usr/local/bin/yoby", PID: 10, PIDStart: "100", PIDNS: "200",
		}); err == nil {
			t.Fatal("una ruta de worktrees relativa debe rechazarse")
		}
	})

	t.Run("sin lanes/", func(t *testing.T) {
		args, err := RelayRunArgs(RelayRunOptions{
			Image:           "img",
			Workspace:       "ws",
			WorkspaceDir:    "/home/u/ws",
			RootHash:        rootHash,
			UID:             1000,
			GID:             1000,
			RepositoriesDir: "/home/u/ws/repositories",
			BinaryPath:      "/usr/local/bin/yoby",
			PID:             10,
			PIDStart:        "100",
			PIDNS:           "200",
			ContainerName:   "yoby-relay-ws-1",
		})
		if err != nil {
			t.Fatalf("RelayRunArgs sin lanes: %v", err)
		}
		var mounts []string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--mount" {
				mounts = append(mounts, args[i+1])
			}
		}
		wantMounts := []string{
			"type=bind,src=/home/u/ws/repositories,dst=/home/u/ws/repositories",
			"type=bind,src=/usr/local/bin/yoby,dst=/opt/yoby/yoby-relay,readonly",
		}
		if !slices.Equal(mounts, wantMounts) {
			t.Fatalf("montajes sin lanes = %q, quería %q", mounts, wantMounts)
		}
	})

	t.Run("sin repositories/", func(t *testing.T) {
		args, err := RelayRunArgs(RelayRunOptions{
			Image:         "img",
			Workspace:     "ws",
			WorkspaceDir:  "/home/u/ws",
			RootHash:      rootHash,
			UID:           1000,
			GID:           1000,
			LanesDir:      "/home/u/ws/lanes",
			BinaryPath:    "/usr/local/bin/yoby",
			PID:           10,
			PIDStart:      "100",
			PIDNS:         "200",
			ContainerName: "yoby-relay-ws-2",
		})
		if err != nil {
			t.Fatalf("RelayRunArgs sin repositories: %v", err)
		}
		var mounts []string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--mount" {
				mounts = append(mounts, args[i+1])
			}
		}
		wantMounts := []string{
			"type=bind,src=/home/u/ws/lanes,dst=/home/u/ws/lanes",
			"type=bind,src=/usr/local/bin/yoby,dst=/opt/yoby/yoby-relay,readonly",
		}
		if !slices.Equal(mounts, wantMounts) {
			t.Fatalf("montajes sin repositories = %q, quería %q", mounts, wantMounts)
		}
	})

	t.Run("rechaza rutas de workspace bajo /proc, /sys, /dev y /opt/yoby", func(t *testing.T) {
		rejected := []string{
			"/proc",
			"/proc/self/ws",
			"/sys",
			"/sys/fs/ws",
			"/dev",
			"/dev/shm/ws",
			"/opt/yoby",
			"/opt/yoby/ws",
			"/",
		}
		for _, bad := range rejected {
			_, err := RelayRunArgs(RelayRunOptions{
				Image:        "img",
				Workspace:    "ws",
				WorkspaceDir: bad,
				RootHash:     rootHash,
				UID:          1000,
				GID:          1000,
				BinaryPath:   "/usr/local/bin/yoby",
				PID:          10,
				PIDStart:     "100",
				PIDNS:        "200",
			})
			if err == nil {
				t.Errorf("esperaba rechazo para WorkspaceDir=%q", bad)
			}
		}
		// Rutas válidas con prefijos parecidos o bajo /tmp deben aceptarse.
		for _, okPath := range []string{"/dev-projects/ws", "/tmp/yoby/ws", "/opt/yoby2/ws"} {
			if err := ValidateRelayWorkspacePath(okPath); err != nil {
				t.Errorf("ValidateRelayWorkspacePath(%q) = %v, esperaba nil", okPath, err)
			}
		}
	})
}

func TestParseProcStatStartTime(t *testing.T) {
	// Nombre de proceso con paréntesis de cierre y espacios.
	raw := "930914 (mi ) proceso (raro) con espacios) S 1 2 3 4 5 4194304 98 0 0 0 0 0 0 0 16 -4 1 0 173153443 8986624 622 18446744073709551615\n"
	got, err := ParseProcStatStartTime(raw)
	if err != nil {
		t.Fatalf("ParseProcStatStartTime: %v", err)
	}
	if got != "173153443" {
		t.Fatalf("starttime = %q, quería 173153443", got)
	}

	if _, err := ParseProcStatStartTime("sin parentesis"); err == nil {
		t.Error("esperaba error sin ')'")
	}
	if _, err := ParseProcStatStartTime("1 (short) S 1 2 3"); err == nil {
		t.Error("esperaba error con campos insuficientes")
	}

	// Verificar lectura real sobre /proc del proceso actual.
	selfStart, err := ReadProcPIDStartTime(os.Getpid())
	if err != nil {
		t.Fatalf("ReadProcPIDStartTime(self): %v", err)
	}
	if _, err := strconv.ParseUint(selfStart, 10, 64); err != nil {
		t.Fatalf("selfStart inválido %q: %v", selfStart, err)
	}
	selfNS, err := ReadSelfPIDNamespace()
	if err != nil {
		t.Fatalf("ReadSelfPIDNamespace: %v", err)
	}
	if _, err := strconv.ParseUint(selfNS, 10, 64); err != nil {
		t.Fatalf("selfNS inválido %q: %v", selfNS, err)
	}
}

func TestListAndRemoveRelayContainers(t *testing.T) {
	ctx := context.Background()

	t.Run("ListRelayContainers parsea pestañas y pasa filtros", func(t *testing.T) {
		dir := fakeDocker(t)
		t.Setenv("FAKE_DOCKER_STDOUT", "cid-1\t1\trootA\tws1\t111\t999\t4026\ncid-2\t1\trootA\tws1\t222\t888\t4026\n")
		got, err := ListRelayContainers(ctx, RelayFilter{
			RootHash:  "rootA",
			Workspace: "ws1",
			PIDNS:     "4026",
		})
		if err != nil {
			t.Fatalf("ListRelayContainers: %v", err)
		}
		if len(got) != 2 || got[0].ID != "cid-1" || got[0].PID != "111" || got[0].PIDStart != "999" || got[1].ID != "cid-2" {
			t.Fatalf("resultado inesperado: %+v", got)
		}
		args := fakeArgs(t, dir)
		if !slices.Contains(args, "label=yoby.relay=1") ||
			!slices.Contains(args, "label=yoby.root=rootA") ||
			!slices.Contains(args, "label=yoby.workspace=ws1") ||
			!slices.Contains(args, "label=yoby.pid_ns=4026") {
			t.Fatalf("faltan filtros esperados en docker ps: %q", args)
		}
	})

	t.Run("RemoveRelayContainer ignora No such container y removal in progress", func(t *testing.T) {
		for _, stderrMsg := range []string{
			"Error response from daemon: No such container: dead-1\n",
			"Error response from daemon: removal of container dead-2 is already in progress\n",
		} {
			dir := fakeDocker(t)
			t.Setenv("FAKE_DOCKER_EXIT", "1")
			t.Setenv("FAKE_DOCKER_STDERR", stderrMsg)
			if err := RemoveRelayContainer(ctx, "dead-1"); err != nil {
				t.Fatalf("debía ignorar %q, obtuvo: %v", stderrMsg, err)
			}
			if got, want := fakeArgs(t, dir), []string{"rm", "-f", "--", "dead-1"}; !slices.Equal(got, want) {
				t.Fatalf("args rm = %q, quería %q", got, want)
			}
		}
	})

	t.Run("RemoveRelayContainer con daemon caído devuelve ErrUnavailable", func(t *testing.T) {
		fakeDocker(t)
		t.Setenv("FAKE_DOCKER_EXIT", "1")
		t.Setenv("FAKE_DOCKER_STDERR", "failed to connect to the docker API at unix:///var/run/docker.sock\n")
		err := RemoveRelayContainer(ctx, "cid-x")
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("esperaba ErrUnavailable, obtuvo: %v", err)
		}
	})
}

func TestStartRelaySurvivesContextCancelAndStopRemovesStuckContainer(t *testing.T) {
	rootHash := RelayRootHash("/tmp/real-root")
	baseOpts := RelayRunOptions{
		Image:         "sha256:exp",
		Workspace:     "ws",
		WorkspaceDir:  "/tmp/real-root/workspaces/ws",
		RootHash:      rootHash,
		UID:           1000,
		GID:           1000,
		BinaryPath:    "/usr/local/bin/yoby",
		PID:           10,
		PIDStart:      "100",
		PIDNS:         "200",
		ContainerName: "yoby-relay-ws-test",
	}

	t.Run("B1-A2: StartRelay corre en su propia sesión y sobrevive a la cancelación de ctx", func(t *testing.T) {
		dir := t.TempDir()
		script := `#!/bin/sh
echo "READY"
while IFS= read -r line; do
  printf 'ECHO:%s\n' "$line"
done
`
		if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)

		ctx, cancel := context.WithCancel(context.Background())
		proc, err := StartRelay(ctx, baseOpts)
		if err != nil {
			t.Fatalf("StartRelay: %v", err)
		}
		defer func() { _ = proc.Stop(2 * time.Second) }()

		// Comprobar que el proceso arrancó en su propia sesión (Setsid: SID == PID).
		pgid, err := syscall.Getpgid(proc.cmd.Process.Pid)
		if err != nil {
			t.Fatalf("Getpgid: %v", err)
		}
		if pgid != proc.cmd.Process.Pid {
			t.Errorf("pgid del relevo = %d, quería su propio PID %d (Setsid)", pgid, proc.cmd.Process.Pid)
		}

		// Esperar "READY\n" y luego cancelar ctx.
		buf := make([]byte, 64)
		n, err := proc.Stdout().Read(buf)
		if err != nil || !strings.Contains(string(buf[:n]), "READY") {
			t.Fatalf("esperaba READY, obtuvo (%q, %v)", string(buf[:n]), err)
		}
		cancel()

		// El proceso sigue vivo y responde después de cancelar ctx.
		if _, err := proc.Stdin().Write([]byte("after-cancel\n")); err != nil {
			t.Fatalf("escribir en stdin tras cancelar ctx: %v", err)
		}
		n, err = proc.Stdout().Read(buf)
		if err != nil || !strings.Contains(string(buf[:n]), "ECHO:after-cancel") {
			t.Fatalf("el relevo debía seguir respondiendo tras cancelar ctx: (%q, %v)", string(buf[:n]), err)
		}

		if err := proc.Stop(2 * time.Second); err != nil {
			t.Fatalf("Stop limpio tras EOF: %v", err)
		}
	})

	t.Run("B1-M5: si Stop vence el plazo, mata el cliente y ejecuta docker rm -f con el nombre", func(t *testing.T) {
		dir := t.TempDir()
		rmArgsFile := filepath.Join(dir, "rm.args")
		script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "rm" ]; then
  printf '%%s\n' "$@" > %q
  exit 0
fi
# Simular un docker run colgado que ignora EOF en stdin.
exec /bin/sleep 30
`, rmArgsFile)
		if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)

		ctx, cancel := context.WithCancel(context.Background())
		opts := baseOpts
		opts.ContainerName = "yoby-relay-ws-stuck"
		proc, err := StartRelay(ctx, opts)
		if err != nil {
			t.Fatalf("StartRelay: %v", err)
		}
		// Cancelar ctx antes de Stop para confirmar que el rm -f usa WithoutCancel.
		cancel()

		_ = proc.Stop(50 * time.Millisecond)

		raw, err := os.ReadFile(rmArgsFile)
		if err != nil {
			t.Fatalf("Stop no invocó docker rm -f tras vencer el plazo: %v", err)
		}
		got := strings.Split(strings.TrimSpace(string(raw)), "\n")
		want := []string{"rm", "-f", "--", "yoby-relay-ws-stuck"}
		if !slices.Equal(got, want) {
			t.Fatalf("args de docker rm = %q, quería %q", got, want)
		}
	})

	t.Run("B1-B6: looksLikeDaemonError y ClassifyFailure reconocen el prefijo 'docker: ' de docker run", func(t *testing.T) {
		if !looksLikeDaemonError("docker: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?.\n") {
			t.Error("debía reconocer 'docker: Cannot connect to the Docker daemon...'")
		}
		if !looksLikeDaemonError("docker: failed to connect to the docker API at unix:///var/run/docker.sock\n") {
			t.Error("debía reconocer 'docker: failed to connect to the docker API...'")
		}
		if looksLikeDaemonError("docker: Error response from daemon: No such image: x\n") {
			t.Error("no debía clasificar 'docker: Error response from daemon' como daemon no disponible")
		}

		// Con `docker info` colgado y timeout corto en probeDaemon, ClassifyFailure
		// debe devolver ErrUnavailable directamente por stderr con prefijo `docker: `.
		oldTimeout := daemonProbeTimeout
		daemonProbeTimeout = 50 * time.Millisecond
		t.Cleanup(func() { daemonProbeTimeout = oldTimeout })

		dir := t.TempDir()
		script := `#!/bin/sh
if [ "$1" = "info" ]; then
  exec /bin/sleep 5
fi
echo "docker: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?." >&2
exit 125
`
		if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)

		proc, err := StartRelay(context.Background(), baseOpts)
		if err != nil {
			t.Fatalf("StartRelay: %v", err)
		}
		gotErr := proc.ClassifyFailure(context.Background(), errors.New("EOF"))
		if !errors.Is(gotErr, ErrUnavailable) {
			t.Fatalf("ClassifyFailure = %v, esperaba ErrUnavailable", gotErr)
		}
	})
}

// ExecStream entrega la salida estándar como flujo, sin mezclarla con la de
// errores, también más allá de 64 MiB.
func TestExecStreamSeparaLasSalidas(t *testing.T) {
	dir := fakeDocker(t)
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$FAKE_DOCKER_DIR/args\"\necho ruido-de-errores >&2\n" +
		"/usr/bin/head -c 70000000 /dev/zero\nexit \"${FAKE_DOCKER_EXIT:-0}\"\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var n countingWriter
	err := ExecStream(context.Background(), RunOptions{Container: "c1", User: "yoby", Args: []string{"cat", "--", "/workspace/x"}}, &n)
	if err != nil {
		t.Fatal(err)
	}
	if n.n != 70000000 || n.nonZero {
		t.Fatalf("bytes = %d, con otra cosa que ceros: %v", n.n, n.nonZero)
	}
	want := []string{"exec", "--user", "yoby", "c1", "cat", "--", "/workspace/x"}
	if got := fakeArgs(t, dir); !slices.Equal(got, want) {
		t.Fatalf("args = %q", got)
	}
}

func TestExecStreamError(t *testing.T) {
	fakeDocker(t)
	t.Setenv("FAKE_DOCKER_STDOUT", "parcial")
	t.Setenv("FAKE_DOCKER_STDERR", "cat: /workspace/x: Permission denied\n")
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_INFO_EXIT", "0")
	var out bytes.Buffer
	err := ExecStream(context.Background(), RunOptions{Container: "c1", User: "yoby", Args: []string{"cat"}}, &out)
	var ce *CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 1 || !strings.Contains(ce.Output, "Permission denied") || strings.Contains(ce.Output, "parcial") {
		t.Fatalf("err = %#v", err)
	}
	if out.String() != "parcial" {
		t.Fatalf("stdout = %q", out.String())
	}
}

type countingWriter struct {
	n       int64
	nonZero bool
}

func (w *countingWriter) Write(p []byte) (int, error) {
	for _, b := range p {
		if b != 0 {
			w.nonZero = true
			break
		}
	}
	w.n += int64(len(p))
	return len(p), nil
}
