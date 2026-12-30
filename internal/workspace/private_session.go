package workspace

import (
	"fmt"
	"path"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Sesión privada de zellij (ADR-0017, ADR-0046): una sesión con su propio
// ZELLIJ_SOCKET_DIR corto, cuya referencia se guarda en el sistema de archivos
// del contenedor (sobrevive a docker stop/start y se descarta al recrear). La
// usan las lanes y los worktrees.

// PrivateSession nombra una sesión privada: su nombre, el archivo con la
// referencia a su ZELLIJ_SOCKET_DIR y la carpeta donde se abre.
type PrivateSession struct {
	Name      string
	StateFile string
	WorkDir   string
}

const (
	// WorktreeSessionStateDir guarda las referencias de las sesiones de los
	// worktrees, como LaneSessionStateDir las de las lanes.
	WorktreeSessionStateDir = "/home/yoby/.local/state/yoby/worktrees"
	// WorktreeSessionPrefix antecede al nombre de la sesión de un worktree,
	// distinta de la del workspace (`<ws>`) y de las lanes (`lane--`).
	WorktreeSessionPrefix = "worktree--"
)

// WorktreeSessionName es el nombre de la sesión de zellij del worktree.
func WorktreeSessionName(name catalog.ID) string {
	return WorktreeSessionPrefix + name.String()
}

// WorktreeSession es la sesión privada del worktree, abierta en el worktree
// del repositorio principal.
func WorktreeSession(project catalog.Project, name catalog.ID) PrivateSession {
	return PrivateSession{
		Name:      WorktreeSessionName(name),
		StateFile: path.Join(WorktreeSessionStateDir, name.String()+".sockdir"),
		WorkDir:   ContainerWorktreeWorkDir(project, name),
	}
}

// stateDir es la carpeta de la referencia.
func (s PrivateSession) stateDir() string { return path.Dir(s.StateFile) }

// PlanAttach conecta la terminal únicamente a la sesión viva, dentro de su
// socketDir verificado (`zellij attach --index 0`). ownZellijConfig agrega la
// configuración de zellij del perfil (ADR-0025).
func (s PrivateSession) PlanAttach(container, socketDir string, ownZellijConfig bool) plan.Plan {
	var p plan.Plan
	p.Add(plan.AttachStep{
		Container:   container,
		User:        ContainerRemoteUser,
		WorkDir:     s.WorkDir,
		SessionName: s.Name,
		Env:         zellijEnv(ownZellijConfig, map[string]string{"ZELLIJ_SOCKET_DIR": socketDir}),
		LiveOnly:    true,
	})
	return p
}

// PlanPrepare reserva el ZELLIJ_SOCKET_DIR privado, guarda su referencia en
// el contenedor y crea la sesión en segundo plano en WorkDir, con el layout
// normal de zellij.
func (s PrivateSession) PlanPrepare(container, socketDir string, ownZellijConfig bool) plan.Plan {
	dir := s.stateDir()
	var p plan.Plan
	p.Add(
		plan.ExecStep{
			Container: container,
			User:      ContainerRemoteUser,
			Args: []string{
				"sh", "-c",
				fmt.Sprintf(`set -e; umask 077; mkdir -p /tmp/yl "$1" %s; chmod 0700 /tmp/yl "$1" %s; tmp="$2.tmp.$$"; printf '%%s\n' "$1" > "$tmp"; mv -f "$tmp" "$2"`, dir, dir),
				"sh", socketDir, s.StateFile,
			},
		},
		plan.ExecStep{
			Container: container,
			User:      ContainerRemoteUser,
			WorkDir:   s.WorkDir,
			Env:       zellijEnv(ownZellijConfig, map[string]string{"ZELLIJ_SOCKET_DIR": socketDir}),
			Args:      []string{"zellij", "attach", "--create-background", s.Name},
		},
	)
	return p
}

// PlanKill solicita el cierre de la sesión viva.
func (s PrivateSession) PlanKill(container, socketDir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.ExecStep{
		Container: container,
		User:      ContainerRemoteUser,
		Env:       map[string]string{"ZELLIJ_SOCKET_DIR": socketDir},
		Args:      []string{"zellij", "kill-session", s.Name},
	})
	return p
}

// PlanDelete elimina el registro resucitable de una sesión ya terminada, sin
// usar --force.
func (s PrivateSession) PlanDelete(container, socketDir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.ExecStep{
		Container: container,
		User:      ContainerRemoteUser,
		Env:       map[string]string{"ZELLIJ_SOCKET_DIR": socketDir},
		Args:      []string{"zellij", "delete-session", s.Name},
	})
	return p
}

// PlanClearRef elimina el archivo de referencia y, solo si pertenece a
// LaneSocketBaseDir (`/tmp/yl/<id>`) y no es un enlace, el directorio de
// sockets privado de la instancia previa.
func (s PrivateSession) PlanClearRef(container, socketDir string) plan.Plan {
	safeSocketDir := ""
	if IsValidLaneSocketDir(socketDir) {
		safeSocketDir = socketDir
	}
	var p plan.Plan
	p.Add(plan.ExecStep{
		Container: container,
		User:      ContainerRemoteUser,
		Args: []string{
			"sh", "-c",
			`set -e; rm -f -- "$1"; case "$2" in /tmp/yl/*) base=${2#/tmp/yl/}; case "$base" in ""|*/*|.|..) ;; *) if [ ! -L /tmp/yl ] && [ ! -L "$2" ]; then rm -rf -- "$2"; fi ;; esac ;; esac`,
			"sh", s.StateFile, safeSocketDir,
		},
	})
	return p
}

// ReadStateScript lee la referencia (el primer argumento): comprueba cada
// carpeta desde /home hasta la de la referencia, para distinguir una
// ausencia real (salida vacía) de una falta de permisos, un enlace, un tipo
// inválido o una referencia vacía (código 2).
func (s PrivateSession) ReadStateScript() string {
	var dirs []string
	for d := s.stateDir(); d != "/" && d != "."; d = path.Dir(d) {
		dirs = append([]string{d}, dirs...)
	}
	return `for d in ` + strings.Join(dirs, " ") + `; do
  if [ ! -e "$d" ] && [ ! -L "$d" ]; then
    exit 0
  fi
  if [ -L "$d" ] || [ ! -d "$d" ] || [ ! -r "$d" ] || [ ! -x "$d" ]; then
    printf 'no se puede inspeccionar el directorio de sesiones %s\n' "$d" >&2
    exit 2
  fi
done
if [ -e "$1" ] || [ -L "$1" ]; then
  if [ -L "$1" ] || [ ! -f "$1" ]; then
    printf 'referencia de sesión inválida %s\n' "$1" >&2
    exit 2
  fi
  content=$(cat -- "$1") || exit 2
  trimmed=$(printf '%s' "$content" | tr -d '[:space:]')
  if [ -z "$trimmed" ]; then
    printf 'referencia de sesión vacía %s\n' "$1" >&2
    exit 2
  fi
  printf '%s\n' "$content"
fi`
}
