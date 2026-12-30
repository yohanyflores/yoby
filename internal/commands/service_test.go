package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// stackFragment tiene un servicio que arranca solo, uno que depende de él, uno
// a pedido y otro a pedido del que depende alguien.
const stackFragment = `services:
  postgres:
    image: postgres:17
    environment:
      POSTGRES_PASSWORD: ${YOBY_PASSWORD}
    expose: [5432]
    volumes: ["pg:/var/lib/postgresql/data"]
  mock:
    image: mock:1
    depends_on:
      postgres:
        condition: service_healthy
  oracle:
    image: oracle:23
    x-yoby: {start: manual}
    volumes: ["ora:/opt/oracle/oradata"]
volumes:
  pg: {}
  ora: {}
`

func stackImages() []string { return []string{"postgres:17", "mock:1", "oracle:23"} }

// «Qué servicios alcanza un comando», «Manejar los servicios» y «Estado de los
// servicios».
func TestServiceStartStopRestart(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		f.docker.health["postgres"] = "healthy"
		f.docker.images["postgres:17"] = []uint16{5432, 9000}

		if s := f.serviceList(t); len(s) != 3 || s["postgres"].State != workspace.ServiceStopped || !s["postgres"].Auto || s["oracle"].Auto ||
			!slices.Equal(s["postgres"].Ports, []uint16{5432, 9000}) || s["postgres"].Data {
			t.Fatalf("antes de encender = %+v", s)
		}
		res, err := f.serviceStart()
		if err != nil || !slices.Equal(res.Services, []string{"postgres", "mock"}) {
			t.Fatalf("start = %+v, %v", res, err)
		}
		if f.serviceRunning("oracle") {
			t.Error("start sin nombres encendió uno a pedido")
		}
		for _, up := range f.docker.ups {
			if up.Recreate {
				t.Errorf("start recrea: %+v", up)
			}
		}
		// Otra vez: ya estaban, y no se levanta nada.
		ups := len(f.docker.ups)
		res, err = f.serviceStart("mock")
		if err != nil || len(res.Services) != 0 || !slices.Equal(res.Already, []string{"postgres", "mock"}) || len(f.docker.ups) != ups {
			t.Fatalf("start repetido = %+v, %v", res, err)
		}
		if res, err = f.serviceStart("oracle"); err != nil || !slices.Equal(res.Services, []string{"oracle"}) {
			t.Fatalf("start oracle = %+v, %v", res, err)
		}
		s := f.serviceList(t)
		if s["oracle"].State != workspace.ServiceRunning || !s["oracle"].Data || s["mock"].Data || s["postgres"].Outdated {
			t.Fatalf("encendidos = %+v", s)
		}

		// Configuración cambiada: sigue con la anterior hasta restart.
		f.declareServices(t, strings.Replace(stackFragment, "expose: [5432]", "expose: [5432]\n    command: [\"-c\", \"fsync=off\"]", 1))
		before := f.service("postgres").ID
		if s = f.serviceList(t); !s["postgres"].Outdated || s["postgres"].State != workspace.ServiceRunning || s["mock"].Outdated ||
			!strings.Contains(s["postgres"].StateText(), "desactualizado") {
			t.Fatalf("desactualizado = %+v", s["postgres"])
		}
		if res, err = f.serviceStart("postgres"); err != nil || f.service("postgres").ID != before {
			t.Fatalf("start no debe recrear: %+v, %v", res, err)
		}
		volumes := len(f.docker.volumes)
		res, err = f.serviceRestart("postgres")
		if err != nil || !slices.Equal(res.Services, []string{"postgres"}) || f.service("postgres").ID == before || len(f.docker.volumes) != volumes {
			t.Fatalf("restart = %+v, %v", res, err)
		}
		if s = f.serviceList(t); s["postgres"].Outdated {
			t.Error("después de restart sigue desactualizado")
		}

		// Apagar: sin nombres, los encendidos; los que dependen, primero.
		f.docker.steps = nil
		if res, err = f.serviceStop("oracle", "oracle"); err != nil || !slices.Equal(res.Services, []string{"oracle"}) {
			t.Fatalf("stop oracle = %+v, %v", res, err)
		}
		var order []string
		f.docker.after = func(k plan.StepKind) {
			if k == plan.KindContainerStop {
				order = append(order, map[bool]string{true: "postgres sigue", false: "postgres"}[f.serviceRunning("postgres")])
			}
		}
		if res, err = f.serviceStop(); err != nil || !slices.Equal(res.Services, []string{"mock", "postgres"}) || !slices.Equal(order, []string{"postgres sigue", "postgres"}) {
			t.Fatalf("stop = %+v, %v, %v", res, err, order)
		}
		f.docker.after = nil
		if res, err = f.serviceStop("mock"); err != nil || !slices.Equal(res.Already, []string{"mock"}) || len(res.Services) != 0 {
			t.Fatalf("stop repetido = %+v, %v", res, err)
		}
		if res, err = f.serviceRestart(); err != nil || len(res.Services) != 0 || !strings.Contains(res.Text(), "no hay servicios encendidos") {
			t.Fatalf("restart sin encendidos = %+v, %v", res, err)
		}
		if len(f.docker.volumes) != volumes {
			t.Error("apagar borró datos")
		}
	})
}

