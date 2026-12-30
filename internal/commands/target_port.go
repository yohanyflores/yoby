package commands

import (
	"context"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/target"
	"io"
	"io/fs"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// targetPort agrupa todo lo que la capa de comandos hace en el target (ADR-0023,
// design.md decisión 1): aplicar planes, las observaciones de las slices, las
// consultas a Docker, los candados y la identidad del usuario del target. La
// versión local (target_local.go) envuelve las funciones de hoy en el mismo
// proceso. Lo del host (catálogo, local.toml, llaves, terminal, el ejecutable
// propio) no pasa por aquí.
//
// La interfaz usa los tipos de dominio: una versión que cruza una conexión
// convierte cada petición a lo mínimo que la operación necesita.
type targetPort interface {
	// Info describe al usuario del target: sistema, arquitectura, UID, GID y home.
	Info() targetInfo
	// TempDir es la carpeta temporal del target (config SSH del clonado).
	TempDir() string
	// Apply aplica un plan en el target.
	Apply(ctx context.Context, p plan.Plan) error
	// ApplyRetained aplica un plan en el target sin cerrarlo: queda abierto
	// hasta que se confirma o se revierte (design.md decisión 12). workspace
	// nombra el workspace en el registro de una reversión que falla sin canal.
	ApplyRetained(ctx context.Context, p plan.Plan, workspace string) (retainedPlan, error)

	DockerCheck(ctx context.Context) error
	DockerCheckCompose(ctx context.Context) error
	// GitCheck comprueba que git esté instalado en el target y responda;
	// falla con local.ErrGitUnavailable si no.
	GitCheck(ctx context.Context) error
	DockerInspectImageID(ctx context.Context, imageRef string) (string, error)
	DockerImageDetails(ctx context.Context, imageRef string) (local.ImageInfo, error)
	DockerReadImageFile(ctx context.Context, imageRef, file string) ([]byte, error)
	DockerFindContainers(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error)
	DockerExec(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error)

	// ObserveServices lee los contenedores y volúmenes de los servicios del
	// proyecto de compose de un workspace, y la identidad de la raíz
	// (ADR-0049).
	ObserveServices(ctx context.Context, rootDir, project string) (servicesObservation, error)
	// ComposeConfig convierte un fragmento de compose en su forma canónica, y
	// ComposeCheck valida un archivo completo. Si compose lo rechaza, el error
	// es un *local.CommandError.
	ComposeConfig(ctx context.Context, fragment []byte) ([]byte, error)
	ComposeCheck(ctx context.Context, project string, file []byte) error
	// ContainerLogs devuelve las últimas tail líneas de la salida de un
	// contenedor, y FollowLogs las escribe en w y la sigue hasta que termina,
	// se cancela ctx o w falla. En remoto, por un `ssh` propio.
	ContainerLogs(ctx context.Context, container string, tail int) (string, error)
	FollowLogs(ctx context.Context, container string, tail int, w io.Writer) error
	// ReadMetaFile lee un archivo de .yoby/ del workspace de los de metaFiles;
	// nil si falta.
	ReadMetaFile(workspaceDir, name string) ([]byte, error)

	// LockWorkspace toma, sin esperar, la exclusión del workspace (su proyecto
	// de Compose): falla con workspace.busy si otro proceso la tiene.
	LockWorkspace(project string) (release func(), err error)
	// LockShared toma, esperando, un candado compartido del target (el perfil
	// sincronizado, los agentes instalados).
	LockShared(ctx context.Context, rootDir, name string) (release func(), err error)

	// Stat sigue enlaces, como os.Stat; el error es el del sistema.
	Stat(path string) (pathStat, error)
	CheckWorkspacePaths(rootDir string, wsID catalog.ID) error
	ObserveTarget(rootDir, workspaceDir string) (workspace.TargetObservation, error)
	// ObserveForOpen observa la raíz, la carpeta del workspace y cuáles de
	// repos existen en repositories/.
	ObserveForOpen(rootDir, workspaceDir string, repos []string) (workspace.OpenObservation, error)
	// ObserveProfile lee user/profile/ de la raíz.
	ObserveProfile(rootDir string) (workspace.Tree, error)
	ObserveImportedDir(rootDir string, wsID catalog.ID) (workspace.ImportedDirState, error)
	ObserveReposFormat(rootDir string, wsID catalog.ID) (workspace.WorkspaceReposFormat, error)
	CheckoutReadFile(rootDir string, wsID catalog.ID, repo, rel string) ([]byte, error)
	CheckoutCheckDir(rootDir string, wsID catalog.ID, repo, rel string) error

	// ExperienceDir devuelve la carpeta real de .yoby/ del workspace, o "" si
	// falta; falla si no es una carpeta dentro del workspace.
	ExperienceDir(workspaceDir string) (string, error)
	// ReadExperienceRecord lee .yoby/experience.json; nil si falta. Un .yoby/
	// inválido falla con errExperienceManagementDir.
	ReadExperienceRecord(workspaceDir string) ([]byte, error)
	// MountMatches dice si la fuente de un montaje es la carpeta want,
	// comparando rutas reales (o, si las dos faltan, la ruta literal).
	MountMatches(source, want string) (bool, error)
	// DirIdentity devuelve el `dev:ino` de la carpeta dir, si es una carpeta.
	DirIdentity(dir string) (devIno string, known bool, err error)

	ObserveAgent(l agent.Layout, id string) (agent.Installation, error)
	ObserveNode(l agent.Layout) (agent.Installation, error)
	ReadVersionOutput(l agent.Layout, id string, n int) (string, error)
	ReadNodeVersion(l agent.Layout, n int) (string, error)

	// ObserveAgentAccounts lee la sesión en uso y las cuentas guardadas de un
	// agente en un perfil (ADR-0036): estados, nombres y huellas, nunca el
	// contenido de una credencial.
	ObserveAgentAccounts(rootDir string, identity catalog.ID, agentID string) (agent.Accounts, error)

	// ResolveCloneOrigins resuelve en el target los orígenes de los repos que
	// se van a clonar (design.md decisión 13).
	ResolveCloneOrigins(repos []cloneRepo, rootDir string) (map[string]string, error)

	// ReadRootFormat lee la declaración de formato de la raíz
	// (target.RootFormatFile), o nil si no existe (design.md decisión 9).
	ReadRootFormat(rootDir string) ([]byte, error)

	// PrepareForward crea /tmp/yoby-<uid>/fwd/<id>/ (0700) con el config SSH
	// y las variables de Git del clonado con el agente reenviado (design.md
	// decisión 6).
	PrepareForward() (forwardDir, error)
	// WaitForwardSocket espera, con plazo, a que exista el socket reenviado.
	WaitForwardSocket(ctx context.Context, socket string) error
	// RemoveForward borra una carpeta de PrepareForward.
	RemoveForward(dir string) error

	// PublishAgent espera, con plazo, el socket name que otro proceso crea en
	// la carpeta de publicación dir y lo deja como el agente vigente
	// (ADR-0035). retire lo retira y borra el socket; en remoto, también corre
	// si la conexión termina.
	PublishAgent(ctx context.Context, dir, name string) (retire func(), err error)
	// ObserveKnownHosts busca cada servidor en el known_hosts del usuario del
	// target.
	ObserveKnownHosts(ctx context.Context, patterns []string) ([]local.KnownHostMatch, error)

	// SendFiles escribe en inbox/ del workspace los archivos de req, con los
	// bytes de sources (uno por archivo), sin reemplazar ni seguir enlaces
	// (ADR-0028). En remoto, por un `ssh` propio.
	SendFiles(ctx context.Context, req sendRequest, sources []io.Reader) (sendResult, error)
	// ReceiveFile lee un archivo regular del contenedor como su usuario: pasa
	// el tamaño a begin y escribe los bytes en el escritor que devuelve.
	ReceiveFile(ctx context.Context, req receiveRequest, begin func(size int64) (io.Writer, error)) error

	// ListInbox lista los archivos regulares de primer nivel de inbox/ del
	// workspace, sin seguir enlaces (ADR-0029); sin inbox/, una lista vacía.
	ListInbox(rootDir string, wsID catalog.ID) ([]inboxEntry, error)
	// ReadInbox lee como mucho limit bytes del comienzo de un archivo de
	// inbox/, sin seguir enlaces y solo si sigue siendo entry (nombre,
	// `dev:ino`, tamaño y fecha); si no, inbox.changed (ADR-0048).
	ReadInbox(ctx context.Context, rootDir string, wsID catalog.ID, entry inboxEntry, limit int) ([]byte, error)
	// RemoveInbox borra de inbox/ cada entrada que sigue siendo la elegida
	// (mismo nombre y `dev:ino`), con un resultado por entrada. Solo falla
	// entera si no se puede abrir inbox/ o, en remoto, si se corta el
	// transporte (ADR-0029, «Resultado del borrado»).
	RemoveInbox(rootDir string, wsID catalog.ID, entries []inboxEntry) ([]removeOutcome, error)

	// ReviewWork revisa qué se perdería al borrar el workspace, con Git en el
	// contenedor desechable de image y los repositorios en solo lectura
	// (ADR-0033). Lo que no se puede revisar vuelve como tal; que falle Docker
	// o el contenedor de Git es un error.
	ReviewWork(ctx context.Context, rootDir string, wsID catalog.ID, image string) (workspace.WorkReview, error)

	// ListWorktreeDirs lista worktrees/ del workspace por el recorrido
	// anclado: cada entrada y, si es una carpeta, sus entradas (ADR-0046).
	ListWorktreeDirs(rootDir string, wsID catalog.ID) ([]worktreeDir, error)

	// OpenGitRelay abre el relevo de Git del workspace en el target: el
	// contenedor desechable de su imagen, con repositories/, lanes/ y
	// worktrees/ montadas si existen (ADR-0021, ADR-0046). En remoto, por un
	// `ssh` propio.
	OpenGitRelay(ctx context.Context, req gitRelayRequest) (*local.GitRelaySession, error)

	// Close termina la conexión con el target (nada en la máquina actual).
	Close() error
}

// inboxEntry es un archivo regular de primer nivel de inbox/: su nombre
// real, su tamaño, su fecha de modificación y su identidad.
type inboxEntry struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	Dev     uint64    `json:"dev"`
	Ino     uint64    `json:"ino"`
}

