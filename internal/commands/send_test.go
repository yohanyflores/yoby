package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// fakeClipboard es un portapapeles del host en memoria.
type fakeClipboard struct {
	types    []string
	data     map[string][]byte
	canWrite bool
	written  []string
	// writtenData guarda lo que recibe WriteData: el tipo y los bytes.
	writtenData []clipboardData
	writeErr    error
	// textErr hace fallar WriteText.
	textErr error
}

type clipboardData struct {
	mime string
	data []byte
}

func (c *fakeClipboard) Types(context.Context) ([]string, error) { return c.types, nil }
func (c *fakeClipboard) Read(_ context.Context, mime string) ([]byte, error) {
	return c.data[mime], nil
}
func (c *fakeClipboard) CanWrite() bool { return c.canWrite }
func (c *fakeClipboard) WriteText(_ context.Context, text string) error {
	if c.textErr != nil {
		return c.textErr
	}
	c.written = append(c.written, text)
	return nil
}
func (c *fakeClipboard) WriteData(_ context.Context, mime string, r io.Reader) error {
	if c.writeErr != nil {
		return c.writeErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	c.writtenData = append(c.writtenData, clipboardData{mime: mime, data: data})
	return nil
}

// sendFixture es api-fix con su contenedor listo, inbox/ montada y los
// bordes del host falsos.
type sendFixture struct {
	fx       openFixture
	deps     sendDeps
	inbox    string
	env      map[string]string
	cb       *fakeClipboard
	clients  string
	execs    [][]string
	notified []string
	confirms []string
	mu       sync.Mutex
}

const oneClient = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n4          terminal_0     N/A\n"

func inboxContainer(wsDir string) local.ContainerInfo {
	c := projectContainer("cid", true, "healthy")
	c.Mounts = []local.ContainerMount{
		{Type: "bind", Source: filepath.Join(wsDir, "repositories"), Destination: workspace.ContainerRepositoriesDir, RW: true},
		{Type: "bind", Source: filepath.Join(wsDir, "inbox"), Destination: "/workspace/inbox", RW: true},
	}
	return c
}

func newSendFixture(t *testing.T) *sendFixture {
	t.Helper()
	fx := readyFixture(t)
	sf := &sendFixture{fx: fx, inbox: filepath.Join(fx.wsDir, "inbox"), env: map[string]string{},
		cb: &fakeClipboard{canWrite: true}, clients: oneClient}
	if err := os.MkdirAll(sf.inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	applier := &openRecordingApplier{}
	od := makeTestDeps(fx, applier, applier)
	od.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{inboxContainer(fx.wsDir)})
	od.dockerExec = func(_ context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
		sf.mu.Lock()
		defer sf.mu.Unlock()
		sf.execs = append(sf.execs, append([]string{container, user}, args...))
		if slices.Contains(args, "list-clients") {
			if sf.clients == "cut" {
				return "", NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target: se cortó")
			}
			if sf.clients == "cutpaste" {
				return oneClient, nil
			}
			if sf.clients == "missing" {
				return "", &local.CommandError{Op: "docker exec", ExitCode: 1, Output: "Session 'api-fix' not found"}
			}
			return sf.clients, nil
		}
		if slices.Contains(args, "paste") && sf.clients == "cutpaste" {
			return "", NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target: se cortó")
		}
		return "", nil
	}
	sf.deps = sendDeps{
		open:          od,
		getenv:        func(k string) string { return sf.env[k] },
		now:           func() time.Time { return time.Date(2026, 12, 20, 9, 5, 7, 0, time.Local) },
		openClipboard: func() (sendClipboard, error) { return sf.cb, nil },
		activeWindow: func(context.Context) (clipboard.Window, error) {
			return clipboard.Window{}, clipboard.ErrWindowUnavailable
		},
		interactive:     func() bool { return false },
		terminalConfirm: func(string) (bool, error) { return false, errors.New("sin terminal") },
		notifyConfirm: func(context.Context, string, string) (bool, error) {
			return false, clipboard.ErrNoConfirmation
		},
		notify: func(_ context.Context, summary, body string, critical bool) error {
			sf.notified = append(sf.notified, summary+"|"+body)
			return nil
		},
		openHostFile:    func(path string) (io.ReadCloser, int64, error) { return local.OpenHostFile(path) },
		resolveHostPath: local.ResolveHostPath,
		openResolvedFile: func(path string) (io.ReadCloser, int64, error) {
			return local.OpenResolvedHostFile(path)
		},
		getwd: func() (string, error) { return "/no/usado", nil },
		createReceiveTemp: func(dir string) (receiveTemp, error) {
			return local.CreateReceiveTemp(dir)
		},
		sleep: func(time.Duration) {},
	}
	return sf
}

func (sf *sendFixture) send(opts SendOptions) (SendResult, error) {
	return sendAt(context.Background(), sf.fx.catalogDir, sf.fx.localFile, opts, sf.deps)
}

func (sf *sendFixture) inboxNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(sf.inbox)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (sf *sendFixture) pasted() []string {
	var out []string
	for _, e := range sf.execs {
		// paste --pane-id <panel con foco> -- <texto>
		if i := slices.Index(e, "paste"); i >= 0 {
			if !slices.Equal(e[i+1:i+4], []string{"--pane-id", "terminal_0", "--"}) {
				panic(fmt.Sprintf("paste sin el panel con foco del cliente: %q", e))
			}
			out = append(out, e[i+4])
		}
	}
	return out
}

func hostFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSendWorkspace(t *testing.T) {
	t.Run("Workspace por la ventana", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.env["YOBY_WORKSPACE"] = "api-fix"
		res, err := sf.send(SendOptions{Files: []string{hostFile(t, "foto.png", "PNG")}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Workspace != "api-fix" || !slices.Equal(sf.inboxNames(t), []string{"foto.png"}) {
			t.Fatalf("res = %+v, inbox = %v", res, sf.inboxNames(t))
		}
	})
	t.Run("--workspace gana a YOBY_WORKSPACE", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.env["YOBY_WORKSPACE"] = "nada"
		if _, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "a.txt", "a")}}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Sin workspace", func(t *testing.T) {
		sf := newSendFixture(t)
		_, err := sf.send(SendOptions{Files: []string{hostFile(t, "foto.png", "PNG")}})
		requireCode(t, err, "workspace.not_specified", CategoryGeneral)
	})
}

