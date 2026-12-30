package local

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// ErrInboxFull indica que se agotaron los nombres candidatos de un archivo.
var ErrInboxFull = errors.New("no quedan nombres libres en inbox/")

// shownName es name como va en un mensaje: los nombres de inbox/ los pone el
// contenedor, y uno con caracteres de control va entre comillas y escapado.
func shownName(name string) string {
	if q := strconv.Quote(name); q != `"`+name+`"` {
		return q
	}
	return name
}

// ErrInboxChanged indica que en ese nombre de inbox/ ya no está el archivo
// que se listó: no está, no es un archivo regular o es otro.
var ErrInboxChanged = errors.New("el archivo cambió desde que se listó")

// Inbox es la carpeta inbox/ de un workspace, abierta sin seguir enlaces
// (ADR-0028). El contenedor la escribe: yoby crea archivos nuevos en ella,
// la lee, compara y borra solo por su descriptor, sin reemplazar ni seguir
// lo que encuentra (ADR-0029).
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
			return nil, fmt.Errorf("no se pudo crear %s en %s: %w", shownName(name), in.display, err)
		}
		var st syscall.Stat_t
		if err := syscall.Fstat(fd, &st); err != nil {
			syscall.Close(fd)
			return nil, fmt.Errorf("no se pudo leer %s en %s: %w", shownName(name), in.display, err)
		}
		f := &InboxFile{File: os.NewFile(uintptr(fd), path.Join(in.display, name)), Name: name, inbox: in,
			id: entryID{exists: true, dev: uint64(st.Dev), ino: uint64(st.Ino)}}
		if err := syscall.Fchmod(fd, 0o644); err != nil {
			_ = f.Abort()
			return nil, fmt.Errorf("no se pudo dar permisos a %s en %s: %w", shownName(name), in.display, err)
		}
		return f, nil
	}
	return nil, fmt.Errorf("%w: %s y sus %d variantes están ocupados en %s", ErrInboxFull, candidate(0), max, in.display)
}

// ID es la identidad (`dev:ino`) del archivo creado.
func (f *InboxFile) ID() InboxEntryID {
	return InboxEntryID{Dev: f.id.dev, Ino: f.id.ino}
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
// Un error al observar esa identidad, o al borrar, se devuelve.
func (f *InboxFile) Abort() error {
	_ = f.File.Close()
	return f.remove()
}

func (f *InboxFile) remove() error {
	_, err := f.inbox.removeIfSame(f.Name, f.ID())
	return err
}

// InboxEntryID es la identidad (`dev:ino`) de un archivo de inbox/.
type InboxEntryID struct {
	Dev, Ino uint64
}

// InboxEntry es un archivo regular de primer nivel de inbox/.
type InboxEntry struct {
	Name    string
	Size    int64
	ModTime time.Time
	ID      InboxEntryID
}

// inboxObserveHook, si no es nil, corre antes de observar la identidad de un
// nombre al descartarlo o borrarlo; un error que devuelva hace de error al
// observar (pruebas).
var inboxObserveHook func(name string) error

// observeSame dice si en name sigue el archivo want, sin seguir enlaces.
// Un nombre ausente u ocupado por otro archivo da false sin error; un fallo
// al observar se devuelve, para no confundirlo con «otro archivo».
func (in *Inbox) observeSame(name string, want InboxEntryID) (bool, error) {
	if inboxObserveHook != nil {
		if err := inboxObserveHook(name); err != nil {
			return false, err
		}
	}
	exists, st, err := identityAt(in.fd, name)
	if err != nil {
		return false, err
	}
	return exists && uint64(st.Dev) == want.Dev && uint64(st.Ino) == want.Ino, nil
}

// removeIfSame borra name solo si en él sigue want. Devuelve si lo borró.
func (in *Inbox) removeIfSame(name string, want InboxEntryID) (bool, error) {
	same, err := in.observeSame(name, want)
	if err != nil {
		return false, fmt.Errorf("no se pudo comprobar %s en %s: %w", shownName(name), in.display, err)
	}
	if !same {
		return false, nil
	}
	if err := syscall.Unlinkat(in.fd, name); err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return false, nil
		}
		return false, fmt.Errorf("no se pudo borrar %s en %s: %w", shownName(name), in.display, err)
	}
	return true, nil
}

// Remove borra el archivo name de inbox/ solo si sigue siendo id (ADR-0029,
// «Reparto entre host y target»). Devuelve true si lo borró, y false sin
// error si ya no está o es otro archivo (omitido). Un nombre que no es un
// único componente, o un fallo al observar o al borrar, da error.
func (in *Inbox) Remove(name string, id InboxEntryID) (bool, error) {
	if err := singleComponent("el nombre del archivo", name); err != nil {
		return false, err
	}
	return in.removeIfSame(name, id)
}

