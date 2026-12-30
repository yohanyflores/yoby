package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// adminWidths son los anchos del panel, la lista y la ficha, como en el
// prototipo elegido.
func adminWidths(w int) (nw, lw, dw int) {
	nw = 16
	lw = max(24, min(34, w/4))
	return nw, lw, w - nw - lw
}

// adminView son las tres columnas de administrar.
func (m *model) adminView(w, h int) (string, []tea.Image) {
	nw, lw, dw := adminWidths(w)
	panel := m.adminPanel(nw, h)
	list, images := m.adminList(lw, h, nw)
	var detail string
	var more []tea.Image
	switch {
	case m.ficha != nil:
		detail, more = m.fichaBox(dw, h, nw+lw)
	case m.adm.kind == kindWorkspaces:
		detail, more = m.previewBox(dw, h, nw+lw)
	default:
		detail, more = m.adminDetail(dw, h, nw+lw)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, panel, list, detail), append(images, more...)
}

// focusColor es el borde de la columna con el foco.
func (m *model) focusColor(col int) color.Color {
	if m.adm.col == col && m.mode == modeAdmin {
		return cBrand
	}
	return cBorder
}

// adminPanel es el panel con las entidades, por grupos y sin cantidades.
func (m *model) adminPanel(w, h int) string {
	inner := w - 2
	var lines []string
	y := 2
	for gi, g := range adminGroups {
		if gi > 0 {
			lines = append(lines, "")
			y++
		}
		lines = append(lines, " "+sMuted.Render(g.name))
		y++
		for _, k := range g.kinds {
			st := sSub
			if k == m.adm.kind {
				st = sBrand.Bold(true)
			}
			m.addHit(0, w, y, y, "akind", strconv.Itoa(int(k)))
			lines = append(lines, admLine(inner, k == m.adm.kind, m.adm.col == 0 && m.mode == modeAdmin, seg{" " + k.String(), st}))
			y++
		}
	}
	return box("", "", lines, w, h, m.focusColor(0))
}

// adminList es la lista de la entidad elegida, con cuántos muestra: una
// fila por línea como en el prototipo, o en dos líneas (adminPer).
func (m *model) adminList(w, h, x0 int) (string, []tea.Image) {
	inner := w - 2
	a := &m.adm
	rows := m.adminRows(a.kind)
	all := m.adminAll(a.kind)
	var lines []string
	var images []tea.Image
	title := a.kind.String()
	if a.searching {
		title = "/ " + textMark(a.query, a.queryBack, w-10)
	} else if a.query != "" {
		title = "/ " + a.query
	}
	msg := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, inner-2) {
			lines = append(lines, "  "+st.Render(l))
		}
	}
	switch {
	case a.kind != kindWorkspaces && !m.ad.loaded && m.ad.err == nil:
		msg(sMuted, "Leyendo el catálogo…")
	case a.kind != kindWorkspaces && m.ad.err != nil:
		msg(sDanger, m.adminErrText())
	case len(all) == 0:
		msg(sSub, map[adminKind]string{kindWorkspaces: "No hay workspaces a la vista.", kindProjects: "No hay proyectos a la vista.", kindTargets: "No hay servidores a la vista.",
			kindAgents: "No hay agentes definidos.", kindIdentities: "No hay identidades a la vista."}[a.kind])
		if a.kind != kindAgents {
			lines = append(lines, "", "  "+keycap("n")+sSub.Render(map[adminKind]string{kindWorkspaces: " crea uno", kindProjects: " crea el primero", kindTargets: " crea el primero", kindIdentities: " crea la primera"}[a.kind]))
		}
	case len(rows) == 0:
		msg(sMuted, "nada coincide")
	}
	sel := m.adminSel()
	at := slices.Index(rows, sel)
	room := max(1, h-2-len(lines))
	per := m.adminPer(a.kind, len(all), room)
	from, to := scrollRows(len(rows), at, room, per)
	if from > 0 {
		lines = append(lines, sMuted.Render(fmt.Sprintf("  ↑ %d más", from)))
	}
	focus := a.col == 1 && m.mode == modeAdmin
	for _, id := range rows[from:to] {
		cur := id == sel
		y := 2 + len(lines)
		// La zona del mouse abarca las líneas de la fila.
		m.addHit(x0, x0+w, y, y+per-1, "arow", id)
		if per == 2 {
			top, bottom, img := m.adminRowTwo(a.kind, id, cur, inner-1, x0+1+1, len(lines)+1)
			if img != nil {
				images = append(images, *img)
			}
			lines = append(lines, admLine(inner, cur, focus, top...), admLine(inner, cur, focus, bottom...))
			continue
		}
		segs, img := m.adminRowSegs(a.kind, id, cur, inner-1, x0+1+1, len(lines)+1)
		if img != nil {
			images = append(images, *img)
		}
		lines = append(lines, admLine(inner, cur, focus, segs...))
	}
	if to < len(rows) {
		lines = append(lines, sMuted.Render(fmt.Sprintf("  ↓ %d más", len(rows)-to)))
	}
	tag := ""
	if len(all) > 0 {
		tag = fmt.Sprintf("%d de %d", len(rows), len(all))
	}
	return box(title, tag, lines, w, h, m.focusColor(1)), images
}

