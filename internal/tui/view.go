package tui

import (
	"fmt"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yohanyflores/yoby/internal/commands"
)

// seg es un trozo de texto con su estilo.
type seg struct {
	t  string
	st lipgloss.Style
}

// paint dibuja los trozos en una fila de ancho w, con fondo bg si lo hay.
// Un trozo con fondo propio, como una tecla o el nombre de yoby, lo conserva.
func paint(w int, bg color.Color, segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		st := s.st
		if _, own := st.GetBackground().(lipgloss.NoColor); bg != nil && own {
			st = st.Background(bg)
		}
		b.WriteString(st.Render(s.t))
	}
	out := b.String()
	if lipgloss.Width(out) > w {
		out = ansi.Truncate(out, max(0, w), "…")
	}
	fill := strings.Repeat(" ", max(0, w-lipgloss.Width(out)))
	if bg != nil {
		fill = lipgloss.NewStyle().Background(bg).Render(fill)
	}
	return out + fill
}

// width es el ancho de los trozos.
func width(segs ...seg) int {
	n := 0
	for _, s := range segs {
		n += lipgloss.Width(s.t)
	}
	return n
}

func fit(s string, w int) string { return paint(max(0, w), nil, seg{s, lipgloss.NewStyle()}) }

// col corta o rellena s a w celdas.
func col(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

func box(title, tag string, body []string, w, h int, bc color.Color) string {
	b, inner := fg(bc), w-2
	title = ansi.Truncate(title, max(0, inner-4), "…")
	top := b.Render("╭" + strings.Repeat("─", inner) + "╮")
	if title != "" {
		top = b.Render("╭─ ") + fg(bc).Bold(true).Render(title) + b.Render(" "+strings.Repeat("─", max(0, inner-3-lipgloss.Width(title)))+"╮")
	}
	out := []string{top}
	for i := range h - 2 {
		l := ""
		if i < len(body) {
			l = body[i]
		}
		out = append(out, b.Render("│")+fit(l, inner)+b.Render("│"))
	}
	bottom := b.Render("╰" + strings.Repeat("─", inner) + "╯")
	if tag != "" {
		bottom = b.Render("╰"+strings.Repeat("─", max(0, inner-lipgloss.Width(tag)-3))+" ") + sMuted.Render(tag) + b.Render(" ─╯")
	}
	return strings.Join(append(out, bottom), "\n")
}

// over dibuja top encima de base, con la esquina en (x, y).
func over(base, top string, x, y, w int) string {
	lines := strings.Split(base, "\n")
	for i, t := range strings.Split(top, "\n") {
		if y+i < 0 || y+i >= len(lines) {
			continue
		}
		l := lines[y+i]
		lines[y+i] = ansi.Cut(l, 0, x) + "\x1b[m" + t + "\x1b[m" + ansi.Cut(l, x+lipgloss.Width(t), w)
	}
	return strings.Join(lines, "\n")
}

// dim apaga todo menos la barra de abajo: el texto, sin estilos, en el color
// de los bordes.
func dim(screen string, w int) string {
	lines := strings.Split(screen, "\n")
	for i := range lines[:len(lines)-1] {
		lines[i] = fg(cBorder).Render(col(ansi.Strip(lines[i]), w))
	}
	return strings.Join(lines, "\n")
}

// wrap parte s en filas de w celdas: por palabras y, si una no entra, dentro
// de ella (un URL largo no se pierde en «…»).
func wrap(s string, w int) []string { return strings.Split(ansi.Wrap(s, max(1, w), ""), "\n") }

// stateLook es cómo se ve un estado: su marca, su texto y su color.
func (m *model) stateLook(e *entry) (mark, text string, st lipgloss.Style) {
	if e.action != nil {
		switch e.action.kind {
		case actionStop:
			return "◑", "apagando…", sWarn
		case actionCreate:
			return "◐", "creándose…", sInfo
		case actionDelete:
			return "◑", "borrándose…", sDanger
		case actionUpgrade:
			return "◐", "cambiando su experiencia…", sInfo
		}
		return "◐", "abriéndose…", sInfo
	}
	if e.pending != nil {
		return "✕", "sin crear", sDanger
	}
	switch e.state {
	case commands.WorkspaceRunning:
		return "●", "en marcha", sOK
	case commands.WorkspaceStopped:
		return "○", "apagado", sMuted
	case commands.WorkspaceNotCreated:
		return "◌", "sin contenedor", sMuted
	case commands.WorkspaceForeign:
		return "◆", "contenedor ajeno", sWarn
	case commands.WorkspaceUnknown:
		return "?", "sin respuesta", sDanger
	}
	if st := m.targets[e.target]; st != nil && st.querying && !st.answered {
		return "·", "consultando…", sMuted
	}
	if st := m.targets[e.target]; st != nil && st.err != nil {
		return "?", "sin respuesta", sDanger
	}
	return "·", "sin consultar", sMuted
}

// windowMark es la columna de la ventana en la fila: `▣` si tiene una
// abierta en este host (ADR-0041).
func windowMark(e *entry) seg {
	if e.window {
		return seg{"▣ ", sInfo}
	}
	return seg{"  ", sText}
}

// productionMark es la señal de un túnel de producción abierto en la fila de
// un workspace, en rojo; sin ninguno, vacía.
func productionMark(e *entry) []seg {
	if len(e.inProduction()) == 0 {
		return nil
	}
	return []seg{{"PROD", productionStyle()}, {" ", sText}}
}

// ago dice hace cuánto, corto para la lista o largo para la vista previa.
func ago(now, t time.Time, short bool) string {
	if t.IsZero() {
		if short {
			return "—"
		}
		return "nunca"
	}
	d := now.Sub(t)
	unit := func(n int, s, l string) string {
		if short {
			return fmt.Sprintf("%d %s", n, s)
		}
		return fmt.Sprintf("hace %d %s", n, l)
	}
	switch {
	case d < time.Minute:
		if short {
			return "ya"
		}
		return "recién"
	case d < time.Hour:
		return unit(int(d/time.Minute), "min", "min")
	case d < 24*time.Hour:
		return unit(int(d/time.Hour), "h", "h")
	case d < 48*time.Hour:
		return "ayer"
	default:
		return unit(int(d/(24*time.Hour)), "d", "días")
	}
}

func (m *model) View() tea.View {
	content, images := m.render()
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "yoby"
	v.Images = images
	// Clics y rueda; para seleccionar texto, shift con el arrastre.
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// render es la pantalla y las imágenes que van encima.
func (m *model) render() (string, []tea.Image) {
	w, h := m.width, m.height
	m.hits, m.footY, m.cover, m.winImages = m.hits[:0], h-1, rect{}, nil
	if w == 0 || h == 0 {
		return "", nil
	}
	if m.tooSmall() {
		msg := []string{
			sBold.Render("La terminal es muy chica para el manager."),
			sSub.Render(fmt.Sprintf("Agrándala a %d×%d como mínimo; ahora tiene %d×%d.", minWidth, minHeight, w, h)),
			"",
			keycap("q") + sSub.Render(" salir"),
		}
		if m.mode == modeQuit {
			// La pregunta de salir, aunque no entre su ventana.
			if m.quitting {
				msg[3] = sSub.Render(fmt.Sprintf("Esperando %d en curso…", m.opening()))
			} else {
				msg[3] = sSub.Render(fmt.Sprintf("Hay %d en curso: ", m.opening())) + keycap("e") + sSub.Render(" esperar y salir  ") +
					keycap("c") + sSub.Render(" cancelar y salir  ") + keycap("esc") + sSub.Render(" no salir")
			}
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, strings.Join(msg, "\n")), nil
	}
	// La ventana va primero: las imágenes que tapa no se dibujan.
	top, ox, oy := m.window(w, h)
	if top != "" {
		m.cover = rect{ox, oy, ox + lipgloss.Width(top), oy + lipgloss.Height(top)}
	}
	head := m.header(w)
	foot := m.footer(w)
	bodyH := h - 2
	var body string
	var images []tea.Image
	switch {
	case !m.loaded:
		body = m.message(w, bodyH, "", []string{sSub.Render("Leyendo el catálogo…")})
	case m.loadErr != nil:
		body = m.message(w, bodyH, "catálogo", m.catalogProblem(w-6))
	case m.adminOn:
		// Administrar, también sin proyectos ni workspaces.
		body, images = m.adminView(w, bodyH)
	case m.empty:
		body = m.message(w, bodyH, "workspaces", m.emptyCatalog())
	case len(m.forgotten) > 0:
		body = m.message(w, bodyH, "workspaces", []string{
			sWarn.Render("Ninguna label del último filtro existe en el catálogo:"),
			sText.Render(strings.Join(m.forgotten, ", ")),
			"",
			sSub.Render("Pulsa ") + keycap("f") + sSub.Render(" para elegir otro filtro."),
		})
	default:
		body, images = m.dayView(w, bodyH)
	}
	screen := head + "\n" + body + "\n" + foot
	if top != "" {
		// Lo de atrás se apaga para no competir con la ventana, y sus
		// íconos se quitan, como en el prototipo.
		screen = over(dim(screen, w), top, ox, oy, w)
		images = nil
	}
	// Las de la ventana van encima de lo que tapa.
	images = append(images, m.winImages...)
	for i := range images {
		images[i].Y++ // por la barra de arriba
	}
	return screen, images
}

// message es un recuadro con un texto, en vez de la lista.
func (m *model) message(w, h int, title string, lines []string) string {
	var body []string
	pad := max(0, (h-2-len(lines))/2)
	for range pad {
		body = append(body, "")
	}
	for _, l := range lines {
		body = append(body, "  "+l)
	}
	return box(title, "", body, w, h, cBorder)
}

func (m *model) catalogProblem(w int) []string {
	e := m.loadErr
	var out []string
	switch e.Code {
	case "catalog.not_found":
		out = append(out, sWarn.Render("No hay catálogo en este host."))
		out = append(out, "", sSub.Render("Créalo o clónalo con ")+sBrand.Render("yoby init")+sSub.Render("."))
	case "catalog.invalid":
		out = append(out, sDanger.Render("El catálogo no es válido."))
		out = append(out, m.loadDetails(e.Message, w)...)
		out = append(out, "", sSub.Render("Revisa cada problema con ")+sBrand.Render("yoby catalog validate")+sSub.Render("."))
	default:
		out = append(out, sDanger.Render("No se pudo leer el catálogo."))
		out = append(out, m.loadDetails(e.Message, w)...)
		out = append(out, "", sSub.Render("Revísalo con ")+sBrand.Render("yoby catalog validate")+sSub.Render(", o créalo con ")+sBrand.Render("yoby init")+sSub.Render("."))
	}
	return out
}

// loadDetails es el detalle de por qué no se leyó el catálogo. Con un filtro
// recordado no se muestra: nombraría lo que el filtro oculta.
func (m *model) loadDetails(msg string, w int) []string {
	if m.hideDetails {
		return []string{sSub.Render("Con un filtro de labels recordado, el detalle no se muestra aquí.")}
	}
	var out []string
	for _, l := range wrap(msg, w) {
		out = append(out, sText.Render(l))
	}
	return out
}

func (m *model) emptyCatalog() []string {
	more := sSub.Render("Con ") + keycap("espacio") + sSub.Render(" se crea también un proyecto nuevo.")
	if len(m.projects) == 0 {
		return []string{
			sBold.Render("El catálogo todavía no tiene proyectos."),
			"",
			sSub.Render("Pulsa ") + keycap("n") + sSub.Render(" para crear el primero, y después su primer workspace."),
		}
	}
	return []string{
		sBold.Render("El catálogo todavía no tiene workspaces."),
		"",
		sSub.Render("Pulsa ") + keycap("n") + sSub.Render(" para crear el primero."),
		more,
	}
}

// header es la barra de arriba: el filtro y los targets que no responden.
// Solo nombra lo que queda a la vista.
func (m *model) header(w int) string {
	left := []seg{{" yoby ", lipgloss.NewStyle().Background(cBrand).Foreground(cDark).Bold(true)}, {" ", sText}}
	// Los dos modos, con el que está a la vista resaltado, y la tecla que
	// pasa de uno al otro, como en el prototipo.
	if m.listReady() {
		on := lipgloss.NewStyle().Background(cSel).Foreground(cText).Bold(true)
		day, admin := seg{" día a día ", on}, seg{" administrar ", sMuted}
		if m.adminOn {
			day, admin = seg{" día a día ", sMuted}, seg{" administrar ", on}
		}
		// Un clic en un modo pasa a él, como tab (y en tab, al otro).
		x := width(left...)
		m.addHit(x, x+width(day), 0, 0, "mode", "day")
		x += width(day)
		m.addHit(x, x+width(admin), 0, 0, "mode", "admin")
		x += width(admin)
		m.addHit(x, x+width(seg{" tab ", sBrand}), 0, 0, "mode", "tab")
		left = append(left, day, admin, seg{" tab ", sBrand}, seg{" ", sText})
	}
	if len(m.filter) > 0 {
		left = append(left, seg{"labels: ", sSub}, seg{strings.Join(m.filter, ", "), sBrand})
	} else if m.listReady() && !m.empty {
		left = append(left, seg{"todas las labels", sMuted})
	}
	var right []seg
	if m.listReady() && len(m.forgotten) == 0 {
		var down, asking []string
		for _, t := range m.visibleTargets() {
			st := m.targets[t]
			switch {
			case st == nil:
			case st.err != nil && !st.querying:
				down = append(down, t)
			case st.querying && !st.answered:
				asking = append(asking, t)
			}
		}
		if len(asking) > 0 {
			right = append(right, seg{"consultando " + strings.Join(asking, ", ") + "  ", sMuted})
		}
		if len(down) > 0 {
			right = append(right, seg{"✕ " + strings.Join(down, ", ") + " no responde ", sDanger})
		}
	}
	rw := min(width(right...), w/2)
	return paint(w-rw, cBar, left...) + paint(rw, cBar, right...)
}

// modeName es el modo, a la izquierda de la barra de abajo, y su color.
func (m *model) modeName() (string, color.Color) {
	switch m.mode {
	case modeSearch:
		return "BUSCAR", cInfo
	case modeMenu:
		return "MENÚ", cBrand
	case modeFilter:
		return "LABELS", cBrand
	case modeConfirmStop:
		return "APAGAR", cDanger
	case modeQuit:
		return "SALIR", cWarn
	case modeHelp:
		return "AYUDA", cInfo
	case modeFicha:
		return "FICHA", cInfo
	case modeForm:
		return "NUEVO", cBrand
	case modeDelete:
		return "BORRAR", cDanger
	case modeBatch:
		return "TODOS", cWarn
	case modeAdminConfirm:
		return "BORRAR", cDanger
	case modeImport:
		return "MISE", cBrand
	case modeTunnels:
		if m.tunnels.deleting != "" {
			return "BORRAR", cDanger
		}
		return "TÚNELES", cBrand
	case modeAdmin, modeInfo:
		if m.adm.searching || m.adm.query != "" {
			return "BUSCAR", cInfo
		}
		return "ADMIN", cBrand
	}
	if m.adminOn {
		return "ADMIN", cBrand
	}
	// Con la búsqueda puesta sigue siendo BUSCAR hasta que esc la quite.
	if m.search != "" {
		return "BUSCAR", cInfo
	}
	return "DÍA", cBrand
}

// keyName es cómo se ve una tecla en las barras y el menú.
func keyName(k string) string {
	if k == "enter" {
		return "⏎"
	}
	return k
}

// footer es la barra de abajo, con las teclas que valen ahora. Si no
// entran todas, quedan las primeras y `espacio`, cuyo menú tiene el resto.
func (m *model) footer(w int) string {
	type k struct{ key, what string }
	var keys []k
	var lead []seg
	more := false
	if m.listReady() && (!m.empty || m.mode != modeList) && len(m.forgotten) == 0 {
		name, c := m.modeName()
		lead = []seg{{" " + name + " ", lipgloss.NewStyle().Background(c).Foreground(cDark).Bold(true)}, {" ", sText}}
	}
	switch {
	case m.mode == modeFilter && len(m.catalogLabels()) == 0:
		keys = append(keys, k{"enter", "quitar filtro"}, k{"esc", "volver"})
	case m.mode == modeFilter:
		keys = append(keys, k{"espacio x", "marcar"}, k{"enter", "aplicar"}, k{"esc", "descartar"}, k{"↑↓", "mover"})
	case m.listReady() && m.empty && len(m.forgotten) == 0 && m.mode == modeList && !m.picking():
		keys = append(keys, k{"n", "crear"})
		if m.canFilter() {
			keys = append(keys, k{"f", "labels"})
		}
		keys = append(keys, k{"q", "salir"})
		more = true
	case !m.listReady() || len(m.forgotten) > 0:
		if m.listReady() && len(m.forgotten) > 0 && m.canFilter() {
			keys = append(keys, k{"f", "labels"})
		}
		keys = append(keys, k{"q", "salir"})
	case m.mode == modeSearch:
		if m.hasRows() {
			keys = append(keys, k{"enter", "abrir ventana"}, k{"↑↓", "elegir"})
		}
		keys = append(keys, k{"esc", "quitar"})
	case m.mode == modeMenu:
		if _, ok := m.menuSelected(); ok {
			keys = append(keys, k{"enter", "elegir"})
		}
		keys = append(keys, k{"esc", "cerrar"}, k{"↑↓", "mover"})
	case m.mode == modeConfirmStop:
		keys = append(keys, k{"enter", "apagar"}, k{"esc", "cancelar"})
	case m.mode == modeQuit:
		// Cada tecla dice qué pasa con la salida: «cancelar» a secas se
		// leía como no salir.
		if !m.quitting {
			keys = append(keys, k{"e", "esperar y salir"})
		}
		keys = append(keys, k{"c", "cancelar y salir"})
		if !m.quitting {
			keys = append(keys, k{"esc", "no salir"})
		}
	case m.mode == modeHelp:
		keys = append(keys, k{"esc", "cerrar"})
		if _, _, more := m.helpLines(m.height); more {
			keys = append(keys, k{"↑↓", "recorrer"})
		}
	case m.picking() && m.picker.input != nil:
		keys = append(keys, k{"enter", "aceptar"}, k{"esc", "cancelar"})
	case m.picking():
		if p := m.picker; p.loaded && p.at < len(p.rows) {
			what := "entrar"
			if r := p.rows[p.at]; r.use || r.file {
				what = "usar"
			}
			keys = append(keys, k{"enter", what})
		}
		keys = append(keys, k{"←", "arriba"}, k{"esc", "cancelar"})
		if !m.picker.files {
			keys = append(keys, k{"a", "nueva carpeta"})
		}
		keys = append(keys, k{"e", "escribir"}, k{".", "ocultas"}, k{"~", "home"})
	case m.mode == modeAdmin:
		for _, kk := range m.adminFooter() {
			keys = append(keys, k{kk[0], kk[1]})
		}
		more = true
	case m.mode == modeAdminConfirm:
		what := "cancelar"
		if m.admConfirm.yes {
			what = "borrar"
		}
		keys = append(keys, k{"←→", "elegir"}, k{"enter", what}, k{"esc", "cancelar"})
	case m.mode == modeInfo:
		keys = append(keys, k{"enter", "cerrar"})
	case m.mode == modeImport:
		for _, kk := range m.importKeys() {
			keys = append(keys, k{kk[0], kk[1]})
		}
	case m.mode == modeTunnels:
		for _, kk := range m.tunnelsKeys() {
			keys = append(keys, k{kk[0], kk[1]})
		}
	case m.mode == modeForm:
		for _, kk := range m.formKeys() {
			keys = append(keys, k{kk[0], kk[1]})
		}
	case m.mode == modeDelete:
		switch d := m.del; {
		case d.review == nil && d.err == "":
			keys = append(keys, k{"esc", "cancelar"})
		case d.review == nil:
			keys = append(keys, k{"enter", "cerrar"}, k{"esc", "cerrar"})
		case !d.review.AtRisk:
			what := "cancelar"
			if d.yes {
				what = "borrar"
			}
			keys = append(keys, k{"←→", "elegir"}, k{"enter", what}, k{"esc", "cancelar"})
		default:
			keys = append(keys, k{"enter", "borrar con el nombre"}, k{"esc", "cancelar"})
		}
		if m.del.more {
			keys = append(keys, k{"↑↓", "revisión"})
		}
	case m.mode == modeBatch:
		switch b := m.batch; b.phase {
		case phaseConfirm:
			keys = append(keys, k{"enter", "apagar todos"}, k{"esc", "cancelar"})
		case phaseReviewing:
			keys = append(keys, k{"esc", "cancelar"})
		case phaseReviewed:
			if len(b.toApply()) > 0 {
				keys = append(keys, k{"enter", "actualizar"}, k{"esc", "cancelar"})
			} else {
				keys = append(keys, k{"enter", "cerrar"}, k{"esc", "cerrar"})
			}
		case phaseRunning:
			keys = append(keys, k{"esc", "ocultar"})
		case phaseDone:
			if len(m.retryItems()) > 0 {
				keys = append(keys, k{"r", "reintentar"})
			}
			keys = append(keys, k{"enter", "cerrar"}, k{"esc", "cerrar"})
		}
		if m.batch.more {
			keys = append(keys, k{"↑↓", "recorrer"})
		}
	case m.mode == modeFicha && m.ficha.dlg != nil:
		switch d := m.ficha.dlg; d.kind {
		case dlgChoice:
			keys = append(keys, k{"enter", "elegir"}, k{"esc", "cancelar"}, k{"↑↓", "mover"})
		case dlgInput:
			keys = append(keys, k{"enter", "aceptar"}, k{"esc", "cancelar"})
		case dlgConfirm:
			switch d.purpose {
			case "upgrade":
				keys = append(keys, k{"enter", "actualizar"}, k{"esc", "cancelar"})
			case "rollback":
				keys = append(keys, k{"enter", "volver"}, k{"esc", "cancelar"})
			case "upload":
				keys = append(keys, k{"enter", "subir"}, k{"esc", "cancelar"})
			default:
				keys = append(keys, k{"enter", "borrar"}, k{"esc", "cancelar"})
			}
		}
		if d := m.ficha.dlg; d.purpose == "confirm" || d.purpose == "inbox" || d.purpose == "upload" {
			keys = append(keys, k{"avpág", "archivos"})
		}
	case m.mode == modeFicha:
		if what := m.enterLabel(); what != "" {
			keys = append(keys, k{"enter", what})
		}
		if m.canRepeat() && !m.canRetryTab() {
			keys = append(keys, k{"t", "terminal"})
		}
		if r, ok := m.selectedRow(); ok {
			if m.canSave(r) {
				keys = append(keys, k{"s", "guardar"})
			}
			if m.canAdd(r) {
				keys = append(keys, k{"+", "agregar otra"})
			}
		}
		// Mientras se espera, esc deja de esperar y ← vuelve a la lista.
		if m.ficha.tab == tabAccounts && m.waiting() {
			keys = append(keys, k{"esc", "dejar de esperar"}, k{"←", "lista"})
		} else {
			keys = append(keys, k{"←→", "pestañas"}, k{"esc", "lista"})
		}
		for _, it := range m.inboxActions() {
			if what := inboxKeys[it.key]; what != "" {
				keys = append(keys, k{it.key, what})
			}
		}
		if m.canRetryTab() {
			keys = append(keys, k{"t", "terminal"})
		}
		keys = append(keys, k{"r", "actualizar"}, k{"?", "ayuda"}, k{"q", "salir"})
		more = true
	default:
		// Por importancia: si no entran, se caen las últimas.
		names := map[string]string{"act:open": "abrir ventana", "act:reform": "formulario", "act:terminal": "terminal", "act:new": "crear", "act:filter": "labels", "act:search": "buscar", "act:quit": "salir", "act:help": "ayuda", "act:refresh": "actualizar", "act:accounts": "cuentas"}
		acts := m.actions()
		for _, id := range []string{"act:open", "act:reform", "act:terminal", "act:filter", "act:search", "act:quit", "act:help", "act:refresh", "act:accounts", "act:new"} {
			for _, a := range acts {
				if a.id != id {
					continue
				}
				what := names[id]
				if id == "act:open" && m.openRetry(m.selectedEntry()) {
					what = "reintentar"
				}
				keys = append(keys, k{a.key, what})
			}
		}
		// La ficha, después de ⏎ y antes que lo demás.
		if e := m.selectedEntry(); e != nil && e.pending == nil {
			at := 0
			if len(keys) > 0 && keys[0].key == "enter" {
				at = 1
			}
			keys = slices.Insert(keys, at, k{"→", "ficha"})
		}
		// Con una búsqueda puesta, cómo quitarla va segundo.
		if m.search != "" {
			keys = slices.Insert(keys, min(1, len(keys)), k{"esc", "quitar búsqueda"})
		}
		more = true
	}
	render := func(keys []k) []seg {
		segs := slices.Clone(lead)
		if more {
			keys = append(keys, k{"espacio", "más"})
		}
		for _, kk := range keys {
			segs = append(segs, seg{" " + keyName(kk.key) + " ", lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true)}, seg{" " + kk.what + " ", sSub})
		}
		return segs
	}
	var right []seg
	if m.notice != "" {
		right = []seg{{" " + m.notice + " ", sWarn}}
	}
	rw := min(width(right...), w/2)
	segs := render(keys)
	for len(keys) > 1 && width(segs...) > w-rw {
		keys = keys[:len(keys)-1]
		segs = render(keys)
	}
	// Cada tecla de la barra responde a un clic.
	x := width(lead...)
	if more {
		keys = append(keys, k{"espacio", "más"})
	}
	for _, kk := range keys {
		kw := width(seg{" " + keyName(kk.key) + " ", sText}, seg{" " + kk.what + " ", sText})
		if kk.key == "↑↓" || kk.key == "←→" {
			// « ↑↓ »: hasta la primera flecha, ella; el resto, la segunda.
			arrows := []rune(kk.key)
			m.addHit(x, x+2, m.footY, m.footY, "key", string(arrows[0]))
			m.addHit(x+2, x+kw, m.footY, m.footY, "key", string(arrows[1]))
		} else {
			m.addHit(x, x+kw, m.footY, m.footY, "key", kk.key)
		}
		x += kw
	}
	return paint(w-rw, cBar, segs...) + paint(rw, cBar, right...)
}

// dayView es la lista en dos grupos y la vista previa del elegido.
func (m *model) dayView(w, h int) (string, []tea.Image) {
	pw := w * 9 / 20
	lw := w - pw
	list, images := m.listBox(lw, h)
	var preview string
	var more []tea.Image
	if m.ficha != nil {
		preview, more = m.fichaBox(pw, h, lw)
	} else {
		preview, more = m.previewBox(pw, h, lw)
	}
	images = append(images, more...)
	return lipgloss.JoinHorizontal(lipgloss.Top, list, preview), images
}

func (m *model) listBox(w, h int) (string, []tea.Image) {
	inner := w - 2
	on, last := m.groups()
	type row struct {
		line string
		e    *entry
	}
	var rows []row
	title := func(name string, n int) row {
		return row{line: paint(inner, nil, seg{" " + name, sTitle}, seg{fmt.Sprintf("  %d", n), sMuted})}
	}
	if len(on) > 0 {
		rows = append(rows, title("encendidos", len(on)))
		for _, e := range on {
			rows = append(rows, row{e: e})
		}
	}
	if len(last) > 0 {
		if len(rows) > 0 {
			rows = append(rows, row{})
		}
		rows = append(rows, title("últimos", len(last)))
		for _, e := range last {
			rows = append(rows, row{e: e})
		}
	}
	if len(rows) == 0 {
		msg := "Ningún workspace coincide con la búsqueda."
		if m.search == "" {
			msg = "Ningún workspace tiene esas labels."
		}
		rows = append(rows, row{line: paint(inner, nil, seg{" " + msg, sSub})})
	}
	// Lo elegido siempre a la vista.
	// El tramo a la vista se conserva mientras lo elegido entre en él: un
	// clic no mueve la fila que se va a volver a pulsar.
	at := slices.IndexFunc(rows, func(r row) bool { return r.e != nil && r.e.id == m.selected })
	n := max(1, h-2)
	first := min(m.listTop, max(0, len(rows)-n))
	if at >= 0 && at < first {
		first = at
		// Con el título de su grupo, si es el primero.
		if first > 0 && rows[first-1].e == nil {
			first--
		}
	}
	if at >= first+n {
		first = at - n + 1
	}
	first = max(0, first)
	m.listTop = first
	rows = rows[first:min(len(rows), first+n)]
	// Debajo de la barra de arriba y del borde del recuadro.
	for i, r := range rows {
		if r.e != nil {
			m.addHit(0, w, 2+i, 2+i, "row", r.e.id)
		}
	}

	// Lo fijo: marca, estado, espacio, el ícono del workspace y su espacio,
	// la ventana, el ícono del proyecto y los espacios entre columnas, y la
	// última apertura.
	// Las columnas tienen un tope: en una terminal ancha, lo que sobra queda
	// al final y no separa cada dato del siguiente.
	avail := inner - 21
	wsW := min(avail/2, 24)
	projW := min((avail-wsW)/2, 16)
	tgtW := min(avail-wsW-projW, 14)
	var images []tea.Image
	var lines []string
	now := m.now()
	for i, r := range rows {
		if r.e == nil {
			lines = append(lines, r.line)
			continue
		}
		e := r.e
		cur := e.id == m.selected
		var bg color.Color
		mark := seg{" ", sText}
		if cur {
			mark, bg = seg{"▌", sBrand}, cSel
		}
		glyph, _, st := m.stateLook(e)
		if e.failure != nil && !e.failure.cancelled {
			glyph, st = "✕", sDanger
		}
		name := sText
		if cur {
			name = sBold
		}
		// x: borde, marca, estado y espacio; después el ícono del workspace,
		// espacio, workspace, espacio y ventana.
		wsIcon, wsImg := m.smallIcon(m.wsIcon(e), 1+1+1+1, i+1)
		icon, img := m.smallIcon(m.projectIcon(e.project), 1+1+1+1+smallW+1+wsW+1+2, i+1)
		for _, im := range []*tea.Image{wsImg, img} {
			if im != nil {
				images = append(images, *im)
			}
		}
		tgtSt := sSub
		if ts := m.targets[e.target]; ts != nil && ts.err != nil {
			tgtSt = sDanger
		}
		// La señal de producción va junto al nombre, dentro de su columna.
		prod := productionMark(e)
		segs := []seg{mark, {glyph, st}, {" ", sText}, wsIcon, {" ", sText},
			{col(e.id, wsW-width(prod...)) + " ", name}}
		segs = append(segs, prod...)
		segs = append(segs, windowMark(e),
			icon, seg{" " + col(e.project, projW) + " ", sSub},
			seg{col(e.target, tgtW) + " ", tgtSt},
			seg{fmt.Sprintf("%6s", ago(now, e.lastOpened, true)), sMuted})
		lines = append(lines, paint(inner, bg, segs...))
	}
	border, tag := cBrand, ""
	if m.mode != modeList && m.mode != modeSearch {
		border = cBorder
	}
	if m.mode == modeList && m.canFilter() {
		tag = "f labels"
	}
	// Lo buscado, en el título, con la lupa y con cursor mientras se
	// escribe; la esquina dice cuántos de los del filtro coinciden.
	name := "workspaces"
	if m.search != "" || m.mode == modeSearch {
		if m.mode == modeSearch {
			name += "  ⌕ " + textMark(m.search, m.searchBack, 18)
		} else {
			name += "  ⌕ " + fitLeft(m.search, 18)
		}
		if m.search != "" {
			tag = fmt.Sprintf("%d de %d", len(m.rows()), len(m.shown()))
		}
	}
	return box(name, tag, lines, w, h, border), images
}

// previewBox es la vista previa del elegido; x0 es su columna en la pantalla.
func (m *model) previewBox(w, h, x0 int) (string, []tea.Image) {
	inner := w - 2
	e := m.selectedEntry()
	if e == nil {
		return box("vista previa", "", nil, w, h, cInfo), nil
	}
	p := m.projects[e.project]
	var images []tea.Image
	icon, img := m.bigIcon(m.wsIcon(e), x0+2, 2)
	if img != nil {
		images = append(images, *img)
	}
	// El ícono chico del proyecto, delante de su nombre: en la tercera fila
	// junto al grande.
	projIcon, projImg := m.smallIcon(m.projectIcon(e.project), x0+2+bigW+2, 4)
	if projImg != nil {
		images = append(images, *projImg)
	}
	glyph, stText, stStyle := m.stateLook(e)
	stateLine := stStyle.Render(glyph + " " + stText)
	if e.window {
		// Junto al ícono queda el ancho menos el margen, el ícono y su
		// separación; si no entra, la forma corta.
		mark := "▣ con ventana"
		if lipgloss.Width(stateLine)+2+lipgloss.Width(mark) > inner-1-bigW-2-1 {
			mark = "▣ ventana"
		}
		stateLine += "  " + sInfo.Render(mark)
	}
	side := []string{
		fg(m.iconColor(m.wsIcon(e))).Bold(true).Render(e.id),
		stateLine,
		projIcon.st.Render(projIcon.t) + " " + sText.Render(e.project) + sMuted.Render(" en ") + sText.Render(e.target),
		"",
	}
	var lines []string
	lines = append(lines, "")
	for i := range bigH {
		lines = append(lines, icon[i]+"  "+side[i])
	}
	// Lo que pasa con él va primero: si no entra todo, se pierde lo de abajo,
	// que no cambia.
	if st := m.status(e, inner-2); len(st) > 0 {
		lines = append(lines, st[1:]...)
	}
	lines = append(lines, "")
	section := func(name string) {
		lines = append(lines, sTitle.Render(name)+" "+sMuted.Render(strings.Repeat("─", max(0, inner-lipgloss.Width(name)-3))))
	}
	section("repositorios")
	if p == nil || len(p.repos) == 0 {
		lines = append(lines, sMuted.Render("ninguno declarado"))
	} else {
		for _, r := range p.repos {
			lines = append(lines, sText.Render(r.Name)+"  "+sMuted.Render(ansi.Truncate(r.URL, max(0, inner-lipgloss.Width(r.Name)-3), "…")))
		}
	}
	lines = append(lines, "")
	section("ajustes")
	setting := func(name, value string) {
		lines = append(lines, sMuted.Render(col(name, 13))+value)
	}
	setting("identidad", sText.Render(e.identity))
	if e.lastOpened.IsZero() {
		setting("último uso", sMuted.Render("nunca"))
	} else {
		when, date := ago(m.now(), e.lastOpened, false), e.lastOpened.Local().Format("2006-01-02 15:04")
		value := sText.Render(when)
		// La fecha, si entra.
		if 13+len([]rune(when))+2+len(date) <= inner-3 {
			value += "  " + sMuted.Render(date)
		}
		setting("último uso", value)
	}
	for i, l := range lines {
		lines[i] = " " + l
	}
	// Si no entra, se recorre (avpág, repág, la rueda sobre ella): la última
	// fila dice cuánto queda. Recorrida, el ícono ya no está en su lugar.
	// Update la vuelve arriba al cambiar lo elegido.
	room := max(1, h-2)
	if len(lines) <= room {
		m.previewTop = 0
		return box("vista previa", "", lines, w, h, cInfo), images
	}
	m.previewTop = min(max(m.previewTop, 0), len(lines)-(room-1))
	rest := len(lines) - m.previewTop - (room - 1)
	more := "  ↑ repág vuelve arriba"
	if rest > 0 {
		more = fmt.Sprintf("  ↓ %d más: avpág", rest)
	}
	view := append(slices.Clone(lines[m.previewTop:m.previewTop+room-1]), sMuted.Render(more))
	if m.previewTop > 0 {
		images = nil
	}
	return box("vista previa", "", view, w, h, cInfo), images
}

// elapsed es cuánto lleva algo en curso, corto.
func elapsed(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%d min %d s", int(d/time.Minute), int(d%time.Minute/time.Second))
	}
	return fmt.Sprintf("%d h %d min", int(d/time.Hour), int(d%time.Hour/time.Minute))
}

