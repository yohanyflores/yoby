package workspace

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Túneles del workspace (ADR-0050): cada uno corre en un panel de la pestaña
// `túneles` de la sesión de zellij, con un envoltorio fijo que lo vuelve a
// intentar cuando se corta y anota lo que pasa dentro del contenedor.

const (
	// TunnelsFile es el registro de los túneles abiertos, en .yoby/.
	TunnelsFile = "tunnels.json"
	// TunnelTab es el nombre de la pestaña de los túneles.
	TunnelTab = "túneles"
	// TunnelStateDir guarda, en el contenedor, lo que anota cada envoltorio.
	TunnelStateDir = "/home/yoby/.local/state/yoby/tunnels"
	// tunnelArg0 es el $0 del envoltorio. zellij muestra el comando de cada
	// panel con sus argumentos: lo que sigue a esta marca dice de qué túnel y
	// de qué instancia de la sesión es.
	tunnelArg0 = "yoby-tunnel"
	// containerAgentSock es el agente del perfil dentro del contenedor.
	containerAgentSock = "/run/yoby/agent/agent.sock"
	// containerKnownHosts es donde ssh recuerda la clave de un bastión que el
	// usuario acepta en el panel.
	containerKnownHosts = "/home/yoby/.ssh/known_hosts"
)

// TunnelWrapperScript corre el comando del túnel y lo repite cuando termina,
// con una espera de 1 a 30 s que vuelve a 1 s si duró más de un minuto. $1 es
// la instancia de la sesión en que se abrió: en otra, no corre nada, porque
// zellij puede restaurar un panel y un ⏎ no debe saltarse la confirmación. $2
// es el túnel; $3, el workspace; $4, su registro; $5, su puerto; $6, adónde
// lleva; $7, `production` o `-`; y el resto, el comando.
//
// Un túnel que funciona no escribe nada: el envoltorio dice arriba cuál es, y
// avisa cuando su puerto escucha. El título del panel lleva además el estado,
// porque apilado y plegado es lo único que se ve.
//
// Ctrl+C corta el intento y no el envoltorio, así que un túnel solo termina al
// cerrar su panel.
const TunnelWrapperScript = `want=$1 name=$2 ws=$3 rec=$4 port=$5 dest=$6 prod=$7
shift 7
title() {
  mark=
  [ "$prod" = production ] && mark=' · PRODUCCIÓN'
  printf '\033]2;%s %s%s · %s · 127.0.0.1:%s → %s\007' "$1" "$name" "$mark" "$2" "$port" "$dest"
}
printf '\033]2;%s\007' "$name"
if [ "${ZELLIJ_SESSION_ID:--}" != "$want" ]; then
  printf 'Este panel es de una sesión anterior y no abre nada.\nAbre el túnel con: yoby tunnel up %s %s\n' "$ws" "$name"
  exit 125
fi
mkdir -p "${rec%/*}" || exit 125
pstart=$(sed 's/^.*) //' /proc/$$/stat | cut -d' ' -f20)
note() {
  printf 'start %s %s %s %s\n%s\n' "$$" "$pstart" "$want" "${ZELLIJ_PANE_ID:--}" "$1" > "$rec.$$" && mv -f "$rec.$$" "$rec"
}
opened() {
  hex=$(printf ':%04X' "$port")
  until grep -Eqs "$hex [0-9A-F]+:0000 0A" /proc/net/tcp /proc/net/tcp6; do sleep 0.5; done
  title ● abierto
  printf '\033[32mAbierto\033[0m: 127.0.0.1:%s ya escucha.\n' "$port"
}
printf '\n\033[1m%s\033[0m, túnel de %s' "$name" "$ws"
[ "$prod" = production ] && printf '  \033[1;37;41m PRODUCCIÓN \033[0m'
printf '\n127.0.0.1:%s lleva a %s\n' "$port" "$dest"
printf 'Se cierra desde el control, o cerrando este panel. Ctrl+C vuelve a conectarlo.\n\n'
trap : INT QUIT
code=- wait=1
while :; do
  begin=$(date +%s)
  note "run $begin $code"
  title ◐ conectando
  echo 'Conectando…'
  opened &
  watch=$!
  "$@"
  code=$?
  kill "$watch" 2>/dev/null
  end=$(date +%s)
  [ $((end - begin)) -gt 60 ] && wait=1
  note "wait $end $code"
  title ◐ "reintentando (código $code)"
  printf '\n%s se cortó (código %s). Vuelve a intentarlo en %s s; Ctrl+C lo intenta ya.\n' "$name" "$code" "$wait"
  sleep "$wait"
  wait=$((wait * 2))
  [ "$wait" -gt 30 ] && wait=30
done`

