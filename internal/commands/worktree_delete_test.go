package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

func (f *worktreeFixture) deleteWT(opts WorktreeDeleteOptions) (WorktreeDeleteResult, error) {
	opts.Workspace = f.ws
	if opts.Name == "" {
		opts.Name = "fix-login"
	}
	return worktreeDeleteAt(context.Background(), f.fx.catalogDir, f.fx.localFile, opts, f.deps)
}

// worktreeCheckout es la carpeta de repo en el worktree name.
func (f *worktreeFixture) worktreeCheckout(name, repo string) string {
	return filepath.Join(f.wsDir, "worktrees", name, repo)
}

// requireWorktreeIntact comprueba que fix-login sigue completo.
func (f *worktreeFixture) requireWorktreeIntact(t *testing.T) {
	t.Helper()
	res, err := f.list()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Worktrees {
		if w.Name == "fix-login" {
			if !w.Complete {
				t.Errorf("fix-login quedó incompleto: %v", w.Missing)
			}
			return
		}
	}
	t.Error("fix-login ya no está")
}

// ADR-0046, «Borrar un worktree», «Sin trabajo en riesgo»: con un sí, no
// quedan la carpeta, las ramas, las marcas ni la sesión.
func TestWorktreeDelete(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		f.docker.containers[0].Health = workspace.HealthHealthy
		z := f.zellij
		z.open("fix-login")

		// Sin terminal ni --yes: solo informa.
		res, err := f.deleteWT(WorktreeDeleteOptions{})
		if err != nil || res.Deleted || res.AtRisk || len(res.Checkouts) != 2 || !strings.Contains(res.Text(), "repite con --yes para borrarlo") {
			t.Fatalf("revisión = %+v, %v", res, err)
		}
		f.requireWorktreeIntact(t)

		f.deps.interactive = func() bool { return true }
		f.answer = "s"
		res, err = f.deleteWT(WorktreeDeleteOptions{})
		if err != nil || !res.Deleted {
			t.Fatalf("borrado = %+v, %v", res, err)
		}
		if len(f.prompts) != 1 || !strings.Contains(f.prompts[0], "[s/N]") {
			t.Errorf("preguntas = %q", f.prompts)
		}
		f.requireNoWorktree(t, "fix-login")
		if !slices.Equal(z.killed, []string{"worktree--fix-login"}) || len(z.refs) != 0 {
			t.Errorf("sesión: terminadas %v, referencias %v", z.killed, z.refs)
		}
		if _, err := os.Stat(filepath.Join(f.wsDir, "worktrees")); err != nil {
			t.Errorf("worktrees/ debía quedar: %v", err)
		}
		// Otra vez: ya no existe.
		_, err = f.deleteWT(WorktreeDeleteOptions{Yes: true})
		requireErrCode(t, err, "worktree.not_found")
	})
}

