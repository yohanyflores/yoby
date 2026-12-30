package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/yohanyflores/yoby/internal/config"
)

// ProjectTunnelsFile declara los túneles de un proyecto (ADR-0050).
const ProjectTunnelsFile = "tunnels.toml"

// ProjectTunnelsPath es la ruta de los túneles de projectID en el catálogo.
func ProjectTunnelsPath(projectID ID) string {
	return "projects/" + projectID.String() + "/" + ProjectTunnelsFile
}

// Endpoint es un host con su puerto: el bastión de un túnel o su destino.
type Endpoint struct {
	user string
	host string
	port uint16
}

// User es el usuario del bastión; vacío si no se declara.
func (e Endpoint) User() string { return e.user }

// Host es el nombre o la IP, sin corchetes.
func (e Endpoint) Host() string { return e.host }

// Port es el puerto.
func (e Endpoint) Port() uint16 { return e.port }

// HostPort es `host:puerto`, con corchetes en IPv6.
func (e Endpoint) HostPort() string {
	host := e.host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(int(e.port))
}

func (e Endpoint) String() string {
	if e.user != "" {
		return e.user + "@" + e.HostPort()
	}
	return e.HostPort()
}

// Tunnel es un túnel declarado por un proyecto: un SSH que arma yoby (via y
// to), un camino directo (solo to) o un comando del usuario. Varios pueden
// tener el mismo puerto: son alternativas, y solo una está abierta.
type Tunnel struct {
	name       ID
	port       uint16
	via        Endpoint
	to         Endpoint
	command    []string
	production bool
}

// Name es su nombre.
func (t Tunnel) Name() ID { return t.name }

// Port es el puerto en el workspace.
func (t Tunnel) Port() uint16 { return t.port }

// Production dice si es de producción.
func (t Tunnel) Production() bool { return t.production }

// Command es el comando del usuario; nil en los demás.
func (t Tunnel) Command() []string { return slices.Clone(t.command) }

// Via es el bastión y el destino visto desde él; ok es false en los que no
// pasan por un bastión.
func (t Tunnel) Via() (via, to Endpoint, ok bool) {
	return t.via, t.to, t.via.host != ""
}

// Direct es el destino de un túnel sin bastión, visto desde el workspace; ok
// es false en los demás.
func (t Tunnel) Direct() (to Endpoint, ok bool) {
	return t.to, t.via.host == "" && t.to.host != ""
}

// Destination describe adónde lleva, para la persona.
func (t Tunnel) Destination() string {
	if via, to, ok := t.Via(); ok {
		return to.HostPort() + " por " + via.String()
	}
	if to, ok := t.Direct(); ok {
		return to.HostPort()
	}
	return JoinCommandLine(t.command)
}

// JoinCommandLine escribe un comando en una línea, con comillas donde hacen
// falta: dos comandos distintos nunca se escriben igual.
func JoinCommandLine(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		switch {
		case a != "" && !strings.ContainsAny(a, " \t\n\\\"'"):
			out[i] = a
		case !strings.Contains(a, "'"):
			out[i] = "'" + a + "'"
		default:
			out[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(a) + `"`
		}
	}
	return strings.Join(out, " ")
}

// Tunnels devuelve los túneles del proyecto, ordenados por nombre.
func (p Project) Tunnels() []Tunnel { return slices.Clone(p.tunnels) }

// Tunnel busca un túnel por su nombre.
func (p Project) Tunnel(name string) (Tunnel, bool) {
	for _, t := range p.tunnels {
		if t.name.String() == name {
			return t, true
		}
	}
	return Tunnel{}, false
}

type rawTunnel struct {
	Port       *int64   `toml:"port"`
	Via        *string  `toml:"via"`
	To         *string  `toml:"to"`
	Command    []string `toml:"command"`
	Production bool     `toml:"production"`
}

type rawTunnelsFile struct {
	Tunnels map[string]rawTunnel `toml:"tunnels"`
}

