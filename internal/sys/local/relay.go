package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yohanyflores/yoby/internal/sys/docker"
	"github.com/yohanyflores/yoby/internal/sys/git"
	"github.com/yohanyflores/yoby/internal/sys/gitrelay"
)

// GitRelayHiddenSubcommand es el subcomando interno oculto que arranca el
// servidor del relevo dentro del contenedor desechable (ADR-0021).
const GitRelayHiddenSubcommand = docker.RelayHiddenSubcommand

// GitRelayIdentity re-exporta la identidad global que se envía en el saludo del
// relevo Git.
type GitRelayIdentity = gitrelay.Identity

// GitRelaySessionOptions configura una sesión del relevo Git en contenedor
// desechable. Qué carpetas montar (`MountRepositories`, `MountLanes`,
// `MountWorktrees`) lo decide
// `internal/commands` con el observador anclado: `sys/local` no importa
// `internal/workspace` (ADR-0009).
type GitRelaySessionOptions struct {
	Image             string
	RootDir           string
	Workspace         string
	WorkspaceDir      string
	RepositoriesDir   string
	MountRepositories bool
	LanesDir          string
	MountLanes        bool
	WorktreesDir      string
	MountWorktrees    bool
	// ReadOnly monta las carpetas en solo lectura: la revisión de
	// `workspace delete` no puede escribir en ellas, ni siquiera por un
	// programa que configure el repositorio (ADR-0033). Las lanes no lo usan.
	ReadOnly bool
	UID      int
	GID      int
	Identity GitRelayIdentity
}

type relayProcessHandle interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Stderr() string
	Stop(grace time.Duration) error
	ClassifyFailure(ctx context.Context, cause error) error
}

type relayRuntime struct {
	executable   func() (string, error)
	getpid       func() int
	readPIDStart func(pid int) (string, error)
	readPIDNS    func() (string, error)
	listRelays   func(ctx context.Context, filter docker.RelayFilter) ([]docker.RelayContainerInfo, error)
	removeRelay  func(ctx context.Context, id string) error
	startRelay   func(ctx context.Context, opts docker.RelayRunOptions) (relayProcessHandle, error)
	probeDaemon  func(ctx context.Context) error
}

func defaultRelayRuntime() relayRuntime {
	return relayRuntime{
		executable:   os.Executable,
		getpid:       os.Getpid,
		readPIDStart: docker.ReadProcPIDStartTime,
		readPIDNS:    docker.ReadSelfPIDNamespace,
		listRelays:   docker.ListRelayContainers,
		removeRelay:  docker.RemoveRelayContainer,
		startRelay: func(ctx context.Context, opts docker.RelayRunOptions) (relayProcessHandle, error) {
			return docker.StartRelay(ctx, opts)
		},
		probeDaemon: docker.ProbeDaemonUnavailable,
	}
}

// ServeGitRelay ejecuta el servidor del relevo Git sobre in y out. Lo invoca el
// subcomando interno oculto dentro del contenedor desechable.
func ServeGitRelay(ctx context.Context, in io.Reader, out io.Writer) error {
	return gitrelay.Serve(ctx, in, out, gitrelay.ServerConfig{})
}

// DialGitRelay abre una GitRelaySession sobre tuberías in/out ya conectadas a
// un servidor de relevo (`ServeGitRelay`).
//
// En producción, las tuberías son el `ssh` de un relevo remoto, cuyo
// contenedor arrancó BridgeGitRelay en el target (ADR-0046). Los tests de
// `internal/commands` la usan además para correr el relevo en el proceso. En
// local, el relevo siempre se abre con OpenGitRelaySession, en un contenedor
// (ADR-0021).
func DialGitRelay(ctx context.Context, in io.Reader, out io.WriteCloser, identity GitRelayIdentity, mountPaths []string, extraClose func() error) (*GitRelaySession, error) {
	client, err := gitrelay.Dial(ctx, in, out, gitrelay.HelloConfig{
		Identity:   identity,
		MountPaths: mountPaths,
	}, extraClose)
	if err != nil {
		return nil, err
	}
	return &GitRelaySession{
		client:      client,
		probeDaemon: func(context.Context) error { return nil },
	}, nil
}

