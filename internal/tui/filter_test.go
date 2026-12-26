package tui

import (
	"slices"
	"strings"
	"testing"
)

// Un cliente: solo se ven sus workspaces, arriba dice acme, y al volver a
// abrir el manager sigue elegida.
func TestFilterOneClient(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("f", "space", "enter")
	if got := strings.Join(h.rowIDs(), " "); got != "api web notas docs" {
		t.Fatalf("filas = %q con acme", got)
	}
	if top := strings.Split(h.screen(), "\n")[0]; !strings.Contains(top, "labels: acme") {
		t.Fatalf("la barra de arriba no dice acme: %q", top)
	}
	if !slices.Equal(f.remembered, []string{"acme"}) {
		t.Fatalf("recordado = %v", f.remembered)
	}

	again := newHarness(t, f, 80, 24)
	if !slices.Equal(again.m.filter, []string{"acme"}) {
		t.Fatalf("al volver a abrir, filtro = %v", again.m.filter)
	}
	again.mustNotShow("infra")
}

// Cancelar: con acme puesta, f, marcar otra y esc deja acme.
func TestFilterCancel(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 80, 24)
	h.keys("f", "down", "space", "esc")
	if !slices.Equal(h.m.filter, []string{"acme"}) {
		t.Fatalf("filtro = %v después de esc", h.m.filter)
	}
	if len(f.saved) != 0 {
		t.Fatalf("esc guardó %v", f.saved)
	}
	// Desmarcar todo y aplicar es ver todos.
	h.keys("f", "space", "enter")
	if len(h.m.filter) != 0 || len(h.rowIDs()) != 5 {
		t.Fatalf("sin labels, filtro %v y filas %v", h.m.filter, h.rowIDs())
	}
}

// Si ninguna label recordada existe, se dice en vez de mostrar todo, y no se
// consulta nada.
func TestFilterForgotten(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"initech"}
	h := newHarness(t, f, 80, 24)
	h.mustShow("Ninguna label del último filtro existe", "initech")
	h.mustNotShow("api", "infra", "laptop", "vps")
	if got := f.list(&f.queried); len(got) != 0 {
		t.Fatalf("consultó %v sin filtro válido", got)
	}
	h.keys("enter", "space", "/")
	if got := f.list(&f.opened); len(got) != 0 {
		t.Fatalf("abrió %v sin lista", got)
	}
	if lastLine(h.screen()) != " f labels q salir " {
		t.Fatalf("barra de abajo = %q", lastLine(h.screen()))
	}
	h.keys("f", "space", "enter")
	if !slices.Equal(h.m.filter, []string{"acme"}) || len(h.m.forgotten) != 0 {
		t.Fatalf("filtro = %v, olvidado = %v", h.m.filter, h.m.forgotten)
	}
	h.mustShow("api")
}

// everyMode recorre lo que el usuario puede ver: la lista con cada fila
// elegida, el menú vacío y con texto, y la búsqueda; y devuelve todo junto.
func everyMode(h *harness, texts ...string) string {
	var b strings.Builder
	for _, id := range h.rowIDs() {
		h.choose(id)
		b.WriteString(h.screen())
	}
	h.keys("space")
	b.WriteString(h.screen())
	for _, s := range texts {
		h.typeText(s)
		b.WriteString(h.screen())
		for range s {
			h.keys("backspace")
		}
	}
	h.keys("esc", "/")
	for _, s := range texts {
		h.typeText(s)
		b.WriteString(h.screen())
		for range s {
			h.keys("backspace")
		}
	}
	h.keys("esc")
	return b.String()
}

// Servidor de otro cliente: vps solo tiene workspaces de globex y no
// responde; con acme no hay aviso de vps ni se le consulta.
func TestFilterNamesNothingElse(t *testing.T) {
	f := dayFake()
	f.remembered = []string{"acme"}
	f.openErr["api"] = cmdErr("target.ssh_failed", "ssh: connect to host laptop: Connection refused")
	h := newHarness(t, f, 120, 36)
	if slices.Contains(f.list(&f.queried), "vps") {
		t.Fatal("consultó vps, que no queda a la vista")
	}
	// Con un error y un aviso a la vista, también.
	h.keys("enter")
	seen := everyMode(h, "in", "vp", "glo", "x")
	for _, hidden := range []string{"vps", "globex", "infra"} {
		if strings.Contains(seen, hidden) {
			t.Errorf("con acme, la pantalla nombra %q", hidden)
		}
	}
}

