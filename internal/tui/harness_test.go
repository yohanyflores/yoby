package tui

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/catalog"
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
	// createIcons son los íconos que pidió cada WorkspaceCreate (<id>=<ícono>).
	createIcons []string
	// iconsAsked son los íconos cuya imagen se pidió, en orden.
	iconsAsked []string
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
	// production son los túneles de producción abiertos de cada workspace en
	// marcha.
	production map[string][]string
	// hyprland dice si la lista informa las ventanas (window).
	hyprland bool
	progress map[string][]string
	stopped  []string
	stopErr  map[string]error
	// stopWarn son los avisos de apagar, como no poder cerrar sus ventanas.
	stopWarn   map[string][]string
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
	// Lo de crear y borrar. extraTargets son los targets sin workspaces;
	// thisMachine, el de esta máquina; idents, las identidades del catálogo.
	extraTargets []string
	thisMachine  string
	idents       []string
	// projCalls anota cada ProjectCreate: «check:<id>» o «create:<id>».
	projCalls []string
	// projOpts son las opciones de cada proyecto creado.
	projOpts []commands.ProjectCreateOptions
	// creates anota cada WorkspaceCreate real, con « ceded» si corrió con la
	// terminal; checks, cada uno con Check.
	creates, checks []string
	// createErr falla la creación; createErrOnce, solo la primera;
	// registerOnErr la deja registrada aunque falle.
	createErr, createErrOnce map[string]error
	registerOnErr            map[string]bool
	// checkErr falla toda validación con Check, de proyecto o de workspace.
	checkErr error
	// rereadErr falla la lectura del catálogo sin estados (NoState).
	rereadErr error
	// review es la revisión de cada workspace al borrarlo; reviewLater, la
	// que la reemplaza después de la primera revisión (trabajo que aparece
	// antes de borrar), y afterStop, la que ve el comando después de apagar.
	review, reviewLater, afterStop map[string]commands.WorkspaceDeleteResult
	deleteErr                      map[string]error
	// deletes anota cada WorkspaceDelete: «review:<ws>» o «delete:<ws>», con
	// « discard» si descarta el trabajo.
	deletes []string
	// used anota los cambios de cuenta: «ws agente cuenta», con «+» si es
	// nueva; saved, las sesiones guardadas; cleaned, cada selección borrada;
	// changed, cada ajuste.
	used, saved2, cleaned, changed []string
	// Lo de la experiencia. expOf es la de cada workspace y expLatest la de
	// yoby, como un dígito hexadecimal (expImage); expPrev, la anterior.
	expOf, expPrev map[string]string
	expLatest      string
	// expConflict choca con el perfil; expFail falla al aplicar ese
	// workspace; expReviewErr falla la revisión de un target («<target>») o
	// la vuelta de un workspace («back:<ws>»), con el resultado armado;
	// expBusy falla la aplicación de un target sin resultados; expCut la
	// corta después de aplicar; expWarn son los avisos de un target.
	expConflict  map[string]bool
	expFail      map[string]error
	expReviewErr map[string]error
	expBusy      map[string]error
	expCut       map[string]bool
	expWarn      map[string][]string
	// expCalls anota cada llamada: «upgrade <target> <ws,ws>» o «rollback
	// <ws>», con « yes» si aplica.
	expCalls []string
	// adm es lo de administrar (admin_fake_test.go).
	adm *adminFake
	// mise es lo de los puertos, las herramientas y el perfil (admin_fake_test.go).
	mise *miseFake
	// ctl es lo del control (control_fake_test.go).
	ctl *ctlFake
	// ibx es lo de la vista previa y las acciones del inbox
	// (inbox_fake_test.go).
	ibx *inboxFake
}

