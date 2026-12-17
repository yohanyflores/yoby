package local

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
)

type laneIntegrateCommitRecorderKey struct{}

// WithLaneIntegrateCommitRecorder adjunta un receptor en memoria al contexto
// para que runGitLaneIntegrateStep entregue el OID creado y verificado sin
// depender de archivos temporales en disco (R2-M2).
func WithLaneIntegrateCommitRecorder(ctx context.Context, fn func(repoDir, commitOID string)) context.Context {
	return context.WithValue(ctx, laneIntegrateCommitRecorderKey{}, fn)
}

func reportVerifiedCommit(ctx context.Context, repoDir, commitOID string) {
	if fn, ok := ctx.Value(laneIntegrateCommitRecorderKey{}).(func(string, string)); ok && fn != nil {
		fn(repoDir, commitOID)
	}
}

// LaneIntegratePrecheckError indica que la comprobación previa al avance o la
// creación del commit rechazó integrar un repositorio sin modificar su
// checkout, su índice ni sus referencias (ADR-0020).
type LaneIntegratePrecheckError struct {
	Code       string   `json:"code"`
	RepoDir    string   `json:"repo_dir"`
	Message    string   `json:"message"`
	Collisions []string `json:"collisions,omitempty"`
	Cause      error    `json:"-"`
}

func (e *LaneIntegratePrecheckError) Error() string { return e.Message }
func (e *LaneIntegratePrecheckError) Unwrap() error { return e.Cause }

// LaneIntegratePublishError indica que el avance del checkout falló o dejó el
// repositorio en un estado divergente del esperado (`lane.publish_failed`,
// ADR-0020). Nunca hace reset ni restaura nada en el checkout del usuario.
type LaneIntegratePublishError struct {
	RepoDir           string `json:"repo_dir"`
	ExpectedBranch    string `json:"expected_branch"`
	ExpectedBranchOID string `json:"expected_branch_oid,omitempty"`
	ActualBranch      string `json:"actual_branch,omitempty"`
	ActualDetached    bool   `json:"actual_detached,omitempty"`
	ActualBranchOID   string `json:"actual_branch_oid,omitempty"`
	IndexTree         string `json:"index_tree,omitempty"`
	CreatedCommit     string `json:"created_commit"`
	Message           string `json:"message"`
	Cause             error  `json:"-"`
}

func (e *LaneIntegratePublishError) Error() string { return e.Message }
func (e *LaneIntegratePublishError) Unwrap() error { return e.Cause }

// LaneIntegrateUnverifiedRelayError indica que el relevo de Git falló durante
// o después del avance del checkout (`merge --ff-only`, verificación posterior
// o recuperación CAS), por lo que el repositorio pudo haber avanzado y quedó
// sin verificar. Desenvuelve a Cause (que envuelve git.ErrRelay).
type LaneIntegrateUnverifiedRelayError struct {
	RepoDir       string `json:"repo_dir"`
	TargetBranch  string `json:"target_branch"`
	CreatedCommit string `json:"created_commit,omitempty"`
	Cause         error  `json:"-"`
}

func (e *LaneIntegrateUnverifiedRelayError) Error() string {
	return fmt.Sprintf("el contenedor de Git falló al avanzar o verificar %s (%s): %v", e.RepoDir, e.TargetBranch, e.Cause)
}
func (e *LaneIntegrateUnverifiedRelayError) Unwrap() error { return e.Cause }

type postIntegrateState struct {
	identityErr         error
	headRef             string
	headSym             bool
	headErr             error
	expectedOID         string
	expectedExists      bool
	expectedErr         error
	actualOID           string
	actualExists        bool
	actualErr           error
	indexTree           string
	indexErr            error
	status              git.WorktreeStatus
	statusErr           error
	finalIdentityErr    error
	finalHeadRef        string
	finalHeadSym        bool
	finalHeadErr        error
	finalExpectedOID    string
	finalExpectedExists bool
	finalExpectedErr    error
	finalActualOID      string
	finalActualExists   bool
	finalActualErr      error
	finalIndexTree      string
	finalIndexErr       error
	closeHeadVerified   bool
	closeChecked        bool
	closeLockLost       bool
	closeVerifyErr      error
	closeHeadRef        string
	closeHeadSym        bool
	closeHeadErr        error
	closeHeadOID        string
	closeHeadOIDErr     error
	closeExpectedOID    string
	closeExpectedExists bool
	closeExpectedErr    error
	closeIndexTree      string
	closeIndexErr       error
	closeStatus         git.WorktreeStatus
	closeStatusErr      error
	closeIdentityErr    error
}

