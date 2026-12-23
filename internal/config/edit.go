package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// QuoteTOMLString serializa s como una cadena básica válida de TOML v1.0,
// sin emitir escapes incompatibles con TOML como \a, \v o \xNN.
func QuoteTOMLString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// ErrLocalEditUnsupported indica que local.toml declara lo que hay que editar
// de una forma que yoby no sabe editar (una tabla en línea, claves con puntos,
// una lista en varias líneas): hay que editarlo a mano.
var ErrLocalEditUnsupported = errors.New("local.toml lo declara de una forma que yoby no sabe editar")

// FormatSetThisTarget inserta `this_target = "<targetID>"` al principio de local.toml
// conservando sin cambios el resto del archivo (comentarios, tablas y orden).
// Re-parsea el resultado antes de devolverlo.
func FormatSetThisTarget(existing []byte, targetID string) ([]byte, error) {
	return FormatDeclareThisTarget(existing, targetID, nil)
}

// FormatDeclareThisTarget es FormatSetThisTarget, salvo que un this_target que
// orphan da por huérfano (ADR-0040) se reemplaza en su línea en vez de ser un
// conflicto. orphan nil no da ninguno por huérfano.
func FormatDeclareThisTarget(existing []byte, targetID string, orphan func(string) bool) ([]byte, error) {
	if targetID == "" {
		return nil, fmt.Errorf("this_target no puede estar vacío")
	}
	if len(existing) > 0 {
		cfg, err := ParseLocal("local.toml", existing)
		if err != nil {
			return nil, err
		}
		if cfg.ThisTarget != "" {
			if cfg.ThisTarget == targetID {
				return bytes.Clone(existing), nil
			}
			if orphan == nil || !orphan(cfg.ThisTarget) {
				return nil, fmt.Errorf("local.toml ya declara esta máquina como %q", cfg.ThisTarget)
			}
			return replaceThisTarget(existing, targetID)
		}
	}

	line := fmt.Sprintf("this_target = %s\n", QuoteTOMLString(targetID))
	var out []byte
	switch {
	case len(existing) == 0:
		out = []byte(line)
	case existing[0] == '\n':
		out = append([]byte(line), existing...)
	default:
		out = append([]byte(line+"\n"), existing...)
	}

	if _, err := ParseLocal("local.toml", out); err != nil {
		return nil, fmt.Errorf("el resultado de editar local.toml no es válido: %w", err)
	}
	return out, nil
}

// replaceThisTarget cambia el valor de la línea `this_target = …` de la raíz,
// conservando su comentario.
func replaceThisTarget(existing []byte, targetID string) ([]byte, error) {
	lines := splitLines(existing)
	i := rootKeyLine(lines, "this_target")
	if i < 0 {
		return nil, ErrLocalEditUnsupported
	}
	assignment := "this_target = " + QuoteTOMLString(targetID)
	if c := trailingComment(lines[i]); c != "" {
		assignment += " " + c
	}
	lines[i] = assignment + lineEnd(lines[i])
	out := []byte(strings.Join(lines, ""))
	cfg, err := ParseLocal("local.toml", out)
	if err != nil || cfg.ThisTarget != targetID {
		return nil, ErrLocalEditUnsupported
	}
	return out, nil
}

// FormatRemoveThisTarget quita la línea `this_target = …` de la raíz de
// local.toml, sin tocar el resto. Sin this_target, devuelve el archivo igual.
func FormatRemoveThisTarget(existing []byte) ([]byte, error) {
	if len(existing) == 0 {
		return bytes.Clone(existing), nil
	}
	cfg, err := ParseLocal("local.toml", existing)
	if err != nil {
		return nil, err
	}
	if cfg.ThisTarget == "" {
		return bytes.Clone(existing), nil
	}
	lines := splitLines(existing)
	i := rootKeyLine(lines, "this_target")
	if i < 0 {
		return nil, ErrLocalEditUnsupported
	}
	out := []byte(strings.Join(append(lines[:i:i], lines[i+1:]...), ""))
	cfg, err = ParseLocal("local.toml", out)
	if err != nil || cfg.ThisTarget != "" {
		return nil, ErrLocalEditUnsupported
	}
	return out, nil
}

