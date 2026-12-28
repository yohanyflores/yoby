package catalog

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/misetools"
)

// Tipos de entrada de una importación de mise.
const (
	MiseEntryTool = "tool"
	MiseEntryTask = "task"
)

// MiseDisplaced es una entrada importada que no tiene efecto porque la
// configuración manual declara el mismo nombre normalizado de herramienta o el
// mismo nombre o alias de tarea (spec capas, "Prioridad de la configuración
// manual de mise").
type MiseDisplaced struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// By es la declaración manual que la desplaza: la clave de la herramienta,
	// o el nombre de la tarea manual (con su alias si chocó por él).
	By string `json:"by"`
}

// MiseExcluded es una tarea importada que queda fuera porque una dependencia
// dejó de estar disponible (spec capas, "Disponibilidad de las tareas de mise
// importadas").
type MiseExcluded struct {
	Task       string `json:"task"`
	Dependency string `json:"dependency"`
}

// TaskRenderer da la tabla de mise con la que una tarea importada aparece en
// la capa efectiva (sus comandos con el guard, o su lanzador, y el directorio
// del contenedor). La arma quien conoce las rutas del contenedor.
type TaskRenderer func(ImportedTask) map[string]any

// EffectiveProjectMise es la capa efectiva del proyecto: la configuración
// manual más las entradas aprobadas que tienen efecto (ADR-0019).
type EffectiveProjectMise struct {
	layer     MiseLayer
	tools     []ImportedTool
	tasks     []ImportedTask
	displaced []MiseDisplaced
	excluded  []MiseExcluded
}

// Layer devuelve la capa con el config.toml efectivo y el lockfile del
// proyecto. Su configuración existe si existe el TOML manual o el registro.
func (e EffectiveProjectMise) Layer() MiseLayer { return e.layer }

// Tools devuelve las herramientas importadas que tienen efecto.
func (e EffectiveProjectMise) Tools() []ImportedTool { return slices.Clone(e.tools) }

// Tasks devuelve las tareas importadas que tienen efecto.
func (e EffectiveProjectMise) Tasks() []ImportedTask { return slices.Clone(e.tasks) }

// Displaced devuelve las entradas importadas desplazadas por la configuración manual.
func (e EffectiveProjectMise) Displaced() []MiseDisplaced { return slices.Clone(e.displaced) }

// Excluded devuelve las tareas importadas que quedaron fuera en cascada.
func (e EffectiveProjectMise) Excluded() []MiseExcluded { return slices.Clone(e.excluded) }

// ManualMiseDeclarations son los nombres que declara el TOML manual de un
// proyecto: herramientas por nombre normalizado y tareas por nombre o alias,
// con la clave o la tarea que los declara.
type ManualMiseDeclarations struct {
	Tools map[string]string
	Tasks map[string]string
}

// ManualDeclarations interpreta los nombres de herramientas y tareas del TOML
// manual de la capa (ya validado como TOML). Una tarea cuenta por su nombre y
// por sus alias, de tipo cadena o lista.
func ManualDeclarations(layer MiseLayer) ManualMiseDeclarations {
	decl := ManualMiseDeclarations{Tools: map[string]string{}, Tasks: map[string]string{}}
	for _, key := range layer.Config().Tools() {
		decl.Tools[misetools.Name(key)] = key
	}
	if !layer.Config().Exists() {
		return decl
	}
	var doc map[string]any
	if err := toml.Unmarshal(layer.Config().content, &doc); err != nil {
		return decl
	}
	tasks, _ := doc["tasks"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(tasks)) {
		decl.Tasks[name] = name
	}
	for _, name := range slices.Sorted(maps.Keys(tasks)) {
		table, ok := tasks[name].(map[string]any)
		if !ok {
			continue
		}
		var aliases []string
		switch a := table["alias"].(type) {
		case string:
			aliases = []string{a}
		case []any:
			for _, item := range a {
				if s, ok := item.(string); ok {
					aliases = append(aliases, s)
				}
			}
		}
		for _, alias := range aliases {
			if _, taken := decl.Tasks[alias]; !taken {
				decl.Tasks[alias] = fmt.Sprintf("%s (alias %s)", name, alias)
			}
		}
	}
	return decl
}

