package commands

import (
	"context"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/identity"
)

// hostAgentDeps son las dependencias de la sesión del agente del host.
type hostAgentDeps struct {
	// applier aplica en la máquina actual (local.Executor en producción).
	applier planApplier
	// lockBase es la carpeta de los candados de la máquina actual.
	lockBase string
	// runtimeDir es XDG_RUNTIME_DIR, o vacío.
	runtimeDir string
	uid        int
	alive      func(ctx context.Context, socketPath string) bool
}

// hostAgentSession es el agente del perfil en la máquina actual mientras se
// clona en un target remoto (design.md decisión 6). Mientras está abierta
// tiene el candado de la carpeta del agente; cerrarla confirma el plan
// retenido, cuyos AlwaysSteps detienen el agente si la sesión lo arrancó.
type hostAgentSession struct {
	SocketPath string
	LinkPath   string
	plan       retainedPlan
	release    func()
}

// startHostAgentSession toma el candado del agente, observa bajo él si el
// agente vive y aplica de forma retenida el plan del agente del host. Si
// falla (por ejemplo, ssh-add), el plan se revierte y detiene el agente.
func startHostAgentSession(ctx context.Context, d hostAgentDeps, identityID catalog.ID, keys []string) (*hostAgentSession, error) {
	base := identity.HostAgentBase(d.runtimeDir, d.uid)
	agentDir := identity.HostAgentDir(base, identityID)
	if err := checkHostAgentSocket(d, identityID); err != nil {
		return nil, err
	}
	lock, err := acquireSharedLock(ctx, d.lockBase, agentDir, agentLockName, d.uid)
	if err != nil {
		return nil, err
	}
	release := func() { releaseWorkspaceLock(lock) }
	_, linkPath := identity.AgentPaths(agentDir)
	res, err := identity.BuildHostAgentPlan(identity.HostAgentPlanInput{
		Base:       base,
		AgentDir:   agentDir,
		AgentAlive: d.alive(ctx, linkPath),
		Keys:       keys,
	})
	if err != nil {
		release()
		return nil, WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
	}
	// Un fallo del plan vuelve sin mapear: cada comando lo informa como
	// informa hoy el mismo fallo en la máquina actual.
	retained, err := localTarget{applier: d.applier}.ApplyRetained(ctx, res.Plan, "")
	if err != nil {
		release()
		return nil, err
	}
	return &hostAgentSession{SocketPath: res.SocketPath, LinkPath: res.LinkPath, plan: retained, release: release}, nil
}

// checkHostAgentSocket comprueba el largo del socket del agente del host,
// antes de modificar nada (identity.socket_path_too_long, con la sugerencia
// de un XDG_RUNTIME_DIR más corto).
func checkHostAgentSocket(d hostAgentDeps, identityID catalog.ID) error {
	agentDir := identity.HostAgentDir(identity.HostAgentBase(d.runtimeDir, d.uid), identityID)
	if _, _, err := identity.ValidateHostSocketPath(agentDir); err != nil {
		return WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
	}
	return nil
}

// Close cierra la sesión: detiene el agente si la sesión lo arrancó y suelta
// el candado.
func (s *hostAgentSession) Close() error {
	defer s.release()
	return s.plan.Confirm()
}
