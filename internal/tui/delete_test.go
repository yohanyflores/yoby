package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/commands"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// atRisk es una revisión con trabajo sin subir en api-repo.
func atRisk() commands.WorkspaceDeleteResult {
	return commands.WorkspaceDeleteResult{WorkReview: workspace.WorkReview{
		Checkouts: []workspace.CheckoutWork{{Repository: "api-repo", Path: "repositories/api-repo", Changes: 2, Unpushed: []workspace.UnpushedWork{{Branch: "login", Commits: 3}}}},
	}}
}

// Sin riesgo: la ventana dice que revisa, esc la cancela; después muestra la
// revisión con «cancelar» elegida, y solo «borrar» y ⏎ borra; la fila dice
// que se borra, sale de la lista, queda elegido otro y una consulta anterior
// no la devuelve.
func TestDeleteNoRisk(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := dayFake()
			f.review["api"] = commands.WorkspaceDeleteResult{WorkReview: workspace.WorkReview{
				Checkouts: []workspace.CheckoutWork{{Repository: "api-repo", Path: "repositories/api-repo", Ignored: 4}},
				Lanes:     []string{"login"},
				Inbox:     2,
				// «Base que se pierde».
			}, ServicesData: []string{"postgres"}}
			f.gate("review:api")
			h := newHarness(t, f, size[0], size[1])
			h.choose("api")
			// d solo no borra: dice cómo.
			h.keys("d")
			if h.m.mode != modeList {
				t.Fatal("d abrió el borrado")
			}
			h.mustShow("espacio d enter")
			h.menuDo("borrar")
			if h.m.mode != modeDelete {
				t.Fatalf("modo = %v", h.m.mode)
			}
			h.mustShow("borrar api", "Revisando qué se borraría")
			if got := lastLine(h.screen()); !strings.HasPrefix(got, " BORRAR ") {
				t.Fatalf("barra = %q", got)
			}
			h.keys("esc")
			if h.m.mode != modeList || h.m.del != nil {
				t.Fatalf("esc no cerró: modo %v", h.m.mode)
			}
			f.release("review:api")
			h.settle()

			h.menuDo("borrar")
			h.mustShow("Contenedor: en marcha", "Repositorios: api-repo", "Lanes: login", "api-repo: 4", "inbox/ (2)", "Datos de sus servicios: postgres", "No hay trabajo en riesgo.", "cancelar", "borrar")
			if h.m.del.yes {
				t.Fatal("empieza con borrar elegida")
			}
			if got := lastLine(h.screen()); strings.Contains(got, "revisión") {
				t.Fatalf("la barra ofrece recorrer lo que entra: %q", got)
			}
			// Un ⏎ distraído cancela.
			h.keys("enter")
			if h.m.mode != modeList || slices.ContainsFunc(f.list(&f.deletes), func(s string) bool { return strings.HasPrefix(s, "delete:") }) {
				t.Fatalf("⏎ con cancelar borró: %v", f.list(&f.deletes))
			}
			f.gate("delete:api")
			f.gate("q:laptop")
			h.keys("r")
			h.menuDo("borrar")
			h.keys("l", "h", "right", "enter")
			if got := f.list(&f.deletes); !slices.Contains(got, "delete:api") {
				t.Fatalf("borrados = %v", got)
			}
			h.mustShow("borrándose…")
			f.release("delete:api")
			h.settle()
			if h.m.entries["api"] != nil || h.m.selected == "api" || h.m.selectedEntry() == nil {
				t.Fatalf("api sigue: elegido %q", h.m.selected)
			}
			h.mustShow("api borrado")
			// La consulta que empezó antes del borrado lo traía.
			f.release("q:laptop")
			h.settle()
			if h.m.entries["api"] != nil {
				t.Fatal("una consulta anterior devolvió api")
			}
		})
	}
}

