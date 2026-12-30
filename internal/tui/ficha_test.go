package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/commands"
)

// fichaFake es dayFake con lo de la ficha de api: claude con dos cuentas,
// codex sin ninguna, tres archivos en el inbox y los ajustes por defecto. api
// comparte el perfil con notas.
func fichaFake() *fake {
	f := dayFake()
	f.accounts["api"] = []commands.AgentAccounts{
		{Agent: "claude", Session: "complete", Accounts: []commands.AgentAccountEntry{{Name: "personal", Active: true}, {Name: "trabajo"}}},
		{Agent: "codex", Session: "none", Accounts: []commands.AgentAccountEntry{}},
	}
	f.sharedWith["api"] = []string{"notas"}
	f.inbox["api"] = []commands.InboxFile{
		{Name: "captura.png", Size: 2048, ModTime: now.Add(-time.Hour)},
		{Name: "query.sql", Size: 300, ModTime: now.Add(-48 * time.Hour)},
		{Name: "volcado.csv", Size: 10, ModTime: now.Add(-240 * time.Hour)},
	}
	for _, ws := range []string{"web", "notas", "docs", "infra"} {
		f.accounts[ws] = []commands.AgentAccounts{{Agent: "claude", Session: "none", Accounts: []commands.AgentAccountEntry{}}}
	}
	return f
}

// Entrar y volver: → abre cuentas, → pasa a experiencia, después a puertos y a
// inbox, esc vuelve con api.
func TestFichaEnterAndBack(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := fichaFake()
			h := newHarness(t, f, size[0], size[1])
			h.keys("right")
			if h.m.mode != modeFicha || h.m.ficha == nil || h.m.ficha.ws != "api" || h.m.ficha.tab != tabAccounts {
				t.Fatalf("→ no abrió las cuentas de api: modo %v, ficha %+v", h.m.mode, h.m.ficha)
			}
			// A 80 columnas, las cinco pestañas entran con el nombre corto
			// de experiencia.
			exp := "experiencia"
			if size[0] < 120 {
				exp = "exp"
			}
			h.mustShow("ficha", "cuentas", exp, "puertos", "inbox", "ajustes", "identidad trabajo", "personal", "trabajo", "codex")
			// El último uso va junto a la identidad, si entra; si no, nada
			// de él, ni cortado.
			row := strings.Split(h.screen(), "\n")[h.lineOf("identidad trabajo")]
			_, after, _ := strings.Cut(row, "identidad trabajo")
			if size[0] >= 120 {
				if !strings.HasPrefix(after, " · usado hace 1 h") {
					t.Fatalf("a %d columnas, la cabecera dice %q", size[0], row)
				}
			} else if strings.Contains(after, "·") {
				t.Fatalf("a %d columnas, el último uso no entra y está: %q", size[0], row)
			}
			if bottom := lastLine(h.screen()); !strings.HasPrefix(bottom, " FICHA ") {
				t.Fatalf("barra de abajo = %q", bottom)
			}
			h.keys("right")
			if h.m.ficha.tab != tabExperience {
				t.Fatalf("→ no pasó a experiencia: %v", h.m.ficha.tab)
			}
			h.mustShow("Hay una experiencia nueva")
			h.keys("right")
			if h.m.ficha.tab != tabNetwork {
				t.Fatalf("→ no pasó a puertos: %v", h.m.ficha.tab)
			}
			h.mustShow("No escucha ningún puerto TCP")
			h.keys("right")
			h.mustShow("captura.png", "query.sql", "volcado.csv")
			h.keys("l")
			if h.m.ficha.tab != tabSettings {
				t.Fatalf("l no pasó a ajustes: %v", h.m.ficha.tab)
			}
			h.mustShow("abrir rutas en", "panel flotante", "por defecto")
			// En la última, → no hace nada; ← y h vuelven.
			h.keys("right", "left", "h", "h", "h")
			if h.m.ficha.tab != tabAccounts {
				t.Fatalf("← h: pestaña %v", h.m.ficha.tab)
			}
			// ← en la primera vuelve a la lista con el mismo elegido.
			h.keys("left")
			if h.m.mode != modeList || h.m.ficha != nil || h.m.selected != "api" {
				t.Fatalf("← en la primera: modo %v, elegido %q", h.m.mode, h.m.selected)
			}
			h.keys("l", "right", "esc")
			if h.m.mode != modeList || h.m.ficha != nil || h.m.selected != "api" {
				t.Fatalf("esc: modo %v, elegido %q", h.m.mode, h.m.selected)
			}
			h.mustShow("vista previa")
			// Cada visita a una pestaña consultó, sin preguntas.
			if got := f.list(&f.reads); len(got) < 6 || len(f.list(&f.readsNoMark)) != 0 {
				t.Fatalf("consultas = %v, sin marca %v", got, f.list(&f.readsNoMark))
			}
		})
	}
}

