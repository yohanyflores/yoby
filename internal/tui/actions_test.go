package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/commands"
)

func stoppedPair() *fake {
	f := newFake()
	f.project("pagos")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(1))
	f.workspace("web", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(2))
	return f
}

// Dos a la vez: los dos se abren, cada fila muestra su avance, y el manager
// sigue respondiendo.
func TestTwoOpensAtOnce(t *testing.T) {
	f := stoppedPair()
	f.progress["api"] = []string{"Levantando contenedor de api"}
	f.progress["web"] = []string{"Clonando web-repo"}
	f.gate("open:api")
	f.gate("open:web")
	h := newHarness(t, f, 80, 24)

	h.keys("enter")
	h.choose("web")
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"api", "web"}) {
		t.Fatalf("aperturas = %v", got)
	}
	// Las dos sin preguntas.
	if got := f.list(&f.openNoMark); len(got) != 0 {
		t.Fatalf("abrió sin la marca: %v", got)
	}
	h.mustShow("abriéndose…", "Clonando web-repo")
	h.choose("api")
	h.mustShow("Levantando contenedor de api")
	// Mientras tanto se busca y se mueve.
	h.keys("/")
	h.typeText("we")
	if h.m.selected != "web" {
		t.Fatalf("buscando, elegido = %q", h.m.selected)
	}
	h.keys("esc")

	f.release("open:api")
	f.release("open:web")
	h.settle()
	for _, id := range []string{"api", "web"} {
		if e := h.m.entries[id]; e.state != commands.WorkspaceRunning || e.action != nil {
			t.Errorf("%s: estado %q, acción %v", id, e.state, e.action)
		}
	}
	if !h.m.entries["web"].lastOpened.Equal(now) {
		t.Errorf("la última apertura de web no se actualizó: %v", h.m.entries["web"].lastOpened)
	}
}

// Falló al abrir: la vista previa muestra el error, y enter reintenta.
func TestOpenFailsAndRetries(t *testing.T) {
	f := stoppedPair()
	f.openErrOnce["api"] = cmdErr("clone.failed", "no se pudo clonar api-repo: repository not found")
	h := newHarness(t, f, 120, 36)
	h.keys("enter")
	h.mustShow("No se pudo abrir", "repository not found", "⏎ reintenta")
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "⏎ reintentar") {
		t.Fatalf("la barra de abajo = %q", bottom)
	}
	h.keys("enter")
	if got := f.list(&f.opened); !slices.Equal(got, []string{"api", "api"}) {
		t.Fatalf("aperturas = %v", got)
	}
	if e := h.m.entries["api"]; e.failure != nil || e.state != commands.WorkspaceRunning {
		t.Fatalf("después de reintentar: %+v", e)
	}
}

// Los avisos de la apertura quedan en la vista previa.
func TestOpenWarnings(t *testing.T) {
	f := stoppedPair()
	f.openWarn["api"] = []string{"no se pudo anotar la última apertura de api en este host"}
	h := newHarness(t, f, 120, 36)
	h.keys("enter")
	h.mustShow("avisos", "no se pudo anotar la última apertura")
}

