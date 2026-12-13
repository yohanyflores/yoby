package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// LaneBaseConfigKey devuelve la clave de configuración de Git donde yoby
// registra el commit de partida de la rama de una lane (`branch.<rama>.yobyBase`).
func LaneBaseConfigKey(branch string) string {
	return "branch." + branch + ".yobyBase"
}

// CommitSummary resume un commit devuelto por ListCommits.
type CommitSummary struct {
	OID     string `json:"oid"`
	Subject string `json:"subject"`
	IsMerge bool   `json:"is_merge,omitempty"`
}

// LaneMark representa una marca de integración `Yoby-Lane: <nombre> <commit> <base>`
// parseada del último párrafo de un commit del destino.
type LaneMark struct {
	IntegrationCommit string
	Lane              string
	LaneCommit        string
	BaseCommit        string
}

// MergeConflict describe un conflicto predicho por `git merge-tree --write-tree -z --messages`.
type MergeConflict struct {
	Type    string   `json:"type"`
	Paths   []string `json:"paths,omitempty"`
	Message string   `json:"message,omitempty"`
}

// MergeTreeResult recoge el resultado de `git merge-tree --write-tree -z --name-only --messages`.
type MergeTreeResult struct {
	TreeOID         string
	HasConflicts    bool
	ConflictedPaths []string
	Conflicts       []MergeConflict
}

// FileChange describe un cambio de archivo entre el destino y el árbol final.
type FileChange struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
}

var virtualTargetEnv = map[string]string{
	"GIT_AUTHOR_NAME":     "yoby",
	"GIT_AUTHOR_EMAIL":    "yoby@localhost",
	"GIT_AUTHOR_DATE":     "1970-01-01T00:00:00Z",
	"GIT_COMMITTER_NAME":  "yoby",
	"GIT_COMMITTER_EMAIL": "yoby@localhost",
	"GIT_COMMITTER_DATE":  "1970-01-01T00:00:00Z",
}

func exitCodeOf(err error) (int, bool) {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), true
	}
	return 0, false
}

func isAllowedExit(ctx context.Context, err error, op string, allowedCode int) (bool, error) {
	if ctx.Err() != nil {
		return false, classifyGitError(op, err)
	}
	classified := classifyGitError(op, err)
	if errors.Is(classified, ErrIncompatible) {
		return false, classified
	}
	if code, ok := exitCodeOf(err); ok && code == allowedCode {
		return true, nil
	}
	return false, classified
}

func isHexOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// ReadLaneBase lee el commit base registrado en la configuración local del
// repositorio (`branch.<rama>.yobyBase`). Devuelve ("", false, nil) si no existe.
func ReadLaneBase(ctx context.Context, repoDir, branch string) (string, bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git config: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(branch) == "" {
		return "", false, errors.New("git config: la rama no puede estar vacía")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "config", "--local", "--get", LaneBaseConfigKey(branch))
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config", 1); allowed {
			return "", false, nil
		} else {
			return "", false, ferr
		}
	}
	val := strings.TrimSpace(out)
	if val == "" {
		return "", false, nil
	}
	return val, true, nil
}

// WriteLaneBase registra oid en `branch.<branch>.yobyBase` de la configuración
// local del repositorio (ADR-0020).
func WriteLaneBase(ctx context.Context, repoDir, branch, oid string) error {
	if strings.TrimSpace(repoDir) == "" {
		return errors.New("git config: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(branch) == "" {
		return errors.New("git config: la rama no puede estar vacía")
	}
	if !isHexOID(oid) {
		return fmt.Errorf("git config: OID de base inválido %q", oid)
	}
	if _, err := runGitSafe(ctx, repoDir, "config", "--local", LaneBaseConfigKey(branch), oid); err != nil {
		return classifyGitError("git config yobyBase", err)
	}
	return nil
}

// UnsetLaneBase elimina `branch.<branch>.yobyBase` de la configuración local
// del repositorio. Si la clave no existe, no devuelve error.
func UnsetLaneBase(ctx context.Context, repoDir, branch string) error {
	if strings.TrimSpace(repoDir) == "" {
		return errors.New("git config --unset: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(branch) == "" {
		return errors.New("git config --unset: la rama no puede estar vacía")
	}
	if _, err := runGitSafe(ctx, repoDir, "config", "--local", "--unset-all", LaneBaseConfigKey(branch)); err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git config --unset yobyBase", 5); allowed {
			return nil
		} else {
			return ferr
		}
	}
	return nil
}

// CommitTreeWithMessage crea un commit en repoDir con el árbol treeOID, el
// padre parentOID y el mensaje escrito en un archivo temporal (`-F`), usando
// la identidad configurada del usuario y `runGitSafe`.
func CommitTreeWithMessage(ctx context.Context, repoDir, treeOID, parentOID, message string) (string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", errors.New("git commit-tree: el directorio no puede estar vacío")
	}
	if !isHexOID(treeOID) || !isHexOID(parentOID) {
		return "", fmt.Errorf("git commit-tree: OIDs inválidos (tree=%q, parent=%q)", treeOID, parentOID)
	}
	if strings.TrimSpace(message) == "" {
		return "", errors.New("git commit-tree: el mensaje no puede estar vacío")
	}
	tmp, err := os.CreateTemp("", "yoby-lane-msg-*")
	if err != nil {
		return "", fmt.Errorf("crear archivo temporal para mensaje de commit: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.WriteString(message); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("escribir mensaje de commit temporal: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("cerrar mensaje de commit temporal: %w", err)
	}

	out, err := runGitSafe(ctx, repoDir, "commit-tree", treeOID, "-p", parentOID, "-F", tmpPath)
	if err != nil {
		if ctx.Err() != nil {
			return "", classifyGitError("git commit-tree", err)
		}
		classified := classifyGitError("git commit-tree", err)
		if errors.Is(classified, ErrIncompatible) {
			return "", classified
		}
		if isCommitIdentityError(err) {
			return "", ErrMissingIdentity
		}
		return "", classified
	}
	oid := strings.TrimSpace(out)
	if !isHexOID(oid) {
		return "", fmt.Errorf("git commit-tree: salida inesperada %q", out)
	}
	return oid, nil
}

// RefLockError indica que Git falló específicamente al bloquear una referencia
// concreta (p. ej. `refs/heads/develop`), clasificado en el adaptador de Git
// con el nombre exacto de la referencia (R2-A1).
type RefLockError struct {
	Ref   string
	Cause error
}

func (e *RefLockError) Error() string { return e.Cause.Error() }
func (e *RefLockError) Unwrap() error { return e.Cause }

