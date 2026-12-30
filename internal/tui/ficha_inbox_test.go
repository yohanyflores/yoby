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
	if !h.barHas("⏎", "abrir") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
}

// Limpiar los viejos: en el menú, la primera opción y confirmar.
func TestFichaInboxCleanOld(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right")
	h.menuDo("limpiar")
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
	h.keys("right", "right", "right", "right")
	h.menuDo("limpiar")
	h.keys("down", "enter", "esc")
	h.menuDo("limpiar")
	h.keys("esc")
	if got := f.list(&f.cleaned); len(got) != 0 || h.m.ficha.dlg != nil {
		t.Fatalf("borrados = %v, ventana %+v", got, h.m.ficha.dlg)
	}
	// Sin viejos, la opción no se ofrece; con el inbox vacío, ni ⏎ ni limpiar.
	f.mu.Lock()
	f.inbox["api"] = f.inbox["api"][:2]
	f.mu.Unlock()
	h.keys("r")
	h.menuDo("limpiar")
	h.mustNotShow("más de 7 días")
	h.mustShow("todos: 2 archivos")
	h.keys("esc")
	f.mu.Lock()
	f.inbox["api"] = nil
	f.mu.Unlock()
	h.keys("r", "enter")
	h.mustShow("inbox/ está vacía.")
	if h.m.ficha.dlg != nil || h.barHas("⏎", "abrir") || h.menuHas("inbox:clean") || len(f.inboxf().calls) != 0 {
		t.Fatalf("⏎ con el inbox vacío: ventana %+v, barra %q", h.m.ficha.dlg, lastLine(h.screen()))
	}
}

// Llegó otro archivo: se borran los que se vieron, y el nuevo queda.
func TestFichaInboxArrived(t *testing.T) {
	f := fichaFake()
	f.inbox["api"] = f.inbox["api"][:2]
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right")
	h.menuDo("limpiar")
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
	h.keys("right", "right", "right", "right")
	h.menuDo("limpiar")
	h.keys("enter")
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
	h.keys("right", "right", "right", "right")
	h.menuDo("limpiar")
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

// inboxCalls son las acciones del inbox que corrieron.
func inboxCalls(f *fake) []string { return f.list(&f.inboxf().calls) }

// ⏎ trae el archivo elegido, lo abre y dice dónde quedó; de uno que no se
// abre lo dice sin esperar la respuesta a la notificación.
func TestFichaInboxOpen(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	h.keys("enter")
	h.mustShow("Abierto en este host: quedó en", "/home/u/Descargas/captura.png")
	if got := inboxCalls(f); !slices.Equal(got, []string{"abrir api /workspace/inbox/captura.png"}) {
		t.Fatalf("acciones = %v", got)
	}

	f.inboxf().kept = "/home/u/Descargas/volcado.csv"
	f.inboxf().buttons = make(chan struct{})
	h.keys("down", "down", "enter")
	h.mustShow("Quedó en /home/u/Descargas/volcado.csv", "No se abrió")
	h.mustNotShow("en curso…")
	// La respuesta que llega después no pisa lo que dejó otra acción.
	h.keys("y")
	h.mustShow("Ruta copiada:")
	close(f.inboxf().buttons)
	h.m.inflight.close()
	h.settle()
	h.mustShow("Ruta copiada:")
	h.mustNotShow("No se abrió")
}

// y copia la ruta del contenedor, e Y, la de este host; sin portapapeles se
// muestra y dice que no se copió. Ninguna vuelve a leer la lista.
func TestFichaInboxPaths(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	reads := strings.Count(strings.Join(f.list(&f.reads), " "), "inbox:api")
	h.keys("y")
	h.mustShow("Ruta copiada:", "/workspace/inbox/captura.png")
	h.keys("down", "Y")
	h.mustShow("Ruta copiada:", "/home/u/Descargas/query.sql")
	h.mustNotShow("Se trajo")
	f.inboxf().remote, f.inboxf().noClipboard = true, true
	h.keys("Y")
	h.mustShow("Ruta: /home/u/Descargas/query.sql", "No se copió:", "Se trajo a la carpeta")
	h.mustNotShow("Ruta copiada")
	if got := inboxCalls(f); !slices.Equal(got, []string{"ruta interna api captura.png", "ruta local api query.sql", "ruta local api query.sql"}) {
		t.Fatalf("acciones = %v", got)
	}
	if n := strings.Count(strings.Join(f.list(&f.reads), " "), "inbox:api"); n != reads {
		t.Fatalf("volvió a leer la lista: %d, antes %d", n, reads)
	}
	// Un nombre que no se puede copiar: la causa, y nada más.
	f.inboxf().failErr["copy"] = commands.NewError(commands.CategoryGeneral, "inbox.unsafe_name", "el nombre tiene caracteres de control")
	h.keys("y")
	h.mustShow("el nombre tiene caracteres de control", "captura.png")
	h.mustNotShow("conecta en la terminal")
}

// El menú ofrece lo del archivo elegido, subir y limpiar; con el inbox vacío,
// solo subir. La acción es sobre el archivo que se vio, aunque la lista
// cambie.
func TestFichaInboxMenu(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 120, 40)
	h.toInbox()
	h.keys("space")
	h.mustShow("abrir en este host: captura.png", "y copiar su ruta en el contenedor", "Y copiar su ruta en este host",
		"u subir un archivo…", "p subir lo del portapapeles", "limpiar el inbox…")
	h.keys("esc")
	// Otro archivo con el mismo lugar en la lista: el menú viejo no lo toca.
	id := h.m.inboxActions()[0].id
	f.setInbox(commands.InboxFile{Name: "otro.txt", Size: 1, ModTime: now})
	h.keys("r")
	h.m.doInbox(id)
	h.mustShow("Ese archivo ya no está en la lista.")
	f.setInbox()
	h.keys("r", "space")
	h.mustShow("subir un archivo…", "subir lo del portapapeles")
	h.mustNotShow("en este host", "limpiar el inbox")
	h.keys("esc", "enter", "y", "Y")
	if got := inboxCalls(f); len(got) != 0 {
		t.Fatalf("acciones con el inbox vacío: %v", got)
	}
	if !h.barHas("u", "subir") || h.barHas("⏎", "abrir") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
}

