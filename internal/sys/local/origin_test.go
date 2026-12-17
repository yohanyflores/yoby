package local

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRealPathNearest(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(base, "raiz", "workspaces", "otro", "sub")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "enlace")
	if err := os.Symlink(ws, link); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, in, want string
	}{
		{"existe", ws, ws},
		{"cola que no existe", filepath.Join(ws, "a", "b.git"), filepath.Join(ws, "a", "b.git")},
		{"a través de un enlace", link + "/x.git", filepath.Join(ws, "x.git")},
		// El `..` va después del enlace: el núcleo lo resuelve en el destino,
		// no en la carpeta del enlace.
		{"enlace seguido de ..", link + "/../repo", filepath.Join(base, "raiz", "workspaces", "otro", "repo")},
	}
	for _, c := range cases {
		got, err := RealPathNearest(c.in)
		if err != nil || got != c.want {
			t.Errorf("%s: RealPathNearest(%q) = %q, %v; esperaba %q", c.name, c.in, got, err, c.want)
		}
	}
	if _, err := RealPathNearest("relativa/x"); err == nil {
		t.Error("una ruta relativa debía rechazarse")
	}
}
