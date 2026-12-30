package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

const (
	// LabelComposeProject es la etiqueta que pone compose con el nombre del
	// proyecto. El contenedor de un workspace es el de su proyecto (ADR-0013).
	LabelComposeProject = "com.docker.compose.project"
	LabelComposeService = "com.docker.compose.service"

	// ComposeService es el servicio de la experiencia en el proyecto de compose.
	ComposeService           = "workspace"
	ContainerRepositoriesDir = "/workspace/repositories"
	ContainerLanesDir        = "/workspace/lanes"
	ContainerWorktreesDir    = "/workspace/worktrees"

	// HealthHealthy es el estado del healthcheck de un contenedor listo.
	HealthHealthy = "healthy"

	// ReadyMarker es la marca que crea el entrypoint de la imagen al terminar
	// de ajustar el usuario; el healthcheck comprueba que exista (ADR-0013).
	ReadyMarker = "/run/yoby/ready"
)

// ComposeProjectName devuelve el nombre del proyecto de compose de un
// workspace: `yoby-<UID del usuario del target>-<ws>`.
func ComposeProjectName(ownerUID int, wsID catalog.ID) string {
	return fmt.Sprintf("yoby-%d-%s", ownerUID, wsID)
}

// ComposeFile es el nombre en .yoby/ del archivo de compose del contenedor del
// workspace.
const ComposeFile = "compose.json"

// ComposeFilePath devuelve la ruta de `.yoby/compose.json` de un workspace.
func ComposeFilePath(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", ComposeFile)
}

// ComposeEnvPath devuelve la ruta de `.yoby/compose.env`, el archivo de entorno
// vacío que yoby pasa a compose para que no cargue un `.env` implícito.
func ComposeEnvPath(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", "compose.env")
}

// ContainerWorkDir es la carpeta de trabajo de la sesión: el repositorio
// principal o, sin repositorios, `/workspace/repositories`.
func ContainerWorkDir(project catalog.Project) string {
	if repos := project.Repositories(); len(repos) > 0 {
		return ContainerRepositoriesDir + "/" + repos[0].Name()
	}
	return ContainerRepositoriesDir
}

// ComposeConfigInput agrupa los datos puros para generar `.yoby/compose.json`.
type ComposeConfigInput struct {
	WorkspaceID  catalog.ID
	Project      catalog.Project
	RootDir      string
	WorkspaceDir string
	// Identity es el perfil del workspace, e IdentityDir su carpeta
	// (user/identities/<perfil>/), que el contenedor monta con escritura.
	Identity    catalog.ID
	IdentityDir string
	// AgentDir es la carpeta del agente SSH del perfil (user/ssh-agents/<perfil>/),
	// fuera de IdentityDir y montada en solo lectura (ADR-0022).
	AgentDir string
	ImageRef string
	OwnerUID int
	OwnerGID int
	// Persist son las carpetas persistentes del perfil, cada una montada con
	// escritura en su ruta del home (ADR-0026).
	Persist []catalog.PersistDir
}

type composeFile struct {
	Services map[string]composeService `json:"services"`
}

type composeService struct {
	Image       string             `json:"image,omitempty"`
	PullPolicy  string             `json:"pull_policy"`
	Init        bool               `json:"init"`
	Hostname    string             `json:"hostname"`
	Restart     string             `json:"restart"`
	Environment map[string]string  `json:"environment"`
	Volumes     []composeVolume    `json:"volumes"`
	Labels      map[string]string  `json:"labels"`
	Healthcheck composeHealthcheck `json:"healthcheck"`
}

type composeVolume struct {
	Type     string      `json:"type"`
	Source   string      `json:"source"`
	Target   string      `json:"target"`
	ReadOnly bool        `json:"read_only,omitempty"`
	Bind     composeBind `json:"bind"`
}

type composeBind struct {
	CreateHostPath bool `json:"create_host_path"`
}

type composeHealthcheck struct {
	Test          []string `json:"test"`
	Interval      string   `json:"interval"`
	Timeout       string   `json:"timeout"`
	Retries       int      `json:"retries"`
	StartPeriod   string   `json:"start_period"`
	StartInterval string   `json:"start_interval"`
}

