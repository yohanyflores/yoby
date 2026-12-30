package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Commands son los casos de uso que usa el manager: los mismos del CLI. Van
// como funciones para probar la pantalla con respuestas demoradas o fallidas
// (design.md, decisión 6).
type Commands struct {
	Projects   func(ctx context.Context) (commands.ProjectListResult, error)
	Workspaces func(ctx context.Context, opts commands.WorkspaceListOptions) (commands.WorkspaceListResult, error)
	Open       func(ctx context.Context, opts commands.OpenOptions) (commands.OpenResult, error)
	Stop       func(ctx context.Context, opts commands.WorkspaceStopOptions) (commands.WorkspaceStopResult, error)
	Icon       func(ctx context.Context, raw string, pixels int) commands.IconResult
	Filter     func() []string
	SaveFilter func(labels []string) error
	Now        func() time.Time
	// Los de la ficha del workspace.
	AccountList func(ctx context.Context, workspace string) (commands.AgentAccountListResult, error)
	AccountUse  func(ctx context.Context, opts commands.AgentAccountOptions) (commands.AgentAccountResult, error)
	AccountSave func(ctx context.Context, opts commands.AgentAccountOptions) (commands.AgentAccountResult, error)
	InboxList   func(ctx context.Context, opts commands.InboxOptions) (commands.InboxListResult, error)
	InboxClean  func(ctx context.Context, opts commands.InboxOptions) (commands.InboxCleanResult, error)
	Settings    func(ctx context.Context, opts commands.WorkspaceSettingsOptions) (commands.WorkspaceSettingsResult, error)
	// Los de la vista previa y las acciones del inbox (ADR-0048).
	InboxPreview  func(ctx context.Context, workspace string, file commands.InboxFile) (commands.InboxPreviewResult, error)
	InboxCopyPath func(ctx context.Context, opts commands.InboxCopyOptions) (commands.InboxCopyResult, error)
	HostClipboard func(ctx context.Context) (commands.HostClipboardResult, error)
	HostFile      func(ctx context.Context, path string) (commands.ClipboardFile, error)
	Send          func(ctx context.Context, opts commands.SendOptions) (commands.SendResult, error)
	Receive       func(ctx context.Context, opts commands.ReceiveOptions) (commands.ReceiveResult, error)
	// Los del selector de carpetas.
	HostFolder     func(ctx context.Context, dir string) (commands.HostFolderResult, error)
	MakeHostFolder func(ctx context.Context, dir, name string) (string, error)
	HostPath       func(dir string) (string, error)
	// Los de crear y borrar.
	ProjectCreate   func(ctx context.Context, opts commands.ProjectCreateOptions) (commands.ProjectCreateResult, error)
	WorkspaceCreate func(ctx context.Context, opts commands.WorkspaceCreateOptions) (commands.WorkspaceCreateResult, error)
	WorkspaceDelete func(ctx context.Context, opts commands.WorkspaceDeleteOptions) (commands.WorkspaceDeleteResult, error)
	TargetList      func(ctx context.Context) (commands.TargetListResult, error)
	IdentityList    func(ctx context.Context) (commands.IdentityListResult, error)
	IconStyles      func() commands.IconStylesResult
	CheckRepos      func(repos []string, existing map[string]string) error
	// Los de la experiencia: revisan sin Yes y aplican con Yes.
	ExperienceUpgrade  func(ctx context.Context, opts commands.ExperienceOptions) (commands.ExperienceResult, error)
	ExperienceRollback func(ctx context.Context, opts commands.ExperienceOptions) (commands.ExperienceResult, error)
	// Los de administrar servidores e identidades.
	TargetAdd      func(ctx context.Context, opts commands.TargetAddOptions) (commands.TargetAddResult, error)
	TargetEdit     func(ctx context.Context, opts commands.TargetEditOptions) (commands.TargetEditResult, error)
	TargetDelete   func(ctx context.Context, opts commands.TargetDeleteOptions) (commands.TargetDeleteResult, error)
	TargetCheck    func(ctx context.Context, opts commands.TargetCheckOptions) (commands.TargetCheckResult, error)
	IdentityAdd    func(ctx context.Context, opts commands.IdentityAddOptions) (commands.IdentityAddResult, error)
	IdentityEdit   func(ctx context.Context, opts commands.IdentityEditOptions) (commands.IdentityEditResult, error)
	IdentityDelete func(ctx context.Context, opts commands.IdentityDeleteOptions) (commands.IdentityDeleteResult, error)
	SSHHosts       func() []string
	// Los de administrar proyectos y agentes.
	ProjectEdit   func(ctx context.Context, opts commands.ProjectEditOptions) (commands.ProjectEditResult, error)
	ProjectDelete func(ctx context.Context, opts commands.ProjectDeleteOptions) (commands.ProjectDeleteResult, error)
	AgentList     func(ctx context.Context, opts commands.AgentListOptions) (commands.AgentListResult, error)
	AgentInstall  func(ctx context.Context, opts commands.AgentInstallOptions) (commands.AgentResult, error)
	AgentUpgrade  func(ctx context.Context, opts commands.AgentUpgradeOptions) (commands.AgentResult, error)
	// Los de puertos, herramientas y perfil.
	ForwardList       func(ctx context.Context, workspace string) (commands.ForwardListResult, error)
	ForwardWindow     func(ctx context.Context, opts commands.ForwardOptions) (commands.ForwardWindowResult, error)
	ProfileShow       func(ctx context.Context) (commands.ProfileShowResult, error)
	ProjectLock       func(ctx context.Context, opts commands.ProjectLockOptions) (commands.LockResult, error)
	ProfileLock       func(ctx context.Context, opts commands.ProfileLockOptions) (commands.LockResult, error)
	ProjectImportMise func(ctx context.Context, opts commands.ProjectImportMiseOptions) (commands.MiseImportResult, error)
	ProjectEditMise   func(ctx context.Context, project string) (commands.MiseEditResult, error)
	ProfileEditMise   func(ctx context.Context) (commands.MiseEditResult, error)
	// Los de los puertos (ADR-0044).
	ForwardStop      func(ctx context.Context, opts commands.ForwardTargetOptions) (commands.ForwardStopResult, error)
	ForwardOpen      func(ctx context.Context, opts commands.ForwardTargetOptions) (commands.ForwardOpenResult, error)
	WorkspacePort    func(ctx context.Context, opts commands.WorkspacePortOptions) (commands.WorkspacePortResult, error)
	ProjectEditPorts func(ctx context.Context, project string) (commands.PortsEditResult, error)
	// Los servicios y los túneles del proyecto (ADR-0049, ADR-0050).
	ProjectEditServices func(ctx context.Context, project string) (commands.ProjectFileEditResult, error)
	ProjectEditTunnels  func(ctx context.Context, project string) (commands.ProjectFileEditResult, error)
	ProjectService      func(ctx context.Context, opts commands.ProjectServiceOptions) (commands.ProjectServiceResult, error)
	ProjectTunnel       func(ctx context.Context, opts commands.ProjectTunnelOptions) (commands.ProjectTunnelResult, error)
	ProjectTunnels      func(ctx context.Context, project string) (commands.ProjectTunnelsResult, error)

	// El control del workspace (ADR-0045).
	TaskList       func(ctx context.Context, opts commands.TaskListOptions) (commands.TaskListResult, error)
	TaskRun        func(ctx context.Context, opts commands.TaskRunOptions) (commands.TaskRunResult, error)
	WorktreeList   func(ctx context.Context, opts commands.WorktreeListOptions) (commands.WorktreeListResult, error)
	WorktreeCreate func(ctx context.Context, opts commands.WorktreeCreateOptions) (commands.WorktreeCreateResult, error)
	WorktreeOpen   func(ctx context.Context, opts commands.WorktreeOpenOptions) (commands.WorktreeOpenResult, error)
	WorktreeDelete func(ctx context.Context, opts commands.WorktreeDeleteOptions) (commands.WorktreeDeleteResult, error)
	Repos          func(ctx context.Context, opts commands.WorkspaceReposOptions) (commands.WorkspaceReposResult, error)
	// Los servicios (ADR-0049) y los túneles (ADR-0050) del workspace.
	ServiceList    func(ctx context.Context, ws string) (commands.ServiceListResult, error)
	ServiceStart   func(ctx context.Context, opts commands.ServiceRunOptions) (commands.ServiceRunResult, error)
	ServiceStop    func(ctx context.Context, opts commands.ServiceRunOptions) (commands.ServiceRunResult, error)
	ServiceRestart func(ctx context.Context, opts commands.ServiceRunOptions) (commands.ServiceRunResult, error)
	ServiceLogs    func(ctx context.Context, opts commands.ServiceLogsOptions) (commands.ServiceLogsResult, error)
	ServiceConfig  func(ctx context.Context, ws string) (commands.ServiceConfigResult, error)
	CopyText       func(ctx context.Context, text string) bool
	ServiceReset   func(ctx context.Context, opts commands.ServiceResetOptions) (commands.ServiceResetResult, error)
	TunnelList     func(ctx context.Context, ws string) (commands.TunnelListResult, error)
	TunnelUp       func(ctx context.Context, opts commands.TunnelOptions) (commands.TunnelResult, error)
	TunnelDown     func(ctx context.Context, opts commands.TunnelOptions) (commands.TunnelResult, error)
	TunnelFocus    func(ctx context.Context, opts commands.TunnelOptions) (commands.TunnelResult, error)
	// TabColor pinta de rojo los tabs de yoby en la ventana del workspace, o
	// les devuelve su color.
	TabColor func(ctx context.Context, ws string, red bool) error
	// ControlRunning dice si el workspace tiene un control vivo en este
	// host; nil, que no.
	ControlRunning func(ws string) bool
	// Notify muestra una notificación del escritorio desde el control de
	// ws; nil, ninguna.
	Notify func(ctx context.Context, ws, body string, critical bool) error
}

