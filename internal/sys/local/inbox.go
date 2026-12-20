package local

import (
	"errors"
	"fmt"
	"os"
	"path"
	"syscall"
)

// ErrInboxFull indica que se agotaron los nombres candidatos de un archivo.
var ErrInboxFull = errors.New("no quedan nombres libres en inbox/")

// Inbox es la carpeta inbox/ de un workspace, abierta sin seguir enlaces
// (ADR-0028). El contenedor la escribe: yoby solo crea archivos nuevos en
// ella, por su descriptor, sin reemplazar ni seguir lo que encuentra.
type Inbox struct {
	fd      int
	display string
}

// OpenInbox abre Root/WorkspaceRel/inbox por el recorrido anclado: ningún
// componente después de la raíz puede ser un enlace.
func OpenInbox(root, workspaceRel string) (*Inbox, error) {
	parts, err := anchoredParts(workspaceRel)
	if err != nil {
		return nil, err
	}
	fd, err := anchoredDir(root, append(parts, "inbox"), false, 0)
	if err != nil {
		return nil, err
	}
	return &Inbox{fd: fd, display: path.Join(root, workspaceRel, "inbox")}, nil
}

// Close suelta la carpeta.
func (in *Inbox) Close() error {
	if in.fd < 0 {
		return nil
	}
	err := syscall.Close(in.fd)
	in.fd = -1
	return err
}

// InboxFile es un archivo recién creado en inbox/.
type InboxFile struct {
	*os.File
	// Name es su nombre final.
	Name  string
	inbox *Inbox
	id    entryID
}

// Create crea un archivo nuevo con el primer nombre libre de candidate(0),
// candidate(1)… hasta candidate(max): con O_CREAT|O_EXCL|O_NOFOLLOW, así
// que un nombre ocupado, aunque sea por un enlace colgante, pasa al
// siguiente. Los permisos quedan en 0644.
func (in *Inbox) Create(candidate func(n int) string, max int) (*InboxFile, error) {
	for n := 0; n <= max; n++ {
		name := candidate(n)
		if err := singleComponent("el nombre del archivo", name); err != nil {
			return nil, err
		}
		fd, err := syscall.Openat(in.fd, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
		if errors.Is(err, syscall.EEXIST) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("no se pudo crear %s en %s: %w", name, in.display, err)
		}
		var st syscall.Stat_t
		if err := syscall.Fstat(fd, &st); err != nil {
			syscall.Close(fd)
			return nil, fmt.Errorf("no se pudo leer %s en %s: %w", name, in.display, err)
		}
		f := &InboxFile{File: os.NewFile(uintptr(fd), path.Join(in.display, name)), Name: name, inbox: in,
			id: entryID{exists: true, dev: uint64(st.Dev), ino: uint64(st.Ino)}}
		if err := syscall.Fchmod(fd, 0o644); err != nil {
			_ = f.Abort()
			return nil, fmt.Errorf("no se pudo dar permisos a %s en %s: %w", name, in.display, err)
		}
		return f, nil
	}
	return nil, fmt.Errorf("%w: %s y sus %d variantes están ocupados en %s", ErrInboxFull, candidate(0), max, in.display)
}

// Commit cierra el archivo completo.
func (f *InboxFile) Commit() error {
	if err := f.File.Close(); err != nil {
		_ = f.remove()
		return fmt.Errorf("no se pudo cerrar %s: %w", f.File.Name(), err)
	}
	return nil
}

// Abort cierra el archivo y lo borra de inbox/, solo si en su nombre sigue
// el mismo archivo (`dev:ino`): si el contenedor lo reemplazó, no lo toca.
func (f *InboxFile) Abort() error {
	_ = f.File.Close()
	return f.remove()
}

func (f *InboxFile) remove() error {
	if !sameEntry(f.inbox.fd, f.Name, f.id) {
		return nil
	}
	if err := syscall.Unlinkat(f.inbox.fd, f.Name); err != nil && !errors.Is(err, syscall.ENOENT) {
		return fmt.Errorf("no se pudo borrar %s a medio copiar: %w", f.File.Name(), err)
	}
	return nil
}