// extractLockedRef extrae la referencia exacta que Git no pudo bloquear al
// actualizar una rama (`cannot lock ref '<refs/...>': ...` o bien
// `cannot lock ref 'HEAD': Unable to create '<gitdir>/<refs/...>.lock': ...`).
// Exige delimitadores completos (`': `) para no truncar nombres de rama con
// apóstrofos (p. ej. `develop.lock'foo`), compara siempre cualquier ruta
// `Unable to create` contra los prefijos de `allowedGitDirs` verificados (tanto
// vía `HEAD` como en formato directo) y devuelve ("", false) ante cualquier
// evidencia ambigua o duplicada (R2-A1, R3-A1, R4-A1).
func extractLockedRef(msg string, allowedGitDirs ...string) (string, bool) {
	const (
		lockNeedle   = "cannot lock ref '"
		createNeedle = "Unable to create '"
	)

	var cleanDirs []string
	for _, d := range allowedGitDirs {
		d = strings.TrimRight(strings.TrimSpace(d), "/")
		if d != "" {
			cleanDirs = append(cleanDirs, d)
		}
	}

	isValidRefName := func(ref string) bool {
		if !strings.HasPrefix(ref, "refs/") {
			return false
		}
		if strings.Contains(ref, "..") || strings.Contains(ref, "//") {
			return false
		}
		for i := 0; i < len(ref); i++ {
			b := ref[i]
			if b <= 0x20 || b == 0x7f || b == '\'' || b == '\\' {
				return false
			}
		}
		return true
	}

	// parseCreateInSegment extrae y valida la ruta de `Unable to create '<path>': <err>`
	// dentro de un segmento acotado al siguiente `cannot lock ref '`.
	// Exige exactamente un `Unable to create '` y usa el último delimitador `': `
	// de la línea para no cortarse en apóstrofos dentro del nombre de la rama.
	parseCreateInSegment := func(segment string) (relRef string, hasCreate bool, ok bool) {
		ci := strings.Index(segment, createNeedle)
		if ci < 0 {
			return "", false, true
		}
		afterCreate := segment[ci+len(createNeedle):]
		// Rechazar un segundo `Unable to create '` en cualquier punto del segmento.
		if strings.Contains(afterCreate, createNeedle) {
			return "", true, false
		}
		line := afterCreate
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		line = strings.TrimSuffix(line, "\r")
		ce := strings.LastIndex(line, "': ")
		if ce <= 0 {
			return "", true, false
		}
		errTail := line[ce+3:]
		// Tras el delimitador final `': ` debe quedar el texto de errno sin apóstrofos sueltos.
		if strings.TrimSpace(errTail) == "" || strings.ContainsRune(errTail, '\'') {
			return "", true, false
		}
		lockPath := line[:ce]
		trimmed, hasLockSuffix := strings.CutSuffix(lockPath, ".lock")
		if !hasLockSuffix || len(cleanDirs) == 0 {
			return "", true, false
		}
		var matchedRef string
		matched := false
		for _, dirPrefix := range cleanDirs {
			rel, cutOK := strings.CutPrefix(trimmed, dirPrefix+"/")
			if !cutOK {
				continue
			}
			if !isValidRefName(rel) {
				return "", true, false
			}
			if matched && matchedRef != rel {
				return "", true, false
			}
			matched = true
			matchedRef = rel
		}
		if !matched {
			return "", true, false
		}
		return matchedRef, true, true
	}

	var found string
	record := func(ref string) bool {
		if !isValidRefName(ref) {
			return false
		}
		if found == "" {
			found = ref
			return true
		}
		return found == ref
	}

	if strings.Count(msg, lockNeedle) != 1 {
		return "", false
	}
	totalCreates := strings.Count(msg, createNeedle)
	if totalCreates > 1 {
		return "", false
	}
	validatedCreates := 0

	rest := msg
	for {
		idx := strings.Index(rest, lockNeedle)
		if idx < 0 {
			break
		}
		// No debe haber ningún `Unable to create '` huérfano antes de un `cannot lock ref '`.
		if validatedCreates == 0 && strings.Contains(rest[:idx], createNeedle) {
			return "", false
		}
		rest = rest[idx+len(lockNeedle):]

		// Extraer `<ref>` hasta el delimitador completo `': ` dentro de la misma línea.
		lineEnd := strings.IndexByte(rest, '\n')
		linePart := rest
		if lineEnd >= 0 {
			linePart = rest[:lineEnd]
		}
		delim := strings.Index(linePart, "': ")
		if delim <= 0 {
			return "", false
		}
		// Si `<ref>` contiene otro `cannot lock ref '` o salto, es ambiguo.
		ref := linePart[:delim]
		afterRef := rest[delim+3:]
		segment := afterRef
		if nextLock := strings.Index(segment, lockNeedle); nextLock >= 0 {
			segment = segment[:nextLock]
			rest = afterRef[nextLock:]
		} else {
			rest = ""
		}

		if ref == "HEAD" {
			// En `merge --ff-only`, Git actualiza simbólicamente HEAD y reporta el
			// archivo de bloqueo exacto de la rama destino en:
			// `Unable to create '<gitdir>/refs/heads/<rama>.lock': File exists.`
			matchedRef, hasCreate, ok := parseCreateInSegment(segment)
			if !ok || !hasCreate || !record(matchedRef) {
				return "", false
			}
			validatedCreates++
			continue
		}
		if strings.HasPrefix(ref, "refs/") {
			// En formato directo, si además viene `Unable to create '<path>': ...`,
			// validar que sea único, pertenezca al gitdir verificado y coincida exactamente con `ref`.
			matchedRef, hasCreate, ok := parseCreateInSegment(segment)
			if !ok {
				return "", false
			}
			if hasCreate {
				if matchedRef != ref {
					return "", false
				}
				validatedCreates++
			}
			if !record(ref) {
				return "", false
			}
			continue
		}
		return "", false
	}
	if validatedCreates != totalCreates {
		return "", false
	}
	return found, found != ""
}

// MergeFFOnly avanza el checkout en repoDir hasta commitOID mediante
// `git merge --ff-only --no-overwrite-ignore --no-autostash` con `runGitSafe`.
func MergeFFOnly(ctx context.Context, repoDir, commitOID string) error {
	if strings.TrimSpace(repoDir) == "" {
		return errors.New("git merge: el directorio no puede estar vacío")
	}
	if !isHexOID(commitOID) {
		return fmt.Errorf("git merge: OID inválido %q", commitOID)
	}
	var allowedGitDirs []string
	if anchoredGitDirFromContext(ctx) != nil {
		allowedGitDirs = []string{"/proc/self/fd/3"}
	} else if paths, err := InspectWorktreeGitPaths(ctx, repoDir); err == nil && strings.TrimSpace(paths.GitDir) != "" {
		allowedGitDirs = append(allowedGitDirs, filepath.Clean(paths.GitDir))
		if resolved, rErr := filepath.EvalSymlinks(paths.GitDir); rErr == nil {
			resolved = filepath.Clean(resolved)
			if resolved != allowedGitDirs[0] {
				allowedGitDirs = append(allowedGitDirs, resolved)
			}
		}
	}
	if _, err := runGitSafeWithOpts(ctx, repoDir, map[string]string{"LC_ALL": "C"}, nil, "merge", "--ff-only", "--no-overwrite-ignore", "--no-autostash", "--end-of-options", commitOID); err != nil {
		classified := classifyGitError("git merge --ff-only", err)
		if lockedRef, ok := extractLockedRef(err.Error(), allowedGitDirs...); ok {
			return &RefLockError{Ref: lockedRef, Cause: classified}
		}
		return classified
	}
	return nil
}

