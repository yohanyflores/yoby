package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// configureOriginHeadAndWorkBranch prepara `refs/remotes/origin/HEAD` en api y
// shared y deja shared en una rama de trabajo (distinta de main) para pruebas
// de integración de dos repos.
func configureOriginHeadAndWorkBranch(t *testing.T, apiDir, sharedDir string) {
	t.Helper()
	apiHead := runGitTest(t, apiDir, "rev-parse", "HEAD")
	runGitTest(t, apiDir, "update-ref", "refs/remotes/origin/develop", apiHead)
	runGitTest(t, apiDir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")

	sharedHead := runGitTest(t, sharedDir, "rev-parse", "HEAD")
	runGitTest(t, sharedDir, "update-ref", "refs/remotes/origin/main", sharedHead)
	runGitTest(t, sharedDir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	runGitTest(t, sharedDir, "checkout", "-b", "work/shared")
}

// makeNoDockerDeps simula el contenedor del workspace apagado: permite consultar
// el Docker local para la imagen del relevo, pero prohíbe arrancar/ejecutar en
// el contenedor del workspace, consultar Compose, descargar imágenes o leer mise.lock.
func makeNoDockerDeps(t *testing.T, deps openDeps) openDeps {
	t.Helper()
	nd := deps
	nd.dockerCheckCompose = func(context.Context) error {
		t.Fatal("la operación no debe consultar Compose")
		return nil
	}
	nd.dockerInspectImage = func(context.Context, string) (string, error) {
		t.Fatal("la operación no debe resolver el canal de yoby (dockerInspectImage)")
		return "", nil
	}
	nd.dockerReadImageFile = func(context.Context, string, string) ([]byte, error) {
		t.Fatal("la operación no debe leer mise.lock (observeExperienceVersions)")
		return nil, nil
	}
	nd.dockerExec = func(context.Context, string, string, string, map[string]string, ...string) (string, error) {
		t.Fatal("la operación no debe ejecutar comandos en el contenedor del workspace (dockerExec)")
		return "", nil
	}
	origFind := deps.dockerFindContainers
	nd.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		infos, err := origFind(ctx, labels)
		if err != nil {
			return nil, err
		}
		stopped := make([]local.ContainerInfo, len(infos))
		copy(stopped, infos)
		for i := range stopped {
			stopped[i].Running = false
			stopped[i].Health = ""
		}
		return stopped, nil
	}
	return nd
}

func TestLaneDiffAndApplyCommands(t *testing.T) {
	ctx := context.Background()

	t.Run("lane cerrada con contenedor apagado: diff y apply sin Docker", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		// Abrir lane, hacer un commit en api y cerrar la lane.
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-closed"}, deps); err != nil {
			t.Fatalf("laneOpenAt: %v", err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-closed", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "closed.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "closed.go")
		runGitTest(t, apiWT, "commit", "-m", "fix: trabajo en lane cerrada")

		if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "fix-closed"}, deps); err != nil {
			t.Fatalf("laneCloseAt: %v", err)
		}

		// Sin Docker disponible: diff y apply deben completarse sin invocar Docker.
		noDocker := makeNoDockerDeps(t, deps)
		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
			Workspace: "api-fix",
			Lane:      "fix-closed",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneDiffAt falló: %v", err)
		}
		if len(diffRes.Repos) != 2 || diffRes.Repos[0].Status != workspace.LaneDiffPending || diffRes.Repos[1].Status != workspace.LaneDiffNoChanges {
			t.Fatalf("diffRes inesperado: %+v", diffRes.Repos)
		}

		applyRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-closed",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt falló: %v", err)
		}
		if len(applyRes.Applied) != 1 || applyRes.Applied[0].Repository != "api" || applyRes.Applied[0].Commit == "" {
			t.Fatalf("applyRes inesperado: %+v", applyRes)
		}
		if _, err := os.Stat(filepath.Join(apiDir, "closed.go")); err != nil {
			t.Errorf("closed.go debía estar en repositories/api: %v", err)
		}

		// Sin pendientes: volver a ejecutar apply termina con éxito sin crear commits.
		headAfter := runGitTest(t, apiDir, "rev-parse", "HEAD")
		againRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-closed",
		}, noDocker)
		if err != nil {
			t.Fatalf("reintento sin pendientes debía tener éxito: %v", err)
		}
		if len(againRes.Applied) != 0 || runGitTest(t, apiDir, "rev-parse", "HEAD") != headAfter {
			t.Fatalf("no debía crear commits sin pendientes: %+v", againRes)
		}
	})

	t.Run("lane abierta con sesión activa: integra sin tocar ni detener la sesión", func(t *testing.T) {
		fx, apiDir, sharedDir, sessions, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-live"}, deps); err != nil {
			t.Fatalf("laneOpenAt: %v", err)
		}
		sockBefore := sessions.sockByLane["fix-live"]
		stateBefore := sessions.stateBySock[sockBefore]
		if sockBefore == "" || strings.TrimSpace(stateBefore) == "" {
			t.Fatalf("la sesión debía estar viva antes de apply")
		}

		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-live", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "live.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "live.go")
		runGitTest(t, apiWT, "commit", "-m", "feat: cambio con sesión viva")

		noDocker := makeNoDockerDeps(t, deps)
		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-live",
			Message:   "feat(api): integra cambio con sesión viva",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt con sesión activa falló: %v", err)
		}
		if len(res.Applied) != 1 || res.Applied[0].Repository != "api" {
			t.Fatalf("res inesperado: %+v", res)
		}
		if sessions.sockByLane["fix-live"] != sockBefore || sessions.stateBySock[sockBefore] != stateBefore {
			t.Errorf("lane apply no debía detener ni modificar la sesión de zellij")
		}
	})

	t.Run("lane parcial (solo api tiene rama lane/manual): shared sin_rama y api se integra", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		// Crear rama manual solo en api.
		base := runGitTest(t, apiDir, "rev-parse", "HEAD")
		runGitTest(t, apiDir, "checkout", "-b", "lane/manual", base)
		if err := os.WriteFile(filepath.Join(apiDir, "manual.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "manual.go")
		runGitTest(t, apiDir, "commit", "-m", "commit manual")
		runGitTest(t, apiDir, "checkout", "develop")

		noDocker := makeNoDockerDeps(t, deps)
		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
			Workspace: "api-fix",
			Lane:      "manual",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneDiffAt parcial falló: %v", err)
		}
		if diffRes.Repos[0].Status != workspace.LaneDiffPending || diffRes.Repos[1].Status != workspace.LaneDiffNoBranch {
			t.Fatalf("esperaba api=pendiente y shared=sin_rama, obtuvo: %+v", diffRes.Repos)
		}

		applyRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "manual",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt parcial falló: %v", err)
		}
		if len(applyRes.Applied) != 1 || applyRes.Applied[0].Repository != "api" || len(applyRes.Skipped) != 1 || applyRes.Skipped[0].Status != workspace.LaneDiffNoBranch {
			t.Fatalf("applyRes parcial inesperado: %+v", applyRes)
		}
	})

	t.Run("repositories/<repo> enlace simbólico o con toplevel inesperado da lane.repo_unavailable", func(t *testing.T) {
		// Caso A: repositories/shared es un enlace simbólico.
		fx1, apiDir1, sharedDir1, _, deps1, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir1, sharedDir1)
		if _, err := laneOpenAt(ctx, fx1.catalogDir, fx1.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym"}, deps1); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "real-shared")
		if err := os.Rename(sharedDir1, outside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, sharedDir1); err != nil {
			t.Fatal(err)
		}

		noDocker1 := makeNoDockerDeps(t, deps1)
		diff1, err := laneDiffAt(ctx, fx1.catalogDir, fx1.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "sym"}, noDocker1)
		if err != nil {
			t.Fatalf("laneDiffAt con symlink falló: %v", err)
		}
		if diff1.Repos[1].Status != workspace.LaneDiffBlocked || diff1.Repos[1].Code != "lane.repo_unavailable" {
			t.Fatalf("shared symlink debía quedar bloqueada/lane.repo_unavailable: %+v", diff1.Repos[1])
		}
		_, err = laneApplyAt(ctx, fx1.catalogDir, fx1.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "sym"}, noDocker1)
		requireCode(t, err, "lane.repo_unavailable", CategoryGeneral)

		// Caso B: repositories/shared existe pero su toplevel de Git no coincide (p. ej. apunta a otro repo).
		fx2, apiDir2, sharedDir2, _, deps2, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir2, sharedDir2)
		if _, err := laneOpenAt(ctx, fx2.catalogDir, fx2.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "badtop"}, deps2); err != nil {
			t.Fatal(err)
		}
		noDocker2 := makeNoDockerDeps(t, deps2)
		noDocker2.gitInspectPaths = func(c context.Context, dir string) (local.WorktreeGitPaths, error) {
			p, err := local.GitInspectWorktreeGitPaths(c, dir)
			if err != nil {
				return p, err
			}
			if dir == sharedDir2 {
				p.TopLevel = filepath.Dir(dir)
			}
			return p, nil
		}
		diff2, err := laneDiffAt(ctx, fx2.catalogDir, fx2.localFile, LaneDiffOptions{Workspace: "api-fix", Lane: "badtop"}, noDocker2)
		if err != nil {
			t.Fatalf("laneDiffAt toplevel inesperado falló: %v", err)
		}
		if diff2.Repos[1].Status != workspace.LaneDiffBlocked || diff2.Repos[1].Code != "lane.repo_unavailable" {
			t.Fatalf("shared toplevel inesperado debía dar lane.repo_unavailable: %+v", diff2.Repos[1])
		}
		_, err = laneApplyAt(ctx, fx2.catalogDir, fx2.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "badtop"}, noDocker2)
		requireCode(t, err, "lane.repo_unavailable", CategoryGeneral)
	})

	t.Run("fallo del segundo repo da lane.partial_apply y el reintento solo integra shared", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-two"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-two", "api")
		sharedWT := filepath.Join(fx.wsDir, "lanes", "fix-two", "shared")
		if err := os.WriteFile(filepath.Join(apiWT, "a.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "a.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio api")
		if err := os.WriteFile(filepath.Join(sharedWT, "s.go"), []byte("package shared\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, sharedWT, "add", "s.go")
		runGitTest(t, sharedWT, "commit", "-m", "cambio shared")

		// Inyectar suciedad en repositories/shared justo antes de aplicar el paso de shared (después de integrar api).
		origFn := targetApp.fn
		dirtyOnce := true
		dirtyFile := filepath.Join(sharedDir, "concurrent.txt")
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			for _, st := range p.Steps {
				if is, ok := st.(plan.GitLaneIntegrateStep); ok && is.RepoDir == sharedDir && dirtyOnce {
					dirtyOnce = false
					if err := os.WriteFile(dirtyFile, []byte("del usuario\n"), 0o644); err != nil {
						return err
					}
				}
			}
			return origFn(c, p)
		}

		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-two",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.partial_apply", CategoryGeneral)
		details, ok := cmdErr.Details.(LaneApplyResult)
		if !ok || len(details.Applied) != 1 || details.Applied[0].Repository != "api" || len(details.Pending) != 1 || details.Pending[0] != "shared" {
			t.Fatalf("detalles de partial_apply inesperados: %#v", cmdErr.Details)
		}
		apiCommit := details.Applied[0].Commit

		// Limpiar el archivo concurrente y reintentar: api se omite (ya integrada) y solo shared recibe commit.
		if err := os.Remove(dirtyFile); err != nil {
			t.Fatal(err)
		}
		retryRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-two",
		}, noDocker)
		if err != nil {
			t.Fatalf("reintento tras partial_apply falló: %v", err)
		}
		if len(retryRes.Applied) != 1 || retryRes.Applied[0].Repository != "shared" {
			t.Fatalf("el reintento solo debía integrar shared: %+v", retryRes)
		}
		if gotAPI := runGitTest(t, apiDir, "rev-parse", "HEAD"); gotAPI != apiCommit {
			t.Errorf("api no debía recibir otro commit: %q vs %q", gotAPI, apiCommit)
		}
	})

	t.Run("fallo de publicación durante el avance da lane.publish_failed", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-pub"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-pub", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "p.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "p.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio pub")

		targetApp.fn = func(c context.Context, p plan.Plan) error {
			for _, st := range p.Steps {
				if is, ok := st.(plan.GitLaneIntegrateStep); ok {
					return &local.StepError{
						Index: 0,
						Step:  st,
						Err: &local.LaneIntegratePublishError{
							RepoDir:           is.RepoDir,
							ExpectedBranch:    is.TargetBranch,
							ExpectedBranchOID: is.ExpectedCommit,
							ActualBranch:      "other",
							ActualBranchOID:   "9999999999999999999999999999999999999999",
							IndexTree:         is.TreeOID,
							CreatedCommit:     "9999999999999999999999999999999999999999",
							Message:           "avanzó other en lugar de develop",
						},
					}
				}
			}
			return nil
		}

		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-pub",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.publish_failed", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "other") {
			t.Errorf("el mensaje debía reflejar publish_failed: %q", cmdErr.Message)
		}
	})

	t.Run("rechazo previo en el primer repo da lane.target_dirty sin partial_apply", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-first"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-first", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "first.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "first.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio en api")

		origFn := targetApp.fn
		dirtyFile := filepath.Join(apiDir, "race.txt")
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			if err := os.WriteFile(dirtyFile, []byte("sucio\n"), 0o644); err != nil {
				return err
			}
			return origFn(c, p)
		}

		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-first",
		}, noDocker)
		requireCode(t, err, "lane.target_dirty", CategoryGeneral)
	})

	t.Run("argumentos --base mal formados, repetidos o de repo ajeno y -m reservado dan cli.usage", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
		noDocker := makeNoDockerDeps(t, deps)

		for _, badBase := range [][]string{
			{"api"},
			{"=HEAD"},
			{"api="},
			{"desconocido=HEAD"},
			{"api=HEAD", "api=HEAD"},
		} {
			_, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
				Workspace: "api-fix",
				Lane:      "cualquiera",
				Base:      badBase,
			}, noDocker)
			requireCode(t, err, "cli.usage", CategoryUsage)

			_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
				Workspace: "api-fix",
				Lane:      "cualquiera",
				Base:      badBase,
			}, noDocker)
			requireCode(t, err, "cli.usage", CategoryUsage)
		}

		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "cualquiera",
			Message:   "titulo\n\nYoby-Lane: falsa 123 456",
		}, noDocker)
		requireCode(t, err, "cli.usage", CategoryUsage)
	})

	t.Run("competencia por el candado del proyecto Compose con lane open", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		wsID, _ := catalog.ParseID("api-fix")
		project := workspace.ComposeProjectName(deps.ownerUID, wsID)
		lockFile, err := acquireWorkspaceLock(deps.workspaceLockBase, project, os.Getuid())
		if err != nil {
			t.Fatalf("acquireWorkspaceLock: %v", err)
		}
		defer func() {
			if lockFile != nil {
				_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
				_ = lockFile.Close()
			}
		}()

		noDocker := makeNoDockerDeps(t, deps)
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "cualquiera",
		}, noDocker)
		requireCode(t, err, "workspace.busy", CategoryGeneral)

		// También comprobar contención real cuando lane apply tiene el candado e intenta entrar lane open.
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
		lockFile = nil

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-lock"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-lock", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "l.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "l.go")
		runGitTest(t, apiWT, "commit", "-m", "commit lock")

		var openWhileApplyingErr error
		origFn := targetApp.fn
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			_, openWhileApplyingErr = laneOpenAt(c, fx.catalogDir, fx.localFile, LaneOpenOptions{
				Workspace: "api-fix",
				Lane:      "otra-lane",
			}, deps)
			return origFn(c, p)
		}
		if _, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-lock",
		}, noDocker); err != nil {
			t.Fatalf("laneApplyAt falló: %v", err)
		}
		requireCode(t, openWhileApplyingErr, "workspace.busy", CategoryGeneral)
	})

	t.Run("A3: reemplazo de repositories/shared por symlink a copia externa tras avanzar api da partial_apply", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "swap-a3"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "swap-a3", "api")
		sharedWT := filepath.Join(fx.wsDir, "lanes", "swap-a3", "shared")
		if err := os.WriteFile(filepath.Join(apiWT, "a3.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "a3.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio api a3")
		if err := os.WriteFile(filepath.Join(sharedWT, "s3.go"), []byte("package shared\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, sharedWT, "add", "s3.go")
		runGitTest(t, sharedWT, "commit", "-m", "cambio shared a3")

		sharedBefore := runGitTest(t, sharedDir, "rev-parse", "HEAD")
		outsideCopy := filepath.Join(t.TempDir(), "shared-copy")
		if out, err := exec.Command("cp", "-a", sharedDir, outsideCopy).CombinedOutput(); err != nil {
			t.Fatalf("cp -a shared: %v\n%s", err, out)
		}
		origMoved := filepath.Join(t.TempDir(), "shared-orig")

		origFn := targetApp.fn
		swapped := false
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			for _, st := range p.Steps {
				if is, ok := st.(plan.GitLaneIntegrateStep); ok && is.RepoDir == sharedDir && !swapped {
					swapped = true
					if err := os.Rename(sharedDir, origMoved); err != nil {
						return err
					}
					if err := os.Symlink(outsideCopy, sharedDir); err != nil {
						return err
					}
				}
			}
			return origFn(c, p)
		}

		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "swap-a3",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.partial_apply", CategoryGeneral)
		details, ok := cmdErr.Details.(LaneApplyResult)
		if !ok || len(details.Applied) != 1 || details.Applied[0].Repository != "api" || len(details.Pending) != 1 || details.Pending[0] != "shared" {
			t.Fatalf("detalles A3 inesperados: %#v", cmdErr.Details)
		}
		if gotCopy := runGitTest(t, outsideCopy, "rev-parse", "HEAD"); gotCopy != sharedBefore {
			t.Errorf("la copia externa no debía haberse avanzado: %q vs %q", gotCopy, sharedBefore)
		}
		if gotOrig := runGitTest(t, origMoved, "rev-parse", "HEAD"); gotOrig != sharedBefore {
			t.Errorf("el repo original no debía haberse avanzado: %q vs %q", gotOrig, sharedBefore)
		}
	})

	t.Run("M1: mover lanes/n a lanes/tmp y enlazar n->tmp con suciedad da lane.incomplete y no publica", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "sym-m1"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "sym-m1", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "c.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "c.go")
		runGitTest(t, apiWT, "commit", "-m", "commit m1")
		if err := os.WriteFile(filepath.Join(apiWT, "dirty.txt"), []byte("sin commit\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// Mover lanes/sym-m1 -> lanes/tmp-m1 y enlazar lanes/sym-m1 -> tmp-m1.
		laneDir := filepath.Join(fx.wsDir, "lanes", "sym-m1")
		tmpDir := filepath.Join(fx.wsDir, "lanes", "tmp-m1")
		if err := os.Rename(laneDir, tmpDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("tmp-m1", laneDir); err != nil {
			t.Fatal(err)
		}

		apiBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")
		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "sym-m1",
		}, noDocker)
		requireCode(t, err, "lane.incomplete", CategoryGeneral)
		if got := runGitTest(t, apiDir, "rev-parse", "HEAD"); got != apiBefore {
			t.Errorf("api no debía publicarse cuando lanes/n fue movido/enlazado")
		}
	})

	t.Run("M2: merge sin resolver UU en shared conserva precedencia y git add local conserva bytes de .git/index", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "m2-uu"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "m2-uu", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "a.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "a.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio api m2")

		// Provocar merge conflictivo sin resolver (UU) en repositories/shared.
		sharedBase := runGitTest(t, sharedDir, "rev-parse", "HEAD")
		runGitTest(t, sharedDir, "checkout", "-b", "side-uu", sharedBase)
		if err := os.WriteFile(filepath.Join(sharedDir, "uu.txt"), []byte("lado side\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, sharedDir, "add", "uu.txt")
		runGitTest(t, sharedDir, "commit", "-m", "side uu")
		runGitTest(t, sharedDir, "checkout", "work/shared")
		if err := os.WriteFile(filepath.Join(sharedDir, "uu.txt"), []byte("lado work\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, sharedDir, "add", "uu.txt")
		runGitTest(t, sharedDir, "commit", "-m", "work uu")
		mergeCmd := exec.Command("git", "merge", "side-uu")
		mergeCmd.Dir = sharedDir
		if err := mergeCmd.Run(); err == nil {
			t.Fatal("se esperaba conflicto UU en shared")
		}

		// También preparar `git add local` en api para comprobar que `.git/index` no cambia ni un byte.
		if err := os.WriteFile(filepath.Join(apiDir, "local.txt"), []byte("staged\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "local.txt")
		idxBefore, err := os.ReadFile(filepath.Join(apiDir, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}

		noDocker := makeNoDockerDeps(t, deps)
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "m2-uu",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.target_dirty", CategoryGeneral)
		applyErr, ok := cmdErr.Details.(*workspace.LaneApplyError)
		if !ok || len(applyErr.Repos) != 2 {
			t.Fatalf("esperaba *workspace.LaneApplyError con ambos repos (no lane.error): %#v", cmdErr.Details)
		}
		if !strings.HasPrefix(cmdErr.Message, "api:") {
			t.Errorf("precedencia por orden del proyecto debía elegir api antes que shared: %q", cmdErr.Message)
		}
		idxAfter, err := os.ReadFile(filepath.Join(apiDir, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(idxBefore, idxAfter) {
			t.Errorf("el preflight rechazado modificó los bytes de api/.git/index (%d -> %d)", len(idxBefore), len(idxAfter))
		}
	})

	t.Run("M3: shared en su base con archivo sin rastrear bloquea la integración de api", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "m3-dirty"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "m3-dirty", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "ok.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "ok.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio en api")

		// shared no tiene commits en la lane (punta == base), pero su destino tiene un archivo sin rastrear.
		if err := os.WriteFile(filepath.Join(sharedDir, "sin-rastrear.txt"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		apiBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")
		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "m3-dirty",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.target_dirty", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "shared") {
			t.Errorf("el error debía identificar shared: %q", cmdErr.Message)
		}
		if got := runGitTest(t, apiDir, "rev-parse", "HEAD"); got != apiBefore {
			t.Errorf("api no debía recibir ningún commit cuando shared está sucio")
		}
	})

	t.Run("M4: ref de lane en shared con objeto de punta faltante degrada a lane.repo_unavailable por repo", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "m4-corrupt"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "m4-corrupt", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "ok.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "ok.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio en api")
		if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "m4-corrupt"}, deps); err != nil {
			t.Fatal(err)
		}

		// Corromper la ref de lane/m4-corrupt en shared apuntando a un OID inexistente.
		refPath := filepath.Join(sharedDir, ".git", "refs", "heads", "lane", "m4-corrupt")
		if err := os.WriteFile(refPath, []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		noDocker := makeNoDockerDeps(t, deps)
		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
			Workspace: "api-fix",
			Lane:      "m4-corrupt",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneDiffAt debía degradar shared a repo_unavailable y listar api, falló: %v", err)
		}
		if len(diffRes.Repos) != 2 || diffRes.Repos[0].Status != workspace.LaneDiffPending || diffRes.Repos[1].Code != "lane.repo_unavailable" {
			t.Fatalf("diffRes M4 inesperado: %+v", diffRes.Repos)
		}

		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "m4-corrupt",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.repo_unavailable", CategoryGeneral)
		applyErr, ok := cmdErr.Details.(*workspace.LaneApplyError)
		if !ok || len(applyErr.Repos) != 2 || applyErr.Repos[0].Status != workspace.LaneDiffPending {
			t.Fatalf("applyErr M4 debía conservar el listado completo de repos: %#v", cmdErr.Details)
		}
	})

	t.Run("M6: laneDiffAt con --base api=no-existe devuelve error lane.base_not_found", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "m6-base"}, deps); err != nil {
			t.Fatal(err)
		}
		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
			Workspace: "api-fix",
			Lane:      "m6-base",
			Base:      []string{"api=no-existe"},
		}, noDocker)
		requireCode(t, err, "lane.base_not_found", CategoryGeneral)
	})

	t.Run("M8: fallo real de commit-tree en el segundo repo da lane.partial_apply y el reintento solo integra shared", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "m8-ct"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "m8-ct", "api")
		sharedWT := filepath.Join(fx.wsDir, "lanes", "m8-ct", "shared")
		if err := os.WriteFile(filepath.Join(apiWT, "a.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "a.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio api ct")
		if err := os.WriteFile(filepath.Join(sharedWT, "s.go"), []byte("package shared\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, sharedWT, "add", "s.go")
		runGitTest(t, sharedWT, "commit", "-m", "cambio shared ct")

		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		failOnce := filepath.Join(shimBin, "fail-shared-commit-tree")
		if err := os.WriteFile(failOnce, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		canonShared, err := filepath.EvalSymlinks(sharedDir)
		if err != nil {
			canonShared = sharedDir
		}
		shim := fmt.Sprintf(`#!/bin/sh
if [ -f %q ] && [ "$(pwd -P)" = %q ]; then
  case " $* " in
    *" commit-tree "*)
      rm -f %q
      echo "simulated commit-tree failure" >&2
      exit 1
      ;;
  esac
fi
exec %q "$@"
`, failOnce, canonShared, failOnce, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		noDocker := makeNoDockerDeps(t, deps)
		_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "m8-ct",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.partial_apply", CategoryGeneral)
		details, ok := cmdErr.Details.(LaneApplyResult)
		if !ok || len(details.Applied) != 1 || details.Applied[0].Repository != "api" || len(details.Pending) != 1 || details.Pending[0] != "shared" {
			t.Fatalf("detalles M8 commit-tree inesperados: %#v", cmdErr.Details)
		}
		apiCommit := details.Applied[0].Commit

		// Reintento tras desaparecer el fallo transitorio de commit-tree: solo shared recibe commit.
		retryRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "m8-ct",
		}, noDocker)
		if err != nil {
			t.Fatalf("reintento M8 falló: %v", err)
		}
		if len(retryRes.Applied) != 1 || retryRes.Applied[0].Repository != "shared" {
			t.Fatalf("el reintento M8 solo debía integrar shared: %+v", retryRes)
		}
		if gotAPI := runGitTest(t, apiDir, "rev-parse", "HEAD"); gotAPI != apiCommit {
			t.Errorf("api no debía recibir otro commit en el reintento: %q vs %q", gotAPI, apiCommit)
		}
	})

	t.Run("R2-M2: entrega de OID en memoria y fallo a lane.publish_failed si el ejecutor no informa el OID", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, targetApp, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "r2-m2"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "r2-m2", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "m2.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "m2.go")
		runGitTest(t, apiWT, "commit", "-m", "cambio m2")

		// Simular un ejecutor que aplica el paso pero no entrega el OID al receptor en memoria
		// (conservando el ejecutor del relevo en el contexto).
		origFn := targetApp.fn
		targetApp.fn = func(c context.Context, p plan.Plan) error {
			return origFn(local.WithLaneIntegrateCommitRecorder(c, nil), p)
		}

		noDocker := makeNoDockerDeps(t, deps)
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "r2-m2",
		}, noDocker)
		cmdErr := requireCode(t, err, "lane.publish_failed", CategoryGeneral)
		details, ok := cmdErr.Details.(LaneApplyResult)
		if !ok || details.PublishError == nil || len(details.Pending) != 1 || details.Pending[0] != "api" {
			t.Fatalf("detalles R2-M2 inesperados: %#v", cmdErr.Details)
		}
	})

	t.Run("R2-M3: ref truncada o simbólica rota en lane cerrada bloquea con lane.repo_unavailable en lugar de sin_rama", func(t *testing.T) {
		cases := []struct {
			name    string
			content string
		}{
			{name: "ref truncada invalid", content: "invalid\n"},
			{name: "ref simbólica rota", content: "ref: refs/heads/inexistente\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
				configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

				if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "r2-m3"}, deps); err != nil {
					t.Fatal(err)
				}
				apiWT := filepath.Join(fx.wsDir, "lanes", "r2-m3", "api")
				if err := os.WriteFile(filepath.Join(apiWT, "ok.go"), []byte("package api\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				runGitTest(t, apiWT, "add", "ok.go")
				runGitTest(t, apiWT, "commit", "-m", "cambio api m3")
				if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "r2-m3"}, deps); err != nil {
					t.Fatal(err)
				}

				refPath := filepath.Join(sharedDir, ".git", "refs", "heads", "lane", "r2-m3")
				if err := os.WriteFile(refPath, []byte(tc.content), 0o644); err != nil {
					t.Fatal(err)
				}

				noDocker := makeNoDockerDeps(t, deps)
				diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
					Workspace: "api-fix",
					Lane:      "r2-m3",
				}, noDocker)
				if err != nil {
					t.Fatalf("laneDiffAt falló: %v", err)
				}
				if len(diffRes.Repos) != 2 || diffRes.Repos[0].Status != workspace.LaneDiffPending {
					t.Fatalf("diffRes inesperado: %+v", diffRes.Repos)
				}
				if diffRes.Repos[1].Status != workspace.LaneDiffBlocked || diffRes.Repos[1].Code != "lane.repo_unavailable" {
					t.Fatalf("shared debía quedar bloqueada con lane.repo_unavailable (no sin_rama), obtuvo: %+v", diffRes.Repos[1])
				}

				apiBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")
				_, err = laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
					Workspace: "api-fix",
					Lane:      "r2-m3",
				}, noDocker)
				requireCode(t, err, "lane.repo_unavailable", CategoryGeneral)
				if got := runGitTest(t, apiDir, "rev-parse", "HEAD"); got != apiBefore {
					t.Errorf("api no debía integrarse cuando shared tiene la ref corrupta")
				}
			})
		}
	})

	t.Run("R2-B1: resolución sola de merge observada vía laneDiffAt y laneApplyAt excluye L1", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "r2-merge"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "r2-merge", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "f.txt"), []byte("valor-lane-1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "f.txt")
		runGitTest(t, apiWT, "commit", "-m", "L1 ya integrado")
		l1OID := runGitTest(t, apiWT, "rev-parse", "HEAD")

		noDocker := makeNoDockerDeps(t, deps)
		if _, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "r2-merge",
		}, noDocker); err != nil {
			t.Fatalf("primer laneApplyAt falló: %v", err)
		}

		// Avanzar develop sobre el mismo archivo para forzar conflicto y resolverlo en un merge dentro de la lane.
		if err := os.WriteFile(filepath.Join(apiDir, "f.txt"), []byte("valor-develop-2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiDir, "add", "f.txt")
		runGitTest(t, apiDir, "commit", "-m", "D2 en develop")

		// Merge en la lane: primero incorpora el squash S1 y D2; como f.txt diverge, resolvemos en el propio commit de merge.
		mergeCmd := exec.Command("git", "merge", "--no-ff", "develop")
		mergeCmd.Dir = apiWT
		_ = mergeCmd.Run() // puede salir con conflicto; resolvemos explícitamente abajo
		if err := os.WriteFile(filepath.Join(apiWT, "f.txt"), []byte("valor-resuelto\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "f.txt")
		runGitTest(t, apiWT, "commit", "-m", "merge resolucion D2")

		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
			Workspace: "api-fix",
			Lane:      "r2-merge",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneDiffAt falló: %v", err)
		}
		apiDiff := diffRes.Repos[0]
		if apiDiff.Status != workspace.LaneDiffPending || len(apiDiff.Commits) == 0 {
			t.Fatalf("apiDiff inesperado: %+v", apiDiff)
		}
		var sawMerge bool
		for _, c := range apiDiff.Commits {
			if c.OID == l1OID || strings.Contains(c.Subject, "L1 ya integrado") {
				t.Errorf("L1 ya integrado no debía figurar en laneDiffAt: %+v", apiDiff.Commits)
			}
			if strings.Contains(c.Subject, "merge resolucion D2") {
				sawMerge = true
			}
		}
		if !sawMerge {
			t.Errorf("el merge de resolución debía figurar en laneDiffAt: %+v", apiDiff.Commits)
		}

		applyRes, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "r2-merge",
		}, noDocker)
		if err != nil {
			t.Fatalf("segundo laneApplyAt falló: %v", err)
		}
		if len(applyRes.Applied) != 1 || applyRes.Applied[0].Repository != "api" {
			t.Fatalf("applyRes inesperado: %+v", applyRes)
		}
		msg := runGitTest(t, apiDir, "show", "-s", "--format=%B", applyRes.Applied[0].Commit)
		if strings.Contains(msg, "L1 ya integrado") || !strings.Contains(msg, "merge resolucion D2") {
			t.Errorf("mensaje por defecto inesperado tras resolución sola de merge:\n%s", msg)
		}
	})

	t.Run("R2-B1: commits que se anulan entre sí en observador real dan pendiente en laneListAt sin invocar merge-tree y sin_cambios en laneDiffAt", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "r2-cancel"}, deps); err != nil {
			t.Fatal(err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "r2-cancel", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "x.txt"), []byte("temporal\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "x.txt")
		runGitTest(t, apiWT, "commit", "-m", "crea x")
		if err := os.Remove(filepath.Join(apiWT, "x.txt")); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "-A")
		runGitTest(t, apiWT, "commit", "-m", "borra x")

		// Shim que aborta si `lane list` intenta invocar `git merge-tree`.
		realGit, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shimBin := t.TempDir()
		shim := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" merge-tree "*)
    echo "merge-tree prohibido en lane list" >&2
    exit 99
    ;;
