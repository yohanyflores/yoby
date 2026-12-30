package plan

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// StepKind identifica el tipo de paso al serializar y deserializar un plan.
type StepKind string

const (
	KindMkdir           StepKind = "mkdir"
	KindWriteFile       StepKind = "write_file"
	KindSymlink         StepKind = "symlink"
	KindRemove          StepKind = "remove"
	KindRename          StepKind = "rename"
	KindAgentStart      StepKind = "agent_start"
	KindAgentAddKey     StepKind = "agent_add_key"
	KindAgentStop       StepKind = "agent_stop"
	KindAgentReady      StepKind = "agent_ready"
	KindAgentLink       StepKind = "agent_link"
	KindGitInit         StepKind = "git_init"
	KindGitClone        StepKind = "git_clone"
	KindGitSwitchBranch StepKind = "git_switch_branch"
	KindGitCommit       StepKind = "git_commit"
	KindCheckpoint      StepKind = "checkpoint"
	KindTerminalLaunch  StepKind = "terminal_launch"
	KindKittyTab        StepKind = "kitty_tab"
	KindKittyTabColor   StepKind = "kitty_tab_color"

	// Motor con Docker Compose (ADR-0013).
	KindComposeUp StepKind = "compose_up"
	KindAttach    StepKind = "attach"

	// Capas de mise (ADR-0014).
	KindExec       StepKind = "exec"
	KindMiseLock   StepKind = "mise_lock"
	KindWriteBytes StepKind = "write_bytes"
	KindImagePull  StepKind = "image_pull"

	// Pasos de los agentes de código (ADR-0015).
	KindAgentInstall StepKind = "agent_install"
	KindAgentVersion StepKind = "agent_version"

	// Actualización de la experiencia del workspace (ADR-0018).
	KindContainerRemove StepKind = "container_remove"
	KindImageRemove     StepKind = "image_remove"

	// Apagado y borrado de un workspace (ADR-0033).
	KindContainerStop StepKind = "container_stop"
	KindNetworkRemove StepKind = "network_remove"
	KindDiscardDir    StepKind = "discard_dir"

	// Servicios de un workspace (ADR-0049).
	KindComposeServiceUp StepKind = "compose_service_up"
	KindVolumeRemove     StepKind = "volume_remove"

	// Publicación anclada de la capa de gestión del workspace (ADR-0019).
	KindAnchoredMkdir  StepKind = "anchored_mkdir"
	KindAnchoredWrite  StepKind = "anchored_write"
	KindAnchoredRemove StepKind = "anchored_remove"

	// Operaciones de worktrees y limpieza anclada para lanes (ADR-0017).
	KindGitWorktreeAdd    StepKind = "git_worktree_add"
	KindGitWorktreeRemove StepKind = "git_worktree_remove"
	// Marca de la rama de un worktree y borrado de ramas (ADR-0046).
	KindGitWorktreeMark   StepKind = "git_worktree_mark"
	KindGitWorktreeUnmark StepKind = "git_worktree_unmark"
	KindGitBranchDelete   StepKind = "git_branch_delete"
	KindAnchoredRmdir     StepKind = "anchored_rmdir"

	// Integración de lanes en la copia principal (ADR-0020).
	KindGitLaneIntegrate StepKind = "git_lane_integrate"

	// Clonado privado y publicación sin reemplazar (ADR-0021).
	KindPrepareClones StepKind = "prepare_clones"
	KindPublishRepo   StepKind = "publish_repo"

	// Cuentas de los agentes (ADR-0036).
	KindAgentAccountSave     StepKind = "agent_account_save"
	KindAgentAccountRename   StepKind = "agent_account_rename"
	KindAgentAccountActivate StepKind = "agent_account_activate"
	KindAgentAccountSignOut  StepKind = "agent_account_sign_out"
	KindAgentAccountLabel    StepKind = "agent_account_label"

	// Ir a la ventana abierta de un workspace (ADR-0041).
	KindWindowFocus StepKind = "window_focus"
	// Cerrar las ventanas de un workspace en este host al apagarlo (ADR-0045).
	KindWindowsClose StepKind = "windows_close"
)

// Step representa una operación atómica declarada por el núcleo puro.
type Step interface {
	Kind() StepKind
	Describe() string
	isStep()
}

// Plan es una secuencia ordenada de pasos como datos serializables.
// AlwaysSteps contiene los pasos de limpieza (por ejemplo, detener un agente
// temporal o borrar un config SSH temporal) que el ejecutor corre siempre,
// tanto si Steps termina bien como si falla (y ante un fallo, antes de deshacer).
type Plan struct {
	Steps       []Step
	AlwaysSteps []Step
}

// Add agrega uno o más pasos al final del plan.
func (p *Plan) Add(steps ...Step) {
	p.Steps = append(p.Steps, steps...)
}

// AddAlways agrega uno o más pasos que corren siempre al finalizar el plan.
func (p *Plan) AddAlways(steps ...Step) {
	p.AlwaysSteps = append(p.AlwaysSteps, steps...)
}

// MkdirStep crea un directorio (y sus padres necesarios) con permisos
// opcionales. Con Exclusive, falla si el directorio ya existe: lo reserva para
// este plan (la carpeta de `yoby workspace create`, ADR-0021).
type MkdirStep struct {
	Path      string      `json:"path"`
	Perm      fs.FileMode `json:"perm,omitempty"`
	Exclusive bool        `json:"exclusive,omitempty"`
}

func (s MkdirStep) Kind() StepKind   { return KindMkdir }
func (s MkdirStep) Describe() string { return fmt.Sprintf("mkdir %s", s.Path) }
func (s MkdirStep) isStep()          {}

// WriteFileStep escribe contenido en un archivo. Si Atomic es true, escribe
// mediante archivo temporal y rename en el mismo directorio.
type WriteFileStep struct {
	Path    string      `json:"path"`
	Content string      `json:"content"`
	Perm    fs.FileMode `json:"perm,omitempty"`
	Atomic  bool        `json:"atomic,omitempty"`
	// IfMissing escribe el archivo solo si no existe: si otro proceso lo
	// escribió primero, lo deja como está (la declaración de formato de la
	// raíz).
	IfMissing bool `json:"if_missing,omitempty"`
}

func (s WriteFileStep) Kind() StepKind   { return KindWriteFile }
func (s WriteFileStep) Describe() string { return fmt.Sprintf("write_file %s", s.Path) }
func (s WriteFileStep) isStep()          {}

// SymlinkStep crea un enlace simbólico en Link apuntando a Target. Con
// Replace, reemplaza de forma atómica un enlace que ya existe (un enlace
// temporal y rename en la misma carpeta), y al deshacer repone el anterior.
type SymlinkStep struct {
	Target  string `json:"target"`
	Link    string `json:"link"`
	Replace bool   `json:"replace,omitempty"`
}

func (s SymlinkStep) Kind() StepKind   { return KindSymlink }
func (s SymlinkStep) Describe() string { return fmt.Sprintf("symlink %s -> %s", s.Link, s.Target) }
func (s SymlinkStep) isStep()          {}

// RemoveStep elimina un archivo, enlace, socket o (si Recursive) un directorio completo.
type RemoveStep struct {
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
}

func (s RemoveStep) Kind() StepKind   { return KindRemove }
func (s RemoveStep) Describe() string { return fmt.Sprintf("remove %s", s.Path) }
func (s RemoveStep) isStep()          {}

// RenameStep mueve From a To, en el mismo sistema de archivos, con lo que
// tenga adentro. Falla si To ya existe. Al deshacer, lo devuelve a From.
type RenameStep struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s RenameStep) Kind() StepKind   { return KindRename }
func (s RenameStep) Describe() string { return fmt.Sprintf("rename %s -> %s", s.From, s.To) }
func (s RenameStep) isStep()          {}

// AgentStartStep inicia un ssh-agent dedicado escuchando en SocketPath. Con
// LifetimeSeconds mayor que 0 sus llaves vencen; con 0, no (ADR-0035).
type AgentStartStep struct {
	SocketPath      string `json:"socket_path"`
	LifetimeSeconds int    `json:"lifetime_seconds,omitempty"`
}

func (s AgentStartStep) Kind() StepKind   { return KindAgentStart }
func (s AgentStartStep) Describe() string { return fmt.Sprintf("agent_start %s", s.SocketPath) }
func (s AgentStartStep) isStep()          {}

// AgentAddKeyStep carga KeyPath en el ssh-agent que escucha en SocketPath.
type AgentAddKeyStep struct {
	SocketPath string `json:"socket_path"`
	KeyPath    string `json:"key_path"`
}

func (s AgentAddKeyStep) Kind() StepKind { return KindAgentAddKey }
func (s AgentAddKeyStep) Describe() string {
	return fmt.Sprintf("agent_add_key %s -> %s", s.KeyPath, s.SocketPath)
}
func (s AgentAddKeyStep) isStep() {}

