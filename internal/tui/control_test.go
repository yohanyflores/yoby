package tui

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
)

// ctlHarness es el arnés del control: como harness, sobre controlModel. Sin
// ticks solos: los tests mandan ctlTickMsg y netTickMsg.
type ctlHarness struct {
	t      *testing.T
	f      *fake
	c      *controlModel
	msgs   chan tea.Msg
	active atomic.Int32
	quit   bool
}

func newCtlHarness(t *testing.T, f *fake, w, h int) *ctlHarness {
	t.Helper()
	if os.Getenv("HOME") == realHome {
		t.Setenv("HOME", t.TempDir())
	}
	c := newControl(context.Background(), f.commands(), "api")
	c.every, c.in.previewWait = 0, 0
	hs := &ctlHarness{t: t, f: f, c: c, msgs: make(chan tea.Msg, 256)}
	c.in.send = func(msg tea.Msg) { hs.msgs <- msg }
	// Lo cedido corre de verdad, como con tea.Exec.
	c.in.execRun = func(cmd tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(cmd.Run()) }
	}
	t.Cleanup(func() { c.in.cancel() })
	hs.do(c.Init())
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	return hs
}

func (h *ctlHarness) do(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	h.active.Add(1)
	go func() { h.msgs <- doneMsg{cmd()} }()
}

func (h *ctlHarness) process(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil:
		return
	case tea.BatchMsg:
		for _, c := range msg {
			h.do(c)
		}
		return
	case tea.QuitMsg:
		h.quit = true
		return
	}
	if fmt.Sprintf("%T", msg) == "tea.execMsg" {
		return
	}
	_, cmd := h.c.Update(msg)
	h.do(cmd)
}

func (h *ctlHarness) send(msg tea.Msg) {
	h.t.Helper()
	h.process(msg)
	h.settle()
}

func (h *ctlHarness) settle() {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case msg := <-h.msgs:
			if d, ok := msg.(doneMsg); ok {
				h.active.Add(-1)
				msg = d.msg
			}
			h.process(msg)
			continue
		default:
		}
		if h.active.Load()-h.f.blocked.Load() <= 0 && len(h.msgs) == 0 {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("el control no se asentó: %d comandos en curso", h.active.Load())
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *ctlHarness) keys(keys ...string) {
	h.t.Helper()
	for _, k := range keys {
		h.send(keyMsg(k))
	}
}

func (h *ctlHarness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func (h *ctlHarness) screen() string {
	h.t.Helper()
	content, _ := h.c.render()
	lines := strings.Split(content, "\n")
	if len(lines) != h.c.in.height {
		h.t.Fatalf("la pantalla tiene %d filas, no %d:\n%s", len(lines), h.c.in.height, ansi.Strip(content))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != h.c.in.width {
			h.t.Fatalf("la fila %d mide %d, no %d: %q", i, w, h.c.in.width, ansi.Strip(l))
		}
	}
	return ansi.Strip(content)
}

func (h *ctlHarness) mustShow(subs ...string) {
	h.t.Helper()
	s := collapse(h.screen())
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			h.t.Fatalf("el control no muestra %q:\n%s", sub, s)
		}
	}
}

func (h *ctlHarness) mustNotShow(subs ...string) {
	h.t.Helper()
	s := collapse(h.screen())
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			h.t.Fatalf("el control muestra %q:\n%s", sub, s)
		}
	}
}

func (h *ctlHarness) tick() { h.t.Helper(); h.send(ctlTickMsg{}) }

// tickNet es el tick de los puertos, sea cual sea la sección a la vista.
func (h *ctlHarness) tickNet() {
	h.t.Helper()
	f := h.c.in.ficha
	h.send(netTickMsg{ws: f.ws, visit: f.visit, seq: f.state(tabNetwork).seq})
}

func (h *ctlHarness) calls() []string { return h.f.list(&h.f.ctlf().calls) }

