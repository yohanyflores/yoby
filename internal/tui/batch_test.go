package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
)

// windowShows exige cada texto en la ventana de lo de a varios, aunque esté
// partido en filas.
func (h *harness) windowShows(subs ...string) {
	h.t.Helper()
	top, _, _ := h.m.batchWindow(h.m.width, h.m.height)
	var parts []string
	for _, l := range strings.Split(ansi.Strip(top), "\n") {
		parts = append(parts, strings.Trim(l, "│╭╰─╮╯ "))
	}
	text := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	for _, sub := range subs {
		if !strings.Contains(text, sub) {
			h.t.Fatalf("la ventana no muestra %q:\n%s", sub, text)
		}
	}
}

// Al final del día: apaga los encendidos de a uno, sin tocar lo apagado, y
// dice que no puede tocar los del servidor que no respondió.
func TestStopAllEndOfDay(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := dayFake()
			h := newHarness(t, f, size[0], size[1])
			h.keys("space", "X", "enter")
			h.mustShow("¿Apagar los 2 encendidos?", "api, web", "Se cierran sus sesiones", "No puede tocar los de vps")
			if len(f.list(&f.stopped)) != 0 {
				t.Fatal("apagó antes de confirmar")
			}
			h.keys("enter")
			if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "web"}) {
				t.Fatalf("apagados = %v", got)
			}
			h.mustShow("✓ api apagado", "✓ web apagado", "⏎ cierra.")
			h.mustNotShow("reintenta")
			h.keys("enter")
			if h.m.batch != nil || h.m.mode != modeList {
				t.Fatalf("⏎ no cerró: %+v, modo %v", h.m.batch, h.m.mode)
			}
			if st := h.m.entries["docs"].state; st != commands.WorkspaceNotCreated {
				t.Fatalf("docs = %q", st)
			}
		})
	}
}

// Cancelar no apaga ninguno.
func TestStopAllCancel(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 80, 24)
	h.keys("space", "X", "enter", "esc")
	if len(f.list(&f.stopped)) != 0 || h.m.batch != nil || h.m.mode != modeList {
		t.Fatalf("esc: apagados %v, %+v, modo %v", f.list(&f.stopped), h.m.batch, h.m.mode)
	}
	// Ni un clic en la barra confirma.
	h.keys("space", "X", "enter")
	h.clickOn("key", "esc")
	if len(f.list(&f.stopped)) != 0 || h.m.batch != nil {
		t.Fatalf("clic en esc: apagados %v", f.list(&f.stopped))
	}
}

// Confirmar pide el teclado: el ⏎ de la barra no confirma con un clic.
func TestStopAllNoClickConfirm(t *testing.T) {
	f := dayFake()
	h := newHarness(t, f, 120, 36)
	h.keys("space", "X", "enter")
	h.clickOn("key", "enter")
	if len(f.list(&f.stopped)) != 0 || h.m.mode != modeBatch {
		t.Fatalf("un clic confirmó: apagados %v, modo %v", f.list(&f.stopped), h.m.mode)
	}
}

// Uno falla: los demás siguen, el balance muestra su error y reintentar
// intenta solo ese.
func TestStopAllOneFails(t *testing.T) {
	f := dayFake()
	f.stopErr["api"] = cmdErr("workspace.busy", "api está ocupado por otro comando")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "X", "enter", "enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "web"}) {
		t.Fatalf("apagados = %v", got)
	}
	h.mustShow("✕ api api está ocupado por otro comando", "✓ web apagado", "r reintenta lo no hecho (1)")
	if !h.barHas("r", "reintentar") {
		t.Fatalf("barra = %q", lastLine(h.screen()))
	}
	f.mu.Lock()
	delete(f.stopErr, "api")
	f.mu.Unlock()
	h.keys("r")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "web", "api"}) {
		t.Fatalf("reintentar apagó %v", got)
	}
	h.mustShow("✓ api apagado")
	h.mustNotShow("web apagado")
}

