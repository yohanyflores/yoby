package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

const (
	// LabelWorkspace, LabelProject, LabelOwner son las etiquetas de identidad
	// del contenedor usadas en --id-label y para encontrarlo en Docker.
	LabelWorkspace = "yoby.workspace"
	LabelProject   = "yoby.project"
	LabelOwner     = "yoby.owner"

	// LabelImage y LabelConfig van en runArgs para detectar contenedores
	// desactualizados sin depender de container.Image (que cambia con updateRemoteUserUID).
	LabelImage  = "yoby.image"
	LabelConfig = "yoby.config"

	// ContainerRemoteUser es el usuario no-root dentro de la imagen de experiencia.
	ContainerRemoteUser = "yoby"
)

// OpenObservation resume lo observado en disco para un workspace antes de abrirlo.
type OpenObservation struct {
	RootExists      bool
	RootIsDir       bool
	RootPerm        fs.FileMode
	WorkspaceExists bool
	ConfigExists    bool
	ExistingRepos   map[string]bool
}

// MissingReposCount devuelve cuántos repositorios del proyecto no existen en repositories/.
func (o OpenObservation) MissingReposCount(project catalog.Project) int {
	missing := 0
	for _, repo := range project.Repositories() {
		if !o.ExistingRepos[repo.Name()] {
			missing++
		}
	}
	return missing
}

// ObserveForOpen inspecciona la raíz del target (siguiendo symlinks), la carpeta
// del workspace, `.yoby/devcontainer.json` y qué repositorios del proyecto existen.
func ObserveForOpen(rootDir, workspaceDir string, project catalog.Project) (OpenObservation, error) {
	var obs OpenObservation
	obs.ExistingRepos = make(map[string]bool)

	if info, err := os.Stat(rootDir); err == nil {
		obs.RootExists = true
		obs.RootIsDir = info.IsDir()
		obs.RootPerm = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return OpenObservation{}, fmt.Errorf("no se pudo inspeccionar la raíz %s: %w", rootDir, err)
	}

	if _, err := os.Lstat(workspaceDir); err == nil {
		obs.WorkspaceExists = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return OpenObservation{}, fmt.Errorf("no se pudo inspeccionar la carpeta %s: %w", workspaceDir, err)
	}

	cfgPath := DevcontainerConfigPath(workspaceDir)
	if info, err := os.Stat(cfgPath); err == nil && !info.IsDir() {
		obs.ConfigExists = true
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return OpenObservation{}, fmt.Errorf("no se pudo inspeccionar %s: %w", cfgPath, err)
	}

	for _, repo := range project.Repositories() {
		repoDir := filepath.Join(workspaceDir, "repositories", repo.Name())
		if info, err := os.Stat(repoDir); err == nil && info.IsDir() {
			obs.ExistingRepos[repo.Name()] = true
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return OpenObservation{}, fmt.Errorf("no se pudo inspeccionar el repositorio %s: %w", repoDir, err)
		}
	}

	return obs, nil
}

// ValidateRootObservation comprueba si la raíz observada tiene permisos válidos (0700).
func ValidateRootObservation(rootDir string, rootExists, rootIsDir bool, rootPerm fs.FileMode) error {
	if !rootExists {
		return nil
	}
	if !rootIsDir {
		return fmt.Errorf("la raíz de yoby %s existe y no es un directorio", rootDir)
	}
	if (rootPerm & 0o077) != 0 {
		return fmt.Errorf(
			"%w: la raíz %s tiene permisos %04o (otros usuarios pueden acceder; debe ser 0700)",
			ErrInsecureRoot, rootDir, rootPerm,
		)
	}
	return nil
}

// DevcontainerDir devuelve la carpeta administrativa `.yoby/` de un workspace.
func DevcontainerDir(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby")
}

// DevcontainerConfigPath devuelve la ruta de `.yoby/devcontainer.json` de un workspace.
func DevcontainerConfigPath(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".yoby", "devcontainer.json")
}

