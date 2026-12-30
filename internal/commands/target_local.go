package commands

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/identity"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Versión local del puerto del target (design.md decisiones 1 y 2): envuelve,
// en el mismo proceso, las funciones que tocan el disco, Docker y los
// candados de la máquina actual. Es el único archivo de los comandos del
// alcance donde `archtest` permite esos accesos, junto con las funciones de
// host que nombra el test.

// localTarget implementa targetPort en la máquina actual. Las funciones de
// Docker y el aplicador vienen de las dependencias inyectadas de cada comando,
// para que los tests sigan reemplazándolas.
type localTarget struct {
	info                targetInfo
	applier             planApplier
	dockerCheck         func(ctx context.Context) error
	dockerCheckCompose  func(ctx context.Context) error
	dockerInspectImage  func(ctx context.Context, imageRef string) (string, error)
	dockerImageDetails  func(ctx context.Context, imageRef string) (local.ImageInfo, error)
	dockerReadImageFile func(ctx context.Context, imageRef, file string) ([]byte, error)
	dockerFind          func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error)
	dockerExec          func(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error)
	dockerExecStream    func(ctx context.Context, container, user, workDir string, env map[string]string, stdout io.Writer, args ...string) error
	services            serviceDocker
	// openGitRelay abre el contenedor de Git de ReviewWork; nil es
	// local.OpenGitRelaySession.
	openGitRelay func(ctx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error)
	// readGitIdentity lee la identidad global de Git del relevo; nil es
	// local.ReadGlobalGitIdentity.
	readGitIdentity func(ctx context.Context) (local.GitRelayIdentity, error)
	// gitCheck comprueba git en la máquina; nil es local.GitCheckAvailable.
	gitCheck          func(ctx context.Context) error
	workspaceLockBase string
}

var _ targetPort = localTarget{}

// connectLocalTarget prepara el puerto local con el home del usuario: en la
// máquina actual es el mismo del host.
func connectLocalTarget(t localTarget) (targetPort, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, WrapError(CategoryGeneral, "config.paths_error",
			fmt.Sprintf("no se pudo determinar el directorio home: %v", err), err)
	}
	t.info.OS, t.info.Arch, t.info.Home = runtime.GOOS, runtime.GOARCH, home
	return t, nil
}

// connectTarget devuelve el puerto de resolved, ya clasificado, y lo expande
// con el home del usuario del target. Hoy solo la máquina actual tiene puerto.
func connectTarget(resolved target.Resolved, t localTarget) (targetPort, target.Resolved, error) {
	port, err := connectLocalTarget(t)
	if err != nil {
		return nil, resolved, err
	}
	resolved = resolved.Expand(port.Info().Home)
	if err := checkRootFormat(port, resolved.RootDir); err != nil {
		return nil, resolved, err
	}
	return port, resolved, nil
}

// openWorkspaceInbox abre inbox/ del workspace por el recorrido anclado;
// sin la carpeta, nil sin error.
func openWorkspaceInbox(rootDir string, wsID catalog.ID) (*local.Inbox, error) {
	in, err := local.OpenInbox(rootDir, "workspaces/"+wsID.String())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, WrapError(CategoryGeneral, "inbox.failed", fmt.Sprintf("no se pudo abrir inbox/ de %s: %v", wsID, err), err)
	}
	return in, nil
}

func (t localTarget) ListInbox(rootDir string, wsID catalog.ID) ([]inboxEntry, error) {
	in, err := openWorkspaceInbox(rootDir, wsID)
	if err != nil || in == nil {
		return []inboxEntry{}, err
	}
	defer in.Close()
	entries, err := in.Entries()
	if err != nil {
		return nil, WrapError(CategoryGeneral, "inbox.failed", fmt.Sprintf("no se pudo leer inbox/ de %s: %v", wsID, err), err)
	}
	out := make([]inboxEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, inboxEntry{Name: e.Name, Size: e.Size, ModTime: e.ModTime, Dev: e.ID.Dev, Ino: e.ID.Ino})
	}
	return out, nil
}

