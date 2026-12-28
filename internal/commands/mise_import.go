package commands

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/target"
)

// ProjectImportMiseOptions agrupa los parámetros de
// `yoby project import-mise <proyecto> (--from <ws> [--tool n]… [--task n]… | --clear) [--yes]`.
type ProjectImportMiseOptions struct {
	Project string
	From    string
	// FromSet indica que se pasó --from, aunque sea con un valor vacío.
	FromSet bool
	Tools   []string
	Tasks   []string
	Clear   bool
	Yes     bool
}

// Estados del resultado de una importación de mise.
const (
	MiseImportReviewed  = "review"
	MiseImportCreated   = "created"
	MiseImportUpdated   = "updated"
	MiseImportRemoved   = "removed"
	MiseImportUnchanged = "unchanged"
)

// MiseImportEntry es una herramienta o tarea en el resultado.
type MiseImportEntry struct {
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Versions    []string `json:"versions,omitempty"`
	Run         []string `json:"run,omitempty"`
	File        string   `json:"file,omitempty"`
	FileSHA256  string   `json:"file_sha256,omitempty"`
	Dir         string   `json:"dir,omitempty"`
	Description string   `json:"description,omitempty"`
	Depends     []string `json:"depends,omitempty"`
}

// MiseImportChange es una entrada aprobada que cambia, con ambos valores.
type MiseImportChange struct {
	Kind   string          `json:"kind"`
	Name   string          `json:"name"`
	Before MiseImportEntry `json:"before"`
	After  MiseImportEntry `json:"after"`
}

// MiseImportOrigin identifica el origen revisado.
type MiseImportOrigin struct {
	Workspace  string `json:"workspace"`
	Repository string `json:"repository"`
	File       string `json:"file"`
}

// MiseImportSourceInfo es la procedencia de una importación.
type MiseImportSourceInfo struct {
	Repository string `json:"repository"`
	URLSHA256  string `json:"url_sha256"`
	File       string `json:"file"`
}

func sourceInfo(s catalog.MiseImportSource) *MiseImportSourceInfo {
	return &MiseImportSourceInfo{Repository: s.Repository(), URLSHA256: s.URLSHA256(), File: s.File()}
}

// MiseImportResult describe la revisión o la aplicación de `project import-mise`.
type MiseImportResult struct {
	Project string            `json:"project"`
	Mode    string            `json:"mode"`
	Status  string            `json:"status"`
	Path    string            `json:"path"`
	Origin  *MiseImportOrigin `json:"origin,omitempty"`
	// Source es la procedencia propuesta y PreviousSource, la registrada.
	Source         *MiseImportSourceInfo `json:"source,omitempty"`
	PreviousSource *MiseImportSourceInfo `json:"previous_source,omitempty"`
	SourceChanged  bool                  `json:"source_changed"`
	Explicit       bool                  `json:"explicit_selection"`
	Empty          bool                  `json:"empty_selection"`
	Added          []MiseImportEntry     `json:"added"`
	Changed        []MiseImportChange    `json:"changed"`
	Removed        []MiseImportEntry     `json:"removed"`
	Unchanged      []string              `json:"unchanged"`
	// UnchangedEntries son las mismas que Unchanged, con el tipo y el nombre
	// separados: un nombre de tarea puede tener `:`.
	UnchangedEntries []catalog.MiseEntryRef `json:"unchanged_entries"`
	Conflicts        []catalog.MiseConflict `json:"conflicts"`
	Skipped          []catalog.MiseSkipped  `json:"skipped"`
	Ignored          []string               `json:"ignored_sections"`
}

