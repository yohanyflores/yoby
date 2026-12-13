package workspace

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// LaneBaseSource indica de dónde se obtuvo la base de origen de una lane en un repo.
type LaneBaseSource string

const (
	LaneBaseSourceNone   LaneBaseSource = ""
	LaneBaseSourceFlag   LaneBaseSource = "flag"
	LaneBaseSourceConfig LaneBaseSource = "config"
	LaneBaseSourceReflog LaneBaseSource = "reflog"
)

// LaneMergeCase distingue si el destino contiene la base de origen (caso A) o no (caso B).
type LaneMergeCase string

const (
	LaneMergeCaseA LaneMergeCase = "A"
	LaneMergeCaseB LaneMergeCase = "B"
)

// LaneDiffStatus es el estado de integración por repositorio en `lane diff`.
type LaneDiffStatus string

const (
	LaneDiffNoBranch   LaneDiffStatus = "sin_rama"
	LaneDiffNoChanges  LaneDiffStatus = "sin_cambios"
	LaneDiffPending    LaneDiffStatus = "pendiente"
	LaneDiffIntegrated LaneDiffStatus = "integrada"
	LaneDiffConflict   LaneDiffStatus = "conflicto"
	LaneDiffBlocked    LaneDiffStatus = "bloqueada"
)

// LaneBlockReason describe por qué un repositorio quedó bloqueado con código estable.
type LaneBlockReason struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// LaneResolvedBase es la base de origen seleccionada y su procedencia.
type LaneResolvedBase struct {
	Commit  string           `json:"commit,omitempty"`
	Source  LaneBaseSource   `json:"source,omitempty"`
	Blocked *LaneBlockReason `json:"-"`
}

// LaneMarkObservation representa una marca `Yoby-Lane:` leída en la historia del destino.
type LaneMarkObservation struct {
	IntegrationCommit    string
	Lane                 string
	LaneCommit           string
	BaseCommit           string
	LaneCommitIsAncestor bool
	IntegrationIsInLane  bool
}

// AncestryRelation declara que Ancestor es ancestro de Descendant en el grafo Git observado.
type AncestryRelation struct {
	Ancestor   string
	Descendant string
}

// LaneHistoryInput agrupa las observaciones puras de un repositorio para elegir
// base, caso A/B, marcas pendientes, ambigüedad, padres del destino virtual y
// linealidad del caso B (ADR-0020).
type LaneHistoryInput struct {
	Repository   string
	Lane         catalog.ID
	TargetBranch string
	TargetOID    string
	LaneTipOID   string

	// Fuentes candidatas de la base de origen (prioridad: flag > config > reflog).
	BaseFlagSet           bool
	BaseFlagRev           string
	BaseFlagCommit        string
	BaseFlagMissing       bool
	RegisteredBaseSet     bool
	RegisteredBaseCommit  string
	RegisteredBaseInvalid bool
	ReflogBaseSet         bool
	ReflogBaseCommit      string
	ReflogBaseInvalid     bool

	// Relaciones de ascendencia observadas por Git.
	BaseIsAncestorOfLane   bool
	TargetContainsBase     bool
	LaneIsAncestorOfTarget bool
	TargetLaneMergeBases   []string
	Marks                  []LaneMarkObservation
	Ancestry               []AncestryRelation
	CaseBMergeCommits      []string
}

// LaneHistoryAnalysis es el resultado puro de analizar la historia de un repo
// antes de crear el destino virtual o ejecutar `merge-tree`.
type LaneHistoryAnalysis struct {
	Base                      LaneResolvedBase
	Case                      LaneMergeCase
	ShortCircuit              LaneDiffStatus
	Blocked                   *LaneBlockReason
	ValidMarks                []LaneMarkObservation
	ReceivedMarks             []LaneMarkObservation
	PendingMarks              []LaneMarkObservation
	PendingLaneCommits        []string
	MaximalPendingCommits     []string
	NeedsVirtualTarget        bool
	VirtualTargetExtraParents []string
	VirtualTargetParents      []string
	LinearityExcludeOIDs      []string
	CommitListExcludeOIDs     []string
}

// ResolveLaneBase resuelve la base de origen de un repositorio en orden:
// `--base` > base registrada (`yobyBase`) > reflog de creación.
func ResolveLaneBase(in LaneHistoryInput) LaneResolvedBase {
	repo := in.Repository
	if repo == "" {
		repo = "el repositorio"
	}
	suggestBase := fmt.Sprintf("indica la base con `--base %s=<revisión>`", repo)

	if in.BaseFlagSet {
		if in.BaseFlagMissing || strings.TrimSpace(in.BaseFlagCommit) == "" {
			rev := in.BaseFlagRev
			if rev == "" {
				rev = "<vacía>"
			}
			return LaneResolvedBase{
				Source: LaneBaseSourceFlag,
				Blocked: &LaneBlockReason{
					Code:    "lane.base_not_found",
					Message: fmt.Sprintf("la revisión %q indicada en --base para %s no resuelve a un commit válido", rev, repo),
				},
			}
		}
		return LaneResolvedBase{
			Commit: in.BaseFlagCommit,
			Source: LaneBaseSourceFlag,
		}
	}

	if in.RegisteredBaseSet {
		if in.RegisteredBaseInvalid || strings.TrimSpace(in.RegisteredBaseCommit) == "" {
			return LaneResolvedBase{
				Source: LaneBaseSourceConfig,
				Blocked: &LaneBlockReason{
					Code:       "lane.base_invalid",
					Message:    fmt.Sprintf("la base registrada de %s no resuelve a un commit válido", repo),
					Suggestion: suggestBase,
				},
			}
		}
		return LaneResolvedBase{
			Commit: in.RegisteredBaseCommit,
			Source: LaneBaseSourceConfig,
		}
	}

	if in.ReflogBaseSet {
		if in.ReflogBaseInvalid || strings.TrimSpace(in.ReflogBaseCommit) == "" {
			return LaneResolvedBase{
				Source: LaneBaseSourceReflog,
				Blocked: &LaneBlockReason{
					Code:       "lane.base_invalid",
					Message:    fmt.Sprintf("la base del reflog de %s no resuelve a un commit válido", repo),
					Suggestion: suggestBase,
				},
			}
		}
		return LaneResolvedBase{
			Commit: in.ReflogBaseCommit,
			Source: LaneBaseSourceReflog,
		}
	}

	return LaneResolvedBase{
		Source: LaneBaseSourceNone,
		Blocked: &LaneBlockReason{
			Code:       "lane.base_unknown",
			Message:    fmt.Sprintf("no se conoce la base de origen de la lane %s en %s", in.Lane, repo),
			Suggestion: suggestBase,
		},
	}
}