func (t localTarget) ReadInbox(ctx context.Context, rootDir string, wsID catalog.ID, entry inboxEntry, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	changed := func(cause error) error {
		return WrapError(CategoryGeneral, "inbox.changed", interaction.DisplayPath(entry.Name)+" cambió desde que se listó inbox/", cause)
	}
	in, err := openWorkspaceInbox(rootDir, wsID)
	if err != nil {
		return nil, err
	}
	if in == nil {
		return nil, changed(local.ErrInboxChanged)
	}
	defer in.Close()
	data, err := in.Read(local.InboxEntry{Name: entry.Name, Size: entry.Size, ModTime: entry.ModTime,
		ID: local.InboxEntryID{Dev: entry.Dev, Ino: entry.Ino}}, int64(limit))
	switch {
	case errors.Is(err, local.ErrInboxChanged):
		return nil, changed(err)
	case err != nil:
		return nil, WrapError(CategoryGeneral, "inbox.failed", fmt.Sprintf("no se pudo leer %s de inbox/ de %s: %v", interaction.DisplayPath(entry.Name), wsID, err), err)
	}
	return data, nil
}

func (t localTarget) RemoveInbox(rootDir string, wsID catalog.ID, entries []inboxEntry) ([]removeOutcome, error) {
	in, err := openWorkspaceInbox(rootDir, wsID)
	if err != nil {
		return nil, err
	}
	if in != nil {
		defer in.Close()
	}
	out := make([]removeOutcome, 0, len(entries))
	for _, e := range entries {
		o := removeOutcome{Name: e.Name, Status: removeSkipped}
		if in != nil {
			removed, err := in.Remove(e.Name, local.InboxEntryID{Dev: e.Dev, Ino: e.Ino})
			switch {
			case err != nil:
				o.Status, o.Reason = removeFailed, err.Error()
			case removed:
				o.Status = removeRemoved
			}
		}
		out = append(out, o)
	}
	return out, nil
}

func (t localTarget) ReadRootFormat(rootDir string) ([]byte, error) {
	f, err := os.Open(target.RootFormatPath(rootDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, target.MaxRootFormatSize+1))
	if err != nil {
		return nil, err
	}
	if data == nil {
		data = []byte{}
	}
	return data, nil
}

func (d openDeps) localTarget() localTarget {
	return localTarget{
		info:                targetInfo{UID: d.ownerUID, GID: d.ownerGID},
		applier:             d.targetApplier,
		dockerCheck:         d.dockerCheck,
		dockerCheckCompose:  d.dockerCheckCompose,
		dockerInspectImage:  d.dockerInspectImage,
		dockerImageDetails:  d.dockerImageDetails,
		dockerReadImageFile: d.dockerReadImageFile,
		dockerFind:          d.dockerFindContainers,
		dockerExec:          d.dockerExec,
		dockerExecStream:    d.dockerExecStream,
		services:            d.services,
		openGitRelay:        d.openGitRelay,
		readGitIdentity:     d.readGlobalGitIdentity,
		workspaceLockBase:   d.workspaceLockBase,
	}
}

// port devuelve el puerto del target del comando en curso: el que conectó el
// comando o, si todavía no conectó ninguno (las lanes), el local.
func (d openDeps) port() targetPort {
	if d.target != nil {
		return d.target
	}
	return d.localTarget()
}

func (d agentDeps) localTarget() localTarget {
	return localTarget{
		info:                targetInfo{UID: d.ownerUID, GID: d.ownerGID},
		applier:             d.applier,
		dockerCheck:         d.dockerCheck,
		dockerInspectImage:  d.dockerInspectImage,
		dockerImageDetails:  d.dockerImageDetails,
		dockerReadImageFile: d.dockerReadImageFile,
		workspaceLockBase:   d.lockBase,
	}
}

func (d miseImportDeps) localTarget() localTarget {
	return localTarget{
		info:              targetInfo{UID: d.ownerUID, GID: os.Getgid()},
		applier:           d.applier,
		workspaceLockBase: defaultWorkspaceLockBase(),
	}
}

