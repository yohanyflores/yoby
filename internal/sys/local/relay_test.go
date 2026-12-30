package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/sys/docker"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

type fakeRelayProc struct {
	stdin        io.WriteCloser
	stdout       io.ReadCloser
	stderrText   string
	stopErr      error
	classifyFunc func(ctx context.Context, cause error) error
}

func (f *fakeRelayProc) Stdin() io.WriteCloser      { return f.stdin }
func (f *fakeRelayProc) Stdout() io.ReadCloser      { return f.stdout }
func (f *fakeRelayProc) Stderr() string             { return f.stderrText }
func (f *fakeRelayProc) Stop(_ time.Duration) error { _ = f.stdin.Close(); return f.stopErr }
func (f *fakeRelayProc) ClassifyFailure(ctx context.Context, cause error) error {
	if f.classifyFunc != nil {
		return f.classifyFunc(ctx, cause)
	}
	return cause
}

func TestCleanupOrphanRelays(t *testing.T) {
	ctx := context.Background()
	wantRoot := docker.RelayRootHash("/real/root")
	otherRoot := docker.RelayRootHash("/other/root")

	var removed []string
	rt := relayRuntime{
		listRelays: func(_ context.Context, filter docker.RelayFilter) ([]docker.RelayContainerInfo, error) {
			if filter.RootHash != wantRoot || filter.Workspace != "api-fix" || filter.PIDNS != "4026531836" {
				t.Errorf("filtro inesperado en listRelays: %+v", filter)
			}
			// Devolver mezcla intencionada (como si docker ps no hubiera filtrado todo)
			// para comprobar la defensa en profundidad por etiquetas y por PID/pid_start.
			return []docker.RelayContainerInfo{
				{ID: "alive-same", Relay: "1", RootHash: wantRoot, Workspace: "api-fix", PID: "1001", PIDStart: "50000", PIDNS: "4026531836"},
				{ID: "dead-missing", Relay: "1", RootHash: wantRoot, Workspace: "api-fix", PID: "1002", PIDStart: "50001", PIDNS: "4026531836"},
				{ID: "reused-pid", Relay: "1", RootHash: wantRoot, Workspace: "api-fix", PID: "1003", PIDStart: "50002", PIDNS: "4026531836"},
				{ID: "other-root", Relay: "1", RootHash: otherRoot, Workspace: "api-fix", PID: "1004", PIDStart: "50003", PIDNS: "4026531836"},
				{ID: "other-ws", Relay: "1", RootHash: wantRoot, Workspace: "otra-ws", PID: "1005", PIDStart: "50004", PIDNS: "4026531836"},
				{ID: "other-ns", Relay: "1", RootHash: wantRoot, Workspace: "api-fix", PID: "1006", PIDStart: "50005", PIDNS: "9999999999"},
			}, nil
		},
		readPIDStart: func(pid int) (string, error) {
			switch pid {
			case 1001:
				return "50000", nil // proceso vivo con el mismo instante de arranque
			case 1002:
				return "", os.ErrNotExist // proceso muerto
			case 1003:
				return "99999", nil // PID reutilizado por otro proceso más reciente
			default:
				return "", os.ErrNotExist
			}
		},
		removeRelay: func(_ context.Context, id string) error {
			removed = append(removed, id)
			return nil
		},
	}

	if err := cleanupOrphanRelays(ctx, wantRoot, "api-fix", "4026531836", rt); err != nil {
		t.Fatalf("cleanupOrphanRelays: %v", err)
	}
	wantRemoved := []string{"dead-missing", "reused-pid"}
	if !slices.Equal(removed, wantRemoved) {
		t.Fatalf("contenedores eliminados = %q, quería %q", removed, wantRemoved)
	}
}

func TestCleanupOrphanRelaysIgnoresRacedDockerRm(t *testing.T) {
	ctx := context.Background()
	fakeBin := t.TempDir()
	logFile := filepath.Join(fakeBin, "rm.log")

	// Fake docker que devuelve No such container para cid-1 y removal in progress para cid-2.
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "rm" ]; then
  echo "$@" >> %q
  case "$*" in
    *cid-1*)
      echo "Error response from daemon: No such container: cid-1" >&2
      exit 1
      ;;
    *cid-2*)
      echo "Error response from daemon: removal of container cid-2 is already in progress" >&2
      exit 1
      ;;
  esac