// «Trabajo en riesgo al borrar un worktree» y las confirmaciones.
func TestWorktreeDeleteRisk(t *testing.T) {
	t.Run("commit sin subir: exige el nombre", func(t *testing.T) {
		bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
			if _, err := f.create("fix-login"); err != nil {
				t.Fatal(err)
			}
			reviewGit(t, f.worktreeCheckout("fix-login", "api"), "commit", "-q", "--allow-empty", "-m", "nuevo")
			f.deps.interactive = func() bool { return true }
			f.answer = "s"
			_, err := f.deleteWT(WorktreeDeleteOptions{})
			requireErrCode(t, err, "worktree.delete_cancelled")
			if len(f.prompts) != 1 || !strings.Contains(f.prompts[0], "api: 1 commit de fix-login sin subir") || !strings.Contains(f.prompts[0], "escribe el nombre del worktree (fix-login)") {
				t.Fatalf("pregunta = %q", f.prompts)
			}
			f.requireWorktreeIntact(t)
			f.answer = "fix-login"
			if res, err := f.deleteWT(WorktreeDeleteOptions{}); err != nil || !res.Deleted {
				t.Fatalf("borrado = %+v, %v", res, err)
			}
			f.requireNoWorktree(t, "fix-login")
		})
	})
	t.Run("archivo sin commitear con --yes", func(t *testing.T) {
		bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
			if _, err := f.create("fix-login"); err != nil {
				t.Fatal(err)
			}
			writeFixture(t, filepath.Join(f.worktreeCheckout("fix-login", "web"), "nuevo.go"), "x", 0o644)
			_, err := f.deleteWT(WorktreeDeleteOptions{Yes: true, JSON: true})
			requireErrCode(t, err, "worktree.unsaved_work")
			e, _ := AsError(err)
			if d, ok := e.Details.(WorktreeDeleteResult); !ok || !d.AtRisk {
				t.Errorf("detalles = %#v", e.Details)
			}
			f.requireWorktreeIntact(t)
			_, err = f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "otro"})
			requireErrCode(t, err, "cli.usage")
			if res, err := f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "fix-login"}); err != nil || !res.Deleted {
				t.Fatalf("borrado = %+v, %v", res, err)
			}
			f.requireNoWorktree(t, "fix-login")
		})
	})
	t.Run("operación a medias", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		gitDir := runGitTest(t, f.worktreeCheckout("fix-login", "api"), "rev-parse", "--absolute-git-dir")
		writeFixture(t, filepath.Join(gitDir, "MERGE_HEAD"), gitOut(t, f.api, "rev-parse", "HEAD")+"\n", 0o644)
		res, err := f.deleteWT(WorktreeDeleteOptions{})
		if err != nil || !res.AtRisk || !strings.Contains(res.Text(), "operación de Git a medias (merge)") {
			t.Fatalf("revisión = %+v, %v\n%s", res, err, res.Text())
		}
	})
	t.Run("ignorados, rama integrada y stash: sin riesgo", func(t *testing.T) {
		f := newWorktreeFixture(t, false)
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		api := f.worktreeCheckout("fix-login", "api")
		writeFixture(t, filepath.Join(api, "local.ignored"), "secreto", 0o600)
		reviewGit(t, api, "commit", "-q", "--allow-empty", "-m", "arreglo")
		reviewGit(t, f.api, "merge", "-q", "--ff-only", "fix-login")
		writeFixture(t, filepath.Join(f.api, "README.md"), "cambio\n", 0o644)
		reviewGit(t, f.api, "stash", "-q")
		f.deps.interactive = func() bool { return true }
		f.answer = "s"
		res, err := f.deleteWT(WorktreeDeleteOptions{})
		if err != nil || !res.Deleted {
			t.Fatalf("borrado = %+v, %v", res, err)
		}
		if !strings.Contains(f.prompts[0], "Entradas ignoradas por Git: api: 1") || !strings.Contains(f.prompts[0], "[s/N]") {
			t.Errorf("pregunta = %q", f.prompts[0])
		}
		if out := gitOut(t, f.api, "stash", "list"); out == "" {
			t.Error("se perdió el stash")
		}
	})
}

