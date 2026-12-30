package tui

import (
	"fmt"
	"slices"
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
			h.mustShow("todavía no tiene proyectos", "Pulsa n para crear el primero")
			h.mustNotShow("yoby project create", "yoby workspace create")
			if bottom := lastLine(h.screen()); !strings.HasPrefix(bottom, " n crear q salir ") || !strings.Contains(bottom, "espacio más") {
				t.Errorf("la barra de abajo = %q", bottom)
			}
			h.keys("space")
			h.mustShow("nuevo proyecto", "nuevo workspace")
			h.keys("esc", "n")
			if h.m.form == nil || h.m.form.kind != formProject {
				t.Fatalf("n no abrió el formulario de proyecto")
			}
		})
		t.Run(name+"/proyecto sin workspaces", func(t *testing.T) {
			f := newFake()
			f.project("pagos")
			h := newHarness(t, f, size[0], size[1])
			h.mustShow("todavía no tiene workspaces", "Pulsa n para crear el primero", "nuevo.")
			h.keys("n")
			if h.m.form == nil || h.m.form.kind != formWorkspace || h.m.form.get("proyecto") != "pagos" {
				t.Fatalf("n no abrió el de workspace con pagos: %+v", h.m.form)
			}
			h.keys("esc", "space")
			h.mustShow("nuevo proyecto")
		})
		t.Run(name+"/con filtro", func(t *testing.T) {
			f := newFake()
			f.project("pagos", "acme")
			f.remembered = []string{"acme"}
			h := newHarness(t, f, size[0], size[1])
			if bottom := lastLine(h.screen()); !strings.Contains(bottom, "f labels") || !strings.Contains(bottom, "n crear") {
				t.Errorf("la barra de abajo = %q", bottom)
			}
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

// Al borrar el último workspace a la vista con un filtro puesto, f sigue
// disponible y n también.
func TestDeleteLastShown(t *testing.T) {
	f := newFake()
	f.project("pagos", "acme")
	f.project("infra", "globex")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("infra", "infra", "laptop", commands.WorkspaceRunning, hoursAgo(2))
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 120, 36)
	h.choose("api")
	h.menuDo("borrar")
	h.keys("right", "enter")
	if h.m.entries["api"] != nil {
		t.Fatal("api sigue")
	}
	bottom := lastLine(h.screen())
	if !strings.Contains(bottom, "f labels") || !strings.Contains(bottom, "n crear") {
		t.Fatalf("la barra de abajo = %q", bottom)
	}
	h.mustNotShow("infra", "globex")
	h.keys("n")
	if h.m.form == nil {
		t.Fatal("n no abrió el formulario")
	}
}

// Con una ventana abierta, lo de atrás se apaga: sin estilos propios, en el
// color de los bordes, salvo la barra de abajo.
func TestDimBehindWindows(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	open, _ := h.m.render()
	h.keys("n")
	dimmed, _ := h.m.render()
	lines := strings.Split(dimmed, "\n")
	border := "38;2;69;71;90"
	if !strings.Contains(lines[0], border) {
		t.Fatalf("la barra de arriba no se apagó: %q", lines[0])
	}
	// La fila de api, fuera de la ventana a la izquierda, también.
	if row := lines[3]; !strings.HasPrefix(row, "\x1b[38;2;69;71;90m") {
		t.Fatalf("la lista no se apagó: %q", row)
	}
	if strings.Contains(lines[len(lines)-1], border+"m NUEVO") {
		t.Fatal("la barra de abajo se apagó")
	}
	h.keys("esc")
	if again, _ := h.m.render(); again != open {
		t.Fatal("al cerrar, la pantalla no vuelve a ser la de antes")
	}
}

// A 80×24, cada fila lleva el cuadro de su workspace delante del nombre, el
// nombre entero y el cuadro de su proyecto delante del proyecto (ADR-0042).
func TestDayViewRowWithTwoIcons(t *testing.T) {
	h := newHarness(t, prFake(), 80, 24)
	for _, ws := range []string{"pr-32", "pr-32-srv"} {
		row := strings.Split(h.screen(), "\n")[h.lineOf(ws+" ")]
		fields := strings.Fields(row)
		at := slices.Index(fields, ws)
		if at < 1 || fields[at-1] != "■" || at+2 >= len(fields) || fields[at+1] != "■" || fields[at+2] != "pr-32" {
			t.Errorf("fila de %s = %q", ws, row)
		}
	}
	// La vista previa: el cuadro del proyecto delante de su nombre.
	h.mustShow("■ pr-32 en laptop")
}

// manyRunning son n workspaces en marcha, con nombres largos, en dos targets.
func manyRunning(n int) *fake {
	f := newFake()
	f.project("pagos")
	for i := range n {
		target := "laptop"
		if i%2 == 1 {
			target = "servidor-de-integracion"
		}
		f.workspace(fmt.Sprintf("workspace-con-nombre-largo-%02d", i), "pagos", target, commands.WorkspaceRunning, hoursAgo(i+1))
	}
	return f
}

// La ventana de lo de a varios entra a 80×24 y 120×36 en cada fase, y si
// no entra se recorre con ↑↓ sin perder lo de confirmar.
func TestBatchWindowFits(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := manyRunning(30)
			f.stopErr["workspace-con-nombre-largo-03"] = cmdErr("workspace.busy", "workspace-con-nombre-largo-03 está ocupado por otro comando que lleva mucho tiempo")
			h := newHarness(t, f, size[0], size[1])
			h.keys("space", "X", "enter")
			h.mustShow("¿Apagar los 30 encendidos?", "⏎ los apaga de a uno")
			h.keys("enter")
			h.mustShow("⏎ cierra.")
			if !h.m.batch.more || !h.barHas("↑↓", "recorrer") {
				t.Fatalf("no ofrece recorrer: %q", lastLine(h.screen()))
			}
			for range 40 {
				h.keys("down")
			}
			h.mustShow("vuelve arriba", "r reintenta lo no hecho (1)")
			h.keys("esc")

			// La revisión de la experiencia de todos, con choques largos.
			for i := range 30 {
				ws := fmt.Sprintf("workspace-con-nombre-largo-%02d", i)
				f.expOf[ws] = "1"
				f.expConflict[ws] = i%2 == 1
			}
			h.keys("space", "U", "enter")
			h.mustShow("En servidor-de-integracion no se actualiza", "⏎ actualiza 15")
			h.keys("pgdown", "pgdown")
			h.screen()
		})
	}
}

