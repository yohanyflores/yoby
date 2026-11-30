package download

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// DownloadError indica que no se pudo descargar el artefacto desde URL.
type DownloadError struct {
	URL string
	Err error
}

func (e *DownloadError) Error() string {
	return fmt.Sprintf("no se pudo descargar %s: %v", e.URL, e.Err)
}

func (e *DownloadError) Unwrap() error {
	return e.Err
}

// ChecksumError indica que el archivo descargado no coincide con el checksum fijado.
type ChecksumError struct {
	URL      string
	Expected string
	Actual   string
}

func (e *ChecksumError) Error() string {
	return fmt.Sprintf("el checksum de %s no coincide (esperaba %s, obtuvo %s)", e.URL, e.Expected, e.Actual)
}

// EnsureDownloaded garantiza que cacheFile exista y coincida con expectedChecksum.
// Si ya existe en caché con el checksum esperado, no realiza ninguna petición HTTP.
// Si la descarga falla devuelve *DownloadError; si el checksum no coincide, elimina
// el archivo descargado y devuelve *ChecksumError.
func EnsureDownloaded(ctx context.Context, url, cacheFile, expectedChecksum string) error {
	return EnsureDownloadedWithClient(ctx, http.DefaultClient, url, cacheFile, expectedChecksum)
}

// EnsureDownloadedWithClient es como EnsureDownloaded usando un *http.Client explícito.
func EnsureDownloadedWithClient(ctx context.Context, client *http.Client, url, cacheFile, expectedChecksum string) error {
	if client == nil {
		client = http.DefaultClient
	}

	// Reutilizar caché ya verificada sin salir a la red.
	if info, err := os.Stat(cacheFile); err == nil && !info.IsDir() {
		if verifyErr := VerifyFile(cacheFile, expectedChecksum, url); verifyErr == nil {
			return nil
		}
		// Archivo corrupto o viejo en caché: eliminarlo antes de volver a descargar.
		_ = os.Remove(cacheFile)
	}

	if err := os.MkdirAll(filepath.Dir(cacheFile), 0o755); err != nil {
		return &DownloadError{URL: url, Err: err}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return &DownloadError{URL: url, Err: err}
	}

	resp, err := client.Do(req)
	if err != nil {
		return &DownloadError{URL: url, Err: err}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return &DownloadError{URL: url, Err: fmt.Errorf("HTTP %s", resp.Status)}
	}

	tmp, err := os.CreateTemp(filepath.Dir(cacheFile), ".yoby-dl-*.tmp")
	if err != nil {
		return &DownloadError{URL: url, Err: err}
	}
	tmpPath := tmp.Name()
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	h, format, expectedNorm, err := newHasher(expectedChecksum)
	if err != nil {
		_ = tmp.Close()
		return &ChecksumError{URL: url, Expected: expectedChecksum, Actual: err.Error()}
	}

	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		_ = tmp.Close()
		return &DownloadError{URL: url, Err: err}
	}
	if err := tmp.Close(); err != nil {
		return &DownloadError{URL: url, Err: err}
	}

	actual := formatSum(h, format)
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expectedNorm)) != 1 {
		// defer elimina tmpPath: nunca se conserva el archivo con checksum inválido.
		return &ChecksumError{URL: url, Expected: expectedNorm, Actual: actual}
	}

	if err := os.Rename(tmpPath, cacheFile); err != nil {
		return &DownloadError{URL: url, Err: err}
	}
	keepTmp = true
	return nil
}

// VerifyFile comprueba el checksum de path contra expected ("sha256:<hex>" o "sha512-<base64>").
func VerifyFile(path, expected, url string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	h, format, expectedNorm, err := newHasher(expected)
	if err != nil {
		return &ChecksumError{URL: url, Expected: expected, Actual: err.Error()}
	}
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := formatSum(h, format)
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expectedNorm)) != 1 {
		return &ChecksumError{URL: url, Expected: expectedNorm, Actual: actual}
	}
	return nil
}

type checksumFormat int

const (
	formatSHA256Hex checksumFormat = iota
	formatSHA512SRI
)

func newHasher(expected string) (hash.Hash, checksumFormat, string, error) {
	trimmed := strings.TrimSpace(expected)
	if rest, ok := strings.CutPrefix(trimmed, "sha256:"); ok {
		norm := strings.ToLower(strings.TrimSpace(rest))
		if len(norm) != sha256.Size*2 {
			return nil, formatSHA256Hex, "", errors.New("checksum sha256 inválido")
		}
		if _, err := hex.DecodeString(norm); err != nil {
			return nil, formatSHA256Hex, "", errors.New("checksum sha256 no hexadecimal")
		}
		return sha256.New(), formatSHA256Hex, "sha256:" + norm, nil
	}
	if rest, ok := strings.CutPrefix(trimmed, "sha512-"); ok {
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
		if err != nil || len(b) != sha512.Size {
			return nil, formatSHA512SRI, "", errors.New("checksum sha512 SRI inválido")
		}
		return sha512.New(), formatSHA512SRI, "sha512-" + base64.StdEncoding.EncodeToString(b), nil
	}
	return nil, formatSHA256Hex, "", fmt.Errorf("formato de checksum no soportado: %q", expected)
}

func formatSum(h hash.Hash, format checksumFormat) string {
	sum := h.Sum(nil)
	switch format {
	case formatSHA512SRI:
		return "sha512-" + base64.StdEncoding.EncodeToString(sum)
	default:
		return "sha256:" + hex.EncodeToString(sum)
	}
}
