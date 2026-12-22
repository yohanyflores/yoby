// Package clipboard es el borde del host para `yoby send` (ADR-0028): el
// portapapeles (selección CLIPBOARD, con wl-paste/wl-copy en Wayland y xclip
// en X11), las notificaciones con notify-send, la confirmación en la terminal
// y la ventana activa de Hyprland. Solo ejecuta los binarios del sistema.
package clipboard

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	// ErrUnavailable: no hay un portapapeles accesible (ni Wayland con
	// wl-paste ni X11 con xclip).
	ErrUnavailable = errors.New("no hay un portapapeles accesible: se necesita wl-paste (Wayland) o xclip (X11)")
	// ErrNoNotifier: notify-send no está en el PATH.
	ErrNoNotifier = errors.New("notify-send no está en el PATH")
	// ErrNoConfirmation: no hay forma de confirmar con botones.
	ErrNoConfirmation = errors.New("el escritorio no ofrece notificaciones con botones")
	// ErrWindowUnavailable: no hay Hyprland o falta hyprctl.
	ErrWindowUnavailable = errors.New("no se pudo leer la ventana activa: se necesita Hyprland con hyprctl")
)

// waitDelay acota la espera de las tuberías después de que el proceso
// termina, por si un hijo las heredó.
const waitDelay = 3 * time.Second

// maxRead acota lo que se lee del portapapeles (un tipo).
const maxRead = 1 << 30

// Backend es la forma de acceder al portapapeles.
type Backend string

const (
	// Wayland usa wl-paste y wl-copy.
	Wayland Backend = "wayland"
	// X11 usa xclip con la selección CLIPBOARD.
	X11 Backend = "x11"
)

// Clipboard accede a la selección CLIPBOARD del host.
type Clipboard struct {
	Backend Backend
	paste   string
	copy    string
}

// Open elige el portapapeles: Wayland si hay WAYLAND_DISPLAY y wl-paste; si
// no, X11 si hay DISPLAY y xclip. Sin ninguno, ErrUnavailable.
func Open() (*Clipboard, error) {
	var paste, cp string
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		paste, _ = exec.LookPath("wl-paste")
		cp, _ = exec.LookPath("wl-copy")
		if paste != "" {
			return &Clipboard{Backend: Wayland, paste: paste, copy: cp}, nil
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if xclip, err := exec.LookPath("xclip"); err == nil {
			return &Clipboard{Backend: X11, paste: xclip, copy: xclip}, nil
		}
	}
	if cp != "" {
		// Solo wl-copy: no se lee, pero se pueden dejar las rutas.
		return &Clipboard{Backend: Wayland, copy: cp}, nil
	}
	return nil, ErrUnavailable
}

// Types lista los tipos que ofrece el portapapeles. Un portapapeles vacío
// da una lista vacía.
func (c *Clipboard) Types(ctx context.Context) ([]string, error) {
	var args []string
	if c.Backend == Wayland {
		args = []string{"--list-types"}
	} else {
		args = []string{"-selection", "clipboard", "-t", "TARGETS", "-o"}
	}
	if c.paste == "" {
		return nil, fmt.Errorf("%w: falta wl-paste para leerlo", ErrUnavailable)
	}
	out, stderr, err := run(ctx, c.paste, args, maxRead)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			// wl-paste y xclip terminan con error si no hay nada copiado;
			// cualquier otro fallo (sin servidor gráfico, sin seat…) es que
			// el portapapeles no está disponible.
			if nothingCopied(stderr) {
				return nil, nil
			}
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, firstLine(stderr))
		}
		return nil, err
	}
	var types []string
	for _, line := range strings.Split(string(out), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			types = append(types, t)
		}
	}
	return types, nil
}

// nothingCopied dice si la salida de errores de wl-paste o xclip es la de
// un portapapeles sin nada copiado.
func nothingCopied(stderr string) bool {
	s := strings.TrimSpace(stderr)
	return s == "" || strings.HasPrefix(s, "Nothing is copied") || strings.HasPrefix(s, "No selection") ||
		strings.Contains(s, "target TARGETS not available") ||
		strings.Contains(s, "There is no owner for the CLIPBOARD selection")
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// Read lee el contenido del tipo mime.
func (c *Clipboard) Read(ctx context.Context, mime string) ([]byte, error) {
	if c.paste == "" {
		return nil, fmt.Errorf("%w: falta wl-paste para leerlo", ErrUnavailable)
	}
	var args []string
	if c.Backend == Wayland {
		args = []string{"--no-newline", "--type", mime}
	} else {
		args = []string{"-selection", "clipboard", "-t", mime, "-o"}
	}
	out, stderr, err := run(ctx, c.paste, args, maxRead)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s del portapapeles: %v %s", mime, err, strings.TrimSpace(stderr))
	}
	return out, nil
}

