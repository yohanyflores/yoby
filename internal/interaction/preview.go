package interaction

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/bmp"
	"golang.org/x/image/webp"
)

// Vista previa de un archivo de inbox/ (ADR-0048). El contenido lo controla
// el contenedor: aquí se decide qué es, y se deja listo para mostrarlo.

const (
	// PreviewHead es cuánto se lee primero de un archivo.
	PreviewHead = 64 << 10
	// MaxPreviewImage es el tamaño máximo de una imagen que se dibuja.
	MaxPreviewImage = 10 << 20
	// MaxPreviewPixels es el máximo de píxeles de una imagen que se dibuja.
	MaxPreviewPixels = 40_000_000
	// maxPreviewSide es el lado máximo de la imagen que se devuelve: más
	// grande no se ve mejor en una terminal y ocupa memoria.
	maxPreviewSide = 1600
	// PreviewSVGSide es el lado de la imagen en la que se dibuja un SVG.
	PreviewSVGSide = 1024
	// maxPreviewLines y maxPreviewRunes acotan el texto que se devuelve.
	maxPreviewLines = 500
	maxPreviewRunes = 1000
)

// typeNames son los nombres de los tipos que reconoce viewerSignature.
var typeNames = map[string]string{
	"image/png": "imagen PNG", "image/jpeg": "imagen JPEG", "image/gif": "imagen GIF",
	"image/webp": "imagen WebP", "image/bmp": "imagen BMP",
	"pdf": "PDF", "mp3": "audio MP3", "ogg": "audio Ogg", "flac": "audio FLAC", "wav": "audio WAV",
	"mp4": "video MP4", "matroska": "video Matroska",
}

// SVGTypeName es el tipo de un SVG dibujado.
const SVGTypeName = "imagen SVG"

// TypeName es el tipo de un archivo por su cabecera («imagen PNG», «PDF»), o
// "" si no lo reconoce.
func TypeName(header []byte) string { return typeNames[viewerSignature(header)] }

// DrawableImage dice si la cabecera es de una imagen que lee DecodePreview.
func DrawableImage(header []byte) bool { return ClipboardImageType(header) != "" }

// IsSVG dice si head, el comienzo de un texto, es de un SVG: un XML cuyo
// primer elemento es svg.
func IsSVG(head []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(head, []byte("\ufeff"))))
	for {
		tok, err := d.RawToken()
		if err != nil {
			return false
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			return tok.Name.Local == "svg"
		case xml.CharData:
			if len(bytes.TrimSpace(tok)) > 0 {
				return false
			}
		case xml.EndElement:
			return false
		}
	}
}

// ErrImageTooBig indica una imagen con más de MaxPreviewPixels.
var ErrImageTooBig = errors.New("la imagen tiene más de 40 megapíxeles")

// DecodePreview lee una imagen PNG, JPEG, GIF (el primer cuadro), WebP sin
// animación o BMP y la devuelve reducida, si hace falta, sin cambiar su proporción, con su tamaño
// original. El encabezado dice cuántos píxeles tiene, y con más de
// MaxPreviewPixels no se decodifica.
func DecodePreview(data []byte) (img image.Image, size image.Point, err error) {
	var config func() (image.Config, error)
	var decode func() (image.Image, error)
	switch ClipboardImageType(data) {
	case "image/png":
		config = func() (image.Config, error) { return png.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return png.Decode(bytes.NewReader(data)) }
	case "image/jpeg":
		config = func() (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return jpeg.Decode(bytes.NewReader(data)) }
	case "image/gif":
		config = func() (image.Config, error) { return gif.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return gif.Decode(bytes.NewReader(data)) }
	case "image/webp":
		config = func() (image.Config, error) { return webp.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return webp.Decode(bytes.NewReader(data)) }
	case "image/bmp":
		config = func() (image.Config, error) { return bmp.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return bmp.Decode(bytes.NewReader(data)) }
	default:
		return nil, image.Point{}, errors.New("no es una imagen de un tipo conocido")
	}
	c, err := config()
	if err != nil {
		return nil, image.Point{}, err
	}
	size = image.Pt(c.Width, c.Height)
	if c.Width <= 0 || c.Height <= 0 {
		return nil, size, errors.New("la imagen no tiene píxeles")
	}
	if int64(c.Width)*int64(c.Height) > MaxPreviewPixels {
		return nil, size, ErrImageTooBig
	}
	if img, err = decode(); err != nil {
		return nil, size, err
	}
	return shrink(img, maxPreviewSide), size, nil
}

// shrink reduce img, promediando sus píxeles, para que ningún lado pase de
// side. Una que ya entra queda igual.
func shrink(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side {
		return img
	}
	nw, nh := side, max(1, h*side/max(w, 1))
	if h > w {
		nw, nh = max(1, w*side/h), side
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	at := func(x, y int) color.RGBA64 { return color.RGBA64Model.Convert(img.At(x, y)).(color.RGBA64) }
	if fast, ok := img.(image.RGBA64Image); ok {
		at = fast.RGBA64At
	}
	for y := range nh {
		y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+max((y+1)*h/nh, y*h/nh+1)
		for x := range nw {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := at(sx, sy)
					r, g, bl, a, n = r+uint64(c.R), g+uint64(c.G), bl+uint64(c.B), a+uint64(c.A), n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), uint8(a / n >> 8)})
		}
	}
	return out
}

// PreviewText son las primeras líneas de un archivo de texto UTF-8, listas
// para mostrar: sin tabulaciones y con los caracteres de control escapados.
// head es su comienzo, y more dice si el archivo sigue después: entonces un
// carácter cortado al final de head no cuenta. cut dice si hay más texto que
// el devuelto. Lo que no es texto, o es un PDF, da ok = false.
func PreviewText(head []byte, more bool) (lines []string, cut, ok bool) {
	if viewerSignature(head) == "pdf" {
		return nil, false, false
	}
	if more {
		head = trimPartialRune(head)
	}
	var check TextChecker
	_, _ = check.Write(head)
	if !check.Valid() {
		return nil, false, false
	}
	text := strings.TrimPrefix(string(head), "\ufeff")
	if text == "" {
		return []string{}, more, true
	}
	if !more {
		text = strings.TrimSuffix(text, "\n")
	}
	lines = strings.Split(text, "\n")
	cut = more
	if len(lines) > maxPreviewLines {
		lines, cut = lines[:maxPreviewLines], true
	}
	for i, l := range lines {
		lines[i] = escapeLine(strings.TrimSuffix(l, "\r"))
	}
	return lines, cut, true
}

// trimPartialRune quita de p un último carácter UTF-8 incompleto.
func trimPartialRune(p []byte) []byte {
	for i := 1; i < utf8.UTFMax && i <= len(p); i++ {
		if tail := p[len(p)-i:]; utf8.RuneStart(tail[0]) {
			if !utf8.FullRune(tail) {
				return p[:len(p)-i]
			}
			break
		}
	}
	return p
}

// escapeLine es una línea sin nada que la terminal interprete: las
// tabulaciones pasan a espacios y lo que no se puede imprimir (los controles,
// y los que cambian el sentido del texto) va escapado. Una línea muy larga
// termina en «…».
func escapeLine(l string) string {
	var b strings.Builder
	n := 0
	for _, r := range l {
		if n == maxPreviewRunes {
			b.WriteRune('…')
			break
		}
		n++
		switch {
		case r == '\t':
			b.WriteString("    ")
		case unicode.Is(unicode.Zs, r):
			b.WriteByte(' ')
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