func inspectPostIntegrateState(ctx context.Context, repoDir, expectedRef, wantHeadOID, wantRepoID, wantGitDirID string) postIntegrateState {
	var p postIntegrateState
	_, _, p.identityErr = git.VerifyRepoCheckoutIdentity(ctx, repoDir, wantRepoID, wantGitDirID)
	if errors.Is(p.identityErr, git.ErrRelay) {
		return p
	}
	p.headRef, p.headSym, p.headErr = git.ReadHeadSymbolicRef(ctx, repoDir)
	if errors.Is(p.headErr, git.ErrRelay) {
		return p
	}
	p.expectedOID, p.expectedExists, p.expectedErr = git.LookupRef(ctx, repoDir, expectedRef)
	if errors.Is(p.expectedErr, git.ErrRelay) {
		return p
	}
	if p.headErr == nil && p.headSym && p.headRef != "" {
		p.actualOID, p.actualExists, p.actualErr = git.LookupRef(ctx, repoDir, p.headRef)
	} else {
		p.actualOID, p.actualErr = git.ResolveCommit(ctx, repoDir, "HEAD")
		p.actualExists = p.actualErr == nil && p.actualOID != ""
	}
	if errors.Is(p.actualErr, git.ErrRelay) {
		return p
	}
	p.indexTree, p.indexErr = git.WriteIndexTree(ctx, repoDir)
	if errors.Is(p.indexErr, git.ErrRelay) {
		return p
	}
	p.status, p.statusErr = git.InspectWorktreeStatus(ctx, repoDir)
	if errors.Is(p.statusErr, git.ErrRelay) {
		return p
	}

	// Revalidar de forma coherente identidad, rama final, su OID, la rama
	// esperada y el índice al final para detectar escrituras o cambios de rama
	// concurrentes sin mezclar lecturas de momentos distintos (A2, R2-M1).
	_, _, p.finalIdentityErr = git.VerifyRepoCheckoutIdentity(ctx, repoDir, wantRepoID, wantGitDirID)
	if errors.Is(p.finalIdentityErr, git.ErrRelay) {
		return p
	}
	p.finalHeadRef, p.finalHeadSym, p.finalHeadErr = git.ReadHeadSymbolicRef(ctx, repoDir)
	if errors.Is(p.finalHeadErr, git.ErrRelay) {
		return p
	}
	p.finalExpectedOID, p.finalExpectedExists, p.finalExpectedErr = git.LookupRef(ctx, repoDir, expectedRef)
	if errors.Is(p.finalExpectedErr, git.ErrRelay) {
		return p
	}
	if p.finalHeadErr == nil && p.finalHeadSym && p.finalHeadRef != "" {
		p.finalActualOID, p.finalActualExists, p.finalActualErr = git.LookupRef(ctx, repoDir, p.finalHeadRef)
	} else {
		p.finalActualOID, p.finalActualErr = git.ResolveCommit(ctx, repoDir, "HEAD")
		p.finalActualExists = p.finalActualErr == nil && p.finalActualOID != ""
	}
	if errors.Is(p.finalActualErr, git.ErrRelay) {
		return p
	}
	p.finalIndexTree, p.finalIndexErr = git.WriteIndexTree(ctx, repoDir)
	if errors.Is(p.finalIndexErr, git.ErrRelay) {
		return p
	}

	// Cierre atómico de la instantánea: verificar `HEAD` con `git update-ref --stdin`
	// (`start` / `verify HEAD <wantHeadOID>` / `prepare`), y bajo esos bloqueos
	// (`HEAD.lock` y `<branch>.lock`) revalidar rama simbólica, identidad, rama
	// esperada, árbol del índice y limpieza del árbol de trabajo (en ese orden,
	// con `git status` como última lectura de subproceso, antes de comprobar que
	// el hash de `.git/index` y el par `dev:ino` no cambiaron) exigiendo `abort: ok`
	// y salida 0 (R3-A3, R4-A2, R5-A1, R5-A2, R6-A1).
	callbackRan := false
	checkUnderPrepare := func(chkCtx context.Context) error {
		callbackRan = true
		idxBefore, idxBeforeEx, idxBeforeErr := git.ReadIndexHash(chkCtx, repoDir)
		if errors.Is(idxBeforeErr, git.ErrRelay) {
			p.closeIndexTree = ""
			p.closeIndexErr = idxBeforeErr
			return idxBeforeErr
		}
		_, _, p.closeIdentityErr = git.VerifyRepoCheckoutIdentity(chkCtx, repoDir, wantRepoID, wantGitDirID)
		if errors.Is(p.closeIdentityErr, git.ErrRelay) {
			return p.closeIdentityErr
		}
		p.closeExpectedOID, p.closeExpectedExists, p.closeExpectedErr = git.LookupRef(chkCtx, repoDir, expectedRef)
		if errors.Is(p.closeExpectedErr, git.ErrRelay) {
			return p.closeExpectedErr
		}
		p.closeIndexTree, p.closeIndexErr = git.WriteIndexTree(chkCtx, repoDir)
		if errors.Is(p.closeIndexErr, git.ErrRelay) {
			return p.closeIndexErr
		}
		p.closeStatus, p.closeStatusErr = git.InspectWorktreeStatus(chkCtx, repoDir)
		if errors.Is(p.closeStatusErr, git.ErrRelay) {
			return p.closeStatusErr
		}
		idxAfter, idxAfterEx, idxAfterErr := git.ReadIndexHash(chkCtx, repoDir)
		switch {
		case errors.Is(idxAfterErr, git.ErrRelay):
			p.closeIndexTree = ""
			p.closeIndexErr = idxAfterErr
			return idxAfterErr
		case idxBeforeErr != nil || idxAfterErr != nil || idxBeforeEx != idxAfterEx || idxBefore != idxAfter:
			p.closeIndexTree = ""
			p.closeIndexErr = errors.New("el archivo de índice cambió durante la verificación de cierre")
		}
		if p.closeIdentityErr == nil {
			if _, _, sErr := git.StatCheckoutPair(chkCtx, repoDir, wantRepoID, wantGitDirID); sErr != nil {
				p.closeIdentityErr = sErr
				if errors.Is(sErr, git.ErrRelay) {
					return sErr
				}
			}
		}
		return nil
	}
	if wantHeadOID != "" {
		ref, sym, vErr := git.VerifyHeadLocked(ctx, repoDir, wantHeadOID, checkUnderPrepare)
		if vErr == nil {
			p.closeHeadVerified = true
			p.closeChecked = true
			p.closeHeadRef = ref
			p.closeHeadSym = sym
			p.closeHeadOID = wantHeadOID
		} else {
			// El bloqueo falló o no confirmó `abort: ok`: invalidar cualquier lectura
			// hecha dentro del callback y obtener un diagnóstico coherente sin
			// habilitar éxito ni CAS (R4-A2, R4-M1, R5-A2, R5-M1, R6-M1, R6-M2).
			p.closeHeadVerified = false
			p.closeChecked = false
			p.closeVerifyErr = vErr
			p.closeLockLost = callbackRan || strings.Contains(vErr.Error(), "abort") || strings.Contains(vErr.Error(), "leer HEAD bajo prepare")
			p.closeHeadErr = vErr
			p.closeHeadOIDErr = vErr
			p.closeIndexTree = ""
			p.closeIndexErr = vErr
			p.closeStatus = git.WorktreeStatus{}
			p.closeStatusErr = vErr
			if !errors.Is(vErr, git.ErrRelay) {
				if obsOID, oErr := git.ResolveCommit(ctx, repoDir, "HEAD"); oErr == nil && obsOID != "" {
					if dRef, dSym, dErr := git.VerifyHeadLocked(ctx, repoDir, obsOID, nil); dErr == nil {
						p.closeHeadRef = dRef
						p.closeHeadSym = dSym
						p.closeHeadErr = nil
						p.closeHeadOID = obsOID
						p.closeHeadOIDErr = nil
					} else if errors.Is(dErr, git.ErrRelay) {
						p.closeHeadErr = dErr
						return p
					} else {
						r1, s1, e1 := git.ReadHeadSymbolicRef(ctx, repoDir)
						if errors.Is(e1, git.ErrRelay) {
							p.closeHeadErr = e1
							return p
						}
						oid2, e2 := git.ResolveCommit(ctx, repoDir, "HEAD")
						if errors.Is(e2, git.ErrRelay) {
							p.closeHeadOIDErr = e2
							return p
						}
						r2, s2, e3 := git.ReadHeadSymbolicRef(ctx, repoDir)
						if errors.Is(e3, git.ErrRelay) {
							p.closeHeadErr = e3
							return p
						}
						if e1 == nil && e3 == nil && r1 == r2 && s1 == s2 {
							p.closeHeadRef = r2
							p.closeHeadSym = s2
							p.closeHeadErr = nil
							if e2 == nil {
								p.closeHeadOID = oid2
								p.closeHeadOIDErr = nil
							}
						} else if e3 == nil {
							p.closeHeadRef = r2
							p.closeHeadSym = s2
							p.closeHeadErr = nil
							p.closeHeadOID = ""
							p.closeHeadOIDErr = errors.New("HEAD cambió durante la lectura diagnóstica")
						}
					}
				} else if errors.Is(oErr, git.ErrRelay) {
					p.closeHeadOIDErr = oErr
					return p
				} else {
					// HEAD no resuelve a ningún commit (p. ej. rama esperada borrada sin
					// cambiar HEAD): leer la referencia simbólica igualmente y omitir el
					// OID actual no verificable en lugar de caer al OID anterior (R6-M2).
					if r, s, e := git.ReadHeadSymbolicRef(ctx, repoDir); e == nil {
						p.closeHeadRef = r
						p.closeHeadSym = s
						p.closeHeadErr = nil
						p.closeHeadOID = ""
						if oErr != nil {
							p.closeHeadOIDErr = oErr
						} else {
							p.closeHeadOIDErr = errors.New("HEAD no apunta a un commit verificable")
						}
					} else if errors.Is(e, git.ErrRelay) {
						p.closeHeadErr = e
						return p
					}
				}
				p.closeExpectedOID, p.closeExpectedExists, p.closeExpectedErr = git.LookupRef(ctx, repoDir, expectedRef)
				if errors.Is(p.closeExpectedErr, git.ErrRelay) {
					return p
				}
				_, _, p.closeIdentityErr = git.VerifyRepoCheckoutIdentity(ctx, repoDir, wantRepoID, wantGitDirID)
			}
		}
	} else {
		p.closeExpectedOID, p.closeExpectedExists, p.closeExpectedErr = git.LookupRef(ctx, repoDir, expectedRef)
	}
	return p
}