// FormatAddIdentityKeys agrega una tabla `[identities.<identityID>]` con `keys` al final
// de local.toml conservando sin cambios el resto del archivo (comentarios y orden),
// insertando salto de línea si el archivo no termina en uno.
// Re-parsea el resultado antes de devolverlo.
func FormatAddIdentityKeys(existing []byte, identityID string, keys []string) ([]byte, error) {
	if identityID == "" {
		return nil, fmt.Errorf("el identificador de identidad no puede estar vacío")
	}
	for _, k := range keys {
		if err := ValidateAbsOrHome(k); err != nil {
			return nil, err
		}
	}

	if len(existing) > 0 {
		cfg, err := ParseLocal("local.toml", existing)
		if err != nil {
			return nil, err
		}
		if _, exists := cfg.Identities[identityID]; exists {
			return nil, fmt.Errorf("local.toml ya declara configuración para la identidad %q", identityID)
		}
	}

	quotedKeys := make([]string, len(keys))
	for i, k := range keys {
		quotedKeys[i] = QuoteTOMLString(k)
	}
	section := fmt.Sprintf("[identities.%s]\nkeys = [%s]\n", formatTOMLKey(identityID), strings.Join(quotedKeys, ", "))

	var buf bytes.Buffer
	if len(existing) > 0 {
		buf.Write(existing)
		switch {
		case !bytes.HasSuffix(existing, []byte("\n")):
			buf.WriteString("\n\n")
		case !bytes.HasSuffix(existing, []byte("\n\n")):
			buf.WriteString("\n")
		}
	}
	buf.WriteString(section)
	out := buf.Bytes()

	if _, err := ParseLocal("local.toml", out); err != nil {
		return nil, fmt.Errorf("el resultado de editar local.toml no es válido: %w", err)
	}
	return out, nil
}

func formatTOMLKey(k string) string {
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return QuoteTOMLString(k)
		}
	}
	return k
}

// WorkspaceSetting es un campo de `[interaction.workspaces.<ws>]`.
type WorkspaceSetting string

const (
	SettingOpenIn    WorkspaceSetting = "open_in"
	SettingDownloads WorkspaceSetting = "downloads"
)

// SettingChange es un cambio de un ajuste de un workspace, válido por
// construcción: un valor vacío hereda.
type SettingChange struct {
	field WorkspaceSetting
	value string
}

// SetOpenIn cambia el lugar de `yoby view`; "" hereda.
func SetOpenIn(v OpenIn) SettingChange { return SettingChange{SettingOpenIn, string(v)} }

// ParseDownloadsChange convierte la carpeta de descargas de un workspace:
// absoluta o con `~/`; "" hereda.
func ParseDownloadsChange(dir string) (SettingChange, error) {
	if dir != "" {
		if err := ValidateAbsOrHome(dir); err != nil {
			return SettingChange{}, err
		}
	}
	return SettingChange{SettingDownloads, dir}, nil
}

