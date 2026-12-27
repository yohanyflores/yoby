package tui

import (
	"context"
	"fmt"
	"io"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Agentes en administrar (design.md, decisión 6): las definiciones salen
// del catálogo sin conectarse; las versiones, de una consulta por servidor
// a la vista.

// agentQuery es la consulta de los agentes de un servidor: en curso, o su
// última respuesta.
type agentQuery struct {
	running bool
	cancel  context.CancelFunc
	seq     uint64
	// answered dice que respondió; agents, lo que hay en él, por agente.
	answered bool
	agents   map[string]commands.AgentListEntry
	// fail es por qué no respondió la última.
	fail *failure
	// again pide repetirla al responder: empezó antes de que terminara una
	// instalación o una actualización, así que no la ve.
	again bool
}

// agentOp es la instalación o la actualización de un agente en un
// servidor: una sola por par a la vez.
type agentOp struct {
	running bool
	upgrade bool
	cancel  context.CancelFunc
	seq     uint64
	// Lo que dejó al terminar: el resultado, o por qué falló.
	out  *commands.AgentOutcome
	fail *failure
}

// agentsListedMsg es la respuesta de la consulta de un servidor.
type agentsListedMsg struct {
	target string
	seq    uint64
	res    commands.AgentListResult
	err    error
}

// agentDoneMsg es el resultado de instalar o actualizar.
type agentDoneMsg struct {
	agent, target string
	seq           uint64
	upgrade       bool
	res           commands.AgentResult
	err           error
}

func agentKey(agent, target string) string { return agent + "@" + target }

// admAgent es el agente id de las definiciones.
func (m *model) admAgent(id string) *commands.AgentListEntry {
	for i := range m.ad.agents {
		if m.ad.agents[i].ID == id {
			return &m.ad.agents[i]
		}
	}
	return nil
}

// queryAgents consulta, en segundo plano y sin preguntas, los agentes de
// cada servidor a la vista; sin force, solo los que no se consultaron.
func (m *model) queryAgents(force bool) tea.Cmd {
	if !m.ad.loaded {
		return nil
	}
	var cmds []tea.Cmd
	for _, t := range m.ad.opts.targets {
		if !m.admTargetShown(t.ID) {
			continue
		}
		if q := m.agentQ[t.ID]; q != nil && (q.running || !force && (q.answered || q.fail != nil)) {
			continue
		}
		cmds = append(cmds, m.queryAgentsOf(t.ID))
	}
	return tea.Batch(cmds...)
}

// queryAgentsOf consulta los agentes del servidor id. Lo que ya se sabía
// se muestra mientras tanto.
func (m *model) queryAgentsOf(id string) tea.Cmd {
	if q := m.agentQ[id]; q != nil && q.running {
		return nil
	}
	m.seq++
	ctx, cancel := context.WithCancel(commands.WithoutPrompts(m.ctx))
	q := &agentQuery{running: true, cancel: cancel, seq: m.seq}
	if old := m.agentQ[id]; old != nil {
		q.answered, q.agents = old.answered, old.agents
	}
	m.agentQ[id] = q
	seq, cmds := m.seq, m.cmds
	return m.background(func() tea.Msg {
		defer cancel()
		res, err := cmds.AgentList(ctx, commands.AgentListOptions{Target: id})
		return agentsListedMsg{target: id, seq: seq, res: res, err: err}
	})
}

func (m *model) agentsListed(msg agentsListedMsg) tea.Cmd {
	q := m.agentQ[msg.target]
	if q == nil || q.seq != msg.seq {
		return nil
	}
	// Un servidor que ya no está a la vista no se muestra.
	if !m.admTargetShown(msg.target) {
		delete(m.agentQ, msg.target)
		return nil
	}
	q.running = false
	// Empezó antes de que terminara una operación: lo que dice ya no vale.
	if q.again {
		q.again = false
		if m.quitting {
			return nil
		}
		return m.queryAgentsOf(msg.target)
	}
	if msg.err != nil {
		q.fail = newFailure("", msg.err, false, nil)
		q.answered, q.agents = false, nil
		return nil
	}
	q.fail, q.answered, q.agents = nil, true, map[string]commands.AgentListEntry{}
	for _, a := range msg.res.Agents {
		q.agents[a.ID] = a
	}
	return nil
}

// agentInstalled dice si se sabe que agent está o no está en target; ok, si
// se sabe.
func (m *model) agentInstalled(agent, target string) (installed, ok bool) {
	q := m.agentQ[target]
	if q == nil || !q.answered {
		return false, false
	}
	return q.agents[agent].Installed, true
}

// startAgentOp instala o actualiza agent en target, en segundo plano y sin
// preguntas, o con la terminal cedida. Una segunda a la vez no se lanza.
func (m *model) startAgentOp(agent, target string, upgrade, ceded bool) tea.Cmd {
	key := agentKey(agent, target)
	if op := m.agentOps[key]; op != nil && op.running {
		return nil
	}
	m.seq++
	ctx, cancel := context.WithCancel(m.ctx)
	m.agentOps[key] = &agentOp{running: true, upgrade: upgrade, cancel: cancel, seq: m.seq}
	seq, cmds := m.seq, m.cmds
	run := func(ctx context.Context) (commands.AgentResult, error) {
		if upgrade {
			return cmds.AgentUpgrade(ctx, commands.AgentUpgradeOptions{Agents: []string{agent}, Target: target})
		}
		return cmds.AgentInstall(ctx, commands.AgentInstallOptions{Agents: []string{agent}, Target: target})
	}
	done := func(res commands.AgentResult, err error) agentDoneMsg {
		return agentDoneMsg{agent: agent, target: target, seq: seq, upgrade: upgrade, res: res, err: err}
	}
	if !ceded {
		ctx = commands.WithoutPrompts(ctx)
		return m.background(func() tea.Msg {
			defer cancel()
			return done(run(ctx))
		})
	}
	verb := "instalando"
	if upgrade {
		verb = "actualizando"
	}
	cr := &cededRun{intro: fmt.Sprintf("yoby: %s %s en %s en esta terminal; Ctrl+C lo cancela.\n", verb, agent, target), ceding: m.ceding, cancel: cancel}
	var res commands.AgentResult
	var err error
	cr.run = func(io.Writer) { res, err = run(ctx) }
	return tea.Exec(cr, func(error) tea.Msg {
		cancel()
		return done(res, err)
	})
}

func (m *model) agentDone(msg agentDoneMsg) tea.Cmd {
	key := agentKey(msg.agent, msg.target)
	op := m.agentOps[key]
	if op == nil || op.seq != msg.seq {
		return nil
	}
	what := "una instalación"
	if msg.upgrade {
		what = "una actualización"
	}
	// Con el filtro de ahora: un servidor oculto no se nombra, no se vuelve
	// a consultar y no ofrece repetir con la terminal.
	if !m.admTargetShown(msg.target) {
		delete(m.agentOps, key)
		// Una consulta en curso sigue contando hasta que responde, y
		// agentsListed la descarta: la salida la espera.
		if q := m.agentQ[msg.target]; q == nil || !q.running {
			delete(m.agentQ, msg.target)
		}
		m.notice = "terminó " + what + " en un servidor fuera del filtro"
		return nil
	}
	op.running = false
	if msg.err != nil {
		op.fail = newFailure("", msg.err, false, nil)
		m.notice = "no se pudo " + map[bool]string{false: "instalar", true: "actualizar"}[msg.upgrade] + " " + msg.agent + " en " + msg.target
	} else if len(msg.res.Agents) > 0 {
		out := msg.res.Agents[0]
		op.out = &out
		m.notice = msg.agent + " en " + msg.target + ": " + outcomeText(out)
	}
	if m.quitting {
		return nil
	}
	// Una consulta que empezó antes de terminar la operación no la ve: se
	// repite cuando responde.
	if q := m.agentQ[msg.target]; q != nil && q.running {
		q.again = true
		return nil
	}
	return m.queryAgentsOf(msg.target)
}

// outcomeText es lo que dejó una instalación o una actualización.
func outcomeText(o commands.AgentOutcome) string {
	switch string(o.Status) {
	case "installed":
		return "instalado " + o.Version
	case "updated":
		return "actualizado a " + o.Version
	case "unchanged":
		return "ya estaba en la última versión (" + o.Version + ")"
	}
	return o.Error
}

// canAgentTerm dice si t sirve en el servidor elegido de la ficha de un
// agente: lo último que falló fue la conexión SSH.
func (m *model) canAgentTerm() (target string, ok bool) {
	if m.adm.kind != kindAgents || m.adm.col != 2 {
		return "", false
	}
	rows := m.adminFichaRows()
	if m.adm.row >= len(rows) {
		return "", false
	}
	target = rows[m.adm.row]
	op := m.agentOps[agentKey(m.adminSel(), target)]
	return target, op != nil && !op.running && op.fail != nil && op.fail.code == "target.ssh_failed"
}

// agentTargetSel es el servidor elegido en la ficha de un agente.
func (m *model) agentTargetSel() string {
	if m.adm.kind != kindAgents || m.adm.col != 2 {
		return ""
	}
	rows := m.adminFichaRows()
	if m.adm.row >= len(rows) {
		return ""
	}
	return rows[m.adm.row]
}

// agentActions son las acciones de `espacio` sobre un agente: instalar o
// actualizar en el servidor elegido de su ficha, repetir con la terminal y
// volver a consultar.
func (m *model) agentActions() []menuItem {
	var out []menuItem
	agent := m.adminSel()
	if t := m.agentTargetSel(); t != "" && agent != "" {
		op := m.agentOps[agentKey(agent, t)]
		if installed, ok := m.agentInstalled(agent, t); ok && (op == nil || !op.running) {
			if installed {
				out = append(out, menuItem{id: "adm:agent-upgrade", name: "actualizar " + agent + " en " + t})
			} else {
				out = append(out, menuItem{id: "adm:agent-install", name: "instalar " + agent + " en " + t})
			}
		}
		if _, ok := m.canAgentTerm(); ok {
			out = append(out, menuItem{id: "adm:agent-term", key: "t", name: "repetir con la terminal"})
		}
	}
	return append(out, menuItem{id: "adm:agents", key: "r", name: "volver a consultar los servidores"})
}

// doAgent hace una acción de agentes.
func (m *model) doAgent(id string) tea.Cmd {
	agent, t := m.adminSel(), m.agentTargetSel()
	switch id {
	case "adm:agents":
		return m.queryAgents(true)
	case "adm:agent-install", "adm:agent-upgrade":
		if agent == "" || t == "" {
			return nil
		}
		return m.startAgentOp(agent, t, id == "adm:agent-upgrade", false)
	case "adm:agent-term":
		t, ok := m.canAgentTerm()
		if !ok {
			return nil
		}
		return m.startAgentOp(agent, t, m.agentOps[agentKey(agent, t)].upgrade, true)
	}
	return nil
}

// agentRowSegs es la fila de un agente: su nombre y su origen.
func (m *model) agentRowSegs(id string, nameSt lipgloss.Style, room int) []seg {
	segs := []seg{{" ", sText}, {id, nameSt}}
	a := m.admAgent(id)
	if a == nil {
		return segs
	}
	origin := seg{"  " + string(a.Origin), sMuted}
	if a.Name != "" {
		if both := (seg{"  " + a.Name + " · " + string(a.Origin), sMuted}); width(append(segs, both)...) <= room {
			return append(segs, both)
		}
	}
	return append(segs, origin)
}

// agentHead es la cabecera de la ficha de un agente.
func (m *model) agentHead(id string) []string {
	a := m.admAgent(id)
	if a == nil {
		return []string{sBold.Render(id)}
	}
	head := []string{sBold.Render(id)}
	if a.Name != "" {
		head = append(head, sSub.Render(a.Name))
	}
	origin := "de yoby"
	if string(a.Origin) != "yoby" {
		origin = "del catálogo"
	}
	return append(head, sMuted.Render(origin))
}

// agentTabBody es la pestaña `servidores` de un agente: la versión en cada
// servidor a la vista, y los ocultos contados.
func (m *model) agentTabBody(w int) []string {
	agent := m.adminSel()
	rows := m.adminFichaRows()
	var all []string
	for _, t := range m.ad.opts.targets {
		all = append(all, t.ID)
	}
	_, hidden := split(all, m.admTargetShown)
	var out []string
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	// Una fila por servidor, para que la elegida coincida con su línea; los
	// errores, debajo de la lista.
	var errs []string
	for _, t := range rows {
		mark, text, st := m.agentState(agent, t)
		out = append(out, st.Render(mark+" ")+sText.Render(t)+st.Render("  "+text))
		if op := m.agentOps[agentKey(agent, t)]; op != nil && !op.running && op.fail != nil {
			cli := "yoby agent install " + agent + " --target " + t
			if op.upgrade {
				cli = "yoby agent upgrade " + agent + " --target " + t
			}
			errs = append(errs, t+": "+m.adminPrivate(op.fail.message, op.fail.code, op.fail.catalog, cli))
		}
	}
	if len(errs) > 0 {
		out = append(out, "")
		for _, e := range errs {
			add(sDanger, e)
		}
	}
	switch {
	case len(all) == 0:
		add(sSub, "No hay servidores en el catálogo.")
	case len(rows) == 0:
		add(sSub, "Ningún servidor a la vista: "+namedCount(nil, hidden)+".")
	case hidden > 0:
		add(sMuted, "y "+namedCount(nil, hidden)+".")
	}
	if len(rows) > 0 {
		out = append(out, "")
		if _, ok := m.canAgentTerm(); ok {
			add(sSub, "t lo repite con la terminal, por si pide algo.")
		}
		add(sMuted, "espacio instala o actualiza en el servidor elegido; r vuelve a consultar.")
	}
	return out
}

// agentState es lo que se sabe de agent en target: la operación en curso,
// su resultado o la última consulta.
func (m *model) agentState(agent, target string) (mark, text string, st lipgloss.Style) {
	op := m.agentOps[agentKey(agent, target)]
	if op != nil && op.running {
		if op.upgrade {
			return "◐", "actualizando…", sInfo
		}
		return "◐", "instalando…", sInfo
	}
	q := m.agentQ[target]
	// Un fallo se dice junto a lo que respondió la consulta, si respondió.
	if op != nil && op.fail != nil {
		verb := "no se pudo instalar"
		if op.upgrade {
			verb = "no se pudo actualizar"
		}
		if q == nil || !q.answered {
			return "✕", verb, sDanger
		}
		if a := q.agents[agent]; a.Installed {
			verb = a.Version + " · " + verb
		}
		return "✕", verb, sDanger
	}
	var known string
	switch {
	case q != nil && q.answered:
		if a := q.agents[agent]; a.Installed {
			known = a.Version
			mark, st = "●", sOK
		} else {
			known = "no instalado"
			mark, st = "○", sMuted
		}
	case q != nil && q.running:
		return "◐", "consultando…", sInfo
	case q != nil && q.fail != nil:
		return "✕", "no responde", sDanger
	default:
		return "·", "sin consultar", sMuted
	}
	if op != nil && op.out != nil {
		known += " · " + outcomeText(*op.out)
	}
	if q.running {
		known += " · consultando…"
	}
	return mark, known, st
}

// agentsBusy cuenta las consultas y las operaciones de agentes en curso.
func (m *model) agentsBusy() int {
	n := 0
	for _, q := range m.agentQ {
		if q.running {
			n++
		}
	}
	for _, op := range m.agentOps {
		if op.running {
			n++
		}
	}
	return n
}

// cancelAgents corta las consultas y las operaciones de agentes en curso:
// cancelar una actualización deja el agente usable (decisión 6).
func (m *model) cancelAgents() {
	for _, q := range m.agentQ {
		if q.running {
			q.cancel()
		}
	}
	for _, op := range m.agentOps {
		if op.running {
			op.cancel()
		}
	}
}
