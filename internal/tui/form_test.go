package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

func tea_shiftTab() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift} }

// menuDo abre el menú de espacio y elige la acción que dice text.
func (h *harness) menuDo(text string) {
	h.t.Helper()
	h.keys("space")
	h.typeText(text)
	h.keys("enter")
}

// fieldAt es el campo elegido del formulario abierto, o «crear».
func (h *harness) fieldAt() string {
	h.t.Helper()
	f := h.m.form
	if f == nil {
		h.t.Fatal("no hay formulario abierto")
	}
	if x := f.current(); x != nil {
		return x.key
	}
	return "crear"
}

// Recorrer el formulario: tab y ↓ pasan al siguiente y saltan los fijos,
// shift+tab y ↑ vuelven, ←→ cambian una opción, ⏎ avanza y en «crear»
// acepta; esc cierra sin crear.
func TestFormKeys(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := dayFake()
			f.project("dos", "acme")
			f.projects[len(f.projects)-1].Identities = []string{"trabajo", "otra"}
			f.idents = append(f.idents, "otra")
			h := newHarness(t, f, size[0], size[1])
			h.keys("n")
			if h.m.mode != modeForm || h.m.form.kind != formWorkspace {
				t.Fatalf("n no abrió el formulario de workspace: modo %v", h.m.mode)
			}
			h.mustShow("nuevo workspace", "proyecto", "servidor", "identidad", "rama", "nombre")
			if got := h.fieldAt(); got != "proyecto" {
				t.Fatalf("campo = %s", got)
			}
			// pagos permite una sola identidad: queda fija y se salta.
			if x := h.m.form.field("identidad"); !x.fixed || x.value != "trabajo" {
				t.Fatalf("identidad = %+v", x)
			}
			h.keys("tab")
			if got := h.fieldAt(); got != "target" {
				t.Fatalf("tab: campo = %s", got)
			}
			h.keys("tab")
			if got := h.fieldAt(); got != "rama" {
				t.Fatalf("tab no saltó la identidad fija: campo = %s", got)
			}
			h.send(tea_shiftTab())
			if got := h.fieldAt(); got != "target" {
				t.Fatalf("shift+tab: campo = %s", got)
			}
			h.keys("shift+tab", "right")
			if got := h.m.form.get("proyecto"); got == "pagos" {
				t.Fatalf("→ no cambió el proyecto")
			}
			// Con dos identidades, el campo se elige.
			for h.m.form.get("proyecto") != "dos" {
				h.keys("right")
			}
			if x := h.m.form.field("identidad"); x.fixed || len(x.opts) != 2 {
				t.Fatalf("identidad con dos = %+v", x)
			}
			// La barra dice las teclas del campo.
			if bottom := lastLine(h.screen()); !strings.Contains(bottom, "←→ elegir") || !strings.HasPrefix(bottom, " NUEVO ") {
				t.Fatalf("barra = %q", bottom)
			}
			// ⏎ avanza hasta «crear».
			for range 8 {
				h.keys("enter")
				if h.fieldAt() == "crear" {
					break
				}
			}
			if got := h.fieldAt(); got != "crear" {
				t.Fatalf("⏎ no llegó a crear: %s", got)
			}
			h.mustShow("ícono", "semilla", "crear")
			if bottom := lastLine(h.screen()); !strings.Contains(bottom, "⏎ crear") {
				t.Fatalf("barra en crear = %q", bottom)
			}
			// esc cierra sin crear.
			h.keys("esc")
			if h.m.form != nil || h.m.mode != modeList || len(f.list(&f.creates)) != 0 || len(f.list(&f.checks)) != 0 {
				t.Fatalf("esc: form %v, modo %v, creates %v", h.m.form, h.m.mode, f.list(&f.creates))
			}
		})
	}
}

