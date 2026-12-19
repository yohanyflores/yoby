package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// remoteConn es un servidor del target en el mismo proceso, con el puerto
// remoto que habla con él por tuberías.
type remoteConn struct {
	port    *remoteTarget
	toSrv   *io.PipeWriter // lo que escribe el cliente
	fromSrv *io.PipeReader // lo que lee el cliente
	srvOut  *io.PipeWriter
	done    chan struct{} // se cierra cuando el servidor termina
}

// cut corta la conexión en los dos sentidos, como un SSH que muere.
func (c *remoteConn) cut() {
	_ = c.toSrv.Close()
	_ = c.srvOut.Close()
	_ = c.fromSrv.Close()
}

func connectRemote(t *testing.T, port targetPort) *remoteConn {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	c := &remoteConn{toSrv: cw, fromSrv: cr, srvOut: sw, done: make(chan struct{})}
	go func() {
		_ = serveTarget(context.Background(), sr, sw, port, "huella")
		_ = sw.Close()
		close(c.done)
	}()
	client, err := remote.NewClient(cr, cw)
	if err != nil {
		t.Fatal(err)
	}
	c.port = newRemoteTarget("srv", client, func() string { return "diagnóstico de ssh" })
	t.Cleanup(func() {
		_ = cw.Close()
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			t.Error("el servidor no terminó al cerrar la conexión")
		}
	})
	return c
}

