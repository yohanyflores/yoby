package local

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// El candado del control de un workspace (ADR-0045): como máximo un control
// vivo por workspace en el host, sea cual sea el entorno de cada proceso. Es
// un flock sobre `/tmp/yoby-<uid>/control/<ws>.lock`, que el kernel suelta al
// terminar el proceso de cualquier forma, también con SIGKILL. La ruta no
// depende de TMPDIR ni de XDG_RUNTIME_DIR.

// ErrControlRunning dice que el workspace ya tiene un control vivo.
var ErrControlRunning = errors.New("el workspace ya tiene un control vivo")

// DefaultControlBase es la carpeta privada del usuario que guarda los
// candados del control.
func DefaultControlBase(uid int) string {
	return filepath.Join("/tmp", fmt.Sprintf("yoby-%d", uid))
}

// ControlLock es el candado tomado; se suelta con Release o al terminar el
// proceso.
type ControlLock struct{ f *os.File }

// Release suelta el candado. Se puede llamar más de una vez.
func (l *ControlLock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = l.f.Close()
	l.f = nil
}

// AcquireControlLock toma el candado del control de ws bajo base. Si otro
// proceso lo tiene, devuelve ErrControlRunning.
func AcquireControlLock(base string, uid int, ws string) (*ControlLock, error) {
	f, err := openControlLock(base, uid, ws, true)
	if err != nil {
		return nil, err
	}
	if err := flockNB(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &ControlLock{f: f}, nil
}

// ControlRunning dice si el workspace ws tiene un control vivo: si otro
// proceso tiene su candado. No lo toma.
func ControlRunning(base string, uid int, ws string) (bool, error) {
	f, err := openControlLock(base, uid, ws, false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	switch err := flockNB(f); {
	case errors.Is(err, ErrControlRunning):
		return true, nil
	case err != nil:
		return false, err
	}
	return false, nil
}

func flockNB(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	for errors.Is(err, syscall.EINTR) {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return ErrControlRunning
	}
	if err != nil {
		return fmt.Errorf("no se pudo tomar el candado del control %s: %w", f.Name(), err)
	}
	return nil
}

// openControlLock abre el archivo del candado; con create crea la carpeta y
// el archivo. La carpeta debe ser del usuario, con 0700 y sin enlaces.
func openControlLock(base string, uid int, ws string, create bool) (*os.File, error) {
	if ws == "" || ws != filepath.Base(ws) || ws == "." || ws == ".." {
		return nil, fmt.Errorf("nombre de workspace inválido para el candado del control: %q", ws)
	}
	dir := filepath.Join(base, "control")
	for _, d := range []string{base, dir} {
		if err := ensurePrivateDir(d, uid, create); err != nil {
			return nil, err
		}
	}
	flags := os.O_RDWR | syscall.O_NOFOLLOW
	if create {
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(filepath.Join(dir, ws+".lock"), flags, 0o600)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// ensurePrivateDir comprueba que dir sea una carpeta real del usuario uid con
// permisos 0700; con create la crea si falta.
func ensurePrivateDir(dir string, uid int, create bool) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return err
		}
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("no se pudo crear %s: %w", dir, err)
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return fmt.Errorf("no se pudo inspeccionar %s: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%s no es una carpeta real", dir)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != uid {
		return fmt.Errorf("%s no es del usuario %d", dir, uid)
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("%s tiene permisos %04o; deben ser 0700", dir, info.Mode().Perm())
	}
	return nil
}
