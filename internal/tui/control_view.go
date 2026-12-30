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

// ctlHead son las filas fijas de arriba del control: el encabezado, su
// estado, un margen, las secciones y su raya.
const ctlHead = 5

func (c *controlModel) View() tea.View {
	content, images := c.render()
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "control · " + c.ws
	v.Images = images
	// Clics y rueda; para seleccionar texto, shift con el arrastre.
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (c *controlModel) render() (string, []tea.Image) {
	in := c.in
	w, h := in.width, in.height
	in.hits, in.cover, in.winImages = in.hits[:0], rect{}, nil
	if w == 0 || h == 0 {
		return "", nil
	}
	// La ventana va primero: las imágenes que tapa no se dibujan.
	top, ox, oy := c.window(w, h)
	if top != "" {
		in.cover = rect{ox, oy, ox + lipgloss.Width(top), oy + lipgloss.Height(top)}
	}
	var lines []string
	var images []tea.Image
	head, img := c.headLines(w)
	if img != nil {
		images = append(images, *img)
	}
	lines = append(lines, head...)
	blank := strings.Repeat(" ", w)
	lines = append(lines, blank, c.sectionBar(w), sMuted.Render(strings.Repeat("─", w)))
	room := max(1, h-len(lines)-1)
	if c.fichaSection() {
		// La pestaña de la ficha que hace de sección.
		pane, more := in.tabPane(w, room, 0, ctlHead)
		lines, images = append(lines, pane...), append(images, more...)
	} else {
		for _, l := range c.body(w, room) {
			lines = append(lines, fit(l, w))
		}
	}
	for len(lines) < h-1 {
		lines = append(lines, blank)
	}
	lines = append(lines[:h-1], c.footer(w))
	screen := strings.Join(lines, "\n")
	if top != "" {
		screen = over(dim(screen, w), top, ox, oy, w)
		images = nil
	}
	return screen, append(images, in.winImages...)
}

// window es la ventana abierta sobre el control: la suya, o la de la ficha
// (una pregunta de puertos, inbox o ajustes, o el selector de carpetas).
func (c *controlModel) window(w, h int) (string, int, int) {
	d := c.dlg
	if d == nil {
		return c.in.window(w, h)
	}
	bw := min(72, w-4)
	var lines []string
	var marks []mark
	if d.purpose == "menu" {
		for i, it := range d.menu {
			var bg color.Color
			cursor := seg{"  ", sText}
			if i == d.at {
				bg, cursor = cSel, seg{"▌ ", sBrand}
			}
			lines = append(lines, paint(bw-4, bg, cursor, seg{it.name, sText}))
			marks = append(marks, mark{i, "copt", strconv.Itoa(i)})
		}
		return c.in.placeWindow(d.title, lines, marks, bw, w, h)
	}
	split := len(d.intro) - min(d.tail, len(d.intro))
	var tail []string
	for i, l := range d.intro {
		st := sText
		if d.danger && i == 0 {
			st = sDanger
		}
		for _, part := range wrap(l, bw-4) {
			if i < split {
				lines = append(lines, st.Render(part))
			} else {
				tail = append(tail, sText.Render(part))
			}
		}
	}
	if d.typed() {
		tail = append(tail, "", paint(bw-4, nil, append([]seg{{"› ", sBrand}}, textSegs(d.text, d.back, bw-7, sText, cBrand)...)...))
	}
	// Una revisión que no entra se recorre con ↑↓, y la pregunta y la
	// entrada quedan a la vista.
	d.maxOff = 0
	if room := h - 3 - len(tail); len(lines) > room && d.review != nil {
		keep := max(1, room-1)
		d.maxOff = len(lines) - keep
		d.off = min(d.off, d.maxOff)
		more := fmt.Sprintf("↑↓ recorren la revisión: líneas %d–%d de %d", d.off+1, d.off+keep, len(lines))
		lines = append(slices.Clone(lines[d.off:d.off+keep]), sMuted.Render(col(more, bw-4)))
	}
	return c.in.placeWindow(d.title, append(lines, tail...), marks, bw, w, h)
}

// headLines son el encabezado: el ícono, el nombre, el proyecto, el servidor
// y la identidad; debajo, el contenedor, la experiencia y el inbox.
func (c *controlModel) headLines(w int) ([]string, *tea.Image) {
	in, e := c.in, c.entry()
	icon, img := in.smallIcon(in.wsIcon(e), 1, 0)
	first := []seg{{" ", sText}, icon, {" ", sText}, {c.ws, fg(in.iconColor(in.wsIcon(e))).Bold(true)}}
	if e.project != "" {
		first = append(first, seg{"  " + e.project, sText}, seg{" en ", sMuted}, seg{e.target, sText},
			seg{" · identidad ", sMuted}, seg{e.identity, sText})
	}
	state, st := c.containerText()
	second := []seg{{" ", sText}}
	// Producción, primero: a la vista en cualquier sección y ancho.
	if prod := c.production(); len(prod) > 0 {
		second = append(second, seg{" PRODUCCIÓN: " + strings.Join(prod, ", ") + " ", productionStyle()}, seg{"  ", sText})
	}
	second = append(second, seg{state, st})
	exp := c.head.experience
	switch {
	case exp.err != nil && !exp.loading:
		second = append(second, seg{" · experiencia sin leer", sMuted})
	case exp.loaded && exp.res != "":
		second = append(second, seg{" · experiencia ", sMuted}, seg{exp.res, sText})
	case exp.loading:
		second = append(second, seg{" · experiencia…", sMuted})
	}
	if ib := in.ficha.state(tabInbox); ib.loaded {
		files := ib.inbox.Files
		text := " · inbox vacío"
		if len(files) > 0 {
			last := files[0]
			for _, f := range files {
				if f.ModTime.After(last.ModTime) {
					last = f
				}
			}
			text = fmt.Sprintf(" · inbox: %d (último %s, %s)", len(files), commands.InboxDisplayName(last.Name), ago(in.now(), last.ModTime, true))
		}
		second = append(second, seg{text, sMuted})
	}
	return []string{paint(w, nil, first...), paint(w, nil, second...)}, img
}

// productionStyle es la señal de un túnel de producción abierto: blanco sobre
// rojo.
func productionStyle() lipgloss.Style {
	return lipgloss.NewStyle().Background(cDanger).Foreground(lipgloss.Color("#ffffff")).Bold(true)
}

// containerText dice cómo está el contenedor, o que no se sabe.
func (c *controlModel) containerText() (string, lipgloss.Style) {
	r, e := c.head.read, c.entry()
	if r.err != nil {
		return "sin conexión con " + reasonOr(e.target, "su servidor") + "; se sigue consultando", sDanger
	}
	switch e.state {
	case commands.WorkspaceRunning:
		return "● en marcha", sOK
	case commands.WorkspaceStopped:
		return "○ apagado: lo que necesita el contenedor avisa en vez de intentarlo", sWarn
	case commands.WorkspaceNotCreated:
		return "○ sin contenedor: ábrelo con yoby open " + c.ws, sWarn
	}
	return "consultando…", sMuted
}

// sectionBar son las secciones, con la elegida resaltada.
func (c *controlModel) sectionBar(w int) string {
	var segs []seg
	// En una pantalla angosta, los nombres cortos.
	full := 0
	for _, s := range ctlSections {
		full += lipgloss.Width(s.String()) + 5
	}
	if c.settings {
		full += 9
	}
	// Si no entran, se acortan las que hagan falta, empezando por worktrees.
	short := map[ctlSection]bool{}
	for _, s := range []ctlSection{secWorktrees, secServices} {
		if full > w {
			short[s] = true
			full -= lipgloss.Width(s.String()) - lipgloss.Width(s.short())
		}
	}
	for i, s := range ctlSections {
		st := sSub
		if s == c.sec && !c.settings {
			st = lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true)
		}
		name := s.String()
		if short[s] {
			name = s.short()
		}
		label := fmt.Sprintf(" %d %s ", i+1, name)
		x := segsWidth(segs)
		c.in.addHit(x, x+lipgloss.Width(label), ctlHead-2, ctlHead-2, "csec", strconv.Itoa(i))
		segs = append(segs, seg{label, st}, seg{" ", sText})
	}
	if c.settings {
		segs = append(segs, seg{" ajustes ", lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true)})
	}
	return paint(w, nil, segs...)
}

