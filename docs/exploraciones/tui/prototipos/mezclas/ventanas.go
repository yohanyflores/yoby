package main

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Lo que se dibuja igual en las dos: barras y ventanas encima.

func (m model) top() string {
	seg1 := func(t string, on bool) seg {
		if on {
			return P(lipgloss.NewStyle().Background(cSel).Foreground(cText).Bold(true).Render(" " + t + " "))
		}
		return S(" "+t+" ", sMuted)
	}
	left := []seg{P(pill("yoby", cBrand)), S(" ", sText), seg1("día a día", !m.admin), seg1("administrar", m.admin), S(" ", sText)}
	for i, l := range m.s.labels {
		if m.on&(1<<i) != 0 {
			left = append(left, P(chip(l)), S(" ", sText))
		}
	}
	var right []seg
	for _, id := range m.ids(kSrv, "") {
		if s := m.srv(id); s.err != "" && !s.asking {
			right = append(right, S("✗ "+id+" no responde ", sDanger.Bold(true)))
		}
	}
	if width(left)+width(right) > m.w {
		right = []seg{S("✗ ", sDanger)}
	}
	return bar(m.w, left, right)
}

// status dice las teclas; las últimas ceden el lugar si no caben, salvo last.
func (m model) status(mode string, c color.Color, hints []action, last ...action) string {
	one := func(a action) []seg {
		return []seg{P(keycap(strings.Replace(a.key, "enter", "⏎", 1))), S(" "+a.name+"  ", sSub)}
	}
	left := []seg{P(pill(mode, c)), S(" ", sText)}
	var right, end []seg
	if m.flash != "" && (m.flashOf == "" || m.projOn(m.proj(m.flashOf))) {
		right = []seg{S(ansi.Truncate(m.flash, m.w/2, "…")+" ", sOK)}
	}
	for _, a := range last {
		end = append(end, one(a)...)
	}
	room := m.w - width(left) - width(right) - width(end)
	for _, a := range hints {
		hs := one(a)
		if room -= width(hs); room < 0 {
			break
		}
		left = append(left, hs...)
	}
	return bar(m.w, append(left, end...), right)
}

func only(as []action, keys ...string) (out []action) {
	for _, k := range keys {
		for _, a := range as {
			if a.key == k {
				out = append(out, a)
			}
		}
	}
	return out
}

func (m model) overlayStatus() (string, bool) {
	a := func(key, name string) action { return action{key, name, ""} }
	switch m.ov {
	case ovMenu:
		return m.status("MENÚ", cInfo, []action{a("esc", "cerrar")}), true
	case ovLabels:
		return m.status("LABELS", cInfo, []action{a("espacio", "marcar"), a("enter", "aplicar"), a("esc", "cancelar")}), true
	case ovStop:
		return m.status("APAGAR", cWarn, []action{a("enter", "apagar"), a("esc", "cancelar")}), true
	case ovDelete:
		return m.status("BORRAR", cDanger, []action{a("←→", "elegir"), a("enter", "confirmar"), a("esc", "cancelar")}), true
	case ovForm:
		hints := []action{a("enter", "siguiente"), a("ctrl+s", "guardar"), a("esc", "cancelar")}
		if m.form.fields[m.form.at].kind == choice {
			hints = append([]action{a("←→", "elegir")}, hints...)
		}
		return m.status(map[bool]string{true: "EDITAR", false: "NUEVO"}[m.form.edit != ""], cBrand, hints), true
	case ovHelp:
		return m.status("AYUDA", cInfo, []action{a("esc", "cerrar")}), true
	}
	return "", false
}