// Resultados del borrado de una entrada de inbox/.
const (
	removeRemoved = "removed"
	// removeSkipped: ya no es la elegida o ya no está.
	removeSkipped = "skipped"
	removeFailed  = "failed"
)

// removeOutcome es el resultado del borrado de una entrada de inbox/.
type removeOutcome struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	// Reason es el motivo de un fallo.
	Reason string `json:"reason,omitempty"`
}

// forwardDir es una carpeta de reenvío del target y lo que contiene.
type forwardDir struct {
	Dir        string            `json:"dir"`
	Socket     string            `json:"socket"`
	ConfigPath string            `json:"config_path"`
	GitEnv     map[string]string `json:"git_env"`
}

// retainedPlan es un plan del target aplicado y todavía abierto. Se cierra
// una sola vez: confirmar o revertir otra vez da local.ErrRetainedClosed.
type retainedPlan interface {
	// Confirm conserva lo aplicado.
	Confirm() error
	// Revert deshace lo aplicado; si algo no se puede deshacer, devuelve
	// *local.RollbackError con cause y todos los fallos.
	Revert(cause error) error
}

// checkRootFormat lee la declaración de formato de la raíz antes de que el
// comando la lea o la escriba: ilegible o inválida da target.format_invalid
// y más nueva que la del binario, target.format_unsupported.
func checkRootFormat(port targetPort, rootDir string) error {
	data, err := port.ReadRootFormat(rootDir)
	if err != nil {
		return rootFormatReadError(rootDir, err)
	}
	if _, err := target.ParseRootFormat(data); err != nil {
		return rootFormatError(rootDir, err)
	}
	return nil
}

