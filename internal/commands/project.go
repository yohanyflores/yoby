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
	"github.com/yohanyflores/yoby/internal/workspace"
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
	// Tools son las herramientas efectivas: las del mise.toml manual y las
	// importadas con efecto.
	Tools []ProjectTool `json:"tools"`
	// Import es la importación aprobada, si la hay.
	Import *ProjectMiseImport `json:"import"`
	Lock   ProjectLockState   `json:"lock"`
}

// Orígenes de una herramienta efectiva.
const (
	ToolOriginManual   = "manual"
	ToolOriginImported = "imported"
)

// ProjectTool es una herramienta efectiva de un proyecto o del perfil.
type ProjectTool struct {
	Name   string `json:"name"`
	Origin string `json:"origin,omitempty"`
	// Versions son las versiones pedidas, solo de las importadas: de mise.toml
	// yoby lee solo las claves.
	Versions []string `json:"versions,omitempty"`
	// InLock dice si su nombre figura en el lockfile, como lo comprueba `yoby
	// open`; no acredita la versión.
	InLock bool `json:"in_lock"`
}

// ProjectMiseImport es la importación aprobada de un proyecto, con todas sus
// entradas, también las que no tienen efecto.
type ProjectMiseImport struct {
	Repository string                  `json:"repository"`
	Tools      []ProjectImportedTool   `json:"tools"`
	Tasks      []ProjectImportedTask   `json:"tasks"`
	Displaced  []catalog.MiseDisplaced `json:"displaced"`
	Excluded   []catalog.MiseExcluded  `json:"excluded"`
}

// ProjectImportedTool es una herramienta de la importación aprobada.
type ProjectImportedTool struct {
	Name     string   `json:"name"`
	Versions []string `json:"versions"`
}

// ProjectImportedTask es una tarea de la importación aprobada.
type ProjectImportedTask struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Depends     []string `json:"depends,omitempty"`
}

// ProjectLockState es el estado del lockfile de una capa de mise: Complete si
// todas las herramientas efectivas figuran en él por nombre (sin herramientas,
// también).
type ProjectLockState struct {
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	Complete bool   `json:"complete"`
}

// projectMiseSummary arma las herramientas, la importación y el lockfile de un
// proyecto con la resolución de las entradas con efecto, sin el TOML
// fusionado: no falla sobre un catálogo válido (design.md, decisión 2).
func projectMiseSummary(p catalog.Project) ([]ProjectTool, *ProjectMiseImport, ProjectLockState) {
	res := catalog.ResolveProjectMise(p, nil)
	layer := res.ToolsLayer()
	imported := map[string]catalog.ImportedTool{}
	for _, t := range res.Tools() {
		imported[t.Key()] = t
	}
	tools := toolsInLock(layer)
	for i := range tools {
		tools[i].Origin = ToolOriginManual
		if t, ok := imported[tools[i].Name]; ok {
			tools[i].Origin = ToolOriginImported
			tools[i].Versions = t.Versions()
		}
	}
	var imp *ProjectMiseImport
	if record := p.MiseImport(); record.Exists() {
		imp = &ProjectMiseImport{Repository: record.Source().Repository(), Tools: []ProjectImportedTool{}, Tasks: []ProjectImportedTask{},
			Displaced: res.Displaced(), Excluded: res.Excluded()}
		for _, t := range record.Tools() {
			imp.Tools = append(imp.Tools, ProjectImportedTool{Name: t.Key(), Versions: t.Versions()})
		}
		for _, t := range record.Tasks() {
			imp.Tasks = append(imp.Tasks, ProjectImportedTask{Name: t.Name(), Description: t.Description(), Depends: t.Depends()})
		}
		if imp.Displaced == nil {
			imp.Displaced = []catalog.MiseDisplaced{}
		}
		if imp.Excluded == nil {
			imp.Excluded = []catalog.MiseExcluded{}
		}
	}
	return tools, imp, lockState(layer)
}

// toolsInLock devuelve las herramientas de la capa, cada una con si figura en
// su lockfile, con la regla de workspace.MissingFromLock.
func toolsInLock(layer catalog.MiseLayer) []ProjectTool {
	missing := map[string]bool{}
	for _, k := range workspace.MissingFromLock(layer) {
		missing[k] = true
	}
	tools := []ProjectTool{}
	for _, k := range layer.Config().Tools() {
		tools = append(tools, ProjectTool{Name: k, InLock: !missing[k]})
	}
	return tools
}