func (p postIntegrateState) firstRelayErr() error {
	for _, err := range []error{
		p.identityErr, p.headErr, p.expectedErr, p.actualErr, p.indexErr, p.statusErr,
		p.finalIdentityErr, p.finalHeadErr, p.finalExpectedErr, p.finalActualErr, p.finalIndexErr,
		p.closeVerifyErr, p.closeHeadErr, p.closeHeadOIDErr, p.closeExpectedErr,
		p.closeIndexErr, p.closeStatusErr, p.closeIdentityErr,
	} {
		if errors.Is(err, git.ErrRelay) {
			return err
		}
	}
	return nil
}

func (p postIntegrateState) matchesExpected(expectedRef, newCommit, wantTree string) (bool, string) {
	if p.identityErr != nil {
		return false, fmt.Sprintf("la identidad del checkout cambió tras el avance: %v", p.identityErr)
	}
	if p.headErr != nil {
		return false, fmt.Sprintf("no se pudo comprobar HEAD tras el avance: %v", p.headErr)
	}
	if !p.headSym {
		return false, "HEAD quedó separado tras el avance"
	}
	if p.headRef != expectedRef {
		return false, fmt.Sprintf("HEAD apunta a %s en lugar de %s", strings.TrimPrefix(p.headRef, "refs/heads/"), strings.TrimPrefix(expectedRef, "refs/heads/"))
	}
	if p.expectedErr != nil || !p.expectedExists {
		return false, fmt.Sprintf("no se pudo verificar la rama %s tras el avance", strings.TrimPrefix(expectedRef, "refs/heads/"))
	}
	if p.expectedOID != newCommit {
		return false, fmt.Sprintf("la rama %s está en %s en lugar del commit creado %s", strings.TrimPrefix(expectedRef, "refs/heads/"), p.expectedOID, newCommit)
	}
	if p.actualErr != nil || !p.actualExists {
		return false, fmt.Sprintf("no se pudo verificar el OID actual de %s tras el avance", strings.TrimPrefix(p.headRef, "refs/heads/"))
	}
	if p.actualOID != newCommit {
		return false, fmt.Sprintf("la rama %s cambió a %s en lugar del commit creado %s durante la verificación", strings.TrimPrefix(p.headRef, "refs/heads/"), p.actualOID, newCommit)
	}
	if p.indexErr != nil {
		return false, fmt.Sprintf("no se pudo comprobar el árbol del índice tras el avance: %v", p.indexErr)
	}
	if p.indexTree != wantTree {
		return false, fmt.Sprintf("el árbol del índice (%s) no coincide con el árbol integrado (%s)", p.indexTree, wantTree)
	}
	if p.statusErr != nil {
		return false, fmt.Sprintf("no se pudo comprobar la limpieza tras el avance: %v", p.statusErr)
	}
	if !p.status.CleanIgnoringIgnored() {
		return false, fmt.Sprintf("el checkout no quedó limpio tras el avance: %s", describeTargetDirty(p.status))
	}
	if p.finalIdentityErr != nil {
		return false, fmt.Sprintf("la identidad del checkout cambió durante la verificación final: %v", p.finalIdentityErr)
	}
	if p.finalHeadErr != nil || !p.finalHeadSym || p.finalHeadRef != expectedRef {
		return false, fmt.Sprintf("HEAD cambió durante la verificación final (se esperaba %s)", strings.TrimPrefix(expectedRef, "refs/heads/"))
	}
	if p.finalExpectedErr != nil || !p.finalExpectedExists || p.finalExpectedOID != newCommit {
		return false, fmt.Sprintf("la rama %s cambió a %s durante la verificación final (se esperaba %s)", strings.TrimPrefix(expectedRef, "refs/heads/"), valueOrUnknown(p.finalExpectedOID), newCommit)
	}
	if p.finalActualErr != nil || !p.finalActualExists || p.finalActualOID != newCommit {
		return false, fmt.Sprintf("el OID de la rama actual cambió a %s durante la verificación final (se esperaba %s)", valueOrUnknown(p.finalActualOID), newCommit)
	}
	if p.finalIndexErr != nil || p.finalIndexTree != wantTree {
		return false, fmt.Sprintf("el árbol del índice cambió a %s durante la verificación final (se esperaba %s)", valueOrUnknown(p.finalIndexTree), wantTree)
	}
	if p.closeIdentityErr != nil {
		return false, fmt.Sprintf("la identidad del checkout cambió al cerrar la verificación: %v", p.closeIdentityErr)
	}
	if p.closeHeadErr != nil || !p.closeHeadSym || p.closeHeadRef != expectedRef {
		return false, fmt.Sprintf("HEAD cambió al cerrar la verificación (se esperaba %s)", strings.TrimPrefix(expectedRef, "refs/heads/"))
	}
	if p.closeHeadOIDErr != nil || p.closeHeadOID != newCommit {
		return false, fmt.Sprintf("HEAD resolvió a %s al cerrar la verificación (se esperaba %s)", valueOrUnknown(p.closeHeadOID), newCommit)
	}
	if !p.closeHeadVerified || !p.closeChecked {
		if p.closeVerifyErr != nil {
			return false, fmt.Sprintf("no se pudo confirmar el bloqueo de verificación final: %v", p.closeVerifyErr)
		}
		return false, "no se pudo confirmar el bloqueo de verificación final"
	}
	if p.closeExpectedErr != nil || !p.closeExpectedExists || p.closeExpectedOID != newCommit {
		return false, fmt.Sprintf("la rama %s cambió a %s al cerrar la verificación (se esperaba %s)", strings.TrimPrefix(expectedRef, "refs/heads/"), formatExpectedBranchState(p.closeExpectedOID, p.closeExpectedErr == nil && !p.closeExpectedExists), newCommit)
	}
	if p.closeIndexErr != nil || p.closeIndexTree != wantTree {
		return false, fmt.Sprintf("el árbol del índice cambió a %s al cerrar la verificación (se esperaba %s)", valueOrUnknown(p.closeIndexTree), wantTree)
	}
	if p.closeStatusErr != nil {
		return false, fmt.Sprintf("no se pudo comprobar la limpieza al cerrar la verificación: %v", p.closeStatusErr)
	}
	if !p.closeStatus.CleanIgnoringIgnored() {
		return false, fmt.Sprintf("el checkout no quedó limpio al cerrar la verificación: %s", describeTargetDirty(p.closeStatus))
	}
	return true, ""
}

