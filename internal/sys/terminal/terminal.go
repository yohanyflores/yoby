package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Installed contiene las rutas encontradas en el PATH para kitty y ghostty.
type Installed struct {
	KittyPath   string
	GhosttyPath string
}

// Detect busca kitty y ghostty en el PATH actual sin ejecutarlas.
func Detect() Installed {
	kitty, _ := exec.LookPath("kitty")
	ghostty, _ := exec.LookPath("ghostty")
	return Installed{
		KittyPath:   kitty,
		GhosttyPath: ghostty,
	}
}

// maxStdin es lo que cabe en un tubo sin lector: en Linux, al menos una
// página, aun con el límite de páginas por usuario agotado.
const maxStdin = 4096

// Launch inicia la terminal como un proceso independiente (Setsid, salidas a
// /dev/null) y libera el proceso sin esperar a que termine. Su entrada es
// stdin, o /dev/null si es vacía.
func Launch(binary string, args []string, extraEnv map[string]string, stdin string) error {
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", os.DevNull, err)
	}
	defer func() { _ = devNull.Close() }()

	cmd := exec.Command(binary, args...)
	cmd.Stdin = devNull
	if stdin != "" {
		// Se escribe entera antes de lanzar, y la escritura se cierra: la
		// terminal no depende de que yoby siga vivo para leerla.
		if len(stdin) > maxStdin {
			return fmt.Errorf("la entrada de %s tiene %d bytes; el máximo es %d", binary, len(stdin), maxStdin)
		}
		r, w, err := os.Pipe()
		if err != nil {
			return fmt.Errorf("crear la entrada de %s: %w", binary, err)
		}
		defer func() { _ = r.Close() }()
		_, err = w.WriteString(stdin)
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("escribir la entrada de %s: %w", binary, err)
		}
		cmd.Stdin = r
	}
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	cmd.Env = mergeEnv(os.Environ(), extraEnv)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("iniciar %s: %w", binary, err)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func mergeEnv(base []string, extra map[string]string) []string {
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, override := extra[k]; override {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		out = append(out, k+"="+extra[k])
	}
	return out
}

// KittyTabSpec es la pestaña de un reenvío en una ventana de kitty.
type KittyTabSpec struct {
	Binary, Socket, Title string
	// Mark es el valor de la variable yoby_forward de la pestaña: la
	// reconoce aunque un programa le cambie el título.
	Mark string
	// MarkVar es la variable de la marca; vacía, yoby_forward. Las variables
	// por puerto son solo de los reenvíos.
	MarkVar string
	// Keys son los puertos del reenvío: cada uno es una variable
	// yoby_forward_<clave>=1.
	Keys      []string
	Args      []string
	Env       map[string]string
	FocusOnly bool
	// FocusPrevious enfoca la pestaña que tuvo el foco antes de la actual.
	FocusPrevious bool
	// Group, si no está vacío, abre un panel en vez de una pestaña: dentro
	// de la pestaña marcada con yoby_tab=Group, o en una nueva titulada
	// GroupTitle. Title es entonces el del panel, y las marcas son de él.
	Group, GroupTitle string
}

