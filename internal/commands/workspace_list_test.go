package commands

import (
	"context"
	"encoding/json"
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
	res, err := workspaceListAt(ctx, f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{}, f.deps)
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
	if _, err := workspaceListAt(cancelled, f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{}, f.deps); !isCode(err, "workspace.list_cancelled") {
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

// Con un filtro, lo que queda fuera no se consulta ni se nombra.
func TestWorkspaceListByLabel(t *testing.T) {
	f := newLifecycleFixture(t, false)
	writeCatalog(t, f.fx, map[string]string{
		"projects/api/project.toml":   "id = \"api\"\nidentities = [\"cliente\"]\nlabels = [\"acme\", \"interno\"]\n",
		"projects/infra/project.toml": "id = \"infra\"\nidentities = [\"cliente\"]\nlabels = [\"globex\"]\n",
		"projects/notas/project.toml": "id = \"notas\"\nidentities = [\"cliente\"]\n",
		"workspaces/api-remoto.toml":  "id = \"api-remoto\"\nproject = \"infra\"\ntarget = \"remoto\"\nidentity = \"cliente\"\n",
		"workspaces/notas.toml":       "id = \"notas\"\nproject = \"notas\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
	})
	f.docker.add("api-fix", f.wsDir, true)
	dials := 0
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		dials++
		return nil, NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH con el target srv-remoto")
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	list := func(labels ...string) (WorkspaceListResult, string) {
		t.Helper()
		res, err := workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{Labels: labels}, f.deps)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, w := range res.Workspaces {
			got = append(got, w.Workspace+"="+strings.Join(w.Labels, "+"))
		}
		return res, strings.Join(got, " ")
	}

	res, got := list("acme")
	if got != "api-fix=acme" || res.Workspaces[0].State != WorkspaceRunning {
		t.Errorf("acme = %q, %+v", got, res)
	}
	out, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"interno", "globex", "infra", "remoto", "notas"} {
		if strings.Contains(res.Text()+string(out), secret) {
			t.Errorf("con acme se nombra %q:\n%s\n%s", secret, res.Text(), out)
		}
	}
	if dials != 0 || len(res.Warnings) != 0 {
		t.Errorf("se consultó un target de otra label: %d, %q", dials, res.Warnings)
	}

	if _, got := list("acme", "globex"); got != "api-fix=acme api-remoto=globex" || dials != 1 {
		t.Errorf("dos labels = %q, %d conexiones", got, dials)
	}
	if res, got := list("otra"); got != "" || res.Text() != "Ningún workspace tiene la label otra." {
		t.Errorf("sin resultados = %q, %q", got, res.Text())
	}
	res, got = list()
	if got != "api-fix=acme+interno api-remoto=globex notas=" {
		t.Errorf("todos = %q", got)
	}
	if out, _ := json.Marshal(res); !strings.Contains(string(out), `"labels":[]`) {
		t.Errorf("sin labels debía ser una lista vacía: %s", out)
	}
}

// El aviso de un target inalcanzable no nombra esta máquina, que puede ser el
// target de otra label.
func TestWorkspaceListByLabelWarning(t *testing.T) {
	f := newLifecycleFixture(t, false)
	if err := os.Remove(filepath.Join(f.fx.catalogDir, "workspaces", "api-remoto.toml")); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, f.fx, map[string]string{
		"targets/otra.toml":          "id = \"otra\"\n",
		"projects/acme/project.toml": "id = \"acme\"\nidentities = [\"cliente\"]\nlabels = [\"acme\"]\n",
		"workspaces/lejos.toml":      "id = \"lejos\"\nproject = \"acme\"\ntarget = \"otra\"\nidentity = \"cliente\"\n",
	})
	res, err := workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{Labels: []string{"acme"}}, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "target otra: es otra máquina") || strings.Contains(res.Warnings[0], "laptop") {
		t.Errorf("avisos = %q", res.Warnings)
	}
	if !strings.Contains(res.Text(), "lejos") || !strings.Contains(res.Text(), "acme") {
		t.Errorf("la tabla debía decir la label:\n%s", res.Text())
	}

	// Sin this_target no se sabe si es otra máquina: el motivo lo explica.
	if err := os.WriteFile(f.fx.localFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	res, err = workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{Labels: []string{"acme"}}, f.deps)
	if err != nil || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "this_target") {
		t.Errorf("avisos sin this_target = %q, %v", res.Warnings, err)
	}
}