func writeFixture(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

// requireSame compara lo que devuelve el puerto local con lo que llega por
// el servidor, y exige que no esté vacío: una observación vacía no prueba la
// serialización.
func requireSame(t *testing.T, name string, local, remote any, localErr, remoteErr error) {
	t.Helper()
	if localErr != nil || remoteErr != nil {
		t.Fatalf("%s: local = %v, remoto = %v", name, localErr, remoteErr)
	}
	if reflect.ValueOf(local).IsZero() {
		t.Fatalf("%s: la observación local está vacía; el fixture no la ejercita", name)
	}
	if !reflect.DeepEqual(local, remote) {
		t.Fatalf("%s:\n local  = %#v\n remoto = %#v", name, local, remote)
	}
}

func TestTargetServerRoundTrip(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "yoby")
	ws, err := catalog.ParseID("ws")
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(root, "workspaces", "ws")
	writeFixture(t, filepath.Join(root, "user", "profile", "mise", "config.toml"), "[tools]\n", 0o600)
	writeFixture(t, filepath.Join(wsDir, "repositories", "app", "mise.toml"), "[tasks]\n", 0o644)
	writeFixture(t, filepath.Join(wsDir, "repositories", "app", ".git", "config"), "[core]\n\trepositoryformatversion = 1\n[extensions]\n\trelativeWorktrees = true\n", 0o644)
	if err := os.MkdirAll(filepath.Join(wsDir, "repositories", "app", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(wsDir, "mise", "imported", "task-0123456789abcdef"), "x", 0o600)
	writeFixture(t, filepath.Join(wsDir, ".yoby", "experience.json"), `{"ref":"img"}`, 0o600)
	layout := agent.Layout{Dir: filepath.Join(root, "user", "agents")}
	writeFixture(t, filepath.Join(layout.ReleaseDir("claude", 1), agent.VersionFile), "1.2.3\n", 0o600)
	writeFixture(t, filepath.Join(layout.ReleaseDir("claude", 1), ".yoby-version-output"), "1.2.3 (Claude Code)\n", 0o600)
	if err := os.Symlink("releases/1", layout.Current("claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(layout.NodeRelease(1), "installs", agent.NodeID, "22.1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("1/installs/node/22.1.0", layout.NodeCurrent()); err != nil {
		t.Fatal(err)
	}
	origin := filepath.Join(home, "origen")
	if err := os.MkdirAll(origin, 0o755); err != nil {
		t.Fatal(err)
	}

	var applied []plan.Step
	lt := localTarget{
		info:              targetInfo{OS: "linux", Arch: "amd64", UID: 1000, GID: 1000, Home: home},
		workspaceLockBase: filepath.Join(t.TempDir(), "yoby-locks"),
		applier: applierFunc(func(ctx context.Context, p plan.Plan) error {
			applied = p.Steps
			if observe := local.ClonedBranchObserver(ctx); observe != nil {
				observe("app", "main")
			}
			return nil
		}),
		dockerCheck:        func(context.Context) error { return nil },
		dockerCheckCompose: func(context.Context) error { return nil },
		dockerInspectImage: func(_ context.Context, ref string) (string, error) { return "sha256:" + ref, nil },
		dockerImageDetails: func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{"a": "b"}, RepoDigests: []string{"img@sha256:1"}}, nil
		},
		dockerReadImageFile: func(_ context.Context, ref, file string) ([]byte, error) { return []byte(ref + ":" + file), nil },
		dockerFind: func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{ID: "c1", ImageID: "i1", Running: true, Labels: map[string]string{"k": "v"},
				Mounts: []local.ContainerMount{{Type: "bind", Source: "/a", Destination: "/b", RW: true}}}}, nil
		},
		dockerExec: func(_ context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
			return container + user + workDir + env["K"] + args[0], nil
		},
	}
	conn := connectRemote(t, lt)
	rt := conn.port
	ctx := context.Background()

	if rt.Info() != lt.Info() || rt.TempDir() != lt.TempDir() {
		t.Fatalf("saludo: %+v %q, esperaba %+v %q", rt.Info(), rt.TempDir(), lt.Info(), lt.TempDir())
	}

	branches := map[string]string{}
	applyCtx := local.WithClonedBranchObserver(ctx, func(repo, branch string) { branches[repo] = branch })
	if err := rt.Apply(applyCtx, plan.Plan{Steps: []plan.Step{plan.MkdirStep{Path: "/x", Perm: 0o700}}}); err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] != (plan.MkdirStep{Path: "/x", Perm: 0o700}) || branches["app"] != "main" {
		t.Fatalf("apply: pasos %#v, ramas %v", applied, branches)
	}

	{
		l, le := lt.DockerInspectImageID(ctx, "img")
		r, re := rt.DockerInspectImageID(ctx, "img")
		requireSame(t, "DockerInspectImageID", l, r, le, re)
	}
	{
		l, le := lt.DockerImageDetails(ctx, "img")
		r, re := rt.DockerImageDetails(ctx, "img")
		requireSame(t, "DockerImageDetails", l, r, le, re)
	}
	{
		l, le := lt.DockerReadImageFile(ctx, "img", "/f")
		r, re := rt.DockerReadImageFile(ctx, "img", "/f")
		requireSame(t, "DockerReadImageFile", l, r, le, re)
	}
	{
		l, le := lt.DockerFindContainers(ctx, map[string]string{"k": "v"})
		r, re := rt.DockerFindContainers(ctx, map[string]string{"k": "v"})
		requireSame(t, "DockerFindContainers", l, r, le, re)
	}
	{
		l, le := lt.DockerExec(ctx, "c", "u", "/w", map[string]string{"K": "v"}, "ls")
		r, re := rt.DockerExec(ctx, "c", "u", "/w", map[string]string{"K": "v"}, "ls")
		requireSame(t, "DockerExec", l, r, le, re)
	}
	if err := rt.DockerCheck(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.DockerCheckCompose(ctx); err != nil {
		t.Fatal(err)
	}
	{
		l, le := lt.Stat(root)
		r, re := rt.Stat(root)
		requireSame(t, "Stat", l, r, le, re)
	}
	if err := rt.CheckWorkspacePaths(root, ws); err != nil {
		t.Fatal(err)
	}
	{
		l, le := lt.ObserveTarget(root, wsDir)
		r, re := rt.ObserveTarget(root, wsDir)
		requireSame(t, "ObserveTarget", l, r, le, re)
	}
	{
		l, le := lt.ObserveForOpen(root, wsDir, []string{"app", "falta"})
		r, re := rt.ObserveForOpen(root, wsDir, []string{"app", "falta"})
		requireSame(t, "ObserveForOpen", l, r, le, re)
	}
	{
		l, le := lt.ObserveProfile(root)
		r, re := rt.ObserveProfile(root)
		requireSame(t, "ObserveProfile", l, r, le, re)
	}
	{
		l, le := lt.ObserveImportedDir(root, ws)
		r, re := rt.ObserveImportedDir(root, ws)
		requireSame(t, "ObserveImportedDir", l, r, le, re)
	}
	{
		l, le := lt.ObserveReposFormat(root, ws)
		r, re := rt.ObserveReposFormat(root, ws)
		requireSame(t, "ObserveReposFormat", l, r, le, re)
	}
	{
		l, le := lt.CheckoutReadFile(root, ws, "app", "mise.toml")
		r, re := rt.CheckoutReadFile(root, ws, "app", "mise.toml")
		requireSame(t, "CheckoutReadFile", l, r, le, re)
	}
	if err := rt.CheckoutCheckDir(root, ws, "app", "tasks"); err != nil {
		t.Fatal(err)
	}
	{
		l, le := lt.ExperienceDir(wsDir)
		r, re := rt.ExperienceDir(wsDir)
		requireSame(t, "ExperienceDir", l, r, le, re)
	}
	{
		l, le := lt.ReadExperienceRecord(wsDir)
		r, re := rt.ReadExperienceRecord(wsDir)
		requireSame(t, "ReadExperienceRecord", l, r, le, re)
	}
	lok, lerr := lt.MountMatches(wsDir, wsDir)
	rok, rerr := rt.MountMatches(wsDir, wsDir)
	if !lok || !rok || lerr != nil || rerr != nil {
		t.Fatal("MountMatches no coincide con la misma carpeta")
	}
	{
		ld, lk, le := lt.DirIdentity(wsDir)
		rd, rk, re := rt.DirIdentity(wsDir)
		requireSame(t, "DirIdentity", ld, rd, le, re)
		if lk != rk {
			t.Fatalf("DirIdentity: conocida local %v, remota %v", lk, rk)
		}
	}
	{
		l, le := lt.ObserveAgent(layout, "claude")
		r, re := rt.ObserveAgent(layout, "claude")
		requireSame(t, "ObserveAgent", l, r, le, re)
	}
	{
		l, le := lt.ObserveNode(layout)
		r, re := rt.ObserveNode(layout)
		requireSame(t, "ObserveNode", l, r, le, re)
	}
	{
		l, le := lt.ReadVersionOutput(layout, "claude", 1)
		r, re := rt.ReadVersionOutput(layout, "claude", 1)
		requireSame(t, "ReadVersionOutput", l, r, le, re)
	}
	{
		l, le := lt.ReadNodeVersion(layout, 1)
		r, re := rt.ReadNodeVersion(layout, 1)
		requireSame(t, "ReadNodeVersion", l, r, le, re)
	}
	writeFixture(t, filepath.Join(root, "yoby.toml"), "format = 1\n", 0o600)
	{
		l, le := lt.ReadRootFormat(root)
		r, re := rt.ReadRootFormat(root)
		requireSame(t, "ReadRootFormat", l, r, le, re)
		if missing, err := rt.ReadRootFormat(filepath.Join(home, "no-existe")); missing != nil || err != nil {
			t.Fatalf("ReadRootFormat sin declaración = %q, %v; esperaba nil", missing, err)
		}
	}
	{
		clones := []cloneRepo{{Name: "app", URL: origin}, {Name: "remoto", URL: "git@example.com:a/b.git"}}
		l, le := lt.ResolveCloneOrigins(clones, root)
		r, re := rt.ResolveCloneOrigins(clones, root)
		requireSame(t, "ResolveCloneOrigins", l, r, le, re)
	}
	{
		release, err := rt.LockWorkspace("yoby-ws")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lt.LockWorkspace("yoby-ws"); !isCode(err, "workspace.busy") {
			t.Fatalf("el candado tomado por el servidor no excluye: %v", err)
		}
		release()
		again, err := lt.LockWorkspace("yoby-ws")
		if err != nil {
			t.Fatalf("el candado no se soltó: %v", err)
		}
		again()
	}
}

