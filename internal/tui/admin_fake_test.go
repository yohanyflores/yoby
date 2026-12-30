package tui

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/commands"
)

// Lo de administrar en el fake: los servidores y las identidades se guardan
// en el fake, y cada llamada se anota.

// fakeTarget son los datos de un servidor que la lista no saca de los
// workspaces.
type fakeTarget struct{ ssh, root string }

// fakeIdent son la identidad de git y las llaves de una identidad.
type fakeIdent struct {
	git  *commands.GitIdentitySummary
	keys []commands.IdentityKey
}

// adminFake son los campos del fake para administrar.
type adminFake struct {
	// listErr falla la lectura de los servidores.
	listErr    error
	targetInfo map[string]*fakeTarget
	identInfo  map[string]*fakeIdent
	// identProjects son proyectos que permiten una identidad sin estar en
	// f.projects con ella: «identidad» → proyectos.
	identProjects map[string][]string
	// admCalls anota cada llamada: «target add vps-3», «identity edit x»…
	admCalls []string
	// checkRes es el resultado de la prueba de cada servidor; checkErr, su
	// error (con el resultado en details si checkRes lo tiene).
	checkRes  map[string]commands.TargetCheckResult
	checkErrs map[string]error
	// admErr falla la llamada «target add», «target edit», «identity add»…
	admErr map[string]error
	// identNotices son los avisos del resultado de identity edit.
	identNotices []string
	hosts        []string
	// Agentes: los del catálogo, además de los de yoby; la versión en cada
	// servidor («servidor» → «agente» → versión); la última de cada uno; los
	// servidores que no responden, con su código; y los fallos de una
	// instalación («install claude@vps»).
	catalogAgents []string
	agentVers     map[string]map[string]string
	latest        map[string]string
	agentDown     map[string]string
	agentErr      map[string]error
}

func (f *fake) admin() *adminFake {
	if f.adm == nil {
		f.adm = &adminFake{targetInfo: map[string]*fakeTarget{}, identInfo: map[string]*fakeIdent{}, identProjects: map[string][]string{},
			checkRes: map[string]commands.TargetCheckResult{}, checkErrs: map[string]error{}, admErr: map[string]error{},
			agentVers: map[string]map[string]string{}, latest: map[string]string{}, agentDown: map[string]string{}, agentErr: map[string]error{}}
	}
	return f.adm
}

// allChecks es una prueba donde todo pasó.
func allChecks(id string) commands.TargetCheckResult {
	var res commands.TargetCheckResult
	res.ID = id
	for _, n := range []string{commands.TargetCheckConnection, commands.TargetCheckDocker, commands.TargetCheckCompose, commands.TargetCheckGit} {
		res.Checks = append(res.Checks, commands.TargetCheckItem{Name: n, Status: commands.TargetCheckOK})
	}
	return res
}

func (f *fake) targetCheck(ctx context.Context, opts commands.TargetCheckOptions) (commands.TargetCheckResult, error) {
	a := f.admin()
	f.note(&a.admCalls, "target check "+opts.ID)
	if err := f.wait(ctx, "check:"+opts.ID); err != nil {
		return commands.TargetCheckResult{}, err
	}
	f.mu.Lock()
	res, ok := a.checkRes[opts.ID]
	err := a.checkErrs[opts.ID]
	f.mu.Unlock()
	if err != nil {
		if ok {
			err = cmdErrWith(errorCode(err), errorText(err), res)
		}
		return commands.TargetCheckResult{}, err
	}
	if !ok {
		res = allChecks(opts.ID)
	}
	return res, nil
}

// cmdErrWith es un error con detalles.
func cmdErrWith(code, msg string, details any) error {
	return (&commands.Error{Code: code, Message: msg}).WithDetails(details)
}

func (f *fake) admFail(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.admin().admErr[call]
}

