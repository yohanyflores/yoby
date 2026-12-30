package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// La sección `servicios` del control (ADR-0049): lo que da `yoby service
// list`, y sus acciones.

// Mensajes de la sección servicios.
type (
	ctlServicesMsg struct {
		seq uint64
		res commands.ServiceListResult
		err error
	}
	ctlLogsMsg struct {
		seq uint64
		res commands.ServiceLogsResult
		err error
	}
	// ctlResetReviewedMsg es lo que borraría vaciar un servicio.
	ctlResetReviewedMsg struct {
		name string
		res  commands.ServiceResetResult
		err  error
	}
)

// ctlLogs es la salida de un servicio a la vista.
type ctlLogs struct {
	service string
	read    ctlRead[commands.ServiceLogsResult]
	// up es cuántas filas hay debajo de la última a la vista: 0 sigue el
	// final. maxUp, la más alta posible, que fija la vista.
	up, maxUp int
}

func (c *controlModel) readServices() tea.Cmd {
	if c.svcs.loading || c.in.cmds.ServiceList == nil {
		return nil
	}
	return c.background(c.servicesRead())
}

func (c *controlModel) servicesRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	c.svcs.seq, c.svcs.loading = seq, true
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.ServiceList(ctx, ws)
		return ctlServicesMsg{seq: seq, res: res, err: err}
	}
}

// readLogs vuelve a leer la salida a la vista.
func (c *controlModel) readLogs() tea.Cmd {
	if c.logs == nil || c.logs.read.loading || c.sec != secServices || c.settings {
		return nil
	}
	return c.background(c.logsRead())
}

func (c *controlModel) logsRead() func(ctx context.Context) tea.Msg {
	seq := c.next()
	ws, cmds, name := c.ws, c.in.cmds, ""
	if c.logs != nil {
		c.logs.read.seq, c.logs.read.loading, name = seq, true, c.logs.service
	}
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.ServiceLogs(ctx, commands.ServiceLogsOptions{Workspace: ws, Service: name})
		return ctlLogsMsg{seq: seq, res: res, err: err}
	}
}

// selectedService es el servicio elegido, o nil.
func (c *controlModel) selectedService() *commands.ServiceInfo {
	i := c.rows[secServices]
	if c.sec != secServices || i < 0 || i >= c.rowCount(secServices) {
		return nil
	}
	return &c.svcs.res.Services[i]
}

func (c *controlModel) service(name string) *commands.ServiceInfo {
	for i, s := range c.svcs.res.Services {
		if s.Name == name {
			return &c.svcs.res.Services[i]
		}
	}
	return nil
}

// servicePort es el primer puerto conocido de un servicio.
func (c *controlModel) servicePort(name string) (uint16, bool) {
	if s := c.service(name); s != nil && len(s.Ports) > 0 {
		return s.Ports[0], true
	}
	return 0, false
}

func serviceKey(name string) string { return "svc:" + name }

// servicesProject es el proyecto que declara los servicios, también si no se
// pudieron leer: un services.yaml inválido se arregla desde aquí.
func (c *controlModel) servicesProject() string {
	if p := c.svcs.res.Project; p != "" {
		return p
	}
	return c.entry().project
}

// serviceActions son las acciones de la sección: las del servicio elegido, si
// hay uno, editar el archivo que los declara y ver el compose que resulta.
func (c *controlModel) serviceActions() []menuItem {
	if c.sec != secServices {
		return nil
	}
	out := c.selectedServiceActions()
	if p := c.servicesProject(); p != "" {
		out = append(out, menuItem{id: "svc:edit:", key: "e", name: "editar services.yaml de " + p + " en tu editor"})
	}
	return append(out, menuItem{id: "svc:compose:", key: "c", name: "ver el compose final de " + c.ws})
}

