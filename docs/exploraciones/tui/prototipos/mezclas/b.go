package main

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Mezcla B, «lanzador». Día a día: un buscador donde se escribe directo; también
// encuentra acciones. Administrar: tres columnas (yazi) y el detalle en pestañas
// (lazydocker).

func bgOf(cur bool) color.Color {
	if cur {
		return cSel
	}
	return nil
}

// found son las filas del lanzador: workspaces y, si se escribe, acciones.
func (m model) found() (ws []string, acts []action) {
	ws = m.day()
	if strings.TrimSpace(m.q) == "" {
		return ws, nil
	}
	all := []action{{"", newTitle[0], "new0"}, {"", newTitle[1], "new1"}, {"", newTitle[2], "new2"}, {"", newTitle[3], "new3"},
		{"", "administrar workspaces", "go0"}, {"", "administrar proyectos", "go1"}, {"", "administrar servidores", "go2"}, {"", "administrar identidades", "go3"},
		{"", "elegir labels", "labels"}, {"", "ayuda", "help"}, {"", "salir", "quit"}}
	for _, a := range all {
		if matches(a.name, m.q) {
			acts = append(acts, a)
		}
	}
	return ws, acts
}

func (m model) keyB(k tea.KeyPressMsg) (model, tea.Cmd) {
	if m.admin {
		return m.adminB(k)
	}
	ws, acts := m.found()
	m.at = max(0, min(m.at, len(ws)+len(acts)-1))
	pick := func(m model) model {
		if m.at < len(ws) {
			m.cur[kWs] = ws[m.at]
		}
		return m
	}
	m = pick(m)
	onWs := m.at < len(ws)
	run := func(id string) (model, tea.Cmd) {
		if !onWs {
			return m, nil
		}
		m.q = ""
		return m.do(id)
	}
	switch s := k.String(); s {
	case "enter":
		if !onWs {
			if len(acts) == 0 {
				return m, nil
			}
			id := acts[m.at-len(ws)].id
			m.q, m.at = "", 0
			return m.do(id)
		}
		return run("open")
	case "ctrl+o":
		return run("other")
	case "ctrl+x":
		return run("stop")
	case "ctrl+f":
		return m.do("labels")
	case "ctrl+n":
		return m.do("new")
	case "tab":
		m.admin, m.q, m.col = true, "", 1
	case "esc":
		m.q, m.at = "", 0
	case "down", "ctrl+j":
		m.at++
	case "up", "ctrl+k":
		m.at--
	case "backspace":
		if r := []rune(m.q); len(r) > 0 {
			m.q, m.at = string(r[:len(r)-1]), 0
		}
	default:
		if k.Text != "" {
			m.q, m.at = m.q+k.Text, 0
		}
	}
	ws, acts = m.found()
	m.at = max(0, min(m.at, len(ws)+len(acts)-1))
	return pick(m), nil
}

func (m model) adminB(k tea.KeyPressMsg) (model, tea.Cmd) {
	ids := m.ids(m.kind, m.q)
	if m.typing {
		return m.keySearch(k, ids, func(m model) (model, tea.Cmd) { m.col = 1; return m, nil })
	}
	tabs := 0
	if id := m.cur[m.kind]; id != "" {
		tabs = len(m.sections(m.kind, id, 40))
	}
	d := 0
	switch s := k.String(); s {
	case "j", "down":
		d = 1
	case "k", "up":
		d = -1
	case "h", "left", "esc":
		m.col = max(0, m.col-1)
	case "l", "right":
		m.col = min(2, m.col+1)
	case "]":
		m.tab = (m.tab + 1) % max(1, tabs)
	case "[":
		m.tab = (m.tab + max(1, tabs) - 1) % max(1, tabs)
	case "1", "2", "3", "4":
		m.kind, m.tab, m.col = kind(s[0]-'1'), 0, 1
	case "enter":
		if m.col == 0 {
			m.col = 1
		} else if m.kind == kWs {
			return m.do("open")
		} else {
			return m.do("edit")
		}
	default:
		m, cmd, _ := m.common(s)
		return m, cmd
	}
	switch {
	case d == 0:
	case m.col == 0:
		m.kind, m.tab = kind(max(0, min(int(m.kind)+d, int(kinds)-1))), 0
	case m.col == 1:
		m = m.move(ids, m.kind, d)
	default:
		m.tab = max(0, min(m.tab+d, tabs-1))
	}
	return m, nil
}

