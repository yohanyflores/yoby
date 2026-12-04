package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDefaultPaths(t *testing.T) {
	t.Run("sin XDG_CONFIG_HOME usa ~/.config/yoby", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", home)

		got, err := DefaultPaths()
		if err != nil {
			t.Fatalf("DefaultPaths() falló: %v", err)
		}

		wantCatalog := filepath.Join(home, ".config", "yoby", "catalog")
		wantLocal := filepath.Join(home, ".config", "yoby", "local.toml")
		if got.CatalogDir != wantCatalog {
			t.Errorf("CatalogDir = %q, esperaba %q", got.CatalogDir, wantCatalog)
		}
		if got.LocalFile != wantLocal {
			t.Errorf("LocalFile = %q, esperaba %q", got.LocalFile, wantLocal)
		}
	})

	t.Run("con XDG_CONFIG_HOME usa $XDG_CONFIG_HOME/yoby", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "/tmp/cfg")

		got, err := DefaultPaths()
		if err != nil {
			t.Fatalf("DefaultPaths() falló: %v", err)
		}

		if got.CatalogDir != "/tmp/cfg/yoby/catalog" {
			t.Errorf("CatalogDir = %q, esperaba %q", got.CatalogDir, "/tmp/cfg/yoby/catalog")
		}
		if got.LocalFile != "/tmp/cfg/yoby/local.toml" {
			t.Errorf("LocalFile = %q, esperaba %q", got.LocalFile, "/tmp/cfg/yoby/local.toml")
		}
	})
}

func TestPathHelpers(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/home/user/.ssh/id_ed25519", true},
		{"~/.ssh/cliente", true},
		{"~/a", true},
		{"", false},
		{".ssh/cliente", false},
		{"relativa/llave", false},
		{"~", false},
		{"~/", false},
		{"~otro/.ssh/id", false},
	}
	for _, tc := range cases {
		if got := IsAbsOrHome(tc.path); got != tc.want {
			t.Errorf("IsAbsOrHome(%q) = %v, esperaba %v", tc.path, got, tc.want)
		}
	}

	if got := ExpandHome("~/.ssh/cliente", "/home/ana"); got != "/home/ana/.ssh/cliente" {
		t.Errorf("ExpandHome(~/.ssh/cliente) = %q, esperaba /home/ana/.ssh/cliente", got)
	}
	if got := ExpandHome("/etc/keys/id", "/home/ana"); got != "/etc/keys/id" {
		t.Errorf("ExpandHome(/etc/keys/id) = %q, esperaba /etc/keys/id", got)
	}
}

