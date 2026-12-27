package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ErrUnavailable indica que git no está en el PATH o no responde.
var ErrUnavailable = errors.New("git no está disponible")

// CheckAvailable comprueba que git esté instalado y responda, con
// `git --version`. No toca ningún repositorio.
func CheckAvailable(ctx context.Context) error {
	path, err := exec.LookPath("git")
	if err != nil {
		return fmt.Errorf("%w: no está en el PATH", ErrUnavailable)
	}
	out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("%w: `git --version` falló: %s", ErrUnavailable, detail)
	}
	return nil
}
