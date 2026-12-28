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

// Una prueba de conexión en curso: cancelar la corta y termina.
func TestQuitTargetCheckCancel(t *testing.T) {
	f := targetsFake()
	f.gate("check:vps")
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("r", "q")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.mustShow("Hay 1 en curso.")
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
}

// Un guardado en curso se espera, y un borrado también.
func TestQuitAdminSaveWait(t *testing.T) {
	f := targetsFake()
	f.gate("save:vps")
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.adminPick("vps")
	h.keys("e")
	h.typeField("ssh", "otro")
	h.acceptForm()
	h.keys("ctrl+c")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("ctrl+c: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.keys("e")
	if h.quit {
		t.Fatal("salió con un guardado en curso")
	}
	f.release("save:vps")
	h.until("salir", func() bool { return h.quit })
	if got := admCalls(f, "target edit"); !slices.Equal(got, []string{"target edit vps ssh=otro"}) {
		t.Fatalf("llamadas = %v", got)
	}

	f = targetsFake()
	f.gate("delete:vps-2")
	h = newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.adminPick("vps-2")
	h.keys("space", "d", "enter", "right", "enter", "q")
	h.mustShow("Hay 1 en curso.")
	h.keys("e")
	f.release("delete:vps-2")
	h.until("salir", func() bool { return h.quit })
}

// Con un guardado en curso, q también pregunta si salir; y si se crea un
// servidor con alias mientras se sale, no se prueba su conexión.
func TestQuitAdminSaveNoCheck(t *testing.T) {
	f := targetsFake()
	f.gate("save:vps-3")
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.keys("n")
	h.typeField("nombre", "vps-3")
	h.typeField("ssh", "vps-3")
	h.acceptForm()
	h.keys("q")
	if h.m.mode != modeQuit {
		t.Fatalf("q con un guardado en curso: modo %v", h.m.mode)
	}
	h.keys("e")
	f.release("save:vps-3")
	h.until("salir", func() bool { return h.quit })
	if got := admCalls(f, "target check"); len(got) != 0 {
		t.Fatalf("probó la conexión mientras salía: %v", got)
	}
}

// Un servidor creado con alias mientras se pregunta si salir se prueba al
// desistir.
func TestQuitAdminSaveCheckLater(t *testing.T) {
	f := targetsFake()
	f.gate("save:vps-3")
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindTargets)
	h.keys("n")
	h.typeField("nombre", "vps-3")
	h.typeField("ssh", "vps-3")
	h.acceptForm()
	h.keys("q")
	f.release("save:vps-3")
	h.settle()
	if h.m.mode != modeQuit {
		t.Fatalf("el guardado sacó de la pregunta: modo %v", h.m.mode)
	}
	if got := admCalls(f, "target check"); len(got) != 0 {
		t.Fatalf("probó mientras preguntaba: %v", got)
	}
	h.keys("esc")
	h.settle()
	if got := admCalls(f, "target check"); !slices.Equal(got, []string{"target check vps-3"}) {
		t.Fatalf("pruebas al desistir = %v", got)
	}
}

// Una actualización de un agente en curso: cancelar corta su contexto y
// termina; una consulta de agentes también se corta.
func TestQuitAgentCancel(t *testing.T) {
	f := agentsFake()
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("laptop")
	f.gate("upgrade:claude@laptop")
	h.keys("space")
	h.pickMenu("adm:agent-upgrade")
	h.keys("q")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.mustShow("Hay 1 en curso.")
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
	if n := f.blocked.Load(); n != 0 {
		t.Fatalf("la actualización no se cortó: %d esperando", n)
	}

	f = agentsFake()
	f.gate("agents:laptop")
	h = newHarness(t, f, 80, 24)
	h.toAdmin(kindAgents)
	h.keys("q")
	if h.m.mode != modeQuit {
		t.Fatalf("q con una consulta en curso: modo %v", h.m.mode)
	}
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
}

// Guardar o borrar un proyecto en curso: salir pregunta y espera.
func TestQuitProjectSaveWait(t *testing.T) {
	f := projsFake()
	f.gate("save:pagos")
	h := newHarness(t, f, 80, 24)
	h.toAdmin(kindProjects)
	h.adminPick("pagos")
	h.keys("e")
	h.toggle("identidades", "personal")
	h.acceptForm()
	h.keys("ctrl+c")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("ctrl+c: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.keys("c")
	if h.quit {
		t.Fatal("salió con un guardado en curso")
	}
	f.release("save:pagos")
	h.until("salir", func() bool { return h.quit })

	f = projsFake()
	f.gate("delete:facturas")
	h = newHarness(t, f, 80, 24)
	h.toAdmin(kindProjects)
	h.adminPick("facturas")
	h.keys("space", "d", "enter", "right", "enter", "q")
	h.mustShow("Hay 1 en curso.")
	h.keys("e")
	if h.quit {
		t.Fatal("salió con un borrado en curso")
	}
	f.release("delete:facturas")
	h.until("salir", func() bool { return h.quit })
}

// Fijar herramientas en curso: q pregunta, y cancelar corta la operación y
// sale.
func TestQuitMiseCancel(t *testing.T) {
	f := miseFakeProjs()
	f.gate("lock:pagos")
	h := newHarness(t, f, 80, 24)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:lock")
	h.keys("q")
	if h.m.mode != modeQuit || h.quit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	h.mustShow("Hay 1 en curso.")
	h.keys("c")
	h.until("salir", func() bool { return h.quit })
	if n := f.blocked.Load(); n != 0 {
		t.Fatalf("fijar no se cortó: %d esperando", n)
	}

	// Lo mismo con la revisión de una importación, desde su ventana.
	src := &importSource{entries: []string{"tool:node"}}
	f = importFake(src)
	f.gate("import:pagos")
	h = newHarness(t, f, 80, 24)
	h.toProjectTools("pagos")
	h.keys("space")
	h.pickMenu("adm:import")
	h.keys("enter")
	h.keys("ctrl+c")
	if h.m.mode != modeQuit {
		t.Fatalf("ctrl+c con una revisión en curso: modo %v", h.m.mode)
	}
	// esc desiste y vuelve a la ventana de importar.
	h.keys("esc")
	if h.m.mode != modeImport {
		t.Fatalf("esc: modo %v", h.m.mode)
	}
	h.keys("ctrl+c", "c")
	h.until("salir", func() bool { return h.quit })
}
