package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// sharedTunnels es api con dos destinos del 15432, uno de producción, un
// túnel propio y el servicio postgres.
func sharedTunnels() *fake {
	f := ctlFakeAPI()
	c := f.ctlf()
	c.serviceNames = []string{"oracle", "postgres"}
	c.declared = []commands.ProjectTunnelInfo{
		{Name: "pedidos-prod", Port: 15432, Destination: "db.interna:5432 por deploy@bastion", To: "db.interna:5432", Via: "deploy@bastion", Production: true},
		{Name: "pedidos-qa", Port: 15432, Destination: "qa.interna:5432 por deploy@bastion", To: "qa.interna:5432", Via: "deploy@bastion"},
		{Name: "panel", Port: 18080, Destination: "bash scripts/tunel.sh", Command: []string{"bash", "scripts/tunel.sh"}, CommandLine: "bash scripts/tunel.sh"},
	}
	for _, t := range c.declared {
		c.tunnels = append(c.tunnels, commands.TunnelInfo{Name: t.Name, Port: t.Port, Destination: t.Destination, Production: t.Production, Declared: true, State: "closed"})
	}
	return f
}

func (h *ctlHarness) saved() []string { return h.f.list(&h.f.ctlf().saved) }

// at exige el campo elegido del formulario abierto.
func (h *ctlHarness) at(key string) {
	h.t.Helper()
	f := h.c.in.form
	if f == nil {
		h.t.Fatalf("no hay formulario\n%s", h.screen())
	}
	got := "crear"
	if x := f.current(); x != nil {
		got = x.key
	}
	if got != key {
		h.t.Fatalf("campo = %s, quiero %s\n%s", got, key, h.screen())
	}
}

// «Crear uno hacia la base local»: con el teclado, eligiendo el servicio.
func TestTunnelFormCreateService(t *testing.T) {
	h := newCtlHarness(t, sharedTunnels(), 100, 34)
	h.toTunnels("pedidos-qa")
	h.keys("n")
	h.mustShow("nuevo túnel de pagos", "Vale para todos los workspaces de pagos: api, web.", "un servicio del proyecto", "[ crear ]")
	h.at("nombre")
	h.typeText("pedidos-local")
	h.keys("enter")
	h.at("puerto")
	h.typeText("15432")
	h.mustShow("También lo usa pedidos-prod, pedidos-qa")
	h.keys("tab", "tab")
	h.at("servicio")
	h.keys("right")
	h.mustShow("‹ postgres ›")
	h.keys("tab")
	h.typeText("5432")
	h.keys("tab")
	h.at("producción")
	h.keys("tab")
	h.at("crear")
	h.keys("enter")
	if got := h.saved(); !slices.Equal(got, []string{"create pedidos-local 15432 postgres:5432 false"}) {
		t.Fatalf("guardado = %q", got)
	}
	h.mustShow("Túnel pedidos-local de pagos", "puerto 15432", "○ pedidos-local")
	h.mustNotShow("nuevo túnel de pagos")
	// Queda elegido, y ⏎ lo abre.
	h.keys("enter")
	h.mustDo("up pedidos-local")
	h.mustShow("● pedidos-local abierto")
}

// «Error en un campo»: el error va en su campo, lo escrito sigue y nada se
// guarda; al corregirlo se guarda.
func TestTunnelFormFieldErrors(t *testing.T) {
	h := newCtlHarness(t, sharedTunnels(), 100, 34)
	h.toTunnels("panel")
	h.keys("n")
	h.typeText("otro")
	h.keys("tab")
	h.typeText("99999")
	h.keys("tab", "tab", "tab")
	h.typeText("1521")
	h.keys("tab", "tab", "enter")
	h.at("puerto")
	h.mustShow("✕ 99999 no es un puerto", "otro", "1521")
	if got := h.saved(); len(got) != 0 {
		t.Fatalf("guardó %q", got)
	}
	// El cursor dentro del texto: inicio, supr, → y fin.
	h.keys("home", "delete", "delete", "right", "delete", "end")
	h.typeText("7")
	if got := h.c.in.form.get("puerto"); got != "997" {
		t.Fatalf("puerto = %q", got)
	}
	h.keys("left", "left", "backspace", "tab", "tab", "tab", "tab", "tab", "enter")
	if got := h.saved(); !slices.Equal(got, []string{"create otro 97 oracle:1521 false"}) {
		t.Fatalf("guardado = %q", got)
	}
}

