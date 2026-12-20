package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

// WorkspaceSubdirs enumera las diez subcarpetas que forman la estructura de un
// workspace (ADR-0004, ADR-0017, ADR-0026 y ADR-0027): home/ guarda las
// carpetas persistentes de nivel workspace y git/, la identidad de git.
var WorkspaceSubdirs = []string{
	".yoby",
	"repositories",
	"lanes",
	"inbox",
	"sandbox",
	"state",
	"mise",
	"services",
	"home",
	"git",
}

var (
	// ErrInsecureRoot indica que la raíz de yoby ya existe con permisos accesibles por otros.
	ErrInsecureRoot = errors.New("raíz de yoby con permisos inseguros")
	// ErrWorkspaceDirExists indica que la carpeta del workspace ya existe en el target.
	ErrWorkspaceDirExists = errors.New("la carpeta del workspace ya existe en el target")
)

// TargetObservation resume lo observado en el sistema de archivos del target sin modificarlo.
type TargetObservation struct {
	RootExists      bool
	RootIsDir       bool
	RootPerm        fs.FileMode
	WorkspaceExists bool
}

// ObserveTarget inspecciona la raíz de yoby (siguiendo enlaces simbólicos con os.Stat)
// y la carpeta del workspace en el target actual, sin realizar ningún cambio.
func ObserveTarget(rootDir, workspaceDir string) (TargetObservation, error) {
	var obs TargetObservation

	if info, err := os.Stat(rootDir); err == nil {
		obs.RootExists = true
		obs.RootIsDir = info.IsDir()
		obs.RootPerm = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return TargetObservation{}, fmt.Errorf("no se pudo inspeccionar la raíz %s: %w", rootDir, err)
	}

	if _, err := os.Lstat(workspaceDir); err == nil {
		obs.WorkspaceExists = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return TargetObservation{}, fmt.Errorf("no se pudo inspeccionar la carpeta %s: %w", workspaceDir, err)
	}

	return obs, nil
}

// CreatePlanInput agrupa las entradas ya resueltas y observadas para armar el plan puro
// de `yoby workspace create`.
type CreatePlanInput struct {
	CatalogDir   string
	WorkspaceID  catalog.ID
	Project      catalog.Project
	Target       target.Resolved
	IdentityID   catalog.ID
	Branch       string
	Observation  TargetObservation
	AgentAlive   bool
	IdentityKeys []string
	SSHConfigDir string
	HomeDir      string
	// Origins lleva, por nombre de repo, el origen ya resuelto por
	// internal/commands (un origen local, absoluto). Sin entrada se usa el del
	// catálogo, que no puede ser local y relativo.
	Origins map[string]string
	// CloneNonce distingue las carpetas de clonado de esta ejecución en
	// `.yoby/clones/` (`<nombre>-<nonce>`).
	CloneNonce string
	// CloneEnv, en un target remoto, son las variables de Git del clonado
	// con el agente reenviado (identity.TargetSSHConfig): el plan del target
	// no arma el agente, que vive en el host (design.md decisión 6).
	CloneEnv map[string]string
}

// PlannedRepo describe un repositorio incluido en el plan de creación.
type PlannedRepo struct {
	Name      string
	URL       string
	Dir       string
	IsPrimary bool
}

// CreatePlanResult contiene los tres planes de `workspace create`
// (design.md decisión 12) y las rutas calculadas.
type CreatePlanResult struct {
	// Shared prepara lo que comparten los workspaces de la raíz: la raíz,
	// su formato y lo que falte de user/. Se aplica y se cierra aparte, y no
	// se revierte si después falla la creación.
	Shared plan.Plan
	// Target reserva la estructura del workspace, clona y publica. Se aplica
	// de forma retenida hasta que termina el plan del host.
	Target plan.Plan
	// Host registra el workspace en el catálogo y hace el commit.
	Host         plan.Plan
	WorkspaceDir string
	CatalogFile  string
	Repositories []PlannedRepo
}