// TunnelObserveScript imprime lo que anotó cada envoltorio, precedido de
// `@file <túnel>` y seguido de `@alive <inicio del proceso> <hora>` si su
// proceso vive; y después de `@tcp`, las escuchas del contenedor. $1 es la carpeta de
// los registros.
const TunnelObserveScript = `for f in "$1"/*; do
  [ -f "$f" ] || continue
  case "${f##*/}" in *.*) continue ;; esac
  printf '@file %s\n' "${f##*/}"
  cat "$f"
  pid=$(sed -n 's/^start \([0-9][0-9]*\) .*/\1/p' "$f")
  if [ -n "$pid" ] && [ -r "/proc/$pid/stat" ]; then
    printf '@alive %s %s\n' "$(sed 's/^.*) //' "/proc/$pid/stat" | cut -d' ' -f20)" "$(date +%s)"
  fi
done
echo @tcp
cat /proc/net/tcp /proc/net/tcp6 2>/dev/null; true`

// TunnelEndScript termina lo que quede del túnel cuyo envoltorio es el proceso
// $1, que empezó en $2: al cerrar su panel, todo lo de su sesión recibe una
// señal, pero un comando puede ignorarla o tardar. Espera 2 s, pide que
// termine y 2 s después lo mata.
const TunnelEndScript = `leader=$1 pstart=$2
fields() { sed 's/^.*) //' "$1" 2>/dev/null; }
if [ -r "/proc/$leader/stat" ] && [ "$(fields "/proc/$leader/stat" | cut -d' ' -f20)" != "$pstart" ]; then exit 0; fi
members() {
  for d in /proc/[0-9]*; do
    set -- $(fields "$d/stat")
    [ "$4" = "$leader" ] && [ "$1" != Z ] && printf '%s ' "${d#/proc/}"
  done
}
n=0
while p=$(members); [ -n "$p" ]; do
  case $n in
    20) kill -TERM $p 2>/dev/null ;;
    40) kill -KILL $p 2>/dev/null ;;
    50) exit 1 ;;
  esac
  n=$((n + 1))
  sleep 0.1
done; true`

// Estados de un túnel.
const (
	TunnelClosed     = "closed"
	TunnelConnecting = "connecting"
	TunnelOpen       = "open"
	TunnelRetrying   = "retrying"
	// TunnelReopen: estaba abierto cuando el contenedor se detuvo o se
	// recreó.
	TunnelReopen = "reopen"
)

// TunnelRecord es lo último que anotó el envoltorio de un túnel.
type TunnelRecord struct {
	PID     string
	Start   string
	Session string
	Pane    string
	// Alive dice que su proceso vive.
	Alive bool
	// Running dice que el comando corre; si no, espera para volver a
	// intentarlo.
	Running bool
	// Code es el código del último corte; nil si no se cortó.
	Code *int
	// Trying es hace cuánto empezó el intento que corre.
	Trying time.Duration
}

// tunnelWaitingAfter es lo que un intento puede llevar sin escuchar antes de
// suponer que espera una respuesta en su panel: ssh pregunta por la clave de
// un servidor nuevo, y un comando propio, lo que quiera.
const tunnelWaitingAfter = 5 * time.Second

// Waiting dice que el túnel puede estar esperando una respuesta en su panel:
// su comando corre hace rato y el puerto no escucha.
func (r *TunnelRecord) Waiting(listening bool) bool {
	return r != nil && r.Alive && r.Running && !listening && r.Trying >= tunnelWaitingAfter
}

// ParseTunnelRecords lee la salida de TunnelObserveScript: lo anotado por cada
// túnel, y las escuchas del contenedor en el formato de /proc/net/tcp. Un
// registro ilegible se omite.
func ParseTunnelRecords(out string) (records map[string]TunnelRecord, tcp string) {
	records = map[string]TunnelRecord{}
	out, tcp, _ = strings.Cut(out, "@tcp\n")
	for _, block := range strings.Split("\n"+out, "\n@file ")[1:] {
		lines := strings.Split(block, "\n")
		var r TunnelRecord
		var started, noted bool
		var begin int64
		for _, line := range lines[1:] {
			f := strings.Fields(line)
			switch {
			case len(f) == 5 && f[0] == "start":
				r.PID, r.Start, r.Session, r.Pane = f[1], f[2], dashEmpty(f[3]), dashEmpty(f[4])
				started = true
			case len(f) == 3 && (f[0] == "run" || f[0] == "wait"):
				r.Running, noted = f[0] == "run", true
				begin, _ = strconv.ParseInt(f[1], 10, 64)
				if code, err := strconv.Atoi(f[2]); err == nil {
					r.Code = &code
				}
			case len(f) == 3 && f[0] == "@alive":
				r.Alive = started && f[1] == r.Start
				if now, err := strconv.ParseInt(f[2], 10, 64); err == nil && r.Alive && r.Running && begin > 0 {
					r.Trying = time.Duration(max(0, now-begin)) * time.Second
				}
			}
		}
		if started && noted {
			records[lines[0]] = r
		}
	}
	return records, tcp
}

