package local

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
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
// anota cada invocación en <dir>/calls (una por línea). `image inspect`
// falla con FAKE_INSPECT_STDERR si está definido, se queda esperando si
// FAKE_INSPECT_HANG=1, o responde FAKE_IMAGE_ID (o "No such image" si está
// vacío); `image rm` falla con FAKE_RMI_STDERR si está definido; `compose`
// falla si FAKE_COMPOSE_FAIL=1; `exec` sale con FAKE_EXEC_EXIT.
func fakeDockerCalls(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
echo "$*" >> "$FAKE_DOCKER_DIR/calls"
case "$1 $2" in
"image inspect")
  if [ -n "$FAKE_INSPECT_STDERR" ]; then echo "$FAKE_INSPECT_STDERR" >&2; exit 1; fi
  if [ "$FAKE_INSPECT_HANG" = 1 ]; then exec /bin/sleep 5; fi
  if [ -n "$FAKE_IMAGE_ID" ]; then echo "$FAKE_IMAGE_ID"; exit 0; fi
  echo "Error response from daemon: No such image" >&2; exit 1 ;;
"image rm")
  if [ -n "$FAKE_RMI_STDERR" ]; then echo "$FAKE_RMI_STDERR" >&2; exit 1; fi
  echo "Untagged: $3" ;;
esac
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

func composeEnginePlan() plan.Plan {
	var p plan.Plan
	p.Add(
		plan.ContainerRemoveStep{Container: "legacy123"},
		plan.ImageRemoveStep{ImageRef: "vsc-yoby-abc-uid", ImageIDs: []string{"sha256:old"}},
		plan.ComposeUpStep{Project: "yoby-1000-api-fix", File: "/w/.yoby/compose.json", EnvFile: "/w/.yoby/compose.env", ProjectDir: "/w/.yoby", Recreate: true},
	)
	return p
}

func TestExecutorComposeEngineStepsInOrder(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:old")

	if err := NewExecutor().Apply(context.Background(), composeEnginePlan()); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := []string{
		"rm -f legacy123",
		"image inspect --format {{.Id}} vsc-yoby-abc-uid",
		"image rm vsc-yoby-abc-uid",
		"compose -p yoby-1000-api-fix -f /w/.yoby/compose.json --env-file /w/.yoby/compose.env --project-directory /w/.yoby up -d --wait --force-recreate",
	}
	if got := dockerCalls(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("llamadas a docker:\n got  %q\n want %q", got, want)
	}
}

func TestExecutorImageRemoveInUseIsWarning(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:old")
	t.Setenv("FAKE_RMI_STDERR", "Error response from daemon: conflict: unable to delete vsc-yoby-abc-uid (must be forced) - container 19bb87117cf8 is using its referenced image 4f5be9928dcc")

	err := NewExecutor().Apply(context.Background(), composeEnginePlan())
	var warnErr *WarningsError
	if !errors.As(err, &warnErr) {
		t.Fatalf("esperaba *WarningsError, obtuvo %T: %v", err, err)
	}
	if len(warnErr.Warnings) != 1 || !strings.Contains(warnErr.Warnings[0], "otro contenedor la usa") {
		t.Errorf("avisos = %q", warnErr.Warnings)
	}
	calls := dockerCalls(t, dir)
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, "compose ") {
		t.Errorf("compose up debía correr después del aviso; llamadas: %q", calls)
	}
}

// Un fallo no clasificado de `image rm` (otra redacción del daemon, imágenes
// hijas, un error transitorio del almacén) no debe dejar el workspace sin
// contenedor: el contenedor anterior ya se borró, así que compose up corre igual.
func TestExecutorImageRemoveUnknownFailureIsWarning(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:old")
	t.Setenv("FAKE_RMI_STDERR", "Error response from daemon: conflict: unable to delete 4f5be9928dcc (cannot be forced) - image has dependent child images")

	err := NewExecutor().Apply(context.Background(), composeEnginePlan())
	var warnErr *WarningsError
	if !errors.As(err, &warnErr) {
		t.Fatalf("esperaba *WarningsError, obtuvo %T: %v", err, err)
	}
	if len(warnErr.Warnings) != 1 ||
		!strings.Contains(warnErr.Warnings[0], "no se pudo quitar la referencia vsc-yoby-abc-uid") ||
		!strings.Contains(warnErr.Warnings[0], "dependent child images") {
		t.Errorf("el aviso debe nombrar la referencia y el detalle de Docker; avisos = %q", warnErr.Warnings)
	}
	calls := dockerCalls(t, dir)
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, "compose ") {
		t.Errorf("compose up debía correr después del aviso; llamadas: %q", calls)
	}
}

