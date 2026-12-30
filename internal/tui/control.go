package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// El control del workspace (ADR-0045): el lugar fijo de un workspace en su
// ventana de kitty. Sus secciones de puertos e inbox, y la vista de ajustes, son
// las pestañas de la ficha: el control lleva dentro un modelo del manager con
// esa ficha abierta (control = true), que hace sus consultas y sus acciones.
// Lo demás (encabezado, repos, tareas y worktrees) sale de los comandos de
// yoby, como todo en la TUI.

// ctlSection es una sección del control.
type ctlSection int

const (
	secPorts ctlSection = iota
	secTasks
	secWorktrees
	secRepos
	secInbox
	secServices
	secTunnels
)

var ctlSections = []ctlSection{secPorts, secTasks, secWorktrees, secRepos, secInbox, secServices, secTunnels}

func (s ctlSection) String() string {
	return [...]string{"puertos", "tareas", "worktrees", "repos", "inbox", "servicios", "túneles"}[s]
}

// short es el nombre corto, para una pantalla donde no entran las siete.
func (s ctlSection) short() string {
	return [...]string{"puertos", "tareas", "wt", "repos", "inbox", "serv", "túneles"}[s]
}

// fichaTab es la pestaña de la ficha que hace de sección; false si la sección
// es propia del control.
func (s ctlSection) fichaTab() (fichaTab, bool) {
	switch s {
	case secPorts:
		return tabNetwork, true
	case secInbox:
		return tabInbox, true
	}
	return 0, false
}

// ctlEvery es cada cuánto el control vuelve a mirar el contenedor, los
// puertos y las tareas.
const ctlEvery = 5 * time.Second

// ctlRead es lo que se sabe de una consulta propia del control.
type ctlRead[T any] struct {
	seq     uint64
	loading bool
	loaded  bool
	err     *failure
	res     T
}

// ctlRetry es lo que falló en la conexión con el target en una sección: `t`,
// en esa sección, lo repite con la terminal cedida, para que se pueda pedir
// la passphrase. Un borrado no se repite: se vuelve a revisar y a confirmar.
type ctlRetry struct {
	what string
	run  func(ctx context.Context) tea.Msg
	// read, en vez de run, prepara otra vez la consulta de la sección sec:
	// con un número nuevo, para que su respuesta cuente.
	read func() func(ctx context.Context) tea.Msg
	sec  ctlSection
}

// ctlDialog es una ventana propia del control: el nombre de un worktree
// nuevo, la confirmación de un borrado o el menú de una sección.
type ctlDialog struct {
	// create, delete, menu, service-port (el número de un puerto), reset
	// (vaciar un servicio), production (abrir un túnel de producción) o
	// tunnel-delete (quitar uno del proyecto).
	purpose string
	title   string
	intro   []string
	text    string
	back    int
	// review es la revisión del borrado; menu, las acciones del puerto o del
	// archivo elegido, y at, la elegida del menú.
	review *commands.WorktreeDeleteResult
	menu   []menuItem
	at     int
	// item es el servicio o el túnel de la ventana; danger, que va en rojo.
	item   string
	danger bool
	// reset y tunnel son lo que se muestra al confirmar: el comando no hace
	// otra cosa.
	reset  *commands.ServiceResetResult
	tunnel *commands.TunnelInfo
	// tail son las últimas líneas de intro, la pregunta: siempre a la vista,
	// aunque la revisión no entre.
	tail int
	// off es la primera línea a la vista de una revisión que no entra; maxOff,
	// la última posible, que fija la vista.
	off, maxOff int
}

// typed dice si la ventana tiene una entrada de texto.
func (d *ctlDialog) typed() bool {
	return d.purpose == "create" || d.purpose == "service-port" || d.review != nil && d.review.AtRisk
}

// controlModel es el control de un workspace.
type controlModel struct {
	in *model
	ws string
	// sec es la sección a la vista; settings, la vista de ajustes abierta.
	sec      ctlSection
	settings bool
	rows     map[ctlSection]int
	seq      uint64
	every    time.Duration

	head struct {
		read       ctlRead[commands.WorkspaceListItem]
		experience ctlRead[string]
	}
	tasks ctlRead[commands.TaskListResult]
	wts   ctlRead[commands.WorktreeListResult]
	repos ctlRead[commands.WorkspaceReposResult]
	svcs  ctlRead[commands.ServiceListResult]
	tuns  ctlRead[commands.TunnelListResult]
	// logs es la salida del servicio a la vista; nil, la lista.
	logs *ctlLogs
	// compose son los archivos de compose a la vista; nil, la lista.
	compose *ctlCompose
	// viewNote dice cómo terminó copiar lo que está a la vista.
	viewNote *note
	// busy es lo que se está haciendo con un servicio o un túnel, por su
	// clave: los demás de la sección siguen disponibles.
	busy map[string]string
	// painted dice que los tabs pueden estar en rojo, y painting, que se
	// están pintando.
	painted, painting bool
	// reopened es el arranque del contenedor cuyos túneles ya se volvieron a
	// abrir; reopening, que se están abriendo.
	reopened  string
	reopening bool
	// tried son los que ya se intentaron, como «arranque túnel».
	tried map[string]bool

	notice map[ctlSection][]note
	acting map[ctlSection]bool
	dlg    *ctlDialog
	retry  map[ctlSection]*ctlRetry
	// selectWT es el worktree recién creado: la próxima lista lo elige, para
	// que ⏎ abra ese.
	selectWT string
	// selectTun es el túnel recién guardado: la próxima lista lo elige.
	selectTun string
	// targets es el último túnel visto detrás de cada puerto reenviado; nil
	// hasta la primera consulta.
	targets map[uint16]portTarget
}

