// Comando yoby: launcher terminal-first de gestión de workspaces.
package main

import (
	"os"

	"github.com/yohanyflores/yoby/internal/cli"
)

// version se inyecta al compilar con -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, version))
}