// p con una imagen la sube sin confirmar y la deja elegida, con su vista
// previa; con solo texto lo dice y no sube nada.
func TestFichaInboxPasteImage(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 260, 50)
	h.toInbox()
	h.keys("down", "p")
	h.fichaShows("En el portapapeles no hay archivos")
	if got := inboxCalls(f); len(got) != 0 {
		t.Fatalf("subió %v", got)
	}
	f.inboxf().clip = commands.HostClipboardResult{Image: true}
	h.keys("p")
	h.mustShow("Subido:", "/workspace/inbox/clipboard-20261229-100000.png")
	if r, _ := h.m.selectedRow(); r.file == nil || r.file.Name != "clipboard-20261229-100000.png" {
		t.Fatalf("elegido %+v", r.file)
	}
	if got := previewAsked(f); got[len(got)-1] != "clipboard-20261229-100000.png" {
		t.Fatalf("vistas previas = %v", got)
	}
	if s := f.inboxf().sent; len(s) != 1 || !s[0].ImageOnly || s[0].Confirmed != nil || s[0].Files != nil {
		t.Fatalf("envío %+v", s)
	}
}

// p con archivos muestra sus rutas reales y sube solo esos, y solo con el
// teclado, aunque el portapapeles cambie mientras tanto.
func TestFichaInboxPasteFiles(t *testing.T) {
	for _, size := range sizes {
		f := fichaFake()
		h := newHarness(t, f, size[0], size[1])
		h.toInbox()
		clip := []commands.ClipboardFile{{Listed: "/home/u/yoby/foto.png", Real: "/home/u/.ssh/id_ed25519"}}
		f.inboxf().clip = commands.HostClipboardResult{Files: clip}
		h.keys("p")
		h.mustShow("subir al inbox", "¿Subir al inbox de api un archivo del portapapeles?", "/home/u/.ssh/id_ed25519", "⏎ subir")
		// Ni un clic en la ventana ni en la barra confirman.
		h.clickOn("key", "enter")
		h.click(h.m.cover.x0+4, h.m.cover.y0+3)
		h.click(h.m.cover.x0+4, h.m.cover.y0+3)
		if len(inboxCalls(f)) != 0 || h.m.ficha.dlg == nil {
			t.Fatalf("%v: un clic subió %v", size, inboxCalls(f))
		}
		h.keys("esc")
		if len(inboxCalls(f)) != 0 || h.m.ficha.dlg != nil {
			t.Fatalf("%v: esc subió %v", size, inboxCalls(f))
		}
		// El portapapeles cambia con la ventana abierta.
		f.inboxf().clip = commands.HostClipboardResult{Files: []commands.ClipboardFile{{Listed: "/home/u/a.pdf", Real: "/home/u/a.pdf"}}}
		h.keys("p")
		f.inboxf().clip = commands.HostClipboardResult{Files: clip}
		h.keys("enter")
		s := f.inboxf().sent
		if len(s) != 1 || !slices.Equal(s[0].Confirmed, []commands.ClipboardFile{{Listed: "/home/u/a.pdf", Real: "/home/u/a.pdf"}}) || s[0].Files != nil {
			t.Fatalf("%v: envío %+v", size, s)
		}
		h.fichaShows("Subido:", "/workspace/inbox/a.pdf")
	}
	// Si ya no se ve el inbox, la ventana no interrumpe.
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.toInbox()
	h.keys("left")
	h.send(fichaDoneMsg{ws: "api", visit: h.m.ficha.visit, tab: tabInbox, keep: true, confirm: []commands.ClipboardFile{{Listed: "/a", Real: "/a"}}})
	if h.m.ficha.dlg != nil {
		t.Fatal("la ventana apareció sobre otra pestaña")
	}
	h.keys("right")
	h.fichaShows("No se subió nada")
}