// Los candados que quedan tomados se sueltan al cortarse la conexión.
func TestTargetServerReleasesLocksOnEOF(t *testing.T) {
	lt := localTarget{info: targetInfo{UID: os.Getuid(), GID: os.Getgid()}, workspaceLockBase: filepath.Join(t.TempDir(), "locks")}
	conn := connectRemote(t, lt)
	if _, err := conn.port.LockWorkspace("yoby-ws"); err != nil {
		t.Fatal(err)
	}
	conn.cut()
	select {
	case <-conn.done:
	case <-time.After(5 * time.Second):
		t.Fatal("el servidor no terminó")
	}
	release, err := lt.LockWorkspace("yoby-ws")
	if err != nil {
		t.Fatalf("el candado sigue tomado después del corte: %v", err)
	}
	release()
}

// blockingPort es un puerto cuyas esperas solo terminan con su contexto.
type blockingPort struct {
	localTarget
	started  chan string
	canceled chan string
}

func (p blockingPort) LockShared(ctx context.Context, rootDir, name string) (func(), error) {
	p.started <- "lock"
	<-ctx.Done()
	p.canceled <- "lock"
	return nil, ctx.Err()
}

func (p blockingPort) DockerCheck(ctx context.Context) error {
	p.started <- "docker"
	<-ctx.Done()
	p.canceled <- "docker"
	return local.ErrDockerUnavailable
}

// Un corte durante una espera de candado o una consulta a Docker cancela la
// operación en el target y da target.ssh_failed en el host, aunque la
// operación haya terminado con otro error.
func TestTargetServerCutDuringOperation(t *testing.T) {
	for _, op := range []string{"lock", "docker"} {
		t.Run(op, func(t *testing.T) {
			bp := blockingPort{started: make(chan string, 1), canceled: make(chan string, 1)}
			conn := connectRemote(t, bp)
			errc := make(chan error, 1)
			go func() {
				switch op {
				case "lock":
					_, err := conn.port.LockShared(context.Background(), "srv", "perfil")
					errc <- err
				default:
					errc <- conn.port.DockerCheck(context.Background())
				}
			}()
			<-bp.started
			conn.cut()
			select {
			case <-bp.canceled:
			case <-time.After(5 * time.Second):
				t.Fatal("la operación del target no se canceló con el corte")
			}
			err := <-errc
			if !isCode(err, "target.ssh_failed") {
				t.Fatalf("error = %v, esperaba target.ssh_failed", err)
			}
			if errors.Is(err, local.ErrDockerUnavailable) {
				t.Fatal("el error de la operación no debe llegar después del corte")
			}
			if cmdErr, _ := AsError(err); cmdErr == nil || !containsAll(cmdErr.Message, "srv", "diagnóstico de ssh") {
				t.Fatalf("mensaje = %v, esperaba el alias y el diagnóstico", err)
			}
		})
	}
}

// Cancelar en el host una espera devuelve el error del contexto, no un corte.
func TestRemoteTargetHostCancel(t *testing.T) {
	bp := blockingPort{started: make(chan string, 1), canceled: make(chan string, 1)}
	conn := connectRemote(t, bp)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := conn.port.LockShared(ctx, "srv", "perfil")
		errc <- err
	}()
	<-bp.started
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, esperaba context.Canceled", err)
	}
	conn.cut()
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