// Mensajes del control.
type (
	ctlTickMsg   struct{}
	ctlListedMsg struct {
		seq  uint64
		item commands.WorkspaceListItem
		err  error
	}
	ctlExpMsg struct {
		seq     uint64
		version string
		err     error
	}
	ctlTasksMsg struct {
		seq uint64
		res commands.TaskListResult
		err error
	}
	ctlWorktreesMsg struct {
		seq uint64
		res commands.WorktreeListResult
		err error
	}
	ctlReposMsg struct {
		seq uint64
		res commands.WorkspaceReposResult
		err error
	}
	// ctlDoneMsg es el resultado de una acción del control.
	ctlDoneMsg struct {
		sec    ctlSection
		notice []note
		// retry es la acción, si falló en la conexión con el target.
		retry *ctlRetry
		// reload son las secciones que hay que volver a leer.
		reload []ctlSection
		// created es el worktree que se acaba de crear.
		created string
		// item es la clave de busy que termina; vacía, la sección entera.
		item string
		// err es el fallo de una acción de actItem.
		err error
	}
	// ctlReviewedMsg es la revisión de un borrado de worktree.
	ctlReviewedMsg struct {
		name string
		res  commands.WorktreeDeleteResult
		err  error
	}
)

// RunControl muestra el control de ws en la terminal hasta Ctrl+C o hasta que
// se cierra el tab. Antes hace las comprobaciones y toma el candado del
// control, que suelta al salir.
func RunControl(ctx context.Context, ws string) error {
	lease, err := commands.ControlStart(ctx, ws)
	if err != nil {
		return err
	}
	defer lease.Release()
	return runControl(ctx, DefaultCommands(), lease.Workspace, os.Stdin, os.Stdout)
}

func runControl(parent context.Context, cmds Commands, ws string, in io.Reader, out io.Writer) error {
	c := newControl(context.WithoutCancel(parent), cmds, ws)
	p := tea.NewProgram(c, tea.WithoutSignalHandler(), tea.WithInput(in), tea.WithOutput(out))
	c.in.send = p.Send

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case s := <-sigs:
				// Con la terminal cedida, Ctrl+C cancela solo lo que
				// preguntaba.
				if s == os.Interrupt {
					if ok, _ := c.in.ceding.interrupt(); ok {
						continue
					}
				}
				c.in.cancel()
				go p.Send(shutdownMsg{})
			}
		}
	}()
	_, err := p.Run()
	c.in.cancel()
	c.in.inflight.close()
	c.unpaint(context.WithoutCancel(parent))
	return err
}

// unpaint devuelve su color a los tabs al salir: sin un control vivo nadie
// quitaría la señal.
func (c *controlModel) unpaint(ctx context.Context) {
	if !c.painted || c.in.cmds.TabColor == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = c.in.cmds.TabColor(ctx, c.ws, false)
}

func newControl(ctx context.Context, cmds Commands, ws string) *controlModel {
	in := newModel(ctx, cmds)
	in.control, in.loaded = true, true
	in.mode, in.selected, in.chosen = modeFicha, ws, true
	in.entries[ws] = &entry{id: ws, state: commands.WorkspaceUnchecked}
	in.visits = 1
	in.ficha = &ficha{ws: ws, visit: 1, tab: tabNetwork, follow: true, tabs: map[fichaTab]*tabState{}}
	c := &controlModel{
		in: in, ws: ws, every: ctlEvery, rows: map[ctlSection]int{},
		notice: map[ctlSection][]note{}, acting: map[ctlSection]bool{}, retry: map[ctlSection]*ctlRetry{},
		busy: map[string]string{}, tried: map[string]bool{}, painted: true,
	}
	in.tunnelAt, in.tunnelPort, in.servicePort = c.tunnelAt, c.tunnelPort, c.servicePort
	return c
}

func (c *controlModel) Init() tea.Cmd {
	c.in.netEvery = c.every
	return tea.Batch(tea.RequestImageSupport, c.readHead(true),
		c.in.readTab(tabNetwork, false), c.in.readTab(tabInbox, false),
		c.readTasks(), c.readWorktrees(), c.readRepos(), c.readServices(), c.readTunnels(), c.tick())
}

func (c *controlModel) tick() tea.Cmd {
	if c.every == 0 {
		return nil
	}
	return tea.Tick(c.every, func(time.Time) tea.Msg { return ctlTickMsg{} })
}

// ctx es el contexto de lo que corre detrás del control: sin preguntas
// (ADR-0038).
func (c *controlModel) ctx() context.Context { return commands.WithoutPrompts(c.in.ctx) }

