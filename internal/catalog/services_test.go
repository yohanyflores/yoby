package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// El catálogo lleva services.yaml como texto: ni lo interpreta ni lo valida.
func TestProjectServicesLoadedAsText(t *testing.T) {
	const text = "services:\n  postgres:\n    build: .\n\t: no es YAML\n"
	cat, err := portsCatalog(t, map[string]string{"projects/demo/services.yaml": text})
	if err != nil {
		t.Fatal(err)
	}
	f := cat.Projects()[mustParseID(t, "demo")].Services()
	if !f.Exists() || !f.Declared() || string(f.Content()) != text {
		t.Errorf("fragmento = %v %q", f.Exists(), f.Content())
	}

	cat, err = portsCatalog(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f := cat.Projects()[mustParseID(t, "demo")].Services(); f.Exists() || f.Declared() || len(f.Content()) != 0 {
		t.Errorf("sin archivo = %+v", f)
	}
}

func TestServicesDeclared(t *testing.T) {
	for text, want := range map[string]bool{
		"":                            false,
		"# nada\n\n  # más\n":         false,
		"---\n# nada\n":               false,
		"# x\nservices:\n":            true,
		"services: {}":                true,
		"\ufeff# con BOM\n":           false,
		"# x\r\n\r\nservices: {}\r\n": true,
	} {
		if got := ServicesDeclared([]byte(text)); got != want {
			t.Errorf("%q = %v", text, got)
		}
	}
}

func TestProjectServicesNotRegularOrTooBig(t *testing.T) {
	const rel = "projects/demo/services.yaml"
	cases := map[string]struct {
		put  func(path string) error
		want string
	}{
		"carpeta": {func(p string) error { return os.Mkdir(p, 0o755) }, "no es un archivo regular"},
		"fifo":    {func(p string) error { return syscall.Mkfifo(p, 0o600) }, "no es un archivo regular"},
		"enlace roto": {func(p string) error {
			return os.Symlink(filepath.Join(filepath.Dir(p), "no-existe"), p)
		}, "no existe"},
		"grande": {func(p string) error {
			return os.WriteFile(p, []byte(strings.Repeat("#", MaxServicesSize+1)), 0o600)
		}, "tamaño máximo"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeCatalogFiles(t, root, map[string]string{
				"yoby.toml":                  "format = 1\n",
				"identities/personal.toml":   "",
				"projects/demo/project.toml": "identities = [\"personal\"]\n",
			})
			if err := c.put(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
			_, err := Load(root)
			ve := requireValidationError(t, err)
			if len(ve.Problems) != 1 || ve.Problems[0].File != rel || !strings.Contains(ve.Problems[0].Message, c.want) {
				t.Errorf("problemas = %+v", ve.Problems)
			}
		})
	}
}
