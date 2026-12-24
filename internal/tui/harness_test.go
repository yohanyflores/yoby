package tui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
)

// now es la hora fija de los tests.
var now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func hoursAgo(h int) *time.Time {
	t := now.Add(-time.Duration(h) * time.Hour)
	return &t
}

// fake son casos de uso falsos, con respuestas que se demoran o fallan a
// pedido. Una compuerta («q:<target>», «open:<ws>», «stop:<ws>») retiene la
// respuesta hasta que el test la suelta.
type fake struct {
	mu       sync.Mutex
	projects []commands.ProjectListItem
	items    []commands.WorkspaceListItem
	// state es lo que responde cada target por cada workspace.
	state map[string]string
	// down son los targets que no responden, con el código del fallo.
	down    map[string]string
	gates   map[string]*gateState
	blocked atomic.Int32
	loadErr error

	queried    []string
	opened     []string
	openErr    map[string]error
	openNoMark []string
	// openErrOnce falla solo la primera apertura de cada workspace.
	openErrOnce map[string]error
	openWarn    map[string][]string
	// openNew son las aperturas que pidieron otra ventana (`o`).
	openNew []string
	// windows son los workspaces con una ventana abierta: abrirlos va a
	// ella, salvo que se pida otra.
	windows map[string]bool
	// hyprland dice si la lista informa las ventanas (window).
	hyprland   bool
	progress   map[string][]string
	stopped    []string
	stopErr    map[string]error
	remembered []string
	saved      [][]string
	saveErr    error
	icon       image.Image
	// cancelErr es lo que devuelve una apertura cancelada en vez de
	// ctx.Err(), como ssh-add cuando muere con una señal.
	cancelErr map[string]error
	// finished anota lo que terminó, en orden, también lo cancelado.
	finished []string

	// Lo de la ficha, por workspace.
	accounts   map[string][]commands.AgentAccounts
	sharedWith map[string][]string
	inbox      map[string][]commands.InboxFile
	settings   map[string]commands.WorkspaceSettingsResult
	// readErr falla la consulta «accounts:<ws>», «inbox:<ws>» o «settings:<ws>».
	readErr map[string]error
	// useErr falla el cambio de cuenta de un workspace.
	useErr map[string]error
	// reads anota cada consulta de la ficha; readsNoMark, las que corrieron
	// con la terminal cedida.
	reads, readsNoMark []string
	// used anota los cambios de cuenta: «ws agente cuenta», con «+» si es
	// nueva; saved, las sesiones guardadas; cleaned, cada selección borrada;
	// changed, cada ajuste.
	used, saved2, cleaned, changed []string
}

func newFake() *fake {
	return &fake{
		state: map[string]string{}, down: map[string]string{}, gates: map[string]*gateState{},
		openErr: map[string]error{}, openErrOnce: map[string]error{}, openWarn: map[string][]string{}, cancelErr: map[string]error{}, stopErr: map[string]error{}, progress: map[string][]string{},
		windows:  map[string]bool{},
		accounts: map[string][]commands.AgentAccounts{}, sharedWith: map[string][]string{}, inbox: map[string][]commands.InboxFile{},
		settings: map[string]commands.WorkspaceSettingsResult{}, readErr: map[string]error{}, useErr: map[string]error{},
	}
}

func (f *fake) project(id string, labels ...string) {
	f.projects = append(f.projects, commands.ProjectListItem{
		ID: id, Labels: labels, Icon: "shapes",
		Repositories: []commands.ProjectRepoSummary{{Name: id + "-repo", URL: "git@example.com:" + id + ".git"}},
	})
}

func (f *fake) workspace(id, project, target, state string, opened *time.Time) {
	var labels []string
	for _, p := range f.projects {
		if p.ID == project {
			labels = p.Labels
		}
	}
	f.items = append(f.items, commands.WorkspaceListItem{
		Workspace: id, Project: project, Labels: labels, Target: target, Identity: "trabajo",
		State: commands.WorkspaceUnchecked, LastOpened: opened,
	})
	f.state[id] = state
}

// gateState es una compuerta, con cuántos esperan en ella.
type gateState struct {
	ch      chan struct{}
	waiters int
	open    bool
}

// gate retiene la respuesta key hasta release.
func (f *fake) gate(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gates[key] = &gateState{ch: make(chan struct{})}
}

