package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Proyectos en administrar (design.md, decisión 5): los datos de
// ProjectList sin filtro, con la visibilidad de administrar.

// admProjectItem es el proyecto id de los datos de administrar.
func (m *model) admProjectItem(id string) *commands.ProjectListItem {
	for i := range m.ad.opts.projects {
		if m.ad.opts.projects[i].ID == id {
			return &m.ad.opts.projects[i]
		}
	}
	return nil
}

// admProjectShown: sin filtro, todos; con uno, los que tienen alguna label
// del filtro.
func (m *model) admProjectShown(id string) bool {
	if len(m.filter) == 0 {
		return true
	}
	return inFilter(m.admProject(id), m.filter)
}

// admLabels son las labels a la vista de p: con un filtro, solo las suyas.
func (m *model) admLabels(labels []string) []string {
	if len(m.filter) == 0 {
		return slices.Clone(labels)
	}
	var out []string
	for _, l := range labels {
		if slices.Contains(m.filter, l) {
			out = append(out, l)
		}
	}
	return out
}

// loadProjectIcons pide los íconos de los proyectos a la vista: los que no
// tienen workspaces no los pidió el día a día.
func (m *model) loadProjectIcons() tea.Cmd {
	var cmds []tea.Cmd
	for _, p := range m.ad.opts.projects {
		if m.admProjectShown(p.ID) {
			cmds = append(cmds, m.requestIcon(p.Icon))
		}
	}
	return tea.Batch(cmds...)
}

// projectRowSegs es la fila de un proyecto: su ícono, sus labels a la vista
// y cuántos workspaces tiene a la vista.
func (m *model) projectRowSegs(id string, nameSt lipgloss.Style, room, x, y int) ([]seg, *tea.Image) {
	p := m.admProjectItem(id)
	if p == nil {
		return []seg{{id, nameSt}}, nil
	}
	icon, img := m.smallIcon(p.Icon, x+1, y)
	segs := []seg{{" ", sText}, icon, {id, nameSt}}
	visible, _ := split(p.Workspaces, m.admWsShown)
	full, short := seg{"  " + wsCount(len(visible)), sMuted}, seg{"  " + itoa(len(visible)) + " ws", sMuted}
	labels := m.admLabels(p.Labels)
	l := seg{"  " + strings.Join(labels, ", "), sInfo}
	// Lo que entre: las labels y la cantidad entera, o abreviada; sin lugar
	// para las labels, solo la cantidad. La ficha dice todo.
	var count seg
	switch {
	case len(labels) > 0 && width(append(segs, l, full)...) <= room:
		segs, count = append(segs, l), full
	case len(labels) > 0 && width(append(segs, l, short)...) <= room:
		segs, count = append(segs, l), short
	case width(append(segs, full)...) <= room:
		count = full
	default:
		count = short
	}
	return append(segs, count), img
}

// wsCount es «sin workspaces», «1 workspace» o «N workspaces».
func wsCount(n int) string {
	switch n {
	case 0:
		return "sin workspaces"
	case 1:
		return "1 workspace"
	}
	return itoa(n) + " workspaces"
}

// projectHead es la cabecera de la ficha de un proyecto.
func (m *model) projectHead(p *commands.ProjectListItem) []string {
	labels := sMuted.Render("sin labels")
	if l := m.admLabels(p.Labels); len(l) > 0 {
		labels = sInfo.Render(strings.Join(l, ", "))
	}
	// Cuenta también los ocultos: con alguno, no se ofrece borrar.
	n := len(p.Workspaces)
	uses := sSub.Render("sin workspaces")
	if n > 0 {
		uses = sSub.Render("tiene " + wsCountOne(n))
	}
	return []string{sBold.Render(p.ID), labels, uses}
}

// wsCountOne es «un workspace» o «N workspaces».
func wsCountOne(n int) string {
	if n == 1 {
		return "un workspace"
	}
	return itoa(n) + " workspaces"
}