// La barra de la lista ofrece → y c; `c` abre la ficha en cuentas.
func TestFichaFromList(t *testing.T) {
	h := newHarness(t, fichaFake(), 80, 24)
	bottom := lastLine(h.screen())
	if !strings.HasPrefix(bottom, " DÍA ⏎ abrir ventana → ficha ") {
		t.Fatalf("barra de abajo = %q", bottom)
	}
	h = newHarness(t, fichaFake(), 120, 36)
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "c cuentas") {
		t.Fatalf("barra de abajo a 120 = %q", bottom)
	}
	h.keys("c")
	if h.m.mode != modeFicha || h.m.ficha.tab != tabAccounts {
		t.Fatalf("c: modo %v", h.m.mode)
	}
	// Desde el menú: cuentas, experiencia, inbox y ajustes del elegido.
	h.keys("esc", "space")
	h.mustShow("c cuentas de api", "experiencia de api", "inbox de api", "ajustes de api")
	h.typeText("inbox")
	h.keys("enter")
	if h.m.mode != modeFicha || h.m.ficha.tab != tabInbox {
		t.Fatalf("menú → inbox: modo %v, ficha %+v", h.m.mode, h.m.ficha)
	}
	h.mustShow("captura.png")
}

// La lista cambia detrás: la ficha sigue siendo de api, y lo que se hace
// recae sobre api.
func TestFichaListChangesBehind(t *testing.T) {
	f := fichaFake()
	f.gate("q:laptop")
	h := newHarness(t, f, 120, 36)
	if h.m.chosen {
		t.Fatal("con la primera ronda en curso, lo elegido todavía sigue al primero")
	}
	h.keys("right")
	if !h.m.chosen {
		t.Fatal("entrar en la ficha no fijó lo elegido")
	}
	f.release("q:laptop")
	h.settle()
	// web se abrió en otro lado: pasa primero.
	f.mu.Lock()
	f.lastOpenedNow("web")
	f.mu.Unlock()
	h.send(tickMsg{})
	if rows := h.rowIDs(); rows[0] != "web" {
		t.Fatalf("orden = %v", rows)
	}
	if h.m.ficha == nil || h.m.ficha.ws != "api" || h.m.selected != "api" {
		t.Fatalf("la ficha cambió: %+v, elegido %q", h.m.ficha, h.m.selected)
	}
	h.choose2("trabajo")
	h.keys("enter")
	if got := f.list(&f.used); !slices.Equal(got, []string{"api claude trabajo"}) {
		t.Fatalf("cambios = %v", got)
	}
}

// choose2 elige en la ficha, con las flechas, la fila de la cuenta, el
// agente, el archivo o el ajuste text.
func (h *harness) choose2(text string) {
	h.t.Helper()
	rows := h.m.tabRows()
	to := slices.IndexFunc(rows, func(r frow) bool {
		return r.account != nil && r.account.Name == text || r.kind == "agent" && r.agent.Agent == text ||
			r.file != nil && r.file.Name == text || r.kind == text
	})
	if to < 0 {
		h.t.Fatalf("la ficha no tiene la fila %q:\n%s", text, h.screen())
	}
	for from := h.m.ficha.row; from < to; from++ {
		h.keys("down")
	}
	for from := h.m.ficha.row; from > to; from-- {
		h.keys("up")
	}
	if h.m.ficha.row != to {
		h.t.Fatalf("fila = %d, quiero %d (%s)", h.m.ficha.row, to, text)
	}
}

