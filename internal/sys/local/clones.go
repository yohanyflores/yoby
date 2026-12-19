package local

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

type clonedBranchKey struct{}

// WithClonedBranchObserver devuelve un contexto con el que el ejecutor informa,
// por cada repo que publica, la rama que leyó en la carpeta privada antes de
// publicarlo ("" si no pudo leerla). Así la rama nunca se lee con Git en
// `repositories/` (ADR-0021).
func WithClonedBranchObserver(ctx context.Context, fn func(repo, branch string)) context.Context {
	return context.WithValue(ctx, clonedBranchKey{}, fn)
}

// ClonedBranchObserver devuelve el observador que puso
// WithClonedBranchObserver, o nil. Lo usa el puerto remoto para entregar en el
// host las ramas que observó el target.
func ClonedBranchObserver(ctx context.Context) func(repo, branch string) {
	return clonedBranchObserver(ctx)
}

func clonedBranchObserver(ctx context.Context) func(repo, branch string) {
	fn, _ := ctx.Value(clonedBranchKey{}).(func(repo, branch string))
	return fn
}

// Clonado privado y publicación sin reemplazar (ADR-0021). El clon se hace en
// `.yoby/clones/`, que el contenedor del workspace no ve, y aparece en
// `repositories/` solo completo, con un rename que nunca reemplaza el destino.

const (
	clonesParent  = ".yoby"
	clonesDirName = "clones"
	clonesPerm    = 0o700
	yobyDirPerm   = 0o755
	// retiredDirName es la zona de retiro de la reversión: `.yoby/retirados/`,
	// fuera de `.yoby/clones/`. Ahí se mueve el repo publicado antes de
	// borrarlo, y ahí queda lo ajeno que no se pudo reponer. Ninguna
	// preparación ni reversión la barre (B3R-A1).
	retiredDirName = "retirados"
)

// Ganchos de prueba de sustituciones concurrentes; nil fuera de los tests.
// publishAfterRenameHook corre entre el rename que publica y la comprobación
// de lo publicado; unpublishBeforeRetireHook, entre la comprobación de la
// reversión (y la preparación de `retirados/`) y el retiro;
// unpublishAfterRetireHook, entre el retiro y su comprobación.
var (
	publishAfterRenameHook    func()
	unpublishBeforeRetireHook func()
	unpublishAfterRetireHook  func()
)

// singleComponent valida que name sea un solo componente de ruta.
func singleComponent(what, name string) error {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return fmt.Errorf("%s %q debe ser un nombre sin barras", what, name)
	}
	return nil
}

// openWorkspaceAnchored abre Root/Rel por el recorrido anclado y devuelve un
// descriptor O_PATH de la carpeta del workspace.
func openWorkspaceAnchored(root, rel string) (int, error) {
	parts, err := anchoredParts(rel)
	if err != nil {
		return -1, err
	}
	return anchoredDir(root, parts, false, 0)
}

// openSubdirAt abre name dentro de dirfd como carpeta real, sin seguirlo.
func openSubdirAt(dirfd int, name, display string, flags int) (int, error) {
	fd, err := syscall.Openat(dirfd, name, flags|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
		return -1, fmt.Errorf("%s no es una carpeta real (¿un enlace simbólico?)", display)
	}
	if err != nil {
		return -1, fmt.Errorf("no se pudo abrir %s: %w", display, err)
	}
	return fd, nil
}

// removeAllAt borra name dentro de dirfd y, si es una carpeta real, todo lo
// que contiene, sin seguir enlaces: un enlace se borra como enlace. Si no
// existe, no hace nada.
func removeAllAt(dirfd int, name string) error {
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	switch {
	case errors.Is(err, syscall.ENOENT):
		return nil
	case errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ELOOP):
		if err := syscall.Unlinkat(dirfd, name); err != nil && !errors.Is(err, syscall.ENOENT) {
			return err
		}
		return nil
	case err != nil:
		return err
	}
	err = removeChildrenAt(fd)
	syscall.Close(fd)
	if err != nil {
		return err
	}
	return unlinkDirAt(dirfd, name)
}

