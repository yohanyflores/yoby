package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/target"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// remoteTarget es el puerto de un target remoto: cada método es una
// operación del protocolo sobre una conexión con la copia de yoby del
// target (ADR-0023).
type remoteTarget struct {
	alias  string
	client *remote.Client
	info   targetInfo
	temp   string
	// diagnostic devuelve lo que SSH escribió en su salida de errores, para
	// acompañar target.ssh_failed; puede ser nil.
	diagnostic func() string
	// closeConn cierra la conexión del protocolo; puede ser nil.
	closeConn func() error
	// killConn mata el ssh de la conexión sin esperar; puede ser nil.
	killConn func()
	// runner ejecuta el ssh del reenvío del agente.
	runner remote.Runner
	// copyPath es la copia de yoby en el target; attachRun ejecuta el
	// `ssh -t` del attach (remote.Attach; los tests lo reemplazan).
	copyPath  string
	attachRun func(alias string, args []string) error
	// publishRunner ejecuta el ssh que publica el agente de una ventana; nil es
	// remote.WindowRunner.
	publishRunner remote.Runner
}

// attach conecta la terminal con la sesión del workspace: aplica en el
// target, con su copia de yoby, el único AttachStep de p (decisión 7). Un
// 255 de `ssh` es target.ssh_failed; otro código, workspace.attach_failed.
func (t *remoteTarget) attach(p plan.Plan) error {
	if len(p.Steps) != 1 {
		return fmt.Errorf("el plan de attach debía tener un paso y tiene %d", len(p.Steps))
	}
	step, ok := p.Steps[0].(plan.AttachStep)
	if !ok {
		return fmt.Errorf("el plan de attach tiene un paso %s", p.Steps[0].Kind())
	}
	encoded, err := encodeAttachStep(step)
	if err != nil {
		return WrapError(CategoryGeneral, "workspace.attach_failed", err.Error(), err)
	}
	args, err := remote.AttachArgs(t.alias, t.copyPath, TargetAttachHiddenSubcommand, encoded)
	if err != nil {
		return WrapError(CategoryGeneral, "workspace.attach_failed", err.Error(), err)
	}
	run := t.attachRun
	if run == nil {
		run = remote.Attach
	}
	err = run(t.alias, args)
	var exit *remote.AttachExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &exit):
		return WrapError(CategoryGeneral, "workspace.attach_failed",
			fmt.Sprintf("la sesión en el target %s terminó con código %d", t.alias, exit.Code), err)
	case errors.Is(err, remote.ErrSSHFailed):
		return WrapError(CategoryGeneral, "target.ssh_failed", err.Error(), err)
	}
	return WrapError(CategoryGeneral, "workspace.attach_failed", err.Error(), err)
}

var _ targetPort = (*remoteTarget)(nil)

// Close cierra la conexión con el servidor del target, que al recibir EOF
// revierte lo que no se confirmó y suelta sus candados.
func (t *remoteTarget) Close() error {
	if t.closeConn == nil {
		return nil
	}
	return t.closeConn()
}

// Kill mata el ssh de la conexión sin esperar a que el servidor conteste
// (`forward`, ante una conexión que no responde). Después hay que llamar a
// Close, que ya no espera el drenaje.
func (t *remoteTarget) Kill() {
	if t.killConn != nil {
		t.killConn()
	}
}

// remoteDial conecta con un target remoto. Los tests lo reemplazan.
var remoteDial = dialRemoteTarget

// connectAnyTarget es connectTarget también para un target remoto: arranca
// la copia de yoby del target, expande la raíz con su home y lee su formato.
// El que llama cierra el puerto.
func connectAnyTarget(ctx context.Context, resolved target.Resolved, t localTarget) (targetPort, target.Resolved, error) {
	if resolved.Kind != target.KindRemote {
		return connectTarget(resolved, t)
	}
	rt, err := remoteDial(ctx, resolved)
	if err != nil {
		return nil, resolved, err
	}
	resolved = resolved.Expand(rt.Info().Home)
	if err := checkRootFormat(rt, resolved.RootDir); err != nil {
		_ = rt.Close()
		return nil, resolved, err
	}
	return rt, resolved, nil
}