func (p postIntegrateState) divergedBetweenChecks() bool {
	if p.headErr == nil && p.finalHeadErr == nil {
		if p.headSym != p.finalHeadSym || p.headRef != p.finalHeadRef {
			return true
		}
	}
	if p.headErr == nil && p.closeHeadErr == nil {
		if p.headSym != p.closeHeadSym || p.headRef != p.closeHeadRef {
			return true
		}
	}
	if p.expectedErr == nil && p.finalExpectedErr == nil && (p.expectedExists != p.finalExpectedExists || p.expectedOID != p.finalExpectedOID) {
		return true
	}
	if p.expectedErr == nil && p.closeExpectedErr == nil && (p.expectedExists != p.closeExpectedExists || p.expectedOID != p.closeExpectedOID) {
		return true
	}
	if p.finalExpectedErr == nil && p.closeExpectedErr == nil && (p.finalExpectedExists != p.closeExpectedExists || p.finalExpectedOID != p.closeExpectedOID) {
		return true
	}
	if (p.expectedErr == nil || p.finalExpectedErr == nil) && p.closeExpectedErr != nil {
		return true
	}
	if p.actualErr == nil && p.finalActualErr == nil && p.actualOID != p.finalActualOID {
		return true
	}
	if p.actualErr == nil && p.closeHeadOIDErr == nil && p.actualOID != p.closeHeadOID {
		return true
	}
	if p.indexErr == nil && (p.finalIndexErr != nil || p.indexTree != p.finalIndexTree) {
		return true
	}
	if p.closeChecked {
		if p.finalIndexErr == nil && (p.closeIndexErr != nil || p.finalIndexTree != p.closeIndexTree) {
			return true
		}
		if p.statusErr == nil && (p.closeStatusErr != nil || p.status.CleanIgnoringIgnored() != p.closeStatus.CleanIgnoringIgnored()) {
			return true
		}
	}
	if p.finalHeadErr == nil && p.closeHeadErr == nil {
		if p.finalHeadSym != p.closeHeadSym || p.finalHeadRef != p.closeHeadRef {
			return true
		}
	}
	if p.finalActualErr == nil && p.closeHeadOIDErr == nil && p.finalActualOID != p.closeHeadOID {
		return true
	}
	if (p.finalHeadErr == nil && p.closeHeadErr != nil) || (p.finalActualErr == nil && p.closeHeadOIDErr != nil) {
		return true
	}
	return false
}

