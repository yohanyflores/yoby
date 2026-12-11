package local

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
)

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

	agentDir := filepath.Join(existingRoot, "user", "identities", "cli", "agent")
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
		plan.AgentStopStep{SocketPath: sockPath, LinkPath: linkPath},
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
	if got := dockerCalls(t, dir); !reflect.DeepEqual(got, want) {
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
		plan.MiseLockStep{Image: "localhost/yoby/experience:dev", Dir: lockDir, UID: 1000, GID: 1001},
	)
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(lockDir, ".mise", "mise.lock"))
	if err != nil || !strings.Contains(string(data), "[[tools.jq]]") {
		t.Fatalf("se esperaba el mise.lock en la carpeta temporal: %q, %v", data, err)
	}
	want := "run --rm --pull never --entrypoint mise --user 1000:1001 -e HOME=/tmp -e MISE_TRUSTED_CONFIG_PATHS=/lock -v " +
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

func TestExecutorGitWorktreeAddUndoAndRemove(t *testing.T) {
	ctx := context.Background()
	if _, err := GitCheckRelativeWorktreesSupport(ctx); err != nil {
		t.Skipf("Git del entorno no admite worktrees relativos: %v", err)
	}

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
	got := strings.Split(strings.TrimSpace(string(raw)), "\n")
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
