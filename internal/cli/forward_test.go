package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/commands"
)

// forwardApp arma la App con manejadores de forward falsos.
func forwardApp(t *testing.T, h forwardHandlers) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := NewApp(&stdout, &stderr, "dev")
	orig, _, err := app.root.Find([]string{"forward"})
	if err != nil || orig.Name() != "forward" {
		t.Fatalf("forward no está registrado: %v", err)
	}
	app.root.RemoveCommand(orig)
	app.root.AddCommand(app.newForwardCmd(h))
	return app, &stdout, &stderr
}

var twoPorts = commands.ForwardResult{Workspace: "api-fix", Ports: []commands.ForwardedPort{
	{Port: 5173, Local: 5174, Changed: true, Bridge: true},
	{Port: 8000, Local: 8000},
}}

func TestForwardCLIListo(t *testing.T) {
	for _, mode := range []string{"texto", "JSON"} {
		t.Run(mode, func(t *testing.T) {
			var stdoutAtReady string
			var gotOpts commands.ForwardOptions
			var stdout *bytes.Buffer
			app, stdout, stderr := forwardApp(t, forwardHandlers{
				forward: func(_ context.Context, opts commands.ForwardOptions, onReady func(commands.ForwardResult), onEvent func(commands.ForwardEvent)) error {
					gotOpts = opts
					onEvent(commands.ForwardEvent{Code: "forward.port_changed", Port: 5173, Message: "el puerto 5173 quedó en 127.0.0.1:5174: un callback de OAuth atado al puerto 5173 puede fallar"})
					// Nada en la salida antes de estar listo.
					stdoutAtReady = stdout.String()
					onReady(twoPorts)
					onEvent(commands.ForwardEvent{Code: "forward.not_listening", Port: 8000, Message: "nada escucha en el puerto 8000"})
					return nil
				},
			})
			args := []string{"forward", "--workspace", "api-fix", "5173", "8000"}
			if mode == "JSON" {
				args = append(args, "--json")
			}
			if code := app.Execute(args); code != ExitOK {
				t.Fatalf("código = %d, stderr = %q", code, stderr.String())
			}
			if gotOpts.Workspace != "api-fix" || strings.Join(gotOpts.Ports, ",") != "5173,8000" {
				t.Fatalf("opciones = %+v", gotOpts)
			}
			if stdoutAtReady != "" {
				t.Fatalf("salida antes de estar listo: %q", stdoutAtReady)
			}
			// Los avisos, en texto por la salida de errores, en los dos modos.
			if !strings.Contains(stderr.String(), "OAuth") || !strings.Contains(stderr.String(), "nada escucha en el puerto 8000") {
				t.Fatalf("stderr = %q", stderr.String())
			}
			out := stdout.String()
			if mode == "texto" {
				for _, s := range []string{"5173 → 127.0.0.1:5174 (con puente, puerto local cambiado)", "8000 → 127.0.0.1:8000", "Ctrl+C"} {
					if !strings.Contains(out, s) {
						t.Fatalf("texto sin %q:\n%s", s, out)
					}
				}
				return
			}
			// Una sola línea JSON.
			if strings.Count(out, "\n") != 1 {
				t.Fatalf("JSON en %d líneas: %q", strings.Count(out, "\n"), out)
			}
			want := `{"workspace":"api-fix","ports":[{"port":5173,"local":5174,"changed":true,"bridge":true},{"port":8000,"local":8000,"changed":false,"bridge":false}]}` + "\n"
			if out != want {
				t.Fatalf("JSON = %s\nquería %s", out, want)
			}
		})
	}
}

