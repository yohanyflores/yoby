package catalog

import (
	"fmt"
	"maps"
	"slices"
)

// FormatVersion es la versión del formato del catálogo soportada por yoby.
const FormatVersion = 1

// DefaultTargetRoot es la raíz de yoby por defecto en un target cuando no se declara root.
const DefaultTargetRoot = "~/.local/share/yoby"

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
		return ID{}, fmt.Errorf("el identificador %q no está en kebab-case: va en minúsculas, números y guiones", raw)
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

// UnmarshalText lee un ID de texto plano con las reglas de ParseID.
func (id *ID) UnmarshalText(text []byte) error {
	parsed, err := ParseID(string(text))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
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
	id  ID
	git GitIdentity
}

// ID devuelve el identificador de la identidad.
func (i Identity) ID() ID { return i.id }

// Git devuelve la identidad de git del perfil ([git]) y si la declara (ADR-0027).
func (i Identity) Git() (GitIdentity, bool) { return i.git, !i.git.IsZero() }

// Target representa un target válido del catálogo.
type Target struct {
	id   ID
	ssh  string
	root string
}

// ID devuelve el identificador del target.
func (t Target) ID() ID { return t.id }

// SSH devuelve el alias de ~/.ssh/config del target, o vacío si no declara ninguno.
func (t Target) SSH() string { return t.ssh }

// Root devuelve la raíz de yoby declarada en el target (o DefaultTargetRoot si se omitió).
func (t Target) Root() string {
	if t.root == "" {
		return DefaultTargetRoot
	}
	return t.root
}

// Repository representa un repositorio válido declarado en un proyecto.
type Repository struct {
	name string
	url  string
}

// Name devuelve el nombre efectivo del repositorio (declarado o derivado de la URL).
func (r Repository) Name() string { return r.name }

// URL devuelve la URL del repositorio.
func (r Repository) URL() string { return r.url }

// Project representa un proyecto válido del catálogo, con sus identidades permitidas
// y sus repositorios (el primero es el principal).
type Project struct {
	id           ID
	identities   []ID
	repositories []Repository
	labels       []Label
	icon         Icon // vacío si no lo declara
	mise         MiseLayer
	miseImport   MiseImport
	ports        map[uint16]PortSettings
	services     ServicesFragment
	tunnels      []Tunnel
}

// MiseImport devuelve la importación de mise aprobada del proyecto
// (projects/<id>/mise-imports.toml); su Exists es false si no hay registro.
func (p Project) MiseImport() MiseImport { return p.miseImport }

// WithMiseImport devuelve el proyecto con otra importación aprobada, para
// comprobar la capa que quedaría antes de registrarla.
func (p Project) WithMiseImport(m MiseImport) Project {
	p.miseImport = m
	return p
}

// Mise devuelve la capa de mise del proyecto (projects/<id>/mise.toml y su mise.lock).
func (p Project) Mise() MiseLayer { return p.mise }

// ID devuelve el identificador del proyecto.
func (p Project) ID() ID { return p.id }

// Identities devuelve una copia de las identidades permitidas por el proyecto.
func (p Project) Identities() []ID { return slices.Clone(p.identities) }

// AllowsIdentity indica si el proyecto permite la identidad dada.
func (p Project) AllowsIdentity(id ID) bool {
	return slices.Contains(p.identities, id)
}

// Repositories devuelve una copia de los repositorios del proyecto en el orden declarado.
func (p Project) Repositories() []Repository { return slices.Clone(p.repositories) }

// PrimaryRepository devuelve el repositorio principal (el primero de la lista), si existe.
func (p Project) PrimaryRepository() (Repository, bool) {
	if len(p.repositories) == 0 {
		return Repository{}, false
	}
	return p.repositories[0], true
}

// Workspace representa un workspace válido del catálogo, cuyas referencias
// (project, target, identity) y permiso de identidad ya fueron verificados.
type Workspace struct {
	id       ID
	project  ID
	target   ID
	identity ID
	branch   string
	icon     Icon
	ports    map[uint16]PortSettings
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
	profile    Profile
	identities map[ID]Identity
	targets    map[ID]Target
	projects   map[ID]Project
	workspaces map[ID]Workspace
	agents     map[ID]Agent
}

// Format devuelve la versión de formato del catálogo.
func (c Catalog) Format() int { return c.format }

// Profile devuelve el perfil del usuario.
func (c Catalog) Profile() Profile { return c.profile }

// Identities devuelve una copia del mapa de identidades válidas.
func (c Catalog) Identities() map[ID]Identity { return maps.Clone(c.identities) }

// Targets devuelve una copia del mapa de targets válidos.
func (c Catalog) Targets() map[ID]Target { return maps.Clone(c.targets) }

// Projects devuelve una copia del mapa de proyectos válidos.
func (c Catalog) Projects() map[ID]Project { return maps.Clone(c.projects) }

// Workspaces devuelve una copia del mapa de workspaces válidos.
func (c Catalog) Workspaces() map[ID]Workspace { return maps.Clone(c.workspaces) }

// Agents devuelve una copia del mapa de agentes propios del catálogo (ADR-0015).
func (c Catalog) Agents() map[ID]Agent { return maps.Clone(c.agents) }