// Un nombre no válido queda como error en su campo, que queda elegido, y no
// se crea nada.
func TestFormInvalidName(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("n", "tab", "tab", "tab")
	if got := h.fieldAt(); got != "nombre" {
		t.Fatalf("campo = %s", got)
	}
	for range len(h.m.form.get("nombre")) {
		h.keys("backspace")
	}
	h.typeText("Mi API")
	h.acceptForm()
	if got := h.fieldAt(); got != "nombre" {
		t.Fatalf("el error no eligió el nombre: %s", got)
	}
	h.mustShow("no está en kebab-case")
	if len(f.list(&f.checks)) != 1 || len(f.list(&f.creates)) != 0 || h.m.entries["Mi API"] != nil {
		t.Fatalf("checks %v, creates %v", f.list(&f.checks), f.list(&f.creates))
	}
	// Corregirlo quita el error.
	h.keys("backspace")
	h.mustNotShow("no está en kebab-case")
}

// A 80×24 el formulario de proyecto se desplaza: con cuatro repositorios,
// el campo ícono y su vista previa se ven.
func TestFormScrolls(t *testing.T) {
	h := newHarness(t, dayFake(), 80, 24)
	h.menuDo("nuevo proy")
	if h.m.mode != modeForm || h.m.form.kind != formProject {
		t.Fatalf("no se abrió el formulario de proyecto: modo %v", h.m.mode)
	}
	h.typeText("pagos2")
	h.keys("tab", "tab", "tab")
	if got := h.fieldAt(); got != "repositorios" {
		t.Fatalf("campo = %s", got)
	}
	for _, r := range []string{"git@host:org/uno.git", "git@host:org/dos.git", "git@host:org/tres.git", "git@host:org/cuatro.git"} {
		h.typeText(r)
		h.keys("enter")
	}
	if got := len(h.m.form.field("repositorios").items); got != 4 {
		t.Fatalf("repositorios = %d", got)
	}
	h.keys("tab")
	if got := h.fieldAt(); got != "icono" {
		t.Fatalf("campo = %s", got)
	}
	h.mustShow("ícono", "shapes:pagos2", "‹ shapes ›")
	// Y vuelve arriba al subir.
	h.send(tea_shiftTab())
	h.send(tea_shiftTab())
	h.send(tea_shiftTab())
	h.send(tea_shiftTab())
	h.mustShow("nombre", "pagos2")
}

// Con un filtro, el formulario ofrece los targets con un workspace a la vista
// o sin ninguno, también el de esta máquina, y las identidades de un proyecto
// a la vista o de ninguno; un nombre en uso por algo oculto se rechaza sin
// decir de qué es.
func TestFormWithinFilter(t *testing.T) {
	f := newFake()
	f.project("pagos", "acme")
	f.project("infra", "globex")
	f.projects[1].Identities = []string{"globex-id"}
	f.idents = []string{"trabajo", "globex-id", "libre"}
	f.workspace("infra", "infra", "laptop", commands.WorkspaceRunning, nil)
	f.workspace("infra-vps", "infra", "vps", commands.WorkspaceRunning, nil)
	f.extraTargets = []string{"nube"}
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 120, 36)

	h.keys("n")
	if h.m.form == nil || h.m.form.kind != formWorkspace {
		t.Fatalf("n: form %+v", h.m.form)
	}
	if got := h.m.form.field("target").opts; !slices.Equal(got, []string{"nube"}) {
		t.Fatalf("targets = %v, quiero solo nube", got)
	}
	h.mustNotShow("laptop", "vps", "globex", "infra")
	// Un nombre de algo oculto.
	h.keys("tab", "tab", "tab")
	for range len(h.m.form.get("nombre")) {
		h.keys("backspace")
	}
	h.typeText("infra")
	h.acceptForm()
	h.mustShow("Ese nombre no se puede usar.")
	h.mustNotShow("globex", "laptop")
	if len(f.list(&f.checks)) != 0 {
		t.Fatalf("se validó con el comando: %v", f.list(&f.checks))
	}
	h.keys("esc")

	// El de proyecto: identidades del proyecto a la vista o de ninguno.
	h.menuDo("nuevo proy")
	if got := h.m.form.field("identidades").opts; !slices.Equal(got, []string{"libre", "trabajo"}) {
		t.Fatalf("identidades = %v", got)
	}
	if got := h.m.form.field("labels"); !slices.Equal(got.opts, []string{"acme"}) || !slices.Equal(got.items, []string{"acme"}) {
		t.Fatalf("labels = %+v", got)
	}
	h.mustNotShow("globex")
	// Un proyecto oculto.
	h.typeText("infra")
	h.keys("tab", "tab", "space")
	h.keys("tab", "tab", "tab")
	if got := h.fieldAt(); got != "crear" {
		t.Fatalf("campo = %s", got)
	}
	h.keys("enter")
	h.mustShow("Ese nombre no se puede usar.")
	h.mustNotShow("globex")
}

