package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/pelletier/go-toml/v2"
)

// Nombres de los archivos de mise del catálogo (ADR-0014).
const (
	ProjectMiseFile = "mise.toml"
	ProfileDir      = "profile"
	ProfileMiseFile = "config.toml"
	MiseLockFile    = "mise.lock"
)

// MiseFile es un archivo en formato mise del catálogo, ya validado como TOML.
// Su valor cero representa un archivo que no existe.
type MiseFile struct {
	exists  bool
	content []byte
	tools   []string
}

// Exists indica si el archivo existe en el catálogo.
func (f MiseFile) Exists() bool { return f.exists }

// Content devuelve una copia del contenido exacto del archivo.
func (f MiseFile) Content() []byte { return bytes.Clone(f.content) }

// Tools devuelve las claves de su tabla [tools] tal como están escritas, en
// orden alfabético. En un lockfile son las claves de sus [[tools.<clave>]].
func (f MiseFile) Tools() []string { return slices.Clone(f.tools) }

// MiseLayer es una capa de mise del catálogo: la configuración (mise.toml del
// proyecto o config.toml del perfil) y su lockfile. yoby no interpreta nada
// más de esos archivos que las claves de [tools].
type MiseLayer struct {
	configPath string
	lockPath   string
	config     MiseFile
	lock       MiseFile
}

// ConfigPath devuelve la ruta de la configuración relativa al catálogo, exista o no.
func (l MiseLayer) ConfigPath() string { return l.configPath }

// LockPath devuelve la ruta del lockfile relativa al catálogo, exista o no.
func (l MiseLayer) LockPath() string { return l.lockPath }

// Config devuelve la configuración de la capa.
func (l MiseLayer) Config() MiseFile { return l.config }

// Lock devuelve el lockfile de la capa.
func (l MiseLayer) Lock() MiseFile { return l.lock }

// DeclaresTools indica si la configuración existe y declara alguna herramienta.
func (l MiseLayer) DeclaresTools() bool { return len(l.config.tools) > 0 }

// Profile es el perfil del usuario en el catálogo (profile/).
type Profile struct {
	mise     MiseLayer
	dotfiles []Dotfile
	persist  []PersistDir
}

// Persist devuelve las carpetas persistentes de profile/yoby.toml, ordenadas
// por ruta (ADR-0026).
func (p Profile) Persist() []PersistDir { return slices.Clone(p.persist) }

// Mise devuelve la capa de mise del perfil (profile/config.toml y profile/mise.lock).
func (p Profile) Mise() MiseLayer { return p.mise }

// Dotfiles devuelve las entradas de [dotfiles] de profile/config.toml que
// editan o reemplazan un archivo del home, ordenadas por clave (ADR-0016).
func (p Profile) Dotfiles() []Dotfile { return slices.Clone(p.dotfiles) }

// Rutas de la configuración de zellij en el home del workspace (ADR-0025).
const (
	ZellijConfigDir  = DotfilesHome + "/.config/zellij"
	ZellijConfigFile = ZellijConfigDir + "/config.kdl"
)

// DeploysZellijConfig dice si el perfil despliega su propia configuración de
// zellij: una entrada que escribe ~/.config/zellij/config.kdl o la carpeta
// ~/.config/zellij entera. Un borrado (mode = "absent") o una edición parcial
// no cuentan (ADR-0025).
func (p Profile) DeploysZellijConfig() bool {
	for _, d := range p.dotfiles {
		if d.Deploys() && (d.target == ZellijConfigFile || d.target == ZellijConfigDir) {
			return true
		}
	}
	return false
}

func emptyProjectMise(projectDir string) MiseLayer {
	return MiseLayer{
		configPath: projectDir + "/" + ProjectMiseFile,
		lockPath:   projectDir + "/" + MiseLockFile,
	}
}

func emptyProfileMise() MiseLayer {
	return MiseLayer{
		configPath: ProfileDir + "/" + ProfileMiseFile,
		lockPath:   ProfileDir + "/" + MiseLockFile,
	}
}

// loadMiseLayer lee la configuración y el lockfile de una capa, si existen.
// relConfig y relLock son relativos a root, con barras.
func loadMiseLayer(root string, layer MiseLayer) (MiseLayer, []Problem) {
	var problems []Problem
	var probs []Problem
	layer.config, probs = loadMiseFile(root, layer.configPath, false)
	problems = append(problems, probs...)
	layer.lock, probs = loadMiseFile(root, layer.lockPath, true)
	problems = append(problems, probs...)
	return layer, problems
}

