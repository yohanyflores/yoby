package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// agentPlace es el agente SSH de un perfil en la máquina que ejecuta yoby
// (ADR-0035): el de la raíz para la máquina actual, o el del host para los
// targets remotos. Todo lo que hace va por su socket propio y con el candado
// de su carpeta tomado.
type agentPlace struct {
	// applier aplica en la máquina actual (local.Executor en producción).
	applier planApplier
	// lockBase es la carpeta de los candados de la máquina actual.
	lockBase string
	// dir es la carpeta del socket propio; parents, las de arriba que se crean
	// con 0700.
	dir     string
	parents []string
	// publish indica que dir es también la carpeta que monta el contenedor, con
	// el selector agent.sock.
	publish bool
	// ready dice si el agente del socket se puede reutilizar. Un error es que
	// no se pudo saber: nunca se reemplaza un agente por eso.
	ready agentReadyFunc
}

type agentReadyFunc func(ctx context.Context, socketPath string) (bool, error)

// newLocalAgent es el agente del perfil para la máquina actual, en
// <raíz>/user/ssh-agents/<perfil>/.
func newLocalAgent(applier planApplier, lockBase, agentDir string, ready agentReadyFunc) agentPlace {
	return agentPlace{applier: applier, lockBase: lockBaseOrDefault(lockBase), dir: agentDir, publish: true, ready: ready}
}

// newHostAgent es el agente del perfil para los targets remotos, fuera de
// toda raíz de yoby. runtimeDir es XDG_RUNTIME_DIR, o vacío.
func newHostAgent(applier planApplier, lockBase, runtimeDir string, identityID catalog.ID, ready agentReadyFunc) agentPlace {
	base := identity.HostAgentBase(runtimeDir, os.Getuid())
	dir := identity.HostAgentDir(base, identityID)
	return agentPlace{applier: applier, lockBase: lockBaseOrDefault(lockBase), dir: dir, parents: []string{base, filepath.Dir(dir)}, ready: ready}
}

func lockBaseOrDefault(base string) string {
	if base == "" {
		return defaultWorkspaceLockBase()
	}
	return base
}

// socket es la ruta del socket propio del agente.
func (a agentPlace) socket() string {
	socketPath, _ := identity.AgentPaths(a.dir)
	return socketPath
}

// checkSocket comprueba el largo del socket propio, antes de modificar nada
// (identity.socket_path_too_long). La sugerencia es una raíz más corta o, en
// el agente del host, un XDG_RUNTIME_DIR más corto.
func (a agentPlace) checkSocket() error {
	validate := identity.ValidateHostSocketPath
	if a.publish {
		validate = identity.ValidateSocketPath
	}
	if _, _, err := validate(a.dir); err != nil {
		return WrapError(CategoryGeneral, "identity.socket_path_too_long", err.Error(), err)
	}
	return nil
}

// lock toma, esperando, el candado del agente. Va siempre después de la
// exclusión del workspace y de la referencia (agent_refs.go).
func (a agentPlace) lock(ctx context.Context) (func(), error) {
	f, err := acquireSharedLock(ctx, a.lockBase, a.dir, agentLockName, os.Getuid())
	if err != nil {
		return nil, err
	}
	return func() { releaseWorkspaceLock(f) }, nil
}

