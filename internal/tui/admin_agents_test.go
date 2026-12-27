package tui

import (
	"slices"
	"strings"
	"testing"
)

// agentsFake es dayFake con vps-1 sin workspaces, el agente mi-agente del
// catálogo, claude 1.0.0 en laptop y vps sin responder.
func agentsFake() *fake {
	f := dayFake()
	f.extraTargets = []string{"vps-1"}
	a := f.admin()
	a.catalogAgents = []string{"mi-agente"}
	a.agentVers["laptop"] = map[string]string{"claude": "1.0.0"}
	a.agentDown["vps"] = "target.ssh_failed"
	return f
}

// agentRow elige el servidor t en la pestaña `servidores` del agente
// elegido.
func (h *harness) agentRow(t string) {
	h.t.Helper()
	if h.m.adm.col != 2 {
		h.keys("right")
	}
	rows := h.m.adminFichaRows()
	to := slices.Index(rows, t)
	if to < 0 {
		h.t.Fatalf("la ficha no muestra %s: %v", t, rows)
	}
	for h.m.adm.row < to {
		h.keys("j")
	}
	for h.m.adm.row > to {
		h.keys("k")
	}
}

// menuHas dice si el menú abierto ofrece id.
func (h *harness) menuHas(id string) bool {
	return slices.ContainsFunc(h.m.menu(), func(it menuItem) bool { return it.id == id })
}

// La lista sale de las definiciones; cada servidor a la vista se consulta
// una vez, y la ficha dice la versión, no instalado o no responde.
func TestAdminAgentList(t *testing.T) {
	f := agentsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	if got := h.m.adminRows(kindAgents); !slices.Equal(got, []string{"claude", "codex", "mi-agente"}) {
		t.Fatalf("agentes = %v", got)
	}
	h.mustShow("claude Claude Code · yoby", "mi-agente catálogo")
	calls := admCalls(f, "agent list")
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"agent list laptop", "agent list vps", "agent list vps-1"}) {
		t.Fatalf("consultas = %v", calls)
	}
	h.keys("right")
	h.mustShow("laptop 1.0.0", "vps no responde", "vps-1 no instalado")
	// Volver a la entidad consulta otra vez, y r también.
	h.keys("esc", "K", "J")
	h.settle()
	if got := admCalls(f, "agent list"); len(got) != 6 {
		t.Fatalf("volver no consultó otra vez: %v", got)
	}
	h.keys("r")
	h.settle()
	if got := admCalls(f, "agent list"); len(got) != 9 {
		t.Fatalf("r no volvió a consultar: %v", got)
	}
}

// Mientras se consulta, el manager responde y la ficha dice «consultando».
func TestAdminAgentQuerying(t *testing.T) {
	f := agentsFake()
	f.gate("agents:laptop")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.keys("right")
	h.mustShow("laptop consultando…")
	h.keys("left", "j")
	if h.m.adminSel() != "codex" {
		t.Fatalf("el manager no responde: elegido %q", h.m.adminSel())
	}
	f.release("agents:laptop")
	h.settle()
	h.keys("k", "right")
	h.mustShow("laptop 1.0.0")
}

// Con un filtro: solo se consultan los servidores a la vista, y la ficha
// cuenta los demás sin nombrarlos.
func TestAdminAgentHiddenTargets(t *testing.T) {
	f := agentsFake()
	f.admin().agentVers["vps"] = map[string]string{"claude": "2.0.0"}
	delete(f.admin().agentDown, "vps")
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindAgents)
	h.settle()
	if got := admCalls(f, "agent list"); !slices.Equal(got, []string{"agent list laptop"}) {
		t.Fatalf("consultas = %v", got)
	}
	h.keys("right")
	h.mustShow("laptop 1.0.0", "y 2 fuera del filtro")
	h.mustNotShow("vps", "2.0.0")
}

// Sin servidores a la vista, la lista igual muestra los agentes, y sus
// fichas no muestran ningún servidor.
func TestAdminAgentNoTargetsShown(t *testing.T) {
	f := newFake()
	f.project("facturas", "acme")
	f.project("otro", "globex")
	f.workspace("w", "otro", "laptop", "stopped", nil)
	f.admin().catalogAgents = []string{"mi-agente"}
	h := newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindAgents)
	h.settle()
	if got := h.m.adminRows(kindAgents); !slices.Equal(got, []string{"claude", "codex", "mi-agente"}) {
		t.Fatalf("agentes = %v", got)
	}
	if got := admCalls(f, "agent list"); len(got) > 0 {
		t.Fatalf("consultó: %v", got)
	}
	h.keys("right")
	h.mustShow("Ningún servidor a la vista: uno fuera del filtro.")
	h.mustNotShow("laptop")
}

