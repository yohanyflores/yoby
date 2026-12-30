package commands

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/target"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

type fakeLaneSessionStore struct {
	mu           sync.Mutex
	lanesDir     string
	statOverride string
	sockByLane   map[string]string
	stateBySock  map[string]string // raw output of `zellij list-sessions --no-formatting`
	killErr      error
	deleteErr    error
	clearRefErr  error
	onKill       func(lane, sock string)
	onAttach     func(step plan.AttachStep) error
}

func newFakeLaneSessionStore(lanesDir string) *fakeLaneSessionStore {
	return &fakeLaneSessionStore{
		lanesDir:    lanesDir,
		sockByLane:  map[string]string{},
		stateBySock: map[string]string{},
	}
}

func (s *fakeLaneSessionStore) exec(_ context.Context, _ string, _ string, _ string, env map[string]string, args ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(args) >= 4 && args[0] == "stat" && args[3] == workspace.ContainerLanesDir {
		if s.statOverride != "" {
			return s.statOverride + "\n", nil
		}
		info, err := os.Stat(s.lanesDir)
		if err != nil {
			return "", err
		}
		st := info.Sys().(*syscall.Stat_t)
		return fmt.Sprintf("%d:%d\n", st.Dev, st.Ino), nil
	}
	if len(args) >= 4 && args[0] == "sh" && args[1] == "-c" && strings.Contains(args[2], "cat --") {
		stateFile := args[4]
		lane := strings.TrimSuffix(filepath.Base(stateFile), ".sockdir")
		return s.sockByLane[lane], nil
	}
	if len(args) >= 2 && args[0] == "zellij" && args[1] == "list-sessions" {
		sock := env["ZELLIJ_SOCKET_DIR"]
		out := s.stateBySock[sock]
		if strings.TrimSpace(out) == "" {
			return "", &local.CommandError{Op: "docker exec", ExitCode: 1, Output: "No active zellij sessions found.\n"}
		}
		return out, nil
	}
	return "", nil
}

func (s *fakeLaneSessionStore) applyExec(step plan.ExecStep) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	args := step.Args
	if len(args) >= 5 && args[0] == "sh" && args[1] == "-c" && strings.Contains(args[2], "mkdir -p /tmp/yl") {
		sock := args[4]
		stateFile := args[5]
		lane := strings.TrimSuffix(filepath.Base(stateFile), ".sockdir")
		s.sockByLane[lane] = sock
		return nil
	}
	if len(args) >= 5 && args[0] == "sh" && args[1] == "-c" && strings.Contains(args[2], "rm -f --") {
		if s.clearRefErr != nil {
			return s.clearRefErr
		}
		stateFile := args[4]
		sock := args[5]
		lane := strings.TrimSuffix(filepath.Base(stateFile), ".sockdir")
		delete(s.sockByLane, lane)
		delete(s.stateBySock, sock)
		return nil
	}
	if len(args) >= 4 && args[0] == "zellij" && args[1] == "attach" && args[2] == "--create-background" {
		sock := step.Env["ZELLIJ_SOCKET_DIR"]
		s.stateBySock[sock] = args[3] + " [Created 0s ago]\n"
		return nil
	}
	if len(args) >= 3 && args[0] == "zellij" && args[1] == "kill-session" {
		if s.killErr != nil {
			return s.killErr
		}
		sock := step.Env["ZELLIJ_SOCKET_DIR"]
		s.stateBySock[sock] = args[2] + " [Created 1s ago] (EXITED - attach to resurrect)\n"
		if s.onKill != nil {
			lane := strings.TrimPrefix(args[2], workspace.LaneSessionPrefix)
			s.onKill(lane, sock)
		}
		return nil
	}
	if len(args) >= 3 && args[0] == "zellij" && args[1] == "delete-session" {
		if s.deleteErr != nil {
			return s.deleteErr
		}
		sock := step.Env["ZELLIJ_SOCKET_DIR"]
		delete(s.stateBySock, sock)
		return nil
	}
	return nil
}

func mustCatalogID(t *testing.T, s string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(s)
	if err != nil {
		t.Fatalf("ParseID(%q): %v", s, err)
	}
	return id
}

func runGitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=t@example.test",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v en %s falló: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initTestRepo(t *testing.T, dir, branch string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "init", "-b", branch)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(filepath.Base(dir)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", ".")
	runGitTest(t, dir, "commit", "-m", "init")
	return runGitTest(t, dir, "rev-parse", "HEAD")
}

func requireTestGitRelativeWorktrees(t *testing.T) {
	t.Helper()
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		t.Skipf("git no disponible en el entorno: %v", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 3 {
		t.Skipf("salida de git --version inesperada: %q", string(out))
	}
	parts := strings.Split(fields[2], ".")
	if len(parts) < 2 {
		t.Skipf("versión de git inesperada: %q", fields[2])
	}
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	if major < 2 || (major == 2 && minor < 48) {
		t.Skipf("Git del entorno (%s) no admite worktrees relativos", fields[2])
	}
}

func openInProcessGitRelay(ctx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
	var mountPaths []string
	if opts.MountRepositories {
		mountPaths = append(mountPaths, filepath.Clean(opts.RepositoriesDir))
	}
	if opts.MountLanes {
		mountPaths = append(mountPaths, filepath.Clean(opts.LanesDir))
	}
	if opts.MountWorktrees {
		mountPaths = append(mountPaths, filepath.Clean(opts.WorktreesDir))
	}
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()
	srvDone := make(chan error, 1)
	go func() {
		err := local.ServeGitRelay(context.Background(), srvInR, srvOutW)
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()
	sess, err := local.DialGitRelay(ctx, srvOutR, srvInW, opts.Identity, mountPaths, func() error {
		_ = srvOutR.Close()
		select {
		case <-srvDone:
		case <-time.After(5 * time.Second):
		}
		return nil
	})
	if err != nil {
		_ = srvInW.Close()
		_ = srvOutR.Close()
		<-srvDone
		return nil, err
	}
	return sess, nil
}

func gitLookupRefTest(t *testing.T, repoDir, fullRef string) (string, bool) {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--", fullRef)
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return "", false
	}
	return fields[0], true
}

func gitReadLaneBaseTest(t *testing.T, repoDir, branch string) (string, bool) {
	t.Helper()
	cmd := exec.Command("git", "config", "--local", "--get", "branch."+branch+".yobyBase")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

func gitCountWorktreesTest(t *testing.T, repoDir string) int {
	t.Helper()
	cmd := exec.Command("git", "worktree", "list", "--porcelain")
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git worktree list en %s: %v\n%s", repoDir, err, out)
	}
	count := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "worktree ") {
			count++
		}
	}
	return count
}

func setupTwoRepoLaneFixture(t *testing.T) (openFixture, string, string, *fakeLaneSessionStore, openDeps, *openRecordingApplier, *openRecordingApplier) {
	t.Helper()
	requireTestGitRelativeWorktrees(t)
	return setupTwoRepoLaneFixtureFrom(t, setupOpenFixture(t, "", "", ""))
}

// setupTwoRepoLaneFixtureFrom completa un fixture ya creado con los dos repos,
// las sesiones falsas y las dependencias, sin tocar el entorno del proceso.
func setupTwoRepoLaneFixtureFrom(t *testing.T, fx openFixture) (openFixture, string, string, *fakeLaneSessionStore, openDeps, *openRecordingApplier, *openRecordingApplier) {
	t.Helper()
	// Dos repositorios: api (principal) y shared (auxiliar).
	writeCatalog(t, fx, map[string]string{
		"projects/api/project.toml": `id = "api"
identities = ["cliente"]

[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "git@github.com:org/shared.git"
`,
	})
	for _, sub := range workspace.WorkspaceSubdirs {
		if err := os.MkdirAll(filepath.Join(fx.wsDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(fx.rootDir, 0o700); err != nil {
		t.Fatal(err)
	}
	apiDir := filepath.Join(fx.wsDir, "repositories", "api")
	sharedDir := filepath.Join(fx.wsDir, "repositories", "shared")
	initTestRepo(t, apiDir, "develop")
	initTestRepo(t, sharedDir, "main")

	sessions := newFakeLaneSessionStore(filepath.Join(fx.wsDir, "lanes"))
	realExec := local.NewExecutor()
	targetApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		var realSteps []plan.Step
		for _, step := range p.Steps {
			switch st := step.(type) {
			case plan.ExecStep:
				if err := sessions.applyExec(st); err != nil {
					return err
				}
			case plan.ComposeUpStep:
				// Simular compose up exitoso sin Docker.
			default:
				realSteps = append(realSteps, step)
			}
		}
		if len(realSteps) > 0 {
			return realExec.Apply(ctx, plan.Plan{Steps: realSteps, AlwaysSteps: p.AlwaysSteps})
		}
		return nil
	}}
	hostApp := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		for _, step := range p.Steps {
			if att, ok := step.(plan.AttachStep); ok && sessions.onAttach != nil {
				return sessions.onAttach(att)
			}
		}
		return nil
	}}

	deps := makeTestDeps(fx, targetApp, hostApp)
	deps.dockerExec = sessions.exec
	deps.openGitRelay = openInProcessGitRelay
	deps.readGlobalGitIdentity = func(context.Context) (local.GitRelayIdentity, error) {
		return local.GitRelayIdentity{UserName: "Tester", UserEmail: "t@example.test"}, nil
	}
	deps.readyWaitTimeout = 300 * time.Millisecond
	deps.readyPollInterval = 10 * time.Millisecond
	deps.sessionStopTimeout = 300 * time.Millisecond
	deps.sessionPollInterval = 10 * time.Millisecond
	deps.dockerImageDetails = func(ctx context.Context, imageRef string) (local.ImageInfo, error) {
		return local.ImageInfo{Labels: map[string]string{
			experience.ContractLabel:          experience.ContractVersion,
			experience.ToolsLabel:             "git,mise,zellij",
			experience.DotfilesLabel:          "~/.config/lazygit/config.yml",
			experience.RelativeWorktreesLabel: "true",
		}}, nil
	}

	wsID, _ := catalog.ParseID("api-fix")
	projID, _ := catalog.ParseID("api")
	readyContainer := local.ContainerInfo{
		ID:      "cid-ready",
		ImageID: testExperienceID,
		Running: true,
		Health:  workspace.HealthHealthy,
		Labels:  workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID),
		Mounts: []local.ContainerMount{
			{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
			{Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
		},
	}
	deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		return []local.ContainerInfo{readyContainer}, nil
	}

	return fx, apiDir, sharedDir, sessions, deps, targetApp, hostApp
}

