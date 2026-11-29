package identity_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

		// Verificar que el plan incluye enlace simbólico relativo.
		foundRelLink := false
		for _, s := range res.Plan.Steps {
			if sl, ok := s.(plan.SymlinkStep); ok && sl.Target == "agent-local.sock" && sl.Link == res.LinkPath {
				foundRelLink = true
			}
		}
		if !foundRelLink {
			t.Fatalf("el plan no contiene el enlace relativo agent.sock -> agent-local.sock")
		}

		// Ejecutar solo Steps primero para inspeccionar el agente vivo, luego AlwaysSteps.
		execLocal := local.NewExecutor()
		// Para inspeccionar durante la ejecución, verificamos con un plan completo y un paso
		// que falla: en el caso de éxito comprobamos que al terminar el agente se detuvo y limpió.
		if err := execLocal.Apply(ctx, res.Plan); err != nil {
			t.Fatalf("Apply falló: %v", err)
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
		// Agregar un paso fallido después de iniciar el agente.
		res.Plan.Add(plan.GitCloneStep{
			URL: filepath.Join(base, "repo-inexistente.git"),
			Dir: filepath.Join(base, "dst"),
			Env: res.GitEnv,
		})

		if err := local.NewExecutor().Apply(ctx, res.Plan); err == nil {
			t.Fatal("esperaba error del clonado inexistente")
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
