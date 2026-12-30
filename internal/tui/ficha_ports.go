package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// netEvery es cada cuánto la pestaña puertos vuelve a consultar mientras está a
// la vista (ADR-0044).
const netEvery = 5 * time.Second

// netTickMsg pide volver a consultar la pestaña puertos, si nada la consultó
// desde seq.
type netTickMsg struct {
	ws    string
	visit uint64
	seq   uint64
}

// onAppearNames son los valores de on_appear, como los dice la ficha.
var onAppearNames = map[string]string{
	"notify":  "avisar",
	"silent":  "solo listarlo",
	"forward": "reenviarlo",
	"open":    "reenviarlo y abrir el navegador",
	"ignore":  "esconderlo",
}

// fromText dice de dónde sale un campo de la configuración de un puerto.
func fromText(from string) string {
	switch from {
	case "project":
		return "del proyecto"
	case "workspace":
		return "del workspace"
	}
	return "por defecto"
}

// visiblePort dice si la ficha lista el puerto: uno con on_appear = ignore
// se esconde, salvo que esté reenviado.
func visiblePort(p commands.ListenedPort) bool {
	return p.Config.OnAppear != "ignore" || p.Forward != nil
}

// forwardable dice si ⏎ puede reenviar el puerto: sin reenviar, y que
// escuche donde forward llega o que no escuche todavía (el reenvío espera a
// que escuche).
func forwardable(p commands.ListenedPort) bool {
	return p.Forward == nil && (!p.Listening || p.Reachable)
}

// scheduleNet programa la próxima consulta de los puertos tras la de seq.
func (m *model) scheduleNet(seq uint64) tea.Cmd {
	if m.netEvery == 0 || m.ficha == nil {
		return nil
	}
	ws, visit, every := m.ficha.ws, m.ficha.visit, m.netEvery
	return tea.Tick(every, func(time.Time) tea.Msg { return netTickMsg{ws: ws, visit: visit, seq: seq} })
}

// netTick vuelve a consultar los puertos si siguen a la vista y nada los consultó
// desde entonces. Mientras el workspace figura apagado no se conecta, pero
// sigue mirando: cuando enciende, consulta sola.
func (m *model) netTick(msg netTickMsg) tea.Cmd {
	f := m.ficha
	if f == nil || f.ws != msg.ws || f.visit != msg.visit || (f.tab != tabNetwork && !m.control) {
		return nil
	}
	st := f.state(tabNetwork)
	if st.seq != msg.seq || st.loading {
		return nil
	}
	// Apagado: lo dice y deja de ofrecer los puertos de antes; al volver a
	// encender, la primera consulta es otra vez la base de «al aparecer».
	if m.knownOff(f.ws) {
		if !st.off {
			st.off, st.loaded, st.err = true, false, nil
			st.ports, st.listening, st.pendingOpen = commands.ForwardListResult{}, nil, nil
			f.row = 0
		}
		return m.scheduleNet(st.seq)
	}
	// Con una acción o una ventana abierta: a la próxima vuelta. En el
	// control, solo una ventana de la red: la del inbox o los ajustes no
	// frena la vigilancia de los puertos (ADR-0045).
	if st.acting || (f.dlg != nil && (!m.control || f.tab == tabNetwork)) {
		return m.scheduleNet(st.seq)
	}
	return m.readTab(tabNetwork, false)
}

