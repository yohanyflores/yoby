package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La lista del inbox, del más nuevo al más viejo, con un nombre con un salto
// de línea en una sola fila.
func TestFichaInboxList(t *testing.T) {
	f := fichaFake()
	f.inbox["api"] = append(f.inbox["api"], commands.InboxFile{Name: "a\nb.txt", Size: 5, ModTime: now.Add(-300 * time.Hour)})
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right")
	captura, query, volcado := h.lineOf("captura.png"), h.lineOf("query.sql"), h.lineOf("volcado.csv")
	if !(captura < query && query < volcado) {
		t.Fatalf("orden: %d %d %d\n%s", captura, query, volcado, h.screen())
	}
	h.fichaShows(`"a\nb.txt" 5 B 12 d`, "captura.png 2.0 KB 1 h", "query.sql 300 B 2 d")
	if !h.barHas("⏎", "limpiar…") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
}

// Limpiar los viejos: ⏎, la primera opción y confirmar.
func TestFichaInboxCleanOld(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "enter")
	h.mustShow("limpiar el inbox", "más de 7 días: 1 archivo (10 B)", "todos: 3 archivos")
	if h.lineOf("más de 7 días") > h.lineOf("todos:") {
		t.Fatal("los viejos no van primero")
	}
	// La opción elegida muestra sus archivos.
	if h.lineOf("volcado.csv") < h.lineOf("todos:") {
		t.Fatalf("los archivos de la opción:\n%s", h.screen())
	}
	h.keys("enter")
	h.mustShow("borrar del inbox", "¿Borrar de inbox/ de api 1 archivo (10 B)?", "volcado.csv")
	if len(f.list(&f.cleaned)) != 0 {
		t.Fatal("borró sin confirmar")
	}
	h.keys("enter")
	if got := f.list(&f.cleaned); !slices.Equal(got, []string{"api: volcado.csv"}) {
		t.Fatalf("borrados = %v", got)
	}
	h.fichaShows("Se borró 1 archivo.", "captura.png", "query.sql")
	h.mustNotShow("volcado.csv")
}

// Cancelar: esc no borra nada, ni al elegir ni al confirmar.
func TestFichaInboxCancel(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "enter", "down", "enter", "esc")
	h.keys("enter", "esc")
	if got := f.list(&f.cleaned); len(got) != 0 || h.m.ficha.dlg != nil {
		t.Fatalf("borrados = %v, ventana %+v", got, h.m.ficha.dlg)
	}
	// Sin viejos, la opción no se ofrece; con el inbox vacío, ⏎ no hace nada.
	f.mu.Lock()
	f.inbox["api"] = f.inbox["api"][:2]
	f.mu.Unlock()
	h.keys("r", "enter")
	h.mustNotShow("más de 7 días")
	h.mustShow("todos: 2 archivos")
	h.keys("esc")
	f.mu.Lock()
	f.inbox["api"] = nil
	f.mu.Unlock()
	h.keys("r", "enter")
	h.mustShow("inbox/ está vacía.")
	if h.m.ficha.dlg != nil || h.barHas("⏎", "limpiar…") {
		t.Fatalf("⏎ con el inbox vacío: ventana %+v, barra %q", h.m.ficha.dlg, lastLine(h.screen()))
	}
}

// Llegó otro archivo: se borran los que se vieron, y el nuevo queda.
func TestFichaInboxArrived(t *testing.T) {
	f := fichaFake()
	f.inbox["api"] = f.inbox["api"][:2]
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "enter")
	h.mustShow("todos: 2 archivos")
	h.keys("enter")
	f.mu.Lock()
	f.inbox["api"] = append(f.inbox["api"], commands.InboxFile{Name: "tercero.txt", Size: 1, ModTime: now})
	f.mu.Unlock()
	h.keys("enter")
	if got := f.list(&f.cleaned); !slices.Equal(got, []string{"api: captura.png query.sql"}) {
		t.Fatalf("borrados = %v", got)
	}
	h.fichaShows("Se borraron 2 archivos.", "tercero.txt")
}

// El balance nombra los omitidos y los fallidos con su motivo, también con
// inbox.clean_failed.
func TestFichaInboxBalance(t *testing.T) {
	f := fichaFake()
	f.inbox["api"] = []commands.InboxFile{
		{Name: "a.txt", Size: 1, ModTime: now},
		{Name: "fallido.txt", Size: 1, ModTime: now},
		{Name: "datos.csv", Size: 1, ModTime: now},
	}
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "enter", "enter")
	// Reemplazado antes de confirmar.
	f.mu.Lock()
	f.inbox["api"][2].ModTime = now.Add(time.Minute)
	f.mu.Unlock()
	h.keys("enter")
	h.fichaShows("Se borró 1 archivo.", "Omitido datos.csv: ya no es el mismo archivo.", "No se pudo borrar fallido.txt: permission denied.")
}

// A 80×24 la lista de la confirmación tiene un alto máximo y se recorre.
func TestFichaInboxManyAt80x24(t *testing.T) {
	f := fichaFake()
	f.inbox["api"] = nil
	for i := range 30 {
		f.inbox["api"] = append(f.inbox["api"], commands.InboxFile{Name: fmt.Sprintf("archivo-%02d.txt", i), Size: 1, ModTime: now.Add(-time.Duration(i) * time.Minute)})
	}
	h := newHarness(t, f, 80, 24)
	h.keys("right", "right", "right", "right", "enter")
	h.mustShow("todos: 30 archivos", "avpág")
	h.keys("enter")
	h.mustShow("¿Borrar de inbox/ de api 30 archivos", "archivo-00.txt", "avpág", "⏎ borrar")
	h.mustNotShow("archivo-29.txt")
	for range 6 {
		h.keys("pgdown")
	}
	h.mustShow("archivo-29.txt", "repág")
	h.keys("enter")
	if got := f.list(&f.cleaned); len(got) != 1 || strings.Count(got[0], "archivo-") != 30 {
		t.Fatalf("borrados = %v", got)
	}
}