// Text devuelve la revisión legible.
func (r MiseImportResult) Text() string {
	var b strings.Builder
	switch {
	case r.Mode == "clear" && r.Status == MiseImportReviewed:
		fmt.Fprintf(&b, "Retiro de la importación de mise de %s (%s)", r.Project, r.Path)
	case r.Origin != nil:
		fmt.Fprintf(&b, "Importación de mise de %s desde el workspace %s (repositorio %s, %s)",
			r.Project, r.Origin.Workspace, r.Origin.Repository, r.Origin.File)
	default:
		fmt.Fprintf(&b, "Importación de mise de %s", r.Project)
	}
	if r.SourceChanged && r.Source != nil && r.PreviousSource != nil {
		fmt.Fprintf(&b, "\n  ~ procedencia: repositorio %s (URL %s) → repositorio %s (URL %s)",
			r.PreviousSource.Repository, shortSHA(r.PreviousSource.URLSHA256), r.Source.Repository, shortSHA(r.Source.URLSHA256))
	}
	for _, e := range r.Added {
		fmt.Fprintf(&b, "\n  + %s", describeImportEntry(e))
	}
	for _, c := range r.Changed {
		fmt.Fprintf(&b, "\n  ~ %s\n      antes:  %s\n      ahora:  %s", entryLabel(c.Kind, c.Name), describeImportValue(c.Before), describeImportValue(c.After))
	}
	for _, e := range r.Removed {
		fmt.Fprintf(&b, "\n  - %s", describeImportEntry(e))
	}
	for _, c := range r.Conflicts {
		fmt.Fprintf(&b, "\n  ! conflicto: %s ya la declara la configuración manual (%s)", entryLabel(c.Kind, c.Name), c.Manual)
	}
	for _, s := range r.Skipped {
		mark := "omitida"
		if s.Selected {
			mark = "incompatible"
		}
		fmt.Fprintf(&b, "\n  · %s %s: %s", mark, entryLabel(s.Kind, s.Name), s.Reason)
	}
	if len(r.Ignored) > 0 {
		fmt.Fprintf(&b, "\n  · secciones omitidas (solo se importan herramientas y tareas): %s", strings.Join(r.Ignored, ", "))
	}
	if r.Empty && r.Mode != "clear" {
		b.WriteString("\nLa selección está vacía: no hay entradas para importar.")
	}
	switch r.Status {
	case MiseImportReviewed:
		switch {
		case len(r.Conflicts) > 0 || hasSelectedSkipped(r.Skipped):
			b.WriteString("\nNo se puede aplicar: resuelve los conflictos o las entradas incompatibles, o cambia la selección.")
		case r.Mode == "clear" && len(r.Removed) == 0:
			b.WriteString("\nEl proyecto no tiene una importación aprobada.")
		case r.Mode == "clear":
			fmt.Fprintf(&b, "\nPara retirarla: yoby project import-mise %s --clear --yes", r.Project)
		case r.Empty:
		case len(r.Added)+len(r.Changed)+len(r.Removed) == 0 && !r.SourceChanged:
			b.WriteString("\nLa importación está al día.")
		default:
			b.WriteString("\nRepite el comando con --yes para aplicarla.")
		}
	case MiseImportCreated, MiseImportUpdated:
		fmt.Fprintf(&b, "\nImportación guardada en %s. Ejecuta `yoby project lock %s` si cambió alguna herramienta.", r.Path, r.Project)
	case MiseImportRemoved:
		fmt.Fprintf(&b, "\nImportación retirada de %s. Ejecuta `yoby project lock %s` para ajustar el lockfile.", r.Path, r.Project)
	case MiseImportUnchanged:
		b.WriteString("\nLa importación está al día: no hay cambios que guardar.")
	}
	return b.String()
}

// ToolsChanged dice si el resultado agrega, cambia o quita herramientas:
// entonces falta fijarlas.
func (r MiseImportResult) ToolsChanged() bool {
	for _, e := range r.Added {
		if e.Kind == catalog.MiseEntryTool {
			return true
		}
	}
	for _, c := range r.Changed {
		if c.Kind == catalog.MiseEntryTool {
			return true
		}
	}
	for _, e := range r.Removed {
		if e.Kind == catalog.MiseEntryTool {
			return true
		}
	}
	return false
}

// Blocked dice si la revisión no se puede aplicar: un conflicto, o una
// entrada elegida que es incompatible.
func (r MiseImportResult) Blocked() bool {
	return len(r.Conflicts) > 0 || hasSelectedSkipped(r.Skipped)
}

func hasSelectedSkipped(skipped []catalog.MiseSkipped) bool {
	for _, s := range skipped {
		if s.Selected {
			return true
		}
	}
	return false
}

func entryLabel(kind, name string) string {
	if kind == catalog.MiseEntryTool {
		return "herramienta " + name
	}
	return "tarea " + name
}

func describeImportEntry(e MiseImportEntry) string {
	return entryLabel(e.Kind, e.Name) + ": " + describeImportValue(e)
}

