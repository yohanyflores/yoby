package identity_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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

// agentBase es una carpeta corta, para los sockets Unix, con una llave de
// prueba y la carpeta del agente todavía sin crear.
func agentBase(t *testing.T) (base, agentDir string) {
	t.Helper()
	base, err := os.MkdirTemp("", "yoby-id-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	agentDir = filepath.Join(base, "agent")
	t.Cleanup(func() {
		_ = sshagent.StopBySocket(context.Background(), filepath.Join(agentDir, identity.LocalSocketName))
	})
	return base, agentDir
}

func agentPID(t *testing.T, agentDir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(agentDir, sshagent.PIDFileName))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func agentReady(t *testing.T, socket string) bool {
	t.Helper()
	ready, err := local.AgentIsReady(context.Background(), socket)
	if err != nil {
		t.Fatal(err)
	}
	return ready
}

func processGone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func describe(steps []plan.Step) string {
	var out []string
	for _, s := range steps {
		out = append(out, s.Describe())
	}
	return strings.Join(out, "\n")
}

// Diseño, decisiones 1 y 2: la tabla de planes del agente.
func TestBuildAgentPlan(t *testing.T) {
	base := "/run/user/1000/yoby"
	dir := base + "/agents/cliente"
	socket, _ := identity.AgentPaths(dir)
	start := func(lifetime int) []plan.Step {
		return []plan.Step{
			plan.MkdirStep{Path: base, Perm: 0o700},
			plan.MkdirStep{Path: base + "/agents", Perm: 0o700},
			plan.MkdirStep{Path: dir, Perm: 0o700},
			// Sea un huérfano, una carga cortada o un agente muerto.
			plan.AgentStopStep{SocketPath: socket, ByPID: true},
			plan.AgentStartStep{SocketPath: socket, LifetimeSeconds: lifetime},
			plan.AgentAddKeyStep{SocketPath: socket, KeyPath: "/k1"},
			plan.AgentAddKeyStep{SocketPath: socket, KeyPath: "/k2"},
		}
	}
	ready := plan.AgentReadyStep{SocketPath: socket}
	link := plan.AgentLinkStep{Dir: dir, Prefer: identity.LocalSocketName}
	for _, tc := range []struct {
		name   string
		in     identity.AgentPlanInput
		steps  []plan.Step
		always []plan.Step
	}{
		{"open en la máquina actual, listo: solo publica", identity.AgentPlanInput{Ready: true, Publish: true}, []plan.Step{link}, nil},
		{"open en la máquina actual, sin uno listo", identity.AgentPlanInput{Publish: true}, append(start(0), ready, link), nil},
		{"open en remoto, listo: nada que hacer", identity.AgentPlanInput{Ready: true}, nil, nil},
		{"open en remoto, sin uno listo", identity.AgentPlanInput{}, append(start(0), ready), nil},
		{"temporal con uno listo: lo reutiliza y no lo detiene", identity.AgentPlanInput{Ready: true, Temporary: true}, nil, nil},
		{"temporal sin uno listo: vence, no queda listo y se detiene", identity.AgentPlanInput{Temporary: true}, start(identity.AgentLifetimeSeconds),
			[]plan.Step{plan.AgentStopStep{SocketPath: socket}}},
		{"temporal nunca publica", identity.AgentPlanInput{Ready: true, Temporary: true, Publish: true}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.AgentDir, tc.in.Parents, tc.in.Keys = dir, []string{base, base + "/agents"}, []string{"/k1", "/k2"}
			got := identity.BuildAgentPlan(tc.in)
			if !reflect.DeepEqual(got.Steps, tc.steps) {
				t.Errorf("pasos:\n%s\nesperados:\n%s", describe(got.Steps), describe(tc.steps))
			}
			if !reflect.DeepEqual(got.AlwaysSteps, tc.always) {
				t.Errorf("pasos finales:\n%s\nesperados:\n%s", describe(got.AlwaysSteps), describe(tc.always))
			}
		})
	}

	stop := plan.AgentStopStep{SocketPath: socket, ByPID: true}
	if got := identity.StopAgentPlan(dir, false); !reflect.DeepEqual(got.Steps, []plan.Step{stop}) {
		t.Errorf("detención en el host:\n%s", describe(got.Steps))
	}
	want := []plan.Step{plan.AgentLinkStep{Dir: dir, Exclude: identity.LocalSocketName}, stop}
	if got := identity.StopAgentPlan(dir, true); !reflect.DeepEqual(got.Steps, want) {
		t.Errorf("detención en la máquina actual:\n%s", describe(got.Steps))
	}
}

func TestCloneSSHPlan(t *testing.T) {
	dir, socket := "/tmp/yoby-ssh-ab", "/tmp/yb/user/ssh-agents/cliente/agent-local.sock"
	p, env := identity.CloneSSHPlan(dir, socket, "/home/ana")
	if env["SSH_AUTH_SOCK"] != socket || env["GIT_SSH_COMMAND"] != "ssh -F '/tmp/yoby-ssh-ab/config'" {
		t.Errorf("variables = %v", env)
	}
	wantSteps := []plan.Step{
		plan.MkdirStep{Path: dir, Perm: 0o700},
		plan.WriteFileStep{Path: dir + "/config", Content: identity.SSHConfigContent(socket, "/home/ana"), Perm: 0o600},
	}
	if !reflect.DeepEqual(p.Steps, wantSteps) || !reflect.DeepEqual(p.AlwaysSteps, []plan.Step{plan.RemoveStep{Path: dir, Recursive: true}}) {
		t.Errorf("plan = %+v", p)
	}
}

