package main

// Prueba 5. La lista de trabajo permanece a la izquierda. El panel derecho
// sirve para consultar, filtrar o administrar sin mover el cursor de la lista.

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type drawer struct {
	panel      string
	at         int
	marked     bool
	origin     *place
	labels     uint
	lost       bool
	showLabels bool
	query      string
	search     bool
	start      int
	deleting   bool
}

func (m model) deskKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.form != nil {
		f := m.form
		next, cmd := m.keyForm(k)
		n := next.(model)
		if n.form != nil || k.String() == "esc" {
			return n, cmd
		}
		if f.workspace {
			n.drawer = drawer{}
		} else {
			// Guardar en el catálogo no equivale a elegir un filtro.
			n.focus, n.project, n.server, n.cursor = panWorkspaces, m.project, m.server, m.cursor
			n = n.settled().openProjects(f.get("nombre"))
		}
		return n, cmd
	}
	switch m.drawer.panel {
	case "filtros":
		return m.filterKey(k.String()), nil
	case "proyectos":
		return m.catalogKey(k), nil
	}
	switch k.String() {
	case "f":
		m.drawer = drawer{panel: "filtros", origin: m.here(), labels: m.on, lost: m.lost, showLabels: m.on == 0}
		m.drawer.at = max(0, slices.IndexFunc(m.options(), func(o option) bool { return o.selected }))
	case "p":
		id := m.project
		if i := m.selected(); i >= 0 {
			id = m.wss[i].project
		}
		m = m.openProjects(id)
	case "/":
		m.before, m.typing, m.cursor = m.here(), true, 0
	case "esc":
		if m.project != "" || m.server != "" {
			previous := m.here()
			m.project, m.server = "", ""
			m = m.follow(previous.chosen)
			m.save()
		}
	case "n":
		if len(m.projectIDs()) == 1 {
			m = m.openProjects("")
			m.form = m.projectForm("")
		} else {
			m.form = m.workspaceForm()
		}
	case "q", "?", "j", "k", "down", "up", "enter", "ctrl+enter", "o", "s", "d", "r", "e":
		return m.key(k)
	}
	return m, nil
}

// Los filtros se prueban en la lista real. Esc recupera el punto de
// partida por nombre, incluso si una apertura terminó en segundo plano.
type option struct {
	group, value string
	selected     bool
}

func (m model) options() []option {
	var out []option
	// Al compartir pantalla se puede filtrar por proyecto o servidor
	// sin enumerar los demás clientes.
	if m.drawer.showLabels {
		out = append(out, option{"labels", "", !m.lost && m.on == 0})
		for i, label := range m.known {
			out = append(out, option{"labels", label, m.on&(1<<i) != 0})
		}
	}
	for _, id := range m.projectIDs() {
		if id == "" || m.count(id) > 0 || id == m.project {
			out = append(out, option{"proyecto", id, m.project == id})
		}
	}
	for _, id := range m.serverIDs() {
		out = append(out, option{"servidor", id, m.server == id})
	}
	return out
}

func (m model) filterKey(key string) model {
	opts := m.options()
	d := &m.drawer
	switch key {
	case "esc", "f":
		m.project, m.server, m.on, m.lost = d.origin.project, d.origin.server, d.labels, d.lost
		m = m.follow(d.origin.chosen)
		m.drawer = drawer{}
	case "down", "j":
		d.at = min(d.at+1, len(opts)-1)
	case "up", "k":
		d.at = max(d.at-1, 0)
	case "l":
		d.showLabels = true
		d.at = max(0, slices.IndexFunc(m.options(), func(o option) bool { return o.selected }))
	case "tab":
		group := opts[d.at].group
		for opts[d.at].group == group {
			d.at = (d.at + 1) % len(opts)
		}
	case "space", "enter":
		if key == "space" || !d.marked {
			o := opts[d.at]
			switch o.group {
			case "labels":
				m.lost = false
				switch {
				case o.value == "":
					m.on = 0
				case key == "space":
					m.on ^= 1 << (d.at - 1)
				default:
					m.on = 1 << (d.at - 1)
				}
			case "proyecto":
				m.project = o.value
			case "servidor":
				m.server = o.value
			}
			m.cursor = 0
			m = m.settled().follow(d.origin.chosen)
			m.drawer.marked = true
		}
		if key == "enter" {
			m.drawer = drawer{}
			m.save()
		}
	}
	return m
}

func (m model) openProjects(id string) model {
	m.drawer = drawer{panel: "proyectos", at: max(0, slices.Index(m.projectIDs()[1:], id))}
	return m
}

func (m model) catalogIDs() []string {
	return slices.DeleteFunc(m.projectIDs()[1:], func(id string) bool {
		return !matches(id, m.drawer.query)
	})
}