// applierFunc adapta una función a planApplier.
type applierFunc func(ctx context.Context, p plan.Plan) error

func (f applierFunc) Apply(ctx context.Context, p plan.Plan) error { return f(ctx, p) }

// El attach del target aplica exactamente el AttachStep recibido.
func TestTargetAttachAppliesOnlyTheStep(t *testing.T) {
	step := plan.AttachStep{Container: "c1", User: "1000:1000", WorkDir: "/w", SessionName: "yoby-ws", Env: map[string]string{"K": "v"}}
	encoded, err := encodeAttachStep(step)
	if err != nil {
		t.Fatal(err)
	}
	var got plan.Plan
	applier := applierFunc(func(_ context.Context, p plan.Plan) error { got = p; return nil })
	if err := targetAttach(context.Background(), encoded, applier); err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 1 || !reflect.DeepEqual(got.Steps[0], step) || len(got.AlwaysSteps) != 0 {
		t.Fatalf("plan aplicado = %#v", got)
	}
	failing := applierFunc(func(context.Context, plan.Plan) error { return errors.New("docker exec terminó con código 1") })
	if err := targetAttach(context.Background(), encoded, failing); !isCode(err, "workspace.attach_failed") {
		t.Fatalf("fallo del attach = %v", err)
	}
}

// serverChildEnv hace que el binario de prueba sea un servidor del target
// con tuberías reales (tarea 4.2).
const serverChildEnv = "YOBY_TEST_TARGET_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(serverChildEnv) == "1" {
		os.Exit(runServerChild())
	}
	if os.Getenv(forwardChildEnv) == "1" {
		os.Exit(runForwardChild())
	}
	// Los candados de workspace create no van a /tmp/yoby-<uid>, que
	// comparte el yoby real del usuario.
	locks, err := os.MkdirTemp("", "yoby-locks-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	workspaceCreateLockBase = func() string { return locks }
	code := m.Run()
	_ = os.RemoveAll(locks)
	os.Exit(code)
}

func runServerChild() int {
	lt := defaultOpenDeps().localTarget()
	lt.workspaceLockBase = os.Getenv("YOBY_TEST_LOCK_BASE")
	port, err := connectLocalTarget(lt)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	s := newTargetServer(port, os.Getenv("YOBY_TEST_SERVER_LOG"))
	if d := os.Getenv("YOBY_TEST_FWD_DIR"); d != "" {
		s.addFwdDir(d)
	}
	if err := serveTargetProcess(context.Background(), os.Stdin, os.Stdout, s, "huella"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// serverChild es un servidor del target en un subproceso.
type serverChild struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *strings.Builder
	rt     *remoteTarget
	base   string // carpeta de la prueba
	dir    string // carpeta que crea el plan
	fwd    string // carpeta de reenvío simulada
	locks  string
	log    string
	exited chan struct{}
}

func startServerChild(t *testing.T) *serverChild {
	t.Helper()
	base := t.TempDir()
	c := &serverChild{
		base:   base,
		dir:    filepath.Join(base, "workspaces", "ws"),
		fwd:    filepath.Join(base, "fwd", "1"),
		locks:  filepath.Join(base, "locks"),
		log:    filepath.Join(base, "home", serverLogRel),
		stderr: &strings.Builder{},
		exited: make(chan struct{}),
	}
	writeFixture(t, filepath.Join(c.fwd, "config"), "Host *\n", 0o600)
	c.cmd = exec.Command(os.Args[0], "-test.run=^$")
	c.cmd.Env = append(os.Environ(), serverChildEnv+"=1", "YOBY_TEST_LOCK_BASE="+c.locks,
		"YOBY_TEST_SERVER_LOG="+c.log, "YOBY_TEST_FWD_DIR="+c.fwd)
	c.cmd.Stderr = c.stderr
	var err error
	if c.stdin, err = c.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if c.stdout, err = c.cmd.StdoutPipe(); err != nil {
		t.Fatal(err)
	}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = c.cmd.Wait()
		close(c.exited)
	}()
	t.Cleanup(func() {
		_ = c.cmd.Process.Kill()
		<-c.exited
	})
	client, err := remote.NewClient(c.stdout, c.stdin)
	if err != nil {
		t.Fatal(err)
	}
	c.rt = newRemoteTarget("srv", client, nil)
	return c
}

// plan crea la carpeta del workspace con un archivo adentro.
func (c *serverChild) plan() plan.Plan {
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: c.dir, Perm: 0o700}, plan.WriteFileStep{Path: filepath.Join(c.dir, "f"), Content: "x", Perm: 0o600})
	return p
}

