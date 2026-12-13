package workspace

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

const (
	LaneBranchPrefix  = "lane/"
	LaneSessionPrefix = "lane--"

	LaneStatusComplete   = "complete"
	LaneStatusIncomplete = "incomplete"
)

// LaneError es un error de dominio puro de lanes con su código estable de CLI.
type LaneError struct {
	Code    string
	Message string
}

func (e *LaneError) Error() string { return e.Message }

// ParseLaneName valida el nombre de una lane en kebab-case.
func ParseLaneName(raw string) (catalog.ID, error) {
	id, err := catalog.ParseID(raw)
	if err != nil {
		return catalog.ID{}, fmt.Errorf("nombre de lane inválido %q: usa kebab-case (letras minúsculas, dígitos y guiones)", raw)
	}
	return id, nil
}

// LaneBranch devuelve la rama local de la lane (`lane/<nombre>`).
func LaneBranch(lane catalog.ID) string {
	return LaneBranchPrefix + lane.String()
}

// LaneFullRef devuelve la referencia completa `refs/heads/lane/<nombre>`.
func LaneFullRef(lane catalog.ID) string {
	return "refs/heads/" + LaneBranch(lane)
}

// LaneSessionName devuelve el nombre estable de la sesión de zellij de la lane
// (`lane--<nombre>`), distinto de la sesión principal (`<ws>`) (ADR-0017).
func LaneSessionName(lane catalog.ID) string {
	return LaneSessionPrefix + lane.String()
}

// LaneDir devuelve `<wsDir>/lanes/<nombre>`.
func LaneDir(workspaceDir string, lane catalog.ID) string {
	return filepath.Join(workspaceDir, "lanes", lane.String())
}

// LaneRepoDir devuelve `<wsDir>/lanes/<nombre>/<repo>`.
func LaneRepoDir(workspaceDir string, lane catalog.ID, repo string) string {
	return filepath.Join(workspaceDir, "lanes", lane.String(), repo)
}

// ContainerLaneRepoDir devuelve `/workspace/lanes/<nombre>/<repo>`.
func ContainerLaneRepoDir(lane catalog.ID, repo string) string {
	return path.Join(ContainerLanesDir, lane.String(), repo)
}

// ContainerLaneWorkDir devuelve el directorio de trabajo inicial de la sesión
// de la lane: el repositorio principal bajo `/workspace/lanes/<nombre>/`.
func ContainerLaneWorkDir(project catalog.Project, lane catalog.ID) string {
	if repos := project.Repositories(); len(repos) > 0 {
		return ContainerLaneRepoDir(lane, repos[0].Name())
	}
	return path.Join(ContainerLanesDir, lane.String())
}

// LaneWorktreeEntry es la vista pura de una entrada de `git worktree list`.
type LaneWorktreeEntry struct {
	Path           string
	HEAD           string
	Branch         string
	Detached       bool
	Bare           bool
	Locked         bool
	LockedReason   string
	Prunable       bool
	PrunableReason string
	Missing        bool
}

// LaneWorktreeStatus es el estado de limpieza observado sobre un worktree.
type LaneWorktreeStatus struct {
	DirtyFiles     []string
	IgnoredFiles   []string
	IndexFlagFiles []string
	InProgressOps  []string
}

func (s LaneWorktreeStatus) Clean() bool {
	return len(s.DirtyFiles) == 0 && len(s.IgnoredFiles) == 0 &&
		len(s.IndexFlagFiles) == 0 && len(s.InProgressOps) == 0
}

// LaneRepoObservation resume lo observado en el clon principal de un repo.
type LaneRepoObservation struct {
	Name                string
	RepoDir             string
	IsPrimary           bool
	Declared            bool
	Worktrees           []LaneWorktreeEntry
	LaneBranchExists    bool
	LaneBranchOID       string
	LanePrefixRefExists bool
	BaseCommit          string
	BaseRev             string
	BaseMissing         bool
}

// LaneDirEntry describe una entrada observada dentro de `lanes/<nombre>/`.
type LaneDirEntry struct {
	Name string
	Path string
}