// body es el cuerpo de una sección propia, en room filas.
func (c *controlModel) body(w, room int) []string {
	if c.sec == secServices && (c.logs != nil || c.compose != nil) {
		var out []bline
		if n := c.viewNote; n != nil {
			out = append(wrapped(n.st, n.text, w-2), plain(sText, ""))
		}
		lines := c.logLines
		if c.logs == nil {
			lines = c.composeLines
		}
		return c.paintBody(append(out, lines(w-2, max(1, room-len(out)))...), -2, w, room)
	}
	var body []bline
	for _, n := range c.notice[c.sec] {
		body = append(body, wrapped(n.st, c.in.noteText(tabNetwork, c.ws, n), w-2)...)
	}
	if c.acting[c.sec] {
		body = append(body, plain(sMuted, "en curso…"))
	}
	if len(body) > 0 {
		body = append(body, plain(sText, ""))
	}
	switch c.sec {
	case secTasks:
		body = append(body, c.taskLines(w-2)...)
	case secWorktrees:
		body = append(body, c.worktreeLines(w-2)...)
	case secRepos:
		body = append(body, c.repoLines(w-2)...)
	case secServices:
		body = append(body, c.serviceLines(w-2)...)
	case secTunnels:
		body = append(body, c.tunnelLines(w-2)...)
	}
	return c.paintBody(body, c.rows[c.sec], w, room)
}

