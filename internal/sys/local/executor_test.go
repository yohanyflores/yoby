package local

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
	"github.com/yohanyflores/yoby/internal/sys/sshagent"
)

func newInProcessRelayCtx(t *testing.T, id GitRelayIdentity) context.Context {
	t.Helper()
	srvInR, srvInW := io.Pipe()
	srvOutR, srvOutW := io.Pipe()
	srvDone := make(chan error, 1)
	go func() {
		err := ServeGitRelay(context.Background(), srvInR, srvOutW)
		_ = srvOutW.Close()
		_ = srvInR.Close()
		srvDone <- err
	}()
	sess, err := DialGitRelay(context.Background(), srvOutR, srvInW, id, nil, func() error {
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
		t.Fatalf("DialGitRelay en test: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.WithContext(context.Background())
}

func setupIsolatedGit(t *testing.T) {
	t.Helper()
	cfgDir := t.TempDir()
	globalCfg := filepath.Join(cfgDir, "gitconfig")
	content := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(globalCfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", cfgDir)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		prev, had := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		key := k
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(key, prev)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func TestExecutorAppliesStepsInOrder(t *testing.T) {
	setupIsolatedGit(t)
	ctx := context.Background()

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	cloneDst := filepath.Join(root, "cloned")

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Join(repo, "sub")},
		plan.GitInitStep{Dir: repo},
		plan.WriteFileStep{Path: filepath.Join(repo, "yoby.toml"), Content: "format = 1\n"},
		plan.WriteFileStep{Path: filepath.Join(repo, "sub", ".gitkeep"), Content: ""},
		plan.GitCommitStep{
			Dir:     repo,
			Files:   []string{"yoby.toml", "sub/.gitkeep"},
			Message: "chore: inicial",
		},
		plan.GitCloneStep{URL: repo, Dir: cloneDst},
	)

	execLocal := NewExecutor()
	if err := execLocal.Apply(ctx, p); err != nil {
		t.Fatalf("Apply falló: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(cloneDst, "yoby.toml"))
	if err != nil {
		t.Fatalf("ReadFile clonado: %v", err)
	}
	if string(got) != "format = 1\n" {
		t.Errorf("yoby.toml clonado = %q, esperaba %q", string(got), "format = 1\n")
	}

	cmd := exec.Command("git", "rev-list", "--count", "HEAD")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-list: %v (%s)", err, out)
	}
	if strings.TrimSpace(string(out)) != "1" {
		t.Errorf("commits = %q, esperaba 1", strings.TrimSpace(string(out)))
	}
}

func TestExecutorStopsAtFirstErrorAndIdentifiesStep(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	marker := filepath.Join(root, "after-failure.txt")
	missingParentFile := filepath.Join(root, "no-existe", "archivo.toml")

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Join(root, "ok")},
		plan.WriteFileStep{Path: missingParentFile, Content: "x = 1\n"},
		plan.WriteFileStep{Path: marker, Content: "no debería escribirse\n"},
	)

	err := NewExecutor().Apply(ctx, p)
	if err == nil {
		t.Fatal("esperaba error en el segundo paso")
	}

	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("esperaba *StepError, obtuvo %T: %v", err, err)
	}
	if stepErr.Index != 1 {
		t.Errorf("StepError.Index = %d, esperaba 1", stepErr.Index)
	}
	if stepErr.Step.Kind() != plan.KindWriteFile {
		t.Errorf("StepError.Step.Kind() = %q, esperaba %q", stepErr.Step.Kind(), plan.KindWriteFile)
	}
	if !strings.Contains(err.Error(), "paso 2") || !strings.Contains(err.Error(), missingParentFile) {
		t.Errorf("mensaje de error %q debe indicar el paso fallido", err.Error())
	}

	// El paso posterior al fallo no debe haberse ejecutado.
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("el paso posterior al fallo no debió ejecutarse (marker existe: %v)", statErr)
	}
}

func TestExecutorRollbackAndAlwaysOrder(t *testing.T) {
	ctx := context.Background()

	// Usar directorio corto en /tmp para respetar el tope de 107 bytes del socket Unix.
	base, err := os.MkdirTemp("", "yoby-ex-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })

	// Carpeta que ya existía antes: no debe borrarse ni modificarse al fallar.
	existingRoot := filepath.Join(base, "root")
	if err := os.MkdirAll(existingRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	existingMarker := filepath.Join(existingRoot, "keep.txt")
	if err := os.WriteFile(existingMarker, []byte("intacto\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	agentDir := filepath.Join(existingRoot, "user", "ssh-agents", "cli")
	sockPath := filepath.Join(agentDir, "agent-local.sock")
	linkPath := filepath.Join(agentDir, "agent.sock")
	tmpSSHDir := filepath.Join(base, "ssh-tmp")
	tmpSSHFile := filepath.Join(tmpSSHDir, "config")
	wsDir := filepath.Join(existingRoot, "workspaces", "ws-1")

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: existingRoot, Perm: 0o700},
		plan.MkdirStep{Path: agentDir, Perm: 0o700},
		plan.AgentStartStep{SocketPath: sockPath, LifetimeSeconds: 900},
		plan.SymlinkStep{Target: "agent-local.sock", Link: linkPath},
		plan.MkdirStep{Path: tmpSSHDir, Perm: 0o700},
		plan.WriteFileStep{Path: tmpSSHFile, Content: "Host *\n", Perm: 0o600},
		plan.MkdirStep{Path: wsDir, Perm: 0o755},
		// Paso que falla a mitad: clonar una ruta inexistente.
		plan.GitCloneStep{URL: filepath.Join(base, "no-existe.git"), Dir: filepath.Join(wsDir, "repo")},
	)
	p.AddAlways(
		plan.AgentStopStep{SocketPath: sockPath},
		plan.RemoveStep{Path: tmpSSHDir, Recursive: true},
	)

	err = NewExecutor().Apply(ctx, p)
	if err == nil {
		t.Fatal("esperaba error al clonar repositorio inexistente")
	}
	var rbErr *RollbackError
	if errors.As(err, &rbErr) {
		t.Fatalf("no debía fallar el rollback (AlwaysSteps deben correr antes de deshacer): %v", err)
	}

	// El agente debe estar detenido y sin socket.
	if AgentIsAlive(ctx, sockPath) || AgentIsAlive(ctx, linkPath) {
		t.Errorf("el agente debió haberse detenido tras el fallo")
	}
	// Todo lo nuevo debe haberse deshecho (incluido user/ y workspaces/).
	for _, gone := range []string{
		sockPath,
		linkPath,
		agentDir,
		filepath.Join(existingRoot, "user"),
		wsDir,
		filepath.Join(existingRoot, "workspaces"),
		tmpSSHDir,
	} {
		if _, statErr := os.Lstat(gone); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("%s debió eliminarse al deshacer (stat=%v)", gone, statErr)
		}
	}
	// La carpeta preexistente y su contenido siguen intactos.
	data, readErr := os.ReadFile(existingMarker)
	if readErr != nil || string(data) != "intacto\n" {
		t.Errorf("archivo preexistente alterado: data=%q err=%v", string(data), readErr)
	}
}

func TestExecutorReportsRollbackFailureWithCauseAndPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root los permisos de directorio no impiden borrar")
	}
	ctx := context.Background()
	base := t.TempDir()
	lockedDir := filepath.Join(base, "locked")
	if err := os.MkdirAll(lockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o755) })

	createdFile := filepath.Join(lockedDir, "nuevo.txt")
	// Bloqueamos el directorio padre durante la ejecución usando un paso que crea el archivo
	// y un WriteFile en un subdirectorio inexistente después de quitar permiso de escritura.
	// Como no tenemos un paso chmod, lo probamos creando una subcarpeta no vacía ajena al plan
	// dentro de una carpeta nueva, o quitando permisos en el directorio padre de una carpeta creada.
	newDir := filepath.Join(lockedDir, "sub")
	if err := os.WriteFile(createdFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Crear plan que primero crea newDir y luego falla al escribir en un destino imposible;
	// mientras tanto simulamos fallo de rollback con AlwaysStep que falla al quitar algo sin permiso.
	unremovableParent := filepath.Join(base, "sin-escritura")
	unremovableChild := filepath.Join(unremovableParent, "atascado.txt")
	if err := os.MkdirAll(unremovableParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unremovableChild, []byte("no-borrar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unremovableParent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unremovableParent, 0o755) })

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: newDir},
		plan.WriteFileStep{Path: filepath.Join(base, "no-existe", "fallo.txt"), Content: "x"},
	)
	p.AddAlways(
		plan.RemoveStep{Path: unremovableChild},
	)

	err := NewExecutor().Apply(ctx, p)
	if err == nil {
		t.Fatal("esperaba error")
	}
	var rbErr *RollbackError
	if !errors.As(err, &rbErr) {
		t.Fatalf("esperaba *RollbackError, obtuvo %T: %v", err, err)
	}
	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("RollbackError debe envolver *StepError, obtuvo: %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "fallo.txt") || !strings.Contains(msg, unremovableChild) {
		t.Errorf("el error %q debe incluir la causa original y la ruta que no se pudo limpiar", msg)
	}
}

// B2-B2: un ErrRelay en la limpieza de la reversión no se pierde detrás de la
// causa, y errors.As sigue encontrando primero la causa.
func TestRollbackErrorUnwrapsCauseThenFailures(t *testing.T) {
	cause := &StepError{Index: 1, Err: errors.New("git worktree add falló")}
	rb := &RollbackError{
		Cause: cause,
		Failures: []RollbackFailure{
			{Path: "/ws/lanes/x/api", Err: errors.New("sin permiso")},
			{Path: "/ws/lanes/x/shared", Err: fmt.Errorf("deshacer worktree add: %w", git.ErrRelay)},
			{Path: "/ws/lanes/x/nil"},
		},
	}
	var err error = fmt.Errorf("aplicar plan: %w", rb)

	if !errors.Is(err, ErrGitRelay) {
		t.Fatalf("errors.Is(ErrGitRelay) debía ver el fallo de la limpieza: %v", err)
	}
	var stepErr *StepError
	if !errors.As(err, &stepErr) || stepErr != cause {
		t.Fatalf("errors.As debía devolver la causa, obtuvo %v", stepErr)
	}
	if got := rb.Unwrap(); len(got) != 3 || got[0] != cause {
		t.Fatalf("Unwrap debía devolver la causa primero y los 2 fallos con error, obtuvo %v", got)
	}

	sinRelay := &RollbackError{Cause: cause, Failures: []RollbackFailure{{Err: errors.New("sin permiso")}}}
	if errors.Is(sinRelay, ErrGitRelay) {
		t.Fatal("sin ErrRelay en la causa ni en los fallos, errors.Is no debía verlo")
	}
}

func TestNoTerminalProcessHasNoControllingTTY(t *testing.T) {
	// Verifica a través del ejecutor (GitCloneStep sin terminal) que git y sus procesos
	// hijos corren sin terminal de control (Setsid) y con SSH_ASKPASS_REQUIRE=never.
	dir := t.TempDir()
	probe := filepath.Join(dir, "probe.sh")
	marker := filepath.Join(dir, "probe.out")
	script := "#!/bin/sh\n" +
		"echo \"ASKPASS=$SSH_ASKPASS_REQUIRE\" > \"" + marker + "\"\n" +
		"if (exec </dev/tty) 2>/dev/null; then\n" +
		"  echo \"HAS_TTY=1\" >> \"" + marker + "\"\n" +
		"else\n" +
		"  echo \"HAS_TTY=0\" >> \"" + marker + "\"\n" +
		"fi\n" +
		"exit 1\n"
	if err := os.WriteFile(probe, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	execLocal := &Executor{hasTerminal: func() bool { return false }}
	var p plan.Plan
	p.Add(plan.GitCloneStep{
		URL: "ssh://git@127.0.0.1/no-existe.git",
		Dir: filepath.Join(dir, "dst"),
		Env: map[string]string{
			"GIT_SSH_COMMAND": probe,
		},
	})
	_ = execLocal.Apply(context.Background(), p)

	out, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("el script de prueba no se ejecutó: %v", err)
	}
	content := string(out)
	if !strings.Contains(content, "ASKPASS=never") {
		t.Errorf("esperaba SSH_ASKPASS_REQUIRE=never, obtuvo:\n%s", content)
	}
	if !strings.Contains(content, "HAS_TTY=0") {
		t.Errorf("el proceso hijo sin terminal no debería tener /dev/tty, obtuvo:\n%s", content)
	}
}

func TestIsTerminalRejectsDevNull(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()

	if isTerminalFile(devNull) {
		t.Fatal("/dev/null no debe detectarse como terminal (aunque tenga os.ModeCharDevice)")
	}
	if HasInteractiveTerminalFiles(devNull, devNull) {
		t.Fatal("/dev/null no debe contar como terminal interactiva")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()

	if isTerminalFile(r) || isTerminalFile(w) {
		t.Fatal("una tubería no debe detectarse como terminal")
	}
	if HasInteractiveTerminalFiles(r, w) {
		t.Fatal("una tubería no debe contar como terminal interactiva")
	}
}

func TestExecutorCheckpointPreservesPriorStepsAndRunsAlwaysBeforeUndo(t *testing.T) {
	setupIsolatedGit(t)
	ctx := context.Background()
	base := t.TempDir()

	keepDir := filepath.Join(base, "estructura")
	keepFile := filepath.Join(keepDir, "ok.txt")
	afterDir := filepath.Join(base, "clon-parcial")
	afterFile := filepath.Join(afterDir, "tmp.txt")
	gitMetaDir := filepath.Join(afterDir, ".git")

	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: keepDir, Perm: 0o755},
		plan.WriteFileStep{Path: keepFile, Content: "conservar\n", Perm: 0o644},
		plan.CheckpointStep{Label: "estructura"},
		plan.MkdirStep{Path: afterDir, Perm: 0o755},
		plan.WriteFileStep{Path: afterFile, Content: "deshacer\n", Perm: 0o644},
		// GitInitStep crea .git sin registrarlo en undo: si AlwaysSteps no corriera
		// antes de deshacer, os.Remove(afterDir) fallaría con ENOTEMPTY.
		plan.GitInitStep{Dir: afterDir},
		// Paso que falla después del punto de control.
		plan.WriteFileStep{Path: filepath.Join(base, "no-existe", "fallo.txt"), Content: "boom"},
	)
	p.AddAlways(
		plan.RemoveStep{Path: gitMetaDir, Recursive: true},
	)

	err := NewExecutor().Apply(ctx, p)
	if err == nil {
		t.Fatal("esperaba error tras el punto de control")
	}
	var rbErr *RollbackError
	if errors.As(err, &rbErr) {
		t.Fatalf("no debía fallar el rollback (AlwaysSteps corren antes de deshacer): %v", err)
	}

	// Lo anterior al punto de control se conserva intacto.
	data, readErr := os.ReadFile(keepFile)
	if readErr != nil || string(data) != "conservar\n" {
		t.Errorf("lo anterior al punto de control debió conservarse: data=%q err=%v", string(data), readErr)
	}
	// Lo posterior al punto de control se deshizo por completo.
	for _, gone := range []string{gitMetaDir, afterFile, afterDir} {
		if _, statErr := os.Lstat(gone); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("%s debió deshacerse tras el fallo posterior al punto de control (stat=%v)", gone, statErr)
		}
	}
}

func TestExecutorAlwaysFailureAfterSuccessReturnsCleanupError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root los permisos de directorio no impiden borrar")
	}
	base := t.TempDir()
	okFile := filepath.Join(base, "creado.txt")

	lockedParent := filepath.Join(base, "locked")
	lockedChild := filepath.Join(lockedParent, "temp.txt")
	if err := os.MkdirAll(lockedParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockedChild, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedParent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedParent, 0o755) })

	var p plan.Plan
	p.Add(plan.WriteFileStep{Path: okFile, Content: "ok\n"})
	p.AddAlways(plan.RemoveStep{Path: lockedChild})

	err := NewExecutor().Apply(context.Background(), p)
	if err == nil {
		t.Fatal("esperaba error de limpieza tras fallo de AlwaysStep")
	}
	var cleanErr *CleanupError
	if !errors.As(err, &cleanErr) {
		t.Fatalf("esperaba *CleanupError, obtuvo %T: %v", err, err)
	}
	if !strings.Contains(cleanErr.Error(), lockedChild) {
		t.Errorf("CleanupError %q debe indicar la ruta %s", cleanErr.Error(), lockedChild)
	}
	// El paso principal tuvo éxito y NO debe haberse deshecho.
	if _, statErr := os.Stat(okFile); statErr != nil {
		t.Errorf("el archivo creado en Steps no debe deshacerse si solo falló AlwaysSteps: %v", statErr)
	}
}