// UpdateRefCAS actualiza de forma condicional `fullRef` (sin seguir referencias
// simbólicas) de oldOID a newOID (`git update-ref --no-deref`).
func UpdateRefCAS(ctx context.Context, repoDir, fullRef, newOID, oldOID string) error {
	if strings.TrimSpace(repoDir) == "" {
		return errors.New("git update-ref: el directorio no puede estar vacío")
	}
	if !strings.HasPrefix(fullRef, "refs/") {
		return fmt.Errorf("git update-ref: se requiere una referencia completa (recibido %q)", fullRef)
	}
	if !isHexOID(newOID) || !isHexOID(oldOID) {
		return fmt.Errorf("git update-ref: OIDs inválidos (new=%q, old=%q)", newOID, oldOID)
	}
	if _, err := runGitSafe(ctx, repoDir, "update-ref", "--no-deref", fullRef, newOID, oldOID); err != nil {
		return classifyGitError("git update-ref", err)
	}
	return nil
}

// UpdateRefCASIfHead actualiza de forma condicional `fullRef` de oldOID a newOID
// mediante una transacción de `git update-ref --no-deref --stdin` (`start` /
// `update` / `prepare`), comprobando bajo `prepare` (con el bloqueo de la ref y
// de `HEAD` activo si es la rama actual) que `HEAD` sigue apuntando a `fullRef`
// y ejecutando `checkUnderPrepare` antes de enviar `commit` o `abort` (R3-A3).
func UpdateRefCASIfHead(ctx context.Context, repoDir, fullRef, newOID, oldOID string, checkUnderPrepare func(context.Context) error) error {
	if strings.TrimSpace(repoDir) == "" {
		return errors.New("git update-ref: el directorio no puede estar vacío")
	}
	if !strings.HasPrefix(fullRef, "refs/") {
		return fmt.Errorf("git update-ref: se requiere una referencia completa (recibido %q)", fullRef)
	}
	if !isHexOID(newOID) || !isHexOID(oldOID) {
		return fmt.Errorf("git update-ref: OIDs inválidos (new=%q, old=%q)", newOID, oldOID)
	}

	anchoredGitDir := anchoredGitDirFromContext(ctx)
	args := make([]string, 0, 20)
	if anchoredGitDir != nil {
		args = append(args, "--git-dir=/proc/self/fd/3", "--work-tree=.")
	}
	args = append(args,
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "core.sshCommand=false",
		"-c", "core.pager=cat",
		"-c", "core.editor=false",
		"-c", "diff.external=",
		"-c", "protocol.ext.allow=never",
		"update-ref", "--no-deref", "--stdin",
	)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	if anchoredGitDir != nil {
		cmd.ExtraFiles = []*os.File{anchoredGitDir}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = mergeEnv(os.Environ(), map[string]string{
		"SSH_ASKPASS_REQUIRE": "never",
		"GIT_TERMINAL_PROMPT": "0",
		"LC_ALL":              "C",
	})

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("git update-ref: abrir stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("git update-ref: abrir stdout: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return classifyGitError("git update-ref", err)
	}

	abortAndWait := func(reason error) error {
		_, _ = io.WriteString(stdin, "abort\n")
		_ = stdin.Close()
		_ = cmd.Wait()
		return reason
	}

	reader := bufio.NewReader(stdout)
	expectReply := func(want string) error {
		line, rErr := reader.ReadString('\n')
		if rErr != nil {
			_ = stdin.Close()
			waitErr := cmd.Wait()
			detail := strings.TrimSpace(stderr.String())
			if detail != "" {
				return fmt.Errorf("git update-ref: %s", RedactCredentials(detail))
			}
			if waitErr != nil {
				return classifyGitError("git update-ref", waitErr)
			}
			return fmt.Errorf("git update-ref: respuesta incompleta esperando %q: %w", want, rErr)
		}
		got := strings.TrimSpace(line)
		if got != want {
			return abortAndWait(fmt.Errorf("git update-ref: respuesta inesperada %q (se esperaba %q)", got, want))
		}
		return nil
	}

	tx := fmt.Sprintf("start\nupdate %s %s %s\nprepare\n", fullRef, newOID, oldOID)
	if _, err := io.WriteString(stdin, tx); err != nil {
		return abortAndWait(fmt.Errorf("git update-ref: enviar prepare: %w", err))
	}
	if err := expectReply("start: ok"); err != nil {
		return err
	}
	if err := expectReply("prepare: ok"); err != nil {
		return err
	}

	// Con `prepare` activo, `fullRef` (y `HEAD` si es la rama activa) está
	// bloqueada: verificar que HEAD sigue apuntando exactamente a `fullRef` y
	// que la identidad del checkout no cambió antes de confirmar `commit`.
	headRef, headSym, headErr := ReadHeadSymbolicRef(ctx, repoDir)
	if headErr != nil {
		return abortAndWait(fmt.Errorf("git update-ref: no se pudo verificar HEAD bajo prepare: %w", headErr))
	}
	if !headSym || headRef != fullRef {
		return abortAndWait(fmt.Errorf("git update-ref: HEAD cambió a %q (simbólico=%v) bajo prepare; se esperaba %q (transacción abortada)", headRef, headSym, fullRef))
	}
	if checkUnderPrepare != nil {
		if chkErr := checkUnderPrepare(ctx); chkErr != nil {
			return abortAndWait(chkErr)
		}
	}

	if _, err := io.WriteString(stdin, "commit\n"); err != nil {
		return abortAndWait(fmt.Errorf("git update-ref: enviar commit: %w", err))
	}
	if err := expectReply("commit: ok"); err != nil {
		return err
	}
	closeErr := stdin.Close()
	trailing, _ := io.ReadAll(reader)
	waitErr := cmd.Wait()
	if closeErr != nil {
		return fmt.Errorf("git update-ref: cerrar stdin tras commit: %w", closeErr)
	}
	if waitErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return fmt.Errorf("git update-ref: %s", RedactCredentials(detail))
		}
		return classifyGitError("git update-ref", waitErr)
	}
	if strings.TrimSpace(string(trailing)) != "" {
		return fmt.Errorf("git update-ref: salida inesperada tras commit: %q", strings.TrimSpace(string(trailing)))
	}
	return nil
}

