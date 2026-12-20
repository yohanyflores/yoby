package local

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
