package tui

import (
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La tecla del menú distingue mayúsculas: x apaga el elegido y X, todos.
func TestMenuKeyCase(t *testing.T) {
	h := newHarness(t, dayFake(), 80, 24)
	h.keys("space", "x")
	if it, ok := h.m.menuSelected(); !ok || it.id != "act:stop" {
		t.Fatalf("x eligió %+v", it)
	}
	h.keys("backspace", "X")
	if it, ok := h.m.menuSelected(); !ok || it.id != "act:stop-all" {
		t.Fatalf("X eligió %+v", it)
	}
	h.keys("enter")
	if h.m.mode != modeBatch || h.m.batch == nil || h.m.batch.kind != batchStop {
		t.Fatalf("espacio X enter: modo %v, %+v", h.m.mode, h.m.batch)
	}
	h.mustShow("¿Apagar los 2 encendidos?", "api, web")
	h.keys("esc", "space", "U")
	if it, ok := h.m.menuSelected(); !ok || it.id != "act:upgrade-all" {
		t.Fatalf("U eligió %+v", it)
	}
	// Buscar un workspace por su nombre sigue sin distinguir mayúsculas.
	h.keys("esc", "space")
	h.typeText("NOTAS")
	if it, ok := h.m.menuSelected(); !ok || it.id != "ws:notas" {
		t.Fatalf("NOTAS eligió %+v", it)
	}
}

// X y U solo con algo que tocar, y nunca con otra de a varios en curso:
// entonces se ofrece ver su progreso.
func TestMenuBatchOffers(t *testing.T) {
	f := newFake()
	f.project("pagos")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(1))
	h := newHarness(t, f, 80, 24)
	h.keys("space")
	h.mustNotShow("apagar todos")
	h.mustShow("U actualizar la experiencia de todos")
	h.keys("esc")

	f = dayFake()
	f.gate("stop:api")
	h = newHarness(t, f, 80, 24)
	h.keys("space", "X", "enter", "enter", "esc", "space")
	h.mustShow("ver el progreso de apagar todos")
	h.mustNotShow("apagar todos los encendidos", "actualizar la experiencia de todos")
	h.keys("esc")
	f.release("stop:api")
	h.settle()
}

// Fuera del menú, X y U dicen cómo llegar a ellas: lo que corta no está a un
// toque.
func TestListBatchKeysHint(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("X")
	if h.m.mode != modeList || h.m.notice != "para apagar todos: espacio X enter" {
		t.Fatalf("X: modo %v, aviso %q", h.m.mode, h.m.notice)
	}
	h.keys("U")
	if h.m.notice != "para actualizar todos: espacio U enter" || len(f.list(&f.stopped)) != 0 || len(f.list(&f.expCalls)) != 0 {
		t.Fatalf("U: aviso %q, apagados %v, experiencia %v", h.m.notice, f.list(&f.stopped), f.list(&f.expCalls))
	}
}
