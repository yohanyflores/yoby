package main

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type formKind int

const (
	formWorkspace formKind = iota
	formProject
	formTarget
	formIdentity
)

type fieldKind int

const (
	fText fieldKind = iota
	fChoice
	fMulti
	fList
	fBool
	fIcon
)

type formField struct {
	key         string
	label       string
	kind        fieldKind
	val         string
	placeholder string
	options     []string
	selected    map[string]bool
	items       []string
	checked     bool
	iconIdx     int
	readOnly    bool
	hint        string
}

type entityForm struct {
	kind   formKind
	title  string
	editID string // vacío si es creación
	fields []formField
	at     int
	optAt  int // sub-cursor para fMulti
	err    string
}

func newWorkspaceForm(s *store, defaultProject, defaultTarget string) *entityForm {
	projs := s.visibleProjects("")
	projIDs := make([]string, 0, len(projs))
	for _, p := range projs {
		projIDs = append(projIDs, p.id)
	}
	chosenProj := defaultProject
	if chosenProj == "" || !slices.Contains(projIDs, chosenProj) {
		if len(projIDs) > 0 {
			chosenProj = projIDs[0]
		}
	}

	tgs := s.visibleTargets("")
	tgIDs := make([]string, 0, len(tgs))
	for _, t := range tgs {
		tgIDs = append(tgIDs, t.id)
	}
	chosenTarget := defaultTarget
	if chosenTarget == "" || !slices.Contains(tgIDs, chosenTarget) {
		if len(tgIDs) > 0 {
			chosenTarget = tgIDs[0]
		}
	}

	var idents []string
	if p, ok := s.projectByID(chosenProj); ok {
		idents = append(idents, p.identities...)
	}
	chosenIdent := ""
	if len(idents) > 0 {
		chosenIdent = idents[0]
	}

	return &entityForm{
		kind:  formWorkspace,
		title: "nuevo workspace",
		fields: []formField{
			{key: "project", label: "Proyecto", kind: fChoice, val: chosenProj, options: projIDs, hint: "← → elegir"},
			{key: "target", label: "Target", kind: fChoice, val: chosenTarget, options: tgIDs, hint: "← → elegir"},
			{key: "identity", label: "Identidad", kind: fChoice, val: chosenIdent, options: idents, hint: "← → permitidas por el proyecto"},
			{key: "branch", label: "Rama", kind: fText, val: "main", placeholder: "feat/mi-cambio"},
			{key: "name", label: "Nombre", kind: fText, val: suggestWSName(chosenProj, "main"), placeholder: "pagos-fix-login"},
		},
	}
}

func suggestWSName(proj, branch string) string {
	b := strings.ReplaceAll(strings.TrimSpace(branch), "/", "-")
	if proj == "" {
		return b
	}
	if b == "" || b == "main" {
		return proj + "-nuevo"
	}
	return proj + "-" + b
}

func newProjectForm(s *store, editID string) *entityForm {
	isEdit := editID != ""
	title := "nuevo proyecto"
	p := project{icon: 1, labels: s.activeLabelList()}
	if isEdit {
		title = "editar proyecto · " + editID
		if existing, ok := s.projectByID(editID); ok {
			p = existing
		}
	}
	labelSel := map[string]bool{}
	for _, l := range p.labels {
		labelSel[l] = true
	}
	identSel := map[string]bool{}
	for _, id := range p.identities {
		identSel[id] = true
	}
	identOpts := make([]string, 0, len(s.visibleIdentities("")))
	for _, idn := range s.visibleIdentities("") {
		identOpts = append(identOpts, idn.id)
	}
	if len(identSel) == 0 && len(identOpts) > 0 {
		identSel[identOpts[0]] = true
	}
	reposCopy := slices.Clone(p.repos)
	startAt := 0
	if isEdit {
		startAt = 1
	}
	return &entityForm{
		kind:   formProject,
		title:  title,
		editID: editID,
		at:     startAt,
		fields: []formField{
			{key: "id", label: "ID", kind: fText, val: p.id, readOnly: isEdit, placeholder: "inventario"},
			{key: "labels", label: "Labels", kind: fMulti, options: slices.Clone(s.labels), selected: labelSel, hint: "← → mover · espacio marcar"},
			{key: "new_label", label: "Nueva label", kind: fText, placeholder: "opcional (kebab-case)"},
			{key: "identities", label: "Identidades", kind: fMulti, options: identOpts, selected: identSel, hint: "← → mover · espacio marcar"},
			{key: "repos", label: "Repositorios", kind: fList, items: reposCopy, placeholder: "git@github.com:org/repo.git", hint: "Enter agrega (1.º principal) · Backspace quita"},
			{key: "icon", label: "Ícono DiceBear", kind: fIcon, iconIdx: max(1, p.icon), hint: "← → cambiar estilo/color"},
		},
	}
}