func TestLaneOpenCreateResumeAndList(t *testing.T) {
	ctx := context.Background()

	t.Run("crea dos repos desde su propia base, conserva cambios sin commit, lista sin Docker y reabre con --resume", func(t *testing.T) {
		fx, apiDir, sharedDir, sessions, deps, _, hostApp := setupTwoRepoLaneFixture(t)
		apiHead := runGitTest(t, apiDir, "rev-parse", "HEAD")
		sharedHead := runGitTest(t, sharedDir, "rev-parse", "HEAD")
		// Cambio sin commit en repositories/api.
		if err := os.WriteFile(filepath.Join(apiDir, "dirty.txt"), []byte("sin commit\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-login"}, deps)
		if err != nil {
			t.Fatalf("laneOpenAt falló: %v", err)
		}
		if res.Mode != string(workspace.LaneOpenCreate) || res.Session != "lane--fix-login" || res.Terminal != "kitty" {
			t.Fatalf("resultado inesperado: %+v", res)
		}
		// Verificar identidad gráfica lanzada.
		if len(hostApp.plans) != 1 {
			t.Fatalf("esperaba 1 plan del host, obtuvo %d", len(hostApp.plans))
		}
		launch := hostApp.plans[0].Steps[0].(plan.TerminalLaunchStep)
		if launch.Env["YOBY_WORKSPACE"] != "api-fix" || launch.Env["YOBY_LANE"] != "fix-login" {
			t.Errorf("entorno ventana = %v", launch.Env)
		}
		// En kitty, título y comando van en la sesión (ADR-0041).
		if !strings.Contains(launch.Stdin, "os_window_title yoby · api-fix · fix-login\n") || !strings.Contains(launch.Stdin, "'--lane' 'fix-login'") {
			t.Errorf("sesión de la ventana = %q", launch.Stdin)
		}

		// Los worktrees parten de cada repo y repositories/api conserva su cambio sin commit.
		apiWT := workspace.LaneRepoDir(fx.wsDir, mustCatalogID(t, "fix-login"), "api")
		sharedWT := workspace.LaneRepoDir(fx.wsDir, mustCatalogID(t, "fix-login"), "shared")
		if got := runGitTest(t, apiWT, "rev-parse", "HEAD"); got != apiHead {
			t.Errorf("apiWT HEAD = %s, esperaba %s", got, apiHead)
		}
		if got := runGitTest(t, sharedWT, "rev-parse", "HEAD"); got != sharedHead {
			t.Errorf("sharedWT HEAD = %s, esperaba %s", got, sharedHead)
		}
		if _, err := os.Stat(filepath.Join(apiDir, "dirty.txt")); err != nil {
			t.Errorf("repositories/api perdió su archivo sin commit: %v", err)
		}

		// Hacer un commit propio en la lane, cerrar, avanzar el principal y retomar con --resume.
		if err := os.WriteFile(filepath.Join(apiWT, "lane.txt"), []byte("trabajo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "lane.txt")
		runGitTest(t, apiWT, "commit", "-m", "commit lane")
		laneCommit := runGitTest(t, apiWT, "rev-parse", "HEAD")

		// lane list funciona con el contenedor del workspace apagado, sin arrancarlo
		// ni leer mise.lock ni descargar imágenes.
		stoppedDeps := deps
		stoppedDeps.dockerExec = func(context.Context, string, string, string, map[string]string, ...string) (string, error) {
			t.Fatal("lane list no debe invocar dockerExec en el contenedor del workspace")
			return "", nil
		}
		stoppedDeps.dockerReadImageFile = func(context.Context, string, string) ([]byte, error) {
			t.Fatal("lane list no debe invocar observeExperienceVersions")
			return nil, nil
		}
		listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, stoppedDeps)
		if err != nil {
			t.Fatalf("laneListAt falló: %v", err)
		}
		if len(listRes.Lanes) != 1 || listRes.Lanes[0].Name != "fix-login" || listRes.Lanes[0].Status != workspace.LaneStatusComplete {
			t.Fatalf("lane list = %+v", listRes.Lanes)
		}

		// Cerrar la lane.
		closeRes, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-login"}, deps)
		if err != nil {
			t.Fatalf("laneCloseAt falló: %v", err)
		}
		if !closeRes.SessionStopped || len(closeRes.RemovedWorktrees) != 2 || len(closeRes.PreservedBranches) != 2 {
			t.Fatalf("closeRes = %+v", closeRes)
		}
		// Después de cerrar, lane list la omite aunque existan ramas conservadas.
		listAfter, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, stoppedDeps)
		if err != nil || len(listAfter.Lanes) != 0 {
			t.Fatalf("lane list tras cierre = %+v, %v", listAfter.Lanes, err)
		}

		// Sin --resume da lane.branch_exists sugiriendo --resume.
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-login"}, deps)
		cmdErr := requireCode(t, err, "lane.branch_exists", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "--resume") {
			t.Errorf("debía sugerir --resume: %q", cmdErr.Message)
		}

		// Con --resume recupera el commit conservado aunque avance el principal.
		if err := os.WriteFile(filepath.Join(apiDir, "main-advance.txt"), []byte("nuevo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "main-advance.txt")
		runGitTest(t, apiDir, "commit", "-m", "avance principal")

		resResume, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-login", Resume: true}, deps)
		if err != nil {
			t.Fatalf("laneOpenAt --resume falló: %v", err)
		}
		if resResume.Mode != string(workspace.LaneOpenResume) {
			t.Errorf("mode = %q", resResume.Mode)
		}
		if got := runGitTest(t, apiWT, "rev-parse", "HEAD"); got != laneCommit {
			t.Errorf("tras --resume HEAD = %s, esperaba %s", got, laneCommit)
		}
		// Verificar socketDir corto incluso con nombre largo.
		longLane := "lane-con-nombre-muy-largo-para-probar-limite-de-socket-unix-en-zellij"
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: longLane}, deps); err != nil {
			t.Fatalf("lane nombre largo falló: %v", err)
		}
		if sock := sessions.sockByLane[longLane]; len(sock) >= 32 || !strings.HasPrefix(sock, "/tmp/yl/") {
			t.Errorf("ZELLIJ_SOCKET_DIR demasiado largo o inválido: %q", sock)
		}
	})

	t.Run("preflight en contenedor detenido sin montaje o con --from inválido falla antes de arrancar", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		wsID, _ := catalog.ParseID("api-fix")
		projID, _ := catalog.ParseID("api")
		stoppedNoMount := local.ContainerInfo{
			ID:      "cid-stopped",
			ImageID: testExperienceID,
			Running: false,
			Labels:  workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID),
			Mounts: []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
			},
		}
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{stoppedNoMount}, nil
		}
		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-a"}, deps)
		requireCode(t, err, "lane.mount_missing", CategoryGeneral)
		if len(targetApp.plans) != 0 {
			t.Error("no debía arrancar ni modificar nada sin montaje")
		}

		// Ahora con montaje válido pero --from empezando por guion: falla antes de arrancar.
		stoppedWithMount := stoppedNoMount
		stoppedWithMount.Mounts = append(stoppedWithMount.Mounts, local.ContainerMount{
			Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true,
		})
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{stoppedWithMount}, nil
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-a", From: "-no-existe"}, deps)
		requireCode(t, err, "lane.base_not_found", CategoryGeneral)
		if len(targetApp.plans) != 0 {
			t.Error("no debía arrancar el contenedor con --from inválido")
		}
	})

	t.Run("contenedor en arranque espera hasta healthy y si no llega no crea worktrees", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		wsID, _ := catalog.ParseID("api-fix")
		projID, _ := catalog.ParseID("api")
		mkContainer := func(health string) local.ContainerInfo {
			return local.ContainerInfo{
				ID:      "cid-starting",
				ImageID: testExperienceID,
				Running: true,
				Health:  health,
				Labels:  workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID),
				Mounts: []local.ContainerMount{
					{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
					{Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
				},
			}
		}

		// Caso 1: no llega a estar listo -> falla sin crear worktrees ni ramas.
		deps.readyWaitTimeout = 40 * time.Millisecond
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{mkContainer("starting")}, nil
		}
		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-wait"}, deps)
		requireCode(t, err, "docker.error", CategoryGeneral)
		if _, exists := gitLookupRefTest(t, apiDir, "refs/heads/lane/fix-wait"); exists {
			t.Error("un fallo de arranque no debe crear ramas")
		}

		// Caso 2: pasa a healthy en el tercer intento -> crea worktrees y sesión.
		deps.readyWaitTimeout = 500 * time.Millisecond
		calls := 0
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			calls++
			if calls < 3 {
				return []local.ContainerInfo{mkContainer("starting")}, nil
			}
			return []local.ContainerInfo{mkContainer(workspace.HealthHealthy)}, nil
		}
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-wait"}, deps); err != nil {
			t.Fatalf("esperando contenedor arrancando falló: %v", err)
		}
	})

	t.Run("sesión limpia al crear o reabrir, sesión huérfana, fallo de limpieza y attach --lane", func(t *testing.T) {
		fx, apiDir, _, sessions, deps, _, hostApp := setupTwoRepoLaneFixture(t)

		// Sesión viva huérfana (sin worktrees) bloquea el alta antes de crear ramas.
		sessions.sockByLane["orphan"] = "/tmp/yl/deadbeef"
		sessions.stateBySock["/tmp/yl/deadbeef"] = "lane--orphan [Created 10s ago]\n"
		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "orphan"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)
		if _, exists := gitLookupRefTest(t, apiDir, "refs/heads/lane/orphan"); exists {
			t.Error("no debía crear ramas con sesión viva huérfana")
		}

		// Registro resucitable (EXITED) cuyo borrado falla -> falla antes de crear ramas.
		sessions.sockByLane["stale"] = "/tmp/yl/11223344"
		sessions.stateBySock["/tmp/yl/11223344"] = "lane--stale [Created 10s ago] (EXITED - attach to resurrect)\n"
		sessions.deleteErr = errors.New("permiso denegado")
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "stale"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)
		if _, exists := gitLookupRefTest(t, apiDir, "refs/heads/lane/stale"); exists {
			t.Error("no debía crear ramas al fallar la limpieza previa")
		}

		// Si la limpieza funciona, se borra el registro anterior y se crea sesión nueva en otro socketDir.
		sessions.deleteErr = nil
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "stale"}, deps); err != nil {
			t.Fatalf("apertura limpiando caché previa falló: %v", err)
		}
		if sessions.sockByLane["stale"] == "/tmp/yl/11223344" || sessions.sockByLane["stale"] == "" {
			t.Errorf("debía asignar nuevo socketDir: %q", sessions.sockByLane["stale"])
		}

		// attach --lane con sesión viva usa LiveOnly=true y ZELLIJ_SOCKET_DIR verificado.
		hostApp.plans = nil
		if _, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "stale"}, deps); err != nil {
			t.Fatalf("attach --lane falló: %v", err)
		}
		att := hostApp.plans[0].Steps[0].(plan.AttachStep)
		if !att.LiveOnly || att.Env["ZELLIJ_SOCKET_DIR"] != sessions.sockByLane["stale"] {
			t.Errorf("AttachStep inesperado: %+v", att)
		}

		// Simular terminal tardía con caché (EXITED): attach --lane falla con lane.session_failed.
		sessions.stateBySock[sessions.sockByLane["stale"]] = "lane--stale [Created 1s ago] (EXITED - attach to resurrect)\n"
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "stale"}, deps)
		cmdErr := requireCode(t, err, "lane.session_failed", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby lane open api-fix stale") {
			t.Errorf("debía sugerir yoby lane open: %q", cmdErr.Message)
		}

		// --here libera el candado antes de bloquear en la sesión interactiva y emite avisos en stderr.
		sessions.stateBySock[sessions.sockByLane["stale"]] = "lane--stale [Created 1s ago]\n"
		lockReacquired := false
		sessions.onAttach = func(step plan.AttachStep) error {
			lock, lerr := acquireWorkspaceLock(deps.workspaceLockBase, workspace.ComposeProjectName(deps.ownerUID, mustCatalogID(t, "api-fix")), os.Getuid())
			if lerr != nil {
				return fmt.Errorf("el candado seguía tomado al conectar: %v", lerr)
			}
			lock.Close()
			lockReacquired = true
			return nil
		}
		var stderr strings.Builder
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "stale", Here: true, Progress: &stderr}, deps); err != nil {
			t.Fatalf("lane open --here falló: %v", err)
		}
		if !lockReacquired {
			t.Error("el candado debía soltarse antes de bloquear en attach")
		}
	})
}

