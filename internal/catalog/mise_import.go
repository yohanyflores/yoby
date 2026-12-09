package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/misetools"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Registro de la importación de mise de un proyecto (ADR-0019).
const (
	MiseImportFile = "mise-imports.toml"
	// MiseImportFormat es la versión del formato del registro que entiende yoby.
	MiseImportFormat = 1
	// MiseSourceFile es el archivo del repositorio principal que se importa.
	MiseSourceFile = "mise.toml"
)

// ImportedTool es una herramienta aprobada: una clave simple del registro de
// mise y sus solicitudes de versión, en el orden declarado.
type ImportedTool struct {
	key      string
	versions []string
}

// Key devuelve la clave tal como se declaró.
func (t ImportedTool) Key() string { return t.key }

// Name devuelve el nombre normalizado de la herramienta.
func (t ImportedTool) Name() string { return misetools.Name(t.key) }

// Versions devuelve las solicitudes de versión.
func (t ImportedTool) Versions() []string { return slices.Clone(t.versions) }

// Equal indica si dos herramientas tienen la misma clave y solicitudes.
func (t ImportedTool) Equal(o ImportedTool) bool {
	return t.key == o.key && slices.Equal(t.versions, o.versions)
}

// tomlValue devuelve la solicitud como la escribe mise: una cadena si hay una
// sola versión y una lista si hay varias.
func (t ImportedTool) tomlValue() any {
	if len(t.versions) == 1 {
		return t.versions[0]
	}
	out := make([]any, len(t.versions))
	for i, v := range t.versions {
		out[i] = v
	}
	return out
}

// ImportedTask es una tarea aprobada: comandos para `sh` o un script del
// repositorio, con su directorio relativo, descripción y dependencias.
type ImportedTask struct {
	name        string
	run         []string
	file        string
	fileSHA256  string
	dir         string
	description string
	depends     []string
}

// Name devuelve el nombre de la tarea.
func (t ImportedTask) Name() string { return t.name }

// Run devuelve los comandos de una tarea inline (vacío si es de archivo).
func (t ImportedTask) Run() []string { return slices.Clone(t.run) }

// File devuelve la ruta del script relativa al repositorio (vacía si es inline).
func (t ImportedTask) File() string { return t.file }

// FileSHA256 devuelve la huella aprobada del script (vacía si es inline).
func (t ImportedTask) FileSHA256() string { return t.fileSHA256 }

// Dir devuelve el directorio de trabajo relativo al repositorio; vacío es su raíz.
func (t ImportedTask) Dir() string { return t.dir }

// Description devuelve la descripción de la tarea.
func (t ImportedTask) Description() string { return t.description }

// Depends devuelve las dependencias declaradas, por nombre.
func (t ImportedTask) Depends() []string { return slices.Clone(t.depends) }

// IsFile indica si la tarea ejecuta un script del repositorio.
func (t ImportedTask) IsFile() bool { return t.file != "" }

// WithFileSHA256 devuelve la tarea con la huella observada de su script.
func (t ImportedTask) WithFileSHA256(sum string) ImportedTask {
	t.fileSHA256 = sum
	return t
}

// Equal indica si dos tareas son semánticamente iguales.
func (t ImportedTask) Equal(o ImportedTask) bool {
	return t.name == o.name && slices.Equal(t.run, o.run) && t.file == o.file &&
		t.fileSHA256 == o.fileSHA256 && t.dir == o.dir && t.description == o.description &&
		slices.Equal(t.depends, o.depends)
}

// MiseImportSource es la procedencia de una importación: el repositorio
// principal (nombre y huella de su URL) y el archivo leído.
type MiseImportSource struct {
	repository string
	urlSHA256  string
	file       string
}

// NewMiseImportSource arma la procedencia de una importación desde el
// repositorio principal del proyecto.
func NewMiseImportSource(repo Repository) MiseImportSource {
	return MiseImportSource{repository: repo.Name(), urlSHA256: URLFingerprint(repo.URL()), file: MiseSourceFile}
}

