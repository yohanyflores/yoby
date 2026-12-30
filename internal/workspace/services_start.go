package workspace

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/yohanyflores/yoby/internal/catalog"
)

var (
	// ErrServiceUndeclared: el fragmento no declara ese servicio.
	ErrServiceUndeclared = errors.New("servicio no declarado")
	// ErrServiceStartUnsupported: el servicio está escrito de una forma que no
	// se sabe cambiar sin tocar el resto.
	ErrServiceStartUnsupported = errors.New("no se puede cambiar cuándo arranca sin tocar el resto del archivo")
)

// SetServiceStart cambia en el fragmento cuándo arranca un servicio: a pedido,
// o con el workspace. Toca solo ese valor, o agrega su línea: los comentarios y
// el resto quedan igual. Devuelve además los servicios que arrancan solos y lo
// necesitan: con uno, se enciende aunque sea a pedido.
func SetServiceStart(content []byte, name string, manual bool) (out []byte, neededBy []string, err error) {
	before, err := CheckServicesFragment(content, catalog.ID{})
	if err != nil {
		return nil, nil, err
	}
	if !slices.Contains(before.Names, name) {
		return nil, nil, ErrServiceUndeclared
	}
	out = content
	if before.manual[name] != manual {
		if out, err = editServiceStart(content, name, manual); err != nil {
			return nil, nil, err
		}
		// Lo escrito a mano puede tener alias y mezclas: si cambió algo más,
		// no se guarda.
		after, err := CheckServicesFragment(out, catalog.ID{})
		want := map[string]bool{}
		for _, n := range before.Names {
			if n == name && manual || n != name && before.manual[n] {
				want[n] = true
			}
		}
		if err != nil || !slices.Equal(after.Names, before.Names) || !sameManual(after, want) || !sameServices(content, out) {
			return nil, nil, ErrServiceStartUnsupported
		}
		before = after
	}
	if manual {
		neededBy = autoDependents(out, before, name)
	}
	return out, neededBy, nil
}

func sameManual(f CheckedFragment, want map[string]bool) bool {
	for _, n := range f.Names {
		if f.manual[n] != want[n] {
			return false
		}
	}
	return true
}

// sameServices dice si dos fragmentos son iguales salvo x-yoby.
func sameServices(a, b []byte) bool {
	load := func(content []byte) (map[string]any, bool) {
		var file map[string]any
		if err := yaml.Unmarshal(content, &file); err != nil {
			return nil, false
		}
		services, _ := file["services"].(map[string]any)
		for _, svc := range services {
			if m, ok := svc.(map[string]any); ok {
				delete(m, "x-yoby")
			}
		}
		return file, true
	}
	x, okX := load(a)
	y, okY := load(b)
	return okX && okY && reflect.DeepEqual(x, y)
}

// child busca una clave escrita en el mapa n, sin seguir alias ni mezclas.
func child(n *yaml.Node, name string) (key, value *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Kind == yaml.ScalarNode && n.Content[i].Value == name {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}

func editServiceStart(content []byte, name string, manual bool) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) != 1 {
		return nil, ErrServiceStartUnsupported
	}
	value := "auto"
	if manual {
		value = "manual"
	}
	_, services := child(doc.Content[0], "services")
	_, svc := child(services, name)
	if svc == nil || svc.Kind != yaml.MappingNode {
		return nil, ErrServiceStartUnsupported
	}
	lines := slices.Collect(strings.Lines(string(content)))
	if key, own := child(svc, "x-yoby"); key != nil {
		_, start := child(own, "start")
		if start == nil || start.Kind != yaml.ScalarNode || start.Line > len(lines) {
			return nil, ErrServiceStartUnsupported
		}
		// Las columnas cuentan caracteres, y con comillas empiezan en ellas.
		line, at := []rune(lines[start.Line-1]), start.Column-1
		if start.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
			at++
		}
		old := []rune(start.Value)
		if at+len(old) > len(line) || string(line[at:at+len(old)]) != start.Value {
			return nil, ErrServiceStartUnsupported
		}
		lines[start.Line-1] = string(line[:at]) + value + string(line[at+len(old):])
		return []byte(strings.Join(lines, "")), nil
	}
	// Sin la clave: una línea nueva después de la imagen, con su sangría.
	key, image := child(svc, "image")
	if key == nil || svc.Style&yaml.FlowStyle != 0 || image.Line != key.Line || image.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || key.Line > len(lines) {
		return nil, ErrServiceStartUnsupported
	}
	line := lines[key.Line-1]
	indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
	if len(indent) != key.Column-1 {
		return nil, ErrServiceStartUnsupported
	}
	eol := "\n"
	if strings.HasSuffix(line, "\r\n") {
		eol = "\r\n"
	}
	if !strings.HasSuffix(line, "\n") {
		lines[key.Line-1] += eol
	}
	return []byte(strings.Join(slices.Insert(lines, key.Line, fmt.Sprintf("%sx-yoby: {start: %s}%s", indent, value, eol)), "")), nil
}

// autoDependents son los servicios que arrancan solos y dependen de name,
// también a través de otros, en el orden en que se declaran.
func autoDependents(content []byte, f CheckedFragment, name string) []string {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) != 1 {
		return nil
	}
	c := &fragmentCheck{budget: 20000, manual: map[string]bool{}}
	entry := func(n *yaml.Node, key string) *yaml.Node {
		list, _ := c.entries(n, 0)
		for _, e := range list {
			if e.key == key {
				return e.value
			}
		}
		return nil
	}
	deps := map[string][]string{}
	services := entry(doc.Content[0], "services")
	for _, s := range f.Names {
		on := entry(entry(services, s), "depends_on")
		if on != nil && on.Kind == yaml.SequenceNode {
			for _, d := range on.Content {
				deps[s] = append(deps[s], resolveAlias(d).Value)
			}
			continue
		}
		list, _ := c.entries(on, 0)
		for _, d := range list {
			deps[s] = append(deps[s], d.key)
		}
	}
	var out []string
	for _, s := range f.Names {
		if s == name || f.manual[s] {
			continue
		}
		seen, next := map[string]bool{}, []string{s}
		for len(next) > 0 {
			at := next[0]
			next = next[1:]
			for _, d := range deps[at] {
				if !seen[d] {
					seen[d] = true
					next = append(next, d)
				}
			}
		}
		if seen[name] {
			out = append(out, s)
		}
	}
	return out
}