func newTargetForm(s *store, editID string) *entityForm {
	isEdit := editID != ""
	title := "nuevo target"
	t := target{root: "~/yoby"}
	if isEdit {
		title = "editar target · " + editID
		if existing, ok := s.targetByID(editID); ok {
			t = existing
		}
	}
	startAt := 0
	if isEdit {
		startAt = 1
	}
	return &entityForm{
		kind:   formTarget,
		title:  title,
		editID: editID,
		at:     startAt,
		fields: []formField{
			{key: "id", label: "ID", kind: fText, val: t.id, readOnly: isEdit, placeholder: "srv-build"},
			{key: "ssh", label: "Alias SSH", kind: fText, val: t.sshAlias, placeholder: "vacío si es esta máquina"},
			{key: "root", label: "Raíz de yoby", kind: fText, val: t.root, placeholder: "~/yoby o /srv/yoby"},
			{key: "local", label: "Esta máquina", kind: fBool, checked: t.isLocal, hint: "espacio alternar (local.toml)"},
		},
	}
}

func newIdentityForm(s *store, editID string) *entityForm {
	isEdit := editID != ""
	title := "nueva identidad"
	idn := identity{}
	if isEdit {
		title = "editar identidad · " + editID
		if existing, ok := s.identityByID(editID); ok {
			idn = existing
		}
	}
	startAt := 0
	if isEdit {
		startAt = 1
	}
	return &entityForm{
		kind:   formIdentity,
		title:  title,
		editID: editID,
		at:     startAt,
		fields: []formField{
			{key: "id", label: "ID", kind: fText, val: idn.id, readOnly: isEdit, placeholder: "cliente-x"},
			{key: "keys", label: "Llaves SSH", kind: fList, items: slices.Clone(idn.keys), placeholder: "~/.ssh/id_ed25519_...", hint: "Enter agrega · Backspace quita última"},
			{key: "git_name", label: "Git user.name", kind: fText, val: idn.gitName, placeholder: "Nombre Apellido"},
			{key: "git_email", label: "Git user.email", kind: fText, val: idn.gitEmail, placeholder: "nombre@dominio.com"},
		},
	}
}

func (f *entityForm) field(key string) *formField {
	for i := range f.fields {
		if f.fields[i].key == key {
			return &f.fields[i]
		}
	}
	return nil
}