// ctlFakeAPI es fichaFake con api y sus tareas, worktrees y repos.
func ctlFakeAPI() *fake {
	f := fichaFake()
	f.expOf["api"] = "1"
	f.misef().ports["api"] = []commands.ListenedPort{
		{Port: 8000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}},
	}
	c := f.ctlf()
	c.tasksJSON = `{"workspace":"api","tasks":[{"name":"test","description":"corre las pruebas","last":null},{"name":"lint","description":"","last":{"state":"finished","start":"` +
		now.Add(-2*time.Hour).Format(time.RFC3339) + `","code":0,"seconds":12}}]}`
	c.worktreesJSON = `{"workspace":"api","worktrees":[{"name":"fix-login","complete":true,"branch":"fix-login","repositories":[{"repository":"api"}],"session":"alive"}]}`
	c.reposJSON = `{"workspace":"api","repositories":[{"repository":"api","checkouts":[{"name":"api","branch":"main","changes":0,"unpushed":2},{"name":"fix-login/api","worktree":"fix-login","branch":"fix-login","changes":1,"unpushed":0}],"other_branches":[],"stashes":0}]}`
	return f
}

// Abrir el control: el encabezado con el nombre, el proyecto, el servidor,
// el contenedor en marcha, la experiencia y el inbox; las secciones; nada
// corre con preguntas.
func TestControlOpens(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.mustShow("api pagos en laptop · identidad", "● en marcha", "experiencia "+expShort("1"),
		"inbox: 3 (último captura.png", "1 puertos", "2 tareas", "3 worktrees", "4 repos", "5 inbox", "8000", "ctrl+c cerrar")
	if p := h.f.list(&h.f.ctlf().prompts); len(p) > 0 {
		t.Fatalf("corrió con preguntas: %v", p)
	}
	for _, s := range [][2]int{{80, 24}, {60, 16}} {
		h.send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		h.screen()
	}
	h.keys("ctrl+c")
	if !h.quit && !h.c.in.quitting {
		// ctrl+c devuelve tea.Quit: el arnés lo anota.
		t.Fatal("ctrl+c no cerró el control")
	}
}

// El encabezado sigue el contenedor: apagado, otra vez en marcha y sin
// conexión, sin reabrir el control.
func TestControlHeader(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	f.mu.Lock()
	f.state["api"] = commands.WorkspaceStopped
	f.mu.Unlock()
	h.tick()
	h.mustShow("○ apagado")
	f.mu.Lock()
	f.state["api"] = commands.WorkspaceRunning
	f.mu.Unlock()
	h.tick()
	h.mustShow("● en marcha")
	f.mu.Lock()
	f.down["laptop"] = "target.ssh_failed"
	f.mu.Unlock()
	h.tick()
	h.mustShow("sin conexión con laptop; se sigue consultando")
}

// Los puertos se consultan aunque la sección a la vista sea otra, y «al
// aparecer» actúa desde la primera consulta del control; lo que ya escuchaba
// no dispara nada.
func TestControlPortsAppearInAnySection(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	mf := f.misef()
	if got := f.list(&mf.fwdCalls); slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "window") }) {
		t.Fatalf("reenvió lo que ya escuchaba: %v", got)
	}
	h.keys("2") // tareas
	if h.c.sec != secTasks {
		t.Fatalf("sección = %v", h.c.sec)
	}
	f.mu.Lock()
	mf.ports["api"] = append(mf.ports["api"],
		commands.ListenedPort{Port: 5173, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "open"}})
	f.mu.Unlock()
	h.tickNet()
	got := f.list(&mf.fwdCalls)
	if !slices.Contains(got, "window api 5173") || slices.Contains(got, "window api 8000") || !mf.lastOpenBrowser["5173"] {
		t.Fatalf("llamadas %v, navegador %v", got, mf.lastOpenBrowser)
	}
	// Volver a puertos no pierde la base: el 5173 no se reenvía otra vez.
	h.keys("1")
	h.tickNet()
	if n := len(slices.DeleteFunc(f.list(&mf.fwdCalls), func(c string) bool { return c != "window api 5173" })); n != 1 {
		t.Fatalf("el 5173 se reenvió %d veces", n)
	}
}

// Reenviar desde el control: ⏎ en puertos, como la pestaña de la ficha.
func TestControlForward(t *testing.T) {
	f := ctlFakeAPI()
	f.misef().ports["api"][0].Config.OnAppear = "notify"
	h := newCtlHarness(t, f, 100, 30)
	h.keys("enter")
	if got := f.list(&f.misef().fwdCalls); !slices.Contains(got, "window api 8000") {
		t.Fatalf("llamadas %v", got)
	}
	h.mustShow("El reenvío del 8000 quedó en un panel de la pestaña de reenvíos")
	// El menú del puerto: sus acciones, y nada del manager.
	h.keys("m")
	h.mustShow("acciones del puerto", "nombre del 8000")
	h.mustNotShow("apagar")
	h.keys("esc")
}

