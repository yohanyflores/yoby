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

	"golang.org/x/sys/unix"
)

// ErrUnavailable dice que `rsvg-convert` no está instalado.
var ErrUnavailable = errors.New("rsvg-convert no está instalado")

// Timeout acota cuánto puede tardar en dibujar un ícono.
const Timeout = 3 * time.Second

// timeout es Timeout; los tests lo acortan.
var timeout = Timeout

// maxMemory es la memoria de rsvg-convert con un documento ajeno: una imagen
// comprimida dentro de un SVG de 1 MB puede pedir varios GB.
const maxMemory = 1 << 30

// ToPNG dibuja svg como un PNG de size×size píxeles.
func ToPNG(ctx context.Context, svg []byte, size int) ([]byte, error) {
	return convert(ctx, svg, size, 0)
}

// UntrustedToPNG dibuja un SVG ajeno (ADR-0048), entero y con su proporción,
// en un PNG de hasta size píxeles por lado y con fondo blanco. Va por la
// entrada estándar: sin una ruta de base, librsvg no lee los archivos que el
// documento nombre. Su memoria tiene un tope, que se pone antes de darle el
// documento.
func UntrustedToPNG(ctx context.Context, svg []byte, size int) ([]byte, error) {
	return convert(ctx, svg, size, maxMemory, "--background-color", "white")
}

// convert corre rsvg-convert con args; memory es su tope de memoria en bytes,
// o 0 si no lleva.
func convert(ctx context.Context, svg []byte, size int, memory uint64, args ...string) ([]byte, error) {
	bin, err := exec.LookPath("rsvg-convert")
	if err != nil {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	n := strconv.Itoa(size)
	cmd := exec.CommandContext(ctx, bin, "--format", "png", "--width", n, "--height", n, "--keep-aspect-ratio")
	cmd.Args = append(cmd.Args, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("rsvg-convert: %w", err)
	}
	if memory > 0 {
		if err := unix.Prlimit(cmd.Process.Pid, unix.RLIMIT_AS, &unix.Rlimit{Cur: memory, Max: memory}, nil); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, fmt.Errorf("limitar la memoria de rsvg-convert: %w", err)
		}
	}
	// Si termina sin leerlo todo, lo dice su salida.
	_, _ = stdin.Write(svg)
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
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
