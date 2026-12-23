package local

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"github.com/yohanyflores/yoby/internal/plan"
)

// oPath es O_PATH de Linux (igual en amd64 y arm64): abre una carpeta solo
// para recorrerla, con permiso de búsqueda y sin permiso de lectura.
// atRemovedir es AT_REMOVEDIR de Linux para unlinkat sobre directorios vacíos.
const (
	oPath       = 0x200000
	atRemovedir = 0x200
)

func unlinkDirAt(dirfd int, name string) error {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall(syscall.SYS_UNLINKAT, uintptr(dirfd), uintptr(unsafe.Pointer(p)), uintptr(atRemovedir))
	if errno == 0 || errno == syscall.ENOENT {
		return nil
	}
	return errno
}

// anchoredParts valida la ruta relativa de un paso anclado.
func anchoredParts(rel string) ([]string, error) {
	if rel == "" || strings.HasPrefix(rel, "/") {
		return nil, fmt.Errorf("la ruta anclada %q debe ser relativa y no vacía", rel)
	}
	if path.Clean(rel) != rel {
		return nil, fmt.Errorf("la ruta anclada %q no está normalizada", rel)
	}
	parts := strings.Split(rel, "/")
	if slices.Contains(parts, "..") {
		return nil, fmt.Errorf("la ruta anclada %q escapa de su raíz", rel)
	}
	return parts, nil
}

// anchoredDir abre root y recorre dirs desde su descriptor, una carpeta
// relativa a la anterior y sin seguir enlaces. Con create, crea las que
// faltan con perm y, si recordUndo está activo, registra su borrado anclado.
// Devuelve un descriptor O_PATH de la última carpeta.
func anchoredDir(root string, dirs []string, create bool, perm fs.FileMode) (int, error) {
	return anchoredDirWithUndo(root, dirs, create, perm, nil, false)
}

func anchoredDirWithUndo(root string, dirs []string, create bool, perm fs.FileMode, state *runState, recordUndo bool) (int, error) {
	fd, err := syscall.Open(root, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("no se pudo abrir la raíz %s: %w", root, err)
	}
	for i, name := range dirs {
		next, err := syscall.Openat(fd, name, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if errors.Is(err, syscall.ENOENT) && create {
			mkErr := syscall.Mkdirat(fd, name, uint32(perm.Perm()))
			if mkErr != nil && !errors.Is(mkErr, syscall.EEXIST) {
				syscall.Close(fd)
				return -1, fmt.Errorf("no se pudo crear %s: %w", path.Join(dirs[:i+1]...), mkErr)
			}
			if mkErr == nil && recordUndo && state != nil {
				kept, _, keepErr := keepDir(state, fd)
				if keepErr != nil {
					_ = unlinkDirAt(fd, name)
					syscall.Close(fd)
					return -1, keepErr
				}
				entryName := name
				display := path.Join(append([]string{root}, dirs[:i+1]...)...)
				state.undo = append(state.undo, undoAction{
					path: display,
					fn: func() error {
						return unlinkDirAt(kept, entryName)
					},
				})
			}
			next, err = syscall.Openat(fd, name, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		}
		if err != nil {
			syscall.Close(fd)
			what := path.Join(dirs[:i+1]...)
			if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
				return -1, fmt.Errorf("%s en %s no es una carpeta real (¿un enlace simbólico?)", what, root)
			}
			return -1, fmt.Errorf("no se pudo abrir %s en %s: %w", what, root, err)
		}
		syscall.Close(fd)
		fd = next
	}
	return fd, nil
}

// anchoredEntry describe lo que hay en name dentro de dirfd, sin seguirlo.
type anchoredEntry struct {
	exists  bool
	regular bool
	data    []byte
	perm    fs.FileMode
	dev     uint64
	ino     uint64
}

// identityAt devuelve el dispositivo y el inodo de name en dirfd, sin
// seguirlo; exists es false si no hay nada.
func identityAt(dirfd int, name string) (exists bool, st syscall.Stat_t, err error) {
	pfd, err := syscall.Openat(dirfd, name, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ENOENT) {
		return false, st, nil
	}
	if err != nil {
		return false, st, err
	}
	defer syscall.Close(pfd)
	err = syscall.Fstat(pfd, &st)
	return err == nil, st, err
}

// statAnchored observa name en dirfd sin seguir enlaces y, si es un archivo
// regular, lee su contenido. El tipo se comprueba también sobre el
// descriptor que se lee, y debe ser el mismo inodo que se observó.
func statAnchored(dirfd int, name string) (anchoredEntry, error) {
	return statAnchoredMax(dirfd, name, math.MaxInt64-1)
}

// errAnchoredTooLarge indica que un archivo supera el tope de statAnchoredMax.
var errAnchoredTooLarge = errors.New("el archivo supera el tamaño máximo")

// statAnchoredMax es statAnchored con un tope para lo que se lee.
func statAnchoredMax(dirfd int, name string, max int64) (anchoredEntry, error) {
	exists, st, err := identityAt(dirfd, name)
	if err != nil || !exists {
		return anchoredEntry{}, err
	}
	entry := anchoredEntry{exists: true, dev: uint64(st.Dev), ino: uint64(st.Ino)}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return entry, nil
	}
	if statAnchoredHook != nil {
		statAnchoredHook(name)
	}
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return anchoredEntry{}, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var rst syscall.Stat_t
	if err := syscall.Fstat(fd, &rst); err != nil {
		return anchoredEntry{}, err
	}
	if rst.Mode&syscall.S_IFMT != syscall.S_IFREG || rst.Dev != st.Dev || rst.Ino != st.Ino {
		return anchoredEntry{}, fmt.Errorf("%s cambió mientras se leía", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return anchoredEntry{}, err
	}
	if int64(len(data)) > max {
		return anchoredEntry{}, errAnchoredTooLarge
	}
	entry.regular = true
	entry.data = data
	entry.perm = fs.FileMode(rst.Mode).Perm()
	return entry, nil
}

// writeAnchored escribe data en name dentro de dirfd: un temporal exclusivo,
// su permiso, fsync y renameat. Nunca sigue un enlace. Devuelve la identidad
// del archivo escrito.
func writeAnchored(dirfd int, name string, data []byte, perm fs.FileMode) (uint64, uint64, error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return 0, 0, err
	}
	tmp := ".yoby-atomic-" + hex.EncodeToString(suffix[:]) + ".tmp"
	fd, err := syscall.Openat(dirfd, tmp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, uint32(perm.Perm()))
	if err != nil {
		return 0, 0, err
	}
	f := os.NewFile(uintptr(fd), tmp)
	fail := func(err error) (uint64, uint64, error) {
		f.Close()
		_ = syscall.Unlinkat(dirfd, tmp)
		return 0, 0, err
	}
	if err := syscall.Fchmod(fd, uint32(perm.Perm())); err != nil {
		return fail(err)
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = syscall.Unlinkat(dirfd, tmp)
		return 0, 0, err
	}
	if err := syscall.Renameat(dirfd, tmp, dirfd, name); err != nil {
		_ = syscall.Unlinkat(dirfd, tmp)
		return 0, 0, err
	}
	return uint64(st.Dev), uint64(st.Ino), nil
}