// Los repos se leen al abrir, con r y después de crear un worktree; nunca
// solos.
func TestControlRepos(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	count := func() int {
		return len(slices.DeleteFunc(h.calls(), func(c string) bool { return c != "repos" }))
	}
	if count() != 1 {
		t.Fatalf("repos al abrir: %v", h.calls())
	}
	h.tick()
	h.tick()
	if count() != 1 {
		t.Fatalf("los repos se leyeron solos: %v", h.calls())
	}
	h.keys("4")
	h.mustShow("api", "rama main · 2 sin subir", "fix-login/api rama fix-login · 1 sin commitear")
	h.keys("r")
	if count() != 2 {
		t.Fatalf("r no los leyó: %v", h.calls())
	}
	h.keys("3", "n")
	h.typeText("fix-pago")
	h.keys("enter")
	if !slices.Contains(h.calls(), "create fix-pago") || count() != 3 {
		t.Fatalf("crear no releyó los repos: %v", h.calls())
	}
}

// Inbox y ajustes: el encabezado dice cuántos archivos hay; c limpia los
// viejos; a abre los ajustes y esc vuelve.
func TestControlInboxAndSettings(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("5")
	h.mustShow("captura.png", "volcado.csv")
	h.keys("c")
	h.mustShow("limpiar el inbox", "más de 7 días: 1 archivo")
	h.keys("enter", "enter")
	if got := f.list(&f.cleaned); len(got) != 1 || got[0] != "api: volcado.csv" {
		t.Fatalf("limpiado = %v", got)
	}
	h.mustShow("Se borró 1 archivo.", "inbox: 2")
	h.keys("a")
	if !h.c.settings {
		t.Fatal("a no abrió los ajustes")
	}
	h.mustShow("ajustes", "abrir rutas en")
	h.keys("esc")
	if h.c.settings || h.c.sec != secInbox {
		t.Fatalf("esc no volvió: settings=%v sec=%v", h.c.settings, h.c.sec)
	}
}

// Tareas: la lista con el último resultado, ⏎ corre la elegida, y el
// resultado aparece en la próxima consulta (cada 5 s).
func TestControlTasks(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("2")
	h.mustShow("test sin correr", "corre las pruebas", "lint código 0 · 12 s")
	h.keys("enter")
	if !slices.Contains(h.calls(), "run test") {
		t.Fatalf("llamadas %v", h.calls())
	}
	h.mustShow("test corre en el tab tarea test de api.")
	f.mu.Lock()
	f.ctlfLocked().tasksJSON = `{"workspace":"api","tasks":[{"name":"test","description":"","last":{"state":"finished","start":"` +
		now.Add(-time.Minute).Format(time.RFC3339) + `","code":1,"seconds":75}}]}`
	f.mu.Unlock()
	h.tick()
	h.mustShow("test código 1 · 1 min 15 s")
}

// Worktrees: crear pidiendo el nombre, abrir con ⏎ y borrar con la revisión:
// con trabajo en riesgo, solo si se escribe el nombre.
func TestControlWorktrees(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("3")
	h.mustShow("fix-login rama fix-login · sesión viva")
	h.keys("enter")
	if !slices.Contains(h.calls(), "open fix-login") {
		t.Fatalf("llamadas %v", h.calls())
	}
	h.mustShow("Worktree fix-login abierto en su pestaña de la ventana de api.")

	f.mu.Lock()
	f.ctlfLocked().reviewJSON = `{"target":"laptop","repositories":[{"repository":"api","path":"worktrees/fix-login/api","changes":1}],"at_risk":true}`
	f.mu.Unlock()
	h.keys("d")
	h.mustShow("borrar el worktree fix-login", "Escribe fix-login para borrarlo")
	// Un nombre que no coincide no borra.
	h.typeText("otro")
	h.keys("enter")
	if slices.ContainsFunc(h.calls(), func(c string) bool { return strings.HasPrefix(c, "delete") }) {
		t.Fatalf("borró sin el nombre: %v", h.calls())
	}
	h.mustShow("El nombre no coincide")
	h.keys("d")
	h.typeText("fix-login")
	h.keys("enter")
	if !slices.Contains(h.calls(), "delete fix-login discard=fix-login") {
		t.Fatalf("llamadas %v", h.calls())
	}
	h.mustShow("Worktree fix-login borrado de api")

	// Sin trabajo en riesgo, ⏎ confirma.
	f.mu.Lock()
	f.ctlfLocked().reviewJSON = `{"target":"laptop","repositories":[],"at_risk":false}`
	f.mu.Unlock()
	h.keys("d", "enter")
	if n := len(slices.DeleteFunc(h.calls(), func(c string) bool { return c != "delete fix-login" })); n != 1 {
		t.Fatalf("llamadas %v", h.calls())
	}
}

