package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
)

// checkoutFixture crea el checkout del repo api del workspace api-fix bajo una
// raíz temporal y devuelve la raíz, el checkout y su carpeta.
func checkoutFixture(t *testing.T, files map[string][]byte) (string, Checkout, string) {
	t.Helper()
	root := t.TempDir()
	ws, _ := catalog.ParseID("api-fix")
	c := WorkspaceCheckout(root, ws, "api")
	writeTree(t, c.Path(), files, nil)
	return root, c, c.Path()
}

func TestCheckoutReadFile(t *testing.T) {
	_, c, dir := checkoutFixture(t, map[string][]byte{
		"a/b/script.sh": []byte("original\n"),
		"archivo":       []byte("x"),
	})
	outside := t.TempDir()
	writeTree(t, outside, map[string][]byte{"b/script.sh": []byte("desviado\n")}, nil)
	if err := os.Symlink("a/b/script.sh", filepath.Join(dir, "enlace.sh")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "fuera")); err != nil {
		t.Fatal(err)
	}

	if data, err := c.ReadFile("a/b/script.sh"); err != nil || string(data) != "original\n" {
		t.Fatalf("lectura = %q, %v", data, err)
	}
	cases := []struct {
		rel  string
		want error
	}{
		{"enlace.sh", ErrCheckoutSymlink},
		{"fuera/b/script.sh", ErrCheckoutSymlink},
		{"archivo/x", ErrCheckoutNotDir},
		{"a/b", ErrCheckoutNotRegular},
		{"a/no-existe.sh", fs.ErrNotExist},
	}
	for _, tc := range cases {
		if _, err := c.ReadFile(tc.rel); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, se esperaba %v", tc.rel, err, tc.want)
		}
	}
	if _, err := c.ReadFile("../secreto"); err == nil {
		t.Error("una ruta que escapa debe fallar")
	}
	// `ausente/..` no se normaliza en silencio (quinta revisión).
	if _, err := c.ReadFile("ausente/../archivo"); err == nil {
		t.Error("una ruta con `..` intermedio debe fallar")
	}
	if err := c.CheckDir("ausente/../a"); err == nil {
		t.Error("una carpeta con `..` intermedio debe fallar")
	}
	if err := c.CheckDir("fuera"); !errors.Is(err, ErrCheckoutSymlink) {
		t.Errorf("CheckDir(fuera) = %v", err)
	}
	if err := c.CheckDir("a/b"); err != nil {
		t.Errorf("CheckDir(a/b) = %v", err)
	}
}

// Checkout.ReadFile lee hasta 4 MiB; un byte más hace fallar la lectura sin
// truncarla (ADR-0021). El tope va fijo aquí, no como la constante de
// producción, para que cambiarla haga fallar el test (B3-B2).
func TestCheckoutReadFileCapped(t *testing.T) {
	const capBytes = 4 << 20
	exact := make([]byte, capBytes)
	for i := range exact {
		exact[i] = 'a'
	}
	_, c, _ := checkoutFixture(t, map[string][]byte{
		"justo.toml":  exact,
		"grande.toml": append(append([]byte{}, exact...), 'b'),
	})
	if data, err := c.ReadFile("justo.toml"); err != nil || len(data) != capBytes {
		t.Fatalf("en el tope: %d bytes, %v", len(data), err)
	}
	data, err := c.ReadFile("grande.toml")
	if !errors.Is(err, ErrCheckoutTooLarge) || data != nil {
		t.Fatalf("un byte más: %d bytes, %v; esperaba ErrCheckoutTooLarge sin datos", len(data), err)
	}
}

// La entrada al checkout también se recorre sin seguir enlaces: ni el
// checkout ni repositories/ ni la carpeta del workspace pueden serlo
// (revisión de la implementación, hallazgo 4).
func TestCheckoutEntryAnchored(t *testing.T) {
	t.Run("checkout enlazado", func(t *testing.T) {
		_, c, dir := checkoutFixture(t, map[string][]byte{"mise.toml": []byte("x")})
		real := dir + "-real"
		if err := os.Rename(dir, real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ReadFile("mise.toml"); !errors.Is(err, ErrCheckoutSymlink) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("repositories/ enlazado", func(t *testing.T) {
		root, c, _ := checkoutFixture(t, map[string][]byte{"mise.toml": []byte("x")})
		repos := filepath.Join(root, "workspaces", "api-fix", "repositories")
		outside := t.TempDir()
		if err := os.Rename(repos, filepath.Join(outside, "repositories")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "repositories"), repos); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ReadFile("mise.toml"); !errors.Is(err, ErrCheckoutSymlink) {
			t.Errorf("err = %v", err)
		}
		if err := c.CheckDir(""); !errors.Is(err, ErrCheckoutSymlink) {
			t.Errorf("CheckDir = %v", err)
		}
	})

	t.Run("carpeta con permiso de búsqueda y sin permiso de lectura", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignora los permisos")
		}
		_, c, dir := checkoutFixture(t, map[string][]byte{"scripts/test.sh": []byte("echo\n")})
		scripts := filepath.Join(dir, "scripts")
		if err := os.Chmod(scripts, 0o311); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(scripts, 0o755) })
		if data, err := c.ReadFile("scripts/test.sh"); err != nil || string(data) != "echo\n" {
			t.Errorf("lectura = %q, %v", data, err)
		}
		if err := c.CheckDir("scripts"); err != nil {
			t.Errorf("CheckDir = %v", err)
		}
	})

	t.Run("carpeta final sin permiso de búsqueda", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignora los permisos")
		}
		_, c, dir := checkoutFixture(t, map[string][]byte{"web/.keep": nil})
		web := filepath.Join(dir, "web")
		if err := os.Chmod(web, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(web, 0o755) })
		if err := c.CheckDir("web"); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("CheckDir = %v", err)
		}
	})
}

