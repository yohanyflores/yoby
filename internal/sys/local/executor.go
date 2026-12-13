package local

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/git"
	"github.com/yohanyflores/yoby/internal/sys/sshagent"
)

const (
	defaultDirPerm  fs.FileMode = 0o755
	defaultFilePerm fs.FileMode = 0o644
)

// ErrMissingGitIdentity re-exporta el error de identidad git faltante para la capa de comandos.
var ErrMissingGitIdentity = git.ErrMissingIdentity

// ErrPassphraseRequired re-exporta el error de llave con passphrase sin terminal.
var ErrPassphraseRequired = sshagent.ErrPassphraseRequired

// CheckGitIdentity verifica antes de modificar el disco si git tiene configurados
// user.name y user.email.
func CheckGitIdentity(ctx context.Context) error {
	return git.CheckIdentity(ctx)
}

// CheckGitIdentityIn verifica si git tiene configurados user.name y user.email
// considerando la configuración del repositorio en dir.
func CheckGitIdentityIn(ctx context.Context, dir string) error {
	return git.CheckIdentityIn(ctx, dir)
}

// CurrentBranch devuelve la rama actual del repositorio git en dir.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	return git.CurrentBranch(ctx, dir)
}

// CheckBranchName valida que branch sea un nombre de rama git válido antes de tocar el disco.
func CheckBranchName(ctx context.Context, branch string) error {
	return git.CheckBranchName(ctx, branch)
}

// AgentIsAlive informa si ya responde un ssh-agent en socketPath.
func AgentIsAlive(ctx context.Context, socketPath string) bool {
	return sshagent.IsAlive(ctx, socketPath)
}

// HasTerminal informa si la entrada estándar es una terminal real (isatty mediante TCGETS).
// No usa os.ModeCharDevice solo porque /dev/null también es un dispositivo de caracteres.
func HasTerminal() bool {
	return isTerminalFile(os.Stdin)
}

// HasInteractiveTerminal informa si tanto la entrada estándar como la salida estándar
// son una terminal real (isatty mediante ioctl TCGETS), requisito de attach y open --here.
func HasInteractiveTerminal() bool {
	return HasInteractiveTerminalFiles(os.Stdin, os.Stdout)
}

// HasInteractiveTerminalFiles informa si ambos descriptores son terminales reales.
func HasInteractiveTerminalFiles(in, out *os.File) bool {
	return isTerminalFile(in) && isTerminalFile(out)
}

func isTerminalFile(f *os.File) bool {
	if f == nil {
		return false
	}
	var termios syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&termios)))
	return errno == 0
}

// RedactCredentials re-exporta la función que quita `usuario:clave@` y los valores de la
// consulta (`?access_token=…`) de las URLs en un texto,
// para que la capa de comandos no muestre credenciales.
func RedactCredentials(s string) string {
	return git.RedactCredentials(s)
}

