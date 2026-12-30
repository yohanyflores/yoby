package terminal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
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

// WorktreeWindowTitle devuelve el título de la ventana aparte de un worktree
// en ghostty (`yoby · <ws> · <nombre>`): no es el de la principal.
func WorktreeWindowTitle(wsID, name catalog.ID) string {
	return "yoby · " + wsID.String() + " · " + name.String()
}

// WorktreeTabVar es la variable de kitty que marca la pestaña de un worktree
// con su nombre (ADR-0046).
const WorktreeTabVar = "yoby_worktree"

// worktreeAttachArgs es el comando de la pestaña o la ventana de un worktree.
func worktreeAttachArgs(yobyExecutable string, wsID, name catalog.ID) []string {
	return []string{yobyExecutable, "attach", wsID.String(), "--worktree", name.String()}
}

// PlanWorktreeTab arma el plan del host que enfoca, en la ventana de kitty
// que escucha en socket, la pestaña del worktree name, o la abre con
// `yoby attach <ws> --worktree <nombre>` (ADR-0046).
func PlanWorktreeTab(choice Choice, socket string, wsID, name catalog.ID, yobyExecutable string) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{
		Binary:  choice.BinaryPath,
		Socket:  socket,
		Title:   tabTitle(TabEmojiWorktree, name.String()),
		Mark:    name.String(),
		MarkVar: WorktreeTabVar,
		Args:    worktreeAttachArgs(yobyExecutable, wsID, name),
		Env:     map[string]string{"YOBY_WORKSPACE": wsID.String()},
	})
	return p
}

// PlanWorktreeLaunch arma el plan del host que abre el worktree name en una
// ventana aparte: la vía de ghostty, que no tiene control remoto. Lleva la
// clase del workspace y otro título, que no cuenta como la principal.
func PlanWorktreeLaunch(choice Choice, wsID, name catalog.ID, yobyExecutable string) plan.Plan {
	return planLaunchWithArgs(choice, wsID, WorktreeWindowTitle(wsID, name), worktreeAttachArgs(yobyExecutable, wsID, name),
		map[string]string{"YOBY_WORKSPACE": wsID.String()}, nil)
}

// ForwardWindowTitle devuelve el título de la ventana de un reenvío
// (`yoby · <ws> · reenvío <puertos>`).
func ForwardWindowTitle(wsID catalog.ID, ports []string) string {
	return "yoby · " + wsID.String() + " · reenvío " + strings.Join(ports, " ")
}

// ParseWindow reconoce una ventana de yoby por su clase (`dev.yoby.ws-<ws>`)
// y devuelve su workspace. Una ventana cuyo título no es el de la ventana
// principal (`yoby · <ws>`) es secundaria: la de una lane, la de un reenvío,
// o una cuyo título cambió un programa. ok es false si la ventana no es de
// yoby.
func ParseWindow(class, title string) (wsID catalog.ID, secondary bool, ok bool) {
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
	return PlanLaunchWithSocket(choice, wsID, yobyExecutable, pathKeys, agentHandoff, "")
}

// PlanLaunchWithSocket es PlanLaunch y, en kitty con socketDir, abre además
// el control remoto de la ventana en un socket propio de ese proceso, para
// abrir en ella las pestañas de los reenvíos (ADR-0043). Crea antes la
// carpeta, solo para el usuario. Una ruta que no entra en un socket Unix se
// omite: la ventana se abre igual, sin control remoto.
func PlanLaunchWithSocket(choice Choice, wsID catalog.ID, yobyExecutable string, pathKeys map[config.KeyAction]config.KittyKey, agentHandoff, socketDir string) plan.Plan {
	return PlanWorkspaceWindow(choice, wsID, yobyExecutable, pathKeys, WindowOptions{AgentHandoff: agentHandoff, SocketDir: socketDir})
}