// Con otro comando en curso sobre el workspace, falla con workspace.busy sin
// escribir nada.
func TestSendOcupado(t *testing.T) {
	sf := newSendFixture(t)
	release, err := sf.deps.open.localTarget().LockWorkspace(testProject)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if names := sf.inboxNames(t); len(names) != 0 {
		t.Fatalf("se escribió: %v", names)
	}
}

func TestSendContenedor(t *testing.T) {
	cases := map[string]struct {
		containers func(wsDir string) []local.ContainerInfo
		code       string
	}{
		"ausente": {func(string) []local.ContainerInfo { return nil }, "workspace.not_running"},
		"no listo": {func(wsDir string) []local.ContainerInfo {
			c := inboxContainer(wsDir)
			c.Health = "starting"
			return []local.ContainerInfo{c}
		}, "workspace.not_running"},
		"de otra raíz": {func(string) []local.ContainerInfo {
			return []local.ContainerInfo{inboxContainer("/otra/raiz/workspaces/api-fix")}
		}, "workspace.foreign_container"},
		"inbox de otra fuente": {func(wsDir string) []local.ContainerInfo {
			c := inboxContainer(wsDir)
			c.Mounts[1].Source = "/tmp/otra-inbox"
			return []local.ContainerInfo{c}
		}, "workspace.inbox_mismatch"},
		"sin inbox": {func(wsDir string) []local.ContainerInfo {
			c := inboxContainer(wsDir)
			c.Mounts = c.Mounts[:1]
			return []local.ContainerInfo{c}
		}, "workspace.inbox_mismatch"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sf := newSendFixture(t)
			sf.deps.open.dockerFindContainers = findSequence(sf.fx.wsDir, c.containers(sf.fx.wsDir))
			_, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
			requireCode(t, err, c.code, CategoryGeneral)
			if names := sf.inboxNames(t); len(names) != 0 {
				t.Fatalf("se escribió: %v", names)
			}
		})
	}
}

func TestSendArchivoInvalido(t *testing.T) {
	sf := newSendFixture(t)
	dir := t.TempDir()
	_, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG"), dir}})
	requireCode(t, err, "send.invalid_file", CategoryGeneral)
	_, err = sf.send(SendOptions{Workspace: "api-fix", Files: []string{filepath.Join(dir, "falta.png")}})
	requireCode(t, err, "send.invalid_file", CategoryGeneral)
	if names := sf.inboxNames(t); len(names) != 0 {
		t.Fatalf("se envió algo: %v", names)
	}
	if len(sf.execs) != 0 {
		t.Fatalf("tocó el contenedor: %v", sf.execs)
	}
}

func TestSendNombreLibre(t *testing.T) {
	sf := newSendFixture(t)
	writeFixture(t, filepath.Join(sf.inbox, "mi-captura.png"), "previo", 0o644)
	res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "mi captura.png", "nuevo")}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Paths, []string{"/workspace/inbox/mi-captura-1.png"}) {
		t.Fatalf("paths = %v", res.Paths)
	}
	if data, _ := os.ReadFile(filepath.Join(sf.inbox, "mi-captura.png")); string(data) != "previo" {
		t.Fatalf("se reemplazó: %q", data)
	}
}

func TestSendPortapapeles(t *testing.T) {
	t.Run("Captura de pantalla", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.cb.types = []string{"image/png"}
		sf.cb.data = map[string][]byte{"image/png": []byte("PNGDATA")}
		res, err := sf.send(SendOptions{Workspace: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Paths, []string{"/workspace/inbox/clipboard-20261220-090507.png"}) {
			t.Fatalf("paths = %v", res.Paths)
		}
		if data, _ := os.ReadFile(filepath.Join(sf.inbox, "clipboard-20261220-090507.png")); string(data) != "PNGDATA" {
			t.Fatalf("contenido = %q", data)
		}
	})
	t.Run("vacío", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.cb.types = []string{"text/plain"}
		_, err := sf.send(SendOptions{Workspace: "api-fix"})
		requireCode(t, err, "clipboard.empty", CategoryGeneral)
		if !strings.Contains(err.Error(), "solo tiene texto") {
			t.Fatalf("el mensaje no dice que solo hay texto: %v", err)
		}
	})
	t.Run("sin portapapeles", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.deps.openClipboard = func() (sendClipboard, error) { return nil, clipboard.ErrUnavailable }
		_, err := sf.send(SendOptions{Workspace: "api-fix"})
		requireCode(t, err, "clipboard.unavailable", CategoryGeneral)
	})
}