// Una lista larga de archivos se recorre en la ventana, con las rutas
// enteras.
func TestFichaInboxPasteMany(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 80, 24)
	h.toInbox()
	var clip []commands.ClipboardFile
	for i := range 20 {
		p := fmt.Sprintf("/home/u/documentos/una-carpeta-de-nombre-bastante-largo/archivo-%02d.pdf", i)
		clip = append(clip, commands.ClipboardFile{Listed: p, Real: p})
	}
	f.inboxf().clip = commands.HostClipboardResult{Files: clip}
	h.keys("p")
	h.mustShow("20 archivos del portapapeles", "archivo-00.pdf", "avpág", "⏎ sube exactamente esto")
	h.mustNotShow("archivo-19.pdf")
	for range 10 {
		h.keys("pgdown")
	}
	h.mustShow("archivo-19.pdf", "repág")
	h.keys("enter")
	h.m.width, h.m.height = 160, 40
	h.fichaShows("Subidos: 20 archivos")
}

// Con una lista larga y la terminal chica, lo que se subió y el archivo que
// ya estaba se ven a la vez.
func TestFichaInboxReusedDeep(t *testing.T) {
	f := fichaFake()
	var files []commands.InboxFile
	for i := range 40 {
		files = append(files, commands.InboxFile{Name: fmt.Sprintf("a%02d.txt", i), Size: 1, ModTime: now.Add(-time.Duration(i) * time.Hour)})
	}
	f.setInbox(files...)
	f.inboxf().same["clipboard-20261229-100000.png"] = "a30.txt"
	f.inboxf().clip = commands.HostClipboardResult{Image: true}
	h := newHarness(t, f, 80, 24)
	h.toInbox()
	h.keys("p")
	h.fichaShows("Ya estaba en el inbox:", "a30.txt 1 B", "contenido de a30.txt")
}

// Subir a un workspace apagado u ocupado, o con el servidor sin responder: lo
// dice, y la lista y la vista previa siguen. Mientras corre, la ficha
// responde.
func TestFichaInboxUploadFails(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	f.inboxf().clip = commands.HostClipboardResult{Image: true}
	f.inboxf().failErr["send"] = commands.NewError(commands.CategoryGeneral, "workspace.not_running", "api no está en marcha")
	f.gate("send")
	h.keys("p")
	h.mustShow("en curso…")
	h.keys("down", "p")
	h.mustShow("contenido de query.sql")
	f.release("send")
	h.settle()
	h.mustShow("api no está en marcha", "captura.png", "contenido de query.sql")
	h.mustNotShow("conecta en la terminal")
	if got := inboxCalls(f); len(got) != 1 {
		t.Fatalf("acciones = %v", got)
	}
}

