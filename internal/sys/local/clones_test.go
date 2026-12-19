package local

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// clonesFixture arma <root>/workspaces/ws con .yoby/ y repositories/.
func clonesFixture(t *testing.T) (root, ws string) {
	t.Helper()
	return clonesFixtureAt(t, t.TempDir())
}

// shortClonesFixture es clonesFixture con una raíz corta, para que PlanOpen
// acepte la ruta del socket del agente (máximo 107 bytes).
func shortClonesFixture(t *testing.T) (root, ws string) {
	t.Helper()
	root, err := os.MkdirTemp("", "yb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return clonesFixtureAt(t, root)
}

func clonesFixtureAt(t *testing.T, root string) (string, string) {
	t.Helper()
	ws := filepath.Join(root, "workspaces", "ws")
	for _, d := range []string{".yoby", "repositories"} {
		if err := os.MkdirAll(filepath.Join(ws, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, ws
}

// fakeCloneSteps simulan un clon en la carpeta privada: una carpeta con un
// archivo, que basta para la publicación.
func fakeCloneSteps(ws, clone string) []plan.Step {
	dir := filepath.Join(ws, ".yoby", "clones", clone)
	return []plan.Step{
		plan.MkdirStep{Path: dir, Perm: 0o755},
		plan.WriteFileStep{Path: filepath.Join(dir, "README"), Content: "clon", Perm: 0o644},
	}
}

// assertForcedStepError exige un *StepError directo (sin fallos de deshacer)
// del último paso de p, el forzado a fallar (B3R2-B1).
func assertForcedStepError(t *testing.T, p plan.Plan, err error) {
	t.Helper()
	stepErr, ok := err.(*StepError)
	if !ok {
		t.Fatalf("Apply debía fallar con un *StepError directo, sin fallos de deshacer: %T %v", err, err)
	}
	last := len(p.Steps) - 1
	if stepErr.Index != last || stepErr.Step != p.Steps[last] {
		t.Fatalf("debía fallar el paso forzado (%d), falló el %d: %v", last, stepErr.Index, err)
	}
}

// failingStep falla siempre: crea una carpeta debajo de un archivo.
func failingStep(t *testing.T) plan.Step {
	t.Helper()
	file := filepath.Join(t.TempDir(), "archivo")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return plan.MkdirStep{Path: filepath.Join(file, "sub")}
}

func assertNotExist(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s no debía existir: %v", p, err)
	}
}

func clonesEntries(t *testing.T, ws string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(ws, ".yoby", "clones"))
	if err != nil {
		t.Fatalf("no se pudo leer .yoby/clones: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestPrepareClonesAndPublishRepo(t *testing.T) {
	ctx := context.Background()

	t.Run("publica el clon completo y deja la carpeta privada vacía y con 0700", func(t *testing.T) {
		root, ws := clonesFixture(t)
		// Un resto de una ejecución anterior, que PrepareClonesStep borra.
		stale := filepath.Join(ws, ".yoby", "clones", "viejo-123", "sub")
		if err := os.MkdirAll(stale, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(ws, ".yoby", "clones"), 0o755); err != nil {
			t.Fatal(err)
		}
		var p plan.Plan
		p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
		p.Add(fakeCloneSteps(ws, "api-abc")...)
		p.Add(plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "api"})
		if err := NewExecutor().Apply(ctx, p); err != nil {
			t.Fatalf("Apply falló: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(ws, "repositories", "api", "README"))
		if err != nil || string(data) != "clon" {
			t.Fatalf("repositories/api/README = %q, %v", data, err)
		}
		if names := clonesEntries(t, ws); len(names) != 0 {
			t.Errorf(".yoby/clones debía quedar vacía: %v", names)
		}
		info, err := os.Stat(filepath.Join(ws, ".yoby", "clones"))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf(".yoby/clones debía tener 0700: %v %v", info, err)
		}
	})

	occupied := []struct {
		name  string
		setup func(t *testing.T, dest string) func(t *testing.T)
	}{
		{
			name: "destino ocupado por una carpeta",
			setup: func(t *testing.T, dest string) func(t *testing.T) {
				if err := os.MkdirAll(dest, 0o755); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(dest, "ajeno")
				if err := os.WriteFile(marker, []byte("del contenedor"), 0o644); err != nil {
					t.Fatal(err)
				}
				return func(t *testing.T) {
					if data, err := os.ReadFile(marker); err != nil || string(data) != "del contenedor" {
						t.Errorf("la carpeta del destino debía conservarse: %q, %v", data, err)
					}
					if _, err := os.Stat(filepath.Join(dest, "README")); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("el clon no debía entrar en el destino: %v", err)
					}
				}
			},
		},
		{
			name: "destino ocupado por un enlace",
			setup: func(t *testing.T, dest string) func(t *testing.T) {
				outside := t.TempDir()
				if err := os.Symlink(outside, dest); err != nil {
					t.Fatal(err)
				}
				return func(t *testing.T) {
					got, err := os.Readlink(dest)
					if err != nil || got != outside {
						t.Errorf("el enlace del destino debía conservarse: %q, %v", got, err)
					}
					if entries, _ := os.ReadDir(outside); len(entries) != 0 {
						t.Errorf("no debía escribirse a través del enlace: %v", entries)
					}
				}
			},
		},
	}
	for _, c := range occupied {
		t.Run(c.name+": falla, lo conserva y borra el clon privado", func(t *testing.T) {
			root, ws := clonesFixture(t)
			check := c.setup(t, filepath.Join(ws, "repositories", "api"))
			var p plan.Plan
			p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
			p.Add(fakeCloneSteps(ws, "api-abc")...)
			p.Add(plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "api"})
			err := NewExecutor().Apply(ctx, p)
			if err == nil {
				t.Fatal("Apply debía fallar con el destino ocupado")
			}
			if !errors.Is(err, fs.ErrExist) {
				t.Errorf("el error debía ser de destino existente: %v", err)
			}
			check(t)
			assertNotExist(t, filepath.Join(ws, ".yoby", "clones", "api-abc"))
		})
	}

	t.Run("un .yoby reemplazado por un enlace antes de clonar falla sin escribir", func(t *testing.T) {
		root, ws := clonesFixture(t)
		outside := t.TempDir()
		if err := os.Remove(filepath.Join(ws, ".yoby")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(ws, ".yoby")); err != nil {
			t.Fatal(err)
		}
		var p plan.Plan
		p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
		p.Add(fakeCloneSteps(ws, "api-abc")...)
		err := NewExecutor().Apply(ctx, p)
		if err == nil || !strings.Contains(err.Error(), "no es una carpeta real") {
			t.Fatalf("Apply debía fallar por el enlace: %v", err)
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Errorf("no debía escribirse a través del enlace: %v", entries)
		}
	})

	t.Run("un clones reemplazado por un enlace falla sin vaciar su destino", func(t *testing.T) {
		root, ws := clonesFixture(t)
		outside := t.TempDir()
		keep := filepath.Join(outside, "importante")
		if err := os.WriteFile(keep, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(ws, ".yoby", "clones")); err != nil {
			t.Fatal(err)
		}
		var p plan.Plan
		p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
		if err := NewExecutor().Apply(ctx, p); err == nil {
			t.Fatal("Apply debía fallar por el enlace")
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("lo que hay detrás del enlace debía conservarse: %v", err)
		}
	})

	// B3R4-M2: un `clones` anterior que no es una carpeta hace fallar el paso
	// sin registrar su deshacer: la reversión no lo borra.
	for _, kind := range []string{"un archivo", "un enlace"} {
		t.Run("un clones que es "+kind+" sobrevive a la reversión", func(t *testing.T) {
			root, ws := clonesFixture(t)
			clones := filepath.Join(ws, ".yoby", "clones")
			outside := t.TempDir()
			target := filepath.Join(outside, "importante")
			if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			if kind == "un archivo" {
				if err := os.WriteFile(clones, []byte("anterior"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(outside, clones); err != nil {
				t.Fatal(err)
			}
			var p plan.Plan
			p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
			err := NewExecutor().Apply(ctx, p)
			stepErr, ok := err.(*StepError)
			if !ok || stepErr.Index != 0 || !strings.Contains(err.Error(), "no es una carpeta real") {
				t.Fatalf("Apply debía fallar en el paso con un *StepError directo, sin deshacer: %T %v", err, err)
			}
			fi, lerr := os.Lstat(clones)
			if lerr != nil {
				t.Fatalf("%s debía sobrevivir: %v", clones, lerr)
			}
			if kind == "un archivo" {
				if data, rerr := os.ReadFile(clones); !fi.Mode().IsRegular() || rerr != nil || string(data) != "anterior" {
					t.Errorf("el archivo debía conservarse igual: %v %q %v", fi.Mode(), data, rerr)
				}
			} else if dest, rerr := os.Readlink(clones); fi.Mode()&os.ModeSymlink == 0 || rerr != nil || dest != outside {
				t.Errorf("el enlace debía conservarse igual: %v %q %v", fi.Mode(), dest, rerr)
			}
			if data, rerr := os.ReadFile(target); rerr != nil || string(data) != "x" {
				t.Errorf("el destino del enlace debía conservarse: %q %v", data, rerr)
			}
		})
	}

	t.Run("deshacer con el repo intacto lo retira y retira .yoby/clones", func(t *testing.T) {
		root, ws := clonesFixture(t)
		var p plan.Plan
		p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
		p.Add(fakeCloneSteps(ws, "api-abc")...)
		p.Add(plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "api"})
		p.Add(failingStep(t))
		// Un *StepError directo: un *RollbackError que lo envuelve también
		// pasaría errors.As, y significaría que algún deshacer falló (B3-B3).
		err := NewExecutor().Apply(ctx, p)
		if _, ok := err.(*StepError); !ok {
			t.Fatalf("Apply debía fallar con un *StepError directo, sin fallos de deshacer: %T %v", err, err)
		}
		assertNotExist(t, filepath.Join(ws, "repositories", "api"))
		assertNotExist(t, filepath.Join(ws, ".yoby", "clones"))
		// La reversión limpia no deja rastro: retirados/ se quita (B3R-A1-I1).
		assertNotExist(t, filepath.Join(ws, ".yoby", "retirados"))
		if _, err := os.Stat(filepath.Join(ws, ".yoby")); err != nil {
			t.Errorf(".yoby debía conservarse: %v", err)
		}
	})

	t.Run("deshacer con el repo reemplazado no lo borra", func(t *testing.T) {
		root, ws := clonesFixture(t)
		state := &runState{startedAgents: map[string]int{}}
		defer func() {
			for _, fn := range state.release {
				fn()
			}
		}()
		if err := runPrepareClonesStep(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"}, state, true); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(ws, ".yoby", "clones", "api-abc"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := runPublishRepoStep(context.Background(), plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "api"}, state, true); err != nil {
			t.Fatal(err)
		}
		// Desde el contenedor: se aparta el repo publicado y aparece otro.
		dest := filepath.Join(ws, "repositories", "api")
		if err := os.Rename(dest, filepath.Join(ws, "repositories", "apartado")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(dest, "ajeno")
		if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		var undoErrs []error
		for i := len(state.undo) - 1; i >= 0; i-- {
			if err := state.undo[i].fn(); err != nil {
				undoErrs = append(undoErrs, err)
			}
		}
		if len(undoErrs) != 1 || !strings.Contains(undoErrs[0].Error(), "ya no es el repo que se publicó") {
			t.Fatalf("el deshacer de la publicación debía negarse: %v", undoErrs)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Errorf("el repo que apareció debía conservarse: %v", err)
		}
		if _, err := os.Stat(filepath.Join(ws, "repositories", "apartado")); err != nil {
			t.Errorf("el repo apartado debía conservarse: %v", err)
		}
	})

	t.Run("nombres con barras se rechazan", func(t *testing.T) {
		root, ws := clonesFixture(t)
		for _, s := range []plan.PublishRepoStep{
			{Root: root, Rel: "workspaces/ws", Clone: "../x", Name: "api"},
			{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "a/b"},
			{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: ".."},
		} {
			var p plan.Plan
			p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"}, s)
			if err := NewExecutor().Apply(ctx, p); err == nil {
				t.Errorf("%+v debía rechazarse", s)
			}
		}
		_ = ws
	})
}

// sourceRepo crea un repo local con un commit, para clonarlo de verdad.
func sourceRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origen")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", dir},
		{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// withHook instala un gancho de prueba y lo retira al terminar.
func withHook(t *testing.T, hook *func(), fn func()) {
	t.Helper()
	*hook = fn
	t.Cleanup(func() { *hook = nil })
}

// foreignDir crea una carpeta "ajena" (del contenedor) con una marca.
func foreignDir(t *testing.T, dir, mark string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ajeno.txt"), []byte(mark), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertMark(t *testing.T, dir, mark string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "ajeno.txt"))
	if err != nil || string(data) != mark {
		t.Errorf("la entrada ajena %q debía sobrevivir en %s: %q, %v", mark, dir, data, err)
	}
}

// realClonePlan prepara, clona de verdad, publica y luego falla, para que
// corra toda la reversión.
func realClonePlan(t *testing.T, root, ws string) plan.Plan {
	t.Helper()
	var p plan.Plan
	p.Add(
		plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"},
		plan.GitCloneStep{URL: sourceRepo(t), Dir: filepath.Join(ws, ".yoby", "clones", "api-abc")},
		plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "api"},
		failingStep(t),
	)
	return p
}

// B3-A1: si justo después del rename el contenedor aparta el clon y pone otra
// cosa en el destino, el paso falla sin tomarla como propia, y la reversión
// no la borra.
func TestPublishRepoReplacedRightAfterRename(t *testing.T) {
	root, ws := clonesFixture(t)
	dest := filepath.Join(ws, "repositories", "api")
	withHook(t, &publishAfterRenameHook, func() {
		if err := os.Rename(dest, filepath.Join(ws, "repositories", "apartado")); err != nil {
			t.Fatal(err)
		}
		foreignDir(t, dest, "plantado")
	})
	err := NewExecutor().Apply(context.Background(), realClonePlan(t, root, ws))
	assertMark(t, dest, "plantado")
	stepErr, ok := err.(*StepError)
	if !ok || stepErr.Step.Kind() != plan.KindPublishRepo || !strings.Contains(err.Error(), "no lo toma como propio") {
		t.Fatalf("debía fallar el paso de publicación, sin fallos de deshacer: %T %v", err, err)
	}
	if _, err := os.Stat(filepath.Join(ws, "repositories", "apartado", ".git")); err != nil {
		t.Errorf("lo que el contenedor apartó debía quedar donde lo dejó: %v", err)
	}
}

// B3-A2 y B3R-A1: una entrada ajena nunca se borra durante la reversión.
func TestUnpublishNeverDeletesForeignEntry(t *testing.T) {
	// El contenedor cambia la entrada entre la comprobación y el retiro.
	replaceBeforeRetire := func(t *testing.T, ws string) string {
		dest := filepath.Join(ws, "repositories", "api")
		withHook(t, &unpublishBeforeRetireHook, func() {
			if err := os.Rename(dest, filepath.Join(ws, "repositories", "apartado")); err != nil {
				t.Fatal(err)
			}
			foreignDir(t, dest, "primero")
		})
		return dest
	}

	t.Run("lo que no se puede reponer queda en .yoby/retirados", func(t *testing.T) {
		root, ws := clonesFixture(t)
		dest := replaceBeforeRetire(t, ws)
		// Y vuelve a ocupar el destino entre el retiro y la reposición.
		withHook(t, &unpublishAfterRetireHook, func() {
			foreignDir(t, dest, "segundo")
		})
		err := NewExecutor().Apply(context.Background(), realClonePlan(t, root, ws))
		var rbErr *RollbackError
		if !errors.As(err, &rbErr) {
			t.Fatalf("la reversión debía informar que no pudo reponer: %v", err)
		}
		retired, _ := filepath.Glob(filepath.Join(ws, ".yoby", "retirados", "api-*"))
		if len(retired) != 1 {
			t.Fatalf("esperaba la entrada ajena en .yoby/retirados: %v", retired)
		}
		assertMark(t, retired[0], "primero")
		assertMark(t, dest, "segundo")
		if !strings.Contains(err.Error(), retired[0]) {
			t.Errorf("el error debía nombrar %s: %v", retired[0], err)
		}
		info, err := os.Stat(filepath.Join(ws, ".yoby", "retirados"))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf(".yoby/retirados debía tener 0700: %v %v", info, err)
		}
		// Una preparación posterior no toca retirados/.
		var again plan.Plan
		again.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
		if err := NewExecutor().Apply(context.Background(), again); err != nil {
			t.Fatal(err)
		}
		assertMark(t, retired[0], "primero")
	})

	t.Run("lo ajeno que se puede reponer vuelve a repositories", func(t *testing.T) {
		root, ws := clonesFixture(t)
		dest := replaceBeforeRetire(t, ws)
		err := NewExecutor().Apply(context.Background(), realClonePlan(t, root, ws))
		var rbErr *RollbackError
		if !errors.As(err, &rbErr) || !strings.Contains(err.Error(), "se repuso sin borrarlo") {
			t.Fatalf("la reversión debía informar la reposición: %v", err)
		}
		assertMark(t, dest, "primero")
		if retired, _ := filepath.Glob(filepath.Join(ws, ".yoby", "retirados", "*")); len(retired) != 0 {
			t.Errorf(".yoby/retirados debía quedar vacía: %v", retired)
		}
	})
}

// openCloneSteps devuelve los pasos de clonado reales del plan de `open` para
// el workspace `ws` de root, con `api` y `shared` pendientes: la preparación,
// cada clon, su publicación y su punto de control. Omite la estructura, el
// agente y compose, que no intervienen en la reversión del clonado.
func openCloneSteps(t *testing.T, root string) plan.Plan {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"yoby.toml":               "format = 1\n",
		"identities/cliente.toml": "id = \"cliente\"\n",
		"targets/laptop.toml":     fmt.Sprintf("id = \"laptop\"\nroot = %q\n", root),
		"projects/api/project.toml": `id = "api"
identities = ["cliente"]

[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "git@github.com:org/shared.git"
`,
		"workspaces/ws.toml": `id = "ws"
project = "api"
target = "laptop"
identity = "cliente"
`,
	}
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
	wsID, _ := catalog.ParseID("ws")
	projID, _ := catalog.ParseID("api")
	tgtID, _ := catalog.ParseID("laptop")
	res, err := workspace.PlanOpen(workspace.OpenPlanInput{
		Workspace:    cat.Workspaces()[wsID],
		Project:      cat.Projects()[projID],
		Target:       target.Resolve(cat.Targets()[tgtID], config.LocalConfig{ThisTarget: "laptop"}, root),
		Observation:  workspace.OpenObservation{ExistingRepos: map[string]bool{}},
		OwnerUID:     os.Getuid(),
		OwnerGID:     os.Getgid(),
		AgentAlive:   true,
		SSHConfigDir: filepath.Join(root, "ssh"),
		HomeDir:      root,
		Origins:      map[string]string{"api": sourceRepo(t), "shared": sourceRepo(t)},
		CloneNonce:   "abc",
	})
	if err != nil {
		t.Fatalf("PlanOpen: %v", err)
	}
	var p plan.Plan
	for _, st := range res.Plan.Steps {
		switch s := st.(type) {
		case plan.PrepareClonesStep, plan.GitCloneStep, plan.GitSwitchBranchStep, plan.PublishRepoStep:
			p.Add(s)
		case plan.CheckpointStep:
			if strings.HasPrefix(s.Label, "repo:") {
				p.Add(s)
			}
		}
	}
	var publishes int
	for _, st := range p.Steps {
		if st.Kind() == plan.KindPublishRepo {
			publishes++
		}
	}
	if publishes != 2 {
		t.Fatalf("esperaba la publicación de api y shared en el plan: %+v", p.Steps)
	}
	return p
}

// B3R-A1: lo ajeno que la reversión no pudo reponer sobrevive a una segunda
// aplicación del mismo plan de `open`, cuya preparación vacía `.yoby/clones/`.
func TestUnpublishForeignEntrySurvivesSecondOpenApply(t *testing.T) {
	root, ws := shortClonesFixture(t)
	p := openCloneSteps(t, root)
	dest := filepath.Join(ws, "repositories", "api")

	// Primera aplicación: se cancela tras publicar api, antes de su punto de
	// control; el contenedor cambia la entrada y vuelve a ocupar el destino.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	publishAfterRenameHook = cancel
	unpublishBeforeRetireHook = func() {
		if err := os.Rename(dest, filepath.Join(ws, "repositories", "apartado")); err != nil {
			t.Fatal(err)
		}
		foreignDir(t, dest, "primero")
	}
	unpublishAfterRetireHook = func() { foreignDir(t, dest, "segundo") }
	t.Cleanup(func() {
		publishAfterRenameHook, unpublishBeforeRetireHook, unpublishAfterRetireHook = nil, nil, nil
	})
	err := NewExecutor().Apply(ctx, p)
	var rbErr *RollbackError
	if !errors.As(err, &rbErr) || !errors.Is(err, context.Canceled) {
		t.Fatalf("la primera aplicación debía cancelarse e informar la reversión: %v", err)
	}
	publishAfterRenameHook, unpublishBeforeRetireHook, unpublishAfterRetireHook = nil, nil, nil

	// Dondequiera que haya quedado bajo .yoby, la entrada ajena se localiza.
	var foreign string
	candidates, _ := filepath.Glob(filepath.Join(ws, ".yoby", "*", "api-*"))
	for _, c := range candidates {
		if data, err := os.ReadFile(filepath.Join(c, "ajeno.txt")); err == nil && string(data) == "primero" {
			foreign = c
		}
	}
	if foreign == "" {
		t.Fatalf("la entrada ajena debía conservarse bajo .yoby tras la primera aplicación: %v", candidates)
	}

	// Segunda aplicación del mismo plan: prepara (vacía clones/), clona y
	// falla al publicar api, que sigue ocupado.
	// Debe fallar justo al publicar api (B3R2-B1): un fallo anterior dejaría
	// sin ejercitar la preparación que vacía clones/.
	err = NewExecutor().Apply(context.Background(), p)
	var stepErr *StepError
	if !errors.As(err, &stepErr) || stepErr.Step.Kind() != plan.KindPublishRepo || !errors.Is(err, fs.ErrExist) {
		t.Fatalf("la segunda aplicación debía fallar al publicar api, ocupado: %T %v", err, err)
	}
	assertMark(t, foreign, "primero")
	assertMark(t, dest, "segundo")
	if got := filepath.Dir(foreign); got != filepath.Join(ws, ".yoby", "retirados") {
		t.Errorf("la entrada ajena debía estar en .yoby/retirados, está en %s", got)
	}
}

// B3R-A1-I1: con dos repos propios publicados que se revierten en la misma
// aplicación, al final no queda `.yoby/retirados/`.
func TestUnpublishTwoReposLeavesNoRetiredZone(t *testing.T) {
	root, ws := clonesFixture(t)
	var p plan.Plan
	p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
	for _, name := range []string{"api", "shared"} {
		p.Add(
			plan.GitCloneStep{URL: sourceRepo(t), Dir: filepath.Join(ws, ".yoby", "clones", name+"-abc")},
			plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: name + "-abc", Name: name},
		)
	}
	p.Add(failingStep(t))
	assertForcedStepError(t, p, NewExecutor().Apply(context.Background(), p))
	assertNotExist(t, filepath.Join(ws, "repositories", "api"))
	assertNotExist(t, filepath.Join(ws, "repositories", "shared"))
	assertNotExist(t, filepath.Join(ws, ".yoby", "retirados"))
	assertNotExist(t, filepath.Join(ws, ".yoby", "clones"))
}

// B3R-A1-I1: si `.yoby/retirados/` ya guardaba algo ajeno, el deshacer de un
// clon propio la conserva con ese contenido y no da error.
func TestUnpublishKeepsPreviousRetiredContent(t *testing.T) {
	root, ws := clonesFixture(t)
	previous := filepath.Join(ws, ".yoby", "retirados", "api-0123456789abcdef")
	foreignDir(t, previous, "de antes")
	if err := os.Chmod(filepath.Dir(previous), 0o700); err != nil {
		t.Fatal(err)
	}
	p := realClonePlan(t, root, ws)
	assertForcedStepError(t, p, NewExecutor().Apply(context.Background(), p))
	assertNotExist(t, filepath.Join(ws, "repositories", "api"))
	assertMark(t, previous, "de antes")
	if entries, _ := os.ReadDir(filepath.Dir(previous)); len(entries) != 1 {
		t.Errorf(".yoby/retirados debía conservar solo lo de antes: %v", entries)
	}
}

// B3R-A1: si `.yoby/retirados` no se puede usar, el deshacer no retira nada.
func TestUnpublishWithoutRetiredZoneKeepsPublishedRepo(t *testing.T) {
	root, ws := clonesFixture(t)
	retiredZone := filepath.Join(ws, ".yoby", "retirados")
	if err := os.WriteFile(retiredZone, []byte("ocupado"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(ws, "repositories", "api")
	err := NewExecutor().Apply(context.Background(), realClonePlan(t, root, ws))
	var rbErr *RollbackError
	if !errors.As(err, &rbErr) {
		t.Fatalf("la reversión debía informar que no retiró el repo: %v", err)
	}
	if !strings.Contains(err.Error(), dest) || !strings.Contains(err.Error(), retiredZone) {
		t.Errorf("el error debía nombrar %s y %s: %v", dest, retiredZone, err)
	}
	if out, err := exec.Command("git", "-C", dest, "rev-parse", "--verify", "HEAD").CombinedOutput(); err != nil {
		t.Errorf("repositories/api debía seguir siendo el clon publicado: %v\n%s", err, out)
	}
	if data, err := os.ReadFile(retiredZone); err != nil || string(data) != "ocupado" {
		t.Errorf("el archivo en .yoby/retirados debía conservarse: %q, %v", data, err)
	}
}

// B3-M1: un MkdirStep exclusivo falla si la carpeta ya existe y no la toca.
func TestMkdirExclusive(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "workspaces", "ws")
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: dir, Perm: 0o755, Exclusive: true})
	if err := NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("primera reserva: %v", err)
	}
	foreignDir(t, dir, "del primero")
	err := NewExecutor().Apply(context.Background(), p)
	if !errors.Is(err, ErrDirExists) {
		t.Fatalf("esperaba ErrDirExists, obtuvo %v", err)
	}
	if _, ok := err.(*StepError); !ok {
		t.Errorf("sin fallos de deshacer: %T %v", err, err)
	}
	assertMark(t, dir, "del primero")
}

