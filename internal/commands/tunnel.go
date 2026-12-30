package commands

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// `yoby tunnel`: los túneles de un workspace (ADR-0050).

// tunnelUpWait es lo que `tunnel up` espera a que el puerto escuche, y
// tunnelUpPoll, cada cuánto mira. tunnelFreeWait es lo que espera a que un
// puerto quede libre después de cerrar su túnel.
var (
	tunnelUpWait   = 30 * time.Second
	tunnelUpPoll   = 500 * time.Millisecond
	tunnelFreeWait = 10 * time.Second
)

// TunnelInfo es un túnel de `yoby tunnel list`.
type TunnelInfo struct {
	Name string `json:"name"`
	// Port es el puerto en el workspace, y Destination, adónde lleva.
	Port        uint16 `json:"port"`
	Destination string `json:"destination"`
	Production  bool   `json:"production"`
	// Declared es false en uno abierto que el proyecto ya no declara, y
	// Changed dice que ahora declara otro puerto u otro destino.
	Declared bool `json:"declared"`
	Changed  bool `json:"changed,omitempty"`
	// Service es el servicio del proyecto al que lleva uno directo, y
	// ServiceOff, que está apagado.
	Service    string `json:"service,omitempty"`
	ServiceOff bool   `json:"service_off,omitempty"`
	// State es closed, connecting, open, retrying o reopen; Code, el código
	// del último corte de uno que vuelve a intentar.
	State string `json:"state"`
	Code  *int   `json:"code,omitempty"`
	// Waiting dice que lleva un rato sin conectar y puede estar esperando una
	// respuesta en su panel.
	Waiting bool `json:"waiting,omitempty"`
}

// Live dice que el túnel tiene su panel: conecta, sirve o vuelve a intentarlo.
func (t TunnelInfo) Live() bool {
	return t.State != workspace.TunnelClosed && t.State != workspace.TunnelReopen
}

// Replaces es el túnel abierto que se cerraría al abrir name, por tener el
// mismo puerto; vacío si no hay.
func (r TunnelListResult) Replaces(name string) string {
	i := slices.IndexFunc(r.Tunnels, func(t TunnelInfo) bool { return t.Name == name })
	if i < 0 || r.Tunnels[i].Live() {
		return ""
	}
	for _, t := range r.Tunnels {
		if t.Name != name && t.Live() && t.Port == r.Tunnels[i].Port {
			return t.Name
		}
	}
	return ""
}

// TunnelProductionNotice es lo que se dice al confirmar uno de producción.
const TunnelProductionNotice = "Lo que use ese puerto se conectará ahí con el usuario y la contraseña que tenga puestos."

// TunnelWaitingNotice es lo que se dice de uno que puede estar esperando una
// respuesta.
const TunnelWaitingNotice = "sigue sin conectar: puede estar esperando una respuesta en su panel"

// Notes son los avisos de un túnel: su declaración cambió, o su servicio está
// apagado.
func (t TunnelInfo) Notes() []string {
	var out []string
	if !t.Declared {
		out = append(out, "ya no está declarado")
	}
	if t.Changed {
		out = append(out, "su declaración cambió: para usarla, ciérralo y ábrelo otra vez")
	}
	if t.ServiceOff {
		out = append(out, "el servicio "+t.Service+" está apagado")
	}
	return out
}

// StateText describe el estado del túnel.
func (t TunnelInfo) StateText() string { return tunnelStateText(t.State, t.Code) }

func tunnelStateText(state string, code *int) string {
	text := map[string]string{
		workspace.TunnelClosed: "cerrado", workspace.TunnelConnecting: "conectando", workspace.TunnelOpen: "abierto",
		workspace.TunnelRetrying: "reintentando", workspace.TunnelReopen: "por reabrir",
	}[state]
	if code != nil {
		text += fmt.Sprintf(" (código %d)", *code)
	}
	return text
}

// TunnelListResult es el resultado de `yoby tunnel list`.
type TunnelListResult struct {
	Workspace string `json:"workspace"`
	Project   string `json:"project"`
	// Running dice si el workspace está en marcha, y Boot identifica ese
	// arranque del contenedor.
	Running bool         `json:"running"`
	Boot    string       `json:"-"`
	Tunnels []TunnelInfo `json:"tunnels"`
}