// Los archivos de una lista del portapapeles se confirman antes de tomar la
// exclusión del workspace.
func TestSendConfirmacion(t *testing.T) {
	setup := func(t *testing.T) (*sendFixture, string, string) {
		sf := newSendFixture(t)
		a := hostFile(t, "a.pdf", "PDF")
		b := hostFile(t, "b.png", "PNG")
		sf.cb.types = []string{"image/png", "text/uri-list"}
		sf.cb.data = map[string][]byte{"text/uri-list": []byte("file://" + a + "\r\nfile://" + b + "\r\n"), "image/png": []byte("IMG")}
		return sf, a, b
	}
	lockFree := func(t *testing.T, sf *sendFixture) {
		release, err := sf.deps.open.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Errorf("la exclusión estaba tomada durante la confirmación: %v", err)
			return
		}
		release()
	}
	t.Run("aceptada en la terminal", func(t *testing.T) {
		sf, a, b := setup(t)
		sf.deps.interactive = func() bool { return true }
		sf.deps.terminalConfirm = func(prompt string) (bool, error) {
			sf.confirms = append(sf.confirms, prompt)
			lockFree(t, sf)
			return true, nil
		}
		res, err := sf.send(SendOptions{Workspace: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Paths, []string{"/workspace/inbox/a.pdf", "/workspace/inbox/b.png"}) {
			t.Fatalf("paths = %v", res.Paths)
		}
		if len(sf.confirms) != 1 || !strings.Contains(sf.confirms[0], a) || !strings.Contains(sf.confirms[0], b) {
			t.Fatalf("la confirmación no muestra las rutas reales: %q", sf.confirms)
		}
	})
	t.Run("aceptada con botones", func(t *testing.T) {
		sf, a, _ := setup(t)
		sf.deps.notifyConfirm = func(_ context.Context, _, body string) (bool, error) {
			sf.confirms = append(sf.confirms, body)
			lockFree(t, sf)
			return true, nil
		}
		if _, err := sf.send(SendOptions{Workspace: "api-fix"}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sf.confirms[0], a) {
			t.Fatalf("body = %q", sf.confirms[0])
		}
	})
	t.Run("Lista escrita por el workspace: cancelada", func(t *testing.T) {
		sf, _, _ := setup(t)
		sf.deps.notifyConfirm = func(context.Context, string, string) (bool, error) { return false, nil }
		_, err := sf.send(SendOptions{Workspace: "api-fix"})
		requireCode(t, err, "send.cancelled", CategoryGeneral)
		if names := sf.inboxNames(t); len(names) != 0 {
			t.Fatalf("se envió algo: %v", names)
		}
	})
	t.Run("Sin forma de confirmar", func(t *testing.T) {
		sf, _, _ := setup(t)
		_, err := sf.send(SendOptions{Workspace: "api-fix"})
		requireCode(t, err, "send.confirmation_unavailable", CategoryGeneral)
		if !strings.Contains(err.Error(), "yoby send <archivo>") {
			t.Fatalf("sin sugerencia: %v", err)
		}
		if names := sf.inboxNames(t); len(names) != 0 {
			t.Fatalf("se envió algo: %v", names)
		}
	})
}

func TestSendRutas(t *testing.T) {
	t.Run("Con la ventana conectada", func(t *testing.T) {
		sf := newSendFixture(t)
		res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Delivery != DeliverySession || !slices.Equal(sf.pasted(), []string{"/workspace/inbox/foto.png "}) {
			t.Fatalf("delivery = %s, pegado = %q", res.Delivery, sf.pasted())
		}
		want := []string{"cid", workspace.ContainerRemoteUser, "zellij", "--session", "api-fix", "action", "list-clients"}
		if !slices.Equal(sf.execs[0], want) {
			t.Fatalf("list-clients = %q", sf.execs[0])
		}
		if len(sf.cb.written) != 0 {
			t.Fatalf("también fue al portapapeles: %q", sf.cb.written)
		}
	})
	for name, set := range map[string]func(sf *sendFixture){
		"Sin cliente conectado": func(sf *sendFixture) { sf.clients = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n" },
		"Sesión inexistente":    func(sf *sendFixture) { sf.clients = "missing" },
		"Dos clientes conectados": func(sf *sendFixture) {
			sf.clients = oneClient + "5          terminal_1     N/A\n"
		},
		"YOBY_LANE": func(sf *sendFixture) { sf.env["YOBY_LANE"] = "ui" },
		// ADR-0046: el tab de un worktree enfocado cuenta como una lane.
		"Tab de un worktree": func(sf *sendFixture) {
			sf.deps.worktreeTab = func(_ context.Context, ws string) bool { return ws == "api-fix" }
		},
		"Plugin con foco": func(sf *sendFixture) {
			sf.clients = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n4          plugin_2       session-manager\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			sf := newSendFixture(t)
			set(sf)
			res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
			if err != nil {
				t.Fatal(err)
			}
			if res.Delivery != DeliveryClipboard || len(sf.pasted()) != 0 || !slices.Equal(sf.cb.written, []string{"/workspace/inbox/foto.png"}) {
				t.Fatalf("delivery = %s, pegado = %q, portapapeles = %q", res.Delivery, sf.pasted(), sf.cb.written)
			}
		})
	}
	t.Run("Sin cliente ni portapapeles", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.clients = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n"
		sf.cb.canWrite = false
		res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Delivery != DeliveryNone || !strings.Contains(res.Text(), "/workspace/inbox/foto.png") {
			t.Fatalf("res = %+v\n%s", res, res.Text())
		}
		data, _ := json.Marshal(res)
		if !strings.Contains(string(data), `"paths":["/workspace/inbox/foto.png"]`) || !strings.Contains(string(data), `"delivery":"none"`) {
			t.Fatalf("json = %s", data)
		}
	})
}