// Value es el valor de la entrada como lo muestra la revisión del CLI: las
// versiones de una herramienta, o el comando, el directorio y la descripción
// de una tarea.
func (e MiseImportEntry) Value() string { return describeImportValue(e) }

func describeImportValue(e MiseImportEntry) string {
	if e.Kind == catalog.MiseEntryTool {
		return strings.Join(e.Versions, ", ")
	}
	var parts []string
	if len(e.Run) > 0 {
		parts = append(parts, "run "+fmt.Sprintf("%q", e.Run))
	}
	if e.File != "" {
		parts = append(parts, fmt.Sprintf("file %s (sha256 %s)", e.File, shortSHA(e.FileSHA256)))
	}
	dir := e.Dir
	if dir == "" {
		dir = "."
	}
	parts = append(parts, "dir "+dir)
	if len(e.Depends) > 0 {
		parts = append(parts, "depends "+strings.Join(e.Depends, ", "))
	}
	if e.Description != "" {
		parts = append(parts, fmt.Sprintf("description %q", e.Description))
	}
	return strings.Join(parts, "; ")
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func toolEntry(t catalog.ImportedTool) MiseImportEntry {
	return MiseImportEntry{Kind: catalog.MiseEntryTool, Name: t.Key(), Versions: t.Versions()}
}

func taskEntry(t catalog.ImportedTask) MiseImportEntry {
	return MiseImportEntry{
		Kind: catalog.MiseEntryTask, Name: t.Name(), Run: t.Run(), File: t.File(), FileSHA256: t.FileSHA256(),
		Dir: t.Dir(), Description: t.Description(), Depends: t.Depends(),
	}
}

func entryOf(v any) MiseImportEntry {
	switch e := v.(type) {
	case catalog.ImportedTool:
		return toolEntry(e)
	case catalog.ImportedTask:
		return taskEntry(e)
	}
	return MiseImportEntry{}
}

func importResult(projectID string, review catalog.MiseReview, mode string) MiseImportResult {
	res := MiseImportResult{
		Project:          projectID,
		Mode:             mode,
		Status:           MiseImportReviewed,
		Path:             review.Proposal.Path(),
		Explicit:         review.Explicit,
		Empty:            review.Empty(),
		Added:            []MiseImportEntry{},
		Changed:          []MiseImportChange{},
		Removed:          []MiseImportEntry{},
		Unchanged:        append([]string{}, review.Unchanged...),
		UnchangedEntries: append([]catalog.MiseEntryRef{}, review.UnchangedEntries...),
		Conflicts:        append([]catalog.MiseConflict{}, review.Conflicts...),
		Skipped:          append([]catalog.MiseSkipped{}, review.Skipped...),
		Ignored:          []string{},
		SourceChanged:    review.SourceChanged,
	}
	if review.Proposal.Exists() {
		res.Source = sourceInfo(review.Proposal.Source())
	}
	if review.PreviousSource != (catalog.MiseImportSource{}) {
		res.PreviousSource = sourceInfo(review.PreviousSource)
	}
	for _, t := range review.AddedTools {
		res.Added = append(res.Added, toolEntry(t))
	}
	for _, t := range review.AddedTasks {
		res.Added = append(res.Added, taskEntry(t))
	}
	for _, c := range review.Changes {
		res.Changed = append(res.Changed, MiseImportChange{Kind: c.Kind, Name: c.Name, Before: entryOf(c.Before), After: entryOf(c.After)})
	}
	for _, t := range review.RemovedTools {
		res.Removed = append(res.Removed, toolEntry(t))
	}
	for _, t := range review.RemovedTasks {
		res.Removed = append(res.Removed, taskEntry(t))
	}
	return res
}

// miseImportDeps permite probar la importación sin el ejecutor real.
type miseImportDeps struct {
	applier  planApplier
	ownerUID int
	// afterReview corre entre la primera revisión y el candado (pruebas de
	// cambios concurrentes).
	afterReview func()
}

// ProjectImportMise revisa o aplica la importación de mise de un proyecto (ADR-0019).
func ProjectImportMise(ctx context.Context, opts ProjectImportMiseOptions) (MiseImportResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return MiseImportResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return importMiseAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultMiseImportDeps())
}

