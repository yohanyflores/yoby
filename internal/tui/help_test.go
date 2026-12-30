package tui

import (
	"slices"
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
		h.mustShow("ayuda", "⏎ ir a su ventana o abrirla", "o abrir otra ventana", "espacio todas las acciones", "/ buscar", "f filtrar por labels", "r volver a consultar", "q salir", "esc quitar la búsqueda", "→ l ficha: cuentas, experiencia, red, inbox, ajustes", "c ir a las cuentas", "n nuevo workspace")
		// A 80×24 no entra entera: ↑↓ la recorren.
		if bottom := lastLine(h.screen()); bottom != " AYUDA esc cerrar ↑↓ recorrer " {
			t.Fatalf("barra de abajo = %q", bottom)
		}
		for range 20 {
			h.keys("down")
		}
		h.mustShow("en un formulario:", "tab", "campo siguiente", "↑↓", "moverse entre las opciones", "← →", "cambiar una opción", "espacio x", "ctrl+f", "cancelar sin crear", "↑ vuelve arriba")
		h.keys(closeKey)
		if h.m.mode != modeList || h.quit {
			t.Fatalf("%s: modo %v, salió %v", closeKey, h.m.mode, h.quit)
		}
	}
}

// A 120×36 la ayuda casi entra entera, con `tab` y las teclas de los
// formularios: la última fila se ve al recorrerla.
func TestHelpFits(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.keys("?")
	h.mustShow("n nuevo workspace", "tab administrar", "q salir", "en un formulario:",
		"espacio X apagar todos los encendidos", "espacio U actualizar la experiencia de todos")
	if bottom := lastLine(h.screen()); bottom != " AYUDA esc cerrar ↑↓ recorrer " {
		t.Fatalf("barra de abajo = %q", bottom)
	}
	h.keys("down", "down", "down")
	h.mustShow("cancelar sin crear", "inicio fin", "↑ vuelve arriba")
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

// La ayuda nombra → y c, y desde la ficha muestra sus teclas y vuelve a ella,
// en la misma pestaña; tampoco nombra cuentas.
func TestHelpFicha(t *testing.T) {
	h := newHarness(t, fichaFake(), 80, 24)
	h.keys("?")
	h.mustShow("→ l ficha: cuentas, experiencia, red, inbox, ajustes", "c ir a las cuentas")
	h.keys("esc", "right", "right", "right", "right", "?")
	h.mustShow("ayuda de la ficha", "← → h l cambiar de pestaña", "en red: reenviar o abrir; espacio configura", "s guardar una sesión sin guardar", "+ agregar otra cuenta", "esc volver a la lista, o dejar de esperar")
	h.keys("esc")
	if h.m.mode != modeFicha || h.m.ficha == nil || h.m.ficha.tab != tabInbox {
		t.Fatalf("esc: modo %v, ficha %+v", h.m.mode, h.m.ficha)
	}
	for _, kk := range append(slices.Clone(helpKeys), fichaHelpKeys...) {
		for _, name := range []string{"personal", "trabajo", "codex", "claude", "api", "acme"} {
			if strings.Contains(kk[0]+" "+kk[1], name) {
				t.Errorf("la ayuda nombra %q", name)
			}
		}
	}
}

// Desde administrar, la ayuda de administrar; esc vuelve a la lista.
func TestHelpAdmin(t *testing.T) {
	for _, size := range sizes {
		h := newHarness(t, targetsFake(), size[0], size[1])
		h.toAdmin(kindTargets)
		h.keys("?")
		if h.m.mode != modeHelp {
			t.Fatalf("%v: ? no abrió la ayuda", size)
		}
		h.mustShow("ayuda de administrar", "tab volver al día a día", "J K cambiar de entidad", "n crear un proyecto, un servidor", "e editar el proyecto, el servidor", "r probar la conexión")
		_, lines, _ := h.m.helpLines(200)
		text := strings.Join(lines, "\n")
		for _, name := range []string{"laptop", "vps", "trabajo", "pagos", "acme"} {
			if strings.Contains(text, name) {
				t.Fatalf("%v: la ayuda nombra %s", size, name)
			}
		}
		h.keys("esc")
		if h.m.mode != modeAdmin || h.m.adm.kind != kindTargets {
			t.Fatalf("%v: esc: modo %v, entidad %v", size, h.m.mode, h.m.adm.kind)
		}
	}
}

// La ayuda de la ficha nombra las teclas del inbox.
func TestHelpInbox(t *testing.T) {
	h := newHarness(t, fichaFake(), 120, 40)
	h.keys("right", "right", "right", "right", "?")
	h.mustShow("en inbox: abrir el archivo en este host", "y Y en inbox: copiar la ruta interna o la local",
		"u p en inbox: subir un archivo o el portapapeles")
}