esac
exec %q "$@"
`, realGit)
		if err := os.WriteFile(filepath.Join(shimBin, "git"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		origPath := os.Getenv("PATH")
		t.Setenv("PATH", shimBin+string(os.PathListSeparator)+origPath)

		noDocker := makeNoDockerDeps(t, deps)
		listRes, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, noDocker)
		if err != nil {
			t.Fatalf("laneListAt falló (posible invocación de merge-tree): %v", err)
		}
		if len(listRes.Lanes) != 1 || listRes.Lanes[0].Integration != workspace.LaneListIntegrationPending {
			t.Fatalf("laneListAt debía reportar pendiente sin merge-tree, obtuvo: %+v", listRes.Lanes)
		}

		// Restaurar PATH real para comprobar que laneDiffAt (que sí compara árboles) reporta sin_cambios.
		t.Setenv("PATH", origPath)
		diffRes, err := laneDiffAt(ctx, fx.catalogDir, fx.localFile, LaneDiffOptions{
			Workspace: "api-fix",
			Lane:      "r2-cancel",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneDiffAt falló: %v", err)
		}
		if len(diffRes.Repos) != 2 || diffRes.Repos[0].Status != workspace.LaneDiffNoChanges {
			t.Fatalf("laneDiffAt debía reportar sin_cambios en api, obtuvo: %+v", diffRes.Repos)
		}
	})
}

func TestLaneListIncludesIntegrationWithoutDocker(t *testing.T) {
	ctx := context.Background()
	fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
	configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

	if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "abierta"}, deps); err != nil {
		t.Fatal(err)
	}
	if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "cerrada"}, deps); err != nil {
		t.Fatal(err)
	}
	if _, err := laneCloseAt(ctx, fx.catalogDir, fx.localFile, LaneCloseOptions{Workspace: "api-fix", Lane: "cerrada"}, deps); err != nil {
		t.Fatal(err)
	}

	noDocker := makeNoDockerDeps(t, deps)

	// 1. Recién abierta sin commits: integración sin_cambios; cerrada no aparece.
	list0, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, noDocker)
	if err != nil {
		t.Fatalf("laneListAt 0: %v", err)
	}
	if len(list0.Lanes) != 1 || list0.Lanes[0].Name != "abierta" || list0.Lanes[0].Status != workspace.LaneStatusComplete || list0.Lanes[0].Integration != workspace.LaneListIntegrationNoChanges {
		t.Fatalf("list0 inesperado: %+v", list0.Lanes)
	}

	// 2. Commit en api -> integración pendiente.
	apiWT := filepath.Join(fx.wsDir, "lanes", "abierta", "api")
	if err := os.WriteFile(filepath.Join(apiWT, "f.go"), []byte("package api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, apiWT, "add", "f.go")
	runGitTest(t, apiWT, "commit", "-m", "c1")

	list1, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, noDocker)
	if err != nil {
		t.Fatalf("laneListAt 1: %v", err)
	}
	if list1.Lanes[0].Integration != workspace.LaneListIntegrationPending {
		t.Fatalf("esperaba pendiente, obtuvo %+v", list1.Lanes[0])
	}

	// 3. Integrar con apply -> integración integrada (api integrada + shared sin_cambios).
	if _, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "abierta"}, noDocker); err != nil {
		t.Fatalf("laneApplyAt: %v", err)
	}
	list2, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, noDocker)
	if err != nil {
		t.Fatalf("laneListAt 2: %v", err)
	}
	if list2.Lanes[0].Status != workspace.LaneStatusComplete || list2.Lanes[0].Integration != workspace.LaneListIntegrationIntegrated {
		t.Fatalf("esperaba complete + integrada, obtuvo %+v", list2.Lanes[0])
	}
	if list2.Lanes[0].Worktrees[0].Integration != workspace.LaneListIntegrationIntegrated || list2.Lanes[0].Worktrees[1].Integration != workspace.LaneListIntegrationNoChanges {
		t.Errorf("integración por worktree inesperada: %+v", list2.Lanes[0].Worktrees)
	}

	// 4. Nuevo commit posterior -> vuelve a pendiente.
	if err := os.WriteFile(filepath.Join(apiWT, "f2.go"), []byte("package api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, apiWT, "add", "f2.go")
	runGitTest(t, apiWT, "commit", "-m", "c2")

	list3, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, noDocker)
	if err != nil {
		t.Fatalf("laneListAt 3: %v", err)
	}
	if list3.Lanes[0].Integration != workspace.LaneListIntegrationPending {
		t.Fatalf("tras commit nuevo esperaba pendiente, obtuvo %+v", list3.Lanes[0])
	}
}

func TestLaneApplyIdentityWithIsolatedGit(t *testing.T) {
	ctx := context.Background()

	setupIdentityCase := func(t *testing.T, globalCfgContent string, createGlobal bool) (openFixture, string, openDeps, *local.GitRelayIdentity) {
		t.Helper()
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "fix-id"}, deps); err != nil {
			t.Fatalf("laneOpenAt: %v", err)
		}
		apiWT := filepath.Join(fx.wsDir, "lanes", "fix-id", "api")
		if err := os.WriteFile(filepath.Join(apiWT, "id.go"), []byte("package api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, apiWT, "add", "id.go")
		runGitTest(t, apiWT, "commit", "-m", "feat: probar identidad")

		// Aislar HOME y configuración global/sistema del target para no leer ~/.gitconfig real.
		isolatedHome := t.TempDir()
		globalCfg := filepath.Join(isolatedHome, "global.gitconfig")
		if createGlobal {
			if err := os.WriteFile(globalCfg, []byte(globalCfgContent), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("HOME", isolatedHome)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(isolatedHome, "xdg"))
		t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

		// Usar la lectura real de identidad global en el target (`local.ReadGlobalGitIdentity`)
		// y capturar la identidad que laneApplyAt pasa en el saludo del relevo.
		var sentID local.GitRelayIdentity
		d := makeNoDockerDeps(t, deps)
		d.readGlobalGitIdentity = local.ReadGlobalGitIdentity
		d.openGitRelay = func(c context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			sentID = opts.Identity
			return openInProcessGitRelay(c, opts)
		}
		return fx, apiDir, d, &sentID
	}

	commitIdents := func(t *testing.T, repoDir, oid string) (an, ae, cn, ce string) {
		t.Helper()
		out := runGitTest(t, repoDir, "show", "-s", "--format=%an%x00%ae%x00%cn%x00%ce", oid)
		parts := strings.Split(out, "\x00")
		if len(parts) != 4 {
			t.Fatalf("formato de identidades inesperado: %q", out)
		}
		return parts[0], parts[1], parts[2], parts[3]
	}

	t.Run("Identidad solo global", func(t *testing.T) {
		globalCfg := `[user]
	name = Nombre Antiguo
	name = Ana Global
	email = vieja@example.test
	email = ana@global.test