// Repository devuelve el nombre del repositorio de origen.
func (s MiseImportSource) Repository() string { return s.repository }

// URLSHA256 devuelve la huella de la URL del repositorio de origen.
func (s MiseImportSource) URLSHA256() string { return s.urlSHA256 }

// File devuelve la ruta del archivo fuente, relativa al repositorio.
func (s MiseImportSource) File() string { return s.file }

// Matches indica si el repositorio principal actual del proyecto sigue siendo
// el origen registrado: mismo nombre y misma URL.
func (s MiseImportSource) Matches(repo Repository) bool {
	return s.repository == repo.Name() && s.urlSHA256 == URLFingerprint(repo.URL())
}

// URLFingerprint devuelve la huella SHA-256, en hexadecimal, de una URL.
func URLFingerprint(url string) string { return SHA256Hex([]byte(url)) }

// SHA256Hex devuelve la huella SHA-256 de data en hexadecimal.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// MiseImport es la importación aprobada de un proyecto. Su valor cero
// representa un proyecto sin registro.
type MiseImport struct {
	exists bool
	path   string
	source MiseImportSource
	tools  []ImportedTool
	tasks  []ImportedTask
}

// NewMiseImport arma una importación con la procedencia y las entradas
// elegidas. Valida lo mismo que la carga del catálogo, salvo que puede estar
// vacía (para describir un retiro).
func NewMiseImport(projectID ID, source MiseImportSource, tools []ImportedTool, tasks []ImportedTask) (MiseImport, error) {
	imp := MiseImport{
		exists: len(tools)+len(tasks) > 0,
		path:   miseImportPath(projectID),
		source: source,
		tools:  slices.Clone(tools),
		tasks:  slices.Clone(tasks),
	}
	slices.SortFunc(imp.tools, func(a, b ImportedTool) int { return strings.Compare(a.key, b.key) })
	slices.SortFunc(imp.tasks, func(a, b ImportedTask) int { return strings.Compare(a.name, b.name) })
	if !imp.exists {
		return imp, nil
	}
	if probs := validateMiseImport(imp); len(probs) > 0 {
		return MiseImport{}, &ValidationError{Problems: probs}
	}
	return imp, nil
}

func miseImportPath(projectID ID) string {
	return "projects/" + projectID.String() + "/" + MiseImportFile
}

// Exists indica si el proyecto tiene una importación aprobada.
func (m MiseImport) Exists() bool { return m.exists }

// Path devuelve la ruta del registro relativa al catálogo, exista o no.
func (m MiseImport) Path() string { return m.path }

// Source devuelve la procedencia registrada.
func (m MiseImport) Source() MiseImportSource { return m.source }

// Tools devuelve las herramientas aprobadas, ordenadas por clave.
func (m MiseImport) Tools() []ImportedTool { return slices.Clone(m.tools) }

// Tasks devuelve las tareas aprobadas, ordenadas por nombre.
func (m MiseImport) Tasks() []ImportedTask { return slices.Clone(m.tasks) }

// Task busca una tarea aprobada por nombre.
func (m MiseImport) Task(name string) (ImportedTask, bool) {
	for _, t := range m.tasks {
		if t.name == name {
			return t, true
		}
	}
	return ImportedTask{}, false
}

// Tool busca una herramienta aprobada por clave.
func (m MiseImport) Tool(key string) (ImportedTool, bool) {
	for _, t := range m.tools {
		if t.key == key {
			return t, true
		}
	}
	return ImportedTool{}, false
}

// Equal indica si dos importaciones registran la misma procedencia y entradas.
func (m MiseImport) Equal(o MiseImport) bool {
	return m.exists == o.exists && m.source == o.source &&
		slices.EqualFunc(m.tools, o.tools, ImportedTool.Equal) &&
		slices.EqualFunc(m.tasks, o.tasks, ImportedTask.Equal)
}