// waitExit exige que el servidor termine en un plazo acotado y que el cierre
// haya borrado la carpeta de reenvío y soltado los candados.
func (c *serverChild) waitExit(t *testing.T) {
	t.Helper()
	select {
	case <-c.exited:
	case <-time.After(10 * time.Second):
		t.Fatalf("el servidor no terminó en un plazo acotado; stderr: %s", c.stderr)
	}
	if _, err := os.Lstat(c.fwd); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("el cierre debía borrar la carpeta de reenvío: %v", err)
	}
	f, err := acquireWorkspaceLock(c.locks, "proj", os.Getuid())
	if err != nil {
		t.Errorf("el candado debía quedar suelto: %v", err)
	} else {
		releaseWorkspaceLock(f)
	}
}

func (c *serverChild) applyRetained(t *testing.T, p plan.Plan) retainedPlan {
	t.Helper()
	if _, err := c.rt.LockWorkspace("proj"); err != nil {
		t.Fatal(err)
	}
	r, err := c.rt.ApplyRetained(context.Background(), p, "ws")
	if err != nil {
		t.Fatalf("ApplyRetained: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "f")); err != nil {
		t.Fatalf("el plan retenido debía estar aplicado: %v", err)
	}
	return r
}

// sendRaw manda un pedido sin esperar respuesta.
func (c *serverChild) sendRaw(t *testing.T, op string, args targetArgs) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.WriteFrame(c.stdin, remote.Request{ID: 1000, Op: op, Args: raw}); err != nil {
		t.Fatal(err)
	}
}

func requireGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s debía revertirse: %v", path, err)
	}
}

func requireKept(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s debía quedar: %v", path, err)
	}
}

// Spec targets y diseño 12: el cierre único del servidor, en un subproceso
// con tuberías reales.
func TestTargetServerRetainedClose(t *testing.T) {
	t.Run("confirmar conserva y el cierre no revierte", func(t *testing.T) {
		c := startServerChild(t)
		r := c.applyRetained(t, c.plan())
		if err := r.Confirm(); err != nil {
			t.Fatal(err)
		}
		if err := r.Confirm(); !errors.Is(err, local.ErrRetainedClosed) {
			t.Fatalf("confirmar dos veces = %v", err)
		}
		_ = c.stdin.Close()
		c.waitExit(t)
		requireKept(t, filepath.Join(c.dir, "f"))
	})
	t.Run("revertir", func(t *testing.T) {
		c := startServerChild(t)
		r := c.applyRetained(t, c.plan())
		if err := r.Revert(errors.New("el commit falló")); err != nil {
			t.Fatal(err)
		}
		requireGone(t, c.dir)
		_ = c.stdin.Close()
		c.waitExit(t)
	})
	t.Run("corte antes de confirmar", func(t *testing.T) {
		c := startServerChild(t)
		c.applyRetained(t, c.plan())
		_ = c.stdin.Close()
		c.waitExit(t)
		requireGone(t, c.dir)
	})
	t.Run("salida cerrada al devolver las ramas", func(t *testing.T) {
		c := startServerChild(t)
		if _, err := c.rt.LockWorkspace("proj"); err != nil {
			t.Fatal(err)
		}
		_ = c.stdout.Close()
		p := c.plan()
		c.sendRaw(t, opApplyRetained, targetArgs{Plan: &p, Workspace: "ws"})
		c.waitExit(t)
		requireGone(t, c.dir)
	})
	t.Run("salida cerrada al enviar el acuse", func(t *testing.T) {
		c := startServerChild(t)
		r := c.applyRetained(t, c.plan())
		_ = c.stdout.Close()
		c.sendRaw(t, opConfirm, targetArgs{Retained: r.(*remoteRetained).id})
		c.waitExit(t)
		requireKept(t, filepath.Join(c.dir, "f"))
	})
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		t.Run(sig.String()+" con la entrada abierta", func(t *testing.T) {
			c := startServerChild(t)
			c.applyRetained(t, c.plan())
			if err := c.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			c.waitExit(t)
			requireGone(t, c.dir)
		})
	}
	t.Run("reversión que falla con canal", func(t *testing.T) {
		c := startServerChild(t)
		var p plan.Plan
		p.Add(plan.MkdirStep{Path: c.dir, Perm: 0o700})
		r, err := c.rt.ApplyRetained(context.Background(), p, "ws")
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(c.dir, "ajeno"), "x", 0o600)
		cause := errors.New("el commit falló")
		err = r.Revert(cause)
		var rb *local.RollbackError
		if !errors.As(err, &rb) || rb.Cause != cause || len(rb.Failures) == 0 || rb.Failures[0].Path != c.dir {
			t.Fatalf("Revert = %#v", err)
		}
		_ = c.stdin.Close()
		c.waitExit(t)
		if _, err := os.Stat(c.log); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("con canal no se registra nada: %v", err)
		}
	})
	t.Run("reversión que falla sin canal, con dos disparos", func(t *testing.T) {
		c := startServerChild(t)
		var p plan.Plan
		p.Add(plan.MkdirStep{Path: c.dir, Perm: 0o700})
		if _, err := c.rt.ApplyRetained(context.Background(), p, "ws"); err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(c.dir, "ajeno"), "x", 0o600)
		_ = c.stdin.Close()
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
		c.waitExit(t)
		data, err := os.ReadFile(c.log)
		if err != nil {
			t.Fatal(err)
		}
		log := string(data)
		if n := strings.Count(log, "no se pudo revertir"); n != 1 {
			t.Errorf("el cierre debía correr una sola vez: %d entradas\n%s", n, log)
		}
		if !containsAll(log, "terminó antes de confirmar", "no se pudo deshacer "+c.dir, "yoby open ws", "aparta "+c.dir) {
			t.Errorf("registro incompleto:\n%s", log)
		}
		if info, err := os.Stat(c.log); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("el registro debía tener 0600: %v %v", info, err)
		}
	})
}