// dialRemoteTarget arranca, por SSH, la copia de este binario en el target
// (subiéndola si hace falta) y abre el protocolo (ADR-0023).
func dialRemoteTarget(ctx context.Context, resolved target.Resolved) (*remoteTarget, error) {
	bin, err := os.Executable()
	if err != nil {
		return nil, WrapError(CategoryGeneral, "target.binary_mismatch",
			fmt.Sprintf("no se pudo ubicar el ejecutable de yoby: %v", err), err)
	}
	controlPath, err := controlPathFor(resolved.SSH)
	if err != nil {
		return nil, err
	}
	runner := remote.ExecRunner{}
	conn, err := remote.Connect(ctx, remote.Options{
		Alias:          resolved.SSH,
		Binary:         bin,
		Subcommand:     TargetServeHiddenSubcommand,
		ExpandRoot:     func(home string) string { return resolved.Expand(home).RootDir },
		ControlPath:    controlPath,
		ConnectTimeout: connectTimeout(ctx),
		BatchMode:      local.PromptsDisabled(ctx),
		Runner:         runner,
	})
	if err != nil {
		return nil, mapBootstrapError(err)
	}
	rt := newRemoteTarget(resolved.SSH, conn.Client, conn.Diagnostic)
	rt.closeConn, rt.killConn, rt.runner, rt.copyPath = conn.Close, conn.Kill, runner, conn.Copy
	return rt, nil
}

// connectTimeoutKey es la clave de contexto de withConnectTimeout.
type connectTimeoutKey struct{}

// withConnectTimeout acota cuánto espera `ssh` a que un target remoto acepte la
// conexión. Solo lo usa `workspace list`, que consulta varios.
func withConnectTimeout(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, connectTimeoutKey{}, d)
}

func connectTimeout(ctx context.Context) time.Duration {
	d, _ := ctx.Value(connectTimeoutKey{}).(time.Duration)
	return d
}

// controlPathFor es el socket de la conexión maestra del alias: una ruta
// corta del host, en una carpeta propia y privada.
func controlPathFor(alias string) (string, error) {
	base := defaultWorkspaceLockBase()
	dir := filepath.Join(base, "ssh")
	for _, d := range []string{base, dir} {
		if err := ensureOwnedPrivateDir(d, os.Getuid()); err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256([]byte(alias))
	return filepath.Join(dir, hex.EncodeToString(sum[:8])), nil
}

func newRemoteTarget(alias string, client *remote.Client, diagnostic func() string) *remoteTarget {
	h := client.Hello()
	return &remoteTarget{
		alias:      alias,
		client:     client,
		info:       targetInfo{OS: h.OS, Arch: h.Arch, UID: h.UID, GID: h.GID, Home: h.Home},
		temp:       h.TempDir,
		diagnostic: diagnostic,
	}
}

// call hace la operación op. Un error de la operación vuelve reconstruido;
// un corte de la conexión reemplaza cualquier otro error por
// target.ssh_failed (design.md decisión 4, «Transporte primero»).
func (t *remoteTarget) call(ctx context.Context, op string, args targetArgs, result any) error {
	err := t.client.Call(ctx, op, args, result)
	if err == nil {
		return nil
	}
	var callErr *remote.CallError
	if errors.As(err, &callErr) {
		var w wireError
		if jerr := json.Unmarshal(callErr.Payload, &w); jerr != nil {
			return t.sshFailed(fmt.Errorf("%w: error ilegible de %s: %v", remote.ErrProtocol, op, jerr))
		}
		return decodeWireError(&w)
	}
	if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
		return err
	}
	return t.sshFailed(err)
}