// Cambiar de tipo cambia los campos sin perder lo escrito, y un bastión vacío
// no se guarda como un túnel directo.
func TestTunnelFormKinds(t *testing.T) {
	h := newCtlHarness(t, sharedTunnels(), 100, 34)
	h.toTunnels("panel")
	h.keys("n")
	h.typeText("otro")
	h.keys("tab")
	h.typeText("15000")
	h.keys("tab", "right")
	h.at("tipo")
	h.mustShow("‹ otro destino ›", "destino")
	h.mustNotShow("servicio ", "bastión")
	h.keys("tab")
	h.typeText("db:5432")
	h.keys("shift+tab", "right")
	h.mustShow("‹ por un bastión ›", "bastión", "db:5432")
	h.keys("tab", "tab", "tab", "tab", "enter")
	h.at("bastión")
	h.mustShow("Hace falta el bastión")
	// Lo pegado entra en el campo elegido.
	h.send(tea.PasteMsg{Content: "yo@salto\n"})
	h.keys("shift+tab", "right")
	h.mustShow("‹ un comando propio ›", "comando")
	h.mustNotShow("db:5432")
	h.keys("tab")
	h.typeText("bash x.sh")
	h.keys("shift+tab", "left", "tab", "tab", "tab", "right", "tab", "enter")
	if got := h.saved(); !slices.Equal(got, []string{"create otro 15000 db:5432 por yo@salto true"}) {
		t.Fatalf("guardado = %q", got)
	}
}

// Editar: con sus valores y sin cambiar el nombre; esc no guarda, y el
// control y su sección siguen.
func TestTunnelFormEdit(t *testing.T) {
	f := sharedTunnels()
	h := newCtlHarness(t, f, 100, 34)
	h.toTunnels("pedidos-qa")
	h.keys("e")
	h.at("puerto")
	h.mustShow("editar pedidos-qa", "15432", "por un bastión", "deploy@bastion", "qa.interna:5432", "[ guardar ]")
	h.typeText("9")
	h.keys("esc")
	h.mustNotShow("editar pedidos-qa")
	h.mustShow("○ pedidos-qa")
	if len(h.saved()) != 0 || h.c.sec != secTunnels || h.c.in.ficha == nil {
		t.Fatalf("esc: %q, sección %v", h.saved(), h.c.sec)
	}
	h.keys("e", "tab", "tab", "tab", "end")
	h.at("destino")
	h.keys("backspace")
	h.typeText("3")
	h.keys("tab", "tab", "enter")
	if got := h.saved(); !slices.Equal(got, []string{"save pedidos-qa 15432 qa.interna:5433 por deploy@bastion false"}) {
		t.Fatalf("guardado = %q", got)
	}
	h.toTunnels("panel")
	h.keys("e")
	h.mustShow("un comando propio", "bash scripts/tunel.sh")
	h.keys("esc")

	// Uno que ya no está declarado, y un catálogo que no se lee.
	f.mu.Lock()
	f.ctlfLocked().declared = nil
	f.mu.Unlock()
	h.keys("e")
	h.mustShow("ya no declara panel")
	h.keys("esc")
	f.mu.Lock()
	f.ctlfLocked().errs["project-tunnels"] = cmdErr("catalog.load_failed", "roto")
	f.mu.Unlock()
	h.keys("n")
	h.mustShow("No se pudieron leer los túneles: roto")
	h.keys("esc", "1")
	if h.c.sec != secPorts {
		t.Fatal("el formulario no se cerró")
	}
}

// Con el mouse: un clic elige el campo, y fuera cierra sin guardar. Mientras
// guarda, nada responde.
func TestTunnelFormMouse(t *testing.T) {
	f := sharedTunnels()
	h := newCtlHarness(t, f, 100, 34)
	h.toTunnels("panel")
	h.clickOn("key", "n")
	h.at("nombre")
	h.clickOn("ffield", "1")
	h.at("puerto")
	h.clickOn("key", "tab")
	h.at("tipo")
	h.send(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft})
	if h.c.in.form != nil || len(h.saved()) != 0 {
		t.Fatalf("el clic fuera no lo cerró: %q", h.saved())
	}
	// La vigilancia sigue con el formulario abierto.
	h.keys("n")
	f.tunnelState("pedidos-prod", "open")
	h.tick()
	h.at("nombre")
	h.mustShow("nuevo túnel de pagos")
	if got := h.c.production(); !slices.Equal(got, []string{"pedidos-prod"}) {
		t.Fatalf("producción = %v", got)
	}
}