// countingPlan cuenta las reversiones.
type countingPlan struct{ reverts atomic.Int32 }

func (p *countingPlan) Confirm() error     { return nil }
func (p *countingPlan) Revert(error) error { p.reverts.Add(1); return nil }
func (p *countingPlan) closed() int32      { return p.reverts.Load() }

var _ retainedPlan = (*countingPlan)(nil)

// Varios disparos a la vez (fin de la entrada y cancelación) cierran una
// sola vez, y solo lo que no se confirmó.
func TestTargetServerClosesOnce(t *testing.T) {
	lt, err := connectLocalTarget(localTarget{})
	if err != nil {
		t.Fatal(err)
	}
	s := newTargetServer(lt, "")
	pending, confirmed := &countingPlan{}, &countingPlan{}
	s.retain(pending, "ws")
	id := s.retain(confirmed, "ws")
	if _, err := s.dispatch(context.Background(), opConfirm, targetArgs{Retained: id}); err != nil {
		t.Fatal(err)
	}
	var sessions atomic.Int32
	s.addSession(func() { sessions.Add(1) })
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.close(errors.New("corte")) }()
	}
	wg.Wait()
	if pending.closed() != 1 || confirmed.closed() != 0 || sessions.Load() != 1 {
		t.Fatalf("reversiones: pendiente %d, confirmado %d; sesiones %d", pending.closed(), confirmed.closed(), sessions.Load())
	}
}

// forwardChildEnv hace que el binario de prueba sea un `ssh -N -R` falso: un
// proxy del socket del target al del host (tarea 4.4).
const forwardChildEnv = "YOBY_TEST_FORWARD_CHILD"

