package workspace

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const startFragment = `# la base
services:
  postgres:
    # la imagen
    image: postgres:17   # fija
    environment:
      POSTGRES_USER: app
  oracle:
    image: oracle
    x-yoby: {start: manual}  # a mano
  app:
    image: "app"
    depends_on: [cache]
  cache:
    image: redis
    x-yoby:
      start: 'auto'
    depends_on:
      postgres: {condition: service_started}
`

// Cambia solo cuándo arranca: los comentarios y el resto quedan igual.
func TestSetServiceStart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manual   bool
		old, new string
		needed   []string
	}{
		{"postgres", true, "postgres:17   # fija\n", "postgres:17   # fija\n    x-yoby: {start: manual}\n", []string{"app", "cache"}},
		{"oracle", false, "{start: manual}  # a mano", "{start: auto}  # a mano", nil},
		{"cache", true, "start: 'auto'", "start: 'manual'", []string{"app"}},
		{"app", false, "", "", nil},
		{"oracle", true, "", "", nil},
	} {
		got, needed, err := SetServiceStart([]byte(startFragment), tc.name, tc.manual)
		if want := strings.Replace(startFragment, tc.old, tc.new, 1); err != nil || string(got) != want || !slices.Equal(needed, tc.needed) {
			t.Errorf("%s %v = %q, %v, %v", tc.name, tc.manual, got, needed, err)
		}
	}
	// Ida y vuelta, con saltos de Windows y sin el último.
	raro := "services:\r\n  a:\r\n    image: ñandú"
	on, _, err := SetServiceStart([]byte(raro), "a", true)
	if err != nil || string(on) != raro+"\n    x-yoby: {start: manual}\n" {
		t.Errorf("sin el último salto = %q, %v", on, err)
	}
	if _, _, err := SetServiceStart([]byte(startFragment), "otro", true); !errors.Is(err, ErrServiceUndeclared) {
		t.Errorf("sin declarar = %v", err)
	}
}

// Lo que cambiaría algo más, o no se sabe cambiar, no se toca.
func TestSetServiceStartUnsupported(t *testing.T) {
	for what, content := range map[string]string{
		"en una línea":       "services:\n  a: {image: x}\n",
		"compartido":         "services:\n  a:\n    image: x\n    x-yoby: &s {start: auto}\n  b:\n    image: x\n    x-yoby: *s\n",
		"alias":              "services:\n  b:\n    image: x\n    x-yoby: &s {start: auto}\n  a:\n    image: x\n    x-yoby: *s\n",
		"el servicio entero": "services:\n  a: &s\n    image: x\n  b: *s\n",
		"imagen en bloque":   "services:\n  a:\n    image: >-\n      x\n",
	} {
		if got, _, err := SetServiceStart([]byte(content), "a", true); !errors.Is(err, ErrServiceStartUnsupported) {
			t.Errorf("%s = %q, %v", what, got, err)
		}
	}
	if _, _, err := SetServiceStart([]byte("services:\n  a:\n    build: .\n"), "a", true); !errors.Is(err, ErrServicesUnsupported) {
		t.Errorf("no admitido = %v", err)
	}
}
