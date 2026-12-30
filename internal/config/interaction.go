package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// OpenIn es el lugar donde abre `yoby view` (ADR-0031).
type OpenIn string

const (
	OpenFloating OpenIn = "floating"
	OpenRight    OpenIn = "right"
	OpenDown     OpenIn = "down"
	OpenTab      OpenIn = "tab"
)

// DefaultOpenIn es el lugar sin configuración.
const DefaultOpenIn = OpenFloating

// ParseOpenIn convierte el texto de `open_in` o `--in` en un OpenIn válido.
func ParseOpenIn(raw string) (OpenIn, error) {
	switch OpenIn(raw) {
	case OpenFloating, OpenRight, OpenDown, OpenTab:
		return OpenIn(raw), nil
	}
	return "", fmt.Errorf("valor inválido %q para open_in (valores aceptados: \"floating\", \"right\", \"down\", \"tab\")", raw)
}

// KeyAction nombra un atajo de la ventana de kitty: los de rutas y el del
// control.
type KeyAction string

const (
	KeyView                  KeyAction = "view"
	KeyViewFloating          KeyAction = "view_floating"
	KeyViewRight             KeyAction = "view_right"
	KeyViewDown              KeyAction = "view_down"
	KeyViewTab               KeyAction = "view_tab"
	KeyDownloadOpen          KeyAction = "download_open"
	KeyDownloadCopy          KeyAction = "download_copy"
	KeyViewClipboard         KeyAction = "view_clipboard"
	KeyDownloadOpenClipboard KeyAction = "download_open_clipboard"
	KeyDownloadCopyClipboard KeyAction = "download_copy_clipboard"
	// KeyControl alterna el control del workspace (ADR-0045).
	KeyControl KeyAction = "control"
)

// KeyActions son los atajos, en el orden en que se declaran.
var KeyActions = []KeyAction{
	KeyView, KeyViewFloating, KeyViewRight, KeyViewDown, KeyViewTab,
	KeyDownloadOpen, KeyDownloadCopy,
	KeyViewClipboard, KeyDownloadOpenClipboard, KeyDownloadCopyClipboard,
	KeyControl,
}

// defaultKeys son los atajos sin configuración.
var defaultKeys = map[KeyAction]KittyKey{
	KeyView:                  "ctrl+alt+o",
	KeyViewFloating:          "ctrl+alt+f",
	KeyViewRight:             "ctrl+alt+right",
	KeyViewDown:              "ctrl+alt+down",
	KeyViewTab:               "ctrl+alt+t",
	KeyDownloadOpen:          "ctrl+alt+d",
	KeyDownloadCopy:          "ctrl+alt+c",
	KeyViewClipboard:         "ctrl+alt+shift+o",
	KeyDownloadOpenClipboard: "ctrl+alt+shift+d",
	KeyDownloadCopyClipboard: "ctrl+alt+shift+c",
	KeyControl:               "ctrl+alt+y",
}

// KittyKey es un atajo que puede ir en una línea `-o map` de kitty: válido
// por construcción con ParseKey. Vacío desactiva el atajo.
type KittyKey string

// ParseKey convierte un atajo de local.toml (ADR-0031): letras minúsculas,
// dígitos, `+`, `_` y `-`, sin `-` inicial. Vacío desactiva el atajo.
func ParseKey(k string) (KittyKey, error) {
	if k == "" {
		return "", nil
	}
	if k[0] == '-' {
		return "", fmt.Errorf("el atajo %q no puede empezar con -", k)
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '_' || c == '-') {
			return "", fmt.Errorf("el atajo %q solo admite letras minúsculas, dígitos, +, _ y -", k)
		}
	}
	return KittyKey(k), nil
}

// Origin dice de dónde sale un valor efectivo de la configuración de rutas.
type Origin string

const (
	OriginDefault   Origin = "default"
	OriginLocal     Origin = "local"
	OriginWorkspace Origin = "workspace"
)

