package commands

import (
	"bytes"
	"context"
	"encoding/base64"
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
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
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
	return connectRemoteAs(t, port, "huella")
}

// connectRemoteAs es connectRemote con la huella que saluda el servidor.
func connectRemoteAs(t *testing.T, port targetPort, fingerprint string) *remoteConn {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	c := &remoteConn{toSrv: cw, fromSrv: cr, srvOut: sw, done: make(chan struct{})}
	go func() {
		_ = serveTarget(context.Background(), sr, sw, port, fingerprint)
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
				Mounts:   []local.ContainerMount{{Type: "bind", Source: "/a", Destination: "/b", RW: true}},
				Networks: map[string]string{"p_default": "172.23.0.2"}}}, nil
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
	if os.Getenv(refChildEnv) == "1" {
		os.Exit(runRefChild())
	}
	if os.Getenv(publishChildEnv) == "1" {
		os.Exit(runPublishChild())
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

// ADR-0035: si la conexión de la ventana termina, el servidor retira su
// publicación aunque el host ya no lo pida.
func TestTargetServerRetiresPublication(t *testing.T) {
	const name = "agent-1a2b3c.sock"
	for how, end := range map[string]func(c *serverChild){
		"entrada cerrada": func(c *serverChild) { _ = c.stdin.Close() },
		"SIGHUP":          func(c *serverChild) { _ = c.cmd.Process.Signal(syscall.SIGHUP) },
	} {
		t.Run(how, func(t *testing.T) {
			c := startServerChild(t)
			dir, err := os.MkdirTemp("", "yb-pub-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			l, err := net.Listen("unix", filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			l.(*net.UnixListener).SetUnlinkOnClose(false)
			t.Cleanup(func() { _ = l.Close() })
			if _, err := c.rt.PublishAgent(context.Background(), dir, name); err != nil {
				t.Fatal(err)
			}
			if got := linkOf(t, filepath.Join(dir, "agent.sock")); got != name {
				t.Fatalf("agent.sock -> %q", got)
			}
			end(c)
			c.waitExit(t)
			if names := dirEntries(t, dir); len(names) != 0 {
				t.Errorf("quedó %v", names)
			}
		})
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

// --- Transferencias (ADR-0028) ---

// transferRunner es un `ssh` en memoria para las transferencias: ejecuta
// handler con la entrada y la salida del subcomando, después de escribir
// noise (la shell de login). Con cutAfter > 0, corta la conexión en los dos
// sentidos cuando la salida pasa esos bytes, y termina con 255.
type transferRunner struct {
	mu       sync.Mutex
	args     [][]string
	noise    string
	cutAfter int64
	// cutInputAfter corta la conexión cuando la entrada pasa esos bytes.
	cutInputAfter int64
	handler       func(in io.Reader, out io.Writer) error
}

func (r *transferRunner) Run(context.Context, []string, io.Reader) (remote.Result, error) {
	return remote.Result{}, errors.New("no se usa")
}

func (r *transferRunner) Start(_ context.Context, args []string) (remote.Proc, error) {
	r.mu.Lock()
	r.args = append(r.args, args)
	r.mu.Unlock()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	p := &transferProc{inW: inW, outR: outR, done: make(chan struct{})}
	var in io.Reader = inR
	if r.cutInputAfter > 0 {
		in = &cutReader{r: inR, left: r.cutInputAfter, cut: func() { p.cut(inR, outW) }}
	}
	var out io.Writer = outW
	if r.cutAfter > 0 {
		out = &cutWriter{w: outW, left: r.cutAfter, cut: func() { p.cut(inR, outW) }}
	}
	go func() {
		defer close(p.done)
		_, _ = io.WriteString(outW, r.noise)
		_ = r.handler(in, out)
		_ = outW.Close()
		_ = inR.Close()
	}()
	return p, nil
}

type transferProc struct {
	inW  *io.PipeWriter
	outR *io.PipeReader
	done chan struct{}
	mu   sync.Mutex
	dead bool
}

func (p *transferProc) cut(inR *io.PipeReader, outW *io.PipeWriter) {
	p.mu.Lock()
	p.dead = true
	p.mu.Unlock()
	_ = inR.CloseWithError(errors.New("conexión cortada"))
	_ = outW.CloseWithError(errors.New("conexión cortada"))
}

func (p *transferProc) Stdin() io.WriteCloser { return p.inW }
func (p *transferProc) Stdout() io.Reader     { return p.outR }
func (p *transferProc) Stderr() string        { return "Connection reset by peer" }
func (p *transferProc) Terminate()            { p.Kill() }
func (p *transferProc) Kill()                 { _ = p.outR.Close(); _ = p.inW.Close() }
func (p *transferProc) Wait() (int, error) {
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dead {
		return 255, nil
	}
	return 0, nil
}

type cutWriter struct {
	w    io.Writer
	left int64
	cut  func()
}

func (c *cutWriter) Write(b []byte) (int, error) {
	if int64(len(b)) >= c.left {
		n, _ := c.w.Write(b[:c.left])
		c.left = 0
		c.cut()
		return n, errors.New("conexión cortada")
	}
	c.left -= int64(len(b))
	return c.w.Write(b)
}

type cutReader struct {
	r    io.Reader
	left int64
	cut  func()
}

func (c *cutReader) Read(b []byte) (int, error) {
	if c.left <= 0 {
		c.cut()
		return 0, errors.New("conexión cortada")
	}
	if int64(len(b)) > c.left {
		b = b[:c.left]
	}
	n, err := c.r.Read(b)
	c.left -= int64(n)
	return n, err
}

const loginNoise = "Bienvenido a srv\nÚltimo acceso: hoy\n"

func transferTarget(r *transferRunner) *remoteTarget {
	return &remoteTarget{alias: "srv", copyPath: "/home/u/.cache/yoby/bin/yoby-abc", runner: r}
}

// inboxFixture crea la raíz con workspaces/ws/inbox.
func inboxFixture(t *testing.T) (root, inbox string) {
	t.Helper()
	root = t.TempDir()
	inbox = filepath.Join(root, "workspaces", "ws", "inbox")
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, inbox
}

func requireErrCode(t *testing.T, err error, code string) {
	t.Helper()
	e, ok := AsError(err)
	if !ok || e.Code != code {
		t.Fatalf("se esperaba %s y llegó %v", code, err)
	}
}

func TestTransferSendRemoto(t *testing.T) {
	root, inbox := inboxFixture(t)
	writeFixture(t, filepath.Join(inbox, "foto.png"), "previo", 0o644)
	r := &transferRunner{noise: loginNoise, handler: sendHandler}
	port := transferTarget(r)

	// Un lote largo, con un nombre ocupado y uno con espacios.
	req := sendRequest{Root: root, Workspace: "ws"}
	var sources []io.Reader
	add := func(name, content string) {
		req.Files = append(req.Files, sendFile{Name: name, Size: int64(len(content))})
		sources = append(sources, strings.NewReader(content))
	}
	add("foto.png", "nueva")
	add("mi captura.png", "captura")
	for i := range 300 {
		add(fmt.Sprintf("lote-%03d.txt", i), strings.Repeat("x", i))
	}
	res, err := port.SendFiles(context.Background(), req, sources)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Names) != len(req.Files) || res.Names[0] != "foto-1.png" || res.Names[1] != "mi-captura.png" || res.Names[301] != "lote-299.txt" {
		t.Fatalf("nombres: %q…", res.Names[:3])
	}
	if data, _ := os.ReadFile(filepath.Join(inbox, "foto.png")); string(data) != "previo" {
		t.Fatalf("se reemplazó un archivo: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(inbox, "lote-299.txt")); len(data) != 299 {
		t.Fatalf("lote-299.txt tiene %d bytes", len(data))
	}
	// La línea de comandos remota no lleva nombres ni rutas del usuario.
	args := strings.Join(r.args[0], " ")
	for _, leak := range []string{"foto", "captura", "lote", root, "'ws'"} {
		if strings.Contains(args, leak) {
			t.Fatalf("la línea remota lleva %q: %s", leak, args)
		}
	}
	if !strings.HasSuffix(args, "'"+TargetSendHiddenSubcommand+"'") || !slices.Contains(r.args[0], "ControlPath=none") {
		t.Fatalf("args: %s", args)
	}
}

// Un archivo de más de 64 MiB (el tope de un mensaje) pasa entero.
func TestTransferSendMasDe64MiB(t *testing.T) {
	root, inbox := inboxFixture(t)
	port := transferTarget(&transferRunner{noise: loginNoise, handler: sendHandler})
	const size = 70 << 20
	res, err := port.SendFiles(context.Background(),
		sendRequest{Root: root, Workspace: "ws", Files: []sendFile{{Name: "grande.bin", Size: size}}},
		[]io.Reader{io.LimitReader(zeroReader{}, size)})
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(inbox, res.Names[0]))
	if err != nil || st.Size() != size {
		t.Fatalf("st = %v, err = %v", st, err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Un error tipado de la copia del target cruza con su código.
func TestTransferSendErrorTipado(t *testing.T) {
	root := t.TempDir() // sin workspaces/ws/inbox
	port := transferTarget(&transferRunner{noise: loginNoise, handler: sendHandler})
	_, err := port.SendFiles(context.Background(),
		sendRequest{Root: root, Workspace: "ws", Files: []sendFile{{Name: "a.txt", Size: 3}}},
		[]io.Reader{strings.NewReader("abc")})
	requireErrCode(t, err, "send.failed")
}

// Un corte a la mitad del envío falla con target.ssh_failed y no deja el
// archivo en inbox/.
func TestTransferSendCorte(t *testing.T) {
	root, inbox := inboxFixture(t)
	port := transferTarget(&transferRunner{noise: loginNoise, cutInputAfter: 3 << 20, handler: sendHandler})
	const size = 8 << 20
	_, err := port.SendFiles(context.Background(),
		sendRequest{Root: root, Workspace: "ws", Files: []sendFile{{Name: "a.bin", Size: 10}, {Name: "b.bin", Size: size}}},
		[]io.Reader{strings.NewReader("0123456789"), io.LimitReader(zeroReader{}, size)})
	requireErrCode(t, err, "target.ssh_failed")
	entries, _ := os.ReadDir(inbox)
	if len(entries) != 0 {
		t.Fatalf("quedaron archivos en inbox/: %v", entries)
	}
}

// Un archivo del host que se acorta mientras se envía es un error local, y
// la copia del target borra lo que había creado.
func TestTransferSendArchivoCambia(t *testing.T) {
	root, inbox := inboxFixture(t)
	port := transferTarget(&transferRunner{noise: loginNoise, handler: sendHandler})
	_, err := port.SendFiles(context.Background(),
		sendRequest{Root: root, Workspace: "ws", Files: []sendFile{{Name: "a.txt", Size: 100}}},
		[]io.Reader{strings.NewReader("corto")})
	requireErrCode(t, err, "send.failed")
	if !strings.Contains(err.Error(), "cambió") {
		t.Fatalf("err = %v", err)
	}
	entries, _ := os.ReadDir(inbox)
	if len(entries) != 0 {
		t.Fatalf("quedaron archivos en inbox/: %v", entries)
	}
}

// fakeContainer es un contenedor con archivos en memoria para las lecturas
// de una recepción.
func fakeContainer(files map[string]string, sizes map[string]int64) containerReader {
	return containerReader{
		exec: func(_ context.Context, container, user, workDir string, _ map[string]string, args ...string) (string, error) {
			if container != "c1" || user != "yoby" || workDir != "/workspace" || args[0] != "sh" {
				return "", fmt.Errorf("exec inesperado: %s %s %s %q", container, user, workDir, args)
			}
			p := args[len(args)-1]
			if size, ok := sizes[p]; ok {
				return fmt.Sprintf("%d\n", size), nil
			}
			content, ok := files[p]
			if !ok {
				return "", &local.CommandError{Op: "docker exec", ExitCode: receiveExitNotRegular}
			}
			return fmt.Sprintf("%d\n", len(content)), nil
		},
		stream: func(_ context.Context, _, _, _ string, _ map[string]string, stdout io.Writer, args ...string) error {
			p := args[len(args)-1]
			if size, ok := sizes[p]; ok {
				_, err := io.Copy(stdout, io.LimitReader(zeroReader{}, size))
				return err
			}
			_, err := io.WriteString(stdout, files[p])
			return err
		},
	}
}

func receiveHandler(c containerReader) func(io.Reader, io.Writer) error {
	return func(in io.Reader, out io.Writer) error {
		return serveTargetReceive(context.Background(), c, in, out)
	}
}

func TestTransferReceiveRemoto(t *testing.T) {
	const big = 70 << 20
	c := fakeContainer(map[string]string{"/workspace/out.png": "PNGDATA"}, map[string]int64{"/workspace/grande.bin": big})
	r := &transferRunner{noise: loginNoise, handler: receiveHandler(c)}
	port := transferTarget(r)

	var got strings.Builder
	var size int64
	err := port.ReceiveFile(context.Background(), receiveRequest{Container: "c1", User: "yoby", Path: "/workspace/out.png"},
		func(n int64) (io.Writer, error) { size = n; return &got, nil })
	if err != nil || got.String() != "PNGDATA" || size != 7 {
		t.Fatalf("got %q (%d), err %v", got.String(), size, err)
	}
	if args := strings.Join(r.args[0], " "); strings.Contains(args, "out.png") || !strings.HasSuffix(args, "'"+TargetReceiveHiddenSubcommand+"'") {
		t.Fatalf("la línea remota lleva la ruta: %s", args)
	}

	var n countWriter
	n.w = io.Discard
	if err := port.ReceiveFile(context.Background(), receiveRequest{Container: "c1", User: "yoby", Path: "/workspace/grande.bin"},
		func(int64) (io.Writer, error) { return &n, nil }); err != nil || n.n != big {
		t.Fatalf("grande: %d bytes, err %v", n.n, err)
	}

	err = port.ReceiveFile(context.Background(), receiveRequest{Container: "c1", User: "yoby", Path: "/workspace/falta"},
		func(int64) (io.Writer, error) { t.Fatal("begin con un archivo que falta"); return nil, nil })
	requireErrCode(t, err, "receive.invalid_file")
}

func TestTransferReceiveCorte(t *testing.T) {
	c := fakeContainer(nil, map[string]int64{"/workspace/video.mp4": 8 << 20})
	port := transferTarget(&transferRunner{noise: loginNoise, cutAfter: 2 << 20, handler: receiveHandler(c)})
	var n countWriter
	n.w = io.Discard
	err := port.ReceiveFile(context.Background(), receiveRequest{Container: "c1", User: "yoby", Path: "/workspace/video.mp4"},
		func(int64) (io.Writer, error) { return &n, nil })
	requireErrCode(t, err, "target.ssh_failed")
	if !strings.Contains(err.Error(), "Connection reset") {
		t.Fatalf("sin diagnóstico de ssh: %v", err)
	}
}

// Un tamaño que no coincide con lo que llega es receive.size_mismatch.
func TestTransferReceiveTamanoDistinto(t *testing.T) {
	c := fakeContainer(map[string]string{"/workspace/a": "abc"}, nil)
	exec := c.exec
	c.exec = func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
		_, _ = exec(ctx, container, user, workDir, env, args...)
		return "10\n", nil
	}
	for name, port := range map[string]targetPort{
		"remoto": transferTarget(&transferRunner{handler: receiveHandler(c)}),
		"local":  localTarget{dockerExec: c.exec, dockerExecStream: c.stream},
	} {
		t.Run(name, func(t *testing.T) {
			err := port.ReceiveFile(context.Background(), receiveRequest{Container: "c1", User: "yoby", Path: "/workspace/a"},
				func(int64) (io.Writer, error) { return io.Discard, nil })
			requireErrCode(t, err, "receive.size_mismatch")
		})
	}
}

// En local, el mismo núcleo corre en el proceso.
func TestTransferLocal(t *testing.T) {
	root, inbox := inboxFixture(t)
	port := localTarget{}
	res, err := port.SendFiles(context.Background(),
		sendRequest{Root: root, Workspace: "ws", Files: []sendFile{{Name: ".env", Size: 2}}},
		[]io.Reader{strings.NewReader("ok")})
	if err != nil || res.Names[0] != "file.env" {
		t.Fatalf("res = %v, err = %v", res, err)
	}
	if data, _ := os.ReadFile(filepath.Join(inbox, "file.env")); string(data) != "ok" {
		t.Fatalf("contenido %q", data)
	}
}

// sendHandler es __target-send como manejador del ssh falso.
func sendHandler(in io.Reader, out io.Writer) error {
	return serveTargetSend(context.Background(), in, out)
}

// Ruido sin la marca por encima del límite, con la copia del target sin leer
// el pedido: el host corta y no se queda esperando al escritor.
func TestTransferSendRuidoSinMarca(t *testing.T) {
	// 4 MiB: más que lo que absorbe el lector de la marca, para que sin el
	// Kill el escritor quede bloqueado de verdad.
	r := &transferRunner{noise: strings.Repeat("x", 4<<20), handler: func(io.Reader, io.Writer) error { return nil }}
	port := transferTarget(r)
	root, _ := inboxFixture(t)
	done := make(chan error, 1)
	go func() {
		_, err := port.SendFiles(context.Background(), sendRequest{Root: root, Workspace: "ws", Files: []sendFile{{Name: "big.bin", Size: 4 << 20}}},
			[]io.Reader{io.LimitReader(zeroReader{}, 4<<20)})
		done <- err
	}()
	select {
	case err := <-done:
		requireErrCode(t, err, "target.ssh_failed")
	case <-time.After(20 * time.Second):
		t.Fatal("SendFiles se quedó esperando al escritor")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, syscall.ENOSPC }

// Un fallo al escribir el destino del host (disco lleno) es
// receive.invalid_destination en los dos puertos, no un corte.
func TestTransferReceiveDestinoFalla(t *testing.T) {
	c := fakeContainer(nil, map[string]int64{"/workspace/out.bin": 3 << 20})
	begin := func(int64) (io.Writer, error) { return destWriter{w: failingWriter{}, dir: "/destino"}, nil }
	req := receiveRequest{Container: "c1", User: "yoby", Path: "/workspace/out.bin"}

	remotePort := transferTarget(&transferRunner{noise: loginNoise, handler: receiveHandler(c)})
	err := remotePort.ReceiveFile(context.Background(), req, begin)
	requireErrCode(t, err, "receive.invalid_destination")

	localPort := localTarget{dockerExec: c.exec, dockerExecStream: c.stream}
	err = localPort.ReceiveFile(context.Background(), req, begin)
	requireErrCode(t, err, "receive.invalid_destination")
}

// Cancelar durante el primer archivo no deja nada en inbox/.
func TestTransferSendLocalCancelado(t *testing.T) {
	root, inbox := inboxFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := &cancelReader{r: io.LimitReader(zeroReader{}, 1<<20), cancel: cancel}
	_, err := localTarget{}.SendFiles(ctx, sendRequest{Root: root, Workspace: "ws",
		Files: []sendFile{{Name: "a.bin", Size: 1 << 20}, {Name: "b.bin", Size: 10}}},
		[]io.Reader{first, strings.NewReader("0123456789")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, esperaba la cancelación", err)
	}
	if first.reads != 1 {
		t.Fatalf("se siguió leyendo después de cancelar: %d lecturas", first.reads)
	}
	if entries, _ := os.ReadDir(inbox); len(entries) != 0 {
		t.Fatalf("quedó algo en inbox/: %v", entries)
	}
}

// cancelReader cancela el contexto después de la primera lectura.
type cancelReader struct {
	r      io.Reader
	cancel func()
	reads  int
}

func (c *cancelReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.reads++
	if c.reads == 1 {
		c.cancel()
	}
	return n, err
}

// sendPorts son los dos puertos para las pruebas de contenido repetido: el
// local, en el proceso, y el remoto, por el ssh falso con __target-send.
func sendPorts() map[string]func() targetPort {
	return map[string]func() targetPort{
		"local":  func() targetPort { return localTarget{} },
		"remoto": func() targetPort { return transferTarget(&transferRunner{noise: loginNoise, handler: sendHandler}) },
	}
}

// sendNamed envía files (nombre y contenido; un tamaño declarado mayor que
// el contenido se da con short) a inbox/ de ws.
func sendNamed(t *testing.T, port targetPort, root string, files ...[2]string) (sendResult, error) {
	t.Helper()
	req := sendRequest{Root: root, Workspace: "ws"}
	var sources []io.Reader
	for _, f := range files {
		size := int64(len(f[1]))
		if strings.HasPrefix(f[1], "short:") {
			size = 100
		}
		req.Files = append(req.Files, sendFile{Name: f[0], Size: size})
		sources = append(sources, strings.NewReader(f[1]))
	}
	return port.SendFiles(context.Background(), req, sources)
}

// inboxListing devuelve los nombres y contenidos de inbox/.
func inboxListing(t *testing.T, inbox string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(inbox)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(inbox, e.Name()))
		out[e.Name()] = string(data)
	}
	return out
}

func requireSent(t *testing.T, res sendResult, err error, names []string, reused []bool) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Names, names) || !slices.Equal(res.Reused, reused) {
		t.Fatalf("names = %q reused = %v; se esperaba %q %v", res.Names, res.Reused, names, reused)
	}
}

func requireInbox(t *testing.T, inbox string, want map[string]string) {
	t.Helper()
	if got := inboxListing(t, inbox); !reflect.DeepEqual(got, want) {
		t.Fatalf("inbox/ = %q; se esperaba %q", got, want)
	}
}

// Contenido repetido en inbox/ (ADR-0029), igual en local y en remoto.
func TestTransferSendRepetido(t *testing.T) {
	for portName, newPort := range sendPorts() {
		t.Run(portName, func(t *testing.T) {
			t.Run("primer envío sin igual", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				res, err := sendNamed(t, newPort(), root, [2]string{"foto.png", "img"})
				requireSent(t, res, err, []string{"foto.png"}, []bool{false})
				requireInbox(t, inbox, map[string]string{"foto.png": "img"})
			})

			t.Run("la misma captura dos veces", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				res, err := sendNamed(t, newPort(), root, [2]string{"clipboard-20261220-101500.png", "img"})
				requireSent(t, res, err, []string{"clipboard-20261220-101500.png"}, []bool{false})
				res, err = sendNamed(t, newPort(), root, [2]string{"clipboard-20261220-101501.png", "img"})
				requireSent(t, res, err, []string{"clipboard-20261220-101500.png"}, []bool{true})
				requireInbox(t, inbox, map[string]string{"clipboard-20261220-101500.png": "img"})
			})

			t.Run("el mismo contenido con otro nombre", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				writeFixture(t, filepath.Join(inbox, "clipboard-20261220-101500.png"), "img", 0o644)
				res, err := sendNamed(t, newPort(), root, [2]string{"captura.png", "img"})
				requireSent(t, res, err, []string{"clipboard-20261220-101500.png"}, []bool{true})
				requireInbox(t, inbox, map[string]string{"clipboard-20261220-101500.png": "img"})
			})

			t.Run("el mismo nombre con otro contenido", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				writeFixture(t, filepath.Join(inbox, "foto.png"), "AAA", 0o644)
				res, err := sendNamed(t, newPort(), root, [2]string{"foto.png", "BBB"})
				requireSent(t, res, err, []string{"foto-1.png"}, []bool{false})
				requireInbox(t, inbox, map[string]string{"foto.png": "AAA", "foto-1.png": "BBB"})
			})

			t.Run("un igual con un nombre que yoby no crearía", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				writeFixture(t, filepath.Join(inbox, "mi foto.png"), "img", 0o644)
				writeFixture(t, filepath.Join(inbox, "a\nb.png"), "img", 0o644)
				res, err := sendNamed(t, newPort(), root, [2]string{"mi foto.png", "img"})
				requireSent(t, res, err, []string{"mi-foto.png"}, []bool{false})
				requireInbox(t, inbox, map[string]string{"mi foto.png": "img", "a\nb.png": "img", "mi-foto.png": "img"})
			})

			t.Run("un enlace con el mismo contenido no se reusa", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				outside := filepath.Join(t.TempDir(), "secreto")
				writeFixture(t, outside, "img", 0o644)
				if err := os.Symlink(outside, filepath.Join(inbox, "foto.png")); err != nil {
					t.Fatal(err)
				}
				res, err := sendNamed(t, newPort(), root, [2]string{"foto.png", "img"})
				requireSent(t, res, err, []string{"foto-1.png"}, []bool{false})
			})

			t.Run("dos iguales en el mismo envío que no estaban", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				res, err := sendNamed(t, newPort(), root, [2]string{"a.png", "img"}, [2]string{"b.png", "img"}, [2]string{"c.txt", "otro"})
				requireSent(t, res, err, []string{"a.png", "a.png", "c.txt"}, []bool{false, true, false})
				requireInbox(t, inbox, map[string]string{"a.png": "img", "c.txt": "otro"})
			})

			t.Run("a.png y b.png iguales que ya estaban", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				writeFixture(t, filepath.Join(inbox, "a.png"), "img", 0o644)
				writeFixture(t, filepath.Join(inbox, "b.png"), "img", 0o644)
				res, err := sendNamed(t, newPort(), root, [2]string{"a.png", "img"}, [2]string{"b.png", "img"})
				requireSent(t, res, err, []string{"a.png", "a.png"}, []bool{true, true})
				// Se prefiere el nombre propuesto: b.png primero elige b.png.
				res, err = sendNamed(t, newPort(), root, [2]string{"b.png", "img"}, [2]string{"a.png", "img"})
				requireSent(t, res, err, []string{"b.png", "b.png"}, []bool{true, true})
				// Sin el propuesto, el primero por nombre.
				res, err = sendNamed(t, newPort(), root, [2]string{"x.png", "img"})
				requireSent(t, res, err, []string{"a.png"}, []bool{true})
				requireInbox(t, inbox, map[string]string{"a.png": "img", "b.png": "img"})
			})

			t.Run("un fallo después de reusar un preexistente lo deja intacto", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				writeFixture(t, filepath.Join(inbox, "pre.png"), "img", 0o644)
				_, err := sendNamed(t, newPort(), root, [2]string{"a.png", "img"}, [2]string{"b.png", "short:corto"})
				requireErrCode(t, err, "send.failed")
				requireInbox(t, inbox, map[string]string{"pre.png": "img"})
			})

			t.Run("un fallo después de reusar algo creado en el mismo envío no deja nada", func(t *testing.T) {
				root, inbox := inboxFixture(t)
				_, err := sendNamed(t, newPort(), root, [2]string{"a.png", "img"}, [2]string{"b.png", "img"}, [2]string{"c.png", "short:corto"})
				requireErrCode(t, err, "send.failed")
				requireInbox(t, inbox, map[string]string{})
			})

			for name, discardErr := range map[string]error{
				"al observar": fmt.Errorf("no se pudo comprobar a.png: %w", syscall.EIO),
				"al borrar":   fmt.Errorf("no se pudo borrar a.png: %w", syscall.EACCES),
			} {
				t.Run("un descarte que falla "+name, func(t *testing.T) {
					root, inbox := inboxFixture(t)
					writeFixture(t, filepath.Join(inbox, "pre.png"), "img", 0o644)
					discardRepeated = func(*local.InboxFile) error { return discardErr }
					t.Cleanup(func() { discardRepeated = func(f *local.InboxFile) error { return f.Abort() } })
					res, err := sendNamed(t, newPort(), root, [2]string{"a.png", "img"})
					requireErrCode(t, err, "send.failed")
					if slices.Contains(res.Reused, true) || len(res.Names) != 0 {
						t.Fatalf("se anunció un reuso: %+v", res)
					}
					if !strings.Contains(err.Error(), "repetida") {
						t.Fatalf("err = %v", err)
					}
					// El preexistente sigue; la copia nueva se deshace como
					// creada por el envío.
					requireInbox(t, inbox, map[string]string{"pre.png": "img"})
				})
			}
		})
	}
}

