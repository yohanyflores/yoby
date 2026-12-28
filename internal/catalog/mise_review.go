package catalog

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// MiseSourceTool es una herramienta declarada en el mise.toml del origen: la
// herramienta importable o el motivo por el que no lo es.
type MiseSourceTool struct {
	Key    string
	Tool   ImportedTool
	Reason string
}

// MiseSourceTask es una tarea declarada en el mise.toml del origen: la tarea
// importable o el motivo por el que no lo es.
type MiseSourceTask struct {
	Name   string
	Task   ImportedTask
	Reason string
}

// MiseSource es lo que declara el mise.toml del origen, interpretado con la
// gramática del subconjunto importable (ADR-0019).
type MiseSource struct {
	Tools []MiseSourceTool
	Tasks []MiseSourceTask
	// Ignored son las secciones del archivo ajenas a herramientas y tareas
	// (entorno, hooks, ajustes, plugins, includes…), que nunca se importan.
	Ignored []string
}

// ParseMiseSource interpreta el mise.toml de un repositorio. Falla si no es
// TOML o si [tools] o [tasks] no son tablas. Las tareas de archivo quedan sin
// huella: la agrega quien lee el script del checkout.
func ParseMiseSource(data []byte) (MiseSource, error) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return MiseSource{}, fmt.Errorf("no es TOML válido: %w", err)
	}
	var src MiseSource
	for _, key := range slices.Sorted(maps.Keys(doc)) {
		if key != "tools" && key != "tasks" {
			src.Ignored = append(src.Ignored, key)
		}
	}
	if raw, ok := doc["tools"]; ok {
		table, ok := raw.(map[string]any)
		if !ok {
			return MiseSource{}, errors.New("[tools] no es una tabla")
		}
		for _, key := range slices.Sorted(maps.Keys(table)) {
			entry := MiseSourceTool{Key: key}
			tool, err := NewImportedTool(key, table[key])
			if err != nil {
				entry.Reason = err.Error()
			} else {
				entry.Tool = tool
			}
			src.Tools = append(src.Tools, entry)
		}
	}
	if raw, ok := doc["tasks"]; ok {
		table, ok := raw.(map[string]any)
		if !ok {
			return MiseSource{}, errors.New("[tasks] no es una tabla")
		}
		for _, name := range slices.Sorted(maps.Keys(table)) {
			entry := MiseSourceTask{Name: name}
			task, err := NewImportedTaskFromSource(name, table[name])
			if err != nil {
				entry.Reason = err.Error()
			} else {
				entry.Task = task
			}
			src.Tasks = append(src.Tasks, entry)
		}
	}
	return src, nil
}

// MiseEntryRef nombra una entrada de una importación: su tipo y su nombre.
type MiseEntryRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// MiseReviewInput reúne lo que compara la revisión de una importación.
type MiseReviewInput struct {
	Project Project
	Source  MiseImportSource
	Parsed  MiseSource
	// SelectTools y SelectTasks son los nombres de --tool y --task. Si los
	// dos están vacíos, la selección es implícita: todo lo compatible.
	SelectTools []string
	SelectTasks []string
}

// MiseSkipped es una entrada del origen que no entra en la propuesta.
type MiseSkipped struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	// Selected indica que la eligió una selección explícita: impide aplicarla.
	Selected bool `json:"selected"`
}

// MiseConflict es una entrada propuesta que repite una declaración manual.
type MiseConflict struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Manual string `json:"manual"`
}

// MiseEntryChange es una entrada aprobada cuyo valor propuesto cambió.
type MiseEntryChange struct {
	Kind   string
	Name   string
	Before any
	After  any
}

// MiseReview es el resultado puro de revisar una importación.
type MiseReview struct {
	Explicit bool
	// Missing son los selectores que no existen en su sección del origen.
	MissingTools []string
	MissingTasks []string
	Proposal     MiseImport
	AddedTools   []ImportedTool
	AddedTasks   []ImportedTask
	RemovedTools []ImportedTool
	RemovedTasks []ImportedTask
	// Unchanged son las entradas aprobadas sin cambios, como `tipo:nombre`;
	// UnchangedEntries, las mismas con el tipo y el nombre separados (un
	// nombre de tarea puede tener `:`).
	Unchanged        []string
	UnchangedEntries []MiseEntryRef
	Changes          []MiseEntryChange
	Conflicts        []MiseConflict
	Skipped          []MiseSkipped
	// SourceChanged indica que la procedencia propuesta (repositorio, huella
	// de su URL o archivo) difiere de la registrada.
	SourceChanged  bool
	PreviousSource MiseImportSource
}