// «Worktree que no coincide con lo que creó yoby».
func TestWorktreeDeleteDiverged(t *testing.T) {
	cases := map[string]struct {
		change func(t *testing.T, f *worktreeFixture)
		want   string
	}{
		"cambió de rama": {
			change: func(t *testing.T, f *worktreeFixture) {
				reviewGit(t, f.worktreeCheckout("fix-login", "web"), "switch", "-q", "-c", "otra")
			},
			want: "web: su checkout está en la rama otra",
		},
		"HEAD separado": {
			change: func(t *testing.T, f *worktreeFixture) {
				reviewGit(t, f.worktreeCheckout("fix-login", "api"), "switch", "-q", "--detach")
			},
			want: "api: su checkout quedó en un HEAD separado",
		},
		"entrada ajena": {
			change: func(t *testing.T, f *worktreeFixture) {
				writeFixture(t, filepath.Join(f.wsDir, "worktrees", "fix-login", "notas", "n.txt"), "x", 0o644)
			},
			want: "worktrees/fix-login/notas no es un repositorio del proyecto",
		},
		"rama activa en otro checkout": {
			change: func(t *testing.T, f *worktreeFixture) {
				reviewGit(t, f.worktreeCheckout("fix-login", "api"), "switch", "-q", "--detach")
				reviewGit(t, f.api, "switch", "-q", "fix-login")
			},
			want: "la rama fix-login está activa en " + "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
				if _, err := f.create("fix-login"); err != nil {
					t.Fatal(err)
				}
				tc.change(t, f)
				_, err := f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "fix-login"})
				requireErrCode(t, err, "worktree.diverged")
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("mensaje: %v", err)
				}
				for _, repo := range []string{"api", "web"} {
					if _, err := os.Stat(f.worktreeCheckout("fix-login", repo)); err != nil {
						t.Errorf("borró %s: %v", repo, err)
					}
				}
				for _, repo := range []string{f.api, f.web} {
					if gitOut(t, repo, "branch", "--list", "fix-login") == "" {
						t.Errorf("borró la rama de %s", repo)
					}
				}
			})
		})
	}
}

// «Trabajo que aparece después de la revisión del worktree».
func TestWorktreeDeleteWorkAfterReview(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		f.docker.containers[0].Health = workspace.HealthHealthy
		z := f.zellij
		z.open("fix-login")
		nuevo := filepath.Join(f.worktreeCheckout("fix-login", "api"), "nuevo.go")
		f.deps.interactive = func() bool { return true }
		f.answer = "s"
		f.beforeAnswer = func() { writeFixture(t, nuevo, "package x", 0o644) }
		_, err := f.deleteWT(WorktreeDeleteOptions{})
		requireErrCode(t, err, "worktree.unsaved_work")
		if !strings.Contains(err.Error(), "api: 1 archivo sin commitear") || !strings.Contains(err.Error(), "su sesión quedó cerrada") {
			t.Errorf("mensaje: %v", err)
		}
		if _, err := os.Stat(nuevo); err != nil {
			t.Errorf("se perdió nuevo.go: %v", err)
		}
		if !slices.Equal(z.killed, []string{"worktree--fix-login"}) {
			t.Errorf("sesiones terminadas = %v", z.killed)
		}
		f.requireWorktreeIntact(t)
	})
}

// Un resto (una carpeta sin registro en un repositorio marcado) se borra con
// su contenido como riesgo; un registro sin gitdir y uno ajeno no se tocan.
func TestWorktreeDeleteLeftoversAndForeignRecords(t *testing.T) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		// web: se quita su worktree y queda una carpeta con contenido.
		reviewGit(t, f.web, "worktree", "remove", f.worktreeCheckout("fix-login", "web"))
		writeFixture(t, filepath.Join(f.worktreeCheckout("fix-login", "web"), "a-medias.txt"), "x", 0o644)
		// api: un registro sin gitdir y un worktree ajeno.
		writeFixture(t, filepath.Join(f.api, ".git", "worktrees", "roto", "HEAD"), "ref: refs/heads/main\n", 0o644)
		reviewGit(t, f.api, "worktree", "add", "-q", "--relative-paths", "-b", "ajena", filepath.Join(f.wsDir, "sandbox", "ajeno"))
		before := listDir(t, filepath.Join(f.api, ".git", "worktrees"))

		res, err := f.deleteWT(WorktreeDeleteOptions{})
		if err != nil || !res.AtRisk || !strings.Contains(res.Text(), "web: no se pudo revisar entero: checkout incompleto") {
			t.Fatalf("revisión = %+v, %v\n%s", res, err, res.Text())
		}
		if res, err = f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "fix-login"}); err != nil || !res.Deleted {
			t.Fatalf("borrado = %+v, %v", res, err)
		}
		f.requireNoWorktree(t, "fix-login")
		after := listDir(t, filepath.Join(f.api, ".git", "worktrees"))
		want := slices.DeleteFunc(before, func(n string) bool { return n == "api" })
		if !slices.Equal(after, want) {
			t.Errorf("registros de api: antes %v, después %v", before, after)
		}
		if gitOut(t, f.api, "branch", "--list", "ajena") == "" {
			t.Error("se tocó la rama ajena")
		}
	})
}

