package agent

import (
	"path/filepath"
	"slices"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Cuentas de los agentes (ADR-0036). El núcleo decide con huellas, estados y
// nombres: nunca recibe el contenido de una credencial.

// claudeID es el único agente que muestra la cuenta desde otro archivo.
const claudeID = "claude"

// sessionFiles son los agentes con cuentas y el archivo de su sesión, solo para
// nombrarlo en los errores.
var sessionFiles = map[string]string{claudeID: ".credentials.json", "codex": "auth.json"}

// AccountAgents son los agentes con cuentas, en el orden de BuiltinIDs.
var AccountAgents = []string{claudeID, "codex"}

// SupportsAccounts dice si el agente tiene cuentas.
func SupportsAccounts(id string) bool { return slices.Contains(AccountAgents, id) }

// SessionState es lo que hay en la sesión en uso de un agente.
type SessionState string

const (
	SessionNone        SessionState = "none"
	SessionComplete    SessionState = "complete"
	SessionUnsupported SessionState = "unsupported"
	SessionInvalid     SessionState = "invalid"
)

// Session es la sesión en uso. Print es la huella de su cuenta, si está completa.
type Session struct {
	State SessionState `json:"state"`
	Print string       `json:"print,omitempty"`
}

// StoredAccount es una cuenta guardada. Una dañada no tiene huella.
type StoredAccount struct {
	Name    catalog.ID `json:"name"`
	Print   string     `json:"print,omitempty"`
	Damaged bool       `json:"damaged,omitempty"`
}

// Accounts es lo observado de las cuentas de un agente en un perfil.
type Accounts struct {
	Session Session         `json:"session"`
	Stored  []StoredAccount `json:"stored,omitempty"`
}

func (a Accounts) find(name catalog.ID) (StoredAccount, bool) {
	for _, s := range a.Stored {
		if s.Name == name {
			return s, true
		}
	}
	return StoredAccount{}, false
}

// Active devuelve la cuenta guardada que tiene la sesión en uso. Se deduce por
// la huella: no se anota en ninguna parte.
func (a Accounts) Active() (catalog.ID, bool) {
	if a.Session.State != SessionComplete {
		return catalog.ID{}, false
	}
	for _, s := range a.Stored {
		if !s.Damaged && s.Print == a.Session.Print {
			return s.Name, true
		}
	}
	return catalog.ID{}, false
}

// AccountScope es dónde viven las cuentas de un agente: la raíz del target y
// el perfil de identidad.
type AccountScope struct {
	Root     string
	Identity catalog.ID
	Agent    string
}

// AccountsDir es la carpeta de las cuentas guardadas. Ningún contenedor la monta.
func AccountsDir(root string) string { return filepath.Join(root, "user", "agent-accounts") }

// AccountFile es el archivo de una cuenta guardada.
func (s AccountScope) AccountFile(name catalog.ID) string {
	return filepath.Join(AccountsDir(s.Root), s.Identity.String(), s.Agent, name.String()+".json")
}

// SessionFile es el archivo de la sesión en uso.
func (s AccountScope) SessionFile() string {
	return filepath.Join(s.Root, "user", "identities", s.Identity.String(), s.Agent, sessionFiles[s.Agent])
}

func (s AccountScope) ref(name catalog.ID) plan.AgentAccountRef {
	return plan.AgentAccountRef{Root: s.Root, Identity: s.Identity.String(), Agent: s.Agent, Account: name.String()}
}

// AccountStatus es el resultado de `yoby agent account save` y `use`.
type AccountStatus string

const (
	AccountSaved     AccountStatus = "saved"
	AccountUpdated   AccountStatus = "updated"
	AccountRenamed   AccountStatus = "renamed"
	AccountActivated AccountStatus = "activated"
	AccountUnchanged AccountStatus = "unchanged"
	AccountSignedOut AccountStatus = "signed_out"
)

// AccountProblem es por qué no se puede guardar o cambiar una cuenta.
type AccountProblem string

const (
	// ProblemNoSession: no hay una sesión que guardar.
	ProblemNoSession AccountProblem = "no_session"
	// ProblemExists: el nombre es de otra cuenta.
	ProblemExists AccountProblem = "exists"
	// ProblemAlreadySaved: la sesión nueva ya está guardada como Account.
	ProblemAlreadySaved AccountProblem = "already_saved"
	ProblemNotFound     AccountProblem = "not_found"
	// ProblemUnsaved: la sesión en uso se perdería al cambiar.
	ProblemUnsaved AccountProblem = "unsaved"
	// ProblemSessionInvalid y ProblemAccountInvalid: File está incompleto o no
	// se puede leer.
	ProblemSessionInvalid AccountProblem = "session_invalid"
	ProblemAccountInvalid AccountProblem = "account_invalid"
	ProblemUnsupported    AccountProblem = "unsupported"
)

// AccountError es una decisión de no hacer nada.
type AccountError struct {
	Problem AccountProblem
	Account catalog.ID
	File    string
}

func (e *AccountError) Error() string { return "cuentas: " + string(e.Problem) }

// AccountDecision es lo que hay que hacer con las cuentas.
type AccountDecision struct {
	// Plan deja la cuenta como se pidió. Puede no tener pasos.
	Plan plan.Plan
	// Label repone lo que el agente muestra como cuenta. Va aparte porque si
	// falla, el cambio ya está hecho.
	Label  plan.Plan
	Status AccountStatus
	// Previous es la cuenta que estaba en uso o, al renombrar, su nombre
	// anterior. Puede estar vacía.
	Previous string
}

// checkStored falla si la cuenta está dañada: puede ser la única copia, así que
// nunca se reemplaza.
func (s AccountScope) checkStored(obs Accounts, name catalog.ID) (exists bool, err *AccountError) {
	stored, ok := obs.find(name)
	if ok && stored.Damaged {
		return true, &AccountError{Problem: ProblemAccountInvalid, Account: name, File: s.AccountFile(name)}
	}
	return ok, nil
}

// checkSession falla si la sesión en uso no se puede guardar ni reemplazar.
func (s AccountScope) checkSession(obs Accounts) *AccountError {
	switch obs.Session.State {
	case SessionNone, SessionComplete:
		return nil
	case SessionUnsupported:
		return &AccountError{Problem: ProblemUnsupported}
	}
	return &AccountError{Problem: ProblemSessionInvalid, File: s.SessionFile()}
}

func (s AccountScope) save(name catalog.ID, print string) plan.Step {
	return plan.AgentAccountSaveStep{AgentAccountRef: s.ref(name), Session: print}
}

func (s AccountScope) label(name catalog.ID, print string) plan.Plan {
	var p plan.Plan
	if s.Agent == claudeID {
		p.Add(plan.AgentAccountLabelStep{AgentAccountRef: s.ref(name), Print: print})
	}
	return p
}

// DecideSave guarda la sesión en uso como name, o le cambia el nombre si ya
// estaba guardada con otro.
func (s AccountScope) DecideSave(obs Accounts, name catalog.ID) (AccountDecision, *AccountError) {
	exists, err := s.checkStored(obs, name)
	if err != nil {
		return AccountDecision{}, err
	}
	if err := s.checkSession(obs); err != nil {
		return AccountDecision{}, err
	}
	if obs.Session.State == SessionNone {
		return AccountDecision{}, &AccountError{Problem: ProblemNoSession}
	}
	active, saved := obs.Active()
	print := obs.Session.Print
	d := AccountDecision{Status: AccountSaved}
	switch {
	case saved && active == name:
		d.Status = AccountUpdated
	case exists:
		return AccountDecision{}, &AccountError{Problem: ProblemExists, Account: name}
	case saved:
		d.Status, d.Previous = AccountRenamed, active.String()
		d.Plan.Add(plan.AgentAccountRenameStep{AgentAccountRef: s.ref(active), NewAccount: name.String(), Print: print})
	}
	d.Plan.Add(s.save(name, print))
	return d, nil
}

// DecideUse deja activa la cuenta name, después de poner al día lo guardado de
// la que está en uso.
func (s AccountScope) DecideUse(obs Accounts, name catalog.ID) (AccountDecision, *AccountError) {
	exists, err := s.checkStored(obs, name)
	if err != nil {
		return AccountDecision{}, err
	}
	if !exists {
		return AccountDecision{}, &AccountError{Problem: ProblemNotFound, Account: name}
	}
	if err := s.checkSession(obs); err != nil {
		return AccountDecision{}, err
	}
	stored, _ := obs.find(name)
	d := AccountDecision{Status: AccountActivated, Label: s.label(name, stored.Print)}
	if obs.Session.State == SessionComplete {
		active, saved := obs.Active()
		if !saved {
			return AccountDecision{}, &AccountError{Problem: ProblemUnsaved}
		}
		if stored.Print == obs.Session.Print {
			d.Status = AccountUnchanged
			d.Plan.Add(s.save(name, stored.Print))
			return d, nil
		}
		d.Previous = active.String()
		d.Plan.Add(s.save(active, obs.Session.Print))
	}
	d.Plan.Add(plan.AgentAccountActivateStep{AgentAccountRef: s.ref(name), Print: stored.Print, Session: obs.Session.Print})
	return d, nil
}

// DecideSignOut prepara el inicio de sesión de una cuenta nueva, name: guarda
// la que está en uso y deja al agente sin sesión.
func (s AccountScope) DecideSignOut(obs Accounts, name catalog.ID) (AccountDecision, *AccountError) {
	exists, err := s.checkStored(obs, name)
	if err != nil {
		return AccountDecision{}, err
	}
	active, saved := obs.Active()
	if exists {
		problem := ProblemExists
		if saved && active == name {
			problem = ProblemAlreadySaved
		}
		return AccountDecision{}, &AccountError{Problem: problem, Account: name}
	}
	if err := s.checkSession(obs); err != nil {
		return AccountDecision{}, err
	}
	d := AccountDecision{Status: AccountSignedOut}
	if obs.Session.State == SessionNone {
		return d, nil
	}
	if !saved {
		return AccountDecision{}, &AccountError{Problem: ProblemUnsaved}
	}
	d.Previous = active.String()
	d.Plan.Add(s.save(active, obs.Session.Print),
		plan.AgentAccountSignOutStep{AgentAccountRef: s.ref(active), Session: obs.Session.Print})
	return d, nil
}

// DecideArrived guarda como name la sesión que apareció mientras se esperaba un
// inicio de sesión. ready es false si todavía no hay una completa. Una cuenta
// que ya estaba guardada es un error: no se renombra.
func (s AccountScope) DecideArrived(obs Accounts, name catalog.ID) (d AccountDecision, ready bool, err *AccountError) {
	switch obs.Session.State {
	case SessionUnsupported:
		return d, true, &AccountError{Problem: ProblemUnsupported}
	case SessionComplete:
	default:
		return d, false, nil
	}
	if active, saved := obs.Active(); saved {
		return d, true, &AccountError{Problem: ProblemAlreadySaved, Account: active}
	}
	d, err = s.DecideSave(obs, name)
	return d, true, err
}
