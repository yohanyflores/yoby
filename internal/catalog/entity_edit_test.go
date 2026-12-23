package catalog

import (
	"errors"
	"testing"
)

func ptr(s string) *string { return &s }

func TestEditTargetTOML(t *testing.T) {
	cases := []struct {
		name, in, want string
		edit           TargetEdit
	}{
		{
			name: "reemplaza el alias conservando los comentarios",
			in:   "# Servidor de pruebas\nid = \"vps-1\"\nssh = \"vps-1\" # alias viejo\nroot = \"/srv/yoby\"\n",
			edit: TargetEdit{SSH: ptr("vps-1-nuevo")},
			want: "# Servidor de pruebas\nid = \"vps-1\"\nssh = \"vps-1-nuevo\" # alias viejo\nroot = \"/srv/yoby\"\n",
		},
		{
			name: "agrega el alias detrás del id",
			in:   "id = \"vps-1\"\nroot = \"/srv/yoby\"\n",
			edit: TargetEdit{SSH: ptr("vps-1")},
			want: "id = \"vps-1\"\nssh = \"vps-1\"\nroot = \"/srv/yoby\"\n",
		},
		{
			name: "agrega la raíz detrás del alias, sin salto final",
			in:   "id = \"vps-1\"\nssh = \"vps-1\"",
			edit: TargetEdit{Root: ptr("/srv/yoby")},
			want: "id = \"vps-1\"\nssh = \"vps-1\"\nroot = \"/srv/yoby\"",
		},
		{
			name: "quita el alias",
			in:   "id = \"vps-1\"\nssh = \"vps-1\"\n",
			edit: TargetEdit{SSH: ptr("")},
			want: "id = \"vps-1\"\n",
		},
		{
			name: "quitar el alias conserva su comentario",
			in:   "id = \"vps-1\"\nssh = \"vps-1\" # por la VPN\n",
			edit: TargetEdit{SSH: ptr("")},
			want: "id = \"vps-1\"\n# por la VPN\n",
		},
		{
			name: "un # dentro del valor no es un comentario",
			in:   "id = \"vps-1\"\nroot = \"/srv/a#b\"\n",
			edit: TargetEdit{Root: ptr("/srv/c")},
			want: "id = \"vps-1\"\nroot = \"/srv/c\"\n",
		},
		{
			name: "archivo sin id",
			in:   "ssh = \"vps-1\"\n",
			edit: TargetEdit{Root: ptr("~/yoby")},
			want: "ssh = \"vps-1\"\nroot = \"~/yoby\"\n",
		},
		{
			name: "CRLF",
			in:   "id = \"vps-1\"\r\n",
			edit: TargetEdit{SSH: ptr("vps-1")},
			want: "id = \"vps-1\"\r\nssh = \"vps-1\"\r\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := EditTargetTOML([]byte(c.in), c.edit)
			if err != nil {
				t.Fatalf("EditTargetTOML = %v", err)
			}
			if string(got) != c.want {
				t.Errorf("resultado %q, esperaba %q", got, c.want)
			}
		})
	}

	t.Run("una cadena en varias líneas no se sabe editar", func(t *testing.T) {
		_, err := EditTargetTOML([]byte("id = \"vps-1\"\nroot = \"\"\"\n/srv/yoby\"\"\"\n"), TargetEdit{Root: ptr("/srv/otra")})
		if !errors.Is(err, ErrEntityEditUnsupported) {
			t.Errorf("error = %v, esperaba ErrEntityEditUnsupported", err)
		}
	})
}