// CleanupCatalogDir revierte lo creado en dir durante un yoby init fallido.
// Si existedEmpty es false elimina dir por completo; si existedEmpty es true
// borra solo su contenido y conserva el directorio vacío que ya existía antes.
func CleanupCatalogDir(dir string, existedEmpty bool) error {
	if !existedEmpty {
		return os.RemoveAll(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// StepError indica qué paso de un plan falló durante su ejecución local.
type StepError struct {
	Index int
	Step  plan.Step
	Err   error
}

func (e *StepError) Error() string {
	desc := "<desconocido>"
	if e.Step != nil {
		desc = e.Step.Describe()
	}
	return fmt.Sprintf("paso %d (%s): %v", e.Index+1, desc, e.Err)
}

func (e *StepError) Unwrap() error {
	return e.Err
}

// RollbackFailure describe una ruta o acción que no pudo limpiarse al deshacer un plan fallido.
type RollbackFailure struct {
	Path string
	Err  error
}

// RollbackError envuelve la causa original de un fallo junto con las rutas que
// quedaron a medias porque no se pudieron limpiar al deshacer.
type RollbackError struct {
	Cause    error
	Failures []RollbackFailure
}

func (e *RollbackError) Error() string {
	parts := make([]string, 0, len(e.Failures))
	for _, f := range e.Failures {
		if f.Path != "" {
			parts = append(parts, fmt.Sprintf("%s (%v)", f.Path, f.Err))
		} else {
			parts = append(parts, f.Err.Error())
		}
	}
	return fmt.Sprintf("%v; además falló la limpieza de: %s", e.Cause, strings.Join(parts, "; "))
}

func (e *RollbackError) Unwrap() error {
	return e.Cause
}

// CleanupError indica que todos los pasos principales del plan tuvieron éxito
// (incluido el commit), pero uno o más pasos Always de limpieza fallaron al final.
type CleanupError struct {
	Failures []RollbackFailure
}

func (e *CleanupError) Error() string {
	parts := make([]string, 0, len(e.Failures))
	for _, f := range e.Failures {
		if f.Path != "" {
			parts = append(parts, fmt.Sprintf("%s (%v)", f.Path, f.Err))
		} else {
			parts = append(parts, f.Err.Error())
		}
	}
	return fmt.Sprintf("la limpieza posterior falló en: %s", strings.Join(parts, "; "))
}

type undoAction struct {
	path string
	fn   func() error
}

type runState struct {
	hasTTY        bool
	startedAgents map[string]int
	undo          []undoAction
	// release libera, al terminar Apply, lo que las acciones de deshacer
	// mantienen abierto (los descriptores de los pasos anclados).
	release []func()
	// anchored es el estado compartido de los pasos anclados: un descriptor
	// por carpeta y la identidad que cada archivo debe tener al deshacer.
	anchored anchoredState
}

// Executor aplica los pasos de un plan directamente en la máquina local.
type Executor struct {
	hasTerminal func() bool
}

// NewExecutor construye un ejecutor local de planes.
func NewExecutor() *Executor {
	return &Executor{
		hasTerminal: HasTerminal,
	}
}

// Apply ejecuta cada paso del plan en orden. Si un paso falla:
//  1. Corre todos los AlwaysSteps (por ejemplo, detener agentes y borrar configs temporales).
//  2. Ejecuta en orden inverso las acciones de deshacer que registraron los
//     pasos de esta ejecución: quitar lo que crearon y reponer lo que
//     reemplazaron (por ejemplo, WriteFileStep repone el archivo que existía).
//  3. Devuelve *StepError, o *RollbackError (con el *StepError como causa) si
//     falla algún AlwaysStep o alguna acción de deshacer.
//
// Si todos los pasos tienen éxito, corre los AlwaysSteps al final y devuelve
// *CleanupError si alguno falla.
func (e *Executor) Apply(ctx context.Context, p plan.Plan) error {
	hasTTYFn := e.hasTerminal
	if hasTTYFn == nil {
		hasTTYFn = HasTerminal
	}
	state := &runState{
		hasTTY:        hasTTYFn(),
		startedAgents: map[string]int{},
	}
	defer func() {
		for _, fn := range state.release {
			fn()
		}
	}()

	for i, step := range p.Steps {
		err := ctx.Err()
		if err == nil {
			err = e.applyStep(ctx, step, state, true)
		}
		if err != nil {
			stepErr := &StepError{
				Index: i,
				Step:  step,
				Err:   err,
			}

			var failures []RollbackFailure

			// Ante un fallo, los pasos Always corren ANTES de deshacer para liberar
			// sockets/archivos dentro de carpetas recién creadas (evita ENOTEMPTY).
			for _, always := range p.AlwaysSteps {
				if alwaysErr := e.applyStep(context.Background(), always, state, false); alwaysErr != nil {
					failures = append(failures, RollbackFailure{
						Path: stepPath(always),
						Err:  alwaysErr,
					})
				}
			}

			for j := len(state.undo) - 1; j >= 0; j-- {
				act := state.undo[j]
				if undoErr := act.fn(); undoErr != nil {
					failures = append(failures, RollbackFailure{
						Path: act.path,
						Err:  undoErr,
					})
				}
			}

			if len(failures) > 0 {
				return &RollbackError{
					Cause:    stepErr,
					Failures: failures,
				}
			}
			return stepErr
		}
	}

	var cleanupFailures []RollbackFailure
	for _, always := range p.AlwaysSteps {
		if err := e.applyStep(context.Background(), always, state, false); err != nil {
			cleanupFailures = append(cleanupFailures, RollbackFailure{
				Path: stepPath(always),
				Err:  err,
			})
		}
	}
	if len(cleanupFailures) > 0 {
		return &CleanupError{Failures: cleanupFailures}
	}
	return nil
}

func (e *Executor) applyStep(ctx context.Context, step plan.Step, state *runState, recordUndo bool) error {
	switch s := step.(type) {
	case plan.MkdirStep:
		perm := s.Perm
		if perm == 0 {
			perm = defaultDirPerm
		}
		missing, err := missingDirs(s.Path)
		if err != nil {
			return err
		}
		for i, dir := range missing {
			dirPerm := defaultDirPerm
			if i == len(missing)-1 {
				dirPerm = perm
			}
			if err := os.Mkdir(dir, dirPerm); err != nil {
				if !errors.Is(err, os.ErrExist) {
					return err
				}
				continue
			}
			if i == len(missing)-1 {
				if err := os.Chmod(dir, perm); err != nil {
					return err
				}
			}
			if recordUndo {
				d := dir
				state.undo = append(state.undo, undoAction{
					path: d,
					fn: func() error {
						err := os.Remove(d)
						if errors.Is(err, os.ErrNotExist) {
							return nil
						}
						return err
					},
				})
			}
		}
		return nil

	case plan.WriteFileStep:
		perm := s.Perm
		if perm == 0 {
			perm = defaultFilePerm
		}
		var prevData []byte
		var prevPerm fs.FileMode
		existed := false
		if info, err := os.Stat(s.Path); err == nil {
			existed = true
			prevPerm = info.Mode().Perm()
			prevData, _ = os.ReadFile(s.Path)
			if s.Atomic {
				perm = prevPerm
			}
		}
		if s.Atomic {
			if err := writeFileAtomic(s.Path, []byte(s.Content), perm); err != nil {
				return err
			}
		} else {
			if err := os.WriteFile(s.Path, []byte(s.Content), perm); err != nil {
				return err
			}
		}
		if recordUndo {
			p := s.Path
			atomicWrite := s.Atomic
			if !existed {
				state.undo = append(state.undo, undoAction{
					path: p,
					fn: func() error {
						err := os.Remove(p)
						if errors.Is(err, os.ErrNotExist) {
							return nil
						}
						return err
					},
				})
			} else {
				dataCopy := slices.Clone(prevData)
				modeCopy := prevPerm
				state.undo = append(state.undo, undoAction{
					path: p,
					fn: func() error {
						if atomicWrite {
							return writeFileAtomic(p, dataCopy, modeCopy)
						}
						return os.WriteFile(p, dataCopy, modeCopy)
					},
				})
			}
		}
		return nil

	case plan.SymlinkStep:
		if s.Replace {
			return replaceSymlink(s, recordUndo, state)
		}
		_, statErr := os.Lstat(s.Link)
		existed := statErr == nil
		if err := os.Symlink(s.Target, s.Link); err != nil {
			return err
		}
		if recordUndo && !existed {
			link := s.Link
			state.undo = append(state.undo, undoAction{
				path: link,
				fn: func() error {
					err := os.Remove(link)
					if errors.Is(err, os.ErrNotExist) {
						return nil
					}
					return err
				},
			})
		}
		return nil

	case plan.RemoveStep:
		if s.Recursive {
			return os.RemoveAll(s.Path)
		}
		// Un archivo regular borrado se restaura si el plan se revierte: por
		// ejemplo, si después falla el commit que registra el borrado.
		var prevData []byte
		var prevPerm fs.FileMode
		regular := false
		if info, err := os.Lstat(s.Path); err == nil && info.Mode().IsRegular() && recordUndo {
			if prevData, err = os.ReadFile(s.Path); err != nil {
				return err
			}
			regular = true
			prevPerm = info.Mode().Perm()
		}
		err := os.Remove(s.Path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if regular {
			p := s.Path
			state.undo = append(state.undo, undoAction{
				path: p,
				fn:   func() error { return writeFileAtomic(p, prevData, prevPerm) },
			})
		}
		return nil

	case plan.AgentStartStep:
		pid, err := sshagent.Start(ctx, s.SocketPath, s.LifetimeSeconds)
		if err != nil {
			return err
		}
		state.startedAgents[s.SocketPath] = pid
		if recordUndo {
			sock := s.SocketPath
			state.undo = append(state.undo, undoAction{
				path: sock,
				fn: func() error {
					return stopTrackedAgent(state, sock, "")
				},
			})
		}
		return nil

	case plan.AgentAddKeyStep:
		return sshagent.AddKey(ctx, s.SocketPath, s.KeyPath, state.hasTTY)

	case plan.AgentStopStep:
		return stopTrackedAgent(state, s.SocketPath, s.LinkPath)

	case plan.GitInitStep:
		return git.Init(ctx, s.Dir)

	case plan.GitCloneStep:
		_, statErr := os.Stat(s.Dir)
		existed := statErr == nil
		if recordUndo && !existed {
			dir := s.Dir
			state.undo = append(state.undo, undoAction{
				path: dir,
				fn: func() error {
					return os.RemoveAll(dir)
				},
			})
		}
		return git.CloneWithEnv(ctx, s.URL, s.Dir, s.Env, state.hasTTY)

	case plan.GitSwitchBranchStep:
		return git.SwitchBranch(ctx, s.Dir, s.Branch)

	case plan.GitCommitStep:
		// El commit es corto y el último paso: correrlo sin cancelación evita SIGKILL
		// en medio de git commit (que podría dejar .git/index.lock) e impide que se
		// corte el git reset si falla un hook.
		return git.CommitFiles(context.WithoutCancel(ctx), s.Dir, s.Files, s.Message)

	case plan.GitWorktreeAddStep:
		if s.RecordBase && !s.CreateBranch {
			return errors.New("git worktree add: record_base solo es válido al crear la rama")
		}
		expectedOID := s.StartCommit
		branchExistedBefore := false
		if recordUndo {
			oid, exists, err := git.LookupRef(ctx, s.RepoDir, "refs/heads/"+s.Branch)
			if err != nil {
				return err
			}
			branchExistedBefore = exists
			if !s.CreateBranch && exists {
				expectedOID = oid
			}
		}
		_, lstatErr := os.Lstat(s.WorktreeDir)
		worktreeExistedBefore := lstatErr == nil
		if err := git.WorktreeAdd(ctx, git.WorktreeAddOptions{
			RepoDir:      s.RepoDir,
			WorktreeDir:  s.WorktreeDir,
			Branch:       s.Branch,
			CreateBranch: s.CreateBranch,
			StartCommit:  s.StartCommit,
		}); err != nil {
			if recordUndo {
				stepCopy := s
				wtBefore := worktreeExistedBefore
				brBefore := branchExistedBefore
				undoCtx := context.WithoutCancel(ctx)
				state.undo = append(state.undo, undoAction{
					path: stepCopy.WorktreeDir,
					fn: func() error {
						return reportPartialGitWorktreeAdd(undoCtx, stepCopy, wtBefore, brBefore)
					},
				})
			}
			return err
		}
		if recordUndo {
			stepCopy := s
			oidCopy := expectedOID
			deleteBranch := s.CreateBranch && !branchExistedBefore
			unsetBase := deleteBranch && s.RecordBase
			wtID, pinErr := pinWorktreeIdentity(state, s.WorktreeDir)
			undoCtx := context.WithoutCancel(ctx)
			state.undo = append(state.undo, undoAction{
				path: stepCopy.WorktreeDir,
				fn: func() error {
					if pinErr != nil {
						return fmt.Errorf("no se pudo fijar la identidad de %s al crearlo (%v); se conserva el worktree y la rama %s", stepCopy.WorktreeDir, pinErr, stepCopy.Branch)
					}
					return undoGitWorktreeAdd(undoCtx, stepCopy, oidCopy, deleteBranch, unsetBase, wtID)
				},
			})
		}
		if s.CreateBranch && s.RecordBase {
			if err := git.WriteLaneBase(ctx, s.RepoDir, s.Branch, s.StartCommit); err != nil {
				return err
			}
		}
		return nil

	case plan.GitWorktreeRemoveStep:
		return git.WorktreeRemove(ctx, s.RepoDir, s.WorktreeDir)

	case plan.GitLaneIntegrateStep:
		return runGitLaneIntegrateStep(ctx, s)

	case plan.CheckpointStep:
		if recordUndo {
			state.undo = nil
		}
		return nil

	case plan.AttachStep:
		return runAttachStep(s)

	case plan.TerminalLaunchStep:
		return runTerminalLaunchStep(s)

	case plan.ComposeUpStep:
		return runComposeUpStep(ctx, s)

	case plan.ExecStep:
		return runExecStep(ctx, s)

	case plan.MiseLockStep:
		return runMiseLockStep(ctx, s)

	case plan.ImagePullStep:
		return runImagePullStep(ctx, s)

	case plan.ContainerRemoveStep:
		return runContainerRemoveStep(ctx, s)

	case plan.ImageRemoveStep:
		return runImageRemoveStep(ctx, s)

	case plan.AgentInstallStep:
		return runAgentInstallStep(ctx, s)

	case plan.AgentVersionStep:
		if err := runAgentVersionStep(ctx, s); err != nil {
			return err
		}
		if recordUndo {
			out := s.Output
			state.undo = append(state.undo, undoAction{
				path: out,
				fn: func() error {
					err := os.Remove(out)
					if errors.Is(err, os.ErrNotExist) {
						return nil
					}
					return err
				},
			})
		}
		return nil

	case plan.WriteBytesStep:
		perm := s.Perm
		if perm == 0 {
			perm = defaultFilePerm
		}
		var prevData []byte
		var prevPerm fs.FileMode
		existed := false
		if info, err := os.Lstat(s.Path); err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s existe y no es un archivo regular", s.Path)
			}
			existed = true
			prevPerm = info.Mode().Perm()
			if prevData, err = os.ReadFile(s.Path); err != nil {
				return err
			}
		}
		if err := writeFileAtomic(s.Path, s.Data, perm); err != nil {
			return err
		}
		if recordUndo {
			p := s.Path
			if !existed {
				state.undo = append(state.undo, undoAction{
					path: p,
					fn: func() error {
						err := os.Remove(p)
						if errors.Is(err, os.ErrNotExist) {
							return nil
						}
						return err
					},
				})
			} else {
				dataCopy := slices.Clone(prevData)
				modeCopy := prevPerm
				state.undo = append(state.undo, undoAction{
					path: p,
					fn:   func() error { return writeFileAtomic(p, dataCopy, modeCopy) },
				})
			}
		}
		return nil

	case plan.AnchoredMkdirStep, plan.AnchoredWriteStep, plan.AnchoredRemoveStep, plan.AnchoredRmdirStep:
		return e.applyAnchored(step, state, recordUndo)

	default:
		return fmt.Errorf("paso no soportado por el ejecutor local: %T", step)
	}
}

// reportPartialGitWorktreeAdd comprueba, sin borrar nada, si tras un
// `git worktree add` fallido apareció una entrada en s.WorktreeDir o una rama
// nueva en refs/heads/<branch>. Como no es posible demostrar que la autoría sea
// de esta ejecución (otro proceso pudo ganar la carrera o escribir un archivo
// ajeno), conserva todo intacto e informa exactamente lo que quedó pendiente.
func reportPartialGitWorktreeAdd(ctx context.Context, s plan.GitWorktreeAddStep, worktreeExistedBefore, branchExistedBefore bool) error {
	var leftovers []string
	if !worktreeExistedBefore {
		if _, err := os.Lstat(s.WorktreeDir); err == nil {
			leftovers = append(leftovers, fmt.Sprintf("ruta %s conservada sin borrar por autoría no demostrable", s.WorktreeDir))
		}
	}
	if s.CreateBranch && !branchExistedBefore {
		if oid, exists, err := git.LookupRef(ctx, s.RepoDir, "refs/heads/"+s.Branch); err == nil && exists {
			leftovers = append(leftovers, fmt.Sprintf("rama %s (%s) conservada sin borrar por autoría no demostrable; si pertenece a este intento, retírala con `git -C %q branch -D %s`", s.Branch, oid, s.RepoDir, s.Branch))
		}
	}
	if len(leftovers) == 0 {
		return nil
	}
	return errors.New(strings.Join(leftovers, "; "))
}

type inodeIdentity struct {
	dev uint64
	ino uint64
}

type worktreeIdentity struct {
	dir      inodeIdentity
	gitFile  inodeIdentity
	adminDir string
	admin    inodeIdentity
}

func resolveWorktreeAdminDir(worktreeDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(worktreeDir, ".git"))
	if err != nil {
		return "", err
	}
	line := strings.TrimRight(string(raw), "\r\n")
	if strings.ContainsAny(line, "\r\n") {
		return "", fmt.Errorf("formato .git inválido en %s", worktreeDir)
	}
	target, ok := strings.CutPrefix(line, "gitdir: ")
	if !ok || target == "" {
		return "", fmt.Errorf("puntero gitdir inválido en %s", worktreeDir)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(worktreeDir, target)
	}
	return filepath.Clean(target), nil
}

func randomUndoToken() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d", os.Getpid())
}