// Una fila que se crea reserva su nombre: otro formulario no lo puede usar.
func TestFormNameOfCreatingRow(t *testing.T) {
	f := dayFake()
	f.gate("create:pagos-2")
	h := newHarness(t, f, 120, 36)
	h.keys("n", "tab", "tab", "tab")
	for range len(h.m.form.get("nombre")) {
		h.keys("backspace")
	}
	h.typeText("pagos-2")
	h.acceptForm()
	if e := h.m.entries["pagos-2"]; e == nil || e.action == nil || e.action.kind != actionCreate {
		t.Fatalf("pagos-2 no se está creando: %+v", e)
	}
	h.keys("n")
	if got := h.m.form.get("nombre"); got == "pagos-2" {
		t.Fatalf("se sugirió el nombre de la fila que se crea")
	}
	h.keys("tab", "tab", "tab")
	for range len(h.m.form.get("nombre")) {
		h.keys("backspace")
	}
	h.typeText("pagos-2")
	h.acceptForm()
	h.mustShow("Ese nombre no se puede usar.")
	h.keys("esc")
	f.release("create:pagos-2")
	h.settle()
}

// Un error del catálogo al validar, con un filtro, no se muestra entero.
func TestFormCatalogErrorWhileFiltered(t *testing.T) {
	f := dayFake()
	f.project("secreto", "globex")
	f.remembered = []string{"acme"}
	f.checkErr = &commands.Error{Code: "catalog.invalid", Category: commands.CategoryCatalogInvalid, Message: "projects/secreto/project.toml: label repetida"}
	h := newHarness(t, f, 120, 36)
	h.keys("n")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	if got := h.fieldAt(); got != "crear" {
		t.Fatalf("campo = %s", got)
	}
	h.keys("enter")
	h.mustNotShow("secreto")
	h.mustShow("filtro oculta")
}

// Como en el prototipo: el formulario de workspace empieza con el ícono de
// su proyecto, el nombre y «proyecto en servidor», al día con lo elegido.
func TestFormHeaderWorkspace(t *testing.T) {
	f := dayFake()
	f.extraTargets = []string{"nube"}
	h := newHarness(t, f, 120, 36)
	h.keys("n")
	h.mustShow("pagos en laptop")
	h.keys("tab")
	for h.m.form.get("target") != "nube" {
		h.keys("right")
	}
	h.mustShow("pagos en nube")
	h.keys("tab", "tab")
	for range len([]rune(h.m.form.get("nombre"))) {
		h.keys("backspace")
	}
	h.mustShow("sin nombre")
	h.typeText("cobros-1")
	header := strings.Join(strings.Split(h.screen(), "\n")[:12], "\n")
	if !strings.Contains(header, "cobros-1") {
		t.Fatalf("la cabecera no sigue al nombre:\n%s", header)
	}
}

// El de proyecto: el nombre, sus labels y la vista previa del ícono; las
// opciones de varias van una por fila, ● marcada y ○ no.
func TestFormHeaderProject(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.menuDo("nuevo proy")
	h.mustShow("sin nombre", "shapes:proyecto")
	h.typeText("cobros")
	h.keys("tab", "space")
	h.mustShow("shapes:cobros")
	screen := h.screen()
	for _, want := range []string{"[x] acme", "[ ] globex"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("falta %q:\n%s", want, screen)
		}
	}
	// Una por fila: acme y globex no comparten línea.
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, "acme") && strings.Contains(l, "globex") {
			t.Fatalf("las opciones van en una fila: %q", l)
		}
	}
	// La cabecera nombra las labels marcadas.
	header := strings.Join(strings.Split(screen, "\n")[:12], "\n")
	if !strings.Contains(header, "cobros") || !strings.Contains(header, "acme") {
		t.Fatalf("cabecera:\n%s", header)
	}
}