func TestLaneCloseProtectionsAndPartialRecovery(t *testing.T) {
	ctx := context.Background()

	t.Run("rechaza cambios durante el cierre de sesión, informa sesión detenida y conserva worktrees", func(t *testing.T) {
		fx, _, _, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-close"}, deps); err != nil {
			t.Fatal(err)
		}
		sharedWT := workspace.LaneRepoDir(fx.wsDir, mustCatalogID(t, "fix-close"), "shared")
		// Simular que un proceso deja un archivo al morir la sesión.
		sessions.onKill = func(lane, sock string) {
			_ = os.WriteFile(filepath.Join(sharedWT, "late.ignored"), []byte("dump"), 0o644)
		}
		partial, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-close"}, deps)
		cmdErr := requireCode(t, err, "lane.dirty", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "quedó detenida") || !partial.SessionStopped {
			t.Errorf("debía informar que la sesión quedó detenida: msg=%q partial=%+v", cmdErr.Message, partial)
		}
		if _, statErr := os.Stat(sharedWT); statErr != nil {
			t.Errorf("los worktrees debían conservarse: %v", statErr)
		}
	})

	t.Run("cierre parcial con JSON y reintento posterior, y cierre con contenedor apagado", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-part"}, deps); err != nil {
			t.Fatal(err)
		}
		// Simular contenedor apagado con experiencia registrada (no debe arrancarse ni llamar kill-session).
		storeTestExperience(t, fx, testExperienceID, "")
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return nil, nil
		}
		// Fallar el segundo retiro una vez.
		origFn := targetApp.fn
		failShared := true
		targetApp.fn = func(ctx context.Context, p plan.Plan) error {
			for _, s := range p.Steps {
				if rm, ok := s.(plan.GitWorktreeRemoveStep); ok && strings.HasSuffix(rm.WorktreeDir, "/shared") && failShared {
					failShared = false
					return errors.New("fallo simulado al retirar shared")
				}
			}
			return origFn(ctx, p)
		}

		partial, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-part"}, deps)
		cmdErr := requireCode(t, err, "lane.close_failed", CategoryGeneral)
		if len(partial.RemovedWorktrees) != 1 || len(partial.PendingWorktrees) != 1 || len(partial.PreservedBranches) != 2 || cmdErr.Details == nil {
			t.Fatalf("detalles de cierre parcial inesperados: %+v, details=%#v", partial, cmdErr.Details)
		}

		// lane list la muestra incompleta mientras queda shared.
		listMid, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listMid.Lanes) != 1 || listMid.Lanes[0].Status != workspace.LaneStatusIncomplete {
			t.Fatalf("lane list tras cierre parcial = %+v, %v", listMid.Lanes, err)
		}

		// Reintento cierra el worktree restante y elimina la carpeta vacía.
		res2, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-part"}, deps)
		if err != nil || res2.SessionStopped || len(res2.RemovedWorktrees) != 1 {
			t.Fatalf("reintento de cierre = %+v, %v", res2, err)
		}
		if _, statErr := os.Stat(workspace.LaneDir(fx.wsDir, mustCatalogID(t, "fix-part"))); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("la carpeta vacía de la lane debió eliminarse: %v", statErr)
		}
	})

	t.Run("docker indisponible, contenedor ajeno y fallo al detener zellij conservan worktrees", func(t *testing.T) {
		fx, _, _, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-guard"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := workspace.LaneRepoDir(fx.wsDir, mustCatalogID(t, "fix-guard"), "api")

		// Docker indisponible.
		badDocker := deps
		badDocker.dockerCheck = func(context.Context) error { return local.ErrDockerUnavailable }
		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-guard"}, badDocker)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)

		// Contenedor ajeno.
		foreignDeps := deps
		foreignDeps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{
				ID:     "cid-foreign",
				Mounts: []local.ContainerMount{{Type: "bind", Source: t.TempDir(), Destination: workspace.ContainerRepositoriesDir, RW: true}},
			}}, nil
		}
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-guard"}, foreignDeps)
		requireCode(t, err, "workspace.foreign_container", CategoryGeneral)

		// Fallo al detener zellij.
		sessions.killErr = errors.New("zellij kill falló")
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-guard"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)

		if _, statErr := os.Stat(apiWT); statErr != nil {
			t.Errorf("el worktree debía conservarse tras todos los bloqueos: %v", statErr)
		}
	})

	t.Run("protecciones de cierre: showUntrackedFiles=no, bisect limpio, HEAD separado, ruta ajena y registro sin checkout", func(t *testing.T) {
		fx, _, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-edge"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := workspace.LaneRepoDir(fx.wsDir, mustCatalogID(t, "fix-edge"), "api")
		sharedWT := workspace.LaneRepoDir(fx.wsDir, mustCatalogID(t, "fix-edge"), "shared")

		// 1. Archivo sin rastrear/ignorado oculto por status.showUntrackedFiles=no.
		runGitTest(t, sharedWT, "config", "status.showUntrackedFiles", "no")
		hidden := filepath.Join(sharedWT, "oculto.ignored")
		if err := os.WriteFile(hidden, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-edge"}, deps)
		requireCode(t, err, "lane.dirty", CategoryGeneral)
		_ = os.Remove(hidden)

		// 2. Bisect en curso con árbol limpio.
		if err := os.WriteFile(filepath.Join(apiWT, "b.txt"), []byte("2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "b.txt")
		runGitTest(t, apiWT, "commit", "-m", "c2")
		c1 := runGitTest(t, apiWT, "rev-parse", "HEAD~1")
		c2 := runGitTest(t, apiWT, "rev-parse", "HEAD")
		runGitTest(t, apiWT, "bisect", "start", c2, c1)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-edge"}, deps)
		requireCode(t, err, "lane.dirty", CategoryGeneral)
		runGitTest(t, apiWT, "bisect", "reset")

		// 3. HEAD separado.
		runGitTest(t, apiWT, "switch", "--detach", c2)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-edge"}, deps)
		requireCode(t, err, "lane.dirty", CategoryGeneral)
		runGitTest(t, apiWT, "switch", "lane/fix-edge")

		// 4. Nota ajena en la carpeta padre de la lane.
		note := filepath.Join(workspace.LaneDir(fx.wsDir, mustCatalogID(t, "fix-edge")), "nota.txt")
		if err := os.WriteFile(note, []byte("importante"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-edge"}, deps)
		requireCode(t, err, "lane.path_conflict", CategoryGeneral)
		_ = os.Remove(note)

		// 5. Registro sin checkout (prunable).
		if err := os.RemoveAll(sharedWT); err != nil {
			t.Fatal(err)
		}
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-edge"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
	})

	t.Run("repo añadido con contenedor listo, dos raíces con candado compartido y attach --lane ante prefijo/reapertura/Git antiguo", func(t *testing.T) {
		fx, _, sharedDir, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)

		// Eliminar shared de disco para simular repo recién añadido al proyecto con contenedor listo.
		if err := os.RemoveAll(sharedDir); err != nil {
			t.Fatal(err)
		}
		// Preparar un repo local real como URL para shared y actualizar el catálogo.
		bareShared := filepath.Join(t.TempDir(), "shared.git")
		initTestRepo(t, bareShared, "main")
		writeCatalog(t, fx, map[string]string{
			"projects/api/project.toml": fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nurl = %q\n", bareShared),
		})
		// Simular llave existente para el flujo de clonado.
		keyFile := filepath.Join(t.TempDir(), "cliente_key")
		if err := os.WriteFile(keyFile, []byte("dummy"), 0o600); err != nil {
			t.Fatal(err)
		}
		localCfg := fmt.Sprintf("this_target = \"laptop\"\nterminal = \"kitty\"\n\n[identities.cliente]\nkeys = [%q]\n", keyFile)
		if err := os.WriteFile(fx.localFile, []byte(localCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		// Usar agentAlive=true para no lanzar ssh-agent real sobre la llave
		// dummy. Al observarlo, el candado del agente del perfil ya debe
		// estar tomado (otro open del mismo perfil podría detenerlo).
		observedAgent, agentLockFree := false, false
		deps.agentIsReady = func(context.Context, string) (bool, error) {
			observedAgent = true
			probe, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			if f, err := acquireSharedLock(probe, deps.workspaceLockBase, agentDirOf(fx), agentLockName, os.Getuid()); err == nil {
				releaseWorkspaceLock(f)
				agentLockFree = true
			}
			return true, nil
		}

		// Un origen local dentro de workspaces/ se rechaza antes de clonar.
		writeCatalog(t, fx, map[string]string{
			"projects/api/project.toml": fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nname = \"shared\"\nurl = %q\n", filepath.Join(fx.rootDir, "workspaces", "otro", "shared.git")),
		})
		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-added"}, deps)
		requireCode(t, err, "workspace.plan_failed", CategoryGeneral)
		writeCatalog(t, fx, map[string]string{
			"projects/api/project.toml": fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nurl = %q\n", bareShared),
		})

		// Clonado de un repo nuevo al abrir una lane (ADR-0021): en la carpeta
		// privada, y publicado en repositories/ antes de crear los worktrees.
		innerTarget := deps.targetApplier
		var targetPlans []plan.Plan
		deps.targetApplier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			targetPlans = append(targetPlans, p)
			return innerTarget.Apply(ctx, p)
		}}
		res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-added"}, deps)
		deps.targetApplier = innerTarget
		if err != nil {
			t.Fatalf("lane open con repo recién añadido falló: %v", err)
		}
		if !slices.Equal(res.ClonedRepos, []string{"shared"}) {
			t.Errorf("ClonedRepos = %v, esperaba [shared]", res.ClonedRepos)
		}
		if !observedAgent || agentLockFree {
			t.Errorf("el agente debía observarse con su candado tomado: observado %v, candado libre %v", observedAgent, agentLockFree)
		}
		if len(targetPlans) == 0 {
			t.Fatal("no se aplicó el plan de preparación")
		}
		var seq []plan.StepKind
		for _, s := range planWith(t, targetPlans, plan.KindGitClone).Steps {
			switch st := s.(type) {
			case plan.PrepareClonesStep, plan.PublishRepoStep, plan.GitSwitchBranchStep:
				seq = append(seq, s.Kind())
			case plan.GitCloneStep:
				if filepath.Dir(st.Dir) != workspace.ClonesDir(fx.wsDir) {
					t.Errorf("shared debía clonarse en .yoby/clones/: %s", st.Dir)
				}
				seq = append(seq, s.Kind())
			}
		}
		if !slices.Equal(seq, []plan.StepKind{plan.KindPrepareClones, plan.KindGitClone, plan.KindPublishRepo}) {
			t.Errorf("pasos de clonado = %v", seq)
		}
		if _, err := os.Stat(filepath.Join(sharedDir, "README.md")); err != nil {
			t.Errorf("shared debía publicarse completo en repositories/: %v", err)
		}
		if _, err := os.Stat(filepath.Join(workspace.LaneDir(fx.wsDir, mustCatalogID(t, "fix-added")), "shared", "README.md")); err != nil {
			t.Errorf("la lane debía tener el worktree de shared: %v", err)
		}
		if entries, _ := os.ReadDir(workspace.ClonesDir(fx.wsDir)); len(entries) != 0 {
			t.Errorf(".yoby/clones debía quedar vacía: %v", entries)
		}

		// Dos raíces compitiendo por el mismo candado (mismo proyecto Compose).
		lock, err := acquireWorkspaceLock(deps.workspaceLockBase, workspace.ComposeProjectName(deps.ownerUID, mustCatalogID(t, "api-fix")), os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-added"}, deps)
		requireCode(t, err, "workspace.busy", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-added"}, deps)
		requireCode(t, err, "workspace.busy", CategoryGeneral)
		lock.Close()

		// Sesión con prefijo parecido en el mismo socketDir -> attach --lane rechaza.
		oldSock := sessions.sockByLane["fix-added"]
		sessions.stateBySock[oldSock] = "lane--fix-added-2 [Created 0s ago]\n"
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-added"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)

		// Reapertura concurrente que cambia el socketDir después de validar -> LiveOnly falla con lane.session_failed.
		sessions.stateBySock[oldSock] = "lane--fix-added [Created 0s ago]\n"
		sessions.onAttach = func(step plan.AttachStep) error {
			return &local.AttachError{ExitCode: 1, Err: errors.New("no live session in old socket dir")}
		}
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-added"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)
		sessions.onAttach = nil

		// Imagen del contenedor de Git sin capacidad relative-worktrees -> attach --lane falla con lane.git_incompatible
		// (sin culpar al Git del target).
		incompatDeps := deps
		incompatDeps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel: experience.ContractVersion,
				experience.ToolsLabel:    "git,mise,zellij",
				experience.DotfilesLabel: "~/.config/lazygit/config.yml",
			}}, nil
		}
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-added"}, incompatDeps)
		cmdErr := requireCode(t, err, "lane.git_incompatible", CategoryGeneral)
		if strings.Contains(cmdErr.Message, "Git en el target") {
			t.Errorf("lane.git_incompatible no debe culpar al Git del target: %q", cmdErr.Message)
		}
	})
}

func TestLaneReviewRegressions(t *testing.T) {
	ctx := context.Background()

	t.Run("R1: lane close rechaza worktree en ruta inesperada (expected=false) y lo conserva", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		unexpectedDir := filepath.Join(fx.wsDir, "lanes", "fix-r1", "otro")
		if err := os.MkdirAll(filepath.Dir(unexpectedDir), 0o755); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "worktree", "add", "--relative-paths", "-b", "lane/fix-r1", unexpectedDir)

		listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Worktrees[0].Expected {
			t.Fatalf("lane list debía marcar expected=false: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-r1"}, deps)
		requireCode(t, err, "lane.path_conflict", CategoryGeneral)
		if _, statErr := os.Stat(unexpectedDir); statErr != nil {
			t.Fatalf("lane close no debía borrar el worktree en ruta inesperada: %v", statErr)
		}
	})

	t.Run("R1: lane close detecta cambio de rama de shared tras retirar api y reporta la rama real", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-r1b"}, deps); err != nil {
			t.Fatal(err)
		}
		sharedWT := filepath.Join(fx.wsDir, "lanes", "fix-r1b", "shared")
		origFn := targetApp.fn
		switched := false
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			err := origFn(c, p)
			if err == nil && !switched {
				for _, st := range p.Steps {
					if rm, ok := st.(plan.GitWorktreeRemoveStep); ok && strings.HasSuffix(rm.WorktreeDir, "/api") {
						switched = true
						runGitTest(t, sharedWT, "checkout", "-b", "otra-rama")
					}
				}
			}
			return err
		}
		res, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-r1b"}, deps)
		cmdErr := requireCode(t, err, "lane.dirty", CategoryGeneral)
		if _, statErr := os.Stat(sharedWT); statErr != nil {
			t.Fatalf("shared no debía haberse borrado al cambiar de rama: %v", statErr)
		}
		if len(res.RemovedWorktrees) != 1 || res.RemovedWorktrees[0].Repository != "api" {
			t.Fatalf("RemovedWorktrees = %+v, esperaba solo api", res.RemovedWorktrees)
		}
		if len(res.PendingWorktrees) != 1 || res.PendingWorktrees[0].Repository != "shared" || res.PendingWorktrees[0].Branch != "otra-rama" {
			t.Fatalf("PendingWorktrees = %+v, esperaba shared en otra-rama", res.PendingWorktrees)
		}
		details, ok := cmdErr.Details.(LaneCloseResult)
		if !ok || len(details.PendingWorktrees) != 1 || details.PendingWorktrees[0].Branch != "otra-rama" {
			t.Fatalf("detalles de error debían reportar rama actual otra-rama: %+v", cmdErr.Details)
		}
	})

	t.Run("R2: lane close protege cherry-pick --no-commit interrumpido con sequencer/todo y árbol limpio", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		baseOID := runGitTest(t, apiDir, "rev-parse", "HEAD")
		// Crear dos commits conflictivos en otra rama para provocar sequencer/todo.
		runGitTest(t, apiDir, "checkout", "-b", "src-cp", baseOID)
		if err := os.WriteFile(filepath.Join(apiDir, "README.md"), []byte("version-src\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "commit", "-am", "cp1")
		cp1 := runGitTest(t, apiDir, "rev-parse", "HEAD")
		if err := os.WriteFile(filepath.Join(apiDir, "extra.txt"), []byte("cp2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "extra.txt")
		runGitTest(t, apiDir, "commit", "-m", "cp2")
		cp2 := runGitTest(t, apiDir, "rev-parse", "HEAD")
		runGitTest(t, apiDir, "checkout", "develop")
		if err := os.WriteFile(filepath.Join(apiDir, "README.md"), []byte("version-dev\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "commit", "-am", "dev-change")

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-r2"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-r2", "api")
		cmd := exec.Command("git", "cherry-pick", "--no-commit", cp1, cp2)
		cmd.Dir = apiWT
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("esperaba conflicto en cherry-pick --no-commit:\n%s", out)
		}
		runGitTest(t, apiWT, "reset", "--hard", "HEAD")

		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-r2"}, deps)
		requireCode(t, err, "lane.dirty", CategoryGeneral)
		if _, statErr := os.Stat(apiWT); statErr != nil {
			t.Fatalf("lane close debía conservar api con sequencer/todo: %v", statErr)
		}
	})

	t.Run("R3: referencia .sockdir dañada fuera de /tmp/yl/ falla sin pasar ruta a zellij ni rm -rf", func(t *testing.T) {
		fx, _, _, sessions, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-r3"}, deps); err != nil {
			t.Fatal(err)
		}
		sessions.sockByLane["fix-r3"] = "/workspace/repositories"
		beforePlans := len(targetApp.plans)

		_, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-r3"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)

		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-r3"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)

		for _, p := range targetApp.plans[beforePlans:] {
			for _, st := range p.Steps {
				if ex, ok := st.(plan.ExecStep); ok && slices.Contains(ex.Args, "/workspace/repositories") {
					t.Fatalf("se intentó pasar la ruta ajena al exec: %+v", ex.Args)
				}
			}
		}
	})

	t.Run("A3: hook post-checkout del repositorio no se ejecuta en el target al abrir la lane", func(t *testing.T) {
		fx, _, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		marker := filepath.Join(t.TempDir(), "hook-ran")
		hookPath := filepath.Join(sharedDir, ".git", "hooks", "post-checkout")
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho RAN > '"+marker+"'\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-a3"}, deps)
		if err != nil {
			t.Fatalf("laneOpenAt no debía ejecutar post-checkout en el target: %v", err)
		}
		if res.Mode != "create" {
			t.Fatalf("Mode = %q, esperaba create", res.Mode)
		}
		if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("el hook post-checkout se ejecutó en el target: %v", statErr)
		}
	})

	t.Run("R5: montaje obsoleto de /workspace/lanes se rechaza antes de tocar Git", func(t *testing.T) {
		fx, apiDir, sharedDir, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)
		sessions.statOverride = "999999:999999"

		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-r5"}, deps)
		requireCode(t, err, "lane.mount_missing", CategoryGeneral)

		for _, dir := range []string{apiDir, sharedDir} {
			if n := gitCountWorktreesTest(t, dir); n != 1 {
				t.Fatalf("no debía crear worktrees con montaje obsoleto en %s: %d", dir, n)
			}
			if _, ex := gitLookupRefTest(t, dir, "refs/heads/lane/fix-r5"); ex {
				t.Fatalf("no debía crear ramas con montaje obsoleto en %s", dir)
			}
		}
	})

	t.Run("R7: fallo de limpieza tras detener zellij preserva session_stopped=true y worktrees pendientes", func(t *testing.T) {
		for _, failStep := range []string{"delete-session", "clear-ref"} {
			t.Run(failStep, func(t *testing.T) {
				fx, _, _, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)
				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-r7"}, deps); err != nil {
					t.Fatal(err)
				}
				if failStep == "delete-session" {
					sessions.deleteErr = errors.New("fallo delete-session")
				} else {
					sessions.clearRefErr = errors.New("fallo clear-ref")
				}
				res, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-r7"}, deps)
				cmdErr := requireCode(t, err, "lane.session_failed", CategoryGeneral)
				if !res.SessionStopped {
					t.Errorf("res.SessionStopped = false, esperaba true")
				}
				if len(res.RemovedWorktrees) != 0 || len(res.PendingWorktrees) != 2 {
					t.Errorf("esperaba 0 retirados y 2 pendientes, obtuvo removed=%+v pending=%+v", res.RemovedWorktrees, res.PendingWorktrees)
				}
				details, ok := cmdErr.Details.(LaneCloseResult)
				if !ok || !details.SessionStopped || len(details.PendingWorktrees) != 2 {
					t.Fatalf("detalles debían incluir session_stopped=true y 2 pendientes: %+v", cmdErr.Details)
				}
				if _, statErr := os.Stat(filepath.Join(fx.wsDir, "lanes", "fix-r7", "api")); statErr != nil {
					t.Errorf("los worktrees debían conservarse: %v", statErr)
				}
			})
		}
	})

	t.Run("R7: script real de PlanLaneClearSessionRef falla si el directorio de referencia es de solo lectura (0500)", func(t *testing.T) {
		roDir := filepath.Join(t.TempDir(), "lanes-state")
		if err := os.MkdirAll(roDir, 0o700); err != nil {
			t.Fatal(err)
		}
		refFile := filepath.Join(roDir, "fix-r7.sockdir")
		if err := os.WriteFile(refFile, []byte("/tmp/yl/abcd1234\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(roDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })

		p := workspace.PlanLaneClearSessionRef("cid-1", mustCatalogID(t, "fix-r7"), "/tmp/yl/abcd1234")
		step := p.Steps[0].(plan.ExecStep)
		cmd := exec.Command("sh", "-c", step.Args[2], "sh", refFile, "")
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("el script debía fallar al no poder borrar %s en directorio 0500, pero salió con 0:\n%s", refFile, out)
		}
		if _, err := os.Stat(refFile); err != nil {
			t.Fatalf("la referencia debía seguir existiendo: %v", err)
		}
	})

	t.Run("Codex M1: lane close con ruta absoluta ajena inexistente en el host falla con lane.path_conflict sin invocar git status", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		deps.gitListWorktrees = func(c context.Context, repoDir string) ([]local.WorktreeEntry, error) {
			wts, err := local.GitListWorktrees(c, repoDir)
			if err != nil {
				return nil, err
			}
			if repoDir == apiDir {
				wts = append(wts, local.WorktreeEntry{
					Path:   "/workspace/lanes/foreign/api",
					Branch: "refs/heads/lane/foreign",
					HEAD:   "1111111111111111111111111111111111111111",
					Locked: true,
				})
			}
			return wts, nil
		}
		deps.gitInspectStatus = func(_ context.Context, wtDir string) (local.WorktreeStatus, error) {
			if wtDir == "/workspace/lanes/foreign/api" {
				t.Fatalf("no debía invocar git status sobre la ruta ajena %s", wtDir)
			}
			return local.WorktreeStatus{}, nil
		}
		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "foreign"}, deps)
		requireCode(t, err, "lane.path_conflict", CategoryGeneral)
	})

	t.Run("Codex/Pi M2: worktree bloqueado cuyo checkout desapareció se marca incomplete en list, open, attach y close", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-locked-gone", "api")
		runGitTest(t, apiDir, "worktree", "lock", apiWT)
		moved := filepath.Join(t.TempDir(), "moved-api")
		if err := os.Rename(apiWT, moved); err != nil {
			t.Fatal(err)
		}

		listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 {
			t.Fatalf("laneListAt = %+v, %v", listRes.Lanes, err)
		}
		if listRes.Lanes[0].Status != workspace.LaneStatusIncomplete || listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing || !listRes.Lanes[0].Worktrees[0].Locked {
			t.Fatalf("lane list debía marcar incomplete/expected=false/missing=true/locked=true: %+v", listRes.Lanes[0])
		}

		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		// Variante Codex Media: dejar un directorio vacío en la ruta del checkout bloqueado.
		if err := os.MkdirAll(apiWT, 0o755); err != nil {
			t.Fatal(err)
		}
		listRes, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Status != workspace.LaneStatusIncomplete ||
			listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing {
			t.Fatalf("directorio vacío en checkout bloqueado debía marcar incomplete/expected=false/missing=true: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		// Variante Pi H2: gitfile .git sin espacio tras "gitdir:" (inválido para Git).
		if err := os.WriteFile(filepath.Join(apiWT, ".git"), []byte("gitdir:../../../repositories/api/.git/worktrees/api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		listRes, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Status != workspace.LaneStatusIncomplete ||
			listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing {
			t.Fatalf("gitfile inválido en checkout bloqueado debía marcar incomplete/expected=false/missing=true: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		// Variante Pi R6 H2a: espacio final en gitfile (Git lo rechaza con código 128).
		if err := os.WriteFile(filepath.Join(apiWT, ".git"), []byte("gitdir: ../../../repositories/api/.git/worktrees/api \n"), 0o644); err != nil {
			t.Fatal(err)
		}
		listRes, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Status != workspace.LaneStatusIncomplete ||
			listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing {
			t.Fatalf("gitfile con espacio final debía marcar incomplete/expected=false/missing=true: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		// Variante Pi R6 H2b: gitfile redirigido al registro administrativo de otro worktree del mismo repo.
		manualWT := filepath.Join(t.TempDir(), "manual-r6")
		runGitTest(t, apiDir, "worktree", "add", "-b", "manual-r6", manualWT)
		if err := os.WriteFile(filepath.Join(apiWT, ".git"), []byte("gitdir: ../../../repositories/api/.git/worktrees/manual-r6\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		listRes, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Status != workspace.LaneStatusIncomplete ||
			listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing {
			t.Fatalf("gitfile apuntando a otro worktree debía marcar incomplete/expected=false/missing=true: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		// Variante Pi R7-3: gitfile con componente inexistente `no-such-component/../` (Git sale con 128).
		if err := os.WriteFile(filepath.Join(apiWT, ".git"), []byte("gitdir: no-such-component/../../../../repositories/api/.git/worktrees/api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		listRes, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Status != workspace.LaneStatusIncomplete ||
			listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing {
			t.Fatalf("gitfile con componente inexistente debía marcar incomplete/expected=false/missing=true: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		// Variante Pi R7-4: gitfile y enlace de vuelta intactos pero `<admin>/commondir` apuntando a una ruta ausente.
		if err := os.WriteFile(filepath.Join(apiWT, ".git"), []byte("gitdir: ../../../repositories/api/.git/worktrees/api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		adminDir := filepath.Join(apiDir, ".git", "worktrees", "api")
		if err := os.WriteFile(filepath.Join(adminDir, "commondir"), []byte("no-such-commondir\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		listRes, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil || len(listRes.Lanes) != 1 || listRes.Lanes[0].Status != workspace.LaneStatusIncomplete ||
			listRes.Lanes[0].Worktrees[0].Expected || !listRes.Lanes[0].Worktrees[0].Missing {
			t.Fatalf("registro con commondir inválido debía marcar incomplete/expected=false/missing=true: %+v, %v", listRes.Lanes, err)
		}
		_, err = laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-locked-gone"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
	})

	t.Run("Pi Alta 2: lane close protege reemplazo de symlink por archivo regular bajo core.symlinks=false", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		if err := os.Symlink("README.md", filepath.Join(apiDir, "sym.txt")); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "sym.txt")
		runGitTest(t, apiDir, "commit", "-m", "add symlink")
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-sym"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-sym", "api")
		if err := os.Remove(filepath.Join(apiWT, "sym.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(apiWT, "sym.txt"), []byte("README.md"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "config", "core.symlinks", "false")
		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-sym"}, deps)
		requireCode(t, err, "lane.dirty", CategoryGeneral)
		if _, statErr := os.Stat(apiWT); statErr != nil {
			t.Fatalf("el worktree debía conservarse tras cambio de symlink bajo core.symlinks=false: %v", statErr)
		}
	})

	t.Run("Codex M3: lane close protege cambio de bit ejecutable bajo core.filemode=false", func(t *testing.T) {
		fx, _, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-mode"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-mode", "api")
		runGitTest(t, apiWT, "config", "core.filemode", "false")
		if err := os.Chmod(filepath.Join(apiWT, "README.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-mode"}, deps)
		requireCode(t, err, "lane.dirty", CategoryGeneral)
		if _, statErr := os.Stat(apiWT); statErr != nil {
			t.Fatalf("el worktree debía conservarse tras cambio de modo ejecutable: %v", statErr)
		}
	})

	t.Run("Pi M1: si los worktrees desaparecen entre el preflight y el plan definitivo, detecta sesión viva huérfana antes de recrear", func(t *testing.T) {
		fx, apiDir, sharedDir, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-m1"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-m1", "api")
		sharedWT := filepath.Join(fx.wsDir, "lanes", "fix-m1", "shared")
		origSock := sessions.sockByLane["fix-m1"]

		// Interceptar el inicio del segundo planLane() (tercera consulta de worktrees,
		// tras completar el preflight en modo reuse) para retirar ambos worktrees y ramas.
		listCalls := 0
		removedBetweenPlans := false
		deps.gitListWorktrees = func(c context.Context, repoDir string) ([]local.WorktreeEntry, error) {
			listCalls++
			if !removedBetweenPlans && listCalls == 3 {
				removedBetweenPlans = true
				runGitTest(t, apiDir, "worktree", "remove", apiWT)
				runGitTest(t, sharedDir, "worktree", "remove", sharedWT)
				runGitTest(t, apiDir, "branch", "-D", "lane/fix-m1")
				runGitTest(t, sharedDir, "branch", "-D", "lane/fix-m1")
			}
			return local.GitListWorktrees(c, repoDir)
		}

		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-m1"}, deps)
		requireCode(t, err, "lane.session_failed", CategoryGeneral)
		if sessions.sockByLane["fix-m1"] != origSock {
			t.Fatalf("no debía reemplazar la sesión huérfana viva: %q -> %q", origSock, sessions.sockByLane["fix-m1"])
		}
		if _, statErr := os.Stat(apiWT); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("no debía recrear el worktree con sesión huérfana viva: %v", statErr)
		}
	})
}

func TestLaneOpenRecordsBaseAndPreservesOnResume(t *testing.T) {
	ctx := context.Background()

	t.Run("registra --from en el repo principal, HEAD en auxiliares, y conserva el registro en --resume", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)

		// Crear una referencia remota origin/release/1.2 en api apuntando a R2, distinta del HEAD actual de api.
		runGitTest(t, apiDir, "checkout", "-b", "release-tmp")
		if err := os.WriteFile(filepath.Join(apiDir, "rel.txt"), []byte("r2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "rel.txt")
		runGitTest(t, apiDir, "commit", "-m", "R2")
		r2 := runGitTest(t, apiDir, "rev-parse", "HEAD")
		runGitTest(t, apiDir, "update-ref", "refs/remotes/origin/release/1.2", r2)
		runGitTest(t, apiDir, "checkout", "develop")
		runGitTest(t, apiDir, "branch", "-D", "release-tmp")
		if err := os.WriteFile(filepath.Join(apiDir, "dev.txt"), []byte("d2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "dev.txt")
		runGitTest(t, apiDir, "commit", "-m", "D2")

		sharedBase := runGitTest(t, sharedDir, "rev-parse", "HEAD")

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{
			Workspace: "api-fix",
			Lane:      "hotfix",
			From:      "origin/release/1.2",
		}, deps); err != nil {
			t.Fatalf("laneOpenAt --from falló: %v", err)
		}

		// api registra R2 y shared registra su propio HEAD.
		if got, ok := gitReadLaneBaseTest(t, apiDir, "lane/hotfix"); !ok || got != r2 {
			t.Fatalf("yobyBase en api = (%q, %v), esperaba %q", got, ok, r2)
		}
		if got, ok := gitReadLaneBaseTest(t, sharedDir, "lane/hotfix"); !ok || got != sharedBase {
			t.Fatalf("yobyBase en shared = (%q, %v), esperaba %q", got, ok, sharedBase)
		}

		// Cerrar, avanzar ambos checkouts principales y retomar con --resume: el registro original se conserva.
		if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "hotfix"}, deps); err != nil {
			t.Fatalf("laneCloseAt: %v", err)
		}
		if err := os.WriteFile(filepath.Join(apiDir, "dev-after.txt"), []byte("d3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "dev-after.txt")
		runGitTest(t, apiDir, "commit", "-m", "D3")
		if err := os.WriteFile(filepath.Join(sharedDir, "shared-after.txt"), []byte("s2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, sharedDir, "add", "shared-after.txt")
		runGitTest(t, sharedDir, "commit", "-m", "S2")

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{
			Workspace: "api-fix",
			Lane:      "hotfix",
			Resume:    true,
		}, deps); err != nil {
			t.Fatalf("laneOpenAt --resume falló: %v", err)
		}
		if got, ok := gitReadLaneBaseTest(t, apiDir, "lane/hotfix"); !ok || got != r2 {
			t.Fatalf("yobyBase en api tras --resume = (%q, %v), esperaba %q", got, ok, r2)
		}
		if got, ok := gitReadLaneBaseTest(t, sharedDir, "lane/hotfix"); !ok || got != sharedBase {
			t.Fatalf("yobyBase en shared tras --resume = (%q, %v), esperaba %q", got, ok, sharedBase)
		}
	})

	t.Run("reversión por fallo del segundo repo elimina la rama de api y su registro de base", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		origFn := targetApp.fn
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			// Hacer fallar el paso de creación del worktree de shared apuntando su RepoDir a una ruta inexistente
			// para que el ejecutor real cree api (con yobyBase) y luego revierta al fallar shared.
			modified := plan.Plan{AlwaysSteps: p.AlwaysSteps}
			for _, step := range p.Steps {
				if add, ok := step.(plan.GitWorktreeAddStep); ok && add.RepoDir == sharedDir {
					add.RepoDir = filepath.Join(fx.rootDir, "repo-shared-inexistente")
					modified.Add(add)
					continue
				}
				modified.Add(step)
			}
			return origFn(c, modified)
		}

		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{
			Workspace: "api-fix",
			Lane:      "fail-second",
		}, deps)
		if err == nil {
			t.Fatal("esperaba error al fallar el segundo repo")
		}
		if _, exists := gitLookupRefTest(t, apiDir, "refs/heads/lane/fail-second"); exists {
			t.Fatalf("la rama de api debía eliminarse en la reversión")
		}
		if got, ok := gitReadLaneBaseTest(t, apiDir, "lane/fail-second"); ok || got != "" {
			t.Fatalf("el registro yobyBase de api debía eliminarse en la reversión: (%q, %v)", got, ok)
		}
	})

	t.Run("lane close sigue conservando las ramas y su registro yobyBase", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		apiBase := runGitTest(t, apiDir, "rev-parse", "HEAD")
		sharedBase := runGitTest(t, sharedDir, "rev-parse", "HEAD")

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{
			Workspace: "api-fix",
			Lane:      "keep-base",
		}, deps); err != nil {
			t.Fatalf("laneOpenAt: %v", err)
		}
		if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{
			Workspace: "api-fix",
			Lane:      "keep-base",
		}, deps); err != nil {
			t.Fatalf("laneCloseAt: %v", err)
		}

		for _, tc := range []struct {
			name string
			dir  string
			base string
		}{
			{"api", apiDir, apiBase},
			{"shared", sharedDir, sharedBase},
		} {
			if oid, exists := gitLookupRefTest(t, tc.dir, "refs/heads/lane/keep-base"); !exists || oid != tc.base {
				t.Errorf("%s: la rama lane/keep-base debía conservarse en %s: (%q, %v)", tc.name, tc.base, oid, exists)
			}
			if got, ok := gitReadLaneBaseTest(t, tc.dir, "lane/keep-base"); !ok || got != tc.base {
				t.Errorf("%s: yobyBase debía conservarse tras lane close: (%q, %v), esperaba %q", tc.name, got, ok, tc.base)
			}
		}
	})
}

func TestLaneSymlinkRootAndAnchoredObservation(t *testing.T) {
	ctx := context.Background()

	t.Run("raíz de yoby enlazada: lanes, integración y contenedor con ruta sin resolver", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		// Crear un enlace simbólico apuntando a la raíz real de yoby y configurarlo en targets/laptop.toml.
		realRoot, err := filepath.EvalSymlinks(fx.rootDir)
		if err != nil {
			t.Fatal(err)
		}
		realRoot = filepath.Clean(realRoot)
		linkBase, err := os.MkdirTemp("", "yb-link-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(linkBase) })
		linkRoot := filepath.Join(linkBase, "root-link")
		if err := os.Symlink(realRoot, linkRoot); err != nil {
			t.Fatal(err)
		}
		writeCatalog(t, fx, map[string]string{
			"targets/laptop.toml": fmt.Sprintf("id = \"laptop\"\nroot = %q\n", linkRoot),
		})

		// Contenedor creado con la raíz enlazada SIN resolver: debe seguir siendo propio.
		linkWsDir := filepath.Join(linkRoot, "workspaces", "api-fix")
		wsID := mustCatalogID(t, "api-fix")
		projID := mustCatalogID(t, "api")
		readyContainer := local.ContainerInfo{
			ID:      "cid-sym-root",
			ImageID: testExperienceID,
			Running: true,
			Health:  workspace.HealthHealthy,
			Labels:  workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID),
			Mounts: []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(linkWsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
				{Type: "bind", Source: filepath.Join(linkWsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
			},
		}
		deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{readyContainer}, nil
		}

		openRes, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{
			Workspace: "api-fix",
			Lane:      "symroot",
		}, deps)
		if err != nil {
			t.Fatalf("laneOpenAt con raíz enlazada: %v", err)
		}
		wantAPIWT := filepath.Join(realRoot, "workspaces", "api-fix", "lanes", "symroot", "api")
		if len(openRes.Worktrees) != 2 || openRes.Worktrees[0].Path != wantAPIWT {
			t.Fatalf("worktrees = %+v, quería ruta resuelta %q", openRes.Worktrees, wantAPIWT)
		}

		// Commit en el worktree de api, verificar list, diff, apply, attach y close a través de linkRoot.
		if err := os.WriteFile(filepath.Join(wantAPIWT, "feat.txt"), []byte("hola\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, wantAPIWT, "add", "feat.txt")
		runGitTest(t, wantAPIWT, "commit", "-m", "feat sobre raíz enlazada")

		listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
		if err != nil {
			t.Fatalf("laneListAt con raíz enlazada: %v", err)
		}
		if len(listRes.Lanes) != 1 || listRes.Lanes[0].Name != "symroot" || listRes.Lanes[0].Integration != workspace.LaneListIntegrationPending {
			t.Fatalf("laneListAt inesperado: %+v", listRes.Lanes)
		}

		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "symroot"}, deps)
		if err != nil {
			t.Fatalf("laneDiffAt con raíz enlazada: %v", err)
		}
		if len(diffRes.Repos) != 2 || diffRes.Repos[0].Status != workspace.LaneDiffPending {
			t.Fatalf("laneDiffAt inesperado: %+v", diffRes.Repos)
		}

		applyRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "symroot",
		}, deps)
		if err != nil {
			t.Fatalf("laneApplyAt con raíz enlazada: %v", err)
		}
		if len(applyRes.Applied) != 1 || applyRes.Applied[0].Repository != "api" {
			t.Fatalf("laneApplyAt inesperado: %+v", applyRes)
		}

		if _, err := attachLaneAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{
			Workspace: "api-fix",
			Lane:      "symroot",
		}, deps); err != nil {
			t.Fatalf("attachLaneAt con raíz enlazada: %v", err)
		}

		if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{
			Workspace: "api-fix",
			Lane:      "symroot",
		}, deps); err != nil {
			t.Fatalf("laneCloseAt con raíz enlazada: %v", err)
		}
	})

	t.Run("lanes/<lane> reemplazado por enlace simbólico no se sigue", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		outside := t.TempDir()
		sentinel := filepath.Join(outside, "sentinel.txt")
		if err := os.WriteFile(sentinel, []byte("intacto\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		laneLink := filepath.Join(fx.wsDir, "lanes", "sym-lane")
		if err := os.Symlink(outside, laneLink); err != nil {
			t.Fatal(err)
		}

		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym-lane"}, deps)
		requireCode(t, err, "lane.path_conflict", CategoryGeneral)

		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "sym-lane"}, deps)
		requireCode(t, err, "lane.path_conflict", CategoryGeneral)

		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "sym-lane"}, deps)
		if err != nil {
			t.Fatalf("laneDiffAt: %v", err)
		}
		if diffRes.Repos[0].Status != workspace.LaneDiffBlocked || diffRes.Repos[0].Code != "lane.incomplete" {
			t.Fatalf("diff esperaba lane.incomplete para lanes/<lane> symlink: %+v", diffRes.Repos[0])
		}

		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "sym-lane"}, deps)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)

		if data, rErr := os.ReadFile(sentinel); rErr != nil || string(data) != "intacto\n" {
			t.Fatalf("el directorio externo del enlace fue alterado: data=%q err=%v", data, rErr)
		}
	})

	t.Run("B1-M7: repositories/<repo> o .git enlazados se tratan como repo no disponible (sin workspace.symlink)", func(t *testing.T) {
		for _, kind := range []string{"repo-symlink", "git-symlink"} {
			t.Run(kind, func(t *testing.T) {
				// Helper que sustituye repositories/shared o repositories/shared/.git por un enlace externo.
				replaceSharedWithSymlink := func(t *testing.T, sharedDir string) (outsideRepo, outsideHead string) {
					t.Helper()
					outsideRepo = filepath.Join(t.TempDir(), "external-repo")
					outsideHead = initTestRepo(t, outsideRepo, "main")
					if kind == "repo-symlink" {
						if err := os.RemoveAll(sharedDir); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(outsideRepo, sharedDir); err != nil {
							t.Fatal(err)
						}
					} else {
						sharedGit := filepath.Join(sharedDir, ".git")
						if err := os.RemoveAll(sharedGit); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(filepath.Join(outsideRepo, ".git"), sharedGit); err != nil {
							t.Fatal(err)
						}
					}
					return outsideRepo, outsideHead
				}

				assertExternalUntouched := func(t *testing.T, outsideRepo, outsideHead string) {
					t.Helper()
					if gotHead := runGitTest(t, outsideRepo, "rev-parse", "HEAD"); gotHead != outsideHead {
						t.Fatalf("el repo externo fue modificado: %q vs %q", gotHead, outsideHead)
					}
					if out := runGitTest(t, outsideRepo, "branch", "--list", "lane/*"); out != "" {
						t.Fatalf("se crearon ramas de lane en el repo externo: %q", out)
					}
				}

				// 1. lane open (creación nueva): no sigue el enlace ni da workspace.symlink;
				// falla como repo no disponible (lane.base_not_found en shared).
				t.Run("lane open", func(t *testing.T) {
					fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
					configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
					outsideRepo, outsideHead := replaceSharedWithSymlink(t, sharedDir)

					_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym-new"}, deps)
					cmdErr := requireCode(t, err, "lane.base_not_found", CategoryGeneral)
					if !strings.Contains(cmdErr.Message, "shared") {
						t.Errorf("el mensaje debía mencionar shared: %q", cmdErr.Message)
					}
					assertExternalUntouched(t, outsideRepo, outsideHead)
				})

				// 2. lane list: con una lane abierta, no falla con workspace.symlink;
				// lista la lane como incompleta con shared en MissingRepositories e integración desconocida.
				t.Run("lane list", func(t *testing.T) {
					fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
					configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
					if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym-list"}, deps); err != nil {
						t.Fatalf("laneOpenAt previo: %v", err)
					}
					outsideRepo, outsideHead := replaceSharedWithSymlink(t, sharedDir)

					listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps)
					if err != nil {
						t.Fatalf("laneListAt no debía fallar (ni con workspace.symlink): %v", err)
					}
					if len(listRes.Lanes) != 1 || listRes.Lanes[0].Name != "sym-list" {
						t.Fatalf("lanes = %+v, esperaba [sym-list]", listRes.Lanes)
					}
					if listRes.Lanes[0].Status != "incomplete" {
						t.Errorf("status = %q, quería incomplete", listRes.Lanes[0].Status)
					}
					if !slices.Equal(listRes.Lanes[0].MissingRepositories, []string{"shared"}) {
						t.Errorf("missing_repositories = %v, quería [shared]", listRes.Lanes[0].MissingRepositories)
					}
					if listRes.Lanes[0].Integration != workspace.LaneListIntegrationUnknown {
						t.Errorf("integration = %q, quería %q", listRes.Lanes[0].Integration, workspace.LaneListIntegrationUnknown)
					}
					assertExternalUntouched(t, outsideRepo, outsideHead)
				})

				// 3. lane close: sin workspace.symlink; ante una lane abierta con lanes/<lane>/shared
				// en disco y shared no disponible rechaza con lane.path_conflict y conserva todo.
				t.Run("lane close", func(t *testing.T) {
					fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
					configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
					if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym-close"}, deps); err != nil {
						t.Fatalf("laneOpenAt previo: %v", err)
					}
					outsideRepo, outsideHead := replaceSharedWithSymlink(t, sharedDir)

					_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "sym-close"}, deps)
					requireCode(t, err, "lane.path_conflict", CategoryGeneral)
					if _, statErr := os.Stat(filepath.Join(fx.wsDir, "lanes", "sym-close", "api")); statErr != nil {
						t.Fatalf("el worktree de api debía conservarse: %v", statErr)
					}
					assertExternalUntouched(t, outsideRepo, outsideHead)
				})

				// 4. attach --lane: sin workspace.symlink; rechaza con lane.incomplete
				// (si falta la carpeta de shared) o lane.path_conflict (si sigue en disco sin registrar).
				t.Run("attach --lane", func(t *testing.T) {
					fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
					configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
					if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym-attach"}, deps); err != nil {
						t.Fatalf("laneOpenAt previo: %v", err)
					}
					outsideRepo, outsideHead := replaceSharedWithSymlink(t, sharedDir)

					// Con lanes/sym-attach/shared presente en disco sin repo que lo registre -> lane.path_conflict.
					_, err := attachLaneAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "sym-attach"}, deps)
					requireCode(t, err, "lane.path_conflict", CategoryGeneral)

					// Si además se retiró lanes/sym-attach/shared -> lane.incomplete (igual que repo ausente).
					if err := os.RemoveAll(filepath.Join(fx.wsDir, "lanes", "sym-attach", "shared")); err != nil {
						t.Fatal(err)
					}
					_, err = attachLaneAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "sym-attach"}, deps)
					requireCode(t, err, "lane.incomplete", CategoryGeneral)
					assertExternalUntouched(t, outsideRepo, outsideHead)
				})

				// 5. diff y apply siguen dando lane.repo_unavailable por repo.
				t.Run("lane diff y apply", func(t *testing.T) {
					fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
					configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
					outsideRepo, outsideHead := replaceSharedWithSymlink(t, sharedDir)

					diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "sym-int"}, deps)
					if err != nil {
						t.Fatalf("laneDiffAt: %v", err)
					}
					if diffRes.Repos[1].Status != workspace.LaneDiffBlocked || diffRes.Repos[1].Code != "lane.repo_unavailable" {
						t.Fatalf("shared debía quedar lane.repo_unavailable: %+v", diffRes.Repos[1])
					}
					_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "sym-int"}, deps)
					requireCode(t, err, "lane.repo_unavailable", CategoryGeneral)
					assertExternalUntouched(t, outsideRepo, outsideHead)
				})
			})
		}
	})

	t.Run("TopLevel informado a través de un enlace no coincide ni se resuelve en el target", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "symtop"}, deps); err != nil {
			t.Fatalf("laneOpenAt: %v", err)
		}

		// Alias symlink que con EvalSymlinks resolvería al mismo directorio que sharedDir,
		// pero sin EvalSymlinks en el target no coincide con filepath.Clean(repoDir).
		aliasShared := filepath.Join(t.TempDir(), "shared-alias")
		if err := os.Symlink(sharedDir, aliasShared); err != nil {
			t.Fatal(err)
		}
		resolvedShared, err := filepath.EvalSymlinks(sharedDir)
		if err != nil {
			t.Fatal(err)
		}
		resolvedShared = filepath.Clean(resolvedShared)

		deps.gitInspectPaths = func(c context.Context, dir string) (local.WorktreeGitPaths, error) {
			p, err := local.GitInspectWorktreeGitPaths(c, dir)
			if err != nil {
				return p, err
			}
			if filepath.Clean(dir) == resolvedShared {
				p.TopLevel = aliasShared
			}
			return p, nil
		}

		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "symtop"}, deps)
		if err != nil {
			t.Fatalf("laneDiffAt: %v", err)
		}
		if diffRes.Repos[1].Status != workspace.LaneDiffBlocked || diffRes.Repos[1].Code != "lane.repo_unavailable" {
			t.Fatalf("TopLevel enlazado debía rechazarse como lane.repo_unavailable: %+v", diffRes.Repos[1])
		}

		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "symtop"}, deps)
		requireCode(t, err, "lane.repo_unavailable", CategoryGeneral)
	})
}

