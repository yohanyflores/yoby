package interaction

// Núcleo de `yoby forward` (ADR-0030): el análisis de `<puerto>[:<local>]`,
// la elección de los puertos locales, la lectura de /proc/net/tcp*, el alcance
// de cada puerto, la decisión del puente y los argumentos de `socat` y de los
// `sh -c` fijos que lo arrancan, lo observan y lo detienen. No lee el disco ni
// ejecuta nada.

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Rango de la búsqueda de un puerto local libre: desde el primero no
// privilegiado hasta el final del rango de usuario.
const (
	MinAutoPort = 1024
	MaxAutoPort = 49151
)

// ErrInvalidPort indica un argumento de `forward` que no es
// `<puerto>[:<local>]` con números entre 1 y 65535.
var ErrInvalidPort = errors.New("puerto inválido: se espera [<servicio>:]<puerto>[:<local>], con números entre 1 y 65535")

// PortSpec es un puerto a reenviar: el del contenedor del workspace, o el de
// uno de sus servicios (ADR-0049), y, si el usuario lo indicó, el local.
type PortSpec struct {
	Service    string
	Port       uint16
	Local      uint16
	LocalGiven bool
}

// forwardService reconoce el nombre de un servicio: empieza con una letra, así
// que no se confunde con un puerto.
var forwardService = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// PortLabel nombra un puerto del workspace (`5173`) o de un servicio
// (`postgres:5432`), como lo recibe `forward`.
func PortLabel(service string, port uint16) string {
	if service == "" {
		return strconv.Itoa(int(port))
	}
	return service + ":" + strconv.Itoa(int(port))
}

// ParsePortSpec lee `<puerto>` o `<puerto>:<local>`, con el servicio y `:`
// antes si el puerto es de uno.
func ParsePortSpec(s string) (PortSpec, error) {
	rest, service := s, ""
	if name, after, ok := strings.Cut(s, ":"); ok && forwardService.MatchString(name) {
		rest, service = after, name
	}
	portText, localText, hasLocal := strings.Cut(rest, ":")
	port, ok := parsePortNumber(portText)
	if !ok {
		return PortSpec{}, fmt.Errorf("%w: %q", ErrInvalidPort, s)
	}
	spec := PortSpec{Service: service, Port: port}
	if hasLocal {
		local, ok := parsePortNumber(localText)
		if !ok {
			return PortSpec{}, fmt.Errorf("%w: %q", ErrInvalidPort, s)
		}
		spec.Local, spec.LocalGiven = local, true
	}
	return spec, nil
}

// parsePortNumber lee un número de puerto en decimal, sin signo ni espacios.
func parsePortNumber(s string) (uint16, bool) {
	if s == "" || len(s) > 5 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, false
	}
	return uint16(n), true
}

// PortBusyError indica un puerto local indicado por el usuario que está
// ocupado.
type PortBusyError struct{ Local uint16 }

func (e *PortBusyError) Error() string {
	return fmt.Sprintf("el puerto %d de 127.0.0.1 está ocupado", e.Local)
}

// NoFreePortError indica que no hay un puerto local libre para Port.
type NoFreePortError struct{ Port uint16 }

func (e *NoFreePortError) Error() string {
	return fmt.Sprintf("no hay un puerto libre en 127.0.0.1 para el %d (se buscó hasta el %d)", e.Port, MaxAutoPort)
}

// ChooseLocalPorts elige el puerto local de cada spec, en el mismo orden.
// Primero los indicados: uno ocupado da *PortBusyError. Después los
// automáticos, en el orden de los argumentos: el mismo puerto si es 1024 o
// mayor y está libre; si no, el primero libre desde max(puerto+1, 1024) hasta
// MaxAutoPort, saltando los ya elegidos; sin ninguno, *NoFreePortError.
//
// try prueba un puerto y dice si quedó tomado para este comando: quien llama
// conserva lo que tomó hasta usarlo o soltarlo, así que try no vuelve a dar
// libre un puerto ya elegido.
func ChooseLocalPorts(specs []PortSpec, try func(port uint16) bool) ([]uint16, error) {
	out := make([]uint16, len(specs))
	taken := map[uint16]bool{}
	for i, s := range specs {
		if !s.LocalGiven {
			continue
		}
		if taken[s.Local] || !try(s.Local) {
			return nil, &PortBusyError{Local: s.Local}
		}
		taken[s.Local] = true
		out[i] = s.Local
	}
	for i, s := range specs {
		if s.LocalGiven {
			continue
		}
		if s.Port >= MinAutoPort && !taken[s.Port] && try(s.Port) {
			taken[s.Port] = true
			out[i] = s.Port
			continue
		}
		found := false
		for p := max(int(s.Port)+1, MinAutoPort); p <= MaxAutoPort; p++ {
			if taken[uint16(p)] || !try(uint16(p)) {
				continue
			}
			taken[uint16(p)] = true
			out[i] = uint16(p)
			found = true
			break
		}
		if !found {
			return nil, &NoFreePortError{Port: s.Port}
		}
	}
	return out, nil
}