// openAnchoredParent abre la carpeta que contiene rel, sin crear nada.
func openAnchoredParent(root, rel string) (int, string, error) {
	parts, err := anchoredParts(rel)
	if err != nil {
		return -1, "", err
	}
	fd, err := anchoredDir(root, parts[:len(parts)-1], false, 0)
	return fd, parts[len(parts)-1], err
}

// dirKey identifica una carpeta por dispositivo e inodo.
type dirKey struct{ dev, ino uint64 }

// entryKey identifica un archivo por su carpeta y su nombre.
type entryKey struct {
	dir  dirKey
	name string
}

// entryID es la identidad de un archivo: ausente, o dispositivo e inodo.
type entryID struct {
	exists   bool
	dev, ino uint64
}

// anchoredState comparte, entre los pasos anclados de una ejecución, un
// descriptor por carpeta (para no agotar descriptores con muchos pasos en la
// misma) y la identidad que cada archivo debe tener cuando le toque a su
// deshacer: la que dejó el último paso o el último deshacer.
type anchoredState struct {
	dirs    map[dirKey]int
	current map[entryKey]entryID
}

// keepDir devuelve un descriptor de la carpeta de dirfd que dura hasta el
// final de Apply, compartido por todos los pasos de esa carpeta: una acción
// de deshacer revierte en ella aunque otro proceso la renombre o la sustituya.
func keepDir(state *runState, dirfd int) (int, dirKey, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(dirfd, &st); err != nil {
		return -1, dirKey{}, err
	}
	key := dirKey{dev: uint64(st.Dev), ino: uint64(st.Ino)}
	if state.anchored.dirs == nil {
		state.anchored.dirs = map[dirKey]int{}
		state.anchored.current = map[entryKey]entryID{}
	}
	if fd, ok := state.anchored.dirs[key]; ok {
		return fd, key, nil
	}
	dup, err := syscall.Dup(dirfd)
	if err != nil {
		return -1, dirKey{}, err
	}
	syscall.CloseOnExec(dup)
	state.anchored.dirs[key] = dup
	state.release = append(state.release, func() { syscall.Close(dup) })
	return dup, key, nil
}