// tallTerm es el alto de terminal desde el que las listas de workspaces y
// proyectos van en dos líneas aunque no entren enteras.
const tallTerm = 36

// adminPer son las líneas de cada fila de la lista de k, con n elementos a
// la vista sin la búsqueda (así buscar no cambia la forma) y room líneas
// para las filas: dos en workspaces y proyectos si la lista entra entera así
// o si la terminal es alta; si no, una.
func (m *model) adminPer(k adminKind, n, room int) int {
	if (k == kindWorkspaces || k == kindProjects) && (2*n <= room || m.height >= tallTerm) {
		return 2
	}
	return 1
}

// scrollRows es scroll para filas de per líneas en room líneas: las de
// «↑/↓ n más» ocupan una línea cada una.
func scrollRows(n, at, room, per int) (from, to int) {
	if per == 1 {
		return scroll(n, at, room)
	}
	if n*per <= room {
		return 0, n
	}
	r := max(1, (room-2)/per)
	at = min(max(at, 0), n-1)
	from = min(max(0, at-r+1), n-r)
	return from, from + r
}

// adminRowTwo son las dos líneas de una fila de workspaces o proyectos: el
// ícono intermedio, y a su lado, arriba, el estado y el nombre, y abajo, sus
// datos; lo que no entra se corta con «…». x e y son donde va la fila,
// después de la marca del elegido.
func (m *model) adminRowTwo(k adminKind, id string, cur bool, room, x, y int) (top, bottom []seg, _ *tea.Image) {
	nameSt := sText
	if cur {
		nameSt = sBold
	}
	var raw string
	var l1, l2 []seg
	var right seg
	switch k {
	case kindWorkspaces:
		e := m.entries[id]
		if e == nil {
			return []seg{{" " + id, nameSt}}, nil, nil
		}
		mark, _, st := m.stateLook(e)
		raw = m.wsIcon(e)
		l1 = []seg{{mark + " ", st}, {id, nameSt}}
		if e.window {
			l1 = append(l1, seg{" ▣", sInfo})
		}
		if prod := productionMark(e); prod != nil {
			l1 = append(l1, seg{" ", sText}, prod[0])
		}
		l2 = []seg{{e.project + " · " + e.target, sMuted}}
	case kindProjects:
		p := m.admProjectItem(id)
		if p == nil {
			return []seg{{" " + id, nameSt}}, nil, nil
		}
		raw = p.Icon
		visible, _ := split(p.Workspaces, m.admWsShown)
		l1, right = []seg{{id, nameSt}}, seg{itoa(len(visible)) + " ws", sMuted}
		repos, sep := reposCount(len(p.Repositories)), ""
		if labels := m.admLabels(p.Labels); len(labels) > 0 {
			l2, sep = []seg{{strings.Join(labels, ", "), sInfo}}, " · "
		}
		l2 = append(l2, seg{sep + repos, sMuted})
	default:
		return []seg{{" " + id, nameSt}}, nil, nil
	}
	icon, img := m.midIcon(raw, x+1, y)
	text := room - midW - 2
	// La cuenta a la derecha del nombre, o al final de la segunda línea si
	// no entra junto a él.
	if right.t != "" {
		if gap := text - width(l1...) - width(right); gap >= 1 {
			l1 = append(l1, seg{strings.Repeat(" ", gap), sText}, right)
		} else {
			l2 = append(l2, seg{"  ", sMuted}, right)
		}
	}
	top = append([]seg{{" ", sText}, icon[0], {" ", sText}}, l1...)
	bottom = append([]seg{{" ", sText}, icon[1], {" ", sText}}, l2...)
	return top, bottom, img
}