// Nada pregunta detrás del control: lo que falla en la conexión con el
// servidor se repite con t, con la terminal cedida, y entonces sí pregunta.
func TestControlNoPromptsAndCede(t *testing.T) {
	f := ctlFakeAPI()
	f.ctlf().errs["run"] = cmdErr("target.ssh_failed", "ssh: la llave tiene passphrase")
	f.ctlf().once["run"] = true
	h := newCtlHarness(t, f, 100, 30)
	h.keys("2", "enter")
	h.mustShow("la llave tiene passphrase", "t conecta en esta terminal y repite: correr test.")
	if p := h.f.list(&h.f.ctlf().prompts); len(p) > 0 {
		t.Fatalf("corrió con preguntas: %v", p)
	}
	h.keys("t")
	if p := h.f.list(&h.f.ctlf().prompts); !slices.Equal(p, []string{"run test"}) {
		t.Fatalf("con la terminal cedida: %v", p)
	}
	h.mustShow("test corre en el tab tarea test de api.")
}

// Una consulta que falla en la conexión al abrir se repite con t, con la
// terminal cedida (ronda 1 de la revisión).
func TestControlRetryFailedRead(t *testing.T) {
	f := ctlFakeAPI()
	f.ctlf().errs["tasks"] = cmdErr("target.ssh_failed", "ssh: la llave tiene passphrase")
	f.ctlf().once["tasks"] = true
	h := newCtlHarness(t, f, 100, 30)
	h.keys("2")
	h.mustShow("No se pudieron leer las tareas", "conecta en esta terminal y vuelve a consultar")
	h.keys("t")
	if p := h.f.list(&h.f.ctlf().prompts); !slices.Equal(p, []string{"tasks"}) {
		t.Fatalf("con la terminal cedida: %v", p)
	}
	h.mustShow("test sin correr")
	if len(h.c.retry) != 0 {
		t.Fatalf("quedó un reintento: %+v", h.c.retry)
	}
}

// Tras una consulta fallida no se actúa sobre las filas de antes.
func TestControlNoActionAfterFailedRead(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("2")
	f.ctlf().errs["tasks"] = cmdErr("target.unreachable", "sin conexión")
	h.tick()
	h.keys("enter")
	if slices.ContainsFunc(h.calls(), func(c string) bool { return strings.HasPrefix(c, "run") }) {
		t.Fatalf("corrió una tarea que no se ve: %v", h.calls())
	}
}

// Una ventana del inbox abierta no frena la vigilancia de los puertos.
func TestControlPortsWatchWithInboxDialog(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("5", "c")
	h.mustShow("limpiar el inbox")
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = append(mf.ports["api"],
		commands.ListenedPort{Port: 7000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}})
	f.mu.Unlock()
	h.tickNet()
	if got := f.list(&mf.fwdCalls); !slices.Contains(got, "window api 7000") {
		t.Fatalf("llamadas %v", got)
	}
}

// Repos: los archivos ocultos en el índice no están «al día», y ↑↓
// recorren una lista más larga que la pantalla.
func TestControlReposHiddenAndScroll(t *testing.T) {
	f := ctlFakeAPI()
	var cos []string
	for i := range 20 {
		cos = append(cos, fmt.Sprintf(`{"name":"wt%02d/api","worktree":"wt%02d","branch":"wt%02d","changes":0,"hidden":0,"unpushed":0}`, i, i, i))
	}
	f.ctlf().reposJSON = `{"workspace":"api","repositories":[{"repository":"api","checkouts":[{"name":"api","branch":"main","changes":0,"hidden":1,"unpushed":0},` +
		strings.Join(cos, ",") + `],"other_branches":[],"stashes":0}]}`
	h := newCtlHarness(t, f, 100, 24)
	h.keys("4")
	h.mustShow("api rama main · 1 ocultos en el índice")
	h.mustNotShow("api rama main · al día", "wt19/api")
	for range 21 {
		h.keys("down")
	}
	h.mustShow("wt19/api rama wt19 · al día")
}