// LaneOpenMode indica qué operación realiza `lane open`.
type LaneOpenMode string

const (
	LaneOpenCreate LaneOpenMode = "create"
	LaneOpenResume LaneOpenMode = "resume"
	LaneOpenReuse  LaneOpenMode = "reuse"
)

// LanePlannedWorktree resume un worktree de la lane resultante.
type LanePlannedWorktree struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	Created    bool   `json:"created,omitempty"`
}

// LaneOpenPlanInput agrupa los datos observados para planear `lane open` o
// validar `attach --lane`.
type LaneOpenPlanInput struct {
	RootDir           string
	WorkspaceID       catalog.ID
	WorkspaceDir      string
	CanonicalLanesDir string
	Project           catalog.Project
	Lane              catalog.ID
	From              string
	Resume            bool
	Repos             []LaneRepoObservation
	LaneDirExists     bool
	LaneDirIsDir      bool
	LaneDirEntries    []LaneDirEntry
}

// LaneOpenPlanResult es el plan puro de `lane open`.
type LaneOpenPlanResult struct {
	Mode              LaneOpenMode
	NeedsCleanSession bool
	Plan              plan.Plan
	Worktrees         []LanePlannedWorktree
}

// PlanLaneOpen valida el estado observado y arma el plan de creación,
// reapertura o reutilización de una lane (ADR-0017).
func PlanLaneOpen(in LaneOpenPlanInput) (LaneOpenPlanResult, error) {
	declaredRepos := in.Project.Repositories()
	if len(declaredRepos) == 0 {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.no_repositories",
			Message: fmt.Sprintf("el proyecto %s no declara repositorios para crear lanes", in.Project.ID()),
		}
	}
	if in.LaneDirExists && !in.LaneDirIsDir {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.path_conflict",
			Message: fmt.Sprintf("la ruta %s existe y no es un directorio", LaneDir(in.WorkspaceDir, in.Lane)),
		}
	}

	bases := hostLaneBaseDirs(in.WorkspaceDir, in.CanonicalLanesDir)
	expectedRef := LaneFullRef(in.Lane)
	expectedBranch := LaneBranch(in.Lane)

	type registeredMatch struct {
		repo  LaneRepoObservation
		entry LaneWorktreeEntry
		rel   string
	}
	var allMatches []registeredMatch
	byDeclaredRepo := make(map[string][]registeredMatch, len(declaredRepos))
	branchInUseBy := make(map[string]string)

	for _, r := range in.Repos {
		for _, wt := range r.Worktrees {
			laneName, rel, ok := splitLaneWorktreePath(wt.Path, bases)
			if ok && laneName == in.Lane.String() {
				m := registeredMatch{repo: r, entry: wt, rel: rel}
				allMatches = append(allMatches, m)
				if r.Declared {
					byDeclaredRepo[r.Name] = append(byDeclaredRepo[r.Name], m)
				}
				continue
			}
			if r.Declared && !wt.Detached && wt.Branch == expectedRef {
				branchInUseBy[r.Name] = wt.Path
			}
		}
	}

	// Cualquier entrada en lanes/<lane>/ que no corresponda a un worktree
	// registrado de esta lane es un conflicto de ruta.
	registeredNames := make(map[string]bool, len(allMatches))
	for _, m := range allMatches {
		top := strings.SplitN(m.rel, "/", 2)[0]
		if top != "" {
			registeredNames[top] = true
		}
	}
	for _, entry := range in.LaneDirEntries {
		if !registeredNames[entry.Name] {
			return LaneOpenPlanResult{}, &LaneError{
				Code:    "lane.path_conflict",
				Message: fmt.Sprintf("la ruta %s contiene datos sin registrar como worktree de la lane %s", entry.Path, in.Lane),
			}
		}
	}

	// Comprobar integridad de los worktrees registrados bajo lanes/<lane>/.
	var problems []string
	for _, m := range allMatches {
		switch {
		case !m.repo.Declared:
			problems = append(problems, fmt.Sprintf("%s (repositorio no declarado en el proyecto)", m.repo.Name))
		case m.rel != m.repo.Name:
			problems = append(problems, fmt.Sprintf("%s (ruta inesperada %s)", m.repo.Name, m.entry.Path))
		case m.entry.Prunable || m.entry.Missing:
			problems = append(problems, fmt.Sprintf("%s (checkout ausente en %s)", m.repo.Name, m.entry.Path))
		case m.entry.Detached:
			problems = append(problems, fmt.Sprintf("%s (en HEAD separado)", m.repo.Name))
		case m.entry.Branch != expectedRef:
			problems = append(problems, fmt.Sprintf("%s (en rama %s, se esperaba %s)", m.repo.Name, strings.TrimPrefix(m.entry.Branch, "refs/heads/"), expectedBranch))
		}
	}
	if len(problems) > 0 {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.incomplete",
			Message: fmt.Sprintf("la lane %s está incompleta o alterada: %s", in.Lane, strings.Join(problems, "; ")),
		}
	}

	declaredByName := make(map[string]LaneRepoObservation, len(declaredRepos))
	for _, r := range in.Repos {
		if r.Declared {
			declaredByName[r.Name] = r
		}
	}

	var missingOpen []string
	for _, decl := range declaredRepos {
		matches := byDeclaredRepo[decl.Name()]
		if len(matches) == 0 {
			missingOpen = append(missingOpen, decl.Name())
		} else if len(matches) > 1 {
			return LaneOpenPlanResult{}, &LaneError{
				Code:    "lane.incomplete",
				Message: fmt.Sprintf("la lane %s tiene múltiples worktrees registrados para %s", in.Lane, decl.Name()),
			}
		}
	}

	// Caso 1: parcialmente abierta.
	if len(allMatches) > 0 && len(missingOpen) > 0 {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.incomplete",
			Message: fmt.Sprintf("la lane %s está incompleta; faltan worktrees para: %s", in.Lane, strings.Join(missingOpen, ", ")),
		}
	}

	// Caso 2: ya está completamente abierta con las ramas esperadas.
	if len(allMatches) > 0 && len(missingOpen) == 0 {
		if in.From != "" {
			return LaneOpenPlanResult{}, &LaneError{
				Code:    "lane.already_open",
				Message: fmt.Sprintf("la lane %s ya está abierta; --from solo se admite al crear una lane nueva", in.Lane),
			}
		}
		worktrees := make([]LanePlannedWorktree, 0, len(declaredRepos))
		for _, decl := range declaredRepos {
			worktrees = append(worktrees, LanePlannedWorktree{
				Repository: decl.Name(),
				Path:       LaneRepoDir(in.WorkspaceDir, in.Lane, decl.Name()),
				Branch:     expectedBranch,
			})
		}
		return LaneOpenPlanResult{
			Mode:              LaneOpenReuse,
			NeedsCleanSession: false,
			Worktrees:         worktrees,
		}, nil
	}

	// Caso 3: reapertura de una lane cerrada (`--resume`).
	if in.Resume {
		var missingBranches []string
		for _, decl := range declaredRepos {
			r := declaredByName[decl.Name()]
			if !r.LaneBranchExists {
				missingBranches = append(missingBranches, fmt.Sprintf("%s (%s)", decl.Name(), expectedBranch))
			}
		}
		if len(missingBranches) > 0 {
			return LaneOpenPlanResult{}, &LaneError{
				Code:    "lane.incomplete",
				Message: fmt.Sprintf("no se puede retomar la lane %s; faltan ramas: %s", in.Lane, strings.Join(missingBranches, ", ")),
			}
		}
		for _, decl := range declaredRepos {
			if usedAt := branchInUseBy[decl.Name()]; usedAt != "" {
				return LaneOpenPlanResult{}, &LaneError{
					Code:    "lane.branch_in_use",
					Message: fmt.Sprintf("la rama %s de %s está en uso en el worktree %s", expectedBranch, decl.Name(), usedAt),
				}
			}
		}
		var p plan.Plan
		p.Add(plan.AnchoredMkdirStep{
			Root: in.RootDir,
			Rel:  path.Join("workspaces", in.WorkspaceID.String(), "lanes", in.Lane.String()),
			Perm: 0o755,
		})
		worktrees := make([]LanePlannedWorktree, 0, len(declaredRepos))
		for _, decl := range declaredRepos {
			r := declaredByName[decl.Name()]
			wtDir := LaneRepoDir(in.WorkspaceDir, in.Lane, decl.Name())
			p.Add(plan.GitWorktreeAddStep{
				RepoDir:      r.RepoDir,
				WorktreeDir:  wtDir,
				Branch:       expectedBranch,
				CreateBranch: false,
			})
			worktrees = append(worktrees, LanePlannedWorktree{
				Repository: decl.Name(),
				Path:       wtDir,
				Branch:     expectedBranch,
				Created:    true,
			})
		}
		return LaneOpenPlanResult{
			Mode:              LaneOpenResume,
			NeedsCleanSession: true,
			Plan:              p,
			Worktrees:         worktrees,
		}, nil
	}

	// Caso 4: creación nueva (sin `--resume`).
	for _, decl := range declaredRepos {
		r := declaredByName[decl.Name()]
		if r.LanePrefixRefExists {
			return LaneOpenPlanResult{}, &LaneError{
				Code:    "lane.branch_exists",
				Message: fmt.Sprintf("el repositorio %s tiene la rama local %q (refs/heads/lane), que impide crear %s", decl.Name(), "lane", expectedBranch),
			}
		}
	}
	var existingBranches []string
	allReusable := true
	for _, decl := range declaredRepos {
		r := declaredByName[decl.Name()]
		if r.LaneBranchExists {
			existingBranches = append(existingBranches, decl.Name())
			if branchInUseBy[decl.Name()] != "" {
				allReusable = false
			}
		} else {
			allReusable = false
		}
	}
	if len(existingBranches) > 0 {
		msg := fmt.Sprintf("la rama %s ya existe en: %s", expectedBranch, strings.Join(existingBranches, ", "))
		if allReusable {
			msg += fmt.Sprintf("; usa `yoby lane open %s %s --resume` para retomarla", in.WorkspaceID, in.Lane)
		}
		return LaneOpenPlanResult{}, &LaneError{Code: "lane.branch_exists", Message: msg}
	}

	for _, decl := range declaredRepos {
		r := declaredByName[decl.Name()]
		if r.BaseMissing || r.BaseCommit == "" {
			rev := r.BaseRev
			if rev == "" {
				rev = "HEAD"
			}
			return LaneOpenPlanResult{}, &LaneError{
				Code:    "lane.base_not_found",
				Message: fmt.Sprintf("no se pudo resolver la base %q a un commit válido en el repositorio %s", rev, decl.Name()),
			}
		}
	}

	var p plan.Plan
	p.Add(plan.AnchoredMkdirStep{
		Root: in.RootDir,
		Rel:  path.Join("workspaces", in.WorkspaceID.String(), "lanes", in.Lane.String()),
		Perm: 0o755,
	})
	worktrees := make([]LanePlannedWorktree, 0, len(declaredRepos))
	for _, decl := range declaredRepos {
		r := declaredByName[decl.Name()]
		wtDir := LaneRepoDir(in.WorkspaceDir, in.Lane, decl.Name())
		p.Add(plan.GitWorktreeAddStep{
			RepoDir:      r.RepoDir,
			WorktreeDir:  wtDir,
			Branch:       expectedBranch,
			CreateBranch: true,
			StartCommit:  r.BaseCommit,
			RecordBase:   true,
		})
		worktrees = append(worktrees, LanePlannedWorktree{
			Repository: decl.Name(),
			Path:       wtDir,
			Branch:     expectedBranch,
			Created:    true,
		})
	}
	return LaneOpenPlanResult{
		Mode:              LaneOpenCreate,
		NeedsCleanSession: true,
		Plan:              p,
		Worktrees:         worktrees,
	}, nil
}