// DefaultCommands son los casos de uso de internal/commands.
func DefaultCommands() Commands {
	return Commands{
		Projects: func(context.Context) (commands.ProjectListResult, error) {
			return commands.ProjectList(commands.ProjectListOptions{})
		},
		Workspaces: commands.WorkspaceList,
		Open:       commands.Open,
		Stop:       commands.WorkspaceStop,
		Icon:       commands.ProjectIcon,
		Filter:     commands.ManagerFilter,
		SaveFilter: commands.SaveManagerFilter,
		Now:        time.Now,

		AccountList:    commands.AgentAccountList,
		AccountUse:     commands.AgentAccountUse,
		AccountSave:    commands.AgentAccountSave,
		InboxList:      commands.InboxList,
		InboxClean:     commands.InboxClean,
		Settings:       commands.WorkspaceSettings,
		InboxPreview:   commands.InboxPreview,
		InboxCopyPath:  commands.InboxCopyPath,
		HostClipboard:  commands.HostClipboard,
		HostFile:       commands.HostFile,
		Send:           commands.Send,
		Receive:        commands.Receive,
		HostFolder:     commands.HostFolder,
		MakeHostFolder: commands.MakeHostFolder,
		HostPath:       commands.HostPath,

		ProjectCreate:   commands.ProjectCreate,
		WorkspaceCreate: commands.WorkspaceCreate,
		WorkspaceDelete: commands.WorkspaceDelete,
		TargetList: func(context.Context) (commands.TargetListResult, error) {
			return commands.TargetList(commands.TargetListOptions{})
		},
		IdentityList: func(context.Context) (commands.IdentityListResult, error) {
			return commands.IdentityList(commands.IdentityListOptions{})
		},
		IconStyles: commands.IconStyles,
		CheckRepos: commands.CheckProjectRepos,

		ExperienceUpgrade:  commands.ExperienceUpgrade,
		ExperienceRollback: commands.ExperienceRollback,

		TargetAdd:      commands.TargetAdd,
		TargetEdit:     commands.TargetEdit,
		TargetDelete:   commands.TargetDelete,
		TargetCheck:    commands.TargetCheck,
		IdentityAdd:    commands.IdentityAdd,
		IdentityEdit:   commands.IdentityEdit,
		IdentityDelete: commands.IdentityDelete,
		SSHHosts:       commands.SSHHosts,

		ProjectEdit:   commands.ProjectEdit,
		ProjectDelete: commands.ProjectDelete,
		AgentList:     commands.AgentList,
		AgentInstall:  commands.AgentInstall,
		AgentUpgrade:  commands.AgentUpgrade,

		ForwardList:      commands.ForwardList,
		ForwardWindow:    commands.ForwardWindow,
		ForwardStop:      commands.ForwardStop,
		ForwardOpen:      commands.ForwardOpen,
		WorkspacePort:    commands.WorkspacePort,
		ProjectEditPorts: commands.ProjectEditPorts,

		ProjectEditServices: commands.ProjectEditServices,
		ProjectEditTunnels:  commands.ProjectEditTunnels,
		ProjectService:      commands.ProjectService,
		ProjectTunnel:       commands.ProjectTunnel,
		ProjectTunnels:      commands.ProjectTunnels,

		ProfileShow: func(context.Context) (commands.ProfileShowResult, error) {
			return commands.ProfileShow()
		},
		ProjectLock:       commands.ProjectLock,
		ProfileLock:       commands.ProfileLock,
		ProjectImportMise: commands.ProjectImportMise,
		ProjectEditMise:   commands.ProjectEditMise,
		ProfileEditMise:   commands.ProfileEditMise,

		TaskList:       commands.TaskList,
		TaskRun:        commands.TaskRun,
		WorktreeList:   commands.WorktreeList,
		WorktreeCreate: commands.WorktreeCreate,
		WorktreeOpen:   commands.WorktreeOpen,
		WorktreeDelete: commands.WorktreeDelete,
		Repos:          commands.WorkspaceRepos,
		ServiceList:    commands.ServiceList,
		ServiceStart:   commands.ServiceStart,
		ServiceStop:    commands.ServiceStop,
		ServiceRestart: commands.ServiceRestart,
		ServiceLogs:    commands.ServiceLogs,
		ServiceConfig:  commands.ServiceConfig,
		CopyText:       commands.CopyText,
		ServiceReset:   commands.ServiceReset,
		TunnelList:     commands.TunnelList,
		TunnelUp:       commands.TunnelUp,
		TunnelDown:     commands.TunnelDown,
		TunnelFocus:    commands.TunnelFocus,
		TabColor:       commands.ControlTabColor,
		ControlRunning: commands.ControlAlive,
		Notify:         commands.ControlNotify,
	}
}

