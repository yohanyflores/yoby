// Package interaction es el núcleo puro de `yoby send` y `yoby receive`
// (ADR-0028): nombres en inbox/, lectura de una lista de archivos del
// portapapeles, elección entre archivos e imagen, y el texto de las rutas.
// No lee el disco ni ejecuta nada.
package interaction

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ContainerInbox es la carpeta de entrada vista desde el contenedor.
const ContainerInbox = "/workspace/inbox"

// ContainerWorkDir es la carpeta desde la que parte una ruta relativa de
// `yoby receive`.
const ContainerWorkDir = "/workspace"

// URIListType es el tipo MIME de una lista de archivos copiados.
const URIListType = "text/uri-list"

// emptyNamePrefix encabeza un nombre vacío o que empieza con un punto.
const emptyNamePrefix = "file"

// maxNameBytes acota el nombre limpio, para que quepa con el sufijo -N
// dentro del máximo de un nombre de archivo (255 bytes).
const maxNameBytes = 200

// MaxSuffix es el último sufijo -N que se prueba antes de rendirse.
const MaxSuffix = 999

// SanitizeName reduce el nombre base de name a letras, dígitos, `.`, `_` y
// `-`: el resto de los caracteres pasa a `-`. Un nombre vacío o que empieza
// con `.` recibe el prefijo `file`. Un nombre largo se acorta conservando la
// extensión.
func SanitizeName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "/" || name == "." || name == ".." {
		name = ""
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if out == "" || strings.HasPrefix(out, ".") {
		out = emptyNamePrefix + out
	}
	if len(out) > maxNameBytes {
		stem, ext := splitExt(out)
		if len(ext) > maxNameBytes/2 {
			ext = ""
			stem = out
		}
		out = stem[:maxNameBytes-len(ext)] + ext
	}
	return out
}

// CandidateName es el nombre del intento n: el mismo nombre para n = 0 y,
// después, con `-n` antes de la extensión (`foto.png` → `foto-1.png`).
func CandidateName(name string, n int) string {
	if n <= 0 {
		return name
	}
	stem, ext := splitExt(name)
	return stem + "-" + strconv.Itoa(n) + ext
}

// splitExt separa la extensión (desde el último punto, si no es el primer
// carácter) del resto del nombre.
func splitExt(name string) (string, string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return name, ""
	}
	return name[:i], name[i:]
}

// ErrNotFileList indica una lista con alguna URI que no es un archivo local.
var ErrNotFileList = errors.New("la lista tiene URIs que no son archivos locales")

// ParseURIList lee una `text/uri-list` (RFC 2483): ignora las líneas vacías
// y los comentarios (`#`), y devuelve la ruta de cada `file://`, con los
// escapes `%` resueltos. Una URI que no es `file://` de esta máquina da
// ErrNotFileList; una lista sin URIs, una lista vacía.
func ParseURIList(data []byte) ([]string, error) {
	var paths []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || !strings.EqualFold(u.Scheme, "file") {
			return nil, fmt.Errorf("%w: %q", ErrNotFileList, line)
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return nil, fmt.Errorf("%w: %q es de otra máquina", ErrNotFileList, line)
		}
		if u.Path == "" || !strings.HasPrefix(u.Path, "/") || strings.ContainsRune(u.Path, 0) {
			return nil, fmt.Errorf("%w: %q no tiene una ruta absoluta", ErrNotFileList, line)
		}
		paths = append(paths, u.Path)
	}
	return paths, nil
}

// imagePreference ordena los tipos de imagen preferidos; después, cualquier
// otro `image/*`.
var imagePreference = []string{"image/png", "image/jpeg", "image/webp", "image/gif", "image/bmp", "image/tiff", "image/avif"}

// ImageType devuelve el tipo de imagen preferido entre types, o "".
func ImageType(types []string) string {
	for _, want := range imagePreference {
		if slices.Contains(types, want) {
			return want
		}
	}
	for _, t := range types {
		if strings.HasPrefix(t, "image/") && len(t) > len("image/") {
			return t
		}
	}
	return ""
}

// HasURIList dice si types ofrece una lista de archivos.
func HasURIList(types []string) bool {
	return slices.Contains(types, URIListType)
}