func TestForwardCLIFallaAntesDeListo(t *testing.T) {
	app, stdout, stderr := forwardApp(t, forwardHandlers{
		forward: func(_ context.Context, _ commands.ForwardOptions, _ func(commands.ForwardResult), onEvent func(commands.ForwardEvent)) error {
			onEvent(commands.ForwardEvent{Code: "forward.not_listening", Message: "nada escucha en el puerto 8001"})
			return commands.NewError(commands.CategoryGeneral, "target.ssh_failed", "falló el reenvío de puertos")
		},
	})
	if code := app.Execute([]string{"forward", "--json", "--workspace", "api-fix", "8000", "8001"}); code != ExitError {
		t.Fatalf("código = %d", code)
	}
	// Solo el error, sin línea de listo.
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if strings.Count(stdout.String(), "\n") != 1 || json.Unmarshal(stdout.Bytes(), &env) != nil || env.Error.Code != "target.ssh_failed" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "8001") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestForwardCLIPuertoInvalido(t *testing.T) {
	// Con los casos de uso reales: el puerto se valida antes del catálogo.
	app, _, stderr := forwardApp(t, defaultForwardHandlers())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, p := range []string{"70000", "abc"} {
		stderr.Reset()
		if code := app.Execute([]string{"forward", "--workspace", "api-fix", p}); code != ExitUsage {
			t.Fatalf("%s: código = %d, stderr = %q", p, code, stderr.String())
		}
	}
	// Un negativo es un puerto inválido; un flag desconocido, un error de uso.
	for arg, code := range map[string]string{"-1": "forward.invalid_port", "-1:3000": "forward.invalid_port", "--nope": "cli.usage", "-x": "cli.usage", "-1x": "cli.usage"} {
		app, stdout, _ := forwardApp(t, defaultForwardHandlers())
		if got := app.Execute([]string{"forward", "--json", "--workspace", "api-fix", arg}); got != ExitUsage {
			t.Fatalf("%s: código = %d", arg, got)
		}
		if !strings.Contains(stdout.String(), `"code":"`+code+`"`) {
			t.Fatalf("%s: salida = %s", arg, stdout.String())
		}
	}
}

func TestForwardCLIList(t *testing.T) {
	res := commands.ForwardListResult{Workspace: "api-fix", Ports: []commands.ListenedPort{
		{Port: 5173, Scope: "localhost", Listening: true, Reachable: true, Forward: &commands.LiveForward{Port: 5173, Local: 5174, State: "retrying"}},
		{Port: 8000, Scope: "all", Listening: true, Reachable: true, Config: commands.PortConfig{Label: "api", OnAppear: "notify", OnAppearFrom: "workspace"}},
		{Port: 9000, Scope: "other", Listening: true},
		{Port: 3000, Scope: "none", Config: commands.PortConfig{Declared: true, InWorkspace: true, Local: 3100, OnAppear: "open"}},
	}}
	var gotWs string
	h := forwardHandlers{
		forward: func(context.Context, commands.ForwardOptions, func(commands.ForwardResult), func(commands.ForwardEvent)) error {
			t.Fatal("--list no reenvía")
			return nil
		},
		list: func(_ context.Context, ws string) (commands.ForwardListResult, error) {
			gotWs = ws
			return res, nil
		},
	}
	app, stdout, _ := forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--list", "--workspace", "api-fix"}); code != ExitOK || gotWs != "api-fix" {
		t.Fatalf("código = %d, workspace = %q", code, gotWs)
	}
	for _, s := range []string{"5173\tsolo localhost (con puente)\treenviado a 127.0.0.1:5174, reintentando", "8000 (api)\ttodas las interfaces\t(al aparecer: notify)", "9000\totra dirección (forward no la alcanza)", "3000\tno escucha\tdefinido, sin reenviar\t(local fijo 3100, al aparecer: open)"} {
		if !strings.Contains(stdout.String(), s) {
			t.Fatalf("texto sin %q:\n%s", s, stdout.String())
		}
	}

	app, stdout, _ = forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--list", "--json"}); code != ExitOK {
		t.Fatalf("código = %d", code)
	}
	want := `{"workspace":"api-fix","ports":[{"port":5173,"scope":"localhost","listening":true,"reachable":true,"config":{"on_appear":""},"forward":{"port":5173,"local":5174,"pid":0,"state":"retrying"}},` +
		`{"port":8000,"scope":"all","listening":true,"reachable":true,"config":{"label":"api","on_appear":"notify","on_appear_from":"workspace"}},{"port":9000,"scope":"other","listening":true,"reachable":false,"config":{"on_appear":""}},` +
		`{"port":3000,"scope":"none","listening":false,"reachable":false,"config":{"local":3100,"on_appear":"open","declared":true,"in_workspace":true}}]}` + "\n"
	if stdout.String() != want {
		t.Fatalf("JSON = %s", stdout.String())
	}

	app, _, _ = forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--list", "8000"}); code != ExitUsage {
		t.Fatalf("--list con puertos: código = %d", code)
	}
}

