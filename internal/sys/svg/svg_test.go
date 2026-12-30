package svg

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const square = `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#ff8800"/></svg>`

// fakeBin deja en un PATH propio un rsvg-convert que es script.
func fakeBin(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rsvg-convert"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestToPNG(t *testing.T) {
	if _, err := exec.LookPath("rsvg-convert"); err != nil {
		t.Skip("rsvg-convert no está instalado")
	}
	data, err := ToPNG(context.Background(), []byte(square), 48)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 48 || b.Dy() != 48 {
		t.Errorf("tamaño = %v", b)
	}
	r, g, b, _ := img.At(24, 24).RGBA()
	if r>>8 != 0xff || g>>8 != 0x88 || b>>8 != 0 {
		t.Errorf("color = %x %x %x", r>>8, g>>8, b>>8)
	}
	if _, err := ToPNG(context.Background(), []byte("<svg"), 48); err == nil {
		t.Error("un SVG roto debía fallar")
	}
}

// Un SVG ajeno no lee archivos del host ni agota la memoria.
func TestUntrustedToPNG(t *testing.T) {
	if _, err := exec.LookPath("rsvg-convert"); err != nil {
		t.Skip("rsvg-convert no está instalado")
	}
	draw := func(body string) (image.Image, error) {
		data, err := UntrustedToPNG(context.Background(), []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="40" height="20">`+body+`</svg>`), 100)
		if err != nil {
			return nil, err
		}
		return png.Decode(bytes.NewReader(data))
	}
	encode := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	white := func(img image.Image) bool {
		r, g, b, a := img.At(50, 25).RGBA()
		return r == 0xffff && g == 0xffff && b == 0xffff && a == 0xffff
	}

	img, err := draw("")
	if err != nil || img.Bounds().Size() != image.Pt(100, 50) || !white(img) {
		t.Fatalf("vacío: %v, %v", img, err)
	}
	black := encode(image.NewGray(image.Rect(0, 0, 40, 20)))
	inline := "data:image/png;base64," + base64.StdEncoding.EncodeToString(black)
	if img, err := draw(`<image width="40" height="20" xlink:href="` + inline + `"/>`); err != nil || white(img) {
		t.Fatalf("una imagen adentro no se ve: %v", err)
	}

	file := filepath.Join(t.TempDir(), "secreto.png")
	if err := os.WriteFile(file, black, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, href := range []string{"file://" + file, file} {
		if img, err := draw(`<image width="40" height="20" xlink:href="` + href + `"/>`); err == nil && !white(img) {
			t.Fatalf("leyó %s", href)
		}
	}

	// 20000×20000 píxeles: en gris y comprimidos caben en unos KB, y
	// decodificados pasan el tope. Con un plazo largo, para que lo corte el
	// tope de memoria y no el plazo.
	timeout = time.Minute
	t.Cleanup(func() { timeout = Timeout })
	bomb := "data:image/png;base64," + base64.StdEncoding.EncodeToString(encode(image.NewGray(image.Rect(0, 0, 20_000, 20_000))))
	if img, err := draw(`<image width="40" height="20" xlink:href="` + bomb + `"/>`); err == nil && !white(img) {
		t.Fatal("dibujó una imagen que pasa el tope de memoria")
	}
}

func TestToPNGWithoutOrFailingBinary(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := ToPNG(context.Background(), []byte(square), 48); !errors.Is(err, ErrUnavailable) {
		t.Errorf("sin el binario = %v", err)
	}

	fakeBin(t, "echo roto >&2; exit 3")
	if _, err := ToPNG(context.Background(), []byte(square), 48); err == nil || !strings.Contains(err.Error(), "roto") {
		t.Errorf("con un binario que falla = %v", err)
	}

	fakeBin(t, "echo no-es-png")
	if _, err := ToPNG(context.Background(), []byte(square), 48); err == nil {
		t.Error("una salida que no es PNG debía fallar")
	}

	fakeBin(t, "exec "+sleep+" 30")
	timeout = 200 * time.Millisecond
	t.Cleanup(func() { timeout = Timeout })
	start := time.Now()
	if _, err := ToPNG(context.Background(), []byte(square), 48); err == nil || !strings.Contains(err.Error(), "a tiempo") {
		t.Errorf("con un binario colgado = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("tardó %v", d)
	}
}
