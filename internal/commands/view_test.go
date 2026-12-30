package commands

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// viewFixture es pointedFixture con un zellij que crea paneles y pestañas:
// cada panel nuevo queda en list-panes salvo con dies.
type viewFixture struct {
	*pointedFixture
	created [][]string
	// reply es lo que responde zellij al crear ("": terminal_7 o 2).
	reply string
	// dies hace que el panel nuevo no aparezca en list-panes.
	dies bool
}

func newViewFixture(t *testing.T, remote bool) *viewFixture {
	t.Helper()
	vf := &viewFixture{pointedFixture: newPointedFixture(t, remote)}
	vf.panes[0]["pane_cwd"] = "/workspace/repositories/api"
	vf.files["/workspace/repositories/api/internal/x.go"] = "package x\n"
	vf.zellij = func(args []string) (string, error) {
		i := slices.Index(args, "action")
		if i < 0 || i+1 >= len(args) {
			return "", nil
		}
		switch args[i+1] {
		case "new-pane":
			vf.created = append(vf.created, args[i+1:])
			reply := vf.reply
			if reply == "" {
				reply = "terminal_7"
			}
			if !vf.dies {
				vf.panes = append(vf.panes, map[string]any{"id": 7, "is_plugin": false, "tab_id": 0, "pane_cwd": "/workspace"})
			}
			return reply + "\n", nil
		case "new-tab":
			vf.created = append(vf.created, args[i+1:])
			reply := vf.reply
			if reply == "" {
				reply = "2"
			}
			// La pestaña nueva trae sus plugins; el terminal, salvo con dies.
			vf.panes = append(vf.panes, map[string]any{"id": 9, "is_plugin": true, "tab_id": 2})
			if !vf.dies {
				vf.panes = append(vf.panes, map[string]any{"id": 8, "is_plugin": false, "tab_id": 2, "pane_cwd": "/workspace"})
			}
			return reply + "\n", nil
		}
		return "", nil
	}
	return vf
}

func (vf *viewFixture) view(opts ViewOptions) (ViewResult, error) {
	if opts.Workspace == "" && vf.env["YOBY_WORKSPACE"] == "" {
		opts.Workspace = vf.ws
	}
	return viewAt(context.Background(), vf.fx.catalogDir, vf.fx.localFile, opts, vf.deps)
}

// wantCommand es el comando fijo con la línea, la ruta y su carpeta.
func wantCommand(line, file, dir string) []string {
	return []string{"mise", "--cd", "/workspace", "exec", "--", "sh", "-c", viewOpenScript, "sh", line, file, dir}
}

func TestViewLugares(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		const file = "/workspace/repositories/api/internal/x.go"
		cmd := wantCommand("42", file, "/workspace/repositories/api/internal")
		cases := map[string][]string{
			"floating": append([]string{"new-pane", "--floating", "--name=x.go", "--close-on-exit", "--"}, cmd...),
			"right":    append([]string{"new-pane", "--direction", "right", "--name=x.go", "--close-on-exit", "--"}, cmd...),
			"down":     append([]string{"new-pane", "--direction", "down", "--name=x.go", "--close-on-exit", "--"}, cmd...),
			"tab":      append([]string{"new-tab", "--name=x.go", "--close-on-exit", "--"}, cmd...),
		}
		for in, want := range cases {
			vf := newViewFixture(t, remote)
			res, err := vf.view(ViewOptions{Path: "internal/x.go:42", In: in})
			if err != nil {
				t.Fatalf("%s: %v", in, err)
			}
			if len(vf.created) != 1 || !slices.Equal(vf.created[0], want) {
				t.Fatalf("%s: zellij %q", in, vf.created)
			}
			if res.Path != file || res.Line != 42 || res.In != in {
				t.Fatalf("%s: res %+v", in, res)
			}
			wantPane := "terminal_7"
			if in == "tab" {
				wantPane = "2"
			}
			if res.Pane != wantPane {
				t.Fatalf("%s: panel %q", in, res.Pane)
			}
			for _, e := range vf.execs {
				if slices.Contains(e, "focus-pane-id") {
					t.Fatalf("%s: reenfocó: %q", in, e)
				}
			}
			// La sesión del workspace, como el usuario del contenedor.
			for _, e := range vf.execs {
				if e[3] == "zellij" && (e[1] != workspace.ContainerRemoteUser || !slices.Equal(e[4:6], []string{"--session", vf.ws})) {
					t.Fatalf("%s: zellij con %q", in, e)
				}
			}
		}
	})
}

