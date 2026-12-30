package commands

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// El puerto local expande la raíz con el home del usuario y describe la
// máquina actual (design.md decisión 1).
func TestLocalTargetConnect(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cat := writeTestCatalog(t, map[string]string{
		"targets/laptop.toml": "id = \"laptop\"\nroot = \"~/datos/../yoby\"\n",
	})
	id, _ := catalog.ParseID("laptop")
	classified := target.Classify(cat.Targets()[id], config.LocalConfig{Exists: true, ThisTarget: "laptop"})
	if classified.RootDir != "" {
		t.Fatalf("la clasificación no debe resolver la raíz: %q", classified.RootDir)
	}
	port, resolved, err := connectTarget(classified, localTarget{info: targetInfo{UID: 1234, GID: 5678}})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "yoby"); resolved.RootDir != want {
		t.Errorf("RootDir = %q, esperaba %q", resolved.RootDir, want)
	}
	info := port.Info()
	if info.Home != home || info.UID != 1234 || info.GID != 5678 || info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Errorf("Info = %+v", info)
	}
	if port.TempDir() != os.TempDir() {
		t.Errorf("TempDir = %q", port.TempDir())
	}
}

func writeTestCatalog(t *testing.T, files map[string]string) catalog.Catalog {
	t.Helper()
	dir := t.TempDir()
	files["yoby.toml"] = "format = 1\n"
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// Las lecturas del puerto local conservan lo que hacían las funciones que
// reemplazan.
func TestLocalTargetObservations(t *testing.T) {
	port := localTarget{}

	t.Run("Stat sigue enlaces y devuelve el error del sistema", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "enlace")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		st, err := port.Stat(link)
		if err != nil || !st.IsDir || st.Perm != 0o750 {
			t.Fatalf("Stat = %+v, %v", st, err)
		}
		if _, err := port.Stat(filepath.Join(dir, "falta")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat de una ruta ausente = %v", err)
		}
	})

	t.Run("registro de la experiencia", func(t *testing.T) {
		ws := t.TempDir()
		if data, err := port.ReadExperienceRecord(ws); data != nil || err != nil {
			t.Fatalf("sin .yoby/ = %q, %v", data, err)
		}
		if err := os.Mkdir(filepath.Join(ws, ".yoby"), 0o755); err != nil {
			t.Fatal(err)
		}
		if data, err := port.ReadExperienceRecord(ws); data != nil || err != nil {
			t.Fatalf("sin experience.json = %q, %v", data, err)
		}
		if err := os.WriteFile(filepath.Join(ws, ".yoby", "experience.json"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if data, err := port.ReadExperienceRecord(ws); string(data) != "{}\n" || err != nil {
			t.Fatalf("con experience.json = %q, %v", data, err)
		}

		other := t.TempDir()
		if err := os.Symlink(t.TempDir(), filepath.Join(other, ".yoby")); err != nil {
			t.Fatal(err)
		}
		if _, err := port.ReadExperienceRecord(other); !errors.Is(err, errExperienceManagementDir) {
			t.Fatalf(".yoby/ fuera del workspace = %v, esperaba errExperienceManagementDir", err)
		}
		if dir, err := port.ExperienceDir(other); dir != "" || err == nil {
			t.Fatalf("ExperienceDir de .yoby/ fuera del workspace = %q, %v", dir, err)
		}
	})

	t.Run("fuente de un montaje", func(t *testing.T) {
		base := t.TempDir()
		real := filepath.Join(base, "repositories")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(base, "alias")
		if err := os.Symlink(real, alias); err != nil {
			t.Fatal(err)
		}
		if ok, _ := port.MountMatches(alias, real); !ok {
			t.Error("un enlace a la misma carpeta debe coincidir")
		}
		if ok, _ := port.MountMatches(base, real); ok {
			t.Error("otra carpeta no debe coincidir")
		}
		gone := filepath.Join(base, "borrada")
		if ok, _ := port.MountMatches(gone+"/", gone); !ok {
			t.Error("si las dos faltan, coincide la misma ruta literal")
		}
		if ok, _ := port.MountMatches(filepath.Join(base, "otra-borrada"), gone); ok {
			t.Error("si las dos faltan, otra ruta no coincide")
		}
	})

	t.Run("identidad de una carpeta", func(t *testing.T) {
		dir := t.TempDir()
		id, known, err := port.DirIdentity(dir)
		if err != nil || !known || id == "" {
			t.Fatalf("DirIdentity = %q, %v, %v", id, known, err)
		}
		file := filepath.Join(dir, "archivo")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := port.DirIdentity(file); err == nil {
			t.Error("un archivo no es una carpeta")
		}
		if _, _, err := port.DirIdentity(filepath.Join(dir, "falta")); err == nil {
			t.Error("una carpeta ausente debe fallar")
		}
	})

	t.Run("docker exec ausente se informa como errNoDockerExec", func(t *testing.T) {
		if _, err := port.DockerExec(context.Background(), "c", "u", "", nil); !errors.Is(err, errNoDockerExec) {
			t.Fatalf("DockerExec sin ejecutor = %v", err)
		}
	})
}

// Los candados del puerto local son los de hoy: el del workspace no espera.
func TestLocalTargetLocks(t *testing.T) {
	setupIsolatedEnv(t)
	base := filepath.Join(t.TempDir(), "runtime")
	port := localTarget{info: targetInfo{UID: os.Getuid()}, workspaceLockBase: base}
	release, err := port.LockWorkspace("yoby-1-api")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.LockWorkspace("yoby-1-api"); !isCode(err, "workspace.busy") {
		t.Fatalf("segundo candado del workspace = %v, esperaba workspace.busy", err)
	}
	release()
	again, err := port.LockWorkspace("yoby-1-api")
	if err != nil {
		t.Fatalf("después de soltarlo = %v", err)
	}
	again()

	shared, err := port.LockShared(context.Background(), "/srv/yoby", profileLockName)
	if err != nil {
		t.Fatal(err)
	}
	shared()
}

func isCode(err error, code string) bool {
	typed, ok := AsError(err)
	return ok && typed.Code == code
}

// El puerto local aplica con el aplicador inyectado.
func TestLocalTargetApply(t *testing.T) {
	applier := &openRecordingApplier{}
	port := localTarget{applier: applier}
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: "/x", Perm: 0o700})
	if err := port.Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if len(applier.plans) != 1 {
		t.Fatalf("planes aplicados = %d", len(applier.plans))
	}
}

