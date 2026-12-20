package catalog

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// DotfilesHome es el home del usuario del workspace, donde mise despliega los
// dotfiles (contrato de la imagen, ADR-0013). Las rutas con ~ se expanden a él
// para comparar destinos.
const DotfilesHome = "/home/yoby"

// DotfileKind dice qué hace una entrada de [dotfiles] con su archivo (ADR-0016).
type DotfileKind string

const (
	// DotfileEdit edita parte del archivo: una entrada con block, line o merge.
	DotfileEdit DotfileKind = "edit"
	// DotfileReplace lo reemplaza por completo: una entrada con source o
	// content, la forma abreviada con solo el origen, o mode = "absent".
	DotfileReplace DotfileKind = "replace"
)

// Dotfile es una entrada de [dotfiles] del perfil que edita o reemplaza un
// archivo del home. Las que no hacen ninguna de las dos cosas (mode = "track",
// o solo permissions) no se representan.
type Dotfile struct {
	key    string
	target string
	kind   DotfileKind
	// removes indica una entrada con mode = "absent": un reemplazo que borra
	// el archivo en vez de desplegarlo.
	removes bool
}

// Key devuelve la clave tal como está escrita en profile/config.toml.
func (d Dotfile) Key() string { return d.key }

// Target devuelve el archivo afectado, con ~ expandido (NormalizeDotfileTarget).
// En una edición es la clave sin su último segmento, el identificador.
func (d Dotfile) Target() string { return d.target }

// DisplayTarget devuelve el archivo afectado como lo escribió el perfil.
func (d Dotfile) DisplayTarget() string {
	if d.kind == DotfileEdit {
		if i := strings.LastIndexByte(d.key, '/'); i > 0 {
			return d.key[:i]
		}
	}
	return d.key
}

// Kind dice si la entrada edita o reemplaza el archivo.
func (d Dotfile) Kind() DotfileKind { return d.kind }

// Deploys dice si la entrada escribe el archivo entero: un reemplazo que no
// es mode = "absent".
func (d Dotfile) Deploys() bool { return d.kind == DotfileReplace && !d.removes }

// NormalizeDotfileTarget expande ~ al home del workspace y limpia la ruta, para
// comparar destinos escritos de distintas formas.
func NormalizeDotfileTarget(p string) string {
	p = strings.TrimSpace(p)
	switch {
	case p == "~":
		p = DotfilesHome
	case strings.HasPrefix(p, "~/"):
		p = DotfilesHome + p[1:]
	}
	return path.Clean(p)
}

// parseDotfiles interpreta la tabla [dotfiles] de profile/config.toml con las
// reglas del ADR-0016. raw es el valor de la tabla en el documento.
func parseDotfiles(rel string, raw any) ([]Dotfile, []Problem) {
	table, ok := raw.(map[string]any)
	if !ok {
		return nil, []Problem{{File: rel, Field: "dotfiles", Message: "se esperaba una tabla [dotfiles]"}}
	}
	var out []Dotfile
	var problems []Problem
	for _, key := range slices.Sorted(maps.Keys(table)) {
		kind, removes, ok := dotfileKind(table[key])
		if !ok {
			continue
		}
		target := key
		if kind == DotfileEdit {
			// mise separa el archivo del identificador en la última "/": los dos
			// deben existir, y el archivo no puede ser el home ni la raíz.
			i := strings.LastIndexByte(key, '/')
			if i > 0 {
				target = key[:i]
			}
			if i <= 0 || i == len(key)-1 || isDotfileDir(NormalizeDotfileTarget(target)) {
				problems = append(problems, Problem{File: rel, Field: "dotfiles." + key, Message: fmt.Sprintf(
					"la edición %q debe tener la forma \"<archivo>/<identificador>\"", key)})
				continue
			}
		}
		out = append(out, Dotfile{key: key, target: NormalizeDotfileTarget(target), kind: kind, removes: removes})
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return out, nil
}

// isDotfileDir dice si un destino normalizado es el home o la raíz, que no son
// archivos que una edición pueda tocar.
func isDotfileDir(target string) bool {
	return target == DotfilesHome || target == "/" || target == "."
}

// dotfileKind clasifica el valor de una entrada. El segundo valor indica un
// reemplazo que borra el archivo (mode = "absent"); el tercero es false si la
// entrada no edita ni reemplaza el archivo.
func dotfileKind(v any) (DotfileKind, bool, bool) {
	entry, ok := v.(map[string]any)
	if !ok {
		// La forma abreviada: solo el origen.
		_, isString := v.(string)
		return DotfileReplace, false, isString
	}
	mode, _ := entry["mode"].(string)
	if mode == "track" {
		return "", false, false
	}
	_, block := entry["block"]
	_, line := entry["line"]
	merge, hasMerge := entry["merge"]
	if block || line || (hasMerge && merge != false) {
		return DotfileEdit, false, true
	}
	_, source := entry["source"]
	_, content := entry["content"]
	if mode == "absent" {
		return DotfileReplace, true, true
	}
	if source || content {
		return DotfileReplace, false, true
	}
	return "", false, false
}

// dotfileConflicts devuelve un problema por cada archivo que el perfil edita y
// reemplaza a la vez: mise no puede aplicar los dos (ADR-0016).
func dotfileConflicts(rel string, dotfiles []Dotfile) []Problem {
	replaced := map[string]Dotfile{}
	for _, d := range dotfiles {
		if d.kind == DotfileReplace {
			replaced[d.target] = d
		}
	}
	var problems []Problem
	reported := map[string]bool{}
	for _, d := range dotfiles {
		r, ok := replaced[d.target]
		if d.kind != DotfileEdit || !ok || reported[d.target] {
			continue
		}
		reported[d.target] = true
		problems = append(problems, Problem{File: rel, Field: "dotfiles", Message: fmt.Sprintf(
			"%s se reemplaza por completo (%q) y también se edita (%q); usa solo ediciones (block, line o merge) o solo el reemplazo",
			r.DisplayTarget(), r.key, d.key)})
	}
	return problems
}