// sshFailed es el error de una conexión cortada o que no sigue el protocolo.
func (t *remoteTarget) sshFailed(err error) error {
	msg := fmt.Sprintf("falló la conexión SSH con el target %s: %v", t.alias, err)
	if t.diagnostic != nil {
		if d := t.diagnostic(); d != "" {
			msg += "\n" + d
		}
	}
	return WrapError(CategoryGeneral, "target.ssh_failed", msg, err)
}

func (t *remoteTarget) Info() targetInfo { return t.info }
func (t *remoteTarget) TempDir() string  { return t.temp }

func (t *remoteTarget) Apply(ctx context.Context, p plan.Plan) error {
	var res applyResult
	if err := t.call(ctx, opApply, targetArgs{Plan: &p}, &res); err != nil {
		return err
	}
	if observe := local.ClonedBranchObserver(ctx); observe != nil {
		for repo, branch := range res.Branches {
			observe(repo, branch)
		}
	}
	return nil
}

func (t *remoteTarget) ApplyRetained(ctx context.Context, p plan.Plan, workspace string) (retainedPlan, error) {
	var res applyResult
	if err := t.call(ctx, opApplyRetained, targetArgs{Plan: &p, Workspace: workspace}, &res); err != nil {
		return nil, err
	}
	if observe := local.ClonedBranchObserver(ctx); observe != nil {
		for repo, branch := range res.Branches {
			observe(repo, branch)
		}
	}
	return &remoteRetained{t: t, id: res.Retained}, nil
}

// remoteRetained es un plan retenido en el servidor del target.
type remoteRetained struct {
	t      *remoteTarget
	id     uint64
	mu     sync.Mutex
	closed bool
}

func (r *remoteRetained) take() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return local.ErrRetainedClosed
	}
	r.closed = true
	return nil
}

// Confirm termina cuando llega el acuse del servidor. Si no llega, el
// error es target.ssh_failed y el servidor pudo haber confirmado o no.
func (r *remoteRetained) Confirm() error {
	if err := r.take(); err != nil {
		return err
	}
	return r.t.call(context.Background(), opConfirm, targetArgs{Retained: r.id}, nil)
}

// Revert pide al servidor que revierta. Los fallos de la reversión llegan
// con su ruta y se informan con la causa del host.
func (r *remoteRetained) Revert(cause error) error {
	if err := r.take(); err != nil {
		return err
	}
	err := r.t.call(context.Background(), opRevert, targetArgs{Retained: r.id}, nil)
	var rb *local.RollbackError
	if errors.As(err, &rb) {
		return &local.RollbackError{Cause: cause, Failures: rb.Failures}
	}
	return err
}

func (t *remoteTarget) DockerCheck(ctx context.Context) error {
	return t.call(ctx, opDockerCheck, targetArgs{}, nil)
}

func (t *remoteTarget) DockerCheckCompose(ctx context.Context) error {
	return t.call(ctx, opDockerCheckCompose, targetArgs{}, nil)
}

func (t *remoteTarget) GitCheck(ctx context.Context) error {
	return t.call(ctx, opGitCheck, targetArgs{}, nil)
}

func (t *remoteTarget) DockerInspectImageID(ctx context.Context, imageRef string) (string, error) {
	var id string
	err := t.call(ctx, opDockerInspectImageID, targetArgs{Image: imageRef}, &id)
	return id, err
}

func (t *remoteTarget) DockerImageDetails(ctx context.Context, imageRef string) (local.ImageInfo, error) {
	var info local.ImageInfo
	err := t.call(ctx, opDockerImageDetails, targetArgs{Image: imageRef}, &info)
	return info, err
}

func (t *remoteTarget) DockerReadImageFile(ctx context.Context, imageRef, file string) ([]byte, error) {
	var data []byte
	err := t.call(ctx, opDockerReadImageFile, targetArgs{Image: imageRef, File: file}, &data)
	return data, err
}