// networkRead aplica «al aparecer» a los puertos que empezaron a escuchar
// desde la consulta anterior, y programa la próxima. La primera consulta de
// la visita a la pestaña es la base: no dispara nada (ADR-0044).
func (m *model) networkRead(st *tabState) tea.Cmd {
	next := m.scheduleNet(st.seq)
	listening := map[uint16]bool{}
	for _, p := range st.ports.Ports {
		if p.Listening {
			listening[p.Port] = true
		}
	}
	prev, first := st.listening, st.listening == nil
	st.listening = listening
	// Una respuesta que llega con otra pestaña a la vista no dispara nada.
	if f := m.ficha; first || (f.tab != tabNetwork && !m.control) || f.tabs[tabNetwork] != st {
		return next
	}
	if st.fresh == nil {
		st.fresh = map[uint16]bool{}
	}
	if st.pendingOpen == nil {
		st.pendingOpen = map[uint16]bool{}
	}
	var appeared []string
	var forward, open, openLive []uint16
	// Con un control vivo del workspace en este host, forward y open los
	// aplica él: la ficha solo marca el puerto como nuevo (ADR-0045). Se
	// pregunta una sola vez, y solo si apareció uno de esos.
	ws, asked, alive := m.ficha.ws, false, false
	controlAlive := func() bool {
		if !asked {
			asked = true
			alive = !m.control && m.cmds.ControlRunning != nil && m.cmds.ControlRunning(ws)
		}
		return alive
	}
	ready := func(p commands.ListenedPort) bool {
		return p.Forward != nil && p.Forward.State == "ready" && p.Listening && p.Reachable
	}
	for _, p := range st.ports.Ports {
		// Los pendientes de abrir, cuando quedan listos; sin reenvío, se
		// olvidan.
		if st.pendingOpen[p.Port] {
			switch {
			case p.Forward == nil:
				delete(st.pendingOpen, p.Port)
			case ready(p):
				delete(st.pendingOpen, p.Port)
				openLive = append(openLive, p.Port)
			}
			continue
		}
		if !p.Listening || prev[p.Port] {
			continue
		}
		name := strconv.Itoa(int(p.Port))
		if p.Config.Label != "" {
			name += " (" + p.Config.Label + ")"
		}
		switch p.Config.OnAppear {
		case "notify":
			st.fresh[p.Port] = true
			if p.Forward != nil && m.tunnelPort != nil && m.tunnelPort(p.Port) {
				// Adónde lleva lo dice la notificación del túnel, que puede
				// llegar después: la lista de túneles se consulta aparte.
				continue
			}
			appeared = append(appeared, name)
		case "forward", "open":
			if controlAlive() {
				st.fresh[p.Port] = true
				continue
			}
			switch {
			case p.Forward != nil && p.Config.OnAppear == "open" && ready(p):
				// Ya reenviado, esperando la aplicación: solo falta abrirlo.
				openLive = append(openLive, p.Port)
			case p.Forward != nil && p.Config.OnAppear == "open":
				// Reintenta, o escucha donde no llega: se abre cuando quede
				// listo.
				st.pendingOpen[p.Port] = true
			case p.Forward != nil || !p.Reachable:
			case p.Config.OnAppear == "open":
				open = append(open, p.Port)
			default:
				forward = append(forward, p.Port)
			}
		}
	}
	if st.acting {
		return next
	}
	var notes []note
	if len(appeared) > 0 {
		notes = []note{{st: sInfo, text: "Apareció el " + strings.Join(appeared, ", ") + "."}}
	}
	if len(forward) > 0 || len(open) > 0 || len(openLive) > 0 {
		return tea.Batch(next, m.forwardAppeared(notes, forward, open, openLive))
	}
	if notes != nil {
		st.notice = notes
		return tea.Batch(next, m.background(func() tea.Msg {
			m.desktop(m.ctx, notes)
			return nil
		}))
	}
	return next
}

// desktop dice en una notificación del escritorio lo que hizo el control con
// los puertos que aparecieron: el usuario puede estar en otro tab. Fuera del
// control, nada: la ficha está a la vista.
func (m *model) desktop(ctx context.Context, notes []note) {
	if !m.control || m.cmds.Notify == nil || len(notes) == 0 {
		return
	}
	var lines []string
	critical := false
	for _, n := range notes {
		text := n.text
		if n.fail != nil {
			critical, text = true, n.fail.message
		}
		lines = append(lines, text)
	}
	_ = m.cmds.Notify(ctx, m.ficha.ws, strings.Join(lines, "\n"), critical)
}