// WorkspaceInteraction es `[interaction.workspaces.<ws>]`: lo vacío hereda.
type WorkspaceInteraction struct {
	OpenIn    OpenIn
	Downloads string
}

// Interaction es la tabla `[interaction]` de local.toml (ADR-0031). Los
// campos vacíos no se declararon.
type Interaction struct {
	OpenIn        OpenIn
	DownloadsRoot string
	// Keys son los atajos declarados; un valor vacío desactiva el atajo.
	Keys       map[KeyAction]KittyKey
	Workspaces map[string]WorkspaceInteraction
}

// Key es el atajo efectivo de action, o "" si está desactivado.
func (i Interaction) Key(action KeyAction) KittyKey {
	if k, ok := i.Keys[action]; ok {
		return k
	}
	return defaultKeys[action]
}

// OpenInFor es el lugar efectivo de `yoby view` en el workspace ws.
func (i Interaction) OpenInFor(ws string) (OpenIn, Origin) {
	if w := i.Workspaces[ws].OpenIn; w != "" {
		return w, OriginWorkspace
	}
	if i.OpenIn != "" {
		return i.OpenIn, OriginLocal
	}
	return DefaultOpenIn, OriginDefault
}

// DownloadsFor es la carpeta de descargas efectiva del workspace ws, con `~/`
// expandido con home. defaultRoot da la de DefaultDownloadsRoot y solo se
// llama si se hereda el valor por defecto.
func (i Interaction) DownloadsFor(ws, home string, defaultRoot func() (string, error)) (string, Origin, error) {
	if w := i.Workspaces[ws].Downloads; w != "" {
		return ExpandHome(w, home), OriginWorkspace, nil
	}
	if i.DownloadsRoot != "" {
		return filepath.Join(ExpandHome(i.DownloadsRoot, home), ws), OriginLocal, nil
	}
	root, err := defaultRoot()
	if err != nil {
		return "", OriginDefault, err
	}
	return filepath.Join(root, ws), OriginDefault, nil
}

type rawInteraction struct {
	OpenIn        *string                            `toml:"open_in"`
	DownloadsRoot *string                            `toml:"downloads_root"`
	Keys          rawInteractionKeys                 `toml:"keys"`
	Workspaces    map[string]rawWorkspaceInteraction `toml:"workspaces"`
}

type rawInteractionKeys struct {
	View                  *string `toml:"view"`
	ViewFloating          *string `toml:"view_floating"`
	ViewRight             *string `toml:"view_right"`
	ViewDown              *string `toml:"view_down"`
	ViewTab               *string `toml:"view_tab"`
	DownloadOpen          *string `toml:"download_open"`
	DownloadCopy          *string `toml:"download_copy"`
	ViewClipboard         *string `toml:"view_clipboard"`
	DownloadOpenClipboard *string `toml:"download_open_clipboard"`
	DownloadCopyClipboard *string `toml:"download_copy_clipboard"`
	Control               *string `toml:"control"`
}

func (k rawInteractionKeys) byAction() map[KeyAction]*string {
	return map[KeyAction]*string{
		KeyView: k.View, KeyViewFloating: k.ViewFloating, KeyViewRight: k.ViewRight,
		KeyViewDown: k.ViewDown, KeyViewTab: k.ViewTab, KeyDownloadOpen: k.DownloadOpen,
		KeyDownloadCopy: k.DownloadCopy, KeyViewClipboard: k.ViewClipboard,
		KeyDownloadOpenClipboard: k.DownloadOpenClipboard, KeyDownloadCopyClipboard: k.DownloadCopyClipboard,
		KeyControl: k.Control,
	}
}

type rawWorkspaceInteraction struct {
	OpenIn    *string `toml:"open_in"`
	Downloads *string `toml:"downloads"`
}