func (c *controlModel) next() uint64 {
	c.seq++
	return c.seq
}

// entry es lo que el control sabe del workspace.
func (c *controlModel) entry() *entry { return c.in.entries[c.ws] }

// readHead consulta el estado del workspace en su target. La primera vez,
// sin consultar el target: para saber cuál es.
func (c *controlModel) readHead(first bool) tea.Cmd {
	r := &c.head.read
	if r.loading {
		return nil
	}
	seq := c.next()
	r.seq, r.loading = seq, true
	ws, cmds, ctx := c.ws, c.in.cmds, c.ctx()
	target := c.entry().target
	return c.in.background(func() tea.Msg {
		opts := commands.WorkspaceListOptions{Target: target}
		if first || target == "" {
			opts = commands.WorkspaceListOptions{NoState: true}
		}
		res, err := cmds.Workspaces(ctx, opts)
		msg := ctlListedMsg{seq: seq, err: err}
		if err == nil {
			for _, it := range res.Workspaces {
				if it.Workspace == ws {
					msg.item = it
				}
			}
			if len(res.TargetErrors) > 0 {
				e := res.TargetErrors[0]
				msg.err = commands.NewError(commands.CategoryGeneral, e.Code, e.Message)
			}
		}
		return msg
	})
}

// readExperience lee una vez la experiencia del workspace, para el
// encabezado.
func (c *controlModel) readExperience() tea.Cmd {
	seq := c.next()
	c.head.experience.seq, c.head.experience.loading = seq, true
	ws, cmds, ctx, target := c.ws, c.in.cmds, c.ctx(), c.entry().target
	return c.in.background(func() tea.Msg {
		res, err := cmds.ExperienceUpgrade(ctx, commands.ExperienceOptions{Workspaces: []string{ws}, Target: target, SourceOnly: true})
		msg := ctlExpMsg{seq: seq, err: err}
		if err == nil && len(res.Workspaces) > 0 {
			msg.version = shortImage(res.Workspaces[0].SourceText())
		}
		return msg
	})
}

func (c *controlModel) readTasks() tea.Cmd {
	if c.tasks.loading || c.in.cmds.TaskList == nil {
		return nil
	}
	return c.background(c.tasksRead())
}

// tasksRead prepara una consulta de las tareas, sin correrla.
func (c *controlModel) tasksRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	c.tasks.seq, c.tasks.loading = seq, true
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.TaskList(ctx, commands.TaskListOptions{Workspace: ws})
		return ctlTasksMsg{seq: seq, res: res, err: err}
	}
}

func (c *controlModel) readWorktrees() tea.Cmd {
	if c.in.cmds.WorktreeList == nil {
		return nil
	}
	return c.background(c.worktreesRead())
}

func (c *controlModel) worktreesRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	c.wts.seq, c.wts.loading = seq, true
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.WorktreeList(ctx, commands.WorktreeListOptions{Workspace: ws})
		return ctlWorktreesMsg{seq: seq, res: res, err: err}
	}
}

// background corre run sin preguntas.
func (c *controlModel) background(run func(ctx context.Context) tea.Msg) tea.Cmd {
	ctx := c.ctx()
	return c.in.background(func() tea.Msg { return run(ctx) })
}

// readFailed deja que `t` repita, con la terminal cedida, la consulta de la
// sección s que falló en la conexión con el target; una que responde bien
// quita ese reintento.
func (c *controlModel) readFailed(s ctlSection, err *failure, what string, read func() func(ctx context.Context) tea.Msg) {
	switch r := c.retry[s]; {
	case err != nil && err.code == "target.ssh_failed":
		c.retry[s] = &ctlRetry{what: what, read: read, sec: s}
	case r != nil && r.read != nil:
		delete(c.retry, s)
	}
}

// readRepos lee los repos: al abrir, con `r` y después de cambiar los
// worktrees, nunca solo (cada lectura arranca el contenedor de Git).
func (c *controlModel) readRepos() tea.Cmd {
	if c.in.cmds.Repos == nil {
		return nil
	}
	return c.background(c.reposRead())
}

func (c *controlModel) reposRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	c.repos.seq, c.repos.loading = seq, true
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.Repos(ctx, commands.WorkspaceReposOptions{Workspace: ws})
		return ctlReposMsg{seq: seq, res: res, err: err}
	}
}

// store guarda una respuesta si es la última consulta.
func store[T any](r *ctlRead[T], seq uint64, res T, err error) bool {
	if r.seq != seq {
		return false
	}
	r.loading = false
	if err != nil {
		r.err = newFailure("", err, false, nil)
		return true
	}
	r.err, r.loaded, r.res = nil, true, res
	return true
}

func (c *controlModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Lo que responde el inbox no abre una ventana sobre otra sección.
	c.in.away = c.settings || c.sec != secInbox || c.dlg != nil
	cmd := tea.Batch(c.update(msg), c.in.syncPreview())
	if c.in.quitting && !c.in.busy() {
		return c, tea.Quit
	}
	return c, cmd
}