// Sin servicios, el tipo servicio lo explica y no se puede guardar.
func TestTunnelFormNoServices(t *testing.T) {
	f := sharedTunnels()
	f.ctlf().serviceNames = nil
	h := newCtlHarness(t, f, 80, 24)
	h.toTunnels("panel")
	h.keys("n")
	h.typeText("x")
	h.keys("tab")
	h.typeText("1500")
	h.keys("tab")
	h.mustShow("‹ por un bastión ›")
	h.keys("left", "left")
	h.mustShow("no declara servicios")
	h.keys("tab", "tab", "tab", "enter")
	if len(h.saved()) != 0 || h.c.in.form == nil {
		t.Fatalf("guardó %q", h.saved())
	}
}

// Borrar uno se confirma con el teclado, y dice si sigue abierto.
func TestControlTunnelDelete(t *testing.T) {
	f := sharedTunnels()
	f.tunnelState("pedidos-qa", "open")
	h := newCtlHarness(t, f, 100, 30)
	h.toTunnels("pedidos-qa")
	h.keys("x")
	h.mustShow("¿Borrar pedidos-qa de pagos?", "todos los workspaces del proyecto", "Aquí está abierto, y sigue así")
	h.send(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft})
	h.mustNotShow("¿Borrar")
	if len(h.saved()) != 0 {
		t.Fatalf("borró con el mouse: %q", h.saved())
	}
	h.keys("x", "enter")
	if got := h.saved(); !slices.Equal(got, []string{"delete pedidos-qa"}) {
		t.Fatalf("borrado = %q", got)
	}
	h.mustShow("● pedidos-qa", "ya no está declarado", "Túnel pedidos-qa borrado de pagos")
	// Uno sin declarar no se edita ni se borra otra vez: solo se cierra.
	for _, it := range h.c.tunnelActions() {
		if strings.HasPrefix(it.id, "tun:edit") || strings.HasPrefix(it.id, "tun:delete") {
			t.Fatalf("ofrece %s", it.name)
		}
	}
}

// Un destino vacío se dice en su campo, sin bastión y con él.
func TestTunnelFormEmptyDestination(t *testing.T) {
	h := newCtlHarness(t, sharedTunnels(), 100, 34)
	h.toTunnels("pedidos-qa")
	for _, via := range []bool{false, true} {
		h.keys("n")
		h.typeText("nuevo")
		h.keys("tab")
		h.typeText("1500")
		h.keys("tab", "right")
		if via {
			h.keys("right", "tab")
			h.typeText("yo@bastion")
		}
		h.keys("tab", "tab", "tab", "enter")
		h.at("destino")
		h.mustShow("Hace falta el destino")
		if len(h.saved()) != 0 {
			t.Fatalf("guardó %q", h.saved())
		}
		h.keys("esc")
	}
}

// El puerto del servicio elegido se sugiere si se conoce, sin pisar lo que
// escribió el usuario ni reponer lo que borró.
func TestTunnelFormSuggestsServicePort(t *testing.T) {
	f := sharedTunnels()
	f.ctlf().services = []commands.ServiceInfo{
		{Name: "oracle", Ports: []uint16{1521}, Declared: true, State: "stopped"},
		{Name: "postgres", Ports: []uint16{5432, 9000}, Declared: true, State: "running"},
	}
	h := newCtlHarness(t, f, 100, 34)
	h.toTunnels("pedidos-qa")
	h.keys("n", "tab", "tab", "tab")
	h.at("servicio")
	value := func() string { return h.c.in.form.get("puerto-servicio") }
	if value() != "1521" {
		t.Fatalf("oracle = %q", value())
	}
	h.keys("right")
	if value() != "5432" {
		t.Fatalf("postgres = %q", value())
	}
	h.keys("tab", "backspace", "backspace", "backspace", "backspace")
	if value() != "" {
		t.Fatalf("borrado = %q", value())
	}
	h.typeText("5433")
	h.keys("shift+tab", "right")
	if value() != "5433" {
		t.Fatalf("lo escrito = %q", value())
	}
}