// ValidateLaneForAttach comprueba que una lane exista, esté completa y sin
// alteraciones para `yoby attach <ws> --lane <nombre>`.
func ValidateLaneForAttach(in LaneOpenPlanInput) (LaneOpenPlanResult, error) {
	declaredRepos := in.Project.Repositories()
	if len(declaredRepos) == 0 {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.no_repositories",
			Message: fmt.Sprintf("el proyecto %s no declara repositorios", in.Project.ID()),
		}
	}
	if in.LaneDirExists && !in.LaneDirIsDir {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.path_conflict",
			Message: fmt.Sprintf("la ruta %s existe y no es un directorio", LaneDir(in.WorkspaceDir, in.Lane)),
		}
	}
	bases := hostLaneBaseDirs(in.WorkspaceDir, in.CanonicalLanesDir)
	hasAny := false
	for _, r := range in.Repos {
		for _, wt := range r.Worktrees {
			if laneName, _, ok := splitLaneWorktreePath(wt.Path, bases); ok && laneName == in.Lane.String() {
				hasAny = true
				break
			}
		}
	}
	if !hasAny && len(in.LaneDirEntries) == 0 {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.not_found",
			Message: fmt.Sprintf("la lane %s no existe en %s; ábrela con `yoby lane open %s %s`", in.Lane, in.WorkspaceID, in.WorkspaceID, in.Lane),
		}
	}
	// PlanLaneOpen valida entradas ajenas, integridad y completitud; con From=""
	// y Resume=false, si está completa devuelve LaneOpenReuse.
	in.From = ""
	in.Resume = false
	res, err := PlanLaneOpen(in)
	if err != nil {
		return LaneOpenPlanResult{}, err
	}
	if res.Mode != LaneOpenReuse {
		return LaneOpenPlanResult{}, &LaneError{
			Code:    "lane.not_found",
			Message: fmt.Sprintf("la lane %s no existe en %s; ábrela con `yoby lane open %s %s`", in.Lane, in.WorkspaceID, in.WorkspaceID, in.Lane),
		}
	}
	return res, nil
}