func newFake() *fake {
	return &fake{
		state: map[string]string{}, down: map[string]string{}, gates: map[string]*gateState{},
		openErr: map[string]error{}, openErrOnce: map[string]error{}, openWarn: map[string][]string{}, cancelErr: map[string]error{}, stopErr: map[string]error{}, stopWarn: map[string][]string{}, progress: map[string][]string{},
		windows:  map[string]bool{},
		accounts: map[string][]commands.AgentAccounts{}, sharedWith: map[string][]string{}, inbox: map[string][]commands.InboxFile{},
		settings: map[string]commands.WorkspaceSettingsResult{}, readErr: map[string]error{}, useErr: map[string]error{},
		thisMachine: "laptop", idents: []string{"trabajo"},
		createErr: map[string]error{}, createErrOnce: map[string]error{}, registerOnErr: map[string]bool{},
		review: map[string]commands.WorkspaceDeleteResult{}, reviewLater: map[string]commands.WorkspaceDeleteResult{}, afterStop: map[string]commands.WorkspaceDeleteResult{},
		deleteErr: map[string]error{},
		expOf:     map[string]string{}, expPrev: map[string]string{}, expLatest: "2",
		expConflict: map[string]bool{}, expFail: map[string]error{}, expReviewErr: map[string]error{},
		expBusy: map[string]error{}, expCut: map[string]bool{}, expWarn: map[string][]string{},
	}
}

func (f *fake) project(id string, labels ...string) {
	f.projects = append(f.projects, commands.ProjectListItem{
		ID: id, Labels: labels, Icon: "shapes:" + id, Identities: []string{"trabajo"},
		Repositories: []commands.ProjectRepoSummary{{Name: id + "-repo", URL: "git@example.com:" + id + ".git"}},
	})
}