const (
	// refreshEvery es cada cuánto se vuelven a consultar los targets: menos
	// que los 30 s que dura la conexión maestra de SSH, que así se reutiliza.
	refreshEvery = 20 * time.Second
	// iconPixels es el lado del dibujo de un ícono; la pantalla lo achica.
	iconPixels = 128
	minWidth   = 80
	minHeight  = 24
)

type mode int

const (
	modeList mode = iota
	modeSearch
	modeMenu
	modeFilter
	modeConfirmStop
	modeQuit
	modeHelp
	modeFicha
	modeForm
	modeDelete
	modeBatch
	// modeAdmin es administrar sin ventana abierta (design.md, decisión 1).
	modeAdmin
	// modeAdminConfirm confirma el borrado de un servidor o una identidad.
	modeAdminConfirm
	// modeInfo muestra lo que dejó una acción de administrar.
	modeInfo
	// modeImport es la ventana de importar o retirar una importación de mise.
	modeImport
	// modeTunnels es la ventana de los túneles de un proyecto.
	modeTunnels
)

// model es el estado del manager. Todo lo que cambia lo cambia Update, en la
// goroutine de Bubble Tea; los comandos corren aparte y responden con
// mensajes que dicen a qué workspace o target pertenecen, nunca una posición
// de la lista.
type model struct {
	cmds Commands
	// ctx no lo cancelan las señales del proceso (ADR-0038): lo cancela
	// cancel, al cancelar todo lo que está en curso.
	ctx    context.Context
	cancel context.CancelFunc
	// send le hace llegar un mensaje desde otra goroutine; nil, se descarta.
	send func(tea.Msg)
	// ceding es lo que tiene la terminal cedida; inflight, lo que está en
	// curso fuera de Update.
	ceding   *ceding
	inflight *inflight

	width, height int

	loaded  bool
	loadErr *commands.Error
	// empty dice si el catálogo no tiene ningún workspace.
	empty    bool
	projects map[string]*project
	entries  map[string]*entry
	targets  map[string]*targetState
	// seq ordena consultas y acciones.
	seq uint64
	// every es cada cuánto se vuelve a consultar; cero, nunca solo.
	every time.Duration
	// netEvery es cada cuánto vuelve a consultar la pestaña puertos a la vista;
	// cero, nunca sola.
	netEvery time.Duration

	filter []string
	// forgotten son las labels del último filtro, si ninguna existe ya.
	forgotten []string
	notice    string

	mode mode
	// selected es el workspace elegido; selectedAt, su fila. chosen dice si
	// lo eligió el usuario: mientras no, se sigue al primero.
	selected   string
	selectedAt int
	chosen     bool

	search string
	// searchBack es el cursor de search (textedit.go).
	searchBack int
	before     struct {
		selected string
		chosen   bool
	}
	menuText string
	// menuBack es el cursor de menuText (textedit.go).
	menuBack int
	menuSel  string
	marked   map[string]bool
	labelAt  int
	confirm  string
	// hideDetails dice que el detalle de un catálogo que no se pudo leer no
	// se muestra: hay un filtro recordado y podría nombrar lo que oculta.
	hideDetails bool

	// hits son las zonas de la última pantalla que responden al mouse;
	// footY, la fila de la barra de abajo.
	hits  []hit
	footY int
	// listTop es la primera fila de la lista a la vista; previewTop, la de
	// la vista previa de previewOf.
	listTop    int
	previewTop int
	previewOf  string
	lastClick  struct {
		id string
		at time.Time
	}
	// quitting dice que se sale apenas no quede nada en curso.
	quitting bool

	icons      map[string]*iconState
	imageProto tea.ImageProtocol
	imagesKnow bool
	// cover es lo que tapa la ventana del manager en la pantalla que se
	// está dibujando: las imágenes ahí no se dibujan.
	cover rect

	// ficha es la ficha abierta del workspace elegido; nil, ninguna. visits
	// numera las visitas: una respuesta de otra visita no se muestra.
	ficha  *ficha
	visits uint64
	// pre es la vista previa del archivo elegido del inbox; previewWait,
	// cuánto se espera para pedirla. away dice que el control muestra otra
	// cosa que la pestaña de la ficha.
	pre         previewState
	previewWait time.Duration
	away        bool
	// picker es el selector de carpetas abierto; nil, ninguno. pickSeq
	// numera sus lecturas y creaciones, también entre aperturas.
	picker  *picker
	pickSeq uint64
	// waits son las esperas de un inicio de sesión, una por workspace. Son del
	// modelo, no de la ficha: salir de ella no las corta.
	waits map[string]*loginWait

	// form es el formulario abierto; nil, ninguno. knownOpts son las
	// opciones del catálogo que leyó el último: lo que ocultan sus targets e
	// identidades tampoco se nombra en un error.
	form      *form
	knownOpts *formOptions
	// del es la ventana del borrado; nil, ninguna.
	del *deletion
	// deleted son los workspaces que se borraron, con el número del borrado:
	// una consulta que empezó antes no los devuelve (design.md, decisión 3).
	deleted map[string]uint64
	// winImages son las imágenes de la ventana abierta, en la pantalla que
	// se está dibujando.
	winImages []tea.Image
	// helpTop es la primera fila de la ayuda a la vista, si no entra.
	helpTop int
	// batch es la acción de a varios en curso o con un resultado para ver;
	// nil, ninguna.
	batch *batch

	// adminOn dice que se administra; adm es lo de administrar y ad, sus
	// datos del catálogo.
	adminOn bool
	adm     adminState
	ad      adminData
	// checks son las pruebas de conexión de esta sesión, por servidor.
	checks map[string]*targetCheck
	// agentQ son las consultas de agentes por servidor; agentOps, las
	// instalaciones y actualizaciones por agente@servidor.
	agentQ   map[string]*agentQuery
	agentOps map[string]*agentOp
	// miseOps son las operaciones de mise por proyecto y la del perfil
	// (fijar, importar, retirar); imp, la ventana de importar; profile, lo
	// que se leyó del perfil.
	miseOps map[string]*miseOp
	// execRun cede la terminal; nil es tea.Exec. Los tests lo reemplazan
	// para correr lo cedido.
	execRun func(tea.ExecCommand, tea.ExecCallback) tea.Cmd
	imp     *importState
	profile *profileState
	// admConfirm es el borrado de un servidor o una identidad que se
	// confirma; info, lo que dejó una acción de administrar.
	admConfirm *adminConfirm
	info       *infoWindow
	// tunnels es la ventana de los túneles de un proyecto; nil, ninguna.
	tunnels *tunnelsWindow
	// admOps cuenta los guardados y borrados de administrar en curso.
	admOps int
	// checkLater es el servidor recién creado que se prueba si no se sale:
	// se guardó mientras se preguntaba si salir.
	checkLater string
	// control dice que el modelo es el motor de la ficha dentro del control
	// del workspace (ADR-0045): puertos se consulta y aplica «al aparecer»
	// aunque muestre otra sección.
	control bool
	// tunnelAt es el túnel abierto que sirve un puerto del contenedor; solo lo
	// sabe el control.
	tunnelAt func(port uint16) *commands.TunnelInfo
	// tunnelPort dice si ese puerto es de un túnel, abierto o declarado, y
	// servicePort da el de un servicio, si se conoce; también los sabe el
	// control.
	tunnelPort  func(port uint16) bool
	servicePort func(name string) (port uint16, ok bool)
}