// LaneWorktreeSummary resume un worktree descubierto por `lane list`.
type LaneWorktreeSummary struct {
	Repository  string                    `json:"repository"`
	Path        string                    `json:"path"`
	Branch      string                    `json:"branch,omitempty"`
	Detached    bool                      `json:"detached,omitempty"`
	HEAD        string                    `json:"head,omitempty"`
	Locked      bool                      `json:"locked,omitempty"`
	Prunable    bool                      `json:"prunable,omitempty"`
	Missing     bool                      `json:"missing,omitempty"`
	Expected    bool                      `json:"expected"`
	Integration LaneListIntegrationStatus `json:"integration,omitempty"`
}

// LaneSummary resume una lane descubierta por `lane list`.
type LaneSummary struct {
	Name                string                    `json:"name"`
	Status              string                    `json:"status"`
	Integration         LaneListIntegrationStatus `json:"integration,omitempty"`
	Worktrees           []LaneWorktreeSummary     `json:"worktrees"`
	MissingRepositories []string                  `json:"missing_repositories,omitempty"`
}

// LaneListInput agrupa lo observado en disco para `yoby lane list <ws>`.
type LaneListInput struct {
	WorkspaceDir      string
	CanonicalLanesDir string
	Project           catalog.Project
	Repos             []LaneRepoObservation
}