// composeLiteral escapa `$` como `$$` para que compose no interpole el valor.
func composeLiteral(s string) string {
	return strings.ReplaceAll(s, "$", "$$")
}

// RenderComposeJSON genera el contenido de `.yoby/compose.json` y el SHA-256 de
// la configuración, calculado sin la referencia de imagen ni `yoby.config`. Cada
// valor de texto va escapado para que compose lo use literal.
func RenderComposeJSON(in ComposeConfigInput) (content string, configHash string, err error) {
	content, configHash, _, err = renderComposeJSON(in, "")
	return content, configHash, err
}

func renderComposeJSON(in ComposeConfigInput, legacyImageRef string) (content, configHash, legacyHash string, err error) {
	imageRef := in.ImageRef
	if imageRef == "" {
		imageRef = experience.LocalImageRef
	}
	bind := func(source, target string) composeVolume {
		return composeVolume{
			Type:   "bind",
			Source: composeLiteral(source),
			Target: composeLiteral(target),
			Bind:   composeBind{CreateHostPath: false},
		}
	}
	readOnly := func(source, target string) composeVolume {
		v := bind(source, target)
		v.ReadOnly = true
		return v
	}
	profile := in.Identity.String()
	labels := map[string]string{}
	for k, v := range ContainerIDLabels(in.WorkspaceID, in.Project.ID(), in.OwnerUID) {
		labels[k] = composeLiteral(v)
	}
	svc := composeService{
		Image:      composeLiteral(imageRef),
		PullPolicy: "never",
		Init:       true,
		Hostname:   composeLiteral(in.WorkspaceID.String()),
		Restart:    "no",
		Environment: map[string]string{
			"YOBY_UID":      strconv.Itoa(in.OwnerUID),
			"YOBY_GID":      strconv.Itoa(in.OwnerGID),
			"SSH_AUTH_SOCK": "/run/yoby/agent/agent.sock",
			"HISTFILE":      "/persistent/state/bash_history",
			// El envoltorio de cada agente arma con él la carpeta de su sesión (ADR-0015).
			agent.IdentityEnv: composeLiteral(profile),
			// Mise ignora la configuración y las tareas de los repositorios,
			// también en las lanes y los worktrees. Pisa el ENV de la imagen,
			// para no exigir una experiencia nueva (ADR-0046).
			"MISE_IGNORED_CONFIG_PATHS": experience.MiseIgnoredPaths,
			"MISE_TASK_DISABLE_PATHS":   experience.MiseIgnoredPaths,
		},
		Volumes: []composeVolume{
			bind(filepath.Join(in.WorkspaceDir, "repositories"), ContainerRepositoriesDir),
			bind(filepath.Join(in.WorkspaceDir, "lanes"), ContainerLanesDir),
			bind(filepath.Join(in.WorkspaceDir, "worktrees"), ContainerWorktreesDir),
			bind(filepath.Join(in.WorkspaceDir, "inbox"), "/workspace/inbox"),
			bind(filepath.Join(in.WorkspaceDir, "sandbox"), "/workspace/sandbox"),
			bind(filepath.Join(in.WorkspaceDir, "state"), "/persistent/state"),
			// El agente SSH del perfil, en solo lectura: el contenedor usa el
			// socket pero no reemplaza nada en la carpeta (ADR-0022).
			readOnly(in.AgentDir, "/run/yoby/agent"),
			// La identidad de git, en solo lectura y siempre, para que su
			// contenido no cambie el hash (ADR-0027).
			readOnly(GitIdentityDir(in.WorkspaceDir), ContainerGitIdentityDir),
			// Las claves de los servidores Git, igual: en solo lectura y
			// siempre (ADR-0035).
			readOnly(SSHDir(in.WorkspaceDir), ContainerSSHConfigDir),
			// Capas de mise (ADR-0014): las instalaciones, compartidas y
			// escribibles; el proyecto y el workspace, y el perfil, en solo lectura.
			bind(MiseDataDir(in.RootDir), ContainerMiseDataDir),
			readOnly(ProjectMiseDir(in.WorkspaceDir), ContainerProjectMiseDir),
			readOnly(ProfileDir(in.RootDir), ContainerProfileMiseDir),
			// Agentes de código (ADR-0015): las instalaciones, en solo lectura y en
			// la misma ruta en la que se instalan; la sesión, por perfil.
			readOnly(agent.NewLayout(in.RootDir).Dir, agent.ContainerAgentsDir),
			bind(in.IdentityDir, path.Join(agent.ContainerIdentitiesDir, profile)),
		},
		Labels: labels,
		Healthcheck: composeHealthcheck{
			Test:          []string{"CMD", "test", "-f", ReadyMarker},
			Interval:      "30s",
			Timeout:       "5s",
			Retries:       3,
			StartPeriod:   "60s",
			StartInterval: "1s",
		},
	}

	// Las carpetas persistentes, ordenadas por ruta para que el hash no
	// dependa del orden de la declaración (ADR-0026).
	for _, d := range sortedPersist(in.Persist) {
		svc.Volumes = append(svc.Volumes, bind(PersistSource(in.RootDir, in.WorkspaceDir, in.Identity, d), d.ContainerPath()))
	}

	hashConfig := svc
	hashConfig.Image = ""
	configHash, err = composeConfigHash(hashConfig)
	if err != nil {
		return "", "", "", err
	}
	if legacyImageRef != "" {
		hashConfig.Image = composeLiteral(legacyImageRef)
		legacyHash, err = composeConfigHash(hashConfig)
		if err != nil {
			return "", "", "", err
		}
	}

	svc.Labels[LabelConfig] = configHash
	pretty, err := json.MarshalIndent(composeFile{Services: map[string]composeService{ComposeService: svc}}, "", "  ")
	if err != nil {
		return "", "", "", fmt.Errorf("serializar compose.json: %w", err)
	}
	return string(pretty) + "\n", configHash, legacyHash, nil
}