func (m model) catalogKey(k tea.KeyPressMsg) model {
	d := &m.drawer
	ids := m.catalogIDs()
	key := k.String()
	if d.deleting {
		switch key {
		case "esc":
			d.deleting = false
		case "enter":
			id := ids[d.at]
			if m.input == id && m.count(id) == 0 {
				m.projects = slices.DeleteFunc(slices.Clone(m.projects), func(p project) bool { return p.id == id })
				m.flash = id + " eliminado"
				m = m.openProjects("")
			}
		case "backspace":
			m.input = m.input[:max(0, len(m.input)-1)]
		default:
			if len(k.Text) == 1 {
				m.input += k.Text
			}
		}
		return m
	}
	if d.search && key != "up" && key != "down" {
		switch key {
		case "esc":
			d.search, d.query, d.at = false, "", d.start
		case "enter":
			if len(ids) > 0 {
				m = m.openProjects(ids[d.at])
			}
		case "backspace":
			d.query, d.at = d.query[:max(0, len(d.query)-1)], 0
		default:
			if len(k.Text) == 1 {
				d.query, d.at = d.query+k.Text, 0
			}
		}
		return m
	}
	switch key {
	case "esc", "p":
		m.drawer = drawer{}
	case "down", "j":
		d.at = max(0, min(d.at+1, len(ids)-1))
	case "up", "k":
		d.at = max(0, d.at-1)
	case "/":
		d.search, d.start = true, d.at
	case "n":
		m.form = m.projectForm("")
	case "e", "d", "enter":
		if len(ids) == 0 {
			return m
		}
		id := ids[d.at]
		switch {
		case key == "e":
			m.form = m.projectForm(id)
		case key == "d":
			if m.count(id) != 0 {
				m.flash = "Tiene workspaces"
			} else {
				d.deleting, m.input = true, ""
			}
		case m.count(id) == 0:
			// Cancelar el primer workspace devuelve al proyecto, sin filtrar.
			tmp := m
			tmp.project, tmp.server = id, ""
			m.form = tmp.workspaceForm()
		default:
			previous := m.here()
			m.project, m.server, m.cursor, m.drawer = id, "", 0, drawer{}
			m = m.follow(previous.chosen)
			m.save()
		}
	}
	return m
}

func (m model) scope() string {
	var parts []string
	if m.lost {
		return "label ausente"
	}
	for i, label := range m.known {
		if m.on&(1<<i) != 0 {
			parts = append(parts, "#"+label)
		}
	}
	if m.project != "" {
		parts = append(parts, m.project)
	}
	if m.server != "" {
		parts = append(parts, "@"+m.server)
	}
	return strings.Join(parts, " · ")
}

func (m model) deskView() string {
	lw, h := max(42, m.w/2), m.h-1
	rw := m.w - lw
	visible := m.visible()
	active := m.drawer.panel == "" && m.form == nil && !m.stop && !m.confirm && !m.help
	border := cBorder
	if active {
		border = cBrand
	}
	title := "workspaces"
	if m.typing {
		title += "  / " + tail(m.filter, lw-20) + "█"
	}
	var rows []string
	if scope := m.scope(); scope != "" {
		note := ""
		if active && !m.typing && (m.project != "" || m.server != "") {
			note = "esc volver"
		}
		rows = append(rows, "  "+sBrand.Bold(true).Render(fit(scope, lw-5-len(note)))+sSub.Render(note), "")
	}
	rows = append(rows, m.workspaceRows(visible, lw-2, h-2-len(rows), active)...)
	tag := fmt.Sprintf("%d/%d", min(m.cursor+1, len(visible)), len(visible))
	left := box(title, tag, rows, lw, h, border, cText)
	right, bottom := m.deskPanel(rw, h)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" + bottom
}

func (m model) deskPanel(w, h int) (string, string) {
	switch {
	case m.form != nil, m.confirm, m.stop, m.typing:
		return m.right(w, h), m.status()
	case m.drawer.panel == "filtros":
		return m.filtersPanel(w, h)
	case m.drawer.panel == "proyectos":
		return m.projectsPanel(w, h)
	case m.help:
		lines := []string{"", "  ↑↓  j k   elegir workspace", "  /         buscar en la lista",
			"  f         filtrar la lista", "  p         gestionar proyectos", "  n         nuevo workspace",
			"  esc       quitar proyecto y servidor", "  ⏎         ir a la ventana o abrir", "  o         abrir otra ventana", "  r         revisar o reintentar",
			"  s         apagar", "  d         borrar", "", "  !         trabajo local pendiente", "  q         salir del manager"}
		return box("ayuda", "", lines, w, h, cBrand, cBrand), m.status()
	}
	var hints [][2]string
	if i := m.selected(); i >= 0 {
		ws := m.wss[i]
		switch {
		case ws.busy():
		case ws.err != "":
			hints = append(hints, [2]string{"⏎", "reintentar"})
		case ws.st == unknown:
			hints = append(hints, [2]string{"r", "reintentar"})
		case ws.windows > 0:
			hints = append(hints, [2]string{"⏎", "ir a ventana"})
		case ws.st == stopped:
			hints = append(hints, [2]string{"⏎", "arrancar y abrir"})
		default:
			hints = append(hints, [2]string{"⏎", "abrir ventana"})
		}
	}
	hints = append(hints, [2]string{"/", "buscar"}, [2]string{"f", "filtrar"}, [2]string{"p", "proyectos"},
		[2]string{"n", "nuevo"}, [2]string{"?", "ayuda"})
	if i := m.selected(); i >= 0 && m.wss[i].st == running && !m.wss[i].busy() {
		hints = append(hints, [2]string{"s", "apagar"})
	}
	return m.right(w, h), m.keyBar("yoby", cBrand, hints)
}