// RequiredLaneAncestryQueries devuelve los pares (ancestor, descendant) que
// AnalyzeLaneHistory necesita comprobar en Git para calcular los máximos
// pendientes y evaluar el predicado de ambigüedad.
func RequiredLaneAncestryQueries(baseOID string, mergeBases []string, pendingLaneCommits []string) []AncestryRelation {
	mbs := uniqueNonEmpty(mergeBases)
	pending := uniqueNonEmpty(pendingLaneCommits)

	seen := map[[2]string]bool{}
	var out []AncestryRelation
	add := func(anc, desc string) {
		if anc == "" || desc == "" || anc == desc {
			return
		}
		k := [2]string{anc, desc}
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, AncestryRelation{Ancestor: anc, Descendant: desc})
	}

	for _, p1 := range pending {
		for _, p2 := range pending {
			add(p1, p2)
		}
	}
	for _, mb := range mbs {
		add(mb, baseOID)
		for _, p := range pending {
			add(mb, p)
		}
	}
	return out
}

// AnalyzeLaneHistory ejecuta el núcleo puro de decisión de la integración para
// un repositorio antes de construir el destino virtual o ejecutar `merge-tree`.
func AnalyzeLaneHistory(in LaneHistoryInput) LaneHistoryAnalysis {
	base := ResolveLaneBase(in)
	res := LaneHistoryAnalysis{Base: base}
	if base.Blocked != nil {
		res.Blocked = base.Blocked
		return res
	}

	repo := in.Repository
	if repo == "" {
		repo = "el repositorio"
	}

	// La validez de la base se comprueba siempre antes de decidir por contención.
	if !in.BaseIsAncestorOfLane {
		res.Blocked = &LaneBlockReason{
			Code:       "lane.base_invalid",
			Message:    fmt.Sprintf("la base de origen %s de %s no es ancestro de la rama %s", base.Commit, repo, LaneBranch(in.Lane)),
			Suggestion: fmt.Sprintf("indica la base correcta con `--base %s=<revisión>`", repo),
		}
		return res
	}

	if in.TargetContainsBase {
		res.Case = LaneMergeCaseA
	} else {
		res.Case = LaneMergeCaseB
	}

	// Filtrar marcas válidas y separarlas en recibidas vs pendientes.
	laneName := in.Lane.String()
	tipMarkedValid := false
	var allValidLaneCommits []string
	var pendingLaneCommits []string
	for _, m := range in.Marks {
		if m.Lane != laneName || m.BaseCommit != base.Commit || !m.LaneCommitIsAncestor {
			continue
		}
		res.ValidMarks = append(res.ValidMarks, m)
		allValidLaneCommits = append(allValidLaneCommits, m.LaneCommit)
		if m.LaneCommit == in.LaneTipOID && in.LaneTipOID != "" {
			tipMarkedValid = true
		}
		if m.IntegrationIsInLane {
			res.ReceivedMarks = append(res.ReceivedMarks, m)
		} else {
			res.PendingMarks = append(res.PendingMarks, m)
			pendingLaneCommits = append(pendingLaneCommits, m.LaneCommit)
		}
	}
	res.PendingLaneCommits = uniqueNonEmpty(pendingLaneCommits)

	// Exclusiones para `ListCommits`: destino, base de origen y TODOS los L válidos.
	commitExcludes := make([]string, 0, 2+len(allValidLaneCommits))
	commitExcludes = append(commitExcludes, in.TargetOID, base.Commit)
	commitExcludes = append(commitExcludes, allValidLaneCommits...)
	res.CommitListExcludeOIDs = uniqueNonEmpty(commitExcludes)

	// Prioridad por repo (design.md): base == punta -> sin_cambios; marca válida o contención -> integrada.
	if in.LaneTipOID != "" && in.LaneTipOID == base.Commit {
		res.ShortCircuit = LaneDiffNoChanges
		return res
	}
	if tipMarkedValid || in.LaneIsAncestorOfTarget {
		res.ShortCircuit = LaneDiffIntegrated
		return res
	}

	// Calcular máximos pendientes por ascendencia (los que no son ancestros de otro pendiente).
	anc := newAncestrySet(in.Ancestry)
	for _, p := range res.PendingLaneCommits {
		isMaximal := true
		for _, q := range res.PendingLaneCommits {
			if q != p && anc.isAncestor(p, q) {
				isMaximal = false
				break
			}
		}
		if isMaximal {
			res.MaximalPendingCommits = append(res.MaximalPendingCommits, p)
		}
	}

	// Exclusiones para comprobar linealidad del caso B (siempre disponibles aunque haya ambigüedad).
	linExcludes := make([]string, 0, 2+len(res.PendingLaneCommits))
	linExcludes = append(linExcludes, in.TargetOID, base.Commit)
	linExcludes = append(linExcludes, res.PendingLaneCommits...)
	res.LinearityExcludeOIDs = uniqueNonEmpty(linExcludes)

	// En caso B, la exigencia de linealidad del tramo nuevo (nivel 8, lane.unsupported)
	// se comprueba antes de elegir lane.ambiguous (nivel 9) para no aconsejar un merge
	// sobre el destino cuando el caso B exige rehacer la lane con `--base`.
	if res.Case == LaneMergeCaseB && len(in.CaseBMergeCommits) > 0 {
		res.Blocked = ValidateCaseBLinearity(repo, in.TargetBranch, in.CaseBMergeCommits)
		return res
	}

	// Regla de ambigüedad (ADR-0020 y spec «Historia ambigua»):
	// 1. Con marcas pendientes, cada base de `merge-base --all <destino> <lane>`
	//    debe ser ancestro de la base de origen o de TODOS los máximos pendientes.
	// 2. Guarda de bases cruzadas: más de una base en `merge-base --all` y alguna
	//    marca válida cuyo commit integrado S es ancestro de la lane.
	mergeBases := uniqueNonEmpty(in.TargetLaneMergeBases)
	ambiguous := false
	if len(res.PendingMarks) > 0 {
		for _, mb := range mergeBases {
			if anc.isAncestor(mb, base.Commit) {
				continue
			}
			coveredByAll := len(res.MaximalPendingCommits) > 0
			for _, p := range res.MaximalPendingCommits {
				if !anc.isAncestor(mb, p) {
					coveredByAll = false
					break
				}
			}
			if !coveredByAll {
				ambiguous = true
				break
			}
		}
	}
	if !ambiguous && len(mergeBases) > 1 && len(res.ReceivedMarks) > 0 {
		ambiguous = true
	}
	if ambiguous {
		res.Blocked = buildAmbiguousBlock(repo, in.TargetBranch)
		return res
	}

	// Destino virtual: caso A sin marcas pendientes usa directamente el destino.
	// En caso B o con marcas pendientes, se crea con padres: destino, [base si B], pendientes...
	res.NeedsVirtualTarget = res.Case == LaneMergeCaseB || len(res.PendingLaneCommits) > 0
	var extra []string
	if res.Case == LaneMergeCaseB && base.Commit != in.TargetOID {
		extra = append(extra, base.Commit)
	}
	for _, p := range res.PendingLaneCommits {
		if p != in.TargetOID {
			extra = append(extra, p)
		}
	}
	res.VirtualTargetExtraParents = uniqueNonEmpty(extra)

	parents := make([]string, 0, 1+len(res.VirtualTargetExtraParents))
	parents = append(parents, in.TargetOID)
	parents = append(parents, res.VirtualTargetExtraParents...)
	res.VirtualTargetParents = uniqueNonEmpty(parents)

	return res
}

