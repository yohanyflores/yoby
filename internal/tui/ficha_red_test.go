package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// redFake es fichaFake con dos puertos en el contenedor de api: el 8000 en
// todas las interfaces y el 5173 solo en localhost.
func redFake() *fake {
	f := fichaFake()
	f.misef().ports["api"] = []commands.ListenedPort{
		{Port: 5173, Scope: "localhost", Listening: true, Reachable: true},
		{Port: 8000, Scope: "all", Listening: true, Reachable: true},
	}
	return f
}

// toNetwork abre la pestaña puertos del elegido.
func (h *harness) toNetwork() {
	h.t.Helper()
	h.keys("right", "right", "right")
	if h.m.ficha == nil || h.m.ficha.tab != tabNetwork {
		h.t.Fatalf("no se abrió puertos: %+v", h.m.ficha)
	}
}

// Puertos de un workspace encendido: los dos con su alcance, y ⏎ en los dos.
func TestFichaNetworkPorts(t *testing.T) {
	for _, size := range sizes {
		f := redFake()
		h := newHarness(t, f, size[0], size[1])
		h.toNetwork()
		h.fichaShows("5173 solo localhost (con puente)", "8000 todas las interfaces")
		if !h.barHas("⏎", "reenviar") {
			t.Fatalf("%v: barra %q", size, lastLine(h.screen()))
		}
		h.keys("down")
		if !h.barHas("⏎", "reenviar") {
			t.Fatalf("%v: barra en el 8000 %q", size, lastLine(h.screen()))
		}
	}
}

// Sin puertos, lo dice.
func TestFichaNetworkEmpty(t *testing.T) {
	h := newHarness(t, fichaFake(), 120, 36)
	h.toNetwork()
	h.fichaShows("No escucha ningún puerto TCP en el contenedor, y el workspace no define ninguno.")
}

// Workspace apagado: lo dice sin conectarse, y r consulta igual, por si el
// estado quedó viejo.
func TestFichaNetworkStopped(t *testing.T) {
	for _, ws := range []string{"notas", "docs"} {
		f := redFake()
		f.misef().ports[ws] = []commands.ListenedPort{{Port: 3000, Scope: "all", Listening: true, Reachable: true}}
		h := newHarness(t, f, 120, 36)
		h.choose(ws)
		h.toNetwork()
		h.fichaShows(ws + " está apagado: no hay puertos que ver. r consulta igual.")
		if got := f.list(&f.misef().fwdCalls); len(got) != 0 {
			t.Fatalf("%s: se conectó: %v", ws, got)
		}
		// El estado era viejo: r consulta y muestra los puertos.
		h.keys("r")
		h.fichaShows("3000 todas las interfaces")
		if got := f.list(&f.misef().fwdCalls); !slices.Equal(got, []string{"list " + ws}) {
			t.Fatalf("%s: consultas %v", ws, got)
		}
	}
}

// El contenedor figura encendido pero no está listo (healthcheck en
// starting): no se lo llama apagado, y r vuelve a consultar.
func TestFichaNetworkNotReady(t *testing.T) {
	f := redFake()
	mf := f.misef()
	mf.forwardErr["list:api"] = cmdErr("workspace.not_running", "el contenedor de api no está en marcha y listo; ejecuta `yoby open api` primero")
	h := newHarness(t, f, 120, 36)
	h.toNetwork()
	h.fichaShows("El contenedor de api no está en marcha y listo; puede estar arrancando.", "r vuelve a consultar")
	h.mustNotShow("apagado")
	f.mu.Lock()
	delete(mf.forwardErr, "list:api")
	f.mu.Unlock()
	h.keys("r")
	h.fichaShows("5173 solo localhost (con puente)")
	if got := f.list(&mf.fwdCalls); !slices.Equal(got, []string{"list api", "list api"}) {
		t.Fatalf("consultas %v", got)
	}
}