// selectedServiceActions son las del servicio elegido. Cada una lleva su
// nombre: la lista puede cambiar con el menú abierto.
func (c *controlModel) selectedServiceActions() []menuItem {
	s := c.selectedService()
	if s == nil {
		return nil
	}
	id := func(action string) string { return "svc:" + action + ":" + s.Name }
	if c.busy[serviceKey(s.Name)] != "" {
		// Mientras arranca, su salida dice qué está haciendo.
		return []menuItem{{id: id("logs"), key: "enter", name: "ver la salida de " + s.Name}}
	}
	on := s.Running
	var out []menuItem
	if !on && s.Declared {
		out = append(out, menuItem{id: id("start"), key: "enter", name: "encender " + s.Name})
	}
	if on {
		out = append(out, menuItem{id: id("logs"), key: "enter", name: "ver la salida de " + s.Name},
			menuItem{id: id("forward"), key: "f", name: "reenviar un puerto de " + s.Name + " a este host"},
			menuItem{id: id("stop"), key: "s", name: "apagar " + s.Name})
	} else {
		out = append(out, menuItem{id: id("logs"), key: "o", name: "ver la salida de " + s.Name})
	}
	if s.Declared {
		// Encender uno que se apagó o falló conserva su contenedor: con otra
		// configuración, hay que volver a crearlo.
		if on || s.Outdated || s.State == "failed" {
			out = append(out, menuItem{id: id("restart"), key: "R", name: "reiniciar " + s.Name + " (lo vuelve a crear, con sus datos)"})
		}
		out = append(out, menuItem{id: id("reset"), key: "v", name: "vaciar los datos de " + s.Name + "…"})
		if s.Auto {
			out = append(out, menuItem{id: id("manual"), key: "p", name: "dejar " + s.Name + " a pedido: no arranca con el workspace"})
		} else {
			out = append(out, menuItem{id: id("auto"), key: "p", name: "arrancar " + s.Name + " con el workspace"})
		}
	}
	return out
}

// doService hace la acción id, `svc:<acción>:<servicio>[:<puerto>]`.
func (c *controlModel) doService(id string) tea.Cmd {
	parts := strings.Split(id, ":")
	if len(parts) < 3 {
		return nil
	}
	if parts[1] == "edit" {
		c.notice[secServices] = nil
		return c.in.startEditFile(c.servicesProject(), servicesFile)
	}
	if parts[1] == "compose" {
		c.logs, c.compose = nil, &ctlCompose{}
		return c.background(c.composeRead())
	}
	name := parts[2]
	s := c.service(name)
	if s == nil {
		c.notice[secServices] = []note{{st: sSub, text: name + " ya no está en la lista."}}
		return nil
	}
	if parts[1] != "logs" && c.busy[serviceKey(name)] != "" {
		return nil
	}
	cmds := c.in.cmds
	switch parts[1] {
	case "start":
		if c.stopped(secServices) {
			return nil
		}
		return c.runService(name, "arrancando", "encender ", cmds.ServiceStart)
	case "restart":
		if c.stopped(secServices) {
			return nil
		}
		return c.runService(name, "reiniciando", "reiniciar ", cmds.ServiceRestart)
	case "stop":
		return c.runService(name, "apagando", "apagar ", cmds.ServiceStop)
	case "logs":
		c.compose, c.logs = nil, &ctlLogs{service: name}
		return c.readLogs()
	case "reset":
		return c.reviewReset(name)
	case "auto", "manual":
		return c.setServiceStart(name, parts[1])
	case "forward":
		return c.askForward(*s)
	case "port":
		if len(parts) == 4 {
			return c.forwardService(name, parts[3])
		}
	}
	return nil
}

// runService enciende, apaga o reinicia un servicio sin bloquear el control:
// la fila dice qué se está haciendo, y las demás siguen disponibles.
func (c *controlModel) runService(name, doing, what string, do func(context.Context, commands.ServiceRunOptions) (commands.ServiceRunResult, error)) tea.Cmd {
	ws := c.ws
	return c.actItem(secServices, serviceKey(name), doing, what+name, func(ctx context.Context) ctlDoneMsg {
		res, err := do(ctx, commands.ServiceRunOptions{Workspace: ws, Services: []string{name}})
		if err != nil {
			return ctlDoneMsg{notice: []note{errNote(err)}, reload: []ctlSection{secServices}, err: err}
		}
		return ctlDoneMsg{notice: textNotes(res.Text()), reload: []ctlSection{secServices}}
	})
}

// setServiceStart cambia en el proyecto cuándo arranca un servicio. No lo
// enciende ni lo apaga.
func (c *controlModel) setServiceStart(name, start string) tea.Cmd {
	cmds, project := c.in.cmds, c.servicesProject()
	return c.actItem(secServices, serviceKey(name), "guardando", "cambiar cuándo arranca "+name, func(ctx context.Context) ctlDoneMsg {
		res, err := cmds.ProjectService(ctx, commands.ProjectServiceOptions{Project: project, Service: name, Start: start})
		if err != nil {
			return ctlDoneMsg{notice: []note{errNote(err)}, reload: []ctlSection{secServices}, err: err}
		}
		return ctlDoneMsg{notice: textNotes(res.Text()), reload: []ctlSection{secServices}}
	})
}