func TestLaneImageResolution(t *testing.T) {
	ctx := context.Background()

	const (
		storedLocalID  = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
		publishedID    = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
		publishedDig   = "ghcr.io/yohanyflores/yoby-experience@" + publishedID
		otherChannelID = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
	)

	forbidPullAndVersions := func(t *testing.T, deps openDeps, targetApp *openRecordingApplier) openDeps {
		t.Helper()
		d := deps
		d.dockerReadImageFile = func(context.Context, string, string) ([]byte, error) {
			t.Fatal("las lanes no deben invocar observeExperienceVersions")
			return nil, nil
		}
		d.dockerInspectImage = func(context.Context, string) (string, error) {
			t.Fatal("las lanes (salvo lane open) no deben consultar el canal actual de yoby")
			return "", nil
		}
		orig := targetApp.fn
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			for _, st := range p.Steps {
				if _, isPull := st.(plan.ImagePullStep); isPull {
					t.Fatalf("las lanes (salvo lane open) no deben descargar imágenes (ImagePullStep)")
				}
			}
			return orig(c, p)
		}
		return d
	}

	t.Run("Docker detenido al consultar da docker.unavailable y no modifica repos", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-login"}, deps); err != nil {
			t.Fatal(err)
		}
		headBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")

		downDeps := deps
		downDeps.dockerCheck = func(context.Context) error { return local.ErrDockerUnavailable }

		_, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "fix-login"}, downDeps)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, downDeps)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "fix-login"}, downDeps)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-login"}, downDeps)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = attachLaneAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-login"}, downDeps)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)

		if got := runGitTest(t, apiDir, "rev-parse", "HEAD"); got != headBefore {
			t.Errorf("el repo cambió con Docker detenido: %q vs %q", got, headBefore)
		}
	})

	t.Run("Imagen del workspace borrada (local) da experience.image_missing sugiriendo experience upgrade", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		storeTestExperience(t, fx, storedLocalID, "")
		d := forbidPullAndVersions(t, deps, targetApp)
		d.dockerImageDetails = func(_ context.Context, imageRef string) (local.ImageInfo, error) {
			if imageRef != storedLocalID {
				t.Errorf("debía inspeccionar el ID registrado %s, recibió %s", storedLocalID, imageRef)
			}
			return local.ImageInfo{}, local.ErrDockerImageMissing
		}

		_, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		cmdErr := requireCode(t, err, "experience.image_missing", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby experience upgrade api-fix") {
			t.Errorf("debía sugerir `yoby experience upgrade api-fix`: %q", cmdErr.Message)
		}
	})

	t.Run("Imagen publicada que falta en Docker da experience.image_missing sugiriendo yoby open sin pull", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		storeTestExperience(t, fx, publishedID, publishedDig)
		d := forbidPullAndVersions(t, deps, targetApp)
		d.dockerImageDetails = func(_ context.Context, imageRef string) (local.ImageInfo, error) {
			if imageRef != publishedID {
				t.Errorf("debía inspeccionar el ID registrado %s, recibió %s", publishedID, imageRef)
			}
			return local.ImageInfo{}, local.ErrDockerImageMissing
		}

		_, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		cmdErr := requireCode(t, err, "experience.image_missing", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby open api-fix") {
			t.Errorf("debía sugerir `yoby open api-fix`: %q", cmdErr.Message)
		}
		if len(targetApp.plans) != 0 {
			t.Errorf("no debía ejecutar ningún plan/pull: %d", len(targetApp.plans))
		}
	})

	t.Run("Workspace nunca abierto (sin registro ni contenedor) da experience.image_missing sugiriendo yoby open sin pull", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		d := forbidPullAndVersions(t, deps, targetApp)
		d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return nil, nil
		}

		_, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		cmdErr := requireCode(t, err, "experience.image_missing", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby open api-fix") {
			t.Errorf("debía sugerir `yoby open api-fix`: %q", cmdErr.Message)
		}
		if len(targetApp.plans) != 0 {
			t.Errorf("no debía ejecutar ningún plan/pull: %d", len(targetApp.plans))
		}
	})

	t.Run("Experiencia de otro contrato con relative-worktrees funciona en lanes sin fallar por contrato", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "old-contract"}, deps); err != nil {
			t.Fatal(err)
		}
		storeTestExperience(t, fx, storedLocalID, "")

		d := forbidPullAndVersions(t, deps, targetApp)
		d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			t.Fatal("con experiencia registrada, lane list/diff/apply no deben consultar contenedores")
			return nil, nil
		}
		var inspected []string
		d.dockerImageDetails = func(_ context.Context, imageRef string) (local.ImageInfo, error) {
			inspected = append(inspected, imageRef)
			// Contrato anterior ("1"), sin ToolsLabel ni DotfilesLabel, pero con relative-worktrees=true.
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel:          "1",
				experience.RelativeWorktreesLabel: "true",
			}}, nil
		}

		listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		if err != nil {
			t.Fatalf("laneListAt con contrato anterior falló: %v", err)
		}
		if len(listRes.Lanes) != 1 || listRes.Lanes[0].Name != "old-contract" {
			t.Fatalf("laneListAt inesperado: %+v", listRes.Lanes)
		}
		if _, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "old-contract"}, d); err != nil {
			t.Fatalf("laneDiffAt con contrato anterior falló: %v", err)
		}
		if _, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "old-contract"}, d); err != nil {
			t.Fatalf("laneApplyAt con contrato anterior falló: %v", err)
		}
		if len(inspected) != 3 || inspected[0] != storedLocalID || inspected[1] != storedLocalID || inspected[2] != storedLocalID {
			t.Errorf("debía inspeccionar siempre %s, obtuvo %v", storedLocalID, inspected)
		}

		// Sin la capacidad relative-worktrees falla con lane.git_incompatible.
		d.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel: experience.ContractVersion,
				experience.ToolsLabel:    "git,mise,zellij",
				experience.DotfilesLabel: "~/.config/lazygit/config.yml",
			}}, nil
		}
		_, err = laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		requireCode(t, err, "lane.git_incompatible", CategoryGeneral)
	})

	t.Run("Sin registro usa contenedor propio y rechaza contenedor ajeno", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		d := forbidPullAndVersions(t, deps, targetApp)

		// Contenedor ajeno (monta otra carpeta repositories/) -> workspace.foreign_container.
		d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{
				ID:      "cid-foreign",
				ImageID: storedLocalID,
				Mounts:  []local.ContainerMount{{Type: "bind", Source: t.TempDir(), Destination: workspace.ContainerRepositoriesDir, RW: true}},
			}}, nil
		}
		_, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		requireCode(t, err, "workspace.foreign_container", CategoryGeneral)

		// Contenedor propio apagado sin registro -> inspecciona su ImageID.
		wsID := mustCatalogID(t, "api-fix")
		projID := mustCatalogID(t, "api")
		d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{
				ID:      "cid-stopped-own",
				ImageID: storedLocalID,
				Running: false,
				Labels:  workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID),
				Mounts:  []local.ContainerMount{{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true}},
			}}, nil
		}
		var gotInspected string
		d.dockerImageDetails = func(_ context.Context, imageRef string) (local.ImageInfo, error) {
			gotInspected = imageRef
			return local.ImageInfo{Labels: map[string]string{
				experience.RelativeWorktreesLabel: "true",
			}}, nil
		}
		if _, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d); err != nil {
			t.Fatalf("laneListAt con contenedor propio apagado falló: %v", err)
		}
		if gotInspected != storedLocalID {
			t.Errorf("debía inspeccionar la imagen del contenedor propio %s, obtuvo %s", storedLocalID, gotInspected)
		}
	})

	t.Run("lane open reutiliza la imagen registrada del workspace sin usar la experiencia actual de yoby", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		storeTestExperience(t, fx, storedLocalID, "")

		wsID := mustCatalogID(t, "api-fix")
		projID := mustCatalogID(t, "api")
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return []local.ContainerInfo{{
				ID:      "cid-ready",
				ImageID: storedLocalID,
				Running: true,
				Health:  workspace.HealthHealthy,
				Labels:  workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID),
				Mounts: []local.ContainerMount{
					{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
					{Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
				},
			}}, nil
		}
		// El canal actual de yoby apunta a otra imagen (otherChannelID), pero lane open debe usar storedLocalID.
		deps.dockerInspectImage = func(context.Context, string) (string, error) {
			return otherChannelID, nil
		}
		var inspected []string
		deps.dockerImageDetails = func(_ context.Context, imageRef string) (local.ImageInfo, error) {
			inspected = append(inspected, imageRef)
			if imageRef == otherChannelID {
				t.Fatalf("lane open no debía inspeccionar ni usar la imagen del canal actual %s", otherChannelID)
			}
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel:          experience.ContractVersion,
				experience.ToolsLabel:             "git,mise,zellij",
				experience.DotfilesLabel:          "~/.config/lazygit/config.yml",
				experience.RelativeWorktreesLabel: "true",
			}}, nil
		}

		// B2-M1: el relevo debe correr con la misma imagen que lane open eligió.
		var relayImages []string
		openRelay := deps.openGitRelay
		deps.openGitRelay = func(c context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			relayImages = append(relayImages, opts.Image)
			return openRelay(c, opts)
		}

		res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "reuse-img"}, deps)
		if err != nil {
			t.Fatalf("laneOpenAt reutilizando imagen del workspace falló: %v", err)
		}
		if res.Lane != "reuse-img" {
			t.Fatalf("resultado inesperado: %+v", res)
		}
		if len(relayImages) != 1 || relayImages[0] != storedLocalID {
			t.Errorf("el relevo de lane open debía usar la imagen registrada %s, recibió %v", storedLocalID, relayImages)
		}
		if !slices.Contains(inspected, storedLocalID) {
			t.Errorf("lane open debía reutilizar la imagen registrada %s, inspeccionadas: %v", storedLocalID, inspected)
		}
		for _, p := range targetApp.plans {
			for _, st := range p.Steps {
				if _, isPull := st.(plan.ImagePullStep); isPull {
					t.Errorf("lane open no debía descargar imagen cuando la registrada está presente")
				}
			}
		}
	})
}