// loadProjectTunnels lee projects/<id>/tunnels.toml si existe.
func loadProjectTunnels(root, relDir string) ([]Tunnel, []Problem) {
	rel := relDir + "/" + ProjectTunnelsFile
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, []Problem{{File: rel, Message: err.Error()}}
	}
	var raw rawTunnelsFile
	if probs := decodeStrictTOML(rel, data, &raw); len(probs) > 0 {
		return nil, probs
	}
	var (
		out      []Tunnel
		problems []Problem
	)
	for _, name := range slices.Sorted(maps.Keys(raw.Tunnels)) {
		field := "tunnels." + name
		t, errs := parseTunnel(name, raw.Tunnels[name])
		for _, e := range errs {
			f := field
			if e.field != "" {
				f += "." + e.field
			}
			problems = append(problems, Problem{File: rel, Field: f, Message: e.err.Error()})
		}
		if len(errs) == 0 {
			out = append(out, t)
		}
	}
	return out, problems
}

type tunnelError struct {
	field string
	err   error
}

func parseTunnel(name string, raw rawTunnel) (Tunnel, []tunnelError) {
	var errs []tunnelError
	fail := func(field string, err error) { errs = append(errs, tunnelError{field, err}) }
	t := Tunnel{production: raw.Production}
	id, err := ParseID(name)
	if err != nil {
		fail("", fmt.Errorf("nombre de túnel inválido: %w", err))
	}
	t.name = id
	switch {
	case raw.Port == nil:
		fail("port", errors.New("falta el puerto en el workspace"))
	case *raw.Port < 1 || *raw.Port > 65535:
		fail("port", fmt.Errorf("puerto %d inválido: usa un número entre 1 y 65535", *raw.Port))
	default:
		t.port = uint16(*raw.Port)
	}
	switch {
	case (raw.Via != nil || raw.To != nil) && raw.Command != nil:
		fail("", errors.New("declara to, con o sin via, o command, pero no las dos formas"))
	case raw.Via == nil && raw.To == nil && raw.Command == nil:
		fail("", errors.New("falta adónde lleva: declara to, con o sin via, o command"))
	case raw.Command != nil:
		if err := checkTunnelCommand(raw.Command); err != nil {
			fail("command", err)
		}
		t.command = slices.Clone(raw.Command)
	default:
		if raw.Via != nil {
			if t.via, err = parseBastion(*raw.Via); err != nil {
				fail("via", err)
			}
		}
		if raw.To == nil {
			fail("to", errors.New("falta el destino visto desde el bastión: host:puerto"))
		} else if t.to, err = parseHostPort(*raw.To); err != nil {
			fail("to", err)
		} else if raw.Via == nil && t.to.port == t.port && t.to.isWorkspace() {
			fail("to", fmt.Errorf("lleva a su propio puerto, el %d del workspace", t.port))
		}
	}
	return t, errs
}

