package terminal

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeKitty deja en un PATH aislado un kitty falso que anota cada llamada en
// una línea, y responde focus-tab con focusExit.
func fakeKitty(t *testing.T, focusExit int) (bin, record string) {
	t.Helper()
	return fakeKittyAnswers(t, focusExit, 1)
}

// fakeKittyAnswers es fakeKitty que además responde focus-window con
// windowExit.
func fakeKittyAnswers(t *testing.T, focusExit, windowExit int) (bin, record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(t.TempDir(), "calls")
	exit := map[int]string{0: "0", 1: "1"}
	script := "#!/bin/sh\necho \"$*\" >> " + record + "\n" +
		"case \"$*\" in *focus-tab*) exit " + exit[focusExit] + ";; *focus-window*) exit " + exit[windowExit] + ";; esac\nexit 0\n"
	bin = filepath.Join(dir, "kitty")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	assertIsolatedPath(t, dir)
	return bin, record
}

func calls(t *testing.T, record string) []string {
	t.Helper()
	data, _ := os.ReadFile(record)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// Sin la pestaña, la abre con su título, su entorno y el comando.
func TestKittyTabLaunch(t *testing.T) {
	bin, record := fakeKitty(t, 1)
	err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173", Keys: []string{"5173"},
		Args: []string{"/abs/yoby", "forward", "--keep", "5173"}, Env: map[string]string{"YOBY_WORKSPACE": "api"}})
	if err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	got := calls(t, record)
	if len(got) != 2 || got[0] != `@ --to unix:/run/s.sock focus-tab --match var:^yoby_forward$=^5173$` ||
		got[1] != "@ --to unix:/run/s.sock launch --type=tab --tab-title reenvío 5173 --var yoby_forward=5173 --var yoby_forward_5173=1 --env YOBY_WORKSPACE=api /abs/yoby forward --keep 5173" {
		t.Fatalf("llamadas = %q", got)
	}
}

// Un reenvío de un servicio con guion en el nombre lleva una variable por
// puerto, no una por pedazo del nombre (ADR-0049).
func TestKittyTabServiceKeys(t *testing.T) {
	bin, record := fakeKitty(t, 1)
	if err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "t", Mark: "mi-pg_5432-mi-pg_5433",
		Keys: []string{"mi-pg_5432", "mi-pg_5433"}, Args: []string{"/abs/yoby"}}); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, record); !strings.Contains(got[len(got)-1], "--var yoby_forward=mi-pg_5432-mi-pg_5433 --var yoby_forward_mi-pg_5432=1 --var yoby_forward_mi-pg_5433=1 ") {
		t.Fatalf("llamadas = %q", got)
	}
}

// Con un túnel de producción se pintan los tabs con las marcas de yoby, también
// los de los worktrees, y nunca los del usuario; después vuelven a su color.
func TestKittyTabColor(t *testing.T) {
	bin, record := fakeKitty(t, 1)
	vars := []string{"yoby_tab", "yoby_worktree"}
	for _, red := range []bool{true, false} {
		if err := KittyTabColor(context.Background(), bin, "/run/s.sock", vars, red); err != nil {
			t.Fatal(err)
		}
	}
	const head = "@ --to unix:/run/s.sock set-tab-color --match var:^yoby_tab$ or var:^yoby_worktree$ "
	if got := calls(t, record); len(got) != 2 || got[0] != head+strings.Join(kittyRed, " ") ||
		got[1] != head+"active_fg=NONE active_bg=NONE inactive_fg=NONE inactive_bg=NONE" {
		t.Fatalf("llamadas = %q", got)
	}
	if err := KittyTabColor(context.Background(), filepath.Join(t.TempDir(), "nada"), "/run/s.sock", vars, true); err == nil {
		t.Error("sin kitty no dio error")
	}
}

