package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
)

// openExperience abre la pestaña experiencia de api.
func openExperience(t *testing.T, f *fake, w, hgt int) *harness {
	t.Helper()
	h := newHarness(t, f, w, hgt)
	h.keys("right", "right")
	if h.m.ficha == nil || h.m.ficha.tab != tabExperience {
		t.Fatalf("no se abrió experiencia: %+v", h.m.ficha)
	}
	return h
}

// Al día: lo dice y no ofrece actualizar.
func TestExperienceTabUpToDate(t *testing.T) {
	f := fichaFake()
	f.expOf["api"] = "2"
	h := openExperience(t, f, 80, 24)
	h.fichaShows("Al día con la experiencia de yoby (" + expShort("2") + ").")
	h.mustNotShow("actualizar a")
	h.fichaShows("volver a la anterior")
	if got := f.list(&f.expCalls); !slices.Equal(got, []string{"upgrade laptop api"}) {
		t.Fatalf("consultas = %v", got)
	}
}

// Choque con el perfil: lo muestra y no ofrece actualizar.
func TestExperienceTabConflict(t *testing.T) {
	f := fichaFake()
	f.expConflict["api"] = true
	h := openExperience(t, f, 120, 36)
	h.fichaShows("Choca con el perfil", "El perfil ya declara node")
	h.mustNotShow("actualizar a")
}

// Sin anterior: volver lo revisa al elegirlo, dice que no hay una y nada
// cambia. Abrir la pestaña no la revisó.
func TestExperienceTabNoPrevious(t *testing.T) {
	f := fichaFake()
	h := openExperience(t, f, 80, 24)
	if slices.Contains(f.list(&f.expCalls), "rollback api") {
		t.Fatal("abrir la pestaña revisó volver")
	}
	h.choose2("rollback")
	h.keys("enter")
	h.fichaShows("api no tiene una experiencia anterior.")
	if h.m.ficha.dlg != nil || slices.Contains(f.list(&f.expCalls), "rollback api yes") {
		t.Fatalf("ventana %+v, llamadas %v", h.m.ficha.dlg, f.list(&f.expCalls))
	}
}

// Actualizar uno encendido: la confirmación dice qué cambia y que su
// contenedor se elimina; esc no cambia nada; confirmar lo deja al día y sin
// contenedor.
func TestExperienceTabUpgrade(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := fichaFake()
			h := openExperience(t, f, size[0], size[1])
			h.fichaShows("Hay una experiencia nueva: "+expShort("1")+" → "+expShort("2"), "actualizar a "+expShort("2"))
			h.choose2("upgrade")
			if !h.barHas("⏎", "actualizar…") {
				t.Fatalf("barra = %q", lastLine(h.screen()))
			}
			h.keys("enter")
			d := h.m.ficha.dlg
			if d == nil || d.purpose != "upgrade" {
				t.Fatalf("ventana = %+v", d)
			}
			h.mustShow("actualizar la experiencia")
			text := collapse(h.screen())
			for _, want := range []string{expShort("1"), "Entra tool-2", "en marcha"} {
				if !slices.ContainsFunc(d.intro, func(l string) bool { return strings.Contains(l, want) }) {
					t.Fatalf("la confirmación no dice %q: %q\n%s", want, d.intro, text)
				}
			}
			h.keys("esc")
			if h.m.ficha.dlg != nil || slices.Contains(f.list(&f.expCalls), "upgrade laptop api yes") {
				t.Fatalf("esc: %v", f.list(&f.expCalls))
			}
			h.keys("enter", "enter")
			if !slices.Contains(f.list(&f.expCalls), "upgrade laptop api yes") {
				t.Fatalf("no aplicó: %v", f.list(&f.expCalls))
			}
			h.fichaShows("api pasó de "+expShort("1")+" a "+expShort("2")+".", "Al día con la experiencia de yoby")
			if st := h.m.entries["api"].state; st != commands.WorkspaceNotCreated {
				t.Fatalf("api = %q", st)
			}
		})
	}
}

// Volver a la anterior: muestra la revisión de la vuelta antes de confirmar,
// y después api con la anterior.
func TestExperienceTabRollback(t *testing.T) {
	f := fichaFake()
	f.expOf["api"], f.expPrev["api"] = "2", "1"
	h := openExperience(t, f, 120, 36)
	h.choose2("rollback")
	h.keys("enter")
	d := h.m.ficha.dlg
	if d == nil || d.purpose != "rollback" || !strings.Contains(d.intro[0], "¿Volver la experiencia de api de "+expShort("2")+" a "+expShort("1")+"?") {
		t.Fatalf("ventana = %+v", d)
	}
	// Cerrada la ventana, la revisión queda debajo de su fila.
	h.keys("esc")
	h.fichaShows("Volvería de " + expShort("2") + " a " + expShort("1") + ".")
	if slices.Contains(f.list(&f.expCalls), "rollback api yes") {
		t.Fatal("esc volvió")
	}
	h.keys("enter")
	if d := h.m.ficha.dlg; d == nil || d.purpose != "rollback" {
		t.Fatalf("ventana = %+v", d)
	}
	h.keys("enter")
	if got := f.list(&f.expCalls); !slices.Contains(got, "rollback api yes") {
		t.Fatalf("llamadas = %v", got)
	}
	h.fichaShows("api volvió a " + expShort("1") + ".")
}

