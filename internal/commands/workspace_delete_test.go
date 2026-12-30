package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/clipboard"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/terminal"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// deleteFixture es un workspace completo y listo para borrar: un repositorio
// subido, un archivo en sandbox/, su contenedor en marcha y el catálogo en git.
type deleteFixture struct {
	*lifecycleFixture
	api  string
	root string
	// answer es lo que se escribe en la terminal; prompts, lo que se preguntó.
	answer  string
	typed   string
	prompts []string
	// beforeAnswer corre mientras se espera la respuesta.
	beforeAnswer func()
}

func newDeleteFixture(t *testing.T, remote bool) *deleteFixture {
	t.Helper()
	requireTestGitRelativeWorktrees(t)
	f := &deleteFixture{lifecycleFixture: newLifecycleFixture(t, remote)}
	f.root = filepath.Dir(filepath.Dir(f.wsDir))
	for _, sub := range workspace.WorkspaceSubdirs {
		if err := os.MkdirAll(filepath.Join(f.wsDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.api = filepath.Join(f.wsDir, "repositories", "api")
	reviewRepo(t, f.api)
	writeFixture(t, filepath.Join(f.wsDir, "sandbox", "x"), "1", 0o600)
	writeFixture(t, filepath.Join(f.root, "user", "perfil"), "1", 0o600)
	writeFixture(t, filepath.Join(f.root, "workspaces", "otro", "z"), "1", 0o600)
	reviewGit(t, f.fx.catalogDir, "init", "-q")
	reviewGit(t, f.fx.catalogDir, "add", ".")
	reviewGit(t, f.fx.catalogDir, "commit", "-qm", "inicial")
	reviewGit(t, f.fx.catalogDir, "config", "user.name", "T")
	reviewGit(t, f.fx.catalogDir, "config", "user.email", "t@example.test")
	f.docker.add(f.ws, f.wsDir, true)
	// Un workspace que se abrió tiene registrada su experiencia.
	storeTestExperience(t, openFixture{wsDir: f.wsDir}, testExperienceID, "")

	// La lectura real de la terminal, sobre lo que se «escribe»: una línea, o
	// typed tal cual.
	f.deps.ask = func(prompt string) (string, error) {
		f.prompts = append(f.prompts, prompt)
		if f.beforeAnswer != nil {
			f.beforeAnswer()
		}
		in := f.answer + "\n"
		if f.typed != "" {
			in = f.typed
		}
		return clipboard.TerminalAsk(strings.NewReader(in), io.Discard, prompt)
	}
	return f
}

func bothDeleteFixtures(t *testing.T, fn func(t *testing.T, f *deleteFixture)) {
	for _, remote := range []bool{false, true} {
		name := "local"
		if remote {
			name = "remoto"
		}
		t.Run(name, func(t *testing.T) { fn(t, newDeleteFixture(t, remote)) })
	}
}

func (f *deleteFixture) delete(opts WorkspaceDeleteOptions) (WorkspaceDeleteResult, error) {
	opts.Workspace = f.ws
	return workspaceDeleteAt(context.Background(), f.fx.catalogDir, f.fx.localFile, opts, f.deps)
}

func (f *deleteFixture) card() string {
	return filepath.Join(f.fx.catalogDir, "workspaces", f.ws+".toml")
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// requireDeleted exige que no quede nada del workspace, ni nada ajeno tocado.
func (f *deleteFixture) requireDeleted(t *testing.T) {
	t.Helper()
	for _, p := range []string{f.wsDir, filepath.Join(f.root, "workspaces", ".deleting-"+f.ws), f.card()} {
		if pathExists(p) {
			t.Errorf("quedó %s", p)
		}
	}
	if len(f.docker.containers) != 0 || !slices.Contains(f.docker.steps, plan.KindNetworkRemove) {
		t.Errorf("Docker = %v, %+v", f.docker.steps, f.docker.containers)
	}
	for _, p := range []string{filepath.Join(f.root, "user", "perfil"), filepath.Join(f.root, "workspaces", "otro", "z")} {
		if !pathExists(p) {
			t.Errorf("no debía borrar %s", p)
		}
	}
	if head, clean := f.catalogHead(t); !strings.Contains(head, "borrar workspace "+f.ws) || !clean {
		t.Errorf("catálogo: último commit %q, limpio %v", head, clean)
	}
}

func (f *deleteFixture) catalogHead(t *testing.T) (subject string, clean bool) {
	t.Helper()
	out := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = f.fx.catalogDir
		b, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(b))
	}
	return out("log", "-1", "--format=%s"), out("status", "--porcelain") == ""
}

// requireUntouched exige que todo siga como estaba, con el contenedor en
// running.
func (f *deleteFixture) requireUntouched(t *testing.T, running bool) {
	t.Helper()
	if !pathExists(f.api) || !pathExists(f.card()) || !pathExists(filepath.Join(f.wsDir, "sandbox", "x")) {
		t.Error("la carpeta y el catálogo debían seguir")
	}
	if len(f.docker.containers) != 1 || f.docker.containers[0].Running != running {
		t.Errorf("contenedor = %+v, esperaba en marcha=%v", f.docker.containers, running)
	}
}

func (f *deleteFixture) dirty(t *testing.T) {
	t.Helper()
	writeFixture(t, filepath.Join(f.api, "nuevo.go"), "x", 0o600)
}

func TestWorkspaceDeleteInTerminal(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		f.deps.interactive = func() bool { return true }

		// En riesgo, un sí no alcanza.
		f.dirty(t)
		f.answer = "s"
		if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.delete_cancelled") {
			t.Fatalf("respuesta «s» = %v", err)
		}
		f.requireUntouched(t, true)
		if !strings.Contains(f.prompts[0], "api: 1 archivo sin commitear") || !strings.Contains(f.prompts[0], "escribe el nombre") {
			t.Errorf("pregunta = %q", f.prompts[0])
		}
		// --yes tampoco: sigue pidiendo el nombre.
		f.answer = ""
		if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); !isCode(err, "workspace.delete_cancelled") || len(f.prompts) != 2 {
			t.Fatalf("--yes en riesgo = %v, %d preguntas", err, len(f.prompts))
		}
		f.requireUntouched(t, true)

		// Con el nombre exacto, se borra con esos cambios.
		f.answer = f.ws
		res, err := f.delete(WorkspaceDeleteOptions{})
		if err != nil || !res.Deleted || !res.AtRisk || res.Target != f.target {
			t.Fatalf("con el nombre = %+v, %v", res, err)
		}
		f.requireDeleted(t)
	})
}