// reposCount es «sin repos», «1 repo» o «N repos»: en 80 columnas
// «repositorios» no entra.
func reposCount(n int) string {
	switch n {
	case 0:
		return "sin repos"
	case 1:
		return "1 repo"
	}
	return itoa(n) + " repos"
}

// admLine es una fila de una columna, como line en el prototipo: la marca
// del elegido, apagada si la columna no tiene el foco.
func admLine(w int, cur, focus bool, segs ...seg) string {
	mark, bg := seg{" ", sText}, color.Color(nil)
	if cur {
		mark = seg{"▌", sMuted}
		if focus {
			mark, bg = seg{"▌", sBrand}, cSel
		}
	}
	return paint(w, bg, append([]seg{mark}, segs...)...)
}

// adminRowSegs es una fila de la lista: el estado, el ícono si lo hay, el
// identificador y sus notas. x e y son donde iría el ícono.
func (m *model) adminRowSegs(k adminKind, id string, cur bool, room, x, y int) ([]seg, *tea.Image) {
	nameSt := sText
	if cur {
		nameSt = sBold
	}
	switch k {
	case kindWorkspaces:
		e := m.entries[id]
		if e == nil {
			return []seg{{id, nameSt}}, nil
		}
		mark, _, st := m.stateLook(e)
		icon, img := m.smallIcon(m.wsIcon(e), x+2, y)
		segs := []seg{{mark + " ", st}, icon, {id, nameSt}}
		if e.window {
			segs = append(segs, seg{" ▣", sInfo})
		}
		if prod := productionMark(e); prod != nil {
			segs = append(segs, seg{" ", sText}, prod[0])
		}
		// El proyecto y el target, o solo el target si no entran: la ficha
		// los dice siempre.
		if both := (seg{"  " + e.project + " · " + e.target, sMuted}); width(append(segs, both)...) <= room {
			return append(segs, both), img
		}
		return append(segs, seg{"  " + e.target, sMuted}), img
	case kindTargets:
		mark, text, st := m.targetStatus(id)
		segs := []seg{{mark + " ", st}, {id, nameSt}, {"  " + text, st}}
		// Esta máquina o el alias, si entran: la ficha los dice siempre.
		var where seg
		if t := m.admTarget(id); t != nil && t.ThisMachine {
			where = seg{" · esta máquina", sInfo}
		} else if t != nil && t.SSH != "" && t.SSH != id {
			where = seg{" · " + t.SSH, sMuted}
		}
		if where.t != "" && width(append(segs, where)...) <= room {
			segs = append(segs, where)
		}
		return segs, nil
	case kindProjects:
		return m.projectRowSegs(id, nameSt, room, x, y)
	case kindAgents:
		return m.agentRowSegs(id, nameSt, room), nil
	case kindProfile:
		return m.profileRowSegs(nameSt, room), nil
	case kindIdentities:
		segs := []seg{{" ", sText}, {id, nameSt}}
		i := m.admIdentity(id)
		if i != nil && missingKeys(i) {
			segs = append(segs, seg{" ! llaves", sWarn})
		}
		if i != nil && i.Git != nil {
			// El nombre y el correo de git, o solo el nombre si no entran.
			if both := (seg{"  " + i.Git.Name + " <" + i.Git.Email + ">", sMuted}); width(append(segs, both)...) <= room {
				segs = append(segs, both)
			} else {
				segs = append(segs, seg{"  " + i.Git.Name, sMuted})
			}
		}
		return segs, nil
	}
	return []seg{{id, nameSt}}, nil
}

// missingKeys dice si a la identidad le falta alguna llave en esta máquina,
// o no tiene ninguna.
func missingKeys(i *commands.IdentityListItem) bool {
	if len(i.Keys) == 0 {
		return true
	}
	return slices.ContainsFunc(i.Keys, func(k commands.IdentityKey) bool { return !k.Exists })
}