[core]
	fsmonitor = /bin/false
`
		fx, apiDir, noDocker, _ := setupIdentityCase(t, globalCfg, true)
		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt (solo global) falló: %v", err)
		}
		if len(res.Applied) != 1 {
			t.Fatalf("esperaba 1 commit aplicado, obtuvo %+v", res)
		}
		an, ae, cn, ce := commitIdents(t, apiDir, res.Applied[0].Commit)
		if an != "Ana Global" || ae != "ana@global.test" || cn != "Ana Global" || ce != "ana@global.test" {
			t.Fatalf("identidad inesperada: author=%q <%s>, committer=%q <%s>", an, ae, cn, ce)
		}
	})

	t.Run("Identidad propia del repo prevalece sobre la global", func(t *testing.T) {
		globalCfg := `[user]
	name = Ana Global
	email = ana@global.test
`
		fx, apiDir, noDocker, _ := setupIdentityCase(t, globalCfg, true)
		runGitTest(t, apiDir, "config", "--local", "user.email", "repo@local.test")

		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt (propia del repo) falló: %v", err)
		}
		an, ae, cn, ce := commitIdents(t, apiDir, res.Applied[0].Commit)
		if an != "Ana Global" || ae != "repo@local.test" || cn != "Ana Global" || ce != "repo@local.test" {
			t.Fatalf("el repo debía prevalecer sobre la global: author=%q <%s>, committer=%q <%s>", an, ae, cn, ce)
		}
	})

	t.Run("Committer global distinto del usuario", func(t *testing.T) {
		globalCfg := `[user]
	name = Ana Global
	email = ana@global.test