// State es el estado de un túnel con su panel abierto; r es nil si su
// envoltorio todavía no anotó nada, y listening dice si su puerto escucha.
func (r *TunnelRecord) State(listening bool) (state string, code *int) {
	switch {
	case r == nil || !r.Alive:
		return TunnelConnecting, nil
	case r.Running && listening:
		return TunnelOpen, nil
	case r.Code != nil:
		return TunnelRetrying, r.Code
	}
	return TunnelConnecting, nil
}

// TunnelPane es un panel de la sesión con el envoltorio de un túnel.
type TunnelPane struct {
	SessionPane
	Tunnel   string
	Instance string
}

// TunnelPanes separa los paneles de túneles de la instancia viva de la sesión,
// por túnel, de los que no sirven: los de otra instancia y los que ya
// terminaron. Sin una instancia conocida, ninguno es de la viva ni sobra.
func TunnelPanes(panes []SessionPane, instance string) (live map[string]TunnelPane, stale []TunnelPane) {
	live = map[string]TunnelPane{}
	if instance == "" {
		return live, nil
	}
	for _, p := range panes {
		_, args, ok := strings.Cut(p.Command, " "+tunnelArg0+" ")
		f := strings.Fields(args)
		// Los argumentos del envoltorio (PlanTunnelPane): la palabra sola
		// puede estar en el comando de un panel del usuario.
		if p.IsPlugin || !ok || len(f) < 4 || f[3] != path.Join(TunnelStateDir, f[1]) {
			continue
		}
		t := TunnelPane{SessionPane: p, Instance: f[0], Tunnel: f[1]}
		if _, dup := live[t.Tunnel]; dup || t.Instance != instance || p.Exited {
			stale = append(stale, t)
			continue
		}
		live[t.Tunnel] = t
	}
	return live, stale
}

// ContainerBoot es un arranque del contenedor del workspace: detenerlo y
// volver a arrancarlo conserva su id y mata los paneles.
type ContainerBoot struct {
	ID        string `json:"container"`
	StartedAt string `json:"started_at"`
}

// OpenTunnel es un túnel en el registro de los abiertos. Guarda lo que se
// necesita para mostrarlo aunque el proyecto ya no lo declare.
type OpenTunnel struct {
	ContainerBoot
	Production  bool   `json:"production"`
	Port        uint16 `json:"port"`
	Destination string `json:"destination"`
	// Service es el servicio del proyecto al que lleva, si es directo a uno.
	Service string    `json:"service,omitempty"`
	Opened  time.Time `json:"opened"`
}

// OpenTunnels es el registro de los túneles abiertos de un workspace, por
// nombre.
type OpenTunnels map[string]OpenTunnel