// Con riesgo: el aviso de que el nombre descarta todo, el trabajo en riesgo,
// y solo el nombre exacto y ⏎ borran, con Discard.
func TestDeleteAtRisk(t *testing.T) {
	f := dayFake()
	f.review["api"] = atRisk()
	h := newHarness(t, f, 120, 36)
	h.choose("api")
	h.menuDo("borrar")
	h.mustShow("Trabajo que se perdería:", "2 archivos sin commitear", "3 commits de login sin subir", "descarta todo", "escribe su nombre (api)")
	h.keys("enter")
	h.typeText("ap")
	h.keys("enter")
	h.mustShow("No coincide")
	if slices.ContainsFunc(f.list(&f.deletes), func(s string) bool { return strings.HasPrefix(s, "delete:") }) {
		t.Fatal("se borró sin el nombre")
	}
	h.typeText("i")
	h.keys("enter")
	if got := f.list(&f.deletes); !slices.Contains(got, "delete:api discard") {
		t.Fatalf("borrados = %v", got)
	}
	if h.m.entries["api"] != nil {
		t.Fatal("api sigue en la lista")
	}
}

// Trabajo que aparece después de revisar (sin riesgo al revisar, con riesgo
// al borrar) y después de apagar: no se borra, el error queda en la vista
// previa con el estado del contenedor y la fila sigue.
func TestDeleteWorkAppears(t *testing.T) {
	for _, when := range []string{"antes de apagar", "después de apagar"} {
		t.Run(when, func(t *testing.T) {
			f := dayFake()
			if when == "antes de apagar" {
				f.reviewLater["api"] = atRisk()
			} else {
				f.afterStop["api"] = atRisk()
			}
			h := newHarness(t, f, 120, 36)
			h.choose("api")
			h.menuDo("borrar")
			h.mustShow("No hay trabajo en riesgo.")
			h.keys("right", "enter")
			e := h.m.entries["api"]
			if e == nil || e.failure == nil {
				t.Fatalf("api = %+v", e)
			}
			h.mustShow("No se borró api", "apareció trabajo", "commits de login sin subir", "contenedor quedó")
			want, state := "en marcha", commands.WorkspaceRunning
			if when == "después de apagar" {
				want, state = "apagado", commands.WorkspaceStopped
			}
			if !strings.Contains(e.failure.message, "quedó "+want) || e.state != state {
				t.Fatalf("estado = %s, quiero %s", e.state, state)
			}
		})
	}
}

// Otros errores: workspace.busy y un fallo de la revisión, sin borrar.
func TestDeleteErrors(t *testing.T) {
	f := dayFake()
	f.deleteErr["api"] = cmdErr("workspace.busy", "el workspace api está ocupado por otro comando")
	h := newHarness(t, f, 120, 36)
	h.choose("api")
	h.menuDo("borrar")
	h.mustShow("No se pudo revisar api", "ocupado", "No se borró nada.")
	h.keys("enter")
	if h.m.mode != modeList || h.m.entries["api"] == nil {
		t.Fatalf("modo %v", h.m.mode)
	}

	f = dayFake()
	h = newHarness(t, f, 120, 36)
	h.choose("api")
	h.menuDo("borrar")
	f.deleteErr["api"] = cmdErr("workspace.busy", "el workspace api está ocupado por otro comando")
	h.keys("right", "enter")
	if e := h.m.entries["api"]; e == nil || e.failure == nil || e.failure.kind != actionDelete {
		t.Fatalf("api = %+v", e)
	}
	h.mustShow("No se pudo borrar", "ocupado")
}

// Sin borrar con una acción en curso; y si el workspace deja de verse, la
// ventana se cierra sin nombrarlo.
func TestDeleteGuards(t *testing.T) {
	f := dayFake()
	f.gate("stop:api")
	h := newHarness(t, f, 120, 36)
	h.choose("api")
	h.keys("space", "x", "enter", "enter")
	if slices.Contains(actionIDs(h.m), "act:delete") {
		t.Fatal("se ofrece borrar mientras se apaga")
	}
	f.release("stop:api")
	h.settle()

	f = dayFake()
	f.gate("review:api")
	h = newHarness(t, f, 120, 36)
	h.choose("api")
	h.menuDo("borrar")
	// Otro comando lo borró: la consulta periódica ya no lo trae.
	f.mu.Lock()
	f.items = slices.DeleteFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "api" })
	f.mu.Unlock()
	h.do(h.m.do("act:refresh"))
	h.settle()
	if h.m.mode == modeDelete || h.m.del != nil {
		t.Fatal("la ventana sigue sin api")
	}
	h.mustNotShow("borrar api")
	f.release("review:api")
	h.settle()
}