// CanWrite dice si se puede dejar texto en el portapapeles.
func (c *Clipboard) CanWrite() bool { return c != nil && c.copy != "" }

// WriteText deja text en el portapapeles. wl-copy y xclip quedan en segundo
// plano sirviéndolo: se lanzan sin heredar las tuberías del comando, con la
// salida en /dev/null, para no colgar la espera.
func (c *Clipboard) WriteText(ctx context.Context, text string) error {
	var args []string
	if c.CanWrite() && c.Backend == Wayland {
		args = []string{"--type", "text/plain;charset=utf-8"}
	} else {
		args = []string{"-selection", "clipboard", "-i"}
	}
	if err := c.write(ctx, args, strings.NewReader(text)); err != nil {
		return fmt.Errorf("no se pudo dejar el texto en el portapapeles: %w", err)
	}
	return nil
}

// WriteData deja en el portapapeles el contenido de r con el tipo mime
// (`wl-copy --type <mime>` o `xclip -selection clipboard -t <mime> -i`).
// Como WriteText, no espera al hijo que queda sirviéndolo.
func (c *Clipboard) WriteData(ctx context.Context, mime string, r io.Reader) error {
	var args []string
	if c.CanWrite() && c.Backend == Wayland {
		args = []string{"--type", mime}
	} else {
		args = []string{"-selection", "clipboard", "-t", mime, "-i"}
	}
	if err := c.write(ctx, args, r); err != nil {
		return fmt.Errorf("no se pudo dejar %s en el portapapeles: %w", mime, err)
	}
	return nil
}

// write lanza el escritor con args y r como entrada, sin heredar las
// tuberías de salida.
func (c *Clipboard) write(ctx context.Context, args []string, r io.Reader) error {
	if !c.CanWrite() {
		return ErrUnavailable
	}
	cmd := exec.CommandContext(ctx, c.copy, args...)
	cmd.Stdin = r
	cmd.Stdout, cmd.Stderr = nil, nil
	cmd.WaitDelay = waitDelay
	return cmd.Run()
}

// Notify muestra una notificación del escritorio. Sin notify-send,
// ErrNoNotifier.
func Notify(ctx context.Context, summary, body string, critical bool) error {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return ErrNoNotifier
	}
	args := []string{"--app-name=yoby"}
	if critical {
		args = append(args, "--urgency=critical")
	}
	args = append(args, "--", summary, notifyBody(body))
	_, stderr, err := run(ctx, bin, args, 64*1024)
	if err != nil {
		return fmt.Errorf("notify-send falló: %v %s", err, strings.TrimSpace(stderr))
	}
	return nil
}