// MiseResolution son las entradas importadas de un proyecto que tienen
// efecto, las desplazadas por la configuración manual y las que quedan fuera
// en cascada (ADR-0019). Resolverlas no sintetiza el TOML fusionado, así que
// no falla sobre un catálogo válido.
type MiseResolution struct {
	manual    MiseLayer
	tools     []ImportedTool
	tasks     []ImportedTask
	displaced []MiseDisplaced
	excluded  []MiseExcluded
}

// Tools devuelve las herramientas importadas que tienen efecto.
func (r MiseResolution) Tools() []ImportedTool { return slices.Clone(r.tools) }

// Tasks devuelve las tareas importadas que tienen efecto.
func (r MiseResolution) Tasks() []ImportedTask { return slices.Clone(r.tasks) }

// Displaced devuelve las entradas importadas desplazadas por la configuración manual.
func (r MiseResolution) Displaced() []MiseDisplaced { return slices.Clone(r.displaced) }

// Excluded devuelve las tareas importadas que quedaron fuera en cascada.
func (r MiseResolution) Excluded() []MiseExcluded { return slices.Clone(r.excluded) }

// ToolKeys devuelve, ordenadas, las claves de las herramientas efectivas: las
// del TOML manual más las importadas con efecto.
func (r MiseResolution) ToolKeys() []string {
	keys := r.manual.Config().Tools()
	for _, t := range r.tools {
		keys = append(keys, t.Key())
	}
	slices.Sort(keys)
	return keys
}

// ToolsLayer devuelve la capa manual con las claves de las herramientas
// efectivas, para comprobar el lockfile por nombre como `yoby open`. Su
// contenido sigue siendo el TOML manual: no es la configuración efectiva.
func (r MiseResolution) ToolsLayer() MiseLayer {
	layer := r.manual
	cfg := layer.config
	cfg.tools = r.ToolKeys()
	cfg.exists = cfg.exists || len(r.tools) > 0
	layer.config = cfg
	return layer
}

// ResolveProjectMise resuelve qué entradas importadas tienen efecto. La
// configuración manual conserva prioridad: una entrada importada que repite
// un nombre manual queda desplazada. unavailable son las tareas importadas
// que quien abre no puede activar (script o directorio que no se verificó);
// las importadas que dependan de ellas, o de una tarea que ya no existe,
// quedan fuera en cascada.
func ResolveProjectMise(p Project, unavailable map[string]bool) MiseResolution {
	manual := p.Mise()
	imp := p.MiseImport()
	res := MiseResolution{manual: manual}
	if !imp.Exists() {
		return res
	}
	decl := ManualDeclarations(manual)

	for _, t := range imp.Tools() {
		if by, ok := decl.Tools[t.Name()]; ok {
			res.displaced = append(res.displaced, MiseDisplaced{Kind: MiseEntryTool, Name: t.Key(), By: by})
			continue
		}
		res.tools = append(res.tools, t)
	}

	active := map[string]ImportedTask{}
	for _, t := range imp.Tasks() {
		if by, ok := decl.Tasks[t.Name()]; ok {
			res.displaced = append(res.displaced, MiseDisplaced{Kind: MiseEntryTask, Name: t.Name(), By: by})
			continue
		}
		if unavailable[t.Name()] {
			continue
		}
		active[t.Name()] = t
	}
	// Exclusión en cascada hasta un punto fijo: una dependencia está disponible
	// si la declara el TOML manual o es una tarea importada activa.
	for changed := true; changed; {
		changed = false
		for _, name := range slices.Sorted(maps.Keys(active)) {
			for _, dep := range active[name].Depends() {
				if _, ok := decl.Tasks[dep]; ok {
					continue
				}
				if _, ok := active[dep]; ok {
					continue
				}
				res.excluded = append(res.excluded, MiseExcluded{Task: name, Dependency: dep})
				delete(active, name)
				changed = true
				break
			}
		}
	}
	slices.SortFunc(res.excluded, func(a, b MiseExcluded) int { return strings.Compare(a.Task, b.Task) })
	for _, name := range slices.Sorted(maps.Keys(active)) {
		res.tasks = append(res.tasks, active[name])
	}
	return res
}