func (c *controlModel) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// Una tecla entre dos clics los separa.
		c.in.lastClick.id = ""
		return c.key(msg)
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		return c.mouse(msg)
	case shutdownMsg:
		return tea.Quit
	case ctlTickMsg:
		return tea.Batch(c.readHead(false), c.readTasks(), c.readServices(), c.readTunnels(), c.readLogs(), c.tick())
	case ctlListedMsg:
		r := &c.head.read
		if r.seq != msg.seq {
			return nil
		}
		r.loading = false
		e := c.entry()
		before, opened := e.state, r.res.LastOpened
		if msg.item.Workspace != "" {
			r.loaded, r.res = true, msg.item
			e.project, e.target, e.identity, e.icon = msg.item.Project, msg.item.Target, msg.item.Identity, msg.item.Icon
			e.state = msg.item.State
		}
		if msg.err != nil {
			r.err = newFailure("", msg.err, false, nil)
			e.state = commands.WorkspaceUnknown
		} else {
			r.err = nil
		}
		var cmds []tea.Cmd
		if e.icon != "" || e.project != "" {
			cmds = append(cmds, c.in.requestIcon(c.in.wsIcon(e)))
		}
		// La primera lectura solo dice el target: ahora, su estado y su
		// experiencia.
		if msg.item.Workspace != "" && msg.item.State == commands.WorkspaceUnchecked {
			cmds = append(cmds, c.readHead(false))
			if !c.head.experience.loading && !c.head.experience.loaded {
				cmds = append(cmds, c.readExperience())
			}
		} else if msg.err == nil && before != commands.WorkspaceUnchecked && !c.head.experience.loading &&
			(e.state != before || !sameTime(opened, msg.item.LastOpened) || c.head.experience.err != nil) {
			// Otro estado del contenedor, otra apertura (recreado con otra
			// experiencia) o una lectura que falló: se vuelve a leer.
			cmds = append(cmds, c.readExperience())
		}
		return tea.Batch(cmds...)
	case ctlExpMsg:
		if c.head.experience.seq == msg.seq {
			store(&c.head.experience, msg.seq, msg.version, msg.err)
		}
	case ctlTasksMsg:
		if store(&c.tasks, msg.seq, msg.res, msg.err) {
			c.clampRow(secTasks)
			c.readFailed(secTasks, c.tasks.err, "consultar las tareas", c.tasksRead)
		}
	case ctlWorktreesMsg:
		if store(&c.wts, msg.seq, msg.res, msg.err) {
			if c.selectWT != "" && c.wts.err == nil {
				for i, w := range c.wts.res.Worktrees {
					if w.Name == c.selectWT {
						c.rows[secWorktrees] = i
					}
				}
				c.selectWT = ""
			}
			c.clampRow(secWorktrees)
			c.readFailed(secWorktrees, c.wts.err, "consultar los worktrees", c.worktreesRead)
		}
	case ctlReposMsg:
		if store(&c.repos, msg.seq, msg.res, msg.err) {
			c.clampRow(secRepos)
			c.readFailed(secRepos, c.repos.err, "consultar los repos", c.reposRead)
		}
	case ctlServicesMsg:
		if store(&c.svcs, msg.seq, msg.res, msg.err) {
			c.clampRow(secServices)
			c.readFailed(secServices, c.svcs.err, "consultar los servicios", c.servicesRead)
		}
	case ctlLogsMsg:
		if c.logs != nil {
			if store(&c.logs.read, msg.seq, msg.res, msg.err) && msg.err != nil {
				c.readFailed(secServices, c.logs.read.err, "leer la salida de "+c.logs.service, c.logsRead)
			}
		}
	case ctlCopiedMsg:
		c.viewNote = &msg.note
	case ctlComposeMsg:
		c.composeListed(msg)
	case ctlResetReviewedMsg:
		c.resetReviewed(msg)
	case ctlTunnelsMsg:
		return c.tunnelsListed(msg)
	case ctlPaintedMsg:
		c.painting = false
		if !msg.red && msg.err == nil {
			c.painted = false
		}
	case ctlReopenedMsg:
		return c.tunnelsReopened(msg)
	case ctlDoneMsg:
		if msg.item != "" {
			delete(c.busy, msg.item)
		} else {
			c.acting[msg.sec] = false
		}
		c.notice[msg.sec] = msg.notice
		if msg.created != "" {
			c.selectWT = msg.created
		}
		if msg.retry != nil {
			c.retry[msg.sec] = msg.retry
		}
		var cmds []tea.Cmd
		for _, s := range msg.reload {
			cmds = append(cmds, c.reload(s))
		}
		return tea.Batch(cmds...)
	case editMiseDoneMsg:
		return c.servicesEdited(msg)
	case ctlReviewedMsg:
		c.acting[secWorktrees] = false
		if msg.err != nil {
			done := failed(msg.err, "revisar el borrado de "+msg.name, c.reviewRun(msg.name))
			c.notice[secWorktrees] = done.notice
			if done.retry != nil {
				c.retry[secWorktrees] = done.retry
			}
			return nil
		}
		c.dlg = deleteDialog(msg.res)
	default:
		// Lo de la ficha (puertos, inbox, ajustes y sus ventanas), los íconos y
		// el tamaño: el modelo de adentro.
		if sz, ok := msg.(tea.WindowSizeMsg); ok {
			c.in.width, c.in.height = sz.Width, sz.Height
			return nil
		}
		cmd := c.in.update(msg)
		if _, ok := msg.(fichaReadMsg); ok {
			cmd = tea.Batch(cmd, c.followPorts())
		}
		return cmd
	}
	return nil
}