func (f *entityForm) handleKey(k tea.KeyPressMsg, s *store) (done bool, saved bool) {
	key := k.String()
	f.err = ""
	switch key {
	case "esc":
		return true, false
	case "ctrl+s":
		if err := f.apply(s); err != "" {
			f.err = err
			return false, false
		}
		return true, true
	case "tab", "down":
		f.at = (f.at + 1) % len(f.fields)
		f.optAt = 0
		return false, false
	case "shift+tab", "up":
		f.at = (f.at - 1 + len(f.fields)) % len(f.fields)
		f.optAt = 0
		return false, false
	}

	cur := &f.fields[f.at]
	if cur.readOnly {
		return false, false
	}
	switch cur.kind {
	case fText:
		switch key {
		case "backspace":
			if len(cur.val) > 0 {
				rs := []rune(cur.val)
				cur.val = string(rs[:len(rs)-1])
			}
		case "enter":
			if f.at < len(f.fields)-1 {
				f.at++
			} else {
				if err := f.apply(s); err != "" {
					f.err = err
					return false, false
				}
				return true, true
			}
		default:
			if len(k.Text) > 0 {
				cur.val += k.Text
			}
		}
		if f.kind == formWorkspace && cur.key == "branch" {
			if nf := f.field("name"); nf != nil {
				nf.val = suggestWSName(f.field("project").val, cur.val)
			}
		}

	case fChoice:
		if len(cur.options) == 0 {
			return false, false
		}
		idx := max(0, slices.Index(cur.options, cur.val))
		switch key {
		case "left", "h":
			idx = (idx - 1 + len(cur.options)) % len(cur.options)
			cur.val = cur.options[idx]
		case "right", "l", "space":
			idx = (idx + 1) % len(cur.options)
			cur.val = cur.options[idx]
		case "enter":
			if f.at < len(f.fields)-1 {
				f.at++
			}
		}
		if f.kind == formWorkspace && cur.key == "project" {
			if p, ok := s.projectByID(cur.val); ok {
				if idf := f.field("identity"); idf != nil {
					idf.options = slices.Clone(p.identities)
					if len(idf.options) > 0 {
						idf.val = idf.options[0]
					} else {
						idf.val = ""
					}
				}
				if nf := f.field("name"); nf != nil {
					nf.val = suggestWSName(cur.val, f.field("branch").val)
				}
			}
		}

	case fMulti:
		if len(cur.options) == 0 {
			return false, false
		}
		switch key {
		case "left", "h":
			f.optAt = (f.optAt - 1 + len(cur.options)) % len(cur.options)
		case "right", "l":
			f.optAt = (f.optAt + 1) % len(cur.options)
		case "space":
			opt := cur.options[f.optAt]
			cur.selected[opt] = !cur.selected[opt]
		case "enter":
			if f.at < len(f.fields)-1 {
				f.at++
				f.optAt = 0
			}
		}

	case fList:
		switch key {
		case "enter":
			v := strings.TrimSpace(cur.val)
			if v != "" {
				cur.items = append(cur.items, v)
				cur.val = ""
			} else if f.at < len(f.fields)-1 {
				f.at++
			}
		case "backspace":
			if len(cur.val) > 0 {
				rs := []rune(cur.val)
				cur.val = string(rs[:len(rs)-1])
			} else if len(cur.items) > 0 {
				cur.items = cur.items[:len(cur.items)-1]
			}
		default:
			if len(k.Text) > 0 {
				cur.val += k.Text
			}
		}

	case fBool:
		if key == "space" || key == "left" || key == "right" {
			cur.checked = !cur.checked
		} else if key == "enter" && f.at < len(f.fields)-1 {
			f.at++
		}

	case fIcon:
		switch key {
		case "left", "h":
			cur.iconIdx = (cur.iconIdx-2+len(iconFiles))%len(iconFiles) + 1
		case "right", "l", "space":
			cur.iconIdx = cur.iconIdx%len(iconFiles) + 1
		case "enter":
			if err := f.apply(s); err != "" {
				f.err = err
				return false, false
			}
			return true, true
		}
	}
	return false, false
}