// GitRelaySession mantiene viva la sesión del relevo Git durante las fases de
// Git de un comando y la cierra limpiamente al terminar.
type GitRelaySession struct {
	client      *gitrelay.Client
	proc        relayProcessHandle
	probeDaemon func(context.Context) error

	closeOnce sync.Once
	closeErr  error
}

// WithContext devuelve un contexto con el ejecutor Git de esta sesión del relevo.
func (s *GitRelaySession) WithContext(ctx context.Context) context.Context {
	if s == nil || s.client == nil {
		return ctx
	}
	return git.WithRunner(ctx, s.client)
}

// Close cierra stdin del relevo para que mate a sus hijos, limpie su HOME en
// tmpfs y el contenedor con `--rm` termine. Es idempotente.
func (s *GitRelaySession) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		if s.client != nil {
			s.closeErr = s.client.Close()
		} else if s.proc != nil {
			s.closeErr = s.proc.Stop(5 * time.Second)
		}
	})
	return s.closeErr
}

// ClassifyError clasifica un fallo de relevo ocurrido durante la sesión:
// si el daemon de Docker dejó de responder devuelve un error que envuelve
// ErrDockerUnavailable (`docker.unavailable`); en caso contrario conserva
// ErrGitRelay.
func (s *GitRelaySession) ClassifyError(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, ErrDockerUnavailable) || ctx.Err() != nil {
		return err
	}
	if !errors.Is(err, ErrGitRelay) {
		return err
	}
	if s != nil && s.proc != nil {
		classified := s.proc.ClassifyFailure(ctx, err)
		if errors.Is(classified, ErrDockerUnavailable) || ctx.Err() != nil {
			return classified
		}
		if !errors.Is(classified, ErrGitRelay) {
			return fmt.Errorf("%w: %w", ErrGitRelay, classified)
		}
		return classified
	}
	probe := docker.ProbeDaemonUnavailable
	if s != nil && s.probeDaemon != nil {
		probe = s.probeDaemon
	}
	if probeErr := probe(ctx); probeErr != nil {
		if errors.Is(probeErr, ErrDockerUnavailable) {
			return fmt.Errorf("%w: %w", probeErr, err)
		}
		return probeErr
	}
	return err
}

// OpenGitRelaySession limpia relevos huérfanos de la misma raíz/workspace/espacio
// de PID, arranca el contenedor desechable del relevo y completa el saludo del
// protocolo. Distingue ErrDockerUnavailable (`docker.unavailable`) de ErrGitRelay.
func OpenGitRelaySession(ctx context.Context, opts GitRelaySessionOptions) (*GitRelaySession, error) {
	return openGitRelaySessionWithRuntime(ctx, opts, defaultRelayRuntime())
}

// CleanupOrphanGitRelays elimina los contenedores de relevo huérfanos de la
// misma raíz resuelta, el mismo workspace y el mismo espacio de PID cuyo PID
// propietario ya no existe o fue reutilizado por otro proceso.
func CleanupOrphanGitRelays(ctx context.Context, rootDir, workspace string) error {
	rt := defaultRelayRuntime()
	resolvedRoot := resolveStructurePathForRelay(rootDir)
	rootHash := docker.RelayRootHash(resolvedRoot)
	pidNS, err := rt.readPIDNS()
	if err != nil {
		return err
	}
	return cleanupOrphanRelays(ctx, rootHash, workspace, pidNS, rt)
}

func openGitRelaySessionWithRuntime(ctx context.Context, opts GitRelaySessionOptions, rt relayRuntime) (*GitRelaySession, error) {
	proc, mountPaths, err := startGitRelay(ctx, opts, rt)
	if err != nil {
		return nil, err
	}
	client, err := gitrelay.Dial(ctx, proc.Stdout(), proc.Stdin(), gitrelay.HelloConfig{
		Identity:   opts.Identity,
		MountPaths: mountPaths,
	}, func() error {
		return proc.Stop(5 * time.Second)
	})
	if err != nil {
		classified := proc.ClassifyFailure(ctx, err)
		if errors.Is(classified, ErrDockerUnavailable) || ctx.Err() != nil {
			return nil, classified
		}
		if !errors.Is(classified, ErrGitRelay) {
			return nil, fmt.Errorf("%w: %w", ErrGitRelay, classified)
		}
		return nil, classified
	}

	return &GitRelaySession{
		client:      client,
		proc:        proc,
		probeDaemon: rt.probeDaemon,
	}, nil
}

