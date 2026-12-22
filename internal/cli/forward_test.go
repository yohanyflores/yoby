package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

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
		{Port: 5173, Scope: "localhost", Reachable: true},
		{Port: 8000, Scope: "all", Reachable: true},
		{Port: 9000, Scope: "other"},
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
	for _, s := range []string{"5173\tsolo localhost (con puente)", "8000\ttodas las interfaces", "9000\totra dirección (forward no la alcanza)"} {
		if !strings.Contains(stdout.String(), s) {
			t.Fatalf("texto sin %q:\n%s", s, stdout.String())
		}
	}

	app, stdout, _ = forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--list", "--json"}); code != ExitOK {
		t.Fatalf("código = %d", code)
	}
	want := `{"workspace":"api-fix","ports":[{"port":5173,"scope":"localhost","reachable":true},{"port":8000,"scope":"all","reachable":true},{"port":9000,"scope":"other","reachable":false}]}` + "\n"
	if stdout.String() != want {
		t.Fatalf("JSON = %s", stdout.String())
	}

	app, _, _ = forwardApp(t, h)
	if code := app.Execute([]string{"forward", "--list", "8000"}); code != ExitUsage {
		t.Fatalf("--list con puertos: código = %d", code)
	}
}
