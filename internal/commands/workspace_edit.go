package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// WorkspaceEditOptions son los parámetros de `yoby workspace edit <id>`.
type WorkspaceEditOptions struct {
	ID string
	// SetIcon dice si se pidió cambiar el ícono por Icon; NoIcon vuelve al de
	// por defecto.
	SetIcon bool
	Icon    string
	NoIcon  bool
}

// WorkspaceEditResult es el resultado de `yoby workspace edit`.
type WorkspaceEditResult struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// Icon es el ícono que queda; Declared dice si la ficha lo declara o es
	// el de por defecto.
	Icon     string `json:"icon"`
	Declared bool   `json:"declared"`
	Changed  bool   `json:"changed"`
}

func (r WorkspaceEditResult) Text() string {
	if !r.Changed {
		return fmt.Sprintf("El workspace %s ya estaba así: no había nada que cambiar.", r.ID)
	}
	origin := "el de por defecto"
	if r.Declared {
		origin = "propio"
	}
	return fmt.Sprintf("Workspace %s actualizado en %s\n  Ícono: %s (%s)", r.ID, r.Path, r.Icon, origin)
}

// WorkspaceEdit cambia el ícono de un workspace en su ficha del catálogo, sin
// conectarse a su target (ADR-0042).
func WorkspaceEdit(ctx context.Context, opts WorkspaceEditOptions) (WorkspaceEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return WorkspaceEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return workspaceEditAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

func workspaceEditAt(ctx context.Context, catalogDir string, opts WorkspaceEditOptions, applier planApplier) (WorkspaceEditResult, error) {
	none := WorkspaceEditResult{}
	switch {
	case !opts.SetIcon && !opts.NoIcon:
		return none, NewError(CategoryUsage, "cli.usage", "indica qué cambiar: --icon o --no-icon")
	case opts.SetIcon && opts.NoIcon:
		return none, NewError(CategoryUsage, "cli.usage", "--icon y --no-icon no se pueden usar juntos")
	}
	var next catalog.Icon
	if opts.SetIcon {
		var err error
		if next, err = catalog.ParseIcon(opts.Icon); err != nil {
			return none, WrapError(CategoryGeneral, "workspace.invalid_icon", err.Error(), err)
		}
	}
	notFound := NewError(CategoryGeneral, "workspace.not_found", fmt.Sprintf("el workspace %q no existe en el catálogo", opts.ID))
	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return none, notFound
	}
	// El candado de la ficha, antes de leerla y hasta el commit: create y
	// delete la escriben bajo el mismo (design.md).
	unlock, err := acquireWorkspaceCardLock(id, os.Getuid())
	if err != nil {
		return none, err
	}
	defer unlock()

	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return none, err
	}
	ws, ok := cat.Workspaces()[id]
	if !ok {
		return none, notFound
	}
	// Un ícono igual al de por defecto no se declara, para que siga al
	// proyecto.
	def := catalog.DefaultWorkspaceIcon(id, cat.Projects()[ws.Project()])
	var declared *catalog.Icon
	if opts.SetIcon && next != def {
		declared = &next
	}

	relPath := catalog.WorkspaceFile(id)
	path := filepath.Join(catalogDir, filepath.FromSlash(relPath))
	res := WorkspaceEditResult{ID: id.String(), Path: path, Icon: def.String()}
	if declared != nil {
		res.Icon, res.Declared = declared.String(), true
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		return none, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	content, err := catalog.EditWorkspaceIconTOML(existing, declared)
	if errors.Is(err, catalog.ErrEntityEditUnsupported) {
		return none, WrapError(CategoryGeneral, "workspace.edit_unsupported", fmt.Sprintf(
			"%s declara el ícono de una forma que yoby no sabe editar: ponlo en una sola línea, como `icon = \"rings:%s\"`, o edítalo a mano", path, id), err)
	}
	if err != nil {
		return none, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	// Si la ficha ya declara lo pedido (o nada, y se pide el de por defecto),
	// se conservan sus bytes: reescribir la misma línea con otro formato
	// sería un commit sin cambio. Antes, el editor ya rechazó una
	// declaración que no sabe editar, aunque coincida.
	if cur, has := ws.DeclaredIcon(); (declared == nil && !has) || (declared != nil && has && cur == *declared) {
		content = existing
	}
	// Lo pedido puede estar en el archivo y no en el último commit, si una
	// edición anterior se cortó: repetirla lo registra.
	if bytes.Equal(content, existing) {
		pending, err := local.CatalogFileUncommitted(ctx, catalogDir, relPath)
		if err != nil {
			return none, WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
		}
		if !pending {
			return res, nil
		}
	}
	if err := applyEntityAndLocal(ctx, catalogDir, relPath, string(content), fmt.Sprintf("feat(catalog): editar workspace %s", id), nil, applier); err != nil {
		return none, err
	}
	res.Changed = true
	return res, nil
}