// adminDetail es la ficha de un proyecto, un servidor, un agente o una
// identidad, con las imágenes que van encima.
func (m *model) adminDetail(w, h, x0 int) (string, []tea.Image) {
	inner := w - 2
	id := m.adminSel()
	if id == "" {
		return box("", "", nil, w, h, m.focusColor(2)), nil
	}
	var images []tea.Image
	var head []string
	switch m.adm.kind {
	case kindTargets:
		t := m.admTarget(id)
		where := "otra máquina"
		if t.ThisMachine {
			where = "esta máquina"
		}
		alias := "sin alias SSH"
		if t.SSH != "" {
			alias = "alias SSH " + t.SSH
		}
		head = []string{sBold.Render(id), sInfo.Render(where), sSub.Render(alias), sMuted.Render("raíz " + t.Root)}
	case kindIdentities:
		i := m.admIdentity(id)
		git := sMuted.Render("sin identidad de git")
		if i.Git != nil {
			git = sSub.Render("git: " + i.Git.Name + " <" + i.Git.Email + ">")
		}
		head = []string{sBold.Render(id), git}
	case kindProjects:
		if p := m.admProjectItem(id); p != nil {
			head = m.projectHead(p)
			// El ícono grande, con la cabecera a su lado, como la vista
			// previa de un workspace.
			icon, img := m.bigIcon(p.Icon, x0+2, 2)
			if img != nil {
				images = append(images, *img)
			}
			head[0] = fg(m.iconColor(p.Icon)).Bold(true).Render(p.ID)
			for len(head) < bigH {
				head = append(head, "")
			}
			for i := range head {
				if i < bigH {
					head[i] = icon[i] + "  " + head[i]
				} else {
					head[i] = strings.Repeat(" ", bigW+2) + head[i]
				}
			}
		}
	case kindAgents:
		head = m.agentHead(id)
	case kindProfile:
		head = m.profileHead()
	}
	lines := []string{""}
	for _, l := range head {
		lines = append(lines, " "+fit(l, inner-2))
	}
	lines = append(lines, "")
	// Las pestañas.
	y, x := 2+len(lines), x0+2
	var tabs []seg
	// Sin lugar para todas, sin los espacios de cada una y, si aun así no
	// entran, con los nombres cortos.
	names := m.adm.kind.tabs()
	pad, total := " ", 0
	for _, t := range names {
		total += lipgloss.Width(t) + 3
	}
	if total > inner-2 {
		pad = ""
		if short := m.adm.kind.shortTabs(); short != nil && total-2*len(names) > inner-2 {
			names = short
		}
	}
	for i, t := range names {
		st := sSub
		if i == m.adm.tab {
			st = lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true)
		}
		label := pad + t + pad
		m.addHit(x, x+lipgloss.Width(label), y, y, "atab", strconv.Itoa(i))
		tabs = append(tabs, seg{label, st}, seg{" ", sText})
		x += lipgloss.Width(label) + 1
	}
	lines = append(lines, " "+paint(inner-2, nil, tabs...), " "+sMuted.Render(strings.Repeat("─", max(0, inner-2))))
	body := m.adminTabBody(inner - 3)
	room := max(1, h-2-len(lines))
	sel := -1
	var from, to int
	if m.adm.kind.rowTab(m.adm.tab) {
		sel = m.adm.row
		from, to = scroll(len(body), max(sel, 0), room)
	} else {
		// Las demás pestañas no eligen filas: ↑↓ las recorren, y row es la
		// primera a la vista.
		from, to = scrollFrom(len(body), m.adm.row, room)
		m.adm.row = from
	}
	if from > 0 {
		lines = append(lines, sMuted.Render(fmt.Sprintf("  ↑ %d más", from)))
	}
	for i := from; i < to; i++ {
		l := body[i]
		if i == sel && m.adm.col == 2 && len(m.adminFichaRows()) > 0 {
			lines = append(lines, paint(inner, cSel, seg{"▌ ", sBrand}, seg{l, sText}))
			continue
		}
		lines = append(lines, "  "+l)
	}
	if to < len(body) {
		lines = append(lines, sMuted.Render(fmt.Sprintf("  ↓ %d más", len(body)-to)))
	}
	return box(m.adm.kind.singular(), "", lines, w, h, m.focusColor(2)), images
}

