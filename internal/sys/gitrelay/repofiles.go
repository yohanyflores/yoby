package gitrelay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/yohanyflores/yoby/internal/sys/git"
)

const (
	OpWorktreePin             = "worktree.pin"
	OpWorktreeUndoAdd         = "worktree.undo_add"
	OpWorktreeCheckoutMissing = "worktree.checkout_missing"
	OpWorktreePathExists      = "worktree.path_exists"
	OpRepoDirHasEntries       = "repo.dir_has_entries"
	OpRepoUnreadablePath      = "repo.unreadable_path"
	OpRepoCheckCollisions     = "repo.check_collisions"
	OpRepoDetectInProgressOps = "repo.detect_in_progress_ops"
	OpRepoReadIndexHash       = "repo.read_index_hash"
	OpRepoWriteIndexTree      = "repo.write_index_tree"
	OpRepoAllowedGitDirs      = "repo.allowed_git_dirs"
	OpRepoStatCheckoutPair    = "repo.stat_checkout_pair"
	OpRepoVerifyCheckoutID    = "repo.verify_checkout_identity"
)

var _ git.RepoFileRunner = (*Client)(nil)

// --- Parámetros y resultados de cable ---

type worktreePairParams struct {
	RepoDir     string `json:"repo_dir"`
	WorktreeDir string `json:"worktree_dir"`
}

type pathParam struct {
	Path string `json:"path"`
}

type pathsParam struct {
	Paths []string `json:"paths"`
}

type pathResult struct {
	Path string `json:"path,omitempty"`
}

type repoDirParam struct {
	RepoDir string `json:"repo_dir"`
}

type gitDirParam struct {
	GitDir string `json:"git_dir"`
}

type checkCollisionsParams struct {
	RepoDir   string `json:"repo_dir"`
	TargetOID string `json:"target_oid"`
	TreeOID   string `json:"tree_oid"`
}

type checkoutIdentityParams struct {
	RepoDir      string `json:"repo_dir"`
	WantRepoID   string `json:"want_repo_id,omitempty"`
	WantGitDirID string `json:"want_git_dir_id,omitempty"`
}

type missingResult struct {
	Missing bool `json:"missing"`
}

type existsResult struct {
	Exists bool `json:"exists"`
}

type collisionsResult struct {
	Collisions []string `json:"collisions,omitempty"`
}

type inProgressOpsResult struct {
	Ops []string `json:"ops,omitempty"`
}

type indexHashResult struct {
	Hash   string `json:"hash,omitempty"`
	Exists bool   `json:"exists"`
}

type treeOIDResult struct {
	TreeOID string `json:"tree_oid"`
}

type dirsResult struct {
	Dirs []string `json:"dirs,omitempty"`
}

type checkoutIdentityResult struct {
	RepoID   string `json:"repo_id"`
	GitDirID string `json:"git_dir_id"`
}

// --- Métodos de git.RepoFileRunner en Client ---

func (c *Client) PinWorktreeIdentity(ctx context.Context, repoDir, worktreeDir string) (uint64, error) {
	handle, err := c.CallFileOp(ctx, OpWorktreePin, 0, worktreePairParams{
		RepoDir:     repoDir,
		WorktreeDir: worktreeDir,
	}, nil)
	if err != nil {
		return 0, err
	}
	if handle == 0 {
		return 0, fmt.Errorf("%w: worktree.pin no devolvió handle", git.ErrRelay)
	}
	return handle, nil
}

func (c *Client) ReleaseWorktreePin(ctx context.Context, handle uint64) error {
	if handle == 0 {
		return nil
	}
	return c.ReleaseWorktreeHandle(ctx, handle)
}

func (c *Client) UndoWorktreeAdd(ctx context.Context, opts git.UndoWorktreeAddOptions) error {
	_, err := c.CallFileOp(ctx, OpWorktreeUndoAdd, opts.PinHandle, opts, nil)
	return err
}

