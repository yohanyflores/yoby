package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// barHas dice si la barra de abajo ofrece la tecla key con what.
func (h *harness) barHas(key, what string) bool {
	return strings.Contains(lastLine(h.screen()), " "+key+" "+what)
}

// Cada agente tiene su fila, aunque no tenga cuentas; sobre una cuenta se ve
// dónde más cambia, y ⏎ la usa.
func TestFichaAccountsSwitch(t *testing.T) {
	f := fichaFake()
	f.accounts["api"][0].Accounts = append(f.accounts["api"][0].Accounts, commands.AgentAccountEntry{Name: "rota", Damaged: true})
	h := newHarness(t, f, 120, 36)
	h.keys("right")
	h.mustShow("● personal activa", "○ trabajo", "✕ rota dañada", "codex sin sesión", "sin cuentas guardadas")
	// La fila de codex se elige aunque no tenga cuentas: + agrega.
	h.choose2("codex")
	if !h.barHas("+", "agregar otra") || h.barHas("⏎", "usar") {
		t.Fatalf("codex: barra %q", lastLine(h.screen()))
	}
	// Ni la activa ni la dañada se usan.
	for _, name := range []string{"personal", "rota"} {
		h.choose2(name)
		if h.barHas("⏎", "usar") {
			t.Fatalf("%s: barra %q", name, lastLine(h.screen()))
		}
		h.keys("enter")
		if got := f.list(&f.used); len(got) != 0 {
			t.Fatalf("⏎ sobre %s: %v", name, got)
		}
	}
	// Antes de cambiar: dónde más cambia.
	h.choose2("trabajo")
	h.mustShow("↳ cambia también en notas")
	if !h.barHas("⏎", "usar") {
		t.Fatalf("trabajo: barra %q", lastLine(h.screen()))
	}
	h.keys("enter")
	if got := f.list(&f.used); !slices.Equal(got, []string{"api claude trabajo"}) {
		t.Fatalf("cambios = %v", got)
	}
	h.fichaShows("claude usa la cuenta trabajo.", "También cambió en: notas.", "resume", "● trabajo activa", "○ personal")
	// Sin nadie más: solo aquí.
	f.mu.Lock()
	f.sharedWith["api"] = nil
	f.mu.Unlock()
	h.keys("r")
	h.choose2("personal")
	h.mustShow("↳ cambia solo en este workspace")
}

// Sesión sin guardar: lo dice, ofrece s y ni ⏎ ni + en ese agente.
func TestFichaAccountsUnsaved(t *testing.T) {
	f := fichaFake()
	f.accounts["api"][0].Unsaved = true
	f.accounts["api"][0].Accounts[0].Active = false
	h := newHarness(t, f, 120, 36)
	h.keys("right")
	h.mustShow("claude sesión sin guardar", "s la guarda con un nombre")
	if !h.barHas("s", "guardar") || h.barHas("+", "agregar otra") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
	h.choose2("trabajo")
	if h.barHas("⏎", "usar") || h.barHas("+", "agregar otra") {
		t.Fatalf("trabajo con la sesión sin guardar: barra %q", lastLine(h.screen()))
	}
	h.keys("enter", "+")
	if got := f.list(&f.used); len(got) != 0 || h.m.ficha.dlg != nil {
		t.Fatalf("⏎ o + con la sesión sin guardar: %v, ventana %+v", got, h.m.ficha.dlg)
	}
	// codex sí ofrece +.
	h.choose2("codex")
	if !h.barHas("+", "agregar otra") {
		t.Fatalf("codex: barra %q", lastLine(h.screen()))
	}
}

// Guardar la primera, cancelar con un nombre vacío, y no renombrar una que
// ya se guardó desde otro lado.
func TestFichaAccountsSave(t *testing.T) {
	f := fichaFake()
	f.accounts["api"] = []commands.AgentAccounts{{Agent: "claude", Session: "complete", Unsaved: true, Accounts: []commands.AgentAccountEntry{}}}
	h := newHarness(t, f, 120, 36)
	h.keys("right", "s")
	h.mustShow("guardar la sesión", "Nombre para la sesión de claude")
	h.keys("enter")
	if h.m.ficha.dlg != nil || len(f.list(&f.saved2)) != 0 {
		t.Fatalf("vacío no canceló: %+v, %v", h.m.ficha.dlg, f.list(&f.saved2))
	}
	h.keys("s")
	h.typeText("personal")
	h.keys("enter")
	if got := f.list(&f.saved2); !slices.Equal(got, []string{"api claude personal"}) {
		t.Fatalf("guardados = %v", got)
	}
	h.mustShow("● personal activa")

	// Ya se guardó desde otro lado mientras se escribía.
	f.mu.Lock()
	a := f.agentOf("api", "claude")
	a.Unsaved = true
	activate(a, "")
	f.mu.Unlock()
	h.keys("r", "s")
	f.mu.Lock()
	a.Unsaved = false
	a.Accounts = append(a.Accounts, commands.AgentAccountEntry{Name: "trabajo", Active: true})
	f.mu.Unlock()
	h.typeText("otra")
	h.keys("enter")
	h.fichaShows("ya estaba guardada como trabajo", "● trabajo activa")
	h.mustNotShow("otra activa")
}

