package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

func count(list []string, s string) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

// Un servidor caído: los de laptop se ven y se abren mientras server sigue
// consultándose, y después el aviso nombra server.
func TestSlowTargetDoesNotBlock(t *testing.T) {
	f := newFake()
	f.project("pagos")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(2))
	f.workspace("srv", "pagos", "server", commands.WorkspaceRunning, hoursAgo(1))
	f.gate("q:server")
	h := newHarness(t, f, 80, 24)

	if got := h.m.entries["api"].state; got != commands.WorkspaceStopped {
		t.Fatalf("api = %q mientras server se consulta, quiero stopped", got)
	}
	h.mustShow("consultando server")
	h.mustNotShow("consultando laptop")
	// Elegir api y abrirlo, con server todavía sin responder.
	h.choose("api")
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("aperturas = %v, quiero [api]", got)
	}
	f.mu.Lock()
	f.down["server"] = "target.unreachable"
	f.mu.Unlock()
	// La consulta ya empezó: el fallo entra con la próxima.
	f.release("q:server")
	h.settle()
	h.send(tickMsg{})
	if top := strings.Split(h.screen(), "\n")[0]; !strings.Contains(top, "server no responde") {
		t.Fatalf("la barra de arriba no nombra server: %q", top)
	}
	h.choose("srv")
	h.mustShow("No se pudo consultar server", "Connection")
}

// Una consulta que empezó antes de una acción sobre el mismo workspace no
// pisa lo que la acción dejó.
func TestStaleQueryDoesNotOverwrite(t *testing.T) {
	f := newFake()
	f.project("pagos")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(2))
	h := newHarness(t, f, 80, 24)

	// Una consulta en curso, con api apagado.
	f.gate("q:laptop")
	h.send(tickMsg{})
	// Mientras, api se abre.
	h.keys("enter")
	if got := h.m.entries["api"].state; got != commands.WorkspaceRunning {
		t.Fatalf("api = %q después de abrirse", got)
	}
	f.release("q:laptop")
	h.settle()
	if got := h.m.entries["api"].state; got != commands.WorkspaceRunning {
		t.Fatalf("la consulta vieja pisó a api: %q", got)
	}
	// La siguiente, que empezó después, sí cuenta.
	f.mu.Lock()
	f.state["api"] = commands.WorkspaceStopped
	f.mu.Unlock()
	h.send(tickMsg{})
	if got := h.m.entries["api"].state; got != commands.WorkspaceStopped {
		t.Fatalf("api = %q después de una consulta nueva", got)
	}
}

// Cambio hecho afuera: sin tocar nada, api pasa a últimos.
func TestOutsideChange(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	on, _ := h.m.groups()
	if !slices.ContainsFunc(on, func(e *entry) bool { return e.id == "api" }) {
		t.Fatal("api no está en encendidos")
	}
	f.mu.Lock()
	f.state["api"] = commands.WorkspaceStopped
	f.mu.Unlock()
	h.send(tickMsg{})
	_, last := h.m.groups()
	if !slices.ContainsFunc(last, func(e *entry) bool { return e.id == "api" }) {
		t.Fatalf("api no pasó a últimos: %v", h.rowIDs())
	}
}

// Nunca dos consultas del mismo target a la vez.
func TestNoOverlappingQueries(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	before := count(f.list(&f.queried), "laptop")
	f.gate("q:laptop")
	h.send(tickMsg{})
	h.send(tickMsg{})
	h.keys("r")
	if got := count(f.list(&f.queried), "laptop") - before; got != 1 {
		t.Fatalf("consultas a laptop = %d, quiero 1", got)
	}
	f.release("q:laptop")
	h.settle()
	h.keys("r")
	if got := count(f.list(&f.queried), "laptop") - before; got != 2 {
		t.Fatalf("consultas a laptop = %d después de r, quiero 2", got)
	}
}

// Mientras el usuario no eligió nada, lo elegido es el primero también
// cuando llegan los estados; después ya no cambia solo.
func TestSelectionFollowsFirstUntilSettled(t *testing.T) {
	f := newFake()
	f.project("pagos")
	f.workspace("notas", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(1))
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(3))
	f.workspace("web", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(2))
	f.gate("q:laptop")
	h := newHarness(t, f, 80, 24)
	if h.m.selected != "notas" {
		t.Fatalf("antes de consultar, elegido = %q, quiero notas", h.m.selected)
	}
	f.release("q:laptop")
	h.settle()
	if h.m.selected != "api" {
		t.Fatalf("con los estados, elegido = %q, quiero api", h.m.selected)
	}
	// Ya no sigue al primero: web se enciende afuera y va primero.
	f.mu.Lock()
	f.state["web"] = commands.WorkspaceRunning
	f.lastOpenedNow("web")
	f.mu.Unlock()
	h.send(tickMsg{})
	if h.rowIDs()[0] != "web" || h.m.selected != "api" {
		t.Fatalf("filas %v, elegido %q: quiero web primero y api elegido", h.rowIDs(), h.m.selected)
	}
}

// La lista se reordena: api sigue elegido y enter actúa sobre api.
func TestSelectionSurvivesReorder(t *testing.T) {
	f := newFake()
	f.project("pagos")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("web", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(2))
	h := newHarness(t, f, 80, 24)

	// web se abre: pasa a encendidos detrás de api, que se abrió después.
	f.gate("open:web")
	h.choose("web")
	h.keys("enter")
	if got := strings.Join(h.rowIDs(), " "); got != "api web" {
		t.Fatalf("filas = %q mientras web se abre", got)
	}
	h.choose("api")
	if h.m.selected != "api" {
		t.Fatalf("elegido = %q, quiero api", h.m.selected)
	}
	f.release("open:web")
	h.settle()
	if h.rowIDs()[0] != "web" {
		t.Fatalf("web no pasó primero: %v", h.rowIDs())
	}
	if h.m.selected != "api" {
		t.Fatalf("elegido = %q después de reordenar, quiero api", h.m.selected)
	}
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"web", "api"}) {
		t.Fatalf("aperturas = %v, quiero [web api]", got)
	}
}

// Si lo elegido deja de estar a la vista, queda elegido otro que sí.
func TestSelectionWhenHidden(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.choose("infra")
	// infra es de globex: con acme deja de verse.
	h.keys("f", "space", "enter")
	if !slices.Equal(h.m.filter, []string{"acme"}) {
		t.Fatalf("filtro = %v", h.m.filter)
	}
	e := h.m.selectedEntry()
	if e == nil || e.id == "infra" {
		t.Fatalf("elegido = %v con infra oculto", e)
	}
	h.mustNotShow("infra")
}

// Solo se anuncia la primera consulta de cada target, no las de cada 20 s.
func TestRefreshIsQuiet(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	f.gate("q:laptop")
	h.send(tickMsg{})
	h.mustNotShow("consultando")
	f.release("q:laptop")
	h.settle()
}