func composeConfigHash(service composeService) (string, error) {
	base, err := json.Marshal(composeFile{Services: map[string]composeService{ComposeService: service}})
	if err != nil {
		return "", fmt.Errorf("serializar configuración de compose: %w", err)
	}
	sum := sha256.Sum256(base)
	return hex.EncodeToString(sum[:]), nil
}

// Container es lo que el núcleo necesita saber de un contenedor encontrado
// por las etiquetas de identidad del workspace.
type Container struct {
	ID      string
	ImageID string
	Labels  map[string]string
	Running bool
	Health  string
}

// ProjectContainerLabels devuelve las etiquetas que identifican los
// contenedores del proyecto de compose de un workspace: las de yoby y la del
// proyecto. yoby solo mira esos contenedores (ADR-0013).
func ProjectContainerLabels(wsID, projID catalog.ID, ownerUID int) map[string]string {
	labels := ContainerIDLabels(wsID, projID, ownerUID)
	labels[LabelComposeProject] = ComposeProjectName(ownerUID, wsID)
	return labels
}

// ReadyContainer elige el contenedor listo para conectarse: del proyecto, en
// marcha y con el healthcheck en `healthy`.
func ReadyContainer(containers []Container, project string) (Container, bool) {
	for _, c := range containers {
		if c.Labels[LabelComposeProject] == project && c.Running && c.Health == HealthHealthy {
			return c, true
		}
	}
	return Container{}, false
}

// IsStale indica si el contenedor se creó con otra imagen de experiencia o con
// una configuración distinta de la recién generada (ADR-0013).
func IsStale(c Container, imageID, configHash, legacyHash string) bool {
	observed := c.Labels[LabelConfig]
	return c.ImageID != imageID || (observed != configHash && (legacyHash == "" || observed != legacyHash))
}