func newModel(ctx context.Context, cmds Commands) *model {
	ctx, cancel := context.WithCancel(ctx)
	return &model{
		cmds: cmds, ctx: ctx, cancel: cancel, ceding: &ceding{}, inflight: &inflight{},
		projects: map[string]*project{}, entries: map[string]*entry{}, targets: map[string]*targetState{},
		icons: map[string]*iconState{}, marked: map[string]bool{}, every: refreshEvery, netEvery: netEvery,
		waits: map[string]*loginWait{}, deleted: map[string]uint64{}, checks: map[string]*targetCheck{},
		previewWait: previewDelay,
		agentQ:      map[string]*agentQuery{}, agentOps: map[string]*agentOp{}, miseOps: map[string]*miseOp{},
	}
}

// Mensajes.
type (
	loadedMsg struct {
		projects commands.ProjectListResult
		list     commands.WorkspaceListResult
		err      error
	}
	targetMsg struct {
		target string
		seq    uint64
		// labels es el filtro con que se consultó.
		labels []string
		res    commands.WorkspaceListResult
		err    error
	}
	progressMsg struct {
		ws   string
		act  *action
		line string
	}
	// canceled dice, en los dos, que la acción se canceló mientras corría,
	// aunque el error que devolvió no lo diga (ssh-add muere con una señal).
	openedMsg struct {
		ws       string
		act      *action
		res      commands.OpenResult
		err      error
		canceled bool
	}
	stoppedMsg struct {
		ws       string
		act      *action
		res      commands.WorkspaceStopResult
		err      error
		canceled bool
	}
	// interruptedMsg dice que un Ctrl+C canceló act con la terminal cedida.
	interruptedMsg struct{ act *action }
	tickMsg        struct{}
	shutdownMsg    struct{}
)

func (m *model) now() time.Time {
	if m.cmds.Now != nil {
		return m.cmds.Now()
	}
	return time.Now()
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.load(), tea.RequestImageSupport, m.tick())
}

func (m *model) tick() tea.Cmd {
	if m.every == 0 {
		return nil
	}
	return tea.Tick(m.every, func(time.Time) tea.Msg { return tickMsg{} })
}