// forwardAppeared reenvía, de a uno, los puertos que aparecieron con
// forward u open, y abre los ya reenviados con open. Los avisos de los que
// aparecieron con notify van junto a los resultados.
func (m *model) forwardAppeared(appeared []note, forward, open, openLive []uint16) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.act(tabNetwork, func(ctx context.Context) []note {
		notes := appeared
		for _, p := range openLive {
			res, err := cmds.ForwardOpen(ctx, commands.ForwardTargetOptions{Workspace: ws, Port: strconv.Itoa(int(p))})
			if err != nil {
				notes = append(notes, errNote(err))
				continue
			}
			notes = append(notes, note{st: sOK, text: fmt.Sprintf("Apareció el %d: abierto %s en el navegador.", p, res.URL)})
		}
		run := func(port uint16, browser bool) {
			res, err := cmds.ForwardWindow(ctx, commands.ForwardOptions{Workspace: ws, Ports: []string{strconv.Itoa(int(port))}, OpenBrowser: browser})
			if err != nil {
				notes = append(notes, errNote(err))
				return
			}
			notes = append(notes, appearedNote(port, res, browser))
		}
		for _, p := range forward {
			run(p, false)
		}
		for _, p := range open {
			run(p, true)
		}
		m.desktop(ctx, notes)
		return notes
	})
}

// appearedNote dice qué se hizo con port al aparecer: dónde quedó su
// reenvío y, con browser, que el reenvío abre el navegador al quedar listo.
func appearedNote(port uint16, res commands.ForwardWindowResult, browser bool) note {
	if len(res.Live) > 0 {
		return note{st: sOK, text: fmt.Sprintf("Apareció el %d: ya se reenvía en 127.0.0.1:%d.", port, res.Live[0].Local)}
	}
	where := "en un panel de la pestaña de reenvíos"
	if res.Place == commands.ForwardInWindow {
		where = "en una ventana aparte de " + res.Terminal
	}
	text := fmt.Sprintf("Apareció el %d: se reenvía %s", port, where)
	if browser {
		text += ", que abre el navegador al quedar listo"
	}
	return note{st: sOK, text: text + "."}
}

// forwardNote dice dónde quedó el reenvío de port.
func forwardNote(port uint16, res commands.ForwardWindowResult) note {
	if len(res.Live) > 0 {
		return note{st: sOK, text: fmt.Sprintf("El %d ya se reenvía en 127.0.0.1:%d.", port, res.Live[0].Local)}
	}
	where := "en un panel de la pestaña de reenvíos de la ventana del workspace"
	if res.Place == commands.ForwardInWindow {
		where = "en una ventana aparte de " + res.Terminal
	}
	return note{st: sOK, text: fmt.Sprintf("El reenvío del %d quedó %s; se vuelve a levantar si se cae.", port, where)}
}

// forwardPort reenvía port como `yoby forward --window`: en un panel de la
// pestaña de reenvíos de la ventana del workspace, o en una ventana aparte con
// ghostty (ADR-0043, ADR-0045). spec
// es `<puerto>` o `<puerto>:<local>`. El manager no lo sostiene.
func (m *model) forwardPort(port uint16, spec string) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.act(tabNetwork, func(ctx context.Context) []note {
		res, err := cmds.ForwardWindow(ctx, commands.ForwardOptions{Workspace: ws, Ports: []string{spec}})
		if err != nil {
			return []note{errNote(err)}
		}
		return []note{forwardNote(port, res)}
	})
}