// Llave con passphrase: el mismo comando, con la terminal cedida.
func TestPassphraseCedesTheTerminal(t *testing.T) {
	f := stoppedPair()
	f.openErrOnce["api"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
	h := newHarness(t, f, 80, 24)
	h.keys("enter")
	if h.execs != 1 {
		t.Fatalf("pedidos de la terminal = %d, quiero 1", h.execs)
	}
	e := h.m.entries["api"]
	if e.action == nil || !e.action.ceded || e.failure != nil {
		t.Fatalf("api no quedó abriéndose con la terminal cedida: %+v", e)
	}
}

// Por tecla: espacio, x y enter preguntan si apagar; esc lo cancela.
func TestStopWithConfirmation(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("space", "x")
	if it, _ := h.m.menuSelected(); it.id != "act:stop" {
		t.Fatalf("con x, elegido en el menú = %q", it.id)
	}
	h.keys("enter")
	h.mustShow("¿Apagar api?", "Se cierran sus sesiones")
	h.keys("esc")
	if got := f.list(&f.stopped); len(got) != 0 {
		t.Fatalf("esc apagó %v", got)
	}
	if h.m.entries["api"].state != commands.WorkspaceRunning {
		t.Fatal("api dejó de estar en marcha")
	}
	h.keys("space", "x", "enter", "enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("apagados = %v", got)
	}
	if h.m.entries["api"].state != commands.WorkspaceStopped {
		t.Fatalf("api = %q después de apagar", h.m.entries["api"].state)
	}
}

// Apagar cierra sus ventanas: la marca se va, salvo que algo no se pudo
// cerrar, que queda en los avisos; apagado con su ventana todavía abierta,
// se puede apagar otra vez para cerrarla (ADR-0045).
func TestStopClosesWindows(t *testing.T) {
	f := dayFake()
	f.stopWarn["api"] = []string{"ventanas de api en este host: 1 terminal(es) con ventanas de api y otras quedaron abiertas"}
	h := newHarness(t, f, 120, 36)
	h.m.entries["api"].window = true
	h.keys("space", "x", "enter", "enter")
	h.mustShow("avisos", "1 terminal(es) con")
	e := h.m.entries["api"]
	if e.state != commands.WorkspaceStopped || !e.window || !h.m.canStop(e) {
		t.Fatalf("con aviso: estado %q, ventana %v", e.state, e.window)
	}
	delete(f.stopWarn, "api")
	h.keys("space", "x", "enter", "enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "api"}) {
		t.Fatalf("apagados = %v", got)
	}
	if e := h.m.entries["api"]; e.window || len(e.warnings) != 0 || h.m.canStop(e) {
		t.Fatalf("sin aviso: ventana %v, avisos %v", e.window, e.warnings)
	}
}

// Apagar no está a un toque.
func TestStopIsOnlyInTheMenu(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("x")
	if h.m.mode != modeList || len(f.list(&f.stopped)) != 0 {
		t.Fatalf("x sola: modo %v, apagados %v", h.m.mode, f.stopped)
	}
	h.mustShow("espacio x enter")
}

// Un error al apagar queda en la vista previa.
func TestStopError(t *testing.T) {
	f := dayFake()
	f.stopErr["api"] = cmdErr("workspace.busy", "otro comando está actuando sobre api")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "x", "enter", "enter")
	h.mustShow("No se pudo apagar", "otro comando está actuando")
}

// Por nombre: espacio, web y enter eligen web, sin abrirlo.
func TestMenuByName(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("space")
	h.typeText("web")
	h.mustShow("ir a web")
	h.keys("enter")
	if h.m.selected != "web" || h.m.mode != modeList {
		t.Fatalf("elegido %q, modo %v", h.m.selected, h.m.mode)
	}
	if got := f.list(&f.opened); len(got) != 0 {
		t.Fatalf("abrió %v", got)
	}
}

// El menú nunca ofrece lo que no se puede hacer.
func TestMenuOnlyPossibleActions(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.choose("notas")
	h.keys("space")
	h.mustNotShow("apagar notas")
	h.keys("esc")
	f.gate("open:notas")
	h.keys("enter", "space")
	h.mustNotShow("abrir notas", "apagar notas")
	h.keys("esc")
	f.release("open:notas")
	h.settle()
}

// El menú cambia: lo elegido sigue elegido aunque se agreguen acciones
// arriba; si deja de poder hacerse, no queda ninguna elegida.
func TestMenuKeepsSelection(t *testing.T) {
	f := dayFake()
	f.openErr["api"] = cmdErr("target.ssh_failed", "ssh: connect to host laptop: Permission denied")
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter", "space")
	for it, _ := h.m.menuSelected(); it.id != "act:refresh"; it, _ = h.m.menuSelected() {
		h.keys("down")
	}
	f.release("open:api")
	h.settle()
	items := h.m.menu()
	if items[0].id != "act:open" || !slices.ContainsFunc(items, func(it menuItem) bool { return it.id == "act:terminal" }) {
		t.Fatalf("el menú no agregó acciones arriba: %+v", items)
	}
	if it, ok := h.m.menuSelected(); !ok || it.id != "act:refresh" {
		t.Fatalf("elegido = %+v, quiero actualizar", it)
	}

	// apagar, y api se apaga desde afuera: ninguna elegida.
	for it, _ := h.m.menuSelected(); it.id != "act:stop"; it, _ = h.m.menuSelected() {
		h.keys("up")
	}
	f.mu.Lock()
	f.state["api"] = commands.WorkspaceStopped
	f.mu.Unlock()
	h.send(tickMsg{})
	if it, ok := h.m.menuSelected(); ok {
		t.Fatalf("elegido = %+v con apagar fuera del menú", it)
	}
	h.keys("enter")
	if h.m.mode != modeMenu || len(f.list(&f.stopped)) != 0 {
		t.Fatalf("enter sin nada elegido: modo %v, apagados %v", h.m.mode, f.stopped)
	}
	if bottom := lastLine(h.screen()); strings.Contains(bottom, "⏎") {
		t.Fatalf("la barra ofrece enter sin nada elegido: %q", bottom)
	}
}

