package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestCompararVistas(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 30}} {
		m := send(t, start(size[0], size[1], true), keys("jv")...)
		for _, text := range []string{"abrir ventana", "en marcha", "ninguna", "2 commits sin subir", "buscar"} {
			if !strings.Contains(screen(m), text) {
				t.Errorf("a %v falta %q en api-pagos", size, text)
			}
		}
		m = send(t, m, keys("f", esc, "v")...)
		if m.focus != panWorkspaces || m.chosen() != "api-pagos" || !strings.Contains(screen(m), "¹ proyectos") {
			t.Fatal("cancelar y comparar debe dejar el mismo workspace en la cascada")
		}
		m = send(t, m, keys("vfj", enter, "/pag")...)
		if m.focus != panWorkspaces || len(m.visible()) != 2 || strings.Contains(screen(m), "vps-1") {
			t.Fatal("la búsqueda debe quedar en los workspaces de acme, sin avisos ajenos")
		}
		m = send(t, m, keys(enter, "vv", enter)...)
		if m.chosen() != "api-pagos" || m.wss[m.selected()].windows != 1 {
			t.Fatal("volver con enter debe reutilizar la ventana")
		}
		m = send(t, m, keys("1/fac", enter, "n")...)
		if m.form == nil || m.form.get("proyecto") != "facturas" {
			t.Fatal("un proyecto sin workspaces debe seguir siendo accesible")
		}
	}
}

func TestListaLargaV4(t *testing.T) {
	m := start(80, 24, false)
	for i := range 30 {
		w := m.wss[0]
		w.name, w.used = fmt.Sprintf("demo-%02d", i), 21000+i
		m.wss = append(m.wss, w)
	}
	m = send(t, m, keys("v"+strings.Repeat("j", 36), "/api", esc)...)
	if m.chosen() != "demo-29" || !strings.Contains(screen(m), "37/37") || strings.Count(screen(m), "demo-29") < 2 {
		t.Fatal("al cancelar debe volver a verse el último workspace en lista y detalle")
	}
}
