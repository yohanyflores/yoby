package commands

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// worktreeFixture es el fixture del borrado con dos repositorios, api en main
// y web en develop, y un contenedor que monta worktrees/.
type worktreeFixture struct {
	*deleteFixture
	web    string
	zellij *zellijWorld
}

func newWorktreeFixture(t *testing.T, remote bool) *worktreeFixture {
	t.Helper()
	f := &worktreeFixture{deleteFixture: newDeleteFixture(t, remote)}
	writeCatalog(t, f.fx, map[string]string{"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n\n" +
		"[[repositories]]\nurl = \"git@github.com:org/api.git\"\n\n[[repositories]]\nurl = \"git@github.com:org/web.git\"\n"})
	reviewGit(t, f.fx.catalogDir, "add", ".")
	reviewGit(t, f.fx.catalogDir, "commit", "-qm", "web")
	f.web = filepath.Join(f.wsDir, "repositories", "web")
	initTestRepo(t, f.web, "develop")
	f.docker.containers[0].Mounts = append(f.docker.containers[0].Mounts, local.ContainerMount{
		Type: "bind", Source: filepath.Join(f.wsDir, "worktrees"), Destination: workspace.ContainerWorktreesDir, RW: true,
	})
	f.zellij = newZellijWorld(f)
	return f
}

func bothWorktreeFixtures(t *testing.T, fn func(t *testing.T, f *worktreeFixture)) {
	for _, remote := range []bool{false, true} {
		name := "local"
		if remote {
			name = "remoto"
		}
		t.Run(name, func(t *testing.T) { fn(t, newWorktreeFixture(t, remote)) })
	}
}

func (f *worktreeFixture) create(name string) (WorktreeCreateResult, error) {
	return worktreeCreateAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorktreeCreateOptions{Workspace: f.ws, Name: name}, f.deps)
}

// requireNoWorktree comprueba que no quedó nada de name.
func (f *worktreeFixture) requireNoWorktree(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(f.wsDir, "worktrees", name)); !os.IsNotExist(err) {
		t.Errorf("quedó worktrees/%s: %v", name, err)
	}
	for _, repo := range []string{f.api, f.web} {
		if out := gitOut(t, repo, "branch", "--list", name); out != "" {
			t.Errorf("quedó la rama %s en %s", name, repo)
		}
		if out := gitOutAllowFail(repo, "config", "--get", "branch."+name+".yobyWorktree"); out != "" {
			t.Errorf("quedó la marca de %s en %s", name, repo)
		}
	}
}

// isDockerStep dice si el paso cambia un contenedor.
func isDockerStep(k plan.StepKind) bool {
	switch k {
	case plan.KindComposeUp, plan.KindContainerStop, plan.KindContainerRemove, plan.KindNetworkRemove:
		return true
	}
	return false
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return runGitTest(t, dir, args...)
}

func gitOutAllowFail(dir string, args ...string) string {
	out, _ := runGitTestAllowFail(dir, args...)
	return out
}

