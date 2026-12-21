package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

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
