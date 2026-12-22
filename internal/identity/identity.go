package identity

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
)

const (
	// MaxUnixSocketPathLen es el largo máximo seguro (en bytes) para la ruta del socket Unix
	// del agente en la máquina actual (108 bytes incluido el terminador NUL -> 107 bytes).
	MaxUnixSocketPathLen = 107

	// AgentLifetimeSeconds es el tiempo de vida de las llaves en el agente temporal (15 min).
	AgentLifetimeSeconds = 900

	// LocalSocketName es el socket real en el que escucha ssh-agent en la máquina actual.
	LocalSocketName = "agent-local.sock"

	// AgentLinkName es el selector: el enlace simbólico relativo hacia la
	// publicación vigente. Puede apuntar a la de otro host, así que yoby nunca
	// usa su agente por él (ADR-0035).
	AgentLinkName = "agent.sock"
)

var (
	// ErrNoKeys indica que local.toml no declara llaves para el perfil en esta máquina.
	ErrNoKeys = errors.New("perfil sin llaves en local.toml")
	// ErrSocketPathTooLong indica que la ruta de agent-local.sock supera los 107 bytes.
	ErrSocketPathTooLong = errors.New("ruta del socket del agente demasiado larga")
)

// AgentPaths devuelve las rutas de agent-local.sock y agent.sock dentro de agentDir.
func AgentPaths(agentDir string) (socketPath, linkPath string) {
	return filepath.Join(agentDir, LocalSocketName), filepath.Join(agentDir, AgentLinkName)
}

// ValidateSocketPath comprueba que la ruta de agent-local.sock (no el enlace agent.sock)
// no supere los 107 bytes permitidos por los sockets Unix.
func ValidateSocketPath(agentDir string) (socketPath, linkPath string, err error) {
	socketPath, linkPath = AgentPaths(agentDir)
	if len(socketPath) > MaxUnixSocketPathLen {
		return "", "", fmt.Errorf(
			"%w: %s tiene %d bytes (máximo %d); configura un `root` más corto en el target",
			ErrSocketPathTooLong, socketPath, len(socketPath), MaxUnixSocketPathLen,
		)
	}
	return socketPath, linkPath, nil
}

// ResolveKeys devuelve las rutas expandidas de las llaves privadas declaradas para
// identityID en local.toml, o ErrNoKeys si no hay ninguna declarada en esta máquina.
func ResolveKeys(identityID catalog.ID, localCfg config.LocalConfig, homeDir string) ([]string, error) {
	id := identityID.String()
	localID, ok := localCfg.Identities[id]
	if !ok || len(localID.Keys) == 0 {
		return nil, fmt.Errorf(
			"%w: la identidad %q no tiene llaves declaradas en local.toml; agrega `[identities.%s]` con `keys = [...]` o ejecuta `yoby identity add %s --key <ruta>`",
			ErrNoKeys, id, id, id,
		)
	}
	expanded := make([]string, len(localID.Keys))
	for i, k := range localID.Keys {
		expanded[i] = config.ExpandHome(k, homeDir)
	}
	return expanded, nil
}

// SSHConfigContent genera el contenido del archivo de configuración SSH temporal
// para actuar exclusivamente en nombre del perfil (ADR-0011).
// Todas las rutas van entre comillas y UserKnownHostsFile usa rutas absolutas basadas en homeDir.
func SSHConfigContent(agentSocketPath, homeDir string) string {
	kh1 := filepath.Join(homeDir, ".ssh", "known_hosts")
	kh2 := filepath.Join(homeDir, ".ssh", "known_hosts2")
	return fmt.Sprintf(
		"Host *\n  IdentityFile none\n  IdentityAgent %q\n  UserKnownHostsFile %q %q\n",
		agentSocketPath, kh1, kh2,
	)
}

// GitSSHEnv devuelve las variables de entorno para que git use exclusivamente el
// archivo de configuración SSH generado y el agente del perfil.
func GitSSHEnv(sshConfigPath, agentSocketPath string) map[string]string {
	return map[string]string{
		"GIT_SSH_COMMAND": fmt.Sprintf("ssh -F '%s'", escapeSingleQuotes(sshConfigPath)),
		"SSH_AUTH_SOCK":   agentSocketPath,
	}
}

// AgentPlanInput agrupa los datos ya observados para armar el plan del agente
// del perfil, el de la máquina actual o el del host (ADR-0035).
type AgentPlanInput struct {
	// AgentDir es la carpeta del socket propio; Parents, las carpetas de
	// arriba que se crean con 0700 si faltan.
	AgentDir string
	Parents  []string
	// Ready indica que ya hay un agente que responde, sin vencimiento y con
	// todas sus llaves cargadas.
	Ready bool
	Keys  []string
	// Temporary arranca un agente con vencimiento que se detiene al cerrar el
	// plan, y que nunca queda listo para otro comando.
	Temporary bool
	// Publish apunta el selector de AgentDir al agente. Uno temporal nunca lo
	// toca.
	Publish bool
}