// pinWorktreeIdentity mantiene abiertos descriptores O_PATH sobre el checkout,
// su puntero `.git` y su directorio administrativo bajo `.git/worktrees/` hasta
// terminar Apply para impedir que el kernel reutilice sus inodos si otro
// proceso borra y recrea el worktree en la misma ruta.
func pinWorktreeIdentity(state *runState, worktreeDir string) (worktreeIdentity, error) {
	dirFD, err := syscall.Open(worktreeDir, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return worktreeIdentity{}, err
	}
	var dirSt syscall.Stat_t
	if err := syscall.Fstat(dirFD, &dirSt); err != nil {
		_ = syscall.Close(dirFD)
		return worktreeIdentity{}, err
	}
	gitFD, err := syscall.Open(filepath.Join(worktreeDir, ".git"), oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = syscall.Close(dirFD)
		return worktreeIdentity{}, err
	}
	var gitSt syscall.Stat_t
	if err := syscall.Fstat(gitFD, &gitSt); err != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return worktreeIdentity{}, err
	}
	adminDir, err := resolveWorktreeAdminDir(worktreeDir)
	if err != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return worktreeIdentity{}, err
	}
	adminFD, err := syscall.Open(adminDir, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return worktreeIdentity{}, err
	}
	var adminSt syscall.Stat_t
	if err := syscall.Fstat(adminFD, &adminSt); err != nil {
		_ = syscall.Close(adminFD)
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
		return worktreeIdentity{}, err
	}
	state.release = append(state.release, func() {
		_ = syscall.Close(adminFD)
		_ = syscall.Close(gitFD)
		_ = syscall.Close(dirFD)
	})
	return worktreeIdentity{
		dir:      inodeIdentity{dev: uint64(dirSt.Dev), ino: uint64(dirSt.Ino)},
		gitFile:  inodeIdentity{dev: uint64(gitSt.Dev), ino: uint64(gitSt.Ino)},
		adminDir: adminDir,
		admin:    inodeIdentity{dev: uint64(adminSt.Dev), ino: uint64(adminSt.Ino)},
	}, nil
}

