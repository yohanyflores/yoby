package interaction

import (
	"errors"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Rutas señaladas (ADR-0031): las que el usuario elige en la ventana del
// workspace o copia al portapapeles del host, para abrirlas en la sesión o
// traerlas al host.

// MaxPointedBytes es el tamaño máximo de una ruta del portapapeles.
const MaxPointedBytes = 4096

// ContainerRepositories es la carpeta de los repositorios en el contenedor.
const ContainerRepositories = "/workspace/repositories"

// ErrInvalidPointed indica un texto que no tiene forma de ruta. Su mensaje
// nunca incluye el texto: pudo ser cualquier cosa que copió el usuario.
var ErrInvalidPointed = errors.New("lo copiado no parece una ruta: tiene que ser una sola línea, con una / o una extensión, sin caracteres de control y de 4096 bytes como máximo")

// Pointed es una ruta señalada con sus dos lecturas posibles.
type Pointed struct {
	// Full es el texto completo, que gana si existe como archivo.
	Full string
	// Path es la ruta sin el sufijo `:línea[:columna]`; sin sufijo, igual a
	// Full.
	Path string
	// Line es la línea del sufijo, o 0 sin sufijo.
	Line int
}

// HasSuffix dice si el texto tenía un sufijo de línea.
func (p Pointed) HasSuffix() bool { return p.Line > 0 }

// ParsePointed separa de raw un sufijo `:línea` o `:línea:columna` de
// dígitos, con una línea mayor que 0 y un nombre antes. Un texto vacío o con
// un byte nulo da ErrInvalidPointed.
func ParsePointed(raw string) (Pointed, error) {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return Pointed{}, ErrInvalidPointed
	}
	p := Pointed{Full: raw, Path: raw}
	rest, last, ok := cutDigitsSuffix(raw)
	if !ok {
		return p, nil
	}
	line := last
	if r2, prev, ok2 := cutDigitsSuffix(rest); ok2 {
		rest, line = r2, prev
	}
	n, err := strconv.Atoi(line)
	if err != nil || n <= 0 || rest == "" || strings.HasSuffix(rest, "/") {
		return p, nil
	}
	p.Path, p.Line = rest, n
	return p, nil
}

// cutDigitsSuffix separa de s un `:<dígitos>` final.
func cutDigitsSuffix(s string) (string, string, bool) {
	i := strings.LastIndexByte(s, ':')
	if i < 0 || i == len(s)-1 {
		return s, "", false
	}
	digits := s[i+1:]
	if len(digits) > 9 {
		return s, "", false
	}
	for j := 0; j < len(digits); j++ {
		if digits[j] < '0' || digits[j] > '9' {
			return s, "", false
		}
	}
	return s[:i], digits, true
}

// ClipboardPath valida que el texto del portapapeles tenga forma de ruta
// (ADR-0031): quitando un salto de línea final, una sola línea de UTF-8 sin
// caracteres de control ni separadores de línea o párrafo (U+2028, U+2029), de MaxPointedBytes o menos, con una `/` o con una
// extensión en el nombre. El error nunca incluye el texto.
func ClipboardPath(text string) (string, error) {
	text = strings.TrimSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\r")
	if text == "" || len(text) > MaxPointedBytes || !utf8.ValidString(text) {
		return "", ErrInvalidPointed
	}
	for _, r := range text {
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) {
			return "", ErrInvalidPointed
		}
	}
	if strings.ContainsRune(text, '/') {
		return text, nil
	}
	if _, ext := splitExt(text); len(ext) > 1 {
		return text, nil
	}
	return "", ErrInvalidPointed
}

// Candidates son los lugares donde se busca una lectura de una ruta
// señalada, en orden.
type Candidates struct {
	// First gana si es un archivo regular: la ruta absoluta, o la relativa
	// en la carpeta del panel con foco. Vacío si no hay carpeta del panel.
	First string
	// Repos son las rutas dentro de cada repositorio, que solo se miran si
	// First no es un archivo regular: más de una es ambigua.
	Repos []string
}

// All son todas las rutas, sin repetir, en orden.
func (c Candidates) All() []string {
	var out []string
	if c.First != "" {
		out = append(out, c.First)
	}
	for _, r := range c.Repos {
		if r != c.First {
			out = append(out, r)
		}
	}
	return out
}

// PointedCandidates devuelve dónde buscar p en el contenedor (ADR-0031): una
// ruta absoluta, tal cual; una relativa, en paneCwd si se conoce (absoluta),
// y en cada repositorio de repos (sus nombres, bajo
// ContainerRepositories).
func PointedCandidates(p, paneCwd string, repos []string) Candidates {
	if strings.HasPrefix(p, "/") {
		return Candidates{First: path.Clean(p)}
	}
	var c Candidates
	if strings.HasPrefix(paneCwd, "/") {
		c.First = path.Join(paneCwd, p)
	}
	for _, r := range repos {
		c.Repos = append(c.Repos, path.Join(ContainerRepositories, r, p))
	}
	return c
}