// WindowOptions son las opciones de la ventana del workspace.
type WindowOptions struct {
	// AgentHandoff es la marca con que la ventana confirma que sostiene el
	// agente SSH (ADR-0035); vacía, sin marca.
	AgentHandoff string
	// SocketDir es la carpeta del socket de control remoto de kitty; vacía,
	// sin socket.
	SocketDir string
	// Control abre la ventana de kitty con el tab `control` además del del
	// workspace, que queda con el foco (ADR-0045). Solo vale con socket.
	Control bool
}

// Marcas de los tabs de la ventana de kitty de yoby (ADR-0045): la variable
// yoby_tab de su ventana.
const (
	TabVar       = "yoby_tab"
	TabControl   = "control"
	TabWorkspace = "workspace"
	// TabForwards es la pestaña de los reenvíos: cada reenvío es un panel
	// de ella, y todos llevan esta marca.
	TabForwards = "forwards"
)

// Emoji delante del título de cada tab de kitty que abre yoby, para
// distinguirlos de un vistazo; ningún tab se reconoce por su título, sino
// por sus variables (ADR-0045).
const (
	TabEmojiControl   = "⚙️"
	TabEmojiWorkspace = "💻"
	TabEmojiWorktree  = "🌿"
	TabEmojiForward   = "🔌"

	controlTabTitle  = TabEmojiControl + " control"
	forwardsTabTitle = TabEmojiForward + " reenvíos"
)

// tabTitle es el título de un tab de yoby: su emoji y su nombre.
func tabTitle(emoji, name string) string { return emoji + " " + name }

// PlanWorkspaceWindow arma el plan del host que abre la ventana del
// workspace, conectada a su sesión con `<yoby> attach <ws>`. En kitty con
// socket, el tab del workspace se marca con yoby_tab=workspace, la ventana
// trae el atajo del control (con un binario de ruta segura) y, con
// opts.Control, nace con el tab `control` (`<yoby> control <ws>`) y el del
// workspace con el foco. En ghostty, o sin socket, como siempre.
func PlanWorkspaceWindow(choice Choice, wsID catalog.ID, yobyExecutable string, pathKeys map[config.KeyAction]config.KittyKey, opts WindowOptions) plan.Plan {
	attach := workspaceAttachArgs(yobyExecutable, wsID, opts.AgentHandoff)
	extra := PathKeyMaps(yobyExecutable, pathKeys)
	var p plan.Plan
	spec := kittySocketSpec(opts.SocketDir, wsID)
	if choice.Name != config.TerminalKitty || spec == "" {
		launch := planLaunchWithArgs(choice, wsID, WindowTitle(wsID), attach,
			map[string]string{"YOBY_WORKSPACE": wsID.String()}, extra)
		p.Add(launch.Steps...)
		return p
	}
	p.Add(plan.MkdirStep{Path: opts.SocketDir, Perm: 0o700})
	extra = append([]string{"--listen-on", "unix:" + spec, "-o", "allow_remote_control=socket-only"}, extra...)
	extra = append(extra, ControlKeyMap(yobyExecutable, pathKeys[config.KeyControl])...)
	var control []string
	if opts.Control {
		control = []string{yobyExecutable, "control", wsID.String()}
	}
	launch := planLaunchWithArgs(choice, wsID, WindowTitle(wsID), attach,
		map[string]string{"YOBY_WORKSPACE": wsID.String()}, extra)
	for _, step := range launch.Steps {
		if t, ok := step.(plan.TerminalLaunchStep); ok {
			t.Stdin = KittyWorkspaceSession(WindowClass(wsID), WindowTitle(wsID), attach, control)
			step = t
		}
		p.Add(step)
	}
	return p
}

func workspaceAttachArgs(yobyExecutable string, wsID catalog.ID, agentHandoff string) []string {
	attach := []string{yobyExecutable, "attach", wsID.String()}
	if agentHandoff != "" {
		attach = append(attach, "--agent-handoff", agentHandoff)
	}
	return attach
}