func TestServiceErrors(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		f.docker.health["postgres"] = "healthy"
		for name, run := range map[string]func(...string) (ServiceRunResult, error){"start": f.serviceStart, "stop": f.serviceStop, "restart": f.serviceRestart} {
			if _, err := run("nada"); !isCode(err, "service.not_found") {
				t.Errorf("%s de uno que no existe = %v", name, err)
			}
		}
		if _, err := f.serviceReset("nada", true); !isCode(err, "service.not_found") {
			t.Errorf("reset de uno que no existe = %v", err)
		}

		// Otro comando tiene el workspace.
		lt := localTarget{workspaceLockBase: f.lockBase()}
		release, err := lt.LockWorkspace("yoby-1000-" + f.ws)
		if err != nil {
			t.Fatal(err)
		}
		for name, run := range map[string]func(...string) (ServiceRunResult, error){"start": f.serviceStart, "stop": f.serviceStop, "restart": f.serviceRestart} {
			if _, err := run(); !isCode(err, "workspace.busy") {
				t.Errorf("%s ocupado = %v", name, err)
			}
		}
		if s := f.serviceList(t); len(s) != 3 {
			t.Errorf("list no necesita la exclusión: %+v", s)
		}
		release()

		// Un servicio que termina al arrancar: sus últimas líneas, con la
		// contraseña oculta. `service logs`, tal cual.
		f.docker.exit["oracle"] = 7
		if _, err := publishForTest(t, f); err != nil {
			t.Fatal(err)
		}
		password := f.secret(t).Password
		f.docker.logs["oracle"] = "clave " + password + "\nno arranca\n"
		_, err = f.serviceStart("oracle")
		if !isCode(err, "service.start_failed") || !strings.Contains(err.Error(), "terminó con código 7") || !strings.Contains(err.Error(), "no arranca") || strings.Contains(err.Error(), password) {
			t.Fatalf("servicio que termina = %v", err)
		}
		if s := f.serviceList(t)["oracle"]; s.State != workspace.ServiceFailed || s.Code == nil || *s.Code != 7 {
			t.Errorf("estado = %+v", s)
		}
		logs := func(name string) (ServiceLogsResult, error) {
			return serviceLogsAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceLogsOptions{Workspace: f.ws, Service: name}, nil, f.serviceDeps())
		}
		if res, err := logs("oracle"); err != nil || res.Text() != "clave "+password+"\nno arranca" {
			t.Errorf("logs = %+v, %v", res, err)
		}
		if res, err := logs("postgres"); err != nil || res.Created || !strings.Contains(res.Text(), "todavía no se encendió") {
			t.Errorf("logs sin contenedor = %+v, %v", res, err)
		}
		if _, err := logs("nada"); !isCode(err, "service.not_found") {
			t.Errorf("logs de uno que no existe = %v", err)
		}
		// Compose que cita la contraseña, tampoco.
		f.docker.upErr["postgres"] = composeRejects("no pude con " + password)
		if _, err = f.serviceStart("postgres"); !isCode(err, "service.start_failed") || strings.Contains(err.Error(), password) || !strings.Contains(err.Error(), "no pude con") {
			t.Errorf("compose cita la contraseña = %v", err)
		}
		delete(f.docker.upErr, "postgres")

		// Uno que no llega a estar sano, y el que depende de él.
		f.docker.health["postgres"] = "unhealthy"
		_, err = f.serviceStart()
		if !isCode(err, "service.start_failed") || !strings.Contains(err.Error(), "postgres no quedó listo") || !strings.Contains(err.Error(), "mock no se encendió: necesita postgres") || f.service("mock") != nil {
			t.Errorf("dependencia enferma = %v", err)
		}

		// Apagado el workspace.
		f.docker.containers[0].Running = false
		if _, err := f.serviceStart(); !isCode(err, "workspace.not_running") || !strings.Contains(err.Error(), "yoby open "+f.ws) {
			t.Errorf("apagado = %v", err)
		}
		// Apagar uno que quedó encendido, también con un fragmento que no vale.
		f.declareServices(t, "services: [")
		if res, err := f.serviceStop("postgres"); err != nil || !slices.Equal(res.Services, []string{"postgres"}) || f.serviceRunning("postgres") {
			t.Errorf("stop con el workspace apagado = %+v, %v", res, err)
		}
		if _, err := f.serviceStart(); !isCode(err, "services.invalid") {
			t.Errorf("start con un fragmento inválido = %v", err)
		}
	})
}

