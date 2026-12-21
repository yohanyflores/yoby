package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// pointedFixture es receiveFixture con un contenedor que entiende la sesión
// de zellij (list-clients, list-panes) y el script de las rutas señaladas.
type pointedFixture struct {
	*receiveFixture
	ws string
	// clients es la salida de list-clients ("missing": la sesión no existe).
	clients string
	// panes es la salida de list-panes -a -j.
	panes []map[string]any
	// zellij atiende las demás acciones de zellij (view); sin él, "".
	zellij func(args []string) (string, error)
	// mise atiende `mise …` (la comprobación del editor de view); sin él,
	// el editor es nvim y existe.
	mise  func(args []string) (string, error)
	execs [][]string
}

func newPointedFixture(t *testing.T, remote bool) *pointedFixture {
	t.Helper()
	pf := &pointedFixture{receiveFixture: newReceiveFixture(t), ws: "api-fix", clients: oneClient}
	// Dos repositorios, api y web.
	writeCatalog(t, pf.fx, map[string]string{"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n" +
		"[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nurl = \"git@github.com:org/web.git\"\n"})
	pf.panes = []map[string]any{{"id": 0, "is_plugin": false, "tab_id": 0, "pane_cwd": "/workspace"}}
	stat := pf.deps.open.dockerExec
	pf.deps.open.dockerExec = func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
		pf.execs = append(pf.execs, append([]string{container, user, workDir}, args...))
		switch {
		case len(args) > 4 && args[0] == "sh" && args[2] == pointedCheckScript:
			var out strings.Builder
			for _, p := range args[4:] {
				content, ok := pf.files[p]
				switch {
				case !ok:
					out.WriteString("-\n")
				case strings.Contains(content[:min(len(content), 8000)], "\x00"):
					out.WriteString("b\n")
				default:
					out.WriteString("f\n")
				}
			}
			return out.String(), nil
		case slices.Contains(args, "list-clients"):
			if pf.clients == "missing" {
				return "", &local.CommandError{Op: "docker exec", ExitCode: 1, Output: "Session not found"}
			}
			return pf.clients, nil
		case slices.Contains(args, "list-panes"):
			data, err := json.Marshal(pf.panes)
			return string(data), err
		case len(args) > 0 && args[0] == "mise":
			if pf.mise != nil {
				return pf.mise(args)
			}
			return "ok nvim\n", nil
		case len(args) > 0 && args[0] == "zellij":
			if pf.zellij != nil {
				return pf.zellij(args)
			}
			return "", nil
		}
		return stat(ctx, container, user, workDir, env, args...)
	}
	if remote {
		remoteReceiveFixture(t, pf.receiveFixture, &transferRunner{noise: loginNoise})
		pf.ws = "api-remoto"
	}
	return pf
}

// resolve abre la sesión de transferencia y resuelve raw, con la carpeta del
// panel si usePane.
func (pf *pointedFixture) resolve(t *testing.T, raw string, usePane bool) (pointedFile, error) {
	t.Helper()
	ctx := context.Background()
	cat, wsID, resolved, err := resolveTransferTarget(pf.fx.catalogDir, pf.fx.localFile, pf.ws)
	if err != nil {
		t.Fatal(err)
	}
	s, err := openTransferSession(ctx, pf.deps.open, cat, wsID, resolved, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cwd := ""
	if usePane {
		focus, err := observeFocus(ctx, s)
		if err != nil {
			return pointedFile{}, err
		}
		cwd = focus.Cwd
	}
	return resolvePointed(ctx, s, workspaceRepos(cat, wsID), raw, cwd, false)
}

// checkExecs son las llamadas al script de las rutas señaladas.
func (pf *pointedFixture) checkExecs() [][]string {
	var out [][]string
	for _, e := range pf.execs {
		if len(e) > 6 && e[3] == "sh" && e[5] == pointedCheckScript {
			out = append(out, e)
		}
	}
	return out
}

func forBothPorts(t *testing.T, f func(t *testing.T, remote bool)) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("remoto=%v", remote), func(t *testing.T) { f(t, remote) })
	}
}

func TestPointedRepositoriesConstant(t *testing.T) {
	if interaction.ContainerRepositories != workspace.ContainerRepositoriesDir {
		t.Fatalf("interaction.ContainerRepositories = %q, workspace = %q", interaction.ContainerRepositories, workspace.ContainerRepositoriesDir)
	}
}