// ChoiceKind dice qué se envía del portapapeles.
type ChoiceKind int

const (
	// ChoiceNone: no hay nada que enviar.
	ChoiceNone ChoiceKind = iota
	// ChoiceFiles: los archivos de una lista, que requieren confirmación.
	ChoiceFiles
	// ChoiceImage: la imagen, sin confirmar.
	ChoiceImage
)

// Choice es lo que se envía del portapapeles.
type Choice struct {
	Kind ChoiceKind
	// Files son las rutas de la lista (ChoiceFiles).
	Files []string
	// ImageType es el tipo MIME de la imagen (ChoiceImage).
	ImageType string
}

// NeedsConfirmation dice si el usuario debe confirmar en el host antes de
// enviar: siempre para una lista de archivos, que pudo escribir el
// workspace.
func (c Choice) NeedsConfirmation() bool { return c.Kind == ChoiceFiles }

// Choose elige entre los archivos de la lista y la imagen (spec «Enviar el
// portapapeles del host»). uriList es el contenido de `text/uri-list`, o nil
// si no se ofrece. Una lista solo de `file://` gana, aunque haya una imagen;
// si no (URIs de otro tipo o sin lista), se envía la imagen si la hay.
func Choose(types []string, uriList []byte) Choice {
	if uriList != nil {
		if files, err := ParseURIList(uriList); err == nil && len(files) > 0 {
			return Choice{Kind: ChoiceFiles, Files: files}
		}
	}
	if img := ImageType(types); img != "" {
		return Choice{Kind: ChoiceImage, ImageType: img}
	}
	return Choice{Kind: ChoiceNone}
}

// imageExtensions son las extensiones de los tipos de imagen conocidos.
var imageExtensions = map[string]string{
	"image/png":     "png",
	"image/jpeg":    "jpg",
	"image/jpg":     "jpg",
	"image/webp":    "webp",
	"image/gif":     "gif",
	"image/bmp":     "bmp",
	"image/x-bmp":   "bmp",
	"image/tiff":    "tiff",
	"image/avif":    "avif",
	"image/svg+xml": "svg",
	"image/heic":    "heic",
}

// Extension devuelve la extensión de un tipo MIME de imagen: la conocida o,
// si no, las letras y dígitos del subtipo; sin ellos, `img`.
func Extension(mime string) string {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	if ext, ok := imageExtensions[mime]; ok {
		return ext
	}
	_, sub, _ := strings.Cut(mime, "/")
	sub = strings.TrimPrefix(sub, "x-")
	var b strings.Builder
	for _, r := range sub {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 || b.Len() > 10 {
		return "img"
	}
	return b.String()
}

// ClipboardImageName es el nombre de una imagen del portapapeles:
// `clipboard-<AAAAMMDD>-<HHMMSS>.<ext>`, con la hora local de t.
func ClipboardImageName(t time.Time, mime string) string {
	return "clipboard-" + t.Format("20060102-150405") + "." + Extension(mime)
}

// InboxPath es la ruta en el contenedor de un archivo de inbox/.
func InboxPath(name string) string {
	return ContainerInbox + "/" + name
}

// PathsText es el texto que se escribe en la sesión: las rutas separadas por
// un espacio y con un espacio al final. Los nombres de inbox/ no tienen
// espacios ni comillas, así que no se escapan.
func PathsText(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return strings.Join(paths, " ") + " "
}

// ContainerPath es la ruta de `yoby receive` en el contenedor: una relativa
// parte de /workspace.
func ContainerPath(p string) string {
	if !strings.HasPrefix(p, "/") {
		p = ContainerWorkDir + "/" + p
	}
	return path.Clean(p)
}

// DisplayPath muestra una ruta en una línea, sin ambigüedad: con un carácter
// de control (un salto de línea dentro de un nombre, por ejemplo) va entre
// comillas y escapada.
func DisplayPath(p string) string {
	for _, r := range p {
		if unicode.IsControl(r) || !unicode.IsPrint(r) && r != ' ' {
			return strconv.Quote(p)
		}
	}
	return p
}

// EscapeMarkup escapa el marcado que interpreta un notificador del
// escritorio en el cuerpo de una notificación.
func EscapeMarkup(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
