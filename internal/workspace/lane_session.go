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

// laneSession es la sesión privada de la lane; workDir puede faltar en los
// planes que no la abren.
func laneSession(lane catalog.ID, workDir string) PrivateSession {
	return PrivateSession{Name: LaneSessionName(lane), StateFile: LaneSessionStateFile(lane), WorkDir: workDir}
}

// LaneSession es la sesión privada de zellij de la lane (ADR-0017).
func LaneSession(project catalog.Project, lane catalog.ID) PrivateSession {
	return laneSession(lane, ContainerLaneWorkDir(project, lane))
}

// PlanLaneAttach arma el plan de conexión interactiva únicamente a la sesión
// viva de lane dentro de su socketDir verificado (`zellij attach --index 0`).
// ownZellijConfig agrega la configuración de zellij del perfil (ADR-0025).
func PlanLaneAttach(container string, project catalog.Project, lane catalog.ID, socketDir string, ownZellijConfig bool) plan.Plan {
	return LaneSession(project, lane).PlanAttach(container, socketDir, ownZellijConfig)
}

// PlanLanePrepareSession reserva el ZELLIJ_SOCKET_DIR privado, guarda su
// referencia en el contenedor y crea la sesión en segundo plano en el repo
// principal de la lane con el layout normal de zellij (ADR-0017).
// ownZellijConfig agrega la configuración de zellij del perfil (ADR-0025).
func PlanLanePrepareSession(container string, project catalog.Project, lane catalog.ID, socketDir string, ownZellijConfig bool) plan.Plan {
	return LaneSession(project, lane).PlanPrepare(container, socketDir, ownZellijConfig)
}

// PlanLaneKillSession solicita el cierre de la sesión viva de la lane.
func PlanLaneKillSession(container string, lane catalog.ID, socketDir string) plan.Plan {
	return laneSession(lane, "").PlanKill(container, socketDir)
}

// PlanLaneDeleteSession elimina el registro resucitable de una sesión ya
// terminada, sin usar --force.
func PlanLaneDeleteSession(container string, lane catalog.ID, socketDir string) plan.Plan {
	return laneSession(lane, "").PlanDelete(container, socketDir)
}

// PlanLaneClearSessionRef elimina el archivo de referencia y, solo si pertenece
// a LaneSocketBaseDir (`/tmp/yl/<id>`) y no es un enlace, el directorio de
// sockets privado de la instancia previa dentro del contenedor.
func PlanLaneClearSessionRef(container string, lane catalog.ID, socketDir string) plan.Plan {
	return laneSession(lane, "").PlanClearRef(container, socketDir)
}