// ValidateCaseBLinearity exige que el tramo nuevo del caso B no contenga merges.
func ValidateCaseBLinearity(repoName, targetBranch string, tramoMerges []string) *LaneBlockReason {
	if len(tramoMerges) == 0 {
		return nil
	}
	if repoName == "" {
		repoName = "el repositorio"
	}
	targetLabel := "el destino"
	if strings.TrimSpace(targetBranch) != "" {
		targetLabel = targetBranch
	}
	return &LaneBlockReason{
		Code:       "lane.unsupported",
		Message:    fmt.Sprintf("la lane en %s parte de una base que %s no contiene y tiene commits de merge en su tramo nuevo", repoName, targetLabel),
		Suggestion: fmt.Sprintf("rehace los commits de la lane sobre %s e indica la nueva base con `--base %s=<revisión>`", targetLabel, repoName),
	}
}

func buildAmbiguousBlock(repoName, targetBranch string) *LaneBlockReason {
	var suggestion string
	if strings.TrimSpace(targetBranch) != "" {
		suggestion = fmt.Sprintf("incorpora %s en la lane (`git merge %s`) y revisa el resultado de ese merge aunque no tenga conflictos", targetBranch, targetBranch)
	} else {
		suggestion = "incorpora el destino actual en la lane y revisa el resultado de ese merge aunque no tenga conflictos"
	}
	return &LaneBlockReason{
		Code:       "lane.ambiguous",
		Message:    fmt.Sprintf("la historia de %s es ambigua para integrarla de forma segura sin adivinar", repoName),
		Suggestion: suggestion,
	}
}

type ancestrySet map[[2]string]bool

func newAncestrySet(rels []AncestryRelation) ancestrySet {
	s := make(ancestrySet, len(rels))
	for _, r := range rels {
		if r.Ancestor != "" && r.Descendant != "" {
			s[[2]string{r.Ancestor, r.Descendant}] = true
		}
	}
	return s
}

func (s ancestrySet) isAncestor(anc, desc string) bool {
	if anc == "" || desc == "" {
		return false
	}
	if anc == desc {
		return true
	}
	return s[[2]string{anc, desc}]
}

func uniqueNonEmpty(items []string) []string {
	seen := make(map[string]bool, len(items))
	var out []string
	for _, it := range items {
		if it == "" || seen[it] {
			continue
		}
		seen[it] = true
		out = append(out, it)
	}
	return out
}

// --- Tarea 3.2: estados por repo en `diff`, precedencia de errores y `PlanLaneApply` ---

// LaneIntegrationCommit es la vista pura de un commit que trae la lane.
type LaneIntegrationCommit struct {
	OID     string `json:"oid"`
	Subject string `json:"subject"`
	IsMerge bool   `json:"is_merge,omitempty"`
}

// LaneIntegrationFile describe un archivo que cambiaría la integración (con
// OldPath en los renombres o copias).
type LaneIntegrationFile struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
}

// LaneIntegrationConflict describe un conflicto predicho por `merge-tree`.
type LaneIntegrationConflict struct {
	Type    string   `json:"type"`
	Paths   []string `json:"paths,omitempty"`
	Message string   `json:"message,omitempty"`
}

// LaneIntegrationRepoObservation reúne todas las observaciones puras de un
// repositorio en el orden del proyecto para `BuildLaneDiff` y `PlanLaneApply`.
type LaneIntegrationRepoObservation struct {
	Repository               string
	RepoDir                  string
	RepoIdentity             string
	GitDirIdentity           string
	IsPrimary                bool
	RepoUnavailable          bool
	RepoUnavailableReason    string
	WorktreeIncomplete       bool
	WorktreeIncompleteReason string
	HasLaneBranch            bool
	LaneWorktreeOpen         bool
	LaneStatus               LaneWorktreeStatus

	TargetBranch             string
	TargetDetached           bool
	TargetOID                string
	TargetTreeOID            string
	TargetIndexTreeOID       string
	TargetStatus             LaneWorktreeStatus
	TargetCollisions         []string
	OriginDefaultBranchKnown bool
	OriginDefaultBranch      string
	IdentityMissing          bool

	LaneTipOID            string
	TargetContainedInLane bool

	History      LaneHistoryAnalysis
	Commits      []LaneIntegrationCommit
	Files        []LaneIntegrationFile
	HasConflicts bool
	Conflicts    []LaneIntegrationConflict
	Gitlinks     []string
	FinalTreeOID string
}

// LaneDiffInput agrupa los datos observados para `yoby lane diff`.
type LaneDiffInput struct {
	Lane  catalog.ID
	Repos []LaneIntegrationRepoObservation
}

