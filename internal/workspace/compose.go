package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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

	// ComposeService es el servicio de la experiencia en el proyecto de compose.
	ComposeService = "workspace"

	// HealthHealthy es el estado del healthcheck de un contenedor listo.
	HealthHealthy = "healthy"

	// ReadyMarker es la marca que crea el entrypoint de la imagen al terminar
	// de ajustar el usuario; el healthcheck comprueba que exista (ADR-0013).
	ReadyMarker = "/run/yoby/ready"

	// legacyDerivedImagePrefix es el prefijo de las imágenes derivadas que
	// creaba el CLI de devcontainer (`vsc-…-uid`).
	legacyDerivedImagePrefix = "vsc-"
)

// ErrLegacyContainer indica que el workspace tiene un contenedor del motor
// anterior y que reemplazarlo requiere --recreate.
var ErrLegacyContainer = errors.New("el workspace tiene un contenedor de una versión anterior de yoby")

// ComposeProjectName devuelve el nombre del proyecto de compose de un
// workspace: `yoby-<UID del usuario del target>-<ws>`.
func ComposeProjectName(ownerUID int, wsID catalog.ID) string {
	return fmt.Sprintf("yoby-%d-%s", ownerUID, wsID)
}

// ComposeFilePath devuelve la ruta de `.yoby/compose.json` de un workspace.
func ComposeFilePath(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", "compose.json")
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
		return "/workspace/repositories/" + repos[0].Name()
	}
	return "/workspace/repositories"
}

// ComposeConfigInput agrupa los datos puros para generar `.yoby/compose.json`.
type ComposeConfigInput struct {
	WorkspaceID  catalog.ID
	Project      catalog.Project
	WorkspaceDir string
	AgentDir     string
	ImageRef     string
	OwnerUID     int
	OwnerGID     int
}

type composeFile struct {
	Services map[string]composeService `json:"services"`
}

