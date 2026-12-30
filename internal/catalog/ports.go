package catalog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/config"
)

// ProjectPortsFile es la receta de los puertos de un proyecto (ADR-0044).
const ProjectPortsFile = "ports.toml"

// ProjectPortsPath es la ruta de la receta de puertos de projectID en el
// catálogo.
func ProjectPortsPath(projectID ID) string {
	return "projects/" + projectID.String() + "/" + ProjectPortsFile
}

// OnAppear es qué hacer con un puerto que empieza a escuchar (ADR-0044).
type OnAppear string

const (
	OnAppearNotify  OnAppear = "notify"
	OnAppearSilent  OnAppear = "silent"
	OnAppearForward OnAppear = "forward"
	OnAppearOpen    OnAppear = "open"
	OnAppearIgnore  OnAppear = "ignore"
)

// OnAppearValues son los valores de on_appear, en el orden en que se ofrecen.
var OnAppearValues = []OnAppear{OnAppearNotify, OnAppearSilent, OnAppearForward, OnAppearOpen, OnAppearIgnore}

// ParseOnAppear convierte un valor de on_appear.
func ParseOnAppear(s string) (OnAppear, error) {
	if slices.Contains(OnAppearValues, OnAppear(s)) {
		return OnAppear(s), nil
	}
	return "", fmt.Errorf("valor %q inválido: usa notify, silent, forward, open o ignore", s)
}

// maxPortLabel es el largo máximo del nombre de un puerto, en caracteres.
const maxPortLabel = 40

// ParsePortLabel valida el nombre de un puerto: no vacío, hasta 40
// caracteres y sin caracteres de control.
func ParsePortLabel(s string) (string, error) {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxPortLabel {
		return "", fmt.Errorf("el nombre debe tener entre 1 y %d caracteres", maxPortLabel)
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", errors.New("el nombre no puede tener caracteres de control")
	}
	return s, nil
}

// ParsePortNumber convierte un puerto TCP, 1–65535.
func ParsePortNumber(s string) (uint16, error) {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || n == 0 || strings.HasPrefix(s, "0") || strings.HasPrefix(s, "+") {
		return 0, fmt.Errorf("puerto %q inválido: usa un número entre 1 y 65535", s)
	}
	return uint16(n), nil
}

// PortSettings es lo que un proyecto o un workspace declara de un puerto. Un
// campo vacío (cero) no se declara.
type PortSettings struct {
	Label    string
	Local    uint16
	OnAppear OnAppear
}

// Empty dice si no declara nada.
func (s PortSettings) Empty() bool { return s == PortSettings{} }

// rawPort es una tabla [ports.N] tal como está escrita.
type rawPort struct {
	Label    *string `toml:"label"`
	Local    *int64  `toml:"local"`
	OnAppear *string `toml:"on_appear"`
}

type rawPortsFile struct {
	Ports map[string]rawPort `toml:"ports"`
}

// parsePorts convierte las tablas [ports.N] de file.
func parsePorts(file string, raw map[string]rawPort) (map[uint16]PortSettings, []Problem) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make(map[uint16]PortSettings, len(raw))
	var problems []Problem
	for key, rp := range raw {
		field := "ports." + key
		port, err := ParsePortNumber(key)
		if err != nil {
			problems = append(problems, Problem{File: file, Field: field, Message: err.Error()})
			continue
		}
		var s PortSettings
		if rp.Label != nil {
			if s.Label, err = ParsePortLabel(*rp.Label); err != nil {
				problems = append(problems, Problem{File: file, Field: field + ".label", Message: err.Error()})
			}
		}
		if rp.Local != nil {
			if *rp.Local < 1 || *rp.Local > 65535 {
				problems = append(problems, Problem{File: file, Field: field + ".local", Message: fmt.Sprintf("puerto %d inválido: usa un número entre 1 y 65535", *rp.Local)})
			} else {
				s.Local = uint16(*rp.Local)
			}
		}
		if rp.OnAppear != nil {
			if s.OnAppear, err = ParseOnAppear(*rp.OnAppear); err != nil {
				problems = append(problems, Problem{File: file, Field: field + ".on_appear", Message: err.Error()})
			}
		}
		out[port] = s
	}
	return out, problems
}

