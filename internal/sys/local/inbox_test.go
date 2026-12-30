package local

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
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

func openTestInbox(t *testing.T) (*Inbox, string) {
	t.Helper()
	root, dir := inboxRoot(t)
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	return in, dir
}

func entryNames(entries []InboxEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Name)
	}
	slices.Sort(out)
	return out
}

// reusable imita interaction.ReusableName para las pruebas del borde.
func reusable(name string) bool {
	if name == "" || name[0] == '.' {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func entryOf(t *testing.T, in *Inbox, name string) InboxEntry {
	t.Helper()
	entries, err := in.Entries()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no está %q en %v", name, entryNames(entries))
	return InboxEntry{}
}

// Dos listados seguidos sobre el mismo Inbox ven lo creado entre ellos: cada
// recorrido abre la carpeta de nuevo. Se omiten carpetas y enlaces.
func TestInboxEntries(t *testing.T) {
	in, dir := openTestInbox(t)
	outside := filepath.Join(t.TempDir(), "secreto")
	writeFile(t, outside, "x")
	writeFile(t, filepath.Join(dir, "a.png"), "aaa")
	if err := os.Mkdir(filepath.Join(dir, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "enlace")); err != nil {
		t.Fatal(err)
	}
	first, err := in.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if got := entryNames(first); !slices.Equal(got, []string{"a.png"}) {
		t.Fatalf("primer listado: %v", got)
	}
	if first[0].Size != 3 || first[0].ModTime.IsZero() || first[0].ID == (InboxEntryID{}) {
		t.Fatalf("entrada incompleta: %+v", first[0])
	}
	writeFile(t, filepath.Join(dir, "b\nc.txt"), "b")
	second, err := in.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if got := entryNames(second); !slices.Equal(got, []string{"a.png", "b\nc.txt"}) {
		t.Fatalf("segundo listado: %v", got)
	}
}

func TestInboxFindSame(t *testing.T) {
	sum := sha256.Sum256([]byte("igual"))
	size := int64(len("igual"))

	t.Run("prefiere el nombre propuesto y si no el primero por nombre", func(t *testing.T) {
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "b.png"), "igual")
		writeFile(t, filepath.Join(dir, "c.png"), "igual")
		writeFile(t, filepath.Join(dir, "a.png"), "otro!")
		got, err := in.FindSame(size, sum, "c.png", InboxEntryID{}, reusable)
		if err != nil || got != "c.png" {
			t.Fatalf("con preferido: %q, %v", got, err)
		}
		got, err = in.FindSame(size, sum, "x.png", InboxEntryID{}, reusable)
		if err != nil || got != "b.png" {
			t.Fatalf("sin preferido: %q, %v", got, err)
		}
	})

	t.Run("no encuentra el propio archivo excluido aunque tenga el nombre preferido", func(t *testing.T) {
		in, _ := openTestInbox(t)
		f, err := in.Create(func(int) string { return "foto.png" }, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString("igual")
		if err := f.Commit(); err != nil {
			t.Fatal(err)
		}
		got, err := in.FindSame(size, sum, "foto.png", f.ID(), reusable)
		if err != nil || got != "" {
			t.Fatalf("se encontró a sí mismo: %q, %v", got, err)
		}
	})

	t.Run("un enlace con el mismo contenido no se reusa y una carpeta se omite", func(t *testing.T) {
		in, dir := openTestInbox(t)
		outside := filepath.Join(t.TempDir(), "secreto")
		writeFile(t, outside, "igual")
		if err := os.Symlink(outside, filepath.Join(dir, "foto.png")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "carpeta"), 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := in.FindSame(size, sum, "foto.png", InboxEntryID{}, reusable)
		if err != nil || got != "" {
			t.Fatalf("reusó un enlace: %q, %v", got, err)
		}
		if data, _ := os.ReadFile(outside); string(data) != "igual" {
			t.Fatalf("el destino cambió: %q", data)
		}
	})

	t.Run("un candidato sin permiso de lectura no cuenta", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root lee sin permisos")
		}
		in, dir := openTestInbox(t)
		p := filepath.Join(dir, "a.png")
		writeFile(t, p, "igual")
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "b.png"), "igual")
		got, err := in.FindSame(size, sum, "a.png", InboxEntryID{}, reusable)
		if err != nil || got != "b.png" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("un nombre que yoby no crearía no se reusa", func(t *testing.T) {
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "mi foto.png"), "igual")
		writeFile(t, filepath.Join(dir, "a\nb.png"), "igual")
		writeFile(t, filepath.Join(dir, ".oculto"), "igual")
		got, err := in.FindSame(size, sum, "mi foto.png", InboxEntryID{}, reusable)
		if err != nil || got != "" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("mismo tamaño con otro contenido no es igual", func(t *testing.T) {
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "a.png"), "IGUAL")
		got, err := in.FindSame(size, sum, "a.png", InboxEntryID{}, reusable)
		if err != nil || got != "" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
}