// inboxPorts son el puerto local y el remoto (por el servidor del target en
// el mismo proceso) para las operaciones de inbox/.
func inboxPorts(t *testing.T) map[string]targetPort {
	return map[string]targetPort{"local": localTarget{}, "remoto": connectRemote(t, localTarget{}).port}
}

func inboxEntryNamed(t *testing.T, entries []inboxEntry, name string) inboxEntry {
	t.Helper()
	for _, e := range entries {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no está %q en %v", name, entries)
	return inboxEntry{}
}

// El listado cruza el servidor sin cambios, con nombres con espacios y
// saltos de línea; sin inbox/, una lista vacía.
func TestTargetServerListInbox(t *testing.T) {
	root, inbox := inboxFixture(t)
	writeFixture(t, filepath.Join(inbox, "foto.png"), "PNG", 0o644)
	writeFixture(t, filepath.Join(inbox, "mi foto.png"), "x", 0o644)
	writeFixture(t, filepath.Join(inbox, "a\nb.txt"), "yy", 0o644)
	if err := os.Mkdir(filepath.Join(inbox, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(inbox, "enlace")); err != nil {
		t.Fatal(err)
	}
	ws := testWsID("ws")
	localList, lerr := localTarget{}.ListInbox(root, ws)
	remoteList, rerr := connectRemote(t, localTarget{}).port.ListInbox(root, ws)
	if lerr != nil || rerr != nil {
		t.Fatalf("local = %v, remoto = %v", lerr, rerr)
	}
	sortEntries := func(es []inboxEntry) {
		slices.SortFunc(es, func(a, b inboxEntry) int { return strings.Compare(a.Name, b.Name) })
	}
	sortEntries(localList)
	sortEntries(remoteList)
	if len(localList) != 3 || len(remoteList) != 3 {
		t.Fatalf("local = %v, remoto = %v", localList, remoteList)
	}
	for i := range localList {
		l, r := localList[i], remoteList[i]
		if l.Name != r.Name || l.Size != r.Size || l.Dev != r.Dev || l.Ino != r.Ino || !l.ModTime.Equal(r.ModTime) || l.Ino == 0 {
			t.Fatalf("entrada %d:\n local  = %#v\n remoto = %#v", i, l, r)
		}
	}
	if got := []string{localList[0].Name, localList[1].Name, localList[2].Name}; !slices.Equal(got, []string{"a\nb.txt", "foto.png", "mi foto.png"}) {
		t.Fatalf("nombres = %q", got)
	}

	for name, port := range inboxPorts(t) {
		t.Run("sin inbox "+name, func(t *testing.T) {
			list, err := port.ListInbox(t.TempDir(), ws)
			if err != nil || list == nil || len(list) != 0 {
				t.Fatalf("list = %#v, err = %v", list, err)
			}
		})
	}
}

// La lectura da lo mismo en local y en remoto: los bytes hasta el tope, y
// inbox.changed si el archivo ya no es el que se listó.
func TestTargetServerReadInbox(t *testing.T) {
	ws, ctx := testWsID("ws"), context.Background()
	for name, port := range inboxPorts(t) {
		t.Run(name, func(t *testing.T) {
			root, inbox := inboxFixture(t)
			content := "\x89PNG\x00\xff\n datos"
			writeFixture(t, filepath.Join(inbox, "a\nb.png"), content, 0o644)
			writeFixture(t, filepath.Join(inbox, "vacio.txt"), "", 0o644)
			list, err := port.ListInbox(root, ws)
			if err != nil {
				t.Fatal(err)
			}
			e := inboxEntryNamed(t, list, "a\nb.png")
			for limit, want := range map[int]string{4: content[:4], 1000: content} {
				if got, err := port.ReadInbox(ctx, root, ws, e, limit); err != nil || string(got) != want {
					t.Fatalf("tope %d: %q, %v", limit, got, err)
				}
			}
			if got, err := port.ReadInbox(ctx, root, ws, inboxEntryNamed(t, list, "vacio.txt"), 10); err != nil || len(got) != 0 {
				t.Fatalf("vacío: %q, %v", got, err)
			}
			if err := os.Remove(filepath.Join(inbox, "a\nb.png")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/etc/passwd", filepath.Join(inbox, "a\nb.png")); err != nil {
				t.Fatal(err)
			}
			_, err = port.ReadInbox(ctx, root, ws, e, 10)
			requireErrCode(t, err, "inbox.changed")
			// Sin inbox/, tampoco está.
			_, err = port.ReadInbox(ctx, t.TempDir(), ws, e, 10)
			requireErrCode(t, err, "inbox.changed")
		})
	}
}

// Un corte durante la lectura es target.ssh_failed.
func TestTargetServerCorteEnReadInbox(t *testing.T) {
	p := blockingInboxPort{started: make(chan struct{}), release: make(chan struct{})}
	conn := connectRemote(t, p)
	t.Cleanup(func() { close(p.release) })
	root, _ := inboxFixture(t)
	errc := make(chan error, 1)
	go func() {
		_, err := conn.port.ReadInbox(context.Background(), root, testWsID("ws"), inboxEntry{Name: "a.png", Dev: 1, Ino: 1}, 10)
		errc <- err
	}()
	<-p.started
	conn.cut()
	select {
	case err := <-errc:
		requireErrCode(t, err, "target.ssh_failed")
	case <-time.After(5 * time.Second):
		t.Fatal("el host no vio el corte")
	}
}

// Borrado, omitido y fallido en la misma llamada, igual en local y remoto.
func TestTargetServerRemoveInbox(t *testing.T) {
	ws := testWsID("ws")
	for name, port := range inboxPorts(t) {
		t.Run(name, func(t *testing.T) {
			root, inbox := inboxFixture(t)
			writeFixture(t, filepath.Join(inbox, "a.png"), "a", 0o644)
			writeFixture(t, filepath.Join(inbox, "b\nc.png"), "b", 0o644)
			writeFixture(t, filepath.Join(inbox, "d.png"), "d", 0o644)
			list, err := port.ListInbox(root, ws)
			if err != nil {
				t.Fatal(err)
			}
			a, b, d := inboxEntryNamed(t, list, "a.png"), inboxEntryNamed(t, list, "b\nc.png"), inboxEntryNamed(t, list, "d.png")
			// b se reemplaza por renombrado después de elegirla.
			writeFixture(t, filepath.Join(inbox, "otro"), "del contenedor", 0o644)
			if err := os.Rename(filepath.Join(inbox, "otro"), filepath.Join(inbox, "b\nc.png")); err != nil {
				t.Fatal(err)
			}
			// El fallo va en medio de una sola llamada: lo que sigue se
			// borra igual.
			bad := inboxEntry{Name: "../fuera", Dev: a.Dev, Ino: a.Ino}
			out, err := port.RemoveInbox(root, ws, []inboxEntry{a, bad, b, d})
			if err != nil {
				t.Fatal(err)
			}
			if len(out) != 4 || out[0] != (removeOutcome{Name: "a.png", Status: removeRemoved}) ||
				out[1].Name != "../fuera" || out[1].Status != removeFailed || out[1].Reason == "" ||
				out[2] != (removeOutcome{Name: "b\nc.png", Status: removeSkipped}) ||
				out[3] != (removeOutcome{Name: "d.png", Status: removeRemoved}) {
				t.Fatalf("out = %#v", out)
			}
			for _, gone := range []string{"a.png", "d.png"} {
				if _, err := os.Lstat(filepath.Join(inbox, gone)); !os.IsNotExist(err) {
					t.Fatalf("%s sigue: %v", gone, err)
				}
			}
			if data, _ := os.ReadFile(filepath.Join(inbox, "b\nc.png")); string(data) != "del contenedor" {
				t.Fatalf("se tocó el reemplazo: %q", data)
			}
			// Sin inbox/: todas omitidas.
			out, err = port.RemoveInbox(t.TempDir(), ws, []inboxEntry{a})
			if err != nil || len(out) != 1 || out[0].Status != removeSkipped {
				t.Fatalf("sin inbox: %#v, %v", out, err)
			}
		})
	}
}

// Si no se puede abrir inbox/, la operación entera falla, sin resultados.
func TestTargetServerInboxNoSeAbre(t *testing.T) {
	ws := testWsID("ws")
	for name, port := range inboxPorts(t) {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			wsDir := filepath.Join(root, "workspaces", "ws")
			if err := os.MkdirAll(wsDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), filepath.Join(wsDir, "inbox")); err != nil {
				t.Fatal(err)
			}
			_, err := port.ListInbox(root, ws)
			requireErrCode(t, err, "inbox.failed")
			out, err := port.RemoveInbox(root, ws, []inboxEntry{{Name: "a.png", Dev: 1, Ino: 1}})
			requireErrCode(t, err, "inbox.failed")
			if out != nil {
				t.Fatalf("resultados con la operación fallida: %#v", out)
			}
		})
	}
}