// Los mismos planes con agentes reales.
func TestIdentityAgentScenarios(t *testing.T) {
	ctx := context.Background()

	t.Run("agente persistente: solo las llaves del perfil, publicado y listo", func(t *testing.T) {
		base, agentDir := agentBase(t)
		key := generateTestKey(t, base, "cliente", "")
		socket, link := identity.AgentPaths(agentDir)
		if err := local.NewExecutor().Apply(ctx, identity.BuildAgentPlan(identity.AgentPlanInput{AgentDir: agentDir, Keys: []string{key}, Publish: true})); err != nil {
			t.Fatal(err)
		}
		if !agentReady(t, socket) {
			t.Fatal("el agente debía quedar en marcha y listo")
		}
		if keys, err := sshagent.ListKeys(ctx, socket); err != nil || len(keys) != 1 || !strings.Contains(keys[0], "cliente") {
			t.Errorf("llaves = %v, %v; esperaba solo cliente", keys, err)
		}
		if target, _ := os.Readlink(link); target != identity.LocalSocketName {
			t.Errorf("agent.sock -> %q, esperaba un enlace relativo", target)
		}
		pid := agentPID(t, agentDir)

		// Otro comando lo reutiliza sin pedir nada: ni siquiera mira las llaves.
		again := identity.BuildAgentPlan(identity.AgentPlanInput{AgentDir: agentDir, Keys: []string{"/no/existe"}, Ready: agentReady(t, socket), Publish: true})
		if err := local.NewExecutor().Apply(ctx, again); err != nil {
			t.Fatal(err)
		}
		if agentPID(t, agentDir) != pid || !agentReady(t, socket) {
			t.Error("debía reutilizarse el mismo agente")
		}

		if err := local.NewExecutor().Apply(ctx, identity.StopAgentPlan(agentDir, true)); err != nil {
			t.Fatal(err)
		}
		if !processGone(pid) {
			t.Error("el agente debía terminar")
		}
		if entries, _ := os.ReadDir(agentDir); len(entries) != 0 {
			t.Errorf("la carpeta debía quedar vacía: %v", entries)
		}
	})

	t.Run("agente temporal: se detiene al cerrar, bien o mal, y nunca queda listo", func(t *testing.T) {
		for name, end := range map[string]func(r *local.Retained) error{
			"confirmado": func(r *local.Retained) error { return r.Confirm() },
			"revertido":  func(r *local.Retained) error { return r.Revert(errors.New("falló")) },
		} {
			base, agentDir := agentBase(t)
			key := generateTestKey(t, base, "cliente", "")
			socket, link := identity.AgentPaths(agentDir)
			r, err := local.NewExecutor().ApplyRetained(ctx, identity.BuildAgentPlan(identity.AgentPlanInput{AgentDir: agentDir, Keys: []string{key}, Temporary: true}))
			if err != nil {
				t.Fatal(err)
			}
			pid := agentPID(t, agentDir)
			if !local.AgentIsAlive(ctx, socket) || agentReady(t, socket) {
				t.Errorf("%s: debía responder sin estar listo", name)
			}
			if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: no debía crear agent.sock: %v", name, err)
			}
			if err := end(r); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !processGone(pid) {
				t.Errorf("%s: el agente debía terminar", name)
			}
			if _, err := os.Lstat(socket); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: no debía quedar el socket: %v", name, err)
			}
		}
	})

	t.Run("un agente que responde sin estar listo se reemplaza", func(t *testing.T) {
		base, agentDir := agentBase(t)
		key := generateTestKey(t, base, "cliente", "")
		socket, _ := identity.AgentPaths(agentDir)
		if err := os.MkdirAll(agentDir, 0o700); err != nil {
			t.Fatal(err)
		}
		// Un temporal huérfano, con sus llaves cargadas.
		orphan, err := sshagent.Start(ctx, socket, 900)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sshagent.Stop(context.Background(), orphan) })
		if err := sshagent.AddKey(ctx, socket, key, false); err != nil {
			t.Fatal(err)
		}
		in := identity.AgentPlanInput{AgentDir: agentDir, Keys: []string{key}, Ready: agentReady(t, socket), Publish: true}
		if err := local.NewExecutor().Apply(ctx, identity.BuildAgentPlan(in)); err != nil {
			t.Fatal(err)
		}
		if !processGone(orphan) || agentPID(t, agentDir) == orphan || !agentReady(t, socket) {
			t.Error("debía detener el huérfano y dejar otro listo")
		}
	})

	t.Run("llave con passphrase sin terminal: falla rápido y no deja agente", func(t *testing.T) {
		base, agentDir := agentBase(t)
		key := generateTestKey(t, base, "protegida", "secreto-123")
		err := local.NewExecutor().Apply(ctx, identity.BuildAgentPlan(identity.AgentPlanInput{AgentDir: agentDir, Keys: []string{key}, Publish: true}))
		if !errors.Is(err, local.ErrPassphraseRequired) || !strings.Contains(strings.ToLower(err.Error()), "passphrase") {
			t.Errorf("esperaba ErrPassphraseRequired, obtuvo: %v", err)
		}
		if _, err := os.Lstat(agentDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("no debía quedar nada del agente: %v", err)
		}
	})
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