// Cerrar mientras corre: los apagados siguen, y el menú ofrece ver el
// progreso; al terminar con la ventana cerrada, ver el resultado, y desde
// ahí reintentar.
func TestStopAllWindowClosed(t *testing.T) {
	f := dayFake()
	f.gate("stop:api")
	f.stopErr["web"] = cmdErr("workspace.busy", "web está ocupado")
	h := newHarness(t, f, 80, 24)
	h.keys("space", "X", "enter", "enter")
	h.mustShow("◐ api apagando…", "· web sin empezar")
	h.keys("esc")
	if h.m.mode != modeList || !h.m.batchRunning() {
		t.Fatalf("esc: modo %v, en curso %v", h.m.mode, h.m.batchRunning())
	}
	h.keys("space")
	h.mustShow("ver el progreso de apagar todos")
	h.mustNotShow("apagar todos los encendidos")
	h.keys("esc")
	f.release("stop:api")
	h.settle()
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "web"}) {
		t.Fatalf("apagados = %v", got)
	}
	if h.m.mode != modeList {
		t.Fatalf("terminar abrió la ventana: modo %v", h.m.mode)
	}
	h.keys("space")
	h.mustShow("ver el resultado de apagar todos")
	h.typeText("resultado")
	h.keys("enter")
	h.mustShow("✓ api apagado", "✕ web web está ocupado", "r reintenta")
	f.mu.Lock()
	delete(f.stopErr, "web")
	f.mu.Unlock()
	h.keys("r")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "web", "web"}) {
		t.Fatalf("reintentar apagó %v", got)
	}
	// Cerrar el resultado lo quita del menú.
	h.keys("esc", "space")
	h.mustNotShow("ver el resultado")
}

// Con un filtro, solo los de esas labels, y nada nombra lo oculto.
func TestStopAllWithFilter(t *testing.T) {
	f := dayFake()
	f.workspace("ops", "infra", "laptop", commands.WorkspaceRunning, hoursAgo(4))
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 120, 36)
	h.keys("space", "X", "enter")
	h.mustNotShow("ops")
	h.keys("enter")
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"api", "web"}) {
		t.Fatalf("apagados = %v", got)
	}
	h.mustNotShow("ops", "infra", "vps")
	if st := f.state["ops"]; st != commands.WorkspaceRunning {
		t.Fatalf("ops = %q", st)
	}
}

// El filtro cambia a mitad: los confirmados se siguen apagando, y la ventana
// no nombra lo que el filtro nuevo oculta, solo cuántos hay.
func TestStopAllFilterChangeMidway(t *testing.T) {
	f := newFake()
	f.project("pagos", "acme")
	f.project("infra", "globex")
	names := []string{"alfa", "bravo", "charlie", "delta", "eco"}
	for i, ws := range names {
		f.workspace(ws, "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(i+1))
	}
	f.workspace("ops", "infra", "vps", commands.WorkspaceStopped, hoursAgo(9))
	f.remembered = []string{"acme"}
	f.gate("stop:alfa")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "X", "enter", "enter", "esc")
	// globex, sin acme.
	h.keys("f", "space", "down", "space", "enter")
	if !slices.Equal(h.m.filter, []string{"globex"}) {
		t.Fatalf("filtro = %v", h.m.filter)
	}
	h.keys("space")
	h.typeText("progreso")
	h.keys("enter")
	h.mustShow("Y 5 más fuera del filtro.")
	h.mustNotShow(names...)
	f.release("stop:alfa")
	h.settle()
	if got := f.list(&f.stopped); !slices.Equal(got, []string{"alfa", "bravo", "charlie", "delta", "eco"}) {
		t.Fatalf("apagados = %v", got)
	}
	h.mustNotShow(names...)
	// Al terminar, solo se consulta lo que sigue a la vista.
	if got := f.list(&f.queried); slices.Contains(got[len(got)-1:], "laptop") {
		t.Fatalf("consultó laptop, oculto: %v", got)
	}
	// Y reintentar no incluye lo oculto.
	if n := len(h.m.retryItems()); n != 0 {
		t.Fatalf("reintentaría %d", n)
	}
}

