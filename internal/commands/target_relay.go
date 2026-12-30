package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// El relevo de Git del target (ADR-0021, ADR-0046): un contenedor desechable
// con la imagen del workspace que monta repositories/, lanes/ y worktrees/,
// cada una si existe. En un target local corre en la máquina actual; en uno
// remoto, la copia de yoby del target lo arranca por un `ssh` propio
// (`__target-relay`) y le pasa los bytes del protocolo, así el Git de los
// comandos corre igual en los dos.

// TargetRelayHiddenSubcommand arranca el relevo de Git en el target.
const TargetRelayHiddenSubcommand = "__target-relay"

// gitRelayRequest pide el relevo de Git del workspace: su raíz, su
// identificador y la imagen. ReadOnly monta las carpetas en solo lectura.
type gitRelayRequest struct {
	Root      string `json:"root"`
	Workspace string `json:"workspace"`
	Image     string `json:"image"`
	ReadOnly  bool   `json:"read_only,omitempty"`
}

// gitRelayReady es la respuesta del target cuando el relevo arrancó: las
// rutas montadas y la identidad de Git del saludo. Después siguen los bytes
// del relevo.
type gitRelayReady struct {
	MountPaths []string               `json:"mount_paths"`
	Identity   local.GitRelayIdentity `json:"identity"`
}

// gitRelayOptions arma, en el target, las opciones del relevo del pedido:
// las rutas resueltas del workspace y qué carpetas existen. La identidad
// global de Git solo se lee si el relevo escribe.
func gitRelayOptions(ctx context.Context, req gitRelayRequest, uid, gid int, readIdentity func(context.Context) (local.GitRelayIdentity, error)) (local.GitRelaySessionOptions, error) {
	wsID, err := catalog.ParseID(req.Workspace)
	if err != nil {
		return local.GitRelaySessionOptions{}, NewError(CategoryUsage, "git.relay", fmt.Sprintf("workspace inválido %q", req.Workspace))
	}
	if req.Image == "" || !filepath.IsAbs(req.Root) {
		return local.GitRelaySessionOptions{}, NewError(CategoryUsage, "git.relay", "el pedido del relevo necesita la imagen y una raíz absoluta")
	}
	paths := resolveWorkspaceStructurePaths(filepath.Join(req.Root, "workspaces", wsID.String()))
	repos, lanes, worktrees, err := relayMounts(paths.observer())
	if err != nil {
		return local.GitRelaySessionOptions{}, WrapError(CategoryGeneral, "workspace.observe_failed", err.Error(), err)
	}
	opts := local.GitRelaySessionOptions{
		Image:             req.Image,
		RootDir:           req.Root,
		Workspace:         wsID.String(),
		WorkspaceDir:      paths.wsDir,
		RepositoriesDir:   paths.reposDir,
		MountRepositories: repos,
		LanesDir:          paths.lanesDir,
		MountLanes:        lanes,
		WorktreesDir:      paths.worktreesDir,
		MountWorktrees:    worktrees,
		ReadOnly:          req.ReadOnly,
		UID:               uid,
		GID:               gid,
	}
	if !req.ReadOnly {
		if readIdentity == nil {
			readIdentity = local.ReadGlobalGitIdentity
		}
		id, err := readIdentity(ctx)
		if err != nil {
			return local.GitRelaySessionOptions{}, WrapError(CategoryGeneral, "git.check_failed",
				fmt.Sprintf("no se pudo leer la identidad global de Git en el target: %v", err), err)
		}
		opts.Identity = id
	}
	return opts, nil
}

// OpenGitRelay abre el relevo de Git del workspace en la máquina actual.
func (t localTarget) OpenGitRelay(ctx context.Context, req gitRelayRequest) (*local.GitRelaySession, error) {
	opts, err := gitRelayOptions(ctx, req, t.info.UID, t.info.GID, t.readGitIdentity)
	if err != nil {
		return nil, err
	}
	open := t.openGitRelay
	if open == nil {
		open = local.OpenGitRelaySession
	}
	return open(ctx, opts)
}

