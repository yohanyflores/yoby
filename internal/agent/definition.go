package agent

import (
	"maps"
	"slices"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// IdentityPlaceholder se reemplaza, en las variables del envoltorio, por la
// carpeta de la sesión del agente: /persistent/identities/<perfil>/<agente>.
const IdentityPlaceholder = "{identity}"

// Origin dice de dónde viene la definición de un agente.
type Origin string

const (
	OriginYoby    Origin = "yoby"
	OriginCatalog Origin = "catálogo"
)

// Definition es la definición de un agente (ADR-0015): cómo se instala, dónde
// queda su ejecutable y qué fija su envoltorio.
type Definition struct {
	ID      string
	Name    string
	Origin  Origin
	Install string
	Bin     string
	Env     map[string]string
	Links   []string
	Args    []string
	Node    string
}

// Definitions devuelve los agentes incorporados, en el orden de BuiltinIDs, y
// después los del catálogo, por identificador. El catálogo ya rechazó un
// agente propio con el identificador de uno incorporado.
func Definitions(cat catalog.Catalog) []Definition {
	out := make([]Definition, 0, len(BuiltinIDs))
	for _, id := range BuiltinIDs {
		d := builtins[id]
		d.ID = id
		d.Origin = OriginYoby
		out = append(out, clone(d))
	}
	agents := cat.Agents()
	ids := make([]catalog.ID, 0, len(agents))
	for id := range agents {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b catalog.ID) int {
		switch {
		case a.String() < b.String():
			return -1
		case a.String() > b.String():
			return 1
		}
		return 0
	})
	for _, id := range ids {
		a := agents[id]
		out = append(out, Definition{
			ID:      id.String(),
			Name:    a.Name(),
			Origin:  OriginCatalog,
			Install: a.Install(),
			Bin:     a.Bin(),
			Env:     a.Env(),
			Links:   a.Links(),
			Args:    a.Args(),
			Node:    a.Node(),
		})
	}
	return out
}

// Find devuelve la definición con ese identificador.
func Find(defs []Definition, id string) (Definition, bool) {
	for _, d := range defs {
		if d.ID == id {
			return clone(d), true
		}
	}
	return Definition{}, false
}

func clone(d Definition) Definition {
	d.Env = maps.Clone(d.Env)
	d.Links = slices.Clone(d.Links)
	d.Args = slices.Clone(d.Args)
	return d
}
