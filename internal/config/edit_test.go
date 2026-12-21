package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFormatSetThisTargetGolden(t *testing.T) {
	t.Run("conserva comentarios y tablas existentes", func(t *testing.T) {
		input, err := os.ReadFile(filepath.Join("testdata", "with_comments.input.toml"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", "with_comments.want.toml"))
		if err != nil {
			t.Fatal(err)
		}

		got, err := FormatSetThisTarget(input, "laptop")
		if err != nil {
			t.Fatalf("FormatSetThisTarget falló: %v", err)
		}
		if string(got) != string(want) {
			t.Errorf("resultado distinto al archivo de referencia:\n--- got ---\n%s\n--- want ---\n%s", got, want)
		}
	})

	t.Run("archivo vacío crea this_target", func(t *testing.T) {
		got, err := FormatSetThisTarget(nil, "laptop")
		if err != nil {
			t.Fatalf("FormatSetThisTarget falló: %v", err)
		}
		if string(got) != "this_target = \"laptop\"\n" {
			t.Errorf("got = %q, esperaba %q", string(got), "this_target = \"laptop\"\n")
		}
	})

	t.Run("rechaza sobrescribir otro this_target", func(t *testing.T) {
		_, err := FormatSetThisTarget([]byte("this_target = \"laptop\"\n"), "desktop")
		if err == nil {
			t.Fatal("esperaba error cuando ya existe otro this_target")
		}
		if !strings.Contains(err.Error(), "laptop") {
			t.Errorf("el error %q debe indicar laptop", err.Error())
		}
	})
}

func TestFormatAddIdentityKeysGolden(t *testing.T) {
	t.Run("agrega identidad al final en archivo sin salto de línea final", func(t *testing.T) {
		input, err := os.ReadFile(filepath.Join("testdata", "no_trailing_newline.input.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(string(input), "\n") {
			t.Fatal("el fixture no_trailing_newline.input.toml no debe terminar en salto de línea")
		}
		want, err := os.ReadFile(filepath.Join("testdata", "no_trailing_newline.want.toml"))
		if err != nil {
			t.Fatal(err)
		}

		got, err := FormatAddIdentityKeys(input, "cliente", []string{"~/.ssh/cliente", "/opt/keys/cliente"})
		if err != nil {
			t.Fatalf("FormatAddIdentityKeys falló: %v", err)
		}
		if string(got) != string(want) {
			t.Errorf("resultado distinto al archivo de referencia:\n--- got ---\n%s\n--- want ---\n%s", got, want)
		}
	})

	t.Run("archivo vacío crea la tabla de identidad", func(t *testing.T) {
		got, err := FormatAddIdentityKeys(nil, "cliente", []string{"~/.ssh/cliente"})
		if err != nil {
			t.Fatalf("FormatAddIdentityKeys falló: %v", err)
		}
		want := "[identities.cliente]\nkeys = [\"~/.ssh/cliente\"]\n"
		if string(got) != want {
			t.Errorf("got = %q, esperaba %q", string(got), want)
		}
	})

	t.Run("rechaza identidad repetida", func(t *testing.T) {
		input := []byte("[identities.cliente]\nkeys = [\"~/.ssh/cliente\"]\n")
		_, err := FormatAddIdentityKeys(input, "cliente", []string{"~/.ssh/otra"})
		if err == nil {
			t.Fatal("esperaba error por identidad repetida")
		}
	})

	t.Run("rechaza ruta relativa sin modificar", func(t *testing.T) {
		_, err := FormatAddIdentityKeys(nil, "cliente", []string{".ssh/cliente"})
		if err == nil {
			t.Fatal("esperaba error por ruta relativa")
		}
	})

	t.Run("rechaza ruta con carácter de control", func(t *testing.T) {
		_, err := FormatAddIdentityKeys(nil, "cliente", []string{"/tmp/a\ab"})
		if err == nil {
			t.Fatal("esperaba error por carácter de control en ruta de llave")
		}
	})
}

func TestFormatLocalRoundTrip(t *testing.T) {
	step1, err := FormatSetThisTarget(nil, "laptop")
	if err != nil {
		t.Fatalf("FormatSetThisTarget falló: %v", err)
	}
	step2, err := FormatAddIdentityKeys(step1, "cliente", []string{"~/.ssh/cliente"})
	if err != nil {
		t.Fatalf("FormatAddIdentityKeys falló: %v", err)
	}

	cfg, err := ParseLocal("local.toml", step2)
	if err != nil {
		t.Fatalf("ParseLocal falló: %v", err)
	}
	if cfg.ThisTarget != "laptop" {
		t.Errorf("ThisTarget = %q, esperaba laptop", cfg.ThisTarget)
	}
	if !slices.Equal(cfg.Identities["cliente"].Keys, []string{"~/.ssh/cliente"}) {
		t.Errorf("Keys = %v, esperaba [~/.ssh/cliente]", cfg.Identities["cliente"].Keys)
	}
}

func TestQuoteTOMLStringValidEscapes(t *testing.T) {
	got := QuoteTOMLString("a\ab\vc\x01d\"e\\f")
	want := `"a\u0007b\u000Bc\u0001d\"e\\f"`
	if got != want {
		t.Errorf("QuoteTOMLString = %s, esperaba %s", got, want)
	}
}

func TestFormatSetWorkspaceSetting(t *testing.T) {
	base := `# mi máquina
this_target = "laptop"

[interaction]
open_in = "right" # general

[interaction.workspaces.api-fix]
# lugar propio
open_in = "tab"

[identities.trabajo]
keys = ["~/.ssh/trabajo"]
`
	t.Run("cambia una clave conservando el resto", func(t *testing.T) {
		out, err := FormatSetWorkspaceSetting([]byte(base), "api-fix", SetOpenIn("down"))
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(base, "open_in = \"tab\"", "open_in = \"down\"", 1)
		if string(out) != want {
			t.Fatalf("resultado:\n%s", out)
		}
	})
	t.Run("conserva el comentario de la línea editada", func(t *testing.T) {
		in := "[interaction.workspaces.api-fix]\nopen_in = 'tab'  # mi lugar\n"
		out, err := FormatSetWorkspaceSetting([]byte(in), "api-fix", SetOpenIn("down"))
		if err != nil || string(out) != "[interaction.workspaces.api-fix]\nopen_in = \"down\" # mi lugar\n" {
			t.Fatalf("%q, %v", out, err)
		}
		for line, want := range map[string]string{
			`open_in = "tab" # mi lugar`:   "# mi lugar",
			`open_in = "t#b"`:              "",
			`open_in = "a\"b # x" # fin`:   "# fin",
			`open_in = 'a#b' #c`:           "#c",
			`open_in = tab # sin comillas`: "",
		} {
			if got := trailingComment(line + "\n"); got != want {
				t.Errorf("trailingComment(%q) = %q", line, got)
			}
		}
	})
	t.Run("agrega una clave en la tabla que existe", func(t *testing.T) {
		out, err := FormatSetWorkspaceSetting([]byte(base), "api-fix", downloads(t, "~/api/bajadas"))
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(base, "[interaction.workspaces.api-fix]\n", "[interaction.workspaces.api-fix]\ndownloads = \"~/api/bajadas\"\n", 1)
		if string(out) != want {
			t.Fatalf("resultado:\n%s", out)
		}
	})
	t.Run("quita una clave con inherit", func(t *testing.T) {
		out, err := FormatSetWorkspaceSetting([]byte(base), "api-fix", SetOpenIn(""))
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(base, "open_in = \"tab\"\n", "", 1)
		if string(out) != want {
			t.Fatalf("resultado:\n%s", out)
		}
		cfg, err := ParseLocal("local.toml", out)
		if err != nil {
			t.Fatal(err)
		}
		if in, o := cfg.Interaction.OpenInFor("api-fix"); in != OpenRight || o != OriginLocal {
			t.Fatalf("debería heredar el general: %q %q", in, o)
		}
	})
	t.Run("crea la tabla al final si falta", func(t *testing.T) {
		out, err := FormatSetWorkspaceSetting([]byte(base), "web", SetOpenIn("floating"))
		if err != nil {
			t.Fatal(err)
		}
		want := base + "\n[interaction.workspaces.web]\nopen_in = \"floating\"\n"
		if string(out) != want {
			t.Fatalf("resultado:\n%s", out)
		}
	})
	t.Run("quitar sin la tabla no cambia nada", func(t *testing.T) {
		out, err := FormatSetWorkspaceSetting([]byte(base), "web", SetOpenIn(""))
		if err != nil || string(out) != base {
			t.Fatalf("resultado %q, %v", out, err)
		}
	})
	t.Run("archivo vacío", func(t *testing.T) {
		out, err := FormatSetWorkspaceSetting(nil, "api-fix", downloads(t, "/datos/api"))
		if err != nil || string(out) != "[interaction.workspaces.api-fix]\ndownloads = \"/datos/api\"\n" {
			t.Fatalf("resultado %q, %v", out, err)
		}
	})
	t.Run("una tabla en línea no se edita en silencio", func(t *testing.T) {
		inline := "[interaction.workspaces]\napi-fix = { open_in = \"tab\" }\n"
		if _, err := FormatSetWorkspaceSetting([]byte(inline), "api-fix", SetOpenIn("down")); err == nil {
			t.Fatal("se esperaba un error")
		}
		// Heredar tampoco puede dar éxito sin quitar el valor.
		if _, err := FormatSetWorkspaceSetting([]byte(inline), "api-fix", SetOpenIn("")); err == nil {
			t.Fatal("inherit sobre una tabla en línea: se esperaba un error")
		}
	})
	t.Run("tabla con el nombre entre comillas simples", func(t *testing.T) {
		quoted := "[interaction.workspaces.'api-fix']\nopen_in = \"tab\"\n"
		got, err := FormatSetWorkspaceSetting([]byte(quoted), "api-fix", SetOpenIn(""))
		if err != nil || string(got) != "[interaction.workspaces.'api-fix']\n" {
			t.Fatalf("got %q, %v", got, err)
		}
		got, err = FormatSetWorkspaceSetting([]byte(quoted), "api-fix", SetOpenIn("down"))
		if err != nil || string(got) != "[interaction.workspaces.'api-fix']\nopen_in = \"down\"\n" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("valores inválidos", func(t *testing.T) {
		if _, err := ParseDownloadsChange("bajadas"); err == nil {
			t.Error("carpeta relativa aceptada")
		}
		if _, err := FormatSetWorkspaceSetting([]byte(base), "api-fix", SettingChange{}); err == nil {
			t.Error("cambio vacío aceptado")
		}
	})
}

func downloads(t *testing.T, dir string) SettingChange {
	t.Helper()
	c, err := ParseDownloadsChange(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
