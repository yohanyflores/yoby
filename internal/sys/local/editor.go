package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ErrEditorMissing es el editor que no está instalado.
var ErrEditorMissing = errors.New("el editor no está instalado")

// editorScript abre $1 con el editor como lo haría el shell, también con
// argumentos entre comillas (`EDITOR='nvim -c "set nu"'`); si no existe,
// termina con 127. Es el mismo criterio que `yoby view`.
const editorScript = `f=$1; e=${VISUAL:-${EDITOR:-nvim}}; eval "set -- $e"; ` +
	`command -v "$1" >/dev/null 2>&1 || exit 127; exec "$@" "$f"`

// EditorName es la primera palabra del editor del usuario: $VISUAL, o
// $EDITOR, o nvim.
func EditorName() string {
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if val := os.Getenv(v); val != "" {
			if f := strings.Fields(val); len(f) > 0 {
				return f[0]
			}
			return ""
		}
	}
	return "nvim"
}

// RunEditor abre file con el editor del usuario en la terminal de este
// proceso, y vuelve cuando se cierra. Un editor que no existe es
// ErrEditorMissing, con su nombre.
func RunEditor(ctx context.Context, file string) error {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", editorScript, "sh", file)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 127 {
		return fmt.Errorf("%w: %s", ErrEditorMissing, EditorName())
	}
	return fmt.Errorf("el editor %s terminó con error: %w", EditorName(), err)
}

// ReadKey lee una tecla de in, sin Enter si in es una terminal, o vuelve con
// 0 si ctx se cancela o in termina. Conserva las señales: Ctrl+C cancela ctx.
// No deja ningún lector pendiente al volver: espera con poll y lee solo lo
// que ya llegó.
func ReadKey(ctx context.Context, in *os.File) byte {
	if in == nil {
		return 0
	}
	var saved syscall.Termios
	fd := in.Fd()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&saved))); errno == 0 {
		raw := saved
		raw.Lflag &^= syscall.ICANON | syscall.ECHO
		raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&raw))); errno == 0 {
			defer syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&saved)))
		}
	}
	for ctx.Err() == nil {
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 50)
		if err == unix.EINTR || (err == nil && n == 0) {
			continue
		}
		if err != nil {
			return 0
		}
		var b [1]byte
		if k, _ := unix.Read(int(fd), b[:]); k == 1 {
			return b[0]
		}
		return 0
	}
	return 0
}