// openReadableDir abre la propia carpeta para leerla: el descriptor de
// Inbox es O_PATH, que no se puede leer, y uno compartido compartiría la
// posición entre recorridos.
func (in *Inbox) openReadableDir() (*os.File, error) {
	fd, err := syscall.Openat(in.fd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", in.display, err)
	}
	return os.NewFile(uintptr(fd), in.display), nil
}

// Entries devuelve los archivos regulares de primer nivel de inbox/, en el
// orden del directorio, sin seguir enlaces: las carpetas, los enlaces y lo
// que no es un archivo regular se omiten, igual que un nombre que
// desaparece mientras se recorre.
func (in *Inbox) Entries() ([]InboxEntry, error) {
	dir, err := in.openReadableDir()
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", in.display, err)
	}
	dirfd := int(dir.Fd())
	var out []InboxEntry
	for _, name := range names {
		exists, st, err := identityAt(dirfd, name)
		if err != nil {
			return nil, fmt.Errorf("no se pudo leer %s en %s: %w", shownName(name), in.display, err)
		}
		if !exists || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
			continue
		}
		out = append(out, InboxEntry{
			Name:    name,
			Size:    st.Size,
			ModTime: time.Unix(st.Mtim.Sec, st.Mtim.Nsec),
			ID:      InboxEntryID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)},
		})
	}
	return out, nil
}

// Read lee como mucho limit bytes del comienzo del archivo e, sin seguir
// enlaces y solo si sigue siendo el que devolvió Entries: el mismo `dev:ino`,
// tamaño y fecha, comprobados sobre su descriptor antes y después de leer.
// Si no, da ErrInboxChanged.
func (in *Inbox) Read(e InboxEntry, limit int64) ([]byte, error) {
	if err := singleComponent("el nombre del archivo", e.Name); err != nil {
		return nil, err
	}
	fail := func(err error) error {
		return fmt.Errorf("no se pudo leer %s en %s: %w", shownName(e.Name), in.display, err)
	}
	// O_NONBLOCK: abrir un FIFO sin escritor no espera.
	fd, err := syscall.Openat(in.fd, e.Name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	switch {
	case errors.Is(err, syscall.ENOENT), errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENXIO):
		// Ya no está, o en su lugar hay un enlace o un socket.
		return nil, fail(ErrInboxChanged)
	case err != nil:
		return nil, fail(err)
	}
	// Con el nombre de la carpeta: el del archivo iría sin escapar en sus errores.
	f := os.NewFile(uintptr(fd), in.display)
	defer f.Close()
	same := func() error {
		var st syscall.Stat_t
		if err := syscall.Fstat(fd, &st); err != nil {
			return err
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFREG ||
			(InboxEntryID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)}) != e.ID ||
			st.Size != e.Size || !time.Unix(st.Mtim.Sec, st.Mtim.Nsec).Equal(e.ModTime) {
			return ErrInboxChanged
		}
		return nil
	}
	if err := same(); err != nil {
		return nil, fail(err)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, fail(err)
	}
	if err := same(); err != nil {
		return nil, fail(err)
	}
	return data, nil
}

// FindSame busca en inbox/ un archivo regular de primer nivel con tamaño
// size y SHA-256 sum (ADR-0029, «Contenido repetido»): solo entre los
// nombres que acepta eligible, sin el archivo exclude, prefiriendo el nombre
// preferred y, si no, el primero por nombre. Cada candidato se abre sin
// seguir enlaces y debe ser regular sobre su descriptor; uno que no se puede
// abrir o leer no cuenta. Devuelve el nombre, o "" si no hay ninguno.
func (in *Inbox) FindSame(size int64, sum [sha256.Size]byte, preferred string, exclude InboxEntryID, eligible func(string) bool) (string, error) {
	entries, err := in.Entries()
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range entries {
		if e.Size == size && e.ID != exclude && eligible(e.Name) {
			names = append(names, e.Name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == preferred:
			return -1
		case b == preferred:
			return 1
		case a < b:
			return -1
		}
		return 1
	})
	for _, name := range names {
		if in.sameContent(name, size, sum, exclude) {
			return name, nil
		}
	}
	return "", nil
}

// sameContent dice si name, abierto sin seguir enlaces, es un archivo
// regular distinto de exclude con tamaño size y SHA-256 sum. Cualquier
// fallo al abrir o leer cuenta como distinto.
func (in *Inbox) sameContent(name string, size int64, sum [sha256.Size]byte, exclude InboxEntryID) bool {
	fd, err := syscall.Openat(in.fd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	f := os.NewFile(uintptr(fd), path.Join(in.display, name))
	defer f.Close()
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size != size {
		return false
	}
	if (InboxEntryID{Dev: uint64(st.Dev), Ino: uint64(st.Ino)}) == exclude {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, size+1))
	if err != nil || n != size {
		return false
	}
	return [sha256.Size]byte(h.Sum(nil)) == sum
}
