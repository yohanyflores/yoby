package commands

import (
	"context"
	"fmt"

	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// agentForward es la sesión que hace accesible el agente del host en un
// target remoto mientras se clona (design.md decisión 6): la carpeta
// fwd/<id>/ del target, con su config SSH, y un ssh propio con -R.
type agentForward struct {
	port  targetPort
	alias string
	fwd   *remote.Forward
	Dir   forwardDir
}

// openAgentForward prepara la carpeta de reenvío, arranca el reenvío del
// socket del agente del host y espera a que el socket exista en el target.
// Si el reenvío termina antes (por ejemplo, el servidor lo rechaza), o sigue
// vivo pero el socket no aparece a tiempo, el error es target.ssh_failed con
// su diagnóstico. Una cancelación del usuario vuelve tal cual.
func openAgentForward(ctx context.Context, port targetPort, runner remote.Runner, alias, hostSocket string) (*agentForward, error) {
	dir, err := port.PrepareForward()
	if err != nil {
		return nil, err
	}
	fwd, err := remote.StartForward(runner, alias, dir.Socket, hostSocket, local.PromptsDisabled(ctx))
	if err != nil {
		_ = port.RemoveForward(dir.Dir)
		return nil, forwardFailed(alias, err)
	}
	s := &agentForward{port: port, alias: alias, fwd: fwd, Dir: dir}
	err = s.Run(ctx, func(ctx context.Context) error { return port.WaitForwardSocket(ctx, dir.Socket) })
	if err != nil {
		_ = s.Close()
		if findTransport(err) == nil && ctx.Err() == nil {
			err = forwardFailed(alias, &remote.Error{Kind: remote.ErrSSHFailed, Message: err.Error(), Diagnostic: fwd.Diagnostic(), Err: err})
		}
		return nil, err
	}
	return s, nil
}

// Run ejecuta fn supervisando el reenvío: si el reenvío cae, cancela fn y
// devuelve target.ssh_failed en lugar de su error (por ejemplo, uno de Git).
func (s *agentForward) Run(ctx context.Context, fn func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.fwd.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	err := fn(ctx)
	if failure := s.fwd.Failure(); failure != nil {
		return forwardFailed(s.alias, failure)
	}
	return err
}

// Close termina el reenvío, espera a que el proceso termine y borra la
// carpeta de reenvío. Si el protocolo ya se cortó, la borra el servidor al
// recibir EOF.
func (s *agentForward) Close() error {
	s.fwd.Close()
	return s.port.RemoveForward(s.Dir.Dir)
}

func forwardFailed(alias string, err error) error {
	// El error de remote ya incluye el diagnóstico de ssh.
	return WrapError(CategoryGeneral, "target.ssh_failed", fmt.Sprintf("falló la conexión SSH con el target %s: %v", alias, err), err)
}
