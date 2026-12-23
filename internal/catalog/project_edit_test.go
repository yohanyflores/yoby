package catalog

import (
	"errors"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

func mustLabels(t *testing.T, raw ...string) *[]Label {
	t.Helper()
	labels := []Label{}
	for _, r := range raw {
		l, err := ParseLabel(r)
		if err != nil {
			t.Fatal(err)
		}
		labels = append(labels, l)
	}
	return &labels
}

func mustIcon(t *testing.T, raw string) *Icon {
	t.Helper()
	i, err := ParseIcon(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &i
}

func TestEditProjectTOML(t *testing.T) {
	const repos = "\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/api.git\" # api\n\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\n"
	for name, c := range map[string]struct {
		before string
		edit   ProjectEdit
		after  string
	}{
		"agrega antes de la primera tabla": {
			"id = \"p\"\nidentities = [\"c\"] # las del cliente\n" + repos,
			ProjectEdit{Labels: mustLabels(t, "acme", "interno"), Icon: mustIcon(t, "rings:p")},
			"id = \"p\"\nidentities = [\"c\"] # las del cliente\nlabels = [\"acme\", \"interno\"]\nicon = \"rings:p\"\n" + repos,
		},
		"reemplaza y conserva el comentario de la línea": {
			"# Pagos\nlabels = [\"acme\"] # cliente\nid = \"p\"\n  icon = \"rings:p\"   # ícono\n" + repos,
			ProjectEdit{Labels: mustLabels(t, "globex"), Icon: mustIcon(t, "glass:p")},
			"# Pagos\nlabels = [\"globex\"] # cliente\nid = \"p\"\nicon = \"glass:p\" # ícono\n" + repos,
		},
		"quita las labels": {
			"id = \"p\"\nlabels = [\"acme\"]\nicon = \"rings:p\"\n" + repos,
			ProjectEdit{Labels: mustLabels(t)},
			"id = \"p\"\nicon = \"rings:p\"\n" + repos,
		},
		"quita las labels y deja su comentario": {
			"id = \"p\"\n  labels = [\"acme\"] # no perder\n" + repos,
			ProjectEdit{Labels: mustLabels(t)},
			"id = \"p\"\n# no perder\n" + repos,
		},
		"quita una lista vacía": {"id = \"p\"\nlabels = []\n", ProjectEdit{Labels: mustLabels(t)}, "id = \"p\"\n"},
		"saltos de Windows": {
			"id = \"p\"\r\nlabels = [\"acme\"]\r\n\r\n[[repositories]]\r\nurl = \"git@h:o/api.git\"\r\n",
			ProjectEdit{Labels: mustLabels(t, "globex"), Icon: mustIcon(t, "glass:p")},
			"id = \"p\"\r\nlabels = [\"globex\"]\r\nicon = \"glass:p\"\r\n\r\n[[repositories]]\r\nurl = \"git@h:o/api.git\"\r\n",
		},
		"reemplaza en la última línea, sin salto": {
			"id = \"p\"\nlabels = [\"acme\"]", ProjectEdit{Labels: mustLabels(t, "globex")}, "id = \"p\"\nlabels = [\"globex\"]",
		},
		"solo el ícono": {
			"id = \"p\"\nlabels = [\"acme\"]\n",
			ProjectEdit{Icon: mustIcon(t, "glass:p")},
			"id = \"p\"\nlabels = [\"acme\"]\nicon = \"glass:p\"\n",
		},
		"sin salto de línea final": {
			"id = \"p\"",
			ProjectEdit{Labels: mustLabels(t, "acme")},
			"id = \"p\"\nlabels = [\"acme\"]",
		},
		"identidades en varias líneas": {
			"id = \"p\"\nidentities = [\n  \"c\",\n]\n" + repos,
			ProjectEdit{Labels: mustLabels(t, "acme")},
			"id = \"p\"\nlabels = [\"acme\"]\nidentities = [\n  \"c\",\n]\n" + repos,
		},
		"sin id": {
			"# Pagos\n" + repos,
			ProjectEdit{Labels: mustLabels(t, "acme")},
			"labels = [\"acme\"]\n# Pagos\n" + repos,
		},
		"nada que quitar": {"id = \"p\"\n" + repos, ProjectEdit{Labels: mustLabels(t)}, "id = \"p\"\n" + repos},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := EditProjectTOML([]byte(c.before), c.edit)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.after {
				t.Errorf("quedó:\n%s\nesperaba:\n%s", got, c.after)
			}
		})
	}

	for name, before := range map[string]string{
		"labels en varias líneas":  "id = \"p\"\nlabels = [\n  \"acme\",\n]\n",
		"clave entre comillas":     "id = \"p\"\n\"labels\" = [\"acme\"]\n",
		"labels en varias, al fin": "id = \"p\"\nlabels = [ # clientes\n  \"acme\"]\n" + repos,
	} {
		t.Run(name, func(t *testing.T) {
			for _, edit := range []ProjectEdit{{Labels: mustLabels(t, "globex")}, {Labels: mustLabels(t)}} {
				if got, err := EditProjectTOML([]byte(before), edit); !errors.Is(err, ErrProjectEditUnsupported) {
					t.Errorf("error = %v, quedó:\n%s", err, got)
				}
			}
		})
	}
}

// Escribir una entidad puede reemplazar un archivo del usuario: un fallo a mitad
// no debe dejarlo cortado.
func TestPlanWriteEntityIsAtomic(t *testing.T) {
	p, err := PlanWriteEntityAndLocal("/catalogo", FileWrite{RelPath: "projects/p/project.toml", Content: "id = \"p\"\n"}, "", "", "editar p")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Steps {
		if w, ok := s.(plan.WriteFileStep); ok && !w.Atomic {
			t.Errorf("%s no es atómico", w.Path)
		}
	}
}

// Los estilos son los del módulo de DiceBear: quitar uno invalida catálogos.
func TestIconStyles(t *testing.T) {
	if len(iconStyles) != 69 {
		t.Errorf("hay %d estilos", len(iconStyles))
	}
	for _, s := range []string{"adventurer", "avataaars", "icons", "shapes", "toon-head", "weave"} {
		if _, err := ParseIcon(s + ":x"); err != nil {
			t.Error(err)
		}
	}
}