// Format devuelve el contenido TOML del registro, determinista.
func (m MiseImport) Format() string {
	var b strings.Builder
	b.WriteString("# Generado por yoby con `yoby project import-mise` (ADR-0019). No lo edites a mano.\n")
	fmt.Fprintf(&b, "format = %d\n", MiseImportFormat)
	b.WriteString("\n[source]\n")
	fmt.Fprintf(&b, "repository = %s\n", config.QuoteTOMLString(m.source.repository))
	fmt.Fprintf(&b, "url_sha256 = %s\n", config.QuoteTOMLString(m.source.urlSHA256))
	fmt.Fprintf(&b, "file = %s\n", config.QuoteTOMLString(m.source.file))
	if len(m.tools) > 0 {
		b.WriteString("\n[tools]\n")
		for _, t := range m.tools {
			fmt.Fprintf(&b, "%s = %s\n", tomlKey(t.key), quoteTOMLList(t.versions))
		}
	}
	for _, t := range m.tasks {
		fmt.Fprintf(&b, "\n[tasks.%s]\n", tomlKey(t.name))
		if t.description != "" {
			fmt.Fprintf(&b, "description = %s\n", config.QuoteTOMLString(t.description))
		}
		if len(t.run) > 0 {
			fmt.Fprintf(&b, "run = %s\n", quoteTOMLList(t.run))
		}
		if t.file != "" {
			fmt.Fprintf(&b, "file = %s\n", config.QuoteTOMLString(t.file))
			fmt.Fprintf(&b, "file_sha256 = %s\n", config.QuoteTOMLString(t.fileSHA256))
		}
		if t.dir != "" {
			fmt.Fprintf(&b, "dir = %s\n", config.QuoteTOMLString(t.dir))
		}
		if len(t.depends) > 0 {
			fmt.Fprintf(&b, "depends = %s\n", quoteTOMLList(t.depends))
		}
	}
	return b.String()
}

func quoteTOMLList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = config.QuoteTOMLString(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// tomlKey escribe una clave TOML: desnuda si se puede, si no entre comillas.
func tomlKey(k string) string {
	if k == "" {
		return `""`
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return config.QuoteTOMLString(k)
		}
	}
	return k
}

// --- Gramática del subconjunto importable (compartida por el origen y el registro).

// hasTemplate indica si s usa la sintaxis de plantillas de mise.
func hasTemplate(s string) bool {
	return strings.Contains(s, "{{") || strings.Contains(s, "{%") || strings.Contains(s, "{#")
}

// IsTaskName indica si name es un nombre literal de tarea: letras ASCII,
// números, guion bajo, guion, punto o dos puntos, empezando por letra, número
// o guion bajo.
func IsTaskName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_':
		case (c == '-' || c == '.' || c == ':') && i > 0:
		default:
			return false
		}
	}
	return true
}