// VerifyHeadLocked ejecuta una transacción de solo verificación mediante
// `git update-ref --stdin` (`start` / `verify HEAD <expectedOID>` / `prepare`),
// reteniendo `HEAD.lock` y el bloqueo de la rama activa para impedir cambios de
// rama concurrentes mientras lee `symbolic-ref -q HEAD` y ejecuta
// `checkUnderPrepare`, y termina siempre con `abort` sin escribir ninguna ref
// (R4-A2).
func VerifyHeadLocked(ctx context.Context, repoDir, expectedOID string, checkUnderPrepare func(context.Context) error) (string, bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git update-ref verify: el directorio no puede estar vacío")
	}
	if !isHexOID(expectedOID) {
		return "", false, fmt.Errorf("git update-ref verify: OID inválido %q", expectedOID)
	}

	anchoredGitDir := anchoredGitDirFromContext(ctx)
	args := make([]string, 0, 20)
	if anchoredGitDir != nil {
		args = append(args, "--git-dir=/proc/self/fd/3", "--work-tree=.")
	}
	args = append(args,
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "core.sshCommand=false",
		"-c", "core.pager=cat",
		"-c", "core.editor=false",
		"-c", "diff.external=",
		"-c", "protocol.ext.allow=never",
		"update-ref", "--stdin",
	)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	if anchoredGitDir != nil {
		cmd.ExtraFiles = []*os.File{anchoredGitDir}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = mergeEnv(os.Environ(), map[string]string{
		"SSH_ASKPASS_REQUIRE": "never",
		"GIT_TERMINAL_PROMPT": "0",
		"LC_ALL":              "C",
	})

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", false, fmt.Errorf("git update-ref verify: abrir stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return "", false, fmt.Errorf("git update-ref verify: abrir stdout: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return "", false, classifyGitError("git update-ref verify", err)
	}

	abortAndWait := func(reason error) error {
		_, _ = io.WriteString(stdin, "abort\n")
		_ = stdin.Close()
		_ = cmd.Wait()
		return reason
	}

	reader := bufio.NewReader(stdout)
	expectReply := func(want string) error {
		line, rErr := reader.ReadString('\n')
		if rErr != nil {
			_ = stdin.Close()
			waitErr := cmd.Wait()
			detail := strings.TrimSpace(stderr.String())
			if detail != "" {
				return fmt.Errorf("git update-ref verify: %s", RedactCredentials(detail))
			}
			if waitErr != nil {
				return classifyGitError("git update-ref verify", waitErr)
			}
			return fmt.Errorf("git update-ref verify: respuesta incompleta esperando %q: %w", want, rErr)
		}
		got := strings.TrimSpace(line)
		if got != want {
			return abortAndWait(fmt.Errorf("git update-ref verify: respuesta inesperada %q (se esperaba %q)", got, want))
		}
		return nil
	}

	tx := fmt.Sprintf("start\nverify HEAD %s\nprepare\n", expectedOID)
	if _, err := io.WriteString(stdin, tx); err != nil {
		return "", false, abortAndWait(fmt.Errorf("git update-ref verify: enviar prepare: %w", err))
	}
	if err := expectReply("start: ok"); err != nil {
		return "", false, err
	}
	if err := expectReply("prepare: ok"); err != nil {
		return "", false, err
	}

	// Bajo `prepare`, `HEAD.lock` y la ref activa están bloqueadas:
	// la lectura simbólica de HEAD y las comprobaciones de `checkUnderPrepare`
	// se ejecutan mientras esos bloqueos siguen activos.
	headRef, headSym, headErr := ReadHeadSymbolicRef(ctx, repoDir)
	var chkErr error
	if headErr == nil && checkUnderPrepare != nil {
		chkErr = checkUnderPrepare(ctx)
	}

	// Abortar siempre la transacción sin escribir nada y exigir confirmación
	// explícita `abort: ok` + salida exitosa (0) para garantizar que el proceso
	// `git update-ref --stdin` no murió ni soltó los bloqueos antes de terminar
	// las comprobaciones (R5-A2).
	var abortErr error
	if _, wErr := io.WriteString(stdin, "abort\n"); wErr != nil {
		_ = stdin.Close()
		_ = cmd.Wait()
		abortErr = fmt.Errorf("git update-ref verify: enviar abort: %w", wErr)
	} else {
		line, rErr := reader.ReadString('\n')
		closeErr := stdin.Close()
		var trailing []byte
		if rErr == nil {
			trailing, _ = io.ReadAll(reader)
		}
		waitErr := cmd.Wait()
		switch {
		case rErr != nil:
			detail := strings.TrimSpace(stderr.String())
			if detail != "" {
				abortErr = fmt.Errorf("git update-ref verify: %s", RedactCredentials(detail))
			} else if waitErr != nil {
				abortErr = classifyGitError("git update-ref verify", waitErr)
			} else {
				abortErr = fmt.Errorf("git update-ref verify: no se confirmó abort: ok: %w", rErr)
			}
		case strings.TrimSpace(line) != "abort: ok":
			abortErr = fmt.Errorf("git update-ref verify: respuesta inesperada tras abort %q (se esperaba \"abort: ok\")", strings.TrimSpace(line))
		case closeErr != nil:
			abortErr = fmt.Errorf("git update-ref verify: cerrar stdin tras abort: %w", closeErr)
		case waitErr != nil:
			detail := strings.TrimSpace(stderr.String())
			if detail != "" {
				abortErr = fmt.Errorf("git update-ref verify: %s", RedactCredentials(detail))
			} else {
				abortErr = classifyGitError("git update-ref verify", waitErr)
			}
		case strings.TrimSpace(string(trailing)) != "":
			abortErr = fmt.Errorf("git update-ref verify: salida inesperada tras abort: %q", strings.TrimSpace(string(trailing)))
		}
	}

	if abortErr != nil {
		return "", false, abortErr
	}
	if headErr != nil {
		return "", false, fmt.Errorf("git update-ref verify: leer HEAD bajo prepare: %w", headErr)
	}
	if chkErr != nil {
		return headRef, headSym, chkErr
	}
	return headRef, headSym, nil
}

// ReadBranchCreationBase busca en el reflog de fullRef (p. ej.
// `refs/heads/lane/fix`) la entrada de creación `branch: Created from` y
// devuelve su OID. Devuelve ("", false, nil) si el reflog no existe o no la tiene.
func ReadBranchCreationBase(ctx context.Context, repoDir, fullRef string) (string, bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git log -g: el directorio no puede estar vacío")
	}
	if !strings.HasPrefix(fullRef, "refs/") {
		return "", false, fmt.Errorf("git log -g: se requiere una referencia completa (recibido %q)", fullRef)
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "log", "-g", "-z", "--format=%H%x00%gs", "--end-of-options", fullRef)
	if err != nil {
		return "", false, classifyGitError("git log -g", err)
	}
	if out == "" {
		return "", false, nil
	}
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	// Recorre desde la entrada más antigua hasta la más reciente.
	for i := len(tokens) - 2; i >= 0; i -= 2 {
		oid := tokens[i]
		subject := tokens[i+1]
		if strings.HasPrefix(subject, "branch: Created from ") && isHexOID(oid) {
			return oid, true, nil
		}
	}
	return "", false, nil
}

// ReadHeadSymbolicRef devuelve la referencia completa a la que apunta HEAD
// (p. ej. `refs/heads/develop`) y true, o ("", false, nil) si HEAD está separado.
func ReadHeadSymbolicRef(ctx context.Context, repoDir string) (string, bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git symbolic-ref: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "symbolic-ref", "-q", "HEAD")
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git symbolic-ref HEAD", 1); allowed {
			return "", false, nil
		} else {
			return "", false, ferr
		}
	}
	ref := strings.TrimSpace(out)
	if ref == "" {
		return "", false, nil
	}
	return ref, true, nil
}

