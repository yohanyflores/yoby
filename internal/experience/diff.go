package experience

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// ToolName lleva una clave de [tools] a su nombre según el ADR-0014.
func ToolName(key string) string {
	name, _, _ := strings.Cut(key, "[")
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToLower(strings.TrimSpace(name))
}

// ParseToolVersions lee las versiones fijadas, por nombre de herramienta.
// Pueden existir varias entradas para una misma herramienta.
func ParseToolVersions(data []byte) (map[string][]string, error) {
	var lock struct {
		Tools map[string][]struct {
			Version string `toml:"version"`
		} `toml:"tools"`
	}
	if err := toml.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("lockfile de la experiencia inválido: %w", err)
	}
	versions := make(map[string][]string, len(lock.Tools))
	for key, entries := range lock.Tools {
		name := ToolName(key)
		for _, entry := range entries {
			if entry.Version == "" {
				return nil, fmt.Errorf("falta la versión de %q en el lockfile de la experiencia", key)
			}
			versions[name] = append(versions[name], entry.Version)
		}
	}
	for name, list := range versions {
		slices.Sort(list)
		versions[name] = slices.Compact(list)
	}
	return versions, nil
}

// Metadata resume lo que se pudo leer de una imagen. Una lista de herramientas
// o un mapa de versiones nil indica que no se pudo leer esa fuente.
type Metadata struct {
	Contract string
	Tools    []string
	Versions map[string][]string
}

type Tool struct {
	Name     string   `json:"name"`
	Versions []string `json:"versions,omitempty"`
}

type VersionChange struct {
	Name   string   `json:"name"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// Diff es la comparación de dos experiencias, con la información desconocida
// explícita para distinguirla de una comparación sin cambios.
type Diff struct {
	ContractBefore           string          `json:"contract_before,omitempty"`
	ContractAfter            string          `json:"contract_after,omitempty"`
	ContractChanged          bool            `json:"contract_changed"`
	SourceToolsKnown         bool            `json:"source_tools_known"`
	SourceVersionsKnown      bool            `json:"source_versions_known"`
	DestinationVersionsKnown bool            `json:"destination_versions_known"`
	Added                    []Tool          `json:"added,omitempty"`
	Removed                  []Tool          `json:"removed,omitempty"`
	Changed                  []VersionChange `json:"changed,omitempty"`
}

// Compare calcula el diff a partir de las etiquetas y las versiones observadas.
func Compare(before, after Metadata) Diff {
	result := Diff{
		ContractBefore: before.Contract, ContractAfter: after.Contract,
		ContractChanged:  before.Contract != "" && after.Contract != "" && before.Contract != after.Contract,
		SourceToolsKnown: before.Tools != nil, SourceVersionsKnown: before.Versions != nil,
		DestinationVersionsKnown: after.Versions != nil,
	}
	if before.Tools == nil || after.Tools == nil {
		return result
	}
	oldTools := toolNames(before.Tools)
	newTools := toolNames(after.Tools)
	for _, name := range slices.Sorted(maps.Keys(newTools)) {
		newVersions := after.Versions[name]
		if !oldTools[name] {
			result.Added = append(result.Added, Tool{Name: name, Versions: newVersions})
			continue
		}
		oldVersions := before.Versions[name]
		if len(oldVersions) > 0 && len(newVersions) > 0 && !slices.Equal(oldVersions, newVersions) {
			result.Changed = append(result.Changed, VersionChange{Name: name, Before: oldVersions, After: newVersions})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(oldTools)) {
		if !newTools[name] {
			result.Removed = append(result.Removed, Tool{Name: name, Versions: before.Versions[name]})
		}
	}
	return result
}

func toolNames(keys []string) map[string]bool {
	names := make(map[string]bool, len(keys))
	for _, key := range keys {
		if name := ToolName(key); name != "" {
			names[name] = true
		}
	}
	return names
}
