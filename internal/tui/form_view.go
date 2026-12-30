package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// formLabelW es el ancho de la columna de los nombres de los campos.
const formLabelW = 14

// formWindow es la ventana del formulario, con su esquina en la pantalla.
// La cabecera queda fija; si los campos no entran, se desplazan para mostrar
// el elegido.
func (m *model) formWindow(w, h int) (top string, x, y int) {
	f := m.form
	bw := min(72, w-8)
	iw := bw - 4
	title := "nuevo workspace"
	switch {
	case f.kind == formProject && f.edit == "":
		title = "nuevo proyecto"
	case adminForm(f):
		title = adminFormTitle(f)
	}
	head := m.formHeader(f, iw)
	lines, owner, active := m.formLines(f, iw)
	// Lo que ocupa el campo elegido.
	atStart, atEnd := -1, -1
	for i, o := range owner {
		if o == f.at {
			if atStart < 0 {
				atStart = i
			}
			atEnd = i
		}
	}
	room := max(3, h-4-len(head))
	from, to := 0, len(lines)
	view := append([]string{}, head...)
	var marks []mark
	if len(lines) > room {
		inner := room - 2
		f.top = min(max(f.top, 0), len(lines)-inner)
		if atStart >= 0 && atEnd-atStart+1 <= inner {
			// El campo entero a la vista.
			if atEnd >= f.top+inner {
				f.top = atEnd - inner + 1
			}
			if atStart < f.top {
				f.top = atStart
			}
		} else if active >= 0 {
			// Más alto que la ventana: a la vista, la fila del cursor.
			if active >= f.top+inner {
				f.top = active - inner + 1
			}
			if active < f.top {
				f.top = active
			}
		}
		from, to = f.top, f.top+inner
		up := ""
		if from > 0 {
			up = sMuted.Render(fmt.Sprintf("  ↑ %d más", from))
		}
		view = append(view, up)
	} else {
		f.top = 0
	}
	for i := from; i < to; i++ {
		view = append(view, lines[i])
		if owner[i] >= 0 {
			marks = append(marks, mark{len(view) - 1, "ffield", strconv.Itoa(owner[i])})
		}
	}
	if len(lines) > room {
		down := ""
		if to < len(lines) {
			down = sMuted.Render(fmt.Sprintf("  ↓ %d más", len(lines)-to))
		}
		view = append(view, down)
	}
	top, x, y = m.placeWindow(title, view, marks, bw, w, h)
	// El ícono de la cabecera, si llegó: empieza en su segunda fila.
	if raw := m.formIcon(f); raw != "" && f.loaded {
		if res, ok := m.iconOf(raw); ok && res.Image != nil {
			m.winImages = append(m.winImages, tea.Image{
				Image: res.Image, Key: "form-" + raw,
				X: x + 2, Y: y + 1, Width: bigW, Height: bigH,
			})
		}
	}
	return top, x, y
}

// formHeader es la cabecera del formulario, como en el prototipo: el ícono
// y, a su lado, el nombre y lo que se va a crear.
func (m *model) formHeader(f *form, iw int) []string {
	if f.loaded && f.kind == formTunnel {
		return tunnelFormHead(f, iw)
	}
	if !f.loaded || adminForm(f) && f.kind != formProject {
		return nil
	}
	raw := m.formIcon(f)
	color := m.iconColor(raw)
	block := fg(color).Render(strings.Repeat("█", bigW))
	if res, ok := m.iconOf(raw); ok && res.Image != nil {
		block = strings.Repeat(" ", bigW)
	}
	name := orText(f.get("nombre"), "sin nombre")
	var under, third string
	if f.kind == formProject {
		under = strings.Join(f.field("labels").items, ", ")
		third = raw
	} else {
		under = f.get("proyecto")
		if under == newProjectOpt {
			under = "un proyecto nuevo"
		}
		if t := f.get("target"); t != "" {
			under += " en " + t
		}
		third = raw
	}
	sw := iw - bigW - 3
	side := []string{fg(color).Bold(true).Render(col(name, sw)), sSub.Render(col(under, sw)), sMuted.Render(col(third, sw)), ""}
	out := []string{""}
	for r := range bigH {
		out = append(out, block+"  "+side[r])
	}
	return out
}