// La pestaña experiencia entra a 80×24 y 120×36 con muchos cambios, y la
// confirmación los acota.
func TestExperienceTabFits(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := fichaFake()
			h := newHarness(t, f, size[0], size[1])
			h.keys("right", "right")
			// Muchas herramientas que entran y salen.
			var added, removed []string
			for i := range 25 {
				added = append(added, fmt.Sprintf("herramienta-nueva-%02d", i))
				removed = append(removed, fmt.Sprintf("herramienta-vieja-%02d", i))
			}
			st := h.m.ficha.cur()
			st.experience.Workspaces[0].Diff = commands.NewExperienceDiff("1", "2", added, removed)
			h.mustShow("actualizar a " + expShort("2"))
			h.keys("pgdown", "pgdown", "pgdown")
			h.screen()
			h.choose2("upgrade")
			h.keys("enter")
			h.mustShow("cambios más, en la pestaña")
		})
	}
}

// Administrar a 80×24 y 120×36: las tres columnas, las fichas y los
// formularios nuevos entran sin cortar las filas elegidas (screen comprueba
// el tamaño de cada fila).
func TestAdminViewSizes(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := identsFake()
			f.extraTargets = []string{"vps-2"}
			h := newHarness(t, f, size[0], size[1])
			h.toAdmin(kindWorkspaces)
			h.mustShow("administrar", "workspaces", "● api", "pagos · laptop", "5 de 5")
			h.keys("right")
			h.mustShow("cuentas")
			h.keys("esc", "J")
			h.mustShow("proyectos", "infra", "landing", "pagos", "3 de 3")
			h.adminPick("pagos")
			h.keys("right")
			h.mustShow("pagos", "acme", "tiene 2 workspaces", "pagos-repo", "principal", "git@example.com:pagos.git")
			h.keys("l", "l")
			h.mustShow("api", "laptop · en marcha", "notas", "No se puede borrar mientras tenga")
			h.keys("esc", "e")
			h.mustShow("editar pagos", "labels", "identidades", "repositorios", "ícono", "guardar")
			h.keys("esc", "J")
			h.mustShow("○ laptop", "responde", "esta máquina", "3 de 3")
			h.keys("r", "right")
			h.mustShow("laptop", "raíz ~/yoby", "✓ conexión", "✓ git")
			h.keys("l")
			h.mustShow("api", "docs")
			h.keys("esc", "e")
			h.mustShow("editar laptop", "alias SSH", "raíz", "esta máquina", "guardar")
			h.keys("esc", "n")
			h.mustShow("nuevo servidor", "crear")
			h.keys("esc", "J")
			h.mustShow("agentes", "claude", "Claude Code", "codex")
			h.keys("right")
			h.mustShow("servidores", "laptop", "no instalado", "vps-2")
			h.keys("esc", "J")
			h.mustShow("cliente", "! llaves", "Ana <ana@cliente.test>")
			h.keys("right")
			h.mustShow("~/.ssh/cliente", "no existe")
			h.keys("esc", "e")
			h.mustShow("editar cliente", "git: nombre", "git: correo", "llaves SSH")
			h.keys("esc")
			if h.m.mode != modeAdmin {
				t.Fatalf("modo %v", h.m.mode)
			}
		})
	}
}

// «Producción en la lista»: la fila lleva la señal roja y la vista previa
// nombra el túnel; apagado, no.
func TestProductionSignal(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := dayFake()
			f.production = map[string][]string{"api": {"pedidos"}, "notas": {"viejo"}}
			h := newHarness(t, f, size[0], size[1])
			h.choose("api")
			if !strings.Contains(rowOf(h, "api"), "PROD") || strings.Contains(rowOf(h, "web"), "PROD") || strings.Contains(rowOf(h, "notas"), "PROD") {
				t.Fatalf("filas:\n%s", h.screen())
			}
			content, _ := h.m.render()
			if !strings.Contains(content, productionStyle().Render("PROD")) {
				t.Error("la señal no va en rojo")
			}
			h.mustShow("producción", "Túnel abierto a producción:", "pedidos")

			// Se apagó desde aquí, o se cerró afuera: ya no.
			h.m.entries["api"].state = commands.WorkspaceStopped
			if strings.Contains(h.screen(), "PROD") {
				t.Fatalf("apagado:\n%s", h.screen())
			}
			f.mu.Lock()
			f.production = nil
			f.mu.Unlock()
			h.keys("r")
			if strings.Contains(h.screen(), "PROD") || strings.Contains(h.screen(), "pedidos") {
				t.Fatalf("cerrado:\n%s", h.screen())
			}
			h.screen()
		})
	}
	// En administrar, también.
	f := dayFake()
	f.production = map[string][]string{"api": {"pedidos"}}
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindWorkspaces)
	h.mustShow("PROD")
}
