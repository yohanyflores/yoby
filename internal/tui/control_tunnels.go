package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La sección `túneles` del control (ADR-0050): lo que da `yoby tunnel list`,
// sus acciones, la señal de producción y volver a abrir los que estaban
// abiertos cuando el contenedor arrancó otra vez.

// Mensajes de la sección túneles.
type (
	ctlTunnelsMsg struct {
		seq uint64
		res commands.TunnelListResult
		err error
	}
	// ctlPaintedMsg es que terminó de pintar los tabs, o de devolverles su
	// color.
	ctlPaintedMsg struct {
		red bool
		err error
	}
	// ctlReopenedMsg es que volvió a abrir los de un arranque; done son los
	// que se intentaron, y later, que a los demás todavía no se podía.
	ctlReopenedMsg struct {
		boot   string
		names  []string
		done   []string
		notice []note
		later  bool
	}
)

func (c *controlModel) readTunnels() tea.Cmd {
	if c.tuns.loading || c.in.cmds.TunnelList == nil {
		return nil
	}
	return c.background(c.tunnelsRead())
}

func (c *controlModel) tunnelsRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	c.tuns.seq, c.tuns.loading = seq, true
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.TunnelList(ctx, ws)
		return ctlTunnelsMsg{seq: seq, res: res, err: err}
	}
}

// tunnelsListed aplica una consulta: la señal de los tabs y los que hay que
// volver a abrir. Una que falla deja la señal como estaba.
func (c *controlModel) tunnelsListed(msg ctlTunnelsMsg) tea.Cmd {
	// El elegido sigue siendo el mismo aunque cambie de fila.
	pick := c.selectTun
	if i := c.rows[secTunnels]; pick == "" && i >= 0 && i < c.rowCount(secTunnels) {
		pick = c.tuns.res.Tunnels[i].Name
	}
	if !store(&c.tuns, msg.seq, msg.res, msg.err) {
		return nil
	}
	if msg.err == nil {
		if i := slices.IndexFunc(c.tuns.res.Tunnels, func(t commands.TunnelInfo) bool { return t.Name == pick }); i >= 0 {
			c.rows[secTunnels] = i
		}
		c.selectTun = ""
	}
	c.clampRow(secTunnels)
	c.readFailed(secTunnels, c.tuns.err, "consultar los túneles", c.tunnelsRead)
	if msg.err != nil {
		return nil
	}
	return tea.Batch(c.paintTabs(), c.reopenTunnels(), c.followPorts())
}

// production son los túneles de producción abiertos, según la última consulta
// que respondió: si las siguientes fallan, la señal sigue.
func (c *controlModel) production() []string {
	var out []string
	for _, t := range c.tuns.res.Tunnels {
		if t.Production && t.Live() {
			out = append(out, t.Name)
		}
	}
	return out
}

// paintTabs pinta los tabs de rojo en cada consulta con uno de producción
// abierto, para alcanzar a los nuevos, y les devuelve su color cuando ya no
// hay. La primera vez los devuelve siempre: un control que murió de golpe
// pudo dejarlos en rojo.
func (c *controlModel) paintTabs() tea.Cmd {
	red := len(c.production()) > 0
	if c.painting || c.in.cmds.TabColor == nil || !red && !c.painted {
		return nil
	}
	c.painting = true
	if red {
		c.painted = true
	}
	ws, cmds := c.ws, c.in.cmds
	return c.background(func(ctx context.Context) tea.Msg {
		return ctlPaintedMsg{red: red, err: cmds.TabColor(ctx, ws, red)}
	})
}

