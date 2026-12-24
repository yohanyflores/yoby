package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// dayFake es el catálogo de los escenarios de la lista: api y web en
// marcha, docs sin contenedor, notas apagado e infra en un target caído.
func dayFake() *fake {
	f := newFake()
	f.project("pagos", "acme")
	f.project("landing", "acme")
	f.project("infra", "globex")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("web", "landing", "laptop", commands.WorkspaceRunning, hoursAgo(30))
	f.workspace("notas", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(3))
	f.workspace("docs", "landing", "laptop", commands.WorkspaceNotCreated, nil)
	f.workspace("infra", "infra", "vps", commands.WorkspaceRunning, hoursAgo(2))
	f.down["vps"] = "target.unreachable"
	return f
}

var sizes = [][2]int{{80, 24}, {120, 36}}

func TestDayView(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := newHarness(t, dayFake(), size[0], size[1])

			// Volver a lo último: api primero y elegido, después web, los
			// dos en encendidos; los demás en últimos, por última apertura y
			// al final el que nunca se abrió.
			if got, want := strings.Join(h.rowIDs(), " "), "api web infra notas docs"; got != want {
				t.Fatalf("orden = %q, quiero %q", got, want)
			}
			if h.m.selected != "api" {
				t.Fatalf("elegido = %q, quiero api", h.m.selected)
			}
			on, last := h.lineOf("encendidos"), h.lineOf("últimos")
			api, web, docs, infra := h.lineOf(" api "), h.lineOf(" web "), h.lineOf(" docs "), h.lineOf(" infra ")
			if !(on < api && api < web && web < last && last < infra && infra < docs) {
				t.Fatalf("grupos fuera de orden: encendidos %d, api %d, web %d, últimos %d, infra %d, docs %d\n%s",
					on, api, web, last, infra, docs, h.screen())
			}

			// La vista previa del elegido.
			h.mustShow("vista previa", "en marcha", "pagos en laptop", "identidad trabajo", "pagos-repo", "hace 1 h")

			// Estados que no son apagado: cada uno dice el suyo.
			h.keys("down", "down", "down", "down")
			if h.m.selected != "docs" {
				t.Fatalf("elegido = %q, quiero docs", h.m.selected)
			}
			h.mustShow("sin contenedor", "último uso nunca")
			h.keys("up", "up")
			h.mustShow("? sin respuesta", "No se pudo consultar vps", "Connection", "r vuelve a consultar")

			// Arriba se nombra el target que no responde.
			if top := strings.Split(h.screen(), "\n")[0]; !strings.Contains(top, "vps no responde") {
				t.Fatalf("la barra de arriba no nombra vps: %q", top)
			}
			// Abajo, solo las teclas que valen: no hay t sin un fallo de SSH.
			bottom := lastLine(h.screen())
			for _, want := range []string{" DÍA ", "⏎ abrir ventana", "/ buscar", "f labels", "q salir", "espacio más"} {
				if !strings.Contains(bottom, want) {
					t.Errorf("la barra de abajo no tiene %q: %q", want, bottom)
				}
			}
			if strings.Contains(bottom, " t ") {
				t.Errorf("la barra de abajo ofrece t sin un fallo de SSH: %q", bottom)
			}
		})
	}
}

// lastLine es la barra de abajo, con un solo espacio entre palabras.
func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	return " " + strings.Join(strings.Fields(lines[len(lines)-1]), " ") + " "
}

// Antes de que respondan los targets, la lista ya está con lo del catálogo.
func TestFirstScreenBeforeQuerying(t *testing.T) {
	f := dayFake()
	f.gate("q:laptop")
	f.gate("q:vps")
	h := newHarness(t, f, 80, 24)

	if got := len(h.rowIDs()); got != 5 {
		t.Fatalf("filas = %d, quiero 5", got)
	}
	h.mustShow("api", "web", "docs", "consultando laptop, vps", "consultando…")
	// Sin estados, todos en últimos, por última apertura.
	if got, want := strings.Join(h.rowIDs(), " "), "api infra notas web docs"; got != want {
		t.Fatalf("orden = %q, quiero %q", got, want)
	}
	if h.lineOf("encendidos") != -1 {
		t.Fatalf("encendidos sin ningún estado:\n%s", h.screen())
	}
	f.release("q:laptop")
	f.release("q:vps")
	h.settle()
	h.mustShow("encendidos", "en marcha")
}