[committer]
	email = committer@global.test
`
		fx, apiDir, noDocker, _ := setupIdentityCase(t, globalCfg, true)
		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt (committer global distinto) falló: %v", err)
		}
		an, ae, cn, ce := commitIdents(t, apiDir, res.Applied[0].Commit)
		if an != "Ana Global" || ae != "ana@global.test" || cn != "Ana Global" || ce != "committer@global.test" {
			t.Fatalf("esperaba autor=Ana Global <ana@global.test> y committer=Ana Global <committer@global.test>; obtuvo author=%q <%s>, committer=%q <%s>", an, ae, cn, ce)
		}
	})

	t.Run("Valor global con salto de línea no rompe --null ni las claves siguientes", func(t *testing.T) {
		globalCfg := `[user]
	name = "Ana\nPerez"
	email = ana@multiline.test
[committer]
	email = committer@multiline.test
`
		fx, apiDir, noDocker, sentID := setupIdentityCase(t, globalCfg, true)
		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt (valor con salto de línea) falló: %v", err)
		}
		if sentID.UserName != "Ana\nPerez" {
			t.Fatalf("el saludo del relevo no recibió el salto de línea intacto: %q", sentID.UserName)
		}
		an, ae, _, ce := commitIdents(t, apiDir, res.Applied[0].Commit)
		if an != "AnaPerez" || ae != "ana@multiline.test" || ce != "committer@multiline.test" {
			t.Fatalf("identidad tras valor multilínea inesperada: an=%q ae=%q ce=%q", an, ae, ce)
		}
	})

	t.Run("Sin config global (código 1 cuenta como vacío) usa la identidad local del repo", func(t *testing.T) {
		fx, apiDir, noDocker, sentID := setupIdentityCase(t, "", false)
		runGitTest(t, apiDir, "config", "--local", "user.name", "Solo Repo")
		runGitTest(t, apiDir, "config", "--local", "user.email", "solo@repo.test")

		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt (sin config global, con identidad local) falló: %v", err)
		}
		if *sentID != (local.GitRelayIdentity{}) {
			t.Fatalf("sin config global esperaba identidad vacía en el saludo, obtuvo %+v", *sentID)
		}
		an, ae, cn, ce := commitIdents(t, apiDir, res.Applied[0].Commit)
		if an != "Solo Repo" || ae != "solo@repo.test" || cn != "Solo Repo" || ce != "solo@repo.test" {
			t.Fatalf("identidad inesperada sin config global: author=%q <%s>, committer=%q <%s>", an, ae, cn, ce)
		}
	})

	t.Run("lane.identity_missing sin identidad en ningún lado (sin deducir del sistema ni del entorno)", func(t *testing.T) {
		// Incluso si el entorno del host define GIT_AUTHOR_* / EMAIL, el relevo no los usa
		// ni deduce identidad del sistema (`user.useConfigOnly=true`).
		t.Setenv("GIT_AUTHOR_NAME", "Host Env")
		t.Setenv("GIT_AUTHOR_EMAIL", "host@env.test")
		t.Setenv("GIT_COMMITTER_NAME", "Host Env")
		t.Setenv("GIT_COMMITTER_EMAIL", "host@env.test")
		t.Setenv("EMAIL", "host@env.test")

		fx, apiDir, noDocker, _ := setupIdentityCase(t, "", false)
		headBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")

		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		requireCode(t, err, "lane.identity_missing", CategoryGeneral)
		if got := runGitTest(t, apiDir, "rev-parse", "HEAD"); got != headBefore {
			t.Fatalf("api no debía avanzar sin identidad: %q vs %q", got, headBefore)
		}
	})

	// B2-A1: la identidad en un archivo incluido por la config global llega al
	// saludo y al commit (Git no sigue los include con --global sin --includes).
	t.Run("B2-A1: identidad en un archivo incluido por la config global", func(t *testing.T) {
		globalCfg := "[include]\n\tpath = gitconfig.local\n[core]\n\teditor = false\n"
		fx, apiDir, noDocker, sentID := setupIdentityCase(t, globalCfg, true)
		included := filepath.Join(filepath.Dir(os.Getenv("GIT_CONFIG_GLOBAL")), "gitconfig.local")
		if err := os.WriteFile(included, []byte("[user]\n\tname = Ana Incluida\n\temail = ana@incluida.test\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		res, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if err != nil {
			t.Fatalf("laneApplyAt (identidad incluida) falló: %v", err)
		}
		if sentID.UserName != "Ana Incluida" || sentID.UserEmail != "ana@incluida.test" {
			t.Fatalf("el saludo no recibió la identidad incluida: %+v", *sentID)
		}
		an, ae, cn, ce := commitIdents(t, apiDir, res.Applied[0].Commit)
		if an != "Ana Incluida" || ae != "ana@incluida.test" || cn != "Ana Incluida" || ce != "ana@incluida.test" {
			t.Fatalf("identidad incluida inesperada: author=%q <%s>, committer=%q <%s>", an, ae, cn, ce)
		}
	})

	// B2-B1: un fallo al leer la identidad global es del Git del target, antes de
	// abrir el contenedor: git.check_failed, sin arrancar el relevo.
	t.Run("B2-B1: config global rota da git.check_failed sin abrir el relevo", func(t *testing.T) {
		fx, apiDir, noDocker, _ := setupIdentityCase(t, "", true)
		relayOpened := false
		open := noDocker.openGitRelay
		noDocker.openGitRelay = func(c context.Context, opts local.GitRelaySessionOptions) (*local.GitRelaySession, error) {
			relayOpened = true
			return open(c, opts)
		}
		headBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")

		// La config rota solo mientras corre el comando: runGitTest también la lee.
		globalCfg := os.Getenv("GIT_CONFIG_GLOBAL")
		if err := os.WriteFile(globalCfg, []byte("[user\n\tname = roto\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{
			Workspace: "api-fix",
			Lane:      "fix-id",
		}, noDocker)
		if werr := os.WriteFile(globalCfg, nil, 0o600); werr != nil {
			t.Fatal(werr)
		}
		requireCode(t, err, "git.check_failed", CategoryGeneral)
		if relayOpened {
			t.Fatal("no debía abrirse el relevo si falla la lectura de la identidad")
		}
		if got := runGitTest(t, apiDir, "rev-parse", "HEAD"); got != headBefore {
			t.Fatalf("api no debía avanzar: %q vs %q", got, headBefore)
		}
	})
}

func TestLaneRelayFailureScenarios(t *testing.T) {
	requireTestGitRelativeWorktrees(t)
	ctx := context.Background()

	t.Run("Contenedor de Git caído a mitad de la consulta (lane list) en el segundo repo", func(t *testing.T) {
		fx, _, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "list-mid-fail"}, deps); err != nil {
			t.Fatalf("laneOpenAt falló: %v", err)
		}

		// Matar el relevo en cuanto llega una operación dirigida a sharedDir.
		d := deps
		d.openGitRelay = newRelayFaultOpener(t, func(op string, args []string) bool { return false }, func(req relayWireRequest) bool {
			return string(req.Dir) == sharedDir
		})
		res, err := laneListAt(ctx, fx.catalogDir, fx.localFile, LaneListOptions{Workspace: "api-fix"}, d)
		cmdErr := requireCode(t, err, "lane.git_container_failed", CategoryGeneral)
		if len(res.Lanes) != 0 {
			t.Fatalf("no debía devolver lanes parciales ni desconocidas tras corte del relevo: %+v", res.Lanes)
		}
		// B2-B5: con un error, res.Lanes siempre está vacío; lo que importa es
		// que el error no informe un repo no disponible ni una lane desconocida.
		msg := strings.ToLower(err.Error())
		for _, bad := range []string{"desconocida", "no disponible", "no_disponible"} {
			if strings.Contains(msg, bad) {
				t.Errorf("el error no debía informar %q por el corte del relevo: %v", bad, err)
			}
		}
		if cmdErr.Details != nil {
			t.Errorf("lane list no debía devolver detalle parcial tras el corte: %#v", cmdErr.Details)
		}
	})

	t.Run("Contenedor de Git caído después de integrar api y antes de integrar shared", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		configureOriginHeadAndWorkBranch(t, apiDir, sharedDir)
		runGitTest(t, apiDir, "config", "--local", "user.name", "Tester")
		runGitTest(t, apiDir, "config", "--local", "user.email", "t@example.test")
		runGitTest(t, sharedDir, "config", "--local", "user.name", "Tester")
		runGitTest(t, sharedDir, "config", "--local", "user.email", "t@example.test")

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "apply-mid-fail"}, deps); err != nil {
			t.Fatalf("laneOpenAt falló: %v", err)
		}
		for _, repo := range []string{"api", "shared"} {
			wt := filepath.Join(fx.wsDir, "lanes", "apply-mid-fail", repo)
			if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte(repo+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			runGitTest(t, wt, "add", "f.txt")
			runGitTest(t, wt, "commit", "-m", "cambio en "+repo)
		}
		sharedHeadBefore := runGitTest(t, sharedDir, "rev-parse", "HEAD")

		// Matar el relevo cuando empieza `commit-tree` para sharedDir (api ya fue verificado e integrado).
		var apiVerified atomic.Bool
		d := deps
		d.openGitRelay = newRelayFaultOpener(t, nil, func(req relayWireRequest) bool {
			args := req.argsStrings()
			if string(req.Dir) == apiDir && req.Op == "git" && slices.Contains(args, "merge") && slices.Contains(args, "--ff-only") {
				apiVerified.Store(true)
			}
			if apiVerified.Load() && string(req.Dir) == sharedDir && req.Op == "git" && slices.Contains(args, "commit-tree") {
				return true
			}
			return false
		})

		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "apply-mid-fail"}, d)
		requireCode(t, err, "lane.partial_apply", CategoryGeneral)
		if !strings.Contains(strings.ToLower(err.Error()), "contenedor de git") {
			t.Errorf("el error debía indicar la causa en el contenedor de Git: %v", err)
		}
		var ce *Error
		if !errors.As(err, &ce) {
			t.Fatalf("esperaba *Error, obtuvo %T", err)
		}
		details, ok := ce.Details.(LaneApplyResult)
		if !ok {
			t.Fatalf("esperaba LaneApplyResult en detalles, obtuvo %T", ce.Details)
		}
		if len(details.Applied) != 1 || details.Applied[0].Repository != "api" {
			t.Errorf("esperaba api integrado, obtuvo %+v", details.Applied)
		}
		if !slices.Equal(details.Pending, []string{"shared"}) {
			t.Errorf("esperaba shared pendiente, obtuvo %+v", details.Pending)
		}
		if got := runGitTest(t, sharedDir, "rev-parse", "HEAD"); got != sharedHeadBefore {
			t.Errorf("shared no debía avanzar: %q vs %q", got, sharedHeadBefore)
		}
	})

	t.Run("Contenedor de Git caído al verificar la integración de api (primer repo)", func(t *testing.T) {
		fx, apiDir, _, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		runGitTest(t, apiDir, "config", "--local", "user.name", "Tester")
		runGitTest(t, apiDir, "config", "--local", "user.email", "t@example.test")

		if _, err := laneOpenAt(ctx, fx.catalogDir, fx.localFile, LaneOpenOptions{Workspace: "api-fix", Lane: "apply-verify-fail"}, deps); err != nil {
			t.Fatalf("laneOpenAt falló: %v", err)
		}
		wt := filepath.Join(fx.wsDir, "lanes", "apply-verify-fail", "api")
		if err := os.WriteFile(filepath.Join(wt, "v.txt"), []byte("v\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, wt, "add", "v.txt")
		runGitTest(t, wt, "commit", "-m", "cambio verificable")
		apiHeadBefore := runGitTest(t, apiDir, "rev-parse", "HEAD")

		// Dejar ejecutar `merge --ff-only` sobre api y matar el relevo en el siguiente mensaje (verificación posterior).
		var afterMerge atomic.Bool
		d := deps
		d.openGitRelay = newRelayFaultOpener(t, nil, func(req relayWireRequest) bool {
			if afterMerge.Load() {
				return true
			}
			args := req.argsStrings()
			if string(req.Dir) == apiDir && req.Op == "git" && slices.Contains(args, "merge") && slices.Contains(args, "--ff-only") {
				afterMerge.Store(true)
			}
			return false
		})

		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "apply-verify-fail"}, d)
		requireCode(t, err, "lane.git_container_failed", CategoryGeneral)
		if !strings.Contains(err.Error(), "lane diff") || !strings.Contains(strings.ToLower(err.Error()), "sin verificar") {
			t.Errorf("el error debía indicar sin verificar y sugerir lane diff: %v", err)
		}
		var ce *Error
		if !errors.As(err, &ce) {
			t.Fatalf("esperaba *Error, obtuvo %T", err)
		}
		details, ok := ce.Details.(LaneApplyResult)
		if !ok {
			t.Fatalf("esperaba LaneApplyResult en detalles, obtuvo %T", ce.Details)
		}
		apiHeadAfter := runGitTest(t, apiDir, "rev-parse", "HEAD")
		if apiHeadAfter == apiHeadBefore {
			t.Errorf("api debía haber avanzado antes de la caída en la verificación")
		}
		// B2-B3: el repo sin verificar conserva su rama y el commit creado.
		apiBranch := runGitTest(t, apiDir, "symbolic-ref", "--short", "HEAD")
		want := []LaneUnverifiedRepo{{Repository: "api", TargetBranch: apiBranch, Commit: apiHeadAfter}}
		if !slices.Equal(details.Unverified, want) {
			t.Errorf("Unverified = %+v, esperaba %+v", details.Unverified, want)
		}
	})

	t.Run("Docker detenido con una lane inexistente falla con docker.unavailable sin tocar repos", func(t *testing.T) {
		fx, apiDir, sharedDir, _, deps, _, _ := setupTwoRepoLaneFixture(t)
		apiHead := runGitTest(t, apiDir, "rev-parse", "HEAD")
		sharedHead := runGitTest(t, sharedDir, "rev-parse", "HEAD")

		d := deps
		d.dockerImageDetails = func(context.Context, string) (local.ImageInfo, error) {
			return local.ImageInfo{}, local.ErrDockerUnavailable
		}
		d.dockerFindContainers = func(context.Context, map[string]string) ([]local.ContainerInfo, error) {
			return nil, local.ErrDockerUnavailable
		}
		_, err := laneApplyAt(ctx, fx.catalogDir, fx.localFile, LaneApplyOptions{Workspace: "api-fix", Lane: "inexistente"}, d)
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		if runGitTest(t, apiDir, "rev-parse", "HEAD") != apiHead || runGitTest(t, sharedDir, "rev-parse", "HEAD") != sharedHead {
			t.Errorf("ningún repo debía cambiar con Docker detenido")
		}
	})
}