// Un directorio padre reemplazado por un enlace mientras se recorre no desvía
// la lectura: cada paso queda anclado a la carpeta ya abierta.
func TestCheckoutReadFileAnchored(t *testing.T) {
	_, c, dir := checkoutFixture(t, map[string][]byte{"a/b/script.sh": []byte("original\n")})
	outside := t.TempDir()
	writeTree(t, outside, map[string][]byte{"b/script.sh": []byte("desviado\n")}, nil)

	swapped := false
	checkoutStepHook = func(rel string) {
		if rel != "a" || swapped {
			return
		}
		swapped = true
		if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "a-real")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "a")); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { checkoutStepHook = nil })

	data, err := c.ReadFile("a/b/script.sh")
	if !swapped {
		t.Fatal("el reemplazo no ocurrió")
	}
	if err != nil || string(data) != "original\n" {
		t.Errorf("la lectura debía seguir anclada a la carpeta original: %q, %v", data, err)
	}
	checkoutStepHook = nil
	if _, err := c.ReadFile("a/b/script.sh"); !errors.Is(err, ErrCheckoutSymlink) {
		t.Errorf("después del reemplazo: %v", err)
	}
}

func TestAnchoredObserver(t *testing.T) {
	wsDir := t.TempDir()
	reposDir := filepath.Join(wsDir, "repositories")
	lanesDir := filepath.Join(wsDir, "lanes")
	obs := NewAnchoredObserver(reposDir, lanesDir)

	// Carpetas ausentes: existen=false sin error, listados vacíos y stats ausentes.
	if exists, err := obs.ReposDirExists(); err != nil || exists {
		t.Fatalf("ReposDirExists ausente = (%v, %v), quería (false, nil)", exists, err)
	}
	if exists, err := obs.LanesDirExists(); err != nil || exists {
		t.Fatalf("LanesDirExists ausente = (%v, %v), quería (false, nil)", exists, err)
	}
	if list, err := obs.ListRepos(); err != nil || len(list) != 0 {
		t.Fatalf("ListRepos ausente = (%v, %v), quería vacío", list, err)
	}
	if exists, isDir, entries, err := obs.ListLaneEntries("fix"); err != nil || exists || isDir || len(entries) != 0 {
		t.Fatalf("ListLaneEntries ausente = (%v, %v, %v, %v)", exists, isDir, entries, err)
	}

	// Crear repositories/api/.git, un symlink en repositories/symrepo y un symlink en repositories/badgit/.git.
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(reposDir, "api", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(reposDir, "badgit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, ".git"), filepath.Join(reposDir, "badgit", ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(reposDir, "symrepo")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reposDir, "note.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if exists, err := obs.ReposDirExists(); err != nil || !exists {
		t.Fatalf("ReposDirExists presente = (%v, %v), quería (true, nil)", exists, err)
	}

	listed, err := obs.ListRepos()
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	byName := map[string]AnchoredDirEntry{}
	for _, e := range listed {
		byName[e.Name] = e
	}
	if !byName["api"].IsDir || byName["api"].IsSymlink {
		t.Errorf("api en ListRepos = %+v, quería IsDir=true, IsSymlink=false", byName["api"])
	}
	if byName["symrepo"].IsDir || !byName["symrepo"].IsSymlink {
		t.Errorf("symrepo en ListRepos = %+v, quería IsDir=false, IsSymlink=true", byName["symrepo"])
	}
	if byName["note.txt"].IsDir || byName["note.txt"].IsSymlink {
		t.Errorf("note.txt en ListRepos = %+v, quería archivo regular", byName["note.txt"])
	}

	// DevIno de repositories/api y repositories/api/.git coincide con syscall.Lstat.
	apiSt, err := obs.StatRepo("api")
	if err != nil || !apiSt.Exists || !apiSt.IsDir || apiSt.IsSymlink {
		t.Fatalf("StatRepo(api) = (%+v, %v)", apiSt, err)
	}
	var sysAPI syscall.Stat_t
	if err := syscall.Lstat(filepath.Join(reposDir, "api"), &sysAPI); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%d:%d", sysAPI.Dev, sysAPI.Ino); apiSt.DevIno != want {
		t.Errorf("StatRepo(api).DevIno = %q, quería %q", apiSt.DevIno, want)
	}

	gitSt, err := obs.StatRepoGit("api")
	if err != nil || !gitSt.Exists || !gitSt.IsDir || gitSt.IsSymlink {
		t.Fatalf("StatRepoGit(api) = (%+v, %v)", gitSt, err)
	}
	var sysGit syscall.Stat_t
	if err := syscall.Lstat(filepath.Join(reposDir, "api", ".git"), &sysGit); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%d:%d", sysGit.Dev, sysGit.Ino); gitSt.DevIno != want {
		t.Errorf("StatRepoGit(api).DevIno = %q, quería %q", gitSt.DevIno, want)
	}

	// Enlaces en repositories/symrepo y repositories/badgit/.git nunca se siguen.
	symRepoSt, err := obs.StatRepo("symrepo")
	if err != nil || !symRepoSt.Exists || !symRepoSt.IsSymlink || symRepoSt.IsDir {
		t.Fatalf("StatRepo(symrepo) = (%+v, %v), quería enlace sin seguir", symRepoSt, err)
	}
	if _, err := obs.StatRepoGit("symrepo"); !errors.Is(err, ErrCheckoutSymlink) {
		t.Fatalf("StatRepoGit(symrepo) = %v, quería ErrCheckoutSymlink", err)
	}
	badGitSt, err := obs.StatRepoGit("badgit")
	if err != nil || !badGitSt.Exists || !badGitSt.IsSymlink || badGitSt.IsDir {
		t.Fatalf("StatRepoGit(badgit) = (%+v, %v), quería .git enlace sin seguir", badGitSt, err)
	}

	// Lanes: una lane real, una lane symlink y un worktree symlink dentro de lane real.
	if err := os.MkdirAll(filepath.Join(lanesDir, "real-lane", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(lanesDir, "real-lane", "sym-wt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(lanesDir, "sym-lane")); err != nil {
		t.Fatal(err)
	}
	if exists, err := obs.LanesDirExists(); err != nil || !exists {
		t.Fatalf("LanesDirExists presente = (%v, %v), quería (true, nil)", exists, err)
	}

	exists, isDir, entries, err := obs.ListLaneEntries("real-lane")
	if err != nil || !exists || !isDir || len(entries) != 2 {
		t.Fatalf("ListLaneEntries(real-lane) = (%v, %v, %+v, %v)", exists, isDir, entries, err)
	}
	if entries[0].Name != "api" || entries[1].Name != "sym-wt" {
		t.Errorf("entries ordenadas inesperadas: %+v", entries)
	}
	wtSymSt, err := obs.StatLaneRepo("real-lane", "sym-wt")
	if err != nil || !wtSymSt.Exists || !wtSymSt.IsSymlink || wtSymSt.IsDir {
		t.Fatalf("StatLaneRepo(real-lane, sym-wt) = (%+v, %v)", wtSymSt, err)
	}

	symLaneSt, err := obs.StatLane("sym-lane")
	if err != nil || !symLaneSt.Exists || !symLaneSt.IsSymlink || symLaneSt.IsDir {
		t.Fatalf("StatLane(sym-lane) = (%+v, %v)", symLaneSt, err)
	}
	symExists, symIsDir, symEntries, err := obs.ListLaneEntries("sym-lane")
	if err != nil || !symExists || symIsDir || len(symEntries) != 0 {
		t.Fatalf("ListLaneEntries(sym-lane) = (%v, %v, %+v, %v), quería (true, false, nil, nil)", symExists, symIsDir, symEntries, err)
	}
	if _, err := obs.StatLaneRepo("sym-lane", "api"); !errors.Is(err, ErrCheckoutSymlink) {
		t.Fatalf("StatLaneRepo(sym-lane, api) = %v, quería ErrCheckoutSymlink", err)
	}

	// Si lanes/ misma es reemplazada por un enlace simbólico, LanesDirExists devuelve ErrCheckoutSymlink.
	if err := os.RemoveAll(lanesDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, lanesDir); err != nil {
		t.Fatal(err)
	}
	if exists, err := obs.LanesDirExists(); exists || !errors.Is(err, ErrCheckoutSymlink) {
		t.Fatalf("LanesDirExists con lanes/ symlink = (%v, %v), quería (false, ErrCheckoutSymlink)", exists, err)
	}
}
