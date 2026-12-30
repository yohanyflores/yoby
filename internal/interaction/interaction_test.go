package interaction

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{
		"mi captura.png":          "mi-captura.png",
		"foto.png":                "foto.png",
		"año 2026 (final).pdf":    "a-o-2026--final-.pdf",
		"../../etc/passwd":        "passwd",
		"/home/u/a.pdf":           "a.pdf",
		".bashrc":                 "file.bashrc",
		"":                        "file",
		".":                       "file",
		"..":                      "file",
		"a\x00b\nc":               "a-b-c",
		"semi;colon'quote\"x.txt": "semi-colon-quote-x.txt",
		"dir\\win.txt":            "win.txt",
		"ok_name-1.tar.gz":        "ok_name-1.tar.gz",
	}
	for in, want := range cases {
		if got := SanitizeName(in); got != want {
			t.Errorf("SanitizeName(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

func TestSanitizeNameLargo(t *testing.T) {
	got := SanitizeName(strings.Repeat("a", 400) + ".png")
	if len(got) != maxNameBytes || !strings.HasSuffix(got, ".png") {
		t.Fatalf("nombre largo: %d bytes, %q", len(got), got[len(got)-8:])
	}
	if c := CandidateName(got, MaxSuffix); len(c) > 255 {
		t.Fatalf("con el sufijo supera 255 bytes: %d", len(c))
	}
	got = SanitizeName("x." + strings.Repeat("e", 300))
	if len(got) != maxNameBytes {
		t.Fatalf("extensión larga: %d bytes", len(got))
	}
}

func TestCandidateName(t *testing.T) {
	cases := []struct {
		name string
		n    int
		want string
	}{
		{"mi-captura.png", 0, "mi-captura.png"},
		{"mi-captura.png", 1, "mi-captura-1.png"},
		{"mi-captura.png", 12, "mi-captura-12.png"},
		{"archivo.tar.gz", 2, "archivo.tar-2.gz"},
		{"Makefile", 3, "Makefile-3"},
		{"file.bashrc", 1, "file-1.bashrc"},
	}
	for _, c := range cases {
		if got := CandidateName(c.name, c.n); got != c.want {
			t.Errorf("CandidateName(%q, %d) = %q, se esperaba %q", c.name, c.n, got, c.want)
		}
	}
}

func TestParseURIList(t *testing.T) {
	data := "# copiado desde el gestor\r\nfile:///home/u/a.pdf\r\n\r\nfile://localhost/home/u/mi%20foto.png\nfile:///tmp/%C3%B1.txt\n"
	got, err := ParseURIList([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/home/u/a.pdf", "/home/u/mi foto.png", "/tmp/ñ.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, se esperaba %q", got, want)
	}

	for _, bad := range []string{
		"file:///a\nhttps://example.com/x.png\n",
		"file://otra-maquina/home/u/a\n",
		"/home/u/a\n",
		"file:relativo\n",
		"file:///a%00b\n",
	} {
		if _, err := ParseURIList([]byte(bad)); !errors.Is(err, ErrNotFileList) {
			t.Errorf("ParseURIList(%q) = %v, se esperaba ErrNotFileList", bad, err)
		}
	}
	if got, err := ParseURIList([]byte("# solo comentarios\n\n")); err != nil || len(got) != 0 {
		t.Fatalf("lista vacía: %q, %v", got, err)
	}
}

func TestChoose(t *testing.T) {
	t.Run("Captura de pantalla", func(t *testing.T) {
		c := Choose([]string{"image/png"}, nil)
		if c.Kind != ChoiceImage || c.ImageType != "image/png" || c.NeedsConfirmation() {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("Archivos copiados en el gestor de archivos", func(t *testing.T) {
		types := []string{"text/uri-list", "x-special/gnome-copied-files", "UTF8_STRING"}
		c := Choose(types, []byte("file:///home/u/a.pdf\r\nfile:///home/u/b.png\r\n"))
		if c.Kind != ChoiceFiles || !slices.Equal(c.Files, []string{"/home/u/a.pdf", "/home/u/b.png"}) || !c.NeedsConfirmation() {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("Imagen copiada del navegador", func(t *testing.T) {
		types := []string{"text/html", "text/uri-list", "image/png"}
		c := Choose(types, []byte("https://example.com/gato.png\n"))
		if c.Kind != ChoiceImage || c.ImageType != "image/png" {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("Lista escrita por el workspace", func(t *testing.T) {
		// Una lista de file:// junto a una imagen se confirma igual: pudo
		// escribirla un programa del workspace.
		types := []string{"image/png", "text/uri-list"}
		c := Choose(types, []byte("file:///home/u/.ssh/id_ed25519\n"))
		if c.Kind != ChoiceFiles || !c.NeedsConfirmation() || c.Files[0] != "/home/u/.ssh/id_ed25519" {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("Solo texto", func(t *testing.T) {
		if c := Choose([]string{"text/plain", "UTF8_STRING"}, nil); c.Kind != ChoiceNone {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("Lista vacía sin imagen", func(t *testing.T) {
		if c := Choose([]string{"text/uri-list"}, []byte("# nada\n")); c.Kind != ChoiceNone {
			t.Fatalf("%+v", c)
		}
	})
}

func TestImageType(t *testing.T) {
	if got := ImageType([]string{"image/jpeg", "image/png"}); got != "image/png" {
		t.Errorf("prefiere PNG: %q", got)
	}
	if got := ImageType([]string{"text/plain", "image/x-portable-pixmap"}); got != "image/x-portable-pixmap" {
		t.Errorf("otro image/*: %q", got)
	}
	if got := ImageType([]string{"image/", "text/plain"}); got != "" {
		t.Errorf("sin imagen: %q", got)
	}
}

func TestExtension(t *testing.T) {
	cases := map[string]string{
		"image/png":               "png",
		"image/jpeg":              "jpg",
		"IMAGE/WEBP":              "webp",
		"image/svg+xml":           "svg",
		"image/png; charset=x":    "png",
		"image/x-portable-pixmap": "img",
		"image/x-xbitmap":         "xbitmap",
		"image/x-icon":            "icon",
		"image/":                  "img",
		"image/x-muy-largo-tipo1": "img",
	}
	for in, want := range cases {
		if got := Extension(in); got != want {
			t.Errorf("Extension(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

func TestClipboardImageName(t *testing.T) {
	ts := time.Date(2026, 12, 20, 9, 5, 7, 0, time.Local)
	if got := ClipboardImageName(ts, "image/png"); got != "clipboard-20261220-090507.png" {
		t.Fatalf("%q", got)
	}
}

func TestPathsText(t *testing.T) {
	if got := PathsText([]string{InboxPath("foto.png")}); got != "/workspace/inbox/foto.png " {
		t.Fatalf("%q", got)
	}
	if got := PathsText([]string{InboxPath("a.pdf"), InboxPath("b.png")}); got != "/workspace/inbox/a.pdf /workspace/inbox/b.png " {
		t.Fatalf("%q", got)
	}
	if got := PathsText(nil); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestContainerPath(t *testing.T) {
	cases := map[string]string{
		"repositories/api/out.png": "/workspace/repositories/api/out.png",
		"/tmp/x":                   "/tmp/x",
		"./a/../b":                 "/workspace/b",
		"../../etc/passwd":         "/etc/passwd",
	}
	for in, want := range cases {
		if got := ContainerPath(in); got != want {
			t.Errorf("ContainerPath(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

func TestDisplayPath(t *testing.T) {
	if got := DisplayPath("/home/a b/foto.png"); got != "/home/a b/foto.png" {
		t.Errorf("ruta normal = %q", got)
	}
	if got := DisplayPath("/tmp/a\n/etc/passwd"); got != `"/tmp/a\n/etc/passwd"` {
		t.Errorf("salto de línea = %q", got)
	}
	if got := DisplayPath("/tmp/\x1b[31mrojo"); !strings.HasPrefix(got, `"`) {
		t.Errorf("escape = %q", got)
	}
	if got := EscapeMarkup(`<b>x</b> & "y"`); got != `&lt;b&gt;x&lt;/b&gt; &amp; "y"` {
		t.Errorf("EscapeMarkup = %q", got)
	}
}

func TestDisplayLines(t *testing.T) {
	if got := DisplayLines("uno\ndos\t3 ñ\n"); got != "uno\ndos    3 ñ\n" {
		t.Errorf("texto normal = %q", got)
	}
	if got := DisplayLines("a\x1b[31mb\r\n\x00\xff"); strings.ContainsAny(got, "\x1b\x00") || !strings.Contains(got, "\n") || !strings.Contains(got, `\x1b[31mb`) {
		t.Errorf("controles = %q", got)
	}
}

func TestReusableName(t *testing.T) {
	cases := map[string]bool{
		"foto.png":                      true,
		"clipboard-20261220-101500.png": true,
		"ok_name-1.tar.gz":              true,
		"Makefile":                      true,
		"":                              false,
		".oculto":                       false,
		".":                             false,
		"..":                            false,
		"mi foto.png":                   false,
		"a\nb.png":                      false,
		"a\tb":                          false,
		"año.png":                       false,
		"a/b.png":                       false,
		"<b>x</b>.png":                  false,
		strings.Repeat("a", 256):        false,
	}
	for in, want := range cases {
		if got := ReusableName(in); got != want {
			t.Errorf("ReusableName(%q) = %v, se esperaba %v", in, got, want)
		}
	}
	// Todo nombre que crea SanitizeName es reusable.
	for _, in := range []string{"mi captura.png", ".bashrc", "", "año 2026 (final).pdf", "a\x00b\nc"} {
		if n := SanitizeName(in); !ReusableName(n) {
			t.Errorf("SanitizeName(%q) = %q no es reusable", in, n)
		}
	}
}

func TestParseAge(t *testing.T) {
	ok := map[string]time.Duration{
		"7d":  7 * 24 * time.Hour,
		"1d":  24 * time.Hour,
		"12h": 12 * time.Hour,
		"30m": 30 * time.Minute,
		"07d": 7 * 24 * time.Hour,
	}
	for in, want := range ok {
		got, err := ParseAge(in)
		if err != nil || got != want {
			t.Errorf("ParseAge(%q) = %v, %v; se esperaba %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "d", "7", "7x", "0d", "-1h", "+1h", "1.5d", " 7d", "7d ", "7D", "1s", "1w", "99999999999999999999d", "40000000d"} {
		if _, err := ParseAge(in); !errors.Is(err, ErrInvalidAge) {
			t.Errorf("ParseAge(%q) = %v, se esperaba ErrInvalidAge", in, err)
		}
	}
}

func TestSelectOld(t *testing.T) {
	type entry struct {
		name string
		mod  time.Time
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-7 * 24 * time.Hour)
	items := []entry{
		{"vieja.png", now.Add(-10 * 24 * time.Hour)},
		{"nueva.png", now},
		{"justo.png", cutoff},
		{"apenas.png", cutoff.Add(-time.Second)},
	}
	mod := func(e entry) time.Time { return e.mod }
	names := func(es []entry) []string {
		var out []string
		for _, e := range es {
			out = append(out, e.name)
		}
		return out
	}
	if got := names(SelectOld(items, mod, cutoff, false)); !slices.Equal(got, []string{"vieja.png", "apenas.png"}) {
		t.Errorf("por plazo: %v", got)
	}
	if got := names(SelectOld(items, mod, cutoff, true)); !slices.Equal(got, []string{"vieja.png", "nueva.png", "justo.png", "apenas.png"}) {
		t.Errorf("con all: %v", got)
	}
	if got := SelectOld[entry](nil, mod, cutoff, true); len(got) != 0 {
		t.Errorf("vacío: %v", got)
	}
}

func TestClipboardImageType(t *testing.T) {
	bmp := []byte("BM\x00\x00\x00\x00\x00\x00\x00\x00\x36\x00\x00\x00\x28\x00\x00\x00")
	cases := []struct {
		name   string
		header []byte
		want   string
	}{
		{"png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "image/png"},
		{"jpeg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF"), "image/jpeg"},
		{"gif87", []byte("GIF87a\x01\x00"), "image/gif"},
		{"gif89", []byte("GIF89a\x01\x00"), "image/gif"},
		{"webp", []byte("RIFF\x24\x00\x00\x00WEBPVP8 "), "image/webp"},
		{"bmp", bmp, "image/bmp"},
		{"riff que no es webp", []byte("RIFF\x24\x00\x00\x00WAVEfmt "), ""},
		{"texto que empieza con BM", []byte("BMW es una marca de autos\n"), ""},
		{".png que no es una imagen", []byte("no soy una imagen\n"), ""},
		{"pdf", []byte("%PDF-1.7\n"), ""},
		{"vacío", nil, ""},
		{"png cortado", []byte("\x89PNG"), ""},
	}
	for _, c := range cases {
		if got := ClipboardImageType(c.header); got != c.want {
			t.Errorf("%s: ClipboardImageType = %q, se esperaba %q", c.name, got, c.want)
		}
	}
}

func TestFileURIList(t *testing.T) {
	cases := map[string]string{
		"/home/u/Descargas/informe.pdf": "file:///home/u/Descargas/informe.pdf\r\n",
		"/home/u/mi informe.pdf":        "file:///home/u/mi%20informe.pdf\r\n",
		"/home/u/100%.txt":              "file:///home/u/100%25.txt\r\n",
		"/home/u/a#b?c.txt":             "file:///home/u/a%23b%3Fc.txt\r\n",
		"/home/u/a\nb.txt":              "file:///home/u/a%0Ab.txt\r\n",
	}
	for in, want := range cases {
		got := FileURIList([]string{in})
		if got != want {
			t.Errorf("FileURIList(%q) = %q, se esperaba %q", in, got, want)
		}
		back, err := ParseURIList([]byte(got))
		if err != nil || !slices.Equal(back, []string{in}) {
			t.Errorf("ida y vuelta de %q: %v, %v", in, back, err)
		}
	}
	if got := FileURIList([]string{"/a", "/b c"}); got != "file:///a\r\nfile:///b%20c\r\n" {
		t.Errorf("dos rutas: %q", got)
	}
}

func TestParsePointed(t *testing.T) {
	cases := []struct {
		raw, path string
		line      int
	}{
		{"internal/x.go:12", "internal/x.go", 12},
		{"internal/x.go:12:3", "internal/x.go", 12},
		{"notas:abc", "notas:abc", 0},
		{"notas:0", "notas:0", 0},
		{"README.md", "README.md", 0},
		{":12", ":12", 0},
		{"dir/:12", "dir/:12", 0},
		{"/tmp/a b.txt:7", "/tmp/a b.txt", 7},
	}
	for _, c := range cases {
		got, err := ParsePointed(c.raw)
		if err != nil {
			t.Fatalf("ParsePointed(%q): %v", c.raw, err)
		}
		if got.Full != c.raw || got.Path != c.path || got.Line != c.line {
			t.Errorf("ParsePointed(%q) = %+v, se esperaba ruta %q y línea %d", c.raw, got, c.path, c.line)
		}
		if got.HasSuffix() != (c.line > 0) {
			t.Errorf("ParsePointed(%q).HasSuffix() = %v", c.raw, got.HasSuffix())
		}
	}
	for _, bad := range []string{"", "a\x00b"} {
		if _, err := ParsePointed(bad); !errors.Is(err, ErrInvalidPointed) {
			t.Errorf("ParsePointed(%q): se esperaba ErrInvalidPointed, obtuvo %v", bad, err)
		}
	}
}

func TestClipboardPath(t *testing.T) {
	long := "/" + strings.Repeat("a", MaxPointedBytes-1)
	accepted := map[string]string{
		"/workspace/out.png\n":   "/workspace/out.png",
		"/workspace/out.png\r\n": "/workspace/out.png",
		"internal/x.go:12":       "internal/x.go:12",
		"informe.pdf":            "informe.pdf",
		long:                     long,
		long + "\n":              long,
	}
	for in, want := range accepted {
		got, err := ClipboardPath(in)
		if err != nil || got != want {
			t.Errorf("ClipboardPath(%.40q) = %.40q, %v; se esperaba %.40q", in, got, err, want)
		}
	}
	rejected := []string{
		"hunter2",
		"",
		"\n",
		"a/b\nc/d",
		"/tmp/a\tb",
		"/tmp/\x1b[31m",
		long + "a",
		".bashrc",
		"secreto.",
		"/tmp/\xff",
		"dato/prueba\u2028otra/línea",
		"dato/prueba\u2029otra/línea",
	}
	for _, in := range rejected {
		_, err := ClipboardPath(in)
		if !errors.Is(err, ErrInvalidPointed) {
			t.Errorf("ClipboardPath(%.40q): se esperaba ErrInvalidPointed, obtuvo %v", in, err)
			continue
		}
		if s := strings.TrimSpace(in); s != "" && strings.Contains(err.Error(), s) {
			t.Errorf("el error repite el texto rechazado: %v", err)
		}
	}
}

func TestPointedCandidates(t *testing.T) {
	c := PointedCandidates("/tmp/../tmp/informe.txt", "/workspace/repositories/api", []string{"api"})
	if c.First != "/tmp/informe.txt" || c.Repos != nil {
		t.Fatalf("absoluta: %+v", c)
	}
	c = PointedCandidates("internal/x.go", "/workspace/repositories/api", []string{"api", "web"})
	if c.First != "/workspace/repositories/api/internal/x.go" {
		t.Fatalf("carpeta del panel: %+v", c)
	}
	wantRepos := []string{"/workspace/repositories/api/internal/x.go", "/workspace/repositories/web/internal/x.go"}
	if !slices.Equal(c.Repos, wantRepos) {
		t.Fatalf("repositorios: %q", c.Repos)
	}
	if all := c.All(); !slices.Equal(all, []string{wantRepos[0], wantRepos[1]}) {
		t.Fatalf("All repite el candidato del panel: %q", all)
	}
	c = PointedCandidates("internal/x.go", "", []string{"api"})
	if c.First != "" || !slices.Equal(c.Repos, []string{"/workspace/repositories/api/internal/x.go"}) {
		t.Fatalf("sin carpeta del panel: %+v", c)
	}
	c = PointedCandidates("README.md", "relativa", nil)
	if c.First != "" || len(c.All()) != 0 {
		t.Fatalf("una carpeta del panel relativa no cuenta: %+v", c)
	}
}

func TestHostOpenKind(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	pdf := []byte("%PDF-1.7\n")
	elf := []byte("\x7fELF\x02\x01\x01\x00")
	mp4 := []byte("\x00\x00\x00\x18ftypmp42")
	mkv := []byte("\x1a\x45\xdf\xa3\x01\x00")
	wav := []byte("RIFF\x24\x00\x00\x00WAVEfmt ")
	cases := []struct {
		header []byte
		name   string
		text   bool
		want   OpenKind
	}{
		{png, "out.png", false, OpenViewer},
		{[]byte("%PDF-1.4\n"), "solo-ascii.pdf", true, OpenViewer},
		{[]byte("ID3 lista de canciones\n"), "notas.mp3", true, OpenViewer},
		// Sin marca conocida: el visor del tipo no es un poder nuevo (ADR-0031).
		{[]byte("\x00\x00\x00\x1cftypavif"), "x.mp4", false, OpenViewer},
		{[]byte("<svg xmlns"), "logo.svg", true, OpenImage},
		{[]byte("<?xml version"), "LOGO.SVG", true, OpenImage},
		{[]byte("\x00\x01"), "logo.svg", false, OpenNone},
		{[]byte("<svg xmlns"), "logo.svg.txt", true, OpenText},
		{png, "OUT.PNG", false, OpenViewer},
		{png, "foto.desktop", false, OpenNone},
		{png, "foto", false, OpenNone},
		{pdf, "informe.pdf", false, OpenViewer},
		{pdf, "informe.txt", true, OpenText},
		{mp4, "video.mp4", false, OpenViewer},
		{mkv, "video.webm", false, OpenViewer},
		{mkv, "video.mkv", false, OpenViewer},
		{wav, "audio.wav", false, OpenViewer},
		{[]byte("ID3\x04"), "tema.mp3", false, OpenViewer},
		{[]byte("OggS\x00"), "tema.ogg", false, OpenViewer},
		{[]byte("fLaC\x00"), "tema.flac", false, OpenViewer},
		{[]byte("#!/bin/sh\n"), "deploy.sh", true, OpenText},
		{[]byte("<html>"), "index.html", true, OpenText},
		{elf, "herramienta", false, OpenNone},
		{elf, "herramienta.png", false, OpenNone},
		{[]byte("PK\x03\x04"), "x.jar", false, OpenNone},
	}
	for _, c := range cases {
		if got := HostOpenKind(c.header, c.name, c.text); got != c.want {
			t.Errorf("HostOpenKind(%q, %q, %v) = %q, se esperaba %q", c.header, c.name, c.text, got, c.want)
		}
	}
}

func TestTextChecker(t *testing.T) {
	check := func(chunks ...string) bool {
		var tc TextChecker
		for _, c := range chunks {
			if n, err := tc.Write([]byte(c)); n != len(c) || err != nil {
				t.Fatalf("Write devolvió %d, %v", n, err)
			}
		}
		return tc.Valid()
	}
	big := strings.Repeat("línea de texto\n", 4000)
	valid := [][]string{
		{"#!/bin/sh\necho hola\n"},
		{"<!doctype html><p>ñandú</p>"},
		{"notas en UTF-8: año, café, 日本\n"},
		{big, big},
		{"a\xc3", "\xb1b"},            // ñ partida entre dos bloques
		{"x\xe6\x97", "\xa5", "y"},    // 日 en tres bloques
		{"\xf0\x9f", "\x98", "\x80z"}, // 😀 en tres bloques
		{""},
	}
	for _, chunks := range valid {
		if !check(chunks...) {
			t.Errorf("se esperaba texto válido: %.40q", chunks)
		}
	}
	invalid := [][]string{
		{big, "tarde\x00"},
		{big, "tarde\xff"},
		{big, "\xc3("},
		{"\x7fELF\x02\x01\x01\x00\x00"},
		{"corte al final \xe6\x97"},
	}
	for _, chunks := range invalid {
		if check(chunks...) {
			t.Errorf("se esperaba texto inválido: %.40q", chunks[len(chunks)-1])
		}
	}
}

func TestFreeName(t *testing.T) {
	if got := FreeName("out.png", 1); got != "out-1.png" {
		t.Errorf("con extensión: %q", got)
	}
	if got := FreeName("herramienta", 2); got != "herramienta-2" {
		t.Errorf("sin extensión: %q", got)
	}
	if got := FreeName("out.png", 0); got != "out.png" {
		t.Errorf("el primer intento: %q", got)
	}
}
