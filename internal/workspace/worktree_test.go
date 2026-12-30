package workspace

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

func worktreeInput(repos ...WorktreeRepoState) WorktreeCreateInput {
	ws, _ := catalog.ParseID("api-fix")
	name, _ := catalog.ParseID("fix-login")
	return WorktreeCreateInput{RootDir: "/r", WorkspaceID: ws, WorkspaceDir: "/r/workspaces/api-fix", Name: name, Repos: repos}
}

func clonedRepo(name, head string) WorktreeRepoState {
	return WorktreeRepoState{Name: name, RepoDir: "/r/workspaces/api-fix/repositories/" + name, Cloned: true, Head: head}
}

func requireWorktreeCode(t *testing.T, err error, code string) {
	t.Helper()
	var we *WorktreeError
	if !errors.As(err, &we) || we.Code != code {
		t.Fatalf("error = %v, quería %s", err, code)
	}
}

// ADR-0046: en cada repositorio, la marca antes de la rama, que parte de su
// commit actual.
func TestPlanWorktreeCreate(t *testing.T) {
	got, err := PlanWorktreeCreate(worktreeInput(clonedRepo("api", "aaa"), clonedRepo("web", "bbb")))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Dir.Steps) != 1 || got.Dir.Steps[0] != (plan.AnchoredMkdirStep{Root: "/r", Rel: "workspaces/api-fix/worktrees/fix-login", Perm: 0o755}) {
		t.Errorf("plan de la carpeta = %+v", got.Dir.Steps)
	}
	want := []plan.Step{
		plan.GitWorktreeMarkStep{RepoDir: "/r/workspaces/api-fix/repositories/api", Branch: "fix-login", Worktree: "fix-login"},
		plan.GitWorktreeAddStep{RepoDir: "/r/workspaces/api-fix/repositories/api", WorktreeDir: "/r/workspaces/api-fix/worktrees/fix-login/api", Branch: "fix-login", CreateBranch: true, StartCommit: "aaa"},
		plan.GitWorktreeMarkStep{RepoDir: "/r/workspaces/api-fix/repositories/web", Branch: "fix-login", Worktree: "fix-login"},
		plan.GitWorktreeAddStep{RepoDir: "/r/workspaces/api-fix/repositories/web", WorktreeDir: "/r/workspaces/api-fix/worktrees/fix-login/web", Branch: "fix-login", CreateBranch: true, StartCommit: "bbb"},
	}
	if len(got.Git.Steps) != len(want) {
		t.Fatalf("plan de Git = %+v", got.Git.Steps)
	}
	for i := range want {
		if got.Git.Steps[i] != want[i] {
			t.Errorf("paso %d = %+v, quería %+v", i, got.Git.Steps[i], want[i])
		}
	}
	if len(got.Checkouts) != 2 || got.Checkouts[1].Repository != "web" || got.Checkouts[1].Start != "bbb" {
		t.Errorf("checkouts = %+v", got.Checkouts)
	}
}

func TestPlanWorktreeCreateRefuses(t *testing.T) {
	marked := clonedRepo("api", "aaa")
	marked.Marks = []string{"fix-login"}
	branch := clonedRepo("web", "bbb")
	branch.BranchExists = true
	blocking := clonedRepo("api", "aaa")
	blocking.Blocking = "fix-login/otra"
	dir := worktreeInput(clonedRepo("api", "aaa"))
	dir.DirExists = true
	for name, tc := range map[string]struct {
		in   WorktreeCreateInput
		code string
	}{
		"sin repositorios":        {worktreeInput(), "worktree.no_repositories"},
		"falta un clon":           {worktreeInput(clonedRepo("api", "aaa"), WorktreeRepoState{Name: "web"}), "worktree.missing_repository"},
		"repositorio sin commits": {worktreeInput(clonedRepo("api", "aaa"), WorktreeRepoState{Name: "web", Cloned: true, Empty: true}), "worktree.empty_repository"},
		"restos: una marca":       {worktreeInput(marked, clonedRepo("web", "bbb")), "worktree.exists"},
		"restos: la carpeta":      {dir, "worktree.exists"},
		"rama a mano":             {worktreeInput(clonedRepo("api", "aaa"), branch), "worktree.branch_exists"},
		"rama como prefijo":       {worktreeInput(blocking), "worktree.branch_exists"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := PlanWorktreeCreate(tc.in)
			requireWorktreeCode(t, err, tc.code)
		})
	}
	_, err := ParseWorktreeName("Fix_Login")
	requireWorktreeCode(t, err, "worktree.invalid_name")
}