// Solo confirma una línea completa con el nombre exacto, o un sí.
func TestWorkspaceDeleteExactAnswer(t *testing.T) {
	f := newDeleteFixture(t, false)
	f.deps.interactive = func() bool { return true }
	refuse := func(typed ...string) {
		t.Helper()
		for _, f.typed = range typed {
			if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.delete_cancelled") {
				t.Fatalf("respuesta %q = %v", f.typed, err)
			}
			f.requireUntouched(t, true)
		}
	}
	// Sin riesgo: una respuesta cortada por el fin de la entrada no es un sí.
	refuse("s", "n\n", "\n", f.ws+"\n")
	f.dirty(t)
	refuse(" "+f.ws+" \n", f.ws, "s\n", "\n", strings.ToUpper(f.ws)+"\n", f.ws+"x\n")
	f.typed = f.ws + "\n"
	if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || !res.Deleted {
		t.Fatalf("nombre exacto = %+v, %v", res, err)
	}
}

// Cada riesgo por separado alcanza para que --yes se niegue, sin tocar nada, y
// la revisión dice cuál es. Los que Git calla (ronda 1 de la revisión) quedan
// como no revisados.
func TestWorkspaceDeleteEachRisk(t *testing.T) {
	configure := func(t *testing.T, f *deleteFixture, args ...string) {
		reviewGit(t, f.api, append([]string{"config"}, args...)...)
	}
	// second deja un segundo commit subido, con el archivo more.
	second := func(t *testing.T, f *deleteFixture) {
		writeFixture(t, filepath.Join(f.api, "more"), "second\n", 0o644)
		reviewGit(t, f.api, "add", ".")
		reviewGit(t, f.api, "commit", "-qm", "c2")
		reviewGit(t, f.api, "push", "-q", "origin", "main")
	}
	unpushedOn := func(t *testing.T, f *deleteFixture, branch string) {
		reviewGit(t, f.api, "switch", "-q", "-c", branch)
		reviewGit(t, f.api, "commit", "-q", "--allow-empty", "-m", "sin subir")
		reviewGit(t, f.api, "switch", "-q", "main")
	}
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, f *deleteFixture)
		want  string // en la revisión de api
	}{
		{"un stash", func(t *testing.T, f *deleteFixture) {
			second(t, f)
			writeFixture(t, filepath.Join(f.api, "more"), "otro\n", 0o644)
			reviewGit(t, f.api, "stash", "-q")
		}, "1 stash"},
		{"una rama sin subir", func(t *testing.T, f *deleteFixture) { unpushedOn(t, f, "feat/x") }, "1 commit de feat/x sin subir"},
		{"un HEAD separado", func(t *testing.T, f *deleteFixture) {
			reviewGit(t, f.api, "switch", "-q", "--detach")
			reviewGit(t, f.api, "commit", "-q", "--allow-empty", "-m", "suelto")
		}, "1 commit de un HEAD separado sin subir"},
		{"un cambio oculto en el índice", func(t *testing.T, f *deleteFixture) {
			second(t, f)
			reviewGit(t, f.api, "update-index", "--skip-worktree", "more")
			writeFixture(t, filepath.Join(f.api, "more"), "oculto\n", 0o644)
		}, "1 archivo marcado en el índice"},
		{"un rebase a medias con autostash", func(t *testing.T, f *deleteFixture) {
			second(t, f)
			writeFixture(t, filepath.Join(f.api, "more"), "sin commitear\n", 0o644)
			t.Setenv("GIT_SEQUENCE_EDITOR", "sed -i s/^pick/edit/")
			reviewGit(t, f.api, "rebase", "-q", "-i", "--autostash", "HEAD~1")
			if !pathExists(filepath.Join(f.api, ".git", "rebase-merge", "autostash")) {
				t.Fatal("el rebase debía apartar el cambio")
			}
		}, "a medias (rebase)"},
		{"una carpeta de ramas ilegible", func(t *testing.T, f *deleteFixture) {
			unpushedOn(t, f, "feat/x")
			unreadable(t, filepath.Join(f.api, ".git", "refs", "heads", "feat"))
		}, "refs/heads/feat"},
		{"los worktrees registrados, ilegibles", func(t *testing.T, f *deleteFixture) {
			gone := filepath.Join(f.wsDir, "sandbox", "wt")
			reviewGit(t, f.api, "worktree", "add", "-q", "--detach", gone)
			reviewGit(t, gone, "commit", "-q", "--allow-empty", "-m", "suelto")
			unreadable(t, filepath.Join(f.api, ".git", "worktrees"))
		}, ".git/worktrees"},
		{"un archivo que solo difiere en mayúsculas", func(t *testing.T, f *deleteFixture) {
			second(t, f)
			configure(t, f, "core.ignorecase", "true")
			writeFixture(t, filepath.Join(f.api, "MORE"), "nuevo\n", 0o644)
		}, "1 archivo sin commitear"},
		{"un cambio con el mismo tamaño y la misma fecha", func(t *testing.T, f *deleteFixture) {
			second(t, f)
			configure(t, f, "core.checkStat", "minimal")
			configure(t, f, "core.trustctime", "false")
			more := filepath.Join(f.api, "more")
			// Una fecha vieja: así el índice no duda de ella.
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(more, old, old); err != nil {
				t.Fatal(err)
			}
			reviewGit(t, f.api, "status")
			// Git compara la fecha de cambio del inodo en segundos.
			time.Sleep(1100 * time.Millisecond)
			if err := os.WriteFile(more, []byte("secret\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(more, old, old); err != nil {
				t.Fatal(err)
			}
		}, "1 archivo sin commitear"},
		{"un filtro que oculta un cambio", func(t *testing.T, f *deleteFixture) {
			second(t, f)
			writeFixture(t, filepath.Join(f.api, "more"), "secret\n", 0o644)
			writeFixture(t, filepath.Join(f.api, ".git", "info", "attributes"), "more filter=normalize\n", 0o644)
			configure(t, f, "filter.normalize.clean", "sed s/secret/second/")
			// Git lo anota como limpio en el índice; después el filtro deja de
			// verse, como si estuviera en la configuración del contenedor.
			reviewGit(t, f.api, "status")
			configure(t, f, "--unset", "filter.normalize.clean")
		}, "filtro de Git (normalize)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeleteFixture(t, false)
			tc.setup(t, f)
			_, err := f.delete(WorkspaceDeleteOptions{Yes: true, JSON: true})
			if !isCode(err, "workspace.unsaved_work") {
				t.Fatalf("--yes = %v", err)
			}
			e, _ := AsError(err)
			res := e.Details.(WorkspaceDeleteResult)
			if risks := strings.Join(res.Checkouts[0].Risks(), "\n"); !strings.Contains(risks, tc.want) {
				t.Fatalf("riesgos = %q, esperaba %q", risks, tc.want)
			}
			f.requireUntouched(t, true)
		})
	}
}