// Un campo sin el foco ocupa una línea con su resumen; el elegido se
// despliega con una barra a la izquierda, y entre campos hay una línea en
// blanco.
func TestFormFocusedFieldOnly(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 40)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	// Solo dentro de la ventana, debajo de su título.
	line := func(screen, word string) string {
		in := false
		for _, l := range strings.Split(screen, "\n") {
			in = in || strings.Contains(l, "nuevo proyecto")
			if in && strings.Contains(l, word) {
				return l
			}
		}
		return ""
	}
	screen := h.screen()
	if strings.Contains(screen, "globex") {
		t.Fatalf("las opciones de labels se ven sin el foco:\n%s", screen)
	}
	if l := line(screen, "labels"); !strings.Contains(l, "ninguna") {
		t.Fatalf("labels sin el foco: %q", l)
	}
	if l := line(screen, "repositorios"); !strings.Contains(l, "ninguno") {
		t.Fatalf("repositorios sin el foco: %q", l)
	}
	if l := line(screen, "nombre "); !strings.Contains(l, "▌") || strings.Contains(line(screen, "labels"), "▌") {
		t.Fatalf("la barra va solo en el campo elegido:\n%s", screen)
	}
	h.keys("tab", "space")
	screen = h.screen()
	if !strings.Contains(screen, "[ ] globex") || !strings.Contains(line(screen, "globex"), "▌") {
		t.Fatalf("labels con el foco:\n%s", screen)
	}
	// Al dejar labels, queda lo marcado en una línea.
	h.keys("tab")
	screen = h.screen()
	if l := line(screen, "labels"); !strings.Contains(l, "acme") || strings.Contains(screen, "globex") {
		t.Fatalf("labels al dejarla: %q\n%s", l, screen)
	}
	// Una línea en blanco entre nombre y labels.
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		if strings.Contains(l, "nombre ") && strings.Contains(l, "cobros") && i+1 < len(lines) {
			if strings.Contains(lines[i+1], "labels") {
				t.Fatalf("nombre y labels pegados:\n%s", screen)
			}
		}
	}
}

// ↑↓ se mueven dentro de una lista sin salir de ella; tab y shift+tab cambian
// de campo; espacio y x marcan una opción, y escribir sobre una opción pasa a
// la fila de una nueva. En un campo de una línea, ↑↓ no hacen nada.
func TestFormArrowsStayInField(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 40)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("down", "up")
	if got := h.fieldAt(); got != "nombre" {
		t.Fatalf("↑↓ en nombre cambiaron de campo: %s", got)
	}
	h.keys("tab")
	x := h.m.form.field("labels")
	h.keys("up", "up")
	if got := h.fieldAt(); got != "labels" || x.at != 0 {
		t.Fatalf("↑ en la primera opción: campo %s, fila %d", got, x.at)
	}
	h.keys("x")
	if !slices.Equal(x.items, []string{"acme"}) {
		t.Fatalf("x no marcó: %v", x.items)
	}
	h.keys("down", "space")
	if !slices.Equal(x.items, []string{"acme", "globex"}) {
		t.Fatalf("espacio no marcó: %v", x.items)
	}
	for range 5 {
		h.keys("down")
	}
	if got := h.fieldAt(); got != "labels" || x.at != len(x.opts) {
		t.Fatalf("↓ en la última fila: campo %s, fila %d", got, x.at)
	}
	// En la fila de una nueva, x se escribe.
	h.typeText("xtra")
	h.keys("enter")
	if !slices.Contains(x.items, "xtra") {
		t.Fatalf("no se agregó xtra: %v", x.items)
	}
	// Escribir sobre una opción lleva a la fila de una nueva.
	h.keys("up", "up")
	h.typeText("nueva")
	if x.at != len(x.opts) || x.value != "nueva" {
		t.Fatalf("fila %d, escrito %q", x.at, x.value)
	}
	h.keys("enter", "tab")
	if got := h.fieldAt(); got != "identidades" && got != "identidad" {
		t.Fatalf("tab: campo = %s", got)
	}
	h.keys("shift+tab")
	if got := h.fieldAt(); got != "labels" {
		t.Fatalf("shift+tab: campo = %s", got)
	}
	// En una elección de una línea, ←→ cambian y ↑↓ no salen.
	for h.fieldAt() != "ícono" && h.fieldAt() != "icono" {
		h.keys("tab")
	}
	before := h.m.form.get(h.m.form.current().key)
	h.keys("down", "right")
	if h.m.form.get(h.m.form.current().key) == before || (h.fieldAt() != "ícono" && h.fieldAt() != "icono") {
		t.Fatalf("→ en el ícono: campo %s", h.fieldAt())
	}
}

