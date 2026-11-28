package catalog

import (
	"fmt"
	"maps"
	"slices"
)

// FormatVersion es la versión del formato del catálogo soportada por yoby.
const FormatVersion = 1

// SupportedFormats enumera las versiones de formato soportadas.
var SupportedFormats = []int{FormatVersion}

// EntityDirs son los cinco directorios de entidades del catálogo (ADR-0007).
var EntityDirs = []string{
	"profile",
	"identities",
	"targets",
	"projects",
	"workspaces",
}

// ID representa un identificador válido de entidad en kebab-case.
// Solo puede construirse mediante ParseID.
type ID struct {
	value string
}

// ParseID valida que raw sea un identificador en kebab-case (minúsculas a-z,
// dígitos 0-9 y guiones simples entre segmentos) y devuelve un ID válido.
func ParseID(raw string) (ID, error) {
	if !isKebabCase(raw) {
		return ID{}, fmt.Errorf("el identificador %q no está en kebab-case", raw)
	}
	return ID{value: raw}, nil
}

// String devuelve la representación textual del identificador.
func (id ID) String() string {
	return id.value
}

// MarshalText serializa el ID como texto plano (usado por encoding/json).
func (id ID) MarshalText() ([]byte, error) {
	return []byte(id.value), nil
}

func isKebabCase(s string) bool {
	if len(s) == 0 {
		return false
	}
	prevDash := true // impide iniciar con '-'
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			prevDash = false
		case c == '-':
			if prevDash {
				return false
			}
			prevDash = true
		default:
			return false
		}
	}
	return !prevDash // impide terminar con '-'
}

// Identity representa un perfil de identidad válido del catálogo.
type Identity struct {
	id ID
}

// ID devuelve el identificador de la identidad.
func (i Identity) ID() ID { return i.id }

// Target representa un target válido del catálogo.
type Target struct {
	id ID
}

// ID devuelve el identificador del target.
func (t Target) ID() ID { return t.id }

// Project representa un proyecto válido del catálogo, con sus identidades permitidas.
type Project struct {
	id         ID
	identities []ID
}

// ID devuelve el identificador del proyecto.
func (p Project) ID() ID { return p.id }

// Identities devuelve una copia de las identidades permitidas por el proyecto.
func (p Project) Identities() []ID { return slices.Clone(p.identities) }

// AllowsIdentity indica si el proyecto permite la identidad dada.
func (p Project) AllowsIdentity(id ID) bool {
	return slices.Contains(p.identities, id)
}

// Workspace representa un workspace válido del catálogo, cuyas referencias
// (project, target, identity) y permiso de identidad ya fueron verificados.
type Workspace struct {
	id       ID
	project  ID
	target   ID
	identity ID
	branch   string
}

// ID devuelve el identificador del workspace.
func (w Workspace) ID() ID { return w.id }

// Project devuelve el identificador del proyecto referenciado.
func (w Workspace) Project() ID { return w.project }

// Target devuelve el identificador del target referenciado.
func (w Workspace) Target() ID { return w.target }

// Identity devuelve el identificador de la identidad elegida.
func (w Workspace) Identity() ID { return w.identity }

// Branch devuelve la rama inicial declarada para el workspace.
func (w Workspace) Branch() string { return w.branch }

// Catalog es una representación inmutable y válida por construcción del catálogo completo.
type Catalog struct {
	format     int
	identities map[ID]Identity
	targets    map[ID]Target
	projects   map[ID]Project
	workspaces map[ID]Workspace
}

// Format devuelve la versión de formato del catálogo.
func (c Catalog) Format() int { return c.format }

// Identities devuelve una copia del mapa de identidades válidas.
func (c Catalog) Identities() map[ID]Identity { return maps.Clone(c.identities) }

// Targets devuelve una copia del mapa de targets válidos.
func (c Catalog) Targets() map[ID]Target { return maps.Clone(c.targets) }

// Projects devuelve una copia del mapa de proyectos válidos.
func (c Catalog) Projects() map[ID]Project { return maps.Clone(c.projects) }

// Workspaces devuelve una copia del mapa de workspaces válidos.
func (c Catalog) Workspaces() map[ID]Workspace { return maps.Clone(c.workspaces) }
