package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// receiveFixture es sendFixture con un contenedor que tiene archivos en
// memoria, leídos con los argumentos que usa una recepción.
type receiveFixture struct {
	*sendFixture
	files map[string]string
	// cutAfter corta la lectura después de esos bytes (0: sin corte).
	cutAfter int
	reads    [][]string
}

func newReceiveFixture(t *testing.T) *receiveFixture {
	t.Helper()
	rf := &receiveFixture{sendFixture: newSendFixture(t), files: map[string]string{}}
	rf.deps.open.dockerExec = func(_ context.Context, container, user, workDir string, _ map[string]string, args ...string) (string, error) {
		rf.reads = append(rf.reads, append([]string{container, user, workDir}, args...))
		content, ok := rf.files[args[len(args)-1]]
		if !ok {
			return "", &local.CommandError{Op: "docker exec", ExitCode: receiveExitNotRegular}
		}
		return fmt.Sprintf("%d\n", len(content)), nil
	}
	rf.deps.open.dockerExecStream = func(_ context.Context, container, user, workDir string, _ map[string]string, stdout io.Writer, args ...string) error {
		rf.reads = append(rf.reads, append([]string{container, user, workDir}, args...))
		content := rf.files[args[len(args)-1]]
		if rf.cutAfter > 0 {
			_, _ = io.WriteString(stdout, content[:rf.cutAfter])
			return &local.CommandError{Op: "docker exec", ExitCode: 137, Output: "killed"}
		}
		_, err := io.WriteString(stdout, content)
		return err
	}
	return rf
}

func (rf *receiveFixture) receive(opts ReceiveOptions) (ReceiveResult, error) {
	return receiveAt(context.Background(), rf.fx.catalogDir, rf.fx.localFile, opts, rf.deps)
}

func TestReceiveTraerUnArchivo(t *testing.T) {
	rf := newReceiveFixture(t)
	rf.files["/workspace/repositories/api/out.png"] = "PNGDATA"
	dest := t.TempDir()
	rf.deps.getwd = func() (string, error) { return dest, nil }
	res, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "repositories/api/out.png"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(dest, "out.png") || res.Size != 7 || res.Source != "/workspace/repositories/api/out.png" {
		t.Fatalf("res = %+v", res)
	}
	if data, _ := os.ReadFile(res.Path); string(data) != "PNGDATA" {
		t.Fatalf("contenido = %q", data)
	}
	// Se lee como el usuario del contenedor.
	for _, r := range rf.reads {
		if r[0] != "cid" || r[1] != workspace.ContainerRemoteUser {
			t.Fatalf("lectura con %q", r)
		}
	}
	if last := rf.reads[len(rf.reads)-1]; !slices.Equal(last[3:], []string{"cat", "--", "/workspace/repositories/api/out.png"}) {
		t.Fatalf("lectura: %q", last)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 1 {
		t.Fatalf("quedó un temporal: %v", entries)
	}
}

func TestReceiveDestino(t *testing.T) {
	rf := newReceiveFixture(t)
	rf.files["/workspace/out.png"] = "X"
	dir := t.TempDir()
	res, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "/workspace/out.png", Destination: dir})
	if err != nil || res.Path != filepath.Join(dir, "out.png") {
		t.Fatalf("carpeta: %+v, %v", res, err)
	}
	res, err = rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "out.png", Destination: filepath.Join(dir, "informe.png")})
	if err != nil || res.Path != filepath.Join(dir, "informe.png") {
		t.Fatalf("archivo: %+v, %v", res, err)
	}
	rf.deps.getwd = func() (string, error) { return dir, nil }
	res, err = rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "out.png", Destination: "copia.png"})
	if err != nil || res.Path != filepath.Join(dir, "copia.png") {
		t.Fatalf("relativo: %+v, %v", res, err)
	}
	_, err = rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "out.png", Destination: filepath.Join(dir, "falta", "x.png")})
	requireCode(t, err, "receive.invalid_destination", CategoryGeneral)
}

// Destino ocupado: receive.exists sin tocar el archivo ni el contenedor.
func TestReceiveDestinoOcupado(t *testing.T) {
	rf := newReceiveFixture(t)
	rf.files["/workspace/out.png"] = "nuevo"
	dir := t.TempDir()
	writeFixture(t, filepath.Join(dir, "informe.png"), "previo", 0o644)
	_, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "out.png", Destination: filepath.Join(dir, "informe.png")})
	requireCode(t, err, "receive.exists", CategoryGeneral)
	if data, _ := os.ReadFile(filepath.Join(dir, "informe.png")); string(data) != "previo" {
		t.Fatalf("cambió: %q", data)
	}
	if len(rf.reads) != 0 {
		t.Fatalf("leyó el contenedor: %q", rf.reads)
	}
}

func TestReceiveArchivoInvalido(t *testing.T) {
	// El contenedor responde con el código del script para una ruta que
	// falta, una carpeta o un FIFO.
	rf := newReceiveFixture(t)
	dir := t.TempDir()
	for _, p := range []string{"falta.txt", "repositories", "fifo"} {
		_, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: p, Destination: dir})
		requireCode(t, err, "receive.invalid_file", CategoryGeneral)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("quedó algo: %v", entries)
	}
	// El script rechaza lo que no es un archivo regular legible.
	for _, want := range []string{`[ ! -f "$1" ]`, `[ ! -r "$1" ]`, "stat -L -c %s"} {
		if !strings.Contains(receiveStatScript, want) {
			t.Fatalf("el script no tiene %q: %s", want, receiveStatScript)
		}
	}
}