// Después de crear, ⏎ abre el worktree nuevo, no el que estaba elegido.
func TestControlCreateThenOpen(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("3")
	f.mu.Lock()
	f.ctlfLocked().worktreesJSON = `{"workspace":"api","worktrees":[{"name":"fix-login","complete":true,"branch":"fix-login","repositories":[],"session":"alive"},{"name":"pago","complete":true,"branch":"pago","repositories":[],"session":"absent"}]}`
	f.mu.Unlock()
	h.keys("n")
	h.typeText("pago")
	h.keys("enter", "enter")
	if got := h.calls(); !slices.Contains(got, "open pago") || slices.Contains(got, "open fix-login") {
		t.Fatalf("llamadas %v", got)
	}
}

// Una revisión de borrado que no entra deja a la vista la pregunta y la
// entrada, y dice cuánto falta.
func TestControlLongDeleteReview(t *testing.T) {
	f := ctlFakeAPI()
	var repos []string
	for i := range 12 {
		repos = append(repos, fmt.Sprintf(`{"repository":"r%02d","worktree":"fix-login","path":"worktrees/fix-login/r%02d","branch":"fix-login","changes":1}`, i, i))
	}
	f.ctlf().reviewJSON = `{"target":"laptop","repositories":[` + strings.Join(repos, ",") + `],"at_risk":true}`
	h := newCtlHarness(t, f, 80, 16)
	h.keys("3", "d")
	h.mustShow("Escribe fix-login para borrarlo", "↑↓ recorren la revisión", "›")
	h.typeText("fix-login")
	h.keys("enter")
	if !slices.Contains(h.calls(), "delete fix-login discard=fix-login") {
		t.Fatalf("llamadas %v", h.calls())
	}
}

// Cada sección tiene su reintento, y un borrado cortado no se repite: `t`
// lo vuelve a revisar y hay que confirmarlo otra vez (ronda 2).
func TestControlRetryPerSectionNeverRepeatsDelete(t *testing.T) {
	f := ctlFakeAPI()
	ssh := cmdErr("target.ssh_failed", "ssh: la llave tiene passphrase")
	f.ctlf().errs["tasks"], f.ctlf().once["tasks"] = ssh, true
	f.ctlf().reviewJSON = `{"target":"laptop","repositories":[{"repository":"api","path":"worktrees/fix-login/api","changes":1}],"at_risk":true}`
	h := newCtlHarness(t, f, 100, 30)
	h.keys("3", "d")
	h.mustShow("Escribe fix-login para borrarlo")
	f.mu.Lock()
	f.ctlfLocked().errs["delete"], f.ctlfLocked().once["delete"] = ssh, true
	f.mu.Unlock()
	h.typeText("fix-login")
	h.keys("enter")
	h.mustShow("t conecta en esta terminal y repite: revisar el borrado de fix-login.")

	// En tareas, t repite la consulta de tareas, y nada más.
	h.keys("2", "t")
	if p := h.f.list(&h.f.ctlf().prompts); !slices.Equal(p, []string{"tasks"}) {
		t.Fatalf("con la terminal cedida: %v", p)
	}
	// En repos, que no falló, nada.
	h.keys("4", "t")
	if p := h.f.list(&h.f.ctlf().prompts); !slices.Equal(p, []string{"tasks"}) {
		t.Fatalf("con la terminal cedida: %v", p)
	}
	// En worktrees, vuelve a revisar y pide el nombre otra vez.
	h.keys("3", "t")
	if p := h.f.list(&h.f.ctlf().prompts); !slices.Equal(p, []string{"tasks", "review fix-login"}) {
		t.Fatalf("con la terminal cedida: %v", p)
	}
	h.mustShow("Escribe fix-login para borrarlo")
	if n := len(slices.DeleteFunc(h.calls(), func(c string) bool { return !strings.HasPrefix(c, "delete") })); n != 1 {
		t.Fatalf("repitió el borrado: %v", h.calls())
	}
}