func matchesInode(p string, want inodeIdentity) bool {
	info, err := os.Lstat(p)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return uint64(st.Dev) == want.dev && uint64(st.Ino) == want.ino
}

type fileSnapshot struct {
	dev        uint64
	ino        uint64
	size       int64
	mode       fs.FileMode
	mtimeSec   int64
	mtimeNsec  int64
	sha256Hex  string
	linkTarget string
}

func snapshotWorktreeFile(p string) (fileSnapshot, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return fileSnapshot{}, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileSnapshot{}, fmt.Errorf("stat sin identidad de sistema para %s", p)
	}
	snap := fileSnapshot{
		dev:       uint64(st.Dev),
		ino:       uint64(st.Ino),
		size:      info.Size(),
		mode:      info.Mode(),
		mtimeSec:  int64(st.Mtim.Sec),
		mtimeNsec: int64(st.Mtim.Nsec),
	}
	switch {
	case info.Mode().IsRegular():
		fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			return fileSnapshot{}, err
		}
		f := os.NewFile(uintptr(fd), p)
		defer f.Close()
		var fst syscall.Stat_t
		if err := syscall.Fstat(fd, &fst); err != nil {
			return fileSnapshot{}, err
		}
		if uint64(fst.Dev) != snap.dev || uint64(fst.Ino) != snap.ino {
			return fileSnapshot{}, fmt.Errorf("%s cambió mientras se leía", p)
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return fileSnapshot{}, err
		}
		snap.sha256Hex = hex.EncodeToString(h.Sum(nil))
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(p)
		if err != nil {
			return fileSnapshot{}, err
		}
		snap.linkTarget = target
	default:
		return fileSnapshot{}, fmt.Errorf("tipo de archivo inesperado en %s (%v)", p, info.Mode())
	}
	return snap, nil
}

