package remote

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"sync"
)

// ForwardArgs son los argumentos de ssh que reenvían el socket del agente
// del host (localSocket) al target (remoteSocket), en una conexión propia
// (ADR-0006): sin conexión maestra, sin agente reenviado por la sesión y
// fallando si el reenvío no se puede abrir. Con batch, ssh no pregunta nada
// (ADR-0038).
func ForwardArgs(alias, remoteSocket, localSocket string, batch bool) []string {
	args := []string{
		"-N", "-a",
		"-o", "ControlPath=none",
		"-o", "StreamLocalBindUnlink=yes",
		"-o", "ExitOnForwardFailure=yes",
	}
	if batch {
		args = append(args, "-o", "BatchMode=yes")
	}
	return append(args, "-R", remoteSocket+":"+localSocket, "--", alias)
}

// PortForward es un puerto reenviado: 127.0.0.1:Local del host hacia
// Host:Port, visto desde el target.
type PortForward struct {
	Local uint16
	Host  netip.Addr
	Port  uint16
}

// PortForwardArgs son los argumentos de ssh que reenvían cada puerto local
// del host, solo en 127.0.0.1, hacia su destino en el target (ADR-0030): una
// conexión propia, sin agente, que falla si algún puerto no se puede abrir y
// que nota una conexión muerta en menos de un minuto.
func PortForwardArgs(alias string, forwards []PortForward) []string {
	args := []string{
		"-N", "-a",
		"-o", "ControlPath=none",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
	}
	for _, f := range forwards {
		host := f.Host.String()
		if f.Host.Is6() {
			host = "[" + host + "]"
		}
		args = append(args, "-L", "127.0.0.1:"+strconv.Itoa(int(f.Local))+":"+host+":"+strconv.Itoa(int(f.Port)))
	}
	return append(args, "--", alias)
}

// Forward es un reenvío en curso: el del agente o el de puertos.
type Forward struct {
	proc Proc
	done chan struct{}
	// what nombra el reenvío en los mensajes.
	what string

	mu     sync.Mutex
	code   int
	err    error
	closed bool
}

// StartForward arranca el reenvío. No espera a que el socket exista en el
// target: eso lo comprueba el servidor.
func StartForward(r Runner, alias, remoteSocket, localSocket string, batch bool) (*Forward, error) {
	return startForward(r, ForwardArgs(alias, remoteSocket, localSocket, batch), "el reenvío del agente")
}

// StartPortForward arranca el reenvío de puertos. No espera a que los
// puertos locales escuchen: eso lo comprueba quien llama.
func StartPortForward(r Runner, alias string, forwards []PortForward) (*Forward, error) {
	return startForward(r, PortForwardArgs(alias, forwards), "el reenvío de puertos")
}

func startForward(r Runner, args []string, what string) (*Forward, error) {
	proc, err := r.Start(context.Background(), args)
	if err != nil {
		return nil, &Error{Kind: ErrSSHFailed, Message: fmt.Sprintf("no se pudo arrancar %s: %v", what, err), Err: err}
	}
	_ = proc.Stdin().Close()
	f := &Forward{proc: proc, done: make(chan struct{}), what: what}
	go func() {
		_, _ = io.Copy(io.Discard, proc.Stdout())
		code, err := proc.Wait()
		f.mu.Lock()
		f.code, f.err = code, err
		f.mu.Unlock()
		close(f.done)
	}()
	return f, nil
}

// Done se cierra cuando termina el ssh del reenvío.
func (f *Forward) Done() <-chan struct{} { return f.done }

// Failure describe, después de Done, por qué terminó el reenvío. Si lo
// cerró Close, devuelve nil.
func (f *Forward) Failure() error {
	select {
	case <-f.done:
	default:
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	msg := fmt.Sprintf("%s terminó (código %d)", f.what, f.code)
	if f.err != nil {
		msg = f.what + " terminó"
	}
	return &Error{Kind: ErrSSHFailed, Message: msg, Diagnostic: f.proc.Stderr(), Err: f.err}
}

// Diagnostic devuelve lo que el ssh del reenvío escribió hasta ahora en su
// salida de errores.
func (f *Forward) Diagnostic() string { return f.proc.Stderr() }

// Close termina el reenvío y espera a que el proceso termine.
func (f *Forward) Close() {
	f.mu.Lock()
	select {
	case <-f.done:
	default:
		f.closed = true
	}
	f.mu.Unlock()
	f.proc.Kill()
	<-f.done
}
