package main

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Las dos modalidades. Día a día: encendidos y últimos, con vista previa.
// Administrar: entidades, lista y detalle con pestañas.

func bgOf(cur bool) color.Color {
	if cur {
		return cSel
	}
	return nil
}

// common son las teclas que valen en las dos.
func (m model) common(s string) (model, tea.Cmd) {
	switch s {
	case "space", ":":
		m.ov, m.mq, m.row = ovMenu, "", 0
		if rows := m.menu(); len(rows) > 0 {
			m.pick = rows[0].id + rows[0].name
		}
	case "/":
		m.typing, m.q, m.peek, m.undo = true, "", false, m.cur
	case "tab":
		m.admin, m.q, m.hist, m.col, m.tab, m.sub, m.peek = !m.admin, "", nil, 1, 0, 0, false
	case "f":
		return m.do("labels")
	case "?":
		return m.do("help")
	case "q":
		return m, m.quit()
	case "J", "K":
		// Cambia de entidad sin salir de la lista.
		if m.admin {
			return m.turnKind(map[string]int{"J": 1, "K": -1}[s]), nil
		}
	default:
		for _, a := range m.here() {
			if a.key != s {
				continue
			}
			if a.id == "stop" || a.id == "delete" && !strings.HasPrefix(a.name, "descartar") {
				// Lo que corta o borra no está a un toque.
				m.flash = "espacio " + s + " ⏎ para " + a.name
				return m, nil
			}
			return m.do(a.id)
		}
	}
	return m, nil
}

func (m model) list() []string {
	if m.admin {
		return m.ids(m.kind, m.q)
	}
	return m.day()
}

func (m model) keySearch(k tea.KeyPressMsg) (model, tea.Cmd) {
	ids := m.list()
	switch k.String() {
	case "esc":
		m.typing, m.q, m.cur = false, "", m.undo
	case "enter":
		if len(ids) == 0 {
			return m, nil
		}
		m.typing, m.q = false, ""
		if !m.admin {
			return m.do("open")
		}
		m.col = 1
	case "right":
		// Mirar sin abrir.
		if len(ids) > 0 && !m.admin {
			m.typing, m.q, m.peek, m.tab, m.sub = false, "", true, 0, 0
		}
	case "up", "ctrl+p", "ctrl+k":
		m = m.move(ids, m.active(), -1)
	case "down", "ctrl+n", "ctrl+j":
		m = m.move(ids, m.active(), 1)
	case "backspace":
		if r := []rune(m.q); len(r) > 0 {
			m.q = string(r[:len(r)-1])
		}
	default:
		if k.Text != "" {
			m.q += k.Text
		}
	}
	return m, nil
}

func (m model) keyDay(k tea.KeyPressMsg) (model, tea.Cmd) {
	if m.peek {
		if n, cmd, ok := m.keyFicha(k.String()); ok {
			return n, cmd
		}
		return m.common(k.String())
	}
	switch s := k.String(); s {
	case "j", "down":
		return m.move(m.day(), kWs, 1), nil
	case "k", "up":
		return m.move(m.day(), kWs, -1), nil
	case "enter":
		return m.do("open")
	case "l", "right":
		// La vista previa pasa a ser la ficha, con sus pestañas, sin dejar el día a
		// día.
		m.peek, m.tab, m.sub = m.cur[kWs] != "", 0, 0
		return m, nil
	default:
		return m.common(s)
	}
}

// pane es la pestaña a la vista, con lo que haya de elegible en ella.
func (m model) pane(iw int) (secs []section, tab int) {
	k := m.active()
	if id := m.cur[k]; id != "" {
		secs = m.sections(k, id, iw)
	}
	return secs, max(0, min(m.tab, len(secs)-1))
}