// BridgeGitRelay arranca el contenedor del relevo como OpenGitRelaySession,
// pero sin hablar con él: le pasa ready las rutas montadas y después copia in
// a su entrada y su salida a out, hasta que se cierran. Es el lado del target
// de un relevo remoto: el host habla el protocolo por SSH (ADR-0046).
// Cerrar in detiene el relevo.
func BridgeGitRelay(ctx context.Context, opts GitRelaySessionOptions, in io.Reader, out io.Writer, ready func(mountPaths []string) error) error {
	return bridgeGitRelayWithRuntime(ctx, opts, in, out, ready, defaultRelayRuntime())
}

func bridgeGitRelayWithRuntime(ctx context.Context, opts GitRelaySessionOptions, in io.Reader, out io.Writer, ready func(mountPaths []string) error, rt relayRuntime) error {
	proc, mountPaths, err := startGitRelay(ctx, opts, rt)
	if err != nil {
		return err
	}
	defer func() { _ = proc.Stop(5 * time.Second) }()
	if err := ready(mountPaths); err != nil {
		return err
	}
	// La entrada se cierra al terminar la del host: el relevo mata a sus
	// hijos y termina, y su salida llega al final.
	go func() {
		_, _ = io.Copy(proc.Stdin(), in)
		_ = proc.Stdin().Close()
	}()
	_, err = io.Copy(out, proc.Stdout())
	return err
}