// restoreAnchored deja name, en la carpeta abierta dirfd, como estaba antes
// del paso (prev). Solo revierte si lo que hay ahora es lo que se espera
// (want: lo que dejó el paso o el deshacer posterior); si otro proceso lo
// cambió, no lo toca y falla. Devuelve la identidad que deja.
func restoreAnchored(dirfd int, name, display string, prev anchoredEntry, want entryID) (entryID, error) {
	exists, st, err := identityAt(dirfd, name)
	if err != nil {
		return entryID{}, err
	}
	now := entryID{exists: exists}
	if exists {
		now.dev, now.ino = uint64(st.Dev), uint64(st.Ino)
	}
	if now != want {
		if want.exists {
			return entryID{}, fmt.Errorf("%s cambió después de escribirlo; no se revierte", display)
		}
		return entryID{}, fmt.Errorf("%s reapareció después de borrarlo; no se revierte", display)
	}
	if !prev.exists {
		if err := syscall.Unlinkat(dirfd, name); err != nil {
			return entryID{}, err
		}
		return entryID{}, nil
	}
	dev, ino, err := writeAnchored(dirfd, name, prev.data, prev.perm)
	if err != nil {
		return entryID{}, err
	}
	return entryID{exists: true, dev: dev, ino: ino}, nil
}

// recordAnchoredUndo registra el deshacer de un paso que dejó name con la
// identidad after: al revertir, comprueba la identidad esperada en ese
// momento y, si repone el archivo, la actualiza para el deshacer anterior.
func recordAnchoredUndo(state *runState, kept int, key dirKey, name, display string, prev anchoredEntry, after entryID) {
	ek := entryKey{dir: key, name: name}
	state.anchored.current[ek] = after
	state.undo = append(state.undo, undoAction{
		path: display,
		fn: func() error {
			left, err := restoreAnchored(kept, name, display, prev, state.anchored.current[ek])
			if err != nil {
				return err
			}
			state.anchored.current[ek] = left
			return nil
		},
	})
}

// anchoredStepHook, si no es nil, corre después de cada paso anclado, y
// statAnchoredHook entre la observación de un archivo y su lectura (pruebas
// de sustituciones concurrentes).
var (
	anchoredStepHook func(step plan.Step)
	statAnchoredHook func(name string)
)

func (e *Executor) applyAnchored(step plan.Step, state *runState, recordUndo bool) error {
	err := e.applyAnchoredStep(step, state, recordUndo)
	if err == nil && anchoredStepHook != nil {
		anchoredStepHook(step)
	}
	return err
}

func (e *Executor) applyAnchoredStep(step plan.Step, state *runState, recordUndo bool) error {
	switch s := step.(type) {
	case plan.AnchoredMkdirStep:
		parts, err := anchoredParts(s.Rel)
		if err != nil {
			return err
		}
		perm := s.Perm
		if perm == 0 {
			perm = defaultDirPerm
		}
		fd, err := anchoredDirWithUndo(s.Root, parts, true, perm, state, recordUndo)
		if err != nil {
			return err
		}
		return syscall.Close(fd)

	case plan.AnchoredWriteStep:
		dirfd, name, err := openAnchoredParent(s.Root, s.Rel)
		if err != nil {
			return err
		}
		defer syscall.Close(dirfd)
		prev, err := statAnchored(dirfd, name)
		if err != nil {
			return err
		}
		if prev.exists && !prev.regular {
			return fmt.Errorf("%s en %s existe y no es un archivo regular", s.Rel, s.Root)
		}
		perm := s.Perm
		if perm == 0 {
			perm = defaultFilePerm
		}
		var kept int
		var key dirKey
		if recordUndo {
			if kept, key, err = keepDir(state, dirfd); err != nil {
				return err
			}
		}
		dev, ino, err := writeAnchored(dirfd, name, s.Data, perm)
		if err != nil {
			return err
		}
		if recordUndo {
			recordAnchoredUndo(state, kept, key, name, path.Join(s.Root, s.Rel), prev, entryID{exists: true, dev: dev, ino: ino})
		}
		return nil

	case plan.AnchoredRemoveStep:
		dirfd, name, err := openAnchoredParent(s.Root, s.Rel)
		if err != nil {
			return err
		}
		defer syscall.Close(dirfd)
		prev, err := statAnchored(dirfd, name)
		if err != nil {
			return err
		}
		if !prev.exists {
			return nil
		}
		if !prev.regular {
			return fmt.Errorf("%s en %s no es un archivo regular; no se borra", s.Rel, s.Root)
		}
		var kept int
		var key dirKey
		if recordUndo {
			if kept, key, err = keepDir(state, dirfd); err != nil {
				return err
			}
		}
		if err := syscall.Unlinkat(dirfd, name); err != nil {
			return err
		}
		if recordUndo {
			recordAnchoredUndo(state, kept, key, name, path.Join(s.Root, s.Rel), prev, entryID{})
		}
		return nil

	case plan.AnchoredRmdirStep:
		dirfd, name, err := openAnchoredParent(s.Root, s.Rel)
		if err != nil {
			if errors.Is(err, syscall.ENOENT) {
				return nil
			}
			return err
		}
		defer syscall.Close(dirfd)
		exists, st, err := identityAt(dirfd, name)
		if err != nil || !exists {
			return err
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
			return fmt.Errorf("%s en %s no es una carpeta real; no se borra", s.Rel, s.Root)
		}
		if err := unlinkDirAt(dirfd, name); err != nil {
			if s.IgnoreNotEmpty && (errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST)) {
				return nil
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("paso anclado no soportado: %T", step)
}