// PlanCreate valida las observaciones y construye el plan puro (sin tocar el disco)
// para crear el workspace en el target actual y registrarlo al final en el catálogo.
func PlanCreate(in CreatePlanInput) (CreatePlanResult, error) {
	remote := in.Target.Kind == target.KindRemote
	if in.Target.Kind != target.KindThisMachine && !remote {
		return CreatePlanResult{}, fmt.Errorf("el target %q no es alcanzable", in.Target.Target.ID())
	}

	rootDir := in.Target.RootDir
	wsDir := in.Target.WorkspaceDir(in.WorkspaceID)
	identityDir := in.Target.IdentityDir(in.IdentityID)
	agentDir := in.Target.SSHAgentDir(in.IdentityID)

	if in.Observation.RootExists {
		if !in.Observation.RootIsDir {
			return CreatePlanResult{}, fmt.Errorf("la raíz de yoby %s existe y no es un directorio", rootDir)
		}
		if (in.Observation.RootPerm & 0o077) != 0 {
			return CreatePlanResult{}, fmt.Errorf(
				"%w: la raíz %s tiene permisos %04o (otros usuarios pueden acceder; debe ser 0700)",
				ErrInsecureRoot, rootDir, in.Observation.RootPerm,
			)
		}
	}

	if in.Observation.WorkspaceExists {
		return CreatePlanResult{}, fmt.Errorf(
			"%w: %s",
			ErrWorkspaceDirExists, wsDir,
		)
	}

	// El largo del socket del agente del target solo importa en la máquina
	// actual: en remoto, el agente vive en el host.
	if !remote {
		if _, _, err := identity.ValidateSocketPath(agentDir); err != nil {
			return CreatePlanResult{}, err
		}
	}

	// 1. Raíz compartida: raíz de yoby, su formato, carpetas del perfil y de
	// su agente SSH, user/mise/, user/profile/ y user/agents/, con 0700. En
	// remoto, la del agente queda vacía: es un punto de montaje.
	var shared plan.Plan
	shared.Add(plan.MkdirStep{Path: rootDir, Perm: 0o700}, target.RootFormatStep(rootDir))
	addUserDirs(&shared, rootDir, identityDir, agentDir)

	var p plan.Plan

	// 2. Agente del perfil y configuración SSH aislada si hay repositorios
	// que clonar (en remoto, las variables del reenvío).
	repos := in.Project.Repositories()
	gitEnv := in.CloneEnv
	if len(repos) > 0 && !remote {
		agentPlan, err := identity.BuildAgentPlan(identity.AgentPlanInput{
			AgentDir:     agentDir,
			AgentAlive:   in.AgentAlive,
			Keys:         in.IdentityKeys,
			SSHConfigDir: in.SSHConfigDir,
			HomeDir:      in.HomeDir,
		})
		if err != nil {
			return CreatePlanResult{}, err
		}
		p.Add(agentPlan.Plan.Steps...)
		p.AddAlways(agentPlan.Plan.AlwaysSteps...)
		gitEnv = agentPlan.GitEnv
	}

	// 3. Estructura de carpetas del workspace. `lanes/` se crea anclada a la
	// raíz del target para no seguir enlaces simbólicos (ADR-0017).
	// La carpeta del workspace se reserva en exclusiva: dos `create` del mismo
	// ID no comparten `.yoby/clones/` ni se deshacen uno al otro (ADR-0021).
	p.Add(plan.MkdirStep{Path: wsDir, Perm: 0o755, Exclusive: true})
	for _, sub := range WorkspaceSubdirs {
		if sub == "lanes" {
			p.Add(plan.AnchoredMkdirStep{
				Root: rootDir,
				Rel:  path.Join("workspaces", in.WorkspaceID.String(), "lanes"),
				Perm: 0o755,
			})
			continue
		}
		p.Add(plan.MkdirStep{Path: filepath.Join(wsDir, sub), Perm: 0o755})
	}

	// 4. Clonado en la carpeta privada `.yoby/clones/`, rama inicial en el
	// principal y publicación en `repositories/` sin reemplazar (ADR-0021).
	// Si falla un paso posterior, deshacer retira lo publicado y la carpeta
	// privada.
	if len(repos) > 0 {
		p.Add(plan.PrepareClonesStep{Root: rootDir, Rel: workspaceRel(in.WorkspaceID)})
	}
	plannedRepos := make([]PlannedRepo, 0, len(repos))
	for i, repo := range repos {
		origin, err := cloneOrigin(repo, in.Origins)
		if err != nil {
			return CreatePlanResult{}, err
		}
		isPrimary := i == 0
		branch := ""
		if isPrimary {
			branch = in.Branch
		}
		addPrivateClone(&p, privateClone{
			RootDir:      rootDir,
			WorkspaceID:  in.WorkspaceID,
			WorkspaceDir: wsDir,
			Repo:         repo,
			Origin:       origin,
			Nonce:        in.CloneNonce,
			Env:          gitEnv,
			Branch:       branch,
		})
		plannedRepos = append(plannedRepos, PlannedRepo{
			Name:      repo.Name(),
			URL:       origin,
			Dir:       filepath.Join(wsDir, "repositories", repo.Name()),
			IsPrimary: isPrimary,
		})
	}

	// 5. Plan del host: registro en el catálogo, escrito de forma atómica
	// (un corte no deja un archivo truncado que rompa el catálogo), y commit.
	relCatalogFile := fmt.Sprintf("workspaces/%s.toml", in.WorkspaceID)
	fullCatalogFile := filepath.Join(in.CatalogDir, filepath.FromSlash(relCatalogFile))
	wsContent := catalog.FormatWorkspaceTOML(
		in.WorkspaceID,
		in.Project.ID(),
		in.Target.Target.ID(),
		in.IdentityID,
		in.Branch,
	)

	var host plan.Plan
	host.Add(
		plan.MkdirStep{Path: filepath.Dir(fullCatalogFile), Perm: 0o755},
		plan.WriteFileStep{Path: fullCatalogFile, Content: wsContent, Perm: 0o644, Atomic: true},
		plan.GitCommitStep{
			Dir:     in.CatalogDir,
			Files:   []string{relCatalogFile},
			Message: fmt.Sprintf("feat(catalog): crear workspace %s", in.WorkspaceID),
		},
	)

	return CreatePlanResult{
		Shared:       shared,
		Target:       p,
		Host:         host,
		WorkspaceDir: wsDir,
		CatalogFile:  fullCatalogFile,
		Repositories: plannedRepos,
	}, nil
}

// All es la concatenación de los tres planes, en orden, con los AlwaysSteps
// del plan del target: sirve a los controles que recorren todos los pasos.
func (r CreatePlanResult) All() plan.Plan {
	var all plan.Plan
	all.Add(r.Shared.Steps...)
	all.Add(r.Target.Steps...)
	all.Add(r.Host.Steps...)
	all.AddAlways(r.Shared.AlwaysSteps...)
	all.AddAlways(r.Target.AlwaysSteps...)
	all.AddAlways(r.Host.AlwaysSteps...)
	return all
}