// release suelta la compuerta. Los que esperaban dejan de contar como
// retenidos en el acto, para que settle espere su respuesta.
func (f *fake) release(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.gates[key]
	g.open = true
	f.blocked.Add(int32(-g.waiters))
	g.waiters = 0
	close(g.ch)
	delete(f.gates, key)
}

func (f *fake) wait(ctx context.Context, key string) error {
	f.mu.Lock()
	g := f.gates[key]
	if g == nil {
		f.mu.Unlock()
		return nil
	}
	g.waiters++
	f.blocked.Add(1)
	f.mu.Unlock()
	select {
	case <-g.ch:
		return nil
	case <-ctx.Done():
		f.mu.Lock()
		if !g.open {
			g.waiters--
			f.blocked.Add(-1)
		}
		f.mu.Unlock()
		return ctx.Err()
	}
}

// lastOpenedNow anota que id se abrió ahora; con f.mu tomado.
func (f *fake) lastOpenedNow(id string) {
	for i := range f.items {
		if f.items[i].Workspace == id {
			t := now
			f.items[i].LastOpened = &t
		}
	}
}

func (f *fake) note(list *[]string, s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	*list = append(*list, s)
}

func (f *fake) list(list *[]string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(*list)
}

func cmdErr(code, msg string) error {
	return &commands.Error{Code: code, Message: msg}
}

