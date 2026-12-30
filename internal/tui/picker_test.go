package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// pickerHome arma un home con carpetas y lo deja como HOME.
func pickerHome(t *testing.T, dirs ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// openDownloads abre el selector de la carpeta de descargas de api.
func openDownloads(t *testing.T, w, hgt int) (*fake, *harness) {
	t.Helper()
	f := fichaFake()
	h := newHarness(t, f, w, hgt)
	h.keys("right", "right", "right", "right", "right")
	h.choose2("downloads")
	h.keys("enter")
	if h.m.picker == nil || !h.m.picker.loaded {
		t.Fatalf("no se abrió el selector: %+v", h.m.picker)
	}
	return f, h
}

// pickRows son las filas del selector, como se leen.
func pickRows(h *harness) []string {
	var out []string
	for _, r := range h.m.picker.rows {
		if r.use {
			out = append(out, "usar")
		} else {
			out = append(out, r.name)
		}
	}
	return out
}

// pickTo mueve la fila del selector hasta la carpeta name.
func pickTo(t *testing.T, h *harness, name string) {
	t.Helper()
	i := slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return !r.use && r.name == name })
	if i < 0 {
		t.Fatalf("el selector no tiene %q: %v", name, pickRows(h))
	}
	for h.m.picker.at < i {
		h.keys("down")
	}
	for h.m.picker.at > i {
		h.keys("up")
	}
}

func lastChange(f *fake) string {
	got := f.list(&f.changed)
	if len(got) == 0 {
		return ""
	}
	return got[len(got)-1]
}

// Navegar: entrar, subir con la fila en la carpeta de la que se vino, y
// elegir con «usar esta carpeta».
func TestPickerNavigate(t *testing.T) {
	pickerHome(t, "Descargas/trabajo", "Descargas/.oculta", "otra")
	f, h := openDownloads(t, 120, 36)
	// La carpeta del ajuste no existe: empieza en la más cercana, el home.
	if got := pickRows(h); !slices.Equal(got, []string{"usar", "Descargas", "otra"}) {
		t.Fatalf("filas = %v", got)
	}
	h.mustShow("carpeta de descargas de api", "✓ usar esta carpeta", "▸ Descargas/", "▸ otra/")
	pickTo(t, h, "Descargas")
	h.keys("enter")
	if got := pickRows(h); !slices.Equal(got, []string{"usar", "trabajo"}) {
		t.Fatalf("filas en Descargas = %v", got)
	}
	h.mustShow("~/Descargas", "1 carpeta oculta: . las muestra")
	// ← sube y deja la fila en Descargas; → vuelve a entrar.
	h.keys("left")
	if r := h.m.picker.rows[h.m.picker.at]; r.name != "Descargas" || h.m.picker.dir.Short != "~" {
		t.Fatalf("← quedó en %q de %q", r.name, h.m.picker.dir.Short)
	}
	h.keys("l")
	pickTo(t, h, "trabajo")
	h.keys("right")
	if h.m.picker.dir.Short != "~/Descargas/trabajo" || h.m.picker.at != 0 {
		t.Fatalf("en %q, fila %d", h.m.picker.dir.Short, h.m.picker.at)
	}
	h.mustShow("no tiene carpetas adentro")
	// → sobre «usar» no elige: solo ⏎.
	h.keys("right")
	if h.m.picker == nil {
		t.Fatal("→ sobre «usar» cerró el selector")
	}
	h.keys("enter")
	if h.m.picker != nil {
		t.Fatal("⏎ sobre «usar» no cerró el selector")
	}
	if got := lastChange(f); got != "api open_in= downloads=~/Descargas/trabajo" {
		t.Fatalf("cambio = %q", got)
	}
	h.fichaShows("descargas ~/Descargas/trabajo del workspace")
}