// BuildLaneList construye la lista ordenada y determinista de lanes
// registradas bajo `lanes/`, incluidas las manuales, parciales o prunable.
func BuildLaneList(in LaneListInput) []LaneSummary {
	bases := laneBaseDirs(in.WorkspaceDir, in.CanonicalLanesDir)
	hostBases := hostLaneBaseDirs(in.WorkspaceDir, in.CanonicalLanesDir)
	declaredOrder := make(map[string]int)
	declaredNames := make([]string, 0, len(in.Project.Repositories()))
	for i, r := range in.Project.Repositories() {
		declaredOrder[r.Name()] = i
		declaredNames = append(declaredNames, r.Name())
	}

	type laneAcc struct {
		worktrees   []LaneWorktreeSummary
		seenRepos   map[string]int
		allExpected bool
	}
	grouped := map[string]*laneAcc{}

	for _, r := range in.Repos {
		for _, wt := range r.Worktrees {
			laneName, _, ok := splitLaneWorktreePath(wt.Path, bases)
			if !ok {
				continue
			}
			acc := grouped[laneName]
			if acc == nil {
				acc = &laneAcc{seenRepos: map[string]int{}, allExpected: true}
				grouped[laneName] = acc
			}
			expectedRef := "refs/heads/" + LaneBranchPrefix + laneName
			_, isDeclared := declaredOrder[r.Name]
			hostLane, hostRel, inHostWorkspace := splitLaneWorktreePath(wt.Path, hostBases)
			missing := wt.Prunable || wt.Missing
			expected := inHostWorkspace && hostLane == laneName && hostRel == r.Name && isDeclared && !wt.Detached && !missing && wt.Branch == expectedRef
			if !expected {
				acc.allExpected = false
			}
			acc.seenRepos[r.Name]++
			if acc.seenRepos[r.Name] > 1 {
				acc.allExpected = false
			}
			acc.worktrees = append(acc.worktrees, LaneWorktreeSummary{
				Repository: r.Name,
				Path:       wt.Path,
				Branch:     strings.TrimPrefix(wt.Branch, "refs/heads/"),
				Detached:   wt.Detached,
				HEAD:       wt.HEAD,
				Locked:     wt.Locked,
				Prunable:   wt.Prunable,
				Missing:    missing,
				Expected:   expected,
			})
		}
	}

	names := make([]string, 0, len(grouped))
	for name := range grouped {
		names = append(names, name)
	}
	slices.Sort(names)

	out := make([]LaneSummary, 0, len(names))
	for _, name := range names {
		acc := grouped[name]
		// Orden estable: repos declarados en orden del proyecto, luego no declarados alfabéticamente.
		slices.SortFunc(acc.worktrees, func(a, b LaneWorktreeSummary) int {
			oa, oka := declaredOrder[a.Repository]
			ob, okb := declaredOrder[b.Repository]
			switch {
			case oka && okb && oa != ob:
				return oa - ob
			case oka != okb:
				if oka {
					return -1
				}
				return 1
			case a.Repository != b.Repository:
				return strings.Compare(a.Repository, b.Repository)
			default:
				return strings.Compare(a.Path, b.Path)
			}
		})
		var missing []string
		for _, decl := range declaredNames {
			if acc.seenRepos[decl] == 0 {
				missing = append(missing, decl)
			}
		}
		status := LaneStatusComplete
		if len(declaredNames) == 0 || len(missing) > 0 || !acc.allExpected {
			status = LaneStatusIncomplete
		}
		out = append(out, LaneSummary{
			Name:                name,
			Status:              status,
			Worktrees:           acc.worktrees,
			MissingRepositories: missing,
		})
	}
	return out
}