// withOverlay pone encima de base la ventana abierta, si hay una.
func (m model) withOverlay(base string) string {
	if m.ov == ovNone {
		return base
	}
	bodyH := m.h - 2
	center := func(title string, lines []string, at, w int, c color.Color) string {
		w = min(w, m.w-2)
		h := min(len(lines)+2, bodyH)
		return over(base, box(title, "", window(lines, at, h-2), w, h, c, c), (m.w-w)/2, 1+(bodyH-h)/2, m.w)
	}
	iw := min(58, m.w-2) - 2
	k := m.active()
	id := m.cur[k]
	switch m.ov {
	case ovMenu:
		lines := []string{}
		add := func(title string, as []action) {
			lines = append(lines, " "+sTitle.Render(title))
			for _, a := range as {
				lines = append(lines, "  "+keycap(strings.Replace(a.key, "enter", "⏎", 1))+" "+sText.Render(a.name))
			}
		}
		add(or(id, plural[k]), m.here())
		add("ir a", m.goes())
		w, h := 34, min(len(lines)+2, bodyH)
		return over(base, box("espacio", "", lines, w, h, cInfo, cInfo), m.w-w, m.h-1-h, m.w)
	case ovLabels:
		lines := []string{""}
		for i, l := range append([]string{"todas"}, m.s.labels...) {
			check := S(" ○ ", sMuted)
			if i == 0 && m.draft == 0 || i > 0 && m.draft&(1<<(i-1)) != 0 {
				check = S(" ● ", sBrand)
			}
			lines = append(lines, line(32, i == m.row, true, check, S(l, name(i == m.row))))
		}
		return center("labels a mostrar", append(lines, ""), m.row+1, 34, cBrand)
	case ovStop:
		lines := append(m.header(kWs, id, iw), "")
		for _, l := range wrap("Se cierran sus sesiones y todo lo que esté corriendo, también un agente a mitad de su trabajo. Los archivos no cambian.", iw-4) {
			lines = append(lines, "  "+sText.Render(l))
		}
		return center("apagar", append(lines, "", "  "+keycap("⏎")+sSub.Render(" apagar   ")+keycap("esc")+sSub.Render(" cancelar"), ""), 0, iw+2, cWarn)
	case ovDelete:
		return center("borrar "+singular[k], m.deleteLines(k, id, iw), 0, iw+2, cDanger)
	case ovForm:
		title := newTitle[m.form.kind]
		if m.form.edit != "" {
			title = "editar " + singular[m.form.kind]
		}
		lines, at := m.formLines(iw)
		return center(title, append(lines, ""), at, iw+2, cBrand)
	case ovHelp:
		return center("ayuda", m.help(), 0, 64, cInfo)
	}
	return base
}

func (m model) deleteLines(k kind, id string, iw int) []string {
	lines := m.header(k, id, iw)
	para := func(s string) {
		for _, l := range wrap(s, iw-4) {
			lines = append(lines, "  "+sText.Render(l))
		}
	}
	if used := m.usedBy(k, id); len(used) > 0 {
		para("Todavía no se puede borrar: lo usan")
		n := 0
		for _, u := range used {
			// Con un filtro, lo de otras labels se cuenta sin nombrarlo.
			what, ref, _ := strings.Cut(u, " ")
			if what == "workspace" && m.wsOn(*m.ws(ref)) || what == "proyecto" && m.projOn(m.proj(ref)) {
				lines = append(lines, "    "+sWarn.Render(u))
			} else {
				n++
			}
		}
		if n > 0 {
			lines = append(lines, "    "+sWarn.Render(fmt.Sprintf("%d fuera del filtro", n)))
		}
		return append(lines, "", "  "+keycap("esc")+sSub.Render(" volver"), "")
	}
	if k == kWs {
		para("Se borran su contenedor, su carpeta y su registro en el catálogo.")
		if w := m.ws(id); w.atRisk() {
			lines = append(lines, "", rule("se perdería", iw))
			for _, r := range w.repos {
				for _, x := range r.risks() {
					lines = append(lines, "  "+sText.Render(fmt.Sprintf("%-14s", r.name))+sWarn.Render(x))
				}
			}
			return append(lines, "", "  "+sText.Render("Para borrarlo, escribe ")+sBold.Render(id), "  "+paint(iw-4, cSel, S(" "+tail(m.input, iw-7), sText), S("█", sBrand)), "")
		}
		lines = append(lines, "", "  "+sOK.Render("✓ no hay trabajo sin subir"))
	} else {
		para("Se borra del catálogo. Nadie lo usa.")
	}
	no, yes := "  cancelar  ", "  borrar  "
	off := lipgloss.NewStyle().Background(cSel).Foreground(cSub)
	onNo, onYes := lipgloss.NewStyle().Background(cSub).Foreground(cDark).Bold(true), lipgloss.NewStyle().Background(cDanger).Foreground(cDark).Bold(true)
	if m.yes {
		return append(lines, "", "  "+off.Render(no)+"  "+onYes.Render(yes), "")
	}
	return append(lines, "", "  "+onNo.Render(no)+"  "+off.Render(yes), "")
}

