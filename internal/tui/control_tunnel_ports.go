package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Adónde lleva cada puerto reenviado al host cuando lo sirve un túnel
// (ADR-0050): un programa del host no puede saber que cambió de destino, así
// que lo dice una notificación.

// portTarget es el último túnel visto detrás de un puerto reenviado. gone
// dice que se cerró, y seguía siendo el último.
type portTarget struct {
	tunnel, destination string
	production          bool
	// local es el puerto de este host por el que se llega.
	local uint16
	gone  bool
}

// tunnelAt es el túnel abierto en ese puerto del contenedor, o nil. Tras una
// consulta que falla, el de la última que respondió.
func (c *controlModel) tunnelAt(port uint16) *commands.TunnelInfo {
	for i, t := range c.tuns.res.Tunnels {
		if t.Port == port && t.Live() {
			return &c.tuns.res.Tunnels[i]
		}
	}
	return nil
}

// tunnelPort dice si algún túnel usa ese puerto, abierto o no.
func (c *controlModel) tunnelPort(port uint16) bool {
	return slices.ContainsFunc(c.tuns.res.Tunnels, func(t commands.TunnelInfo) bool { return t.Port == port })
}

// forwardAt es el reenvío vivo de ese puerto a este host, o nil.
func (c *controlModel) forwardAt(port uint16) *commands.LiveForward {
	for _, p := range c.in.ficha.state(tabNetwork).ports.Ports {
		if p.Port == port {
			return p.Forward
		}
	}
	return nil
}

// followPorts compara el destino de cada puerto reenviado con el último que
// vio y notifica los que cambiaron. La primera vez solo toma nota, salvo de
// producción, igual que con un puerto que empieza a reenviarse.
func (c *controlModel) followPorts() tea.Cmd {
	net := c.in.ficha.state(tabNetwork)
	if !net.loaded || net.err != nil || !c.tuns.loaded || c.tuns.err != nil {
		return nil
	}
	seen := map[uint16]portTarget{}
	var notes []note
	critical := false
	for _, p := range net.ports.Ports {
		if p.Forward == nil {
			continue
		}
		last, known := c.targets[p.Port]
		t := c.tunnelAt(p.Port)
		if t == nil {
			last.gone = true
			seen[p.Port] = last
			continue
		}
		now := portTarget{tunnel: t.Name, destination: t.Destination, production: t.Production, local: p.Forward.Local}
		seen[p.Port] = now
		changed := known && (last.tunnel != now.tunnel || last.destination != now.destination)
		// Producción se dice también si empieza a serlo o si se llega por
		// otro puerto.
		if !changed && !(t.Production && (!known || last != now)) {
			continue
		}
		verb := "lleva a"
		if changed {
			verb = "ahora lleva a"
		}
		n := note{st: sInfo, text: fmt.Sprintf("127.0.0.1:%d %s %s: %s.", p.Forward.Local, verb, t.Name, commands.DisplayText(t.Destination))}
		if t.Production {
			critical = true
			n = note{st: sDanger, text: fmt.Sprintf("127.0.0.1:%d %s %s, de producción: %s.", p.Forward.Local, verb, t.Name, commands.DisplayText(t.Destination))}
		}
		notes = append(notes, n)
	}
	c.targets = seen
	if len(notes) == 0 {
		return nil
	}
	if !net.acting {
		net.notice = notes
	}
	notify, ws := c.in.cmds.Notify, c.ws
	if notify == nil {
		return nil
	}
	var lines []string
	for _, n := range notes {
		lines = append(lines, n.text)
	}
	return c.background(func(ctx context.Context) tea.Msg {
		_ = notify(ctx, ws, strings.Join(lines, "\n"), critical)
		return nil
	})
}

// forwardTunnel reenvía a este host el puerto del túnel, como `yoby forward
// --window`. Sigue vivo al cambiar de túnel, y lleva al que esté abierto.
func (c *controlModel) forwardTunnel(t commands.TunnelInfo) tea.Cmd {
	ws, cmds, port := c.ws, c.in.cmds, strconv.Itoa(int(t.Port))
	return c.actItem(secTunnels, tunnelKey(t.Name), "reenviando", "reenviar el "+port, func(ctx context.Context) ctlDoneMsg {
		res, err := cmds.ForwardWindow(ctx, commands.ForwardOptions{Workspace: ws, Ports: []string{port}})
		if err != nil {
			return ctlDoneMsg{notice: []note{errNote(err)}, err: err}
		}
		return ctlDoneMsg{notice: []note{forwardNote(t.Port, res)}, reload: []ctlSection{secPorts}}
	})
}