// Salir: sin nada en curso, q sale.
func TestQuit(t *testing.T) {
	h := newHarness(t, dayFake(), 80, 24)
	h.keys("q")
	if !h.quit {
		t.Fatal("q no salió")
	}
}

// Apertura en curso: q pregunta; cancelar espera a que se detenga y sale.
func TestQuitCancelsOpens(t *testing.T) {
	f := stoppedPair()
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter", "q")
	if h.quit || h.m.mode != modeQuit {
		t.Fatalf("q con una apertura en curso: salió %v, modo %v", h.quit, h.m.mode)
	}
	h.mustShow("Hay 1 en curso", "Para salir, esperar a que termine o cancelarla.", "esc vuelve sin salir.",
		"e esperar y salir", "c cancelar y salir", "esc no salir")
	h.keys("esc")
	if h.m.mode != modeList {
		t.Fatal("esc no volvió a la lista")
	}
	h.keys("q", "c")
	h.until("salir después de cancelar", func() bool { return h.quit })
	if got := f.list(&f.finished); !slices.Equal(got, []string{"open:api"}) {
		t.Fatalf("terminadas = %v", got)
	}
	if e := h.m.entries["api"]; e.failure == nil || !e.failure.cancelled {
		t.Fatalf("api no quedó cancelado: %+v", e.failure)
	}
}

// Esperar: sale cuando la apertura termina, y no antes.
func TestQuitWaitsForOpens(t *testing.T) {
	f := stoppedPair()
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter", "q", "e")
	if h.quit {
		t.Fatal("salió con la apertura en curso")
	}
	h.mustShow("Esperando 1 en curso")
	f.release("open:api")
	h.settle()
	if !h.quit {
		t.Fatal("no salió al terminar la apertura")
	}
	if h.m.entries["api"].state != commands.WorkspaceRunning {
		t.Fatal("la apertura que se esperó no terminó bien")
	}
}

// Una señal cancela todo y el manager sale cuando se deshizo.
func TestShutdownCancelsEverything(t *testing.T) {
	f := stoppedPair()
	f.gate("open:api")
	h := newHarness(t, f, 80, 24)
	h.keys("enter")
	h.m.cancel()
	h.send(shutdownMsg{})
	h.until("salir después de la señal", func() bool { return h.quit })
	if !errorsIsCanceled(h.m.entries["api"]) {
		t.Fatalf("api: %+v", h.m.entries["api"].failure)
	}
}

func errorsIsCanceled(e *entry) bool {
	return e.failure != nil && e.failure.cancelled
}

// Un Ctrl+C que se atiende justo después de devolver la terminal es del
// comando que la tenía: no cierra el manager, y su apertura cuenta como
// cancelada aunque la pregunta haya muerto antes y el error no lo diga.
func TestCtrlCJustAfterCeding(t *testing.T) {
	var c ceding
	if ok, _ := c.interrupt(); ok {
		t.Fatal("sin nada cedido, Ctrl+C no es de nadie")
	}
	act := &action{kind: actionOpen}
	canceled := false
	c.set(func() { canceled = true }, act)
	c.set(nil, nil)
	if ok, got := c.interrupt(); !ok || got != act || canceled {
		t.Fatalf("justo después de devolverla: %v, %p, canceló %v", ok, got, canceled)
	}
	c.ended = time.Now().Add(-cededGrace)
	if ok, _ := c.interrupt(); ok {
		t.Fatal("pasado el margen, Ctrl+C sigue siendo del comando")
	}

	// En el manager, en los dos órdenes.
	for _, signalFirst := range []bool{false, true} {
		f := stoppedPair()
		f.openErrOnce["api"] = cmdErr("identity.passphrase_required", "la llave pide su passphrase")
		h := newHarness(t, f, 80, 24)
		h.keys("enter")
		ceded := h.m.entries["api"].action
		if ceded == nil || !ceded.ceded {
			t.Fatal("api no cedió la terminal")
		}
		died := openedMsg{ws: "api", act: ceded, err: cmdErr("identity.add_failed", "ssh-add: exit status 1")}
		if signalFirst {
			h.send(interruptedMsg{act: ceded})
			h.send(died)
		} else {
			h.send(died)
			h.send(interruptedMsg{act: ceded})
		}
		if fl := h.m.entries["api"].failure; fl == nil || !fl.cancelled {
			t.Fatalf("señal primero %v: fallo = %+v", signalFirst, fl)
		}
		h.mustShow("Se canceló la apertura")
	}
}