// AgentStopStep detiene el agente de SocketPath y borra su socket y sus
// archivos de estado. Sin ByPID, solo el que inició esta misma ejecución; con
// ByPID, también el que dejó otro proceso, con el PID que guardó junto al
// socket y solo si es de verdad ese agente (ADR-0035). Nunca lleva el PID en
// el plan ni toca el enlace agent.sock.
type AgentStopStep struct {
	SocketPath string `json:"socket_path"`
	ByPID      bool   `json:"by_pid,omitempty"`
}

func (s AgentStopStep) Kind() StepKind   { return KindAgentStop }
func (s AgentStopStep) Describe() string { return fmt.Sprintf("agent_stop %s", s.SocketPath) }
func (s AgentStopStep) isStep()          {}

// AgentReadyStep deja constancia de que el agente de SocketPath, sin
// vencimiento, terminó de cargar sus llaves y se puede reutilizar.
type AgentReadyStep struct {
	SocketPath string `json:"socket_path"`
}

func (s AgentReadyStep) Kind() StepKind   { return KindAgentReady }
func (s AgentReadyStep) Describe() string { return fmt.Sprintf("agent_ready %s", s.SocketPath) }
func (s AgentReadyStep) isStep()          {}

// AgentLinkStep limpia la carpeta de publicación Dir y deja su enlace
// agent.sock apuntando a una publicación que acepta conexiones (ADR-0035):
// borra los agent-*.sock que no las aceptan y elige, en este orden, Prefer, la
// que ya está enlazada y la última que se publicó, siempre sin contar Exclude
// ni un agent-local.sock sin agent.ready. Sin ninguna, quita el enlace. Nunca
// borra una publicación viva. Prefer y Exclude son nombres dentro de Dir y
// pueden faltar.
type AgentLinkStep struct {
	Dir     string `json:"dir"`
	Prefer  string `json:"prefer,omitempty"`
	Exclude string `json:"exclude,omitempty"`
}

func (s AgentLinkStep) Kind() StepKind   { return KindAgentLink }
func (s AgentLinkStep) Describe() string { return fmt.Sprintf("agent_link %s", s.Dir) }
func (s AgentLinkStep) isStep()          {}

// GitInitStep inicializa un repositorio git en Dir.
type GitInitStep struct {
	Dir string `json:"dir"`
}

func (s GitInitStep) Kind() StepKind   { return KindGitInit }
func (s GitInitStep) Describe() string { return fmt.Sprintf("git_init %s", s.Dir) }
func (s GitInitStep) isStep()          {}

// GitCloneStep clona un repositorio git desde URL hacia Dir, con variables de entorno opcionales.
type GitCloneStep struct {
	URL string            `json:"url"`
	Dir string            `json:"dir"`
	Env map[string]string `json:"env,omitempty"`
}

func (s GitCloneStep) Kind() StepKind   { return KindGitClone }
func (s GitCloneStep) Describe() string { return fmt.Sprintf("git_clone %s -> %s", s.URL, s.Dir) }
func (s GitCloneStep) isStep()          {}

// GitSwitchBranchStep posiciona el repositorio en Dir en la rama Branch sin llamadas a la red.
type GitSwitchBranchStep struct {
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
}

func (s GitSwitchBranchStep) Kind() StepKind { return KindGitSwitchBranch }
func (s GitSwitchBranchStep) Describe() string {
	return fmt.Sprintf("git_switch_branch %s (%s)", s.Dir, s.Branch)
}
func (s GitSwitchBranchStep) isStep() {}

// GitCommitStep agrega y commitea únicamente los archivos indicados en Files.
type GitCommitStep struct {
	Dir     string   `json:"dir"`
	Files   []string `json:"files"`
	Message string   `json:"message"`
}

func (s GitCommitStep) Kind() StepKind { return KindGitCommit }
func (s GitCommitStep) Describe() string {
	return fmt.Sprintf("git_commit %s (%s)", s.Dir, strings.Join(s.Files, ", "))
}
func (s GitCommitStep) isStep() {}

// CheckpointStep marca un punto de control en el plan: el ejecutor vacía su
// lista de deshacer para que todo lo realizado antes se conserve ante fallos posteriores.
type CheckpointStep struct {
	Label string `json:"label,omitempty"`
}

func (s CheckpointStep) Kind() StepKind { return KindCheckpoint }
func (s CheckpointStep) Describe() string {
	if s.Label != "" {
		return fmt.Sprintf("checkpoint %s", s.Label)
	}
	return "checkpoint"
}
func (s CheckpointStep) isStep() {}

// TerminalLaunchStep lanza una ventana independiente de terminal gráfica con su
// binario, argumentos y variables de entorno adicionales. Stdin, si no es
// vacía, es lo que la terminal lee de su entrada al arrancar: la sesión de
// kitty (ADR-0041).
type TerminalLaunchStep struct {
	Binary string            `json:"binary"`
	Args   []string          `json:"args,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
	Stdin  string            `json:"stdin,omitempty"`
}

func (s TerminalLaunchStep) Kind() StepKind { return KindTerminalLaunch }
func (s TerminalLaunchStep) Describe() string {
	return fmt.Sprintf("terminal_launch %s", s.Binary)
}
func (s TerminalLaunchStep) isStep() {}

// KittyTabStep enfoca la pestaña Title de la ventana de kitty que escucha en
// Socket o, si no la hay, abre una con Args y Env (ADR-0043).
type KittyTabStep struct {
	Binary string            `json:"binary"`
	Socket string            `json:"socket"`
	Title  string            `json:"title"`
	Args   []string          `json:"args,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
	// Mark es el valor de la variable yoby_forward con que se reconoce la
	// pestaña, aunque un programa le cambie el título.
	Mark string `json:"mark,omitempty"`
	// MarkVar es la variable de la marca; vacía, yoby_forward (la de un
	// reenvío). La pestaña de un worktree usa yoby_worktree (ADR-0046).
	MarkVar string `json:"mark_var,omitempty"`
	// Keys son los puertos del reenvío, uno por variable
	// (yoby_forward_<clave>): con cualquiera se encuentra el panel.
	Keys []string `json:"keys,omitempty"`
	// FocusOnly solo enfoca: no abre una pestaña si no la encuentra.
	FocusOnly bool `json:"focus_only,omitempty"`
	// FocusPrevious enfoca la pestaña que tuvo el foco antes de la actual
	// (ADR-0045); no usa Title, Mark ni Args.
	FocusPrevious bool `json:"focus_previous,omitempty"`
	// Group, si no está vacío, abre un panel dentro de la pestaña que los
	// agrupa (yoby_tab=Group), o en una nueva titulada GroupTitle, en vez de
	// una pestaña propia: la de los reenvíos (ADR-0045). Title es entonces el
	// del panel.
	Group      string `json:"group,omitempty"`
	GroupTitle string `json:"group_title,omitempty"`
}

func (s KittyTabStep) Kind() StepKind { return KindKittyTab }
func (s KittyTabStep) Describe() string {
	return fmt.Sprintf("kitty_tab %s %q", s.Socket, s.Title)
}
func (s KittyTabStep) isStep() {}

// KittyTabColorStep cambia el color de las pestañas que llevan alguna de las
// variables Vars en la ventana de kitty que escucha en Socket, o les devuelve
// el suyo con Red en false (ADR-0050).
type KittyTabColorStep struct {
	Binary string   `json:"binary"`
	Socket string   `json:"socket"`
	Vars   []string `json:"vars"`
	Red    bool     `json:"red"`
}

func (s KittyTabColorStep) Kind() StepKind { return KindKittyTabColor }
func (s KittyTabColorStep) Describe() string {
	return fmt.Sprintf("kitty_tab_color %s red=%t", s.Socket, s.Red)
}
func (s KittyTabColorStep) isStep() {}

// WindowFocusStep enfoca la ventana del escritorio de dirección Address,
// también en otro escritorio virtual (ADR-0041). No tiene deshacer.
type WindowFocusStep struct {
	Address string `json:"address"`
}

func (s WindowFocusStep) Kind() StepKind   { return KindWindowFocus }
func (s WindowFocusStep) Describe() string { return fmt.Sprintf("window_focus %s", s.Address) }
func (s WindowFocusStep) isStep()          {}

// WindowsCloseStep cierra las ventanas de un workspace en este host
// (ADR-0045): en cada socket de Sockets, las ventanas de esa instancia de
// kitty (Binary) que están en una ventana del SO de clase Class, y termina con
// SIGTERM cada proceso de PIDs, cuya única ventana es del workspace, si lo
// lanzó yoby para Workspace (su entorno tiene YOBY_WORKSPACE=Workspace) y no
// es un ancestro del propio comando. Un proceso que ya no existe no es un
// error. No tiene deshacer.
type WindowsCloseStep struct {
	Binary    string   `json:"binary,omitempty"`
	Class     string   `json:"class,omitempty"`
	Workspace string   `json:"workspace,omitempty"`
	Sockets   []string `json:"sockets,omitempty"`
	PIDs      []int    `json:"pids,omitempty"`
}

