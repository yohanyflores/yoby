package catalog

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/config"
)

// ErrProjectEditUnsupported indica que project.toml es válido, pero declara un
// campo de una forma que yoby no sabe editar sin tocar el resto.
var ErrProjectEditUnsupported = errors.New("project.toml declara el campo de una forma que yoby no sabe editar")

// ProjectEdit es lo que cambia de un proyecto; un campo nil no se toca, y unas
// labels vacías las quitan.
type ProjectEdit struct {
	Labels *[]Label
	Icon   *Icon
}

// EditProjectTOML aplica edit al contenido de un project.toml válido, sin tocar
// el resto (comentarios, tablas y orden). Relee el resultado: si no declara lo
// pedido, o cambió otra cosa, devuelve ErrProjectEditUnsupported.
func EditProjectTOML(existing []byte, edit ProjectEdit) ([]byte, error) {
	var want rawProject
	if err := toml.Unmarshal(existing, &want); err != nil {
		return nil, err
	}
	lines := strings.SplitAfter(string(existing), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	ok := true
	if edit.Labels != nil {
		want.Labels = nil
		value := ""
		if len(*edit.Labels) > 0 {
			want.Labels = texts(*edit.Labels)
			value = tomlStringArray(want.Labels)
		}
		lines, ok = setRootKey(lines, "labels", value)
	}
	if ok && edit.Icon != nil {
		icon := edit.Icon.String()
		want.Icon = &icon
		lines, ok = setRootKey(lines, "icon", config.QuoteTOMLString(icon))
	}
	if !ok {
		return nil, ErrProjectEditUnsupported
	}

	out := []byte(strings.Join(lines, ""))
	var got rawProject
	if err := toml.Unmarshal(out, &got); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProjectEditUnsupported, err)
	}
	if !reflect.DeepEqual(got, want) {
		return nil, ErrProjectEditUnsupported
	}
	return out, nil
}

// setRootKey asigna value a key antes de la primera tabla, o quita su línea si
// value está vacío. ok es false si la asignación no cabe en una línea.
func setRootKey(lines []string, key, value string) (_ []string, ok bool) {
	root := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "[") })
	if root < 0 {
		root = len(lines)
	}
	find := func(key string) int {
		return slices.IndexFunc(lines[:root], func(l string) bool {
			k, _, assigned := strings.Cut(l, "=")
			return assigned && strings.TrimSpace(k) == key
		})
	}

	at := find(key)
	if at >= 0 && !isWholeAssignment(lines[at]) {
		return nil, false
	}
	switch {
	case at < 0 && value == "":
		return lines, true
	case at >= 0:
		body, eol := cutEOL(lines[at])
		// Ni una label ni un ícono válidos llevan `#`: lo que sigue es un comentario,
		// que queda aunque se quite la clave.
		_, comment, commented := strings.Cut(body, "#")
		lines = slices.Clone(lines)
		switch {
		case value == "" && !commented:
			return slices.Delete(lines, at, at+1), true
		case value == "":
			lines[at] = "#" + comment + eol
		case commented:
			lines[at] = key + " = " + value + " #" + comment + eol
		default:
			lines[at] = key + " = " + value + eol
		}
		return lines, true
	}

	// Un campo nuevo va detrás de los que escribe yoby, o al principio.
	after := -1
	for _, k := range []string{"id", "identities", "labels", "icon"} {
		if i := find(k); i > after && isWholeAssignment(lines[i]) {
			after = i
		}
	}
	eol := "\n"
	if len(lines) > 0 && strings.HasSuffix(lines[0], "\r\n") {
		eol = "\r\n"
	}
	added := key + " = " + value
	lines = slices.Clone(lines)
	if after < 0 {
		return slices.Insert(lines, 0, added+eol), true
	}
	// La línea nueva termina como la que tenía al lado, también al final del
	// archivo.
	body, end := cutEOL(lines[after])
	if end == "" {
		lines[after] = body + eol
	}
	return slices.Insert(lines, after+1, added+end), true
}

// cutEOL separa una línea de su salto, que puede faltar en la última.
func cutEOL(line string) (body, eol string) {
	body = strings.TrimRight(line, "\r\n")
	return body, line[len(body):]
}

// isWholeAssignment dice si la línea es una asignación completa por sí sola.
func isWholeAssignment(line string) bool {
	var v map[string]any
	return toml.Unmarshal([]byte(line), &v) == nil && len(v) == 1
}

func texts[T fmt.Stringer](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.String()
	}
	return out
}

func tomlStringArray(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = config.QuoteTOMLString(v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