// unreadable quita todos los permisos de dir mientras dura el test.
func unreadable(t *testing.T, dir string) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root lee cualquier carpeta")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestWorkspaceDeleteSafe(t *testing.T) {
	t.Run("sí o no", func(t *testing.T) {
		bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
			f.deps.interactive = func() bool { return true }
			writeFixture(t, filepath.Join(f.api, ".git", "info", "exclude"), ".env\n", 0o600)
			writeFixture(t, filepath.Join(f.api, ".env"), "S=1", 0o600)
			f.answer = "n"
			if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.delete_cancelled") {
				t.Fatalf("respuesta «n» = %v", err)
			}
			f.requireUntouched(t, true)
			for _, want := range []string{"en marcha", "Entradas ignoradas por Git: api: 1", "sandbox/", "No hay trabajo en riesgo", "[s/N]"} {
				if !strings.Contains(f.prompts[0], want) {
					t.Errorf("falta %q en la pregunta:\n%s", want, f.prompts[0])
				}
			}
			f.answer = "s"
			if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || !res.Deleted {
				t.Fatalf("respuesta «s» = %+v, %v", res, err)
			}
			f.requireDeleted(t)
			// La segunda revisión corre con el contenedor ya detenido, y la
			// carpeta se borra al final.
			want := []plan.StepKind{plan.KindContainerStop, plan.KindContainerRemove, plan.KindNetworkRemove, plan.KindDiscardDir}
			if !slices.Equal(f.docker.steps, want) {
				t.Errorf("pasos = %v", f.docker.steps)
			}
			// Ya no existe.
			if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.not_found") {
				t.Errorf("repetido = %v", err)
			}
		})
	})
	t.Run("--yes en una terminal no pregunta", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		f.deps.interactive = func() bool { return true }
		if res, err := f.delete(WorkspaceDeleteOptions{Yes: true}); err != nil || !res.Deleted || len(f.prompts) != 0 {
			t.Fatalf("= %+v, %v, %d preguntas", res, err, len(f.prompts))
		}
		f.requireDeleted(t)
	})
	t.Run("ya se borró desde otro host", func(t *testing.T) {
		bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
			f.docker.containers = nil
			if err := os.RemoveAll(f.wsDir); err != nil {
				t.Fatal(err)
			}
			if res, err := f.delete(WorkspaceDeleteOptions{Yes: true}); err != nil || !res.Deleted || res.Container != WorkspaceNotCreated {
				t.Fatalf("= %+v, %v", res, err)
			}
			f.requireDeleted(t)
		})
	})
}

