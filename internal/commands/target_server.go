package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// Operaciones del protocolo entre el host y el target (ADR-0023). Cada una
// corresponde a un método de targetPort; el nombre es el que viaja.
const (
	opApply                = "apply"
	opDockerCheck          = "docker_check"
	opDockerCheckCompose   = "docker_check_compose"
	opGitCheck             = "git_check"
	opDockerInspectImageID = "docker_inspect_image_id"
	opDockerImageDetails   = "docker_image_details"
	opDockerReadImageFile  = "docker_read_image_file"
	opDockerFindContainers = "docker_find_containers"
	opDockerExec           = "docker_exec"
	opLockWorkspace        = "lock_workspace"
	opLockShared           = "lock_shared"
	opUnlock               = "unlock"
	opStat                 = "stat"
	opCheckWorkspacePaths  = "check_workspace_paths"
	opObserveTarget        = "observe_target"
	opObserveForOpen       = "observe_for_open"
	opObserveProfile       = "observe_profile"
	opObserveImportedDir   = "observe_imported_dir"
	opObserveReposFormat   = "observe_repos_format"
	opCheckoutReadFile     = "checkout_read_file"
	opCheckoutCheckDir     = "checkout_check_dir"
	opExperienceDir        = "experience_dir"
	opReadExperienceRecord = "read_experience_record"
	opMountMatches         = "mount_matches"
	opDirIdentity          = "dir_identity"
	opObserveAgent         = "observe_agent"
	opObserveNode          = "observe_node"
	opReadVersionOutput    = "read_version_output"
	opReadNodeVersion      = "read_node_version"
	opResolveCloneOrigins  = "resolve_clone_origins"
	opReadRootFormat       = "read_root_format"
	opApplyRetained        = "apply_retained"
	opConfirm              = "confirm"
	opRevert               = "revert"
	opPrepareForward       = "prepare_forward"
	opWaitForwardSocket    = "wait_forward_socket"
	opRemoveForward        = "remove_forward"
	opListInbox            = "list_inbox"
	opReadInbox            = "read_inbox"
	opRemoveInbox          = "remove_inbox"
	opReviewWork           = "review_work"
	opListWorktreeDirs     = "list_worktree_dirs"
	opPublishAgent         = "publish_agent"
	opObserveKnownHosts    = "observe_known_hosts"
	opObserveAgentAccounts = "observe_agent_accounts"
	opObserveServices      = "observe_services"
	opComposeConfig        = "compose_config"
	opComposeCheck         = "compose_check"
	opContainerLogs        = "container_logs"
	opReadMetaFile         = "read_meta_file"
)

// serverLogRel es el registro del servidor, relativo al home del target:
// ahí queda una reversión que falla sin canal (design.md decisión 12).
const serverLogRel = ".cache/yoby/log/server.log"

// errRevertRequested es la causa de una reversión que pidió el host; el
// cliente la reemplaza por la causa real.
var errRevertRequested = errors.New("el host pidió revertir")

// targetArgs son los argumentos de cualquier operación: cada una usa los
// campos que necesita (inventario de la tarea 2.1).
type targetArgs struct {
	Plan      *plan.Plan        `json:"plan,omitempty"`
	Root      string            `json:"root,omitempty"`
	Dir       string            `json:"dir,omitempty"`
	Path      string            `json:"path,omitempty"`
	Want      string            `json:"want,omitempty"`
	Workspace string            `json:"workspace,omitempty"`
	Repo      string            `json:"repo,omitempty"`
	Repos     []string          `json:"repos,omitempty"`
	Clones    []cloneRepo       `json:"clones,omitempty"`
	Image     string            `json:"image,omitempty"`
	File      string            `json:"file,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Container string            `json:"container,omitempty"`
	User      string            `json:"user,omitempty"`
	WorkDir   string            `json:"work_dir,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Project   string            `json:"project,omitempty"`
	Name      string            `json:"name,omitempty"`
	ID        string            `json:"id,omitempty"`
	N         int               `json:"n,omitempty"`
	Lock      uint64            `json:"lock,omitempty"`
	Retained  uint64            `json:"retained,omitempty"`
	Inbox     []inboxEntry      `json:"inbox,omitempty"`
	Data      []byte            `json:"data,omitempty"`
}