func (s WindowsCloseStep) Kind() StepKind { return KindWindowsClose }
func (s WindowsCloseStep) Describe() string {
	return fmt.Sprintf("windows_close kitty=%v pids=%v", s.Sockets, s.PIDs)
}
func (s WindowsCloseStep) isStep() {}

// ComposeUpStep levanta el proyecto de compose del workspace con
// `docker compose up -d --wait`: crea el contenedor si falta, arranca uno
// detenido y deja en paz uno en marcha, salvo con Recreate. No tiene deshacer.
type ComposeUpStep struct {
	Project    string `json:"project"`
	File       string `json:"file"`
	EnvFile    string `json:"env_file"`
	ProjectDir string `json:"project_dir"`
	Recreate   bool   `json:"recreate,omitempty"`
}

func (s ComposeUpStep) Kind() StepKind   { return KindComposeUp }
func (s ComposeUpStep) Describe() string { return fmt.Sprintf("compose_up %s", s.Project) }
func (s ComposeUpStep) isStep()          {}

// AttachStep conecta la terminal interactiva actual a la sesión de zellij del
// workspace (o de una lane con LiveOnly) mediante `docker exec`, como User y en WorkDir.
type AttachStep struct {
	Container   string            `json:"container"`
	User        string            `json:"user"`
	WorkDir     string            `json:"work_dir,omitempty"`
	SessionName string            `json:"session_name"`
	Env         map[string]string `json:"env,omitempty"`
	LiveOnly    bool              `json:"live_only,omitempty"`
}

func (s AttachStep) Kind() StepKind { return KindAttach }
func (s AttachStep) Describe() string {
	return fmt.Sprintf("attach %s (%s)", s.SessionName, s.Container)
}
func (s AttachStep) isStep() {}