func TestReceiveOcupadoYContenedor(t *testing.T) {
	t.Run("workspace.busy", func(t *testing.T) {
		rf := newReceiveFixture(t)
		release, err := rf.deps.open.localTarget().LockWorkspace(testProject)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_, err = rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "out.png", Destination: t.TempDir()})
		requireCode(t, err, "workspace.busy", CategoryGeneral)
	})
	t.Run("contenedor de otra raíz", func(t *testing.T) {
		rf := newReceiveFixture(t)
		rf.deps.open.dockerFindContainers = findSequence(rf.fx.wsDir, []local.ContainerInfo{inboxContainer("/otra/workspaces/api-fix")})
		_, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "out.png", Destination: t.TempDir()})
		requireCode(t, err, "workspace.foreign_container", CategoryGeneral)
	})
	t.Run("sin workspace", func(t *testing.T) {
		rf := newReceiveFixture(t)
		_, err := rf.receive(ReceiveOptions{Path: "out.png"})
		requireCode(t, err, "workspace.not_specified", CategoryGeneral)
	})
}

// Un corte de la lectura no deja el archivo, y repetir el comando lo trae.
func TestReceiveCorteYReintento(t *testing.T) {
	rf := newReceiveFixture(t)
	rf.files["/workspace/video.mp4"] = "0123456789"
	rf.cutAfter = 4
	dir := t.TempDir()
	_, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "video.mp4", Destination: dir})
	requireCode(t, err, "receive.failed", CategoryGeneral)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("quedó algo: %v", entries)
	}
	rf.cutAfter = 0
	res, err := rf.receive(ReceiveOptions{Workspace: "api-fix", Path: "video.mp4", Destination: dir})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(res.Path); string(data) != "0123456789" {
		t.Fatalf("contenido = %q", data)
	}
}

// remoteReceiveFixture conecta api-remoto por el servidor en el mismo
// proceso, con las transferencias por el ssh en memoria.
func remoteReceiveFixture(t *testing.T, rf *receiveFixture, runner *transferRunner) {
	t.Helper()
	writeCatalog(t, rf.fx, map[string]string{"targets/remoto.toml": "id = \"remoto\"\nssh = \"srv-remoto\"\nroot = \"~/yoby\"\n"})
	home := t.TempDir()
	srvWs := filepath.Join(home, "yoby", "workspaces", "api-remoto")
	rf.inbox = filepath.Join(srvWs, "inbox")
	if err := os.MkdirAll(rf.inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	c := inboxContainer(srvWs)
	c.Labels[workspace.LabelComposeProject] = "yoby-1000-api-remoto"
	rf.deps.open.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		return []local.ContainerInfo{c}, nil
	}
	runner.handler = receiveHandler(containerReader{exec: rf.deps.open.dockerExec, stream: rf.deps.open.dockerExecStream})
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		lt := rf.deps.open.localTarget()
		lt.info = targetInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, UID: 1000, GID: 1000, Home: home}
		conn := connectRemote(t, lt)
		conn.port.runner = runner
		conn.port.copyPath = "/home/u/.cache/yoby/bin/yoby-abc"
		var once sync.Once
		conn.port.closeConn = func() error {
			once.Do(func() { _ = conn.toSrv.Close(); <-conn.done })
			return nil
		}
		return conn.port, nil
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
}

func TestReceiveRemoto(t *testing.T) {
	rf := newReceiveFixture(t)
	rf.files["/workspace/out.png"] = "PNGDATA"
	remoteReceiveFixture(t, rf, &transferRunner{noise: loginNoise})
	dir := t.TempDir()
	res, err := rf.receive(ReceiveOptions{Workspace: "api-remoto", Path: "out.png", Destination: dir})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(res.Path); string(data) != "PNGDATA" {
		t.Fatalf("contenido = %q", data)
	}
}

// Corte a la mitad en remoto: target.ssh_failed, sin archivo, y repetir el
// comando lo trae.
func TestReceiveRemotoCorte(t *testing.T) {
	rf := newReceiveFixture(t)
	rf.files["/workspace/video.mp4"] = string(make([]byte, 3<<20))
	runner := &transferRunner{noise: loginNoise, cutAfter: 1 << 20}
	remoteReceiveFixture(t, rf, runner)
	dir := t.TempDir()
	_, err := rf.receive(ReceiveOptions{Workspace: "api-remoto", Path: "video.mp4", Destination: dir})
	requireCode(t, err, "target.ssh_failed", CategoryGeneral)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("quedó algo: %v", entries)
	}
	runner.cutAfter = 0
	res, err := rf.receive(ReceiveOptions{Workspace: "api-remoto", Path: "video.mp4", Destination: dir})
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(res.Path); st.Size() != 3<<20 {
		t.Fatalf("tamaño = %d", st.Size())
	}
}

