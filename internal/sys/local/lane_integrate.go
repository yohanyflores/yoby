package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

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

func formatDevIno(info os.FileInfo) (string, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("no se pudo leer la identidad dev:ino del directorio")
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}

func canonicalLocalPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

func statCheckoutPair(repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	parentInfo, err := os.Lstat(filepath.Dir(repoDir))
	if err != nil {
		return "", "", fmt.Errorf("no se puede inspeccionar el directorio padre de %s: %w", repoDir, err)
	}
	if parentInfo.Mode()&os.ModeSymlink != 0 || !parentInfo.IsDir() {
		return "", "", fmt.Errorf("el directorio padre de %s es un enlace simbólico o no es un directorio", repoDir)
	}

	repoInfo, err := os.Lstat(repoDir)
	if err != nil {
		return "", "", fmt.Errorf("no se puede acceder al repositorio %s: %w", repoDir, err)
	}
	if repoInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("el repositorio %s fue reemplazado por un enlace simbólico", repoDir)
	}
	if !repoInfo.IsDir() {
		return "", "", fmt.Errorf("la ruta del repositorio %s no es un directorio", repoDir)
	}
	gotRepoID, err := formatDevIno(repoInfo)
	if err != nil {
		return "", "", err
	}
	if wantRepoID != "" && gotRepoID != wantRepoID {
		return "", "", fmt.Errorf("el checkout %s cambió de identidad (%s != %s)", repoDir, gotRepoID, wantRepoID)
	}

	gitEntry := filepath.Join(repoDir, ".git")
	gitInfo, err := os.Lstat(gitEntry)
	if err != nil {
		return "", "", fmt.Errorf("no se puede acceder a %s: %w", gitEntry, err)
	}
	if gitInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("%s es un enlace simbólico", gitEntry)
	}
	if !gitInfo.IsDir() {
		return "", "", fmt.Errorf("%s no es el directorio de un clon principal", gitEntry)
	}
	gotGitDirID, err := formatDevIno(gitInfo)
	if err != nil {
		return "", "", err
	}
	if wantGitDirID != "" && gotGitDirID != wantGitDirID {
		return "", "", fmt.Errorf("el directorio .git de %s cambió de identidad (%s != %s)", repoDir, gotGitDirID, wantGitDirID)
	}
	return gotRepoID, gotGitDirID, nil
}

// verifyRepoCheckoutIdentity comprueba que repoDir y repoDir/.git son directorios
// reales (sin enlaces simbólicos), conservan su identidad dev:ino anclada y
// coinciden con el toplevel/gitdir/commondir que informa Git, revalidando las
// identidades al terminar de consultar las rutas (R3-A2).
func verifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	gotRepoID, gotGitDirID, err := statCheckoutPair(repoDir, wantRepoID, wantGitDirID)
	if err != nil {
		return "", "", err
	}

	gitEntry := filepath.Join(repoDir, ".git")
	paths, err := git.InspectWorktreeGitPaths(ctx, repoDir)
	if err != nil {
		return "", "", fmt.Errorf("no se pudo inspeccionar el repositorio Git %s: %w", repoDir, err)
	}
	if canonicalLocalPath(paths.TopLevel) != canonicalLocalPath(repoDir) {
		return "", "", fmt.Errorf("el toplevel de Git (%s) no coincide con %s", paths.TopLevel, repoDir)
	}
	wantGitCanonical := canonicalLocalPath(gitEntry)
	if canonicalLocalPath(paths.GitDir) != wantGitCanonical || canonicalLocalPath(paths.CommonDir) != wantGitCanonical {
		return "", "", fmt.Errorf("el directorio Git (%s) no coincide con %s", paths.GitDir, gitEntry)
	}

	// Revalidar las identidades en disco tras `rev-parse` para atrapar reemplazos
	// intercalados al volver de consultar las rutas (R3-A2).
	if _, _, err := statCheckoutPair(repoDir, gotRepoID, gotGitDirID); err != nil {
		return "", "", err
	}
	return gotRepoID, gotGitDirID, nil
}