// ExecStep ejecuta un comando no interactivo en un contenedor en marcha con
// `docker exec`, como User, en WorkDir y con Env. Es solo datos: si el comando
// falla, la salida capturada viaja en el error que devuelve el ejecutor. No
// tiene deshacer.
type ExecStep struct {
	Container string            `json:"container"`
	User      string            `json:"user"`
	WorkDir   string            `json:"work_dir,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Args      []string          `json:"args"`
}

func (s ExecStep) Kind() StepKind { return KindExec }
func (s ExecStep) Describe() string {
	return fmt.Sprintf("exec %s (%s)", strings.Join(s.Args, " "), s.Container)
}
func (s ExecStep) isStep() {}

// MiseLockStep ejecuta `mise lock` en un contenedor efímero de Image, sin su
// entrypoint, con el UID y el GID indicados, HOME=/tmp y Dir montada en /lock
// como carpeta de trabajo y única configuración confiable (ADR-0014). mise deja
// el resultado en Dir/.mise/mise.lock. PassEnv son nombres de variables que se
// pasan desde el entorno del host por nombre, sin escribir su valor en los
// argumentos; las que no existen en el host se omiten. No tiene deshacer.
type MiseLockStep struct {
	Image   string   `json:"image"`
	Dir     string   `json:"dir"`
	UID     int      `json:"uid"`
	GID     int      `json:"gid"`
	PassEnv []string `json:"pass_env,omitempty"`
	// Env son variables con su valor, para lo que el mise.toml espere del
	// workspace (ADR-0049).
	Env map[string]string `json:"env,omitempty"`
}

func (s MiseLockStep) Kind() StepKind   { return KindMiseLock }
func (s MiseLockStep) Describe() string { return fmt.Sprintf("mise_lock %s", s.Dir) }
func (s MiseLockStep) isStep()          {}

// WriteBytesStep escribe Data en Path de forma atómica (archivo temporal y
// rename en la misma carpeta) y siempre con Perm, aunque el archivo existiera
// con otro permiso. En JSON, Data viaja en base64, así que cualquier contenido
// binario vuelve idéntico. Al deshacer, repone el archivo anterior o lo borra.
type WriteBytesStep struct {
	Path string      `json:"path"`
	Data []byte      `json:"data"`
	Perm fs.FileMode `json:"perm"`
}

func (s WriteBytesStep) Kind() StepKind   { return KindWriteBytes }
func (s WriteBytesStep) Describe() string { return fmt.Sprintf("write_bytes %s", s.Path) }
func (s WriteBytesStep) isStep()          {}

// AnchoredMkdirStep crea la carpeta Root/Rel, y las que falten entre Root y
// ella, recorriendo Rel desde un descriptor de Root sin seguir enlaces
// simbólicos: si un componente existe y no es una carpeta real, falla. Root
// se resuelve como ruta. No tiene deshacer: una carpeta vacía de más no
// cambia lo que se publica.
type AnchoredMkdirStep struct {
	Root string      `json:"root"`
	Rel  string      `json:"rel"`
	Perm fs.FileMode `json:"perm"`
}

func (s AnchoredMkdirStep) Kind() StepKind { return KindAnchoredMkdir }
func (s AnchoredMkdirStep) Describe() string {
	return fmt.Sprintf("anchored_mkdir %s/%s", s.Root, s.Rel)
}
func (s AnchoredMkdirStep) isStep() {}

// AnchoredWriteStep escribe Data en Root/Rel de forma atómica y con Perm,
// recorriendo Rel desde un descriptor de Root sin seguir enlaces: las carpetas
// deben existir y ser reales, y el destino, si existe, debe ser un archivo
// regular. Al deshacer, repone el archivo anterior o lo borra, por el mismo
// recorrido anclado.
type AnchoredWriteStep struct {
	Root string      `json:"root"`
	Rel  string      `json:"rel"`
	Data []byte      `json:"data"`
	Perm fs.FileMode `json:"perm"`
}

func (s AnchoredWriteStep) Kind() StepKind { return KindAnchoredWrite }
func (s AnchoredWriteStep) Describe() string {
	return fmt.Sprintf("anchored_write %s/%s", s.Root, s.Rel)
}
func (s AnchoredWriteStep) isStep() {}

// AnchoredRemoveStep borra el archivo regular Root/Rel por el mismo recorrido
// anclado. Si no existe, no hace nada; si es otra cosa (un enlace, una
// carpeta), falla sin tocarlo. Al deshacer, lo repone con sus bytes y permiso.
type AnchoredRemoveStep struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
}

func (s AnchoredRemoveStep) Kind() StepKind { return KindAnchoredRemove }
func (s AnchoredRemoveStep) Describe() string {
	return fmt.Sprintf("anchored_remove %s/%s", s.Root, s.Rel)
}
func (s AnchoredRemoveStep) isStep() {}

// AnchoredRmdirStep elimina el directorio vacío Root/Rel mediante recorrido
// anclado sin seguir enlaces simbólicos. Si IgnoreNotEmpty es true, conserva el
// directorio sin error cuando no está vacío.
type AnchoredRmdirStep struct {
	Root           string `json:"root"`
	Rel            string `json:"rel"`
	IgnoreNotEmpty bool   `json:"ignore_not_empty,omitempty"`
}

func (s AnchoredRmdirStep) Kind() StepKind { return KindAnchoredRmdir }
func (s AnchoredRmdirStep) Describe() string {
	return fmt.Sprintf("anchored_rmdir %s/%s", s.Root, s.Rel)
}
func (s AnchoredRmdirStep) isStep() {}

// PrepareClonesStep crea la carpeta privada de clonado Root/Rel/.yoby/clones
// con 0700 y borra lo que haya quedado dentro. Rel es `workspaces/<id>` y se
// recorre, como `.yoby` y `clones`, desde un descriptor de Root sin seguir
// enlaces: si alguno no es una carpeta real, falla sin escribir. Va antes de
// clonar, así que Git nunca sigue un enlace en `.yoby` (ADR-0021). Al deshacer
// retira la carpeta privada.
type PrepareClonesStep struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
}

func (s PrepareClonesStep) Kind() StepKind { return KindPrepareClones }
func (s PrepareClonesStep) Describe() string {
	return fmt.Sprintf("prepare_clones %s/%s/.yoby/clones", s.Root, s.Rel)
}
func (s PrepareClonesStep) isStep() {}

// PublishRepoStep mueve el clon Root/Rel/.yoby/clones/<Clone> a
// Root/Rel/repositories/<Name> con un rename que nunca reemplaza lo que haya
// en el destino (RENAME_NOREPLACE), por descriptores anclados como
// PrepareClonesStep. Si falla, borra el clon privado y conserva el destino. Al
// deshacer, devuelve el repo a la carpeta privada y lo borra ahí, solo si
// conserva el inodo que publicó (ADR-0021).
type PublishRepoStep struct {
	Root  string `json:"root"`
	Rel   string `json:"rel"`
	Clone string `json:"clone"`
	Name  string `json:"name"`
}

func (s PublishRepoStep) Kind() StepKind { return KindPublishRepo }
func (s PublishRepoStep) Describe() string {
	return fmt.Sprintf("publish_repo %s/%s/.yoby/clones/%s -> repositories/%s", s.Root, s.Rel, s.Clone, s.Name)
}
func (s PublishRepoStep) isStep() {}

// GitWorktreeAddStep habilita `worktree.useRelativePaths=true` en RepoDir y
// crea o reabre un worktree relativo en WorktreeDir sobre Branch. Si
// CreateBranch es true crea la rama desde StartCommit sin seguimiento remoto;
// si además RecordBase es true, registra StartCommit en
// `branch.<Branch>.yobyBase` (ADR-0020). Al deshacer retira solo si el
// worktree y la rama siguen intactos, eliminando también ese registro.
type GitWorktreeAddStep struct {
	RepoDir      string `json:"repo_dir"`
	WorktreeDir  string `json:"worktree_dir"`
	Branch       string `json:"branch"`
	CreateBranch bool   `json:"create_branch,omitempty"`
	StartCommit  string `json:"start_commit,omitempty"`
	RecordBase   bool   `json:"record_base,omitempty"`
}

func (s GitWorktreeAddStep) Kind() StepKind { return KindGitWorktreeAdd }
func (s GitWorktreeAddStep) Describe() string {
	return fmt.Sprintf("git_worktree_add %s (%s)", s.WorktreeDir, s.Branch)
}
func (s GitWorktreeAddStep) isStep() {}

// GitWorktreeRemoveStep retira WorktreeDir de RepoDir; sin Force, Git se
// niega si hay cambios sin commitear. No tiene deshacer.
type GitWorktreeRemoveStep struct {
	RepoDir     string `json:"repo_dir"`
	WorktreeDir string `json:"worktree_dir"`
	// Force descarta los cambios (`--force`): solo cuando se confirmó perderlos.
	Force bool `json:"force,omitempty"`
	// Locked fuerza dos veces: así Git retira también el registro bloqueado
	// de un `git worktree add` que no terminó, en un solo paso.
	Locked bool `json:"locked,omitempty"`
}

func (s GitWorktreeRemoveStep) Kind() StepKind { return KindGitWorktreeRemove }
func (s GitWorktreeRemoveStep) Describe() string {
	return fmt.Sprintf("git_worktree_remove %s", s.WorktreeDir)
}
func (s GitWorktreeRemoveStep) isStep() {}

// GitWorktreeMarkStep escribe en RepoDir la marca
// `branch.<Branch>.yobyWorktree = <Worktree>` antes de crear la rama, para
// que una rama de yoby nunca quede sin marca (ADR-0046). Al deshacer la quita
// si no estaba.
type GitWorktreeMarkStep struct {
	RepoDir  string `json:"repo_dir"`
	Branch   string `json:"branch"`
	Worktree string `json:"worktree"`
}

func (s GitWorktreeMarkStep) Kind() StepKind { return KindGitWorktreeMark }
func (s GitWorktreeMarkStep) Describe() string {
	return fmt.Sprintf("git_worktree_mark %s (%s)", s.RepoDir, s.Branch)
}
func (s GitWorktreeMarkStep) isStep() {}

// GitWorktreeUnmarkStep quita de RepoDir la marca de la rama Branch, si
// está. No tiene deshacer.
type GitWorktreeUnmarkStep struct {
	RepoDir string `json:"repo_dir"`
	Branch  string `json:"branch"`
}

func (s GitWorktreeUnmarkStep) Kind() StepKind { return KindGitWorktreeUnmark }
func (s GitWorktreeUnmarkStep) Describe() string {
	return fmt.Sprintf("git_worktree_unmark %s (%s)", s.RepoDir, s.Branch)
}
func (s GitWorktreeUnmarkStep) isStep() {}

// GitBranchDeleteStep borra la rama Branch de RepoDir solo si sigue en
// ExpectedCommit; si ya no está, no hace nada. No tiene deshacer.
type GitBranchDeleteStep struct {
	RepoDir        string `json:"repo_dir"`
	Branch         string `json:"branch"`
	ExpectedCommit string `json:"expected_commit"`
}

func (s GitBranchDeleteStep) Kind() StepKind { return KindGitBranchDelete }
func (s GitBranchDeleteStep) Describe() string {
	return fmt.Sprintf("git_branch_delete %s (%s)", s.RepoDir, s.Branch)
}
func (s GitBranchDeleteStep) isStep() {}

// GitLaneIntegrateStep crea un commit de integración en RepoDir sobre
// TargetBranch a partir de TreeOID y ExpectedCommit, con Message, revalidando
// antes y verificando después que HEAD, la rama, el árbol del índice y el
// checkout coincidan con lo esperado (ADR-0020). No tiene deshacer.
type GitLaneIntegrateStep struct {
	RepoDir                string `json:"repo_dir"`
	TargetBranch           string `json:"target_branch"`
	ExpectedCommit         string `json:"expected_commit"`
	ExpectedIndexTree      string `json:"expected_index_tree"`
	ExpectedRepoIdentity   string `json:"expected_repo_identity,omitempty"`
	ExpectedGitDirIdentity string `json:"expected_git_dir_identity,omitempty"`
	TreeOID                string `json:"tree_oid"`
	Message                string `json:"message"`
}

func (s GitLaneIntegrateStep) Kind() StepKind { return KindGitLaneIntegrate }
func (s GitLaneIntegrateStep) Describe() string {
	return fmt.Sprintf("git_lane_integrate %s (%s)", s.RepoDir, s.TargetBranch)
}
func (s GitLaneIntegrateStep) isStep() {}

// ImagePullStep descarga Image con `docker pull` (ADR-0016). Si la imagen no
// cambió en el registro, no transfiere nada. No tiene deshacer: una imagen
// descargada no es un cambio que haya que revertir.
type ImagePullStep struct {
	Image string `json:"image"`
	// Platform es la plataforma que pide un servicio; vacía, la del motor.
	Platform string `json:"platform,omitempty"`
}

func (s ImagePullStep) Kind() StepKind   { return KindImagePull }
func (s ImagePullStep) Describe() string { return fmt.Sprintf("image_pull %s", s.Image) }
func (s ImagePullStep) isStep()          {}

// ContainerRemoveStep elimina por ID el contenedor observado. Con Volumes,
// también sus volúmenes anónimos. No tiene deshacer.
type ContainerRemoveStep struct {
	Container string `json:"container"`
	Volumes   bool   `json:"volumes,omitempty"`
}

func (s ContainerRemoveStep) Kind() StepKind { return KindContainerRemove }
func (s ContainerRemoveStep) Describe() string {
	return fmt.Sprintf("container_remove %s", s.Container)
}
func (s ContainerRemoveStep) isStep() {}

// ContainerStopStep detiene por ID el contenedor observado, sin eliminarlo. No
// tiene deshacer.
type ContainerStopStep struct {
	Container string `json:"container"`
}

func (s ContainerStopStep) Kind() StepKind   { return KindContainerStop }
func (s ContainerStopStep) Describe() string { return fmt.Sprintf("container_stop %s", s.Container) }
func (s ContainerStopStep) isStep()          {}

// NetworkRemoveStep elimina la red por defecto del proyecto de compose Project.
// Que no exista no es un error, y una red con ese nombre que no es del proyecto
// no se toca. No tiene deshacer.
type NetworkRemoveStep struct {
	Project string `json:"project"`
}

func (s NetworkRemoveStep) Kind() StepKind   { return KindNetworkRemove }
func (s NetworkRemoveStep) Describe() string { return fmt.Sprintf("network_remove %s", s.Project) }
func (s NetworkRemoveStep) isStep()          {}

// ComposeServiceUpStep levanta solo Service, del archivo de los servicios de un
// workspace, sin esperar a que esté sano y sin tocar los demás contenedores del
// proyecto (ADR-0049). Con Recreate reemplaza el que haya. No tiene deshacer.
type ComposeServiceUpStep struct {
	Project    string `json:"project"`
	File       string `json:"file"`
	EnvFile    string `json:"env_file"`
	ProjectDir string `json:"project_dir"`
	Service    string `json:"service"`
	Recreate   bool   `json:"recreate,omitempty"`
}

func (s ComposeServiceUpStep) Kind() StepKind { return KindComposeServiceUp }
func (s ComposeServiceUpStep) Describe() string {
	return fmt.Sprintf("compose_service_up %s %s", s.Project, s.Service)
}
func (s ComposeServiceUpStep) isStep() {}

// VolumeRemoveStep borra un volumen de Docker si lleva todas las etiquetas de
// Labels: uno con otras no se toca, y falla. Que no exista no es un error. No
// tiene deshacer.
type VolumeRemoveStep struct {
	Volume string            `json:"volume"`
	Labels map[string]string `json:"labels"`
}

func (s VolumeRemoveStep) Kind() StepKind   { return KindVolumeRemove }
func (s VolumeRemoveStep) Describe() string { return fmt.Sprintf("volume_remove %s", s.Volume) }
func (s VolumeRemoveStep) isStep()          {}

// DiscardDirStep borra la carpeta Name de Root y todo su contenido, sin seguir
// enlaces: primero la aparta como Aside, en la misma Root, y después borra lo
// apartado, junto con lo que haya dejado ahí un borrado cortado (ADR-0033). Que
// no exista no es un error. No tiene deshacer.
//
// Con Rel, la carpeta que contiene a Name es Root/Rel, a la que se llega por
// el recorrido anclado desde Root, sin seguir enlaces: así se borra dentro de
// una carpeta que el contenedor puede escribir (ADR-0046). Que falte Root/Rel
// tampoco es un error.
type DiscardDirStep struct {
	Root  string `json:"root"`
	Rel   string `json:"rel,omitempty"`
	Name  string `json:"name"`
	Aside string `json:"target"`
}

func (s DiscardDirStep) Kind() StepKind { return KindDiscardDir }
func (s DiscardDirStep) Describe() string {
	return fmt.Sprintf("discard_dir %s", path.Join(s.Root, s.Rel, s.Name))
}
func (s DiscardDirStep) isStep() {}

// ImageRemoveStep elimina por ID una imagen retirada, sin forzar ni podar.
type ImageRemoveStep struct {
	Image string `json:"image"`
}

func (s ImageRemoveStep) Kind() StepKind   { return KindImageRemove }
func (s ImageRemoveStep) Describe() string { return fmt.Sprintf("image_remove %s", s.Image) }
func (s ImageRemoveStep) isStep()          {}

// Mount es un montaje de una carpeta del host en un contenedor efímero.
type Mount struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// AgentInstallStep ejecuta el comando de instalación oficial de un agente
// (Script, con bash y pipefail) en un contenedor efímero de Image, sin su
// entrypoint, con el UID y el GID indicados y exactamente el entorno Env
// (ADR-0015). Dir es la única carpeta con escritura: se monta en MountAt, su
// ruta absoluta en los workspaces. ReadOnly son los demás montajes (el Node de
// los agentes). No tiene deshacer: commands borra la carpeta si falla.
type AgentInstallStep struct {
	Image    string            `json:"image"`
	UID      int               `json:"uid"`
	GID      int               `json:"gid"`
	Dir      string            `json:"dir"`
	MountAt  string            `json:"mount_at"`
	ReadOnly []Mount           `json:"read_only,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Script   string            `json:"script"`
}