func (f *fake) workspace(id, project, target, state string, opened *time.Time) {
	var labels []string
	icon := "shapes:" + id
	for _, p := range f.projects {
		if p.ID == project {
			labels = p.Labels
			style, _, _ := strings.Cut(p.Icon, ":")
			icon = style + ":" + id
		}
	}
	f.items = append(f.items, commands.WorkspaceListItem{
		Workspace: id, Project: project, Labels: labels, Icon: icon, Target: target, Identity: "trabajo",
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
	c := f.baseCommands()
	f.ctlCommands(&c)
	f.inboxCommands(&c)
	return c
}

func (f *fake) baseCommands() Commands {
	return Commands{
		Projects: func(context.Context) (commands.ProjectListResult, error) {
			if f.loadErr != nil {
				return commands.ProjectListResult{}, f.loadErr
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			return commands.ProjectListResult{Projects: f.projectsLocked()}, nil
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
				if f.rereadErr != nil {
					err := f.rereadErr
					f.mu.Unlock()
					return res, err
				}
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
				if it.State == commands.WorkspaceRunning {
					it.Production = f.production[it.Workspace]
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
			previous := f.state[id]
			f.state[id] = commands.WorkspaceStopped
			return commands.WorkspaceStopResult{Workspace: id, Previous: previous, Stopped: previous == commands.WorkspaceRunning, Warnings: f.stopWarn[id]}, nil
		},
		Icon: func(ctx context.Context, raw string, _ int) commands.IconResult {
			f.note(&f.iconsAsked, raw)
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
			if err := f.inboxCall(ctx, "clean", fmt.Sprintf("limpiar %s %d", opts.Workspace, len(opts.Files))); err != nil {
				return commands.InboxCleanResult{}, err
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
		HostPath:       commands.HostPath,

		ProjectCreate:   f.projectCreate,
		WorkspaceCreate: f.workspaceCreate,
		WorkspaceDelete: f.workspaceDelete,
		TargetList:      f.targetList,
		IdentityList:    f.identityList,
		IconStyles:      commands.IconStyles,
		CheckRepos:      commands.CheckProjectRepos,

		ExperienceUpgrade:  f.experienceUpgrade,
		ExperienceRollback: f.experienceRollback,

		TargetAdd:      f.targetAdd,
		TargetEdit:     f.targetEdit,
		TargetDelete:   f.targetDelete,
		TargetCheck:    f.targetCheck,
		IdentityAdd:    f.identityAdd,
		IdentityEdit:   f.identityEdit,
		IdentityDelete: f.identityDelete,
		SSHHosts:       f.sshHosts,

		ProjectEdit:   f.projectEdit,
		ProjectDelete: f.projectDelete,
		AgentList:     f.agentList,
		AgentInstall:  f.agentInstall,
		AgentUpgrade:  f.agentUpgrade,

		ForwardList:      f.forwardList,
		ForwardWindow:    f.forwardWindow,
		ForwardStop:      f.forwardStop,
		ForwardOpen:      f.forwardOpen,
		WorkspacePort:    f.workspacePort,
		ProjectEditPorts: f.projectEditPorts,

		ProjectEditServices: f.projectEditFile("services"),
		ProjectEditTunnels:  f.projectEditFile("tunnels"),
		ProjectService:      f.projectService,
		ProjectTunnel:       f.projectTunnel,
		ProjectTunnels:      f.projectTunnels,

		ProfileShow:       f.profileShow,
		ProjectLock:       f.projectLock,
		ProfileLock:       f.profileLock,
		ProjectImportMise: f.projectImportMise,
		ProjectEditMise:   f.projectEditMise,
		ProfileEditMise:   f.profileEditMise,
	}
}

// expImage es la imagen cuyo ID repite el dígito d: «1» es sha256:111….
func expImage(d string) string { return "sha256:" + strings.Repeat(d, 64) }

// expShort es como la muestra el manager: los primeros 12 dígitos.
func expShort(d string) string { return strings.Repeat(d, 12) }

// expItem es la revisión de ws hacia dest; con f.mu tomado.
func (f *fake) expItem(ws, dest string, rollback bool) commands.ExperienceWorkspaceResult {
	cur := f.expOf[ws]
	if cur == "" {
		cur = "1"
	}
	item := commands.ExperienceWorkspaceResult{
		Workspace: ws, Status: commands.ExperiencePending,
		Source: commands.NewExperienceImage(expImage(cur)), Destination: commands.NewExperienceImage(expImage(dest)),
	}
	if f.expConflict[ws] {
		item.Conflicts = commands.ProfileExperienceConflicts{Tools: []string{"node"}}
	}
	switch f.state[ws] {
	case commands.WorkspaceRunning:
		item.Container = &commands.ExperienceContainer{ID: "c-" + ws, Running: true}
	case commands.WorkspaceStopped:
		item.Container = &commands.ExperienceContainer{ID: "c-" + ws}
	}
	if cur == dest && !rollback {
		item.Status = commands.ExperienceUpToDate
		return item
	}
	item.Diff = commands.NewExperienceDiff("1", "1", []string{"tool-" + dest}, []string{"tool-" + cur})
	return item
}

// expApply aplica item hacia dest; con f.mu tomado.
func (f *fake) expApply(item *commands.ExperienceWorkspaceResult, dest string) {
	ws := item.Workspace
	if err := f.expFail[ws]; err != nil {
		item.Status, item.Error = commands.ExperienceFailed, &commands.Error{Code: errorCode(err), Message: err.Error()}
		if ce, ok := commands.AsError(err); ok {
			item.Error = ce
		}
		return
	}
	cur := f.expOf[ws]
	if cur == "" {
		cur = "1"
	}
	f.expPrev[ws], f.expOf[ws] = cur, dest
	item.Status = commands.ExperienceUpdated
	if f.state[ws] != commands.WorkspaceNotCreated {
		f.state[ws] = commands.WorkspaceNotCreated
	}
}

func (f *fake) experienceUpgrade(ctx context.Context, opts commands.ExperienceOptions) (commands.ExperienceResult, error) {
	key := "upgrade " + opts.Target + " " + strings.Join(opts.Workspaces, ",")
	gate := "exp:" + opts.Target
	if opts.Yes {
		key += " yes"
		gate = "expyes:" + opts.Target
	}
	if !commands.PromptsDisabled(ctx) {
		if opts.Yes {
			return commands.ExperienceResult{}, errors.New("el manager aplica sin preguntas")
		}
		key += " ceded"
	}
	f.note(&f.expCalls, key)
	if err := f.wait(ctx, gate); err != nil {
		return commands.ExperienceResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if opts.Yes {
		if err := f.expBusy[opts.Target]; err != nil {
			return commands.ExperienceResult{}, err
		}
	}
	res := commands.ExperienceResult{DeletedImages: []string{}, Warnings: slices.Clone(f.expWarn[opts.Target])}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	for _, ws := range opts.Workspaces {
		res.Workspaces = append(res.Workspaces, f.expItem(ws, f.expLatest, false))
	}
	if err := f.expReviewErr[opts.Target]; err != nil {
		return res, err
	}
	if !opts.Yes {
		return res, nil
	}
	for _, item := range res.Workspaces {
		if item.HasConflicts() {
			return res, cmdErr("profile.experience_tool", item.Workspace+" declara node, que ya fija la experiencia; quítalas del perfil")
		}
	}
	var failed []string
	for i := range res.Workspaces {
		if res.Workspaces[i].Status == commands.ExperiencePending {
			f.expApply(&res.Workspaces[i], f.expLatest)
			if res.Workspaces[i].Status == commands.ExperienceFailed {
				failed = append(failed, res.Workspaces[i].Workspace)
			}
		}
	}
	if f.expCut[opts.Target] {
		return res, cmdErr("target.ssh_failed", "se cortó la conexión con "+opts.Target)
	}
	if len(failed) > 0 {
		return res, cmdErr("experience.upgrade_failed", "Workspaces fallidos ["+strings.Join(failed, ", ")+"]")
	}
	return res, nil
}

func (f *fake) experienceRollback(ctx context.Context, opts commands.ExperienceOptions) (commands.ExperienceResult, error) {
	if len(opts.Workspaces) != 1 || !commands.PromptsDisabled(ctx) {
		return commands.ExperienceResult{}, errors.New("el manager vuelve de a un workspace y sin preguntas")
	}
	ws := opts.Workspaces[0]
	key, gate := "rollback "+ws, "back:"+ws
	if opts.Yes {
		key, gate = key+" yes", "backyes:"+ws
	}
	f.note(&f.expCalls, key)
	if err := f.wait(ctx, gate); err != nil {
		return commands.ExperienceResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	res := commands.ExperienceResult{DeletedImages: []string{}, Warnings: []string{}}
	prev := f.expPrev[ws]
	if prev == "" {
		err := &commands.Error{Code: "experience.no_previous", Message: ws + " no tiene una experiencia anterior"}
		res.Workspaces = []commands.ExperienceWorkspaceResult{{Workspace: ws, Status: commands.ExperienceFailed, Error: err}}
		return res, err
	}
	item := f.expItem(ws, prev, true)
	res.Workspaces = []commands.ExperienceWorkspaceResult{item}
	if err := f.expReviewErr["back:"+ws]; err != nil {
		return res, err
	}
	if !opts.Yes {
		return res, nil
	}
	if item.HasConflicts() {
		return res, cmdErr("profile.experience_tool", ws+" declara node, que ya fija la experiencia; quítalas del perfil")
	}
	f.expApply(&res.Workspaces[0], prev)
	if res.Workspaces[0].Status == commands.ExperienceFailed {
		return res, cmdErr("experience.upgrade_failed", "Workspaces fallidos ["+ws+"]")
	}
	return res, nil
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// projectsLocked son los proyectos con sus workspaces; con f.mu tomado.
func (f *fake) projectsLocked() []commands.ProjectListItem {
	out := slices.Clone(f.projects)
	for i := range out {
		out[i].Tools = slices.Clone(out[i].Tools)
		if imp := out[i].Import; imp != nil {
			c := *imp
			out[i].Import = &c
		}
		out[i].Workspaces = nil
		for _, it := range f.items {
			if it.Project == out[i].ID {
				out[i].Workspaces = append(out[i].Workspaces, it.Workspace)
			}
		}
	}
	return out
}

func (f *fake) targetList(context.Context) (commands.TargetListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res commands.TargetListResult
	if err := f.admin().listErr; err != nil {
		return res, err
	}
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		t := commands.TargetListItem{ID: id, ThisMachine: id == f.thisMachine, Workspaces: []string{}, Root: "~/yoby"}
		if info := f.admin().targetInfo[id]; info != nil {
			t.SSH, t.Root = info.ssh, info.root
		}
		for _, it := range f.items {
			if it.Target == id {
				t.Workspaces = append(t.Workspaces, it.Workspace)
			}
		}
		res.Targets = append(res.Targets, t)
	}
	for _, it := range f.items {
		add(it.Target)
	}
	for _, id := range f.extraTargets {
		add(id)
	}
	slices.SortFunc(res.Targets, func(a, b commands.TargetListItem) int { return strings.Compare(a.ID, b.ID) })
	return res, nil
}

func (f *fake) identityList(context.Context) (commands.IdentityListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res commands.IdentityListResult
	for _, id := range f.idents {
		item := commands.IdentityListItem{ID: id, Projects: []string{}, Workspaces: []string{}}
		for _, p := range f.projects {
			if slices.Contains(p.Identities, id) {
				item.Projects = append(item.Projects, p.ID)
			}
		}
		item.Projects = append(item.Projects, f.admin().identProjects[id]...)
		for _, it := range f.items {
			if it.Identity == id {
				item.Workspaces = append(item.Workspaces, it.Workspace)
			}
		}
		if in := f.admin().identInfo[id]; in != nil {
			item.Git, item.Keys = in.git, in.keys
		}
		res.Identities = append(res.Identities, item)
	}
	return res, nil
}

func (f *fake) projectCreate(ctx context.Context, opts commands.ProjectCreateOptions) (commands.ProjectCreateResult, error) {
	what := "create:"
	if opts.Check {
		what = "check:"
	}
	f.note(&f.projCalls, what+opts.ID)
	if opts.Check && f.checkErr != nil {
		return commands.ProjectCreateResult{}, f.checkErr
	}
	f.mu.Lock()
	switch {
	case !slugRe.MatchString(opts.ID):
		f.mu.Unlock()
		_, perr := catalog.ParseID(opts.ID)
		return commands.ProjectCreateResult{}, cmdErr("project.invalid", perr.Error())
	case slices.ContainsFunc(f.projects, func(p commands.ProjectListItem) bool { return p.ID == opts.ID }):
		f.mu.Unlock()
		return commands.ProjectCreateResult{}, cmdErr("project.exists", "el proyecto "+opts.ID+" ya existe en el catálogo")
	}
	for _, id := range opts.Identities {
		if !slices.Contains(f.idents, id) {
			f.mu.Unlock()
			return commands.ProjectCreateResult{}, cmdErr("project.invalid_identity", "la identidad "+id+" no existe en el catálogo")
		}
	}
	for _, l := range opts.Labels {
		if !slugRe.MatchString(l) {
			f.mu.Unlock()
			return commands.ProjectCreateResult{}, cmdErr("project.invalid_label", "la label "+l+" va en minúsculas, números y guiones")
		}
	}
	f.mu.Unlock()
	if err := commands.CheckProjectRepos(opts.Repos, nil); err != nil {
		return commands.ProjectCreateResult{}, err
	}
	icon := "shapes:" + opts.ID
	if opts.SetIcon {
		style, _, _ := strings.Cut(opts.Icon, ":")
		if !slices.Contains(commands.IconStyles().Styles, style) {
			return commands.ProjectCreateResult{}, cmdErr("project.invalid_icon", "el estilo de ícono "+style+" no se admite")
		}
		icon = opts.Icon
	}
	res := commands.ProjectCreateResult{ID: opts.ID, Identities: opts.Identities, Labels: opts.Labels, Icon: icon}
	for _, r := range opts.Repos {
		name := strings.TrimSuffix(r[strings.LastIndexAny(r, "/:")+1:], ".git")
		res.Repositories = append(res.Repositories, commands.ProjectRepoSummary{Name: name, URL: r})
	}
	if opts.Check {
		return res, nil
	}
	if err := f.wait(ctx, "project:"+opts.ID); err != nil {
		return commands.ProjectCreateResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projOpts = append(f.projOpts, opts)
	f.projects = append(f.projects, commands.ProjectListItem{ID: opts.ID, Labels: opts.Labels, Icon: icon, Identities: opts.Identities, Repositories: res.Repositories})
	return res, nil
}

func (f *fake) workspaceCreate(ctx context.Context, opts commands.WorkspaceCreateOptions) (commands.WorkspaceCreateResult, error) {
	id := opts.ID
	f.mu.Lock()
	target := opts.Target
	if target == "" {
		target = f.thisMachine
	}
	var proj *commands.ProjectListItem
	for i := range f.projects {
		if f.projects[i].ID == opts.Project {
			proj = &f.projects[i]
		}
	}
	targets := map[string]bool{}
	for _, it := range f.items {
		targets[it.Target] = true
	}
	for _, t := range f.extraTargets {
		targets[t] = true
	}
	var err error
	switch {
	case !slugRe.MatchString(id):
		_, perr := catalog.ParseID(id)
		err = cmdErr("workspace.invalid", perr.Error())
	case slices.ContainsFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == id }):
		err = cmdErr("workspace.exists", "el workspace "+id+" ya existe en el catálogo (workspaces/"+id+".toml)")
	case strings.Contains(opts.Branch, "..") || strings.Contains(opts.Branch, " "):
		err = cmdErr("workspace.invalid_branch", "la rama "+opts.Branch+" no es válida")
	case proj == nil:
		err = cmdErr("project.not_found", "el proyecto "+opts.Project+" no existe en el catálogo")
	case opts.SetIcon && func() bool { _, perr := catalog.ParseIcon(opts.Icon); return perr != nil }():
		_, perr := catalog.ParseIcon(opts.Icon)
		err = cmdErr("workspace.invalid_icon", perr.Error())
	case !targets[target]:
		err = cmdErr("target.not_found", "el target "+target+" no existe en el catálogo")
	case len(proj.Identities) == 0:
		err = cmdErr("identity.none_allowed", "el proyecto "+proj.ID+" no permite ninguna identidad")
	case opts.Identity != "" && !slices.Contains(proj.Identities, opts.Identity):
		err = cmdErr("identity.not_allowed", "la identidad "+opts.Identity+" no está permitida por el proyecto "+proj.ID)
	}
	ident := opts.Identity
	if ident == "" && proj != nil && len(proj.Identities) > 0 {
		ident = proj.Identities[0]
	}
	// El ícono resuelto, como WorkspaceCreate (ADR-0042).
	icon := ""
	if proj != nil {
		style, _, _ := strings.Cut(proj.Icon, ":")
		icon = style + ":" + id
	}
	if opts.SetIcon {
		icon = opts.Icon
	}
	f.createIcons = append(f.createIcons, id+"="+opts.Icon)
	f.mu.Unlock()
	if opts.Check {
		f.note(&f.checks, id)
		if err := f.wait(ctx, "check:"+id); err != nil {
			return commands.WorkspaceCreateResult{}, err
		}
		if f.checkErr != nil {
			return commands.WorkspaceCreateResult{}, f.checkErr
		}
		if err != nil {
			return commands.WorkspaceCreateResult{}, err
		}
		return commands.WorkspaceCreateResult{Workspace: id, Project: opts.Project, Target: target, Identity: ident, Icon: icon}, nil
	}
	mark := ""
	if !commands.PromptsDisabled(ctx) {
		mark = " ceded"
	}
	f.note(&f.creates, id+mark)
	if err != nil {
		return commands.WorkspaceCreateResult{}, err
	}
	if err := f.wait(ctx, "create:"+id); err != nil {
		return commands.WorkspaceCreateResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	register := func() {
		var labels []string
		if proj != nil {
			labels = proj.Labels
		}
		f.items = append(f.items, commands.WorkspaceListItem{Workspace: id, Project: opts.Project, Labels: labels, Icon: icon, Target: target, Identity: ident, State: commands.WorkspaceUnchecked})
		f.state[id] = commands.WorkspaceStopped
	}
	if err := f.createErrOnce[id]; err != nil {
		delete(f.createErrOnce, id)
		if f.registerOnErr[id] {
			register()
		}
		return commands.WorkspaceCreateResult{}, err
	}
	if err := f.createErr[id]; err != nil {
		if f.registerOnErr[id] {
			register()
		}
		return commands.WorkspaceCreateResult{}, err
	}
	register()
	return commands.WorkspaceCreateResult{Workspace: id, Project: opts.Project, Target: target, Identity: ident, Icon: icon}, nil
}

func (f *fake) workspaceDelete(ctx context.Context, opts commands.WorkspaceDeleteOptions) (commands.WorkspaceDeleteResult, error) {
	id := opts.Workspace
	if !opts.JSON || !commands.PromptsDisabled(ctx) {
		return commands.WorkspaceDeleteResult{}, errors.New("el manager borra con JSON y sin preguntas")
	}
	key := "review:" + id
	if opts.Yes {
		key = "delete:" + id
		if opts.Discard {
			if opts.DiscardWork != id {
				return commands.WorkspaceDeleteResult{}, errors.New("descartar el trabajo pide el nombre del workspace")
			}
			key += " discard"
		} else if opts.Reviewed == nil {
			return commands.WorkspaceDeleteResult{}, errors.New("el manager borra lo que mostró su revisión")
		}
	}
	f.note(&f.deletes, key)
	if err := f.wait(ctx, strings.Fields(key)[0]); err != nil {
		return commands.WorkspaceDeleteResult{}, commands.WrapError(commands.CategoryGeneral, "workspace.delete_cancelled", "borrado cancelado: "+id+" no cambió", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.deleteErr[id]; err != nil {
		return commands.WorkspaceDeleteResult{}, err
	}
	i := slices.IndexFunc(f.items, func(it commands.WorkspaceListItem) bool { return it.Workspace == id })
	if i < 0 {
		return commands.WorkspaceDeleteResult{}, cmdErr("workspace.not_found", "el workspace "+id+" no existe en el catálogo")
	}
	res := f.review[id]
	res.Workspace, res.Project, res.Target = id, f.items[i].Project, f.items[i].Target
	if res.Container == "" {
		res.Container = commands.WorkspaceStopped
		if f.state[id] == commands.WorkspaceRunning {
			res.Container = commands.WorkspaceRunning
		}
	}
	res.AtRisk = res.WorkReview.AtRisk()
	if later, ok := f.reviewLater[id]; ok {
		// Lo que aparece después de la primera revisión.
		f.review[id] = later
	}
	if !opts.Yes {
		return res, nil
	}
	if res.AtRisk && !opts.Discard {
		return commands.WorkspaceDeleteResult{}, (&commands.Error{Category: commands.CategoryGeneral, Code: "workspace.unsaved_work", Message: id + " tiene trabajo que se perdería y no se borró"}).WithDetails(res)
	}
	if res.Container == commands.WorkspaceRunning {
		res.Container = commands.WorkspaceStopped
		f.state[id] = commands.WorkspaceStopped
	}
	if after, ok := f.afterStop[id]; ok && !opts.Discard && after.WorkReview.AtRisk() {
		res.WorkReview, res.AtRisk = after.WorkReview, true
		return commands.WorkspaceDeleteResult{}, (&commands.Error{Category: commands.CategoryGeneral, Code: "workspace.unsaved_work", Message: id + " cambió después de confirmar y no se borró nada: su contenedor queda apagado"}).WithDetails(res)
	}
	f.items = slices.Delete(f.items, i, i+1)
	delete(f.state, id)
	res.Deleted = true
	return res, nil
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
	m.every, m.netEvery, m.previewWait = 0, 0, 0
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
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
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

// La TUI llama solo a internal/commands (ADR-0038), y DefaultCommands conecta
// cada caso de uso, también los de crear y borrar.
func TestCommandsWiring(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(path, "/yoby/internal/") && path != "github.com/yohanyflores/yoby/internal/commands" {
				t.Errorf("%s importa %s", name, path)
			}
		}
	}
	v := reflect.ValueOf(DefaultCommands())
	for i := range v.NumField() {
		if v.Field(i).IsNil() {
			t.Errorf("DefaultCommands no conecta %s", v.Type().Field(i).Name)
		}
	}
	v = reflect.ValueOf(newFake().commands())
	for i := range v.NumField() {
		if v.Field(i).IsNil() {
			t.Errorf("el fake no conecta %s", v.Type().Field(i).Name)
		}
	}
}