// 2.ª ronda: el escenario de la spec tal cual; el espacio se escribe en una
// entrada de texto; pegar sobre una opción pasa a la fila de una nueva; con
// algo escrito, el pie dice que ⏎ lo agrega.
func TestFormSecondRound(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 40)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab")
	x := h.m.form.field("labels")
	h.typeText("nueva")
	h.keys("enter")
	h.typeText("xtra")
	h.keys("enter")
	if !slices.Contains(x.items, "nueva") || !slices.Contains(x.items, "xtra") || slices.Contains(x.items, "acme") {
		t.Fatalf("labels = %v", x.items)
	}

	// Pegar sobre una opción.
	h.keys("up", "up")
	if x.at >= len(x.opts) {
		t.Fatalf("no quedó sobre una opción: %d", x.at)
	}
	h.send(pasted("cliente-2"))
	if x.at != len(x.opts) || x.value != "cliente-2" {
		t.Fatalf("pegar: fila %d, escrito %q", x.at, x.value)
	}
	// Con algo escrito y el cursor sobre una opción, ⏎ agrega.
	h.keys("up")
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "⏎ agregar") {
		t.Fatalf("pie con texto pendiente = %q", bottom)
	}

	// El espacio se escribe en una entrada (repositorios).
	h.keys("enter", "tab", "tab")
	h.typeText("mi")
	h.keys("space")
	h.typeText("ruta")
	if got := h.m.form.field("repositorios").value; got != "mi ruta" {
		t.Fatalf("repositorios = %q", got)
	}
}

// 2.ª ronda: con más opciones que alto, la fila del cursor queda a la vista.
func TestFormLongFieldScroll(t *testing.T) {
	f := dayFake()
	for i := range 17 {
		f.project(fmt.Sprintf("p%02d", i), fmt.Sprintf("cliente-%02d", i))
	}
	h := newHarness(t, f, 80, 24)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab")
	x := h.m.form.field("labels")
	for range len(x.opts) + 2 {
		h.keys("down")
	}
	h.typeText("visible")
	if !strings.Contains(h.screen(), "+ visible") {
		t.Fatalf("la fila donde se escribe no se ve:\n%s", h.screen())
	}
	h.keys("up")
	last := x.opts[len(x.opts)-1]
	if !strings.Contains(h.screen(), last) {
		t.Fatalf("la última opción (%s) no se ve:\n%s", last, h.screen())
	}
}

// 3.ª ronda: a 80×24, con una label escrita, el pie sigue diciendo esc.
func TestFormFooterFits(t *testing.T) {
	h := newHarness(t, dayFake(), 80, 24)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab")
	h.typeText("nueva")
	h.keys("up")
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "agregar") || !strings.Contains(bottom, "esc") {
		t.Fatalf("pie a 80×24 = %q", bottom)
	}
}

