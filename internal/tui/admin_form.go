package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yohanyflores/yoby/internal/commands"
)

// Los formularios de servidor e identidad (design.md, decisión 7): se
// aceptan con el comando que escribe, que falla sin escribir nada; al
// editar, solo se manda lo que cambió.

const (
	formTarget   = "target"
	formIdentity = "identity"
	// maxSuggest es cuántas sugerencias del alias se muestran.
	maxSuggest = 5
)

// adminForm dice si f es un formulario de administrar: el de un servidor,
// una identidad, un túnel o un proyecto que se edita.
func adminForm(f *form) bool {
	return f.kind == formTarget || f.kind == formIdentity || f.kind == formTunnel || f.kind == formProject && f.edit != ""
}

// openAdminForm abre el formulario de un servidor o una identidad: nuevo si
// id es vacío, o con los valores de id. Sus opciones ya están en los datos
// de administrar.
func (m *model) openAdminForm(k adminKind, id string) tea.Cmd {
	if !m.ad.loaded {
		m.notice = "todavía se está leyendo el catálogo"
		return nil
	}
	m.closeFicha()
	f := &form{edit: id, loaded: true}
	switch k {
	case kindTargets:
		f.kind = formTarget
		m.buildTargetForm(f)
	case kindIdentities:
		f.kind = formIdentity
		m.buildIdentityForm(f)
	case kindProjects:
		f.kind, f.opts, f.styles = formProject, m.ad.opts, m.cmds.IconStyles()
		m.buildProjectEditForm(f)
	default:
		return nil
	}
	m.form, m.mode = f, modeForm
	f.first()
	return m.loadFormIcon()
}

func (m *model) buildTargetForm(f *form) {
	name := &formField{key: "nombre", label: "nombre", kind: fieldText, hint: "minúsculas, números y guiones"}
	ssh := &formField{key: "ssh", label: "alias SSH", kind: fieldText, hint: "de ~/.ssh/config; vacío, sin alias", sat: -1}
	root := &formField{key: "raíz", label: "raíz", kind: fieldText, hint: "vacía, la de por defecto"}
	// Con un filtro no se sugiere nada: un Host puede nombrar un servidor de
	// otro cliente (decisión 5).
	if len(m.filter) == 0 {
		ssh.suggest = m.cmds.SSHHosts()
	}
	declared := ""
	for _, t := range m.ad.opts.targets {
		if t.ThisMachine {
			declared = t.ID
		}
	}
	f.fields = []*formField{name, ssh, root}
	if t := m.admTarget(f.edit); t != nil {
		name.value, name.fixed = t.ID, true
		ssh.value, root.value, root.hint = t.SSH, t.Root, ""
		f.orig = map[string]string{"ssh": t.SSH, "raíz": t.Root}
	}
	switch {
	case declared != "" && declared == f.edit:
		// Una máquina actual ya declarada no se desmarca desde aquí.
		f.fields = append(f.fields, &formField{key: "esta", label: "esta máquina", kind: fieldChoice, value: "sí", fixed: true})
	case declared == "":
		f.fields = append(f.fields, &formField{key: "esta", label: "esta máquina", kind: fieldChoice, opts: []string{"no", "sí"}, value: "no"})
	}
	m.suggestHosts(ssh)
}

func (m *model) buildIdentityForm(f *form) {
	name := &formField{key: "nombre", label: "nombre", kind: fieldText, hint: "minúsculas, números y guiones"}
	gitName := &formField{key: "git-nombre", label: "git: nombre", kind: fieldText, hint: "vacío, sin identidad de git"}
	gitEmail := &formField{key: "git-correo", label: "git: correo", kind: fieldText, hint: "va junto con el nombre"}
	keys := &formField{key: "llaves", label: "llaves SSH", kind: fieldList, hint: "ruta y ⏎, o ctrl+f para elegirla"}
	f.fields = []*formField{name, gitName, gitEmail, keys}
	if i := m.admIdentity(f.edit); i != nil {
		name.value, name.fixed = i.ID, true
		f.orig = map[string]string{}
		if i.Git != nil {
			gitName.value, gitEmail.value = i.Git.Name, i.Git.Email
			f.orig["git-nombre"], f.orig["git-correo"] = i.Git.Name, i.Git.Email
		}
		for _, k := range i.Keys {
			keys.items = append(keys.items, k.Path)
		}
		f.origKeys = slices.Clone(keys.items)
	}
}