// cleanRepoPath valida una ruta relativa al repositorio y la devuelve limpia,
// con barras. allowRoot acepta la raíz ("" o "."), que se devuelve vacía.
func cleanRepoPath(raw string, allowRoot bool) (string, error) {
	if config.HasControlChars(raw) {
		return "", errors.New("la ruta tiene caracteres de control")
	}
	if hasTemplate(raw) {
		return "", errors.New("la ruta usa una plantilla de mise")
	}
	if strings.Contains(raw, `\`) {
		return "", errors.New("la ruta tiene barras invertidas")
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~") {
		return "", errors.New("la ruta debe ser relativa al repositorio")
	}
	// Un componente `..` se rechaza antes de normalizar: path.Clean borraría
	// el componente anterior (`ausente/../x` → `x`) sin que nadie compruebe
	// que existe ni qué es.
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", errors.New("la ruta escapa del repositorio o tiene componentes `..`")
		}
	}
	clean := path.Clean(raw)
	if raw == "" || clean == "." {
		if allowRoot {
			return "", nil
		}
		return "", errors.New("la ruta no puede ser la raíz del repositorio")
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("la ruta escapa del repositorio")
	}
	return clean, nil
}

// toolVersions interpreta una solicitud de [tools]: una cadena o una lista de
// cadenas, cada una con la gramática de misetools.IsImportableRequest.
func toolVersions(v any) ([]string, error) {
	var versions []string
	switch val := v.(type) {
	case string:
		versions = []string{val}
	case []any:
		if len(val) == 0 {
			return nil, errors.New("la lista de versiones está vacía")
		}
		for _, item := range val {
			s, ok := item.(string)
			if !ok {
				return nil, errors.New("la lista de versiones solo admite cadenas")
			}
			versions = append(versions, s)
		}
	case []string:
		if len(val) == 0 {
			return nil, errors.New("la lista de versiones está vacía")
		}
		versions = slices.Clone(val)
	default:
		return nil, errors.New("la solicitud debe ser una cadena o una lista de cadenas literales (sin opciones)")
	}
	for _, s := range versions {
		if !misetools.IsImportableRequest(s) {
			return nil, fmt.Errorf("la solicitud %q no es una versión numérica, `latest` ni `lts`", s)
		}
	}
	return versions, nil
}

// NewImportedTool valida una herramienta del subconjunto importable.
func NewImportedTool(key string, value any) (ImportedTool, error) {
	if !misetools.IsSimpleKey(key) {
		return ImportedTool{}, fmt.Errorf("la clave %q no es una clave simple del registro de mise (sin backend ni opciones)", key)
	}
	versions, err := toolVersions(value)
	if err != nil {
		return ImportedTool{}, err
	}
	return ImportedTool{key: key, versions: versions}, nil
}

// importableTaskFields son los campos de una tarea que admite la importación.
var importableTaskFields = []string{"run", "file", "dir", "description", "depends"}

// stringList interpreta una cadena o una lista de cadenas.
func stringList(v any, what string) ([]string, error) {
	switch val := v.(type) {
	case string:
		return []string{val}, nil
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%s solo admite cadenas literales", what)
			}
			out = append(out, s)
		}
		return out, nil
	case []string:
		return slices.Clone(val), nil
	}
	return nil, fmt.Errorf("%s debe ser una cadena o una lista de cadenas", what)
}

// NewImportedTaskFromSource interpreta una tarea de [tasks] del mise.toml de
// un repositorio: la forma abreviada (cadena o lista) o una tabla con los
// campos importables. La huella de un script se agrega después con
// WithFileSHA256.
func NewImportedTaskFromSource(name string, value any) (ImportedTask, error) {
	if !IsTaskName(name) {
		return ImportedTask{}, fmt.Errorf("el nombre de tarea %q no es literal", name)
	}
	var fields map[string]any
	switch val := value.(type) {
	case string, []any, []string:
		fields = map[string]any{"run": val}
	case map[string]any:
		fields = val
	default:
		return ImportedTask{}, errors.New("la tarea debe ser un comando, una lista de comandos o una tabla")
	}
	var unknown []string
	for k := range fields {
		if !slices.Contains(importableTaskFields, k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return ImportedTask{}, fmt.Errorf("usa campos fuera del subconjunto importable: %s", strings.Join(unknown, ", "))
	}
	t := ImportedTask{name: name}
	if raw, ok := fields["run"]; ok {
		run, err := stringList(raw, "run")
		if err != nil {
			return ImportedTask{}, err
		}
		t.run = run
	}
	if raw, ok := fields["file"]; ok {
		s, ok := raw.(string)
		if !ok {
			return ImportedTask{}, errors.New("file debe ser una cadena")
		}
		t.file = s
	}
	if raw, ok := fields["dir"]; ok {
		s, ok := raw.(string)
		if !ok {
			return ImportedTask{}, errors.New("dir debe ser una cadena")
		}
		t.dir = s
	}
	if raw, ok := fields["description"]; ok {
		s, ok := raw.(string)
		if !ok {
			return ImportedTask{}, errors.New("description debe ser una cadena")
		}
		t.description = s
	}
	if raw, ok := fields["depends"]; ok {
		deps, err := stringList(raw, "depends")
		if err != nil {
			return ImportedTask{}, err
		}
		t.depends = deps
	}
	_, hasRun := fields["run"]
	_, hasFile := fields["file"]
	if hasRun && hasFile {
		return ImportedTask{}, errors.New("combina run y file")
	}
	if hasFile && t.file == "" {
		return ImportedTask{}, errors.New("file no puede estar vacío")
	}
	if err := t.validateShape(false); err != nil {
		return ImportedTask{}, err
	}
	return t, nil
}

// validateShape valida una tarea ya interpretada. withSHA exige la huella de
// un script (en el registro).
func (t *ImportedTask) validateShape(withSHA bool) error {
	if len(t.run) > 0 && t.file != "" {
		return errors.New("combina run y file")
	}
	if len(t.run) == 0 && t.file == "" {
		return errors.New("no declara run ni file")
	}
	for _, cmd := range t.run {
		if strings.TrimSpace(cmd) == "" {
			return errors.New("run tiene un comando vacío")
		}
		if hasTemplate(cmd) {
			return errors.New("run usa una plantilla de mise")
		}
		if strings.HasPrefix(strings.TrimSpace(cmd), "#!") {
			return errors.New("run declara un intérprete propio (shebang)")
		}
	}
	if t.file != "" {
		clean, err := cleanRepoPath(t.file, false)
		if err != nil {
			return fmt.Errorf("file: %w", err)
		}
		t.file = clean
		if withSHA && !isSHA256Hex(t.fileSHA256) {
			return errors.New("file_sha256 debe ser una huella SHA-256 en hexadecimal")
		}
	} else if t.fileSHA256 != "" {
		return errors.New("file_sha256 solo corresponde a una tarea con file")
	}
	dir, err := cleanRepoPath(t.dir, true)
	if err != nil {
		return fmt.Errorf("dir: %w", err)
	}
	t.dir = dir
	if hasTemplate(t.description) {
		return errors.New("description usa una plantilla de mise")
	}
	seen := map[string]bool{}
	for _, d := range t.depends {
		if !IsTaskName(d) {
			return fmt.Errorf("la dependencia %q no es un nombre literal de tarea", d)
		}
		if seen[d] {
			return fmt.Errorf("la dependencia %q está repetida", d)
		}
		if d == t.name {
			return errors.New("depende de sí misma")
		}
		seen[d] = true
	}
	return nil
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// TaskCycle devuelve, si las tareas tienen un ciclo de dependencias entre
// ellas, los nombres que lo forman (ordenados); vacío si no hay ciclo. Las
// dependencias hacia tareas que no están en tasks no cuentan.
func TaskCycle(tasks []ImportedTask) []string {
	byName := make(map[string]ImportedTask, len(tasks))
	for _, t := range tasks {
		byName[t.name] = t
	}
	const (
		unvisited = iota
		visiting
		done
	)
	state := map[string]int{}
	var stack []string
	var cycle []string
	var visit func(string) bool
	visit = func(n string) bool {
		state[n] = visiting
		stack = append(stack, n)
		for _, d := range byName[n].depends {
			if _, ok := byName[d]; !ok {
				continue
			}
			switch state[d] {
			case visiting:
				i := slices.Index(stack, d)
				cycle = slices.Clone(stack[i:])
				return true
			case unvisited:
				if visit(d) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = done
		return false
	}
	for _, n := range slices.Sorted(maps.Keys(byName)) {
		if state[n] == unvisited && visit(n) {
			slices.Sort(cycle)
			return cycle
		}
	}
	return nil
}

// --- Carga del registro.

type rawMiseImportFormat struct {
	Format *int `toml:"format"`
}

type rawMiseImport struct {
	Format int                      `toml:"format"`
	Source *rawMiseImportSource     `toml:"source"`
	Tools  map[string]any           `toml:"tools"`
	Tasks  map[string]rawImportTask `toml:"tasks"`
}

type rawMiseImportSource struct {
	Repository string `toml:"repository"`
	URLSHA256  string `toml:"url_sha256"`
	File       string `toml:"file"`
}

type rawImportTask struct {
	Description string   `toml:"description"`
	Run         []string `toml:"run"`
	File        *string  `toml:"file"`
	FileSHA256  string   `toml:"file_sha256"`
	Dir         string   `toml:"dir"`
	Depends     []string `toml:"depends"`
}

// loadMiseImport lee projects/<id>/mise-imports.toml si existe. relDir es la
// carpeta del proyecto relativa al catálogo.
func loadMiseImport(root, relDir string) (MiseImport, []Problem) {
	rel := relDir + "/" + MiseImportFile
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return MiseImport{path: rel}, nil
		}
		return MiseImport{path: rel}, []Problem{{File: rel, Message: err.Error()}}
	}
	imp, probs := parseMiseImport(rel, data)
	if len(probs) > 0 {
		return MiseImport{path: rel}, probs
	}
	return imp, nil
}

// parseMiseImport valida el contenido de un registro (spec catalogo,
// "Validación de la importación de mise").
func parseMiseImport(rel string, data []byte) (MiseImport, []Problem) {
	problem := func(field, msg string) []Problem {
		return []Problem{{File: rel, Field: field, Message: msg}}
	}
	var meta rawMiseImportFormat
	if err := toml.Unmarshal(data, &meta); err != nil {
		return MiseImport{}, decodeStrictTOML(rel, data, &rawMiseImport{})
	}
	if meta.Format == nil {
		return MiseImport{}, problem("format", "falta el campo obligatorio format")
	}
	if *meta.Format != MiseImportFormat {
		return MiseImport{}, problem("format", fmt.Sprintf(
			"versión de formato %d no soportada (versiones soportadas: %s)", *meta.Format, strconv.Itoa(MiseImportFormat)))
	}
	var raw rawMiseImport
	if probs := decodeStrictTOML(rel, data, &raw); len(probs) > 0 {
		return MiseImport{}, probs
	}
	if raw.Source == nil {
		return MiseImport{}, problem("source", "falta la procedencia [source]")
	}
	imp := MiseImport{
		exists: true,
		path:   rel,
		source: MiseImportSource{
			repository: raw.Source.Repository,
			urlSHA256:  raw.Source.URLSHA256,
			file:       raw.Source.File,
		},
	}
	var problems []Problem
	for _, key := range slices.Sorted(maps.Keys(raw.Tools)) {
		tool, err := NewImportedTool(key, raw.Tools[key])
		if err != nil {
			problems = append(problems, Problem{File: rel, Field: "tools." + key, Message: err.Error()})
			continue
		}
		imp.tools = append(imp.tools, tool)
	}
	for _, name := range slices.Sorted(maps.Keys(raw.Tasks)) {
		rt := raw.Tasks[name]
		if !IsTaskName(name) {
			problems = append(problems, Problem{File: rel, Field: "tasks." + name, Message: fmt.Sprintf("el nombre de tarea %q no es literal", name)})
			continue
		}
		if rt.Run != nil && len(rt.Run) == 0 {
			problems = append(problems, Problem{File: rel, Field: "tasks." + name, Message: "run no puede ser una lista vacía"})
			continue
		}
		file := ""
		if rt.File != nil {
			if rt.Run != nil {
				problems = append(problems, Problem{File: rel, Field: "tasks." + name, Message: "combina run y file"})
				continue
			}
			if *rt.File == "" {
				problems = append(problems, Problem{File: rel, Field: "tasks." + name, Message: "file no puede estar vacío"})
				continue
			}
			file = *rt.File
		}
		task := ImportedTask{
			name:        name,
			run:         rt.Run,
			file:        file,
			fileSHA256:  rt.FileSHA256,
			dir:         rt.Dir,
			description: rt.Description,
			depends:     rt.Depends,
		}
		if err := task.validateShape(true); err != nil {
			problems = append(problems, Problem{File: rel, Field: "tasks." + name, Message: err.Error()})
			continue
		}
		if task.file != file || task.dir != rt.Dir {
			problems = append(problems, Problem{File: rel, Field: "tasks." + name, Message: "las rutas de file y dir deben estar normalizadas"})
			continue
		}
		imp.tasks = append(imp.tasks, task)
	}
	if len(problems) > 0 {
		return MiseImport{}, problems
	}
	if probs := validateMiseImport(imp); len(probs) > 0 {
		return MiseImport{}, probs
	}
	return imp, nil
}

// validateMiseImport comprueba lo que relaciona las entradas entre sí y la
// procedencia: registro no vacío, sin duplicados ni ciclos.
func validateMiseImport(imp MiseImport) []Problem {
	rel := imp.path
	var problems []Problem
	src := imp.source
	if !IsValidRepoName(src.repository) {
		problems = append(problems, Problem{File: rel, Field: "source.repository", Message: fmt.Sprintf("nombre de repositorio inválido %q", src.repository)})
	}
	if !isSHA256Hex(src.urlSHA256) {
		problems = append(problems, Problem{File: rel, Field: "source.url_sha256", Message: "debe ser una huella SHA-256 en hexadecimal"})
	}
	if clean, err := cleanRepoPath(src.file, false); err != nil {
		problems = append(problems, Problem{File: rel, Field: "source.file", Message: err.Error()})
	} else if clean != src.file {
		problems = append(problems, Problem{File: rel, Field: "source.file", Message: "la ruta debe estar normalizada"})
	}
	if len(imp.tools)+len(imp.tasks) == 0 {
		problems = append(problems, Problem{File: rel, Message: "el registro no tiene herramientas ni tareas; para retirarlo usa `yoby project import-mise <proyecto> --clear --yes`"})
	}
	byName := map[string]string{}
	for _, t := range imp.tools {
		n := t.Name()
		if prev, ok := byName[n]; ok {
			problems = append(problems, Problem{File: rel, Field: "tools." + t.key, Message: fmt.Sprintf("la herramienta repite el nombre de %q", prev)})
			continue
		}
		byName[n] = t.key
	}
	if cycle := TaskCycle(imp.tasks); len(cycle) > 0 {
		problems = append(problems, Problem{File: rel, Field: "tasks", Message: "ciclo de dependencias entre " + strings.Join(cycle, ", ")})
	}
	return problems
}

// --- Escritura del registro.

// PlanMiseImportStore arma el plan que deja next como registro del proyecto
// (o lo borra si next no existe) y lo registra en un commit local que solo lo
// incluye a él. Con el mismo contenido devuelve un plan vacío y false.
func PlanMiseImportStore(catalogDir string, prev, next MiseImport, message string) (plan.Plan, bool, error) {
	if strings.TrimSpace(catalogDir) == "" {
		return plan.Plan{}, false, errors.New("el directorio del catálogo no puede estar vacío")
	}
	rel, err := normalizeCatalogRelPath(prev.path)
	if err != nil {
		return plan.Plan{}, false, err
	}
	if next.exists && next.path != prev.path {
		return plan.Plan{}, false, errors.New("el registro nuevo no corresponde al mismo proyecto")
	}
	full := filepath.Join(catalogDir, filepath.FromSlash(rel))
	var p plan.Plan
	if !next.exists {
		if !prev.exists {
			return p, false, nil
		}
		p.Add(
			plan.RemoveStep{Path: full},
			plan.GitCommitStep{Dir: catalogDir, Files: []string{rel}, Message: message},
		)
		return p, true, nil
	}
	content := []byte(next.Format())
	if prev.exists && prev.Format() == next.Format() {
		return p, false, nil
	}
	p.Add(
		plan.WriteBytesStep{Path: full, Data: content, Perm: 0o644},
		plan.GitCommitStep{Dir: catalogDir, Files: []string{rel}, Message: message},
	)
	return p, true, nil
}
