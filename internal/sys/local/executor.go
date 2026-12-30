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
	"sync"
	"syscall"
	"unsafe"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/docker"
	"github.com/yohanyflores/yoby/internal/sys/git"
	"github.com/yohanyflores/yoby/internal/sys/sshagent"
	systerm "github.com/yohanyflores/yoby/internal/sys/terminal"
)

const (
	defaultDirPerm  fs.FileMode = 0o755
	defaultFilePerm fs.FileMode = 0o644
)

// ErrMissingGitIdentity re-exporta el error de identidad git faltante para la capa de comandos.
var ErrMissingGitIdentity = git.ErrMissingIdentity

// ErrDirExists indica que un MkdirStep exclusivo encontró su carpeta ya
// creada: otro proceso la reservó antes.
var ErrDirExists = errors.New("la carpeta ya existe")

// mkdirAfterObserveHook es un gancho de prueba que corre en cada MkdirStep
// entre la observación de las carpetas que faltan y su creación, para simular
// otro proceso que la crea entretanto (B3R-B1). nil fuera de los tests.
var mkdirAfterObserveHook func(path string)

// ErrPassphraseRequired re-exporta el error de llave con passphrase sin terminal.
var ErrPassphraseRequired = sshagent.ErrPassphraseRequired

// AgentIsAlive informa si ya responde un ssh-agent en socketPath.
func AgentIsAlive(ctx context.Context, socketPath string) bool {
	return sshagent.IsAlive(ctx, socketPath)
}

// AgentIsReady informa si el agente de socketPath responde y se puede
// reutilizar: sin vencimiento y con todas sus llaves cargadas (ADR-0035). Un
// error significa que no se pudo saber.
func AgentIsReady(ctx context.Context, socketPath string) (bool, error) {
	return sshagent.IsReady(ctx, socketPath)
}

// AgentExists informa si queda algo de un agente en socketPath.
func AgentExists(socketPath string) bool { return sshagent.Exists(socketPath) }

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

// Unwrap devuelve la causa primero y después los fallos de la limpieza, para
// que un ErrRelay de la reversión no se pierda (regla de ErrRelay, ADR-0021):
// errors.As encuentra antes la causa, y errors.Is ve también los fallos.
func (e *RollbackError) Unwrap() []error {
	errs := make([]error, 0, 1+len(e.Failures))
	if e.Cause != nil {
		errs = append(errs, e.Cause)
	}
	for _, f := range e.Failures {
		if f.Err != nil {
			errs = append(errs, f.Err)
		}
	}
	return errs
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
	state, err := e.run(ctx, p)
	if err != nil {
		return err
	}
	if failures := e.finish(p, state, false); len(failures) > 0 {
		return &CleanupError{Failures: failures}
	}
	return nil
}

// newState prepara el estado de una ejecución. Con la marca de
// WithoutPrompts, no hay terminal aunque la haya.
func (e *Executor) newState(ctx context.Context) *runState {
	hasTTYFn := e.hasTerminal
	if hasTTYFn == nil {
		hasTTYFn = HasTerminal
	}
	return &runState{
		hasTTY:        !PromptsDisabled(ctx) && hasTTYFn(),
		startedAgents: map[string]int{},
	}
}

// run aplica los pasos de p en orden. Si uno falla, cierra el estado
// revirtiendo y devuelve *StepError o *RollbackError; si no, devuelve el
// estado abierto.
func (e *Executor) run(ctx context.Context, p plan.Plan) (*runState, error) {
	state := e.newState(ctx)
	for i, step := range p.Steps {
		err := ctx.Err()
		if err == nil {
			err = e.applyStep(ctx, step, state, true)
		}
		if err != nil {
			stepErr := &StepError{Index: i, Step: step, Err: err}
			if failures := e.finish(p, state, true); len(failures) > 0 {
				return nil, &RollbackError{Cause: stepErr, Failures: failures}
			}
			return nil, stepErr
		}
	}
	return state, nil
}

// finish cierra el estado de una ejecución, una sola vez y como Apply:
// corre los AlwaysSteps sin cancelación (antes de deshacer, para liberar
// sockets y archivos dentro de carpetas recién creadas), con revert deshace
// en orden inverso, y al final suelta los descriptores. Devuelve todos los
// fallos.
func (e *Executor) finish(p plan.Plan, state *runState, revert bool) []RollbackFailure {
	var failures []RollbackFailure
	for _, always := range p.AlwaysSteps {
		if err := e.applyStep(context.Background(), always, state, false); err != nil {
			failures = append(failures, RollbackFailure{Path: stepPath(always), Err: err})
		}
	}
	if revert {
		for j := len(state.undo) - 1; j >= 0; j-- {
			act := state.undo[j]
			if err := act.fn(); err != nil {
				failures = append(failures, RollbackFailure{Path: act.path, Err: err})
			}
		}
	}
	state.undo = nil
	for _, fn := range state.release {
		fn()
	}
	state.release = nil
	return failures
}