// paintBody dibuja el tramo de body que muestra la fila elegida.
func (c *controlModel) paintBody(body []bline, row, w, room int) []string {
	from := 0
	if len(body) > room {
		for i, bl := range body {
			if bl.row == row && i >= from+room {
				from = i - room + 1
			}
		}
	}
	to := min(len(body), from+room)
	var out []string
	for _, bl := range body[from:to] {
		var bg color.Color
		mark := seg{" ", sText}
		if bl.row >= 0 && bl.row == row && bl.head {
			mark, bg = seg{"▌", sBrand}, cSel
		}
		if bl.row >= 0 {
			c.in.addHit(0, w, ctlHead+len(out), ctlHead+len(out), "crow", strconv.Itoa(bl.row))
		}
		out = append(out, paint(w, bg, append([]seg{mark}, bl.segs...)...))
	}
	return out
}

// readState son las líneas de una consulta que no terminó bien, o nil.
func readState[T any](r ctlRead[T], what, cli string, c *controlModel, w int) []bline {
	switch {
	case r.loading && !r.loaded:
		return []bline{plain(sMuted, "consultando…")}
	case r.err != nil:
		out := wrapped(sDanger, what+c.in.private(r.err.message, r.err.code, r.err.catalog, cli), w)
		hint := []seg{{" r ", keyStyle()}, {" vuelve a consultar", sSub}}
		if r.err.code == "target.ssh_failed" {
			hint = []seg{{" t ", keyStyle()}, {" conecta en esta terminal y vuelve a consultar · ", sSub}, {" r ", keyStyle()}, {" vuelve a consultar", sSub}}
		}
		return append(out, plain(sText, ""), bline{segs: hint, row: -1})
	case !r.loaded:
		return []bline{}
	}
	return nil
}

