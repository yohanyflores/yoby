package workspace

import (
	"slices"
	"testing"
)

func TestCheckoutWorkAtRisk(t *testing.T) {
	cases := []struct {
		name  string
		work  CheckoutWork
		label string
		risks []string
	}{
		{"limpio con ignorados", CheckoutWork{Repository: "api", Path: "repositories/api", Ignored: 4}, "api", nil},
		{"cambios", CheckoutWork{Repository: "api", Path: "repositories/api", Changes: 3}, "api", []string{"3 archivos sin commitear"}},
		{"ocultos", CheckoutWork{Repository: "api", Path: "repositories/api", Hidden: 1}, "api",
			[]string{"1 archivo marcado en el índice para ocultar sus cambios"}},
		{"commits y stash", CheckoutWork{Repository: "web", Path: "repositories/web", Stashes: 1,
			Unpushed: []UnpushedWork{{Branch: "arreglo-login", Commits: 2}, {Commits: 1}}}, "web",
			[]string{"2 commits de arreglo-login sin subir", "1 commit de un HEAD separado sin subir", "1 stash"}},
		{"lane", CheckoutWork{Repository: "api", Lane: "fix-login", Path: "lanes/fix-login/api", Changes: 1},
			"api (lane fix-login)", []string{"1 archivo sin commitear"}},
		{"worktree de worktrees/", CheckoutWork{Repository: "api", Worktree: "arreglo", Path: "worktrees/arreglo/api", Stashes: 1},
			"api (worktree arreglo)", []string{"1 stash"}},
		{"worktree de worktrees/ en otra ruta", CheckoutWork{Repository: "api", Worktree: "arreglo", Path: "worktrees/otro/api", Changes: 1},
			"api (worktree arreglo) (worktrees/otro/api)", []string{"1 archivo sin commitear"}},
		{"worktree dentro del repositorio", CheckoutWork{Repository: "api", Path: "repositories/api/.wt/x", Changes: 1},
			"api (repositories/api/.wt/x)", []string{"1 archivo sin commitear"}},
		{"no revisado", CheckoutWork{Repository: "api", Path: "repositories/api", Unreviewed: "está dañado"}, "api",
			[]string{"no se pudo revisar entero: está dañado"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.work.Risks(); !slices.Equal(got, tc.risks) {
				t.Errorf("Risks = %q, esperaba %q", got, tc.risks)
			}
			if got := tc.work.AtRisk(); got != (len(tc.risks) > 0) {
				t.Errorf("AtRisk = %v", got)
			}
			if got := tc.work.Label(); got != tc.label {
				t.Errorf("Label = %q, esperaba %q", got, tc.label)
			}
			// Un solo checkout en riesgo alcanza; lo demás no cuenta.
			review := WorkReview{Checkouts: []CheckoutWork{{Repository: "z"}, tc.work}, Inbox: 3, Sandbox: true, Services: true, Leftover: true}
			if review.AtRisk() != tc.work.AtRisk() {
				t.Errorf("WorkReview.AtRisk = %v", review.AtRisk())
			}
		})
	}
}

// La tabla completa de la confirmación (spec workspaces, «Confirmación del
// borrado» y «Borrado sin preguntar»). --discard-work sin --yes es un error de
// uso, que se rechaza antes.
func TestDecideDelete(t *testing.T) {
	cases := []struct {
		name   string
		atRisk bool
		mode   DeleteMode
		want   DeleteDecision
	}{
		{name: "terminal, a salvo", mode: DeleteMode{Interactive: true}, want: DeleteAskYes},
		{name: "terminal, en riesgo", atRisk: true, mode: DeleteMode{Interactive: true}, want: DeleteAskName},
		{name: "terminal --yes, a salvo", mode: DeleteMode{Interactive: true, Yes: true}, want: DeleteProceed},
		{name: "terminal --yes, en riesgo", atRisk: true, mode: DeleteMode{Interactive: true, Yes: true}, want: DeleteAskName},
		{name: "terminal --yes --discard-work, a salvo", mode: DeleteMode{Interactive: true, Yes: true, Discard: true}, want: DeleteProceed},
		{name: "terminal --yes --discard-work, en riesgo", atRisk: true, mode: DeleteMode{Interactive: true, Yes: true, Discard: true}, want: DeleteProceed},
		{name: "sin terminal, a salvo", want: DeleteReport},
		{name: "sin terminal, en riesgo", atRisk: true, want: DeleteReport},
		{name: "sin terminal --yes, a salvo", mode: DeleteMode{Yes: true}, want: DeleteProceed},
		{name: "sin terminal --yes, en riesgo", atRisk: true, mode: DeleteMode{Yes: true}, want: DeleteRefuse},
		{name: "sin terminal --yes --discard-work, a salvo", mode: DeleteMode{Yes: true, Discard: true}, want: DeleteProceed},
		{name: "sin terminal --yes --discard-work, en riesgo", atRisk: true, mode: DeleteMode{Yes: true, Discard: true}, want: DeleteProceed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DecideDelete(tc.atRisk, tc.mode); got != tc.want {
				t.Errorf("DecideDelete = %v, esperaba %v", got, tc.want)
			}
		})
	}
}

func TestHostCheckoutPath(t *testing.T) {
	const repos, lanes, wts = "/r/workspaces/w/repositories", "/r/workspaces/w/lanes", "/r/workspaces/w/worktrees"
	for in, want := range map[string][2]string{
		repos + "/api":                     {repos + "/api", "repositories/api"},
		"/workspace/repositories/api/.w/x": {repos + "/api/.w/x", "repositories/api/.w/x"},
		"/workspace/lanes/fix/api":         {lanes + "/fix/api", "lanes/fix/api"},
		"/workspace/worktrees/fix/api":     {wts + "/fix/api", "worktrees/fix/api"},
		wts + "/fix/web":                   {wts + "/fix/web", "worktrees/fix/web"},
		"/workspace/sandbox/x":             {},
		repos:                              {},
		repos + "/../../otro/api":          {},
	} {
		host, rel, ok := HostCheckoutPath(in, repos, lanes, wts)
		if ok != (want[0] != "") || host != want[0] || rel != want[1] {
			t.Errorf("HostCheckoutPath(%q) = %q, %q, %v", in, host, rel, ok)
		}
	}
}