// KittyTab enfoca, en la ventana de kitty que escucha en spec.Socket, la
// pestaña con la marca spec.Mark o, si no hay ninguna y no es FocusOnly,
// abre una con su título, su marca, su entorno y su comando (ADR-0043). La
// pestaña lleva además una variable por spec.Keys (yoby_forward_<puerto>=1). Con
// FocusOnly, spec.Mark es un puerto y vale la pestaña que lo reenvía entre
// otros, por esa variable; si no hay ninguna, es un error. Usa el control
// remoto de kitty (`kitty @ --to`), que no abre ventanas. Las búsquedas no
// llevan paréntesis ni espacios, que kitty lee como sintaxis de su buscador.
func KittyTab(ctx context.Context, spec KittyTabSpec) error {
	to := "unix:" + spec.Socket
	mark := regexp.QuoteMeta(spec.Mark)
	if spec.Group != "" && !spec.FocusPrevious {
		return kittyPanel(ctx, spec, to, mark)
	}
	if spec.FocusPrevious {
		if out, err := exec.CommandContext(ctx, spec.Binary, "@", "--to", to, "focus-tab", "--match", "recent:1").CombinedOutput(); err != nil {
			if msg := strings.TrimSpace(string(out)); msg != "" {
				return fmt.Errorf("kitty no volvió a la pestaña anterior: %s", msg)
			}
			return fmt.Errorf("kitty no volvió a la pestaña anterior: %w", err)
		}
		return nil
	}
	if spec.FocusOnly {
		match := varMatch("yoby_forward_"+spec.Mark, "1")
		if spec.MarkVar != "" {
			match = varMatch(spec.MarkVar, spec.Mark)
		}
		if out, err := exec.CommandContext(ctx, spec.Binary, "@", "--to", to, "focus-tab", "--match", match).CombinedOutput(); err != nil {
			if msg := strings.TrimSpace(string(out)); msg != "" {
				return fmt.Errorf("kitty no enfocó la pestaña del %s: %s", spec.Mark, msg)
			}
			return fmt.Errorf("kitty no enfocó la pestaña del %s: %w", spec.Mark, err)
		}
		return nil
	}
	markVar := spec.MarkVar
	if markVar == "" {
		markVar = "yoby_forward"
	}
	if exec.CommandContext(ctx, spec.Binary, "@", "--to", to, "focus-tab", "--match", varMatch(markVar, spec.Mark)).Run() == nil {
		return nil
	}
	launch := []string{"@", "--to", to, "launch", "--type=tab", "--tab-title", spec.Title, "--var", markVar + "=" + spec.Mark}
	for _, key := range spec.Keys {
		launch = append(launch, "--var", "yoby_forward_"+key+"=1")
	}
	for _, k := range slices.Sorted(maps.Keys(spec.Env)) {
		launch = append(launch, "--env", k+"="+spec.Env[k])
	}
	out, err := exec.CommandContext(ctx, spec.Binary, append(launch, spec.Args...)...).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("kitty no abrió la pestaña %q: %s", spec.Title, msg)
		}
		return fmt.Errorf("kitty no abrió la pestaña %q: %w", spec.Title, err)
	}
	return nil
}

// kittyRed son los colores de una pestaña en rojo: con foco y sin él.
var kittyRed = []string{"active_fg=#ffffff", "active_bg=#c62828", "inactive_fg=#ffffff", "inactive_bg=#7f1d1d"}

// KittyTabColor pinta de rojo las pestañas con alguna de las variables vars en
// la ventana de kitty que escucha en socket, o les devuelve su color. Las que
// no llevan ninguna, que son del usuario, no cambian (ADR-0050).
func KittyTabColor(ctx context.Context, binary, socket string, vars []string, red bool) error {
	matches := make([]string, len(vars))
	for i, v := range vars {
		matches[i] = "var:^" + regexp.QuoteMeta(v) + "$"
	}
	args := []string{"@", "--to", "unix:" + socket, "set-tab-color", "--match", strings.Join(matches, " or ")}
	for _, c := range kittyRed {
		if !red {
			name, _, _ := strings.Cut(c, "=")
			c = name + "=NONE"
		}
		args = append(args, c)
	}
	if out, err := exec.CommandContext(ctx, binary, args...).CombinedOutput(); err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("kitty no cambió el color de las pestañas: %s", msg)
		}
		return fmt.Errorf("kitty no cambió el color de las pestañas: %w", err)
	}
	return nil
}

// FindKittySocket devuelve el socket vivo de una ventana de kitty del
// workspace ws en dir (`<ws>-<pid>.sock`): el más reciente que acepta
// conexiones. Borra los que ya no las aceptan, de ventanas cerradas.
func FindKittySocket(dir, ws string) (string, bool) {
	live := KittySockets(dir, ws)
	if len(live) == 0 {
		return "", false
	}
	return live[0], true
}

