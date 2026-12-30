package commands

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/interaction"
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// Tiempos de `yoby forward` (ADR-0030; tarea 1.2 de puertos).
const (
	// forwardInterval es cada cuánto se observa el contenedor mientras se
	// reenvía.
	forwardInterval = 3 * time.Second
	// forwardBackoffMin y forwardBackoffMax acotan la espera entre intentos
	// de reconexión, que se duplica.
	forwardBackoffMin = time.Second
	forwardBackoffMax = 30 * time.Second
	// forwardPoll es la espera entre comprobaciones de una escucha.
	forwardPoll = 250 * time.Millisecond
	// forwardBridgeTries son las comprobaciones de un puente recién
	// arrancado (unos dos segundos).
	forwardBridgeTries = 8
	// forwardCleanupTimeout es el plazo de la detención de los puentes al
	// terminar, por la conexión abierta y por una nueva.
	forwardCleanupTimeout = 5 * time.Second
	// forwardReadyTimeout es el plazo para que cada puerto local acepte
	// conexiones después de arrancar el transporte.
	forwardReadyTimeout = 15 * time.Second
	// forwardTickTimeout es el plazo de cada vuelta de observación: una
	// conexión que no contesta (sin EOF) cuenta como un corte.
	forwardTickTimeout = 30 * time.Second
)

// ForwardOptions agrupa los parámetros de
// `yoby forward [--workspace <ws>] [<servicio>:]<puerto>[:<local>]…`.
type ForwardOptions struct {
	Workspace string
	Ports     []string
	// OpenBrowser, en `--window` y `--keep`, abre el navegador la primera
	// vez que el reenvío queda listo (on_appear = "open", ADR-0044).
	OpenBrowser bool
}

// ForwardedPort es la correspondencia de un puerto reenviado.
type ForwardedPort struct {
	// Service es el servicio del puerto; vacío, el contenedor del workspace.
	Service string `json:"service,omitempty"`
	Port    uint16 `json:"port"`
	Local   uint16 `json:"local"`
	// Changed dice si yoby eligió un puerto local distinto del del contenedor
	// (ocupado o privilegiado); un local indicado no cuenta como cambiado.
	Changed bool `json:"changed"`
	// Bridge dice si hay un puente en el contenedor para este puerto.
	Bridge bool `json:"bridge"`
}

// ForwardResult es lo que `forward` informa al quedar listo.
type ForwardResult struct {
	Workspace string          `json:"workspace"`
	Ports     []ForwardedPort `json:"ports"`
}