func (f *fake) commands() Commands {
	return Commands{
		Projects: func(context.Context) (commands.ProjectListResult, error) {
			if f.loadErr != nil {
				return commands.ProjectListResult{}, f.loadErr
			}
			return commands.ProjectListResult{Projects: f.projects}, nil
		},
		Workspaces: func(ctx context.Context, opts commands.WorkspaceListOptions) (commands.WorkspaceListResult, error) {
			keep := func(it commands.WorkspaceListItem) bool {
				if opts.Target != "" && it.Target != opts.Target {
					return false
				}
				return len(opts.Labels) == 0 || slices.ContainsFunc(it.Labels, func(l string) bool { return slices.Contains(opts.Labels, l) })
			}
			var res commands.WorkspaceListResult
			withWindow := func(it commands.WorkspaceListItem) commands.WorkspaceListItem {
				if f.hyprland {
					w := f.windows[it.Workspace]
					it.Window = &w
				}
				return it
			}
			if opts.NoState {
				f.mu.Lock()
				for _, it := range f.items {
					if keep(it) {
						res.Workspaces = append(res.Workspaces, withWindow(it))
					}
				}
				f.mu.Unlock()
				return res, nil
			}
			// El estado es el del momento en que empieza la consulta.
			f.note(&f.queried, opts.Target)
			f.mu.Lock()
			code := f.down[opts.Target]
			for _, it := range f.items {
				if !keep(it) {
					continue
				}
				if code != "" {
					it.State = commands.WorkspaceUnknown
				} else {
					it.State = f.state[it.Workspace]
				}
				res.Workspaces = append(res.Workspaces, withWindow(it))
			}
			if code != "" {
				msg := "ssh: connect to host " + opts.Target + ": Connection refused"
				res.Warnings = append(res.Warnings, "no se pudo consultar el target "+opts.Target+": "+msg)
				res.TargetErrors = append(res.TargetErrors, commands.WorkspaceListTargetError{Target: opts.Target, Code: code, Message: msg})
			}
			f.mu.Unlock()
			if err := f.wait(ctx, "q:"+opts.Target); err != nil {
				return commands.WorkspaceListResult{}, err
			}
			return res, nil
		},
		Open: func(ctx context.Context, opts commands.OpenOptions) (commands.OpenResult, error) {
			id := opts.Workspace
			f.note(&f.opened, id)
			if opts.NewWindow {
				f.note(&f.openNew, id)
			}
			if !commands.PromptsDisabled(ctx) {
				f.note(&f.openNoMark, id)
			}
			for _, l := range f.progress[id] {
				fmt.Fprintln(opts.Progress, l)
			}
			err := f.wait(ctx, "open:"+id)
			f.note(&f.finished, "open:"+id)
			if err != nil {
				f.mu.Lock()
				defer f.mu.Unlock()
				if ce := f.cancelErr[id]; ce != nil {
					return commands.OpenResult{}, ce
				}
				return commands.OpenResult{}, err
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if err := f.openErrOnce[id]; err != nil {
				delete(f.openErrOnce, id)
				return commands.OpenResult{}, err
			}
			if err := f.openErr[id]; err != nil {
				return commands.OpenResult{}, err
			}
			if f.windows[id] && !opts.NewWindow {
				return commands.OpenResult{Workspace: id, Window: commands.WindowFocused, Warnings: f.openWarn[id]}, nil
			}
			f.state[id] = commands.WorkspaceRunning
			return commands.OpenResult{Workspace: id, Window: commands.WindowOpened, Warnings: f.openWarn[id]}, nil
		},
		Stop: func(ctx context.Context, opts commands.WorkspaceStopOptions) (commands.WorkspaceStopResult, error) {
			id := opts.Workspace
			f.note(&f.stopped, id)
			if err := f.wait(ctx, "stop:"+id); err != nil {
				return commands.WorkspaceStopResult{}, err
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if err := f.stopErr[id]; err != nil {
				return commands.WorkspaceStopResult{}, err
			}
			f.state[id] = commands.WorkspaceStopped
			return commands.WorkspaceStopResult{Workspace: id, Previous: commands.WorkspaceRunning, Stopped: true}, nil
		},
		Icon: func(ctx context.Context, _ string, _ int) commands.IconResult {
			_ = f.wait(ctx, "icon")
			return commands.IconResult{Image: f.icon, Color: "#89B4FA"}
		},
		Filter: func() []string { return f.remembered },
		SaveFilter: func(labels []string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.saved = append(f.saved, slices.Clone(labels))
			if f.saveErr == nil {
				f.remembered = slices.Clone(labels)
			}
			return f.saveErr
		},
		Now:         func() time.Time { return now },
		AccountList: f.accountList,
		AccountUse:  f.accountUse,
		AccountSave: f.accountSave,
		InboxList: func(ctx context.Context, opts commands.InboxOptions) (commands.InboxListResult, error) {
			// Lo que hay cuando empieza la consulta.
			f.mu.Lock()
			res := commands.InboxListResult{Workspace: opts.Workspace, Files: slices.Clone(f.inbox[opts.Workspace])}
			f.mu.Unlock()
			if err := f.read(ctx, "inbox:"+opts.Workspace); err != nil {
				return commands.InboxListResult{}, err
			}
			if res.Files == nil {
				res.Files = []commands.InboxFile{}
			}
			return res, nil
		},
		InboxClean: func(ctx context.Context, opts commands.InboxOptions) (commands.InboxCleanResult, error) {
			if opts.Files == nil || !opts.Yes {
				return commands.InboxCleanResult{}, errors.New("la ficha borra con Yes y una selección")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			res := commands.InboxCleanResult{Workspace: opts.Workspace, Confirmed: true}
			var names []string
			var failed []string
			for _, file := range opts.Files {
				names = append(names, file.Name)
				i := slices.IndexFunc(f.inbox[opts.Workspace], func(g commands.InboxFile) bool { return g.Name == file.Name })
				switch {
				case i < 0 || !f.inbox[opts.Workspace][i].ModTime.Equal(file.ModTime):
					file.Status = commands.InboxSkipped
				case strings.HasPrefix(file.Name, "fallido"):
					file.Status, file.Reason = commands.InboxFailed, "permission denied"
					failed = append(failed, file.Name)
				default:
					file.Status, file.Removed = commands.InboxRemoved, true
					f.inbox[opts.Workspace] = slices.Delete(f.inbox[opts.Workspace], i, i+1)
				}
				res.Files = append(res.Files, file)
			}
			f.cleaned = append(f.cleaned, opts.Workspace+": "+strings.Join(names, " "))
			if len(failed) > 0 {
				return res, cmdErr("inbox.clean_failed", "no se pudieron borrar: "+strings.Join(failed, ", "))
			}
			return res, nil
		},
		Settings: f.settingsOf,
		// El selector de carpetas lee de verdad: los tests fijan HOME.
		HostFolder:     commands.HostFolder,
		MakeHostFolder: commands.MakeHostFolder,
	}
}

// read anota una consulta de la ficha, la retiene si hay una compuerta y la
// falla si se pidió.
func (f *fake) read(ctx context.Context, key string) error {
	f.note(&f.reads, key)
	if !commands.PromptsDisabled(ctx) {
		f.note(&f.readsNoMark, key)
	}
	if err := f.wait(ctx, key); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readErr[key]
}

func (f *fake) accountList(ctx context.Context, ws string) (commands.AgentAccountListResult, error) {
	f.mu.Lock()
	res := commands.AgentAccountListResult{Workspace: ws, SharedWith: slices.Clone(f.sharedWith[ws])}
	for _, a := range f.accounts[ws] {
		a.Accounts = slices.Clone(a.Accounts)
		res.Agents = append(res.Agents, a)
	}
	f.mu.Unlock()
	if err := f.read(ctx, "accounts:"+ws); err != nil {
		return commands.AgentAccountListResult{}, err
	}
	if res.SharedWith == nil {
		res.SharedWith = []string{}
	}
	return res, nil
}

// agentOf es el agente id de ws; con f.mu tomado.
func (f *fake) agentOf(ws, id string) *commands.AgentAccounts {
	for i := range f.accounts[ws] {
		if f.accounts[ws][i].Agent == id {
			return &f.accounts[ws][i]
		}
	}
	return nil
}

// activate deja activa la cuenta name de a, o ninguna; con f.mu tomado.
func activate(a *commands.AgentAccounts, name string) (previous string) {
	for i := range a.Accounts {
		if a.Accounts[i].Active {
			previous = a.Accounts[i].Name
		}
		a.Accounts[i].Active = a.Accounts[i].Name == name
	}
	return previous
}

func (f *fake) accountUse(ctx context.Context, opts commands.AgentAccountOptions) (commands.AgentAccountResult, error) {
	ws := opts.Workspace
	mark := ""
	if opts.New {
		mark = " +"
	}
	f.note(&f.used, ws+" "+opts.Agent+" "+opts.Account+mark)
	f.mu.Lock()
	if err := f.useErr[ws]; err != nil {
		f.mu.Unlock()
		return commands.AgentAccountResult{}, err
	}
	a := f.agentOf(ws, opts.Agent)
	exists := slices.ContainsFunc(a.Accounts, func(e commands.AgentAccountEntry) bool { return e.Name == opts.Account })
	res := commands.AgentAccountResult{Agent: opts.Agent, Account: opts.Account, Workspace: ws}
	if !opts.New {
		defer f.mu.Unlock()
		if !exists {
			return commands.AgentAccountResult{}, cmdErr("agent.account_not_found", "no hay ninguna cuenta "+opts.Account)
		}
		res.Previous, res.Status = activate(a, opts.Account), "activated"
		res.AlsoAffected = slices.Clone(f.sharedWith[ws])
		res.Notice = "Si tienes un " + opts.Agent + " abierto, sigue con la cuenta anterior: ciérralo y retoma la conversación con el `" + opts.Agent + " resume <ID>` que muestra al salir, o con el nombre que le pusiste con /rename. La lista de resume solo trae las conversaciones creadas con la cuenta en uso."
		return res, nil
	}
	if exists {
		f.mu.Unlock()
		return commands.AgentAccountResult{}, cmdErr("agent.account_exists", "ya hay otra cuenta de "+opts.Agent+" guardada como "+opts.Account)
	}
	if a.Unsaved {
		f.mu.Unlock()
		return commands.AgentAccountResult{}, cmdErr("agent.account_unsaved", "la sesión en uso no está guardada")
	}
	signed := commands.AgentAccountResult{Agent: opts.Agent, Account: opts.Account, Status: "signed_out", Workspace: ws, Previous: activate(a, "")}
	if signed.Previous != "" {
		signed.AlsoAffected = slices.Clone(f.sharedWith[ws])
	}
	a.Session = "none"
	f.mu.Unlock()
	if !opts.WaitLogin || opts.SignedOut == nil {
		return commands.AgentAccountResult{}, errors.New("la ficha pide la espera")
	}
	opts.SignedOut(signed)
	if err := f.wait(ctx, "login:"+ws); err != nil {
		return commands.AgentAccountResult{}, commands.WrapError(commands.CategoryGeneral, "agent.account_failed", "se dejó de esperar el inicio de sesión de "+opts.Agent+" en "+ws, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	a.Session = "complete"
	a.Accounts = append(a.Accounts, commands.AgentAccountEntry{Name: opts.Account, Active: true})
	res.Status, res.Previous, res.AlsoAffected = "saved", signed.Previous, slices.Clone(f.sharedWith[ws])
	return res, nil
}

func (f *fake) accountSave(ctx context.Context, opts commands.AgentAccountOptions) (commands.AgentAccountResult, error) {
	ws := opts.Workspace
	f.note(&f.saved2, ws+" "+opts.Agent+" "+opts.Account)
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.agentOf(ws, opts.Agent)
	res := commands.AgentAccountResult{Agent: opts.Agent, Account: opts.Account, Workspace: ws}
	if !opts.OnlyUnsaved {
		return res, errors.New("la ficha guarda con OnlyUnsaved")
	}
	if !a.Unsaved {
		for _, acc := range a.Accounts {
			if acc.Active {
				res.Account = acc.Name
			}
		}
		res.Status = "unchanged"
		return res, nil
	}
	if slices.ContainsFunc(a.Accounts, func(e commands.AgentAccountEntry) bool { return e.Name == opts.Account }) {
		return commands.AgentAccountResult{}, cmdErr("agent.account_exists", "ya hay otra cuenta guardada como "+opts.Account)
	}
	a.Unsaved = false
	a.Accounts = append(a.Accounts, commands.AgentAccountEntry{Name: opts.Account})
	activate(a, opts.Account)
	res.Status = "saved"
	return res, nil
}

func (f *fake) settingsOf(ctx context.Context, opts commands.WorkspaceSettingsOptions) (commands.WorkspaceSettingsResult, error) {
	ws := opts.Workspace
	if opts.OpenIn == "" && opts.Downloads == "" {
		if err := f.read(ctx, "settings:"+ws); err != nil {
			return commands.WorkspaceSettingsResult{}, err
		}
	} else {
		f.note(&f.changed, ws+" open_in="+opts.OpenIn+" downloads="+opts.Downloads)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	res := f.settings[ws]
	res.Workspace = ws
	if res.OpenIn.Value == "" {
		res.OpenIn = commands.SettingValue{Value: "floating", Origin: "default"}
	}
	if res.Downloads.Value == "" {
		res.Downloads = commands.SettingValue{Value: "~/Downloads/yoby/" + ws, Origin: "default"}
	}
	switch opts.OpenIn {
	case "":
	case commands.SettingInherit:
		res.OpenIn, res.Changed = commands.SettingValue{Value: "floating", Origin: "default"}, true
	default:
		res.OpenIn, res.Changed = commands.SettingValue{Value: opts.OpenIn, Origin: "workspace"}, true
	}
	switch d := opts.Downloads; {
	case d == "":
	case d == commands.SettingInherit:
		res.Downloads, res.Changed = commands.SettingValue{Value: "~/Downloads/yoby/" + ws, Origin: "default"}, true
	case strings.HasPrefix(d, "/") || strings.HasPrefix(d, "~/"):
		res.Downloads, res.Changed = commands.SettingValue{Value: d, Origin: "workspace"}, true
	default:
		return commands.WorkspaceSettingsResult{}, cmdErr("usage.invalid_flag", "--downloads: la carpeta tiene que ser absoluta o empezar con ~/")
	}
	f.settings[ws] = res
	return res, nil
}

// harness corre el modelo sin terminal: cada comando en su goroutine, y
// settle procesa mensajes hasta que no queda nada en curso fuera de las
// compuertas.
type harness struct {
	t      *testing.T
	f      *fake
	m      *model
	msgs   chan tea.Msg
	active atomic.Int32
	quit   bool
	// execs son los comandos que pidieron la terminal cedida.
	execs int
}

type doneMsg struct{ msg tea.Msg }

// realHome es el HOME con el que arrancó el test.
var realHome = os.Getenv("HOME")

func newHarness(t *testing.T, f *fake, w, h int) *harness {
	t.Helper()
	// El selector de carpetas lee el home de verdad: nunca el del usuario.
	if os.Getenv("HOME") == realHome {
		t.Setenv("HOME", t.TempDir())
	}
	m := newModel(context.Background(), f.commands())
	m.every = 0
	hs := &harness{t: t, f: f, m: m, msgs: make(chan tea.Msg, 256)}
	m.send = func(msg tea.Msg) { hs.msgs <- msg }
	t.Cleanup(func() { m.cancel() })
	hs.do(m.Init())
	hs.send(tea.WindowSizeMsg{Width: w, Height: h})
	return hs
}

func (h *harness) do(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	h.active.Add(1)
	go func() { h.msgs <- doneMsg{cmd()} }()
}

func (h *harness) process(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil:
		return
	case tea.BatchMsg:
		for _, c := range msg {
			h.do(c)
		}
		return
	case tea.QuitMsg:
		h.quit = true
		return
	}
	if fmt.Sprintf("%T", msg) == "tea.execMsg" {
		h.execs++
		return
	}
	_, cmd := h.m.Update(msg)
	h.do(cmd)
}

// send entrega msg y espera a que todo se asiente.
func (h *harness) send(msg tea.Msg) {
	h.t.Helper()
	h.process(msg)
	h.settle()
}

func (h *harness) settle() {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case msg := <-h.msgs:
			if d, ok := msg.(doneMsg); ok {
				h.active.Add(-1)
				msg = d.msg
			}
			h.process(msg)
			continue
		default:
		}
		if h.active.Load()-h.f.blocked.Load() <= 0 && len(h.msgs) == 0 {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("el modelo no se asentó: %d comandos en curso", h.active.Load())
		}
		time.Sleep(time.Millisecond)
	}
}

// until procesa mensajes hasta que cond se cumple: para lo que termina
// solo, como una cancelación.
func (h *harness) until(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		select {
		case msg := <-h.msgs:
			if d, ok := msg.(doneMsg); ok {
				h.active.Add(-1)
				msg = d.msg
			}
			h.process(msg)
		case <-time.After(time.Until(deadline)):
			h.t.Fatalf("no pasó: %s", what)
		}
	}
	h.settle()
}

// keys manda teclas: nombres como «enter», «space», «esc» o texto.
func (h *harness) keys(keys ...string) {
	h.t.Helper()
	for _, k := range keys {
		h.send(keyMsg(k))
	}
}

// typeText escribe s letra por letra.
func (h *harness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r := []rune(k)
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// screen es la pantalla sin colores, y comprueba su tamaño.
func (h *harness) screen() string {
	h.t.Helper()
	content, _ := h.m.render()
	lines := strings.Split(content, "\n")
	if len(lines) != h.m.height {
		h.t.Fatalf("la pantalla tiene %d filas, no %d:\n%s", len(lines), h.m.height, ansi.Strip(content))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != h.m.width {
			h.t.Fatalf("la fila %d mide %d, no %d: %q", i, w, h.m.width, ansi.Strip(l))
		}
	}
	return ansi.Strip(content)
}

// collapse deja un solo espacio entre palabras, para buscar texto sin
// depender de las columnas.
func collapse(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		out = append(out, strings.Join(strings.Fields(l), " "))
	}
	return strings.Join(out, "\n")
}

func (h *harness) mustShow(subs ...string) {
	h.t.Helper()
	s := collapse(h.screen())
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			h.t.Fatalf("la pantalla no muestra %q:\n%s", sub, s)
		}
	}
}

func (h *harness) mustNotShow(subs ...string) {
	h.t.Helper()
	s := h.screen() + "\n" + collapse(h.screen())
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			h.t.Fatalf("la pantalla muestra %q:\n%s", sub, s)
		}
	}
}

// lineOf es la fila de la pantalla donde aparece sub, o -1.
func (h *harness) lineOf(sub string) int {
	for i, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

// choose elige id con las flechas, como el usuario.
func (h *harness) choose(id string) {
	h.t.Helper()
	rows := h.rowIDs()
	to := slices.Index(rows, id)
	if to < 0 {
		h.t.Fatalf("%s no está a la vista: %v", id, rows)
	}
	from := slices.Index(rows, h.m.selected)
	for ; from < to; from++ {
		h.keys("down")
	}
	for ; from > to; from-- {
		h.keys("up")
	}
	if h.m.selected != id {
		h.t.Fatalf("elegido = %q, quiero %q", h.m.selected, id)
	}
}

// rowIDs son los workspaces a la vista, en orden.
func (h *harness) rowIDs() []string {
	var out []string
	for _, e := range h.m.rows() {
		out = append(out, e.id)
	}
	return out
}

var errBoom = errors.New("boom")
