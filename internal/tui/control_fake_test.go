package tui

import (
	"context"
	"encoding/json"

	"github.com/yohanyflores/yoby/internal/commands"
)

// ctlFake es lo del control en el fake: tareas, worktrees y repos, como el
// JSON de sus comandos (así los tests no arman tipos de otros paquetes).
type ctlFake struct {
	tasksJSON, worktreesJSON, reposJSON, reviewJSON string
	// errs falla «tasks», «run», «worktrees», «repos», «create», «open» o
	// «delete»; once, solo la primera vez.
	errs map[string]error
	once map[string]bool
	// calls anota cada llamada: «tasks», «run test», «worktrees», «repos»,
	// «create x», «open x», «review x», «delete x [discard=y]»; prompts,
	// las que corrieron con preguntas (con la terminal cedida).
	calls, prompts []string
	alive          map[string]bool
	// notified son las notificaciones del escritorio: «ws: texto», con «!»
	// delante si son de un error.
	notified []string
}

func (f *fake) ctlf() *ctlFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctlfLocked()
}

func (f *fake) ctlfLocked() *ctlFake {
	if f.ctl == nil {
		f.ctl = &ctlFake{tasksJSON: `{"tasks":[]}`, worktreesJSON: `{"worktrees":[]}`, reposJSON: `{"repositories":[]}`,
			errs: map[string]error{}, once: map[string]bool{}, alive: map[string]bool{}}
	}
	return f.ctl
}

// ctlCall anota la llamada y devuelve su error, si tiene.
func (f *fake) ctlCall(ctx context.Context, key, call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.ctlfLocked()
	c.calls = append(c.calls, call)
	if !commands.PromptsDisabled(ctx) {
		c.prompts = append(c.prompts, call)
	}
	err := c.errs[key]
	if err != nil && c.once[key] {
		delete(c.errs, key)
	}
	return err
}

func decode[T any](raw string) T {
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		panic(err)
	}
	return v
}

func (f *fake) ctlCommands(c *Commands) {
	c.TaskList = func(ctx context.Context, opts commands.TaskListOptions) (commands.TaskListResult, error) {
		if err := f.ctlCall(ctx, "tasks", "tasks"); err != nil {
			return commands.TaskListResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return decode[commands.TaskListResult](f.ctlfLocked().tasksJSON), nil
	}
	c.TaskRun = func(ctx context.Context, opts commands.TaskRunOptions) (commands.TaskRunResult, error) {
		if err := f.ctlCall(ctx, "run", "run "+opts.Task); err != nil {
			return commands.TaskRunResult{}, err
		}
		return commands.TaskRunResult{Workspace: opts.Workspace, Task: opts.Task, Action: "open", Tab: "tarea " + opts.Task}, nil
	}
	c.WorktreeList = func(ctx context.Context, opts commands.WorktreeListOptions) (commands.WorktreeListResult, error) {
		if err := f.ctlCall(ctx, "worktrees", "worktrees"); err != nil {
			return commands.WorktreeListResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return decode[commands.WorktreeListResult](f.ctlfLocked().worktreesJSON), nil
	}
	c.WorktreeCreate = func(ctx context.Context, opts commands.WorktreeCreateOptions) (commands.WorktreeCreateResult, error) {
		if err := f.ctlCall(ctx, "create", "create "+opts.Name); err != nil {
			return commands.WorktreeCreateResult{}, err
		}
		return commands.WorktreeCreateResult{Workspace: opts.Workspace, Worktree: opts.Name}, nil
	}
	c.WorktreeOpen = func(ctx context.Context, opts commands.WorktreeOpenOptions) (commands.WorktreeOpenResult, error) {
		if err := f.ctlCall(ctx, "open", "open "+opts.Name); err != nil {
			return commands.WorktreeOpenResult{}, err
		}
		return commands.WorktreeOpenResult{Workspace: opts.Workspace, Worktree: opts.Name, Terminal: "kitty", Place: commands.ForwardInTab}, nil
	}
	c.WorktreeDelete = func(ctx context.Context, opts commands.WorktreeDeleteOptions) (commands.WorktreeDeleteResult, error) {
		call := "review " + opts.Name
		if opts.Yes {
			call = "delete " + opts.Name
			if opts.Discard {
				call += " discard=" + opts.DiscardWork
			}
		}
		if err := f.ctlCall(ctx, "delete", call); err != nil {
			return commands.WorktreeDeleteResult{}, err
		}
		f.mu.Lock()
		res := decode[commands.WorktreeDeleteResult](f.ctlfLocked().reviewJSON)
		f.mu.Unlock()
		res.Workspace, res.Worktree, res.Deleted = opts.Workspace, opts.Name, opts.Yes
		return res, nil
	}
	c.Repos = func(ctx context.Context, opts commands.WorkspaceReposOptions) (commands.WorkspaceReposResult, error) {
		if err := f.ctlCall(ctx, "repos", "repos"); err != nil {
			return commands.WorkspaceReposResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return decode[commands.WorkspaceReposResult](f.ctlfLocked().reposJSON), nil
	}
	c.Notify = func(ctx context.Context, ws, body string, critical bool) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		mark := ""
		if critical {
			mark = "!"
		}
		f.ctlfLocked().notified = append(f.ctlfLocked().notified, mark+ws+": "+body)
		return nil
	}
	c.ControlRunning = func(ws string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.ctlfLocked().alive[ws]
	}
}
