package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
)

// sleeper arranca un proceso que espera, con el entorno env.
func sleeper(t *testing.T, env ...string) (*exec.Cmd, chan error) {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd, done
}

// Cerrar las ventanas de un workspace termina con SIGTERM los procesos que
// yoby lanzó para él (YOBY_WORKSPACE en su entorno); uno que ya no existe no
// es un error, y uno ajeno (un PID reutilizado, otra terminal) queda, con un
// error que se avisa (ADR-0045).
func TestWindowsCloseStepTerminates(t *testing.T) {
	own, done := sleeper(t, "YOBY_WORKSPACE=api")
	other, otherDone := sleeper(t, "YOBY_WORKSPACE=api-fix")
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}

	step := plan.WindowsCloseStep{Workspace: "api", PIDs: []int{own.Process.Pid, other.Process.Pid, gone.Process.Pid}}
	err := NewExecutor().Apply(context.Background(), plan.Plan{Steps: []plan.Step{step}})
	if err == nil || !strings.Contains(err.Error(), "no la abrió yoby para api: quedó abierta") {
		t.Fatalf("Apply: %v", err)
	}
	select {
	case <-done:
		status, ok := own.ProcessState.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
			t.Fatalf("terminó con %v", own.ProcessState)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("el proceso del workspace no terminó")
	}
	select {
	case <-otherDone:
		t.Fatal("terminó el proceso de otro workspace")
	case <-time.After(200 * time.Millisecond):
	}
}

// Los ancestros salen del PPID de cada stat, con un nombre que tiene
// espacios y paréntesis.
func TestAncestorPIDs(t *testing.T) {
	proc := t.TempDir()
	stat := func(pid int, line string) {
		dir := filepath.Join(proc, itoa(pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stat(300, "300 (yoby) S 200 300 300 0")
	stat(200, "200 (zsh (login)) S 100 200 200 0")
	stat(100, "100 (kitty) S 1 100 100 0")
	got := ancestorPIDs(proc, 300)
	if len(got) != 2 || !got[200] || !got[100] {
		t.Fatalf("ancestros = %v", got)
	}
	if socketPID("/run/k/api-fix-100.sock") != 100 || socketPID("/run/k/x.sock") != 0 {
		t.Fatal("socketPID")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
