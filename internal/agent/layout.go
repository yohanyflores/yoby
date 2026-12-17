package agent

import (
	"path"
	"path/filepath"
	"strconv"
)

// ContainerAgentsDir es donde se monta user/agents/ en los workspaces, y donde
// se instala cada versión: los enlaces absolutos que dejan los instaladores
// siguen siendo válidos (ADR-0015).
const ContainerAgentsDir = "/home/yoby/.local/share/yoby/agents"

// ContainerIdentitiesDir es donde se montan las carpetas de los perfiles de
// identidad; la del workspace es ContainerIdentitiesDir/<perfil>.
const ContainerIdentitiesDir = "/persistent/identities"

// IdentityEnv es la variable con la que compose le pasa al contenedor el
// perfil de identidad del workspace; el envoltorio arma con ella la carpeta de
// la sesión.
const IdentityEnv = "YOBY_IDENTITY"

// VersionFile es el archivo, dentro de cada versión instalada, con la versión
// detectada. `yoby agent list` lo lee sin ejecutar Docker.
const VersionFile = ".yoby-version"

// versionOutputFile guarda la salida de `--version` hasta que commands la
// interpreta; el plan de activación lo borra.
const versionOutputFile = ".yoby-version-output"

// NodeID es el nombre del runtime de Node en las rutas y en los resultados.
const NodeID = "node"

// Carpetas de user/agents/ que no son de un agente: comparten el espacio de
// nombres con las carpetas de los agentes, así que sus nombres están reservados.
const (
	binDirName      = "bin"
	runtimesDirName = "runtimes"
)

// LegacySSHAgentDir es la carpeta vieja del agente SSH dentro de la del perfil
// de identidad (user/identities/<perfil>/agent/), donde también guarda cada
// agente de código su sesión. Desde el ADR-0022, el agente SSH vive en
// user/ssh-agents/<perfil>/, pero la carpeta vieja sigue en las máquinas que ya
// existían, y yoby no la borra: un agente con ese nombre la usaría.
const LegacySSHAgentDir = "agent"

// Layout son las rutas de user/agents/ en el host (Dir) y en el contenedor.
//
//	<Dir>/<agente>/releases/<n>/   una versión instalada
//	<Dir>/<agente>/current         enlace relativo a la versión activa
//	<Dir>/bin/<agente>             el envoltorio
//	<Dir>/runtimes/node/<n>/       una instalación de Node (MISE_DATA_DIR)
//	<Dir>/runtimes/node/current    enlace relativo a <n>/installs/node/<versión>
type Layout struct {
	Dir string
}

// NewLayout devuelve las rutas de los agentes bajo la raíz de yoby del target.
func NewLayout(root string) Layout {
	return Layout{Dir: filepath.Join(root, "user", "agents")}
}

// AgentDir devuelve la carpeta de un agente.
func (l Layout) AgentDir(id string) string { return filepath.Join(l.Dir, id) }

// ReleasesDir devuelve la carpeta de las versiones de un agente.
func (l Layout) ReleasesDir(id string) string { return filepath.Join(l.Dir, id, "releases") }

// ReleaseDir devuelve la carpeta de una versión.
func (l Layout) ReleaseDir(id string, n int) string {
	return filepath.Join(l.ReleasesDir(id), strconv.Itoa(n))
}

// Current devuelve el enlace a la versión activa.
func (l Layout) Current(id string) string { return filepath.Join(l.Dir, id, "current") }

// BinDir devuelve la carpeta de los envoltorios.
func (l Layout) BinDir() string { return filepath.Join(l.Dir, binDirName) }

// Wrapper devuelve el envoltorio de un agente.
func (l Layout) Wrapper(id string) string { return filepath.Join(l.BinDir(), id) }

// NodeDir devuelve la carpeta de las instalaciones de Node.
func (l Layout) NodeDir() string { return filepath.Join(l.Dir, runtimesDirName, NodeID) }

// NodeRelease devuelve la carpeta de una instalación de Node.
func (l Layout) NodeRelease(n int) string { return filepath.Join(l.NodeDir(), strconv.Itoa(n)) }

// NodeCurrent devuelve el enlace al Node activo.
func (l Layout) NodeCurrent() string { return filepath.Join(l.NodeDir(), "current") }

// containerRelease devuelve la ruta de una versión dentro del contenedor.
func containerRelease(id string, n int) string {
	return path.Join(ContainerAgentsDir, id, "releases", strconv.Itoa(n))
}

func containerCurrent(id string) string { return path.Join(ContainerAgentsDir, id, "current") }

func containerNodeRelease(n int) string {
	return path.Join(ContainerAgentsDir, runtimesDirName, NodeID, strconv.Itoa(n))
}

func containerNodeCurrent() string {
	return path.Join(ContainerAgentsDir, runtimesDirName, NodeID, "current")
}