func (r TunnelListResult) Text() string {
	if len(r.Tunnels) == 0 {
		return fmt.Sprintf("El proyecto %s no declara túneles. Agrégalos con `yoby project edit-tunnels %s`.", r.Project, r.Project)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Túneles de %s:", r.Workspace)
	for _, t := range r.Tunnels {
		fmt.Fprintf(&b, "\n  %s\t%s\t127.0.0.1:%d\t%s", t.Name, t.StateText(), t.Port, interaction.DisplayPath(t.Destination))
		if t.Production {
			b.WriteString("\tproducción")
		}
		if t.Waiting {
			b.WriteString("\t" + TunnelWaitingNotice)
		}
		for _, n := range t.Notes() {
			b.WriteString("\t" + n)
		}
	}
	return b.String()
}

// tunnelView es lo observado de los túneles de un workspace en marcha.
type tunnelView struct {
	boot     workspace.ContainerBoot
	registry workspace.OpenTunnels
	// looked dice que se pudieron mirar los paneles de la sesión.
	looked    bool
	instance  string
	panes     []workspace.SessionPane
	live      map[string]workspace.TunnelPane
	records   map[string]workspace.TunnelRecord
	listening map[uint16]bool
}

func readOpenTunnels(port targetPort, wsDir string, id catalog.ID) (workspace.OpenTunnels, error) {
	data, err := port.ReadMetaFile(wsDir, workspace.TunnelsFile)
	if t := findTransport(err); t != nil {
		return nil, t
	}
	var open workspace.OpenTunnels
	if err == nil {
		open, err = workspace.ParseOpenTunnels(data)
	}
	if err != nil {
		return nil, WrapError(CategoryGeneral, "workspace.invalid", fmt.Sprintf("no se pudieron leer los túneles abiertos de %s: %v", id, err), err)
	}
	return open, nil
}

// lookPanes mira los paneles de la sesión del workspace. Sin una sesión, o si
// zellij no responde, looked queda en false: no se sabe cuáles se cerraron.
func (v *tunnelView) lookPanes(ctx context.Context, s *transferSession) error {
	v.live = map[string]workspace.TunnelPane{}
	var err error
	if v.instance, err = sessionInstance(ctx, s); err != nil || v.instance == "" {
		return err
	}
	out, err := sessionAction(ctx, s, "list-panes", "-a", "-j")
	if t := findTransport(err); t != nil {
		return t
	}
	if err != nil {
		return ctx.Err()
	}
	if v.panes, err = workspace.ParseSessionPanes(out); err != nil {
		return nil
	}
	v.live, _ = workspace.TunnelPanes(v.panes, v.instance)
	v.looked = true
	return nil
}

// lookRecords lee lo que anotaron los envoltorios y qué puertos escuchan en
// 127.0.0.1.
func (v *tunnelView) lookRecords(ctx context.Context, s *transferSession) error {
	out, err := s.port.DockerExec(ctx, s.container.ID, workspace.ContainerRemoteUser, "", nil,
		"sh", "-c", workspace.TunnelObserveScript, "sh", workspace.TunnelStateDir)
	if t := findTransport(err); t != nil {
		return t
	}
	if err != nil {
		return WrapError(CategoryGeneral, "tunnel.observe_failed", fmt.Sprintf("no se pudieron consultar los túneles de %s: %v", s.wsID, err), err)
	}
	records, tcp := workspace.ParseTunnelRecords(out)
	listeners, err := interaction.ParseProcNetTCP(tcp)
	if err != nil {
		return WrapError(CategoryGeneral, "tunnel.observe_failed", fmt.Sprintf("no se pudieron leer los puertos de %s: %v", s.wsID, err), err)
	}
	v.records, v.listening = records, map[uint16]bool{}
	for _, l := range listeners {
		if l.Addr.IsLoopback() || l.Addr.IsUnspecified() {
			v.listening[l.Port] = true
		}
	}
	return nil
}

// observeTunnels observa los túneles; con onlyRegistered, no entra al
// contenedor si no hay ninguno anotado.
func observeTunnels(ctx context.Context, s *transferSession, onlyRegistered bool) (tunnelView, error) {
	v := tunnelView{boot: bootOf(s.container)}
	var err error
	if v.registry, err = readOpenTunnels(s.port, s.wsDir, s.wsID); err != nil {
		return v, err
	}
	// `tunnel up` anota antes de abrir el panel: sin nada anotado, ninguno.
	if onlyRegistered && len(v.registry) == 0 {
		return v, nil
	}
	if err := v.lookPanes(ctx, s); err != nil {
		return v, err
	}
	return v, v.lookRecords(ctx, s)
}

// record es lo anotado por el envoltorio de name en la instancia viva de la
// sesión; nil si no hay.
func (v tunnelView) record(name string) *workspace.TunnelRecord {
	r, ok := v.records[name]
	if !ok || (v.instance != "" && r.Session != v.instance) {
		return nil
	}
	return &r
}

// state es el estado de un túnel.
func (v tunnelView) state(name string, port uint16) (string, *int) {
	open, registered := v.registry[name]
	_, pane := v.live[name]
	r := v.record(name)
	switch {
	case pane, !v.looked && r != nil && r.Alive:
		if registered && open.ContainerBoot == v.boot {
			port = open.Port
		}
		return r.State(v.listening[port])
	case registered && open.ContainerBoot != v.boot:
		return workspace.TunnelReopen, nil
	case registered && v.looked:
		// Está en el registro y sin panel: otro comando lo está abriendo, o
		// nadie pudo limpiarlo todavía.
		return workspace.TunnelConnecting, nil
	}
	return workspace.TunnelClosed, nil
}

// production dice si abrir t es abrir producción: lo declara, o lo era al
// abrirlo y quedó por reabrir.
func (v tunnelView) production(t catalog.Tunnel) bool {
	registry, _ := v.registry.Prune(v.boot, v.live)
	return t.Production() || registry[t.Name().String()].Production
}

// info arma el túnel name; t es su declaración, o nil si ya no está.
func (v tunnelView) info(name string, t *catalog.Tunnel) TunnelInfo {
	open, registered := v.registry[name]
	out := TunnelInfo{Name: name, Port: open.Port, Destination: open.Destination, Production: registered && open.Production}
	if t != nil {
		out.Port, out.Destination, out.Declared = t.Port(), t.Destination(), true
		out.Production = out.Production || t.Production()
	}
	out.State, out.Code = v.state(name, out.Port)
	out.Waiting = out.Live() && v.record(name).Waiting(out.State == workspace.TunnelOpen)
	if out.Live() && registered {
		out.Changed = t != nil && (out.Port != open.Port || out.Destination != open.Destination)
		out.Port, out.Destination = open.Port, open.Destination
	}
	return out
}

// TunnelList lista los túneles de un workspace con su estado.
func TunnelList(ctx context.Context, name string) (TunnelListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TunnelListResult, error) {
		return tunnelListAt(ctx, catalogDir, localFile, name, defaultLifecycleDeps())
	})
}