// fichaText es el texto de la ficha de corrido: las filas partidas se unen.
func (h *harness) fichaText() string {
	var parts []string
	for _, l := range strings.Split(h.screen(), "\n") {
		i := strings.Index(l, "││")
		if i < 0 {
			continue
		}
		rest := l[i+len("││"):]
		if j := strings.LastIndex(rest, "│"); j >= 0 {
			rest = rest[:j]
		}
		parts = append(parts, strings.TrimPrefix(strings.TrimSpace(rest), "▌"))
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// fichaShows exige cada texto en la ficha, aunque esté partido en filas.
func (h *harness) fichaShows(subs ...string) {
	h.t.Helper()
	text := h.fichaText()
	for _, sub := range subs {
		if !strings.Contains(text, sub) {
			h.t.Fatalf("la ficha no muestra %q:\n%s\n%s", sub, text, h.screen())
		}
	}
}

// El workspace deja de verse: se borró, o el filtro lo dejó fuera.
func TestFichaClosesWhenGone(t *testing.T) {
	t.Run("borrado", func(t *testing.T) {
		f := fichaFake()
		h := newHarness(t, f, 120, 36)
		h.keys("right", "right")
		f.mu.Lock()
		f.items = slices.DeleteFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "api" })
		f.mu.Unlock()
		h.send(tickMsg{})
		if h.m.ficha != nil || h.m.mode != modeList {
			t.Fatalf("la ficha siguió abierta: %+v, modo %v", h.m.ficha, h.m.mode)
		}
		h.mustNotShow("api")
	})
	t.Run("filtro", func(t *testing.T) {
		h := newHarness(t, fichaFake(), 120, 36)
		h.keys("right", "f")
		// globex, sin acme.
		h.keys("down", "space", "enter")
		if h.m.ficha != nil || h.m.mode != modeList {
			t.Fatalf("la ficha siguió abierta: %+v, modo %v", h.m.ficha, h.m.mode)
		}
		h.mustNotShow("api")
	})
}

// El último del filtro: desaparece con la ayuda abierta, y al cerrarla
// vuelve la lista.
func TestFichaLastOfFilter(t *testing.T) {
	f := newFake()
	f.project("pagos", "acme")
	f.project("infra", "globex")
	f.workspace("api", "pagos", "laptop", commands.WorkspaceRunning, hoursAgo(1))
	f.workspace("infra", "infra", "laptop", commands.WorkspaceRunning, hoursAgo(2))
	f.accounts["api"] = []commands.AgentAccounts{{Agent: "claude", Session: "none", Accounts: []commands.AgentAccountEntry{}}}
	f.remembered = []string{"acme"}
	h := newHarness(t, f, 80, 24)
	h.keys("right", "?")
	f.mu.Lock()
	f.items = slices.DeleteFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == "api" })
	f.mu.Unlock()
	h.send(tickMsg{})
	if h.m.mode != modeHelp {
		t.Fatalf("la ayuda se cerró sola: modo %v", h.m.mode)
	}
	h.keys("esc")
	if h.m.mode != modeList || h.m.ficha != nil {
		t.Fatalf("al cerrar la ayuda: modo %v, ficha %+v", h.m.mode, h.m.ficha)
	}
	h.mustNotShow("api", "infra")
}

// Respuesta tardía: la consulta de otra visita no se muestra.
func TestFichaLateAnswer(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	f.gate("inbox:api")
	f.mu.Lock()
	f.inbox["api"] = []commands.InboxFile{{Name: "viejo.txt", Size: 1, ModTime: now}}
	f.mu.Unlock()
	h.keys("right", "right", "right", "right")
	h.mustShow("consultando…")
	// Mientras tanto, las teclas responden.
	h.keys("esc")
	if h.m.mode != modeList {
		t.Fatalf("esc con la consulta en curso: modo %v", h.m.mode)
	}
	f.mu.Lock()
	f.inbox["api"] = []commands.InboxFile{{Name: "nuevo.txt", Size: 1, ModTime: now}}
	f.mu.Unlock()
	h.keys("right", "right", "right", "right")
	f.release("inbox:api")
	h.settle()
	h.mustShow("nuevo.txt")
	h.mustNotShow("viejo.txt")
}

