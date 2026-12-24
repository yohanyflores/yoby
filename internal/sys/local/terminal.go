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
