package local

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	return git.CheckIdentity(git.AllowTargetExecution(ctx))
}

// CheckGitIdentityIn verifica si git tiene configurados user.name y user.email
// considerando la configuración del repositorio en dir.
func CheckGitIdentityIn(ctx context.Context, dir string) error {
	return git.CheckIdentityIn(git.AllowTargetExecution(ctx), dir)
}

// CurrentBranch devuelve la rama actual del repositorio git en dir.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	return git.CurrentBranch(git.AllowTargetExecution(ctx), dir)
}

// CheckBranchName valida que branch sea un nombre de rama git válido antes de tocar el disco.
func CheckBranchName(ctx context.Context, branch string) error {
	return git.CheckBranchName(git.AllowTargetExecution(ctx), branch)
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
		return git.Init(git.AllowTargetExecution(ctx), s.Dir)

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
		return git.CloneWithEnv(git.AllowTargetExecution(ctx), s.URL, s.Dir, s.Env, state.hasTTY)

	case plan.GitSwitchBranchStep:
		return git.SwitchBranch(git.AllowTargetExecution(ctx), s.Dir, s.Branch)

	case plan.GitCommitStep:
		// El commit es corto y el último paso: correrlo sin cancelación evita SIGKILL
		// en medio de git commit (que podría dejar .git/index.lock) e impide que se
		// corte el git reset si falla un hook.
		return git.CommitFiles(git.AllowTargetExecution(context.WithoutCancel(ctx)), s.Dir, s.Files, s.Message)

	case plan.GitWorktreeAddStep:
		return runGitWorktreeAddStep(ctx, state, s, recordUndo)

	case plan.GitWorktreeRemoveStep:
		return runGitWorktreeRemoveStep(ctx, s)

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