func (t *remoteTarget) DockerFindContainers(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
	var out []local.ContainerInfo
	err := t.call(ctx, opDockerFindContainers, targetArgs{Labels: labels}, &out)
	return out, err
}

func (t *remoteTarget) DockerExec(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
	var out string
	err := t.call(ctx, opDockerExec, targetArgs{Container: container, User: user, WorkDir: workDir, Env: env, Args: args}, &out)
	return out, err
}

// release devuelve la función que suelta el candado id del servidor. Si la
// conexión ya se cortó, el servidor lo soltó al terminar.
func (t *remoteTarget) release(id uint64) func() {
	return func() { _ = t.call(context.Background(), opUnlock, targetArgs{Lock: id}, nil) }
}

func (t *remoteTarget) LockWorkspace(project string) (func(), error) {
	var id uint64
	if err := t.call(context.Background(), opLockWorkspace, targetArgs{Project: project}, &id); err != nil {
		return nil, err
	}
	return t.release(id), nil
}

func (t *remoteTarget) LockShared(ctx context.Context, rootDir, name string) (func(), error) {
	var id uint64
	if err := t.call(ctx, opLockShared, targetArgs{Root: rootDir, Name: name}, &id); err != nil {
		return nil, err
	}
	return t.release(id), nil
}

func (t *remoteTarget) Stat(path string) (pathStat, error) {
	var st pathStat
	err := t.call(context.Background(), opStat, targetArgs{Path: path}, &st)
	return st, err
}

func (t *remoteTarget) CheckWorkspacePaths(rootDir string, wsID catalog.ID) error {
	return t.call(context.Background(), opCheckWorkspacePaths, targetArgs{Root: rootDir, Workspace: wsID.String()}, nil)
}

func (t *remoteTarget) ObserveTarget(rootDir, workspaceDir string) (workspace.TargetObservation, error) {
	var obs workspace.TargetObservation
	err := t.call(context.Background(), opObserveTarget, targetArgs{Root: rootDir, Dir: workspaceDir}, &obs)
	return obs, err
}

func (t *remoteTarget) ObserveForOpen(rootDir, workspaceDir string, repos []string) (workspace.OpenObservation, error) {
	var obs workspace.OpenObservation
	err := t.call(context.Background(), opObserveForOpen, targetArgs{Root: rootDir, Dir: workspaceDir, Repos: repos}, &obs)
	return obs, err
}

func (t *remoteTarget) ObserveProfile(rootDir string) (workspace.Tree, error) {
	var tree workspace.Tree
	err := t.call(context.Background(), opObserveProfile, targetArgs{Root: rootDir}, &tree)
	return tree, err
}

func (t *remoteTarget) ObserveImportedDir(rootDir string, wsID catalog.ID) (workspace.ImportedDirState, error) {
	var st workspace.ImportedDirState
	err := t.call(context.Background(), opObserveImportedDir, targetArgs{Root: rootDir, Workspace: wsID.String()}, &st)
	return st, err
}

func (t *remoteTarget) ObserveReposFormat(rootDir string, wsID catalog.ID) (workspace.WorkspaceReposFormat, error) {
	var f workspace.WorkspaceReposFormat
	err := t.call(context.Background(), opObserveReposFormat, targetArgs{Root: rootDir, Workspace: wsID.String()}, &f)
	return f, err
}

func (t *remoteTarget) CheckoutReadFile(rootDir string, wsID catalog.ID, repo, rel string) ([]byte, error) {
	var data []byte
	err := t.call(context.Background(), opCheckoutReadFile, targetArgs{Root: rootDir, Workspace: wsID.String(), Repo: repo, Path: rel}, &data)
	return data, err
}