func importMiseAt(ctx context.Context, catalogDir, localFile string, opts ProjectImportMiseOptions, deps miseImportDeps) (_ MiseImportResult, err error) {
	defer func() { err = preferTransport(err) }()
	fromGiven := opts.From != "" || opts.FromSet
	if opts.FromSet && opts.From == "" {
		return MiseImportResult{}, NewError(CategoryUsage, "cli.usage", "--from necesita el nombre de un workspace")
	}
	if opts.Clear == fromGiven {
		return MiseImportResult{}, NewError(CategoryUsage, "cli.usage", "indica exactamente uno de --from <workspace> o --clear")
	}
	if opts.Clear && len(opts.Tools)+len(opts.Tasks) > 0 {
		return MiseImportResult{}, NewError(CategoryUsage, "cli.usage", "--clear no admite --tool ni --task")
	}

	cat, localCfg, proj, err := loadImportContext(catalogDir, localFile, opts.Project)
	if err != nil {
		return MiseImportResult{}, err
	}
	review, origin, err := reviewImport(ctx, cat, localCfg, proj, opts, deps)
	if err != nil {
		return MiseImportResult{}, err
	}
	if !opts.Yes {
		res := importResultFor(proj, review, origin, opts)
		return res, nil
	}
	if err := checkApplicable(proj, review, origin, opts); err != nil {
		return MiseImportResult{}, err
	}
	if deps.afterReview != nil {
		deps.afterReview()
	}

	// Con --yes, bajo el candado del proyecto, se relee el catálogo y el
	// origen y se aplica sobre esa observación coherente.
	release, err := acquireProjectLock(proj.ID(), deps.ownerUID)
	if err != nil {
		return MiseImportResult{}, err
	}
	defer release()
	cat, localCfg, proj, err = loadImportContext(catalogDir, localFile, opts.Project)
	if err != nil {
		return MiseImportResult{}, err
	}
	review, origin, err = reviewImport(ctx, cat, localCfg, proj, opts, deps)
	if err != nil {
		return MiseImportResult{}, err
	}
	if err := checkApplicable(proj, review, origin, opts); err != nil {
		return MiseImportResult{}, err
	}
	res := importResultFor(proj, review, origin, opts)

	prev := proj.MiseImport()
	next := review.Proposal
	message := "chore(catalog): importar mise en " + proj.ID().String()
	if opts.Clear {
		next = catalog.MiseImport{}
		message = "chore(catalog): retirar la importación de mise de " + proj.ID().String()
	}
	storePlan, changed, err := catalog.PlanMiseImportStore(catalogDir, prev, next, message)
	if err != nil {
		return MiseImportResult{}, WrapError(CategoryGeneral, "catalog.write_failed", err.Error(), err)
	}
	if !changed {
		res.Status = MiseImportUnchanged
		return res, nil
	}
	if err := checkGitIdentityIn(ctx, catalogDir); err != nil {
		return MiseImportResult{}, err
	}
	if err := applyCatalogPlan(ctx, deps.applier, storePlan); err != nil {
		return MiseImportResult{}, err
	}
	switch {
	case opts.Clear:
		res.Status = MiseImportRemoved
	case prev.Exists():
		res.Status = MiseImportUpdated
	default:
		res.Status = MiseImportCreated
	}
	return res, nil
}

func importResultFor(proj catalog.Project, review catalog.MiseReview, origin *importOrigin, opts ProjectImportMiseOptions) MiseImportResult {
	mode := "import"
	if opts.Clear {
		mode = "clear"
	}
	res := importResult(proj.ID().String(), review, mode)
	if opts.Clear {
		res.Path = proj.MiseImport().Path()
		res.Empty = false
	}
	if origin != nil {
		res.Origin = &MiseImportOrigin{Workspace: origin.workspace, Repository: origin.repository, File: catalog.MiseSourceFile}
		res.Ignored = append(res.Ignored, origin.ignored...)
	}
	return res
}

