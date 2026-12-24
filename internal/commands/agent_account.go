package commands

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/target"
)

// Cuentas de los agentes (ADR-0036): guardar, cambiar, agregar y listar. Las
// credenciales se leen y se escriben en el target; aquí solo hay huellas,
// estados y nombres.

const (
	// accountsLockName es el candado de las cuentas de una raíz. El guion bajo
	// no es válido en un ID.
	accountsLockName = "_agent-accounts"
	// loginPollInterval es cada cuánto se mira si apareció la sesión nueva.
	loginPollInterval = 3 * time.Second
)

// AgentAccountOptions son los parámetros de `yoby agent account save` y `use`.
type AgentAccountOptions struct {
	Agent     string
	Account   string
	Workspace string
	// New es --new, solo en use: agrega la cuenta.
	New bool
	// JSON indica --json: no se espera un inicio de sesión.
	JSON bool
	// Progress recibe las indicaciones mientras se espera; nil las calla.
	Progress io.Writer
	// WaitLogin, solo con New: espera el inicio de sesión aunque no haya una
	// terminal. Lo pide el manager, que no mira stderr; el CLI no lo usa.
	WaitLogin bool
	// SignedOut, solo con New, se llama una vez, después de dejar al agente sin
	// sesión y antes de esperar, con la cuenta anterior (puede no haber) y los
	// otros workspaces que también quedaron sin sesión.
	SignedOut func(AgentAccountResult)
	// OnlyUnsaved, solo en save: si la sesión ya es de una cuenta guardada, no
	// la renombra y devuelve unchanged con su nombre.
	OnlyUnsaved bool
}