func TestBuildWorktreeList(t *testing.T) {
	ws := "/r/workspaces/api-fix"
	repo := func(name string, marks map[string]string, branches map[string]bool, wts ...WorktreeRegistration) WorktreeListRepo {
		return WorktreeListRepo{Name: name, RepoDir: ws + "/repositories/" + name, Cloned: true, Marks: marks, Branches: branches, Worktrees: wts}
	}
	in := WorktreeListInput{
		WorkspaceDir: ws,
		Repos: []WorktreeListRepo{
			repo("api",
				map[string]string{"fix-login": "fix-login", "corte": "corte", "a-medias": "a-medias"},
				map[string]bool{"fix-login": true, "a-medias": true},
				WorktreeRegistration{Path: ws + "/worktrees/fix-login/api", Branch: "fix-login"},
				WorktreeRegistration{Path: ws + "/repositories/api", Branch: "main"}),
			repo("web",
				map[string]string{"fix-login": "fix-login"},
				map[string]bool{"fix-login": true},
				WorktreeRegistration{Path: ws + "/worktrees/fix-login/web", Branch: "fix-login"}),
		},
		Dirs: []WorktreeDirEntry{
			{Name: "fix-login", IsDir: true, Entries: []string{"api", "web"}},
			{Name: "a-medias", IsDir: true, Entries: []string{"api"}},
			{Name: "ajena", IsDir: true, Entries: []string{"notas"}},
		},
		Sessions: map[string]ZellijSessionState{"fix-login": SessionAlive},
	}
	got := BuildWorktreeList(in)
	byName := map[string]WorktreeSummary{}
	var names []string
	for _, s := range got {
		byName[s.Name] = s
		names = append(names, s.Name)
	}
	if want := []string{"a-medias", "ajena", "corte", "fix-login"}; !slicesEqual(names, want) {
		t.Fatalf("nombres = %q, quería %q", names, want)
	}
	if s := byName["fix-login"]; !s.Complete || s.Session != "alive" || len(s.Repositories) != 2 || !s.Repositories[1].Checkout {
		t.Errorf("fix-login = %+v", s)
	}
	// Una carpeta con un .git a medias: está en la carpeta pero no
	// registrada.
	if s := byName["a-medias"]; s.Complete || s.Session != "absent" {
		t.Errorf("a-medias = %+v", s)
	}
	// Corte antes de la rama: solo la marca.
	if s := byName["corte"]; s.Complete || s.Repositories[0].Branch || !s.Repositories[0].Marked {
		t.Errorf("corte = %+v", s)
	}
	if s := byName["ajena"]; s.Complete || len(s.Missing) == 0 {
		t.Errorf("ajena = %+v", s)
	}
	in.Sessions = nil
	if s := BuildWorktreeList(in)[3]; s.Session != "unknown" {
		t.Errorf("con el contenedor apagado, la sesión = %q", s.Session)
	}
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestWorktreeDeleteInputAndPlan(t *testing.T) {
	name, _ := catalog.ParseID("fix")
	root, ws := "/r", "/r/workspaces/api-fix"
	wt := ws + "/worktrees/fix"
	in := WorktreeDeleteInput{
		Name: name, RootDir: root, WorkspaceDir: ws,
		Dir: &WorktreeDirEntry{Name: "fix", IsDir: true, Entries: []string{"api", "web", ".deleting-db"}},
		Repos: []WorktreeDeleteRepo{
			{Name: "api", RepoDir: ws + "/repositories/api", Cloned: true, Marked: true, BranchOID: "a1", DirExists: true,
				Registered: &WorktreeRegistration{Path: wt + "/api", Branch: "fix"}},
			// Un resto: carpeta sin registro, rama sin crear.
			{Name: "web", RepoDir: ws + "/repositories/web", Cloned: true, Marked: true, DirExists: true},
			// Lo apartado por un borrado cortado, y la rama ya borrada.
			{Name: "db", RepoDir: ws + "/repositories/db", Cloned: true, Marked: true},
			// Sin nada: ni marca ni carpeta.
			{Name: "docs", RepoDir: ws + "/repositories/docs", Cloned: true, BranchOID: "d1"},
		},
	}
	if !in.Found() || len(in.Diverged()) != 0 {
		t.Fatalf("found = %v, diverged = %v", in.Found(), in.Diverged())
	}
	p := PlanWorktreeDelete(in, true)
	want := WorktreeDeletePlan{}
	want.Checkouts.Add(plan.GitWorktreeRemoveStep{RepoDir: ws + "/repositories/api", WorktreeDir: wt + "/api", Force: true})
	want.Leftovers.Add(
		plan.DiscardDirStep{Root: root, Rel: "workspaces/api-fix/worktrees/fix", Name: "web", Aside: ".deleting-web"},
		plan.DiscardDirStep{Root: root, Rel: "workspaces/api-fix/worktrees/fix", Name: "db", Aside: ".deleting-db"},
	)
	want.Branches.Add(
		plan.GitBranchDeleteStep{RepoDir: ws + "/repositories/api", Branch: "fix", ExpectedCommit: "a1"},
		plan.GitWorktreeUnmarkStep{RepoDir: ws + "/repositories/api", Branch: "fix"},
		plan.GitWorktreeUnmarkStep{RepoDir: ws + "/repositories/web", Branch: "fix"},
		plan.GitWorktreeUnmarkStep{RepoDir: ws + "/repositories/db", Branch: "fix"},
	)
	want.Dir.Add(plan.AnchoredRmdirStep{Root: root, Rel: "workspaces/api-fix/worktrees/fix"})
	if !reflect.DeepEqual(p, want) {
		t.Errorf("plan =\n%+v\nquería\n%+v", p, want)
	}

	// Divergencias.
	in.Repos[0].Registered.Branch = "otra"
	in.Repos[3].DirExists = true
	in.Repos[3].Elsewhere = ws + "/repositories/docs"
	in.Dir.Entries = append(in.Dir.Entries, "docs", "notas")
	got := in.Diverged()
	for _, w := range []string{"api: su checkout está en la rama otra", "docs: worktrees/fix/docs no es un worktree de yoby",
		"docs: la rama fix está activa en " + ws + "/repositories/docs", "worktrees/fix/notas no es un repositorio del proyecto"} {
		if !slices.Contains(got, w) {
			t.Errorf("falta %q en %q", w, got)
		}
	}
	// Nada: no existe.
	if (WorktreeDeleteInput{Name: name, Repos: []WorktreeDeleteRepo{{Name: "api", BranchOID: "x"}}}).Found() {
		t.Error("una rama sin marca no es un worktree")
	}
}
