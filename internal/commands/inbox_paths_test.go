package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// listed es el archivo name de inbox/ de sf, como lo da InboxList.
func (sf *sendFixture) listed(t *testing.T, ws, name string) InboxFile {
	t.Helper()
	deps := defaultInboxDeps()
	deps.open = sf.deps.open
	list, err := inboxListAt(context.Background(), sf.fx.catalogDir, sf.fx.localFile, InboxOptions{Workspace: ws}, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list.Files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no está %q en %v", name, fileNames(list.Files))
	return InboxFile{}
}

func (sf *sendFixture) copyPath(ctx context.Context, opts InboxCopyOptions) (InboxCopyResult, error) {
	return inboxCopyPathAt(ctx, sf.fx.catalogDir, sf.fx.localFile, opts, sf.deps)
}

func TestInboxCopyPathInterna(t *testing.T) {
	sf := newSendFixture(t)
	res, err := sf.copyPath(context.Background(), InboxCopyOptions{Workspace: "api-fix", File: InboxFile{Name: "captura uno.png"}})
	if err != nil || res != (InboxCopyResult{Path: "/workspace/inbox/captura uno.png", Copied: true}) {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if !slices.Equal(sf.cb.written, []string{"/workspace/inbox/captura uno.png"}) {
		t.Fatalf("portapapeles = %q", sf.cb.written)
	}
	// Sin portapapeles, o si falla al escribir, la ruta se informa igual.
	for name, breakIt := range map[string]func(sf *sendFixture){
		"sin portapapeles": func(sf *sendFixture) {
			sf.deps.openClipboard = func() (sendClipboard, error) { return nil, clipboard.ErrUnavailable }
		},
		"solo lectura": func(sf *sendFixture) { sf.cb.canWrite = false },
		"falla":        func(sf *sendFixture) { sf.cb.textErr = errors.New("wl-copy: exit status 1") },
	} {
		t.Run(name, func(t *testing.T) {
			sf := newSendFixture(t)
			breakIt(sf)
			res, err := sf.copyPath(context.Background(), InboxCopyOptions{Workspace: "api-fix", File: InboxFile{Name: "a.png"}})
			if err != nil || res != (InboxCopyResult{Path: "/workspace/inbox/a.png"}) {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
		})
	}
}

// Un nombre con caracteres de control no se copia, ni la ruta interna ni la
// del host, y no se trae nada.
func TestInboxCopyPathNombreInseguro(t *testing.T) {
	for _, name := range []string{"a\nrm -rf ~", "a\x1b[31m", "a\u2028b", "a\xffb", "a\u009bb"} {
		for _, host := range []bool{false, true} {
			sf := newSendFixture(t)
			_, err := sf.copyPath(context.Background(), InboxCopyOptions{Workspace: "api-fix", File: InboxFile{Name: name}, Host: host})
			requireCode(t, err, "inbox.unsafe_name", CategoryGeneral)
			if strings.ContainsAny(err.Error(), "\n\x1b") {
				t.Fatalf("el mensaje lleva el nombre sin escapar: %q", err.Error())
			}
			if len(sf.cb.written) != 0 {
				t.Fatalf("portapapeles = %q", sf.cb.written)
			}
		}
	}
}

// En un target local es la ruta de inbox/, sin crear ninguna copia y con el
// contenedor apagado.
func TestInboxCopyPathHostLocal(t *testing.T) {
	sf := newSendFixture(t)
	sf.deps.open.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
		return nil, errors.New("no necesita el contenedor")
	}
	p := filepath.Join(sf.inbox, "captura.png")
	writeFixture(t, p, "PNG", 0o644)
	file := sf.listed(t, "api-fix", "captura.png")
	res, err := sf.copyPath(context.Background(), InboxCopyOptions{Workspace: "api-fix", File: file, Host: true})
	if err != nil || res != (InboxCopyResult{Path: p, Copied: true}) || !slices.Equal(sf.cb.written, []string{p}) {
		t.Fatalf("res = %+v, err = %v, portapapeles = %q", res, err, sf.cb.written)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	_, err = sf.copyPath(context.Background(), InboxCopyOptions{Workspace: "api-fix", File: file, Host: true})
	requireCode(t, err, "inbox.changed", CategoryGeneral)
	if len(sf.cb.written) != 1 {
		t.Fatalf("copió la ruta de un archivo que no está: %q", sf.cb.written)
	}
}

// En un target remoto se trae a la carpeta de descargas y se copia dónde
// quedó.
func TestInboxCopyPathHostRemoto(t *testing.T) {
	of := newHostOpenFixture(t, true)
	of.files["/workspace/inbox/captura.png"] = pngData
	writeFixture(t, filepath.Join(of.inbox, "captura.png"), pngData, 0o644)
	opts := InboxCopyOptions{Workspace: of.ws, File: of.listed(t, of.ws, "captura.png"), Host: true}
	res, err := of.copyPath(context.Background(), opts)
	want := filepath.Join(of.downloads(), "captura.png")
	if err != nil || res != (InboxCopyResult{Path: want, Copied: true, Received: true}) || !slices.Equal(of.cb.written, []string{want}) {
		t.Fatalf("res = %+v, err = %v, portapapeles = %q", res, err, of.cb.written)
	}
	if data, _ := os.ReadFile(want); string(data) != pngData {
		t.Fatalf("contenido = %q", data)
	}
	if len(of.desktop) != 0 || len(of.notified) != 0 {
		t.Fatalf("abrió o avisó: %q %q", of.desktop, of.notified)
	}
	// Sin portapapeles, queda traído y se dice dónde.
	of.cb.canWrite = false
	if res, err = of.copyPath(context.Background(), opts); err != nil || res.Copied || res.Path != filepath.Join(of.downloads(), "captura-1.png") {
		t.Fatalf("sin portapapeles: %+v, %v", res, err)
	}
}

// Lo que se trae o se abre es el archivo elegido: si otro tomó su lugar, con
// el mismo nombre, tamaño y fecha, no se trae nada.
func TestInboxTraerElElegido(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		of := newHostOpenFixture(t, remote)
		p := filepath.Join(of.inbox, "captura.png")
		of.files["/workspace/inbox/captura.png"] = pngData
		writeFixture(t, p, pngData, 0o644)
		file := of.listed(t, of.ws, "captura.png")
		open := ReceiveOptions{Workspace: of.ws, Path: "/workspace/inbox/captura.png", Inbox: &file, Downloads: true, Open: true}
		if res, err := of.receive(open); err != nil || res.Open != "viewer" {
			t.Fatalf("el elegido: %+v, %v", res, err)
		}

		// El original sigue vivo: su inodo no se reutiliza.
		if err := os.Rename(p, filepath.Join(filepath.Dir(of.inbox), "original")); err != nil {
			t.Fatal(err)
		}
		writeFixture(t, p, pngData, 0o644)
		if err := os.Chtimes(p, file.ModTime, file.ModTime); err != nil {
			t.Fatal(err)
		}
		other := of.listed(t, of.ws, "captura.png")
		if other.Size != file.Size || !other.ModTime.Equal(file.ModTime) {
			t.Fatalf("la prueba necesita dos archivos iguales: %+v y %+v", file, other)
		}
		if other.SameFile(file) || other.ID() == file.ID() {
			t.Fatal("no distingue dos archivos con el mismo nombre, tamaño y fecha")
		}
		_, err := of.receive(open)
		requireCode(t, err, "inbox.changed", CategoryGeneral)
		_, err = of.copyPath(context.Background(), InboxCopyOptions{Workspace: of.ws, File: file, Host: true})
		requireCode(t, err, "inbox.changed", CategoryGeneral)
		if entries, _ := os.ReadDir(of.downloads()); len(entries) != 1 || len(of.desktop) != 1 || len(of.cb.written) != 0 {
			t.Fatalf("descargas = %v, escritorio = %q, portapapeles = %q", entries, of.desktop, of.cb.written)
		}
	})
}

// Se comprueba inbox/ del target y se lee del contenedor: si su montaje viene
// de otra carpeta, no se trae nada.
func TestInboxTraerConOtroMontaje(t *testing.T) {
	forBothPorts(t, func(t *testing.T, remote bool) {
		of := newHostOpenFixture(t, remote)
		of.files["/workspace/inbox/nota.txt"] = "DOS"
		writeFixture(t, filepath.Join(of.inbox, "nota.txt"), "UNO", 0o644)
		file := of.listed(t, of.ws, "nota.txt")
		find := of.deps.open.dockerFindContainers
		of.deps.open.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
			found, err := find(ctx, labels)
			for i := range found {
				found[i].Mounts = slices.Clone(found[i].Mounts)
				found[i].Mounts[1].Source = "/tmp/otra-inbox"
			}
			return found, err
		}
		_, err := of.receive(ReceiveOptions{Workspace: of.ws, Path: "/workspace/inbox/nota.txt", Inbox: &file, Downloads: true, Open: true})
		requireCode(t, err, "workspace.inbox_mismatch", CategoryGeneral)
		if remote {
			_, err = of.copyPath(context.Background(), InboxCopyOptions{Workspace: of.ws, File: file, Host: true})
			requireCode(t, err, "workspace.inbox_mismatch", CategoryGeneral)
		}
		if entries, _ := os.ReadDir(of.downloads()); len(entries) != 0 || len(of.desktop) != 0 {
			t.Fatalf("descargas = %v, escritorio = %q", entries, of.desktop)
		}
	})
}
