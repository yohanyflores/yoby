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
	dir := t.TempDir()
	record = filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + record + "\n" +
		"case \"$*\" in *focus-tab*) exit " + map[int]string{0: "0", 1: "1"}[focusExit] + ";; esac\nexit 0\n"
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
	err := KittyTab(context.Background(), KittyTabSpec{Binary: bin, Socket: "/run/s.sock", Title: "reenvío 5173", Mark: "5173",
		Args: []string{"/abs/yoby", "forward", "--keep", "5173"}, Env: map[string]string{"YOBY_WORKSPACE": "api"}})
	if err != nil {
		t.Fatalf("KittyTab: %v", err)
	}
	got := calls(t, record)
	if len(got) != 2 || got[0] != `@ --to unix:/run/s.sock focus-tab --match var:yoby_forward=^5173$` ||
		got[1] != "@ --to unix:/run/s.sock launch --type=tab --tab-title reenvío 5173 --var yoby_forward=5173 --var yoby_forward_5173=1 --env YOBY_WORKSPACE=api /abs/yoby forward --keep 5173" {
		t.Fatalf("llamadas = %q", got)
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
	if got := calls(t, record); len(got) != 1 || got[0] != `@ --to unix:/run/s.sock focus-tab --match var:yoby_forward_5173=^1$` {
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
