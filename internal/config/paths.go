package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Paths agrupa las rutas de configuración de yoby en el host personal.
type Paths struct {
	ConfigDir  string
	CatalogDir string
	LocalFile  string
}

// DefaultPaths resuelve las rutas de yoby a partir del entorno actual
// ($XDG_CONFIG_HOME o ~/.config si no está definida).
func DefaultPaths() (Paths, error) {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if strings.TrimSpace(xdg) != "" {
		return ResolvePaths(xdg, "")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, fmt.Errorf("no se pudo determinar el directorio home: %w", err)
	}
	return ResolvePaths("", home)
}

// ResolvePaths calcula las rutas de yoby a partir de xdgConfigHome y homeDir.
// Si xdgConfigHome no está vacío se usa como base; en caso contrario se usa
// <homeDir>/.config.
func ResolvePaths(xdgConfigHome, homeDir string) (Paths, error) {
	base := strings.TrimSpace(xdgConfigHome)
	if base == "" {
		home := strings.TrimSpace(homeDir)
		if home == "" {
			return Paths{}, fmt.Errorf("no se pudo resolver la ruta base de configuración: falta XDG_CONFIG_HOME y HOME")
		}
		base = filepath.Join(home, ".config")
	}
	configDir := filepath.Join(filepath.Clean(base), "yoby")
	return Paths{
		ConfigDir:  configDir,
		CatalogDir: filepath.Join(configDir, "catalog"),
		LocalFile:  filepath.Join(configDir, "local.toml"),
	}, nil
}