// rootFormatReadError es el error de no poder leer la declaración de la raíz.
func rootFormatReadError(rootDir string, err error) error {
	if _, ok := AsError(err); ok {
		return err
	}
	return WrapError(CategoryGeneral, "target.format_invalid",
		fmt.Sprintf("no se pudo leer la declaración de formato de la raíz %s: %v", target.RootFormatPath(rootDir), err), err)
}

// rootFormatError es el error de una declaración que no se entiende.
func rootFormatError(rootDir string, err error) error {
	code := "target.format_invalid"
	if errors.Is(err, target.ErrRootFormatUnsupported) {
		code = "target.format_unsupported"
	}
	return WrapError(CategoryGeneral, code, fmt.Sprintf("%s: %v", target.RootFormatPath(rootDir), err), err)
}

// cloneRepo es un repositorio que se va a clonar: su nombre y su origen.
type cloneRepo struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// clonesOf devuelve, en orden, los repos de repos que clone elige.
func clonesOf(repos []catalog.Repository, clone func(name string) bool) []cloneRepo {
	var out []cloneRepo
	for _, r := range repos {
		if clone(r.Name()) {
			out = append(out, cloneRepo{Name: r.Name(), URL: r.URL()})
		}
	}
	return out
}

// repoNames devuelve los nombres de los repositorios del proyecto.
func repoNames(project catalog.Project) []string {
	names := make([]string, 0, len(project.Repositories()))
	for _, r := range project.Repositories() {
		names = append(names, r.Name())
	}
	return names
}

// observeImport lee, por el puerto, el checkout del origen de la importación
// de mise (workspace.ObserveImport, armado en el host).
func observeImport(port targetPort, rootDir string, wsID catalog.ID, project catalog.Project) workspace.ImportObservation {
	return workspace.ObserveImportFrom(func(repo string) workspace.CheckoutReader {
		return portCheckout{port: port, root: rootDir, ws: wsID, repo: repo}
	}, project)
}

// targetInfo es la identidad del usuario del target.
type targetInfo struct {
	OS   string
	Arch string
	UID  int
	GID  int
	Home string
}

// pathStat es lo que los comandos necesitan de un os.Stat.
type pathStat struct {
	IsDir bool
	Perm  fs.FileMode
}
