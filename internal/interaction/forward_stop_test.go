package interaction

import (
	"bytes"
	"errors"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeSocatEnv hace que el binario de los tests se quede esperando, con la
// línea de comandos de un puente (argv[0] = socat).
const fakeSocatEnv = "YOBY_TEST_FAKE_SOCAT"

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeSocatEnv); mode != "" {
		if mode == "ignore" {
			signal.Ignore(syscall.SIGTERM)
		}
		// Avisa por el descriptor 3 que ya está listo para recibir señales.
		_ = os.NewFile(3, "listo").Close()
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// startFakeBridge arranca un proceso líder de su grupo cuya línea de comandos
// es exactamente la del puente b.
func startFakeBridge(t *testing.T, args []string) (*exec.Cmd, <-chan struct{}) {
	return startFakeBridgeMode(t, args, "1")
}

func startFakeBridgeMode(t *testing.T, args []string, mode string) (*exec.Cmd, <-chan struct{}) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Args = args
	cmd.Env = append(os.Environ(), fakeSocatEnv+"="+mode)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	ready, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	cmd.ExtraFiles = []*os.File{w}
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
	})
	// EOF: el hijo cerró su extremo, con las señales ya configuradas.
	_ = ready.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.ReadAll(ready); err != nil {
		t.Fatalf("el puente falso no quedó listo: %v", err)
	}
	want := strings.Join(args, "\x00") + "\x00"
	if got, _ := os.ReadFile("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/cmdline"); string(got) != want {
		t.Fatalf("línea de comandos del puente falso = %q", got)
	}
	return cmd, done
}

// runStop corre la orden de detención con el sh del sistema.
func runStop(t *testing.T, args []string) (int, string) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), stderr.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, stderr.String()
}

// TestStopScript corre el guion de detención sobre procesos reales: detiene
// el grupo de un puente con su firma exacta, deja un proceso cuya línea de
// comandos ya no es la esperada, y si kill falla lo dice y termina con 1.
func TestStopScript(t *testing.T) {
	ip := netip.MustParseAddr(containerIP)
	b := Bridge{Port: 5173, Bind: ip, Target: netip.MustParseAddr("127.0.0.1")}

	t.Run("detiene el puente con su firma", func(t *testing.T) {
		cmd, done := startFakeBridge(t, b.Args())
		b := b
		b.PID = cmd.Process.Pid
		if code, stderr := runStop(t, StopBridgesArgs([]Bridge{b})); code != 0 {
			t.Fatalf("código %d: %s", code, stderr)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("el puente sigue vivo")
		}
	})

	t.Run("deja un proceso con otra línea de comandos", func(t *testing.T) {
		// El PID ahora es de un socat del usuario hacia otro destino.
		user := []string{"socat", "TCP-LISTEN:5173,bind=127.0.0.1,fork,reuseaddr", "TCP:127.0.0.1:3000"}
		cmd, done := startFakeBridge(t, user)
		b := b
		b.PID = cmd.Process.Pid
		if code, stderr := runStop(t, StopBridgesArgs([]Bridge{b})); code != 0 {
			t.Fatalf("código %d: %s", code, stderr)
		}
		select {
		case <-done:
			t.Fatal("se detuvo un proceso que no es el puente")
		case <-time.After(300 * time.Millisecond):
		}
	})

	t.Run("continúa un puente suspendido", func(t *testing.T) {
		cmd, done := startFakeBridge(t, b.Args())
		if err := syscall.Kill(cmd.Process.Pid, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		b := b
		b.PID = cmd.Process.Pid
		if code, stderr := runStop(t, StopBridgesArgs([]Bridge{b})); code != 0 {
			t.Fatalf("código %d: %s", code, stderr)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("el puente suspendido sigue vivo")
		}
	})

	t.Run("avisa si no termina", func(t *testing.T) {
		cmd, _ := startFakeBridgeMode(t, b.Args(), "ignore")
		b := b
		b.PID = cmd.Process.Pid
		code, stderr := runStop(t, StopBridgesArgs([]Bridge{b}))
		if code != 1 || !strings.Contains(stderr, "no terminó") {
			t.Fatalf("código %d, stderr %q", code, stderr)
		}
	})

	t.Run("avisa si no lo puede detener", func(t *testing.T) {
		cmd, _ := startFakeBridge(t, b.Args())
		b := b
		b.PID = cmd.Process.Pid
		args := StopBridgesArgs([]Bridge{b})
		// Un kill que falla, como con un proceso de otro usuario.
		args[2] = "kill() { return 1; }\n" + args[2]
		code, stderr := runStop(t, args)
		if code != 1 || !strings.Contains(stderr, "no se pudo detener el puente") {
			t.Fatalf("código %d, stderr %q", code, stderr)
		}
	})
}
