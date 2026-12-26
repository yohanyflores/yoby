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

// ErrEntityEditUnsupported indica que el archivo de un target o una identidad
// es válido, pero declara el campo de una forma que yoby no sabe editar sin
// tocar el resto (ADR-0040).
var ErrEntityEditUnsupported = errors.New("el archivo declara el campo de una forma que yoby no sabe editar")

// TargetEdit es lo que cambia de un target; un campo nil no se toca, y un alias
// vacío lo quita.
type TargetEdit struct {
	SSH  *string
	Root *string
}

// EditTargetTOML aplica edit al contenido de un targets/<id>.toml válido, sin
// tocar el resto (comentarios y orden). Relee el resultado: si no declara lo
// pedido, o cambió otra cosa, devuelve ErrEntityEditUnsupported.
func EditTargetTOML(existing []byte, edit TargetEdit) ([]byte, error) {
	var want rawTarget
	if err := toml.Unmarshal(existing, &want); err != nil {
		return nil, err
	}
	lines := config.SplitLines(existing)
	order := []string{"id", "ssh", "root"}
	ok := true
	if edit.SSH != nil {
		want.SSH = *edit.SSH
		lines, ok = setStringRootKey(lines, "ssh", *edit.SSH, order)
	}
	if ok && edit.Root != nil {
		root := *edit.Root
		want.Root = &root
		lines, ok = setStringRootKey(lines, "root", root, order)
	}
	if !ok {
		return nil, ErrEntityEditUnsupported
	}
	out := []byte(strings.Join(lines, ""))
	var got rawTarget
	if err := toml.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got, want) {
		return nil, ErrEntityEditUnsupported
	}
	return out, nil
}

// EditWorkspaceIconTOML pone icon en un workspaces/<id>.toml válido, o lo quita
// si icon es nil, sin tocar el resto (comentarios y orden). Relee el resultado:
// si no declara lo pedido, o cambió otra cosa, devuelve
// ErrEntityEditUnsupported (ADR-0042).
func EditWorkspaceIconTOML(existing []byte, icon *Icon) ([]byte, error) {
	var want rawWorkspace
	if err := toml.Unmarshal(existing, &want); err != nil {
		return nil, err
	}
	value := ""
	want.Icon = nil
	if icon != nil {
		value = icon.String()
		want.Icon = &value
	}
	lines, ok := setStringRootKey(config.SplitLines(existing), "icon", value, []string{"id", "project", "target", "identity", "branch", "icon"})
	if !ok {
		return nil, ErrEntityEditUnsupported
	}
	out := []byte(strings.Join(lines, ""))
	var got rawWorkspace
	if err := toml.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got, want) {
		return nil, ErrEntityEditUnsupported
	}
	return out, nil
}

// EditIdentityGitTOML pone git como la tabla [git] de un identities/<id>.toml
// válido, o la quita si git es nil, sin tocar el resto. Relee el resultado: si
// no declara lo pedido, o cambió otra cosa, devuelve ErrEntityEditUnsupported.
func EditIdentityGitTOML(existing []byte, git *GitIdentity) ([]byte, error) {
	var want rawIdentity
	if err := toml.Unmarshal(existing, &want); err != nil {
		return nil, err
	}
	current := want
	want.Git = nil
	if git != nil {
		want.Git = &rawGitIdentity{Name: git.Name(), Email: git.Email()}
	}

	lines := config.SplitLines(existing)
	header, end := -1, len(lines)
	for i, l := range lines {
		name, ok := config.TableHeader(l)
		if !ok {
			continue
		}
		if header >= 0 {
			end = i
			break
		}
		if name == "git" {
			header = i
		}
	}

	// Los mismos valores no reescriben nada, pero solo en la forma que yoby
	// sabe editar: una tabla [git].
	if reflect.DeepEqual(current, want) && (want.Git == nil || header >= 0) {
		return slices.Clone(existing), nil
	}

	var out []string
	switch {
	case git == nil && header < 0:
		out = lines
	case git == nil:
		// Los comentarios y las líneas en blanco que siguen a su última clave
		// se conservan.
		last := header
		for i := header + 1; i < end; i++ {
			if t := strings.TrimSpace(lines[i]); t != "" && !strings.HasPrefix(t, "#") {
				last = i
			}
		}
		out = append(slices.Clone(lines[:header]), lines[last+1:]...)
		// Si la tabla cerraba el archivo, también sobran las líneas en blanco
		// que la separaban.
		if last+1 == len(lines) {
			for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
				out = out[:len(out)-1]
			}
		}
	case header < 0:
		out = slices.Clone(lines)
		eol := "\n"
		if len(lines) > 0 && strings.HasSuffix(lines[0], "\r\n") {
			eol = "\r\n"
		}
		if n := len(out); n > 0 {
			if config.LineEnd(out[n-1]) == "" {
				out[n-1] += eol
			}
			if strings.TrimSpace(out[len(out)-1]) != "" {
				out = append(out, eol)
			}
		}
		out = append(out, "[git]"+eol,
			"name = "+config.QuoteTOMLString(git.Name())+eol,
			"email = "+config.QuoteTOMLString(git.Email())+eol)
	default:
		table := slices.Clone(lines[header+1 : end])
		eol := config.LineEnd(lines[header])
		if eol == "" {
			eol = "\n"
			lines[header] += eol
		}
		var ok bool
		if table, ok = setTableString(table, "email", git.Email(), eol); ok {
			table, ok = setTableString(table, "name", git.Name(), eol)
		}
		if !ok {
			return nil, ErrEntityEditUnsupported
		}
		out = append(append(slices.Clone(lines[:header+1]), table...), lines[end:]...)
	}

	result := []byte(strings.Join(out, ""))
	var got rawIdentity
	if err := toml.Unmarshal(result, &got); err != nil || !reflect.DeepEqual(got, want) {
		return nil, ErrEntityEditUnsupported
	}
	return result, nil
}