// openAnchoredRepo abre descriptores de directorio sin seguir enlaces (`O_NOFOLLOW`)
// sobre repoDir y su `.git`, comprobando que sus inodos coinciden con la identidad
// observada (R2-A2, R3-A2). Las operaciones de Git se ejecutan sobre
// `/proc/self/fd/<repoFD>` con el gitdir anclado vía `git.WithAnchoredGitDir`
// (`--git-dir=/proc/self/fd/3 --work-tree=.`) para no seguir reemplazos de ruta
// ni de `.git`.
func openAnchoredRepo(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (repoFD int, gitDirFile *os.File, repoID, gitDirID string, err error) {
	repoFD = -1
	repoID, gitDirID, err = verifyRepoCheckoutIdentity(ctx, repoDir, wantRepoID, wantGitDirID)
	if err != nil {
		return -1, nil, "", "", err
	}
	repoFD, err = syscall.Open(repoDir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, nil, "", "", fmt.Errorf("no se pudo anclar el checkout %s: %w", repoDir, err)
	}
	var repoSt syscall.Stat_t
	if fErr := syscall.Fstat(repoFD, &repoSt); fErr != nil {
		_ = syscall.Close(repoFD)
		return -1, nil, "", "", fmt.Errorf("fstat sobre %s: %w", repoDir, fErr)
	}
	if got := fmt.Sprintf("%d:%d", repoSt.Dev, repoSt.Ino); got != repoID {
		_ = syscall.Close(repoFD)
		return -1, nil, "", "", fmt.Errorf("el checkout %s cambió al anclarlo (%s != %s)", repoDir, got, repoID)
	}
	gitFD, err := syscall.Openat(repoFD, ".git", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = syscall.Close(repoFD)
		return -1, nil, "", "", fmt.Errorf("no se pudo anclar %s/.git: %w", repoDir, err)
	}
	var gitSt syscall.Stat_t
	if fErr := syscall.Fstat(gitFD, &gitSt); fErr != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(repoFD)
		return -1, nil, "", "", fmt.Errorf("fstat sobre %s/.git: %w", repoDir, fErr)
	}
	if got := fmt.Sprintf("%d:%d", gitSt.Dev, gitSt.Ino); got != gitDirID {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(repoFD)
		return -1, nil, "", "", fmt.Errorf("el directorio .git de %s cambió al anclarlo (%s != %s)", repoDir, got, gitDirID)
	}
	gitDirFile = os.NewFile(uintptr(gitFD), filepath.Join(repoDir, ".git"))
	return repoFD, gitDirFile, repoID, gitDirID, nil
}

func readAnchoredIndexBytes(gitDirFile *os.File) ([]byte, bool, error) {
	if gitDirFile == nil {
		return nil, false, nil
	}
	fd, err := syscall.Openat(int(gitDirFile.Fd()), "index", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, false, nil
		}
		return nil, false, err
	}
	f := os.NewFile(uintptr(fd), "<gitdir-anclado>/index")
	data, readErr := io.ReadAll(f)
	_ = f.Close()
	if readErr != nil {
		return nil, false, readErr
	}
	return data, true, nil
}