// publishForTest deja la contraseña del workspace creada.
func publishForTest(t *testing.T, f *lifecycleFixture) (workspace.ServicesSecret, error) {
	t.Helper()
	port := localTarget{applier: local.NewExecutor()}
	return publishServicesSecret(context.Background(), port, filepath.Dir(filepath.Dir(f.wsDir)), f.wsDir, testWsID(f.ws), true)
}

func TestServiceFollowLogs(t *testing.T) {
	f := newLifecycleFixture(t, false)
	runningServices(t, f, stackFragment, stackImages()...)
	if _, err := f.serviceStart("oracle"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	res, err := serviceLogsAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceLogsOptions{Workspace: f.ws, Service: "oracle"}, &out, f.serviceDeps())
	if err != nil || !res.Created || out.String() != "línea de oracle\n" {
		t.Fatalf("follow = %+v, %q, %v", res, out.String(), err)
	}
}

// «Contraseña generada»: tres archivos con 0600, la misma siempre, y su capa
// se quita con los servicios.
func TestServicesPassword(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("oracle"); err != nil {
			t.Fatal(err)
		}
		first := f.secret(t)
		layer := filepath.Join(f.wsDir, "mise", filepath.FromSlash(workspace.ServicesLayerRel))
		for _, p := range []string{workspace.ServicesSecretPath(f.wsDir), workspace.ServicesFilePath(f.wsDir), layer} {
			info, err := os.Stat(p)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%s = %v, %v", p, info, err)
			}
			if data, _ := os.ReadFile(p); p != workspace.ServicesFilePath(f.wsDir) && !strings.Contains(string(data), first.Password) {
				t.Errorf("%s no lleva la contraseña", p)
			}
		}
		if _, err := f.serviceRestart("oracle"); err != nil {
			t.Fatal(err)
		}
		if f.secret(t) != first {
			t.Error("la contraseña cambió")
		}
		for _, p := range f.docker.ups {
			if strings.Contains(plan.Plan{Steps: []plan.Step{p}}.Steps[0].Describe(), first.Password) {
				t.Error("el paso muestra la contraseña")
			}
		}
	})
}

