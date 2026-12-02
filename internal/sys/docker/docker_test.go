package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
			"State": {"Status": "running", "Running": true},
			"Config": {"Image": "vsc-yoby-abc-uid", "Labels": {"yoby.workspace": "api-fix", "yoby.image": "sha256:base", "yoby.config": "deadbeef"}},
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
	if c.ImageRef != "vsc-yoby-abc-uid" {
		t.Errorf("ImageRef = %q, esperaba la referencia de Config.Image", c.ImageRef)
	}
	if c.Health != "" {
		t.Errorf("sin healthcheck, Health = %q, esperaba vacío", c.Health)
	}
	h := got[1]
	if h.ImageRef != "localhost/yoby/experience:dev" || h.Health != "starting" {
		t.Errorf("con healthcheck: ImageRef=%q Health=%q", h.ImageRef, h.Health)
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
		"RemoveContainer": func(ctx context.Context) error { return RemoveContainer(ctx, "abc123") },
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

func TestRemoveContainer(t *testing.T) {
	dir := fakeDocker(t)
	if err := RemoveContainer(context.Background(), "abc123"); err != nil {
		t.Fatalf("RemoveContainer: %v", err)
	}
	if got := fakeArgs(t, dir); !slices.Equal(got, []string{"rm", "-f", "abc123"}) {
		t.Errorf("argumentos = %q", got)
	}
}

func TestRemoveImageRef(t *testing.T) {
	dir := fakeDocker(t)
	ref := "vsc-yoby-abc-uid"
	if err := RemoveImageRef(context.Background(), ref); err != nil {
		t.Fatalf("RemoveImageRef: %v", err)
	}
	if got := fakeArgs(t, dir); !slices.Equal(got, []string{"image", "rm", ref}) {
		t.Errorf("argumentos = %q (no debe forzar)", got)
	}

	// Mensajes reales de Docker 29 (tarea 1.2).
	t.Setenv("FAKE_DOCKER_EXIT", "1")
	t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: conflict: unable to delete vsc-yoby-abc-uid (must be forced) - container 19bb87117cf8 is using its referenced image 4f5be9928dcc\n")
	if err := RemoveImageRef(context.Background(), ref); !errors.Is(err, ErrImageInUse) {
		t.Errorf("imagen usada por un contenedor: esperaba ErrImageInUse, obtuvo %v", err)
	}
	// Redacción de Docker anteriores a 25.
	t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: conflict: unable to remove repository reference \"vsc-yoby-abc-uid\" (must force) - container 19bb87117cf8 is using its referenced image 4f5be9928dcc\n")
	if err := RemoveImageRef(context.Background(), ref); !errors.Is(err, ErrImageInUse) {
		t.Errorf("imagen usada por un contenedor (Docker < 25): esperaba ErrImageInUse, obtuvo %v", err)
	}
	t.Setenv("FAKE_DOCKER_STDERR", "Error response from daemon: No such image: vsc-yoby-abc-uid\n")
	if err := RemoveImageRef(context.Background(), ref); !errors.Is(err, ErrImageMissing) {
		t.Errorf("referencia inexistente: esperaba ErrImageMissing, obtuvo %v", err)
	}
	t.Setenv("FAKE_DOCKER_STDERR", "otro error\n")
	if err := RemoveImageRef(context.Background(), ref); err == nil || errors.Is(err, ErrImageInUse) || errors.Is(err, ErrImageMissing) {
		t.Errorf("otro error: obtuvo %v", err)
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
	const ref = "vsc-yoby-abc-uid"
	commands := map[string]func(context.Context) error{
		"InspectImageID": func(ctx context.Context) error { _, err := InspectImageID(ctx, ref); return err },
		"ImageLabels":    func(ctx context.Context) error { _, err := ImageLabels(ctx, ref); return err },
		"RemoveImageRef": func(ctx context.Context) error { return RemoveImageRef(ctx, ref) },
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
				// Negativas con las palabras de la ausencia, del conflicto o de la
				// indisponibilidad dentro del detalle: no son ninguna de las tres.
				"Error response from daemon: authorization denied by plugin opa-docker-authz: No such image in policy inventory\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: policy conflict: user is using a restricted context\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: cannot connect to the docker daemon policy store\n",
				// Denegaciones de varias líneas (Moby interpola el mensaje libre del
				// plugin): la continuación nunca decide, aunque tenga la forma exacta
				// de una ausencia, de un conflicto o de una desconexión.
				"Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected:\nError response from daemon: No such image: " + ref + "\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected:\nError response from daemon: conflict: unable to delete " + ref + " (must be forced) - container 19bb87117cf8 is using its referenced image 4f5be9928dcc\n",
				"Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected:\nfailed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running\n",
			} {
				t.Setenv("FAKE_DOCKER_STDERR", stderr)
				err := run(context.Background())
				if err == nil || errors.Is(err, ErrImageMissing) || errors.Is(err, ErrUnavailable) || errors.Is(err, ErrImageInUse) {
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
				// palabras de la ausencia o del conflicto.
				"permission denied while trying to connect to the docker API at unix:///tmp/conflict: unable to - container is using its referenced image /No such image: x/docker.sock\n",
			} {
				t.Setenv("FAKE_DOCKER_STDERR", stderr)
				if err := run(context.Background()); !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrImageInUse) || errors.Is(err, ErrImageMissing) {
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
	want := []string{"exec", "-it", "--user", "yoby", "-w", "/workspace/repositories/api", "abc123", "zellij", "attach", "--create", "api-fix"}
	if got := fakeArgs(t, dir); !slices.Equal(got, want) {
		t.Errorf("argumentos:\n got  %q\n want %q", got, want)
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
	if found[0].ImageRef != imageRef {
		t.Errorf("ImageRef = %q, esperaba %q", found[0].ImageRef, imageRef)
	}
	// El Image del contenedor y el Id de `docker image inspect` deben coincidir
	// (también con el almacén de containerd): de eso dependen la protección de
	// ImageRemoveStep y el aviso de contenedor desactualizado.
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
