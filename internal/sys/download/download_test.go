package download

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func sha256Checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func sha512SRIChecksum(data []byte) string {
	sum := sha512.Sum512(data)
	return "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
}

func TestEnsureDownloadedVerifiedAndCached(t *testing.T) {
	payload := []byte("contenido-de-prueba-para-runtime\n")
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	t.Run("descarga con sha256 correcto y reutiliza caché sin volver a descargar", func(t *testing.T) {
		hits.Store(0)
		cacheFile := filepath.Join(t.TempDir(), "downloads", "node.tar.gz")
		wantSum := sha256Checksum(payload)

		if err := EnsureDownloaded(context.Background(), srv.URL+"/node.tar.gz", cacheFile, wantSum); err != nil {
			t.Fatalf("primera descarga falló: %v", err)
		}
		if hits.Load() != 1 {
			t.Fatalf("esperaba 1 petición HTTP, hubo %d", hits.Load())
		}
		got, err := os.ReadFile(cacheFile)
		if err != nil || string(got) != string(payload) {
			t.Fatalf("contenido en caché inesperado: err=%v data=%q", err, string(got))
		}

		// Segunda llamada debe reutilizar la caché verificada sin tocar el servidor.
		if err := EnsureDownloaded(context.Background(), srv.URL+"/node.tar.gz", cacheFile, wantSum); err != nil {
			t.Fatalf("segunda llamada con caché falló: %v", err)
		}
		if hits.Load() != 1 {
			t.Fatalf("la caché verificada no debía volver a descargar (hits=%d)", hits.Load())
		}
	})

	t.Run("verifica integridad sha512 SRI de npm", func(t *testing.T) {
		hits.Store(0)
		cacheFile := filepath.Join(t.TempDir(), "downloads", "cli.tgz")
		wantSum := sha512SRIChecksum(payload)

		if err := EnsureDownloaded(context.Background(), srv.URL+"/cli.tgz", cacheFile, wantSum); err != nil {
			t.Fatalf("descarga con sha512 SRI falló: %v", err)
		}
		if hits.Load() != 1 {
			t.Fatalf("esperaba 1 petición HTTP, hubo %d", hits.Load())
		}
	})
}

func TestEnsureDownloadedChecksumMismatchRemovesFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("archivo-alterado"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	cacheFile := filepath.Join(dir, "node.tar.gz")
	wrongSum := sha256Checksum([]byte("archivo-original"))

	err := EnsureDownloaded(context.Background(), srv.URL+"/node.tar.gz", cacheFile, wrongSum)
	if err == nil {
		t.Fatal("esperaba error por checksum distinto")
	}
	var sumErr *ChecksumError
	if !errors.As(err, &sumErr) {
		t.Fatalf("esperaba *ChecksumError, obtuvo %T: %v", err, err)
	}
	// No debe quedar ni cacheFile ni ningún temporal en dir.
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("no debía conservarse el archivo con checksum inválido, quedaron: %v", entries)
	}
}

func TestEnsureDownloadedNetworkFailureIncludesURL(t *testing.T) {
	// Servidor cerrado inmediatamente para simular sin red sin salir de loopback.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	badURL := srv.URL + "/node.tar.gz"
	srv.Close()

	cacheFile := filepath.Join(t.TempDir(), "node.tar.gz")
	err := EnsureDownloaded(context.Background(), badURL, cacheFile, sha256Checksum([]byte("x")))
	if err == nil {
		t.Fatal("esperaba error por descarga fallida")
	}
	var dlErr *DownloadError
	if !errors.As(err, &dlErr) {
		t.Fatalf("esperaba *DownloadError, obtuvo %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), badURL) {
		t.Errorf("el error %q debe indicar la URL %s", err.Error(), badURL)
	}
	if _, statErr := os.Stat(cacheFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("cacheFile no debe existir tras fallo de descarga")
	}
}