// reopenTunnels vuelve a abrir, una sola vez por arranque del contenedor, los
// que estaban abiertos y no son de producción; los de producción los ofrece.
func (c *controlModel) reopenTunnels() tea.Cmd {
	res := c.tuns.res
	if !res.Running || res.Boot == "" || res.Boot == c.reopened || c.reopening {
		return nil
	}
	var names, production []string
	for _, t := range res.Tunnels {
		switch {
		case t.State != "reopen" || !t.Declared:
		case t.Production:
			production = append(production, t.Name)
		case c.busy[tunnelKey(t.Name)] == "" && !c.tried[res.Boot+" "+t.Name]:
			names = append(names, t.Name)
		}
	}
	if len(names) == 0 && len(production) == 0 {
		return nil
	}
	var offer []note
	if len(production) > 0 {
		verb := " estaba abierto"
		if len(production) > 1 {
			verb = " estaban abiertos"
		}
		offer = []note{{st: sDanger, text: "Producción: " + strings.Join(production, ", ") + verb + ", y no se abre solo: elígelo aquí y ⏎ lo abre, con su confirmación."}}
	}
	c.reopening = true
	for _, n := range names {
		c.busy[tunnelKey(n)] = "volviendo a abrir"
	}
	in, ws, cmds, boot := c.in, c.ws, c.in.cmds, res.Boot
	return c.background(func(ctx context.Context) tea.Msg {
		msg := ctlReopenedMsg{boot: boot, names: names}
		var opened, waiting []string
		for _, n := range names {
			res, err := cmds.TunnelUp(ctx, commands.TunnelOptions{Workspace: ws, Tunnel: n, JSON: true, Reopen: true, Attended: true})
			switch errorCode(err) {
			case "tunnel.no_session", "workspace.busy", "workspace.not_running", "target.ssh_failed":
				// La sesión todavía no tiene una terminal, el workspace está
				// ocupado o arrancando, o se cortó la conexión: este y los que
				// siguen se intentan en la próxima consulta.
				msg.later = true
			case "":
				if err == nil {
					// Cancelado: para su puerto el usuario ya eligió otro.
					switch {
					case res.Action == commands.TunnelDidCancel:
					case res.Waiting:
						waiting = append(waiting, n)
					default:
						opened = append(opened, n)
					}
					break
				}
				fallthrough
			default:
				msg.notice = append(msg.notice, errNote(err))
			}
			if msg.later {
				break
			}
			msg.done = append(msg.done, n)
		}
		if len(opened) > 0 {
			msg.notice = append([]note{{st: sOK, text: "Vueltos a abrir, como antes de que el contenedor se detuviera: " + strings.Join(opened, ", ") + "."}}, msg.notice...)
		}
		for _, n := range waiting {
			msg.notice = append(msg.notice, note{st: sWarn, text: n + " " + commands.TunnelWaitingNotice + ", en la pestaña túneles."})
		}
		if !msg.later {
			msg.notice = append(msg.notice, offer...)
		}
		if len(msg.notice) == 0 {
			return msg
		}
		// El usuario puede estar en otro tab, o en otra sección.
		in.desktop(ctx, msg.notice)
		return msg
	})
}

func (c *controlModel) tunnelsReopened(msg ctlReopenedMsg) tea.Cmd {
	c.reopening = false
	for _, n := range msg.names {
		delete(c.busy, tunnelKey(n))
	}
	for _, n := range msg.done {
		c.tried[msg.boot+" "+n] = true
	}
	if len(msg.notice) > 0 {
		c.notice[secTunnels] = msg.notice
	}
	if msg.later && len(msg.done) == 0 {
		return nil
	}
	if !msg.later {
		c.reopened = msg.boot
	}
	return c.readTunnels()
}

// selectedTunnel es el túnel elegido, o nil.
func (c *controlModel) selectedTunnel() *commands.TunnelInfo {
	i := c.rows[secTunnels]
	if c.sec != secTunnels || i < 0 || i >= c.rowCount(secTunnels) {
		return nil
	}
	return &c.tuns.res.Tunnels[i]
}

func tunnelKey(name string) string { return "tun:" + name }

// tunnelActions son las acciones del túnel elegido, con su nombre.
func (c *controlModel) tunnelActions() []menuItem {
	if c.sec != secTunnels || c.tuns.err != nil || !c.tuns.loaded {
		return nil
	}
	add := menuItem{id: "tun:new:", key: "n", name: "nuevo túnel"}
	t := c.selectedTunnel()
	if t == nil || c.busy[tunnelKey(t.Name)] != "" {
		return []menuItem{add}
	}
	out := append(c.tunnelRunActions(*t), add)
	if t.Declared {
		out = append(out, menuItem{id: "tun:edit:" + t.Name, key: "e", name: "editar " + t.Name},
			menuItem{id: "tun:delete:" + t.Name, key: "x", name: "borrar " + t.Name + " del proyecto"})
	}
	return out
}

