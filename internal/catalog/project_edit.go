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
// labels, identidades o repositorios vacíos los quitan.
type ProjectEdit struct {
	Labels     *[]Label
	Icon       *Icon
	Identities *[]ID
	// Repositories reemplaza todos, en orden, con los nombres ya resueltos: se
	// escribe `name` solo si difiere del que se deduce de la URL.
	Repositories *[]Repository
}

// EditProjectTOML aplica edit al contenido de un project.toml válido, sin tocar
// el resto (comentarios, tablas y orden). Relee el resultado: si no declara lo
// pedido, o cambió otra cosa, devuelve ErrProjectEditUnsupported.
func EditProjectTOML(existing []byte, edit ProjectEdit) ([]byte, error) {
	out, _, err := EditProjectTOMLReport(existing, edit)
	return out, err
}

// EditProjectTOMLReport es EditProjectTOML, y además dice si se perdieron
// comentarios dentro de las tablas de repositorios al reemplazarlas.
func EditProjectTOMLReport(existing []byte, edit ProjectEdit) (_ []byte, lostComments bool, _ error) {
	var want rawProject
	if err := toml.Unmarshal(existing, &want); err != nil {
		return nil, false, err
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
	if ok && edit.Identities != nil {
		want.Identities = nil
		value := ""
		if len(*edit.Identities) > 0 {
			want.Identities = texts(*edit.Identities)
			value = tomlStringArray(want.Identities)
		}
		lines, ok = setRootKey(lines, "identities", value)
	}
	if ok && edit.Repositories != nil {
		hadRepos := len(want.Repositories) > 0
		want.Repositories = nil
		for _, r := range *edit.Repositories {
			want.Repositories = append(want.Repositories, rawRepository{Name: writtenRepoName(r), URL: r.URL()})
		}
		lines, lostComments, ok = replaceRepositories(lines, *edit.Repositories, hadRepos)
	}
	if !ok {
		return nil, false, ErrProjectEditUnsupported
	}

	out := []byte(strings.Join(lines, ""))
	var got rawProject
	if err := toml.Unmarshal(out, &got); err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrProjectEditUnsupported, err)
	}
	if !reflect.DeepEqual(got, want) {
		return nil, false, ErrProjectEditUnsupported
	}
	return out, lostComments, nil
}

// writtenRepoName es el `name` que se escribe: vacío si coincide con el que se
// deduce de la URL.
func writtenRepoName(r Repository) string {
	if r.Name() == DeriveRepoName(r.URL()) {
		return ""
	}
	return r.Name()
}

// replaceRepositories reemplaza el bloque que va desde la primera
// `[[repositories]]` hasta el final o hasta la primera tabla de otro tipo, o lo
// agrega al final si no había. ok es false si había repositorios en otra forma
// (sin esa cabecera). lost dice si el bloque reemplazado tenía comentarios.
func replaceRepositories(lines []string, repos []Repository, hadRepos bool) (_ []string, lost, ok bool) {
	isRepoHeader := func(l string) bool {
		return strings.Join(strings.Fields(stripComment(l)), "") == "[[repositories]]"
	}
	start := slices.IndexFunc(lines, isRepoHeader)
	if start < 0 && hadRepos {
		return nil, false, false
	}
	eol := "\n"
	if len(lines) > 0 && strings.HasSuffix(lines[0], "\r\n") {
		eol = "\r\n"
	}
	var block []string
	for i, r := range repos {
		if i > 0 {
			block = append(block, eol)
		}
		block = append(block, "[[repositories]]"+eol, "url = "+config.QuoteTOMLString(r.URL())+eol)
		if name := writtenRepoName(r); name != "" {
			block = append(block, "name = "+config.QuoteTOMLString(name)+eol)
		}
	}

	lines = slices.Clone(lines)
	if start < 0 {
		if len(repos) == 0 {
			return lines, false, true
		}
		if n := len(lines); n > 0 {
			if body, end := cutEOL(lines[n-1]); end == "" {
				lines[n-1] = body + eol
			}
			if strings.TrimSpace(lines[n-1]) != "" {
				lines = append(lines, eol)
			}
		}
		return append(lines, block...), false, true
	}

	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); strings.HasPrefix(t, "[") && !isRepoHeader(lines[i]) {
			end = i
			break
		}
	}
	for _, l := range lines[start:end] {
		if hasComment(l) {
			lost = true
		}
	}
	if end < len(lines) && len(block) > 0 {
		// Lo que sigue es otra tabla: queda separada por una línea en blanco.
		block = append(block, eol)
	}
	if len(block) == 0 && end == len(lines) {
		// Sin repositorios no quedan líneas en blanco colgando al final.
		for start > 0 && strings.TrimSpace(lines[start-1]) == "" {
			start--
		}
	}
	return slices.Concat(lines[:start], block, lines[end:]), lost, true
}

// stripComment quita de una línea el comentario, fuera de las cadenas.
func stripComment(line string) string {
	if i := commentStart(line); i >= 0 {
		return line[:i]
	}
	return line
}

// hasComment dice si la línea tiene un comentario, fuera de las cadenas.
func hasComment(line string) bool { return commentStart(line) >= 0 }

func commentStart(line string) int {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote == 0 && c == '#':
			return i
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote == '"' && c == '\\':
			i++
		case c == quote:
			quote = 0
		}
	}
	return -1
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