// blockingInboxPort es un puerto cuyos ReadInbox y RemoveInbox esperan a que
// los suelten.
type blockingInboxPort struct {
	localTarget
	started chan struct{}
	release chan struct{}
}

func (p blockingInboxPort) ReadInbox(ctx context.Context, rootDir string, wsID catalog.ID, entry inboxEntry, limit int) ([]byte, error) {
	close(p.started)
	<-p.release
	return p.localTarget.ReadInbox(ctx, rootDir, wsID, entry, limit)
}

func (p blockingInboxPort) RemoveInbox(rootDir string, wsID catalog.ID, entries []inboxEntry) ([]removeOutcome, error) {
	close(p.started)
	<-p.release
	return p.localTarget.RemoveInbox(rootDir, wsID, entries)
}

// Un corte durante remove_inbox es target.ssh_failed.
func TestTargetServerCorteEnRemoveInbox(t *testing.T) {
	p := blockingInboxPort{started: make(chan struct{}), release: make(chan struct{})}
	conn := connectRemote(t, p)
	t.Cleanup(func() { close(p.release) })
	root, _ := inboxFixture(t)
	errc := make(chan error, 1)
	go func() {
		_, err := conn.port.RemoveInbox(root, testWsID("ws"), []inboxEntry{{Name: "a.png", Dev: 1, Ino: 1}})
		errc <- err
	}()
	<-p.started
	conn.cut()
	select {
	case err := <-errc:
		requireErrCode(t, err, "target.ssh_failed")
	case <-time.After(5 * time.Second):
		t.Fatal("el host no vio el corte")
	}
}