// ErrRetainedClosed indica que la aplicación retenida ya se confirmó o se
// revirtió.
var ErrRetainedClosed = errors.New("la aplicación retenida ya se cerró")

// Retained es un plan aplicado que todavía no se confirmó ni se revirtió
// (design.md decisión 12): conserva el estado completo de la ejecución (los
// descriptores de los pasos anclados, las identidades de lo creado, los PID
// de los agentes y el deshacer).
type Retained struct {
	e     *Executor
	p     plan.Plan
	mu    sync.Mutex
	state *runState
}

// ApplyRetained aplica los pasos de p sin cerrar el estado. Si un paso
// falla, revierte como Apply y devuelve su error.
func (e *Executor) ApplyRetained(ctx context.Context, p plan.Plan) (*Retained, error) {
	state, err := e.run(ctx, p)
	if err != nil {
		return nil, err
	}
	return &Retained{e: e, p: p, state: state}, nil
}

func (r *Retained) take() (*runState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == nil {
		return nil, ErrRetainedClosed
	}
	state := r.state
	r.state = nil
	return state, nil
}

// Confirm cierra conservando lo aplicado: corre los AlwaysSteps y suelta los
// descriptores. Si falla algún AlwaysStep, devuelve *CleanupError.
func (r *Retained) Confirm() error {
	state, err := r.take()
	if err != nil {
		return err
	}
	if failures := r.e.finish(r.p, state, false); len(failures) > 0 {
		return &CleanupError{Failures: failures}
	}
	return nil
}