// adminTabBody son las filas de la pestaña elegida de la ficha.
func (m *model) adminTabBody(w int) []string {
	id := m.adminSel()
	var out []string
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	switch {
	case m.adm.kind == kindProjects:
		return m.projectTabBody(w)
	case m.adm.kind == kindAgents:
		return m.agentTabBody(w)
	case m.adm.kind == kindProfile:
		return m.profileTabBody(w)
	case m.adm.kind == kindTargets && m.adm.tab == 0:
		c := m.checks[id]
		switch {
		case c != nil && c.running:
			add(sInfo, "probando…")
		case c != nil && c.res != nil:
			for _, it := range c.res.Checks {
				switch it.Status {
				case commands.TargetCheckOK:
					out = append(out, sOK.Render("✓ ")+sText.Render(it.Name))
				case commands.TargetCheckFailed:
					out = append(out, sDanger.Render("✕ ")+sText.Render(it.Name))
					for _, l := range wrap(m.adminPrivate(it.Message, it.Code, false, "yoby target check "+id), w-2) {
						out = append(out, "  "+sDanger.Render(l))
					}
				default:
					out = append(out, sMuted.Render("· "+it.Name+" sin comprobar"))
				}
			}
		case c != nil && c.fail != nil:
			add(sDanger, m.adminPrivate(c.fail.message, c.fail.code, c.fail.catalog, "yoby target check "+id))
		default:
			add(sMuted, "sin probar")
		}
		out = append(out, "")
		if m.canCheckInTerminal(id) {
			add(sSub, "t la repite con la terminal, por si pide algo.")
		}
		if c == nil || !c.running {
			add(sMuted, "r prueba la conexión: docker, compose y git.")
		}
	case m.adm.kind == kindTargets:
		t := m.admTarget(id)
		rows := m.adminFichaRows()
		_, hidden := split(t.Workspaces, m.admWsShown)
		for _, ws := range rows {
			if e := m.entries[ws]; e != nil {
				mark, text, st := m.stateLook(e)
				out = append(out, st.Render(mark+" ")+sText.Render(ws)+sMuted.Render("  "+text))
			} else {
				out = append(out, sText.Render("  "+ws))
			}
		}
		switch {
		case len(t.Workspaces) == 0:
			add(sSub, "No tiene workspaces.")
		case len(rows) == 0:
			add(sSub, "Ninguno a la vista: "+namedCount(nil, hidden)+".")
		case hidden > 0:
			add(sMuted, "y "+namedCount(nil, hidden)+".")
		}
		if len(t.Workspaces) > 0 {
			out = append(out, "")
			add(sMuted, "No se puede borrar mientras tenga workspaces.")
		}
	case m.adm.tab == 0:
		i := m.admIdentity(id)
		if len(i.Keys) == 0 {
			add(sSub, "No tiene llaves en esta máquina: e permite agregarlas.")
		}
		// Una ruta larga se parte en varias filas: se ve entera, con si
		// existe.
		for _, k := range i.Keys {
			mark, st, text := sOK.Render("✓ "), sText, k.Path
			if !k.Exists {
				mark, text = sWarn.Render("! "), k.Path+"  no existe"
			}
			for j, l := range wrap(text, max(1, w-2)) {
				if j > 0 {
					mark = "  "
				}
				if !k.Exists && strings.HasSuffix(l, "no existe") {
					l = strings.TrimSuffix(l, "no existe")
					out = append(out, mark+st.Render(l)+sWarn.Render("no existe"))
					continue
				}
				out = append(out, mark+st.Render(l))
			}
		}
	default:
		i := m.admIdentity(id)
		vp, hp := split(i.Projects, func(p string) bool { return inFilter(m.admProject(p), m.filter) })
		vw, hw := split(i.Workspaces, m.admWsShown)
		if len(i.Projects) == 0 && len(i.Workspaces) == 0 {
			add(sSub, "Ningún proyecto la permite y ningún workspace la usa.")
			break
		}
		if len(i.Projects) > 0 {
			add(sSub, "La permiten "+namedCount(vp, hp)+".")
		}
		if len(i.Workspaces) > 0 {
			add(sSub, "La usan los workspaces "+namedCount(vw, hw)+".")
		}
		out = append(out, "")
		add(sMuted, "No se puede borrar mientras algo la use.")
	}
	return out
}