// upgradeFake tiene api al día y web con una experiencia anterior, los dos
// en marcha en la máquina actual, e infra en vps.
func upgradeFake() *fake {
	f := newFake()
	f.project("pagos", "acme")
	f.project("infra", "globex")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("web", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(2))
	f.workspace("infra", "infra", "vps", commands.WorkspaceStopped, hoursAgo(3))
	f.expOf["api"], f.expOf["web"], f.expOf["infra"] = "2", "1", "2"
	return f
}

// Revisar y aplicar solo lo revisado: api al día, web se actualiza.
func TestUpgradeAllReviewAndApply(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := upgradeFake()
			h := newHarness(t, f, size[0], size[1])
			h.keys("space", "U", "enter")
			// Por servidor, en paralelo.
			if got := f.list(&f.expCalls); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"upgrade laptop api,web", "upgrade vps infra"}) {
				t.Fatalf("revisiones = %v", got)
			}
			h.windowShows("Al día: 2.", "Se actualizarían:", "web "+expShort("1")+" → "+expShort("2")+" · en marcha: se elimina su contenedor y se cierran sus sesiones", "⏎ actualiza 1")
			h.keys("enter")
			if got := f.list(&f.expCalls); got[len(got)-1] != "upgrade laptop web yes" || len(got) != 3 {
				t.Fatalf("aplicó %v", got)
			}
			h.mustShow("✓ web actualizado")
			h.mustNotShow("api actualizado", "infra actualizado")
			if st := h.m.entries["web"].state; st != commands.WorkspaceNotCreated {
				t.Fatalf("web = %q", st)
			}
		})
	}
}

// Todos al día: no ofrece aplicar.
func TestUpgradeAllUpToDate(t *testing.T) {
	f := upgradeFake()
	f.expOf["web"] = "2"
	h := newHarness(t, f, 80, 24)
	h.keys("space", "U", "enter")
	h.mustShow("Todos están al día.", "No hay nada que actualizar.")
	h.keys("enter")
	if h.m.batch != nil || slices.ContainsFunc(f.list(&f.expCalls), func(c string) bool { return strings.HasSuffix(c, " yes") }) {
		t.Fatalf("aplicó: %v", f.list(&f.expCalls))
	}
}

// Un choque en un servidor lo nombra y ese servidor no se aplica.
func TestUpgradeAllConflict(t *testing.T) {
	f := upgradeFake()
	f.expOf["infra"] = "1"
	f.expConflict["infra"] = true
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter")
	h.mustShow("En vps no se actualiza ninguno:", "infra: El perfil ya declara node")
	h.keys("enter")
	var yes []string
	for _, c := range f.list(&f.expCalls) {
		if strings.HasSuffix(c, " yes") {
			yes = append(yes, c)
		}
	}
	if !slices.Equal(yes, []string{"upgrade laptop web yes"}) {
		t.Fatalf("aplicó %v", yes)
	}
}

// Una revisión que falla en un servidor, aunque traiga filas: muestra el
// error y no toca ninguno de ese servidor.
func TestUpgradeAllReviewFails(t *testing.T) {
	f := upgradeFake()
	f.expOf["infra"] = "1"
	f.expReviewErr["vps"] = cmdErr("experience.image_incompatible", "la imagen de destino no admite los worktrees relativos de infra")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter")
	h.mustShow("En vps no se actualiza ninguno:", "no admite los worktrees relativos")
	h.mustNotShow("infra " + expShort("1"))
	h.keys("enter")
	if got := f.list(&f.expCalls); slices.Contains(got, "upgrade vps infra yes") {
		t.Fatalf("aplicó en vps: %v", got)
	}
}