func (r ForwardResult) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Reenviando puertos de %s (Ctrl+C para terminar):\n", r.Workspace)
	for _, p := range r.Ports {
		var notes []string
		if p.Bridge {
			notes = append(notes, "con puente")
		}
		if p.Changed {
			notes = append(notes, "puerto local cambiado")
		}
		line := fmt.Sprintf("  %s → 127.0.0.1:%d", interaction.PortLabel(p.Service, p.Port), p.Local)
		if len(notes) > 0 {
			line += " (" + strings.Join(notes, ", ") + ")"
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ForwardEvent es un aviso de `forward` mientras corre: lo escribe el CLI en
// la salida de errores.
type ForwardEvent struct {
	Code    string
	Port    uint16
	Message string
}

// LiveForward es un reenvío vivo de un puerto, según su registro (ADR-0044).
type LiveForward struct {
	// Service es el servicio del puerto; vacío, el contenedor del workspace.
	Service string `json:"service,omitempty"`
	Port    uint16 `json:"port"`
	Local   uint16 `json:"local"`
	PID     int    `json:"pid"`
	// State es ready o retrying.
	State string `json:"state"`
}

// ForwardListResult es el resultado de `yoby forward --list`.
type ForwardListResult struct {
	Workspace string         `json:"workspace"`
	Ports     []ListenedPort `json:"ports"`
}

// ListenedPort es un puerto del workspace: uno que escucha en el
// contenedor, uno reenviado o uno configurado (ADR-0044).
type ListenedPort struct {
	Port uint16 `json:"port"`
	// Scope es all, container, localhost u other; none si no escucha.
	Scope string `json:"scope"`
	// Listening dice si algo escucha en el puerto dentro del contenedor.
	Listening bool `json:"listening"`
	// Reachable dice si forward llega al puerto.
	Reachable bool `json:"reachable"`
	// Config es su configuración efectiva.
	Config PortConfig `json:"config"`
	// Forward es su reenvío vivo, si lo hay.
	Forward *LiveForward `json:"forward,omitempty"`
}

// Estados de un puerto, del que sale su color en la ficha (ADR-0044).
const (
	PortStatusOK       = "ok"       // verde: reenviado, con una aplicación detrás
	PortStatusNoApp    = "no_app"   // amarillo: reenviado, sin aplicación detrás
	PortStatusRetrying = "retrying" // amarillo: reenviado, reintentando
	PortStatusBroken   = "broken"   // rojo: reenviado, pero forward no llega a donde escucha
	PortStatusDown     = "down"     // rojo: definido, sin reenviar
	PortStatusIdle     = "idle"     // sin color: sin definir ni reenviar
)

// Status es el estado del puerto para la ficha.
func (p ListenedPort) Status() string {
	switch {
	case p.Forward == nil && p.Config.Declared:
		return PortStatusDown
	case p.Forward == nil:
		return PortStatusIdle
	case p.Forward.State == local.ForwardRetrying:
		return PortStatusRetrying
	case !p.Listening:
		return PortStatusNoApp
	case p.Reachable:
		return PortStatusOK
	}
	return PortStatusBroken
}

func (r ForwardListResult) Text() string {
	if len(r.Ports) == 0 {
		return fmt.Sprintf("Ningún puerto TCP escucha en el contenedor de %s.", r.Workspace)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Puertos de %s:\n", r.Workspace)
	for _, p := range r.Ports {
		scope := "no escucha"
		if p.Listening {
			scope = scopeText(p.Scope)
		}
		line := fmt.Sprintf("  %d", p.Port)
		if p.Config.Label != "" {
			line += " (" + p.Config.Label + ")"
		}
		line += "\t" + scope
		switch {
		case p.Forward != nil:
			line += fmt.Sprintf("\treenviado a 127.0.0.1:%d", p.Forward.Local)
			if p.Forward.State == local.ForwardRetrying {
				line += ", reintentando"
			}
		case p.Config.Declared:
			line += "\tdefinido, sin reenviar"
		}
		// Lo configurado que no es lo de siempre.
		var conf []string
		if p.Config.Local != 0 {
			conf = append(conf, fmt.Sprintf("local fijo %d", p.Config.Local))
		}
		if p.Config.OnAppear != "" && (p.Config.OnAppear != "notify" || p.Config.OnAppearFrom == catalog.PortFromProject || p.Config.OnAppearFrom == catalog.PortFromWorkspace) {
			conf = append(conf, "al aparecer: "+p.Config.OnAppear)
		}
		if len(conf) > 0 {
			line += "\t(" + strings.Join(conf, ", ") + ")"
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func scopeText(scope string) string {
	switch scope {
	case "all":
		return "todas las interfaces"
	case "container":
		return "la IP del contenedor"
	case "localhost":
		return "solo localhost (con puente)"
	}
	return "otra dirección (forward no la alcanza)"
}

// forwardTransport lleva los puertos locales hasta la IP del contenedor: el
// proxy en el mismo proceso (target local) o un `ssh -L` (remoto).
type forwardTransport interface {
	// Start arranca el reenvío hacia ip, o lo mueve si ya estaba en marcha, y
	// espera a que cada puerto local acepte conexiones.
	Start(ctx context.Context, ip netip.Addr) error
	// Pause deja de mandar conexiones nuevas a la IP anterior mientras no
	// hay un contenedor observado; el siguiente Start lo reanuda.
	Pause()
	// Done se cierra si el reenvío terminó solo; nil si eso no pasa.
	Done() <-chan struct{}
	// Stop termina el reenvío y suelta los puertos locales.
	Stop()
}

// forwardDeps son los bordes de `forward`.
type forwardDeps struct {
	open   openDeps
	getenv func(string) string
	// listen prueba un puerto local libre y se queda con él.
	listen func(port uint16) (net.Listener, error)
	// newTransport arma el transporte para la conexión port, con los puertos
	// del contenedor, los locales y sus listeners.
	newTransport func(port targetPort, ports, locals []uint16, listeners []net.Listener) (forwardTransport, error)
	// after es el reloj: las esperas de la observación, de la reconexión y de
	// las comprobaciones.
	after func(d time.Duration) <-chan time.Time
	// tickTimeout es el plazo de cada vuelta de observación.
	tickTimeout time.Duration
	// findKittySocket busca el socket vivo de la ventana de kitty de un
	// workspace (ADR-0043).
	findKittySocket func(dir, ws string) (string, bool)
	// Los reenvíos vivos (ADR-0044): listar, detener y abrir en el navegador.
	listRecords func(dir, ws string) map[uint16]local.ForwardRecord
	// serviceRecords son los de los servicios (ADR-0049); nil, ninguno.
	serviceRecords func(dir, ws string) []local.ForwardRecord
	stopForward    func(r local.ForwardRecord) error
	openURL        func(ctx context.Context, url string) error
	pid            int
}

// liveForwards son los reenvíos vivos de service en ws, por puerto; con
// service vacío, los del contenedor del workspace.
func (d forwardDeps) liveForwards(ws, service string) map[uint16]local.ForwardRecord {
	if service == "" {
		return d.listRecords(d.recordsDir(), ws)
	}
	out := map[uint16]local.ForwardRecord{}
	if d.serviceRecords != nil {
		for _, r := range d.serviceRecords(d.recordsDir(), ws) {
			if r.Service == service {
				out[r.Port] = r
			}
		}
	}
	return out
}

// recordsDir es la carpeta de los registros de reenvíos vivos.
func (d forwardDeps) recordsDir() string {
	return local.ForwardsDir(d.getenv("XDG_RUNTIME_DIR"))
}

func defaultForwardDeps() forwardDeps {
	d := forwardDeps{
		open:        defaultOpenDeps(),
		getenv:      os.Getenv,
		listen:      local.ListenLoopback,
		after:       time.After,
		tickTimeout: forwardTickTimeout,

		findKittySocket: local.FindKittySocket,
		listRecords:     local.ListForwardRecords,
		serviceRecords:  local.ListServiceForwards,
		stopForward:     local.StopForward,
		openURL:         desktop.Open,
		pid:             os.Getpid(),
	}
	d.newTransport = func(port targetPort, ports, locals []uint16, listeners []net.Listener) (forwardTransport, error) {
		return newForwardTransport(port, ports, locals, listeners, d.after)
	}
	return d
}

// Forward reenvía puertos del contenedor del workspace a 127.0.0.1 del host
// hasta que ctx se cancela (ADR-0030). onReady recibe la correspondencia
// cuando todo escucha; onEvent, cada aviso. Al cancelarse ctx, termina el
// reenvío, detiene los puentes y devuelve nil.
func Forward(ctx context.Context, opts ForwardOptions, onReady func(ForwardResult), onEvent func(ForwardEvent)) error {
	paths, err := config.DefaultPaths()
	if err != nil {
		return WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	// `forward --stop` manda SIGTERM: termina limpio, como con Ctrl+C.
	ctx, stop := terminateContext(ctx)
	defer stop()
	return forwardAt(ctx, paths.CatalogDir, paths.LocalFile, opts, defaultForwardDeps(), onReady, onEvent)
}

// ParseForwardPorts convierte los argumentos `[<servicio>:]<puerto>[:<local>]`;
// uno inválido es forward.invalid_port, de uso. Todos son del mismo servicio,
// o del workspace: una llamada tiene un solo destino.
func ParseForwardPorts(args []string) ([]interaction.PortSpec, error) {
	if len(args) == 0 {
		return nil, NewError(CategoryUsage, "forward.invalid_port", "indica al menos un puerto: yoby forward [<servicio>:]<puerto>[:<local>]…")
	}
	specs := make([]interaction.PortSpec, 0, len(args))
	for _, a := range args {
		s, err := interaction.ParsePortSpec(a)
		if err != nil {
			return nil, WrapError(CategoryUsage, "forward.invalid_port", err.Error(), err)
		}
		if len(specs) > 0 && specs[0].Service != s.Service {
			return nil, NewError(CategoryUsage, "cli.usage", "cada forward reenvía puertos de un solo servicio, o solo del workspace: usa uno por cada destino")
		}
		specs = append(specs, s)
	}
	return specs, nil
}

// applyConfiguredLocals pone en specs, a cada puerto sin un local en la
// línea de comandos, el configurado en el catálogo (ADR-0044). Los de un
// servicio no: esa configuración es de los puertos del workspace.
func applyConfiguredLocals(cat catalog.Catalog, wsID catalog.ID, specs []interaction.PortSpec) {
	ws, ok := cat.Workspaces()[wsID]
	if !ok {
		return
	}
	proj := cat.Projects()[ws.Project()]
	for i, s := range specs {
		if s.Service != "" {
			continue
		}
		if l := catalog.EffectivePortOf(proj, ws, s.Port).Local; !s.LocalGiven && l != 0 {
			specs[i].Local, specs[i].LocalGiven = l, true
		}
	}
}

// alreadyForwarded es el error de un puerto que ya se reenvía en local.
func alreadyForwarded(wsID catalog.ID, service string, port, local uint16) error {
	label := interaction.PortLabel(service, port)
	return NewError(CategoryGeneral, "forward.already_forwarded", fmt.Sprintf(
		"el %s de %s ya se reenvía en 127.0.0.1:%d: detenlo antes con `yoby forward --workspace %s --stop %s`",
		label, wsID, local, wsID, label))
}

func forwardAt(ctx context.Context, catalogDir, localFile string, opts ForwardOptions, deps forwardDeps,
	onReady func(ForwardResult), onEvent func(ForwardEvent)) error {
	specs, err := ParseForwardPorts(opts.Ports)
	if err != nil {
		return err
	}
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return err
	}
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return err
	}
	applyConfiguredLocals(cat, wsID, specs)
	// Un puerto que ya reenvía otro `forward` de este host no se reenvía
	// otra vez: pisaría su registro y lo dejaría sin control (ADR-0044).
	live := deps.liveForwards(wsID.String(), specs[0].Service)
	for _, s := range specs {
		if r, ok := live[s.Port]; ok && r.PID != deps.pid {
			return alreadyForwarded(wsID, s.Service, s.Port, r.Local)
		}
	}

	// Los puertos locales, antes de conectarse: un indicado y ocupado falla
	// sin tocar el target. Los listeners quedan tomados hasta el transporte.
	var listeners []net.Listener
	taken := map[uint16]net.Listener{}
	locals, err := interaction.ChooseLocalPorts(specs, func(p uint16) bool {
		ln, err := deps.listen(p)
		if err != nil {
			return false
		}
		taken[p] = ln
		return true
	})
	closeTaken := func() {
		for _, ln := range taken {
			_ = ln.Close()
		}
	}
	if err != nil {
		closeTaken()
		var busy *interaction.PortBusyError
		if errors.As(err, &busy) {
			return WrapError(CategoryGeneral, "forward.port_busy",
				fmt.Sprintf("el puerto %d de 127.0.0.1 está ocupado o no se puede usar; elige otro con <puerto>:<local>", busy.Local), err)
		}
		return WrapError(CategoryGeneral, "forward.no_free_port", err.Error(), err)
	}
	for _, l := range locals {
		listeners = append(listeners, taken[l])
	}

	// La conexión con el target y el transporte usan un contexto propio: la
	// señal (ctx) solo pide terminar, y la limpieza todavía necesita la
	// conexión.
	fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	f := &forwarder{
		deps: deps, cat: cat, wsID: wsID, resolved: resolved, specs: specs, service: specs[0].Service, locals: locals,
		onEvent: onEvent, own: map[uint16]interaction.Bridge{}, status: map[uint16]string{},
		fctx: fctx,
	}
	// El arranque sí se corta con la señal: con Docker sin contestar,
	// cerrar la pestaña no deja el proceso vivo. La conexión sigue con fctx
	// para limpiar.
	sctx, stopStart := context.WithCancel(fctx)
	unwatch := context.AfterFunc(ctx, stopStart)
	res, err := f.start(sctx, listeners)
	unwatch()
	stopStart()
	if err != nil {
		f.shutdown(fctx)
		closeTaken()
		if ctx.Err() != nil {
			// Ctrl+C antes de quedar listo (también si cortó la conexión):
			// termina sin anunciar listo y sin error.
			return nil
		}
		return preferTransport(err)
	}
	if ctx.Err() != nil {
		// Ctrl+C mientras arrancaba, aunque el arranque terminó bien: no se
		// anuncia listo.
		f.shutdown(fctx)
		return nil
	}
	// El registro de los reenvíos vivos, mientras dure (ADR-0044).
	dir := deps.recordsDir()
	warned := false
	f.markState = func(state string) {
		for _, p := range res.Ports {
			err := local.WriteForwardRecord(dir, wsID.String(), local.ForwardRecord{Service: p.Service, Port: p.Port, Local: p.Local, PID: deps.pid, State: state})
			if err != nil && !warned {
				warned = true
				f.event("forward.record_failed", p.Port, "no se pudo registrar el reenvío (%v): no aparecerá en --list ni en el manager, y --stop no lo detiene", err)
			}
		}
	}
	f.markState(local.ForwardReady)
	defer func() {
		for _, p := range res.Ports {
			local.RemoveForwardRecord(dir, wsID.String(), p.Service, p.Port, deps.pid)
		}
	}()
	if onReady != nil {
		onReady(res)
	}
	f.run(ctx, fctx)
	f.shutdown(fctx)
	return nil
}

// forwarder es el estado de un `forward` en curso.
type forwarder struct {
	// markState escribe el estado de los registros de los reenvíos vivos:
	// reintentando mientras reconecta, listo al volver (ADR-0044).
	markState func(state string)
	deps      forwardDeps
	cat       catalog.Catalog
	wsID      catalog.ID
	resolved  target.Resolved
	specs     []interaction.PortSpec
	// service es el servicio al que se reenvía; vacío, el contenedor del
	// workspace. Todos los specs son del mismo.
	service string
	locals  []uint16
	onEvent func(ForwardEvent)

	// sess es la conexión con el target, o nil después de un corte.
	sess      *transferSession
	project   string
	container string
	ip        netip.Addr
	transport forwardTransport
	// own es el puente que este forward arrancó, por puerto: desde que la
	// orden de arranque devuelve su PID, aunque todavía no esté confirmado,
	// para que la limpieza lo detenga si se corta antes.
	own map[uint16]interaction.Bridge
	// status es el último estado avisado de cada puerto, para no repetir.
	status map[uint16]string
	// leftover son puentes propios sin confirmar que no se pudieron detener:
	// se reintentan al terminar.
	leftover []interaction.Bridge
	// fctx es el contexto largo, con el que vive la conexión con el target
	// (su ssh es exec.CommandContext): un plazo por operación la mataría.
	fctx context.Context
	// live es la sesión abierta, para matarla desde la vigilancia de un plazo.
	live atomic.Pointer[transferSession]
}

func (f *forwarder) event(code string, port uint16, format string, args ...any) {
	if f.onEvent != nil {
		f.onEvent(ForwardEvent{Code: code, Port: port, Message: fmt.Sprintf(format, args...)})
	}
}

// start abre la sesión con la exclusión, arma los puentes, suelta la
// exclusión, arranca el transporte y devuelve la correspondencia.
func (f *forwarder) start(ctx context.Context, listeners []net.Listener) (ForwardResult, error) {
	if err := f.openSession(ctx); err != nil {
		return ForwardResult{}, err
	}
	// Un servicio no lleva puentes: su imagen es ajena, y escucha en su red.
	if f.service == "" {
		if err := f.armBridges(ctx, true); err != nil {
			return ForwardResult{}, err
		}
		f.sess.Release()
	}
	transport, err := f.deps.newTransport(f.sess.port, f.ports(), f.locals, listeners)
	if err != nil {
		return ForwardResult{}, err
	}
	f.transport = transport
	if err := transport.Start(ctx, f.ip); err != nil {
		return ForwardResult{}, err
	}
	res := ForwardResult{Workspace: f.wsID.String()}
	for i, s := range f.specs {
		// Cambiado: yoby eligió otro puerto local; uno indicado no cambió.
		_, bridged := f.own[s.Port]
		p := ForwardedPort{Service: s.Service, Port: s.Port, Local: f.locals[i], Changed: !s.LocalGiven && f.locals[i] != s.Port, Bridge: bridged}
		res.Ports = append(res.Ports, p)
		if p.Changed {
			f.event("forward.port_changed", s.Port,
				"el puerto %d quedó en 127.0.0.1:%d: un callback de OAuth atado al puerto %d puede fallar", s.Port, p.Local, s.Port)
		}
	}
	return res, nil
}

func (f *forwarder) ports() []uint16 {
	out := make([]uint16, len(f.specs))
	for i, s := range f.specs {
		out[i] = s.Port
	}
	return out
}

// openSession se conecta con el target, toma la exclusión y observa el
// contenedor listo y su IP. Un contenedor distinto del anterior descarta
// los puentes propios, que murieron con él, y el estado ya avisado de cada
// puerto, que se vuelve a avisar.
func (f *forwarder) openSession(ctx context.Context) error {
	// La conexión vive con fctx; lo demás, con el plazo de ctx. Queda en live
	// antes de preparar la sesión para que la vigilancia pueda matarla también
	// mientras Docker no contesta y la exclusión ya está tomada.
	s, err := connectTransferSession(f.fctx, f.deps.open, f.cat, f.wsID, f.resolved)
	if err != nil {
		return err
	}
	f.live.Store(s)
	if err := ctx.Err(); err != nil {
		// Venció mientras se conectaba: la vigilancia ya pasó.
		s.Discard()
		return err
	}
	project := workspace.ComposeProjectName(s.port.Info().UID, f.wsID)
	if f.service != "" {
		if err := s.port.DockerCheck(ctx); err != nil {
			s.Discard()
			return mapContainerLookupError(err)
		}
		info, ip, err := f.observeService(ctx, s, project)
		if err != nil {
			s.Discard()
			return err
		}
		s.container = info
		f.sess, f.project, f.container, f.ip = s, project, info.ID, ip
		return nil
	}
	if err := s.prepare(ctx, f.deps.open, false); err != nil {
		s.Discard()
		return err
	}
	ip, ok := containerIP(s.container, project)
	if !ok {
		s.Discard()
		return NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no tiene una IP en su red de Docker; ejecuta `yoby open %s` primero", f.wsID, f.wsID))
	}
	f.sess, f.project = s, project
	if s.container.ID != f.container {
		f.own, f.leftover = map[uint16]interaction.Bridge{}, nil
		f.status = map[uint16]string{}
	}
	f.container, f.ip = s.container.ID, ip
	return nil
}

// observeService busca el contenedor en marcha del servicio y su IP. No exige
// que esté sano: puede no tener healthcheck.
func (f *forwarder) observeService(ctx context.Context, s *transferSession, project string) (local.ContainerInfo, netip.Addr, error) {
	fail := func(err error) (local.ContainerInfo, netip.Addr, error) {
		return local.ContainerInfo{}, netip.Addr{}, err
	}
	obs, err := s.port.ObserveServices(ctx, s.rootDir, project)
	if err != nil {
		if t := findTransport(err); t != nil {
			return fail(t)
		}
		return fail(mapContainerLookupError(err))
	}
	for _, info := range obs.Containers {
		if info.Labels[workspace.LabelComposeService] != f.service {
			continue
		}
		if info.Labels[workspace.LabelServiceRoot] != obs.RootHash {
			return fail(NewError(CategoryGeneral, "workspace.foreign_container",
				fmt.Sprintf("el contenedor %s del servicio %s pertenece a otra raíz del workspace %s", shortID(info.ID), f.service, f.wsID)))
		}
		if ip, ok := containerIP(info, project); info.Running && ok {
			return info, ip, nil
		}
	}
	return fail(NewError(CategoryGeneral, "service.not_running", fmt.Sprintf(
		"el servicio %s de %s no está encendido; ejecuta `yoby service start %s %s` primero", f.service, f.wsID, f.wsID, f.service)))
}

// tickService es tick para un servicio: solo sigue a su contenedor. Uno
// apagado o recreándose es un corte, y se reintenta.
func (f *forwarder) tickService(ctx context.Context) error {
	info, ip, err := f.observeService(ctx, f.sess, f.project)
	if err != nil {
		return err
	}
	if info.ID == f.container && ip == f.ip {
		return nil
	}
	f.event("forward.container_changed", 0, "el servicio %s de %s cambió (%s); reenviando a %s", f.service, f.wsID, shortID(info.ID), ip)
	f.container, f.ip, f.sess.container = info.ID, ip, info
	return f.transport.Start(ctx, ip)
}

// containerIP es la IP del contenedor en la red del proyecto de compose o,
// si tiene una sola red, en esa.
func containerIP(c local.ContainerInfo, project string) (netip.Addr, bool) {
	raw, ok := c.Networks[project+"_default"]
	if !ok && len(c.Networks) == 1 {
		for _, v := range c.Networks {
			raw, ok = v, true
		}
	}
	if !ok {
		return netip.Addr{}, false
	}
	a, err := netip.ParseAddr(raw)
	if err != nil || !a.IsValid() || a.IsUnspecified() || a.IsLoopback() {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}

// observePorts lee las escuchas, los puentes y si hay `socat`, como el
// usuario del contenedor.
func (f *forwarder) observePorts(ctx context.Context) (interaction.PortObservation, error) {
	out, err := f.sess.port.DockerExec(ctx, f.container, workspace.ContainerRemoteUser, "", nil, interaction.ObserveArgs()...)
	if err != nil {
		if t := findTransport(err); t != nil {
			return interaction.PortObservation{}, t
		}
		return interaction.PortObservation{}, WrapError(CategoryGeneral, "forward.observe_failed",
			fmt.Sprintf("no se pudieron leer los puertos del contenedor %s: %v", f.container, err), err)
	}
	obs, err := interaction.ParsePortObservation(out)
	if err != nil {
		return obs, WrapError(CategoryGeneral, "forward.observe_failed", err.Error(), err)
	}
	return obs, nil
}

// upgradeHint es la sugerencia de actualizar la experiencia para tener
// `socat`, con el workspace y, en remoto, el target.
func (f *forwarder) upgradeHint() string {
	suffix := ""
	if f.resolved.Kind == target.KindRemote {
		suffix = targetFlagSuffix(f.resolved.Target.ID().String())
	}
	return fmt.Sprintf("la imagen de %s no trae socat; ejecuta `yoby experience upgrade %s%s` para revisarla", f.wsID, f.wsID, suffix)
}

// armBridges observa los puertos y arranca, cambia o quita los puentes, con
// la exclusión tomada por quien llama. Al empezar (initial), un puente que no
// se puede tender es un error; después, un aviso.
func (f *forwarder) armBridges(ctx context.Context, initial bool) error {
	obs, err := f.observePorts(ctx)
	if err != nil {
		return err
	}
	return f.applyBridges(ctx, obs, initial)
}

// bridgePlans decide los puentes de cada puerto reenviado.
func (f *forwarder) bridgePlans(obs interaction.PortObservation) ([]interaction.PortScope, []interaction.BridgePlan) {
	var scopes []interaction.PortScope
	var plans []interaction.BridgePlan
	seen := map[uint16]bool{}
	for _, s := range f.specs {
		if seen[s.Port] {
			continue
		}
		seen[s.Port] = true
		ps := interaction.ScopeOf(obs, f.ip, s.Port)
		scopes = append(scopes, ps)
		plans = append(plans, interaction.PlanBridge(ps, obs.Bridges, f.own[s.Port].PID, f.ip))
	}
	return scopes, plans
}

func (f *forwarder) applyBridges(ctx context.Context, obs interaction.PortObservation, initial bool) error {
	scopes, plans := f.bridgePlans(obs)
	for i, ps := range scopes {
		plan := plans[i]
		if len(plan.Stop) > 0 {
			if err := f.stopBridges(ctx, plan.Stop); err != nil {
				if t := findTransport(err); t != nil {
					return t
				}
				// Un puente que sigue vivo: no se arranca otro encima.
				msg := fmt.Sprintf("no se pudo detener el puente anterior del puerto %d: %v", ps.Port, err)
				if initial {
					return WrapError(CategoryGeneral, "forward.bridge_unavailable", msg, err)
				}
				f.setStatus(ps.Port, "stopfail", "forward.bridge_unavailable", "%s", msg)
				continue
			}
			if own, ok := f.own[ps.Port]; ok && slices.Contains(plan.Stop, own) {
				delete(f.own, ps.Port)
			}
		}
		switch {
		case plan.Start && !obs.Socat:
			delete(f.own, ps.Port)
			if initial {
				return NewError(CategoryGeneral, "forward.bridge_unavailable",
					fmt.Sprintf("el puerto %d escucha solo en localhost dentro del contenedor y hace falta un puente: %s", ps.Port, f.upgradeHint()))
			}
			f.setStatus(ps.Port, "nosocat", "forward.bridge_unavailable",
				"el puerto %d escucha solo en localhost y no se puede tender el puente: %s", ps.Port, f.upgradeHint())
		case plan.Start:
			if err := f.startBridge(ctx, ps); err != nil {
				if t := findTransport(err); t != nil {
					return t
				}
				if initial {
					return err
				}
				f.setStatus(ps.Port, "bridgefail", "forward.bridge_unavailable", "%s", err.Error())
				continue
			}
			f.setStatus(ps.Port, "bridge:"+ps.Target.String(), "forward.bridge",
				"el puerto %d escucha solo en %s dentro del contenedor: reenviado con un puente", ps.Port, ps.Target)
		default:
			f.reportScope(ps, plan)
		}
	}
	return nil
}

// reportScope avisa, una vez por cambio, de un puerto que no se alcanza.
func (f *forwarder) reportScope(ps interaction.PortScope, plan interaction.BridgePlan) {
	switch ps.Scope {
	case interaction.ScopeNone:
		f.setStatus(ps.Port, "none", "forward.not_listening",
			"nada escucha en el puerto %d del contenedor; se reenviará cuando escuche", ps.Port)
	case interaction.ScopeOther:
		f.setStatus(ps.Port, "other", "forward.unreachable_address",
			"el puerto %d escucha en otra dirección del contenedor, que forward no alcanza", ps.Port)
	case interaction.ScopeLocalhost:
		if plan.Keep != 0 {
			f.setStatus(ps.Port, "bridge:"+ps.Target.String(), "", "")
		}
	default:
		f.setStatus(ps.Port, "direct", "", "")
	}
}

// setStatus guarda el estado del puerto y avisa solo si cambió (un código
// vacío no avisa).
func (f *forwarder) setStatus(port uint16, status, code, format string, args ...any) {
	if f.status[port] == status {
		return
	}
	f.status[port] = status
	if code != "" {
		f.event(code, port, format, args...)
	}
}

// startBridge arranca el puente y espera a que ese mismo proceso (su PID)
// escuche en la IP del contenedor. Desde que se conoce el PID, el puente
// queda en own como pendiente: si la conexión se corta antes de confirmarlo,
// la limpieza lo detiene. Si no queda escuchando, se detiene y se olvida.
func (f *forwarder) startBridge(ctx context.Context, ps interaction.PortScope) error {
	out, err := f.sess.port.DockerExec(ctx, f.container, workspace.ContainerRemoteUser, "", nil,
		interaction.StartBridgeArgs(ps.Port, f.ip, ps.Target)...)
	if err != nil {
		if t := findTransport(err); t != nil {
			return t
		}
		var ce *local.CommandError
		if errors.As(err, &ce) && ce.ExitCode == interaction.ExitNoSocat {
			return NewError(CategoryGeneral, "forward.bridge_unavailable",
				fmt.Sprintf("el puerto %d necesita un puente: %s", ps.Port, f.upgradeHint()))
		}
		return WrapError(CategoryGeneral, "forward.bridge_unavailable",
			fmt.Sprintf("no se pudo arrancar el puente del puerto %d: %v", ps.Port, err), err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || pid <= 0 {
		return NewError(CategoryGeneral, "forward.bridge_unavailable",
			fmt.Sprintf("la orden de arranque del puente del puerto %d no devolvió un PID: %q", ps.Port, strings.TrimSpace(out)))
	}
	b := interaction.Bridge{PID: pid, Port: ps.Port, Bind: f.ip, Target: ps.Target}
	f.own[ps.Port] = b
	for i := 0; i < forwardBridgeTries; i++ {
		<-f.deps.after(forwardPoll)
		obs, err := f.observePorts(ctx)
		if err != nil {
			return err
		}
		if interaction.BridgeListening(obs, b) {
			return nil
		}
	}
	msg := fmt.Sprintf("el puente del puerto %d no quedó escuchando en %s (¿otro proceso ocupa esa dirección?)", ps.Port, f.ip)
	if err := f.stopBridges(ctx, []interaction.Bridge{b}); err != nil {
		if t := findTransport(err); t != nil {
			return t
		}
		msg += fmt.Sprintf("; tampoco se pudo detener: %v", err)
		f.leftover = append(f.leftover, b)
	}
	delete(f.own, ps.Port)
	return NewError(CategoryGeneral, "forward.bridge_unavailable", msg)
}

// stopBridges detiene los puentes por la conexión abierta. La orden vuelve a
// comprobar la línea de comandos de cada uno y falla si alguno sigue vivo.
func (f *forwarder) stopBridges(ctx context.Context, bridges []interaction.Bridge) error {
	_, err := f.sess.port.DockerExec(ctx, f.container, workspace.ContainerRemoteUser, "", nil, interaction.StopBridgesArgs(bridges)...)
	return err
}

// run observa cada pocos segundos hasta que ctx se cancela.
func (f *forwarder) run(ctx, fctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.transport.Done():
			f.event("forward.disconnected", 0, "se cortó el reenvío con el target; reconectando")
			if !f.reconnect(ctx, fctx) {
				return
			}
			continue
		case <-f.deps.after(forwardInterval):
		}
		if err := f.bounded(ctx, fctx, f.tick); err != nil {
			if ctx.Err() != nil {
				return
			}
			f.event("forward.disconnected", 0, "se cortó la conexión con el target (%v); reconectando", err)
			if !f.reconnect(ctx, fctx) {
				return
			}
		}
	}
}

// bounded corre op con el plazo de una vuelta, y la corta si llega la señal
// (ctx). Al cortarse, mata el proceso de la conexión abierta: así vuelven
// también las llamadas que no reciben contexto (la exclusión y su
// liberación). La conexión, entonces, ya no sirve y op devuelve un corte. La
// conexión se abre siempre con fctx, que este plazo no acorta.
func (f *forwarder) bounded(ctx, fctx context.Context, op func(context.Context) error) error {
	octx, cancel := context.WithTimeout(fctx, f.deps.tickTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	finished := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-finished:
		case <-octx.Done():
			if s := f.live.Load(); s != nil {
				s.kill()
			}
		}
	}()
	err := op(octx)
	close(finished)
	<-watched
	if err == nil && octx.Err() != nil {
		err = octx.Err()
	}
	return err
}

// tick observa el contenedor y sus puertos, sin la exclusión. Un cambio de
// contenedor o de IP mueve el transporte enseguida; los puentes se cambian
// con la exclusión, y si otro comando la tiene, en la siguiente vuelta. Un
// error es un corte o un contenedor que ya no está listo.
func (f *forwarder) tick(ctx context.Context) error {
	if f.service != "" {
		return f.tickService(ctx)
	}
	f.deps.open.target = f.sess.port
	containers, err := observeWorkspaceContainers(ctx, f.deps.open, f.project, f.sess.wsDir, f.wsID)
	if err != nil {
		return err
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), f.project)
	if !ok {
		return NewError(CategoryGeneral, "workspace.not_running", fmt.Sprintf("el contenedor de %s ya no está en marcha y listo", f.wsID))
	}
	var info local.ContainerInfo
	for _, c := range containers {
		if c.ID == ready.ID {
			info = c
		}
	}
	ip, ok := containerIP(info, f.project)
	if !ok {
		return NewError(CategoryGeneral, "workspace.not_running", fmt.Sprintf("el contenedor de %s no tiene una IP en su red de Docker", f.wsID))
	}
	if info.ID != f.container || ip != f.ip {
		f.event("forward.container_changed", 0, "el contenedor de %s cambió (%s); reenviando a %s", f.wsID, shortID(info.ID), ip)
		if info.ID != f.container {
			f.own, f.leftover = map[uint16]interaction.Bridge{}, nil
			f.status = map[uint16]string{}
		}
		f.container, f.ip = info.ID, ip
		f.sess.container = info
		if err := f.transport.Start(ctx, ip); err != nil {
			return err
		}
	}

	obs, err := f.observePorts(ctx)
	if err != nil {
		return err
	}
	_, plans := f.bridgePlans(obs)
	changes := slices.ContainsFunc(plans, func(p interaction.BridgePlan) bool {
		return len(p.Stop) > 0 || (p.Start && obs.Socat)
	})
	if !changes {
		return f.applyBridges(ctx, obs, false)
	}
	release, err := f.sess.port.LockWorkspace(f.project)
	if err != nil {
		if t := findTransport(err); t != nil {
			return t
		}
		// Otro comando tiene la exclusión: se reintenta en la siguiente vuelta.
		return nil
	}
	defer release()
	return f.armBridges(ctx, false)
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// reconnect cierra la sesión y reintenta, con espera creciente y hasta que
// ctx se cancela: abrir la sesión con la exclusión, observar, rearmar los
// puentes, soltar la exclusión y arrancar el transporte con los mismos
// puertos locales. Devuelve false si ctx se canceló.
func (f *forwarder) reconnect(ctx, fctx context.Context) bool {
	f.transport.Pause()
	if f.markState != nil {
		f.markState(local.ForwardRetrying)
	}
	if f.sess != nil {
		// Se descarta sin esperar: una conexión que no contesta no termina de
		// drenarse.
		f.sess.Discard()
		f.sess = nil
	}
	wait := forwardBackoffMin
	for {
		select {
		case <-ctx.Done():
			return false
		case <-f.deps.after(wait):
		}
		wait = min(wait*2, forwardBackoffMax)
		err := f.bounded(ctx, fctx, f.resume)
		if err == nil {
			if ctx.Err() != nil {
				return false
			}
			f.event("forward.reconnected", 0, "reconectado con %s", f.wsID)
			if f.markState != nil {
				f.markState(local.ForwardReady)
			}
			return true
		}
		if f.sess != nil {
			f.sess.Discard()
			f.sess = nil
		}
		if ctx.Err() != nil {
			return false
		}
		f.event("forward.retry_failed", 0, "no se pudo reconectar (%v); se reintenta en %s", err, wait)
	}
}

func (f *forwarder) resume(ctx context.Context) error {
	if err := f.openSession(ctx); err != nil {
		return err
	}
	if f.service == "" {
		if err := f.armBridges(ctx, false); err != nil {
			return err
		}
		f.sess.Release()
	}
	return f.transport.Start(ctx, f.ip)
}

// shutdown termina el transporte y detiene los puentes propios por la
// conexión abierta, con plazo. Si esa orden falla (Ctrl+C también puede
// terminar el ssh de la conexión), abre una conexión nueva, comprueba que el
// contenedor sea el mismo y los detiene; si tampoco puede, avisa.
func (f *forwarder) shutdown(fctx context.Context) {
	if f.transport != nil {
		f.transport.Stop()
	}
	own := slices.Clone(f.leftover)
	for _, b := range f.own {
		own = append(own, b)
	}
	slices.SortFunc(own, func(a, b interaction.Bridge) int { return a.PID - b.PID })
	if len(own) > 0 {
		f.cleanBridges(fctx, own)
	}
	if f.sess != nil {
		// Al terminar no queda nada pendiente en el servidor: se mata la
		// conexión sin esperar el drenaje de una que quizá no contesta.
		f.sess.Discard()
		f.sess = nil
	}
}

func (f *forwarder) cleanBridges(fctx context.Context, own []interaction.Bridge) {
	if f.sess != nil {
		ctx, cancel := context.WithTimeout(fctx, forwardCleanupTimeout)
		err := f.stopBridges(ctx, own)
		cancel()
		if err == nil {
			return
		}
		f.sess.Discard()
		f.sess = nil
	}
	ctx, cancel := context.WithTimeout(fctx, forwardCleanupTimeout)
	defer cancel()
	port, _, err := connectAnyTarget(ctx, f.resolved, f.deps.open.localTarget())
	if err == nil {
		defer func() {
			// Sin esperar el drenaje: la sesión de respaldo ya terminó su orden
			// o venció su plazo.
			killPort(port)
			_ = port.Close()
		}()
		var infos []local.ContainerInfo
		infos, err = port.DockerFindContainers(ctx, map[string]string{
			workspace.LabelComposeProject: f.project,
			workspace.LabelComposeService: workspace.ComposeService,
		})
		if err == nil {
			if !slices.ContainsFunc(infos, func(c local.ContainerInfo) bool { return c.ID == f.container }) {
				// El contenedor ya no está: sus puentes murieron con él.
				return
			}
			_, err = port.DockerExec(ctx, f.container, workspace.ContainerRemoteUser, "", nil, interaction.StopBridgesArgs(own)...)
		}
	}
	if err != nil {
		f.event("forward.cleanup_failed", 0,
			"no se pudieron detener los puentes en el contenedor (%v): quedan hasta el próximo forward de esos puertos o hasta recrear el contenedor", err)
	}
}

// ForwardList muestra los puertos que escuchan en el contenedor del
// workspace y su alcance, sin tomar la exclusión ni arrancar nada.
func ForwardList(ctx context.Context, workspaceName string) (ForwardListResult, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ForwardListResult{}, WrapError(CategoryGeneral, "config.paths_error", err.Error(), err)
	}
	return forwardListAt(ctx, paths.CatalogDir, paths.LocalFile, workspaceName, defaultForwardDeps())
}

func forwardListAt(ctx context.Context, catalogDir, localFile, workspaceName string, deps forwardDeps) (ForwardListResult, error) {
	name, err := workspaceFromEnv(workspaceName, deps.getenv)
	if err != nil {
		return ForwardListResult{}, err
	}
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, name)
	if err != nil {
		return ForwardListResult{}, err
	}
	port, resolved, err := connectAnyTarget(ctx, resolved, deps.open.localTarget())
	if err != nil {
		return ForwardListResult{}, err
	}
	defer func() { _ = port.Close() }()
	deps.open.target = port
	if err := port.DockerCheck(ctx); err != nil {
		return ForwardListResult{}, mapContainerLookupError(err)
	}
	project := workspace.ComposeProjectName(port.Info().UID, wsID)
	containers, err := observeWorkspaceContainers(ctx, deps.open, project, resolved.WorkspaceDir(wsID), wsID)
	if err != nil {
		return ForwardListResult{}, preferTransport(err)
	}
	ready, ok := workspace.ReadyContainer(toWorkspaceContainers(containers), project)
	if !ok {
		return ForwardListResult{}, NewError(CategoryGeneral, "workspace.not_running",
			fmt.Sprintf("el contenedor de %s no está en marcha y listo; ejecuta `yoby open %s` primero", wsID, wsID))
	}
	var info local.ContainerInfo
	for _, c := range containers {
		if c.ID == ready.ID {
			info = c
		}
	}
	ip, _ := containerIP(info, project)
	f := &forwarder{sess: &transferSession{port: port}, container: info.ID}
	obs, err := f.observePorts(ctx)
	if err != nil {
		return ForwardListResult{}, preferTransport(err)
	}
	// La unión de lo que escucha, lo reenviado y lo configurado.
	byPort := map[uint16]*ListenedPort{}
	get := func(p uint16) *ListenedPort {
		if byPort[p] == nil {
			byPort[p] = &ListenedPort{Port: p, Scope: "none"}
		}
		return byPort[p]
	}
	for _, ps := range interaction.Scopes(obs, ip) {
		lp := get(ps.Port)
		lp.Scope, lp.Listening, lp.Reachable = ps.Scope.String(), true, ps.Scope.Reachable()
	}
	ws := cat.Workspaces()[wsID]
	proj := cat.Projects()[ws.Project()]
	for _, e := range catalog.EffectivePorts(proj, ws) {
		get(e.Port)
	}
	for p, r := range deps.listRecords(deps.recordsDir(), wsID.String()) {
		get(p).Forward = &LiveForward{Port: r.Port, Local: r.Local, PID: r.PID, State: r.State}
	}
	res := ForwardListResult{Workspace: wsID.String(), Ports: []ListenedPort{}}
	for _, p := range slices.Sorted(maps.Keys(byPort)) {
		lp := byPort[p]
		lp.Config = portConfigOf(catalog.EffectivePortOf(proj, ws, p))
		res.Ports = append(res.Ports, *lp)
	}
	return res, nil
}

// ForwardTargetOptions son los parámetros de `forward --stop` y `--open`.
type ForwardTargetOptions struct {
	Workspace string
	Port      string
}

// ForwardStopResult es el resultado de `forward --stop`.
type ForwardStopResult struct {
	Workspace string `json:"workspace"`
	Service   string `json:"service,omitempty"`
	Port      uint16 `json:"port"`
	Local     uint16 `json:"local"`
}

func (r ForwardStopResult) Text() string {
	return fmt.Sprintf("Reenvío del %s de %s (127.0.0.1:%d) terminado.", interaction.PortLabel(r.Service, r.Port), r.Workspace, r.Local)
}

// ForwardOpenResult es el resultado de `forward --open`.
type ForwardOpenResult struct {
	Workspace string `json:"workspace"`
	Service   string `json:"service,omitempty"`
	Port      uint16 `json:"port"`
	URL       string `json:"url"`
}

func (r ForwardOpenResult) Text() string {
	return fmt.Sprintf("Abierto %s en el navegador (el %s de %s).", r.URL, interaction.PortLabel(r.Service, r.Port), r.Workspace)
}

// ForwardStop termina el reenvío vivo de un puerto, sin conectarse
// (ADR-0044).
func ForwardStop(ctx context.Context, opts ForwardTargetOptions) (ForwardStopResult, error) {
	return forwardStopAt(defaultForwardDeps(), opts)
}

// ForwardOpen abre en el navegador el reenvío vivo de un puerto.
func ForwardOpen(ctx context.Context, opts ForwardTargetOptions) (ForwardOpenResult, error) {
	return forwardOpenAt(ctx, defaultForwardDeps(), opts)
}

// liveRecord busca el reenvío vivo de opts.Port en el workspace.
func liveRecord(deps forwardDeps, opts ForwardTargetOptions) (string, local.ForwardRecord, error) {
	service, number := "", opts.Port
	if s, err := interaction.ParsePortSpec(opts.Port); err == nil && s.Service != "" && !s.LocalGiven {
		service, number = s.Service, strconv.Itoa(int(s.Port))
	}
	port, err := catalog.ParsePortNumber(number)
	if err != nil {
		return "", local.ForwardRecord{}, WrapError(CategoryUsage, "forward.invalid_port", err.Error(), err)
	}
	name, err := workspaceFromEnv(opts.Workspace, deps.getenv)
	if err != nil {
		return "", local.ForwardRecord{}, err
	}
	id, err := catalog.ParseID(name)
	if err != nil {
		return "", local.ForwardRecord{}, WrapError(CategoryUsage, "cli.usage", fmt.Sprintf("workspace %q inválido: %v", name, err), err)
	}
	ws := id.String()
	r, ok := deps.liveForwards(ws, service)[port]
	if !ok {
		return "", local.ForwardRecord{}, NewError(CategoryGeneral, "forward.not_forwarded",
			fmt.Sprintf("el %s de %s no se está reenviando en este host", interaction.PortLabel(service, port), ws))
	}
	return ws, r, nil
}

func forwardStopAt(deps forwardDeps, opts ForwardTargetOptions) (ForwardStopResult, error) {
	ws, r, err := liveRecord(deps, opts)
	if err != nil {
		return ForwardStopResult{}, err
	}
	if err := deps.stopForward(r); err != nil {
		if errors.Is(err, local.ErrNotForwarding) {
			return ForwardStopResult{}, NewError(CategoryGeneral, "forward.not_forwarded",
				fmt.Sprintf("el %s de %s ya no se está reenviando", interaction.PortLabel(r.Service, r.Port), ws))
		}
		return ForwardStopResult{}, WrapError(CategoryGeneral, "forward.stop_failed", err.Error(), err)
	}
	return ForwardStopResult{Workspace: ws, Service: r.Service, Port: r.Port, Local: r.Local}, nil
}

func forwardOpenAt(ctx context.Context, deps forwardDeps, opts ForwardTargetOptions) (ForwardOpenResult, error) {
	ws, r, err := liveRecord(deps, opts)
	if err != nil {
		return ForwardOpenResult{}, err
	}
	url := LocalURL(r.Local)
	if err := deps.openURL(ctx, url); err != nil {
		return ForwardOpenResult{}, WrapError(CategoryGeneral, "forward.open_failed", fmt.Sprintf("no se pudo abrir %s: %v", url, err), err)
	}
	return ForwardOpenResult{Workspace: ws, Service: r.Service, Port: r.Port, URL: url}, nil
}

// newForwardTransport elige el transporte según el puerto: `ssh -L` en una
// conexión propia para un target remoto, el proxy local si no.
func newForwardTransport(port targetPort, ports, locals []uint16, listeners []net.Listener, after func(time.Duration) <-chan time.Time) (forwardTransport, error) {
	if rt, ok := port.(*remoteTarget); ok {
		return &sshTransport{runner: rt.runner, alias: rt.alias, ports: ports, locals: locals, listeners: listeners, after: after}, nil
	}
	return &proxyTransport{ports: ports, listeners: listeners}, nil
}

// proxyTransport es el proxy TCP del target local: los listeners elegidos
// quedan abiertos todo el tiempo y solo cambia el destino.
type proxyTransport struct {
	ports     []uint16
	listeners []net.Listener
	proxies   []*local.PortProxy
}

func (t *proxyTransport) Start(_ context.Context, ip netip.Addr) error {
	if t.proxies == nil {
		for i, ln := range t.listeners {
			p := local.NewPortProxy(ln, netip.AddrPortFrom(ip, t.ports[i]), 5*time.Second)
			go p.Serve()
			t.proxies = append(t.proxies, p)
		}
		return nil
	}
	for i, p := range t.proxies {
		p.SetTarget(netip.AddrPortFrom(ip, t.ports[i]))
	}
	return nil
}

// Pause apunta los proxies a un destino inválido: cada conexión nueva se
// cierra enseguida, sin soltar los puertos locales.
func (t *proxyTransport) Pause() {
	for _, p := range t.proxies {
		p.SetTarget(netip.AddrPort{})
	}
}

func (t *proxyTransport) Done() <-chan struct{} { return nil }

func (t *proxyTransport) Stop() {
	if t.proxies == nil {
		for _, ln := range t.listeners {
			_ = ln.Close()
		}
	}
	for _, p := range t.proxies {
		_ = p.Close()
	}
}

// sshTransport es el `ssh -L` de un target remoto. Los listeners de la
// prueba de puertos se sueltan justo antes del primer `ssh`, que toma esos
// mismos puertos; cada Start relanza `ssh` hacia la IP indicada.
type sshTransport struct {
	runner    remote.Runner
	alias     string
	ports     []uint16
	locals    []uint16
	listeners []net.Listener
	after     func(time.Duration) <-chan time.Time
	fwd       *remote.Forward
}

func (t *sshTransport) Start(ctx context.Context, ip netip.Addr) error {
	for _, ln := range t.listeners {
		_ = ln.Close()
	}
	t.listeners = nil
	if t.fwd != nil {
		t.fwd.Close()
		t.fwd = nil
	}
	// Los puertos locales tienen que estar libres para este ssh: si otro
	// proceso tomó uno (por ejemplo, durante una pausa), confirmar con la
	// prueba de conexión daría por bueno a ese proceso.
	for _, l := range t.locals {
		ln, err := local.ListenLoopback(l)
		if err != nil {
			return WrapError(CategoryGeneral, "forward.port_busy",
				fmt.Sprintf("el puerto %d de 127.0.0.1 lo tomó otro proceso; termina ese proceso o vuelve a lanzar forward con otro puerto local", l), err)
		}
		_ = ln.Close()
	}
	forwards := make([]remote.PortForward, len(t.ports))
	for i := range t.ports {
		forwards[i] = remote.PortForward{Local: t.locals[i], Host: ip, Port: t.ports[i]}
	}
	fwd, err := remote.StartPortForward(t.runner, t.alias, forwards)
	if err != nil {
		return WrapError(CategoryGeneral, "target.ssh_failed", err.Error(), err)
	}
	t.fwd = fwd
	// Un Start que no confirma termina su ssh: no queda un reenvío hacia una
	// IP que se dejará de observar.
	fail := func(err error) error {
		fwd.Close()
		t.fwd = nil
		return err
	}
	pending := slices.Clone(t.locals)
	deadline := t.after(forwardReadyTimeout)
	for len(pending) > 0 {
		pending = slices.DeleteFunc(pending, func(l uint16) bool { return local.ProbeLoopback(ctx, l, forwardPoll) })
		if len(pending) == 0 {
			break
		}
		select {
		case <-fwd.Done():
			return fail(t.failure(fwd))
		case <-ctx.Done():
			return fail(ctx.Err())
		case <-deadline:
			return fail(NewError(CategoryGeneral, "target.ssh_failed",
				fmt.Sprintf("el reenvío con %s no quedó escuchando en 127.0.0.1:%d", t.alias, pending[0])))
		case <-t.after(forwardPoll):
		}
	}
	select {
	case <-fwd.Done():
		return fail(t.failure(fwd))
	default:
	}
	return nil
}

// failure es el error de un `ssh` que terminó antes de confirmar: si algún
// puerto local quedó ocupado por otro proceso, forward.port_busy.
func (t *sshTransport) failure(fwd *remote.Forward) error {
	for _, l := range t.locals {
		ln, err := local.ListenLoopback(l)
		if err != nil {
			return WrapError(CategoryGeneral, "forward.port_busy",
				fmt.Sprintf("el puerto %d de 127.0.0.1 se ocupó antes de que ssh lo tomara; vuelve a intentarlo", l), fwd.Failure())
		}
		_ = ln.Close()
	}
	err := fwd.Failure()
	msg := fmt.Sprintf("falló el reenvío de puertos con el target %s", t.alias)
	var re *remote.Error
	if errors.As(err, &re) {
		msg = fmt.Sprintf("falló el reenvío de puertos con el target %s: %s", t.alias, re.Message)
		if d := strings.TrimSpace(re.Diagnostic); d != "" {
			msg += "\n" + d
		}
	}
	return WrapError(CategoryGeneral, "target.ssh_failed", msg, err)
}

// Pause termina el `ssh` mientras no hay un destino observado, para no mandar
// conexiones a una IP que Docker puede haber reasignado: los puertos locales
// quedan libres hasta el siguiente Start, que los vuelve a tomar con los
// mismos números.
func (t *sshTransport) Pause() {
	if t.fwd != nil {
		t.fwd.Close()
		t.fwd = nil
	}
}

func (t *sshTransport) Done() <-chan struct{} {
	if t.fwd == nil {
		return nil
	}
	return t.fwd.Done()
}

func (t *sshTransport) Stop() {
	for _, ln := range t.listeners {
		_ = ln.Close()
	}
	t.listeners = nil
	if t.fwd != nil {
		t.fwd.Close()
		t.fwd = nil
	}
}