// applyResult es lo que devuelve la aplicación de un plan además del error:
// las ramas que observó el clonado (local.WithClonedBranchObserver).
type applyResult struct {
	Branches map[string]string `json:"branches,omitempty"`
	// Retained identifica el plan retenido (apply_retained).
	Retained uint64 `json:"retained,omitempty"`
}

// dirIdentityResult es el dev:ino de una carpeta, ya formateado.
type dirIdentityResult struct {
	DevIno string `json:"dev_ino,omitempty"`
	Known  bool   `json:"known,omitempty"`
}

// targetServer atiende las operaciones del protocolo con el puerto de la
// máquina donde corre.
type targetServer struct {
	port    targetPort
	logPath string

	mu       sync.Mutex
	next     uint64
	locks    map[uint64]func()
	retained map[uint64]retainedEntry
	sessions []func()
	fwdDirs  []string
	// pending corre si la respuesta del pedido en curso no llega al host.
	pending func()

	closeOnce sync.Once
}

// retainedEntry es un plan retenido y el workspace que nombra el registro.
type retainedEntry struct {
	plan      retainedPlan
	workspace string
}

func newTargetServer(port targetPort, logPath string) *targetServer {
	return &targetServer{port: port, logPath: logPath, locks: map[uint64]func(){}, retained: map[uint64]retainedEntry{}}
}

// serveTarget atiende una conexión hasta que termina y la cierra.
func serveTarget(ctx context.Context, r io.Reader, w io.Writer, port targetPort, fingerprint string) error {
	return newTargetServer(port, filepath.Join(port.Info().Home, serverLogRel)).serve(ctx, r, w, fingerprint)
}

// serveTargetProcess es serveTarget en el proceso del servidor: un error al
// escribir en la salida es un error y no SIGPIPE, y SIGHUP o SIGTERM
// cancelan la conexión. Todo lleva al mismo cierre.
func serveTargetProcess(ctx context.Context, in io.Reader, out io.Writer, s *targetServer, fingerprint string) error {
	signal.Ignore(syscall.SIGPIPE)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(sigs)
	go func() {
		select {
		case sig := <-sigs:
			cancel(fmt.Errorf("el servidor recibió %v", sig))
		case <-ctx.Done():
		}
	}()
	return s.serve(ctx, in, out, fingerprint)
}

// serve atiende la conexión y, termine como termine (fin de la entrada,
// error al escribir, señal o cancelación), la cierra una sola vez.
func (s *targetServer) serve(ctx context.Context, r io.Reader, w io.Writer, fingerprint string) error {
	info := s.port.Info()
	hello := remote.Hello{
		Fingerprint: fingerprint,
		OS:          info.OS,
		Arch:        info.Arch,
		UID:         info.UID,
		GID:         info.GID,
		Home:        info.Home,
		TempDir:     s.port.TempDir(),
	}
	err := remote.ServeNotifying(ctx, r, w, hello, s.handle, s.undelivered)
	var cause error
	switch {
	case context.Cause(ctx) != nil:
		cause = fmt.Errorf("la conexión con el host terminó antes de confirmar: %w", context.Cause(ctx))
	case err != nil:
		cause = fmt.Errorf("la conexión con el host falló antes de confirmar: %w", err)
	default:
		cause = errors.New("la conexión con el host terminó antes de confirmar")
	}
	s.close(cause)
	return err
}

// close revierte lo retenido que no se confirmó, cierra las sesiones, borra
// las carpetas de reenvío y suelta los candados. Corre una sola vez.
func (s *targetServer) close(cause error) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		retained := s.retained
		s.retained = map[uint64]retainedEntry{}
		sessions := s.sessions
		s.sessions = nil
		fwdDirs := s.fwdDirs
		s.fwdDirs = nil
		s.mu.Unlock()

		ids := make([]uint64, 0, len(retained))
		for id := range retained {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for i := len(ids) - 1; i >= 0; i-- {
			e := retained[ids[i]]
			if err := e.plan.Revert(cause); err != nil {
				s.logRevertFailure(e.workspace, cause, err)
			}
		}
		for i := len(sessions) - 1; i >= 0; i-- {
			sessions[i]()
		}
		for _, dir := range fwdDirs {
			_ = os.RemoveAll(dir)
		}
		s.releaseAll()
	})
}

