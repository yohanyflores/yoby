package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Crear un proyecto: nombre, una identidad y una label marcadas, y aceptar.
// También sin workspaces.
func TestProjectForm(t *testing.T) {
	for _, withWorkspaces := range []bool{true, false} {
		f := dayFake()
		if !withWorkspaces {
			f.items = nil
		}
		h := newHarness(t, f, 120, 36)
		h.menuDo("nuevo proy")
		if h.m.form == nil || h.m.form.kind != formProject {
			t.Fatalf("workspaces %v: no se abrió el formulario de proyecto", withWorkspaces)
		}
		h.mustShow("nuevo proyecto", "nombre", "labels", "identidades", "repositorios", "ícono")
		h.typeText("cobros")
		// labels: acme y globex; espacio marca la primera.
		h.keys("tab")
		if bottom := lastLine(h.screen()); !strings.Contains(bottom, "espacio x marcar") {
			t.Fatalf("barra en labels = %q", bottom)
		}
		h.keys("space")
		// Una label nueva, con ⏎.
		h.typeText("interno")
		h.keys("enter")
		if got := h.m.form.field("labels").items; !slices.Equal(got, []string{"acme", "interno"}) {
			t.Fatalf("labels = %v", got)
		}
		h.keys("enter", "space", "tab", "tab", "tab")
		if got := h.fieldAt(); got != "crear" {
			t.Fatalf("campo = %s", got)
		}
		h.keys("enter")
		if h.m.form != nil {
			t.Fatalf("el formulario sigue abierto: %+v", h.m.form)
		}
		if got := f.list(&f.projCalls); !slices.Equal(got, []string{"check:cobros", "create:cobros"}) {
			t.Fatalf("llamadas = %v", got)
		}
		opts := f.projOpts[0]
		if !slices.Equal(opts.Identities, []string{"trabajo"}) || !slices.Equal(opts.Labels, []string{"acme", "interno"}) || opts.SetIcon {
			t.Fatalf("opciones = %+v", opts)
		}
		h.mustShow("proyecto cobros creado")
		if h.m.projects["cobros"] == nil {
			t.Fatal("el manager no conoce cobros")
		}
	}
}

// Sin identidades que ofrecer, el formulario lo dice, nombra yoby identity
// add y no se acepta.
func TestProjectFormWithoutIdentities(t *testing.T) {
	f := dayFake()
	f.idents = nil
	h := newHarness(t, f, 80, 24)
	h.menuDo("nuevo proy")
	h.mustShow("No hay identidades que ofrecer", "`yoby", "identity add`")
	h.typeText("cobros")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if got := f.list(&f.projCalls); len(got) != 0 {
		t.Fatalf("se llamó al comando: %v", got)
	}
	if got := h.fieldAt(); got != "identidades" {
		t.Fatalf("no quedó elegido el campo que falta: %s", got)
	}
	// Sin marcar una identidad, tampoco.
	f2 := dayFake()
	h = newHarness(t, f2, 80, 24)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	h.mustShow("Hace falta al menos una identidad")
	if got := f2.list(&f2.projCalls); len(got) != 0 {
		t.Fatalf("se llamó al comando: %v", got)
	}
}

// Con un filtro, el proyecto empieza con sus labels y hace falta una.
func TestProjectFormFilterLabels(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 120, 36)
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab", "space", "tab", "space")
	if got := h.m.form.field("labels").items; len(got) != 0 {
		t.Fatalf("labels = %v", got)
	}
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	h.mustShow("Hace falta una label del filtro: acme.")
	if got := h.fieldAt(); got != "labels" {
		t.Fatalf("campo = %s", got)
	}
	if len(f.list(&f.projCalls)) != 0 {
		t.Fatalf("se llamó al comando: %v", f.list(&f.projCalls))
	}
}

// Un error del comando queda en el formulario, en su campo.
func TestProjectFormCommandError(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.menuDo("nuevo proy")
	h.typeText("pagos")
	h.keys("tab", "tab", "space")
	for h.fieldAt() != "crear" {
		h.keys("tab")
	}
	h.keys("enter")
	if h.m.form == nil {
		t.Fatal("el formulario se cerró")
	}
	if got := h.fieldAt(); got != "nombre" {
		t.Fatalf("campo = %s", got)
	}
	h.mustShow("ya existe")
}