func loadMiseFile(root, rel string, isLock bool) (MiseFile, []Problem) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return MiseFile{}, nil
		}
		return MiseFile{}, []Problem{{File: rel, Message: err.Error()}}
	}
	tools, probs := parseMiseTools(rel, data, isLock)
	if len(probs) > 0 {
		return MiseFile{}, probs
	}
	return MiseFile{exists: true, content: data, tools: tools}, nil
}

// parseMiseTools valida que data sea TOML y devuelve las claves de [tools]. No
// rechaza campos desconocidos: los archivos de mise son la excepción a
// "Campos desconocidos" (spec catalogo).
func parseMiseTools(rel string, data []byte, isLock bool) ([]string, []Problem) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		var decodeErr *toml.DecodeError
		if errors.As(err, &decodeErr) {
			line, _ := decodeErr.Position()
			return nil, []Problem{{File: rel, Line: line, Message: "no es TOML válido: " + decodeErr.Error()}}
		}
		return nil, []Problem{{File: rel, Message: "no es TOML válido: " + err.Error()}}
	}
	raw, ok := doc["tools"]
	if !ok {
		return nil, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		what := "una tabla [tools]"
		if isLock {
			what = "tablas [[tools.<herramienta>]]"
		}
		return nil, []Problem{{File: rel, Field: "tools", Message: fmt.Sprintf("se esperaba %s", what)}}
	}
	tools := make([]string, 0, len(table))
	for k := range table {
		tools = append(tools, k)
	}
	slices.Sort(tools)
	return tools, nil
}

// loadProfile valida profile/: rechaza enlaces simbólicos dentro de él y lee
// su capa de mise.
func loadProfile(root string) (Profile, []Problem) {
	layer := emptyProfileMise()
	full := filepath.Join(root, ProfileDir)
	info, err := os.Lstat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Profile{mise: layer}, nil
		}
		return Profile{mise: layer}, []Problem{{File: ProfileDir, Message: err.Error()}}
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return Profile{mise: layer}, []Problem{{File: ProfileDir, Message: "el perfil no puede ser un enlace simbólico"}}
	}
	if !info.IsDir() {
		return Profile{mise: layer}, []Problem{{File: ProfileDir, Message: "se esperaba un directorio"}}
	}

	var problems []Problem
	walkErr := filepath.WalkDir(full, func(path string, d fs.DirEntry, err error) error {
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if err != nil {
			problems = append(problems, Problem{File: rel, Message: err.Error()})
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			problems = append(problems, Problem{File: rel, Message: "los enlaces simbólicos no están permitidos en el perfil"})
		}
		return nil
	})
	if walkErr != nil {
		problems = append(problems, Problem{File: ProfileDir, Message: walkErr.Error()})
	}

	layer, probs := loadMiseLayer(root, layer)
	problems = append(problems, probs...)
	dotfiles, probs := loadProfileDotfiles(layer)
	problems = append(problems, probs...)
	persist, probs := loadProfileYoby(root)
	problems = append(problems, probs...)
	return Profile{mise: layer, dotfiles: dotfiles, persist: persist}, problems
}

// loadProfileDotfiles interpreta el [dotfiles] de profile/config.toml y
// rechaza un archivo que el perfil edita y reemplaza a la vez (spec capas,
// "Dotfiles del perfil sin choques entre sí").
func loadProfileDotfiles(layer MiseLayer) ([]Dotfile, []Problem) {
	if !layer.config.exists {
		return nil, nil
	}
	var doc map[string]any
	if err := toml.Unmarshal(layer.config.content, &doc); err != nil {
		// loadMiseFile ya lo informó.
		return nil, nil
	}
	raw, ok := doc["dotfiles"]
	if !ok {
		return nil, nil
	}
	dotfiles, problems := parseDotfiles(layer.configPath, raw)
	if len(problems) > 0 {
		return nil, problems
	}
	if problems := dotfileConflicts(layer.configPath, dotfiles); len(problems) > 0 {
		return nil, problems
	}
	return dotfiles, nil
}
