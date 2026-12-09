package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// checkoutFixture crea el checkout del repo api del workspace api-fix bajo una
// raíz temporal y devuelve la raíz, el checkout y su carpeta.
func checkoutFixture(t *testing.T, files map[string][]byte) (string, Checkout, string) {
	t.Helper()
	root := t.TempDir()
	ws, _ := catalog.ParseID("api-fix")
	c := WorkspaceCheckout(root, ws, "api")
	writeTree(t, c.Path(), files, nil)
	return root, c, c.Path()
}

func TestCheckoutReadFile(t *testing.T) {
	_, c, dir := checkoutFixture(t, map[string][]byte{
		"a/b/script.sh": []byte("original\n"),
		"archivo":       []byte("x"),
	})
	outside := t.TempDir()
	writeTree(t, outside, map[string][]byte{"b/script.sh": []byte("desviado\n")}, nil)
	if err := os.Symlink("a/b/script.sh", filepath.Join(dir, "enlace.sh")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "fuera")); err != nil {
		t.Fatal(err)
	}

	if data, err := c.ReadFile("a/b/script.sh"); err != nil || string(data) != "original\n" {
		t.Fatalf("lectura = %q, %v", data, err)
	}
	cases := []struct {
		rel  string
		want error
	}{
		{"enlace.sh", ErrCheckoutSymlink},
		{"fuera/b/script.sh", ErrCheckoutSymlink},
		{"archivo/x", ErrCheckoutNotDir},
		{"a/b", ErrCheckoutNotRegular},
		{"a/no-existe.sh", fs.ErrNotExist},
	}
	for _, tc := range cases {
		if _, err := c.ReadFile(tc.rel); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, se esperaba %v", tc.rel, err, tc.want)
		}
	}
	if _, err := c.ReadFile("../secreto"); err == nil {
		t.Error("una ruta que escapa debe fallar")
	}
	// `ausente/..` no se normaliza en silencio (quinta revisión).
	if _, err := c.ReadFile("ausente/../archivo"); err == nil {
		t.Error("una ruta con `..` intermedio debe fallar")
	}
	if err := c.CheckDir("ausente/../a"); err == nil {
		t.Error("una carpeta con `..` intermedio debe fallar")
	}
	if err := c.CheckDir("fuera"); !errors.Is(err, ErrCheckoutSymlink) {
		t.Errorf("CheckDir(fuera) = %v", err)
	}
	if err := c.CheckDir("a/b"); err != nil {
		t.Errorf("CheckDir(a/b) = %v", err)
	}
}

// La entrada al checkout también se recorre sin seguir enlaces: ni el
// checkout ni repositories/ ni la carpeta del workspace pueden serlo
// (revisión de la implementación, hallazgo 4).
func TestCheckoutEntryAnchored(t *testing.T) {
	t.Run("checkout enlazado", func(t *testing.T) {
		_, c, dir := checkoutFixture(t, map[string][]byte{"mise.toml": []byte("x")})
		real := dir + "-real"
		if err := os.Rename(dir, real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ReadFile("mise.toml"); !errors.Is(err, ErrCheckoutSymlink) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("repositories/ enlazado", func(t *testing.T) {
		root, c, _ := checkoutFixture(t, map[string][]byte{"mise.toml": []byte("x")})
		repos := filepath.Join(root, "workspaces", "api-fix", "repositories")
		outside := t.TempDir()
		if err := os.Rename(repos, filepath.Join(outside, "repositories")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "repositories"), repos); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ReadFile("mise.toml"); !errors.Is(err, ErrCheckoutSymlink) {
			t.Errorf("err = %v", err)
		}
		if err := c.CheckDir(""); !errors.Is(err, ErrCheckoutSymlink) {
			t.Errorf("CheckDir = %v", err)
		}
	})

	t.Run("carpeta con permiso de búsqueda y sin permiso de lectura", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignora los permisos")
		}
		_, c, dir := checkoutFixture(t, map[string][]byte{"scripts/test.sh": []byte("echo\n")})
		scripts := filepath.Join(dir, "scripts")
		if err := os.Chmod(scripts, 0o311); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(scripts, 0o755) })
		if data, err := c.ReadFile("scripts/test.sh"); err != nil || string(data) != "echo\n" {
			t.Errorf("lectura = %q, %v", data, err)
		}
		if err := c.CheckDir("scripts"); err != nil {
			t.Errorf("CheckDir = %v", err)
		}
	})

	t.Run("carpeta final sin permiso de búsqueda", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignora los permisos")
		}
		_, c, dir := checkoutFixture(t, map[string][]byte{"web/.keep": nil})
		web := filepath.Join(dir, "web")
		if err := os.Chmod(web, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(web, 0o755) })
		if err := c.CheckDir("web"); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("CheckDir = %v", err)
		}
	})
}

// Un directorio padre reemplazado por un enlace mientras se recorre no desvía
// la lectura: cada paso queda anclado a la carpeta ya abierta.
func TestCheckoutReadFileAnchored(t *testing.T) {
	_, c, dir := checkoutFixture(t, map[string][]byte{"a/b/script.sh": []byte("original\n")})
	outside := t.TempDir()
	writeTree(t, outside, map[string][]byte{"b/script.sh": []byte("desviado\n")}, nil)

	swapped := false
	checkoutStepHook = func(rel string) {
		if rel != "a" || swapped {
			return
		}
		swapped = true
		if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "a-real")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "a")); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { checkoutStepHook = nil })

	data, err := c.ReadFile("a/b/script.sh")
	if !swapped {
		t.Fatal("el reemplazo no ocurrió")
	}
	if err != nil || string(data) != "original\n" {
		t.Errorf("la lectura debía seguir anclada a la carpeta original: %q, %v", data, err)
	}
	checkoutStepHook = nil
	if _, err := c.ReadFile("a/b/script.sh"); !errors.Is(err, ErrCheckoutSymlink) {
		t.Errorf("después del reemplazo: %v", err)
	}
}