// ADR-0046: un worktree es una rama nueva en cada repositorio, marcada, que
// parte de su commit actual, con el contenedor apagado o en marcha.
func TestWorktreeCreate(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		f.docker.containers[0].Running = false
		apiHead := gitOut(t, f.api, "rev-parse", "HEAD")
		webHead := gitOut(t, f.web, "rev-parse", "HEAD")
		res, err := f.create("fix-login")
		if err != nil {
			t.Fatal(err)
		}
		if res.Worktree != "fix-login" || len(res.Checkouts) != 2 || res.Checkouts[0].Start != apiHead || res.Checkouts[1].Start != webHead {
			t.Fatalf("resultado = %+v", res)
		}
		for repo, head := range map[string]string{"api": apiHead, "web": webHead} {
			wt := filepath.Join(f.wsDir, "worktrees", "fix-login", repo)
			if b := gitOut(t, wt, "branch", "--show-current"); b != "fix-login" {
				t.Errorf("%s está en %q", repo, b)
			}
			if got := gitOut(t, wt, "rev-parse", "HEAD"); got != head {
				t.Errorf("%s parte de %s, quería %s", repo, got, head)
			}
			if mark := gitOut(t, filepath.Join(f.wsDir, "repositories", repo), "config", "--get", "branch.fix-login.yobyWorktree"); mark != "fix-login" {
				t.Errorf("marca de %s = %q", repo, mark)
			}
		}
		if data, err := os.ReadFile(filepath.Join(f.root, "yoby.toml")); err != nil || !strings.Contains(string(data), "format = 2") {
			t.Errorf("la raíz no declara el formato 2: %q, %v", data, err)
		}
		if f.docker.containers[0].Running || slices.ContainsFunc(f.docker.steps, isDockerStep) {
			t.Errorf("no debía tocar el contenedor: %+v %v", f.docker.containers[0], f.docker.steps)
		}
		if !strings.Contains(res.Text(), "yoby worktree open api-fix fix-login") {
			t.Errorf("texto:\n%s", res.Text())
		}
		// Otra vez: ya existe.
		_, err = f.create("fix-login")
		requireErrCode(t, err, "worktree.exists")
	})
}

func TestWorktreeCreateRefuses(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		t.Run("nombre inválido", func(t *testing.T) {
			_, err := f.create("Fix_Login")
			requireErrCode(t, err, "worktree.invalid_name")
		})
		t.Run("rama hecha a mano", func(t *testing.T) {
			reviewGit(t, f.web, "branch", "a-mano")
			_, err := f.create("a-mano")
			requireErrCode(t, err, "worktree.branch_exists")
			if !strings.Contains(err.Error(), "web") {
				t.Errorf("no nombra web: %v", err)
			}
			if out := gitOut(t, f.api, "branch", "--list", "a-mano"); out != "" {
				t.Error("creó la rama en api")
			}
		})
		t.Run("rama que ocupa el nombre como prefijo", func(t *testing.T) {
			reviewGit(t, f.api, "branch", "prefijo/otra")
			_, err := f.create("prefijo")
			requireErrCode(t, err, "worktree.branch_exists")
			if !strings.Contains(err.Error(), "prefijo/otra") {
				t.Errorf("no nombra la rama: %v", err)
			}
			f.requireNoWorktree(t, "prefijo")
		})
		t.Run("restos: solo una marca", func(t *testing.T) {
			reviewGit(t, f.api, "config", "branch.resto.yobyWorktree", "resto")
			_, err := f.create("resto")
			requireErrCode(t, err, "worktree.exists")
		})
		t.Run("ocupado", func(t *testing.T) {
			release, err := localTarget{workspaceLockBase: f.lockBase()}.LockWorkspace("yoby-1000-" + f.ws)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			_, err = f.create("ocupado")
			requireErrCode(t, err, "workspace.busy")
			f.requireNoWorktree(t, "ocupado")
		})
		t.Run("contenedor sin el montaje", func(t *testing.T) {
			mounts := f.docker.containers[0].Mounts
			f.docker.containers[0].Mounts = mounts[:1]
			defer func() { f.docker.containers[0].Mounts = mounts }()
			_, err := f.create("viejo")
			requireErrCode(t, err, "worktree.needs_recreate")
			if !strings.Contains(err.Error(), "yoby open api-fix --recreate") {
				t.Errorf("no sugiere recrear: %v", err)
			}
			f.requireNoWorktree(t, "viejo")
		})
		t.Run("falla en un repositorio", func(t *testing.T) {
			// Un archivo donde Git guarda los registros de los worktrees.
			writeFixture(t, filepath.Join(f.web, ".git", "worktrees"), "x", 0o644)
			defer os.Remove(filepath.Join(f.web, ".git", "worktrees"))
			_, err := f.create("roto")
			requireErrCode(t, err, "worktree.create_failed")
			// En api no queda nada; en web, si Git dejó la rama, queda con su
			// marca, como un resto que `worktree delete` quita.
			if out := gitOut(t, f.api, "branch", "--list", "roto"); out != "" {
				t.Error("quedó la rama roto en api")
			}
			if out := gitOutAllowFail(f.api, "config", "--get", "branch.roto.yobyWorktree"); out != "" {
				t.Error("quedó la marca en api")
			}
			if _, err := os.Lstat(filepath.Join(f.wsDir, "worktrees", "roto", "api")); !os.IsNotExist(err) {
				t.Errorf("quedó worktrees/roto/api: %v", err)
			}
			branch := gitOut(t, f.web, "branch", "--list", "roto")
			mark := gitOutAllowFail(f.web, "config", "--get", "branch.roto.yobyWorktree")
			if branch != "" && mark != "roto" {
				t.Errorf("en web quedó la rama roto sin su marca")
			}
		})
	})
}

