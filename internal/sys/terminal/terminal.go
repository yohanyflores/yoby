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

// Launch inicia la terminal como un proceso independiente (Setsid, entrada y
// salidas redirigidas a /dev/null) y libera el proceso sin esperar a que termine.
func Launch(binary string, args []string, extraEnv map[string]string) error {
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", os.DevNull, err)
	}
	defer func() { _ = devNull.Close() }()

	cmd := exec.Command(binary, args...)
	cmd.Stdin = devNull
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