// ContainerIDLabels devuelve las tres etiquetas de identidad del contenedor
// (`yoby.workspace`, `yoby.project`, `yoby.owner`).
func ContainerIDLabels(wsID, projID catalog.ID, ownerUID int) map[string]string {
	return map[string]string{
		LabelWorkspace: wsID.String(),
		LabelProject:   projID.String(),
		LabelOwner:     strconv.Itoa(ownerUID),
	}
}

// DevcontainerConfigInput agrupa los datos puros para generar `.yoby/devcontainer.json`.
type DevcontainerConfigInput struct {
	WorkspaceID  catalog.ID
	Project      catalog.Project
	WorkspaceDir string
	AgentDir     string
	ImageRef     string
	ImageID      string
}

type devcontainerJSON struct {
	Image               string            `json:"image"`
	RemoteUser          string            `json:"remoteUser"`
	UpdateRemoteUserUID bool              `json:"updateRemoteUserUID"`
	WorkspaceMount      string            `json:"workspaceMount"`
	WorkspaceFolder     string            `json:"workspaceFolder"`
	Mounts              []string          `json:"mounts"`
	ContainerEnv        map[string]string `json:"containerEnv"`
	RunArgs             []string          `json:"runArgs"`
}

// RenderDevcontainerJSON genera el contenido JSON de `.yoby/devcontainer.json`
// y el hash sha256 de la configuración (calculado SIN las etiquetas `yoby.*` de runArgs).
func RenderDevcontainerJSON(in DevcontainerConfigInput) (content string, configHash string, err error) {
	imageRef := in.ImageRef
	if imageRef == "" {
		imageRef = experience.DefaultImageRef
	}

	wsFolder := "/workspace/repositories"
	if repos := in.Project.Repositories(); len(repos) > 0 {
		wsFolder = "/workspace/repositories/" + repos[0].Name()
	}

	baseCfg := devcontainerJSON{
		Image:               imageRef,
		RemoteUser:          ContainerRemoteUser,
		UpdateRemoteUserUID: true,
		WorkspaceMount:      fmt.Sprintf("source=%s,target=/workspace/repositories,type=bind", filepath.Join(in.WorkspaceDir, "repositories")),
		WorkspaceFolder:     wsFolder,
		Mounts: []string{
			fmt.Sprintf("source=%s,target=/workspace/inbox,type=bind", filepath.Join(in.WorkspaceDir, "inbox")),
			fmt.Sprintf("source=%s,target=/workspace/sandbox,type=bind", filepath.Join(in.WorkspaceDir, "sandbox")),
			fmt.Sprintf("source=%s,target=/persistent/state,type=bind", filepath.Join(in.WorkspaceDir, "state")),
			fmt.Sprintf("source=%s,target=/run/yoby/agent,type=bind", in.AgentDir),
		},
		ContainerEnv: map[string]string{
			"SSH_AUTH_SOCK": "/run/yoby/agent/agent.sock",
			"HISTFILE":      "/persistent/state/bash_history",
		},
		RunArgs: []string{
			"--hostname", in.WorkspaceID.String(),
		},
	}

	baseBytes, err := json.Marshal(baseCfg)
	if err != nil {
		return "", "", fmt.Errorf("serializar configuración base de devcontainer: %w", err)
	}
	sum := sha256.Sum256(baseBytes)
	configHash = hex.EncodeToString(sum[:])

	finalCfg := baseCfg
	finalCfg.RunArgs = append(append([]string{}, baseCfg.RunArgs...),
		"--label", fmt.Sprintf("%s=%s", LabelImage, in.ImageID),
		"--label", fmt.Sprintf("%s=%s", LabelConfig, configHash),
	)

	pretty, err := json.MarshalIndent(finalCfg, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("serializar devcontainer.json: %w", err)
	}
	return string(pretty) + "\n", configHash, nil
}

// OpenPlanInput agrupa las entradas resueltas y observadas para armar el plan del target de `yoby open`.
type OpenPlanInput struct {
	Workspace    catalog.Workspace
	Project      catalog.Project
	Target       target.Resolved
	Observation  OpenObservation
	RuntimePaths target.RuntimePaths
	RuntimeSteps []plan.Step
	OwnerUID     int
	ImageRef     string
	ImageID      string
	AgentAlive   bool
	IdentityKeys []string
	SSHConfigDir string
	HomeDir      string
	Recreate     bool
}

