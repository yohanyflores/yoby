package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// El formulario de un túnel (ADR-0050), el mismo en el control y en
// administrar: guarda como `yoby project tunnel`, para todos los workspaces
// del proyecto.

const (
	formTunnel = "tunnel"

	// Los tipos de túnel, como los dice el formulario.
	tunnelToService = "un servicio del proyecto"
	tunnelDirect    = "otro destino"
	tunnelBastion   = "por un bastión"
	tunnelCommand   = "un comando propio"
)

var tunnelKinds = []string{tunnelToService, tunnelDirect, tunnelBastion, tunnelCommand}

// tunnelForm es lo propio del formulario de un túnel.
type tunnelForm struct {
	project string
	res     commands.ProjectTunnelsResult
	// all son todos los campos, también los de los otros tipos: cambiar de
	// tipo no pierde lo escrito.
	all []*formField
	// servicePort da el puerto de un servicio, si quien abre el formulario lo
	// conoce; suggested es el último que se sugirió, y suggestedFor, para cuál.
	servicePort             func(name string) (uint16, bool)
	suggested, suggestedFor string
	// saved sigue al guardar.
	saved func(m *model, res commands.ProjectTunnelResult) tea.Cmd
}

type (
	tunnelFormMsg struct {
		seq uint64
		res commands.ProjectTunnelsResult
		err error
	}
	tunnelSavedMsg struct {
		seq uint64
		res commands.ProjectTunnelResult
		err error
	}
)

// openTunnelForm abre el formulario de un túnel nuevo de project, o el de
// name para editarlo. Sobre el control no toca la ficha que tiene adentro.
func (m *model) openTunnelForm(project, name string, saved func(m *model, res commands.ProjectTunnelResult) tea.Cmd) tea.Cmd {
	m.seq++
	f := &form{kind: formTunnel, edit: name, seq: m.seq, tunnel: &tunnelForm{project: project, servicePort: m.servicePort, saved: saved}}
	m.form, m.mode = f, modeForm
	seq, ctx, cmds := f.seq, m.ctx, m.cmds
	return m.background(func() tea.Msg {
		res, err := cmds.ProjectTunnels(ctx, project)
		return tunnelFormMsg{seq: seq, res: res, err: err}
	})
}

func (m *model) tunnelFormLoaded(msg tunnelFormMsg) tea.Cmd {
	f := m.form
	if f == nil || f.kind != formTunnel || msg.seq != f.seq {
		return nil
	}
	if msg.err != nil {
		f.err = "No se pudieron leer los túneles: " + m.tunnelError(msg.err, "yoby catalog validate")
		return nil
	}
	var cur *commands.ProjectTunnelInfo
	if f.edit != "" {
		i := slices.IndexFunc(msg.res.Tunnels, func(t commands.ProjectTunnelInfo) bool { return t.Name == f.edit })
		if i < 0 {
			f.err = "El proyecto " + f.tunnel.project + " ya no declara " + f.edit + "."
			return nil
		}
		cur = &msg.res.Tunnels[i]
	}
	f.loaded, f.tunnel.res = true, msg.res
	f.tunnel.build(cur)
	f.tunnelFields()
	f.first()
	return nil
}