func defaultWorkspaceLockBase() string {
	if lockBaseOverride != "" {
		return lockBaseOverride
	}
	return filepath.Join("/tmp", fmt.Sprintf("yoby-%d", os.Getuid()))
}

// lockBaseOverride solo lo fija el binario de los tests de punta a punta
// (lockbase_yobytest.go); en el binario normal queda vacío.
var lockBaseOverride string

func defaultOpenDeps() openDeps {
	exec := local.NewExecutor()
	return openDeps{
		targetApplier:         exec,
		hostApplier:           exec,
		hasInteractiveTTY:     local.HasInteractiveTerminal,
		detectTerminals:       local.DetectTerminals,
		dockerCheck:           local.DockerCheckAvailable,
		dockerCheckCompose:    local.DockerCheckCompose,
		dockerInspectImage:    local.DockerInspectImageID,
		dockerImageDetails:    local.DockerInspectImage,
		dockerReadImageFile:   local.DockerReadImageFile,
		dockerFindContainers:  local.DockerFindContainersByLabels,
		dockerExec:            local.DockerExec,
		dockerExecStream:      local.DockerExecStream,
		services:              defaultServiceDocker(),
		readGlobalGitIdentity: local.ReadGlobalGitIdentity,
		readHostGitIdentity:   local.ReadHostGitIdentity,
		terminalEnv: func() workspace.TerminalEnv {
			return workspace.ParseTerminalEnv(os.Getenv("TERM"), os.Getenv("COLORTERM"))
		},
		openGitRelay:        local.OpenGitRelaySession,
		gitListWorktrees:    local.GitListWorktrees,
		gitResolveCommit:    local.GitResolveCommit,
		gitLookupRef:        local.GitLookupRef,
		gitInspectStatus:    local.GitInspectWorktreeStatus,
		gitInspectPaths:     local.GitInspectWorktreeGitPaths,
		gitWorktreeMissing:  local.GitWorktreeCheckoutMissing,
		agentIsReady:        local.AgentIsReady,
		executable:          os.Executable,
		ownerUID:            os.Getuid(),
		ownerGID:            os.Getgid(),
		publishedImage:      experience.PublishedImage,
		workspaceLockBase:   defaultWorkspaceLockBase(),
		readyWaitTimeout:    65 * time.Second,
		readyPollInterval:   200 * time.Millisecond,
		sessionStopTimeout:  5 * time.Second,
		sessionPollInterval: 50 * time.Millisecond,
		hostState:           defaultHostState(),
		windows:             hyprlandWindows,
		controlRunning: func(ws string) (bool, error) {
			return local.ControlRunning(local.DefaultControlBase(os.Getuid()), os.Getuid(), ws)
		},
		liveSocket: local.LiveSocket,
		kittyTabs:  kittyTabsOf,
		dataDir:    config.DefaultDataDir,
	}
}

// hyprlandWindows lista las ventanas de Hyprland (ADR-0041).
func hyprlandWindows(ctx context.Context) ([]terminal.Window, error) {
	found, err := desktop.Windows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]terminal.Window, 0, len(found))
	for _, w := range found {
		out = append(out, terminal.Window{Address: w.Address, Class: w.Class, Title: w.Title, FocusHistoryID: w.FocusHistoryID, PID: w.PID})
	}
	return out, nil
}

func defaultAgentDeps() agentDeps {
	return agentDeps{
		applier:             local.NewExecutor(),
		dockerCheck:         local.DockerCheckAvailable,
		dockerInspectImage:  local.DockerInspectImageID,
		dockerImageDetails:  local.DockerInspectImage,
		dockerReadImageFile: local.DockerReadImageFile,
		ownerUID:            os.Getuid(),
		ownerGID:            os.Getgid(),
		publishedImage:      experience.PublishedImage,
	}
}

func defaultMiseImportDeps() miseImportDeps {
	return miseImportDeps{applier: local.NewExecutor(), ownerUID: os.Getuid()}
}

func (t localTarget) Info() targetInfo { return t.info }
func (t localTarget) TempDir() string  { return os.TempDir() }