// Listener es una escucha TCP del contenedor.
type Listener struct {
	Addr netip.Addr
	Port uint16
}

// tcpListen es el estado LISTEN en /proc/net/tcp*.
const tcpListen = "0A"

// ParseProcNetTCP lee el contenido de /proc/net/tcp o /proc/net/tcp6 y
// devuelve solo las escuchas (estado LISTEN). Las direcciones vienen en
// hexadecimal con el orden de bytes del kernel (cada palabra de 32 bits en el
// orden de la máquina, little-endian en amd64 y arm64). Una dirección IPv4 en
// IPv6 (`::ffff:127.0.0.1`) se devuelve como IPv4.
func ParseProcNetTCP(data string) ([]Listener, error) {
	var out []Listener
	for i, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || (i == 0 && f[0] == "sl") {
			continue
		}
		if f[3] != tcpListen {
			continue
		}
		l, err := parseProcAddr(f[1])
		if err != nil {
			return nil, fmt.Errorf("/proc/net/tcp, línea %d: %w", i+1, err)
		}
		out = append(out, l)
	}
	return out, nil
}

// parseProcAddr lee `<dirección hex>:<puerto hex>`.
func parseProcAddr(s string) (Listener, error) {
	addrHex, portHex, ok := strings.Cut(s, ":")
	if !ok || len(portHex) != 4 {
		return Listener{}, fmt.Errorf("dirección ilegible %q", s)
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return Listener{}, fmt.Errorf("puerto ilegible %q", s)
	}
	var raw []byte
	switch len(addrHex) {
	case 8, 32:
		for w := 0; w < len(addrHex); w += 8 {
			v, err := strconv.ParseUint(addrHex[w:w+8], 16, 32)
			if err != nil {
				return Listener{}, fmt.Errorf("dirección ilegible %q", s)
			}
			// Cada palabra está en little-endian.
			raw = append(raw, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
		}
	default:
		return Listener{}, fmt.Errorf("dirección ilegible %q", s)
	}
	addr, _ := netip.AddrFromSlice(raw)
	return Listener{Addr: addr.Unmap(), Port: uint16(port)}, nil
}

// dockerDNS es la dirección del DNS embebido de Docker, que escucha dentro de
// cada contenedor de una red propia en un puerto aleatorio: no es una
// aplicación del usuario.
var dockerDNS = netip.AddrFrom4([4]byte{127, 0, 0, 11})

// Bridge es un puente de yoby que corre en el contenedor: un `socat` líder de
// su grupo de procesos, con la línea de comandos exacta de SocatArgs, que
// escucha en Bind:Port (no loopback) y reenvía a Target:Port (loopback).
type Bridge struct {
	PID    int
	Port   uint16
	Bind   netip.Addr
	Target netip.Addr
}

// Args son los argumentos del puente, como los genera SocatArgs.
func (b Bridge) Args() []string { return SocatArgs(b.Port, b.Bind, b.Target) }

// SocatArgs son los argumentos del puente que escucha en bind:port y reenvía
// a target:port, como lista.
func SocatArgs(port uint16, bind, target netip.Addr) []string {
	p := strconv.Itoa(int(port))
	listen := "TCP-LISTEN:" + p + ",bind=" + bind.String() + ",fork,reuseaddr"
	if bind.Is6() {
		listen = "TCP6-LISTEN:" + p + ",bind=[" + bind.String() + "],fork,reuseaddr"
	}
	connect := "TCP:" + target.String() + ":" + p
	if target.Is6() {
		connect = "TCP6:[" + target.String() + "]:" + p
	}
	return []string{"socat", listen, connect}
}

// parseBridge reconoce la línea de comandos de un puente (sus argumentos
// separados por espacios): solo la firma exacta que genera SocatArgs, con el
// bind fuera de loopback y el destino en loopback y en el mismo puerto. Un
// `socat` del usuario con otras opciones u otro destino no es un puente.
func parseBridge(pid int, args []string) (Bridge, bool) {
	if len(args) != 3 || args[0] != "socat" {
		return Bridge{}, false
	}
	var rest string
	switch {
	case strings.HasPrefix(args[1], "TCP-LISTEN:"):
		rest = strings.TrimPrefix(args[1], "TCP-LISTEN:")
	case strings.HasPrefix(args[1], "TCP6-LISTEN:"):
		rest = strings.TrimPrefix(args[1], "TCP6-LISTEN:")
	default:
		return Bridge{}, false
	}
	portText, opts, _ := strings.Cut(rest, ",")
	port, ok := parsePortNumber(portText)
	if !ok {
		return Bridge{}, false
	}
	b := Bridge{PID: pid, Port: port}
	for _, o := range strings.Split(opts, ",") {
		if v, ok := strings.CutPrefix(o, "bind="); ok {
			v = strings.TrimSuffix(strings.TrimPrefix(v, "["), "]")
			if a, err := netip.ParseAddr(v); err == nil {
				b.Bind = a.Unmap()
			}
		}
	}
	if !b.Bind.IsValid() || b.Bind.IsLoopback() || b.Bind.IsUnspecified() {
		return Bridge{}, false
	}
	b.Target = parseBridgeTarget(args[2], port)
	if b.Target != loopback4 && b.Target != loopback6 {
		return Bridge{}, false
	}
	if !slices.Equal(args, b.Args()) {
		return Bridge{}, false
	}
	return b, true
}

// parseBridgeTarget lee `TCP:<ip>:<puerto>` o `TCP6:[<ip>]:<puerto>`; si no
// es eso, o el puerto no coincide, una dirección inválida.
func parseBridgeTarget(s string, port uint16) netip.Addr {
	var rest string
	switch {
	case strings.HasPrefix(s, "TCP:"):
		rest = strings.TrimPrefix(s, "TCP:")
	case strings.HasPrefix(s, "TCP6:"):
		rest = strings.TrimPrefix(s, "TCP6:")
	default:
		return netip.Addr{}
	}
	ap, err := netip.ParseAddrPort(rest)
	if err != nil || ap.Port() != port {
		return netip.Addr{}
	}
	return ap.Addr().Unmap()
}

// Marcas de la salida de la observación.
const (
	markTCP     = "@@yoby tcp"
	markTCP6    = "@@yoby tcp6"
	markBridges = "@@yoby bridges"
	markSocat   = "@@yoby socat "
)

// observeScript lee las escuchas, los puentes (los `socat` cuya línea de
// comandos empieza como la de un puente, con su PID y su grupo) y si hay
// `socat`. Corre como el usuario del contenedor, con el `sh` de la imagen
// (`dash`).
const observeScript = `echo '` + markTCP + `'; cat /proc/net/tcp 2>/dev/null
echo '` + markTCP6 + `'; cat /proc/net/tcp6 2>/dev/null
echo '` + markBridges + `'
for f in /proc/[0-9]*/cmdline; do
  c=$(tr '\000' ' ' 2>/dev/null <"$f") || continue
  case $c in
    'socat TCP-LISTEN:'*|'socat TCP6-LISTEN:'*)
      d=${f%/cmdline}
      read -r p _ _ _ g _ 2>/dev/null <"$d/stat" || continue
      echo "$p $g $c";;
  esac
done
if command -v socat >/dev/null 2>&1; then echo '` + markSocat + `yes'; else echo '` + markSocat + `no'; fi
`

// ObserveArgs es la orden que observa los puertos del contenedor.
func ObserveArgs() []string { return []string{"sh", "-c", observeScript} }

// PortObservation es lo observado en el contenedor: las escuchas, los puentes
// y si hay `socat`.
type PortObservation struct {
	Listeners []Listener
	Bridges   []Bridge
	Socat     bool
}

// ErrObservation indica una salida de la observación que no tiene la forma
// esperada.
var ErrObservation = errors.New("salida de la observación de puertos ilegible")

// ParsePortObservation lee la salida de ObserveArgs. Solo cuenta como puente
// un `socat` líder de su grupo: los hijos de `fork` (uno por conexión)
// comparten la línea de comandos y mueren con el grupo.
func ParsePortObservation(out string) (PortObservation, error) {
	sections := map[string][]string{}
	var obs PortObservation
	socatSeen := false
	current := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case line == markTCP || line == markTCP6 || line == markBridges:
			current = line
			sections[current] = sections[current][:0:0]
			continue
		case strings.HasPrefix(line, markSocat):
			obs.Socat = strings.TrimPrefix(line, markSocat) == "yes"
			socatSeen = true
			current = ""
			continue
		}
		if current != "" {
			sections[current] = append(sections[current], line)
		}
	}
	if _, ok := sections[markTCP]; !ok || !socatSeen {
		return PortObservation{}, ErrObservation
	}
	for _, m := range []string{markTCP, markTCP6} {
		ls, err := ParseProcNetTCP(strings.Join(sections[m], "\n"))
		if err != nil {
			return PortObservation{}, fmt.Errorf("%w: %v", ErrObservation, err)
		}
		obs.Listeners = append(obs.Listeners, ls...)
	}
	for _, line := range sections[markBridges] {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		pgid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || pid <= 0 || pid != pgid {
			continue
		}
		if b, ok := parseBridge(pid, f[2:]); ok {
			obs.Bridges = append(obs.Bridges, b)
		}
	}
	return obs, nil
}