// KittyWorkspaceSession es la sesión de kitty de la ventana del workspace
// con socket: el tab del workspace, con su título y marcado con
// yoby_tab=workspace y, con
// control, antes el tab `control` (yoby_tab=control) y `focus` al final, que
// deja el foco en el del workspace. La clase y el título van en la sesión,
// así que ni los tabs ni los programas cambian el título de la ventana.
func KittyWorkspaceSession(class, title string, attach, control []string) string {
	var b strings.Builder
	b.WriteString("os_window_class " + class + "\nos_window_title " + title + "\n")
	if len(control) > 0 {
		b.WriteString("new_tab " + controlTabTitle + "\n")
		b.WriteString("launch --var " + TabVar + "=" + TabControl + " " + quoteWords(control) + "\n")
	}
	b.WriteString("new_tab " + workspaceTabTitle(class) + "\n")
	b.WriteString("launch --var " + TabVar + "=" + TabWorkspace + " " + quoteWords(attach) + "\n")
	if len(control) > 0 {
		b.WriteString("focus\n")
	}
	return b.String()
}

// workspaceTabTitle es el nombre del tab del workspace: el del workspace, de
// la clase de la ventana.
func workspaceTabTitle(class string) string {
	return tabTitle(TabEmojiWorkspace, strings.TrimPrefix(class, "dev.yoby.ws-"))
}

func quoteWords(args []string) string {
	words := make([]string, len(args))
	for i, a := range args {
		words[i] = kittyQuote(a)
	}
	return strings.Join(words, " ")
}

// ControlKeyMap es el `-o map` del atajo del control (`<yoby> control
// --toggle`, en segundo plano), o nada con el atajo desactivado o un binario
// de ruta insegura. Como corre en segundo plano, el proceso es hijo del kitty
// de la ventana y da con su socket por el PPID.
func ControlKeyMap(yoby string, key config.KittyKey) []string {
	if key == "" || !SafeBinaryPath(yoby) {
		return nil
	}
	return []string{"-o", "map " + string(key) + " launch --type=background " + yoby + " control --toggle"}
}

// PlanWorkspaceTab arma el plan del host que abre, en la ventana de kitty que
// escucha en socket, el tab del workspace (yoby_tab=workspace) que le falta, o
// lo enfoca si ya está (ADR-0045).
func PlanWorkspaceTab(choice Choice, socket string, wsID catalog.ID, yobyExecutable, agentHandoff string) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{
		Binary:  choice.BinaryPath,
		Socket:  socket,
		Title:   tabTitle(TabEmojiWorkspace, wsID.String()),
		Mark:    TabWorkspace,
		MarkVar: TabVar,
		Args:    workspaceAttachArgs(yobyExecutable, wsID, agentHandoff),
		Env:     map[string]string{"YOBY_WORKSPACE": wsID.String()},
	})
	return p
}

// PlanControlTab arma el plan del host que abre, en la ventana de kitty que
// escucha en socket, el tab `control` (yoby_tab=control), o lo enfoca si ya
// está.
func PlanControlTab(choice Choice, socket string, wsID catalog.ID, yobyExecutable string) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{
		Binary:  choice.BinaryPath,
		Socket:  socket,
		Title:   controlTabTitle,
		Mark:    TabControl,
		MarkVar: TabVar,
		Args:    []string{yobyExecutable, "control", wsID.String()},
		Env:     map[string]string{"YOBY_WORKSPACE": wsID.String()},
	})
	return p
}

// KittyTabInfo es un tab de una ventana de kitty: si es el activo y las
// variables de sus ventanas.
type KittyTabInfo struct {
	Active bool
	Vars   map[string]string
}

// NeedsWorkspaceTab dice si a la ventana le falta el tab del workspace: tiene
// el tab `control` y ninguno del workspace. Una ventana sin marcas (abierta
// antes del control) no cuenta.
func NeedsWorkspaceTab(tabs []KittyTabInfo) bool {
	control, ws := false, false
	for _, t := range tabs {
		control = control || t.Vars[TabVar] == TabControl
		ws = ws || t.Vars[TabVar] == TabWorkspace
	}
	return control && !ws
}

