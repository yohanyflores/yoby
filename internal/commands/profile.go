package commands

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// ProfileShowResult es el resultado de `yoby profile show`: el perfil del
// usuario en el catálogo, sin conectarse a ningún target.
type ProfileShowResult struct {
	ConfigPath string `json:"config_path"`
	// ConfigExists dice si existe profile/config.toml: sin él, `yoby profile
	// lock` no tiene qué fijar.
	ConfigExists bool               `json:"config_exists"`
	Tools        []ProjectTool      `json:"tools"`
	Lock         ProjectLockState   `json:"lock"`
	Dotfiles     []ProfileDotfile   `json:"dotfiles"`
	Persist      []ProfilePersisted `json:"persist"`
}

// ProfileDotfile es un archivo del home que el perfil edita o reemplaza.
type ProfileDotfile struct {
	// Target es el archivo como lo escribió el perfil.
	Target string              `json:"target"`
	Kind   catalog.DotfileKind `json:"kind"`
}

// ProfilePersisted es una carpeta persistente de profile/yoby.toml.
type ProfilePersisted struct {
	Path  string               `json:"path"`
	Level catalog.PersistLevel `json:"level"`
}

// Text devuelve la representación legible del resultado.
func (r ProfileShowResult) Text() string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	// Sin nada, lo dice primero; el estado de los archivos va igual.
	empty := !r.ConfigExists && !r.Lock.Exists && len(r.Tools) == 0 && len(r.Dotfiles) == 0 && len(r.Persist) == 0
	if empty {
		fmt.Fprintln(w, "El perfil no declara herramientas, dotfiles ni carpetas persistentes.")
	}
	config := "existe"
	if !r.ConfigExists {
		config = "no existe"
	}
	fmt.Fprintf(w, "Configuración de mise %s: %s\n", r.ConfigPath, config)
	state := "completo"
	switch {
	case !r.Lock.Exists && len(r.Tools) == 0:
		state = "no existe; no hace falta, no hay herramientas"
	case !r.Lock.Exists:
		state = "no existe"
	case !r.Lock.Complete:
		state = "incompleto"
	case len(r.Tools) == 0:
		state = "sobra: no hay herramientas"
	}
	fmt.Fprintf(w, "Lockfile %s: %s\n", r.Lock.Path, state)
	if empty {
		_ = w.Flush()
		return strings.TrimRight(b.String(), "\n")
	}
	if len(r.Tools) == 0 {
		fmt.Fprintln(w, "Herramientas: ninguna")
	} else {
		fmt.Fprintln(w, "Herramientas")
		for _, t := range r.Tools {
			fixed := "sin fijar"
			if t.InLock {
				fixed = "fijada"
			}
			fmt.Fprintf(w, "  %s\t%s\n", t.Name, fixed)
		}
	}
	if len(r.Dotfiles) == 0 {
		fmt.Fprintln(w, "Dotfiles: ninguno")
	} else {
		fmt.Fprintln(w, "Dotfiles")
		for _, d := range r.Dotfiles {
			kind := "lo reemplaza"
			if d.Kind == catalog.DotfileEdit {
				kind = "lo edita"
			}
			fmt.Fprintf(w, "  %s\t%s\n", d.Target, kind)
		}
	}
	if len(r.Persist) == 0 {
		fmt.Fprintln(w, "Carpetas persistentes: ninguna")
	} else {
		fmt.Fprintln(w, "Carpetas persistentes")
		for _, p := range r.Persist {
			fmt.Fprintf(w, "  %s\t%s\n", p.Path, p.Level)
		}
	}
	_ = w.Flush()
	return strings.TrimRight(b.String(), "\n")
}

// ProfileShow muestra el perfil del catálogo sin conectarse a ningún target,
// sin ejecutar Docker y sin modificar nada.
func ProfileShow() (ProfileShowResult, error) {
	return withDefaultPaths(func(catalogDir, _ string) (ProfileShowResult, error) {
		return profileShowAt(catalogDir)
	})
}

func profileShowAt(catalogDir string) (ProfileShowResult, error) {
	cat, err := loadValidCatalog(catalogDir)
	if err != nil {
		return ProfileShowResult{}, err
	}
	profile := cat.Profile()
	layer := profile.Mise()
	res := ProfileShowResult{
		ConfigPath:   layer.ConfigPath(),
		ConfigExists: layer.Config().Exists(),
		Tools:        toolsInLock(layer),
		Lock:         lockState(layer),
		Dotfiles:     []ProfileDotfile{},
		Persist:      []ProfilePersisted{},
	}
	// Un archivo con varias ediciones sale una vez.
	seen := map[string]bool{}
	for _, d := range profile.Dotfiles() {
		if seen[d.Target()] {
			continue
		}
		seen[d.Target()] = true
		res.Dotfiles = append(res.Dotfiles, ProfileDotfile{Target: d.DisplayTarget(), Kind: d.Kind()})
	}
	for _, p := range profile.Persist() {
		res.Persist = append(res.Persist, ProfilePersisted{Path: p.Path(), Level: p.Level()})
	}
	return res, nil
}