// Las ocultas, el home y esc sin cambios.
func TestPickerHiddenHomeEsc(t *testing.T) {
	pickerHome(t, "Descargas/trabajo", "Descargas/.oculta")
	f, h := openDownloads(t, 120, 36)
	pickTo(t, h, "Descargas")
	h.keys("enter", "down", ".")
	if got := pickRows(h); !slices.Equal(got, []string{"usar", ".oculta", "trabajo"}) {
		t.Fatalf("con ocultas = %v", got)
	}
	// La fila sigue en la misma carpeta.
	if r := h.m.picker.rows[h.m.picker.at]; r.name != "trabajo" {
		t.Fatalf(". movió la fila a %q", r.name)
	}
	h.mustNotShow("carpeta oculta")
	h.keys(".")
	if got := pickRows(h); !slices.Equal(got, []string{"usar", "trabajo"}) {
		t.Fatalf("sin ocultas = %v", got)
	}
	h.keys("~")
	if h.m.picker.dir.Short != "~" {
		t.Fatalf("~ fue a %q", h.m.picker.dir.Short)
	}
	h.keys("esc")
	if h.m.picker != nil || len(f.list(&f.changed)) != 0 {
		t.Fatalf("esc: selector %+v, cambios %v", h.m.picker, f.list(&f.changed))
	}
	if h.m.mode != modeFicha || h.m.ficha.tab != tabSettings {
		t.Fatalf("esc no volvió a ajustes: modo %v", h.m.mode)
	}
}

// Crear una carpeta: queda elegida; una que ya existe es un error.
func TestPickerCreate(t *testing.T) {
	home := pickerHome(t, "Descargas/trabajo")
	f, h := openDownloads(t, 120, 36)
	pickTo(t, h, "Descargas")
	h.keys("enter", "a")
	h.mustShow("Nombre de la carpeta nueva, dentro de esta (vacío cancela):")
	h.typeText("trabajo")
	h.keys("enter")
	h.mustShow("ya existe trabajo en ~/Descargas")
	if h.m.picker.input == nil {
		t.Fatal("con el error se cerró la línea")
	}
	h.keys("esc")
	if h.m.picker == nil || h.m.picker.input != nil || h.m.picker.err != "" {
		t.Fatalf("esc en la línea: %+v", h.m.picker)
	}
	h.keys("a")
	h.typeText("capturas")
	h.keys("enter")
	if _, err := os.Stat(filepath.Join(home, "Descargas", "capturas")); err != nil {
		t.Fatalf("no se creó: %v", err)
	}
	if r := h.m.picker.rows[h.m.picker.at]; r.name != "capturas" || h.m.picker.input != nil {
		t.Fatalf("la nueva no quedó elegida: %q", r.name)
	}
	h.keys("right", "enter")
	if got := lastChange(f); got != "api open_in= downloads=~/Descargas/capturas" {
		t.Fatalf("cambio = %q", got)
	}
	// Un nombre con / no crea nada. La carpeta ya es del workspace: ⏎
	// ofrece elegir otra, la primera opción.
	h.keys("enter", "enter", "a")
	h.typeText("x/y")
	h.keys("enter")
	h.mustShow("no puede tener «/»")
	if _, err := os.Stat(filepath.Join(home, "Descargas", "capturas", "x")); err == nil {
		t.Fatal("creó x")
	}
}

// Una carpeta sin permiso: lo dice y sigue en la de antes. Una respuesta
// vieja no se muestra.
func TestPickerErrorAndLate(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lee todo")
	}
	home := pickerHome(t, "abierta")
	closed := filepath.Join(home, "cerrada")
	if err := os.Mkdir(closed, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	_, h := openDownloads(t, 120, 36)
	pickTo(t, h, "cerrada")
	h.keys("enter")
	h.mustShow("no se pudo leer ~/cerrada: sin permiso")
	if h.m.picker.dir.Short != "~" || !slices.Equal(pickRows(h), []string{"usar", "abierta", "cerrada"}) {
		t.Fatalf("no siguió en el home: %q %v", h.m.picker.dir.Short, pickRows(h))
	}
	// Entrar en otra borra el error.
	pickTo(t, h, "abierta")
	h.keys("enter")
	h.mustNotShow("sin permiso")
	old := h.m.picker.seq - 1
	stale := h.m.picker.dir
	stale.Path, stale.Short, stale.Display = filepath.Join(home, "vieja"), "~/vieja", "~/vieja"
	h.send(pickReadMsg{seq: old, res: stale, from: ""})
	h.send(pickReadMsg{seq: old, err: fmt.Errorf("vieja")})
	if h.m.picker.dir.Short != "~/abierta" || h.m.picker.err != "" {
		t.Fatalf("se mostró una respuesta vieja: %q %q", h.m.picker.dir.Short, h.m.picker.err)
	}
}