func TestWorktreeCreateRepos(t *testing.T) {
	t.Run("falta un clon", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		if err := os.RemoveAll(f.web); err != nil {
			t.Fatal(err)
		}
		_, err := f.create("fix-login")
		requireErrCode(t, err, "worktree.missing_repository")
		if !strings.Contains(err.Error(), "web") || !strings.Contains(err.Error(), "yoby open api-fix") {
			t.Errorf("mensaje: %v", err)
		}
		if out := gitOutAllowFail(f.api, "config", "--get", "branch.fix-login.yobyWorktree"); out != "" {
			t.Error("marcó api")
		}
	})
	t.Run("repositorio sin commits", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		if err := os.RemoveAll(f.web); err != nil {
			t.Fatal(err)
		}
		reviewGit(t, filepath.Dir(f.web), "init", "-q", "-b", "main", "web")
		_, err := f.create("fix-login")
		requireErrCode(t, err, "worktree.empty_repository")
		f.requireNoWorktree(t, "fix-login")
	})
	t.Run("sin contenedor", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		f.docker.containers = nil
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		if len(f.docker.containers) != 0 {
			t.Error("creó un contenedor")
		}
	})
	t.Run("sin repositorios", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		writeCatalog(t, f.fx, map[string]string{"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\"]\n"})
		_, err := f.create("borrador")
		requireErrCode(t, err, "worktree.no_repositories")
	})
	t.Run("imagen sin worktrees relativos", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		f.deps.open.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) { return local.ImageInfo{}, nil }
		_, err := f.create("fix-login")
		requireErrCode(t, err, "worktree.git_incompatible")
		f.requireNoWorktree(t, "fix-login")
	})
	t.Run("falta la imagen", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		f.deps.open.dockerImageDetails = func(_ context.Context, ref string) (local.ImageInfo, error) {
			return local.ImageInfo{}, local.ErrDockerImageMissing
		}
		_, err := f.create("fix-login")
		requireErrCode(t, err, "experience.image_missing")
		f.requireNoWorktree(t, "fix-login")
	})
}

func runGitTestAllowFail(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (f *worktreeFixture) list() (WorktreeListResult, error) {
	return worktreeListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorktreeListOptions{Workspace: f.ws}, f.deps)
}

// zellijWorld es zellij en el contenedor falso: las referencias de las
// sesiones privadas y las sesiones vivas de cada ZELLIJ_SOCKET_DIR.
type zellijWorld struct {
	mu      sync.Mutex
	refs    map[string]string // referencia → ZELLIJ_SOCKET_DIR
	alive   map[string]string // ZELLIJ_SOCKET_DIR → sesión
	created []string
	killed  []string
}

func newZellijWorld(f *worktreeFixture) *zellijWorld {
	z := &zellijWorld{refs: map[string]string{}, alive: map[string]string{}}
	f.docker.onExec = func(s plan.ExecStep) error { z.apply(s); return nil }
	f.setDocker(func(d *openDeps) { d.dockerExec = z.exec })
	return z
}