// OpenPlanResult contiene el plan del target y los metadatos calculados sin tocar el disco.
type OpenPlanResult struct {
	Plan             plan.Plan
	WorkspaceDir     string
	DevcontainerPath string
	ConfigHash       string
	IDLabels         map[string]string
	ClonedRepos      []PlannedRepo
}

// PlanOpen arma el plan puro del target para `yoby open`:
// 1. Estructura de carpetas (raíz con 0700 primero) + CheckpointStep.
// 2. Instalación del runtime si falta + CheckpointStep.
// 3. Agente temporal y clonado solo de los repositorios faltantes (con CheckpointStep tras cada clon).
// 4. Escritura atómica de `.yoby/devcontainer.json`.
// 5. `devcontainer up`.
func PlanOpen(in OpenPlanInput) (OpenPlanResult, error) {
	if in.Target.Kind != target.KindThisMachine {
		return OpenPlanResult{}, fmt.Errorf("el target %q no es la máquina actual", in.Target.Target.ID())
	}

	wsID := in.Workspace.ID()
	rootDir := in.Target.RootDir
	wsDir := in.Target.WorkspaceDir(wsID)
	agentDir := in.Target.IdentityAgentDir(in.Workspace.Identity())

	if err := ValidateRootObservation(rootDir, in.Observation.RootExists, in.Observation.RootIsDir, in.Observation.RootPerm); err != nil {
		return OpenPlanResult{}, err
	}
	if _, _, err := identity.ValidateSocketPath(agentDir); err != nil {
		return OpenPlanResult{}, err
	}

	cfgContent, cfgHash, err := RenderDevcontainerJSON(DevcontainerConfigInput{
		WorkspaceID:  wsID,
		Project:      in.Project,
		WorkspaceDir: wsDir,
		AgentDir:     agentDir,
		ImageRef:     in.ImageRef,
		ImageID:      in.ImageID,
	})
	if err != nil {
		return OpenPlanResult{}, err
	}

	var p plan.Plan

	// 1. Estructura de carpetas: la raíz con 0700 va SIEMPRE antes que el runtime
	// para que missingDirs nunca cree la raíz con 0755 (P1).
	addWorkspaceStructure(&p, rootDir, agentDir, wsDir)

	// 2. Instalación del runtime si falta, seguida de punto de control.
	if len(in.RuntimeSteps) > 0 {
		p.Add(in.RuntimeSteps...)
		p.Add(plan.CheckpointStep{Label: "runtime"})
	}

	// 3. Agente temporal y clonado únicamente si faltan repositorios.
	plannedClones, err := addMissingClones(&p, cloneInput{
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
		return OpenPlanResult{}, err
	}

	// 4. Escritura atómica de `.yoby/devcontainer.json`.
	yobyDir := DevcontainerDir(wsDir)
	cfgPath := DevcontainerConfigPath(wsDir)
	p.Add(plan.WriteFileStep{
		Path:    cfgPath,
		Content: cfgContent,
		Perm:    0o644,
		Atomic:  true,
	})

	// 5. Levantar el contenedor con el CLI fijado.
	idLabels := ContainerIDLabels(wsID, in.Project.ID(), in.OwnerUID)
	p.Add(plan.DevcontainerUpStep{
		NodeBin:         in.RuntimePaths.NodeBin,
		CLIScript:       in.RuntimePaths.CLIScript,
		WorkspaceFolder: yobyDir,
		OverrideConfig:  cfgPath,
		IDLabels:        idLabels,
		Recreate:        in.Recreate,
	})

	return OpenPlanResult{
		Plan:             p,
		WorkspaceDir:     wsDir,
		DevcontainerPath: cfgPath,
		ConfigHash:       cfgHash,
		IDLabels:         idLabels,
		ClonedRepos:      plannedClones,
	}, nil
}

// PlanAttach construye el plan de un solo paso para conectar la terminal actual
// a la sesión de zellij del workspace.
func PlanAttach(wsID, projID catalog.ID, wsDir string, runtimePaths target.RuntimePaths, ownerUID int) plan.Plan {
	var p plan.Plan
	p.Add(plan.AttachStep{
		NodeBin:         runtimePaths.NodeBin,
		CLIScript:       runtimePaths.CLIScript,
		WorkspaceFolder: DevcontainerDir(wsDir),
		OverrideConfig:  DevcontainerConfigPath(wsDir),
		IDLabels:        ContainerIDLabels(wsID, projID, ownerUID),
		SessionName:     wsID.String(),
	})
	return p
}

// addWorkspaceStructure agrega la estructura de carpetas del workspace, con la
// raíz con 0700 primero, seguida de un punto de control.
func addWorkspaceStructure(p *plan.Plan, rootDir, agentDir, wsDir string) {
	p.Add(
		plan.MkdirStep{Path: rootDir, Perm: 0o700},
		plan.MkdirStep{Path: agentDir, Perm: 0o700},
		plan.MkdirStep{Path: wsDir, Perm: 0o755},
	)
	for _, sub := range WorkspaceSubdirs {
		p.Add(plan.MkdirStep{Path: filepath.Join(wsDir, sub), Perm: 0o755})
	}
	p.Add(plan.CheckpointStep{Label: "estructura"})
}

type cloneInput struct {
	Workspace    catalog.Workspace
	Project      catalog.Project
	WorkspaceDir string
	AgentDir     string
	Observation  OpenObservation
	AgentAlive   bool
	IdentityKeys []string
	SSHConfigDir string
	HomeDir      string
}

// addMissingClones agrega el agente temporal y el clonado de los repositorios
// que faltan, con un punto de control tras cada uno, y detiene el agente antes
// de levantar el contenedor. Sin repositorios faltantes no agrega nada.
func addMissingClones(p *plan.Plan, in cloneInput) ([]PlannedRepo, error) {
	repos := in.Project.Repositories()
	var missingIndices []int
	for i, repo := range repos {
		if !in.Observation.ExistingRepos[repo.Name()] {
			missingIndices = append(missingIndices, i)
		}
	}
	if len(missingIndices) == 0 {
		return nil, nil
	}

	agentPlan, err := identity.BuildAgentPlan(identity.AgentPlanInput{
		AgentDir:     in.AgentDir,
		AgentAlive:   in.AgentAlive,
		Keys:         in.IdentityKeys,
		SSHConfigDir: in.SSHConfigDir,
		HomeDir:      in.HomeDir,
	})
	if err != nil {
		return nil, err
	}
	p.Add(agentPlan.Plan.Steps...)
	p.AddAlways(agentPlan.Plan.AlwaysSteps...)

	var planned []PlannedRepo
	for _, idx := range missingIndices {
		repo := repos[idx]
		repoDir := filepath.Join(in.WorkspaceDir, "repositories", repo.Name())
		p.Add(plan.GitCloneStep{
			URL: repo.URL(),
			Dir: repoDir,
			Env: agentPlan.GitEnv,
		})
		isPrimary := idx == 0
		if isPrimary && in.Workspace.Branch() != "" {
			p.Add(plan.GitSwitchBranchStep{
				Dir:    repoDir,
				Branch: in.Workspace.Branch(),
			})
		}
		p.Add(plan.CheckpointStep{Label: "repo:" + repo.Name()})
		planned = append(planned, PlannedRepo{
			Name:      repo.Name(),
			URL:       repo.URL(),
			Dir:       repoDir,
			IsPrimary: isPrimary,
		})
	}

	// Detener el agente temporal antes de levantar el contenedor para que ningún
	// proceso del contenedor alcance sus llaves durante el arranque (I2). El
	// AgentStopStep en AlwaysSteps se mantiene como red de seguridad ante fallos.
	if !in.AgentAlive {
		p.Add(plan.AgentStopStep{
			SocketPath: agentPlan.SocketPath,
			LinkPath:   agentPlan.LinkPath,
		})
	}
	return planned, nil
}