// Agregar otra: el alcance antes de aceptar, el texto de inicio de sesión
// recién con la sesión quitada, y el manager responde mientras espera.
func TestFichaAccountsAdd(t *testing.T) {
	f := fichaFake()
	f.gate("login:api")
	h := newHarness(t, f, 120, 36)
	h.keys("right", "+")
	h.mustShow("agregar otra cuenta", "claude queda sin sesión aquí y en notas")
	h.typeText("nueva")
	h.keys("enter")
	if _, ok := h.m.waits["api"]; !ok {
		t.Fatal("no hay espera")
	}
	h.fichaShows("La cuenta personal quedó guardada y claude, sin sesión.", "También quedó sin sesión en: notas.",
		commands.AgentLoginHint("claude"), "Esperando el inicio de sesión para guardarla como nueva")
	if !h.barHas("esc", "dejar de esperar") || !h.barHas("←", "lista") {
		t.Fatalf("barra durante la espera: %q", lastLine(h.screen()))
	}
	// Mientras espera, el manager responde.
	h.keys("right", "right", "right")
	h.mustShow("captura.png")
	h.keys("left", "left", "left")
	f.release("login:api")
	h.settle()
	if len(h.m.waits) != 0 {
		t.Fatal("la espera no terminó")
	}
	h.fichaShows("La cuenta nueva de claude quedó guardada y activa.", "La anterior, personal, quedó guardada.", "● nueva activa", "○ personal")
}

// Nombre en uso: el error, sin el texto de inicio de sesión, y sin cambios.
func TestFichaAccountsAddNameInUse(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "+")
	h.typeText("personal")
	h.keys("enter")
	h.fichaShows("ya hay otra cuenta de claude guardada como personal", "● personal activa")
	if text := h.fichaText(); strings.Contains(text, "Esperando") || strings.Contains(text, commands.AgentLoginHint("claude")) {
		t.Fatalf("pidió iniciar sesión: %s", text)
	}
	if len(h.m.waits) != 0 {
		t.Fatal("quedó una espera")
	}
}

// Dejar de esperar: esc corta la espera, dice cómo volver a personal y ⏎
// sobre personal la usa sin pedir un inicio de sesión.
func TestFichaAccountsStopWaiting(t *testing.T) {
	f := fichaFake()
	f.gate("login:api")
	h := newHarness(t, f, 120, 36)
	h.keys("right", "+")
	h.typeText("nueva")
	h.keys("enter", "esc")
	h.until("la espera se cortó", func() bool { return len(h.m.waits) == 0 })
	if h.m.mode != modeFicha {
		t.Fatalf("esc durante la espera salió de la ficha: modo %v", h.m.mode)
	}
	h.fichaShows("Se dejó de esperar el inicio de sesión de claude.", "⏎ sobre personal la vuelve a activar.")
	h.choose2("personal")
	h.keys("enter")
	if got := f.list(&f.used); !slices.Equal(got, []string{"api claude nueva +", "api claude personal"}) {
		t.Fatalf("cambios = %v", got)
	}
	h.mustShow("● personal activa")
}

