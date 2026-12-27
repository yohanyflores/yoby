package tui

import (
	"context"
	"slices"
	"strings"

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
}

func (f *fake) admin() *adminFake {
	if f.adm == nil {
		f.adm = &adminFake{targetInfo: map[string]*fakeTarget{}, identInfo: map[string]*fakeIdent{}, identProjects: map[string][]string{},
			checkRes: map[string]commands.TargetCheckResult{}, checkErrs: map[string]error{}, admErr: map[string]error{}}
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