// servicesEdited cuenta cómo terminó el editor de services.yaml y vuelve a
// leer la lista.
func (c *controlModel) servicesEdited(msg editMiseDoneMsg) tea.Cmd {
	if msg.err != nil {
		c.notice[secServices] = []note{errNote(msg.err)}
	} else {
		c.notice[secServices] = textNotes(commands.ProjectFileEditResult{Project: msg.project, Path: msg.res.Path,
			Status: msg.res.Status, Warnings: msg.warnings}.Text())
	}
	return c.reload(secServices)
}

// textNotes son las líneas del resultado de un comando: los avisos, aparte.
func textNotes(text string) []note {
	var out []note
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		st := sOK
		if strings.HasPrefix(l, "Aviso: ") {
			st = sWarn
		}
		out = append(out, note{st: st, text: l})
	}
	return out
}

// askForward reenvía el servicio; con varios puertos pregunta cuál, y sin
// ninguno conocido, pide el número.
func (c *controlModel) askForward(s commands.ServiceInfo) tea.Cmd {
	switch len(s.Ports) {
	case 0:
		c.dlg = &ctlDialog{purpose: "service-port", title: "reenviar " + s.Name, item: s.Name,
			intro: []string{"yoby no conoce los puertos de " + s.Name + ". Puerto en el que escucha (vacío cancela):"}}
		return nil
	case 1:
		return c.forwardService(s.Name, strconv.Itoa(int(s.Ports[0])))
	}
	d := &ctlDialog{purpose: "menu", title: "qué puerto de " + s.Name}
	for _, p := range s.Ports {
		n := strconv.Itoa(int(p))
		d.menu = append(d.menu, menuItem{id: "svc:port:" + s.Name + ":" + n, name: "reenviar el " + n})
	}
	c.dlg = d
	return nil
}

// forwardService reenvía un puerto del servicio como `yoby forward --window`:
// en un panel de la pestaña de reenvíos.
func (c *controlModel) forwardService(name, port string) tea.Cmd {
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		c.notice[secServices] = []note{{st: sWarn, text: "Eso no es un puerto: va de 1 a 65535."}}
		return nil
	}
	ws, cmds := c.ws, c.in.cmds
	spec := name + ":" + strconv.Itoa(int(n))
	return c.actItem(secServices, serviceKey(name), "reenviando", "reenviar "+spec, func(ctx context.Context) ctlDoneMsg {
		res, err := cmds.ForwardWindow(ctx, commands.ForwardOptions{Workspace: ws, Ports: []string{spec}})
		if err != nil {
			return ctlDoneMsg{notice: []note{errNote(err)}, err: err}
		}
		return ctlDoneMsg{notice: []note{{st: sOK, text: res.Text()}}, reload: []ctlSection{secServices}}
	})
}

// reviewReset mira qué borraría vaciar el servicio: nada se borra hasta
// confirmar con el teclado.
func (c *controlModel) reviewReset(name string) tea.Cmd {
	c.busy[serviceKey(name)], c.notice[secServices] = "revisando sus datos", nil
	delete(c.retry, secServices)
	return c.background(c.resetReview(name))
}

func (c *controlModel) resetReview(name string) func(ctx context.Context) tea.Msg {
	ws, cmds := c.ws, c.in.cmds
	return func(ctx context.Context) tea.Msg {
		res, err := cmds.ServiceReset(ctx, commands.ServiceResetOptions{Workspace: ws, Service: name, JSON: true})
		return ctlResetReviewedMsg{name: name, res: res, err: err}
	}
}

func (c *controlModel) resetReviewed(msg ctlResetReviewedMsg) {
	delete(c.busy, serviceKey(msg.name))
	if msg.err != nil {
		done := failed(msg.err, "revisar los datos de "+msg.name, c.resetReview(msg.name))
		c.notice[secServices] = done.notice
		if done.retry != nil {
			c.retry[secServices] = done.retry
		}
		return
	}
	if c.dlg != nil {
		// Otra ventana se abrió mientras tanto: no se tapa con un borrado.
		c.notice[secServices] = []note{{st: sSub, text: "No se vació " + msg.name + ": vuelve a pedirlo."}}
		return
	}
	d := &ctlDialog{purpose: "reset", title: "vaciar " + msg.name, item: msg.name, tail: 1, reset: &msg.res}
	if len(msg.res.Volumes) > 0 {
		d.intro = append(d.intro, "Se borran los datos de "+msg.name+" en "+c.ws+", y no se pueden recuperar:")
		for _, v := range msg.res.Volumes {
			d.intro = append(d.intro, "  "+v)
		}
	} else {
		d.intro = append(d.intro, "Se borra lo que "+msg.name+" haya guardado en su contenedor, y no se puede recuperar.")
	}
	if msg.res.Running {
		d.intro = append(d.intro, "Después se vuelve a encender, vacío.")
	}
	d.intro = append(d.intro, "", "⏎ los borra; esc no borra nada.")
	c.dlg = d
}

