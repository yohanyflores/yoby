package local

import (
	"github.com/yohanyflores/yoby/internal/plan"
	systerm "github.com/yohanyflores/yoby/internal/sys/terminal"
)

// InstalledTerminals re-exporta la observación de terminales instaladas en el host.
type InstalledTerminals = systerm.Installed

// DetectTerminals busca kitty y ghostty en el PATH actual sin ejecutarlas.
func DetectTerminals() InstalledTerminals {
	return systerm.Detect()
}

func runTerminalLaunchStep(s plan.TerminalLaunchStep) error {
	return systerm.Launch(s.Binary, s.Args, s.Env, s.Stdin)
}

// FindKittySocket re-exporta la búsqueda del socket vivo de una ventana de
// kitty del workspace (ADR-0043).
func FindKittySocket(dir, ws string) (string, bool) { return systerm.FindKittySocket(dir, ws) }