// FormatSetWorkspaceSetting aplica change a `[interaction.workspaces.<ws>]`
// en local.toml: agrega, cambia o, si hereda, quita el campo, sin tocar el
// resto del archivo (comentarios, tablas y orden). Si la tabla falta, la
// agrega al final. Re-parsea el resultado y comprueba que declare lo pedido:
// una forma que no sabe editar (una tabla en línea, claves con puntos) es un
// error.
func FormatSetWorkspaceSetting(existing []byte, ws string, change SettingChange) ([]byte, error) {
	if ws == "" {
		return nil, fmt.Errorf("el workspace no puede estar vacío")
	}
	field, value := change.field, change.value
	if field != SettingOpenIn && field != SettingDownloads {
		return nil, fmt.Errorf("cambio sin campo")
	}
	if len(existing) > 0 {
		if _, err := ParseLocal("local.toml", existing); err != nil {
			return nil, err
		}
	}

	lines := strings.SplitAfter(string(existing), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	header := -1
	for i, l := range lines {
		if name, ok := tableHeader(l); ok && sameTable(name, ws) {
			header = i
			break
		}
	}
	assignment := string(field) + " = " + QuoteTOMLString(value) + "\n"

	var out []string
	switch {
	case header < 0 && value == "":
		// Nada que quitar en una tabla propia; la comprobación final
		// rechaza un valor declarado en otra forma (tabla en línea).
		out = []string{string(existing)}
	case header < 0:
		var buf strings.Builder
		buf.Write(existing)
		if len(existing) > 0 {
			switch {
			case !bytes.HasSuffix(existing, []byte("\n")):
				buf.WriteString("\n\n")
			case !bytes.HasSuffix(existing, []byte("\n\n")):
				buf.WriteString("\n")
			}
		}
		buf.WriteString("[interaction.workspaces." + formatTOMLKey(ws) + "]\n" + assignment)
		out = []string{buf.String()}
	default:
		end := len(lines)
		for i := header + 1; i < len(lines); i++ {
			if _, ok := tableHeader(lines[i]); ok {
				end = i
				break
			}
		}
		found := -1
		for i := header + 1; i < end; i++ {
			if assignsKey(lines[i], string(field)) {
				found = i
				break
			}
		}
		out = append(out, lines[:header+1]...)
		switch {
		case found >= 0 && value == "":
			out = append(out, lines[header+1:found]...)
			out = append(out, lines[found+1:]...)
		case found >= 0:
			out = append(out, lines[header+1:found]...)
			if c := trailingComment(lines[found]); c != "" {
				out = append(out, strings.TrimSuffix(assignment, "\n")+" "+c+"\n")
			} else {
				out = append(out, assignment)
			}
			out = append(out, lines[found+1:]...)
		case value == "":
			out = append(out, lines[header+1:]...)
		default:
			out = append(out, assignment)
			out = append(out, lines[header+1:]...)
		}
	}
	result := []byte(strings.Join(out, ""))

	cfg, err := ParseLocal("local.toml", result)
	if err != nil {
		return nil, fmt.Errorf("el resultado de editar local.toml no es válido: %w", err)
	}
	got := cfg.Interaction.Workspaces[ws]
	declared := string(got.OpenIn)
	if field == SettingDownloads {
		declared = got.Downloads
	}
	if declared != value {
		return nil, fmt.Errorf("no se pudo editar %s en local.toml: decláralo en una tabla [interaction.workspaces.%s]", field, formatTOMLKey(ws))
	}
	return result, nil
}

// TableHeader devuelve el nombre de la tabla de una línea `[nombre]` o
// `[[nombre]]`, sin espacios ni comentario. Lo usa también el catálogo.
func TableHeader(line string) (string, bool) { return tableHeader(line) }

// TrailingComment es el comentario al final de una asignación de una línea
// (`clave = "valor" # comentario`), sin el salto de línea; "" si no hay. Un
// `#` entre comillas no cuenta.
func TrailingComment(line string) string { return trailingComment(line) }

// AssignsKey dice si line asigna la clave key (`key = …`).
func AssignsKey(line, key string) bool { return assignsKey(line, key) }

// SplitLines parte un archivo en líneas, cada una con su salto.
func SplitLines(data []byte) []string { return splitLines(data) }

// LineEnd es el salto de línea de line: "\r\n", "\n" o "" en la última.
func LineEnd(line string) string { return lineEnd(line) }

// tableHeader devuelve el nombre de la tabla de una línea `[nombre]` o
// `[[nombre]]`, sin espacios ni comentario. El nombre termina en el primer `]`
// fuera de comillas: un `]` del comentario no cuenta.
func tableHeader(line string) (string, bool) {
	l := strings.TrimSpace(line)
	if !strings.HasPrefix(l, "[") {
		return "", false
	}
	start := 1
	if strings.HasPrefix(l, "[[") {
		start = 2
	}
	var quote byte
	for i := start; i < len(l); i++ {
		c := l[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ']':
			end := i + 1
			if start == 2 {
				if end >= len(l) || l[end] != ']' {
					return "", false
				}
				end++
			}
			if rest := strings.TrimSpace(l[end:]); rest != "" && !strings.HasPrefix(rest, "#") {
				return "", false
			}
			return strings.TrimSpace(l[start:i]), true
		}
	}
	return "", false
}

// sameTable dice si name es `interaction.workspaces.<ws>`, con la clave del
// workspace sin comillas o entre comillas dobles o simples.
func sameTable(name, ws string) bool { return tableIs(name, ws, "interaction", "workspaces") }

// tableIs dice si name es `<prefix…>.<key>`, con la última clave sin
// comillas o entre comillas dobles o simples.
func tableIs(name, key string, prefix ...string) bool {
	parts := strings.Split(name, ".")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < len(prefix)+1 {
		return false
	}
	for i, p := range prefix {
		if parts[i] != p {
			return false
		}
	}
	last := strings.Join(parts[len(prefix):], ".")
	return last == key || last == QuoteTOMLString(key) || last == "'"+key+"'"
}

// trailingComment es el comentario al final de una asignación de un string
// (`clave = "valor" # comentario`), sin el salto de línea; "" si no hay o si
// el valor no es un string.
func trailingComment(line string) string {
	_, v, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "=")
	if !ok {
		return ""
	}
	var quote byte
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case strings.HasPrefix(v[i:], `"""`) || strings.HasPrefix(v[i:], "'''"):
			// Un string de comillas triples termina en las tres siguientes
			// sin escapar, más hasta dos comillas pegadas que son del texto
			// (`"""a""""`); si no cierra en la línea, no hay comentario que
			// conservar.
			end := tripleQuoteEnd(v, i)
			if end < 0 {
				return ""
			}
			i = end - 1
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			return strings.TrimSpace(v[i:])
		}
	}
	return ""
}

