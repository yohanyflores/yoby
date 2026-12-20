package workspace

import (
	"path"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

const (
	// LaneSessionStateDir guarda, dentro del sistema de archivos del contenedor
	// (no en bind mounts), la referencia al ZELLIJ_SOCKET_DIR de cada lane.
	// Así sobrevive a docker stop/start y se descarta al recrear (ADR-0017).
	LaneSessionStateDir = "/home/yoby/.local/state/yoby/lanes"

	// LaneSocketBaseDir es la base corta y privada de los directorios de
	// sockets por instancia de lane dentro del contenedor (<= 108 bytes).
	LaneSocketBaseDir = "/tmp/yl"
)

// ZellijSessionState describe el estado observado de la sesión de una lane en
// su ZELLIJ_SOCKET_DIR.
type ZellijSessionState string

const (
	SessionAbsent ZellijSessionState = "absent"
	SessionAlive  ZellijSessionState = "alive"
	SessionExited ZellijSessionState = "exited"
)

// LaneSessionStateFile devuelve la ruta dentro del contenedor donde se guarda
// el ZELLIJ_SOCKET_DIR activo o previo de lane.
func LaneSessionStateFile(lane catalog.ID) string {
	return path.Join(LaneSessionStateDir, lane.String()+".sockdir")
}

// LaneSocketDir devuelve el directorio de sockets corto y privado para una
// instancia de sesión de lane.
func LaneSocketDir(instanceID string) string {
	return path.Join(LaneSocketBaseDir, instanceID)
}

// IsValidLaneSocketDir valida que dir sea un subdirectorio plano y directo bajo
// LaneSocketBaseDir (`/tmp/yl/<id>`), sin traversal ni rutas ajenas.
func IsValidLaneSocketDir(dir string) bool {
	if dir == "" || dir != path.Clean(dir) {
		return false
	}
	prefix := LaneSocketBaseDir + "/"
	if !strings.HasPrefix(dir, prefix) {
		return false
	}
	id := strings.TrimPrefix(dir, prefix)
	if id == "" || len(id) > 64 || id == "." || id == ".." || strings.Contains(id, "/") {
		return false
	}
	for _, r := range id {
		isLower := r >= 'a' && r <= 'z'
		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if !isLower && !isUpper && !isDigit && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// ParseZellijSessions interpreta la salida de `zellij list-sessions --no-formatting`
// dentro de un ZELLIJ_SOCKET_DIR privado y devuelve el estado de sessionName y
// cuántas sesiones vivas existen en ese directorio.
func ParseZellijSessions(output, sessionName string) (state ZellijSessionState, liveCount int) {
	state = SessionAbsent
	for _, raw := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "no active zellij sessions") || strings.HasPrefix(lower, "no sessions") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		exited := strings.Contains(line, "(EXITED")
		if !exited {
			liveCount++
		}
		if name == sessionName {
			if !exited {
				state = SessionAlive
			} else if state != SessionAlive {
				state = SessionExited
			}
		}
	}
	return state, liveCount
}

// PlanLaneAttach arma el plan de conexión interactiva únicamente a la sesión
// viva de lane dentro de su socketDir verificado (`zellij attach --index 0`).
// ownZellijConfig agrega la configuración de zellij del perfil (ADR-0025).
func PlanLaneAttach(container string, project catalog.Project, lane catalog.ID, socketDir string, ownZellijConfig bool) plan.Plan {
	var p plan.Plan
	p.Add(plan.AttachStep{
		Container:   container,
		User:        ContainerRemoteUser,
		WorkDir:     ContainerLaneWorkDir(project, lane),
		SessionName: LaneSessionName(lane),
		Env:         zellijEnv(ownZellijConfig, map[string]string{"ZELLIJ_SOCKET_DIR": socketDir}),
		LiveOnly:    true,
	})
	return p
}

// PlanLanePrepareSession reserva el ZELLIJ_SOCKET_DIR privado, guarda su
// referencia en el contenedor y crea la sesión en segundo plano en el repo
// principal de la lane con el layout normal de zellij (ADR-0017).
// ownZellijConfig agrega la configuración de zellij del perfil (ADR-0025).
func PlanLanePrepareSession(container string, project catalog.Project, lane catalog.ID, socketDir string, ownZellijConfig bool) plan.Plan {
	stateFile := LaneSessionStateFile(lane)
	var p plan.Plan
	p.Add(
		plan.ExecStep{
			Container: container,
			User:      ContainerRemoteUser,
			Args: []string{
				"sh", "-c",
				`set -e; umask 077; mkdir -p /tmp/yl "$1" /home/yoby/.local/state/yoby/lanes; chmod 0700 /tmp/yl "$1" /home/yoby/.local/state/yoby/lanes; tmp="$2.tmp.$$"; printf '%s\n' "$1" > "$tmp"; mv -f "$tmp" "$2"`,
				"sh", socketDir, stateFile,
			},
		},
		plan.ExecStep{
			Container: container,
			User:      ContainerRemoteUser,
			WorkDir:   ContainerLaneWorkDir(project, lane),
			Env:       zellijEnv(ownZellijConfig, map[string]string{"ZELLIJ_SOCKET_DIR": socketDir}),
			Args:      []string{"zellij", "attach", "--create-background", LaneSessionName(lane)},
		},
	)
	return p
}

// PlanLaneKillSession solicita el cierre de la sesión viva de la lane.
func PlanLaneKillSession(container string, lane catalog.ID, socketDir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.ExecStep{
		Container: container,
		User:      ContainerRemoteUser,
		Env:       map[string]string{"ZELLIJ_SOCKET_DIR": socketDir},
		Args:      []string{"zellij", "kill-session", LaneSessionName(lane)},
	})
	return p
}

// PlanLaneDeleteSession elimina el registro resucitable de una sesión ya
// terminada, sin usar --force.
func PlanLaneDeleteSession(container string, lane catalog.ID, socketDir string) plan.Plan {
	var p plan.Plan
	p.Add(plan.ExecStep{
		Container: container,
		User:      ContainerRemoteUser,
		Env:       map[string]string{"ZELLIJ_SOCKET_DIR": socketDir},
		Args:      []string{"zellij", "delete-session", LaneSessionName(lane)},
	})
	return p
}

// PlanLaneClearSessionRef elimina el archivo de referencia y, solo si pertenece
// a LaneSocketBaseDir (`/tmp/yl/<id>`) y no es un enlace, el directorio de
// sockets privado de la instancia previa dentro del contenedor.
func PlanLaneClearSessionRef(container string, lane catalog.ID, socketDir string) plan.Plan {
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
			"sh", LaneSessionStateFile(lane), safeSocketDir,
		},
	})
	return p
}