// Respuesta tardía: se abre infra, de globex, se cambia el filtro a acme,
// y la apertura falla después: la pantalla no nombra infra.
func TestFilterLateResponse(t *testing.T) {
	f := dayFake()
	delete(f.down, "vps")
	f.openErr["infra"] = cmdErr("clone.failed", "no se pudo clonar infra-repo en vps")
	h := newHarness(t, f, 80, 24)
	h.choose("infra")
	f.gate("open:infra")
	f.gate("q:vps")
	h.keys("enter")
	h.send(tickMsg{})
	h.keys("f", "space", "enter")
	f.mu.Lock()
	f.down["vps"] = "target.unreachable"
	f.mu.Unlock()
	f.release("open:infra")
	f.release("q:vps")
	h.settle()
	if e := h.m.entries["infra"]; e.failure == nil {
		t.Fatal("el fallo de infra no llegó")
	}
	seen := everyMode(h, "in", "vp")
	for _, hidden := range []string{"vps", "globex", "infra"} {
		if strings.Contains(seen, hidden) {
			t.Errorf("después de la respuesta tardía, la pantalla nombra %q", hidden)
		}
	}
	// Salir con infra fuera de la vista, sin nada en curso, no pregunta.
	h.keys("q")
	if !h.quit {
		t.Fatal("q no salió")
	}
}

// Abrir por nombre: /pag y enter abre el primero que coincide.
func TestSearchOpens(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.choose("docs")
	h.keys("/")
	h.typeText("pag")
	if got := strings.Join(h.rowIDs(), " "); got != "api notas" {
		t.Fatalf("filas con pag = %q", got)
	}
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("aperturas = %v, quiero [api]", got)
	}
	if h.m.mode != modeList || len(h.rowIDs()) != 5 {
		t.Fatalf("después de enter, modo %v y filas %v", h.m.mode, h.rowIDs())
	}
}

// Cancelar: api elegido, /web y esc vuelve a la lista completa con api.
func TestSearchCancel(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("/")
	h.typeText("web")
	if h.m.selected != "web" {
		t.Fatalf("buscando, elegido = %q", h.m.selected)
	}
	h.keys("esc")
	if h.m.selected != "api" || len(h.rowIDs()) != 5 {
		t.Fatalf("después de esc, elegido %q y filas %v", h.m.selected, h.rowIDs())
	}
	// Dentro del filtro: con acme, infra no aparece aunque se lo busque.
	h.keys("f", "space", "enter", "/")
	h.typeText("infra")
	if len(h.rowIDs()) != 0 {
		t.Fatalf("con acme, /infra encuentra %v", h.rowIDs())
	}
	h.mustShow("Ningún workspace coincide")
	h.keys("enter")
	if got := f.list(&f.opened); len(got) != 0 {
		t.Fatalf("enter sin coincidencias abrió %v", got)
	}
}

// Un filtro que no se pudo recordar se aplica igual, y se avisa.
func TestFilterSaveFails(t *testing.T) {
	f := dayFake()
	f.saveErr = cmdErr("state.write_failed", "disco lleno")
	h := newHarness(t, f, 80, 24)
	h.keys("f", "space", "enter")
	if !slices.Equal(h.m.filter, []string{"acme"}) {
		t.Fatalf("filtro = %v", h.m.filter)
	}
	h.mustShow("no se pudo recordar el filtro")
}