// Una espera por workspace: sigue al salir de la ficha, y mientras dura
// ningún agente ofrece ⏎, + ni s.
func TestFichaAccountsOneWait(t *testing.T) {
	f := fichaFake()
	f.accounts["api"][1] = commands.AgentAccounts{Agent: "codex", Session: "complete", Unsaved: true, Accounts: []commands.AgentAccountEntry{{Name: "uno"}}}
	f.gate("login:api")
	h := newHarness(t, f, 120, 36)
	h.keys("right", "+")
	h.typeText("nueva")
	h.keys("enter")
	// Salir de la ficha no la corta; al volver, cuentas la muestra.
	h.keys("left")
	if h.m.mode != modeList || len(h.m.waits) != 1 {
		t.Fatalf("← durante la espera: modo %v, esperas %d", h.m.mode, len(h.m.waits))
	}
	h.keys("right")
	h.fichaShows("Esperando el inicio de sesión para guardarla como nueva")
	// Otro agente mientras espera.
	for _, row := range []string{"codex", "uno", "personal"} {
		h.choose2(row)
		for _, k := range []string{"⏎", "+", "s"} {
			if strings.Contains(lastLine(h.screen()), " "+k+" ") {
				t.Fatalf("%s: la barra ofrece %s: %q", row, k, lastLine(h.screen()))
			}
		}
		h.keys("+", "s", "enter")
		if h.m.ficha.dlg != nil || len(f.list(&f.used)) != 1 || len(f.list(&f.saved2)) != 0 {
			t.Fatalf("%s: ventana %+v, cambios %v, guardados %v", row, h.m.ficha.dlg, f.list(&f.used), f.list(&f.saved2))
		}
	}
	h.keys("esc")
	h.until("la espera se cortó", func() bool { return len(h.m.waits) == 0 })
}

// El filtro no nombra lo demás: ni los compartidos ocultos o creados después
// de cargar, ni un error que los nombre.
func TestFichaAccountsPrivate(t *testing.T) {
	f := fichaFake()
	f.remembered = []string{"acme"}
	f.sharedWith["api"] = []string{"infra", "nuevo-ws", "notas"}
	f.gate("login:api")
	h := newHarness(t, f, 120, 36)
	h.keys("right")
	h.choose2("trabajo")
	h.fichaShows("↳ cambia también en notas y otros fuera del filtro")
	h.keys("+")
	h.mustShow("claude queda sin sesión aquí y en notas", "y otros fuera del filtro, hasta que inicies la otra")
	h.keys("esc")
	h.keys("enter")
	h.fichaShows("También cambió en: notas y otros fuera del filtro.")
	// Solo ocultos: sin nombres ni cuántos.
	f.mu.Lock()
	f.sharedWith["api"] = []string{"infra", "nuevo-ws"}
	f.mu.Unlock()
	h.keys("r")
	h.choose2("personal")
	h.fichaShows("↳ cambia también en workspaces fuera del filtro")
	h.keys("+")
	h.typeText("nueva")
	h.keys("enter")
	h.fichaShows("También quedó sin sesión en: workspaces fuera del filtro.")
	h.keys("esc")
	h.until("la espera se cortó", func() bool { return len(h.m.waits) == 0 })
	// Un error que nombra lo oculto.
	f.mu.Lock()
	f.useErr["api"] = cmdErr("agent.account_failed", "no se pudo cambiar: infra usa la cuenta")
	f.mu.Unlock()
	h.choose2("personal")
	h.keys("enter")
	h.fichaShows("agent.account_failed", "yoby agent account list --workspace api")
	h.mustNotShow("infra", "nuevo-ws", "globex")
	// Y en ninguna pestaña.
	h.keys("right")
	h.mustNotShow("infra", "nuevo-ws", "globex")
}

// Salir con una espera: pregunta, esc sigue esperando y vuelve a donde
// estaba, y cancelar corta la espera y sale; también con una apertura.
func TestFichaQuitWhileWaiting(t *testing.T) {
	f := fichaFake()
	f.gate("login:api")
	f.gate("open:web")
	h := newHarness(t, f, 120, 36)
	h.choose("web")
	h.keys("enter")
	h.choose("api")
	h.keys("right", "+")
	h.typeText("nueva")
	h.keys("enter", "q")
	if h.m.mode != modeQuit {
		t.Fatalf("q con una espera: modo %v", h.m.mode)
	}
	h.mustShow("Hay 2 en curso.")
	h.keys("esc")
	if h.m.mode != modeFicha || len(h.m.waits) != 1 || h.quit {
		t.Fatalf("esc: modo %v, esperas %d, salió %v", h.m.mode, len(h.m.waits), h.quit)
	}
	h.fichaShows("Esperando el inicio de sesión")
	h.keys("q", "c")
	h.until("salió", func() bool { return h.quit })
	if len(h.m.waits) != 0 {
		t.Fatalf("quedaron esperas: %v", h.m.waits)
	}
	if got := f.list(&f.finished); !slices.Contains(got, "open:web") {
		t.Fatalf("la apertura no terminó: %v", got)
	}
}