func (f *fake) targetAdd(ctx context.Context, opts commands.TargetAddOptions) (commands.TargetAddResult, error) {
	a := f.admin()
	f.note(&a.admCalls, "target add "+opts.ID+" ssh="+opts.SSH+" root="+opts.Root)
	if err := f.wait(ctx, "save:"+opts.ID); err != nil {
		return commands.TargetAddResult{}, err
	}
	if err := f.admFail("target add"); err != nil {
		return commands.TargetAddResult{}, err
	}
	if strings.HasPrefix(opts.SSH, "-") {
		return commands.TargetAddResult{}, cmdErrWith("target.invalid", "el alias SSH no puede empezar con «-»", map[string]string{"field": "ssh"})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extraTargets = append(f.extraTargets, opts.ID)
	root := opts.Root
	if root == "" {
		root = "~/yoby"
	}
	a.targetInfo[opts.ID] = &fakeTarget{ssh: opts.SSH, root: root}
	if opts.ThisMachine {
		f.thisMachine = opts.ID
	}
	return commands.TargetAddResult{}, nil
}

func (f *fake) targetEdit(ctx context.Context, opts commands.TargetEditOptions) (commands.TargetEditResult, error) {
	a := f.admin()
	call := "target edit " + opts.ID
	if opts.SetSSH {
		call += " ssh=" + opts.SSH
	}
	if opts.NoSSH {
		call += " no-ssh"
	}
	if opts.SetRoot {
		call += " root=" + opts.Root
	}
	if opts.ThisMachine {
		call += " this-machine"
	}
	f.note(&a.admCalls, call)
	if err := f.wait(ctx, "save:"+opts.ID); err != nil {
		return commands.TargetEditResult{}, err
	}
	if err := f.admFail("target edit"); err != nil {
		return commands.TargetEditResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if opts.SetRoot {
		var ws []string
		for _, it := range f.items {
			if it.Target == opts.ID {
				ws = append(ws, it.Workspace)
			}
		}
		if len(ws) > 0 {
			return commands.TargetEditResult{}, cmdErrWith("target.in_use", "el target "+opts.ID+" tiene workspaces: "+strings.Join(ws, ", "), map[string][]string{"workspaces": ws})
		}
	}
	t := a.targetInfo[opts.ID]
	if t == nil {
		t = &fakeTarget{root: "~/yoby"}
		a.targetInfo[opts.ID] = t
	}
	if opts.SetSSH {
		t.ssh = opts.SSH
	}
	if opts.NoSSH {
		t.ssh = ""
	}
	if opts.SetRoot {
		t.root = opts.Root
	}
	if opts.ThisMachine {
		f.thisMachine = opts.ID
	}
	return commands.TargetEditResult{Changed: opts.SetSSH || opts.NoSSH || opts.SetRoot || opts.ThisMachine}, nil
}

func (f *fake) targetDelete(ctx context.Context, opts commands.TargetDeleteOptions) (commands.TargetDeleteResult, error) {
	a := f.admin()
	f.note(&a.admCalls, "target delete "+opts.ID)
	if err := f.wait(ctx, "delete:"+opts.ID); err != nil {
		return commands.TargetDeleteResult{}, err
	}
	if err := f.admFail("target delete"); err != nil {
		return commands.TargetDeleteResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extraTargets = slices.DeleteFunc(f.extraTargets, func(s string) bool { return s == opts.ID })
	res := commands.TargetDeleteResult{ID: opts.ID}
	res.Remains.Root = "/srv/yoby-" + opts.ID
	res.Remains.Binaries = "/srv/yoby-" + opts.ID + "/bin"
	if f.thisMachine == opts.ID {
		f.thisMachine, res.ThisMachineCleared = "", true
	}
	return res, nil
}

func (f *fake) identityAdd(ctx context.Context, opts commands.IdentityAddOptions) (commands.IdentityAddResult, error) {
	a := f.admin()
	f.note(&a.admCalls, "identity add "+opts.ID+" keys="+strings.Join(opts.Keys, ","))
	if err := f.wait(ctx, "save:"+opts.ID); err != nil {
		return commands.IdentityAddResult{}, err
	}
	if err := f.admFail("identity add"); err != nil {
		return commands.IdentityAddResult{}, err
	}
	if opts.GitName != nil && (*opts.GitName == "" || *opts.GitEmail == "") {
		return commands.IdentityAddResult{}, cmdErrWith("identity.invalid", "el nombre y el correo de git van juntos", map[string]string{"field": "git"})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idents = append(f.idents, opts.ID)
	in := &fakeIdent{}
	if opts.GitName != nil {
		in.git = &commands.GitIdentitySummary{Name: *opts.GitName, Email: *opts.GitEmail}
	}
	for _, k := range opts.Keys {
		in.keys = append(in.keys, commands.IdentityKey{Path: k, Exists: true})
	}
	a.identInfo[opts.ID] = in
	return commands.IdentityAddResult{}, nil
}

func (f *fake) identityEdit(ctx context.Context, opts commands.IdentityEditOptions) (commands.IdentityEditResult, error) {
	a := f.admin()
	call := "identity edit " + opts.ID
	if opts.GitName != nil {
		call += " git=" + *opts.GitName + "/" + *opts.GitEmail
	}
	if opts.NoGit {
		call += " no-git"
	}
	if len(opts.Keys) > 0 {
		call += " keys=" + strings.Join(opts.Keys, ",")
	}
	if opts.NoKeys {
		call += " no-keys"
	}
	f.note(&a.admCalls, call)
	if err := f.wait(ctx, "save:"+opts.ID); err != nil {
		return commands.IdentityEditResult{}, err
	}
	if err := f.admFail("identity edit"); err != nil {
		return commands.IdentityEditResult{}, err
	}
	for _, k := range opts.Keys {
		if strings.Contains(k, "nada") {
			return commands.IdentityEditResult{}, cmdErr("identity.key_not_found", "la llave "+k+" no existe")
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	in := a.identInfo[opts.ID]
	if in == nil {
		in = &fakeIdent{}
		a.identInfo[opts.ID] = in
	}
	if opts.GitName != nil {
		in.git = &commands.GitIdentitySummary{Name: *opts.GitName, Email: *opts.GitEmail}
	}
	if opts.NoGit {
		in.git = nil
	}
	if len(opts.Keys) > 0 || opts.NoKeys {
		in.keys = nil
		for _, k := range opts.Keys {
			in.keys = append(in.keys, commands.IdentityKey{Path: k, Exists: true})
		}
	}
	return commands.IdentityEditResult{Notices: a.identNotices}, nil
}

func (f *fake) identityDelete(ctx context.Context, opts commands.IdentityDeleteOptions) (commands.IdentityDeleteResult, error) {
	a := f.admin()
	f.note(&a.admCalls, "identity delete "+opts.ID)
	if err := f.wait(ctx, "delete:"+opts.ID); err != nil {
		return commands.IdentityDeleteResult{}, err
	}
	if err := f.admFail("identity delete"); err != nil {
		return commands.IdentityDeleteResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idents = slices.DeleteFunc(f.idents, func(s string) bool { return s == opts.ID })
	res := commands.IdentityDeleteResult{ID: opts.ID}
	if in := a.identInfo[opts.ID]; in != nil {
		for _, k := range in.keys {
			res.RemovedKeys = append(res.RemovedKeys, k.Path)
		}
	}
	// Quedan sus carpetas en cada target con workspaces.
	seen := map[string]bool{}
	for _, it := range f.items {
		if !seen[it.Target] {
			seen[it.Target] = true
			res.Remains = append(res.Remains, commands.IdentityTargetRemains{Target: it.Target, Dirs: []string{"/srv/" + it.Target + "/identities/" + opts.ID}})
		}
	}
	slices.SortFunc(res.Remains, func(a, b commands.IdentityTargetRemains) int { return strings.Compare(a.Target, b.Target) })
	if len(res.Remains) > 0 {
		res.Notices = []string{"Una identidad nueva que se llame " + opts.ID + " volvería a usarlas."}
	}
	return res, nil
}

func (f *fake) sshHosts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.admin().hosts)
}

func (f *fake) projectEdit(ctx context.Context, opts commands.ProjectEditOptions) (commands.ProjectEditResult, error) {
	a := f.admin()
	call := "project edit " + opts.ID
	if len(opts.Labels) > 0 {
		call += " labels=" + strings.Join(opts.Labels, ",")
	}
	if opts.NoLabels {
		call += " no-labels"
	}
	if opts.SetIcon {
		call += " icon=" + opts.Icon
	}
	if len(opts.Identities) > 0 {
		call += " identities=" + strings.Join(opts.Identities, ",")
	}
	if len(opts.Repos) > 0 {
		call += " repos=" + strings.Join(opts.Repos, ",")
	}
	if opts.NoRepos {
		call += " no-repos"
	}
	f.note(&a.admCalls, call)
	if err := f.wait(ctx, "save:"+opts.ID); err != nil {
		return commands.ProjectEditResult{}, err
	}
	if err := f.admFail("project edit"); err != nil {
		return commands.ProjectEditResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.projects, func(p commands.ProjectListItem) bool { return p.ID == opts.ID })
	if i < 0 {
		return commands.ProjectEditResult{}, cmdErr("project.not_found", "el proyecto "+opts.ID+" no existe en el catálogo")
	}
	p := &f.projects[i]
	var ws []string
	for _, it := range f.items {
		if it.Project == opts.ID {
			ws = append(ws, it.Workspace)
		}
	}
	slices.Sort(ws)
	if len(opts.Identities) > 0 {
		for _, id := range opts.Identities {
			if !slices.Contains(f.idents, id) {
				return commands.ProjectEditResult{}, cmdErrWith("project.invalid_identity", "la identidad "+id+" no existe en el catálogo", map[string]string{"field": "identities"})
			}
		}
		var inUse []string
		for _, it := range f.items {
			if it.Project == opts.ID && !slices.Contains(opts.Identities, it.Identity) {
				inUse = append(inUse, it.Workspace)
			}
		}
		if len(inUse) > 0 {
			slices.Sort(inUse)
			return commands.ProjectEditResult{}, cmdErrWith("project.identity_in_use",
				"no se puede dejar fuera una identidad que usan workspaces de "+opts.ID+" ("+strings.Join(inUse, ", ")+")",
				map[string]any{"field": "identities", "workspaces": inUse})
		}
	}
	// Como el comando: cada URL que ya estaba conserva su nombre.
	existing := map[string]string{}
	for _, r := range p.Repositories {
		existing[r.URL] = r.Name
	}
	if err := commands.CheckProjectRepos(opts.Repos, existing); err != nil {
		return commands.ProjectEditResult{}, err
	}
	res := commands.ProjectEditResult{ID: opts.ID, Changed: true}
	if len(opts.Labels) > 0 || opts.NoLabels {
		p.Labels = slices.Clone(opts.Labels)
	}
	if opts.SetIcon {
		p.Icon = opts.Icon
	}
	if len(opts.Identities) > 0 {
		p.Identities = slices.Clone(opts.Identities)
	}
	if len(opts.Repos) > 0 || opts.NoRepos {
		var next []commands.ProjectRepoSummary
		for _, r := range opts.Repos {
			name, ok := existing[r]
			if !ok {
				name = strings.TrimSuffix(r[strings.LastIndexAny(r, "/:")+1:], ".git")
			}
			next = append(next, commands.ProjectRepoSummary{Name: name, URL: r})
		}
		for _, r := range next {
			if !slices.ContainsFunc(p.Repositories, func(o commands.ProjectRepoSummary) bool { return o.Name == r.Name }) {
				res.ReposAdded = append(res.ReposAdded, r.Name)
			}
		}
		for _, r := range p.Repositories {
			if !slices.ContainsFunc(next, func(o commands.ProjectRepoSummary) bool { return o.Name == r.Name }) {
				res.ReposRemoved = append(res.ReposRemoved, r.Name)
			}
		}
		p.Repositories = next
		if len(ws) > 0 {
			res.Workspaces = ws
			res.Notices = []string{commands.ProjectReposNotice(res.ReposAdded, res.ReposRemoved, nil, ws, 0)}
		}
	}
	res.Labels, res.Icon, res.Identities, res.Repositories = p.Labels, p.Icon, p.Identities, p.Repositories
	return res, nil
}

func (f *fake) projectDelete(ctx context.Context, opts commands.ProjectDeleteOptions) (commands.ProjectDeleteResult, error) {
	a := f.admin()
	f.note(&a.admCalls, "project delete "+opts.ID)
	if err := f.wait(ctx, "delete:"+opts.ID); err != nil {
		return commands.ProjectDeleteResult{}, err
	}
	if err := f.admFail("project delete"); err != nil {
		return commands.ProjectDeleteResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var ws []string
	for _, it := range f.items {
		if it.Project == opts.ID {
			ws = append(ws, it.Workspace)
		}
	}
	if len(ws) > 0 {
		slices.Sort(ws)
		return commands.ProjectDeleteResult{}, cmdErrWith("project.in_use", "no se puede borrar "+opts.ID+": tiene workspaces ("+strings.Join(ws, ", ")+")",
			map[string][]string{"workspaces": ws})
	}
	f.projects = slices.DeleteFunc(f.projects, func(p commands.ProjectListItem) bool { return p.ID == opts.ID })
	return commands.ProjectDeleteResult{ID: opts.ID, Deleted: true}, nil
}

// fakeAgents son los agentes de yoby del fake, en el orden de yoby.
var fakeAgents = []commands.AgentListEntry{{ID: "claude", Name: "Claude Code", Origin: "yoby"}, {ID: "codex", Name: "Codex CLI", Origin: "yoby"}}

func (f *fake) agentList(ctx context.Context, opts commands.AgentListOptions) (commands.AgentListResult, error) {
	a := f.admin()
	if !opts.NoState {
		f.note(&a.admCalls, "agent list "+opts.Target)
		if err := f.wait(ctx, "agents:"+opts.Target); err != nil {
			return commands.AgentListResult{}, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	res := commands.AgentListResult{Agents: slices.Clone(fakeAgents)}
	for _, id := range a.catalogAgents {
		res.Agents = append(res.Agents, commands.AgentListEntry{ID: id, Origin: "catálogo"})
	}
	if opts.NoState {
		return res, nil
	}
	if code := a.agentDown[opts.Target]; code != "" {
		return commands.AgentListResult{}, cmdErr(code, "falló la conexión SSH con el target "+opts.Target)
	}
	for i := range res.Agents {
		if v := a.agentVers[opts.Target][res.Agents[i].ID]; v != "" {
			res.Agents[i].Installed, res.Agents[i].Version = true, v
		}
	}
	return res, nil
}

func (f *fake) agentInstall(ctx context.Context, opts commands.AgentInstallOptions) (commands.AgentResult, error) {
	return f.agentRun(ctx, "install", opts.Agents, opts.Target)
}

func (f *fake) agentUpgrade(ctx context.Context, opts commands.AgentUpgradeOptions) (commands.AgentResult, error) {
	return f.agentRun(ctx, "upgrade", opts.Agents, opts.Target)
}

// agentRun instala o actualiza el único agente pedido en target, a su última
// versión (por defecto 1.0.0).
func (f *fake) agentRun(ctx context.Context, verb string, agents []string, target string) (commands.AgentResult, error) {
	a := f.admin()
	key := verb + " " + strings.Join(agents, ",") + "@" + target
	if !hasPrompts(ctx) {
		key += " sin preguntas"
	}
	f.note(&a.admCalls, key)
	if err := f.wait(ctx, verb+":"+strings.Join(agents, ",")+"@"+target); err != nil {
		return commands.AgentResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := a.agentErr[verb+" "+strings.Join(agents, ",")+"@"+target]; err != nil {
		if errorCode(err) != "target.ssh_failed" || !hasPrompts(ctx) {
			return commands.AgentResult{}, err
		}
	}
	id := agents[0]
	latest := a.latest[id]
	if latest == "" {
		latest = "1.0.0"
	}
	if a.agentVers[target] == nil {
		a.agentVers[target] = map[string]string{}
	}
	prev := a.agentVers[target][id]
	out := commands.AgentOutcome{ID: id, Version: latest, PreviousVersion: prev}
	switch {
	case prev == "":
		out.Status = "installed"
	case prev == latest:
		out.Status = "unchanged"
	default:
		out.Status = "updated"
	}
	a.agentVers[target][id] = latest
	return commands.AgentResult{Upgrade: verb == "upgrade", Agents: []commands.AgentOutcome{out}}, nil
}

// hasPrompts dice si la llamada corre con la terminal cedida.
func hasPrompts(ctx context.Context) bool { return !commands.PromptsDisabled(ctx) }

// Lo de puertos, herramientas y perfil en el fake.

// miseFake son los campos del fake para los puertos, las herramientas y el perfil.
type miseFake struct {
	// ports son los puertos que escuchan en cada workspace; forwardErr falla
	// la consulta o el lanzamiento («list:<ws>», «window:<ws>»).
	ports      map[string][]commands.ListenedPort
	forwardErr map[string]error
	// fwdCalls anota cada llamada: «list <ws>», «window <ws> <puertos>»,
	// «stop <ws> <puerto>», «open <ws> <puerto>» o «port <ws> <puerto> …».
	fwdCalls []string
	// portEdits son los cambios de puertos que pidió la ficha.
	portEdits []commands.WorkspacePortOptions
	// windowLive son los puertos que ForwardWindow responde como ya
	// reenviados, con su puerto local; lastOpenBrowser, si cada reenvío
	// pidió el navegador.
	windowLive      map[string]uint16
	lastOpenBrowser map[string]bool
	// profile es lo que da ProfileShow; profileErr la hace fallar.
	profile    commands.ProfileShowResult
	profileErr error
	// lockErr falla «project <id>» o «profile»; lockStatus es el estado que
	// devuelve cada uno (por defecto, actualizado).
	lockErr    map[string]error
	lockStatus map[string]string
	// lockCalls anota cada fijar: «project <id>» o «profile».
	lockCalls []string
	// imports responde cada llamada a ProjectImportMise; importCalls las
	// anota con sus opciones.
	imports     func(opts commands.ProjectImportMiseOptions) (commands.MiseImportResult, error)
	importCalls []commands.ProjectImportMiseOptions
	// importCeded anota las llamadas que corrieron con la terminal;
	// lastCeded dice si la última corrió con ella.
	importCeded []string
	lastCeded   bool
	// edits responde cada edición («profile» o el proyecto); editCalls las
	// anota, con «(sin terminal)» si corrieron sin ella.
	edits     func(target string) (commands.MiseEditResult, error)
	editCalls []string
	// editFileErr y editFileWarn responden editar servicios o túneles.
	editFileErr  error
	editFileWarn []string
}

func (f *fake) misef() *miseFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.misefLocked()
}

func (f *fake) misefLocked() *miseFake {
	if f.mise == nil {
		f.mise = &miseFake{ports: map[string][]commands.ListenedPort{}, forwardErr: map[string]error{},
			lockErr: map[string]error{}, lockStatus: map[string]string{}}
	}
	return f.mise
}

func (f *fake) forwardList(ctx context.Context, ws string) (commands.ForwardListResult, error) {
	mf := f.misef()
	f.note(&mf.fwdCalls, "list "+ws)
	// Lo que había al consultar, aunque cambie mientras espera: una
	// respuesta vieja trae los puertos viejos.
	f.mu.Lock()
	ports := slices.Clone(mf.ports[ws])
	f.mu.Unlock()
	if ports == nil {
		ports = []commands.ListenedPort{}
	}
	if err := f.read(ctx, "ports:"+ws); err != nil {
		return commands.ForwardListResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := mf.forwardErr["list:"+ws]; err != nil {
		return commands.ForwardListResult{}, err
	}
	return commands.ForwardListResult{Workspace: ws, Ports: ports}, nil
}

// liveIn busca el reenvío vivo de port en los puertos del fake.
func (f *fake) liveIn(ws string, port string) *commands.ListenedPort {
	mf := f.misefLocked()
	for i, p := range mf.ports[ws] {
		if strconv.Itoa(int(p.Port)) == port && p.Forward != nil {
			return &mf.ports[ws][i]
		}
	}
	return nil
}

func (f *fake) forwardStop(ctx context.Context, opts commands.ForwardTargetOptions) (commands.ForwardStopResult, error) {
	mf := f.misef()
	f.note(&mf.fwdCalls, "stop "+opts.Workspace+" "+opts.Port)
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.liveIn(opts.Workspace, opts.Port)
	if p == nil {
		return commands.ForwardStopResult{}, cmdErr("forward.not_forwarded", "el "+opts.Port+" de "+opts.Workspace+" no se está reenviando en este host")
	}
	res := commands.ForwardStopResult{Workspace: opts.Workspace, Port: p.Port, Local: p.Forward.Local}
	p.Forward = nil
	return res, nil
}

func (f *fake) forwardOpen(ctx context.Context, opts commands.ForwardTargetOptions) (commands.ForwardOpenResult, error) {
	mf := f.misef()
	f.note(&mf.fwdCalls, "open "+opts.Workspace+" "+opts.Port)
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.liveIn(opts.Workspace, opts.Port)
	if p == nil {
		return commands.ForwardOpenResult{}, cmdErr("forward.not_forwarded", "el "+opts.Port+" no se está reenviando")
	}
	return commands.ForwardOpenResult{Workspace: opts.Workspace, Port: p.Port, URL: commands.LocalURL(p.Forward.Local)}, nil
}

// workspacePort guarda en el fake lo que cambia la ficha de un puerto.
func (f *fake) workspacePort(ctx context.Context, opts commands.WorkspacePortOptions) (commands.WorkspacePortResult, error) {
	mf := f.misef()
	f.mu.Lock()
	defer f.mu.Unlock()
	mf.portEdits = append(mf.portEdits, opts)
	n, err := strconv.Atoi(opts.Port)
	if err != nil || n < 1 || n > 65535 {
		return commands.WorkspacePortResult{}, cmdErr("forward.invalid_port", "puerto "+opts.Port+" inválido: usa un número entre 1 y 65535")
	}
	if !slices.ContainsFunc(mf.ports[opts.Workspace], func(p commands.ListenedPort) bool { return int(p.Port) == n }) {
		// Como la unión de forward --list: un puerto definido aparece
		// aunque no escuche.
		mf.ports[opts.Workspace] = append(mf.ports[opts.Workspace], commands.ListenedPort{Port: uint16(n), Scope: "none", Config: commands.PortConfig{OnAppear: "notify"}})
	}
	changed := true
	for i := range mf.ports[opts.Workspace] {
		p := &mf.ports[opts.Workspace][i]
		if int(p.Port) != n {
			continue
		}
		c := &p.Config
		if opts.Reset {
			*c = commands.PortConfig{OnAppear: "notify"}
		}
		if opts.Label != nil {
			c.Label, c.LabelFrom = *opts.Label, "workspace"
		}
		if opts.Local != nil {
			l, _ := strconv.Atoi(*opts.Local)
			c.Local, c.LocalFrom = uint16(l), "workspace"
		}
		if opts.OnAppear != nil {
			c.OnAppear, c.OnAppearFrom = *opts.OnAppear, "workspace"
		}
		if !opts.Reset && c.InWorkspace && opts.Label == nil && opts.Local == nil && opts.OnAppear == nil {
			changed = false
		}
		c.InWorkspace, c.Declared = !opts.Reset, !opts.Reset
	}
	return commands.WorkspacePortResult{Workspace: opts.Workspace, Port: uint16(n), Changed: changed}, nil
}

func (f *fake) projectEditPorts(ctx context.Context, project string) (commands.PortsEditResult, error) {
	mf := f.misef()
	f.mu.Lock()
	mf.editCalls = append(mf.editCalls, "ports:"+project)
	f.mu.Unlock()
	return commands.PortsEditResult{Project: project, Path: "projects/" + project + "/ports.toml", Status: commands.MiseEditSaved}, nil
}

// projectEditFile edita los servicios o los túneles: lo que da mf.editFile.
func (f *fake) projectEditFile(kind string) func(context.Context, string) (commands.ProjectFileEditResult, error) {
	return func(ctx context.Context, project string) (commands.ProjectFileEditResult, error) {
		mf := f.misef()
		f.note(&mf.editCalls, kind+":"+project)
		f.mu.Lock()
		defer f.mu.Unlock()
		if mf.editFileErr != nil {
			return commands.ProjectFileEditResult{}, mf.editFileErr
		}
		return commands.ProjectFileEditResult{Project: project, Path: "projects/" + project + "/" + kind, Status: commands.MiseEditSaved, Warnings: mf.editFileWarn}, nil
	}
}

func (f *fake) forwardWindow(ctx context.Context, opts commands.ForwardOptions) (commands.ForwardWindowResult, error) {
	mf := f.misef()
	f.note(&mf.fwdCalls, "window "+opts.Workspace+" "+strings.Join(opts.Ports, " "))
	if err := f.wait(ctx, "window:"+opts.Workspace); err != nil {
		return commands.ForwardWindowResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := mf.forwardErr["window:"+opts.Workspace]; err != nil {
		return commands.ForwardWindowResult{}, err
	}
	res := commands.ForwardWindowResult{Workspace: opts.Workspace, Ports: opts.Ports, Terminal: "kitty", Place: commands.ForwardInTab}
	if mf.lastOpenBrowser == nil {
		mf.lastOpenBrowser = map[string]bool{}
	}
	for _, p := range opts.Ports {
		mf.lastOpenBrowser[p] = opts.OpenBrowser
		if l, ok := mf.windowLive[p]; ok {
			n, _ := strconv.Atoi(p)
			res.Live = append(res.Live, commands.LiveForward{Port: uint16(n), Local: l, State: "ready"})
		}
	}
	return res, nil
}

func (f *fake) profileShow(ctx context.Context) (commands.ProfileShowResult, error) {
	if err := f.read(ctx, "profile"); err != nil {
		return commands.ProfileShowResult{}, err
	}
	mf := f.misef()
	f.mu.Lock()
	defer f.mu.Unlock()
	if mf.profileErr != nil {
		return commands.ProfileShowResult{}, mf.profileErr
	}
	res := mf.profile
	res.Tools = slices.Clone(res.Tools)
	res.Dotfiles = slices.Clone(res.Dotfiles)
	res.Persist = slices.Clone(res.Persist)
	if res.Lock.Path == "" {
		res.Lock.Path = "profile/mise.lock"
	}
	return res, nil
}

// lockDone marca fijadas las herramientas: las del proyecto id, o las del
// perfil con id vacío; con f.mu tomado.
func (f *fake) lockDone(id string) {
	fix := func(tools []commands.ProjectTool, lock *commands.ProjectLockState) {
		for i := range tools {
			tools[i].InLock = true
		}
		lock.Exists, lock.Complete = len(tools) > 0, true
	}
	if id == "" {
		fix(f.mise.profile.Tools, &f.mise.profile.Lock)
		return
	}
	for i := range f.projects {
		if f.projects[i].ID == id {
			fix(f.projects[i].Tools, &f.projects[i].Lock)
		}
	}
}

func (f *fake) lockResult(key, id, path string) (commands.LockResult, error) {
	mf := f.misefLocked()
	if err := mf.lockErr[key]; err != nil {
		return commands.LockResult{}, err
	}
	status := mf.lockStatus[key]
	if status == "" {
		status = "updated"
	}
	f.lockDone(id)
	return commands.LockResult{Project: id, Path: path, Status: catalog.LockStatus(status)}, nil
}

func (f *fake) projectLock(ctx context.Context, opts commands.ProjectLockOptions) (commands.LockResult, error) {
	mf := f.misef()
	f.note(&mf.lockCalls, "project "+opts.Project)
	if err := f.wait(ctx, "lock:"+opts.Project); err != nil {
		return commands.LockResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lockResult("project "+opts.Project, opts.Project, "projects/"+opts.Project+"/mise.lock")
}

func (f *fake) profileLock(ctx context.Context, _ commands.ProfileLockOptions) (commands.LockResult, error) {
	mf := f.misef()
	f.note(&mf.lockCalls, "profile")
	if err := f.wait(ctx, "lock:profile"); err != nil {
		return commands.LockResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lockResult("profile", "", "profile/mise.lock")
}

func (f *fake) editMise(ctx context.Context, target string) (commands.MiseEditResult, error) {
	mf := f.misef()
	f.mu.Lock()
	call := target
	if commands.PromptsDisabled(ctx) {
		call += " (sin terminal)"
	}
	mf.editCalls = append(mf.editCalls, call)
	fn := mf.edits
	f.mu.Unlock()
	if fn == nil {
		return commands.MiseEditResult{}, errors.New("el test no preparó la edición")
	}
	return fn(target)
}

func (f *fake) projectEditMise(ctx context.Context, project string) (commands.MiseEditResult, error) {
	return f.editMise(ctx, project)
}

func (f *fake) profileEditMise(ctx context.Context) (commands.MiseEditResult, error) {
	return f.editMise(ctx, "profile")
}

func (f *fake) projectImportMise(ctx context.Context, opts commands.ProjectImportMiseOptions) (commands.MiseImportResult, error) {
	mf := f.misef()
	f.mu.Lock()
	mf.importCalls = append(mf.importCalls, opts)
	mf.lastCeded = !commands.PromptsDisabled(ctx)
	if mf.lastCeded {
		mf.importCeded = append(mf.importCeded, opts.Project)
	}
	fn := mf.imports
	f.mu.Unlock()
	if err := f.wait(ctx, "import:"+opts.Project); err != nil {
		return commands.MiseImportResult{}, err
	}
	if fn == nil {
		return commands.MiseImportResult{}, errors.New("el test no preparó la importación")
	}
	return fn(opts)
}