func lockState(layer catalog.MiseLayer) ProjectLockState {
	return ProjectLockState{Path: layer.LockPath(), Exists: layer.Lock().Exists(), Complete: len(workspace.MissingFromLock(layer)) == 0}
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
		item.Tools, item.Import, item.Lock = projectMiseSummary(p)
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
	// Identities reemplaza todas las identidades permitidas.
	Identities []string
	// Repos reemplaza todos los repositorios, en orden, el primero como
	// principal; NoRepos los quita.
	Repos   []string
	NoRepos bool
}

// ProjectEditResult es el resultado de `yoby project edit`.
type ProjectEditResult struct {
	ID           string               `json:"id"`
	Path         string               `json:"path"`
	Labels       []string             `json:"labels"`
	Icon         string               `json:"icon"`
	Identities   []string             `json:"identities"`
	Repositories []ProjectRepoSummary `json:"repositories"`
	Changed      bool                 `json:"changed"`
	// Si cambiaron los repositorios de un proyecto con workspaces: los nombres
	// que se clonan al abrir cada workspace, los que siguen en ellos aunque se
	// quitaron y los que conservan el clon anterior aunque cambió su URL.
	ReposAdded      []string `json:"repos_added,omitempty"`
	ReposRemoved    []string `json:"repos_removed,omitempty"`
	ReposURLChanged []string `json:"repos_url_changed,omitempty"`
	// Workspaces son los del proyecto, cuando cambian sus repositorios.
	Workspaces []string `json:"workspaces,omitempty"`
	// LostComments dice que se perdieron los comentarios que había entre las
	// tablas de repositorios.
	LostComments bool `json:"lost_comments,omitempty"`
	// Notices son los avisos del resultado.
	Notices []string `json:"notices,omitempty"`
}

func (r ProjectEditResult) Text() string {
	if !r.Changed {
		return fmt.Sprintf("El proyecto %s ya estaba así: no había nada que cambiar.", r.ID)
	}
	var repos []string
	for _, repo := range r.Repositories {
		repos = append(repos, repo.Name)
	}
	text := fmt.Sprintf("Proyecto %s actualizado en %s\n  Labels: %s\n  Ícono: %s\n  Identidades: %s\n  Repositorios: %s",
		r.ID, r.Path, cell(r.Labels), r.Icon, cell(r.Identities), cell(repos))
	for _, n := range r.Notices {
		text += "\n\n" + n
	}
	return text
}

// ProjectEdit cambia las labels, el ícono, las identidades o los repositorios
// de un proyecto, sin conectarse a ningún target.
func ProjectEdit(ctx context.Context, opts ProjectEditOptions) (ProjectEditResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ProjectEditResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return projectEditAt(ctx, paths.CatalogDir, opts, local.NewExecutor())
}