func (f *entityForm) apply(s *store) string {
	switch f.kind {
	case formWorkspace:
		name := strings.TrimSpace(f.field("name").val)
		proj := strings.TrimSpace(f.field("project").val)
		tg := strings.TrimSpace(f.field("target").val)
		idn := strings.TrimSpace(f.field("identity").val)
		branch := strings.TrimSpace(f.field("branch").val)
		if name == "" {
			return "El nombre del workspace es obligatorio."
		}
		if proj == "" || tg == "" || idn == "" {
			return "Elige proyecto, target e identidad."
		}
		for _, w := range s.workspaces {
			if w.name == name {
				return "Ya existe un workspace llamado " + name + "."
			}
		}
		if branch == "" {
			branch = "main"
		}
		p, _ := s.projectByID(proj)
		var repos []repoStatus
		for _, r := range p.repos {
			short := r
			if i := strings.LastIndex(short, "/"); i >= 0 {
				short = short[i+1:]
			}
			short = strings.TrimSuffix(short, ".git")
			repos = append(repos, repoStatus{name: short, branch: branch})
		}
		t, _ := s.targetByID(tg)
		st := wsStopped
		if t.state == tgUnreachable {
			st = wsUnknown
		}
		newWS := workspace{
			name:       name,
			project:    proj,
			target:     tg,
			identity:   idn,
			branch:     branch,
			state:      st,
			lastUsed:   "ahora",
			experience: t.experience,
			reviewed:   "ahora",
			repos:      repos,
			busy:       "clonando repos…",
			busyStep:   1,
			busyTotal:  3,
		}
		s.workspaces = append([]workspace{newWS}, s.workspaces...)
		return ""

	case formProject:
		id := strings.TrimSpace(f.field("id").val)
		if id == "" {
			return "El ID del proyecto es obligatorio."
		}
		if f.editID == "" {
			if _, exists := s.projectByID(id); exists {
				return "Ya existe un proyecto llamado " + id + "."
			}
		}
		var labels []string
		for _, opt := range f.field("labels").options {
			if f.field("labels").selected[opt] {
				labels = append(labels, opt)
			}
		}
		if extra := strings.TrimSpace(f.field("new_label").val); extra != "" {
			s.ensureLabel(extra)
			if !slices.Contains(labels, extra) {
				labels = append(labels, extra)
			}
		}
		var idents []string
		for _, opt := range f.field("identities").options {
			if f.field("identities").selected[opt] {
				idents = append(idents, opt)
			}
		}
		if len(idents) == 0 {
			return "Selecciona al menos una identidad permitida."
		}
		repos := slices.Clone(f.field("repos").items)
		if pending := strings.TrimSpace(f.field("repos").val); pending != "" {
			repos = append(repos, pending)
		}
		if len(repos) == 0 {
			return "Agrega al menos un repositorio (URL SSH/HTTPS)."
		}
		if f.editID == "" {
			s.projects = append(s.projects, project{
				id:         id,
				icon:       f.field("icon").iconIdx,
				labels:     labels,
				identities: idents,
				repos:      repos,
				miseStatus: "al día",
			})
		} else {
			for i := range s.projects {
				if s.projects[i].id == f.editID {
					s.projects[i].labels = labels
					s.projects[i].identities = idents
					s.projects[i].repos = repos
					s.projects[i].icon = f.field("icon").iconIdx
					break
				}
			}
		}
		return ""

	case formTarget:
		id := strings.TrimSpace(f.field("id").val)
		sshAlias := strings.TrimSpace(f.field("ssh").val)
		root := strings.TrimSpace(f.field("root").val)
		isLocal := f.field("local").checked
		if id == "" || root == "" {
			return "ID y raíz de yoby son obligatorios."
		}
		if !isLocal && sshAlias == "" {
			return "Indica un alias SSH o marca «Esta máquina»."
		}
		if f.editID == "" {
			if _, exists := s.targetByID(id); exists {
				return "Ya existe un target llamado " + id + "."
			}
			if isLocal {
				for i := range s.targets {
					s.targets[i].isLocal = false
				}
			}
			s.targets = append(s.targets, target{
				id:         id,
				sshAlias:   sshAlias,
				root:       root,
				isLocal:    isLocal,
				state:      tgOnline,
				dockerVer:  "29.1.0",
				experience: "v6",
				expLatest:  "v6",
				agents:     []targetAgent{{name: "claude", version: "2.1.4", latest: "2.1.4"}},
			})
		} else {
			if isLocal {
				for i := range s.targets {
					s.targets[i].isLocal = (s.targets[i].id == f.editID)
				}
			}
			for i := range s.targets {
				if s.targets[i].id == f.editID {
					s.targets[i].sshAlias = sshAlias
					s.targets[i].root = root
					s.targets[i].isLocal = isLocal
					break
				}
			}
		}
		return ""

	case formIdentity:
		id := strings.TrimSpace(f.field("id").val)
		keys := slices.Clone(f.field("keys").items)
		if pending := strings.TrimSpace(f.field("keys").val); pending != "" {
			keys = append(keys, pending)
		}
		gitName := strings.TrimSpace(f.field("git_name").val)
		gitEmail := strings.TrimSpace(f.field("git_email").val)
		if id == "" {
			return "El ID de la identidad es obligatorio."
		}
		if len(keys) == 0 {
			return "Agrega al menos una llave SSH."
		}
		if f.editID == "" {
			if _, exists := s.identityByID(id); exists {
				return "Ya existe una identidad llamada " + id + "."
			}
			s.identities = append(s.identities, identity{
				id:       id,
				keys:     keys,
				gitName:  gitName,
				gitEmail: gitEmail,
			})
		} else {
			for i := range s.identities {
				if s.identities[i].id == f.editID {
					s.identities[i].keys = keys
					s.identities[i].gitName = gitName
					s.identities[i].gitEmail = gitEmail
					break
				}
			}
		}
		return ""
	}
	return ""
}

