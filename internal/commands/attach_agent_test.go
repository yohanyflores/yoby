package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Pruebas del agente SSH en las ventanas con agentes reales, sin Docker ni SSH
// (ADR-0035).

// agentTarget aplica de verdad en el target, sin Docker, y puede fallar o
// correr algo al levantar Compose.
type agentTarget struct {
	*serverApplier
	onCompose  func()
	composeErr error
}

func (a *agentTarget) Apply(ctx context.Context, p plan.Plan) error {
	if hasStep(p, plan.KindComposeUp) {
		if a.onCompose != nil {
			a.onCompose()
		}
		if a.composeErr != nil {
			a.record(p)
			return a.composeErr
		}
	}
	return a.serverApplier.Apply(ctx, p)
}

// planKinds son los pasos de cada plan aplicado, uno por línea.
func (a *serverApplier) planKinds() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var b strings.Builder
	for _, p := range a.plans {
		var kinds []string
		for _, s := range p.Steps {
			kinds = append(kinds, string(s.Kind()))
		}
		fmt.Fprintf(&b, "  %s\n", strings.Join(kinds, " "))
	}
	return b.String()
}

// loadedKeys cuenta los ssh-add de los planes aplicados: cada uno pediría la
// passphrase.
func (a *serverApplier) loadedKeys() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, p := range a.plans {
		for _, s := range p.Steps {
			if s.Kind() == plan.KindAgentAddKey {
				n++
			}
		}
	}
	return n
}

// agentEnv es api-fix en la máquina actual, con su contenedor en marcha y una
// llave real para el perfil cliente.
type agentEnv struct {
	fx     openFixture
	deps   openDeps
	target *agentTarget
	agent  agentPlace
	link   string
}

// newAgentEnv arma el entorno. projectTOML vacío es un proyecto con
// git@github.com:org/api.git ya clonado.
func newAgentEnv(t *testing.T, key, projectTOML string) *agentEnv {
	t.Helper()
	fx := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+key+"\"]\n", projectTOML, "")
	if projectTOML == "" {
		if err := os.MkdirAll(filepath.Join(fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	e := &agentEnv{fx: fx, target: &agentTarget{serverApplier: &serverApplier{real: local.NewExecutor()}}}
	e.deps = makeTestDeps(fx, e.target, nil)
	e.deps.agentIsReady = local.AgentIsReady
	e.deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{projectContainer("cid", true, "healthy")})
	e.agent = e.deps.localAgent(agentDirOf(fx))
	e.link = filepath.Join(e.agent.dir, "agent.sock")
	t.Cleanup(func() { _ = e.agent.stop(context.Background()) })
	return e
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// agentReady dice si el agente de socket está listo; si no se pudo saber, no.
func agentReady(socket string) bool {
	ready, err := local.AgentIsReady(context.Background(), socket)
	return ready && err == nil
}

// sockets son las publicaciones de una carpeta de agentes.
// publishedOrder son las publicaciones que los servidores registraron en
// agent.order.
func publishedOrder(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "agent.order"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return strings.Fields(string(data))
}

func sockets(t *testing.T, dir string) []string {
	t.Helper()
	return slices.DeleteFunc(dirEntries(t, dir), func(name string) bool { return !publishedSocket.MatchString(name) })
}

func clienteKey(t *testing.T) string { t.Helper(); return generateSSHKey(t, t.TempDir(), "cliente") }

// agentKeys son los comentarios de las llaves que ve quien usa socket, como el
// contenedor por SSH_AUTH_SOCK. nil si no responde.
func agentKeys(socket string) []string {
	cmd := exec.Command("ssh-add", "-l")
	cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+socket)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f := strings.Fields(line); len(f) >= 3 {
			names = append(names, f[2])
		}
	}
	return names
}

func requireKeys(t *testing.T, socket, when string) {
	t.Helper()
	if got := agentKeys(socket); !slices.Equal(got, []string{"cliente"}) {
		t.Fatalf("%s: %s da las llaves %q, esperaba solo cliente", when, socket, got)
	}
}

func requireNoAgent(t *testing.T, e *agentEnv, when string) {
	t.Helper()
	if local.AgentIsAlive(context.Background(), e.agent.socket()) {
		t.Fatalf("%s: no debía quedar el agente", when)
	}
	for _, p := range []string{e.agent.socket(), e.link} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: no debía quedar %s: %v", when, p, err)
		}
	}
}

// testWindow es un `yoby attach` en curso: hace de aplicador del host, y su
// sesión dura hasta close.
type testWindow struct {
	real     *local.Executor
	attached chan struct{}
	leave    chan struct{}
	done     chan error
	progress strings.Builder
	once     sync.Once
}

func newTestWindow() *testWindow {
	return &testWindow{real: local.NewExecutor(), attached: make(chan struct{}), leave: make(chan struct{}), done: make(chan error, 1)}
}

func (w *testWindow) session() {
	close(w.attached)
	<-w.leave
}

func (w *testWindow) Apply(ctx context.Context, p plan.Plan) error {
	if hasStep(p, plan.KindAttach) {
		w.session()
		return nil
	}
	return w.real.Apply(ctx, p)
}