// LaneDiffRepoResult resume el estado de integración de un repositorio en `diff`
// y en los detalles de error de `apply`.
type LaneDiffRepoResult struct {
	Repository            string                    `json:"repository"`
	TargetBranch          string                    `json:"target_branch,omitempty"`
	TargetDetached        bool                      `json:"target_detached,omitempty"`
	TargetOID             string                    `json:"target_oid,omitempty"`
	BaseCommit            string                    `json:"base_commit,omitempty"`
	BaseSource            LaneBaseSource            `json:"base_source,omitempty"`
	TargetContainsBase    bool                      `json:"target_contains_base"`
	TargetContainedInLane bool                      `json:"target_contained_in_lane"`
	Status                LaneDiffStatus            `json:"status"`
	Code                  string                    `json:"code,omitempty"`
	Message               string                    `json:"message,omitempty"`
	Suggestion            string                    `json:"suggestion,omitempty"`
	Commits               []LaneIntegrationCommit   `json:"commits,omitempty"`
	Files                 []LaneIntegrationFile     `json:"files,omitempty"`
	Conflicts             []LaneIntegrationConflict `json:"conflicts,omitempty"`
	Gitlinks              []string                  `json:"gitlinks,omitempty"`
}

// LaneDiffResult es el resultado puro de `BuildLaneDiff`.
type LaneDiffResult struct {
	Lane  string               `json:"lane"`
	Repos []LaneDiffRepoResult `json:"repos"`
}

// BuildLaneDiff evalúa el estado de integración por repo en el orden de
// prioridad del diseño (ADR-0020) sin realizar efectos secundarios.
func BuildLaneDiff(in LaneDiffInput) (LaneDiffResult, error) {
	if err := checkLaneExists(in.Lane, in.Repos); err != nil {
		return LaneDiffResult{}, err
	}
	repos := make([]LaneDiffRepoResult, 0, len(in.Repos))
	var baseNotFound []LaneApplyProblem
	for idx, obs := range in.Repos {
		r := evaluateDiffRepo(obs)
		repos = append(repos, r)
		if r.Code == "lane.base_not_found" {
			baseNotFound = append(baseNotFound, LaneApplyProblem{
				Level:      precedenceBase,
				RepoIndex:  idx,
				Repository: r.Repository,
				Code:       r.Code,
				Message:    r.Message,
				Suggestion: r.Suggestion,
			})
		}
	}
	out := LaneDiffResult{
		Lane:  in.Lane.String(),
		Repos: repos,
	}
	if len(baseNotFound) > 0 {
		return out, &LaneApplyError{
			Code:       baseNotFound[0].Code,
			Message:    baseNotFound[0].Message,
			Suggestion: baseNotFound[0].Suggestion,
			Repos:      repos,
			Problems:   baseNotFound,
		}
	}
	return out, nil
}

func checkLaneExists(lane catalog.ID, repos []LaneIntegrationRepoObservation) error {
	for _, r := range repos {
		if r.HasLaneBranch || r.RepoUnavailable || r.WorktreeIncomplete {
			return nil
		}
	}
	return &LaneError{
		Code:    "lane.not_found",
		Message: fmt.Sprintf("ningún repositorio tiene la rama %s", LaneBranch(lane)),
	}
}

func evaluateDiffRepo(obs LaneIntegrationRepoObservation) LaneDiffRepoResult {
	res := LaneDiffRepoResult{
		Repository:            obs.Repository,
		TargetBranch:          obs.TargetBranch,
		TargetDetached:        obs.TargetDetached,
		TargetOID:             obs.TargetOID,
		BaseCommit:            obs.History.Base.Commit,
		BaseSource:            obs.History.Base.Source,
		TargetContainsBase:    obs.History.Case == LaneMergeCaseA,
		TargetContainedInLane: obs.TargetContainedInLane,
		Commits:               slices.Clone(obs.Commits),
	}

	// 1. Repo no disponible o worktree incompleto.
	if obs.WorktreeIncomplete {
		res.Status = LaneDiffBlocked
		res.Code = "lane.incomplete"
		res.Message = incompleteRepoMessage(obs)
		return res
	}
	if obs.RepoUnavailable {
		res.Status = LaneDiffBlocked
		res.Code = "lane.repo_unavailable"
		res.Message = unavailableRepoMessage(obs)
		return res
	}

	// 2. Sin rama de lane en este clon.
	if !obs.HasLaneBranch {
		res.Status = LaneDiffNoBranch
		return res
	}

	// 3. Base desconocida o inválida (antes de mirar contención).
	if obs.History.Blocked != nil && isBaseErrorCode(obs.History.Blocked.Code) {
		res.Status = LaneDiffBlocked
		res.Code = obs.History.Blocked.Code
		res.Message = obs.History.Blocked.Message
		res.Suggestion = obs.History.Blocked.Suggestion
		return res
	}

	// 4. Punta == base -> sin_cambios; punta marcada válida o ancestro del destino -> integrada.
	if obs.History.ShortCircuit == LaneDiffNoChanges {
		res.Status = LaneDiffNoChanges
		return res
	}
	if obs.History.ShortCircuit == LaneDiffIntegrated {
		res.Status = LaneDiffIntegrated
		return res
	}

	// 5. Árbol final idéntico al destino (sin bloqueos, conflictos ni gitlinks) -> sin_cambios (antes de reglas de destino).
	if !obs.HasConflicts && obs.History.Blocked == nil && len(obs.Gitlinks) == 0 &&
		obs.FinalTreeOID != "" && obs.TargetTreeOID != "" && obs.FinalTreeOID == obs.TargetTreeOID {
		res.Status = LaneDiffNoChanges
		return res
	}

	// 6. Reglas del destino para un repo con cambios (prioridad sobre conflicto / historia / gitlinks,
	// conservando el conflicto o archivos como detalle para no sugerir mergear la rama por defecto).
	if blk := checkTargetBranchRule(obs); blk != nil {
		res.Status = LaneDiffBlocked
		res.Code = blk.Code
		res.Message = blk.Message
		res.Suggestion = blk.Suggestion
		res.Files = slices.Clone(obs.Files)
		res.Conflicts = slices.Clone(obs.Conflicts)
		res.Gitlinks = slices.Clone(obs.Gitlinks)
		return res
	}

	// 7. Resto del preflight de historia: caso B con merges o ambigüedad.
	if obs.History.Blocked != nil {
		res.Status = LaneDiffBlocked
		res.Code = obs.History.Blocked.Code
		res.Message = obs.History.Blocked.Message
		res.Suggestion = obs.History.Blocked.Suggestion
		return res
	}

	// 8. Gitlinks / submódulos entre el destino y el árbol final.
	if len(obs.Gitlinks) > 0 {
		res.Status = LaneDiffBlocked
		res.Code = "lane.unsupported"
		res.Gitlinks = slices.Clone(obs.Gitlinks)
		res.Message = gitlinkRepoMessage(obs)
		res.Suggestion = "actualiza las referencias de submódulos manualmente fuera de `yoby lane apply`"
		return res
	}

	// 9. Conflicto predicho por merge-tree.
	if obs.HasConflicts {
		res.Status = LaneDiffConflict
		res.Code = "lane.conflict"
		res.Conflicts = slices.Clone(obs.Conflicts)
		res.Message = conflictRepoMessage(obs)
		res.Suggestion = conflictSuggestion(obs)
		return res
	}

	// 10. Pendiente de integrar.
	res.Status = LaneDiffPending
	res.Files = slices.Clone(obs.Files)
	return res
}

