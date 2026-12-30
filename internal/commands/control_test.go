package commands

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/local"
)

// controlWorld es una ventana de kitty de yoby de api-fix, de PID 4242, con
// un socket que responde, un kitty falso que lee sus tabs de un archivo y
// anota lo que se le pide, y un notify-send falso. Solo con comandos internos
// de la shell: el PATH queda aislado en la carpeta de los falsos.
type controlWorld struct {
	deps            controlDeps
	tabsFile, calls string
	lockBase        string
}

func newControlWorld(t *testing.T) *controlWorld {
	t.Helper()
	bin := t.TempDir()
	logs := t.TempDir()
	w := &controlWorld{
		tabsFile: filepath.Join(logs, "tabs.json"),
		calls:    filepath.Join(logs, "calls"),
		lockBase: filepath.Join(t.TempDir(), "yoby"),
	}
	// focus-tab por la marca del control falla, como el de verdad, si la
	// ventana no tiene ese tab.
	kitty := "#!/bin/sh\necho \"kitty $*\" >> " + w.calls + "\nread -r line < " + w.tabsFile + "\n" +
		"case \"$*\" in\n*' ls') echo \"$line\";;\n*yoby_tab\\$=^control\\$) case \"$line\" in *'\"control\"'*) ;; *) exit 1;; esac;;\nesac\nexit 0\n"
	notify := "#!/bin/sh\necho \"notify-send $*\" >> " + w.calls + "\n"
	for name, script := range map[string]string{"kitty": kitty, "notify-send": notify} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	if filepath.SplitList(os.Getenv("PATH"))[0] != bin || len(filepath.SplitList(os.Getenv("PATH"))) != 1 {
		t.Fatal("el PATH no quedó aislado")
	}

	runtime, err := os.MkdirTemp("", "rt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtime) })
	sockDir := filepath.Join(runtime, "yoby", "kitty")
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(sockDir, "api-fix-4242.sock"))
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	env := map[string]string{"YOBY_WORKSPACE": "api-fix", "XDG_RUNTIME_DIR": runtime}
	w.deps = defaultControlDeps()
	w.deps.getenv = func(k string) string { return env[k] }
	w.deps.ppid = func() int { return 4242 }
	w.deps.detectTerminals = func() local.InstalledTerminals {
		return local.InstalledTerminals{KittyPath: filepath.Join(bin, "kitty")}
	}
	w.deps.executable = func() (string, error) { return "/abs/yoby", nil }
	w.deps.controlRunning = func(ws string) (bool, error) {
		return local.ControlRunning(w.lockBase, os.Getuid(), ws)
	}
	return w
}