func projectEditAt(ctx context.Context, catalogDir string, opts ProjectEditOptions, applier planApplier) (ProjectEditResult, error) {
	switch {
	case len(opts.Labels) == 0 && !opts.NoLabels && !opts.SetIcon && len(opts.Identities) == 0 && len(opts.Repos) == 0 && !opts.NoRepos:
		return ProjectEditResult{}, NewError(CategoryUsage, "cli.usage", "indica qué cambiar: --label, --no-labels, --icon, --identity, --repo o --no-repos")
	case len(opts.Labels) > 0 && opts.NoLabels:
		return ProjectEditResult{}, NewError(CategoryUsage, "cli.usage", "--label y --no-labels no se pueden usar juntos")
	case len(opts.Repos) > 0 && opts.NoRepos:
		return ProjectEditResult{}, NewError(CategoryUsage, "cli.usage", "--repo y --no-repos no se pueden usar juntos")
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
	var workspaces []catalog.Workspace
	for _, wsID := range slices.SortedFunc(maps.Keys(cat.Workspaces()), func(a, b catalog.ID) int { return strings.Compare(a.String(), b.String()) }) {
		if ws := cat.Workspaces()[wsID]; ws.Project() == id {
			workspaces = append(workspaces, ws)
		}
	}

	// Solo se edita lo que de verdad cambia. Quitar las labels también borra una
	// lista vacía declarada.
	labels, icon, identities, repos := project.Labels(), project.Icon(), project.Identities(), project.Repositories()
	var edit catalog.ProjectEdit
	if len(opts.Labels) > 0 || opts.NoLabels {
		next, err := parseProjectLabels(opts.Labels)
		if err != nil {
			return ProjectEditResult{}, withField(err, "labels")
		}
		if opts.NoLabels || !slices.Equal(next, labels) {
			labels, edit.Labels = next, &next
		}
	}
	if opts.SetIcon {
		next, err := parseProjectIcon(opts.Icon)
		if err != nil {
			return ProjectEditResult{}, withField(err, "icon")
		}
		if next != icon {
			icon, edit.Icon = next, &next
		}
	}
	if len(opts.Identities) > 0 {
		next, err := parseProjectIdentities(cat, opts.Identities)
		if err != nil {
			return ProjectEditResult{}, err
		}
		var inUse []string
		for _, ws := range workspaces {
			if !slices.Contains(next, ws.Identity()) {
				inUse = append(inUse, ws.ID().String())
			}
		}
		if len(inUse) > 0 {
			return ProjectEditResult{}, NewError(CategoryGeneral, "project.identity_in_use", fmt.Sprintf(
				"no se puede dejar fuera una identidad que usan workspaces de %s (%s): bórralos antes, o cámbiales la identidad", id, strings.Join(inUse, ", "))).
				WithDetails(map[string]any{"field": "identities", "workspaces": inUse})
		}
		if !slices.Equal(next, identities) {
			identities, edit.Identities = next, &next
		}
	}
	var added, removed, moved []string
	if len(opts.Repos) > 0 || opts.NoRepos {
		existing := map[string]string{}
		for _, r := range repos {
			if _, dup := existing[r.URL()]; dup {
				return ProjectEditResult{}, NewError(CategoryGeneral, "project.edit_unsupported", fmt.Sprintf(
					"%s declara la URL %s más de una vez: yoby no sabe qué nombre conservar; edítalo a mano",
					filepath.Join(catalogDir, filepath.FromSlash(projectFile(id))), r.URL())).WithDetails(fieldDetails("repositories"))
			}
			existing[r.URL()] = r.Name()
		}
		next, _, err := parseProjectRepos(opts.Repos, existing)
		if err != nil {
			return ProjectEditResult{}, err
		}
		if !slices.Equal(next, repos) {
			added, removed, moved = repoChanges(repos, next)
			repos, edit.Repositories = next, &next
		}
	}

	relPath := projectFile(id)
	path := filepath.Join(catalogDir, filepath.FromSlash(relPath))
	res := ProjectEditResult{ID: id.String(), Path: path, Labels: idStrings(labels), Icon: icon.String(), Identities: idStrings(identities),
		Repositories: []ProjectRepoSummary{}}
	for _, r := range repos {
		res.Repositories = append(res.Repositories, ProjectRepoSummary{Name: r.Name(), URL: r.URL()})
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		return ProjectEditResult{}, WrapError(CategoryGeneral, "catalog.load_failed", err.Error(), err)
	}
	content, lostComments, err := catalog.EditProjectTOMLReport(existing, edit)
	if errors.Is(err, catalog.ErrProjectEditUnsupported) {
		e := WrapError(CategoryGeneral, "project.edit_unsupported", fmt.Sprintf(
			"%s declara un campo que se pidió cambiar de una forma que yoby no sabe editar: pon las labels, el ícono y las identidades en una sola línea, como `labels = [\"acme\"]`, y los repositorios como tablas `[[repositories]]`, o edítalo a mano", path), err)
		// Si se pidió cambiar un solo campo, el error es de ese campo.
		if f := editedField(edit); f != "" {
			e = e.WithDetails(fieldDetails(f))
		}
		return ProjectEditResult{}, e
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
	if lostComments {
		res.LostComments = true
		res.Notices = append(res.Notices, ProjectCommentsNotice(path))
	}
	// Solo reordenarlos no cambia ninguna carpeta de los workspaces: sin aviso.
	if edit.Repositories != nil && len(workspaces) > 0 && len(added)+len(removed)+len(moved) > 0 {
		for _, ws := range workspaces {
			res.Workspaces = append(res.Workspaces, ws.ID().String())
		}
		res.ReposAdded, res.ReposRemoved, res.ReposURLChanged = added, removed, moved
		res.Notices = append(res.Notices, ProjectReposNotice(added, removed, moved, res.Workspaces, 0))
	}
	return res, nil
}

// editedField es el campo que cambia edit, si cambia uno solo.
func editedField(edit catalog.ProjectEdit) string {
	var fields []string
	if edit.Labels != nil {
		fields = append(fields, "labels")
	}
	if edit.Icon != nil {
		fields = append(fields, "icon")
	}
	if edit.Identities != nil {
		fields = append(fields, "identities")
	}
	if edit.Repositories != nil {
		fields = append(fields, "repositories")
	}
	if len(fields) != 1 {
		return ""
	}
	return fields[0]
}

// ProjectCommentsNotice es el aviso de los comentarios perdidos al reemplazar
// los repositorios de path.
func ProjectCommentsNotice(path string) string {
	return "Se perdieron los comentarios que había entre las tablas de repositorios de " + path + "."
}

// repoChanges compara los repositorios por nombre, que es la carpeta de cada
// workspace: los nuevos, los quitados y los que cambiaron de URL.
func repoChanges(before, after []catalog.Repository) (added, removed, moved []string) {
	url := func(repos []catalog.Repository, name string) (string, bool) {
		i := slices.IndexFunc(repos, func(r catalog.Repository) bool { return r.Name() == name })
		if i < 0 {
			return "", false
		}
		return repos[i].URL(), true
	}
	for _, r := range after {
		switch old, ok := url(before, r.Name()); {
		case !ok:
			added = append(added, r.Name())
		case old != r.URL():
			moved = append(moved, r.Name())
		}
	}
	for _, r := range before {
		if _, ok := url(after, r.Name()); !ok {
			removed = append(removed, r.Name())
		}
	}
	return added, removed, moved
}

// ProjectReposNotice es el aviso de los repositorios que cambiaron en un
// proyecto con workspaces: yoby no toca los workspaces al editar. workspaces
// son los que se nombran, y hidden, cuántos más hay sin nombrar (el manager
// cuenta los que quedan fuera de su filtro).
func ProjectReposNotice(added, removed, moved, workspaces []string, hidden int) string {
	where := joinNames(workspaces)
	if hidden > 0 {
		more := fmt.Sprintf("%d más fuera del filtro", hidden)
		if where == "" {
			where = more
		} else {
			where += " y " + more
		}
	}
	var parts []string
	if len(added) > 0 {
		parts = append(parts, fmt.Sprintf("%s se clona al abrir %s.", joinNames(added), where))
	}
	if len(removed) > 0 {
		parts = append(parts, fmt.Sprintf("%s sigue en repositories/ de %s: bórralo a mano si ya no lo quieres.", joinNames(removed), where))
	}
	if len(moved) > 0 {
		parts = append(parts, fmt.Sprintf("%s conserva su carpeta %s con el clon anterior, aunque cambió la URL.", where, joinNames(moved)))
	}
	return "Los workspaces no cambian al editar el proyecto. " + strings.Join(parts, " ")
}

// joinNames une nombres como «a, b y c».
func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " y " + names[len(names)-1]
}

// parseProjectIdentities valida las identidades de una opción contra el
// catálogo y quita las repetidas.
func parseProjectIdentities(cat catalog.Catalog, raw []string) ([]catalog.ID, error) {
	var out []catalog.ID
	for _, r := range raw {
		id, err := catalog.ParseID(r)
		if _, ok := cat.Identities()[id]; err != nil || !ok {
			return nil, NewError(CategoryGeneral, "project.invalid_identity",
				fmt.Sprintf("la identidad %q no existe en el catálogo", r)).WithDetails(fieldDetails("identities"))
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// withField agrega `details.field` a un error de valor.
func withField(err error, field string) error {
	if e, ok := AsError(err); ok && e.Details == nil {
		return e.WithDetails(fieldDetails(field))
	}
	return err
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