func TestSendNotify(t *testing.T) {
	sf := newSendFixture(t)
	if _, err := sf.send(SendOptions{Workspace: "api-fix", Notify: true, Files: []string{hostFile(t, "foto.png", "PNG")}}); err != nil {
		t.Fatal(err)
	}
	if len(sf.notified) != 1 || !strings.Contains(sf.notified[0], "/workspace/inbox/foto.png") {
		t.Fatalf("notificaciones: %q", sf.notified)
	}
	t.Run("Error con el atajo", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.cb.types = nil
		_, err := sf.send(SendOptions{Workspace: "api-fix", Notify: true})
		requireCode(t, err, "clipboard.empty", CategoryGeneral)
		if len(sf.notified) != 1 || !strings.Contains(sf.notified[0], "clipboard.empty") {
			t.Fatalf("notificaciones: %q", sf.notified)
		}
	})
}

func TestSendVentanaActiva(t *testing.T) {
	window := func(sf *sendFixture, class, title string) {
		sf.deps.activeWindow = func(context.Context) (clipboard.Window, error) {
			return clipboard.Window{Class: class, Title: title}, nil
		}
		sf.cb.types = []string{"image/png"}
		sf.cb.data = map[string][]byte{"image/png": []byte("IMG")}
	}
	t.Run("Ventana de ghostty de un workspace", func(t *testing.T) {
		sf := newSendFixture(t)
		window(sf, "dev.yoby.ws-api-fix", "yoby · api-fix")
		res, err := sf.send(SendOptions{ActiveWindow: true})
		if err != nil || res.Workspace != "api-fix" || res.Delivery != DeliverySession {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
	})
	t.Run("Ventana de una lane", func(t *testing.T) {
		sf := newSendFixture(t)
		window(sf, "dev.yoby.ws-api-fix", "yoby · api-fix · ui")
		res, err := sf.send(SendOptions{ActiveWindow: true})
		if err != nil || res.Delivery != DeliveryClipboard || len(sf.pasted()) != 0 {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
	})
	t.Run("Ventana ajena", func(t *testing.T) {
		sf := newSendFixture(t)
		window(sf, "google-chrome", "New Tab")
		res, err := sf.send(SendOptions{ActiveWindow: true, Notify: true})
		if err != nil || !res.Skipped || len(sf.notified) != 0 {
			t.Fatalf("res = %+v, err = %v, notificaciones = %q", res, err, sf.notified)
		}
		if names := sf.inboxNames(t); len(names) != 0 {
			t.Fatalf("se envió algo: %v", names)
		}
	})
	t.Run("sin Hyprland", func(t *testing.T) {
		sf := newSendFixture(t)
		_, err := sf.send(SendOptions{ActiveWindow: true})
		requireCode(t, err, "window.unavailable", CategoryGeneral)
	})
}

func TestSendTexto(t *testing.T) {
	r := SendResult{Workspace: "api-fix", Files: []SentFile{{Source: "/h/foto.png", Path: "/workspace/inbox/foto.png", Size: 2048}},
		Paths: []string{"/workspace/inbox/foto.png"}, Delivery: DeliverySession}
	text := r.Text()
	if !strings.Contains(text, "Enviado a api-fix") || !strings.Contains(text, "/workspace/inbox/foto.png (2.0 KiB)") || !strings.Contains(text, "en la sesión") {
		t.Fatalf("texto:\n%s", text)
	}
}

// remoteSendFixture conecta api-remoto por el servidor del target en el
// mismo proceso y las transferencias por el ssh en memoria.
func remoteSendFixture(t *testing.T, sf *sendFixture) (inbox string) {
	t.Helper()
	writeCatalog(t, sf.fx, map[string]string{"targets/remoto.toml": "id = \"remoto\"\nssh = \"srv-remoto\"\nroot = \"~/yoby\"\n"})
	home := t.TempDir()
	srvWs := filepath.Join(home, "yoby", "workspaces", "api-remoto")
	inbox = filepath.Join(srvWs, "inbox")
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	c := inboxContainer(srvWs)
	c.Labels[workspace.LabelComposeProject] = "yoby-1000-api-remoto"
	c.Labels[workspace.LabelWorkspace] = "api-remoto"
	sf.deps.open.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		return []local.ContainerInfo{c}, nil
	}
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		lt := sf.deps.open.localTarget()
		lt.info = targetInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, UID: 1000, GID: 1000, Home: home}
		conn := connectRemote(t, lt)
		conn.port.runner = &transferRunner{noise: loginNoise, handler: sendHandler}
		conn.port.copyPath = "/home/u/.cache/yoby/bin/yoby-abc"
		var once sync.Once
		conn.port.closeConn = func() error {
			once.Do(func() { _ = conn.toSrv.Close(); <-conn.done })
			return nil
		}
		return conn.port, nil
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	return inbox
}