// «Datos de un servicio»: vaciar.
func TestServiceReset(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		f.docker.health["postgres"] = "healthy"
		if _, err := f.serviceStart("postgres", "oracle"); err != nil {
			t.Fatal(err)
		}
		names := func() []string {
			var out []string
			for _, v := range f.docker.volumes {
				out = append(out, v.Name)
			}
			slices.Sort(out)
			return out
		}
		both := names()
		// Sin terminal ni --yes: dice qué borraría.
		res, err := f.serviceReset("postgres", false)
		if err != nil || res.Reset || !res.Running || len(res.Volumes) != 1 || !strings.Contains(res.Text(), "No se borró nada") || !slices.Equal(names(), both) {
			t.Fatalf("informe = %+v, %v", res, err)
		}
		// En una terminal, un no no borra.
		var asked string
		f.deps.interactive = func() bool { return true }
		f.deps.ask = func(p string) (string, error) { asked = p; return "n", nil }
		if _, err := f.serviceReset("postgres", false); !isCode(err, "service.reset_cancelled") || !strings.Contains(asked, res.Volumes[0]) || !slices.Equal(names(), both) {
			t.Fatalf("no = %v, %q", err, asked)
		}
		f.deps.ask = func(string) (string, error) { return "s", nil }
		before := f.service("postgres").ID
		oracle := f.service("oracle").ID
		res, err = f.serviceReset("postgres", false)
		if err != nil || !res.Reset || !res.Started || f.service("postgres").ID == before || !f.serviceRunning("postgres") || f.service("oracle").ID != oracle || !slices.Equal(names(), both) {
			t.Fatalf("sí = %+v, %v, %v", res, err, names())
		}
		if !slices.Contains(f.docker.steps, plan.KindVolumeRemove) {
			t.Error("no borró el volumen")
		}
		// Apagado queda apagado.
		if _, err := f.serviceStop("oracle"); err != nil {
			t.Fatal(err)
		}
		if res, err = f.serviceReset("oracle", true); err != nil || !res.Reset || res.Started || f.service("oracle") != nil || len(names()) != 1 {
			t.Fatalf("apagado = %+v, %v, %v", res, err, names())
		}
	})
}

func TestServiceResetSharedVolume(t *testing.T) {
	f := newLifecycleFixture(t, false)
	runningServices(t, f, `services:
  a: {image: "a:1", volumes: ["d:/d"]}
  b: {image: "b:1", volumes: ["d:/d"]}
volumes: {d: {}}
`, "a:1", "b:1")
	if _, err := f.serviceStart(); err != nil {
		t.Fatal(err)
	}
	f.docker.steps = nil
	if _, err := f.serviceReset("b", true); !isCode(err, "service.shared_volume") || !strings.Contains(err.Error(), "con a") || len(f.docker.steps) != 0 {
		t.Fatalf("compartido = %v, %v", err, f.docker.steps)
	}
}

// «Datos sin su contraseña»: tampoco cuando el workspace ya tiene otra.
func TestServiceStaleData(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("oracle"); err != nil {
			t.Fatal(err)
		}
		// Un borrado viejo dejó el volumen; el workspace nuevo tiene otra.
		f.docker.containers = f.docker.containers[:1]
		if err := os.Remove(workspace.ServicesSecretPath(f.wsDir)); err != nil {
			t.Fatal(err)
		}
		volume := f.docker.volumes[0].Labels[workspace.LabelServicePassword]
		for range 2 {
			_, err := f.serviceStart("oracle")
			if !isCode(err, "service.start_failed") || !strings.Contains(err.Error(), "yoby service reset "+f.ws+" oracle") || f.service("oracle") != nil {
				t.Fatalf("con datos viejos = %v", err)
			}
		}
		if _, err := f.serviceRestart("oracle"); !isCode(err, "service.start_failed") {
			t.Fatalf("restart con datos viejos = %v", err)
		}
		if f.docker.volumes[0].Labels[workspace.LabelServicePassword] != volume {
			t.Fatal("tocó los datos")
		}
		if s := f.serviceList(t)["oracle"]; !s.StaleData || s.State != workspace.ServiceStopped {
			t.Errorf("list = %+v", s)
		}
		// Uno nuevo sí se enciende, con el archivo sin el viejo.
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatalf("uno nuevo = %v", err)
		}
		if last := f.docker.files[len(f.docker.files)-1]; strings.Contains(last, "oracle") {
			t.Errorf("el archivo nombra al viejo: %s", last)
		}
		if res, err := f.serviceReset("oracle", true); err != nil || !res.Reset {
			t.Fatalf("reset = %+v, %v", res, err)
		}
		if _, err := f.serviceStart("oracle"); err != nil {
			t.Fatalf("después de reset = %v", err)
		}
	})
}

