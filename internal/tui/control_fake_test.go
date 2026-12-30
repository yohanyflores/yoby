package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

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

	// Los servicios y los túneles, con su estado: las acciones lo cambian.
	services    []commands.ServiceInfo
	output      map[string]string
	compose     commands.ServiceConfigResult
	copied      []string
	noClipboard bool
	reset       commands.ServiceResetResult
	// resetReviewed es lo revisado con que se vació.
	resetReviewed *commands.ServiceResetResult
	tunnels       []commands.TunnelInfo
	// upErrs son los fallos de abrir cada túnel, una vez cada uno.
	upErrs map[string]error
	// asking son los túneles que al abrirse esperan una respuesta.
	asking map[string]bool
	// boot identifica el arranque; down, que el contenedor no corre.
	boot string
	down bool
	// tabs son las veces que se pintaron los tabs («rojo») o volvieron a su
	// color («normal»).
	tabs []string
	// declared son los túneles del proyecto, y serviceNames, sus servicios;
	// saved anota lo que se guardó o se borró.
	declared     []commands.ProjectTunnelInfo
	serviceNames []string
	saved        []string
}

func (f *fake) ctlf() *ctlFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctlfLocked()
}

func (f *fake) ctlfLocked() *ctlFake {
	if f.ctl == nil {
		f.ctl = &ctlFake{tasksJSON: `{"tasks":[]}`, worktreesJSON: `{"worktrees":[]}`, reposJSON: `{"repositories":[]}`,
			errs: map[string]error{}, once: map[string]bool{}, alive: map[string]bool{}, output: map[string]string{}, boot: "1"}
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

// ctlServiceCommands son los de servicios y túneles. Las llamadas se anotan
// como «start postgres», «logs postgres», «reset postgres yes», «up pedidos
// yes»; las consultas, no.
func (f *fake) ctlServiceCommands(c *Commands) {
	quiet := func(ctx context.Context, key string) error {
		if !commands.PromptsDisabled(ctx) {
			f.note(&f.ctlf().prompts, key)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		err := f.ctlfLocked().errs[key]
		if err != nil && f.ctl.once[key] {
			delete(f.ctl.errs, key)
		}
		return err
	}
	c.ServiceList = func(ctx context.Context, ws string) (commands.ServiceListResult, error) {
		if err := quiet(ctx, "services"); err != nil {
			return commands.ServiceListResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		services := slices.Clone(f.ctlfLocked().services)
		for i, s := range services {
			services[i].Running = s.Running || s.State == "running" || s.State == "starting"
		}
		return commands.ServiceListResult{Workspace: ws, Project: "pagos", Services: services}, nil
	}
	set := func(name, state string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for i, s := range f.ctlfLocked().services {
			if s.Name == name {
				f.ctl.services[i].State, f.ctl.services[i].Code, f.ctl.services[i].Running = state, nil, false
			}
		}
	}
	run := func(call, action, state string) func(context.Context, commands.ServiceRunOptions) (commands.ServiceRunResult, error) {
		return func(ctx context.Context, opts commands.ServiceRunOptions) (commands.ServiceRunResult, error) {
			name := strings.Join(opts.Services, ",")
			if err := f.ctlCall(ctx, call, call+" "+name); err != nil {
				return commands.ServiceRunResult{}, err
			}
			if err := f.wait(ctx, call+":"+name); err != nil {
				return commands.ServiceRunResult{}, err
			}
			set(name, state)
			return commands.ServiceRunResult{Workspace: opts.Workspace, Action: action, Services: opts.Services}, nil
		}
	}
	c.ServiceStart = run("start", commands.ServiceDidStart, "running")
	c.ServiceRestart = run("restart", commands.ServiceDidRestart, "running")
	c.ServiceStop = run("stop", commands.ServiceDidStop, "stopped")
	c.ServiceLogs = func(ctx context.Context, opts commands.ServiceLogsOptions) (commands.ServiceLogsResult, error) {
		if err := f.ctlCall(ctx, "logs", "logs "+opts.Service); err != nil {
			return commands.ServiceLogsResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		out, ok := f.ctlfLocked().output[opts.Service]
		return commands.ServiceLogsResult{Workspace: opts.Workspace, Service: opts.Service, Created: ok, Output: out}, nil
	}
	c.CopyText = func(_ context.Context, text string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ctlfLocked().copied = append(f.ctlfLocked().copied, text)
		return !f.ctlfLocked().noClipboard
	}
	c.ServiceConfig = func(ctx context.Context, ws string) (commands.ServiceConfigResult, error) {
		if err := f.ctlCall(ctx, "compose", "compose"); err != nil {
			return commands.ServiceConfigResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.ctlfLocked().compose, nil
	}
	c.ServiceReset = func(ctx context.Context, opts commands.ServiceResetOptions) (commands.ServiceResetResult, error) {
		call := "reset " + opts.Service
		if opts.Yes {
			call += " yes"
		}
		if err := f.ctlCall(ctx, "reset", call); err != nil {
			return commands.ServiceResetResult{}, err
		}
		if !opts.JSON || opts.Yes && opts.Reviewed == nil {
			return commands.ServiceResetResult{}, errors.New("el control vacía con JSON, sin preguntas y con lo que mostró")
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if opts.Yes {
			f.ctlfLocked().resetReviewed = opts.Reviewed
		}
		res := f.ctlfLocked().reset
		res.Workspace, res.Service, res.Reset = opts.Workspace, opts.Service, opts.Yes
		return res, nil
	}
	c.TunnelList = func(ctx context.Context, ws string) (commands.TunnelListResult, error) {
		if err := quiet(ctx, "tunnels"); err != nil {
			return commands.TunnelListResult{}, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		t := f.ctlfLocked()
		return commands.TunnelListResult{Workspace: ws, Project: "pagos", Running: !t.down, Boot: t.boot, Tunnels: slices.Clone(t.tunnels)}, nil
	}
	tunnel := func(call, action, state string) func(context.Context, commands.TunnelOptions) (commands.TunnelResult, error) {
		return func(ctx context.Context, opts commands.TunnelOptions) (commands.TunnelResult, error) {
			text := call + " " + opts.Tunnel
			if opts.Yes {
				text += " yes"
			}
			if err := f.ctlCall(ctx, call, text); err != nil {
				return commands.TunnelResult{}, err
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			t := f.ctlfLocked()
			if err := t.upErrs[opts.Tunnel]; err != nil && call == "up" {
				delete(t.upErrs, opts.Tunnel)
				return commands.TunnelResult{}, err
			}
			for i := range t.tunnels {
				if t.tunnels[i].Name != opts.Tunnel {
					continue
				}
				if r := opts.Reviewed; r != nil && r.Destination != t.tunnels[i].Destination {
					return commands.TunnelResult{}, cmdErr("tunnel.changed", opts.Tunnel+" cambió mientras lo confirmabas")
				}
				// Como tunnel up: volver a abrir no reemplaza al elegido.
				if opts.Reopen && slices.ContainsFunc(t.tunnels, func(o commands.TunnelInfo) bool { return o.Port == t.tunnels[i].Port && o.Live() }) {
					return commands.TunnelResult{Tunnel: opts.Tunnel, Action: commands.TunnelDidCancel}, nil
				}
				if call == "up" && t.tunnels[i].Production && opts.Yes && opts.Reviewed == nil {
					return commands.TunnelResult{}, errors.New("falta lo que mostró la ventana")
				}
				if call == "up" && t.tunnels[i].Production && !opts.Yes {
					return commands.TunnelResult{}, cmdErr("tunnel.confirm", opts.Tunnel+" es de producción")
				}
				if state != "" {
					// Como tunnel up: cierra al del mismo puerto.
					for j := range t.tunnels {
						if call == "up" && t.tunnels[j].Port == t.tunnels[i].Port && t.tunnels[j].Live() {
							t.tunnels[j].State = "closed"
						}
					}
					t.tunnels[i].State, t.tunnels[i].Waiting = state, false
				}
				if call == "up" && t.asking[opts.Tunnel] {
					if !opts.Attended {
						return commands.TunnelResult{}, errors.New("sin Attended, el control espera 30 s")
					}
					t.tunnels[i].State, t.tunnels[i].Waiting = "connecting", true
					return commands.TunnelResult{Workspace: opts.Workspace, Tunnel: opts.Tunnel, Action: action, State: "connecting", Waiting: true}, nil
				}
			}
			return commands.TunnelResult{Workspace: opts.Workspace, Tunnel: opts.Tunnel, Action: action, State: state}, nil
		}
	}
	c.TunnelUp = tunnel("up", commands.TunnelDidOpen, "open")
	c.TunnelDown = tunnel("down", commands.TunnelDidClose, "closed")
	c.TunnelFocus = tunnel("focus", commands.TunnelDidFocus, "")
	c.TabColor = func(ctx context.Context, ws string, red bool) error {
		mark := "normal"
		if red {
			mark = "rojo"
		}
		f.note(&f.ctlf().tabs, mark)
		return nil
	}
}

func (f *fake) projectTunnels(ctx context.Context, project string) (commands.ProjectTunnelsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.ctlfLocked()
	if err := c.errs["project-tunnels"]; err != nil {
		return commands.ProjectTunnelsResult{}, err
	}
	return commands.ProjectTunnelsResult{Project: project, Tunnels: slices.Clone(c.declared), Services: c.serviceNames, Workspaces: []string{"api", "web"}}, nil
}

// projectTunnel guarda o borra un túnel del proyecto, y lo refleja en lo que
// lista el control.
func (f *fake) projectTunnel(ctx context.Context, opts commands.ProjectTunnelOptions) (commands.ProjectTunnelResult, error) {
	if err := f.wait(ctx, "tunnel:"+opts.Name); err != nil {
		return commands.ProjectTunnelResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.ctlfLocked()
	res := commands.ProjectTunnelResult{Project: opts.Project, Name: opts.Name, Changed: true}
	invalid := func(field, reason string) (commands.ProjectTunnelResult, error) {
		return commands.ProjectTunnelResult{}, commands.NewError(commands.CategoryUsage, "tunnel.invalid", field+": "+reason).
			WithDetails(map[string]string{"field": field, "reason": reason})
	}
	if err := c.errs["project-tunnel"]; err != nil {
		return commands.ProjectTunnelResult{}, err
	}
	at := slices.IndexFunc(c.declared, func(t commands.ProjectTunnelInfo) bool { return t.Name == opts.Name })
	listed := slices.IndexFunc(c.tunnels, func(t commands.TunnelInfo) bool { return t.Name == opts.Name })
	if opts.Delete {
		c.saved = append(c.saved, "delete "+opts.Name)
		if at >= 0 {
			c.declared = slices.Delete(c.declared, at, at+1)
		}
		if listed >= 0 {
			if c.tunnels[listed].Live() {
				c.tunnels[listed].Declared = false
			} else {
				c.tunnels = slices.Delete(c.tunnels, listed, listed+1)
			}
		}
		return res, nil
	}
	if opts.Name == "" {
		return invalid("name", "nombre de túnel inválido")
	}
	if opts.Create && at >= 0 {
		return invalid("name", "el proyecto ya tiene un túnel "+opts.Name)
	}
	port, err := strconv.ParseUint(*opts.Port, 10, 16)
	if err != nil {
		return invalid("port", *opts.Port+" no es un puerto: va de 1 a 65535")
	}
	t := commands.ProjectTunnelInfo{Name: opts.Name, Port: uint16(port), Production: *opts.Production}
	if opts.CommandLine != nil {
		t.CommandLine, t.Command, t.Destination = *opts.CommandLine, strings.Fields(*opts.CommandLine), *opts.CommandLine
	} else {
		t.To, t.Via, t.Destination = *opts.To, *opts.Via, *opts.To
		if !strings.Contains(strings.TrimSuffix(t.To, ":"), ":") {
			return invalid("to", t.To+" no es servidor:puerto")
		}
		if t.Via != "" {
			t.Destination += " por " + t.Via
		}
	}
	call := "save"
	if opts.Create {
		call = "create"
	}
	c.saved = append(c.saved, fmt.Sprintf("%s %s %d %s %v", call, t.Name, t.Port, t.Destination, t.Production))
	res.Tunnel = &t
	if at >= 0 {
		c.declared[at] = t
	} else {
		c.declared = append(c.declared, t)
	}
	info := commands.TunnelInfo{Name: t.Name, Port: t.Port, Destination: t.Destination, Production: t.Production, Declared: true, State: "closed"}
	if listed >= 0 {
		info.State = c.tunnels[listed].State
		c.tunnels[listed] = info
	} else {
		c.tunnels = append(c.tunnels, info)
	}
	slices.SortFunc(c.tunnels, func(a, b commands.TunnelInfo) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), strings.Compare(a.Name, b.Name))
	})
	return res, nil
}

func (f *fake) ctlCommands(c *Commands) {
	f.ctlServiceCommands(c)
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

// projectService cambia cuándo arranca un servicio, y lo refleja en lo que
// lista el control.
func (f *fake) projectService(_ context.Context, opts commands.ProjectServiceOptions) (commands.ProjectServiceResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.ctlfLocked()
	if err := c.errs["project-service"]; err != nil {
		return commands.ProjectServiceResult{}, err
	}
	c.saved = append(c.saved, "service "+opts.Project+" "+opts.Service+" "+opts.Start)
	for i := range c.services {
		if c.services[i].Name == opts.Service {
			c.services[i].Auto = opts.Start == commands.ServiceStartsAuto
		}
	}
	return commands.ProjectServiceResult{Project: opts.Project, Service: opts.Service, Start: opts.Start, Changed: true}, nil
}