func (w *controlWorld) setTabs(t *testing.T, json string) {
	t.Helper()
	if err := os.WriteFile(w.tabsFile, []byte(json+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(w.calls)
}

func (w *controlWorld) log(t *testing.T) []string {
	t.Helper()
	data, _ := os.ReadFile(w.calls)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

const (
	controlTabJSON   = `{"is_active":%s,"windows":[{"user_vars":{"yoby_tab":"control"}}]}`
	workspaceTabJSON = `{"is_active":%s,"windows":[{"user_vars":{"yoby_tab":"workspace"}}]}`
)

func tabsJSON(tabs ...string) string {
	return `[{"tabs":[` + strings.Join(tabs, ",") + `]}]`
}

func tabJSON(format string, active bool) string {
	if active {
		return strings.Replace(format, "%s", "true", 1)
	}
	return strings.Replace(format, "%s", "false", 1)
}

func TestControlToggle(t *testing.T) {
	ctx := context.Background()
	w := newControlWorld(t)
	socket := "unix:" + filepath.Join(w.deps.getenv("XDG_RUNTIME_DIR"), "yoby", "kitty", "api-fix-4242.sock")

	t.Run("ir: desde el workspace enfoca el control", func(t *testing.T) {
		w.setTabs(t, tabsJSON(tabJSON(controlTabJSON, false), tabJSON(workspaceTabJSON, true)))
		res, err := controlToggleWith(ctx, w.deps)
		if err != nil || res.Action != ControlFocused || res.Workspace != "api-fix" {
			t.Fatalf("= %+v, %v", res, err)
		}
		if got := w.log(t); len(got) != 2 || got[1] != "kitty @ --to "+socket+" focus-tab --match var:^yoby_tab$=^control$" {
			t.Fatalf("llamadas = %q", got)
		}
	})

	t.Run("volver: desde el control vuelve al tab anterior", func(t *testing.T) {
		w.setTabs(t, tabsJSON(tabJSON(controlTabJSON, true), tabJSON(workspaceTabJSON, false)))
		res, err := controlToggleWith(ctx, w.deps)
		if err != nil || res.Action != ControlReturned {
			t.Fatalf("= %+v, %v", res, err)
		}
		if got := w.log(t); len(got) != 2 || got[1] != "kitty @ --to "+socket+" focus-tab --match recent:1" {
			t.Fatalf("llamadas = %q", got)
		}
	})

	t.Run("control cerrado: lo abre en un tab nuevo", func(t *testing.T) {
		w.setTabs(t, tabsJSON(tabJSON(workspaceTabJSON, true)))
		res, err := controlToggleWith(ctx, w.deps)
		if err != nil || res.Action != ControlOpened {
			t.Fatalf("= %+v, %v", res, err)
		}
		got := w.log(t)
		if len(got) != 3 || !strings.HasSuffix(got[1], "focus-tab --match var:^yoby_tab$=^control$") ||
			got[2] != "kitty @ --to "+socket+" launch --type=tab --tab-title ⚙️ control --var yoby_tab=control --env YOBY_WORKSPACE=api-fix /abs/yoby control api-fix" {
			t.Fatalf("llamadas = %q", got)
		}
		if res.Text() != "Control de api-fix abierto en un tab nuevo." {
			t.Errorf("Text() = %q", res.Text())
		}
	})

	t.Run("control en otra ventana: solo lo avisa", func(t *testing.T) {
		lock, err := local.AcquireControlLock(w.lockBase, os.Getuid(), "api-fix")
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Release()
		w.setTabs(t, tabsJSON(tabJSON(workspaceTabJSON, true)))
		res, err := controlToggleWith(ctx, w.deps)
		if err != nil || res.Action != ControlElsewhere {
			t.Fatalf("= %+v, %v", res, err)
		}
		got := w.log(t)
		if len(got) != 2 || got[1] != "notify-send --app-name=yoby -- Control · api-fix El control de api-fix está en otra ventana." {
			t.Fatalf("llamadas = %q", got)
		}
	})

	t.Run("no se puede saber si hay control: error sin abrir otro", func(t *testing.T) {
		deps := w.deps
		deps.controlRunning = func(string) (bool, error) { return false, errors.New("permission denied") }
		w.setTabs(t, tabsJSON(tabJSON(workspaceTabJSON, true)))
		_, err := controlToggleWith(ctx, deps)
		var ce *Error
		if !errors.As(err, &ce) || ce.Code != "control.toggle_failed" {
			t.Fatalf("err = %v", err)
		}
		for _, c := range w.log(t) {
			if strings.Contains(c, "launch") {
				t.Fatalf("abrió un control: %q", c)
			}
		}
	})
}

func TestControlToggleNoWindow(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		setup func(w *controlWorld, env map[string]string)
	}{
		{"sin YOBY_WORKSPACE", func(_ *controlWorld, env map[string]string) { delete(env, "YOBY_WORKSPACE") }},
		{"YOBY_WORKSPACE inválido", func(_ *controlWorld, env map[string]string) { env["YOBY_WORKSPACE"] = "../x" }},
		{"sin XDG_RUNTIME_DIR", func(_ *controlWorld, env map[string]string) { delete(env, "XDG_RUNTIME_DIR") }},
		{"otro proceso padre", func(w *controlWorld, _ map[string]string) { w.deps.ppid = func() int { return 1 } }},
		{"sin kitty", func(w *controlWorld, _ map[string]string) {
			w.deps.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{} }
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newControlWorld(t)
			env := map[string]string{"YOBY_WORKSPACE": "api-fix", "XDG_RUNTIME_DIR": w.deps.getenv("XDG_RUNTIME_DIR")}
			w.deps.getenv = func(k string) string { return env[k] }
			c.setup(w, env)
			w.setTabs(t, tabsJSON(tabJSON(workspaceTabJSON, true)))
			_, err := controlToggleWith(ctx, w.deps)
			var ce *Error
			if !errors.As(err, &ce) || ce.Code != "control.no_window" {
				t.Fatalf("err = %v, esperaba control.no_window", err)
			}
			// El error se notifica: el atajo corre sin terminal.
			got := w.log(t)
			if len(got) == 0 || !strings.HasPrefix(got[len(got)-1], "notify-send --app-name=yoby --urgency=critical -- No se pudo alternar el control") {
				t.Fatalf("llamadas = %q", got)
			}
			for _, l := range got {
				if strings.HasPrefix(l, "kitty") && !strings.HasSuffix(l, " ls") {
					t.Fatalf("no debía actuar sobre kitty: %q", got)
				}
			}
		})
	}
}

// Abrir el control: el workspace existe, la terminal es interactiva y de
// kitty, y no hay otro control vivo (ADR-0045).
func TestControlStart(t *testing.T) {
	fx := readyFixture(t)
	base := filepath.Join(t.TempDir(), "yoby")
	deps := func(env map[string]string, tty bool) controlStartDeps {
		return controlStartDeps{
			getenv:            func(k string) string { return env[k] },
			hasInteractiveTTY: func() bool { return tty },
			acquire: func(ws string) (interface{ Release() }, error) {
				return local.AcquireControlLock(base, os.Getuid(), ws)
			},
		}
	}
	kitty := map[string]string{"KITTY_WINDOW_ID": "1"}
	code := func(err error) string {
		var ce *Error
		if errors.As(err, &ce) {
			return ce.Code
		}
		return fmt.Sprint(err)
	}

	if _, err := controlStartAt(fx.catalogDir, "nada", deps(kitty, true)); code(err) != "workspace.not_found" {
		t.Fatalf("workspace que no existe = %v", err)
	}
	if _, err := controlStartAt(fx.catalogDir, "api-fix", deps(kitty, false)); code(err) != "terminal.required" {
		t.Fatalf("sin terminal = %v", err)
	}
	if _, err := controlStartAt(fx.catalogDir, "api-fix", deps(map[string]string{}, true)); code(err) != "control.kitty_required" {
		t.Fatalf("fuera de kitty = %v", err)
	}
	lease, err := controlStartAt(fx.catalogDir, "api-fix", deps(kitty, true))
	if err != nil || lease.Workspace != "api-fix" {
		t.Fatalf("primer control = %+v, %v", lease, err)
	}
	if _, err := controlStartAt(fx.catalogDir, "api-fix", deps(kitty, true)); code(err) != "control.already_running" {
		t.Fatalf("segundo control = %v", err)
	}
	if running, _ := local.ControlRunning(base, os.Getuid(), "api-fix"); !running {
		t.Fatal("el control tomado no cuenta como vivo")
	}
	lease.Release()
	if running, _ := local.ControlRunning(base, os.Getuid(), "api-fix"); running {
		t.Fatal("Release no soltó el candado")
	}
	lease, err = controlStartAt(fx.catalogDir, "api-fix", deps(kitty, true))
	if err != nil {
		t.Fatalf("tras soltarlo = %v", err)
	}
	lease.Release()
}