// «Servicios de otra raíz»: ningún comando los toca.
func TestServicesOfAnotherRoot(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		f.docker.volumes = []local.VolumeInfo{{Name: "yoby-1000-" + f.ws + "_pg", Labels: map[string]string{
			workspace.LabelComposeProject: "yoby-1000-" + f.ws, workspace.LabelService: "postgres", workspace.LabelServiceRoot: "otra"}}}
		f.docker.steps = nil
		check := func(name string, err error) {
			t.Helper()
			if !isCode(err, "workspace.foreign_container") || !strings.Contains(err.Error(), "_pg") {
				t.Errorf("%s = %v", name, err)
			}
		}
		_, err := f.serviceStart()
		check("start", err)
		_, err = f.serviceStop()
		check("stop", err)
		_, err = f.serviceReset("postgres", true)
		check("reset", err)
		_, err = f.stop()
		check("workspace stop", err)
		_, err = workspaceDeleteAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceDeleteOptions{Workspace: f.ws, Yes: true}, f.deps)
		if !isCode(err, "workspace.foreign_container") && !isCode(err, "git.identity_missing") {
			t.Errorf("delete = %v", err)
		}
		if len(f.docker.steps) != 0 || len(f.docker.volumes) != 1 {
			t.Errorf("tocó algo: %v", f.docker.steps)
		}
	})
}

// «Apagar mientras un servicio se enciende» y «Exclusión de los servicios».
func TestServiceStartWhileWorkspaceChanges(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, "postgres:17", "mock:1")
		lt := localTarget{workspaceLockBase: f.lockBase()}
		f.docker.onPull = func(string) {
			// La descarga no tiene el workspace ocupado: se puede apagar.
			release, err := lt.LockWorkspace("yoby-1000-" + f.ws)
			if err != nil {
				t.Errorf("la descarga tiene ocupado el workspace: %v", err)
				return
			}
			f.docker.containers[0].Running = false
			release()
		}
		_, err := f.serviceStart("oracle", "postgres")
		if !isCode(err, "workspace.not_running") || !strings.Contains(err.Error(), "se apagó") || f.service("oracle") != nil {
			t.Fatalf("apagado durante la descarga = %v", err)
		}
		if !slices.Equal(f.docker.pulled, []string{"oracle:23"}) {
			t.Errorf("descargas = %v", f.docker.pulled)
		}
	})
}

func TestServiceStartCancelled(t *testing.T) {
	f := newLifecycleFixture(t, false)
	runningServices(t, f, stackFragment, stackImages()...)
	f.docker.health["postgres"] = "starting"
	serviceHealthWait = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err := serviceStartAt(ctx, f.fx.catalogDir, f.fx.localFile, ServiceRunOptions{Workspace: f.ws}, false, f.serviceDeps())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelado = %v", err)
	}
	// Se puede repetir.
	f.docker.containers[1].Health = "healthy"
	if res, err := f.serviceStart(); err != nil || !slices.Equal(res.Services, []string{"mock"}) {
		t.Fatalf("repetir = %+v, %v", res, err)
	}
}

// Una confirmación vale para lo que mostró: un volumen que apareció mientras
// tanto no se borra.
func TestServiceResetOnlyReviewed(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		shown, err := serviceResetAt(context.Background(), f.fx.catalogDir, f.fx.localFile, ServiceResetOptions{Workspace: f.ws, Service: "postgres", JSON: true}, f.serviceDeps())
		if err != nil || len(shown.Volumes) != 1 {
			t.Fatalf("revisión = %+v, %v", shown, err)
		}
		f.deps.interactive = func() bool { return true }
		f.deps.ask = func(string) (string, error) {
			f.declareServices(t, strings.NewReplacer("pg:/", "pg2:/", "  pg:", "  pg2:").Replace(stackFragment))
			_, err := f.serviceRestart("postgres")
			return "s", err
		}
		volumes := func() int { return len(f.docker.volumes) }
		if _, err := f.serviceReset("postgres", false); !isCode(err, "service.reset_changed") || volumes() != 2 {
			t.Fatalf("en la terminal = %v, %+v", err, f.docker.volumes)
		}
		// Desde el control, con lo que mostró su ventana.
		opts := ServiceResetOptions{Workspace: f.ws, Service: "postgres", Yes: true, JSON: true, Reviewed: &shown}
		if _, err := serviceResetAt(context.Background(), f.fx.catalogDir, f.fx.localFile, opts, f.serviceDeps()); !isCode(err, "service.reset_changed") || volumes() != 2 {
			t.Fatalf("en el control = %v, %+v", err, f.docker.volumes)
		}
		// Sin una revisión, --yes borra lo que haya.
		if res, err := f.serviceReset("postgres", true); err != nil || len(res.Volumes) != 2 {
			t.Fatalf("--yes = %+v, %v", res, err)
		}
	})
}