// B2-B4: cancelar mientras se resuelve la base de la lane no la informa como
// ausente (lane.base_not_found) y no crea worktrees.
func TestLaneOpenCanceledWhileResolvingBaseIsNotBaseNotFound(t *testing.T) {
	fx, _, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resolve := deps.gitResolveCommit
	if resolve == nil {
		resolve = local.GitResolveCommit
	}
	// shared es el último repo observado: después de su base solo queda el
	// plan, que con una base ausente daría lane.base_not_found.
	deps.gitResolveCommit = func(c context.Context, repoDir, rev string) (string, error) {
		if repoDir == sharedDir {
			cancel()
			return "", fmt.Errorf("git rev-parse %s: %w", rev, c.Err())
		}
		return resolve(c, repoDir, rev)
	}

	_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "cancelada"}, deps)
	if err == nil {
		t.Fatal("laneOpenAt cancelado no podía terminar bien")
	}
	if ce, ok := AsError(err); ok && ce.Code == "lane.base_not_found" {
		t.Fatalf("una cancelación no es una base ausente: %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("el error debía conservar la cancelación: %v", err)
	}
	if _, statErr := os.Lstat(filepath.Join(fx.wsDir, "lanes", "cancelada")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("no debía crear la lane tras cancelar: %v", statErr)
	}
}