// suggestHosts deja en x las sugerencias que empiezan por lo escrito, sin
// la que ya está escrita entera.
func (m *model) suggestHosts(x *formField) {
	x.opts, x.sat = nil, -1
	typed := strings.TrimSpace(x.value)
	for _, h := range x.suggest {
		if strings.HasPrefix(h, typed) && h != typed {
			x.opts = append(x.opts, h)
		}
		if len(x.opts) == maxSuggest {
			break
		}
	}
}

// keysOf son las llaves de la lista, más lo escrito sin agregar.
func keysOf(x *formField) []string {
	keys := slices.Clone(x.items)
	if t := strings.TrimSpace(x.value); t != "" {
		keys = append(keys, t)
	}
	return keys
}

// acceptAdminForm guarda el servidor o la identidad con el comando que
// escribe; una edición sin cambios cierra sin llamarlo.
func (m *model) acceptAdminForm(f *form) tea.Cmd {
	if f.kind == formTunnel {
		return m.acceptTunnelForm(f)
	}
	m.seq++
	f.seq = m.seq
	msg := adminSavedMsg{seq: f.seq, id: f.get("nombre"), create: f.edit == "", filter: m.filterKey()}
	ctx, cmds := m.ctx, m.cmds
	var run func() adminSavedMsg
	switch f.kind {
	case formTarget:
		msg.kind = kindTargets
		this := f.field("esta") != nil && !f.field("esta").fixed && f.get("esta") == "sí"
		if f.edit == "" {
			opts := commands.TargetAddOptions{ID: msg.id, SSH: f.get("ssh"), Root: f.get("raíz"), ThisMachine: this}
			msg.ssh = opts.SSH
			run = func() adminSavedMsg {
				_, msg.err = cmds.TargetAdd(ctx, opts)
				return msg
			}
			break
		}
		opts := commands.TargetEditOptions{ID: f.edit, ThisMachine: this}
		if ssh := f.get("ssh"); ssh != f.orig["ssh"] {
			if ssh == "" {
				opts.NoSSH = true
			} else {
				opts.SetSSH, opts.SSH = true, ssh
			}
		}
		if root := f.get("raíz"); root != f.orig["raíz"] {
			opts.SetRoot, opts.Root = true, root
		}
		if !opts.SetSSH && !opts.NoSSH && !opts.SetRoot && !opts.ThisMachine {
			return m.nothingChanged(f)
		}
		run = func() adminSavedMsg {
			var res commands.TargetEditResult
			res, msg.err = cmds.TargetEdit(ctx, opts)
			msg.changed = res.Changed
			return msg
		}
	case formIdentity:
		msg.kind = kindIdentities
		name, email := f.get("git-nombre"), f.get("git-correo")
		keys := keysOf(f.field("llaves"))
		if f.edit == "" {
			opts := commands.IdentityAddOptions{ID: msg.id, Keys: keys}
			if name != "" || email != "" {
				opts.GitName, opts.GitEmail = &name, &email
			}
			run = func() adminSavedMsg {
				_, msg.err = cmds.IdentityAdd(ctx, opts)
				return msg
			}
			break
		}
		opts := commands.IdentityEditOptions{ID: f.edit}
		if name != f.orig["git-nombre"] || email != f.orig["git-correo"] {
			if name == "" && email == "" {
				opts.NoGit = true
			} else {
				opts.GitName, opts.GitEmail = &name, &email
			}
		}
		if !slices.Equal(keys, f.origKeys) {
			if len(keys) == 0 {
				opts.NoKeys = true
			} else {
				opts.Keys = keys
			}
		}
		if opts.GitName == nil && !opts.NoGit && len(opts.Keys) == 0 && !opts.NoKeys {
			return m.nothingChanged(f)
		}
		run = func() adminSavedMsg {
			var res commands.IdentityEditResult
			res, msg.err = cmds.IdentityEdit(ctx, opts)
			msg.notices = res.Notices
			return msg
		}
	case formProject:
		msg.kind, msg.id = kindProjects, f.edit
		opts, key, text := m.projectEditOptions(f)
		if key != "" {
			x := f.field(key)
			x.err = text
			f.at = slices.Index(f.fields, x)
			return nil
		}
		if !projectEditChanges(opts) {
			return m.nothingChanged(f)
		}
		run = func() adminSavedMsg {
			msg.project, msg.err = cmds.ProjectEdit(ctx, opts)
			return msg
		}
	}
	f.busy = true
	m.admOps++
	return m.background(func() tea.Msg { return run() })
}

