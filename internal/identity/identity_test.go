package identity_test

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

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/sshagent"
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

func TestSSHConfigContentAndGitEnv(t *testing.T) {
	cfg := identity.SSHConfigContent("/tmp/root/user/identities/cliente/agent/agent.sock", "/home/ana")
	for _, want := range []string{
		"Host *",
		"IdentityFile none",
		`IdentityAgent "/tmp/root/user/identities/cliente/agent/agent.sock"`,
		`UserKnownHostsFile "/home/ana/.ssh/known_hosts" "/home/ana/.ssh/known_hosts2"`,
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("SSHConfigContent no contiene %q:\n%s", want, cfg)
		}
	}

	env := identity.GitSSHEnv("/tmp/yoby ssh/config", "/tmp/agent.sock")
	if env["GIT_SSH_COMMAND"] != "ssh -F '/tmp/yoby ssh/config'" {
		t.Errorf("GIT_SSH_COMMAND = %q", env["GIT_SSH_COMMAND"])
	}
	if env["SSH_AUTH_SOCK"] != "/tmp/agent.sock" {
		t.Errorf("SSH_AUTH_SOCK = %q", env["SSH_AUTH_SOCK"])
	}
}

func TestPreflightValidations(t *testing.T) {
	t.Run("perfil sin llaves en local.toml devuelve ErrNoKeys", func(t *testing.T) {
		id, _ := catalog.ParseID("cliente")
		localCfg := config.LocalConfig{Exists: true, Identities: map[string]config.LocalIdentity{}}

		_, err := identity.ResolveKeys(id, localCfg, "/home/ana")
		if !errors.Is(err, identity.ErrNoKeys) {
			t.Fatalf("esperaba ErrNoKeys, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), "cliente") {
			t.Errorf("el error %q debe mencionar cliente", err.Error())
		}
	})

	t.Run("raíz demasiado larga rechaza cuando agent-local.sock supera 107 bytes aunque agent.sock no", func(t *testing.T) {
		// len("/agent-local.sock") == 17, len("/agent.sock") == 11.
		// Con len(agentDir) == 92: agent-local.sock mide 109 (> 107), agent.sock mide 103 (<= 107).
		agentDir := "/" + strings.Repeat("a", 91)
		sockPath, linkPath := identity.AgentPaths(agentDir)
		if len(linkPath) > identity.MaxUnixSocketPathLen {
			t.Fatalf("precondición inválida: len(linkPath)=%d", len(linkPath))
		}
		if len(sockPath) <= identity.MaxUnixSocketPathLen {
			t.Fatalf("precondición inválida: len(sockPath)=%d", len(sockPath))
		}

		_, _, err := identity.ValidateSocketPath(agentDir)
		if !errors.Is(err, identity.ErrSocketPathTooLong) {
			t.Fatalf("esperaba ErrSocketPathTooLong, obtuvo: %v", err)
		}
		if !strings.Contains(err.Error(), sockPath) || !strings.Contains(err.Error(), "root") {
			t.Errorf("el error %q debe indicar la ruta y sugerir configurar root", err.Error())
		}
	})
}

func TestIdentityAgentScenarios(t *testing.T) {
	ctx := context.Background()

	t.Run("agente con las llaves del perfil, enlace relativo y limpieza al terminar", func(t *testing.T) {
		base, err := os.MkdirTemp("", "yoby-id-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(base) })

		agentDir := filepath.Join(base, "agent")
		sshTmpDir := filepath.Join(base, "ssh-cfg")
		keyPath := generateTestKey(t, base, "cliente", "")

		res, err := identity.BuildAgentPlan(identity.AgentPlanInput{
			AgentDir:     agentDir,
			AgentAlive:   false,
			Keys:         []string{keyPath},
			SSHConfigDir: sshTmpDir,
			HomeDir:      base,
		})
		if err != nil {
			t.Fatalf("BuildAgentPlan falló: %v", err)
		}

		// Sonda que corre durante Apply (mientras el agente está vivo) para verificar:
		// 1. El agente tiene únicamente la llave del perfil (`cliente`).
		// 2. agent.sock es un enlace simbólico relativo (`agent-local.sock`).
		// 3. Se captura el PID real del ssh-agent para confirmar después que el proceso murió.
		probeOut := filepath.Join(base, "probe-ok.txt")
		probeScript := writeAgentProbeScript(t, base, "probe-ok.sh", res.SocketPath, probeOut, 0)
		// Crear un repo bare local para que git clone termine bien al usar el script en un paso previo:
		// ejecutamos el clonado contra ssh:// con GIT_SSH_COMMAND apuntando a la sonda que inspecciona
		// el agente y después ejecuta el error controlado (ver subtest siguiente), o comprobamos aquí
		// inspeccionando el agente mientras corre antes de que AlwaysSteps lo detenga.
		env := map[string]string{
			"GIT_SSH_COMMAND": probeScript,
			"SSH_AUTH_SOCK":   res.LinkPath,
		}
		res.Plan.Add(plan.GitCloneStep{
			URL: "ssh://git@127.0.0.1/inspect.git",
			Dir: filepath.Join(base, "dst"),
			Env: env,
		})

		// El git clone falla al salir la sonda sin servir git-upload-pack, lo cual dispara AlwaysSteps.
		_ = local.NewExecutor().Apply(ctx, res.Plan)

		data, err := os.ReadFile(probeOut)
		if err != nil {
			t.Fatalf("la sonda durante Apply no se ejecutó: %v", err)
		}
		observed := parseProbeOutput(string(data))
		if observed.linkTarget != "agent-local.sock" {
			t.Errorf("readlink(agent.sock) = %q, esperaba enlace relativo %q", observed.linkTarget, "agent-local.sock")
		}
		if len(observed.keys) != 1 || !strings.Contains(observed.keys[0], "cliente") {
			t.Errorf("llaves en el agente durante el comando = %v, esperaba únicamente 'cliente'", observed.keys)
		}
		if observed.pid <= 0 {
			t.Fatalf("no se pudo observar el PID del ssh-agent durante el comando (salida=%q)", string(data))
		}
		if killErr := syscall.Kill(observed.pid, 0); !errors.Is(killErr, syscall.ESRCH) {
			t.Errorf("el proceso ssh-agent %d sigue vivo al terminar (kill 0 = %v)", observed.pid, killErr)
		}
		if local.AgentIsAlive(ctx, res.LinkPath) || local.AgentIsAlive(ctx, res.SocketPath) {
			t.Errorf("el agente temporal debía detenerse al terminar")
		}
		if _, statErr := os.Lstat(res.LinkPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("agent.sock debía borrarse al terminar")
		}
		if _, statErr := os.Stat(sshTmpDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("el directorio temporal del config SSH debía borrarse al terminar")
		}
	})

	t.Run("agente ya iniciado se reutiliza y sigue vivo al terminar", func(t *testing.T) {
		base, err := os.MkdirTemp("", "yoby-id-alive-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(base) })

		agentDir := filepath.Join(base, "agent")
		if err := os.MkdirAll(agentDir, 0o700); err != nil {
			t.Fatal(err)
		}
		sockPath, linkPath := identity.AgentPaths(agentDir)
		pid, err := sshagent.Start(ctx, sockPath, 900)
		if err != nil {
			t.Fatalf("sshagent.Start falló: %v", err)
		}
		t.Cleanup(func() { _ = sshagent.Stop(context.Background(), pid) })
		if err := os.Symlink(identity.LocalSocketName, linkPath); err != nil {
			t.Fatal(err)
		}
		keyPath := generateTestKey(t, base, "cliente", "")
		if err := sshagent.AddKey(ctx, linkPath, keyPath, false); err != nil {
			t.Fatal(err)
		}

		sshTmpDir := filepath.Join(base, "ssh-cfg")
		res, err := identity.BuildAgentPlan(identity.AgentPlanInput{
			AgentDir:     agentDir,
			AgentAlive:   local.AgentIsAlive(ctx, linkPath),
			Keys:         []string{keyPath},
			SSHConfigDir: sshTmpDir,
			HomeDir:      base,
		})
		if err != nil {
			t.Fatalf("BuildAgentPlan falló: %v", err)
		}

		// No debe incluir pasos de start/add/stop del agente.
		for _, s := range append(append([]plan.Step{}, res.Plan.Steps...), res.Plan.AlwaysSteps...) {
			if s.Kind() == plan.KindAgentStart || s.Kind() == plan.KindAgentStop || s.Kind() == plan.KindAgentAddKey {
				t.Errorf("con agente vivo no debe programar %s", s.Kind())
			}
		}

		if err := local.NewExecutor().Apply(ctx, res.Plan); err != nil {
			t.Fatalf("Apply falló: %v", err)
		}
		if !local.AgentIsAlive(ctx, linkPath) {
			t.Errorf("el agente reutilizado debía seguir vivo al terminar")
		}
	})

	t.Run("comando que termina con error detiene el agente temporal y borra sus sockets", func(t *testing.T) {
		base, err := os.MkdirTemp("", "yoby-id-fail-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(base) })

		agentDir := filepath.Join(base, "agent")
		sshTmpDir := filepath.Join(base, "ssh-cfg")
		keyPath := generateTestKey(t, base, "cliente", "")

		res, err := identity.BuildAgentPlan(identity.AgentPlanInput{
			AgentDir:     agentDir,
			AgentAlive:   false,
			Keys:         []string{keyPath},
			SSHConfigDir: sshTmpDir,
			HomeDir:      base,
		})
		if err != nil {
			t.Fatal(err)
		}
		// Capturar el PID del ssh-agent mientras el paso falla para verificar que el proceso muere.
		probeOut := filepath.Join(base, "probe-fail.txt")
		probeScript := writeAgentProbeScript(t, base, "probe-fail.sh", res.SocketPath, probeOut, 1)
		res.Plan.Add(plan.GitCloneStep{
			URL: "ssh://git@127.0.0.1/fallo.git",
			Dir: filepath.Join(base, "dst"),
			Env: map[string]string{
				"GIT_SSH_COMMAND": probeScript,
				"SSH_AUTH_SOCK":   res.LinkPath,
			},
		})

		if err := local.NewExecutor().Apply(ctx, res.Plan); err == nil {
			t.Fatal("esperaba error del clonado fallido")
		}
		data, err := os.ReadFile(probeOut)
		if err != nil {
			t.Fatalf("no se leyó la salida de la sonda: %v", err)
		}
		observed := parseProbeOutput(string(data))
		if observed.pid <= 0 {
			t.Fatalf("no se capturó el PID del ssh-agent en ejecución (salida=%q)", string(data))
		}
		if killErr := syscall.Kill(observed.pid, 0); !errors.Is(killErr, syscall.ESRCH) {
			t.Errorf("el proceso ssh-agent %d debía haber terminado tras el error (kill 0 = %v)", observed.pid, killErr)
		}
		if local.AgentIsAlive(ctx, res.SocketPath) || local.AgentIsAlive(ctx, res.LinkPath) {
			t.Errorf("el agente debía detenerse tras el error")
		}
		if _, statErr := os.Lstat(res.SocketPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("agent-local.sock no debió quedar en disco")
		}
		if _, statErr := os.Lstat(res.LinkPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("agent.sock no debió quedar en disco")
		}
	})

	t.Run("llave con passphrase sin terminal falla rápido indicando passphrase y limpia agente", func(t *testing.T) {
		base, err := os.MkdirTemp("", "yoby-id-pass-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(base) })

		agentDir := filepath.Join(base, "agent")
		sshTmpDir := filepath.Join(base, "ssh-cfg")
		passKey := generateTestKey(t, base, "protegida", "secreto-123")

		res, err := identity.BuildAgentPlan(identity.AgentPlanInput{
			AgentDir:     agentDir,
			AgentAlive:   false,
			Keys:         []string{passKey},
			SSHConfigDir: sshTmpDir,
			HomeDir:      base,
		})
		if err != nil {
			t.Fatal(err)
		}

		err = local.NewExecutor().Apply(ctx, res.Plan)
		if err == nil {
			t.Fatal("esperaba error por llave con passphrase sin terminal")
		}
		if !errors.Is(err, local.ErrPassphraseRequired) || !strings.Contains(strings.ToLower(err.Error()), "passphrase") {
			t.Errorf("esperaba ErrPassphraseRequired mencionando passphrase, obtuvo: %v", err)
		}
		if local.AgentIsAlive(ctx, res.SocketPath) {
			t.Errorf("el agente debía detenerse al fallar la carga de llave")
		}
	})
}

type probeObservation struct {
	pid        int
	linkTarget string
	keys       []string
}

func writeAgentProbeScript(t *testing.T, dir, name, sockPath, outPath string, exitCode int) string {
	t.Helper()
	scriptPath := filepath.Join(dir, name)
	script := "#!/bin/sh\n" +
		"{\n" +
		"  echo \"LINK=$(readlink \"$SSH_AUTH_SOCK\")\"\n" +
		"  for p in /proc/[0-9]*; do\n" +
		"    if tr '\\0' ' ' < \"$p/cmdline\" 2>/dev/null | grep -Fq \"" + sockPath + "\"; then\n" +
		"      echo \"PID=${p#/proc/}\"\n" +
		"    fi\n" +
		"  done\n" +
		"  ssh-add -l | while IFS= read -r line; do\n" +
		"    echo \"KEY=$line\"\n" +
		"  done\n" +
		"} > \"" + outPath + "\"\n" +
		"exit " + strconv.Itoa(exitCode) + "\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

func parseProbeOutput(raw string) probeObservation {
	var obs probeObservation
	for _, line := range strings.Split(raw, "\n") {
		switch {
		case strings.HasPrefix(line, "LINK="):
			obs.linkTarget = strings.TrimPrefix(line, "LINK=")
		case strings.HasPrefix(line, "PID="):
			if pid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PID="))); err == nil && pid > 0 {
				obs.pid = pid
			}
		case strings.HasPrefix(line, "KEY="):
			if k := strings.TrimSpace(strings.TrimPrefix(line, "KEY=")); k != "" {
				obs.keys = append(obs.keys, k)
			}
		}
	}
	return obs
}