// start conecta la ventana y espera a que su sesión empiece.
func (w *testWindow) start(t *testing.T, run func() error) *testWindow {
	t.Helper()
	go func() { w.done <- run() }()
	select {
	case <-w.attached:
	case err := <-w.done:
		t.Fatalf("la ventana terminó antes de conectarse: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("la ventana no se conectó")
	}
	t.Cleanup(func() { w.once.Do(func() { close(w.leave) }) })
	return w
}

// close termina la sesión y espera a que la ventana limpie.
func (w *testWindow) close(t *testing.T) {
	t.Helper()
	w.once.Do(func() { close(w.leave) })
	select {
	case err := <-w.done:
		if err != nil {
			t.Fatalf("la ventana terminó con error: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("la ventana no terminó")
	}
}

// window conecta una ventana a api-fix.
func (e *agentEnv) window(t *testing.T, mark string) *testWindow {
	t.Helper()
	w := newTestWindow()
	deps := e.deps
	deps.hostApplier = w
	return w.start(t, func() error {
		_, err := attachAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix", AgentHandoff: mark, Progress: &w.progress}, deps)
		return err
	})
}

// launcher es el aplicador del host de `open`: lanzar la ventana llama a
// onLaunch con la marca del traspaso.
type launcher struct{ onLaunch func(mark string) }

func (l *launcher) Apply(_ context.Context, p plan.Plan) error {
	if hasStep(p, plan.KindTerminalLaunch) && l.onLaunch != nil {
		l.onLaunch(launchedHandoff(p))
	}
	return nil
}

// open ejecuta `yoby open api-fix`. La ventana que lanza se conecta de verdad
// y se devuelve; nil si open falló.
func (e *agentEnv) open(t *testing.T, opts OpenOptions) (*testWindow, OpenResult, error) {
	t.Helper()
	opts.Workspace = "api-fix"
	var w *testWindow
	deps := e.deps
	deps.hostApplier = &launcher{onLaunch: func(mark string) { w = e.window(t, mark) }}
	res, err := openAt(context.Background(), e.fx.catalogDir, e.fx.localFile, opts, deps)
	return w, res, err
}

func mustOpen(t *testing.T, e *agentEnv, opts OpenOptions) (*testWindow, OpenResult) {
	t.Helper()
	w, res, err := e.open(t, opts)
	if err != nil {
		t.Fatal(err)
	}
	return w, res
}

func agentWarningsOf(warnings []string) []string {
	return slices.DeleteFunc(slices.Clone(warnings), func(w string) bool { return !strings.Contains(w, "agente SSH") })
}

// foreignPublication deja en la carpeta del agente la publicación de una
// ventana de otro host y la pone como vigente. kill la termina.
func foreignPublication(t *testing.T, dir string) (name string, kill func()) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	name = "agent-aaaaaa.sock"
	l, err := net.Listen("unix", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	kill = sync.OnceFunc(func() { _ = l.Close() })
	t.Cleanup(kill)
	_ = os.Remove(filepath.Join(dir, "agent.sock"))
	if err := os.Symlink(name, filepath.Join(dir, "agent.sock")); err != nil {
		t.Fatal(err)
	}
	return name, kill
}

func linkOf(t *testing.T, link string) string {
	t.Helper()
	target, err := os.Readlink(link)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return target
}

// Spec identidades, «Agente del perfil mientras haya ventanas» y «Agente que
// deja yoby open», en la máquina actual.
func TestAgentInLocalWindows(t *testing.T) {
	ctx := context.Background()

	t.Run("Cerrar una de dos ventanas y después la última", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		first, res := mustOpen(t, e, OpenOptions{})
		if got := agentWarningsOf(res.Warnings); len(got) != 0 {
			t.Errorf("avisos = %q", got)
		}
		requireKeys(t, e.link, "con la ventana abierta")
		if target := linkOf(t, e.link); target != "agent-local.sock" {
			t.Errorf("agent.sock -> %q, esperaba un enlace relativo", target)
		}
		second, _ := mustOpen(t, e, OpenOptions{})
		if n := e.target.loadedKeys(); n != 1 {
			t.Errorf("la segunda apertura no debía pedir la passphrase: %d ssh-add", n)
		}
		first.close(t)
		requireKeys(t, e.link, "después de cerrar una")
		second.close(t)
		requireNoAgent(t, e, "después de cerrar la última")
	})

	t.Run("Recrear con una ventana abierta que se cierra durante Compose", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		old, _ := mustOpen(t, e, OpenOptions{})
		e.target.onCompose = func() { e.target.onCompose = nil; old.close(t) }
		w, _ := mustOpen(t, e, OpenOptions{Recreate: true})
		if n := e.target.loadedKeys(); n != 1 {
			t.Errorf("no debía pedir la passphrase: %d ssh-add", n)
		}
		requireKeys(t, e.link, "en la ventana nueva")
		w.close(t)
		requireNoAgent(t, e, "al cerrarla")
	})

	t.Run("Recrear que falla después de cerrar la única ventana: no queda agente", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		old, _ := mustOpen(t, e, OpenOptions{})
		e.target.onCompose = func() { old.close(t) }
		e.target.composeErr = errors.New("compose falló")
		if _, _, err := e.open(t, OpenOptions{Recreate: true}); err == nil {
			t.Fatal("open debía fallar")
		}
		requireNoAgent(t, e, "sin ventanas")
	})

	t.Run("Falla después de clonar: el repositorio queda y el agente no", func(t *testing.T) {
		bare := createBareRepo(t, t.TempDir(), "api")
		e := newAgentEnv(t, clienteKey(t), "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \""+bare+"\"\n")
		duringClone := []string(nil)
		e.target.onApply = func(p plan.Plan) {
			if hasStep(p, plan.KindGitClone) {
				duringClone = agentKeys(e.agent.socket())
				for _, s := range p.Steps {
					if c, ok := s.(plan.GitCloneStep); ok && c.Env["SSH_AUTH_SOCK"] != e.agent.socket() {
						t.Errorf("el clonado debía usar el socket propio: %v", c.Env)
					}
				}
			}
		}
		e.target.composeErr = errors.New("compose falló")
		if _, _, err := e.open(t, OpenOptions{}); err == nil {
			t.Fatal("open debía fallar")
		}
		if !slices.Equal(duringClone, []string{"cliente"}) {
			t.Errorf("durante el clonado el agente tenía %q", duringClone)
		}
		if _, err := os.Stat(filepath.Join(e.fx.wsDir, "repositories", "api")); err != nil {
			t.Errorf("el repositorio clonado se conserva: %v", err)
		}
		requireNoAgent(t, e, "después del fallo")
		if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "yoby-ssh-*")); slices.ContainsFunc(left, func(d string) bool {
			data, _ := os.ReadFile(filepath.Join(d, "config"))
			return strings.Contains(string(data), e.agent.dir)
		}) {
			t.Errorf("no debía quedar el config SSH del clonado: %v", left)
		}
	})

	t.Run("Carga cortada o temporal huérfano: un solo open lo reemplaza", func(t *testing.T) {
		key := clienteKey(t)
		for name, lifetime := range map[string]int{"carga cortada": 0, "temporal huérfano de un create": 900} {
			e := newAgentEnv(t, key, "")
			// Lo que deja un comando que muere con el agente ya arrancado.
			orphan := plan.Plan{Steps: []plan.Step{
				plan.MkdirStep{Path: e.agent.dir, Perm: 0o700},
				plan.AgentStartStep{SocketPath: e.agent.socket(), LifetimeSeconds: lifetime},
			}}
			if lifetime > 0 {
				orphan.Add(plan.AgentAddKeyStep{SocketPath: e.agent.socket(), KeyPath: key})
			}
			if err := local.NewExecutor().Apply(ctx, orphan); err != nil {
				t.Fatal(err)
			}
			before := agentPIDFile(t, e.agent.dir)
			w, _ := mustOpen(t, e, OpenOptions{})
			if after := agentPIDFile(t, e.agent.dir); after == before {
				t.Errorf("%s: debía arrancar otro agente", name)
			}
			if n := e.target.loadedKeys(); n != 1 || !agentReady(e.agent.socket()) {
				t.Errorf("%s: el nuevo debía cargar la llave una vez y quedar listo: %d", name, n)
			}
			requireKeys(t, e.link, name)
			w.close(t)
			requireNoAgent(t, e, name)
		}
	})

	t.Run("Ventana terminada con kill -9: el siguiente open reutiliza y limpia", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		if started, err := e.agent.ensure(ctx, []string{clienteKey(t)}, nil); err != nil || !started {
			t.Fatal(started, err)
		}
		pid := agentPIDFile(t, e.agent.dir)
		_, kill := foreignPublication(t, e.agent.dir)
		kill()
		w, _ := mustOpen(t, e, OpenOptions{})
		// El único ssh-add es el de la preparación de la prueba.
		if agentPIDFile(t, e.agent.dir) != pid || e.target.loadedKeys() != 1 {
			t.Error("debía reutilizar el agente sin pedir la passphrase")
		}
		requireKeys(t, e.link, "después de reabrir")
		if _, err := os.Lstat(filepath.Join(e.agent.dir, "agent-aaaaaa.sock")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía quedar un socket muerto: %v", err)
		}
		w.close(t)
		requireNoAgent(t, e, "al cerrar")
	})

	t.Run("Un open que falla no detiene un agente que ya estaba", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		if _, err := e.agent.ensure(ctx, []string{clienteKey(t)}, nil); err != nil {
			t.Fatal(err)
		}
		e.target.composeErr = errors.New("compose falló")
		if _, _, err := e.open(t, OpenOptions{}); err == nil {
			t.Fatal("open debía fallar")
		}
		if !agentReady(e.agent.socket()) {
			t.Error("un comando no detiene el agente que no arrancó")
		}
	})

	// Un fallo al comprobar el agente no es un agente muerto (sin ssh-add en el
	// PATH, por ejemplo): no se reemplaza el que usa otra ventana.
	t.Run("Agente que no se pudo comprobar: se conserva", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		w, _ := mustOpen(t, e, OpenOptions{})
		pid := agentPIDFile(t, e.agent.dir)
		bin, realPath := t.TempDir(), os.Getenv("PATH")
		for _, name := range []string{"ssh-agent", "ssh-keygen", "git"} {
			src, err := exec.LookPath(name)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(src, filepath.Join(bin, name)); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", bin)
		if _, err := e.agent.ensure(ctx, []string{clienteKeyPath(e)}, nil); err == nil {
			t.Error("ensure debía informar que no pudo comprobarlo")
		}
		if _, err := e.agent.startTemporary(ctx, []string{clienteKeyPath(e)}); err == nil {
			t.Error("la sesión temporal también")
		}
		deps := e.deps
		deps.hostApplier = &launcher{}
		res, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("sin nada que clonar, open sigue: %v", err)
		}
		if got := agentWarningsOf(res.Warnings); len(got) != 1 || !strings.Contains(got[0], "no se pudo comprobar") {
			t.Errorf("avisos = %q", got)
		}
		t.Setenv("PATH", realPath)
		if agentPIDFile(t, e.agent.dir) != pid {
			t.Error("el agente debía ser el mismo")
		}
		requireKeys(t, e.link, "en la primera ventana")
		w.close(t)
		requireNoAgent(t, e, "al cerrarla")
	})

	t.Run("ssh-agent -k que falla al cerrar: el agente termina igual", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		w, _ := mustOpen(t, e, OpenOptions{})
		client, err := net.Dial("unix", e.link)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		bin := t.TempDir()
		writeFixture(t, filepath.Join(bin, "ssh-agent"), "#!/bin/sh\nexit 1\n", 0o700)
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		w.close(t)
		requireNoAgent(t, e, "aunque -k falle")
		_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := client.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("un cliente ya conectado no debía seguir con el agente: %v", err)
		}
	})

	t.Run("Otro workspace del mismo perfil: se abre sin cargar la llave", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		writeCatalog(t, e.fx, map[string]string{"workspaces/web-fix.toml": "id = \"web-fix\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n"})
		wsDir := filepath.Join(e.fx.rootDir, "workspaces", "web-fix")
		if err := os.MkdirAll(filepath.Join(wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		first, _ := mustOpen(t, e, OpenOptions{})
		container := projectContainer("cid-web", true, "healthy")
		container.Labels[workspace.LabelWorkspace] = "web-fix"
		container.Labels[workspace.LabelComposeProject] = "yoby-1000-web-fix"
		container.Mounts = []local.ContainerMount{{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir}}
		second := newTestWindow()
		deps := e.deps
		deps.hostApplier = second
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{container}, nil
		}
		second.start(t, func() error {
			_, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "web-fix", Here: true}, deps)
			return err
		})
		if n := e.target.loadedKeys(); n != 1 {
			t.Errorf("no debía pedir otra vez la passphrase: %d ssh-add", n)
		}
		first.close(t)
		requireKeys(t, e.link, "con la ventana del otro workspace")
		second.close(t)
		requireNoAgent(t, e, "cerradas las dos")
	})

	t.Run("Ventana que no llega a conectarse", func(t *testing.T) {
		setHandoffTimeout(t, 100*time.Millisecond)
		e := newAgentEnv(t, clienteKey(t), "")
		deps := e.deps
		deps.hostApplier = &launcher{onLaunch: func(string) { requireKeys(t, e.link, "al lanzar la ventana") }}
		res, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatal(err)
		}
		if got := agentWarningsOf(res.Warnings); len(got) != 1 || !strings.Contains(got[0], "no se conectó") {
			t.Errorf("avisos = %q", got)
		}
		requireNoAgent(t, e, "vencido el plazo")
	})

	t.Run("--here: al volver, el agente y su publicación quedan retirados", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		w := newTestWindow()
		deps := e.deps
		deps.hostApplier = w
		w.start(t, func() error {
			_, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix", Here: true, Progress: &w.progress}, deps)
			return err
		})
		requireKeys(t, e.link, "durante la sesión")
		w.close(t)
		requireNoAgent(t, e, "al volver")
	})

	t.Run("attach con el contenedor detenido suelta la referencia", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		if _, err := e.agent.ensure(ctx, []string{clienteKey(t)}, nil); err != nil {
			t.Fatal(err)
		}
		deps := e.deps
		deps.hostApplier = newTestWindow()
		deps.dockerFindContainers = findSequence(e.fx.wsDir, []local.ContainerInfo{projectContainer("cid", false, "")})
		_, err := attachAt(ctx, e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "workspace.not_running", CategoryGeneral)
		requireNoAgent(t, e, "era la última")
		if ref := mustHold(t, e.agent); !ref.alone {
			t.Error("no debía quedar la referencia")
		}
	})

	t.Run("Attach sin agente: se conecta con un aviso", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), "")
		w := e.window(t, "")
		if got := w.progress.String(); !strings.Contains(got, "sin el agente SSH de cliente") || !strings.Contains(got, "yoby open api-fix") {
			t.Errorf("aviso = %q", got)
		}
		w.close(t)
	})
}