func tunnelListAt(ctx context.Context, catalogDir, localFile, name string, deps lifecycleDeps) (_ TunnelListResult, err error) {
	defer func() { err = preferTransport(err) }()
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return TunnelListResult{}, err
	}
	proj := cat.Projects()[cat.Workspaces()[wsID].Project()]
	res := TunnelListResult{Workspace: wsID.String(), Project: proj.ID().String(), Tunnels: []TunnelInfo{}}
	s, err := connectTransferSession(ctx, deps.open, cat, wsID, resolved)
	if err != nil {
		return res, err
	}
	defer s.Close()
	var v tunnelView
	if err := s.prepareWith(ctx, deps.open, false, false); err != nil {
		if e, ok := AsError(err); !ok || e.Code != "workspace.not_running" {
			return res, err
		}
	} else {
		res.Running, res.Boot = true, s.container.ID+" "+s.container.StartedAt
		if v, err = observeTunnels(ctx, s, true); err != nil {
			return res, err
		}
		if _, changed := v.registry.Prune(v.boot, v.live); v.looked && changed {
			if v.registry, err = pruneTunnels(ctx, s, v); err != nil {
				return res, err
			}
		}
	}
	var services []string
	for _, t := range proj.Tunnels() {
		services = append(services, tunnelService(proj, t))
	}
	for _, o := range v.registry {
		services = append(services, o.Service)
	}
	off, err := servicesOff(ctx, s, proj, services, res.Running)
	if err != nil {
		return res, err
	}
	for _, t := range proj.Tunnels() {
		info := v.info(t.Name().String(), &t)
		info.Service = tunnelService(proj, t)
		if info.Changed {
			// El que está abierto sigue llevando adonde se abrió.
			info.Service = v.registry[info.Name].Service
		}
		info.ServiceOff = off[info.Service]
		res.Tunnels = append(res.Tunnels, info)
	}
	for _, name := range slices.Sorted(maps.Keys(v.registry)) {
		if _, declared := proj.Tunnel(name); !declared {
			info := v.info(name, nil)
			info.Service = v.registry[name].Service
			info.ServiceOff = off[info.Service]
			res.Tunnels = append(res.Tunnels, info)
		}
	}
	// Los del mismo puerto, juntos: son alternativas.
	slices.SortFunc(res.Tunnels, func(a, b TunnelInfo) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), strings.Compare(a.Name, b.Name))
	})
	return res, nil
}

// tunnelService es el servicio del proyecto al que lleva t, si es directo y
// nombra uno. Los nombres salen del fragmento, sin correr compose.
func tunnelService(proj catalog.Project, t catalog.Tunnel) string {
	to, ok := t.Direct()
	if !ok || !slices.Contains(declaredServices(proj), to.Host()) {
		return ""
	}
	return to.Host()
}

// declaredServices son los nombres de los servicios del proyecto; ninguno si
// su fragmento no se puede leer.
func declaredServices(proj catalog.Project) []string {
	if !proj.Services().Exists() {
		return nil
	}
	checked, err := workspace.CheckServicesFragment(proj.Services().Content(), catalog.ID{})
	if err != nil {
		return nil
	}
	return checked.Names
}

// servicesOff son los apagados entre los servicios names que declara proj, con
// el workspace en marcha. Si no se pueden mirar, ninguno: solo es un aviso.
func servicesOff(ctx context.Context, s *transferSession, proj catalog.Project, names []string, running bool) (map[string]bool, error) {
	off := map[string]bool{}
	declared := declaredServices(proj)
	for _, name := range names {
		if slices.Contains(declared, name) {
			off[name] = true
		}
	}
	if len(off) == 0 || !running {
		return nil, nil
	}
	state, err := observeServicesState(ctx, s.port, s.rootDir, workspace.ComposeProjectName(s.port.Info().UID, s.wsID), s.wsID)
	if err != nil {
		if t := findTransport(err); t != nil {
			return nil, t
		}
		return nil, ctx.Err()
	}
	for name := range off {
		if c := state.Container(name); c != nil && c.Running {
			delete(off, name)
		}
	}
	return off, nil
}

// sharing son los otros túneles abiertos en port, según el puerto con que se
// abrieron: la declaración pudo cambiar.
func (v tunnelView) sharing(name string, port uint16) []string {
	var out []string
	for _, other := range slices.Sorted(maps.Keys(v.registry.At(v.boot))) {
		_, pane := v.live[other]
		r := v.record(other)
		if other != name && v.registry[other].Port == port && (pane || r != nil && r.Alive) {
			out = append(out, other)
		}
	}
	return out
}

// planClose cierra name, con panel o sin él; closed es false si no hay nada
// que cerrar.
func (v tunnelView) planClose(s *transferSession, name string) (p plan.Plan, closed bool) {
	pane, hasPane := v.live[name]
	record := v.record(name)
	if !hasPane && (record == nil || !record.Alive) {
		return p, false
	}
	var at *workspace.TunnelPane
	if hasPane {
		at = &pane
	}
	return workspace.PlanTunnelDown(s.wsID, s.ownZellijConfig, s.container.ID, at, record), true
}