// addSession registra el cierre de una sesión del servidor.
func (s *targetServer) addSession(closeFn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = append(s.sessions, closeFn)
}

// addFwdDir registra una carpeta de reenvío (fwd/<id>/) que el cierre borra.
func (s *targetServer) addFwdDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fwdDirs = append(s.fwdDirs, dir)
}

// removeFwdDir quita una carpeta de reenvío del registro del cierre.
func (s *targetServer) removeFwdDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fwdDirs = slices.DeleteFunc(s.fwdDirs, func(d string) bool { return d == dir })
}

func (s *targetServer) retain(p retainedPlan, workspace string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	s.retained[s.next] = retainedEntry{plan: p, workspace: workspace}
	return s.next
}

// takeRetained quita el plan del registro: desde ahí el cierre ya no lo
// revierte.
func (s *targetServer) takeRetained(id uint64) (retainedEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.retained[id]
	if !ok {
		return retainedEntry{}, fmt.Errorf("no hay un plan retenido con id %d", id)
	}
	delete(s.retained, id)
	return e, nil
}

// logRevertFailure agrega al registro del servidor una reversión que falló
// sin canal: la causa, cada ruta y las dos recuperaciones, porque el
// servidor no sabe si el host registró el workspace.
func (s *targetServer) logRevertFailure(workspace string, cause, err error) {
	if s.logPath == "" {
		return
	}
	ws := workspace
	if ws == "" {
		ws = "<workspace>"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: no se pudo revertir lo aplicado para el workspace %s\n", time.Now().UTC().Format(time.RFC3339), ws)
	fmt.Fprintf(&b, "  causa: %v\n", cause)
	var paths []string
	var rb *local.RollbackError
	if errors.As(err, &rb) {
		for _, f := range rb.Failures {
			fmt.Fprintf(&b, "  no se pudo deshacer %s: %v\n", f.Path, f.Err)
			paths = append(paths, f.Path)
		}
	} else {
		fmt.Fprintf(&b, "  error: %v\n", err)
	}
	where := "la carpeta que quedó"
	if len(paths) > 0 {
		where = strings.Join(paths, ", ")
	}
	fmt.Fprintf(&b, "  si yoby workspace create informó que el workspace quedó registrado: yoby open %s\n", ws)
	fmt.Fprintf(&b, "  si no: aparta %s (renómbrala, sin sobrescribir nada) y repite la orden original\n", where)
	if err := os.MkdirAll(filepath.Dir(s.logPath), 0o700); err != nil {
		return
	}
	f, ferr := os.OpenFile(s.logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(b.String())
}

// logRollbackFailure registra un apply retenido que falló y no pudo
// deshacerse. La causa es el corte si lo hubo.
func (s *targetServer) logRollbackFailure(ctx context.Context, workspace string, err error) {
	var rb *local.RollbackError
	if !errors.As(err, &rb) {
		return
	}
	cause := rb.Cause
	if ctx.Err() != nil {
		cause = fmt.Errorf("la conexión con el host terminó durante la aplicación: %w", rb.Cause)
	}
	s.logRevertFailure(workspace, cause, err)
}

func (s *targetServer) hold(release func()) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	s.locks[s.next] = release
	return s.next
}

func (s *targetServer) unlock(id uint64) {
	s.mu.Lock()
	release := s.locks[id]
	delete(s.locks, id)
	s.mu.Unlock()
	if release != nil {
		release()
	}
}

func (s *targetServer) releaseAll() {
	s.mu.Lock()
	locks := s.locks
	s.locks = map[uint64]func(){}
	s.mu.Unlock()
	for _, release := range locks {
		release()
	}
}

// undelivered corre lo que el pedido en curso dejó pendiente para el caso
// en que su respuesta no llegue al host.
func (s *targetServer) undelivered() {
	s.mu.Lock()
	pending := s.pending
	s.pending = nil
	s.mu.Unlock()
	if pending != nil {
		pending()
	}
}

// onUndelivered deja pendiente fn hasta saber si la respuesta del pedido en
// curso llega al host: corre solo si no llega.
func (s *targetServer) onUndelivered(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = fn
}

func (s *targetServer) handle(ctx context.Context, op string, raw json.RawMessage) (any, any) {
	s.onUndelivered(nil)
	var a targetArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, encodeWireError(fmt.Errorf("argumentos inválidos para %s: %w", op, err))
		}
	}
	result, err := s.dispatch(ctx, op, a)
	if err != nil {
		return nil, encodeWireError(err)
	}
	return result, nil
}