// load lee el catálogo sin consultar ningún target: la primera pantalla.
func (m *model) load() tea.Cmd {
	ctx, cmds := m.ctx, m.cmds
	return func() tea.Msg {
		projects, err := cmds.Projects(ctx)
		if err != nil {
			return loadedMsg{err: err}
		}
		list, err := cmds.Workspaces(ctx, commands.WorkspaceListOptions{NoState: true})
		return loadedMsg{projects: projects, list: list, err: err}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	m.adminFix()
	m.checkFicha()
	m.checkDelete()
	// Otro elegido: su vista previa empieza arriba.
	if m.selected != m.previewOf {
		m.previewOf, m.previewTop = m.selected, 0
	}
	cmd = tea.Batch(cmd, m.syncPreview())
	if m.quitting && !m.busy() {
		return m, tea.Quit
	}
	return m, cmd
}

func (m *model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ImageSupportMsg:
		m.imageProto, m.imagesKnow = msg.Protocol, true
	case loadedMsg:
		return m.applyLoaded(msg)
	case projectsMsg:
		return m.applyProjects(msg)
	case targetMsg:
		m.applyTarget(msg)
		// Un ícono que cambió fuera del manager.
		return m.loadIcons()
	case progressMsg:
		if e := m.entries[msg.ws]; e != nil && e.action == msg.act {
			e.action.progress = append(e.action.progress, msg.line)
		}
	case openedMsg:
		return m.opened(msg)
	case stoppedMsg:
		m.stopped(msg)
		return m.batchStopped(msg)
	case batchReviewedMsg:
		m.batchReviewed(msg)
	case batchAppliedMsg:
		return m.batchApplied(msg)
	case expReviewedMsg:
		m.expReviewed(msg)
	case expAppliedMsg:
		return m.expApplied(msg)
	case iconMsg:
		if st := m.icons[msg.key]; st != nil {
			st.res, st.done = msg.res, true
		}
	case interruptedMsg:
		// Llegue antes o después de su resultado.
		msg.act.interrupted = true
		for _, e := range m.entries {
			if e.failure != nil && e.failure.act == msg.act {
				e.failure.cancelled = true
			}
		}
	case tickMsg:
		return tea.Batch(m.queryAll(), m.tick())
	case shutdownMsg:
		m.cancelAll()
		m.quitting = true
	case tea.KeyPressMsg:
		// Una tecla entre dos clics los separa.
		m.lastClick.id = ""
		return m.key(msg)
	case tea.PasteMsg:
		return m.paste(msg)
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		return m.mouse(msg)
	case pickReadMsg:
		m.pickRead(msg)
	case pickMadeMsg:
		return m.pickMade(msg)
	case netTickMsg:
		return m.netTick(msg)
	case fichaReadMsg:
		if cmd := m.fichaRead(msg); cmd != nil {
			return cmd
		}
	case fichaDoneMsg:
		return m.fichaDone(msg)
	case previewTickMsg:
		return m.previewTick(msg)
	case previewMsg:
		m.previewRead(msg)
	case signedOutMsg:
		if w := m.waits[msg.ws]; w == msg.wait {
			w.signedOut, w.previous, w.also = true, msg.res.Previous, msg.res.AlsoAffected
			// La pestaña muestra cómo quedaron las cuentas, sin sesión.
			if f := m.ficha; f != nil && f.ws == msg.ws && f.tab == tabAccounts {
				f.top, f.follow = 0, false
				return m.readTab(tabAccounts, false)
			}
		}
	case loginDoneMsg:
		return m.loginDone(msg)
	case formLoadedMsg:
		return m.formLoaded(msg)
	case formCheckedMsg:
		return m.formChecked(msg)
	// Crear un proyecto o un workspace, o borrar uno, cambia lo que usa cada
	// servidor e identidad: administrar lo vuelve a leer.
	case projectCreatedMsg:
		return tea.Batch(m.projectCreated(msg), m.reloadAdmin())
	case createdMsg:
		return tea.Batch(m.created(msg), m.reloadAdmin())
	case reviewedMsg:
		m.reviewed(msg)
	case deletedMsg:
		m.deletedDone(msg)
		return m.reloadAdmin()
	case secondMsg:
		if m.ticking() {
			return m.secondTick()
		}
	case adminLoadedMsg:
		return m.adminLoaded(msg)
	case agentsListedMsg:
		return m.agentsListed(msg)
	case agentDoneMsg:
		return m.agentDone(msg)
	case lockDoneMsg:
		return m.lockDone(msg)
	case importDoneMsg:
		return m.importDone(msg)
	case editMiseDoneMsg:
		return m.editMiseDone(msg)
	case profileMsg:
		m.profileLoaded(msg)
	case checkedMsg:
		m.checked(msg)
	case adminSavedMsg:
		return m.adminSaved(msg)
	case tunnelFormMsg:
		return m.tunnelFormLoaded(msg)
	case tunnelSavedMsg:
		return m.tunnelSaved(msg)
	case tunnelsReadMsg:
		m.tunnelsRead(msg)
	case tunnelGoneMsg:
		return m.tunnelGone(msg)
	case adminDeletedMsg:
		return m.adminDeleted(msg)
	}
	return nil
}

// busy dice si hay alguna acción en curso: una apertura, un apagado, una
// creación, un borrado, un cambio de experiencia o la espera de un inicio de
// sesión. Una acción de a varios queda en curso en sus filas.
func (m *model) busy() bool { return m.opening() > 0 }

// opening cuenta lo que está en curso: aperturas, apagados, creaciones,
// borrados y esperas.
func (m *model) opening() int {
	n := len(m.waits) + m.admOps + m.agentsBusy() + m.miseBusy()
	for _, c := range m.checks {
		if c.running {
			n++
		}
	}
	for _, e := range m.entries {
		if e.action != nil {
			n++
		}
	}
	return n
}

// cancelAll cancela todo lo que está en curso.
func (m *model) cancelAll() {
	m.haltBatch()
	for _, e := range m.entries {
		if e.action != nil {
			e.action.cancel()
		}
	}
	for _, w := range m.waits {
		w.stop()
	}
	m.cancelChecks()
	m.cancelAgents()
	m.cancelMise()
	m.cancel()
}

// home es el modo al que se vuelve al cerrar una ventana: el formulario o
// el borrado abiertos, lo que dejó una acción de administrar, la ficha, o
// la lista del modo base (el día a día o administrar).
func (m *model) home() mode {
	switch {
	case m.form != nil:
		return modeForm
	case m.del != nil:
		return modeDelete
	case m.imp != nil:
		return modeImport
	case m.info != nil:
		return modeInfo
	case m.tunnels != nil:
		return modeTunnels
	case m.ficha != nil:
		return modeFicha
	case m.adminOn:
		return modeAdmin
	}
	return modeList
}

// projectsMsg es el catálogo de proyectos releído al actualizar.
type projectsMsg struct {
	res commands.ProjectListResult
	err error
}

// reloadProjects relee los proyectos: su ícono y sus labels pueden cambiar
// fuera del manager (project edit). Al llegar, consulta los targets.
func (m *model) reloadProjects() tea.Cmd {
	ctx, cmds := m.ctx, m.cmds
	return m.background(func() tea.Msg {
		res, err := cmds.Projects(ctx)
		return projectsMsg{res: res, err: err}
	})
}