func (f *entityForm) renderBox(w, h int, gfx bool) string {
	iw := w - 2
	lines := []string{""}
	focusLine := 0
	for i, fld := range f.fields {
		active := i == f.at
		if active {
			focusLine = len(lines)
		}
		lblStyle := sSub
		if active {
			lblStyle = sBrand.Bold(true)
		}
		prefix := "  "
		if active {
			prefix = sBrand.Bold(true).Render("▌ ")
		}
		lbl := lblStyle.Render(fit(fld.label, 15))

		switch fld.kind {
		case fText:
			v := fld.val
			valStyle := sText
			if fld.readOnly {
				valStyle = sMuted
			} else if v == "" && !active {
				v = fld.placeholder
				valStyle = sMuted
			}
			cursor := ""
			if active && !fld.readOnly {
				cursor = sBrand.Render("█")
			}
			lines = append(lines, prefix+lbl+" "+valStyle.Render(tail(v, max(10, iw-22)))+cursor)

		case fChoice:
			val := fld.val
			if val == "" {
				val = "(ninguna)"
			}
			arrowL, arrowR := "  ", "  "
			if active && len(fld.options) > 1 {
				arrowL, arrowR = sBrand.Render("◂ "), sBrand.Render(" ▸")
			}
			lines = append(lines, prefix+lbl+" "+arrowL+sBold.Render(val)+arrowR)

		case fMulti:
			var parts []string
			for j, opt := range fld.options {
				mark := "○"
				st := sSub
				if fld.selected[opt] {
					mark = "●"
					st = sOK
				}
				cell := st.Render(mark + " " + opt)
				if active && j == f.optAt {
					cell = chip(mark+" "+opt, cBrand)
				}
				parts = append(parts, cell)
			}
			if len(parts) == 0 {
				parts = []string{sMuted.Render("(sin opciones)")}
			}
			lines = append(lines, prefix+lbl+" "+strings.Join(parts, "  "))

		case fList:
			cursor := ""
			if active {
				cursor = sBrand.Render("█")
			}
			v := fld.val
			st := sText
			if v == "" && !active {
				v = fld.placeholder
				st = sMuted
			}
			lines = append(lines, prefix+lbl+" "+st.Render(tail(v, max(10, iw-22)))+cursor)
			for idx, item := range fld.items {
				tag := ""
				if fld.key == "repos" && idx == 0 {
					tag = " " + sBrand.Render("(principal)")
				}
				lines = append(lines, "                  "+sSub.Render("· "+tail(item, max(10, iw-32)))+tag)
			}

		case fBool:
			mark := sMuted.Render("○ no")
			if fld.checked {
				mark = sOK.Render("● sí")
			}
			lines = append(lines, prefix+lbl+" "+mark)

		case fIcon:
			arrow := ""
			if active {
				arrow = sBrand.Render("◂ ") + sBold.Render(projectIconName(fld.iconIdx)) + sBrand.Render(" ▸")
			} else {
				arrow = sText.Render(projectIconName(fld.iconIdx))
			}
			lines = append(lines, prefix+lbl+" "+arrow)
			for y := range iconH {
				lines = append(lines, "                  "+iconRow(fld.iconIdx, y, gfx))
			}
		}

		if active && fld.hint != "" {
			lines = append(lines, "                  "+sMuted.Render(fld.hint))
		}
		lines = append(lines, "")
	}

	if f.err != "" {
		lines = append(lines, "  "+sDanger.Bold(true).Render("✗ "+f.err))
	}
	lines = append(lines, "  "+keyCap("Ctrl+S", cOK)+" "+sSub.Render("guardar en catálogo")+"   "+keyCap("Esc", cSub)+" "+sSub.Render("cancelar"))

	visible := scrollWindow(lines, focusLine, h-2)
	return box(f.title, "catálogo · git commit", visible, w, h, cBrand, cBrand)
}

