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

// PortConfig es la configuración efectiva de un puerto, con el origen de
// cada campo: project, workspace o vacío (por defecto) (ADR-0044).
type PortConfig struct {
	Label        string `json:"label,omitempty"`
	LabelFrom    string `json:"label_from,omitempty"`
	Local        uint16 `json:"local,omitempty"`
	LocalFrom    string `json:"local_from,omitempty"`
	OnAppear     string `json:"on_appear"`
	OnAppearFrom string `json:"on_appear_from,omitempty"`
	// Declared dice que el proyecto o el workspace definen el puerto: la
	// ficha lo pinta de rojo si no se reenvía (ADR-0044). InWorkspace, que
	// lo define el workspace.
	Declared    bool `json:"declared,omitempty"`
	InWorkspace bool `json:"in_workspace,omitempty"`
}

func portConfigOf(e catalog.EffectivePort) PortConfig {
	return PortConfig{
		Label: e.Label, LabelFrom: e.LabelFrom,
		Local: e.Local, LocalFrom: e.LocalFrom,
		OnAppear: string(e.OnAppear), OnAppearFrom: e.OnAppearFrom,
		Declared: e.Declared, InWorkspace: e.InWorkspace,
	}
}

// WorkspacePortOptions son los parámetros de `yoby workspace port`. Un campo
// nil no cambia; uno vacío se borra del workspace.
type WorkspacePortOptions struct {
	Workspace string
	Port      string
	Label     *string
	Local     *string
	OnAppear  *string
	// Reset borra todo lo que el workspace declara del puerto.
	Reset bool
}

// WorkspacePortResult es el resultado de `yoby workspace port`.
type WorkspacePortResult struct {
	Workspace string     `json:"workspace"`
	Port      uint16     `json:"port"`
	Path      string     `json:"path"`
	Changed   bool       `json:"changed"`
	Config    PortConfig `json:"config"`
}

var fromNames = map[string]string{catalog.PortFromProject: "del proyecto", catalog.PortFromWorkspace: "del workspace", catalog.PortFromDefault: "por defecto"}

func (r WorkspacePortResult) Text() string {
	head := fmt.Sprintf("Puerto %d de %s guardado en %s", r.Port, r.Workspace, r.Path)
	if !r.Changed {
		head = fmt.Sprintf("El puerto %d de %s ya estaba así: no había nada que cambiar.", r.Port, r.Workspace)
	}
	label, local := "—", "el que elija forward"
	if r.Config.Label != "" {
		label = r.Config.Label + " (" + fromNames[r.Config.LabelFrom] + ")"
	}
	if r.Config.Local != 0 {
		local = fmt.Sprintf("%d (%s)", r.Config.Local, fromNames[r.Config.LocalFrom])
	}
	return fmt.Sprintf("%s\n  Nombre: %s\n  Puerto local: %s\n  Al aparecer: %s (%s)", head, label, local, r.Config.OnAppear, fromNames[r.Config.OnAppearFrom])
}