// Una acción que falló en la conexión ofrece `t`, que la repite con la
// terminal cedida: la misma, sobre el mismo archivo.
func TestFichaInboxRetry(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.runCeded()
	h.toInbox()
	ib := f.inboxf()
	ib.remote, ib.failNoMark = true, true
	ib.failErr["copy"] = &commands.Error{Code: "target.ssh_failed", Message: "no se pudo conectar con server"}
	h.keys("Y")
	h.mustShow("no se pudo conectar con server", "t conecta en la terminal y repite", "query.sql")
	if !h.barHas("t", "terminal") {
		t.Fatalf("barra %q", lastLine(h.screen()))
	}
	h.keys("down", "t")
	h.mustShow("Ruta copiada:", "/home/u/Descargas/captura.png")
	h.mustNotShow("conecta en la terminal")
	if got := inboxCalls(f); !slices.Equal(got, []string{"ruta local api captura.png", "ruta local api captura.png ceded"}) {
		t.Fatalf("acciones = %v", got)
	}
	// Ya no hay nada que repetir.
	h.keys("t")
	if got := inboxCalls(f); len(got) != 2 {
		t.Fatalf("t sin nada que repetir: %v", got)
	}
}

// Con la terminal cedida, un archivo que no se abre la devuelve enseguida: la
// notificación con botones espera aparte, y sigue sirviendo.
func TestFichaInboxRetryKept(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.runCeded()
	h.toInbox()
	ib := f.inboxf()
	ib.kept, ib.failNoMark = "/home/u/Descargas/captura.png", true
	ib.failErr["receive"] = &commands.Error{Code: "target.ssh_failed", Message: "no se pudo conectar con server"}
	h.keys("enter")
	h.mustShow("no se pudo conectar con server")
	ib.buttons = make(chan struct{})
	h.keys("t")
	h.mustShow("Quedó en /home/u/Descargas/captura.png", "No se abrió")
	h.mustNotShow("en curso…")
	waiting := func() int {
		h.m.inflight.mu.Lock()
		defer h.m.inflight.mu.Unlock()
		return h.m.inflight.n
	}
	if waiting() != 1 {
		t.Fatalf("la notificación no sigue esperando: %d en curso", waiting())
	}
	close(ib.buttons)
	h.m.inflight.close()
	if waiting() != 0 {
		t.Fatalf("quedaron %d en curso", waiting())
	}
}

// Limpiar que falló en la conexión: t borra lo confirmado, sin volver a
// preguntar.
func TestFichaInboxCleanRetry(t *testing.T) {
	f := fichaFake()
	h := newHarness(t, f, 200, 50)
	h.runCeded()
	h.toInbox()
	ib := f.inboxf()
	ib.failNoMark = true
	ib.failErr["clean"] = &commands.Error{Code: "target.ssh_failed", Message: "no se pudo conectar con server"}
	h.menuDo("limpiar")
	h.keys("enter", "enter")
	h.mustShow("no se pudo conectar con server", "t conecta en la terminal y repite", "volcado.csv")
	h.keys("t")
	h.mustShow("Se borró 1 archivo.")
	h.mustNotShow("volcado.csv")
	if got := inboxCalls(f); !slices.Equal(got, []string{"limpiar api 1", "limpiar api 1 ceded"}) || h.m.ficha.dlg != nil {
		t.Fatalf("acciones = %v, ventana %+v", got, h.m.ficha.dlg)
	}
}

// Un contenido que ya estaba queda elegido aunque la subida termine con otra
// pestaña a la vista.
func TestFichaInboxReusedAway(t *testing.T) {
	f := fichaFake()
	f.inboxf().same["clipboard-20261229-100000.png"] = "query.sql"
	f.inboxf().clip = commands.HostClipboardResult{Image: true}
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	f.gate("send")
	h.keys("p", "left")
	f.release("send")
	h.settle()
	h.keys("right")
	h.fichaShows("Ya estaba en el inbox:")
	if r, _ := h.m.selectedRow(); r.file == nil || r.file.Name != "query.sql" {
		t.Fatalf("elegido %+v", r.file)
	}
}

// Un error con secuencias de terminal no llega a la pantalla.
func TestFichaInboxErrorControls(t *testing.T) {
	f := fichaFake()
	f.readErr["preview:captura.png"] = commands.NewError(commands.CategoryGeneral, "inbox.failed", "no se pudo leer a\x1b[35m\u009b31m.txt")
	f.inboxf().failErr["copy"] = commands.NewError(commands.CategoryGeneral, "inbox.failed", "no se pudo copiar b\x1b]0;t\a")
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	h.keys("y")
	h.mustShow(`a\x1b[35m\x9b31m.txt`, `no se pudo copiar b\x1b]0;t\x07`)
	if s, _ := h.m.render(); strings.Contains(s, "\x1b[35m") || strings.Contains(s, "\u009b") || strings.Contains(s, "\x1b]0;") {
		t.Fatalf("la pantalla lleva la secuencia: %q", s)
	}
}