func TestLoadLocal(t *testing.T) {
	t.Run("sin local.toml devuelve valores por defecto", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")

		cfg, err := LoadLocal(path)
		if err != nil {
			t.Fatalf("LoadLocal() devolvió error inesperado: %v", err)
		}
		if cfg.Exists {
			t.Errorf("Exists = true, esperaba false")
		}
		if cfg.Path != path {
			t.Errorf("Path = %q, esperaba %q", cfg.Path, path)
		}
		if cfg.ThisTarget != "" {
			t.Errorf("ThisTarget = %q, esperaba vacío", cfg.ThisTarget)
		}
		if len(cfg.Identities) != 0 {
			t.Errorf("Identities = %v, esperaba vacío", cfg.Identities)
		}
	})

	t.Run("local.toml válido con this_target y llaves de identidad se carga correctamente", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "this_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\"~/.ssh/cliente\", \"/opt/keys/cliente_ed25519\"]\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		cfg, err := LoadLocal(path)
		if err != nil {
			t.Fatalf("LoadLocal() falló: %v", err)
		}
		if !cfg.Exists {
			t.Errorf("Exists = false, esperaba true")
		}
		if cfg.ThisTarget != "laptop" {
			t.Errorf("ThisTarget = %q, esperaba %q", cfg.ThisTarget, "laptop")
		}
		wantKeys := []string{"~/.ssh/cliente", "/opt/keys/cliente_ed25519"}
		gotKeys := cfg.Identities["cliente"].Keys
		if !slices.Equal(gotKeys, wantKeys) {
			t.Errorf("Identities[cliente].Keys = %v, esperaba %v", gotKeys, wantKeys)
		}
	})

	t.Run("local.toml inválido por sintaxis informa archivo y línea", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "this_target = \"laptop\"\nclave = [sin cerrar\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		_, err := LoadLocal(path)
		if err == nil {
			t.Fatal("esperaba error por TOML inválido")
		}

		var localErr *LocalConfigError
		if !errors.As(err, &localErr) {
			t.Fatalf("esperaba *LocalConfigError, obtuvo %T: %v", err, err)
		}
		if localErr.Line != 2 {
			t.Errorf("Line = %d, esperaba 2", localErr.Line)
		}
		msg := err.Error()
		if !strings.Contains(msg, "local.toml") {
			t.Errorf("mensaje %q no menciona local.toml", msg)
		}
		if !strings.Contains(msg, ":2:") {
			t.Errorf("mensaje %q no indica la línea 2", msg)
		}
	})

	t.Run("campo desconocido en raíz se rechaza indicando archivo y campo", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "this_targt = \"laptop\"\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		_, err := LoadLocal(path)
		if err == nil {
			t.Fatal("esperaba error por campo desconocido")
		}

		var localErr *LocalConfigError
		if !errors.As(err, &localErr) {
			t.Fatalf("esperaba *LocalConfigError, obtuvo %T: %v", err, err)
		}
		if localErr.Field != "this_targt" {
			t.Errorf("Field = %q, esperaba %q", localErr.Field, "this_targt")
		}
		msg := err.Error()
		if !strings.Contains(msg, "local.toml") || !strings.Contains(msg, "this_targt") {
			t.Errorf("mensaje %q debe mencionar local.toml y this_targt", msg)
		}
	})

	t.Run("campo desconocido dentro de una tabla de identidad se rechaza", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "[identities.cliente]\nkey = [\"~/.ssh/cliente\"]\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		_, err := LoadLocal(path)
		if err == nil {
			t.Fatal("esperaba error por campo desconocido en identidad")
		}

		var localErr *LocalConfigError
		if !errors.As(err, &localErr) {
			t.Fatalf("esperaba *LocalConfigError, obtuvo %T: %v", err, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "local.toml") || !strings.Contains(msg, "identities.cliente.key") {
			t.Errorf("mensaje %q debe mencionar local.toml y identities.cliente.key", msg)
		}
	})

	t.Run("tabla desconocida se rechaza indicando archivo y campo", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "[extra]\nvalor = 1\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		_, err := LoadLocal(path)
		if err == nil {
			t.Fatal("esperaba error por tabla desconocida")
		}
		msg := err.Error()
		if !strings.Contains(msg, "local.toml") || !strings.Contains(msg, "extra") {
			t.Errorf("mensaje %q debe mencionar local.toml y extra", msg)
		}
	})

	t.Run("ruta de llave relativa o vacía se rechaza", func(t *testing.T) {
		invalidPaths := []string{".ssh/cliente", "", "~", "~/", "~otro/.ssh/id"}
		for _, bad := range invalidPaths {
			path := filepath.Join(t.TempDir(), "local.toml")
			content := "[identities.cliente]\nkeys = [\"" + bad + "\"]\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}

			_, err := LoadLocal(path)
			if err == nil {
				t.Fatalf("esperaba error para ruta de llave inválida %q", bad)
			}
			var localErr *LocalConfigError
			if !errors.As(err, &localErr) {
				t.Fatalf("para %q esperaba *LocalConfigError, obtuvo %T: %v", bad, err, err)
			}
			msg := err.Error()
			if !strings.Contains(msg, "local.toml") || !strings.Contains(msg, "identities.cliente.keys") {
				t.Errorf("mensaje %q debe mencionar local.toml y identities.cliente.keys", msg)
			}
		}
	})

	t.Run("terminal válida se acepta (kitty y ghostty) y omitida deja vacío", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			content string
			want    TerminalName
		}{
			{"omitida", "this_target = \"laptop\"\n", ""},
			{"kitty", "terminal = \"kitty\"\n", TerminalKitty},
			{"ghostty", "terminal = \"ghostty\"\n", TerminalGhostty},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "local.toml")
				if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
				cfg, err := LoadLocal(path)
				if err != nil {
					t.Fatalf("LoadLocal() falló: %v", err)
				}
				if cfg.Terminal != tc.want {
					t.Errorf("Terminal = %q, esperaba %q", cfg.Terminal, tc.want)
				}
			})
		}
	})

	t.Run("terminal desconocida o vacía se rechaza indicando archivo, campo y valores aceptados", func(t *testing.T) {
		for _, bad := range []string{"alacritty", "", "KITTY", "wezterm"} {
			path := filepath.Join(t.TempDir(), "local.toml")
			content := "terminal = \"" + bad + "\"\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			_, err := LoadLocal(path)
			if err == nil {
				t.Fatalf("esperaba error para terminal = %q", bad)
			}
			var localErr *LocalConfigError
			if !errors.As(err, &localErr) {
				t.Fatalf("para %q esperaba *LocalConfigError, obtuvo %T: %v", bad, err, err)
			}
			if localErr.Field != "terminal" {
				t.Errorf("para %q Field = %q, esperaba terminal", bad, localErr.Field)
			}
			msg := err.Error()
			for _, want := range []string{"local.toml", "terminal", "kitty", "ghostty"} {
				if !strings.Contains(msg, want) {
					t.Errorf("mensaje %q para %q debe mencionar %q", msg, bad, want)
				}
			}
		}
	})

	t.Run("canal de la experiencia válido se acepta (main y local) y omitido deja vacío", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			content string
			want    ExperienceChannel
		}{
			{"omitido", "this_target = \"laptop\"\n", ""},
			{"main", "experience = \"main\"\n", ExperienceMain},
			{"local", "experience = \"local\"\n", ExperienceLocal},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg, err := ParseLocal("local.toml", []byte(tc.content))
				if err != nil {
					t.Fatalf("ParseLocal() falló: %v", err)
				}
				if cfg.Experience != tc.want {
					t.Errorf("Experience = %q, esperaba %q", cfg.Experience, tc.want)
				}
			})
		}
	})

	t.Run("canal de la experiencia desconocido se rechaza indicando archivo, campo y valores aceptados", func(t *testing.T) {
		for _, bad := range []string{"beta", "", "MAIN", "v1"} {
			_, err := ParseLocal("/x/local.toml", []byte("experience = \""+bad+"\"\n"))
			var localErr *LocalConfigError
			if !errors.As(err, &localErr) {
				t.Fatalf("para %q esperaba *LocalConfigError, obtuvo %T: %v", bad, err, err)
			}
			if localErr.Field != "experience" {
				t.Errorf("para %q Field = %q, esperaba experience", bad, localErr.Field)
			}
			for _, want := range []string{"local.toml", "experience", `"main"`, `"local"`} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("mensaje %q para %q debe mencionar %q", err.Error(), bad, want)
				}
			}
		}
	})
}