func (s AgentInstallStep) Kind() StepKind   { return KindAgentInstall }
func (s AgentInstallStep) Describe() string { return fmt.Sprintf("agent_install %s", s.Dir) }
func (s AgentInstallStep) isStep()          {}

// AgentVersionStep ejecuta Args (el ejecutable del agente con --version) en un
// contenedor efímero de Image, como AgentInstallStep pero con Dir en solo
// lectura, y guarda su salida (estándar y de error) en Output, un archivo del
// host. Al deshacer, borra Output.
type AgentVersionStep struct {
	Image    string            `json:"image"`
	UID      int               `json:"uid"`
	GID      int               `json:"gid"`
	Dir      string            `json:"dir"`
	MountAt  string            `json:"mount_at"`
	ReadOnly []Mount           `json:"read_only,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Args     []string          `json:"args"`
	Output   string            `json:"output"`
}

func (s AgentVersionStep) Kind() StepKind   { return KindAgentVersion }
func (s AgentVersionStep) Describe() string { return fmt.Sprintf("agent_version %s", s.Dir) }
func (s AgentVersionStep) isStep()          {}

// AgentAccountRef nombra una cuenta guardada de un agente (ADR-0036): la de
// Account, en el perfil Identity del target con raíz Root. Los pasos llevan
// huellas de la identidad, nunca el contenido de una credencial. Cada uno
// vuelve a leer y compara antes de escribir, y ninguno tiene deshacer: un plan
// cortado se termina repitiendo el comando.
type AgentAccountRef struct {
	Root     string `json:"root"`
	Identity string `json:"identity"`
	Agent    string `json:"agent"`
	Account  string `json:"account"`
}

func (r AgentAccountRef) describe(kind StepKind) string {
	return fmt.Sprintf("%s %s/%s/%s", kind, r.Identity, r.Agent, r.Account)
}

// AgentAccountSaveStep guarda en la cuenta la sesión en uso, que debe tener la
// huella Session. Solo reemplaza una cuenta con esa misma huella.
type AgentAccountSaveStep struct {
	AgentAccountRef
	Session string `json:"session"`
}

func (s AgentAccountSaveStep) Kind() StepKind   { return KindAgentAccountSave }
func (s AgentAccountSaveStep) Describe() string { return s.describe(s.Kind()) }
func (s AgentAccountSaveStep) isStep()          {}

// AgentAccountRenameStep cambia el nombre de la cuenta, de huella Print, a
// NewAccount, sin reemplazar nada.
type AgentAccountRenameStep struct {
	AgentAccountRef
	NewAccount string `json:"new_account"`
	Print      string `json:"print"`
}

func (s AgentAccountRenameStep) Kind() StepKind { return KindAgentAccountRename }
func (s AgentAccountRenameStep) Describe() string {
	return s.describe(s.Kind()) + " -> " + s.NewAccount
}
func (s AgentAccountRenameStep) isStep() {}

// AgentAccountActivateStep pone la cuenta, de huella Print, como sesión en uso.
// La que hay debe tener la huella Session; vacía, no debe haber ninguna.
type AgentAccountActivateStep struct {
	AgentAccountRef
	Print   string `json:"print"`
	Session string `json:"session,omitempty"`
}

func (s AgentAccountActivateStep) Kind() StepKind   { return KindAgentAccountActivate }
func (s AgentAccountActivateStep) Describe() string { return s.describe(s.Kind()) }
func (s AgentAccountActivateStep) isStep()          {}

// AgentAccountSignOutStep deja al agente sin sesión, solo si la que hay tiene
// la huella Session y ya está guardada en la cuenta.
type AgentAccountSignOutStep struct {
	AgentAccountRef
	Session string `json:"session"`
}

func (s AgentAccountSignOutStep) Kind() StepKind   { return KindAgentAccountSignOut }
func (s AgentAccountSignOutStep) Describe() string { return s.describe(s.Kind()) }
func (s AgentAccountSignOutStep) isStep()          {}

// AgentAccountLabelStep repone lo que el agente muestra como cuenta
// (oauthAccount de Claude), si la cuenta en uso es la de huella Print.
type AgentAccountLabelStep struct {
	AgentAccountRef
	Print string `json:"print"`
}

func (s AgentAccountLabelStep) Kind() StepKind   { return KindAgentAccountLabel }
func (s AgentAccountLabelStep) Describe() string { return s.describe(s.Kind()) }
func (s AgentAccountLabelStep) isStep()          {}

type stepEnvelope struct {
	Kind                   StepKind          `json:"kind"`
	Path                   string            `json:"path,omitempty"`
	Root                   string            `json:"root,omitempty"`
	Rel                    string            `json:"rel,omitempty"`
	Content                string            `json:"content,omitempty"`
	Perm                   fs.FileMode       `json:"perm,omitempty"`
	Atomic                 bool              `json:"atomic,omitempty"`
	Target                 string            `json:"target,omitempty"`
	Link                   string            `json:"link,omitempty"`
	From                   string            `json:"from,omitempty"`
	To                     string            `json:"to,omitempty"`
	Recursive              bool              `json:"recursive,omitempty"`
	SocketPath             string            `json:"socket_path,omitempty"`
	LifetimeSeconds        int               `json:"lifetime_seconds,omitempty"`
	KeyPath                string            `json:"key_path,omitempty"`
	ByPID                  bool              `json:"by_pid,omitempty"`
	Prefer                 string            `json:"prefer,omitempty"`
	Exclude                string            `json:"exclude,omitempty"`
	Dir                    string            `json:"dir,omitempty"`
	URL                    string            `json:"url,omitempty"`
	Env                    map[string]string `json:"env,omitempty"`
	Branch                 string            `json:"branch,omitempty"`
	Files                  []string          `json:"files,omitempty"`
	Sockets                []string          `json:"sockets,omitempty"`
	Class                  string            `json:"class,omitempty"`
	Workspace              string            `json:"workspace,omitempty"`
	PIDs                   []int             `json:"pids,omitempty"`
	Message                string            `json:"message,omitempty"`
	Label                  string            `json:"label,omitempty"`
	Mark                   string            `json:"mark,omitempty"`
	FocusOnly              bool              `json:"focus_only,omitempty"`
	Red                    bool              `json:"red,omitempty"`
	FocusPrevious          bool              `json:"focus_previous,omitempty"`
	Group                  string            `json:"group,omitempty"`
	GroupTitle             string            `json:"group_title,omitempty"`
	MarkVar                string            `json:"mark_var,omitempty"`
	Recreate               bool              `json:"recreate,omitempty"`
	SessionName            string            `json:"session_name,omitempty"`
	Binary                 string            `json:"binary,omitempty"`
	Args                   []string          `json:"args,omitempty"`
	Project                string            `json:"project,omitempty"`
	File                   string            `json:"file,omitempty"`
	EnvFile                string            `json:"env_file,omitempty"`
	ProjectDir             string            `json:"project_dir,omitempty"`
	Container              string            `json:"container,omitempty"`
	User                   string            `json:"user,omitempty"`
	WorkDir                string            `json:"work_dir,omitempty"`
	Image                  string            `json:"image,omitempty"`
	UID                    *int              `json:"uid,omitempty"`
	GID                    *int              `json:"gid,omitempty"`
	PassEnv                []string          `json:"pass_env,omitempty"`
	Data                   []byte            `json:"data,omitempty"`
	Replace                bool              `json:"replace,omitempty"`
	Force                  bool              `json:"force,omitempty"`
	Locked                 bool              `json:"locked,omitempty"`
	MountAt                string            `json:"mount_at,omitempty"`
	ReadOnly               []Mount           `json:"read_only,omitempty"`
	Script                 string            `json:"script,omitempty"`
	Output                 string            `json:"output,omitempty"`
	RepoDir                string            `json:"repo_dir,omitempty"`
	WorktreeDir            string            `json:"worktree_dir,omitempty"`
	CreateBranch           bool              `json:"create_branch,omitempty"`
	StartCommit            string            `json:"start_commit,omitempty"`
	RecordBase             bool              `json:"record_base,omitempty"`
	TargetBranch           string            `json:"target_branch,omitempty"`
	ExpectedCommit         string            `json:"expected_commit,omitempty"`
	ExpectedIndexTree      string            `json:"expected_index_tree,omitempty"`
	ExpectedRepoIdentity   string            `json:"expected_repo_identity,omitempty"`
	ExpectedGitDirIdentity string            `json:"expected_git_dir_identity,omitempty"`
	TreeOID                string            `json:"tree_oid,omitempty"`
	Address                string            `json:"address,omitempty"`
	Stdin                  string            `json:"stdin,omitempty"`
	IgnoreNotEmpty         bool              `json:"ignore_not_empty,omitempty"`
	LiveOnly               bool              `json:"live_only,omitempty"`
	Clone                  string            `json:"clone,omitempty"`
	Name                   string            `json:"name,omitempty"`
	Exclusive              bool              `json:"exclusive,omitempty"`
	IfMissing              bool              `json:"if_missing,omitempty"`
	Identity               string            `json:"identity,omitempty"`
	Agent                  string            `json:"agent,omitempty"`
	Account                string            `json:"account,omitempty"`
	NewAccount             string            `json:"new_account,omitempty"`
	Print                  string            `json:"print,omitempty"`
	Session                string            `json:"session,omitempty"`
	Platform               string            `json:"platform,omitempty"`
	Volumes                bool              `json:"volumes,omitempty"`
	Labels                 map[string]string `json:"labels,omitempty"`
	Keys                   []string          `json:"keys,omitempty"`
}

// accountEnvelope es la parte común de los pasos de las cuentas.
func accountEnvelope(kind StepKind, r AgentAccountRef) stepEnvelope {
	return stepEnvelope{Kind: kind, Root: r.Root, Identity: r.Identity, Agent: r.Agent, Account: r.Account}
}

// MarshalStep serializa un paso individual a JSON conservando su discriminador kind.
func MarshalStep(step Step) ([]byte, error) {
	env, err := toEnvelope(step)
	if err != nil {
		return nil, err
	}
	return json.Marshal(env)
}

// UnmarshalStep deserializa un paso individual desde JSON a su tipo concreto.
func UnmarshalStep(data []byte) (Step, error) {
	var env stepEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, err
	}
	return fromEnvelope(env)
}

// MarshalJSON serializa el plan completo como {"steps": [...], "always_steps": [...]}.
func (p Plan) MarshalJSON() ([]byte, error) {
	envelopes, err := stepsToEnvelopes(p.Steps)
	if err != nil {
		return nil, err
	}
	var always []stepEnvelope
	if len(p.AlwaysSteps) > 0 {
		always, err = stepsToEnvelopes(p.AlwaysSteps)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(struct {
		Steps       []stepEnvelope `json:"steps"`
		AlwaysSteps []stepEnvelope `json:"always_steps,omitempty"`
	}{
		Steps:       envelopes,
		AlwaysSteps: always,
	})
}

// UnmarshalJSON reconstruye un Plan y todos sus pasos concretos desde JSON.
func (p *Plan) UnmarshalJSON(data []byte) error {
	var raw struct {
		Steps       []stepEnvelope `json:"steps"`
		AlwaysSteps []stepEnvelope `json:"always_steps,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	steps, err := envelopesToSteps(raw.Steps)
	if err != nil {
		return err
	}
	var always []Step
	if len(raw.AlwaysSteps) > 0 {
		always, err = envelopesToSteps(raw.AlwaysSteps)
		if err != nil {
			return fmt.Errorf("always_steps: %w", err)
		}
	}
	p.Steps = steps
	p.AlwaysSteps = always
	return nil
}