// loadProjectPorts lee projects/<id>/ports.toml si existe.
func loadProjectPorts(root, relDir string) (map[uint16]PortSettings, []Problem) {
	rel := relDir + "/" + ProjectPortsFile
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: rel, Message: err.Error()}}
	}
	var raw rawPortsFile
	if probs := decodeStrictTOML(rel, data, &raw); len(probs) > 0 {
		return nil, probs
	}
	return parsePorts(rel, raw.Ports)
}

// Origen de un campo de la configuración efectiva de un puerto.
const (
	PortFromDefault   = ""
	PortFromProject   = "project"
	PortFromWorkspace = "workspace"
)

// EffectivePort es la configuración de un puerto en un workspace: cada campo
// del workspace si lo declara, y si no, del proyecto (ADR-0044).
type EffectivePort struct {
	Port         uint16
	Label        string
	LabelFrom    string
	Local        uint16
	LocalFrom    string
	OnAppear     OnAppear
	OnAppearFrom string
	// Workspace es lo que declara el workspace del puerto.
	Workspace PortSettings
	// Declared dice que el proyecto o el workspace definen el puerto, aunque
	// sea con una tabla vacía; InWorkspace, que lo define el workspace.
	Declared    bool
	InWorkspace bool
}

// EffectivePorts combina los puertos de p y de w, ordenados por puerto. Un
// puerto sin on_appear queda en notify.
func EffectivePorts(p Project, w Workspace) []EffectivePort {
	seen := map[uint16]bool{}
	for port := range p.ports {
		seen[port] = true
	}
	for port := range w.ports {
		seen[port] = true
	}
	ports := make([]uint16, 0, len(seen))
	for port := range seen {
		ports = append(ports, port)
	}
	slices.Sort(ports)
	out := make([]EffectivePort, 0, len(ports))
	for _, port := range ports {
		out = append(out, EffectivePortOf(p, w, port))
	}
	return out
}

// EffectivePortOf es la configuración efectiva de port, aunque nadie lo
// declare.
func EffectivePortOf(p Project, w Workspace, port uint16) EffectivePort {
	ps, inProject := p.ports[port]
	ws, inWorkspace := w.ports[port]
	e := EffectivePort{Port: port, OnAppear: OnAppearNotify, Workspace: ws,
		Declared: inProject || inWorkspace, InWorkspace: inWorkspace}
	switch {
	case ws.Label != "":
		e.Label, e.LabelFrom = ws.Label, PortFromWorkspace
	case ps.Label != "":
		e.Label, e.LabelFrom = ps.Label, PortFromProject
	}
	switch {
	case ws.Local != 0:
		e.Local, e.LocalFrom = ws.Local, PortFromWorkspace
	case ps.Local != 0:
		e.Local, e.LocalFrom = ps.Local, PortFromProject
	}
	switch {
	case ws.OnAppear != "":
		e.OnAppear, e.OnAppearFrom = ws.OnAppear, PortFromWorkspace
	case ps.OnAppear != "":
		e.OnAppear, e.OnAppearFrom = ps.OnAppear, PortFromProject
	}
	return e
}

// Ports devuelve lo que declara el proyecto de cada puerto (ports.toml).
func (p Project) Ports() map[uint16]PortSettings { return p.ports }

// Ports devuelve lo que declara el workspace de cada puerto.
func (w Workspace) Ports() map[uint16]PortSettings { return w.ports }