// projectTabBody son las filas de la pestaña elegida de la ficha de un
// proyecto. Ninguna se conecta a nada.
func (m *model) projectTabBody(w int) []string {
	p := m.admProjectItem(m.adminSel())
	if p == nil {
		return nil
	}
	var out []string
	add := func(st lipgloss.Style, text string) {
		for _, l := range wrap(text, w) {
			out = append(out, st.Render(l))
		}
	}
	switch m.adm.tab {
	case 0:
		if len(p.Repositories) == 0 {
			add(sSub, "No declara repositorios.")
		}
		for i, r := range p.Repositories {
			line := sText.Render(r.Name)
			if i == 0 {
				line += sInfo.Render("  principal")
			}
			out = append(out, line)
			for _, l := range wrap(r.URL, max(1, w-2)) {
				out = append(out, "  "+sMuted.Render(l))
			}
		}
	case 1:
		if len(p.Identities) == 0 {
			add(sSub, "No permite ninguna identidad: e permite elegirlas.")
		}
		// Las que permite un proyecto a la vista están a la vista.
		ids := slices.Clone(p.Identities)
		slices.Sort(ids)
		for _, id := range ids {
			out = append(out, sText.Render(id))
		}
	case 3:
		return m.projectToolsBody(p, w)
	default:
		rows := m.adminFichaRows()
		_, hidden := split(p.Workspaces, m.admWsShown)
		for _, ws := range rows {
			if e := m.entries[ws]; e != nil {
				mark, text, st := m.stateLook(e)
				out = append(out, st.Render(mark+" ")+sText.Render(ws)+sMuted.Render("  "+e.target+" · "+text))
			} else {
				out = append(out, sText.Render("  "+ws))
			}
		}
		switch {
		case len(p.Workspaces) == 0:
			add(sSub, "No tiene workspaces.")
		case len(rows) == 0:
			add(sSub, "Ninguno a la vista: "+namedCount(nil, hidden)+".")
		case hidden > 0:
			add(sMuted, "y "+namedCount(nil, hidden)+".")
		}
		if len(p.Workspaces) > 0 {
			out = append(out, "")
			add(sMuted, "No se puede borrar mientras tenga workspaces.")
		}
	}
	return out
}

// buildProjectEditForm arma el formulario de proyecto con los valores de
// f.edit: el nombre fijo, solo las labels a la vista (las demás se
// conservan al guardar) y el estilo de su ícono.
func (m *model) buildProjectEditForm(f *form) {
	p := m.admProjectItem(f.edit)
	m.buildProjectForm(f)
	if p == nil {
		return
	}
	name := f.field("nombre")
	name.value, name.fixed = p.ID, true
	labels := f.field("labels")
	labels.items = m.admLabels(p.Labels)
	for _, l := range labels.items {
		if !slices.Contains(labels.opts, l) {
			labels.opts = append(labels.opts, l)
		}
	}
	for _, l := range p.Labels {
		if !slices.Contains(labels.items, l) {
			f.hiddenLabels = append(f.hiddenLabels, l)
		}
	}
	idents := f.field("identidades")
	idents.items = slices.Clone(p.Identities)
	for _, id := range p.Identities {
		if !slices.Contains(idents.opts, id) {
			idents.opts = append(idents.opts, id)
		}
	}
	// Sin identidades que ofrecer, no se elige; uno que no tenía ninguna
	// guarda igual sus otros cambios.
	idents.block, idents.fixed = "", len(idents.opts) == 0
	repos := f.field("repositorios")
	f.repoNames = map[string]string{}
	for _, r := range p.Repositories {
		repos.items = append(repos.items, r.URL)
		f.repoNames[r.URL] = r.Name
	}
	style, seed, _ := strings.Cut(p.Icon, ":")
	icon := f.field("icono")
	if !slices.Contains(icon.opts, style) {
		icon.opts = append(icon.opts, style)
	}
	icon.value = style
	f.orig = map[string]string{"icono": style, "semilla": seed}
	f.origLabels = slices.Clone(p.Labels)
	f.origIdents = slices.Clone(p.Identities)
	f.origRepos = slices.Clone(repos.items)
}