// Empty indica que la selección no tiene ninguna entrada.
func (r MiseReview) Empty() bool { return !r.Proposal.Exists() }

// Blocked indica si aplicar la propuesta debe fallar por una entrada elegida
// incompatible o por un conflicto con la configuración manual.
func (r MiseReview) Blocked() bool {
	if len(r.Conflicts) > 0 {
		return true
	}
	for _, s := range r.Skipped {
		if s.Selected {
			return true
		}
	}
	return false
}

// UpToDate indica si la propuesta coincide con lo ya aprobado.
func (r MiseReview) UpToDate(prev MiseImport) bool {
	return prev.Exists() && r.Proposal.Exists() && prev.Format() == r.Proposal.Format()
}

// ReviewMiseImport compara el origen con lo aprobado (spec capas, "Resultado
// de la revisión de mise" y "Selección de entradas de mise").
func ReviewMiseImport(in MiseReviewInput) (MiseReview, error) {
	r := MiseReview{Explicit: len(in.SelectTools)+len(in.SelectTasks) > 0}
	srcTools := map[string]MiseSourceTool{}
	for _, t := range in.Parsed.Tools {
		srcTools[t.Key] = t
	}
	srcTasks := map[string]MiseSourceTask{}
	for _, t := range in.Parsed.Tasks {
		srcTasks[t.Name] = t
	}
	for _, name := range in.SelectTools {
		if _, ok := srcTools[name]; !ok && !slices.Contains(r.MissingTools, name) {
			r.MissingTools = append(r.MissingTools, name)
		}
	}
	for _, name := range in.SelectTasks {
		if _, ok := srcTasks[name]; !ok && !slices.Contains(r.MissingTasks, name) {
			r.MissingTasks = append(r.MissingTasks, name)
		}
	}
	if len(r.MissingTools)+len(r.MissingTasks) > 0 {
		return r, nil
	}

	chosenTool := func(key string) bool { return !r.Explicit || slices.Contains(in.SelectTools, key) }
	chosenTask := func(name string) bool { return !r.Explicit || slices.Contains(in.SelectTasks, name) }
	skip := func(kind, name, reason string) {
		r.Skipped = append(r.Skipped, MiseSkipped{Kind: kind, Name: name, Reason: reason, Selected: r.Explicit})
	}

	var tools []ImportedTool
	for _, t := range in.Parsed.Tools {
		if !chosenTool(t.Key) {
			continue
		}
		if t.Reason != "" {
			skip(MiseEntryTool, t.Key, t.Reason)
			continue
		}
		tools = append(tools, t.Tool)
	}
	if probs := duplicateToolNames(tools); len(probs) > 0 {
		for _, key := range probs {
			skip(MiseEntryTool, key, "repite el nombre normalizado de otra herramienta del origen")
		}
		tools = slices.DeleteFunc(tools, func(t ImportedTool) bool { return slices.Contains(probs, t.Key()) })
	}

	decl := ManualDeclarations(in.Project.Mise())
	tasks := map[string]ImportedTask{}
	for _, t := range in.Parsed.Tasks {
		if !chosenTask(t.Name) {
			continue
		}
		if t.Reason != "" {
			skip(MiseEntryTask, t.Name, t.Reason)
			continue
		}
		tasks[t.Name] = t.Task
	}
	// Dependencias y ciclos, en cascada hasta un punto fijo: una tarea elegida
	// necesita las suyas entre las elegidas que siguen en pie o en la
	// configuración manual, y queda fuera si forma un ciclo. Quitar una tarea
	// puede dejar sin dependencia a otra, y así hasta que nada cambie: la
	// propuesta solo tiene tareas que `open` puede activar.
	for {
		for changed := true; changed; {
			changed = false
			for _, name := range slices.Sorted(maps.Keys(tasks)) {
				for _, dep := range tasks[name].Depends() {
					if _, ok := tasks[dep]; ok {
						continue
					}
					if _, ok := decl.Tasks[dep]; ok {
						continue
					}
					reason := fmt.Sprintf("necesita la dependencia %q, que no está en la selección ni en la configuración manual", dep)
					if r.Explicit {
						if _, ok := srcTasks[dep]; ok && slices.Contains(in.SelectTasks, dep) {
							reason = fmt.Sprintf("necesita la dependencia %q, que quedó fuera de la propuesta", dep)
						} else if ok {
							reason = fmt.Sprintf("necesita la dependencia %q; agrégala con --task %s", dep, dep)
						}
					}
					skip(MiseEntryTask, name, reason)
					delete(tasks, name)
					changed = true
					break
				}
			}
		}
		current := make([]ImportedTask, 0, len(tasks))
		for _, name := range slices.Sorted(maps.Keys(tasks)) {
			current = append(current, tasks[name])
		}
		cycle := TaskCycle(current)
		if len(cycle) == 0 {
			break
		}
		for _, name := range cycle {
			skip(MiseEntryTask, name, "forma un ciclo de dependencias entre "+strings.Join(cycle, ", "))
			delete(tasks, name)
		}
	}
	taskList := make([]ImportedTask, 0, len(tasks))
	for _, name := range slices.Sorted(maps.Keys(tasks)) {
		taskList = append(taskList, tasks[name])
	}
	slices.SortFunc(r.Skipped, func(a, b MiseSkipped) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})

	for _, t := range tools {
		if by, ok := decl.Tools[t.Name()]; ok {
			r.Conflicts = append(r.Conflicts, MiseConflict{Kind: MiseEntryTool, Name: t.Key(), Manual: by})
		}
	}
	for _, t := range taskList {
		if by, ok := decl.Tasks[t.Name()]; ok {
			r.Conflicts = append(r.Conflicts, MiseConflict{Kind: MiseEntryTask, Name: t.Name(), Manual: by})
		}
	}

	proposal, err := NewMiseImport(in.Project.ID(), in.Source, tools, taskList)
	if err != nil {
		return MiseReview{}, err
	}
	r.Proposal = proposal
	r.diff(in.Project.MiseImport())
	return r, nil
}

