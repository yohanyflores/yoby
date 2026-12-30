// Package interaction es el núcleo puro de `yoby send`, `yoby receive`,
// `yoby forward` (forward.go, ADR-0030) e
// `yoby inbox` (ADR-0028, ADR-0029): nombres en inbox/, lectura y escritura
// de una lista de archivos del portapapeles, elección entre archivos e
// imagen, el texto de las rutas, el tipo de una imagen por su contenido y la
// elección por antigüedad. No lee el disco ni ejecuta nada.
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

// DisplayLines muestra un texto ajeno de varias líneas, como la salida de un
// programa: los tabuladores van como espacios y los demás caracteres de
// control, escapados.
func DisplayLines(s string) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case unicode.IsControl(r) || !unicode.IsPrint(r) && !unicode.IsSpace(r):
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EscapeMarkup escapa el marcado que interpreta un notificador del
// escritorio en el cuerpo de una notificación.
func EscapeMarkup(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// ReusableName dice si name es un nombre que yoby podría crear en inbox/
// (ADR-0029, «Candidatos»): solo letras, dígitos, `.`, `_` y `-`, sin `.`
// inicial. Solo un archivo con un nombre así se reusa, para que la ruta
// pegada sea siempre una palabra sin controles.
func ReusableName(name string) bool {
	if name == "" || name[0] == '.' || len(name) > 255 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// ErrInvalidAge indica un plazo de `--older-than` que no es `<n>d`, `<n>h`
// ni `<n>m` con n > 0.
var ErrInvalidAge = errors.New("plazo inválido: se espera <n>d, <n>h o <n>m, con n mayor que 0")

// maxAge acota un plazo para que no desborde time.Duration.
const maxAge = 100 * 365 * 24 * time.Hour

// ParseAge lee un plazo de `--older-than`: `<n>d` (días), `<n>h` (horas) o
// `<n>m` (minutos), con n entero mayor que 0. Cualquier otra forma da
// ErrInvalidAge.
func ParseAge(s string) (time.Duration, error) {
	if len(s) < 2 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidAge, s)
	}
	var unit time.Duration
	switch s[len(s)-1] {
	case 'd':
		unit = 24 * time.Hour
	case 'h':
		unit = time.Hour
	case 'm':
		unit = time.Minute
	default:
		return 0, fmt.Errorf("%w: %q", ErrInvalidAge, s)
	}
	digits := s[:len(s)-1]
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, fmt.Errorf("%w: %q", ErrInvalidAge, s)
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n <= 0 || n > int64(maxAge/unit) {
		return 0, fmt.Errorf("%w: %q", ErrInvalidAge, s)
	}
	return time.Duration(n) * unit, nil
}

// SelectOld elige, conservando el orden, los elementos de items modificados
// antes de cutoff, o todos con all.
func SelectOld[T any](items []T, modTime func(T) time.Time, cutoff time.Time, all bool) []T {
	var out []T
	for _, it := range items {
		if all || modTime(it).Before(cutoff) {
			out = append(out, it)
		}
	}
	return out
}

// ImageHeaderSize es cuántos bytes del comienzo de un archivo necesita
// ClipboardImageType.
const ImageHeaderSize = 32

// ClipboardImageType reconoce por su cabecera una imagen PNG, JPEG, GIF,
// WebP o BMP y devuelve su tipo MIME; para cualquier otro contenido, "".
func ClipboardImageType(header []byte) string {
	h := string(header)
	switch {
	case strings.HasPrefix(h, "\x89PNG\r\n\x1a\n"):
		return "image/png"
	case strings.HasPrefix(h, "\xff\xd8\xff"):
		return "image/jpeg"
	case strings.HasPrefix(h, "GIF87a"), strings.HasPrefix(h, "GIF89a"):
		return "image/gif"
	case len(h) >= 12 && h[:4] == "RIFF" && h[8:12] == "WEBP":
		return "image/webp"
	case isBMP(header):
		return "image/bmp"
	}
	return ""
}

// isBMP reconoce la cabecera de un BMP: `BM` y, en el byte 14, el tamaño de
// una de las cabeceras DIB conocidas. Solo `BM` lo tendría cualquier texto
// que empiece así.
func isBMP(h []byte) bool {
	if len(h) < 18 || h[0] != 'B' || h[1] != 'M' {
		return false
	}
	dib := uint32(h[14]) | uint32(h[15])<<8 | uint32(h[16])<<16 | uint32(h[17])<<24
	switch dib {
	case 12, 40, 52, 56, 64, 108, 124:
		return true
	}
	return false
}

// FileURIList arma una `text/uri-list` (RFC 2483) con una URI `file://` por
// ruta absoluta, con los caracteres reservados escapados con `%`, y cada
// línea terminada en `\r\n`.
func FileURIList(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		u := url.URL{Scheme: "file", Path: p}
		b.WriteString(u.String())
		b.WriteString("\r\n")
	}
	return b.String()
}