func TestExecutorGitCommitCompletesIfCancelledMidCommit(t *testing.T) {
	setupIsolatedGit(t)
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	if err := NewExecutor().Apply(context.Background(), plan.Plan{
		Steps: []plan.Step{
			plan.MkdirStep{Path: repo},
			plan.GitInitStep{Dir: repo},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Hook pre-commit que avisa cuando arrancó el commit y tarda 250ms,
	// simulando una señal que llega en mitad del GitCommitStep.
	startedMarker := filepath.Join(base, "hook-started")
	hookPath := filepath.Join(repo, ".git", "hooks", "pre-commit")
	hookScript := "#!/bin/sh\ntouch \"" + startedMarker + "\"\nsleep 0.25\nexit 0\n"
	if err := os.WriteFile(hookPath, []byte(hookScript), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(startedMarker); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	var p plan.Plan
	p.Add(
		plan.WriteFileStep{Path: filepath.Join(repo, "a.toml"), Content: "id = \"a\"\n"},
		plan.GitCommitStep{Dir: repo, Files: []string{"a.toml"}, Message: "feat: agregar a"},
	)

	if err := NewExecutor().Apply(ctx, p); err != nil {
		t.Fatalf("GitCommitStep en curso no debe ser matado por cancelación del contexto: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "index.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("quedó .git/index.lock tras el commit")
	}
	out, err := exec.Command("git", "-C", repo, "rev-list", "--count", "HEAD").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Errorf("esperaba 1 commit tras finalizar GitCommitStep, obtuvo %q (err=%v)", strings.TrimSpace(string(out)), err)
	}
}

// Un RenameStep se deshace si falla el commit que lo sigue: la carpeta vuelve
// con todo lo que tenía, también un enlace. Un destino que ya existe no se
// pisa.
func TestExecutorRenameUndoneWhenCommitFails(t *testing.T) {
	setupIsolatedGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{plan.MkdirStep{Path: repo}, plan.GitInitStep{Dir: repo}}}); err != nil {
		t.Fatal(err)
	}
	from, to := filepath.Join(repo, "projects", "viejo"), filepath.Join(repo, "projects", ".borrado-viejo")
	if err := os.MkdirAll(filepath.Join(from, "mise"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{"project.toml": "id = \"viejo\"\n", "mise/años.toml": "x\n"} {
		if err := os.WriteFile(filepath.Join(from, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("project.toml", filepath.Join(from, "enlace")); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("add", ".")
	git("commit", "-m", "viejo")
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var p plan.Plan
	p.Add(plan.RenameStep{From: from, To: to},
		plan.GitCommitStep{Dir: repo, Files: []string{"projects/viejo/project.toml", "projects/viejo/mise/años.toml", "projects/viejo/enlace"}, Message: "borrar viejo"})
	if err := NewExecutor().Apply(context.Background(), p); err == nil {
		t.Fatal("el commit debía fallar")
	}
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("quedó %s: %v", to, err)
	}
	if target, err := os.Readlink(filepath.Join(from, "enlace")); err != nil || target != "project.toml" {
		t.Errorf("el enlace no volvió: %q, %v", target, err)
	}
	if data, err := os.ReadFile(filepath.Join(from, "mise", "años.toml")); err != nil || string(data) != "x\n" {
		t.Errorf("mise/años.toml = %q, %v", data, err)
	}

	if err := os.Mkdir(to, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{plan.RenameStep{From: from, To: to}}}); err == nil {
		t.Error("no debía mover sobre un destino que existe")
	}
	if _, err := os.Stat(filepath.Join(from, "project.toml")); err != nil {
		t.Errorf("la carpeta debía seguir: %v", err)
	}
}

func TestExecutorAtomicWriteLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local.toml")

	var p plan.Plan
	p.Add(plan.WriteFileStep{
		Path:    path,
		Content: "this_target = \"laptop\"\n",
		Perm:    0o600,
		Atomic:  true,
	})
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply falló: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "local.toml" {
		t.Errorf("entradas inesperadas tras escritura atómica: %v", entries)
	}
}

// fakeDockerCalls instala un `docker` falso como único binario del PATH, que
// anota cada invocación en <dir>/calls (una por línea). `compose` falla si
// FAKE_COMPOSE_FAIL=1; `exec` sale con FAKE_EXEC_EXIT.
func fakeDockerCalls(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
echo "$*" >> "$FAKE_DOCKER_DIR/calls"
if [ "$1" = exec ]; then exit "${FAKE_EXEC_EXIT:-0}"; fi
if [ "$1" = compose ] && [ "$FAKE_COMPOSE_FAIL" = 1 ]; then
  echo "dependency failed to start: container is unhealthy" >&2; exit 1
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_DOCKER_DIR", dir)
	return dir
}

func dockerCalls(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// El paso de foco enfoca la ventana con hyprctl (ADR-0041); si hyprctl no la
// enfoca, el paso falla.
func TestExecutorWindowFocusStep(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "x")
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in *0x2*) echo 'No such window found';; *) echo ok;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "hyprctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var p plan.Plan
	p.Add(plan.WindowFocusStep{Address: "0x1"})
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var q plan.Plan
	q.Add(plan.WindowFocusStep{Address: "0x2"})
	var stepErr *StepError
	if err := NewExecutor().Apply(context.Background(), q); !errors.As(err, &stepErr) {
		t.Fatalf("esperaba *StepError, obtuvo %T: %v", err, err)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	want := "dispatch hl.dsp.focus({ window = \"address:0x1\" })\n" +
		"dispatch hl.dsp.focus({ window = \"address:0x2\" })\ndispatch focuswindow address:0x2\n"
	if got := string(data); got != want {
		t.Fatalf("llamadas a hyprctl:\n%s", got)
	}
}

func TestExecutorComposeUpStep(t *testing.T) {
	dir := fakeDockerCalls(t)
	var p plan.Plan
	p.Add(plan.ComposeUpStep{Project: "yoby-1000-api-fix", File: "/w/.yoby/compose.json", EnvFile: "/w/.yoby/compose.env", ProjectDir: "/w/.yoby", Recreate: true})

	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := []string{
		"compose -p yoby-1000-api-fix -f /w/.yoby/compose.json --env-file /w/.yoby/compose.env --project-directory /w/.yoby up -d --wait --force-recreate",
	}
	if got := dockerCalls(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("llamadas a docker:\n got  %q\n want %q", got, want)
	}
}

func TestExecutorComposeUpFailureHasNoUndo(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_COMPOSE_FAIL", "1")
	var p plan.Plan
	p.Add(plan.ComposeUpStep{Project: "yoby-1000-ws", File: "f", EnvFile: "e", ProjectDir: "d"})

	err := NewExecutor().Apply(context.Background(), p)
	var stepErr *StepError
	if !errors.As(err, &stepErr) || !strings.Contains(err.Error(), "container is unhealthy") {
		t.Fatalf("esperaba *StepError con el error de compose, obtuvo %T: %v", err, err)
	}
	// Después del fallo solo se le pregunta al daemon si responde (docker
	// info); no hay deshacer.
	calls := dockerCalls(t, dir)
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "compose ") || !strings.HasPrefix(calls[1], "info ") {
		t.Errorf("tras fallar compose up solo debe consultarse el daemon; llamadas: %q", calls)
	}
}

func TestExecutorAttachStep(t *testing.T) {
	dir := fakeDockerCalls(t)
	var p plan.Plan
	p.Add(plan.AttachStep{Container: "abc123", User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix"})
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := []string{"exec -it --user yoby -w /workspace/repositories/api abc123 zellij attach --create api-fix"}
	got := dockerCalls(t, dir)
	for i := range got {
		got[i] = attachMark.ReplaceAllString(got[i], "")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("llamadas a docker:\n got  %q\n want %q", got, want)
	}

	t.Setenv("FAKE_EXEC_EXIT", "3")
	err := NewExecutor().Apply(context.Background(), p)
	var attachErr *AttachError
	if !errors.As(err, &attachErr) || attachErr.ExitCode != 3 {
		t.Fatalf("esperaba *AttachError con código 3, obtuvo %T: %v", err, err)
	}
}

// fakeDockerMise instala un `docker` falso para los pasos de mise: anota cada
// invocación en <dir>/calls; `run` escribe .mise/mise.lock en la carpeta que
// se monta en /lock, salvo con FAKE_RUN_FAIL=1; `exec` escribe FAKE_EXEC_OUT
// en su salida de error y sale con FAKE_EXEC_EXIT.
func fakeDockerMise(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
echo "$*" >> "$FAKE_DOCKER_DIR/calls"
if [ "$1" = exec ]; then
  [ -n "$FAKE_EXEC_OUT" ] && printf '%s' "$FAKE_EXEC_OUT" >&2
  exit "${FAKE_EXEC_EXIT:-0}"
fi
if [ "$1" = pull ]; then
  if [ "$FAKE_PULL_FAIL" = 1 ]; then echo "Error response from daemon: dial tcp: lookup ghcr.io: no such host" >&2; exit 1; fi
  exit 0
fi
if [ "$1" = info ]; then exit 0; fi
if [ "$1" = run ]; then
  if [ "$FAKE_RUN_FAIL" = 1 ]; then echo "mise ERROR no se pudo resolver jq" >&2; exit 1; fi
  while [ $# -gt 0 ]; do
    if [ "$1" = -v ]; then src="${2%%:*}"; fi
    shift
  done
  /bin/mkdir -p "$src/.mise" && printf '[[tools.jq]]\nversion = "1.7.1"\n' > "$src/.mise/mise.lock"
  exit 0
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_DOCKER_DIR", dir)
	return dir
}

func TestExecutorMiseLockStep(t *testing.T) {
	dir := fakeDockerMise(t)
	lockDir := filepath.Join(t.TempDir(), "yoby-lock-1")
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: filepath.Join(lockDir, ".mise"), Perm: 0o700},
		plan.WriteFileStep{Path: filepath.Join(lockDir, ".mise", "config.toml"), Content: "[tools]\njq = \"1.7.1\"\n"},
		plan.CheckpointStep{Label: "lock"},
		plan.MiseLockStep{Image: "localhost/yoby/experience:dev", Dir: lockDir, UID: 1000, GID: 1001, Env: map[string]string{"YOBY_PASSWORD": "ficticia"}},
	)
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(lockDir, ".mise", "mise.lock"))
	if err != nil || !strings.Contains(string(data), "[[tools.jq]]") {
		t.Fatalf("se esperaba el mise.lock en la carpeta temporal: %q, %v", data, err)
	}
	want := "run --rm --pull never --entrypoint mise --user 1000:1001 -e HOME=/tmp -e MISE_TRUSTED_CONFIG_PATHS=/lock -e YOBY_PASSWORD=ficticia -v " +
		lockDir + ":/lock -w /lock localhost/yoby/experience:dev lock"
	if got := dockerCalls(t, dir); len(got) != 1 || got[0] != want {
		t.Fatalf("llamadas a docker:\n got  %q\n want %q", got, want)
	}
}

func TestExecutorMiseLockFailureKeepsCheckpointedDir(t *testing.T) {
	fakeDockerMise(t)
	t.Setenv("FAKE_RUN_FAIL", "1")
	lockDir := filepath.Join(t.TempDir(), "yoby-lock-1")
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: lockDir, Perm: 0o700},
		plan.WriteFileStep{Path: filepath.Join(lockDir, "config.toml"), Content: "x"},
		plan.CheckpointStep{Label: "lock"},
		plan.MiseLockStep{Image: "img", Dir: lockDir, UID: 1, GID: 1},
	)
	err := NewExecutor().Apply(context.Background(), p)
	var rbErr *RollbackError
	if errors.As(err, &rbErr) {
		t.Fatalf("con el punto de control no debe haber error de deshacer: %v", err)
	}
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) || !strings.Contains(cmdErr.Output, "no se pudo resolver jq") {
		t.Fatalf("esperaba *CommandError con la salida, obtuvo %T: %v", err, err)
	}
}

func TestExecutorExecStep(t *testing.T) {
	dir := fakeDockerMise(t)
	step := plan.ExecStep{Container: "c0ffee", User: "yoby", WorkDir: "/workspace", Args: []string{"mise", "dot", "apply", "--yes", "--force"}}
	var p plan.Plan
	p.Add(step)
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := dockerCalls(t, dir); len(got) != 1 || got[0] != "exec --user yoby -w /workspace c0ffee mise dot apply --yes --force" {
		t.Fatalf("llamadas a docker: %q", got)
	}

	t.Setenv("FAKE_EXEC_EXIT", "1")
	t.Setenv("FAKE_EXEC_OUT", "mise ERROR source not found: demo.toml\n")
	err := NewExecutor().Apply(context.Background(), p)
	var stepErr *StepError
	var cmdErr *CommandError
	if !errors.As(err, &stepErr) || !errors.As(err, &cmdErr) {
		t.Fatalf("esperaba *StepError con *CommandError, obtuvo %T: %v", err, err)
	}
	if !strings.Contains(cmdErr.Output, "source not found") {
		t.Errorf("la salida del comando debe viajar en el error: %+v", cmdErr)
	}
}

func TestExecutorWriteBytesStep(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "hola")
	data := []byte{0xff, 0xfe, 0x00, 'a', '\n'}

	t.Run("archivo nuevo con su permiso", func(t *testing.T) {
		var p plan.Plan
		p.Add(plan.WriteBytesStep{Path: path, Data: data, Perm: 0o755})
		if err := NewExecutor().Apply(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		assertFile(t, path, data, 0o755)
	})

	t.Run("sobrescribe y fija el permiso pedido", func(t *testing.T) {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		var p plan.Plan
		p.Add(plan.WriteBytesStep{Path: path, Data: []byte("nuevo"), Perm: 0o644})
		if err := NewExecutor().Apply(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		assertFile(t, path, []byte("nuevo"), 0o644)
	})

	t.Run("deshacer repone el contenido y el permiso", func(t *testing.T) {
		var p plan.Plan
		p.Add(
			plan.WriteBytesStep{Path: path, Data: data, Perm: 0o755},
			plan.WriteBytesStep{Path: filepath.Join(root, "otro"), Data: []byte("x"), Perm: 0o644},
			plan.MkdirStep{Path: filepath.Join(path, "no-puede")},
		)
		if err := NewExecutor().Apply(context.Background(), p); err == nil {
			t.Fatal("se esperaba un error")
		}
		assertFile(t, path, []byte("nuevo"), 0o644)
		if _, err := os.Stat(filepath.Join(root, "otro")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el archivo nuevo debía borrarse al deshacer: %v", err)
		}
	})

	t.Run("no escribe sobre una carpeta", func(t *testing.T) {
		sub := filepath.Join(root, "carpeta")
		if err := os.Mkdir(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		var p plan.Plan
		p.Add(plan.WriteBytesStep{Path: sub, Data: data, Perm: 0o644})
		if err := NewExecutor().Apply(context.Background(), p); err == nil {
			t.Fatal("se esperaba un error al escribir sobre una carpeta")
		}
	})
}

// Un archivo borrado vuelve, con su contenido y su permiso, si el plan se
// revierte (por ejemplo, si falla el commit que registra el borrado).
func TestExecutorRemoveStepUndo(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "mise.lock")
	blocker := filepath.Join(root, "archivo")
	for _, f := range []string{path, blocker} {
		if err := os.WriteFile(f, []byte("lock"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	var p plan.Plan
	p.Add(
		plan.RemoveStep{Path: path},
		plan.MkdirStep{Path: filepath.Join(blocker, "no-puede")},
	)
	if err := NewExecutor().Apply(context.Background(), p); err == nil {
		t.Fatal("se esperaba un error")
	}
	assertFile(t, path, []byte("lock"), 0o640)

	// Sin fallo, el archivo queda borrado.
	var ok plan.Plan
	ok.Add(plan.RemoveStep{Path: path})
	if err := NewExecutor().Apply(context.Background(), ok); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("el archivo debía borrarse: %v", err)
	}
}

func assertFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("contenido de %s = %q, se esperaba %q", path, got, data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != perm {
		t.Errorf("permiso de %s = %o, se esperaba %o", path, info.Mode().Perm(), perm)
	}
}

func TestExecutorImagePullStep(t *testing.T) {
	const ref = "ghcr.io/yohanyflores/yoby-experience:main"
	t.Run("descarga", func(t *testing.T) {
		dir := fakeDockerMise(t)
		var p plan.Plan
		p.Add(plan.ImagePullStep{Image: ref})
		if err := NewExecutor().Apply(context.Background(), p); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if got := dockerCalls(t, dir); len(got) != 1 || got[0] != "pull --quiet "+ref {
			t.Fatalf("llamadas a docker: %q", got)
		}
	})
	t.Run("sin red", func(t *testing.T) {
		fakeDockerMise(t)
		t.Setenv("FAKE_PULL_FAIL", "1")
		var p plan.Plan
		p.Add(plan.ImagePullStep{Image: ref})
		err := NewExecutor().Apply(context.Background(), p)
		if !errors.Is(err, ErrDockerPullFailed) || errors.Is(err, ErrDockerUnavailable) {
			t.Fatalf("esperaba ErrDockerPullFailed, obtuvo %v", err)
		}
	})
}

func TestDockerRemovalSteps(t *testing.T) {
	dir := fakeDockerArgs(t)
	var p plan.Plan
	p.Add(plan.ContainerRemoveStep{Container: "container-id"}, plan.ImageRemoveStep{Image: "sha256:image-id"})
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	want := "rm\n--force\n--\ncontainer-id\n--\nimage\nrm\n--no-prune\n--\nsha256:image-id\n--\n"
	got, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil || string(got) != want {
		t.Fatalf("invocaciones = %q, %v, se esperaba %q", got, err, want)
	}
	t.Setenv("FAKE_RUN_EXIT", "1")
	var remove plan.Plan
	remove.Add(plan.ImageRemoveStep{Image: "sha256:image-id"})
	var failure *StepError
	if err := NewExecutor().Apply(context.Background(), remove); !errors.As(err, &failure) || failure.Step.Kind() != plan.KindImageRemove {
		t.Fatalf("fallo de borrado de imagen = %v", err)
	}
}

func TestDockerExperienceObservations(t *testing.T) {
	fakeDockerArgs(t)
	t.Setenv("FAKE_RUN_OUT", `[{"RepoDigests":["repo@sha256:123"],"Config":{"Labels":{"contract":"3"}}}]`)
	image, err := DockerInspectImage(context.Background(), "sha256:123")
	if err != nil || image.Labels["contract"] != "3" || !slices.Equal(image.RepoDigests, []string{"repo@sha256:123"}) {
		t.Fatalf("imagen = %+v, %v", image, err)
	}
	dir := t.TempDir()
	script := `#!/bin/sh
case "$1" in
  ps) printf 'container-id\n' ;;
  inspect) printf '%s' '[{"Id":"container-id","Image":"sha256:123","Config":{"Image":"repo:tag"},"Mounts":[{"Type":"bind","Source":"/root/repositories","Destination":"/workspace/repositories"}]}]' ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	containers, err := DockerFindContainersByLabels(context.Background(), map[string]string{"service": "workspace"})
	if err != nil || len(containers) != 1 {
		t.Fatalf("contenedores = %+v, %v", containers, err)
	}
	wantMounts := []ContainerMount{{Type: "bind", Source: "/root/repositories", Destination: "/workspace/repositories"}}
	if got := containers[0]; got.ImageRef != "repo:tag" || got.ImageID != "sha256:123" || !slices.Equal(got.Mounts, wantMounts) {
		t.Fatalf("contenedor = %+v", got)
	}
}

func TestDockerReadImageFileCleansUp(t *testing.T) {
	const data = "lockfile_version = 5\n"
	for _, mode := range []string{"copia", "fallo", "cancelación"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			file, err := os.Create(filepath.Join(dir, "lock.tar"))
			if err != nil {
				t.Fatal(err)
			}
			writer := tar.NewWriter(file)
			if err := writer.WriteHeader(&tar.Header{Name: "mise.lock", Mode: 0o600, Size: int64(len(data))}); err != nil {
				t.Fatal(err)
			}
			if _, err := writer.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(writer.Close(), file.Close()); err != nil {
				t.Fatal(err)
			}
			script := `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DIR/calls"
case "$1" in
  create) printf 'container-id\n' ;;
  cp)
    case "$FAKE_MODE" in
      copia) exec /bin/cat "$FAKE_DIR/lock.tar" ;;
      fallo) printf 'no existe el archivo\n' >&2; exit 1 ;;
      *) : > "$FAKE_DIR/copying"; exec /bin/sleep 20 ;;
    esac ;;
  rm) : ;;
  *) exit 99 ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			t.Setenv("FAKE_DIR", dir)
			t.Setenv("FAKE_MODE", mode)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if mode == "cancelación" {
				go func() {
					tick := time.NewTicker(time.Millisecond)
					defer tick.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-tick.C:
							if _, err := os.Stat(filepath.Join(dir, "copying")); err == nil {
								cancel()
								return
							}
						}
					}
				}()
			}
			got, err := DockerReadImageFile(ctx, "sha256:abc", "/etc/mise/mise.lock")
			switch mode {
			case "copia":
				if err != nil || string(got) != data {
					t.Fatalf("contenido = %q, %v", got, err)
				}
			case "fallo":
				if err == nil || !strings.Contains(err.Error(), "no existe el archivo") {
					t.Fatalf("fallo de la copia = %v", err)
				}
			case "cancelación":
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("copia cancelada = %v", err)
				}
			}
			calls := dockerCalls(t, dir)
			if len(calls) != 3 {
				t.Fatalf("invocaciones = %v", calls)
			}
			fields := strings.Fields(calls[0])
			if len(fields) != 9 || !strings.HasPrefix(fields[4], "yoby-experience-read-") {
				t.Fatalf("invocación de create = %v", fields)
			}
			name := fields[4]
			want := []string{
				"create --pull never --name " + name + " --label dev.yoby.experience.read=true -- sha256:abc",
				"cp -- " + name + ":/etc/mise/mise.lock -",
				"rm --force --volumes -- " + name,
			}
			if !slices.Equal(calls, want) {
				t.Fatalf("invocaciones = %v, se esperaba %v", calls, want)
			}
		})
	}
}

// fakeDockerArgs instala un `docker` falso que guarda los argumentos de cada
// invocación (uno por línea, y "--" entre invocaciones) en <dir>/args; `run`
// escribe FAKE_RUN_OUT y sale con FAKE_RUN_EXIT.
func fakeDockerArgs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a" >> "$FAKE_DOCKER_DIR/args"; done
echo -- >> "$FAKE_DOCKER_DIR/args"
if [ "$1" = info ]; then exit 0; fi
[ -n "$FAKE_RUN_OUT" ] && printf '%s' "$FAKE_RUN_OUT"
exit "${FAKE_RUN_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_DOCKER_DIR", dir)
	return dir
}

func fakeInvocations(t *testing.T, dir string) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	var cur []string
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "--" {
			out = append(out, cur)
			cur = nil
			continue
		}
		cur = append(cur, line)
	}
	return out
}

// Spec agentes, "Instalación aislada del host": un contenedor efímero, con el
// UID del usuario, el entorno exacto y solo la carpeta de la versión nueva con
// escritura; el Node de los agentes en solo lectura.
func TestExecutorAgentInstallStep(t *testing.T) {
	dir := fakeDockerArgs(t)
	step := plan.AgentInstallStep{
		Image: "img", UID: 1234, GID: 4321,
		Dir: "/r/user/agents/pi/releases/2", MountAt: "/home/yoby/.local/share/yoby/agents/pi/releases/2",
		ReadOnly: []plan.Mount{{Source: "/r/user/agents/runtimes/node/current", Target: "/home/yoby/.local/share/yoby/agents/runtimes/node/current", ReadOnly: true}},
		Env:      map[string]string{"PATH": "/usr/bin:/bin", "HOME": "/h"},
		Script:   "curl -fsSL https://pi.dev/install.sh | sh",
	}
	var p plan.Plan
	p.Add(step)
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got := fakeInvocations(t, dir)
	want := []string{"run", "--rm", "--pull", "never", "--entrypoint", "/bin/bash", "--user", "1234:4321",
		"-e", "HOME=/h", "-e", "PATH=/usr/bin:/bin",
		"-v", "/r/user/agents/pi/releases/2:/home/yoby/.local/share/yoby/agents/pi/releases/2",
		"-v", "/r/user/agents/runtimes/node/current:/home/yoby/.local/share/yoby/agents/runtimes/node/current:ro",
		"-w", "/home/yoby/.local/share/yoby/agents/pi/releases/2", "img", "-c", "set -o pipefail",
		"curl -fsSL https://pi.dev/install.sh | sh"}
	if len(got) != 1 || !slices.Equal(got[0], want) {
		t.Fatalf("argumentos:\n got  %q\n want %q", got, want)
	}

	t.Run("el instalador falla: CommandError con su diagnóstico", func(t *testing.T) {
		fakeDockerArgs(t)
		t.Setenv("FAKE_RUN_OUT", "curl: (6) Could not resolve host: pi.dev\n")
		t.Setenv("FAKE_RUN_EXIT", "6")
		err := NewExecutor().Apply(context.Background(), p)
		var cmdErr *CommandError
		if !errors.As(err, &cmdErr) || !strings.Contains(cmdErr.Output, "Could not resolve host") {
			t.Fatalf("esperaba *CommandError, obtuvo %v", err)
		}
	})
}

func TestExecutorAgentVersionStep(t *testing.T) {
	dir := fakeDockerArgs(t)
	t.Setenv("FAKE_RUN_OUT", "2.1.336 (Claude Code)\n")
	release := t.TempDir()
	out := filepath.Join(release, ".yoby-version-output")
	step := plan.AgentVersionStep{
		Image: "img", UID: 1, GID: 2, Dir: release, MountAt: "/c/releases/1",
		Env:    map[string]string{"HOME": "/tmp"},
		Args:   []string{"/c/releases/1/.local/bin/claude", "--version"},
		Output: out,
	}
	var p plan.Plan
	p.Add(step)
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "2.1.336 (Claude Code)\n" {
		t.Fatalf("salida = %q, %v", data, err)
	}
	want := []string{"run", "--rm", "--pull", "never", "--entrypoint", "/c/releases/1/.local/bin/claude", "--user", "1:2",
		"-e", "HOME=/tmp", "-v", release + ":/c/releases/1:ro", "-w", "/tmp", "img", "--version"}
	if got := fakeInvocations(t, dir); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Fatalf("argumentos:\n got  %q\n want %q", got, want)
	}

	t.Run("si el plan falla después, se borra la salida", func(t *testing.T) {
		fakeDockerArgs(t)
		_ = os.Remove(out)
		var p plan.Plan
		p.Add(step, plan.WriteFileStep{Path: filepath.Join(release, "no", "existe"), Content: "x"})
		if err := NewExecutor().Apply(context.Background(), p); err == nil {
			t.Fatal("esperaba que el plan fallara")
		}
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Error("el deshacer debía borrar la salida")
		}
	})
}