// scrollPreview recorre la vista previa delta filas.
func (m *model) scrollPreview(delta int) { m.previewTop = max(0, m.previewTop+delta) }

// status es lo que pasa con e: el avance, el último error, los avisos o
// el fallo de su target, con cómo reintentar.
func (m *model) status(e *entry, w int) []string {
	var out []string
	add := func(st lipgloss.Style, s string) {
		for _, l := range wrap(s, w) {
			out = append(out, st.Render(l))
		}
	}
	hint := func() {
		var keys []string
		if m.canOpen(e) && m.openRetry(e) {
			keys = append(keys, keycap("⏎")+sSub.Render(" reintenta"))
		}
		if failedCreate(e) {
			keys = append(keys, keycap("⏎")+sSub.Render(" vuelve al formulario"))
		}
		if m.canRetryInTerminal(e) {
			keys = append(keys, keycap("t")+sSub.Render(" conecta en la terminal"))
		}
		if failedCreate(e) {
			keys = append(keys, keycap("espacio")+sSub.Render(" la quita de la lista"))
		}
		for _, k := range keys {
			out = append(out, k)
		}
	}
	section := func(name string, st lipgloss.Style) {
		out = append(out, "")
		out = append(out, st.Bold(true).Render(name)+" "+sMuted.Render(strings.Repeat("─", max(0, w-lipgloss.Width(name)-2))))
	}
	switch {
	case e.action != nil && (e.action.kind == actionCreate || e.action.kind == actionDelete || e.action.kind == actionUpgrade):
		name, what, st := "creando", "Se crea "+e.id, sInfo
		switch e.action.kind {
		case actionDelete:
			name, what, st = "borrando", "Se borra "+e.id, sDanger
		case actionUpgrade:
			name, what = "experiencia", "Se cambia la experiencia de "+e.id
		}
		section(name, st)
		add(sSub, what+"; lleva "+elapsed(m.now().Sub(e.action.started))+".")
		if e.action.ceded {
			add(sMuted, "con la terminal cedida")
		}
		return out
	case e.action != nil:
		if e.action.kind == actionStop {
			section("apagando", sWarn)
		} else {
			section("abriendo", sInfo)
		}
		// Las últimas líneas del avance.
		prog := e.action.progress
		if len(prog) > 6 {
			prog = prog[len(prog)-6:]
		}
		if len(prog) == 0 {
			add(sMuted, "empezando…")
		}
		for _, l := range prog {
			add(sSub, l)
		}
		return out
	case e.failure != nil && e.failure.cancelled:
		what, after := "la apertura", e.id+" no cambió."
		switch e.failure.kind {
		case actionStop:
			what = "el apagado"
		case actionCreate:
			what, after = "la creación", e.id+" no quedó en el catálogo."
			if e.pending == nil {
				after = e.id + " quedó en el catálogo; " + keycap("⏎") + " lo abre y completa."
			}
		case actionDelete:
			what = "el borrado"
		case actionUpgrade:
			what, after = "el cambio de experiencia", "yoby experience upgrade "+e.id+" dice cómo quedó."
		}
		section("cancelado", sWarn)
		add(sSub, "Se canceló "+what+"; "+after)
		hint()
	case e.failure != nil:
		what, cli := "No se pudo abrir", "yoby open "+e.id
		switch e.failure.kind {
		case actionStop:
			what, cli = "No se pudo apagar", "yoby workspace stop "+e.id
		case actionCreate:
			what, cli = "No se pudo crear", "yoby workspace create"
			if e.pending == nil {
				what, cli = "La creación no terminó", "yoby open "+e.id
			}
		case actionDelete:
			what, cli = "No se pudo borrar", "yoby workspace delete "+e.id
		case actionUpgrade:
			what, cli = "No se pudo cambiar la experiencia", "yoby experience upgrade "+e.id
		}
		section("error", sDanger)
		if e.failure.catalog {
			cli = "yoby catalog validate"
		}
		if e.failure.code == "workspace.unsaved_work" {
			add(sDanger, m.private(e.failure.message, e.failure.code, e.failure.catalog, cli))
		} else {
			add(sDanger, what+": "+m.private(e.failure.message, e.failure.code, e.failure.catalog, cli))
		}
		hint()
	}
	if prod := e.inProduction(); len(prod) > 0 {
		section("producción", sDanger)
		verb := "Túnel abierto a producción: "
		if len(prod) > 1 {
			verb = "Túneles abiertos a producción: "
		}
		add(sDanger, verb+strings.Join(prod, ", "))
	}
	if len(e.warnings) > 0 {
		section("avisos", sWarn)
		for _, wn := range e.warnings {
			add(sWarn, m.private(wn, "", false, "yoby open "+e.id))
		}
	}
	if st := m.targets[e.target]; st != nil && st.err != nil && !st.querying && e.failure == nil && e.pending == nil {
		section("target", sDanger)
		add(sDanger, "No se pudo consultar "+e.target+": "+m.private(st.err.Message, st.err.Code, false, "yoby workspace list --target "+e.target))
		if m.canRetryInTerminal(e) {
			hint()
		} else {
			out = append(out, keycap("r")+sSub.Render(" vuelve a consultar"))
		}
	}
	return out
}