// removeChildrenAt borra todo lo que contiene la carpeta abierta fd (con
// permiso de lectura), sin seguir enlaces.
func removeChildrenAt(fd int) error {
	dup, err := syscall.Dup(fd)
	if err != nil {
		return err
	}
	syscall.CloseOnExec(dup)
	dir := os.NewFile(uintptr(dup), "")
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := removeAllAt(fd, name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// runPrepareClonesStep crea Root/Rel/.yoby/clones con 0700 y la vacía, por
// descriptores anclados. Si `.yoby` o `clones` no son carpetas reales, falla
// sin escribir. Al deshacer, retira `clones` entera. Nunca toca
// `.yoby/retirados/`.
func runPrepareClonesStep(s plan.PrepareClonesStep, state *runState, recordUndo bool) error {
	display := path.Join(s.Root, s.Rel, clonesParent, clonesDirName)
	wsFD, err := openWorkspaceAnchored(s.Root, s.Rel)
	if err != nil {
		return err
	}
	defer syscall.Close(wsFD)

	if err := syscall.Mkdirat(wsFD, clonesParent, yobyDirPerm); err != nil && !errors.Is(err, syscall.EEXIST) {
		return fmt.Errorf("no se pudo crear %s: %w", path.Join(s.Root, s.Rel, clonesParent), err)
	}
	yobyFD, err := openSubdirAt(wsFD, clonesParent, path.Join(s.Root, s.Rel, clonesParent), oPath)
	if err != nil {
		return err
	}
	defer syscall.Close(yobyFD)

	if err := syscall.Mkdirat(yobyFD, clonesDirName, clonesPerm); err != nil && !errors.Is(err, syscall.EEXIST) {
		return fmt.Errorf("no se pudo crear %s: %w", display, err)
	}
	// El deshacer se registra solo después de confirmar una carpeta real: si
	// `clones` ya existía como archivo o enlace, el paso falla sin registrar
	// nada y la reversión no lo borra (B3R4-M2).
	clonesFD, err := openSubdirAt(yobyFD, clonesDirName, display, syscall.O_RDONLY)
	if err != nil {
		return err
	}
	defer syscall.Close(clonesFD)
	if recordUndo {
		kept, _, err := keepDir(state, yobyFD)
		if err != nil {
			return err
		}
		state.undo = append(state.undo, undoAction{
			path: display,
			fn: func() error {
				return removeAllAt(kept, clonesDirName)
			},
		})
	}
	if err := syscall.Fchmod(clonesFD, clonesPerm); err != nil {
		return fmt.Errorf("no se pudo dejar %s con 0700: %w", display, err)
	}
	if err := removeChildrenAt(clonesFD); err != nil {
		return fmt.Errorf("no se pudo vaciar %s: %w", display, err)
	}
	return nil
}

// runPublishRepoStep mueve .yoby/clones/<Clone> a repositories/<Name> sin
// reemplazar lo que haya en el destino. Si falla, borra el clon privado y
// conserva el destino. La identidad del clon se toma antes de publicarlo (el
// rename la conserva): si lo que hay después en el destino es otra cosa, el
// paso falla sin tomarlo como propio. Al deshacer, lo retira a
// `.yoby/retirados/` y lo borra ahí, solo si conserva esa identidad.
func runPublishRepoStep(ctx context.Context, s plan.PublishRepoStep, state *runState, recordUndo bool) error {
	if err := singleComponent("el clon", s.Clone); err != nil {
		return err
	}
	if err := singleComponent("el repositorio", s.Name); err != nil {
		return err
	}
	wsDisplay := path.Join(s.Root, s.Rel)
	dest := path.Join(wsDisplay, "repositories", s.Name)

	wsFD, err := openWorkspaceAnchored(s.Root, s.Rel)
	if err != nil {
		return err
	}
	defer syscall.Close(wsFD)
	yobyFD, err := openSubdirAt(wsFD, clonesParent, path.Join(wsDisplay, clonesParent), oPath)
	if err != nil {
		return err
	}
	defer syscall.Close(yobyFD)
	clonesFD, err := openSubdirAt(yobyFD, clonesDirName, path.Join(wsDisplay, clonesParent, clonesDirName), oPath)
	if err != nil {
		return err
	}
	defer syscall.Close(clonesFD)

	// Desde aquí, cualquier fallo borra el clon privado y no toca el destino.
	fail := func(err error) error {
		if rmErr := removeAllAt(clonesFD, s.Clone); rmErr != nil {
			return errors.Join(err, fmt.Errorf("tampoco se pudo borrar el clon privado %s: %w", s.Clone, rmErr))
		}
		return err
	}

	reposFD, err := openSubdirAt(wsFD, "repositories", path.Join(wsDisplay, "repositories"), oPath)
	if err != nil {
		return fail(err)
	}
	defer syscall.Close(reposFD)

	// La rama se lee en la carpeta privada, que el contenedor no ve, antes de
	// publicar. Un fallo al leerla no impide publicar: se informa vacía.
	observe := clonedBranchObserver(ctx)
	branch := ""
	if observe != nil {
		clonePath := path.Join(wsDisplay, clonesParent, clonesDirName, s.Clone)
		if b, err := git.CurrentBranch(git.AllowTargetExecution(ctx), clonePath); err == nil {
			branch = b
		}
	}

	exists, st, err := identityAt(clonesFD, s.Clone)
	if err != nil || !exists {
		if err == nil {
			err = syscall.ENOENT
		}
		return fail(fmt.Errorf("no se pudo observar el clon privado %s: %w", s.Clone, err))
	}
	want := entryID{exists: true, dev: uint64(st.Dev), ino: uint64(st.Ino)}

	if err := unix.Renameat2(clonesFD, s.Clone, reposFD, s.Name, unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return fail(fmt.Errorf("%s apareció mientras se clonaba; yoby no lo reemplaza: %w", dest, err))
		}
		return fail(fmt.Errorf("no se pudo publicar %s: %w", dest, err))
	}
	if publishAfterRenameHook != nil {
		publishAfterRenameHook()
	}
	if !sameEntry(reposFD, s.Name, want) {
		return fmt.Errorf("%s cambió justo después de publicarlo; yoby no lo toma como propio ni lo retira", dest)
	}
	if observe != nil {
		observe(s.Name, branch)
	}
	if !recordUndo {
		return nil
	}
	keptRepos, _, err := keepDir(state, reposFD)
	if err != nil {
		return err
	}
	keptYoby, _, err := keepDir(state, yobyFD)
	if err != nil {
		return err
	}
	u := unpublish{
		reposFD:  keptRepos,
		name:     s.Name,
		yobyFD:   keptYoby,
		display:  dest,
		yobyPath: path.Join(wsDisplay, clonesParent),
		want:     want,
	}
	state.undo = append(state.undo, undoAction{path: dest, fn: u.run})
	return nil
}

// unpublish es el deshacer de PublishRepoStep.
type unpublish struct {
	reposFD  int
	name     string
	yobyFD   int
	display  string
	yobyPath string
	want     entryID
}

// run retira repositories/<name> a `.yoby/retirados/<name>-<aleatorio>` y lo
// borra ahí, solo si es el clon publicado. La zona de retiro está fuera de
// `.yoby/clones/`, así que ninguna preparación la barre, en esta aplicación ni
// en las siguientes (B3R-A1). Si no se puede preparar, no se retira nada. Una
// entrada ajena nunca se borra: si lo retirado no es el clon, se repone sin
// reemplazar; si no se puede, queda en `retirados/` y el error da la ruta.
func (u unpublish) run() error {
	if !sameEntry(u.reposFD, u.name, u.want) {
		return fmt.Errorf("%s ya no es el repo que se publicó; no se borra", u.display)
	}
	retiredFD, retiredPath, err := u.openRetired()
	if err != nil {
		return fmt.Errorf("no se pudo preparar la zona de retiro; %s queda en su sitio: %w", u.display, err)
	}
	defer syscall.Close(retiredFD)
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("no se pudo retirar %s: %w", u.display, err)
	}
	target := u.name + "-" + hex.EncodeToString(suffix[:])
	retired := path.Join(retiredPath, target)

	if unpublishBeforeRetireHook != nil {
		unpublishBeforeRetireHook()
	}
	if err := unix.Renameat2(u.reposFD, u.name, retiredFD, target, unix.RENAME_NOREPLACE); err != nil {
		return fmt.Errorf("no se pudo retirar %s: %w", u.display, err)
	}
	if unpublishAfterRetireHook != nil {
		unpublishAfterRetireHook()
	}
	if sameEntry(retiredFD, target, u.want) {
		if err := removeAllAt(retiredFD, target); err != nil {
			return fmt.Errorf("se retiró %s a %s pero no se pudo borrar: %w", u.display, retired, err)
		}
		// Una reversión limpia no deja rastro: se quita `retirados/` solo si
		// quedó vacía (B3R-A1-I1). Con algo dentro (ajeno o de otro retiro)
		// se conserva; si ya no está, tampoco es error.
		err := unix.Unlinkat(u.yobyFD, retiredDirName, unix.AT_REMOVEDIR)
		if err != nil && !errors.Is(err, unix.ENOTEMPTY) && !errors.Is(err, unix.EEXIST) && !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("se borró %s pero no se pudo quitar %s: %w", u.display, retiredPath, err)
		}
		return nil
	}
	// Lo retirado es ajeno: se repone sin reemplazar.
	if err := unix.Renameat2(retiredFD, target, u.reposFD, u.name, unix.RENAME_NOREPLACE); err != nil {
		return fmt.Errorf("%s cambió al retirarlo y no se pudo reponer (%v); se conserva en %s", u.display, err, retired)
	}
	return fmt.Errorf("%s cambió al retirarlo; se repuso sin borrarlo", u.display)
}

