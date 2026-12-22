package commands

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// Publicación del agente del host en un target remoto (ADR-0035, «Reenvío en
// remoto»): cada ventana la hace por su propia conexión SSH y la reabre
// mientras siga conectada.

// publishAttemptTimeout acota cada intento de publicar: conectarse, esperar el
// socket reenviado y reapuntar el selector.
var publishAttemptTimeout = 15 * time.Second

// Espera antes de reabrir una publicación que cayó: se duplica en cada intento
// fallido, hasta el tope.
var (
	publishRetryFirst = time.Second
	publishRetryMax   = 30 * time.Second
	// publishWaitPoll es cada cuánto mira una ventana sin agente si ya hay uno.
	publishWaitPoll = 2 * time.Second
)

// agentPublication es una publicación en curso.
type agentPublication interface {
	// Done se cierra cuando la conexión termina.
	Done() <-chan struct{}
	// Close la retira, con un plazo aunque haya un cliente del agente conectado.
	Close()
}

// agentPublisher mantiene la publicación de una ventana remota. No escribe
// nada: la terminal es de la sesión.
type agentPublisher struct {
	// dial publica con el nombre de socket name.
	dial func(ctx context.Context, name string) (agentPublication, error)
	// ready dice si el agente del host sigue en marcha.
	ready func(ctx context.Context) bool

	cancel context.CancelFunc
	done   chan struct{}
}

// start hace la primera publicación y, si sale bien, la sigue reabriendo hasta
// stop. Si falla no reintenta: la ventana queda sin agente y lo avisa. Una
// causa común es un target que pide una contraseña, y cada intento contaría
// como un acceso fallido.
func (p *agentPublisher) start(ctx context.Context) error {
	pub, err := p.attempt(ctx)
	if err != nil {
		return err
	}
	p.background(ctx, func(ctx context.Context) { p.run(ctx, pub) })
	return nil
}

// startWhenReady espera, sin conectarse, a que haya un agente en el host, y
// entonces hace la primera publicación como start: un solo intento.
func (p *agentPublisher) startWhenReady(ctx context.Context) {
	p.background(ctx, func(ctx context.Context) {
		for !p.ready(ctx) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(publishWaitPoll):
			}
		}
		if pub, err := p.attempt(ctx); err == nil {
			p.run(ctx, pub)
		}
	})
}

// background corre fn hasta que termina o hasta stop, que la espera. No se
// corta con ctx: la publicación dura lo que la ventana.
func (p *agentPublisher) background(ctx context.Context, fn func(ctx context.Context)) {
	ctx, p.cancel = context.WithCancel(context.WithoutCancel(ctx))
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		fn(ctx)
	}()
}

// stop retira la publicación y espera a que termine.
func (p *agentPublisher) stop() {
	p.cancel()
	<-p.done
}

func (p *agentPublisher) attempt(ctx context.Context) (agentPublication, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, publishAttemptTimeout)
	defer cancel()
	pub, err := p.dial(attemptCtx, identity.PublishedSocketName(randomSuffix()[:6]))
	if err != nil && ctx.Err() == nil && errors.Is(attemptCtx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("el target no aceptó el reenvío en %v", publishAttemptTimeout)
	}
	return pub, err
}

// run vigila una publicación y la reabre si cae, hasta que termina ctx.
func (p *agentPublisher) run(ctx context.Context, pub agentPublication) {
	for {
		select {
		case <-ctx.Done():
			pub.Close()
			return
		case <-pub.Done():
			pub.Close()
		}
		if pub = p.reopen(ctx); pub == nil {
			return
		}
	}
}

// reopen vuelve a publicar, con un socket nuevo, hasta que lo logra o termina
// ctx (nil). Sin el agente del host no intenta conectarse.
func (p *agentPublisher) reopen(ctx context.Context) agentPublication {
	for delay := publishRetryFirst; ; delay = min(2*delay, publishRetryMax) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		if !p.ready(ctx) {
			continue
		}
		if pub, err := p.attempt(ctx); err == nil {
			return pub
		}
	}
}

// dialPublication abre una conexión propia que reenvía hostSocket a
// agentDir/name en el target y publica ese socket ahí.
func (t *remoteTarget) dialPublication(ctx context.Context, hostSocket, agentDir, name string) (agentPublication, error) {
	runner := t.publishRunner
	if runner == nil {
		runner = remote.WindowRunner{}
	}
	pub, err := remote.ConnectPublication(ctx, remote.PublicationOptions{
		Alias:        t.alias,
		CopyPath:     t.copyPath,
		Fingerprint:  t.client.Hello().Fingerprint,
		Subcommand:   TargetServeHiddenSubcommand,
		LocalSocket:  hostSocket,
		RemoteSocket: agentDir + "/" + name,
		Runner:       runner,
	})
	if err != nil {
		return nil, err
	}
	rt := newRemoteTarget(t.alias, pub.Client, pub.Diagnostic)
	if _, err := rt.PublishAgent(ctx, agentDir, name); err != nil {
		pub.Close()
		return nil, err
	}
	return pub, nil
}