// adminFooter son las teclas de administrar sin ventana abierta, en el
// orden del prototipo: lo que harían ⏎ y la flecha en la columna donde se
// está, y después lo de siempre.
func (m *model) adminFooter() (keys [][2]string) {
	a := &m.adm
	if a.searching {
		return [][2]string{{"enter", "listo"}, {"↑↓", "elegir"}, {"esc", "quitar"}}
	}
	sel := m.adminSel()
	switch a.col {
	case 0:
		keys = append(keys, [2]string{"enter", "su lista"}, [2]string{"↑↓", "entidad"})
	case 1:
		if sel != "" {
			keys = append(keys, [2]string{"→", "ficha"})
		}
	case 2:
		if len(m.adminFichaRows()) > 0 && a.kind != kindAgents {
			keys = append(keys, [2]string{"enter", "ficha del workspace"})
		}
		if a.kind == kindAgents && m.agentTargetSel() != "" {
			keys = append(keys, [2]string{"espacio", "instalar o actualizar"})
		}
		keys = append(keys, [2]string{"←→", "pestañas"})
	}
	if a.query != "" {
		keys = append(keys, [2]string{"esc", "quitar búsqueda"})
	} else {
		keys = append(keys, [2]string{"esc", "volver"})
	}
	if a.kind == kindTargets && sel != "" && !m.checking(sel) {
		keys = append(keys, [2]string{"r", "probar"})
	}
	if a.kind == kindTargets && m.canCheckInTerminal(sel) {
		keys = append(keys, [2]string{"t", "terminal"})
	}
	if a.kind == kindAgents {
		keys = append(keys, [2]string{"r", "consultar"})
		if _, ok := m.canAgentTerm(); ok {
			keys = append(keys, [2]string{"t", "terminal"})
		}
	}
	keys = append(keys, [2]string{"f", "labels"})
	if a.kind != kindAgents {
		keys = append(keys, [2]string{"n", "crear"})
	}
	if a.kind != kindWorkspaces && a.kind != kindAgents && sel != "" {
		keys = append(keys, [2]string{"e", "editar"})
	}
	return append(keys, [2]string{"/", "buscar"}, [2]string{"J K", "entidad"}, [2]string{"tab", "día a día"}, [2]string{"?", "ayuda"})
}

// adminClick responde a un clic en administrar sin ventana abierta; done
// dice si lo atendió.
func (m *model) adminClick(x, y int) (tea.Cmd, bool) {
	if h, ok := m.hitAt(x, y, "akind"); ok {
		k, _ := strconv.Atoi(h.id)
		cmd := m.adminKind(adminKind(k))
		m.adm.col = 1
		return cmd, true
	}
	if h, ok := m.hitAt(x, y, "arow"); ok {
		m.adm.searching = false
		if m.adm.sel[m.adm.kind] != h.id {
			m.closeFicha()
			m.adm.sel[m.adm.kind], m.adm.tab, m.adm.row = h.id, 0, 0
		}
		m.adm.col = 1
		now := m.now()
		double := m.lastClick.id == "arow:"+h.id && now.Sub(m.lastClick.at) < doubleClick
		m.lastClick.id, m.lastClick.at = "arow:"+h.id, now
		if double {
			m.lastClick.id = ""
			return m.adminOpenFicha(), true
		}
		return nil, true
	}
	if h, ok := m.hitAt(x, y, "atab"); ok {
		i, _ := strconv.Atoi(h.id)
		m.adm.col, m.adm.tab, m.adm.row = 2, i, 0
		return nil, true
	}
	return nil, false
}

// closeAdminWsFicha cierra la ficha de un workspace si la lista eligió otro.
func (m *model) closeAdminWsFicha() {
	if f := m.ficha; f != nil && m.adm.jump == nil && f.ws != m.adminWs() {
		m.closeFicha()
	}
}

// scrollFrom es la parte de una lista de n filas que entra en room, desde la
// fila top, o desde la última que deja la pantalla llena; con lugar para las
// líneas de «más».
func scrollFrom(n, top, room int) (from, to int) {
	room = max(1, room)
	if n <= room {
		return 0, n
	}
	room = max(1, room-2)
	from = min(max(0, top), n-room)
	return from, from + room
}
