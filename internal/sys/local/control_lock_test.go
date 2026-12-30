package local

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestControlLockHelper no es un test: es el proceso hijo que toma el
// candado, avisa y espera a que lo maten.
func TestControlLockHelper(t *testing.T) {
	base := os.Getenv("YOBY_CONTROL_HELPER_BASE")
	if base == "" {
		t.Skip("solo como proceso hijo")
	}
	lock, err := AcquireControlLock(base, os.Getuid(), "api-fix")
	if err != nil {
		os.Stdout.WriteString("error " + err.Error() + "\n")
		os.Exit(3)
	}
	defer lock.Release()
	os.Stdout.WriteString("tomado\n")
	time.Sleep(time.Minute)
}

func startControlHelper(t *testing.T, base string, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestControlLockHelper$")
	cmd.Env = append([]string{"YOBY_CONTROL_HELPER_BASE=" + base, "PATH=" + os.Getenv("PATH")}, env...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, _ := bufio.NewReader(out).ReadString('\n')
	if strings.TrimSpace(line) != "tomado" {
		t.Fatalf("el hijo no tomó el candado: %q", line)
	}
	return cmd
}

func TestControlLock(t *testing.T) {
	uid := os.Getuid()
	base := filepath.Join(t.TempDir(), "yoby")

	// Sin candado todavía: nadie lo tiene, y consultar no crea nada.
	if running, err := ControlRunning(base, uid, "api-fix"); err != nil || running {
		t.Fatalf("ControlRunning sin carpeta = %v, %v", running, err)
	}
	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("consultar creó la carpeta: %v", err)
	}

	// Dos procesos de entornos distintos comparten el candado: uno con
	// XDG_RUNTIME_DIR y TMPDIR, el otro sin ellos.
	child := startControlHelper(t, base, "XDG_RUNTIME_DIR="+t.TempDir(), "TMPDIR="+t.TempDir())
	if running, err := ControlRunning(base, uid, "api-fix"); err != nil || !running {
		t.Fatalf("ControlRunning con el hijo vivo = %v, %v", running, err)
	}
	if _, err := AcquireControlLock(base, uid, "api-fix"); !errors.Is(err, ErrControlRunning) {
		t.Fatalf("segundo control = %v, esperaba ErrControlRunning", err)
	}
	other := exec.Command(os.Args[0], "-test.run=^TestControlLockHelper$")
	other.Env = []string{"YOBY_CONTROL_HELPER_BASE=" + base}
	if out, err := other.Output(); err == nil || !strings.Contains(string(out), "ya tiene un control vivo") {
		t.Fatalf("un segundo proceso sin XDG_RUNTIME_DIR tomó el candado: %v %q", err, out)
	}
	// Otro workspace no choca.
	webLock, err := AcquireControlLock(base, uid, "web")
	if err != nil {
		t.Fatal(err)
	}
	webLock.Release()

	// El hijo muere con SIGKILL: el candado queda libre.
	_ = child.Process.Signal(syscall.SIGKILL)
	_ = child.Wait()
	if running, err := ControlRunning(base, uid, "api-fix"); err != nil || running {
		t.Fatalf("ControlRunning tras SIGKILL = %v, %v", running, err)
	}
	lock, err := AcquireControlLock(base, uid, "api-fix")
	if err != nil {
		t.Fatalf("tomar tras SIGKILL: %v", err)
	}
	lock.Release()
	lock.Release()
	if running, _ := ControlRunning(base, uid, "api-fix"); running {
		t.Fatal("Release no soltó el candado")
	}

	info, err := os.Stat(filepath.Join(base, "control"))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("carpeta del control: %v %v", info, err)
	}
}

func TestControlLockRefusesUnsafeDirs(t *testing.T) {
	uid := os.Getuid()
	t.Run("permisos abiertos", func(t *testing.T) {
		base := filepath.Join(t.TempDir(), "yoby")
		if err := os.Mkdir(base, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := AcquireControlLock(base, uid, "api-fix"); err == nil || !strings.Contains(err.Error(), "0700") {
			t.Fatalf("= %v", err)
		}
	})
	t.Run("enlace", func(t *testing.T) {
		dir := t.TempDir()
		real := filepath.Join(dir, "real")
		if err := os.Mkdir(real, 0o700); err != nil {
			t.Fatal(err)
		}
		base := filepath.Join(dir, "yoby")
		if err := os.Symlink(real, base); err != nil {
			t.Fatal(err)
		}
		if _, err := AcquireControlLock(base, uid, "api-fix"); err == nil {
			t.Fatal("aceptó una carpeta enlazada")
		}
	})
	t.Run("nombre inválido", func(t *testing.T) {
		base := filepath.Join(t.TempDir(), "yoby")
		for _, ws := range []string{"", "..", "a/b"} {
			if _, err := AcquireControlLock(base, uid, ws); err == nil {
				t.Errorf("aceptó %q", ws)
			}
		}
	})
	if got := DefaultControlBase(1000); got != "/tmp/yoby-1000" {
		t.Errorf("DefaultControlBase = %q", got)
	}
}