func TestReceiveRemotoOcupado(t *testing.T) {
	rf := newReceiveFixture(t)
	remoteReceiveFixture(t, rf, &transferRunner{})
	release, err := rf.deps.open.localTarget().LockWorkspace("yoby-1000-api-remoto")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = rf.receive(ReceiveOptions{Workspace: "api-remoto", Path: "out.png", Destination: t.TempDir()})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
}

// fullTemp es un temporal en un disco lleno.
type fullTemp struct{ discarded bool }

func (*fullTemp) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
func (*fullTemp) Publish(string) error      { return errors.New("no debía publicarse") }
func (f *fullTemp) Discard() error          { f.discarded = true; return nil }
func (*fullTemp) PublishFree(func(int) string, int) (string, error) {
	return "", errors.New("no debía publicarse")
}

// Disco lleno en el host: receive.invalid_destination en los dos puertos, y
// el temporal se descarta.
func TestReceiveDiscoLleno(t *testing.T) {
	for _, remoto := range []bool{false, true} {
		t.Run(fmt.Sprintf("remoto=%v", remoto), func(t *testing.T) {
			rf := newReceiveFixture(t)
			rf.files["/workspace/out.png"] = strings.Repeat("x", 1<<20)
			ws := "api-fix"
			if remoto {
				remoteReceiveFixture(t, rf, &transferRunner{noise: loginNoise})
				ws = "api-remoto"
			}
			temp := &fullTemp{}
			rf.deps.createReceiveTemp = func(string) (receiveTemp, error) { return temp, nil }
			_, err := rf.receive(ReceiveOptions{Workspace: ws, Path: "out.png", Destination: t.TempDir()})
			requireCode(t, err, "receive.invalid_destination", CategoryGeneral)
			if !temp.discarded {
				t.Fatal("el temporal no se descartó")
			}
		})
	}
}

// Recibir al portapapeles (ADR-0029), en local y en remoto.
func TestReceivePortapapeles(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01datos de la imagen"
	setups := map[string]func(t *testing.T, rf *receiveFixture) string{
		"local": func(t *testing.T, rf *receiveFixture) string { return "api-fix" },
		"remoto": func(t *testing.T, rf *receiveFixture) string {
			remoteReceiveFixture(t, rf, &transferRunner{noise: loginNoise})
			return "api-remoto"
		},
	}
	for name, setup := range setups {
		t.Run(name, func(t *testing.T) {
			t.Run("Una imagen", func(t *testing.T) {
				rf := newReceiveFixture(t)
				ws := setup(t, rf)
				rf.files["/workspace/out.png"] = png
				dir := t.TempDir()
				rf.deps.getwd = func() (string, error) { return dir, nil }
				res, err := rf.receive(ReceiveOptions{Workspace: ws, Path: "out.png", Clipboard: true})
				if err != nil {
					t.Fatal(err)
				}
				if data, _ := os.ReadFile(filepath.Join(dir, "out.png")); string(data) != png {
					t.Fatalf("archivo = %q", data)
				}
				if len(rf.cb.writtenData) != 1 || rf.cb.writtenData[0].mime != "image/png" || string(rf.cb.writtenData[0].data) != png {
					t.Fatalf("portapapeles = %q", rf.cb.writtenData)
				}
				if res.ClipboardType != "image/png" || !strings.Contains(res.Text(), "como image/png") {
					t.Fatalf("res = %+v", res)
				}
			})
			t.Run("Otro archivo", func(t *testing.T) {
				rf := newReceiveFixture(t)
				ws := setup(t, rf)
				rf.files["/workspace/informe.pdf"] = "%PDF-1.7"
				// Un .png que no es una imagen también va como referencia.
				rf.files["/workspace/falso.png"] = "no soy una imagen"
				dir := filepath.Join(t.TempDir(), "mis descargas")
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				rf.deps.getwd = func() (string, error) { return dir, nil }
				for _, file := range []string{"informe.pdf", "falso.png"} {
					res, err := rf.receive(ReceiveOptions{Workspace: ws, Path: file, Clipboard: true})
					if err != nil {
						t.Fatal(err)
					}
					want := "file://" + strings.ReplaceAll(filepath.Join(dir, file), " ", "%20") + "\r\n"
					last := rf.cb.writtenData[len(rf.cb.writtenData)-1]
					if res.ClipboardType != "text/uri-list" || last.mime != "text/uri-list" || string(last.data) != want {
						t.Fatalf("%s: res = %+v, portapapeles = %q (%s)", file, res, last.data, last.mime)
					}
				}
			})
			t.Run("Sin portapapeles", func(t *testing.T) {
				rf := newReceiveFixture(t)
				ws := setup(t, rf)
				rf.files["/workspace/out.png"] = png
				dir := t.TempDir()
				rf.deps.openClipboard = func() (sendClipboard, error) { return nil, errors.New("no hay wl-copy ni xclip") }
				_, err := rf.receive(ReceiveOptions{Workspace: ws, Path: "out.png", Destination: dir, Clipboard: true})
				requireCode(t, err, "clipboard.unavailable", CategoryGeneral)
				final := filepath.Join(dir, "out.png")
				if !strings.Contains(err.Error(), final) {
					t.Fatalf("el mensaje no dice dónde quedó: %v", err)
				}
				if data, _ := os.ReadFile(final); string(data) != png {
					t.Fatalf("archivo = %q", data)
				}
			})
			t.Run("El escritor falla después de publicar", func(t *testing.T) {
				rf := newReceiveFixture(t)
				ws := setup(t, rf)
				rf.files["/workspace/out.png"] = png
				dir := t.TempDir()
				rf.cb.writeErr = errors.New("wl-copy: exit status 1")
				_, err := rf.receive(ReceiveOptions{Workspace: ws, Path: "out.png", Destination: dir, Clipboard: true})
				requireCode(t, err, "clipboard.unavailable", CategoryGeneral)
				final := filepath.Join(dir, "out.png")
				if !strings.Contains(err.Error(), final) {
					t.Fatalf("el mensaje no dice dónde quedó: %v", err)
				}
				if data, _ := os.ReadFile(final); string(data) != png {
					t.Fatalf("archivo = %q", data)
				}
			})
		})
	}
}