func TestWorkspaceDeleteWithoutAsking(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		f.dirty(t)
		// Solo la revisión, también con terminal si es --json.
		f.deps.interactive = func() bool { return true }
		res, err := f.delete(WorkspaceDeleteOptions{JSON: true})
		if err != nil || res.Deleted || !res.AtRisk || res.Container != WorkspaceRunning || len(res.Checkouts) != 1 || res.Checkouts[0].Changes != 1 {
			t.Fatalf("revisión = %+v, %v", res, err)
		}
		raw, err := json.Marshal(res)
		if err != nil || !strings.Contains(string(raw), `"deleted":false`) || !strings.Contains(string(raw), `"repositories":[{"repository":"api"`) {
			t.Fatalf("JSON = %s, %v", raw, err)
		}
		f.deps.interactive = func() bool { return false }
		if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || res.Deleted || !strings.Contains(res.Text(), "--yes --discard-work "+f.ws) {
			t.Fatalf("sin terminal = %+v, %v", res, err)
		}

		// --yes no alcanza con trabajo en riesgo, y los detalles lo explican.
		_, err = f.delete(WorkspaceDeleteOptions{Yes: true, JSON: true})
		if !isCode(err, "workspace.unsaved_work") {
			t.Fatalf("--yes = %v", err)
		}
		e, _ := AsError(err)
		if details, ok := e.Details.(WorkspaceDeleteResult); !ok || !details.AtRisk || details.Deleted {
			t.Fatalf("detalles = %+v", e.Details)
		}
		f.requireUntouched(t, true)
		if len(f.docker.steps) != 0 || len(f.prompts) != 0 {
			t.Fatalf("no debía tocar ni preguntar nada: %v, %q", f.docker.steps, f.prompts)
		}

		res, err = f.delete(WorkspaceDeleteOptions{Yes: true, Discard: true, DiscardWork: f.ws, JSON: true})
		if err != nil || !res.Deleted {
			t.Fatalf("--discard-work = %+v, %v", res, err)
		}
		f.requireDeleted(t)
	})
}

// Borrado el workspace, sus ventanas en este host se cierran, solo después de
// confirmar (ADR-0045).
func TestWorkspaceDeleteClosesWindows(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		real := f.deps.open.hostApplier
		rec := &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			if len(p.Steps) > 0 && p.Steps[0].Kind() == plan.KindWindowsClose {
				return nil
			}
			return real.Apply(ctx, p)
		}}
		f.deps.open.hostApplier = rec
		f.deps.open.windows = func(context.Context) ([]terminal.Window, error) {
			return []terminal.Window{{Address: "0x2", Class: "dev.yoby.ws-" + f.ws, PID: 77}}, nil
		}
		f.deps.interactive = func() bool { return false }
		if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || res.Deleted || len(closeSteps(rec)) != 0 {
			t.Fatalf("sin confirmar = %+v, %v, %+v", res, err, rec.plans)
		}
		res, err := f.delete(WorkspaceDeleteOptions{Yes: true})
		if err != nil || !res.Deleted {
			t.Fatalf("borrar = %+v, %v", res, err)
		}
		if steps := closeSteps(rec); len(steps) != 1 || fmt.Sprint(steps[0]) != fmt.Sprint(plan.WindowsCloseStep{Binary: "/fake/kitty", Class: "dev.yoby.ws-" + f.ws, Workspace: f.ws, PIDs: []int{77}}) {
			t.Fatalf("cierre = %+v", steps)
		}
	})
}

// La revisión nombra lo que se borraría en cada lane, también si está a salvo
// y aunque solo exista ahí.
func TestWorkspaceDeleteShowsLaneRepositories(t *testing.T) {
	f := newDeleteFixture(t, false)
	reviewRepo(t, filepath.Join(f.wsDir, "lanes", "aux", "solo-aux"))
	if err := os.Mkdir(filepath.Join(f.wsDir, "lanes", "vacia"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := f.delete(WorkspaceDeleteOptions{})
	if err != nil || res.AtRisk {
		t.Fatalf("revisión = %+v, %v", res, err)
	}
	if !strings.Contains(res.Text(), "Repositorios: api\n") || !strings.Contains(res.Text(), "Lanes: aux (solo-aux), vacia\n") {
		t.Fatalf("texto:\n%s", res.Text())
	}
}

func TestWorkspaceDeleteUsage(t *testing.T) {
	f := newDeleteFixture(t, false)
	f.deps.open.dockerCheck = func(context.Context) error { t.Error("un error de uso no debe tocar el target"); return nil }
	for _, opts := range []WorkspaceDeleteOptions{
		{Discard: true, DiscardWork: f.ws},
		{Yes: true, Discard: true, DiscardWork: "otro"},
		{Yes: true, Discard: true},
	} {
		_, err := f.delete(opts)
		if !isCode(err, "cli.usage") || CategoryOf(err) != CategoryUsage {
			t.Errorf("%+v = %v", opts, err)
		}
	}
	f.requireUntouched(t, true)
}

// Trabajo que aparece entre la revisión y la confirmación.
func TestWorkspaceDeleteChangedWhileAsking(t *testing.T) {
	t.Run("un archivo nuevo", func(t *testing.T) {
		bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
			f.deps.interactive = func() bool { return true }
			f.answer = "s"
			f.beforeAnswer = func() { f.dirty(t) }
			_, err := f.delete(WorkspaceDeleteOptions{})
			if !isCode(err, "workspace.unsaved_work") || !strings.Contains(err.Error(), "api: 1 archivo sin commitear") {
				t.Fatalf("error = %v", err)
			}
			f.requireUntouched(t, false)
			if !pathExists(filepath.Join(f.api, "nuevo.go")) {
				t.Error("nuevo.go debía seguir")
			}
		})
	})
	t.Run("una carpeta que Git no puede leer", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root lee cualquier carpeta")
		}
		f := newDeleteFixture(t, false)
		f.deps.interactive = func() bool { return true }
		f.answer = "s"
		priv := filepath.Join(f.api, "privada")
		f.beforeAnswer = func() {
			if err := os.Mkdir(priv, 0); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(func() { _ = os.Chmod(priv, 0o755) })
		if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.unsaved_work") || !strings.Contains(err.Error(), "privada") {
			t.Fatalf("error = %v", err)
		}
		f.requireUntouched(t, false)
	})
}

