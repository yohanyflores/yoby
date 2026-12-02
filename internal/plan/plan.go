package plan

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

// StepKind identifica el tipo de paso al serializar y deserializar un plan.
type StepKind string

const (
	KindMkdir           StepKind = "mkdir"
	KindWriteFile       StepKind = "write_file"
	KindSymlink         StepKind = "symlink"
	KindRemove          StepKind = "remove"
	KindAgentStart      StepKind = "agent_start"
	KindAgentAddKey     StepKind = "agent_add_key"
	KindAgentStop       StepKind = "agent_stop"
	KindGitInit         StepKind = "git_init"
	KindGitClone        StepKind = "git_clone"
	KindGitSwitchBranch StepKind = "git_switch_branch"
	KindGitCommit       StepKind = "git_commit"
	KindCheckpoint      StepKind = "checkpoint"
	KindRuntimeInstall  StepKind = "runtime_install"
	KindDevcontainerUp  StepKind = "devcontainer_up"
	KindAttach          StepKind = "attach"
	KindTerminalLaunch  StepKind = "terminal_launch"

	// Motor con Docker Compose (ADR-0013).
	KindComposeUp       StepKind = "compose_up"
	KindContainerRemove StepKind = "container_remove"
	KindImageRemove     StepKind = "image_remove"
	KindContainerAttach StepKind = "container_attach"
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

// MkdirStep crea un directorio (y sus padres necesarios) con permisos opcionales.
type MkdirStep struct {
	Path string      `json:"path"`
	Perm fs.FileMode `json:"perm,omitempty"`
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
}

func (s WriteFileStep) Kind() StepKind   { return KindWriteFile }
func (s WriteFileStep) Describe() string { return fmt.Sprintf("write_file %s", s.Path) }
func (s WriteFileStep) isStep()          {}

// SymlinkStep crea un enlace simbólico en Link apuntando a Target.
type SymlinkStep struct {
	Target string `json:"target"`
	Link   string `json:"link"`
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

// AgentStartStep inicia un ssh-agent dedicado escuchando en SocketPath con tiempo de vida.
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

// AgentStopStep detiene el agente iniciado por el ejecutor en SocketPath y borra
// el socket y (si se indica) su enlace simbólico. Nunca guarda el PID en el plan.
type AgentStopStep struct {
	SocketPath string `json:"socket_path"`
	LinkPath   string `json:"link_path,omitempty"`
}

func (s AgentStopStep) Kind() StepKind   { return KindAgentStop }
func (s AgentStopStep) Describe() string { return fmt.Sprintf("agent_stop %s", s.SocketPath) }
func (s AgentStopStep) isStep()          {}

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

// RuntimeInstallStep descarga a CacheFile, verifica Checksum, extrae en una carpeta
// temporal dentro del padre de DestDir, renombra a DestDir y comprueba la versión.
type RuntimeInstallStep struct {
	Name            string   `json:"name,omitempty"`
	URL             string   `json:"url"`
	Checksum        string   `json:"checksum"`
	CacheFile       string   `json:"cache_file"`
	DestDir         string   `json:"dest_dir"`
	StripComponents int      `json:"strip_components,omitempty"`
	VerifyCmd       []string `json:"verify_cmd,omitempty"`
	ExpectedVersion string   `json:"expected_version,omitempty"`
}

func (s RuntimeInstallStep) Kind() StepKind { return KindRuntimeInstall }
func (s RuntimeInstallStep) Describe() string {
	if s.Name != "" {
		return fmt.Sprintf("runtime_install %s -> %s", s.Name, s.DestDir)
	}
	return fmt.Sprintf("runtime_install %s", s.DestDir)
}
func (s RuntimeInstallStep) isStep() {}

// DevcontainerUpStep ejecuta el CLI de devcontainer fijado para levantar el contenedor
// del workspace usando únicamente la configuración generada en WorkspaceFolder.
type DevcontainerUpStep struct {
	NodeBin         string            `json:"node_bin"`
	CLIScript       string            `json:"cli_script"`
	WorkspaceFolder string            `json:"workspace_folder"`
	OverrideConfig  string            `json:"override_config"`
	IDLabels        map[string]string `json:"id_labels"`
	Recreate        bool              `json:"recreate,omitempty"`
}

func (s DevcontainerUpStep) Kind() StepKind { return KindDevcontainerUp }
func (s DevcontainerUpStep) Describe() string {
	return fmt.Sprintf("devcontainer_up %s", s.WorkspaceFolder)
}
func (s DevcontainerUpStep) isStep() {}

// AttachStep conecta la terminal interactiva actual a la sesión de zellij del workspace
// mediante devcontainer exec.
type AttachStep struct {
	NodeBin         string            `json:"node_bin"`
	CLIScript       string            `json:"cli_script"`
	WorkspaceFolder string            `json:"workspace_folder"`
	OverrideConfig  string            `json:"override_config"`
	IDLabels        map[string]string `json:"id_labels"`
	SessionName     string            `json:"session_name"`
}

func (s AttachStep) Kind() StepKind { return KindAttach }
func (s AttachStep) Describe() string {
	return fmt.Sprintf("attach %s", s.SessionName)
}
func (s AttachStep) isStep() {}

// TerminalLaunchStep lanza una ventana independiente de terminal gráfica con su
// binario, argumentos y variables de entorno adicionales.
type TerminalLaunchStep struct {
	Binary string            `json:"binary"`
	Args   []string          `json:"args,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
}

func (s TerminalLaunchStep) Kind() StepKind { return KindTerminalLaunch }
func (s TerminalLaunchStep) Describe() string {
	return fmt.Sprintf("terminal_launch %s", s.Binary)
}
func (s TerminalLaunchStep) isStep() {}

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

// ContainerRemoveStep elimina un contenedor, en marcha o detenido. No tiene deshacer.
type ContainerRemoveStep struct {
	Container string `json:"container"`
}

func (s ContainerRemoveStep) Kind() StepKind { return KindContainerRemove }
func (s ContainerRemoveStep) Describe() string {
	return fmt.Sprintf("container_remove %s", s.Container)
}
func (s ContainerRemoveStep) isStep() {}

// ImageRemoveStep quita la referencia ImageRef sin forzar, solo si todavía
// apunta a uno de ImageIDs (los IDs observados al planificar en los
// contenedores que la usaban). Si fue reasignada, o si otro contenedor usa la
// imagen, no borra nada y lo deja como aviso.
type ImageRemoveStep struct {
	ImageRef string   `json:"image_ref"`
	ImageIDs []string `json:"image_ids"`
}

func (s ImageRemoveStep) Kind() StepKind   { return KindImageRemove }
func (s ImageRemoveStep) Describe() string { return fmt.Sprintf("image_remove %s", s.ImageRef) }
func (s ImageRemoveStep) isStep()          {}

// ContainerAttachStep conecta la terminal interactiva actual a la sesión de
// zellij del workspace con `docker exec`, como User y en WorkDir.
type ContainerAttachStep struct {
	Container   string `json:"container"`
	User        string `json:"user"`
	WorkDir     string `json:"work_dir,omitempty"`
	SessionName string `json:"session_name"`
}

func (s ContainerAttachStep) Kind() StepKind { return KindContainerAttach }
func (s ContainerAttachStep) Describe() string {
	return fmt.Sprintf("container_attach %s (%s)", s.SessionName, s.Container)
}
func (s ContainerAttachStep) isStep() {}

type stepEnvelope struct {
	Kind            StepKind          `json:"kind"`
	Path            string            `json:"path,omitempty"`
	Content         string            `json:"content,omitempty"`
	Perm            fs.FileMode       `json:"perm,omitempty"`
	Atomic          bool              `json:"atomic,omitempty"`
	Target          string            `json:"target,omitempty"`
	Link            string            `json:"link,omitempty"`
	Recursive       bool              `json:"recursive,omitempty"`
	SocketPath      string            `json:"socket_path,omitempty"`
	LifetimeSeconds int               `json:"lifetime_seconds,omitempty"`
	KeyPath         string            `json:"key_path,omitempty"`
	LinkPath        string            `json:"link_path,omitempty"`
	Dir             string            `json:"dir,omitempty"`
	URL             string            `json:"url,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	Branch          string            `json:"branch,omitempty"`
	Files           []string          `json:"files,omitempty"`
	Message         string            `json:"message,omitempty"`
	Label           string            `json:"label,omitempty"`
	Name            string            `json:"name,omitempty"`
	Checksum        string            `json:"checksum,omitempty"`
	CacheFile       string            `json:"cache_file,omitempty"`
	DestDir         string            `json:"dest_dir,omitempty"`
	StripComponents int               `json:"strip_components,omitempty"`
	VerifyCmd       []string          `json:"verify_cmd,omitempty"`
	ExpectedVersion string            `json:"expected_version,omitempty"`
	NodeBin         string            `json:"node_bin,omitempty"`
	CLIScript       string            `json:"cli_script,omitempty"`
	WorkspaceFolder string            `json:"workspace_folder,omitempty"`
	OverrideConfig  string            `json:"override_config,omitempty"`
	IDLabels        map[string]string `json:"id_labels,omitempty"`
	Recreate        bool              `json:"recreate,omitempty"`
	SessionName     string            `json:"session_name,omitempty"`
	Binary          string            `json:"binary,omitempty"`
	Args            []string          `json:"args,omitempty"`
	Project         string            `json:"project,omitempty"`
	File            string            `json:"file,omitempty"`
	EnvFile         string            `json:"env_file,omitempty"`
	ProjectDir      string            `json:"project_dir,omitempty"`
	Container       string            `json:"container,omitempty"`
	ImageRef        string            `json:"image_ref,omitempty"`
	ImageIDs        []string          `json:"image_ids,omitempty"`
	User            string            `json:"user,omitempty"`
	WorkDir         string            `json:"work_dir,omitempty"`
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
		return stepEnvelope{Kind: KindMkdir, Path: s.Path, Perm: s.Perm}, nil
	case WriteFileStep:
		return stepEnvelope{Kind: KindWriteFile, Path: s.Path, Content: s.Content, Perm: s.Perm, Atomic: s.Atomic}, nil
	case SymlinkStep:
		return stepEnvelope{Kind: KindSymlink, Target: s.Target, Link: s.Link}, nil
	case RemoveStep:
		return stepEnvelope{Kind: KindRemove, Path: s.Path, Recursive: s.Recursive}, nil
	case AgentStartStep:
		return stepEnvelope{Kind: KindAgentStart, SocketPath: s.SocketPath, LifetimeSeconds: s.LifetimeSeconds}, nil
	case AgentAddKeyStep:
		return stepEnvelope{Kind: KindAgentAddKey, SocketPath: s.SocketPath, KeyPath: s.KeyPath}, nil
	case AgentStopStep:
		return stepEnvelope{Kind: KindAgentStop, SocketPath: s.SocketPath, LinkPath: s.LinkPath}, nil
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
	case RuntimeInstallStep:
		return stepEnvelope{
			Kind:            KindRuntimeInstall,
			Name:            s.Name,
			URL:             s.URL,
			Checksum:        s.Checksum,
			CacheFile:       s.CacheFile,
			DestDir:         s.DestDir,
			StripComponents: s.StripComponents,
			VerifyCmd:       s.VerifyCmd,
			ExpectedVersion: s.ExpectedVersion,
		}, nil
	case DevcontainerUpStep:
		return stepEnvelope{
			Kind:            KindDevcontainerUp,
			NodeBin:         s.NodeBin,
			CLIScript:       s.CLIScript,
			WorkspaceFolder: s.WorkspaceFolder,
			OverrideConfig:  s.OverrideConfig,
			IDLabels:        s.IDLabels,
			Recreate:        s.Recreate,
		}, nil
	case AttachStep:
		return stepEnvelope{
			Kind:            KindAttach,
			NodeBin:         s.NodeBin,
			CLIScript:       s.CLIScript,
			WorkspaceFolder: s.WorkspaceFolder,
			OverrideConfig:  s.OverrideConfig,
			IDLabels:        s.IDLabels,
			SessionName:     s.SessionName,
		}, nil
	case TerminalLaunchStep:
		return stepEnvelope{
			Kind:   KindTerminalLaunch,
			Binary: s.Binary,
			Args:   s.Args,
			Env:    s.Env,
		}, nil
	case ComposeUpStep:
		return stepEnvelope{
			Kind:       KindComposeUp,
			Project:    s.Project,
			File:       s.File,
			EnvFile:    s.EnvFile,
			ProjectDir: s.ProjectDir,
			Recreate:   s.Recreate,
		}, nil
	case ContainerRemoveStep:
		return stepEnvelope{Kind: KindContainerRemove, Container: s.Container}, nil
	case ImageRemoveStep:
		return stepEnvelope{Kind: KindImageRemove, ImageRef: s.ImageRef, ImageIDs: s.ImageIDs}, nil
	case ContainerAttachStep:
		return stepEnvelope{
			Kind:        KindContainerAttach,
			Container:   s.Container,
			User:        s.User,
			WorkDir:     s.WorkDir,
			SessionName: s.SessionName,
		}, nil
	default:
		return stepEnvelope{}, fmt.Errorf("tipo de paso no soportado: %T", step)
	}
}

func fromEnvelope(env stepEnvelope) (Step, error) {
	switch env.Kind {
	case KindMkdir:
		return MkdirStep{Path: env.Path, Perm: env.Perm}, nil
	case KindWriteFile:
		return WriteFileStep{Path: env.Path, Content: env.Content, Perm: env.Perm, Atomic: env.Atomic}, nil
	case KindSymlink:
		return SymlinkStep{Target: env.Target, Link: env.Link}, nil
	case KindRemove:
		return RemoveStep{Path: env.Path, Recursive: env.Recursive}, nil
	case KindAgentStart:
		return AgentStartStep{SocketPath: env.SocketPath, LifetimeSeconds: env.LifetimeSeconds}, nil
	case KindAgentAddKey:
		return AgentAddKeyStep{SocketPath: env.SocketPath, KeyPath: env.KeyPath}, nil
	case KindAgentStop:
		return AgentStopStep{SocketPath: env.SocketPath, LinkPath: env.LinkPath}, nil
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
	case KindRuntimeInstall:
		return RuntimeInstallStep{
			Name:            env.Name,
			URL:             env.URL,
			Checksum:        env.Checksum,
			CacheFile:       env.CacheFile,
			DestDir:         env.DestDir,
			StripComponents: env.StripComponents,
			VerifyCmd:       env.VerifyCmd,
			ExpectedVersion: env.ExpectedVersion,
		}, nil
	case KindDevcontainerUp:
		return DevcontainerUpStep{
			NodeBin:         env.NodeBin,
			CLIScript:       env.CLIScript,
			WorkspaceFolder: env.WorkspaceFolder,
			OverrideConfig:  env.OverrideConfig,
			IDLabels:        env.IDLabels,
			Recreate:        env.Recreate,
		}, nil
	case KindAttach:
		return AttachStep{
			NodeBin:         env.NodeBin,
			CLIScript:       env.CLIScript,
			WorkspaceFolder: env.WorkspaceFolder,
			OverrideConfig:  env.OverrideConfig,
			IDLabels:        env.IDLabels,
			SessionName:     env.SessionName,
		}, nil
	case KindTerminalLaunch:
		return TerminalLaunchStep{
			Binary: env.Binary,
			Args:   env.Args,
			Env:    env.Env,
		}, nil
	case KindComposeUp:
		return ComposeUpStep{
			Project:    env.Project,
			File:       env.File,
			EnvFile:    env.EnvFile,
			ProjectDir: env.ProjectDir,
			Recreate:   env.Recreate,
		}, nil
	case KindContainerRemove:
		return ContainerRemoveStep{Container: env.Container}, nil
	case KindImageRemove:
		return ImageRemoveStep{ImageRef: env.ImageRef, ImageIDs: env.ImageIDs}, nil
	case KindContainerAttach:
		return ContainerAttachStep{
			Container:   env.Container,
			User:        env.User,
			WorkDir:     env.WorkDir,
			SessionName: env.SessionName,
		}, nil
	default:
		return nil, fmt.Errorf("tipo de paso desconocido: %q", env.Kind)
	}
}
