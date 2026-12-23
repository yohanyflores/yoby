package commands

import (
	"context"

	"github.com/yohanyflores/yoby/internal/sys/local"
)

// WithoutPrompts marca ctx para que ningún proceso que lance un comando
// pregunte en la terminal (ADR-0038): `ssh` corre con BatchMode=yes, y
// `ssh-add` y `git`, sin terminal. Una llave con passphrase es entonces
// identity.passphrase_required, y un `ssh` que necesitaba preguntar,
// target.ssh_failed. La usa el manager, que ocupa la terminal.
func WithoutPrompts(ctx context.Context) context.Context {
	return local.WithoutPrompts(ctx)
}

// PromptsDisabled dice si ctx lleva la marca de WithoutPrompts.
func PromptsDisabled(ctx context.Context) bool {
	return local.PromptsDisabled(ctx)
}

// InteractiveTerminal dice si la entrada y la salida estándar son una
// terminal: donde `yoby` sin argumentos abre el manager.
func InteractiveTerminal() bool {
	return local.HasInteractiveTerminal()
}