func (t localTarget) Apply(ctx context.Context, p plan.Plan) error { return t.applier.Apply(ctx, p) }

func (t localTarget) Close() error { return nil }

// forwardSocketTimeout es cuánto espera el target al socket reenviado.
var forwardSocketTimeout = 15 * time.Second

func (t localTarget) forwardBase() string {
	if t.workspaceLockBase != "" {
		return t.workspaceLockBase
	}
	return defaultWorkspaceLockBase()
}

func (t localTarget) PrepareForward() (forwardDir, error) {
	base := t.forwardBase()
	uid := os.Getuid()
	parent := filepath.Join(base, "fwd")
	for _, d := range []string{base, parent} {
		if err := ensureOwnedPrivateDir(d, uid); err != nil {
			return forwardDir{}, err
		}
	}
	dir := filepath.Join(parent, randomSuffix()[:8])
	if err := os.Mkdir(dir, 0o700); err != nil {
		return forwardDir{}, fmt.Errorf("no se pudo crear la carpeta de reenvío %s: %w", dir, err)
	}
	socket := filepath.Join(dir, identity.AgentLinkName)
	configPath, content, env := identity.TargetSSHConfig(dir, socket, t.info.Home)
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return forwardDir{}, fmt.Errorf("no se pudo escribir el config SSH del clonado %s: %w", configPath, err)
	}
	return forwardDir{Dir: dir, Socket: socket, ConfigPath: configPath, GitEnv: env}, nil
}

func (t localTarget) WaitForwardSocket(ctx context.Context, socket string) error {
	deadline := time.NewTimer(forwardSocketTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if info, err := os.Lstat(socket); err == nil && info.Mode()&os.ModeSocket != 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("el socket reenviado %s no apareció en %v", socket, forwardSocketTimeout)
		case <-tick.C:
		}
	}
}

func (t localTarget) RemoveForward(dir string) error {
	parent := filepath.Join(t.forwardBase(), "fwd")
	if filepath.Dir(filepath.Clean(dir)) != parent {
		return fmt.Errorf("%s no es una carpeta de reenvío de %s", dir, parent)
	}
	return os.RemoveAll(dir)
}

// publishedSocket es el nombre de la publicación de una ventana remota.
var publishedSocket = regexp.MustCompile(`^agent-[0-9a-f]{6}\.sock$`)

func (t localTarget) PublishAgent(ctx context.Context, dir, name string) (func(), error) {
	if !publishedSocket.MatchString(name) {
		return nil, fmt.Errorf("nombre de publicación inválido: %q", name)
	}
	socket := filepath.Join(dir, name)
	if err := t.WaitForwardSocket(ctx, socket); err != nil {
		return nil, err
	}
	apply := func(ctx context.Context, p plan.Plan) error {
		release, err := t.LockShared(ctx, dir, agentLockName)
		if err != nil {
			return err
		}
		defer release()
		return t.applier.Apply(ctx, p)
	}
	retire := func() {
		p := linkPlan(dir, "", name)
		p.Add(plan.RemoveStep{Path: socket})
		_ = apply(context.Background(), p)
	}
	if err := apply(ctx, linkPlan(dir, name, "")); err != nil {
		retire()
		return nil, err
	}
	return retire, nil
}

func (t localTarget) ObserveKnownHosts(ctx context.Context, patterns []string) ([]local.KnownHostMatch, error) {
	return local.KnownHosts(ctx, t.info.Home, patterns)
}

// retainingApplier es un aplicador que puede dejar el plan abierto, como
// local.Executor.
type retainingApplier interface {
	ApplyRetained(ctx context.Context, p plan.Plan) (*local.Retained, error)
}

func (t localTarget) ApplyRetained(ctx context.Context, p plan.Plan, _ string) (retainedPlan, error) {
	if ra, ok := t.applier.(retainingApplier); ok {
		r, err := ra.ApplyRetained(ctx, p)
		if err != nil {
			return nil, err
		}
		return r, nil
	}
	// Un aplicador sin retención (los de prueba) aplica de una vez.
	if err := t.applier.Apply(ctx, p); err != nil {
		return nil, err
	}
	return &appliedPlan{}, nil
}