// ComposeProjectMise arma la capa efectiva del proyecto con la resolución de
// ResolveProjectMise. Sin registro, la capa es la manual tal cual, con sus
// bytes. Las tareas importadas no disponibles no se renderizan.
func ComposeProjectMise(p Project, unavailable map[string]bool, render TaskRenderer) (EffectiveProjectMise, error) {
	manual := p.Mise()
	eff := EffectiveProjectMise{layer: manual}
	if !p.MiseImport().Exists() {
		return eff, nil
	}
	res := ResolveProjectMise(p, unavailable)
	eff.tools, eff.tasks, eff.displaced, eff.excluded = res.tools, res.tasks, res.displaced, res.excluded

	content := manual.Config().Content()
	if len(eff.tools)+len(eff.tasks) > 0 {
		var err error
		content, err = mergeMiseConfig(manual, eff.tools, eff.tasks, render)
		if err != nil {
			return EffectiveProjectMise{}, err
		}
	}
	eff.layer.config = MiseFile{exists: true, content: content, tools: res.ToolKeys()}
	return eff, nil
}

// mergeMiseConfig agrega las entradas importadas al TOML manual sin
// reserializarlo: mise evalúa [env] y otras secciones en el orden escrito, así
// que el texto manual queda intacto y las entradas se insertan según la forma
// en que el manual declara [tools] y [tasks] (encabezado, subtablas, claves
// con puntos en la raíz o tabla en línea). Las claves no chocan: las
// desplazadas ya se quitaron. El resultado se decodifica y se compara con el
// manual más las entradas; si no coinciden, falla.
func mergeMiseConfig(manual MiseLayer, tools []ImportedTool, tasks []ImportedTask, render TaskRenderer) ([]byte, error) {
	var base []byte
	expected := map[string]any{}
	if manual.Config().Exists() {
		base = manual.Config().content
		if err := toml.Unmarshal(base, &expected); err != nil {
			return nil, fmt.Errorf("%s: %w", manual.ConfigPath(), err)
		}
	}
	shapes, err := manualTOMLShape(base)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", manual.ConfigPath(), err)
	}

	var inserts []tomlInsert
	var tail strings.Builder
	if len(tools) > 0 {
		table, err := subTable(expected, "tools", manual.ConfigPath())
		if err != nil {
			return nil, err
		}
		entries := make([]tomlEntry, 0, len(tools))
		for _, t := range tools {
			table[t.Key()] = t.tomlValue()
			entries = append(entries, tomlEntry{key: []string{t.Key()}, value: inlineTOML(t.tomlValue())})
		}
		shape := shapes["tools"]
		switch shape.form {
		case formHeader:
			inserts = append(inserts, tomlInsert{at: shape.at, text: entryLines(entries, nil)})
		case formDotted:
			inserts = append(inserts, tomlInsert{at: 0, text: entryLines(entries, []string{"tools"})})
		case formInline:
			inserts = append(inserts, tomlInsert{at: shape.at, text: inlineEntries(entries, shape.empty)})
		default:
			tail.WriteString("\n[tools]\n" + entryLines(entries, nil))
		}
	}
	if len(tasks) > 0 {
		table, err := subTable(expected, "tasks", manual.ConfigPath())
		if err != nil {
			return nil, err
		}
		shape := shapes["tasks"]
		var inline []tomlEntry
		for _, t := range tasks {
			rendered := render(t)
			table[t.Name()] = rendered
			switch shape.form {
			case formDotted:
				inserts = append(inserts, tomlInsert{at: 0, text: entryLines(tableEntries(rendered), []string{"tasks", t.Name()})})
			case formInline:
				inline = append(inline, tomlEntry{key: []string{t.Name()}, value: inlineTOML(rendered)})
			default:
				fmt.Fprintf(&tail, "\n[tasks.%s]\n%s", tomlKey(t.Name()), entryLines(tableEntries(rendered), nil))
			}
		}
		if len(inline) > 0 {
			inserts = append(inserts, tomlInsert{at: shape.at, text: inlineEntries(inline, shape.empty)})
		}
	}

	var out bytes.Buffer
	out.WriteString("# Generado por yoby: " + manual.ConfigPath() + " más la importación aprobada (ADR-0019).\n")
	slices.SortStableFunc(inserts, func(a, b tomlInsert) int { return a.at - b.at })
	prev := 0
	for _, ins := range inserts {
		out.Write(base[prev:ins.at])
		if ins.at > 0 && base[ins.at-1] != '\n' && strings.HasSuffix(ins.text, "\n") {
			out.WriteString("\n")
		}
		out.WriteString(ins.text)
		prev = ins.at
	}
	out.Write(base[prev:])
	if !bytes.HasSuffix(out.Bytes(), []byte("\n")) {
		out.WriteString("\n")
	}
	out.WriteString(tail.String())

	var got map[string]any
	if err := toml.Unmarshal(out.Bytes(), &got); err != nil {
		return nil, fmt.Errorf("%s: no se pudieron agregar las entradas importadas: %w", manual.ConfigPath(), err)
	}
	if !reflect.DeepEqual(normalizeTOML(got), normalizeTOML(expected)) {
		return nil, fmt.Errorf("%s: no se pudieron agregar las entradas importadas sin cambiar su significado", manual.ConfigPath())
	}
	return out.Bytes(), nil
}