func TestWorkspaceDeleteRefusals(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		yes := WorkspaceDeleteOptions{Yes: true}

		release, err := localTarget{workspaceLockBase: f.lockBase()}.LockWorkspace("yoby-1000-" + f.ws)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.delete(yes); !isCode(err, "workspace.busy") {
			t.Fatalf("ocupado = %v", err)
		}
		release()

		// Un enlace en el lugar reservado.
		aside := filepath.Join(f.root, "workspaces", ".deleting-"+f.ws)
		if err := os.Symlink(filepath.Join(f.root, "user"), aside); err != nil {
			t.Fatal(err)
		}
		if _, err := f.delete(yes); !isCode(err, "workspace.delete_failed") {
			t.Fatalf("enlace en el lugar reservado = %v", err)
		}
		if !pathExists(aside) || !pathExists(filepath.Join(f.root, "user", "perfil")) {
			t.Error("el enlace y user/ no debían cambiar")
		}
		if err := os.Remove(aside); err != nil {
			t.Fatal(err)
		}
		f.requireUntouched(t, true)

		// Contenedor de otra raíz.
		own := f.docker.containers
		f.docker.containers = nil
		f.docker.add(f.ws, t.TempDir(), true)
		if _, err := f.delete(yes); !isCode(err, "workspace.foreign_container") {
			t.Fatalf("ajeno = %v", err)
		}
		f.requireUntouched(t, true)
		f.docker.containers = own
		if len(f.docker.steps) != 0 {
			t.Errorf("no debía aplicar nada: %v", f.docker.steps)
		}
	})
}

// Un fallo en cada paso deja el workspace en el catálogo, y repetir el comando
// lo completa.
func TestWorkspaceDeleteRetry(t *testing.T) {
	for _, kind := range []plan.StepKind{plan.KindContainerStop, plan.KindContainerRemove, plan.KindNetworkRemove, plan.KindDiscardDir} {
		t.Run(string(kind), func(t *testing.T) {
			bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
				f.docker.fail[kind] = errors.New("docker network rm yoby-1000-api-fix_default: active endpoints")
				_, err := f.delete(WorkspaceDeleteOptions{Yes: true})
				if !isCode(err, "workspace.delete_failed") || !strings.Contains(err.Error(), "yoby-1000-api-fix_default") {
					t.Fatalf("error = %v", err)
				}
				if !pathExists(f.card()) || !pathExists(f.api) {
					t.Fatal("la ficha y la carpeta debían seguir")
				}
				delete(f.docker.fail, kind)
				if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); err != nil {
					t.Fatalf("repetido = %v", err)
				}
				f.requireDeleted(t)
			})
		})
	}

	t.Run("cortado a mitad de la carpeta", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		// Como queda si yoby muere después de apartar la carpeta.
		aside := filepath.Join(f.root, "workspaces", ".deleting-"+f.ws)
		if err := os.Rename(f.wsDir, aside); err != nil {
			t.Fatal(err)
		}
		f.docker.containers = nil
		res, err := f.delete(WorkspaceDeleteOptions{})
		if err != nil || !res.Leftover || res.AtRisk || !strings.Contains(res.Text(), "restos de un borrado anterior") {
			t.Fatalf("revisión = %+v, %v", res, err)
		}
		if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); err != nil {
			t.Fatal(err)
		}
		f.requireDeleted(t)
	})

	t.Run("falla el commit", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		hook := filepath.Join(f.fx.catalogDir, ".git", "hooks", "pre-commit")
		writeFixture(t, hook, "#!/bin/sh\nexit 1\n", 0o755)
		_, err := f.delete(WorkspaceDeleteOptions{Yes: true})
		if !isCode(err, "catalog.write_failed") || CategoryOf(err) != CategoryGeneral {
			t.Fatalf("error = %v", err)
		}
		if !pathExists(f.card()) || pathExists(f.wsDir) {
			t.Fatal("la ficha debía seguir, y la carpeta no")
		}
		if err := os.Remove(hook); err != nil {
			t.Fatal(err)
		}
		if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); err != nil {
			t.Fatal(err)
		}
		f.requireDeleted(t)
	})

	t.Run("muere entre quitar la ficha y el commit", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		// Un proceso real que se mata a sí mismo en ese punto.
		cmd := exec.Command(os.Args[0], "-test.run=^TestWorkspaceDeleteCrashChild$")
		cmd.Env = append(os.Environ(), "YOBY_TEST_CRASH_CATALOG="+f.fx.catalogDir, "YOBY_TEST_CRASH_WS="+f.ws)
		var exit *exec.ExitError
		if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
			t.Fatalf("el proceso debía morir por SIGKILL: %v\n%s", err, out)
		}
		if err := os.RemoveAll(f.wsDir); err != nil {
			t.Fatal(err)
		}
		f.docker.containers = nil
		if _, clean := f.catalogHead(t); pathExists(f.card()) || clean {
			t.Fatal("la ficha debía faltar en el disco, con la baja sin registrar")
		}
		res, err := f.delete(WorkspaceDeleteOptions{Yes: true})
		if err != nil || !res.Deleted || res.Project != "api" || res.Target != "laptop" {
			t.Fatalf("repetido = %+v, %v", res, err)
		}
		f.requireDeleted(t)
	})

	t.Run("quien quitó la ficha a mano conserva la revisión", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		f.dirty(t)
		if err := os.Remove(f.card()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); !isCode(err, "workspace.unsaved_work") {
			t.Fatalf("error = %v", err)
		}
		if pathExists(f.card()) || !pathExists(f.api) {
			t.Fatal("no debía escribir la ficha ni tocar la carpeta")
		}
	})
}