// notifyBody prepara el cuerpo para notify-send, que interpreta los escapes
// de C del cuerpo (g_strcompress: `\n`, `\000`…): cada barra invertida va
// doble, así un nombre con `\000` no corta lo que se muestra.
func notifyBody(body string) string {
	return strings.ReplaceAll(body, `\`, `\\`)
}

// Botones de la confirmación por notificación.
const (
	actionSend   = "send"
	actionCancel = "cancel"
)

// NotifyConfirm pide confirmación con una notificación con los botones
// Enviar y Cancelar, y espera la respuesta. Devuelve true solo si el usuario
// pulsa Enviar; cerrar la notificación o dejarla expirar es cancelar. Sin
// notify-send, o si falla (un demonio sin botones), ErrNoConfirmation.
func NotifyConfirm(ctx context.Context, summary, body string) (bool, error) {
	chosen, err := NotifyChoose(ctx, summary, body, true,
		[]Action{{ID: actionSend, Label: "Enviar"}, {ID: actionCancel, Label: "Cancelar"}})
	return chosen == actionSend, err
}

// Action es un botón de una notificación: su identificador y su texto.
type Action struct {
	ID, Label string
}

// NotifyChoose muestra una notificación con un botón por acción y espera la
// respuesta. Devuelve el ID de la acción elegida, o "" si el usuario la
// cierra o la deja expirar. Sin notify-send, o si falla (un demonio sin
// botones), ErrNoConfirmation.
func NotifyChoose(ctx context.Context, summary, body string, critical bool, actions []Action) (string, error) {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return "", ErrNoConfirmation
	}
	args := []string{"--app-name=yoby"}
	if critical {
		args = append(args, "--urgency=critical")
	}
	for _, a := range actions {
		args = append(args, "--action="+a.ID+"="+a.Label)
	}
	args = append(args, "--wait", "--", summary, notifyBody(body))
	out, stderr, err := run(ctx, bin, args, 64*1024)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %v %s", ErrNoConfirmation, err, strings.TrimSpace(stderr))
	}
	chosen := strings.TrimSpace(string(out))
	for _, a := range actions {
		if a.ID == chosen {
			return chosen, nil
		}
	}
	return "", nil
}

// InteractiveTerminal dice si la entrada estándar y la salida de errores son
// una terminal real (TCGETS): la confirmación pregunta por la salida de
// errores, para que `--json` siga limpio en la salida estándar.
func InteractiveTerminal() bool {
	return isTerminal(os.Stdin) && isTerminal(os.Stderr)
}

func isTerminal(f *os.File) bool {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&termios)))
	return errno == 0
}

// TerminalConfirm escribe prompt en out y lee una línea de in: solo «s»,
// «si», «sí», «y» o «yes» confirman.
func TerminalConfirm(in io.Reader, out io.Writer, prompt string) (bool, error) {
	line, err := TerminalAsk(in, out, prompt)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return IsYes(line), nil
}

// IsYes dice si una respuesta confirma.
func IsYes(line string) bool {
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "s", "si", "sí", "y", "yes":
		return true
	}
	return false
}

// TerminalAsk escribe prompt en out y devuelve, tal cual y sin el fin de línea,
// la línea que lee de in. Si la entrada termina antes del fin de línea,
// devuelve lo que llegó con io.EOF.
func TerminalAsk(in io.Reader, out io.Writer, prompt string) (string, error) {
	if _, err := io.WriteString(out, prompt); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), err
}

// Window es la ventana activa del escritorio.
type Window struct {
	Class string `json:"class"`
	Title string `json:"title"`
}

// ActiveWindow lee la clase y el título de la ventana activa de Hyprland
// (`hyprctl activewindow -j`). Sin HYPRLAND_INSTANCE_SIGNATURE o sin
// hyprctl, ErrWindowUnavailable. Sin ventana activa, una ventana vacía.
func ActiveWindow(ctx context.Context) (Window, error) {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return Window{}, ErrWindowUnavailable
	}
	bin, err := exec.LookPath("hyprctl")
	if err != nil {
		return Window{}, ErrWindowUnavailable
	}
	out, stderr, err := run(ctx, bin, []string{"activewindow", "-j"}, 1<<20)
	if err != nil {
		return Window{}, fmt.Errorf("%w: %v %s", ErrWindowUnavailable, err, strings.TrimSpace(stderr))
	}
	var w Window
	if err := json.Unmarshal(bytes.TrimSpace(out), &w); err != nil {
		return Window{}, fmt.Errorf("%w: respuesta de hyprctl inválida: %v", ErrWindowUnavailable, err)
	}
	return w, nil
}

// run ejecuta bin con args y devuelve su salida (hasta max bytes) y su
// salida de errores.
func run(ctx context.Context, bin string, args []string, max int64) ([]byte, string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout limitedBuffer
	stdout.max = max
	var stderr limitedBuffer
	stderr.max = 64 * 1024
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	if err == nil && stdout.over {
		err = fmt.Errorf("la salida de %s supera %d bytes", bin, max)
	}
	return stdout.buf.Bytes(), stderr.buf.String(), err
}

type limitedBuffer struct {
	buf  bytes.Buffer
	max  int64
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - int64(b.buf.Len()); room < int64(len(p)) {
		if room > 0 {
			b.buf.Write(p[:room])
		}
		b.over = true
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}
