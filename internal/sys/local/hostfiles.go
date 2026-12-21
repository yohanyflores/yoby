package local

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// Archivos del host de `yoby send` y `yoby receive` (ADR-0028). El host es
// siempre la máquina que ejecuta yoby.

// ErrNotRegular indica una ruta que no es un archivo regular.
var ErrNotRegular = errors.New("no es un archivo regular")

// OpenHostFile abre para leer un archivo regular del host, siguiendo
// enlaces, y devuelve su tamaño. Una carpeta, un FIFO o un dispositivo dan
// ErrNotRegular, sin bloquearse al abrirlos; una ruta que falta,
// fs.ErrNotExist.
func OpenHostFile(path string) (*os.File, int64, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, 0, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return regularHostFile(fd, path)
}

// regularHostFile comprueba que fd sea un archivo regular, le quita
// O_NONBLOCK y lo devuelve con su tamaño; si no, lo cierra.
func regularHostFile(fd int, path string) (*os.File, int64, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		syscall.Close(fd)
		return nil, 0, &fs.PathError{Op: "stat", Path: path, Err: err}
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		syscall.Close(fd)
		return nil, 0, fmt.Errorf("%s: %w", path, ErrNotRegular)
	}
	if err := syscall.SetNonblock(fd, false); err != nil {
		syscall.Close(fd)
		return nil, 0, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), st.Size, nil
}

// ResolveHostPath devuelve la ruta efectiva de path en el host, sin
// enlaces simbólicos en ningún componente.
func ResolveHostPath(path string) (string, error) {
	// Sin Clean previo: `enlace/..` sube desde el destino del enlace, como
	// en el sistema de archivos.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(real)
}

// OpenResolvedHostFile es OpenHostFile para una ruta ya resuelta con
// ResolveHostPath: falla si algún componente es un enlace
// (RESOLVE_NO_SYMLINKS), así que lo que se lee es el archivo cuya ruta se
// confirmó, aunque algo cambie un enlace después.
func OpenResolvedHostFile(path string) (*os.File, int64, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return nil, 0, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return regularHostFile(fd, path)
}

// StatHostDir dice si path es una carpeta del host (siguiendo enlaces).
// Una ruta que falta da false sin error.
func StatHostDir(path string) (bool, error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return st.IsDir(), nil
}

// HostPathExists dice si hay algo en path del host, sin seguir un enlace.
func HostPathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// ReceiveFile es un temporal en la carpeta de destino del host: el archivo
// final aparece solo al publicarlo, completo y sin reemplazar nada.
type ReceiveFile struct {
	*os.File
	dir  *os.File
	temp string
	done bool
}

// CreateReceiveTemp crea un temporal nuevo en dir.
func CreateReceiveTemp(dir string) (*ReceiveFile, error) {
	d, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	for range 10 {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			d.Close()
			return nil, err
		}
		name := ".yoby-receive-" + hex.EncodeToString(b[:])
		fd, err := unix.Openat(int(d.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o644)
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		if err != nil {
			d.Close()
			return nil, &fs.PathError{Op: "create", Path: filepath.Join(dir, name), Err: err}
		}
		return &ReceiveFile{File: os.NewFile(uintptr(fd), filepath.Join(dir, name)), dir: d, temp: name}, nil
	}
	d.Close()
	return nil, fmt.Errorf("no se pudo crear un temporal en %s", dir)
}

// Publish cierra el temporal y lo publica como name en su carpeta sin
// reemplazar (`renameat2` con RENAME_NOREPLACE). Si name existe, borra el
// temporal y devuelve un error que envuelve fs.ErrExist.
func (f *ReceiveFile) Publish(name string) error {
	_, err := f.PublishFree(func(int) string { return name }, 0)
	return err
}

// PublishFree cierra el temporal y lo publica sin reemplazar con el primer
// nombre libre entre candidate(0) … candidate(max): ante un nombre ocupado
// (también por un enlace, que no se sigue), reintenta el renombrado sobre el
// mismo temporal. Devuelve el nombre elegido. Solo al agotar los intentos, o
// ante otro error, borra el temporal; sin nombre libre, el error envuelve
// fs.ErrExist.
func (f *ReceiveFile) PublishFree(candidate func(n int) string, max int) (string, error) {
	if err := f.File.Sync(); err != nil {
		_ = f.Discard()
		return "", err
	}
	if err := f.File.Close(); err != nil {
		_ = f.Discard()
		return "", err
	}
	dir := filepath.Dir(f.File.Name())
	dirfd := int(f.dir.Fd())
	var last string
	for n := 0; n <= max; n++ {
		name := candidate(n)
		if err := singleComponent("el nombre de destino", name); err != nil {
			_ = f.Discard()
			return "", err
		}
		last = name
		err := unix.Renameat2(dirfd, f.temp, dirfd, name, unix.RENAME_NOREPLACE)
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		if err != nil {
			_ = f.Discard()
			return "", &fs.PathError{Op: "rename", Path: filepath.Join(dir, name), Err: err}
		}
		f.done = true
		return name, f.dir.Close()
	}
	_ = f.Discard()
	return "", fmt.Errorf("%s: %w", filepath.Join(dir, last), fs.ErrExist)
}

// EnsureHostDir crea la carpeta dir del host, con sus padres, si falta
// (0755), y comprueba que sea una carpeta.
func EnsureHostDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s no es una carpeta", dir)
	}
	return nil
}

// Discard cierra y borra el temporal.
func (f *ReceiveFile) Discard() error {
	if f.done {
		return nil
	}
	f.done = true
	_ = f.File.Close()
	err := unix.Unlinkat(int(f.dir.Fd()), f.temp, 0)
	_ = f.dir.Close()
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	return err
}
