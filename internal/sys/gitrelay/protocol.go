package gitrelay

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

const (
	// ProtocolVersion es la versión vigente del protocolo del relevo.
	ProtocolVersion = 1

	// MaxFrameSize es el tope máximo de un mensaje JSON en el cable (64 MiB).
	MaxFrameSize = 64 * 1024 * 1024
)

const (
	OpHello           = "hello"
	OpGit             = "git"
	OpProcStart       = "proc.start"
	OpProcWrite       = "proc.write"
	OpProcRead        = "proc.read"
	OpProcCloseStdin  = "proc.close_stdin"
	OpProcWait        = "proc.wait"
	OpProcKill        = "proc.kill"
	OpWorktreeRelease = "worktree.release"
)

const (
	ErrorKindDirMissing   = "dir_missing"
	ErrorKindIncompatible = "git_incompatible"
	ErrorKindExit         = "exit_error"
	ErrorKindOpError      = "op_error"
	ErrorKindProtocol     = "protocol"
)

// ErrFrameTooLarge indica que un marco supera MaxFrameSize o tiene tamaño cero.
var ErrFrameTooLarge = fmt.Errorf("%w: tamaño de mensaje inválido o superior a 64 MiB", git.ErrRelay)

// Identity contiene la identidad global del usuario leída en el target para
// escribirla en el .gitconfig temporal del relevo mediante `git config --file`.
type Identity struct {
	UserName       string `json:"user_name,omitempty"`
	UserEmail      string `json:"user_email,omitempty"`
	AuthorName     string `json:"author_name,omitempty"`
	AuthorEmail    string `json:"author_email,omitempty"`
	CommitterName  string `json:"committer_name,omitempty"`
	CommitterEmail string `json:"committer_email,omitempty"`
}

// HelloConfig describe los parámetros del saludo inicial entre cliente y servidor.
type HelloConfig struct {
	Version    int
	Identity   Identity
	MountPaths []string
}

// Request representa un mensaje enviado por el cliente al servidor del relevo.
type Request struct {
	Op string `json:"op"`

	// Saludo ("hello")
	Version    int      `json:"version,omitempty"`
	Identity   Identity `json:"identity,omitempty"`
	MountPaths []string `json:"mount_paths,omitempty"`

	// Ejecución de Git ("git" y "proc.start"). Dir y Args viajan como bytes
	// crudos (base64 en JSON) para no corromper rutas ni argumentos no UTF-8.
	Dir      []byte            `json:"dir,omitempty"`
	Args     [][]byte          `json:"args,omitempty"`
	ExtraEnv map[string]string `json:"extra_env,omitempty"`
	Stdin    []byte            `json:"stdin,omitempty"`

	// Operaciones de proceso interactivo ("proc.*")
	ProcID uint64 `json:"proc_id,omitempty"`
	Data   []byte `json:"data,omitempty"`

	// Operaciones sobre archivos con nombre y handles
	Handle uint64          `json:"handle,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Response representa la respuesta del servidor del relevo a un Request.
type Response struct {
	OK bool `json:"ok"`

	Version int `json:"version,omitempty"`

	// Stdout y Stderr viajan como bytes crudos (base64 en JSON) para conservar
	// intactas salidas `-z` y nombres de archivo en codificaciones no UTF-8.
	Stdout   []byte `json:"stdout,omitempty"`
	Stderr   []byte `json:"stderr,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
	HasExit  bool   `json:"has_exit,omitempty"`

	ProcID uint64 `json:"proc_id,omitempty"`

	Data []byte `json:"data,omitempty"`
	EOF  bool   `json:"eof,omitempty"`

	Handle uint64          `json:"handle,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`

	ErrorKind string `json:"error_kind,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Handle representa un recurso retenido por el servidor del relevo (por ejemplo,
// descriptores abiertos de un worktree) que se libera con worktree.release o al
// terminar la sesión.
type Handle interface {
	Release() error
}

// HandleRegistry administra los handles abiertos durante una sesión del relevo.
type HandleRegistry struct {
	mu      sync.Mutex
	nextID  uint64
	handles map[uint64]Handle
}

func newHandleRegistry() *HandleRegistry {
	return &HandleRegistry{
		handles: make(map[uint64]Handle),
	}
}

// Register almacena h y devuelve su identificador único en la sesión.
func (r *HandleRegistry) Register(h Handle) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextID++
	id := r.nextID
	r.handles[id] = h
	return id
}

// Lookup devuelve el handle asociado a id sin liberarlo.
func (r *HandleRegistry) Lookup(id uint64) (Handle, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.handles[id]
	return h, ok
}

// Release retira y libera el handle asociado a id. Devuelve (false, nil) si no existe.
func (r *HandleRegistry) Release(id uint64) (bool, error) {
	r.mu.Lock()
	h, ok := r.handles[id]
	if ok {
		delete(r.handles, id)
	}
	r.mu.Unlock()
	if !ok {
		return false, nil
	}
	return true, h.Release()
}

// ReleaseAll libera todos los handles restantes al cerrar la sesión.
func (r *HandleRegistry) ReleaseAll() {
	r.mu.Lock()
	remaining := make([]Handle, 0, len(r.handles))
	for id, h := range r.handles {
		remaining = append(remaining, h)
		delete(r.handles, id)
	}
	r.mu.Unlock()
	for _, h := range remaining {
		_ = h.Release()
	}
}

// FileOpHandler ejecuta una operación sobre archivos por su nombre dentro del relevo.
type FileOpHandler func(ctx context.Context, handles *HandleRegistry, handle uint64, params json.RawMessage) (result any, newHandle uint64, err error)

func stringsToBytesSlice(ss []string) [][]byte {
	if len(ss) == 0 {
		return nil
	}
	out := make([][]byte, len(ss))
	for i, s := range ss {
		out[i] = []byte(s)
	}
	return out
}

func bytesSliceToStrings(bs [][]byte) []string {
	if len(bs) == 0 {
		return nil
	}
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = string(b)
	}
	return out
}

func writeFrame(w io.Writer, msg any) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("%w: serializar mensaje: %v", git.ErrRelay, err)
	}
	return writeRawFrame(w, payload)
}

func writeRawFrame(w io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > MaxFrameSize {
		return ErrFrameTooLarge
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return fmt.Errorf("%w: escribir cabecera de marco: %v", git.ErrRelay, err)
	}
	if _, err := w.Write(payload); err != nil {
		return fmt.Errorf("%w: escribir carga de marco: %v", git.ErrRelay, err)
	}
	return nil
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("%w: leer cabecera de marco: %v", git.ErrRelay, err)
	}
	size := binary.BigEndian.Uint32(hdr[:])
	if size == 0 || size > MaxFrameSize {
		return nil, ErrFrameTooLarge
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, fmt.Errorf("%w: leer carga de marco (%d bytes): %v", git.ErrRelay, size, err)
	}
	return payload, nil
}