// EditWorkspacePortTOML pone *s como la tabla [ports.<port>] de un
// workspaces/<id>.toml válido, o la quita si s es nil, sin tocar el resto.
// Una tabla vacía define el puerto sin configurar nada. La tabla nueva va al final. Relee el resultado: si no declara lo
// pedido, o cambió otra cosa (por ejemplo, porque el puerto estaba escrito
// de otra forma), devuelve ErrEntityEditUnsupported.
func EditWorkspacePortTOML(existing []byte, port uint16, s *PortSettings) ([]byte, error) {
	var want rawWorkspace
	if err := toml.Unmarshal(existing, &want); err != nil {
		return nil, err
	}
	key := strconv.Itoa(int(port))
	delete(want.Ports, key)
	if s != nil {
		if want.Ports == nil {
			want.Ports = map[string]rawPort{}
		}
		want.Ports[key] = s.raw()
	}
	if len(want.Ports) == 0 {
		want.Ports = nil
	}

	lines := config.SplitLines(existing)
	if start, end := findTable(lines, "ports", key); start >= 0 {
		lines = deleteTable(lines, start, end)
	}
	if s != nil {
		table := []string{"[ports." + key + "]"}
		if s.Label != "" {
			table = append(table, "label = "+config.QuoteTOMLString(s.Label))
		}
		if s.Local != 0 {
			table = append(table, fmt.Sprintf("local = %d", s.Local))
		}
		if s.OnAppear != "" {
			table = append(table, "on_appear = "+config.QuoteTOMLString(string(s.OnAppear)))
		}
		lines = appendTable(lines, table)
	}
	out := []byte(strings.Join(lines, ""))
	var got rawWorkspace
	if err := toml.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got, want) {
		return nil, ErrEntityEditUnsupported
	}
	return out, nil
}

func (s PortSettings) raw() rawPort {
	var r rawPort
	if s.Label != "" {
		v := s.Label
		r.Label = &v
	}
	if s.Local != 0 {
		v := int64(s.Local)
		r.Local = &v
	}
	if s.OnAppear != "" {
		v := string(s.OnAppear)
		r.OnAppear = &v
	}
	return r
}

// isTableHeader dice si la línea abre una tabla ([x] o [[x]]).
func isTableHeader(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "[")
}

// findTable busca la tabla [table.<key>] y devuelve sus líneas, [start, end);
// start es -1 si no está. Los comentarios y las líneas en blanco justo antes
// de la tabla siguiente son de ella: quedan fuera.
func findTable(lines []string, table, key string) (start, end int) {
	start = slices.IndexFunc(lines, func(l string) bool { return isKeyHeader(l, table, key) })
	if start < 0 {
		return -1, -1
	}
	end = start + 1
	for end < len(lines) && !isTableHeader(lines[end]) {
		end++
	}
	if end < len(lines) {
		for end > start+1 {
			t := strings.TrimSpace(lines[end-1])
			if t != "" && !strings.HasPrefix(t, "#") {
				break
			}
			end--
		}
	}
	return start, end
}

// deleteTable quita las líneas de una tabla, sin la línea en blanco que la
// separaba.
func deleteTable(lines []string, start, end int) []string {
	for start > 0 && strings.TrimSpace(lines[start-1]) == "" {
		start--
	}
	return slices.Delete(lines, start, end)
}

// appendTable agrega table al final, separada por una línea en blanco y con
// el fin de línea del archivo.
func appendTable(lines, table []string) []string {
	if len(lines) == 0 {
		return withEOL(table, "\n")
	}
	eol := "\n"
	if last, end := cutEOL(lines[len(lines)-1]); end == "" {
		lines[len(lines)-1] = last + eol
	} else {
		eol = end
	}
	return append(append(lines, eol), withEOL(table, eol)...)
}

func withEOL(lines []string, eol string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l + eol
	}
	return out
}

// isKeyHeader dice si la línea es exactamente [table.<key>], con o sin
// espacios y comillas en la clave.
func isKeyHeader(line, table, key string) bool {
	body := strings.TrimSpace(stripComment(line))
	inner, ok := strings.CutPrefix(body, "[")
	if !ok || strings.HasPrefix(inner, "[") {
		return false
	}
	inner, ok = strings.CutSuffix(inner, "]")
	if !ok {
		return false
	}
	parts := strings.Split(inner, ".")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) != table {
		return false
	}
	k := strings.TrimSpace(parts[1])
	return k == key || k == `"`+key+`"` || k == "'"+key+"'"
}
