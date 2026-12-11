package terminal

import (
	"fmt"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Installed describe las rutas resueltas en el PATH para las terminales soportadas.
type Installed struct {
	KittyPath   string
	GhosttyPath string
}

// Choice es la terminal elegida junto con la ruta absoluta a su binario.
type Choice struct {
	Name       config.TerminalName
	BinaryPath string
}

// NotFoundError indica que local.toml declara una terminal que no está instalada en el PATH.
type NotFoundError struct {
	Terminal config.TerminalName
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("la terminal %q declarada en local.toml no está instalada en el PATH", e.Terminal)
}

// NotConfiguredError indica que local.toml no declara terminal y hay dos o ninguna instalada.
type NotConfiguredError struct {
	BothInstalled bool
}

func (e *NotConfiguredError) Error() string {
	if e.BothInstalled {
		return "kitty y ghostty están instaladas y local.toml no declara `terminal`; declara `terminal = \"kitty\"` o `terminal = \"ghostty\"` en local.toml"
	}
	return "no se encontró ni kitty ni ghostty en el PATH y local.toml no declara `terminal`; instala una y declara `terminal = \"kitty\"` o `terminal = \"ghostty\"` en local.toml"
}

// Choose aplica las reglas de elección de terminal de la spec `terminal`:
// - Si local.toml declara `terminal`, usa esa o devuelve *NotFoundError si no está en el PATH.
// - Si no la declara, usa la única instalada; si están las dos o ninguna, devuelve *NotConfiguredError.
func Choose(declared config.TerminalName, installed Installed) (Choice, error) {
	switch declared {
	case config.TerminalKitty:
		if installed.KittyPath == "" {
			return Choice{}, &NotFoundError{Terminal: config.TerminalKitty}
		}
		return Choice{Name: config.TerminalKitty, BinaryPath: installed.KittyPath}, nil
	case config.TerminalGhostty:
		if installed.GhosttyPath == "" {
			return Choice{}, &NotFoundError{Terminal: config.TerminalGhostty}
		}
		return Choice{Name: config.TerminalGhostty, BinaryPath: installed.GhosttyPath}, nil
	case "":
		hasKitty := installed.KittyPath != ""
		hasGhostty := installed.GhosttyPath != ""
		switch {
		case hasKitty && !hasGhostty:
			return Choice{Name: config.TerminalKitty, BinaryPath: installed.KittyPath}, nil
		case !hasKitty && hasGhostty:
			return Choice{Name: config.TerminalGhostty, BinaryPath: installed.GhosttyPath}, nil
		case hasKitty && hasGhostty:
			return Choice{}, &NotConfiguredError{BothInstalled: true}
		default:
			return Choice{}, &NotConfiguredError{BothInstalled: false}
		}
	default:
		return Choice{}, &NotFoundError{Terminal: declared}
	}
}

// WindowClass devuelve la clase / app ID de la ventana (`dev.yoby.ws-<ws>`).
// Como `ws-` empieza por una letra y `wsID` es un catalog.ID válido (kebab-case),
// siempre cumple las reglas de ID de aplicación GTK de ghostty incluso cuando
// el identificador del workspace empieza por un dígito.
func WindowClass(wsID catalog.ID) string {
	return "dev.yoby.ws-" + wsID.String()
}

// WindowTitle devuelve el título de la ventana (`yoby · <ws>`).
func WindowTitle(wsID catalog.ID) string {
	return "yoby · " + wsID.String()
}

// LaneWindowTitle devuelve el título de la ventana de una lane (`yoby · <ws> · <lane>`).
func LaneWindowTitle(wsID, laneID catalog.ID) string {
	return "yoby · " + wsID.String() + " · " + laneID.String()
}

// PlanLaunch arma el plan del host para abrir una ventana independiente conectada
// a la sesión de wsID mediante `<yobyExecutable> attach <ws>`.
func PlanLaunch(choice Choice, wsID catalog.ID, yobyExecutable string) plan.Plan {
	return planLaunchWithArgs(choice, wsID, WindowTitle(wsID),
		[]string{yobyExecutable, "attach", wsID.String()},
		map[string]string{"YOBY_WORKSPACE": wsID.String()})
}

// PlanLaneLaunch arma el plan del host para abrir una ventana independiente
// conectada a la sesión viva de laneID en wsID mediante
// `<yobyExecutable> attach <ws> --lane <lane>`.
func PlanLaneLaunch(choice Choice, wsID, laneID catalog.ID, yobyExecutable string) plan.Plan {
	return planLaunchWithArgs(choice, wsID, LaneWindowTitle(wsID, laneID),
		[]string{yobyExecutable, "attach", wsID.String(), "--lane", laneID.String()},
		map[string]string{"YOBY_WORKSPACE": wsID.String(), "YOBY_LANE": laneID.String()})
}

func planLaunchWithArgs(choice Choice, wsID catalog.ID, title string, cmdArgs []string, env map[string]string) plan.Plan {
	class := WindowClass(wsID)

	var args []string
	switch choice.Name {
	case config.TerminalGhostty:
		args = append([]string{
			"--class=" + class,
			"--title=" + title,
			"-e",
		}, cmdArgs...)
	default:
		// kitty
		args = append([]string{
			"--class", class,
			"--title", title,
		}, cmdArgs...)
	}

	var p plan.Plan
	p.Add(plan.TerminalLaunchStep{
		Binary: choice.BinaryPath,
		Args:   args,
		Env:    env,
	})
	return p
}