// OpenPlanInput agrupa las entradas resueltas y observadas para armar el plan
// del target de `yoby open`.
type OpenPlanInput struct {
	Workspace      catalog.Workspace
	Project        catalog.Project
	Target         target.Resolved
	Observation    OpenObservation
	OwnerUID       int
	OwnerGID       int
	ImageRef       string
	LegacyImageRef string
	Recreate       bool
	// Origins, CloneNonce y CloneEnv: ver CreatePlanInput.
	Origins    map[string]string
	CloneNonce string
	CloneEnv   map[string]string
	// Mise es la capa efectiva del proyecto que se publica; nil publica el
	// TOML manual tal cual (ManualProjectMise).
	Mise *ProjectMise
	// Persist son las carpetas persistentes del perfil (ADR-0026) y
	// GitIdentity, la identidad de git del workspace (ADR-0027). Las dos fases
	// de open reciben las mismas.
	Persist     []catalog.PersistDir
	GitIdentity GitIdentity
	// KnownHosts es el contenido de ssh/known_hosts (RenderKnownHosts). nil no
	// toca ssh/: `lane open` conserva lo que publicó `open` (ADR-0035).
	KnownHosts *string
}

// OpenPlanResult contiene el plan del target y los metadatos calculados sin tocar el disco.
type OpenPlanResult struct {
	Plan           plan.Plan
	StructureSteps int
	// PrepareSteps es cuántos pasos del plan son de preparación (estructura y
	// clonado); los demás publican las capas y levantan compose (PlanOpenPublish).
	PrepareSteps     int
	WorkspaceDir     string
	ComposePath      string
	EnvPath          string
	ConfigHash       string
	LegacyConfigHash string
	ProjectName      string
	IDLabels         map[string]string
	ClonedRepos      []PlannedRepo
}

// PlanOpen arma el plan puro del target para `yoby open`:
//  1. Estructura de carpetas (raíz con 0700 primero) + CheckpointStep.
//  2. Clonado solo de los repositorios faltantes (con CheckpointStep tras cada clon).
//  3. Capas del proyecto y del workspace en mise/, con escritura atómica.
//  4. Escritura atómica de git/config, las claves de ssh/, `.yoby/compose.json` y `.yoby/compose.env`.
//  5. `docker compose up`.
//
// La copia del perfil en user/profile/ va en un plan aparte (PlanProfileSync).
func PlanOpen(in OpenPlanInput) (OpenPlanResult, error) {
	remote := in.Target.Kind == target.KindRemote
	if in.Target.Kind != target.KindThisMachine && !remote {
		return OpenPlanResult{}, fmt.Errorf("el target %q no es alcanzable", in.Target.Target.ID())
	}
	wsID := in.Workspace.ID()
	rootDir := in.Target.RootDir
	wsDir := in.Target.WorkspaceDir(wsID)
	identityDir := in.Target.IdentityDir(in.Workspace.Identity())
	agentDir := in.Target.SSHAgentDir(in.Workspace.Identity())

	if err := ValidateRootObservation(rootDir, in.Observation.RootExists, in.Observation.RootIsDir, in.Observation.RootPerm); err != nil {
		return OpenPlanResult{}, err
	}
	// En remoto, el largo que importa es el del socket del host (diseño,
	// decisión 6): el del target no se usa.
	if !remote {
		if _, _, err := identity.ValidateSocketPath(agentDir); err != nil {
			return OpenPlanResult{}, err
		}
	}

	cfgContent, cfgHash, legacyHash, err := renderComposeJSON(ComposeConfigInput{
		WorkspaceID:  wsID,
		Project:      in.Project,
		RootDir:      rootDir,
		WorkspaceDir: wsDir,
		Identity:     in.Workspace.Identity(),
		IdentityDir:  identityDir,
		AgentDir:     agentDir,
		ImageRef:     in.ImageRef,
		OwnerUID:     in.OwnerUID,
		OwnerGID:     in.OwnerGID,
		Persist:      in.Persist,
	}, in.LegacyImageRef)
	if err != nil {
		return OpenPlanResult{}, err
	}

	var p plan.Plan
	addWorkspaceStructure(&p, in.Target, in.Workspace.Identity(), wsID, in.Persist)
	structureSteps := len(p.Steps)
	cloned, err := addMissingClones(&p, cloneInput{
		Workspace:    in.Workspace,
		Project:      in.Project,
		WorkspaceDir: wsDir,
		Observation:  in.Observation,
		RootDir:      rootDir,
		Origins:      in.Origins,
		CloneNonce:   in.CloneNonce,
		CloneEnv:     in.CloneEnv,
	})
	if err != nil {
		return OpenPlanResult{}, err
	}

	prepareSteps := len(p.Steps)
	addOpenPublish(&p, in, wsDir, cfgContent)

	composePath := ComposeFilePath(wsDir)
	envPath := ComposeEnvPath(wsDir)
	project := ComposeProjectName(in.OwnerUID, wsID)
	return OpenPlanResult{
		Plan:             p,
		StructureSteps:   structureSteps,
		PrepareSteps:     prepareSteps,
		WorkspaceDir:     wsDir,
		ComposePath:      composePath,
		EnvPath:          envPath,
		ConfigHash:       cfgHash,
		LegacyConfigHash: legacyHash,
		ProjectName:      project,
		IDLabels:         ContainerIDLabels(wsID, in.Project.ID(), in.OwnerUID),
		ClonedRepos:      cloned,
	}, nil
}

