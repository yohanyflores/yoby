package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// isolated deja un PATH con solo una carpeta de binarios falsos (nunca
// antepuesto al real, AGENTS.md §4) y comprueba que ningún lanzador real del
// escritorio quede alcanzable.
func isolated(t *testing.T) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(t.TempDir(), "log")
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_LOG", log)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
	for _, real := range []string{"xdg-open", "xdg-mime", "gtk-launch", "kitty", "ghostty"} {
		if p, err := exec.LookPath(real); err == nil && filepath.Dir(p) != dir {
			t.Fatalf("guarda: %s real alcanzable en %s", real, p)
		}
	}
	return dir, log
}

// fakeBin anota cada argumento en $FAKE_LOG (tras `--- <nombre>`) y corre
// body. Solo usa órdenes internas de sh.
func fakeBin(t *testing.T, dir, name, body string) {
	t.Helper()
	script := "#!/bin/sh\nprintf -- '--- %s\\n' " + name + " >> \"$FAKE_LOG\"\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> \"$FAKE_LOG\"; done\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readLog(t *testing.T, log string) string {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestOpenAndShowFolder(t *testing.T) {
	dir, log := isolated(t)
	fakeBin(t, dir, "xdg-open", "")
	ctx := context.Background()
	if err := Open(ctx, "/home/ana/Descargas/yoby/api/out 1.png"); err != nil {
		t.Fatal(err)
	}
	if err := ShowFolder(ctx, "/home/ana/Descargas/yoby/api"); err != nil {
		t.Fatal(err)
	}
	want := "--- xdg-open\n/home/ana/Descargas/yoby/api/out 1.png\n--- xdg-open\n/home/ana/Descargas/yoby/api\n"
	if got := readLog(t, log); got != want {
		t.Fatalf("argumentos:\n%s", got)
	}
}

func TestOpenFails(t *testing.T) {
	dir, _ := isolated(t)
	fakeBin(t, dir, "xdg-open", "exit 3")
	if err := Open(context.Background(), "/tmp/x.png"); err == nil || !strings.Contains(err.Error(), "xdg-open") {
		t.Fatalf("err = %v", err)
	}
	_, _ = isolated(t)
	if err := Open(context.Background(), "/tmp/x.png"); err == nil {
		t.Fatal("sin xdg-open debería fallar")
	}
}

func TestOpenStillRunning(t *testing.T) {
	dir, _ := isolated(t)
	if _, err := os.Stat("/bin/sleep"); err != nil {
		t.Skip("sin /bin/sleep")
	}
	fakeBin(t, dir, "xdg-open", "exec /bin/sleep 5")
	old := launchWait
	launchWait = 200 * time.Millisecond
	t.Cleanup(func() { launchWait = old })
	start := time.Now()
	if err := Open(context.Background(), "/tmp/x.pdf"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("esperó a la aplicación: %v", d)
	}
}

func TestOpenAsText(t *testing.T) {
	dir, log := isolated(t)
	appsDir(t, "micro.desktop", "Utility;TextEditor;")
	fakeBin(t, dir, "xdg-mime", "printf 'micro.desktop\\n'")
	fakeBin(t, dir, "gtk-launch", "")
	if err := OpenAsText(context.Background(), "/home/ana/Descargas/yoby/api/deploy.sh"); err != nil {
		t.Fatal(err)
	}
	want := "--- xdg-mime\nquery\ndefault\ntext/plain\n--- gtk-launch\nmicro.desktop\n/home/ana/Descargas/yoby/api/deploy.sh\n"
	if got := readLog(t, log); got != want {
		t.Fatalf("argumentos:\n%s", got)
	}
	if strings.Contains(readLog(t, log), "xdg-open") {
		t.Fatal("el texto nunca se abre con xdg-open")
	}
}

func TestOpenAsTextWithoutApp(t *testing.T) {
	for _, out := range []string{"", "printf '\\n'", "printf -- '-x.desktop\\n'"} {
		dir, log := isolated(t)
		fakeBin(t, dir, "xdg-mime", out)
		fakeBin(t, dir, "gtk-launch", "")
		if err := OpenAsText(context.Background(), "/tmp/a.txt"); !errors.Is(err, ErrNoTextApp) {
			t.Fatalf("%q: err = %v", out, err)
		}
		if strings.Contains(readLog(t, log), "gtk-launch") {
			t.Fatalf("%q: no debería lanzar nada", out)
		}
	}
}

func TestOpenAsTextLaunchFails(t *testing.T) {
	dir, _ := isolated(t)
	appsDir(t, "micro.desktop", "TextEditor;")
	fakeBin(t, dir, "xdg-mime", "printf 'micro.desktop\\n'")
	fakeBin(t, dir, "gtk-launch", "exit 1")
	if err := OpenAsText(context.Background(), "/tmp/a.txt"); err == nil || !strings.Contains(err.Error(), "gtk-launch") {
		t.Fatalf("err = %v", err)
	}
}