func TestLaneRelaySessionLifecycleAndGuards(t *testing.T) {
	requireTestGitRelativeWorktrees(t)
	ctx := context.Background()

	t.Run("Git 2.47 en el target con imagen compatible permite todo el ciclo de lanes", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		runGitTest(t, apiDir, "config", "--local", "user.name", "Tester")
		runGitTest(t, apiDir, "config", "--local", "user.email", "t@example.test")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Skipf("git no encontrado en PATH: %v", err)
		}
		shimDir := t.TempDir()
		shimPath := filepath.Join(shimDir, "git")
		shimScript := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  echo \"git version 2.47.3\"\n  exit 0\nfi\nexec %q \"$@\"\n", realGit)
		if err := os.WriteFile(shimPath, []byte(shimScript), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		// Confirmar que el git del target responde 2.47.3.
		out, err := exec.Command("git", "--version").Output()
		if err != nil || !strings.Contains(string(out), "2.47.3") {
			t.Fatalf("el shim de git 2.47 no se activó: %q, %v", string(out), err)
		}

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "compat-247"}, deps); err != nil {
			t.Fatalf("laneOpenAt con Git 2.47 en target falló: %v", err)
		}
		if _, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, deps); err != nil {
			t.Fatalf("laneListAt con Git 2.47 en target falló: %v", err)
		}
		if _, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "compat-247"}, deps); err != nil {
			t.Fatalf("attachAt --lane con Git 2.47 en target falló: %v", err)
		}

		laneAPI := filepath.Join(fx.wsDir, "lanes", "compat-247", "api")
		if err := os.WriteFile(filepath.Join(laneAPI, "compat.txt"), []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, laneAPI, "add", "compat.txt")
		runGitTest(t, laneAPI, "commit", "-m", "compat 247")

		if _, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "compat-247"}, deps); err != nil {
			t.Fatalf("laneDiffAt con Git 2.47 en target falló: %v", err)
		}
		if _, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "compat-247"}, deps); err != nil {
			t.Fatalf("laneApplyAt con Git 2.47 en target falló: %v", err)
		}
		if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "compat-247"}, deps); err != nil {
			t.Fatalf("laneCloseAt con Git 2.47 en target falló: %v", err)
		}
	})

	t.Run("sesión del relevo cerrada antes de conectar en lane open (--here y gráfico) y attach --lane", func(t *testing.T) {
		trackRelay := func(base openDeps, hostApp *openRecordingApplier) (openDeps, *atomic.Int32, *atomic.Int32, *atomic.Bool) {
			var opened, closed atomic.Int32
			var closedAtHostApply atomic.Bool
			base.openGitRelay = func(c context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
				opened.Add(1)
				return openInProcessGitRelayWithClose(c, opts, func() { closed.Add(1) })
			}
			hostApp.fn = func(context.Context, plan.Plan) error {
				closedAtHostApply.Store(opened.Load() > 0 && closed.Load() == opened.Load())
				return nil
			}
			return base, &opened, &closed, &closedAtHostApply
		}

		// 1. lane open gráfico (PlanLaneLaunch)
		fx, _, _, _, deps, _, hostApp := setupTwoRepoLaneFixture(t)
		deps, opened, closed, closedAtHost := trackRelay(deps, hostApp)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "close-before-launch"}, deps); err != nil {
			t.Fatalf("laneOpenAt gráfico falló: %v", err)
		}
		if opened.Load() != 1 || closed.Load() != 1 {
			t.Fatalf("esperaba 1 sesión abierta y cerrada, obtuvo opened=%d closed=%d", opened.Load(), closed.Load())
		}
		if !closedAtHost.Load() {
			t.Errorf("la sesión del relevo debía estar cerrada antes de PlanLaneLaunch")
		}

		// 2. lane open --here (PlanLaneAttach)
		deps2, opened2, closed2, closedAtHost2 := trackRelay(deps, hostApp)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "close-before-here", Here: true}, deps2); err != nil {
			t.Fatalf("laneOpenAt --here falló: %v", err)
		}
		if opened2.Load() != 1 || closed2.Load() != 1 {
			t.Fatalf("esperaba 1 sesión abierta y cerrada en --here, obtuvo opened=%d closed=%d", opened2.Load(), closed2.Load())
		}
		if !closedAtHost2.Load() {
			t.Errorf("la sesión del relevo debía estar cerrada antes de PlanLaneAttach en lane open --here")
		}

		// 3. attach --lane (PlanLaneAttach)
		deps3, opened3, closed3, closedAtHost3 := trackRelay(deps, hostApp)
		if _, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "close-before-launch"}, deps3); err != nil {
			t.Fatalf("attachAt --lane falló: %v", err)
		}
		if opened3.Load() != 1 || closed3.Load() != 1 {
			t.Fatalf("esperaba 1 sesión abierta y cerrada en attach --lane, obtuvo opened=%d closed=%d", opened3.Load(), closed3.Load())
		}
		if !closedAtHost3.Load() {
			t.Errorf("la sesión del relevo debía estar cerrada antes de PlanLaneAttach en attach --lane")
		}
	})

	t.Run("lane open crea lanes/ anclado antes de abrir el relevo", func(t *testing.T) {
		fx, _, _, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		lanesDir := filepath.Join(fx.wsDir, "lanes")
		if err := os.RemoveAll(lanesDir); err != nil {
			t.Fatal(err)
		}
		// Sin contenedor previo: lane open crea lanes/ antes de abrir el relevo y luego levanta el workspace.
		var started atomic.Bool
		origTargetFn := targetApp.fn
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			for _, st := range p.Steps {
				if _, ok := st.(plan.ComposeUpStep); ok {
					started.Store(true)
				}
			}
			return origTargetFn(c, p)
		}
		origFind := deps.dockerFindContainers
		deps.dockerFindContainers = func(c context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			if !started.Load() {
				return nil, nil
			}
			return origFind(c, labels)
		}

		var sawMountLanes bool
		var sawDirExists bool
		deps.openGitRelay = func(c context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			sawMountLanes = opts.MountLanes
			if st, err := os.Stat(opts.LanesDir); err == nil && st.IsDir() {
				sawDirExists = true
			}
			return openInProcessGitRelay(c, opts)
		}
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "mkdir-lanes"}, deps); err != nil {
			t.Fatalf("laneOpenAt sin lanes/ previo falló: %v", err)
		}
		if !sawMountLanes || !sawDirExists {
			t.Errorf("lane open debía crear lanes/ antes de abrir el relevo: mountLanes=%v dirExists=%v", sawMountLanes, sawDirExists)
		}
	})

	t.Run("precedencia: Docker, imagen y contenedor de Git antes que lane inexistente", func(t *testing.T) {
		fx, _, _, _, baseDeps, _, _ := setupTwoRepoLaneFixture(t)

		// 1. Docker detenido + lane inexistente -> docker.unavailable en todos los comandos de consulta/mutación.
		dNoDocker := baseDeps
		dNoDocker.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{}, local.ErrDockerUnavailable
		}
		dNoDocker.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return nil, local.ErrDockerUnavailable
		}
		_, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "no-existe"}, dNoDocker)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "no-existe"}, dNoDocker)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "no-existe"}, dNoDocker)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "no-existe"}, dNoDocker)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)

		// 2. Imagen ausente + lane inexistente -> experience.image_missing.
		dNoImg := baseDeps
		dNoImg.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{}, local.ErrDockerImageMissing
		}
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "no-existe"}, dNoImg)
		requireCode(t, err, "experience.image_missing", CategoryGeneral)

		// 3. Fallo al abrir el contenedor de Git + lane inexistente -> lane.git_container_failed.
		dBadRelay := baseDeps
		dBadRelay.openGitRelay = func(context.Context, local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			return nil, fmt.Errorf("arranque de relevo fallido: %w", local.ErrGitRelay)
		}
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "no-existe"}, dBadRelay)
		requireCode(t, err, "lane.git_container_failed", CategoryGeneral)
	})

	t.Run("B1-B5: ErrRelay al retirar el segundo worktree en lane close devuelve lane.git_container_failed con detalle parcial", func(t *testing.T) {
		fx, _, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "close-partial-relay"}, deps); err != nil {
			t.Fatalf("laneOpenAt falló: %v", err)
		}

		// Matar el relevo justo antes del segundo `worktree remove` usando un proxy de mensajes.
		var removeCount atomic.Int32
		deps.openGitRelay = newRelayFaultOpener(t, func(op string, args []string) bool {
			if op == "git" && slices.Contains(args, "worktree") && slices.Contains(args, "remove") {
				return removeCount.Add(1) == 2
			}
			return false
		}, nil)

		_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "close-partial-relay"}, deps)
		requireCode(t, err, "lane.git_container_failed", CategoryGeneral)
		var ce *Error
		if !errors.As(err, &ce) {
			t.Fatalf("esperaba *Error, obtuvo %T", err)
		}
		details, ok := ce.Details.(LaneCloseResult)
		if !ok {
			t.Fatalf("esperaba detalles LaneCloseResult, obtuvo %T", ce.Details)
		}
		if !details.SessionStopped {
			t.Errorf("debía preservar SessionStopped=true")
		}
		if len(details.RemovedWorktrees) != 1 || details.RemovedWorktrees[0].Repository != "api" {
			t.Errorf("debía preservar api retirado, obtuvo %+v", details.RemovedWorktrees)
		}
		if len(details.PendingWorktrees) != 1 || details.PendingWorktrees[0].Repository != "shared" {
			t.Errorf("debía preservar shared pendiente, obtuvo %+v", details.PendingWorktrees)
		}
	})
}