// reload vuelve a leer la sección s.
func (c *controlModel) reload(s ctlSection) tea.Cmd {
	switch s {
	case secTasks:
		return c.readTasks()
	case secWorktrees:
		return c.readWorktrees()
	case secRepos:
		return c.readRepos()
	case secServices:
		return c.reread(&c.svcs.loading, c.servicesRead)
	case secTunnels:
		return c.reread(&c.tuns.loading, c.tunnelsRead)
	}
	if t, ok := s.fichaTab(); ok {
		return c.in.readTab(t, false)
	}
	return nil
}

// act corre una acción de la sección s en segundo plano, sin preguntas.
func (c *controlModel) act(s ctlSection, run func(ctx context.Context) ctlDoneMsg) tea.Cmd {
	c.acting[s], c.notice[s] = true, nil
	delete(c.retry, s)
	ctx := c.ctx()
	return c.in.background(func() tea.Msg {
		msg := run(ctx)
		msg.sec = s
		return msg
	})
}

// reread vuelve a leer aunque haya una consulta en curso: empezó antes de la
// acción que acaba de terminar, y su respuesta ya no cuenta.
func (c *controlModel) reread(loading *bool, read func() func(ctx context.Context) tea.Msg) tea.Cmd {
	*loading = false
	return c.background(read())
}

// actItem corre una acción sobre el servicio o el túnel key, sin bloquear los
// demás. Si falla en la conexión con el target, `t` la repite con la terminal
// cedida.
func (c *controlModel) actItem(s ctlSection, key, doing, what string, run func(ctx context.Context) ctlDoneMsg) tea.Cmd {
	c.busy[key], c.notice[s] = doing, nil
	delete(c.retry, s)
	var again func(ctx context.Context) tea.Msg
	again = func(ctx context.Context) tea.Msg {
		msg := run(ctx)
		if msg.err != nil {
			f := failed(msg.err, what, again)
			msg.notice, msg.retry = f.notice, f.retry
		}
		msg.sec, msg.item = s, key
		return msg
	}
	return c.background(again)
}

// failed arma el resultado de una acción que falló; si fue en la conexión
// con el target, `t` la repite con la terminal cedida.
func failed(err error, what string, again func(ctx context.Context) tea.Msg) ctlDoneMsg {
	msg := ctlDoneMsg{notice: []note{errNote(err)}}
	if errorCode(err) == "target.ssh_failed" {
		msg.retry = &ctlRetry{what: what, run: again}
		msg.notice = append(msg.notice, note{st: sSub, text: "t conecta en esta terminal y repite: " + what + "."})
	}
	return msg
}

// cede repite la acción de retry con la terminal cedida (ADR-0038): lo que
// pregunte, como la passphrase de la llave del target, pregunta aquí.
func (c *controlModel) cede(s ctlSection, r *ctlRetry) tea.Cmd {
	delete(c.retry, s)
	if r.read != nil {
		r = &ctlRetry{what: r.what, run: r.read()}
	}
	ctx, cancel := context.WithCancel(c.in.ctx)
	run := &cededRun{intro: "yoby: " + r.what + " en esta terminal; Ctrl+C lo cancela.\n", ceding: c.in.ceding, cancel: cancel}
	var msg tea.Msg
	run.run = func(io.Writer) { msg = r.run(ctx) }
	exec := tea.Exec
	if c.in.execRun != nil {
		exec = c.in.execRun
	}
	return exec(run, func(error) tea.Msg {
		cancel()
		return msg
	})
}

// rowCount es cuántas filas elegibles tiene la sección propia s.
func (c *controlModel) rowCount(s ctlSection) int {
	// Tras una consulta fallida no hay filas: la vista solo muestra el
	// fallo, y nada actúa sobre lo de antes.
	switch {
	case s == secTasks && c.tasks.err == nil:
		return len(c.tasks.res.Tasks)
	case s == secWorktrees && c.wts.err == nil:
		return len(c.wts.res.Worktrees)
	case s == secRepos && c.repos.err == nil:
		n := 0
		for _, r := range c.repos.res.Repos {
			n += 1 + len(r.Checkouts) + len(r.OtherBranches)
			if r.Stashes > 0 {
				n++
			}
		}
		return n
	case s == secServices && c.svcs.err == nil:
		return len(c.svcs.res.Services)
	case s == secTunnels && c.tuns.err == nil:
		return len(c.tuns.res.Tunnels)
	}
	return 0
}

func (c *controlModel) clampRow(s ctlSection) {
	c.rows[s] = min(max(0, c.rows[s]), max(0, c.rowCount(s)-1))
}