// clienteKeyPath es la llave que declara el local.toml de e.
func clienteKeyPath(e *agentEnv) string {
	data, _ := os.ReadFile(e.fx.localFile)
	_, rest, _ := strings.Cut(string(data), "keys = [\"")
	key, _, _ := strings.Cut(rest, "\"")
	return key
}

// agentPIDFile es el contenido de agent.pid.
func agentPIDFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "agent.pid"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

// Spec identidades, «Publicación de otro host»: el agente propio y la
// publicación ajena conviven, y se pueden cerrar en cualquier orden.
func TestLocalWindowWithForeignPublication(t *testing.T) {
	for _, foreignFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("se cierra antes la ajena: %v", foreignFirst), func(t *testing.T) {
			e := newAgentEnv(t, clienteKey(t), "")
			foreign, kill := foreignPublication(t, e.agent.dir)
			w, _ := mustOpen(t, e, OpenOptions{})
			if e.target.loadedKeys() != 1 {
				t.Error("debía arrancar el agente propio aunque agent.sock respondiera")
			}
			requireKeys(t, e.link, "la ventana local usa su agente")
			if _, err := os.Lstat(filepath.Join(e.agent.dir, foreign)); err != nil {
				t.Fatalf("la publicación ajena se conserva: %v", err)
			}
			// Como al cerrar la ventana de la laptop: su sesión retira la suya.
			closeForeign := func() {
				p := linkPlan(e.agent.dir, "", foreign)
				p.Add(plan.RemoveStep{Path: filepath.Join(e.agent.dir, foreign)})
				if err := local.NewExecutor().Apply(context.Background(), p); err != nil {
					t.Fatal(err)
				}
				kill()
			}
			if foreignFirst {
				closeForeign()
				requireKeys(t, e.link, "después de cerrar la ajena")
				w.close(t)
			} else {
				w.close(t)
				if target := linkOf(t, e.link); target != foreign {
					t.Errorf("agent.sock -> %q, esperaba la ajena, que sigue viva", target)
				}
				closeForeign()
			}
			requireNoAgent(t, e, "cerradas las dos")
		})
	}
}