// tunnelRunActions son las que lo abren, lo cierran o llevan a él.
func (c *controlModel) tunnelRunActions(t commands.TunnelInfo) []menuItem {
	id := func(action string) string { return "tun:" + action + ":" + t.Name }
	switch {
	case t.Live():
		out := []menuItem{{id: id("focus"), key: "enter", name: "ir al panel de " + t.Name}, {id: id("down"), key: "d", name: "cerrar " + t.Name}}
		if c.forwardAt(t.Port) == nil {
			out = append(out, menuItem{id: id("forward"), key: "f", name: fmt.Sprintf("reenviar el %d a este host", t.Port)})
		}
		return out
	case t.State == "reopen":
		var out []menuItem
		if t.Declared {
			out = append(out, menuItem{id: id("up"), key: "enter", name: "volver a abrir " + t.Name})
		}
		return append(out, menuItem{id: id("down"), key: "d", name: "no volver a abrir " + t.Name})
	}
	return []menuItem{{id: id("up"), key: "enter", name: "abrir " + t.Name}}
}

// doTunnel hace la acción id, `tun:<acción>:<túnel>`.
func (c *controlModel) doTunnel(id string) tea.Cmd {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return nil
	}
	name := parts[2]
	if parts[1] == "new" {
		return c.editTunnel("")
	}
	var t *commands.TunnelInfo
	for i := range c.tuns.res.Tunnels {
		if c.tuns.res.Tunnels[i].Name == name {
			t = &c.tuns.res.Tunnels[i]
		}
	}
	if t == nil {
		c.notice[secTunnels] = []note{{st: sSub, text: name + " ya no está en la lista."}}
		return nil
	}
	if c.busy[tunnelKey(name)] != "" {
		return nil
	}
	opts := commands.TunnelOptions{Workspace: c.ws, Tunnel: name, JSON: true}
	cmds := c.in.cmds
	switch parts[1] {
	case "up":
		if c.stopped(secTunnels) {
			return nil
		}
		if t.Production {
			shown := *t
			intro := []string{fmt.Sprintf("%s lleva 127.0.0.1:%d de %s a producción:", name, t.Port, c.ws), "  " + commands.DisplayText(t.Destination)}
			if other := c.tuns.res.Replaces(name); other != "" {
				intro = append(intro, "Reemplaza a "+other+", que se cierra.")
			}
			c.dlg = &ctlDialog{purpose: "production", title: "abrir " + name + ", de producción", item: name, danger: true, tunnel: &shown,
				intro: append(intro, "", commands.TunnelProductionNotice, "", "⏎ lo abre; esc no abre nada.")}
			return nil
		}
		return c.runTunnel(opts, "abriendo", "abrir "+name, cmds.TunnelUp)
	case "down":
		return c.runTunnel(opts, "cerrando", "cerrar "+name, cmds.TunnelDown)
	case "focus":
		return c.runTunnel(opts, "yendo a su panel", "ir al panel de "+name, cmds.TunnelFocus)
	case "forward":
		return c.forwardTunnel(*t)
	case "edit":
		return c.editTunnel(name)
	case "delete":
		project := c.tuns.res.Project
		intro := []string{"¿Borrar " + name + " de " + project + "?", "", "Deja de estar en todos los workspaces del proyecto."}
		if t.Live() {
			intro = append(intro, "Aquí está abierto, y sigue así hasta que lo cierres con d.")
		} else {
			intro = append(intro, "Si está abierto en otro, sigue así hasta que lo cierres.")
		}
		c.dlg = &ctlDialog{purpose: "tunnel-delete", title: "borrar un túnel", item: name, intro: append(intro, "", "⏎ lo borra; esc no borra nada.")}
	}
	return nil
}

// editTunnel abre el formulario de un túnel nuevo, o el de name.
func (c *controlModel) editTunnel(name string) tea.Cmd {
	c.notice[secTunnels] = nil
	return c.in.openTunnelForm(c.tuns.res.Project, name, func(_ *model, res commands.ProjectTunnelResult) tea.Cmd {
		c.notice[secTunnels], c.selectTun = []note{{st: sOK, text: res.Text()}}, res.Name
		return c.reload(secTunnels)
	})
}

// deleteTunnel quita el túnel del proyecto; el que está abierto sigue.
func (c *controlModel) deleteTunnel(name string) tea.Cmd {
	cmds, project := c.in.cmds, c.tuns.res.Project
	return c.actItem(secTunnels, tunnelKey(name), "borrando", "borrar "+name, func(ctx context.Context) ctlDoneMsg {
		res, err := cmds.ProjectTunnel(ctx, commands.ProjectTunnelOptions{Project: project, Name: name, Delete: true})
		if err != nil {
			return ctlDoneMsg{notice: []note{errNote(err)}, reload: []ctlSection{secTunnels}, err: err}
		}
		return ctlDoneMsg{notice: textNotes(res.Text()), reload: []ctlSection{secTunnels}}
	})
}

