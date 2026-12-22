package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// agentWindow es una ventana conectada a un workspace (`yoby attach <ws>` u
// `open --here`) vista desde el agente SSH de su perfil (ADR-0035): lo
// sostiene mientras dura y lo publica en el target. Un problema con el agente
// nunca impide conectarse: queda en un aviso.
type agentWindow struct {
	place agentPlace
	ref   *agentRef
	// holdErr es por qué no se pudo tomar la referencia.
	holdErr error
	// publisher publica el agente en un target remoto; nil en la máquina actual.
	publisher *agentPublisher
}

// errNoWindowAgent indica que no hay un agente del perfil en marcha.
var errNoWindowAgent = errors.New("no hay un agente en marcha")

// publishLockTimeout acota cuánto espera una ventana el candado del agente:
// otro comando del perfil puede estar clonando con él.
var publishLockTimeout = 10 * time.Second

// beginAgentWindow toma la referencia de la ventana y, si la lanzó un `open`
// (mark no vacía), le confirma que ya puede soltar la suya.
func beginAgentWindow(ctx context.Context, place agentPlace, mark string) *agentWindow {
	w := &agentWindow{place: place}
	if w.ref, w.holdErr = place.hold(ctx); w.holdErr == nil && handoffMark.MatchString(mark) {
		w.holdErr = place.confirmHandoff(mark)
	}
	return w
}

// publish hace accesible el agente en el workspace antes de conectar la
// terminal. agentDir es la carpeta de publicación del target.
func (w *agentWindow) publish(ctx context.Context, port targetPort, agentDir string) error {
	if w.holdErr != nil {
		return w.holdErr
	}
	if rt, ok := port.(*remoteTarget); ok {
		return w.publishRemote(ctx, rt, agentDir)
	}
	lockCtx, cancel := context.WithTimeout(ctx, publishLockTimeout)
	defer cancel()
	release, err := w.place.lock(lockCtx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("otro comando de yoby está usando el agente")
		}
		return err
	}
	defer release()
	if ready, err := w.place.ready(ctx, w.place.socket()); err != nil {
		return err
	} else if !ready {
		return errNoWindowAgent
	}
	return w.place.applier.Apply(ctx, linkPlan(agentDir, identity.LocalSocketName, ""))
}

// publishRemote publica el agente del host y lo sigue publicando mientras dure
// la ventana. Si todavía no hay uno, lo informa y queda esperándolo: el usuario
// puede arrancarlo con un `yoby open` desde otra terminal.
func (w *agentWindow) publishRemote(ctx context.Context, rt *remoteTarget, agentDir string) error {
	if err := checkPublicationPath(agentDir); err != nil {
		return err
	}
	ready, err := w.place.ready(ctx, w.place.socket())
	if err != nil {
		return err
	}
	publisher := &agentPublisher{
		dial: func(ctx context.Context, name string) (agentPublication, error) {
			return rt.dialPublication(ctx, w.place.socket(), agentDir, name)
		},
		ready: func(ctx context.Context) bool {
			ready, err := w.place.ready(ctx, w.place.socket())
			return ready && err == nil
		},
	}
	if !ready {
		publisher.startWhenReady(ctx)
		w.publisher = publisher
		return errNoWindowAgent
	}
	if err := publisher.start(ctx); err != nil {
		return err
	}
	w.publisher = publisher
	return nil
}

// end termina la ventana: retira su publicación remota, con un plazo, y suelta
// la referencia en cualquier caso. La última detiene el agente; si no puede,
// devuelve el error. No depende del contexto del comando, que ya pudo
// cancelarse al cerrar la terminal.
func (w *agentWindow) end() (err error) {
	if w == nil {
		return nil
	}
	defer func() { err = w.ref.release(context.Background(), true) }()
	if w.publisher != nil {
		w.publisher.stop()
	}
	return nil
}

// stopAgentWarning es el aviso de un agente que no se pudo detener, o vacío.
func stopAgentWarning(identityID, wsID catalog.ID, err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("no se pudo detener el agente SSH de %s: %s; `yoby open %s` lo reintenta", identityID, formatWorkspaceApplyError(err), wsID)
}

// checkPublicationPath comprueba que quepa en un socket Unix la ruta de la
// publicación de una ventana remota.
func checkPublicationPath(agentDir string) error {
	p := filepath.Join(agentDir, identity.PublishedSocketName("000000"))
	if len(p) > identity.MaxUnixSocketPathLen {
		return fmt.Errorf("la ruta del agente en el target, %s, tiene %d bytes (máximo %d); configura un `root` más corto en el target",
			p, len(p), identity.MaxUnixSocketPathLen)
	}
	return nil
}

// hangupContext mantiene vivo el proceso cuando se cierra su terminal, para
// que la ventana alcance a retirar y soltar el agente: SIGHUP cancela el
// contexto en vez de terminarlo. No usa signal.Ignore, que heredarían
// `docker` y `ssh`.
func hangupContext(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	if signal.Ignored(syscall.SIGHUP) {
		// Por ejemplo, con nohup.
		return ctx, cancel
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-sigs:
				cancel()
			case <-done:
				return
			}
		}
	}()
	return ctx, func() {
		signal.Stop(sigs)
		close(done)
		cancel()
	}
}

// profileKeys devuelve las llaves del perfil listas para cargar, o el error
// que las hace inutilizables (identity.no_keys, identity.key_not_found…).
func profileKeys(identityID catalog.ID, localCfg config.LocalConfig, homeDir string) ([]string, error) {
	keys, err := identity.ResolveKeys(identityID, localCfg, homeDir)
	if err != nil {
		if errors.Is(err, identity.ErrNoKeys) {
			return nil, WrapError(CategoryGeneral, "identity.no_keys", err.Error(), err)
		}
		return nil, WrapError(CategoryGeneral, "identity.invalid", err.Error(), err)
	}
	if err := checkIdentityKeys(identityID, keys); err != nil {
		return nil, err
	}
	return keys, nil
}

// needsNoAgent dice si al workspace no le hace falta un agente: el perfil no
// declara llaves en esta máquina y ningún repositorio del proyecto usa SSH.
func needsNoAgent(identityID catalog.ID, localCfg config.LocalConfig, proj catalog.Project) bool {
	return len(localCfg.Identities[identityID.String()].Keys) == 0 && len(workspace.SSHHostPatterns(proj.Repositories())) == 0
}

// windowAgentWarning es el aviso de una ventana que se conecta sin el agente
// del perfil, con cómo resolverlo.
func windowAgentWarning(ws catalog.Workspace, localCfg config.LocalConfig, err error) string {
	id := ws.Identity()
	switch {
	case errors.Is(err, errNoWindowAgent) && len(localCfg.Identities[id.String()].Keys) == 0:
		return fmt.Sprintf("la ventana queda sin el agente SSH de %s: local.toml no declara sus llaves; agrega `[identities.%s]` con `keys = [...]` y ejecuta `yoby open %s`", id, id, ws.ID())
	case errors.Is(err, errNoWindowAgent):
		return fmt.Sprintf("la ventana queda sin el agente SSH de %s porque no hay ninguno en marcha; ejecuta `yoby open %s` para arrancarlo", id, ws.ID())
	}
	return fmt.Sprintf("la ventana queda sin el agente SSH de %s: %s; cuando lo resuelvas, ejecuta `yoby open %s`", id, formatWorkspaceApplyError(err), ws.ID())
}

// printWarning escribe un aviso en la salida de progreso, si la hay.
func printWarning(w io.Writer, warning string) {
	if w != nil && warning != "" {
		_, _ = fmt.Fprintln(w, "Aviso: "+warning)
	}
}