// startGitRelay valida las rutas, limpia los relevos huérfanos y arranca el
// contenedor del relevo. Devuelve el proceso y las rutas montadas, en el
// orden del saludo.
func startGitRelay(ctx context.Context, opts GitRelaySessionOptions, rt relayRuntime) (relayProcessHandle, []string, error) {
	if strings.TrimSpace(opts.Image) == "" {
		return nil, nil, fmt.Errorf("%w: la imagen del relevo es obligatoria", ErrGitRelay)
	}
	if strings.TrimSpace(opts.Workspace) == "" {
		return nil, nil, fmt.Errorf("%w: el workspace del relevo es obligatorio", ErrGitRelay)
	}
	if strings.TrimSpace(opts.RootDir) == "" {
		return nil, nil, fmt.Errorf("%w: la raíz de yoby es obligatoria", ErrGitRelay)
	}
	if err := docker.ValidateRelayWorkspacePath(opts.WorkspaceDir); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrGitRelay, err)
	}
	cleanWsDir := filepath.Clean(opts.WorkspaceDir)
	if opts.MountRepositories {
		if err := docker.ValidateRelayWorkspacePath(opts.RepositoriesDir); err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrGitRelay, err)
		}
		wantRepos := filepath.Join(cleanWsDir, "repositories")
		if filepath.Clean(opts.RepositoriesDir) != wantRepos {
			return nil, nil, fmt.Errorf("%w: RepositoriesDir %q no coincide con %q", ErrGitRelay, opts.RepositoriesDir, wantRepos)
		}
	}
	if opts.MountLanes {
		if err := docker.ValidateRelayWorkspacePath(opts.LanesDir); err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrGitRelay, err)
		}
		wantLanes := filepath.Join(cleanWsDir, "lanes")
		if filepath.Clean(opts.LanesDir) != wantLanes {
			return nil, nil, fmt.Errorf("%w: LanesDir %q no coincide con %q", ErrGitRelay, opts.LanesDir, wantLanes)
		}
	}
	if opts.MountWorktrees {
		if err := docker.ValidateRelayWorkspacePath(opts.WorktreesDir); err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrGitRelay, err)
		}
		wantWorktrees := filepath.Join(cleanWsDir, "worktrees")
		if filepath.Clean(opts.WorktreesDir) != wantWorktrees {
			return nil, nil, fmt.Errorf("%w: WorktreesDir %q no coincide con %q", ErrGitRelay, opts.WorktreesDir, wantWorktrees)
		}
	}

	rawExe, err := rt.executable()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: localizar binario de yoby: %w", ErrGitRelay, err)
	}
	binPath, err := filepath.EvalSymlinks(rawExe)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: resolver enlaces del binario %s: %w", ErrGitRelay, rawExe, err)
	}
	binPath = filepath.Clean(binPath)

	resolvedRoot := resolveStructurePathForRelay(opts.RootDir)
	rootHash := docker.RelayRootHash(resolvedRoot)

	pid := rt.getpid()
	pidStart, err := rt.readPIDStart(pid)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: leer arranque del proceso %d: %w", ErrGitRelay, pid, err)
	}
	pidNS, err := rt.readPIDNS()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: leer espacio de PID: %w", ErrGitRelay, err)
	}

	if err := cleanupOrphanRelays(ctx, rootHash, opts.Workspace, pidNS, rt); err != nil {
		if errors.Is(err, ErrDockerUnavailable) || ctx.Err() != nil {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("%w: limpiar relevos huérfanos: %w", ErrGitRelay, err)
	}

	runOpts := docker.RelayRunOptions{
		Image:        opts.Image,
		Workspace:    opts.Workspace,
		WorkspaceDir: opts.WorkspaceDir,
		ReadOnly:     opts.ReadOnly,
		RootHash:     rootHash,
		UID:          opts.UID,
		GID:          opts.GID,
		BinaryPath:   binPath,
		PID:          pid,
		PIDStart:     pidStart,
		PIDNS:        pidNS,
	}
	var mountPaths []string
	if opts.MountRepositories {
		cleanRepos := filepath.Clean(opts.RepositoriesDir)
		runOpts.RepositoriesDir = cleanRepos
		mountPaths = append(mountPaths, cleanRepos)
	}
	if opts.MountLanes {
		cleanLanes := filepath.Clean(opts.LanesDir)
		runOpts.LanesDir = cleanLanes
		mountPaths = append(mountPaths, cleanLanes)
	}
	if opts.MountWorktrees {
		cleanWorktrees := filepath.Clean(opts.WorktreesDir)
		runOpts.WorktreesDir = cleanWorktrees
		mountPaths = append(mountPaths, cleanWorktrees)
	}

	proc, err := rt.startRelay(ctx, runOpts)
	if err != nil {
		if errors.Is(err, ErrDockerUnavailable) || ctx.Err() != nil {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("%w: iniciar contenedor del relevo: %w", ErrGitRelay, err)
	}
	return proc, mountPaths, nil
}

func cleanupOrphanRelays(ctx context.Context, rootHash, workspace, pidNS string, rt relayRuntime) error {
	relays, err := rt.listRelays(ctx, docker.RelayFilter{
		RootHash:  rootHash,
		Workspace: workspace,
		PIDNS:     pidNS,
	})
	if err != nil {
		return err
	}
	for _, c := range relays {
		if c.Relay != "1" || c.RootHash != rootHash || c.Workspace != workspace || c.PIDNS != pidNS {
			continue
		}
		ownerPID, err := strconv.Atoi(strings.TrimSpace(c.PID))
		if err != nil || ownerPID <= 0 || strings.TrimSpace(c.PIDStart) == "" {
			continue
		}
		curStart, err := rt.readPIDStart(ownerPID)
		if err == nil && curStart == c.PIDStart {
			// El proceso dueño sigue vivo en el mismo espacio de PID con el
			// mismo instante de arranque: no tocar su relevo.
			continue
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			// Otro error de lectura distinto de ENOENT: ser conservador y no borrar.
			continue
		}
		// El PID ya no existe (ENOENT) o fue reutilizado por otro proceso (curStart != c.PIDStart).
		if rmErr := rt.removeRelay(ctx, c.ID); rmErr != nil {
			return rmErr
		}
	}
	return nil
}

// resolveStructurePathForRelay resuelve con EvalSymlinks la raíz de yoby (o su
// ancestro existente más cercano si todavía no existe) para el hash `yoby.root`.
func resolveStructurePathForRelay(p string) string {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, 1+len(tail))
			parts = append(parts, filepath.Clean(resolved))
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...)
		}
	}
}