// Lo que apartó un borrado cortado (.deleting-<repo>) se revisa antes de
// borrarlo: el contenedor puede haber escrito ahí. Con contenido, pide el
// nombre.
func TestWorktreeDeleteAsideHasWork(t *testing.T) {
	// Lo apartado puede quedar solo o junto a un checkout registrado: el
	// primer borrado confirmado borra las dos cosas.
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "solo", true: "con el checkout"}[keep], func(t *testing.T) {
			testWorktreeDeleteAside(t, keep)
		})
	}
}

func testWorktreeDeleteAside(t *testing.T, keepCheckout bool) {
	bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
		if _, err := f.create("fix-login"); err != nil {
			t.Fatal(err)
		}
		if !keepCheckout {
			reviewGit(t, f.web, "worktree", "remove", f.worktreeCheckout("fix-login", "web"))
		}
		aside := filepath.Join(filepath.Dir(f.worktreeCheckout("fix-login", "web")), ".deleting-web")
		writeFixture(t, filepath.Join(aside, "notas.txt"), "x", 0o644)

		res, err := f.deleteWT(WorktreeDeleteOptions{})
		if err != nil || !res.AtRisk || !strings.Contains(res.Text(), "web: no se pudo revisar entero: carpeta apartada por un borrado cortado") {
			t.Fatalf("revisión = %+v, %v\n%s", res, err, res.Text())
		}
		if _, err := f.deleteWT(WorktreeDeleteOptions{Yes: true}); !isCode(err, "worktree.unsaved_work") {
			t.Fatalf("--yes sin el nombre = %v", err)
		}
		if _, err := os.Stat(filepath.Join(aside, "notas.txt")); err != nil {
			t.Fatalf("se borró sin el nombre: %v", err)
		}
		if res, err = f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "fix-login"}); err != nil || !res.Deleted {
			t.Fatalf("borrado = %+v, %v", res, err)
		}
		f.requireNoWorktree(t, "fix-login")
	})
}

// Un corte a mitad de `git worktree add` deja el registro bloqueado con
// «initializing», a veces sin HEAD: la lista lo da por incompleto, su
// carpeta cuenta como resto (pide el nombre), y el borrado quita la carpeta,
// solo ese registro, la rama y su marca.
func TestWorktreeDeleteHalfCreatedCheckout(t *testing.T) {
	// Un `git worktree add` cortado deja el registro bloqueado, a veces sin
	// HEAD; un `git worktree remove` cortado puede dejar la carpeta sin su
	// `.git`.
	for _, state := range []string{"bloqueado", "bloqueado sin HEAD", "sin .git"} {
		t.Run(state, func(t *testing.T) {
			bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
				if _, err := f.create("fix-login"); err != nil {
					t.Fatal(err)
				}
				checkout := f.worktreeCheckout("fix-login", "api")
				if state == "sin .git" {
					if err := os.Remove(filepath.Join(checkout, ".git")); err != nil {
						t.Fatal(err)
					}
				} else {
					reviewGit(t, f.api, "worktree", "lock", "--reason", "initializing", checkout)
				}
				if state == "bloqueado sin HEAD" {
					if err := os.Remove(filepath.Join(f.api, ".git", "worktrees", "api", "HEAD")); err != nil {
						t.Fatal(err)
					}
				}
				reviewGit(t, f.api, "worktree", "add", "-q", "--relative-paths", "-b", "ajena", filepath.Join(f.wsDir, "sandbox", "ajeno"))

				list, err := f.list()
				if err != nil || len(list.Worktrees) != 1 || list.Worktrees[0].Complete {
					t.Fatalf("lista = %+v, %v", list, err)
				}
				res, err := f.deleteWT(WorktreeDeleteOptions{})
				if err != nil || !res.AtRisk || !strings.Contains(res.Text(), "api: no se pudo revisar entero: checkout incompleto") {
					t.Fatalf("revisión = %+v, %v\n%s", res, err, res.Text())
				}
				if res, err = f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "fix-login"}); err != nil || !res.Deleted {
					t.Fatalf("borrado = %+v, %v", res, err)
				}
				f.requireNoWorktree(t, "fix-login")
				if gitOut(t, f.api, "worktree", "list", "--porcelain") == "" || !strings.Contains(gitOut(t, f.api, "worktree", "list", "--porcelain"), "sandbox/ajeno") {
					t.Error("se tocó el worktree ajeno")
				}
			})
		})
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out
}