func TestInboxRemove(t *testing.T) {
	t.Run("borra el elegido", func(t *testing.T) {
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "vieja.png"), "x")
		e := entryOf(t, in, "vieja.png")
		removed, err := in.Remove(e.Name, e.ID)
		if err != nil || !removed {
			t.Fatalf("removed=%v err=%v", removed, err)
		}
		if _, err := os.Lstat(filepath.Join(dir, "vieja.png")); !os.IsNotExist(err) {
			t.Fatalf("sigue: %v", err)
		}
		// Ya no está: omitido.
		removed, err = in.Remove(e.Name, e.ID)
		if err != nil || removed {
			t.Fatalf("ausente: removed=%v err=%v", removed, err)
		}
	})

	t.Run("un archivo reemplazado por renombrado se omite", func(t *testing.T) {
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "vieja.png"), "x")
		e := entryOf(t, in, "vieja.png")
		writeFile(t, filepath.Join(dir, "otro"), "del contenedor")
		if err := os.Rename(filepath.Join(dir, "otro"), filepath.Join(dir, "vieja.png")); err != nil {
			t.Fatal(err)
		}
		removed, err := in.Remove(e.Name, e.ID)
		if err != nil || removed {
			t.Fatalf("removed=%v err=%v", removed, err)
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "vieja.png")); string(data) != "del contenedor" {
			t.Fatalf("se tocó el reemplazo: %q", data)
		}
	})

	t.Run("un enlace en el nombre no se sigue", func(t *testing.T) {
		in, dir := openTestInbox(t)
		outside := filepath.Join(t.TempDir(), "secreto")
		writeFile(t, outside, "x")
		writeFile(t, filepath.Join(dir, "datos"), "x")
		e := entryOf(t, in, "datos")
		if err := os.Remove(filepath.Join(dir, "datos")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "datos")); err != nil {
			t.Fatal(err)
		}
		removed, err := in.Remove(e.Name, e.ID)
		if err != nil || removed {
			t.Fatalf("removed=%v err=%v", removed, err)
		}
		if _, err := os.Stat(outside); err != nil {
			t.Fatalf("el destino cambió: %v", err)
		}
	})

	t.Run("un nombre con barra o .. se rechaza", func(t *testing.T) {
		in, _ := openTestInbox(t)
		for _, bad := range []string{"../x", "a/b", "..", ".", ""} {
			if _, err := in.Remove(bad, InboxEntryID{Dev: 1, Ino: 1}); err == nil {
				t.Errorf("aceptó %q", bad)
			}
		}
	})

	t.Run("un error al observar devuelve error y no borra", func(t *testing.T) {
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "a.png"), "x")
		e := entryOf(t, in, "a.png")
		inboxObserveHook = func(string) error { return syscall.EIO }
		t.Cleanup(func() { inboxObserveHook = nil })
		removed, err := in.Remove(e.Name, e.ID)
		if !errors.Is(err, syscall.EIO) || removed {
			t.Fatalf("removed=%v err=%v", removed, err)
		}
		if _, err := os.Lstat(filepath.Join(dir, "a.png")); err != nil {
			t.Fatalf("se borró: %v", err)
		}
	})

	t.Run("un error al borrar devuelve error", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root borra sin permisos")
		}
		in, dir := openTestInbox(t)
		writeFile(t, filepath.Join(dir, "a.png"), "x")
		e := entryOf(t, in, "a.png")
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		removed, err := in.Remove(e.Name, e.ID)
		if err == nil || removed {
			t.Fatalf("removed=%v err=%v", removed, err)
		}
	})
}

