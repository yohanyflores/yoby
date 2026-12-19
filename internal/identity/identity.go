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

	// AgentLinkName es el enlace simbólico relativo que apunta al socket activo.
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

// AgentPlanInput agrupa los datos ya observados para armar el plan del agente del perfil.
type AgentPlanInput struct {
	AgentDir     string
	AgentAlive   bool
	Keys         []string
	SSHConfigDir string
	HomeDir      string
}

// AgentPlanResult agrupa el plan puro del agente y las variables de entorno para git.
type AgentPlanResult struct {
	Plan          plan.Plan
	SocketPath    string
	LinkPath      string
	SSHConfigPath string
	GitEnv        map[string]string
}

// BuildAgentPlan arma el plan puro para preparar el agente del perfil y el config SSH temporal.
// Si AgentAlive es true, reutiliza el agente existente sin iniciarlo, sin cargar llaves y sin detenerlo.
// Si AgentAlive es false, limpia cualquier socket/enlace viejo, inicia ssh-agent con -t 900,
// crea el enlace relativo agent.sock -> agent-local.sock, carga las llaves y registra su detención en AlwaysSteps.
func BuildAgentPlan(in AgentPlanInput) (AgentPlanResult, error) {
	socketPath, linkPath, err := ValidateSocketPath(in.AgentDir)
	if err != nil {
		return AgentPlanResult{}, err
	}
	if strings.TrimSpace(in.SSHConfigDir) == "" {
		return AgentPlanResult{}, errors.New("el directorio temporal para el config SSH no puede estar vacío")
	}

	sshConfigPath := filepath.Join(in.SSHConfigDir, "config")
	var p plan.Plan

	if !in.AgentAlive {
		addAgentSteps(&p, in.AgentDir, in.Keys)
	}

	p.Add(
		plan.MkdirStep{Path: in.SSHConfigDir, Perm: 0o700},
		plan.WriteFileStep{
			Path:    sshConfigPath,
			Content: SSHConfigContent(linkPath, in.HomeDir),
			Perm:    0o600,
		},
	)
	p.AddAlways(plan.RemoveStep{Path: in.SSHConfigDir, Recursive: true})

	return AgentPlanResult{
		Plan:          p,
		SocketPath:    socketPath,
		LinkPath:      linkPath,
		SSHConfigPath: sshConfigPath,
		GitEnv:        GitSSHEnv(sshConfigPath, linkPath),
	}, nil
}

// addAgentSteps agrega a p el arranque del agente temporal en agentDir, la
// carga de las llaves y su detención en AlwaysSteps.
func addAgentSteps(p *plan.Plan, agentDir string, keys []string) {
	socketPath, linkPath := AgentPaths(agentDir)
	p.Add(
		plan.MkdirStep{Path: agentDir, Perm: 0o700},
		plan.RemoveStep{Path: socketPath},
		plan.RemoveStep{Path: linkPath},
		plan.AgentStartStep{SocketPath: socketPath, LifetimeSeconds: AgentLifetimeSeconds},
		plan.SymlinkStep{Target: LocalSocketName, Link: linkPath},
	)
	for _, keyPath := range keys {
		p.Add(plan.AgentAddKeyStep{SocketPath: linkPath, KeyPath: keyPath})
	}
	p.AddAlways(plan.AgentStopStep{SocketPath: socketPath, LinkPath: linkPath})
}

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
// clonar en un target remoto: fuera de toda raíz de yoby.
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

// HostAgentPlanInput son los datos ya observados del agente del host.
type HostAgentPlanInput struct {
	Base       string
	AgentDir   string
	AgentAlive bool
	Keys       []string
}

// BuildHostAgentPlan arma el plan del agente del perfil en la máquina actual
// para un target remoto, con las mismas reglas que BuildAgentPlan (agente
// vivo reutilizado, temporal con -t 900 y detención en AlwaysSteps), sin el
// config SSH, que va en el target (TargetSSHConfig).
func BuildHostAgentPlan(in HostAgentPlanInput) (AgentPlanResult, error) {
	socketPath, linkPath, err := ValidateHostSocketPath(in.AgentDir)
	if err != nil {
		return AgentPlanResult{}, err
	}
	var p plan.Plan
	if !in.AgentAlive {
		p.Add(
			plan.MkdirStep{Path: in.Base, Perm: 0o700},
			plan.MkdirStep{Path: filepath.Dir(in.AgentDir), Perm: 0o700},
		)
		addAgentSteps(&p, in.AgentDir, in.Keys)
	}
	return AgentPlanResult{Plan: p, SocketPath: socketPath, LinkPath: linkPath}, nil
}

// TargetSSHConfig es el config SSH y las variables de Git del clonado en un
// target remoto: el config va en fwdDir, usa el socket reenviado y el
// known_hosts del home del target (design.md decisión 6).
func TargetSSHConfig(fwdDir, forwardedSocket, targetHome string) (configPath, content string, env map[string]string) {
	configPath = filepath.Join(fwdDir, "config")
	return configPath, SSHConfigContent(forwardedSocket, targetHome), GitSSHEnv(configPath, forwardedSocket)
}

func escapeSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}
