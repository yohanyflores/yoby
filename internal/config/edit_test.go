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