func runForwardChild() int {
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("YOBY_TEST_FORWARD_ARGS")), &args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	i := slices.Index(args, "-R")
	if i < 0 || i+1 >= len(args) {
		fmt.Fprintln(os.Stderr, "sin -R")
		return 2
	}
	remoteSock, localSock, _ := strings.Cut(args[i+1], ":")
	if os.Getenv("YOBY_TEST_FORWARD_REJECT") == "1" {
		fmt.Fprintf(os.Stderr, "Error: remote port forwarding failed for listen path %s\n", remoteSock)
		return 255
	}
	if os.Getenv("YOBY_TEST_FORWARD_NO_SOCKET") == "1" {
		// Vivo, pero sin abrir el socket en el target.
		fmt.Fprintln(os.Stderr, "debug1: remote forward pendiente")
		for {
			time.Sleep(time.Second)
		}
	}
	_ = os.Remove(remoteSock) // StreamLocalBindUnlink=yes
	ln, err := net.Listen("unix", remoteSock)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 255
	}
	// Como sshd, no borra el socket al terminar.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				h, err := net.Dial("unix", localSock)
				if err != nil {
					return
				}
				defer h.Close()
				go func() { _, _ = io.Copy(h, c) }()
				_, _ = io.Copy(c, h)
			}()
		}
	}()
	cut := os.Getenv("YOBY_TEST_FORWARD_CUT_FILE")
	for {
		if cut != "" {
			if _, err := os.Stat(cut); err == nil {
				fmt.Fprintln(os.Stderr, "client_loop: send disconnect: Broken pipe")
				return 255
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// forwardRunner arranca el reenvío falso y recuerda sus procesos.
type forwardRunner struct {
	env  []string
	cmds []*exec.Cmd
}

func (r *forwardRunner) Run(context.Context, []string, io.Reader) (remote.Result, error) {
	return remote.Result{}, errors.New("no se usa")
}

func (r *forwardRunner) Start(_ context.Context, args []string) (remote.Proc, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(append(os.Environ(), forwardChildEnv+"=1", "YOBY_TEST_FORWARD_ARGS="+string(raw)), r.env...)
	r.cmds = append(r.cmds, cmd)
	return remote.StartProc(cmd)
}

// hostEchoAgent es un "agente" del host que devuelve lo que recibe.
func hostEchoAgent(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "yb-ha-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "agent.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	return sock
}

// talkThrough usa el agente a través del socket reenviado.
func talkThrough(socket string) error {
	c, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.Write([]byte("hola")); err != nil {
		return err
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil {
		return err
	}
	if string(buf) != "hola" {
		return fmt.Errorf("respuesta %q", buf)
	}
	return nil
}

// forwardFixture es un servidor del target en el proceso, con su base de
// candados y de reenvío corta.
func forwardFixture(t *testing.T) (*remoteConn, string) {
	t.Helper()
	base, err := os.MkdirTemp("", "yb-fw-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	lt, err := connectLocalTarget(localTarget{workspaceLockBase: base})
	if err != nil {
		t.Fatal(err)
	}
	return connectRemote(t, lt), base
}

// requireNoForwardLeft exige que no quede carpeta de reenvío (ni su socket)
// ni proceso del reenvío.
func requireNoForwardLeft(t *testing.T, base string, r *forwardRunner) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(base, "fwd"))
	if len(entries) != 0 {
		t.Errorf("quedó una carpeta de reenvío: %v", entries)
	}
	for _, cmd := range r.cmds {
		if cmd.ProcessState == nil {
			t.Errorf("el proceso del reenvío %d no terminó", cmd.Process.Pid)
		}
	}
}

// Diseño, decisión 6: la sesión de reenvío del agente y su supervisión.
func TestAgentForwardSession(t *testing.T) {
	ctx := context.Background()
	t.Run("éxito", func(t *testing.T) {
		c, base := forwardFixture(t)
		r := &forwardRunner{}
		s, err := openAgentForward(ctx, c.port, r, "srv", hostEchoAgent(t))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(s.Dir.Dir) != filepath.Join(base, "fwd") || s.Dir.GitEnv["SSH_AUTH_SOCK"] != s.Dir.Socket {
			t.Errorf("carpeta de reenvío = %+v", s.Dir)
		}
		config, err := os.ReadFile(s.Dir.ConfigPath)
		if err != nil || !strings.Contains(string(config), "IdentityAgent \""+s.Dir.Socket+"\"") || !strings.Contains(string(config), "IdentityFile none") {
			t.Errorf("config SSH = %q, %v", config, err)
		}
		if info, err := os.Stat(s.Dir.Dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("la carpeta de reenvío debía tener 0700: %v %v", info, err)
		}
		if err := s.Run(ctx, func(context.Context) error { return talkThrough(s.Dir.Socket) }); err != nil {
			t.Fatalf("clonado: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		requireNoForwardLeft(t, base, r)
	})
	t.Run("ssh vivo sin socket a tiempo", func(t *testing.T) {
		saved := forwardSocketTimeout
		forwardSocketTimeout = 300 * time.Millisecond
		t.Cleanup(func() { forwardSocketTimeout = saved })
		c, base := forwardFixture(t)
		r := &forwardRunner{env: []string{"YOBY_TEST_FORWARD_NO_SOCKET=1"}}
		_, err := openAgentForward(ctx, c.port, r, "srv", hostEchoAgent(t))
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "srv", "no apareció", "remote forward pendiente") {
			t.Errorf("mensaje = %v, esperaba el alias, la causa y el diagnóstico", err)
		}
		requireNoForwardLeft(t, base, r)
	})
	t.Run("cancelación del usuario mientras espera el socket", func(t *testing.T) {
		c, base := forwardFixture(t)
		r := &forwardRunner{env: []string{"YOBY_TEST_FORWARD_NO_SOCKET=1"}}
		cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		_, err := openAgentForward(cctx, c.port, r, "srv", hostEchoAgent(t))
		if isCode(err, "target.ssh_failed") || err == nil {
			t.Fatalf("la cancelación no es un corte: %v", err)
		}
		// El comando cancelado cierra la conexión y el servidor borra la
		// carpeta de reenvío.
		_ = c.toSrv.Close()
		<-c.done
		requireNoForwardLeft(t, base, r)
	})
	t.Run("clonado fallido", func(t *testing.T) {
		c, base := forwardFixture(t)
		r := &forwardRunner{}
		s, err := openAgentForward(ctx, c.port, r, "srv", hostEchoAgent(t))
		if err != nil {
			t.Fatal(err)
		}
		gitErr := errors.New("fatal: repository not found")
		if err := s.Run(ctx, func(context.Context) error { return gitErr }); !errors.Is(err, gitErr) {
			t.Fatalf("el error de Git debía llegar tal cual: %v", err)
		}
		_ = s.Close()
		requireNoForwardLeft(t, base, r)
	})
	t.Run("reenvío rechazado", func(t *testing.T) {
		c, base := forwardFixture(t)
		r := &forwardRunner{env: []string{"YOBY_TEST_FORWARD_REJECT=1"}}
		_, err := openAgentForward(ctx, c.port, r, "srv", hostEchoAgent(t))
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if !containsAll(err.Error(), "srv", "remote port forwarding failed", "código 255") {
			t.Errorf("mensaje = %v", err)
		}
		// La espera cancelada deja el protocolo inservible: el comando
		// termina y el servidor borra la carpeta al recibir EOF.
		_ = c.toSrv.Close()
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			t.Fatal("el servidor no terminó")
		}
		requireNoForwardLeft(t, base, r)
	})
	t.Run("solo el reenvío cortado después de aparecer el socket", func(t *testing.T) {
		c, base := forwardFixture(t)
		cut := filepath.Join(t.TempDir(), "cortar")
		r := &forwardRunner{env: []string{"YOBY_TEST_FORWARD_CUT_FILE=" + cut}}
		s, err := openAgentForward(ctx, c.port, r, "srv", hostEchoAgent(t))
		if err != nil {
			t.Fatal(err)
		}
		err = s.Run(ctx, func(ctx context.Context) error {
			writeFixture(t, cut, "", 0o600)
			<-ctx.Done()
			return errors.New("fatal: Could not read from remote repository")
		})
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		if strings.Contains(err.Error(), "Could not read") || !strings.Contains(err.Error(), "Broken pipe") {
			t.Errorf("debía informarse el corte del reenvío, no el error de Git: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("el protocolo sigue vivo y debía borrar la carpeta: %v", err)
		}
		requireNoForwardLeft(t, base, r)
	})
	t.Run("solo el protocolo cortado", func(t *testing.T) {
		c, base := forwardFixture(t)
		r := &forwardRunner{}
		s, err := openAgentForward(ctx, c.port, r, "srv", hostEchoAgent(t))
		if err != nil {
			t.Fatal(err)
		}
		_ = c.toSrv.Close()
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			t.Fatal("el servidor no terminó")
		}
		err = s.Run(ctx, func(ctx context.Context) error { return c.port.DockerCheck(ctx) })
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
		_ = s.Close() // cierra el reenvío aunque no pueda hablar con el servidor
		requireNoForwardLeft(t, base, r)
	})
}

// undoFailPort es un puerto cuya aplicación retenida falla y no logra
// deshacer dir; con wait, espera antes el corte de la conexión.
type undoFailPort struct {
	localTarget
	wait    bool
	started chan struct{}
	dir     string
}

func (p undoFailPort) ApplyRetained(ctx context.Context, _ plan.Plan, _ string) (retainedPlan, error) {
	close(p.started)
	cause := error(errors.New("git clone falló"))
	if p.wait {
		<-ctx.Done()
		cause = ctx.Err()
	}
	return nil, &local.RollbackError{Cause: cause, Failures: []local.RollbackFailure{{Path: p.dir, Err: errors.New("directory not empty")}}}
}

// Un deshacer que falla queda en el registro del servidor solo si su
// respuesta no llega al host: con el corte que cancela la aplicación, o al
// perder la respuesta de una reversión pedida. Con canal, el host recibe el
// fallo y no se registra nada.
func TestTargetServerLogsUndeliveredUndo(t *testing.T) {
	newPort := func(t *testing.T, wait bool) (undoFailPort, string) {
		home := t.TempDir()
		return undoFailPort{
			localTarget: localTarget{info: targetInfo{Home: home}},
			wait:        wait, started: make(chan struct{}), dir: filepath.Join(home, "ws", "repositories", "b"),
		}, filepath.Join(home, serverLogRel)
	}
	t.Run("corte dentro del clon con deshacer fallido", func(t *testing.T) {
		p, logPath := newPort(t, true)
		conn := connectRemote(t, p)
		errc := make(chan error, 1)
		go func() {
			_, err := conn.port.ApplyRetained(context.Background(), plan.Plan{}, "ws")
			errc <- err
		}()
		<-p.started
		conn.cut()
		if err := <-errc; !isCode(err, "target.ssh_failed") {
			t.Fatalf("error = %v, esperaba target.ssh_failed", err)
		}
		select {
		case <-conn.done:
		case <-time.After(5 * time.Second):
			t.Fatal("el servidor no terminó con el corte")
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("el fallo debía quedar en el registro: %v", err)
		}
		if log := string(data); strings.Count(log, "no se pudo revertir") != 1 ||
			!containsAll(log, "workspace ws", "terminó durante la aplicación", "no se pudo deshacer "+p.dir, "aparta "+p.dir) {
			t.Errorf("registro incompleto:\n%s", log)
		}
	})
	t.Run("deshacer fallido con canal", func(t *testing.T) {
		p, logPath := newPort(t, false)
		conn := connectRemote(t, p)
		_, err := conn.port.ApplyRetained(context.Background(), plan.Plan{}, "ws")
		var rb *local.RollbackError
		if !errors.As(err, &rb) || len(rb.Failures) != 1 || rb.Failures[0].Path != p.dir {
			t.Fatalf("ApplyRetained = %#v, esperaba el fallo del deshacer", err)
		}
		conn.cut()
		<-conn.done
		if _, err := os.Stat(logPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("con canal no se registra nada: %v", err)
		}
	})
	t.Run("respuesta perdida de una reversión que falla", func(t *testing.T) {
		c := startServerChild(t)
		var p plan.Plan
		p.Add(plan.MkdirStep{Path: c.dir, Perm: 0o700})
		r, err := c.rt.ApplyRetained(context.Background(), p, "ws")
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(c.dir, "ajeno"), "x", 0o600)
		_ = c.stdout.Close()
		c.sendRaw(t, opRevert, targetArgs{Retained: r.(*remoteRetained).id})
		_ = c.stdin.Close()
		c.waitExit(t)
		data, err := os.ReadFile(c.log)
		if err != nil {
			t.Fatalf("el fallo debía quedar en el registro: %v", err)
		}
		if log := string(data); strings.Count(log, "no se pudo revertir") != 1 || !containsAll(log, "no se pudo deshacer "+c.dir, "yoby open ws") {
			t.Errorf("registro incompleto:\n%s", log)
		}
	})
}
