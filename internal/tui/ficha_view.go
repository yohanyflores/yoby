package tui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// fichaHead son las filas fijas de la ficha, arriba de la pestaña: un margen,
// el ícono con sus datos, otro margen, las pestañas y su raya.
const fichaHead = 1 + bigH + 1 + 2

// bline es una fila del cuerpo de una pestaña: sus trozos y, si es parte de
// una fila elegible, cuál (row ≥ 0); head marca la primera de esa fila.
type bline struct {
	segs []seg
	row  int
	head bool
}

func plain(st lipgloss.Style, text string) bline { return bline{segs: []seg{{text, st}}, row: -1} }

// wrapped parte text en filas de w celdas.
func wrapped(st lipgloss.Style, text string, w int) []bline {
	var out []bline
	for _, l := range wrap(text, w) {
		out = append(out, plain(st, l))
	}
	return out
}

// identityLine es la identidad del workspace y, si entra en w celdas, su
// último uso, que en la vista previa va en «ajustes».
func (m *model) identityLine(e *entry, w int) string {
	line := sMuted.Render("identidad ") + sText.Render(e.identity)
	used := "nunca abierto"
	if !e.lastOpened.IsZero() {
		used = "usado " + ago(m.now(), e.lastOpened, false)
	}
	if lipgloss.Width(line)+3+lipgloss.Width(used) <= w {
		line += sMuted.Render(" · " + used)
	}
	return line
}

// fichaBox es la ficha en el lugar de la vista previa; x0 es su columna.
func (m *model) fichaBox(w, h, x0 int) (string, []tea.Image) {
	f := m.ficha
	inner := w - 2
	e := m.entries[f.ws]
	var images []tea.Image
	icon, img := m.bigIcon(m.wsIcon(e), x0+2, 2)
	if img != nil {
		images = append(images, *img)
	}
	// El ícono chico del proyecto, delante de su nombre, como en la vista
	// previa.
	projIcon, projImg := m.smallIcon(m.projectIcon(e.project), x0+2+bigW+2, 4)
	if projImg != nil {
		images = append(images, *projImg)
	}
	glyph, stText, stStyle := m.stateLook(e)
	side := []string{
		fg(m.iconColor(m.wsIcon(e))).Bold(true).Render(e.id),
		stStyle.Render(glyph + " " + stText),
		projIcon.st.Render(projIcon.t) + " " + sText.Render(e.project) + sMuted.Render(" en ") + sText.Render(e.target),
		m.identityLine(e, inner-1-bigW-2),
	}
	lines := []string{""}
	for i := range bigH {
		lines = append(lines, icon[i]+"  "+side[i])
	}
	lines = append(lines, "")
	// Las pestañas: debajo de la barra de arriba y del borde, con el margen.
	y, x := 2+len(lines), x0+2
	// Si no entran con su margen (80 columnas), van sin él y, si aun así no
	// entran, con los nombres cortos.
	pad, short := " ", false
	width := func(padW int, short bool) int {
		full := 0
		for _, t := range fichaTabs {
			full += lipgloss.Width(t.label(short)) + 2*padW + 1
		}
		return full - 1
	}
	if width(1, false) > inner-1 {
		pad = ""
		short = width(0, false) > inner-1
	}
	var tabs []seg
	for _, t := range fichaTabs {
		st := sSub
		if t == f.tab {
			st = lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true)
		}
		label := pad + t.label(short) + pad
		m.addHit(x, x+lipgloss.Width(label), y, y, "tab", t.String())
		tabs = append(tabs, seg{label, st})
		if t != fichaTabs[len(fichaTabs)-1] {
			tabs = append(tabs, seg{" ", sText})
		}
		x += lipgloss.Width(label) + 1
	}
	lines = append(lines, paint(inner-1, nil, tabs...), sMuted.Render(strings.Repeat("─", max(0, inner-2))))

	// El cuerpo, debajo de las pestañas y su raya. Las imágenes van en filas
	// del cuerpo de la pantalla, sin la barra de arriba.
	pane, paneImages := m.tabPane(inner-1, max(1, h-2-fichaHead), x0+2, y+2)
	lines = append(lines, pane...)
	for _, img := range paneImages {
		img.Y--
		images = append(images, img)
	}
	for i, l := range lines {
		lines[i] = " " + l
	}
	border := cInfo
	if m.mode == modeFicha {
		border = cBrand
	}
	return box("ficha", "← lista", lines, w, h, border), images
}

