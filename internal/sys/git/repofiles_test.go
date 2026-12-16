package git

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func initTestRepoForFiles(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = filepath.Clean(resolved)
	}
	gitOutput(t, dir, "init", "-b", "main")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitOutput(t, dir, "add", ".")
	gitOutput(t, dir, "commit", "-m", "inicial")
	return dir, gitOutput(t, dir, "rev-parse", "HEAD")
}

func TestResolveWorktreeAdminDirConfinement(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repoA, headA := initTestRepoForFiles(t, map[string]string{"a.txt": "a\n"})
	repoB, headB := initTestRepoForFiles(t, map[string]string{"b.txt": "b\n"})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "sentinel.txt"), []byte("no-tocar\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Crear un worktree real en repoB para intentar secuestrar su registro desde repoA.
	wtB := filepath.Join(t.TempDir(), "wt-b")
	if err := WorktreeAdd(ctx, WorktreeAddOptions{
		RepoDir:      repoB,
		WorktreeDir:  wtB,
		Branch:       "lane/b",
		CreateBranch: true,
		StartCommit:  headB,
	}); err != nil {
		t.Fatalf("WorktreeAdd repoB: %v", err)
	}
	adminBDir := filepath.Join(repoB, ".git", "worktrees", "wt-b")
	if _, err := os.Stat(adminBDir); err != nil {
		t.Fatalf("esperaba registro administrativo en %s: %v", adminBDir, err)
	}

	t.Run("gitdir apuntando a otro repositorio es rechazado y no se lee ni borra", func(t *testing.T) {
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-other-repo")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+adminBDir+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if _, err := resolveWorktreeAdminDir(repoA, fakeWT); err == nil {
			t.Fatalf("resolveWorktreeAdminDir debía rechazar gitdir de otro repo (%s)", adminBDir)
		}
		if _, err := PinWorktreeIdentity(ctx, repoA, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar gitdir de otro repo")
		}
		if _, err := os.Stat(adminBDir); err != nil {
			t.Fatalf("el registro de repoB no debía haberse borrado: %v", err)
		}
	})

	t.Run("gitdir apuntando fuera de las raíces es rechazado y no se borra", func(t *testing.T) {
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-outside")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+outside+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if _, err := resolveWorktreeAdminDir(repoA, fakeWT); err == nil {
			t.Fatalf("resolveWorktreeAdminDir debía rechazar gitdir fuera de worktrees/")
		}
		if _, err := PinWorktreeIdentity(ctx, repoA, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar gitdir fuera de worktrees/")
		}
		if _, err := os.Stat(filepath.Join(outside, "sentinel.txt")); err != nil {
			t.Fatalf("la carpeta externa no debía haberse tocado: %v", err)
		}
	})

	t.Run("gitdir relativo que escapa con .. o apunta a .git directo es rechazado", func(t *testing.T) {
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-escape")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		relToGit, err := filepath.Rel(fakeWT, filepath.Join(repoA, ".git"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+relToGit+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveWorktreeAdminDir(repoA, fakeWT); err == nil {
			t.Fatalf("resolveWorktreeAdminDir debía rechazar gitdir apuntando a .git sin worktrees/<nombre>")
		}

		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+filepath.Join(repoA, ".git", "worktrees", "..", "objects")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveWorktreeAdminDir(repoA, fakeWT); err == nil {
			t.Fatalf("resolveWorktreeAdminDir debía rechazar gitdir con .. que escapa de worktrees/")
		}
	})

	t.Run("archivo .git sustituido por enlace simbólico es rechazado con O_NOFOLLOW", func(t *testing.T) {
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-symlink-gitfile")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		realFile := filepath.Join(t.TempDir(), "gitfile")
		if err := os.WriteFile(realFile, []byte("gitdir: "+filepath.Join(repoA, ".git", "worktrees", "x")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realFile, filepath.Join(fakeWT, ".git")); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveWorktreeAdminDir(repoA, fakeWT); err == nil {
			t.Fatalf("resolveWorktreeAdminDir debía rechazar .git como enlace simbólico")
		}
		if _, err := PinWorktreeIdentity(ctx, repoA, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar .git como enlace simbólico")
		}
	})

	t.Run("registro bajo .git/worktrees reemplazado por enlace simbólico es rechazado", func(t *testing.T) {
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-symlink-admin")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		wtRoot := filepath.Join(repoA, ".git", "worktrees")
		if err := os.MkdirAll(wtRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		symAdmin := filepath.Join(wtRoot, "evil")
		if err := os.Symlink(outside, symAdmin); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+symAdmin+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := PinWorktreeIdentity(ctx, repoA, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar registro administrativo que es enlace simbólico")
		}
		if _, err := os.Stat(filepath.Join(outside, "sentinel.txt")); err != nil {
			t.Fatalf("la carpeta externa no debía haberse tocado: %v", err)
		}
		_ = os.Remove(symAdmin)
	})

	t.Run("B1-B3: gitdir con más de un componente bajo .git/worktrees es rechazado", func(t *testing.T) {
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-nested")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		nestedAdmin := filepath.Join(repoA, ".git", "worktrees", "sub", "nested")
		if err := os.MkdirAll(nestedAdmin, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(repoA, ".git", "worktrees", "sub")) })
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+nestedAdmin+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveWorktreeAdminDir(repoA, fakeWT); err == nil {
			t.Fatalf("resolveWorktreeAdminDir debía exigir un único componente bajo .git/worktrees/")
		}
		if _, err := PinWorktreeIdentity(ctx, repoA, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar más de un componente bajo .git/worktrees/")
		}
	})

	t.Run("B1-B4: .git/worktrees como enlace intermedio es rechazado al fijar", func(t *testing.T) {
		repoLinkWT, _ := initTestRepoForFiles(t, map[string]string{"x.txt": "x\n"})
		fakeAdmin := filepath.Join(outside, "wt-entry")
		if err := os.MkdirAll(fakeAdmin, 0o755); err != nil {
			t.Fatal(err)
		}
		wtRoot := filepath.Join(repoLinkWT, ".git", "worktrees")
		if err := os.Symlink(outside, wtRoot); err != nil {
			t.Fatal(err)
		}
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-mid-symlink")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+filepath.Join(wtRoot, "wt-entry")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := PinWorktreeIdentity(ctx, repoLinkWT, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar .git/worktrees como enlace intermedio")
		}
		if _, err := os.Stat(filepath.Join(outside, "sentinel.txt")); err != nil {
			t.Fatalf("la carpeta externa no debía haberse tocado: %v", err)
		}
	})

	t.Run("B1-B4: .git del repo como enlace simbólico es rechazado al fijar", func(t *testing.T) {
		repoLinkGit, _ := initTestRepoForFiles(t, map[string]string{"y.txt": "y\n"})
		extGit := filepath.Join(t.TempDir(), "ext-git")
		if err := os.MkdirAll(filepath.Join(extGit, "worktrees", "wt-entry"), 0o755); err != nil {
			t.Fatal(err)
		}
		repoGit := filepath.Join(repoLinkGit, ".git")
		if err := os.RemoveAll(repoGit); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(extGit, repoGit); err != nil {
			t.Fatal(err)
		}
		fakeWT := filepath.Join(t.TempDir(), "fake-wt-repo-git-symlink")
		if err := os.MkdirAll(fakeWT, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeWT, ".git"), []byte("gitdir: "+filepath.Join(repoGit, "worktrees", "wt-entry")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := PinWorktreeIdentity(ctx, repoLinkGit, fakeWT); err == nil {
			t.Fatalf("PinWorktreeIdentity debía rechazar .git del repo como enlace simbólico")
		}
	})

	t.Run("worktree válido se fija y se revierte de forma confinada", func(t *testing.T) {
		wtA := filepath.Join(t.TempDir(), "wt-a")
		if err := WorktreeAdd(ctx, WorktreeAddOptions{
			RepoDir:      repoA,
			WorktreeDir:  wtA,
			Branch:       "lane/a",
			CreateBranch: true,
			StartCommit:  headA,
		}); err != nil {
			t.Fatalf("WorktreeAdd repoA: %v", err)
		}
		handle, err := PinWorktreeIdentity(ctx, repoA, wtA)
		if err != nil {
			t.Fatalf("PinWorktreeIdentity válido: %v", err)
		}
		defer func() { _ = ReleaseWorktreePin(ctx, handle) }()

		if err := UndoWorktreeAdd(ctx, UndoWorktreeAddOptions{
			RepoDir:      repoA,
			WorktreeDir:  wtA,
			Branch:       "lane/a",
			DeleteBranch: true,
			ExpectedOID:  headA,
			PinHandle:    handle,
		}); err != nil {
			t.Fatalf("UndoWorktreeAdd: %v", err)
		}
		if _, err := os.Stat(wtA); !os.IsNotExist(err) {
			t.Fatalf("wtA debía haber sido retirado, stat=%v", err)
		}
		if _, err := os.Stat(adminBDir); err != nil {
			t.Fatalf("el registro de repoB debía seguir intacto: %v", err)
		}
	})
}