// Si la primera lectura falla, el selector lo dice sin «leyendo…», y
// moverse o mostrar las ocultas no lo rompe; ~ sigue en el home.
func TestPickerFirstReadFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lee todo")
	}
	home := pickerHome(t, "Descargas")
	closed := filepath.Join(home, "Downloads", "yoby", "api")
	if err := os.MkdirAll(closed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(closed, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "right")
	h.choose2("downloads")
	h.keys("enter")
	if h.m.picker == nil || h.m.picker.loaded {
		t.Fatalf("selector = %+v", h.m.picker)
	}
	h.mustShow("no se pudo leer ~/Downloads/yoby/api: sin permiso", "~ va al home")
	h.mustNotShow("leyendo…")
	// ↓ y . seguidos: la fila no queda fuera de la lista.
	h.keys("down")
	if h.m.picker.at != 0 {
		t.Fatalf("↓ sin filas dejó la fila en %d", h.m.picker.at)
	}
	h.keys(".", "pgdown", "G", "end", ".", "up", "enter", "right")
	// Escribir la ruta y cancelar, con esc o vacía, deja el error a la vista.
	for _, cancel := range [][]string{{"e", "esc"}, {"e", "enter"}} {
		h.keys(cancel...)
		h.mustShow("no se pudo leer ~/Downloads/yoby/api: sin permiso", "~ va al home")
		h.mustNotShow("leyendo…")
	}
	if h.m.picker == nil || h.m.picker.at != 0 || len(f.list(&f.changed)) != 0 {
		t.Fatalf("después de moverse: %+v, %v", h.m.picker, f.list(&f.changed))
	}
	h.keys("~")
	if !h.m.picker.loaded || h.m.picker.dir.Short != "~" || h.m.picker.err != "" {
		t.Fatalf("~ no fue al home: %+v", h.m.picker)
	}
}

// Una lectura de un selector anterior, cerrado y vuelto a abrir, no se
// muestra ni se guarda.
func TestPickerReopenLate(t *testing.T) {
	pickerHome(t, "vieja", "nueva")
	f, h := openDownloads(t, 120, 36)
	pickTo(t, h, "vieja")
	h.keys("enter")
	stale := pickReadMsg{seq: h.m.picker.seq, res: h.m.picker.dir}
	h.keys("esc", "enter")
	pickTo(t, h, "nueva")
	h.keys("enter")
	if h.m.picker.seq == stale.seq {
		t.Fatalf("la nueva apertura repitió el número %d", stale.seq)
	}
	h.send(stale)
	h.send(pickMadeMsg{seq: stale.seq, name: "x"})
	if h.m.picker.dir.Short != "~/nueva" {
		t.Fatalf("se mostró la lectura vieja: %q", h.m.picker.dir.Short)
	}
	h.keys("enter")
	if got := lastChange(f); got != "api open_in= downloads=~/nueva" {
		t.Fatalf("cambio = %q", got)
	}
}

// Una creación que responde después de cerrar y reabrir el selector no lanza
// otra lectura ni cambia la carpeta ni la fila.
func TestPickerReopenLateCreate(t *testing.T) {
	pickerHome(t, "vieja", "nueva")
	_, h := openDownloads(t, 120, 36)
	reads := 0
	read := h.m.cmds.HostFolder
	h.m.cmds.HostFolder = func(ctx context.Context, dir string) (commands.HostFolderResult, error) {
		reads++
		return read(ctx, dir)
	}
	h.keys("a")
	h.typeText("creada")
	// La creación queda pendiente: su comando no corre todavía.
	pending := h.m.keyPicker(keyMsg("enter"))
	if pending == nil {
		t.Fatal("⏎ no lanzó la creación")
	}
	// Reabrir y solo mover la fila: si el número de la creación se contara
	// por selector, coincidiría con el de esta primera lectura.
	h.keys("esc", "esc", "enter")
	pickTo(t, h, "nueva")
	dir, at, before := h.m.picker.dir.Short, h.m.picker.at, reads
	h.send(pending())
	if h.m.picker.dir.Short != dir || h.m.picker.at != at || reads != before {
		t.Fatalf("la creación vieja cambió el selector: %q fila %d, %d lecturas más", h.m.picker.dir.Short, h.m.picker.at, reads-before)
	}
}