func TestScreensWithoutList(t *testing.T) {
	for _, size := range sizes {
		name := fmt.Sprintf("%dx%d", size[0], size[1])
		t.Run(name+"/catálogo vacío", func(t *testing.T) {
			h := newHarness(t, newFake(), size[0], size[1])
			h.mustShow("yoby project create", "yoby workspace create")
			if bottom := lastLine(h.screen()); bottom != " q salir " {
				t.Errorf("la barra de abajo = %q, quiero solo q salir", bottom)
			}
		})
		t.Run(name+"/proyecto sin workspaces", func(t *testing.T) {
			f := newFake()
			f.project("pagos")
			h := newHarness(t, f, size[0], size[1])
			h.mustShow("yoby workspace create")
			h.mustNotShow("yoby project create")
		})
		t.Run(name+"/sin catálogo", func(t *testing.T) {
			f := newFake()
			f.loadErr = cmdErr("catalog.not_found", "no existe el catálogo")
			h := newHarness(t, f, size[0], size[1])
			h.mustShow("No hay catálogo", "yoby init")
		})
		t.Run(name+"/catálogo no válido", func(t *testing.T) {
			f := newFake()
			f.loadErr = cmdErr("catalog.invalid", "projects/pagos.toml: falta repositories")
			h := newHarness(t, f, size[0], size[1])
			h.mustShow("no es válido", "falta repositories", "yoby catalog validate")
		})
	}
	t.Run("terminal chica", func(t *testing.T) {
		for _, size := range [][2]int{{79, 24}, {80, 23}} {
			h := newHarness(t, dayFake(), size[0], size[1])
			h.mustShow("muy chica", "80×24")
			h.keys("enter")
			if got := h.f.list(&h.f.opened); len(got) != 0 {
				t.Fatalf("abrió %v con la terminal chica", got)
			}
			h.keys("q")
			if !h.quit {
				t.Fatal("q no sale con la terminal chica")
			}
		}
	})
}

// Las barras conservan el fondo de lo que lo tiene: el nombre de yoby
// arriba y las teclas abajo.
func TestBarsKeepTheirBackgrounds(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	content, _ := h.m.render()
	lines := strings.Split(content, "\n")
	brand, key := "48;2;255;143;90", "48;2;49;50;68"
	if !strings.Contains(lines[0], brand) {
		t.Errorf("la barra de arriba perdió el fondo del nombre de yoby: %q", lines[0])
	}
	if !strings.Contains(lines[len(lines)-1], key) {
		t.Errorf("la barra de abajo perdió el fondo de las teclas: %q", lines[len(lines)-1])
	}
}

// En una terminal ancha las columnas no se separan de más: la última
// apertura queda cerca del target.
func TestColumnsStayTogether(t *testing.T) {
	h := newHarness(t, dayFake(), 240, 50)
	line := strings.Split(h.screen(), "\n")[h.lineOf(" web ")]
	at, ago := strings.Index(line, "laptop"), strings.Index(line, "ayer")
	if at < 0 || ago < 0 || ago-at > 24 {
		t.Fatalf("la última apertura queda a %d columnas del target: %q", ago-at, line)
	}
	// Entre los dos, la columna de la ventana (▣, ADR-0041).
	if strings.Index(line, "landing")-strings.Index(line, " web ") > 34 {
		t.Fatalf("el proyecto queda lejos del workspace: %q", line)
	}
}

// Lo del prototipo: el modo abajo, la etiqueta de la lista, la cabecera de
// la vista previa con el nombre en el color del proyecto, y «ajustes».
func TestPrototypeDetails(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := newHarness(t, dayFake(), size[0], size[1])
			h.mustShow("f labels ─", "● en marcha", "ajustes", "identidad trabajo", "último uso hace 1 h")
			content, _ := h.m.render()
			// El nombre, en el color del proyecto (#89B4FA en el falso).
			if !strings.Contains(content, "38;2;137;180;250m"+"api") && !strings.Contains(content, "38;2;137;180;250;1m") && !strings.Contains(content, "1;38;2;137;180;250m") {
				t.Errorf("el nombre de la vista previa no tiene el color del proyecto")
			}
			bottom := lastLine(h.screen())
			if !strings.HasPrefix(bottom, " DÍA ⏎ abrir ventana ") {
				t.Errorf("barra de abajo = %q", bottom)
			}
			// Cada modo dice el suyo.
			for _, c := range []struct {
				keys []string
				mode string
			}{
				{[]string{"/"}, " BUSCAR "}, {[]string{"space"}, " MENÚ "}, {[]string{"f"}, " LABELS "},
				{[]string{"space", "x", "enter"}, " APAGAR "}, {[]string{"?"}, " AYUDA "},
			} {
				h.keys(c.keys...)
				if bottom := lastLine(h.screen()); !strings.HasPrefix(bottom, c.mode) {
					t.Errorf("con %v, la barra de abajo = %q", c.keys, bottom)
				}
				for h.m.mode != modeList {
					h.keys("esc")
				}
			}
		})
	}
}
