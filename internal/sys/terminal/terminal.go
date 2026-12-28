package terminal

import (
	"context"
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
	Mark      string
	Args      []string
	Env       map[string]string
	FocusOnly bool
}

// KittyTab enfoca, en la ventana de kitty que escucha en spec.Socket, la
// pestaña con la marca spec.Mark o, si no hay ninguna y no es FocusOnly,
// abre una con su título, su marca, su entorno y su comando (ADR-0043). La
// pestaña lleva además una variable por puerto (yoby_forward_<puerto>=1). Con
// FocusOnly, spec.Mark es un puerto y vale la pestaña que lo reenvía entre
// otros, por esa variable; si no hay ninguna, es un error. Usa el control
// remoto de kitty (`kitty @ --to`), que no abre ventanas. Las búsquedas no
// llevan paréntesis ni espacios, que kitty lee como sintaxis de su buscador.
func KittyTab(ctx context.Context, spec KittyTabSpec) error {
	to := "unix:" + spec.Socket
	mark := regexp.QuoteMeta(spec.Mark)
	if spec.FocusOnly {
		match := "var:yoby_forward_" + spec.Mark + "=^1$"
		if out, err := exec.CommandContext(ctx, spec.Binary, "@", "--to", to, "focus-tab", "--match", match).CombinedOutput(); err != nil {
			if msg := strings.TrimSpace(string(out)); msg != "" {
				return fmt.Errorf("kitty no enfocó la pestaña del %s: %s", spec.Mark, msg)
			}
			return fmt.Errorf("kitty no enfocó la pestaña del %s: %w", spec.Mark, err)
		}
		return nil
	}
	if exec.CommandContext(ctx, spec.Binary, "@", "--to", to, "focus-tab", "--match", "var:yoby_forward=^"+mark+"$").Run() == nil {
		return nil
	}
	launch := []string{"@", "--to", to, "launch", "--type=tab", "--tab-title", spec.Title, "--var", "yoby_forward=" + spec.Mark}
	for _, port := range strings.Split(spec.Mark, "-") {
		launch = append(launch, "--var", "yoby_forward_"+port+"=1")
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

// FindKittySocket devuelve el socket vivo de una ventana de kitty del
// workspace ws en dir (`<ws>-<pid>.sock`): el más reciente que acepta
// conexiones. Borra los que ya no las aceptan, de ventanas cerradas.
func FindKittySocket(dir, ws string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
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
	// El vivo más reciente; los muertos se borran todos, también los que
	// quedan después de él.
	found := ""
	for _, c := range cands {
		conn, err := net.DialTimeout("unix", c.path, time.Second)
		if err == nil {
			_ = conn.Close()
			if found == "" {
				found = c.path
			}
			continue
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			_ = os.Remove(c.path)
		}
	}
	return found, found != ""
}