func (c *controlModel) taskLines(w int) []bline {
	if out := readState(c.tasks, "No se pudieron leer las tareas: ", "yoby task list "+c.ws, c, w); out != nil {
		return out
	}
	tasks := c.tasks.res.Tasks
	if len(tasks) == 0 {
		return wrapped(sSub, c.ws+" no tiene tareas de mise: decláralas en el perfil, el proyecto o el workspace.", w)
	}
	var out []bline
	for i, t := range tasks {
		st, last := c.taskLast(t)
		segs := []seg{{col(t.Name, 24), sBold}, {"  ", sText}, {last, st}}
		out = append(out, bline{segs: segs, row: i, head: true})
		if t.Description != "" {
			out = append(out, bline{segs: []seg{{"  " + t.Description, sMuted}}, row: i})
		}
	}
	return out
}

// taskLast es el último resultado de una tarea, en palabras.
func (c *controlModel) taskLast(t commands.TaskListItem) (lipgloss.Style, string) {
	l := t.Last
	if l == nil {
		return sMuted, "sin correr"
	}
	when := ago(c.in.now(), l.Start, true)
	switch l.State {
	case "running":
		return sInfo, "corriendo, desde " + when
	case "interrupted":
		return sWarn, "interrumpida, " + when
	}
	code, secs := 0, 0
	if l.Code != nil {
		code = *l.Code
	}
	if l.Seconds != nil {
		secs = *l.Seconds
	}
	st := sOK
	if code != 0 {
		st = sDanger
	}
	return st, fmt.Sprintf("código %d · %s · %s", code, durationText(secs), when)
}

// durationText es una duración en segundos, corta.
func durationText(secs int) string {
	if secs < 60 {
		return strconv.Itoa(secs) + " s"
	}
	if secs < 3600 {
		return fmt.Sprintf("%d min %d s", secs/60, secs%60)
	}
	return fmt.Sprintf("%d h %d min", secs/3600, secs%3600/60)
}

func (c *controlModel) worktreeLines(w int) []bline {
	if out := readState(c.wts, "No se pudieron leer los worktrees: ", "yoby worktree list "+c.ws, c, w); out != nil {
		return out
	}
	wts := c.wts.res.Worktrees
	if len(wts) == 0 {
		return wrapped(sSub, c.ws+" no tiene worktrees: n crea uno.", w)
	}
	var out []bline
	for i, wt := range wts {
		session := map[string]string{"alive": "sesión viva", "absent": "sin sesión", "unknown": "sesión desconocida"}[wt.Session]
		st := sSub
		if wt.Session == "alive" {
			st = sOK
		}
		segs := []seg{{col(wt.Name, 20), sBold}, {"  rama " + wt.Branch + " · ", sMuted}, {session, st}}
		if !wt.Complete {
			segs = append(segs, seg{" · incompleto", sWarn})
		}
		out = append(out, bline{segs: segs, row: i, head: true})
		var repos []string
		for _, r := range wt.Repositories {
			repos = append(repos, r.Repository)
		}
		out = append(out, bline{segs: []seg{{"  " + strings.Join(repos, ", "), sMuted}}, row: i})
		for _, m := range wt.Missing {
			out = append(out, bline{segs: []seg{{"  - " + m, sWarn}}, row: i})
		}
	}
	return out
}