func TestSendRemoto(t *testing.T) {
	sf := newSendFixture(t)
	inbox := remoteSendFixture(t, sf)
	res, err := sf.send(SendOptions{Workspace: "api-remoto", Files: []string{hostFile(t, "foto.png", "PNGDATA")}})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(inbox, "foto.png")); string(data) != "PNGDATA" {
		t.Fatalf("contenido = %q", data)
	}
	if res.Delivery != DeliverySession || !slices.Equal(sf.pasted(), []string{"/workspace/inbox/foto.png "}) {
		t.Fatalf("delivery = %s, pegado = %q", res.Delivery, sf.pasted())
	}
}

func TestSendRemotoOcupado(t *testing.T) {
	sf := newSendFixture(t)
	inbox := remoteSendFixture(t, sf)
	release, err := sf.deps.open.localTarget().LockWorkspace("yoby-1000-api-remoto")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = sf.send(SendOptions{Workspace: "api-remoto", Files: []string{hostFile(t, "foto.png", "PNG")}})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if entries, _ := os.ReadDir(inbox); len(entries) != 0 {
		t.Fatalf("se escribió: %v", entries)
	}
}

// La lista del portapapeles puede nombrar un enlace plantado por el
// workspace: se confirma la ruta efectiva y se envía ese archivo, nunca otro.
func TestSendListaConEnlace(t *testing.T) {
	sf := newSendFixture(t)
	secret := hostFile(t, "privado.txt", "SECRETO")
	link := filepath.Join(sf.inbox, "imagen.png")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	sf.cb.types = []string{"text/uri-list"}
	sf.cb.data = map[string][]byte{"text/uri-list": []byte("file://" + link + "\r\n")}
	sf.deps.notifyConfirm = func(_ context.Context, _, body string) (bool, error) {
		sf.confirms = append(sf.confirms, body)
		return false, nil
	}
	_, err := sf.send(SendOptions{Workspace: "api-fix"})
	requireCode(t, err, "send.cancelled", CategoryGeneral)
	if len(sf.confirms) != 1 || !strings.Contains(sf.confirms[0], link+" → "+secret) {
		t.Fatalf("la confirmación no muestra la ruta efectiva: %q", sf.confirms)
	}

	// Aceptado, se envía el archivo confirmado, aunque el enlace cambie
	// después de confirmar.
	other := hostFile(t, "otro.txt", "OTRO")
	sf.deps.notifyConfirm = func(context.Context, string, string) (bool, error) {
		_ = os.Remove(link)
		_ = os.Symlink(other, link)
		return true, nil
	}
	res, err := sf.send(SendOptions{Workspace: "api-fix"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(sf.inbox, filepath.Base(res.Paths[0])))
	if string(data) != "SECRETO" {
		t.Fatalf("se envió %q, se confirmó privado.txt", data)
	}
}

// Un corte de SSH al pegar las rutas es un corte, aunque los archivos ya
// estén en inbox/.
func TestSendCorteAlPegar(t *testing.T) {
	// El corte en list-clients y en paste.
	for _, mode := range []string{"cut", "cutpaste"} {
		t.Run(mode, func(t *testing.T) {
			sf := newSendFixture(t)
			sf.clients = mode
			_, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
			requireCode(t, err, "target.ssh_failed", CategoryGeneral)
			if !strings.Contains(err.Error(), "/workspace/inbox/foto.png") {
				t.Fatalf("el error no dice que la copia terminó: %v", err)
			}
			if len(sf.cb.written) != 0 {
				t.Fatalf("no debía ir al portapapeles: %q", sf.cb.written)
			}
			// Lo enviado se conserva: la escritura ya había terminado.
			if data, err := os.ReadFile(filepath.Join(sf.inbox, "foto.png")); err != nil || string(data) != "PNG" {
				t.Fatalf("foto.png después del corte: %q, %v", data, err)
			}
		})
	}
}

// --active-window con el título principal no anula YOBY_LANE.
func TestSendVentanaPrincipalConLane(t *testing.T) {
	sf := newSendFixture(t)
	sf.env["YOBY_LANE"] = "ui"
	sf.deps.activeWindow = func(context.Context) (clipboard.Window, error) {
		return clipboard.Window{Class: "dev.yoby.ws-api-fix", Title: "yoby · api-fix"}, nil
	}
	sf.cb.types = []string{"image/png"}
	sf.cb.data = map[string][]byte{"image/png": []byte("IMG")}
	res, err := sf.send(SendOptions{ActiveWindow: true})
	if err != nil || res.Delivery != DeliveryClipboard || len(sf.pasted()) != 0 {
		t.Fatalf("res = %+v, err = %v, pegado = %q", res, err, sf.pasted())
	}
}

// Contenido repetido (ADR-0029): se reusa el archivo, se marca y cada
// contenido tiene una sola ruta en lo que se informa, se pega y va al
// portapapeles.
func TestSendRepetido(t *testing.T) {
	t.Run("La misma captura dos veces", func(t *testing.T) {
		sf := newSendFixture(t)
		sf.cb.types = []string{"image/png"}
		sf.cb.data = map[string][]byte{"image/png": []byte("PNGDATA")}
		first, err := sf.send(SendOptions{Workspace: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		// La segunda vez, un segundo más tarde: otro nombre propuesto.
		sf.deps.now = func() time.Time { return time.Date(2026, 12, 20, 9, 5, 8, 0, time.Local) }
		second, err := sf.send(SendOptions{Workspace: "api-fix"})
		if err != nil {
			t.Fatal(err)
		}
		want := "/workspace/inbox/clipboard-20261220-090507.png"
		if !slices.Equal(first.Paths, []string{want}) || !slices.Equal(second.Paths, []string{want}) {
			t.Fatalf("paths = %v, %v", first.Paths, second.Paths)
		}
		if first.Files[0].Reused || !second.Files[0].Reused {
			t.Fatalf("reused = %v, %v", first.Files[0].Reused, second.Files[0].Reused)
		}
		if !slices.Equal(sf.inboxNames(t), []string{"clipboard-20261220-090507.png"}) {
			t.Fatalf("inbox = %v", sf.inboxNames(t))
		}
		if !slices.Equal(sf.pasted(), []string{want + " ", want + " "}) {
			t.Fatalf("pegado = %q", sf.pasted())
		}
		raw, _ := json.Marshal(second)
		if !strings.Contains(string(raw), `"reused":true`) {
			t.Fatalf("--json sin reused: %s", raw)
		}
		if text := second.Text(); !strings.Contains(text, want+" (7 B, ya estaba)") {
			t.Fatalf("texto:\n%s", text)
		}
	})

	t.Run("Repetidos en un mismo envío", func(t *testing.T) {
		sf := newSendFixture(t)
		a := hostFile(t, "a.png", "IMG")
		b := hostFile(t, "b.png", "IMG")
		res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{a, b}})
		if err != nil {
			t.Fatal(err)
		}
		want := "/workspace/inbox/a.png"
		if !slices.Equal(res.Paths, []string{want}) || len(res.Files) != 2 || res.Files[1].Path != want || !res.Files[1].Reused || res.Files[0].Reused {
			t.Fatalf("res = %+v", res)
		}
		if !slices.Equal(sf.inboxNames(t), []string{"a.png"}) {
			t.Fatalf("inbox = %v", sf.inboxNames(t))
		}
		if !slices.Equal(sf.pasted(), []string{want + " "}) {
			t.Fatalf("pegado = %q", sf.pasted())
		}
		if text := res.Text(); strings.Count(text, want) != 1 {
			t.Fatalf("la ruta aparece más de una vez:\n%s", text)
		}
	})

	t.Run("Dos iguales ya en inbox, al portapapeles", func(t *testing.T) {
		sf := newSendFixture(t)
		writeFixture(t, filepath.Join(sf.inbox, "a.png"), "IMG", 0o644)
		writeFixture(t, filepath.Join(sf.inbox, "b.png"), "IMG", 0o644)
		// Con YOBY_LANE el destino es ambiguo: las rutas van al portapapeles.
		sf.env["YOBY_LANE"] = "ui"
		res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "a.png", "IMG"), hostFile(t, "b.png", "IMG")}})
		if err != nil {
			t.Fatal(err)
		}
		want := "/workspace/inbox/a.png"
		if !slices.Equal(res.Paths, []string{want}) || res.Files[0].Path != want || res.Files[1].Path != want ||
			!res.Files[0].Reused || !res.Files[1].Reused {
			t.Fatalf("res = %+v", res)
		}
		if res.Delivery != DeliveryClipboard || !slices.Equal(sf.cb.written, []string{want}) {
			t.Fatalf("delivery = %s, portapapeles = %q", res.Delivery, sf.cb.written)
		}
		if !slices.Equal(sf.inboxNames(t), []string{"a.png", "b.png"}) {
			t.Fatalf("inbox = %v", sf.inboxNames(t))
		}
	})

	t.Run("remoto", func(t *testing.T) {
		sf := newSendFixture(t)
		inbox := remoteSendFixture(t, sf)
		writeFixture(t, filepath.Join(inbox, "previa.png"), "PNGDATA", 0o644)
		res, err := sf.send(SendOptions{Workspace: "api-remoto", Files: []string{hostFile(t, "foto.png", "PNGDATA")}})
		if err != nil {
			t.Fatal(err)
		}
		want := "/workspace/inbox/previa.png"
		if !slices.Equal(res.Paths, []string{want}) || !res.Files[0].Reused || !slices.Equal(sf.pasted(), []string{want + " "}) {
			t.Fatalf("res = %+v, pegado = %q", res, sf.pasted())
		}
		if _, err := os.Lstat(filepath.Join(inbox, "foto.png")); !os.IsNotExist(err) {
			t.Fatalf("quedó la copia: %v", err)
		}
	})
}