func (m model) formLines(iw int) (lines []string, at int) {
	f := m.form
	lines = []string{""}
	if f.kind == kProj || f.kind == kWs && f.edit == "" {
		icon := 0
		title, under := or(f.get("nombre"), "sin nombre"), ""
		if f.kind == kProj {
			fmt.Sscan(f.get("icono"), &icon)
			under = f.get("label")
		} else {
			icon = m.proj(f.get("proyecto")).icon
			under = f.get("proyecto") + " en " + f.get("servidor")
		}
		side := []string{fg(project{icon: icon}.color()).Bold(true).Render(title), sSub.Render(under), "", ""}
		for y := range iconH {
			lines = append(lines, "  "+iconRow(icon, y, m.gfx)+"  "+fit(side[y], iw-iconW-4))
		}
		lines = append(lines, "")
	}
	vw := iw - 20
	for i, x := range f.fields {
		cur := i == f.at
		st := sSub
		if cur {
			st = sBrand.Bold(true)
		}
		label := "  " + st.Render(fit(x.label, 16))
		blank := strings.Repeat(" ", 18)
		for _, it := range x.items {
			lines = append(lines, label+sText.Render(" "+tail(it, vw-2)))
			label = blank
		}
		switch {
		case x.fixed:
			lines = append(lines, label+sMuted.Render(" "+or(x.val, "esta máquina")))
		case x.kind == choice && cur:
			lines = append(lines, label+paint(vw, cSel, S("‹ ", sBrand), S(or(x.val, "elige"), sBold), S(" ›", sBrand)))
		case x.kind == choice:
			lines = append(lines, label+sText.Render(" "+or(x.val, "–")))
		case cur:
			hint := S("", sText)
			if x.val == "" {
				hint = S(" "+x.hint, fg(lipgloss.Color("#7F849C")))
			}
			lines = append(lines, label+paint(vw, cSel, S(" "+tail(x.val, vw-3), sBold), S("█", sBrand), hint))
		case x.val == "" && len(x.items) == 0:
			lines = append(lines, label+sMuted.Render(" –"))
		case x.val != "":
			lines = append(lines, label+sText.Render(" "+tail(x.val, vw-2)))
		}
		if cur {
			at = len(lines) - 1
		}
	}
	if f.err != "" {
		lines = append(lines, "", "  "+sDanger.Render("✗ "+f.err))
		at = len(lines) - 1
	}
	return lines, at
}

func (m model) help() (lines []string) {
	k := func(key, what string) { lines = append(lines, "  "+sBold.Render(fit(key, 14))+sSub.Render(what)) }
	t := func(s string) { lines = append(lines, " "+sBrand.Bold(true).Render(s)) }
	if m.b {
		t("día a día: escribe y enter")
		k("letras", "buscan un workspace o una acción")
		k("↑ ↓  enter", "elegir y abrir")
		k("ctrl+o", "abrir otra ventana")
		k("ctrl+x", "apagar")
		k("ctrl+f", "elegir labels")
	} else {
		t("día a día")
		k("j k  enter", "elegir y abrir")
		k("f", "elegir qué labels ver")
		k("/", "buscar")
		k("o", "abrir otra ventana")
	}
	t("administrar")
	k("tab", "cambiar de modalidad")
	if m.b {
		k("h j k l", "moverse entre columnas y filas")
		k("[ ]", "pestañas del detalle")
	} else {
		k("enter  esc", "abrir una ficha y volver")
	}
	k("n  e", "crear y editar, en todas las entidades")
	k("espacio", "todas las acciones, con su tecla")
	t("señales")
	k("● ○ ?", "en marcha, apagado, sin datos")
	k("◌ ✗", "en curso, falló")
	k("!  ▣", "trabajo sin subir, ventana abierta")
	return lines
}
