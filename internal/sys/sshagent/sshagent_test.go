package sshagent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func generateTestKey(t *testing.T, dir, name, passphrase string) string {
	t.Helper()
	keyPath := filepath.Join(dir, name)
	cmd := exec.Command("ssh-keygen", "-t", "ed25519", "-N", passphrase, "-C", name, "-f", keyPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen falló: %v\n%s", err, out)
	}
	return keyPath
}

func TestAgentLifecycleAndKeys(t *testing.T) {
	ctx := context.Background()
	// Usar /tmp directo si t.TempDir() fuera largo para el límite de 107 bytes de sockets Unix.
	sockDir, err := os.MkdirTemp("", "yoby-ag-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	sockPath := filepath.Join(sockDir, "agent-local.sock")
	if IsAlive(ctx, sockPath) {
		t.Fatal("IsAlive debía devolver false antes de iniciar el agente")
	}

	pid, err := Start(ctx, sockPath, 900)
	if err != nil {
		t.Fatalf("Start falló: %v", err)
	}
	t.Cleanup(func() {
		_ = Stop(context.Background(), pid)
	})

	// Sin llaves cargadas, ssh-add -l devuelve salida 1 -> agente vivo.
	if !IsAlive(ctx, sockPath) {
		t.Fatal("IsAlive debía devolver true con el agente recién iniciado sin llaves")
	}

	keyPath := generateTestKey(t, sockDir, "perfil", "")
	if err := AddKey(ctx, sockPath, keyPath, false); err != nil {
		t.Fatalf("AddKey falló: %v", err)
	}

	// Con llaves cargadas, ssh-add -l devuelve salida 0 -> agente vivo y lista la llave.
	if !IsAlive(ctx, sockPath) {
		t.Fatal("IsAlive debía devolver true con llave cargada")
	}
	keys, err := ListKeys(ctx, sockPath)
	if err != nil {
		t.Fatalf("ListKeys falló: %v", err)
	}
	if len(keys) != 1 || !strings.Contains(keys[0], "perfil") {
		t.Fatalf("llaves en el agente = %v, esperaba solo perfil", keys)
	}

	// Llave con passphrase sin terminal debe fallar rápido sin colgarse e indicar passphrase.
	passKey := generateTestKey(t, sockDir, "con-pass", "mi-passphrase-secreta")
	err = AddKey(ctx, sockPath, passKey, false)
	if err == nil {
		t.Fatal("AddKey sin terminal debía fallar con llave con passphrase")
	}
	if !errors.Is(err, ErrPassphraseRequired) {
		t.Errorf("esperaba ErrPassphraseRequired, obtuvo: %v", err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "passphrase") {
		t.Errorf("mensaje %q debe mencionar passphrase", err.Error())
	}

	// R8: llave corrupta no debe reportarse como ErrPassphraseRequired ni mencionar passphrase.
	corruptKey := filepath.Join(sockDir, "corrupta")
	if err := os.WriteFile(corruptKey, []byte("no-es-una-llave-ssh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = AddKey(ctx, sockPath, corruptKey, false)
	if err == nil {
		t.Fatal("AddKey debía fallar con una llave corrupta")
	}
	if errors.Is(err, ErrPassphraseRequired) {
		t.Errorf("una llave corrupta no debe devolverse como ErrPassphraseRequired: %v", err)
	}
	if strings.Contains(strings.ToLower(err.Error()), "passphrase") {
		t.Errorf("una llave corrupta no debe mencionar passphrase: %v", err)
	}

	// Detener el agente y verificar que el proceso murió y ya no responde.
	if err := Stop(ctx, pid); err != nil {
		t.Fatalf("Stop falló: %v", err)
	}
	if IsAlive(ctx, sockPath) {
		t.Error("IsAlive debía devolver false tras Stop")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("el proceso %d sigue vivo tras Stop (kill 0 = %v)", pid, err)
	}
}

// startAgent arranca un agente real en una carpeta corta y lo detiene al final.
func startAgent(t *testing.T, lifetime int) (socket string, pid int) {
	t.Helper()
	dir, err := os.MkdirTemp("", "yoby-ag-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket = filepath.Join(dir, "agent-local.sock")
	pid, err = Start(context.Background(), socket, lifetime)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Stop(context.Background(), pid) })
	return socket, pid
}

func agentCmdline(t *testing.T, pid int) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\x00", " ")
}

func requireGone(t *testing.T, socket string) {
	t.Helper()
	for _, p := range []string{socket, sibling(socket, PIDFileName), sibling(socket, ReadyFileName)} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía quedar %s: %v", p, err)
		}
	}
}

