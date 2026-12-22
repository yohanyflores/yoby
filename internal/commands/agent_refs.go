package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

// Referencias al agente SSH de un perfil (ADR-0035, «Vida del agente»): cada
// ventana, y `open` mientras trabaja, sostiene un candado compartido en la
// máquina que la ejecuta. El sistema lo suelta solo si el proceso muere. La
// última que se suelta detiene el agente.
//
// Orden de los candados: workspace → referencias → agente.

const (
	// agentRefsName es el candado de las referencias; su clave es la carpeta
	// del socket propio, como la del candado del agente.
	agentRefsName = "_agente-ventanas"
	// agentHandoffPrefix nombra los archivos con que una ventana confirma que
	// ya tomó su referencia.
	agentHandoffPrefix = "_agente-traspaso-"
)

// handoffTimeout es cuánto sostiene `open` el agente hasta que la ventana que
// lanzó confirme.
var handoffTimeout = 30 * time.Second

// agentRef es una referencia tomada.
type agentRef struct {
	place agentPlace
	file  *os.File
	// alone indica que, al tomarla, nadie más sostenía el agente.
	alone bool
}

// hold toma una referencia al agente. Espera si la última ventana está
// deteniéndolo en ese momento.
func (a agentPlace) hold(ctx context.Context) (*agentRef, error) {
	uid := os.Getuid()
	for _, dir := range []string{a.lockBase, filepath.Join(a.lockBase, "locks")} {
		if err := ensureOwnedPrivateDir(dir, uid); err != nil {
			return nil, err
		}
	}
	path := sharedLockPath(a.lockBase, a.dir, agentRefsName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed", fmt.Sprintf("no se pudo abrir el lock %s: %v", path, err), err)
	}
	ref := &agentRef{place: a, file: f, alone: tryFlock(f, syscall.LOCK_EX) == nil}
	for {
		err := tryFlock(f, syscall.LOCK_SH)
		if err == nil {
			return ref, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, WrapError(CategoryGeneral, "workspace.lock_failed", fmt.Sprintf("no se pudo tomar el lock %s: %v", path, err), err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func tryFlock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// release suelta la referencia. Con stopIfLast, si era la última detiene el
// agente antes de que otro comando pueda tomar una. Convertir un candado no es
// atómico: de dos que se sueltan juntas, a lo sumo una lo consigue. Se puede
// llamar más de una vez.
func (r *agentRef) release(ctx context.Context, stopIfLast bool) error {
	if r == nil || r.file == nil {
		return nil
	}
	f := r.file
	r.file = nil
	defer f.Close()
	if !stopIfLast || tryFlock(f, syscall.LOCK_EX) != nil {
		return nil
	}
	return r.place.stop(ctx)
}

// Traspaso de la referencia de `open` a la ventana que lanza: `open` le pasa
// una marca, y la ventana crea un archivo con ella cuando ya tomó la suya.

var handoffMark = regexp.MustCompile(`^[0-9a-f]{16}$`)

func (a agentPlace) handoffPath(mark string) string {
	return filepath.Join(a.lockBase, "locks", agentHandoffPrefix+mark)
}

// confirmHandoff avisa a `open` que esta ventana ya sostiene el agente.
func (a agentPlace) confirmHandoff(mark string) error {
	return os.WriteFile(a.handoffPath(mark), nil, 0o600)
}

// awaitHandoff espera la confirmación de la ventana y dice si llegó. No tiene
// otros candados tomados que la referencia.
func (a agentPlace) awaitHandoff(ctx context.Context, mark string) bool {
	path := a.handoffPath(mark)
	defer os.Remove(path)
	deadline := time.NewTimer(handoffTimeout)
	defer deadline.Stop()
	for {
		if _, err := os.Lstat(path); err == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
}