// KittyWindowSocket es el socket de control remoto de la ventana de kitty de
// wsID con el proceso pid, en dir; vacío sin carpeta o sin pid.
func KittyWindowSocket(dir string, wsID catalog.ID, pid int) string {
	if dir == "" || pid <= 0 {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d.sock", wsID, pid))
}

// maxSocketPath es lo que admite la ruta de un socket Unix, con margen para
// el PID que kitty pone en lugar de {kitty_pid}.
const maxSocketPath = 100

// KittySocketDir es la carpeta de los sockets de control remoto de las
// ventanas de kitty, en runtimeDir; vacía sin runtimeDir.
func KittySocketDir(runtimeDir string) string {
	if runtimeDir == "" || !filepath.IsAbs(runtimeDir) {
		return ""
	}
	return filepath.Join(runtimeDir, "yoby", "kitty")
}

// kittySocketSpec es el socket de la ventana de wsID con {kitty_pid}, que
// kitty reemplaza por su PID: así no choca con un socket viejo ni con otra
// ventana del mismo workspace. Vacío si no hay carpeta o la ruta no entra.
func kittySocketSpec(dir string, wsID catalog.ID) string {
	if dir == "" {
		return ""
	}
	spec := filepath.Join(dir, wsID.String()+"-{kitty_pid}.sock")
	if len(spec)-len("{kitty_pid}")+10 > maxSocketPath {
		return ""
	}
	return spec
}

// ForwardTabTitle es el título del panel de un reenvío, dentro de la
// pestaña `🔌 reenvíos` de la ventana del workspace (`reenvío <puertos>`).
func ForwardTabTitle(ports []string) string {
	return "reenvío " + strings.Join(ports, " ")
}

// forwardArgs es el comando del reenvío que se sostiene solo: si se cae, se
// vuelve a levantar (`forward --keep`).
// Con openBrowser, abre el navegador la primera vez que queda listo
// (ADR-0044).
func forwardArgs(yobyExecutable string, wsID catalog.ID, ports []string, openBrowser bool) []string {
	args := []string{yobyExecutable, "forward", "--workspace", wsID.String(), "--keep"}
	if openBrowser {
		args = append(args, "--open-browser")
	}
	return append(args, ports...)
}

// forwardKeys son las claves de los puertos de un reenvío: `5173`, o
// `postgres_5432` si es de un servicio, cuyo nombre no tiene `_`.
func forwardKeys(ports []string) []string {
	keys := make([]string, len(ports))
	for i, p := range ports {
		parts := strings.Split(p, ":")
		keys[i] = parts[0]
		if len(parts) > 1 && parts[0] != "" && (parts[0][0] < '0' || parts[0][0] > '9') {
			keys[i] = parts[0] + "_" + parts[1]
		}
	}
	return keys
}

// ForwardTabMark es la marca de la pestaña del reenvío de ports: las claves
// de sus puertos, separadas por `-`.
func ForwardTabMark(ports []string) string { return strings.Join(forwardKeys(ports), "-") }

// PlanFocusForwardTab arma el plan que solo enfoca la pestaña del reenvío
// de ports, si la encuentra: el reenvío ya está vivo (ADR-0044).
func PlanFocusForwardTab(choice Choice, socket string, ports []string) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{Binary: choice.BinaryPath, Socket: socket, Title: ForwardTabTitle(ports), Mark: ForwardTabMark(ports), FocusOnly: true,
		Group: TabForwards, GroupTitle: forwardsTabTitle})
	return p
}