func (c *controlModel) resetService(name string, reviewed *commands.ServiceResetResult) tea.Cmd {
	ws, cmds, review := c.ws, c.in.cmds, c.resetReview(name)
	c.busy[serviceKey(name)], c.notice[secServices] = "vaciando", nil
	return c.background(func(ctx context.Context) tea.Msg {
		reload := []ctlSection{secServices}
		res, err := cmds.ServiceReset(ctx, commands.ServiceResetOptions{Workspace: ws, Service: name, Yes: true, JSON: true, Reviewed: reviewed})
		if err != nil {
			// Un corte no repite el borrado: `t` vuelve a revisar.
			msg := failed(err, "revisar los datos de "+name, review)
			msg.sec, msg.item, msg.reload = secServices, serviceKey(name), reload
			return msg
		}
		return ctlDoneMsg{sec: secServices, item: serviceKey(name), reload: reload, notice: textNotes(res.Text())}
	})
}

// keyLogs son las teclas de la salida a la vista; handled es false en las que
// son del control.
func (c *controlModel) keyLogs(s string) (cmd tea.Cmd, handled bool) {
	l := c.logs
	page := max(1, c.in.height-ctlHead-4)
	switch s {
	case "esc", "o":
		c.logs = nil
	case "up", "k":
		l.up++
	case "down", "j":
		l.up--
	case "pgup":
		l.up += page
	case "pgdown":
		l.up -= page
	case "home":
		l.up = l.maxUp
	case "end":
		l.up = 0
	case "r":
		cmd = c.readLogs()
	case "y":
		cmd = c.copyView("la salida de "+l.service, l.read.res.Output)
	case "enter", "m", "space", "f", "s", "v", "R", "e", "p", "c":
	default:
		return nil, false
	}
	l.up = min(max(0, l.up), l.maxUp)
	return cmd, true
}

// ctlCopiedMsg dice cómo terminó copiar la salida o el compose.
type ctlCopiedMsg struct{ note note }

// copyView copia entero lo que está a la vista, no solo las filas que entran:
// el control captura el mouse. Va como se muestra, sin secuencias de control,
// para que pegarlo en una terminal no haga nada raro.
func (c *controlModel) copyView(what, text string) tea.Cmd {
	text = commands.DisplayLines(text)
	if strings.TrimSpace(text) == "" || c.in.cmds.CopyText == nil {
		return nil
	}
	copyText := c.in.cmds.CopyText
	return c.background(func(ctx context.Context) tea.Msg {
		if !copyText(ctx, text) {
			return ctlCopiedMsg{note{st: sWarn, text: "No se copió: este host no tiene un portapapeles que yoby pueda usar."}}
		}
		return ctlCopiedMsg{note{st: sOK, text: "Copiado: " + what + "."}}
	})
}

// logLines es la salida del servicio, en room filas: el final, o el tramo que
// el usuario recorre.
func (c *controlModel) logLines(w, room int) []bline {
	l := c.logs
	out := []bline{{row: -1, segs: []seg{{"salida de " + l.service, sBold}, {" · al día cada 5 s", sMuted}}}, plain(sText, "")}
	if state := readState(l.read, "No se pudo leer la salida: ", "yoby service logs "+c.ws+" "+l.service, c, w); state != nil {
		return append(out, state...)
	}
	res := l.read.res
	if !res.Created || strings.TrimSpace(res.Output) == "" {
		text := l.service + " no escribió nada todavía."
		if !res.Created {
			text = res.Text()
		}
		return append(out, wrapped(sSub, text, w)...)
	}
	// Cada línea se corta por celdas, sin juntar espacios: es la salida de un
	// programa.
	var lines []bline
	for _, line := range strings.Split(strings.TrimRight(commands.DisplayLines(res.Output), "\n"), "\n") {
		for _, part := range hardWrap(line, w) {
			lines = append(lines, plain(sText, part))
		}
	}
	room = max(1, room-len(out))
	l.maxUp = max(0, len(lines)-room)
	l.up = min(l.up, l.maxUp)
	end := len(lines) - l.up
	return append(out, lines[max(0, end-room):end]...)
}

