package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// ProjectListOptions son los parámetros de `yoby project list`.
type ProjectListOptions struct {
	// Labels deja solo los proyectos que tienen al menos una; vacío son todos.
	Labels []string
}

// ProjectListItem es un proyecto del catálogo.
type ProjectListItem struct {
	ID string `json:"id"`
	// Labels son las del proyecto; con un filtro, solo las del filtro.
	Labels       []string             `json:"labels"`
	Icon         string               `json:"icon"`
	Identities   []string             `json:"identities"`
	Repositories []ProjectRepoSummary `json:"repositories"`
	Workspaces   []string             `json:"workspaces"`
}

// ProjectListResult es el resultado de `yoby project list`.
type ProjectListResult struct {
	Projects []ProjectListItem `json:"projects"`
	filter   []string
}

func (r ProjectListResult) Text() string {
	if len(r.Projects) == 0 && len(r.filter) > 0 {
		return fmt.Sprintf("Ningún proyecto tiene %s.", describeLabels(r.filter))
	}
	if len(r.Projects) == 0 {
		return "No hay proyectos en el catálogo."
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PROYECTO\tLABELS\tPERFILES\tREPOSITORIOS\tWORKSPACES")
	for _, p := range r.Projects {
		var repos []string
		for _, repo := range p.Repositories {
			repos = append(repos, repo.Name)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", p.ID, cell(p.Labels), cell(p.Identities), cell(repos), cell(p.Workspaces))
	}
	_ = w.Flush()
	return b.String()
}

// ProjectList muestra los proyectos del catálogo, sin conectarse a ningún target.
func ProjectList(opts ProjectListOptions) (ProjectListResult, error) {
	return withDefaultPaths(func(catalogDir, _ string) (ProjectListResult, error) {
		return projectListAt(catalogDir, opts)
	})
}

func projectListAt(catalogDir string, opts ProjectListOptions) (ProjectListResult, error) {
	filter, err := parseProjectLabels(opts.Labels)
	if err != nil {
		return ProjectListResult{}, err
	}
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return ProjectListResult{}, hideFiltered(err, filter)
	}
	workspaces := map[catalog.ID][]string{}
	for id, ws := range cat.Workspaces() {
		workspaces[ws.Project()] = append(workspaces[ws.Project()], id.String())
	}
	res := ProjectListResult{Projects: []ProjectListItem{}, filter: idStrings(filter)}
	projects := cat.Projects()
	byID := func(a, b catalog.ID) int { return strings.Compare(a.String(), b.String()) }
	for _, id := range slices.SortedFunc(maps.Keys(projects), byID) {
		p := projects[id]
		labels, ok := matchLabels(p, filter)
		if !ok {
			continue
		}
		item := ProjectListItem{ID: id.String(), Labels: labels, Icon: p.Icon().String(), Identities: idStrings(p.Identities()),
			Repositories: []ProjectRepoSummary{}, Workspaces: slices.Sorted(slices.Values(workspaces[id]))}
		if item.Workspaces == nil {
			item.Workspaces = []string{}
		}
		for _, r := range p.Repositories() {
			item.Repositories = append(item.Repositories, ProjectRepoSummary{Name: r.Name(), URL: r.URL()})
		}
		res.Projects = append(res.Projects, item)
	}
	return res, nil
}

// ProjectEditOptions son los parámetros de `yoby project edit <id>`.
type ProjectEditOptions struct {
	ID string
	// Labels reemplaza todas las del proyecto; NoLabels las quita.
	Labels   []string
	NoLabels bool
	// SetIcon dice si se pidió cambiar el ícono por Icon.
	SetIcon bool
	Icon    string
}

// ProjectEditResult es el resultado de `yoby project edit`.
type ProjectEditResult struct {
	ID      string   `json:"id"`
	Path    string   `json:"path"`
	Labels  []string `json:"labels"`
	Icon    string   `json:"icon"`
	Changed bool     `json:"changed"`
}

func (r ProjectEditResult) Text() string {
	if !r.Changed {
		return fmt.Sprintf("El proyecto %s ya estaba así: no había nada que cambiar.", r.ID)
	}
	return fmt.Sprintf("Proyecto %s actualizado en %s\n  Labels: %s\n  Ícono: %s", r.ID, r.Path, cell(r.Labels), r.Icon)
}

// ProjectEdit cambia las labels o el ícono de un proyecto.
func ProjectEdit(ctx context.Context, opts ProjectEditOptions) (ProjectEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return projectEditAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

func projectEditAt(ctx context.Context, catalogDir string, opts ProjectEditOptions, applier planApplier) (ProjectEditResult, error) {
	switch {
	case len(opts.Labels) == 0 && !opts.NoLabels && !opts.SetIcon:
		return ProjectEditResult{}, NewError(CategoryUsage, "cli.usage", "indica qué cambiar: --label, --no-labels o --icon")
	case len(opts.Labels) > 0 && opts.NoLabels:
		return ProjectEditResult{}, NewError(CategoryUsage, "cli.usage", "--label y --no-labels no se pueden usar juntos")
	}
	cat, err := preflightCatalogMutation(ctx, catalogDir)
	if err != nil {
		return ProjectEditResult{}, err
	}
	id, err := catalog.ParseID(opts.ID)
	project, exists := cat.Projects()[id]
	if err != nil || !exists {
		return ProjectEditResult{}, NewError(CategoryGeneral, "project.not_found", fmt.Sprintf("el proyecto %q no existe en el catálogo", opts.ID))
	}

	// Solo se edita lo que de verdad cambia. Quitar las labels también borra una
	// lista vacía declarada.
	labels, icon := project.Labels(), project.Icon()
	var edit catalog.ProjectEdit
	if len(opts.Labels) > 0 || opts.NoLabels {
		next, err := parseProjectLabels(opts.Labels)
		if err != nil {
			return ProjectEditResult{}, err
		}
		if opts.NoLabels || !slices.Equal(next, labels) {
			labels, edit.Labels = next, &next
		}
	}
	if opts.SetIcon {
		next, err := parseProjectIcon(opts.Icon)
		if err != nil {
			return ProjectEditResult{}, err
		}
		if next != icon {
			icon, edit.Icon = next, &next
		}
	}

	relPath := projectFile(id)
	path := filepath.Join(catalogDir, filepath.FromSlash(relPath))
	res := ProjectEditResult{ID: id.String(), Path: path, Labels: idStrings(labels), Icon: icon.String()}
	existing, err := os.ReadFile(path)
	if err != nil {
		return ProjectEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	content, err := catalog.EditProjectTOML(existing, edit)
	if errors.Is(err, catalog.ErrProjectEditUnsupported) {
		return ProjectEditResult{}, WrapError(CategoryGeneral, "project.edit_unsupported", fmt.Sprintf(
			"%s declara las labels o el ícono de una forma que yoby no sabe editar: ponlos en una sola línea, como `labels = [\"acme\"]`, o edítalo a mano", path), err)
	}
	if err != nil {
		return ProjectEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	// Lo pedido puede estar en el archivo y no en el último commit, si una edición
	// anterior se cortó: repetirla lo registra.
	if bytes.Equal(content, existing) {
		pending, err := local.CatalogFileUncommitted(ctx, catalogDir, relPath)
		if err != nil {
			return ProjectEditResult{}, WrapError(CategoryGeneral, "git.check_failed", err.Error(), err)
		}
		if !pending {
			return res, nil
		}
	}
	if err := applyEntityAndLocal(ctx, catalogDir, relPath, string(content), fmt.Sprintf("feat(catalog): editar proyecto %s", id), nil, applier); err != nil {
		return ProjectEditResult{}, err
	}
	res.Changed = true
	return res, nil
}

func projectFile(id catalog.ID) string { return fmt.Sprintf("projects/%s/project.toml", id) }

// parseProjectLabels valida las labels de una opción y quita las repetidas.
func parseProjectLabels(raw []string) ([]catalog.Label, error) {
	var out []catalog.Label
	for _, r := range raw {
		l, err := catalog.ParseLabel(r)
		if err != nil {
			return nil, WrapError(CategoryGeneral, "project.invalid_label", err.Error(), err)
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out, nil
}

// parseProjectIcon valida el ícono de una opción.
func parseProjectIcon(raw string) (catalog.Icon, error) {
	icon, err := catalog.ParseIcon(raw)
	if err != nil {
		return catalog.Icon{}, WrapError(CategoryGeneral, "project.invalid_icon", err.Error(), err)
	}
	return icon, nil
}

func effectiveIcon(id catalog.ID, icon *catalog.Icon) catalog.Icon {
	if icon == nil {
		return catalog.DefaultIcon(id)
	}
	return *icon
}

// matchLabels dice si el proyecto tiene al menos una label de filter y cuáles
// mostrar: con un filtro, solo las del filtro, para no nombrar las demás.
func matchLabels(p catalog.Project, filter []catalog.Label) (shown []string, ok bool) {
	labels := p.Labels()
	if len(filter) > 0 {
		labels = slices.DeleteFunc(labels, func(l catalog.Label) bool { return !slices.Contains(filter, l) })
	}
	return idStrings(labels), len(filter) == 0 || len(labels) > 0
}

// hideFiltered quita el detalle de un catálogo o un local.toml inválidos cuando
// hay un filtro: puede nombrar lo que el filtro deja fuera. `yoby catalog
// validate` lo muestra entero.
func hideFiltered(err error, filter []catalog.Label) error {
	e, ok := AsError(err)
	if !ok || len(filter) == 0 || e.Code != "catalog.invalid" && e.Code != "config.local_invalid" {
		return err
	}
	what := "el catálogo"
	if e.Code == "config.local_invalid" {
		what = "local.toml"
	}
	return NewError(e.Category, e.Code, what+" no es válido: ejecuta `yoby catalog validate` para ver el detalle")
}

func describeLabels(labels []string) string {
	if len(labels) == 1 {
		return "la label " + labels[0]
	}
	return "ninguna de las labels " + strings.Join(labels, ", ")
}

// idStrings pasa a texto identificadores, labels y similares; nunca es nil.
func idStrings[T fmt.Stringer](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.String()
	}
	return out
}

// cell es una lista en una celda de una tabla.
func cell(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ", ")
}