// El texto de un envío con repetidos: una línea por ruta, con «ya estaba» o
// «repetido en el envío», en las tres formas de entrega y sin repetir las
// rutas al final.
func TestSendTextoRepetidos(t *testing.T) {
	files := []SentFile{
		{Source: "/h/a.png", Path: "/workspace/inbox/a.png", Size: 3},
		{Source: "/h/b.png", Path: "/workspace/inbox/a.png", Size: 3, Reused: true},
		{Source: "/h/c.png", Path: "/workspace/inbox/previa.png", Size: 5, Reused: true},
	}
	paths := []string{"/workspace/inbox/a.png", "/workspace/inbox/previa.png"}
	for delivery, tail := range map[string]string{
		DeliverySession:   "Rutas escritas en la sesión.",
		DeliveryClipboard: "Rutas copiadas al portapapeles del host.",
		DeliveryNone:      "Las rutas no se pegaron en la sesión ni se copiaron al portapapeles del host.",
	} {
		t.Run(delivery, func(t *testing.T) {
			text := SendResult{Workspace: "api-fix", Files: files, Paths: paths, Delivery: delivery}.Text()
			if strings.Count(text, "/workspace/inbox/a.png") != 1 || strings.Count(text, "/workspace/inbox/previa.png") != 1 {
				t.Fatalf("una ruta aparece más de una vez:\n%s", text)
			}
			if !strings.Contains(text, "/workspace/inbox/a.png (3 B, repetido en el envío)") ||
				!strings.Contains(text, "/workspace/inbox/previa.png (5 B, ya estaba)") || !strings.Contains(text, tail) {
				t.Fatalf("texto:\n%s", text)
			}
		})
	}
}

