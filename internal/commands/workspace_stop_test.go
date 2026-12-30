package commands

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// dockerWorld es un Docker falso con los contenedores de los workspaces: lo
// consultan los puertos y lo cambian los pasos del plan.
type dockerWorld struct {
	mu         sync.Mutex
	containers []local.ContainerInfo
	steps      []plan.StepKind
	// fail hace fallar el paso de ese tipo.
	fail map[plan.StepKind]error
	// after corre después de cada paso de Docker.
	after func(plan.StepKind)
	// onExec, si no es nil, recibe cada `docker exec` de un plan.
	onExec func(plan.ExecStep) error
	servicesWorld
}

// add agrega el contenedor de ws, que monta repositories/ de wsDir.
func (d *dockerWorld) add(ws, wsDir string, running bool) {
	d.containers = append(d.containers, local.ContainerInfo{
		ID: "cid-" + ws, ImageID: "exp", Running: running,
		Labels: map[string]string{
			workspace.LabelComposeProject: "yoby-1000-" + ws,
			workspace.LabelComposeService: workspace.ComposeService,
		},
		Mounts: []local.ContainerMount{{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir}},
	})
}

func (d *dockerWorld) find(_ context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []local.ContainerInfo
	for _, c := range d.containers {
		match := true
		for k, v := range labels {
			match = match && c.Labels[k] == v
		}
		if match {
			out = append(out, c)
		}
	}
	return out, nil
}

// Apply cambia los contenedores con los pasos de Docker y aplica de verdad los
// demás.
func (d *dockerWorld) Apply(ctx context.Context, p plan.Plan) error {
	for i, step := range p.Steps {
		d.mu.Lock()
		d.steps = append(d.steps, step.Kind())
		err := d.fail[step.Kind()]
		if err == nil {
			err = d.applyServiceStep(d, step)
		}
		if err == nil {
			switch s := step.(type) {
			case plan.ContainerStopStep:
				for j := range d.containers {
					if d.containers[j].ID == s.Container {
						d.containers[j].Running = false
					}
				}
			case plan.ContainerRemoveStep:
				d.containers = slices.DeleteFunc(d.containers, func(c local.ContainerInfo) bool { return c.ID == s.Container })
			case plan.ExecStep:
				if d.onExec != nil {
					err = d.onExec(s)
				}
			}
		}
		d.mu.Unlock()
		if err != nil {
			return &local.StepError{Index: i, Step: step, Err: err}
		}
		if err := local.NewExecutor().Apply(ctx, dockerless(plan.Plan{Steps: []plan.Step{step}})); err != nil {
			return err
		}
		if d.after != nil {
			d.after(step.Kind())
		}
	}
	return nil
}

// lifecycleFixture es api-fix (o, en remoto, api-remoto) con un Docker falso.
type lifecycleFixture struct {
	fx     openFixture
	deps   lifecycleDeps
	docker *dockerWorld
	ws     string
	wsDir  string
	target string
	// remote es el entorno del target remoto; nil en local.
	remote *remoteOpenEnv
}

// setDocker cambia las dependencias de Docker donde se aplican: en la máquina
// actual o en el yoby del target.
func (f *lifecycleFixture) setDocker(fn func(d *openDeps)) {
	if f.remote != nil {
		f.remote.setDocker(fn)
		return
	}
	fn(&f.deps.open)
}

func newLifecycleFixture(t *testing.T, remote bool) *lifecycleFixture {
	t.Helper()
	f := &lifecycleFixture{docker: &dockerWorld{fail: map[plan.StepKind]error{}}}
	wire := func(d *openDeps) {
		d.dockerFindContainers = f.docker.find
		d.dockerImageDetails = reviewPort().dockerImageDetails
		d.openGitRelay = openInProcessGitRelay
		d.targetApplier = f.docker
	}
	if remote {
		e := newRemoteOpenEnv(t, "", "")
		e.setDocker(wire)
		// Lo que haga el host en Docker sería un error.
		f.fx, f.deps.open, f.wsDir, f.ws, f.target, f.remote = e.fx, e.deps, e.wsDir, "api-fix", "remoto", e
	} else {
		f.fx = setupOpenFixture(t, "", "", "")
		f.deps.open = makeTestDeps(f.fx, nil, nil)
		wire(&f.deps.open)
		f.wsDir, f.ws, f.target = f.fx.wsDir, "api-fix", "laptop"
	}
	f.deps.open.hostApplier = local.NewExecutor()
	f.deps.connect = connectAnyTarget
	f.deps.interactive = func() bool { return false }
	return f
}

func bothLifecycleFixtures(t *testing.T, fn func(t *testing.T, f *lifecycleFixture)) {
	for _, remote := range []bool{false, true} {
		name := "local"
		if remote {
			name = "remoto"
		}
		t.Run(name, func(t *testing.T) { fn(t, newLifecycleFixture(t, remote)) })
	}
}

func (f *lifecycleFixture) stop() (WorkspaceStopResult, error) {
	return workspaceStopAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceStopOptions{Workspace: f.ws}, f.deps)
}