// Sin el archivo de la contraseña, una base que sigue corriendo no sirve a los
// que dependen de ella, y ningún error cita su salida.
func TestServiceLostPasswordRunning(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		f.docker.health["postgres"] = workspace.HealthHealthy
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		old := f.secret(t)
		f.docker.logs["postgres"] = "URL postgres://app:" + old.Password + "@postgres/db"
		if err := os.Remove(workspace.ServicesSecretPath(f.wsDir)); err != nil {
			t.Fatal(err)
		}
		for _, health := range []string{workspace.HealthHealthy, "unhealthy"} {
			for i, c := range f.docker.containers {
				if c.Labels[workspace.LabelComposeService] == "postgres" {
					f.docker.containers[i].Health = health
				}
			}
			_, err := f.serviceStart("mock")
			if !isCode(err, "service.start_failed") || f.serviceRunning("mock") || strings.Contains(err.Error(), old.Password) || !strings.Contains(err.Error(), "yoby service reset "+f.ws+" postgres") {
				t.Fatalf("%s = %v", health, err)
			}
		}
		if !f.serviceRunning("postgres") || !f.serviceList(t)["postgres"].StaleData {
			t.Error("la base tenía que quedar como estaba")
		}
	})
}

// Una dependencia que deja de estar sana mientras se descarga la imagen.
func TestServiceDependencySickAfterPull(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, "postgres:17")
		f.docker.health["postgres"] = workspace.HealthHealthy
		f.docker.onPull = func(image string) {
			for i, c := range f.docker.containers {
				if image == "mock:1" && c.Labels[workspace.LabelComposeService] == "postgres" {
					f.docker.containers[i].Health = "unhealthy"
				}
			}
		}
		if _, err := f.serviceStart("mock"); !isCode(err, "service.start_failed") || !strings.Contains(err.Error(), "ya no está sano") || f.serviceRunning("mock") {
			t.Fatalf("start = %v", err)
		}
		if s := f.serviceList(t)["postgres"]; s.State != workspace.ServiceFailed || !s.Running {
			t.Errorf("con fallas y en marcha = %+v", s)
		}
	})
}

// Un volumen con el nombre que usaría el servicio, pero que no creó yoby, no
// se monta.
func TestServiceForeignVolumeByName(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		f.docker.volumes = []local.VolumeInfo{{Name: "yoby-1000-" + f.ws + "_pg"}}
		if _, err := f.serviceStart("postgres"); !isCode(err, "workspace.foreign_container") || f.service("postgres") != nil {
			t.Fatalf("start = %v", err)
		}
	})
}

// El error de mise al listar las tareas cita su salida sin la contraseña.
func TestTaskListHidesServicesPassword(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		password := f.secret(t).Password
		f.setDocker(func(d *openDeps) {
			d.dockerExec = func(context.Context, string, string, string, map[string]string, ...string) (string, error) {
				return "", &local.CommandError{Op: "docker exec", ExitCode: 1, Output: "mise: valor inválido " + password}
			}
		})
		_, err := taskListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, TaskListOptions{Workspace: f.ws}, f.deps.open)
		e, ok := AsError(err)
		if !ok || e.Code != "task.list_failed" || !strings.Contains(e.Message, "valor inválido") || strings.Contains(e.Message+err.Error(), password) {
			t.Fatalf("error = %v", err)
		}
	})
}

// Si se perdió su archivo no se sabe qué ocultar, y la capa de mise puede
// tenerla todavía: el error queda sin la cita.
func TestTaskListLostServicesPassword(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		password := f.secret(t).Password
		if err := os.Remove(workspace.ServicesSecretPath(f.wsDir)); err != nil {
			t.Fatal(err)
		}
		f.setDocker(func(d *openDeps) {
			d.dockerExec = func(context.Context, string, string, string, map[string]string, ...string) (string, error) {
				return "", &local.CommandError{Op: "docker exec", ExitCode: 1, Output: "mise: valor inválido " + password}
			}
		})
		_, err := taskListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, TaskListOptions{Workspace: f.ws}, f.deps.open)
		if !isCode(err, "task.list_failed") || strings.Contains(err.Error(), password) || !strings.Contains(err.Error(), "falta su archivo") {
			t.Fatalf("error = %v", err)
		}
	})
}