// appliedPlan es el plan ya cerrado de un aplicador sin retención.
type appliedPlan struct{ closed bool }

func (a *appliedPlan) Confirm() error { return a.close() }

func (a *appliedPlan) Revert(error) error { return a.close() }

func (a *appliedPlan) close() error {
	if a.closed {
		return local.ErrRetainedClosed
	}
	a.closed = true
	return nil
}

func (t localTarget) DockerCheck(ctx context.Context) error        { return t.dockerCheck(ctx) }
func (t localTarget) DockerCheckCompose(ctx context.Context) error { return t.dockerCheckCompose(ctx) }
func (t localTarget) GitCheck(ctx context.Context) error {
	if t.gitCheck != nil {
		return t.gitCheck(ctx)
	}
	return local.GitCheckAvailable(ctx)
}
func (t localTarget) DockerInspectImageID(ctx context.Context, imageRef string) (string, error) {
	return t.dockerInspectImage(ctx, imageRef)
}
func (t localTarget) DockerImageDetails(ctx context.Context, imageRef string) (local.ImageInfo, error) {
	return t.dockerImageDetails(ctx, imageRef)
}
func (t localTarget) DockerReadImageFile(ctx context.Context, imageRef, file string) ([]byte, error) {
	return t.dockerReadImageFile(ctx, imageRef, file)
}
func (t localTarget) DockerFindContainers(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
	return t.dockerFind(ctx, labels)
}

// DockerExec es nil-seguro: sin ejecutor inyectado devuelve errNoDockerExec,
// para que quien lo usa como comprobación opcional pueda omitirla.
func (t localTarget) DockerExec(ctx context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
	if t.dockerExec == nil {
		return "", errNoDockerExec
	}
	return t.dockerExec(ctx, container, user, workDir, env, args...)
}

// errNoDockerExec indica que el puerto no tiene `docker exec` (tests que no lo
// inyectan): la comprobación que lo usa se omite, como antes.
var errNoDockerExec = errors.New("docker exec no disponible")

func (t localTarget) LockWorkspace(project string) (func(), error) {
	f, err := acquireWorkspaceLock(t.workspaceLockBase, project, os.Getuid())
	if err != nil {
		return nil, err
	}
	return func() { releaseWorkspaceLock(f) }, nil
}

func (t localTarget) LockShared(ctx context.Context, rootDir, name string) (func(), error) {
	base := t.workspaceLockBase
	if base == "" {
		base = defaultWorkspaceLockBase()
	}
	f, err := acquireSharedLock(ctx, base, rootDir, name, os.Getuid())
	if err != nil {
		return nil, err
	}
	return func() { releaseWorkspaceLock(f) }, nil
}

func (t localTarget) Stat(path string) (pathStat, error) {
	info, err := os.Stat(path)
	if err != nil {
		return pathStat{}, err
	}
	return pathStat{IsDir: info.IsDir(), Perm: info.Mode().Perm()}, nil
}

func (t localTarget) CheckWorkspacePaths(rootDir string, wsID catalog.ID) error {
	return workspace.CheckWorkspacePaths(rootDir, wsID)
}
func (t localTarget) ObserveTarget(rootDir, workspaceDir string) (workspace.TargetObservation, error) {
	return workspace.ObserveTarget(rootDir, workspaceDir)
}
func (t localTarget) ObserveForOpen(rootDir, workspaceDir string, repos []string) (workspace.OpenObservation, error) {
	return workspace.ObserveForOpenRepos(rootDir, workspaceDir, repos)
}
func (t localTarget) ObserveProfile(rootDir string) (workspace.Tree, error) {
	return workspace.ObserveTree(workspace.ProfileDir(rootDir), nil)
}
func (t localTarget) ObserveImportedDir(rootDir string, wsID catalog.ID) (workspace.ImportedDirState, error) {
	return workspace.ObserveImportedDir(rootDir, wsID)
}
func (t localTarget) ObserveReposFormat(rootDir string, wsID catalog.ID) (workspace.WorkspaceReposFormat, error) {
	return workspace.ObserveWorkspaceReposFormat(rootDir, wsID)
}
func (t localTarget) CheckoutReadFile(rootDir string, wsID catalog.ID, repo, rel string) ([]byte, error) {
	return workspace.WorkspaceCheckout(rootDir, wsID, repo).ReadFile(rel)
}
func (t localTarget) CheckoutCheckDir(rootDir string, wsID catalog.ID, repo, rel string) error {
	return workspace.WorkspaceCheckout(rootDir, wsID, repo).CheckDir(rel)
}

