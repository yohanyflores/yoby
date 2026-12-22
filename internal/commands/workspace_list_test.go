package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
)

func (f *lifecycleFixture) list(t *testing.T, ctx context.Context) (WorkspaceListResult, map[string]string) {
	t.Helper()
	res, err := workspaceListAt(ctx, f.fx.catalogDir, f.fx.localFile, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, w := range res.Workspaces {
		states[w.Workspace] = w.State
	}
	return res, states
}

func wsTOML(id, target string) string {
	return fmt.Sprintf("id = %q\nproject = \"api\"\ntarget = %q\nidentity = \"cliente\"\n", id, target)
}

func TestWorkspaceListStates(t *testing.T) {
	bothLifecycleFixtures(t, func(t *testing.T, f *lifecycleFixture) {
		writeCatalog(t, f.fx, map[string]string{
			"workspaces/web.toml":   wsTOML("web", f.target),
			"workspaces/docs.toml":  wsTOML("docs", f.target),
			"workspaces/ajeno.toml": wsTOML("ajeno", f.target),
		})
		if err := os.Remove(filepath.Join(f.fx.catalogDir, "workspaces", "api-remoto.toml")); err != nil {
			t.Fatal(err)
		}
		workspaces := filepath.Dir(f.wsDir)
		f.docker.add("api-fix", f.wsDir, true)
		f.docker.add("web", filepath.Join(workspaces, "web"), false)
		f.docker.add("ajeno", t.TempDir(), true)
		// La exclusión de otro comando no lo hace esperar.
		release, err := localTarget{workspaceLockBase: f.lockBase()}.LockWorkspace("yoby-1000-api-fix")
		if err != nil {
			t.Fatal(err)
		}
		defer release()

		res, states := f.list(t, context.Background())
		want := map[string]string{"api-fix": WorkspaceRunning, "web": WorkspaceStopped, "docs": WorkspaceNotCreated, "ajeno": WorkspaceForeign}
		if fmt.Sprint(states) != fmt.Sprint(want) || len(res.Warnings) != 0 {
			t.Fatalf("estados = %v, avisos %q", states, res.Warnings)
		}
		if first := res.Workspaces[0]; first.Workspace != "ajeno" || first.Project != "api" || first.Target != f.target || first.Identity != "cliente" {
			t.Errorf("primero = %+v", first)
		}
		for _, s := range []string{"en marcha", "apagado", "sin contenedor", "de otra raíz"} {
			if !strings.Contains(res.Text(), s) {
				t.Errorf("falta %q en:\n%s", s, res.Text())
			}
		}
		if len(f.docker.steps) != 0 {
			t.Errorf("list no debe cambiar nada: %v", f.docker.steps)
		}
	})
}

// Un target que no responde, o sin alias, no frena ni hace fallar a los demás.
func TestWorkspaceListUnreachable(t *testing.T) {
	f := newLifecycleFixture(t, false)
	writeCatalog(t, f.fx, map[string]string{
		"targets/otra.toml":     "id = \"otra\"\n",
		"workspaces/lejos.toml": wsTOML("lejos", "otra"),
	})
	f.docker.add("api-fix", f.wsDir, true)
	localDone := make(chan struct{})
	remoteDial = func(ctx context.Context, r target.Resolved) (*remoteTarget, error) {
		if got := connectTimeout(ctx); got != listConnectTimeout {
			t.Errorf("plazo de conexión = %v", got)
		}
		// Un plazo en el contexto cortaría una primera subida lenta.
		if _, ok := ctx.Deadline(); ok {
			t.Error("el contexto no debía tener plazo")
		}
		// Falla recién después de que terminó el local: van en paralelo.
		select {
		case <-localDone:
		case <-time.After(5 * time.Second):
			t.Error("el target remoto frenó al local")
		}
		return nil, NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target srv-remoto")
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	find := f.deps.open.dockerFindContainers
	f.deps.open.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		defer close(localDone)
		return find(ctx, labels)
	}

	res, states := f.list(t, context.Background())
	if states["api-fix"] != WorkspaceRunning || states["api-remoto"] != WorkspaceUnknown || states["lejos"] != WorkspaceUnknown {
		t.Fatalf("estados = %v", states)
	}
	joined := strings.Join(res.Warnings, "\n")
	if len(res.Warnings) != 2 || !strings.Contains(joined, "target remoto") || !strings.Contains(joined, "target otra") {
		t.Fatalf("avisos = %q", res.Warnings)
	}
}

func TestWorkspaceListDockerDownAndEmpty(t *testing.T) {
	f := newLifecycleFixture(t, false)
	if err := os.Remove(filepath.Join(f.fx.catalogDir, "workspaces", "api-remoto.toml")); err != nil {
		t.Fatal(err)
	}
	f.deps.open.dockerCheck = func(context.Context) error { return fmt.Errorf("%w: no responde", local.ErrDockerUnavailable) }
	res, states := f.list(t, context.Background())
	if states["api-fix"] != WorkspaceUnknown || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "laptop") {
		t.Fatalf("Docker caído = %v, %q", states, res.Warnings)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := workspaceListAt(cancelled, f.fx.catalogDir, f.fx.localFile, f.deps); !isCode(err, "workspace.list_cancelled") {
		t.Fatalf("cancelado = %v", err)
	}

	if err := os.Remove(filepath.Join(f.fx.catalogDir, catalog.WorkspaceFile(testWsID("api-fix")))); err != nil {
		t.Fatal(err)
	}
	res, _ = f.list(t, context.Background())
	if len(res.Workspaces) != 0 || !strings.Contains(res.Text(), "No hay workspaces") {
		t.Fatalf("vacío = %+v", res)
	}
}