// hostOpenFixture es pointedFixture con el home, la carpeta de descargas y el
// escritorio del host falsos. Cada acción del escritorio anota si la
// exclusión del workspace estaba libre.
type hostOpenFixture struct {
	*pointedFixture
	home       string
	project    string
	desktop    []string
	freeAt     map[string]bool
	choose     string
	chooseEr   error
	openErr    error
	choices    [][]clipboard.Action
	noImageApp bool
}

func newHostOpenFixture(t *testing.T, remote bool) *hostOpenFixture {
	t.Helper()
	of := &hostOpenFixture{pointedFixture: newPointedFixture(t, remote), home: t.TempDir(), project: testProject, freeAt: map[string]bool{}}
	if remote {
		of.project = "yoby-1000-api-remoto"
	}
	cfg := filepath.Join(of.home, ".config")
	writeFixture(t, filepath.Join(cfg, "user-dirs.dirs"), "XDG_DOWNLOAD_DIR=\"$HOME/Descargas\"\n", 0o644)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	of.deps.userHome = func() (string, error) { return of.home, nil }
	record := func(what string) func(context.Context, string) error {
		return func(_ context.Context, p string) error {
			of.desktop = append(of.desktop, what+" "+p)
			of.freeAt[what] = of.lockFree(t)
			return of.openErr
		}
	}
	of.deps.desktopOpen = record("open")
	of.deps.desktopOpenAsText = record("text")
	of.deps.desktopOpenAsImage = func(ctx context.Context, p string) error {
		if of.noImageApp {
			return desktop.ErrNoImageApp
		}
		return record("image")(ctx, p)
	}
	of.deps.desktopShowFolder = record("folder")
	of.deps.notifyChoose = func(_ context.Context, summary, body string, _ bool, actions []clipboard.Action) (string, error) {
		of.choices = append(of.choices, actions)
		of.notified = append(of.notified, summary+"|"+body)
		of.freeAt["choose"] = of.lockFree(t)
		return of.choose, of.chooseEr
	}
	notify := of.deps.notify
	of.deps.notify = func(ctx context.Context, summary, body string, critical bool) error {
		of.freeAt["notify"] = of.lockFree(t)
		return notify(ctx, summary, body, critical)
	}
	return of
}

// lockFree dice si la exclusión del workspace está libre.
func (of *hostOpenFixture) lockFree(t *testing.T) bool {
	t.Helper()
	release, err := of.deps.open.localTarget().LockWorkspace(of.project)
	if err != nil {
		return false
	}
	release()
	return true
}

func (of *hostOpenFixture) receive(opts ReceiveOptions) (ReceiveResult, error) {
	if opts.Workspace == "" {
		opts.Workspace = of.ws
	}
	return receiveAt(context.Background(), of.fx.catalogDir, of.fx.localFile, opts, of.deps)
}

func (of *hostOpenFixture) downloads() string {
	return filepath.Join(of.home, "Descargas", "yoby", of.ws)
}

const (
	pngData = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	elfData = "\x7fELF\x02\x01\x01\x00\x00\x00"
)

func TestReceiveDescargas(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		of := newHostOpenFixture(t, remote)
		of.files["/workspace/repositories/api/out.png"] = pngData
		res, err := of.receive(ReceiveOptions{Path: "repositories/api/out.png", Downloads: true})
		if err != nil || res.Path != filepath.Join(of.downloads(), "out.png") {
			t.Fatalf("primera descarga: %+v, %v", res, err)
		}
		// Nombre ocupado: out-1.png, en el resultado, en el portapapeles y al abrir.
		res, err = of.receive(ReceiveOptions{Path: "repositories/api/out.png", Downloads: true, Clipboard: true, Open: true})
		want := filepath.Join(of.downloads(), "out-1.png")
		if err != nil || res.Path != want {
			t.Fatalf("nombre ocupado: %+v, %v", res, err)
		}
		if data, _ := os.ReadFile(filepath.Join(of.downloads(), "out.png")); string(data) != pngData {
			t.Fatal("out.png cambió")
		}
		if n := len(of.cb.writtenData); n != 1 || of.cb.writtenData[0].mime != "image/png" {
			t.Fatalf("portapapeles: %+v", of.cb.writtenData)
		}
		if !slices.Equal(of.desktop, []string{"open " + want}) || res.Open != "viewer" {
			t.Fatalf("abierto: %q, %q", of.desktop, res.Open)
		}
		info, err := os.Stat(want)
		// 0644 es el máximo: la umask puede recortarlo, nunca ejecutable.
		if err != nil || info.Mode().Perm()&^0o644 != 0 || info.Mode().Perm()&0o600 != 0o600 {
			t.Fatalf("permisos: %v %v", info, err)
		}
	})
}