// OpenGitRelay arranca el relevo en el target por un `ssh` propio y habla
// su protocolo por él. Cerrar la sesión cierra la entrada del `ssh`: el
// target detiene el relevo.
func (t *remoteTarget) OpenGitRelay(ctx context.Context, req gitRelayRequest) (*local.GitRelaySession, error) {
	tr, err := remote.StartTransfer(ctx, t.transferRunner(), t.alias, t.copyPath, TargetRelayHiddenSubcommand, local.PromptsDisabled(ctx))
	if err != nil {
		return nil, t.sshFailed(err)
	}
	// El pedido se escribe aparte, para no depender del búfer de la tubería
	// mientras la copia escribe la marca. La entrada sigue abierta: después
	// lleva los bytes del relevo.
	writeErr := make(chan error, 1)
	go func() { writeErr <- remote.WriteFrame(tr.Stdin(), req) }()
	var ready gitRelayReady
	transportErr, opErr := t.readTransferReply(tr, &ready)
	if transportErr != nil || opErr != nil {
		if transportErr != nil {
			tr.Kill()
		}
		code, waitErr := tr.Finish()
		<-writeErr
		return nil, t.transferOutcome(ctx, tr, code, waitErr, transportErr, opErr, nil)
	}
	if err := <-writeErr; err != nil {
		tr.Kill()
		_, _ = tr.Finish()
		return nil, t.transferSSHFailed(tr, err)
	}
	out, err := tr.Output()
	if err != nil {
		tr.Kill()
		_, _ = tr.Finish()
		return nil, t.transferSSHFailed(tr, err)
	}
	sess, err := local.DialGitRelay(ctx, out, tr.Stdin(), ready.Identity, ready.MountPaths, func() error {
		_, err := tr.Finish()
		return err
	})
	if err != nil {
		tr.Kill()
		_, _ = tr.Finish()
		return nil, fmt.Errorf("%w: %w", local.ErrGitRelay, err)
	}
	return sess, nil
}

// TargetRelay atiende `__target-relay` en esta máquina: escribe la marca, lee
// el pedido, arranca el relevo, responde con las rutas montadas y después
// copia los bytes del relevo hasta que el host cierra la entrada.
func TargetRelay(ctx context.Context, in io.Reader, out io.Writer) error {
	return serveTargetRelay(ctx, in, out, os.Getuid(), os.Getgid(), nil, local.BridgeGitRelay)
}

type relayBridge func(ctx context.Context, opts local.GitRelaySessionOptions, in io.Reader, out io.Writer, ready func(mountPaths []string) error) error

func serveTargetRelay(ctx context.Context, in io.Reader, out io.Writer, uid, gid int, readIdentity func(context.Context) (local.GitRelayIdentity, error), bridge relayBridge) error {
	if _, err := io.WriteString(out, remote.Marker); err != nil {
		return err
	}
	br := bufio.NewReaderSize(in, 64*1024)
	var req gitRelayRequest
	if err := readRequest(br, &req); err != nil {
		return writeReply(out, nil, err)
	}
	opts, err := gitRelayOptions(ctx, req, uid, gid, readIdentity)
	if err != nil {
		return writeReply(out, nil, err)
	}
	replied := false
	err = bridge(ctx, opts, br, out, func(mountPaths []string) error {
		replied = true
		return writeReply(out, gitRelayReady{MountPaths: mountPaths, Identity: opts.Identity}, nil)
	})
	if err != nil && !replied {
		return writeReply(out, nil, relayStartError(err))
	}
	return err
}

// relayStartError es el error de un relevo que no arrancó, con su código.
func relayStartError(err error) error {
	if _, ok := AsError(err); ok {
		return err
	}
	if errors.Is(err, local.ErrDockerUnavailable) {
		return WrapError(CategoryGeneral, "docker.unavailable", err.Error(), err)
	}
	return WrapError(CategoryGeneral, "git.relay", fmt.Sprintf("no se pudo iniciar el contenedor de Git: %v", err), err)
}

// worktreeDir es una entrada de worktrees/: su nombre, si es una carpeta real
// y, si lo es, sus entradas.
type worktreeDir struct {
	Name    string   `json:"name"`
	IsDir   bool     `json:"is_dir"`
	Entries []string `json:"entries,omitempty"`
}

// ListWorktreeDirs lista worktrees/ del workspace en la máquina actual, sin
// seguir enlaces. Sin la carpeta, una lista vacía.
func (t localTarget) ListWorktreeDirs(rootDir string, wsID catalog.ID) ([]worktreeDir, error) {
	obs := resolveWorkspaceStructurePaths(filepath.Join(rootDir, "workspaces", wsID.String())).observer()
	entries, err := obs.ListWorktrees()
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.observe_failed", fmt.Sprintf("no se pudo leer worktrees/ de %s: %v", wsID, err), err)
	}
	out := []worktreeDir{}
	for _, e := range entries {
		d := worktreeDir{Name: e.Name, IsDir: e.IsDir && !e.IsSymlink}
		if d.IsDir {
			_, isDir, sub, err := obs.ListWorktreeEntries(e.Name)
			if err != nil {
				return nil, WrapError(CategoryGeneral, "workspace.observe_failed", fmt.Sprintf("no se pudo leer worktrees/%s de %s: %v", e.Name, wsID, err), err)
			}
			d.IsDir = isDir
			for _, s := range sub {
				d.Entries = append(d.Entries, s.Name)
			}
		}
		out = append(out, d)
	}
	return out, nil
}