// checkApplicable comprueba, antes de modificar nada, que la revisión se pueda
// aplicar con --yes.
func checkApplicable(proj catalog.Project, review catalog.MiseReview, origin *importOrigin, opts ProjectImportMiseOptions) error {
	if opts.Clear {
		return nil
	}
	res := importResultFor(proj, review, origin, opts)
	if review.Blocked() {
		code := "mise.import_incompatible"
		msg := "la selección incluye entradas incompatibles; revisa el detalle o cambia la selección"
		if len(review.Conflicts) > 0 {
			code = "mise.import_conflict"
			names := make([]string, 0, len(review.Conflicts))
			for _, c := range review.Conflicts {
				names = append(names, entryLabel(c.Kind, c.Name))
			}
			msg = fmt.Sprintf("la selección choca con la configuración manual de %s: %s; quítalas de la selección o del TOML manual",
				proj.Mise().ConfigPath(), strings.Join(names, ", "))
		}
		return NewError(CategoryGeneral, code, msg).WithDetails(res)
	}
	if review.Empty() {
		return NewError(CategoryGeneral, "mise.import_empty",
			fmt.Sprintf("la selección está vacía; para retirar la importación usa `yoby project import-mise %s --clear --yes`", proj.ID())).WithDetails(res)
	}
	// La capa que quedaría con lo propuesto debe poder componerse: si el TOML
	// manual no la admite, `open` y `project lock` fallarían después.
	if _, err := effectiveProjectMise(proj.WithMiseImport(review.Proposal), nil); err != nil {
		if cmdErr, ok := AsError(err); ok {
			return cmdErr.WithDetails(res)
		}
		return err
	}
	return nil
}