// Spec identidades, «Abrir sin poder cargar las llaves».
func TestOpenWithoutUsableKeys(t *testing.T) {
	protected := func(t *testing.T) string {
		key := filepath.Join(t.TempDir(), "cliente")
		if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "secreto-123", "-C", "cliente", "-f", key).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return key
	}
	const https = "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"https://github.com/org/api.git\"\n"
	existing := func(t *testing.T, e *agentEnv) {
		if err := os.MkdirAll(filepath.Join(e.fx.wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(e.fx.rootDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("passphrase sin terminal y sin clonar: código 0 con aviso", func(t *testing.T) {
		e := newAgentEnv(t, protected(t), "")
		w, res := mustOpen(t, e, OpenOptions{})
		if got := agentWarningsOf(res.Warnings); len(got) != 1 || !strings.Contains(strings.ToLower(got[0]), "passphrase") {
			t.Errorf("avisos = %q", got)
		}
		requireNoAgent(t, e, "sin poder cargar la llave")
		w.close(t)
	})

	t.Run("passphrase sin preguntas y sin clonar: falla antes de la ventana", func(t *testing.T) {
		e := newAgentEnv(t, protected(t), "")
		deps := e.deps
		launched := false
		deps.hostApplier = &launcher{onLaunch: func(string) { launched = true }}
		_, err := openAt(WithoutPrompts(context.Background()), e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		requireCode(t, err, "identity.passphrase_required", CategoryGeneral)
		if launched {
			t.Error("no debía abrir la ventana")
		}
		requireNoAgent(t, e, "después del fallo")
		// Sin la marca, lo mismo abre la ventana sin el agente.
		w, res := mustOpen(t, e, OpenOptions{})
		if got := agentWarningsOf(res.Warnings); len(got) != 1 {
			t.Errorf("sin la marca, avisos = %q", got)
		}
		w.close(t)
	})

	t.Run("passphrase sin terminal con un repositorio por clonar: falla", func(t *testing.T) {
		e := newAgentEnv(t, protected(t), "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \""+createBareRepo(t, t.TempDir(), "api")+"\"\n")
		_, _, err := e.open(t, OpenOptions{})
		requireCode(t, err, "identity.passphrase_required", CategoryGeneral)
		requireNoAgent(t, e, "después del fallo")
	})

	t.Run("proyecto solo con HTTPS y sin llaves: sin avisos, ni en open ni en la ventana", func(t *testing.T) {
		e := newAgentEnv(t, clienteKey(t), https)
		existing(t, e)
		if err := os.WriteFile(e.fx.localFile, []byte("this_target = \"laptop\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		w, res := mustOpen(t, e, OpenOptions{})
		if got := agentWarningsOf(res.Warnings); len(got) != 0 {
			t.Errorf("avisos = %q", got)
		}
		if got := w.progress.String(); strings.Contains(got, "agente") {
			t.Errorf("aviso de la ventana = %q", got)
		}
		w.close(t)
	})
}

// publishChildEnv hace que el binario de prueba sea el ssh de una ventana
// remota: reenvía el socket del target al del host y corre, en otro proceso, el
// servidor del protocolo, como sshd. Igual que OpenSSH, no termina mientras
// haya un canal del reenvío abierto.
const publishChildEnv = "YOBY_TEST_PUBLISH_CHILD"

func runPublishChild() int {
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("YOBY_TEST_FORWARD_ARGS")), &args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	remoteSock, localSock, _ := strings.Cut(args[slices.Index(args, "-R")+1], ":")
	if os.Getenv("YOBY_TEST_PUBLISH_REJECT") == "1" {
		fmt.Fprintf(os.Stderr, "Error: remote port forwarding failed for listen path %s\n", remoteSock)
		return 255
	}
	if os.Getenv("YOBY_TEST_PUBLISH_IGNORE_TERM") == "1" {
		signal.Ignore(syscall.SIGTERM)
	}
	ln, err := net.Listen("unix", remoteSock)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 255
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	var channels atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			channels.Add(1)
			go func() {
				defer channels.Add(-1)
				defer c.Close()
				h, err := net.Dial("unix", localSock)
				if err != nil {
					return
				}
				defer h.Close()
				go func() { _, _ = io.Copy(c, h); _ = c.Close() }()
				_, _ = io.Copy(h, c)
			}()
		}
	}()
	srv := exec.Command(os.Args[0], "-test.run=^$")
	srv.Env = append(os.Environ(), serverChildEnv+"=1")
	srv.Stderr = os.Stderr
	in, err := srv.StdinPipe()
	if err != nil {
		return 2
	}
	srv.Stdout = os.Stdout
	if err := srv.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	go func() { _, _ = io.Copy(in, os.Stdin); _ = in.Close() }()
	_ = srv.Wait()
	for channels.Load() > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	return 0
}

// publishRunner arranca ese ssh y recuerda sus argumentos y procesos.
type publishRunner struct {
	lockBase string

	mu   sync.Mutex
	env  []string
	args [][]string
	cmds []*exec.Cmd
}

func (r *publishRunner) Run(context.Context, []string, io.Reader) (remote.Result, error) {
	return remote.Result{}, errors.New("no se usa")
}

func (r *publishRunner) Start(_ context.Context, args []string) (remote.Proc, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(append(os.Environ(), publishChildEnv+"=1", "YOBY_TEST_FORWARD_ARGS="+string(raw), "YOBY_TEST_LOCK_BASE="+r.lockBase), r.env...)
	proc, err := remote.StartProc(cmd)
	if err == nil {
		r.args, r.cmds = append(r.args, args), append(r.cmds, cmd)
	}
	return proc, err
}

func (r *publishRunner) setEnv(env ...string) { r.mu.Lock(); defer r.mu.Unlock(); r.env = env }
func (r *publishRunner) count() int           { r.mu.Lock(); defer r.mu.Unlock(); return len(r.cmds) }

// cut mata el último ssh, como un corte de red ya detectado.
func (r *publishRunner) cut(t *testing.T) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.cmds[len(r.cmds)-1].Process.Kill(); err != nil {
		t.Fatal(err)
	}
}

func fastPublishRetry(t *testing.T) {
	t.Helper()
	first, limit := publishRetryFirst, publishRetryMax
	publishRetryFirst, publishRetryMax = 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { publishRetryFirst, publishRetryMax = first, limit })
}

// remoteAgentEnv es api-fix en un target remoto con su contenedor en marcha,
// una llave real en el host y las publicaciones por publishRunner.
type remoteAgentEnv struct {
	*remoteOpenEnv
	agent agentPlace
	dir   string // carpeta de publicación del target
	link  string
}

func newRemoteAgentEnv(t *testing.T) *remoteAgentEnv {
	t.Helper()
	e := newRemoteOpenEnv(t, "", "")
	if err := os.WriteFile(e.fx.localFile, []byte("this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+clienteKey(t)+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &remoteAgentEnv{remoteOpenEnv: e, dir: filepath.Join(e.rootDir, "user", "ssh-agents", "cliente")}
	r.link = filepath.Join(r.dir, "agent.sock")
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.wsDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.setDocker(func(d *openDeps) {
		d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{projectContainer("cid", true, "healthy")})
	})
	writeFixture(t, filepath.Join(e.targetHome, ".ssh", "known_hosts"), "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5\n", 0o600)
	e.deps.agentIsReady = local.AgentIsReady
	e.deps.hostApplier = newTestWindow()
	r.agent = e.deps.hostAgent(catalogID(t, "cliente"))
	t.Cleanup(func() { _ = r.agent.stop(context.Background()) })
	return r
}

// window conecta una ventana remota a api-fix con el agente que ya hay.
func (e *remoteAgentEnv) window(t *testing.T, mark string) *testWindow {
	t.Helper()
	w := newTestWindow()
	e.sessions <- w.session
	return w.start(t, func() error {
		_, err := attachAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AttachOptions{Workspace: "api-fix", AgentHandoff: mark, Progress: &w.progress}, e.deps)
		return err
	})
}

func (e *remoteAgentEnv) ensureAgent(t *testing.T) {
	t.Helper()
	if _, err := e.agent.ensure(context.Background(), []string{clienteKey(t)}, nil); err != nil {
		t.Fatal(err)
	}
}

// Spec identidades, «Agente en las ventanas de un target remoto», «Cortes de
// la conexión de una ventana remota» y «Ventana remota cerrada».
func TestAgentInRemoteWindows(t *testing.T) {
	ctx := context.Background()

	t.Run("open lanza la ventana, que publica; al cerrarla no queda nada", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		var w *testWindow
		deps := e.deps
		host := local.NewExecutor()
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindTerminalLaunch) {
				w = e.window(t, launchedHandoff(p))
				return nil
			}
			return host.Apply(ctx, p)
		}}
		// Lo que dejó una ventana que terminó de golpe.
		_, kill := foreignPublication(t, e.dir)
		kill()
		res, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatal(err)
		}
		if got := agentWarningsOf(res.Warnings); len(got) != 0 || w.progress.String() != "" {
			t.Errorf("avisos = %q; ventana = %q", got, w.progress.String())
		}
		requireKeys(t, e.link, "en la ventana remota")
		if names := dirEntries(t, e.dir); len(names) != 3 || !slices.ContainsFunc(names, publishedSocket.MatchString) || !slices.Contains(names, "agent.order") {
			t.Errorf("publicaciones = %v", names)
		}
		if len(e.fwd.cmds) != 0 {
			t.Error("sin repositorios por clonar no hay reenvío del clonado")
		}
		w.close(t)
		if names := dirEntries(t, e.dir); len(names) != 0 {
			t.Errorf("después de cerrar quedó %v", names)
		}
		if local.AgentIsAlive(ctx, e.agent.socket()) {
			t.Error("el agente del host debía detenerse")
		}
	})

	t.Run("open que falla detiene el agente del host que arrancó", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = findSequence(e.wsDir, []local.ContainerInfo{projectContainer("cid", true, "healthy")}, nil)
		})
		_, err := e.open(t, OpenOptions{})
		requireCode(t, err, "docker.error", CategoryGeneral)
		if _, err := os.Lstat(e.agent.dir); err != nil {
			t.Fatalf("el agente debía haberse arrancado: %v", err)
		}
		if names := dirEntries(t, e.agent.dir); len(names) != 0 {
			t.Errorf("no debía quedar nada del agente: %v", names)
		}
	})

	t.Run("open con una ruta de publicación demasiado larga: avisa y no arranca el agente", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		long := "~/" + strings.Repeat("r", 90)
		writeCatalog(t, e.fx, map[string]string{"targets/remoto.toml": "id = \"remoto\"\nssh = \"srv-remoto\"\nroot = \"" + long + "\"\n"})
		root := filepath.Join(e.targetHome, long[2:])
		wsDir := filepath.Join(root, "workspaces", "api-fix")
		if err := os.MkdirAll(filepath.Join(wsDir, "repositories", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(root, 0o700); err != nil {
			t.Fatal(err)
		}
		e.setDocker(func(d *openDeps) {
			d.dockerFindContainers = findSequence(wsDir, []local.ContainerInfo{projectContainer("cid", true, "healthy")})
		})
		deps := e.deps
		deps.hostApplier = &launcher{}
		res, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatal(err)
		}
		if got := agentWarningsOf(res.Warnings); len(got) != 1 || !strings.Contains(got[0], "máximo 107") {
			t.Errorf("avisos = %q", got)
		}
		if _, err := os.Lstat(e.agent.socket()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía arrancar un agente que nadie puede usar: %v", err)
		}
	})

	t.Run("Dos ventanas en un servidor", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		e.ensureAgent(t)
		first := e.window(t, "")
		published := linkOf(t, e.link)
		second := e.window(t, "")
		if linkOf(t, e.link) == published {
			t.Error("agent.sock debía pasar a la publicación más reciente")
		}
		second.close(t)
		if got := linkOf(t, e.link); got != published {
			t.Errorf("agent.sock -> %q, esperaba la de la otra ventana, %q", got, published)
		}
		requireKeys(t, e.link, "en la ventana que queda")
		first.close(t)
		if names := dirEntries(t, e.dir); len(names) != 0 {
			t.Errorf("después de cerrar las dos quedó %v", names)
		}
	})

	t.Run("Corte: se reabre con otro socket, sin passphrase ni salida", func(t *testing.T) {
		fastPublishRetry(t)
		e := newRemoteAgentEnv(t)
		e.ensureAgent(t)
		pid := agentPIDFile(t, e.agent.dir)
		w := e.window(t, "")
		before := linkOf(t, e.link)
		e.pub.cut(t)
		waitFor(t, "la ventana vuelva a publicar", func() bool {
			got := linkOf(t, e.link)
			return got != "" && got != before && len(agentKeys(e.link)) == 1
		})
		if agentPIDFile(t, e.agent.dir) != pid {
			t.Error("el agente del host es el mismo")
		}
		if w.progress.String() != "" {
			t.Errorf("con la terminal conectada no se escribe nada: %q", w.progress.String())
		}
		w.close(t)
		if names := dirEntries(t, e.dir); len(names) != 0 {
			t.Errorf("después de cerrar quedó %v", names)
		}
	})

	t.Run("Agente del host muerto: espera a que vuelva", func(t *testing.T) {
		fastPublishRetry(t)
		e := newRemoteAgentEnv(t)
		e.ensureAgent(t)
		w := e.window(t, "")
		if err := e.agent.stop(ctx); err != nil {
			t.Fatal(err)
		}
		e.pub.cut(t)
		time.Sleep(200 * time.Millisecond)
		if n := e.pub.count(); n != 1 {
			t.Errorf("sin agente no debía conectarse: %d conexiones", n)
		}
		e.ensureAgent(t)
		waitFor(t, "la ventana vuelva a publicar", func() bool { return len(agentKeys(e.link)) == 1 })
		w.close(t)
	})

	t.Run("Reenvío que no se puede abrir: se conecta con un aviso y no reintenta", func(t *testing.T) {
		fastPublishRetry(t)
		e := newRemoteAgentEnv(t)
		e.ensureAgent(t)
		e.pub.setEnv("YOBY_TEST_PUBLISH_REJECT=1")
		w := e.window(t, "")
		if got := w.progress.String(); !strings.Contains(got, "sin el agente SSH de cliente") || !strings.Contains(got, "remote port forwarding failed") {
			t.Errorf("aviso = %q", got)
		}
		time.Sleep(200 * time.Millisecond)
		if n := e.pub.count(); n != 1 {
			t.Errorf("no debía reintentar: %d conexiones", n)
		}
		w.close(t)
		if local.AgentIsAlive(ctx, e.agent.socket()) {
			t.Error("la referencia se suelta igual, y era la última")
		}
	})

	t.Run("Attach sin agente", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		w := e.window(t, "")
		if got := w.progress.String(); !strings.Contains(got, "yoby open api-fix") {
			t.Errorf("aviso = %q", got)
		}
		if e.pub.count() != 0 {
			t.Error("sin agente no debía publicar")
		}
		w.close(t)
	})

	// La sugerencia del aviso, seguida desde otra terminal del mismo host.
	t.Run("Attach sin agente y después un open: la primera ventana también lo publica", func(t *testing.T) {
		prev := publishWaitPoll
		publishWaitPoll = 20 * time.Millisecond
		t.Cleanup(func() { publishWaitPoll = prev })
		e := newRemoteAgentEnv(t)
		first := e.window(t, "")
		second := newTestWindow()
		e.sessions <- second.session
		second.start(t, func() error {
			_, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix", Here: true, Progress: &second.progress}, e.deps)
			return err
		})
		// Registradas en agent.order, no solo con el socket: uno que todavía
		// conecta ya responde, y si la ventana cierra entonces nadie lo retira.
		waitFor(t, "las dos ventanas publiquen", func() bool {
			return e.pub.count() == 2 && len(sockets(t, e.dir)) == 2 && len(publishedOrder(t, e.dir)) == 2
		})
		second.close(t)
		requireKeys(t, e.link, "en la primera, cerrada la segunda")
		first.close(t)
		if names := dirEntries(t, e.dir); len(names) != 0 {
			t.Errorf("después de cerrar las dos quedó %v", names)
		}
		if local.AgentIsAlive(ctx, e.agent.socket()) {
			t.Error("el agente del host debía detenerse")
		}
	})

	// Un `create` del propio servidor, cortado después de cargar su llave.
	t.Run("Temporal huérfano en el servidor: nunca se publica", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		orphan := filepath.Join(e.dir, "agent-local.sock")
		other := generateSSHKey(t, t.TempDir(), "del-servidor")
		if err := local.NewExecutor().Apply(ctx, plan.Plan{Steps: []plan.Step{
			plan.AgentStartStep{SocketPath: orphan, LifetimeSeconds: 900}, plan.AgentAddKeyStep{SocketPath: orphan, KeyPath: other},
		}}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = local.NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{plan.AgentStopStep{SocketPath: orphan, ByPID: true}}})
		})
		var w *testWindow
		deps := e.deps
		host := local.NewExecutor()
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindTerminalLaunch) {
				if got := linkOf(t, e.link); got != "" {
					t.Errorf("la limpieza de open publicó el huérfano: %q", got)
				}
				w = e.window(t, launchedHandoff(p))
				return nil
			}
			return host.Apply(ctx, p)
		}}
		if _, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatal(err)
		}
		requireKeys(t, e.link, "en la ventana")
		w.close(t)
		if got := linkOf(t, e.link); got != "" {
			t.Errorf("al retirar la ventana, agent.sock -> %q", got)
		}
		if !local.AgentIsAlive(ctx, orphan) {
			t.Error("el agente ajeno no se toca")
		}
	})

	t.Run("Cliente del agente con la conexión abierta", func(t *testing.T) {
		for name, env := range map[string][]string{"termina con SIGTERM": nil, "ignora SIGTERM": {"YOBY_TEST_PUBLISH_IGNORE_TERM=1"}} {
			t.Run(name, func(t *testing.T) {
				e := newRemoteAgentEnv(t)
				e.ensureAgent(t)
				e.pub.setEnv(env...)
				w := e.window(t, "")
				client, err := net.Dial("unix", e.link)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				start := time.Now()
				w.close(t)
				if d := time.Since(start); d >= 5*time.Second {
					t.Errorf("el cierre tardó %v", d)
				}
				_ = client.SetReadDeadline(time.Now().Add(time.Second))
				if _, err := client.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
					t.Errorf("la conexión debía cortarse: %v", err)
				}
				if ref := mustHold(t, e.agent); !ref.alone {
					t.Error("la referencia debía soltarse")
				}
				if local.AgentIsAlive(ctx, e.agent.socket()) {
					t.Error("el agente del host debía detenerse")
				}
			})
		}
	})

	// La publicación es por target; el proceso del agente, por máquina.
	t.Run("Dos servidores con el mismo perfil", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		e.ensureAgent(t)
		other := filepath.Join(filepath.Dir(e.dir), "otro-target")
		if err := os.Mkdir(other, 0o700); err != nil {
			t.Fatal(err)
		}
		open := func(dir string) *agentWindow {
			rt := connectRemote(t, e.port).port
			rt.publishRunner = e.pub
			w := beginAgentWindow(ctx, e.agent, "")
			if err := w.publish(ctx, rt, dir); err != nil {
				t.Fatal(err)
			}
			return w
		}
		first, second := open(e.dir), open(other)
		requireKeys(t, filepath.Join(other, "agent.sock"), "en el otro servidor")
		first.end()
		if names := dirEntries(t, e.dir); len(names) != 0 {
			t.Errorf("en el primero ya no debía estar publicado: %v", names)
		}
		requireKeys(t, filepath.Join(other, "agent.sock"), "después de cerrar la del primero")
		second.end()
		if local.AgentIsAlive(ctx, e.agent.socket()) {
			t.Error("con la última ventana, el agente se detiene")
		}
	})

	t.Run("Ruta de la publicación demasiado larga", func(t *testing.T) {
		e := newRemoteAgentEnv(t)
		e.ensureAgent(t)
		w := beginAgentWindow(ctx, e.agent, "")
		defer w.end()
		rt := connectRemote(t, e.port).port
		rt.publishRunner = e.pub
		dir := "/srv/" + strings.Repeat("r", 85)
		err := w.publish(ctx, rt, dir)
		if err == nil || !strings.Contains(err.Error(), "107") || !strings.Contains(err.Error(), dir) {
			t.Fatalf("err = %v", err)
		}
		if e.pub.count() != 0 {
			t.Error("no debía conectarse")
		}
	})
}