// hardWrap parte s en tramos de w celdas.
func hardWrap(s string, w int) []string {
	var out []string
	var b strings.Builder
	n := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if n+rw > w && n > 0 {
			out = append(out, b.String())
			b.Reset()
			n = 0
		}
		b.WriteRune(r)
		n += rw
	}
	return append(out, b.String())
}

// serviceDot es el punto de un servicio: la forma también cambia, por si no se
// distingue el color.
func serviceDot(s commands.ServiceInfo) seg {
	switch {
	case s.State == "failed":
		return seg{"✕ ", sDanger}
	case s.Outdated:
		return seg{"◆ ", sWarn}
	case s.State == "starting":
		return seg{"◐ ", sInfo}
	case s.State == "running":
		return seg{"● ", sOK}
	}
	return seg{"○ ", sMuted}
}

func (c *controlModel) serviceLines(w int) []bline {
	res := c.svcs.res
	if out := readState(c.svcs, "No se pudieron leer los servicios: ", "yoby service list "+c.ws, c, w); out != nil {
		return out
	}
	if len(res.Services) == 0 {
		return wrapped(sSub, "El proyecto "+res.Project+" no declara servicios. Pulsa e para declararlos en tu editor.", w)
	}
	var out []bline
	for i, s := range res.Services {
		dot := serviceDot(s)
		state := seg{s.StateText(), dot.st}
		if doing := c.busy[serviceKey(s.Name)]; doing != "" {
			state = seg{doing + "…", sInfo}
		}
		out = append(out, bline{row: i, head: true, segs: []seg{dot, {col(s.Name, 18), sBold}, {" ", sText}, state}})
		about := []string{commands.DisplayText(s.Image)}
		if len(s.Ports) > 0 {
			ports := make([]string, len(s.Ports))
			for k, p := range s.Ports {
				ports[k] = strconv.Itoa(int(p))
			}
			word := "puerto "
			if len(ports) > 1 {
				word = "puertos "
			}
			about = append(about, word+strings.Join(ports, ", "))
		}
		switch {
		case !s.Declared:
			about = append(about, "ya no está declarado")
		case !s.Auto:
			about = append(about, "a pedido")
		}
		for _, l := range hardWrap(strings.Join(about, " · "), max(1, w-4)) {
			out = append(out, bline{row: i, segs: []seg{{"    " + l, sMuted}}})
		}
		for _, f := range s.Forwards {
			out = append(out, bline{row: i, segs: []seg{{fmt.Sprintf("    %d → ", f.Port), sMuted}, {fmt.Sprintf("127.0.0.1:%d", f.Local), sOK}}})
		}
		if s.StaleData {
			for _, l := range wrap("Tiene datos creados con otra contraseña: no se enciende hasta vaciarlo.", max(1, w-4)) {
				out = append(out, bline{row: i, segs: []seg{{"    " + l, sDanger}}})
			}
		}
	}
	for _, warning := range res.Warnings {
		out = append(out, plain(sText, ""))
		out = append(out, wrapped(sWarn, "Aviso: "+warning, w)...)
	}
	return out
}

// serviceHints son las teclas de la sección en la barra de abajo.
func (c *controlModel) serviceHints() [][2]string {
	if c.logs != nil || c.compose != nil {
		return [][2]string{{"↑↓", "recorrer"}, {"y", "copiar"}, {"r", "leer"}, {"esc", "volver"}}
	}
	// Vaciar está en el menú: en la barra no entran todas.
	short := map[string]string{"start": "encender", "logs": "salida", "forward": "reenviar", "stop": "apagar",
		"auto": "arranque", "manual": "arranque", "edit": "editar", "compose": "compose"}
	return actionHints(c.serviceActions(), short)
}

// actionHints son las acciones con un nombre corto en short, y el menú.
func actionHints(items []menuItem, short map[string]string) [][2]string {
	var out [][2]string
	for _, it := range items {
		if name := short[strings.Split(it.id, ":")[1]]; name != "" && it.key != "" {
			key := it.key
			if key == "enter" {
				key = "⏎"
			}
			out = append(out, [2]string{key, name})
		}
	}
	if len(items) > 0 {
		out = append(out, [2]string{"m", "acciones"})
	}
	return append(out, [2]string{"r", "consultar"})
}

// keyAction es la acción de items con esa tecla, o "".
func keyAction(items []menuItem, key string) string {
	if i := slices.IndexFunc(items, func(it menuItem) bool { return it.key == key }); i >= 0 {
		return items[i].id
	}
	return ""
}