// Un origen local relativo se resuelve contra la carpeta actual que se le
// pasa; uno dentro de workspaces/ se rechaza.
func TestResolveCloneOriginsWith(t *testing.T) {
	root := t.TempDir()
	cat := writeTestCatalog(t, map[string]string{
		"projects/api/project.toml": "id = \"api\"\n\n[[repositories]]\nurl = \"../origen\"\n\n[[repositories]]\nname = \"ws\"\nurl = \"" + filepath.Join(root, "workspaces", "x") + "\"\n",
	})
	id, _ := catalog.ParseID("api")
	repos := cat.Projects()[id].Repositories()
	identity := func(p string) (string, error) { return filepath.Clean(p), nil }

	origins, err := resolveCloneOriginsWith(clonesOf(repos, func(name string) bool { return name != "ws" }), root,
		func() (string, error) { return "/home/ana/src", nil }, identity)
	if err != nil {
		t.Fatal(err)
	}
	if got := origins[repos[0].Name()]; got != "/home/ana/src/../origen" {
		t.Errorf("origen relativo = %q", got)
	}
	_, err = resolveCloneOriginsWith(clonesOf(repos, func(string) bool { return true }), root,
		func() (string, error) { return "/home/ana/src", nil }, identity)
	if !errors.Is(err, errOriginInWorkspaces) {
		t.Fatalf("origen dentro de workspaces/ = %v", err)
	}
}