// apply recibe los pasos de PlanPrepare: guardar la referencia y crear la
// sesión.
func (z *zellijWorld) apply(s plan.ExecStep) {
	z.mu.Lock()
	defer z.mu.Unlock()
	switch {
	case len(s.Args) == 6 && s.Args[0] == "sh" && strings.HasPrefix(s.Args[4], "/tmp/yl/"):
		z.refs[s.Args[5]] = s.Args[4]
	case len(s.Args) == 6 && s.Args[0] == "sh":
		// PlanClearRef: la referencia y la carpeta de sockets.
		delete(z.refs, s.Args[4])
	case len(s.Args) == 4 && s.Args[0] == "zellij" && s.Args[2] == "--create-background":
		z.alive[s.Env["ZELLIJ_SOCKET_DIR"]] = s.Args[3]
		z.created = append(z.created, s.Args[3])
	case len(s.Args) == 3 && s.Args[0] == "zellij" && s.Args[1] == "kill-session":
		delete(z.alive, s.Env["ZELLIJ_SOCKET_DIR"])
		z.killed = append(z.killed, s.Args[2])
	}
}

func (z *zellijWorld) exec(_ context.Context, _, _, _ string, env map[string]string, args ...string) (string, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	switch {
	case len(args) > 3 && args[0] == "sh":
		return z.refs[args[len(args)-1]] + "\n", nil
	case len(args) > 1 && args[0] == "zellij" && args[1] == "list-sessions":
		if name, ok := z.alive[env["ZELLIJ_SOCKET_DIR"]]; ok {
			return name + " [Created 1m ago]\n", nil
		}
		return "", &local.CommandError{Output: "No active zellij sessions found."}
	}
	return "", nil
}

// open deja viva la sesión del worktree name, como la crea attach.
func (z *zellijWorld) open(name string) {
	sock := "/tmp/yl/" + name
	z.refs[workspace.WorktreeSessionStateDir+"/"+name+".sockdir"] = sock
	z.alive[sock] = workspace.WorktreeSessionPrefix + name
}

// ADR-0046: la lista sale de Git y de worktrees/, sin modificar nada.
func TestWorktreeList(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		res, err := f.list()
		if err != nil || len(res.Worktrees) != 0 || !strings.Contains(res.Text(), "no tiene worktrees") {
			t.Fatalf("sin worktrees = %+v, %v", res, err)
		}
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		// Corte antes de la rama: solo la marca en api.
		reviewGit(t, f.api, "config", "branch.corte.yobyWorktree", "corte")
		// Corte a mitad del checkout: una carpeta con un .git a medias.
		writeFixture(t, filepath.Join(f.wsDir, "worktrees", "a-medias", "api", ".git"), "gitdir: nada\n", 0o644)
		// Una carpeta ajena.
		writeFixture(t, filepath.Join(f.wsDir, "worktrees", "ajena", "notas", "n.txt"), "x", 0o644)

		f.docker.containers[0].Running = false
		res, err = f.list()
		if err != nil {
			t.Fatal(err)
		}
		byName := map[string]workspace.WorktreeSummary{}
		for _, w := range res.Worktrees {
			byName[w.Name] = w
		}
		if len(byName) != 4 {
			t.Fatalf("worktrees = %+v", res.Worktrees)
		}
		if w := byName["fix-login"]; !w.Complete || w.Branch != "fix-login" || len(w.Repositories) != 2 || w.Session != "unknown" {
			t.Errorf("fix-login = %+v", w)
		}
		for _, n := range []string{"corte", "a-medias", "ajena"} {
			if w := byName[n]; w.Complete {
				t.Errorf("%s debía estar incompleto: %+v", n, w)
			}
		}
		if !strings.Contains(res.Text(), "a-medias: rama a-medias, api, web, incompleto") || !strings.Contains(res.Text(), "yoby worktree delete api-fix corte") {
			t.Errorf("texto:\n%s", res.Text())
		}
		if slices.ContainsFunc(f.docker.steps, isDockerStep) {
			t.Errorf("tocó Docker: %v", f.docker.steps)
		}
	})
}

