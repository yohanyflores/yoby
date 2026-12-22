package remote

import (
	"context"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Plazo del cierre de una publicación, contado desde que empieza (ADR-0035,
// «Cierre acotado»). OpenSSH no termina mientras haya un canal reenviado
// abierto, y un proceso del contenedor puede mantener uno contra el agente.
const (
	publicationCloseBudget = 5 * time.Second
	// publicationEOFWait y publicationTermWait son las partes del plazo que se
	// esperan después de cerrar la entrada y de SIGTERM; el resto es para
	// SIGKILL.
	publicationEOFWait  = 3 * time.Second
	publicationTermWait = time.Second
)

// PublicationOptions describe la conexión de una ventana que publica el agente
// del host en el target.
type PublicationOptions struct {
	Alias string
	// CopyPath es la copia de yoby ya subida al target y Fingerprint, su huella.
	CopyPath, Fingerprint string
	// Subcommand es el subcomando oculto del servidor.
	Subcommand string
	// LocalSocket es el socket del agente en el host; RemoteSocket, el que
	// sshd crea en el target.
	LocalSocket, RemoteSocket string
	Runner                    Runner
}

// PublicationArgs son los argumentos de ssh de esa conexión, sin la línea
// remota: una conexión propia, sin maestra ni agente del usuario, que no
// pregunta nada, falla si no puede abrir el reenvío y nota un corte en 15 s × 3.
func PublicationArgs(o PublicationOptions) []string {
	return []string{
		"-a", "-T",
		"-o", "ControlPath=none",
		"-o", "BatchMode=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-o", "ExitOnForwardFailure=yes",
		"-R", o.RemoteSocket + ":" + o.LocalSocket,
	}
}

// Publication es una conexión con el servidor del target que además lleva el
// reenvío del agente.
type Publication struct {
	Client *Client

	proc Proc
	done chan struct{}
	once sync.Once
}

// ConnectPublication arranca el servidor del protocolo con el reenvío. Si ctx
// termina antes de que el servidor salude, corta la conexión; después, la
// conexión dura hasta Close o hasta que se caiga.
func ConnectPublication(ctx context.Context, o PublicationOptions) (*Publication, error) {
	runner := &detachedRunner{Runner: o.Runner}
	opts := Options{Alias: o.Alias, Fingerprint: o.Fingerprint, Subcommand: o.Subcommand, Runner: runner, connArgs: PublicationArgs(o)}
	conn, _, err := opts.serve(ctx, o.CopyPath)
	if runner.release != nil {
		runner.release()
	}
	if err != nil {
		return nil, err
	}
	p := &Publication{Client: conn.Client, proc: conn.proc, done: make(chan struct{})}
	go func() {
		_, _ = p.proc.Wait()
		close(p.done)
	}()
	return p, nil
}

// detachedRunner arranca el proceso sin atarlo al contexto, que solo acota el
// arranque: mientras no se llama a release, su fin mata el proceso.
type detachedRunner struct {
	Runner
	release func() bool
}

func (r *detachedRunner) Start(ctx context.Context, args []string) (Proc, error) {
	proc, err := r.Runner.Start(context.WithoutCancel(ctx), args)
	if err != nil {
		return nil, err
	}
	r.release = context.AfterFunc(ctx, proc.Kill)
	return proc, nil
}

// Done se cierra cuando el ssh termina: un corte, si nadie llamó a Close.
func (p *Publication) Done() <-chan struct{} { return p.done }

// Diagnostic devuelve lo que ssh lleva escrito en su salida de errores.
func (p *Publication) Diagnostic() string { return p.proc.Stderr() }

// Close termina la conexión en a lo sumo publicationCloseBudget: cierra la
// entrada, con lo que el servidor retira la publicación, y si ssh sigue vivo
// lo termina con SIGTERM y después con SIGKILL.
func (p *Publication) Close() {
	p.once.Do(func() {
		start := time.Now()
		_ = p.proc.Stdin().Close()
		if p.wait(publicationEOFWait) {
			return
		}
		p.proc.Terminate()
		if p.wait(publicationTermWait) {
			return
		}
		p.proc.Kill()
		p.wait(publicationCloseBudget - time.Since(start))
	})
}

func (p *Publication) wait(d time.Duration) bool {
	select {
	case <-p.done:
		return true
	case <-time.After(d):
		return false
	}
}

// WindowRunner ejecuta el ssh que acompaña a una ventana: en su propia sesión,
// para que cerrar la terminal no lo mate antes de retirar la publicación, y
// atado al proceso de yoby, para que no lo sobreviva si termina de golpe
// (Pdeathsig, solo en Linux).
type WindowRunner struct{ ExecRunner }

func (WindowRunner) Start(ctx context.Context, args []string) (Proc, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGTERM}
	return StartProc(cmd)
}