// ---------------------------------------------------------------------------
// Diálogos compartidos: filtro de labels, confirmación de borrado/apagado,
// cambio de cuenta de agente y paleta de comandos.

type dialogKind int

const (
	dlgNone dialogKind = iota
	dlgLabels
	dlgDeleteWS
	dlgStopWS
	dlgDeleteEntity
	dlgSwitchAccount
	dlgPalette
	dlgHelp
)

type paletteItem struct {
	group string
	label string
	hint  string
	id    string
}

type dialog struct {
	kind       dialogKind
	targetID   string // nombre de workspace / proyecto / target / identidad
	entityKind string // "proyecto", "target", "identidad"
	atRisk     bool
	riskLines  []string
	input      string
	confirmYes bool // para confirmación sin riesgo (default false = cancelar)

	// Para filtro de labels (edición en borrador: Enter aplica, Esc descarta)
	draftLabels map[string]bool
	at          int
	dirty       bool

	// Para cambio de cuenta de agente
	accIdx   int
	affected []string

	// Para paleta de comandos (Modelo C y global)
	query string
	items []paletteItem
}

func newLabelsDialog(s *store) *dialog {
	draft := map[string]bool{}
	for k, v := range s.activeLabels {
		if v {
			draft[k] = true
		}
	}
	return &dialog{
		kind:        dlgLabels,
		draftLabels: draft,
	}
}

func newDeleteWSDialog(w workspace) *dialog {
	var risk []string
	if w.state == wsUnknown {
		risk = append(risk, "Target sin respuesta: no se pudieron revisar sus repositorios.")
	}
	for _, r := range w.repos {
		if r.pending() {
			var parts []string
			if r.changes > 0 {
				parts = append(parts, fmt.Sprintf("%d sin commitear", r.changes))
			}
			if r.unpushed > 0 {
				parts = append(parts, fmt.Sprintf("%d commits sin subir", r.unpushed))
			}
			if r.stashes > 0 {
				parts = append(parts, fmt.Sprintf("%d stash", r.stashes))
			}
			risk = append(risk, fmt.Sprintf("%s (%s): %s", r.name, r.branch, strings.Join(parts, ", ")))
		}
	}
	return &dialog{
		kind:      dlgDeleteWS,
		targetID:  w.name,
		atRisk:    len(risk) > 0,
		riskLines: risk,
	}
}

func newStopWSDialog(w workspace) *dialog {
	return &dialog{
		kind:     dlgStopWS,
		targetID: w.name,
	}
}

func newDeleteEntityDialog(kind, id string) *dialog {
	return &dialog{
		kind:       dlgDeleteEntity,
		entityKind: kind,
		targetID:   id,
		atRisk:     true,
	}
}

func newSwitchAccountDialog(s *store, accIdx int) *dialog {
	acc := s.accounts[accIdx]
	return &dialog{
		kind:     dlgSwitchAccount,
		accIdx:   accIdx,
		affected: s.affectedWorkspaces(acc.target, acc.identity),
	}
}