func (c *controlModel) repoLines(w int) []bline {
	if out := readState(c.repos, "No se pudieron leer los repos: ", "yoby workspace repos "+c.ws, c, w); out != nil {
		return out
	}
	repos := c.repos.res.Repos
	if len(repos) == 0 {
		return wrapped(sSub, c.ws+" no tiene repositorios.", w)
	}
	var out []bline
	n := 0
	// Cada línea es una fila: ↑↓ recorren una lista más larga que la
	// pantalla.
	row := func(l bline) {
		l.row, l.head = n, true
		out = append(out, l)
		n++
	}
	for _, r := range repos {
		row(plain(sBold, r.Repository))
		for _, co := range r.Checkouts {
			where := "rama " + co.Branch
			if co.Detached {
				where = "HEAD suelto"
			}
			segs := []seg{{"  " + col(co.Name, 24), sText}, {" " + where, sMuted}}
			if co.Changes > 0 {
				segs = append(segs, seg{fmt.Sprintf(" · %d sin commitear", co.Changes), sWarn})
			}
			if co.Hidden > 0 {
				segs = append(segs, seg{fmt.Sprintf(" · %d ocultos en el índice", co.Hidden), sWarn})
			}
			if co.Unpushed > 0 {
				segs = append(segs, seg{fmt.Sprintf(" · %d sin subir", co.Unpushed), sWarn})
			}
			if co.Changes == 0 && co.Hidden == 0 && co.Unpushed == 0 && co.Unreviewed == "" {
				segs = append(segs, seg{" · al día", sOK})
			}
			if co.Unreviewed != "" {
				segs = append(segs, seg{" · sin revisar: " + co.Unreviewed, sDanger})
			}
			row(bline{segs: segs})
		}
		for _, u := range r.OtherBranches {
			name := u.Branch
			if name == "" {
				name = "HEAD de un worktree que ya no está"
			}
			row(plain(sMuted, fmt.Sprintf("  otra rama %s: %d sin subir", name, u.Commits)))
		}
		if r.Stashes > 0 {
			row(plain(sMuted, fmt.Sprintf("  %d stashes", r.Stashes)))
		}
	}
	return append(out, plain(sText, ""), plain(sMuted, "r vuelve a leerlos (no se leen solos)."))
}

// footer son las teclas de lo que está a la vista.
func (c *controlModel) footer(w int) string {
	var keys [][2]string
	form := c.in.mode == modeForm
	switch {
	case form:
		keys = c.in.formKeys()
	case c.settings:
		keys = [][2]string{{"↑↓", "elegir"}, {"⏎", "cambiar"}, {"esc", "volver"}}
	case c.sec == secPorts:
		keys = [][2]string{{"⏎", "reenviar/abrir"}, {"m", "acciones"}, {"r", "consultar"}}
	case c.sec == secTasks:
		keys = [][2]string{{"⏎", "correr"}, {"r", "consultar"}}
	case c.sec == secWorktrees:
		keys = [][2]string{{"⏎", "abrir"}, {"n", "nuevo"}, {"d", "borrar"}, {"r", "consultar"}}
	case c.sec == secRepos:
		keys = [][2]string{{"r", "leer"}}
	case c.sec == secServices:
		keys = c.serviceHints()
	case c.sec == secTunnels:
		keys = c.tunnelHints()
	case c.sec == secInbox:
		if what := c.in.enterLabel(); what != "" {
			keys = append(keys, [2]string{"⏎", what})
		}
		if c.in.canRetryTab() || c.in.canRepeat() {
			keys = append(keys, [2]string{"t", "terminal"})
		}
		clean := false
		for _, it := range c.in.inboxActions() {
			if what := inboxKeys[it.key]; what != "" {
				keys = append(keys, [2]string{it.key, what})
			}
			clean = clean || it.id == "inbox:clean"
		}
		keys = append(keys, [2]string{"m", "acciones"})
		if clean {
			keys = append(keys, [2]string{"c", "limpiar"})
		}
		keys = append(keys, [2]string{"r", "consultar"})
	}
	if c.retry[c.sec] != nil && !c.settings && !form {
		keys = append(keys, [2]string{"t", "conectar y repetir"})
	}
	if !c.settings && !form {
		keys = append(keys, [2]string{"←→", "sección"}, [2]string{"a", "ajustes"})
	}
	keys = append(keys, [2]string{"ctrl+c", "cerrar"})
	var segs []seg
	for _, k := range keys {
		x := segsWidth(segs)
		key, label := " "+keyName(k[0])+" ", " "+k[1]+"  "
		c.in.addHit(x, x+lipgloss.Width(key+label), c.in.height-1, c.in.height-1, "key", k[0])
		segs = append(segs, seg{key, keyStyle()}, seg{label, sSub})
	}
	return paint(w, nil, segs...)
}

// segsWidth es el ancho en celdas de segs.
func segsWidth(segs []seg) int {
	n := 0
	for _, s := range segs {
		n += lipgloss.Width(s.t)
	}
	return n
}