// Un contenedor con los montajes de antes del ADR-0022, en marcha o detenido,
// hace fallar `lane open` con workspace.unsafe_mounts sin aplicar ningún paso.
func TestLaneOpenRejectsUnsafeMounts(t *testing.T) {
	ctx := context.Background()
	for _, running := range []bool{true, false} {
		t.Run(fmt.Sprintf("en marcha %v", running), func(t *testing.T) {
			fx, _, _, _, deps, targetApp, hostApp := setupTwoRepoLaneFixture(t)
			legacy := legacyMountsContainer(fx, "cid-viejo", running)
			legacy.Labels = workspace.ProjectContainerLabels(mustCatalogID(t, "api-fix"), mustCatalogID(t, "api"), deps.ownerUID)
			legacy.Mounts = append(legacy.Mounts, local.ContainerMount{
				Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true,
			})
			deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
				return []local.ContainerInfo{legacy}, nil
			}
			_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-a"}, deps)
			cmdErr := requireCode(t, err, "workspace.unsafe_mounts", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "yoby open api-fix --recreate") {
				t.Errorf("el mensaje %q debe sugerir yoby open api-fix --recreate", cmdErr.Message)
			}
			if len(targetApp.plans) != 0 || len(hostApp.plans) != 0 {
				t.Fatalf("se aplicaron planes con montajes anidados: %+v %+v", targetApp.plans, hostApp.plans)
			}
			if _, err := os.Stat(workspace.LaneDir(fx.wsDir, mustCatalogID(t, "fix-a"))); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("no debía crear la carpeta de la lane: %v", err)
			}
		})
	}
}

