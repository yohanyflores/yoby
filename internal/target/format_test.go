package target

import (
	"errors"
	"testing"
)

func TestParseRootFormat(t *testing.T) {
	if f, err := ParseRootFormat(nil); err != nil || f != 1 {
		t.Fatalf("sin declaración = %d, %v; esperaba formato 1", f, err)
	}
	// Una raíz nueva sigue naciendo en 1 (ADR-0046).
	if f, err := ParseRootFormat([]byte(RootFormatStep("/r").Content)); err != nil || f != 1 {
		t.Fatalf("la declaración que escribe yoby = %d, %v; esperaba 1", f, err)
	}
	if f, err := ParseRootFormat([]byte("format = 2\n")); err != nil || f != 2 {
		t.Fatalf("una raíz en 2 = %d, %v", f, err)
	}
	for name, data := range map[string]string{
		"vacía":         "",
		"no es TOML":    "format = = 1",
		"texto":         `format = "uno"`,
		"sin format":    "otro = 1\n",
		"cero":          "format = 0\n",
		"negativo":      "format = -3\n",
		"demasiado big": "format = 1\n#" + string(make([]byte, MaxRootFormatSize)),
	} {
		if _, err := ParseRootFormat([]byte(data)); !errors.Is(err, ErrRootFormatInvalid) {
			t.Errorf("%s: %v, esperaba ErrRootFormatInvalid", name, err)
		}
	}
	if _, err := ParseRootFormat([]byte("format = 3\n")); !errors.Is(err, ErrRootFormatUnsupported) {
		t.Errorf("formato más nuevo: %v", err)
	}
	// Un yoby que entiende hasta el 1 deja de usar una raíz en 2.
	if _, err := parseRootFormat([]byte("format = 2\n"), 1); !errors.Is(err, ErrRootFormatUnsupported) {
		t.Errorf("lector de formato 1 frente a una raíz en 2: %v", err)
	}
}

func TestRootFormatUpgradeStep(t *testing.T) {
	for name, data := range map[string][]byte{
		"sin archivo": nil,
		"en 1":        []byte(RootFormatStep("/r").Content),
	} {
		step, ok, err := RootFormatUpgradeStep("/r", data, WorktreesRootFormat)
		if err != nil || !ok {
			t.Fatalf("%s: %v, %v", name, ok, err)
		}
		if step.Path != "/r/yoby.toml" || !step.Atomic || step.IfMissing || step.Perm != 0o600 {
			t.Errorf("%s: paso = %+v", name, step)
		}
		if f, err := ParseRootFormat([]byte(step.Content)); err != nil || f != 2 {
			t.Errorf("%s: la declaración nueva = %d, %v", name, f, err)
		}
	}
	if _, ok, err := RootFormatUpgradeStep("/r", []byte("format = 2\n"), WorktreesRootFormat); err != nil || ok {
		t.Errorf("en 2 no hay nada que escribir: %v, %v", ok, err)
	}
	for name, data := range map[string]string{
		"más nueva": "format = 3\n",
		"inválida":  "format = \"uno\"\n",
	} {
		if _, ok, err := RootFormatUpgradeStep("/r", []byte(data), WorktreesRootFormat); err == nil || ok {
			t.Errorf("%s: no debía tocarse la declaración: %v, %v", name, ok, err)
		}
	}
}