func isReady(t *testing.T, socket string) bool {
	t.Helper()
	ready, err := IsReady(context.Background(), socket)
	if err != nil {
		t.Fatal(err)
	}
	return ready
}

func dead(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func TestStartLifetimeAndReady(t *testing.T) {
	ctx := context.Background()
	socket, pid := startAgent(t, 0)
	if cmd := agentCmdline(t, pid); strings.Contains(cmd, " -t ") {
		t.Errorf("sin vencimiento no lleva -t: %s", cmd)
	}
	if got, ok := readPID(sibling(socket, PIDFileName)); !ok || got != pid {
		t.Errorf("agent.pid = %d, %v; esperaba %d", got, ok, pid)
	}
	if !IsAlive(ctx, socket) || isReady(t, socket) {
		t.Error("un agente recién arrancado responde y todavía no está listo")
	}
	if err := MarkReady(socket); err != nil {
		t.Fatal(err)
	}
	if !isReady(t, socket) {
		t.Error("con agent.ready debía estar listo")
	}
	if err := StopTracked(ctx, socket, pid); err != nil {
		t.Fatal(err)
	}
	if !dead(pid) {
		t.Error("el agente debía terminar")
	}
	requireGone(t, socket)

	// Un agent.ready viejo no vale para el agente siguiente.
	if err := MarkReady(socket); err != nil {
		t.Fatal(err)
	}
	if isReady(t, socket) {
		t.Error("sin agente que responda no está listo")
	}
	temporary, err := Start(ctx, socket, 900)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Stop(context.Background(), temporary) })
	if cmd := agentCmdline(t, temporary); !strings.Contains(cmd, " -t 900") {
		t.Errorf("el temporal debía llevar -t 900: %s", cmd)
	}
	if isReady(t, socket) {
		t.Error("el arranque debía quitar el agent.ready anterior")
	}
	if _, err := Start(ctx, filepath.Join(t.TempDir(), "s"), -1); err == nil {
		t.Error("un tiempo de vida negativo debía rechazarse")
	}
}