// fichaWindow es el tramo del cuerpo a la vista: con follow, el que muestra
// la fila elegida entera; si no entra todo, la última fila dice cuánto queda.
func (m *model) fichaWindow(body []bline, room int) (from, to int, more string) {
	f := m.ficha
	if len(body) <= room {
		f.top = 0
		return 0, len(body), ""
	}
	n := room - 1
	if f.follow {
		first, last := -1, -1
		for i, bl := range body {
			if bl.row == f.row {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if first >= 0 {
			f.top = min(max(f.top, last-n+1), first)
		}
	}
	f.top = min(max(f.top, 0), len(body)-n)
	rest := len(body) - f.top - n
	more = "  ↑ repág vuelve arriba"
	if rest > 0 {
		more = fmt.Sprintf("  ↓ %d más: avpág", rest)
	}
	return f.top, f.top + n, more
}

// tabNotices es lo que se dice arriba de la pestaña a la vista: lo que dejó
// la última acción, la espera de un inicio de sesión y lo que está en curso.
func (m *model) tabNotices(w int) []bline {
	f := m.ficha
	st := f.cur()
	var out []bline
	for _, n := range st.notice {
		out = append(out, wrapped(n.st, m.noteText(f.tab, f.ws, n), w)...)
	}
	if f.tab == tabAccounts {
		out = append(out, m.waitLines(w)...)
	}
	if m.canRepeat() && !m.canRetryTab() {
		out = append(out, bline{segs: []seg{{" t ", keyStyle()}, {" conecta en la terminal y repite", sSub}}, row: -1})
	}
	if st.acting {
		out = append(out, plain(sMuted, "en curso…"))
	}
	if len(out) > 0 {
		out = append(out, plain(sText, ""))
	}
	return out
}

// tabBody son las filas de la pestaña a la vista, de w celdas, debajo de sus
// avisos.
func (m *model) tabBody(w int) []bline {
	f := m.ficha
	st := f.cur()
	var out []bline
	switch {
	case st.off:
		return append(out, wrapped(sSub, f.ws+" está apagado: no hay puertos que ver. r consulta igual.", w)...)
	case st.loading && !st.loaded && f.tab == tabExperience:
		return append(out, wrapped(sMuted, "revisando… (puede descargar la experiencia nueva)", w)...)
	case st.loading && !st.loaded:
		return append(out, plain(sMuted, "consultando…"))
	case st.err != nil && f.tab == tabNetwork && st.err.code == "workspace.not_running":
		// Puede estar arrancando: no se lo llama apagado (design.md, decisión 3).
		out = append(out, wrapped(sSub, "El contenedor de "+f.ws+" no está en marcha y listo; puede estar arrancando.", w)...)
		return append(out, plain(sText, ""), bline{segs: []seg{{" r ", keyStyle()}, {" vuelve a consultar", sSub}}, row: -1})
	case st.err != nil:
		what := map[fichaTab]string{tabAccounts: "No se pudieron leer las cuentas: ", tabExperience: "No se pudo revisar la experiencia: ",
			tabNetwork: "No se pudieron leer los puertos: ", tabInbox: "No se pudo leer el inbox: ", tabSettings: "No se pudieron leer los ajustes: "}[f.tab]
		cli := cliOf(f.tab, f.ws)
		if st.err.catalog {
			cli = "yoby catalog validate"
		}
		out = append(out, wrapped(sDanger, what+m.private(st.err.message, st.err.code, st.err.catalog, cli), w)...)
		hint := []seg{{" r ", keyStyle()}, {" vuelve a consultar", sSub}}
		if m.canRetryTab() {
			hint = []seg{{" t ", keyStyle()}, {" conecta en la terminal y vuelve a consultar", sSub}}
		}
		return append(out, plain(sText, ""), bline{segs: hint, row: -1})
	case !st.loaded:
		return out
	}
	switch f.tab {
	case tabAccounts:
		out = append(out, m.accountLines(w)...)
	case tabInbox:
		out = append(out, m.inboxLines(w)...)
	case tabSettings:
		out = append(out, m.settingLines(w)...)
	case tabExperience:
		out = append(out, m.experienceLines(w)...)
	case tabNetwork:
		out = append(out, m.networkLines(w)...)
	}
	return out
}

// scopeNames son los alcances de un puerto, como los dice `forward --list`.
var scopeNames = map[string]string{
	"all":       "todas las interfaces",
	"container": "la IP del contenedor",
	"localhost": "solo localhost (con puente)",
}

func keyStyle() lipgloss.Style {
	return lipgloss.NewStyle().Background(cSel).Foreground(cBrand).Bold(true)
}

// waitLines dicen cómo va la espera de un inicio de sesión del workspace.
func (m *model) waitLines(w int) []bline {
	wt := m.waits[m.ficha.ws]
	if wt == nil {
		return nil
	}
	if !wt.signedOut {
		return wrapped(sMuted, "Preparando la cuenta nueva "+wt.account+" de "+wt.agent+"…", w)
	}
	var out []bline
	if wt.previous != "" {
		out = append(out, wrapped(sSub, "La cuenta "+wt.previous+" quedó guardada y "+wt.agent+", sin sesión.", w)...)
	} else {
		out = append(out, wrapped(sSub, wt.agent+" quedó sin sesión.", w)...)
	}
	if len(wt.also) > 0 {
		out = append(out, wrapped(sSub, m.noteText(tabAccounts, m.ficha.ws, note{kind: noteSignedOut, ids: wt.also}), w)...)
	}
	out = append(out, wrapped(sText, commands.AgentLoginHint(wt.agent), w)...)
	out = append(out, wrapped(sInfo, "Esperando el inicio de sesión para guardarla como "+wt.account+"…", w)...)
	return append(out, wrapped(sMuted, "esc deja de esperar sin perder ninguna sesión.", w)...)
}

// accountLines son los agentes y sus cuentas (decisión 7: los nombres de
// las cuentas son del workspace a la vista y se muestran tal cual).
func (m *model) accountLines(w int) []bline {
	f := m.ficha
	res := f.cur().accounts
	var out []bline
	i := 0
	for ai := range res.Agents {
		a := &res.Agents[ai]
		if ai > 0 {
			out = append(out, plain(sText, ""))
		}
		head := []seg{{a.Agent, sBold}}
		switch {
		case a.Unsaved:
			head = append(head, seg{"  sesión sin guardar", sWarn})
		case a.Session == "none":
			head = append(head, seg{"  sin sesión", sMuted})
		case a.Session == "invalid":
			head = append(head, seg{"  sesión incompleta", sWarn})
		case a.Session == "unsupported":
			head = append(head, seg{"  la sesión no es de una cuenta", sMuted})
		}
		out = append(out, bline{segs: head, row: i, head: true})
		i++
		if a.Unsaved {
			out = append(out, plain(sSub, "  s la guarda con un nombre"))
		}
		if len(a.Accounts) == 0 {
			out = append(out, plain(sMuted, "  sin cuentas guardadas"))
		}
		for ci := range a.Accounts {
			acc := &a.Accounts[ci]
			line := []seg{{"  ○ ", sMuted}, {acc.Name, sText}}
			switch {
			case acc.Active:
				line = []seg{{"  ● ", sOK}, {acc.Name, sText}, {"  activa", sMuted}}
			case acc.Damaged:
				line = []seg{{"  ✕ ", sDanger}, {acc.Name, sText}, {"  dañada", sDanger}}
			}
			out = append(out, bline{segs: line, row: i, head: true})
			// Sobre una cuenta que se puede usar, dónde más cambiaría.
			if r := (frow{kind: "account", agent: a, account: acc}); i == f.row && m.canUse(r) {
				where := "    ↳ cambia solo en este workspace"
				if shared := m.sharedText(res.SharedWith); shared != "" {
					where = "    ↳ cambia también en " + shared
				}
				for _, l := range wrap(where, w) {
					out = append(out, bline{segs: []seg{{l, sMuted}}, row: i})
				}
			}
			i++
		}
	}
	return out
}

// inboxLines son los archivos del inbox, del más nuevo al más viejo.
func (m *model) inboxLines(w int) []bline {
	files := m.ficha.cur().inbox.Files
	if len(files) == 0 {
		return []bline{plain(sSub, "inbox/ está vacía.")}
	}
	var out []bline
	now := m.now()
	nameW := max(8, w-18)
	for i, file := range files {
		out = append(out, bline{row: i, head: true, segs: []seg{
			{col(commands.InboxDisplayName(file.Name), nameW) + " ", sText},
			{fmt.Sprintf("%9s", humanSize(file.Size)) + " ", sSub},
			{fmt.Sprintf("%6s", ago(now, file.ModTime, true)), sMuted},
		}})
	}
	return out
}

// settingLines son el lugar de `view` y la carpeta de descargas, con su
// origen.
func (m *model) settingLines(w int) []bline {
	res := m.ficha.cur().settings
	where := res.OpenIn.Value
	if name := openInNames[where]; name != "" {
		where = name
	}
	origin := func(o string) string {
		if name := originNames[o]; name != "" {
			return name
		}
		return o
	}
	out := []bline{
		{row: 0, head: true, segs: []seg{{"abrir rutas en", sMuted}}},
		{row: 0, segs: []seg{{"  " + where, sText}, {"  " + origin(res.OpenIn.Origin), sMuted}}},
		{row: -1},
		{row: 1, head: true, segs: []seg{{"descargas", sMuted}}},
	}
	// Una carpeta larga se parte, no se corta.
	for _, l := range wrap(commands.InboxDisplayName(res.Downloads.Value), w-2) {
		out = append(out, bline{row: 1, segs: []seg{{"  " + l, sText}}})
	}
	return append(out, bline{row: 1, segs: []seg{{"  " + origin(res.Downloads.Origin), sMuted}}})
}

// dialogLines son las filas de la ventana abierta sobre la ficha, con las
// que responden a un clic.
func (m *model) dialogLines(bw, h int) (title string, lines []string, marks map[int]string) {
	d := m.ficha.dlg
	marks = map[int]string{}
	if d.purpose == "upload" {
		lines, _ = m.uploadLines(d, bw, h)
		return d.title, lines, marks
	}
	for _, l := range d.intro {
		for _, p := range wrap(l, bw-4) {
			lines = append(lines, sSub.Render(p))
		}
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	switch d.kind {
	case dlgChoice:
		for i, o := range d.options {
			var bg color.Color
			cursor := seg{"  ", sText}
			if i == d.at {
				bg, cursor = cSel, seg{"▌ ", sBrand}
			}
			marks[len(lines)] = strconv.Itoa(i)
			lines = append(lines, paint(bw-4, bg, cursor, seg{o.name, sText}))
		}
		if d.at >= 0 && d.at < len(d.options) && len(d.options[d.at].files) > 0 {
			lines = append(lines, "")
			lines = append(lines, m.fileList(d, d.options[d.at].files, bw-4)...)
		}
	case dlgInput:
		lines = append(lines, paint(bw-4, nil, append([]seg{{"› ", sBrand}}, textSegs(d.text, d.back, bw-7, sText, cBrand)...)...))
	case dlgConfirm:
		if d.purpose == "upgrade" || d.purpose == "rollback" {
			what := "⏎ actualiza; esc no cambia nada."
			if d.purpose == "rollback" {
				what = "⏎ vuelve a la anterior; esc no cambia nada."
			}
			lines = append(lines, sMuted.Render(what))
			break
		}
		lines = append(lines, m.fileList(d, d.files, bw-4)...)
		lines = append(lines, "", sMuted.Render("⏎ los borra; esc no borra nada."))
	}
	return d.title, lines, marks
}

// fileList son los archivos de una opción, con un alto máximo: avpág y
// repág los recorren.
func (m *model) fileList(d *dialog, files []commands.InboxFile, w int) []string {
	room := m.dialogRoom()
	n := len(files)
	show := n
	if n > room {
		show = room - 1
	}
	d.top = min(max(d.top, 0), max(0, n-show))
	var out []string
	for _, file := range files[d.top : d.top+show] {
		out = append(out, sText.Render(col("  "+commands.InboxDisplayName(file.Name), max(1, w-11)))+sSub.Render(fmt.Sprintf("%10s", humanSize(file.Size))))
	}
	if n > show {
		rest := n - d.top - show
		more := "  ↑ repág vuelve arriba"
		if rest > 0 {
			more = fmt.Sprintf("  ↓ %d más: avpág", rest)
		}
		out = append(out, sMuted.Render(more))
	}
	return out
}

// fichaHelpKeys son las teclas de la ficha, para la ayuda: solo teclas.
var fichaHelpKeys = [][2]string{
	{"← → h l", "cambiar de pestaña; ← en la 1.ª vuelve"},
	{"↑↓  j k", "mover"},
	{"⏎", "lo que dice la barra para la fila"},
	{"", "  en experiencia: actualizar o volver, con confirmación"},
	{"", "  en puertos: reenviar o abrir; espacio configura"},
	{"", "  en inbox: abrir el archivo en este host"},
	{"y  Y", "en inbox: copiar la ruta interna o la local"},
	{"u  p", "en inbox: subir un archivo o el portapapeles"},
	{"s", "guardar una sesión sin guardar"},
	{"+", "agregar otra cuenta del agente elegido"},
	{"esc", "volver a la lista, o dejar de esperar"},
	{"r", "volver a consultar la pestaña"},
	{"t", "conectar en la terminal, si falló SSH"},
	{"avpág repág", "recorrer la pestaña, si no entra"},
	{"f", "filtrar por labels"},
	{"espacio", "todas las acciones"},
	{"mouse", "clic elige; doble clic hace lo de ⏎"},
	{"?", "esta ayuda"},
	{"q", "salir"},
}
