package terminal

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
)

// Installed contiene las rutas encontradas en el PATH para kitty y ghostty.
type Installed struct {
	KittyPath   string
	GhosttyPath string
}

// Detect busca kitty y ghostty en el PATH actual sin ejecutarlas.
func Detect() Installed {
	kitty, _ := exec.LookPath("kitty")
	ghostty, _ := exec.LookPath("ghostty")
	return Installed{
		KittyPath:   kitty,
		GhosttyPath: ghostty,
	}
}

// maxStdin es lo que cabe en un tubo sin lector: en Linux, al menos una
// página, aun con el límite de páginas por usuario agotado.
const maxStdin = 4096

// Launch inicia la terminal como un proceso independiente (Setsid, salidas a
// /dev/null) y libera el proceso sin esperar a que termine. Su entrada es
// stdin, o /dev/null si es vacía.
func Launch(binary string, args []string, extraEnv map[string]string, stdin string) error {
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", os.DevNull, err)
	}
	defer func() { _ = devNull.Close() }()

	cmd := exec.Command(binary, args...)
	cmd.Stdin = devNull
	if stdin != "" {
		// Se escribe entera antes de lanzar, y la escritura se cierra: la
		// terminal no depende de que yoby siga vivo para leerla.
		if len(stdin) > maxStdin {
			return fmt.Errorf("la entrada de %s tiene %d bytes; el máximo es %d", binary, len(stdin), maxStdin)
		}
		r, w, err := os.Pipe()
		if err != nil {
			return fmt.Errorf("crear la entrada de %s: %w", binary, err)
		}
		defer func() { _ = r.Close() }()
		_, err = w.WriteString(stdin)
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("escribir la entrada de %s: %w", binary, err)
		}
		cmd.Stdin = r
	}
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	cmd.Env = mergeEnv(os.Environ(), extraEnv)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("iniciar %s: %w", binary, err)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func mergeEnv(base []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, override := extra[k]; override {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		out = append(out, k+"="+extra[k])
	}
	return out
}