// KittySockets devuelve los sockets vivos de las ventanas de kitty del
// workspace ws en dir (`<ws>-<pid>.sock`), del más reciente al más viejo.
// Borra los que ya no aceptan conexiones, de ventanas cerradas.
func KittySockets(dir, ws string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(ws) + `-[0-9]+\.sock$`)
	type cand struct {
		path string
		mod  time.Time
	}
	var cands []cand
	for _, e := range entries {
		if !re.MatchString(e.Name()) || e.Type()&fs.ModeSocket == 0 {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		cands = append(cands, cand{filepath.Join(dir, e.Name()), info.ModTime()})
	}
	slices.SortFunc(cands, func(a, b cand) int { return b.mod.Compare(a.mod) })
	// Los vivos; los muertos se borran todos.
	var live []string
	for _, c := range cands {
		conn, err := net.DialTimeout("unix", c.path, time.Second)
		if err == nil {
			_ = conn.Close()
			live = append(live, c.path)
			continue
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			_ = os.Remove(c.path)
		}
	}
	return live
}

// kittyWait es el plazo de cada llamada a una instancia de kitty al cerrar
// ventanas: una que no responde no cuelga el apagado.
var kittyWait = 5 * time.Second

// KittyClassWindows devuelve los ids de las ventanas de la instancia de kitty
// que escucha en socket que están en una ventana del SO de clase class.
func KittyClassWindows(ctx context.Context, binary, socket, class string) ([]int, error) {
	ctx, cancel := context.WithTimeout(ctx, kittyWait)
	defer cancel()
	raw, err := exec.CommandContext(ctx, binary, "@", "--to", "unix:"+socket, "ls").Output()
	if err != nil {
		return nil, fmt.Errorf("kitty @ ls: %w", err)
	}
	var ls []struct {
		WMClass string `json:"wm_class"`
		Tabs    []struct {
			Windows []struct {
				ID int `json:"id"`
			} `json:"windows"`
		} `json:"tabs"`
	}
	if err := json.Unmarshal(raw, &ls); err != nil {
		return nil, fmt.Errorf("kitty @ ls: salida inesperada: %w", err)
	}
	var ids []int
	for _, osw := range ls {
		if osw.WMClass != class {
			continue
		}
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				ids = append(ids, w.ID)
			}
		}
	}
	return ids, nil
}

// KittyCloseClass cierra, sin preguntar, las ventanas de la instancia de
// kitty que escucha en socket que están en una ventana del SO de clase class.
// Una ventana del SO que el usuario abrió desde esa instancia tiene otra
// clase (ADR-0041) y queda abierta.
func KittyCloseClass(ctx context.Context, binary, socket, class string) error {
	ids, err := KittyClassWindows(ctx, binary, socket, class)
	if err != nil || len(ids) == 0 {
		return err
	}
	match := make([]string, len(ids))
	for i, id := range ids {
		match[i] = "id:" + strconv.Itoa(id)
	}
	ctx, cancel := context.WithTimeout(ctx, kittyWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "@", "--to", "unix:"+socket, "close-window", "--match", strings.Join(match, " or "), "--ignore-no-match").CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("kitty no cerró sus ventanas: %s", msg)
		}
		return fmt.Errorf("kitty no cerró sus ventanas: %w", err)
	}
	return nil
}