// nothingChanged cierra una edición sin cambios, diciéndolo.
func (m *model) nothingChanged(f *form) tea.Cmd {
	m.form = nil
	m.mode = m.home()
	m.notice = "no había nada que cambiar en " + f.edit
	return nil
}

// adminFieldOf es el campo de un error de target o identity: el que dice
// details.field, o el de las llaves.
func adminFieldOf(f *form, err error) string {
	e, ok := commands.AsError(err)
	if !ok {
		return ""
	}
	if d, ok := e.Details.(map[string]string); ok {
		switch d["field"] {
		case "id":
			return "nombre"
		case "ssh":
			return "ssh"
		case "root":
			return "raíz"
		case "git":
			return "git-nombre"
		}
	}
	switch e.Code {
	case "identity.invalid_key", "identity.key_not_found", "identity.keys_exist":
		return "llaves"
	case "target.in_use":
		return "raíz"
	case "config.this_target_exists", "target.this_machine":
		return "esta"
	}
	return ""
}

// adminFormError deja el error del comando en su campo; lo que nombra algo
// oculto pasa por el filtro (decisión 8).
func (m *model) adminFormError(f *form, err error) {
	code, text, catalog := errorCode(err), errorText(err), false
	if e, ok := commands.AsError(err); ok {
		catalog = catalogError(e)
	}
	kind := kindTargets
	cli := "yoby target add"
	if f.edit != "" {
		cli = "yoby target edit " + f.edit
	}
	if f.kind == formIdentity {
		kind, cli = kindIdentities, "yoby identity add"
		if f.edit != "" {
			cli = "yoby identity edit " + f.edit
		}
	}
	if catalog {
		cli = "yoby catalog validate"
	}
	key := adminFieldOf(f, err)
	if f.kind == formProject {
		cli, key = "yoby project edit "+f.edit, projectFieldOf(err)
		if catalog {
			cli = "yoby catalog validate"
		}
	}
	if inUse, ok := m.identityInUse(err); ok {
		text = inUse
	} else if uses, ok := m.inUseParts(kind, err); ok {
		text = "No se puede cambiar mientras tenga workspaces: " + strings.TrimPrefix(strings.Join(uses, "; "), "tiene los workspaces ") + "."
	} else {
		text = m.adminPrivate(text, code, catalog, cli)
	}
	if key != "" {
		if x := f.field(key); x != nil {
			x.err = text
			f.at = slices.Index(f.fields, x)
			return
		}
	}
	f.err = text
}

// adminFormTitle es el título de la ventana del formulario.
func adminFormTitle(f *form) string {
	switch {
	case f.kind == formTarget && f.edit == "":
		return "nuevo servidor"
	case f.kind == formTunnel && f.edit == "":
		return "nuevo túnel de " + f.tunnel.project
	case f.kind == formTarget:
		return "editar " + f.edit
	case f.edit == "":
		return "nueva identidad"
	}
	return "editar " + f.edit
}

// pickKey abre el selector para elegir una llave SSH de esta máquina,
// empezando en ~/.ssh, y la agrega a la lista de llaves.
func (m *model) pickKey(f *form) tea.Cmd {
	cmd := m.openPicker("llave SSH de esta máquina", "~/.ssh", func(m *model, path string) tea.Cmd {
		if m.form != f {
			return nil
		}
		if x := f.field("llaves"); x != nil {
			m.addItem(f, x, path)
		}
		return nil
	})
	m.picker.files, m.picker.keys = true, true
	return cmd
}
