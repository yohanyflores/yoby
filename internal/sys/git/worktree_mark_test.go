package git

import (
	"slices"
	"testing"
)

// ADR-0046: la marca distingue una rama de yoby de una creada a mano, y
// DeleteBranchAt solo borra una rama que sigue donde se esperaba.
func TestWorktreeMarkAndDeleteBranch(t *testing.T) {
	ctx := testTargetCtx()
	repo := initLaneTestRepo(t, "main")
	c1 := commitFilesMap(t, repo, map[string]string{"a.txt": "1\n"}, "uno")

	if v, ok, err := ReadWorktreeMark(ctx, repo, "fix"); err != nil || ok || v != "" {
		t.Fatalf("sin marca = (%q, %v, %v)", v, ok, err)
	}
	if err := WriteWorktreeMark(ctx, repo, "fix", "fix"); err != nil {
		t.Fatal(err)
	}
	if err := WriteWorktreeMark(ctx, repo, "Otra", "fix"); err != nil {
		t.Fatal(err)
	}
	if err := WriteWorktreeMark(ctx, repo, "ajena", "otro"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := ReadWorktreeMark(ctx, repo, "fix"); err != nil || !ok || v != "fix" {
		t.Fatalf("con marca = (%q, %v, %v)", v, ok, err)
	}
	marks, err := ListWorktreeMarks(ctx, repo, "fix")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(marks)
	if !slices.Equal(marks, []string{"Otra", "fix"}) {
		t.Errorf("ramas marcadas = %q", marks)
	}
	if err := UnsetWorktreeMark(ctx, repo, "fix"); err != nil {
		t.Fatal(err)
	}
	if err := UnsetWorktreeMark(ctx, repo, "fix"); err != nil {
		t.Fatalf("quitar una marca que no está: %v", err)
	}
	if _, ok, _ := ReadWorktreeMark(ctx, repo, "fix"); ok {
		t.Error("la marca sigue")
	}

	laneGit(t, repo, "branch", "fix")
	c2 := commitFilesMap(t, repo, map[string]string{"a.txt": "2\n"}, "dos")
	if err := DeleteBranchAt(ctx, repo, "fix", c2); err == nil {
		t.Fatal("una rama que no está donde se esperaba no se borra")
	}
	if _, exists, _ := LookupRef(ctx, repo, "refs/heads/fix"); !exists {
		t.Fatal("la rama se borró")
	}
	if err := DeleteBranchAt(ctx, repo, "fix", c1); err != nil {
		t.Fatal(err)
	}
	if _, exists, _ := LookupRef(ctx, repo, "refs/heads/fix"); exists {
		t.Fatal("la rama sigue")
	}
	if err := DeleteBranchAt(ctx, repo, "fix", c1); err != nil {
		t.Fatalf("borrar una rama que ya no está: %v", err)
	}

	if b, err := FirstBranchUnder(ctx, repo, "fix"); err != nil || b != "" {
		t.Fatalf("sin ramas bajo fix/ = %q, %v", b, err)
	}
	laneGit(t, repo, "branch", "fix/otra")
	if b, err := FirstBranchUnder(ctx, repo, "fix"); err != nil || b != "fix/otra" {
		t.Fatalf("rama bajo fix/ = %q, %v", b, err)
	}
	if oid, empty, err := HeadCommit(ctx, repo); err != nil || empty || oid != c2 {
		t.Fatalf("HeadCommit = %q, %v, %v", oid, empty, err)
	}
	vacio := initLaneTestRepo(t, "main")
	if oid, empty, err := HeadCommit(ctx, vacio); err != nil || !empty || oid != "" {
		t.Fatalf("HeadCommit de un repositorio vacío = %q, %v, %v", oid, empty, err)
	}
}