// PlanForwardTab arma el plan del host que enfoca, en la ventana de kitty que
// escucha en socket, la pestaña del reenvío de ports, o la abre si no existe
// (ADR-0043).
func PlanForwardTab(choice Choice, socket string, wsID catalog.ID, ports []string, yobyExecutable string, openBrowser bool) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{
		Binary: choice.BinaryPath,
		Socket: socket,
		Mark:   ForwardTabMark(ports),
		Keys:   forwardKeys(ports),
		Title:  ForwardTabTitle(ports),
		// Un panel de la pestaña de los reenvíos, no una pestaña propia.
		Group:      TabForwards,
		GroupTitle: forwardsTabTitle,
		Args:       forwardArgs(yobyExecutable, wsID, ports, openBrowser),
		Env:        map[string]string{"YOBY_WORKSPACE": wsID.String()},
	})
	return p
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

// PlanForwardLaunch arma el plan del host para abrir una ventana aparte que
// reenvía ports de wsID con `<yobyExecutable> forward --workspace <ws> --keep
// <puertos>`: es la vía de ghostty, que no tiene control remoto (ADR-0043).
// Usa la clase del workspace, para que el escritorio la agrupe con su ícono,
// y otro título, para que no cuente como la principal. Lleva YOBY_WORKSPACE y
// no los atajos de rutas: no hay un panel del que tomarlas.
func PlanForwardLaunch(choice Choice, wsID catalog.ID, ports []string, yobyExecutable string, openBrowser bool) plan.Plan {
	return planLaunchWithArgs(choice, wsID, ForwardWindowTitle(wsID, ports), forwardArgs(yobyExecutable, wsID, ports, openBrowser),
		map[string]string{"YOBY_WORKSPACE": wsID.String()}, nil)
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
		// del entorno de la ventana. La clase y el título van en la sesión,
		// que kitty lee de su entrada: solo valen para la ventana que ella
		// crea. Con `--class` y `--title`, una pestaña desacoplada o una
		// ventana nueva del mismo proceso los heredaría y pasaría por la del
		// workspace (ADR-0041).
		args = append([]string{
			"--session", "-",
			"-o", "clipboard_control=write-clipboard write-primary",
			"-o", "map ctrl+alt+v launch --type=background " + kittyQuote(cmdArgs[0]) + " send --notify",
		}, kittyMaps...)
		var p plan.Plan
		p.Add(plan.TerminalLaunchStep{
			Binary: choice.BinaryPath,
			Args:   args,
			Env:    env,
			Stdin:  KittySession(class, title, cmdArgs),
		})
		return p
	}

	var p plan.Plan
	p.Add(plan.TerminalLaunchStep{
		Binary: choice.BinaryPath,
		Args:   args,
		Env:    env,
	})
	return p
}

// KittySession es la sesión de kitty de una ventana de yoby: su clase, su
// título y el comando, con cada palabra entre comillas.
func KittySession(class, title string, cmdArgs []string) string {
	words := make([]string, len(cmdArgs))
	for i, a := range cmdArgs {
		words[i] = kittyQuote(a)
	}
	return "os_window_class " + class + "\nos_window_title " + title + "\nlaunch " + strings.Join(words, " ") + "\n"
}

// kittyQuote cita una palabra para la línea de un `map … launch` de kitty,
// que la separa como una shell: entre comillas simples, y cada comilla simple
// como '"'"'.
func kittyQuote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

// Window es una ventana del escritorio, como la observa el borde (ADR-0041).
type Window struct {
	Address string
	Class   string
	Title   string
	// FocusHistoryID: cuanto más bajo, más reciente fue su último foco.
	FocusHistoryID int
	// PID es el proceso de la ventana (0 si no se conoce).
	PID int
}

// MainWindow elige, entre windows, la ventana principal de wsID: la de su
// clase exacta y el título de la ventana principal, nunca una secundaria. Si hay
// varias, la usada más recientemente. ok es false si no hay ninguna.
func MainWindow(wsID catalog.ID, windows []Window) (w Window, ok bool) {
	for _, c := range windows {
		id, secondary, yoby := ParseWindow(c.Class, c.Title)
		if !yoby || secondary || id != wsID {
			continue
		}
		if !ok || c.FocusHistoryID < w.FocusHistoryID {
			w, ok = c, true
		}
	}
	return w, ok
}