// Mientras llega la primera lectura dice «leyendo…»; si falla, el error y
// la ayuda, sin «leyendo…».
func TestPickerReadingThenFails(t *testing.T) {
	pickerHome(t)
	f := fichaFake()
	h := newHarness(t, f, 120, 36)
	h.keys("right", "right", "right", "right", "right")
	h.choose2("downloads")
	h.m.cmds.HostFolder = func(context.Context, string) (commands.HostFolderResult, error) {
		return commands.HostFolderResult{}, &commands.Error{Code: "host.folder_failed", Message: "no se pudo leer ~/x: sin permiso"}
	}
	pending := h.m.fichaEnter()
	h.mustShow("leyendo…")
	h.mustNotShow("~ va al home")
	h.send(pending())
	h.mustShow("no se pudo leer ~/x: sin permiso", "~ va al home")
	h.mustNotShow("leyendo…")
}

// Con el mouse: clic elige la fila, doble clic entra, la rueda mueve, y un
// clic fuera cierra sin cambiar nada.
func TestPickerMouse(t *testing.T) {
	pickerHome(t, "Descargas/trabajo", "otra")
	f, h := openDownloads(t, 120, 36)
	h.clickOn("prow", "1")
	if h.m.picker.at != 1 || h.m.picker.dir.Short != "~" {
		t.Fatalf("clic: fila %d en %q", h.m.picker.at, h.m.picker.dir.Short)
	}
	h.clickOn("prow", "1")
	if h.m.picker.dir.Short != "~/Descargas" {
		t.Fatalf("doble clic quedó en %q", h.m.picker.dir.Short)
	}
	h.send(tea.MouseWheelMsg{X: 60, Y: 10, Button: tea.MouseWheelDown})
	if h.m.picker.at != 1 {
		t.Fatalf("rueda: fila %d", h.m.picker.at)
	}
	h.click(1, 1)
	if h.m.picker != nil || len(f.list(&f.changed)) != 0 {
		t.Fatalf("clic fuera: %+v, %v", h.m.picker, f.list(&f.changed))
	}
}

// A 80×24 entra entero, con muchas carpetas, y se recorre.
func TestPickerManyAt80x24(t *testing.T) {
	var dirs []string
	for i := range 40 {
		dirs = append(dirs, fmt.Sprintf("carpeta-%02d", i))
	}
	pickerHome(t, dirs...)
	_, h := openDownloads(t, 80, 24)
	h.mustShow("✓ usar esta carpeta", "más")
	h.keys("pgdown", "pgdown", "pgdown", "pgdown", "pgdown", "pgdown")
	h.mustShow("carpeta-39/")
	if bottom := collapse(lastLine(h.screen())); !strings.Contains(bottom, "esc cancelar") || !strings.Contains(bottom, "a nueva carpeta") {
		t.Fatalf("barra = %q", bottom)
	}
	h.keys("g")
	h.mustShow("✓ usar esta carpeta")
}

// La ficha se cierra: su selector también.
func TestPickerClosesWithFicha(t *testing.T) {
	pickerHome(t, "Descargas")
	_, h := openDownloads(t, 120, 36)
	h.m.closeFicha()
	if h.m.picker != nil {
		t.Fatal("el selector siguió abierto sin su ficha")
	}
}