func loadImportContext(catalogDir, localFile, projectArg string) (catalog.Catalog, config.LocalConfig, catalog.Project, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return catalog.Catalog{}, config.LocalConfig{}, catalog.Project{}, err
	}
	localCfg, err := config.LoadLocal(localFile)
	if err != nil {
		return catalog.Catalog{}, config.LocalConfig{}, catalog.Project{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	if localCfg, err = catalog.ValidateLocalRefs(cat, localCfg); err != nil {
		return catalog.Catalog{}, config.LocalConfig{}, catalog.Project{}, WrapError(CategoryGeneral, "config.local_invalid", err.Error(), err)
	}
	id, parseErr := catalog.ParseID(projectArg)
	proj, ok := cat.Projects()[id]
	if parseErr != nil || !ok {
		return catalog.Catalog{}, config.LocalConfig{}, catalog.Project{}, NewError(CategoryGeneral, "project.not_found",
			fmt.Sprintf("el proyecto %q no existe en el catálogo", projectArg))
	}
	return cat, localCfg, proj, nil
}

type importOrigin struct {
	workspace  string
	repository string
	ignored    []string
}

func sourceInvalid(ws, reason string) error {
	return NewError(CategoryGeneral, "mise.import_source_invalid",
		fmt.Sprintf("el origen %s no sirve para importar mise: %s", ws, reason))
}

// reviewImport lee el origen (con --from) o describe el retiro (--clear). El
// checkout se lee por el puerto de su target, la máquina actual o uno remoto;
// la conexión se cierra al terminar la lectura.
func reviewImport(ctx context.Context, cat catalog.Catalog, localCfg config.LocalConfig, proj catalog.Project, opts ProjectImportMiseOptions, deps miseImportDeps) (catalog.MiseReview, *importOrigin, error) {
	if opts.Clear {
		return catalog.ReviewMiseClear(proj), nil, nil
	}
	wsID, err := catalog.ParseID(opts.From)
	ws, ok := cat.Workspaces()[wsID]
	if err != nil || !ok {
		return catalog.MiseReview{}, nil, NewError(CategoryGeneral, "workspace.not_found",
			fmt.Sprintf("el workspace %q no existe en el catálogo", opts.From))
	}
	if ws.Project() != proj.ID() {
		return catalog.MiseReview{}, nil, sourceInvalid(opts.From, fmt.Sprintf("pertenece al proyecto %s, no a %s", ws.Project(), proj.ID()))
	}
	repo, ok := proj.PrimaryRepository()
	if !ok {
		return catalog.MiseReview{}, nil, sourceInvalid(opts.From, fmt.Sprintf("el proyecto %s no declara un repositorio principal", proj.ID()))
	}
	resolved := target.Classify(cat.Targets()[ws.Target()], localCfg)
	if resolved.Kind == target.KindUnreachable {
		return catalog.MiseReview{}, nil, sourceInvalid(opts.From, resolved.Reason)
	}
	port, resolved, err := connectAnyTarget(ctx, resolved, deps.localTarget())
	if err != nil {
		return catalog.MiseReview{}, nil, err
	}
	defer port.Close()
	checkout := portCheckout{port: port, root: resolved.RootDir, ws: wsID, repo: repo.Name(),
		path: filepath.Join(resolved.WorkspaceDir(wsID), "repositories", repo.Name())}
	data, err := checkout.ReadFile(catalog.MiseSourceFile)
	if err != nil {
		if cut := findTransport(err); cut != nil {
			return catalog.MiseReview{}, nil, cut
		}
		if errors.Is(err, fs.ErrNotExist) {
			return catalog.MiseReview{}, nil, sourceInvalid(opts.From, fmt.Sprintf("falta %s en el checkout de %s (%s)", catalog.MiseSourceFile, repo.Name(), checkout.Path()))
		}
		return catalog.MiseReview{}, nil, sourceInvalid(opts.From, fmt.Sprintf("%s del checkout de %s (%s): %v", catalog.MiseSourceFile, repo.Name(), checkout.Path(), err))
	}
	parsed, err := catalog.ParseMiseSource(data)
	if err != nil {
		return catalog.MiseReview{}, nil, sourceInvalid(opts.From, fmt.Sprintf("%s del checkout de %s: %v", catalog.MiseSourceFile, repo.Name(), err))
	}
	if err := observeSourceTasks(checkout, &parsed); err != nil {
		return catalog.MiseReview{}, nil, err
	}

	review, err := catalog.ReviewMiseImport(catalog.MiseReviewInput{
		Project:     proj,
		Source:      catalog.NewMiseImportSource(repo),
		Parsed:      parsed,
		SelectTools: opts.Tools,
		SelectTasks: opts.Tasks,
	})
	if err != nil {
		return catalog.MiseReview{}, nil, WrapError(CategoryGeneral, "mise.import_failed", err.Error(), err)
	}
	if len(review.MissingTools)+len(review.MissingTasks) > 0 {
		var parts []string
		if len(review.MissingTools) > 0 {
			parts = append(parts, "herramientas "+strings.Join(review.MissingTools, ", "))
		}
		if len(review.MissingTasks) > 0 {
			parts = append(parts, "tareas "+strings.Join(review.MissingTasks, ", "))
		}
		return catalog.MiseReview{}, nil, NewError(CategoryGeneral, "mise.import_selection_invalid",
			fmt.Sprintf("%s del checkout de %s no declara %s", catalog.MiseSourceFile, repo.Name(), strings.Join(parts, " ni "))).
			WithDetails(map[string][]string{"tools": nonNil(review.MissingTools), "tasks": nonNil(review.MissingTasks)})
	}
	return review, &importOrigin{workspace: wsID.String(), repository: repo.Name(), ignored: parsed.Ignored}, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// observeSourceTasks lee, dentro del checkout, los scripts y directorios de
// las tareas importables: agrega la huella de cada script y marca como no
// importable la tarea cuyo script o directorio no se puede verificar. Un
// corte de la conexión con el target no es un motivo: detiene la revisión.
func observeSourceTasks(checkout portCheckout, parsed *catalog.MiseSource) error {
	for i, entry := range parsed.Tasks {
		if entry.Reason != "" {
			continue
		}
		task := entry.Task
		if err := checkout.CheckDir(task.Dir()); err != nil {
			if cut := findTransport(err); cut != nil {
				return cut
			}
			parsed.Tasks[i].Reason = "el directorio de trabajo no se puede verificar: " + checkoutReason(err)
			continue
		}
		if !task.IsFile() {
			continue
		}
		data, err := checkout.ReadFile(task.File())
		if err != nil {
			if cut := findTransport(err); cut != nil {
				return cut
			}
			parsed.Tasks[i].Reason = "el script no se puede verificar: " + checkoutReason(err)
			continue
		}
		parsed.Tasks[i].Task = task.WithFileSHA256(catalog.SHA256Hex(data))
	}
	return nil
}

func checkoutReason(err error) string { return err.Error() }

// portCheckout es el checkout de un repositorio del workspace, leído por el
// puerto del target: sin enlaces en ningún componente.
type portCheckout struct {
	port targetPort
	root string
	ws   catalog.ID
	repo string
	path string
}

func (c portCheckout) Path() string { return c.path }
func (c portCheckout) ReadFile(rel string) ([]byte, error) {
	return c.port.CheckoutReadFile(c.root, c.ws, c.repo, rel)
}
func (c portCheckout) CheckDir(rel string) error {
	return c.port.CheckoutCheckDir(c.root, c.ws, c.repo, rel)
}