func TestStopBySocket(t *testing.T) {
	ctx := context.Background()

	t.Run("detiene el agente que arrancó otro proceso", func(t *testing.T) {
		socket, pid := startAgent(t, 0)
		if err := MarkReady(socket); err != nil {
			t.Fatal(err)
		}
		if err := StopBySocket(ctx, socket); err != nil {
			t.Fatal(err)
		}
		if !dead(pid) {
			t.Error("el agente debía terminar")
		}
		requireGone(t, socket)
	})

	// Un PID que no es el de este agente no se toca: ni otro programa ni el
	// ssh-agent de otro socket.
	t.Run("un PID ajeno o reutilizado no se mata", func(t *testing.T) {
		sleep := exec.Command("sleep", "30")
		if err := sleep.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sleep.Process.Kill(); _ = sleep.Wait() })
		_, otherAgent := startAgent(t, 0)
		for name, pid := range map[string]int{"otro programa": sleep.Process.Pid, "ssh-agent de otro socket": otherAgent} {
			dir := t.TempDir()
			socket := filepath.Join(dir, "agent-local.sock")
			for file, content := range map[string]string{socket: "", sibling(socket, PIDFileName): strconv.Itoa(pid) + "\n", sibling(socket, ReadyFileName): ""} {
				if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// Con el PID de agent.pid y con el que guardó en memoria quien lo arrancó.
			if err := StopTracked(ctx, socket, pid); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			requireGone(t, socket)
			if err := os.WriteFile(sibling(socket, PIDFileName), []byte(strconv.Itoa(pid)), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := StopBySocket(ctx, socket); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if dead(pid) {
				t.Errorf("%s: no debía terminar", name)
			}
			requireGone(t, socket)
		}
	})

	t.Run("sin agent.pid o con uno ilegible solo limpia", func(t *testing.T) {
		for _, content := range []string{"", "no-es-un-pid", "0", "-1", "1"} {
			socket := filepath.Join(t.TempDir(), "agent-local.sock")
			if content != "" {
				if err := os.WriteFile(sibling(socket, PIDFileName), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := StopBySocket(ctx, socket); err != nil {
				t.Errorf("agent.pid %q: %v", content, err)
			}
			requireGone(t, socket)
		}
	})
}

// Un agente que no se pudo comprobar no es un agente muerto.
func TestReadyDistinguishesProbeFailure(t *testing.T) {
	socket, _ := startAgent(t, 0)
	if err := MarkReady(socket); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ready, err := IsReady(ctx, socket); ready || !errors.Is(err, context.Canceled) {
		t.Errorf("con el contexto terminado = %v, %v", ready, err)
	}
	for name, script := range map[string]string{"sin ssh-add": "", "ssh-add que muere": "#!/bin/sh\nkill -9 $$\n", "ssh-add que sale con otro código": "#!/bin/sh\nexit 127\n"} {
		dir := t.TempDir()
		if script != "" {
			if err := os.WriteFile(filepath.Join(dir, "ssh-add"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", dir)
		if ready, err := IsReady(context.Background(), socket); ready || err == nil {
			t.Errorf("%s = %v, %v; esperaba un error", name, ready, err)
		}
	}
}

// fakeSSHAgent pone en el PATH un ssh-agent que anota sus llamadas y sale con 1.
func fakeSSHAgent(t *testing.T) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "llamadas")
	if err := os.WriteFile(filepath.Join(dir, "ssh-agent"), []byte("#!/bin/sh\necho \"$SSH_AGENT_PID $*\" >> "+calls+"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return calls
}

func TestStopWhenAgentKillFails(t *testing.T) {
	ctx := context.Background()

	t.Run("lo termina con SIGKILL", func(t *testing.T) {
		socket, pid := startAgent(t, 0)
		calls := fakeSSHAgent(t)
		if err := StopBySocket(ctx, socket); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(calls); !strings.Contains(string(data), "-k") {
			t.Errorf("debía intentar ssh-agent -k: %q", data)
		}
		if isAgentOf(pid, socket) {
			t.Error("el agente debía terminar")
		}
		requireGone(t, socket)
	})

	t.Run("si no se puede, lo informa y deja con qué reintentar", func(t *testing.T) {
		socket, pid := startAgent(t, 0)
		if err := MarkReady(socket); err != nil {
			t.Fatal(err)
		}
		realPath := os.Getenv("PATH")
		fakeSSHAgent(t)
		prev := killProcess
		killProcess = func(int) error { return errors.New("no permitido") }
		t.Cleanup(func() { killProcess = prev })
		err := StopBySocket(ctx, socket)
		if err == nil || !strings.Contains(err.Error(), "sigue en marcha") || !strings.Contains(err.Error(), "no permitido") {
			t.Fatalf("err = %v", err)
		}
		if got, ok := readPID(sibling(socket, PIDFileName)); !ok || got != pid || !IsAlive(ctx, socket) {
			t.Errorf("debía conservar el PID y el socket: %d, %v", got, ok)
		}
		if isReady(t, socket) {
			t.Error("un agente que se quiso detener no se reutiliza")
		}
		killProcess = prev
		t.Setenv("PATH", realPath)
		if err := StopBySocket(ctx, socket); err != nil {
			t.Fatalf("el reintento: %v", err)
		}
		if isAgentOf(pid, socket) {
			t.Error("el reintento debía terminarlo")
		}
		requireGone(t, socket)
	})
}
