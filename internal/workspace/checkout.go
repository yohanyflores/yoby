package workspace

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// Errores de la lectura de un checkout (spec capas, "Rutas de una importación
// de mise"). Una ruta ausente envuelve fs.ErrNotExist.
var (
	ErrCheckoutSymlink    = errors.New("contiene un enlace simbólico")
	ErrCheckoutNotRegular = errors.New("no es un archivo regular")
	ErrCheckoutNotDir     = errors.New("no es un directorio")
	ErrCheckoutTooLarge   = errors.New("supera el tamaño máximo que yoby lee")
)

// MaxCheckoutFile es el tamaño máximo que lee Checkout.ReadFile (el mise.toml
// de un repo y los archivos de sus tareas): el contenedor puede escribirlos,
// así que la lectura en el target se acota (ADR-0021).
const MaxCheckoutFile = 4 << 20

// readAllCapped lee f hasta limit bytes. Lee uno más para distinguir un
// archivo que cabe justo de uno más grande, que falla sin truncarse.
func readAllCapped(f io.Reader, limit int64, what string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", what, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s %w (%d bytes)", what, ErrCheckoutTooLarge, limit)
	}
	return data, nil
}

// oPath es O_PATH de Linux (igual en amd64 y arm64): una carpeta abierta así
// solo sirve para recorrerla y basta el permiso de búsqueda.
const oPath = 0x200000

// checkoutStepHook, si no es nil, corre después de abrir cada carpeta dentro
// del checkout (pruebas de reemplazos concurrentes).
var checkoutStepHook func(rel string)

// CheckoutDir devuelve la carpeta del checkout de un repositorio del workspace.
func CheckoutDir(workspaceDir, repo string) string {
	return filepath.Join(workspaceDir, "repositories", repo)
}

// Checkout es el checkout de un repositorio del workspace: se recorre desde
// un descriptor de la raíz del target, sin seguir enlaces en ningún
// componente (workspaces/<ws>/repositories/<repo> ni lo que haya debajo).
type Checkout struct {
	Root string
	Rel  string
}

// WorkspaceCheckout devuelve el checkout de repo en el workspace wsID.
func WorkspaceCheckout(rootDir string, wsID catalog.ID, repo string) Checkout {
	return Checkout{Root: rootDir, Rel: path.Join("workspaces", wsID.String(), "repositories", repo)}
}

// Path devuelve la ruta del checkout, para los mensajes.
func (c Checkout) Path() string { return filepath.Join(c.Root, filepath.FromSlash(c.Rel)) }

// splitRel valida una ruta relativa (con barras) y la parte en componentes;
// "" o "." es la raíz.
func splitRel(rel string) ([]string, error) {
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return nil, fmt.Errorf("%s escapa del checkout", rel)
	}
	// `..` se rechaza antes de normalizar, como en la importación: path.Clean
	// borraría el componente anterior sin comprobarlo.
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".." {
			return nil, fmt.Errorf("%s escapa del checkout o tiene componentes `..`", rel)
		}
	}
	clean := path.Clean(filepath.ToSlash(rel))
	if rel == "" || clean == "." {
		return nil, nil
	}
	parts := strings.Split(clean, "/")
	for _, part := range parts {
		if part == ".." {
			return nil, fmt.Errorf("%s escapa del checkout", rel)
		}
	}
	return parts, nil
}

// isSymlinkAt indica si name, dentro de dirfd, es un enlace simbólico.
func isSymlinkAt(dirfd int, name string) bool {
	fd, err := syscall.Openat(dirfd, name, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return errors.Is(err, syscall.ELOOP)
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	return syscall.Fstat(fd, &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFLNK
}

// openDirAt abre name dentro de dirfd como carpeta real, sin seguirla.
func openDirAt(dirfd int, name, what string) (int, error) {
	fd, err := syscall.Openat(dirfd, name, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err == nil {
		return fd, nil
	}
	switch {
	case errors.Is(err, syscall.ENOENT):
		return -1, fmt.Errorf("%s no existe: %w", what, fs.ErrNotExist)
	case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENOTDIR) && isSymlinkAt(dirfd, name):
		return -1, fmt.Errorf("%s %w", what, ErrCheckoutSymlink)
	case errors.Is(err, syscall.ENOTDIR):
		return -1, fmt.Errorf("%s %w", what, ErrCheckoutNotDir)
	}
	return -1, fmt.Errorf("no se pudo abrir %s: %w", what, err)
}

// openAnchored abre root (resolviéndola como ruta) y recorre base y después
// parts, cada carpeta relativa a la anterior. Los errores de base se
// describen con baseWhat; los de parts, con su ruta relativa.
func openAnchored(root string, base []string, baseWhat string, parts []string) (int, error) {
	fd, err := syscall.Open(root, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("no se pudo abrir la raíz %s: %w", root, err)
	}
	for _, name := range base {
		next, err := openDirAt(fd, name, baseWhat)
		syscall.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
	}
	for i, name := range parts {
		what := strings.Join(parts[:i+1], "/")
		next, err := openDirAt(fd, name, what)
		syscall.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
		if checkoutStepHook != nil {
			checkoutStepHook(what)
		}
	}
	return fd, nil
}

func (c Checkout) open(parts []string) (int, error) {
	base, err := splitRel(c.Rel)
	if err != nil {
		return -1, err
	}
	return openAnchored(c.Root, base, "el checkout "+c.Path(), parts)
}

// ReadFile lee rel, relativa al checkout, como archivo regular y sin seguir
// enlaces en ningún componente. Todo el recorrido queda anclado a
// descriptores abiertos desde la raíz del target.
func (c Checkout) ReadFile(rel string) ([]byte, error) {
	parts, err := splitRel(rel)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("%s %w", rel, ErrCheckoutNotRegular)
	}
	dirfd, err := c.open(parts[:len(parts)-1])
	if err != nil {
		return nil, err
	}
	defer syscall.Close(dirfd)
	name := parts[len(parts)-1]
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		switch {
		case errors.Is(err, syscall.ENOENT):
			return nil, fmt.Errorf("%s no existe: %w", rel, fs.ErrNotExist)
		case errors.Is(err, syscall.ELOOP):
			return nil, fmt.Errorf("%s %w", rel, ErrCheckoutSymlink)
		}
		return nil, fmt.Errorf("no se pudo leer %s: %w", rel, err)
	}
	f := os.NewFile(uintptr(fd), rel)
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s %w", rel, ErrCheckoutNotRegular)
	}
	return readAllCapped(f, MaxCheckoutFile, rel)
}

// CheckDir comprueba que rel ("" es la raíz del checkout) sea una carpeta
// real dentro del checkout, sin enlaces en ningún componente, en la que se
// puede entrar: abrir "." relativo a su descriptor exige el permiso de
// búsqueda de la propia carpeta, que O_PATH no comprueba.
func (c Checkout) CheckDir(rel string) error {
	parts, err := splitRel(rel)
	if err != nil {
		return err
	}
	fd, err := c.open(parts)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	self, err := syscall.Openat(fd, ".", oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		what := rel
		if what == "" {
			what = "el checkout " + c.Path()
		}
		if errors.Is(err, syscall.EACCES) {
			return fmt.Errorf("%s no tiene permiso de búsqueda: %w", what, fs.ErrPermission)
		}
		return fmt.Errorf("no se pudo entrar en %s: %w", what, err)
	}
	return syscall.Close(self)
}