func (t *remoteTarget) CheckoutCheckDir(rootDir string, wsID catalog.ID, repo, rel string) error {
	return t.call(context.Background(), opCheckoutCheckDir, targetArgs{Root: rootDir, Workspace: wsID.String(), Repo: repo, Path: rel}, nil)
}

func (t *remoteTarget) ExperienceDir(workspaceDir string) (string, error) {
	var dir string
	err := t.call(context.Background(), opExperienceDir, targetArgs{Dir: workspaceDir}, &dir)
	return dir, err
}

func (t *remoteTarget) ReadExperienceRecord(workspaceDir string) ([]byte, error) {
	var data []byte
	err := t.call(context.Background(), opReadExperienceRecord, targetArgs{Dir: workspaceDir}, &data)
	return data, err
}

func (t *remoteTarget) MountMatches(source, want string) (bool, error) {
	var ok bool
	err := t.call(context.Background(), opMountMatches, targetArgs{Path: source, Want: want}, &ok)
	return ok, err
}

func (t *remoteTarget) DirIdentity(dir string) (string, bool, error) {
	var res dirIdentityResult
	err := t.call(context.Background(), opDirIdentity, targetArgs{Dir: dir}, &res)
	return res.DevIno, res.Known, err
}

func (t *remoteTarget) ObserveAgent(l agent.Layout, id string) (agent.Installation, error) {
	var inst agent.Installation
	err := t.call(context.Background(), opObserveAgent, targetArgs{Dir: l.Dir, ID: id}, &inst)
	return inst, err
}

func (t *remoteTarget) ObserveNode(l agent.Layout) (agent.Installation, error) {
	var inst agent.Installation
	err := t.call(context.Background(), opObserveNode, targetArgs{Dir: l.Dir}, &inst)
	return inst, err
}

func (t *remoteTarget) ReadVersionOutput(l agent.Layout, id string, n int) (string, error) {
	var out string
	err := t.call(context.Background(), opReadVersionOutput, targetArgs{Dir: l.Dir, ID: id, N: n}, &out)
	return out, err
}

func (t *remoteTarget) ReadNodeVersion(l agent.Layout, n int) (string, error) {
	var out string
	err := t.call(context.Background(), opReadNodeVersion, targetArgs{Dir: l.Dir, N: n}, &out)
	return out, err
}

func (t *remoteTarget) ObserveAgentAccounts(rootDir string, identity catalog.ID, agentID string) (agent.Accounts, error) {
	var out agent.Accounts
	err := t.call(context.Background(), opObserveAgentAccounts, targetArgs{Root: rootDir, Name: identity.String(), ID: agentID}, &out)
	return out, err
}

func (t *remoteTarget) ResolveCloneOrigins(repos []cloneRepo, rootDir string) (map[string]string, error) {
	var out map[string]string
	err := t.call(context.Background(), opResolveCloneOrigins, targetArgs{Clones: repos, Root: rootDir}, &out)
	return out, err
}

func (t *remoteTarget) ListWorktreeDirs(rootDir string, wsID catalog.ID) ([]worktreeDir, error) {
	var out []worktreeDir
	err := t.call(context.Background(), opListWorktreeDirs, targetArgs{Root: rootDir, Workspace: wsID.String()}, &out)
	return out, err
}

func (t *remoteTarget) ReadRootFormat(rootDir string) ([]byte, error) {
	var data *[]byte
	if err := t.call(context.Background(), opReadRootFormat, targetArgs{Root: rootDir}, &data); err != nil {
		return nil, err
	}
	if data == nil {
		return nil, nil
	}
	return *data, nil
}

func (t *remoteTarget) ListInbox(rootDir string, wsID catalog.ID) ([]inboxEntry, error) {
	var out []inboxEntry
	if err := t.call(context.Background(), opListInbox, targetArgs{Root: rootDir, Workspace: wsID.String()}, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []inboxEntry{}
	}
	return out, nil
}