// cutApplier aplica uno a uno los pasos del Git de los worktrees y se corta,
// como un proceso que muere, después de limit pasos: no deshace nada.
type cutApplier struct {
	mu    sync.Mutex
	limit int
	done  int
}

var errCut = errors.New("corte")

func (a *cutApplier) Apply(ctx context.Context, p plan.Plan) error {
	for _, s := range p.Steps {
		a.mu.Lock()
		if a.done >= a.limit {
			a.mu.Unlock()
			return errCut
		}
		a.done++
		a.mu.Unlock()
		if err := local.NewExecutor().Apply(ctx, plan.Plan{Steps: []plan.Step{s}}); err != nil {
			return err
		}
	}
	return nil
}

// «Borrado de un worktree interrumpido»: un corte en cada paso de Git, al
// crear y al borrar, se completa repitiendo el borrado; un corte antes del
// primer cambio deja el worktree completo.
func TestWorktreeDeleteInterrupted(t *testing.T) {
	const createSteps, deleteSteps = 4, 6 // marca y checkout, por repo; checkouts, ramas y marcas
	for k := range createSteps {
		t.Run("al crear tras "+string(rune('0'+k))+" pasos", func(t *testing.T) {
			bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
				f.deps.git = &cutApplier{limit: k}
				if _, err := f.create("fix-login"); err == nil {
					t.Fatal("el corte no hizo fallar create")
				}
				f.deps.git = nil
				res, err := f.deleteWT(WorktreeDeleteOptions{Yes: true, Discard: true, DiscardWork: "fix-login"})
				if k == 0 {
					requireErrCode(t, err, "worktree.not_found")
				} else if err != nil || !res.Deleted {
					t.Fatalf("borrado = %+v, %v", res, err)
				}
				f.requireNoWorktree(t, "fix-login")
			})
		})
	}
	for k := range deleteSteps {
		t.Run("al borrar tras "+string(rune('0'+k))+" pasos", func(t *testing.T) {
			bothWorktreeFixtures(t, func(t *testing.T, f *worktreeFixture) {
				if _, err := f.create("fix-login"); err != nil {
					t.Fatal(err)
				}
				f.deps.git = &cutApplier{limit: k}
				_, err := f.deleteWT(WorktreeDeleteOptions{Yes: true})
				requireErrCode(t, err, "worktree.delete_failed")
				if !strings.Contains(err.Error(), "yoby worktree delete api-fix fix-login") {
					t.Errorf("mensaje: %v", err)
				}
				f.deps.git = nil
				list, err := f.list()
				if err != nil || len(list.Worktrees) != 1 || list.Worktrees[0].Complete != (k == 0) {
					t.Fatalf("lista tras el corte = %+v, %v", list, err)
				}
				if res, err := f.deleteWT(WorktreeDeleteOptions{Yes: true}); err != nil || !res.Deleted {
					t.Fatalf("repetir = %+v, %v", res, err)
				}
				f.requireNoWorktree(t, "fix-login")
			})
		})
	}
}