// formLines son las filas de los campos, de iw de ancho; owner dice de qué
// campo es cada una (len(fields) es «crear», -1 ninguno).
// active es la línea del cursor dentro del campo elegido, o -1.
func (m *model) formLines(f *form, iw int) (lines []string, owner []int, active int) {
	active = -1
	add := func(o int, l string) {
		lines = append(lines, l)
		owner = append(owner, o)
	}
	add(-1, "")
	if !f.loaded {
		if f.err != "" {
			for _, l := range wrap(f.err, iw) {
				add(-1, sDanger.Render(l))
			}
		} else {
			add(-1, sMuted.Render("Leyendo el catálogo…"))
		}
		return lines, owner, active
	}
	// Cada línea empieza con la barra del campo elegido, o con su espacio.
	vw := iw - formLabelW - 2 - barW
	bar := func(cur bool) string {
		if cur {
			return sBrand.Render("▌ ")
		}
		return "  "
	}
	for i, x := range f.fields {
		cur := i == f.at
		if i > 0 {
			add(-1, "")
		}
		st := sSub
		if cur {
			st = sBrand.Bold(true)
		}
		label := bar(cur) + st.Render(col(x.label, formLabelW)) + "  "
		blank := bar(cur) + strings.Repeat(" ", formLabelW+2)
		if cur {
			active = len(lines)
		}
		first := true
		row := func(s string) {
			if first {
				add(i, label+s)
				first = false
			} else {
				add(i, blank+s)
			}
		}
		switch {
		case x.block != "":
			for _, l := range wrap(x.block, vw) {
				row(sWarn.Render(l))
			}
		case x.fixed:
			row(sMuted.Render(orDash(x.value)))
		case x.kind == fieldChoice && cur:
			row(paint(vw, cSel, seg{"‹ ", sBrand}, seg{orText(x.value, "elige"), sBold}, seg{" ›", sBrand}))
		case x.kind == fieldChoice:
			row(sText.Render(orDash(x.value)))
		case x.kind == fieldMulti && !cur:
			// Sin el foco, una línea con lo marcado.
			if len(x.items) == 0 {
				row(sMuted.Render("ninguna"))
			} else {
				row(sText.Render(fitLeft(strings.Join(x.items, ", "), vw)))
			}
		case x.kind == fieldList && !cur:
			row(listSummary(x))
		case x.kind == fieldMulti:
			active += min(x.at, len(x.opts))
			for _, l := range multiRows(x, cur, vw) {
				row(l)
			}
			if x.open && x.at >= len(x.opts) {
				row(inputRow(x.value, x.back, x.hint, vw, "+ "))
			} else if x.open {
				row(sMuted.Render(fitLeft("+ "+orText(x.value, x.hint), vw)))
			}
		case x.kind == fieldList:
			for n, it := range x.items {
				row(sText.Render(fitLeft(fmt.Sprintf("%d. %s", n+1, it), vw)))
			}
			active = len(lines)
			row(inputRow(x.value, x.back, x.hint, vw, "+ "))
		case cur:
			row(inputRow(x.value, x.back, x.hint, vw, ""))
			// Las sugerencias del alias, debajo de lo escrito.
			for n, o := range x.opts {
				if n == x.sat {
					row(paint(vw, cSel, seg{"› " + o, sBold}))
				} else {
					row(sMuted.Render(fitLeft("  "+o, vw)))
				}
			}
		default:
			row(sText.Render(orDash(x.value)))
		}
		if x.note != "" && cur {
			for _, l := range wrap(x.note, vw) {
				row(sMuted.Render(l))
			}
		}
		if x.err != "" {
			for _, l := range wrap("✕ "+x.err, vw) {
				row(sDanger.Render(l))
			}
		}
	}
	add(-1, "")
	create := len(f.fields)
	btn := "crear"
	switch {
	case adminForm(f) && f.busy:
		btn = "guardando…"
	case adminForm(f) && f.edit != "":
		btn = "guardar"
	case f.busy && f.kind == formProject:
		btn = "creando…"
	case f.busy:
		btn = "revisando…"
	}
	if f.at == create {
		active = len(lines)
		add(create, bar(true)+strings.Repeat(" ", formLabelW+2)+lipgloss.NewStyle().Background(cBrand).Foreground(cDark).Bold(true).Render(" "+btn+" "))
	} else {
		add(create, bar(false)+strings.Repeat(" ", formLabelW+2)+sSub.Render("[ "+btn+" ]"))
	}
	// El error general es parte de «crear»: el recorrido lo deja a la vista
	// junto con el botón, también cuando el formulario no entra entero.
	if f.err != "" {
		add(create, "")
		for _, l := range wrap(f.err, iw) {
			add(create, sDanger.Render(l))
		}
	}
	return lines, owner, active
}