// Una revisión de borrado que falla en la conexión se repite con t.
func TestControlRetryFailedReview(t *testing.T) {
	f := ctlFakeAPI()
	f.ctlf().errs["delete"] = cmdErr("target.ssh_failed", "ssh: la llave tiene passphrase")
	f.ctlf().once["delete"] = true
	f.ctlf().reviewJSON = `{"target":"laptop","repositories":[],"at_risk":false}`
	h := newCtlHarness(t, f, 100, 30)
	h.keys("3", "d")
	h.mustShow("t conecta en esta terminal y repite: revisar el borrado de fix-login.")
	h.keys("t")
	if p := h.f.list(&h.f.ctlf().prompts); !slices.Equal(p, []string{"review fix-login"}) {
		t.Fatalf("con la terminal cedida: %v", p)
	}
	h.mustShow("borrar el worktree fix-login")
}

// Recién creado un worktree, ⏎ no abre el anterior mientras llega la lista.
func TestControlEnterWaitsForCreatedList(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.keys("3")
	// La creación terminó; la lista nueva todavía no llegó.
	h.c.Update(ctlDoneMsg{sec: secWorktrees, created: "pago"})
	h.keys("enter", "d")
	if got := h.calls(); slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "open") || strings.HasPrefix(c, "review") }) {
		t.Fatalf("actuó sobre el anterior: %v", got)
	}
}

// Con el contenedor apagado, lo que lo necesita avisa en vez de intentarlo.
func TestControlStoppedContainerWarns(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	f.mu.Lock()
	f.state["api"] = commands.WorkspaceStopped
	f.mu.Unlock()
	h.tick()
	h.mustShow("○ apagado")
	h.keys("2", "enter", "3", "enter")
	if got := h.calls(); slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "run") || strings.HasPrefix(c, "open") }) {
		t.Fatalf("lo intentó: %v", got)
	}
	h.mustShow("El contenedor de api no está en marcha: ábrelo con yoby open api.")
}

// Repos: las otras ramas y los stashes también se recorren.
func TestControlReposScrollToStashes(t *testing.T) {
	f := ctlFakeAPI()
	var others []string
	for i := range 14 {
		others = append(others, fmt.Sprintf(`{"branch":"vieja%02d","commits":1}`, i))
	}
	f.ctlf().reposJSON = `{"workspace":"api","repositories":[{"repository":"api","checkouts":[{"name":"api","branch":"main","changes":0,"hidden":0,"unpushed":0}],"other_branches":[` +
		strings.Join(others, ",") + `],"stashes":2}]}`
	h := newCtlHarness(t, f, 100, 16)
	h.keys("4")
	h.mustNotShow("2 stashes")
	for range 20 {
		h.keys("down")
	}
	h.mustShow("otra rama vieja13: 1 sin subir", "2 stashes")
}

// Una revisión de borrado larga se recorre con ↑↓ sin perder la entrada.
func TestControlLongDeleteReviewScrolls(t *testing.T) {
	f := ctlFakeAPI()
	var repos []string
	for i := range 12 {
		repos = append(repos, fmt.Sprintf(`{"repository":"r%02d","worktree":"fix-login","path":"worktrees/fix-login/r%02d","branch":"fix-login","changes":1}`, i, i))
	}
	f.ctlf().reviewJSON = `{"target":"laptop","repositories":[` + strings.Join(repos, ",") + `],"at_risk":true}`
	h := newCtlHarness(t, f, 80, 16)
	h.keys("3", "d")
	h.mustShow("↑↓ recorren la revisión", "Escribe fix-login para borrarlo")
	h.mustNotShow("- r11: 1 archivo")
	for range 40 {
		h.keys("down")
	}
	h.mustShow("- r11: 1 archivo", "líneas 10–16 de 16", "Escribe fix-login para borrarlo")
}

// Otra apertura con el contenedor siempre en marcha (recreado con otra
// experiencia): el encabezado vuelve a leer la experiencia.
func TestControlHeaderExperienceAfterReopen(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	h.mustShow("experiencia " + expShort("1"))
	f.mu.Lock()
	f.expOf["api"] = "2"
	f.lastOpenedNow("api")
	f.mu.Unlock()
	h.tick()
	h.mustShow("experiencia " + expShort("2"))
}