// isWorkspace dice si e es el propio workspace, visto desde adentro.
func (e Endpoint) isWorkspace() bool {
	if strings.EqualFold(e.host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(e.host)
	return err == nil && (addr.Unmap().IsLoopback() || addr.IsUnspecified())
}

func checkTunnelCommand(command []string) error {
	if len(command) == 0 || command[0] == "" {
		return errors.New("el comando está vacío")
	}
	if strings.HasPrefix(command[0], "-") {
		return fmt.Errorf("el comando %q no puede empezar con -", command[0])
	}
	for _, arg := range command {
		if strings.ContainsRune(arg, 0) {
			return errors.New("un argumento tiene un carácter nulo")
		}
	}
	return nil
}

var (
	sshUser  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9._-]*[A-Za-z0-9_])?$`)
	// numericHost es una IPv4, también escrita de otra forma, como 127.1: el
	// sistema la resuelve igual, y no es el nombre de ningún host.
	numericHost = regexp.MustCompile(`(?i)(^|\.)(0x[0-9a-f]*|[0-9]+)$`)
)

// parseBastion convierte `[usuario@]host[:puerto]`, con el puerto 22 por
// defecto. Una IPv6 con puerto va entre corchetes.
func parseBastion(s string) (Endpoint, error) {
	var user string
	rest := s
	if at := strings.LastIndexByte(s, '@'); at >= 0 {
		user, rest = s[:at], s[at+1:]
		if !sshUser.MatchString(user) {
			return Endpoint{}, fmt.Errorf("usuario %q inválido", user)
		}
	}
	host, port, err := splitHostPort(rest)
	if err != nil {
		return Endpoint{}, err
	}
	if port == 0 {
		port = 22
	}
	return Endpoint{user: user, host: host, port: port}, nil
}

// parseHostPort convierte `host:puerto`.
func parseHostPort(s string) (Endpoint, error) {
	host, port, err := splitHostPort(s)
	if err != nil {
		return Endpoint{}, err
	}
	if port == 0 {
		return Endpoint{}, fmt.Errorf("a %q le falta el puerto: usa host:puerto", s)
	}
	return Endpoint{host: host, port: port}, nil
}

// splitHostPort separa el host y el puerto; port es 0 si no viene.
func splitHostPort(s string) (host string, port uint16, err error) {
	portText := ""
	switch {
	case strings.HasPrefix(s, "["):
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return "", 0, fmt.Errorf("a %q le falta el ]", s)
		}
		host = s[1:end]
		addr, perr := netip.ParseAddr(host)
		if perr != nil || !addr.Is6() || addr.Zone() != "" {
			return "", 0, fmt.Errorf("%q no es una IPv6", host)
		}
		switch rest := s[end+1:]; {
		case rest == "":
			return host, 0, nil
		case strings.HasPrefix(rest, ":"):
			portText = rest[1:]
		default:
			return "", 0, fmt.Errorf("host %q inválido", s)
		}
	case strings.Count(s, ":") > 1:
		addr, perr := netip.ParseAddr(s)
		if perr != nil || addr.Zone() != "" {
			return "", 0, fmt.Errorf("host %q inválido: una IPv6 con puerto va entre corchetes", s)
		}
		return s, 0, nil
	default:
		var found bool
		if host, portText, found = strings.Cut(s, ":"); !found {
			portText = ""
		} else if portText == "" {
			return "", 0, fmt.Errorf("a %q le falta el puerto", s)
		}
		if !hostName.MatchString(host) {
			return "", 0, fmt.Errorf("host %q inválido", host)
		}
		if _, perr := netip.ParseAddr(host); perr != nil && numericHost.MatchString(host) {
			return "", 0, fmt.Errorf("host %q inválido: escribe la IPv4 completa, como 127.0.0.1", host)
		}
		if portText == "" {
			return host, 0, nil
		}
	}
	port, err = ParsePortNumber(portText)
	return host, port, err
}

// TunnelSpec es un túnel como lo escribe el usuario en un comando o en un
// formulario. Un texto vacío no se declara.
type TunnelSpec struct {
	Port       string
	Via        string
	To         string
	Command    []string
	Production bool
}

// TunnelFieldError es un valor inválido de un túnel. Field es name, port, via,
// to, command, o vacío si es del conjunto.
type TunnelFieldError struct {
	Field string
	Err   error
}

func (e *TunnelFieldError) Error() string { return e.Err.Error() }
func (e *TunnelFieldError) Unwrap() error { return e.Err }

// ParseTunnel convierte lo que escribió el usuario; un error es un
// *TunnelFieldError.
func ParseTunnel(name string, s TunnelSpec) (Tunnel, error) {
	raw := rawTunnel{Production: s.Production, Command: s.Command}
	if _, err := ParseID(name); err != nil {
		return Tunnel{}, &TunnelFieldError{"name", fmt.Errorf("nombre de túnel inválido: %w", err)}
	}
	if s.Port != "" {
		port, err := ParsePortNumber(s.Port)
		if err != nil {
			return Tunnel{}, &TunnelFieldError{"port", err}
		}
		n := int64(port)
		raw.Port = &n
	}
	if s.Via != "" {
		raw.Via = &s.Via
	}
	if s.To != "" {
		raw.To = &s.To
	}
	t, errs := parseTunnel(name, raw)
	if len(errs) > 0 {
		return Tunnel{}, &TunnelFieldError{errs[0].field, errs[0].err}
	}
	return t, nil
}

// raw es t como se escribe en tunnels.toml.
func (t Tunnel) raw() rawTunnel {
	port := int64(t.port)
	r := rawTunnel{Port: &port, Command: t.Command(), Production: t.production}
	if via, _, ok := t.Via(); ok {
		s := via.source()
		r.Via = &s
	}
	if t.to.host != "" {
		s := t.to.HostPort()
		r.To = &s
	}
	return r
}

// source es el bastión como se escribe: sin el puerto por defecto.
func (e Endpoint) source() string {
	if e.port != 22 {
		return e.String()
	}
	return strings.TrimSuffix(e.String(), ":22")
}

// Spec es t como se escribe, para editarlo.
func (t Tunnel) Spec() TunnelSpec {
	r := t.raw()
	s := TunnelSpec{Port: strconv.Itoa(int(t.port)), Command: r.Command, Production: r.Production}
	if r.Via != nil {
		s.Via = *r.Via
	}
	if r.To != nil {
		s.To = *r.To
	}
	return s
}

// EditProjectTunnelTOML pone t como la tabla [tunnels.<name>] de un
// tunnels.toml válido, en su lugar si ya está, o la quita si t es nil. Se
// pierden los comentarios de esa tabla; el resto queda igual. Relee el
// resultado: si no declara lo pedido, o cambió otra cosa (por ejemplo, porque
// el túnel estaba escrito en una línea), devuelve ErrEntityEditUnsupported.
func EditProjectTunnelTOML(existing []byte, name ID, t *Tunnel) ([]byte, error) {
	read := func(data []byte) (map[string]rawTunnel, error) {
		var file rawTunnelsFile
		if err := toml.Unmarshal(data, &file); err != nil {
			return nil, err
		}
		if file.Tunnels == nil {
			file.Tunnels = map[string]rawTunnel{}
		}
		return file.Tunnels, nil
	}
	want, err := read(existing)
	if err != nil {
		return nil, err
	}
	key := name.String()
	var table []string
	if t == nil {
		delete(want, key)
	} else {
		r := t.raw()
		want[key] = r
		table = append(table, "[tunnels."+key+"]", fmt.Sprintf("port = %d", *r.Port))
		if r.Via != nil {
			table = append(table, "via = "+config.QuoteTOMLString(*r.Via))
		}
		if r.To != nil {
			table = append(table, "to = "+config.QuoteTOMLString(*r.To))
		}
		if len(r.Command) > 0 {
			args := make([]string, len(r.Command))
			for i, a := range r.Command {
				args[i] = config.QuoteTOMLString(a)
			}
			table = append(table, "command = ["+strings.Join(args, ", ")+"]")
		}
		if r.Production {
			table = append(table, "production = true")
		}
	}
	lines := config.SplitLines(existing)
	start, end := findTable(lines, "tunnels", key)
	switch {
	case start >= 0 && t == nil:
		lines = deleteTable(lines, start, end)
	case start >= 0:
		_, eol := cutEOL(lines[start])
		if eol == "" {
			eol = "\n"
		}
		lines = slices.Replace(lines, start, end, withEOL(table, eol)...)
	case t != nil:
		lines = appendTable(lines, table)
	}
	out := []byte(strings.Join(lines, ""))
	if got, err := read(out); err != nil || !reflect.DeepEqual(got, want) {
		return nil, ErrEntityEditUnsupported
	}
	return out, nil
}