// Instalar en un servidor: en segundo plano, una sola vez, y al terminar
// la versión, con el servidor consultado otra vez.
func TestAdminAgentInstall(t *testing.T) {
	f := agentsFake()
	f.admin().latest["claude"] = "1.2.0"
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps-1")
	f.gate("install:claude@vps-1")
	h.keys("space")
	if !h.menuHas("adm:agent-install") || h.menuHas("adm:agent-upgrade") {
		t.Fatalf("menú = %v", h.m.menu())
	}
	for _, it := range h.m.menu() {
		if it.id == "adm:agent-install" {
			if it.name != "instalar claude en vps-1" {
				t.Fatalf("acción = %q", it.name)
			}
		}
	}
	h.pickMenu("adm:agent-install")
	h.mustShow("vps-1 instalando…")
	// Sigue respondiendo, y no ofrece una segunda.
	h.keys("space")
	if h.menuHas("adm:agent-install") {
		t.Fatal("ofrece instalar otra vez mientras se instala")
	}
	h.keys("esc")
	f.release("install:claude@vps-1")
	h.settle()
	if got := admCalls(f, "install"); !slices.Equal(got, []string{"install claude@vps-1 sin preguntas"}) {
		t.Fatalf("instalaciones = %v", got)
	}
	h.mustShow("vps-1 1.2.0 · instalado 1.2.0")
	if got := admCalls(f, "agent list vps-1"); len(got) != 2 {
		t.Fatalf("no volvió a consultar vps-1: %v", got)
	}
}

// Actualizar sin cambios dice que ya estaba en la última.
func TestAdminAgentUpgradeUnchanged(t *testing.T) {
	f := agentsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("laptop")
	h.keys("space")
	h.pickMenu("adm:agent-upgrade")
	h.settle()
	if got := admCalls(f, "upgrade"); !slices.Equal(got, []string{"upgrade claude@laptop sin preguntas"}) {
		t.Fatalf("actualizaciones = %v", got)
	}
	h.mustShow("ya estaba en la última versión")
}

// Un fallo de SSH ofrece repetir con la terminal.
func TestAdminAgentTerminal(t *testing.T) {
	f := agentsFake()
	f.admin().agentErr["install claude@vps-1"] = cmdErr("target.ssh_failed", "falló la conexión SSH con el target vps-1: falta la passphrase")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps-1")
	h.keys("space")
	h.pickMenu("adm:agent-install")
	h.settle()
	h.mustShow("vps-1 no se pudo instalar", "falta la passphrase", "t lo repite con la terminal")
	h.keys("t")
	if h.execs != 1 {
		t.Fatalf("t no cedió la terminal: %d", h.execs)
	}
	if _, text, _ := h.m.agentState("claude", "vps-1"); text != "instalando…" {
		t.Fatalf("estado = %q", text)
	}
}

// Una instalación que termina con otro filtro no nombra el servidor ni lo
// vuelve a consultar.
func TestAdminAgentInstallOtherFilter(t *testing.T) {
	f := agentsFake()
	delete(f.admin().agentDown, "vps")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps")
	f.gate("install:claude@vps")
	h.keys("space")
	h.pickMenu("adm:agent-install")
	h.m.applyFilter([]string{"acme"})
	f.release("install:claude@vps")
	h.settle()
	if !strings.Contains(h.m.notice, "fuera del filtro") || strings.Contains(h.m.notice, "vps") {
		t.Fatalf("aviso = %q", h.m.notice)
	}
	if got := slices.DeleteFunc(admCalls(f, "agent list vps"), func(c string) bool { return c != "agent list vps" }); len(got) != 1 {
		t.Fatalf("volvió a consultar vps: %v", got)
	}
	h.mustNotShow("vps")
}

// Un servidor que no respondió no ofrece instalar ni actualizar.
func TestAdminAgentDownNoActions(t *testing.T) {
	f := agentsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps")
	h.keys("space")
	if h.menuHas("adm:agent-install") || h.menuHas("adm:agent-upgrade") {
		t.Fatalf("menú = %v", h.m.menu())
	}
}