func (s *targetServer) dispatch(ctx context.Context, op string, a targetArgs) (any, error) {
	p := s.port
	wsID := func() (catalog.ID, error) { return catalog.ParseID(a.Workspace) }
	layout := agent.Layout{Dir: a.Dir}
	switch op {
	case opApply:
		if a.Plan == nil {
			return nil, fmt.Errorf("apply sin plan")
		}
		var res applyResult
		var mu sync.Mutex
		applyCtx := local.WithClonedBranchObserver(ctx, func(repo, branch string) {
			mu.Lock()
			defer mu.Unlock()
			if res.Branches == nil {
				res.Branches = map[string]string{}
			}
			res.Branches[repo] = branch
		})
		if err := p.Apply(applyCtx, *a.Plan); err != nil {
			return nil, err
		}
		return res, nil
	case opApplyRetained:
		if a.Plan == nil {
			return nil, fmt.Errorf("apply_retained sin plan")
		}
		var res applyResult
		var mu sync.Mutex
		applyCtx := local.WithClonedBranchObserver(ctx, func(repo, branch string) {
			mu.Lock()
			defer mu.Unlock()
			if res.Branches == nil {
				res.Branches = map[string]string{}
			}
			res.Branches[repo] = branch
		})
		r, err := p.ApplyRetained(applyCtx, *a.Plan, a.Workspace)
		if err != nil {
			// Un deshacer que falló queda en el registro del servidor si
			// la respuesta no llega al host (por ejemplo, por el corte que
			// canceló la aplicación).
			s.onUndelivered(func() { s.logRollbackFailure(ctx, a.Workspace, err) })
			return nil, err
		}
		res.Retained = s.retain(r, a.Workspace)
		return res, nil
	case opConfirm:
		e, err := s.takeRetained(a.Retained)
		if err != nil {
			return nil, err
		}
		return nil, e.plan.Confirm()
	case opRevert:
		e, err := s.takeRetained(a.Retained)
		if err != nil {
			return nil, err
		}
		if err := e.plan.Revert(errRevertRequested); err != nil {
			// La entrada ya salió del registro: si la respuesta no llega,
			// el fallo queda en el registro del servidor.
			s.onUndelivered(func() { s.logRevertFailure(e.workspace, errRevertRequested, err) })
			return nil, err
		}
		return nil, nil
	case opPrepareForward:
		dir, err := p.PrepareForward()
		if err != nil {
			return nil, err
		}
		s.addFwdDir(dir.Dir)
		return dir, nil
	case opWaitForwardSocket:
		return nil, p.WaitForwardSocket(ctx, a.Path)
	case opRemoveForward:
		// Se quita del registro solo si se borró: si no, el cierre lo
		// reintenta.
		if err := p.RemoveForward(a.Dir); err != nil {
			return nil, err
		}
		s.removeFwdDir(a.Dir)
		return nil, nil
	case opPublishAgent:
		retire, err := p.PublishAgent(ctx, a.Dir, a.Name)
		if err != nil {
			return nil, err
		}
		// Como un candado: lo retira el host o, si la conexión termina, el
		// cierre del servidor.
		return s.hold(retire), nil
	case opObserveKnownHosts:
		return p.ObserveKnownHosts(ctx, a.Args)
	case opDockerCheck:
		return nil, p.DockerCheck(ctx)
	case opDockerCheckCompose:
		return nil, p.DockerCheckCompose(ctx)
	case opGitCheck:
		return nil, p.GitCheck(ctx)
	case opDockerInspectImageID:
		return p.DockerInspectImageID(ctx, a.Image)
	case opDockerImageDetails:
		return p.DockerImageDetails(ctx, a.Image)
	case opDockerReadImageFile:
		return p.DockerReadImageFile(ctx, a.Image, a.File)
	case opDockerFindContainers:
		return p.DockerFindContainers(ctx, a.Labels)
	case opObserveServices:
		return p.ObserveServices(ctx, a.Root, a.Project)
	case opComposeConfig:
		return p.ComposeConfig(ctx, a.Data)
	case opComposeCheck:
		return nil, p.ComposeCheck(ctx, a.Project, a.Data)
	case opContainerLogs:
		return p.ContainerLogs(ctx, a.Container, a.N)
	case opReadMetaFile:
		return p.ReadMetaFile(a.Dir, a.Name)
	case opDockerExec:
		return p.DockerExec(ctx, a.Container, a.User, a.WorkDir, a.Env, a.Args...)
	case opLockWorkspace:
		release, err := p.LockWorkspace(a.Project)
		if err != nil {
			return nil, err
		}
		return s.hold(release), nil
	case opLockShared:
		release, err := p.LockShared(ctx, a.Root, a.Name)
		if err != nil {
			return nil, err
		}
		return s.hold(release), nil
	case opUnlock:
		s.unlock(a.Lock)
		return nil, nil
	case opStat:
		return p.Stat(a.Path)
	case opCheckWorkspacePaths:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return nil, p.CheckWorkspacePaths(a.Root, id)
	case opObserveTarget:
		return p.ObserveTarget(a.Root, a.Dir)
	case opObserveForOpen:
		return p.ObserveForOpen(a.Root, a.Dir, a.Repos)
	case opObserveProfile:
		return p.ObserveProfile(a.Root)
	case opObserveImportedDir:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.ObserveImportedDir(a.Root, id)
	case opObserveReposFormat:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.ObserveReposFormat(a.Root, id)
	case opCheckoutReadFile:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.CheckoutReadFile(a.Root, id, a.Repo, a.Path)
	case opCheckoutCheckDir:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return nil, p.CheckoutCheckDir(a.Root, id, a.Repo, a.Path)
	case opExperienceDir:
		return p.ExperienceDir(a.Dir)
	case opReadExperienceRecord:
		return p.ReadExperienceRecord(a.Dir)
	case opMountMatches:
		return p.MountMatches(a.Path, a.Want)
	case opDirIdentity:
		devIno, known, err := p.DirIdentity(a.Dir)
		if err != nil {
			return nil, err
		}
		return dirIdentityResult{DevIno: devIno, Known: known}, nil
	case opObserveAgent:
		return p.ObserveAgent(layout, a.ID)
	case opObserveNode:
		return p.ObserveNode(layout)
	case opReadVersionOutput:
		return p.ReadVersionOutput(layout, a.ID, a.N)
	case opReadNodeVersion:
		return p.ReadNodeVersion(layout, a.N)
	case opObserveAgentAccounts:
		identity, err := catalog.ParseID(a.Name)
		if err != nil {
			return nil, err
		}
		return p.ObserveAgentAccounts(a.Root, identity, a.ID)
	case opResolveCloneOrigins:
		return p.ResolveCloneOrigins(a.Clones, a.Root)
	case opReadRootFormat:
		return p.ReadRootFormat(a.Root)
	case opListInbox:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.ListInbox(a.Root, id)
	case opReadInbox:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		if len(a.Inbox) != 1 || a.N <= 0 {
			return nil, fmt.Errorf("%s necesita un archivo y un tope", opReadInbox)
		}
		return p.ReadInbox(ctx, a.Root, id, a.Inbox[0], a.N)
	case opRemoveInbox:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.RemoveInbox(a.Root, id, a.Inbox)
	case opReviewWork:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.ReviewWork(ctx, a.Root, id, a.Image)
	case opListWorktreeDirs:
		id, err := wsID()
		if err != nil {
			return nil, err
		}
		return p.ListWorktreeDirs(a.Root, id)
	}
	return nil, fmt.Errorf("operación desconocida: %s", op)
}