// portActions son las acciones del puerto elegido en la pestaña puertos.
func (m *model) portActions() []menuItem {
	f := m.ficha
	if f == nil || f.tab != tabNetwork || f.cur().acting || !f.cur().loaded {
		return nil
	}
	add := menuItem{id: "port:add", name: "agregar un puerto…"}
	r, ok := m.selectedRow()
	if !ok || r.port == nil {
		return []menuItem{add}
	}
	p := r.port
	n := strconv.Itoa(int(p.Port))
	// Cada acción lleva su puerto: si la lista cambia mientras el menú está
	// abierto, actúa sobre el elegido y no sobre la fila que quedó ahí.
	id := func(action string) string { return "port:" + action + ":" + n }
	var out []menuItem
	if p.Forward != nil {
		out = append(out,
			menuItem{id: id("open"), key: "enter", name: fmt.Sprintf("abrir 127.0.0.1:%d en el navegador", p.Forward.Local)},
			menuItem{id: id("stop"), name: "detener el reenvío del " + n})
	} else if forwardable(*p) {
		out = append(out,
			menuItem{id: id("forward"), key: "enter", name: "reenviar el " + n},
			menuItem{id: id("forward-local"), name: "reenviar el " + n + " en otro puerto local…"})
	}
	out = append(out,
		menuItem{id: id("label"), name: "nombre del " + n + "…"},
		menuItem{id: id("local"), name: "puerto local fijo del " + n + "…"},
		menuItem{id: id("appear"), name: "qué hacer cuando aparece el " + n + "…"})
	if p.Config.InWorkspace {
		out = append(out, menuItem{id: id("reset"), name: "quitar el " + n + " del workspace"})
	}
	return append(out, add)
}

// doPort hace la acción id sobre el puerto elegido.
func (m *model) doPort(id string) tea.Cmd {
	if id == "port:add" {
		m.ficha.dlg = &dialog{kind: dlgInput, purpose: "port-add", title: "agregar un puerto",
			intro: []string{"Puerto del contenedor que el workspace define, aunque nada escuche todavía (vacío cancela):",
				"Queda en rojo mientras no se reenvía."}}
		return nil
	}
	// port:<acción>:<puerto>: el puerto elegido al abrir el menú.
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return nil
	}
	f := m.ficha
	var p commands.ListenedPort
	found := false
	for _, r := range m.tabRows() {
		if r.port != nil && strconv.Itoa(int(r.port.Port)) == parts[2] {
			p, found = *r.port, true
		}
	}
	if !found {
		f.cur().notice = []note{{st: sSub, text: "El " + parts[2] + " ya no está en la lista."}}
		return nil
	}
	n := parts[2]
	switch "port:" + parts[1] {
	case "port:forward":
		return m.forwardPort(p.Port, n)
	case "port:open":
		return m.openForward(p.Port)
	case "port:stop":
		return m.stopForward(p.Port)
	case "port:forward-local":
		local := n
		if p.Config.Local != 0 {
			local = strconv.Itoa(int(p.Config.Local))
		}
		f.dlg = &dialog{kind: dlgInput, purpose: "fwd-local", title: "reenviar el " + n, port: p.Port, text: local,
			intro: []string{"Puerto local de 127.0.0.1 para el " + n + " (vacío cancela):"}}
	case "port:label":
		f.dlg = &dialog{kind: dlgInput, purpose: "label", title: "nombre del " + n, port: p.Port, text: p.Config.Label,
			intro: []string{"Nombre del " + n + " en este workspace, hasta 40 caracteres (vacío cancela):"}}
	case "port:local":
		text := ""
		if p.Config.Local != 0 {
			text = strconv.Itoa(int(p.Config.Local))
		}
		f.dlg = &dialog{kind: dlgInput, purpose: "local", title: "puerto local del " + n, port: p.Port, text: text,
			intro: []string{"Puerto local fijo del " + n + " en este workspace (vacío cancela):", "Si está ocupado, el reenvío falla y lo dice."}}
	case "port:appear":
		d := &dialog{kind: dlgChoice, purpose: "appear", title: "cuando aparece el " + n, port: p.Port,
			intro: []string{"Qué hace la pestaña puertos cuando el " + n + " empieza a escuchar:"}}
		for _, v := range []string{"notify", "silent", "forward", "open", "ignore"} {
			d.options = append(d.options, option{id: v, name: onAppearNames[v] + " (" + v + ")"})
			if v == p.Config.OnAppear {
				d.at = len(d.options) - 1
			}
		}
		if p.Config.OnAppearFrom == "workspace" {
			d.options = append(d.options, option{id: "", name: "heredar del proyecto"})
		}
		f.dlg = d
	case "port:reset":
		return m.setPort(commands.WorkspacePortOptions{Port: n, Reset: true})
	}
	return nil
}