// parseInteraction valida la tabla `[interaction]` leída de local.toml.
func parseInteraction(file string, raw *rawInteraction) (Interaction, error) {
	out := Interaction{Keys: map[KeyAction]KittyKey{}, Workspaces: map[string]WorkspaceInteraction{}}
	if raw == nil {
		return out, nil
	}
	fail := func(field string, err error) (Interaction, error) {
		return Interaction{}, &LocalConfigError{File: file, Field: field, Message: fmt.Sprintf("campo %s: %s", field, err.Error())}
	}
	if raw.OpenIn != nil {
		v, err := ParseOpenIn(*raw.OpenIn)
		if err != nil {
			return fail("interaction.open_in", err)
		}
		out.OpenIn = v
	}
	if raw.DownloadsRoot != nil {
		if err := ValidateAbsOrHome(*raw.DownloadsRoot); err != nil {
			return fail("interaction.downloads_root", err)
		}
		out.DownloadsRoot = *raw.DownloadsRoot
	}
	keys := raw.Keys.byAction()
	for _, action := range KeyActions {
		v := keys[action]
		if v == nil {
			continue
		}
		k, err := ParseKey(*v)
		if err != nil {
			return fail("interaction.keys."+string(action), err)
		}
		out.Keys[action] = k
	}
	for _, ws := range slices.Sorted(maps.Keys(raw.Workspaces)) {
		rw := raw.Workspaces[ws]
		var w WorkspaceInteraction
		if rw.OpenIn != nil {
			v, err := ParseOpenIn(*rw.OpenIn)
			if err != nil {
				return fail("interaction.workspaces."+ws+".open_in", err)
			}
			w.OpenIn = v
		}
		if rw.Downloads != nil {
			if err := ValidateAbsOrHome(*rw.Downloads); err != nil {
				return fail("interaction.workspaces."+ws+".downloads", err)
			}
			w.Downloads = *rw.Downloads
		}
		out.Workspaces[ws] = w
	}
	return out, nil
}

// ParseUserDirs lee XDG_DOWNLOAD_DIR de un `user-dirs.dirs` (xdg-user-dirs):
// una ruta absoluta o que empieza con `$HOME/`, que se reemplaza por home.
// Sin la línea, o con un valor de otra forma, devuelve false.
func ParseUserDirs(data []byte, home string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	found, ok := "", false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		value, isDL := strings.CutPrefix(line, "XDG_DOWNLOAD_DIR=")
		if !isDL {
			continue
		}
		v, err := strconv.Unquote(strings.TrimSpace(value))
		if err != nil {
			continue
		}
		switch {
		case v == "$HOME":
			found, ok = home, home != ""
		case strings.HasPrefix(v, "$HOME/"):
			found, ok = filepath.Join(home, strings.TrimPrefix(v, "$HOME/")), home != ""
		case filepath.IsAbs(v) && !strings.Contains(v, "$"):
			found, ok = filepath.Clean(v), true
		}
	}
	if !ok || HasControlChars(found) {
		return "", false
	}
	return found, true
}

// DefaultDownloadsRoot es la carpeta de descargas de yoby sin
// configuración: `<descargas>/yoby`, con `<descargas>` de
// `$XDG_CONFIG_HOME/user-dirs.dirs` (o `~/.config/user-dirs.dirs`) o, si no,
// `~/Downloads`.
func DefaultDownloadsRoot(home string) (string, error) {
	if home == "" {
		return "", errors.New("no se pudo determinar el directorio home")
	}
	cfgDir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgDir == "" {
		cfgDir = filepath.Join(home, ".config")
	}
	data, err := os.ReadFile(filepath.Join(cfgDir, "user-dirs.dirs"))
	if err == nil {
		if dl, ok := ParseUserDirs(data, home); ok {
			return filepath.Join(dl, "yoby"), nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("no se pudo leer user-dirs.dirs: %w", err)
	}
	return filepath.Join(home, "Downloads", "yoby"), nil
}