// BuildAgentPlan arma el plan puro del agente del perfil, siempre por su
// socket propio. Uno listo se reutiliza sin tocarlo. Si no hay, o el que
// responde no está listo (una carga cortada o un temporal huérfano), detiene
// el que haya y arranca otro con las llaves de Keys.
func BuildAgentPlan(in AgentPlanInput) plan.Plan {
	socketPath, _ := AgentPaths(in.AgentDir)
	var p plan.Plan
	if !in.Ready {
		for _, dir := range in.Parents {
			p.Add(plan.MkdirStep{Path: dir, Perm: 0o700})
		}
		lifetime := 0
		if in.Temporary {
			lifetime = AgentLifetimeSeconds
		}
		p.Add(
			plan.MkdirStep{Path: in.AgentDir, Perm: 0o700},
			plan.AgentStopStep{SocketPath: socketPath, ByPID: true},
			plan.AgentStartStep{SocketPath: socketPath, LifetimeSeconds: lifetime},
		)
		for _, keyPath := range in.Keys {
			p.Add(plan.AgentAddKeyStep{SocketPath: socketPath, KeyPath: keyPath})
		}
		if in.Temporary {
			p.AddAlways(plan.AgentStopStep{SocketPath: socketPath})
		} else {
			p.Add(plan.AgentReadyStep{SocketPath: socketPath})
		}
	}
	if in.Publish && !in.Temporary {
		p.Add(plan.AgentLinkStep{Dir: in.AgentDir, Prefer: LocalSocketName})
	}
	return p
}

// StopAgentPlan detiene el agente de agentDir que dejó otro proceso. Con
// publish, antes quita su publicación: el selector pasa a otra que responda o
// desaparece.
func StopAgentPlan(agentDir string, publish bool) plan.Plan {
	socketPath, _ := AgentPaths(agentDir)
	var p plan.Plan
	if publish {
		p.Add(plan.AgentLinkStep{Dir: agentDir, Exclude: LocalSocketName})
	}
	p.Add(plan.AgentStopStep{SocketPath: socketPath, ByPID: true})
	return p
}

// CloneSSHPlan escribe en dir el config SSH con que Git clona en la máquina
// actual por el socket propio del agente, y lo borra al cerrar el plan.
// Devuelve también las variables de Git.
func CloneSSHPlan(dir, agentSocketPath, homeDir string) (plan.Plan, map[string]string) {
	configPath, content, env := TargetSSHConfig(dir, agentSocketPath, homeDir)
	var p plan.Plan
	p.Add(
		plan.MkdirStep{Path: dir, Perm: 0o700},
		plan.WriteFileStep{Path: configPath, Content: content, Perm: 0o600},
	)
	p.AddAlways(plan.RemoveStep{Path: dir, Recursive: true})
	return p, env
}

// PublishedSocketName es el nombre de la publicación de una ventana remota.
func PublishedSocketName(suffix string) string { return "agent-" + suffix + ".sock" }

// HostAgentBase es la carpeta de yoby en la máquina actual que guarda los
// agentes para un target remoto: `$XDG_RUNTIME_DIR/yoby` si runtimeDir es
// absoluta, o `/tmp/yoby-<uid>` (design.md decisión 6).
func HostAgentBase(runtimeDir string, uid int) string {
	if runtimeDir != "" && filepath.IsAbs(runtimeDir) {
		return filepath.Join(runtimeDir, "yoby")
	}
	return filepath.Join("/tmp", fmt.Sprintf("yoby-%d", uid))
}

// HostAgentDir es la carpeta del agente del perfil en la máquina actual para
// los targets remotos: fuera de toda raíz de yoby.
func HostAgentDir(base string, identityID catalog.ID) string {
	return filepath.Join(base, "agents", identityID.String())
}

// ValidateHostSocketPath es ValidateSocketPath para el agente del host: la
// sugerencia es una carpeta de ejecución más corta, no otra raíz.
func ValidateHostSocketPath(agentDir string) (socketPath, linkPath string, err error) {
	socketPath, linkPath = AgentPaths(agentDir)
	if len(socketPath) > MaxUnixSocketPathLen {
		return "", "", fmt.Errorf(
			"%w: %s tiene %d bytes (máximo %d); define un XDG_RUNTIME_DIR más corto",
			ErrSocketPathTooLong, socketPath, len(socketPath), MaxUnixSocketPathLen,
		)
	}
	return socketPath, linkPath, nil
}

// TargetSSHConfig es el config SSH y las variables de Git de un clonado: el
// config va en fwdDir, usa el socket indicado (en un target remoto, el
// reenviado) y el known_hosts del home del target (design.md decisión 6).
func TargetSSHConfig(fwdDir, forwardedSocket, targetHome string) (configPath, content string, env map[string]string) {
	configPath = filepath.Join(fwdDir, "config")
	return configPath, SSHConfigContent(forwardedSocket, targetHome), GitSSHEnv(configPath, forwardedSocket)
}

func escapeSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}