// addOpenPublish agrega la publicación de las capas de mise y de la
// configuración de compose, y `docker compose up`.
func addOpenPublish(p *plan.Plan, in OpenPlanInput, wsDir, cfgContent string) {
	mise := ManualProjectMise(in.Project)
	if in.Mise != nil {
		mise = *in.Mise
	}
	addProjectLayers(p, in.Target.RootDir, in.Workspace.ID(), in.Project.ID(), mise)

	composePath := ComposeFilePath(wsDir)
	envPath := ComposeEnvPath(wsDir)
	p.Add(
		// La identidad de git, siempre y también vacía, para que una
		// identidad retirada deje de aplicarse (ADR-0027).
		plan.WriteFileStep{Path: GitIdentityPath(wsDir), Content: RenderGitIdentity(in.GitIdentity), Perm: 0o644, Atomic: true},
	)
	if in.KnownHosts != nil {
		sshRel := path.Join(workspaceRel(in.Workspace.ID()), "ssh")
		p.Add(
			plan.AnchoredWriteStep{Root: in.Target.RootDir, Rel: path.Join(sshRel, SSHKnownHostsFile), Data: []byte(*in.KnownHosts), Perm: 0o644},
			plan.AnchoredWriteStep{Root: in.Target.RootDir, Rel: path.Join(sshRel, SSHConfigFile), Data: []byte(RenderSSHConfig()), Perm: 0o644},
		)
	}
	p.Add(
		plan.WriteFileStep{Path: composePath, Content: cfgContent, Perm: 0o644, Atomic: true},
		plan.WriteFileStep{Path: envPath, Content: "", Perm: 0o644, Atomic: true},
		plan.ComposeUpStep{
			Project:    ComposeProjectName(in.OwnerUID, in.Workspace.ID()),
			File:       composePath,
			EnvFile:    envPath,
			ProjectDir: filepath.Dir(composePath),
			Recreate:   in.Recreate,
		},
	)
}

// PlanOpenPublish arma la segunda parte del plan de `yoby open`, después de
// preparar la estructura, clonar y observar el checkout: publica las capas de
// mise (in.Mise) y la configuración de compose, y levanta el contenedor.
func PlanOpenPublish(in OpenPlanInput) (plan.Plan, error) {
	wsID := in.Workspace.ID()
	wsDir := in.Target.WorkspaceDir(wsID)
	cfgContent, _, _, err := renderComposeJSON(ComposeConfigInput{
		WorkspaceID:  wsID,
		Project:      in.Project,
		RootDir:      in.Target.RootDir,
		WorkspaceDir: wsDir,
		Identity:     in.Workspace.Identity(),
		IdentityDir:  in.Target.IdentityDir(in.Workspace.Identity()),
		AgentDir:     in.Target.SSHAgentDir(in.Workspace.Identity()),
		ImageRef:     in.ImageRef,
		OwnerUID:     in.OwnerUID,
		OwnerGID:     in.OwnerGID,
		Persist:      in.Persist,
	}, in.LegacyImageRef)
	if err != nil {
		return plan.Plan{}, err
	}
	var p plan.Plan
	addOpenPublish(&p, in, wsDir, cfgContent)
	return p, nil
}

