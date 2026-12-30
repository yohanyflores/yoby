package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// `yoby service`: los servicios de un workspace (ADR-0049).

// serviceConn es un workspace conectado para un comando de servicios.
type serviceConn struct {
	connectedWorkspace
	proj   catalog.Project
	target string
}

// connectServices conecta con el target del workspace, sin su exclusión.
func connectServices(ctx context.Context, catalogDir, localFile, name string, deps lifecycleDeps) (serviceConn, func(), error) {
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return serviceConn{}, nil, err
	}
	c, closePort, err := connectWorkspaceUnlocked(ctx, deps, wsID, resolved)
	if err != nil {
		return serviceConn{}, nil, err
	}
	ws := cat.Workspaces()[wsID]
	return serviceConn{connectedWorkspace: c, proj: cat.Projects()[ws.Project()], target: ws.Target().String()}, closePort, nil
}

func (c serviceConn) notFound(name string) error {
	return NewError(CategoryGeneral, "service.not_found", fmt.Sprintf(
		"%s no es un servicio de %s: el proyecto %s no lo declara", interaction.DisplayPath(name), c.id, c.proj.ID()))
}

// serviceNames son los nombres de los servicios de set.
func serviceNames(set workspace.Services) []string {
	var out []string
	for _, svc := range set.List() {
		out = append(out, svc.Name())
	}
	return out
}

// ServiceInfo es un servicio de `yoby service list`.
type ServiceInfo struct {
	Name  string   `json:"name"`
	Image string   `json:"image"`
	Ports []uint16 `json:"ports"`
	// Auto dice si se enciende al abrir el workspace.
	Auto bool `json:"auto"`
	// Declared es false en uno que quedó de antes y el proyecto ya no
	// declara.
	Declared bool `json:"declared"`
	// State es stopped, starting, running o failed; Code, su código si
	// terminó con fallas.
	State string `json:"state"`
	Code  *int   `json:"code,omitempty"`
	// Running dice si su contenedor corre: uno con fallas puede seguir
	// corriendo, con un healthcheck que falla.
	Running bool `json:"running"`
	// Outdated dice que su contenedor se creó con otra configuración.
	Outdated bool `json:"outdated"`
	// Data dice que tiene datos, y StaleData, que se crearon con una
	// contraseña que el workspace ya no tiene.
	Data      bool `json:"data"`
	StaleData bool `json:"stale_data,omitempty"`
	// Forwards son sus reenvíos vivos en este host.
	Forwards []LiveForward `json:"forwards,omitempty"`
}

// StateText describe el estado del servicio.
func (s ServiceInfo) StateText() string {
	text := map[string]string{
		workspace.ServiceStopped: "apagado", workspace.ServiceStarting: "arrancando",
		workspace.ServiceRunning: "encendido", workspace.ServiceFailed: "con fallas",
	}[s.State]
	if s.Code != nil {
		text += fmt.Sprintf(" (código %d)", *s.Code)
	}
	if s.Outdated {
		text += ", desactualizado"
	}
	return text
}

// ServiceListResult es el resultado de `yoby service list`.
type ServiceListResult struct {
	Workspace string        `json:"workspace"`
	Project   string        `json:"project"`
	Services  []ServiceInfo `json:"services"`
	Warnings  []string      `json:"warnings,omitempty"`
}