// openForward abre en el navegador el reenvío vivo de port.
func (m *model) openForward(port uint16) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.act(tabNetwork, func(ctx context.Context) []note {
		res, err := cmds.ForwardOpen(ctx, commands.ForwardTargetOptions{Workspace: ws, Port: strconv.Itoa(int(port))})
		if err != nil {
			return []note{errNote(err)}
		}
		return []note{{st: sOK, text: "Abierto " + res.URL + " en el navegador."}}
	})
}

// stopForward termina el reenvío vivo de port; su panel o su ventana se
// cierran con él.
func (m *model) stopForward(port uint16) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	return m.act(tabNetwork, func(ctx context.Context) []note {
		res, err := cmds.ForwardStop(ctx, commands.ForwardTargetOptions{Workspace: ws, Port: strconv.Itoa(int(port))})
		if err != nil {
			return []note{errNote(err)}
		}
		return []note{{st: sOK, text: fmt.Sprintf("Reenvío del %d (127.0.0.1:%d) terminado.", res.Port, res.Local)}}
	})
}

// setPort guarda en el workspace lo que se cambió de un puerto, como
// `yoby workspace port`.
func (m *model) setPort(opts commands.WorkspacePortOptions) tea.Cmd {
	ws, cmds := m.ficha.ws, m.cmds
	opts.Workspace = ws
	return m.act(tabNetwork, func(ctx context.Context) []note {
		res, err := cmds.WorkspacePort(ctx, opts)
		if err != nil {
			return []note{errNote(err)}
		}
		if !res.Changed {
			return []note{{st: sSub, text: fmt.Sprintf("El %d ya estaba así.", res.Port)}}
		}
		return []note{{st: sOK, text: fmt.Sprintf("Guardado en %s: el %d.", ws, res.Port)}}
	})
}

// submitPort sigue con lo escrito en una ventana de un puerto.
func (m *model) submitPort(d *dialog, text string) tea.Cmd {
	n := strconv.Itoa(int(d.port))
	switch d.purpose {
	case "port-add":
		ws, cmds := m.ficha.ws, m.cmds
		return m.act(tabNetwork, func(ctx context.Context) []note {
			res, err := cmds.WorkspacePort(ctx, commands.WorkspacePortOptions{Workspace: ws, Port: text})
			if err != nil {
				return []note{errNote(err)}
			}
			if !res.Changed {
				return []note{{st: sSub, text: fmt.Sprintf("El %d ya estaba definido en %s.", res.Port, ws)}}
			}
			return []note{{st: sOK, text: fmt.Sprintf("Definido el %d en %s: ⏎ lo reenvía.", res.Port, ws)}}
		})
	case "fwd-local":
		return m.forwardPort(d.port, n+":"+text)
	case "label":
		return m.setPort(commands.WorkspacePortOptions{Port: n, Label: &text})
	case "local":
		return m.setPort(commands.WorkspacePortOptions{Port: n, Local: &text})
	}
	return nil
}

// sourceDot es el punto del origen de un puerto, en el contenedor: verde si
// escucha donde forward llega, amarillo si escucha en otra dirección, gris
// si no escucha. La forma también cambia, por si no se distingue el color.
func sourceDot(p commands.ListenedPort) seg {
	switch {
	case p.Listening && p.Reachable && scopeNames[p.Scope] != "":
		return seg{"● ", sOK}
	case p.Listening:
		return seg{"◐ ", sWarn}
	}
	return seg{"○ ", sMuted}
}