fi
exit 0
`, logFile)
	if err := os.WriteFile(filepath.Join(fakeBin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)

	wantRoot := docker.RelayRootHash("/real/root")
	rt := relayRuntime{
		listRelays: func(_ context.Context, _ docker.RelayFilter) ([]docker.RelayContainerInfo, error) {
			return []docker.RelayContainerInfo{
				{ID: "cid-1", Relay: "1", RootHash: wantRoot, Workspace: "ws", PID: "9001", PIDStart: "111", PIDNS: "4026"},
				{ID: "cid-2", Relay: "1", RootHash: wantRoot, Workspace: "ws", PID: "9002", PIDStart: "222", PIDNS: "4026"},
			}, nil
		},
		readPIDStart: func(_ int) (string, error) { return "", os.ErrNotExist },
		removeRelay:  docker.RemoveRelayContainer,
	}

	if err := cleanupOrphanRelays(ctx, wantRoot, "ws", "4026", rt); err != nil {
		t.Fatalf("cleanupOrphanRelays debía ignorar No such container y removal in progress: %v", err)
	}
	rawLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("leer rm.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawLog)), "\n")
	if len(lines) != 2 {
		t.Fatalf("esperaba 2 invocaciones a docker rm, obtuvo %d: %q", len(lines), lines)
	}
}

func TestOpenGitRelaySessionAndServeGitRelay(t *testing.T) {
	ctx := context.Background()

	// Preparar raíz real + enlace simbólico a la raíz, y ejecutable real + enlace simbólico.
	base := t.TempDir()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	realBase = filepath.Clean(realBase)

	realRoot := filepath.Join(realBase, "real-root")
	reposDir := filepath.Join(realRoot, "workspaces", "api-fix", "repositories")
	repoDir := filepath.Join(reposDir, "api")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(realBase, "link-root")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatal(err)
	}

	realBin := filepath.Join(realBase, "yoby-real")
	if err := os.WriteFile(realBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkBin := filepath.Join(realBase, "yoby-link")
	if err := os.Symlink(realBin, linkBin); err != nil {
		t.Fatal(err)
	}

	// Inicializar un repo git real dentro de repositories/api.
	initCmd := func(args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = repoDir
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.test",
		)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	initCmd("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("hola\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initCmd("add", ".")
	initCmd("commit", "-m", "init")
	wantHead := initCmd("rev-parse", "HEAD")

	var gotRunOpts docker.RelayRunOptions
	srvDone := make(chan error, 1)

	rt := relayRuntime{
		executable:   func() (string, error) { return linkBin, nil },
		getpid:       func() int { return 7777 },
		readPIDStart: func(_ int) (string, error) { return "123456", nil },
		readPIDNS:    func() (string, error) { return "4026531836", nil },
		listRelays: func(_ context.Context, _ docker.RelayFilter) ([]docker.RelayContainerInfo, error) {
			return nil, nil
		},
		removeRelay: func(_ context.Context, _ string) error { return nil },
		startRelay: func(c context.Context, opts docker.RelayRunOptions) (relayProcessHandle, error) {
			gotRunOpts = opts
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			go func() {
				err := ServeGitRelay(c, inR, outW)
				_ = outW.Close()
				_ = inR.Close()
				srvDone <- err
			}()
			return &fakeRelayProc{
				stdin:  inW,
				stdout: outR,
			}, nil
		},
		probeDaemon: func(_ context.Context) error { return nil },
	}

	sess, err := openGitRelaySessionWithRuntime(ctx, GitRelaySessionOptions{
		Image:             "sha256:exp",
		RootDir:           linkRoot,
		Workspace:         "api-fix",
		WorkspaceDir:      filepath.Join(realRoot, "workspaces", "api-fix"),
		RepositoriesDir:   reposDir,
		MountRepositories: true,
		LanesDir:          filepath.Join(realRoot, "workspaces", "api-fix", "lanes"),
		MountLanes:        false, // lanes/ no existe todavía
		UID:               1000,
		GID:               1000,
		Identity: GitRelayIdentity{
			UserName:  "Relay User",
			UserEmail: "relay@example.test",
		},
	}, rt)
	if err != nil {
		t.Fatalf("openGitRelaySessionWithRuntime: %v", err)
	}

	if gotRunOpts.BinaryPath != realBin {
		t.Errorf("BinaryPath = %q, quería resuelto %q", gotRunOpts.BinaryPath, realBin)
	}
	if wantHash := docker.RelayRootHash(realRoot); gotRunOpts.RootHash != wantHash {
		t.Errorf("RootHash = %q, quería hash de raíz resuelta %q", gotRunOpts.RootHash, wantHash)
	}
	if gotRunOpts.RepositoriesDir != reposDir {
		t.Errorf("RepositoriesDir = %q, quería %q", gotRunOpts.RepositoriesDir, reposDir)
	}
	if gotRunOpts.LanesDir != "" {
		t.Errorf("LanesDir debía quedar vacío con MountLanes=false, obtuvo %q", gotRunOpts.LanesDir)
	}

	gotHead, err := git.ResolveCommit(sess.WithContext(ctx), repoDir, "HEAD")
	if err != nil {
		t.Fatalf("git.ResolveCommit a través de GitRelaySession: %v", err)
	}
	if gotHead != wantHead {
		t.Fatalf("ResolveCommit = %q, quería %q", gotHead, wantHead)
	}

	if err := sess.Close(); err != nil {
		t.Fatalf("sess.Close: %v", err)
	}
	select {
	case <-srvDone:
	case <-time.After(3 * time.Second):
		t.Fatal("ServeGitRelay no terminó al cerrar sesión")
	}

	// Ruta bajo /proc, /sys, /dev o /opt/yoby rechazada antes de arrancar Docker.
	for _, bad := range []string{"/proc/ws", "/sys/ws", "/dev/ws", "/opt/yoby/ws"} {
		_, err := openGitRelaySessionWithRuntime(ctx, GitRelaySessionOptions{
			Image:        "img",
			RootDir:      realRoot,
			Workspace:    "api-fix",
			WorkspaceDir: bad,
		}, rt)
		if !errors.Is(err, ErrGitRelay) {
			t.Errorf("esperaba ErrGitRelay para WorkspaceDir=%q, obtuvo %v", bad, err)
		}
	}

	// B1-B7: RepositoriesDir y LanesDir deben ser WorkspaceDir/repositories y WorkspaceDir/lanes.
	wsDir := filepath.Join(realRoot, "workspaces", "api-fix")
	if _, err := openGitRelaySessionWithRuntime(ctx, GitRelaySessionOptions{
		Image:             "img",
		RootDir:           realRoot,
		Workspace:         "api-fix",
		WorkspaceDir:      wsDir,
		RepositoriesDir:   filepath.Join(realRoot, "workspaces", "otro", "repositories"),
		MountRepositories: true,
	}, rt); !errors.Is(err, ErrGitRelay) {
		t.Errorf("esperaba ErrGitRelay cuando RepositoriesDir no coincide con WorkspaceDir/repositories, obtuvo %v", err)
	}
	if _, err := openGitRelaySessionWithRuntime(ctx, GitRelaySessionOptions{
		Image:        "img",
		RootDir:      realRoot,
		Workspace:    "api-fix",
		WorkspaceDir: wsDir,
		LanesDir:     filepath.Join(realRoot, "workspaces", "otro", "lanes"),
		MountLanes:   true,
	}, rt); !errors.Is(err, ErrGitRelay) {
		t.Errorf("esperaba ErrGitRelay cuando LanesDir no coincide con WorkspaceDir/lanes, obtuvo %v", err)
	}
}

// TestHelperRelayServer actúa como subproceso servidor del relevo cuando
// YOBY_TEST_RELAY_HELPER=1, permitiendo probar el ciclo completo sobre
// docker.StartRelay con un proceso hijo real.
func TestHelperRelayServer(t *testing.T) {
	if os.Getenv("YOBY_TEST_RELAY_HELPER") != "1" {
		return
	}
	_ = ServeGitRelay(context.Background(), os.Stdin, os.Stdout)
	os.Exit(0)
}

func TestOpenGitRelaySessionSurvivesCancelWithWithoutCancel(t *testing.T) {
	// B1-A2: cancelar el contexto con que se abrió la sesión NO mata el relevo;
	// una operación posterior con context.WithoutCancel(ctx) completa bien y el
	// relevo termina solo con Close().
	base := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = filepath.Clean(resolved)
	}
	rootDir := filepath.Join(base, "root")
	wsDir := filepath.Join(rootDir, "workspaces", "api-fix")
	reposDir := filepath.Join(wsDir, "repositories")
	repoDir := filepath.Join(reposDir, "api")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = repoDir
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.test",
		)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "a.txt"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "init")
	wantHead := runGit("rev-parse", "HEAD")

	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fakeBin := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "ps" ]; then
  exit 0
fi
if [ "$1" = "run" ]; then
  YOBY_TEST_RELAY_HELPER=1 exec %q -test.run='^TestHelperRelayServer$'
fi
exit 0
`, testBin)
	if err := os.WriteFile(filepath.Join(fakeBin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(context.Background())
	sess, err := OpenGitRelaySession(ctx, GitRelaySessionOptions{
		Image:             "sha256:exp",
		RootDir:           rootDir,
		Workspace:         "api-fix",
		WorkspaceDir:      wsDir,
		RepositoriesDir:   reposDir,
		MountRepositories: true,
		UID:               os.Getuid(),
		GID:               os.Getgid(),
	})
	if err != nil {
		t.Fatalf("OpenGitRelaySession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Cancelar el contexto original: el proceso del relevo no debe morir.
	cancel()

	// Operar con WithoutCancel(ctx) sobre la misma sesión del relevo debe funcionar.
	gotHead, err := git.ResolveCommit(sess.WithContext(context.WithoutCancel(ctx)), repoDir, "HEAD")
	if err != nil {
		t.Fatalf("ResolveCommit con WithoutCancel tras cancelar ctx falló: %v", err)
	}
	if gotHead != wantHead {
		t.Fatalf("ResolveCommit = %q, quería %q", gotHead, wantHead)
	}

	if err := sess.Close(); err != nil {
		t.Fatalf("sess.Close: %v", err)
	}
}

func TestGitRelayErrorClassification(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	binFile := filepath.Join(base, "yoby")
	if err := os.WriteFile(binFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	baseOpts := GitRelaySessionOptions{
		Image:        "sha256:exp",
		RootDir:      base,
		Workspace:    "api-fix",
		WorkspaceDir: filepath.Join(base, "workspaces", "api-fix"),
		UID:          1000,
		GID:          1000,
	}

	t.Run("daemon caído durante limpieza devuelve ErrDockerUnavailable y no ErrGitRelay", func(t *testing.T) {
		rt := relayRuntime{
			executable:   func() (string, error) { return binFile, nil },
			getpid:       func() int { return 100 },
			readPIDStart: func(_ int) (string, error) { return "10", nil },
			readPIDNS:    func() (string, error) { return "4026", nil },
			listRelays: func(_ context.Context, _ docker.RelayFilter) ([]docker.RelayContainerInfo, error) {
				return nil, fmt.Errorf("%w: cannot connect", ErrDockerUnavailable)
			},
		}
		_, err := openGitRelaySessionWithRuntime(ctx, baseOpts, rt)
		if !errors.Is(err, ErrDockerUnavailable) {
			t.Fatalf("esperaba ErrDockerUnavailable, obtuvo: %v", err)
		}
		if errors.Is(err, ErrGitRelay) {
			t.Fatalf("no debía envolver ErrGitRelay cuando Docker no responde: %v", err)
		}
	})

	t.Run("daemon caído al arrancar docker run devuelve ErrDockerUnavailable", func(t *testing.T) {
		fakeBin := t.TempDir()
		script := `#!/bin/sh
if [ "$1" = "ps" ]; then
  exit 0
fi
if [ "$1" = "run" ]; then
  echo "docker: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?." >&2
  exit 125
fi
exit 1
`
		if err := os.WriteFile(filepath.Join(fakeBin, "docker"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", fakeBin)

		rt := defaultRelayRuntime()
		rt.executable = func() (string, error) { return binFile, nil }
		_, err := openGitRelaySessionWithRuntime(ctx, baseOpts, rt)
		if !errors.Is(err, ErrDockerUnavailable) {
			t.Fatalf("esperaba ErrDockerUnavailable cuando docker run no conecta al daemon, obtuvo: %v", err)
		}
		if errors.Is(err, ErrGitRelay) {
			t.Fatalf("no debía envolver ErrGitRelay: %v", err)
		}
	})

	t.Run("daemon vivo y contenedor falla al iniciar devuelve ErrGitRelay y no ErrDockerUnavailable", func(t *testing.T) {
		fakeBin := t.TempDir()
		script := `#!/bin/sh
if [ "$1" = "ps" ]; then
  exit 0
fi
if [ "$1" = "info" ]; then
  echo "28.0.0"
  exit 0
fi
if [ "$1" = "run" ]; then
  echo "Error response from daemon: failed to create task for container: exec format error" >&2
  exit 127
fi
exit 0
`
		if err := os.WriteFile(filepath.Join(fakeBin, "docker"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", fakeBin)

		rt := defaultRelayRuntime()
		rt.executable = func() (string, error) { return binFile, nil }
		_, err := openGitRelaySessionWithRuntime(ctx, baseOpts, rt)
		if !errors.Is(err, ErrGitRelay) {
			t.Fatalf("esperaba ErrGitRelay cuando el contenedor falla con daemon vivo, obtuvo: %v", err)
		}
		if errors.Is(err, ErrDockerUnavailable) {
			t.Fatalf("no debía envolver ErrDockerUnavailable con daemon vivo: %v", err)
		}
	})

	t.Run("ClassifyError durante sesión distingue daemon caído vs caída del relevo", func(t *testing.T) {
		sessDown := &GitRelaySession{
			probeDaemon: func(_ context.Context) error {
				return fmt.Errorf("%w: daemon detenido", ErrDockerUnavailable)
			},
		}
		errDown := sessDown.ClassifyError(ctx, fmt.Errorf("EOF: %w", ErrGitRelay))
		if !errors.Is(errDown, ErrDockerUnavailable) {
			t.Fatalf("esperaba ErrDockerUnavailable con daemon caído, obtuvo: %v", errDown)
		}

		sessAlive := &GitRelaySession{
			probeDaemon: func(_ context.Context) error { return nil },
		}
		errAlive := sessAlive.ClassifyError(ctx, fmt.Errorf("EOF: %w", ErrGitRelay))
		if !errors.Is(errAlive, ErrGitRelay) || errors.Is(errAlive, ErrDockerUnavailable) {
			t.Fatalf("esperaba ErrGitRelay sin ErrDockerUnavailable con daemon vivo, obtuvo: %v", errAlive)
		}
	})
}

// inProcessRelayRuntime es un runtime cuyo «contenedor» es el servidor del
// relevo en el proceso; got recibe las opciones con que se arrancó.
func inProcessRelayRuntime(got *docker.RelayRunOptions) relayRuntime {
	return relayRuntime{
		executable:   os.Executable,
		getpid:       func() int { return 7777 },
		readPIDStart: func(_ int) (string, error) { return "123456", nil },
		readPIDNS:    func() (string, error) { return "4026531836", nil },
		listRelays: func(_ context.Context, _ docker.RelayFilter) ([]docker.RelayContainerInfo, error) {
			return nil, nil
		},
		removeRelay: func(_ context.Context, _ string) error { return nil },
		startRelay: func(c context.Context, opts docker.RelayRunOptions) (relayProcessHandle, error) {
			*got = opts
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			go func() {
				_ = ServeGitRelay(c, inR, outW)
				_ = outW.Close()
				_ = inR.Close()
			}()
			return &fakeRelayProc{stdin: inW, stdout: outR}, nil
		},
		probeDaemon: func(_ context.Context) error { return nil },
	}
}

// ADR-0046: el relevo monta worktrees/ en su misma ruta, solo si se pide, y
// rechaza una ruta que no es la del workspace.
func TestGitRelayWorktreesMount(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	wsDir := filepath.Join(root, "workspaces", "api-fix")
	for _, d := range []string{"repositories", "lanes", "worktrees"} {
		if err := os.MkdirAll(filepath.Join(wsDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	base := GitRelaySessionOptions{
		Image: "img", RootDir: root, Workspace: "api-fix", WorkspaceDir: wsDir,
		RepositoriesDir: filepath.Join(wsDir, "repositories"), MountRepositories: true,
		LanesDir: filepath.Join(wsDir, "lanes"), MountLanes: true,
		WorktreesDir: filepath.Join(wsDir, "worktrees"),
	}
	for _, tc := range []struct {
		name  string
		mount bool
		want  string
	}{
		{"con worktrees/", true, filepath.Join(wsDir, "worktrees")},
		{"sin worktrees/", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got docker.RelayRunOptions
			opts := base
			opts.MountWorktrees = tc.mount
			sess, err := openGitRelaySessionWithRuntime(ctx, opts, inProcessRelayRuntime(&got))
			if err != nil {
				t.Fatal(err)
			}
			defer sess.Close()
			if got.WorktreesDir != tc.want {
				t.Errorf("WorktreesDir = %q, quería %q", got.WorktreesDir, tc.want)
			}
		})
	}
	t.Run("ruta ajena", func(t *testing.T) {
		var got docker.RelayRunOptions
		opts := base
		opts.MountWorktrees = true
		opts.WorktreesDir = filepath.Join(root, "workspaces", "otro", "worktrees")
		if _, err := openGitRelaySessionWithRuntime(ctx, opts, inProcessRelayRuntime(&got)); !errors.Is(err, ErrGitRelay) {
			t.Errorf("esperaba ErrGitRelay con una carpeta de worktrees ajena, obtuvo %v", err)
		}
	})
}

// BridgeGitRelay le da al host las rutas montadas y le pasa los bytes del
// relevo: un cliente del otro lado habla el protocolo como con un contenedor
// local (ADR-0046).
func TestBridgeGitRelay(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	wsDir := filepath.Join(root, "workspaces", "api-fix")
	repoDir := filepath.Join(wsDir, "repositories", "api")
	if err := os.MkdirAll(filepath.Join(wsDir, "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repoDir, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	c := exec.Command("git", "-C", repoDir, "-c", "user.name=T", "-c", "user.email=t@example.test", "commit", "-q", "--allow-empty", "-m", "x")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	opts := GitRelaySessionOptions{
		Image: "img", RootDir: root, Workspace: "api-fix", WorkspaceDir: wsDir,
		RepositoriesDir: filepath.Join(wsDir, "repositories"), MountRepositories: true,
		WorktreesDir: filepath.Join(wsDir, "worktrees"), MountWorktrees: true,
	}

	hostToTargetR, hostToTargetW := io.Pipe()
	targetToHostR, targetToHostW := io.Pipe()
	mounts := make(chan []string, 1)
	bridgeDone := make(chan error, 1)
	var got docker.RelayRunOptions
	go func() {
		err := bridgeGitRelayWithRuntime(ctx, opts, hostToTargetR, targetToHostW, func(paths []string) error {
			mounts <- paths
			return nil
		}, inProcessRelayRuntime(&got))
		_ = targetToHostW.Close()
		bridgeDone <- err
	}()
	var paths []string
	select {
	case paths = <-mounts:
	case err := <-bridgeDone:
		t.Fatalf("el puente terminó antes de arrancar el relevo: %v", err)
	}
	want := []string{filepath.Join(wsDir, "repositories"), filepath.Join(wsDir, "worktrees")}
	if !slices.Equal(paths, want) {
		t.Fatalf("rutas montadas = %q, quería %q", paths, want)
	}
	sess, err := DialGitRelay(ctx, targetToHostR, hostToTargetW, GitRelayIdentity{}, paths, nil)
	if err != nil {
		t.Fatalf("DialGitRelay: %v", err)
	}
	if _, err := git.ResolveCommit(sess.WithContext(ctx), repoDir, "HEAD"); err != nil {
		t.Fatalf("ResolveCommit por el puente: %v", err)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case err := <-bridgeDone:
		if err != nil {
			t.Fatalf("el puente terminó con %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("el puente no terminó al cerrar la sesión")
	}
}