// appsDir deja en $XDG_DATA_HOME/applications un .desktop con categories, y
// $XDG_DATA_DIRS vacío de aplicaciones.
func appsDir(t *testing.T, app, categories string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
	if app == "" {
		return
	}
	sep := "="
	if strings.HasPrefix(categories, " ") {
		sep = " ="
	}
	body := "[Desktop Action nueva]\nCategories=WebBrowser;\n[Desktop Entry]\nName=x\nCategories" + sep + categories + "\n"
	if err := os.MkdirAll(filepath.Join(home, "applications"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "applications", app), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAsImage(t *testing.T) {
	dir, log := isolated(t)
	appsDir(t, "imv.desktop", "Graphics;Viewer;")
	fakeBin(t, dir, "xdg-mime", "printf 'imv.desktop\\n'")
	fakeBin(t, dir, "gtk-launch", "")
	if err := OpenAsImage(context.Background(), "/home/ana/Descargas/yoby/api/logo.svg"); err != nil {
		t.Fatal(err)
	}
	want := "--- xdg-mime\nquery\ndefault\nimage/png\n--- gtk-launch\nimv.desktop\n/home/ana/Descargas/yoby/api/logo.svg\n"
	if got := readLog(t, log); got != want {
		t.Fatalf("argumentos:\n%s", got)
	}
}

func TestOpenAsImageRejects(t *testing.T) {
	cases := []struct{ name, query, file, categories string }{
		{"navegador", "printf 'firefox.desktop\\n'", "firefox.desktop", "Network;WebBrowser;"},
		{"navegador con espacios", "printf 'chrome.desktop\\n'", "chrome.desktop", " Network; WebBrowser;"},
		{"sin .desktop", "printf 'fantasma.desktop\\n'", "", ""},
		{"sin aplicación", "", "", ""},
		{"nombre inseguro", "printf -- '-x.desktop\\n'", "", ""},
		{"sin extensión", "printf 'imv\\n'", "imv", "Graphics;"},
	}
	for _, c := range cases {
		dir, log := isolated(t)
		appsDir(t, c.file, c.categories)
		fakeBin(t, dir, "xdg-mime", c.query)
		fakeBin(t, dir, "gtk-launch", "")
		if err := OpenAsImage(context.Background(), "/tmp/logo.svg"); !errors.Is(err, ErrNoImageApp) {
			t.Fatalf("%s: err = %v", c.name, err)
		}
		if strings.Contains(readLog(t, log), "gtk-launch") {
			t.Fatalf("%s: no debería lanzar nada", c.name)
		}
	}
}

func TestOpenAsImageDataDirs(t *testing.T) {
	// $XDG_DATA_HOME tiene precedencia: un navegador ahí oculta el visor de
	// $XDG_DATA_DIRS con el mismo nombre.
	dir, _ := isolated(t)
	appsDir(t, "visor.desktop", "WebBrowser;")
	sys := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sys, "applications"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, "applications", "visor.desktop"), []byte("[Desktop Entry]\nCategories=Graphics;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_DIRS", "relativa:"+sys)
	fakeBin(t, dir, "xdg-mime", "printf 'visor.desktop\\n'")
	fakeBin(t, dir, "gtk-launch", "")
	if err := OpenAsImage(context.Background(), "/tmp/logo.svg"); !errors.Is(err, ErrNoImageApp) {
		t.Fatalf("err = %v", err)
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if err := OpenAsImage(context.Background(), "/tmp/logo.svg"); err != nil {
		t.Fatalf("desde XDG_DATA_DIRS: %v", err)
	}
}

func TestOpenAsTextRejectsBrowser(t *testing.T) {
	// Un navegador como aplicación de text/plain interpretaría un HTML o un
	// SVG: «Abrir como texto» no lo lanza.
	for _, c := range []struct{ app, categories string }{
		{"chrome.desktop", "Network;WebBrowser;"},
		{"fantasma.desktop", ""},
	} {
		dir, log := isolated(t)
		appsDir(t, map[bool]string{true: c.app, false: ""}[c.categories != ""], c.categories)
		fakeBin(t, dir, "xdg-mime", "printf '"+c.app+"\\n'")
		fakeBin(t, dir, "gtk-launch", "")
		if err := OpenAsText(context.Background(), "/tmp/index.html"); !errors.Is(err, ErrNoTextApp) {
			t.Fatalf("%s: err = %v", c.app, err)
		}
		if strings.Contains(readLog(t, log), "gtk-launch") {
			t.Fatalf("%s: lanzó la aplicación", c.app)
		}
	}
}

func TestOpenAsImageCategoriesRepetida(t *testing.T) {
	// GLib lee la última Categories de un .desktop inválido: yoby no lo usa.
	dir, log := isolated(t)
	apps := filepath.Join(os.Getenv("XDG_DATA_HOME"), "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[Desktop Entry]\nCategories=Utility;\nCategories=Network;WebBrowser;\n"
	if err := os.WriteFile(filepath.Join(apps, "navegador.desktop"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeBin(t, dir, "xdg-mime", "printf 'navegador.desktop\\n'")
	fakeBin(t, dir, "gtk-launch", "")
	if err := OpenAsImage(context.Background(), "/tmp/logo.svg"); !errors.Is(err, ErrNoImageApp) {
		t.Fatalf("imagen: %v", err)
	}
	if err := OpenAsText(context.Background(), "/tmp/logo.svg"); !errors.Is(err, ErrNoTextApp) {
		t.Fatalf("texto: %v", err)
	}
	if strings.Contains(readLog(t, log), "gtk-launch") {
		t.Fatal("lanzó la aplicación")
	}
}