// Buscar y actuar: /mig, ↓ y espacio dejan la lista reducida con el menú
// del elegido; esc, ya fuera del menú, devuelve la lista completa.
func TestSearchThenAct(t *testing.T) {
	f := dayFake()
	f.workspace("mig", "pagos", "laptop", "running", hoursAgo(4))
	f.workspace("mig-remoto", "pagos", "laptop", "running", hoursAgo(5))
	h := newHarness(t, f, 120, 36)
	h.keys("/")
	h.typeText("mig")
	h.mustShow("workspaces ⌕ mig█")
	h.mustShow("2 de 7")
	if bottom := lastLine(h.screen()); bottom != " BUSCAR ⏎ abrir ventana ↑↓ elegir esc quitar " {
		t.Fatalf("barra de abajo buscando = %q", bottom)
	}
	h.keys("down")
	if h.m.mode != modeList || h.m.selected != "mig-remoto" {
		t.Fatalf("después de ↓: modo %v, elegido %q", h.m.mode, h.m.selected)
	}
	if got := strings.Join(h.rowIDs(), " "); got != "mig mig-remoto" {
		t.Fatalf("la lista no siguió reducida: %q", got)
	}
	h.mustShow("workspaces ⌕ mig ")
	h.mustShow("2 de 7")
	h.mustNotShow("mig█")
	if bottom := lastLine(h.screen()); !strings.HasPrefix(bottom, " BUSCAR ⏎ abrir ventana esc quitar búsqueda ") {
		t.Fatalf("barra de abajo con la búsqueda puesta = %q", bottom)
	}
	// Los atajos valen: el menú es el de mig-remoto.
	h.keys("space")
	h.mustShow("apagar mig-remoto")
	h.keys("esc")
	if h.m.search != "mig" {
		t.Fatalf("cerrar el menú quitó la búsqueda: %q", h.m.search)
	}
	// / sigue escribiendo donde quedó.
	h.keys("/")
	h.typeText("-r")
	if got := strings.Join(h.rowIDs(), " "); got != "mig-remoto" || h.m.search != "mig-r" {
		t.Fatalf("seguir escribiendo: filas %q, búsqueda %q", got, h.m.search)
	}
	h.keys("down", "esc")
	if len(h.rowIDs()) != 7 || h.m.search != "" || h.m.selected != "mig-remoto" {
		t.Fatalf("después de esc: filas %v, búsqueda %q, elegido %q", h.rowIDs(), h.m.search, h.m.selected)
	}
	h.mustNotShow("⌕ mig")
	if bottom := lastLine(h.screen()); !strings.HasPrefix(bottom, " DÍA ") {
		t.Fatalf("barra de abajo sin búsqueda = %q", bottom)
	}
	h.mustNotShow("2 de 7")
	// Mientras se escribe, ⏎ abre el primero que coincide.
	h.keys("/")
	h.typeText("remoto")
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"mig-remoto"}) {
		t.Fatalf("aperturas = %v", got)
	}
}

// x marca una label del filtro igual que espacio, y la barra lo dice.
func TestFilterMarkWithX(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 30)
	h.keys("f")
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "espacio x marcar") {
		t.Fatalf("barra del filtro = %q", bottom)
	}
	h.keys("x", "enter")
	if len(h.m.filter) != 1 || h.m.filter[0] != "acme" {
		t.Fatalf("filtro = %v", h.m.filter)
	}
}

// Con un filtro, `r` relee las labels de los proyectos antes de consultar:
// un proyecto que entra al filtro muestra sus filas con su target consultado,
// y si lo elegido sale, queda elegido otro a la vista.
func TestRefreshFollowsProjectLabels(t *testing.T) {
	f := dayFake()
	delete(f.down, "vps")
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 80, 24)
	h.choose("api")
	f.mu.Lock()
	for i := range f.projects {
		switch f.projects[i].ID {
		case "infra":
			f.projects[i].Labels, f.projects[i].Icon = []string{"acme"}, "cats:infra"
		case "pagos":
			f.projects[i].Labels = []string{"globex"}
		}
	}
	// Lo que diría workspace list con el catálogo nuevo.
	for i := range f.items {
		switch f.items[i].Project {
		case "infra":
			f.items[i].Labels, f.items[i].Icon = []string{"acme"}, "cats:infra"
		case "pagos":
			f.items[i].Labels = []string{"globex"}
		}
	}
	f.queried = nil
	f.mu.Unlock()
	h.keys("r")
	h.settle()
	if got := strings.Join(h.rowIDs(), " "); !strings.Contains(got, "infra") || strings.Contains(got, "api") {
		t.Fatalf("filas = %q", got)
	}
	if !slices.Contains(f.list(&f.queried), "vps") {
		t.Errorf("no se consultó vps: %v", f.list(&f.queried))
	}
	if e := h.m.entries["infra"]; h.m.wsIcon(e) != "cats:infra" {
		t.Errorf("ícono de infra = %q", h.m.wsIcon(e))
	}
	if e := h.m.selectedEntry(); e == nil || e.id == "api" {
		t.Errorf("elegido = %+v", e)
	}
}