// tomlInsert es un texto que se inserta en el TOML manual en la posición at.
type tomlInsert struct {
	at   int
	text string
}

// tomlEntry es una clave (con puntos) y su valor ya escrito en TOML.
type tomlEntry struct {
	key   []string
	value string
}

func dottedKey(parts []string) string {
	quoted := make([]string, len(parts))
	for i, p := range parts {
		quoted[i] = tomlKey(p)
	}
	return strings.Join(quoted, ".")
}

// entryLines escribe una línea `clave = valor` por entrada, con prefix delante
// de cada clave.
func entryLines(entries []tomlEntry, prefix []string) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "%s = %s\n", dottedKey(append(slices.Clone(prefix), e.key...)), e.value)
	}
	return b.String()
}

// inlineEntries escribe entradas para insertar en una tabla en línea: antes
// de su primera entrada, cada una seguida de una coma; en una vacía, separadas
// por comas y sin coma final.
func inlineEntries(entries []tomlEntry, empty bool) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = dottedKey(e.key) + " = " + e.value
	}
	if empty {
		return " " + strings.Join(parts, ", ") + " "
	}
	return strings.Join(parts, ", ") + ", "
}

// tableEntries ordena las claves de una tabla de tarea renderizada.
func tableEntries(table map[string]any) []tomlEntry {
	entries := make([]tomlEntry, 0, len(table))
	for _, k := range slices.Sorted(maps.Keys(table)) {
		entries = append(entries, tomlEntry{key: []string{k}, value: inlineTOML(table[k])})
	}
	return entries
}

