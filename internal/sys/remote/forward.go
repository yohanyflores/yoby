package remote

import (
	"context"
	"fmt"
	"io"
	"sync"
)

// ForwardArgs son los argumentos de ssh que reenvían el socket del agente
// del host (localSocket) al target (remoteSocket), en una conexión propia
// (ADR-0006): sin conexión maestra, sin agente reenviado por la sesión y
// fallando si el reenvío no se puede abrir.
func ForwardArgs(alias, remoteSocket, localSocket string) []string {
	return []string{
		"-N", "-a",
		"-o", "ControlPath=none",
		"-o", "StreamLocalBindUnlink=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-R", remoteSocket + ":" + localSocket,
		"--", alias,
	}
}

// Forward es un reenvío del agente en curso.
type Forward struct {
	proc Proc
	done chan struct{}

	mu     sync.Mutex
	code   int
	err    error
	closed bool
}

// StartForward arranca el reenvío. No espera a que el socket exista en el
// target: eso lo comprueba el servidor.
func StartForward(r Runner, alias, remoteSocket, localSocket string) (*Forward, error) {
	proc, err := r.Start(context.Background(), ForwardArgs(alias, remoteSocket, localSocket))
	if err != nil {
		return nil, &Error{Kind: ErrSSHFailed, Message: fmt.Sprintf("no se pudo arrancar el reenvío del agente: %v", err), Err: err}
	}
	_ = proc.Stdin().Close()
	f := &Forward{proc: proc, done: make(chan struct{})}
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
	msg := fmt.Sprintf("el reenvío del agente terminó (código %d)", f.code)
	if f.err != nil {
		msg = "el reenvío del agente terminó"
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