func TestEditIdentityGitTOML(t *testing.T) {
	ana, err := ParseGitIdentity("Ana Pérez", "ana@cliente.com")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, in, want string
		git            *GitIdentity
	}{
		{
			name: "agrega la tabla al final",
			in:   "# Cliente\nid = \"cliente\"\n",
			git:  &ana,
			want: "# Cliente\nid = \"cliente\"\n\n[git]\nname = \"Ana Pérez\"\nemail = \"ana@cliente.com\"\n",
		},
		{
			name: "agrega la tabla a un archivo sin salto final",
			in:   "id = \"cliente\"",
			git:  &ana,
			want: "id = \"cliente\"\n\n[git]\nname = \"Ana Pérez\"\nemail = \"ana@cliente.com\"\n",
		},
		{
			name: "reemplaza los valores conservando los comentarios",
			in:   "id = \"cliente\"\n\n[git]\n# del cliente\nname = \"Ana\" # nombre corto\nemail = \"ana@viejo.com\"\n",
			git:  &ana,
			want: "id = \"cliente\"\n\n[git]\n# del cliente\nname = \"Ana Pérez\" # nombre corto\nemail = \"ana@cliente.com\"\n",
		},
		{
			name: "quita la tabla y conserva lo de antes",
			in:   "# Cliente\nid = \"cliente\"\n\n[git]\nname = \"Ana\"\nemail = \"ana@x.com\"\n",
			want: "# Cliente\nid = \"cliente\"\n",
		},
		{
			name: "quita la tabla y conserva el comentario que la sigue",
			in:   "id = \"cliente\"\n\n[git]\nname = \"Ana\"\nemail = \"ana@x.com\"\n# fin\n",
			want: "id = \"cliente\"\n\n# fin\n",
		},
		{
			name: "los mismos valores en otro formato no cambian nada",
			in:   "id = \"cliente\"\n[git]\nname='Ana Pérez'\nemail='ana@cliente.com'\n",
			git:  &ana,
			want: "id = \"cliente\"\n[git]\nname='Ana Pérez'\nemail='ana@cliente.com'\n",
		},
		{
			name: "conserva el comentario de un valor con comillas triples",
			in:   "id = \"cliente\"\n[git]\nname = \"\"\"Ana\"\"\" # Autora\nemail = \"ana@cliente.com\"\n",
			git:  &ana,
			want: "id = \"cliente\"\n[git]\nname = \"Ana Pérez\" # Autora\nemail = \"ana@cliente.com\"\n",
		},
		{
			name: "sin la tabla, quitarla no cambia nada",
			in:   "id = \"cliente\"\n",
			want: "id = \"cliente\"\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := EditIdentityGitTOML([]byte(c.in), c.git)
			if err != nil {
				t.Fatalf("EditIdentityGitTOML = %v", err)
			}
			if string(got) != c.want {
				t.Errorf("resultado %q, esperaba %q", got, c.want)
			}
			if _, problems := loadIdentityForTest(got); len(problems) > 0 {
				t.Errorf("el resultado no es válido: %v", problems)
			}
		})
	}

	for name, in := range map[string]string{
		"tabla en línea":                  "id = \"cliente\"\ngit = { name = \"Ana\", email = \"ana@x.com\" }\n",
		"misma identidad de git en línea": "id = \"cliente\"\ngit = { name = \"Ana Pérez\", email = \"ana@cliente.com\" }\n",
		"misma identidad con puntos":      "id = \"cliente\"\ngit.name = \"Ana Pérez\"\ngit.email = \"ana@cliente.com\"\n",
		"claves con punto":                "id = \"cliente\"\ngit.name = \"Ana\"\ngit.email = \"ana@x.com\"\n",
	} {
		t.Run(name+" no se sabe editar", func(t *testing.T) {
			for _, git := range []*GitIdentity{nil, &ana} {
				if _, err := EditIdentityGitTOML([]byte(in), git); !errors.Is(err, ErrEntityEditUnsupported) {
					t.Errorf("error = %v, esperaba ErrEntityEditUnsupported", err)
				}
			}
		})
	}
}

func TestParseGitIdentity(t *testing.T) {
	for _, c := range [][2]string{{"", "a@x.com"}, {"Ana", " "}, {"Ana\x07", "a@x.com"}} {
		if _, err := ParseGitIdentity(c[0], c[1]); err == nil {
			t.Errorf("ParseGitIdentity(%q, %q) aceptó un valor inválido", c[0], c[1])
		}
	}
}

// loadIdentityForTest valida un identities/<id>.toml como lo hace el catálogo.
func loadIdentityForTest(data []byte) (GitIdentity, []Problem) {
	var raw rawIdentity
	if probs := decodeStrictTOML("identities/cliente.toml", data, &raw); len(probs) > 0 {
		return GitIdentity{}, probs
	}
	return parseIdentityGit("identities/cliente.toml", raw.Git)
}

func TestParseTargetFile(t *testing.T) {
	id, _ := ParseID("pc")
	tgt, err := ParseTargetFile(id, []byte("id = \"pc\"\nssh = \"pc\"\nroot = \"/srv/yoby\"\n"))
	if err != nil || tgt.SSH() != "pc" || tgt.Root() != "/srv/yoby" {
		t.Fatalf("ParseTargetFile = %+v, %v", tgt, err)
	}
	for name, data := range map[string]string{
		"otro id":        "id = \"otro\"\n",
		"alias inválido": "id = \"pc\"\nssh = \"alias inválido\"\n",
		"raíz relativa":  "id = \"pc\"\nroot = \"yoby\"\n",
		"clave extra":    "id = \"pc\"\nnada = 1\n",
	} {
		if _, err := ParseTargetFile(id, []byte(data)); err == nil {
			t.Errorf("%s: debía fallar", name)
		}
	}
}