// LiveSocket dice si en path hay un socket Unix que acepta conexiones.
func LiveSocket(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSocket == 0 {
		return false
	}
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// kittyLS es lo que se lee de `kitty @ ls`: por ventana del SO, sus pestañas
// y, por pestaña, sus ventanas con sus variables.
type kittyLS []struct {
	Tabs []struct {
		IsActive bool `json:"is_active"`
		Windows  []struct {
			UserVars map[string]string `json:"user_vars"`
		} `json:"windows"`
	} `json:"tabs"`
}

// KittyTabState es un tab de una ventana de kitty, de `kitty @ ls`: si es el
// activo y las variables de sus ventanas.
type KittyTabState struct {
	Active bool
	Vars   map[string]string
}

// KittyTabs devuelve los tabs de la ventana de kitty que escucha en socket,
// con las variables de sus ventanas (ADR-0045).
func KittyTabs(ctx context.Context, binary, socket string) ([]KittyTabState, error) {
	out, err := exec.CommandContext(ctx, binary, "@", "--to", "unix:"+socket, "ls").Output()
	if err != nil {
		return nil, fmt.Errorf("kitty @ ls: %w", err)
	}
	var ls kittyLS
	if err := json.Unmarshal(out, &ls); err != nil {
		return nil, fmt.Errorf("kitty @ ls: salida inesperada: %w", err)
	}
	var tabs []KittyTabState
	for _, osw := range ls {
		for _, tab := range osw.Tabs {
			t := KittyTabState{Active: tab.IsActive, Vars: map[string]string{}}
			for _, w := range tab.Windows {
				maps.Copy(t.Vars, w.UserVars)
			}
			tabs = append(tabs, t)
		}
	}
	return tabs, nil
}

// KittyActiveTabVars devuelve las variables de las ventanas de la pestaña
// activa de la ventana de kitty que escucha en socket (`kitty @ ls`). Cada
// ventana de yoby es un proceso de kitty con una sola ventana del SO.
func KittyActiveTabVars(ctx context.Context, binary, socket string) (map[string]string, error) {
	out, err := exec.CommandContext(ctx, binary, "@", "--to", "unix:"+socket, "ls").Output()
	if err != nil {
		return nil, fmt.Errorf("kitty @ ls: %w", err)
	}
	var ls kittyLS
	if err := json.Unmarshal(out, &ls); err != nil {
		return nil, fmt.Errorf("kitty @ ls: salida inesperada: %w", err)
	}
	vars := map[string]string{}
	for _, osw := range ls {
		for _, tab := range osw.Tabs {
			if !tab.IsActive {
				continue
			}
			for _, w := range tab.Windows {
				maps.Copy(vars, w.UserVars)
			}
		}
	}
	return vars, nil
}

// varMatch es la búsqueda de kitty de las ventanas con la variable key igual
// a value. kitty busca las dos como expresiones regulares en cualquier parte
// (yoby_forward_800 encontraría yoby_forward_8000): se anclan las dos.
func varMatch(key, value string) string {
	return "var:^" + regexp.QuoteMeta(key) + "$=^" + regexp.QuoteMeta(value) + "$"
}

// kittyPanel es KittyTab con spec.Group: el reenvío es un panel de la
// pestaña que los agrupa (yoby_tab=Group), y no una pestaña propia. Enfoca el
// panel con la marca, o lo abre en esa pestaña, o en una nueva si no está.
// Cada panel lleva también yoby_tab=Group, así la pestaña se reconoce
// mientras le quede uno.
func kittyPanel(ctx context.Context, spec KittyTabSpec, to, mark string) error {
	kitty := func(args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, spec.Binary, append([]string{"@", "--to", to}, args...)...).CombinedOutput()
	}
	failed := func(what string, out []byte, err error) error {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("kitty no %s: %s", what, msg)
		}
		return fmt.Errorf("kitty no %s: %w", what, err)
	}
	if spec.FocusOnly {
		if out, err := kitty("focus-window", "--match", varMatch("yoby_forward_"+spec.Mark, "1")); err != nil {
			return failed("enfocó el panel del "+spec.Mark, out, err)
		}
		return nil
	}
	markVar := spec.MarkVar
	if markVar == "" {
		markVar = "yoby_forward"
	}
	if _, err := kitty("focus-window", "--match", varMatch(markVar, spec.Mark)); err == nil {
		return nil
	}
	group := varMatch("yoby_tab", spec.Group)
	vars := []string{"--title", spec.Title, "--var", "yoby_tab=" + spec.Group, "--var", markVar + "=" + spec.Mark}
	for _, key := range spec.Keys {
		vars = append(vars, "--var", "yoby_forward_"+key+"=1")
	}
	for _, k := range slices.Sorted(maps.Keys(spec.Env)) {
		vars = append(vars, "--env", k+"="+spec.Env[k])
	}
	launch := []string{"launch", "--type=tab", "--tab-title", spec.GroupTitle}
	if _, err := kitty("focus-tab", "--match", group); err == nil {
		launch = []string{"launch", "--type=window", "--match", group}
	}
	if out, err := kitty(append(append(launch, vars...), spec.Args...)...); err != nil {
		return failed(fmt.Sprintf("abrió el panel %q", spec.Title), out, err)
	}
	return nil
}
