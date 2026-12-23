package svg

import (
	"bytes"
	"context"
	"errors"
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