// La misma llamada, repetida, alcanza a los tabs que se abren después, con un
// kitty falso que aplica la búsqueda a sus tabs: el del usuario no se toca.
func TestKittyTabColorReachesNewTabs(t *testing.T) {
	dir := t.TempDir()
	tabs, painted := filepath.Join(dir, "tabs"), filepath.Join(dir, "painted")
	bin := filepath.Join(dir, "kitty")
	// Cada tab es una línea «título variable»; pinta los que tienen una de
	// las variables buscadas con var:^nombre$.
	script := "#!/bin/sh\nwhile [ $# -gt 0 ] && [ \"$1\" != --match ]; do shift; done\nmatch=$2\nshift 2\n" +
		": > " + painted + "\nwhile read -r title var; do\n case \" $match \" in *\" var:^$var\\$ \"*) echo \"$title $1\" >> " + painted + ";; esac\ndone < " + tabs + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	assertIsolatedPath(t, dir)
	paint := func(red bool, content string) string {
		t.Helper()
		if err := os.WriteFile(tabs, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := KittyTabColor(context.Background(), bin, "/run/s.sock", []string{"yoby_tab", "yoby_worktree"}, red); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(painted)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	const red = " active_fg=#ffffff"
	before := "control yoby_tab\nlogin yoby_worktree\nnotas mia\n"
	if got := paint(true, before); got != "control"+red+"\nlogin"+red {
		t.Fatalf("pintados = %q", got)
	}
	after := before + "pago yoby_worktree\notro ninguna\n"
	if got := paint(true, after); got != "control"+red+"\nlogin"+red+"\npago"+red {
		t.Fatalf("con uno nuevo = %q", got)
	}
	if got := paint(false, after); got != "control active_fg=NONE\nlogin active_fg=NONE\npago active_fg=NONE" {
		t.Fatalf("sin color = %q", got)
	}
}

// Si la pestaña ya existe, solo la enfoca.
func TestKittyTabFocus(t *testing.T) {
	bin, record := fakeKitty(t, 0)
	if err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173", Args: []string{"/abs/yoby"}}); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	if got := calls(t, record); len(got) != 1 || !strings.Contains(got[0], "focus-tab") {
		t.Fatalf("llamadas = %q", got)
	}
}

// Solo enfocar: si no la encuentra, no abre nada.
func TestKittyTabFocusOnly(t *testing.T) {
	// Vale la pestaña que reenvía el puerto entre otros.
	bin, record := fakeKitty(t, 0)
	if err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173", FocusOnly: true}); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	if got := calls(t, record); len(got) != 1 || got[0] != `@ --to unix:/run/s.sock focus-tab --match var:^yoby_forward_5173$=^1$` {
		t.Fatalf("llamadas = %q", got)
	}
	// Sin pestaña: es un error, y no abre otra.
	bin, record = fakeKitty(t, 1)
	if err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173", FocusOnly: true}); err == nil {
		t.Fatal("sin pestaña no dio error")
	}
	if got := calls(t, record); len(got) != 1 {
		t.Fatalf("llamadas = %q", got)
	}
}