func (m model) viewB() string {
	h := m.h - 2
	var body, st string
	if m.admin {
		body = m.columnsB(h)
		enter := action{"enter", "abrir", ""}
		if m.kind != kWs {
			enter.name = "editar"
		}
		st = m.status("ADMIN", cBrand, []action{enter, {"n", "crear", ""}, {"/", "buscar", ""}, {"[ ]", "pestañas", ""}, {"tab", "día a día", ""}}, action{"espacio", "más", ""})
		if m.typing {
			st = m.status("BUSCAR", cInfo, []action{{"enter", "listo", ""}, {"↑↓", "elegir", ""}, {"esc", "quitar", ""}})
		}
	} else {
		body = m.launcher(h)
		hints := []action{{"enter", "ejecutar", ""}, {"ctrl+f", "labels", ""}}
		if ws, _ := m.found(); m.at < len(ws) {
			hints = append(only(m.here(), "enter"), action{"ctrl+f", "labels", ""})
			for _, a := range only(m.here(), "o", "x") {
				hints = append(hints, action{"ctrl+" + a.key, map[string]string{"o": "otra", "x": "apagar"}[a.key], ""})
			}
		}
		st = m.status("DÍA", cBrand, hints, action{"tab", "administrar", ""})
	}
	if o, ok := m.overlayStatus(); ok {
		st = o
	}
	return m.withOverlay(m.top() + "\n" + body + "\n" + st)
}

func (m model) launcher(h int) string {
	w := min(88, m.w)
	iw := w - 2
	ws, acts := m.found()
	hint := ""
	if m.q == "" {
		hint = " escribe un workspace o una acción"
	}
	lines := []string{paint(iw, nil, S("  › ", sBrand.Bold(true)), S(tail(m.q, iw-8), sBold), S("█", sBrand), S(hint, sMuted)), " " + fg(cBorder).Render(strings.Repeat("─", iw-2))}

	var rows []string
	at := 0
	on := 0
	for _, id := range ws {
		if x := m.ws(id); x.st == running || x.busy() {
			on++
		}
	}
	title := func(t string) { rows = append(rows, " "+sTitle.Render(t)) }
	for i, id := range ws {
		if i == 0 && on > 0 {
			title("encendidos")
		}
		if i == on {
			title("últimos")
		}
		cur := i == m.at
		if cur {
			at = len(rows)
		}
		x := *m.ws(id)
		d, dst := dot(x)
		note := S("", sText)
		if x.windows > 0 {
			note = S("▣ ventana", sInfo)
		} else if x.atRisk() {
			note = S("! sin subir", sWarn)
		}
		nw := max(17, min(24, iw-54))
		rows = append(rows, line(iw, cur, true, S(" "+d+" ", dst), P(paint(nw, bgOf(cur), S(id, name(cur)))), S("■ ", fg(m.proj(x.project).color())),
			P(paint(11, bgOf(cur), S(x.project, sSub))), P(paint(10, bgOf(cur), m.srvSeg(x.server))), P(paint(8, bgOf(cur), S(ago(x.used), sMuted))), note))
	}
	for i, a := range acts {
		if i == 0 {
			title("acciones")
		}
		cur := len(ws)+i == m.at
		if cur {
			at = len(rows)
		}
		rows = append(rows, line(iw, cur, true, S(" → ", sBrand), S(a.name, name(cur))))
	}
	if len(rows) == 0 {
		rows = append(rows, "", "  "+sMuted.Render("nada coincide"))
	}
	// Abajo, lo elegido: lo justo para no equivocarse.
	var foot []string
	if m.at < len(ws) && len(ws) > 0 {
		id := ws[m.at]
		foot = append([]string{" " + fg(cBorder).Render(strings.Repeat("─", iw-2))}, m.header(kWs, id, iw)[1:iconH+1]...)
		x := *m.ws(id)
		say := func(i int, s string) {
			if gap := 48; iw > gap+20 {
				foot[i] = ansi.Truncate(foot[i], gap, "") + s
			}
		}
		switch {
		case x.busy():
			say(2, sBrand.Render("◌ "+x.steps[x.step]+"…"))
		case x.err != "":
			say(2, sDanger.Render(x.err))
		default:
			var risks []string
			for _, r := range x.repos {
				risks = append(risks, r.risks()...)
			}
			for i, r := range risks {
				if i < 3 {
					say(1+i, sWarn.Render("! "+r))
				}
			}
		}
	}
	room := h - 2 - len(lines) - len(foot)
	rows = window(rows, at, room)
	for len(rows) < room {
		rows = append(rows, "")
	}
	b := strings.Split(box("", "", append(append(lines, rows[:room]...), foot...), w, h, cBrand, cText), "\n")
	pad := strings.Repeat(" ", (m.w-w)/2)
	for i := range b {
		b[i] = fit(pad+b[i], m.w)
	}
	return strings.Join(b, "\n")
}