func (m model) filtersPanel(w, h int) (string, string) {
	var lines []string
	if !m.drawer.showLabels {
		lines = append(lines, "", section("labels", "l cambiar", w-2))
		for i, l := range m.known {
			if m.on&(1<<i) != 0 {
				lines = append(lines, "  "+sBrand.Render("● ")+sText.Render(l))
			}
		}
	}
	group, at := "", 0
	for i, o := range m.options() {
		if group != o.group {
			group = o.group
			lines = append(lines, "", section(group, "", w-2))
		}
		cur := i == m.drawer.at
		if cur {
			at = len(lines)
		}
		mark := S(" ○ ", sMuted)
		if o.selected {
			mark = S(" ● ", sBrand)
		}
		label := or(o.value, "todos")
		if group == "labels" && o.value == "" {
			label = "todas"
		}
		lines = append(lines, line(w-2, cur, true, mark, S(label, name(cur))))
	}
	action := "elegir"
	if m.drawer.marked {
		action = "aplicar"
	}
	return box("filtrar workspaces", "", window(lines, at, h-2), w, h, cBrand, cBrand),
		m.keyBar("FILTROS", cBrand, [][2]string{{"⏎", action}, {"espacio", "combinar"}, {"tab", "grupo"}, {"esc", "cancelar"}})
}

func (m model) projectsPanel(w, h int) (string, string) {
	d, ids := m.drawer, m.catalogIDs()
	title := "proyectos"
	if d.search {
		title += "  / " + tail(d.query, w-20) + "█"
	}
	var rows []string
	for i, id := range ids {
		p := m.projectOf(id)
		n := fmt.Sprint(m.count(id))
		if n == "0" {
			n = "–"
		}
		rows = append(rows, line(w-2, i == d.at, true, S(" ■ ", fg(p.color())), S(fit(id, w-21), name(i == d.at)),
			S(fit(p.label, 11), sSub), S(n, sText)))
	}
	if len(ids) == 0 {
		rows = []string{"", "  " + sSub.Render("Sin proyectos en esta selección.")}
	}
	room := max(3, h-15)
	lines := append([]string{"  " + sMuted.Render(fit("  proyecto", w-19)+"label      ws")}, window(rows, d.at, room)...)
	lines = lines[:min(len(lines), room+1)]
	action := "ver workspaces"
	hints := [][2]string{{"n", "nuevo proyecto"}, {"esc", "volver"}}
	if len(ids) > 0 {
		id := ids[d.at]
		if d.deleting {
			lines = []string{"", "  " + sBold.Render(id), "", "  El proyecto no tiene workspaces.", "",
				"  Escribe su nombre para borrarlo:", "  " + sWarn.Render(tail(m.input, w-7)+"█")}
			return box("borrar proyecto", "", lines, w, h, cDanger, cDanger),
				m.keyBar("BORRAR", cDanger, [][2]string{{"⏎", "confirmar"}, {"esc", "cancelar"}})
		}
		lines = append(lines, m.projectDetail(m.projectOf(id), w-2)...)
		if m.count(id) == 0 {
			action = "crear workspace"
			lines = append(lines, "", "  "+sSub.Render("Todavía no tiene workspaces."))
		} else {
			lines = append(lines, "", section("workspaces", "", w-2))
			for _, ws := range m.wss {
				if ws.project == id {
					lines = append(lines, "  "+sText.Render(fit(ws.name, w-16))+sSub.Render(ws.target))
				}
			}
		}
		hints = [][2]string{{"⏎", action}, {"n", "nuevo proyecto"}, {"e", "editar"}, {"esc", "volver"}}
		if m.count(id) == 0 {
			hints = append(hints, [2]string{"d", "borrar"})
		}
		hints = append(hints, [2]string{"/", "buscar"})
	}
	if d.search {
		hints = [][2]string{{"⏎", "seleccionar"}, {"esc", "cancelar"}}
	}
	return box(title, "", lines, w, h, cBrand, cBrand), m.keyBar("PROYECTOS", cBrand, hints)
}

func (m model) deskSample(scene string) model {
	switch scene {
	case "proyectos":
		return m.openProjects("pagos")
	case "proyecto-vacio":
		return m.openProjects("facturas")
	case "filtros":
		m.drawer = drawer{panel: "filtros", origin: m.here(), at: 1, showLabels: true}
		return m.filterKey("space")
	case "filtrado":
		m.on = 1
		m = m.follow("api-pagos")
	}
	return m
}
