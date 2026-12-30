package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ErrUnavailable: no hay Hyprland (sin HYPRLAND_INSTANCE_SIGNATURE) o falta
// hyprctl. Fuera de Hyprland no se buscan ventanas (ADR-0041).
var ErrUnavailable = errors.New("no hay Hyprland con hyprctl")

// hyprctlWait es el plazo de cada llamada a hyprctl: si el compositor no
// responde, se abre otra ventana con un aviso (ADR-0041).
var hyprctlWait = time.Second

// maxClientsOutput es el tamaño máximo que se lee de `hyprctl clients -j`.
const maxClientsOutput = 8 << 20

// Window es una ventana de Hyprland.
type Window struct {
	Address string
	Class   string
	Title   string
	// FocusHistoryID es su lugar en el historial de foco: 0 es la que tiene
	// el foco, y cuanto más bajo, más reciente.
	FocusHistoryID int
	// PID es el proceso de la ventana: en kitty, el que da nombre a su
	// socket de control remoto (0 si Hyprland no lo dio).
	PID int
}

// Windows lista las ventanas de Hyprland con `hyprctl clients -j`. Sin
// Hyprland o sin hyprctl, ErrUnavailable. Una ventana con una dirección que no
// tiene la forma de Hyprland (`0x` y dígitos hexadecimales) se descarta.
func Windows(ctx context.Context) ([]Window, error) {
	bin, err := hyprctl()
	if err != nil {
		return nil, err
	}
	out, err := runHyprctl(ctx, bin, maxClientsOutput, "clients", "-j")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Address        string `json:"address"`
		Class          string `json:"class"`
		Title          string `json:"title"`
		FocusHistoryID int    `json:"focusHistoryID"`
		PID            int    `json:"pid"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &raw); err != nil {
		return nil, fmt.Errorf("respuesta de hyprctl inválida: %w", err)
	}
	windows := make([]Window, 0, len(raw))
	for _, w := range raw {
		if !validAddress(w.Address) {
			continue
		}
		windows = append(windows, Window{Address: w.Address, Class: w.Class, Title: w.Title, FocusHistoryID: w.FocusHistoryID, PID: w.PID})
	}
	return windows, nil
}

// Focus enfoca la ventana de dirección address, también en otro escritorio
// virtual. Desde Hyprland 0.57, `hyprctl dispatch` toma una expresión de Lua
// (`hl.dsp.focus({ window = "address:<a>" })`) y rechaza la forma de antes
// (`focuswindow address:<a>`); las versiones anteriores, al revés. Se prueba
// la de Lua y, si no la enfocó, la de antes; si hyprctl no respondió, no se
// reintenta. hyprctl responde `ok` si la enfocó. El error es el de la forma
// que este Hyprland entiende: el del segundo intento si el primero no se
// entendió, y si no, el del primero.
func Focus(ctx context.Context, address string) error {
	if !validAddress(address) {
		return fmt.Errorf("dirección de ventana inválida: %q", address)
	}
	bin, err := hyprctl()
	if err != nil {
		return err
	}
	first := focusWith(ctx, bin, `hl.dsp.focus({ window = "address:`+address+`" })`)
	if first == nil {
		return nil
	}
	if errors.Is(first, errNoReply) || ctx.Err() != nil {
		return first
	}
	second := focusWith(ctx, bin, "focuswindow", "address:"+address)
	if second == nil {
		return nil
	}
	if errors.Is(first, errNotUnderstood) {
		return second
	}
	return first
}

// errNotUnderstood marca un dispatch que este Hyprland no entiende: 0.57 o
// posterior rechaza la forma de antes con un código de salida, y uno
// anterior responde `Invalid dispatcher` a la de Lua.
var errNotUnderstood = errors.New("hyprctl no entendió el dispatch")

// focusWith corre `hyprctl dispatch <args>` y exige `ok`.
func focusWith(ctx context.Context, bin string, args ...string) error {
	out, err := runHyprctl(ctx, bin, 64*1024, append([]string{"dispatch"}, args...)...)
	if exitErr := (*exec.ExitError)(nil); errors.As(err, &exitErr) {
		return fmt.Errorf("%w: %w", errNotUnderstood, err)
	}
	if err != nil {
		return err
	}
	reply := strings.TrimSpace(string(out))
	if strings.HasPrefix(reply, "Invalid dispatcher") {
		return fmt.Errorf("%w: %s", errNotUnderstood, firstLine(reply))
	}
	if reply != "ok" {
		return fmt.Errorf("hyprctl no enfocó la ventana: %s", firstLine(reply))
	}
	return nil
}

// hyprctl es la ruta de hyprctl si hay Hyprland, o ErrUnavailable.
func hyprctl() (string, error) {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return "", ErrUnavailable
	}
	bin, err := exec.LookPath("hyprctl")
	if err != nil {
		return "", ErrUnavailable
	}
	return bin, nil
}

// errNoReply marca un hyprctl que no respondió dentro de su plazo.
var errNoReply = errors.New("hyprctl no respondió")

// runHyprctl corre hyprctl con args y el plazo hyprctlWait, sin entrada, y
// devuelve su salida, de hasta max bytes: lo que pasa de ahí no se guarda.
func runHyprctl(ctx context.Context, bin string, max int, args ...string) ([]byte, error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, hyprctlWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = nil
	stdout := &capped{max: max}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	cmd.WaitDelay = hyprctlWait
	err := cmd.Run()
	if parent.Err() != nil {
		return nil, fmt.Errorf("hyprctl cancelado: %w", parent.Err())
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%w en %s", errNoReply, hyprctlWait)
	}
	if err != nil {
		return nil, fmt.Errorf("hyprctl falló: %w %s", err, firstLine(stderr.String()))
	}
	if stdout.over {
		return nil, fmt.Errorf("la salida de hyprctl supera %d bytes", max)
	}
	return stdout.buf.Bytes(), nil
}

// capped guarda hasta max bytes y descarta el resto, anotando que lo hubo.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); len(p) > room {
		c.over = true
		c.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// validAddress dice si a tiene la forma de una dirección de Hyprland.
func validAddress(a string) bool {
	hex, ok := strings.CutPrefix(a, "0x")
	if !ok || hex == "" || len(hex) > 16 {
		return false
	}
	for i := 0; i < len(hex); i++ {
		c := hex[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