func (c *controlModel) runTunnel(opts commands.TunnelOptions, doing, what string, do func(context.Context, commands.TunnelOptions) (commands.TunnelResult, error)) tea.Cmd {
	opts.Attended = true
	return c.actItem(secTunnels, tunnelKey(opts.Tunnel), doing, what, func(ctx context.Context) ctlDoneMsg {
		res, err := do(ctx, opts)
		if err != nil {
			return ctlDoneMsg{notice: []note{errNote(err)}, reload: []ctlSection{secTunnels}, err: err}
		}
		notes := textNotes(res.Text())
		if res.State == "retrying" || res.State == "connecting" {
			notes[0].st = sWarn
		}
		return ctlDoneMsg{notice: notes, reload: []ctlSection{secTunnels}}
	})
}

func tunnelDot(t commands.TunnelInfo) seg {
	switch t.State {
	case "open":
		return seg{"● ", sOK}
	case "connecting":
		return seg{"◐ ", sInfo}
	case "retrying":
		return seg{"◐ ", sWarn}
	case "reopen":
		return seg{"◌ ", sWarn}
	}
	return seg{"○ ", sMuted}
}

func (c *controlModel) tunnelLines(w int) []bline {
	res := c.tuns.res
	if out := readState(c.tuns, "No se pudieron leer los túneles: ", "yoby tunnel list "+c.ws, c, w); out != nil {
		return out
	}
	if len(res.Tunnels) == 0 {
		return wrapped(sSub, "El proyecto "+res.Project+" no declara túneles: n crea uno, o edítalos con yoby project edit-tunnels "+res.Project+".", w)
	}
	var out []bline
	for i, t := range res.Tunnels {
		// Los que comparten un puerto son un grupo (docs/ESTILO-TUI.md): el
		// puerto lo dice su título, y no cada fila.
		first := i == 0 || res.Tunnels[i-1].Port != t.Port
		last := i == len(res.Tunnels)-1 || res.Tunnels[i+1].Port != t.Port
		group := !first || !last
		if group && first {
			out = append(out, c.portTitle(t.Port))
		}
		branch, below, address := "", "", fmt.Sprintf(" 127.0.0.1:%-6d", t.Port)
		if group {
			branch, below, address = groupItem, groupBelow, " "
			if last {
				branch, below = groupLast, groupBelowLast
			}
		}
		dot := tunnelDot(t)
		state := seg{t.StateText(), dot.st}
		if doing := c.busy[tunnelKey(t.Name)]; doing != "" {
			state = seg{doing + "…", sInfo}
		}
		segs := []seg{{branch, sMuted}, dot, {col(t.Name, 18-lipgloss.Width(branch)), sBold}, {address, sSub}, state}
		if t.Production {
			segs = append(segs, seg{" · producción", sDanger})
		}
		if fwd := c.forwardAt(t.Port); fwd != nil && t.Live() {
			segs = append(segs, seg{fmt.Sprintf(" · en este host, 127.0.0.1:%d", fwd.Local), sInfo})
		}
		out = append(out, bline{row: i, head: true, segs: segs})
		if t.Waiting && c.busy[tunnelKey(t.Name)] == "" {
			for _, l := range wrap(commands.TunnelWaitingNotice+"; ⏎ va a él", max(1, w-4-lipgloss.Width(below))) {
				out = append(out, bline{row: i, segs: []seg{{below, sMuted}, {"    " + l, sWarn}}})
			}
		}
		about := strings.Join(append([]string{commands.DisplayText(t.Destination)}, t.Notes()...), " · ")
		for _, l := range hardWrap(about, max(1, w-4-lipgloss.Width(below))) {
			out = append(out, bline{row: i, segs: []seg{{below, sMuted}, {"    " + l, sMuted}}})
		}
	}
	return out
}

// portTitle es el título del grupo de los túneles que comparten port.
func (c *controlModel) portTitle(port uint16) bline {
	n := 0
	for _, t := range c.tuns.res.Tunnels {
		if t.Port == port {
			n++
		}
	}
	return bline{row: -1, segs: []seg{{fmt.Sprintf("puerto %d", port), sTitle}, {fmt.Sprintf("  %d destinos, uno a la vez", n), sMuted}}}
}

func (c *controlModel) tunnelHints() [][2]string {
	return actionHints(c.tunnelActions(), map[string]string{"up": "abrir", "focus": "ir al panel", "down": "cerrar", "forward": "reenviar", "new": "nuevo"})
}