// PlanCloseWindows arma el plan del host que cierra las ventanas de wsID al
// apagarlo (ADR-0045): con kittyBinary, en cada instancia de kitty del
// workspace por su socket (sockets, `<ws>-<pid>.sock`), las ventanas del SO
// de la clase de wsID; y termina cada otro proceso de windows cuya única
// ventana es de esa clase. Un proceso con varias ventanas queda: una ventana
// nueva de ghostty hereda la clase de la de yoby (ADR-0041), así que no se
// sabe si alguna es del usuario; shared son esos procesos, para avisarlo.
// Sin nada que cerrar, el plan está vacío.
func PlanCloseWindows(wsID catalog.ID, kittyBinary string, sockets []string, windows []Window) (p plan.Plan, shared int) {
	step := plan.WindowsCloseStep{Binary: kittyBinary, Class: WindowClass(wsID), Workspace: wsID.String()}
	closed := map[int]bool{}
	if kittyBinary != "" {
		prefix := wsID.String() + "-"
		for _, s := range sockets {
			name := filepath.Base(s)
			if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".sock") {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".sock"))
			if err != nil || pid <= 0 {
				continue
			}
			step.Sockets = append(step.Sockets, s)
			closed[pid] = true
		}
	}
	own, count := map[int]bool{}, map[int]int{}
	for _, w := range windows {
		if w.PID <= 1 {
			continue
		}
		count[w.PID]++
		if w.Class == step.Class {
			own[w.PID] = true
		}
	}
	for pid := range own {
		switch {
		case closed[pid]:
		case count[pid] == 1:
			step.PIDs = append(step.PIDs, pid)
		default:
			shared++
		}
	}
	slices.Sort(step.PIDs)
	if len(step.Sockets) > 0 || len(step.PIDs) > 0 {
		p.Add(step)
	}
	return p, shared
}

// PlanFocus arma el plan del host que enfoca w.
func PlanFocus(w Window) plan.Plan {
	var p plan.Plan
	p.Add(plan.WindowFocusStep{Address: w.Address})
	return p
}