func (t localTarget) ObserveAgent(l agent.Layout, id string) (agent.Installation, error) {
	return agent.ObserveAgent(l, id)
}
func (t localTarget) ObserveNode(l agent.Layout) (agent.Installation, error) {
	return agent.ObserveNode(l)
}
func (t localTarget) ReadVersionOutput(l agent.Layout, id string, n int) (string, error) {
	return agent.ReadVersionOutput(l, id, n)
}
func (t localTarget) ReadNodeVersion(l agent.Layout, n int) (string, error) {
	return agent.ReadNodeVersion(l, n)
}

// ObserveAgentAccounts convierte lo observado a los tipos del núcleo. Un
// archivo cuyo nombre no puede ser el de una cuenta no lo escribió yoby.
func (t localTarget) ObserveAgentAccounts(rootDir string, identity catalog.ID, agentID string) (agent.Accounts, error) {
	obs, err := local.ObserveAgentAccounts(rootDir, identity.String(), agentID)
	if err != nil {
		return agent.Accounts{}, err
	}
	out := agent.Accounts{Session: agent.Session{State: agent.SessionState(obs.Session.State), Print: obs.Session.Print}}
	for _, a := range obs.Accounts {
		name, err := catalog.ParseID(a.Name)
		if err != nil {
			continue
		}
		out.Stored = append(out.Stored, agent.StoredAccount{Name: name, Print: a.Print, Damaged: a.Damaged})
	}
	return out, nil
}

// ExperienceDir resuelve .yoby/ del workspace: "" si falta; si existe, tiene
// que ser una carpeta real dentro del workspace.
func (t localTarget) ExperienceDir(dir string) (string, error) {
	metaDir := filepath.Join(dir, ".yoby")
	if _, err := os.Lstat(metaDir); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	meta, err := filepath.EvalSymlinks(metaDir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(meta)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, meta)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || !info.IsDir() {
		return "", fmt.Errorf("%s debe ser una carpeta dentro del workspace", metaDir)
	}
	return meta, nil
}

func (t localTarget) ReadExperienceRecord(dir string) ([]byte, error) {
	return t.readMeta(dir, "experience.json")
}

func (t localTarget) readMeta(dir, name string) ([]byte, error) {
	meta, err := t.ExperienceDir(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errExperienceManagementDir, err)
	}
	if meta == "" {
		return nil, nil
	}
	path := filepath.Join(meta, name)
	file, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !file.Mode().IsRegular() {
		return nil, fmt.Errorf("%s no es un archivo regular", path)
	}
	return os.ReadFile(path)
}

// MountMatches compara la fuente de un montaje con want por su ruta real. El
// usuario puede haber borrado la carpeta después de crear el contenedor: si
// falta, se acepta solo el mismo origen literal. En la máquina actual no
// falla.
func (t localTarget) MountMatches(source, want string) (bool, error) {
	return mountMatches(source, want), nil
}

func mountMatches(source, want string) bool {
	wantReal, wantErr := filepath.EvalSymlinks(want)
	sourceReal, sourceErr := filepath.EvalSymlinks(source)
	if wantErr == nil && sourceErr == nil {
		return sourceReal == wantReal
	}
	_, statErr := os.Lstat(want)
	return errors.Is(wantErr, os.ErrNotExist) && errors.Is(sourceErr, os.ErrNotExist) &&
		errors.Is(statErr, os.ErrNotExist) && filepath.Clean(source) == filepath.Clean(want)
}