func TestPointedCarpetaDelPanel(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		pf := newPointedFixture(t, remote)
		pf.panes[0]["pane_cwd"] = "/workspace/repositories/api"
		pf.files["/workspace/repositories/api/internal/x.go"] = "package x"
		got, err := pf.resolve(t, "internal/x.go", true)
		if err != nil || got.Path != "/workspace/repositories/api/internal/x.go" || got.Line != 0 || got.Binary {
			t.Fatalf("got %+v, %v", got, err)
		}

		// La carpeta del panel gana a dos repositorios con el mismo archivo.
		pf.files["/workspace/repositories/api/README.md"] = "api"
		pf.files["/workspace/repositories/web/README.md"] = "web"
		got, err = pf.resolve(t, "README.md", true)
		if err != nil || got.Path != "/workspace/repositories/api/README.md" {
			t.Fatalf("panel contra repositorios: %+v, %v", got, err)
		}

		// Todo va en una sola llamada, como el usuario del contenedor.
		for _, e := range pf.checkExecs() {
			if e[1] != workspace.ContainerRemoteUser || e[2] != interaction.ContainerWorkDir {
				t.Fatalf("comprobación con %q", e[:3])
			}
		}
		if n := len(pf.checkExecs()); n != 2 {
			t.Fatalf("se esperaba una comprobación por resolución, hubo %d", n)
		}
	})
}

func TestPointedEnUnRepositorio(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		pf := newPointedFixture(t, remote)
		// La carpeta del panel está fuera de los repositorios.
		pf.panes[0]["pane_cwd"] = "/tmp/otra"
		pf.files["/workspace/repositories/web/internal/x.go"] = "package x"
		got, err := pf.resolve(t, "internal/x.go", true)
		if err != nil || got.Path != "/workspace/repositories/web/internal/x.go" {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
}

func TestPointedAmbiguaYAusente(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		pf := newPointedFixture(t, remote)
		pf.files["/workspace/repositories/api/README.md"] = "api"
		pf.files["/workspace/repositories/web/README.md"] = "web"
		_, err := pf.resolve(t, "README.md", true)
		requireCode(t, err, "path.ambiguous", CategoryGeneral)
		for _, want := range []string{"/workspace/repositories/api/README.md", "/workspace/repositories/web/README.md"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("el mensaje no nombra %s: %v", want, err)
			}
		}
		_, err = pf.resolve(t, "no/existe.txt", true)
		requireCode(t, err, "path.not_found", CategoryGeneral)
	})
}

func TestPointedSufijoDeLinea(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		pf := newPointedFixture(t, remote)
		pf.panes[0]["pane_cwd"] = "/workspace/repositories/api"
		pf.files["/workspace/repositories/api/internal/x.go"] = "package x"
		got, err := pf.resolve(t, "internal/x.go:12:3", true)
		if err != nil || got.Path != "/workspace/repositories/api/internal/x.go" || got.Line != 12 {
			t.Fatalf("con sufijo: %+v, %v", got, err)
		}
		// El nombre completo con el sufijo gana.
		pf.files["/workspace/repositories/api/notas:12"] = "notas"
		pf.files["/workspace/repositories/api/notas"] = "otro"
		got, err = pf.resolve(t, "notas:12", true)
		if err != nil || got.Path != "/workspace/repositories/api/notas:12" || got.Line != 0 {
			t.Fatalf("nombre completo: %+v, %v", got, err)
		}
		// Una ruta absoluta, con sufijo.
		pf.files["/tmp/informe.txt"] = "texto"
		got, err = pf.resolve(t, "/tmp/informe.txt:7", false)
		if err != nil || got.Path != "/tmp/informe.txt" || got.Line != 7 {
			t.Fatalf("absoluta: %+v, %v", got, err)
		}
	})
}