func TestForwardCLIWindow(t *testing.T) {
	t.Run("abre la pestaña y termina", func(t *testing.T) {
		var got commands.ForwardOptions
		app, stdout, stderr := forwardApp(t, forwardHandlers{
			window: func(_ context.Context, opts commands.ForwardOptions) (commands.ForwardWindowResult, error) {
				got = opts
				return commands.ForwardWindowResult{Workspace: "api-fix", Ports: opts.Ports, Terminal: "kitty", Place: commands.ForwardInTab}, nil
			},
		})
		if code := app.Execute([]string{"forward", "--window", "--workspace", "api-fix", "5173"}); code != ExitOK {
			t.Fatalf("código = %d, stderr = %q", code, stderr.String())
		}
		if got.Workspace != "api-fix" || strings.Join(got.Ports, ",") != "5173" || !strings.Contains(stdout.String(), "un panel de la pestaña de reenvíos de la ventana de api-fix") {
			t.Fatalf("opciones = %+v, salida = %q", got, stdout.String())
		}
	})

	t.Run("con --list o --json es uso inválido", func(t *testing.T) {
		for _, args := range [][]string{{"--list"}, {"--json"}} {
			called := false
			app, stdout, stderr := forwardApp(t, forwardHandlers{
				window: func(context.Context, commands.ForwardOptions) (commands.ForwardWindowResult, error) {
					called = true
					return commands.ForwardWindowResult{}, nil
				},
			})
			full := append([]string{"forward", "--window", "--workspace", "api-fix"}, args...)
			if code := app.Execute(full); code != ExitUsage || called {
				t.Fatalf("%v: código = %d, llamado = %v", args, code, called)
			}
			if !strings.Contains(stdout.String()+stderr.String(), "--window") {
				t.Fatalf("%v: salida = %q %q", args, stdout.String(), stderr.String())
			}
		}
	})

	t.Run("puerto inválido sin lanzar nada", func(t *testing.T) {
		app, _, _ := forwardApp(t, defaultForwardHandlers())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		if code := app.Execute([]string{"forward", "--window", "--workspace", "api-fix", "70000"}); code != ExitUsage {
			t.Fatalf("código = %d", code)
		}
	})
}

