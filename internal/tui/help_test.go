package tui

import (
	"strings"
	"testing"
)

// Ver las teclas: ? las muestra con lo que hace cada una, y esc o ?
// vuelven a la lista.
func TestHelp(t *testing.T) {
	for _, closeKey := range []string{"esc", "?"} {
		h := newHarness(t, dayFake(), 80, 24)
		h.keys("?")
		if h.m.mode != modeHelp {
			t.Fatalf("? no abrió la ayuda: modo %v", h.m.mode)
		}
		h.mustShow("ayuda", "⏎ ir a su ventana o abrirla", "o abrir otra ventana", "espacio todas las acciones", "/ buscar", "f filtrar por labels", "r volver a consultar", "q salir", "esc quitar la búsqueda")
		if bottom := lastLine(h.screen()); bottom != " AYUDA esc cerrar " {
			t.Fatalf("barra de abajo = %q", bottom)
		}
		h.keys(closeKey)
		if h.m.mode != modeList || h.quit {
			t.Fatalf("%s: modo %v, salió %v", closeKey, h.m.mode, h.quit)
		}
	}
}

// La ayuda nombra solo teclas: nada del catálogo, tampoco con un filtro.
func TestHelpNamesNoEntity(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 120, 36)
	h.keys("?")
	var b strings.Builder
	for _, kk := range helpKeys {
		b.WriteString(kk[0] + " " + kk[1] + "\n")
	}
	content := b.String()
	for _, name := range []string{"api", "web", "notas", "docs", "infra", "pagos", "landing", "laptop", "vps", "acme", "globex"} {
		if strings.Contains(content, name) {
			t.Errorf("la ayuda nombra %q", name)
		}
	}
	// Y está en el menú de espacio.
	h.keys("esc", "space")
	h.mustShow("? ayuda")
}