// current cambia de forma atómica, y al deshacer vuelve a la versión anterior.
func TestExecutorSymlinkReplace(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "current")
	apply := func(steps ...plan.Step) error {
		var p plan.Plan
		p.Add(steps...)
		return NewExecutor().Apply(context.Background(), p)
	}
	if err := apply(plan.SymlinkStep{Target: "releases/1", Link: link, Replace: true}); err != nil {
		t.Fatalf("crear: %v", err)
	}
	if err := apply(plan.SymlinkStep{Target: "releases/2", Link: link, Replace: true}); err != nil {
		t.Fatalf("reemplazar: %v", err)
	}
	if got, _ := os.Readlink(link); got != "releases/2" {
		t.Fatalf("current → %q", got)
	}
	err := apply(
		plan.SymlinkStep{Target: "releases/3", Link: link, Replace: true},
		plan.WriteFileStep{Path: filepath.Join(base, "no", "existe"), Content: "x"},
	)
	if err == nil {
		t.Fatal("esperaba que el plan fallara")
	}
	if got, _ := os.Readlink(link); got != "releases/2" {
		t.Fatalf("al deshacer, current debía volver a releases/2: %q", got)
	}
	if entries, _ := os.ReadDir(base); len(entries) != 1 {
		t.Errorf("no deben quedar enlaces temporales: %v", entries)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(link, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := apply(plan.SymlinkStep{Target: "releases/1", Link: link, Replace: true}); err == nil {
		t.Error("un archivo regular en el lugar del enlace no se reemplaza")
	}
}

// Pasos anclados (ADR-0019): todo el recorrido sale de un descriptor de la
// raíz y ningún componente sigue un enlace.
func TestAnchoredSteps(t *testing.T) {
	ctx := context.Background()
	failing := plan.WriteBytesStep{Path: "/proc/version/no-es-carpeta", Data: []byte("x")}
	read := func(t *testing.T, p string) string {
		t.Helper()
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	t.Run("crea carpetas y escribe con el permiso pedido", func(t *testing.T) {
		root := t.TempDir()
		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "ws/mise/imported", Perm: 0o755},
			plan.AnchoredWriteStep{Root: root, Rel: "ws/mise/imported/guard", Data: []byte("g"), Perm: 0o755},
			plan.AnchoredWriteStep{Root: root, Rel: "ws/mise/config.toml", Data: []byte("c"), Perm: 0o644},
		)
		if err := NewExecutor().Apply(ctx, p); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(root, "ws/mise/imported/guard"))
		if err != nil || info.Mode().Perm() != 0o755 || read(t, filepath.Join(root, "ws/mise/config.toml")) != "c" {
			t.Errorf("resultado: %v %v", info, err)
		}
	})

	t.Run("un componente enlazado se rechaza sin tocar su destino", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(outside, "config.toml"), []byte("ajeno"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "ws"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "ws", "mise")); err != nil {
			t.Fatal(err)
		}
		for _, step := range []plan.Step{
			plan.AnchoredMkdirStep{Root: root, Rel: "ws/mise/imported"},
			plan.AnchoredWriteStep{Root: root, Rel: "ws/mise/config.toml", Data: []byte("x")},
			plan.AnchoredRemoveStep{Root: root, Rel: "ws/mise/config.toml"},
		} {
			var p plan.Plan
			p.Add(step)
			if err := NewExecutor().Apply(ctx, p); err == nil {
				t.Errorf("%s debía fallar", step.Describe())
			}
		}
		if read(t, filepath.Join(outside, "config.toml")) != "ajeno" {
			t.Error("el destino del enlace cambió")
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 1 {
			t.Errorf("se escribió fuera de la raíz: %v", entries)
		}
	})

	t.Run("no reemplaza ni borra un enlace en el destino", func(t *testing.T) {
		root := t.TempDir()
		outside := filepath.Join(t.TempDir(), "victima")
		if err := os.WriteFile(outside, []byte("ajeno"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "enlace")); err != nil {
			t.Fatal(err)
		}
		for _, step := range []plan.Step{
			plan.AnchoredWriteStep{Root: root, Rel: "enlace", Data: []byte("x")},
			plan.AnchoredRemoveStep{Root: root, Rel: "enlace"},
		} {
			var p plan.Plan
			p.Add(step)
			if err := NewExecutor().Apply(ctx, p); err == nil {
				t.Errorf("%s debía fallar", step.Describe())
			}
		}
		if target, err := os.Readlink(filepath.Join(root, "enlace")); err != nil || target != outside || read(t, outside) != "ajeno" {
			t.Error("el enlace o su destino cambiaron")
		}
	})

	t.Run("al revertir, repone lo escrito y lo borrado", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "d"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "d", "viejo"), []byte("v"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "d", "copia"), []byte("aprobado"), 0o755); err != nil {
			t.Fatal(err)
		}
		var p plan.Plan
		p.Add(
			plan.AnchoredWriteStep{Root: root, Rel: "d/viejo", Data: []byte("nuevo"), Perm: 0o644},
			plan.AnchoredWriteStep{Root: root, Rel: "d/nuevo", Data: []byte("n"), Perm: 0o644},
			plan.AnchoredRemoveStep{Root: root, Rel: "d/copia"},
			plan.AnchoredRemoveStep{Root: root, Rel: "d/no-existe"},
			failing,
		)
		if err := NewExecutor().Apply(ctx, p); err == nil {
			t.Fatal("el plan debía fallar")
		}
		if info, _ := os.Stat(filepath.Join(root, "d", "viejo")); read(t, filepath.Join(root, "d", "viejo")) != "v" || info.Mode().Perm() != 0o750 {
			t.Error("el archivo reemplazado debía volver con su permiso")
		}
		if _, err := os.Stat(filepath.Join(root, "d", "nuevo")); !os.IsNotExist(err) {
			t.Error("el archivo nuevo debía borrarse")
		}
		if info, _ := os.Stat(filepath.Join(root, "d", "copia")); read(t, filepath.Join(root, "d", "copia")) != "aprobado" || info.Mode().Perm() != 0o755 {
			t.Error("el archivo borrado debía reponerse")
		}
		entries, _ := os.ReadDir(filepath.Join(root, "d"))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".yoby-atomic-") {
				t.Errorf("quedó un temporal: %s", e.Name())
			}
		}
	})

	t.Run("rutas que escapan o sin normalizar", func(t *testing.T) {
		root := t.TempDir()
		for _, rel := range []string{"../x", "/abs", "a/../b", "", "a//b"} {
			var p plan.Plan
			p.Add(plan.AnchoredWriteStep{Root: root, Rel: rel, Data: []byte("x")})
			if err := NewExecutor().Apply(ctx, p); err == nil {
				t.Errorf("%q debía fallar", rel)
			}
		}
	})
}

// Si otro proceso sustituye la carpeta entre el paso y el deshacer, la
// reversión ocurre en la carpeta original y nunca toca la sustituta (tercera
// revisión, hallazgo 2).
func TestAnchoredRollbackKeepsParentIdentity(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("anterior"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "copia"), []byte("aprobado"), 0o755); err != nil {
		t.Fatal(err)
	}
	swapped := false
	anchoredStepHook = func(step plan.Step) {
		if _, ok := step.(plan.AnchoredRemoveStep); !ok || swapped {
			return
		}
		swapped = true
		if err := os.Rename(dir, dir+"-original"); err != nil {
			t.Fatal(err)
		}
		writeFile := func(name, content string) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		writeFile("config.toml", "sustituto")
		writeFile("copia", "sustituta")
	}
	t.Cleanup(func() { anchoredStepHook = nil })

	var p plan.Plan
	p.Add(
		plan.AnchoredWriteStep{Root: root, Rel: "d/config.toml", Data: []byte("nuevo"), Perm: 0o644},
		plan.AnchoredRemoveStep{Root: root, Rel: "d/copia"},
		plan.WriteBytesStep{Path: "/proc/version/no-es-carpeta", Data: []byte("x")},
	)
	if err := NewExecutor().Apply(context.Background(), p); err == nil {
		t.Fatal("el plan debía fallar")
	}
	if !swapped {
		t.Fatal("la sustitución no ocurrió")
	}
	for name, want := range map[string]string{"config.toml": "sustituto", "copia": "sustituta"} {
		if data, _ := os.ReadFile(filepath.Join(dir, name)); string(data) != want {
			t.Errorf("la carpeta sustituta cambió: %s = %q", name, data)
		}
	}
	for name, want := range map[string]string{"config.toml": "anterior", "copia": "aprobado"} {
		if data, _ := os.ReadFile(filepath.Join(dir+"-original", name)); string(data) != want {
			t.Errorf("la carpeta original debía revertirse: %s = %q", name, data)
		}
	}
}

// Si el archivo escrito cambió antes de deshacer, la reversión no lo pisa.
func TestAnchoredRollbackSkipsChangedEntry(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	anchoredStepHook = func(step plan.Step) {
		if err := os.WriteFile(filepath.Join(root, "d", "f.tmp"), []byte("ajeno"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(root, "d", "f.tmp"), filepath.Join(root, "d", "f")); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { anchoredStepHook = nil })
	var p plan.Plan
	p.Add(
		plan.AnchoredWriteStep{Root: root, Rel: "d/f", Data: []byte("nuevo")},
		plan.WriteBytesStep{Path: "/proc/version/no-es-carpeta", Data: []byte("x")},
	)
	err := NewExecutor().Apply(context.Background(), p)
	var rb *RollbackError
	if !errors.As(err, &rb) || !strings.Contains(rb.Error(), "cambió después de escribirlo") {
		t.Fatalf("err = %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "d", "f")); string(data) != "ajeno" {
		t.Errorf("la reversión no debe pisar lo ajeno: %q", data)
	}
}

// Varios pasos sobre el mismo archivo se revierten en cadena hasta el estado
// original (cuarta revisión, hallazgo 1).
func TestAnchoredRollbackSameFileTwice(t *testing.T) {
	failing := plan.WriteBytesStep{Path: "/proc/version/no-es-carpeta", Data: []byte("x")}
	cases := map[string][]plan.Step{
		"escribir, escribir": {
			plan.AnchoredWriteStep{Root: "", Rel: "d/f", Data: []byte("uno"), Perm: 0o644},
			plan.AnchoredWriteStep{Root: "", Rel: "d/f", Data: []byte("dos"), Perm: 0o600},
		},
		"escribir, borrar": {
			plan.AnchoredWriteStep{Root: "", Rel: "d/f", Data: []byte("uno"), Perm: 0o644},
			plan.AnchoredRemoveStep{Root: "", Rel: "d/f"},
		},
		"borrar, escribir": {
			plan.AnchoredRemoveStep{Root: "", Rel: "d/f"},
			plan.AnchoredWriteStep{Root: "", Rel: "d/f", Data: []byte("uno"), Perm: 0o644},
		},
	}
	for name, steps := range cases {
		for _, existed := range []bool{true, false} {
			if !existed && name == "borrar, escribir" {
				continue
			}
			t.Run(fmt.Sprintf("%s (existía: %v)", name, existed), func(t *testing.T) {
				root := t.TempDir()
				f := filepath.Join(root, "d", "f")
				if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
					t.Fatal(err)
				}
				if existed {
					if err := os.WriteFile(f, []byte("original"), 0o640); err != nil {
						t.Fatal(err)
					}
				}
				var p plan.Plan
				for _, s := range steps {
					switch st := s.(type) {
					case plan.AnchoredWriteStep:
						st.Root = root
						p.Add(st)
					case plan.AnchoredRemoveStep:
						st.Root = root
						p.Add(st)
					}
				}
				p.Add(failing)
				err := NewExecutor().Apply(context.Background(), p)
				var rb *RollbackError
				if err == nil || errors.As(err, &rb) {
					t.Fatalf("el plan debía fallar y revertirse sin errores: %v", err)
				}
				data, statErr := os.ReadFile(f)
				if existed {
					info, _ := os.Stat(f)
					if statErr != nil || string(data) != "original" || info.Mode().Perm() != 0o640 {
						t.Errorf("debía quedar el original: %q, %v", data, statErr)
					}
				} else if !os.IsNotExist(statErr) {
					t.Errorf("no debía quedar el archivo: %q", data)
				}
			})
		}
	}
}

// Muchos pasos en la misma carpeta comparten un descriptor (cuarta revisión,
// hallazgo 2).
func TestAnchoredStepsShareDirDescriptor(t *testing.T) {
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &old); err != nil {
		t.Fatal(err)
	}
	limited := old
	limited.Cur = 64
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limited); err != nil {
		t.Skipf("no se pudo bajar el límite de descriptores: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &old) })
	root := t.TempDir()
	var p plan.Plan
	p.Add(plan.AnchoredMkdirStep{Root: root, Rel: "ws/mise/imported"})
	for i := 0; i < 200; i++ {
		p.Add(plan.AnchoredWriteStep{Root: root, Rel: fmt.Sprintf("ws/mise/imported/a-%03d", i), Data: []byte("x")})
		p.Add(plan.AnchoredRemoveStep{Root: root, Rel: fmt.Sprintf("ws/mise/imported/a-%03d", i)})
	}
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("200 escrituras en una carpeta con 64 descriptores: %v", err)
	}
}

// statAnchored comprueba tipo e inodo también en el descriptor que lee.
func TestStatAnchoredDetectsSwapBeforeRead(t *testing.T) {
	root := t.TempDir()
	f := filepath.Join(root, "f")
	if err := os.WriteFile(f, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	statAnchoredHook = func(name string) {
		if err := os.WriteFile(f+".nuevo", []byte("otro"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(f+".nuevo", f); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { statAnchoredHook = nil })
	var p plan.Plan
	p.Add(plan.AnchoredWriteStep{Root: root, Rel: "f", Data: []byte("x")})
	if err := NewExecutor().Apply(context.Background(), p); err == nil || !strings.Contains(err.Error(), "cambió mientras se leía") {
		t.Errorf("err = %v", err)
	}
}

// requireHostGitRelativeWorktrees salta el test si el Git del entorno, que
// hace de relevo en el proceso, no admite worktrees relativos (>= 2.48).
func requireHostGitRelativeWorktrees(t *testing.T) {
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

func TestExecutorGitWorktreeAddUndoAndRemove(t *testing.T) {
	requireHostGitRelativeWorktrees(t)
	ctx := newInProcessRelayCtx(t, GitRelayIdentity{UserName: "Tester", UserEmail: "t@example.test"})

	initRepo := func(t *testing.T, dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		run := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=t@example.test",
				"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=t@example.test",
			)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		run("init", "-b", "main")
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-m", "init")
		return run("rev-parse", "HEAD")
	}

	t.Run("creación fallida revierte worktree nuevo y borra rama nueva", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1 := initRepo(t, repo)
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "fix", "api")

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/fix", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo, WorktreeDir: wt1, Branch: "lane/fix", CreateBranch: true, StartCommit: c1},
			// Segundo paso falla a propósito (repo inexistente).
			plan.GitWorktreeAddStep{RepoDir: filepath.Join(root, "no-existe"), WorktreeDir: filepath.Join(root, "x"), Branch: "lane/fix", CreateBranch: true, StartCommit: c1},
		)
		err := NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || errors.As(err, &rb) {
			t.Fatalf("debía fallar y revertirse limpio: %v", err)
		}
		if _, statErr := os.Stat(wt1); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("el worktree nuevo debió revertirse: %v", statErr)
		}
		if _, exists, err := GitLookupRef(ctx, repo, "refs/heads/lane/fix"); err != nil || exists {
			t.Errorf("la rama nueva debió borrarse: exists=%v err=%v", exists, err)
		}
		if entries, err := os.ReadDir(filepath.Dir(wt1)); err == nil {
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".yoby-undo-") {
					t.Errorf("quedó carpeta temporal de cuarentena sin limpiar: %s", e.Name())
				}
			}
		}
	})

	t.Run("reapertura fallida revierte checkout nuevo pero conserva la rama", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1 := initRepo(t, repo)
		// Crear rama conservada previamente.
		if out, err := exec.Command("git", "-C", repo, "branch", "lane/saved", c1).CombinedOutput(); err != nil {
			t.Fatalf("git branch: %v\n%s", err, out)
		}
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "saved", "api")

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/saved", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo, WorktreeDir: wt1, Branch: "lane/saved", CreateBranch: false},
			plan.GitWorktreeAddStep{RepoDir: filepath.Join(root, "no-existe"), WorktreeDir: filepath.Join(root, "x"), Branch: "lane/saved", CreateBranch: false},
		)
		err := NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || errors.As(err, &rb) {
			t.Fatalf("debía fallar y revertirse limpio: %v", err)
		}
		if _, statErr := os.Stat(wt1); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("el checkout reabierto debió revertirse: %v", statErr)
		}
		if oid, exists, err := GitLookupRef(ctx, repo, "refs/heads/lane/saved"); err != nil || !exists || oid != c1 {
			t.Errorf("la rama conservada debe seguir en %s: exists=%v oid=%q err=%v", c1, exists, oid, err)
		}
	})

	t.Run("hook post-checkout del repositorio no se ejecuta en el target (Codex A3)", func(t *testing.T) {
		root := t.TempDir()
		repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		repo2 := filepath.Join(root, "workspaces", "ws", "repositories", "shared")
		c1 := initRepo(t, repo1)
		c2 := initRepo(t, repo2)
		marker := filepath.Join(t.TempDir(), "hook-ran")
		hookPath := filepath.Join(repo2, ".git", "hooks", "post-checkout")
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho RAN > '"+marker+"'\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "nohook", "api")
		wt2 := filepath.Join(root, "workspaces", "ws", "lanes", "nohook", "shared")
		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/nohook", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/nohook", CreateBranch: true, StartCommit: c1},
			plan.GitWorktreeAddStep{RepoDir: repo2, WorktreeDir: wt2, Branch: "lane/nohook", CreateBranch: true, StartCommit: c2},
		)
		if err := NewExecutor().Apply(ctx, p); err != nil {
			t.Fatalf("Apply debía ignorar post-checkout del repo y triunfar: %v", err)
		}
		if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("post-checkout se ejecutó en el host: %v", statErr)
		}
	})

	t.Run("carrera concurrente al alta conserva rama, worktree o archivo ajeno e informa lo pendiente (R4/A1/A2)", func(t *testing.T) {
		for _, mode := range []string{"solo-rama", "rama-y-worktree", "archivo-ajeno"} {
			t.Run(mode, func(t *testing.T) {
				root := t.TempDir()
				repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
				repo2 := filepath.Join(root, "workspaces", "ws", "repositories", "shared")
				c1 := initRepo(t, repo1)
				c2 := initRepo(t, repo2)

				realGit, err := exec.LookPath("git")
				if err != nil {
					t.Fatal(err)
				}
				raceBin := t.TempDir()
				trigger := filepath.Join(raceBin, "race.once")
				if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "race", "api")
				wt2 := filepath.Join(root, "workspaces", "ws", "lanes", "race", "shared")

				var concurrentCmd string
				switch mode {
				case "solo-rama":
					concurrentCmd = fmt.Sprintf("%q branch lane/race %q", realGit, c2)
				case "rama-y-worktree":
					concurrentCmd = fmt.Sprintf("%q worktree add --relative-paths -b lane/race -- %q %q", realGit, wt2, c2)
				case "archivo-ajeno":
					concurrentCmd = fmt.Sprintf("printf 'datos ajenos\\n' > %q", wt2)
				}

				shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" worktree add "*)
      rm -f %q
      %s
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(repo2), trigger, concurrentCmd, realGit)
				if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

				var p plan.Plan
				p.Add(
					plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/race", Perm: 0o755},
					plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/race", CreateBranch: true, StartCommit: c1},
					plan.GitWorktreeAddStep{RepoDir: repo2, WorktreeDir: wt2, Branch: "lane/race", CreateBranch: true, StartCommit: c2},
				)
				err = NewExecutor().Apply(ctx, p)
				var rb *RollbackError
				if err == nil || !errors.As(err, &rb) {
					t.Fatalf("esperaba error con RollbackError informando el estado conservado: %v", err)
				}
				if _, statErr := os.Stat(trigger); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("el shim no inyectó el escenario concurrente")
				}
				// api sí fue creado por esta ejecución -> worktree y rama revertidos.
				if _, statErr := os.Stat(wt1); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("el worktree nuevo de api debía revertirse: %v", statErr)
				}
				if _, ex1, _ := GitLookupRef(ctx, repo1, "refs/heads/lane/race"); ex1 {
					t.Errorf("la rama nueva de api debía borrarse")
				}
				// Lo creado por el otro proceso en shared DEBE conservarse intacto.
				switch mode {
				case "solo-rama":
					if oid2, ex2, err := GitLookupRef(ctx, repo2, "refs/heads/lane/race"); err != nil || !ex2 || oid2 != c2 {
						t.Fatalf("la rama ajena debía conservarse en %s: exists=%v oid=%q err=%v", c2, ex2, oid2, err)
					}
					if !strings.Contains(err.Error(), "branch -D lane/race") {
						t.Errorf("el error debía sugerir el comando de recuperación: %v", err)
					}
				case "rama-y-worktree":
					if oid2, ex2, err := GitLookupRef(ctx, repo2, "refs/heads/lane/race"); err != nil || !ex2 || oid2 != c2 {
						t.Fatalf("la rama ajena debía conservarse en %s: exists=%v oid=%q err=%v", c2, ex2, oid2, err)
					}
					if info, statErr := os.Stat(wt2); statErr != nil || !info.IsDir() {
						t.Fatalf("el worktree ajeno debía conservarse en %s: %v", wt2, statErr)
					}
				case "archivo-ajeno":
					data, readErr := os.ReadFile(wt2)
					if readErr != nil || string(data) != "datos ajenos\n" {
						t.Fatalf("el archivo ajeno debía conservarse intacto en %s: data=%q err=%v", wt2, string(data), readErr)
					}
				}
			})
		}
	})

	t.Run("reemplazo ajeno de un paso anterior exitoso en misma ruta/rama/OID se conserva e informa (Alta Codex/Pi)", func(t *testing.T) {
		root := t.TempDir()
		repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		repo2 := filepath.Join(root, "workspaces", "ws", "repositories", "shared")
		c1 := initRepo(t, repo1)
		c2 := initRepo(t, repo2)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		raceBin := t.TempDir()
		trigger := filepath.Join(raceBin, "replace-step1.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "replaced", "api")
		wt2 := filepath.Join(root, "workspaces", "ws", "lanes", "replaced", "shared")

		// Al intentar `git worktree add` en repo2 (paso 2), otro proceso retira el
		// worktree y la rama de api (paso 1), los recrea en la misma ruta/rama/OID
		// y hace fallar el paso 2 antes de tocar repo2.
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" worktree add "*)
      rm -f %q
      %q -C %q worktree remove -- %q || exit 91
      %q -C %q branch -D lane/replaced || exit 92
      %q -C %q worktree add --relative-paths -b lane/replaced -- %q %q || exit 93
      echo "fallo simulado en paso 2" >&2
      exit 1
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(repo2), trigger, realGit, repo1, wt1, realGit, repo1, realGit, repo1, wt1, c1, realGit)
		if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/replaced", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/replaced", CreateBranch: true, StartCommit: c1},
			plan.GitWorktreeAddStep{RepoDir: repo2, WorktreeDir: wt2, Branch: "lane/replaced", CreateBranch: true, StartCommit: c2},
		)
		err = NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || !errors.As(err, &rb) {
			t.Fatalf("esperaba error con RollbackError informando el reemplazo de api: %v", err)
		}
		if _, statErr := os.Stat(trigger); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("el shim no reemplazó el worktree del paso 1")
		}
		if info, statErr := os.Stat(wt1); statErr != nil || !info.IsDir() {
			t.Fatalf("el worktree reemplazado por otro proceso en %s debía conservarse: %v", wt1, statErr)
		}
		if oid1, ex1, err := GitLookupRef(ctx, repo1, "refs/heads/lane/replaced"); err != nil || !ex1 || oid1 != c1 {
			t.Fatalf("la rama reemplazada por otro proceso debía conservarse en %s: exists=%v oid=%q err=%v", c1, ex1, oid1, err)
		}
	})

	t.Run("reemplazo durante la ventana TOCTOU del rollback (tras git worktree list) se conserva intacto (H1)", func(t *testing.T) {
		root := t.TempDir()
		repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1 := initRepo(t, repo1)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		raceBin := t.TempDir()
		trigger := filepath.Join(raceBin, "toctou.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "h1", "api")

		// Cuando undoGitWorktreeAdd consulta `worktree list` (después de pasar el
		// primer matchesInode), el shim devuelve la salida original pero reemplaza
		// wt1 por un checkout nuevo con un archivo draft.txt justo antes del rename
		// de cuarentena. La verificación post-cuarentena debe restaurarlo intacto.
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" worktree list "*)
      rm -f %q
      tmp_out=$(mktemp)
      %q "$@" > "$tmp_out"
      rc=$?
      %q -C %q worktree remove -- %q >/dev/null 2>&1 || exit 91
      %q -C %q branch -D lane/h1 >/dev/null 2>&1 || exit 92
      %q -C %q worktree add --relative-paths -b lane/h1 -- %q %q >/dev/null 2>&1 || exit 93
      printf 'borrador importante\n' > %q
      cat "$tmp_out"
      rm -f "$tmp_out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(repo1), trigger, realGit, realGit, repo1, wt1, realGit, repo1, realGit, repo1, wt1, c1, filepath.Join(wt1, "draft.txt"), realGit)
		if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/h1", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/h1", CreateBranch: true, StartCommit: c1},
			plan.GitWorktreeAddStep{RepoDir: filepath.Join(root, "no-existe"), WorktreeDir: filepath.Join(root, "x"), Branch: "lane/h1", CreateBranch: true, StartCommit: c1},
		)
		err = NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || !errors.As(err, &rb) {
			t.Fatalf("esperaba error con RollbackError tras el reemplazo TOCTOU: %v", err)
		}
		if _, statErr := os.Stat(trigger); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("el shim no ejecutó la carrera TOCTOU")
		}
		gotDraft, readErr := os.ReadFile(filepath.Join(wt1, "draft.txt"))
		if readErr != nil || string(gotDraft) != "borrador importante\n" {
			t.Fatalf("el checkout reemplazado y draft.txt debían conservarse restaurados en %s: data=%q err=%v", wt1, string(gotDraft), readErr)
		}
		if oid1, ex1, err := GitLookupRef(ctx, repo1, "refs/heads/lane/h1"); err != nil || !ex1 || oid1 != c1 {
			t.Fatalf("la rama reemplazada debía conservarse en %s: exists=%v oid=%q err=%v", c1, ex1, oid1, err)
		}
		for _, dir := range []string{filepath.Dir(wt1), filepath.Join(repo1, ".git", "worktrees")} {
			entries, readDirErr := os.ReadDir(dir)
			if readDirErr != nil {
				continue
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".yoby-undo-") {
					t.Errorf("quedó carpeta temporal %s en %s", e.Name(), dir)
				}
			}
		}
	})

	t.Run("borrador escrito por proceso con cwd abierto tras comprobar estado limpio se conserva íntegro (R6 H1)", func(t *testing.T) {
		root := t.TempDir()
		repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		repo2 := filepath.Join(root, "workspaces", "ws", "repositories", "shared")
		c1 := initRepo(t, repo1)
		c2 := initRepo(t, repo2)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		raceBin := t.TempDir()
		startHolder := filepath.Join(raceBin, "start-holder.once")
		writeNow := filepath.Join(raceBin, "write-now")
		wroteDraft := filepath.Join(raceBin, "wrote-draft")
		if err := os.WriteFile(startHolder, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "r6-draft", "api")
		wt2 := filepath.Join(root, "workspaces", "ws", "lanes", "r6-draft", "shared")

		// Al iniciar el paso 2, un subproceso entra en wt1 (fijando su cwd al inodo
		// de wt1 ANTES del rename de cuarentena) y espera write-now; cuando el
		// rollback ejecuta `rev-parse` (después de pasar `git status` limpio), el
		// subproceso escribe `draft.txt` en su cwd (que ya es qWT).
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" worktree add "*)
      rm -f %q
      (
        cd %q || exit 1
        i=0
        while [ ! -f %q ] && [ "$i" -lt 200 ]; do
          sleep 0.01
          i=$((i + 1))
        done
        if [ -f %q ]; then
          printf 'borrador tardio\n' > draft.txt
          : > %q
        fi
      ) >/dev/null 2>&1 &
      sleep 0.05
      echo "fallo simulado en paso 2" >&2
      exit 1
      ;;
  esac
fi
case " $* " in
  *" rev-parse --verify --end-of-options HEAD^{commit} "*)
    if [ ! -f %q ] && [ ! -f %q ]; then
      : > %q
      i=0
      while [ ! -f %q ] && [ "$i" -lt 200 ]; do
        sleep 0.01
        i=$((i + 1))
      done
    fi
    ;;