// applyProjects pone al día los proyectos que se conocen y agrega los nuevos;
// uno que ya no está se deja, para no perder filas que todavía lo nombran.
// Si falla, se queda lo que se sabía. Después consulta los targets: con las
// labels nuevas, el filtro puede mostrar otros (como applyFilter).
func (m *model) applyProjects(msg projectsMsg) tea.Cmd {
	if msg.err == nil {
		for _, p := range msg.res.Projects {
			m.projects[p.ID] = &project{id: p.ID, labels: p.Labels, icon: p.Icon, repos: p.Repositories}
		}
		m.fixSelection()
	}
	return tea.Batch(m.queryAll(), m.loadIcons())
}

func (m *model) applyLoaded(msg loadedMsg) tea.Cmd {
	m.loaded = true
	if msg.err != nil {
		e, ok := commands.AsError(msg.err)
		if !ok {
			e = &commands.Error{Code: "catalog.load_failed", Message: msg.err.Error()}
		}
		m.loadErr = e
		m.hideDetails = len(m.cmds.Filter()) > 0
		return nil
	}
	for _, p := range msg.projects.Projects {
		m.projects[p.ID] = &project{id: p.ID, labels: p.Labels, icon: p.Icon, repos: p.Repositories}
	}
	for _, w := range msg.list.Workspaces {
		e := &entry{id: w.Workspace, project: w.Project, icon: w.Icon, target: w.Target, identity: w.Identity, state: w.State, window: w.Window != nil && *w.Window}
		if w.LastOpened != nil {
			e.lastOpened = *w.LastOpened
		}
		m.entries[e.id] = e
	}
	m.empty = len(m.entries) == 0
	// El último filtro, con las labels que siguen existiendo.
	if remembered := m.cmds.Filter(); len(remembered) > 0 {
		labels := m.catalogLabels()
		for _, l := range remembered {
			if slices.Contains(labels, l) {
				m.filter = append(m.filter, l)
			}
		}
		if len(m.filter) == 0 {
			m.forgotten = remembered
		}
	}
	m.fixSelection()
	return tea.Batch(m.queryAll(), m.loadIcons())
}

// background corre fn fuera de Update, anotado para esperarlo al salir.
func (m *model) background(fn func() tea.Msg) tea.Cmd {
	f := m.inflight
	return func() tea.Msg {
		if !f.start() {
			return nil
		}
		defer f.end()
		return fn()
	}
}

// queryAll consulta los targets a la vista que no se están consultando.
func (m *model) queryAll() tea.Cmd {
	if !m.loaded || m.loadErr != nil || m.quitting || len(m.forgotten) > 0 {
		return nil
	}
	var cmds []tea.Cmd
	for _, t := range m.visibleTargets() {
		if st := m.targets[t]; st == nil || !st.querying {
			cmds = append(cmds, m.queryTarget(t, false))
		}
	}
	return tea.Batch(cmds...)
}

// queryTarget consulta un target, sin preguntas o con la terminal cedida.
func (m *model) queryTarget(t string, ceded bool) tea.Cmd {
	st := m.targets[t]
	if st == nil {
		st = &targetState{}
		m.targets[t] = st
	}
	m.seq++
	st.querying, st.started = true, m.seq
	seq, ctx, cmds := m.seq, m.ctx, m.cmds
	opts := commands.WorkspaceListOptions{Target: t, Labels: slices.Clone(m.filter)}
	labels := opts.Labels
	if !ceded {
		ctx = commands.WithoutPrompts(ctx)
		return m.background(func() tea.Msg {
			res, err := cmds.Workspaces(ctx, opts)
			return targetMsg{target: t, seq: seq, labels: labels, res: res, err: err}
		})
	}
	ctx, cancel := context.WithCancel(ctx)
	run := &cededRun{intro: fmt.Sprintf("yoby: conectando con %s en esta terminal; Ctrl+C lo cancela.\n", t), ceding: m.ceding, cancel: cancel}
	var res commands.WorkspaceListResult
	var err error
	run.run = func(io.Writer) { res, err = cmds.Workspaces(ctx, opts) }
	return tea.Exec(run, func(error) tea.Msg {
		cancel()
		return targetMsg{target: t, seq: seq, labels: labels, res: res, err: err}
	})
}

func (m *model) applyTarget(msg targetMsg) {
	st := m.targets[msg.target]
	if st == nil {
		return
	}
	// Una consulta más nueva ya salió (t después de un apagado que
	// falló): la vieja no pisa lo que diga.
	if msg.seq < st.started {
		return
	}
	st.querying, st.answered = false, true
	// Una acción que terminó bien después de que empezara esta consulta ya
	// mostró que el target responde: su fallo no se anuncia.
	fresh := slices.ContainsFunc(slices.Collect(maps.Values(m.entries)), func(e *entry) bool {
		return e.target == msg.target && e.changed > msg.seq && e.failure == nil
	})
	failed := msg.err != nil || slices.ContainsFunc(msg.res.TargetErrors, func(te commands.WorkspaceListTargetError) bool { return te.Target == msg.target })
	if failed && fresh {
		// Y el target respondió: el diagnóstico de antes ya no vale.
		st.err = nil
		m.fixSelection()
		return
	}
	st.err = nil
	if msg.err != nil {
		code, text := "target.error", msg.err.Error()
		if e, ok := commands.AsError(msg.err); ok {
			code, text = e.Code, e.Message
		}
		st.err = &commands.WorkspaceListTargetError{Target: msg.target, Code: code, Message: text}
	}
	for _, te := range msg.res.TargetErrors {
		if te.Target == msg.target {
			st.err = &te
		}
	}
	returned := map[string]bool{}
	for _, item := range msg.res.Workspaces {
		e := m.entries[item.Workspace]
		if at, gone := m.deleted[item.Workspace]; gone {
			// Borrado desde el manager: solo una consulta que empezó después
			// lo devuelve, si lo volvieron a crear.
			if msg.seq < at {
				continue
			}
			delete(m.deleted, item.Workspace)
		}
		if e == nil && item.Target == msg.target && m.projects[item.Project] != nil {
			// Creado fuera del manager.
			e = &entry{id: item.Workspace, project: item.Project, icon: item.Icon, target: item.Target, identity: item.Identity, state: commands.WorkspaceUnchecked}
			e.window = item.Window != nil && *item.Window
			m.entries[e.id] = e
		}
		if e == nil || e.target != msg.target {
			continue
		}
		if e.pending != nil && e.action == nil {
			// Una creación fallida que sí quedó en el catálogo: desde ahora
			// es una fila del catálogo, con su error.
			e.pending = nil
		}
		returned[e.id] = true
		// El ícono puede cambiar fuera del manager (workspace edit, o el
		// estilo de su proyecto).
		if item.Icon != "" {
			e.icon = item.Icon
		}
		if e.changed <= msg.seq {
			e.state, e.production = item.State, item.Production
			// Sin respuesta sobre las ventanas, se queda lo que se sabía.
			if item.Window != nil {
				e.window = *item.Window
			}
		}
		// La hora que anotó yoby reemplaza la estimada, si la consulta
		// empezó después de la apertura.
		if item.LastOpened != nil && (e.estimated && e.changed <= msg.seq || !e.estimated && item.LastOpened.After(e.lastOpened)) {
			e.lastOpened, e.estimated = *item.LastOpened, false
		}
	}
	// Una creación fallida de registro incierto que el catálogo no trae: no
	// quedó registrada.
	if msg.err == nil {
		for id, e := range m.entries {
			if e.target == msg.target && !returned[id] && e.pending != nil && e.pending.unknown {
				e.pending.unknown = false
			}
		}
	}
	// Lo que el target ya no devuelve se borró fuera del manager. Solo si
	// respondió entero, con el mismo filtro, y nada lo tocó desde entonces.
	if !failed {
		for id, e := range m.entries {
			p := m.projects[e.project]
			if e.target == msg.target && !returned[id] && e.action == nil && e.pending == nil && e.changed <= msg.seq && inFilter(p, msg.labels) && inFilter(p, m.filter) {
				delete(m.entries, id)
			}
		}
		m.empty = len(m.entries) == 0
	}
	m.fixSelection()
	// Cuando respondió el último de la primera vuelta, lo elegido deja de
	// seguir al primero: ya no cambia solo.
	if !m.chosen && !slices.ContainsFunc(m.visibleTargets(), func(t string) bool {
		st := m.targets[t]
		return st == nil || st.querying
	}) {
		m.chosen = true
	}
}