type composeService struct {
	Image       string             `json:"image"`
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
	Type   string      `json:"type"`
	Source string      `json:"source"`
	Target string      `json:"target"`
	Bind   composeBind `json:"bind"`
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
// la configuración, calculado sin la etiqueta `yoby.config` (ADR-0013). Cada
// valor de texto va escapado para que compose lo use literal.
func RenderComposeJSON(in ComposeConfigInput) (content string, configHash string, err error) {
	imageRef := in.ImageRef
	if imageRef == "" {
		imageRef = experience.DefaultImageRef
	}
	bind := func(source, target string) composeVolume {
		return composeVolume{
			Type:   "bind",
			Source: composeLiteral(source),
			Target: target,
			Bind:   composeBind{CreateHostPath: false},
		}
	}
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
		},
		Volumes: []composeVolume{
			bind(filepath.Join(in.WorkspaceDir, "repositories"), "/workspace/repositories"),
			bind(filepath.Join(in.WorkspaceDir, "inbox"), "/workspace/inbox"),
			bind(filepath.Join(in.WorkspaceDir, "sandbox"), "/workspace/sandbox"),
			bind(filepath.Join(in.WorkspaceDir, "state"), "/persistent/state"),
			bind(in.AgentDir, "/run/yoby/agent"),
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

	base, err := json.Marshal(composeFile{Services: map[string]composeService{ComposeService: svc}})
	if err != nil {
		return "", "", fmt.Errorf("serializar configuración de compose: %w", err)
	}
	sum := sha256.Sum256(base)
	configHash = hex.EncodeToString(sum[:])

	svc.Labels[LabelConfig] = configHash
	pretty, err := json.MarshalIndent(composeFile{Services: map[string]composeService{ComposeService: svc}}, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("serializar compose.json: %w", err)
	}
	return string(pretty) + "\n", configHash, nil
}

// Container es lo que el núcleo necesita saber de un contenedor encontrado
// por las etiquetas de identidad del workspace.
type Container struct {
	ID       string
	ImageID  string
	ImageRef string
	Labels   map[string]string
	Running  bool
	Health   string
}

// ClassifyContainers separa los contenedores del proyecto de compose del
// workspace de los del motor anterior (con las etiquetas de yoby, pero de otro
// proyecto o de ninguno).
func ClassifyContainers(containers []Container, project string) (current, legacy []Container) {
	for _, c := range containers {
		if c.Labels[LabelComposeProject] == project {
			current = append(current, c)
		} else {
			legacy = append(legacy, c)
		}
	}
	return current, legacy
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
func IsStale(c Container, imageID, configHash string) bool {
	return c.ImageID != imageID || c.Labels[LabelConfig] != configHash
}

// ComposeOpenPlanInput agrupa las entradas resueltas y observadas para armar el
// plan del target de `yoby open` con el motor de compose.
type ComposeOpenPlanInput struct {
	Workspace    catalog.Workspace
	Project      catalog.Project
	Target       target.Resolved
	Observation  OpenObservation
	OwnerUID     int
	OwnerGID     int
	ImageRef     string
	AgentAlive   bool
	IdentityKeys []string
	SSHConfigDir string
	HomeDir      string
	Recreate     bool
	// Legacy son los contenedores del motor anterior del workspace. Solo se
	// admiten con Recreate: el plan los elimina antes de `compose up`.
	Legacy []Container
}

// ComposeOpenPlanResult contiene el plan del target y los metadatos calculados sin tocar el disco.
type ComposeOpenPlanResult struct {
	Plan         plan.Plan
	WorkspaceDir string
	ComposePath  string
	EnvPath      string
	ConfigHash   string
	ProjectName  string
	IDLabels     map[string]string
	ClonedRepos  []PlannedRepo
}

// PlanOpenCompose arma el plan puro del target para `yoby open` con el motor de compose:
//  1. Estructura de carpetas (raíz con 0700 primero) + CheckpointStep.
//  2. Agente temporal y clonado solo de los repositorios faltantes (con CheckpointStep tras cada clon).
//  3. Escritura atómica de `.yoby/compose.json` y `.yoby/compose.env`.
//  4. Solo con Recreate, los contenedores del motor anterior y la referencia
//     `vsc-…` de su imagen derivada.
//  5. `docker compose up`.
func PlanOpenCompose(in ComposeOpenPlanInput) (ComposeOpenPlanResult, error) {
	if in.Target.Kind != target.KindThisMachine {
		return ComposeOpenPlanResult{}, fmt.Errorf("el target %q no es la máquina actual", in.Target.Target.ID())
	}
	if len(in.Legacy) > 0 && !in.Recreate {
		return ComposeOpenPlanResult{}, ErrLegacyContainer
	}

	wsID := in.Workspace.ID()
	rootDir := in.Target.RootDir
	wsDir := in.Target.WorkspaceDir(wsID)
	agentDir := in.Target.IdentityAgentDir(in.Workspace.Identity())

	if err := ValidateRootObservation(rootDir, in.Observation.RootExists, in.Observation.RootIsDir, in.Observation.RootPerm); err != nil {
		return ComposeOpenPlanResult{}, err
	}
	if _, _, err := identity.ValidateSocketPath(agentDir); err != nil {
		return ComposeOpenPlanResult{}, err
	}

	cfgContent, cfgHash, err := RenderComposeJSON(ComposeConfigInput{
		WorkspaceID:  wsID,
		Project:      in.Project,
		WorkspaceDir: wsDir,
		AgentDir:     agentDir,
		ImageRef:     in.ImageRef,
		OwnerUID:     in.OwnerUID,
		OwnerGID:     in.OwnerGID,
	})
	if err != nil {
		return ComposeOpenPlanResult{}, err
	}

	var p plan.Plan
	addWorkspaceStructure(&p, rootDir, agentDir, wsDir)
	cloned, err := addMissingClones(&p, cloneInput{
		Workspace:    in.Workspace,
		Project:      in.Project,
		WorkspaceDir: wsDir,
		AgentDir:     agentDir,
		Observation:  in.Observation,
		AgentAlive:   in.AgentAlive,
		IdentityKeys: in.IdentityKeys,
		SSHConfigDir: in.SSHConfigDir,
		HomeDir:      in.HomeDir,
	})
	if err != nil {
		return ComposeOpenPlanResult{}, err
	}

	composePath := ComposeFilePath(wsDir)
	envPath := ComposeEnvPath(wsDir)
	p.Add(
		plan.WriteFileStep{Path: composePath, Content: cfgContent, Perm: 0o644, Atomic: true},
		plan.WriteFileStep{Path: envPath, Content: "", Perm: 0o644, Atomic: true},
	)

	if in.Recreate {
		for _, c := range in.Legacy {
			p.Add(plan.ContainerRemoveStep{Container: c.ID})
		}
		// Un paso por referencia, con todos los IDs observados: si la referencia
		// se reasignó entre la creación de dos contenedores, cualquiera de los
		// dos IDs corresponde a un contenedor que se acaba de borrar.
		var refs []string
		ids := map[string][]string{}
		for _, c := range in.Legacy {
			if !strings.HasPrefix(c.ImageRef, legacyDerivedImagePrefix) {
				continue
			}
			if _, ok := ids[c.ImageRef]; !ok {
				refs = append(refs, c.ImageRef)
			}
			if !slices.Contains(ids[c.ImageRef], c.ImageID) {
				ids[c.ImageRef] = append(ids[c.ImageRef], c.ImageID)
			}
		}
		for _, ref := range refs {
			p.Add(plan.ImageRemoveStep{ImageRef: ref, ImageIDs: ids[ref]})
		}
	}

	project := ComposeProjectName(in.OwnerUID, wsID)
	p.Add(plan.ComposeUpStep{
		Project:    project,
		File:       composePath,
		EnvFile:    envPath,
		ProjectDir: filepath.Dir(composePath),
		Recreate:   in.Recreate,
	})

	return ComposeOpenPlanResult{
		Plan:         p,
		WorkspaceDir: wsDir,
		ComposePath:  composePath,
		EnvPath:      envPath,
		ConfigHash:   cfgHash,
		ProjectName:  project,
		IDLabels:     ContainerIDLabels(wsID, in.Project.ID(), in.OwnerUID),
		ClonedRepos:  cloned,
	}, nil
}

// PlanAttachExec construye el plan de un solo paso para conectar la terminal
// actual a la sesión de zellij del workspace en el contenedor indicado.
func PlanAttachExec(container string, wsID catalog.ID, project catalog.Project) plan.Plan {
	var p plan.Plan
	p.Add(plan.ContainerAttachStep{
		Container:   container,
		User:        ContainerRemoteUser,
		WorkDir:     ContainerWorkDir(project),
		SessionName: wsID.String(),
	})
	return p
}