func (c *Client) WorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	var res missingResult
	if _, err := c.CallFileOp(ctx, OpWorktreeCheckoutMissing, 0, worktreePairParams{
		RepoDir:     repoDir,
		WorktreeDir: worktreeDir,
	}, &res); err != nil {
		return false, err
	}
	return res.Missing, nil
}

func (c *Client) PathExistsLstat(ctx context.Context, path string) (bool, error) {
	var res existsResult
	if _, err := c.CallFileOp(ctx, OpWorktreePathExists, 0, pathParam{Path: path}, &res); err != nil {
		return false, err
	}
	return res.Exists, nil
}

func (c *Client) CheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	var res collisionsResult
	if _, err := c.CallFileOp(ctx, OpRepoCheckCollisions, 0, checkCollisionsParams{
		RepoDir:   repoDir,
		TargetOID: targetOID,
		TreeOID:   treeOID,
	}, &res); err != nil {
		return nil, err
	}
	return res.Collisions, nil
}

func (c *Client) DirHasEntries(ctx context.Context, path string) (bool, error) {
	var res existsResult
	if _, err := c.CallFileOp(ctx, OpRepoDirHasEntries, 0, pathParam{Path: path}, &res); err != nil {
		return false, err
	}
	return res.Exists, nil
}

func (c *Client) UnreadablePath(ctx context.Context, paths []string) (string, error) {
	var res pathResult
	if _, err := c.CallFileOp(ctx, OpRepoUnreadablePath, 0, pathsParam{Paths: paths}, &res); err != nil {
		return "", err
	}
	return res.Path, nil
}

func (c *Client) DetectInProgressOps(ctx context.Context, gitDir string) ([]string, error) {
	var res inProgressOpsResult
	if _, err := c.CallFileOp(ctx, OpRepoDetectInProgressOps, 0, gitDirParam{GitDir: gitDir}, &res); err != nil {
		return nil, err
	}
	return res.Ops, nil
}

func (c *Client) ReadIndexHash(ctx context.Context, repoDir string) (string, bool, error) {
	var res indexHashResult
	if _, err := c.CallFileOp(ctx, OpRepoReadIndexHash, 0, repoDirParam{RepoDir: repoDir}, &res); err != nil {
		return "", false, err
	}
	return res.Hash, res.Exists, nil
}

func (c *Client) WriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	var res treeOIDResult
	if _, err := c.CallFileOp(ctx, OpRepoWriteIndexTree, 0, repoDirParam{RepoDir: repoDir}, &res); err != nil {
		return "", err
	}
	return res.TreeOID, nil
}

func (c *Client) AllowedGitDirs(ctx context.Context, repoDir string) ([]string, error) {
	var res dirsResult
	if _, err := c.CallFileOp(ctx, OpRepoAllowedGitDirs, 0, repoDirParam{RepoDir: repoDir}, &res); err != nil {
		return nil, err
	}
	return res.Dirs, nil
}

func (c *Client) StatCheckoutPair(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	var res checkoutIdentityResult
	if _, err := c.CallFileOp(ctx, OpRepoStatCheckoutPair, 0, checkoutIdentityParams{
		RepoDir:      repoDir,
		WantRepoID:   wantRepoID,
		WantGitDirID: wantGitDirID,
	}, &res); err != nil {
		return "", "", err
	}
	return res.RepoID, res.GitDirID, nil
}

func (c *Client) VerifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	var res checkoutIdentityResult
	if _, err := c.CallFileOp(ctx, OpRepoVerifyCheckoutID, 0, checkoutIdentityParams{
		RepoDir:      repoDir,
		WantRepoID:   wantRepoID,
		WantGitDirID: wantGitDirID,
	}, &res); err != nil {
		return "", "", err
	}
	return res.RepoID, res.GitDirID, nil
}

// --- Runner interno del servidor (ejecuta git y file ops dentro del contenedor) ---

type serverLocalRunner struct {
	srv *relayServer
}

var _ git.Runner = (*serverLocalRunner)(nil)
var _ git.RepoFileRunner = (*serverLocalRunner)(nil)