// WorkspacePort cambia lo que un workspace declara de un puerto, en su ficha
// del catálogo, sin conectarse (ADR-0044).
func WorkspacePort(ctx context.Context, opts WorkspacePortOptions) (WorkspacePortResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return WorkspacePortResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return workspacePortAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

func workspacePortAt(ctx context.Context, catalogDir string, opts WorkspacePortOptions, applier planApplier) (WorkspacePortResult, error) {
	none := WorkspacePortResult{}
	if opts.Reset && (opts.Label != nil || opts.Local != nil || opts.OnAppear != nil) {
		return none, NewError(CategoryUsage, "cli.usage", "--reset no se combina con --label, --local ni --on-appear")
	}
	port, err := catalog.ParsePortNumber(opts.Port)
	if err != nil {
		return none, WrapError(CategoryUsage, "forward.invalid_port", err.Error(), err)
	}
	// Los valores, antes de tocar nada.
	var label, onAppear string
	var localPort uint16
	if opts.Label != nil && *opts.Label != "" {
		if label, err = catalog.ParsePortLabel(*opts.Label); err != nil {
			return none, WrapError(CategoryUsage, "port.invalid", err.Error(), err)
		}
	}
	if opts.Local != nil && *opts.Local != "" {
		if localPort, err = catalog.ParsePortNumber(*opts.Local); err != nil {
			return none, WrapError(CategoryUsage, "port.invalid", err.Error(), err)
		}
	}
	if opts.OnAppear != nil && *opts.OnAppear != "" {
		v, err := catalog.ParseOnAppear(*opts.OnAppear)
		if err != nil {
			return none, WrapError(CategoryUsage, "port.invalid", err.Error(), err)
		}
		onAppear = string(v)
	}

	notFound := NewError(CategoryGeneral, "workspace.not_found", fmt.Sprintf("el workspace %q no existe en el catálogo", opts.Workspace))
	id, err := catalog.ParseID(opts.Workspace)
	if err != nil {
		return none, notFound
	}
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
	// Sin nada que cambiar, define el puerto en el workspace; --reset lo
	// quita del workspace.
	cur, declared := ws.Ports()[port]
	next := cur
	if opts.Label != nil {
		next.Label = label
	}
	if opts.Local != nil {
		next.Local = localPort
	}
	if opts.OnAppear != nil {
		next.OnAppear = catalog.OnAppear(onAppear)
	}

	relPath := catalog.WorkspaceFile(id)
	path := filepath.Join(catalogDir, filepath.FromSlash(relPath))
	existing, err := os.ReadFile(path)
	if err != nil {
		return none, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	content := existing
	var want *catalog.PortSettings
	if !opts.Reset {
		want = &next
	}
	if opts.Reset && declared || !opts.Reset && (!declared || next != cur) {
		content, err = catalog.EditWorkspacePortTOML(existing, port, want)
		if errors.Is(err, catalog.ErrEntityEditUnsupported) {
			return none, WrapError(CategoryGeneral, "workspace.edit_unsupported", fmt.Sprintf(
				"%s declara el puerto %d de una forma que yoby no sabe editar: usa una tabla [ports.%d], o edítalo a mano", path, port, port), err)
		}
		if err != nil {
			return none, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
		}
	}
	proj := cat.Projects()[ws.Project()]
	res := WorkspacePortResult{Workspace: id.String(), Port: port, Path: path}
	if bytes.Equal(content, existing) {
		res.Config = portConfigOf(catalog.EffectivePortOf(proj, ws, port))
		// Lo pedido puede estar en el archivo y no en el último commit, si
		// una edición anterior se cortó: repetirla lo registra.
		pending, err := local.CatalogFileUncommitted(ctx, catalogDir, relPath)
		if err != nil {
			return none, WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
		}
		if !pending {
			return res, nil
		}
	}
	if err := applyEntityAndLocal(ctx, catalogDir, relPath, string(content), fmt.Sprintf("feat(catalog): puerto %d de %s", port, id), nil, applier); err != nil {
		return none, err
	}
	after, err := catalog.ParseWorkspaceFile(id, content)
	if err != nil {
		return none, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	res.Changed = true
	res.Config = portConfigOf(catalog.EffectivePortOf(proj, after, port))
	return res, nil
}

// PortsEditResult es el resultado de `yoby project edit-ports`.
type PortsEditResult struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Status  string `json:"status"`
}

func (r PortsEditResult) Text() string {
	switch r.Status {
	case MiseEditSaved:
		return fmt.Sprintf("Guardado %s, con un commit.", r.Path)
	case MiseEditDiscarded:
		return fmt.Sprintf("Descartado: %s no cambió.", r.Path)
	default:
		return fmt.Sprintf("Sin cambios: %s queda como estaba.", r.Path)
	}
}

// ProjectEditPorts edita projects/<id>/ports.toml con el editor del usuario,
// como ProjectEditMise (ADR-0044).
func ProjectEditPorts(ctx context.Context, project string) (PortsEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return PortsEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	ctx, stop := hangupContext(ctx)
	defer stop()
	return portsEditAt(ctx, paths.CatalogDir, project, defaultMiseEditDeps())
}

func portsEditAt(ctx context.Context, catalogDir, project string, deps miseEditDeps) (PortsEditResult, error) {
	id, rel, status, err := projectFileEditAt(ctx, catalogDir, project, projectFileEdit{
		path: catalog.ProjectPortsPath, code: "ports", template: portsTemplate,
	}, deps)
	if err != nil {
		return PortsEditResult{}, err
	}
	return PortsEditResult{Project: id.String(), Path: rel, Status: status}, nil
}

// projectFileEdit es un archivo de projects/<id>/ que se edita entero con el
// editor del usuario.
type projectFileEdit struct {
	path func(catalog.ID) string
	// code es el prefijo de los códigos de error.
	code string
	// template es el contenido inicial si el archivo no existe.
	template string
	// validate comprueba lo editado, además de que el catálogo sea válido;
	// nil no comprueba nada más.
	validate func(catalog.Project) error
}

func projectFileEditAt(ctx context.Context, catalogDir, project string, fe projectFileEdit, deps miseEditDeps) (id catalog.ID, rel, status string, err error) {
	none := catalog.ID{}
	notFound := NewError(CategoryGeneral, "project.not_found", fmt.Sprintf("el proyecto %q no existe en el catálogo", project))
	id, err = catalog.ParseID(project)
	if err != nil {
		return none, "", "", notFound
	}
	rel = fe.path(id)
	if _, err := os.Stat(filepath.Join(catalogDir, ".git")); err == nil {
		if err := checkUncommitted(ctx, catalogDir, rel, "antes de editarlo"); err != nil {
			return none, "", "", err
		}
	}
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return none, "", "", err
	}
	if _, ok := cat.Projects()[id]; !ok {
		return none, "", "", notFound
	}
	if err := checkNoLinks(catalogDir, rel); err != nil {
		return none, "", "", err
	}
	original, err := os.ReadFile(filepath.Join(catalogDir, filepath.FromSlash(rel)))
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return none, "", "", WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	start := original
	if !exists {
		// Un archivo nuevo empieza con un ejemplo comentado.
		start = []byte(fe.template)
	}
	status, err = editCatalogFileAt(ctx, catalogDir, catalogFileEdit{
		rel: rel, code: fe.code, project: id, lock: true,
		original: original, exists: exists, start: start,
		msg: fmt.Sprintf("feat(catalog): editar %s de %s", filepath.Base(rel), id),
		validate: func(cat catalog.Catalog) error {
			if fe.validate == nil {
				return nil
			}
			return fe.validate(cat.Projects()[id])
		},
		failOnDiscard: true,
	}, deps)
	if err != nil {
		return none, "", "", err
	}
	return id, rel, status, nil
}

// portsTemplate es el contenido inicial de un ports.toml que no existe: solo
// comentarios, así que guardarlo sin cambios no crea nada.
const portsTemplate = `# Puertos del proyecto (ADR-0044). Cada workspace puede cambiarlos.
#
# [ports.5173]
# label = "web"          # nombre, hasta 40 caracteres
# local = 5173           # puerto local fijo
# on_appear = "open"     # notify | silent | forward | open | ignore
`
