// Comando yoby: launcher terminal-first de gestión de workspaces.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/yohanyflores/yoby/internal/cli"
	"github.com/yohanyflores/yoby/internal/tui"
)

// version se inyecta al compilar con -ldflags "-X main.version=...".
var version = "dev"

func newSignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()
	return ctx, stop
}

func main() {
	ctx, stop := newSignalContext(context.Background())
	defer stop()
	// Los drivers: el CLI, el manager que abre `yoby` sin argumentos y el
	// control de un workspace (`yoby control <ws>`).
	os.Exit(cli.RunWithDrivers(ctx, os.Args[1:], os.Stdout, os.Stderr, version, tui.Run, tui.RunControl))
}