// tripleQuoteEnd es la posición siguiente al cierre del string de comillas
// triples que abre en v[start:], o -1 si no cierra en v. En uno básico (`"""`)
// la barra escapa el carácter siguiente; el cierre es el último de un grupo de
// tres a cinco comillas, porque TOML admite hasta dos comillas del texto
// pegadas al delimitador.
func tripleQuoteEnd(v string, start int) int {
	q := v[start]
	for i := start + 3; i < len(v); i++ {
		switch {
		case q == '"' && v[i] == '\\':
			i++
		case v[i] == q:
			n := 0
			for i+n < len(v) && v[i+n] == q {
				n++
			}
			if n >= 3 {
				return i + min(n, 5)
			}
			i += n - 1
		}
	}
	return -1
}

// assignsKey dice si line asigna la clave key (`key = …`).
func assignsKey(line, key string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(line), key)
	if !ok {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(rest), "=")
}

// FormatSetIdentityKeys reemplaza las llaves de `[identities.<id>]` en
// local.toml, o agrega la tabla si falta, sin tocar el resto del archivo. Una
// forma que no sabe editar da ErrLocalEditUnsupported.
func FormatSetIdentityKeys(existing []byte, identityID string, keys []string) ([]byte, error) {
	if identityID == "" {
		return nil, fmt.Errorf("el identificador de identidad no puede estar vacío")
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("faltan las llaves")
	}
	var want LocalConfig
	for _, k := range keys {
		if err := ValidateAbsOrHome(k); err != nil {
			return nil, err
		}
	}
	if len(existing) > 0 {
		cfg, err := ParseLocal("local.toml", existing)
		if err != nil {
			return nil, err
		}
		current, ok := cfg.Identities[identityID]
		if !ok {
			return FormatAddIdentityKeys(existing, identityID, keys)
		}
		if slices.Equal(current.Keys, keys) {
			return bytes.Clone(existing), nil
		}
		want = cfg
		want.Identities = maps.Clone(cfg.Identities)
		want.Identities[identityID] = LocalIdentity{Keys: slices.Clone(keys)}
	} else {
		return FormatAddIdentityKeys(existing, identityID, keys)
	}

	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = QuoteTOMLString(k)
	}
	assignment := "keys = [" + strings.Join(quoted, ", ") + "]"

	lines := splitLines(existing)
	header, end := identityTable(lines, identityID)
	if header < 0 {
		return nil, ErrLocalEditUnsupported
	}
	eol := lineEnd(lines[header])
	if eol == "" {
		eol = "\n"
		lines[header] += eol
	}
	found := -1
	for i := header + 1; i < end; i++ {
		if assignsKey(lines[i], "keys") {
			found = i
			break
		}
	}
	var out []string
	out = append(out, lines[:header+1]...)
	if found < 0 {
		out = append(out, assignment+eol)
		out = append(out, lines[header+1:]...)
	} else {
		if c := trailingComment(lines[found]); c != "" {
			assignment += " " + c
		}
		out = append(out, lines[header+1:found]...)
		out = append(out, assignment+lineEnd(lines[found]))
		out = append(out, lines[found+1:]...)
	}
	result := []byte(strings.Join(out, ""))
	if !sameLocal(result, want) {
		return nil, ErrLocalEditUnsupported
	}
	return result, nil
}