func inspectPostIntegrateState(rawCtx, anchoredCtx context.Context, gitDirFile *os.File, repoDir, anchoredDir, expectedRef, wantHeadOID, wantRepoID, wantGitDirID string) postIntegrateState {
	var p postIntegrateState
	_, _, p.identityErr = verifyRepoCheckoutIdentity(rawCtx, repoDir, wantRepoID, wantGitDirID)
	p.headRef, p.headSym, p.headErr = git.ReadHeadSymbolicRef(anchoredCtx, anchoredDir)
	p.expectedOID, p.expectedExists, p.expectedErr = git.LookupRef(anchoredCtx, anchoredDir, expectedRef)
	if p.headErr == nil && p.headSym && p.headRef != "" {
		p.actualOID, p.actualExists, p.actualErr = git.LookupRef(anchoredCtx, anchoredDir, p.headRef)
	} else {
		p.actualOID, p.actualErr = git.ResolveCommit(anchoredCtx, anchoredDir, "HEAD")
		p.actualExists = p.actualErr == nil && p.actualOID != ""
	}
	p.indexTree, p.indexErr = git.WriteIndexTree(anchoredCtx, anchoredDir)
	p.status, p.statusErr = git.InspectWorktreeStatus(anchoredCtx, anchoredDir)

	// Revalidar de forma coherente identidad, rama final, su OID, la rama
	// esperada y el índice al final para detectar escrituras o cambios de rama
	// concurrentes sin mezclar lecturas de momentos distintos (A2, R2-M1).
	_, _, p.finalIdentityErr = verifyRepoCheckoutIdentity(rawCtx, repoDir, wantRepoID, wantGitDirID)
	p.finalHeadRef, p.finalHeadSym, p.finalHeadErr = git.ReadHeadSymbolicRef(anchoredCtx, anchoredDir)
	p.finalExpectedOID, p.finalExpectedExists, p.finalExpectedErr = git.LookupRef(anchoredCtx, anchoredDir, expectedRef)
	if p.finalHeadErr == nil && p.finalHeadSym && p.finalHeadRef != "" {
		p.finalActualOID, p.finalActualExists, p.finalActualErr = git.LookupRef(anchoredCtx, anchoredDir, p.finalHeadRef)
	} else {
		p.finalActualOID, p.finalActualErr = git.ResolveCommit(anchoredCtx, anchoredDir, "HEAD")
		p.finalActualExists = p.finalActualErr == nil && p.finalActualOID != ""
	}
	p.finalIndexTree, p.finalIndexErr = git.WriteIndexTree(anchoredCtx, anchoredDir)

	// Cierre atómico de la instantánea: verificar `HEAD` con `git update-ref --stdin`
	// (`start` / `verify HEAD <wantHeadOID>` / `prepare`), y bajo esos bloqueos
	// (`HEAD.lock` y `<branch>.lock`) revalidar rama simbólica, identidad, rama
	// esperada, árbol del índice y limpieza del árbol de trabajo (en ese orden,
	// con `git status` como última lectura de subproceso, antes de comprobar en
	// memoria que los bytes de `.git/index` y el par `dev:ino` no cambiaron)
	// exigiendo `abort: ok` y salida 0 (R3-A3, R4-A2, R5-A1, R5-A2, R6-A1).
	callbackRan := false
	checkUnderPrepare := func(_ context.Context) error {
		callbackRan = true
		idxBefore, idxBeforeEx, idxBeforeErr := readAnchoredIndexBytes(gitDirFile)
		_, _, p.closeIdentityErr = verifyRepoCheckoutIdentity(rawCtx, repoDir, wantRepoID, wantGitDirID)
		p.closeExpectedOID, p.closeExpectedExists, p.closeExpectedErr = git.LookupRef(anchoredCtx, anchoredDir, expectedRef)
		p.closeIndexTree, p.closeIndexErr = git.WriteIndexTree(anchoredCtx, anchoredDir)
		p.closeStatus, p.closeStatusErr = git.InspectWorktreeStatus(anchoredCtx, anchoredDir)
		idxAfter, idxAfterEx, idxAfterErr := readAnchoredIndexBytes(gitDirFile)
		if idxBeforeErr != nil || idxAfterErr != nil || idxBeforeEx != idxAfterEx || !bytes.Equal(idxBefore, idxAfter) {
			p.closeIndexTree = ""
			p.closeIndexErr = errors.New("el archivo de índice cambió durante la verificación de cierre")
		}
		if p.closeIdentityErr == nil {
			if _, _, sErr := statCheckoutPair(repoDir, wantRepoID, wantGitDirID); sErr != nil {
				p.closeIdentityErr = sErr
			}
		}
		return nil
	}
	if wantHeadOID != "" {
		ref, sym, vErr := git.VerifyHeadLocked(anchoredCtx, anchoredDir, wantHeadOID, checkUnderPrepare)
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
			if obsOID, oErr := git.ResolveCommit(anchoredCtx, anchoredDir, "HEAD"); oErr == nil && obsOID != "" {
				if dRef, dSym, dErr := git.VerifyHeadLocked(anchoredCtx, anchoredDir, obsOID, nil); dErr == nil {
					p.closeHeadRef = dRef
					p.closeHeadSym = dSym
					p.closeHeadErr = nil
					p.closeHeadOID = obsOID
					p.closeHeadOIDErr = nil
				} else {
					r1, s1, e1 := git.ReadHeadSymbolicRef(anchoredCtx, anchoredDir)
					oid2, e2 := git.ResolveCommit(anchoredCtx, anchoredDir, "HEAD")
					r2, s2, e3 := git.ReadHeadSymbolicRef(anchoredCtx, anchoredDir)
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
			} else {
				// HEAD no resuelve a ningún commit (p. ej. rama esperada borrada sin
				// cambiar HEAD): leer la referencia simbólica igualmente y omitir el
				// OID actual no verificable en lugar de caer al OID anterior (R6-M2).
				if r, s, e := git.ReadHeadSymbolicRef(anchoredCtx, anchoredDir); e == nil {
					p.closeHeadRef = r
					p.closeHeadSym = s
					p.closeHeadErr = nil
					p.closeHeadOID = ""
					if oErr != nil {
						p.closeHeadOIDErr = oErr
					} else {
						p.closeHeadOIDErr = errors.New("HEAD no apunta a un commit verificable")
					}
				}
			}
			p.closeExpectedOID, p.closeExpectedExists, p.closeExpectedErr = git.LookupRef(anchoredCtx, anchoredDir, expectedRef)
			_, _, p.closeIdentityErr = verifyRepoCheckoutIdentity(rawCtx, repoDir, wantRepoID, wantGitDirID)
		}
	} else {
		p.closeExpectedOID, p.closeExpectedExists, p.closeExpectedErr = git.LookupRef(anchoredCtx, anchoredDir, expectedRef)
	}
	return p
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

	// 1. Antes: anclar el checkout y `.git` por descriptor (sin seguir symlinks)
	// y revalidar todo el estado sin efectos (A3, R2-A2, R3-A2).
	repoFD, gitDirFile, repoID, gitDirID, idErr := openAnchoredRepo(ctx, s.RepoDir, s.ExpectedRepoIdentity, s.ExpectedGitDirIdentity)
	if idErr != nil {
		return &LaneIntegratePrecheckError{
			Code:    "lane.repo_unavailable",
			RepoDir: s.RepoDir,
			Message: idErr.Error(),
			Cause:   idErr,
		}
	}
	defer func() {
		_ = gitDirFile.Close()
		_ = syscall.Close(repoFD)
	}()
	anchoredDir := fmt.Sprintf("/proc/self/fd/%d", repoFD)
	anchoredCtx := git.WithAnchoredGitDir(ctx, gitDirFile)

	headRef, headSym, err := git.ReadHeadSymbolicRef(anchoredCtx, anchoredDir)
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
	branchOID, exists, err := git.LookupRef(anchoredCtx, anchoredDir, expectedRef)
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
	st, err := git.InspectWorktreeStatus(anchoredCtx, anchoredDir)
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
	indexTree, err := git.WriteIndexTree(anchoredCtx, anchoredDir)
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
	collisions, err := git.CheckTargetCollisions(anchoredCtx, anchoredDir, s.ExpectedCommit, s.TreeOID)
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

	// Confirmar justo antes de `commit-tree` que la ruta en disco sigue anclada al mismo checkout.
	if _, _, idErr := verifyRepoCheckoutIdentity(ctx, s.RepoDir, repoID, gitDirID); idErr != nil {
		return &LaneIntegratePrecheckError{
			Code:    "lane.repo_unavailable",
			RepoDir: s.RepoDir,
			Message: idErr.Error(),
			Cause:   idErr,
		}
	}

	// 2a. Crear el commit de integración sobre el descriptor y gitdir anclados (solo escribe un objeto sin ref).
	if err := ctx.Err(); err != nil {
		return err
	}
	newCommit, err := git.CommitTreeWithMessage(anchoredCtx, anchoredDir, s.TreeOID, s.ExpectedCommit, s.Message)
	if err != nil {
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
	// invocar `merge --ff-only`, para no escribir en otro clon si se sustituyó
	// la ruta o `.git` durante `commit-tree` (R2-A2, R3-A2).
	if _, _, idErr := verifyRepoCheckoutIdentity(ctx, s.RepoDir, repoID, gitDirID); idErr != nil {
		return &LaneIntegratePrecheckError{
			Code:    "lane.repo_unavailable",
			RepoDir: s.RepoDir,
			Message: idErr.Error(),
			Cause:   idErr,
		}
	}

	// 2b. Avanzar el checkout y gitdir anclados sin cancelar a mitad y verificar siempre el estado posterior.
	advCtx := context.WithoutCancel(ctx)
	advAnchoredCtx := git.WithAnchoredGitDir(advCtx, gitDirFile)
	mergeErr := git.MergeFFOnly(advAnchoredCtx, anchoredDir, newCommit)

	wantPostOID := newCommit
	if mergeErr != nil {
		wantPostOID = s.ExpectedCommit
	}
	post := inspectPostIntegrateState(advCtx, advAnchoredCtx, gitDirFile, s.RepoDir, anchoredDir, expectedRef, wantPostOID, repoID, gitDirID)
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
		checkUnderCASPrepare := func(_ context.Context) error {
			idxBefore, idxBeforeEx, idxBeforeErr := readAnchoredIndexBytes(gitDirFile)
			if _, _, err := verifyRepoCheckoutIdentity(advCtx, s.RepoDir, repoID, gitDirID); err != nil {
				return err
			}
			curIdx, idxErr := git.WriteIndexTree(advAnchoredCtx, anchoredDir)
			if idxErr != nil {
				return fmt.Errorf("revalidar índice bajo prepare: %w", idxErr)
			}
			if curIdx != s.TreeOID {
				return fmt.Errorf("el árbol del índice cambió a %s bajo prepare (se esperaba %s)", curIdx, s.TreeOID)
			}
			curSt, stErr := git.InspectWorktreeStatus(advAnchoredCtx, anchoredDir)
			if stErr != nil {
				return fmt.Errorf("revalidar estado bajo prepare: %w", stErr)
			}
			if len(curSt.InProgressOps) > 0 || len(curSt.IndexFlagFiles) > 0 || (s.TreeOID == s.ExpectedIndexTree && !curSt.CleanIgnoringIgnored()) {
				return fmt.Errorf("el checkout cambió bajo prepare: %s", describeTargetDirty(curSt))
			}
			idxAfter, idxAfterEx, idxAfterErr := readAnchoredIndexBytes(gitDirFile)
			if idxBeforeErr != nil || idxAfterErr != nil || idxBeforeEx != idxAfterEx || !bytes.Equal(idxBefore, idxAfter) {
				return errors.New("el archivo de índice cambió bajo prepare antes de commit")
			}
			if _, _, err := statCheckoutPair(s.RepoDir, repoID, gitDirID); err != nil {
				return err
			}
			return nil
		}
		if _, _, idErr := verifyRepoCheckoutIdentity(advCtx, s.RepoDir, repoID, gitDirID); idErr == nil {
			casErr := git.UpdateRefCASIfHead(advAnchoredCtx, anchoredDir, expectedRef, newCommit, s.ExpectedCommit, checkUnderCASPrepare)
			post = inspectPostIntegrateState(advCtx, advAnchoredCtx, gitDirFile, s.RepoDir, anchoredDir, expectedRef, newCommit, repoID, gitDirID)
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