// countingComposer cuenta lo que llega a compose.
type countingComposer struct{ calls int }

func (c *countingComposer) ComposeConfig(context.Context, []byte) ([]byte, error) {
	c.calls++
	return nil, errors.New("compose no tenía que leerlo")
}

func (c *countingComposer) ComposeCheck(context.Context, string, []byte) error {
	c.calls++
	return nil
}

// Un fragmento que nombra otro archivo se rechaza sin que compose lo lea.
func TestServicesNeverReachComposeWithOtherFiles(t *testing.T) {
	for _, fragment := range []string{
		"include: [/etc/otro.yaml]\nservices: {a: {image: x}}\n",
		"services: {a: {image: x, extends: {file: /etc/otro.yaml, service: b}}}\n",
		"services: {a: {image: x, env_file: /etc/otro.env}}\n",
		"services: {a: {image: x}}\nconfigs: {c: {file: /etc/passwd}}\n",
	} {
		var composer countingComposer
		if _, _, err := homologateServices(context.Background(), &composer, []byte(fragment), testWsID("api-fix")); !isCode(err, "services.unsupported") || composer.calls != 0 {
			t.Errorf("%q = %v, %d llamadas", fragment, err, composer.calls)
		}
	}
}

// Sin servicios declarados no queda la capa de la contraseña, tampoco si se
// perdió el archivo de donde salía.
func TestServicesLayerRemovedWithoutSecret(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		layer := filepath.Join(f.wsDir, "mise", workspace.ServicesLayerRel)
		if _, err := os.Stat(layer); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(workspace.ServicesSecretPath(f.wsDir)); err != nil {
			t.Fatal(err)
		}
		f.declareServices(t, "")
		if _, err := f.serviceStart(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(layer); !os.IsNotExist(err) {
			t.Errorf("la capa = %v", err)
		}
	})
}

// «Ver el compose final»: los dos archivos en YAML, sin la contraseña, y lo que
// corre con otra configuración.
func TestServiceConfig(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		config := func() ServiceConfigResult {
			t.Helper()
			res, err := serviceConfigAt(context.Background(), f.fx.catalogDir, f.fx.localFile, f.ws, f.serviceDeps())
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		file := workspace.ComposeFilePath(f.wsDir)
		_ = os.Remove(file)
		if res := config(); len(res.Files) != 1 || res.Files[0].Name != "services.json" || !strings.Contains(strings.Join(res.Warnings, "\n"), "todavía no se abrió") {
			t.Fatalf("sin compose.json = %+v", res)
		}
		if err := os.WriteFile(file, []byte(`{"services":{"workspace":{"init":true,"labels":{"yoby.config":"otra"}}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := f.serviceStart("postgres"); err != nil {
			t.Fatal(err)
		}
		res := config()
		text := res.Text()
		for _, want := range []string{"# compose.json: ", "services:\n  workspace:\n    init: true\n", "\n---\n# services.json: ",
			"POSTGRES_PASSWORD: ${YOBY_PASSWORD}\n", "image: oracle:23", "yoby open " + f.ws + " --recreate"} {
			if !strings.Contains(text, want) {
				t.Errorf("falta %q en:\n%s", want, text)
			}
		}
		if strings.Contains(text, "service restart") {
			t.Errorf("da por desactualizado uno al día:\n%s", text)
		}
		data, err := json.Marshal(res)
		if err != nil || strings.Contains(string(data)+text, f.secret(t).Password) {
			t.Fatalf("muestra la contraseña (%v)", err)
		}
		// Sin cambiar nada: lo declarado se ve aunque no se haya aplicado.
		before := len(f.docker.ups)
		f.declareServices(t, strings.Replace(stackFragment, "expose: [5432]", "expose: [5432]\n    command: [\"-c\", \"fsync=off\"]", 1))
		text = config().Text()
		if !strings.Contains(text, "- fsync=off") || !strings.Contains(text, "yoby service restart "+f.ws+" postgres") || len(f.docker.ups) != before {
			t.Fatalf("desactualizado:\n%s", text)
		}
	})
}