func TestWorktreeListSession(t *testing.T) {
	f := newWorktreeFixture(t, false)
	if _, err := f.create("fix-login"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.create("otro"); err != nil {
		t.Fatal(err)
	}
	f.docker.containers[0].Health = workspace.HealthHealthy
	f.zellij.open("fix-login")
	res, err := f.list()
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Worktrees) != 2 || res.Worktrees[0].Session != "alive" || res.Worktrees[1].Session != "absent" {
		t.Fatalf("worktrees = %+v", res.Worktrees)
	}
}

// attach corre `yoby attach --worktree` y devuelve el paso de conexión, si lo
// hubo: el del host en local y el que recibe el yoby del target por `ssh -t`.
func (f *worktreeFixture) attach(t *testing.T, opts AttachOptions) (*plan.AttachStep, error) {
	t.Helper()
	opts.Workspace = f.ws
	host := &openRecordingApplier{}
	f.deps.open.hostApplier = host
	before := 0
	if f.remote != nil {
		before = len(f.remote.attachArgs)
	}
	_, err := attachAt(context.Background(), f.fx.catalogDir, f.fx.localFile, opts, f.deps.open)
	if f.remote != nil {
		f.remote.waitServer(t)
		if len(f.remote.attachArgs) > before {
			step := decodeRemoteAttach(t, f.remote.attachArgs[len(f.remote.attachArgs)-1])
			return &step, err
		}
		return nil, err
	}
	for _, p := range host.plans {
		for _, st := range p.Steps {
			if a, ok := st.(plan.AttachStep); ok {
				return &a, err
			}
		}
	}
	return nil, err
}

// ADR-0046: attach --worktree crea la sesión propia del worktree si falta y
// la reutiliza después.
func TestAttachWorktree(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		f.docker.containers[0].Health = workspace.HealthHealthy
		z := f.zellij
		for i := range 2 {
			step, err := f.attach(t, AttachOptions{Worktree: "fix-login"})
			if err != nil {
				t.Fatalf("attach %d: %v", i, err)
			}
			if step == nil || step.SessionName != "worktree--fix-login" || step.WorkDir != "/workspace/worktrees/fix-login/api" ||
				!step.LiveOnly || !strings.HasPrefix(step.Env["ZELLIJ_SOCKET_DIR"], "/tmp/yl/") {
				t.Fatalf("paso de conexión %d = %+v", i, step)
			}
		}
		if !slices.Equal(z.created, []string{"worktree--fix-login"}) {
			t.Errorf("sesiones creadas = %v", z.created)
		}
		// La sesión del workspace no se tocó.
		if step, err := f.attach(t, AttachOptions{}); err != nil || step == nil || step.SessionName == "worktree--fix-login" || step.LiveOnly {
			t.Errorf("attach sin --worktree = %+v, %v", step, err)
		}
	})
}