// FormatRemoveIdentity quita la tabla `[identities.<id>]` de local.toml, sin
// tocar el resto. Los comentarios y las líneas en blanco que siguen a su
// última clave se conservan: suelen ser de la tabla siguiente. Sin la tabla,
// devuelve el archivo igual.
func FormatRemoveIdentity(existing []byte, identityID string) ([]byte, error) {
	if len(existing) == 0 {
		return bytes.Clone(existing), nil
	}
	cfg, err := ParseLocal("local.toml", existing)
	if err != nil {
		return nil, err
	}
	if _, ok := cfg.Identities[identityID]; !ok {
		return bytes.Clone(existing), nil
	}
	lines := splitLines(existing)
	header, end := identityTable(lines, identityID)
	if header < 0 {
		return nil, ErrLocalEditUnsupported
	}
	last := header
	for i := header + 1; i < end; i++ {
		if t := strings.TrimSpace(lines[i]); t != "" && !strings.HasPrefix(t, "#") {
			last = i
		}
	}
	out := append(lines[:header:header], lines[last+1:]...)
	result := []byte(strings.Join(out, ""))
	want := cfg
	want.Identities = maps.Clone(cfg.Identities)
	delete(want.Identities, identityID)
	if !sameLocal(result, want) {
		return nil, ErrLocalEditUnsupported
	}
	return result, nil
}

// sameLocal dice si data es un local.toml válido que declara exactamente want:
// una edición que tocó otra cosa no se escribe.
func sameLocal(data []byte, want LocalConfig) bool {
	got, err := ParseLocal("local.toml", data)
	if err != nil {
		return false
	}
	got.Path, want.Path = "", ""
	return reflect.DeepEqual(got, want)
}

// identityTable devuelve la línea de `[identities.<id>]` y el final de su
// tabla (la línea de la siguiente, o len(lines)); -1 si no está.
func identityTable(lines []string, identityID string) (header, end int) {
	header = -1
	for i, l := range lines {
		if name, ok := tableHeader(l); ok && tableIs(name, identityID, "identities") {
			header = i
			break
		}
	}
	if header < 0 {
		return -1, -1
	}
	end = len(lines)
	for i := header + 1; i < len(lines); i++ {
		if _, ok := tableHeader(lines[i]); ok {
			end = i
			break
		}
	}
	return header, end
}

// rootKeyLine es la línea que asigna key antes de la primera tabla; -1 si no
// está.
func rootKeyLine(lines []string, key string) int {
	for i, l := range lines {
		if _, ok := tableHeader(l); ok {
			return -1
		}
		if assignsKey(l, key) {
			return i
		}
	}
	return -1
}

// splitLines parte el archivo en líneas con su salto.
func splitLines(data []byte) []string {
	lines := strings.SplitAfter(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// lineEnd es el salto de línea de line: "\r\n", "\n" o "" en la última.
func lineEnd(line string) string {
	switch {
	case strings.HasSuffix(line, "\r\n"):
		return "\r\n"
	case strings.HasSuffix(line, "\n"):
		return "\n"
	}
	return ""
}