// reviewFixture es un workspace con un repositorio subido (api), para revisar
// lo que se perdería al borrarlo.
func reviewFixture(t *testing.T) (root, wsDir string) {
	t.Helper()
	requireTestGitRelativeWorktrees(t)
	setupIsolatedEnv(t)
	root = t.TempDir()
	wsDir = filepath.Join(root, "workspaces", "ws")
	for _, sub := range workspace.WorkspaceSubdirs {
		if err := os.MkdirAll(filepath.Join(wsDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	reviewRepo(t, filepath.Join(wsDir, "repositories", "api"))
	return root, wsDir
}

// reviewRepo crea en dir un repositorio con un commit que ya está en su remoto.
func reviewRepo(t *testing.T, dir string) {
	t.Helper()
	initTestRepo(t, dir, "main")
	origin := filepath.Join(t.TempDir(), "origin.git")
	reviewGit(t, dir, "init", "-q", "--bare", origin)
	reviewGit(t, dir, "remote", "add", "origin", origin)
	reviewGit(t, dir, "push", "-q", "origin", "main")
}

func reviewGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.test"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v en %s: %v\n%s", args, dir, err, out)
	}
}

// reviewPort es el puerto local con la imagen "exp" y el relevo en el proceso.
func reviewPort() localTarget {
	return localTarget{
		dockerImageDetails: func(_ context.Context, ref string) (local.ImageInfo, error) {
			switch ref {
			case "exp", testExperienceID:
				return local.ImageInfo{Labels: map[string]string{experience.RelativeWorktreesLabel: "true"}}, nil
			case "vieja":
				return local.ImageInfo{}, nil
			case "caido":
				return local.ImageInfo{}, fmt.Errorf("%w: no responde", local.ErrDockerUnavailable)
			}
			return local.ImageInfo{}, fmt.Errorf("%w: %s", local.ErrDockerImageMissing, ref)
		},
		openGitRelay: openInProcessGitRelay,
	}
}