func TestAttachWorktreeRefuses(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		f.docker.containers[0].Health = workspace.HealthHealthy
		z := f.zellij
		refuse := func(t *testing.T, opts AttachOptions, code string) {
			t.Helper()
			step, err := f.attach(t, opts)
			requireErrCode(t, err, code)
			if step != nil || len(z.created) != 0 {
				t.Errorf("no debía conectar ni crear sesiones: %+v, %v", step, z.created)
			}
		}
		t.Run("no existe", func(t *testing.T) { refuse(t, AttachOptions{Worktree: "nada"}, "worktree.not_found") })
		t.Run("con --lane", func(t *testing.T) { refuse(t, AttachOptions{Worktree: "fix-login", Lane: "x"}, "cli.usage") })
		t.Run("ocupado", func(t *testing.T) {
			release, err := localTarget{workspaceLockBase: f.lockBase()}.LockWorkspace("yoby-1000-" + f.ws)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			refuse(t, AttachOptions{Worktree: "fix-login"}, "workspace.busy")
		})
		t.Run("contenedor sin el montaje", func(t *testing.T) {
			mounts := f.docker.containers[0].Mounts
			f.docker.containers[0].Mounts = mounts[:1]
			defer func() { f.docker.containers[0].Mounts = mounts }()
			refuse(t, AttachOptions{Worktree: "fix-login"}, "worktree.needs_recreate")
		})
		t.Run("sin terminal", func(t *testing.T) {
			tty := f.deps.open.hasInteractiveTTY
			f.deps.open.hasInteractiveTTY = func() bool { return false }
			defer func() { f.deps.open.hasInteractiveTTY = tty }()
			refuse(t, AttachOptions{Worktree: "fix-login"}, "terminal.required")
		})
		t.Run("contenedor apagado", func(t *testing.T) {
			f.docker.containers[0].Running = false
			defer func() { f.docker.containers[0].Running = true }()
			refuse(t, AttachOptions{Worktree: "fix-login"}, "workspace.not_running")
		})
	})
}

func (f *worktreeFixture) openTab(name string, socket string) (WorktreeOpenResult, *openRecordingApplier, error) {
	host := &openRecordingApplier{}
	f.deps.open.hostApplier = host
	find := func(dir, ws string) (string, bool) {
		if dir != "/run/user/1000/yoby/kitty" || ws != f.ws {
			return "", false
		}
		return socket, socket != ""
	}
	getenv := func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return "/run/user/1000"
		}
		return ""
	}
	res, err := worktreeOpenAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorktreeOpenOptions{Workspace: f.ws, Name: name}, f.deps, find, getenv)
	return res, host, err
}

// ADR-0046: worktree open abre (o enfoca) el tab del worktree en la ventana
// de kitty del workspace, o una ventana aparte con ghostty.
func TestWorktreeOpen(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		t.Run("contenedor apagado", func(t *testing.T) {
			f.docker.containers[0].Running = false
			defer func() { f.docker.containers[0].Running = true }()
			_, host, err := f.openTab("fix-login", "/run/k.sock")
			requireErrCode(t, err, "workspace.not_running")
			if !strings.Contains(err.Error(), "yoby open api-fix") || len(host.plans) != 0 {
				t.Errorf("err = %v, planes = %v", err, host.plans)
			}
		})
		f.docker.containers[0].Health = workspace.HealthHealthy
		t.Run("no existe", func(t *testing.T) {
			_, host, err := f.openTab("nada", "/run/k.sock")
			requireErrCode(t, err, "worktree.not_found")
			if len(host.plans) != 0 {
				t.Errorf("planes = %v", host.plans)
			}
		})
		t.Run("kitty sin ventana", func(t *testing.T) {
			_, host, err := f.openTab("fix-login", "")
			requireErrCode(t, err, "worktree.no_window")
			if !strings.Contains(err.Error(), "yoby open api-fix") || len(host.plans) != 0 {
				t.Errorf("err = %v, planes = %v", err, host.plans)
			}
		})
		t.Run("kitty", func(t *testing.T) {
			res, host, err := f.openTab("fix-login", "/run/k.sock")
			if err != nil {
				t.Fatal(err)
			}
			if res.Place != ForwardInTab || len(host.plans) != 1 {
				t.Fatalf("res = %+v, planes = %v", res, host.plans)
			}
			tab, ok := host.plans[0].Steps[0].(plan.KittyTabStep)
			if !ok || tab.Socket != "/run/k.sock" || tab.MarkVar != "yoby_worktree" || tab.Mark != "fix-login" ||
				!slices.Equal(tab.Args, []string{"/abs/yoby", "attach", "api-fix", "--worktree", "fix-login"}) {
				t.Errorf("pestaña = %+v", host.plans[0].Steps[0])
			}
		})
		t.Run("ghostty", func(t *testing.T) {
			detect := f.deps.open.detectTerminals
			f.deps.open.detectTerminals = func() local.InstalledTerminals { return local.InstalledTerminals{GhosttyPath: "/fake/ghostty"} }
			defer func() { f.deps.open.detectTerminals = detect }()
			res, host, err := f.openTab("fix-login", "")
			if err != nil {
				t.Fatal(err)
			}
			step, ok := host.plans[0].Steps[0].(plan.TerminalLaunchStep)
			if res.Place != ForwardInWindow || !ok || !slices.Contains(step.Args, "--title=yoby · api-fix · fix-login") {
				t.Errorf("res = %+v, paso = %+v", res, host.plans[0].Steps[0])
			}
		})
	})
}