// ReadOriginDefaultBranch lee `refs/remotes/origin/HEAD` y devuelve el nombre
// corto de la rama por defecto de `origin` (p. ej. `main`). Devuelve ("", false, nil)
// si `refs/remotes/origin/HEAD` no existe o no es una referencia simbólica válida.
func ReadOriginDefaultBranch(ctx context.Context, repoDir string) (string, bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", false, errors.New("git symbolic-ref: el directorio no puede estar vacío")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "symbolic-ref", "-q", "refs/remotes/origin/HEAD")
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git symbolic-ref origin/HEAD", 1); allowed {
			return "", false, nil
		} else {
			return "", false, ferr
		}
	}
	ref := strings.TrimSpace(out)
	branch, ok := strings.CutPrefix(ref, "refs/remotes/origin/")
	if !ok || branch == "" {
		return "", false, nil
	}
	return branch, true, nil
}

// ResolveTree resuelve el OID del árbol asociado al commit o revisión indicada.
func ResolveTree(ctx context.Context, repoDir, rev string) (string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", errors.New("git rev-parse: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(rev) == "" {
		return "", fmt.Errorf("%w: revisión vacía", ErrRevisionNotFound)
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "rev-parse", "--verify", "--end-of-options", rev+"^{tree}")
	if err != nil {
		classified := classifyGitError("git rev-parse", err)
		if errors.Is(classified, ErrIncompatible) || ctx.Err() != nil {
			return "", classified
		}
		return "", fmt.Errorf("%w: %s (%v)", ErrRevisionNotFound, rev, err)
	}
	oid := strings.TrimSpace(out)
	if !isHexOID(oid) {
		return "", fmt.Errorf("git rev-parse ^{tree}: salida inesperada %q", out)
	}
	return oid, nil
}

// WriteIndexTree calcula el OID del árbol actual del índice (`git write-tree`)
// sobre una copia privada del archivo de índice (`GIT_INDEX_FILE`), para nunca
// reescribir ni actualizar cache-tree en `.git/index` del repositorio real.
func WriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", errors.New("git write-tree: el directorio no puede estar vacío")
	}

	var (
		rawIdx  []byte
		readErr error
		idxDesc string
	)
	if anchoredGitDir := anchoredGitDirFromContext(ctx); anchoredGitDir != nil {
		idxDesc = "<gitdir-anclado>/index"
		fd, openErr := syscall.Openat(int(anchoredGitDir.Fd()), "index", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if openErr != nil {
			if errors.Is(openErr, syscall.ENOENT) {
				readErr = os.ErrNotExist
			} else {
				readErr = openErr
			}
		} else {
			f := os.NewFile(uintptr(fd), idxDesc)
			rawIdx, readErr = io.ReadAll(f)
			_ = f.Close()
		}
	} else {
		indexPath := ""
		gitEntry := filepath.Join(repoDir, ".git")
		if info, err := os.Lstat(gitEntry); err == nil && info.IsDir() {
			indexPath = filepath.Join(gitEntry, "index")
		} else {
			paths, err := InspectWorktreeGitPaths(ctx, repoDir)
			if err != nil {
				return "", err
			}
			indexPath = filepath.Join(paths.GitDir, "index")
		}
		idxDesc = indexPath
		rawIdx, readErr = os.ReadFile(indexPath)
	}

	tmpDir, err := os.MkdirTemp("", "yoby-index-*")
	if err != nil {
		return "", fmt.Errorf("git write-tree: crear directorio temporal para índice: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpIndex := filepath.Join(tmpDir, "index")
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return "", fmt.Errorf("git write-tree: leer índice %s: %w", idxDesc, readErr)
	}
	if readErr == nil {
		if err := os.WriteFile(tmpIndex, rawIdx, 0o600); err != nil {
			return "", fmt.Errorf("git write-tree: copiar índice temporal: %w", err)
		}
	}

	out, err := runGitSafeWithOpts(ctx, repoDir, map[string]string{"GIT_INDEX_FILE": tmpIndex}, nil, "--no-optional-locks", "write-tree")
	if err != nil {
		return "", classifyGitError("git write-tree", err)
	}
	oid := strings.TrimSpace(out)
	if !isHexOID(oid) {
		return "", fmt.Errorf("git write-tree: salida inesperada %q", out)
	}
	return oid, nil
}

// IsAncestor informa si ancestorOID es ancestro de descendantOID
// (`git merge-base --is-ancestor`).
func IsAncestor(ctx context.Context, repoDir, ancestorOID, descendantOID string) (bool, error) {
	if strings.TrimSpace(repoDir) == "" {
		return false, errors.New("git merge-base: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(ancestorOID) == "" || strings.TrimSpace(descendantOID) == "" {
		return false, errors.New("git merge-base: los commits no pueden estar vacíos")
	}
	_, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "merge-base", "--is-ancestor", "--end-of-options", ancestorOID, descendantOID)
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git merge-base --is-ancestor", 1); allowed {
			return false, nil
		} else {
			return false, ferr
		}
	}
	return true, nil
}

// IsCommitAncestor informa si ancestorOID existe como commit en el repositorio
// y es ancestro de descendantOID. Si ancestorOID no existe en el repositorio,
// devuelve (false, nil).
func IsCommitAncestor(ctx context.Context, repoDir, ancestorOID, descendantOID string) (bool, error) {
	if !isHexOID(ancestorOID) {
		return false, nil
	}
	if _, err := ResolveCommit(ctx, repoDir, ancestorOID); err != nil {
		if errors.Is(err, ErrRevisionNotFound) {
			return false, nil
		}
		return false, err
	}
	return IsAncestor(ctx, repoDir, ancestorOID, descendantOID)
}

// MergeBases devuelve todas las bases máximas comunes entre aOID y bOID
// (`git merge-base --all`). Si no comparten historia, devuelve (nil, nil).
func MergeBases(ctx context.Context, repoDir, aOID, bOID string) ([]string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git merge-base: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(aOID) == "" || strings.TrimSpace(bOID) == "" {
		return nil, errors.New("git merge-base: los commits no pueden estar vacíos")
	}
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "merge-base", "--all", "--end-of-options", aOID, bOID)
	if err != nil {
		if allowed, ferr := isAllowedExit(ctx, err, "git merge-base --all", 1); allowed {
			return nil, nil
		} else {
			return nil, ferr
		}
	}
	var bases []string
	for _, line := range strings.Split(out, "\n") {
		oid := strings.TrimSpace(line)
		if oid != "" {
			bases = append(bases, oid)
		}
	}
	return bases, nil
}

