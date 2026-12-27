package tui

import (
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// fiveRunning son cinco workspaces en marcha en la máquina actual.
func fiveRunning() (*fake, []string) {
	f := newFake()
	f.project("pagos")
	names := []string{"alfa", "bravo", "charlie", "delta", "eco"}
	for i, ws := range names {
		f.workspace(ws, "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(i+1))
	}
	return f, names
}

// Apagar todos en curso, salir y cancelar: espera el apagado en curso, no
// empieza los que faltan y termina.
func TestQuitStopAllCancel(t *testing.T) {
	f, _ := fiveRunning()
	f.gate("stop:bravo")
	h := newHarness(t, f, 80, 24)
	h.keys("space", "X", "enter", "enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"alfa", "bravo"}) {
		t.Fatalf("apagados = %v", got)
	}
	h.keys("q")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.mustShow("Hay 1 en curso.")
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"alfa", "bravo"}) {
		t.Fatalf("empezó otros apagados: %v", got)
	}
}

// Esperar y salir: termina de apagar todos antes de salir.
func TestQuitStopAllWait(t *testing.T) {
	f, names := fiveRunning()
	f.gate("stop:alfa")
	h := newHarness(t, f, 80, 24)
	h.keys("space", "X", "enter", "enter", "q", "e")
	if h.quit {
		t.Fatal("salió con apagados en curso")
	}
	f.release("stop:alfa")
	h.until("salir", func() bool { return h.quit })
	if got := f.list(&f.stopped); !slices.Equal(got, names) {
		t.Fatalf("apagados = %v", got)
	}
}

// Un cambio de experiencia en curso también se espera o se cancela.
func TestQuitExperienceApply(t *testing.T) {
	f := fichaFake()
	f.gate("expyes:laptop")
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right")
	h.choose2("upgrade")
	h.keys("enter", "enter", "q")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
	if e := h.m.entries["api"]; e.action != nil || e.failure == nil || !e.failure.cancelled {
		t.Fatalf("api: acción %+v, fallo %+v", e.action, e.failure)
	}
}

// Actualizar todos en curso: cancelar corta la aplicación y sale.
func TestQuitUpgradeAll(t *testing.T) {
	f := upgradeFake()
	f.expOf["api"] = "1"
	f.gate("expyes:laptop")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter", "enter", "q")
	h.mustShow("Hay 2 en curso.")
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
}
