package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// ProjectDeleteOptions son los parámetros de `yoby project delete <id>`.
type ProjectDeleteOptions struct {
	ID string
}

// ProjectDeleteResult es el resultado de `yoby project delete`.
type ProjectDeleteResult struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	// Leftover es la carpeta oculta que quedó en disco si no se pudo limpiar;
	// el siguiente `project delete` de ese id la borra.
	Leftover string   `json:"leftover,omitempty"`
	Notices  []string `json:"notices,omitempty"`
}

func (r ProjectDeleteResult) Text() string {
	text := fmt.Sprintf("Proyecto %s borrado del catálogo.", r.ID)
	for _, n := range r.Notices {
		text += "\n\n" + n
	}
	return text
}

// ProjectDelete borra un proyecto sin workspaces del catálogo, con un commit,
// sin conectarse a ningún target.
func ProjectDelete(ctx context.Context, opts ProjectDeleteOptions) (ProjectDeleteResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectDeleteResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return projectDeleteAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

// projectDeleteAt mueve projects/<id>/ a projects/.borrado-<id>/, que el
// catálogo ignora, registra el borrado en un commit y después limpia la
// carpeta oculta, en otro plan: un fallo o una cancelación de la limpieza no
// devuelve un proyecto que git ya dio por borrado (design.md, decisión 4).
func projectDeleteAt(ctx context.Context, catalogDir string, opts ProjectDeleteOptions, applier planApplier) (ProjectDeleteResult, error) {
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return ProjectDeleteResult{}, err
	}
	notFound := NewError(CategoryGeneral, "project.not_found", fmt.Sprintf("el proyecto %q no existe en el catálogo", opts.ID))
	id, err := catalog.ParseID(opts.ID)
	if err != nil {
		return ProjectDeleteResult{}, notFound
	}
	// Mientras se borra, no corre un `project lock` ni una importación de mise
	// sobre la misma carpeta.
	release, err := acquireProjectLock(id, os.Getuid())
	if err != nil {
		return ProjectDeleteResult{}, err
	}
	defer release()
	rel := "projects/" + id.String()
	dir := filepath.Join(catalogDir, "projects", id.String())
	aside := filepath.Join(catalogDir, "projects", ".borrado-"+id.String())

	atHead, err := local.CatalogFilesAtHead(ctx, catalogDir, rel)
	if err != nil {
		return ProjectDeleteResult{}, WrapError(CategoryGeneral, "git.check_failed", fmt.Sprintf("no se pudo leer el último commit del catálogo: %v", err), err)
	}
	onDisk, err := entryExists(dir)
	if err != nil {
		return ProjectDeleteResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	leftover, err := entryExists(aside)
	if err != nil {
		return ProjectDeleteResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}

	var first plan.Plan
	switch {
	case onDisk:
		if len(atHead) == 0 {
			return ProjectDeleteResult{}, NewError(CategoryGeneral, "catalog.uncommitted", fmt.Sprintf(
				"%s/ no está en el último commit del catálogo: regístralo con `git commit` antes de borrarlo con yoby, o bórralo a mano", rel))
		}
		if err := checkUncommitted(ctx, catalogDir, rel+"/", fmt.Sprintf("antes de borrar %s, para no perderlos", id)); err != nil {
			return ProjectDeleteResult{}, err
		}
		if err := checkUncommitted(ctx, catalogDir, "workspaces/", fmt.Sprintf("antes de borrar %s, para que el commit no deje referencias a %s", id, id)); err != nil {
			return ProjectDeleteResult{}, err
		}
		if in := projectWorkspaces(cat, id); len(in) > 0 {
			return ProjectDeleteResult{}, NewError(CategoryGeneral, "project.in_use", fmt.Sprintf(
				"no se puede borrar %s: tiene workspaces (%s); bórralos antes con `yoby workspace delete`", id, strings.Join(in, ", "))).
				WithDetails(map[string][]string{"workspaces": in})
		}
		if leftover {
			// Quedó de un borrado anterior ya registrado.
			first.Add(plan.RemoveStep{Path: aside, Recursive: true})
		}
		first.Add(plan.RenameStep{From: dir, To: aside})
	case len(atHead) > 0:
		// Un borrado cortado antes del commit: el catálogo cargó sin el
		// proyecto, y queda registrarlo.
		if err := checkUncommitted(ctx, catalogDir, "workspaces/", fmt.Sprintf("antes de terminar de borrar %s, para que el commit no deje referencias a %s", id, id)); err != nil {
			return ProjectDeleteResult{}, err
		}
	default:
		if leftover {
			// Un borrado ya registrado que no terminó de limpiar: es lo único
			// que se modifica junto a este error.
			var clean plan.Plan
			clean.Add(plan.RemoveStep{Path: aside, Recursive: true})
			_ = applier.Apply(ctx, clean)
		}
		return ProjectDeleteResult{}, notFound
	}

	first.Add(plan.GitCommitStep{Dir: catalogDir, Files: atHead, Message: fmt.Sprintf("feat(catalog): borrar proyecto %s", id)})
	if err := applyCatalogPlan(ctx, applier, first); err != nil {
		return ProjectDeleteResult{}, err
	}

	res := ProjectDeleteResult{ID: id.String(), Deleted: true}
	var clean plan.Plan
	clean.Add(plan.RemoveStep{Path: aside, Recursive: true})
	if err := applier.Apply(ctx, clean); err != nil {
		res.Leftover = aside
		res.Notices = append(res.Notices, fmt.Sprintf(
			"El borrado quedó registrado, pero no se pudo limpiar %s (%v): el catálogo la ignora, y la borra el siguiente `yoby project delete %s`.", aside, err, id))
	}
	return res, nil
}

// checkUncommitted falla con catalog.uncommitted si rel tiene cambios respecto
// del último commit o archivos sin seguimiento, también los ignorados.
func checkUncommitted(ctx context.Context, catalogDir, rel, why string) error {
	dirty, err := local.CatalogPathsUncommitted(ctx, catalogDir, rel)
	if err != nil {
		return WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
	}
	untracked, err := local.CatalogUntracked(ctx, catalogDir, rel)
	if err != nil {
		return WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
	}
	if dirty || len(untracked) > 0 {
		return NewError(CategoryGeneral, "catalog.uncommitted", fmt.Sprintf(
			"hay cambios o archivos sin registrar en %s del catálogo: regístralos con `git commit` o quítalos %s", rel, why))
	}
	return nil
}

// projectWorkspaces son los workspaces del proyecto, ordenados.
func projectWorkspaces(cat catalog.Catalog, id catalog.ID) []string {
	var in []string
	for wsID, ws := range cat.Workspaces() {
		if ws.Project() == id {
			in = append(in, wsID.String())
		}
	}
	slices.Sort(in)
	return in
}

// entryExists dice si path existe, sin seguirlo.
func entryExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
