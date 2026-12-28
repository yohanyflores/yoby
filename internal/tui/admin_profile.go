package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// El perfil en administrar (design.md, decisión 3): una entidad con una sola
// fila, `perfil`, para que las teclas valgan igual que en las demás. Su ficha
// sale de ProfileShow, que no se conecta a nada.

// profileRow es la única fila de la lista del perfil.
const profileRow = "perfil"

// profileState es lo que se leyó del perfil.
type profileState struct {
	loading bool
	seq     uint64
	res     *commands.ProfileShowResult
	fail    *failure
}

// profileMsg es la lectura del perfil.
type profileMsg struct {
	seq uint64
	res commands.ProfileShowResult
	err error
}

// loadProfile lee el perfil en segundo plano.
func (m *model) loadProfile() tea.Cmd {
	if m.profile == nil {
		m.profile = &profileState{}
	}
	m.seq++
	m.profile.seq, m.profile.loading = m.seq, true
	seq, ctx, cmds := m.seq, m.ctx, m.cmds
	return m.background(func() tea.Msg {
		res, err := cmds.ProfileShow(ctx)
		return profileMsg{seq: seq, res: res, err: err}
	})
}

func (m *model) profileLoaded(msg profileMsg) {
	p := m.profile
	if p == nil || p.seq != msg.seq {
		return
	}
	p.loading = false
	if msg.err != nil {
		// Lo leído antes ya no vale: no se muestra ni se fija según eso.
		p.res, p.fail = nil, newFailure("", msg.err, false, nil)
		return
	}
	res := msg.res
	p.res, p.fail = &res, nil
}

// profileRowSegs es la fila del perfil: qué declara, si entra.
func (m *model) profileRowSegs(nameSt lipgloss.Style, room int) []seg {
	segs := []seg{{" ", sText}, {profileRow, nameSt}}
	if p := m.profile; p != nil && p.res != nil {
		r := p.res
		var parts []string
		if n := len(r.Tools); n > 0 {
			parts = append(parts, itoa(n)+" herr.")
		}
		if n := len(r.Dotfiles); n > 0 {
			parts = append(parts, itoa(n)+" dotfiles")
		}
		if n := len(r.Persist); n > 0 {
			parts = append(parts, itoa(n)+" carpetas")
		}
		if len(parts) > 0 {
			if s := (seg{"  " + strings.Join(parts, " · "), sMuted}); width(append(segs, s)...) <= room {
				segs = append(segs, s)
			}
		}
	}
	return segs
}

// profileHead es la cabecera de la ficha del perfil.
func (m *model) profileHead() []string {
	head := []string{sBold.Render(profileRow), sSub.Render("lo comparten todos tus workspaces")}
	if p := m.profile; p != nil && p.res != nil {
		if p.res.ConfigExists {
			head = append(head, sMuted.Render(p.res.ConfigPath))
		} else {
			head = append(head, sMuted.Render("sin "+p.res.ConfigPath))
		}
	}
	return head
}

// profileTabBody son las filas de la pestaña elegida de la ficha del perfil.
func (m *model) profileTabBody(w int) []string {
	var out []string
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	p := m.profile
	switch {
	case p == nil || p.res == nil && p.fail == nil:
		add(sInfo, "leyendo el perfil…")
		return out
	case p.res == nil:
		add(sDanger, "No se pudo leer el perfil: "+m.adminPrivate(p.fail.message, p.fail.code, p.fail.catalog, "yoby profile show"))
		return out
	}
	r := p.res
	switch m.adm.tab {
	case 0:
		out = append(out, m.opLines(miseKey(""), "yoby profile lock", w)...)
		switch {
		case !r.ConfigExists:
			add(sSub, "El perfil no declara herramientas: no hay "+r.ConfigPath+".")
			if r.Lock.Exists {
				add(sWarn, "Tiene un lockfile sin "+r.ConfigPath+": fijar necesita ese archivo.")
			} else {
				add(sMuted, "Sin lockfile: no hace falta, no hay herramientas.")
			}
			out = append(out, "")
			add(sMuted, "espacio edita "+r.ConfigPath+" con tu editor.")
		case len(r.Tools) == 0:
			add(sSub, r.ConfigPath+" no declara herramientas.")
			if r.Lock.Exists {
				add(sWarn, "El lockfile sobra: fijar lo borra.")
			} else {
				add(sMuted, "Sin lockfile: no hace falta, no hay herramientas.")
			}
			out = append(out, "")
			add(sMuted, "espacio edita "+r.ConfigPath+" con tu editor o fija las herramientas.")
		}
		if len(r.Tools) == 0 {
			break
		}
		text, st := lockLine(r.Lock)
		add(st, text)
		out = append(out, "")
		out = append(out, toolLines(r.Tools, w)...)
		out = append(out, "")
		add(sMuted, "«Fijada» es que figura en el lockfile, como lo comprueba open, sin mirar la versión.")
		out = append(out, "")
		add(sMuted, "espacio edita "+r.ConfigPath+" con tu editor o fija las herramientas.")
	case 1:
		if len(r.Dotfiles) == 0 {
			add(sSub, "El perfil no declara dotfiles.")
		}
		for _, d := range r.Dotfiles {
			how := "lo edita"
			if string(d.Kind) == "replace" {
				how = "lo reemplaza"
			}
			out = append(out, pairLines("", commands.DisplayText(d.Target), how, sText, sText, sMuted, w)...)
		}
	default:
		if len(r.Persist) == 0 {
			add(sSub, "El perfil no declara carpetas persistentes.")
		}
		for _, c := range r.Persist {
			out = append(out, pairLines("", commands.DisplayText(c.Path), "nivel "+string(c.Level), sText, sText, sMuted, w)...)
		}
	}
	return out
}
