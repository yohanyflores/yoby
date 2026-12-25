package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func names(res HostFolderResult) []string {
	var out []string
	for _, e := range res.Entries {
		n := e.Name
		if e.Dir {
			n += "/"
		}
		out = append(out, n)
	}
	return out
}

func hostHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{"Descargas/trabajo", "Descargas/Zeta", "Descargas/.oculta", "otra"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "Descargas", "nota.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "otra"), filepath.Join(home, "Descargas", "enlace")); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestHostFolder(t *testing.T) {
	ctx := context.Background()
	home := hostHome(t)

	t.Run("con ~ y por nombre", func(t *testing.T) {
		res, err := HostFolder(ctx, "~/Descargas")
		if err != nil {
			t.Fatal(err)
		}
		if res.Path != filepath.Join(home, "Descargas") || res.Short != "~/Descargas" || res.Display != "~/Descargas" || res.Parent != home {
			t.Fatalf("resultado = %+v", res)
		}
		want := []string{".oculta/", "enlace/", "nota.txt", "trabajo/", "Zeta/"}
		if got := names(res); !slices.Equal(got, want) {
			t.Fatalf("entradas = %v, quiero %v", got, want)
		}
	})

	t.Run("vacía y ~ son el home", func(t *testing.T) {
		for _, dir := range []string{"", "~"} {
			res, err := HostFolder(ctx, dir)
			if err != nil || res.Path != home || res.Short != "~" {
				t.Fatalf("%q: %+v, %v", dir, res, err)
			}
		}
	})

	t.Run("sube hasta la que existe", func(t *testing.T) {
		res, err := HostFolder(ctx, filepath.Join(home, "Descargas", "falta", "más"))
		if err != nil || res.Short != "~/Descargas" {
			t.Fatalf("%+v, %v", res, err)
		}
		// Un archivo no es una carpeta: la de arriba.
		res, err = HostFolder(ctx, "~/Descargas/nota.txt")
		if err != nil || res.Short != "~/Descargas" {
			t.Fatalf("archivo: %+v, %v", res, err)
		}
	})

	t.Run("fuera del home, absoluta", func(t *testing.T) {
		res, err := HostFolder(ctx, "/")
		if err != nil || res.Path != "/" || res.Short != "/" || res.Parent != "" {
			t.Fatalf("%+v, %v", res, err)
		}
	})

	t.Run("sin permiso", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root lee todo")
		}
		closed := filepath.Join(home, "cerrada")
		if err := os.Mkdir(closed, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
		_, err := HostFolder(ctx, closed)
		var e *Error
		if !errors.As(err, &e) || e.Code != "host.folder_failed" || e.Message != "no se pudo leer ~/cerrada: sin permiso" {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nombre con controles", func(t *testing.T) {
		odd := filepath.Join(home, "a\x1bb")
		if err := os.Mkdir(odd, 0o755); err != nil {
			t.Fatal(err)
		}
		res, err := HostFolder(ctx, odd)
		if err != nil || res.Short != "~/a\x1bb" || res.Display != `"~/a\x1bb"` {
			t.Fatalf("%+v, %v", res, err)
		}
	})
}

func TestMakeHostFolder(t *testing.T) {
	ctx := context.Background()
	home := hostHome(t)

	path, err := MakeHostFolder(ctx, "~/Descargas", "capturas")
	if err != nil || path != filepath.Join(home, "Descargas", "capturas") {
		t.Fatalf("%q, %v", path, err)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("no se creó: %v", err)
	}

	for _, tc := range []struct{ name, code string }{
		{"", "host.folder_invalid"},
		{".", "host.folder_invalid"},
		{"..", "host.folder_invalid"},
		{"a/b", "host.folder_invalid"},
		{"a\nb", "host.folder_invalid"},
		{"trabajo", "host.folder_exists"},
		{"nota.txt", "host.folder_exists"},
	} {
		_, err := MakeHostFolder(ctx, "~/Descargas", tc.name)
		var e *Error
		if !errors.As(err, &e) || e.Code != tc.code {
			t.Errorf("%q: error = %v, quiero %s", tc.name, err, tc.code)
		}
	}
	var e *Error
	if _, err := MakeHostFolder(ctx, "~/Descargas", "trabajo"); !errors.As(err, &e) || e.Message != "ya existe trabajo en ~/Descargas" {
		t.Errorf("mensaje = %v", err)
	}
	// Un solo nivel: la carpeta de adentro tiene que existir.
	if _, err := MakeHostFolder(ctx, "~/no/existe", "x"); err == nil {
		t.Error("creó la carpeta de arriba que faltaba")
	}
	if _, err := os.Stat(filepath.Join(home, "no")); err == nil {
		t.Error("quedó ~/no")
	}
}

// HostPath resuelve la ruta escrita sin cambiarla por la carpeta de arriba
// que exista.
func TestHostPath(t *testing.T) {
	home := hostHome(t)
	for in, want := range map[string]string{
		"~/src/pagos":       filepath.Join(home, "src", "pagos"),
		"~":                 home,
		"src/no-existe":     filepath.Join(home, "src", "no-existe"),
		"/srv/x/../pagos/":  "/srv/pagos",
		"~/Descargas/Zeta/": filepath.Join(home, "Descargas", "Zeta"),
	} {
		got, err := HostPath(in)
		if err != nil || got != want {
			t.Errorf("HostPath(%q) = %q, %v; quiero %q", in, got, err, want)
		}
	}
}