// Una creación en la lista no entra en la revisión.
func TestUpgradeAllSkipsCreations(t *testing.T) {
	f := upgradeFake()
	h := newHarness(t, f, 80, 24)
	h.m.entries["api-nuevo"] = &entry{id: "api-nuevo", project: "pagos", target: "laptop", state: commands.WorkspaceUnchecked,
		pending: &pendingCreate{}, action: &action{kind: actionCreate, cancel: func() {}}}
	h.keys("space", "U", "enter")
	if got := f.list(&f.expCalls); !slices.Contains(got, "upgrade laptop api,web") {
		t.Fatalf("revisiones = %v", got)
	}
	h.m.entries["api-nuevo"].action = nil
}

// Fallo parcial en un servidor: api hecho, web con su error, y reintentar
// revisa solo web.
func TestUpgradeAllPartialFailure(t *testing.T) {
	f := upgradeFake()
	f.expOf["api"] = "1"
	f.expFail["web"] = cmdErr("workspace.remove_failed", "no se pudo eliminar el contenedor de web")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter", "enter")
	h.mustShow("✓ api actualizado", "✕ web no se pudo eliminar el contenedor de web", "r reintenta lo no hecho (1)")
	// El resumen del lote no se repite aparte.
	h.mustNotShow("Error en laptop")
	delete(f.expFail, "web")
	h.keys("r")
	if got := f.list(&f.expCalls); got[len(got)-1] != "upgrade laptop web" {
		t.Fatalf("reintentar revisó %v", got)
	}
	if h.m.batch.phase != phaseReviewed {
		t.Fatalf("fase = %v", h.m.batch.phase)
	}
}

// Servidor ocupado sin resultados: todos los suyos con ese error.
func TestUpgradeAllServerBusy(t *testing.T) {
	f := upgradeFake()
	f.expOf["api"] = "1"
	f.expBusy["laptop"] = cmdErr("workspace.busy", "otro comando usa api")
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter", "enter")
	h.mustShow("✕ api otro comando usa api", "✕ web otro comando usa api", "Error en laptop: otro comando usa api")
	for _, ws := range []string{"api", "web"} {
		if e := h.m.entries[ws]; e.action != nil || e.failure == nil {
			t.Fatalf("%s: %+v", ws, e)
		}
	}
}

// Corte después de aplicar: los dos hechos, el error del servidor, y sin
// reintento.
func TestUpgradeAllCutAfterApply(t *testing.T) {
	f := upgradeFake()
	f.expOf["api"] = "1"
	f.expCut["laptop"] = true
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter", "enter")
	h.mustShow("✓ api actualizado", "✓ web actualizado", "Error en laptop: se cortó la conexión con laptop")
	h.mustNotShow("reintenta")
}

// Un aviso que nombra un workspace oculto no se muestra entero.
func TestUpgradeAllHiddenWarning(t *testing.T) {
	f := upgradeFake()
	f.workspace("ops", "infra", "laptop", commands.WorkspaceStopped, hoursAgo(5))
	f.remembered = []string{"acme"}
	f.expWarn["laptop"] = []string{"no se pudo borrar la imagen sha256:9 que usa ops"}
	h := newHarness(t, f, 120, 36)
	h.keys("space", "U", "enter", "enter")
	h.mustShow("Aviso en laptop: el detalle nombra algo que el filtro oculta: se ve", "con `yoby experience upgrade --target laptop`")
	h.mustNotShow("ops")
}

// Esc durante la revisión no cambia nada y corta la revisión.
func TestUpgradeAllCancelReview(t *testing.T) {
	f := upgradeFake()
	f.gate("exp:laptop")
	h := newHarness(t, f, 80, 24)
	h.keys("space", "U", "enter")
	h.mustShow("Revisando la experiencia de 3 workspaces…")
	h.keys("esc")
	if h.m.batch != nil || h.m.mode != modeList {
		t.Fatalf("esc: %+v, modo %v", h.m.batch, h.m.mode)
	}
	h.settle()
	if slices.ContainsFunc(f.list(&f.expCalls), func(c string) bool { return strings.HasSuffix(c, " yes") }) {
		t.Fatalf("aplicó: %v", f.list(&f.expCalls))
	}
}