// private es msg, salvo que nombre algo que el filtro oculta: un workspace,
// un proyecto, un target o una label que no está a la vista. Entonces dice
// solo el código y con qué comando verlo. Un error del catálogo (catalog)
// puede nombrar cualquier archivo, también de lo que se agregó después de
// leerlo: con un filtro, nunca se muestra.
func (m *model) private(msg, code string, catalog bool, cli string) string {
	if len(m.filter) == 0 {
		return msg
	}
	hide := func(what string) string {
		if code != "" {
			what = code + "; " + what
		}
		return what + ": se ve con `" + cli + "`"
	}
	if catalog {
		return hide("el detalle puede nombrar algo que el filtro oculta")
	}
	visible := map[string]bool{}
	for _, e := range m.shown() {
		visible[e.id], visible[e.project], visible[e.target] = true, true, true
		if e.identity != "" {
			visible[e.identity] = true
		}
	}
	for _, l := range m.filter {
		visible[l] = true
	}
	var hidden []string
	for _, e := range m.entries {
		hidden = append(hidden, e.id, e.project, e.target)
		if e.identity != "" {
			hidden = append(hidden, e.identity)
		}
	}
	for _, p := range m.projects {
		if !inFilter(p, m.filter) {
			hidden = append(hidden, p.id)
		}
		hidden = append(hidden, p.labels...)
	}
	// Lo que leyó un formulario: los targets y las identidades que no
	// ofreció.
	if o := m.knownOpts; o != nil {
		f := &form{opts: *o}
		targets, _ := m.formTargets(f)
		idents := m.formIdentities(f)
		for _, t := range targets {
			visible[t] = true
		}
		for _, i := range idents {
			visible[i] = true
		}
		for _, t := range o.targets {
			hidden = append(hidden, t.ID)
		}
		for _, i := range o.identities {
			hidden = append(hidden, i.ID)
		}
		for _, p := range o.projects {
			if !inFilter(&project{id: p.ID, labels: p.Labels}, m.filter) {
				hidden = append(hidden, p.ID)
				hidden = append(hidden, p.Workspaces...)
			}
			hidden = append(hidden, p.Labels...)
		}
	}
	// «yoby» seguido de uno de sus comandos es el programa, no un proyecto o
	// workspace que se llame así.
	scan := yobyCommand.ReplaceAllString(msg, "$1$2")
	for _, name := range hidden {
		if !visible[name] && names(scan, name) {
			return hide("el detalle nombra algo que el filtro oculta")
		}
	}
	return msg
}