// LaneCloseObservation es un worktree registrado de la lane con su estado de
// limpieza ya observado.
type LaneCloseObservation struct {
	Repository string
	RepoDir    string
	Entry      LaneWorktreeEntry
	Status     LaneWorktreeStatus
}

// LaneClosePlanInput agrupa los datos observados para validar y planear el
// cierre seguro de una lane.
type LaneClosePlanInput struct {
	RootDir           string
	WorkspaceID       catalog.ID
	WorkspaceDir      string
	CanonicalLanesDir string
	Project           catalog.Project
	Lane              catalog.ID
	Worktrees         []LaneCloseObservation
	LaneDirExists     bool
	LaneDirIsDir      bool
	LaneDirEntries    []LaneDirEntry
}

// LaneCloseTarget describe un worktree aprobado para retirarse.
type LaneCloseTarget struct {
	Repository  string `json:"repository"`
	RepoDir     string `json:"-"`
	WorktreeDir string `json:"path"`
	Branch      string `json:"branch"`
	HEAD        string `json:"head,omitempty"`
	Step        plan.GitWorktreeRemoveStep
}

// LaneClosePlanResult es el plan puro para cerrar una lane.
type LaneClosePlanResult struct {
	Targets        []LaneCloseTarget
	CleanupDirStep plan.AnchoredRmdirStep
}

