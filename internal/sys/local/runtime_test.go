package local

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

func buildTestTarGz(t *testing.T, files map[string]struct {
	content string
	mode    int64
}) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, f := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: f.mode,
			Size: int64(len(f.content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, "sha256:" + hex.EncodeToString(sum[:])
}

func TestRuntimeInstallStepExtractsVerifiesAndPreservesExisting(t *testing.T) {
	archive, checksum := buildTestTarGz(t, map[string]struct {
		content string
		mode    int64
	}{
		"node-v99.0.0-linux-x64/bin/node": {
			content: "#!/bin/sh\necho v99.0.0\n",
			mode:    0o755,
		},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	base := t.TempDir()
	runtimeDir := filepath.Join(base, "user", "runtime")
	oldDir := filepath.Join(runtimeDir, "node-v20.0.0-linux-x64")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldMarker := filepath.Join(oldDir, "keep.txt")
	if err := os.WriteFile(oldMarker, []byte("version-previa\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	destDir := filepath.Join(runtimeDir, "node-v99.0.0-linux-x64")
	cacheFile := filepath.Join(base, "cache", "node.tar.gz")
	step := plan.RuntimeInstallStep{
		Name:            "node",
		URL:             srv.URL + "/node.tar.gz",
		Checksum:        checksum,
		CacheFile:       cacheFile,
		DestDir:         destDir,
		StripComponents: 1,
		VerifyCmd:       []string{filepath.Join(destDir, "bin", "node"), "--version"},
		ExpectedVersion: "v99.0.0",
	}

	var p plan.Plan
	p.Add(step)
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply RuntimeInstallStep falló: %v", err)
	}

	// La nueva versión existe y la versión vieja sigue intacta.
	if _, err := os.Stat(filepath.Join(destDir, "bin", "node")); err != nil {
		t.Fatalf("falta bin/node instalado: %v", err)
	}
	oldData, err := os.ReadFile(oldMarker)
	if err != nil || string(oldData) != "version-previa\n" {
		t.Fatalf("la versión anterior se alteró: err=%v data=%q", err, string(oldData))
	}

	// Reaplicar sobre una versión ya instalada no debe modificar su contenido.
	sentinel := filepath.Join(destDir, "intacto.txt")
	if err := os.WriteFile(sentinel, []byte("no-tocar\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("reaplicar RuntimeInstallStep falló: %v", err)
	}
	data, err := os.ReadFile(sentinel)
	if err != nil || string(data) != "no-tocar\n" {
		t.Fatalf("una versión ya instalada no debe modificarse: err=%v data=%q", err, string(data))
	}
}

func TestRuntimeInstallStepInterruptedLeavesNoPartialVersion(t *testing.T) {
	// Primer tarball: versión equivocada (simula extracción válida pero verificación fallida)
	// y también probamos un tarball truncado (fallo a mitad de extracción).
	truncated := []byte{0x1f, 0x8b, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x03, 0xff}
	truncSumBytes := sha256.Sum256(truncated)
	truncSum := "sha256:" + hex.EncodeToString(truncSumBytes[:])

	goodArchive, goodSum := buildTestTarGz(t, map[string]struct {
		content string
		mode    int64
	}{
		"node-v99.0.0-linux-x64/bin/node": {
			content: "#!/bin/sh\necho v99.0.0\n",
			mode:    0o755,
		},
	})

	serveGood := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveGood {
			_, _ = w.Write(goodArchive)
			return
		}
		_, _ = w.Write(truncated)
	}))
	defer srv.Close()

	base := t.TempDir()
	runtimeDir := filepath.Join(base, "user", "runtime")
	destDir := filepath.Join(runtimeDir, "node-v99.0.0-linux-x64")
	cacheFile := filepath.Join(base, "cache", "node.tar.gz")

	// Primer intento: falla durante tar.
	var pBad plan.Plan
	pBad.Add(plan.RuntimeInstallStep{
		Name:            "node",
		URL:             srv.URL + "/node.tar.gz",
		Checksum:        truncSum,
		CacheFile:       cacheFile,
		DestDir:         destDir,
		StripComponents: 1,
		VerifyCmd:       []string{filepath.Join(destDir, "bin", "node"), "--version"},
		ExpectedVersion: "v99.0.0",
	})
	if err := NewExecutor().Apply(context.Background(), pBad); err == nil {
		t.Fatal("esperaba error al extraer tarball truncado")
	}

	// No debe existir destDir ni carpetas temporales .installing-* en user/runtime/.
	if _, err := os.Stat(destDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no debe existir %s tras fallo de extracción (err=%v)", destDir, err)
	}
	entries, err := os.ReadDir(runtimeDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".installing-") {
			t.Errorf("quedó directorio temporal %s tras instalación interrumpida", e.Name())
		}
	}

	// Segundo intento con el tarball bueno: instala completo desde cero.
	serveGood = true
	var pGood plan.Plan
	pGood.Add(plan.RuntimeInstallStep{
		Name:            "node",
		URL:             srv.URL + "/node.tar.gz",
		Checksum:        goodSum,
		CacheFile:       cacheFile,
		DestDir:         destDir,
		StripComponents: 1,
		VerifyCmd:       []string{filepath.Join(destDir, "bin", "node"), "--version"},
		ExpectedVersion: "v99.0.0",
	})
	if err := NewExecutor().Apply(context.Background(), pGood); err != nil {
		t.Fatalf("segundo intento tras instalación interrumpida falló: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "bin", "node")); err != nil {
		t.Fatalf("falta bin/node tras segundo intento: %v", err)
	}
}
