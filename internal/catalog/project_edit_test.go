package catalog

import (
	"errors"
	"strings"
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

func mustRepos(t *testing.T, pairs ...string) *[]Repository {
	t.Helper()
	repos := []Repository{}
	for i := 0; i < len(pairs); i += 2 {
		r, err := ParseRepository(pairs[i], pairs[i+1])
		if err != nil {
			t.Fatal(err)
		}
		repos = append(repos, r)
	}
	return &repos
}

func mustIDs(t *testing.T, raw ...string) *[]ID {
	t.Helper()
	ids := []ID{}
	for _, r := range raw {
		id, err := ParseID(r)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return &ids
}

func TestEditProjectTOMLIdentitiesAndRepos(t *testing.T) {
	const head = "# Pagos\nid = \"p\"\nidentities = [\"c\"] # las del cliente\nlabels = [\"acme\"]\n"
	const repos = "\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/api.git\"\n\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\nname = \"kit\"\n"
	for name, c := range map[string]struct {
		before string
		edit   ProjectEdit
		after  string
		lost   bool
	}{
		"cambia las identidades y conserva el comentario": {
			head + repos, ProjectEdit{Identities: mustIDs(t, "personal", "c")},
			"# Pagos\nid = \"p\"\nidentities = [\"personal\", \"c\"] # las del cliente\nlabels = [\"acme\"]\n" + repos, false,
		},
		"primera identidad": {
			"id = \"p\"\nlabels = [\"acme\"]\n" + repos, ProjectEdit{Identities: mustIDs(t, "c")},
			"id = \"p\"\nlabels = [\"acme\"]\nidentities = [\"c\"]\n" + repos, false,
		},
		"reemplaza los repositorios y conserva el comentario de antes": {
			head + repos, ProjectEdit{Repositories: mustRepos(t, "kit", "git@h:o/sdk.git", "", "git@h:o/web.git")},
			head + "\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\nname = \"kit\"\n\n[[repositories]]\nurl = \"git@h:o/web.git\"\n", false,
		},
		"un nombre igual al deducido no se escribe": {
			head + repos, ProjectEdit{Repositories: mustRepos(t, "sdk", "git@h:o/sdk.git")},
			head + "\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\n", false,
		},
		"avisa de los comentarios que se pierden": {
			head + "\n[[repositories]] # principal\nurl = \"git@h:o/api.git\"\n# otro\n", ProjectEdit{Repositories: mustRepos(t, "", "git@h:o/api.git")},
			head + "\n[[repositories]]\nurl = \"git@h:o/api.git\"\n", true,
		},
		"un # dentro de la URL no es un comentario": {
			head + "\n[[repositories]]\nurl = \"https://h/o/a#b.git\"\n", ProjectEdit{Repositories: mustRepos(t, "", "git@h:o/api.git")},
			head + "\n[[repositories]]\nurl = \"git@h:o/api.git\"\n", false,
		},
		"quita los repositorios": {
			head + repos, ProjectEdit{Repositories: mustRepos(t)},
			head + "\n# El principal va primero.\n", false,
		},
		"quita los repositorios sin dejar líneas en blanco": {
			head + "\n[[repositories]]\nurl = \"git@h:o/api.git\"\n", ProjectEdit{Repositories: mustRepos(t)}, head, false,
		},
		"primeros repositorios": {
			"id = \"p\"", ProjectEdit{Repositories: mustRepos(t, "", "git@h:o/api.git", "", "git@h:o/sdk.git")},
			"id = \"p\"\n\n[[repositories]]\nurl = \"git@h:o/api.git\"\n\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\n", false,
		},
		"saltos de Windows": {
			"id = \"p\"\r\n\r\n[[repositories]]\r\nurl = \"git@h:o/api.git\"\r\n", ProjectEdit{Repositories: mustRepos(t, "", "git@h:o/web.git"), Identities: mustIDs(t, "c")},
			"id = \"p\"\r\nidentities = [\"c\"]\r\n\r\n[[repositories]]\r\nurl = \"git@h:o/web.git\"\r\n", false,
		},
		"todo junto": {
			head + repos, ProjectEdit{Labels: mustLabels(t, "globex"), Icon: mustIcon(t, "glass:p"), Identities: mustIDs(t), Repositories: mustRepos(t, "", "git@h:o/api.git")},
			"# Pagos\nid = \"p\"\n# las del cliente\nlabels = [\"globex\"]\nicon = \"glass:p\"\n\n# El principal va primero.\n[[repositories]]\nurl = \"git@h:o/api.git\"\n", false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, lost, err := EditProjectTOMLReport([]byte(c.before), c.edit)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.after || lost != c.lost {
				t.Errorf("quedó (comentarios perdidos: %v):\n%s\nesperaba (%v):\n%s", lost, got, c.lost, c.after)
			}
		})
	}

	for name, before := range map[string]string{
		"repositorios en línea": "id = \"p\"\nrepositories = [{url = \"git@h:o/api.git\"}]\n",
		"otra tabla en medio":   "id = \"p\"\n[[repositories]]\nurl = \"git@h:o/api.git\"\n[x]\na = 1\n[[repositories]]\nurl = \"git@h:o/sdk.git\"\n",
		"identidades en varias": "id = \"p\"\nidentities = [\n  \"c\",\n]\n",
	} {
		t.Run(name, func(t *testing.T) {
			edit := ProjectEdit{Repositories: mustRepos(t, "", "git@h:o/web.git")}
			if strings.Contains(name, "identidades") {
				edit = ProjectEdit{Identities: mustIDs(t, "d")}
			}
			if got, err := EditProjectTOML([]byte(before), edit); !errors.Is(err, ErrProjectEditUnsupported) {
				t.Errorf("error = %v, quedó:\n%s", err, got)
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
