package local

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startFakeForward arranca un proceso cuya línea de comandos tiene un
// argumento `forward`, como un `yoby forward`.
func startFakeForward(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "sleep 30; :", "forward")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	// Start puede volver antes de que el hijo cargue su programa: hasta
	// entonces su línea de comandos está vacía.
	for i := 0; ; i++ {
		data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", cmd.Process.Pid))
		if strings.Contains(string(data), "forward") {
			break
		}
		if i > 2000 {
			t.Fatal("el proceso de prueba no cargó su programa")
		}
		time.Sleep(time.Millisecond)
	}
	return cmd
}

func TestForwardRecords(t *testing.T) {
	if ForwardsDir("") != "" || ForwardsDir("rel") != "" || ForwardsDir("/run/user/1") != "/run/user/1/yoby/forwards" {
		t.Fatal("ForwardsDir")
	}
	dir := filepath.Join(t.TempDir(), "forwards")
	live := startFakeForward(t)
	if err := WriteForwardRecord(dir, "api", ForwardRecord{Port: 5173, Local: 5174, PID: live.Process.Pid, State: ForwardReady}); err != nil {
		t.Fatal(err)
	}
	// De este proceso de test: no es un forward, se descarta y se borra.
	if err := WriteForwardRecord(dir, "api", ForwardRecord{Port: 8000, Local: 8000, PID: os.Getpid(), State: ForwardReady}); err != nil {
		t.Fatal(err)
	}
	// Roto.
	if err := os.WriteFile(filepath.Join(dir, "api", "3000.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "api")); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("carpeta: %v %v", info, err)
	}

	got := ListForwardRecords(dir, "api")
	if len(got) != 1 || got[5173].Local != 5174 || got[5173].State != ForwardReady {
		t.Fatalf("registros = %+v", got)
	}
	for _, gone := range []string{"8000.json", "3000.json"} {
		if _, err := os.Stat(filepath.Join(dir, "api", gone)); !os.IsNotExist(err) {
			t.Errorf("%s quedó: %v", gone, err)
		}
	}
	// El arranque quedó registrado: con otro (un PID reusado), no es el
	// mismo proceso y no recibe la señal.
	rec := got[5173]
	if rec.Start == 0 {
		t.Fatal("sin arranque registrado")
	}
	if err := StopForward(ForwardRecord{Port: 5173, PID: rec.PID, Start: rec.Start + 1}); err != ErrNotForwarding {
		t.Fatalf("StopForward con otro arranque = %v", err)
	}
	// Un proceso ajeno con el mismo argumento pero sin registro propio
	// tampoco.
	other := startFakeForward(t)
	if err := StopForward(ForwardRecord{PID: other.Process.Pid}); err != ErrNotForwarding {
		t.Fatalf("StopForward sin arranque = %v", err)
	}
	// Un nombre de workspace que sale de la carpeta no se usa.
	if WriteForwardRecord(dir, "../x", ForwardRecord{Port: 1, PID: 1}) == nil || len(ListForwardRecords(dir, "..")) != 0 {
		t.Fatal("aceptó un workspace fuera de la carpeta")
	}
	// El mismo puerto de un servicio es otro reenvío (ADR-0049).
	if err := WriteForwardRecord(dir, "api", ForwardRecord{Service: "mi-pg", Port: 5173, Local: 15173, PID: live.Process.Pid, State: ForwardReady}); err != nil {
		t.Fatal(err)
	}
	if svc := ListServiceForwards(dir, "api"); len(svc) != 1 || svc[0].Service != "mi-pg" || svc[0].Local != 15173 {
		t.Fatalf("de servicios = %+v", svc)
	}
	if got := ListForwardRecords(dir, "api"); len(got) != 1 || got[5173].Local != 5174 {
		t.Fatalf("los del workspace = %+v", got)
	}
	if WriteForwardRecord(dir, "api", ForwardRecord{Service: "../x", Port: 1, PID: 1}) == nil || WriteForwardRecord(dir, "api", ForwardRecord{Service: "a_b", Port: 1, PID: 1}) == nil {
		t.Fatal("aceptó un servicio con un nombre inválido")
	}
	RemoveForwardRecord(dir, "api", "mi-pg", 5173, live.Process.Pid)
	if len(ListServiceForwards(dir, "api")) != 0 || len(ListForwardRecords(dir, "api")) != 1 {
		t.Fatal("borrar el del servicio tocó el del workspace")
	}
	// Otro PID no lo borra.
	RemoveForwardRecord(dir, "api", "", 5173, live.Process.Pid+100000)
	if len(ListForwardRecords(dir, "api")) != 1 {
		t.Fatal("borró el registro de otro proceso")
	}

	// Detenerlo: SIGTERM, y el registro se descarta al leer.
	if err := StopForward(rec); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = live.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no terminó con SIGTERM")
	}
	if got := ListForwardRecords(dir, "api"); len(got) != 0 {
		t.Fatalf("quedó un registro muerto: %+v", got)
	}
	if err := StopForward(ForwardRecord{PID: os.Getpid(), Start: procStart(os.Getpid())}); err != ErrNotForwarding {
		t.Fatalf("StopForward de otro proceso = %v", err)
	}
	// Sin carpeta, nada.
	if WriteForwardRecord("", "api", ForwardRecord{Port: 1, PID: 1}) != nil || len(ListForwardRecords("", "api")) != 0 {
		t.Fatal("sin carpeta")
	}
}