func testWsID(name string) catalog.ID {
	id, err := catalog.ParseID(name)
	if err != nil {
		panic(err)
	}
	return id
}

// La revisión da lo mismo por los dos caminos, y sus fallos llegan con su
// código; un corte de SSH es target.ssh_failed.
func TestTargetServerReviewWork(t *testing.T) {
	ctx := context.Background()
	root, wsDir := reviewFixture(t)
	writeFixture(t, filepath.Join(wsDir, "repositories", "api", "nuevo.go"), "x", 0o600)
	writeFixture(t, filepath.Join(wsDir, "repositories", "notas", "n.txt"), "x", 0o600)
	writeFixture(t, filepath.Join(wsDir, "inbox", "a.png"), "1", 0o600)
	ws := testWsID("ws")

	port := reviewPort()
	c := connectRemote(t, port)
	for _, image := range []string{"exp", "falta"} {
		want, wantErr := port.ReviewWork(ctx, root, ws, image)
		got, gotErr := c.port.ReviewWork(ctx, root, ws, image)
		requireSame(t, "ReviewWork con "+image, want, got, wantErr, gotErr)
	}
	_, err := c.port.ReviewWork(ctx, root, ws, "caido")
	requireErrCode(t, err, "docker.unavailable")

	port.openGitRelay = func(context.Context, local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
		return nil, fmt.Errorf("%w: no arranca", local.ErrGitRelay)
	}
	_, err = connectRemote(t, port).port.ReviewWork(ctx, root, ws, "exp")
	requireErrCode(t, err, "workspace.review_failed")

	started := make(chan struct{})
	port.openGitRelay = func(ctx context.Context, _ local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	cut := connectRemote(t, port)
	go func() { <-started; cut.cut() }()
	_, err = cut.port.ReviewWork(ctx, root, ws, "exp")
	requireErrCode(t, err, "target.ssh_failed")
}

// ADR-0036: lo observado de las cuentas llega igual por el servidor.
func TestTargetServerObserveAgentAccounts(t *testing.T) {
	lt, ports, _ := portPair(t)
	root := filepath.Join(lt.info.Home, "r")
	writeFixture(t, filepath.Join(root, "user/identities/cliente/codex/auth.json"), codexLogin("u1", "o1", "p"), 0o600)
	writeFixture(t, filepath.Join(root, "user/agent-accounts/cliente/codex/rota.json"), "{", 0o600)
	writeFixture(t, filepath.Join(root, "user/agent-accounts/cliente/codex/Nombre Raro.json"), "{", 0o600)
	identity := testWsID("cliente")
	l, lerr := ports["local"].ObserveAgentAccounts(root, identity, "codex")
	r, rerr := ports["remoto"].ObserveAgentAccounts(root, identity, "codex")
	requireSame(t, "ObserveAgentAccounts", l, r, lerr, rerr)
	if l.Session.State != agent.SessionComplete || len(l.Session.Print) != 64 || len(l.Stored) != 1 || !l.Stored[0].Damaged || l.Stored[0].Name.String() != "rota" {
		t.Errorf("observado = %+v", l)
	}
	for name, port := range ports {
		if _, err := port.ObserveAgentAccounts(root, identity, "opencode"); err == nil {
			t.Errorf("%s: un agente sin cuentas debía fallar", name)
		}
	}
}

// leaks dice si data lleva mark, tal cual o en base64.
func leaks(data []byte, mark string) bool {
	if bytes.Contains(data, []byte(mark)) {
		return true
	}
	for pad := range 3 {
		enc := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", pad) + mark))
		// Sin los caracteres que dependen de lo que hay antes y después.
		if bytes.Contains(data, []byte(enc[4:len(enc)-4])) {
			return true
		}
	}
	return false
}

// ADR-0036: ningún token cruza la conexión, en ningún sentido, aunque el
// contenedor lo ponga en un campo de identidad, en la etiqueta o en un archivo
// ilegible. Tampoco sale en los errores ni en los resultados.
func TestTargetServerHidesCredentials(t *testing.T) {
	const mark = "TOKENSEMBRADOPARALAPRUEBA"
	if !leaks([]byte(base64.StdEncoding.EncodeToString([]byte("ab"+mark+"cd"))), mark) || leaks([]byte("otra cosa"), mark) {
		t.Fatal("leaks no detecta la marca")
	}
	e := newAccountEnv(t, true)
	var mu sync.Mutex
	var wire bytes.Buffer
	tap := writerFunc(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return wire.Write(b)
	})
	e.deps.connect = func(ctx context.Context, resolved target.Resolved, _ localTarget) (targetPort, target.Resolved, error) {
		cr, sw := io.Pipe()
		sr, cw := io.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = serveTarget(ctx, io.TeeReader(sr, tap), io.MultiWriter(tap, sw), e.remote.port, "huella")
			_ = sw.Close()
		}()
		client, err := remote.NewClient(cr, cw)
		if err != nil {
			t.Fatal(err)
		}
		rt := newRemoteTarget("srv", client, nil)
		rt.closeConn = func() error {
			_ = cw.Close()
			<-done
			return nil
		}
		return rt, resolved.Expand(rt.Info().Home), nil
	}

	var said strings.Builder
	record := func(res Result, err error) {
		data, _ := json.Marshal(res)
		said.Write(data)
		said.WriteString(res.Text())
		if err != nil {
			fmt.Fprintf(&said, "%v", err)
			if cmdErr, ok := AsError(err); ok {
				data, _ := json.Marshal(ErrorEnvelope{Error: cmdErr})
				said.Write(data)
			}
			for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(inner) {
				said.WriteString(inner.Error())
			}
		}
	}
	state := filepath.Join(filepath.Dir(e.sessionFile("claude")), ".claude.json")
	for id, login := range agentLogins {
		creds := []string{
			login("u1", "o1", mark), login(mark, "o1", mark), login("u1", mark, mark), login(mark+"2", mark, mark),
			`{"otro":"` + mark + `"}`, mark, `{"` + mark + `":`, strings.Replace(login("u1", "o1", mark), "rt-"+mark, "", 1),
		}
		for i, cred := range creds {
			writeFixture(t, state, `{"oauthAccount":{"accountUuid":"u1","organizationUuid":"o1","organizationName":"`+mark+`"}}`, 0o600)
			e.login(id, cred)
			name := fmt.Sprintf("cuenta-%d", i)
			record(e.save(id, name))
			record(e.use(id, name))
			record(e.use(id, "cuenta-0"))
			record(e.add(context.Background(), id, "nueva", func(o *AgentAccountOptions) { o.JSON = true }))
			record(e.list("api-fix"), nil)
			writeFixture(t, state, mark, 0o600)
			record(e.use(id, "cuenta-0"))
			writeFixture(t, e.accountFile(id, "rota"), mark, 0o600)
			record(e.use(id, "rota"))
		}
	}
	if len(e.list("api-fix").Agents[0].Accounts) < 4 {
		t.Fatal("el recorrido no guardó las cuentas")
	}
	mu.Lock()
	defer mu.Unlock()
	if !bytes.Contains(wire.Bytes(), []byte(opObserveAgentAccounts)) || !bytes.Contains(wire.Bytes(), []byte(plan.KindAgentAccountActivate)) {
		t.Fatal("no se registró el protocolo")
	}
	if leaks(wire.Bytes(), mark) {
		t.Error("un token cruzó la conexión")
	}
	if leaks([]byte(said.String()), mark) {
		t.Error("un token salió en un resultado o en un error")
	}
}