func TestReceiveDescargasDelWorkspace(t *testing.T) {
	of := newHostOpenFixture(t, false)
	of.files["/workspace/out.png"] = pngData
	writeFixture(t, of.fx.localFile, "this_target = \"laptop\"\n\n[interaction.workspaces.api-fix]\ndownloads = \"~/proyectos/api/bajadas\"\n", 0o644)
	res, err := of.receive(ReceiveOptions{Path: "out.png", Downloads: true})
	if err != nil || res.Path != filepath.Join(of.home, "proyectos", "api", "bajadas", "out.png") {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestReceiveDestinoConDescargas(t *testing.T) {
	of := newHostOpenFixture(t, false)
	_, err := of.receive(ReceiveOptions{Path: "out.png", Downloads: true, Destination: t.TempDir()})
	requireCode(t, err, "usage.invalid_flag", CategoryUsage)
	if len(of.execs) != 0 {
		t.Fatalf("se conectó: %q", of.execs)
	}
}

func TestReceiveAbrirPorTipo(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		cases := []struct {
			file, content, kind, action string
		}{
			{"out.png", pngData, "viewer", "open"},
			{"deploy.sh", "#!/bin/sh\necho hola\n", "text", "text"},
			{"index.html", "<!doctype html><p>hola</p>\n", "text", "text"},
			{"logo.svg", "<svg xmlns=\"http://www.w3.org/2000/svg\"><script>alert(1)</script></svg>\n", "image", "image"},
			{"foto.desktop", pngData, "none", ""},
			{"herramienta", elfData, "none", ""},
		}
		for _, c := range cases {
			of := newHostOpenFixture(t, remote)
			of.files["/workspace/"+c.file] = c.content
			res, err := of.receive(ReceiveOptions{Path: c.file, Downloads: true, Open: true})
			if err != nil || res.Open != c.kind {
				t.Fatalf("%s: %+v, %v", c.file, res, err)
			}
			final := filepath.Join(of.downloads(), c.file)
			if c.action != "" {
				if !slices.Equal(of.desktop, []string{c.action + " " + final}) {
					t.Fatalf("%s: escritorio %q", c.file, of.desktop)
				}
			} else {
				if len(of.desktop) != 0 {
					t.Fatalf("%s: se abrió: %q", c.file, of.desktop)
				}
				if len(of.choices) != 1 || len(of.choices[0]) != 2 || of.choices[0][0].Label != "Abrir como texto" || of.choices[0][1].Label != "Mostrar carpeta" {
					t.Fatalf("%s: botones %+v", c.file, of.choices)
				}
			}
			if c.kind == "text" && slices.ContainsFunc(of.desktop, func(d string) bool { return strings.HasPrefix(d, "open ") }) {
				t.Fatalf("%s: texto con xdg-open", c.file)
			}
			// En texto y en --json.
			if !strings.Contains(res.Text(), map[string]string{"viewer": "visor", "text": "como texto", "image": "imágenes", "none": "No se abrió"}[c.kind]) {
				t.Fatalf("%s: texto %q", c.file, res.Text())
			}
			if data, _ := json.Marshal(res); !strings.Contains(string(data), `"open":"`+c.kind+`"`) {
				t.Fatalf("%s: json %s", c.file, data)
			}
		}
	})
}

func TestReceiveBotones(t *testing.T) {
	of := newHostOpenFixture(t, false)
	of.files["/workspace/herramienta"] = elfData
	of.choose = actionOpenText
	res, err := of.receive(ReceiveOptions{Path: "herramienta", Downloads: true, Open: true})
	if err != nil || res.Open != string(interaction.OpenText) {
		t.Fatalf("abrir como texto: %+v, %v", res, err)
	}
	final := filepath.Join(of.downloads(), "herramienta")
	of.choose = actionShowFolder
	if res, err = of.receive(ReceiveOptions{Path: "herramienta", Downloads: true, Open: true}); err != nil || res.Open != string(interaction.OpenNone) {
		t.Fatalf("mostrar carpeta: %+v, %v", res, err)
	}
	if !slices.Equal(of.desktop, []string{"text " + final, "folder " + of.downloads()}) {
		t.Fatalf("escritorio: %q", of.desktop)
	}
	// Quien lo pide (la TUI) sabe dónde quedó antes de esperar los botones.
	var kept []string
	of.choose = ""
	if _, err = of.receive(ReceiveOptions{Path: "herramienta", Downloads: true, Open: true, Kept: func(p string) {
		if len(of.choices) != 2 {
			t.Errorf("avisó después de preguntar: %d", len(of.choices))
		}
		kept = append(kept, p)
	}}); err != nil || !slices.Equal(kept, []string{filepath.Join(of.downloads(), "herramienta-2")}) {
		t.Fatalf("aviso = %q, err = %v", kept, err)
	}
	// Un demonio sin botones: solo se avisa.
	of.choose, of.chooseEr = "", clipboard.ErrNoConfirmation
	of.notified = nil
	if _, err := of.receive(ReceiveOptions{Path: "herramienta", Downloads: true, Open: true}); err != nil {
		t.Fatal(err)
	}
	if len(of.notified) != 2 || !strings.HasPrefix(of.notified[1], "Descargado sin abrir · api-fix|herramienta-3 quedó en ~/Descargas/yoby/api-fix.") {
		t.Fatalf("aviso: %q", of.notified)
	}
}