func duplicateToolNames(tools []ImportedTool) []string {
	byName := map[string][]string{}
	for _, t := range tools {
		byName[t.Name()] = append(byName[t.Name()], t.Key())
	}
	var dups []string
	for _, keys := range byName {
		if len(keys) > 1 {
			dups = append(dups, keys...)
		}
	}
	slices.Sort(dups)
	return dups
}

// diff compara la propuesta con el registro anterior, por clave de
// herramienta y nombre de tarea.
func (r *MiseReview) diff(prev MiseImport) {
	if prev.Exists() {
		r.PreviousSource = prev.Source()
		r.SourceChanged = r.Proposal.Exists() && prev.Source() != r.Proposal.Source()
	}
	for _, t := range r.Proposal.Tools() {
		old, ok := prev.Tool(t.Key())
		switch {
		case !ok || !prev.Exists():
			r.AddedTools = append(r.AddedTools, t)
		case old.Equal(t):
			r.Unchanged = append(r.Unchanged, MiseEntryTool+":"+t.Key())
			r.UnchangedEntries = append(r.UnchangedEntries, MiseEntryRef{Kind: MiseEntryTool, Name: t.Key()})
		default:
			r.Changes = append(r.Changes, MiseEntryChange{Kind: MiseEntryTool, Name: t.Key(), Before: old, After: t})
		}
	}
	for _, t := range r.Proposal.Tasks() {
		old, ok := prev.Task(t.Name())
		switch {
		case !ok || !prev.Exists():
			r.AddedTasks = append(r.AddedTasks, t)
		case old.Equal(t):
			r.Unchanged = append(r.Unchanged, MiseEntryTask+":"+t.Name())
			r.UnchangedEntries = append(r.UnchangedEntries, MiseEntryRef{Kind: MiseEntryTask, Name: t.Name()})
		default:
			r.Changes = append(r.Changes, MiseEntryChange{Kind: MiseEntryTask, Name: t.Name(), Before: old, After: t})
		}
	}
	if !prev.Exists() {
		return
	}
	for _, t := range prev.Tools() {
		if _, ok := r.Proposal.Tool(t.Key()); !ok {
			r.RemovedTools = append(r.RemovedTools, t)
		}
	}
	for _, t := range prev.Tasks() {
		if _, ok := r.Proposal.Task(t.Name()); !ok {
			r.RemovedTasks = append(r.RemovedTasks, t)
		}
	}
}

// ReviewMiseClear describe el retiro de la importación: todas sus entradas salen.
func ReviewMiseClear(p Project) MiseReview {
	r := MiseReview{Proposal: MiseImport{path: p.MiseImport().Path()}}
	r.diff(p.MiseImport())
	return r
}