// yobyCommand es la invocación de yoby en un mensaje, como en «repite `yoby
// workspace create`»: la palabra yoby seguida de uno de sus comandos.
var yobyCommand = regexp.MustCompile("(^|[^\\p{L}\\p{N}_-])yoby( (?:account|agent|apply|attach|catalog|clean|close|create|delete|diff|edit|experience|forward|identity|import-mise|inbox|init|install|lane|list|lock|open|profile|project|receive|save|send|settings|stop|target|upgrade|use|validate|version|view|workspace)(?:$|[^\\p{L}\\p{N}_-]))")

// names dice si s nombra name como palabra entera, no dentro de otra.
func names(s, name string) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' }
	for i := 0; ; {
		j := strings.Index(s[i:], name)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(name)
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if (start == 0 || !word(before)) && (end == len(s) || !word(after)) {
			return true
		}
		i = start + 1
	}
}

// helpKeys son las teclas del día a día, para la ayuda: solo teclas, sin
// nombrar nada del catálogo.
var helpKeys = [][2]string{
	{"↑↓  j k", "mover"},
	{"⏎", "ir a su ventana o abrirla, o reintentar"},
	{"o", "abrir otra ventana"},
	{"t", "conectar en la terminal, si falló SSH"},
	{"/", "buscar por workspace, proyecto o target"},
	{"", "  ⏎ abre el primero; ↑↓ deja la lista reducida"},
	{"esc", "quitar la búsqueda"},
	{"f", "filtrar por labels"},
	{"r", "volver a consultar los estados"},
	{"→  l", "ficha: cuentas, experiencia, puertos, inbox…"},
	{"c", "ir a las cuentas de sus agentes"},
	{"n", "nuevo workspace"},
	{"espacio", "todas las acciones; apagar y borrar están ahí"},
	{"avpág repág", "recorrer la vista previa, si no entra"},
	{"mouse", "clic elige, doble clic abre, la rueda mueve"},
	{"", "  shift y arrastrar selecciona texto"},
	{"tab", "administrar: servidores, identidades y workspaces"},
	{"?", "esta ayuda"},
	{"q", "salir"},
	{"", ""},
	{"", "de a varios, con lo que está a la vista:"},
	{"espacio X", "apagar todos los encendidos"},
	{"espacio U", "actualizar la experiencia de todos"},
	{"", ""},
	{"", "en un formulario:"},
	{"tab", "campo siguiente; shift+tab, el anterior"},
	{"↑↓", "moverse entre las opciones de una lista"},
	{"← →", "mover el cursor; cambiar una opción"},
	{"inicio fin", "al principio o al final; supr borra adelante"},
	{"espacio x", "marcar o desmarcar una opción"},
	{"⏎", "seguir; agregar a una lista; en «crear», crear"},
	{"ctrl+f", "elegir una carpeta o una llave de este host"},
	{"⌫", "sin texto, quitar el último de una lista"},
	{"esc", "cancelar sin crear"},
}

