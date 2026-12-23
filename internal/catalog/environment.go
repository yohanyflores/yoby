package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// ProfileYobyFile es el archivo del perfil con los ajustes que lee yoby y no
// mise (ADR-0026). No es un archivo fuente de los dotfiles.
const ProfileYobyFile = "yoby.toml"

// PersistLevel es el nivel de una carpeta persistente del perfil (ADR-0026 y
// ADR-0032).
type PersistLevel string

const (
	// PersistUser guarda la carpeta en <raíz>/user/home/, compartida entre los
	// workspaces del usuario en el target.
	PersistUser PersistLevel = "user"
	// PersistIdentity la guarda en <raíz>/user/identity-home/<perfil>/,
	// compartida entre los workspaces de un perfil de identidad en el target.
	PersistIdentity PersistLevel = "identity"
	// PersistWorkspace la guarda en <raíz>/workspaces/<id>/home/, propia del
	// workspace.
	PersistWorkspace PersistLevel = "workspace"
)

// persistLevels son los niveles admitidos, como los nombran los errores.
var persistLevels = []PersistLevel{PersistUser, PersistIdentity, PersistWorkspace}

func persistLevelNames() string {
	names := make([]string, len(persistLevels))
	for i, l := range persistLevels {
		names[i] = string(l)
	}
	return strings.Join(names, ", ")
}

// PersistBases son las bases del home bajo las que el perfil puede declarar
// carpetas persistentes, como rutas relativas al home (ADR-0026).
var PersistBases = []string{".config", ".local/share", ".local/state", ".cache"}

// reservedPersistDirs son las carpetas del home que yoby ya monta o usa en el
// contenedor, relativas al home, con el motivo.
var reservedPersistDirs = map[string]string{
	".config/mise":      "la usa yoby para el perfil de mise",
	".local/share/mise": "la usa yoby para las instalaciones de mise",
	".local/share/yoby": "la usa yoby",
	".local/state/yoby": "la usa yoby",
}

// PersistDir es una carpeta del home que debe sobrevivir a recrear el
// contenedor, con su nivel. Es válida por construcción: ~/<base>/<nombre>, con
// una base de PersistBases y un nombre de un solo componente.
type PersistDir struct {
	base  string
	name  string
	level PersistLevel
}

// Path devuelve la carpeta como la escribe el perfil: ~/<base>/<nombre>.
func (d PersistDir) Path() string { return "~/" + d.HomeRel() }

// HomeRel devuelve la carpeta relativa al home, con barras.
func (d PersistDir) HomeRel() string { return d.base + "/" + d.name }

// Base devuelve la base de la carpeta, relativa al home (por ejemplo, .local/share).
func (d PersistDir) Base() string { return d.base }

// Level devuelve el nivel de la carpeta.
func (d PersistDir) Level() PersistLevel { return d.level }

// ContainerPath devuelve la carpeta en el home del contenedor.
func (d PersistDir) ContainerPath() string { return DotfilesHome + "/" + d.HomeRel() }

// ParsePersistDir convierte una carpeta escrita como ~/<base>/<nombre> y su
// nivel en un PersistDir válido.
func ParsePersistDir(raw, level string) (PersistDir, error) {
	base, name, err := splitPersistPath(raw)
	if err != nil {
		return PersistDir{}, err
	}
	if why, ok := reservedPersistDirs[base+"/"+name]; ok {
		return PersistDir{}, fmt.Errorf("la carpeta %q no puede persistirse: %s", raw, why)
	}
	if !slices.Contains(persistLevels, PersistLevel(level)) {
		return PersistDir{}, fmt.Errorf("nivel %q desconocido para la carpeta %q (niveles admitidos: %s)", level, raw, persistLevelNames())
	}
	return PersistDir{base: base, name: name, level: PersistLevel(level)}, nil
}

