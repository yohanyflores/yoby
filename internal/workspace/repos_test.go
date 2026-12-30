package workspace

import (
	"reflect"
	"testing"
)

func TestReposFromReview(t *testing.T) {
	got := ReposFromReview([]CheckoutWork{
		{Repository: "api", Path: "repositories/api", Branch: "main", Changes: 1, Stashes: 1,
			Unpushed: []UnpushedWork{{Branch: "vieja", Commits: 1, OtherBranch: true}}},
		{Repository: "web", Path: "repositories/web", Unreviewed: "no es un repositorio de Git"},
		{Repository: "api", Lane: "fix", Path: "lanes/fix/api", Branch: "lane/fix",
			Unpushed: []UnpushedWork{{Branch: "lane/fix", Commits: 2}}},
		{Repository: "api", Worktree: "fix-login", Path: "worktrees/fix-login/api", Branch: "fix-login",
			Unpushed: []UnpushedWork{{Branch: "fix-login", Commits: 1}}},
		{Repository: "api", Worktree: "suelto", Path: "worktrees/suelto/api", Detached: true,
			Unpushed: []UnpushedWork{{Commits: 2}}},
	})
	want := []RepoStatus{
		{Repository: "api", Stashes: 1,
			Checkouts: []CheckoutStatus{
				{Name: "api", Path: "repositories/api", Branch: "main", Changes: 1},
				{Name: "fix-login/api", Worktree: "fix-login", Path: "worktrees/fix-login/api", Branch: "fix-login", Unpushed: 1},
				{Name: "suelto/api", Worktree: "suelto", Path: "worktrees/suelto/api", Detached: true, Unpushed: 2},
			},
			OtherBranches: []UnpushedWork{{Branch: "vieja", Commits: 1, OtherBranch: true}, {Branch: "lane/fix", Commits: 2, OtherBranch: true}},
		},
		{Repository: "web", Checkouts: []CheckoutStatus{{Name: "web", Path: "repositories/web", Unreviewed: "no es un repositorio de Git"}}, OtherBranches: []UnpushedWork{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReposFromReview =\n%+v\nquería\n%+v", got, want)
	}
	if got := ReposFromReview(nil); got == nil || len(got) != 0 {
		t.Errorf("sin checkouts = %#v, quería una lista vacía", got)
	}
}
