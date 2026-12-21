package local

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestOpenHostFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, size, err := OpenHostFile(file)
	if err != nil || size != 4 {
		t.Fatalf("size = %d, err = %v", size, err)
	}
	data, _ := io.ReadAll(f)
	f.Close()
	if string(data) != "hola" {
		t.Fatalf("contenido %q", data)
	}

	if _, _, err := OpenHostFile(dir); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("carpeta: %v", err)
	}
	if _, _, err := OpenHostFile(filepath.Join(dir, "falta")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("falta: %v", err)
	}
	// Un FIFO sin escritor no bloquea.
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenHostFile(fifo); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("fifo: %v", err)
	}
}

func TestReceiveFilePublish(t *testing.T) {
	dir := t.TempDir()
	f, err := CreateReceiveTemp(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("datos"); err != nil {
		t.Fatal(err)
	}
	if err := f.Publish("out.png"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "out.png")); string(data) != "datos" {
		t.Fatalf("contenido %q", data)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("quedó el temporal: %v", entries)
	}
}

// Un destino que existe no se reemplaza y el temporal se borra.
func TestReceiveFileNoReemplaza(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "informe.png"), []byte("previo"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := CreateReceiveTemp(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("nuevo")
	if err := f.Publish("informe.png"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "informe.png")); string(data) != "previo" {
		t.Fatalf("se reemplazó: %q", data)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("quedó el temporal: %v", entries)
	}
}

func TestReceiveFileDiscard(t *testing.T) {
	dir := t.TempDir()
	f, err := CreateReceiveTemp(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("mitad")
	if err := f.Discard(); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("quedó el temporal: %v", entries)
	}
}

func TestOpenResolvedHostFile(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "privado.txt")
	if err := os.WriteFile(secret, []byte("secreto"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "imagen.png")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	real, err := ResolveHostPath(link)
	if err != nil || real != secret {
		t.Fatalf("ResolveHostPath = %q, %v", real, err)
	}
	f, size, err := OpenResolvedHostFile(real)
	if err != nil || size != 7 {
		t.Fatalf("abrir la ruta resuelta: %v (%d)", err, size)
	}
	f.Close()
	// Un enlace en cualquier componente se rechaza: lo confirmado es la ruta
	// efectiva, sin enlaces.
	if _, _, err := OpenResolvedHostFile(link); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("enlace final: err = %v", err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Symlink(dir, sub); err != nil {
		t.Fatal(err)
	}
	if _, _, err := OpenResolvedHostFile(filepath.Join(sub, "privado.txt")); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("carpeta enlazada: err = %v", err)
	}
	if _, _, err := OpenResolvedHostFile(dir); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("carpeta: err = %v", err)
	}
}

// `enlace/..` sube desde el destino del enlace, como en el sistema de
// archivos: si se limpiara la ruta antes de resolverla, sería otro archivo.
func TestResolveHostPathEnlaceConPuntos(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "carpeta", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(dir, "carpeta", "foto"), filepath.Join(dir, "foto")} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "carpeta", "sub"), filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveHostPath(dir + "/alias/../foto")
	if err != nil || got != filepath.Join(dir, "carpeta", "foto") {
		t.Fatalf("ResolveHostPath = %q, %v", got, err)
	}
}

// freeName imita interaction.FreeName (sys/local no importa el núcleo).
func freeName(name string) func(int) string {
	return func(n int) string {
		if n == 0 {
			return name
		}
		stem, ext := strings.TrimSuffix(name, filepath.Ext(name)), filepath.Ext(name)
		return fmt.Sprintf("%s-%d%s", stem, n, ext)
	}
}

// onlyFiles lista los nombres de dir y falla si queda un temporal.
func onlyFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".yoby-receive-") {
			t.Fatalf("quedó el temporal %s", e.Name())
		}
		names = append(names, e.Name())
	}
	return names
}

func TestReceiveFilePublishFree(t *testing.T) {
	publish := func(t *testing.T, dir, content string, max int) (string, error) {
		t.Helper()
		f, err := CreateReceiveTemp(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
		return f.PublishFree(freeName("out.png"), max)
	}
	t.Run("libre, ocupado y dos ocupados", func(t *testing.T) {
		dir := t.TempDir()
		for i, want := range []string{"out.png", "out-1.png", "out-2.png"} {
			got, err := publish(t, dir, fmt.Sprint(i), 5)
			if err != nil || got != want {
				t.Fatalf("intento %d: %q, %v; se esperaba %q", i, got, err, want)
			}
		}
		for i, name := range []string{"out.png", "out-1.png", "out-2.png"} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(data) != fmt.Sprint(i) {
				t.Fatalf("%s cambió: %q %v", name, data, err)
			}
			info, _ := os.Stat(filepath.Join(dir, name))
			// 0644 es el máximo: la umask puede recortarlo, nunca ejecutable.
			if perm := info.Mode().Perm(); perm&^0o644 != 0 || perm&0o600 != 0o600 {
				t.Fatalf("%s: permisos %v", name, perm)
			}
		}
		onlyFiles(t, dir)
	})
	t.Run("tope agotado borra el temporal", func(t *testing.T) {
		dir := t.TempDir()
		for _, n := range []string{"out.png", "out-1.png"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("viejo"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, err := publish(t, dir, "nuevo", 1)
		if !errors.Is(err, fs.ErrExist) {
			t.Fatalf("err = %v", err)
		}
		if names := onlyFiles(t, dir); len(names) != 2 {
			t.Fatalf("archivos: %q", names)
		}
	})
	t.Run("un enlace ocupa el nombre y no se sigue", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "afuera")
		if err := os.Symlink(target, filepath.Join(dir, "out.png")); err != nil {
			t.Fatal(err)
		}
		got, err := publish(t, dir, "nuevo", 3)
		if err != nil || got != "out-1.png" {
			t.Fatalf("%q, %v", got, err)
		}
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatal("se siguió el enlace")
		}
		if l, err := os.Readlink(filepath.Join(dir, "out.png")); err != nil || l != target {
			t.Fatalf("el enlace cambió: %q %v", l, err)
		}
		onlyFiles(t, dir)
	})
}

func TestEnsureHostDir(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "Descargas", "yoby", "api-fix")
	if err := EnsureHostDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := EnsureHostDir(dir); err != nil {
		t.Fatalf("ya existente: %v", err)
	}
	file := filepath.Join(base, "archivo")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureHostDir(file); err == nil {
		t.Fatal("un archivo no es una carpeta")
	}
}
