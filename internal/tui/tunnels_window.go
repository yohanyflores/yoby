package tui

import (
	"fmt"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La ventana de los túneles de un proyecto, en administrar: la lista, y
// crear, editar y borrar. Abrirlos y cerrarlos es de cada workspace, en su
// control.

// tunnelsWindow es la ventana abierta.
type tunnelsWindow struct {
	project string
	seq     uint64
	loaded  bool
	res     commands.ProjectTunnelsResult
	err     string
	notice  note
	at      int
	// pick es el túnel que queda elegido al volver a leer.
	pick string
	// deleting es el que se confirma borrar, y busy, que se está borrando.
	deleting string
	busy     bool
}

type (
	tunnelsReadMsg struct {
		seq uint64
		res commands.ProjectTunnelsResult
		err error
	}
	tunnelGoneMsg struct {
		project string
		res     commands.ProjectTunnelResult
		err     error
	}
)

func (m *model) openTunnels(project string) tea.Cmd {
	m.tunnels = &tunnelsWindow{project: project}
	m.mode = m.home()
	return m.readProjectTunnels()
}

func (m *model) readProjectTunnels() tea.Cmd {
	t := m.tunnels
	m.seq++
	t.seq = m.seq
	seq, ctx, cmds, project := t.seq, m.ctx, m.cmds, t.project
	return m.background(func() tea.Msg {
		res, err := cmds.ProjectTunnels(ctx, project)
		return tunnelsReadMsg{seq: seq, res: res, err: err}
	})
}

func (m *model) tunnelsRead(msg tunnelsReadMsg) {
	t := m.tunnels
	if t == nil || t.seq != msg.seq {
		return
	}
	if msg.err != nil {
		t.err = "No se pudieron leer los túneles: " + m.tunnelError(msg.err, "yoby catalog validate")
		return
	}
	t.loaded, t.err, t.res = true, "", msg.res
	if i := slices.IndexFunc(t.res.Tunnels, func(x commands.ProjectTunnelInfo) bool { return x.Name == t.pick }); i >= 0 {
		t.at = i
	}
	t.pick = ""
	t.at = min(max(t.at, 0), max(0, len(t.res.Tunnels)-1))
}

// selected es el túnel elegido, o "".
func (t *tunnelsWindow) selected() string {
	if t.err != "" || t.at < 0 || t.at >= len(t.res.Tunnels) {
		return ""
	}
	return t.res.Tunnels[t.at].Name
}

func (m *model) keyTunnels(k tea.KeyPressMsg) tea.Cmd {
	t := m.tunnels
	s := k.String()
	if s == "ctrl+c" {
		return m.askQuit()
	}
	if t.busy {
		return nil
	}
	if t.deleting != "" {
		switch s {
		case "esc", "q":
			t.deleting = ""
		case "enter":
			return m.deleteProjectTunnel()
		}
		return nil
	}
	switch s {
	case "esc", "q":
		m.tunnels = nil
		m.mode = m.home()
	case "up", "k":
		t.at = max(0, t.at-1)
	case "down", "j":
		t.at = min(t.at+1, max(0, len(t.res.Tunnels)-1))
	case "n":
		if t.loaded {
			return m.projectTunnelForm("")
		}
	case "enter", "e":
		if name := t.selected(); name != "" {
			return m.projectTunnelForm(name)
		}
	case "x":
		if name := t.selected(); name != "" {
			t.deleting, t.notice = name, note{}
		}
	}
	return nil
}

func (m *model) projectTunnelForm(name string) tea.Cmd {
	m.tunnels.notice = note{}
	return m.openTunnelForm(m.tunnels.project, name, func(m *model, res commands.ProjectTunnelResult) tea.Cmd {
		t := m.tunnels
		if t == nil {
			return nil
		}
		t.pick, t.notice = res.Name, note{st: sOK, text: res.Text()}
		return m.readProjectTunnels()
	})
}

func (m *model) deleteProjectTunnel() tea.Cmd {
	t := m.tunnels
	opts := commands.ProjectTunnelOptions{Project: t.project, Name: t.deleting, Delete: true}
	t.busy = true
	m.admOps++
	ctx, cmds := m.ctx, m.cmds
	return m.background(func() tea.Msg {
		res, err := cmds.ProjectTunnel(ctx, opts)
		return tunnelGoneMsg{project: opts.Project, res: res, err: err}
	})
}

func (m *model) tunnelGone(msg tunnelGoneMsg) tea.Cmd {
	m.admOps--
	t := m.tunnels
	if t == nil || t.project != msg.project {
		return nil
	}
	t.busy, t.deleting = false, ""
	t.notice = note{st: sOK, text: msg.res.Text()}
	if msg.err != nil {
		t.notice = note{st: sDanger, text: m.tunnelError(msg.err, "yoby project tunnel "+t.project)}
	}
	return m.readProjectTunnels()
}

// tunnelsLines son las filas de la ventana, de iw de ancho.
func (m *model) tunnelsLines(iw, h int) (title string, lines []string, marks []mark) {
	t := m.tunnels
	title = "túneles de " + t.project
	text := func(n note) {
		for _, l := range wrap(n.text, iw) {
			lines = append(lines, n.st.Render(l))
		}
	}
	if t.deleting != "" {
		title = "borrar un túnel"
		text(note{st: sBold, text: "¿Borrar " + t.deleting + " de " + t.project + "?"})
		lines = append(lines, "")
		text(note{st: sSub, text: "Deja de estar en todos los workspaces del proyecto. Si está abierto en alguno, sigue así hasta que lo cierres en su control."})
		lines = append(lines, "")
		if t.busy {
			text(note{st: sMuted, text: "Borrando…"})
		} else {
			text(note{st: sText, text: "⏎ lo borra; esc no borra nada."})
		}
		return title, lines, nil
	}
	if t.notice.text != "" {
		text(t.notice)
		lines = append(lines, "")
	}
	switch {
	case t.err != "":
		text(note{st: sDanger, text: t.err})
		return title, lines, nil
	case !t.loaded:
		text(note{st: sMuted, text: "Leyendo el catálogo…"})
		return title, lines, nil
	case len(t.res.Tunnels) == 0:
		text(note{st: sSub, text: "No declara túneles: n crea uno."})
	}
	// Dos filas por túnel, y lo que ocupan los avisos y los bordes.
	from, to := scroll(len(t.res.Tunnels), t.at, (h-len(lines)-10)/2)
	if from > 0 {
		lines = append(lines, sMuted.Render(fmt.Sprintf("  ↑ %d más", from)))
	}
	for i := from; i < to; i++ {
		x := t.res.Tunnels[i]
		cursor := seg{"  ", sText}
		head := []seg{{col(x.Name, 24), sBold}, {fmt.Sprintf(" %d", x.Port), sSub}}
		if x.Production {
			head = append(head, seg{" · producción", sDanger})
		}
		about := []seg{{"    " + col(commands.DisplayText(x.Destination), max(1, iw-4)), sMuted}}
		marks = append(marks, mark{len(lines), "trow", strconv.Itoa(i)}, mark{len(lines) + 1, "trow", strconv.Itoa(i)})
		if i == t.at {
			cursor = seg{"▌ ", sBrand}
			lines = append(lines, paint(iw, cSel, append([]seg{cursor}, head...)...))
		} else {
			lines = append(lines, paint(iw, nil, append([]seg{cursor}, head...)...))
		}
		lines = append(lines, paint(iw, nil, about...))
	}
	if to < len(t.res.Tunnels) {
		lines = append(lines, sMuted.Render(fmt.Sprintf("  ↓ %d más", len(t.res.Tunnels)-to)))
	}
	lines = append(lines, "")
	text(note{st: sMuted, text: "Los que comparten un puerto son alternativas. Se abren y se cierran en el control de cada workspace."})
	return title, lines, marks
}

// tunnelsKeys son las teclas de la ventana, para la barra de abajo.
func (m *model) tunnelsKeys() [][2]string {
	t := m.tunnels
	switch {
	case t.busy:
		return nil
	case t.deleting != "":
		return [][2]string{{"enter", "borrar"}, {"esc", "cancelar"}}
	}
	var keys [][2]string
	if t.selected() != "" {
		keys = append(keys, [2]string{"enter", "editar"})
	}
	if t.loaded {
		keys = append(keys, [2]string{"n", "nuevo"})
	}
	if t.selected() != "" {
		keys = append(keys, [2]string{"x", "borrar"})
	}
	return append(keys, [2]string{"esc", "cerrar"})
}

// clickTunnels responde a un clic en la ventana: uno elige la fila, dos la
// editan, y fuera la cierra. Borrar se confirma solo con el teclado.
func (m *model) clickTunnels(x, y int) tea.Cmd {
	if h, ok := m.hitAt(x, y, "trow"); ok && m.tunnels.deleting == "" {
		m.tunnels.at, _ = strconv.Atoi(h.id)
		now, id := m.now(), "trow:"+h.id
		double := m.lastClick.id == id && now.Sub(m.lastClick.at) < doubleClick
		m.lastClick.id, m.lastClick.at = id, now
		if double {
			m.lastClick.id = ""
			return m.keyTunnels(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		return nil
	}
	m.lastClick.id = ""
	if _, inside := m.hitAt(x, y, "box"); !inside {
		return m.keyTunnels(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	return nil
}

// clickForm responde a un clic en el formulario abierto: en un campo lo
// elige, y fuera de la ventana la cierra.
func (m *model) clickForm(x, y int) tea.Cmd {
	if h, ok := m.hitAt(x, y, "ffield"); ok {
		if f := m.form; f != nil && f.loaded && !f.busy {
			if i, err := strconv.Atoi(h.id); err == nil && (i == len(f.fields) || i < len(f.fields) && !f.fields[i].fixed) {
				f.at = i
			}
		}
		return nil
	}
	if _, inside := m.hitAt(x, y, "box"); !inside {
		return m.keyForm(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	return nil
}