func TestForwardCLIKeep(t *testing.T) {
	t.Run("cada caída se muestra y se repite", func(t *testing.T) {
		var got commands.ForwardOptions
		app, _, stderr := forwardApp(t, forwardHandlers{
			keep: func(_ context.Context, o commands.ForwardOptions, _ func(commands.ForwardResult), _ func(commands.ForwardEvent), onRetry func(error, time.Duration)) error {
				got = o
				onRetry(commands.NewError(commands.CategoryGeneral, "workspace.not_running", "el contenedor de api-fix no está en marcha y listo"), 5*time.Second)
				return nil
			},
		})
		if code := app.Execute([]string{"forward", "--keep", "--workspace", "api-fix", "5173"}); code != ExitOK {
			t.Fatalf("código = %d", code)
		}
		if got.Workspace != "api-fix" || !slices.Equal(got.Ports, []string{"5173"}) {
			t.Fatalf("opciones = %+v", got)
		}
		if !strings.Contains(stderr.String(), "no está en marcha y listo") || !strings.Contains(stderr.String(), "Se vuelve a intentar en 5 s") {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("un error que no se repite termina con él", func(t *testing.T) {
		app, _, _ := forwardApp(t, forwardHandlers{
			keep: func(context.Context, commands.ForwardOptions, func(commands.ForwardResult), func(commands.ForwardEvent), func(error, time.Duration)) error {
				return commands.NewError(commands.CategoryGeneral, "workspace.not_found", "no existe")
			},
		})
		if code := app.Execute([]string{"forward", "--keep", "--workspace", "nada", "5173"}); code != ExitError {
			t.Fatalf("código = %d", code)
		}
	})

	t.Run("es una flag oculta", func(t *testing.T) {
		app, stdout, _ := forwardApp(t, forwardHandlers{})
		_ = app.Execute([]string{"forward", "--help"})
		if strings.Contains(stdout.String(), "--keep") || strings.Contains(stdout.String(), "hold-on-error") || !strings.Contains(stdout.String(), "--window") {
			t.Fatalf("ayuda = %s", stdout.String())
		}
	})
}

func TestForwardCLIStopOpen(t *testing.T) {
	var got []string
	h := forwardHandlers{
		stop: func(_ context.Context, o commands.ForwardTargetOptions) (commands.ForwardStopResult, error) {
			got = append(got, "stop "+o.Workspace+" "+o.Port)
			return commands.ForwardStopResult{Workspace: o.Workspace, Port: 5173, Local: 5174}, nil
		},
		open: func(_ context.Context, o commands.ForwardTargetOptions) (commands.ForwardOpenResult, error) {
			got = append(got, "open "+o.Workspace+" "+o.Port)
			return commands.ForwardOpenResult{Workspace: o.Workspace, Port: 5173, URL: "http://127.0.0.1:5174"}, nil
		},
	}
	app, stdout, _ := forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--stop", "--workspace", "api-fix", "5173"}); code != ExitOK || !strings.Contains(stdout.String(), "terminado") {
		t.Fatalf("código = %d, salida = %q", code, stdout.String())
	}
	app, stdout, _ = forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--open", "--workspace", "api-fix", "5173"}); code != ExitOK || !strings.Contains(stdout.String(), "http://127.0.0.1:5174") {
		t.Fatalf("código = %d, salida = %q", code, stdout.String())
	}
	if !slices.Equal(got, []string{"stop api-fix 5173", "open api-fix 5173"}) {
		t.Fatalf("llamadas = %v", got)
	}
	for _, args := range [][]string{{"--stop"}, {"--stop", "1", "2"}, {"--stop", "--open", "1"}, {"--stop", "--window", "1"}} {
		app, _, _ := forwardApp(t, h)
		if code := app.Execute(append([]string{"forward"}, args...)); code != ExitUsage {
			t.Fatalf("%v: código = %d", args, code)
		}
	}
}

// Un servicio (ADR-0049): sus argumentos llegan tal cual, y la salida lo
// nombra.
func TestForwardCLIService(t *testing.T) {
	var got commands.ForwardOptions
	app, stdout, stderr := forwardApp(t, forwardHandlers{
		forward: func(_ context.Context, opts commands.ForwardOptions, onReady func(commands.ForwardResult), _ func(commands.ForwardEvent)) error {
			got = opts
			onReady(commands.ForwardResult{Workspace: "api-fix", Ports: []commands.ForwardedPort{{Service: "postgres", Port: 5432, Local: 15432}}})
			return nil
		},
	})
	if code := app.Execute([]string{"forward", "--workspace", "api-fix", "postgres:5432:15432"}); code != ExitOK {
		t.Fatalf("código = %d, stderr = %q", code, stderr)
	}
	if !slices.Equal(got.Ports, []string{"postgres:5432:15432"}) || !strings.Contains(stdout.String(), "postgres:5432 → 127.0.0.1:15432") {
		t.Fatalf("opciones = %+v, salida = %q", got, stdout)
	}
	stdout.Reset()
	if code := app.Execute([]string{"forward", "--workspace", "api-fix", "postgres:5432", "--json"}); code != ExitOK || !strings.Contains(stdout.String(), `"service":"postgres"`) {
		t.Fatalf("JSON = %q", stdout)
	}
}
