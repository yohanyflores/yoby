package commands

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// lockedProjectFile es un archivo de un proyecto que un comando cambia sin abrir un
// editor, con el candado del proyecto tomado.
type lockedProjectFile struct {
	catalogDir, rel, path string
	project               catalog.ID
	config                catalog.Project
	// content es lo que tiene ahora; vacío si no existe.
	content []byte
	unlock  func()
}

func openProjectFile(ctx context.Context, catalogDir, project string, relOf func(catalog.ID) string) (_ *lockedProjectFile, err error) {
	notFound := NewError(CategoryGeneral, "project.not_found", fmt.Sprintf("el proyecto %q no existe en el catálogo", project))
	id, err := catalog.ParseID(project)
	if err != nil {
		return nil, notFound
	}
	unlock, err := acquireProjectLock(id, os.Getuid())
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			unlock()
		}
	}()
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return nil, err
	}
	proj, ok := cat.Projects()[id]
	if !ok {
		return nil, notFound
	}
	rel := relOf(id)
	path := filepath.Join(catalogDir, filepath.FromSlash(rel))
	if err := checkNoLinks(catalogDir, rel); err != nil {
		return nil, err
	}
	content, err := readOptionalFile(path)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	return &lockedProjectFile{catalogDir: catalogDir, rel: rel, path: path, project: id, config: proj, content: content, unlock: unlock}, nil
}

// save escribe content con un commit. changed es false si no había nada que
// guardar.
func (f *lockedProjectFile) save(ctx context.Context, content []byte, message string, applier planApplier) (changed bool, err error) {
	if bytes.Equal(content, f.content) {
		// Lo pedido puede estar en el archivo y no en el último commit, si una
		// edición anterior se cortó: repetirla lo registra.
		pending, err := local.CatalogFileUncommitted(ctx, f.catalogDir, f.rel)
		if err != nil {
			return false, WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
		}
		if !pending {
			return false, nil
		}
	}
	if err := applyEntityAndLocal(ctx, f.catalogDir, f.rel, string(content), message, nil, applier); err != nil {
		return false, err
	}
	return true, nil
}