// ADR-0033: la revisión sale del disco y no del proyecto, incluye las lanes y
// los worktrees de otras carpetas, e informa cada rama una sola vez.
func TestReviewWork(t *testing.T) {
	ctx := context.Background()
	wsID := testWsID("ws")
	review := func(t *testing.T, root, image string) workspace.WorkReview {
		t.Helper()
		res, err := reviewPort().ReviewWork(ctx, root, wsID, image)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	byPath := func(t *testing.T, res workspace.WorkReview, path string) workspace.CheckoutWork {
		t.Helper()
		for _, c := range res.Checkouts {
			if c.Path == path {
				return c
			}
		}
		t.Fatalf("la revisión no tiene %s: %+v", path, res.Checkouts)
		return workspace.CheckoutWork{}
	}

	t.Run("a salvo, con carpetas auxiliares", func(t *testing.T) {
		root, wsDir := reviewFixture(t)
		writeFixture(t, filepath.Join(wsDir, "inbox", "a.png"), "1", 0o600)
		writeFixture(t, filepath.Join(wsDir, "inbox", "b.png"), "1", 0o600)
		// Como `inbox list`: ni las carpetas ni los enlaces son archivos.
		writeFixture(t, filepath.Join(wsDir, "inbox", "tmp", "c.png"), "1", 0o600)
		if err := os.Symlink("a.png", filepath.Join(wsDir, "inbox", "enlace.png")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(wsDir, "lanes", "vacia"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(wsDir, "sandbox", "x", "y"), "1", 0o600)
		writeFixture(t, filepath.Join(root, "workspaces", ".deleting-ws", "resto"), "1", 0o600)
		res := review(t, root, "exp")
		if res.AtRisk() || res.Inbox != 2 || !res.Sandbox || res.Services || !res.Leftover || len(res.Checkouts) != 1 || !slices.Equal(res.Lanes, []string{"vacia"}) {
			t.Fatalf("revisión = %+v", res)
		}
	})

	t.Run("lanes, worktrees de un agente y repositorios sin declarar", func(t *testing.T) {
		root, wsDir := reviewFixture(t)
		api := filepath.Join(wsDir, "repositories", "api")
		lane := filepath.Join(wsDir, "lanes", "fix-login", "api")
		reviewGit(t, api, "worktree", "add", "-q", "--relative-paths", "-b", "lane/fix-login", lane)
		reviewGit(t, lane, "commit", "-q", "--allow-empty", "-m", "en la lane")
		writeFixture(t, filepath.Join(lane, "nuevo.go"), "x", 0o600)
		// Un worktree dentro del repositorio, en una carpeta ignorada, con un
		// commit que solo apunta su HEAD.
		writeFixture(t, filepath.Join(api, ".git", "info", "exclude"), ".wt/\n", 0o600)
		inner := filepath.Join(api, ".wt", "agente")
		reviewGit(t, api, "worktree", "add", "-q", "--relative-paths", "--detach", inner)
		reviewGit(t, inner, "commit", "-q", "--allow-empty", "-m", "suelto")
		// Uno que ya no está en el disco, también con un commit propio.
		gone := filepath.Join(wsDir, "sandbox", "wt")
		reviewGit(t, api, "worktree", "add", "-q", "--relative-paths", "--detach", gone)
		reviewGit(t, gone, "commit", "-q", "--allow-empty", "-m", "perdido")
		if err := os.RemoveAll(gone); err != nil {
			t.Fatal(err)
		}
		reviewRepo(t, filepath.Join(wsDir, "repositories", "a-mano"))
		writeFixture(t, filepath.Join(wsDir, "repositories", "notas", "n.txt"), "x", 0o600)

		res := review(t, root, "exp")
		if len(res.Checkouts) != 5 {
			t.Fatalf("checkouts = %+v", res.Checkouts)
		}
		main := byPath(t, res, "repositories/api")
		// El HEAD del worktree que ya no está es del repositorio; la rama de
		// la lane, del checkout que la tiene activa.
		if main.Changes != 0 || main.Ignored != 1 || main.Unreviewed != "" || main.Branch != "main" ||
			!slices.Equal(main.Unpushed, []workspace.UnpushedWork{{Commits: 1, OtherBranch: true}}) {
			t.Errorf("api = %+v", main)
		}
		if c := byPath(t, res, "lanes/fix-login/api"); c.Lane != "fix-login" || c.Repository != "api" || c.Changes != 1 ||
			c.Branch != "lane/fix-login" || !slices.Equal(c.Unpushed, []workspace.UnpushedWork{{Branch: "lane/fix-login", Commits: 1}}) {
			t.Errorf("lane = %+v", c)
		}
		if c := byPath(t, res, "repositories/api/.wt/agente"); !slices.Equal(c.Unpushed, []workspace.UnpushedWork{{Commits: 1}}) {
			t.Errorf("worktree interno = %+v", c)
		}
		if c := byPath(t, res, "repositories/a-mano"); c.AtRisk() {
			t.Errorf("clonado a mano = %+v", c)
		}
		if c := byPath(t, res, "repositories/notas"); !strings.Contains(c.Unreviewed, "no es un repositorio de Git") {
			t.Errorf("carpeta suelta = %+v", c)
		}
	})

	// Cada checkout lleva los commits de su rama o de su HEAD; las otras
	// ramas y el stash quedan en el repositorio (ADR-0046).
	t.Run("commits por checkout, otra rama y un stash", func(t *testing.T) {
		root, wsDir := reviewFixture(t)
		api := filepath.Join(wsDir, "repositories", "api")
		reviewGit(t, api, "commit", "-q", "--allow-empty", "-m", "propio")
		wt1 := filepath.Join(wsDir, "worktrees", "fix-login", "api")
		wt2 := filepath.Join(wsDir, "worktrees", "suelto", "api")
		reviewGit(t, api, "worktree", "add", "-q", "--relative-paths", "-b", "fix-login", wt1)
		reviewGit(t, wt1, "commit", "-q", "--allow-empty", "-m", "uno")
		reviewGit(t, wt1, "commit", "-q", "--allow-empty", "-m", "dos")
		reviewGit(t, api, "worktree", "add", "-q", "--relative-paths", "--detach", wt2)
		reviewGit(t, wt2, "commit", "-q", "--allow-empty", "-m", "separado")
		reviewGit(t, api, "branch", "vieja")
		reviewGit(t, api, "switch", "-q", "vieja")
		reviewGit(t, api, "commit", "-q", "--allow-empty", "-m", "en vieja")
		reviewGit(t, api, "switch", "-q", "main")
		writeFixture(t, filepath.Join(api, "README.md"), "cambio\n", 0o644)
		reviewGit(t, api, "stash", "-q")

		res := review(t, root, "exp")
		if len(res.Checkouts) != 3 {
			t.Fatalf("checkouts = %+v", res.Checkouts)
		}
		main := byPath(t, res, "repositories/api")
		if main.Branch != "main" || main.Stashes != 1 ||
			!slices.Equal(main.Unpushed, []workspace.UnpushedWork{{Branch: "main", Commits: 1}, {Branch: "vieja", Commits: 2, OtherBranch: true}}) {
			t.Errorf("api = %+v", main)
		}
		if c := byPath(t, res, "worktrees/fix-login/api"); c.Worktree != "fix-login" || c.Branch != "fix-login" || c.Stashes != 0 ||
			!slices.Equal(c.Unpushed, []workspace.UnpushedWork{{Branch: "fix-login", Commits: 3}}) || c.Label() != "api (worktree fix-login)" {
			t.Errorf("fix-login = %+v", c)
		}
		if c := byPath(t, res, "worktrees/suelto/api"); !c.Detached || c.Branch != "" ||
			!slices.Equal(c.Unpushed, []workspace.UnpushedWork{{Commits: 2}}) {
			t.Errorf("suelto = %+v", c)
		}
	})

	t.Run("repositorio dañado", func(t *testing.T) {
		root, wsDir := reviewFixture(t)
		if err := os.Remove(filepath.Join(wsDir, "repositories", "api", ".git", "HEAD")); err != nil {
			t.Fatal(err)
		}
		if c := byPath(t, review(t, root, "exp"), "repositories/api"); c.Unreviewed == "" {
			t.Fatalf("api = %+v", c)
		}
	})

	t.Run("sin una imagen que sirva", func(t *testing.T) {
		root, _ := reviewFixture(t)
		for _, image := range []string{"", "falta", "vieja"} {
			if c := byPath(t, review(t, root, image), "repositories/api"); c.Unreviewed == "" {
				t.Errorf("imagen %q: %+v", image, c)
			}
		}
	})

	t.Run("el relevo recibe los montajes en solo lectura", func(t *testing.T) {
		root, wsDir := reviewFixture(t)
		port := reviewPort()
		var got local.GitRelaySessionOptions
		port.openGitRelay = func(ctx context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			got = opts
			return openInProcessGitRelay(ctx, opts)
		}
		if _, err := port.ReviewWork(ctx, root, wsID, "exp"); err != nil {
			t.Fatal(err)
		}
		if !got.ReadOnly || !got.MountRepositories || !got.MountLanes || got.Image != "exp" || got.RepositoriesDir != filepath.Join(wsDir, "repositories") {
			t.Fatalf("opciones del relevo = %+v", got)
		}
	})

	t.Run("sin carpeta no hace falta la imagen", func(t *testing.T) {
		if res := review(t, t.TempDir(), "caido"); len(res.Checkouts) != 0 || res.AtRisk() {
			t.Fatalf("revisión = %+v", res)
		}
	})

	t.Run("Docker caído es un error", func(t *testing.T) {
		root, _ := reviewFixture(t)
		if _, err := reviewPort().ReviewWork(ctx, root, wsID, "caido"); !isCode(err, "docker.unavailable") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("el contenedor de Git se cae a mitad", func(t *testing.T) {
		root, _ := reviewFixture(t)
		port := reviewPort()
		port.openGitRelay = newRelayFaultOpener(t, func(_ string, args []string) bool { return slices.Contains(args, "for-each-ref") }, nil)
		if _, err := port.ReviewWork(ctx, root, wsID, "exp"); !isCode(err, "workspace.review_failed") {
			t.Fatalf("error = %v", err)
		}
		port.openGitRelay = func(context.Context, local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			return nil, fmt.Errorf("%w: no arranca", local.ErrGitRelay)
		}
		if _, err := port.ReviewWork(ctx, root, wsID, "exp"); !isCode(err, "workspace.review_failed") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("enlace en el lugar reservado", func(t *testing.T) {
		root, _ := reviewFixture(t)
		if err := os.Symlink(t.TempDir(), filepath.Join(root, "workspaces", ".deleting-ws")); err != nil {
			t.Fatal(err)
		}
		if _, err := reviewPort().ReviewWork(ctx, root, wsID, "exp"); !isCode(err, "workspace.delete_failed") {
			t.Fatalf("error = %v", err)
		}
	})
}

// portPair es la misma máquina como puerto local y como puerto remoto, por el
// servidor del target.
func portPair(t *testing.T) (lt localTarget, byName map[string]targetPort, conn *remoteConn) {
	t.Helper()
	home, err := os.MkdirTemp("", "yb-pp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	lt = localTarget{info: targetInfo{Home: home}, applier: local.NewExecutor(), workspaceLockBase: filepath.Join(home, "locks")}
	conn = connectRemote(t, lt)
	return lt, map[string]targetPort{"local": lt, "remoto": conn.port}, conn
}

// ADR-0035: las claves se leen del known_hosts del usuario del target.
func TestPortObserveKnownHosts(t *testing.T) {
	lt, ports, _ := portPair(t)
	writeFixture(t, filepath.Join(lt.info.Home, ".ssh", "known_hosts"), "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n", 0o600)
	want := []local.KnownHostMatch{
		{Pattern: "github.com", Lines: []string{"github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"}},
		{Pattern: "falta.example"},
	}
	for name, port := range ports {
		got, err := port.ObserveKnownHosts(context.Background(), []string{"github.com", "falta.example"})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// ADR-0035: la sesión que publica en el target el socket de una ventana.
func TestPortPublishAgent(t *testing.T) {
	ctx := context.Background()
	const name = "agent-1a2b3c.sock"
	setup := func(t *testing.T) (map[string]targetPort, *remoteConn, string) {
		lt, ports, conn := portPair(t)
		dir := filepath.Join(lt.info.Home, "agents")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return ports, conn, dir
	}
	for _, path := range []string{"local", "remoto"} {
		t.Run(path+": espera el socket, lo publica y lo retira", func(t *testing.T) {
			ports, _, dir := setup(t)
			foreign, _ := foreignPublication(t, dir)
			time.AfterFunc(100*time.Millisecond, func() {
				l, err := net.Listen("unix", filepath.Join(dir, name))
				if err != nil {
					t.Error(err)
					return
				}
				// Como sshd, no borra el socket al terminar.
				l.(*net.UnixListener).SetUnlinkOnClose(false)
				t.Cleanup(func() { _ = l.Close() })
			})
			retire, err := ports[path].PublishAgent(ctx, dir, name)
			if err != nil {
				t.Fatal(err)
			}
			if got := linkOf(t, filepath.Join(dir, "agent.sock")); got != name {
				t.Errorf("agent.sock -> %q", got)
			}
			// Se retira aunque el socket siga aceptando conexiones.
			retire()
			if got := linkOf(t, filepath.Join(dir, "agent.sock")); got != foreign {
				t.Errorf("al retirarla agent.sock -> %q, esperaba %q", got, foreign)
			}
			if names := dirEntries(t, dir); !slices.Equal(names, []string{foreign, "agent.sock"}) {
				t.Errorf("quedó %v", names)
			}
		})

		t.Run(path+": el socket no aparece a tiempo", func(t *testing.T) {
			saved := forwardSocketTimeout
			forwardSocketTimeout = 100 * time.Millisecond
			t.Cleanup(func() { forwardSocketTimeout = saved })
			ports, _, dir := setup(t)
			if _, err := ports[path].PublishAgent(ctx, dir, name); err == nil || !strings.Contains(err.Error(), "no apareció") {
				t.Errorf("err = %v", err)
			}
			if names := dirEntries(t, dir); len(names) != 0 {
				t.Errorf("quedó %v", names)
			}
		})

		t.Run(path+": un nombre que no es de una publicación se rechaza", func(t *testing.T) {
			ports, _, dir := setup(t)
			for _, bad := range []string{"agent-local.sock", "agent.sock", "../x.sock", ""} {
				if _, err := ports[path].PublishAgent(ctx, dir, bad); err == nil {
					t.Errorf("%q debía rechazarse", bad)
				}
			}
		})
	}
}