func TestWorkspaceStop(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		// Sin contenedor.
		res, err := f.stop()
		if err != nil || res.Stopped || res.Previous != WorkspaceNotCreated || !strings.Contains(res.Text(), "no tiene contenedor") {
			t.Fatalf("sin contenedor = %+v, %v", res, err)
		}
		// En marcha.
		f.docker.add(f.ws, f.wsDir, true)
		res, err = f.stop()
		if err != nil || !res.Stopped || res.Previous != WorkspaceRunning || res.Target != f.target {
			t.Fatalf("en marcha = %+v, %v", res, err)
		}
		if !strings.Contains(res.Text(), "Se cerraron sus sesiones") {
			t.Errorf("la salida no avisa de las sesiones: %q", res.Text())
		}
		if !slices.Equal(f.docker.steps, []plan.StepKind{plan.KindContainerStop}) || len(f.docker.containers) != 1 || f.docker.containers[0].Running {
			t.Fatalf("Docker = %v, %+v", f.docker.steps, f.docker.containers)
		}
		// Ya apagado: no aplica nada más.
		res, err = f.stop()
		if err != nil || res.Stopped || res.Previous != WorkspaceStopped || len(f.docker.steps) != 1 {
			t.Fatalf("ya apagado = %+v, %v, %v", res, err, f.docker.steps)
		}
	})
}

func TestWorkspaceStopErrors(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		f.docker.add(f.ws, f.wsDir, true)

		f.docker.fail[plan.KindContainerStop] = errors.New("docker stop cid: se negó")
		if _, err := f.stop(); !isCode(err, "workspace.stop_failed") || !strings.Contains(err.Error(), "se negó") {
			t.Fatalf("fallo de Docker = %v", err)
		}
		delete(f.docker.fail, plan.KindContainerStop)

		// Otro comando tiene la exclusión.
		lt := localTarget{workspaceLockBase: f.lockBase()}
		release, err := lt.LockWorkspace("yoby-1000-" + f.ws)
		if err != nil {
			t.Fatal(err)
		}
		f.docker.steps = nil
		if _, err := f.stop(); !isCode(err, "workspace.busy") {
			t.Fatalf("ocupado = %v", err)
		}
		release()

		// Contenedor de otra raíz.
		f.docker.containers = nil
		f.docker.add(f.ws, t.TempDir(), true)
		if _, err := f.stop(); !isCode(err, "workspace.foreign_container") {
			t.Fatalf("ajeno = %v", err)
		}
		if len(f.docker.steps) != 0 || !f.docker.containers[0].Running {
			t.Fatalf("no debía tocar nada: %v", f.docker.steps)
		}

		if _, err := workspaceStopAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceStopOptions{Workspace: "nada"}, f.deps); !isCode(err, "workspace.not_found") {
			t.Fatalf("inexistente = %v", err)
		}
	})
}

// lockBase es la carpeta de candados del target.
func (f *lifecycleFixture) lockBase() string {
	if f.target == "remoto" {
		return filepath.Join(filepath.Dir(f.deps.open.workspaceLockBase), "target-locks")
	}
	return f.deps.open.workspaceLockBase
}

func TestWorkspaceStopDockerDown(t *testing.T) {
	f := newLifecycleFixture(t, false)
	f.deps.open.dockerCheck = func(context.Context) error { return fmt.Errorf("%w: no responde", local.ErrDockerUnavailable) }
	if _, err := f.stop(); !isCode(err, "docker.unavailable") {
		t.Fatalf("error = %v", err)
	}
}