// Un error al observar en Abort se devuelve: no se da por descartado lo que
// sigue en inbox/.
func TestInboxAbortErrorAlObservar(t *testing.T) {
	in, dir := openTestInbox(t)
	f, err := in.Create(candidates("dup"), 1)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("x")
	if err := f.Commit(); err != nil {
		t.Fatal(err)
	}
	inboxObserveHook = func(string) error { return syscall.EIO }
	t.Cleanup(func() { inboxObserveHook = nil })
	if err := f.Abort(); !errors.Is(err, syscall.EIO) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "dup.txt")); err != nil {
		t.Fatalf("se borró: %v", err)
	}
}

// Read lee solo el archivo que se listó, con un tope, y sin seguir lo que el
// contenedor ponga en su lugar.
func TestInboxRead(t *testing.T) {
	root, inbox := inboxRoot(t)
	p := filepath.Join(inbox, "nota.txt")
	outside := filepath.Join(t.TempDir(), "secreto")
	for path, content := range map[string]string{p: "0123456789", outside: "0123456789"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in, err := OpenInbox(root, "workspaces/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	entries, err := in.Entries()
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v, err = %v", entries, err)
	}
	e := entries[0]
	for limit, want := range map[int64]string{4: "0123", 10: "0123456789", 100: "0123456789"} {
		if got, err := in.Read(e, limit); err != nil || string(got) != want {
			t.Fatalf("tope %d: %q, %v", limit, got, err)
		}
	}
	if _, err := in.Read(InboxEntry{Name: "../nota.txt"}, 10); err == nil {
		t.Fatal("aceptó un nombre que escapa")
	}
	// El nombre lo pone el contenedor: en un error va escapado.
	if _, err := in.Read(InboxEntry{Name: "a\x1b[35m.txt"}, 10); err == nil || strings.Contains(err.Error(), "\x1b") || !strings.Contains(err.Error(), `a\x1b[35m.txt`) {
		t.Fatalf("error con el nombre sin escapar: %q", err)
	}
	if got := shownName("captura uno ñ.png"); got != "captura uno ñ.png" {
		t.Fatalf("un nombre normal cambió: %s", got)
	}

	restore := func() {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	for name, put := range map[string]func() error{
		"ausente":  func() error { return nil },
		"enlace":   func() error { return os.Symlink(outside, p) },
		"colgante": func() error { return os.Symlink("falta", p) },
		"carpeta":  func() error { return os.Mkdir(p, 0o755) },
		"fifo":     func() error { return syscall.Mkfifo(p, 0o644) },
		// Mismo tamaño y misma fecha: lo distingue la identidad. El original
		// sigue vivo en otro nombre, así que su inodo no se reutiliza.
		"otro archivo": func() error {
			if err := os.WriteFile(p, []byte("9876543210"), 0o644); err != nil {
				return err
			}
			return os.Chtimes(p, e.ModTime, e.ModTime)
		},
	} {
		t.Run(name, func(t *testing.T) {
			keep := filepath.Join(root, "original")
			if err := os.Rename(p, keep); err != nil {
				t.Fatal(err)
			}
			defer func() {
				restore()
				if err := os.Rename(keep, p); err != nil {
					t.Fatal(err)
				}
			}()
			if err := put(); err != nil {
				t.Fatal(err)
			}
			if got, err := in.Read(e, 100); !errors.Is(err, ErrInboxChanged) || got != nil {
				t.Fatalf("got %q, err = %v", got, err)
			}
		})
	}
	// El mismo archivo, escrito encima: cambian su tamaño y su fecha.
	if err := os.WriteFile(p, []byte("otro contenido"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Read(e, 100); !errors.Is(err, ErrInboxChanged) {
		t.Fatalf("err = %v", err)
	}
}