// desktopEntryPaths son las rutas de la entrada de escritorio de wsID, de la
// carpeta de sus íconos y del ícono suelto de antes (ADR-0041), bajo dataDir.
// Una ruta que no es absoluta, o que tiene caracteres de control o `\`, que
// una entrada de escritorio no admite, es un error.
func desktopEntryPaths(wsID catalog.ID, dataDir string) (entry, iconDir, legacy string, err error) {
	if !filepath.IsAbs(dataDir) || config.HasControlChars(dataDir) || strings.Contains(dataDir, `\`) {
		return "", "", "", fmt.Errorf("la carpeta de datos %q no sirve para una entrada de escritorio", dataDir)
	}
	name := WindowClass(wsID)
	icons := filepath.Join(dataDir, "yoby", "icons")
	return filepath.Join(dataDir, "applications", name+".desktop"), filepath.Join(icons, name), filepath.Join(icons, name+".svg"), nil
}

// desktopIconName es el nombre del SVG: sale de su contenido, para que otro
// ícono sea otra ruta. Un escritorio que guarda la imagen por su ruta (como
// DMS) no mostraría el cambio si se reescribiera el mismo archivo (ADR-0042).
func desktopIconName(svg string) string {
	sum := sha256.Sum256([]byte(svg))
	return hex.EncodeToString(sum[:8]) + ".svg"
}

// PlanDesktopEntry arma el plan del host que deja la entrada de escritorio
// oculta de wsID, con su ícono svg, en dataDir (ADR-0041): primero el ícono
// y después la entrada, las dos atómicas. yobyExec va en Exec si es una ruta
// segura; si no, `yoby` a secas.
func PlanDesktopEntry(wsID catalog.ID, svg, yobyExec, dataDir string) (plan.Plan, error) {
	entryPath, iconDir, legacy, err := desktopEntryPaths(wsID, dataDir)
	if err != nil {
		return plan.Plan{}, err
	}
	svgPath := filepath.Join(iconDir, desktopIconName(svg))
	bin := "yoby"
	if SafeBinaryPath(yobyExec) {
		bin = yobyExec
	}
	content := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=" + WindowTitle(wsID) + "\n" +
		"NoDisplay=true\n" +
		"StartupWMClass=" + WindowClass(wsID) + "\n" +
		"Icon=" + svgPath + "\n" +
		"Exec=" + bin + " open " + wsID.String() + "\n"
	var p plan.Plan
	// La carpeta de los íconos del workspace se vacía antes: así no quedan
	// los de antes, ni el suelto de versiones anteriores.
	p.Add(
		plan.RemoveStep{Path: legacy},
		plan.RemoveStep{Path: iconDir, Recursive: true},
		plan.MkdirStep{Path: filepath.Dir(iconDir), Perm: 0o755},
		plan.MkdirStep{Path: iconDir, Perm: 0o755},
		plan.WriteFileStep{Path: svgPath, Content: svg, Perm: 0o644, Atomic: true},
		plan.MkdirStep{Path: filepath.Dir(entryPath), Perm: 0o755},
		plan.WriteFileStep{Path: entryPath, Content: content, Perm: 0o644, Atomic: true},
	)
	return p, nil
}

// PlanRemoveDesktopEntry arma el plan del host que borra la entrada de
// escritorio de wsID y sus íconos; si no existen, no hay nada que hacer.
func PlanRemoveDesktopEntry(wsID catalog.ID, dataDir string) (plan.Plan, error) {
	entryPath, iconDir, legacy, err := desktopEntryPaths(wsID, dataDir)
	if err != nil {
		return plan.Plan{}, err
	}
	var p plan.Plan
	p.Add(plan.RemoveStep{Path: entryPath}, plan.RemoveStep{Path: iconDir, Recursive: true}, plan.RemoveStep{Path: legacy})
	return p, nil
}

// PlanPreviousTab arma el plan que vuelve, en la ventana de kitty que escucha
// en socket, al tab que tuvo el foco antes (ADR-0045).
func PlanPreviousTab(choice Choice, socket string) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{Binary: choice.BinaryPath, Socket: socket, FocusPrevious: true})
	return p
}

// PlanFocusControlTab arma el plan que solo enfoca el tab `control` de la
// ventana de kitty que escucha en socket.
func PlanFocusControlTab(choice Choice, socket string) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{Binary: choice.BinaryPath, Socket: socket, Title: controlTabTitle, Mark: TabControl, MarkVar: TabVar, FocusOnly: true})
	return p
}

// PlanWorkspaceTabColor arma el plan que pinta de rojo, o devuelve a su color,
// los tabs que abrió yoby en las ventanas de kitty que escuchan en sockets:
// los que llevan su marca, nunca los del usuario (ADR-0050).
func PlanWorkspaceTabColor(kittyBinary string, sockets []string, red bool) plan.Plan {
	var p plan.Plan
	for _, s := range sockets {
		p.Add(plan.KittyTabColorStep{Binary: kittyBinary, Socket: s, Vars: []string{TabVar, WorktreeTabVar}, Red: red})
	}
	return p
}

// PlanFocusWorkspaceTab arma el plan que enfoca el tab de la sesión del
// workspace en la ventana de kitty que escucha en socket.
func PlanFocusWorkspaceTab(kittyBinary, socket string, wsID catalog.ID) plan.Plan {
	var p plan.Plan
	p.Add(plan.KittyTabStep{Binary: kittyBinary, Socket: socket, Title: tabTitle(TabEmojiWorkspace, wsID.String()), Mark: TabWorkspace, MarkVar: TabVar, FocusOnly: true})
	return p
}