// Apagar cierra las ventanas del workspace en este host: las de kitty por su
// socket y, con Hyprland, las demás de su clase cuyo proceso no tiene otras
// ventanas. También si ya estaba apagado; sin ventanas, no dice nada.
func TestWorkspaceStopClosesWindows(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		rec := &openRecordingApplier{}
		f.deps.open.hostApplier = rec
		res, err := f.stop()
		if err != nil || res.WindowsClosed || len(closeSteps(rec)) != 0 || strings.Contains(res.Text(), "ventanas") {
			t.Fatalf("sin ventanas = %+v, %v, %+v", res, err, rec.plans)
		}

		f.deps.open.runtimeDir = func() string { return "/run/user/1000" }
		f.deps.open.kittySockets = func(dir, ws string) []string {
			if dir != "/run/user/1000/yoby/kitty" || ws != f.ws {
				t.Errorf("sockets de %q en %q", ws, dir)
			}
			return []string{dir + "/" + ws + "-42.sock", dir + "/" + ws + "-43.sock"}
		}
		// La instancia 43 ya no tiene ventanas del workspace: no se toca.
		f.deps.open.kittyClassWindows = func(_ context.Context, binary, socket, class string) ([]int, error) {
			if binary != "/fake/kitty" || class != "dev.yoby.ws-"+f.ws {
				t.Errorf("ventanas de %q en %q con %q", class, socket, binary)
			}
			if strings.HasSuffix(socket, "-43.sock") {
				return nil, nil
			}
			return []int{1, 2}, nil
		}
		f.deps.open.windows = func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{
				{Address: "0x1", Class: "dev.yoby.ws-" + f.ws, PID: 42},
				{Address: "0x2", Class: "dev.yoby.ws-" + f.ws, PID: 77},
				{Address: "0x3", Class: "dev.yoby.ws-otro", PID: 88},
			}, nil
		}
		f.docker.add(f.ws, f.wsDir, true)
		res, err = f.stop()
		if err != nil || !res.Stopped || !res.WindowsClosed || !strings.Contains(res.Text(), "Se cerraron sus ventanas en este host.") {
			t.Fatalf("en marcha = %+v, %v", res, err)
		}
		want := plan.WindowsCloseStep{Binary: "/fake/kitty", Class: "dev.yoby.ws-" + f.ws, Workspace: f.ws, Sockets: []string{"/run/user/1000/yoby/kitty/" + f.ws + "-42.sock"}, PIDs: []int{77}}
		if steps := closeSteps(rec); len(steps) != 1 || fmt.Sprint(steps[0]) != fmt.Sprint(want) {
			t.Fatalf("planes = %+v", rec.plans)
		}

		// Ya apagado: cierra las que quedaron.
		res, err = f.stop()
		if err != nil || res.Stopped || !res.WindowsClosed || len(closeSteps(rec)) != 2 {
			t.Fatalf("ya apagado = %+v, %v", res, err)
		}

		// Una terminal con ventanas del workspace y otras queda, con un aviso;
		// y si no se pudieron listar las ventanas del escritorio, también avisa.
		f.deps.open.windows = func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{{Class: "dev.yoby.ws-" + f.ws, PID: 90}, {Class: "dev.yoby.ws-" + f.ws, PID: 90}}, nil
		}
		res, err = f.stop()
		if err != nil || !res.WindowsClosed || !strings.Contains(res.Text(), "1 terminal(es) con ventanas de "+f.ws+" y otras quedaron abiertas") {
			t.Fatalf("terminal compartida = %+v, %v", res, err)
		}
		f.deps.open.windows = func(context.Context) ([]terminal.Window, error) { return nil, errors.New("hyprctl no respondió") }
		res, err = f.stop()
		if err != nil || !strings.Contains(res.Text(), "no se pudieron listar las ventanas del escritorio: hyprctl no respondió") {
			t.Fatalf("sin listar = %+v, %v", res, err)
		}

		// Si no se pudieron cerrar, avisa y el apagado no falla.
		rec.fn = func(_ context.Context, p plan.Plan) error {
			if len(p.Steps) > 0 && p.Steps[0].Kind() == plan.KindWindowsClose {
				return errors.New("kitty no responde")
			}
			return nil
		}
		res, err = f.stop()
		if err != nil || res.WindowsClosed || !strings.Contains(res.Text(), "no se pudieron cerrar todas las ventanas: kitty no responde") {
			t.Fatalf("con error = %+v, %v", res, err)
		}
	})
}

// closeSteps son los pasos que cierran ventanas entre los planes de rec.
func closeSteps(rec *openRecordingApplier) []plan.Step {
	var out []plan.Step
	for _, p := range rec.plans {
		for _, s := range p.Steps {
			if s.Kind() == plan.KindWindowsClose {
				out = append(out, s)
			}
		}
	}
	return out
}

// «Servicios que quedaron encendidos», «Servicio a pedido encendido» y repetir
// después de un fallo a la mitad.
func TestWorkspaceStopServices(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		runningServices(t, f, stackFragment, stackImages()...)
		if _, err := f.serviceStart("postgres", "oracle"); err != nil {
			t.Fatal(err)
		}
		// Falla al segundo: el workspace queda apagado y un servicio, no.
		stops := 0
		f.docker.after = func(k plan.StepKind) {
			if stops++; k == plan.KindContainerStop && stops == 1 {
				f.docker.fail[plan.KindContainerStop] = errors.New("se negó")
			}
		}
		if _, err := f.stop(); !isCode(err, "workspace.stop_failed") || !f.serviceRunning("oracle") {
			t.Fatalf("fallo a la mitad = %v", err)
		}
		f.docker.after = nil
		delete(f.docker.fail, plan.KindContainerStop)
		res, err := f.stop()
		if err != nil || res.Stopped || res.Previous != WorkspaceStopped || !slices.Equal(res.Services, []string{"oracle", "postgres"}) || !strings.Contains(res.Text(), "Servicios apagados: oracle, postgres.") {
			t.Fatalf("repetir = %+v, %v", res, err)
		}
		if len(f.docker.volumes) != 2 {
			t.Error("apagar tocó los datos")
		}
		// Sin el contenedor del workspace.
		f.docker.containers = f.docker.containers[1:]
		f.docker.containers[0].Running = true
		res, err = f.stop()
		if err != nil || res.Previous != WorkspaceNotCreated || len(res.Services) != 1 {
			t.Fatalf("sin contenedor = %+v, %v", res, err)
		}
	})
}