func (r *serverLocalRunner) Run(ctx context.Context, opts git.RunOptions) (string, error) {
	resp := r.srv.execGit(ctx, Request{
		Op:       OpGit,
		Dir:      []byte(opts.Dir),
		Args:     stringsToBytesSlice(opts.Args),
		ExtraEnv: opts.ExtraEnv,
		Stdin:    opts.Stdin,
	})
	if !resp.OK {
		return "", mapRemoteError(resp, opts.Dir)
	}
	stdout := string(resp.Stdout)
	stderr := string(resp.Stderr)
	if resp.HasExit && resp.ExitCode != 0 {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		detail = git.RedactCredentials(detail)
		return stdout, &git.ExitError{Code: resp.ExitCode, Detail: detail}
	}
	return stdout, nil
}

func (r *serverLocalRunner) StartProc(ctx context.Context, opts git.ProcOptions) (git.Proc, error) {
	resp := r.srv.handleProcStart(ctx, Request{
		Op:       OpProcStart,
		Dir:      []byte(opts.Dir),
		Args:     stringsToBytesSlice(opts.Args),
		ExtraEnv: opts.ExtraEnv,
	})
	if !resp.OK {
		return nil, mapRemoteError(resp, opts.Dir)
	}
	return &serverLocalProc{srv: r.srv, id: resp.ProcID}, nil
}

func (r *serverLocalRunner) PinWorktreeIdentity(_ context.Context, repoDir, worktreeDir string) (uint64, error) {
	pin, err := git.PinWorktreeIdentityLocal(repoDir, worktreeDir)
	if err != nil {
		return 0, err
	}
	return r.srv.handles.Register(pin), nil
}

func (r *serverLocalRunner) ReleaseWorktreePin(_ context.Context, handle uint64) error {
	_, err := r.srv.handles.Release(handle)
	return err
}

func (r *serverLocalRunner) UndoWorktreeAdd(ctx context.Context, opts git.UndoWorktreeAddOptions) error {
	h, ok := r.srv.handles.Lookup(opts.PinHandle)
	if !ok {
		return fmt.Errorf("handle de worktree desconocido (%d)", opts.PinHandle)
	}
	pin, ok := h.(*git.PinnedWorktree)
	if !ok {
		return fmt.Errorf("handle %d no corresponde a un worktree fijado", opts.PinHandle)
	}
	return git.UndoWorktreeAddLocal(git.WithRunner(ctx, r), opts, pin)
}

func (r *serverLocalRunner) WorktreeCheckoutMissing(ctx context.Context, repoDir, worktreeDir string) (bool, error) {
	return git.WorktreeCheckoutMissingLocal(git.WithRunner(ctx, r), repoDir, worktreeDir)
}

func (r *serverLocalRunner) PathExistsLstat(_ context.Context, path string) (bool, error) {
	return git.PathExistsLstatLocal(path)
}

func (r *serverLocalRunner) CheckTargetCollisions(ctx context.Context, repoDir, targetOID, treeOID string) ([]string, error) {
	return git.CheckTargetCollisionsLocal(git.WithRunner(ctx, r), repoDir, targetOID, treeOID)
}

func (r *serverLocalRunner) DirHasEntries(_ context.Context, path string) (bool, error) {
	return git.DirHasEntriesLocal(path)
}

func (r *serverLocalRunner) UnreadablePath(_ context.Context, paths []string) (string, error) {
	return git.UnreadablePathLocal(paths), nil
}

func (r *serverLocalRunner) DetectInProgressOps(_ context.Context, gitDir string) ([]string, error) {
	return git.DetectInProgressOpsLocal(gitDir), nil
}

func (r *serverLocalRunner) ReadIndexHash(ctx context.Context, repoDir string) (string, bool, error) {
	return git.ReadIndexHashLocal(git.WithRunner(ctx, r), repoDir)
}

func (r *serverLocalRunner) WriteIndexTree(ctx context.Context, repoDir string) (string, error) {
	return git.WriteIndexTreeLocal(git.WithRunner(ctx, r), repoDir)
}