func stepsToEnvelopes(steps []Step) ([]stepEnvelope, error) {
	envelopes := make([]stepEnvelope, 0, len(steps))
	for _, s := range steps {
		env, err := toEnvelope(s)
		if err != nil {
			return nil, err
		}
		envelopes = append(envelopes, env)
	}
	return envelopes, nil
}

func envelopesToSteps(envelopes []stepEnvelope) ([]Step, error) {
	steps := make([]Step, 0, len(envelopes))
	for i, env := range envelopes {
		s, err := fromEnvelope(env)
		if err != nil {
			return nil, fmt.Errorf("paso %d: %w", i, err)
		}
		steps = append(steps, s)
	}
	return steps, nil
}

func toEnvelope(step Step) (stepEnvelope, error) {
	switch s := step.(type) {
	case MkdirStep:
		return stepEnvelope{Kind: KindMkdir, Path: s.Path, Perm: s.Perm, Exclusive: s.Exclusive}, nil
	case WriteFileStep:
		return stepEnvelope{Kind: KindWriteFile, Path: s.Path, Content: s.Content, Perm: s.Perm, Atomic: s.Atomic, IfMissing: s.IfMissing}, nil
	case SymlinkStep:
		return stepEnvelope{Kind: KindSymlink, Target: s.Target, Link: s.Link, Replace: s.Replace}, nil
	case RemoveStep:
		return stepEnvelope{Kind: KindRemove, Path: s.Path, Recursive: s.Recursive}, nil
	case RenameStep:
		return stepEnvelope{Kind: KindRename, From: s.From, To: s.To}, nil
	case AgentStartStep:
		return stepEnvelope{Kind: KindAgentStart, SocketPath: s.SocketPath, LifetimeSeconds: s.LifetimeSeconds}, nil
	case AgentAddKeyStep:
		return stepEnvelope{Kind: KindAgentAddKey, SocketPath: s.SocketPath, KeyPath: s.KeyPath}, nil
	case AgentStopStep:
		return stepEnvelope{Kind: KindAgentStop, SocketPath: s.SocketPath, ByPID: s.ByPID}, nil
	case AgentReadyStep:
		return stepEnvelope{Kind: KindAgentReady, SocketPath: s.SocketPath}, nil
	case AgentLinkStep:
		return stepEnvelope{Kind: KindAgentLink, Dir: s.Dir, Prefer: s.Prefer, Exclude: s.Exclude}, nil
	case GitInitStep:
		return stepEnvelope{Kind: KindGitInit, Dir: s.Dir}, nil
	case GitCloneStep:
		return stepEnvelope{Kind: KindGitClone, URL: s.URL, Dir: s.Dir, Env: s.Env}, nil
	case GitSwitchBranchStep:
		return stepEnvelope{Kind: KindGitSwitchBranch, Dir: s.Dir, Branch: s.Branch}, nil
	case GitCommitStep:
		return stepEnvelope{Kind: KindGitCommit, Dir: s.Dir, Files: s.Files, Message: s.Message}, nil
	case CheckpointStep:
		return stepEnvelope{Kind: KindCheckpoint, Label: s.Label}, nil
	case KittyTabStep:
		return stepEnvelope{Kind: KindKittyTab, Binary: s.Binary, Address: s.Socket, Label: s.Title, Args: s.Args, Env: s.Env, Mark: s.Mark, MarkVar: s.MarkVar, Keys: s.Keys, FocusOnly: s.FocusOnly, FocusPrevious: s.FocusPrevious, Group: s.Group, GroupTitle: s.GroupTitle}, nil
	case KittyTabColorStep:
		return stepEnvelope{Kind: KindKittyTabColor, Binary: s.Binary, Address: s.Socket, Keys: s.Vars, Red: s.Red}, nil
	case TerminalLaunchStep:
		return stepEnvelope{
			Kind:   KindTerminalLaunch,
			Binary: s.Binary,
			Args:   s.Args,
			Env:    s.Env,
			Stdin:  s.Stdin,
		}, nil
	case WindowFocusStep:
		return stepEnvelope{Kind: KindWindowFocus, Address: s.Address}, nil
	case WindowsCloseStep:
		return stepEnvelope{Kind: KindWindowsClose, Binary: s.Binary, Class: s.Class, Workspace: s.Workspace, Sockets: s.Sockets, PIDs: s.PIDs}, nil
	case ComposeUpStep:
		return stepEnvelope{
			Kind:       KindComposeUp,
			Project:    s.Project,
			File:       s.File,
			EnvFile:    s.EnvFile,
			ProjectDir: s.ProjectDir,
			Recreate:   s.Recreate,
		}, nil
	case AttachStep:
		return stepEnvelope{
			Kind:        KindAttach,
			Container:   s.Container,
			User:        s.User,
			WorkDir:     s.WorkDir,
			SessionName: s.SessionName,
			Env:         s.Env,
			LiveOnly:    s.LiveOnly,
		}, nil
	case ExecStep:
		return stepEnvelope{
			Kind:      KindExec,
			Container: s.Container,
			User:      s.User,
			WorkDir:   s.WorkDir,
			Env:       s.Env,
			Args:      s.Args,
		}, nil
	case MiseLockStep:
		uid, gid := s.UID, s.GID
		return stepEnvelope{
			Kind:    KindMiseLock,
			Image:   s.Image,
			Dir:     s.Dir,
			UID:     &uid,
			GID:     &gid,
			PassEnv: s.PassEnv,
			Env:     s.Env,
		}, nil
	case WriteBytesStep:
		return stepEnvelope{Kind: KindWriteBytes, Path: s.Path, Data: s.Data, Perm: s.Perm}, nil
	case AnchoredMkdirStep:
		return stepEnvelope{Kind: KindAnchoredMkdir, Root: s.Root, Rel: s.Rel, Perm: s.Perm}, nil
	case AnchoredWriteStep:
		return stepEnvelope{Kind: KindAnchoredWrite, Root: s.Root, Rel: s.Rel, Data: s.Data, Perm: s.Perm}, nil
	case AnchoredRemoveStep:
		return stepEnvelope{Kind: KindAnchoredRemove, Root: s.Root, Rel: s.Rel}, nil
	case AnchoredRmdirStep:
		return stepEnvelope{Kind: KindAnchoredRmdir, Root: s.Root, Rel: s.Rel, IgnoreNotEmpty: s.IgnoreNotEmpty}, nil
	case PrepareClonesStep:
		return stepEnvelope{Kind: KindPrepareClones, Root: s.Root, Rel: s.Rel}, nil
	case PublishRepoStep:
		return stepEnvelope{Kind: KindPublishRepo, Root: s.Root, Rel: s.Rel, Clone: s.Clone, Name: s.Name}, nil
	case GitWorktreeAddStep:
		return stepEnvelope{
			Kind:         KindGitWorktreeAdd,
			RepoDir:      s.RepoDir,
			WorktreeDir:  s.WorktreeDir,
			Branch:       s.Branch,
			CreateBranch: s.CreateBranch,
			StartCommit:  s.StartCommit,
			RecordBase:   s.RecordBase,
		}, nil
	case GitWorktreeRemoveStep:
		return stepEnvelope{Kind: KindGitWorktreeRemove, RepoDir: s.RepoDir, WorktreeDir: s.WorktreeDir, Force: s.Force, Locked: s.Locked}, nil
	case GitWorktreeMarkStep:
		return stepEnvelope{Kind: KindGitWorktreeMark, RepoDir: s.RepoDir, Branch: s.Branch, Mark: s.Worktree}, nil
	case GitWorktreeUnmarkStep:
		return stepEnvelope{Kind: KindGitWorktreeUnmark, RepoDir: s.RepoDir, Branch: s.Branch}, nil
	case GitBranchDeleteStep:
		return stepEnvelope{Kind: KindGitBranchDelete, RepoDir: s.RepoDir, Branch: s.Branch, ExpectedCommit: s.ExpectedCommit}, nil
	case GitLaneIntegrateStep:
		return stepEnvelope{
			Kind:                   KindGitLaneIntegrate,
			RepoDir:                s.RepoDir,
			TargetBranch:           s.TargetBranch,
			ExpectedCommit:         s.ExpectedCommit,
			ExpectedIndexTree:      s.ExpectedIndexTree,
			ExpectedRepoIdentity:   s.ExpectedRepoIdentity,
			ExpectedGitDirIdentity: s.ExpectedGitDirIdentity,
			TreeOID:                s.TreeOID,
			Message:                s.Message,
		}, nil
	case ImagePullStep:
		return stepEnvelope{Kind: KindImagePull, Image: s.Image, Platform: s.Platform}, nil
	case ContainerRemoveStep:
		return stepEnvelope{Kind: KindContainerRemove, Container: s.Container, Volumes: s.Volumes}, nil
	case ComposeServiceUpStep:
		return stepEnvelope{Kind: KindComposeServiceUp, Project: s.Project, File: s.File, EnvFile: s.EnvFile,
			ProjectDir: s.ProjectDir, Name: s.Service, Recreate: s.Recreate}, nil
	case VolumeRemoveStep:
		return stepEnvelope{Kind: KindVolumeRemove, Name: s.Volume, Labels: s.Labels}, nil
	case ContainerStopStep:
		return stepEnvelope{Kind: KindContainerStop, Container: s.Container}, nil
	case NetworkRemoveStep:
		return stepEnvelope{Kind: KindNetworkRemove, Project: s.Project}, nil
	case DiscardDirStep:
		return stepEnvelope{Kind: KindDiscardDir, Root: s.Root, Rel: s.Rel, Name: s.Name, Target: s.Aside}, nil
	case ImageRemoveStep:
		return stepEnvelope{Kind: KindImageRemove, Image: s.Image}, nil
	case AgentInstallStep:
		uid, gid := s.UID, s.GID
		return stepEnvelope{Kind: KindAgentInstall, Image: s.Image, UID: &uid, GID: &gid, Dir: s.Dir,
			MountAt: s.MountAt, ReadOnly: s.ReadOnly, Env: s.Env, Script: s.Script}, nil
	case AgentVersionStep:
		uid, gid := s.UID, s.GID
		return stepEnvelope{Kind: KindAgentVersion, Image: s.Image, UID: &uid, GID: &gid, Dir: s.Dir,
			MountAt: s.MountAt, ReadOnly: s.ReadOnly, Env: s.Env, Args: s.Args, Output: s.Output}, nil
	case AgentAccountSaveStep:
		env := accountEnvelope(KindAgentAccountSave, s.AgentAccountRef)
		env.Session = s.Session
		return env, nil
	case AgentAccountRenameStep:
		env := accountEnvelope(KindAgentAccountRename, s.AgentAccountRef)
		env.NewAccount, env.Print = s.NewAccount, s.Print
		return env, nil
	case AgentAccountActivateStep:
		env := accountEnvelope(KindAgentAccountActivate, s.AgentAccountRef)
		env.Print, env.Session = s.Print, s.Session
		return env, nil
	case AgentAccountSignOutStep:
		env := accountEnvelope(KindAgentAccountSignOut, s.AgentAccountRef)
		env.Session = s.Session
		return env, nil
	case AgentAccountLabelStep:
		env := accountEnvelope(KindAgentAccountLabel, s.AgentAccountRef)
		env.Print = s.Print
		return env, nil
	default:
		return stepEnvelope{}, fmt.Errorf("tipo de paso no soportado: %T", step)
	}
}