// show pone a la vista la sección s; si es de la ficha, sin perder lo que ya
// consultó (la base de «al aparecer» sigue).
func (c *controlModel) show(s ctlSection) tea.Cmd {
	f := c.in.ficha
	if _, ok := c.sec.fichaTab(); ok && !c.settings {
		c.rows[c.sec] = f.row
	}
	c.sec, c.settings = s, false
	t, ok := s.fichaTab()
	if !ok {
		if s == secServices {
			return c.readLogs()
		}
		return nil
	}
	f.tab, f.row, f.top, f.follow = t, c.rows[s], 0, true
	if t == tabInbox {
		// La lista pudo cambiar mientras se veía otra sección.
		f.row = f.state(t).inboxRow(f.row)
	}
	if st := f.state(t); !st.loaded && !st.loading && !st.off {
		return c.in.readTab(t, false)
	}
	return nil
}

// openSettings abre la vista de ajustes: la pestaña de la ficha.
func (c *controlModel) openSettings() tea.Cmd {
	f := c.in.ficha
	if _, ok := c.sec.fichaTab(); ok {
		c.rows[c.sec] = f.row
	}
	c.settings = true
	f.tab, f.row, f.top, f.follow = tabSettings, 0, 0, true
	return c.in.readTab(tabSettings, false)
}

// fichaSection dice si lo que está a la vista es de la ficha.
func (c *controlModel) fichaSection() bool {
	_, ok := c.sec.fichaTab()
	return ok || c.settings
}

func (c *controlModel) key(k tea.KeyPressMsg) tea.Cmd {
	in := c.in
	s := k.String()
	if s == "ctrl+c" {
		in.cancel()
		return tea.Quit
	}
	// Las ventanas, primero: la del control, las de la ficha y el selector
	// de carpetas.
	if c.dlg != nil {
		return c.keyDialog(k)
	}
	if in.picking() {
		return in.keyPicker(k)
	}
	if in.ficha.dlg != nil {
		return in.keyDialog(k)
	}
	if in.mode == modeForm {
		// Mientras guarda no se escribe ni se cierra.
		if in.form.busy {
			return nil
		}
		return in.keyForm(k)
	}
	if c.settings {
		switch s {
		case "esc", "a", "left", "h":
			return c.show(c.sec)
		case "up", "down", "j", "k", "pgup", "pgdown", "enter", "r", "t":
			return in.keyFicha(k)
		}
		return nil
	}
	if c.sec == secServices && (c.logs != nil || c.compose != nil) {
		c.viewNote = nil
		key := c.keyLogs
		if c.logs == nil {
			key = c.keyCompose
		}
		if cmd, ok := key(s); ok {
			return cmd
		}
	}
	switch s {
	case "right", "l", "tab":
		i := slices.Index(ctlSections, c.sec)
		return c.show(ctlSections[(i+1)%len(ctlSections)])
	case "left", "h", "shift+tab":
		i := slices.Index(ctlSections, c.sec)
		return c.show(ctlSections[(i+len(ctlSections)-1)%len(ctlSections)])
	case "1", "2", "3", "4", "5", "6", "7":
		return c.show(ctlSections[int(s[0]-'1')])
	case "a":
		return c.openSettings()
	case "t":
		if r := c.retry[c.sec]; r != nil {
			return c.cede(c.sec, r)
		}
	}
	if c.fichaSection() {
		switch s {
		case "up", "down", "j", "k", "pgup", "pgdown", "enter", "r", "t":
			return in.keyFicha(k)
		case "m", "space":
			title, items := "acciones del puerto", in.portActions()
			if c.sec == secInbox {
				title, items = "acciones del inbox", in.inboxActions()
			}
			if len(items) > 0 {
				c.dlg = &ctlDialog{purpose: "menu", title: title, menu: items}
			}
		case "c", "y", "Y", "u", "p":
			return in.keyInbox(s)
		}
		return nil
	}
	switch s {
	case "up", "k":
		c.rows[c.sec] = max(0, c.rows[c.sec]-1)
	case "down", "j":
		c.rows[c.sec] = min(c.rows[c.sec]+1, max(0, c.rowCount(c.sec)-1))
	case "r":
		return c.reload(c.sec)
	case "enter":
		return c.enter()
	case "n":
		if c.sec == secWorktrees && !c.acting[secWorktrees] {
			c.dlg = &ctlDialog{purpose: "create", title: "nuevo worktree",
				intro: []string{"Nombre del worktree, que es también el de su rama (vacío cancela):"}}
		}
	case "d":
		if w := c.selectedWT(); w != "" && !c.acting[secWorktrees] {
			return c.reviewDelete(w)
		}
	case "m", "space":
		title, items := "acciones del servicio", c.serviceActions()
		if c.sec == secTunnels {
			title, items = "acciones del túnel", c.tunnelActions()
		}
		if len(items) > 0 {
			c.dlg = &ctlDialog{purpose: "menu", title: title, menu: items}
		}
		return nil
	}
	return c.itemKey(s)
}

// itemKey hace la acción con la tecla s del servicio o del túnel elegido.
func (c *controlModel) itemKey(s string) tea.Cmd {
	if svc := c.selectedService(); svc != nil && s == "o" {
		return c.doService("svc:logs:" + svc.Name)
	}
	if id := keyAction(c.serviceActions(), s); id != "" {
		return c.doService(id)
	}
	if id := keyAction(c.tunnelActions(), s); id != "" {
		return c.doTunnel(id)
	}
	return nil
}