func TestWriteIndexTreeAndReadIndexHash(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repoDir, _ := initTestRepoForFiles(t, map[string]string{"a.txt": "v1\n"})
	headTree := gitOutput(t, repoDir, "rev-parse", "HEAD^{tree}")

	indexPath := filepath.Join(repoDir, ".git", "index")
	rawBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	wantHashSum := sha256.Sum256(rawBefore)
	wantHash := hex.EncodeToString(wantHashSum[:])

	gotHash, exists, err := ReadIndexHash(ctx, repoDir)
	if err != nil {
		t.Fatalf("ReadIndexHash: %v", err)
	}
	if !exists || gotHash != wantHash {
		t.Fatalf("ReadIndexHash = (%q, %v), quería (%q, true)", gotHash, exists, wantHash)
	}

	gotTree, err := WriteIndexTree(ctx, repoDir)
	if err != nil {
		t.Fatalf("WriteIndexTree limpio: %v", err)
	}
	if gotTree != headTree {
		t.Fatalf("WriteIndexTree limpio = %q, quería %q", gotTree, headTree)
	}

	// Preparar un cambio en el índice: WriteIndexTree debe reflejar el árbol
	// real del índice copiado sin alterar .git/index ni su hash.
	if err := os.WriteFile(filepath.Join(repoDir, "staged.txt"), []byte("nuevo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOutput(t, repoDir, "add", "staged.txt")

	rawStaged, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	stagedSum := sha256.Sum256(rawStaged)
	wantStagedHash := hex.EncodeToString(stagedSum[:])

	gotTree2, err := WriteIndexTree(ctx, repoDir)
	if err != nil {
		t.Fatalf("WriteIndexTree con staged: %v", err)
	}
	if gotTree2 == headTree {
		t.Fatalf("WriteIndexTree debía diferir de HEAD^{tree} con staged.txt")
	}

	// WriteIndexTree no debe haber modificado .git/index ni su hash.
	gotHash2, exists2, err := ReadIndexHash(ctx, repoDir)
	if err != nil {
		t.Fatalf("ReadIndexHash tras WriteIndexTree: %v", err)
	}
	if !exists2 || gotHash2 != wantStagedHash {
		t.Fatalf("ReadIndexHash tras staged = (%q, %v), quería (%q, true)", gotHash2, exists2, wantStagedHash)
	}
	rawAfter, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(rawAfter) != string(rawStaged) {
		t.Fatalf("WriteIndexTree modificó .git/index en disco")
	}

	// Confirmar que el árbol coincide con `git write-tree` real.
	wantStagedTree := gitOutput(t, repoDir, "write-tree")
	if gotTree2 != wantStagedTree {
		t.Fatalf("WriteIndexTree con staged = %q, quería %q", gotTree2, wantStagedTree)
	}

	// Sin .git/index: ReadIndexHash devuelve ("", false, nil).
	if err := os.Remove(indexPath); err != nil {
		t.Fatal(err)
	}
	noHash, noExists, err := ReadIndexHash(ctx, repoDir)
	if err != nil {
		t.Fatalf("ReadIndexHash sin índice: %v", err)
	}
	if noExists || noHash != "" {
		t.Fatalf("sin índice esperaba (\"\", false), obtuvo (%q, %v)", noHash, noExists)
	}
}

func TestCommitTreeWithMessageViaStdin(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repoDir, headOID := initTestRepoForFiles(t, map[string]string{"a.txt": "v1\n"})
	treeOID := gitOutput(t, repoDir, "rev-parse", "HEAD^{tree}")

	msg := "Integrar lane \"feat/1\" $(no-eval) `backtick`\n\nCuerpo con líneas.\n\nYoby-Lane: feat-1\nYoby-Lane-Base: " + headOID + "\n"
	commitOID, err := CommitTreeWithMessage(ctx, repoDir, treeOID, headOID, msg)
	if err != nil {
		t.Fatalf("CommitTreeWithMessage: %v", err)
	}
	gotMsg := gitOutput(t, repoDir, "log", "-1", "--format=%B", commitOID)
	if strings.TrimRight(gotMsg, "\n") != strings.TrimRight(msg, "\n") {
		t.Fatalf("mensaje del commit difiere:\nobtuvo: %q\nquería: %q", gotMsg, msg)
	}
}

func TestStatAndVerifyRepoCheckoutIdentity(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repoDir, _ := initTestRepoForFiles(t, map[string]string{"a.txt": "v1\n"})

	repoID, gitID, err := VerifyRepoCheckoutIdentity(ctx, repoDir, "", "")
	if err != nil {
		t.Fatalf("VerifyRepoCheckoutIdentity válido: %v", err)
	}
	if repoID == "" || gitID == "" {
		t.Fatalf("esperaba dev:ino no vacíos, obtuvo (%q, %q)", repoID, gitID)
	}
	if _, _, err := StatCheckoutPair(ctx, repoDir, repoID, gitID); err != nil {
		t.Fatalf("StatCheckoutPair con misma identidad: %v", err)
	}
	if _, _, err := StatCheckoutPair(ctx, repoDir, "0:0", gitID); err == nil {
		t.Fatalf("StatCheckoutPair debía rechazar wantRepoID distinto")
	}
	if _, _, err := StatCheckoutPair(ctx, repoDir, repoID, "0:0"); err == nil {
		t.Fatalf("StatCheckoutPair debía rechazar wantGitDirID distinto")
	}

	// Acceso a través de un symlink al repo: rechazado sin EvalSymlinks.
	linkRepo := filepath.Join(t.TempDir(), "link-repo")
	if err := os.Symlink(repoDir, linkRepo); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyRepoCheckoutIdentity(ctx, linkRepo, "", ""); err == nil {
		t.Fatalf("VerifyRepoCheckoutIdentity debía rechazar enlace simbólico en repoDir")
	}
}

func TestWorktreeCheckoutMissingAndCheckCollisions(t *testing.T) {
	isolateGitConfig(t, true)
	ctx := testTargetCtx()

	repoDir, headOID := initTestRepoForFiles(t, map[string]string{"dir/base.txt": "base\n"})
	wtDir := filepath.Join(t.TempDir(), "wt-check")
	if err := WorktreeAdd(ctx, WorktreeAddOptions{
		RepoDir:      repoDir,
		WorktreeDir:  wtDir,
		Branch:       "lane/check",
		CreateBranch: true,
		StartCommit:  headOID,
	}); err != nil {
		t.Fatalf("WorktreeAdd: %v", err)
	}

	missing, err := WorktreeCheckoutMissing(ctx, repoDir, wtDir)
	if err != nil {
		t.Fatalf("WorktreeCheckoutMissing válido: %v", err)
	}
	if missing {
		t.Fatalf("worktree válido no debía reportarse ausente")
	}

	// Quitar .git -> ausente.
	if err := os.Remove(filepath.Join(wtDir, ".git")); err != nil {
		t.Fatal(err)
	}
	missing, err = WorktreeCheckoutMissing(ctx, repoDir, wtDir)
	if err != nil {
		t.Fatalf("WorktreeCheckoutMissing sin .git: %v", err)
	}
	if !missing {
		t.Fatalf("worktree sin .git debía reportarse ausente")
	}

	// CheckTargetCollisions con colisión en archivo no rastreado dentro de dir rastreado.
	gitOutput(t, repoDir, "checkout", "-b", "other")
	if err := os.WriteFile(filepath.Join(repoDir, "dir", "extra.txt"), []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOutput(t, repoDir, "add", "dir/extra.txt")
	gitOutput(t, repoDir, "commit", "-m", "add extra")
	otherTree := gitOutput(t, repoDir, "rev-parse", "HEAD^{tree}")
	gitOutput(t, repoDir, "checkout", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "dir", "extra.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cols, err := CheckTargetCollisions(ctx, repoDir, headOID, otherTree)
	if err != nil {
		t.Fatalf("CheckTargetCollisions: %v", err)
	}
	if !slices.Equal(cols, []string{"dir/extra.txt"}) {
		t.Fatalf("colisiones = %v, quería [dir/extra.txt]", cols)
	}
}
