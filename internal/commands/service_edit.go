package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// `yoby project service`: cambiar cuándo arranca un servicio sin abrir un
// editor (ADR-0049).

// Cuándo arranca un servicio: con el workspace, o solo cuando se enciende.
const (
	ServiceStartsAuto   = "auto"
	ServiceStartsManual = "manual"
)

// ProjectServiceOptions son los parámetros de `yoby project service`.
type ProjectServiceOptions struct {
	Project, Service string
	// Start es auto o manual.
	Start string
}

// ProjectServiceResult es el resultado de `yoby project service`.
type ProjectServiceResult struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Service string `json:"service"`
	Start   string `json:"start"`
	// NeededBy son los que arrancan con el workspace y dependen de él: aunque
	// sea a pedido, se enciende con ellos.
	NeededBy []string `json:"needed_by,omitempty"`
	Changed  bool     `json:"changed"`
}

func (r ProjectServiceResult) Text() string {
	text := fmt.Sprintf("%s de %s arranca con el workspace", r.Service, r.Project)
	if r.Start == ServiceStartsManual {
		text = fmt.Sprintf("%s de %s es a pedido: no arranca con el workspace", r.Service, r.Project)
	}
	if r.Changed {
		text += ". Guardado."
	} else {
		text += ". Ya estaba así."
	}
	if len(r.NeededBy) > 0 {
		who, what := r.NeededBy[0], "arranca con el workspace y depende"
		if len(r.NeededBy) > 1 {
			who, what = strings.Join(r.NeededBy, ", "), "arrancan con el workspace y dependen"
		}
		text += fmt.Sprintf("\nAviso: %s %s de %s, que se enciende igual", who, what, r.Service)
	}
	return text
}

// ProjectService cambia cuándo arranca un servicio del proyecto en su
// services.yaml, con un commit. No enciende ni apaga nada.
func ProjectService(ctx context.Context, opts ProjectServiceOptions) (ProjectServiceResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectServiceResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return projectServiceAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

func projectServiceAt(ctx context.Context, catalogDir string, opts ProjectServiceOptions, applier planApplier) (ProjectServiceResult, error) {
	none := ProjectServiceResult{}
	if opts.Start != ServiceStartsAuto && opts.Start != ServiceStartsManual {
		return none, NewError(CategoryUsage, "cli.usage", "indica cuándo arranca: --start auto (con el workspace) o --start manual (a pedido)")
	}
	f, err := openProjectFile(ctx, catalogDir, opts.Project, catalog.ProjectServicesPath)
	if err != nil {
		return none, err
	}
	defer f.unlock()
	content, neededBy, err := workspace.SetServiceStart(f.content, opts.Service, opts.Start == ServiceStartsManual)
	switch {
	case errors.Is(err, workspace.ErrServiceUndeclared):
		return none, NewError(CategoryGeneral, "service.not_found", fmt.Sprintf("el proyecto %s no declara un servicio %q", f.project, opts.Service))
	case errors.Is(err, workspace.ErrServiceStartUnsupported):
		return none, WrapError(CategoryGeneral, "services.edit_unsupported", fmt.Sprintf(
			"%s declara %s de una forma que yoby no sabe cambiar sin tocar el resto: escribe x-yoby: {start: %s} con `yoby project edit-services %s`",
			f.path, opts.Service, opts.Start, f.project), err)
	case err != nil:
		return none, servicesFragmentError(err)
	}
	res := ProjectServiceResult{Project: f.project.String(), Path: f.path, Service: opts.Service, Start: opts.Start, NeededBy: neededBy}
	what := "arranca con el workspace"
	if opts.Start == ServiceStartsManual {
		what = "arranca a pedido"
	}
	if res.Changed, err = f.save(ctx, content, fmt.Sprintf("feat(catalog): %s de %s %s", opts.Service, f.project, what), applier); err != nil {
		return none, err
	}
	return res, nil
}
