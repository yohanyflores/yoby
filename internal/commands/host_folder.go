package commands

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/yohanyflores/yoby/internal/interaction"
)

// HostFolderEntry es una entrada de una carpeta de este host.
type HostFolderEntry struct {
	Name string `json:"name"`
	// Dir dice si es una carpeta, también a través de un enlace.
	Dir bool `json:"dir"`
}

// HostFolderResult es una carpeta de este host y lo que tiene: lo que lee el
// selector de carpetas del manager.
type HostFolderResult struct {
	// Path es la ruta absoluta y limpia.
	Path string `json:"path"`
	// Short es Path con `~/` si está dentro del home: la forma de un ajuste.
	Short string `json:"short"`
	// Display es Short con los caracteres de control escapados.
	Display string `json:"display"`
	// Parent es la carpeta de arriba; vacío en la raíz.
	Parent  string            `json:"parent"`
	Entries []HostFolderEntry `json:"entries"`
}

// HostFolder lee la carpeta dir de este host. Resuelve `~`; si dir no existe
// sube hasta la carpeta más cercana que exista, y si está vacío, es el home.
// Las entradas van por nombre, sin distinguir mayúsculas.
func HostFolder(ctx context.Context, dir string) (HostFolderResult, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return HostFolderResult{}, NewError(CategoryGeneral, "host.folder_failed", "no se pudo saber el home: "+err.Error())
	}
	path := hostPath(home, dir)
	for {
		if err := ctx.Err(); err != nil {
			return HostFolderResult{}, err
		}
		info, err := os.Stat(path)
		if err == nil && info.IsDir() {
			break
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
			return HostFolderResult{}, hostFolderError("no se pudo leer ", path, err)
		}
		up := filepath.Dir(path)
		if up == path {
			path = home
			break
		}
		path = up
	}
	items, err := os.ReadDir(path)
	if err != nil {
		return HostFolderResult{}, hostFolderError("no se pudo leer ", path, err)
	}
	res := HostFolderResult{Path: path, Short: shortHostPath(home, path), Entries: []HostFolderEntry{}}
	res.Display = interaction.DisplayPath(res.Short)
	if up := filepath.Dir(path); up != path {
		res.Parent = up
	}
	for _, it := range items {
		dir := it.IsDir()
		if it.Type()&fs.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(path, it.Name())); err == nil {
				dir = info.IsDir()
			}
		}
		res.Entries = append(res.Entries, HostFolderEntry{Name: it.Name(), Dir: dir})
	}
	sort.SliceStable(res.Entries, func(i, j int) bool {
		return strings.ToLower(res.Entries[i].Name) < strings.ToLower(res.Entries[j].Name)
	})
	return res, nil
}

// HostPath es la ruta dir de este host, absoluta y limpia, con `~` resuelto
// y una relativa contra el home. No sube a la carpeta de arriba si dir no
// existe: es la ruta tal como se escribió.
func HostPath(dir string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", NewError(CategoryGeneral, "host.folder_failed", "no se pudo saber el home: "+err.Error())
	}
	return hostPath(home, dir), nil
}

// MakeHostFolder crea la carpeta name dentro de dir, de un solo nivel y sin
// pisar una que exista, y devuelve su ruta.
func MakeHostFolder(ctx context.Context, dir, name string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if msg := badFolderName(name); msg != "" {
		return "", NewError(CategoryUsage, "host.folder_invalid", msg)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", NewError(CategoryGeneral, "host.folder_failed", "no se pudo saber el home: "+err.Error())
	}
	path := filepath.Join(hostPath(home, dir), name)
	if err := os.Mkdir(path, 0o777); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", NewError(CategoryUsage, "host.folder_exists", "ya existe "+interaction.DisplayPath(name)+" en "+interaction.DisplayPath(shortHostPath(home, filepath.Dir(path))))
		}
		return "", hostFolderError("no se pudo crear la carpeta en ", filepath.Dir(path), err)
	}
	return path, nil
}

// HostDisplayPath es la ruta p de este host como se muestra: con `~/` si está
// en el home y con los caracteres de control escapados.
func HostDisplayPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return interaction.DisplayPath(p)
	}
	return interaction.DisplayPath(shortHostPath(home, p))
}

// HostDisplayName es el nombre de una entrada de una carpeta como se
// muestra: con los caracteres de control escapados.
func HostDisplayName(name string) string { return interaction.DisplayPath(name) }

// hostPath es dir absoluta y limpia: `~` es el home, y vacía también.
func hostPath(home, dir string) string {
	switch {
	case dir == "" || dir == "~":
		return home
	case strings.HasPrefix(dir, "~/"):
		return filepath.Join(home, dir[2:])
	case !filepath.IsAbs(dir):
		return filepath.Join(home, dir)
	}
	return filepath.Clean(dir)
}

// shortHostPath es p con `~` en lugar del home.
func shortHostPath(home, p string) string {
	if home == "" || home == "/" {
		return p
	}
	if p == home {
		return "~"
	}
	if rel, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + rel
	}
	return p
}

// badFolderName dice por qué name no sirve como nombre de una carpeta nueva,
// o nada si sirve.
func badFolderName(name string) string {
	switch {
	case name == "":
		return "el nombre de la carpeta está vacío"
	case name == "." || name == "..":
		return "el nombre de la carpeta no puede ser «" + name + "»"
	case strings.ContainsRune(name, '/'):
		return "el nombre de la carpeta no puede tener «/»: se crea dentro de la carpeta a la vista"
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return "el nombre de la carpeta tiene caracteres de control"
	}
	return ""
}

func hostFolderError(what, path string, err error) error {
	msg := what + HostDisplayPath(path)
	if errors.Is(err, fs.ErrPermission) {
		msg += ": sin permiso"
	} else if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		msg += ": " + pe.Err.Error()
	} else {
		msg += ": " + err.Error()
	}
	e := NewError(CategoryGeneral, "host.folder_failed", msg)
	e.Cause = err
	return e
}