func TestPointedBinario(t *testing.T) {
	pf := newPointedFixture(t, false)
	pf.files["/workspace/repositories/api/out/diagrama.png"] = "\x89PNG\r\n\x1a\n\x00\x00"
	got, err := pf.resolve(t, "/workspace/repositories/api/out/diagrama.png", false)
	if err != nil || !got.Binary {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestPointedPanelPorID(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		pf := newPointedFixture(t, remote)
		pf.clients = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n1          terminal_3     N/A\n"
		pf.panes = []map[string]any{
			{"id": 3, "is_plugin": true, "tab_id": 0, "pane_cwd": "/workspace/repositories/web"},
			{"id": 0, "is_plugin": false, "tab_id": 0, "pane_cwd": "/workspace/repositories/web"},
			{"id": 3, "is_plugin": false, "tab_id": 1, "pane_cwd": "/workspace/repositories/api"},
		}
		pf.files["/workspace/repositories/api/README.md"] = "api"
		pf.files["/workspace/repositories/web/README.md"] = "web"
		got, err := pf.resolve(t, "README.md", true)
		if err != nil || got.Path != "/workspace/repositories/api/README.md" {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
}

func TestPointedSinCliente(t *testing.T) {
	for name, clients := range map[string]string{
		"sin sesión":      "missing",
		"cero clientes":   "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n",
		"dos clientes":    oneClient + "5          terminal_1     N/A\n",
		"plugin con foco": "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n1          plugin_2     N/A\n",
	} {
		t.Run(name, func(t *testing.T) {
			pf := newPointedFixture(t, false)
			pf.clients = clients
			pf.panes[0]["pane_cwd"] = "/workspace/repositories/api"
			pf.files["/workspace/repositories/web/README.md"] = "web"
			// Sin la carpeta del panel, se busca en los repositorios.
			got, err := pf.resolve(t, "README.md", true)
			if err != nil || got.Path != "/workspace/repositories/web/README.md" {
				t.Fatalf("got %+v, %v", got, err)
			}
			for _, e := range pf.checkExecs() {
				if slices.Contains(e, "/workspace/repositories/api/README.md") && !slices.Contains(e, "/workspace/repositories/web/README.md") {
					t.Fatalf("usó la carpeta del panel: %q", e)
				}
			}
		})
	}
}

func TestPointedSinCarpetaDelPanel(t *testing.T) {
	// receive con una lane salta la carpeta del panel: sin cwd, solo los
	// repositorios, y nunca se pregunta por los clientes.
	pf := newPointedFixture(t, false)
	pf.files["/workspace/repositories/api/README.md"] = "api"
	got, err := pf.resolve(t, "README.md", false)
	if err != nil || got.Path != "/workspace/repositories/api/README.md" {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, e := range pf.execs {
		if slices.Contains(e, "list-clients") || slices.Contains(e, "list-panes") {
			t.Fatalf("preguntó por la sesión: %q", e)
		}
	}
}

func TestPointedRutasComoArgumentos(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		pf := newPointedFixture(t, remote)
		raw := "/workspace/repositories/api/a b $(touch x) `id`.txt"
		pf.files[raw] = "hola"
		got, err := pf.resolve(t, raw, false)
		if err != nil || got.Path != raw {
			t.Fatalf("got %+v, %v", got, err)
		}
		execs := pf.checkExecs()
		if len(execs) != 1 {
			t.Fatalf("comprobaciones: %q", execs)
		}
		e := execs[0]
		if e[5] != pointedCheckScript || !slices.Equal(e[6:], []string{"sh", raw}) {
			t.Fatalf("la ruta no llegó como argumento: %q", e)
		}
		if strings.Contains(pointedCheckScript, "touch") {
			t.Fatal("el script no es fijo")
		}
	})
}

// clipboardCase corre view o receive con --from-clipboard y --notify.
func clipboardCase(t *testing.T, cmd string, pf *pointedFixture) error {
	t.Helper()
	ctx := context.Background()
	if cmd == "view" {
		_, err := viewAt(ctx, pf.fx.catalogDir, pf.fx.localFile, ViewOptions{Workspace: pf.ws, FromClipboard: true, Notify: true}, pf.deps)
		return err
	}
	_, err := receiveAt(ctx, pf.fx.catalogDir, pf.fx.localFile, ReceiveOptions{Workspace: pf.ws, FromClipboard: true, Downloads: true, Notify: true}, pf.deps)
	return err
}

func TestPointedPortapapeles(t *testing.T) {
	for _, cmd := range []string{"view", "receive"} {
		t.Run(cmd+" texto inválido antes del catálogo", func(t *testing.T) {
			for _, text := range []string{"hunter2", "a/b\nc/d", "/tmp/\x1bx.txt", "dato/prueba\u2028otra/línea", "/" + strings.Repeat("a", interaction.MaxPointedBytes)} {
				pf := newPointedFixture(t, false)
				// Un catálogo roto: si se leyera, el error sería otro.
				writeFixture(t, pf.fx.catalogDir+"/yoby.toml", "format = [roto\n", 0o644)
				pf.cb.types = []string{"text/plain"}
				pf.cb.data = map[string][]byte{"text/plain": []byte(text)}
				err := clipboardCase(t, cmd, pf)
				requireCode(t, err, "path.invalid", CategoryGeneral)
				if len(pf.execs) != 0 {
					t.Fatalf("%.20q: se conectó", text)
				}
				shown := strings.TrimSpace(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\u2028' })[0])
				if strings.Contains(err.Error(), shown) {
					t.Fatalf("%.20q: el error repite el texto: %v", text, err)
				}
				if len(pf.notified) != 1 || !strings.HasPrefix(pf.notified[0], map[string]string{"view": "No se pudo abrir · " + pf.ws + "|", "receive": "No se pudo traer · " + pf.ws + "|"}[cmd]+"Lo copiado no parece una ruta") || strings.Contains(pf.notified[0], shown) {
					t.Fatalf("%.20q: notificación %q", text, pf.notified)
				}
			}
		})
		t.Run(cmd+" ruta válida con salto final", func(t *testing.T) {
			pf := newPointedFixture(t, false)
			pf.panes[0]["pane_cwd"] = "/workspace/repositories/api"
			pf.files["/workspace/repositories/api/internal/x.go"] = "package x\n"
			pf.cb.types = []string{"text/plain"}
			pf.cb.data = map[string][]byte{"text/plain": []byte("/workspace/repositories/api/internal/x.go\n")}
			if cmd == "view" {
				pf.zellij = func(args []string) (string, error) {
					if slices.Contains(args, "new-pane") {
						pf.panes = append(pf.panes, map[string]any{"id": 7, "is_plugin": false, "tab_id": 0})
						return "terminal_7\n", nil
					}
					return "", nil
				}
			} else {
				pf.deps.userHome = func() (string, error) { return t.TempDir(), nil }
				t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			}
			if err := clipboardCase(t, cmd, pf); err != nil {
				t.Fatal(err)
			}
			checks := pf.checkExecs()
			if len(checks) != 1 || !slices.Contains(checks[0], "/workspace/repositories/api/internal/x.go") {
				t.Fatalf("comprobación: %q", checks)
			}
		})
		t.Run(cmd+" ruta copiada que no existe, sin eco", func(t *testing.T) {
			pf := newPointedFixture(t, false)
			pf.panes[0]["pane_cwd"] = "/workspace/repositories/api"
			pf.cb.types = []string{"text/plain"}
			pf.cb.data = map[string][]byte{"text/plain": []byte("dato/prueba")}
			if cmd == "receive" {
				pf.deps.userHome = func() (string, error) { return t.TempDir(), nil }
				t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			}
			err := clipboardCase(t, cmd, pf)
			requireCode(t, err, "path.not_found", CategoryGeneral)
			if strings.Contains(err.Error(), "dato") || len(pf.notified) != 1 || strings.Contains(pf.notified[0], "dato") {
				t.Fatalf("repite lo copiado: %v, %q", err, pf.notified)
			}
		})
		t.Run(cmd+" vacío y sin portapapeles", func(t *testing.T) {
			pf := newPointedFixture(t, false)
			requireCode(t, clipboardCase(t, cmd, pf), "clipboard.empty", CategoryGeneral)
			pf.cb.types = []string{"text/plain"}
			pf.cb.data = map[string][]byte{"text/plain": {}}
			requireCode(t, clipboardCase(t, cmd, pf), "clipboard.empty", CategoryGeneral)
			pf.cb.types = []string{"image/png"}
			requireCode(t, clipboardCase(t, cmd, pf), "clipboard.empty", CategoryGeneral)
			pf.deps.openClipboard = func() (sendClipboard, error) { return nil, clipboard.ErrUnavailable }
			requireCode(t, clipboardCase(t, cmd, pf), "clipboard.unavailable", CategoryGeneral)
			if len(pf.execs) != 0 {
				t.Fatalf("se conectó: %q", pf.execs)
			}
		})
	}
}