// ListMergeCommits devuelve los OIDs de commits de merge alcanzables desde
// includeOID excluyendo todos los OIDs de excludeOIDs (`git rev-list --merges`).
func ListMergeCommits(ctx context.Context, repoDir, includeOID string, excludeOIDs []string) ([]string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git rev-list: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(includeOID) == "" {
		return nil, errors.New("git rev-list: el commit inicial no puede estar vacío")
	}
	args := make([]string, 0, 6+len(excludeOIDs))
	args = append(args, "--no-optional-locks", "rev-list", "--merges", "--end-of-options", includeOID)
	seen := map[string]bool{}
	for _, ex := range excludeOIDs {
		if ex == "" || seen[ex] {
			continue
		}
		seen[ex] = true
		args = append(args, "^"+ex)
	}
	args = append(args, "--")
	out, err := runGitSafe(ctx, repoDir, args...)
	if err != nil {
		return nil, classifyGitError("git rev-list --merges", err)
	}
	var merges []string
	for _, line := range strings.Split(out, "\n") {
		oid := strings.TrimSpace(line)
		if oid != "" {
			merges = append(merges, oid)
		}
	}
	return merges, nil
}

// ListCommits devuelve los commits alcanzables desde includeOID excluyendo
// excludeOIDs, con IsMerge marcado para los commits con más de un padre.
func ListCommits(ctx context.Context, repoDir, includeOID string, excludeOIDs []string) ([]CommitSummary, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git log: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(includeOID) == "" {
		return nil, errors.New("git log: el commit inicial no puede estar vacío")
	}
	args := make([]string, 0, 7+len(excludeOIDs))
	args = append(args, "--no-optional-locks", "log", "-z", "--format=%H%x00%P%x00%s", "--end-of-options", includeOID)
	seen := map[string]bool{}
	for _, ex := range excludeOIDs {
		if ex == "" || seen[ex] {
			continue
		}
		seen[ex] = true
		args = append(args, "^"+ex)
	}
	args = append(args, "--")
	out, err := runGitSafe(ctx, repoDir, args...)
	if err != nil {
		return nil, classifyGitError("git log", err)
	}
	if out == "" {
		return nil, nil
	}
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(tokens)%3 != 0 {
		return nil, fmt.Errorf("git log: salida inesperada con %d campos", len(tokens))
	}
	commits := make([]CommitSummary, 0, len(tokens)/3)
	for i := 0; i < len(tokens); i += 3 {
		commits = append(commits, CommitSummary{
			OID:     tokens[i],
			Subject: tokens[i+2],
			IsMerge: len(strings.Fields(tokens[i+1])) > 1,
		})
	}
	return commits, nil
}

// ListLaneMarks busca marcas `Yoby-Lane: <laneName> <commit> <base>` en la
// historia de targetOID posterior a `merge-base --all targetOID baseOID`
// (o en toda la historia de targetOID si no hay ancestro común), parseándolas
// únicamente del último párrafo y filtrando por nombre de lane y baseOID.
func ListLaneMarks(ctx context.Context, repoDir, targetOID, baseOID, laneName string) ([]LaneMark, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git log marcas: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(targetOID) == "" || strings.TrimSpace(laneName) == "" {
		return nil, errors.New("git log marcas: targetOID y laneName son obligatorios")
	}

	var stopBases []string
	if strings.TrimSpace(baseOID) != "" {
		var err error
		stopBases, err = MergeBases(ctx, repoDir, targetOID, baseOID)
		if err != nil {
			return nil, err
		}
	}

	args := make([]string, 0, 10+len(stopBases))
	args = append(args,
		"--no-optional-locks",
		"log",
		"--fixed-strings",
		"--grep", "Yoby-Lane: "+laneName+" ",
		"-z",
		"--format=%H%x00%B",
		"--end-of-options",
		targetOID,
	)
	for _, mb := range stopBases {
		args = append(args, "^"+mb)
	}
	args = append(args, "--")

	out, err := runGitSafe(ctx, repoDir, args...)
	if err != nil {
		return nil, classifyGitError("git log marcas", err)
	}
	if out == "" {
		return nil, nil
	}
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(tokens)%2 != 0 {
		return nil, fmt.Errorf("git log marcas: salida inesperada con %d campos", len(tokens))
	}
	var marks []LaneMark
	for i := 0; i < len(tokens); i += 2 {
		commitOID := tokens[i]
		body := tokens[i+1]
		marks = append(marks, parseLaneMarksFromBody(body, commitOID, laneName, baseOID)...)
	}
	return marks, nil
}

func parseLaneMarksFromBody(body, integrationCommit, wantLane, wantBase string) []LaneMark {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")

	var paragraphs [][]string
	var cur []string
	for _, line := range rawLines {
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				paragraphs = append(paragraphs, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		paragraphs = append(paragraphs, cur)
	}

	// El trailer debe vivir en un párrafo final propio (al menos dos párrafos).
	if len(paragraphs) < 2 {
		return nil
	}
	lastPara := paragraphs[len(paragraphs)-1]
	for _, line := range lastPara {
		if !isTrailerLine(line) {
			return nil
		}
	}

	var marks []LaneMark
	for _, line := range lastPara {
		rest, ok := strings.CutPrefix(line, "Yoby-Lane: ")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) != 3 {
			continue
		}
		lane, laneCommit, baseCommit := fields[0], fields[1], fields[2]
		if lane != wantLane || !isHexOID(laneCommit) || !isHexOID(baseCommit) {
			continue
		}
		if wantBase != "" && baseCommit != wantBase {
			continue
		}
		marks = append(marks, LaneMark{
			IntegrationCommit: integrationCommit,
			Lane:              lane,
			LaneCommit:        laneCommit,
			BaseCommit:        baseCommit,
		})
	}
	return marks
}

func isTrailerLine(line string) bool {
	colon := strings.IndexByte(line, ':')
	if colon <= 0 || colon+1 >= len(line) {
		return false
	}
	if line[colon+1] != ' ' && line[colon+1] != '\t' {
		return false
	}
	for i := 0; i < colon; i++ {
		c := line[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && (i == 0 || c != '-') {
			return false
		}
	}
	return true
}

// CheckCommitIdentity comprueba mediante `git var GIT_AUTHOR_IDENT` y
// `git var GIT_COMMITTER_IDENT` que tanto la identidad de autor como la de
// committer sean válidas en repoDir. Si falta o es inválida cualquiera de las
// dos, devuelve ErrMissingIdentity.
func CheckCommitIdentity(ctx context.Context, repoDir string) error {
	if strings.TrimSpace(repoDir) == "" {
		return errors.New("git var: el directorio no puede estar vacío")
	}
	for _, v := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "var", v)
		if err != nil {
			if ctx.Err() != nil {
				return classifyGitError("git var "+v, err)
			}
			classified := classifyGitError("git var "+v, err)
			if errors.Is(classified, ErrIncompatible) {
				return classified
			}
			if isCommitIdentityError(err) {
				return ErrMissingIdentity
			}
			return classified
		}
		if strings.TrimSpace(out) == "" {
			return ErrMissingIdentity
		}
	}
	return nil
}

