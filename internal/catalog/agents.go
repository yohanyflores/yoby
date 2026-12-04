package catalog

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// AgentsDir es el directorio de las definiciones de agentes propios (ADR-0015).
const AgentsDir = "agents"

// Agent es la definición de un agente de código del catálogo, válida por
// construcción (ADR-0015). Los agentes que trae yoby no viven aquí: el
// catálogo no los conoce.
type Agent struct {
	id      ID
	name    string
	install string
	bin     string
	env     map[string]string
	links   []string
	args    []string
	node    string
}

// ID devuelve el identificador del agente, igual al nombre de su archivo.
func (a Agent) ID() ID { return a.id }

// Name devuelve el nombre legible, o vacío si no lo declara.
func (a Agent) Name() string { return a.name }

// Install devuelve el comando de instalación oficial.
func (a Agent) Install() string { return a.install }

// Bin devuelve la ruta del ejecutable relativa a la carpeta de instalación.
func (a Agent) Bin() string { return a.bin }

// Env devuelve una copia de las variables del envoltorio.
func (a Agent) Env() map[string]string { return maps.Clone(a.env) }

// Links devuelve las rutas del home que el envoltorio enlaza a la sesión.
func (a Agent) Links() []string { return slices.Clone(a.links) }

// Args devuelve los argumentos fijos que antepone el envoltorio.
func (a Agent) Args() []string { return slices.Clone(a.args) }

// Node devuelve la versión mínima de Node (">=X.Y" o ">=X.Y.Z"), o vacío.
func (a Agent) Node() string { return a.node }

type rawAgent struct {
	ID      string            `toml:"id"`
	Name    string            `toml:"name"`
	Install *string           `toml:"install"`
	Bin     *string           `toml:"bin"`
	Env     map[string]string `toml:"env"`
	Links   []string          `toml:"links"`
	Args    []string          `toml:"args"`
	Node    string            `toml:"node"`
}

var (
	envNameRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	nodeVersionRe = regexp.MustCompile(`^>=[0-9]+\.[0-9]+(\.[0-9]+)?$`)
)

// ValidateAgentPath valida una ruta relativa de una definición de agente (bin
// o un elemento de links): no vacía, ni ".", ni absoluta, ni con "..".
func ValidateAgentPath(p string) error {
	switch {
	case strings.TrimSpace(p) == "":
		return fmt.Errorf("la ruta no puede estar vacía")
	case strings.HasPrefix(p, "/"):
		return fmt.Errorf("la ruta %q debe ser relativa", p)
	case path.Clean(p) == ".":
		return fmt.Errorf("la ruta %q no puede ser la carpeta misma", p)
	case slices.Contains(strings.Split(p, "/"), ".."):
		return fmt.Errorf("la ruta %q no puede contener ..", p)
	}
	return nil
}

// ValidateEnvName valida el nombre de una variable del envoltorio.
func ValidateEnvName(name string) error {
	if !envNameRe.MatchString(name) {
		return fmt.Errorf("el nombre de variable %q no es válido (se espera [A-Za-z_][A-Za-z0-9_]*)", name)
	}
	return nil
}

// ValidateNodeRequirement valida la versión mínima de Node de un agente.
func ValidateNodeRequirement(v string) error {
	if !nodeVersionRe.MatchString(v) {
		return fmt.Errorf("la versión mínima de Node %q no tiene la forma >=X.Y o >=X.Y.Z", v)
	}
	return nil
}

// parseAgent valida agents/<id>.toml y devuelve su definición.
func parseAgent(relFile string, data []byte, expectedID string) (Agent, []Problem) {
	var raw rawAgent
	problems := decodeStrictTOML(relFile, data, &raw)
	if len(problems) > 0 {
		return Agent{}, problems
	}
	id, problems := resolveEntityID(relFile, expectedID, raw.ID, "archivo")

	field := func(name, msg string) {
		problems = append(problems, Problem{File: relFile, Field: name, Message: msg})
	}
	switch {
	case raw.Install == nil:
		field("install", "falta el campo obligatorio install")
	case strings.TrimSpace(*raw.Install) == "":
		field("install", "install no puede estar vacío")
	}
	if raw.Bin == nil {
		field("bin", "falta el campo obligatorio bin")
	} else if err := ValidateAgentPath(*raw.Bin); err != nil {
		field("bin", err.Error())
	}
	for _, name := range slices.Sorted(maps.Keys(raw.Env)) {
		if err := ValidateEnvName(name); err != nil {
			field("env", err.Error())
		}
	}
	for _, l := range raw.Links {
		if err := ValidateAgentPath(l); err != nil {
			field("links", err.Error())
		}
	}
	if raw.Node != "" {
		if err := ValidateNodeRequirement(raw.Node); err != nil {
			field("node", err.Error())
		}
	}
	if len(problems) > 0 {
		return Agent{}, problems
	}
	// Las rutas quedan limpias ("ruta/" y "./ruta" son "ruta"): el envoltorio
	// compara y enlaza la ruta tal cual.
	links := make([]string, len(raw.Links))
	for i, l := range raw.Links {
		links[i] = path.Clean(l)
	}
	return Agent{
		id:      id,
		name:    raw.Name,
		install: *raw.Install,
		bin:     path.Clean(*raw.Bin),
		env:     maps.Clone(raw.Env),
		links:   links,
		args:    slices.Clone(raw.Args),
		node:    raw.Node,
	}, nil
}

// loadAgents carga agents/, que puede no existir (spec catalogo, "Directorios
// de entidades ausentes"), y rechaza los identificadores de reserved, cada uno
// con su motivo.
func loadAgents(root string, reserved map[string]string) (map[ID]Agent, []Problem) {
	agents := map[ID]Agent{}
	_, problems := loadFlatEntities(root, AgentsDir, func(relFile string, data []byte, expectedID string) (ID, []Problem) {
		if reason, ok := reserved[expectedID]; ok {
			return ID{}, []Problem{{File: relFile, Field: "id", Message: fmt.Sprintf(
				"%q %s; un agente propio necesita otro identificador", expectedID, reason)}}
		}
		a, probs := parseAgent(relFile, data, expectedID)
		if len(probs) == 0 {
			agents[a.id] = a
		}
		return a.id, probs
	})
	return agents, problems
}
