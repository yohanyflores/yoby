package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/identity"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

const (
	// LabelWorkspace, LabelProject, LabelOwner son las etiquetas de identidad
	// del contenedor, con las que se lo encuentra en Docker.
	LabelWorkspace = "yoby.workspace"
	LabelProject   = "yoby.project"
	LabelOwner     = "yoby.owner"

	// LabelConfig lleva el hash de la configuración con que se creó el
	// contenedor; junto con la imagen del contenedor detecta uno desactualizado.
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
// del workspace y qué repositorios del proyecto existen.
func ObserveForOpen(rootDir, workspaceDir string, project catalog.Project) (OpenObservation, error) {
	repos := make([]string, 0, len(project.Repositories()))
	for _, repo := range project.Repositories() {
		repos = append(repos, repo.Name())
	}
	return ObserveForOpenRepos(rootDir, workspaceDir, repos)
}

// ObserveForOpenRepos es ObserveForOpen con los nombres de los repositorios
// del proyecto: lo que necesita un target remoto, que no recibe el catálogo.
func ObserveForOpenRepos(rootDir, workspaceDir string, repos []string) (OpenObservation, error) {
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

	// `repositories/` se abre anclado desde la raíz, sin seguir enlaces en
	// `workspaces/<id>/repositories`, y cada repo se observa sobre ese
	// descriptor sin seguir el suyo (ADR-0021). Cualquier entrada en el lugar
	// del repo, también un enlace o un archivo, lo ocupa y no se clona; si no
	// es un repo, la observación anclada de lanes lo da como no disponible.
	if !obs.RootExists || !obs.RootIsDir || !obs.WorkspaceExists {
		return obs, nil
	}
	rel, err := filepath.Rel(rootDir, workspaceDir)
	if err != nil {
		return OpenObservation{}, fmt.Errorf("la carpeta %s no está en la raíz %s: %w", workspaceDir, rootDir, err)
	}
	parts, err := splitRel(filepath.ToSlash(rel))
	if err != nil {
		return OpenObservation{}, err
	}
	reposDir := filepath.Join(workspaceDir, "repositories")
	reposFD, err := openAnchored(rootDir, nil, "", append(parts, "repositories"))
	if errors.Is(err, fs.ErrNotExist) {
		return obs, nil
	}
	if err != nil {
		return OpenObservation{}, fmt.Errorf("no se pudo inspeccionar %s: %w", reposDir, err)
	}
	defer syscall.Close(reposFD)
	for _, name := range repos {
		entry, err := statAtNoFollow(reposFD, name)
		if err != nil {
			return OpenObservation{}, fmt.Errorf("no se pudo inspeccionar el repositorio %s: %w", filepath.Join(reposDir, name), err)
		}
		if entry.Exists {
			obs.ExistingRepos[name] = true
		}
	}

	return obs, nil
}

// ErrWorkspaceLink indica que una carpeta que yoby administra dentro de la
// raíz es un enlace simbólico (o algo que no es una carpeta).
var ErrWorkspaceLink = errors.New("carpeta del workspace que no es una carpeta real")

// CheckWorkspacePaths comprueba, sin seguir enlaces, que workspaces/, la
// carpeta del workspace y sus subcarpetas (ADR-0004), si existen, sean
// carpetas reales. `open` la usa antes de modificar nada: la preparación, el
// clonado y .yoby/ escriben por ruta, y así no escriben a través de un enlace
// que ya estaba. No hace falta anclarlas: el contenedor no controla las
// carpetas madre de esos puntos de montaje, así que no puede dejar ahí un
// enlace entre esta comprobación y la escritura (ADR-0022, «Alcance»).
func CheckWorkspacePaths(rootDir string, wsID catalog.ID) error {
	// Una raíz ausente o que no es carpeta la informa ValidateRootObservation.
	if info, err := os.Stat(rootDir); err != nil || !info.IsDir() {
		return nil
	}
	wsDir := filepath.Join(rootDir, "workspaces", wsID.String())
	paths := []string{filepath.Join(rootDir, "workspaces"), wsDir}
	for _, sub := range WorkspaceSubdirs {
		paths = append(paths, filepath.Join(wsDir, sub))
	}
	for _, p := range paths {
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("no se pudo inspeccionar %s: %w", p, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s es un enlace simbólico; yoby no escribe a través de enlaces bajo su raíz, reemplázalo por una carpeta", ErrWorkspaceLink, p)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: %s no es una carpeta", ErrWorkspaceLink, p)
		}
	}
	return nil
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

// ContainerIDLabels devuelve las tres etiquetas de identidad del contenedor
// (`yoby.workspace`, `yoby.project`, `yoby.owner`).
func ContainerIDLabels(wsID, projID catalog.ID, ownerUID int) map[string]string {
	return map[string]string{
		LabelWorkspace: wsID.String(),
		LabelProject:   projID.String(),
		LabelOwner:     strconv.Itoa(ownerUID),
	}
}

// addUserDirs agrega las carpetas de user/ que comparten los workspaces del
// target: la del perfil, la de su agente SSH, user/mise/, user/profile/,
// user/agents/, user/home/, user/identity-home/ y la del perfil dentro de ella,
// con 0700. La del agente va fuera de la del perfil (ADR-0022).
func addUserDirs(p *plan.Plan, tgt target.Resolved, identityID catalog.ID) {
	rootDir := tgt.RootDir
	p.Add(
		plan.MkdirStep{Path: tgt.IdentityDir(identityID), Perm: 0o700},
		plan.MkdirStep{Path: tgt.SSHAgentDir(identityID), Perm: 0o700},
		plan.MkdirStep{Path: MiseDataDir(rootDir), Perm: 0o700},
		plan.MkdirStep{Path: ProfileDir(rootDir), Perm: 0o700},
		plan.MkdirStep{Path: agent.NewLayout(rootDir).Dir, Perm: 0o700},
		plan.MkdirStep{Path: UserHomeDir(rootDir), Perm: 0o700},
		plan.MkdirStep{Path: IdentityHomesDir(rootDir), Perm: 0o700},
		plan.MkdirStep{Path: IdentityHomeDir(rootDir, identityID), Perm: 0o700},
	)
}

// addWorkspaceStructure agrega la estructura de carpetas del workspace, con la
// raíz con 0700 primero, y la carpeta de cada carpeta persistente en su nivel,
// seguida de un punto de control. `lanes/` se crea anclada a la raíz del
// target (ADR-0017).
func addWorkspaceStructure(p *plan.Plan, tgt target.Resolved, identityID, wsID catalog.ID, persist []catalog.PersistDir) {
	rootDir := tgt.RootDir
	wsDir := tgt.WorkspaceDir(wsID)
	p.Add(plan.MkdirStep{Path: rootDir, Perm: 0o700}, target.RootFormatStep(rootDir))
	addUserDirs(p, tgt, identityID)
	p.Add(
		plan.MkdirStep{Path: wsDir, Perm: 0o755},
	)
	for _, sub := range WorkspaceSubdirs {
		if sub == "lanes" {
			p.Add(plan.AnchoredMkdirStep{
				Root: rootDir,
				Rel:  path.Join("workspaces", wsID.String(), "lanes"),
				Perm: 0o755,
			})
			continue
		}
		p.Add(plan.MkdirStep{Path: filepath.Join(wsDir, sub), Perm: 0o755})
	}
	// Cada carpeta persistente es el punto de montaje: sus madres en
	// user/home/, user/identity-home/ o home/ no se montan (ADR-0026 y ADR-0032).
	for _, d := range sortedPersist(persist) {
		p.Add(plan.MkdirStep{Path: PersistSource(rootDir, wsDir, identityID, d), Perm: 0o755})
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
	RootDir      string
	Origins      map[string]string
	CloneNonce   string
	// Remote: el agente es el del host, reenviado; CloneEnv es su entorno.
	Remote   bool
	CloneEnv map[string]string
}

// addMissingClones agrega el agente temporal y el clonado de los repositorios
// que faltan, en la carpeta privada y con su publicación en `repositories/`
// (ADR-0021), con un punto de control tras cada uno, y detiene el agente antes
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

	var agentPlan identity.AgentPlanResult
	gitEnv := in.CloneEnv
	if !in.Remote {
		var err error
		agentPlan, err = identity.BuildAgentPlan(identity.AgentPlanInput{
			AgentDir:     in.AgentDir,
			AgentAlive:   in.AgentAlive,
			Keys:         in.IdentityKeys,
			SSHConfigDir: in.SSHConfigDir,
			HomeDir:      in.HomeDir,
		})
		if err != nil {
			return nil, err
		}
		gitEnv = agentPlan.GitEnv
	}
	origins := make([]string, len(missingIndices))
	for i, idx := range missingIndices {
		origin, err := cloneOrigin(repos[idx], in.Origins)
		if err != nil {
			return nil, err
		}
		origins[i] = origin
	}
	p.Add(agentPlan.Plan.Steps...)
	p.AddAlways(agentPlan.Plan.AlwaysSteps...)
	p.Add(plan.PrepareClonesStep{Root: in.RootDir, Rel: workspaceRel(in.Workspace.ID())})

	var planned []PlannedRepo
	for i, idx := range missingIndices {
		repo := repos[idx]
		isPrimary := idx == 0
		branch := ""
		if isPrimary {
			branch = in.Workspace.Branch()
		}
		addPrivateClone(p, privateClone{
			RootDir:      in.RootDir,
			WorkspaceID:  in.Workspace.ID(),
			WorkspaceDir: in.WorkspaceDir,
			Repo:         repo,
			Origin:       origins[i],
			Nonce:        in.CloneNonce,
			Env:          gitEnv,
			Branch:       branch,
		})
		p.Add(plan.CheckpointStep{Label: "repo:" + repo.Name()})
		planned = append(planned, PlannedRepo{
			Name:      repo.Name(),
			URL:       origins[i],
			Dir:       filepath.Join(in.WorkspaceDir, "repositories", repo.Name()),
			IsPrimary: isPrimary,
		})
	}

	// Detener el agente temporal antes de levantar el contenedor para que ningún
	// proceso del contenedor alcance sus llaves durante el arranque (I2). El
	// AgentStopStep en AlwaysSteps se mantiene como red de seguridad ante fallos.
	if !in.Remote && !in.AgentAlive {
		p.Add(plan.AgentStopStep{
			SocketPath: agentPlan.SocketPath,
			LinkPath:   agentPlan.LinkPath,
		})
	}
	return planned, nil
}