func (r ServiceListResult) Text() string {
	var b strings.Builder
	if len(r.Services) == 0 {
		fmt.Fprintf(&b, "El proyecto %s no declara servicios. Agrégalos con `yoby project edit-services %s`.\n", r.Project, r.Project)
	} else {
		fmt.Fprintf(&b, "Servicios de %s:\n", r.Workspace)
	}
	for _, s := range r.Services {
		fmt.Fprintf(&b, "  %s\t%s\t%s", s.Name, s.StateText(), interaction.DisplayPath(s.Image))
		if len(s.Ports) > 0 {
			ports := make([]string, len(s.Ports))
			for i, p := range s.Ports {
				ports[i] = fmt.Sprint(p)
			}
			fmt.Fprintf(&b, "\tpuertos %s", strings.Join(ports, ", "))
		}
		switch {
		case !s.Declared:
			b.WriteString("\tya no está declarado")
		case !s.Auto:
			b.WriteString("\ta pedido")
		}
		for _, f := range s.Forwards {
			fmt.Fprintf(&b, "\t%d → 127.0.0.1:%d", f.Port, f.Local)
		}
		if s.StaleData {
			b.WriteString("\tcon datos de otra contraseña")
		}
		b.WriteString("\n")
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "Aviso: %s\n", w)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ServiceList lista los servicios de un workspace.
func ServiceList(ctx context.Context, name string) (ServiceListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceListResult, error) {
		return serviceListAt(ctx, catalogDir, localFile, name, defaultServiceDeps())
	})
}

// serviceDeps son los bordes de los comandos de servicios.
type serviceDeps struct {
	lifecycleDeps
	// forwards son los reenvíos vivos de los servicios de ws en este host.
	forwards func(ws string) []local.ForwardRecord
}

func defaultServiceDeps() serviceDeps {
	return serviceDeps{lifecycleDeps: defaultLifecycleDeps(), forwards: func(ws string) []local.ForwardRecord {
		return local.ListServiceForwards(local.ForwardsDir(os.Getenv("XDG_RUNTIME_DIR")), ws)
	}}
}

func serviceListAt(ctx context.Context, catalogDir, localFile, name string, deps serviceDeps) (_ ServiceListResult, err error) {
	defer func() { err = preferTransport(err) }()
	c, closePort, err := connectServices(ctx, catalogDir, localFile, name, deps.lifecycleDeps)
	if err != nil {
		return ServiceListResult{}, err
	}
	defer closePort()
	set, notices, err := c.services(ctx, c.proj)
	if err != nil {
		return ServiceListResult{}, err
	}
	state, err := c.servicesState(ctx)
	if err != nil {
		return ServiceListResult{}, err
	}
	secret, err := c.readServicesSecret()
	if err != nil {
		return ServiceListResult{}, err
	}
	stale := state.StaleData(set, c.project, secret)
	data := state.WithData()
	var forwards []local.ForwardRecord
	if deps.forwards != nil {
		forwards = deps.forwards(c.id.String())
	}
	res := ServiceListResult{Workspace: c.id.String(), Project: c.proj.ID().String(), Services: []ServiceInfo{}, Warnings: notices}
	add := func(info ServiceInfo, svc workspace.Service) error {
		container := state.Container(info.Name)
		info.State, info.Code = container.State()
		info.Running = container != nil && container.Running
		info.Outdated = info.Declared && svc.Outdated(container)
		info.Data, info.StaleData = slices.Contains(data, info.Name), stale[info.Name]
		if container != nil && info.Image == "" {
			info.Image = container.Image
		}
		info.Ports = svc.Ports()
		if info.Image != "" {
			ports, err := c.imagePorts(ctx, info.Image)
			if err != nil {
				return err
			}
			info.Ports = append(info.Ports, ports...)
		}
		slices.Sort(info.Ports)
		info.Ports = slices.Compact(info.Ports)
		if info.Ports == nil {
			info.Ports = []uint16{}
		}
		for _, f := range forwards {
			if f.Service == info.Name {
				info.Forwards = append(info.Forwards, LiveForward{Service: f.Service, Port: f.Port, Local: f.Local, PID: f.PID, State: f.State})
			}
		}
		res.Services = append(res.Services, info)
		return nil
	}
	for _, svc := range set.List() {
		if err := add(ServiceInfo{Name: svc.Name(), Image: svc.Image(), Auto: !svc.Manual(), Declared: true}, svc); err != nil {
			return ServiceListResult{}, err
		}
	}
	for _, left := range state.Leftovers(serviceNames(set)) {
		if err := add(ServiceInfo{Name: left}, workspace.Service{}); err != nil {
			return ServiceListResult{}, err
		}
	}
	slices.SortFunc(res.Services, func(a, b ServiceInfo) int { return strings.Compare(a.Name, b.Name) })
	return res, nil
}