func runGitLaneIntegrateStep(ctx context.Context, s plan.GitLaneIntegrateStep) error {
	if strings.TrimSpace(s.RepoDir) == "" || strings.TrimSpace(s.TargetBranch) == "" ||
		strings.TrimSpace(s.ExpectedCommit) == "" || strings.TrimSpace(s.ExpectedIndexTree) == "" ||
		strings.TrimSpace(s.TreeOID) == "" || strings.TrimSpace(s.Message) == "" {
		return errors.New("git_lane_integrate: faltan parámetros obligatorios en el paso")
	}
	expectedRef := "refs/heads/" + s.TargetBranch

	// 1. Antes: comprobar la identidad del checkout y `.git` dentro del relevo
	// y revalidar todo el estado sin efectos (A3, R2-A2, R3-A2).
	repoID, gitDirID, idErr := git.VerifyRepoCheckoutIdentity(ctx, s.RepoDir, s.ExpectedRepoIdentity, s.ExpectedGitDirIdentity)
	if idErr != nil {
		if errors.Is(idErr, git.ErrRelay) {
			return idErr
		}
		return &LaneIntegratePrecheckError{
			Code:    "lane.repo_unavailable",
			RepoDir: s.RepoDir,
			Message: idErr.Error(),
			Cause:   idErr,
		}
	}

	headRef, headSym, err := git.ReadHeadSymbolicRef(ctx, s.RepoDir)
	if err != nil {
		return err
	}
	if !headSym {
		return &LaneIntegratePrecheckError{
			Code:    "lane.target_branch",
			RepoDir: s.RepoDir,
			Message: fmt.Sprintf("HEAD de %s está separado; se esperaba la rama %s", s.RepoDir, s.TargetBranch),
		}
	}
	if headRef != expectedRef {
		actual := strings.TrimPrefix(headRef, "refs/heads/")
		return &LaneIntegratePrecheckError{
			Code:    "lane.target_branch",
			RepoDir: s.RepoDir,
			Message: fmt.Sprintf("HEAD de %s cambió a la rama %q; se esperaba %q", s.RepoDir, actual, s.TargetBranch),
		}
	}
	branchOID, exists, err := git.LookupRef(ctx, s.RepoDir, expectedRef)
	if err != nil {
		return err
	}
	if !exists || branchOID != s.ExpectedCommit {
		return &LaneIntegratePrecheckError{
			Code:    "lane.target_dirty",
			RepoDir: s.RepoDir,
			Message: fmt.Sprintf("la rama %s de %s cambió de %s a %s antes de avanzar", s.TargetBranch, s.RepoDir, s.ExpectedCommit, branchOID),
		}
	}
	st, err := git.InspectWorktreeStatus(ctx, s.RepoDir)
	if err != nil {
		return err
	}
	if !st.CleanIgnoringIgnored() {
		return &LaneIntegratePrecheckError{
			Code:    "lane.target_dirty",
			RepoDir: s.RepoDir,
			Message: fmt.Sprintf("el destino %s tiene trabajo sin commit u operaciones en curso antes de avanzar: %s", s.RepoDir, describeTargetDirty(st)),
		}
	}
	indexTree, err := git.WriteIndexTree(ctx, s.RepoDir)
	if err != nil {
		return err
	}
	if indexTree != s.ExpectedIndexTree {
		return &LaneIntegratePrecheckError{
			Code:    "lane.target_dirty",
			RepoDir: s.RepoDir,
			Message: fmt.Sprintf("el árbol del índice de %s cambió de %s a %s antes de avanzar", s.RepoDir, s.ExpectedIndexTree, indexTree),
		}
	}
	collisions, err := git.CheckTargetCollisions(ctx, s.RepoDir, s.ExpectedCommit, s.TreeOID)
	if err != nil {
		return err
	}
	if len(collisions) > 0 {
		return &LaneIntegratePrecheckError{
			Code:       "lane.target_dirty",
			RepoDir:    s.RepoDir,
			Collisions: collisions,
			Message:    fmt.Sprintf("el destino %s tiene rutas no rastreadas que la integración sobrescribiría: %s", s.RepoDir, strings.Join(collisions, ", ")),
		}
	}

	// Confirmar justo antes de `commit-tree` que el checkout conserva su identidad.
	if _, _, idErr := git.VerifyRepoCheckoutIdentity(ctx, s.RepoDir, repoID, gitDirID); idErr != nil {
		if errors.Is(idErr, git.ErrRelay) {
			return idErr
		}
		return &LaneIntegratePrecheckError{
			Code:    "lane.repo_unavailable",
			RepoDir: s.RepoDir,
			Message: idErr.Error(),
			Cause:   idErr,
		}
	}

	// 2a. Crear el commit de integración (solo escribe un objeto sin ref).
	if err := ctx.Err(); err != nil {
		return err
	}
	newCommit, err := git.CommitTreeWithMessage(ctx, s.RepoDir, s.TreeOID, s.ExpectedCommit, s.Message)
	if err != nil {
		if errors.Is(err, git.ErrRelay) {
			return err
		}
		code := "lane.target_dirty"
		if errors.Is(err, git.ErrMissingIdentity) {
			code = "lane.identity_missing"
		}
		return &LaneIntegratePrecheckError{
			Code:    code,
			RepoDir: s.RepoDir,
			Message: fmt.Sprintf("no se pudo crear el commit de integración en %s: %v", s.RepoDir, err),
			Cause:   err,
		}
	}

	// Revalidar la identidad del checkout al volver de `commit-tree`, ANTES de
	// invocar `merge --ff-only`, para no avanzar si se sustituyó la ruta o `.git` (R2-A2, R3-A2).
	if _, _, idErr := git.VerifyRepoCheckoutIdentity(ctx, s.RepoDir, repoID, gitDirID); idErr != nil {
		if errors.Is(idErr, git.ErrRelay) {
			return idErr
		}
		return &LaneIntegratePrecheckError{
			Code:    "lane.repo_unavailable",
			RepoDir: s.RepoDir,
			Message: idErr.Error(),
			Cause:   idErr,
		}
	}

	// 2b. Avanzar el checkout sin cancelar a mitad y verificar siempre el estado posterior.
	advCtx := context.WithoutCancel(ctx)
	mergeErr := git.MergeFFOnly(advCtx, s.RepoDir, newCommit)
	if errors.Is(mergeErr, git.ErrRelay) {
		return &LaneIntegrateUnverifiedRelayError{
			RepoDir:       s.RepoDir,
			TargetBranch:  s.TargetBranch,
			CreatedCommit: newCommit,
			Cause:         mergeErr,
		}
	}

	wantPostOID := newCommit
	if mergeErr != nil {
		wantPostOID = s.ExpectedCommit
	}
	post := inspectPostIntegrateState(advCtx, s.RepoDir, expectedRef, wantPostOID, repoID, gitDirID)
	if relayErr := post.firstRelayErr(); relayErr != nil {
		return &LaneIntegrateUnverifiedRelayError{
			RepoDir:       s.RepoDir,
			TargetBranch:  s.TargetBranch,
			CreatedCommit: newCommit,
			Cause:         relayErr,
		}
	}
	if mergeErr == nil {
		if ok, _ := post.matchesExpected(expectedRef, newCommit, s.TreeOID); ok {
			reportVerifiedCommit(ctx, s.RepoDir, newCommit)
			return nil
		}
		// Si `merge --ff-only` terminó con éxito pero la verificación posterior falló,
		// nunca ejecutar CAS de recuperación: devolver publish_failed directamente (A1).
		return buildPublishError(s, expectedRef, newCommit, post, nil)
	}

	// 4. Recuperación de un lock: únicamente cuando el adaptador de Git devuelve
	// un `*git.RefLockError` para la referencia exacta `expectedRef` respecto del
	// gitdir verificado (R2-A1, R3-A1, R4-A1, R5-B1), el checkout conserva su
	// identidad y todas las lecturas posteriores (incluido el cierre atómico de
	// instantánea con índice y estado bajo `prepare`) confirman HEAD en la rama
	// esperada, la rama en ExpectedCommit y el índice ya en TreeOID. El CAS se
	// ejecuta mediante transacción `update-ref --no-deref --stdin` con `prepare`,
	// revalidando bajo `prepare` HEAD, identidad e índice antes de `commit` (R3-A3, R4-A2, R5-A1).
	cause := mergeErr
	var lockErr *git.RefLockError
	isExpectedLock := errors.As(mergeErr, &lockErr) && lockErr.Ref == expectedRef
	canRecoverLock := isExpectedLock &&
		post.identityErr == nil && post.finalIdentityErr == nil && post.closeIdentityErr == nil &&
		post.headErr == nil && post.headSym && post.headRef == expectedRef &&
		post.finalHeadErr == nil && post.finalHeadSym && post.finalHeadRef == expectedRef &&
		post.closeHeadVerified && post.closeChecked && post.closeHeadErr == nil && post.closeHeadSym && post.closeHeadRef == expectedRef &&
		post.closeHeadOIDErr == nil && post.closeHeadOID == s.ExpectedCommit &&
		post.closeExpectedErr == nil && post.closeExpectedExists && post.closeExpectedOID == s.ExpectedCommit &&
		post.expectedErr == nil && post.expectedExists && post.expectedOID == s.ExpectedCommit &&
		post.actualErr == nil && post.actualExists && post.actualOID == s.ExpectedCommit &&
		post.finalExpectedErr == nil && post.finalExpectedExists && post.finalExpectedOID == s.ExpectedCommit &&
		post.finalActualErr == nil && post.finalActualExists && post.finalActualOID == s.ExpectedCommit &&
		post.indexErr == nil && post.indexTree == s.TreeOID &&
		post.finalIndexErr == nil && post.finalIndexTree == s.TreeOID &&
		post.closeIndexErr == nil && post.closeIndexTree == s.TreeOID &&
		post.closeStatusErr == nil && len(post.closeStatus.InProgressOps) == 0 && len(post.closeStatus.IndexFlagFiles) == 0 &&
		(s.TreeOID != s.ExpectedIndexTree || (post.statusErr == nil && post.status.CleanIgnoringIgnored() && post.closeStatus.CleanIgnoringIgnored()))
	if canRecoverLock {
		checkUnderCASPrepare := func(chkCtx context.Context) error {
			idxBefore, idxBeforeEx, idxBeforeErr := git.ReadIndexHash(chkCtx, s.RepoDir)
			if errors.Is(idxBeforeErr, git.ErrRelay) {
				return idxBeforeErr
			}
			if _, _, err := git.VerifyRepoCheckoutIdentity(chkCtx, s.RepoDir, repoID, gitDirID); err != nil {
				return err
			}
			curIdx, idxErr := git.WriteIndexTree(chkCtx, s.RepoDir)
			if idxErr != nil {
				return fmt.Errorf("revalidar índice bajo prepare: %w", idxErr)
			}
			if curIdx != s.TreeOID {
				return fmt.Errorf("el árbol del índice cambió a %s bajo prepare (se esperaba %s)", curIdx, s.TreeOID)
			}
			curSt, stErr := git.InspectWorktreeStatus(chkCtx, s.RepoDir)
			if stErr != nil {
				return fmt.Errorf("revalidar estado bajo prepare: %w", stErr)
			}
			if len(curSt.InProgressOps) > 0 || len(curSt.IndexFlagFiles) > 0 || (s.TreeOID == s.ExpectedIndexTree && !curSt.CleanIgnoringIgnored()) {
				return fmt.Errorf("el checkout cambió bajo prepare: %s", describeTargetDirty(curSt))
			}
			idxAfter, idxAfterEx, idxAfterErr := git.ReadIndexHash(chkCtx, s.RepoDir)
			if errors.Is(idxAfterErr, git.ErrRelay) {
				return idxAfterErr
			}
			if idxBeforeErr != nil || idxAfterErr != nil || idxBeforeEx != idxAfterEx || idxBefore != idxAfter {
				return errors.New("el archivo de índice cambió bajo prepare antes de commit")
			}
			if _, _, err := git.StatCheckoutPair(chkCtx, s.RepoDir, repoID, gitDirID); err != nil {
				return err
			}
			return nil
		}
		if _, _, idErr := git.VerifyRepoCheckoutIdentity(advCtx, s.RepoDir, repoID, gitDirID); idErr == nil {
			casErr := git.UpdateRefCASIfHead(advCtx, s.RepoDir, expectedRef, newCommit, s.ExpectedCommit, checkUnderCASPrepare)
			if errors.Is(casErr, git.ErrRelay) {
				return &LaneIntegrateUnverifiedRelayError{
					RepoDir:       s.RepoDir,
					TargetBranch:  s.TargetBranch,
					CreatedCommit: newCommit,
					Cause:         casErr,
				}
			}
			post = inspectPostIntegrateState(advCtx, s.RepoDir, expectedRef, newCommit, repoID, gitDirID)
			if relayErr := post.firstRelayErr(); relayErr != nil {
				return &LaneIntegrateUnverifiedRelayError{
					RepoDir:       s.RepoDir,
					TargetBranch:  s.TargetBranch,
					CreatedCommit: newCommit,
					Cause:         relayErr,
				}
			}
			if casErr == nil {
				if ok, _ := post.matchesExpected(expectedRef, newCommit, s.TreeOID); ok {
					reportVerifiedCommit(ctx, s.RepoDir, newCommit)
					return nil
				}
				cause = nil
			} else {
				cause = casErr
			}
		} else {
			if errors.Is(idErr, git.ErrRelay) {
				return &LaneIntegrateUnverifiedRelayError{
					RepoDir:       s.RepoDir,
					TargetBranch:  s.TargetBranch,
					CreatedCommit: newCommit,
					Cause:         idErr,
				}
			}
			cause = idErr
		}
	}

	// 5. Cualquier otra divergencia es publish_failed con el estado completo; no se restaura nada.
	return buildPublishError(s, expectedRef, newCommit, post, cause)
}

