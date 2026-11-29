package local

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
}
