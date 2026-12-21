package config

import (
	"bytes"
	"fmt"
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

// FormatSetThisTarget inserta `this_target = "<targetID>"` al principio de local.toml
// conservando sin cambios el resto del archivo (comentarios, tablas y orden).
// Re-parsea el resultado antes de devolverlo.
func FormatSetThisTarget(existing []byte, targetID string) ([]byte, error) {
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
			return nil, fmt.Errorf("local.toml ya declara esta máquina como %q", cfg.ThisTarget)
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

// tableHeader devuelve el nombre de la tabla de una línea `[nombre]` o
// `[[nombre]]`, sin espacios ni comentario.
func tableHeader(line string) (string, bool) {
	l := strings.TrimSpace(line)
	if !strings.HasPrefix(l, "[") {
		return "", false
	}
	if i := strings.LastIndexByte(l, ']'); i >= 0 {
		rest := strings.TrimSpace(l[i+1:])
		if rest != "" && !strings.HasPrefix(rest, "#") {
			return "", false
		}
		return strings.Trim(l[:i+1], "[] \t"), true
	}
	return "", false
}

// sameTable dice si name es `interaction.workspaces.<ws>`, con la clave del
// workspace sin comillas o entre comillas dobles o simples.
func sameTable(name, ws string) bool {
	parts := strings.Split(name, ".")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 3 || parts[0] != "interaction" || parts[1] != "workspaces" {
		return false
	}
	key := strings.Join(parts[2:], ".")
	return key == ws || key == QuoteTOMLString(ws) || key == "'"+ws+"'"
}

// trailingComment es el comentario al final de una asignación de un string
// (`clave = "valor" # comentario`), sin el salto de línea; "" si no hay o si
// el valor no es un string.
func trailingComment(line string) string {
	_, v, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "=")
	if !ok {
		return ""
	}
	v = strings.TrimSpace(v)
	end := -1
	switch {
	case strings.HasPrefix(v, "'"):
		end = strings.IndexByte(v[1:], '\'') + 1
	case strings.HasPrefix(v, "\""):
		for i := 1; i < len(v); i++ {
			if v[i] == '\\' {
				i++
			} else if v[i] == '"' {
				end = i
				break
			}
		}
	}
	if end <= 0 {
		return ""
	}
	if rest := strings.TrimSpace(v[end+1:]); strings.HasPrefix(rest, "#") {
		return rest
	}
	return ""
}

// assignsKey dice si line asigna la clave key (`key = …`).
func assignsKey(line, key string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(line), key)
	if !ok {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(rest), "=")
}