func isBaseErrorCode(code string) bool {
	return code == "lane.base_not_found" || code == "lane.base_unknown" || code == "lane.base_invalid"
}

func incompleteRepoMessage(obs LaneIntegrationRepoObservation) string {
	if strings.TrimSpace(obs.WorktreeIncompleteReason) != "" {
		return fmt.Sprintf("%s: el worktree de la lane está incompleto o alterado (%s)", obs.Repository, obs.WorktreeIncompleteReason)
	}
	return fmt.Sprintf("%s: el worktree de la lane está incompleto o alterado", obs.Repository)
}

func unavailableRepoMessage(obs LaneIntegrationRepoObservation) string {
	if strings.TrimSpace(obs.RepoUnavailableReason) != "" {
		return fmt.Sprintf("%s: el repositorio no está disponible (%s)", obs.Repository, obs.RepoUnavailableReason)
	}
	return fmt.Sprintf("%s: el repositorio no está disponible", obs.Repository)
}

func conflictRepoMessage(obs LaneIntegrationRepoObservation) string {
	var paths []string
	for _, c := range obs.Conflicts {
		paths = append(paths, c.Paths...)
	}
	paths = uniqueNonEmpty(paths)
	if len(paths) > 0 {
		return fmt.Sprintf("%s: conflictos predichos en %s", obs.Repository, strings.Join(paths, ", "))
	}
	return fmt.Sprintf("%s: conflictos predichos al integrar la lane", obs.Repository)
}

func conflictSuggestion(obs LaneIntegrationRepoObservation) string {
	targetLabel := obs.TargetBranch
	if strings.TrimSpace(targetLabel) == "" {
		targetLabel = "el destino actual"
	}
	if obs.History.Case == LaneMergeCaseB {
		return fmt.Sprintf("rehace los commits de la lane sobre %s e indica la nueva base con `--base %s=<revisión>`", targetLabel, obs.Repository)
	}
	if strings.TrimSpace(obs.TargetBranch) != "" {
		return fmt.Sprintf("incorpora %s en la lane (`git merge %s`) y resuelve los conflictos allí", obs.TargetBranch, obs.TargetBranch)
	}
	return "incorpora el destino actual en la lane y resuelve los conflictos allí"
}

func gitlinkRepoMessage(obs LaneIntegrationRepoObservation) string {
	return fmt.Sprintf("%s: la integración cambia referencias de submódulos (%s), lo cual no está soportado", obs.Repository, strings.Join(obs.Gitlinks, ", "))
}

func checkTargetBranchRule(obs LaneIntegrationRepoObservation) *LaneBlockReason {
	if obs.TargetDetached || strings.TrimSpace(obs.TargetBranch) == "" {
		return &LaneBlockReason{
			Code:       "lane.target_branch",
			Message:    fmt.Sprintf("%s: el checkout destino está en HEAD separado", obs.Repository),
			Suggestion: fmt.Sprintf("cambia `repositories/%s` a una rama antes de integrar", obs.Repository),
		}
	}
	if !obs.IsPrimary {
		if !obs.OriginDefaultBranchKnown || strings.TrimSpace(obs.OriginDefaultBranch) == "" {
			return &LaneBlockReason{
				Code:       "lane.default_branch_unknown",
				Message:    fmt.Sprintf("%s: no se pudo determinar la rama por defecto de origin (`refs/remotes/origin/HEAD` ausente)", obs.Repository),
				Suggestion: "ejecuta `git remote set-head origin --auto` en el repositorio auxiliar",
			}
		}
		if obs.TargetBranch == obs.OriginDefaultBranch {
			return &LaneBlockReason{
				Code:       "lane.target_branch",
				Message:    fmt.Sprintf("%s: el repositorio auxiliar está en su rama por defecto %q", obs.Repository, obs.TargetBranch),
				Suggestion: fmt.Sprintf("crea o cambia a una rama de trabajo en `repositories/%s` antes de integrar", obs.Repository),
			}
		}
	}
	return nil
}

// ValidateLaneCommitMessage comprueba que un mensaje personalizado `-m` no
// contenga ninguna línea que empiece por `Yoby-Lane:`.
func ValidateLaneCommitMessage(msg string) error {
	normalized := strings.ReplaceAll(msg, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		if strings.HasPrefix(line, "Yoby-Lane:") {
			return fmt.Errorf("el mensaje no puede contener una línea que empiece con `Yoby-Lane:` (reservado para la marca de integración)")
		}
	}
	return nil
}

// FormatLaneIntegrationMessage construye el mensaje final del commit de
// integración con el párrafo propio del trailer `Yoby-Lane: <nombre> <tip> <base>`.
func FormatLaneIntegrationMessage(lane catalog.ID, customMsg string, commits []LaneIntegrationCommit, laneTipOID, baseOID string) string {
	trailer := fmt.Sprintf("Yoby-Lane: %s %s %s", lane.String(), laneTipOID, baseOID)
	var b strings.Builder
	if strings.TrimSpace(customMsg) != "" {
		body := strings.TrimRight(strings.ReplaceAll(customMsg, "\r\n", "\n"), "\n")
		b.WriteString(body)
		b.WriteString("\n\n")
		b.WriteString(trailer)
		b.WriteByte('\n')
		return b.String()
	}

	fmt.Fprintf(&b, "Integra la lane %s\n", lane.String())
	if len(commits) > 0 {
		b.WriteByte('\n')
		for _, c := range commits {
			subj := strings.ReplaceAll(strings.ReplaceAll(c.Subject, "\r", " "), "\n", " ")
			subj = strings.TrimSpace(subj)
			if subj == "" {
				subj = c.OID
			}
			fmt.Fprintf(&b, "- %s\n", subj)
		}
	}
	b.WriteByte('\n')
	b.WriteString(trailer)
	b.WriteByte('\n')
	return b.String()
}