func isCommitIdentityError(err error) bool {
	if isIdentityError(err) {
		return true
	}
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "committer identity unknown") ||
		strings.Contains(msg, "unable to auto-detect name") ||
		strings.Contains(msg, "no email was given") ||
		strings.Contains(msg, "no name was given") ||
		strings.Contains(msg, "consists only of disallowed characters")
}

// CreateVirtualTarget crea un commit temporal sin referencia con el árbol de
// targetOID y padres `[targetOID, extraParents...]` (sin duplicados), con
// identidad y fecha fijas de yoby, sin firma GPG ni dependencia de la identidad
// del usuario.
func CreateVirtualTarget(ctx context.Context, repoDir, targetOID string, extraParents []string) (string, error) {
	if strings.TrimSpace(repoDir) == "" {
		return "", errors.New("git commit-tree: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(targetOID) == "" {
		return "", errors.New("git commit-tree: targetOID no puede estar vacío")
	}
	treeOID, err := ResolveTree(ctx, repoDir, targetOID)
	if err != nil {
		return "", err
	}

	args := make([]string, 0, 8+2*(1+len(extraParents)))
	args = append(args, "-c", "commit.gpgSign=false", "commit-tree", "--no-gpg-sign", treeOID, "-p", targetOID)
	seen := map[string]bool{targetOID: true}
	for _, p := range extraParents {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		args = append(args, "-p", p)
	}
	args = append(args, "-m", "yoby virtual target")

	out, err := runGitSafeWithOpts(ctx, repoDir, virtualTargetEnv, nil, args...)
	if err != nil {
		return "", classifyGitError("git commit-tree destino virtual", err)
	}
	oid := strings.TrimSpace(out)
	if !isHexOID(oid) {
		return "", fmt.Errorf("git commit-tree destino virtual: salida inesperada %q", out)
	}
	return oid, nil
}

// MergeTree calcula el merge de tres vías entre targetOID (real o destino
// virtual) y laneOID mediante `git merge-tree --write-tree -z --name-only
// --messages`, forzando `merge.renames=true` y `merge.directoryRenames=conflict`.
func MergeTree(ctx context.Context, repoDir, targetOID, laneOID string) (MergeTreeResult, error) {
	if strings.TrimSpace(repoDir) == "" {
		return MergeTreeResult{}, errors.New("git merge-tree: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(targetOID) == "" || strings.TrimSpace(laneOID) == "" {
		return MergeTreeResult{}, errors.New("git merge-tree: los commits no pueden estar vacíos")
	}
	out, err := runGitSafe(ctx, repoDir,
		"--no-optional-locks",
		"-c", "merge.renames=true",
		"-c", "merge.directoryRenames=conflict",
		"merge-tree", "--write-tree", "-z", "--name-only", "--messages",
		"--end-of-options", targetOID, laneOID,
	)
	if err == nil {
		res, parseErr := parseMergeTreeZ(out, false)
		if parseErr != nil {
			return MergeTreeResult{}, parseErr
		}
		return res, nil
	}
	allowed, ferr := isAllowedExit(ctx, err, "git merge-tree", 1)
	if !allowed {
		return MergeTreeResult{}, ferr
	}
	res, parseErr := parseMergeTreeZ(out, true)
	if parseErr != nil {
		// Una salida 1 sin árbol válido no es un conflicto, sino un error de Git.
		return MergeTreeResult{}, classifyGitError("git merge-tree", err)
	}
	return res, nil
}

func parseMergeTreeZ(out string, hasConflicts bool) (MergeTreeResult, error) {
	if out == "" {
		return MergeTreeResult{}, errors.New("git merge-tree: salida vacía")
	}
	tokens := strings.Split(out, "\x00")
	treeOID := tokens[0]
	if !isHexOID(treeOID) {
		return MergeTreeResult{}, fmt.Errorf("git merge-tree: OID de árbol inválido %q", treeOID)
	}

	res := MergeTreeResult{
		TreeOID:      treeOID,
		HasConflicts: hasConflicts,
	}

	// Sección 1: rutas en conflicto terminadas por un token vacío "".
	i := 1
	for i < len(tokens) && tokens[i] != "" {
		if hasConflicts {
			res.ConflictedPaths = append(res.ConflictedPaths, tokens[i])
		}
		i++
	}
	// Saltar el separador vacío entre la lista de rutas y los mensajes.
	if i < len(tokens) && tokens[i] == "" {
		i++
	}

	if !hasConflicts {
		return res, nil
	}

	// Sección 2: mensajes informativos y de conflicto:
	// <num_paths>\0<path_1>\0...<path_N>\0<conflict_type>\0<message>\0
	var fallbackMsgs []MergeConflict
	for i < len(tokens) && tokens[i] != "" {
		n, err := strconv.Atoi(tokens[i])
		if err != nil || n < 0 || i+2+n >= len(tokens) {
			break
		}
		paths := make([]string, 0, n)
		for j := 0; j < n; j++ {
			paths = append(paths, tokens[i+1+j])
		}
		rawType := tokens[i+1+n]
		msgText := strings.TrimRight(tokens[i+2+n], "\r\n")
		i += 3 + n

		if strings.HasPrefix(rawType, "CONFLICT") {
			res.Conflicts = append(res.Conflicts, MergeConflict{
				Type:    normalizeConflictType(rawType),
				Paths:   paths,
				Message: msgText,
			})
		} else if rawType != "Auto-merging" {
			fallbackMsgs = append(fallbackMsgs, MergeConflict{
				Type:    rawType,
				Paths:   paths,
				Message: msgText,
			})
		}
	}

	if len(res.Conflicts) == 0 {
		if len(fallbackMsgs) > 0 {
			res.Conflicts = fallbackMsgs
		} else if len(res.ConflictedPaths) > 0 {
			res.Conflicts = []MergeConflict{{
				Type:  "conflict",
				Paths: slices.Clone(res.ConflictedPaths),
			}}
		} else {
			res.Conflicts = []MergeConflict{{
				Type: "structural",
			}}
		}
	}
	return res, nil
}

func normalizeConflictType(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "CONFLICT"))
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") && len(s) >= 2 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "contents" {
		return "content"
	}
	if s == "" {
		return "conflict"
	}
	return s
}

// DiffTreeNameStatus devuelve los archivos cambiados (con renombres detectados)
// entre targetOID y treeOID usando `git diff -z --name-status -M`.
func DiffTreeNameStatus(ctx context.Context, repoDir, targetOID, treeOID string) ([]FileChange, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git diff: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(targetOID) == "" || strings.TrimSpace(treeOID) == "" {
		return nil, errors.New("git diff: los objetos no pueden estar vacíos")
	}
	out, err := runGitSafe(ctx, repoDir,
		"--no-optional-locks",
		"-c", "diff.renames=true",
		"diff", "--no-ext-diff", "--no-textconv", "-z", "--name-status", "-M",
		"--end-of-options", targetOID, treeOID, "--",
	)
	if err != nil {
		return nil, classifyGitError("git diff --name-status", err)
	}
	if out == "" {
		return nil, nil
	}
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var changes []FileChange
	for i := 0; i < len(tokens); {
		status := tokens[i]
		if status == "" {
			i++
			continue
		}
		kind := status[:1]
		if kind == "R" || kind == "C" {
			if i+2 >= len(tokens) {
				return nil, fmt.Errorf("git diff --name-status: registro incompleto para %q", status)
			}
			changes = append(changes, FileChange{
				Status:  kind,
				OldPath: tokens[i+1],
				Path:    tokens[i+2],
			})
			i += 3
		} else {
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("git diff --name-status: registro incompleto para %q", status)
			}
			changes = append(changes, FileChange{
				Status: kind,
				Path:   tokens[i+1],
			})
			i += 2
		}
	}
	return changes, nil
}