esac
exec %q "$@"
`, startHolder, canonicalPath(repo2), startHolder, wt1, writeNow, writeNow, wroteDraft, writeNow, wroteDraft, writeNow, wroteDraft, realGit)
		if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/r6-draft", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/r6-draft", CreateBranch: true, StartCommit: c1},
			plan.GitWorktreeAddStep{RepoDir: repo2, WorktreeDir: wt2, Branch: "lane/r6-draft", CreateBranch: true, StartCommit: c2},
		)
		err = NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || !errors.As(err, &rb) {
			t.Fatalf("esperaba RollbackError al detectar borrador concurrente: %v", err)
		}
		if _, statErr := os.Stat(wroteDraft); statErr != nil {
			t.Fatalf("el subproceso concurrente no escribió draft.txt: %v", statErr)
		}
		gotDraft, readErr := os.ReadFile(filepath.Join(wt1, "draft.txt"))
		if readErr != nil || string(gotDraft) != "borrador tardio\n" {
			t.Fatalf("draft.txt debía conservarse en %s: data=%q err=%v", wt1, string(gotDraft), readErr)
		}
		gotTracked, readErr := os.ReadFile(filepath.Join(wt1, "f.txt"))
		if readErr != nil || string(gotTracked) != "1\n" {
			t.Fatalf("el archivo rastreado f.txt debía restaurarse en %s: data=%q err=%v", wt1, string(gotTracked), readErr)
		}
		if _, statErr := os.Stat(filepath.Join(wt1, ".git")); statErr != nil {
			t.Fatalf("el puntero .git debía restaurarse en %s: %v", wt1, statErr)
		}
		if oid1, ex1, err := GitLookupRef(ctx, repo1, "refs/heads/lane/r6-draft"); err != nil || !ex1 || oid1 != c1 {
			t.Fatalf("la rama debía conservarse en %s: exists=%v oid=%q err=%v", c1, ex1, oid1, err)
		}
		// El bloqueo temporal del registro administrativo debe haberse limpiado.
		wts, err := GitListWorktrees(ctx, repo1)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wts {
			if canonicalPath(w.Path) == canonicalPath(wt1) && w.Locked {
				t.Errorf("el worktree restaurado no debía quedar bloqueado tras abortar el rollback: %+v", w)
			}
		}
		for _, dir := range []string{filepath.Dir(wt1), filepath.Join(repo1, ".git", "worktrees")} {
			entries, readDirErr := os.ReadDir(dir)
			if readDirErr != nil {
				continue
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".yoby-undo-") {
					t.Errorf("quedó carpeta temporal %s en %s", e.Name(), dir)
				}
			}
		}
	})

	t.Run("rama no puede ser tomada durante el rollback ni borrada si otro worktree ya la usa (R6 H1/2)", func(t *testing.T) {
		t.Run("registro bloqueado impide que otro proceso tome la rama antes de update-ref", func(t *testing.T) {
			root := t.TempDir()
			repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
			c1 := initRepo(t, repo1)

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			raceBin := t.TempDir()
			manualWT := filepath.Join(root, "manual-steal")
			attemptLog := filepath.Join(raceBin, "steal-rc")
			wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "r6-lock", "api")

			// Justo antes de `update-ref -d`, otro proceso intenta `worktree prune` y
			// `worktree add` sobre la rama; ambos deben ser rechazados por el registro
			// bloqueado que aún retiene la rama.
			shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" update-ref -d refs/heads/lane/r6-lock "*)
    if [ ! -f %q ]; then
      %q -C %q worktree prune >/dev/null 2>&1
      %q -C %q worktree add %q lane/r6-lock >/dev/null 2>&1
      echo "$?" > %q
    fi
    ;;
esac
exec %q "$@"
`, attemptLog, realGit, repo1, realGit, repo1, manualWT, attemptLog, realGit)
			if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(
				plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/r6-lock", Perm: 0o755},
				plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/r6-lock", CreateBranch: true, StartCommit: c1},
				plan.GitWorktreeAddStep{RepoDir: filepath.Join(root, "no-existe"), WorktreeDir: filepath.Join(root, "x"), Branch: "lane/r6-lock", CreateBranch: true, StartCommit: c1},
			)
			err = NewExecutor().Apply(ctx, p)
			var rb *RollbackError
			if err == nil || errors.As(err, &rb) {
				t.Fatalf("el rollback limpio no debía devolver RollbackError: %v", err)
			}
			rcRaw, readErr := os.ReadFile(attemptLog)
			if readErr != nil || strings.TrimSpace(string(rcRaw)) == "0" {
				t.Fatalf("el worktree add concurrente debía fallar mientras el registro bloqueado retenía la rama: rc=%q err=%v", strings.TrimSpace(string(rcRaw)), readErr)
			}
			if _, statErr := os.Stat(manualWT); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("no debía haberse creado el worktree manual %s", manualWT)
			}
			if _, ex, _ := GitLookupRef(ctx, repo1, "refs/heads/lane/r6-lock"); ex {
				t.Errorf("la rama nueva sin otros usuarios debía haberse borrado")
			}
		})

		t.Run("si otro worktree forzado ya usa la rama, el rollback conserva la rama e informa RollbackError", func(t *testing.T) {
			root := t.TempDir()
			repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
			c1 := initRepo(t, repo1)

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			raceBin := t.TempDir()
			trigger := filepath.Join(raceBin, "force-wt.once")
			if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			manualWT := filepath.Join(root, "manual-forced")
			wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "r6-forced", "api")

			shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" rev-parse --verify --end-of-options HEAD^{commit} "*)
    if [ -f %q ]; then
      rm -f %q
      %q -C %q worktree add --force %q lane/r6-forced >/dev/null 2>&1 || exit 94
      printf 'nota manual\n' > %q
    fi
    ;;
esac
exec %q "$@"
`, trigger, trigger, realGit, repo1, manualWT, filepath.Join(manualWT, "draft.txt"), realGit)
			if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(
				plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/r6-forced", Perm: 0o755},
				plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/r6-forced", CreateBranch: true, StartCommit: c1},
				plan.GitWorktreeAddStep{RepoDir: filepath.Join(root, "no-existe"), WorktreeDir: filepath.Join(root, "x"), Branch: "lane/r6-forced", CreateBranch: true, StartCommit: c1},
			)
			err = NewExecutor().Apply(ctx, p)
			var rb *RollbackError
			if err == nil || !errors.As(err, &rb) {
				t.Fatalf("esperaba RollbackError al conservar la rama en uso por otro worktree: %v", err)
			}
			if oid, ex, err := GitLookupRef(ctx, repo1, "refs/heads/lane/r6-forced"); err != nil || !ex || oid != c1 {
				t.Fatalf("la rama usada por el otro worktree debía conservarse en %s: exists=%v oid=%q err=%v", c1, ex, oid, err)
			}
			if got, readErr := os.ReadFile(filepath.Join(manualWT, "draft.txt")); readErr != nil || string(got) != "nota manual\n" {
				t.Fatalf("el worktree manual y su borrador debían seguir intactos: %q, %v", string(got), readErr)
			}
		})

		t.Run("si otro worktree forzado toma la rama justo antes de update-ref -d, la rama se restaura y se informa RollbackError (R7-2)", func(t *testing.T) {
			root := t.TempDir()
			repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
			c1 := initRepo(t, repo1)

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			raceBin := t.TempDir()
			trigger := filepath.Join(raceBin, "late-force.once")
			if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			manualWT := filepath.Join(root, "manual-late-forced")
			wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "r7-late", "api")

			shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" update-ref -d refs/heads/lane/r7-late "*)
    if [ -f %q ]; then
      rm -f %q
      %q -C %q worktree add --force %q lane/r7-late >/dev/null 2>&1 || exit 95
      printf 'borrador tardio\n' > %q
    fi
    ;;
esac
exec %q "$@"
`, trigger, trigger, realGit, repo1, manualWT, filepath.Join(manualWT, "draft.txt"), realGit)
			if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(
				plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/r7-late", Perm: 0o755},
				plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/r7-late", CreateBranch: true, StartCommit: c1},
				plan.GitWorktreeAddStep{RepoDir: filepath.Join(root, "no-existe"), WorktreeDir: filepath.Join(root, "x"), Branch: "lane/r7-late", CreateBranch: true, StartCommit: c1},
			)
			err = NewExecutor().Apply(ctx, p)
			var rb *RollbackError
			if err == nil || !errors.As(err, &rb) {
				t.Fatalf("esperaba RollbackError al restaurar la rama tomada por worktree forzado: %v", err)
			}
			if oid, ex, err := GitLookupRef(ctx, repo1, "refs/heads/lane/r7-late"); err != nil || !ex || oid != c1 {
				t.Fatalf("la rama debía quedar restaurada en %s: exists=%v oid=%q err=%v", c1, ex, oid, err)
			}
			wts, err := GitListWorktrees(ctx, repo1)
			if err != nil {
				t.Fatal(err)
			}
			foundManual := false
			for _, w := range wts {
				if canonicalPath(w.Path) == canonicalPath(manualWT) {
					foundManual = true
					if w.HEAD != c1 || w.Branch != "refs/heads/lane/r7-late" {
						t.Fatalf("el worktree manual quedó con ref dañada: %+v", w)
					}
				}
			}
			if !foundManual {
				t.Fatalf("no apareció el worktree manual en worktree list: %+v", wts)
			}
		})
	})

	t.Run("archivo borrador que reemplaza un gitlink o directorio esperado no se borra con rmdir (R7-1)", func(t *testing.T) {
		root := t.TempDir()
		repo1 := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		repo2 := filepath.Join(root, "workspaces", "ws", "repositories", "shared")
		c1 := initRepo(t, repo1)
		c2 := initRepo(t, repo2)

		// Registrar un gitlink `vendor` en repo1 para que Git cree un directorio vacío `vendor` en el worktree.
		runInRepo := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir = repo1
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=Tester", "GIT_AUTHOR_EMAIL=t@example.test",
				"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=t@example.test",
			)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		runInRepo("update-index", "--add", "--cacheinfo", "160000,"+c1+",vendor")
		runInRepo("commit", "-m", "add gitlink vendor")
		c1 = runInRepo("rev-parse", "HEAD")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		raceBin := t.TempDir()
		startHolder := filepath.Join(raceBin, "start-vendor.once")
		writeNow := filepath.Join(raceBin, "swap-vendor-now")
		swapped := filepath.Join(raceBin, "swapped-vendor")
		if err := os.WriteFile(startHolder, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "r7-vendor", "api")
		wt2 := filepath.Join(root, "workspaces", "ws", "lanes", "r7-vendor", "shared")

		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" worktree add "*)
      rm -f %q
      (
        cd %q || exit 1
        i=0
        while [ ! -f %q ] && [ "$i" -lt 200 ]; do
          sleep 0.01
          i=$((i + 1))
        done
        if [ -f %q ]; then
          rmdir vendor && printf 'borrador en vendor\n' > vendor
          : > %q
        fi
      ) >/dev/null 2>&1 &
      sleep 0.05
      echo "fallo simulado en paso 2" >&2
      exit 1
      ;;
  esac
fi
case " $* " in
  *" rev-parse --verify --end-of-options HEAD^{commit} "*)
    if [ ! -f %q ] && [ ! -f %q ]; then
      : > %q
      i=0
      while [ ! -f %q ] && [ "$i" -lt 200 ]; do
        sleep 0.01
        i=$((i + 1))
      done
    fi
    ;;