// setStringRootKey asigna el texto value a key antes de la primera tabla, o
// quita su línea si value está vacío. Una clave nueva va detrás de la última
// de las que la preceden en order, o al principio. ok es false si la asignación no cabe en
// una línea.
func setStringRootKey(lines []string, key, value string, order []string) (_ []string, ok bool) {
	root := slices.IndexFunc(lines, func(l string) bool { _, h := config.TableHeader(l); return h })
	if root < 0 {
		root = len(lines)
	}
	find := func(k string) int {
		return slices.IndexFunc(lines[:root], func(l string) bool { return config.AssignsKey(l, k) })
	}
	lines = slices.Clone(lines)
	at := find(key)
	if at >= 0 {
		if !isWholeAssignment(lines[at]) {
			return nil, false
		}
		comment := config.TrailingComment(lines[at])
		eol := config.LineEnd(lines[at])
		switch {
		case value == "" && comment == "":
			return slices.Delete(lines, at, at+1), true
		case value == "":
			lines[at] = comment + eol
		case comment != "":
			lines[at] = key + " = " + config.QuoteTOMLString(value) + " " + comment + eol
		default:
			lines[at] = key + " = " + config.QuoteTOMLString(value) + eol
		}
		return lines, true
	}
	if value == "" {
		return lines, true
	}
	after := -1
	for _, k := range order {
		if k == key {
			break
		}
		// Solo detrás de una asignación completa: detrás de la primera línea
		// de un texto en varias líneas quedaría dentro de él.
		if i := find(k); i > after && isWholeAssignment(lines[i]) {
			after = i
		}
	}
	eol := "\n"
	if len(lines) > 0 && strings.HasSuffix(lines[0], "\r\n") {
		eol = "\r\n"
	}
	added := key + " = " + config.QuoteTOMLString(value)
	if after < 0 {
		return slices.Insert(lines, 0, added+eol), true
	}
	end := config.LineEnd(lines[after])
	if end == "" {
		lines[after] += eol
	}
	return slices.Insert(lines, after+1, added+end), true
}

// setTableString asigna el texto value a key en las líneas de una tabla, o
// agrega la clave al principio si falta, con el salto eol.
func setTableString(lines []string, key, value, eol string) ([]string, bool) {
	assignment := key + " = " + config.QuoteTOMLString(value)
	for i, l := range lines {
		if !config.AssignsKey(l, key) {
			continue
		}
		if !isWholeAssignment(l) {
			return nil, false
		}
		if c := config.TrailingComment(l); c != "" {
			assignment += " " + c
		}
		lines[i] = assignment + config.LineEnd(l)
		return lines, true
	}
	return slices.Insert(lines, 0, assignment+eol), true
}

// FormatIdentityGit es la tabla [git] que escribe yoby al registrar una
// identidad con su identidad de git.
func FormatIdentityGit(git GitIdentity) string {
	return fmt.Sprintf("\n[git]\nname = %s\nemail = %s\n", config.QuoteTOMLString(git.Name()), config.QuoteTOMLString(git.Email()))
}