// build arma todos los campos, con los valores de cur si se edita uno.
func (t *tunnelForm) build(cur *commands.ProjectTunnelInfo) {
	services := t.res.Services
	name := &formField{key: "nombre", label: "nombre", kind: fieldText, hint: "minúsculas, números y guiones"}
	port := &formField{key: "puerto", label: "puerto", kind: fieldText, hint: "el que usa la aplicación, como 15432"}
	kind := &formField{key: "tipo", label: "lleva a", kind: fieldChoice, opts: tunnelKinds, value: tunnelToService}
	service := &formField{key: "servicio", label: "servicio", kind: fieldChoice, opts: services}
	servicePort := &formField{key: "puerto-servicio", label: "su puerto", kind: fieldText, hint: "en el que escucha el servicio"}
	to := &formField{key: "destino", label: "destino", kind: fieldText, hint: "servidor:puerto"}
	via := &formField{key: "bastión", label: "bastión", kind: fieldText, hint: "usuario@servidor, o usuario@servidor:puerto"}
	command := &formField{key: "comando", label: "comando", kind: fieldText, hint: "con sus argumentos",
		note: "Tiene que escuchar en el puerto y seguir corriendo. No pasa por un shell."}
	prod := &formField{key: "producción", label: "producción", kind: fieldChoice, opts: []string{"no", "sí"}, value: "no",
		note: "Al abrirlo pide confirmación, y mientras está abierto se señala en rojo."}
	if len(services) == 0 {
		service.fixed = true
		service.block = "El proyecto " + t.project + " no declara servicios: se agregan con yoby project edit-services " + t.project + "."
		kind.value = tunnelBastion
	} else {
		service.value = services[0]
	}
	if cur != nil {
		name.value, name.fixed = cur.Name, true
		port.value = strconv.Itoa(int(cur.Port))
		if cur.Production {
			prod.value = "sí"
		}
		host, p, _ := cutLast(cur.To, ":")
		switch {
		case len(cur.Command) > 0:
			kind.value, command.value = tunnelCommand, cur.CommandLine
		case cur.Via != "":
			kind.value, via.value, to.value = tunnelBastion, cur.Via, cur.To
		case slices.Contains(services, host):
			kind.value, service.value, servicePort.value = tunnelToService, host, p
		default:
			kind.value, to.value = tunnelDirect, cur.To
		}
	}
	t.all = []*formField{name, port, kind, service, servicePort, via, to, command, prod}
}

// cutLast parte s en el último sep.
func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// tunnelFields deja a la vista los campos del tipo elegido, sin mover el
// cursor de su campo, y dice con quién se comparte el puerto.
func (f *form) tunnelFields() {
	if f.kind != formTunnel || !f.loaded {
		return
	}
	cur := f.current()
	var kind string
	for _, x := range f.tunnel.all {
		if x.key == "tipo" {
			kind = x.value
		}
	}
	show := map[string][]string{
		tunnelToService: {"servicio", "puerto-servicio"},
		tunnelDirect:    {"destino"},
		tunnelBastion:   {"bastión", "destino"},
		tunnelCommand:   {"comando"},
	}[kind]
	f.fields = nil
	for _, x := range f.tunnel.all {
		if slices.Contains([]string{"nombre", "puerto", "tipo", "producción"}, x.key) || slices.Contains(show, x.key) {
			f.fields = append(f.fields, x)
		}
	}
	if i := slices.Index(f.fields, cur); i >= 0 && cur != nil {
		f.at = i
	}
	f.suggestServicePort()
	port := f.field("puerto")
	port.note = ""
	var same []string
	for _, t := range f.tunnel.res.Tunnels {
		if t.Name != f.edit && strconv.Itoa(int(t.Port)) == f.get("puerto") {
			same = append(same, t.Name)
		}
	}
	if len(same) > 0 {
		port.note = "También lo usa " + strings.Join(same, ", ") + ": son alternativas, y abrir una cierra la otra."
	}
}

// suggestServicePort pone el puerto del servicio elegido, si se conoce y el
// usuario no escribió otro. Solo al elegir el servicio: borrarlo no lo repone.
func (f *form) suggestServicePort() {
	t, port, service := f.tunnel, f.field("puerto-servicio"), f.get("servicio")
	if port == nil || t.servicePort == nil || service == t.suggestedFor {
		return
	}
	t.suggestedFor = service
	if port.value != "" && port.value != t.suggested {
		return
	}
	t.suggested = ""
	if n, ok := t.servicePort(service); ok {
		t.suggested = strconv.Itoa(int(n))
	}
	port.value, port.back = t.suggested, 0
}