// TestWorkspaceDeleteCrashChild es el proceso de «muere entre quitar la ficha y
// el commit»: aplica el plan real del catálogo y se mata antes del commit.
func TestWorkspaceDeleteCrashChild(t *testing.T) {
	dir := os.Getenv("YOBY_TEST_CRASH_CATALOG")
	if dir == "" {
		t.Skip("solo corre como proceso hijo")
	}
	p := catalogDeletePlan(dir, testWsID(os.Getenv("YOBY_TEST_CRASH_WS")))
	if len(p.Steps) != 2 || p.Steps[1].Kind() != plan.KindGitCommit {
		t.Fatalf("plan = %+v", p.Steps)
	}
	if err := local.NewExecutor().Apply(context.Background(), plan.Plan{Steps: p.Steps[:1]}); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	select {}
}

// Ctrl+C durante la pregunta deja todo como estaba y suelta la exclusión.
func TestWorkspaceDeleteInterrupted(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		f.deps.interactive = func() bool { return true }
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		block := make(chan struct{})
		t.Cleanup(func() { close(block) })
		f.deps.ask = func(string) (string, error) { cancel(); <-block; return "s", nil }
		_, err := workspaceDeleteAt(ctx, f.fx.catalogDir, f.fx.localFile, WorkspaceDeleteOptions{Workspace: f.ws}, f.deps)
		if !isCode(err, "workspace.delete_cancelled") {
			t.Fatalf("error = %v", err)
		}
		f.requireUntouched(t, true)
	})
}

// La revisión usa la experiencia registrada aunque sea de otro contrato; sin
// registro, la imagen del contenedor; y sin ninguna, nada se da por limpio.
func TestWorkspaceDeleteReviewImage(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		record := filepath.Join(f.wsDir, ".yoby", "experience.json")
		if err := os.Remove(record); err != nil {
			t.Fatal(err)
		}
		if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || res.AtRisk {
			t.Fatalf("imagen del contenedor = %+v, %v", res, err)
		}
		f.docker.containers = nil
		if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || !res.AtRisk || res.Checkouts[0].Unreviewed == "" {
			t.Fatalf("sin imagen = %+v, %v", res, err)
		}
		// Un registro dañado equivale a no tenerlo.
		writeFixture(t, record, "{", 0o600)
		if res, err := f.delete(WorkspaceDeleteOptions{}); err != nil || !res.AtRisk {
			t.Fatalf("registro dañado = %+v, %v", res, err)
		}
	})

	t.Run("registrada, de un contrato anterior", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		f.docker.containers = nil
		var asked []string
		f.deps.open.dockerImageDetails = func(ctx context.Context, ref string) (local.ImageInfo, error) {
			asked = append(asked, ref)
			return reviewPort().dockerImageDetails(ctx, "exp")
		}
		res, err := f.delete(WorkspaceDeleteOptions{})
		if err != nil || res.AtRisk || !slices.Equal(asked, []string{testExperienceID}) {
			t.Fatalf("= %+v, %v, imágenes %q", res, err, asked)
		}
	})
}

func TestWorkspaceDeleteReadOnlyFolders(t *testing.T) {
	f := newDeleteFixture(t, false)
	ro := filepath.Join(f.wsDir, "sandbox", "ro")
	writeFixture(t, filepath.Join(ro, "f"), "1", 0o400)
	if err := os.Chmod(ro, fs.FileMode(0o555)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "user"), filepath.Join(f.wsDir, "sandbox", "afuera")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}
	f.requireDeleted(t)
}