// projectEditOptions son las opciones de project edit con solo lo que
// cambió; msg dice por qué no se puede guardar, en su campo.
func (m *model) projectEditOptions(f *form) (opts commands.ProjectEditOptions, field, msg string) {
	opts.ID = f.edit
	shown := slices.Clone(f.field("labels").items)
	if len(m.filter) > 0 && !slices.ContainsFunc(shown, func(l string) bool { return slices.Contains(m.filter, l) }) {
		return opts, "labels", "Hace falta una label del filtro: " + strings.Join(m.filter, ", ") + "."
	}
	labels := append(shown, f.hiddenLabels...)
	if !sameSet(labels, f.origLabels) {
		if len(labels) == 0 {
			opts.NoLabels = true
		} else {
			opts.Labels = labels
		}
	}
	idents := slices.Clone(f.field("identidades").items)
	if !sameSet(idents, f.origIdents) {
		if len(idents) == 0 {
			return opts, "identidades", "Hace falta al menos una identidad: márcala con espacio."
		}
		opts.Identities = idents
	}
	repos := slices.Clone(f.field("repositorios").items)
	if !slices.Equal(repos, f.origRepos) {
		if len(repos) == 0 {
			opts.NoRepos = true
		} else {
			opts.Repos = repos
		}
	}
	if style := f.get("icono"); style != f.orig["icono"] {
		opts.SetIcon, opts.Icon = true, style+":"+f.orig["semilla"]
	}
	return opts, "", ""
}

// sameSet dice si a y b tienen los mismos elementos, en cualquier orden.
func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(slices.Compact(x), slices.Compact(y))
}

// projectEditChanges dice si opts cambia algo.
func projectEditChanges(opts commands.ProjectEditOptions) bool {
	return len(opts.Labels) > 0 || opts.NoLabels || opts.SetIcon || len(opts.Identities) > 0 || len(opts.Repos) > 0 || opts.NoRepos
}

// projectNotices son los avisos de un proyecto guardado, armados desde los
// datos con el filtro de ahora: los workspaces ocultos se cuentan.
func (m *model) projectNotices(r commands.ProjectEditResult) []string {
	var out []string
	if r.LostComments {
		out = append(out, commands.ProjectCommentsNotice(r.Path))
	}
	if len(r.Workspaces) > 0 {
		v, h := split(r.Workspaces, m.admWsShown)
		out = append(out, commands.ProjectReposNotice(r.ReposAdded, r.ReposRemoved, r.ReposURLChanged, v, h))
	}
	return out
}

// projectFieldOf es el campo de un error de project edit: el que dice
// details.field.
func projectFieldOf(err error) string {
	e, ok := commands.AsError(err)
	if !ok {
		return ""
	}
	var field string
	switch d := e.Details.(type) {
	case map[string]string:
		field = d["field"]
	case map[string]any:
		field, _ = d["field"].(string)
	}
	switch field {
	case "labels":
		return "labels"
	case "icon":
		return "icono"
	case "identities":
		return "identidades"
	case "repositories":
		return "repositorios"
	}
	return fieldOf(formProject, e.Code)
}

// identityInUse es el error project.identity_in_use con los workspaces a la
// vista nombrados y los ocultos contados.
func (m *model) identityInUse(err error) (string, bool) {
	e, ok := commands.AsError(err)
	if !ok || e.Code != "project.identity_in_use" {
		return "", false
	}
	var ws []string
	switch d := e.Details.(type) {
	case map[string]any:
		switch v := d["workspaces"].(type) {
		case []string:
			ws = v
		case []any:
			for _, x := range v {
				if s, ok := x.(string); ok {
					ws = append(ws, s)
				}
			}
		}
	case map[string][]string:
		ws = d["workspaces"]
	}
	v, h := split(ws, m.admWsShown)
	return "No se puede dejar fuera una identidad que usan los workspaces " + namedCount(v, h) + ".", true
}
