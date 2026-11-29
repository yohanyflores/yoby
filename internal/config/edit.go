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
