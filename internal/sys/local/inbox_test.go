package local

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// inboxRoot crea una raíz con workspaces/ws/inbox y devuelve la raíz y la
// carpeta inbox/.
func inboxRoot(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	inbox := filepath.Join(root, "workspaces", "ws", "inbox")
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, inbox
}

func candidates(name string) func(int) string {
	return func(n int) string {
		if n == 0 {
			return name + ".txt"
		}
		return name + "-" + strconv.Itoa(n) + ".txt"
	}
}

func createInbox(t *testing.T, in *Inbox, name, content string) string {
	t.Helper()
	f, err := in.Create(candidates(name), 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := f.Commit(); err != nil {
		t.Fatal(err)
	}
	return f.Name
}

func TestInboxNombreLibreYPermisos(t *testing.T) {
	root, inbox := inboxRoot(t)
	if err := os.WriteFile(filepath.Join(inbox, "nota.txt"), []byte("previo"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if got := createInbox(t, in, "nota", "nuevo"); got != "nota-1.txt" {
		t.Fatalf("nombre = %q", got)
	}
	if data, _ := os.ReadFile(filepath.Join(inbox, "nota.txt")); string(data) != "previo" {
		t.Fatalf("el archivo previo cambió: %q", data)
	}
	st, err := os.Stat(filepath.Join(inbox, "nota-1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o644 {
		t.Fatalf("permisos = %v", st.Mode().Perm())
	}
	if data, _ := os.ReadFile(filepath.Join(inbox, "nota-1.txt")); string(data) != "nuevo" {
		t.Fatalf("contenido = %q", data)
	}
}

// Un enlace plantado (colgante o hacia un archivo de afuera) ocupa el nombre:
// se elige otro y el destino del enlace no cambia.
func TestInboxEnlacePlantado(t *testing.T) {
	root, inbox := inboxRoot(t)
	outside := filepath.Join(t.TempDir(), "secreto")
	if err := os.WriteFile(outside, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(inbox, "nota.txt")); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(t.TempDir(), "no-existe")
	if err := os.Symlink(dangling, filepath.Join(inbox, "nota-1.txt")); err != nil {
		t.Fatal(err)
	}
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if got := createInbox(t, in, "nota", "dato"); got != "nota-2.txt" {
		t.Fatalf("nombre = %q", got)
	}
	if data, _ := os.ReadFile(outside); string(data) != "original" {
		t.Fatalf("el destino del enlace cambió: %q", data)
	}
	if _, err := os.Lstat(dangling); !os.IsNotExist(err) {
		t.Fatalf("se creó el destino del enlace colgante: %v", err)
	}
}

// Si inbox/ o la carpeta del workspace es un enlace, no se abre: nada se
// escribe fuera de inbox/.
func TestInboxNoSigueEnlaces(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	ws := filepath.Join(root, "workspaces", "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "inbox")); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenInbox(root, "workspaces/ws"); err == nil || !strings.Contains(err.Error(), "no es una carpeta real") {
		t.Fatalf("err = %v", err)
	}
	if _, err := OpenInbox(root, "workspaces/../ws"); err == nil {
		t.Fatal("aceptó una ruta que escapa")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatalf("se escribió afuera: %v", entries)
	}
}

func TestInboxNombreInvalido(t *testing.T) {
	root, _ := inboxRoot(t)
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	for _, bad := range []string{"../x", "a/b", "", "..", "."} {
		if _, err := in.Create(func(int) string { return bad }, 1); err == nil {
			t.Errorf("aceptó %q", bad)
		}
	}
}

func TestInboxTopeDeIntentos(t *testing.T) {
	root, inbox := inboxRoot(t)
	for _, n := range []string{"a.txt", "a-1.txt", "a-2.txt"} {
		if err := os.WriteFile(filepath.Join(inbox, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := in.Create(candidates("a"), 2); !errors.Is(err, ErrInboxFull) {
		t.Fatalf("err = %v", err)
	}
}

// Abort borra el archivo a medio copiar, pero no uno que lo reemplazó.
func TestInboxAbort(t *testing.T) {
	root, inbox := inboxRoot(t)
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()

	f, err := in.Create(candidates("parcial"), 1)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("mitad")
	if err := f.Abort(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(inbox, "parcial.txt")); !os.IsNotExist(err) {
		t.Fatalf("quedó el archivo a medio copiar: %v", err)
	}

	f, err = in.Create(candidates("reemplazado"), 1)
	if err != nil {
		t.Fatal(err)
	}
	// El contenedor reemplaza el archivo por otro con el mismo nombre.
	other := filepath.Join(inbox, "otro")
	if err := os.WriteFile(other, []byte("del contenedor"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, filepath.Join(inbox, f.Name)); err != nil {
		t.Fatal(err)
	}
	if err := f.Abort(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(inbox, "reemplazado.txt")); err != nil || string(data) != "del contenedor" {
		t.Fatalf("Abort borró o cambió el reemplazo: %q, %v", data, err)
	}
}
