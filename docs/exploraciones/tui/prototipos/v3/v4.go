package main

// Prueba 4: los selectores de la v3 se despliegan al entrar en ellos.
// Al volver al workspace, la cabecera recuerda qué se está viendo.

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m model) workspaceView(lw, rw, h int, warnings []seg) string {
	var labels []string
	for i, l := range m.known {
		if m.on&(1<<i) != 0 {
			labels = append(labels, l)
		}
	}
	if m.lost {
		labels = []string{"ausente"}
	}
	top := []seg{P(pill("yoby", cBrand))}
	filter := func(key, title, value, fallback string) {
		top = append(top, S("  "+key+" ", sBrand.Bold(true)))
		if value == "" {
			top = append(top, S(title+" ", sSub), S(fallback, sText))
		} else {
			top = append(top, P(chip(value)))
		}
	}
	filter("f", "labels", strings.Join(labels, ", "), "todas")
	filter("1", "proyecto", m.project, "todos")
	filter("2", "servidor", m.server, "todos")
	if width(top)+width(warnings) > m.w {
		warnings = []seg{S(" ✗ ", sDanger)}
	}

	title, tag := "³ workspaces", ""
	if m.typing {
		title += "  / " + tail(m.filter, lw-26) + "█"
	} else {
		title += " · por último uso"
	}
	active := m.form == nil && !m.confirm && !m.stop
	border := cBrand
	if !active {
		border = cBorder
	}
	visible := m.visible()
	if len(visible) > 0 {
		tag = fmt.Sprintf("%d/%d", m.cursor+1, len(visible))
	}
	list := m.workspaceRows(visible, lw-2, h-2, active)
	return bar(m.w, top, warnings) + "\n" +
		lipgloss.JoinHorizontal(lipgloss.Top, box(title, tag, list, lw, h, border, cText), m.right(rw, h)) +
		"\n" + m.status()
}

func (m model) workspaceRows(visible []int, iw, rows int, active bool) []string {
	if len(visible) == 0 {
		if m.typing {
			return []string{"", "  " + sSub.Render("Sin coincidencias. Esc vuelve.")}
		}
		return []string{"", "  " + sSub.Render("Sin workspaces en esta selección.")}
	}
	// Con un catálogo grande se conserva una fila por workspace.
	if len(visible)*2 > rows {
		return window(m.workspaceList(iw), m.cursor, rows)
	}
	var lines []string
	gap := len(visible)*3-1 <= rows
	for pos, i := range visible {
		w := m.wss[i]
		cur := pos == m.cursor
		p := m.projectOf(w.project)
		symbol, style := dot(w)
		state := "sin datos"
		switch {
		case w.busy(), w.asking:
			state = "en curso"
		case w.err != "":
			state = "falló"
		case w.windows > 0:
			symbol, style, state = "▣", sInfo, "con ventana"
		case w.st == running:
			state = "en marcha"
		case w.st == stopped:
			state = "apagado"
		}
		risk := " "
		if w.atRisk() {
			risk = "!"
		}
		when := ago(w.used)
		if when != "ayer" && when != "ahora" {
			when = "hace " + when
		}
		if w.creating {
			when = ""
		}
		dest := sSub
		if w.st == unknown {
			dest = sDanger
		}
		project := fit(w.project, min(lipgloss.Width(w.project), (iw-21)/2))
		target := fit(w.target, iw-21-lipgloss.Width(project))
		lines = append(lines,
			line(iw, cur, active, S(" ■ ", fg(p.color())), S(fit(w.name, iw-21), name(cur)),
				S(risk+"  ", sWarn.Bold(true)), S(symbol+" "+state, style)),
			line(iw, cur, active, S("   "+project+" · ", sSub), S(target, dest), S(when, sSub)))
		if gap && pos+1 < len(visible) {
			lines = append(lines, "")
		}
	}
	return lines
}

// Un contenedor puede seguir en marcha sin ventana en este host.
func (m model) sessionHeader(w workspace, iw int) []string {
	p := m.projectOf(w.project)
	text := []string{
		fg(p.color()).Bold(true).Render(w.name),
		sSub.Render("proyecto ") + sText.Render(p.id),
		sSub.Render("servidor ") + sText.Render(w.target),
		sSub.Render("perfil   ") + sText.Render(w.identity),
	}
	lines := []string{""}
	for y, t := range text {
		lines = append(lines, "  "+iconRow(p, y, m.gfx)+"  "+fit(t, iw-iconW-4))
	}
	status := sOK.Render("● en marcha")
	if w.st == stopped {
		status = sSub.Render("○ apagado")
	} else if w.st == unknown {
		status = sWarn.Render("? sin datos")
	}
	win := sSub.Render("○ ninguna")
	if w.windows > 0 {
		win = sInfo.Render(fmt.Sprintf("▣ %d", w.windows))
	}
	return append(lines, "", section("sesión", "", iw), "",
		"  "+sText.Render("contenedor      ")+status,
		"  "+sText.Render("ventanas aquí   ")+win, "")
}