func (c *controlModel) selectedTask() *commands.TaskListItem {
	i := c.rows[secTasks]
	if c.sec != secTasks || i < 0 || i >= c.rowCount(secTasks) {
		return nil
	}
	return &c.tasks.res.Tasks[i]
}

// enter corre la tarea o abre el worktree elegido.
func (c *controlModel) enter() tea.Cmd {
	switch c.sec {
	case secTasks:
		if t := c.selectedTask(); t != nil && !c.acting[secTasks] && !c.stopped(secTasks) {
			return c.runTask(t.Name)
		}
	case secWorktrees:
		if w := c.selectedWT(); w != "" && !c.acting[secWorktrees] && !c.stopped(secWorktrees) {
			return c.openWorktree(w)
		}
	case secServices, secTunnels:
		return c.itemKey("enter")
	}
	return nil
}

// stopped avisa en la sección s, en vez de intentarlo, que lo que necesita
// el contenedor no se puede hacer: está apagado o no existe.
func (c *controlModel) stopped(s ctlSection) bool {
	switch c.entry().state {
	case commands.WorkspaceStopped, commands.WorkspaceNotCreated:
		c.notice[s] = []note{{st: sWarn, text: "El contenedor de " + c.ws + " no está en marcha: ábrelo con yoby open " + c.ws + "."}}
		return true
	}
	return false
}

func (c *controlModel) selectedWT() string {
	i := c.rows[secWorktrees]
	// Hasta que llega la lista con el recién creado, nada está elegido.
	if c.sec != secWorktrees || c.selectWT != "" || i < 0 || i >= c.rowCount(secWorktrees) {
		return ""
	}
	return c.wts.res.Worktrees[i].Name
}

// runTask corre una tarea como `yoby task run`.
func (c *controlModel) runTask(name string) tea.Cmd {
	ws, cmds := c.ws, c.in.cmds
	var run func(ctx context.Context) tea.Msg
	run = func(ctx context.Context) tea.Msg {
		res, err := cmds.TaskRun(ctx, commands.TaskRunOptions{Workspace: ws, Task: name})
		if err != nil {
			msg := failed(err, "correr "+name, run)
			msg.sec = secTasks
			return msg
		}
		return ctlDoneMsg{sec: secTasks, notice: []note{{st: sOK, text: res.Text()}}, reload: []ctlSection{secTasks}}
	}
	return c.act(secTasks, func(ctx context.Context) ctlDoneMsg { return run(ctx).(ctlDoneMsg) })
}

// openWorktree abre el worktree como `yoby worktree open`.
func (c *controlModel) openWorktree(name string) tea.Cmd {
	ws, cmds := c.ws, c.in.cmds
	var run func(ctx context.Context) tea.Msg
	run = func(ctx context.Context) tea.Msg {
		res, err := cmds.WorktreeOpen(ctx, commands.WorktreeOpenOptions{Workspace: ws, Name: name})
		if err != nil {
			msg := failed(err, "abrir "+name, run)
			msg.sec = secWorktrees
			return msg
		}
		return ctlDoneMsg{sec: secWorktrees, notice: []note{{st: sOK, text: res.Text()}}, reload: []ctlSection{secWorktrees}}
	}
	return c.act(secWorktrees, func(ctx context.Context) ctlDoneMsg { return run(ctx).(ctlDoneMsg) })
}

// createWorktree crea un worktree como `yoby worktree create`, y vuelve a
// leer los worktrees y los repos.
func (c *controlModel) createWorktree(name string) tea.Cmd {
	ws, cmds := c.ws, c.in.cmds
	var run func(ctx context.Context) tea.Msg
	run = func(ctx context.Context) tea.Msg {
		res, err := cmds.WorktreeCreate(ctx, commands.WorktreeCreateOptions{Workspace: ws, Name: name})
		if err != nil {
			msg := failed(err, "crear "+name, run)
			msg.sec, msg.reload = secWorktrees, []ctlSection{secWorktrees}
			return msg
		}
		return ctlDoneMsg{sec: secWorktrees, reload: []ctlSection{secWorktrees, secRepos}, created: res.Worktree,
			notice: []note{{st: sOK, text: fmt.Sprintf("Worktree %s creado en la rama %s: ⏎ lo abre.", res.Worktree, res.Worktree)}}}
	}
	return c.act(secWorktrees, func(ctx context.Context) ctlDoneMsg { return run(ctx).(ctlDoneMsg) })
}

// reviewDelete revisa el borrado de un worktree, como `yoby worktree delete`
// sin --yes: nada se borra hasta confirmar.
func (c *controlModel) reviewDelete(name string) tea.Cmd {
	c.acting[secWorktrees], c.notice[secWorktrees] = true, nil
	delete(c.retry, secWorktrees)
	return c.background(c.reviewRun(name))
}