// GitCheck cruza la conexión: pasa si el git del target responde, y la falta
// de git llega como local.ErrGitUnavailable, igual que en la máquina actual.
func TestTargetServerGitCheck(t *testing.T) {
	ctx := context.Background()
	ok := connectRemote(t, localTarget{gitCheck: func(context.Context) error { return nil }})
	if err := ok.port.GitCheck(ctx); err != nil {
		t.Fatalf("git presente = %v", err)
	}
	missing := fmt.Errorf("%w: no está en el PATH", local.ErrGitUnavailable)
	lt := localTarget{gitCheck: func(context.Context) error { return missing }}
	conn := connectRemote(t, lt)
	err := conn.port.GitCheck(ctx)
	if !errors.Is(err, local.ErrGitUnavailable) || err.Error() != missing.Error() {
		t.Fatalf("sin git = %v", err)
	}
}

// Sin git en el PATH, la comprobación local falla con ErrGitUnavailable.
func TestLocalGitCheckWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if err := local.GitCheckAvailable(context.Background()); !errors.Is(err, local.ErrGitUnavailable) {
		t.Fatalf("sin git = %v", err)
	}
}

// --- Relevo de Git remoto (ADR-0046) ---

// inProcessBridge es el puente del relevo con el servidor en el proceso, en
// lugar del contenedor.
func inProcessBridge(got *local.GitRelaySessionOptions) relayBridge {
	return func(ctx context.Context, opts local.GitRelaySessionOptions, in io.Reader, out io.Writer, ready func([]string) error) error {
		*got = opts
		var paths []string
		for _, m := range []struct {
			on  bool
			dir string
		}{{opts.MountRepositories, opts.RepositoriesDir}, {opts.MountLanes, opts.LanesDir}, {opts.MountWorktrees, opts.WorktreesDir}} {
			if m.on {
				paths = append(paths, m.dir)
			}
		}
		if err := ready(paths); err != nil {
			return err
		}
		return local.ServeGitRelay(ctx, in, out)
	}
}