// El socket vivo más reciente del workspace; los muertos se borran, y uno de
// otro workspace con el mismo prefijo no cuenta.
func TestFindKittySocket(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ks")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	listen := func(name string) net.Listener {
		l, err := net.Listen("unix", filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	old := listen("api-100.sock")
	defer old.Close()
	time.Sleep(20 * time.Millisecond)
	live := listen("api-200.sock")
	defer live.Close()
	other := listen("api-fix-300.sock")
	defer other.Close()
	// Un socket de una ventana cerrada: existe, pero nadie escucha.
	dead := listen("api-50.sock")
	dead.(*net.UnixListener).SetUnlinkOnClose(false)
	dead.Close()

	got, ok := FindKittySocket(dir, "api")
	if !ok || got != filepath.Join(dir, "api-200.sock") {
		t.Fatalf("socket = %q, %v", got, ok)
	}
	// Para cerrar todas las ventanas: los vivos, del más reciente al más viejo.
	if got := KittySockets(dir, "api"); len(got) != 2 || got[0] != filepath.Join(dir, "api-200.sock") || got[1] != filepath.Join(dir, "api-100.sock") {
		t.Fatalf("sockets = %q", got)
	}
	// Al cerrarse el más reciente, sirve el otro.
	live.Close()
	if got, ok := FindKittySocket(dir, "api"); !ok || got != filepath.Join(dir, "api-100.sock") {
		t.Fatalf("socket = %q, %v", got, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, "api-50.sock")); !os.IsNotExist(err) {
		t.Errorf("el socket muerto quedó: %v", err)
	}
	if _, ok := FindKittySocket(filepath.Join(dir, "nada"), "api"); ok {
		t.Error("encontró un socket en una carpeta que no existe")
	}
	if got, ok := FindKittySocket(dir, "api-fix"); !ok || got != filepath.Join(dir, "api-fix-300.sock") {
		t.Fatalf("api-fix = %q, %v", got, ok)
	}
}

// La pestaña de un worktree se marca con yoby_worktree y sin variables de
// puertos (ADR-0046).
func TestKittyTabWorktree(t *testing.T) {
	bin, record := fakeKitty(t, 1)
	err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "fix-login", Mark: "fix-login", MarkVar: "yoby_worktree",
		Args: []string{"/abs/yoby", "attach", "api", "--worktree", "fix-login"}, Env: map[string]string{"YOBY_WORKSPACE": "api"}})
	if err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	got := calls(t, record)
	if len(got) != 2 || got[0] != `@ --to unix:/run/s.sock focus-tab --match var:^yoby_worktree$=^fix-login$` ||
		got[1] != "@ --to unix:/run/s.sock launch --type=tab --tab-title fix-login --var yoby_worktree=fix-login --env YOBY_WORKSPACE=api /abs/yoby attach api --worktree fix-login" {
		t.Fatalf("llamadas = %q", got)
	}
}

// Las variables de la pestaña activa, de `kitty @ ls` (ADR-0046).
func TestKittyActiveTabVars(t *testing.T) {
	dir := t.TempDir()
	ls := `[{"tabs":[{"is_active":false,"windows":[{"user_vars":{"yoby_tab":"control"}}]},` +
		`{"is_active":true,"windows":[{"user_vars":{"yoby_worktree":"fix-login"}},{"user_vars":{}}]}]}]`
	bin := filepath.Join(dir, "kitty")
	// Solo comandos internos de la shell: el PATH está aislado.
	script := "#!/bin/sh\n[ \"$*\" = \"@ --to unix:/run/s.sock ls\" ] || exit 3\necho '" + ls + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	assertIsolatedPath(t, dir)
	vars, err := KittyActiveTabVars(context.Background(), bin, "/run/s.sock")
	if err != nil || len(vars) != 1 || vars["yoby_worktree"] != "fix-login" {
		t.Fatalf("vars = %v, %v", vars, err)
	}
	if _, err := KittyActiveTabVars(context.Background(), bin, "/run/otro.sock"); err == nil {
		t.Error("un fallo de kitty no dio error")
	}
}

// Los tabs de la ventana, cada uno con las variables de sus ventanas
// (ADR-0045).
func TestKittyTabs(t *testing.T) {
	dir := t.TempDir()
	ls := `[{"tabs":[{"is_active":false,"windows":[{"user_vars":{"yoby_tab":"control"}}]},` +
		`{"is_active":true,"windows":[{"user_vars":{"yoby_tab":"workspace"}},{"user_vars":{"otra":"1"}}]}]}]`
	bin := filepath.Join(dir, "kitty")
	script := "#!/bin/sh\n[ \"$*\" = \"@ --to unix:/run/s.sock ls\" ] || exit 3\necho '" + ls + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	assertIsolatedPath(t, dir)
	tabs, err := KittyTabs(context.Background(), bin, "/run/s.sock")
	if err != nil || len(tabs) != 2 {
		t.Fatalf("tabs = %v, %v", tabs, err)
	}
	if tabs[0].Active || tabs[0].Vars["yoby_tab"] != "control" ||
		!tabs[1].Active || tabs[1].Vars["yoby_tab"] != "workspace" || tabs[1].Vars["otra"] != "1" {
		t.Fatalf("tabs = %+v", tabs)
	}
	if _, err := KittyTabs(context.Background(), bin, "/run/otro.sock"); err == nil {
		t.Error("un fallo de kitty no dio error")
	}
}