// Servidor caído: la pestaña dice por qué, ajustes sigue disponible y r
// vuelve a intentar. `c` no se ofrece para él; → abre la ficha igual.
func TestFichaServerDown(t *testing.T) {
	f := fichaFake()
	f.readErr["accounts:infra"] = cmdErr("target.unreachable", "no se pudo conectar con vps: Connection refused")
	h := newHarness(t, f, 120, 36)
	h.choose("infra")
	if bottom := lastLine(h.screen()); strings.Contains(bottom, "c cuentas") {
		t.Fatalf("la barra ofrece c: %q", bottom)
	}
	h.keys("space")
	h.mustNotShow("cuentas de infra")
	h.mustShow("inbox de infra", "ajustes de infra")
	h.keys("esc", "c")
	if h.m.mode != modeList {
		t.Fatalf("c abrió la ficha: modo %v", h.m.mode)
	}
	h.keys("right")
	h.mustShow("No se pudieron leer las cuentas", "Connection refused", "r vuelve a consultar")
	h.keys("right", "right", "right", "right")
	h.mustShow("panel flotante")
	h.keys("left", "left", "left", "left")
	f.mu.Lock()
	delete(f.readErr, "accounts:infra")
	f.mu.Unlock()
	h.keys("r")
	h.mustNotShow("No se pudieron leer")
	h.mustShow("sin cuentas guardadas")
}

// La conexión pregunta: t repite solo la consulta, con la terminal cedida.
func TestFichaTerminalRetry(t *testing.T) {
	f := fichaFake()
	f.readErr["accounts:api"] = cmdErr("target.ssh_failed", "Host key verification failed.")
	h := newHarness(t, f, 120, 36)
	h.keys("right")
	h.mustShow("t conecta en la terminal")
	if bottom := lastLine(h.screen()); !strings.Contains(bottom, "t terminal") {
		t.Fatalf("barra de abajo = %q", bottom)
	}
	h.keys("t")
	if h.execs != 1 || len(f.list(&f.used)) != 0 {
		t.Fatalf("t: terminal cedida %d veces, cambios %v", h.execs, f.list(&f.used))
	}
	// La lectura nueva quedó en curso, en la terminal.
	if st := h.m.ficha.cur(); !st.loading {
		t.Fatalf("t no relanzó la lectura: %+v", st)
	}
	// Sin el fallo de SSH, t no hace nada.
	f.mu.Lock()
	f.readErr["accounts:api"] = cmdErr("target.unreachable", "Connection refused")
	f.mu.Unlock()
	h.keys("r", "t")
	if h.execs != 1 {
		t.Fatalf("t sin fallo de SSH cedió la terminal")
	}
}

// Filtrar desde la ficha vuelve a la ficha, en la misma pestaña.
func TestFichaFilter(t *testing.T) {
	h := newHarness(t, fichaFake(), 120, 36)
	h.keys("right", "right", "right", "right", "f")
	if h.m.mode != modeFilter {
		t.Fatalf("f: modo %v", h.m.mode)
	}
	// acme y globex.
	h.keys("space", "down", "space", "enter")
	if h.m.mode != modeFicha || h.m.ficha == nil || h.m.ficha.ws != "api" || h.m.ficha.tab != tabInbox {
		t.Fatalf("después de filtrar: modo %v, ficha %+v", h.m.mode, h.m.ficha)
	}
	// Y espacio, esc.
	h.keys("space", "esc")
	if h.m.mode != modeFicha {
		t.Fatalf("menú y esc: modo %v", h.m.mode)
	}
}

// Un aviso largo a 80×24: avpág muestra el resto y la última fila se puede
// elegir.
func TestFichaLongNoticeAt80x24(t *testing.T) {
	f := fichaFake()
	f.accounts["api"][1].Accounts = []commands.AgentAccountEntry{{Name: "uno", Active: true}, {Name: "dos"}, {Name: "tres"}}
	f.accounts["api"][1].Session = "complete"
	h := newHarness(t, f, 80, 24)
	h.keys("right")
	h.choose2("dos")
	h.keys("enter")
	h.mustShow("codex usa la cuenta dos")
	h.mustShow("avpág")
	// La última fila se alcanza con las flechas y queda a la vista.
	h.choose2("tres")
	h.mustShow("tres")
	h.keys("pgup", "pgup", "pgup")
	h.mustShow("codex usa la cuenta dos")
	h.keys("pgdown", "pgdown", "pgdown", "pgdown")
	h.mustShow("tres")
}