// Lo que el control hace con un puerto que aparece lo dice también una
// notificación del escritorio: el usuario puede estar en otro tab. La ficha
// del manager, que está a la vista, no notifica.
func TestControlNotifiesAppearedPorts(t *testing.T) {
	f := ctlFakeAPI()
	h := newCtlHarness(t, f, 100, 30)
	mf := f.misef()
	f.mu.Lock()
	mf.ports["api"] = append(mf.ports["api"],
		commands.ListenedPort{Port: 5173, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "open"}},
		commands.ListenedPort{Port: 7001, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "notify"}})
	f.mu.Unlock()
	h.tickNet()
	got := f.list(&f.ctlf().notified)
	if len(got) != 1 || !strings.HasPrefix(got[0], "api: Apareció el 7001.") ||
		!strings.Contains(got[0], "Apareció el 5173: se reenvía en un panel de la pestaña de reenvíos, que abre el navegador al quedar listo.") {
		t.Fatalf("notificaciones %q", got)
	}

	// Solo avisar, sin reenviar: también.
	f.mu.Lock()
	mf.ports["api"] = append(mf.ports["api"],
		commands.ListenedPort{Port: 7002, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "notify"}})
	f.mu.Unlock()
	h.tickNet()
	if got := f.list(&f.ctlf().notified); len(got) != 2 || got[1] != "api: Apareció el 7002." {
		t.Fatalf("notificaciones %q", got)
	}

	// Un reenvío que falla se notifica como error.
	f.mu.Lock()
	mf.forwardErr["window:api"] = cmdErr("forward.failed", "no se pudo reenviar")
	mf.ports["api"] = append(mf.ports["api"],
		commands.ListenedPort{Port: 7003, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{OnAppear: "forward"}})
	f.mu.Unlock()
	h.tickNet()
	if got := f.list(&f.ctlf().notified); len(got) != 3 || !strings.HasPrefix(got[2], "!api: ") {
		t.Fatalf("notificaciones %q", got)
	}
}

// El inbox del control ofrece lo de la ficha con las mismas teclas: subir una
// captura, que queda elegida con su vista previa, las rutas, el menú y abrir.
func TestControlInboxActions(t *testing.T) {
	f := ctlFakeAPI()
	f.setInbox(commands.InboxFile{Name: "captura.png", Size: 2048, ModTime: now.Add(-time.Hour)}, commands.InboxFile{Name: "viejo.txt", Size: 1, ModTime: now.Add(-240 * time.Hour)})
	h := newCtlHarness(t, f, 140, 30)
	// Fuera del inbox, sus teclas no hacen nada.
	h.keys("y", "u", "p")
	h.keys("5", "y")
	h.mustShow("Ruta copiada: /workspace/inbox/captura.png", "⏎ abrir", "y ruta interna", "p portapapeles", "c limpiar")
	f.inboxf().clip = commands.HostClipboardResult{Image: true}
	h.keys("down", "p")
	h.mustShow("Subido: /workspace/inbox/clipboard-20261229-100000.png", "inbox: 3")
	if r, _ := h.c.in.selectedRow(); r.file == nil || r.file.Name != "clipboard-20261229-100000.png" {
		t.Fatalf("elegido %+v", r.file)
	}
	if _, images := h.c.render(); len(previewImages(images)) != 1 {
		t.Fatalf("sin su vista previa: %+v", images)
	}
	h.keys("space")
	h.mustShow("acciones del inbox", "subir un archivo…", "limpiar el inbox…")
	h.keys("enter")
	h.keys("m", "down", "down", "enter")
	h.keys("u")
	h.mustShow("subir al inbox de api")
	h.keys("esc")
	if got := inboxCalls(f); !slices.Equal(got, []string{"ruta interna api captura.png", "subir api clipboard-20261229-100000.png",
		"abrir api /workspace/inbox/clipboard-20261229-100000.png", "ruta local api clipboard-20261229-100000.png"}) {
		t.Fatalf("acciones = %v", got)
	}
	// Vacío: ni abrir ni limpiar, pero sí subir.
	f.setInbox()
	h.keys("r")
	h.mustShow("inbox/ está vacía.", "u subir")
	h.mustNotShow("⏎ abrir", "c limpiar")
}