// acceptTunnelForm guarda el túnel: lo valida el comando, que falla sin
// escribir nada.
func (m *model) acceptTunnelForm(f *form) tea.Cmd {
	for i, x := range f.fields {
		if x.block != "" {
			f.at = i
			return nil
		}
	}
	port, production, none := f.get("puerto"), f.get("producción") == "sí", ""
	opts := commands.ProjectTunnelOptions{Project: f.tunnel.project, Name: f.get("nombre"), Create: f.edit == "", Port: &port, Production: &production}
	switch f.get("tipo") {
	case tunnelCommand:
		line := f.get("comando")
		opts.CommandLine = &line
	case tunnelToService:
		to := f.get("servicio") + ":" + f.get("puerto-servicio")
		opts.To, opts.Via = &to, &none
	default:
		to, via := f.get("destino"), f.get("bastión")
		if f.get("tipo") == tunnelDirect {
			via = none
		} else if via == "" {
			// Sin bastión sería un túnel directo, y no es lo que se eligió.
			f.fail("bastión", "Hace falta el bastión, como usuario@servidor.")
			return nil
		}
		if to == "" {
			f.fail("destino", "Hace falta el destino, como servidor:puerto.")
			return nil
		}
		opts.To, opts.Via = &to, &via
	}
	m.seq++
	f.seq, f.busy = m.seq, true
	m.admOps++
	seq, ctx, cmds := f.seq, m.ctx, m.cmds
	return m.background(func() tea.Msg {
		res, err := cmds.ProjectTunnel(ctx, opts)
		return tunnelSavedMsg{seq: seq, res: res, err: err}
	})
}

// fail deja un error en su campo, que queda elegido; sin campo, abajo.
func (f *form) fail(key, text string) {
	if x := f.field(key); x != nil {
		x.err = text
		f.at = slices.Index(f.fields, x)
		return
	}
	f.err = text
}

func (m *model) tunnelSaved(msg tunnelSavedMsg) tea.Cmd {
	m.admOps--
	f := m.form
	if f == nil || msg.seq != f.seq {
		return nil
	}
	f.busy = false
	if msg.err != nil {
		m.tunnelFormError(f, msg.err)
		return nil
	}
	m.form = nil
	m.mode = m.home()
	return f.tunnel.saved(m, msg.res)
}

// tunnelFormError deja el error del comando en su campo, con el motivo solo.
func (m *model) tunnelFormError(f *form, err error) {
	if e, ok := commands.AsError(err); ok && e.Code == "tunnel.invalid" {
		if d, ok := e.Details.(map[string]string); ok {
			key := map[string]string{"name": "nombre", "port": "puerto", "via": "bastión", "to": "destino", "command": "comando"}[d["field"]]
			if key == "destino" && f.get("tipo") == tunnelToService {
				key = "puerto-servicio"
			}
			if f.field(key) != nil {
				f.fail(key, d["reason"])
				return
			}
		}
	}
	f.err = m.tunnelError(err, "yoby project tunnel "+f.tunnel.project)
}

// tunnelError es el texto de un error al leer o guardar los túneles; lo que
// nombra algo oculto pasa por el filtro.
func (m *model) tunnelError(err error, cli string) string {
	code, text, catalog := errorCode(err), errorText(err), false
	if e, ok := commands.AsError(err); ok {
		catalog = catalogError(e)
	}
	if catalog {
		cli = "yoby catalog validate"
	}
	return m.adminPrivate(text, code, catalog, cli)
}

// tunnelFormHead dice para quién vale lo que se guarda.
func tunnelFormHead(f *form, iw int) []string {
	text := "Vale para todos los workspaces de " + f.tunnel.project
	if ws := f.tunnel.res.Workspaces; len(ws) > 0 {
		text += ": " + strings.Join(ws, ", ")
	}
	out := []string{""}
	for _, l := range wrap(text+".", iw) {
		out = append(out, sSub.Render(l))
	}
	return out
}
