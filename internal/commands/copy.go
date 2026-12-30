package commands

import "context"

// CopyText deja text en el portapapeles de este host. Dice false si no hay uno
// que yoby pueda usar. Lo usa la TUI, que captura el mouse; el CLI no lo
// expone.
func CopyText(ctx context.Context, text string) bool {
	return copyText(ctx, text, defaultSendDeps())
}

func copyText(ctx context.Context, text string, deps sendDeps) bool {
	cb, err := deps.openClipboard()
	return err == nil && cb.CanWrite() && cb.WriteText(ctx, text) == nil
}