// pickMenu elige id en el menú abierto, con las flechas, y lo hace.
func (h *harness) pickMenu(id string) {
	h.t.Helper()
	for i := 0; ; i++ {
		if it, ok := h.m.menuSelected(); ok && it.id == id {
			break
		}
		if i > len(h.m.menu()) {
			h.t.Fatalf("el menú no ofrece %s: %v", id, h.m.menu())
		}
		h.keys("down")
	}
	h.keys("enter")
}

// Con el error de un servidor, la fila elegida sigue siendo la de su
// servidor: los errores van debajo de la lista.
func TestAdminAgentErrorKeepsRows(t *testing.T) {
	f := agentsFake()
	f.admin().agentErr["upgrade claude@laptop"] = cmdErr("agent.install_failed", "no se pudo actualizar:\nclaude: sin red")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("laptop")
	h.keys("space")
	h.pickMenu("adm:agent-upgrade")
	h.settle()
	h.agentRow("vps-1")
	_, _, dw := adminWidths(120)
	body := h.m.adminTabBody(dw - 5)
	if line := body[h.m.adm.row]; !strings.Contains(line, "vps-1") {
		t.Fatalf("la fila elegida es %q", line)
	}
	h.mustShow("laptop: no se pudo actualizar")
}

// Un filtro que achica la lista de servidores acota la fila elegida, y uno
// que la agranda consulta los que quedan a la vista.
func TestAdminAgentFilterRows(t *testing.T) {
	f := agentsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps-1")
	h.filterTo("acme")
	h.settle()
	if got := h.m.agentTargetSel(); got != "laptop" {
		t.Fatalf("elegido = %q, columna %d, fila %d", got, h.m.adm.col, h.m.adm.row)
	}

	f = agentsFake()
	h = newHarness(t, f, 120, 36)
	h.filterTo("acme")
	h.toAdmin(kindAgents)
	h.settle()
	h.filterTo()
	h.settle()
	calls := admCalls(f, "agent list")
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"agent list laptop", "agent list vps", "agent list vps-1"}) {
		t.Fatalf("consultas = %v", calls)
	}
}

// Una consulta que empezó antes de terminar una instalación no la ve: al
// responder se repite, y el menú ofrece actualizar.
func TestAdminAgentStaleQuery(t *testing.T) {
	f := agentsFake()
	f.admin().latest["claude"] = "1.2.0"
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps-1")
	f.gate("install:claude@vps-1")
	h.keys("space")
	h.pickMenu("adm:agent-install")
	f.gate("agents:vps-1")
	h.keys("r")
	f.release("install:claude@vps-1")
	h.settle()
	f.release("agents:vps-1")
	h.settle()
	if got := admCalls(f, "agent list vps-1"); len(got) != 3 {
		t.Fatalf("consultas de vps-1 = %v", got)
	}
	h.keys("space")
	if !h.menuHas("adm:agent-upgrade") || h.menuHas("adm:agent-install") {
		t.Fatalf("menú = %v", h.m.menu())
	}
}

// Una instalación que termina en un servidor que el filtro oculta no deja
// de contar su consulta en curso: salir la espera.
func TestAdminAgentHiddenDoneKeepsQuery(t *testing.T) {
	f := agentsFake()
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("vps-1")
	f.gate("install:claude@vps-1")
	h.keys("space")
	h.pickMenu("adm:agent-install")
	f.gate("agents:vps-1")
	h.keys("r")
	h.filterTo("acme")
	f.release("install:claude@vps-1")
	h.until("fin de la instalación", func() bool { return h.m.agentOps[agentKey("claude", "vps-1")] == nil })
	if h.m.agentsBusy() == 0 {
		t.Fatal("la consulta en curso dejó de contar")
	}
	h.keys("q")
	if h.quit || h.m.mode != modeQuit {
		t.Fatalf("q: modo %v, salió %v", h.m.mode, h.quit)
	}
	f.release("agents:vps-1")
	h.settle()
}

// Un fallo no tapa lo que respondió la consulta de después.
func TestAdminAgentFailShowsVersion(t *testing.T) {
	f := agentsFake()
	f.admin().agentErr["upgrade claude@laptop"] = cmdErr("agent.install_failed", "no se pudo actualizar")
	h := newHarness(t, f, 120, 36)
	h.toAdmin(kindAgents)
	h.settle()
	h.agentRow("laptop")
	h.keys("space")
	h.pickMenu("adm:agent-upgrade")
	h.settle()
	h.mustShow("laptop 1.0.0 · no se pudo actualizar")
}