func (r *serverLocalRunner) AllowedGitDirs(ctx context.Context, repoDir string) ([]string, error) {
	return git.AllowedGitDirsLocal(git.WithRunner(ctx, r), repoDir)
}

func (r *serverLocalRunner) StatCheckoutPair(_ context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	return git.StatCheckoutPairLocal(repoDir, wantRepoID, wantGitDirID)
}

func (r *serverLocalRunner) VerifyRepoCheckoutIdentity(ctx context.Context, repoDir, wantRepoID, wantGitDirID string) (string, string, error) {
	return git.VerifyRepoCheckoutIdentityLocal(git.WithRunner(ctx, r), repoDir, wantRepoID, wantGitDirID)
}

type serverLocalProc struct {
	srv *relayServer
	id  uint64
}

func (p *serverLocalProc) Write(_ context.Context, data []byte) error {
	resp := p.srv.handleProcWrite(Request{ProcID: p.id, Data: data})
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}

func (p *serverLocalProc) Read(_ context.Context) ([]byte, error) {
	resp := p.srv.handleProcRead(Request{ProcID: p.id})
	if !resp.OK {
		return nil, mapRemoteError(resp, "")
	}
	if resp.EOF {
		if len(resp.Data) > 0 {
			return resp.Data, io.EOF
		}
		return nil, io.EOF
	}
	return resp.Data, nil
}

func (p *serverLocalProc) CloseStdin(_ context.Context) error {
	resp := p.srv.handleProcCloseStdin(Request{ProcID: p.id})
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}

func (p *serverLocalProc) Wait(_ context.Context) (git.ProcWaitResult, error) {
	resp := p.srv.handleProcWait(Request{ProcID: p.id})
	if !resp.OK {
		return git.ProcWaitResult{}, mapRemoteError(resp, "")
	}
	res := git.ProcWaitResult{Stdout: string(resp.Stdout), Stderr: string(resp.Stderr)}
	if resp.HasExit && resp.ExitCode != 0 {
		detail := git.RedactCredentials(strings.TrimSpace(res.Stderr))
		return res, &git.ExitError{Code: resp.ExitCode, Detail: detail}
	}
	return res, nil
}

func (p *serverLocalProc) Kill(_ context.Context) error {
	resp := p.srv.handleProcKill(Request{ProcID: p.id})
	if !resp.OK {
		return mapRemoteError(resp, "")
	}
	return nil
}

// --- Registro de operaciones sobre archivos integradas en relayServer ---

