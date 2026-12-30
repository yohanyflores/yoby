package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// El compose final, en la sección `servicios` del control: lo que da `yoby
// service config`, para leerlo.

type ctlComposeMsg struct {
	seq uint64
	res commands.ServiceConfigResult
	err error
}

// ctlCompose son los archivos de compose a la vista.
type ctlCompose struct {
	read ctlRead[commands.ServiceConfigResult]
	// top es la primera fila a la vista, y maxTop, la última posible, que fija
	// la vista.
	top, maxTop int
}

// composeRead lee los archivos: al abrirlos y con `r`, nunca solo.
func (c *controlModel) composeRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	if c.compose != nil {
		c.compose.read.seq, c.compose.read.loading = seq, true
	}
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.ServiceConfig(ctx, ws)
		return ctlComposeMsg{seq: seq, res: res, err: err}
	}
}

func (c *controlModel) composeListed(msg ctlComposeMsg) {
	if c.compose == nil || !store(&c.compose.read, msg.seq, msg.res, msg.err) {
		return
	}
	c.readFailed(secServices, c.compose.read.err, "leer el compose", c.composeRead)
}

// keyCompose son las teclas de los archivos a la vista; handled es false en
// las que son del control.
func (c *controlModel) keyCompose(s string) (cmd tea.Cmd, handled bool) {
	v := c.compose
	page := max(1, c.in.height-ctlHead-2)
	switch s {
	case "esc", "c":
		c.compose = nil
	case "up", "k":
		v.top--
	case "down", "j":
		v.top++
	case "pgup":
		v.top -= page
	case "pgdown":
		v.top += page
	case "home":
		v.top = 0
	case "end":
		v.top = v.maxTop
	case "r":
		if !v.read.loading {
			cmd = c.background(c.composeRead())
		}
	case "y":
		// Lo mismo que da el comando: YAML, con lo demás en comentarios.
		if v.read.loaded {
			cmd = c.copyView("el compose de "+c.ws, v.read.res.Text()+"\n")
		}
	case "enter", "m", "space", "f", "s", "v", "R", "e", "p", "o":
	default:
		return nil, false
	}
	v.top = min(max(0, v.top), v.maxTop)
	return cmd, true
}

// composeLines son los archivos, uno debajo de otro, en room filas.
func (c *controlModel) composeLines(w, room int) []bline {
	v := c.compose
	if state := readState(v.read, "No se pudo armar el compose: ", "yoby service config "+c.ws, c, w); state != nil {
		return state
	}
	res := v.read.res
	var out []bline
	for _, warning := range res.Warnings {
		out = append(out, wrapped(sWarn, "Aviso: "+warning, w)...)
	}
	for _, f := range res.Files {
		if len(out) > 0 {
			out = append(out, plain(sText, ""))
		}
		out = append(out, bline{row: -1, segs: []seg{{f.Name, sTitle}, {"  " + f.About, sMuted}}})
		for _, l := range hardWrap(commands.DisplayText(f.Path), w) {
			out = append(out, plain(sMuted, l))
		}
		for _, line := range strings.Split(strings.TrimRight(commands.DisplayLines(f.YAML), "\n"), "\n") {
			for _, part := range hardWrap(line, w) {
				out = append(out, plain(sText, part))
			}
		}
	}
	v.maxTop = max(0, len(out)-room)
	v.top = min(v.top, v.maxTop)
	return out[v.top:min(len(out), v.top+room)]
}