// DirIdentity devuelve el `dev:ino` de dir. Si dir no existe o no es una
// carpeta, devuelve un error; known es false si el sistema no lo informa.
func (t localTarget) DirIdentity(dir string) (string, bool, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", false, err
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("%s no es una carpeta", dir)
	}
	id, ok := fileDevIno(info)
	return id, ok, nil
}

func (t localTarget) ResolveCloneOrigins(repos []cloneRepo, rootDir string) (map[string]string, error) {
	return resolveCloneOriginsWith(repos, rootDir, os.Getwd, local.RealPathNearest)
}

// resolveCloneOrigins resuelve los orígenes en la máquina actual: un local
// relativo, contra la carpeta actual (lanes).
func resolveCloneOrigins(repos []catalog.Repository, clone func(name string) bool, rootDir string) (map[string]string, error) {
	return resolveCloneOriginsWith(clonesOf(repos, clone), rootDir, os.Getwd, local.RealPathNearest)
}

// readWorkspaceExperience lee el registro de la experiencia en la máquina actual.
func readWorkspaceExperience(dir string, id catalog.ID) (experience.Record, error) {
	return readStoredExperience(localTarget{}, dir, id)
}

// fileDevIno devuelve el `dev:ino` de info, si el sistema lo informa.
func fileDevIno(info os.FileInfo) (string, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), true
}

func workspaceLockPath(targetID, wsID string, uid int) (lockPath string, fallbackBaseDir string) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		locksDir := filepath.Join(filepath.Clean(xdg), "yoby", "locks")
		return filepath.Join(locksDir, fmt.Sprintf("%s-%s.lock", targetID, wsID)), ""
	}
	baseDir := filepath.Join(os.TempDir(), fmt.Sprintf("yoby-%d", uid))
	locksDir := filepath.Join(baseDir, "locks")
	return filepath.Join(locksDir, fmt.Sprintf("%s-%s.lock", targetID, wsID)), baseDir
}

// ensureOwnedPrivateDir verifica con Lstat que dir sea un directorio real (no un enlace),
// propiedad de uid y con permisos exactos 0700; si no existe, lo crea con 0700.
func ensureOwnedPrivateDir(dir string, uid int) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return WrapError(CategoryGeneral, "workspace.lock_failed",
				fmt.Sprintf("no se pudo inspeccionar el directorio de locks %s: %v", dir, err), err)
		}
		if mkErr := os.Mkdir(dir, 0o700); mkErr != nil {
			if !errors.Is(mkErr, os.ErrExist) {
				return WrapError(CategoryGeneral, "workspace.lock_failed",
					fmt.Sprintf("no se pudo crear el directorio de locks %s: %v", dir, mkErr), mkErr)
			}
			// Otra ejecución lo creó en paralelo: validar lo que quedó en disco.
			info, err = os.Lstat(dir)
			if err != nil {
				return WrapError(CategoryGeneral, "workspace.lock_failed",
					fmt.Sprintf("no se pudo inspeccionar el directorio de locks %s: %v", dir, err), err)
			}
		} else {
			return nil
		}
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("el directorio de respaldo de locks %s no puede ser un enlace simbólico", dir))
	}
	if !info.IsDir() {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("la ruta de respaldo de locks %s no es un directorio", dir))
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != uid {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("el directorio de respaldo de locks %s no pertenece al usuario actual (UID %d)", dir, uid))
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		return NewError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("el directorio de respaldo de locks %s tiene permisos %04o (debe ser 0700)", dir, perm))
	}
	return nil
}

// releaseWorkspaceLock suelta el candado que tomó acquireWorkspaceLock y
// cierra su archivo.
func releaseWorkspaceLock(lockFile *os.File) {
	if lockFile == nil {
		return
	}
	_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
	_ = lockFile.Close()
}