func buildPublishError(s plan.GitLaneIntegrateStep, expectedRef, newCommit string, post postIntegrateState, cause error) *LaneIntegratePublishError {
	// Seleccionar la instantánea más reciente y coherente: cierre atómico >
	// segunda lectura > primera lectura, sin mezclar rama/OID de lecturas
	// distintas, respetando la ausencia comprobada de la rama esperada y sin
	// reutilizar jamás un índice previo cuando el índice final falló o HEAD
	// cambió después de leerlo (R2-M1, R3-M1, R4-A2, R4-M1, R5-A1, R5-M1).
	var (
		actualBranch      string
		actualDetached    bool
		expectedBranchOID string
		expectedMissing   bool
		actualBranchOID   string
		indexTree         string
	)
	latestExpectedStatus := func() (string, bool) {
		if post.closeExpectedErr != nil {
			// Si falló la lectura más reciente de la rama esperada, no reutilizar un
			// OID obsoleto de un muestreo anterior (informar desconocido).
			return "", false
		}
		if !post.closeExpectedExists {
			return "", true
		}
		return post.closeExpectedOID, false
	}
	useFinal := post.finalHeadErr == nil && post.finalExpectedErr == nil && post.finalActualErr == nil
	expectedBranchOID, expectedMissing = latestExpectedStatus()
	switch {
	case post.closeHeadErr == nil:
		if post.closeHeadSym {
			actualBranch = strings.TrimPrefix(post.closeHeadRef, "refs/heads/")
		} else {
			actualDetached = true
		}
		if post.closeHeadOIDErr == nil {
			actualBranchOID = post.closeHeadOID
		}
		if post.closeChecked {
			// El índice fue observado directamente dentro del cierre bloqueado:
			// usar ese árbol si no falló; si falló o cambió, dejarlo desconocido.
			if post.closeIndexErr == nil {
				indexTree = post.closeIndexTree
			}
		} else if !post.closeLockLost {
			// Si no se perdió la confirmación del cierre tras `prepare`, solo
			// informar `finalIndexTree` si se leyó sin error y HEAD no cambió
			// entre la segunda lectura y el diagnóstico de cierre (R2-M1, R6-M1).
			closeMatchesFinal := useFinal &&
				post.closeHeadSym == post.finalHeadSym &&
				post.closeHeadRef == post.finalHeadRef &&
				post.closeHeadOIDErr == nil &&
				post.closeHeadOID == post.finalActualOID
			if closeMatchesFinal && post.finalIndexErr == nil {
				indexTree = post.finalIndexTree
			}
		}
	case useFinal:
		if post.finalHeadSym {
			actualBranch = strings.TrimPrefix(post.finalHeadRef, "refs/heads/")
		} else {
			actualDetached = true
		}
		actualBranchOID = post.finalActualOID
		if !post.closeLockLost && post.finalIndexErr == nil {
			indexTree = post.finalIndexTree
		}
	default:
		if post.headErr == nil {
			if post.headSym {
				actualBranch = strings.TrimPrefix(post.headRef, "refs/heads/")
			} else {
				actualDetached = true
			}
		}
		if post.actualErr == nil {
			actualBranchOID = post.actualOID
		}
		// Nunca reutilizar el índice de la primera lectura si falló la lectura
		// final o si se perdió la confirmación del bloqueo de cierre (R4-M1, R6-M1).
		if !post.closeLockLost && post.indexErr == nil && post.finalIndexErr == nil && post.indexTree == post.finalIndexTree {
			indexTree = post.indexTree
		}
	}

	diverged := post.divergedBetweenChecks()
	_, reason := post.matchesExpected(expectedRef, newCommit, s.TreeOID)
	expectedLabel := formatExpectedBranchState(expectedBranchOID, expectedMissing)
	var detail string
	switch {
	case diverged:
		detail = fmt.Sprintf("el estado del repositorio cambió durante la verificación posterior (resultado incierto; última observación: HEAD=%s, %s=%s)",
			formatActualHead(actualBranch, actualDetached, actualBranchOID), s.TargetBranch, expectedLabel)
	case expectedMissing:
		detail = fmt.Sprintf("la rama esperada %s dejó de existir tras el avance (HEAD=%s)",
			s.TargetBranch, formatActualHead(actualBranch, actualDetached, actualBranchOID))
	case actualBranch != "" && actualBranch != s.TargetBranch && actualBranchOID == newCommit && expectedBranchOID != newCommit:
		detail = fmt.Sprintf("avanzó la rama %s (%s) en lugar de la rama esperada %s (%s)", actualBranch, actualBranchOID, s.TargetBranch, expectedLabel)
	case actualBranch != "" && actualBranch != s.TargetBranch:
		detail = fmt.Sprintf("HEAD pasó a la rama %s (%s) en lugar de la rama esperada %s (%s)", actualBranch, actualBranchOID, s.TargetBranch, expectedLabel)
	case actualDetached:
		detail = fmt.Sprintf("HEAD quedó separado (%s) en lugar de la rama esperada %s (%s)", actualBranchOID, s.TargetBranch, expectedLabel)
	case reason != "":
		detail = reason
	case cause != nil:
		detail = cause.Error()
	default:
		detail = "el estado posterior al avance no coincide con lo esperado"
	}

	msg := fmt.Sprintf("falló la publicación en %s: %s (rama esperada %s=%s, actual=%s, índice=%s, commit creado=%s)",
		s.RepoDir, detail, s.TargetBranch, expectedLabel, formatActualHead(actualBranch, actualDetached, actualBranchOID), valueOrUnknown(indexTree), newCommit)
	if cause != nil {
		msg += fmt.Sprintf(": %v", cause)
	}

	return &LaneIntegratePublishError{
		RepoDir:           s.RepoDir,
		ExpectedBranch:    s.TargetBranch,
		ExpectedBranchOID: expectedBranchOID,
		ActualBranch:      actualBranch,
		ActualDetached:    actualDetached,
		ActualBranchOID:   actualBranchOID,
		IndexTree:         indexTree,
		CreatedCommit:     newCommit,
		Message:           msg,
		Cause:             cause,
	}
}

func formatExpectedBranchState(oid string, missing bool) string {
	if missing {
		return "<ausente>"
	}
	return valueOrUnknown(oid)
}

func formatActualHead(branch string, detached bool, oid string) string {
	switch {
	case detached:
		return "HEAD-separado@" + valueOrUnknown(oid)
	case branch != "":
		return branch + "=" + valueOrUnknown(oid)
	default:
		return valueOrUnknown(oid)
	}
}

func valueOrUnknown(v string) string {
	if strings.TrimSpace(v) == "" {
		return "<desconocido>"
	}
	return v
}

func describeTargetDirty(st git.WorktreeStatus) string {
	var parts []string
	if len(st.InProgressOps) > 0 {
		parts = append(parts, "operación Git en curso ("+strings.Join(st.InProgressOps, ", ")+")")
	}
	if len(st.DirtyFiles) > 0 {
		parts = append(parts, fmt.Sprintf("cambios o archivos sin commit (%s)", strings.Join(st.DirtyFiles, ", ")))
	}
	if len(st.IndexFlagFiles) > 0 {
		parts = append(parts, fmt.Sprintf("archivos con marcas de índice (%s)", strings.Join(st.IndexFlagFiles, ", ")))
	}
	return strings.Join(parts, "; ")
}