// B3R-B1: la carpeta aparece entre la observación y el Mkdir. El MkdirStep
// exclusivo da ErrDirExists y ni él ni la reversión la tocan.
func TestMkdirExclusiveCreatedAfterObservation(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "ws")
	other := filepath.Join(base, "otro")
	mkdirAfterObserveHook = func(p string) {
		if p == dir {
			foreignDir(t, dir, "del otro proceso")
		}
	}
	t.Cleanup(func() { mkdirAfterObserveHook = nil })
	var p plan.Plan
	p.Add(
		// Un paso anterior con deshacer, para que corra la reversión.
		plan.WriteFileStep{Path: other, Content: "x", Perm: 0o644},
		plan.MkdirStep{Path: dir, Perm: 0o755, Exclusive: true},
	)
	err := NewExecutor().Apply(context.Background(), p)
	if !errors.Is(err, ErrDirExists) {
		t.Fatalf("esperaba ErrDirExists, obtuvo %v", err)
	}
	if _, ok := err.(*StepError); !ok {
		t.Errorf("sin fallos de deshacer: %T %v", err, err)
	}
	assertMark(t, dir, "del otro proceso")
	assertNotExist(t, other)
}

// Retención: si el destino publicado se reocupa antes de revertir, la
// reversión no toma lo ajeno como propio.
func TestRetainedRevertReoccupiedDestination(t *testing.T) {
	root, ws := clonesFixture(t)
	var p plan.Plan
	p.Add(plan.PrepareClonesStep{Root: root, Rel: "workspaces/ws"})
	p.Add(fakeCloneSteps(ws, "api-abc")...)
	p.Add(plan.PublishRepoStep{Root: root, Rel: "workspaces/ws", Clone: "api-abc", Name: "api"})
	r, err := NewExecutor().ApplyRetained(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(ws, "repositories", "api")
	if err := os.Rename(dest, filepath.Join(ws, "repositories", "apartado")); err != nil {
		t.Fatal(err)
	}
	foreignDir(t, dest, "plantado")
	_ = r.Revert(errors.New("el commit falló"))
	assertMark(t, dest, "plantado")
	if _, err := os.Stat(filepath.Join(ws, "repositories", "apartado", "README")); err != nil {
		t.Errorf("lo apartado debía quedar donde estaba: %v", err)
	}
}