// Con el daemon caído, en cambio, el plan se corta en ImageRemoveStep: compose
// up fallaría igual. Vale para `image inspect` y para `image rm`, y para los
// mensajes del cliente anterior y del 29 (socket inexistente o acceso denegado).
func TestExecutorImageRemoveDockerUnavailableFails(t *testing.T) {
	const (
		oldDown = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"
		v29Down = "failed to connect to the docker API at unix:///var/run/docker.sock; check if the path is correct and if the daemon is running: dial unix /var/run/docker.sock: connect: no such file or directory"
		v29Perm = "permission denied while trying to connect to the docker API at unix:///var/run/docker.sock"
		inspect = "FAKE_INSPECT_STDERR"
		imageRm = "FAKE_RMI_STDERR"
	)
	cases := []struct{ name, env, stderr string }{
		{"rm, cliente anterior", imageRm, oldDown},
		{"rm, socket inexistente (29)", imageRm, v29Down},
		{"inspect, socket inexistente (29)", inspect, v29Down},
		{"inspect, acceso denegado (29)", inspect, v29Perm},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fakeDockerCalls(t)
			t.Setenv("FAKE_IMAGE_ID", "sha256:old")
			t.Setenv(tc.env, tc.stderr)

			err := NewExecutor().Apply(context.Background(), composeEnginePlan())
			if !errors.Is(err, ErrDockerUnavailable) {
				t.Fatalf("esperaba ErrDockerUnavailable, obtuvo %T: %v", err, err)
			}
			var stepErr *StepError
			if !errors.As(err, &stepErr) {
				t.Fatalf("esperaba *StepError, obtuvo %T: %v", err, err)
			}
			if _, ok := stepErr.Step.(plan.ImageRemoveStep); !ok {
				t.Errorf("el plan debía cortarse en ImageRemoveStep; se cortó en %T", stepErr.Step)
			}
			if len(stepErr.Warnings) != 0 {
				t.Errorf("la indisponibilidad no es un aviso; avisos = %q", stepErr.Warnings)
			}
			for _, c := range dockerCalls(t, dir) {
				if strings.HasPrefix(c, "compose ") {
					t.Fatalf("con Docker caído no debe correr compose up; llamadas: %q", dockerCalls(t, dir))
				}
			}
		})
	}
}

func TestExecutorImageRemoveSkipsReassignedRef(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:new")

	err := NewExecutor().Apply(context.Background(), composeEnginePlan())
	var warnErr *WarningsError
	if !errors.As(err, &warnErr) {
		t.Fatalf("esperaba *WarningsError, obtuvo %T: %v", err, err)
	}
	if len(warnErr.Warnings) != 1 || !strings.Contains(warnErr.Warnings[0], "ahora apunta a otra imagen") {
		t.Errorf("avisos = %q", warnErr.Warnings)
	}
	for _, c := range dockerCalls(t, dir) {
		if strings.HasPrefix(c, "image rm") {
			t.Fatalf("con la referencia reasignada no debe ejecutarse image rm; llamadas: %q", dockerCalls(t, dir))
		}
	}
}

func TestExecutorImageRemoveMissingRefIsNoop(t *testing.T) {
	dir := fakeDockerCalls(t)
	if err := NewExecutor().Apply(context.Background(), composeEnginePlan()); err != nil {
		t.Fatalf("una referencia que ya no existe no es error ni aviso: %v", err)
	}
	for _, c := range dockerCalls(t, dir) {
		if strings.HasPrefix(c, "image rm") {
			t.Fatalf("sin referencia no debe ejecutarse image rm; llamadas: %q", dockerCalls(t, dir))
		}
	}
}

// Si la referencia apunta a otro de los IDs observados (otro contenedor
// anterior se creó con ella después de reasignarla), se quita igual.
func TestExecutorImageRemoveAcceptsAnyObservedID(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:second")
	var p plan.Plan
	p.Add(plan.ImageRemoveStep{ImageRef: "vsc-yoby-abc-uid", ImageIDs: []string{"sha256:first", "sha256:second"}})

	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if calls := dockerCalls(t, dir); calls[len(calls)-1] != "image rm vsc-yoby-abc-uid" {
		t.Errorf("debía quitarse la referencia; llamadas: %q", calls)
	}
}