func splitPersistPath(raw string) (base, name string, err error) {
	invalid := func() error {
		bases := make([]string, len(PersistBases))
		for i, b := range PersistBases {
			bases[i] = "~/" + b
		}
		return fmt.Errorf("la carpeta %q debe escribirse como ~/<base>/<nombre>, con <base> entre %s y <nombre> de un solo componente", raw, strings.Join(bases, ", "))
	}
	rest, ok := strings.CutPrefix(raw, "~/")
	if !ok {
		return "", "", invalid()
	}
	for _, b := range PersistBases {
		n, ok := strings.CutPrefix(rest, b+"/")
		if !ok {
			continue
		}
		if n == "" || n == "." || n == ".." || strings.Contains(n, "/") || hasControl(n) {
			return "", "", invalid()
		}
		return b, n, nil
	}
	return "", "", invalid()
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

// rawProfileYoby recibe los niveles sin tipo, para que un valor que no es
// texto se informe con su carpeta en vez de con el error genérico del
// decodificador.
type rawProfileYoby struct {
	Persist map[string]any `toml:"persist"`
}

// loadProfileYoby lee profile/yoby.toml, si existe, y devuelve sus carpetas
// persistentes ordenadas por ruta. Solo lee un archivo regular: el recorrido
// del perfil ya denuncia un enlace simbólico, y otro tipo (una FIFO, una
// carpeta) podría bloquear la lectura.
func loadProfileYoby(root string) ([]PersistDir, []Problem) {
	rel := ProfileDir + "/" + ProfileYobyFile
	path := filepath.Join(root, ProfileDir, ProfileYobyFile)
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: rel, Message: err.Error()}}
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, nil
	case !info.Mode().IsRegular():
		return nil, []Problem{{File: rel, Message: "debe ser un archivo regular"}}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Problem{{File: rel, Message: err.Error()}}
	}
	var raw rawProfileYoby
	if probs := decodeStrictTOML(rel, data, &raw); len(probs) > 0 {
		return nil, probs
	}
	var dirs []PersistDir
	var problems []Problem
	for _, key := range slices.Sorted(maps.Keys(raw.Persist)) {
		level, ok := raw.Persist[key].(string)
		if !ok {
			problems = append(problems, Problem{File: rel, Field: "persist", Message: fmt.Sprintf(
				"el nivel de la carpeta %q debe ser un texto (niveles admitidos: %s)", key, persistLevelNames())})
			continue
		}
		d, err := ParsePersistDir(key, level)
		if err != nil {
			problems = append(problems, Problem{File: rel, Field: "persist", Message: err.Error()})
			continue
		}
		dirs = append(dirs, d)
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return dirs, nil
}

// GitIdentity es la identidad de git de un perfil de identidad: nombre y
// correo, no vacíos y sin caracteres de control (ADR-0027).
type GitIdentity struct {
	name  string
	email string
}

// Name devuelve el nombre de la identidad.
func (g GitIdentity) Name() string { return g.name }

// Email devuelve el correo de la identidad.
func (g GitIdentity) Email() string { return g.email }

// IsZero dice si no hay identidad.
func (g GitIdentity) IsZero() bool { return g.name == "" && g.email == "" }

// ParseGitIdentity valida un nombre y un correo de git: no vacíos y sin
// caracteres de control.
func ParseGitIdentity(name, email string) (GitIdentity, error) {
	g, problems := parseIdentityGit("", &rawGitIdentity{Name: name, Email: email})
	if len(problems) > 0 {
		msgs := make([]string, len(problems))
		for i, p := range problems {
			msgs[i] = p.Message
		}
		return GitIdentity{}, errors.New(strings.Join(msgs, "; "))
	}
	return g, nil
}

// rawGitIdentity recibe los valores sin tipo, para que un valor que no es
// texto se informe con su campo (git.name, git.email).
type rawGitIdentity struct {
	Name  any `toml:"name"`
	Email any `toml:"email"`
}

// parseIdentityGit valida la tabla [git] de un perfil de identidad.
func parseIdentityGit(rel string, raw *rawGitIdentity) (GitIdentity, []Problem) {
	if raw == nil {
		return GitIdentity{}, nil
	}
	var problems []Problem
	fields := []struct {
		name  string
		value any
	}{{"name", raw.Name}, {"email", raw.Email}}
	values := make([]string, len(fields))
	for i, f := range fields {
		field := "git." + f.name
		if f.value == nil {
			problems = append(problems, Problem{File: rel, Field: field, Message: "falta el campo obligatorio " + field})
			continue
		}
		value, ok := f.value.(string)
		switch {
		case !ok:
			problems = append(problems, Problem{File: rel, Field: field, Message: field + " debe ser un texto"})
		case strings.TrimSpace(value) == "":
			problems = append(problems, Problem{File: rel, Field: field, Message: field + " no puede estar vacío"})
		case hasControl(value):
			problems = append(problems, Problem{File: rel, Field: field, Message: field + " no puede tener caracteres de control"})
		}
		values[i] = value
	}
	if len(problems) > 0 {
		return GitIdentity{}, problems
	}
	return GitIdentity{name: values[0], email: values[1]}, nil
}