// undoGitWorktreeAdd revierte únicamente un worktree creado en esta ejecución.
// Primero lo aísla mediante un rename atómico a un hermano temporal en la misma
// profundidad, reclama temporalmente el bloqueo administrativo (O_EXCL) para
// impedir que otro proceso pode el registro o tome la rama, verifica sus inodos
// fijados, limpieza, rama y OID, y retira únicamente los archivos rastreados
// verificados mediante staging + rmdir atómico del kernel (nunca os.RemoveAll
// sobre el checkout). Si cualquier archivo cambia o aparece una entrada nueva
// (ENOTEMPTY en rmdir), restaura íntegro el checkout y conserva la rama. La
// rama se elimina mientras el registro administrativo sigue activo y solo si
// ningún otro worktree la referencia.
func undoGitWorktreeAdd(ctx context.Context, s plan.GitWorktreeAddStep, expectedOID string, deleteBranch, unsetBase bool, wantID worktreeIdentity) error {
	if !matchesInode(s.WorktreeDir, wantID.dir) ||
		!matchesInode(filepath.Join(s.WorktreeDir, ".git"), wantID.gitFile) ||
		!matchesInode(wantID.adminDir, wantID.admin) {
		return fmt.Errorf("%s fue reemplazado por otra instancia; se conserva el worktree y la rama %s", s.WorktreeDir, s.Branch)
	}
	entries, err := git.ListWorktrees(ctx, s.RepoDir)
	if err != nil {
		return fmt.Errorf("no se pudo consultar los worktrees de %s al revertir: %w", s.RepoDir, err)
	}
	wantPath := canonicalPath(s.WorktreeDir)
	wantBranch := "refs/heads/" + s.Branch
	matched := false
	for _, entry := range entries {
		if canonicalPath(entry.Path) == wantPath {
			if entry.Locked || entry.Detached || entry.Branch != wantBranch || (expectedOID != "" && entry.HEAD != expectedOID) {
				return fmt.Errorf("%s cambió de estado, rama o commit; se conserva el worktree y la rama %s", s.WorktreeDir, s.Branch)
			}
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("%s ya no figura registrado como worktree de %s", s.WorktreeDir, s.RepoDir)
	}

	// Cuarentena atómica en el mismo directorio padre (misma profundidad para que
	// el puntero `gitdir:` relativo siga resolviendo al mismo adminDir).
	parentDir := filepath.Dir(s.WorktreeDir)
	qWT := filepath.Join(parentDir, ".yoby-undo-"+randomUndoToken())
	if err := os.Rename(s.WorktreeDir, qWT); err != nil {
		return fmt.Errorf("no se pudo aislar %s para revertirlo: %w", s.WorktreeDir, err)
	}
	restoreWT := func() string {
		if err := os.Rename(qWT, s.WorktreeDir); err != nil {
			return fmt.Sprintf(" (conservado en cuarentena en %s: %v)", qWT, err)
		}
		return ""
	}

	if !matchesInode(qWT, wantID.dir) ||
		!matchesInode(filepath.Join(qWT, ".git"), wantID.gitFile) ||
		!matchesInode(wantID.adminDir, wantID.admin) {
		extra := restoreWT()
		return fmt.Errorf("%s fue reemplazado antes de aislarlo; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}
	headRefRaw, err := os.ReadFile(filepath.Join(wantID.adminDir, "HEAD"))
	if err != nil || strings.TrimSpace(string(headRefRaw)) != "ref: "+wantBranch {
		extra := restoreWT()
		return fmt.Errorf("%s cambió de rama antes de revertirlo; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}

	// Reclamar atómicamente `locked` (O_EXCL): detecta un bloqueo preexistente del
	// usuario e impide `git worktree prune` mientras el registro retiene la rama.
	lockPath := filepath.Join(wantID.adminDir, "locked")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		extra := restoreWT()
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s fue bloqueado antes de revertirlo; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
		}
		return fmt.Errorf("no se pudo proteger el registro de %s antes de revertir: %w%s", s.WorktreeDir, err, extra)
	}
	_, _ = lockFile.WriteString("yoby rollback\n")
	_ = lockFile.Close()
	unlockAdmin := func() {
		_ = os.Remove(lockPath)
	}

	// Enumerar entradas rastreadas exactas y capturar instantáneas antes de status.
	tracked, err := git.ListTrackedFiles(ctx, qWT)
	if err != nil {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("no se pudieron listar los archivos rastreados de %s: %w%s", s.WorktreeDir, err, extra)
	}
	filePaths := []string{".git"}
	dirSet := make(map[string]struct{})
	for _, te := range tracked {
		if te.Stage != "0" {
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("%s tiene entradas en conflicto (%s); se conserva el worktree y la rama %s%s", s.WorktreeDir, te.Path, s.Branch, extra)
		}
		cleanRel := filepath.Clean(filepath.FromSlash(te.Path))
		if filepath.IsAbs(cleanRel) || cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("ruta rastreada inválida %q en %s; se conserva el worktree y la rama %s%s", te.Path, s.WorktreeDir, s.Branch, extra)
		}
		switch te.Mode {
		case "100644", "100755", "120000":
			filePaths = append(filePaths, te.Path)
			for d := filepath.Dir(cleanRel); d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
				dirSet[filepath.ToSlash(d)] = struct{}{}
			}
		case "160000":
			dirSet[filepath.ToSlash(cleanRel)] = struct{}{}
			for d := filepath.Dir(cleanRel); d != "." && d != string(filepath.Separator); d = filepath.Dir(d) {
				dirSet[filepath.ToSlash(d)] = struct{}{}
			}
		default:
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("modo rastreado no soportado %q en %s; se conserva el worktree y la rama %s%s", te.Mode, s.WorktreeDir, s.Branch, extra)
		}
	}
	dirs := make([]string, 0, len(dirSet))
	for d := range dirSet {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		di := strings.Count(dirs[i], "/")
		dj := strings.Count(dirs[j], "/")
		if di != dj {
			return di > dj
		}
		return dirs[i] > dirs[j]
	})

	beforeSnaps := make([]fileSnapshot, len(filePaths))
	for i, rel := range filePaths {
		snap, snapErr := snapshotWorktreeFile(filepath.Join(qWT, filepath.FromSlash(rel)))
		if snapErr != nil {
			unlockAdmin()
			extra := restoreWT()
			return fmt.Errorf("no se pudo inspeccionar %s en %s antes de revertir: %w%s", rel, s.WorktreeDir, snapErr, extra)
		}
		beforeSnaps[i] = snap
	}

	st, err := git.InspectWorktreeStatus(ctx, qWT)
	if err != nil {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("no se pudo comprobar el estado de %s antes de revertir: %w%s", s.WorktreeDir, err, extra)
	}
	if !st.Clean() {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s ya tiene cambios locales; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}
	if headOID, err := git.ResolveCommit(ctx, qWT, "HEAD"); err != nil || (expectedOID != "" && headOID != expectedOID) {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s cambió de commit antes de revertirlo; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}
	if !matchesInode(qWT, wantID.dir) ||
		!matchesInode(filepath.Join(qWT, ".git"), wantID.gitFile) ||
		!matchesInode(wantID.adminDir, wantID.admin) {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s cambió de identidad antes de retirarlo; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}
	if headRefRaw, err := os.ReadFile(filepath.Join(wantID.adminDir, "HEAD")); err != nil || strings.TrimSpace(string(headRefRaw)) != "ref: "+wantBranch {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("%s cambió de rama antes de retirarlo; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}

	// Mover únicamente `.git` y los archivos rastreados verificados a un staging
	// privado (0700) y eliminar directorios únicamente con `rmdir` atómico del
	// kernel: cualquier archivo nuevo concurrente hace fallar `rmdir` (ENOTEMPTY)
	// sin borrarlo y restaura todo intacto.
	qStage := filepath.Join(parentDir, ".yoby-undo-stage-"+randomUndoToken())
	if err := os.Mkdir(qStage, 0o700); err != nil {
		unlockAdmin()
		extra := restoreWT()
		return fmt.Errorf("no se pudo preparar el staging de reversión para %s: %w%s", s.WorktreeDir, err, extra)
	}
	type stagedFile struct {
		src  string
		dst  string
		snap fileSnapshot
	}
	staged := make([]stagedFile, 0, len(filePaths))
	var removedDirs []string
	rollbackStage := func() string {
		for i := len(removedDirs) - 1; i >= 0; i-- {
			_ = os.Mkdir(removedDirs[i], 0o755)
		}
		for i := len(staged) - 1; i >= 0; i-- {
			sf := staged[i]
			if _, lerr := os.Lstat(sf.src); errors.Is(lerr, os.ErrNotExist) {
				_ = os.Rename(sf.dst, sf.src)
			} else {
				_ = os.Remove(sf.dst)
			}
		}
		_ = syscall.Rmdir(qStage)
		unlockAdmin()
		return restoreWT()
	}

	for i, rel := range filePaths {
		src := filepath.Join(qWT, filepath.FromSlash(rel))
		dst := filepath.Join(qStage, fmt.Sprintf("%d", i))
		if err := os.Rename(src, dst); err != nil {
			extra := rollbackStage()
			return fmt.Errorf("no se pudo aislar %s en %s: %w%s", rel, s.WorktreeDir, err, extra)
		}
		staged = append(staged, stagedFile{src: src, dst: dst, snap: beforeSnaps[i]})
		afterSnap, snapErr := snapshotWorktreeFile(dst)
		if snapErr != nil || afterSnap != beforeSnaps[i] {
			extra := rollbackStage()
			return fmt.Errorf("%s cambió durante la reversión en %s; se conserva el worktree y la rama %s%s", rel, s.WorktreeDir, s.Branch, extra)
		}
	}

	// Usar syscall.Rmdir (nunca os.Remove) para garantizar que solo se retiran
	// directorios vacíos: si un directorio o gitlink fue reemplazado por un
	// archivo o enlace simbólico, rmdir devuelve ENOTDIR sin borrarlo.
	for _, relDir := range dirs {
		d := filepath.Join(qWT, filepath.FromSlash(relDir))
		if err := syscall.Rmdir(d); err != nil {
			extra := rollbackStage()
			return fmt.Errorf("%s recibió cambios concurrentes en %s; se conserva el worktree y la rama %s%s", s.WorktreeDir, relDir, s.Branch, extra)
		}
		removedDirs = append(removedDirs, d)
	}

	if err := syscall.Rmdir(qWT); err != nil {
		extra := rollbackStage()
		return fmt.Errorf("%s recibió archivos nuevos durante la reversión; se conserva el worktree y la rama %s%s", s.WorktreeDir, s.Branch, extra)
	}

	// Última comprobación del staging antes de desecharlo (por si un proceso con
	// descriptor abierto escribió sobre un archivo rastreado durante los rmdir).
	stageDirty := false
	for _, sf := range staged {
		afterSnap, snapErr := snapshotWorktreeFile(sf.dst)
		if snapErr != nil || afterSnap != sf.snap {
			stageDirty = true
			break
		}
	}
	if stageDirty {
		unlockAdmin()
		return fmt.Errorf("un archivo rastreado de %s cambió mientras se retiraba; copia conservada en %s y rama %s intacta", s.WorktreeDir, qStage, s.Branch)
	}
	if err := os.RemoveAll(qStage); err != nil {
		unlockAdmin()
		return fmt.Errorf("no se pudo limpiar el staging temporal %s: %w", qStage, err)
	}

	// Borrar la rama ANTES de retirar wantID.adminDir: mientras el registro
	// administrativo siga presente y bloqueado en `.git/worktrees/`, Git impide
	// que `git worktree add` o `git checkout` tomen la rama y que `worktree prune`
	// pode el registro. Tras el borrado se re-comprueba si un `worktree add --force`
	// concurrente adoptó la rama en el intervalo; de ser así, se restaura
	// atómicamente (solo si sigue ausente) y se informa el error de rollback.
	var branchErr error
	if deleteBranch {
		if !matchesInode(wantID.adminDir, wantID.admin) {
			branchErr = fmt.Errorf("el registro de %s cambió antes de borrar la rama %s; se conserva la rama", s.WorktreeDir, s.Branch)
		} else if qHeadRaw, err := os.ReadFile(filepath.Join(wantID.adminDir, "HEAD")); err != nil || strings.TrimSpace(string(qHeadRaw)) != "ref: "+wantBranch {
			branchErr = fmt.Errorf("%s cambió de rama antes de borrar %s; se conserva la rama", s.WorktreeDir, s.Branch)
		} else {
			findOtherUser := func() (string, error) {
				afterEntries, listErr := git.ListWorktrees(ctx, s.RepoDir)
				if listErr != nil {
					return "", listErr
				}
				for _, e := range afterEntries {
					if canonicalPath(e.Path) != wantPath && !e.Detached && e.Branch == wantBranch {
						return e.Path, nil
					}
				}
				return "", nil
			}
			inUseElsewhere, listErr := findOtherUser()
			if listErr != nil {
				branchErr = fmt.Errorf("se retiró %s pero no se pudo comprobar si otra copia usa la rama %s: %w", s.WorktreeDir, s.Branch, listErr)
			} else if inUseElsewhere != "" {
				branchErr = fmt.Errorf("se retiró %s pero la rama %s está en uso en %s; se conserva la rama", s.WorktreeDir, s.Branch, inUseElsewhere)
			} else if err := git.DeleteBranchIfAtOID(ctx, s.RepoDir, s.Branch, expectedOID); err != nil {
				branchErr = fmt.Errorf("se retiró %s pero no se pudo borrar la rama %s: %w", s.WorktreeDir, s.Branch, err)
			} else {
				postUser, postErr := findOtherUser()
				if postErr != nil || postUser != "" {
					restoreErr := git.CreateBranchIfMissing(ctx, s.RepoDir, s.Branch, expectedOID)
					if postUser != "" {
						if restoreErr != nil {
							branchErr = fmt.Errorf("la rama %s fue tomada por %s durante la reversión y no se pudo restaurar en %s: %w", s.Branch, postUser, expectedOID, restoreErr)
						} else {
							branchErr = fmt.Errorf("se retiró %s pero la rama %s fue tomada por %s durante la reversión; se restauró en %s", s.WorktreeDir, s.Branch, postUser, expectedOID)
						}
					} else {
						if restoreErr != nil {
							branchErr = fmt.Errorf("no se pudo confirmar el uso de la rama %s tras borrarla (%v) ni restaurarla en %s: %w", s.Branch, postErr, expectedOID, restoreErr)
						} else {
							branchErr = fmt.Errorf("no se pudo confirmar el uso de la rama %s tras borrarla (%v); se restauró en %s", s.Branch, postErr, expectedOID)
						}
					}
				} else if unsetBase {
					if unsetErr := git.UnsetLaneBase(ctx, s.RepoDir, s.Branch); unsetErr != nil {
						branchErr = fmt.Errorf("se borró la rama %s pero no se pudo quitar su registro de base: %w", s.Branch, unsetErr)
					}
				}
			}
		}
	}

	// Aislar y borrar el registro administrativo solo si conserva su inodo fijado.
	qAdmin := filepath.Join(filepath.Dir(wantID.adminDir), ".yoby-undo-admin-"+randomUndoToken())
	if matchesInode(wantID.adminDir, wantID.admin) {
		if err := os.Rename(wantID.adminDir, qAdmin); err != nil {
			unlockAdmin()
			if branchErr != nil {
				return fmt.Errorf("%v; además no se pudo aislar el registro de %s: %w", branchErr, s.WorktreeDir, err)
			}
			return fmt.Errorf("no se pudo aislar el registro de %s: %w", s.WorktreeDir, err)
		}
		if !matchesInode(qAdmin, wantID.admin) {
			_ = os.Rename(qAdmin, wantID.adminDir)
			if branchErr != nil {
				return branchErr
			}
			return fmt.Errorf("el registro de %s fue reemplazado; se conserva el registro", s.WorktreeDir)
		}
		if err := os.RemoveAll(qAdmin); err != nil {
			if branchErr != nil {
				return fmt.Errorf("%v; además no se pudo borrar el registro administrativo de %s: %w", branchErr, s.WorktreeDir, err)
			}
			return fmt.Errorf("no se pudo borrar el registro administrativo de %s: %w", s.WorktreeDir, err)
		}
		_ = syscall.Rmdir(filepath.Dir(wantID.adminDir))
	}
	return branchErr
}

func canonicalPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

func writeFileAtomic(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".yoby-atomic-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}

func stopTrackedAgent(state *runState, socketPath, linkPath string) error {
	pid, ok := state.startedAgents[socketPath]
	if !ok {
		return nil
	}
	delete(state.startedAgents, socketPath)

	var errs []error
	if err := sshagent.Stop(context.Background(), pid); err != nil {
		errs = append(errs, err)
	}
	if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	if linkPath != "" {
		if err := os.Remove(linkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func missingDirs(target string) ([]string, error) {
	clean := filepath.Clean(target)
	var missing []string
	cur := clean
	for {
		info, err := os.Stat(cur)
		if err == nil {
			if !info.IsDir() {
				return nil, fmt.Errorf("%s existe y no es un directorio", cur)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		missing = append(missing, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	slices.Reverse(missing)
	return missing, nil
}

// replaceSymlink crea o reemplaza el enlace s.Link de forma atómica: un enlace
// temporal en la misma carpeta y rename. Así, un enlace current nunca falta
// mientras se cambia. Al deshacer, repone el destino anterior o lo borra.
func replaceSymlink(s plan.SymlinkStep, recordUndo bool, state *runState) error {
	prevTarget, readErr := os.Readlink(s.Link)
	existed := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return fmt.Errorf("%s existe y no es un enlace simbólico: %w", s.Link, readErr)
	}
	tmp := filepath.Join(filepath.Dir(s.Link), "."+filepath.Base(s.Link)+".yoby-tmp")
	_ = os.Remove(tmp)
	if err := os.Symlink(s.Target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.Link); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if recordUndo {
		link := s.Link
		state.undo = append(state.undo, undoAction{
			path: link,
			fn: func() error {
				if !existed {
					err := os.Remove(link)
					if errors.Is(err, os.ErrNotExist) {
						return nil
					}
					return err
				}
				return replaceSymlink(plan.SymlinkStep{Target: prevTarget, Link: link, Replace: true}, false, nil)
			},
		})
	}
	return nil
}

func stepPath(step plan.Step) string {
	switch s := step.(type) {
	case plan.MkdirStep:
		return s.Path
	case plan.WriteFileStep:
		return s.Path
	case plan.WriteBytesStep:
		return s.Path
	case plan.MiseLockStep:
		return s.Dir
	case plan.AgentInstallStep:
		return s.Dir
	case plan.AgentVersionStep:
		return s.Output
	case plan.SymlinkStep:
		return s.Link
	case plan.RemoveStep:
		return s.Path
	case plan.AgentStartStep:
		return s.SocketPath
	case plan.AgentStopStep:
		return s.SocketPath
	case plan.GitCloneStep:
		return s.Dir
	case plan.GitLaneIntegrateStep:
		return s.RepoDir
	case plan.AnchoredMkdirStep:
		return s.Root + "/" + s.Rel
	case plan.AnchoredWriteStep:
		return s.Root + "/" + s.Rel
	case plan.AnchoredRemoveStep:
		return s.Root + "/" + s.Rel
	default:
		return ""
	}
}