func TestReceiveSinEditorDeTexto(t *testing.T) {
	// Sin editor de texto, el aviso dice que el archivo quedó y por qué no se
	// abrió, sin MIME ni código.
	of := newHostOpenFixture(t, false)
	of.files["/workspace/notas.txt"] = "hola\n"
	of.deps.desktopOpenAsText = func(context.Context, string) error { return desktop.ErrNoTextApp }
	_, err := of.receive(ReceiveOptions{Path: "notas.txt", Downloads: true, Open: true, Notify: true})
	requireCode(t, err, "open.failed", CategoryGeneral)
	want := "Descargado sin abrir · api-fix|El archivo quedó en ~/Descargas/yoby/api-fix/notas.txt, pero no se pudo abrir: el escritorio no tiene un editor de texto predeterminado que no sea un navegador."
	if len(of.notified) != 1 || of.notified[0] != want {
		t.Fatalf("aviso: %q", of.notified)
	}
}

func TestReceiveAbrirFalla(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		of := newHostOpenFixture(t, remote)
		of.files["/workspace/mal\tnombre.png"] = pngData
		of.openErr = errors.New("sin aplicación")
		res, err := of.receive(ReceiveOptions{Path: "mal\tnombre.png", Downloads: true, Open: true})
		requireCode(t, err, "open.failed", CategoryGeneral)
		final := filepath.Join(of.downloads(), "mal\tnombre.png")
		if res.Path != final || !strings.Contains(err.Error(), interaction.DisplayPath(final)) || strings.Contains(err.Error(), "\t") {
			t.Fatalf("res %+v, err %v", res, err)
		}
		if _, statErr := os.Stat(final); statErr != nil {
			t.Fatalf("el archivo debía quedar: %v", statErr)
		}
		// La exclusión estaba libre al abrir, aunque abrir falló.
		if !of.freeAt["open"] {
			t.Fatal("abrió con la exclusión tomada")
		}
	})
}

// exclusionTemp es un temporal que anota si la exclusión estaba tomada al
// publicar.
type exclusionTemp struct {
	receiveTemp
	held func() bool
	seen *bool
}

func (e exclusionTemp) PublishFree(c func(int) string, max int) (string, error) {
	*e.seen = e.held()
	return e.receiveTemp.PublishFree(c, max)
}

func TestReceiveExclusion(t *testing.T) {
	of := newHostOpenFixture(t, false)
	of.files["/workspace/herramienta"] = elfData
	var heldAtPublish bool
	of.deps.createReceiveTemp = func(dir string) (receiveTemp, error) {
		temp, err := local.CreateReceiveTemp(dir)
		return exclusionTemp{receiveTemp: temp, held: func() bool { return !of.lockFree(t) }, seen: &heldAtPublish}, err
	}
	var heldAtCopy bool
	openCB := of.deps.openClipboard
	of.deps.openClipboard = func() (sendClipboard, error) {
		heldAtCopy = !of.lockFree(t)
		return openCB()
	}
	if _, err := of.receive(ReceiveOptions{Path: "herramienta", Downloads: true, Clipboard: true, Open: true, Notify: true}); err != nil {
		t.Fatal(err)
	}
	if !heldAtPublish || !heldAtCopy {
		t.Fatalf("exclusión al publicar %v, al copiar %v", heldAtPublish, heldAtCopy)
	}
	if !of.freeAt["choose"] {
		t.Fatal("la notificación con botones esperó con la exclusión tomada")
	}

	of.files["/workspace/out.png"] = pngData
	if _, err := of.receive(ReceiveOptions{Path: "out.png", Downloads: true, Open: true, Notify: true}); err != nil {
		t.Fatal(err)
	}
	if !of.freeAt["open"] || !of.freeAt["notify"] {
		t.Fatalf("exclusión al abrir o notificar: %v", of.freeAt)
	}
}

func TestReceiveNotify(t *testing.T) {
	of := newHostOpenFixture(t, false)
	of.files["/workspace/a&b<c>.png"] = pngData
	if _, err := of.receive(ReceiveOptions{Path: "a&b<c>.png", Downloads: true, Notify: true}); err != nil {
		t.Fatal(err)
	}
	if len(of.notified) != 1 || !strings.Contains(of.notified[0], "a&amp;b&lt;c&gt;.png") || strings.Contains(of.notified[0], "a&b") {
		t.Fatalf("notificación: %q", of.notified)
	}
	of.notified = nil
	_, err := of.receive(ReceiveOptions{Path: "no/existe.txt", FromPane: true, Downloads: true, Notify: true})
	requireCode(t, err, "path.not_found", CategoryGeneral)
	if len(of.notified) != 1 || of.notified[0] != "No se pudo traer · api-fix|La ruta no/existe.txt no está en la carpeta del panel ni en los repositorios del workspace." {
		t.Fatalf("notificación del error: %q", of.notified)
	}
	if _, statErr := os.Stat(of.downloads()); statErr == nil {
		entries, _ := os.ReadDir(of.downloads())
		if len(entries) != 1 {
			t.Fatalf("escribió en el host: %v", entries)
		}
	}
}