// Borrar quita la entrada de escritorio de la ventana y su ícono en este
// host; si no están no es un error, y no poder quitarlos es un aviso
// (ADR-0041).
func TestWorkspaceDeleteRemovesDesktopEntry(t *testing.T) {
	paths := func(t *testing.T, ws string) (entry, svg string) {
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			t.Fatal("XDG_DATA_HOME sin aislar")
		}
		return filepath.Join(data, "applications", "dev.yoby.ws-"+ws+".desktop"),
			filepath.Join(data, "yoby", "icons", "dev.yoby.ws-"+ws+".svg")
	}
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		entry, svg := paths(t, f.ws)
		writeFixture(t, entry, "[Desktop Entry]\n", 0o644)
		writeFixture(t, svg, "<svg/>", 0o644)
		// La carpeta de sus íconos (ADR-0042), además del suelto de antes.
		dir := strings.TrimSuffix(svg, ".svg")
		writeFixture(t, filepath.Join(dir, "abc.svg"), "<svg/>", 0o644)
		other, _ := paths(t, "otro")
		writeFixture(t, other, "[Desktop Entry]\n", 0o644)
		res, err := f.delete(WorkspaceDeleteOptions{Yes: true})
		if err != nil || !res.Deleted || len(res.Warnings) != 0 {
			t.Fatalf("= %+v, %v", res, err)
		}
		if pathExists(entry) || pathExists(svg) || pathExists(dir) {
			t.Error("debía quitar la entrada y sus íconos")
		}
		if !pathExists(other) {
			t.Error("no debía tocar la entrada de otro workspace")
		}
	})
	t.Run("sin poder quitarla", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		entry, _ := paths(t, f.ws)
		// Una carpeta con algo adentro en lugar del archivo: no se borra.
		writeFixture(t, filepath.Join(entry, "x"), "1", 0o644)
		res, err := f.delete(WorkspaceDeleteOptions{Yes: true})
		if err != nil || !res.Deleted || len(res.Warnings) != 1 || !strings.Contains(res.Text(), "Aviso: no se pudo quitar el ícono de la ventana de api-fix en este host") {
			t.Fatalf("= %+v, %v\n%s", res, err, res.Text())
		}
		f.requireDeleted(t)
	})
}

// Borrar quita la última apertura de este host; cancelar la deja, y no poder
// quitarla es un aviso.
func TestWorkspaceDeleteForgetsLastOpened(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		id := mustID(t, f.ws)
		state := f.deps.open.hostState
		if _, err := state.recordOpened(id); err != nil {
			t.Fatal(err)
		}
		f.deps.interactive = func() bool { return true }
		f.answer = "n"
		if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.delete_cancelled") {
			t.Fatalf("cancelado = %v", err)
		}
		if state.lastOpened(id).IsZero() {
			t.Fatal("cancelar no debía quitar la última apertura")
		}
		f.answer = "s"
		res, err := f.delete(WorkspaceDeleteOptions{})
		if err != nil || !res.Deleted || len(res.Warnings) != 0 {
			t.Fatalf("borrado = %+v, %v", res, err)
		}
		if !state.lastOpened(id).IsZero() {
			t.Error("borrar debía quitar la última apertura")
		}
	})
	t.Run("sin poder quitarla", func(t *testing.T) {
		f := newDeleteFixture(t, false)
		f.deps.open.hostState = hostState{err: errors.New("sin HOME")}
		res, err := f.delete(WorkspaceDeleteOptions{Yes: true})
		if err != nil || !res.Deleted || len(res.Warnings) != 1 || !strings.Contains(res.Text(), "Aviso: no se pudo quitar la última apertura de api-fix en este host: sin HOME") {
			t.Fatalf("= %+v, %v\n%s", res, err, res.Text())
		}
		f.requireDeleted(t)
	})
}

// beforeApplier corre before antes de aplicar cada plan con el ejecutor real.
type beforeApplier struct{ before func() }

func (a beforeApplier) Apply(ctx context.Context, p plan.Plan) error {
	a.before()
	return local.NewExecutor().Apply(ctx, p)
}

// delete y workspace edit no se pisan la ficha en este host (ADR-0042): el
// segundo falla con workspace.busy y no cambia nada.
func TestWorkspaceDeleteAndEditShareTheCard(t *testing.T) {
	edit := func(f *deleteFixture, applier planApplier) (WorkspaceEditResult, error) {
		return workspaceEditAt(context.Background(), f.fx.catalogDir, WorkspaceEditOptions{ID: f.ws, SetIcon: true, Icon: "rings:x"}, applier)
	}

	t.Run("editar durante la confirmación del borrado", func(t *testing.T) {
		bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
			f.deps.interactive = func() bool { return true }
			f.answer = "n"
			before := readWorkspaceCard(t, f.fx.catalogDir, f.ws)
			var editErr error
			f.beforeAnswer = func() { _, editErr = edit(f, local.NewExecutor()) }
			if _, err := f.delete(WorkspaceDeleteOptions{}); !isCode(err, "workspace.delete_cancelled") {
				t.Fatalf("delete = %v", err)
			}
			requireCode(t, editErr, "workspace.busy", CategoryGeneral)
			if readWorkspaceCard(t, f.fx.catalogDir, f.ws) != before {
				t.Error("la ficha no debía cambiar")
			}
			if _, clean := f.catalogHead(t); !clean {
				t.Error("el catálogo quedó con cambios")
			}
			f.requireUntouched(t, true)
			// Terminado el borrado, el candado se soltó.
			if res, err := edit(f, local.NewExecutor()); err != nil || !res.Changed {
				t.Errorf("después del borrado cancelado: %+v, %v", res, err)
			}
		})
	})

	t.Run("borrar con una edición en curso", func(t *testing.T) {
		bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
			f.deps.interactive = func() bool { return true }
			f.answer = f.ws
			var deleteErr error
			res, err := edit(f, beforeApplier{before: func() { _, deleteErr = f.delete(WorkspaceDeleteOptions{Yes: true}) }})
			if err != nil || !res.Changed {
				t.Fatalf("edit = %+v, %v", res, err)
			}
			requireCode(t, deleteErr, "workspace.busy", CategoryGeneral)
			if len(f.prompts) != 0 {
				t.Errorf("delete no debía revisar ni preguntar: %q", f.prompts)
			}
			f.requireUntouched(t, true)
			if len(f.docker.steps) != 0 {
				t.Errorf("delete no debía tocar el target: %v", f.docker.steps)
			}
			if !strings.Contains(readWorkspaceCard(t, f.fx.catalogDir, f.ws), "rings:x") {
				t.Error("la edición debía quedar")
			}
		})
	})
}