// pruneTunnels quita del registro los que se cerraron a mano, con la exclusión
// del workspace, y devuelve el que queda. Si otro comando la tiene, no toca
// nada: puede estar abriendo uno.
func pruneTunnels(ctx context.Context, s *transferSession, v tunnelView) (workspace.OpenTunnels, error) {
	release, err := s.port.LockWorkspace(workspace.ComposeProjectName(s.port.Info().UID, s.wsID))
	if err != nil {
		if t := findTransport(err); t != nil {
			return nil, t
		}
		return v.registry, nil
	}
	defer release()
	return pruneTunnelsLocked(ctx, s)
}

// pruneTunnelsLocked es pruneTunnels con la exclusión ya tomada. Si no puede
// mirar los paneles, no borra nada.
func pruneTunnelsLocked(ctx context.Context, s *transferSession) (workspace.OpenTunnels, error) {
	open, err := readOpenTunnels(s.port, s.wsDir, s.wsID)
	if err != nil {
		return nil, err
	}
	v := tunnelView{boot: bootOf(s.container)}
	if len(open.At(v.boot)) == 0 {
		return open, nil
	}
	if err := v.lookPanes(ctx, s); err != nil {
		return nil, err
	}
	if !v.looked {
		return open, nil
	}
	left, changed := open.Prune(v.boot, v.live)
	if !changed {
		return open, nil
	}
	if err := s.port.Apply(ctx, workspace.PlanOpenTunnels(s.rootDir, s.wsID, left)); err != nil {
		if t := findTransport(err); t != nil {
			return nil, t
		}
		return nil, WrapError(CategoryGeneral, "tunnel.registry_failed", fmt.Sprintf("no se pudieron anotar los túneles abiertos de %s: %v", s.wsID, err), err)
	}
	return left, nil
}

// settleTunnels deja en el registro solo los túneles que siguen abiertos,
// antes de que el contenedor se detenga o se recree: después ya no se puede
// saber cuáles se cerraron a mano. Un fallo no impide apagar ni recrear: ese
// túnel quedaría por reabrir. Solo devuelve un corte de la conexión.
func settleTunnels(ctx context.Context, port targetPort, rootDir, wsDir string, id catalog.ID, containers []local.ContainerInfo) error {
	current := pickCurrentContainer(containers)
	if current == nil || !current.Running {
		return nil
	}
	// Solo lista los paneles: alcanza la configuración de zellij de la imagen.
	_, err := pruneTunnelsLocked(ctx, &transferSession{port: port, wsID: id, rootDir: rootDir, wsDir: wsDir, container: *current})
	if t := findTransport(err); t != nil {
		return t
	}
	return ctx.Err()
}

// TunnelOptions son los parámetros de `yoby tunnel up|down`.
type TunnelOptions struct {
	Workspace string
	Tunnel    string
	// Yes abre uno de producción sin preguntar, y JSON dice que no se puede
	// preguntar.
	Yes  bool
	JSON bool
	// Reviewed es el túnel que se mostró al confirmar en otra ventana: si
	// ahora lleva a otro lado, no se abre.
	Reviewed *TunnelInfo
	// Reopen es volver a abrir uno que estaba abierto en otro arranque, sin que
	// el usuario lo pida: si ya no está pendiente, o si para su puerto ya eligió
	// otro, no hace nada.
	Reopen bool
	// Attended es que quien lo abre sigue viendo su estado y puede ir a su
	// panel: no espera más si el túnel puede estar esperando una respuesta.
	Attended bool
}

// Lo que hizo un comando con su túnel.
const (
	TunnelDidOpen   = "opened"
	TunnelWasOpen   = "already_open"
	TunnelDidCancel = "cancelled"
	TunnelDidClose  = "closed"
	TunnelWasClosed = "already_closed"
	TunnelDidForget = "forgotten"
	TunnelDidFocus  = "focused"
)