// Scope es el alcance de un puerto del contenedor.
type Scope int

const (
	// ScopeNone: nada escucha en el puerto.
	ScopeNone Scope = iota
	// ScopeAll: escucha en todas las interfaces (0.0.0.0 o ::).
	ScopeAll
	// ScopeContainer: escucha en la IP del contenedor.
	ScopeContainer
	// ScopeLocalhost: escucha solo en 127.0.0.1 o ::1: necesita el puente.
	ScopeLocalhost
	// ScopeOther: escucha en otra dirección, que forward no alcanza.
	ScopeOther
)

// String es el nombre del alcance en la salida estructurada.
func (s Scope) String() string {
	switch s {
	case ScopeAll:
		return "all"
	case ScopeContainer:
		return "container"
	case ScopeLocalhost:
		return "localhost"
	case ScopeOther:
		return "other"
	}
	return "none"
}

// Reachable dice si forward llega al puerto, directo o con el puente.
func (s Scope) Reachable() bool {
	return s == ScopeAll || s == ScopeContainer || s == ScopeLocalhost
}

// PortScope es el alcance de un puerto y, con ScopeLocalhost, la dirección
// de loopback hacia la que va el puente.
type PortScope struct {
	Port   uint16
	Scope  Scope
	Target netip.Addr
}

