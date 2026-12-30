package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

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

// KittyClassWindows re-exporta las ventanas de una instancia de kitty que
// están en una ventana del SO de una clase (ADR-0045).
func KittyClassWindows(ctx context.Context, binary, socket, class string) ([]int, error) {
	return systerm.KittyClassWindows(ctx, binary, socket, class)
}

// KittySockets re-exporta los sockets vivos de las ventanas de kitty del
// workspace (ADR-0045).
func KittySockets(dir, ws string) []string { return systerm.KittySockets(dir, ws) }

// runWindowsCloseStep cierra las ventanas de un workspace (ADR-0045):
// termina con SIGTERM los procesos de s.PIDs que lanzó yoby para el
// workspace, y después cierra las de cada instancia de kitty por su socket,
// la del propio comando al final. Nunca termina un ancestro del comando (la
// terminal desde la que corre). Uno que ya no existe no es un error; sigue con
// el resto ante uno que falla.
func runWindowsCloseStep(ctx context.Context, s plan.WindowsCloseStep) error {
	var errs []error
	ancestors := ancestorPIDs("/proc", os.Getpid())
	for _, pid := range s.PIDs {
		switch {
		case pid <= 1 || ancestors[pid]:
			continue
		case !launchedFor("/proc", pid, s.Workspace):
			// Ya no existe, o es otro proceso: no lo lanzó yoby para el
			// workspace (un PID reutilizado, una terminal de una sola
			// instancia).
			if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err == nil {
				errs = append(errs, fmt.Errorf("la ventana del proceso %d no la abrió yoby para %s: quedó abierta", pid, s.Workspace))
			}
			continue
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
			errs = append(errs, fmt.Errorf("no se pudo cerrar la ventana del proceso %d: %w", pid, err))
		}
	}
	// La instancia de kitty del propio comando, si la hay, al final: al
	// cerrarse, termina el comando.
	sockets := slices.Clone(s.Sockets)
	slices.SortStableFunc(sockets, func(a, b string) int {
		return boolCmp(ancestors[socketPID(a)], ancestors[socketPID(b)])
	})
	for _, socket := range sockets {
		if err := systerm.KittyCloseClass(ctx, s.Binary, socket, s.Class); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// socketPID es el PID de kitty en el nombre de su socket (`<ws>-<pid>.sock`);
// 0 si no lo tiene.
func socketPID(socket string) int {
	name := strings.TrimSuffix(filepath.Base(socket), ".sock")
	pid, err := strconv.Atoi(name[strings.LastIndex(name, "-")+1:])
	if err != nil {
		return 0
	}
	return pid
}

// ancestorPIDs son los ancestros de pid, leídos de proc (`<proc>/<pid>/stat`).
func ancestorPIDs(proc string, pid int) map[int]bool {
	out := map[int]bool{}
	for range 64 {
		data, err := os.ReadFile(filepath.Join(proc, strconv.Itoa(pid), "stat"))
		if err != nil {
			break
		}
		// El nombre del proceso va entre paréntesis y puede tener espacios:
		// el PPID es el segundo campo después del último «)».
		fields := strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
		if len(fields) < 2 {
			break
		}
		ppid, err := strconv.Atoi(fields[1])
		if err != nil || ppid <= 1 || out[ppid] {
			break
		}
		out[ppid] = true
		pid = ppid
	}
	return out
}

// launchedFor dice si el proceso pid lo lanzó yoby para el workspace ws: su
// entorno (`<proc>/<pid>/environ`) tiene YOBY_WORKSPACE=ws.
func launchedFor(proc string, pid int, ws string) bool {
	if ws == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(proc, strconv.Itoa(pid), "environ"))
	if err != nil {
		return false
	}
	want := []byte("YOBY_WORKSPACE=" + ws)
	return slices.ContainsFunc(bytes.Split(data, []byte{0}), func(b []byte) bool { return bytes.Equal(b, want) })
}

// FindKittySocket re-exporta la búsqueda del socket vivo de una ventana de
// kitty del workspace (ADR-0043).
func FindKittySocket(dir, ws string) (string, bool) { return systerm.FindKittySocket(dir, ws) }

// KittyActiveTabVars re-exporta las variables de la pestaña activa de una
// ventana de kitty (ADR-0046).
func KittyActiveTabVars(ctx context.Context, binary, socket string) (map[string]string, error) {
	return systerm.KittyActiveTabVars(ctx, binary, socket)
}

// KittyTabState re-exporta un tab de una ventana de kitty.
type KittyTabState = systerm.KittyTabState

// KittyTabs re-exporta los tabs de una ventana de kitty con sus variables
// (ADR-0045).
func KittyTabs(ctx context.Context, binary, socket string) ([]KittyTabState, error) {
	return systerm.KittyTabs(ctx, binary, socket)
}

// LiveSocket dice si en path hay un socket Unix que acepta conexiones.
func LiveSocket(path string) bool { return systerm.LiveSocket(path) }
