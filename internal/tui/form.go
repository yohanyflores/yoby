package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Los formularios de crear un proyecto y un workspace (design.md, decisión
// 5): un solo tipo, con campos de texto, opción, varias opciones y lista, y
// una fila final «crear». Las reglas las pone el comando que crea, con Check
// (decisión 10).

type fieldKind int

const (
	fieldText   fieldKind = iota
	fieldChoice           // ←→ cambia entre las opciones
	fieldMulti            // ←→ mueve, espacio marca; ⏎ agrega lo escrito, si se puede
	fieldList             // ⏎ agrega lo escrito; backspace sin texto quita el último
)

const (
	formProject   = "project"
	formWorkspace = "workspace"
	// newProjectOpt es la última opción del campo proyecto: solo ⏎ la abre.
	newProjectOpt = "nuevo proyecto…"
)

// formField es un campo del formulario.
type formField struct {
	key, label, hint string
	kind             fieldKind
	// value es lo escrito, o la opción elegida.
	value string
	opts  []string
	// items son las opciones marcadas, o la lista.
	items []string
	// at es la opción a la vista de uno de varias.
	at int
	// open dice que en uno de varias se pueden escribir nuevas.
	open bool
	// fixed dice que no se elige: se salta al recorrer.
	fixed bool
	// note son avisos debajo del campo; block, por qué no se puede aceptar.
	note  string
	block string
	err   string
	// suggest son las sugerencias de donde salen opts en el alias SSH; sat,
	// la sugerencia elegida con ↑↓, o -1.
	suggest []string
	sat     int
	// back es el cursor de lo escrito: cuántos caracteres quedan después
	// (textedit.go).
	back int
}

// editable dice si en x se escribe con cursor: un texto, la fila de una
// lista, o la fila de una opción nueva de uno de varias.
func (x *formField) editable() bool {
	if x == nil || x.fixed {
		return false
	}
	switch x.kind {
	case fieldText, fieldList:
		return true
	case fieldMulti:
		return x.open && x.at >= len(x.opts)
	}
	return false
}

// form es un formulario abierto.
type form struct {
	kind   string
	fields []*formField
	// at es el campo elegido; len(fields) es la fila «crear».
	at  int
	top int
	// err es un error que no es de ningún campo.
	err string
	// named dice que el nombre del workspace lo escribió el usuario; styled
	// y seeded, que eligió la familia y escribió la semilla del ícono.
	named, styled, seeded bool
	// busy dice que se está validando o creando: no se acepta otra vez.
	busy bool
	// seq numera sus lecturas y validaciones: una respuesta vieja no se usa.
	seq    uint64
	loaded bool
	// opts son las opciones del catálogo, leídas al abrirlo.
	opts formOptions
	// back es el formulario de workspace desde el que se abrió este de
	// proyecto: vuelve a él.
	back *form
	// then dice que, al crear el proyecto, sigue el formulario de workspace.
	then bool
	// retry es la fila de una creación fallida a la que reemplaza.
	retry string
	// want son los valores con que se abre, cuando llegan las opciones.
	want map[string]string
	// styles son los estilos del ícono, y el de por defecto.
	styles commands.IconStylesResult
	// edit es el servidor o la identidad que se edita; vacío, uno nuevo.
	// orig y origKeys son sus valores al abrir: solo se manda lo que cambió.
	edit     string
	orig     map[string]string
	origKeys []string
	// repoNames son los nombres de los repositorios que ya tenía el proyecto
	// que se edita (url → name): se conservan al validar.
	repoNames map[string]string
	// Del proyecto que se edita: sus labels, identidades y repositorios al
	// abrir, y las labels que el filtro oculta, que se conservan.
	origLabels, origIdents, origRepos []string
	hiddenLabels                      []string
	// tunnel es lo propio del formulario de un túnel.
	tunnel *tunnelForm
}

// formOptions son las opciones del catálogo, sin filtro: el manager filtra
// (decisión 4).
type formOptions struct {
	projects   []commands.ProjectListItem
	targets    []commands.TargetListItem
	identities []commands.IdentityListItem
}

type (
	formLoadedMsg struct {
		seq  uint64
		opts formOptions
		err  error
	}
	// formCheckedMsg es la validación de un formulario; res, lo que se
	// crearía.
	formCheckedMsg struct {
		seq uint64
		err error
		res commands.WorkspaceCreateResult
	}
	projectCreatedMsg struct {
		seq uint64
		res commands.ProjectCreateResult
		err error
	}
)

func (f *form) field(key string) *formField {
	for _, x := range f.fields {
		if x.key == key {
			return x
		}
	}
	return nil
}

func (f *form) get(key string) string {
	if x := f.field(key); x != nil {
		return strings.TrimSpace(x.value)
	}
	return ""
}

// current es el campo elegido; nil en la fila «crear».
func (f *form) current() *formField {
	if f.at >= 0 && f.at < len(f.fields) {
		return f.fields[f.at]
	}
	return nil
}

// step pasa al campo delta más allá que se puede elegir; la fila «crear»
// cuenta. Dice si se movió.
func (f *form) step(delta int) bool {
	for i := f.at + delta; i >= 0 && i <= len(f.fields); i += delta {
		if i == len(f.fields) || !f.fields[i].fixed {
			f.at = i
			return true
		}
	}
	return false
}

// first elige el primer campo que se puede elegir.
func (f *form) first() {
	f.at = -1
	if !f.step(1) {
		f.at = len(f.fields)
	}
}

// values son los datos del formulario, para volver a él.
func (f *form) values() map[string]string {
	out := map[string]string{}
	for _, x := range f.fields {
		out[x.key] = x.value
	}
	return out
}

// openForm abre un formulario y lee sus opciones en segundo plano.
func (m *model) openForm(f *form) tea.Cmd {
	m.closeFicha()
	m.form, m.mode = f, modeForm
	f.styles = m.cmds.IconStyles()
	m.seq++
	f.seq = m.seq
	seq, ctx, cmds := f.seq, m.ctx, m.cmds
	return m.background(func() tea.Msg {
		var o formOptions
		projects, err := cmds.Projects(ctx)
		if err != nil {
			return formLoadedMsg{seq: seq, err: err}
		}
		targets, err := cmds.TargetList(ctx)
		if err != nil {
			return formLoadedMsg{seq: seq, err: err}
		}
		idents, err := cmds.IdentityList(ctx)
		if err != nil {
			return formLoadedMsg{seq: seq, err: err}
		}
		o.projects, o.targets, o.identities = projects.Projects, targets.Targets, idents.Identities
		return formLoadedMsg{seq: seq, opts: o}
	})
}

// newWorkspaceForm abre el formulario de un workspace nuevo, o el de
// proyecto si no hay ninguno a la vista (lo decide al llegar las opciones).
func (m *model) newWorkspaceForm(want map[string]string, named bool, retry string) tea.Cmd {
	return m.openForm(&form{kind: formWorkspace, want: want, named: named, retry: retry})
}

func (m *model) newProjectForm() tea.Cmd { return m.openForm(&form{kind: formProject}) }

func (m *model) formLoaded(msg formLoadedMsg) tea.Cmd {
	f := m.form
	if f == nil || msg.seq != f.seq {
		return nil
	}
	if msg.err != nil {
		e, ok := commands.AsError(msg.err)
		code, text, catalog := "", msg.err.Error(), false
		if ok {
			code, text = e.Code, e.Message
			catalog = catalogError(e)
		}
		f.err = "No se pudo leer el catálogo: " + m.private(text, code, catalog, "yoby catalog validate")
		return nil
	}
	f.opts, f.loaded = msg.opts, true
	m.knownOpts = &f.opts
	if f.kind == formWorkspace && len(m.formProjects(f)) == 0 {
		// Sin proyectos a la vista, primero el proyecto: después sigue este.
		f.kind, f.then = formProject, true
	}
	switch f.kind {
	case formProject:
		m.buildProjectForm(f)
	default:
		m.buildWorkspaceForm(f)
	}
	return m.loadFormIcon()
}

// formProjects son los proyectos a la vista, por identificador.
func (m *model) formProjects(f *form) []string {
	var out []string
	for _, p := range f.opts.projects {
		if inFilter(&project{id: p.ID, labels: p.Labels}, m.filter) {
			out = append(out, p.ID)
		}
	}
	slices.Sort(out)
	return out
}

func (f *form) projectItem(id string) *commands.ProjectListItem {
	for i := range f.opts.projects {
		if f.opts.projects[i].ID == id {
			return &f.opts.projects[i]
		}
	}
	return nil
}

// visibleWorkspaces son los workspaces del catálogo a la vista.
func (m *model) visibleWorkspaces(f *form) map[string]bool {
	out := map[string]bool{}
	for _, p := range f.opts.projects {
		if inFilter(&project{id: p.ID, labels: p.Labels}, m.filter) {
			for _, w := range p.Workspaces {
				out[w] = true
			}
		}
	}
	return out
}

// formTargets son los targets que se pueden ofrecer: con un workspace a la
// vista o sin ninguno, también el de esta máquina (decisión 4).
func (m *model) formTargets(f *form) (ids []string, thisMachine string) {
	visible := m.visibleWorkspaces(f)
	for _, t := range f.opts.targets {
		ok := len(t.Workspaces) == 0 || len(m.filter) == 0 || slices.ContainsFunc(t.Workspaces, func(w string) bool { return visible[w] })
		if !ok {
			continue
		}
		ids = append(ids, t.ID)
		if t.ThisMachine {
			thisMachine = t.ID
		}
	}
	slices.Sort(ids)
	return ids, thisMachine
}

// formIdentities son las identidades que se pueden ofrecer: las que permite
// un proyecto a la vista y las que no permite ninguno.
func (m *model) formIdentities(f *form) []string {
	var out []string
	for _, i := range f.opts.identities {
		ok := len(m.filter) == 0 || len(i.Projects) == 0
		for _, p := range i.Projects {
			if pi := f.projectItem(p); pi != nil && inFilter(&project{id: pi.ID, labels: pi.Labels}, m.filter) {
				ok = true
			}
		}
		if ok {
			out = append(out, i.ID)
		}
	}
	slices.Sort(out)
	return out
}

// formLabels son las labels que se ofrecen: con un filtro, las suyas; sin
// él, las del catálogo.
func (m *model) formLabels(f *form) []string {
	if len(m.filter) > 0 {
		return slices.Clone(m.filter)
	}
	set := map[string]bool{}
	for _, p := range f.opts.projects {
		for _, l := range p.Labels {
			set[l] = true
		}
	}
	var out []string
	for l := range set {
		out = append(out, l)
	}
	slices.Sort(out)
	return out
}

// buildProjectForm arma los campos del proyecto nuevo.
func (m *model) buildProjectForm(f *form) {
	idents := m.formIdentities(f)
	f.fields = []*formField{
		{key: "nombre", label: "nombre", kind: fieldText, hint: "minúsculas, números y guiones"},
		{key: "labels", label: "labels", kind: fieldMulti, opts: m.formLabels(f), items: slices.Clone(m.filter), open: true, hint: "escribe una nueva y ⏎"},
		{key: "identidades", label: "identidades", kind: fieldMulti, opts: idents},
		{key: "repositorios", label: "repositorios", kind: fieldList, hint: "URL y ⏎, o ctrl+f para una carpeta",
			note: "Una carpeta de este host: un servidor remoto clona desde esa misma ruta en el servidor."},
		{key: "icono", label: "ícono", kind: fieldChoice, opts: f.styles.Styles, value: f.styles.Default},
	}
	if len(idents) == 0 {
		x := f.field("identidades")
		x.fixed, x.block = true, "No hay identidades que ofrecer: agrega una con `yoby identity add`."
	}
	f.first()
}

// buildWorkspaceForm arma los campos del workspace nuevo, con los valores de
// f.want si los hay.
func (m *model) buildWorkspaceForm(f *form) {
	projects := m.formProjects(f)
	targets, here := m.formTargets(f)
	f.fields = []*formField{
		{key: "proyecto", label: "proyecto", kind: fieldChoice, opts: append(slices.Clone(projects), newProjectOpt)},
		{key: "target", label: "servidor", kind: fieldChoice, opts: targets},
		{key: "identidad", label: "identidad", kind: fieldChoice},
		{key: "rama", label: "rama", kind: fieldText, hint: "opcional"},
		{key: "nombre", label: "nombre", kind: fieldText},
		{key: "icono", label: "ícono", kind: fieldChoice, opts: f.styles.Styles},
		{key: "semilla", label: "semilla", kind: fieldText, hint: "minúsculas, números y guiones"},
	}
	want := f.want
	proj := want["proyecto"]
	if !slices.Contains(projects, proj) {
		proj = ""
		if e := m.selectedEntry(); e != nil && slices.Contains(projects, e.project) {
			proj = e.project
		} else if len(projects) > 0 {
			proj = projects[0]
		}
	}
	f.field("proyecto").value = proj
	tgt := f.field("target")
	switch {
	case slices.Contains(targets, want["target"]):
		tgt.value = want["target"]
	case here != "":
		tgt.value = here
	case len(targets) > 0:
		tgt.value = targets[0]
	}
	if len(targets) == 0 {
		tgt.fixed, tgt.block = true, "No hay servidores que ofrecer: agrega uno con `yoby target add`."
	}
	f.field("rama").value = want["rama"]
	if f.named {
		f.field("nombre").value = want["nombre"]
	}
	if f.styled {
		f.field("icono").value = want["icono"]
	}
	if f.seeded {
		f.field("semilla").value = want["semilla"]
	}
	m.suggest(f)
	if v := want["identidad"]; slices.Contains(f.field("identidad").opts, v) {
		f.field("identidad").value = v
	}
	f.first()
}

// suggest completa lo que depende del proyecto y de la rama: la identidad y
// el nombre, mientras el usuario no lo escribió.
func (m *model) suggest(f *form) {
	if f.kind != formWorkspace || !f.loaded {
		return
	}
	proj := f.get("proyecto")
	id := f.field("identidad")
	id.opts, id.fixed, id.block = nil, false, ""
	if pi := f.projectItem(proj); pi != nil {
		offered := m.formIdentities(f)
		for _, i := range pi.Identities {
			if slices.Contains(offered, i) {
				id.opts = append(id.opts, i)
			}
		}
		switch len(id.opts) {
		case 0:
			id.fixed, id.block, id.value = true, "El proyecto "+proj+" no permite ninguna identidad.", ""
		case 1:
			id.fixed, id.value = true, id.opts[0]
		default:
			if !slices.Contains(id.opts, id.value) {
				id.value = id.opts[0]
			}
		}
	} else {
		id.fixed, id.value = true, ""
	}
	defer m.followIcon(f)
	if f.named || proj == "" || proj == newProjectOpt {
		return
	}
	base := proj
	if b := branchSlug(f.get("rama")); b != "" {
		base += "-" + b
	}
	name := base
	inUse := m.namesInUse(f)
	for n := 2; inUse[name]; n++ {
		name = base + "-" + itoa(n)
	}
	f.field("nombre").value = name
}

// followIcon completa el ícono del workspace mientras el usuario no lo tocó:
// la familia sigue al proyecto, y la semilla, al nombre (ADR-0042).
func (m *model) followIcon(f *form) {
	if f.kind != formWorkspace || !f.loaded {
		return
	}
	if !f.styled {
		style := ""
		if pi := f.projectItem(f.get("proyecto")); pi != nil {
			style, _, _ = strings.Cut(pi.Icon, ":")
		}
		f.field("icono").value = style
	}
	if !f.seeded {
		f.field("semilla").value = f.get("nombre")
	}
}

// branchSlug es la rama como parte de un nombre: minúsculas, números y
// guiones.
func branchSlug(branch string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(branch) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}

// namesInUse son los nombres de workspace que no se pueden usar: los del
// catálogo y los de las filas que se crean, salvo la que se reintenta.
func (m *model) namesInUse(f *form) map[string]bool {
	out := map[string]bool{}
	for _, p := range f.opts.projects {
		for _, w := range p.Workspaces {
			out[w] = true
		}
	}
	for _, t := range f.opts.targets {
		for _, w := range t.Workspaces {
			out[w] = true
		}
	}
	for id, e := range m.entries {
		if id != f.retry || e.pending == nil {
			out[id] = true
		}
	}
	return out
}

// keyForm atiende las teclas del formulario.
func (m *model) keyForm(k tea.KeyPressMsg) tea.Cmd {
	f := m.form
	s := k.String()
	// Mientras valida o guarda no se escribe nada, así que q también
	// pregunta si salir.
	if s == "ctrl+c" || s == "q" && f.busy {
		// Salir deja el formulario entero: lo que valida o crea después
		// no vuelve a abrirlo. Un servidor o una identidad que se está
		// guardando, en cambio, se queda: si no se sale, su resultado o su
		// error siguen en el formulario.
		if f.busy && adminForm(f) {
			return m.askQuit()
		}
		m.form = nil
		m.mode = m.home()
		return m.askQuit()
	}
	if f.busy {
		// Validando o creando: lo que se escribe en el catálogo no se
		// cancela a medias.
		return nil
	}
	if s == "esc" {
		m.closeForm()
		return nil
	}
	if !f.loaded || f.busy {
		return nil
	}
	x := f.current()
	// Una opción de uno de varias bajo el cursor, no la fila donde se
	// escribe una nueva.
	onOption := x != nil && x.kind == fieldMulti && x.at < len(x.opts)
	// El cursor de lo escrito: ← → inicio fin y supr.
	if x.editable() {
		switch s {
		case "left", "right", "home", "end", "ctrl+a", "ctrl+e", "delete", "ctrl+d":
			var changed bool
			x.value, x.back, _, changed = editText(x.value, x.back, k)
			if !changed {
				return nil
			}
			x.err = ""
			m.typed(f, x)
			return m.loadFormIcon()
		}
	}
	switch s {
	case "tab":
		f.step(1)
		return nil
	case "shift+tab":
		f.step(-1)
		return nil
	case "up", "down":
		// Dentro del campo, sin salir de él: como en los formularios de
		// Charm (huh) y en las interfaces gráficas.
		if x != nil && x.key == "ssh" && adminForm(f) && len(x.opts) > 0 {
			if s == "up" {
				x.sat = max(x.sat-1, -1)
			} else {
				x.sat = min(x.sat+1, len(x.opts)-1)
			}
			return nil
		}
		if x != nil && x.kind == fieldMulti {
			delta := 1
			if s == "up" {
				delta = -1
			}
			x.at = min(max(x.at+delta, 0), x.rows()-1)
		}
		return nil
	case "enter":
		if x == nil && adminForm(f) {
			f.err = ""
			for _, y := range f.fields {
				y.err = ""
			}
			return m.acceptAdminForm(f)
		}
		if x == nil {
			return m.acceptForm()
		}
		if x.key == "ssh" && adminForm(f) && x.sat >= 0 && x.sat < len(x.opts) {
			x.value, x.back, x.err = x.opts[x.sat], 0, ""
			m.suggestHosts(x)
			return nil
		}
		if x.key == "proyecto" && x.value == newProjectOpt {
			return m.openForm(&form{kind: formProject, back: f})
		}
		if text := strings.TrimSpace(x.value); text != "" && (x.kind == fieldList || x.kind == fieldMulti && x.open) {
			m.addItem(f, x, text)
			return nil
		}
		f.step(1)
		return nil
	case "ctrl+f":
		if x != nil && x.key == "repositorios" {
			return m.pickRepo(f)
		}
		if x != nil && x.key == "llaves" && adminForm(f) {
			return m.pickKey(f)
		}
		return nil
	case "left", "right":
		if x == nil {
			return nil
		}
		delta := 1
		if s == "left" {
			delta = -1
		}
		switch x.kind {
		case fieldChoice:
			if n := len(x.opts); n > 0 {
				i := slices.Index(x.opts, x.value)
				x.value = x.opts[((max(i, 0)+delta)%n+n)%n]
				x.err = ""
				if x.key == "icono" && f.kind == formWorkspace {
					f.styled = true
				}
				f.tunnelFields()
				m.suggest(f)
				return m.loadFormIcon()
			}
		}
		return nil
	case "space", "x":
		if onOption {
			o := x.opts[x.at]
			if i := slices.Index(x.items, o); i >= 0 {
				x.items = slices.Delete(x.items, i, i+1)
			} else {
				x.items = append(x.items, o)
			}
			x.err = ""
			return nil
		}
	case "backspace":
		if x == nil {
			return nil
		}
		if x.kind == fieldList && x.value == "" && len(x.items) > 0 {
			x.items, x.err = x.items[:len(x.items)-1], ""
			return nil
		}
		if x.editable() {
			var changed bool
			if x.value, x.back, _, changed = editText(x.value, x.back, k); changed {
				x.err = ""
				m.typed(f, x)
				return m.loadFormIcon()
			}
		}
		return nil
	}
	if x == nil || x.kind == fieldChoice || x.kind == fieldMulti && !x.open || k.Text == "" ||
		strings.ContainsFunc(k.Text, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return nil
	}
	if onOption {
		// Escribir sobre una opción lleva a la fila de una nueva.
		x.at = len(x.opts)
	}
	x.value, x.back = insertText(x.value, x.back, k.Text)
	x.err = ""
	m.typed(f, x)
	return m.loadFormIcon()
}

// rows son las filas que recorre ↑↓ en uno de varias: sus opciones y, si se
// pueden escribir nuevas, la fila donde se escribe.
func (x *formField) rows() int {
	if x.open {
		return len(x.opts) + 1
	}
	return max(len(x.opts), 1)
}

// typed sigue a lo escrito en x: el nombre escrito a mano deja de seguir al
// proyecto y la rama.
func (m *model) typed(f *form, x *formField) {
	switch x.key {
	case "nombre":
		f.named = f.kind == formWorkspace
		m.followIcon(f)
	case "semilla":
		f.seeded = true
	case "rama":
		m.suggest(f)
	case "ssh":
		if adminForm(f) {
			m.suggestHosts(x)
		}
	case "puerto":
		f.tunnelFields()
	}
}

// addItem agrega lo escrito a una lista o a uno de varias. Un repositorio se
// valida al agregarlo: si no sirve, la lista no cambia.
func (m *model) addItem(f *form, x *formField, text string) {
	if x.key == "repositorios" {
		next := append(slices.Clone(x.items), text)
		if err := m.cmds.CheckRepos(next, f.repoNames); err != nil {
			x.err = errorText(err)
			return
		}
		x.items, x.value, x.err = next, "", ""
		return
	}
	if !slices.Contains(x.opts, text) {
		x.opts = append(x.opts, text)
	}
	if !slices.Contains(x.items, text) {
		x.items = append(x.items, text)
	}
	x.at = len(x.opts)
	x.value, x.err = "", ""
}

// pickRepo abre el selector de carpetas para agregar un repositorio de
// origen local, como ruta absoluta (decisión 6).
func (m *model) pickRepo(f *form) tea.Cmd {
	cmd := m.openPicker("repositorio de origen local", "~", func(m *model, path string) tea.Cmd {
		if m.form != f {
			return nil
		}
		if x := f.field("repositorios"); x != nil {
			m.addItem(f, x, path)
		}
		return nil
	})
	m.picker.absolute = true
	return cmd
}

// closeForm cierra el formulario sin crear nada: vuelve al de workspace si
// se abrió desde él, sin cambios.
func (m *model) closeForm() {
	f := m.form
	if f != nil && f.back != nil {
		m.form = f.back
		return
	}
	m.form = nil
	m.mode = m.home()
}

// acceptForm valida el formulario con el comando y, si sirve, crea.
func (m *model) acceptForm() tea.Cmd {
	f := m.form
	f.err = ""
	for _, x := range f.fields {
		x.err = ""
	}
	fail := func(key, msg string) tea.Cmd {
		if x := f.field(key); x != nil {
			x.err = msg
			f.at = slices.Index(f.fields, x)
		} else {
			f.err = msg
		}
		return nil
	}
	for i, x := range f.fields {
		if x.block != "" {
			f.at = i
			return nil
		}
	}
	m.seq++
	f.seq = m.seq
	seq, ctx, cmds := f.seq, m.ctx, m.cmds
	switch f.kind {
	case formProject:
		opts := m.projectOptions(f)
		if len(opts.Identities) == 0 {
			return fail("identidades", "Hace falta al menos una identidad: márcala con espacio.")
		}
		if len(m.filter) > 0 && !slices.ContainsFunc(opts.Labels, func(l string) bool { return slices.Contains(m.filter, l) }) {
			return fail("labels", "Hace falta una label del filtro: "+strings.Join(m.filter, ", ")+".")
		}
		if m.hiddenProject(f, opts.ID) {
			return fail("nombre", "Ese nombre no se puede usar.")
		}
		f.busy = true
		opts.Check = true
		return m.background(func() tea.Msg {
			_, err := cmds.ProjectCreate(ctx, opts)
			return formCheckedMsg{seq: seq, err: err}
		})
	default:
		if f.get("proyecto") == newProjectOpt {
			return fail("proyecto", "Elige un proyecto, o crea uno con ⏎.")
		}
		opts := m.workspaceOptions(f)
		if m.namesInUse(f)[opts.ID] && !m.visibleName(f, opts.ID) {
			return fail("nombre", "Ese nombre no se puede usar.")
		}
		f.busy = true
		opts.Check = true
		return m.background(func() tea.Msg {
			res, err := cmds.WorkspaceCreate(ctx, opts)
			return formCheckedMsg{seq: seq, err: err, res: res}
		})
	}
}

// hiddenProject dice si id es el nombre de un proyecto que el filtro oculta.
func (m *model) hiddenProject(f *form, id string) bool {
	p := f.projectItem(id)
	return p != nil && !inFilter(&project{id: p.ID, labels: p.Labels}, m.filter)
}

// visibleName dice si id es un workspace del catálogo a la vista: su error
// lo puede nombrar.
func (m *model) visibleName(f *form, id string) bool {
	e := m.entries[id]
	return m.visibleWorkspaces(f)[id] && (e == nil || e.pending == nil)
}

func (m *model) projectOptions(f *form) commands.ProjectCreateOptions {
	opts := commands.ProjectCreateOptions{
		ID:         f.get("nombre"),
		Labels:     slices.Clone(f.field("labels").items),
		Identities: slices.Clone(f.field("identidades").items),
		Repos:      slices.Clone(f.field("repositorios").items),
	}
	if style := f.get("icono"); style != "" && style != f.styles.Default {
		opts.SetIcon, opts.Icon = true, style+":"+opts.ID
	}
	return opts
}

// workspaceOptions siempre manda el ícono elegido: WorkspaceCreate lo valida
// y no lo declara si es el de por defecto (ADR-0042).
func (m *model) workspaceOptions(f *form) commands.WorkspaceCreateOptions {
	return commands.WorkspaceCreateOptions{
		ID:       f.get("nombre"),
		Project:  f.get("proyecto"),
		Target:   f.get("target"),
		Identity: f.get("identidad"),
		Branch:   f.get("rama"),
		SetIcon:  true,
		Icon:     f.get("icono") + ":" + f.get("semilla"),
	}
}

// fieldOf es el campo del formulario que corresponde a un código de error.
func fieldOf(kind, code string) string {
	switch kind {
	case formProject:
		switch code {
		case "project.invalid", "project.exists":
			return "nombre"
		case "project.invalid_identity":
			return "identidades"
		case "project.invalid_repo":
			return "repositorios"
		case "project.invalid_label":
			return "labels"
		case "project.invalid_icon":
			return "icono"
		}
	default:
		switch {
		case code == "workspace.invalid" || code == "workspace.exists":
			return "nombre"
		case code == "workspace.invalid_branch":
			return "rama"
		case code == "workspace.invalid_icon":
			return "semilla"
		case code == "project.not_found":
			return "proyecto"
		case strings.HasPrefix(code, "target."):
			return "target"
		case strings.HasPrefix(code, "identity."):
			return "identidad"
		}
	}
	return ""
}

// formError deja el error del comando en su campo, que queda elegido; los
// del catálogo y de local.toml pasan por el filtro (decisión 8).
func (m *model) formError(f *form, err error) {
	code, text, catalog := "", err.Error(), false
	if e, ok := commands.AsError(err); ok {
		code, text = e.Code, e.Message
		catalog = catalogError(e)
	}
	cli := "yoby project create"
	if f.kind == formWorkspace {
		cli = "yoby workspace create"
	}
	if catalog {
		cli = "yoby catalog validate"
	}
	text = m.private(text, code, catalog, cli)
	if key := fieldOf(f.kind, code); key != "" {
		if x := f.field(key); x != nil {
			x.err = text
			f.at = slices.Index(f.fields, x)
			return
		}
	}
	f.err = text
}

func (m *model) formChecked(msg formCheckedMsg) tea.Cmd {
	f := m.form
	if f == nil || msg.seq != f.seq {
		return nil
	}
	if msg.err != nil {
		f.busy = false
		m.formError(f, msg.err)
		return nil
	}
	if f.kind == formProject {
		opts := m.projectOptions(f)
		seq, ctx, cmds := f.seq, m.ctx, m.cmds
		// Escribe en el catálogo: salir la espera, como a un guardado.
		m.admOps++
		return m.background(func() tea.Msg {
			res, err := cmds.ProjectCreate(ctx, opts)
			return projectCreatedMsg{seq: seq, res: res, err: err}
		})
	}
	opts := m.workspaceOptions(f)
	pc := &pendingCreate{opts: opts, values: f.values(), named: f.named, styled: f.styled, seeded: f.seeded}
	retry := f.retry
	m.form = nil
	m.mode = m.home()
	return m.startCreate(pc, msg.res.Icon, retry)
}

func (m *model) projectCreated(msg projectCreatedMsg) tea.Cmd {
	m.admOps--
	f := m.form
	if msg.err == nil {
		// El proyecto existe, se vea o no el formulario.
		r := msg.res
		m.projects[r.ID] = &project{id: r.ID, labels: r.Labels, icon: r.Icon, repos: r.Repositories}
	}
	if f == nil || msg.seq != f.seq {
		if msg.err == nil && inFilter(m.projects[msg.res.ID], m.filter) {
			m.notice = "proyecto " + msg.res.ID + " creado"
		}
		return nil
	}
	f.busy = false
	if msg.err != nil {
		m.formError(f, msg.err)
		return nil
	}
	r := msg.res
	m.notice = "proyecto " + r.ID + " creado"
	item := commands.ProjectListItem{ID: r.ID, Labels: r.Labels, Icon: r.Icon, Identities: r.Identities, Repositories: r.Repositories}
	switch {
	case f.back != nil:
		// Vuelve al formulario de workspace con el proyecto nuevo puesto.
		back := f.back
		back.opts.projects = append(back.opts.projects, item)
		m.form = back
		p := back.field("proyecto")
		p.opts = append(m.formProjects(back), newProjectOpt)
		p.value, p.err = r.ID, ""
		m.suggest(back)
		return tea.Batch(m.loadIcons(), m.loadFormIcon())
	case f.then:
		m.form = nil
		return tea.Batch(m.loadIcons(), m.newWorkspaceForm(map[string]string{"proyecto": r.ID}, false, ""))
	}
	m.form = nil
	m.mode = m.home()
	// En administrar, queda elegido en proyectos cuando se relea.
	if m.adminOn {
		m.adm.pick = &adminPick{kind: kindProjects, id: r.ID}
	}
	return m.loadIcons()
}

// formIconRaw es el ícono que tendrá el proyecto del formulario: el estilo
// elegido con el nombre como semilla.
func (f *form) iconRaw() string {
	// Al editar, la semilla de su ícono no cambia.
	if f.edit != "" && f.orig["semilla"] != "" {
		return f.get("icono") + ":" + f.orig["semilla"]
	}
	name := f.get("nombre")
	if name == "" {
		name = "proyecto"
	}
	return f.get("icono") + ":" + name
}

// formIcon es el ícono de la cabecera del formulario, la vista previa del
// que tendrá lo que se crea: en el de proyecto, el estilo elegido con el
// nombre; en el de workspace, la familia y la semilla de sus campos (ADR-0042).
// Vacío si todavía no hay familia.
func (m *model) formIcon(f *form) string {
	if f.kind == formProject {
		return f.iconRaw()
	}
	style := f.get("icono")
	if style == "" {
		return ""
	}
	return style + ":" + orText(f.get("semilla"), "workspace")
}

// loadFormIcon pide el ícono de la cabecera del formulario, si falta. No
// bloquea: hasta que llega, el cuadro de color.
func (m *model) loadFormIcon() tea.Cmd {
	f := m.form
	if f == nil || !f.loaded {
		return nil
	}
	return m.requestIcon(m.formIcon(f))
}