// PlanLaneClose comprueba todos los worktrees de la lane y las entradas ajenas
// de `lanes/<nombre>/` antes de permitir retirar nada (ADR-0017).
func PlanLaneClose(in LaneClosePlanInput) (LaneClosePlanResult, error) {
	if in.LaneDirExists && !in.LaneDirIsDir {
		return LaneClosePlanResult{}, &LaneError{
			Code:    "lane.path_conflict",
			Message: fmt.Sprintf("la ruta %s existe y no es un directorio", LaneDir(in.WorkspaceDir, in.Lane)),
		}
	}
	bases := hostLaneBaseDirs(in.WorkspaceDir, in.CanonicalLanesDir)
	expectedRef := LaneFullRef(in.Lane)
	expectedBranch := LaneBranch(in.Lane)
	declaredOrder := make(map[string]int, len(in.Project.Repositories()))
	for i, r := range in.Project.Repositories() {
		declaredOrder[r.Name()] = i
	}

	registeredNames := make(map[string]bool, len(in.Worktrees))
	for _, wt := range in.Worktrees {
		laneName, rel, ok := splitLaneWorktreePath(wt.Entry.Path, bases)
		_, isDeclared := declaredOrder[wt.Repository]
		if !ok || laneName != in.Lane.String() || !isDeclared || rel != wt.Repository {
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.path_conflict",
				Message: fmt.Sprintf("el worktree de %s en %s no corresponde a la ruta esperada de la lane %s (%s); revísalo manualmente antes de cerrar", wt.Repository, wt.Entry.Path, in.Lane, LaneRepoDir(in.WorkspaceDir, in.Lane, wt.Repository)),
			}
		}
		registeredNames[wt.Repository] = true
	}
	for _, entry := range in.LaneDirEntries {
		if !registeredNames[entry.Name] {
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.path_conflict",
				Message: fmt.Sprintf("la carpeta de la lane %s contiene una entrada ajena %s; retírala antes de cerrar", in.Lane, entry.Path),
			}
		}
	}
	if len(in.Worktrees) == 0 {
		return LaneClosePlanResult{}, &LaneError{
			Code:    "lane.not_found",
			Message: fmt.Sprintf("la lane %s no tiene worktrees registrados en %s", in.Lane, in.WorkspaceID),
		}
	}

	ordered := slices.Clone(in.Worktrees)
	slices.SortFunc(ordered, func(a, b LaneCloseObservation) int {
		oa, oka := declaredOrder[a.Repository]
		ob, okb := declaredOrder[b.Repository]
		switch {
		case oka && okb && oa != ob:
			return oa - ob
		case oka != okb:
			if oka {
				return -1
			}
			return 1
		case a.Repository != b.Repository:
			return strings.Compare(a.Repository, b.Repository)
		default:
			return strings.Compare(a.Entry.Path, b.Entry.Path)
		}
	})

	targets := make([]LaneCloseTarget, 0, len(ordered))
	for _, wt := range ordered {
		if wt.Entry.Prunable || wt.Entry.Missing {
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.incomplete",
				Message: fmt.Sprintf("el worktree de %s en %s está registrado pero su carpeta no existe; revísalo manualmente sin podarlo automáticamente", wt.Repository, wt.Entry.Path),
			}
		}
		if wt.Entry.Locked {
			reason := ""
			if wt.Entry.LockedReason != "" {
				reason = fmt.Sprintf(" (%s)", wt.Entry.LockedReason)
			}
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.dirty",
				Message: fmt.Sprintf("el worktree de %s en %s está bloqueado%s", wt.Repository, wt.Entry.Path, reason),
			}
		}
		if wt.Entry.Detached {
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.dirty",
				Message: fmt.Sprintf("el worktree de %s en %s está en HEAD separado; revísalo antes de cerrar la lane", wt.Repository, wt.Entry.Path),
			}
		}
		if wt.Entry.Branch != expectedRef {
			actual := strings.TrimPrefix(wt.Entry.Branch, "refs/heads/")
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.dirty",
				Message: fmt.Sprintf("el worktree de %s en %s está en la rama %q en lugar de %q", wt.Repository, wt.Entry.Path, actual, expectedBranch),
			}
		}
		if !wt.Status.Clean() {
			return LaneClosePlanResult{}, &LaneError{
				Code:    "lane.dirty",
				Message: fmt.Sprintf("no se puede cerrar la lane %s porque %s tiene trabajo pendiente: %s", in.Lane, wt.Repository, describeDirtyStatus(wt.Status)),
			}
		}
		targets = append(targets, LaneCloseTarget{
			Repository:  wt.Repository,
			RepoDir:     wt.RepoDir,
			WorktreeDir: wt.Entry.Path,
			Branch:      expectedBranch,
			HEAD:        wt.Entry.HEAD,
			Step: plan.GitWorktreeRemoveStep{
				RepoDir:     wt.RepoDir,
				WorktreeDir: wt.Entry.Path,
			},
		})
	}

	return LaneClosePlanResult{
		Targets: targets,
		CleanupDirStep: plan.AnchoredRmdirStep{
			Root:           in.RootDir,
			Rel:            path.Join("workspaces", in.WorkspaceID.String(), "lanes", in.Lane.String()),
			IgnoreNotEmpty: true,
		},
	}, nil
}