// forwardDot es el punto del reenvío de un puerto en este host: verde
// listo; amarillo reintentando o sin aplicación detrás; rojo si no llega a
// donde escucha, o si está definido y sin reenviar; gris sin reenviar.
func forwardDot(p commands.ListenedPort) seg {
	switch p.Status() {
	case commands.PortStatusOK:
		return seg{"● ", sOK}
	case commands.PortStatusRetrying, commands.PortStatusNoApp:
		return seg{"◐ ", sWarn}
	case commands.PortStatusBroken, commands.PortStatusDown:
		return seg{"✕ ", sDanger}
	}
	return seg{"○ ", sMuted}
}

// originText es dónde escucha un puerto en el contenedor, antes de la flecha.
func originText(p commands.ListenedPort) string {
	switch {
	case !p.Listening:
		return "no escucha"
	case p.Reachable && scopeNames[p.Scope] != "":
		return scopeNames[p.Scope]
	}
	return "otra dirección"
}

// portStatus es el color y el texto del reenvío de un puerto (ADR-0044),
// después de la flecha y de su punto.
func portStatus(p commands.ListenedPort) (lipgloss.Style, string) {
	switch p.Status() {
	case commands.PortStatusOK:
		return sOK, fmt.Sprintf("127.0.0.1:%d", p.Forward.Local)
	case commands.PortStatusRetrying:
		return sWarn, fmt.Sprintf("127.0.0.1:%d, reintentando", p.Forward.Local)
	case commands.PortStatusNoApp:
		return sWarn, fmt.Sprintf("127.0.0.1:%d, sin aplicación detrás", p.Forward.Local)
	case commands.PortStatusBroken:
		return sDanger, fmt.Sprintf("127.0.0.1:%d, pero forward no llega a donde escucha", p.Forward.Local)
	case commands.PortStatusDown:
		return sDanger, "sin reenviar (definido)"
	}
	if p.Listening && originText(p) == "otra dirección" {
		return sSub, "forward no llega a esa dirección"
	}
	return sSub, "sin reenviar"
}

// networkLines son los puertos del workspace, con su estado en color, y el
// detalle del elegido.
func (m *model) networkLines(w int) []bline {
	st := m.ficha.cur()
	rows := m.tabRows()
	hidden := 0
	for _, p := range st.ports.Ports {
		if !visiblePort(p) {
			hidden++
		}
	}
	var out []bline
	if len(rows) == 0 {
		out = append(out, wrapped(sSub, "No escucha ningún puerto TCP en el contenedor, y el workspace no define ninguno.", w)...)
		out = append(out, plain(sText, ""), bline{row: -1, segs: []seg{{"espacio: agregar un puerto.", sMuted}}})
	}
	if len(rows) > 0 {
		out = append(out, bline{row: -1, segs: []seg{{"contenedor → este host", sMuted}}})
	}
	// Cada fila: el punto del origen, el puerto y dónde escucha; la flecha, y
	// el punto del reenvío con su dirección local.
	heads := make([][]seg, len(rows))
	for i, r := range rows {
		p := r.port
		head := []seg{sourceDot(*p), {fmt.Sprintf("%-6d", p.Port), sText}}
		if p.Config.Label != "" {
			head = append(head, seg{p.Config.Label + "  ", sInfo})
		}
		if m.tunnelAt != nil {
			if t := m.tunnelAt(p.Port); t != nil {
				name := seg{"túnel " + t.Name + "  ", sInfo}
				if t.Production {
					name.st = sDanger
				}
				head = append(head, name)
			}
		}
		if st.fresh[p.Port] {
			head = append(head, seg{"nuevo  ", sInfo})
		}
		heads[i] = append(head, seg{originText(*p), sSub})
	}
	for i, r := range rows {
		p := r.port
		color, status := portStatus(*p)
		head := heads[i]
		tail := []seg{{" → ", sMuted}, forwardDot(*p), {status, color}}
		if segsWidth(head)+segsWidth(tail) <= w {
			out = append(out, bline{row: i, head: true, segs: append(head, tail...)})
			continue
		}
		// Si no entra junto al puerto, el reenvío va debajo, partido; y si
		// tampoco entra dónde escucha, también va debajo.
		if segsWidth(heads[i]) <= w {
			out = append(out, bline{row: i, head: true, segs: heads[i]})
		} else {
			last := len(heads[i]) - 1
			out = append(out, bline{row: i, head: true, segs: heads[i][:last]})
			for _, l := range wrap(originText(*p), max(1, w-4)) {
				out = append(out, bline{row: i, segs: []seg{{"    " + l, sSub}}})
			}
		}
		for k, l := range wrap(status, max(1, w-8)) {
			lead := []seg{{"    → ", sMuted}, forwardDot(*p)}
			if k > 0 {
				lead = []seg{{"        ", sMuted}}
			}
			out = append(out, bline{row: i, segs: append(lead, seg{l, color})})
		}
	}
	if hidden > 0 {
		out = append(out, wrapped(sMuted, fmt.Sprintf("%d escondido(s): al aparecer, esconderlo.", hidden), w)...)
	}
	if r, ok := m.selectedRow(); ok && r.port != nil {
		out = append(out, plain(sText, ""))
		out = append(out, m.portDetail(*r.port, w)...)
	}
	return out
}

