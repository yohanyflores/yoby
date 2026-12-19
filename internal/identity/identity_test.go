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
	cfg := identity.SSHConfigContent("/tmp/root/user/ssh-agents/cliente/agent.sock", "/home/ana")
	for _, want := range []string{
		"Host *",
		"IdentityFile none",
		`IdentityAgent "/tmp/root/user/ssh-agents/cliente/agent.sock"`,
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

// Diseño, decisión 6: el agente del host para un target remoto.
func TestHostAgentPaths(t *testing.T) {
	id, _ := catalog.ParseID("cliente")
	if got := identity.HostAgentBase("/run/user/1000", 1000); got != "/run/user/1000/yoby" {
		t.Errorf("con XDG_RUNTIME_DIR = %s", got)
	}
	for _, runtime := range []string{"", "relativa/run"} {
		if got := identity.HostAgentBase(runtime, 1000); got != "/tmp/yoby-1000" {
			t.Errorf("con XDG_RUNTIME_DIR=%q = %s", runtime, got)
		}
	}
	if got := identity.HostAgentDir("/tmp/yoby-1000", id); got != "/tmp/yoby-1000/agents/cliente" {
		t.Errorf("carpeta del agente = %s", got)
	}

	// Socket del host demasiado largo: la ruta y un XDG_RUNTIME_DIR más
	// corto, sin sugerir otra raíz.
	long := identity.HostAgentDir(identity.HostAgentBase("/run/"+strings.Repeat("x", 90), 1000), id)
	_, _, err := identity.ValidateHostSocketPath(long)
	if !errors.Is(err, identity.ErrSocketPathTooLong) || !strings.Contains(err.Error(), filepath.Join(long, identity.LocalSocketName)) ||
		!strings.Contains(err.Error(), "XDG_RUNTIME_DIR") || strings.Contains(err.Error(), "root") {
		t.Fatalf("err = %v", err)
	}
	if _, err := identity.BuildHostAgentPlan(identity.HostAgentPlanInput{AgentDir: long}); !errors.Is(err, identity.ErrSocketPathTooLong) {
		t.Fatalf("el plan debía validar el socket: %v", err)
	}
}

func TestBuildHostAgentPlan(t *testing.T) {
	base := "/run/user/1000/yoby"
	dir := base + "/agents/cliente"
	socket, link := identity.AgentPaths(dir)

	alive, err := identity.BuildHostAgentPlan(identity.HostAgentPlanInput{Base: base, AgentDir: dir, AgentAlive: true, Keys: []string{"/k"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(alive.Plan.Steps) != 0 || len(alive.Plan.AlwaysSteps) != 0 || alive.LinkPath != link {
		t.Fatalf("un agente vivo se reutiliza sin tocarlo: %+v", alive)
	}

	res, err := identity.BuildHostAgentPlan(identity.HostAgentPlanInput{Base: base, AgentDir: dir, Keys: []string{"/k1", "/k2"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range res.Plan.Steps {
		got = append(got, s.Describe())
	}
	want := []string{
		plan.MkdirStep{Path: base}.Describe(),
		plan.MkdirStep{Path: base + "/agents"}.Describe(),
		plan.MkdirStep{Path: dir}.Describe(),
		plan.RemoveStep{Path: socket}.Describe(),
		plan.RemoveStep{Path: link}.Describe(),
		plan.AgentStartStep{SocketPath: socket}.Describe(),
		plan.SymlinkStep{Target: identity.LocalSocketName, Link: link}.Describe(),
		plan.AgentAddKeyStep{SocketPath: link, KeyPath: "/k1"}.Describe(),
		plan.AgentAddKeyStep{SocketPath: link, KeyPath: "/k2"}.Describe(),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("pasos:\n%s\nesperados:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, s := range res.Plan.Steps {
		if m, ok := s.(plan.MkdirStep); ok && m.Perm != 0o700 {
			t.Errorf("%s con %o", m.Path, m.Perm)
		}
		if st, ok := s.(plan.AgentStartStep); ok && st.LifetimeSeconds != identity.AgentLifetimeSeconds {
			t.Errorf("agente temporal sin -t 900: %+v", st)
		}
	}
	if len(res.Plan.AlwaysSteps) != 1 || res.Plan.AlwaysSteps[0] != (plan.AgentStopStep{SocketPath: socket, LinkPath: link}) {
		t.Fatalf("la detención debía cerrar el plan: %+v", res.Plan.AlwaysSteps)
	}
}

func TestTargetSSHConfig(t *testing.T) {
	path, content, env := identity.TargetSSHConfig("/tmp/yoby-1001/fwd/ab12", "/tmp/yoby-1001/fwd/ab12/agent.sock", "/home/srv")
	if path != "/tmp/yoby-1001/fwd/ab12/config" {
		t.Errorf("ruta = %s", path)
	}
	for _, want := range []string{
		"IdentityFile none",
		`IdentityAgent "/tmp/yoby-1001/fwd/ab12/agent.sock"`,
		`UserKnownHostsFile "/home/srv/.ssh/known_hosts" "/home/srv/.ssh/known_hosts2"`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("falta %q en:\n%s", want, content)
		}
	}
	if env["SSH_AUTH_SOCK"] != "/tmp/yoby-1001/fwd/ab12/agent.sock" || env["GIT_SSH_COMMAND"] != "ssh -F '/tmp/yoby-1001/fwd/ab12/config'" {
		t.Errorf("variables = %v", env)
	}
}