// helpLines son las filas de la ayuda, y si se recorre, desde helpTop.
func (m *model) helpLines(h int) (title string, lines []string, more bool) {
	title = "ayuda"
	keys := helpKeys
	switch {
	case m.ficha != nil:
		title, keys = "ayuda de la ficha", fichaHelpKeys
	case m.adminOn:
		title, keys = "ayuda de administrar", adminHelpKeys
	}
	for _, kk := range keys {
		lines = append(lines, sBrand.Render(col(kk[0], 12))+sText.Render(kk[1]))
	}
	room := max(3, h-4)
	if len(lines) <= room {
		m.helpTop = 0
		return title, lines, false
	}
	inner := room - 1
	m.helpTop = min(max(m.helpTop, 0), len(lines)-inner)
	view := append([]string{}, lines[m.helpTop:m.helpTop+inner]...)
	rest := len(lines) - m.helpTop - inner
	tail := "  ↑ vuelve arriba"
	if rest > 0 {
		tail = fmt.Sprintf("  ↓ %d más", rest)
	}
	return title, append(view, sMuted.Render(tail)), true
}

// scroll es la parte de una lista de n filas que entra en room, con la fila
// at a la vista. Si no entra entera, deja dos filas para «↑ más» y «↓ más».
func scroll(n, at, room int) (from, to int) {
	room = max(1, room)
	if n <= room {
		return 0, n
	}
	room = max(1, room-2)
	at = min(max(at, 0), n-1)
	from = min(max(0, at-room+1), n-room)
	return from, from + room
}