// LaneApplyInput agrupa las observaciones puras y opciones de `yoby lane apply`.
type LaneApplyInput struct {
	Lane    catalog.ID
	Message string
	Strict  bool
	Repos   []LaneIntegrationRepoObservation
}

// LaneApplyTarget describe un repositorio pendiente aprobado para integrarse.
type LaneApplyTarget struct {
	Repository   string                    `json:"repository"`
	RepoDir      string                    `json:"-"`
	TargetBranch string                    `json:"target_branch"`
	BaseCommit   string                    `json:"base_commit"`
	LaneTipOID   string                    `json:"lane_tip_oid"`
	Commits      []LaneIntegrationCommit   `json:"commits,omitempty"`
	Files        []LaneIntegrationFile     `json:"files,omitempty"`
	Step         plan.GitLaneIntegrateStep `json:"-"`
}

// LaneApplySkipped describe un repositorio omitido por no tener cambios pendientes.
type LaneApplySkipped struct {
	Repository string         `json:"repository"`
	Status     LaneDiffStatus `json:"status"`
}

// LaneApplyProblem describe un problema detectado durante el preflight de `apply`.
type LaneApplyProblem struct {
	Level      int    `json:"-"`
	RepoIndex  int    `json:"-"`
	Repository string `json:"repository,omitempty"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// LaneApplyError agrupa el error ganador por precedencia junto con el estado
// completo de todos los repositorios y la lista ordenada de problemas.
type LaneApplyError struct {
	Code       string               `json:"code"`
	Message    string               `json:"message"`
	Suggestion string               `json:"suggestion,omitempty"`
	Repos      []LaneDiffRepoResult `json:"repos"`
	Problems   []LaneApplyProblem   `json:"problems,omitempty"`
}

func (e *LaneApplyError) Error() string { return e.Message }

// LaneApplyPlanResult es el plan puro producido por `PlanLaneApply`.
type LaneApplyPlanResult struct {
	Plan     plan.Plan
	Targets  []LaneApplyTarget
	Skipped  []LaneApplySkipped
	Repos    []LaneDiffRepoResult
	Warnings []string
}

// Niveles de precedencia de errores de `lane apply` (spec «Precedencia de errores de la integración»).
const (
	precedenceLaneNotFoundOrIncomplete = 2
	precedenceRepoUnavailable          = 3
	precedenceBase                     = 4
	precedenceLaneDirty                = 5
	precedenceTargetDirty              = 6
	precedenceTargetBranch             = 7
	precedenceUnsupported              = 8
	precedenceAmbiguous                = 9
	precedenceIdentity                 = 10
	precedenceConflict                 = 11
	precedenceBehind                   = 12
)

// PlanLaneApply valida todos los repositorios según la precedencia fija de
// niveles y orden del proyecto. Ante cualquier problema devuelve un plan vacío
// y un *LaneApplyError con todos los repos listados.
func PlanLaneApply(in LaneApplyInput) (LaneApplyPlanResult, error) {
	if in.Message != "" {
		if err := ValidateLaneCommitMessage(in.Message); err != nil {
			return LaneApplyPlanResult{}, &LaneError{
				Code:    "cli.usage",
				Message: err.Error(),
			}
		}
	}

	diffRepos := make([]LaneDiffRepoResult, 0, len(in.Repos))
	for _, obs := range in.Repos {
		diffRepos = append(diffRepos, evaluateDiffRepo(obs))
	}

	if err := checkLaneExists(in.Lane, in.Repos); err != nil {
		return LaneApplyPlanResult{Repos: diffRepos}, &LaneApplyError{
			Code:    "lane.not_found",
			Message: err.Error(),
			Repos:   diffRepos,
			Problems: []LaneApplyProblem{{
				Level:   precedenceLaneNotFoundOrIncomplete,
				Code:    "lane.not_found",
				Message: err.Error(),
			}},
		}
	}

	// Determinar si existe al menos un repositorio con cambios por integrar o
	// bloqueo posterior al cortocircuito: en ese caso se exige limpieza del
	// destino en todos los repos con rama antes de crear commits (spec:267).
	hasWorkToIntegrate := false
	for _, obs := range in.Repos {
		if obs.WorktreeIncomplete || obs.RepoUnavailable || !obs.HasLaneBranch {
			continue
		}
		if obs.History.Blocked != nil && isBaseErrorCode(obs.History.Blocked.Code) {
			continue
		}
		if obs.History.ShortCircuit == LaneDiffNoChanges || obs.History.ShortCircuit == LaneDiffIntegrated {
			continue
		}
		if !obs.HasConflicts && obs.History.Blocked == nil && len(obs.Gitlinks) == 0 &&
			obs.FinalTreeOID != "" && obs.TargetTreeOID != "" && obs.FinalTreeOID == obs.TargetTreeOID {
			continue
		}
		hasWorkToIntegrate = true
		break
	}

	var problems []LaneApplyProblem
	addProblem := func(level, idx int, repo, code, msg, suggestion string) {
		if repo != "" && !strings.HasPrefix(msg, repo+":") {
			msg = fmt.Sprintf("%s: %s", repo, msg)
		}
		problems = append(problems, LaneApplyProblem{
			Level:      level,
			RepoIndex:  idx,
			Repository: repo,
			Code:       code,
			Message:    msg,
			Suggestion: suggestion,
		})
	}

	for idx, obs := range in.Repos {
		// Nivel 2: worktree incompleto o alterado.
		if obs.WorktreeIncomplete {
			addProblem(precedenceLaneNotFoundOrIncomplete, idx, obs.Repository, "lane.incomplete", incompleteRepoMessage(obs), "")
			continue
		}
		// Nivel 3: clon ausente o no observable.
		if obs.RepoUnavailable {
			addProblem(precedenceRepoUnavailable, idx, obs.Repository, "lane.repo_unavailable", unavailableRepoMessage(obs), "")
			continue
		}
		if !obs.HasLaneBranch {
			continue
		}

		// Nivel 4: base desconocida, inexistente o no ancestro.
		if obs.History.Blocked != nil && isBaseErrorCode(obs.History.Blocked.Code) {
			addProblem(precedenceBase, idx, obs.Repository, obs.History.Blocked.Code, obs.History.Blocked.Message, obs.History.Blocked.Suggestion)
		}

		// Nivel 5: trabajo sin commit u operaciones en curso en la lane abierta
		// (comprobado incluso si la punta comprometida aún está en la base o integrada).
		if obs.LaneWorktreeOpen && !cleanWithoutIgnored(obs.LaneStatus) {
			addProblem(precedenceLaneDirty, idx, obs.Repository, "lane.dirty",
				fmt.Sprintf("el worktree de la lane tiene trabajo sin commit u operaciones en curso: %s", describeWorktreeDirtyNoIgnored(obs.LaneStatus)), "")
		}

		// Si el repo no tiene cambios efectivos (base == punta, integrada o árbol idéntico),
		// igual se comprueba la limpieza del destino cuando hay algo por integrar en el workspace (spec:267).
		isBaseBlocked := obs.History.Blocked != nil && isBaseErrorCode(obs.History.Blocked.Code)
		isNoEffectiveChanges := obs.History.ShortCircuit == LaneDiffNoChanges ||
			obs.History.ShortCircuit == LaneDiffIntegrated ||
			(!obs.HasConflicts && obs.History.Blocked == nil && len(obs.Gitlinks) == 0 &&
				obs.FinalTreeOID != "" && obs.TargetTreeOID != "" && obs.FinalTreeOID == obs.TargetTreeOID)
		if isBaseBlocked || isNoEffectiveChanges {
			if hasWorkToIntegrate && !cleanWithoutIgnored(obs.TargetStatus) {
				addProblem(precedenceTargetDirty, idx, obs.Repository, "lane.target_dirty",
					fmt.Sprintf("el checkout destino no está limpio: %s", describeWorktreeDirtyNoIgnored(obs.TargetStatus)), "")
			}
			continue
		}

		// Nivel 6: destino sucio (cambios sin commit, operaciones en curso o colisiones).
		if !cleanWithoutIgnored(obs.TargetStatus) || len(obs.TargetCollisions) > 0 {
			var parts []string
			if !cleanWithoutIgnored(obs.TargetStatus) {
				parts = append(parts, describeWorktreeDirtyNoIgnored(obs.TargetStatus))
			}
			if len(obs.TargetCollisions) > 0 {
				parts = append(parts, fmt.Sprintf("rutas no rastreadas que se sobrescribirían (%s)", strings.Join(obs.TargetCollisions, ", ")))
			}
			addProblem(precedenceTargetDirty, idx, obs.Repository, "lane.target_dirty",
				fmt.Sprintf("el checkout destino no está limpio: %s", strings.Join(parts, "; ")), "")
		}

		// Nivel 7: reglas de rama destino.
		targetBranchBlocked := false
		if blk := checkTargetBranchRule(obs); blk != nil {
			targetBranchBlocked = true
			addProblem(precedenceTargetBranch, idx, obs.Repository, blk.Code, blk.Message, blk.Suggestion)
		}

		// Nivel 8: cambios no soportados (caso B con merges o submódulos).
		if obs.History.Blocked != nil && obs.History.Blocked.Code == "lane.unsupported" {
			addProblem(precedenceUnsupported, idx, obs.Repository, obs.History.Blocked.Code, obs.History.Blocked.Message, obs.History.Blocked.Suggestion)
		} else if len(obs.Gitlinks) > 0 {
			addProblem(precedenceUnsupported, idx, obs.Repository, "lane.unsupported", gitlinkRepoMessage(obs),
				"actualiza las referencias de submódulos manualmente fuera de `yoby lane apply`")
		}

		// Nivel 9: historia ambigua.
		if obs.History.Blocked != nil && obs.History.Blocked.Code == "lane.ambiguous" {
			addProblem(precedenceAmbiguous, idx, obs.Repository, obs.History.Blocked.Code, obs.History.Blocked.Message, obs.History.Blocked.Suggestion)
		}

		// Nivel 10: identidad de autor o committer faltante/inválida.
		if obs.IdentityMissing {
			addProblem(precedenceIdentity, idx, obs.Repository, "lane.identity_missing",
				"falta configurar una identidad válida de autor y committer en Git (user.name y user.email)", "")
		}

		// Nivel 11: conflictos predichos. Si la rama destino viola las reglas del
		// nivel 7 (p. ej. auxiliar en rama por defecto o HEAD separado), conservamos
		// el conflicto como problema informativo sin sugerir incorporar esa rama.
		if obs.HasConflicts {
			suggestion := ""
			if !targetBranchBlocked {
				suggestion = conflictSuggestion(obs)
			}
			addProblem(precedenceConflict, idx, obs.Repository, "lane.conflict", conflictRepoMessage(obs), suggestion)
		}

		// Nivel 12: destino adelantado con --strict (solo repos pendientes).
		if in.Strict && !obs.TargetContainedInLane && obs.History.Blocked == nil && !obs.HasConflicts && len(obs.Gitlinks) == 0 {
			targetLabel := obs.TargetBranch
			if targetLabel == "" {
				targetLabel = "el destino"
			}
			suggestion := ""
			if !targetBranchBlocked {
				suggestion = fmt.Sprintf("incorpora %s en la lane antes de volver a ejecutar `lane apply --strict`", targetLabel)
			}
			addProblem(precedenceBehind, idx, obs.Repository, "lane.behind",
				fmt.Sprintf("la lane no contiene el commit actual de %s (--strict)", targetLabel),
				suggestion)
		}
	}

	if len(problems) > 0 {
		slices.SortStableFunc(problems, func(a, b LaneApplyProblem) int {
			if a.Level != b.Level {
				return a.Level - b.Level
			}
			return a.RepoIndex - b.RepoIndex
		})
		winner := problems[0]
		return LaneApplyPlanResult{Repos: diffRepos}, &LaneApplyError{
			Code:       winner.Code,
			Message:    winner.Message,
			Suggestion: winner.Suggestion,
			Repos:      diffRepos,
			Problems:   problems,
		}
	}

	var p plan.Plan
	var targets []LaneApplyTarget
	var skipped []LaneApplySkipped
	var warnings []string

	for i, obs := range in.Repos {
		dr := diffRepos[i]
		if dr.Status != LaneDiffPending {
			skipped = append(skipped, LaneApplySkipped{
				Repository: obs.Repository,
				Status:     dr.Status,
			})
			continue
		}
		msg := FormatLaneIntegrationMessage(in.Lane, in.Message, obs.Commits, obs.LaneTipOID, obs.History.Base.Commit)
		step := plan.GitLaneIntegrateStep{
			RepoDir:                obs.RepoDir,
			TargetBranch:           obs.TargetBranch,
			ExpectedCommit:         obs.TargetOID,
			ExpectedIndexTree:      obs.TargetIndexTreeOID,
			ExpectedRepoIdentity:   obs.RepoIdentity,
			ExpectedGitDirIdentity: obs.GitDirIdentity,
			TreeOID:                obs.FinalTreeOID,
			Message:                msg,
		}
		p.Add(step)
		targets = append(targets, LaneApplyTarget{
			Repository:   obs.Repository,
			RepoDir:      obs.RepoDir,
			TargetBranch: obs.TargetBranch,
			BaseCommit:   obs.History.Base.Commit,
			LaneTipOID:   obs.LaneTipOID,
			Commits:      slices.Clone(obs.Commits),
			Files:        slices.Clone(obs.Files),
			Step:         step,
		})
		if !obs.TargetContainedInLane {
			warnings = append(warnings, fmt.Sprintf("%s: la lane no contiene el destino actual (%s); el resultado no se probó sobre ese destino", obs.Repository, obs.TargetBranch))
		}
	}

	return LaneApplyPlanResult{
		Plan:     p,
		Targets:  targets,
		Skipped:  skipped,
		Repos:    diffRepos,
		Warnings: warnings,
	}, nil
}

func cleanWithoutIgnored(st LaneWorktreeStatus) bool {
	return len(st.DirtyFiles) == 0 && len(st.IndexFlagFiles) == 0 && len(st.InProgressOps) == 0
}

func describeWorktreeDirtyNoIgnored(st LaneWorktreeStatus) string {
	var parts []string
	if len(st.InProgressOps) > 0 {
		parts = append(parts, "operación Git en curso ("+strings.Join(st.InProgressOps, ", ")+")")
	}
	if len(st.DirtyFiles) > 0 {
		parts = append(parts, fmt.Sprintf("cambios o archivos sin commit (%s)", summarizeNames(st.DirtyFiles)))
	}
	if len(st.IndexFlagFiles) > 0 {
		parts = append(parts, fmt.Sprintf("archivos con marcas de índice (%s)", summarizeNames(st.IndexFlagFiles)))
	}
	return strings.Join(parts, "; ")
}

// --- Tarea 3.3: estado de integración por commits para `lane list` ---

// LaneListIntegrationStatus es el estado de integración reportado por `lane list`
// según los commits (sin predecir conflictos ni invocar Docker).
type LaneListIntegrationStatus string

const (
	LaneListIntegrationUnknown    LaneListIntegrationStatus = "desconocida"
	LaneListIntegrationPending    LaneListIntegrationStatus = "pendiente"
	LaneListIntegrationIntegrated LaneListIntegrationStatus = "integrada"
	LaneListIntegrationNoChanges  LaneListIntegrationStatus = "sin_cambios"
)

// LaneListRepoIntegrationInput reúne lo observado por commits para un repo de
// una lane abierta en `lane list`.
type LaneListRepoIntegrationInput struct {
	RepoUnavailable        bool
	HasLaneBranch          bool
	BaseCommit             string
	BaseIsAncestorOfLane   bool
	LaneTipOID             string
	TipMarkedValid         bool
	LaneIsAncestorOfTarget bool
}

// ComputeRepoListIntegration calcula el estado de integración por commits de un
// repositorio en `lane list` (spec «Estado de integración en la lista»).
func ComputeRepoListIntegration(in LaneListRepoIntegrationInput) LaneListIntegrationStatus {
	if in.RepoUnavailable || !in.HasLaneBranch || in.BaseCommit == "" || !in.BaseIsAncestorOfLane || in.LaneTipOID == "" {
		return LaneListIntegrationUnknown
	}
	if in.LaneTipOID == in.BaseCommit {
		return LaneListIntegrationNoChanges
	}
	if in.TipMarkedValid || in.LaneIsAncestorOfTarget {
		return LaneListIntegrationIntegrated
	}
	return LaneListIntegrationPending
}

func listIntegrationRank(s LaneListIntegrationStatus) int {
	switch s {
	case LaneListIntegrationUnknown:
		return 0
	case LaneListIntegrationPending:
		return 1
	case LaneListIntegrationIntegrated:
		return 2
	case LaneListIntegrationNoChanges:
		return 3
	default:
		return 0
	}
}

// AggregateLaneListIntegration agrega los estados de integración de los repos de
// una lane en el orden `desconocida`, `pendiente`, `integrada`, `sin_cambios`.
func AggregateLaneListIntegration(statuses []LaneListIntegrationStatus) LaneListIntegrationStatus {
	if len(statuses) == 0 {
		return LaneListIntegrationUnknown
	}
	best := statuses[0]
	for _, st := range statuses[1:] {
		if listIntegrationRank(st) < listIntegrationRank(best) {
			best = st
		}
	}
	return best
}

// ApplyLaneListIntegration enriquece las lanes descubiertas por BuildLaneList
// con la integración por repo y por lane, sin alterar su descubrimiento por
// worktrees ni su campo Status (`complete`/`incomplete`).
func ApplyLaneListIntegration(lanes []LaneSummary, byLane map[string]map[string]LaneListRepoIntegrationInput) []LaneSummary {
	out := make([]LaneSummary, len(lanes))
	for i, lane := range lanes {
		laneCopy := lane
		laneCopy.Worktrees = slices.Clone(lane.Worktrees)
		laneCopy.MissingRepositories = slices.Clone(lane.MissingRepositories)

		repoMap := byLane[lane.Name]
		statuses := make([]LaneListIntegrationStatus, 0, len(laneCopy.Worktrees)+len(laneCopy.MissingRepositories))
		for j := range laneCopy.Worktrees {
			wt := &laneCopy.Worktrees[j]
			st := ComputeRepoListIntegration(repoMap[wt.Repository])
			wt.Integration = st
			statuses = append(statuses, st)
		}
		for _, missingRepo := range laneCopy.MissingRepositories {
			st := ComputeRepoListIntegration(repoMap[missingRepo])
			statuses = append(statuses, st)
		}
		laneCopy.Integration = AggregateLaneListIntegration(statuses)
		out[i] = laneCopy
	}
	return out
}