// inlineTOML escribe en una línea los valores que generan las entradas
// importadas: cadenas, listas de cadenas y tablas de ellas.
func inlineTOML(v any) string {
	switch val := v.(type) {
	case string:
		return config.QuoteTOMLString(val)
	case []string:
		return quoteTOMLList(val)
	case []any:
		parts := make([]string, len(val))
		for i, x := range val {
			parts[i] = inlineTOML(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		parts := make([]string, 0, len(val))
		for _, e := range tableEntries(val) {
			parts = append(parts, dottedKey(e.key)+" = "+e.value)
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return fmt.Sprintf("%q", fmt.Sprint(v))
}

// formatToolValue escribe la solicitud como la registra mise: cadena o lista.
func formatToolValue(t ImportedTool) string { return inlineTOML(t.tomlValue()) }

// Formas en que el TOML manual declara [tools] o [tasks].
const (
	formAbsent = iota
	formHeader
	formSubtables
	formDotted
	formInline
)

// tomlShape es cómo el manual declara una tabla de primer nivel y dónde se le
// pueden insertar entradas: después de la línea de su encabezado o antes de
// la llave que cierra su tabla en línea.
type tomlShape struct {
	form  int
	at    int
	empty bool
}

func manualTOMLShape(data []byte) (map[string]tomlShape, error) {
	shapes := map[string]tomlShape{}
	var p unstable.Parser
	p.Reset(data)
	inRoot := true
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			inRoot = false
			keys, last := keyParts(e.Key())
			if len(keys) == 0 || (keys[0] != "tools" && keys[0] != "tasks") {
				continue
			}
			if e.Kind == unstable.Table && len(keys) == 1 && last != nil {
				end := int(last.Raw.Offset + last.Raw.Length)
				at := len(data)
				if nl := bytes.IndexByte(data[end:], '\n'); nl >= 0 {
					at = end + nl + 1
				}
				shapes[keys[0]] = tomlShape{form: formHeader, at: at}
			} else if shapes[keys[0]].form == formAbsent {
				shapes[keys[0]] = tomlShape{form: formSubtables}
			}
		case unstable.KeyValue:
			if !inRoot {
				continue
			}
			keys, _ := keyParts(e.Key())
			if len(keys) == 0 || (keys[0] != "tools" && keys[0] != "tasks") {
				continue
			}
			if len(keys) > 1 {
				shapes[keys[0]] = tomlShape{form: formDotted}
				continue
			}
			value := e.Value()
			if value.Kind != unstable.InlineTable {
				continue
			}
			// Se inserta antes de la primera entrada (así una coma final o
			// comentarios de TOML 1.1 no importan) o, si está vacía, justo
			// después de la llave que la abre.
			shape := tomlShape{form: formInline, at: int(value.Raw.Offset) + 1, empty: true}
			if it := value.Children(); it.Next() {
				shape.at = int(it.Node().Raw.Offset)
				shape.empty = false
			}
			shapes[keys[0]] = shape
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	return shapes, nil
}

func keyParts(it unstable.Iterator) ([]string, *unstable.Node) {
	var parts []string
	var last *unstable.Node
	for it.Next() {
		n := it.Node()
		parts = append(parts, string(n.Data))
		last = n
	}
	return parts, last
}

// nanTOML reemplaza un NaN al comparar: reflect.DeepEqual considera distintos
// dos NaN.
type nanTOML struct{}

// normalizeTOML iguala las listas ([]string y []any) y los NaN para comparar
// lo decodificado con lo esperado.
func normalizeTOML(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, x := range val {
			out[k] = normalizeTOML(x)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, x := range val {
			out[i] = normalizeTOML(x)
		}
		return out
	case []string:
		out := make([]any, len(val))
		for i, x := range val {
			out[i] = x
		}
		return out
	case float64:
		if math.IsNaN(val) {
			return nanTOML{}
		}
	}
	return v
}

func subTable(doc map[string]any, key, file string) (map[string]any, error) {
	raw, ok := doc[key]
	if !ok {
		table := map[string]any{}
		doc[key] = table
		return table, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: [%s] no es una tabla y no se le pueden agregar las entradas importadas", file, key)
	}
	return table, nil
}

// SameToolRequests indica si dos capas piden lo mismo a `mise lock`: el TOML
// efectivo completo salvo [tasks]. Las solicitudes de [tools] pueden usar
// plantillas que leen [vars], [env] o ajustes, así que se compara todo lo que
// mise puede usar al resolver versiones; las tareas no cambian el lockfile.
func SameToolRequests(a, b MiseLayer) bool {
	return reflect.DeepEqual(normalizeTOML(lockInputs(a)), normalizeTOML(lockInputs(b)))
}

func lockInputs(l MiseLayer) map[string]any {
	doc := map[string]any{}
	if !l.Config().Exists() {
		return doc
	}
	if err := toml.Unmarshal(l.Config().content, &doc); err != nil {
		return map[string]any{"_invalido": string(l.Config().content)}
	}
	delete(doc, "tasks")
	return doc
}