// Volver al tab anterior es `focus-tab --match recent:1`, sin abrir nada.
func TestKittyTabFocusPrevious(t *testing.T) {
	bin, record := fakeKitty(t, 0)
	if err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", FocusPrevious: true}); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	if got := calls(t, record); len(got) != 1 || got[0] != "@ --to unix:/run/s.sock focus-tab --match recent:1" {
		t.Fatalf("llamadas = %q", got)
	}
	bin, _ = fakeKitty(t, 1)
	if err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", FocusPrevious: true}); err == nil {
		t.Fatal("un fallo de focus-tab no dio error")
	}
}

// Solo enfocar por una marca propia (el tab del control): busca esa variable
// y no abre nada si no está.
func TestKittyTabFocusOnlyByMark(t *testing.T) {
	bin, record := fakeKitty(t, 0)
	spec := KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Mark: "control", MarkVar: "yoby_tab", FocusOnly: true}
	if err := KittyTab(context.Background(), spec); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	if got := calls(t, record); len(got) != 1 || got[0] != "@ --to unix:/run/s.sock focus-tab --match var:^yoby_tab$=^control$" {
		t.Fatalf("llamadas = %q", got)
	}
	bin, record = fakeKitty(t, 1)
	spec.Binary = bin
	if err := KittyTab(context.Background(), spec); err == nil {
		t.Fatal("sin el tab no dio error")
	}
	if got := calls(t, record); len(got) != 1 {
		t.Fatalf("abrió un tab: %q", got)
	}
}

