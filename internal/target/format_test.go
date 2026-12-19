package target

import (
	"errors"
	"testing"
)

func TestParseRootFormat(t *testing.T) {
	if f, err := ParseRootFormat(nil); err != nil || f != 1 {
		t.Fatalf("sin declaración = %d, %v; esperaba formato 1", f, err)
	}
	if f, err := ParseRootFormat([]byte(RootFormatStep("/r").Content)); err != nil || f != RootFormat {
		t.Fatalf("la declaración que escribe yoby = %d, %v", f, err)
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
	if _, err := ParseRootFormat([]byte("format = 2\n")); !errors.Is(err, ErrRootFormatUnsupported) {
		t.Errorf("formato más nuevo: %v", err)
	}
}