// multiRows son las opciones de uno de varias, una por fila, con las
// casillas del filtro de labels: [x] marcada, [ ] no; la elegida, resaltada.
func multiRows(x *formField, cur bool, w int) []string {
	if len(x.opts) == 0 {
		return []string{sMuted.Render("ninguna")}
	}
	var rows []string
	for i, o := range x.opts {
		mark := seg{"[ ] ", sMuted}
		if containsStr(x.items, o) {
			mark = seg{"[x] ", sBrand}
		}
		if cur && i == x.at {
			rows = append(rows, paint(w, cSel, mark, seg{col(o, w-4), sBold}))
			continue
		}
		rows = append(rows, mark.st.Render(mark.t)+sText.Render(col(o, w-4)))
	}
	return rows
}

// inputRow es la línea donde se escribe, con el cursor y la pista si está
// vacía.
func inputRow(value string, back int, hint string, w int, lead string) string {
	segs := append([]seg{{lead, sBrand}}, textSegs(value, back, w-len([]rune(lead))-1, sBold, cBrand)...)
	if value == "" && hint != "" {
		segs = append(segs, seg{" " + hint, sMuted})
	}
	return paint(w, cSel, segs...)
}

// barW es el ancho de la barra que marca el campo elegido.
const barW = 2

// listSummary es la lista de repositorios sin el foco, en una línea:
// cuántos tiene.
func listSummary(x *formField) string {
	switch n := len(x.items); n {
	case 0:
		return sMuted.Render("ninguno")
	case 1:
		return sText.Render("1 repositorio")
	default:
		return sText.Render(fmt.Sprintf("%d repositorios", n))
	}
}

func orDash(s string) string { return orText(s, "–") }

func orText(s, alt string) string {
	if strings.TrimSpace(s) == "" {
		return alt
	}
	return s
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// formKeys son las teclas del campo elegido, para la barra de abajo.
func (m *model) formKeys() [][2]string {
	f := m.form
	if f.busy {
		return nil
	}
	if !f.loaded {
		return [][2]string{{"esc", "cancelar"}}
	}
	x := f.current()
	var keys [][2]string
	switch {
	case x != nil && x.block != "":
		// Sin opciones que elegir.
	case x == nil && adminForm(f) && f.edit != "":
		keys = append(keys, [2]string{"enter", "guardar"})
	case x == nil:
		keys = append(keys, [2]string{"enter", "crear"})
	case x.key == "ssh" && len(x.opts) > 0:
		keys = append(keys, [2]string{"↑↓", "sugerencia"}, [2]string{"enter", "usar o seguir"})
	case x.key == "llaves":
		keys = append(keys, [2]string{"enter", "agregar"}, [2]string{"ctrl+f", "archivo"}, [2]string{"⌫", "quitar"})
	case x.key == "proyecto" && x.value == newProjectOpt:
		keys = append(keys, [2]string{"enter", "nuevo proyecto"}, [2]string{"←→", "elegir"})
	case x.kind == fieldChoice:
		keys = append(keys, [2]string{"←→", "elegir"}, [2]string{"enter", "siguiente"})
	case x.kind == fieldMulti:
		keys = append(keys, [2]string{"↑↓", "mover"})
		if x.at < len(x.opts) {
			keys = append(keys, [2]string{"espacio x", "marcar"})
		}
		if x.open && strings.TrimSpace(x.value) != "" {
			// Con algo escrito, ⏎ lo agrega aunque el cursor esté en una
			// opción; sin nada escrito, sigue al campo siguiente.
			keys = append(keys, [2]string{"enter", "agregar"})
		} else {
			keys = append(keys, [2]string{"enter", "siguiente"})
		}
	case x.kind == fieldList:
		keys = append(keys, [2]string{"enter", "agregar"}, [2]string{"ctrl+f", "carpeta"}, [2]string{"⌫", "quitar"})
	default:
		keys = append(keys, [2]string{"enter", "siguiente"})
	}
	return append(keys, [2]string{"tab", "campo"}, [2]string{"esc", "cancelar"})
}