esac
exec %q "$@"
`, startHolder, canonicalPath(repo2), startHolder, wt1, writeNow, writeNow, swapped, writeNow, swapped, writeNow, swapped, realGit)
		if err := os.WriteFile(filepath.Join(raceBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", raceBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/r7-vendor", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo1, WorktreeDir: wt1, Branch: "lane/r7-vendor", CreateBranch: true, StartCommit: c1},
			plan.GitWorktreeAddStep{RepoDir: repo2, WorktreeDir: wt2, Branch: "lane/r7-vendor", CreateBranch: true, StartCommit: c2},
		)
		err = NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || !errors.As(err, &rb) {
			t.Fatalf("esperaba RollbackError al negarse rmdir a borrar el archivo vendor: %v", err)
		}
		if _, statErr := os.Stat(swapped); statErr != nil {
			t.Fatalf("el subproceso no reemplazó vendor: %v", statErr)
		}
		gotVendor, readErr := os.ReadFile(filepath.Join(wt1, "vendor"))
		if readErr != nil || string(gotVendor) != "borrador en vendor\n" {
			t.Fatalf("el archivo borrador vendor debía conservarse intacto: data=%q err=%v", string(gotVendor), readErr)
		}
		if oid1, ex1, err := GitLookupRef(ctx, repo1, "refs/heads/lane/r7-vendor"); err != nil || !ex1 || oid1 != c1 {
			t.Fatalf("la rama debía conservarse en %s: exists=%v oid=%q err=%v", c1, ex1, oid1, err)
		}
	})

	t.Run("retiro y anchored_rmdir respetan contenido ajeno", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1 := initRepo(t, repo)
		wt1 := filepath.Join(root, "workspaces", "ws", "lanes", "fix", "api")

		var addPlan plan.Plan
		addPlan.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/fix", Perm: 0o755},
			plan.GitWorktreeAddStep{RepoDir: repo, WorktreeDir: wt1, Branch: "lane/fix", CreateBranch: true, StartCommit: c1},
		)
		if err := NewExecutor().Apply(ctx, addPlan); err != nil {
			t.Fatalf("addPlan falló: %v", err)
		}
		// Poner nota en carpeta padre: IgnoreNotEmpty conserva la carpeta.
		note := filepath.Join(root, "workspaces", "ws", "lanes", "fix", "nota.txt")
		if err := os.WriteFile(note, []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
		var rmPlan plan.Plan
		rmPlan.Add(
			plan.GitWorktreeRemoveStep{RepoDir: repo, WorktreeDir: wt1},
			plan.AnchoredRmdirStep{Root: root, Rel: "workspaces/ws/lanes/fix", IgnoreNotEmpty: true},
		)
		if err := NewExecutor().Apply(ctx, rmPlan); err != nil {
			t.Fatalf("rmPlan falló: %v", err)
		}
		if _, err := os.Stat(note); err != nil {
			t.Errorf("la nota debía conservarse: %v", err)
		}
		if err := os.Remove(note); err != nil {
			t.Fatal(err)
		}
		var rmdirPlan plan.Plan
		rmdirPlan.Add(plan.AnchoredRmdirStep{Root: root, Rel: "workspaces/ws/lanes/fix"})
		if err := NewExecutor().Apply(ctx, rmdirPlan); err != nil {
			t.Fatalf("rmdir vacío falló: %v", err)
		}
		if _, err := os.Stat(filepath.Dir(note)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("la carpeta vacía debía eliminarse: %v", err)
		}
	})
}

func TestExecutorAttachLiveOnlyUsesIndexZeroAndEnv(t *testing.T) {
	binDir := t.TempDir()
	argsFile := filepath.Join(binDir, "args.txt")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + argsFile + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	var p plan.Plan
	p.Add(plan.AttachStep{
		Container:   "cid-lane",
		User:        "yoby",
		WorkDir:     "/workspace/lanes/fix-login/api",
		SessionName: "lane--fix-login",
		Env:         map[string]string{"ZELLIJ_SOCKET_DIR": "/tmp/yl/1234abcd"},
		LiveOnly:    true,
	})
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply(AttachStep LiveOnly): %v", err)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(attachMark.ReplaceAllString(string(raw), "")), "\n")
	want := []string{
		"exec", "-it", "--user", "yoby",
		"-w", "/workspace/lanes/fix-login/api",
		"-e", "ZELLIJ_SOCKET_DIR=/tmp/yl/1234abcd",
		"cid-lane",
		"zellij", "attach", "--index", "0",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("args = %q\nwant = %q", got, want)
	}
}

func TestGitWorktreeAddRecordBase(t *testing.T) {
	setupIsolatedGit(t)
	requireHostGitRelativeWorktrees(t)
	ctx := newInProcessRelayCtx(t, GitRelayIdentity{UserName: "Yoby Test", UserEmail: "yoby@example.com"})

	initRepo := func(t *testing.T, dir string) (string, string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		run := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		run("init", "-b", "main")
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-m", "c1")
		c1 := run("rev-parse", "HEAD")
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("commit", "-am", "c2")
		c2 := run("rev-parse", "HEAD")
		return c1, c2
	}

	t.Run("registra yobyBase al crear y lo conserva en resume", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1, _ := initRepo(t, repo)
		wt := filepath.Join(root, "workspaces", "ws", "lanes", "fix", "api")

		var createPlan plan.Plan
		createPlan.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/fix", Perm: 0o755},
			plan.GitWorktreeAddStep{
				RepoDir:      repo,
				WorktreeDir:  wt,
				Branch:       "lane/fix",
				CreateBranch: true,
				StartCommit:  c1,
				RecordBase:   true,
			},
		)
		if err := NewExecutor().Apply(ctx, createPlan); err != nil {
			t.Fatalf("Apply createPlan: %v", err)
		}
		if base, ok, err := GitReadLaneBase(ctx, repo, "lane/fix"); err != nil || !ok || base != c1 {
			t.Fatalf("GitReadLaneBase tras crear = (%q, %v, %v), esperaba %q", base, ok, err, c1)
		}

		// Cerrar el worktree y reabrir sin RecordBase (resume): la base registrada sigue siendo c1.
		var closePlan plan.Plan
		closePlan.Add(plan.GitWorktreeRemoveStep{RepoDir: repo, WorktreeDir: wt})
		if err := NewExecutor().Apply(ctx, closePlan); err != nil {
			t.Fatalf("Apply closePlan: %v", err)
		}
		var resumePlan plan.Plan
		resumePlan.Add(plan.GitWorktreeAddStep{
			RepoDir:      repo,
			WorktreeDir:  wt,
			Branch:       "lane/fix",
			CreateBranch: false,
		})
		if err := NewExecutor().Apply(ctx, resumePlan); err != nil {
			t.Fatalf("Apply resumePlan: %v", err)
		}
		if base, ok, err := GitReadLaneBase(ctx, repo, "lane/fix"); err != nil || !ok || base != c1 {
			t.Fatalf("GitReadLaneBase tras resume = (%q, %v, %v), esperaba %q", base, ok, err, c1)
		}
	})

	t.Run("reversión por fallo del segundo repo elimina la rama y su registro", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1, _ := initRepo(t, repo)
		wt := filepath.Join(root, "workspaces", "ws", "lanes", "fix", "api")

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/fix", Perm: 0o755},
			plan.GitWorktreeAddStep{
				RepoDir:      repo,
				WorktreeDir:  wt,
				Branch:       "lane/fix",
				CreateBranch: true,
				StartCommit:  c1,
				RecordBase:   true,
			},
			plan.GitWorktreeAddStep{
				RepoDir:      filepath.Join(root, "no-existe"),
				WorktreeDir:  filepath.Join(root, "x"),
				Branch:       "lane/fix",
				CreateBranch: true,
				StartCommit:  c1,
				RecordBase:   true,
			},
		)
		err := NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || errors.As(err, &rb) {
			t.Fatalf("debía fallar y revertirse limpio sin RollbackError: %v", err)
		}
		if _, exists, err := GitLookupRef(ctx, repo, "refs/heads/lane/fix"); err != nil || exists {
			t.Fatalf("la rama nueva debió borrarse: exists=%v err=%v", exists, err)
		}
		if base, ok, err := GitReadLaneBase(ctx, repo, "lane/fix"); err != nil || ok || base != "" {
			t.Fatalf("el registro yobyBase debió eliminarse en la reversión: (%q, %v, %v)", base, ok, err)
		}
	})

	t.Run("fallo al escribir yobyBase revierte la creación del worktree y la rama", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "workspaces", "ws", "repositories", "api")
		c1, _ := initRepo(t, repo)
		wt := filepath.Join(root, "workspaces", "ws", "lanes", "failcfg", "api")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" config --local branch.lane/failcfg.yobyBase "*)
      echo "fatal: simulated config write error" >&2
      exit 1
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(repo), realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(
			plan.AnchoredMkdirStep{Root: root, Rel: "workspaces/ws/lanes/failcfg", Perm: 0o755},
			plan.GitWorktreeAddStep{
				RepoDir:      repo,
				WorktreeDir:  wt,
				Branch:       "lane/failcfg",
				CreateBranch: true,
				StartCommit:  c1,
				RecordBase:   true,
			},
		)
		err = NewExecutor().Apply(ctx, p)
		var rb *RollbackError
		if err == nil || errors.As(err, &rb) {
			t.Fatalf("debía fallar al escribir yobyBase y revertir limpio sin RollbackError: %v", err)
		}
		if _, statErr := os.Stat(wt); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("el worktree debía haberse revertido tras fallo al escribir yobyBase: %v", statErr)
		}
		if _, exists, err := GitLookupRef(ctx, repo, "refs/heads/lane/failcfg"); err != nil || exists {
			t.Errorf("la rama debía haberse revertido tras fallo al escribir yobyBase: exists=%v err=%v", exists, err)
		}
		if base, ok, err := GitReadLaneBase(ctx, repo, "lane/failcfg"); err != nil || ok || base != "" {
			t.Errorf("no debía quedar registro yobyBase: (%q, %v, %v)", base, ok, err)
		}
	})
}

func TestGitLaneIntegrateStep(t *testing.T) {
	setupIsolatedGit(t)
	id, err := ReadGlobalGitIdentity(context.Background())
	if err != nil {
		t.Fatalf("ReadGlobalGitIdentity: %v", err)
	}
	ctx := newInProcessRelayCtx(t, id)

	type integrateFixture struct {
		repo      string
		baseOID   string
		indexTree string
		newTree   string
		laneOID   string
		step      plan.GitLaneIntegrateStep
	}

	setupFixture := func(t *testing.T, laneFiles map[string]string) integrateFixture {
		t.Helper()
		repo := filepath.Join(t.TempDir(), "api")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		run := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir = repo
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		run("init", "-b", "develop")
		if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.ignored\nlocal.log\nslot/\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-m", "base")
		baseOID := run("rev-parse", "HEAD")

		run("checkout", "-b", "lane/fix")
		for rel, body := range laneFiles {
			full := filepath.Join(repo, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			run("add", "-f", rel)
		}
		run("commit", "-m", "cambio de lane")
		laneOID := run("rev-parse", "HEAD")
		newTree := run("rev-parse", "HEAD^{tree}")

		run("checkout", "develop")
		indexTree, err := GitWriteIndexTree(ctx, repo)
		if err != nil {
			t.Fatalf("GitWriteIndexTree: %v", err)
		}
		msg := fmt.Sprintf("Integra la lane fix\n\n- cambio de lane\n\nYoby-Lane: fix %s %s\n", laneOID, baseOID)
		return integrateFixture{
			repo:      repo,
			baseOID:   baseOID,
			indexTree: indexTree,
			newTree:   newTree,
			laneOID:   laneOID,
			step: plan.GitLaneIntegrateStep{
				RepoDir:           repo,
				TargetBranch:      "develop",
				ExpectedCommit:    baseOID,
				ExpectedIndexTree: indexTree,
				TreeOID:           newTree,
				Message:           msg,
			},
		}
	}

	gitRun := func(t *testing.T, repo string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	t.Run("éxito conserva ignorado ajeno y crea commit con mensaje y marca", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n", "nuevo.txt": "ok\n"})
		unrelatedIgnored := filepath.Join(fx.repo, "cache.ignored")
		if err := os.WriteFile(unrelatedIgnored, []byte("conservar\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		var p plan.Plan
		p.Add(fx.step)
		if err := NewExecutor().Apply(ctx, p); err != nil {
			t.Fatalf("Apply(GitLaneIntegrateStep) falló: %v", err)
		}

		headOID, ok, err := GitLookupRef(ctx, fx.repo, "refs/heads/develop")
		if err != nil || !ok || headOID == fx.baseOID {
			t.Fatalf("develop debía avanzar desde %s: (%q, %v, %v)", fx.baseOID, headOID, ok, err)
		}
		if gotParent := gitRun(t, fx.repo, "rev-parse", headOID+"^"); gotParent != fx.baseOID {
			t.Errorf("padre del commit = %q, esperaba %q", gotParent, fx.baseOID)
		}
		if gotTree := gitRun(t, fx.repo, "rev-parse", headOID+"^{tree}"); gotTree != fx.newTree {
			t.Errorf("árbol del commit = %q, esperaba %q", gotTree, fx.newTree)
		}
		if gotMsg := gitRun(t, fx.repo, "log", "-1", "--format=%B", headOID); strings.TrimSpace(gotMsg) != strings.TrimSpace(fx.step.Message) {
			t.Errorf("mensaje =\n%q\nesperaba:\n%q", gotMsg, fx.step.Message)
		}
		if raw, err := os.ReadFile(filepath.Join(fx.repo, "a.txt")); err != nil || string(raw) != "v2\n" {
			t.Errorf("a.txt = %q, %v", string(raw), err)
		}
		if raw, err := os.ReadFile(unrelatedIgnored); err != nil || string(raw) != "conservar\n" {
			t.Errorf("ignorado ajeno alterado: %q, %v", string(raw), err)
		}
	})

	t.Run("HEAD que avanzó rechaza antes de avanzar", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		if err := os.WriteFile(filepath.Join(fx.repo, "otro.txt"), []byte("user\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, fx.repo, "add", "otro.txt")
		gitRun(t, fx.repo, "commit", "-m", "commit del usuario")
		advancedOID := gitRun(t, fx.repo, "rev-parse", "HEAD")

		var p plan.Plan
		p.Add(fx.step)
		err := NewExecutor().Apply(ctx, p)
		var preErr *LaneIntegratePrecheckError
		if !errors.As(err, &preErr) {
			t.Fatalf("esperaba *LaneIntegratePrecheckError, obtuvo %v", err)
		}
		if preErr.Code != "lane.target_dirty" {
			t.Errorf("Code = %q, esperaba lane.target_dirty", preErr.Code)
		}
		if cur := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); cur != advancedOID {
			t.Errorf("develop no debía cambiar: %q vs %q", cur, advancedOID)
		}
	})

	t.Run("archivo modificado rechaza y conserva el contenido", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"nuevo.txt": "ok\n"})
		if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("editado\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		var p plan.Plan
		p.Add(fx.step)
		err := NewExecutor().Apply(ctx, p)
		var preErr *LaneIntegratePrecheckError
		if !errors.As(err, &preErr) || preErr.Code != "lane.target_dirty" {
			t.Fatalf("esperaba *LaneIntegratePrecheckError(lane.target_dirty), obtuvo %v", err)
		}
		if raw, _ := os.ReadFile(filepath.Join(fx.repo, "a.txt")); string(raw) != "editado\n" {
			t.Errorf("a.txt fue alterado: %q", string(raw))
		}
		if cur := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); cur != fx.baseOID {
			t.Errorf("develop avanzó indebidamente: %q", cur)
		}
	})

	t.Run("archivo sin rastrear con status.showUntrackedFiles=no rechaza", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"nuevo.txt": "ok\n"})
		gitRun(t, fx.repo, "config", "status.showUntrackedFiles", "no")
		if err := os.WriteFile(filepath.Join(fx.repo, "oculto.txt"), []byte("sin rastrear\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		var p plan.Plan
		p.Add(fx.step)
		err := NewExecutor().Apply(ctx, p)
		var preErr *LaneIntegratePrecheckError
		if !errors.As(err, &preErr) || preErr.Code != "lane.target_dirty" {
			t.Fatalf("esperaba *LaneIntegratePrecheckError(lane.target_dirty), obtuvo %v", err)
		}
		if !strings.Contains(preErr.Message, "oculto.txt") {
			t.Errorf("el error debía identificar oculto.txt: %v", preErr)
		}
		if cur := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); cur != fx.baseOID {
			t.Errorf("develop avanzó indebidamente: %q", cur)
		}
	})

	t.Run("ignorado que se sobrescribiría rechaza y conserva su contenido", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"local.log": "de la lane\n"})
		logPath := filepath.Join(fx.repo, "local.log")
		if err := os.WriteFile(logPath, []byte("ignorado valioso\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		var p plan.Plan
		p.Add(fx.step)
		err := NewExecutor().Apply(ctx, p)
		var preErr *LaneIntegratePrecheckError
		if !errors.As(err, &preErr) || preErr.Code != "lane.target_dirty" {
			t.Fatalf("esperaba *LaneIntegratePrecheckError(lane.target_dirty), obtuvo %v", err)
		}
		if !slices.Contains(preErr.Collisions, "local.log") {
			t.Errorf("esperaba colisión en local.log, obtuvo %v", preErr.Collisions)
		}
		if raw, _ := os.ReadFile(logPath); string(raw) != "ignorado valioso\n" {
			t.Errorf("local.log fue sobrescrito: %q", string(raw))
		}
		if cur := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); cur != fx.baseOID {
			t.Errorf("develop avanzó indebidamente: %q", cur)
		}
	})

	t.Run("merge.autostash=true no guarda cambios ni oculta suciedad durante el avance", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "config", "merge.autostash", "true")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "dirty.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      printf 'edicion concurrente\n' > %q
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, filepath.Join(fx.repo, "a.txt"), realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError, obtuvo %v", err)
		}
		if stash := gitRun(t, fx.repo, "stash", "list"); stash != "" {
			t.Errorf("no debía crear ningún stash con --no-autostash: %q", stash)
		}
		if raw, _ := os.ReadFile(filepath.Join(fx.repo, "a.txt")); string(raw) != "edicion concurrente\n" {
			t.Errorf("a.txt debía conservar la edición concurrente: %q", string(raw))
		}
		if cur := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); cur != fx.baseOID {
			t.Errorf("develop no debía avanzar: %q vs %q", cur, fx.baseOID)
		}
	})

	t.Run("cambio a other en el mismo commit entre revalidación y avance (other libre y bloqueada)", func(t *testing.T) {
		for _, lockOther := range []bool{false, true} {
			name := "other_libre"
			if lockOther {
				name = "other_bloqueada"
			}
			t.Run(name, func(t *testing.T) {
				fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
				gitRun(t, fx.repo, "branch", "other", fx.baseOID)

				realGit, err := exec.LookPath("git")
				if err != nil {
					t.Fatal(err)
				}
				shimBin := t.TempDir()
				trigger := filepath.Join(shimBin, "switch.once")
				if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				otherLock := filepath.Join(fx.repo, ".git", "refs", "heads", "other.lock")
				t.Cleanup(func() { _ = os.Remove(otherLock) })
				lockCmd := ""
				if lockOther {
					lockCmd = fmt.Sprintf(": > %q", otherLock)
				}
				shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      %q symbolic-ref HEAD refs/heads/other
      %s
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, realGit, lockCmd, realGit)
				if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

				var p plan.Plan
				p.Add(fx.step)
				err = NewExecutor().Apply(ctx, p)
				var pubErr *LaneIntegratePublishError
				if !errors.As(err, &pubErr) {
					t.Fatalf("esperaba *LaneIntegratePublishError (%s), obtuvo %v", name, err)
				}
				if pubErr.ExpectedBranch != "develop" || pubErr.ExpectedBranchOID != fx.baseOID {
					t.Errorf("rama esperada inesperada: %+v", pubErr)
				}
				if pubErr.ActualBranch != "other" || pubErr.ActualDetached {
					t.Errorf("rama actual inesperada: %+v", pubErr)
				}
				if pubErr.IndexTree != fx.newTree || pubErr.CreatedCommit == "" {
					t.Errorf("índice o commit creado inesperado: %+v", pubErr)
				}
				if !lockOther {
					if pubErr.ActualBranchOID != pubErr.CreatedCommit {
						t.Errorf("con other libre, ActualBranchOID (%q) debía ser CreatedCommit (%q)", pubErr.ActualBranchOID, pubErr.CreatedCommit)
					}
					if !strings.Contains(pubErr.Message, "other") {
						t.Errorf("el mensaje debía indicar que avanzó other: %v", pubErr.Message)
					}
				} else {
					if pubErr.ActualBranchOID != fx.baseOID {
						t.Errorf("con other bloqueada, ActualBranchOID (%q) debía seguir en %q", pubErr.ActualBranchOID, fx.baseOID)
					}
				}
				// En ambos casos, develop NO debe haber avanzado (no se permite CAS falso).
				if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
					t.Errorf("develop no debía haberse movido: %q vs %q", curDev, fx.baseOID)
				}
			})
		}
	})

	t.Run("lock recuperado con verificación repetida (limpio y con edición tardía)", func(t *testing.T) {
		for _, lateEdit := range []bool{false, true} {
			name := "limpio"
			if lateEdit {
				name = "con_edicion_tardia"
			}
			t.Run(name, func(t *testing.T) {
				fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
				realGit, err := exec.LookPath("git")
				if err != nil {
					t.Fatal(err)
				}
				shimBin := t.TempDir()
				trigger := filepath.Join(shimBin, "lock.once")
				if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				devLock := filepath.Join(fx.repo, ".git", "refs", "heads", "develop.lock")
				t.Cleanup(func() { _ = os.Remove(devLock) })
				lateCmd := ""
				if lateEdit {
					lateCmd = fmt.Sprintf("printf 'edicion tardia\\n' > %q", filepath.Join(fx.repo, "a.txt"))
				}
				shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      : > %q
      %q "$@"
      rc=$?
      rm -f %q
      %s
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, devLock, realGit, devLock, lateCmd, realGit)
				if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

				var p plan.Plan
				p.Add(fx.step)
				err = NewExecutor().Apply(ctx, p)
				if !lateEdit {
					if err != nil {
						t.Fatalf("el lock recuperable limpio debía terminar con éxito: %v", err)
					}
					headOID := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop")
					if headOID == fx.baseOID {
						t.Fatal("develop debía haber avanzado tras recuperar el lock")
					}
					if tree := gitRun(t, fx.repo, "rev-parse", headOID+"^{tree}"); tree != fx.newTree {
						t.Errorf("árbol de develop = %q, esperaba %q", tree, fx.newTree)
					}
				} else {
					var pubErr *LaneIntegratePublishError
					if !errors.As(err, &pubErr) {
						t.Fatalf("la verificación repetida debía detectar la edición tardía con *LaneIntegratePublishError, obtuvo %v", err)
					}
					// El CAS conservó la edición tardía sin resetear el checkout.
					if raw, _ := os.ReadFile(filepath.Join(fx.repo, "a.txt")); string(raw) != "edicion tardia\n" {
						t.Errorf("se perdió la edición tardía: %q", string(raw))
					}
					if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != pubErr.CreatedCommit {
						t.Errorf("develop (%q) debía haberse actualizado a CreatedCommit (%q) antes de la verificación repetida", curDev, pubErr.CreatedCommit)
					}
				}
			})
		}
	})

	t.Run("lock persistente que no se recupera informa rama, OID, índice y commit creado", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "lock.persist")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		devLock := filepath.Join(fx.repo, ".git", "refs", "heads", "develop.lock")
		t.Cleanup(func() { _ = os.Remove(devLock) })
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      : > %q
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, devLock, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError, obtuvo %v", err)
		}
		if pubErr.ExpectedBranch != "develop" || pubErr.ExpectedBranchOID != fx.baseOID {
			t.Errorf("ExpectedBranch/OID inesperados: %+v", pubErr)
		}
		if pubErr.ActualBranch != "develop" || pubErr.ActualBranchOID != fx.baseOID {
			t.Errorf("ActualBranch/OID inesperados: %+v", pubErr)
		}
		if pubErr.IndexTree != fx.newTree {
			t.Errorf("IndexTree = %q, esperaba %q", pubErr.IndexTree, fx.newTree)
		}
		if pubErr.CreatedCommit == "" {
			t.Fatal("CreatedCommit no debe estar vacío")
		}
		// El mensaje incluye la rama, su OID, el árbol del índice y el commit creado.
		for _, want := range []string{"develop", fx.baseOID, fx.newTree, pubErr.CreatedCommit} {
			if !strings.Contains(pubErr.Message, want) {
				t.Errorf("el mensaje debía incluir %q: %s", want, pubErr.Message)
			}
		}
		// No se restauró ni reseteó el checkout.
		if raw, _ := os.ReadFile(filepath.Join(fx.repo, "a.txt")); string(raw) != "v2\n" {
			t.Errorf("no debía hacerse reset del checkout: a.txt=%q", string(raw))
		}
	})

	t.Run("los hooks del repositorio no se ejecutan", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		marker := filepath.Join(t.TempDir(), "hook-ran")
		customHooks := filepath.Join(t.TempDir(), "custom-hooks")
		if err := os.MkdirAll(customHooks, 0o755); err != nil {
			t.Fatal(err)
		}
		hookBody := "#!/bin/sh\necho RAN > '" + marker + "'\nexit 1\n"
		for _, name := range []string{"post-merge", "post-checkout", "pre-commit", "commit-msg", "post-commit", "reference-transaction"} {
			if err := os.WriteFile(filepath.Join(fx.repo, ".git", "hooks", name), []byte(hookBody), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(customHooks, name), []byte(hookBody), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		gitRun(t, fx.repo, "config", "core.hooksPath", customHooks)

		var p plan.Plan
		p.Add(fx.step)
		if err := NewExecutor().Apply(ctx, p); err != nil {
			t.Fatalf("Apply debía ignorar hooks del repo: %v", err)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("se ejecutó un hook del repositorio en el target: %v", err)
		}
	})

	t.Run("A1: cambio a other antes de merge exitoso y vuelta a develop da publish_failed sin CAS", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "branch", "other", fx.baseOID)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "a1.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      %q symbolic-ref HEAD refs/heads/other
      %q "$@"
      rc=$?
      %q symbolic-ref HEAD refs/heads/develop
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, realGit, realGit, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError (A1), obtuvo %v", err)
		}
		if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
			t.Errorf("develop no debía haberse avanzado por CAS tras merge exitoso en other: %q vs %q", curDev, fx.baseOID)
		}
	})

	t.Run("A2: commit --amend intercalado tras el primer for-each-ref posterior da publish_failed y el receptor en memoria devuelve OID verificado", func(t *testing.T) {
		fxOK := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		var recordedOID string
		recCtx := WithLaneIntegrateCommitRecorder(ctx, func(_, oid string) {
			recordedOID = oid
		})
		var pOK plan.Plan
		pOK.Add(fxOK.step)
		if err := NewExecutor().Apply(recCtx, pOK); err != nil {
			t.Fatalf("éxito con receptor de OID falló: %v", err)
		}
		gotHead := gitRun(t, fxOK.repo, "rev-parse", "refs/heads/develop")
		if recordedOID != gotHead {
			t.Fatalf("recordedOID = %q, esperaba %q", recordedOID, gotHead)
		}

		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		var failedRecordedOID string
		failRecCtx := WithLaneIntegrateCommitRecorder(ctx, func(_, oid string) {
			failedRecordedOID = oid
		})

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		amendedFlag := filepath.Join(shimBin, "amended")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" for-each-ref "*)
      %q "$@"
      rc=$?
      if [ -f %q ] && [ ! -f %q ]; then
        : > %q
        GIT_AUTHOR_NAME=Other GIT_AUTHOR_EMAIL=other@example.test GIT_COMMITTER_NAME=Other GIT_COMMITTER_EMAIL=other@example.test %q commit --amend -m unrelated >/dev/null 2>&1
      fi
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, amendedFlag, amendedFlag, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(failRecCtx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError tras commit --amend concurrente (A2), obtuvo %v", err)
		}
		if failedRecordedOID != "" {
			t.Errorf("el receptor de OID no debía invocarse cuando falla la verificación posterior, obtuvo %q", failedRecordedOID)
		}
	})

	t.Run("A3: reemplazo del checkout por un enlace simbólico a una copia rechaza antes de escribir", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		repoInfo, err := os.Lstat(fx.repo)
		if err != nil {
			t.Fatal(err)
		}
		gitInfo, err := os.Lstat(filepath.Join(fx.repo, ".git"))
		if err != nil {
			t.Fatal(err)
		}
		repoSt := repoInfo.Sys().(*syscall.Stat_t)
		gitSt := gitInfo.Sys().(*syscall.Stat_t)
		fx.step.ExpectedRepoIdentity = fmt.Sprintf("%d:%d", repoSt.Dev, repoSt.Ino)
		fx.step.ExpectedGitDirIdentity = fmt.Sprintf("%d:%d", gitSt.Dev, gitSt.Ino)

		outside := filepath.Join(t.TempDir(), "copied-repo")
		if out, err := exec.Command("cp", "-a", fx.repo, outside).CombinedOutput(); err != nil {
			t.Fatalf("cp -a: %v\n%s", err, out)
		}
		origMoved := filepath.Join(t.TempDir(), "orig-repo")
		if err := os.Rename(fx.repo, origMoved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, fx.repo); err != nil {
			t.Fatal(err)
		}

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var preErr *LaneIntegratePrecheckError
		if !errors.As(err, &preErr) || preErr.Code != "lane.repo_unavailable" {
			t.Fatalf("esperaba *LaneIntegratePrecheckError con lane.repo_unavailable (A3), obtuvo %v", err)
		}
		if gotCopy := gitRun(t, outside, "rev-parse", "refs/heads/develop"); gotCopy != fx.baseOID {
			t.Errorf("la copia externa no debía haberse avanzado: %q vs %q", gotCopy, fx.baseOID)
		}
		if gotOrig := gitRun(t, origMoved, "rev-parse", "refs/heads/develop"); gotOrig != fx.baseOID {
			t.Errorf("el repo original no debía haberse avanzado: %q vs %q", gotOrig, fx.baseOID)
		}
	})

	t.Run("R2-A1: lock en rama con prefijo develop2 y vuelta a develop no dispara CAS", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "branch", "develop2", fx.baseOID)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "r2a1.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		dev2Lock := filepath.Join(fx.repo, ".git", "refs", "heads", "develop2.lock")
		t.Cleanup(func() { _ = os.Remove(dev2Lock) })
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      %q symbolic-ref HEAD refs/heads/develop2
      : > %q
      %q "$@"
      rc=$?
      rm -f %q
      %q symbolic-ref HEAD refs/heads/develop
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, realGit, dev2Lock, realGit, dev2Lock, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError (R2-A1), obtuvo %v", err)
		}
		if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
			t.Errorf("develop no debía haberse avanzado por prefijo de develop2.lock: %q vs %q", curDev, fx.baseOID)
		}
	})

	t.Run("R2-A2: reemplazo del repo por symlink tras commit-tree rechaza antes de merge sin escribir en la copia", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		outside := filepath.Join(t.TempDir(), "copied-after-ct")
		origMoved := filepath.Join(t.TempDir(), "orig-after-ct")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "r2a2.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" commit-tree "*)
      rm -f %q
      out=$(%q "$@")
      rc=$?
      cp -a %q %q
      mv %q %q
      ln -s %q %q
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, realGit, fx.repo, outside, fx.repo, origMoved, outside, fx.repo, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var preErr *LaneIntegratePrecheckError
		if !errors.As(err, &preErr) || preErr.Code != "lane.repo_unavailable" {
			t.Fatalf("esperaba *LaneIntegratePrecheckError lane.repo_unavailable (R2-A2), obtuvo %v", err)
		}
		if gotCopy := gitRun(t, outside, "rev-parse", "refs/heads/develop"); gotCopy != fx.baseOID {
			t.Errorf("la copia externa no debía haberse avanzado tras commit-tree: %q vs %q", gotCopy, fx.baseOID)
		}
		if gotOrig := gitRun(t, origMoved, "rev-parse", "refs/heads/develop"); gotOrig != fx.baseOID {
			t.Errorf("el repo original no debía haberse avanzado tras commit-tree: %q vs %q", gotOrig, fx.baseOID)
		}
	})

	t.Run("R2-M1: git switch other tras status posterior informa instantánea coherente sin atribuir el avance a other", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "branch", "other", fx.baseOID)
		baseTree := gitRun(t, fx.repo, "rev-parse", fx.baseOID+"^{tree}")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		switchedFlag := filepath.Join(shimBin, "switched")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" status "*)
      %q "$@"
      rc=$?
      if [ -f %q ] && [ ! -f %q ]; then
        : > %q
        %q switch other >/dev/null 2>&1
      fi
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, switchedFlag, switchedFlag, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError (R2-M1), obtuvo %v", err)
		}
		if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != fx.baseOID {
			t.Errorf("instantánea final de other incoherente: branch=%q oid=%q (esperaba other @ %q)", pubErr.ActualBranch, pubErr.ActualBranchOID, fx.baseOID)
		}
		if pubErr.ExpectedBranchOID != pubErr.CreatedCommit {
			t.Errorf("develop debía reportarse en CreatedCommit (%q), obtuvo %q", pubErr.CreatedCommit, pubErr.ExpectedBranchOID)
		}
		if pubErr.IndexTree != baseTree {
			t.Errorf("IndexTree final debía ser %q (el de other), obtuvo %q", baseTree, pubErr.IndexTree)
		}
		if strings.Contains(pubErr.Message, "avanzó la rama other") {
			t.Errorf("el mensaje no debía afirmar falsamente que avanzó other: %s", pubErr.Message)
		}
	})

	t.Run("R3-A1: lock en rama topic/refs/heads/develop y vuelta a develop no dispara CAS", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "branch", "topic/refs/heads/develop", fx.baseOID)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "r3a1.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		topicLock := filepath.Join(fx.repo, ".git", "refs", "heads", "topic", "refs", "heads", "develop.lock")
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      %q symbolic-ref HEAD refs/heads/topic/refs/heads/develop
      mkdir -p %q
      : > %q
      %q "$@"
      rc=$?
      rm -f %q
      %q symbolic-ref HEAD refs/heads/develop
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, realGit, filepath.Dir(topicLock), topicLock, realGit, topicLock, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError (R3-A1), obtuvo %v", err)
		}
		if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
			t.Errorf("develop no debía haberse avanzado tras lock en topic/refs/heads/develop: %q vs %q", curDev, fx.baseOID)
		}
	})

	t.Run("R3-A2: reemplazo de .git antes o durante merge --ff-only se rechaza antes y después de la operación", func(t *testing.T) {
		t.Run("reemplazo al salir de rev-parse rechaza antes de merge", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			outside := filepath.Join(t.TempDir(), "copied-r3a2-revparse")
			origGit := filepath.Join(t.TempDir(), "orig-git-r3a2-revparse")

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			ctDone := filepath.Join(shimBin, "ct.done")
			swapped := filepath.Join(shimBin, "swapped")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" commit-tree "*)
      out=$(%q "$@")
      rc=$?
      : > %q
      printf '%%s\n' "$out"
      exit $rc
      ;;
    *" rev-parse "*"--show-toplevel"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ] && [ ! -f %q ]; then
        : > %q
        cp -a %q %q
        mv %q %q
        ln -s %q %q
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, ctDone, realGit, ctDone, swapped, swapped,
				fx.repo, outside, filepath.Join(fx.repo, ".git"), origGit,
				filepath.Join(outside, ".git"), filepath.Join(fx.repo, ".git"), realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var preErr *LaneIntegratePrecheckError
			if !errors.As(err, &preErr) || preErr.Code != "lane.repo_unavailable" {
				t.Fatalf("esperaba *LaneIntegratePrecheckError lane.repo_unavailable (R3-A2), obtuvo %v", err)
			}
			if gotCopy := gitRun(t, outside, "rev-parse", "refs/heads/develop"); gotCopy != fx.baseOID {
				t.Errorf("la copia externa no debía haberse avanzado: %q vs %q", gotCopy, fx.baseOID)
			}
			if gotOrig := gitRun(t, fx.repo, "--git-dir="+origGit, "rev-parse", "refs/heads/develop"); gotOrig != fx.baseOID {
				t.Errorf("el .git original no debía haberse avanzado antes de merge: %q vs %q", gotOrig, fx.baseOID)
			}
		})

		t.Run("reemplazo de .git justo al entrar en merge --ff-only rechaza después de la operación", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			outside := filepath.Join(t.TempDir(), "copied-r3a2-merge")
			origGit := filepath.Join(t.TempDir(), "orig-git-r3a2-merge")

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			swapped := filepath.Join(shimBin, "swapped")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      if [ ! -f %q ]; then
        : > %q
        cp -a %q %q
        mv %q %q
        ln -s %q %q
      fi
      exec %q "$@"
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), swapped, swapped,
				fx.repo, outside, filepath.Join(fx.repo, ".git"), origGit,
				filepath.Join(outside, ".git"), filepath.Join(fx.repo, ".git"), realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("esperaba *LaneIntegratePublishError al perder identidad de .git durante merge, obtuvo %v", err)
			}
		})
	})

	t.Run("R3-A3: git switch other tras el segundo symbolic-ref o antes del CAS no da éxito ni avanza develop", func(t *testing.T) {
		t.Run("switch a other (mismo árbol, distinto OID) tras segundo symbolic-ref posterior", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			// Crear `other` en el commit de la lane (mismo árbol que TreeOID, distinto OID).
			gitRun(t, fx.repo, "branch", "other", fx.laneOID)

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			symCountFile := filepath.Join(shimBin, "symcount")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "2" ]; then
          %q switch other >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, symCountFile, symCountFile, symCountFile, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("esperaba *LaneIntegratePublishError (R3-A3 sin lock), obtuvo %v", err)
			}
			if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != fx.laneOID {
				t.Errorf("esperaba ActualBranch=other @ %q, obtuvo %q @ %q", fx.laneOID, pubErr.ActualBranch, pubErr.ActualBranchOID)
			}
			if pubErr.IndexTree != "" {
				t.Errorf("IndexTree debía quedar vacío tras el cambio de rama al cerrar la instantánea, obtuvo %q", pubErr.IndexTree)
			}
		})

		t.Run("lock recuperable de develop con switch a other antes de update-ref aborta bajo prepare sin avanzar develop", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			gitRun(t, fx.repo, "branch", "other", fx.laneOID)

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			lockOnce := filepath.Join(shimBin, "lock.once")
			switchOnce := filepath.Join(shimBin, "switch.once")
			if err := os.WriteFile(lockOnce, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(switchOnce, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			devLock := filepath.Join(fx.repo, ".git", "refs", "heads", "develop.lock")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      if [ -f %q ]; then
        rm -f %q
        : > %q
        %q "$@"
        rc=$?
        rm -f %q
        exit $rc
      fi
      ;;
    *" update-ref --no-deref --stdin"*)
      if [ -f %q ]; then
        rm -f %q
        %q switch other >/dev/null 2>&1
      fi
      exec %q "$@"
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), lockOnce, lockOnce, devLock, realGit, devLock, switchOnce, switchOnce, realGit, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("esperaba *LaneIntegratePublishError (R3-A3 CAS abortado), obtuvo %v", err)
			}
			if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
				t.Errorf("R3-A3: develop NO debía avanzar cuando HEAD ya estaba en other al ejecutar CAS: %q vs %q", curDev, fx.baseOID)
			}
			if curHead := gitRun(t, fx.repo, "symbolic-ref", "-q", "HEAD"); curHead != "refs/heads/other" {
				t.Errorf("HEAD debía seguir en other, obtuvo %q", curHead)
			}
		})
	})

	t.Run("R3-M1: write-tree final fallido por conflicto UU concurrente informa índice desconocido sin mezclar instantáneas", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		// Crear `other` modificando a.txt de forma incompatible con v2 para provocar `UU a.txt` al hacer `git merge develop`.
		gitRun(t, fx.repo, "checkout", "-b", "other", fx.baseOID)
		if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("other-conflict\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, fx.repo, "add", "a.txt")
		gitRun(t, fx.repo, "commit", "-m", "other modifica a.txt")
		otherOID := gitRun(t, fx.repo, "rev-parse", "HEAD")
		gitRun(t, fx.repo, "checkout", "develop")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		conflictFlag := filepath.Join(shimBin, "conflicted")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" status "*)
      %q "$@"
      rc=$?
      if [ -f %q ] && [ ! -f %q ]; then
        : > %q
        %q switch other >/dev/null 2>&1
        %q merge --no-edit develop >/dev/null 2>&1 || true
      fi
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, conflictFlag, conflictFlag, realGit, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError (R3-M1), obtuvo %v", err)
		}
		if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != otherOID {
			t.Errorf("esperaba ActualBranch=other @ %q, obtuvo %q @ %q", otherOID, pubErr.ActualBranch, pubErr.ActualBranchOID)
		}
		if pubErr.IndexTree != "" {
			t.Errorf("R3-M1: IndexTree debía quedar vacío (<desconocido>) al fallar write-tree final por UU, obtuvo %q", pubErr.IndexTree)
		}
		if !strings.Contains(pubErr.Message, "índice=<desconocido>") {
			t.Errorf("R3-M1: el mensaje debía indicar índice=<desconocido>: %s", pubErr.Message)
		}
	})

	t.Run("R4-A1: rama con apóstrofo develop.lock'foo o diagnóstico directo con ruta ajena no dispara CAS", func(t *testing.T) {
		t.Run("rama real develop.lock'foo bloqueada sin alterar stderr", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			trickyBranch := "develop.lock'foo"
			gitRun(t, fx.repo, "branch", trickyBranch, fx.baseOID)

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			trigger := filepath.Join(shimBin, "r4a1.once")
			if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			trickyLock := filepath.Join(fx.repo, ".git", "refs", "heads", trickyBranch+".lock")
			shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      %q symbolic-ref HEAD %q
      : > %q
      %q "$@"
      rc=$?
      rm -f %q
      %q symbolic-ref HEAD refs/heads/develop
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, realGit, "refs/heads/"+trickyBranch, trickyLock, realGit, trickyLock, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("esperaba *LaneIntegratePublishError (R4-A1 rama con apóstrofo), obtuvo %v", err)
			}
			if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
				t.Errorf("develop no debía avanzar tras bloqueo de %s: %q vs %q", trickyBranch, curDev, fx.baseOID)
			}
		})

		t.Run("diagnóstico directo con ruta ajena no dispara CAS", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			trigger := filepath.Join(shimBin, "r4a1-direct.once")
			if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			devLock := filepath.Join(fx.repo, ".git", "refs", "heads", "develop.lock")
			shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      : > %q
      %q "$@" >/dev/null 2>&1
      rm -f %q
      printf "fatal: cannot lock ref 'refs/heads/develop': Unable to create '/otro/repo/.git/refs/heads/develop.lock': File exists.\n" >&2
      exit 128
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, devLock, realGit, devLock, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("esperaba *LaneIntegratePublishError (R4-A1 directo ajeno), obtuvo %v", err)
			}
			if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
				t.Errorf("develop no debía avanzar ante diagnóstico directo con ruta ajena: %q vs %q", curDev, fx.baseOID)
			}
		})
	})

	t.Run("R4-A2: cierre atómico con VerifyHeadLocked impide switch a other en el mismo OID y evita atribuir OID ajeno a develop", func(t *testing.T) {
		t.Run("git branch -f other HEAD y switch other antes del cierre detecta other y falla", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			symCountFile := filepath.Join(shimBin, "symcount")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "2" ]; then
          %q branch -f other HEAD >/dev/null 2>&1
          %q switch other >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, symCountFile, symCountFile, symCountFile, realGit, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("esperaba *LaneIntegratePublishError (R4-A2 switch a other con mismo OID), obtuvo %v", err)
			}
			if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != pubErr.CreatedCommit {
				t.Errorf("esperaba ActualBranch=other @ %q, obtuvo %q @ %q", pubErr.CreatedCommit, pubErr.ActualBranch, pubErr.ActualBranchOID)
			}
			// En el cierre atómico se verifica también el árbol de índice actual bajo prepare.
			if pubErr.IndexTree != fx.newTree {
				t.Errorf("IndexTree del cierre atómico debía reflejar el índice real de other (%q), obtuvo %q", fx.newTree, pubErr.IndexTree)
			}
		})

		t.Run("intento de git switch other durante el tercer symbolic-ref (bajo VerifyHeadLocked) queda bloqueado por HEAD.lock", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			symCountFile := filepath.Join(shimBin, "symcount")
			switchRCFile := filepath.Join(shimBin, "switch.rc")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "3" ]; then
          %q branch -f other HEAD >/dev/null 2>&1
          %q switch other >/dev/null 2>&1
          printf '%%s' "$?" > %q
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, symCountFile, symCountFile, symCountFile, realGit, realGit, switchRCFile, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			if err := NewExecutor().Apply(ctx, p); err != nil {
				t.Fatalf("con switch bloqueado por HEAD.lock bajo prepare, Apply debía terminar con HEAD en develop: %v", err)
			}
			rcBytes, rErr := os.ReadFile(switchRCFile)
			if rErr != nil || strings.TrimSpace(string(rcBytes)) == "0" {
				t.Fatalf("R4-A2: git switch other debía fallar bajo HEAD.lock, rc=%q err=%v", string(rcBytes), rErr)
			}
			if curHead := gitRun(t, fx.repo, "symbolic-ref", "-q", "HEAD"); curHead != "refs/heads/develop" {
				t.Errorf("HEAD debía permanecer en develop, obtuvo %q", curHead)
			}
		})
	})

	t.Run("R4-M1: switch other + conflicto UU + fallo del segundo symbolic-ref informa cierre verificable sin índice previo", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "checkout", "-b", "other", fx.baseOID)
		if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("other-conflict-r4\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, fx.repo, "add", "a.txt")
		gitRun(t, fx.repo, "commit", "-m", "other modifica a.txt r4")
		otherOID := gitRun(t, fx.repo, "rev-parse", "HEAD")
		gitRun(t, fx.repo, "checkout", "develop")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		conflictFlag := filepath.Join(shimBin, "conflicted")
		symCountFile := filepath.Join(shimBin, "symcount")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" status "*)
      %q "$@"
      rc=$?
      if [ -f %q ] && [ ! -f %q ]; then
        : > %q
        %q switch other >/dev/null 2>&1
        %q merge --no-edit develop >/dev/null 2>&1 || true
      fi
      exit $rc
      ;;
    *" symbolic-ref -q HEAD"*)
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "2" ]; then
          echo "simulated symbolic-ref failure" >&2
          exit 128
        fi
      fi
      exec %q "$@"
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, conflictFlag, conflictFlag, realGit, realGit,
			mergedFlag, symCountFile, symCountFile, symCountFile, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("esperaba *LaneIntegratePublishError (R4-M1), obtuvo %v", err)
		}
		if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != otherOID {
			t.Errorf("R4-M1: debía informar cierre verificable other @ %q (no retroceder a develop), obtuvo %q @ %q", otherOID, pubErr.ActualBranch, pubErr.ActualBranchOID)
		}
		if pubErr.ExpectedBranchOID != pubErr.CreatedCommit {
			t.Errorf("R4-M1: ExpectedBranchOID debía ser CreatedCommit (%q), obtuvo %q", pubErr.CreatedCommit, pubErr.ExpectedBranchOID)
		}
		if pubErr.IndexTree != "" {
			t.Errorf("R4-M1: IndexTree no debía reutilizar el árbol previo cuando falló el final, obtuvo %q", pubErr.IndexTree)
		}
		if !strings.Contains(pubErr.Message, "índice=<desconocido>") {
			t.Errorf("R4-M1: el mensaje debía indicar índice=<desconocido>: %s", pubErr.Message)
		}
	})

	t.Run("R5-A1: git switch other con distinto contenido bajo prepare falla sin restaurar ni continuar al siguiente repo", func(t *testing.T) {
		t.Run("al salir del tercer symbolic-ref bajo prepare", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			fx2 := setupFixture(t, map[string]string{"a.txt": "v2-shared\n"})
			gitRun(t, fx.repo, "checkout", "-b", "other", fx.baseOID)
			if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("other-r5a1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitRun(t, fx.repo, "add", "a.txt")
			gitRun(t, fx.repo, "commit", "-m", "other distinto contenido")
			otherTree := gitRun(t, fx.repo, "rev-parse", "HEAD^{tree}")
			gitRun(t, fx.repo, "checkout", "develop")

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			symCountFile := filepath.Join(shimBin, "symcount")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "3" ]; then
          %q switch other >/dev/null 2>&1 || true
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, symCountFile, symCountFile, symCountFile, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step, fx2.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("R5-A1: esperaba *LaneIntegratePublishError, obtuvo %v", err)
			}
			if pubErr.IndexTree != otherTree {
				t.Errorf("R5-A1: IndexTree debía reflejar el índice real de other (%q), obtuvo %q", otherTree, pubErr.IndexTree)
			}
			// No se restauró el archivo ni se avanzó el segundo repo.
			gotFile, rErr := os.ReadFile(filepath.Join(fx.repo, "a.txt"))
			if rErr != nil || string(gotFile) != "other-r5a1\n" {
				t.Errorf("R5-A1: no debía restaurar a.txt, obtuvo %q (err=%v)", string(gotFile), rErr)
			}
			if cur2 := gitRun(t, fx2.repo, "rev-parse", "refs/heads/develop"); cur2 != fx2.baseOID {
				t.Errorf("R5-A1: el segundo repo no debía haberse integrado tras fallar el primero: %q vs %q", cur2, fx2.baseOID)
			}
		})

		t.Run("al salir del último write-tree bajo prepare detectado por cambio de bytes en .git/index", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			gitRun(t, fx.repo, "checkout", "-b", "other", fx.baseOID)
			if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("other-r5a1-wt\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitRun(t, fx.repo, "add", "a.txt")
			gitRun(t, fx.repo, "commit", "-m", "other distinto contenido wt")
			gitRun(t, fx.repo, "checkout", "develop")

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			wtCountFile := filepath.Join(shimBin, "wtcount")
			switchedFlag := filepath.Join(shimBin, "switched")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" write-tree"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "3" ]; then
          : > %q
          env -u GIT_INDEX_FILE %q switch other >/dev/null 2>&1 || true
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, wtCountFile, wtCountFile, wtCountFile, switchedFlag, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("R5-A1 (write-tree): esperaba *LaneIntegratePublishError, obtuvo %v", err)
			}
			if _, statErr := os.Stat(switchedFlag); statErr != nil {
				t.Fatalf("R5-A1 (write-tree): el shim no disparó switch other en el 3.er write-tree")
			}
			if pubErr.IndexTree != "" {
				t.Errorf("R5-A1 (write-tree): IndexTree debía quedar vacío al cambiar .git/index al salir de write-tree, obtuvo %q", pubErr.IndexTree)
			}
		})
	})

	t.Run("R5-A2: SIGTERM a git update-ref tras prepare: ok + switch other falla sin continuar al segundo repo", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		fx2 := setupFixture(t, map[string]string{"a.txt": "v2-shared\n"})

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		pidFile := filepath.Join(shimBin, "updateref.pid")
		symCountFile := filepath.Join(shimBin, "symcount")
		killedFlag := filepath.Join(shimBin, "killed")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" update-ref --stdin"*)
      exec 9<&0
      %q "$@" <&9 &
      pid=$!
      printf '%%s' "$pid" > %q
      wait "$pid"
      exit $?
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "3" ] && [ ! -f %q ] && [ -f %q ]; then
          : > %q
          pid=$(cat %q)
          kill -TERM "$pid" 2>/dev/null || true
          i=0
          while [ "$i" -lt 100 ] && [ -e %q ]; do
            sleep 0.01
            i=$((i + 1))
          done
          %q branch -f other HEAD >/dev/null 2>&1
          %q switch other >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, pidFile, realGit, mergedFlag,
			symCountFile, symCountFile, symCountFile, killedFlag, pidFile, killedFlag, pidFile,
			filepath.Join(fx.repo, ".git", "HEAD.lock"), realGit, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step, fx2.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("R5-A2: esperaba *LaneIntegratePublishError tras SIGTERM a update-ref, obtuvo %v", err)
		}
		if _, statErr := os.Stat(killedFlag); statErr != nil {
			t.Fatalf("R5-A2: el shim no mató a git update-ref tras prepare: ok")
		}
		if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != pubErr.CreatedCommit {
			t.Errorf("R5-A2: esperaba ActualBranch=other @ %q, obtuvo %q @ %q", pubErr.CreatedCommit, pubErr.ActualBranch, pubErr.ActualBranchOID)
		}
		if pubErr.IndexTree != "" {
			t.Errorf("R5-A2: IndexTree debía quedar vacío tras perder el bloqueo, obtuvo %q", pubErr.IndexTree)
		}
		if cur2 := gitRun(t, fx2.repo, "rev-parse", "refs/heads/develop"); cur2 != fx2.baseOID {
			t.Errorf("R5-A2: el segundo repo no debía haberse integrado tras fallar el primero: %q vs %q", cur2, fx2.baseOID)
		}
	})

	t.Run("R5-M1: switch other y branch -D develop tras el segundo symbolic-ref omite expected_branch_oid e indica ausencia", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		gitRun(t, fx.repo, "branch", "other", fx.baseOID)

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		symCountFile := filepath.Join(shimBin, "symcount")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "2" ]; then
          %q switch other >/dev/null 2>&1
          %q branch -D develop >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, symCountFile, symCountFile, symCountFile, realGit, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("R5-M1: esperaba *LaneIntegratePublishError, obtuvo %v", err)
		}
		if pubErr.ActualBranch != "other" || pubErr.ActualBranchOID != fx.baseOID {
			t.Errorf("R5-M1: esperaba ActualBranch=other @ %q, obtuvo %q @ %q", fx.baseOID, pubErr.ActualBranch, pubErr.ActualBranchOID)
		}
		if pubErr.ExpectedBranchOID != "" {
			t.Errorf("R5-M1: ExpectedBranchOID debía omitirse (vacío) al borrarse develop, obtuvo %q", pubErr.ExpectedBranchOID)
		}
		if pubErr.CreatedCommit == "" {
			t.Errorf("R5-M1: CreatedCommit debía conservarse")
		}
		if !strings.Contains(pubErr.Message, "develop=<ausente>") {
			t.Errorf("R5-M1: el mensaje debía indicar develop=<ausente>: %s", pubErr.Message)
		}
	})

	t.Run("R5-B1: línea directa duplicada con Unable to create no dispara CAS", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		trigger := filepath.Join(shimBin, "r5b1.once")
		if err := os.WriteFile(trigger, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		devLock := filepath.Join(fx.repo, ".git", "refs", "heads", "develop.lock")
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      rm -f %q
      : > %q
      %q "$@" >/dev/null 2>&1
      rm -f %q
      printf "fatal: cannot lock ref 'refs/heads/develop': Unable to create '/proc/self/fd/3/refs/heads/develop.lock': File exists.\nfatal: cannot lock ref 'refs/heads/develop': Unable to create '/proc/self/fd/3/refs/heads/develop.lock': File exists.\n" >&2
      exit 128
      ;;
  esac
fi
exec %q "$@"
`, trigger, canonicalPath(fx.repo), trigger, devLock, realGit, devLock, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("R5-B1: esperaba *LaneIntegratePublishError, obtuvo %v", err)
		}
		if curDev := gitRun(t, fx.repo, "rev-parse", "refs/heads/develop"); curDev != fx.baseOID {
			t.Errorf("R5-B1: develop no debía avanzar ante doble Unable to create idéntico: %q vs %q", curDev, fx.baseOID)
		}
	})

	t.Run("R6-A1: git restore --worktree al salir del tercer write-tree o de ls-files bajo prepare falla sin restaurar ni continuar", func(t *testing.T) {
		t.Run("al salir del tercer write-tree bajo prepare", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			fx2 := setupFixture(t, map[string]string{"a.txt": "v2-shared\n"})
			gitRun(t, fx.repo, "checkout", "-b", "other", fx.baseOID)
			if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("other-r6a1-wt\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitRun(t, fx.repo, "add", "a.txt")
			gitRun(t, fx.repo, "commit", "-m", "other r6a1 wt")
			gitRun(t, fx.repo, "checkout", "develop")

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			wtCountFile := filepath.Join(shimBin, "wtcount")
			restoredFlag := filepath.Join(shimBin, "restored")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" write-tree"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "3" ]; then
          : > %q
          env -u GIT_INDEX_FILE %q restore --source=other --worktree a.txt >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, wtCountFile, wtCountFile, wtCountFile, restoredFlag, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step, fx2.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("R6-A1 (write-tree): esperaba *LaneIntegratePublishError, obtuvo %v", err)
			}
			if _, statErr := os.Stat(restoredFlag); statErr != nil {
				t.Fatalf("R6-A1 (write-tree): el shim no ejecutó restore --worktree")
			}
			gotFile, rErr := os.ReadFile(filepath.Join(fx.repo, "a.txt"))
			if rErr != nil || string(gotFile) != "other-r6a1-wt\n" {
				t.Errorf("R6-A1 (write-tree): no debía restaurar a.txt, obtuvo %q (err=%v)", string(gotFile), rErr)
			}
			if cur2 := gitRun(t, fx2.repo, "rev-parse", "refs/heads/develop"); cur2 != fx2.baseOID {
				t.Errorf("R6-A1 (write-tree): el segundo repo no debía avanzar: %q vs %q", cur2, fx2.baseOID)
			}
		})

		t.Run("al salir de ls-files -v bajo prepare (antes del status final)", func(t *testing.T) {
			fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
			fx2 := setupFixture(t, map[string]string{"a.txt": "v2-shared\n"})
			gitRun(t, fx.repo, "checkout", "-b", "other", fx.baseOID)
			if err := os.WriteFile(filepath.Join(fx.repo, "a.txt"), []byte("other-r6a1-ls\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitRun(t, fx.repo, "add", "a.txt")
			gitRun(t, fx.repo, "commit", "-m", "other r6a1 ls")
			gitRun(t, fx.repo, "checkout", "develop")

			realGit, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			shimBin := t.TempDir()
			mergedFlag := filepath.Join(shimBin, "merged")
			lsCountFile := filepath.Join(shimBin, "lscount")
			restoredFlag := filepath.Join(shimBin, "restored")
			shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" ls-files -v "*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "2" ]; then
          : > %q
          %q restore --source=other --worktree a.txt >/dev/null 2>&1
        fi
      fi
      printf '%%s' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, lsCountFile, lsCountFile, lsCountFile, restoredFlag, realGit, realGit)
			if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

			var p plan.Plan
			p.Add(fx.step, fx2.step)
			err = NewExecutor().Apply(ctx, p)
			var pubErr *LaneIntegratePublishError
			if !errors.As(err, &pubErr) {
				t.Fatalf("R6-A1 (ls-files): esperaba *LaneIntegratePublishError, obtuvo %v", err)
			}
			if _, statErr := os.Stat(restoredFlag); statErr != nil {
				t.Fatalf("R6-A1 (ls-files): el shim no ejecutó restore --worktree tras ls-files")
			}
			gotFile, rErr := os.ReadFile(filepath.Join(fx.repo, "a.txt"))
			if rErr != nil || string(gotFile) != "other-r6a1-ls\n" {
				t.Errorf("R6-A1 (ls-files): no debía restaurar a.txt, obtuvo %q (err=%v)", string(gotFile), rErr)
			}
			if cur2 := gitRun(t, fx2.repo, "rev-parse", "refs/heads/develop"); cur2 != fx2.baseOID {
				t.Errorf("R6-A1 (ls-files): el segundo repo no debía avanzar: %q vs %q", cur2, fx2.baseOID)
			}
		})
	})

	t.Run("R6-M1: SIGTERM a git update-ref + git add sin cambiar de rama omite índice previo y no atribuye cambio a HEAD", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		fx2 := setupFixture(t, map[string]string{"a.txt": "v2-shared\n"})

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		pidFile := filepath.Join(shimBin, "updateref.pid")
		symCountFile := filepath.Join(shimBin, "symcount")
		killedFlag := filepath.Join(shimBin, "killed")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" update-ref --stdin"*)
      exec 9<&0
      %q "$@" <&9 &
      pid=$!
      printf '%%s' "$pid" > %q
      wait "$pid"
      exit $?
      ;;
    *" symbolic-ref -q HEAD"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "3" ] && [ ! -f %q ] && [ -f %q ]; then
          : > %q
          pid=$(cat %q)
          kill -TERM "$pid" 2>/dev/null || true
          i=0
          while [ "$i" -lt 100 ] && [ -e %q ]; do
            sleep 0.01
            i=$((i + 1))
          done
          printf 'editado-r6m1\n' > %q
          %q add a.txt >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, pidFile, realGit, mergedFlag,
			symCountFile, symCountFile, symCountFile, killedFlag, pidFile, killedFlag, pidFile,
			filepath.Join(fx.repo, ".git", "HEAD.lock"), filepath.Join(fx.repo, "a.txt"), realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step, fx2.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("R6-M1: esperaba *LaneIntegratePublishError, obtuvo %v", err)
		}
		if _, statErr := os.Stat(killedFlag); statErr != nil {
			t.Fatalf("R6-M1: el shim no disparó SIGTERM + git add")
		}
		if pubErr.ActualBranch != "develop" || pubErr.ActualBranchOID != pubErr.CreatedCommit {
			t.Errorf("R6-M1: esperaba HEAD en develop @ %q, obtuvo %q @ %q", pubErr.CreatedCommit, pubErr.ActualBranch, pubErr.ActualBranchOID)
		}
		if pubErr.IndexTree != "" {
			t.Errorf("R6-M1: tras perder la confirmación del cierre, IndexTree no debía reutilizar el árbol previo (%q), obtuvo %q", fx.newTree, pubErr.IndexTree)
		}
		if strings.Contains(pubErr.Message, "HEAD cambió") {
			t.Errorf("R6-M1: no debía atribuir un cambio a HEAD cuando HEAD siguió en develop: %s", pubErr.Message)
		}
		if !strings.Contains(pubErr.Message, "no se pudo confirmar el bloqueo de verificación final") {
			t.Errorf("R6-M1: debía informar el fallo de confirmación del bloqueo de cierre: %s", pubErr.Message)
		}
		if cur2 := gitRun(t, fx2.repo, "rev-parse", "refs/heads/develop"); cur2 != fx2.baseOID {
			t.Errorf("R6-M1: el segundo repo no debía avanzar: %q vs %q", cur2, fx2.baseOID)
		}
	})

	t.Run("R6-M2: update-ref -d refs/heads/develop sin cambiar HEAD omite actual_branch_oid y expected_branch_oid", func(t *testing.T) {
		fx := setupFixture(t, map[string]string{"a.txt": "v2\n"})
		fx2 := setupFixture(t, map[string]string{"a.txt": "v2-shared\n"})

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		mergedFlag := filepath.Join(shimBin, "merged")
		wtCountFile := filepath.Join(shimBin, "wtcount")
		deletedFlag := filepath.Join(shimBin, "deleted")
		shim := fmt.Sprintf(`#!/bin/sh
if [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" merge --ff-only "*)
      %q "$@"
      rc=$?
      : > %q
      exit $rc
      ;;
    *" write-tree"*)
      out=$(%q "$@")
      rc=$?
      if [ -f %q ]; then
        n=0
        if [ -f %q ]; then n=$(cat %q); fi
        n=$((n + 1))
        printf '%%s' "$n" > %q
        if [ "$n" = "2" ]; then
          : > %q
          env -u GIT_INDEX_FILE %q update-ref -d refs/heads/develop >/dev/null 2>&1
        fi
      fi
      printf '%%s\n' "$out"
      exit $rc
      ;;
  esac
fi
exec %q "$@"
`, canonicalPath(fx.repo), realGit, mergedFlag, realGit, mergedFlag, wtCountFile, wtCountFile, wtCountFile, deletedFlag, realGit, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		var p plan.Plan
		p.Add(fx.step, fx2.step)
		err = NewExecutor().Apply(ctx, p)
		var pubErr *LaneIntegratePublishError
		if !errors.As(err, &pubErr) {
			t.Fatalf("R6-M2: esperaba *LaneIntegratePublishError, obtuvo %v", err)
		}
		if _, statErr := os.Stat(deletedFlag); statErr != nil {
			t.Fatalf("R6-M2: el shim no borró refs/heads/develop")
		}
		if pubErr.ActualBranch != "develop" {
			t.Errorf("R6-M2: debía conservar ActualBranch=develop leyendo symbolic-ref, obtuvo %q", pubErr.ActualBranch)
		}
		if pubErr.ActualBranchOID != "" {
			t.Errorf("R6-M2: ActualBranchOID debía omitirse cuando HEAD ya no resuelve, obtuvo %q", pubErr.ActualBranchOID)
		}
		if pubErr.ExpectedBranchOID != "" {
			t.Errorf("R6-M2: ExpectedBranchOID debía omitirse al estar ausente develop, obtuvo %q", pubErr.ExpectedBranchOID)
		}
		if pubErr.IndexTree != "" {
			t.Errorf("R6-M2: IndexTree debía quedar vacío tras borrarse develop, obtuvo %q", pubErr.IndexTree)
		}
		if pubErr.CreatedCommit == "" {
			t.Errorf("R6-M2: CreatedCommit debía conservarse")
		}
		if !strings.Contains(pubErr.Message, "develop=<ausente>") || !strings.Contains(pubErr.Message, "HEAD=develop=<desconocido>") {
			t.Errorf("R6-M2: mensaje inesperado (debía mostrar develop=<ausente> y HEAD=develop=<desconocido>): %s", pubErr.Message)
		}
		if cur2 := gitRun(t, fx2.repo, "rev-parse", "refs/heads/develop"); cur2 != fx2.baseOID {
			t.Errorf("R6-M2: el segundo repo no debía avanzar: %q vs %q", cur2, fx2.baseOID)
		}
	})
}

func canonicalPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}

// Aplicación retenida (design.md decisión 12): se cierra una sola vez, con
// el mismo cierre que Apply.
func TestRetainedConfirmAndRevert(t *testing.T) {
	ctx := context.Background()
	t.Run("confirmar corre los AlwaysSteps y conserva lo aplicado", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "d")
		marker := filepath.Join(base, "always")
		var p plan.Plan
		p.Add(plan.MkdirStep{Path: dir, Perm: 0o700}, plan.WriteFileStep{Path: filepath.Join(dir, "f"), Content: "x"})
		p.AddAlways(plan.WriteFileStep{Path: marker, Content: "fin"})
		r, err := NewExecutor().ApplyRetained(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("los AlwaysSteps no deben correr antes de cerrar")
		}
		if err := r.Confirm(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("confirmar debía correr los AlwaysSteps: %v", err)
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "f")); string(data) != "x" {
			t.Fatalf("lo aplicado debía quedar: %q", data)
		}
		if err := r.Confirm(); !errors.Is(err, ErrRetainedClosed) {
			t.Fatalf("confirmar dos veces = %v", err)
		}
		if err := r.Revert(errors.New("tarde")); !errors.Is(err, ErrRetainedClosed) {
			t.Fatalf("revertir después de confirmar = %v", err)
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "f")); string(data) != "x" {
			t.Fatal("revertir un estado cerrado no debía tocar nada")
		}
	})

	t.Run("revertir corre los AlwaysSteps y deshace en orden inverso", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "d")
		var p plan.Plan
		p.Add(plan.MkdirStep{Path: dir, Perm: 0o700}, plan.MkdirStep{Path: filepath.Join(dir, "sub"), Perm: 0o700},
			plan.WriteFileStep{Path: filepath.Join(dir, "sub", "f"), Content: "x"})
		// Un paso final que quita un archivo dentro de una carpeta a deshacer:
		// corre antes de deshacer, así la carpeta se puede borrar.
		sock := filepath.Join(dir, "agent.sock")
		p.AddAlways(plan.RemoveStep{Path: sock})
		r, err := NewExecutor().ApplyRetained(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// Un archivo editado dentro de una carpeta creada: se retira con ella.
		if err := os.WriteFile(filepath.Join(dir, "sub", "f"), []byte("editado"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := r.Revert(errors.New("el commit falló")); err != nil {
			t.Fatalf("Revert: %v", err)
		}
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("la carpeta creada debía retirarse: %v", err)
		}
		if err := r.Revert(nil); !errors.Is(err, ErrRetainedClosed) {
			t.Fatalf("revertir dos veces = %v", err)
		}
	})

	t.Run("un paso que falla revierte como Apply", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "d")
		var p plan.Plan
		p.Add(plan.MkdirStep{Path: dir, Perm: 0o700}, plan.WriteBytesStep{Path: "/proc/version/no-es-carpeta", Data: []byte("x")})
		r, err := NewExecutor().ApplyRetained(ctx, p)
		var stepErr *StepError
		if r != nil || !errors.As(err, &stepErr) || stepErr.Index != 1 {
			t.Fatalf("ApplyRetained = %v, %v", r, err)
		}
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("lo aplicado antes del fallo debía deshacerse")
		}
	})
}