// portsByImage guarda los puertos que declara cada imagen ya descargada: el
// control los pide cada pocos segundos.
var portsByImage sync.Map // project + imagen → []uint16

// imagePorts son los puertos que declara una imagen, si está en el target.
func (c connectedWorkspace) imagePorts(ctx context.Context, ref string) ([]uint16, error) {
	key := c.project + "\x00" + ref
	if v, ok := portsByImage.Load(key); ok {
		return v.([]uint16), nil
	}
	info, err := c.port.DockerImageDetails(ctx, ref)
	if err != nil {
		if t := findTransport(err); t != nil {
			return nil, t
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Sin descargar, o una que no se puede leer: solo se sabe lo que dice
		// el fragmento.
		return nil, nil
	}
	portsByImage.Store(key, info.Ports)
	return info.Ports, nil
}

// ServiceRunOptions son los parámetros de `yoby service start|stop|restart`.
type ServiceRunOptions struct {
	Workspace string
	Services  []string
	// Progress recibe el progreso; nil lo calla (--json).
	Progress io.Writer
}

// Lo que hizo un comando con sus servicios.
const (
	ServiceDidStart   = "started"
	ServiceDidRestart = "restarted"
	ServiceDidStop    = "stopped"
)

// ServiceRunResult es el resultado de `yoby service start|stop|restart`.
type ServiceRunResult struct {
	Workspace string `json:"workspace"`
	// Action es started, stopped o restarted.
	Action string `json:"action"`
	// Services son los que cambió, y Already, los que ya estaban así.
	Services []string `json:"services"`
	Already  []string `json:"already,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func (r ServiceRunResult) Text() string {
	verb := map[string]string{ServiceDidStart: "Encendido", ServiceDidRestart: "Vuelto a crear", ServiceDidStop: "Apagado"}[r.Action]
	var lines []string
	if len(r.Services) > 0 {
		lines = append(lines, fmt.Sprintf("%s en %s: %s.", verb, r.Workspace, strings.Join(r.Services, ", ")))
	}
	if len(r.Already) > 0 {
		state := "encendido"
		if r.Action == ServiceDidStop {
			state = "apagado"
		}
		lines = append(lines, fmt.Sprintf("Ya estaba %s: %s.", state, strings.Join(r.Already, ", ")))
	}
	if len(lines) == 0 {
		what := "no hay servicios que encender: el proyecto no declara ninguno que arranque solo"
		if r.Action != ServiceDidStart {
			what = "no hay servicios encendidos"
		}
		lines = append(lines, fmt.Sprintf("En %s %s.", r.Workspace, what))
	}
	for _, w := range r.Warnings {
		lines = append(lines, "Aviso: "+w)
	}
	return strings.Join(lines, "\n")
}

// ServiceStart enciende servicios de un workspace en marcha y espera a que
// queden listos.
func ServiceStart(ctx context.Context, opts ServiceRunOptions) (ServiceRunResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceRunResult, error) {
		return serviceStartAt(ctx, catalogDir, localFile, opts, false, defaultServiceDeps())
	})
}

// ServiceRestart vuelve a crear servicios con su configuración actual, sin
// tocar sus datos.
func ServiceRestart(ctx context.Context, opts ServiceRunOptions) (ServiceRunResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceRunResult, error) {
		return serviceStartAt(ctx, catalogDir, localFile, opts, true, defaultServiceDeps())
	})
}

func serviceStartAt(ctx context.Context, catalogDir, localFile string, opts ServiceRunOptions, restart bool, deps serviceDeps) (_ ServiceRunResult, err error) {
	defer func() { err = preferTransport(err) }()
	c, closePort, err := connectServices(ctx, catalogDir, localFile, opts.Workspace, deps.lifecycleDeps)
	if err != nil {
		return ServiceRunResult{}, err
	}
	defer closePort()
	set, _, err := c.services(ctx, c.proj)
	if err != nil {
		return ServiceRunResult{}, err
	}
	names := opts.Services
	for _, n := range names {
		if _, ok := set.Get(n); !ok {
			return ServiceRunResult{}, c.notFound(n)
		}
	}
	runner, state, notices, err := c.prepareRun(ctx, opts.Progress)
	if err != nil {
		return ServiceRunResult{}, err
	}
	action := ServiceDidStart
	switch {
	case restart:
		action = ServiceDidRestart
		if len(names) == 0 {
			for _, svc := range runner.set.List() {
				if ct := state.Container(svc.Name()); ct != nil && ct.Running {
					names = append(names, svc.Name())
				}
			}
		}
	case len(names) == 0:
		names = runner.set.AutoStart()
	}
	res := ServiceRunResult{Workspace: c.id.String(), Action: action, Services: []string{}, Warnings: notices}
	outcomes, err := runner.start(ctx, names, restart)
	if err != nil {
		return ServiceRunResult{}, err
	}
	if err := outcomesError(outcomes); err != nil {
		return ServiceRunResult{}, err
	}
	for _, o := range outcomes {
		if o.Already {
			// Al reiniciar, una dependencia que ya corría no dice nada.
			if !restart {
				res.Already = append(res.Already, o.Name)
			}
			continue
		}
		res.Services = append(res.Services, o.Name)
	}
	return res, nil
}

// outcomesError junta en un error los servicios que no encendieron: el
// código, el del primero.
func outcomesError(outcomes []serviceOutcome) error {
	var first *Error
	var messages []string
	for _, o := range outcomes {
		if o.Err == nil {
			continue
		}
		if first == nil {
			first = o.Err
		}
		messages = append(messages, o.Err.Message)
	}
	if first == nil {
		return nil
	}
	out := *first
	out.Message = strings.Join(messages, "\n")
	return &out
}

// prepareRun deja todo listo para encender servicios con el workspace en
// marcha: los homologa, comprueba que los que hay sean de esta raíz y
// publica la contraseña. Falla con workspace.busy si otro comando tiene el
// workspace, y suelta la exclusión al volver.
func (c serviceConn) prepareRun(ctx context.Context, progress io.Writer) (*serviceRunner, workspace.ServicesState, []string, error) {
	fail := func(err error) (*serviceRunner, workspace.ServicesState, []string, error) {
		return nil, workspace.ServicesState{}, nil, err
	}
	set, notices, err := c.services(ctx, c.proj)
	if err != nil {
		return fail(err)
	}
	release, err := c.port.LockWorkspace(c.project)
	if err != nil {
		return fail(err)
	}
	defer release()
	containers, err := c.containers(ctx)
	if err != nil {
		return fail(err)
	}
	current := pickCurrentContainer(containers)
	if current == nil || !current.Running {
		return fail(NewError(CategoryGeneral, "workspace.not_running", fmt.Sprintf(
			"el contenedor de %s no está en marcha; ejecuta `yoby open %s` primero", c.id, c.id)))
	}
	state, err := c.servicesState(ctx)
	if err != nil {
		return fail(err)
	}
	secret, err := publishServicesSecret(ctx, c.port, c.root, c.dir, c.id, c.proj.Services().Declared())
	if err != nil {
		return fail(err)
	}
	return &serviceRunner{connectedWorkspace: c.connectedWorkspace, set: set, secret: secret, boot: bootOf(*current), progress: progress}, state, notices, nil
}

// ServiceStop apaga servicios, sin borrar nada.
func ServiceStop(ctx context.Context, opts ServiceRunOptions) (ServiceRunResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceRunResult, error) {
		return serviceStopAt(ctx, catalogDir, localFile, opts, defaultServiceDeps())
	})
}

func serviceStopAt(ctx context.Context, catalogDir, localFile string, opts ServiceRunOptions, deps serviceDeps) (_ ServiceRunResult, err error) {
	defer func() { err = preferTransport(err) }()
	c, closePort, err := connectServices(ctx, catalogDir, localFile, opts.Workspace, deps.lifecycleDeps)
	if err != nil {
		return ServiceRunResult{}, err
	}
	defer closePort()
	// Un fragmento que no vale no impide apagar: solo falta el orden.
	set, _, serr := c.services(ctx, c.proj)
	if t := findTransport(serr); t != nil {
		return ServiceRunResult{}, t
	}
	release, err := c.port.LockWorkspace(c.project)
	if err != nil {
		return ServiceRunResult{}, err
	}
	defer release()
	state, err := c.servicesState(ctx)
	if err != nil {
		return ServiceRunResult{}, err
	}
	res := ServiceRunResult{Workspace: c.id.String(), Action: ServiceDidStop, Services: []string{}}
	for _, n := range opts.Services {
		ct := state.Container(n)
		if _, declared := set.Get(n); !declared && ct == nil {
			if serr != nil {
				return ServiceRunResult{}, serr
			}
			return ServiceRunResult{}, c.notFound(n)
		}
		if ct == nil || !ct.Running {
			res.Already = append(res.Already, n)
		}
	}
	var names []string
	if len(opts.Services) > 0 {
		names = opts.Services
	}
	p, stopped := state.PlanStopServices(names, serviceNames(set))
	if len(p.Steps) > 0 {
		if err := c.port.Apply(ctx, p); err != nil {
			return ServiceRunResult{}, serviceStopFailed(c.id, err)
		}
	}
	res.Services = append(res.Services, stopped...)
	return res, nil
}

func serviceStopFailed(id catalog.ID, err error) error {
	if t := findTransport(err); t != nil {
		return t
	}
	if errors.Is(err, local.ErrDockerUnavailable) {
		return mapTargetApplyError(err)
	}
	return WrapError(CategoryGeneral, "service.stop_failed", fmt.Sprintf("no se pudieron apagar los servicios de %s: %s", id, commandDiagnostic(err)), err)
}

// serviceLogTail son las últimas líneas que muestra `service logs`.
const serviceLogTail = 200

// ServiceLogsOptions son los parámetros de `yoby service logs`.
type ServiceLogsOptions struct {
	Workspace string
	Service   string
}

// ServiceLogsResult es la salida de un servicio, tal cual la escribió.
type ServiceLogsResult struct {
	Workspace string `json:"workspace"`
	Service   string `json:"service"`
	// Created dice si el servicio tiene un contenedor: sin él no hay salida.
	Created bool   `json:"created"`
	Output  string `json:"output"`
}

func (r ServiceLogsResult) Text() string {
	if !r.Created {
		return fmt.Sprintf("%s todavía no se encendió en %s: no hay salida.", r.Service, r.Workspace)
	}
	return strings.TrimSuffix(r.Output, "\n")
}

// ServiceLogs devuelve las últimas líneas de la salida de un servicio,
// también si ya terminó.
func ServiceLogs(ctx context.Context, opts ServiceLogsOptions) (ServiceLogsResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceLogsResult, error) {
		return serviceLogsAt(ctx, catalogDir, localFile, opts, nil, defaultServiceDeps())
	})
}

// ServiceFollowLogs escribe en w la salida de un servicio y la sigue hasta que
// ctx se cancela o el servicio termina.
func ServiceFollowLogs(ctx context.Context, opts ServiceLogsOptions, w io.Writer) (ServiceLogsResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceLogsResult, error) {
		return serviceLogsAt(ctx, catalogDir, localFile, opts, w, defaultServiceDeps())
	})
}

func serviceLogsAt(ctx context.Context, catalogDir, localFile string, opts ServiceLogsOptions, follow io.Writer, deps serviceDeps) (_ ServiceLogsResult, err error) {
	defer func() { err = preferTransport(err) }()
	c, closePort, err := connectServices(ctx, catalogDir, localFile, opts.Workspace, deps.lifecycleDeps)
	if err != nil {
		return ServiceLogsResult{}, err
	}
	defer closePort()
	state, err := c.servicesState(ctx)
	if err != nil {
		return ServiceLogsResult{}, err
	}
	res := ServiceLogsResult{Workspace: c.id.String(), Service: opts.Service}
	ct := state.Container(opts.Service)
	if ct == nil {
		// Con un fragmento que no vale, que es por qué no arrancó, eso es lo
		// que hay que decir.
		set, _, err := c.services(ctx, c.proj)
		if err != nil {
			return ServiceLogsResult{}, err
		}
		if _, ok := set.Get(opts.Service); !ok {
			return ServiceLogsResult{}, c.notFound(opts.Service)
		}
		return res, nil
	}
	res.Created = true
	if follow != nil {
		err := c.port.FollowLogs(ctx, ct.ID, serviceLogTail, follow)
		if err != nil && !isBrokenLogs(ctx, err) {
			return ServiceLogsResult{}, logsFailed(opts.Service, err)
		}
		return res, nil
	}
	if res.Output, err = c.port.ContainerLogs(ctx, ct.ID, serviceLogTail); err != nil {
		return ServiceLogsResult{}, logsFailed(opts.Service, err)
	}
	return res, nil
}

func logsFailed(service string, err error) error {
	if t := findTransport(err); t != nil {
		return t
	}
	if errors.Is(err, local.ErrDockerUnavailable) {
		return mapContainerLookupError(err)
	}
	return WrapError(CategoryGeneral, "service.logs_failed", fmt.Sprintf("no se pudo leer la salida de %s: %v", service, err), err)
}

// ServiceResetOptions son los parámetros de `yoby service reset`.
type ServiceResetOptions struct {
	Workspace string
	Service   string
	Yes       bool
	// JSON dice si la salida es --json: entonces no se pregunta.
	JSON bool
	// Reviewed es lo que se mostró al confirmar en otra ventana: con Yes, un
	// volumen que no estaba ahí no se borra.
	Reviewed *ServiceResetResult
	Progress io.Writer
}

// ServiceResetResult es lo que borra vaciar un servicio, y si se borró.
type ServiceResetResult struct {
	Workspace string `json:"workspace"`
	Service   string `json:"service"`
	// Volumes son sus volúmenes en Docker; Running, si estaba encendido.
	Volumes  []string `json:"volumes"`
	Running  bool     `json:"running"`
	Reset    bool     `json:"reset"`
	Started  bool     `json:"started"`
	Warnings []string `json:"warnings,omitempty"`
}

func (r ServiceResetResult) review() string {
	text := fmt.Sprintf("Datos de %s en %s: ", r.Service, r.Workspace)
	if len(r.Volumes) == 0 {
		text += "no tiene volúmenes con nombre; se borra lo que haya guardado en su contenedor"
	} else {
		text += strings.Join(r.Volumes, ", ")
	}
	return text + ". No se pueden recuperar.\n"
}

func (r ServiceResetResult) Text() string {
	if !r.Reset {
		return r.review() + "No se borró nada: repite con --yes para borrarlos."
	}
	text := fmt.Sprintf("Borrados los datos de %s en %s", r.Service, r.Workspace)
	if r.Started {
		text += "; se volvió a encender, vacío"
	}
	text += "."
	for _, w := range r.Warnings {
		text += "\nAviso: " + w
	}
	return text
}

// ServiceReset borra los datos de un servicio, después de confirmar, y lo
// vuelve a encender si estaba encendido.
func ServiceReset(ctx context.Context, opts ServiceResetOptions) (ServiceResetResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (ServiceResetResult, error) {
		return serviceResetAt(ctx, catalogDir, localFile, opts, defaultServiceDeps())
	})
}

func serviceResetAt(ctx context.Context, catalogDir, localFile string, opts ServiceResetOptions, deps serviceDeps) (_ ServiceResetResult, err error) {
	defer func() { err = preferTransport(err) }()
	none := ServiceResetResult{}
	c, closePort, err := connectServices(ctx, catalogDir, localFile, opts.Workspace, deps.lifecycleDeps)
	if err != nil {
		return none, err
	}
	defer closePort()
	set, notices, err := c.services(ctx, c.proj)
	if err != nil {
		return none, err
	}
	review := func() (workspace.ServiceReset, string, error) {
		state, err := c.servicesState(ctx)
		if err != nil {
			return workspace.ServiceReset{}, "", err
		}
		r, found := state.PlanReset(set, c.project, opts.Service)
		if !found {
			return r, "", c.notFound(opts.Service)
		}
		if len(r.SharedWith) > 0 {
			return r, "", NewError(CategoryGeneral, "service.shared_volume", fmt.Sprintf(
				"%s comparte el volumen %s con %s: no se borró nada", opts.Service, r.Shared, strings.Join(r.SharedWith, ", ")))
		}
		return r, state.RootHash, nil
	}
	r, _, err := review()
	if err != nil {
		return none, err
	}
	res := ServiceResetResult{Workspace: c.id.String(), Service: opts.Service, Volumes: append([]string{}, r.Volumes...), Running: r.Running, Warnings: notices}
	if !opts.Yes {
		if opts.JSON || !deps.interactive() {
			return res, nil
		}
		answer, err := askWithContext(ctx, deps.ask, res.review()+fmt.Sprintf("¿Borrar los datos de %s? [s/N] ", opts.Service))
		if err != nil || !clipboard.IsYes(answer) {
			return none, WrapError(CategoryGeneral, "service.reset_cancelled", fmt.Sprintf("los datos de %s no cambiaron", opts.Service), err)
		}
		shown := res
		opts.Reviewed = &shown
	}
	// Con la exclusión se vuelve a mirar: pudo cambiar mientras se preguntaba.
	if err := func() error {
		release, err := c.port.LockWorkspace(c.project)
		if err != nil {
			return err
		}
		defer release()
		r, rootHash, err := review()
		if err != nil {
			return err
		}
		if opts.Reviewed != nil {
			if extra := missingFrom(r.Volumes, opts.Reviewed.Volumes); len(extra) > 0 {
				return NewError(CategoryGeneral, "service.reset_changed", fmt.Sprintf(
					"%s cambió mientras lo confirmabas: ahora también se borraría %s. No se borró nada; vuelve a pedirlo", opts.Service, strings.Join(extra, ", ")))
			}
		}
		res.Volumes, res.Running = append([]string{}, r.Volumes...), r.Running
		if err := applySteps(ctx, c.port, r.Plan(rootHash)); err != nil {
			if t := findTransport(err); t != nil {
				return t
			}
			return WrapError(CategoryGeneral, "service.reset_failed", fmt.Sprintf(
				"no se pudieron borrar los datos de %s: %s\nRepite `yoby service reset %s %s` para completarlo", opts.Service, commandDiagnostic(err), c.id, opts.Service), err)
		}
		return nil
	}(); err != nil {
		return none, err
	}
	res.Reset = true
	if _, declared := set.Get(opts.Service); !declared || !res.Running {
		return res, nil
	}
	runner, _, _, err := c.prepareRun(ctx, opts.Progress)
	if err == nil {
		var outcomes []serviceOutcome
		if outcomes, err = runner.start(ctx, []string{opts.Service}, false); err == nil {
			err = outcomesError(outcomes)
		}
	}
	if err != nil {
		if e, ok := AsError(err); ok {
			out := *e
			out.Message = fmt.Sprintf("se borraron los datos de %s, pero no se volvió a encender: %s", opts.Service, e.Message)
			return none, &out
		}
		return none, err
	}
	res.Started = true
	return res, nil
}

// missingFrom son los de now que no estaban en shown.
func missingFrom(now, shown []string) []string {
	return slices.DeleteFunc(slices.Clone(now), func(s string) bool { return slices.Contains(shown, s) })
}

func applySteps(ctx context.Context, port targetPort, p plan.Plan) error {
	if len(p.Steps) == 0 {
		return nil
	}
	return port.Apply(ctx, p)
}