type rawDiffEntry struct {
	oldMode string
	newMode string
	oldOID  string
	newOID  string
	status  string
	path    string
}

func diffTreeRaw(ctx context.Context, repoDir, targetOID, treeOID string) ([]rawDiffEntry, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("git diff-tree: el directorio no puede estar vacío")
	}
	if strings.TrimSpace(targetOID) == "" || strings.TrimSpace(treeOID) == "" {
		return nil, errors.New("git diff-tree: los objetos no pueden estar vacíos")
	}
	out, err := runGitSafe(ctx, repoDir,
		"--no-optional-locks",
		"diff-tree", "-r", "-z", "--raw", "--no-renames",
		"--end-of-options", targetOID, treeOID, "--",
	)
	if err != nil {
		return nil, classifyGitError("git diff-tree", err)
	}
	if out == "" {
		return nil, nil
	}
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(tokens)%2 != 0 {
		return nil, fmt.Errorf("git diff-tree: salida inesperada con %d campos", len(tokens))
	}
	entries := make([]rawDiffEntry, 0, len(tokens)/2)
	for i := 0; i < len(tokens); i += 2 {
		meta := strings.TrimPrefix(tokens[i], ":")
		fields := strings.Fields(meta)
		if len(fields) != 5 {
			return nil, fmt.Errorf("git diff-tree: metadatos inesperados %q", tokens[i])
		}
		entries = append(entries, rawDiffEntry{
			oldMode: fields[0],
			newMode: fields[1],
			oldOID:  fields[2],
			newOID:  fields[3],
			status:  fields[4],
			path:    tokens[i+1],
		})
	}
	return entries, nil
}

// FindGitlinks devuelve las rutas cuya entrada en `git diff-tree -r -z --raw`
// entre targetOID y treeOID tiene modo anterior o nuevo `160000` (submódulo).
func FindGitlinks(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	entries, err := diffTreeRaw(ctx, repoDir, targetOID, treeOID)
	if err != nil {
		return nil, err
	}
	var links []string
	for _, e := range entries {
		if e.oldMode == "160000" || e.newMode == "160000" {
			links = append(links, e.path)
		}
	}
	return links, nil
}

// CheckTargetCollisions comprueba en disco, para cada ruta agregada o cambiada
// de tipo entre targetOID y treeOID, si la ruta o alguno de sus directorios
// padres colisiona con una entrada que targetOID no rastrea. Un padre que ya
// existe como directorio real es compatible.
func CheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	entries, err := diffTreeRaw(ctx, repoDir, targetOID, treeOID)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for _, e := range entries {
		if e.status == "A" || e.status == "T" {
			candidates = append(candidates, e.path)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	trackedFiles, trackedDirs, err := listTreeTrackedPaths(ctx, repoDir, targetOID)
	if err != nil {
		return nil, err
	}

	collisionSet := map[string]bool{}
	for _, rel := range candidates {
		// Comprobar todos los directorios padres desde el más externo hacia adentro.
		parts := strings.Split(rel, "/")
		skipLeaf := false
		for depth := 1; depth < len(parts); depth++ {
			parent := strings.Join(parts[:depth], "/")
			info, lerr := os.Lstat(filepath.Join(repoDir, filepath.FromSlash(parent)))
			if errors.Is(lerr, fs.ErrNotExist) {
				skipLeaf = true
				break
			}
			if lerr != nil {
				return nil, fmt.Errorf("comprobar colisión en %s: %w", parent, lerr)
			}
			if info.IsDir() {
				// Un padre que ya existe como directorio real es compatible.
				continue
			}
			if trackedFiles[parent] {
				// Archivo rastreado por el destino que será reemplazado por directorio.
				skipLeaf = true
				break
			}
			collisionSet[parent] = true
			skipLeaf = true
			break
		}
		if skipLeaf {
			continue
		}

		// Comprobar la propia ruta en disco.
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		info, lerr := os.Lstat(full)
		if errors.Is(lerr, fs.ErrNotExist) {
			continue
		}
		if lerr != nil {
			return nil, fmt.Errorf("comprobar colisión en %s: %w", rel, lerr)
		}
		if !info.IsDir() {
			if !trackedFiles[rel] {
				collisionSet[rel] = true
			}
			continue
		}
		// La ruta en disco es un directorio mientras el árbol final espera un archivo/enlace.
		if !trackedDirs[rel] {
			collisionSet[rel] = true
			continue
		}
		if err := collectUntrackedUnderDir(repoDir, rel, trackedFiles, trackedDirs, collisionSet); err != nil {
			return nil, err
		}
	}

	if len(collisionSet) == 0 {
		return nil, nil
	}
	collisions := make([]string, 0, len(collisionSet))
	for p := range collisionSet {
		collisions = append(collisions, p)
	}
	slices.Sort(collisions)
	return collisions, nil
}

func listTreeTrackedPaths(ctx context.Context, repoDir, treeish string) (files map[string]bool, dirs map[string]bool, err error) {
	out, err := runGitSafe(ctx, repoDir, "--no-optional-locks", "ls-tree", "-r", "-z", "--name-only", "--end-of-options", treeish)
	if err != nil {
		return nil, nil, classifyGitError("git ls-tree", err)
	}
	files = map[string]bool{}
	dirs = map[string]bool{}
	if out == "" {
		return files, dirs, nil
	}
	for _, p := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		if p == "" {
			continue
		}
		files[p] = true
		for dir := path.Dir(p); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
			if dirs[dir] {
				break
			}
			dirs[dir] = true
		}
	}
	return files, dirs, nil
}

func collectUntrackedUnderDir(repoDir, relDir string, trackedFiles, trackedDirs, out map[string]bool) error {
	entries, err := os.ReadDir(filepath.Join(repoDir, filepath.FromSlash(relDir)))
	if err != nil {
		return fmt.Errorf("leer directorio %s: %w", relDir, err)
	}
	for _, entry := range entries {
		childRel := relDir + "/" + entry.Name()
		if entry.Type()&fs.ModeDir != 0 {
			if !trackedDirs[childRel] {
				out[childRel] = true
				continue
			}
			if err := collectUntrackedUnderDir(repoDir, childRel, trackedFiles, trackedDirs, out); err != nil {
				return err
			}
			continue
		}
		if !trackedFiles[childRel] {
			out[childRel] = true
		}
	}
	return nil
}