// Un puerto que forward no alcanza dice por qué, y ⏎ no hace nada.
func TestFichaNetworkUnreachable(t *testing.T) {
	f := redFake()
	f.misef().ports["api"] = []commands.ListenedPort{{Port: 9000, Scope: "other", Listening: true}}
	h := newHarness(t, f, 120, 36)
	h.toNetwork()
	h.fichaShows("◐ 9000 otra dirección", "○ forward no llega a esa dirección")
	if strings.Contains(h.fichaText(), "reenvía el elegido") {
		t.Fatalf("la ficha ofrece ⏎: %s", h.fichaText())
	}
	if h.barHas("⏎", "reenviar") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
	h.keys("enter")
	if got := f.list(&f.misef().fwdCalls); slices.Contains(got, "window api 9000") {
		t.Fatalf("reenvió: %v", got)
	}
}

// Respuesta tardía: la consulta de otra visita, que trae los puertos
// viejos, no se muestra aunque llegue después de la nueva.
func TestFichaNetworkLateAnswer(t *testing.T) {
	f := redFake()
	f.gate("ports:api")
	h := newHarness(t, f, 120, 36)
	h.toNetwork()
	h.mustShow("consultando…")
	oldVisit, oldSeq := h.m.ficha.visit, h.m.ficha.tabs[tabNetwork].seq
	h.keys("esc")
	f.mu.Lock()
	f.misefLocked().ports["api"] = []commands.ListenedPort{{Port: 4000, Scope: "all", Listening: true, Reachable: true}}
	f.mu.Unlock()
	f.release("ports:api")
	h.settle()
	h.toNetwork()
	h.settle()
	h.fichaShows("4000 todas las interfaces")
	// La vieja llega ahora, con el 5173: se descarta.
	h.send(fichaReadMsg{ws: "api", visit: oldVisit, tab: tabNetwork, seq: oldSeq,
		ports: commands.ForwardListResult{Workspace: "api", Ports: []commands.ListenedPort{{Port: 5173, Scope: "localhost", Listening: true, Reachable: true}}}})
	h.fichaShows("4000 todas las interfaces")
	h.mustNotShow("5173")
}

// Reenviar un puerto: queda en un panel de la pestaña de reenvíos, sin
// bloquear el manager.
func TestFichaNetworkForward(t *testing.T) {
	f := redFake()
	f.gate("window:api")
	h := newHarness(t, f, 120, 36)
	h.toNetwork()
	h.keys("enter")
	h.fichaShows("en curso…")
	// Mientras se lanza, el manager responde.
	h.keys("left")
	if h.m.ficha.tab != tabExperience {
		t.Fatalf("← con el reenvío en curso: %v", h.m.ficha.tab)
	}
	h.keys("right")
	f.release("window:api")
	h.settle()
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api 5173") {
		t.Fatalf("llamadas %v", got)
	}
	h.fichaShows("El reenvío del 5173 quedó en un panel de la pestaña de reenvíos de la ventana del workspace; se vuelve a levantar si se cae.")
}

// Sin la ventana del workspace abierta: el error dice qué hacer.
func TestFichaNetworkNoWindow(t *testing.T) {
	f := redFake()
	f.misef().forwardErr["window:api"] = cmdErr("forward.no_window", "la ventana de api no está abierta, o se abrió con una versión anterior de yoby: ábrela con `yoby open api` (si está abierta, ciérrala antes) y vuelve a reenviar")
	h := newHarness(t, f, 120, 36)
	h.toNetwork()
	h.keys("enter")
	h.settle()
	h.fichaShows("ábrela con `yoby open api`")
	h.mustNotShow("quedó en una pestaña")
}

// Sin terminal: el error de la terminal, y no se abre nada.
func TestFichaNetworkNoTerminal(t *testing.T) {
	f := redFake()
	f.misef().forwardErr["window:api"] = cmdErr("terminal.not_found", "no se encontró ninguna terminal para abrir ventanas (kitty o ghostty)")
	h := newHarness(t, f, 120, 36)
	h.toNetwork()
	h.keys("enter")
	h.settle()
	h.fichaShows("no se encontró ninguna terminal para abrir ventanas")
	h.mustNotShow("quedó en una pestaña")
}