// Volver con un choque: lo muestra sin ofrecer confirmar.
func TestExperienceTabRollbackConflict(t *testing.T) {
	f := fichaFake()
	f.expOf["api"], f.expPrev["api"] = "2", "1"
	f.expConflict["api"] = true
	h := openExperience(t, f, 120, 36)
	h.choose2("rollback")
	h.keys("enter")
	if h.m.ficha.dlg != nil {
		t.Fatalf("ofreció confirmar: %+v", h.m.ficha.dlg)
	}
	h.fichaShows("La anterior choca con el perfil")
}

// Falla al aplicar: muestra el error con su causa y vuelve a consultar, sin
// decir que nada cambió.
func TestExperienceTabApplyFails(t *testing.T) {
	f := fichaFake()
	f.expFail["api"] = cmdErr("workspace.remove_failed", "no se pudo eliminar el contenedor de api: permission denied")
	h := openExperience(t, f, 120, 36)
	h.choose2("upgrade")
	h.keys("enter", "enter")
	h.fichaShows("no se pudo eliminar el contenedor de api: permission denied")
	h.mustNotShow("no cambió", "nada cambió")
	calls := f.list(&f.expCalls)
	if calls[len(calls)-1] != "upgrade laptop api" || calls[len(calls)-2] != "upgrade laptop api yes" {
		t.Fatalf("no volvió a consultar: %v", calls)
	}
	if e := h.m.entries["api"]; e.failure == nil || e.failure.kind != actionUpgrade {
		t.Fatalf("api: %+v", e.failure)
	}
}

// Aplicar sigue en la fila: cerrar la ficha no lo corta, cuenta al salir y
// la lista muestra cómo quedó.
func TestExperienceTabApplyOutlivesFicha(t *testing.T) {
	f := fichaFake()
	f.gate("expyes:laptop")
	h := openExperience(t, f, 120, 36)
	h.choose2("upgrade")
	h.keys("enter", "enter", "esc")
	if h.m.ficha != nil || !h.m.busy() {
		t.Fatalf("ficha %+v, en curso %v", h.m.ficha, h.m.busy())
	}
	h.mustShow("cambiando su experiencia…")
	// Mientras, no se abre ni se apaga.
	if m := h.m; m.canOpen(m.entries["api"]) || m.canStop(m.entries["api"]) || m.canDelete(m.entries["api"]) {
		t.Fatal("ofrece otra acción sobre api")
	}
	before := len(f.list(&f.queried))
	f.release("expyes:laptop")
	h.settle()
	if st := h.m.entries["api"].state; st != commands.WorkspaceNotCreated {
		t.Fatalf("api = %q", st)
	}
	if got := f.list(&f.queried); len(got) == before || got[len(got)-1] != "laptop" {
		t.Fatalf("no volvió a consultar laptop: %v", got)
	}
}

// La revisión no bloquea: dice que revisa, y una respuesta de otra visita no
// se muestra.
func TestExperienceTabLateAnswer(t *testing.T) {
	f := fichaFake()
	f.gate("exp:laptop")
	h := openExperience(t, f, 80, 24)
	h.fichaShows("revisando…")
	h.keys("esc")
	f.mu.Lock()
	f.expOf["api"] = "2"
	f.mu.Unlock()
	h.keys("right", "right")
	f.release("exp:laptop")
	h.settle()
	h.fichaShows("Al día con la experiencia de yoby")
	h.mustNotShow("Hay una experiencia nueva")
}

// La conexión pregunta: t repite solo la consulta, con la terminal.
func TestExperienceTabTerminal(t *testing.T) {
	f := fichaFake()
	f.expReviewErr["laptop"] = cmdErr("target.ssh_failed", "Host key verification failed.")
	h := openExperience(t, f, 120, 36)
	h.fichaShows("No se pudo revisar la experiencia: Host key verification failed.", "t conecta en la terminal")
	h.keys("t")
	if h.execs != 1 {
		t.Fatalf("t cedió la terminal %d veces", h.execs)
	}
}

// Desde el menú: «experiencia de api».
func TestExperienceFromMenu(t *testing.T) {
	h := newHarness(t, fichaFake(), 80, 24)
	h.keys("space")
	h.typeText("experiencia de")
	for i := 0; i < 5 && h.m.menuSel != "act:experience"; i++ {
		h.keys("down")
	}
	h.keys("enter")
	if h.m.ficha == nil || h.m.ficha.tab != tabExperience || h.m.ficha.ws != "api" {
		t.Fatalf("ficha = %+v", h.m.ficha)
	}
	if cliOf(tabExperience, "api") != "yoby experience upgrade api" {
		t.Fatal(cliOf(tabExperience, "api"))
	}
}