// TunnelResult es el resultado de `yoby tunnel up|down`.
type TunnelResult struct {
	Workspace string `json:"workspace"`
	Tunnel    string `json:"tunnel"`
	Port      uint16 `json:"port"`
	// Action es opened, already_open, cancelled, closed, already_closed o
	// forgotten.
	Action string `json:"action"`
	// State es el estado en que quedó.
	State string `json:"state"`
	Code  *int   `json:"code,omitempty"`
	// Waiting dice que puede estar esperando una respuesta en su panel.
	Waiting bool `json:"waiting,omitempty"`
	// Replaced es el túnel del mismo puerto que se cerró para abrir este.
	Replaced string   `json:"replaced,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func (r TunnelResult) Text() string {
	var text string
	switch r.Action {
	case TunnelDidOpen:
		text = fmt.Sprintf("Túnel %s en la pestaña %s de %s, 127.0.0.1:%d: %s.", r.Tunnel, workspace.TunnelTab, r.Workspace, r.Port, tunnelStateText(r.State, r.Code))
		if r.Replaced != "" {
			text += fmt.Sprintf(" Reemplazó a %s, que quedó cerrado.", r.Replaced)
		}
	case TunnelWasOpen:
		text = fmt.Sprintf("%s ya tiene su panel en la pestaña %s de %s, 127.0.0.1:%d: %s.", r.Tunnel, workspace.TunnelTab, r.Workspace, r.Port, tunnelStateText(r.State, r.Code))
	case TunnelDidCancel:
		text = fmt.Sprintf("No se abrió %s.", r.Tunnel)
	case TunnelDidClose:
		text = fmt.Sprintf("Túnel %s de %s cerrado.", r.Tunnel, r.Workspace)
	case TunnelDidForget:
		text = fmt.Sprintf("%s estaba por reabrir en %s: ya no.", r.Tunnel, r.Workspace)
	case TunnelDidFocus:
		text = fmt.Sprintf("Panel de %s enfocado.", r.Tunnel)
	default:
		text = fmt.Sprintf("%s no estaba abierto en %s.", r.Tunnel, r.Workspace)
	}
	for _, w := range r.Warnings {
		text += "\nAviso: " + w
	}
	return text
}

// TunnelUp abre un túnel en un panel de la sesión del workspace y espera a que
// su puerto escuche. Si otro túnel tiene ese puerto, lo reemplaza.
func TunnelUp(ctx context.Context, opts TunnelOptions) (TunnelResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TunnelResult, error) {
		return tunnelUpAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func tunnelUpAt(ctx context.Context, catalogDir, localFile string, opts TunnelOptions, deps lifecycleDeps) (_ TunnelResult, err error) {
	defer func() { err = preferTransport(err) }()
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, opts.Workspace)
	if err != nil {
		return TunnelResult{}, err
	}
	proj := cat.Projects()[cat.Workspaces()[wsID].Project()]
	t, ok := proj.Tunnel(opts.Tunnel)
	if !ok {
		return TunnelResult{}, tunnelNotFound(opts.Tunnel, wsID, proj)
	}
	s, err := connectTransferSession(ctx, deps.open, cat, wsID, resolved)
	if err != nil {
		return TunnelResult{}, err
	}
	defer s.Close()
	res := TunnelResult{Workspace: wsID.String(), Tunnel: opts.Tunnel, Port: t.Port()}

	// check mira si se puede abrir; already dice que su panel ya está.
	check := func() (v tunnelView, already bool, err error) {
		out, err := sessionAction(ctx, s, "list-clients")
		if t := findTransport(err); t != nil {
			return v, false, t
		}
		if err != nil || len(workspace.SessionFocusedPanes(out)) == 0 {
			return v, false, NewError(CategoryGeneral, "tunnel.no_session", fmt.Sprintf(
				"nadie está conectado a la sesión de %s; abre su ventana con `yoby open %s`", wsID, wsID))
		}
		if v, err = observeTunnels(ctx, s, false); err != nil {
			return v, false, err
		}
		if !v.looked {
			return v, false, NewError(CategoryGeneral, "tunnel.open_failed", fmt.Sprintf(
				"no se pudieron mirar los paneles de la sesión de %s; vuelve a intentarlo", wsID))
		}
		if _, ok := v.live[opts.Tunnel]; ok {
			info := v.info(opts.Tunnel, &t)
			res.Action, res.State, res.Code, res.Port = TunnelWasOpen, info.State, info.Code, info.Port
			if info.Changed {
				res.Warnings = append(res.Warnings, fmt.Sprintf("la declaración de %s cambió: para usarla, ciérralo y ábrelo otra vez", opts.Tunnel))
				return v, true, nil
			}
			return v, true, warnServiceOff(ctx, s, proj, t, &res)
		}
		if err := checkTunnelMount(s, t); err != nil {
			return v, false, err
		}
		// El que se va a reemplazar es el que escucha, y no otro programa.
		serving := slices.ContainsFunc(v.sharing(opts.Tunnel, t.Port()), func(other string) bool {
			state, _ := v.record(other).State(true)
			return state == workspace.TunnelOpen
		})
		if v.listening[t.Port()] && !serving {
			return v, false, NewError(CategoryGeneral, "tunnel.port_in_use", fmt.Sprintf(
				"el puerto %d ya está en uso en %s: ciérralo, o cambia el de %s con `yoby project edit-tunnels %s`", t.Port(), wsID, opts.Tunnel, proj.ID()))
		}
		return v, false, nil
	}

	if err := s.prepareWith(ctx, deps.open, false, false); err != nil {
		return TunnelResult{}, err
	}
	first, already, err := check()
	if err != nil || already {
		return res, err
	}
	if r := opts.Reviewed; r != nil && (r.Destination != t.Destination() || r.Port != t.Port()) {
		return TunnelResult{}, NewError(CategoryGeneral, "tunnel.changed", fmt.Sprintf(
			"%s cambió mientras lo confirmabas: ahora lleva 127.0.0.1:%d a %s. No se abrió; vuelve a pedirlo", opts.Tunnel, t.Port(), interaction.DisplayPath(t.Destination())))
	}
	if first.production(t) && !opts.Yes {
		if opts.JSON || !deps.interactive() {
			return TunnelResult{}, NewError(CategoryGeneral, "tunnel.confirmation_required", fmt.Sprintf(
				"%s es de producción: lleva a %s. Confírmalo en una terminal o con --yes", opts.Tunnel, t.Destination()))
		}
		question := fmt.Sprintf("%s es de PRODUCCIÓN: lleva 127.0.0.1:%d a %s.\n", opts.Tunnel, t.Port(), interaction.DisplayPath(t.Destination()))
		if others := first.sharing(opts.Tunnel, t.Port()); len(others) > 0 {
			question += fmt.Sprintf("Reemplaza a %s, que se cierra.\n", strings.Join(others, ", "))
		}
		answer, err := askWithContext(ctx, deps.ask, question+TunnelProductionNotice+fmt.Sprintf("\n¿Abrirlo en %s? [s/N] ", wsID))
		if ctx.Err() != nil {
			return TunnelResult{}, ctx.Err()
		}
		if err != nil || !clipboard.IsYes(answer) {
			res.Action, res.State = TunnelDidCancel, workspace.TunnelClosed
			return res, nil
		}
	}
	keys, err := tunnelHostKeys(ctx, s, t)
	if err != nil {
		return TunnelResult{}, err
	}

	// Con la exclusión se vuelve a mirar: pudo cambiar mientras se preguntaba.
	if err := s.prepareWith(ctx, deps.open, false, true); err != nil {
		return TunnelResult{}, err
	}
	v, already, err := check()
	if err != nil || already {
		return res, err
	}
	if v.production(t) && !first.production(t) && !opts.Yes {
		return TunnelResult{}, NewError(CategoryGeneral, "tunnel.changed", fmt.Sprintf("%s pasó a ser de producción: no se abrió; vuelve a pedirlo", opts.Tunnel))
	}
	if opts.Reopen && !v.pending(opts.Tunnel, t.Port()) {
		res.Action, res.State = TunnelDidCancel, workspace.TunnelClosed
		return res, nil
	}
	replaced := v.sharing(opts.Tunnel, t.Port())
	if len(replaced) > 0 {
		v, err = replaceTunnels(ctx, s, v, replaced, t.Port())
	}
	if err == nil {
		err = openTunnelPane(ctx, s, t, keys, taskWorkDir(cat, wsID), tunnelService(proj, t), v)
	}
	if err != nil {
		return TunnelResult{}, afterReplacing(err, replaced)
	}
	s.Release()
	res.Action, res.Replaced = TunnelDidOpen, strings.Join(replaced, ", ")
	if res, err = waitTunnel(ctx, s, t, v.records[opts.Tunnel], opts.Attended, res); err != nil {
		return res, err
	}
	err = warnServiceOff(ctx, s, proj, t, &res)
	return res, err
}

// warnServiceOff agrega el aviso de que el servicio al que lleva t está
// apagado: el túnel escucha igual, y sirve cuando se encienda.
func warnServiceOff(ctx context.Context, s *transferSession, proj catalog.Project, t catalog.Tunnel, res *TunnelResult) error {
	name := tunnelService(proj, t)
	if name == "" {
		return nil
	}
	off, err := servicesOff(ctx, s, proj, []string{name}, true)
	if off[name] {
		res.Warnings = append(res.Warnings, fmt.Sprintf("el servicio %s está apagado: enciéndelo con `yoby service start %s %s`", name, s.wsID, name))
	}
	return err
}

// checkTunnelMount comprueba que el contenedor puede leer la configuración del
// ssh de t.
func checkTunnelMount(s *transferSession, t catalog.Tunnel) error {
	if _, _, ssh := t.Via(); ssh && !slices.ContainsFunc(s.container.Mounts, func(m local.ContainerMount) bool { return m.Destination == workspace.ContainerSSHConfigDir }) {
		return NewError(CategoryGeneral, "tunnel.open_failed", fmt.Sprintf(
			"el contenedor de %s es de una versión anterior y no monta %s; ejecuta `yoby open %s --recreate`", s.wsID, workspace.ContainerSSHConfigDir, s.wsID))
	}
	return nil
}

// replaceTunnels cierra los túneles names, que tienen port, y espera a que
// quede libre. Devuelve lo que se observa después: con su panel pudo irse la
// pestaña.
func replaceTunnels(ctx context.Context, s *transferSession, v tunnelView, names []string, port uint16) (tunnelView, error) {
	var p plan.Plan
	left := maps.Clone(v.registry)
	for _, name := range names {
		steps, _ := v.planClose(s, name)
		p.Add(steps.Steps...)
		delete(left, name)
	}
	p.Add(workspace.PlanOpenTunnels(s.rootDir, s.wsID, left).Steps...)
	if err := applySteps(ctx, s.port, p); err != nil {
		if t := findTransport(err); t != nil {
			return v, t
		}
		return v, WrapError(CategoryGeneral, "tunnel.close_failed", fmt.Sprintf("no se pudo cerrar %s en %s: %v", strings.Join(names, ", "), s.wsID, err), err)
	}
	deadline := time.Now().Add(tunnelFreeWait)
	for {
		after, err := observeTunnels(ctx, s, false)
		if err != nil {
			return after, err
		}
		if !after.looked {
			return after, NewError(CategoryGeneral, "tunnel.open_failed", fmt.Sprintf("no se pudieron mirar los paneles de la sesión de %s; vuelve a intentarlo", s.wsID))
		}
		if !after.listening[port] {
			return after, nil
		}
		if !time.Now().Before(deadline) {
			return after, NewError(CategoryGeneral, "tunnel.port_in_use", fmt.Sprintf("el puerto %d sigue en uso en %s", port, s.wsID))
		}
		if err := sleepContext(ctx, tunnelUpPoll); err != nil {
			return after, err
		}
	}
}

// pending dice si name estaba abierto en otro arranque y nadie abrió otro en
// port desde entonces.
func (v tunnelView) pending(name string, port uint16) bool {
	o, ok := v.registry[name]
	return ok && o.ContainerBoot != v.boot && len(v.sharing(name, port)) == 0
}

// afterReplacing agrega a err que los túneles names pudieron quedar cerrados:
// yoby no vuelve a ellos solo.
func afterReplacing(err error, names []string) error {
	e, ok := AsError(err)
	if !ok || len(names) == 0 || findTransport(err) != nil {
		return err
	}
	return WrapError(e.Category, e.Code, fmt.Sprintf("%s. Para abrirlo se cerró %s: míralo con `yoby tunnel list`", e.Message, strings.Join(names, ", ")), err).WithDetails(e.Details)
}

func tunnelNotFound(name string, wsID catalog.ID, proj catalog.Project) error {
	return NewError(CategoryGeneral, "tunnel.not_found", fmt.Sprintf(
		"%s no es un túnel de %s: el proyecto %s no lo declara", interaction.DisplayPath(name), wsID, proj.ID()))
}

// tunnelHostKeys busca en el known_hosts del target las claves del bastión.
func tunnelHostKeys(ctx context.Context, s *transferSession, t catalog.Tunnel) (workspace.KnownHostMatch, error) {
	pattern, ok := workspace.TunnelHostPattern(t)
	if !ok {
		return workspace.KnownHostMatch{}, nil
	}
	found, err := s.port.ObserveKnownHosts(ctx, []string{pattern})
	if err != nil {
		if t := findTransport(err); t != nil {
			return workspace.KnownHostMatch{}, t
		}
		return workspace.KnownHostMatch{}, WrapError(CategoryGeneral, "tunnel.open_failed", fmt.Sprintf("no se pudo leer el known_hosts del target de %s: %v", s.wsID, err), err)
	}
	keys := workspace.KnownHostMatch{Pattern: pattern}
	for _, m := range found {
		keys.Lines = append(keys.Lines, m.Lines...)
	}
	return keys, nil
}

// openTunnelPane anota el túnel y abre su panel, con la exclusión tomada. El
// registro va antes: si el comando se corta, uno de producción queda señalado.
func openTunnelPane(ctx context.Context, s *transferSession, t catalog.Tunnel, keys workspace.KnownHostMatch, dir, service string, v tunnelView) error {
	name := t.Name().String()
	failed := func(why any) error {
		return NewError(CategoryGeneral, "tunnel.open_failed", fmt.Sprintf("no se pudo abrir el panel de %s en %s: %v", name, s.wsID, why))
	}
	registry, _ := v.registry.Prune(v.boot, v.live)
	// Uno por puerto: tampoco queda otro por reabrir.
	maps.DeleteFunc(registry, func(_ string, o workspace.OpenTunnel) bool { return o.Port == t.Port() })
	registry[name] = workspace.OpenTunnel{ContainerBoot: v.boot, Production: v.production(t), Port: t.Port(), Destination: t.Destination(), Service: service, Opened: time.Now().UTC().Truncate(time.Second)}
	before := workspace.PlanTunnelSSH(s.rootDir, s.wsID, t, keys)
	before.Add(workspace.PlanOpenTunnels(s.rootDir, s.wsID, registry).Steps...)
	if err := s.port.Apply(ctx, before); err != nil {
		if t := findTransport(err); t != nil {
			return t
		}
		return failed(err)
	}
	err := s.port.Apply(ctx, workspace.PlanTunnelPane(workspace.TunnelUpInput{Workspace: s.wsID, Tunnel: t, Container: s.container.ID,
		OwnZellijConfig: s.ownZellijConfig, Dir: dir, Instance: v.instance, Panes: v.panes}))
	if t := findTransport(err); t != nil {
		return t
	}
	after := tunnelView{boot: v.boot}
	if lookErr := after.lookPanes(ctx, s); lookErr != nil {
		return lookErr
	}
	if _, ok := after.live[name]; ok {
		return nil
	}
	if after.looked {
		if _, cleanErr := pruneTunnelsLocked(ctx, s); findTransport(cleanErr) != nil {
			return cleanErr
		}
	}
	if err != nil {
		return failed(err)
	}
	return failed("zellij no lo creó; vuelve a intentarlo con la ventana del workspace abierta")
}

// waitTunnel espera, sin la exclusión, a que el puerto escuche. previous es lo
// anotado antes de abrirlo.
func waitTunnel(ctx context.Context, s *transferSession, t catalog.Tunnel, previous workspace.TunnelRecord, attended bool, res TunnelResult) (TunnelResult, error) {
	deadline := time.Now().Add(tunnelUpWait)
	for {
		var v tunnelView
		if err := v.lookRecords(ctx, s); err != nil {
			return res, err
		}
		var r *workspace.TunnelRecord
		if now, ok := v.records[res.Tunnel]; ok && (now.PID != previous.PID || now.Start != previous.Start) {
			r = &now
		}
		if r != nil && !r.Alive {
			res.State = workspace.TunnelClosed
			res.Warnings = append(res.Warnings, fmt.Sprintf("el panel de %s se cerró antes de conectar", res.Tunnel))
			return res, nil
		}
		res.State, res.Code = r.State(v.listening[t.Port()])
		res.Waiting = r.Waiting(v.listening[t.Port()])
		if res.State == workspace.TunnelOpen || attended && res.Waiting {
			return res, nil
		}
		if !time.Now().Before(deadline) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s todavía no escucha en el %d: sigue intentando, y su panel de la pestaña %s dice por qué o pide lo que le falta",
				res.Tunnel, t.Port(), workspace.TunnelTab))
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(tunnelUpPoll):
		}
	}
}

// TunnelDown termina un túnel y cierra solo su panel.
func TunnelDown(ctx context.Context, opts TunnelOptions) (TunnelResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TunnelResult, error) {
		return tunnelDownAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func tunnelDownAt(ctx context.Context, catalogDir, localFile string, opts TunnelOptions, deps lifecycleDeps) (_ TunnelResult, err error) {
	defer func() { err = preferTransport(err) }()
	s, proj, err := openTunnelSession(ctx, catalogDir, localFile, opts.Workspace, deps, true)
	if err != nil {
		return TunnelResult{}, err
	}
	defer s.Close()
	v, err := observeTunnels(ctx, s, false)
	if err != nil {
		return TunnelResult{}, err
	}
	t, declared := proj.Tunnel(opts.Tunnel)
	open, registered := v.registry[opts.Tunnel]
	_, hasPane := v.live[opts.Tunnel]
	if !declared && !registered && !hasPane {
		return TunnelResult{}, tunnelNotFound(opts.Tunnel, s.wsID, proj)
	}
	res := TunnelResult{Workspace: s.wsID.String(), Tunnel: opts.Tunnel, Port: open.Port, State: workspace.TunnelClosed, Action: TunnelWasClosed}
	if declared && !registered {
		res.Port = t.Port()
	}
	p, closed := v.planClose(s, opts.Tunnel)
	switch {
	case closed:
		res.Action = TunnelDidClose
	case registered && open.ContainerBoot != v.boot:
		res.Action = TunnelDidForget
	}
	if registered {
		left := maps.Clone(v.registry)
		delete(left, opts.Tunnel)
		// Después de cerrarlo: si esto falla, sigue señalado.
		p.Add(workspace.PlanOpenTunnels(s.rootDir, s.wsID, left).Steps...)
	}
	if err := applySteps(ctx, s.port, p); err != nil {
		if t := findTransport(err); t != nil {
			return TunnelResult{}, t
		}
		return TunnelResult{}, WrapError(CategoryGeneral, "tunnel.close_failed", fmt.Sprintf("no se pudo cerrar %s en %s: %v", opts.Tunnel, s.wsID, err), err)
	}
	return res, nil
}

// openTunnelSession se conecta con el workspace en marcha, con o sin su
// exclusión.
func openTunnelSession(ctx context.Context, catalogDir, localFile, name string, deps lifecycleDeps, lock bool) (*transferSession, catalog.Project, error) {
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return nil, catalog.Project{}, err
	}
	s, err := connectTransferSession(ctx, deps.open, cat, wsID, resolved)
	if err != nil {
		return nil, catalog.Project{}, err
	}
	if err := s.prepareWith(ctx, deps.open, false, lock); err != nil {
		s.Close()
		return nil, catalog.Project{}, err
	}
	return s, cat.Projects()[cat.Workspaces()[wsID].Project()], nil
}

// TunnelFocus lleva la sesión del workspace al panel de un túnel abierto, y su
// ventana de kitty al tab de la sesión (el control).
func TunnelFocus(ctx context.Context, opts TunnelOptions) (TunnelResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (TunnelResult, error) {
		return tunnelFocusAt(ctx, catalogDir, localFile, opts, defaultLifecycleDeps())
	})
}

func tunnelFocusAt(ctx context.Context, catalogDir, localFile string, opts TunnelOptions, deps lifecycleDeps) (_ TunnelResult, err error) {
	defer func() { err = preferTransport(err) }()
	s, _, err := openTunnelSession(ctx, catalogDir, localFile, opts.Workspace, deps, false)
	if err != nil {
		return TunnelResult{}, err
	}
	defer s.Close()
	var v tunnelView
	if err := v.lookPanes(ctx, s); err != nil {
		return TunnelResult{}, err
	}
	pane, ok := v.live[opts.Tunnel]
	if !ok {
		return TunnelResult{}, NewError(CategoryGeneral, "tunnel.not_open", fmt.Sprintf("%s ya no está abierto en %s", opts.Tunnel, s.wsID))
	}
	if err := s.port.Apply(ctx, workspace.PlanTunnelFocus(s.wsID, s.ownZellijConfig, s.container.ID, pane)); err != nil {
		if t := findTransport(err); t != nil {
			return TunnelResult{}, t
		}
		// zellij falla si el panel ya tiene el foco.
		out, lookErr := sessionAction(ctx, s, "list-clients")
		if t := findTransport(lookErr); t != nil {
			return TunnelResult{}, t
		}
		focused := lookErr == nil && slices.Contains(workspace.SessionFocusedPanes(out), fmt.Sprintf("terminal_%d", pane.ID))
		if !focused {
			return TunnelResult{}, WrapError(CategoryGeneral, "tunnel.focus_failed", fmt.Sprintf("no se pudo enfocar el panel de %s: %v", opts.Tunnel, err), err)
		}
	}
	res := TunnelResult{Workspace: s.wsID.String(), Tunnel: opts.Tunnel, Action: TunnelDidFocus, State: workspace.TunnelOpen}
	kitty, sockets := kittyWindows(deps.open, s.wsID)
	if len(sockets) == 0 || deps.open.hostApplier.Apply(ctx, terminal.PlanFocusWorkspaceTab(kitty, sockets[0], s.wsID)) != nil {
		res.Warnings = append(res.Warnings, "no se pudo enfocar la pestaña de la sesión en la ventana de "+s.wsID.String())
	}
	return res, nil
}

// productionTunnels son los túneles de producción abiertos en el arranque
// actual del contenedor, según el registro: no entra al contenedor.
func productionTunnels(port targetPort, wsDir string, id catalog.ID, proj catalog.Project, current local.ContainerInfo) ([]string, error) {
	open, err := readOpenTunnels(port, wsDir, id)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(open.At(bootOf(current)))) {
		t, declared := proj.Tunnel(name)
		if open[name].Production || (declared && t.Production()) {
			out = append(out, name)
		}
	}
	return out, nil
}