// Un paso de worktree, aplicado con el relevo que el target abre por su
// `ssh` propio, crea el worktree en worktrees/ del target.
func TestRemoteGitRelayWorktreeStep(t *testing.T) {
	requireTestGitRelativeWorktrees(t)
	ctx := context.Background()
	root := t.TempDir()
	wsDir := filepath.Join(root, "workspaces", "ws")
	repo := filepath.Join(wsDir, "repositories", "api")
	head := initTestRepo(t, repo, "main")
	if err := os.MkdirAll(filepath.Join(wsDir, "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	var got local.GitRelaySessionOptions
	r := &transferRunner{noise: loginNoise, handler: func(in io.Reader, out io.Writer) error {
		return serveTargetRelay(ctx, in, out, os.Getuid(), os.Getgid(), func(context.Context) (local.GitRelayIdentity, error) {
			return local.GitRelayIdentity{UserName: "T", UserEmail: "t@example.test"}, nil
		}, inProcessBridge(&got))
	}}
	port := transferTarget(r)
	sess, err := port.OpenGitRelay(ctx, gitRelayRequest{Root: root, Workspace: "ws", Image: "sha256:img"})
	if err != nil {
		t.Fatalf("OpenGitRelay: %v", err)
	}
	if args := strings.Join(r.args[0], " "); !strings.HasSuffix(args, "'"+TargetRelayHiddenSubcommand+"'") {
		t.Errorf("ssh no corre el subcomando del relevo: %s", args)
	}
	if !got.MountRepositories || got.MountLanes || !got.MountWorktrees || got.ReadOnly || got.Identity.UserEmail != "t@example.test" {
		t.Errorf("opciones del relevo en el target = %+v", got)
	}
	wt := filepath.Join(wsDir, "worktrees", "fix", "api")
	var p plan.Plan
	p.Add(plan.GitWorktreeAddStep{RepoDir: got.RepositoriesDir + "/api", WorktreeDir: wt, Branch: "fix", CreateBranch: true, StartCommit: head})
	if err := local.NewExecutor().Apply(sess.WithContext(ctx), p); err != nil {
		t.Fatalf("aplicar el paso de worktree por el relevo remoto: %v", err)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if branch := runGitTest(t, wt, "branch", "--show-current"); branch != "fix" {
		t.Errorf("el worktree quedó en %q, quería fix", branch)
	}
}

// Un pedido inválido o un relevo que no arranca vuelven como error tipado,
// sin bytes del relevo.
func TestRemoteGitRelayFails(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	failing := func(context.Context, local.GitRelaySessionOptions, io.Reader, io.Writer, func([]string) error) error {
		return local.ErrDockerUnavailable
	}
	r := &transferRunner{noise: loginNoise, handler: func(in io.Reader, out io.Writer) error {
		return serveTargetRelay(ctx, in, out, 1000, 1000, nil, failing)
	}}
	_, err := transferTarget(r).OpenGitRelay(ctx, gitRelayRequest{Root: root, Workspace: "ws", Image: "img", ReadOnly: true})
	requireErrCode(t, err, "docker.unavailable")
	_, err = transferTarget(r).OpenGitRelay(ctx, gitRelayRequest{Root: root, Workspace: "../x", Image: "img"})
	requireErrCode(t, err, "git.relay")
}

// relayAwareRunner es el ssh de los tests remotos: el relevo de Git
// (`__target-relay`) corre en el proceso, con el servidor del relevo en
// lugar del contenedor; lo demás va al Runner de siempre.
type relayAwareRunner struct {
	remote.Runner
	uid int
}

func (r *relayAwareRunner) Start(ctx context.Context, args []string) (remote.Proc, error) {
	if len(args) == 0 || !strings.Contains(args[len(args)-1], TargetRelayHiddenSubcommand) {
		return r.Runner.Start(ctx, args)
	}
	relay := &transferRunner{handler: func(in io.Reader, out io.Writer) error {
		return serveTargetRelay(context.Background(), in, out, r.uid, r.uid, func(context.Context) (local.GitRelayIdentity, error) {
			return local.GitRelayIdentity{}, nil
		}, inProcessBridge(new(local.GitRelaySessionOptions)))
	}}
	return relay.Start(ctx, args)
}

// Las operaciones de los servicios dan lo mismo por el protocolo que en local.
func TestTargetServerServices(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	wsDir := filepath.Join(root, "workspaces", "api")
	writeFixture(t, filepath.Join(wsDir, ".yoby", workspace.ServicesSecretFile), "secreto", 0o600)
	fragment := []byte("services: {}\x00\xff")
	lt := localTarget{
		dockerFind: func(_ context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			var out []local.ContainerInfo
			for i, svc := range []string{workspace.ComposeService, "postgres"} {
				out = append(out, local.ContainerInfo{ID: fmt.Sprint(i), StartedAt: "t1", ExitCode: 3, ImageRef: "postgres:17",
					Mounts: []local.ContainerMount{{Type: "volume", Name: "pg"}},
					Labels: map[string]string{workspace.LabelComposeProject: labels[workspace.LabelComposeProject], workspace.LabelComposeService: svc}})
			}
			return out, nil
		},
		services: serviceDocker{
			volumes: func(_ context.Context, project string) ([]local.VolumeInfo, error) {
				return []local.VolumeInfo{{Name: project + "_pg", Labels: map[string]string{"a": "b"}}}, nil
			},
			composeConfig: func(_ context.Context, in []byte) ([]byte, error) { return append([]byte("ok"), in...), nil },
			composeCheck: func(_ context.Context, project string, file []byte) error {
				return &local.CommandError{Op: "docker compose config", ExitCode: 15, Output: project + string(file[:8])}
			},
			logs: func(_ context.Context, id string, tail int) (string, error) {
				return fmt.Sprintf("%s %d\x1b\n", id, tail), nil
			},
		},
	}
	rt := connectRemote(t, lt).port

	want, err := lt.ObserveServices(ctx, root, "p")
	if err != nil || len(want.Containers) != 1 || want.RootHash != local.RootHash(root) {
		t.Fatalf("local = %+v, %v", want, err)
	}
	got, err := rt.ObserveServices(ctx, root, "p")
	requireSame(t, "ObserveServices", want, got, nil, err)
	config, err := rt.ComposeConfig(ctx, fragment)
	if err != nil || string(config) != "ok"+string(fragment) {
		t.Errorf("ComposeConfig = %q, %v", config, err)
	}
	var cmdErr *local.CommandError
	if err := rt.ComposeCheck(ctx, "p", fragment); !errors.As(err, &cmdErr) || !strings.Contains(cmdErr.Tail(3), "pservices") {
		t.Errorf("ComposeCheck = %v", err)
	}
	if out, err := rt.ContainerLogs(ctx, "c", 10); err != nil || out != "c 10\x1b\n" {
		t.Errorf("ContainerLogs = %q, %v", out, err)
	}
	for _, port := range []targetPort{lt, rt} {
		if data, err := port.ReadMetaFile(wsDir, workspace.ServicesSecretFile); err != nil || string(data) != "secreto" {
			t.Errorf("ReadMetaFile = %q, %v", data, err)
		}
		if data, err := port.ReadMetaFile(wsDir, workspace.TunnelsFile); err != nil || data != nil {
			t.Errorf("sin archivo = %q, %v", data, err)
		}
		if _, err := port.ReadMetaFile(wsDir, "../../../etc/passwd"); err == nil {
			t.Error("leyó un archivo que no es de .yoby/")
		}
	}
}

// `service logs --follow` en remoto: la salida llega tal cual, termina con el
// servicio, y al cortarla no queda nadie siguiéndola en el target.
func TestFollowLogsRemote(t *testing.T) {
	stopped := make(chan struct{})
	serve := func(follow func(context.Context, string, int, io.Writer) error) *remoteTarget {
		return transferTarget(&transferRunner{noise: loginNoise, handler: func(in io.Reader, out io.Writer) error {
			return serveTargetLogs(context.Background(), follow, in, out)
		}})
	}
	var out bytes.Buffer
	rt := serve(func(_ context.Context, id string, tail int, w io.Writer) error {
		_, err := fmt.Fprintf(w, "%s %d\x00\n", id, tail)
		return err
	})
	if err := rt.FollowLogs(context.Background(), "abc", 200, &out); err != nil || out.String() != "abc 200\x00\n" {
		t.Fatalf("salida = %q, %v", out.String(), err)
	}
	rt = serve(func(context.Context, string, int, io.Writer) error { return errors.New("no existe el contenedor") })
	if err := rt.FollowLogs(context.Background(), "abc", 200, io.Discard); err == nil || !strings.Contains(err.Error(), "no existe") {
		t.Fatalf("error = %v", err)
	}
	rt = serve(func(ctx context.Context, _ string, _ int, w io.Writer) error {
		_, _ = io.WriteString(w, "primera\n")
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	seen := writerFunc(func(b []byte) (int, error) { cancel(); return len(b), nil })
	if err := rt.FollowLogs(ctx, "abc", 200, seen); !isBrokenLogs(ctx, err) {
		t.Fatalf("cortado = %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("quedó siguiendo la salida en el target")
	}
}