// Repositorios: se agregan con ⏎, validados al agregarlos; uno repetido no
// cambia la lista; backspace sin texto quita el último.
func TestProjectFormRepos(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	h.menuDo("nuevo proy")
	h.keys("tab", "tab", "tab")
	if got := h.fieldAt(); got != "repositorios" {
		t.Fatalf("campo = %s", got)
	}
	h.mustShow("un servidor remoto clona")
	h.typeText("git@host:org/api.git")
	h.keys("enter")
	h.typeText("https://otro/api")
	h.keys("enter")
	x := h.m.form.field("repositorios")
	if !slices.Equal(x.items, []string{"git@host:org/api.git"}) {
		t.Fatalf("lista = %v", x.items)
	}
	h.mustShow(`ya hay un repositorio "api"`)
	// Lo escrito queda para corregirlo; vaciarlo y backspace quita el último.
	for range len(x.value) {
		h.keys("backspace")
	}
	h.keys("backspace")
	if len(h.m.form.field("repositorios").items) != 0 {
		t.Fatalf("backspace no quitó el último: %v", x.items)
	}
}

// ctrl+f elige una carpeta de este host y la agrega como ruta absoluta, sin
// `~`; una ruta escrita a mano no se cambia por la carpeta de arriba.
func TestProjectFormRepoFolder(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, "src", "pagos"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.menuDo("nuevo proy")
	h.keys("tab", "tab", "tab")
	h.send(keyMsgCtrl('f'))
	if !h.m.picking() || !h.m.picker.absolute {
		t.Fatal("ctrl+f no abrió el selector")
	}
	h.keys("down", "enter") // src
	h.keys("down", "enter") // pagos
	h.keys("enter")         // usar esta carpeta
	want := filepath.Join(home, "src", "pagos")
	if got := h.m.form.field("repositorios").items; !slices.Equal(got, []string{want}) {
		t.Fatalf("lista = %v, quiero %s", got, want)
	}
	// Escrita: no existe y queda tal cual, absoluta.
	h.send(keyMsgCtrl('f'))
	h.keys("e")
	for range 10 {
		h.keys("backspace")
	}
	h.typeText("~/src/otro-repo")
	h.keys("enter")
	want2 := filepath.Join(home, "src", "otro-repo")
	if got := h.m.form.field("repositorios").items; !slices.Equal(got, []string{want, want2}) {
		t.Fatalf("lista = %v", got)
	}
	if h.m.mode != modeForm {
		t.Fatalf("modo = %v", h.m.mode)
	}
}

// Ícono: ←→ cambian el estilo, la semilla es el nombre y la vista previa
// sigue sin bloquear; SetIcon solo si no es el de por defecto.
func TestProjectFormIcon(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	f.gate("icon")
	h.menuDo("nuevo proy")
	h.typeText("cobros")
	h.keys("tab", "tab", "space", "tab", "tab")
	if got := h.fieldAt(); got != "icono" {
		t.Fatalf("campo = %s", got)
	}
	h.mustShow("shapes:cobros")
	styles := commands.IconStyles().Styles
	for h.m.form.get("icono") != "rings" {
		h.keys("left")
	}
	if !slices.Contains(styles, "rings") {
		t.Fatal("rings no es un estilo")
	}
	// La vista previa no llegó y el formulario responde igual.
	h.mustShow("rings:cobros", "‹ rings ›")
	h.keys("tab", "enter")
	if len(f.projOpts) != 1 || !f.projOpts[0].SetIcon || f.projOpts[0].Icon != "rings:cobros" {
		t.Fatalf("opciones = %+v", f.projOpts)
	}
	f.release("icon")
	h.settle()
	if st := h.m.icons["raw:rings:cobros"]; st == nil || !st.done {
		t.Fatalf("la vista previa no llegó: %+v", st)
	}
}

func keyMsgCtrl(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