// La revisión lista cada worktree de worktrees/ con sus repositorios, también
// el vacío; el trabajo de un worktree está en riesgo con su nombre, y borrar
// el workspace lo borra con la carpeta (ADR-0046).
func TestWorkspaceDeleteWorktrees(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		arreglo := filepath.Join(f.wsDir, "worktrees", "arreglo", "api")
		reviewRepo(t, arreglo)
		if err := os.MkdirAll(filepath.Join(f.wsDir, "worktrees", "vacio"), 0o755); err != nil {
			t.Fatal(err)
		}
		res, err := f.delete(WorkspaceDeleteOptions{})
		if err != nil || res.AtRisk {
			t.Fatalf("revisión = %+v, %v", res, err)
		}
		if !slices.Equal(res.Worktrees, []string{"arreglo", "vacio"}) || !strings.Contains(res.Text(), "Repositorios: api\n") || !strings.Contains(res.Text(), "Worktrees: arreglo (api), vacio\n") {
			t.Fatalf("worktrees = %v, texto:\n%s", res.Worktrees, res.Text())
		}

		writeFixture(t, filepath.Join(arreglo, "suelto.txt"), "x", 0o600)
		_, err = f.delete(WorkspaceDeleteOptions{Yes: true})
		if !isCode(err, "workspace.unsaved_work") || !strings.Contains(err.Error(), "api (worktree arreglo): 1 archivo sin commitear") {
			t.Fatalf("con trabajo en el worktree = %v", err)
		}
		f.requireUntouched(t, true)

		res, err = f.delete(WorkspaceDeleteOptions{Yes: true, Discard: true, DiscardWork: f.ws})
		if err != nil || !res.Deleted {
			t.Fatalf("--discard-work = %+v, %v", res, err)
		}
		f.requireDeleted(t)
	})
}

// «Datos de los servicios en la revisión» y «Workspace con una base»: los
// nombra sin contarlos como riesgo, borra lo suyo antes que la red, y se puede
// repetir si se cortó.
func TestWorkspaceDeleteServices(t *testing.T) {
	bothDeleteFixtures(t, func(t *testing.T, f *deleteFixture) {
		quickServices(t)
		if err := os.Chmod(f.root, 0o700); err != nil {
			t.Fatal(err)
		}
		f.docker.containers[0].Health, f.docker.containers[0].StartedAt = workspace.HealthHealthy, "t0"
		f.useServices(t, postgresFragment, "postgres:17")
		reviewGit(t, f.fx.catalogDir, "add", ".")
		reviewGit(t, f.fx.catalogDir, "commit", "-qm", "servicios")
		if _, err := f.serviceStart(); err != nil {
			t.Fatal(err)
		}
		// La base de otro workspace del mismo proyecto.
		other := map[string]string{workspace.LabelComposeProject: "yoby-1000-api-main", workspace.LabelComposeService: "postgres", workspace.LabelService: "postgres"}
		f.docker.containers = append(f.docker.containers, local.ContainerInfo{ID: "otra-pg", Running: true, Labels: other})
		f.docker.volumes = append(f.docker.volumes, local.VolumeInfo{Name: "yoby-1000-api-main_pg", Labels: other})

		res, err := f.delete(WorkspaceDeleteOptions{})
		if err != nil || res.Deleted || res.AtRisk || !slices.Equal(res.ServicesData, []string{"postgres"}) || !strings.Contains(res.Text(), "Datos de sus servicios: postgres") {
			t.Fatalf("revisión = %+v, %v", res, err)
		}
		// Confirmado en el manager sin haber visto la base: no borra ni apaga.
		if _, err := f.delete(WorkspaceDeleteOptions{Yes: true, JSON: true, Reviewed: &WorkspaceDeleteResult{}}); !isCode(err, "workspace.delete_changed") ||
			!strings.Contains(err.Error(), "postgres") || !f.docker.containers[0].Running || len(f.docker.volumes) != 2 {
			t.Fatalf("sin haberla visto = %v", err)
		}
		reviewed := res
		// Un fallo a la mitad: se repite y se completa.
		f.docker.fail[plan.KindVolumeRemove] = errors.New("volumen en uso")
		if _, err := f.delete(WorkspaceDeleteOptions{Yes: true}); !isCode(err, "workspace.delete_failed") {
			t.Fatalf("cortado = %v", err)
		}
		delete(f.docker.fail, plan.KindVolumeRemove)
		f.docker.steps = nil
		if res, err = f.delete(WorkspaceDeleteOptions{Yes: true, JSON: true, Reviewed: &reviewed}); err != nil || !res.Deleted {
			t.Fatalf("repetir = %+v, %v", res, err)
		}
		if v, n := slices.Index(f.docker.steps, plan.KindVolumeRemove), slices.Index(f.docker.steps, plan.KindNetworkRemove); v < 0 || n < v {
			t.Errorf("orden = %v", f.docker.steps)
		}
		if len(f.docker.containers) != 1 || f.docker.containers[0].ID != "otra-pg" || !f.docker.containers[0].Running || len(f.docker.volumes) != 1 {
			t.Errorf("quedaron %+v, %+v", f.docker.containers, f.docker.volumes)
		}
	})
}