// portDetail es el detalle del puerto elegido.
func (m *model) portDetail(p commands.ListenedPort, w int) []bline {
	title := fmt.Sprintf("El %d", p.Port)
	if p.Config.Label != "" {
		title += " (" + p.Config.Label + ", " + fromText(p.Config.LabelFrom) + ")"
	}
	listen := "no escucha en el contenedor"
	if p.Listening {
		listen = "escucha en " + map[bool]string{true: scopeNames[p.Scope], false: "otra dirección"}[scopeNames[p.Scope] != "" && p.Reachable]
	}
	fwd := "sin reenviar"
	if p.Forward != nil {
		state := "listo"
		if p.Forward.State == "retrying" {
			state = "reintentando"
		}
		fwd = fmt.Sprintf("reenviado a 127.0.0.1:%d, %s (proceso %d)", p.Forward.Local, state, p.Forward.PID)
	}
	defined := "sin definir: solo aparece mientras escucha"
	switch {
	case p.Config.InWorkspace:
		defined = "en el workspace"
	case p.Config.Declared:
		defined = "en el proyecto"
	}
	local := "el que elija forward"
	if p.Config.Local != 0 {
		local = fmt.Sprintf("%d (%s)", p.Config.Local, fromText(p.Config.LocalFrom))
	}
	lines := []string{
		title + ": " + listen + ".",
		"Reenvío: " + fwd + ".",
		"Definido: " + defined + ".",
		"Puerto local: " + local + ".",
		"Al aparecer: " + onAppearNames[p.Config.OnAppear] + " (" + fromText(p.Config.OnAppearFrom) + ").",
	}
	var out []bline
	if m.tunnelAt != nil {
		if t := m.tunnelAt(p.Port); t != nil {
			st, text := sSub, "Lleva a "+t.Name
			if t.Production {
				st, text = sDanger, text+", de producción"
			}
			out = wrapped(st, text+": "+commands.DisplayText(t.Destination)+".", w)
		}
	}
	for _, l := range lines {
		out = append(out, wrapped(sSub, l, w)...)
	}
	hint := "espacio: más acciones y configurar."
	switch {
	case p.Forward != nil:
		hint = "⏎ lo abre en el navegador · " + hint
	case forwardable(p) && !p.Listening:
		hint = "⏎ lo reenvía cuando escuche · " + hint
	case forwardable(p):
		hint = "⏎ lo reenvía · " + hint
	}
	return append(out, plain(sText, ""), bline{row: -1, segs: []seg{{hint, sMuted}}})
}

// sortedPorts ordena los puertos visibles.
func sortedPorts(ports []commands.ListenedPort) []int {
	var idx []int
	for i, p := range ports {
		if visiblePort(p) {
			idx = append(idx, i)
		}
	}
	slices.SortStableFunc(idx, func(a, b int) int { return int(ports[a].Port) - int(ports[b].Port) })
	return idx
}