func (c *controlModel) reviewRun(name string) func(ctx context.Context) tea.Msg {
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.WorktreeDelete(ctx, commands.WorktreeDeleteOptions{Workspace: ws, Name: name, JSON: true})
		return ctlReviewedMsg{name: name, res: res, err: err}
	}
}

// deleteDialog es la confirmación del borrado: con trabajo en riesgo, hay
// que escribir el nombre del worktree.
func deleteDialog(r commands.WorktreeDeleteResult) *ctlDialog {
	d := &ctlDialog{purpose: "delete", title: "borrar el worktree " + r.Worktree, review: &r}
	d.intro = append(d.intro, strings.Split(strings.TrimSpace(worktreeReview(r)), "\n")...)
	d.intro = append(d.intro, "")
	d.tail = 2
	if r.AtRisk {
		d.intro = append(d.intro, "Se perdería trabajo. Escribe "+r.Worktree+" para borrarlo (vacío cancela):")
	} else {
		d.intro = append(d.intro, "⏎ lo borra con sus ramas y su sesión; esc no borra nada.")
	}
	return d
}

// worktreeReview es lo que se borraría, como lo dice el CLI, sin la última
// línea, que es del CLI.
func worktreeReview(r commands.WorktreeDeleteResult) string {
	text := r.Text()
	if i := strings.LastIndex(text, "No se borró nada"); i >= 0 {
		text = text[:i]
	}
	return text
}

// deleteWorktree borra lo confirmado.
func (c *controlModel) deleteWorktree(r commands.WorktreeDeleteResult, typed string) tea.Cmd {
	ws, cmds := c.ws, c.in.cmds
	name := r.Worktree
	review := c.reviewRun(name)
	run := func(ctx context.Context) tea.Msg {
		opts := commands.WorktreeDeleteOptions{Workspace: ws, Name: name, Yes: true, JSON: true}
		if r.AtRisk {
			opts.Discard, opts.DiscardWork = true, typed
		}
		res, err := cmds.WorktreeDelete(ctx, opts)
		reload := []ctlSection{secWorktrees, secRepos}
		if err != nil {
			// Un corte no repite el borrado: `t` vuelve a revisar, y hay que
			// confirmar otra vez.
			msg := failed(err, "revisar el borrado de "+name, review)
			msg.sec, msg.reload = secWorktrees, reload
			return msg
		}
		if !res.Deleted {
			return ctlDoneMsg{sec: secWorktrees, reload: reload, notice: []note{{st: sWarn, text: "No se borró " + name + "."}}}
		}
		return ctlDoneMsg{sec: secWorktrees, reload: reload, notice: []note{{st: sOK, text: res.Text()}}}
	}
	return c.act(secWorktrees, func(ctx context.Context) ctlDoneMsg { return run(ctx).(ctlDoneMsg) })
}

func (c *controlModel) keyDialog(k tea.KeyPressMsg) tea.Cmd {
	d := c.dlg
	if d.purpose == "menu" {
		switch k.String() {
		case "esc", "m":
			c.dlg = nil
		case "down", "j":
			d.at = min(d.at+1, len(d.menu)-1)
		case "up", "k":
			d.at = max(d.at-1, 0)
		case "enter":
			c.dlg = nil
			if d.at >= 0 && d.at < len(d.menu) {
				id := d.menu[d.at].id
				switch {
				case strings.HasPrefix(id, "inbox:"):
					return c.in.doInbox(id)
				case strings.HasPrefix(id, "svc:"):
					return c.doService(id)
				case strings.HasPrefix(id, "tun:"):
					return c.doTunnel(id)
				}
				return c.in.doPort(id)
			}
		}
		return nil
	}
	switch k.String() {
	case "esc":
		c.dlg = nil
		return nil
	case "enter":
		c.dlg = nil
		text := strings.TrimSpace(d.text)
		switch d.purpose {
		case "create":
			if text != "" {
				return c.createWorktree(text)
			}
		case "service-port":
			if text != "" {
				return c.forwardService(d.item, text)
			}
		case "reset":
			return c.resetService(d.item, d.reset)
		case "production":
			// Confirmado aquí: el comando no vuelve a preguntar.
			return c.runTunnel(commands.TunnelOptions{Workspace: c.ws, Tunnel: d.item, Yes: true, JSON: true, Reviewed: d.tunnel},
				"abriendo", "abrir "+d.item, c.in.cmds.TunnelUp)
		case "tunnel-delete":
			return c.deleteTunnel(d.item)
		case "delete":
			if !d.review.AtRisk {
				return c.deleteWorktree(*d.review, "")
			}
			if text == d.review.Worktree {
				return c.deleteWorktree(*d.review, text)
			}
			if text != "" {
				c.notice[secWorktrees] = []note{{st: sWarn, text: "El nombre no coincide: no se borró " + d.review.Worktree + "."}}
			}
		}
		return nil
	}
	if d.review != nil {
		switch k.String() {
		case "up":
			d.off = max(0, d.off-1)
			return nil
		case "down":
			d.off = min(d.off+1, d.maxOff)
			return nil
		}
	}
	if d.typed() {
		d.text, d.back, _, _ = editText(d.text, d.back, k)
	}
	return nil
}

// sameTime dice si a y b son la misma vez, o ninguna.
func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}