func TestReceiveDesdeElPanel(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		of := newHostOpenFixture(t, remote)
		of.panes[0]["pane_cwd"] = "/workspace/repositories/api"
		of.files["/workspace/repositories/api/out/informe.pdf"] = "%PDF-1.7\n"
		res, err := of.receive(ReceiveOptions{Path: "out/informe.pdf:3", FromPane: true, Downloads: true})
		if err != nil || res.Source != "/workspace/repositories/api/out/informe.pdf" || res.Path != filepath.Join(of.downloads(), "informe.pdf") {
			t.Fatalf("%+v, %v", res, err)
		}
		// Sin --downloads, al destino indicado, con el control de ocupado.
		dest := t.TempDir()
		writeFixture(t, filepath.Join(dest, "informe.pdf"), "previo", 0o644)
		_, err = of.receive(ReceiveOptions{Path: "out/informe.pdf", FromPane: true, Destination: dest})
		requireCode(t, err, "receive.exists", CategoryGeneral)
	})
}

func TestReceiveDesdeElPanelConLane(t *testing.T) {
	of := newHostOpenFixture(t, false)
	of.env["YOBY_LANE"] = "fix-1"
	of.panes[0]["pane_cwd"] = "/workspace/repositories/api"
	of.files["/workspace/repositories/api/README.md"] = "api"
	of.files["/workspace/repositories/web/README.md"] = "web"
	// Con una lane se salta la carpeta del panel: los dos repositorios
	// empatan.
	_, err := of.receive(ReceiveOptions{Path: "README.md", FromPane: true, Downloads: true})
	requireCode(t, err, "path.ambiguous", CategoryGeneral)
	for _, e := range of.execs {
		if slices.Contains(e, "list-clients") {
			t.Fatalf("preguntó por la sesión: %q", e)
		}
	}
}

