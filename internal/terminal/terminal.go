package terminal

import (
	"fmt"
	"strings"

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

// ParseWindow reconoce una ventana de yoby por su clase (`dev.yoby.ws-<ws>`)
// y devuelve su workspace. Una ventana cuyo título no es el de la ventana
// principal (`yoby · <ws>`) cuenta como una ventana de lane. ok es false si la
// ventana no es de yoby.
func ParseWindow(class, title string) (wsID catalog.ID, lane bool, ok bool) {
	name, found := strings.CutPrefix(class, "dev.yoby.ws-")
	if !found {
		return catalog.ID{}, false, false
	}
	id, err := catalog.ParseID(name)
	if err != nil {
		return catalog.ID{}, false, false
	}
	return id, title != WindowTitle(id), true
}

// PlanLaunch arma el plan del host para abrir una ventana independiente conectada
// a la sesión de wsID mediante `<yobyExecutable> attach <ws>`. En kitty, pathKeys
// son los atajos de rutas ya resueltos (ADR-0031): uno vacío está desactivado.
// agentHandoff, si no es vacía, es la marca con que la ventana confirma que ya
// sostiene el agente SSH (ADR-0035).
func PlanLaunch(choice Choice, wsID catalog.ID, yobyExecutable string, pathKeys map[config.KeyAction]config.KittyKey, agentHandoff string) plan.Plan {
	attach := []string{yobyExecutable, "attach", wsID.String()}
	if agentHandoff != "" {
		attach = append(attach, "--agent-handoff", agentHandoff)
	}
	return planLaunchWithArgs(choice, wsID, WindowTitle(wsID),
		attach,
		map[string]string{"YOBY_WORKSPACE": wsID.String()},
		PathKeyMaps(yobyExecutable, pathKeys))
}

// HintsRegex reconoce, en una línea de la pantalla, una ruta: una con al
// menos una `/`, o un nombre con extensión, con un sufijo `:línea[:columna]`
// opcional. No incluye espacios, comillas ni `$`, y no termina en `.`.
const HintsRegex = `(?:[\w.+@~-]*/)+[\w.+@~-]*[\w+@~-](?::\d+){0,2}|[\w+@~-][\w.+@~-]*\.\w+(?::\d+){0,2}`

// pathKeyCommands son, por atajo, el comando de yoby y si toma la ruta con
// hints (true) o del portapapeles (false).
var pathKeyCommands = []struct {
	action config.KeyAction
	args   string
	hints  bool
}{
	{config.KeyView, "view --notify", true},
	{config.KeyViewFloating, "view --in floating --notify", true},
	{config.KeyViewRight, "view --in right --notify", true},
	{config.KeyViewDown, "view --in down --notify", true},
	{config.KeyViewTab, "view --in tab --notify", true},
	{config.KeyDownloadOpen, "receive --from-pane --downloads --open --notify", true},
	{config.KeyDownloadCopy, "receive --from-pane --downloads --clipboard --notify", true},
	{config.KeyViewClipboard, "view --from-clipboard --notify", false},
	{config.KeyDownloadOpenClipboard, "receive --from-clipboard --downloads --open --notify", false},
	{config.KeyDownloadCopyClipboard, "receive --from-clipboard --downloads --clipboard --notify", false},
}

// SafeBinaryPath dice si la ruta del binario de yoby puede ir en un atajo de
// rutas: kitty expande variables en dos lecturas, así que solo se aceptan
// letras, dígitos, `/`, `.`, `_`, `+` y `-` (ADR-0031).
func SafeBinaryPath(p string) bool {
	if p == "" {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '.' || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

// PathKeyMaps arma un `-o map` de kitty por cada atajo de rutas activo de
// keys (ADR-0031): con hints, kitty corre en segundo plano el programa, que
// termina en `--`, con la ruta elegida como último argumento; con el
// portapapeles, el comando sin hints. Con un binario de ruta insegura no
// arma ninguno; un atajo vacío está desactivado.
func PathKeyMaps(yoby string, keys map[config.KeyAction]config.KittyKey) []string {
	if !SafeBinaryPath(yoby) {
		return nil
	}
	var out []string
	for _, c := range pathKeyCommands {
		key := keys[c.action]
		if key == "" {
			continue
		}
		program := "launch --type=background " + yoby + " " + c.args
		var action string
		if c.hints {
			action = "kitten hints --type=regex --regex " + kittyQuote(HintsRegex) + " --program " + kittyQuote(program+" --")
		} else {
			action = program
		}
		out = append(out, "-o", "map "+string(key)+" "+action)
	}
	return out
}

// PlanLaneLaunch arma el plan del host para abrir una ventana independiente
// conectada a la sesión viva de laneID en wsID mediante
// `<yobyExecutable> attach <ws> --lane <lane>`.
func PlanLaneLaunch(choice Choice, wsID, laneID catalog.ID, yobyExecutable string) plan.Plan {
	return planLaunchWithArgs(choice, wsID, LaneWindowTitle(wsID, laneID),
		[]string{yobyExecutable, "attach", wsID.String(), "--lane", laneID.String()},
		map[string]string{"YOBY_WORKSPACE": wsID.String(), "YOBY_LANE": laneID.String()}, nil)
}

// planLaunchWithArgs arma el paso de la ventana. kittyMaps son opciones
// `-o map …` extra para kitty (los atajos de rutas).
func planLaunchWithArgs(choice Choice, wsID catalog.ID, title string, cmdArgs []string, env map[string]string, kittyMaps []string) plan.Plan {
	class := WindowClass(wsID)

	var args []string
	switch choice.Name {
	case config.TerminalGhostty:
		// El workspace puede escribir el portapapeles del host (OSC 52) pero
		// no leerlo (ADR-0028). ghostty no tiene un atajo que ejecute
		// comandos: el del escritorio usa `yoby send --active-window`.
		args = append([]string{
			"--class=" + class,
			"--title=" + title,
			"--clipboard-write=allow",
			"--clipboard-read=deny",
			"-e",
		}, cmdArgs...)
	default:
		// kitty: escritura sin lectura, y ctrl+alt+v envía el portapapeles
		// del host con `yoby send`, que hereda YOBY_WORKSPACE (y YOBY_LANE)
		// del entorno de la ventana.
		args = append([]string{
			"--class", class,
			"--title", title,
			"-o", "clipboard_control=write-clipboard write-primary",
			"-o", "map ctrl+alt+v launch --type=background " + kittyQuote(cmdArgs[0]) + " send --notify",
		}, kittyMaps...)
		args = append(args, cmdArgs...)
	}

	var p plan.Plan
	p.Add(plan.TerminalLaunchStep{
		Binary: choice.BinaryPath,
		Args:   args,
		Env:    env,
	})
	return p
}

// kittyQuote cita una palabra para la línea de un `map … launch` de kitty,
// que la separa como una shell: entre comillas simples, y cada comilla simple
// como '"'"'.
func kittyQuote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}