// ParseOpenTunnels lee .yoby/tunnels.json; sin datos, ninguno.
func ParseOpenTunnels(data []byte) (OpenTunnels, error) {
	if len(data) == 0 {
		return OpenTunnels{}, nil
	}
	var file struct {
		Tunnels OpenTunnels `json:"tunnels"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s no se puede leer: %w", TunnelsFile, err)
	}
	if file.Tunnels == nil {
		file.Tunnels = OpenTunnels{}
	}
	return file.Tunnels, nil
}

// At son los túneles abiertos en este arranque del contenedor.
func (t OpenTunnels) At(boot ContainerBoot) OpenTunnels {
	out := OpenTunnels{}
	for name, o := range t {
		if o.ContainerBoot == boot {
			out[name] = o
		}
	}
	return out
}

// Prune quita los que se cerraron a mano: los de este arranque sin panel. Los
// de otro arranque quedan por reabrir.
func (t OpenTunnels) Prune(boot ContainerBoot, live map[string]TunnelPane) (OpenTunnels, bool) {
	out := maps.Clone(t)
	for name := range t.At(boot) {
		if _, ok := live[name]; !ok {
			delete(out, name)
		}
	}
	return out, len(out) != len(t)
}

// PlanOpenTunnels escribe el registro.
func PlanOpenTunnels(rootDir string, wsID catalog.ID, t OpenTunnels) plan.Plan {
	data, err := json.MarshalIndent(map[string]OpenTunnels{"tunnels": t}, "", "  ")
	if err != nil {
		panic(err) // Solo textos, números y fechas.
	}
	var p plan.Plan
	p.Add(plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(workspaceRel(wsID), ".yoby", TunnelsFile), Data: append(data, '\n'), Perm: 0o600})
	return p
}

// tunnelConfigFile y tunnelKnownHostsFile son los archivos de un túnel en
// ssh/. Sus nombres no terminan en `.conf`: el contenedor monta esa carpeta
// como la de configuración de ssh, y el de Git los leería.
func tunnelConfigFile(name catalog.ID) string     { return "tunnel-" + name.String() + ".config" }
func tunnelKnownHostsFile(name catalog.ID) string { return "tunnel-" + name.String() + ".known_hosts" }

// TunnelHostPattern es el nombre con que known_hosts guarda el bastión de t;
// ok es false si t no pasa por un bastión.
func TunnelHostPattern(t catalog.Tunnel) (pattern string, ok bool) {
	via, _, ok := t.Via()
	if !ok {
		return "", false
	}
	host := strings.ToLower(via.Host())
	if via.Port() == 22 {
		return host, true
	}
	return fmt.Sprintf("[%s]:%d", host, via.Port()), true
}

// RenderTunnelSSHConfig genera la configuración del ssh de t: solo el agente
// del perfil, sin conexión maestra y con plazos (ADR-0050). known dice que el
// target conoce el bastión, y entonces valen solo esas claves; si no, ssh
// pregunta en el panel y la recuerda en el contenedor.
func RenderTunnelSSHConfig(t catalog.Tunnel, known bool) string {
	via, _, _ := t.Via()
	var b strings.Builder
	line := func(key, value string) { fmt.Fprintf(&b, "  %s %s\n", key, value) }
	b.WriteString("# Generado por yoby en cada `yoby tunnel up`.\nHost *\n")
	line("HostName", via.Host())
	line("Port", strconv.Itoa(int(via.Port())))
	if via.User() != "" {
		line("User", via.User())
	}
	line("IdentityFile", "none")
	line("IdentityAgent", containerAgentSock)
	line("ForwardAgent", "no")
	line("ControlMaster", "no")
	line("ControlPath", "none")
	line("PasswordAuthentication", "no")
	line("PreferredAuthentications", "publickey,keyboard-interactive")
	line("ExitOnForwardFailure", "yes")
	line("ConnectTimeout", "15")
	line("ServerAliveInterval", "15")
	line("ServerAliveCountMax", "2")
	line("GlobalKnownHostsFile", "/dev/null")
	if known {
		line("UserKnownHostsFile", path.Join(ContainerSSHConfigDir, tunnelKnownHostsFile(t.Name())))
		line("StrictHostKeyChecking", "yes")
		line("UpdateHostKeys", "no")
	} else {
		line("UserKnownHostsFile", containerKnownHosts)
		line("StrictHostKeyChecking", "ask")
	}
	return b.String()
}

// PlanTunnelSSH escribe en ssh/ la configuración de t y las claves de su
// bastión, tal como las conoce el target. No hace nada si t no pasa por uno.
func PlanTunnelSSH(rootDir string, wsID catalog.ID, t catalog.Tunnel, keys KnownHostMatch) plan.Plan {
	var p plan.Plan
	if _, _, ok := t.Via(); !ok {
		return p
	}
	content, missing := RenderKnownHosts([]KnownHostMatch{keys})
	dir := path.Join(workspaceRel(wsID), "ssh")
	p.Add(
		plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(dir, tunnelKnownHostsFile(t.Name())), Data: []byte(content), Perm: 0o644},
		plan.AnchoredWriteStep{Root: rootDir, Rel: path.Join(dir, tunnelConfigFile(t.Name())), Data: []byte(RenderTunnelSSHConfig(t, len(missing) == 0)), Perm: 0o644},
	)
	return p
}

// TunnelCommand es lo que corre el envoltorio: el ssh que arma yoby, el socat
// de un túnel directo, que resuelve el destino en cada conexión, o el comando
// del usuario.
func TunnelCommand(t catalog.Tunnel) []string {
	if to, ok := t.Direct(); ok {
		return []string{"socat", fmt.Sprintf("TCP-LISTEN:%d,bind=127.0.0.1,fork,reuseaddr", t.Port()), "TCP:" + to.HostPort()}
	}
	via, to, ok := t.Via()
	if !ok {
		return t.Command()
	}
	return []string{"ssh", "-F", path.Join(ContainerSSHConfigDir, tunnelConfigFile(t.Name())), "-N",
		"-L", fmt.Sprintf("127.0.0.1:%d:%s", t.Port(), to.HostPort()), "--", via.Host()}
}

// TunnelUpInput es lo observado para abrir un túnel.
type TunnelUpInput struct {
	Workspace       catalog.ID
	Tunnel          catalog.Tunnel
	Container       string
	OwnZellijConfig bool
	// Dir es donde corre un comando propio.
	Dir      string
	Instance string
	Panes    []SessionPane
}

// PlanTunnelPane abre el panel del túnel en la pestaña `túneles`, apilado con
// los demás y sin cambiar la pestaña con foco, y después cierra los que
// quedaron de sesiones anteriores. El nombre va vacío: con uno, o sin decirlo,
// zellij muestra ese nombre o el comando en vez del título que escribe el
// envoltorio.
func PlanTunnelPane(in TunnelUpInput) plan.Plan {
	name, production := in.Tunnel.Name().String(), "-"
	if in.Tunnel.Production() {
		production = "production"
	}
	wrapper := append([]string{"--", "sh", "-c", TunnelWrapperScript, tunnelArg0, in.Instance, name, in.Workspace.String(),
		path.Join(TunnelStateDir, name), strconv.Itoa(int(in.Tunnel.Port())), oneLine(in.Tunnel.Destination()), production}, TunnelCommand(in.Tunnel)...)
	live, stale := TunnelPanes(in.Panes, in.Instance)
	tab, found := 0, false
	for _, n := range slices.Sorted(maps.Keys(live)) {
		tab, found = live[n].TabID, true
	}
	for _, p := range in.Panes {
		if !found && !p.IsPlugin && p.TabName == TunnelTab {
			tab, found = p.TabID, true
		}
	}
	var actions [][]string
	if found {
		actions = append(actions, append([]string{"new-pane", "--no-focus", "--stacked", "--tab-id", strconv.Itoa(tab), "-n", "", "--cwd", in.Dir}, wrapper...))
	} else {
		actions = append(actions, append([]string{"new-tab", "--no-focus", "-n", TunnelTab, "-c", in.Dir}, wrapper...))
	}
	for _, p := range stale {
		actions = append(actions, closePaneAction(p))
	}
	return planSessionActions(in.Workspace, in.OwnZellijConfig, in.Container, actions...)
}

// oneLine quita los caracteres de control: el destino de un túnel con comando
// es el comando, tal como lo escribió el usuario.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, unicode.IsControl), " ")
}

func closePaneAction(p TunnelPane) []string {
	return []string{"close-pane", "--pane-id", strconv.Itoa(p.ID)}
}

// PlanTunnelDown cierra el panel del túnel, si está, y termina lo que quede de
// su proceso.
func PlanTunnelDown(wsID catalog.ID, ownZellijConfig bool, container string, pane *TunnelPane, record *TunnelRecord) plan.Plan {
	var p plan.Plan
	if pane != nil {
		p = planSessionActions(wsID, ownZellijConfig, container, closePaneAction(*pane))
	}
	if record != nil && record.Alive {
		p.Add(plan.ExecStep{Container: container, User: ContainerRemoteUser, Args: []string{"sh", "-c", TunnelEndScript, "sh", record.PID, record.Start}})
	}
	return p
}

// PlanTunnelFocus lleva a los clientes de la sesión al panel del túnel.
func PlanTunnelFocus(wsID catalog.ID, ownZellijConfig bool, container string, pane TunnelPane) plan.Plan {
	return planSessionActions(wsID, ownZellijConfig, container,
		[]string{"go-to-tab-by-id", strconv.Itoa(pane.TabID)}, []string{"focus-pane-id", strconv.Itoa(pane.ID)})
}

func planSessionActions(wsID catalog.ID, ownZellijConfig bool, container string, actions ...[]string) plan.Plan {
	var p plan.Plan
	for _, a := range actions {
		user, env, cmd := SessionAction(wsID, ownZellijConfig, a...)
		p.Add(plan.ExecStep{Container: container, User: user, Env: env, Args: cmd})
	}
	return p
}
