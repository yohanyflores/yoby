package interaction

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func TestPreviewText(t *testing.T) {
	long := strings.Repeat("a", maxPreviewRunes+5)
	cases := map[string]struct {
		in    string
		more  bool
		lines []string
		cut   bool
		ok    bool
	}{
		"normal":             {"uno\ndos\n", false, []string{"uno", "dos"}, false, true},
		"crlf y tabulación":  {"a\tb\r\nc", false, []string{"a    b", "c"}, false, true},
		"vacío":              {"", false, []string{}, false, true},
		"sigue":              {"uno\ndos", true, []string{"uno", "dos"}, true, true},
		"secuencias":         {"\x1b[31mrojo\x1b]0;t\x07\u009b", false, []string{`\x1b[31mrojo\x1b]0;t\x07\x9b`}, false, true},
		"sentido del texto":  {"a\u202eb", false, []string{`a\u202eb`}, false, true},
		"bom":                {"\ufeffhola", false, []string{"hola"}, false, true},
		"carácter cortado":   {"ñandú 😀"[:len("ñandú 😀")-2], true, []string{"ñandú "}, true, true},
		"cortado sin seguir": {"ñandú 😀"[:len("ñandú 😀")-2], false, nil, false, false},
		"nulo":               {"a\x00b", false, nil, false, false},
		"latin1":             {"a\xf1o", true, nil, false, false},
		"svg":                {"<svg/>", false, []string{"<svg/>"}, false, true},
		"pdf":                {"%PDF-1.7\nhola", false, nil, false, false},
		"línea larga":        {long, false, []string{long[:maxPreviewRunes] + "…"}, false, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			lines, cut, ok := PreviewText([]byte(c.in), c.more)
			if ok != c.ok || cut != c.cut || !slices.Equal(lines, c.lines) {
				t.Fatalf("lines = %q, cut = %v, ok = %v", lines, cut, ok)
			}
		})
	}
	lines, cut, ok := PreviewText([]byte(strings.Repeat("x\n", maxPreviewLines+1)), false)
	if len(lines) != maxPreviewLines || !cut || !ok {
		t.Fatalf("%d líneas, cut = %v, ok = %v", len(lines), cut, ok)
	}
}

func TestDecodePreview(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2*maxPreviewSide, 100))
	for y := range 100 {
		for x := range 2 * maxPreviewSide {
			src.SetNRGBA(x, y, color.NRGBA{200, 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	img, size, err := DecodePreview(buf.Bytes())
	if err != nil || size != image.Pt(2*maxPreviewSide, 100) || img.Bounds() != image.Rect(0, 0, maxPreviewSide, 50) {
		t.Fatalf("img = %v, size = %v, err = %v", img, size, err)
	}
	if r, g, _, a := img.At(10, 10).RGBA(); r>>8 != 200 || g != 0 || a != 0xffff {
		t.Fatalf("color = %v", img.At(10, 10))
	}
	if _, _, err := DecodePreview(buf.Bytes()[:200]); err == nil || errors.Is(err, ErrImageTooBig) {
		t.Fatalf("dañada: %v", err)
	}
	if _, _, err := DecodePreview([]byte("hola")); err == nil {
		t.Fatal("aceptó un texto")
	}
}

func TestIsSVG(t *testing.T) {
	for in, want := range map[string]bool{
		`<svg/>`: true,
		"\ufeff<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- hecho a mano -->\n<!DOCTYPE svg [<!ENTITY a \"b\">]>\n<svg width=\"1\">": true,
		`<svg:svg xmlns:svg="http://www.w3.org/2000/svg">`: true,
		`<html><svg/></html>`:                              false,
		`un texto con <svg/>`:                              false,
		`<!-- <svg/> -->`:                                  false,
		`<svg width="1`:                                    false,
		``:                                                 false,
	} {
		if got := IsSVG([]byte(in)); got != want {
			t.Errorf("%q = %v", in, got)
		}
	}
}

func TestTypeName(t *testing.T) {
	for header, want := range map[string]string{
		"\x89PNG\r\n\x1a\n": "imagen PNG", "%PDF-1.7": "PDF", "\x1a\x45\xdf\xa3": "video Matroska", "hola": "", "": "",
	} {
		if got := TypeName([]byte(header)); got != want {
			t.Errorf("%q = %q, quiero %q", header, got, want)
		}
	}
}