// Una reversión que falla informa la causa y la ruta de cada fallo, y los
// conserva todos.
func TestRetainedRevertFailures(t *testing.T) {
	base := t.TempDir()
	a := filepath.Join(base, "a")
	b := filepath.Join(base, "b")
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: a, Perm: 0o700}, plan.MkdirStep{Path: b, Perm: 0o700})
	r, err := NewExecutor().ApplyRetained(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{a, b} {
		if err := os.WriteFile(filepath.Join(d, "ajeno"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cause := errors.New("el commit falló")
	err = r.Revert(cause)
	var rb *RollbackError
	if !errors.As(err, &rb) || !errors.Is(err, cause) || len(rb.Failures) != 2 {
		t.Fatalf("Revert = %v", err)
	}
	if rb.Failures[0].Path != b || rb.Failures[1].Path != a {
		t.Fatalf("fallos = %+v, esperaba b y a en orden inverso", rb.Failures)
	}
	if !strings.Contains(err.Error(), a) || !strings.Contains(err.Error(), b) || !strings.Contains(err.Error(), "el commit falló") {
		t.Fatalf("el mensaje debía nombrar la causa y las rutas: %v", err)
	}
}

// Una reversión diferida con la carpeta sustituida entre medio conserva la
// sustituta y revierte la original (identidad, no ruta).
func TestRetainedRevertKeepsSubstitutedDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("anterior"), 0o644); err != nil {
		t.Fatal(err)
	}
	var p plan.Plan
	p.Add(plan.AnchoredWriteStep{Root: root, Rel: "d/config.toml", Data: []byte("nuevo"), Perm: 0o644})
	r, err := NewExecutor().ApplyRetained(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("sustituto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.Revert(errors.New("falló")); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "config.toml")); string(data) != "sustituto" {
		t.Errorf("la carpeta sustituta cambió: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(dir+"-original", "config.toml")); string(data) != "anterior" {
		t.Errorf("la original debía revertirse: %q", data)
	}
}

// Revertir después de arrancar un agente lo detiene (el AlwaysStep encuentra
// el PID que guardó el estado retenido).
func TestRetainedRevertStopsAgent(t *testing.T) {
	ctx := context.Background()
	base, err := os.MkdirTemp("", "yoby-rt-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	agentDir := filepath.Join(base, "agents")
	sock := filepath.Join(agentDir, "agent-local.sock")
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: agentDir, Perm: 0o700}, plan.AgentStartStep{SocketPath: sock, LifetimeSeconds: 900})
	p.AddAlways(plan.AgentStopStep{SocketPath: sock})
	r, err := NewExecutor().ApplyRetained(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if !AgentIsAlive(ctx, sock) {
		t.Fatal("el agente debía estar vivo mientras se retiene")
	}
	if err := r.Revert(errors.New("falló")); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	if AgentIsAlive(ctx, sock) {
		t.Fatal("el agente debía detenerse al revertir")
	}
	if _, err := os.Lstat(agentDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("la carpeta del agente debía retirarse: %v", err)
	}
}

// agentLinkDir es una carpeta de publicación corta, para sockets Unix.
func agentLinkDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "yoby-al-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// liveSocket escucha en dir/name; deadSocket deja el archivo sin nadie detrás.
func liveSocket(t *testing.T, dir, name string, age time.Duration) {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	at := time.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
		t.Fatal(err)
	}
}

func deadSocket(t *testing.T, dir, name string) {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l.Close()
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		// Los archivos de estado se comprueban aparte.
		if e.Name() != "agent.ready" && e.Name() != "agent.order" {
			out = append(out, e.Name())
		}
	}
	return out
}

func markReady(t *testing.T, dir string) {
	t.Helper()
	if err := sshagent.MarkReady(filepath.Join(dir, "agent-local.sock")); err != nil {
		t.Fatal(err)
	}
}

// ADR-0035, «Publicación en el workspace»: el selector siempre apunta a una
// publicación que responde, y una viva ajena nunca se borra.
func TestAgentLinkStep(t *testing.T) {
	apply := func(s plan.AgentLinkStep) error {
		return NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{s}})
	}
	for _, tc := range []struct {
		name    string
		live    []string // de la más vieja a la más nueva
		dead    []string
		link    string
		prefer  string
		exclude string
		want    string // destino del enlace; vacío, sin enlace
	}{
		{name: "carpeta vacía"},
		{name: "publica la suya", live: []string{"agent-local.sock"}, prefer: "agent-local.sock", want: "agent-local.sock"},
		{name: "la suya reemplaza a otra viva", live: []string{"agent-aaaaaa.sock", "agent-local.sock"}, link: "agent-aaaaaa.sock", prefer: "agent-local.sock", want: "agent-local.sock"},
		{name: "la preferida está muerta: queda la vigente", live: []string{"agent-aaaaaa.sock"}, dead: []string{"agent-local.sock"}, link: "agent-aaaaaa.sock", prefer: "agent-local.sock", want: "agent-aaaaaa.sock"},
		{name: "limpiar no cambia una vigente viva aunque haya otra más nueva", live: []string{"agent-aaaaaa.sock", "agent-bbbbbb.sock"}, dead: []string{"agent-cccccc.sock"}, link: "agent-aaaaaa.sock", want: "agent-aaaaaa.sock"},
		{name: "enlace roto y ninguna viva", dead: []string{"agent-local.sock"}, link: "agent-local.sock"},
		{name: "enlace a algo que ya no existe", live: []string{"agent-aaaaaa.sock"}, link: "agent-ffffff.sock", want: "agent-aaaaaa.sock"},
		{name: "se retira una que no es la vigente", live: []string{"agent-aaaaaa.sock", "agent-bbbbbb.sock"}, link: "agent-aaaaaa.sock", exclude: "agent-bbbbbb.sock", want: "agent-aaaaaa.sock"},
		{name: "se retira la única, todavía viva", live: []string{"agent-aaaaaa.sock"}, link: "agent-aaaaaa.sock", exclude: "agent-aaaaaa.sock"},
		{name: "un enlace hacia fuera se reemplaza", live: []string{"agent-local.sock"}, link: "../ajeno.sock", want: "agent-local.sock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := agentLinkDir(t)
			for i, name := range tc.live {
				liveSocket(t, dir, name, time.Duration(len(tc.live)-i)*time.Minute)
			}
			for _, name := range tc.dead {
				deadSocket(t, dir, name)
			}
			if slices.Contains(tc.live, "agent-local.sock") {
				markReady(t, dir)
			}
			if tc.link != "" {
				if err := os.Symlink(tc.link, filepath.Join(dir, "agent.sock")); err != nil {
					t.Fatal(err)
				}
			}
			if err := apply(plan.AgentLinkStep{Dir: dir, Prefer: tc.prefer, Exclude: tc.exclude}); err != nil {
				t.Fatal(err)
			}
			got, _ := os.Readlink(filepath.Join(dir, "agent.sock"))
			if got != tc.want {
				t.Errorf("agent.sock -> %q, esperaba %q", got, tc.want)
			}
			want := slices.Clone(tc.live)
			if tc.want != "" {
				want = append(want, "agent.sock")
			}
			slices.Sort(want)
			if names := dirNames(t, dir); !slices.Equal(names, want) {
				t.Errorf("la carpeta tiene %v, esperaba %v", names, want)
			}
		})
	}

	// La fecha del socket no cuenta: una ventana local nueva vuelve a publicar
	// el que ya existía.
	t.Run("al retirar la vigente queda la última que se publicó", func(t *testing.T) {
		dir := agentLinkDir(t)
		markReady(t, dir)
		liveSocket(t, dir, "agent-local.sock", 3*time.Hour)
		liveSocket(t, dir, "agent-aaaaaa.sock", 2*time.Hour)
		liveSocket(t, dir, "agent-bbbbbb.sock", time.Hour)
		for _, name := range []string{"agent-local.sock", "agent-aaaaaa.sock", "agent-local.sock", "agent-bbbbbb.sock"} {
			if err := apply(plan.AgentLinkStep{Dir: dir, Prefer: name}); err != nil {
				t.Fatal(err)
			}
		}
		for _, step := range []struct{ exclude, want string }{
			{"agent-bbbbbb.sock", "agent-local.sock"},
			{"agent-local.sock", "agent-aaaaaa.sock"},
			{"agent-aaaaaa.sock", ""},
		} {
			if err := apply(plan.AgentLinkStep{Dir: dir, Exclude: step.exclude}); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.Readlink(filepath.Join(dir, "agent.sock")); got != step.want {
				t.Errorf("sin %s: agent.sock -> %q, esperaba %q", step.exclude, got, step.want)
			}
			if err := os.Remove(filepath.Join(dir, step.exclude)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, "agent.order")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("sin publicaciones no queda el registro: %v", err)
		}
	})

	t.Run("un agente local que no está listo no se publica ni se borra", func(t *testing.T) {
		dir := agentLinkDir(t)
		liveSocket(t, dir, "agent-local.sock", 0)
		check := func(s plan.AgentLinkStep, want string) {
			t.Helper()
			if err := apply(s); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.Readlink(filepath.Join(dir, "agent.sock")); got != want {
				t.Errorf("%+v: agent.sock -> %q, esperaba %q", s, got, want)
			}
		}
		check(plan.AgentLinkStep{Dir: dir}, "")
		if err := os.Symlink("agent-local.sock", filepath.Join(dir, "agent.sock")); err != nil {
			t.Fatal(err)
		}
		check(plan.AgentLinkStep{Dir: dir}, "")
		liveSocket(t, dir, "agent-aaaaaa.sock", 0)
		check(plan.AgentLinkStep{Dir: dir, Prefer: "agent-aaaaaa.sock"}, "agent-aaaaaa.sock")
		check(plan.AgentLinkStep{Dir: dir, Exclude: "agent-aaaaaa.sock"}, "")
		if _, err := os.Lstat(filepath.Join(dir, "agent-local.sock")); err != nil {
			t.Errorf("el socket vivo no se borra: %v", err)
		}
	})

	t.Run("un agent.sock que no es un enlace no se toca", func(t *testing.T) {
		for name, create := range map[string]func(path string) error{
			"archivo": func(p string) error { return os.WriteFile(p, []byte("x"), 0o600) },
			"carpeta": func(p string) error { return os.Mkdir(p, 0o700) },
		} {
			dir := agentLinkDir(t)
			liveSocket(t, dir, "agent-local.sock", 0)
			deadSocket(t, dir, "agent-aaaaaa.sock")
			if err := create(filepath.Join(dir, "agent.sock")); err != nil {
				t.Fatal(err)
			}
			err := apply(plan.AgentLinkStep{Dir: dir, Prefer: "agent-local.sock"})
			if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "agent.sock")) {
				t.Errorf("%s: err = %v", name, err)
			}
			if names := dirNames(t, dir); !slices.Equal(names, []string{"agent-aaaaaa.sock", "agent-local.sock", "agent.sock"}) {
				t.Errorf("%s: la carpeta cambió: %v", name, names)
			}
		}
	})

	t.Run("nada fuera de la carpeta cambia, ni lo que no es un socket", func(t *testing.T) {
		base := agentLinkDir(t)
		dir := filepath.Join(base, "p")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		deadSocket(t, base, "agent-dddddd.sock")
		// Un enlace con nombre de publicación hacia un socket de afuera.
		if err := os.Symlink("../agent-dddddd.sock", filepath.Join(dir, "agent-eeeeee.sock")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "agent-notas.sock"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		deadSocket(t, dir, "otro.sock")
		if err := apply(plan.AgentLinkStep{Dir: dir}); err != nil {
			t.Fatal(err)
		}
		if names := dirNames(t, dir); !slices.Equal(names, []string{"agent-eeeeee.sock", "agent-notas.sock", "otro.sock"}) {
			t.Errorf("la carpeta tiene %v", names)
		}
		if names := dirNames(t, base); !slices.Equal(names, []string{"agent-dddddd.sock", "p"}) {
			t.Errorf("afuera quedó %v", names)
		}
	})

	t.Run("la carpeta no puede ser un enlace, y puede faltar si no se publica", func(t *testing.T) {
		base := agentLinkDir(t)
		if err := os.Symlink(t.TempDir(), filepath.Join(base, "p")); err != nil {
			t.Fatal(err)
		}
		if err := apply(plan.AgentLinkStep{Dir: filepath.Join(base, "p")}); err == nil {
			t.Error("una carpeta que es un enlace debía rechazarse")
		}
		if err := apply(plan.AgentLinkStep{Dir: filepath.Join(base, "falta")}); err != nil {
			t.Errorf("limpiar una carpeta que falta no es un error: %v", err)
		}
		if err := apply(plan.AgentLinkStep{Dir: filepath.Join(base, "falta"), Prefer: "agent-local.sock"}); err == nil {
			t.Error("publicar en una carpeta que falta debía fallar")
		}
	})

	t.Run("una ruta de más de 107 bytes no impide limpiar", func(t *testing.T) {
		base := agentLinkDir(t)
		liveSocket(t, base, "agent-aaaaaa.sock", 0)
		long := filepath.Join(base, strings.Repeat("l", 90))
		if err := os.Mkdir(long, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(base, "agent-aaaaaa.sock"), filepath.Join(long, "agent-aaaaaa.sock")); err != nil {
			t.Fatal(err)
		}
		if err := apply(plan.AgentLinkStep{Dir: long}); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.Readlink(filepath.Join(long, "agent.sock")); got != "agent-aaaaaa.sock" {
			t.Errorf("agent.sock -> %q", got)
		}
	})
}