// Con un cliente y una lane, si el escritor del portapapeles falla, la
// entrega es none y el texto no afirma que falte la sesión o el portapapeles.
func TestSendSinEntregaConEscritorFallido(t *testing.T) {
	sf := newSendFixture(t)
	sf.cb.textErr = errors.New("wl-copy falló")
	sf.env["YOBY_LANE"] = "ui"
	res, err := sf.send(SendOptions{Workspace: "api-fix", Files: []string{hostFile(t, "foto.png", "PNG")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Delivery != DeliveryNone {
		t.Fatalf("delivery = %q", res.Delivery)
	}
	text := res.Text()
	if strings.Contains(text, "no hay una sesión") || !strings.Contains(text, "no se pegaron en la sesión ni se copiaron al portapapeles") {
		t.Fatalf("texto:\n%s", text)
	}
}

// HostClipboard dice qué hay, sin enviar ni preguntar.
func TestHostClipboard(t *testing.T) {
	sf := newSendFixture(t)
	real := hostFile(t, "id_ed25519", "SECRETO")
	link := filepath.Join(sf.inbox, "foto.png")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	look := func(types []string, list string) (HostClipboardResult, error) {
		sf.cb.types, sf.cb.data = types, map[string][]byte{"text/uri-list": []byte(list)}
		return hostClipboardAt(context.Background(), sf.deps)
	}
	res, err := look([]string{"text/uri-list", "image/png"}, "file://"+link+"\r\n")
	if err != nil || res.Image || !slices.Equal(res.Files, []ClipboardFile{{Listed: link, Real: real}}) {
		t.Fatalf("lista: %+v, %v", res, err)
	}
	if got := res.Files[0].Display(); got != link+" → "+real {
		t.Fatalf("se muestra %q", got)
	}
	if res, err = look([]string{"image/png"}, ""); err != nil || !res.Image || len(res.Files) != 0 {
		t.Fatalf("imagen: %+v, %v", res, err)
	}
	if res, err = look([]string{"text/plain"}, ""); err != nil || res.Image || len(res.Files) != 0 {
		t.Fatalf("texto: %+v, %v", res, err)
	}
	_, err = look([]string{"text/uri-list"}, "file:///no/existe.png\r\n")
	requireCode(t, err, "send.invalid_file", CategoryGeneral)
	sf.deps.openClipboard = func() (sendClipboard, error) { return nil, clipboard.ErrUnavailable }
	_, err = look(nil, "")
	requireCode(t, err, "clipboard.unavailable", CategoryGeneral)
	if len(sf.confirms) != 0 || len(sf.execs) != 0 {
		t.Fatalf("preguntó o tocó el contenedor: %q %q", sf.confirms, sf.execs)
	}
}

// Las opciones de la TUI (ADR-0048): la lista ya confirmada, solo una imagen
// y sin entregar las rutas.
func TestSendDesdeLaTUI(t *testing.T) {
	noClipboard := func(t *testing.T, sf *sendFixture) {
		sf.deps.openClipboard = func() (sendClipboard, error) {
			t.Error("leyó el portapapeles")
			return sf.cb, nil
		}
	}
	noAsk := func(t *testing.T, sf *sendFixture) {
		sf.deps.interactive = func() bool { return true }
		sf.deps.terminalConfirm = func(string) (bool, error) { t.Error("preguntó en la terminal"); return false, nil }
		sf.deps.notifyConfirm = func(context.Context, string, string) (bool, error) {
			t.Error("preguntó con una notificación")
			return false, nil
		}
		sf.deps.worktreeTab = func(context.Context, string) bool { t.Error("miró la ventana"); return false }
	}
	t.Run("Lista confirmada", func(t *testing.T) {
		sf := newSendFixture(t)
		noClipboard(t, sf)
		noAsk(t, sf)
		real, link := hostFile(t, "real.pdf", "PDF"), filepath.Join(t.TempDir(), "a.pdf")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		res, err := sf.send(SendOptions{Workspace: "api-fix", Confirmed: []ClipboardFile{{Listed: link, Real: real}}, NoDeliver: true})
		if err != nil || res.Delivery != DeliveryNone || !slices.Equal(res.Paths, []string{"/workspace/inbox/a.pdf"}) {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
		if data, _ := os.ReadFile(filepath.Join(sf.inbox, "a.pdf")); string(data) != "PDF" {
			t.Fatalf("contenido = %q", data)
		}
		if len(sf.execs) != 0 || len(sf.cb.written) != 0 {
			t.Fatalf("tocó la sesión o el portapapeles: %q %q", sf.execs, sf.cb.written)
		}
	})
	t.Run("Lista vacía", func(t *testing.T) {
		sf := newSendFixture(t)
		noClipboard(t, sf)
		noAsk(t, sf)
		res, err := sf.send(SendOptions{Workspace: "api-fix", Confirmed: []ClipboardFile{}, NoDeliver: true})
		if err != nil || len(res.Files) != 0 {
			t.Fatalf("res = %+v, err = %v", res, err)
		}
	})
	t.Run("Enlace cambiado después de confirmar", func(t *testing.T) {
		sf := newSendFixture(t)
		noAsk(t, sf)
		real, secret := hostFile(t, "a.pdf", "PDF"), hostFile(t, "id_ed25519", "SECRETO")
		if err := os.Remove(real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, real); err != nil {
			t.Fatal(err)
		}
		_, err := sf.send(SendOptions{Workspace: "api-fix", Confirmed: []ClipboardFile{{Listed: real, Real: real}}, NoDeliver: true})
		requireCode(t, err, "send.invalid_file", CategoryGeneral)
		if names := sf.inboxNames(t); len(names) != 0 {
			t.Fatalf("se envió: %v", names)
		}
	})
	t.Run("Solo una imagen", func(t *testing.T) {
		sf := newSendFixture(t)
		noAsk(t, sf)
		sf.cb.types, sf.cb.data = []string{"image/png"}, map[string][]byte{"image/png": []byte("PNG")}
		opts := SendOptions{Workspace: "api-fix", ImageOnly: true, NoDeliver: true}
		res, err := sf.send(opts)
		if err != nil || !slices.Equal(res.Paths, []string{"/workspace/inbox/clipboard-20261220-090507.png"}) || len(sf.cb.written) != 0 || len(sf.execs) != 0 {
			t.Fatalf("res = %+v, err = %v, portapapeles = %q, contenedor = %q", res, err, sf.cb.written, sf.execs)
		}
		// Entre mirar y enviar, el portapapeles pasó a tener una lista.
		sf.cb.types = []string{"text/uri-list", "image/png"}
		sf.cb.data["text/uri-list"] = []byte("file://" + hostFile(t, "secreto", "S") + "\r\n")
		_, err = sf.send(opts)
		requireCode(t, err, "clipboard.changed", CategoryGeneral)
		if names := sf.inboxNames(t); len(names) != 1 {
			t.Fatalf("se envió: %v", names)
		}
	})
}

// Con WithoutPrompts, el ssh de las transferencias tampoco pregunta.
func TestTransferenciasSinPreguntas(t *testing.T) {
	batch := func(r *transferRunner) []bool {
		var out []bool
		for _, args := range r.args {
			out = append(out, slices.Contains(args, "BatchMode=yes"))
		}
		return out
	}
	r := &transferRunner{handler: func(io.Reader, io.Writer) error { return errors.New("cortado") }}
	port := transferTarget(r)
	for _, ctx := range []context.Context{context.Background(), WithoutPrompts(context.Background())} {
		_, _ = port.SendFiles(ctx, sendRequest{}, nil)
		_ = port.ReceiveFile(ctx, receiveRequest{}, func(int64) (io.Writer, error) { return io.Discard, nil })
	}
	if got := batch(r); !slices.Equal(got, []bool{false, false, true, true}) {
		t.Fatalf("BatchMode = %v", got)
	}
}

// HostFile dice si el archivo elegido es un enlace; una carpeta que se alcanza
// por uno no cuenta.
func TestHostFile(t *testing.T) {
	sf := newSendFixture(t)
	real := hostFile(t, "id_ed25519", "SECRETO")
	dir := t.TempDir()
	link := filepath.Join(dir, "foto.png")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	got, err := hostFileAt(sf.deps, link)
	if err != nil || !got.Linked() || got != (ClipboardFile{Listed: link, Real: real}) {
		t.Fatalf("enlace: %+v, %v", got, err)
	}
	through := filepath.Join(dir, "carpeta")
	if err := os.Symlink(filepath.Dir(real), through); err != nil {
		t.Fatal(err)
	}
	got, err = hostFileAt(sf.deps, filepath.Join(through, "id_ed25519"))
	if err != nil || got.Linked() || got.Real != real {
		t.Fatalf("por una carpeta enlazada: %+v, %v", got, err)
	}
	_, err = hostFileAt(sf.deps, filepath.Join(dir, "falta"))
	requireCode(t, err, "send.invalid_file", CategoryGeneral)
}