// window es la ventana del modo, si hay una, y su esquina en la pantalla.
func (m *model) window(w, h int) (top string, x, y int) {
	if m.picking() {
		bw := min(64, w-8)
		title, lines, marks := m.pickerLines(bw, h)
		return m.placeWindow(title, lines, marks, bw, w, h)
	}
	var title string
	var lines []string
	var marks []mark
	bw := windowWidth(w)
	switch m.mode {
	case modeMenu:
		title = "acciones"
		lines = append(lines, paint(bw-4, nil, append([]seg{{"› ", sBrand}}, textSegs(m.menuText, m.menuBack, bw-7, sText, cBrand)...)...), "")
		items := m.menu()
		if len(items) == 0 {
			lines = append(lines, sMuted.Render("nada coincide"))
		}
		at := slices.IndexFunc(items, func(it menuItem) bool { return it.id == m.menuSel })
		from, to := scroll(len(items), at, h-10)
		if from > 0 {
			lines = append(lines, sMuted.Render(fmt.Sprintf("  ↑ %d más", from)))
		}
		for _, it := range items[from:to] {
			cur := it.id == m.menuSel
			var bg color.Color
			cursor := seg{"  ", sText}
			if cur {
				bg, cursor = cSel, seg{"▌ ", sBrand}
			}
			key := seg{col(keyName(it.key), 9), sBrand}
			marks = append(marks, mark{len(lines), "menu", it.id})
			lines = append(lines, paint(bw-4, bg, cursor, key, seg{it.name, sText}))
		}
		if to < len(items) {
			lines = append(lines, sMuted.Render(fmt.Sprintf("  ↓ %d más", len(items)-to)))
		}
	case modeFilter:
		title = "filtrar por labels"
		labels := m.catalogLabels()
		from, to := scroll(len(labels), m.labelAt, h-10)
		if from > 0 {
			lines = append(lines, sMuted.Render(fmt.Sprintf("  ↑ %d más", from)))
		}
		for i := from; i < to; i++ {
			l := labels[i]
			var bg color.Color
			cursor := seg{"  ", sText}
			if i == m.labelAt {
				bg, cursor = cSel, seg{"▌ ", sBrand}
			}
			check := seg{"[ ] ", sMuted}
			if m.marked[l] {
				check = seg{"[x] ", sBrand}
			}
			marks = append(marks, mark{len(lines), "label", l})
			lines = append(lines, paint(bw-4, bg, cursor, check, seg{l, sText}))
		}
		if to < len(labels) {
			lines = append(lines, sMuted.Render(fmt.Sprintf("  ↓ %d más", len(labels)-to)))
		}
		if len(labels) == 0 {
			lines = append(lines, sSub.Render("El catálogo ya no tiene labels."), "", sMuted.Render("⏎ quita el filtro."))
		} else {
			lines = append(lines, "", sMuted.Render("Sin ninguna marcada se ven todos."))
		}
	case modeConfirmStop:
		title = "apagar"
		lines = append(lines, sBold.Render("¿Apagar "+m.confirm+"?"), "")
		for _, l := range wrap("Se cierran sus sesiones y se corta lo que esté corriendo en él. Lo guardado en sus carpetas queda.", bw-4) {
			lines = append(lines, sSub.Render(l))
		}
	case modeHelp:
		bw = min(64, w-8)
		title, lines, _ = m.helpLines(h)
	case modeAdminConfirm:
		title, lines = m.confirmLines(bw)
	case modeInfo:
		bw = min(64, w-8)
		title, lines = m.infoLines(bw, h)
	case modeForm:
		return m.formWindow(w, h)
	case modeDelete:
		return m.deleteWindow(w, h)
	case modeImport:
		return m.importWindow(w, h)
	case modeTunnels:
		bw = min(72, w-8)
		title, lines, marks = m.tunnelsLines(bw-4, h)
	case modeBatch:
		return m.batchWindow(w, h)
	case modeFicha:
		if m.ficha.dlg == nil {
			return "", 0, 0
		}
		var opts map[int]string
		title, lines, opts = m.dialogLines(bw, h)
		for line, id := range opts {
			marks = append(marks, mark{line, "fopt", id})
		}
	case modeQuit:
		title = "salir"
		n := m.opening()
		if m.quitting {
			lines = append(lines, sSub.Render(fmt.Sprintf("Esperando %d en curso…", n)))
		} else {
			lines = append(lines, sBold.Render(fmt.Sprintf("Hay %d en curso.", n)), "")
			what := "esperar a que terminen o cancelarlas"
			if n == 1 {
				what = "esperar a que termine o cancelarla"
			}
			lines = append(lines, sSub.Render("Para salir, "+what+"."), sSub.Render("esc vuelve sin salir."))
		}
	default:
		return "", 0, 0
	}
	return m.placeWindow(title, lines, marks, bw, w, h)
}

// mark es una fila de una ventana que responde a un clic: cuál línea y qué es.
type mark struct {
	line     int
	kind, id string
}

// windowWidth es el ancho de una ventana en una pantalla de w columnas.
func windowWidth(w int) int { return min(56, w-8) }

// placeWindow arma la ventana con su título y sus líneas, de bw de ancho, y
// la ubica en la pantalla; registra sus zonas de clic.
func (m *model) placeWindow(title string, lines []string, marks []mark, bw, w, h int) (top string, x, y int) {
	for i, l := range lines {
		lines[i] = " " + l
	}
	top = box(title, "", lines, bw, len(lines)+2, cBrand)
	x = (w - bw) / 2
	y = max(1, (h-len(lines)-2)/3)
	m.addHit(x, x+bw, y, y+len(lines)+1, "box", "")
	for _, mk := range marks {
		m.addHit(x, x+bw, y+1+mk.line, y+1+mk.line, mk.kind, mk.id)
	}
	return top, x, y
}
