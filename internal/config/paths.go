package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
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

// DefaultDownloadsCacheDir devuelve la carpeta de caché de descargas de yoby
// ($XDG_CACHE_HOME/yoby/downloads o ~/.cache/yoby/downloads).
func DefaultDownloadsCacheDir() (string, error) {
	xdg := os.Getenv("XDG_CACHE_HOME")
	if strings.TrimSpace(xdg) != "" {
		return ResolveDownloadsCacheDir(xdg, "")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no se pudo determinar el directorio home: %w", err)
	}
	return ResolveDownloadsCacheDir("", home)
}

// ResolveDownloadsCacheDir calcula la carpeta de caché de descargas a partir de
// xdgCacheHome y homeDir.
func ResolveDownloadsCacheDir(xdgCacheHome, homeDir string) (string, error) {
	base := strings.TrimSpace(xdgCacheHome)
	if base == "" {
		home := strings.TrimSpace(homeDir)
		if home == "" {
			return "", fmt.Errorf("no se pudo resolver la caché de descargas: falta XDG_CACHE_HOME y HOME")
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(filepath.Clean(base), "yoby", "downloads"), nil
}

// DefaultStateDir devuelve la carpeta de estado de yoby en este host
// ($XDG_STATE_HOME/yoby o ~/.local/state/yoby), ADR-0038.
func DefaultStateDir() (string, error) {
	xdg := os.Getenv("XDG_STATE_HOME")
	if strings.TrimSpace(xdg) != "" {
		return ResolveStateDir(xdg, "")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no se pudo determinar el directorio home: %w", err)
	}
	return ResolveStateDir("", home)
}

// ResolveStateDir calcula la carpeta de estado a partir de xdgStateHome y
// homeDir.
func ResolveStateDir(xdgStateHome, homeDir string) (string, error) {
	base := strings.TrimSpace(xdgStateHome)
	if base == "" {
		home := strings.TrimSpace(homeDir)
		if home == "" {
			return "", fmt.Errorf("no se pudo resolver la carpeta de estado: falta XDG_STATE_HOME y HOME")
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(filepath.Clean(base), "yoby"), nil
}

// DefaultDataDir devuelve la carpeta de datos del usuario en este host
// ($XDG_DATA_HOME o ~/.local/share), donde van las entradas de escritorio
// (ADR-0041). Un $XDG_DATA_HOME relativo no vale, como dice XDG.
func DefaultDataDir() (string, error) {
	xdg := os.Getenv("XDG_DATA_HOME")
	if strings.TrimSpace(xdg) != "" && filepath.IsAbs(xdg) {
		return ResolveDataDir(xdg, "")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no se pudo determinar el directorio home: %w", err)
	}
	return ResolveDataDir("", home)
}

// ResolveDataDir calcula la carpeta de datos a partir de xdgDataHome y
// homeDir.
func ResolveDataDir(xdgDataHome, homeDir string) (string, error) {
	base := strings.TrimSpace(xdgDataHome)
	if base == "" {
		home := strings.TrimSpace(homeDir)
		if home == "" {
			return "", fmt.Errorf("no se pudo resolver la carpeta de datos: falta XDG_DATA_HOME y HOME")
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Clean(base), nil
}

// HasControlChars informa si s contiene bytes UTF-8 inválidos o caracteres de control ASCII.
func HasControlChars(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// IsAbsOrHome informa si p es una ruta absoluta o empieza con "~/", sin caracteres de control.
func IsAbsOrHome(p string) bool {
	if p == "" || HasControlChars(p) {
		return false
	}
	if filepath.IsAbs(p) {
		return true
	}
	return strings.HasPrefix(p, "~/") && len(p) > 2
}

// ValidateAbsOrHome valida que p no tenga caracteres de control y sea una ruta absoluta
// o empiece con "~/", diferenciando ambos motivos en el mensaje de error.
func ValidateAbsOrHome(p string) error {
	if HasControlChars(p) {
		return fmt.Errorf("la ruta no puede contener caracteres de control")
	}
	if !IsAbsOrHome(p) {
		return fmt.Errorf("la ruta %q debe ser absoluta o empezar con ~/", p)
	}
	return nil
}

// ExpandHome reemplaza el prefijo "~/" de p por home.
// Si p no empieza con "~/", la devuelve sin cambios.
func ExpandHome(p, home string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}
