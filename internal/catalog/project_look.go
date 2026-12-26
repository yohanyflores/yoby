package catalog

import (
	"fmt"
	"slices"
	"strings"
)

// Label agrupa proyectos, por ejemplo los de un cliente. Es del proyecto, y sus
// workspaces la heredan (ADR-0037).
type Label struct {
	value string
}

// ParseLabel valida que raw sea una label en kebab-case.
func ParseLabel(raw string) (Label, error) {
	if !isKebabCase(raw) {
		return Label{}, fmt.Errorf("la label %q no está en kebab-case (minúsculas, dígitos y guiones)", raw)
	}
	return Label{value: raw}, nil
}

func (l Label) String() string { return l.value }

// parseLabels valida la lista de un proyecto: cada label, y que no se repitan.
func parseLabels(raw []string) ([]Label, []error) {
	var labels []Label
	var errs []error
	for _, r := range raw {
		l, err := ParseLabel(r)
		switch {
		case err != nil:
			errs = append(errs, err)
		case slices.Contains(labels, l):
			errs = append(errs, fmt.Errorf("label repetida %q", r))
		default:
			labels = append(labels, l)
		}
	}
	return labels, errs
}

// Icon es el ícono de un proyecto o de un workspace: un estilo de DiceBear y la semilla que elige
// el dibujo (ADR-0037). El catálogo guarda la elección, no la imagen.
type Icon struct {
	style string
	seed  string
}

const defaultIconStyle = "shapes"

// iconStyles son los estilos de github.com/dicebear/styles/v11 v11.2.1. Se
// pueden agregar; quitar uno invalidaría catálogos que ya lo usan.
var iconStyles = []string{
	"adventurer-neutral", "adventurer", "avataaars-neutral", "avataaars", "bears", "big-ears-neutral",
	"big-ears", "big-smile", "blobs", "bottts-neutral", "bottts", "cameo", "cats", "clay",
	"constellation", "critters", "croodles-neutral", "croodles", "cutouts", "disco", "dogs", "dylan",
	"fun-emoji", "gaze-3d", "gaze", "glass", "glyphs", "icons", "identicon", "initial-face",
	"initials", "jonna-kids", "jonna", "landscape", "line-face", "loops", "lorelei-neutral",
	"lorelei", "marbles", "micah", "miniavs", "moods", "notionists-neutral", "notionists",
	"open-peeps", "patchwork", "personas", "pixel-art-neutral", "pixel-art", "pixelbot", "planets",
	"rings", "shadows", "shape-face", "shape-grid", "shapes", "skyline", "slice", "sprouts",
	"squircles", "stack", "stripes", "thumbs", "toon-head", "triangles", "voxel-art", "voxel-bot",
	"waves", "weave",
}

// IconStyles devuelve los estilos de ícono que admite el catálogo, en orden.
func IconStyles() []string { return slices.Clone(iconStyles) }

// DefaultIconStyle es el estilo del ícono de un proyecto que no declara uno.
func DefaultIconStyle() string { return defaultIconStyle }

// ParseIcon lee un ícono con la forma "<estilo>:<semilla>".
func ParseIcon(raw string) (Icon, error) {
	style, seed, ok := strings.Cut(raw, ":")
	if !ok {
		return Icon{}, fmt.Errorf("el ícono %q no tiene la forma <estilo>:<semilla>, como %s:pagos", raw, defaultIconStyle)
	}
	if !slices.Contains(iconStyles, style) {
		return Icon{}, fmt.Errorf("el estilo de ícono %q no se admite; los admitidos son %s", style, strings.Join(iconStyles, ", "))
	}
	if !isKebabCase(seed) {
		return Icon{}, fmt.Errorf("la semilla del ícono %q debe estar en kebab-case (minúsculas, dígitos y guiones)", seed)
	}
	return Icon{style: style, seed: seed}, nil
}

// Style devuelve el estilo de DiceBear del ícono.
func (i Icon) Style() string { return i.style }

// Seed devuelve la semilla del ícono.
func (i Icon) Seed() string { return i.seed }

func (i Icon) String() string { return i.style + ":" + i.seed }

// DefaultIcon es el ícono de un proyecto que no declara uno.
func DefaultIcon(project ID) Icon { return Icon{style: defaultIconStyle, seed: project.String()} }

// Labels devuelve una copia de las labels del proyecto, en el orden declarado.
func (p Project) Labels() []Label { return slices.Clone(p.labels) }

// Icon devuelve el ícono del proyecto, o el que le toca si no declara uno.
func (p Project) Icon() Icon {
	if p.icon == (Icon{}) {
		return DefaultIcon(p.id)
	}
	return p.icon
}

// DefaultWorkspaceIcon es el ícono de un workspace que no declara uno: el estilo
// del ícono de su proyecto con el identificador del workspace como semilla
// (ADR-0042).
func DefaultWorkspaceIcon(workspace ID, project Project) Icon {
	return Icon{style: project.Icon().Style(), seed: workspace.String()}
}

// Icon devuelve el ícono del workspace: el declarado, o el que le toca según su
// proyecto. project debe ser el proyecto del workspace.
func (w Workspace) Icon(project Project) Icon {
	if w.icon == (Icon{}) {
		return DefaultWorkspaceIcon(w.id, project)
	}
	return w.icon
}

// DeclaredIcon devuelve el ícono que declara el archivo del workspace, y false
// si no declara ninguno.
func (w Workspace) DeclaredIcon() (Icon, bool) { return w.icon, w.icon != (Icon{}) }