// Un plan que arranca y publica el agente persistente: al revertir, lo detiene
// y devuelve el selector a la publicación ajena; sin fallos, queda.
func TestPersistentAgentPlanRevertAndKeep(t *testing.T) {
	ctx := context.Background()
	dir := agentLinkDir(t)
	sock := filepath.Join(dir, "agent-local.sock")
	liveSocket(t, dir, "agent-aaaaaa.sock", time.Minute)
	if err := os.Symlink("agent-aaaaaa.sock", filepath.Join(dir, "agent.sock")); err != nil {
		t.Fatal(err)
	}
	p := plan.Plan{Steps: []plan.Step{
		plan.AgentStopStep{SocketPath: sock, ByPID: true},
		plan.AgentStartStep{SocketPath: sock},
		plan.AgentReadyStep{SocketPath: sock},
		plan.AgentLinkStep{Dir: dir, Prefer: "agent-local.sock"},
	}}
	failing := plan.Plan{Steps: append(slices.Clone(p.Steps), plan.MkdirStep{Path: "/dev/null/x"})}
	if err := NewExecutor().Apply(ctx, failing); err == nil {
		t.Fatal("el plan debía fallar")
	}
	if names := dirNames(t, dir); !slices.Equal(names, []string{"agent-aaaaaa.sock", "agent.sock"}) {
		t.Errorf("al revertir quedó %v", names)
	}
	if got, _ := os.Readlink(filepath.Join(dir, "agent.sock")); got != "agent-aaaaaa.sock" {
		t.Errorf("al revertir agent.sock -> %q", got)
	}

	if err := NewExecutor().Apply(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sshagent.StopBySocket(context.Background(), sock) })
	ready := func() bool {
		ok, err := AgentIsReady(ctx, sock)
		return ok && err == nil
	}
	if !ready() {
		t.Fatal("el agente debía quedar listo después del plan")
	}
	// Otra ejecución lo detiene solo con ByPID.
	stop := func(byPID bool) {
		if err := NewExecutor().Apply(ctx, plan.Plan{Steps: []plan.Step{plan.AgentStopStep{SocketPath: sock, ByPID: byPID}}}); err != nil {
			t.Fatal(err)
		}
	}
	if stop(false); !ready() {
		t.Fatal("sin ByPID no se detiene un agente de otra ejecución")
	}
	if stop(true); AgentIsAlive(ctx, sock) {
		t.Fatal("con ByPID debía detenerse")
	}
}

// attachMark quita la marca aleatoria de cada attach (docker.AttachIDEnv) de
// los argumentos anotados, como una línea por argumento o en una sola línea.
var attachMark = regexp.MustCompile(`-e[ \n]YOBY_ATTACH_ID=[0-9a-f]{24}[ \n]`)

func TestDockerStopAndNetworkSteps(t *testing.T) {
	dir := t.TempDir()
	// Un docker falso que anota sus argumentos y responde a `network ls` con
	// FAKE_NETWORKS.
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_LOG"
case "$1 $2" in
  "network ls") printf '%b' "$FAKE_NETWORKS" ;;
  "network rm") [ -z "$FAKE_RM_FAIL" ] || { echo "Error response from daemon: error while removing network: network yoby-1-ws_default id n1 has active endpoints" >&2; exit 1; } ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	run := func(t *testing.T, step plan.Step, networks string) ([]string, error) {
		t.Helper()
		log := filepath.Join(t.TempDir(), "log")
		t.Setenv("FAKE_LOG", log)
		t.Setenv("FAKE_NETWORKS", networks)
		err := NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{step}})
		raw, readErr := os.ReadFile(log)
		if readErr != nil {
			t.Fatal(readErr)
		}
		return strings.Split(strings.TrimSpace(string(raw)), "\n"), err
	}
	network := plan.NetworkRemoveStep{Project: "yoby-1-ws"}
	const ls = `network ls --no-trunc --filter name=yoby-1-ws_default --filter label=com.docker.compose.project=yoby-1-ws --format {{.ID}}	{{.Name}}`

	t.Run("detener", func(t *testing.T) {
		got, err := run(t, plan.ContainerStopStep{Container: "cid"}, "")
		if err != nil || !slices.Equal(got, []string{"stop -- cid"}) {
			t.Fatalf("docker = %q, %v", got, err)
		}
	})
	t.Run("red del proyecto", func(t *testing.T) {
		// El filtro de Docker es por subcadena: solo cuenta el nombre exacto.
		got, err := run(t, network, `n0\tx-yoby-1-ws_default\nn1\tyoby-1-ws_default\n`)
		if err != nil || !slices.Equal(got, []string{ls, "network rm n1"}) {
			t.Fatalf("docker = %q, %v", got, err)
		}
	})
	t.Run("red ausente o ajena", func(t *testing.T) {
		got, err := run(t, network, "")
		if err != nil || !slices.Equal(got, []string{ls}) {
			t.Fatalf("docker = %q, %v", got, err)
		}
	})
	t.Run("red en uso", func(t *testing.T) {
		t.Setenv("FAKE_RM_FAIL", "1")
		if _, err := run(t, network, `n1\tyoby-1-ws_default\n`); err == nil || !strings.Contains(err.Error(), "yoby-1-ws_default") {
			t.Fatalf("error = %v", err)
		}
	})
}

// ADR-0033: borrar la carpeta de un workspace no toca nada de afuera.
func TestDiscardDirStep(t *testing.T) {
	setup := func(t *testing.T) (root, outside string) {
		t.Helper()
		base := t.TempDir()
		root, outside = filepath.Join(base, "workspaces"), filepath.Join(base, "user")
		for path, content := range map[string]string{
			filepath.Join(root, "ws", "repositories", "api", "a.txt"): "a",
			filepath.Join(root, "ws", "sandbox", "x", "y"):            "y",
			filepath.Join(root, "otro", "z"):                          "z",
			filepath.Join(outside, "perfil", "p"):                     "p",
		} {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return root, outside
	}
	discard := func(ctx context.Context, root string) error {
		return NewExecutor().Apply(ctx, plan.Plan{Steps: []plan.Step{plan.DiscardDirStep{Root: root, Name: "ws", Aside: ".deleting-ws"}}})
	}
	// intact exige que solo quede lo ajeno al workspace, más extra.
	intact := func(t *testing.T, root, outside string, extra ...string) {
		t.Helper()
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		want := append(slices.Clone(extra), "otro")
		slices.Sort(want)
		if !slices.Equal(names, want) {
			t.Errorf("workspaces/ = %q, esperaba %q", names, want)
		}
		for _, p := range []string{filepath.Join(root, "otro", "z"), filepath.Join(outside, "perfil", "p")} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("no debía tocar %s: %v", p, err)
			}
		}
	}
	ctx := context.Background()

	t.Run("con enlaces hacia afuera y carpetas de solo lectura", func(t *testing.T) {
		root, outside := setup(t)
		sandbox := filepath.Join(root, "ws", "sandbox")
		for link, target := range map[string]string{"carpeta": outside, "archivo": filepath.Join(outside, "perfil", "p"), "roto": "/no/existe"} {
			if err := os.Symlink(target, filepath.Join(sandbox, link)); err != nil {
				t.Fatal(err)
			}
		}
		for name, mode := range map[string]os.FileMode{"lectura": 0o555, "nada": 0o000} {
			d := filepath.Join(sandbox, name)
			if err := os.MkdirAll(filepath.Join(d, "dentro"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "dentro", "f"), nil, 0o400); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{filepath.Join(d, "dentro"), d} {
				if err := os.Chmod(p, mode); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := discard(ctx, root); err != nil {
			t.Fatal(err)
		}
		intact(t, root, outside)
	})

	t.Run("con restos de un borrado cortado, y repetido", func(t *testing.T) {
		root, outside := setup(t)
		if err := os.MkdirAll(filepath.Join(root, ".deleting-ws", "repositories", "viejo"), 0o755); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := discard(ctx, root); err != nil {
				t.Fatal(err)
			}
			intact(t, root, outside)
		}
		if err := discard(ctx, filepath.Join(root, "no-existe")); err != nil {
			t.Fatalf("sin la raíz: %v", err)
		}
	})

	t.Run("un enlace en el lugar reservado se rechaza sin tocar nada", func(t *testing.T) {
		root, outside := setup(t)
		link := filepath.Join(root, ".deleting-ws")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if err := discard(ctx, root); err == nil || !strings.Contains(err.Error(), link) {
			t.Fatalf("error = %v", err)
		}
		intact(t, root, outside, ".deleting-ws", "ws")
		if _, err := os.Stat(filepath.Join(root, "ws", "repositories", "api", "a.txt")); err != nil {
			t.Errorf("la carpeta del workspace debía seguir entera: %v", err)
		}
	})

	t.Run("cancelado antes de empezar", func(t *testing.T) {
		root, outside := setup(t)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if err := discard(cancelled, root); err == nil {
			t.Fatal("debía fallar")
		}
		intact(t, root, outside, "ws")
	})

	t.Run("un archivo que no se puede borrar", func(t *testing.T) {
		root, outside := setup(t)
		real := discardUnlink
		t.Cleanup(func() { discardUnlink = real })
		discardUnlink = func(dirfd int, name string) error {
			if name == "a.txt" {
				return syscall.EPERM
			}
			return real(dirfd, name)
		}
		stuck := filepath.Join(root, ".deleting-ws", "repositories", "api", "a.txt")
		if err := discard(ctx, root); !errors.Is(err, syscall.EPERM) || !strings.Contains(err.Error(), stuck) {
			t.Fatalf("error = %v, esperaba la ruta %s", err, stuck)
		}
		// Lo que queda está apartado: no hay una carpeta a medio borrar.
		intact(t, root, outside, ".deleting-ws")
		discardUnlink = real
		if err := discard(ctx, root); err != nil {
			t.Fatal(err)
		}
		intact(t, root, outside)
	})
}

// ADR-0046: con Rel, la carpeta que contiene lo que se borra se recorre
// anclada: un enlace en el camino, que el contenedor puede poner, se rechaza
// sin borrar nada afuera.
func TestDiscardDirStepAnchored(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	discard := func() error {
		return NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{
			plan.DiscardDirStep{Root: root, Rel: "workspaces/api/worktrees/fix", Name: "web", Aside: ".deleting-web"},
		}})
	}
	// Normal: borra web y deja lo demás.
	writeTestFile(filepath.Join(root, "workspaces/api/worktrees/fix/web/a.txt"))
	writeTestFile(filepath.Join(root, "workspaces/api/worktrees/fix/api/b.txt"))
	if err := discard(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "workspaces/api/worktrees/fix/web")); !os.IsNotExist(err) {
		t.Errorf("quedó web: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspaces/api/worktrees/fix/api/b.txt")); err != nil {
		t.Errorf("se borró api: %v", err)
	}
	// La carpeta del worktree reemplazada por un enlace hacia afuera.
	writeTestFile(filepath.Join(outside, "web", "ajeno.txt"))
	if err := os.RemoveAll(filepath.Join(root, "workspaces/api/worktrees/fix")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "workspaces/api/worktrees/fix")); err != nil {
		t.Fatal(err)
	}
	if err := discard(); err == nil || !strings.Contains(err.Error(), "no es una carpeta real") {
		t.Fatalf("con un enlace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "web", "ajeno.txt")); err != nil {
		t.Errorf("borró afuera: %v", err)
	}
	// Sin la carpeta: nada que hacer.
	if err := os.Remove(filepath.Join(root, "workspaces/api/worktrees/fix")); err != nil {
		t.Fatal(err)
	}
	if err := discard(); err != nil {
		t.Errorf("sin la carpeta: %v", err)
	}
}