func TestViewSinLineaAbreEnLaPrimera(t *testing.T) {
	vf := newViewFixture(t, false)
	res, err := vf.view(ViewOptions{Path: "internal/x.go"})
	if err != nil || res.Line != 0 {
		t.Fatalf("res %+v, %v", res, err)
	}
	if got := vf.created[0][len(vf.created[0])-3:]; !slices.Equal(got, []string{"1", "/workspace/repositories/api/internal/x.go", "/workspace/repositories/api/internal"}) {
		t.Fatalf("argumentos: %q", got)
	}
}

func TestViewLugarConfigurado(t *testing.T) {
	vf := newViewFixture(t, false)
	writeFixture(t, vf.fx.localFile, "this_target = \"laptop\"\n\n[interaction]\nopen_in = \"down\"\n", 0o644)
	res, err := vf.view(ViewOptions{Path: "internal/x.go"})
	if err != nil || res.In != "down" || !slices.Contains(vf.created[0], "down") {
		t.Fatalf("general: %+v, %v, %q", res, err, vf.created)
	}
	writeFixture(t, vf.fx.localFile, "this_target = \"laptop\"\n\n[interaction]\nopen_in = \"down\"\n\n[interaction.workspaces.api-fix]\nopen_in = \"tab\"\n", 0o644)
	res, err = vf.view(ViewOptions{Path: "internal/x.go"})
	if err != nil || res.In != "tab" || vf.created[1][0] != "new-tab" {
		t.Fatalf("del workspace: %+v, %v, %q", res, err, vf.created)
	}
	// --in gana a la configuración.
	res, err = vf.view(ViewOptions{Path: "internal/x.go", In: "right"})
	if err != nil || res.In != "right" {
		t.Fatalf("--in: %+v, %v", res, err)
	}
	_, err = vf.view(ViewOptions{Path: "internal/x.go", In: "izquierda"})
	requireCode(t, err, "usage.invalid_flag", CategoryUsage)
}

func TestViewSinCliente(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		for name, clients := range map[string]string{
			"cero":       "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n",
			"dos":        oneClient + "5          terminal_1     N/A\n",
			"sin sesión": "missing",
		} {
			vf := newViewFixture(t, remote)
			vf.clients = clients
			_, err := vf.view(ViewOptions{Path: "internal/x.go"})
			requireCode(t, err, "view.no_client", CategoryGeneral)
			if len(vf.created) != 0 {
				t.Fatalf("%s: creó un panel", name)
			}
		}
	})
}

func TestViewErrores(t *testing.T) {
	t.Run("lane", func(t *testing.T) {
		vf := newViewFixture(t, false)
		vf.env["YOBY_LANE"] = "fix-1"
		_, err := vf.view(ViewOptions{Path: "internal/x.go"})
		requireCode(t, err, "view.lane_unsupported", CategoryGeneral)
		if len(vf.execs) != 0 {
			t.Fatalf("se conectó: %q", vf.execs)
		}
	})
	t.Run("tab de un worktree", func(t *testing.T) {
		vf := newViewFixture(t, false)
		vf.deps.worktreeTab = func(context.Context, string) bool { return true }
		_, err := vf.view(ViewOptions{Path: "internal/x.go"})
		requireCode(t, err, "view.lane_unsupported", CategoryGeneral)
		if len(vf.execs) != 0 {
			t.Fatalf("se conectó: %q", vf.execs)
		}
	})
	t.Run("binario", func(t *testing.T) {
		vf := newViewFixture(t, false)
		vf.files["/workspace/repositories/api/out/diagrama.png"] = "\x89PNG\r\n\x1a\n\x00\x00"
		_, err := vf.view(ViewOptions{Path: "out/diagrama.png"})
		requireCode(t, err, "view.binary", CategoryGeneral)
		if !strings.Contains(err.Error(), "yoby receive --downloads") || len(vf.created) != 0 {
			t.Fatalf("err %v, creados %q", err, vf.created)
		}
	})
	t.Run("ocupado", func(t *testing.T) {
		vf := newViewFixture(t, false)
		release, err := vf.deps.open.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = vf.view(ViewOptions{Path: "internal/x.go"})
		requireCode(t, err, "workspace.busy", CategoryGeneral)
	})
	t.Run("ruta que no existe", func(t *testing.T) {
		vf := newViewFixture(t, false)
		_, err := vf.view(ViewOptions{Path: "no/existe.go"})
		requireCode(t, err, "path.not_found", CategoryGeneral)
	})
}