// lineWriter manda el avance de una acción, línea por línea.
type lineWriter struct {
	send func(tea.Msg)
	ws   string
	act  *action
	rest []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.rest = append(w.rest, p...)
	for {
		i := slices.Index(w.rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSpace(string(w.rest[:i]))
		w.rest = w.rest[i+1:]
		if line != "" && w.send != nil {
			w.send(progressMsg{ws: w.ws, act: w.act, line: line})
		}
	}
}

// cededRun corre un comando con la terminal cedida: Bubble Tea sale de la
// pantalla, borra las imágenes y vuelve cuando termina.
type cededRun struct {
	intro  string
	run    func(out io.Writer)
	stderr io.Writer
	// ceding recibe cancel mientras corre: Ctrl+C cancela solo esto.
	ceding *ceding
	cancel context.CancelFunc
	// act es la apertura que corre; nil en una consulta.
	act *action
}

func (c *cededRun) Run() error {
	out := c.stderr
	if out == nil {
		out = io.Discard
	}
	c.ceding.set(c.cancel, c.act)
	defer c.ceding.set(nil, nil)
	_, _ = io.WriteString(out, c.intro)
	c.run(out)
	return nil
}
func (c *cededRun) SetStdin(io.Reader)    {}
func (c *cededRun) SetStdout(io.Writer)   {}
func (c *cededRun) SetStderr(w io.Writer) { c.stderr = w }

// startOpen abre e, sin preguntas o con la terminal cedida. Sin newWindow
// va a su ventana si ya tiene una (ADR-0041).
func (m *model) startOpen(e *entry, ceded, newWindow bool) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	act := &action{kind: actionOpen, cancel: cancel, ceded: ceded, started: m.now(), newWindow: newWindow}
	if e.action != nil {
		act.progress, act.started = e.action.progress, e.action.started
	}
	e.action, e.failure, e.warnings = act, nil, nil
	id, cmds := e.id, m.cmds
	if !ceded {
		ctx = commands.WithoutPrompts(ctx)
		progress := &lineWriter{send: m.send, ws: id, act: act}
		return m.background(func() tea.Msg {
			defer cancel()
			res, err := cmds.Open(ctx, commands.OpenOptions{Workspace: id, NewWindow: newWindow, Progress: progress})
			return openedMsg{ws: id, act: act, res: res, err: err, canceled: ctx.Err() != nil}
		})
	}
	run := &cededRun{intro: fmt.Sprintf("yoby: abrir %s necesita lo que se pide abajo; Ctrl+C lo cancela.\n", id), ceding: m.ceding, cancel: cancel, act: act}
	var res commands.OpenResult
	var err error
	run.run = func(out io.Writer) {
		res, err = cmds.Open(ctx, commands.OpenOptions{Workspace: id, NewWindow: newWindow, Progress: out})
	}
	return tea.Exec(run, func(error) tea.Msg {
		canceled := ctx.Err() != nil
		cancel()
		return openedMsg{ws: id, act: act, res: res, err: err, canceled: canceled}
	})
}

func (m *model) opened(msg openedMsg) tea.Cmd {
	e := m.entries[msg.ws]
	if e == nil || e.action != msg.act {
		return nil
	}
	// La llave pide su passphrase: el mismo comando, con la terminal. Aunque
	// se esté saliendo y esperando, no si se canceló; y no para lo que el
	// filtro oculta, que se nombraría en la terminal.
	if msg.err != nil && !msg.act.ceded && !msg.canceled && m.ctx.Err() == nil &&
		errorCode(msg.err) == "identity.passphrase_required" && inFilter(m.projects[e.project], m.filter) {
		return m.startOpen(e, true, msg.act.newWindow)
	}
	e.action = nil
	// Fue a la ventana que ya estaba: no se consultó el target, así que su
	// estado y lo que diga una consulta en curso quedan como estaban. El foco
	// ya se ve: sin aviso propio (ADR-0041).
	if msg.err == nil && msg.res.Window == commands.WindowFocused {
		e.warnings, e.window = msg.res.Warnings, true
		if msg.act.started.After(e.lastOpened) {
			e.lastOpened, e.estimated = msg.act.started, false
		}
		m.fixSelection()
		return nil
	}
	m.seq++
	e.changed = m.seq
	if msg.err != nil {
		e.failure = newFailure(actionOpen, msg.err, msg.canceled || msg.act.interrupted, msg.act)
		m.fixSelection()
		return nil
	}
	e.state, e.warnings, e.window = commands.WorkspaceRunning, msg.res.Warnings, true
	e.lastOpened, e.estimated = msg.act.started, true
	m.fixSelection()
	return nil
}