func (s *relayServer) registerBuiltinFileOps() {
	lr := &serverLocalRunner{srv: s}

	s.fileOps[OpWorktreePin] = func(_ context.Context, handles *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p worktreePairParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpWorktreePin, err)
		}
		pin, err := git.PinWorktreeIdentityLocal(p.RepoDir, p.WorktreeDir)
		if err != nil {
			return nil, 0, err
		}
		return nil, handles.Register(pin), nil
	}

	s.fileOps[OpWorktreeUndoAdd] = func(ctx context.Context, handles *HandleRegistry, handle uint64, raw json.RawMessage) (any, uint64, error) {
		var opts git.UndoWorktreeAddOptions
		if err := json.Unmarshal(raw, &opts); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpWorktreeUndoAdd, err)
		}
		opts.PinHandle = handle
		h, ok := handles.Lookup(handle)
		if !ok {
			return nil, 0, fmt.Errorf("handle de worktree desconocido (%d)", handle)
		}
		pin, ok := h.(*git.PinnedWorktree)
		if !ok {
			return nil, 0, fmt.Errorf("handle %d no corresponde a un worktree fijado", handle)
		}
		if err := git.UndoWorktreeAddLocal(git.WithRunner(ctx, lr), opts, pin); err != nil {
			return nil, 0, err
		}
		return nil, 0, nil
	}

	s.fileOps[OpWorktreeCheckoutMissing] = func(ctx context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p worktreePairParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpWorktreeCheckoutMissing, err)
		}
		missing, err := git.WorktreeCheckoutMissingLocal(git.WithRunner(ctx, lr), p.RepoDir, p.WorktreeDir)
		if err != nil {
			return nil, 0, err
		}
		return missingResult{Missing: missing}, 0, nil
	}

	s.fileOps[OpWorktreePathExists] = func(_ context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p pathParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpWorktreePathExists, err)
		}
		exists, err := git.PathExistsLstatLocal(p.Path)
		if err != nil {
			return nil, 0, err
		}
		return existsResult{Exists: exists}, 0, nil
	}

	s.fileOps[OpRepoDirHasEntries] = func(_ context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p pathParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoDirHasEntries, err)
		}
		has, err := git.DirHasEntriesLocal(p.Path)
		if err != nil {
			return nil, 0, err
		}
		return existsResult{Exists: has}, 0, nil
	}

	s.fileOps[OpRepoUnreadablePath] = func(_ context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p pathsParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoUnreadablePath, err)
		}
		return pathResult{Path: git.UnreadablePathLocal(p.Paths)}, 0, nil
	}

	s.fileOps[OpRepoCheckCollisions] = func(ctx context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p checkCollisionsParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoCheckCollisions, err)
		}
		collisions, err := git.CheckTargetCollisionsLocal(git.WithRunner(ctx, lr), p.RepoDir, p.TargetOID, p.TreeOID)
		if err != nil {
			return nil, 0, err
		}
		return collisionsResult{Collisions: collisions}, 0, nil
	}

	s.fileOps[OpRepoDetectInProgressOps] = func(_ context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p gitDirParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoDetectInProgressOps, err)
		}
		ops := git.DetectInProgressOpsLocal(p.GitDir)
		return inProgressOpsResult{Ops: ops}, 0, nil
	}

	s.fileOps[OpRepoReadIndexHash] = func(ctx context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p repoDirParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoReadIndexHash, err)
		}
		hashHex, exists, err := git.ReadIndexHashLocal(git.WithRunner(ctx, lr), p.RepoDir)
		if err != nil {
			return nil, 0, err
		}
		return indexHashResult{Hash: hashHex, Exists: exists}, 0, nil
	}

	s.fileOps[OpRepoWriteIndexTree] = func(ctx context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p repoDirParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoWriteIndexTree, err)
		}
		oid, err := git.WriteIndexTreeLocal(git.WithRunner(ctx, lr), p.RepoDir)
		if err != nil {
			return nil, 0, err
		}
		return treeOIDResult{TreeOID: oid}, 0, nil
	}

	s.fileOps[OpRepoAllowedGitDirs] = func(ctx context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p repoDirParam
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoAllowedGitDirs, err)
		}
		dirs, err := git.AllowedGitDirsLocal(git.WithRunner(ctx, lr), p.RepoDir)
		if err != nil {
			return nil, 0, err
		}
		return dirsResult{Dirs: dirs}, 0, nil
	}

	s.fileOps[OpRepoStatCheckoutPair] = func(_ context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p checkoutIdentityParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoStatCheckoutPair, err)
		}
		repoID, gitDirID, err := git.StatCheckoutPairLocal(p.RepoDir, p.WantRepoID, p.WantGitDirID)
		if err != nil {
			return nil, 0, err
		}
		return checkoutIdentityResult{RepoID: repoID, GitDirID: gitDirID}, 0, nil
	}

	s.fileOps[OpRepoVerifyCheckoutID] = func(ctx context.Context, _ *HandleRegistry, _ uint64, raw json.RawMessage) (any, uint64, error) {
		var p checkoutIdentityParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, 0, fmt.Errorf("parámetros inválidos en %s: %w", OpRepoVerifyCheckoutID, err)
		}
		repoID, gitDirID, err := git.VerifyRepoCheckoutIdentityLocal(git.WithRunner(ctx, lr), p.RepoDir, p.WantRepoID, p.WantGitDirID)
		if err != nil {
			return nil, 0, err
		}
		return checkoutIdentityResult{RepoID: repoID, GitDirID: gitDirID}, 0, nil
	}
}
