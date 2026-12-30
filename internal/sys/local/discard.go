package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/yohanyflores/yoby/internal/plan"
)

// Borrado de la carpeta de un workspace (ADR-0033). Todo va por descriptores y
// sin seguir enlaces: adentro escribió un contenedor.

// discardUnlink borra un archivo o un enlace. Los tests lo reemplazan para
// simular algo que no se puede borrar.
var discardUnlink = syscall.Unlinkat

// runDiscardDirStep borra lo que dejó un borrado cortado, aparta la carpeta con
// un renombre y borra lo apartado.
func runDiscardDirStep(ctx context.Context, s plan.DiscardDirStep) error {
	for _, name := range []string{s.Name, s.Aside} {
		if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
			return fmt.Errorf("nombre de carpeta inválido %q", name)
		}
	}
	shownRoot := s.Root
	var root int
	var err error
	if s.Rel != "" {
		var parts []string
		if parts, err = anchoredParts(s.Rel); err != nil {
			return err
		}
		shownRoot = path.Join(s.Root, s.Rel)
		root, err = anchoredDir(s.Root, parts, false, 0)
		if err != nil {
			if errors.Is(err, syscall.ENOENT) {
				return nil
			}
			return err
		}
	} else {
		root, err = syscall.Open(s.Root, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if errors.Is(err, syscall.ENOENT) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("no se pudo abrir %s: %w", s.Root, err)
		}
	}
	defer syscall.Close(root)

	// Las dos se comprueban antes de borrar nada.
	exists := map[string]bool{}
	for _, name := range []string{s.Aside, s.Name} {
		found, st, err := identityAt(root, name)
		if err != nil {
			return fmt.Errorf("%s: %w", path.Join(shownRoot, name), err)
		}
		if found && st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
			return fmt.Errorf("%s no es una carpeta real (¿un enlace simbólico?)", path.Join(shownRoot, name))
		}
		exists[name] = found
	}
	aside := path.Join(shownRoot, s.Aside)
	if exists[s.Aside] {
		if err := removeTreeAt(ctx, root, s.Aside, aside); err != nil {
			return err
		}
	}
	if !exists[s.Name] {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := syscall.Renameat(root, s.Name, root, s.Aside); err != nil {
		return fmt.Errorf("no se pudo apartar %s: %w", path.Join(shownRoot, s.Name), err)
	}
	return removeTreeAt(ctx, root, s.Aside, aside)
}

// removeTreeAt borra la carpeta name de dirfd con todo su contenido. shown es
// su ruta, solo para los errores. A cada carpeta propia sin permiso de lectura,
// escritura o búsqueda se lo devuelve antes de entrar.
func removeTreeAt(ctx context.Context, dirfd int, name, shown string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd, err := openOwnedDir(dirfd, name)
	if errors.Is(err, syscall.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo borrar %s: %w", shown, err)
	}
	dir := os.NewFile(uintptr(fd), shown)
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return fmt.Errorf("no se pudo borrar %s: %w", shown, err)
	}
	for _, entry := range names {
		err := discardUnlink(fd, entry)
		switch {
		case err == nil, errors.Is(err, syscall.ENOENT):
		case errors.Is(err, syscall.EISDIR):
			if err := removeTreeAt(ctx, fd, entry, path.Join(shown, entry)); err != nil {
				return err
			}
		default:
			return fmt.Errorf("no se pudo borrar %s: %w", path.Join(shown, entry), err)
		}
	}
	if err := unlinkDirAt(dirfd, name); err != nil {
		return fmt.Errorf("no se pudo borrar %s: %w", shown, err)
	}
	return nil
}

// openOwnedDir abre la carpeta name de dirfd para vaciarla.
func openOwnedDir(dirfd int, name string) (int, error) {
	pfd, err := syscall.Openat(dirfd, name, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	defer syscall.Close(pfd)
	var st syscall.Stat_t
	if err := syscall.Fstat(pfd, &st); err != nil {
		return -1, err
	}
	if st.Mode&0o700 != 0o700 && int(st.Uid) == os.Getuid() {
		// fchmod no acepta un descriptor O_PATH; su entrada en /proc es la
		// misma carpeta, aunque alguien cambie el nombre.
		if err := syscall.Chmod(fmt.Sprintf("/proc/self/fd/%d", pfd), st.Mode&0o7777|0o700); err != nil {
			return -1, err
		}
	}
	return syscall.Openat(pfd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
}