func fromEnvelope(env stepEnvelope) (Step, error) {
	account := AgentAccountRef{Root: env.Root, Identity: env.Identity, Agent: env.Agent, Account: env.Account}
	switch env.Kind {
	case KindMkdir:
		return MkdirStep{Path: env.Path, Perm: env.Perm, Exclusive: env.Exclusive}, nil
	case KindWriteFile:
		return WriteFileStep{Path: env.Path, Content: env.Content, Perm: env.Perm, Atomic: env.Atomic, IfMissing: env.IfMissing}, nil
	case KindSymlink:
		return SymlinkStep{Target: env.Target, Link: env.Link, Replace: env.Replace}, nil
	case KindRemove:
		return RemoveStep{Path: env.Path, Recursive: env.Recursive}, nil
	case KindRename:
		return RenameStep{From: env.From, To: env.To}, nil
	case KindAgentStart:
		return AgentStartStep{SocketPath: env.SocketPath, LifetimeSeconds: env.LifetimeSeconds}, nil
	case KindAgentAddKey:
		return AgentAddKeyStep{SocketPath: env.SocketPath, KeyPath: env.KeyPath}, nil
	case KindAgentStop:
		return AgentStopStep{SocketPath: env.SocketPath, ByPID: env.ByPID}, nil
	case KindAgentReady:
		return AgentReadyStep{SocketPath: env.SocketPath}, nil
	case KindAgentLink:
		return AgentLinkStep{Dir: env.Dir, Prefer: env.Prefer, Exclude: env.Exclude}, nil
	case KindGitInit:
		return GitInitStep{Dir: env.Dir}, nil
	case KindGitClone:
		return GitCloneStep{URL: env.URL, Dir: env.Dir, Env: env.Env}, nil
	case KindGitSwitchBranch:
		return GitSwitchBranchStep{Dir: env.Dir, Branch: env.Branch}, nil
	case KindGitCommit:
		return GitCommitStep{Dir: env.Dir, Files: env.Files, Message: env.Message}, nil
	case KindCheckpoint:
		return CheckpointStep{Label: env.Label}, nil
	case KindKittyTab:
		return KittyTabStep{Binary: env.Binary, Socket: env.Address, Title: env.Label, Args: env.Args, Env: env.Env, Mark: env.Mark, MarkVar: env.MarkVar, Keys: env.Keys, FocusOnly: env.FocusOnly, FocusPrevious: env.FocusPrevious, Group: env.Group, GroupTitle: env.GroupTitle}, nil
	case KindKittyTabColor:
		return KittyTabColorStep{Binary: env.Binary, Socket: env.Address, Vars: env.Keys, Red: env.Red}, nil
	case KindTerminalLaunch:
		return TerminalLaunchStep{
			Binary: env.Binary,
			Args:   env.Args,
			Env:    env.Env,
			Stdin:  env.Stdin,
		}, nil
	case KindWindowFocus:
		return WindowFocusStep{Address: env.Address}, nil
	case KindWindowsClose:
		return WindowsCloseStep{Binary: env.Binary, Class: env.Class, Workspace: env.Workspace, Sockets: env.Sockets, PIDs: env.PIDs}, nil
	case KindComposeUp:
		return ComposeUpStep{
			Project:    env.Project,
			File:       env.File,
			EnvFile:    env.EnvFile,
			ProjectDir: env.ProjectDir,
			Recreate:   env.Recreate,
		}, nil
	case KindAttach:
		return AttachStep{
			Container:   env.Container,
			User:        env.User,
			WorkDir:     env.WorkDir,
			SessionName: env.SessionName,
			Env:         env.Env,
			LiveOnly:    env.LiveOnly,
		}, nil
	case KindExec:
		return ExecStep{
			Container: env.Container,
			User:      env.User,
			WorkDir:   env.WorkDir,
			Env:       env.Env,
			Args:      env.Args,
		}, nil
	case KindMiseLock:
		if env.UID == nil || env.GID == nil {
			return nil, fmt.Errorf("el paso %s necesita uid y gid", KindMiseLock)
		}
		return MiseLockStep{
			Image:   env.Image,
			Dir:     env.Dir,
			UID:     *env.UID,
			GID:     *env.GID,
			PassEnv: env.PassEnv,
			Env:     env.Env,
		}, nil
	case KindWriteBytes:
		data := env.Data
		if data == nil {
			data = []byte{}
		}
		return WriteBytesStep{Path: env.Path, Data: data, Perm: env.Perm}, nil
	case KindAnchoredMkdir:
		return AnchoredMkdirStep{Root: env.Root, Rel: env.Rel, Perm: env.Perm}, nil
	case KindAnchoredWrite:
		data := env.Data
		if data == nil {
			data = []byte{}
		}
		return AnchoredWriteStep{Root: env.Root, Rel: env.Rel, Data: data, Perm: env.Perm}, nil
	case KindAnchoredRemove:
		return AnchoredRemoveStep{Root: env.Root, Rel: env.Rel}, nil
	case KindAnchoredRmdir:
		return AnchoredRmdirStep{Root: env.Root, Rel: env.Rel, IgnoreNotEmpty: env.IgnoreNotEmpty}, nil
	case KindPrepareClones:
		return PrepareClonesStep{Root: env.Root, Rel: env.Rel}, nil
	case KindPublishRepo:
		return PublishRepoStep{Root: env.Root, Rel: env.Rel, Clone: env.Clone, Name: env.Name}, nil
	case KindGitWorktreeAdd:
		return GitWorktreeAddStep{
			RepoDir:      env.RepoDir,
			WorktreeDir:  env.WorktreeDir,
			Branch:       env.Branch,
			CreateBranch: env.CreateBranch,
			StartCommit:  env.StartCommit,
			RecordBase:   env.RecordBase,
		}, nil
	case KindGitWorktreeRemove:
		return GitWorktreeRemoveStep{RepoDir: env.RepoDir, WorktreeDir: env.WorktreeDir, Force: env.Force, Locked: env.Locked}, nil
	case KindGitWorktreeMark:
		return GitWorktreeMarkStep{RepoDir: env.RepoDir, Branch: env.Branch, Worktree: env.Mark}, nil
	case KindGitWorktreeUnmark:
		return GitWorktreeUnmarkStep{RepoDir: env.RepoDir, Branch: env.Branch}, nil
	case KindGitBranchDelete:
		return GitBranchDeleteStep{RepoDir: env.RepoDir, Branch: env.Branch, ExpectedCommit: env.ExpectedCommit}, nil
	case KindGitLaneIntegrate:
		return GitLaneIntegrateStep{
			RepoDir:                env.RepoDir,
			TargetBranch:           env.TargetBranch,
			ExpectedCommit:         env.ExpectedCommit,
			ExpectedIndexTree:      env.ExpectedIndexTree,
			ExpectedRepoIdentity:   env.ExpectedRepoIdentity,
			ExpectedGitDirIdentity: env.ExpectedGitDirIdentity,
			TreeOID:                env.TreeOID,
			Message:                env.Message,
		}, nil
	case KindImagePull:
		return ImagePullStep{Image: env.Image, Platform: env.Platform}, nil
	case KindContainerRemove:
		return ContainerRemoveStep{Container: env.Container, Volumes: env.Volumes}, nil
	case KindComposeServiceUp:
		return ComposeServiceUpStep{Project: env.Project, File: env.File, EnvFile: env.EnvFile,
			ProjectDir: env.ProjectDir, Service: env.Name, Recreate: env.Recreate}, nil
	case KindVolumeRemove:
		return VolumeRemoveStep{Volume: env.Name, Labels: env.Labels}, nil
	case KindContainerStop:
		return ContainerStopStep{Container: env.Container}, nil
	case KindNetworkRemove:
		return NetworkRemoveStep{Project: env.Project}, nil
	case KindDiscardDir:
		return DiscardDirStep{Root: env.Root, Rel: env.Rel, Name: env.Name, Aside: env.Target}, nil
	case KindImageRemove:
		return ImageRemoveStep{Image: env.Image}, nil
	case KindAgentInstall, KindAgentVersion:
		if env.UID == nil || env.GID == nil {
			return nil, fmt.Errorf("el paso %s necesita uid y gid", env.Kind)
		}
		if env.Kind == KindAgentInstall {
			return AgentInstallStep{Image: env.Image, UID: *env.UID, GID: *env.GID, Dir: env.Dir,
				MountAt: env.MountAt, ReadOnly: env.ReadOnly, Env: env.Env, Script: env.Script}, nil
		}
		return AgentVersionStep{Image: env.Image, UID: *env.UID, GID: *env.GID, Dir: env.Dir,
			MountAt: env.MountAt, ReadOnly: env.ReadOnly, Env: env.Env, Args: env.Args, Output: env.Output}, nil
	case KindAgentAccountSave:
		return AgentAccountSaveStep{AgentAccountRef: account, Session: env.Session}, nil
	case KindAgentAccountRename:
		return AgentAccountRenameStep{AgentAccountRef: account, NewAccount: env.NewAccount, Print: env.Print}, nil
	case KindAgentAccountActivate:
		return AgentAccountActivateStep{AgentAccountRef: account, Print: env.Print, Session: env.Session}, nil
	case KindAgentAccountSignOut:
		return AgentAccountSignOutStep{AgentAccountRef: account, Session: env.Session}, nil
	case KindAgentAccountLabel:
		return AgentAccountLabelStep{AgentAccountRef: account, Print: env.Print}, nil
	default:
		return nil, fmt.Errorf("tipo de paso desconocido: %q", env.Kind)
	}
}