// Para un repositorio, el selector da la ruta absoluta, sin `~`, también la
// escrita a mano aunque no exista; para las descargas sigue la forma corta.
func TestPickerAbsolute(t *testing.T) {
	h := newHarness(t, dayFake(), 120, 36)
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, "Descargas"), 0o755); err != nil {
		t.Fatal(err)
	}
	var got []string
	pick := func(m *model, path string) tea.Cmd {
		got = append(got, path)
		return nil
	}
	open := func(absolute bool) {
		h.do(h.m.openPicker("prueba", "~/Descargas", pick))
		h.m.picker.absolute = absolute
		h.settle()
	}
	open(true)
	h.keys("enter")
	open(true)
	h.keys("e")
	for range 20 {
		h.keys("backspace")
	}
	h.typeText("~/Descargas/no-existe")
	h.keys("enter")
	open(false)
	h.keys("enter")
	want := []string{filepath.Join(home, "Descargas"), filepath.Join(home, "Descargas", "no-existe"), "~/Descargas"}
	if !slices.Equal(got, want) {
		t.Fatalf("elegidas = %v, quiero %v", got, want)
	}
}

// u abre el selector de archivos: también muestra los `.pub`, sube el elegido
// y lo deja elegido en el inbox; esc no sube nada. También con el inbox vacío.
func TestPickerUpload(t *testing.T) {
	home := pickerHome(t, "fotos")
	for _, name := range []string{"foto.png", "llave.pub"} {
		if err := os.WriteFile(filepath.Join(home, "fotos", name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := fichaFake()
	f.setInbox()
	h := newHarness(t, f, 200, 50)
	h.toInbox()
	h.keys("u")
	h.mustShow("subir al inbox de api")
	h.keys("esc")
	h.keys("u")
	pickTo(t, h, "fotos")
	h.keys("enter")
	h.mustShow("foto.png", "llave.pub")
	h.mustNotShow("usar esta carpeta")
	pickTo(t, h, "foto.png")
	h.keys("enter")
	if s := f.inboxf().sent; len(s) != 1 || !slices.Equal(s[0].Confirmed, []commands.ClipboardFile{{Listed: filepath.Join(home, "fotos", "foto.png"), Real: filepath.Join(home, "fotos", "foto.png")}}) || !s[0].NoDeliver {
		t.Fatalf("envío %+v", s)
	}
	h.mustShow("Subido:", "/workspace/inbox/foto.png")

	// Un contenido que ya estaba: lo dice y elige ese.
	f.setInbox(commands.InboxFile{Name: "nueva.txt", Size: 1, ModTime: now}, commands.InboxFile{Name: "foto.png", Size: 1, ModTime: now.Add(-1)})
	f.inboxf().same["llave.pub"] = "foto.png"
	h.keys("r", "up", "u")
	pickTo(t, h, "fotos")
	h.keys("enter")
	pickTo(t, h, "llave.pub")
	h.keys("enter")
	h.mustShow("Ya estaba en el inbox:", "/workspace/inbox/foto.png")
	if r, _ := h.m.selectedRow(); r.file == nil || r.file.Name != "foto.png" || len(f.inbox["api"]) != 2 {
		t.Fatalf("elegido %+v de %v", r.file, f.inbox["api"])
	}

	// Un enlace se confirma con el archivo que se leería, solo con el teclado.
	link := commands.ClipboardFile{Listed: filepath.Join(home, "fotos", "foto.png"), Real: "/home/u/.ssh/id_ed25519"}
	f.inboxf().links = map[string]string{link.Listed: link.Real}
	n := len(f.inboxf().sent)
	pick := func() {
		h.keys("u")
		pickTo(t, h, "fotos")
		h.keys("enter")
		pickTo(t, h, "foto.png")
		h.keys("enter")
		h.mustShow("Es un enlace", "/home/u/.ssh/id_ed25519", "⏎ subir")
	}
	pick()
	h.keys("esc")
	if len(f.inboxf().sent) != n {
		t.Fatalf("subió un enlace sin confirmar: %+v", f.inboxf().sent[n:])
	}
	pick()
	h.keys("enter")
	if s := f.inboxf().sent; len(s) != n+1 || !slices.Equal(s[n].Confirmed, []commands.ClipboardFile{link}) {
		t.Fatalf("envío %+v", s[n:])
	}

	// Escribir la ruta dice que es de un archivo.
	h.keys("u", "e")
	h.mustShow("Ruta del archivo, absoluta o con ~/")
}