// A 80×24 la revisión larga se recorre y lo de confirmar queda a la vista.
func TestDeleteScrolls(t *testing.T) {
	f := dayFake()
	r := atRisk()
	for i := range 12 {
		r.Checkouts = append(r.Checkouts, workspace.CheckoutWork{Repository: fmt.Sprintf("repo-%02d", i), Path: fmt.Sprintf("repositories/repo-%02d", i), Stashes: 1})
	}
	f.review["api"] = r
	h := newHarness(t, f, 80, 24)
	h.choose("api")
	h.menuDo("borrar")
	h.mustShow("más", "escribe su nombre")
	h.mustNotShow("repo-11: 1 stash")
	if got := lastLine(h.screen()); !strings.Contains(got, "↑↓ revisión") {
		t.Fatalf("barra = %q", got)
	}
	for range 30 {
		h.keys("down")
	}
	h.mustShow("repo-11: 1 stash", "escribe su nombre")
}

// Salir con un borrado en curso: esperar; cancelar corta y espera el
// resultado; esc sigue.
func TestDeleteQuit(t *testing.T) {
	for _, key := range []string{"esc", "e", "c"} {
		f := dayFake()
		f.gate("delete:api")
		h := newHarness(t, f, 120, 36)
		h.choose("api")
		h.menuDo("borrar")
		h.keys("right", "enter")
		h.keys("q")
		h.mustShow("Hay 1 en curso")
		h.keys(key)
		switch key {
		case "esc":
			if h.quit || h.m.mode != modeList {
				t.Fatalf("esc: salir %v, modo %v", h.quit, h.m.mode)
			}
			f.release("delete:api")
			h.settle()
			continue
		case "e":
			if h.quit {
				t.Fatal("e: salió sin esperar")
			}
			f.release("delete:api")
		}
		h.until("salir", func() bool { return h.quit })
		deleted := !slices.ContainsFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "api" })
		if deleted != (key == "e") {
			t.Fatalf("%s: borrado = %v", key, deleted)
		}
	}
}

// Con riesgo, j y k se escriben en el nombre: no recorren la revisión.
func TestDeleteAtRiskNameWithJK(t *testing.T) {
	f := dayFake()
	f.workspace("jk-api", "pagos", "laptop", commands.WorkspaceStopped, hoursAgo(5))
	f.review["jk-api"] = atRisk()
	h := newHarness(t, f, 120, 36)
	h.choose("jk-api")
	h.menuDo("borrar")
	h.typeText("jk-api")
	if h.m.del.typed != "jk-api" {
		t.Fatalf("escrito = %q", h.m.del.typed)
	}
	h.keys("enter")
	if got := f.list(&f.deletes); !slices.Contains(got, "delete:jk-api discard") {
		t.Fatalf("borrados = %v", got)
	}
}

// Un error catalog.* de la revisión, con un filtro, no se muestra entero.
func TestDeleteCatalogErrorWhileFiltered(t *testing.T) {
	f := dayFake()
	f.project("secreto", "globex")
	f.remembered = []string{"acme"}
	f.deleteErr["api"] = &commands.Error{Category: commands.CategoryGeneral, Code: "catalog.uncommitted", Message: "projects/secreto/project.toml tiene cambios sin commitear"}
	h := newHarness(t, f, 120, 36)
	h.choose("api")
	h.menuDo("borrar")
	h.mustNotShow("secreto")
	h.mustShow("filtro oculta")
}