func (m *model) startStop(e *entry) tea.Cmd {
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	act := &action{kind: actionStop, cancel: cancel}
	e.action, e.failure = act, nil
	id, cmds := e.id, m.cmds
	return m.background(func() tea.Msg {
		defer cancel()
		res, err := cmds.Stop(ctx, commands.WorkspaceStopOptions{Workspace: id})
		return stoppedMsg{ws: id, act: act, res: res, err: err, canceled: ctx.Err() != nil}
	})
}

func (m *model) stopped(msg stoppedMsg) {
	e := m.entries[msg.ws]
	if e == nil || e.action != msg.act {
		return
	}
	e.action = nil
	m.seq++
	e.changed = m.seq
	if msg.err != nil {
		e.failure = newFailure(actionStop, msg.err, msg.canceled, msg.act)
	} else {
		e.state = commands.WorkspaceStopped
		if msg.res.Previous == commands.WorkspaceNotCreated {
			e.state = commands.WorkspaceNotCreated
		}
		// Apagar cerró sus ventanas en este host (ADR-0045); lo que no pudo
		// cerrar queda en los avisos, y la marca, hasta la próxima consulta.
		e.warnings = msg.res.Warnings
		if len(msg.res.Warnings) == 0 {
			e.window = false
		}
	}
	m.fixSelection()
}

func errorCode(err error) string {
	if e, ok := commands.AsError(err); ok {
		return e.Code
	}
	return ""
}

func newFailure(kind string, err error, canceled bool, act *action) *failure {
	f := &failure{kind: kind, code: errorCode(err), message: err.Error(), act: act}
	if e, ok := commands.AsError(err); ok {
		f.message = e.Message
		// La configuración local (local.toml) también nombra workspaces y
		// proyectos, también de lo agregado después de leer la lista.
		f.catalog = catalogError(e)
	}
	f.cancelled = canceled || errors.Is(err, context.Canceled)
	return f
}

// plainFailure es err listo para mostrar dentro de un texto: lo que la
// terminal interpretaría va escapado, porque puede nombrar algo que puso el
// contenedor o el servidor.
func plainFailure(err error) *failure {
	f := newFailure("", err, false, nil)
	f.message = noControls(f.message)
	return f
}

// noControls escapa los caracteres de control de s, salvo los saltos de línea.
func noControls(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' {
			fmt.Fprintf(&b, `\x%02x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// catalogError dice si el detalle de e viene del catálogo o de local.toml,
// que pueden nombrar lo que el filtro oculta, también lo que el manager no
// conoce (decisión 8).
func catalogError(e *commands.Error) bool {
	return e.Category == commands.CategoryCatalogInvalid || strings.HasPrefix(e.Code, "config.") || strings.HasPrefix(e.Code, "catalog.")
}

// canRetryInTerminal dice si t sirve para e: lo último que falló fue la
// conexión SSH, al abrir o al consultar su target.
func (m *model) canRetryInTerminal(e *entry) bool {
	if e == nil || e.action != nil || e.pending != nil && e.pending.unknown {
		return false
	}
	if e.failure != nil && e.failure.code == "target.ssh_failed" {
		return true
	}
	// Una fila sin registrar no consulta su target.
	if e.pending != nil {
		return false
	}
	st := m.targets[e.target]
	return st != nil && !st.querying && st.err != nil && st.err.Code == "target.ssh_failed"
}

// retryInTerminal repite, con la terminal cedida, lo último que falló.
func (m *model) retryInTerminal(e *entry) tea.Cmd {
	if !m.canRetryInTerminal(e) {
		return nil
	}
	// Una creación sin registrar se repite con la terminal.
	if failedCreate(e) && e.failure.code == "target.ssh_failed" {
		return m.runCreate(e, true)
	}
	// Solo una apertura se repite: después de un apagado que falló, t
	// conecta con el target, nunca abre.
	if e.failure != nil && e.failure.code == "target.ssh_failed" && e.failure.kind == actionOpen {
		return m.startOpen(e, true, e.failure.act != nil && e.failure.act.newWindow)
	}
	return m.queryTarget(e.target, true)
}

func (m *model) canOpen(e *entry) bool { return e != nil && e.action == nil && e.pending == nil }

// canStop: en marcha, o apagado con su ventana abierta en este host, que
// apagar cierra (ADR-0045).
func (m *model) canStop(e *entry) bool {
	return e != nil && e.action == nil && e.pending == nil && (e.state == commands.WorkspaceRunning || e.window)
}

// canFilter: con labels en el catálogo, o con un filtro que quitar.
func (m *model) canFilter() bool {
	return len(m.catalogLabels()) > 0 || len(m.filter) > 0 || len(m.forgotten) > 0
}
func (m *model) canRefresh() bool { return len(m.visibleTargets()) > 0 && len(m.forgotten) == 0 }
func (m *model) listReady() bool  { return m.loaded && m.loadErr == nil }
func (m *model) tooSmall() bool   { return m.width < minWidth || m.height < minHeight }
func (m *model) hasRows() bool    { return len(m.rows()) > 0 }
func (m *model) openRetry(e *entry) bool {
	return e != nil && e.failure != nil && e.failure.kind == actionOpen
}

// applyFilter pone el filtro y lo recuerda en este host.
func (m *model) applyFilter(labels []string) tea.Cmd {
	slices.Sort(labels)
	m.filter, m.forgotten, m.notice = labels, nil, ""
	// Lo buscado se escribió para la lista de antes.
	m.search, m.adm.query, m.adm.searching = "", "", false
	if err := m.cmds.SaveFilter(labels); err != nil {
		m.notice = "no se pudo recordar el filtro: " + err.Error()
	}
	m.fixSelection()
	cmds := []tea.Cmd{m.queryAll(), m.loadIcons()}
	// Administrar muestra también proyectos sin workspaces.
	if m.adminOn {
		cmds = append(cmds, m.loadProjectIcons())
	}
	// En agentes, los servidores que el filtro deja a la vista se consultan.
	if m.adminOn && m.adm.kind == kindAgents {
		cmds = append(cmds, m.queryAgents(false))
	}
	return tea.Batch(cmds...)
}