// sharedLockPath es el candado name de la raíz rootDir (expandida y limpia)
// bajo <base>/locks/: el perfil sincronizado y los agentes instalados
// (design.md decisión 8). No depende de XDG_RUNTIME_DIR ni de TMPDIR.
func sharedLockPath(baseDir, rootDir, name string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(rootDir)))
	return filepath.Join(baseDir, "locks", fmt.Sprintf("%s-%s.lock", name, hex.EncodeToString(sum[:8])))
}

// acquireSharedLock toma el candado name de rootDir esperando a que otro
// proceso lo suelte. Si ctx termina mientras espera, devuelve su error.
func acquireSharedLock(ctx context.Context, baseDir, rootDir, name string, uid int) (*os.File, error) {
	if err := ensureOwnedPrivateDir(baseDir, uid); err != nil {
		return nil, err
	}
	if err := ensureOwnedPrivateDir(filepath.Join(baseDir, "locks"), uid); err != nil {
		return nil, err
	}
	lockPath := sharedLockPath(baseDir, rootDir, name)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo abrir el lock %s: %v", lockPath, err), err)
	}
	// flock no se puede interrumpir: se reintenta sin bloquear hasta que
	// se libera o termina ctx.
	delay := 10 * time.Millisecond
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
				fmt.Sprintf("no se pudo tomar el lock %s: %v", lockPath, err), err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		if delay < 200*time.Millisecond {
			delay *= 2
		}
	}
}

func acquireWorkspaceLock(baseDir, project string, uid int) (*os.File, error) {
	if err := ensureOwnedPrivateDir(baseDir, uid); err != nil {
		return nil, err
	}
	dir := filepath.Join(baseDir, "locks")
	if err := ensureOwnedPrivateDir(dir, uid); err != nil {
		return nil, err
	}
	return acquireFlock(filepath.Join(dir, project+".lock"), project, false)
}

// acquireLockFile toma el lock exclusivo <target>-<name>.lock. Sin wait falla
// con workspace.busy si otro proceso lo tiene; con wait, espera a que lo suelte.
func acquireLockFile(targetID, name string, uid int, wait bool) (*os.File, error) {
	lockPath, fallbackBaseDir := workspaceLockPath(targetID, name, uid)
	locksDir := filepath.Dir(lockPath)
	if fallbackBaseDir != "" {
		if err := ensureOwnedPrivateDir(fallbackBaseDir, uid); err != nil {
			return nil, err
		}
		if err := ensureOwnedPrivateDir(locksDir, uid); err != nil {
			return nil, err
		}
	} else {
		if err := os.MkdirAll(locksDir, 0o700); err != nil {
			return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
				fmt.Sprintf("no se pudo crear el directorio de locks %s: %v", locksDir, err), err)
		}
	}
	return acquireFlock(lockPath, name, wait)
}

func acquireFlock(lockPath, name string, wait bool) (*os.File, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo abrir el lock %s: %v", lockPath, err), err)
	}
	how := syscall.LOCK_EX | syscall.LOCK_NB
	if wait {
		how = syscall.LOCK_EX
	}
	err = syscall.Flock(int(f.Fd()), how)
	// La espera puede cortarla una señal del runtime de Go.
	for wait && errors.Is(err, syscall.EINTR) {
		err = syscall.Flock(int(f.Fd()), how)
	}
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, NewError(CategoryGeneral, "workspace.busy",
				fmt.Sprintf("el workspace %q está ocupado por otra ejecución", name))
		}
		return nil, WrapError(CategoryGeneral, "workspace.lock_failed",
			fmt.Sprintf("no se pudo tomar el lock %s: %v", lockPath, err), err)
	}
	return f, nil
}

// kittyTabsOf lee los tabs de una ventana de kitty por su socket (ADR-0045).
func kittyTabsOf(ctx context.Context, binary, socket string) ([]terminal.KittyTabInfo, error) {
	tabs, err := local.KittyTabs(ctx, binary, socket)
	if err != nil {
		return nil, err
	}
	out := make([]terminal.KittyTabInfo, len(tabs))
	for i, t := range tabs {
		out[i] = terminal.KittyTabInfo{Active: t.Active, Vars: t.Vars}
	}
	return out, nil
}