// El ícono del formulario de workspace: la familia sigue al proyecto y la
// semilla al nombre hasta que el usuario los toca; la cabecera muestra el que
// tendrá (ADR-0042).
func TestFormWorkspaceIcon(t *testing.T) {
	f := prFake()
	f.project("cobros")
	f.projects[1].Icon = "cats:cobros"
	h := newHarness(t, f, 120, 36)
	h.keys("n")
	fm := h.m.form
	if fm.get("proyecto") != "pr-32" || fm.get("icono") != "dogs" || fm.get("semilla") != fm.get("nombre") {
		t.Fatalf("valores = %v", fm.values())
	}
	h.mustShow("dogs:" + fm.get("nombre"))
	// Otro proyecto: la familia lo sigue.
	h.keys("left")
	if fm.get("proyecto") != "cobros" || fm.get("icono") != "cats" || fm.get("semilla") != "cobros" {
		t.Fatalf("con cobros = %v", fm.values())
	}
	h.keys("right")
	// El nombre: la semilla lo sigue.
	for h.fieldAt() != "nombre" {
		h.keys("tab")
	}
	for range len(fm.get("nombre")) {
		h.keys("backspace")
	}
	h.typeText("pr-32-srv")
	if fm.get("semilla") != "pr-32-srv" {
		t.Fatalf("semilla = %q", fm.get("semilla"))
	}
	h.mustShow("dogs:pr-32-srv")
	// Otra familia con →: ya no sigue al proyecto.
	h.keys("tab", "right")
	style := fm.get("icono")
	if style == "dogs" || !fm.styled {
		t.Fatalf("→ no cambió la familia: %q", style)
	}
	h.keys("shift+tab", "shift+tab", "shift+tab", "shift+tab", "shift+tab")
	if h.fieldAt() != "proyecto" {
		t.Fatalf("campo = %s", h.fieldAt())
	}
	h.keys("right", "left")
	if fm.get("icono") != style {
		t.Fatalf("la familia elegida siguió al proyecto: %q", fm.get("icono"))
	}
	// Otra semilla: el nombre ya no la cambia.
	for h.fieldAt() != "semilla" {
		h.keys("tab")
	}
	for range len(fm.get("semilla")) {
		h.keys("backspace")
	}
	h.typeText("remoto")
	h.keys("shift+tab", "shift+tab")
	h.typeText("-2")
	if fm.get("nombre") != "pr-32-srv-2" || fm.get("semilla") != "remoto" {
		t.Fatalf("valores = %v", fm.values())
	}
	h.mustShow(style + ":remoto")
	h.acceptForm()
	if got := f.list(&f.createIcons); !slices.Contains(got, "pr-32-srv-2="+style+":remoto") {
		t.Fatalf("íconos pedidos = %v", got)
	}
	if e := h.m.entries["pr-32-srv-2"]; e == nil || e.icon != style+":remoto" {
		t.Fatalf("fila = %+v", e)
	}
}

// Una semilla inválida o vacía no se acepta: el campo semilla queda elegido
// con el error, y no se crea nada.
func TestFormWorkspaceInvalidSeed(t *testing.T) {
	for _, seed := range []string{"Mi Semilla", ""} {
		f := prFake()
		h := newHarness(t, f, 120, 36)
		h.keys("n")
		for h.fieldAt() != "semilla" {
			h.keys("tab")
		}
		for range len(h.m.form.get("semilla")) {
			h.keys("backspace")
		}
		h.typeText(seed)
		h.acceptForm()
		if got := h.fieldAt(); got != "semilla" || h.m.form.field("semilla").err == "" {
			t.Fatalf("%q: campo %s, error %q", seed, got, h.m.form.field("semilla").err)
		}
		if len(f.list(&f.creates)) != 0 {
			t.Fatalf("%q: se creó %v", seed, f.list(&f.creates))
		}
	}
}

// A 80×24 el formulario de workspace no entra entero: un error general de la
// validación queda a la vista junto a «crear».
func TestFormGeneralErrorVisibleAt80x24(t *testing.T) {
	f := prFake()
	f.checkErr = cmdErr("git.check_failed", "no se pudo revisar el catálogo")
	h := newHarness(t, f, 80, 24)
	h.keys("n")
	h.acceptForm()
	h.settle()
	if h.fieldAt() != "crear" || h.m.form.err == "" {
		t.Fatalf("campo %s, error %q", h.fieldAt(), h.m.form.err)
	}
	h.mustShow("no se pudo revisar el catálogo")
}