var (
	loopback4 = netip.AddrFrom4([4]byte{127, 0, 0, 1})
	loopback6 = netip.IPv6Loopback()
)

// appListeners son las escuchas de las aplicaciones: sin las de los puentes
// observados (un puente escucha en su Bind:Port, también uno huérfano) ni la
// del DNS de Docker.
func appListeners(obs PortObservation) []Listener {
	var out []Listener
	for _, l := range obs.Listeners {
		if l.Addr == dockerDNS {
			continue
		}
		if slices.ContainsFunc(obs.Bridges, func(b Bridge) bool { return b.Port == l.Port && b.Bind == l.Addr }) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// ScopeOf es el alcance del puerto port, descontadas las escuchas de los
// puentes.
func ScopeOf(obs PortObservation, containerIP netip.Addr, port uint16) PortScope {
	return scopeOf(appListeners(obs), containerIP, port)
}

func scopeOf(ls []Listener, containerIP netip.Addr, port uint16) PortScope {
	var any, container, v4, v6, other bool
	for _, l := range ls {
		if l.Port != port {
			continue
		}
		switch {
		case l.Addr.IsUnspecified():
			any = true
		case containerIP.IsValid() && l.Addr == containerIP:
			container = true
		case l.Addr == loopback4:
			v4 = true
		case l.Addr == loopback6:
			v6 = true
		default:
			other = true
		}
	}
	ps := PortScope{Port: port}
	switch {
	case any:
		ps.Scope = ScopeAll
	case container:
		ps.Scope = ScopeContainer
	case v4:
		ps.Scope, ps.Target = ScopeLocalhost, loopback4
	case v6:
		ps.Scope, ps.Target = ScopeLocalhost, loopback6
	case other:
		ps.Scope = ScopeOther
	}
	return ps
}

// Scopes es el alcance de cada puerto que escucha en el contenedor, ordenado
// por puerto, descontados los puentes y el DNS de Docker (`forward --list`).
func Scopes(obs PortObservation, containerIP netip.Addr) []PortScope {
	ls := appListeners(obs)
	var ports []uint16
	for _, l := range ls {
		if !slices.Contains(ports, l.Port) {
			ports = append(ports, l.Port)
		}
	}
	slices.Sort(ports)
	out := make([]PortScope, 0, len(ports))
	for _, p := range ports {
		out = append(out, scopeOf(ls, containerIP, p))
	}
	return out
}

// BridgePlan es lo que hay que hacer con los puentes de un puerto.
type BridgePlan struct {
	// Stop son los puentes (líderes de grupo) a detener.
	Stop []Bridge
	// Keep es el PID del puente propio que sigue sirviendo, o 0.
	Keep int
	// Start dice si hay que arrancar un puente hacia Target.
	Start  bool
	Target netip.Addr
}

// PlanBridge decide los puentes de un puerto a partir de su alcance, de los
// puentes observados y del puente que arrancó este mismo `forward` (own, o
// 0). Solo se conserva el propio, si sigue escuchando en la IP del
// contenedor hacia la dirección que hace falta; cualquier otro puente del
// puerto se detiene, también uno huérfano de un `forward` anterior. Si hace
// falta un puente y no queda ninguno, se arranca.
func PlanBridge(ps PortScope, bridges []Bridge, own int, containerIP netip.Addr) BridgePlan {
	need := ps.Scope == ScopeLocalhost
	var plan BridgePlan
	for _, b := range bridges {
		if b.Port != ps.Port {
			continue
		}
		if need && plan.Keep == 0 && own != 0 && b.PID == own && b.Bind == containerIP && b.Target == ps.Target {
			plan.Keep = b.PID
			continue
		}
		plan.Stop = append(plan.Stop, b)
	}
	if need && plan.Keep == 0 {
		plan.Start, plan.Target = true, ps.Target
	}
	return plan
}

// BridgeListening dice si el puente want (el que se acaba de arrancar, con
// su PID) sigue vivo y escucha en su Bind:Port: es la confirmación después
// de arrancarlo. Otro puente del mismo puerto no confirma.
func BridgeListening(obs PortObservation, want Bridge) bool {
	listening := slices.ContainsFunc(obs.Listeners, func(l Listener) bool { return l.Port == want.Port && l.Addr == want.Bind })
	return listening && slices.Contains(obs.Bridges, want)
}

// ExitNoSocat es el código con el que la orden de arranque dice que falta
// `socat`.
const ExitNoSocat = 127

// startScript lanza el puente en un grupo de procesos y una sesión propios,
// con la entrada y las salidas en /dev/null, e imprime su PID. Los
// argumentos del puente llegan como posicionales: nunca se arma una línea de
// shell con datos.
const startScript = `command -v socat >/dev/null 2>&1 || exit 127
setsid "$@" </dev/null >/dev/null 2>&1 &
echo $!`

// StartBridgeArgs es la orden que arranca el puente de port.
func StartBridgeArgs(port uint16, bind, target netip.Addr) []string {
	return append([]string{"sh", "-c", startScript, "sh"}, SocatArgs(port, bind, target)...)
}

// stopScript recibe pares <PID> <línea de comandos esperada> y detiene el
// grupo de cada PID, también las conexiones abiertas por `fork`, solo si su
// línea de comandos sigue siendo exactamente la del puente (si no, ya no es
// ese puente y se deja). Lo continúa por si estaba suspendido y espera unos
// dos segundos a que termine; si no se puede señalar o no termina, lo dice y
// termina con 1, para que no se arranque otro encima. En `dash`, `kill -TERM
// -<pgid>` funciona y `kill -TERM -- -<pgid>` no.
const stopScript = `rc=0
same() { [ "$(tr '\000' ' ' 2>/dev/null </proc/"$1"/cmdline)" = "$2 " ]; }
while [ $# -ge 2 ]; do
  p=$1; want=$2; shift 2
  same "$p" "$want" || continue
  if ! kill -TERM -"$p" 2>/dev/null && ! kill -TERM "$p" 2>/dev/null; then
    echo "no se pudo detener el puente $p" >&2
    rc=1
    continue
  fi
  kill -CONT -"$p" 2>/dev/null || kill -CONT "$p" 2>/dev/null
  i=0
  while same "$p" "$want"; do
    i=$((i+1))
    if [ "$i" -gt 20 ]; then
      echo "el puente $p no terminó" >&2
      rc=1
      break
    fi
    sleep 0.1
  done
done
exit $rc`

// StopBridgesArgs es la orden que detiene los puentes bridges.
func StopBridgesArgs(bridges []Bridge) []string {
	args := []string{"sh", "-c", stopScript, "sh"}
	for _, b := range bridges {
		args = append(args, strconv.Itoa(b.PID), strings.Join(b.Args(), " "))
	}
	return args
}