// Revert cierra deshaciendo lo aplicado, como Apply cuando falla un paso.
// Si algo no se pudo deshacer, devuelve *RollbackError con cause y todos los
// fallos.
func (r *Retained) Revert(cause error) error {
	state, err := r.take()
	if err != nil {
		return err
	}
	if failures := r.e.finish(r.p, state, true); len(failures) > 0 {
		return &RollbackError{Cause: cause, Failures: failures}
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
		if s.Exclusive && len(missing) == 0 {
			return fmt.Errorf("%w: %s", ErrDirExists, s.Path)
		}
		if mkdirAfterObserveHook != nil {
			mkdirAfterObserveHook(s.Path)
		}
		for i, dir := range missing {
			dirPerm := defaultDirPerm
			last := i == len(missing)-1
			if last {
				dirPerm = perm
			}
			if err := os.Mkdir(dir, dirPerm); err != nil {
				if !errors.Is(err, os.ErrExist) {
					return err
				}
				if last && s.Exclusive {
					return fmt.Errorf("%w: %s", ErrDirExists, s.Path)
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
		if s.IfMissing {
			return writeFileIfMissing(s.Path, []byte(s.Content), perm, state, recordUndo)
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

	case plan.RenameStep:
		if _, err := os.Lstat(s.To); err == nil {
			return fmt.Errorf("%s ya existe", s.To)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(s.From, s.To); err != nil {
			return err
		}
		if recordUndo {
			from, to := s.From, s.To
			state.undo = append(state.undo, undoAction{path: from, fn: func() error { return os.Rename(to, from) }})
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
					return stopTrackedAgent(state, sock)
				},
			})
		}
		return nil

	case plan.AgentAddKeyStep:
		return sshagent.AddKey(ctx, s.SocketPath, s.KeyPath, state.hasTTY)

	case plan.AgentStopStep:
		if _, tracked := state.startedAgents[s.SocketPath]; s.ByPID && !tracked {
			return sshagent.StopBySocket(ctx, s.SocketPath)
		}
		return stopTrackedAgent(state, s.SocketPath)

	case plan.AgentReadyStep:
		// Sin deshacer propio: detener el agente borra también la marca.
		return sshagent.MarkReady(s.SocketPath)

	case plan.AgentLinkStep:
		if err := applyAgentLink(s); err != nil {
			return err
		}
		if recordUndo && s.Prefer != "" {
			back := plan.AgentLinkStep{Dir: s.Dir, Exclude: s.Prefer}
			state.undo = append(state.undo, undoAction{
				path: filepath.Join(s.Dir, agentLinkName),
				fn:   func() error { return applyAgentLink(back) },
			})
		}
		return nil

	case plan.GitInitStep:
		return runGitInitStep(ctx, s)

	case plan.GitCloneStep:
		return runGitCloneStep(ctx, s, state, recordUndo)

	case plan.GitSwitchBranchStep:
		return runGitSwitchBranchStep(ctx, s)

	case plan.GitCommitStep:
		return runGitCommitStep(ctx, s)

	case plan.GitWorktreeAddStep:
		return runGitWorktreeAddStep(ctx, state, s, recordUndo)

	case plan.GitWorktreeRemoveStep:
		return runGitWorktreeRemoveStep(ctx, s)

	case plan.GitWorktreeMarkStep:
		return runGitWorktreeMarkStep(ctx, state, s, recordUndo)

	case plan.GitWorktreeUnmarkStep:
		return git.UnsetWorktreeMark(ctx, s.RepoDir, s.Branch)

	case plan.GitBranchDeleteStep:
		return git.DeleteBranchAt(ctx, s.RepoDir, s.Branch, s.ExpectedCommit)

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

	case plan.KittyTabStep:
		return systerm.KittyTab(ctx, systerm.KittyTabSpec{Binary: s.Binary, Socket: s.Socket, Title: s.Title, Mark: s.Mark, MarkVar: s.MarkVar, Keys: s.Keys, Args: s.Args, Env: s.Env, FocusOnly: s.FocusOnly, FocusPrevious: s.FocusPrevious, Group: s.Group, GroupTitle: s.GroupTitle})

	case plan.KittyTabColorStep:
		return systerm.KittyTabColor(ctx, s.Binary, s.Socket, s.Vars, s.Red)

	case plan.WindowFocusStep:
		return desktop.Focus(ctx, s.Address)

	case plan.WindowsCloseStep:
		return runWindowsCloseStep(ctx, s)

	case plan.ComposeUpStep:
		return runComposeUpStep(ctx, s)

	case plan.ComposeServiceUpStep:
		return docker.ServiceUp(ctx, docker.ServiceUpOptions{Project: s.Project, File: s.File, EnvFile: s.EnvFile,
			ProjectDir: s.ProjectDir, Service: s.Service, Recreate: s.Recreate})

	case plan.VolumeRemoveStep:
		return docker.RemoveVolume(ctx, s.Volume, s.Labels)

	case plan.ExecStep:
		return runExecStep(ctx, s)

	case plan.MiseLockStep:
		return runMiseLockStep(ctx, s)

	case plan.ImagePullStep:
		return runImagePullStep(ctx, s)

	case plan.ContainerRemoveStep:
		return runContainerRemoveStep(ctx, s)

	case plan.ContainerStopStep:
		return docker.StopContainer(ctx, s.Container)

	case plan.NetworkRemoveStep:
		return docker.RemoveProjectNetwork(ctx, s.Project)

	case plan.DiscardDirStep:
		return runDiscardDirStep(ctx, s)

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

	case plan.AgentAccountSaveStep:
		return runAgentAccountSaveStep(s)

	case plan.AgentAccountRenameStep:
		return runAgentAccountRenameStep(s)

	case plan.AgentAccountActivateStep:
		return runAgentAccountActivateStep(s)

	case plan.AgentAccountSignOutStep:
		return runAgentAccountSignOutStep(s)

	case plan.AgentAccountLabelStep:
		return runAgentAccountLabelStep(s)

	case plan.PrepareClonesStep:
		return runPrepareClonesStep(s, state, recordUndo)

	case plan.PublishRepoStep:
		return runPublishRepoStep(ctx, s, state, recordUndo)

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

func stopTrackedAgent(state *runState, socketPath string) error {
	pid, ok := state.startedAgents[socketPath]
	if !ok {
		return nil
	}
	delete(state.startedAgents, socketPath)
	return sshagent.StopTracked(context.Background(), socketPath, pid)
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
	case plan.RenameStep:
		return s.From
	case plan.AgentStartStep:
		return s.SocketPath
	case plan.AgentStopStep:
		return s.SocketPath
	case plan.AgentReadyStep:
		return s.SocketPath
	case plan.AgentLinkStep:
		return filepath.Join(s.Dir, agentLinkName)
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
	case plan.DiscardDirStep:
		return s.Root + "/" + s.Name
	case plan.PrepareClonesStep:
		return s.Root + "/" + s.Rel + "/.yoby/clones"
	case plan.PublishRepoStep:
		return s.Root + "/" + s.Rel + "/repositories/" + s.Name
	default:
		return ""
	}
}

// writeFileIfMissing crea path con data si no existe; si ya existe (otro
// proceso lo escribió primero), lo deja como está y no registra nada que
// deshacer.
func writeFileIfMissing(path string, data []byte, perm fs.FileMode, state *runState, recordUndo bool) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if recordUndo {
		state.undo = append(state.undo, undoAction{path: path, fn: func() error {
			err := os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}})
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