func TestViewEditorQueNoAbre(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		t.Run("el editor no existe", func(t *testing.T) {
			vf := newViewFixture(t, remote)
			vf.mise = func([]string) (string, error) {
				return "missing editor-no-instalado\n", nil
			}
			_, err := vf.view(ViewOptions{Path: "internal/x.go"})
			requireCode(t, err, "view.failed", CategoryGeneral)
			if !strings.Contains(err.Error(), "editor-no-instalado") || len(vf.created) != 0 {
				t.Fatalf("err %v, creados %q", err, vf.created)
			}
		})
		t.Run("mise falla", func(t *testing.T) {
			vf := newViewFixture(t, remote)
			vf.mise = func([]string) (string, error) { return "", &local.CommandError{Op: "docker exec", ExitCode: 127} }
			_, err := vf.view(ViewOptions{Path: "internal/x.go"})
			requireCode(t, err, "view.failed", CategoryGeneral)
			if len(vf.created) != 0 {
				t.Fatalf("creó un panel: %q", vf.created)
			}
		})
		t.Run("zellij no devuelve un id", func(t *testing.T) {
			for _, in := range []string{"floating", "tab"} {
				vf := newViewFixture(t, remote)
				vf.reply = " "
				_, err := vf.view(ViewOptions{Path: "internal/x.go", In: in})
				requireCode(t, err, "view.failed", CategoryGeneral)
			}
		})
		t.Run("el panel ya no está tras la espera", func(t *testing.T) {
			for _, in := range []string{"floating", "right", "tab"} {
				vf := newViewFixture(t, remote)
				vf.dies = true
				slept := false
				vf.deps.sleep = func(d time.Duration) { slept = d > 0 }
				_, err := vf.view(ViewOptions{Path: "internal/x.go", In: in})
				requireCode(t, err, "view.failed", CategoryGeneral)
				if !slept {
					t.Fatalf("%s: no esperó antes de comprobar", in)
				}
			}
		})
	})
	// La comprobación del editor usa el entorno de mise de /workspace.
	vf := newViewFixture(t, false)
	var got []string
	vf.mise = func(args []string) (string, error) { got = args; return "ok nvim\n", nil }
	if _, err := vf.view(ViewOptions{Path: "internal/x.go"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"mise", "--cd", "/workspace", "exec", "--", "sh", "-c", viewEditorScript}) {
		t.Fatalf("comprobación del editor: %q", got)
	}
}

func TestViewDesdeElPortapapeles(t *testing.T) {
	t.Run("ruta válida con salto final", func(t *testing.T) {
		vf := newViewFixture(t, false)
		vf.cb.types = []string{"text/plain"}
		vf.cb.data = map[string][]byte{"text/plain": []byte("internal/x.go:3\n")}
		res, err := vf.view(ViewOptions{FromClipboard: true})
		if err != nil || res.Path != "/workspace/repositories/api/internal/x.go" || res.Line != 3 {
			t.Fatalf("res %+v, %v", res, err)
		}
	})
	t.Run("texto inválido sin conectarse", func(t *testing.T) {
		vf := newViewFixture(t, false)
		vf.cb.types = []string{"text/plain"}
		vf.cb.data = map[string][]byte{"text/plain": []byte("hunter2")}
		_, err := vf.view(ViewOptions{FromClipboard: true})
		requireCode(t, err, "path.invalid", CategoryGeneral)
		if strings.Contains(err.Error(), "hunter2") || len(vf.execs) != 0 {
			t.Fatalf("err %v, execs %q", err, vf.execs)
		}
	})
	t.Run("vacío", func(t *testing.T) {
		vf := newViewFixture(t, false)
		_, err := vf.view(ViewOptions{FromClipboard: true})
		requireCode(t, err, "clipboard.empty", CategoryGeneral)
	})
}

func TestViewNotify(t *testing.T) {
	vf := newViewFixture(t, false)
	_, err := vf.view(ViewOptions{Path: "no/a&b<c>.go", Notify: true})
	requireCode(t, err, "path.not_found", CategoryGeneral)
	if len(vf.notified) != 1 || !strings.HasPrefix(vf.notified[0], "No se pudo abrir · api-fix|La ruta no/a&amp;b&lt;c&gt;.go no está en la carpeta del panel") ||
		!strings.Contains(vf.notified[0], "a&amp;b&lt;c&gt;.go") {
		t.Fatalf("notificación: %q", vf.notified)
	}
}