func (d *dialog) filteredPalette() []paletteItem {
	q := strings.ToLower(strings.TrimSpace(d.query))
	if q == "" {
		return d.items
	}
	var out []paletteItem
	for _, it := range d.items {
		if containsFold(it.label, q) || containsFold(it.group, q) || containsFold(it.hint, q) {
			out = append(out, it)
		}
	}
	return out
}

func (d *dialog) renderModal(s *store, w, h int) string {
	mw := min(max(52, w-16), min(76, w-4))
	switch d.kind {
	case dlgLabels:
		mh := min(h-4, len(s.labels)+10)
		lines := []string{
			"",
			"  " + sSub.Render("Con una label activa solo verás proyectos, workspaces y"),
			"  " + sSub.Render("servidores de ese cliente (privacidad al compartir pantalla)."),
			"",
		}
		allSelected := len(d.draftLabels) == 0
		markAll := S("○ ", sMuted)
		if allSelected {
			markAll = S("● ", sBrand)
		}
		lines = append(lines, rowLine(mw-2, d.at == 0, true, cBrand, markAll, S("todas las labels", sBold)))
		for i, l := range s.labels {
			mark := S("○ ", sMuted)
			if d.draftLabels[l] {
				mark = S("● ", sOK)
			}
			lines = append(lines, rowLine(mw-2, d.at == i+1, true, cBrand, mark, S("#"+l, sText)))
		}
		lines = append(lines, "", "  "+keyCap("Espacio", cBrand)+" "+sSub.Render("combinar")+"  "+keyCap("⏎", cOK)+" "+sSub.Render("aplicar")+"  "+keyCap("Esc", cSub)+" "+sSub.Render("descartar"))
		return box("filtrar por labels", "aislamiento estricto", lines, mw, max(mh, len(lines)+2), cBrand, cBrand)

	case dlgDeleteWS:
		lines := []string{
			"",
			"  " + sDanger.Bold(true).Render("Borrar workspace · "+d.targetID),
			"  " + sSub.Render("Elimina contenedor, red, carpeta en el target y ficha del catálogo."),
			"",
		}
		if d.atRisk {
			lines = append(lines, "  "+sWarn.Bold(true).Render("! Trabajo en riesgo:"))
			for _, rl := range d.riskLines {
				lines = append(lines, "    "+sWarn.Render("· "+tail(rl, mw-10)))
			}
			lines = append(lines, "", "  "+sText.Render("Escribe ")+sBold.Render(d.targetID)+sText.Render(" y pulsa Enter:"))
			lines = append(lines, "  "+sWarn.Bold(true).Render(tail(d.input, mw-8)+"█"))
		} else {
			lines = append(lines, "  "+sOK.Render("✓ Repositorios revisados y sin cambios pendientes."))
			lines = append(lines, "")
			cancelBtn := chip("Cancelar", cText)
			delBtn := sSub.Render("  Borrar  ")
			if d.confirmYes {
				cancelBtn = sSub.Render("  Cancelar  ")
				delBtn = pill("Borrar", cDanger)
			}
			lines = append(lines, "  "+cancelBtn+"   "+delBtn+"   "+sMuted.Render("(← → elegir · ⏎ confirmar)"))
		}
		return box("confirmar borrado", "irreversible", lines, mw, min(h-4, len(lines)+3), cDanger, cDanger)

	case dlgStopWS:
		lines := []string{
			"",
			"  " + sBold.Render("¿Apagar "+d.targetID+"?"),
			"  " + sSub.Render("Detiene el contenedor. Tus carpetas y repositorios no se tocan."),
			"",
			"  " + keyCap("⏎", cBrand) + " " + sText.Render("apagar") + "   " + keyCap("Esc", cSub) + " " + sSub.Render("cancelar"),
		}
		return box("apagar workspace", "", lines, mw, min(h-4, len(lines)+3), cWarn, cWarn)

	case dlgDeleteEntity:
		lines := []string{
			"",
			"  " + sDanger.Bold(true).Render(fmt.Sprintf("Borrar %s · %s", d.entityKind, d.targetID)),
			"  " + sSub.Render("Se quitará del catálogo con un commit local."),
			"",
			"  " + sText.Render("Escribe ") + sBold.Render(d.targetID) + sText.Render(" y pulsa Enter:"),
			"  " + sWarn.Bold(true).Render(tail(d.input, mw-8)+"█"),
		}
		return box("borrar del catálogo", "", lines, mw, min(h-4, len(lines)+3), cDanger, cDanger)

	case dlgSwitchAccount:
		acc := s.accounts[d.accIdx]
		lines := []string{
			"",
			"  " + sBold.Render(fmt.Sprintf("Activar cuenta %s (%s)", acc.name, acc.agent)),
			"  " + sSub.Render(fmt.Sprintf("Target: %s  ·  Identidad: %s", acc.target, acc.identity)),
			"  " + sSub.Render("Reemplaza solo la credencial; tus conversaciones siguen intactas."),
			"",
		}
		if len(d.affected) > 0 {
			lines = append(lines, "  "+sWarn.Render("También cambia en estos workspaces (mismo perfil y target):"))
			lines = append(lines, "    "+sText.Render(strings.Join(d.affected, ", ")))
		} else {
			lines = append(lines, "  "+sMuted.Render("No hay workspaces activos compartiendo este perfil y target."))
		}
		lines = append(lines, "", "  "+keyCap("⏎", cOK)+" "+sText.Render("cambiar cuenta")+"   "+keyCap("Esc", cSub)+" "+sSub.Render("cancelar"))
		return box("cambiar cuenta de agente", "ADR-0036", lines, mw, min(h-4, len(lines)+3), cInfo, cInfo)

	case dlgPalette:
		items := d.filteredPalette()
		mh := min(h-4, 18)
		lines := []string{
			"  " + sBrand.Bold(true).Render("› ") + sText.Render(tail(d.query, mw-10)) + sBrand.Render("█"),
			"  " + fg(cBorder).Render(strings.Repeat("─", max(0, mw-6))),
		}
		var rows []string
		for i, it := range items {
			rows = append(rows, rowLine(mw-2, i == d.at, true, cBrand,
				S(fit(it.group, 12), sMuted),
				S(fit(it.label, max(12, mw-33)), sText),
				S("  ", sMuted),
				S(it.hint, sSub),
			))
		}
		if len(rows) == 0 {
			rows = []string{"  " + sMuted.Render("Sin comandos que coincidan.")}
		}
		lines = append(lines, scrollWindow(rows, d.at, mh-5)...)
		return box("paleta de comandos", "Space", lines, mw, mh, cBrand, cBrand)

	case dlgHelp:
		lines := []string{
			"",
			"  " + sBrand.Bold(true).Render("Comparar los 3 modelos en vivo"),
			"    " + sBold.Render("F1") + sSub.Render(" Modelo A · k9s + gh-dash (pestañas por entidad + inspector)"),
			"    " + sBold.Render("F2") + sSub.Render(" Modelo B · lazydocker (paneles apilados + tabs a la derecha)"),
			"    " + sBold.Render("F3") + sSub.Render(" Modelo C · btop/htop + paleta Space + modo Catálogo (Tab)"),
			"",
			"  " + sBrand.Bold(true).Render("Atajos comunes en el manager"),
			"    " + sBold.Render("j k / ↑ ↓") + sSub.Render("  moverse          ") + sBold.Render("f") + sSub.Render("  filtrar por labels"),
			"    " + sBold.Render("/") + sSub.Render("          buscar           ") + sBold.Render("n / e / d") + sSub.Render("  crear / editar / borrar"),
			"    " + sBold.Render("⏎") + sSub.Render("          acción principal ") + sBold.Render("o / s") + sSub.Render("  otra ventana / apagar"),
			"    " + sBold.Render("Space") + sSub.Render("      paleta           ") + sBold.Render("q") + sSub.Render("  salir"),
			"",
			"  " + sMuted.Render("Esc o ? para cerrar"),
		}
		return box("ayuda · manager de yoby", "", lines, min(mw+6, w-2), min(h-2, len(lines)+2), cBrand, cBrand)
	}
	return ""
}
