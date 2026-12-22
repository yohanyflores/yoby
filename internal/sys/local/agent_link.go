package local

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/sshagent"
)

const (
	// agentLinkName es el selector que usa el contenedor: un enlace relativo a
	// una de las publicaciones agent-*.sock de su carpeta (ADR-0035).
	agentLinkName = "agent.sock"
	// localAgentName es el socket del agente de la máquina actual. A
	// diferencia de las demás publicaciones, puede ser de uno temporal o a
	// medio cargar: solo cuenta con agent.ready al lado.
	localAgentName = "agent-local.sock"
	// agentOrderName guarda, una por línea, las publicaciones en el orden en
	// que se publicaron, la más reciente al final. La fecha del socket no
	// sirve: una ventana nueva vuelve a publicar uno que ya existía.
	agentOrderName = "agent.order"
	// agentProbeTimeout acota la comprobación de cada publicación.
	agentProbeTimeout = time.Second
)

// applyAgentLink aplica un AgentLinkStep. Abre la carpeta una sola vez, sin
// seguir un enlace en su lugar, y hace todo lo demás por su descriptor: así
// tampoco cuenta el largo de su ruta para el límite de los sockets.
func applyAgentLink(s plan.AgentLinkStep) error {
	fd, err := syscall.Open(s.Dir, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ENOENT) && s.Prefer == "" {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo abrir la carpeta del agente %s: %w", s.Dir, err)
	}
	defer syscall.Close(fd)
	dir := fmt.Sprintf("/proc/self/fd/%d", fd)
	link := filepath.Join(dir, agentLinkName)

	// Antes de cambiar nada: solo se reemplaza un enlace.
	info, err := os.Lstat(link)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if exists && info.Mode()&fs.ModeSymlink == 0 {
		return fmt.Errorf("%s existe y no es un enlace simbólico; apártalo y vuelve a intentarlo", filepath.Join(s.Dir, agentLinkName))
	}
	current := ""
	if exists {
		if current, err = os.Readlink(link); err != nil {
			return err
		}
	}

	alive, err := pruneAgentSockets(dir)
	if err != nil {
		return err
	}
	alive = slices.DeleteFunc(alive, func(name string) bool { return name == s.Exclude })
	order, err := updateAgentOrder(dir, alive, s.Prefer)
	if err != nil {
		return err
	}
	// En este orden: la preferida, la vigente, la última publicada y, por si
	// alguna no llegó a registrarse, cualquier otra viva.
	choice := ""
	switch {
	case slices.Contains(alive, s.Prefer):
		choice = s.Prefer
	case slices.Contains(alive, current):
		choice = current
	case len(order) > 0:
		choice = order[len(order)-1]
	case len(alive) > 0:
		choice = alive[0]
	}

	switch {
	case choice == "" && !exists, exists && choice == current:
		return nil
	case choice == "":
		return os.Remove(link)
	}
	return replaceEntry(link, func(tmp string) error { return os.Symlink(choice, tmp) })
}

// replaceEntry crea una entrada con un nombre temporal y la renombra sobre path.
func replaceEntry(path string, create func(tmp string) error) error {
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".yoby-tmp")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := create(tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// updateAgentOrder devuelve las publicaciones registradas que siguen en alive,
// con published al final si es una de ellas, y guarda el registro si cambió.
func updateAgentOrder(dir string, alive []string, published string) ([]string, error) {
	path := filepath.Join(dir, agentOrderName)
	data, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	order := slices.DeleteFunc(strings.Fields(string(data)), func(name string) bool {
		return name == published || !slices.Contains(alive, name)
	})
	if slices.Contains(alive, published) {
		order = append(order, published)
	}
	if len(order) == 0 {
		if exists {
			return nil, os.Remove(path)
		}
		return nil, nil
	}
	content := strings.Join(order, "\n") + "\n"
	if content == string(data) {
		return order, nil
	}
	return order, replaceEntry(path, func(tmp string) error { return os.WriteFile(tmp, []byte(content), 0o600) })
}

// pruneAgentSockets borra de dir los sockets agent-*.sock que rechazan
// conexiones y devuelve los que se pueden publicar. Lo que no es un socket no
// se toca ni se elige, y agent-local.sock sin agent.ready se conserva sin
// elegirse.
func pruneAgentSockets(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	ready := slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == sshagent.ReadyFileName && e.Type().IsRegular() })
	var alive []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".sock") || e.Type()&fs.ModeSocket == 0 {
			continue
		}
		path := filepath.Join(dir, name)
		conn, err := net.DialTimeout("unix", path, agentProbeTimeout)
		switch {
		case err == nil:
			_ = conn.Close()
		case errors.Is(err, syscall.ECONNREFUSED):
			// Nadie escucha: es lo que deja un proceso que murió.
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			continue
		case errors.Is(err, syscall.EAGAIN):
			// Alguien escucha, con la cola llena.
		default:
			continue
		}
		if name != localAgentName || ready {
			alive = append(alive, name)
		}
	}
	return alive, nil
}