func (t *remoteTarget) ReadInbox(ctx context.Context, rootDir string, wsID catalog.ID, entry inboxEntry, limit int) ([]byte, error) {
	var out []byte
	if err := t.call(ctx, opReadInbox, targetArgs{Root: rootDir, Workspace: wsID.String(), Inbox: []inboxEntry{entry}, N: limit}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (t *remoteTarget) RemoveInbox(rootDir string, wsID catalog.ID, entries []inboxEntry) ([]removeOutcome, error) {
	var out []removeOutcome
	if err := t.call(context.Background(), opRemoveInbox, targetArgs{Root: rootDir, Workspace: wsID.String(), Inbox: entries}, &out); err != nil {
		return nil, err
	}
	if len(out) != len(entries) {
		return nil, t.sshFailed(fmt.Errorf("%w: remove_inbox devolvió %d resultados para %d entradas", remote.ErrProtocol, len(out), len(entries)))
	}
	return out, nil
}

func (t *remoteTarget) ReviewWork(ctx context.Context, rootDir string, wsID catalog.ID, image string) (workspace.WorkReview, error) {
	var out workspace.WorkReview
	err := t.call(ctx, opReviewWork, targetArgs{Root: rootDir, Workspace: wsID.String(), Image: image}, &out)
	return out, err
}

func (t *remoteTarget) PrepareForward() (forwardDir, error) {
	var dir forwardDir
	err := t.call(context.Background(), opPrepareForward, targetArgs{}, &dir)
	return dir, err
}

func (t *remoteTarget) WaitForwardSocket(ctx context.Context, socket string) error {
	return t.call(ctx, opWaitForwardSocket, targetArgs{Path: socket}, nil)
}

func (t *remoteTarget) RemoveForward(dir string) error {
	return t.call(context.Background(), opRemoveForward, targetArgs{Dir: dir}, nil)
}

func (t *remoteTarget) PublishAgent(ctx context.Context, dir, name string) (func(), error) {
	var id uint64
	if err := t.call(ctx, opPublishAgent, targetArgs{Dir: dir, Name: name}, &id); err != nil {
		return nil, err
	}
	return t.release(id), nil
}

func (t *remoteTarget) ObserveKnownHosts(ctx context.Context, patterns []string) ([]local.KnownHostMatch, error) {
	var out []local.KnownHostMatch
	err := t.call(ctx, opObserveKnownHosts, targetArgs{Args: patterns}, &out)
	return out, err
}

// mapBootstrapError traduce un fallo del arranque de la conexión
// (remote.Connect) a su código.
func mapBootstrapError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := AsError(err); ok {
		return err
	}
	for _, c := range []struct {
		kind error
		code string
	}{
		{remote.ErrSSHFailed, "target.ssh_failed"},
		{remote.ErrArchUnsupported, "target.arch_unsupported"},
		{remote.ErrRootConflict, "target.root_conflict"},
		{remote.ErrBinaryMismatch, "target.binary_mismatch"},
	} {
		if errors.Is(err, c.kind) {
			return WrapError(CategoryGeneral, c.code, err.Error(), err)
		}
	}
	return WrapError(CategoryGeneral, "target.ssh_failed", err.Error(), err)
}

// preferTransport devuelve el primer target.ssh_failed de la cadena de err,
// empezando por err: un corte de la conexión durante una operación del
// target se informa como corte, no con el código de la operación que lo
// envolvió (por ejemplo, docker.error o workspace.observe_failed).
func preferTransport(err error) error {
	if found := findTransport(err); found != nil {
		return found
	}
	return err
}

func findTransport(err error) *Error {
	if err == nil {
		return nil
	}
	if e, ok := err.(*Error); ok && e.Code == "target.ssh_failed" {
		return e
	}
	switch u := err.(type) {
	case interface{ Unwrap() error }:
		return findTransport(u.Unwrap())
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			if found := findTransport(e); found != nil {
				return found
			}
		}
	}
	return nil
}