// Lo que termina con otra sección a la vista: lo subido queda elegido al
// volver, y los archivos por confirmar no abren una ventana.
func TestControlInboxAway(t *testing.T) {
	f := ctlFakeAPI()
	f.setInbox(commands.InboxFile{Name: "a.txt", Size: 1, ModTime: now}, commands.InboxFile{Name: "b.txt", Size: 1, ModTime: now})
	f.inboxf().clip = commands.HostClipboardResult{Image: true}
	for _, other := range []string{"1", "2"} {
		h := newCtlHarness(t, f, 140, 30)
		f.gate("send")
		h.keys("5", "down", "p", other)
		f.release("send")
		h.settle()
		h.keys("5")
		if r, _ := h.c.in.selectedRow(); r.file == nil || !strings.HasPrefix(r.file.Name, "clipboard-") {
			t.Fatalf("al volver de %s: %+v", other, r.file)
		}
		h.keys(other)
		h.send(fichaDoneMsg{ws: "api", visit: 1, tab: tabInbox, keep: true, confirm: []commands.ClipboardFile{{Listed: "/a", Real: "/a"}}})
		if h.c.in.ficha.dlg != nil {
			t.Fatalf("la ventana apareció sobre la sección %s", other)
		}
	}
}

// `t` repite en la terminal la acción del inbox que falló en la conexión.
func TestControlInboxRetry(t *testing.T) {
	f := ctlFakeAPI()
	f.setInbox(commands.InboxFile{Name: "captura.png", Size: 2048, ModTime: now})
	ib := f.inboxf()
	ib.failNoMark = true
	ib.failErr["receive"] = &commands.Error{Code: "target.ssh_failed", Message: "no se pudo conectar con server"}
	h := newCtlHarness(t, f, 140, 30)
	h.keys("5", "enter")
	h.mustShow("no se pudo conectar con server", "t conecta en la terminal y repite", "t terminal", "captura.png")
	h.keys("t")
	h.mustShow("Abierto en este host: quedó en /home/u/Descargas/captura.png.")
	if got := inboxCalls(f); !slices.Equal(got, []string{"abrir api /workspace/inbox/captura.png", "abrir api /workspace/inbox/captura.png ceded"}) {
		t.Fatalf("acciones = %v", got)
	}
}

// Limpiar que termina con otra sección a la vista pone al día la lista y el
// encabezado.
func TestControlInboxCleanAway(t *testing.T) {
	f := ctlFakeAPI()
	f.setInbox(commands.InboxFile{Name: "captura.png", Size: 1, ModTime: now}, commands.InboxFile{Name: "viejo.txt", Size: 1, ModTime: now.Add(-240 * time.Hour)})
	h := newCtlHarness(t, f, 140, 30)
	f.gate("clean")
	h.keys("5", "c", "enter", "enter", "1")
	h.mustShow("inbox: 2")
	f.release("clean")
	h.settle()
	h.mustShow("inbox: 1")
	h.keys("5")
	h.mustShow("Se borró 1 archivo.", "captura.png")
	h.mustNotShow("viejo.txt")
}

// Un enlace no se confirma sin ver a dónde apunta: en una terminal chica la
// ruta entra o se recorre, y si no hay lugar, ⏎ no sube nada.
func TestControlInboxLinkSmall(t *testing.T) {
	link := commands.ClipboardFile{Listed: "/home/u/informe-de-ventas-y-proyecciones-para-el-primer-trimestre-2027-version-final.pdf", Real: "/home/u/.ssh/id_ed25519"}
	for _, size := range [][2]int{{140, 30}, {80, 24}, {80, 12}, {80, 8}, {40, 10}, {40, 7}, {20, 8}} {
		f := ctlFakeAPI()
		h := newCtlHarness(t, f, size[0], size[1])
		h.keys("5")
		h.send(fichaDoneMsg{ws: "api", visit: h.c.in.ficha.visit, tab: tabInbox, keep: true, confirm: []commands.ClipboardFile{link}, link: "informe.pdf"})
		if h.c.in.ficha.dlg == nil {
			t.Fatalf("%v: sin ventana", size)
		}
		seen := false
		for range 12 {
			seen = seen || strings.Contains(h.screen(), "id_ed25519")
			h.keys("pgdown")
		}
		h.keys("enter")
		if sent := len(f.inboxf().sent) > 0; sent != seen {
			t.Fatalf("%v: subió = %v, se vio el destino = %v\n%s", size, sent, seen, h.screen())
		}
		if size[1] >= 12 && !seen {
			t.Fatalf("%v: no se ve el destino", size)
		}
	}
}
