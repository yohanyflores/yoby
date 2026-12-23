// Package svg dibuja un SVG en píxeles con `rsvg-convert`, el binario de
// librsvg (ADR-0039). Es opcional: sin él, quien lo usa sigue sin imagen.
package svg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrUnavailable dice que `rsvg-convert` no está instalado.
var ErrUnavailable = errors.New("rsvg-convert no está instalado")

// Timeout acota cuánto puede tardar en dibujar un ícono.
const Timeout = 3 * time.Second

// timeout es Timeout; los tests lo acortan.
var timeout = Timeout

// ToPNG dibuja svg como un PNG de size×size píxeles.
func ToPNG(ctx context.Context, svg []byte, size int) ([]byte, error) {
	bin, err := exec.LookPath("rsvg-convert")
	if err != nil {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	n := strconv.Itoa(size)
	cmd := exec.CommandContext(ctx, bin, "--format", "png", "--width", n, "--height", n, "--keep-aspect-ratio")
	cmd.Stdin = bytes.NewReader(svg)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("rsvg-convert no terminó a tiempo: %w", ctx.Err())
		}
		if detail := strings.TrimSpace(errOut.String()); detail != "" {
			return nil, fmt.Errorf("rsvg-convert: %w: %s", err, detail)
		}
		return nil, fmt.Errorf("rsvg-convert: %w", err)
	}
	if !bytes.HasPrefix(out.Bytes(), []byte("\x89PNG")) {
		return nil, errors.New("rsvg-convert no devolvió un PNG")
	}
	return out.Bytes(), nil
}
