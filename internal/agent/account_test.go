package agent

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

func accountID(t *testing.T, raw string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func accountScope(t *testing.T, agent string) AccountScope {
	return AccountScope{Root: "/r", Identity: accountID(t, "cliente"), Agent: agent}
}

// world son las huellas guardadas por nombre ("!" es una dañada) y la sesión en
// uso: su huella, "" si no hay, o "?" y "x" si es inválida o no admitida.
type world struct {
	stored  map[string]string
	session string
}

func (w world) observe(t *testing.T) Accounts {
	t.Helper()
	var obs Accounts
	switch w.session {
	case "":
		obs.Session.State = SessionNone
	case "?":
		obs.Session.State = SessionInvalid
	case "x":
		obs.Session.State = SessionUnsupported
	default:
		obs.Session = Session{State: SessionComplete, Print: w.session}
	}
	names := make([]string, 0, len(w.stored))
	for name := range w.stored {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		s := StoredAccount{Name: accountID(t, name), Print: w.stored[name]}
		if s.Print == "!" {
			s.Print, s.Damaged = "", true
		}
		obs.Stored = append(obs.Stored, s)
	}
	return obs
}

// steps describe un plan: «save personal», «rename a b», «activate b»…
func steps(p plan.Plan) string {
	var out []string
	for _, step := range p.Steps {
		switch s := step.(type) {
		case plan.AgentAccountSaveStep:
			out = append(out, "save "+s.Account+"="+s.Session)
		case plan.AgentAccountRenameStep:
			out = append(out, "rename "+s.Account+" "+s.NewAccount+"="+s.Print)
		case plan.AgentAccountActivateStep:
			out = append(out, "activate "+s.Account+"="+s.Print+" sobre "+s.Session)
		case plan.AgentAccountSignOutStep:
			out = append(out, "signout "+s.Account+"="+s.Session)
		case plan.AgentAccountLabelStep:
			out = append(out, "label "+s.Account+"="+s.Print)
		default:
			out = append(out, fmt.Sprintf("%T", step))
		}
	}
	return strings.Join(out, ", ")
}

// apply aplica los n primeros pasos sobre una copia de w, con las mismas
// comprobaciones que hace el target.
func (w world) apply(t *testing.T, p plan.Plan, n int) world {
	t.Helper()
	out := world{stored: map[string]string{}, session: w.session}
	for k, v := range w.stored {
		out.stored[k] = v
	}
	must := func(ok bool) {
		if !ok {
			t.Fatalf("el plan %q no se puede aplicar sobre %+v", steps(p), out)
		}
	}
	for _, step := range p.Steps[:n] {
		switch s := step.(type) {
		case plan.AgentAccountSaveStep:
			prev, exists := out.stored[s.Account]
			must(out.session == s.Session && (!exists || prev == s.Session))
			out.stored[s.Account] = s.Session
		case plan.AgentAccountRenameStep:
			_, exists := out.stored[s.NewAccount]
			must(out.stored[s.Account] == s.Print && !exists)
			delete(out.stored, s.Account)
			out.stored[s.NewAccount] = s.Print
		case plan.AgentAccountActivateStep:
			must(out.stored[s.Account] == s.Print && out.session == s.Session)
			out.session = s.Print
		case plan.AgentAccountSignOutStep:
			must(out.stored[s.Account] == s.Session && out.session == s.Session)
			out.session = ""
		default:
			t.Fatalf("paso inesperado %T", step)
		}
	}
	return out
}

func TestDecideAccounts(t *testing.T) {
	two := map[string]string{"a": "pa", "b": "pb"}
	broken := map[string]string{"a": "pa", "b": "!"}
	cases := []struct {
		name  string
		op    string
		world world
		arg   string

		plan, label string
		status      AccountStatus
		previous    string
		problem     AccountProblem
		account     string
	}{
		// Fila «guardada como A».
		{name: "use B desde A", op: "use", world: world{two, "pa"}, arg: "b", plan: "save a=pa, activate b=pb sobre pa", label: "label b=pb", status: AccountActivated, previous: "a"},
		{name: "new desde A", op: "new", world: world{two, "pa"}, arg: "n", plan: "save a=pa, signout a=pa", status: AccountSignedOut, previous: "a"},
		{name: "save A desde A", op: "save", world: world{two, "pa"}, arg: "a", plan: "save a=pa", status: AccountUpdated},
		{name: "save N desde A", op: "save", world: world{two, "pa"}, arg: "n", plan: "rename a n=pa, save n=pa", status: AccountRenamed, previous: "a"},
		{name: "save B desde A", op: "save", world: world{two, "pa"}, arg: "b", problem: ProblemExists, account: "b"},
		// Fila «guardada como B».
		{name: "use B desde B", op: "use", world: world{two, "pb"}, arg: "b", plan: "save b=pb", label: "label b=pb", status: AccountUnchanged},
		{name: "new desde B", op: "new", world: world{two, "pb"}, arg: "n", plan: "save b=pb, signout b=pb", status: AccountSignedOut, previous: "b"},
		// Fila «no guardada».
		{name: "use B sin guardar", op: "use", world: world{two, "pc"}, arg: "b", problem: ProblemUnsaved},
		{name: "new sin guardar", op: "new", world: world{two, "pc"}, arg: "n", problem: ProblemUnsaved},
		{name: "save N sin guardar", op: "save", world: world{two, "pc"}, arg: "n", plan: "save n=pc", status: AccountSaved},
		{name: "save A sin guardar", op: "save", world: world{two, "pc"}, arg: "a", problem: ProblemExists, account: "a"},
		// Fila «ninguna».
		{name: "use B sin sesión", op: "use", world: world{two, ""}, arg: "b", plan: "activate b=pb sobre ", label: "label b=pb", status: AccountActivated},
		{name: "new sin sesión", op: "new", world: world{two, ""}, arg: "n", status: AccountSignedOut},
		{name: "save sin sesión", op: "save", world: world{two, ""}, arg: "n", problem: ProblemNoSession},
		// Sesión inválida o no admitida.
		{name: "use con sesión inválida", op: "use", world: world{two, "?"}, arg: "b", problem: ProblemSessionInvalid},
		{name: "new con sesión inválida", op: "new", world: world{two, "?"}, arg: "n", problem: ProblemSessionInvalid},
		{name: "save con sesión inválida", op: "save", world: world{two, "?"}, arg: "a", problem: ProblemSessionInvalid},
		{name: "use no admitida", op: "use", world: world{two, "x"}, arg: "b", problem: ProblemUnsupported},
		{name: "new no admitida", op: "new", world: world{two, "x"}, arg: "n", problem: ProblemUnsupported},
		{name: "save no admitida", op: "save", world: world{two, "x"}, arg: "n", problem: ProblemUnsupported},
		// Los nombres se miran antes que la sesión.
		{name: "use inexistente", op: "use", world: world{two, "?"}, arg: "n", problem: ProblemNotFound, account: "n"},
		{name: "use dañada", op: "use", world: world{broken, "?"}, arg: "b", problem: ProblemAccountInvalid, account: "b"},
		{name: "new dañada", op: "new", world: world{broken, "?"}, arg: "b", problem: ProblemAccountInvalid, account: "b"},
		{name: "save dañada", op: "save", world: world{broken, "pc"}, arg: "b", problem: ProblemAccountInvalid, account: "b"},
		{name: "save dañada desde otra", op: "save", world: world{broken, "pa"}, arg: "b", problem: ProblemAccountInvalid, account: "b"},
		{name: "new existente", op: "new", world: world{two, "?"}, arg: "b", problem: ProblemExists, account: "b"},
		{name: "new de la que está en uso", op: "new", world: world{two, "pb"}, arg: "b", problem: ProblemAlreadySaved, account: "b"},
		// La espera.
		{name: "llega otra", op: "arrived", world: world{two, "pc"}, arg: "n", plan: "save n=pc", status: AccountSaved},
		{name: "llega una guardada", op: "arrived", world: world{two, "pa"}, arg: "n", problem: ProblemAlreadySaved, account: "a"},
		{name: "llega y el nombre ya es de otra", op: "arrived", world: world{two, "pc"}, arg: "b", problem: ProblemExists, account: "b"},
		{name: "llega y el nombre está dañado", op: "arrived", world: world{broken, "pc"}, arg: "b", problem: ProblemAccountInvalid, account: "b"},
		{name: "llega una no admitida", op: "arrived", world: world{two, "x"}, arg: "n", problem: ProblemUnsupported},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := accountScope(t, "claude")
			obs := c.world.observe(t)
			arg := accountID(t, c.arg)
			var d AccountDecision
			var err *AccountError
			switch c.op {
			case "save":
				d, err = s.DecideSave(obs, arg)
			case "use":
				d, err = s.DecideUse(obs, arg)
			case "new":
				d, err = s.DecideSignOut(obs, arg)
			case "arrived":
				var ready bool
				if d, ready, err = s.DecideArrived(obs, arg); !ready {
					t.Fatal("la sesión debía estar lista")
				}
			}
			if c.problem != "" {
				if err == nil || err.Problem != c.problem || err.Account.String() != c.account || !reflect.DeepEqual(d, AccountDecision{}) {
					t.Fatalf("decisión = %+v, %+v", d, err)
				}
				switch c.problem {
				case ProblemAccountInvalid:
					if err.File != "/r/user/agent-accounts/cliente/claude/b.json" {
						t.Errorf("archivo = %s", err.File)
					}
				case ProblemSessionInvalid:
					if err.File != "/r/user/identities/cliente/claude/.credentials.json" {
						t.Errorf("archivo = %s", err.File)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %+v", err)
			}
			if steps(d.Plan) != c.plan || steps(d.Label) != c.label || d.Status != c.status || d.Previous != c.previous {
				t.Errorf("decisión = %q, etiqueta %q, %s, antes %q", steps(d.Plan), steps(d.Label), d.Status, d.Previous)
			}
			// El plan se puede aplicar sobre lo observado.
			c.world.apply(t, d.Plan, len(d.Plan.Steps))
		})
	}
}

// Mientras no hay una sesión completa, se sigue esperando.
func TestDecideArrivedWaits(t *testing.T) {
	for _, session := range []string{"", "?"} {
		_, ready, err := accountScope(t, "codex").DecideArrived(world{nil, session}.observe(t), accountID(t, "n"))
		if ready || err != nil {
			t.Errorf("sesión %q: listo %v, %+v", session, ready, err)
		}
	}
}

// Repetir el comando desde lo que deja un corte después de cada paso llega al
// mismo final.
func TestDecideAccountsAfterCut(t *testing.T) {
	s := accountScope(t, "claude")
	ops := map[string]func(Accounts, catalog.ID) (AccountDecision, *AccountError){"save": s.DecideSave, "use": s.DecideUse}
	for _, c := range []struct {
		op, arg, session string
	}{
		{"use", "b", "pa"}, {"use", "b", "pb"}, {"use", "b", ""},
		{"save", "a", "pa"}, {"save", "n", "pa"}, {"save", "n", "pc"},
	} {
		w := world{map[string]string{"a": "pa", "b": "pb"}, c.session}
		arg := accountID(t, c.arg)
		d, err := ops[c.op](w.observe(t), arg)
		if err != nil {
			t.Fatal(err)
		}
		want := w.apply(t, d.Plan, len(d.Plan.Steps))
		for n := range len(d.Plan.Steps) + 1 {
			cut := w.apply(t, d.Plan, n)
			again, err := ops[c.op](cut.observe(t), arg)
			if err != nil {
				t.Fatalf("%+v cortado en %d: %+v", c, n, err)
			}
			if got := cut.apply(t, again.Plan, len(again.Plan.Steps)); !reflect.DeepEqual(got, want) {
				t.Errorf("%+v cortado en %d termina en %+v, esperaba %+v", c, n, got, want)
			}
			if c.op == "use" && steps(again.Label) != "label b=pb" {
				t.Errorf("%+v cortado en %d no repone la etiqueta", c, n)
			}
		}
	}
}

func TestAccountsPerAgent(t *testing.T) {
	d, err := accountScope(t, "codex").DecideUse(world{map[string]string{"b": "pb"}, ""}.observe(t), accountID(t, "b"))
	if err != nil || len(d.Label.Steps) != 0 {
		t.Errorf("codex no tiene etiqueta: %+v, %v", d, err)
	}
	for id, want := range map[string]bool{"claude": true, "codex": true, "opencode": false, "agy": false, "": false} {
		if SupportsAccounts(id) != want {
			t.Errorf("SupportsAccounts(%q) = %v", id, !want)
		}
	}
	for _, id := range AccountAgents {
		if sessionFiles[id] == "" || !slices.Contains(BuiltinIDs, id) {
			t.Errorf("%s: sin archivo de sesión o no es un agente incorporado", id)
		}
	}
	if _, ok := (world{map[string]string{"a": "!"}, "pa"}).observe(t).Active(); ok {
		t.Error("una cuenta dañada no puede estar activa")
	}
}