// Un socket que acepta conexiones está vivo; uno sin servidor, un archivo
// común o una ruta que no existe, no.
func TestLiveSocket(t *testing.T) {
	dir, err := os.MkdirTemp(os.Getenv("XDG_RUNTIME_DIR"), "ls")
	if err != nil || len(dir) > 80 {
		dir = t.TempDir()
	}
	defer os.RemoveAll(dir)
	live := filepath.Join(dir, "v.sock")
	l, err := net.Listen("unix", live)
	if err != nil {
		t.Skipf("sin sockets Unix: %v", err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	if !LiveSocket(live) {
		t.Error("el socket vivo no está vivo")
	}
	dead := filepath.Join(dir, "m.sock")
	l2, err := net.Listen("unix", dead)
	if err != nil {
		t.Fatal(err)
	}
	l2.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l2.Close()
	plain := filepath.Join(dir, "archivo")
	_ = os.WriteFile(plain, nil, 0o600)
	for _, p := range []string{dead, plain, filepath.Join(dir, "nada")} {
		if LiveSocket(p) {
			t.Errorf("%s cuenta como vivo", p)
		}
	}
}

// Un reenvío es un panel de la pestaña de reenvíos: sin ella, la abre con
// su título y el del panel; con ella, abre el panel dentro; si el panel ya
// está, solo lo enfoca.
func TestKittyPanel(t *testing.T) {
	spec := KittyTabSpec{Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173", Keys: []string{"5173"}, Group: "forwards", GroupTitle: "🔌 reenvíos",
		Args: []string{"/abs/yoby", "forward", "--keep", "5173"}, Env: map[string]string{"YOBY_WORKSPACE": "api"}}
	vars := "--title reenvío 5173 --var yoby_tab=forwards --var yoby_forward=5173 --var yoby_forward_5173=1 --env YOBY_WORKSPACE=api /abs/yoby forward --keep 5173"

	// Sin la pestaña de reenvíos.
	bin, record := fakeKittyAnswers(t, 1, 1)
	spec.Binary = bin
	if err := KittyTab(context.Background(), spec); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	got := calls(t, record)
	if len(got) != 3 || got[0] != `@ --to unix:/run/s.sock focus-window --match var:^yoby_forward$=^5173$` ||
		got[1] != `@ --to unix:/run/s.sock focus-tab --match var:^yoby_tab$=^forwards$` ||
		got[2] != "@ --to unix:/run/s.sock launch --type=tab --tab-title 🔌 reenvíos "+vars {
		t.Fatalf("llamadas = %q", got)
	}

	// Con la pestaña: un panel dentro de ella.
	bin, record = fakeKittyAnswers(t, 0, 1)
	spec.Binary = bin
	if err := KittyTab(context.Background(), spec); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	if got := calls(t, record); len(got) != 3 || got[2] != "@ --to unix:/run/s.sock launch --type=window --match var:^yoby_tab$=^forwards$ "+vars {
		t.Fatalf("llamadas = %q", got)
	}

	// Con el panel: solo lo enfoca.
	bin, record = fakeKittyAnswers(t, 0, 0)
	spec.Binary = bin
	if err := KittyTab(context.Background(), spec); err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	if got := calls(t, record); len(got) != 1 {
		t.Fatalf("llamadas = %q", got)
	}

	// Solo enfocar el panel que reenvía el puerto, entre otros; sin él, error.
	bin, record = fakeKittyAnswers(t, 0, 1)
	spec.Binary, spec.FocusOnly = bin, true
	if err := KittyTab(context.Background(), spec); err == nil {
		t.Fatal("sin panel no dio error")
	}
	if got := calls(t, record); len(got) != 1 || got[0] != `@ --to unix:/run/s.sock focus-window --match var:^yoby_forward_5173$=^1$` {
		t.Fatalf("llamadas = %q", got)
	}
}

// Cerrar las ventanas de una instancia de kitty: solo las de las ventanas del
// SO de la clase del workspace; una que el usuario abrió desde ella queda.
func TestKittyCloseClass(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(t.TempDir(), "calls")
	ls := `[{"wm_class":"dev.yoby.ws-api","tabs":[{"windows":[{"id":1},{"id":2}]},{"windows":[{"id":3}]}]},` +
		`{"wm_class":"kitty","tabs":[{"windows":[{"id":4}]}]}]`
	script := "#!/bin/sh\necho \"$*\" >> " + record + "\ncase \"$*\" in *' ls') echo '" + ls + "';; esac\nexit 0\n"
	bin := filepath.Join(dir, "kitty")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	assertIsolatedPath(t, dir)
	if err := KittyCloseClass(context.Background(), bin, "/run/s.sock", "dev.yoby.ws-api"); err != nil {
		t.Fatalf("KittyCloseClass: %v", err)
	}
	if got := calls(t, record); len(got) != 2 || got[1] != "@ --to unix:/run/s.sock close-window --match id:1 or id:2 or id:3 --ignore-no-match" {
		t.Fatalf("llamadas = %q", got)
	}
	// Sin ventanas de esa clase, no cierra nada.
	_ = os.Remove(record)
	if err := KittyCloseClass(context.Background(), bin, "/run/s.sock", "dev.yoby.ws-otro"); err != nil {
		t.Fatalf("KittyCloseClass: %v", err)
	}
	if got := calls(t, record); len(got) != 1 {
		t.Fatalf("llamadas = %q", got)
	}
}

// Las búsquedas por variable anclan el nombre y el valor: kitty los busca en
// cualquier parte, y yoby_forward_800 encontraría yoby_forward_8000.
func TestVarMatchAnchored(t *testing.T) {
	if got := varMatch("yoby_forward_800", "1"); got != "var:^yoby_forward_800$=^1$" {
		t.Fatalf("varMatch = %q", got)
	}
	if got := varMatch("yoby_forward", "800-8000"); got != "var:^yoby_forward$=^800-8000$" {
		t.Fatalf("varMatch = %q", got)
	}
}