// ADR-0046, «Rutas señaladas»: desde el tab de un worktree una relativa
// falla con path.ambiguous sin buscarla, y una absoluta se trae.
func TestReceiveDesdeElTabDeUnWorktree(t *testing.T) {
	setup := func(t *testing.T) *hostOpenFixture {
		of := newHostOpenFixture(t, false)
		of.deps.worktreeTab = func(_ context.Context, ws string) bool { return ws == "api-fix" }
		of.files["/workspace/worktrees/fix-login/api/informe.pdf"] = "wt"
		of.files["/workspace/repositories/api/informe.pdf"] = "main"
		return of
	}
	t.Run("relativa del panel", func(t *testing.T) {
		of := setup(t)
		_, err := of.receive(ReceiveOptions{Path: "informe.pdf", FromPane: true, Downloads: true})
		requireCode(t, err, "path.ambiguous", CategoryGeneral)
		if len(of.execs) != 0 {
			t.Fatalf("se conectó: %q", of.execs)
		}
		if entries, _ := os.ReadDir(of.downloads()); len(entries) != 0 {
			t.Fatalf("trajo algo: %v", entries)
		}
	})
	t.Run("relativa del portapapeles", func(t *testing.T) {
		of := setup(t)
		of.cb.types = []string{"text/plain;charset=utf-8"}
		of.cb.data = map[string][]byte{"text/plain;charset=utf-8": []byte("informe.pdf\n")}
		_, err := of.receive(ReceiveOptions{FromClipboard: true, Downloads: true})
		requireCode(t, err, "path.ambiguous", CategoryGeneral)
	})
	t.Run("absoluta del portapapeles", func(t *testing.T) {
		of := setup(t)
		of.cb.types = []string{"text/plain;charset=utf-8"}
		of.cb.data = map[string][]byte{"text/plain;charset=utf-8": []byte("/workspace/worktrees/fix-login/api/informe.pdf\n")}
		res, err := of.receive(ReceiveOptions{FromClipboard: true, Downloads: true})
		if err != nil || res.Path != filepath.Join(of.downloads(), "informe.pdf") {
			t.Fatalf("%+v, %v", res, err)
		}
		if data, _ := os.ReadFile(res.Path); string(data) != "wt" {
			t.Errorf("trajo %q", data)
		}
	})
	t.Run("sin señalar, como siempre", func(t *testing.T) {
		of := setup(t)
		if _, err := of.receive(ReceiveOptions{Path: "/workspace/repositories/api/informe.pdf", Downloads: true}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReceiveDesdeElPortapapeles(t *testing.T) {
	of := newHostOpenFixture(t, false)
	of.cb.types = []string{"text/plain;charset=utf-8"}
	of.cb.data = map[string][]byte{"text/plain;charset=utf-8": []byte("/workspace/repositories/api/out.png\n")}
	of.files["/workspace/repositories/api/out.png"] = pngData
	res, err := of.receive(ReceiveOptions{FromClipboard: true, Downloads: true})
	if err != nil || res.Path != filepath.Join(of.downloads(), "out.png") {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestReceiveSVGSinAplicacionDeImagenes(t *testing.T) {
	// La aplicación de image/png es un navegador o no existe: el SVG no se
	// abre, y se ofrecen los botones de los tipos que no se abren.
	of := newHostOpenFixture(t, false)
	of.noImageApp = true
	of.files["/workspace/logo.svg"] = "<svg/>\n"
	res, err := of.receive(ReceiveOptions{Path: "logo.svg", Downloads: true, Open: true})
	if err != nil || res.Open != "none" {
		t.Fatalf("%+v, %v", res, err)
	}
	if len(of.desktop) != 0 || len(of.choices) != 1 || of.choices[0][0].Label != "Abrir como texto" {
		t.Fatalf("escritorio %q, botones %+v", of.desktop, of.choices)
	}
}

func TestViewBinarioDescargarYAbrir(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		of := newHostOpenFixture(t, remote)
		of.files["/workspace/repositories/api/out/diagrama.png"] = pngData
		view := func() error {
			_, err := viewAt(context.Background(), of.fx.catalogDir, of.fx.localFile,
				ViewOptions{Workspace: of.ws, Path: "/workspace/repositories/api/out/diagrama.png", Notify: true}, of.deps)
			return err
		}

		// Sin elegir: solo la notificación con el botón, después de soltar
		// la exclusión; no se descarga nada.
		requireCode(t, view(), "view.binary", CategoryGeneral)
		if len(of.choices) != 1 || len(of.choices[0]) != 1 || of.choices[0][0].Label != "Descargar y abrir" ||
			!strings.HasPrefix(of.notified[0], "No se abre en el editor · "+of.ws+"|diagrama.png es un archivo binario") || !of.freeAt["choose"] {
			t.Fatalf("notificación %q, botones %+v, libre %v", of.notified, of.choices, of.freeAt)
		}
		if _, err := os.Stat(of.downloads()); err == nil {
			t.Fatal("se descargó sin elegirlo")
		}

		// Al elegirlo: se descarga, se abre con su visor y se notifica.
		of.choose, of.notified, of.choices = actionDownloadOpen, nil, nil
		requireCode(t, view(), "view.binary", CategoryGeneral)
		final := filepath.Join(of.downloads(), "diagrama.png")
		if data, err := os.ReadFile(final); err != nil || string(data) != pngData {
			t.Fatalf("descargado: %q, %v", data, err)
		}
		if !slices.Equal(of.desktop, []string{"open " + final}) {
			t.Fatalf("escritorio %q", of.desktop)
		}
		if len(of.notified) != 2 || of.notified[1] != "Abierto en el host · "+of.ws+"|diagrama.png (16 B) quedó en ~/Descargas/yoby/"+of.ws+". Se abrió con su visor." {
			t.Fatalf("notificaciones %q", of.notified)
		}

		// Un demonio sin botones: solo avisa, con el código.
		of.choose, of.chooseEr, of.notified = "", clipboard.ErrNoConfirmation, nil
		requireCode(t, view(), "view.binary", CategoryGeneral)
		if len(of.notified) != 2 || of.notified[1] != "No se abre en el editor · "+of.ws+"|diagrama.png es un archivo binario. Puedes descargarlo y abrirlo en el host." {
			t.Fatalf("aviso %q", of.notified)
		}
	})
}

func TestReceiveDescargasSinUserDirs(t *testing.T) {
	// Con la carpeta del workspace en local.toml, receive --downloads no lee
	// user-dirs.dirs, aunque sea ilegible.
	of := newHostOpenFixture(t, false)
	userDirs := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "user-dirs.dirs")
	if err := os.Remove(userDirs); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(userDirs, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "bajadas")
	data, err := os.ReadFile(of.fx.localFile)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, of.fx.localFile, string(data)+"\n[interaction.workspaces."+of.ws+"]\ndownloads = \""+dest+"\"\n", 0o600)
	of.files["/workspace/out.png"] = pngData
	res, err := of.receive(ReceiveOptions{Path: "out.png", Downloads: true})
	if err != nil || res.Path != filepath.Join(dest, "out.png") {
		t.Fatalf("%+v, %v", res, err)
	}
	_, err = of.receive(ReceiveOptions{Path: "out.png", Downloads: true, Workspace: of.ws})
	if err != nil {
		t.Fatalf("segunda descarga: %v", err)
	}
}

func TestPublishCause(t *testing.T) {
	// La causa de un error de publicación no repite la ruta, que puede
	// tener un salto de línea.
	cause := syscall.ENAMETOOLONG
	for _, err := range []error{
		&os.LinkError{Op: "rename", Old: "/tmp/.x", New: "/d/x\n<b>.png", Err: cause},
		&fs.PathError{Op: "open", Path: "/d/x\n.png", Err: cause},
	} {
		if got := publishCause(err); got != cause {
			t.Errorf("publishCause(%v) = %v", err, got)
		}
	}
}
