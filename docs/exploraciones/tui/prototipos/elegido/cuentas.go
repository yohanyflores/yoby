package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Agentes con sus cuentas, y la experiencia de cada workspace.

// agent es un agente instalado en un servidor. yoby conoce la versión instalada;
// la última solo la sabe al actualizar.
type agent struct {
	name, server, version string
	updating              bool
}

func (a agent) id() string { return a.name + " · " + a.server }

// account es una cuenta guardada: es de un agente, en un servidor, para una
// identidad, y la usan todos los workspaces de esa identidad ahí.
type account struct {
	agent, server, ident, name string
	active                     bool
}

var withAccounts = []string{"claude", "codex"}

const latest = "v6"

// changes es lo que trae cada experiencia respecto de la anterior.
var changes = map[string][]string{
	"v6": {"+ editor del workspace para zellij y git", "~ micro 2.0.14 → 2.0.15"},
	"v5": {"- gh y glab salen de la imagen: van en tu perfil"},
}

func (m model) agent(id string) *agent {
	if i := slices.IndexFunc(m.s.agents, func(a agent) bool { return a.id() == id }); i >= 0 {
		return &m.s.agents[i]
	}
	return nil
}

func (m model) accounts(ok func(account) bool) (out []account) {
	for _, a := range m.s.accounts {
		if i := m.ident(a.ident); ok(a) && i != nil && m.identOn(*i) {
			out = append(out, a)
		}
	}
	return out
}

// accountsOf son las cuentas que puede usar un workspace.
func (m model) accountsOf(w workspace) []account {
	return m.accounts(func(a account) bool { return a.server == w.server && a.ident == w.ident })
}

func (m model) accountLines(accs []account, iw int, withAgent bool) (lines []string, links []link) {
	for _, a := range accs {
		mark := S("  ○ ", sMuted)
		if a.active {
			mark = S("  ● ", sOK)
		}
		segs := []seg{mark}
		if withAgent {
			segs = append(segs, S(fmt.Sprintf("%-8s", a.agent), sSub))
		}
		segs = append(segs, S(fmt.Sprintf("%-14s", a.name), sText))
		if !withAgent {
			segs = append(segs, S(a.ident, sMuted))
		}
		lines = append(lines, paint(iw, nil, segs...))
		links = append(links, link{use: a})
	}
	return lines, links
}

// affected dice en qué workspaces cambia una cuenta. Los que el filtro deja fuera
// se cuentan sin nombrarlos.
func (m model) affected(a account) string {
	var names []string
	hidden := 0
	for _, w := range m.s.ws {
		if w.server == a.server && w.ident == a.ident {
			if m.wsOn(w) {
				names = append(names, w.id)
			} else {
				hidden++
			}
		}
	}
	if hidden > 0 {
		names = append(names, fmt.Sprintf("%d fuera del filtro", hidden))
	}
	if len(names) == 0 {
		return "ningún workspace todavía"
	}
	return strings.Join(names, ", ")
}

func (m model) use(a account) model {
	m.s.accounts = slices.Clone(m.s.accounts)
	for i := range m.s.accounts {
		x := &m.s.accounts[i]
		if x.agent == a.agent && x.server == a.server && x.ident == a.ident {
			x.active = x.name == a.name
		}
	}
	m.flash = a.agent + " usa " + a.name + " en " + m.affected(a)
	return m
}

type loginMsg struct{ a account }
type updatedMsg struct{ id string }

func (m model) updateAgent(id string) (model, tea.Cmd) {
	a := m.agent(id)
	if a == nil || a.updating {
		return m, nil
	}
	if s := m.srv(a.server); s != nil && s.err != "" {
		m.flash = a.server + " no responde"
		return m, nil
	}
	a.updating = true
	m.flash = "actualizando " + a.name + " en " + a.server + "…"
	return m, tea.Tick(1200*time.Millisecond, func(time.Time) tea.Msg { return updatedMsg{id} })
}

func bump(v string) string {
	i := strings.LastIndex(v, ".")
	n := 0
	fmt.Sscan(v[i+1:], &n)
	return fmt.Sprintf("%s.%d", v[:i], n+2)
}

// outdated son los workspaces a la vista con una experiencia anterior.
func (m model) outdated() []string {
	return m.wsOf(func(w workspace) bool { return w.exp != latest && w.st != unknown && !w.busy() && !w.creating })
}

func (m model) lit() []string {
	return m.wsOf(func(w workspace) bool { return w.st == running && !w.busy() })
}

// setExperience cambia la experiencia de los workspaces y elimina su contenedor,
// que se crea de nuevo al abrir.
func (m model) setExperience(ids []string, to string) model {
	for _, id := range ids {
		w := m.ws(id)
		w.prev, w.exp = w.exp, to
		if w.st == running {
			w.st, w.windows = stopped, 0
		}
	}
	m.flash = fmt.Sprintf("%s usa la experiencia %s al abrirlo", ids[0], to)
	if len(ids) > 1 {
		m.flash = fmt.Sprintf("%d workspaces usan la experiencia %s al abrirlos", len(ids), to)
	}
	return m
}