// ADR-0046: el tab enfocado se reconoce por el socket de la ventana, que es
// `<ws>-<ppid>.sock` para el proceso de un atajo.
func TestFocusedWorktreeTab(t *testing.T) {
	runtime, err := os.MkdirTemp("", "yb-rt-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runtime) })
	dir := filepath.Join(runtime, "yoby", "kitty")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "api-fix-4242.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	getenv := func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return runtime
		}
		return ""
	}
	kitty := func() local.InstalledTerminals { return local.InstalledTerminals{KittyPath: "/fake/kitty"} }
	tab := func(vars map[string]string, err error) func(context.Context, string, string) (map[string]string, error) {
		return func(_ context.Context, bin, socket string) (map[string]string, error) {
			if bin != "/fake/kitty" || socket != filepath.Join(dir, "api-fix-4242.sock") {
				t.Errorf("kitty %s, socket %s", bin, socket)
			}
			return vars, err
		}
	}
	ctx := context.Background()
	if !focusedWorktreeTab(ctx, "api-fix", getenv, 4242, kitty, tab(map[string]string{"yoby_worktree": "fix-login"}, nil)) {
		t.Error("no reconoció el tab del worktree")
	}
	if focusedWorktreeTab(ctx, "api-fix", getenv, 4242, kitty, tab(map[string]string{"yoby_tab": "workspace"}, nil)) {
		t.Error("el tab del workspace contó como un worktree")
	}
	// Sin poder leer el tab: no se arriesga a escribir en la sesión.
	if !focusedWorktreeTab(ctx, "api-fix", getenv, 4242, kitty, tab(nil, errors.New("roto"))) {
		t.Error("un fallo de kitty no contó como un worktree")
	}
	// Otro proceso (no un atajo de esa ventana) u otro workspace.
	none := tab(nil, errors.New("no se debía preguntar"))
	if focusedWorktreeTab(ctx, "api-fix", getenv, 1, kitty, none) || focusedWorktreeTab(ctx, "otro", getenv, 4242, kitty, none) ||
		focusedWorktreeTab(ctx, "api-fix", func(string) string { return "" }, 4242, kitty, none) {
		t.Error("contó como atajo sin el socket de su ventana")
	}
}

// Un contenedor de otra raíz da workspace.foreign_container en cada comando
// de worktrees, sin pánico al soltar la conexión.
func TestWorktreeForeignContainer(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		f.docker.containers = nil
		f.docker.add(f.ws, t.TempDir(), true)
		if _, err := f.list(); !isCode(err, "workspace.foreign_container") {
			t.Fatalf("list = %v", err)
		}
		if _, err := f.create("fix-login"); !isCode(err, "workspace.foreign_container") {
			t.Fatalf("create = %v", err)
		}
		if _, err := f.deleteWT(WorktreeDeleteOptions{}); !isCode(err, "workspace.foreign_container") {
			t.Fatalf("delete = %v", err)
		}
	})
}