// configuredSSH es el ssh real de una ventana con un archivo de configuración
// propio.
type configuredSSH struct {
	remote.WindowRunner
	config string
}

func (r configuredSSH) Start(ctx context.Context, args []string) (remote.Proc, error) {
	return r.WindowRunner.Start(ctx, append([]string{"-F", r.config}, args...))
}

// startTestSSHD levanta un sshd propio, sin privilegios y solo en 127.0.0.1,
// con sus llaves en dir. Devuelve la configuración de un cliente que entra como
// el usuario actual con el alias srv.
func startTestSSHD(t *testing.T, dir string) (config string) {
	t.Helper()
	bin, err := exec.LookPath("sshd")
	if err != nil {
		for _, p := range []string{"/usr/sbin/sshd", "/usr/bin/sshd"} {
			if _, err := os.Stat(p); err == nil {
				bin = p
			}
		}
	}
	if bin == "" {
		t.Skip("no se encontró sshd")
	}
	hostKey, login := generateSSHKey(t, dir, "host"), generateSSHKey(t, dir, "login")
	hostPub, err := os.ReadFile(hostKey + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	writeFixture(t, filepath.Join(dir, "sshd_config"), fmt.Sprintf("Port %d\nListenAddress 127.0.0.1\nHostKey %s\nPidFile none\nAuthorizedKeysFile %s.pub\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nUsePAM no\nStrictModes no\n", port, hostKey, login), 0o600)
	writeFixture(t, filepath.Join(dir, "known_hosts"), fmt.Sprintf("[127.0.0.1]:%d %s", port, hostPub), 0o600)
	config = filepath.Join(dir, "ssh_config")
	writeFixture(t, config, fmt.Sprintf("Host srv\n  HostName 127.0.0.1\n  Port %d\n  IdentityFile %s\n  IdentitiesOnly yes\n  IdentityAgent none\n  UserKnownHostsFile %s\n  GlobalKnownHostsFile none\n", port, login, filepath.Join(dir, "known_hosts")), 0o600)
	cmd := exec.Command(bin, "-D", "-e", "-f", filepath.Join(dir, "sshd_config"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	waitFor(t, "sshd escuche", func() bool {
		c, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	})
	return config
}

// La publicación de una ventana con OpenSSH de verdad en las dos puntas: lo que
// los dobles suponen de `ssh -R`, del corte y de un canal abierto al cerrar.
func TestIntegrationAgentPublicationOpenSSH(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	fastPublishRetry(t)
	ctx := context.Background()
	base, err := os.MkdirTemp("", "yb-os-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	config := startTestSSHD(t, filepath.Join(base, "sshd"))
	bin := filepath.Join(base, "yoby")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/yoby")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilar yoby: %v\n%s", err, out)
	}
	fingerprint, err := remote.FileFingerprint(bin)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "agents")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "agent.sock")

	a := hostAgentTest(t)
	if _, err := a.ensure(ctx, []string{clienteKey(t)}, nil); err != nil {
		t.Fatal(err)
	}
	rt := connectRemoteAs(t, localTarget{}, fingerprint).port
	rt.copyPath, rt.publishRunner = bin, configuredSSH{config: config}
	w := beginAgentWindow(ctx, a, "")
	if err := w.publish(ctx, rt, dir); err != nil {
		t.Fatal(err)
	}
	requireKeys(t, link, "por OpenSSH")

	before := linkOf(t, link)
	if out, err := exec.Command("pkill", "-KILL", "-f", "[s]sh -F "+config+" ").CombinedOutput(); err != nil {
		t.Fatalf("cortar el ssh de la ventana: %v\n%s", err, out)
	}
	waitFor(t, "la ventana vuelva a publicar", func() bool {
		got := linkOf(t, link)
		return got != "" && got != before && len(agentKeys(link)) == 1
	})

	client, err := net.Dial("unix", link)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	// Un pedido real (SSH_AGENTC_REQUEST_IDENTITIES), para que el canal quede
	// abierto de punta a punta.
	if _, err := client.Write([]byte{0, 0, 0, 1, 11}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(client, make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	w.end()
	if d := time.Since(start); d >= 5*time.Second {
		t.Errorf("el cierre tardó %v", d)
	}
	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.Copy(io.Discard, client); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("la conexión abierta debía cortarse")
	}
	waitFor(t, "el target quede sin publicaciones", func() bool { return len(dirEntries(t, dir)) == 0 })
	if local.AgentIsAlive(ctx, a.socket()) {
		t.Error("el agente del host debía detenerse")
	}
}

// Spec identidades, «Dos clonados del mismo perfil a la vez»: dos `open` en
// servidores distintos comparten el agente del host, clonan a la vez y lo
// detienen al cerrar la última ventana.
func TestTwoRemoteOpensCloneAtOnce(t *testing.T) {
	ctx := context.Background()
	bare := createBareRepo(t, t.TempDir(), "api")
	e := newRemoteOpenEnv(t, "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \""+bare+"\"\n", "")
	if err := os.WriteFile(e.fx.localFile, []byte("this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+clienteKey(t)+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, e.fx, map[string]string{
		"targets/otro.toml":       "id = \"otro\"\nssh = \"srv-otro\"\nroot = \"~/yoby\"\n",
		"workspaces/web-fix.toml": "id = \"web-fix\"\nproject = \"api\"\ntarget = \"otro\"\nidentity = \"cliente\"\n",
	})

	// Cada servidor tiene su home, sus candados y su contenedor. El clon de cada
	// uno espera a que el otro también haya llegado al suyo.
	agent := e.deps.hostAgent(catalogID(t, "cliente"))
	agent.applier = local.NewExecutor()
	t.Cleanup(func() { _ = agent.stop(context.Background()) })
	var cloning sync.WaitGroup
	cloning.Add(2)
	type server struct {
		ws, home string
		port     *hookPort
	}
	servers := map[string]server{}
	for alias, ws := range map[string]string{"srv-remoto": "api-fix", "srv-otro": "web-fix"} {
		home, err := os.MkdirTemp("", "yb-two-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(home) })
		wsDir := filepath.Join(home, "yoby", "workspaces", ws)
		container := projectContainer("cid-"+ws, true, "healthy")
		container.Labels[workspace.LabelWorkspace] = ws
		container.Labels[workspace.LabelComposeProject] = "yoby-1000-" + ws
		container.Mounts = []local.ContainerMount{{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir}}
		deps := makeTestDeps(e.fx, &serverApplier{real: local.NewExecutor()}, nil)
		deps.workspaceLockBase = filepath.Join(home, "locks")
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{container}, nil
		}
		lt := deps.localTarget()
		lt.info = targetInfo{OS: e.port.info.OS, Arch: e.port.info.Arch, UID: 1000, GID: 1000, Home: home}
		servers[alias] = server{ws: ws, home: home, port: &hookPort{localTarget: lt, beforeClone: func(context.Context) error {
			cloning.Done()
			both := make(chan struct{})
			go func() { cloning.Wait(); close(both) }()
			select {
			case <-both:
			case <-time.After(10 * time.Second):
				return errors.New("los dos clonados no se solaparon")
			}
			if got := agentKeys(agent.socket()); !slices.Equal(got, []string{"cliente"}) {
				return fmt.Errorf("durante el clonado, el agente del host tenía %q", got)
			}
			return nil
		}}}
	}
	remoteDial = func(_ context.Context, r target.Resolved) (*remoteTarget, error) {
		conn := connectRemote(t, servers[r.SSH].port)
		rt := conn.port
		rt.alias, rt.copyPath, rt.runner = r.SSH, "/copia", &forwardRunner{}
		rt.closeConn = sync.OnceValue(func() error { _ = conn.toSrv.Close(); <-conn.done; return nil })
		return rt, nil
	}

	host := &serverApplier{real: local.NewExecutor()}
	windows := make(chan *agentWindow, 2)
	results := make(chan error, 2)
	for _, srv := range servers {
		deps := e.deps
		deps.agentIsReady = local.AgentIsReady
		deps.hostApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if hasStep(p, plan.KindTerminalLaunch) {
				windows <- beginAgentWindow(ctx, agent, launchedHandoff(p))
				return nil
			}
			return host.Apply(ctx, p)
		}}
		go func() {
			res, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: srv.ws}, deps)
			if err == nil && !slices.Equal(res.ClonedRepos, []string{"api"}) {
				err = fmt.Errorf("%s clonó %v", srv.ws, res.ClonedRepos)
			}
			results <- err
		}()
	}
	for range servers {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if n := host.loadedKeys(); n != 1 {
		t.Errorf("los dos comparten el agente: %d ssh-add", n)
	}
	for _, srv := range servers {
		if _, err := os.Stat(filepath.Join(srv.home, "yoby", "workspaces", srv.ws, "repositories", "api", "README.md")); err != nil {
			t.Errorf("%s debía quedar clonado: %v", srv.ws, err)
		}
	}
	if err := (<-windows).end(); err != nil || !agentReady(agent.socket()) {
		t.Errorf("cerrar una ventana no detiene el agente de la otra: %v", err)
	}
	if err := (<-windows).end(); err != nil || local.AgentIsAlive(ctx, agent.socket()) {
		t.Errorf("cerradas las dos, no debía quedar el agente: %v", err)
	}
}