// Un fallo de `image inspect` que no es una ausencia declarada (almacén
// ilegible, plugin de autorización) no puede pasar por "ya no existe": es un
// aviso con el detalle, y compose up corre igual.
func TestExecutorImageRemoveInspectFailureIsWarning(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_INSPECT_STDERR", "Error response from daemon: authorization denied by plugin opa-docker-authz: request rejected")

	err := NewExecutor().Apply(context.Background(), composeEnginePlan())
	var warnErr *WarningsError
	if !errors.As(err, &warnErr) {
		t.Fatalf("esperaba *WarningsError, obtuvo %T: %v", err, err)
	}
	if len(warnErr.Warnings) != 1 ||
		!strings.Contains(warnErr.Warnings[0], "no se pudo quitar la referencia vsc-yoby-abc-uid") ||
		!strings.Contains(warnErr.Warnings[0], "authorization denied by plugin") {
		t.Errorf("avisos = %q", warnErr.Warnings)
	}
	calls := dockerCalls(t, dir)
	for _, c := range calls {
		if strings.HasPrefix(c, "image rm") {
			t.Fatalf("sin saber a qué apunta la referencia no debe ejecutarse image rm; llamadas: %q", calls)
		}
	}
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, "compose ") {
		t.Errorf("compose up debía correr después del aviso; llamadas: %q", calls)
	}
}

// Cancelar durante `image inspect` corta el plan en ese paso, sin tomarlo por
// una referencia ausente.
func TestExecutorImageRemoveCancelledDuringInspect(t *testing.T) {
	dir := fakeDockerCalls(t)
	t.Setenv("FAKE_INSPECT_HANG", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := NewExecutor().Apply(ctx, composeEnginePlan())
	var stepErr *StepError
	if !errors.As(err, &stepErr) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("esperaba *StepError por la cancelación, obtuvo %T: %v", err, err)
	}
	if _, ok := stepErr.Step.(plan.ImageRemoveStep); !ok {
		t.Errorf("el plan debía cortarse en ImageRemoveStep, se cortó en %#v", stepErr.Step)
	}
	for _, c := range dockerCalls(t, dir) {
		if strings.HasPrefix(c, "compose ") || strings.HasPrefix(c, "image rm") {
			t.Fatalf("tras cancelar no debe correr nada más; llamadas: %q", dockerCalls(t, dir))
		}
	}
}

// Si compose up falla después de un aviso de limpieza, el error conserva el
// aviso: el usuario se entera de que la imagen quedó.
func TestExecutorStepErrorKeepsEarlierWarnings(t *testing.T) {
	fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:old")
	t.Setenv("FAKE_RMI_STDERR", "Error response from daemon: conflict: unable to delete vsc-yoby-abc-uid (must be forced) - container 19bb87117cf8 is using its referenced image 4f5be9928dcc")
	t.Setenv("FAKE_COMPOSE_FAIL", "1")

	err := NewExecutor().Apply(context.Background(), composeEnginePlan())
	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("esperaba *StepError, obtuvo %T: %v", err, err)
	}
	if len(stepErr.Warnings) != 1 || !strings.Contains(stepErr.Warnings[0], "otro contenedor la usa") {
		t.Errorf("StepError.Warnings = %q, esperaba el aviso de la imagen conservada", stepErr.Warnings)
	}
}

// Si todos los pasos terminan bien pero falla un AlwaysStep, el CleanupError
// conserva los avisos de los pasos principales.
func TestExecutorCleanupErrorKeepsWarnings(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("como root los permisos de directorio no impiden borrar")
	}
	fakeDockerCalls(t)
	t.Setenv("FAKE_IMAGE_ID", "sha256:new")

	lockedParent := filepath.Join(t.TempDir(), "locked")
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

	p := composeEnginePlan()
	p.AddAlways(plan.RemoveStep{Path: lockedChild})

	err := NewExecutor().Apply(context.Background(), p)
	var cleanErr *CleanupError
	if !errors.As(err, &cleanErr) {
		t.Fatalf("esperaba *CleanupError, obtuvo %T: %v", err, err)
	}
	if len(cleanErr.Warnings) != 1 || !strings.Contains(cleanErr.Warnings[0], "ahora apunta a otra imagen") {
		t.Errorf("CleanupError.Warnings = %q, esperaba el aviso de la referencia reasignada", cleanErr.Warnings)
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

func TestExecutorContainerAttachStep(t *testing.T) {
	dir := fakeDockerCalls(t)
	var p plan.Plan
	p.Add(plan.ContainerAttachStep{Container: "abc123", User: "yoby", WorkDir: "/workspace/repositories/api", SessionName: "api-fix"})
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