// OpenKind dice cómo se abre en el host un archivo traído.
type OpenKind string

const (
	// OpenViewer: con su visor, con xdg-open.
	OpenViewer OpenKind = "viewer"
	// OpenText: con la aplicación de text/plain.
	OpenText OpenKind = "text"
	// OpenImage: un SVG, con la aplicación de image/png (nunca con la de
	// image/svg+xml, que suele ser un navegador).
	OpenImage OpenKind = "image"
	// OpenNone: no se abre; una notificación ofrece opciones.
	OpenNone OpenKind = "none"
)

// OpenHeaderSize es cuántos bytes del comienzo necesita HostOpenKind.
const OpenHeaderSize = 64

// viewerTypes son, por firma, las extensiones que corresponden a cada tipo
// con visor (ADR-0031, lista cerrada).
var viewerTypes = map[string][]string{
	"image/png":  {"png"},
	"image/jpeg": {"jpg", "jpeg"},
	"image/gif":  {"gif"},
	"image/webp": {"webp"},
	"image/bmp":  {"bmp"},
	"pdf":        {"pdf"},
	"mp3":        {"mp3"},
	"ogg":        {"ogg", "oga", "opus"},
	"flac":       {"flac"},
	"wav":        {"wav"},
	"mp4":        {"mp4", "m4v"},
	"matroska":   {"webm", "mkv"},
}

// viewerSignature reconoce por la cabecera un tipo con visor.
func viewerSignature(header []byte) string {
	if t := ClipboardImageType(header); t != "" {
		return t
	}
	h := string(header)
	switch {
	case strings.HasPrefix(h, "%PDF-"):
		return "pdf"
	case strings.HasPrefix(h, "ID3"),
		len(h) >= 2 && h[0] == '\xff' && (h[1] == '\xfb' || h[1] == '\xf3' || h[1] == '\xf2'):
		return "mp3"
	case strings.HasPrefix(h, "OggS"):
		return "ogg"
	case strings.HasPrefix(h, "fLaC"):
		return "flac"
	case len(h) >= 12 && h[:4] == "RIFF" && h[8:12] == "WAVE":
		return "wav"
	case len(h) >= 12 && h[4:8] == "ftyp":
		return "mp4"
	case strings.HasPrefix(h, "\x1a\x45\xdf\xa3"):
		return "matroska"
	}
	return ""
}

// HostOpenKind decide cómo abrir en el host un archivo publicado con el
// nombre name (ADR-0031): con visor si su cabecera es de un tipo de la lista
// y la extensión de name corresponde a ese tipo; si no, como texto si isText
// (TextChecker sobre el archivo entero); si no, no se abre.
func HostOpenKind(header []byte, name string, isText bool) OpenKind {
	if sig := viewerSignature(header); sig != "" {
		_, ext := splitExt(path.Base(name))
		ext = strings.ToLower(strings.TrimPrefix(ext, "."))
		for _, want := range viewerTypes[sig] {
			if ext == want {
				return OpenViewer
			}
		}
	}
	if isText {
		if _, ext := splitExt(path.Base(name)); strings.EqualFold(ext, ".svg") {
			return OpenImage
		}
		return OpenText
	}
	return OpenNone
}

// TextChecker comprueba, en flujo, que todo lo escrito sea UTF-8 válido sin
// bytes nulos, incluido un carácter partido entre dos escrituras. Write nunca
// falla.
type TextChecker struct {
	pending []byte
	bad     bool
}

func (t *TextChecker) Write(p []byte) (int, error) {
	if t.bad {
		return len(p), nil
	}
	buf := p
	if len(t.pending) > 0 {
		buf = append(t.pending, p...)
		t.pending = nil
	}
	for i := 0; i < len(buf); {
		c := buf[i]
		if c == 0 {
			t.bad = true
			return len(p), nil
		}
		if c < utf8.RuneSelf {
			i++
			continue
		}
		if !utf8.FullRune(buf[i:]) {
			t.pending = append([]byte(nil), buf[i:]...)
			break
		}
		r, size := utf8.DecodeRune(buf[i:])
		if r == utf8.RuneError && size <= 1 {
			t.bad = true
			return len(p), nil
		}
		i += size
	}
	return len(p), nil
}

// Valid dice si todo lo escrito es texto: UTF-8 válido, sin bytes nulos y
// sin un carácter cortado al final.
func (t *TextChecker) Valid() bool { return !t.bad && len(t.pending) == 0 }

// FreeName es el nombre del intento n de una descarga: CandidateName.
func FreeName(name string, n int) string { return CandidateName(name, n) }
