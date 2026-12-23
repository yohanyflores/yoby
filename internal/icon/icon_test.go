package icon

import (
	"strings"
	"testing"
)

// Los 69 estilos generan un SVG, el mismo para la misma semilla, y su color se
// distingue del fondo.
func TestEveryStyle(t *testing.T) {
	all := Styles()
	if len(all) != 69 {
		t.Fatalf("estilos = %d, esperaba 69", len(all))
	}
	for _, name := range all {
		for _, seed := range []string{"pagos", "infra"} {
			svg, err := SVG(name, seed, 64)
			if err != nil {
				t.Errorf("%s:%s: %v", name, seed, err)
				continue
			}
			if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, `width="64"`) {
				t.Errorf("%s:%s no es un SVG de 64: %.80s", name, seed, svg)
			}
			again, _ := SVG(name, seed, 64)
			if again != svg {
				t.Errorf("%s:%s cambió entre dos llamadas", name, seed)
			}
			c := Color(svg)
			if _, _, _, ok := RGB(c); !ok || len(c) != 7 {
				t.Errorf("%s:%s: color %q", name, seed, c)
			}
			if got := Contrast(c, Background); got < MinContrast {
				t.Errorf("%s:%s: %s tiene contraste %.2f con el fondo", name, seed, c, got)
			}
		}
	}
	// Otra semilla, otro dibujo.
	a, _ := SVG("shapes", "pagos", 64)
	b, _ := SVG("shapes", "infra", 64)
	if a == b {
		t.Error("dos semillas dieron el mismo ícono")
	}
	if _, err := SVG("no-existe", "x", 64); err == nil {
		t.Error("un estilo que no existe debía fallar")
	}
}

func TestColor(t *testing.T) {
	cases := []struct {
		name, svg, want string
	}{
		{"el más usado", `<svg><path fill="#ff0000"/><path fill="#00ff00"/><path fill="#00FF00"/></svg>`, "#00ff00"},
		{"empate: el primero", `<svg><path fill="#ff0000"/><path fill="#00ff00"/></svg>`, "#ff0000"},
		{"corto y en estilo", `<svg><g style="fill: #f80"/><g style="fill:#f80"/><path fill="#ffffff"/></svg>`, "#ff8800"},
		{"degradado", `<svg><stop stop-color="#89b4fa"/></svg>`, "#89b4fa"},
		{"oscuro no cuenta", `<svg><path fill="#000000"/><path fill="#000000"/><path fill="#f9e2af"/></svg>`, "#f9e2af"},
		{"transparente no cuenta", `<svg><path fill="#ff000000"/><path fill="#ff000000"/><path fill="#a6e3a1cc"/></svg>`, "#a6e3a1"},
		{"sin rellenos", `<svg><path fill="none" stroke="#fff"/></svg>`, Fallback},
		{"solo oscuros", `<svg><path fill="#11111b"/></svg>`, Fallback},
	}
	for _, c := range cases {
		if got := Color(c.svg); got != c.want {
			t.Errorf("%s: %q, esperaba %q", c.name, got, c.want)
		}
	}
	if Contrast(Fallback, Background) < MinContrast {
		t.Error("el gris de respaldo no se distingue del fondo")
	}
}
