package main

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Mezcla A, «mesa». Día a día: encendidos y últimos, con vista previa (gh-dash).
// Administrar: una tabla por entidad y su ficha (k9s). Espacio abre el menú con
// todas las acciones (helix).

// common son las teclas que valen fuera de una búsqueda, en las dos mezclas.
func (m model) common(s string) (model, tea.Cmd, bool) {
	switch s {
	case "space", ":":
		m.ov = ovMenu
	case "/":
		m.typing, m.q = true, ""
	case "tab":
		m.admin, m.page, m.q = !m.admin, false, ""
	case "f":
		m, _ = m.do("labels")
	case "?":
		m, _ = m.do("help")
	case "q":
		return m, m.quit(), true
	case "x", "d":
		// Lo que corta o borra no está a un toque.
		m.flash = "espacio " + s + " para " + map[string]string{"x": "apagar", "d": "borrar"}[s]
	case "o", "e", "n", "r":
		for _, a := range m.here() {
			if a.key == s {
				m, cmd := m.do(a.id)
				return m, cmd, true
			}
		}
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m model) keySearch(k tea.KeyPressMsg, ids []string, enter func(model) (model, tea.Cmd)) (model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.typing, m.q = false, ""
	case "enter":
		if len(ids) == 0 {
			return m, nil
		}
		m.typing, m.q = false, ""
		return enter(m)
	case "up":
		m = m.move(ids, m.active(), -1)
	case "down":
		m = m.move(ids, m.active(), 1)
	case "backspace":
		m.q = m.q[:max(0, len(m.q)-1)]
	default:
		if len(k.Text) == 1 {
			m.q += k.Text
		}
	}
	return m, nil
}

func (m model) keyA(k tea.KeyPressMsg) (model, tea.Cmd) {
	ids := m.day()
	if m.admin {
		ids = m.ids(m.kind, m.q)
	}
	if m.typing {
		return m.keySearch(k, ids, func(m model) (model, tea.Cmd) {
			if m.admin {
				m.page = true
				return m, nil
			}
			return m.do("open")
		})
	}
	switch s := k.String(); s {
	case "j", "down":
		return m.move(ids, m.active(), 1), nil
	case "k", "up":
		return m.move(ids, m.active(), -1), nil
	case "esc":
		m.page = false
	case "enter":
		if m.admin && !m.page {
			m.page = m.cur[m.kind] != ""
			return m, nil
		}
		if m.active() == kWs {
			return m.do("open")
		}
		return m.do("edit")
	default:
		m, cmd, _ := m.common(s)
		return m, cmd
	}
	return m, nil
}

func (m model) viewA() string {
	h := m.h - 2
	var body string
	space := action{"espacio", "más", ""}
	mode, hints := "DÍA", append(only(m.here(), "enter"), action{"f", "labels", ""}, action{"/", "buscar", ""}, action{"tab", "administrar", ""}, action{"n", "nuevo", ""})
	switch {
	case !m.admin:
		body = m.dayA(h)
	case m.page:
		mode, hints = "FICHA", append(only(m.here(), "enter", "r", "e"), action{"j k", "otra", ""}, action{"esc", "volver", ""})
		c := lipgloss.Color("#45475A")
		id := m.cur[m.kind]
		body = box(plural[m.kind]+" › "+id, "", m.stacked(m.kind, id, m.w-2), m.w, h, c, cBrand)
	default:
		mode, hints = "ADMIN", append([]action{{"enter", "ver", ""}, {"n", "crear", ""}, {"e", "editar", ""}, {"f", "labels", ""}, {"/", "buscar", ""}}, action{"tab", "día a día", ""})
		body = m.tableA(h)
	}
	if m.typing {
		mode, hints = "BUSCAR", []action{{"enter", map[bool]string{true: "ver", false: "abrir"}[m.admin], ""}, {"↑↓", "elegir", ""}, {"esc", "quitar", ""}}
	}
	st, ok := m.overlayStatus()
	if !ok {
		st = m.status(mode, cBrand, hints, space)
	}
	return m.withOverlay(m.top() + "\n" + body + "\n" + st)
}

func (m model) searchTitle(t string) string {
	if m.typing {
		return t + "  / " + tail(m.q, 18) + "█"
	}
	return t
}

// dayRows es la lista del día a día con sus dos grupos.
func (m model) dayRows(iw int) (lines []string, at int) {
	on, rest := m.dayGroups()
	extra := max(0, min(10, iw-40))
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
			if cur {
				at = len(lines)
			}
			risk, win := S(" ", sText), S("  ", sText)
			if w.atRisk() {
				risk = S("!", sWarn.Bold(true))
			}
			if w.windows > 0 {
				win = S("▣ ", sInfo)
			}
			d, dst := dot(w)
			segs := []seg{S(" "+d+" ", dst), P(paint(13+extra/2, bgOf(cur), S(id, name(cur)))), risk, win,
				S("■ ", fg(m.proj(w.project).color())), P(paint(9+extra/2, bgOf(cur), S(w.project, sSub))), P(paint(9, bgOf(cur), m.srvSeg(w.server)))}
			if iw >= 54 {
				segs = append(segs, S(" "+ago(w.used), sMuted))
			}
			lines = append(lines, line(iw, cur, true, segs...))
		}
	}
	group("encendidos", on)
	group("últimos", rest)
	if len(lines) == 0 {
		lines = append(lines, "", "  "+sMuted.Render(map[bool]string{true: "nada coincide", false: "espacio p para crear tu primer proyecto"}[m.q != "" || m.on != 0]))
	}
	return lines, at
}

func (m model) dayA(h int) string {
	lw := max(42, m.w*11/20)
	rw := m.w - lw
	rows, at := m.dayRows(lw - 2)
	left := box(m.searchTitle("workspaces"), "f labels", window(rows, at, h-2), lw, h, cBrand, cText)
	right := box("", "", nil, rw, h, cBorder, cSub)
	if id := m.cur[kWs]; id != "" {
		c := m.proj(m.ws(id).project).color()
		right = box("vista previa", "", m.stacked(kWs, id, rw-2), rw, h, c, c)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func (m model) tableA(h int) string {
	iw := m.w - 2
	titles, widths := columns(m.kind)
	total := 1
	for _, w := range widths {
		total += w
	}
	// Lo que sobra se reparte parejo.
	each := max(0, min(8, (iw-total)/len(widths)))
	row := func(segs []seg, cur bool) (out []seg) {
		for i, s := range segs {
			out = append(out, P(paint(widths[i]+each-1, bgOf(cur), s)), S(" ", sText))
		}
		return out
	}
	head := make([]seg, len(titles))
	for i, t := range titles {
		head[i] = S(t, sMuted.Bold(true))
	}
	lines := []string{" " + paint(iw-1, nil, row(head, false)...)}
	at := 0
	ids := m.ids(m.kind, m.q)
	for _, id := range ids {
		cur := id == m.cur[m.kind]
		if cur {
			at = len(lines)
		}
		lines = append(lines, line(iw, cur, true, row(m.cells(m.kind, id, cur), cur)...))
	}
	if len(ids) == 0 {
		lines = append(lines, "", "  "+sMuted.Render("no hay nada: n crea el primero"))
	}
	return box(m.searchTitle(plural[m.kind]), "f labels", window(lines, at, h-2), m.w, h, cBrand, cText)
}
