package sshagent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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