// AgentAccountResult es el resultado de `yoby agent account save` y `use`.
type AgentAccountResult struct {
	Agent   string              `json:"agent"`
	Account string              `json:"account"`
	Status  agent.AccountStatus `json:"status"`
	// Previous es la cuenta que estaba en uso o, al renombrar, el nombre viejo.
	Previous  string `json:"previous_account,omitempty"`
	Workspace string `json:"workspace"`
	Target    string `json:"target"`
	Identity  string `json:"identity"`
	// AlsoAffected son los otros workspaces del catálogo a los que `use` también
	// les cambió la sesión: los del mismo perfil y target.
	AlsoAffected []string `json:"also_affected,omitempty"`
	// Notice dice qué hace falta para que el cambio se note en el agente.
	Notice   string   `json:"notice,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// Text devuelve la representación legible del resultado.
func (r AgentAccountResult) Text() string {
	where := fmt.Sprintf("en el perfil %s de %s", r.Identity, r.Target)
	var lines []string
	switch r.Status {
	case agent.AccountSaved:
		lines = append(lines, fmt.Sprintf("Cuenta %s de %s guardada %s.", r.Account, r.Agent, where))
	case agent.AccountUpdated:
		lines = append(lines, fmt.Sprintf("Cuenta %s de %s actualizada %s.", r.Account, r.Agent, where))
	case agent.AccountRenamed:
		lines = append(lines, fmt.Sprintf("La cuenta %s de %s ahora se llama %s %s.", r.Previous, r.Agent, r.Account, where))
	case agent.AccountActivated:
		lines = append(lines, fmt.Sprintf("%s usa la cuenta %s %s.", r.Agent, r.Account, where))
	case agent.AccountUnchanged:
		lines = append(lines, fmt.Sprintf("%s ya usaba la cuenta %s %s.", r.Agent, r.Account, where))
	case agent.AccountSignedOut:
		lines = append(lines, fmt.Sprintf("%s quedó sin sesión %s.", r.Agent, where))
	}
	if line := alsoAffectedText(r.Status, r.AlsoAffected); line != "" {
		lines = append(lines, line)
	}
	if r.Notice != "" {
		lines = append(lines, r.Notice)
	}
	for _, w := range r.Warnings {
		lines = append(lines, "Aviso: "+w)
	}
	return strings.Join(lines, "\n")
}

// alsoAffectedText nombra los otros workspaces que cambiaron, o "" si no hay.
func alsoAffectedText(status agent.AccountStatus, workspaces []string) string {
	if len(workspaces) == 0 {
		return ""
	}
	what := "También cambió en"
	if status == agent.AccountSignedOut {
		what = "También quedó sin sesión en"
	}
	return what + ": " + strings.Join(workspaces, ", ") + "."
}

// AgentAccountEntry es una cuenta guardada en `yoby agent account list`.
type AgentAccountEntry struct {
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Damaged bool   `json:"damaged"`
	// File es el archivo, en el target, de una cuenta dañada.
	File string `json:"file,omitempty"`
}

// AgentAccounts son las cuentas de un agente.
type AgentAccounts struct {
	Agent   string             `json:"agent"`
	Session agent.SessionState `json:"session"`
	// Unsaved dice si la sesión en uso no es de ninguna cuenta guardada.
	Unsaved  bool                `json:"unsaved"`
	Accounts []AgentAccountEntry `json:"accounts"`
}

// AgentAccountListResult es el resultado de `yoby agent account list`.
type AgentAccountListResult struct {
	Workspace string `json:"workspace"`
	Target    string `json:"target"`
	Identity  string `json:"identity"`
	// SharedWith son los otros workspaces del catálogo con el mismo perfil y
	// target, a los que un cambio de cuenta también llega. Nunca es nil.
	SharedWith []string        `json:"shared_with"`
	Agents     []AgentAccounts `json:"agents"`
}

// Text devuelve la representación legible del resultado.
func (r AgentAccountListResult) Text() string {
	lines := []string{fmt.Sprintf("Cuentas del perfil %s en %s:", r.Identity, r.Target)}
	for _, a := range r.Agents {
		lines = append(lines, a.Agent)
		for _, acc := range a.Accounts {
			switch {
			case acc.Active:
				lines = append(lines, "  "+acc.Name+" (activa)")
			case acc.Damaged:
				lines = append(lines, "  "+acc.Name+" (dañada: "+acc.File+")")
			default:
				lines = append(lines, "  "+acc.Name)
			}
		}
		if len(a.Accounts) == 0 {
			lines = append(lines, "  sin cuentas guardadas")
		}
		switch {
		case a.Unsaved:
			lines = append(lines, fmt.Sprintf("  La sesión en uso no está guardada; para guardarla: `yoby agent account save %s <cuenta> --workspace %s`", a.Agent, r.Workspace))
		case a.Session == agent.SessionNone:
			lines = append(lines, "  Sin sesión iniciada")
		case a.Session == agent.SessionInvalid:
			lines = append(lines, "  La sesión en uso está incompleta o no se puede leer")
		case a.Session == agent.SessionUnsupported:
			lines = append(lines, "  La sesión en uso no es de una cuenta (por ejemplo, una clave de API)")
		}
	}
	if len(r.SharedWith) > 0 {
		lines = append(lines, "Un cambio de cuenta vale también en: "+strings.Join(r.SharedWith, ", ")+".")
	}
	return strings.Join(lines, "\n")
}

// accountDeps son los bordes de los comandos de cuentas, para probarlos sin
// terminal, sin esperas y sin conexiones.
type accountDeps struct {
	local localTarget
	// connect se conecta con el target del workspace (connectAnyTarget).
	connect     func(ctx context.Context, resolved target.Resolved, t localTarget) (targetPort, target.Resolved, error)
	interactive func() bool
	// wait espera d, o hasta que ctx termine.
	wait func(ctx context.Context, d time.Duration) error
}

func defaultAccountDeps() accountDeps {
	return accountDeps{
		local:       defaultAgentDeps().localTarget(),
		connect:     connectAnyTarget,
		interactive: clipboard.InteractiveTerminal,
		wait: func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
	}
}

// AgentAccountSave guarda con un nombre la sesión que el agente tiene abierta.
func AgentAccountSave(ctx context.Context, opts AgentAccountOptions) (AgentAccountResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (AgentAccountResult, error) {
		return agentAccountSaveAt(ctx, catalogDir, localFile, opts, defaultAccountDeps())
	})
}

// AgentAccountUse deja activa una cuenta guardada o, con New, agrega una.
func AgentAccountUse(ctx context.Context, opts AgentAccountOptions) (AgentAccountResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (AgentAccountResult, error) {
		return agentAccountUseAt(ctx, catalogDir, localFile, opts, defaultAccountDeps())
	})
}

// AgentAccountList muestra las cuentas del perfil y el target de un workspace.
func AgentAccountList(ctx context.Context, workspace string) (AgentAccountListResult, error) {
	return withDefaultPaths(func(catalogDir, localFile string) (AgentAccountListResult, error) {
		return agentAccountListAt(ctx, catalogDir, localFile, workspace, defaultAccountDeps())
	})
}

// accountSession es la conexión con el target de un workspace, que da el perfil
// y la raíz de las cuentas. No hace falta que el workspace esté en marcha.
type accountSession struct {
	port      targetPort
	workspace catalog.ID
	target    catalog.ID
	scope     agent.AccountScope
	// sharing son los otros workspaces del mismo perfil y target, que usan las
	// mismas cuentas.
	sharing []string
}

// workspacesSharing devuelve, por nombre, los otros workspaces del catálogo con
// el perfil y el target de id.
func workspacesSharing(cat catalog.Catalog, id catalog.ID) []string {
	ws := cat.Workspaces()[id]
	var out []string
	for other, w := range cat.Workspaces() {
		if other != id && w.Identity() == ws.Identity() && w.Target() == ws.Target() {
			out = append(out, other.String())
		}
	}
	slices.Sort(out)
	return out
}

func openAccountSession(ctx context.Context, catalogDir, localFile, workspace string, deps accountDeps) (accountSession, error) {
	cat, wsID, resolved, err := resolveTransferTarget(catalogDir, localFile, workspace)
	if err != nil {
		return accountSession{}, err
	}
	ws := cat.Workspaces()[wsID]
	port, resolved, err := deps.connect(ctx, resolved, deps.local)
	if err != nil {
		return accountSession{}, err
	}
	if err := checkRootAccess(port, resolved.RootDir, agent.AccountsDir(resolved.RootDir)); err != nil {
		_ = port.Close()
		return accountSession{}, err
	}
	return accountSession{port: port, workspace: wsID, target: ws.Target(), sharing: workspacesSharing(cat, wsID),
		scope: agent.AccountScope{Root: resolved.RootDir, Identity: ws.Identity()}}, nil
}

func (s accountSession) observe(agentID string) (agent.Accounts, error) {
	obs, err := s.port.ObserveAgentAccounts(s.scope.Root, s.scope.Identity, agentID)
	if err != nil {
		return obs, accountFailed("no se pudieron leer las cuentas de "+agentID, err)
	}
	return obs, nil
}

// lock toma, esperando, el candado de las cuentas. Va antes de observar: lo que
// se decide vale hasta que se suelta.
func (s accountSession) lock(ctx context.Context) (func(), error) {
	release, err := s.port.LockShared(ctx, s.scope.Root, accountsLockName)
	if err != nil {
		if _, ok := AsError(err); ok {
			return nil, err
		}
		return nil, accountFailed("no se pudo tomar el candado de las cuentas", err)
	}
	return release, nil
}

func accountFailed(what string, err error) *Error {
	return WrapError(CategoryGeneral, "agent.account_failed", what+": "+formatWorkspaceApplyError(err), err)
}

// accountRequest es un pedido sobre una cuenta, ya validado.
type accountRequest struct {
	accountSession
	account catalog.ID
	opts    AgentAccountOptions
	deps    accountDeps
}

// openAccountRequest valida el agente y el nombre antes de conectarse.
func openAccountRequest(ctx context.Context, catalogDir, localFile string, opts AgentAccountOptions, deps accountDeps) (accountRequest, error) {
	if !agent.SupportsAccounts(opts.Agent) {
		return accountRequest{}, NewError(CategoryGeneral, "agent.account_unsupported", fmt.Sprintf(
			"%q no tiene cuentas; se pueden guardar las de %s", opts.Agent, strings.Join(agent.AccountAgents, " y ")))
	}
	name, err := catalog.ParseID(opts.Account)
	if err != nil {
		return accountRequest{}, WrapError(CategoryUsage, "cli.usage", fmt.Sprintf("nombre de cuenta inválido: %v", err), err)
	}
	s, err := openAccountSession(ctx, catalogDir, localFile, opts.Workspace, deps)
	if err != nil {
		return accountRequest{}, err
	}
	s.scope.Agent = opts.Agent
	return accountRequest{accountSession: s, account: name, opts: opts, deps: deps}, nil
}

// command es una orden sobre las cuentas del mismo agente, para sugerirla.
func (r accountRequest) command(verb, account string) string {
	return fmt.Sprintf("`yoby agent account %s %s %s --workspace %s`", verb, r.opts.Agent, account, r.workspace)
}

func (r accountRequest) result(d agent.AccountDecision) AgentAccountResult {
	return AgentAccountResult{Agent: r.opts.Agent, Account: r.account.String(), Status: d.Status, Previous: d.Previous,
		Workspace: r.workspace.String(), Target: r.target.String(), Identity: r.scope.Identity.String()}
}

// refuse traduce una decisión de no hacer nada a su código.
func (r accountRequest) refuse(e *agent.AccountError) *Error {
	fail := func(code, format string, args ...any) *Error {
		return NewError(CategoryGeneral, "agent.account_"+code, fmt.Sprintf(format, args...))
	}
	id := r.opts.Agent
	switch e.Problem {
	case agent.ProblemNoSession:
		return fail("no_session", "%s no tiene una sesión iniciada en el perfil %s de %s: no hay nada que guardar", id, r.scope.Identity, r.target)
	case agent.ProblemExists:
		return fail("exists", "ya hay otra cuenta de %s guardada como %s; elige otro nombre", id, e.Account)
	case agent.ProblemAlreadySaved:
		return fail("exists", "la sesión en uso de %s ya está guardada como %s; para cambiarle el nombre: %s", id, e.Account, r.command("save", "<cuenta>"))
	case agent.ProblemNotFound:
		return fail("not_found", "no hay ninguna cuenta de %s guardada como %s; para agregarla: %s", id, e.Account, r.command("use", e.Account.String()+" --new"))
	case agent.ProblemUnsaved:
		name := "<cuenta>"
		if r.opts.New {
			// Lo normal es que sea la que se quería agregar.
			name = r.account.String()
		}
		return fail("unsaved", "la sesión en uso de %s no está guardada y se perdería; guárdala primero: %s", id, r.command("save", name))
	case agent.ProblemSessionInvalid:
		return fail("invalid", "la sesión en uso de %s está incompleta o no se puede leer (%s); termina de iniciar sesión en %s y repite el comando", id, e.File, id)
	case agent.ProblemAccountInvalid:
		return fail("invalid", "la cuenta %s de %s está dañada y yoby no la reemplaza, porque puede ser la única copia: %s", e.Account, id, e.File)
	case agent.ProblemUnsupported:
		return fail("unsupported", "la sesión en uso de %s no es de una cuenta (por ejemplo, es una clave de API), y yoby solo guarda cuentas de %s", id, strings.Join(agent.AccountAgents, " y "))
	}
	return fail("failed", "%s", e.Error())
}

// decide observa, decide y aplica con el candado tomado. ready es false si la
// decisión fue seguir esperando.
func (r accountRequest) decide(ctx context.Context, fn func(agent.Accounts) (agent.AccountDecision, bool, *agent.AccountError)) (_ AgentAccountResult, ready bool, _ error) {
	release, err := r.lock(ctx)
	if err != nil {
		return AgentAccountResult{}, false, err
	}
	defer release()
	obs, err := r.observe(r.opts.Agent)
	if err != nil {
		return AgentAccountResult{}, false, err
	}
	d, ready, refused := fn(obs)
	if refused != nil {
		return AgentAccountResult{}, true, r.refuse(refused)
	}
	if !ready {
		return AgentAccountResult{}, false, nil
	}
	if err := r.apply(ctx, d.Plan); err != nil {
		return AgentAccountResult{}, true, accountFailed("no se pudo completar el cambio de cuenta", err)
	}
	res := r.result(d)
	if err := r.apply(ctx, d.Label); err != nil {
		if cut := findTransport(err); cut != nil {
			return AgentAccountResult{}, true, cut
		}
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"la cuenta ya cambió, pero %s puede mostrar el nombre de la anterior: %s", r.opts.Agent, formatWorkspaceApplyError(err)))
	}
	return res, true, nil
}

func (r accountRequest) apply(ctx context.Context, p plan.Plan) error {
	if len(p.Steps) == 0 {
		return nil
	}
	return r.port.Apply(ctx, p)
}

// always adapta una decisión que no espera nada.
func always(decide func(agent.Accounts, catalog.ID) (agent.AccountDecision, *agent.AccountError), name catalog.ID) func(agent.Accounts) (agent.AccountDecision, bool, *agent.AccountError) {
	return func(obs agent.Accounts) (agent.AccountDecision, bool, *agent.AccountError) {
		d, err := decide(obs, name)
		return d, true, err
	}
}

func agentAccountSaveAt(ctx context.Context, catalogDir, localFile string, opts AgentAccountOptions, deps accountDeps) (_ AgentAccountResult, err error) {
	defer func() { err = preferTransport(err) }()
	r, err := openAccountRequest(ctx, catalogDir, localFile, opts, deps)
	if err != nil {
		return AgentAccountResult{}, err
	}
	defer r.port.Close()
	// kept es la cuenta en uso que OnlyUnsaved no renombró.
	var kept *catalog.ID
	res, _, err := r.decide(ctx, func(obs agent.Accounts) (agent.AccountDecision, bool, *agent.AccountError) {
		if active, saved := obs.Active(); opts.OnlyUnsaved && saved {
			kept = &active
			return agent.AccountDecision{Status: agent.AccountUnchanged}, true, nil
		}
		d, err := r.scope.DecideSave(obs, r.account)
		return d, true, err
	})
	if err == nil && kept != nil {
		res.Account = kept.String()
	}
	return res, err
}

func agentAccountUseAt(ctx context.Context, catalogDir, localFile string, opts AgentAccountOptions, deps accountDeps) (_ AgentAccountResult, err error) {
	defer func() { err = preferTransport(err) }()
	r, err := openAccountRequest(ctx, catalogDir, localFile, opts, deps)
	if err != nil {
		return AgentAccountResult{}, err
	}
	defer r.port.Close()
	if opts.New {
		return r.addAccount(ctx)
	}
	res, _, err := r.decide(ctx, always(r.scope.DecideUse, r.account))
	if err == nil && res.Status == agent.AccountActivated {
		res.Notice, res.AlsoAffected = switchNotices[opts.Agent], r.sharing
	}
	return res, err
}

// switchNotices dicen, por agente, qué pasa con uno que estaba abierto.
var switchNotices = map[string]string{
	"claude": "Si tienes un claude abierto, toma esta cuenta en el mensaje siguiente, sin reiniciarlo; puede pedir que confirmes el cambio de organización.",
	"codex":  "Si tienes un codex abierto, sigue con la cuenta anterior: ciérralo y retoma la conversación con el `codex resume <ID>` que muestra al salir, o con `codex resume <nombre>` si le pusiste uno con /rename. La lista de `codex resume` solo trae las conversaciones creadas con la cuenta en uso.",
}

// AgentLoginHint dice cómo iniciar la otra sesión de un agente con cuentas.
func AgentLoginHint(agentID string) string { return loginHints[agentID] }

// loginHints dicen, por agente, cómo iniciar la otra sesión.
var loginHints = map[string]string{
	"claude": "Abre claude en un workspace de este perfil, o usa /login en uno abierto, e inicia sesión con la otra cuenta.",
	"codex":  "Cierra los codex abiertos y, en un workspace de este perfil, ejecuta `codex login --device-auth` con la otra cuenta.",
}

// addAccount es `use --new`: guarda la cuenta en uso, deja al agente sin sesión
// y espera a que el usuario inicie la otra para guardarla. Mientras espera no
// tiene el candado y no anota nada: después de un corte manda lo que haya en el
// target.
func (r accountRequest) addAccount(ctx context.Context) (AgentAccountResult, error) {
	res, _, err := r.decide(ctx, always(r.scope.DecideSignOut, r.account))
	if err != nil {
		return AgentAccountResult{}, err
	}
	if res.Previous != "" {
		// Había una sesión, y se quitó también para los otros workspaces.
		res.AlsoAffected = r.sharing
	}
	saveIt := "guárdala con " + r.command("save", r.account.String())
	if !r.opts.WaitLogin && (r.opts.JSON || !r.deps.interactive()) {
		res.Notice = loginHints[r.opts.Agent] + " Después, " + saveIt + "."
		return res, nil
	}
	if r.opts.SignedOut != nil {
		r.opts.SignedOut(res)
	}
	if r.opts.Progress != nil {
		if res.Previous != "" {
			fmt.Fprintf(r.opts.Progress, "La cuenta %s quedó guardada y %s, sin sesión.\n", res.Previous, r.opts.Agent)
		}
		if line := alsoAffectedText(res.Status, res.AlsoAffected); line != "" {
			fmt.Fprintln(r.opts.Progress, line)
		}
		fmt.Fprintf(r.opts.Progress, "%s\nEsperando el inicio de sesión para guardarla como %s (Ctrl+C para dejar de esperar)…\n", loginHints[r.opts.Agent], r.account)
	}
	saved, err := r.waitLogin(ctx)
	if err == nil {
		saved.Previous, saved.AlsoAffected = res.Previous, r.sharing
		return saved, nil
	}
	after := "Si llegas a iniciar la otra sesión, " + saveIt + "."
	if res.Previous != "" {
		after += " Para volver a la anterior: " + r.command("use", res.Previous) + "."
	}
	if ctx.Err() != nil {
		return AgentAccountResult{}, WrapError(CategoryGeneral, "agent.account_failed",
			fmt.Sprintf("se dejó de esperar el inicio de sesión de %s. %s", r.opts.Agent, after), ctx.Err())
	}
	if cut := findTransport(err); cut != nil {
		return AgentAccountResult{}, WrapError(cut.Category, cut.Code, cut.Message+"\n"+after, cut)
	}
	return AgentAccountResult{}, err
}

// waitLogin mira la sesión en uso, sin candado, hasta que aparece una completa.
// Entonces vuelve a observar y decide con el candado tomado.
func (r accountRequest) waitLogin(ctx context.Context) (AgentAccountResult, error) {
	for {
		if err := r.deps.wait(ctx, loginPollInterval); err != nil {
			return AgentAccountResult{}, err
		}
		obs, err := r.observe(r.opts.Agent)
		if err != nil {
			return AgentAccountResult{}, err
		}
		if _, ready, _ := r.scope.DecideArrived(obs, r.account); !ready {
			continue
		}
		res, ready, err := r.decide(ctx, func(obs agent.Accounts) (agent.AccountDecision, bool, *agent.AccountError) {
			return r.scope.DecideArrived(obs, r.account)
		})
		if ready || err != nil {
			return res, err
		}
	}
}

func agentAccountListAt(ctx context.Context, catalogDir, localFile, workspace string, deps accountDeps) (_ AgentAccountListResult, err error) {
	defer func() { err = preferTransport(err) }()
	s, err := openAccountSession(ctx, catalogDir, localFile, workspace, deps)
	if err != nil {
		return AgentAccountListResult{}, err
	}
	defer s.port.Close()
	release, err := s.lock(ctx)
	if err != nil {
		return AgentAccountListResult{}, err
	}
	defer release()
	res := AgentAccountListResult{Workspace: s.workspace.String(), Target: s.target.String(), Identity: s.scope.Identity.String(),
		SharedWith: append([]string{}, s.sharing...)}
	for _, id := range agent.AccountAgents {
		obs, err := s.observe(id)
		if err != nil {
			return AgentAccountListResult{}, err
		}
		scope := s.scope
		scope.Agent = id
		active, saved := obs.Active()
		entry := AgentAccounts{Agent: id, Session: obs.Session.State, Accounts: []AgentAccountEntry{},
			Unsaved: obs.Session.State == agent.SessionComplete && !saved}
		for _, a := range obs.Stored {
			e := AgentAccountEntry{Name: a.Name.String(), Active: saved && a.Name == active, Damaged: a.Damaged}
			if a.Damaged {
				e.File = scope.AccountFile(a.Name)
			}
			entry.Accounts = append(entry.Accounts, e)
		}
		res.Agents = append(res.Agents, entry)
	}
	return res, nil
}
