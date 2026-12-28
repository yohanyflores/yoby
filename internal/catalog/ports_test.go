package catalog

import (
	"errors"
	"strings"
	"testing"
)

func portsCatalog(t *testing.T, files map[string]string) (Catalog, error) {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		"yoby.toml":                  "format = 1\n",
		"identities/personal.toml":   "",
		"targets/dev-01.toml":        "",
		"projects/demo/project.toml": "identities = [\"personal\"]\n",
		"workspaces/api.toml":        "project = \"demo\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n",
	}
	for k, v := range files {
		base[k] = v
	}
	writeCatalogFiles(t, root, base)
	return Load(root)
}

// El workspace gana campo por campo; on_appear queda en notify si nadie lo
// declara, y cada campo dice de dónde sale.
func TestEffectivePorts(t *testing.T) {
	cat, err := portsCatalog(t, map[string]string{
		"projects/demo/ports.toml": "[ports.5173]\nlabel = \"web\"\non_appear = \"open\"\n\n[ports.8000]\nlabel = \"api\"\n",
		"workspaces/api.toml":      "project = \"demo\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n\n[ports.5173]\nlocal = 9000\n\n[ports.3000]\non_appear = \"ignore\"\n\n[ports.6006]\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	p, w := cat.Projects()[mustParseID(t, "demo")], cat.Workspaces()[mustParseID(t, "api")]
	got := EffectivePorts(p, w)
	if len(got) != 4 || got[0].Port != 3000 || got[1].Port != 5173 || got[2].Port != 6006 || got[3].Port != 8000 {
		t.Fatalf("puertos = %+v", got)
	}
	web := got[1]
	if web.Label != "web" || web.LabelFrom != PortFromProject || web.Local != 9000 || web.LocalFrom != PortFromWorkspace ||
		web.OnAppear != OnAppearOpen || web.OnAppearFrom != PortFromProject || web.Workspace != (PortSettings{Local: 9000}) {
		t.Errorf("5173 = %+v", web)
	}
	if got[0].OnAppear != OnAppearIgnore || got[0].OnAppearFrom != PortFromWorkspace {
		t.Errorf("3000 = %+v", got[0])
	}
	// Una tabla vacía define el puerto en el workspace.
	if e := got[2]; !e.Declared || !e.InWorkspace || !e.Workspace.Empty() {
		t.Errorf("6006 = %+v", e)
	}
	if e := got[3]; e.OnAppear != OnAppearNotify || e.OnAppearFrom != PortFromDefault || e.Local != 0 || !e.Declared || e.InWorkspace {
		t.Errorf("8000 = %+v", e)
	}
	if e := EffectivePortOf(p, w, 1234); e.OnAppear != OnAppearNotify || e.Label != "" || e.Declared {
		t.Errorf("sin declarar = %+v", e)
	}
}

func TestPortsInvalid(t *testing.T) {
	cases := []struct {
		name, file, content, field string
	}{
		{"on_appear", "projects/demo/ports.toml", "[ports.5173]\non_appear = \"siempre\"\n", "ports.5173.on_appear"},
		{"puerto", "projects/demo/ports.toml", "[ports.70000]\nlabel = \"x\"\n", "ports.70000"},
		{"local", "projects/demo/ports.toml", "[ports.5173]\nlocal = 0\n", "ports.5173.local"},
		{"nombre largo", "projects/demo/ports.toml", "[ports.5173]\nlabel = \"" + strings.Repeat("x", 41) + "\"\n", "ports.5173.label"},
		{"nombre con control", "projects/demo/ports.toml", "[ports.5173]\nlabel = \"a\\tb\"\n", "ports.5173.label"},
		{"tipo", "projects/demo/ports.toml", "[ports.5173]\nlocal = \"9000\"\n", "ports.5173.local"},
		{"tipo en el workspace", "workspaces/api.toml", "project = \"demo\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n[ports.5173]\nlocal = \"9000\"\n", "ports.5173.local"},
		{"en el workspace", "workspaces/api.toml", "project = \"demo\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n[ports.5173]\nlocal = 70000\n", "ports.5173.local"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := portsCatalog(t, map[string]string{c.file: c.content})
			ve := requireValidationError(t, err)
			found := false
			for _, p := range ve.Problems {
				found = found || (p.File == c.file && p.Field == c.field)
			}
			if !found {
				t.Fatalf("problemas = %+v", ve.Problems)
			}
		})
	}
	t.Run("clave desconocida", func(t *testing.T) {
		_, err := portsCatalog(t, map[string]string{"projects/demo/ports.toml": "[ports.5173]\ncolor = \"rojo\"\n"})
		ve := requireValidationError(t, err)
		if !strings.Contains(ve.Error(), "projects/demo/ports.toml") {
			t.Fatalf("error = %v", ve)
		}
	})
}

func TestEditWorkspacePortTOML(t *testing.T) {
	base := "# mi workspace\nproject = \"demo\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n"
	t.Run("agregar sin tocar el resto", func(t *testing.T) {
		out, err := EditWorkspacePortTOML([]byte(base), 5173, &PortSettings{Label: "web \"dev\"", Local: 9000, OnAppear: OnAppearOpen})
		if err != nil {
			t.Fatal(err)
		}
		want := base + "\n[ports.5173]\nlabel = \"web \\\"dev\\\"\"\nlocal = 9000\non_appear = \"open\"\n"
		if string(out) != want {
			t.Fatalf("salida =\n%s", out)
		}
		// Reemplazar y quitar.
		out2, err := EditWorkspacePortTOML(out, 5173, &PortSettings{Local: 9001})
		if err != nil || string(out2) != base+"\n[ports.5173]\nlocal = 9001\n" {
			t.Fatalf("reemplazo = %q, %v", out2, err)
		}
		// Sin campos, el puerto sigue definido: una tabla vacía.
		empty, err := EditWorkspacePortTOML(out2, 5173, &PortSettings{})
		if err != nil || string(empty) != base+"\n[ports.5173]\n" {
			t.Fatalf("vaciar = %q, %v", empty, err)
		}
		out3, err := EditWorkspacePortTOML(empty, 5173, nil)
		if err != nil || string(out3) != base {
			t.Fatalf("quitar = %q, %v", out3, err)
		}
	})
	t.Run("deja los otros puertos", func(t *testing.T) {
		in := base + "\n[ports.8000]\nlabel = \"api\"\n\n[ports.5173]\nlocal = 1\n"
		out, err := EditWorkspacePortTOML([]byte(in), 5173, nil)
		if err != nil || string(out) != base+"\n[ports.8000]\nlabel = \"api\"\n" {
			t.Fatalf("salida = %q, %v", out, err)
		}
	})
	t.Run("deja el comentario de la tabla siguiente", func(t *testing.T) {
		in := base + "\n[ports.3000]\nlocal = 1\n\n# la api\n[ports.8000]\nlabel = \"api\"\n"
		out, err := EditWorkspacePortTOML([]byte(in), 3000, nil)
		if err != nil || string(out) != base+"\n# la api\n[ports.8000]\nlabel = \"api\"\n" {
			t.Fatalf("salida = %q, %v", out, err)
		}
		out, err = EditWorkspacePortTOML([]byte(in), 3000, &PortSettings{Local: 2})
		if err != nil || string(out) != base+"\n# la api\n[ports.8000]\nlabel = \"api\"\n\n[ports.3000]\nlocal = 2\n" {
			t.Fatalf("reemplazo = %q, %v", out, err)
		}
	})
	t.Run("forma que no sabe editar", func(t *testing.T) {
		in := base + "ports = { 5173 = { local = 1 } }\n"
		if _, err := EditWorkspacePortTOML([]byte(in), 5173, &PortSettings{Local: 2}); !errors.Is(err, ErrEntityEditUnsupported) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("sin salto final", func(t *testing.T) {
		in := strings.TrimSuffix(base, "\n")
		out, err := EditWorkspacePortTOML([]byte(in), 22, &PortSettings{OnAppear: OnAppearSilent})
		if err != nil || string(out) != base+"\n[ports.22]\non_appear = \"silent\"\n" {
			t.Fatalf("salida = %q, %v", out, err)
		}
	})
}

func mustParseID(t *testing.T, s string) ID {
	t.Helper()
	id, err := ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