func describeDirtyStatus(st LaneWorktreeStatus) string {
	var parts []string
	if len(st.InProgressOps) > 0 {
		parts = append(parts, "operación Git en curso ("+strings.Join(st.InProgressOps, ", ")+")")
	}
	if len(st.DirtyFiles) > 0 {
		parts = append(parts, fmt.Sprintf("cambios o archivos sin commit (%s)", summarizeNames(st.DirtyFiles)))
	}
	if len(st.IgnoredFiles) > 0 {
		parts = append(parts, fmt.Sprintf("archivos ignorados presentes (%s)", summarizeNames(st.IgnoredFiles)))
	}
	if len(st.IndexFlagFiles) > 0 {
		parts = append(parts, fmt.Sprintf("archivos con marcas de índice que ocultan cambios (%s)", summarizeNames(st.IndexFlagFiles)))
	}
	return strings.Join(parts, "; ")
}

func summarizeNames(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s y %d más", strings.Join(names[:3], ", "), len(names)-3)
}

func hostLaneBaseDirs(workspaceDir, canonicalLanesDir string) []string {
	return uniqueCleanPaths(
		filepath.Join(workspaceDir, "lanes"),
		canonicalLanesDir,
	)
}

func laneBaseDirs(workspaceDir, canonicalLanesDir string) []string {
	return uniqueCleanPaths(
		filepath.Join(workspaceDir, "lanes"),
		canonicalLanesDir,
		ContainerLanesDir,
	)
}

// SplitLaneWorktreePath indica si wtPath cae dentro de `lanes/<lane>/<rel>`
// (incluyendo la ruta interna del contenedor para descubrimiento y rechazo).
func SplitLaneWorktreePath(wtPath, workspaceDir, canonicalLanesDir string) (laneName, rel string, ok bool) {
	return splitLaneWorktreePath(wtPath, laneBaseDirs(workspaceDir, canonicalLanesDir))
}

// SplitHostLaneWorktreePath indica si wtPath cae estrictamente dentro de la
// carpeta `lanes/<lane>/<rel>` del workspace en el host/target actual.
func SplitHostLaneWorktreePath(wtPath, workspaceDir, canonicalLanesDir string) (laneName, rel string, ok bool) {
	return splitLaneWorktreePath(wtPath, hostLaneBaseDirs(workspaceDir, canonicalLanesDir))
}

func splitLaneWorktreePath(wtPath string, bases []string) (laneName, rel string, ok bool) {
	clean := filepath.Clean(wtPath)
	for _, base := range bases {
		r, err := filepath.Rel(base, clean)
		if err != nil {
			continue
		}
		if r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			continue
		}
		slash := filepath.ToSlash(r)
		first, rest, hasRest := strings.Cut(slash, "/")
		if !hasRest || first == "" || rest == "" {
			continue
		}
		return first, rest, true
	}
	return "", "", false
}