// openRetired crea `.yoby/retirados/` con 0700 si falta, la abre anclada y sin
// seguir enlaces, y le aplica fchmod(0700). Devuelve el descriptor y la ruta.
func (u unpublish) openRetired() (int, string, error) {
	retiredPath := path.Join(u.yobyPath, retiredDirName)
	if err := syscall.Mkdirat(u.yobyFD, retiredDirName, clonesPerm); err != nil && !errors.Is(err, syscall.EEXIST) {
		return -1, "", fmt.Errorf("no se pudo crear %s: %w", retiredPath, err)
	}
	fd, err := openSubdirAt(u.yobyFD, retiredDirName, retiredPath, syscall.O_RDONLY)
	if err != nil {
		return -1, "", err
	}
	if err := syscall.Fchmod(fd, clonesPerm); err != nil {
		syscall.Close(fd)
		return -1, "", fmt.Errorf("no se pudo dejar %s con 0700: %w", retiredPath, err)
	}
	return fd, retiredPath, nil
}

// sameEntry dice si name en dirfd es, sin seguirlo, la entrada want.
func sameEntry(dirfd int, name string, want entryID) bool {
	exists, st, err := identityAt(dirfd, name)
	if err != nil || !exists {
		return false
	}
	return entryID{exists: true, dev: uint64(st.Dev), ino: uint64(st.Ino)} == want
}