// DefaultTerm es el TERM de la sesión cuando el de la terminal no sirve.
const DefaultTerm = "xterm-256color"

// TerminalEnv es el entorno de la terminal desde la que se conecta a la sesión
// (spec workspaces, «Entorno de la terminal en la sesión»). Se construye solo
// con ParseTerminalEnv.
type TerminalEnv struct {
	term      string
	colorTerm string
}

// ParseTerminalEnv convierte el TERM y el COLORTERM de la terminal: un TERM
// vacío, `dumb` o con caracteres fuera de [A-Za-z0-9._+-] pasa a ser
// DefaultTerm, y COLORTERM solo se conserva si vale `truecolor` o `24bit`.
func ParseTerminalEnv(term, colorTerm string) TerminalEnv {
	env := TerminalEnv{term: DefaultTerm}
	if term != "" && term != "dumb" && !strings.ContainsFunc(term, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._+-", r))
	}) {
		env.term = term
	}
	if colorTerm == "truecolor" || colorTerm == "24bit" {
		env.colorTerm = colorTerm
	}
	return env
}

// vars devuelve las variables de la conexión; un TerminalEnv vacío (sin
// pasar por ParseTerminalEnv) no agrega nada.
func (t TerminalEnv) vars() map[string]string {
	if t.term == "" && t.colorTerm == "" {
		return nil
	}
	out := map[string]string{}
	if t.term != "" {
		out["TERM"] = t.term
	}
	if t.colorTerm != "" {
		out["COLORTERM"] = t.colorTerm
	}
	return out
}

// PlanAttach construye el plan de un solo paso para conectar la terminal
// actual a la sesión de zellij del workspace en el contenedor indicado.
// ownZellijConfig indica que el perfil despliega su propia configuración de
// zellij (catalog.Profile.DeploysZellijConfig, ADR-0025). terminal es el
// entorno de la terminal que se conecta; si la sesión no existe, zellij la
// crea con él y sus paneles lo heredan.
func PlanAttach(container string, wsID catalog.ID, project catalog.Project, ownZellijConfig bool, terminal TerminalEnv) plan.Plan {
	var p plan.Plan
	p.Add(plan.AttachStep{
		Container:   container,
		User:        ContainerRemoteUser,
		WorkDir:     ContainerWorkDir(project),
		SessionName: wsID.String(),
		Env:         zellijEnv(ownZellijConfig, terminal.vars()),
	})
	return p
}

// SessionAction devuelve el usuario, el entorno y los argumentos de un
// `zellij --session <ws> action …` no interactivo sobre la sesión del
// workspace, con la misma configuración que PlanAttach (ADR-0028).
func SessionAction(wsID catalog.ID, ownZellijConfig bool, action ...string) (user string, env map[string]string, args []string) {
	args = append([]string{"zellij", "--session", wsID.String(), "action"}, action...)
	return ContainerRemoteUser, zellijEnv(ownZellijConfig, nil), args
}

// SessionFocusedPanes devuelve, en la salida de `zellij action
// list-clients`, el panel con foco de cada cliente conectado: una fila por
// cliente debajo del encabezado `CLIENT_ID ZELLIJ_PANE_ID …`. Una fila sin
// panel cuenta igual, con el panel vacío.
func SessionFocusedPanes(out string) []string {
	var panes []string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == "CLIENT_ID" {
			continue
		}
		pane := ""
		if len(fields) > 1 {
			pane = fields[1]
		}
		panes = append(panes, pane)
	}
	return panes
}

// zellijEnv devuelve el entorno de un comando de zellij que crea o conecta una
// sesión: env más ZELLIJ_CONFIG_FILE con la configuración del perfil cuando
// este la despliega. Sin configuración propia queda el ENV de la imagen
// (ADR-0025). Devuelve nil si no hay nada que agregar.
func zellijEnv(ownZellijConfig bool, env map[string]string) map[string]string {
	if !ownZellijConfig {
		return env
	}
	out := make(map[string]string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	out["ZELLIJ_CONFIG_FILE"] = catalog.ZellijConfigFile
	return out
}