// Spec targets, «Comandos de lanes en un target remoto»: los seis comandos
// fallan con target.remote_unsupported sin conectarse al target. Un ssh
// falso en el PATH anota cualquier invocación.
func TestLaneCommandsRejectRemoteTarget(t *testing.T) {
	fx := setupOpenFixture(t, "", "", "")
	sshDir := t.TempDir()
	sshLog := filepath.Join(sshDir, "ssh.log")
	if err := os.WriteFile(filepath.Join(sshDir, "ssh"), []byte("#!/bin/sh\necho \"$*\" >> "+sshLog+"\nexit 255\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", sshDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	dials := 0
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		dials++
		return nil, errors.New("no debía conectarse")
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	ctx := context.Background()
	applier := &openRecordingApplier{}
	deps := makeTestDeps(fx, applier, applier)
	ws := "api-remoto"
	for name, run := range map[string]func() error{
		"lane open": func() error {
			_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: ws, Lane: "fix-login"}, deps)
			return err
		},
		"lane list": func() error {
			_, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: ws}, deps)
			return err
		},
		"lane diff": func() error {
			_, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{Workspace: ws, Lane: "fix-login"}, deps)
			return err
		},
		"lane apply": func() error {
			_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: ws, Lane: "fix-login"}, deps)
			return err
		},
		"lane close": func() error {
			_, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: ws, Lane: "fix-login"}, deps)
			return err
		},
		"attach --lane": func() error {
			_, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: ws, Lane: "fix-login"}, deps)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			requireCode(t, run(), "target.remote_unsupported", CategoryGeneral)
		})
	}
	// Spec experiencia, «Configuración de zellij del perfil»: las lanes son solo
	// locales, y un perfil con su configuración de zellij no cambia el rechazo.
	writeCatalog(t, fx, profileZellijFiles)
	t.Run("con la configuración de zellij del perfil", func(t *testing.T) {
		_, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: ws, Lane: "fix-login", Here: true}, deps)
		requireCode(t, err, "target.remote_unsupported", CategoryGeneral)
		_, err = attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: ws, Lane: "fix-login"}, deps)
		requireCode(t, err, "target.remote_unsupported", CategoryGeneral)
	})
	if dials != 0 || len(applier.plans) != 0 {
		t.Errorf("sin conexión ni planes: %d conexiones, %d planes", dials, len(applier.plans))
	}
	if _, err := os.Stat(sshLog); !errors.Is(err, os.ErrNotExist) {
		data, _ := os.ReadFile(sshLog)
		t.Errorf("ssh no debía ejecutarse: %s", data)
	}
}

// Spec experiencia, «Configuración de zellij del perfil»: en local, la sesión
// de la lane se crea y se conecta con ZELLIJ_CONFIG_FILE del perfil, sin
// perder su ZELLIJ_SOCKET_DIR.
func TestLaneProfileZellijConfig(t *testing.T) {
	ctx := context.Background()
	fx, _, _, sessions, deps, targetApp, hostApp := setupTwoRepoLaneFixture(t)
	writeCatalog(t, fx, profileZellijFiles)

	if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-login", Here: true}, deps); err != nil {
		t.Fatalf("lane open --here: %v", err)
	}
	sock := sessions.sockByLane["fix-login"]
	if sock == "" {
		t.Fatal("la lane debía tener un ZELLIJ_SOCKET_DIR")
	}
	want := map[string]string{"ZELLIJ_SOCKET_DIR": sock, "ZELLIJ_CONFIG_FILE": "/home/yoby/.config/zellij/config.kdl"}

	var created []plan.ExecStep
	for _, p := range targetApp.plans {
		for _, step := range p.Steps {
			if st, ok := step.(plan.ExecStep); ok && slices.Contains(st.Args, "--create-background") {
				created = append(created, st)
			}
		}
	}
	if len(created) != 1 || !reflect.DeepEqual(created[0].Env, want) {
		t.Fatalf("ExecStep de create-background = %+v, esperaba Env %v", created, want)
	}

	lastAttach := func() plan.AttachStep {
		t.Helper()
		if len(hostApp.plans) == 0 {
			t.Fatal("no hubo plan del host")
		}
		att, ok := hostApp.plans[len(hostApp.plans)-1].Steps[0].(plan.AttachStep)
		if !ok {
			t.Fatalf("plan del host inesperado: %+v", hostApp.plans)
		}
		return att
	}
	if att := lastAttach(); !att.LiveOnly || !reflect.DeepEqual(att.Env, want) {
		t.Errorf("lane open --here: AttachStep = %+v, esperaba Env %v", att, want)
	}

	hostApp.plans = nil
	if _, err := attachAt(ctx, fx.catalogDir, fx.localFile, AttachOptions{Workspace: "api-fix", Lane: "fix-login"}, deps); err != nil {
		t.Fatalf("attach --lane: %v", err)
	}
	if att := lastAttach(); !att.LiveOnly || !reflect.DeepEqual(att.Env, want) {
		t.Errorf("attach --lane: AttachStep = %+v, esperaba Env %v", att, want)
	}
}

// Diseño, decisión 3: el arranque de lane open, con y sin clones faltantes,
// recibe las mismas carpetas persistentes e identidad de git que la
// publicación: crea las carpetas, escribe git/config y el hash de PlanOpen es
// el de la configuración publicada (sin aviso de desactualizado).
func TestLaneOpenStartupEnvironment(t *testing.T) {
	requireTestGitRelativeWorktrees(t)
	ctx := context.Background()
	keyFile := filepath.Join(t.TempDir(), "fake_key")
	if err := os.WriteFile(keyFile, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := setupOpenFixture(t, "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\""+keyFile+"\"]\n", "", "")
	fx, _, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixtureFrom(t, base)
	srcShared := filepath.Join(t.TempDir(), "shared")
	initTestRepo(t, srcShared, "main")
	writeCatalog(t, fx, map[string]string{
		"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nname = \"shared\"\nurl = \"" + srcShared + "\"\n",
		"profile/yoby.toml":         envPersistTOML,
		"identities/cliente.toml":   envIdentityGit,
	})
	deps.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
		return local.ImageInfo{Labels: envLabels()}, nil
	}

	// Sin agente real: los clones van sin su entorno.
	inner := targetApp.fn
	var started atomic.Bool
	targetApp.fn = func(c context.Context, p plan.Plan) error {
		filter := func(steps []plan.Step) []plan.Step {
			var out []plan.Step
			for _, s := range steps {
				switch st := s.(type) {
				case plan.AgentStartStep, plan.AgentAddKeyStep, plan.AgentStopStep:
				case plan.GitCloneStep:
					st.Env = nil
					out = append(out, st)
				case plan.ComposeUpStep:
					started.Store(true)
					out = append(out, st)
				default:
					out = append(out, s)
				}
			}
			return out
		}
		return inner(c, plan.Plan{Steps: filter(p.Steps), AlwaysSteps: filter(p.AlwaysSteps)})
	}
	wsID := mustCatalogID(t, "api-fix")
	projID := mustCatalogID(t, "api")
	container := func(running bool, hash string) local.ContainerInfo {
		labels := workspace.ProjectContainerLabels(wsID, projID, deps.ownerUID)
		if hash != "" {
			labels[workspace.LabelConfig] = hash
		}
		health := ""
		if running {
			health = workspace.HealthHealthy
		}
		return local.ContainerInfo{
			ID: "cid-lane", ImageID: testExperienceID, Running: running, Health: health, Labels: labels,
			Mounts: []local.ContainerMount{
				{Type: "bind", Source: filepath.Join(fx.wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
				{Type: "bind", Source: filepath.Join(fx.wsDir, "lanes"), Destination: workspace.ContainerLanesDir, RW: true},
			},
		}
	}
	// before es el contenedor antes de arrancar (nil si no hay); después del
	// compose up hay uno listo.
	useContainers := func(before *local.ContainerInfo) {
		started.Store(false)
		deps.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			if started.Load() {
				return []local.ContainerInfo{container(true, "")}, nil
			}
			if before == nil {
				return nil, nil
			}
			return []local.ContainerInfo{*before}, nil
		}
	}
	clean := func() {
		for _, p := range []string{
			filepath.Join(fx.rootDir, "user", "home", ".local"),
			filepath.Join(fx.rootDir, "user", "identity-home", "cliente", ".config"),
			filepath.Join(fx.wsDir, "home", ".local"),
			workspace.GitIdentityPath(fx.wsDir),
		} {
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Primer arranque, sin contenedor: deja la configuración publicada.
	useContainers(nil)
	if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "uno"}, deps); err != nil {
		t.Fatalf("lane open sin contenedor: %v", err)
	}
	requireEnvironment(t, fx.rootDir, fx.wsDir, envGitConfig)
	hash := publishedConfigHash(t, fx.wsDir)

	// Spec workspaces, «Claves al abrir una lane»: el primer arranque creó
	// ssh/ vacía, y otro no toca lo que publicó `open`.
	if entries, err := os.ReadDir(workspace.SSHDir(fx.wsDir)); err != nil || len(entries) != 0 {
		t.Errorf("ssh/ debía existir y estar vacía: %v, %v", entries, err)
	}
	const published = "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5\n"
	publishedKeys := filepath.Join(workspace.SSHDir(fx.wsDir), "known_hosts")
	writeFixture(t, publishedKeys, published, 0o644)
	t.Cleanup(func() {
		if data, err := os.ReadFile(publishedKeys); err != nil || string(data) != published {
			t.Errorf("lane open cambió las claves publicadas: %q, %v", data, err)
		}
	})

	t.Run("arranque sin clones faltantes", func(t *testing.T) {
		clean()
		stopped := container(false, hash)
		useContainers(&stopped)
		res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "dos"}, deps)
		if err != nil {
			t.Fatalf("lane open: %v", err)
		}
		if hasStaleWarning(res.Warnings) {
			t.Errorf("el hash de PlanOpen debía ser el publicado: %v", res.Warnings)
		}
		requireEnvironment(t, fx.rootDir, fx.wsDir, envGitConfig)
	})

	t.Run("arranque con clones faltantes", func(t *testing.T) {
		clean()
		if err := os.RemoveAll(sharedDir); err != nil {
			t.Fatal(err)
		}
		stopped := container(false, hash)
		useContainers(&stopped)
		res, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "tres"}, deps)
		if err != nil {
			t.Fatalf("lane open: %v", err)
		}
		if !slices.Equal(res.ClonedRepos, []string{"shared"}) {
			t.Errorf("debía clonar shared: %v", res.ClonedRepos)
		}
		if hasStaleWarning(res.Warnings) {
			t.Errorf("el hash de PlanOpen debía ser el publicado: %v", res.Warnings)
		}
		requireEnvironment(t, fx.rootDir, fx.wsDir, envGitConfig)
	})
}

// Spec identidades, «Clonado temporal con la publicación de otro host» y
// «Clonado temporal sin publicación», con `lane open`.
func TestLaneOpenTemporaryAgent(t *testing.T) {
	requireTestGitRelativeWorktrees(t)
	for _, foreign := range []bool{true, false} {
		t.Run(fmt.Sprintf("publicación ajena viva: %v", foreign), func(t *testing.T) {
			key := generateSSHKey(t, t.TempDir(), "cliente")
			base := setupOpenFixture(t, "this_target = \"laptop\"\nterminal = \"kitty\"\n\n[identities.cliente]\nkeys = [\""+key+"\"]\n", "", "")
			fx, _, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixtureFrom(t, base)
			if err := os.RemoveAll(sharedDir); err != nil {
				t.Fatal(err)
			}
			writeCatalog(t, fx, map[string]string{
				"projects/api/project.toml": fmt.Sprintf("id = \"api\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nname = \"shared\"\nurl = %q\n", createBareRepo(t, t.TempDir(), "shared")),
			})
			want := ""
			if foreign {
				want, _ = foreignPublication(t, agentDirOf(fx))
			}
			spy := newCloneSpy(deps.targetApplier)
			deps.targetApplier, deps.agentIsReady = spy, local.AgentIsReady
			res, err := laneOpenAt(context.Background(), fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-1"}, deps)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.ClonedRepos, []string{"shared"}) {
				t.Errorf("ClonedRepos = %v", res.ClonedRepos)
			}
			requireTemporaryClone(t, spy, agentDirOf(fx))
			if got := linkOf(t, filepath.Join(agentDirOf(fx), "agent.sock")); got != want {
				t.Errorf("agent.sock -> %q, esperaba %q sin cambios", got, want)
			}
		})
	}
}

// `lane open` enciende los servicios solo cuando arranca el workspace, después
// de abrir la ventana, y no entra en la red de los de otra raíz (ADR-0049).
func TestLaneOpenStartsServices(t *testing.T) {
	quickServices(t)
	fx, _, _, _, deps, targetApp, hostApp := setupTwoRepoLaneFixture(t)
	docker := &dockerWorld{fail: map[plan.StepKind]error{}}
	f := &lifecycleFixture{fx: fx, docker: docker, ws: "api-fix", wsDir: fx.wsDir, target: "laptop"}
	f.deps.open = deps
	f.useServices(t, postgresFragment, "postgres:17")
	deps = f.deps.open
	ready := deps.dockerFindContainers
	running := false
	deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		ws, _ := ready(ctx, labels)
		ws[0].Labels[workspace.LabelComposeService] = workspace.ComposeService
		ws[0].Running = running
		if !running {
			ws[0].Health = ""
		}
		services, _ := docker.find(ctx, labels)
		return append(ws, services...), nil
	}
	apply := targetApp.fn
	targetApp.fn = func(ctx context.Context, p plan.Plan) error {
		var rest plan.Plan
		for _, s := range p.Steps {
			switch s.(type) {
			case plan.ComposeServiceUpStep:
				if err := docker.applyServiceStep(docker, s); err != nil {
					return err
				}
				continue
			case plan.ComposeUpStep:
				running = true
			}
			if err := apply(ctx, plan.Plan{Steps: append(rest.Steps, s)}); err != nil {
				return err
			}
		}
		return nil
	}
	upsAtWindow := -1
	hostApp.fn = func(context.Context, plan.Plan) error { upsAtWindow = len(docker.ups); return nil }
	open := func(lane string) (LaneOpenResult, error) {
		return laneOpenAt(context.Background(), fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: lane}, deps)
	}
	res, err := open("uno")
	if err != nil || upsAtWindow != 0 || !f.serviceRunning("postgres") || res.Container.State == "running" {
		t.Fatalf("al arrancar = %+v, %v, %d", res, err, upsAtWindow)
	}
	// Con el workspace en marcha, otra lane no enciende nada.
	docker.containers[0].Running = false
	if _, err := open("dos"); err != nil || f.serviceRunning("postgres") {
		t.Fatalf("en marcha = %v", err)
	}
	docker.containers[0].Labels[workspace.LabelServiceRoot] = "otra"
	if _, err := open("tres"); !isCode(err, "workspace.foreign_container") {
		t.Fatalf("de otra raíz = %v", err)
	}
}