func (m model) columnsB(h int) string {
	nw, lw := 17, max(25, min(34, m.w/4))
	dw := m.w - nw - lw
	bc := func(c int) color.Color {
		if m.col == c {
			return cBrand
		}
		return cBorder
	}
	var nav []string
	for k := range kinds {
		nav = append(nav, line(nw-2, k == m.kind, m.col == 0, P(paint(12, bgOf(k == m.kind && m.col == 0), S(plural[k], name(k == m.kind)))), S(fmt.Sprintf("%2d", len(m.ids(k, ""))), sMuted)))
	}
	var rows []string
	at := 0
	for i, id := range m.ids(m.kind, m.q) {
		cur := id == m.cur[m.kind]
		if cur {
			at = i
		}
		mark := S("  ", sText)
		switch m.kind {
		case kWs:
			d, st := dot(*m.ws(id))
			mark = S(d+" ", st)
		case kProj:
			mark = S("■ ", fg(m.proj(id).color()))
		case kSrv:
			s := srvState(*m.srv(id))
			mark = S(strings.SplitN(s.t, " ", 2)[0]+" ", s.st)
		}
		rows = append(rows, line(lw-2, cur, m.col == 1, mark, S(id, name(cur))))
	}
	if len(rows) == 0 {
		rows = []string{"  " + sMuted.Render("n crea el primero")}
	}
	title := plural[m.kind]
	if m.typing {
		title = "/ " + tail(m.q, lw-12) + "█"
	}
	detail := box("", "", nil, dw, h, bc(2), cSub)
	if id := m.cur[m.kind]; id != "" {
		secs := m.sections(m.kind, id, dw-2)
		tab := min(m.tab, len(secs)-1)
		var tabs []string
		for i, s := range secs {
			if i == tab {
				tabs = append(tabs, sBrand.Bold(true).Underline(true).Render(s.title))
			} else {
				tabs = append(tabs, sMuted.Render(s.title))
			}
		}
		lines := append(m.header(m.kind, id, dw-2), "  "+strings.Join(tabs, sMuted.Render("  ")), "")
		detail = box(singular[m.kind], "", append(lines, secs[tab].lines...), dw, h, bc(2), cSub)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, box("yoby", "", nav, nw, h, bc(0), cSub), box(title, "", window(rows, at, h-2), lw, h, bc(1), cText), detail)
}