// keyFicha son las teclas de una ficha con el foco, en las dos modalidades: ← →
// recorren las pestañas y, desde la primera, ← vuelve a la lista.
func (m model) keyFicha(s string) (model, tea.Cmd, bool) {
	secs, tab := m.pane(40)
	var links []link
	if len(secs) > 0 {
		links = secs[tab].links
	}
	m.tab, m.sub = tab, max(0, min(m.sub, len(links)-1))
	leave := func(m model) model {
		m.peek, m.col, m.sub = false, 1, 0
		return m
	}
	switch s {
	case "j", "down":
		m.sub = max(0, min(m.sub+1, len(links)-1))
	case "k", "up":
		m.sub = max(0, m.sub-1)
	case "]", "[":
		if n := len(secs); n > 0 {
			m.tab, m.sub = (tab+map[string]int{"]": 1, "[": n - 1}[s])%n, 0
			m = m.spare()
		}
	case "h", "left":
		if tab == 0 {
			return leave(m), nil, true
		}
		m.tab, m.sub = tab-1, 0
	case "l", "right":
		if tab < len(secs)-1 {
			m.tab, m.sub = tab+1, 0
			m = m.spare()
		}
	case "s", "+":
		if len(secs) > 0 && secs[tab].title == "cuentas" {
			m, cmd := m.accountForm(s == "+")
			return m, cmd, true
		}
		return m, nil, false
	case "esc":
		if !m.admin {
			return leave(m), nil, true
		}
		return m.back(), nil, true
	case "enter":
		if len(links) > 0 {
			m, cmd := m.follow(links[m.sub])
			return m, cmd, true
		}
		// Lo que se ve es lo que se usa: en una pestaña de solo lectura no pasa nada.
		if _, id := m.uses(); id != "" {
			m, cmd := m.do(id)
			return m, cmd, true
		}
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m model) keyAdmin(k tea.KeyPressMsg) (model, tea.Cmd) {
	s := k.String()
	if m.col == 2 {
		if n, cmd, ok := m.keyFicha(s); ok {
			return n, cmd
		}
	}
	secs, tab := m.pane(40)
	turn := func(d int) model {
		if n := len(secs); n > 0 {
			m.tab, m.sub = (tab+d+n)%n, 0
		}
		return m
	}
	d := 0
	switch s {
	case "j", "down":
		d = 1
	case "k", "up":
		d = -1
	case "h", "left":
		m.col = max(0, m.col-1)
	case "l", "right":
		m.col = min(2, m.col+1)
	case "]":
		return turn(1), nil
	case "[":
		return turn(-1), nil
	case "esc":
		return m.back(), nil
	case "enter":
		if m.col == 0 {
			m.col = 1
			return m, nil
		}
		return m.enter()
	default:
		return m.common(s)
	}
	if d != 0 && m.col == 0 {
		m = m.turnKind(d)
		m.col = 0
	} else if d != 0 {
		m, m.sub = m.move(m.ids(m.kind, m.q), m.kind, d), 0
	}
	return m, nil
}

func (m model) turnKind(d int) model {
	order := navOrder()
	i := slices.Index(order, m.kind) + d
	m.kind, m.tab, m.sub, m.q, m.col = order[max(0, min(i, len(order)-1))], 0, 0, "", 1
	return m
}

func (m model) searching(enter string) string {
	return m.status("BUSCAR", cInfo, []action{{"enter", enter, ""}, {"↑↓", "elegir", ""}, {"esc", "quitar", ""}})
}

func (m model) frame(body, st string) string {
	if o, ok := m.overlayStatus(); ok {
		st = o
	}
	return m.withOverlay(m.top() + "\n" + body + "\n" + st)
}

var more = action{"espacio", "más", ""}

func (m model) viewDay() string {
	h := m.h - 2
	lw := max(43, m.w*11/20)
	rw := m.w - lw
	rows, at := m.dayRows(lw - 2)
	title := "workspaces"
	if m.typing {
		title += "  / " + tail(m.q, 18) + "█"
	}
	right := box("", "", nil, rw, h, cBorder, cSub)
	if id := m.cur[kWs]; id != "" {
		c := m.proj(m.ws(id).project).color()
		right = box("vista previa", "→ ficha", m.stacked(kWs, id, rw-2), rw, h, c, c)
		if m.peek {
			right = box("ficha", "← lista", m.ficha(rw-2, true), rw, h, cBrand, cBrand)
		}
	}
	enter := only(m.here(), "enter")
	if len(enter) > 0 && m.w < 100 {
		enter[0].name = "abrir"
	}
	if w := m.ws(m.cur[kWs]); w != nil && w.st == unknown {
		enter = []action{{"r", "reintentar", ""}}
	}
	st := m.status("DÍA", cBrand, append(enter, action{"f", "labels", ""}, action{"/", "buscar", ""}, action{"p", "proyecto", ""}, action{"c", "cuentas", ""}, action{"→", "ficha", ""}), more)
	listBorder := cBrand
	if m.peek {
		listBorder = cBorder
		enter = nil
		if what, _ := m.uses(); what != "" {
			enter = []action{{"enter", what, ""}}
		}
		st = m.status("FICHA", cBrand, append(enter, action{"← →", "pestañas", ""}, action{"p", "proyecto", ""}, action{"f", "labels", ""}, action{"esc", "lista", ""}), more)
	}
	if m.typing {
		st = m.searching("abrir")
	}
	return m.frame(lipgloss.JoinHorizontal(lipgloss.Top, box(title, "f labels", window(rows, at, h-2), lw, h, listBorder, cText), right), st)
}

// dayRows es la lista del día a día con sus dos grupos.
func (m model) dayRows(iw int) (lines []string, at int) {
	on, rest := m.dayGroups()
	extra := max(0, min(10, iw-41))
	group := func(title string, ids []string) {
		if len(ids) == 0 {
			return
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, " "+sTitle.Render(title)+sMuted.Render(fmt.Sprintf("  %d", len(ids))))
		for _, id := range ids {
			w := *m.ws(id)
			cur := id == m.cur[kWs]
			active := !m.peek
			if cur {
				at = len(lines)
			}
			risk, win, exp := S(" ", sText), S("  ", sText), S("  ", sText)
			if w.atRisk() {
				risk = S("!", sWarn.Bold(true))
			}
			if w.windows > 0 {
				win = S("▣ ", sInfo)
			}
			if w.exp != latest {
				exp = S("↑ ", sBrand)
			}
			d, dst := dot(w)
			segs := []seg{S(" "+d+" ", dst), P(paint(12+extra/2, bgOf(cur && active), S(id, name(cur)))), risk, win, exp,
				mini(m.proj(w.project), bgOf(cur && active), m.gfx), P(paint(9+extra/2, bgOf(cur && active), S(" "+w.project, sSub))), P(paint(8, bgOf(cur && active), m.srvSeg(w.server)))}
			if iw >= 55 {
				segs = append(segs, S("  "+ago(w.used), sMuted))
			}
			lines = append(lines, line(iw, cur, active, segs...))
		}
	}
	group("encendidos", on)
	group("últimos", rest)
	if len(lines) == 0 {
		lines = append(lines, "", "  "+sMuted.Render(map[bool]string{true: "nada coincide", false: "n crea el primero"}[m.q != "" || m.on != 0]))
	}
	return lines, at
}

func (m model) viewAdmin() string {
	h := m.h - 2
	nw, lw := 16, max(24, min(34, m.w/4))
	dw := m.w - nw - lw
	bc := func(c int) color.Color {
		if m.col == c {
			return cBrand
		}
		return cBorder
	}
	var nav []string
	for i, g := range groups {
		if i > 0 {
			nav = append(nav, "")
		}
		nav = append(nav, " "+sMuted.Render(g.name))
		for _, k := range g.kinds {
			st := sSub
			if k == m.kind {
				st = sBrand.Bold(true)
			}
			nav = append(nav, line(nw-2, k == m.kind, m.col == 0, S(" "+plural[k], st)))
		}
	}
	var rows []string
	at := 0
	for i, id := range m.ids(m.kind, m.q) {
		cur := id == m.cur[m.kind]
		if cur {
			at = i
		}
		mark, note := S("  ", sText), S("", sText)
		switch m.kind {
		case kWs:
			w := *m.ws(id)
			d, st := dot(w)
			mark = P(paint(2, bgOf(cur && m.col == 1), S(d+" ", st)) + mini(m.proj(w.project), bgOf(cur && m.col == 1), m.gfx).t + paint(1, bgOf(cur && m.col == 1), S(" ", sText)))
			signs := ""
			if w.atRisk() {
				signs += " !"
			}
			if w.windows > 0 {
				signs += " ▣"
			}
			if w.exp != latest {
				signs += " ↑"
			}
			note = S(signs, sWarn)
		case kProj:
			bg := bgOf(cur && m.col == 1)
			mark = P(mini(m.proj(id), bg, m.gfx).t + paint(1, bg, S(" ", sText)))
		case kSrv:
			s := srvState(*m.srv(id))
			mark = S(strings.SplitN(s.t, " ", 2)[0]+" ", s.st)
		}
		rows = append(rows, line(lw-2, cur, m.col == 1, mark, S(id, name(cur)), note))
	}
	if len(rows) == 0 {
		rows = []string{"  " + sMuted.Render(map[bool]string{true: "nada coincide", false: "n crea el primero"}[m.q != ""])}
	}
	title := plural[m.kind]
	if m.typing {
		title = "/ " + tail(m.q, lw-12) + "█"
	}
	// La cantidad va en el panel que la cuenta.
	tag := ""
	if n := len(m.ids(m.kind, m.q)); n > 0 {
		tag = fmt.Sprintf("%d de %d", at+1, n)
	}
	detail := box("", "", nil, dw, h, bc(2), cSub)
	if secs, _ := m.pane(dw - 2); len(secs) > 0 {
		detail = box(singular[m.kind], "", m.ficha(dw-2, m.col == 2), dw, h, bc(2), cSub)
	}
	// La barra dice lo que harían las teclas en la columna donde se está.
	enter, side := only(m.here(), "enter"), action{"→", "ficha", ""}
	create := []action{{"n", "crear", ""}}
	if m.kind == kPerf {
		create = nil
	}
	switch m.col {
	case 0:
		enter, side = []action{{"enter", "su lista", ""}}, action{"↑↓", "entidad", ""}
	case 1:
		if len(rowsOf(m)) == 0 {
			enter = nil
		}
	case 2:
		enter, side = nil, action{"← →", "pestañas", ""}
		if what, _ := m.uses(); what != "" {
			enter = []action{{"enter", what, ""}}
		}
	}
	if m.col == 1 && m.kind == kWs && len(enter) > 0 && m.w < 100 {
		enter[0].name = "abrir"
	}
	hints := append(append(enter, side, action{"esc", "volver", ""}, action{"f", "labels", ""}), create...)
	hints = append(hints, action{"/", "buscar", ""}, action{"J K", "entidad", ""})
	st := m.status("ADMIN", cBrand, hints, more)
	if m.typing {
		st = m.searching("listo")
	}
	return m.frame(lipgloss.JoinHorizontal(lipgloss.Top, box("", "", nav, nw, h, bc(0), cSub), box(title, tag, window(rows, at, h-2), lw, h, bc(1), cText), detail), st)
}

// spare deja el cursor en la primera cuenta que no está en uso: es a la que se
// quiere pasar.
func (m model) spare() model {
	secs, tab := m.pane(40)
	if len(secs) > 0 && secs[tab].title == "cuentas" {
		m.sub = max(0, slices.IndexFunc(secs[tab].links, func(l link) bool { return !l.use.active }))
	}
	return m
}

// ficha es la cabecera de lo elegido y sus pestañas. Con el foco, marca la fila
// que usaría enter.
func (m model) ficha(iw int, focus bool) []string {
	k := m.active()
	secs, tab := m.pane(iw)
	var tabs []string
	for i, s := range secs {
		if i == tab {
			tabs = append(tabs, pill(s.title, cBrand))
		} else {
			tabs = append(tabs, sMuted.Render(s.title))
		}
	}
	// Si no caben todas, se corren para que la elegida quede a la vista.
	row := strings.Join(tabs, "  ")
	for i := 0; i < tab && lipgloss.Width(row) > iw-2; i++ {
		row = sMuted.Render("‹ ") + strings.Join(tabs[i+1:], "  ")
	}
	if lipgloss.Width(row) > iw-2 {
		row = ansi.Truncate(row, iw-4, "") + sMuted.Render(" ›")
	}
	lines := append(m.header(k, m.cur[k], iw), "  "+row, "")
	sec := secs[tab]
	sub := max(0, min(m.sub, len(sec.links)-1))
	for i, l := range sec.lines {
		if focus && len(sec.links) > 0 {
			mark := " "
			if i == sub {
				mark = sBrand.Render("▌")
			}
			l = mark + ansi.Truncate(l, iw-1, "")
		}
		lines = append(lines, l)
	}
	if focus && len(sec.links) > 0 && sec.links[sub].use.name != "" {
		lines = append(lines, "")
		for _, l := range wrap("Cambia en: "+m.affected(sec.links[sub].use), iw-4) {
			lines = append(lines, "  "+sSub.Render(l))
		}
	}
	return lines
}

// uses dice qué hace enter en la pestaña a la vista y, si es una acción, cuál;
// vacío si es de solo lectura.
func (m model) uses() (what, id string) {
	secs, tab := m.pane(40)
	if len(secs) == 0 {
		return "", ""
	}
	if links := secs[tab].links; len(links) > 0 {
		switch l := links[0]; {
		case l.use.name != "":
			return "usar esta cuenta", ""
		case l.port > 0:
			return "reenviar o soltar", ""
		case l.kind == kWs:
			return "abrir", ""
		}
		return "ver", ""
	}
	switch k := m.active(); {
	case k == kWs && secs[tab].title == "ajustes":
		return "editar", "edit"
	case k == kWs && secs[tab].title == "experiencia":
		if w := m.ws(m.cur[kWs]); w.exp != latest && w.st != unknown {
			return "revisar " + latest, "upgrade"
		}
	case k == kWs && secs[tab].title == "inbox" && len(m.ws(m.cur[kWs]).inbox) > 0:
		return "limpiar", "inbox-clean"
	case (k == kProj || k == kSrv) && secs[tab].title == "workspaces":
		return "crear el primero", "enter"
	}
	return "", ""
}

func rowsOf(m model) []string { return m.ids(m.kind, m.q) }
