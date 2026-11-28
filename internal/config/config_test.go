package config

import (
	"errors"
	"os"
	"path/filepath"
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
		if len(cfg.Values) != 0 {
			t.Errorf("Values = %v, esperaba vacío", cfg.Values)
		}
	})

	t.Run("local.toml válido se carga correctamente", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "terminal = \"kitty\"\n"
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
		if cfg.Values["terminal"] != "kitty" {
			t.Errorf("Values[terminal] = %v, esperaba kitty", cfg.Values["terminal"])
		}
	})

	t.Run("local.toml inválido informa archivo y línea", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "local.toml")
		content := "terminal = \"kitty\"\nclave = [sin cerrar\n"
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
}
