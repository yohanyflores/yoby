package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWorkspaceCreateSIGTERMRunsCleanupAndStopsAgent(t *testing.T) {
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "yoby")

	modRoot := findModuleRoot(t)
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/yoby")
	buildCmd.Dir = modRoot
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("falló la compilación del binario yoby: %v\n%s", err, out)
	}

	workDir := t.TempDir()
	xdgDir := filepath.Join(workDir, "xdg")
	homeDir := filepath.Join(workDir, "home")
	sshDir := filepath.Join(homeDir, ".ssh")
	tmpDir := filepath.Join(workDir, "tmp")
	for _, d := range []string{xdgDir, sshDir, tmpDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	shortBase, err := os.MkdirTemp("", "yb-sig-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortBase) })
	shortRoot := filepath.Join(shortBase, "r")

	gitCfgPath := filepath.Join(workDir, "gitconfig")
	gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
	if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	keyPath := filepath.Join(sshDir, "cliente")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-C", "cliente", "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen falló: %v\n%s", err, out)
	}

	// Fake ssh en binDir (primero en PATH) que duerme durante el clonado para
	// interceptar con SIGTERM sin usar el protocolo ext:: ni GIT_ALLOW_PROTOCOL.
	fakeSSHPath := filepath.Join(binDir, "ssh")
	if err := os.WriteFile(fakeSSHPath, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	baseEnv := []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + homeDir,
		"XDG_CONFIG_HOME=" + xdgDir,
		"GIT_CONFIG_GLOBAL=" + gitCfgPath,
		"GIT_CONFIG_NOSYSTEM=1",
		"TMPDIR=" + tmpDir,
	}

	runYoby := func(args ...string) {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Env = baseEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("yoby %v falló: %v\n%s", args, err, out)
		}
	}

	runYoby("init")
	runYoby("target", "add", "laptop", "--root", shortRoot, "--this-machine")
	runYoby("identity", "add", "cliente", "--key", "~/.ssh/cliente")

	// Proyecto con un repositorio SSH servido por el ssh falso que duerme para
	// interceptar con SIGTERM durante el clonado.
	projDir := filepath.Join(xdgDir, "yoby", "catalog", "projects", "lento")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projToml := "id = \"lento\"\nidentities = [\"cliente\"]\n\n[[repositories]]\nname = \"api\"\nurl = \"ssh://git@127.0.0.1/lento.git\"\n"
	if err := os.WriteFile(filepath.Join(projDir, "project.toml"), []byte(projToml), 0o644); err != nil {
		t.Fatal(err)
	}

	wsCmd := exec.Command(binPath, "workspace", "create", "ws-sig", "--project", "lento")
	wsCmd.Env = baseEnv
	if err := wsCmd.Start(); err != nil {
		t.Fatalf("no se pudo lanzar yoby workspace create: %v", err)
	}

	agentLocalSock := filepath.Join(shortRoot, "user", "identities", "cliente", "agent", "agent-local.sock")
	agentSock := filepath.Join(shortRoot, "user", "identities", "cliente", "agent", "agent.sock")
	wsDir := filepath.Join(shortRoot, "workspaces", "ws-sig")

	// Esperar a que el agente haya arrancado y la carpeta del workspace exista (ya está en git clone),
	// capturando el PID real del proceso ssh-agent antes de enviar SIGTERM.
	deadline := time.Now().Add(5 * time.Second)
	agentPID := 0
	started := false
	for time.Now().Before(deadline) {
		if _, err1 := os.Lstat(agentSock); err1 == nil {
			if _, err2 := os.Stat(wsDir); err2 == nil {
				if pid := findPIDByCmdline(agentLocalSock); pid > 0 {
					agentPID = pid
					started = true
					break
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !started {
		_ = wsCmd.Process.Kill()
		_ = wsCmd.Wait()
		t.Fatal("el comando no alcanzó la fase de clonado (o no se encontró el PID de ssh-agent) a tiempo")
	}

	// Enviar SIGTERM y esperar a que termine limpiamente (máx. 5s).
	if err := wsCmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("no se pudo enviar SIGTERM: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- wsCmd.Wait() }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("esperaba salida con error tras SIGTERM")
		}
	case <-time.After(5 * time.Second):
		_ = wsCmd.Process.Kill()
		<-done
		t.Fatal("yoby no terminó a tiempo tras SIGTERM")
	}

	// Verificar limpieza completa: proceso ssh-agent terminado (ESRCH), sockets borrados,
	// carpeta del workspace eliminada y sin /tmp/yoby-ssh-*.
	if killErr := syscall.Kill(agentPID, 0); !errors.Is(killErr, syscall.ESRCH) {
		t.Errorf("el proceso ssh-agent %d sigue vivo tras SIGTERM (kill 0 = %v)", agentPID, killErr)
	}
	if _, err := os.Lstat(agentSock); !os.IsNotExist(err) {
		t.Errorf("agent.sock no fue eliminado tras SIGTERM (stat=%v)", err)
	}
	if _, err := os.Lstat(agentLocalSock); !os.IsNotExist(err) {
		t.Errorf("agent-local.sock no fue eliminado tras SIGTERM (stat=%v)", err)
	}
	if _, err := os.Stat(wsDir); !os.IsNotExist(err) {
		t.Errorf("la carpeta del workspace %s quedó a medias tras SIGTERM", wsDir)
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "yoby-ssh-") {
			t.Errorf("quedó directorio temporal %s sin borrar en TMPDIR", filepath.Join(tmpDir, e.Name()))
		}
	}
	if _, err := os.Stat(filepath.Join(xdgDir, "yoby", "catalog", "workspaces", "ws-sig.toml")); !os.IsNotExist(err) {
		t.Errorf("workspaces/ws-sig.toml no debe existir tras SIGTERM")
	}

	// Además, verificar que no quedó un ssh-agent huérfano del test.
	t.Cleanup(func() {
		_ = exec.Command("pkill", "-f", fmt.Sprintf("[%s]%s", shortBase[0:1], shortBase[1:])).Run()
	})
}

func findPIDByCmdline(substr string) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	needle := []byte(substr)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if bytes.Contains(cmdline, needle) {
			return pid
		}
	}
	return 0
}
