package commands

import "testing"

func TestReceiveNotice(t *testing.T) {
	const home = "/home/ana"
	base := ReceiveResult{Workspace: "mig", Path: "/home/ana/Downloads/yoby/mig/foto.png", Size: 2048}
	cases := []struct {
		name          string
		res           func(ReceiveResult) ReceiveResult
		summary, body string
	}{
		{"descargado", func(r ReceiveResult) ReceiveResult { return r },
			"Traído al host · mig", "foto.png (2.0 KiB) quedó en ~/Downloads/yoby/mig."},
		{"imagen al portapapeles", func(r ReceiveResult) ReceiveResult { r.ClipboardType = "image/png"; return r },
			"Copiado al portapapeles · mig", "foto.png (2.0 KiB) quedó en ~/Downloads/yoby/mig. Puedes pegarlo como imagen."},
		{"archivo al portapapeles", func(r ReceiveResult) ReceiveResult { r.ClipboardType = "text/uri-list"; return r },
			"Copiado al portapapeles · mig", "foto.png (2.0 KiB) quedó en ~/Downloads/yoby/mig. Puedes pegarlo en el gestor de archivos."},
		{"con su visor", func(r ReceiveResult) ReceiveResult { r.Open = "viewer"; return r },
			"Abierto en el host · mig", "foto.png (2.0 KiB) quedó en ~/Downloads/yoby/mig. Se abrió con su visor."},
		{"como texto", func(r ReceiveResult) ReceiveResult { r.Open = "text"; return r },
			"Abierto en el host · mig", "foto.png (2.0 KiB) quedó en ~/Downloads/yoby/mig. Se abrió con el editor de texto."},
		{"un SVG", func(r ReceiveResult) ReceiveResult { r.Open = "image"; return r },
			"Abierto en el host · mig", "foto.png (2.0 KiB) quedó en ~/Downloads/yoby/mig. Se abrió con la aplicación de imágenes."},
		{"fuera del home y con marcas", func(r ReceiveResult) ReceiveResult { r.Path = "/datos/a<b>&c.png"; return r },
			"Traído al host · mig", "a&lt;b&gt;&amp;c.png (2.0 KiB) quedó en /datos."},
	}
	for _, c := range cases {
		summary, body := receiveNotice(c.res(base), home)
		if summary != c.summary || body != c.body {
			t.Errorf("%s:\n got  %q | %q\n want %q | %q", c.name, summary, body, c.summary, c.body)
		}
	}
}

func TestViewNotice(t *testing.T) {
	cases := []struct {
		res  ViewResult
		body string
	}{
		{ViewResult{Workspace: "mig", Path: "/workspace/repositories/api/x.go", Line: 42, In: "floating"}, "x.go, en la línea 42, en un panel flotante."},
		{ViewResult{Workspace: "mig", Path: "/workspace/repositories/api/x.go", Line: 1, In: "right"}, "x.go en un panel a la derecha."},
		{ViewResult{Workspace: "mig", Path: "/tmp/a&b.txt", In: "tab"}, "a&amp;b.txt en una pestaña nueva."},
	}
	for _, c := range cases {
		summary, body := viewNotice(c.res)
		if summary != "Abierto en el editor · mig" || body != c.body {
			t.Errorf("%+v: %q | %q", c.res, summary, body)
		}
	}
}

func TestSentence(t *testing.T) {
	cases := map[string]string{
		"el portapapeles está vacío":       "El portapapeles está vacío.",
		"ñandú suelto: listo.":             "Ñandú suelto: listo.",
		"no/existe.txt no está":            "no/existe.txt no está.",
		"herramienta-2 quedó en ~/x":       "herramienta-2 quedó en ~/x.",
		"¿seguro?":                         "¿seguro?",
		"  la ruta x no está en el panel ": "La ruta x no está en el panel.",
		"":                                 "",
	}
	for in, want := range cases {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, se esperaba %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"quedó en /home/ana/Downloads y /home/anabel/x": "quedó en ~/Downloads y /home/anabel/x",
		"/home/beto/backup/home/ana/foto.png":           "/home/beto/backup/home/ana/foto.png",
		"/home/ana/a (y «/home/ana/b»)":                 "~/a (y «~/b»)",
	} {
		if got := homeShort(in, "/home/ana/"); got != want {
			t.Errorf("homeShort(%q) = %q", in, got)
		}
	}
}