// ensure deja en marcha y listo el agente que `open` entrega a su ventana: sin
// vencimiento y, en la máquina actual, publicado. Uno listo se reutiliza sin
// mirar las llaves; si no hay, keysErr es por qué no se puede arrancar.
// started dice si lo arrancó esta llamada. En la máquina actual limpia
// siempre lo que dejó una ventana que terminó de golpe.
func (a agentPlace) ensure(ctx context.Context, keys []string, keysErr error) (started bool, err error) {
	if err := a.checkSocket(); err != nil {
		return false, err
	}
	release, err := a.lock(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	ready, err := a.ready(ctx, a.socket())
	if err != nil {
		return false, err
	}
	if ready || keysErr == nil {
		p := identity.BuildAgentPlan(identity.AgentPlanInput{AgentDir: a.dir, Parents: a.parents, Ready: ready, Keys: keys, Publish: a.publish})
		if len(p.Steps) == 0 {
			return false, nil
		}
		err = a.applier.Apply(ctx, p)
	} else {
		err = keysErr
	}
	if err != nil {
		if a.publish {
			_ = a.applier.Apply(context.WithoutCancel(ctx), linkPlan(a.dir, "", ""))
		}
		return false, err
	}
	return !ready, nil
}

// linkPlan es el plan que limpia una carpeta de publicación y reapunta su
// selector.
func linkPlan(dir, prefer, exclude string) plan.Plan {
	var p plan.Plan
	p.Add(plan.AgentLinkStep{Dir: dir, Prefer: prefer, Exclude: exclude})
	return p
}

// stop detiene el agente que quedó en marcha y, en la máquina actual, retira
// su publicación. Si no queda nada de él, no hace nada.
func (a agentPlace) stop(ctx context.Context) error {
	if !local.AgentExists(a.socket()) {
		return nil
	}
	release, err := a.lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	return a.applier.Apply(ctx, identity.StopAgentPlan(a.dir, a.publish))
}

// agentSession es el agente temporal con que `workspace create` y `lane open`
// clonan. Mientras está abierta tiene el candado de la carpeta del agente;
// cerrarla confirma el plan retenido, cuyos AlwaysSteps detienen el agente si
// la sesión lo arrancó. Nunca toca el selector.
type agentSession struct {
	SocketPath string
	plan       retainedPlan
	release    func()
}

// startTemporary toma el candado del agente, observa bajo él si hay uno listo
// y, si no, aplica de forma retenida el plan del temporal. Si falla (por
// ejemplo, ssh-add), el plan se revierte y detiene el agente.
func (a agentPlace) startTemporary(ctx context.Context, keys []string) (*agentSession, error) {
	if err := a.checkSocket(); err != nil {
		return nil, err
	}
	release, err := a.lock(ctx)
	if err != nil {
		return nil, err
	}
	ready, err := a.ready(ctx, a.socket())
	if err != nil {
		release()
		return nil, err
	}
	p := identity.BuildAgentPlan(identity.AgentPlanInput{AgentDir: a.dir, Parents: a.parents, Ready: ready, Keys: keys, Temporary: true})
	// Un fallo del plan vuelve sin mapear: cada comando lo informa a su modo.
	retained, err := localTarget{applier: a.applier}.ApplyRetained(ctx, p, "")
	if err != nil {
		release()
		return nil, err
	}
	return &agentSession{SocketPath: a.socket(), plan: retained, release: release}, nil
}

// Close detiene el agente si la sesión lo arrancó y suelta el candado.
func (s *agentSession) Close() error {
	defer s.release()
	return s.plan.Confirm()
}

// cloneSSH es el config SSH temporal con que se clona en la máquina actual.
type cloneSSH struct {
	plan plan.Plan
	// Env son las variables de Git del clonado.
	Env map[string]string
}

// newCloneSSH arma el config SSH de un clonado que usa el agente de
// agentSocket por su socket propio, en una carpeta nueva de tempDir.
func newCloneSSH(tempDir, agentSocket, homeDir string) cloneSSH {
	p, env := identity.CloneSSHPlan(filepath.Join(tempDir, "yoby-ssh-"+randomSuffix()), agentSocket, homeDir)
	return cloneSSH{plan: p, Env: env}
}

// localClone es lo que un clonado en la máquina actual tiene abierto: el
// config SSH y, si es temporal, su agente.
type localClone struct {
	agent *agentSession
	ssh   retainedPlan
}

// openLocalClone abre el agente temporal del perfil y escribe el config SSH.
func openLocalClone(ctx context.Context, a agentPlace, keys []string, ssh cloneSSH) (*localClone, error) {
	session, err := a.startTemporary(ctx, keys)
	if err != nil {
		return nil, err
	}
	c, err := applyCloneSSH(ctx, a.applier, ssh)
	if err != nil {
		return nil, errors.Join(err, session.Close())
	}
	c.agent = session
	return c, nil
}

// applyCloneSSH escribe el config SSH de un clonado cuyo agente ya está en
// marcha.
func applyCloneSSH(ctx context.Context, applier planApplier, ssh cloneSSH) (*localClone, error) {
	retained, err := localTarget{applier: applier}.ApplyRetained(ctx, ssh.plan, "")
	if err != nil {
		return nil, err
	}
	return &localClone{ssh: retained}, nil
}

// Close borra el config SSH y detiene el agente temporal. Devuelve como avisos
// lo que no se pudo limpiar. Se puede llamar más de una vez.
func (c *localClone) Close() (warnings []string) {
	if c == nil {
		return nil
	}
	note := func(err error) {
		if err != nil && !errors.Is(err, local.ErrRetainedClosed) {
			warnings = append(warnings, err.Error())
		}
	}
	if c.ssh != nil {
		note(c.ssh.Confirm())
		c.ssh = nil
	}
	if c.agent != nil {
		note(c.agent.Close())
		c.agent = nil
	}
	return warnings
}
