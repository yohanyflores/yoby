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
	"github.com/yohanyflores/yoby/internal/sys/desktop"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
	"github.com/yohanyflores/yoby/internal/terminal"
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
	// Cada target con el código de su fallo.
	codes := map[string]string{}
	for _, e := range res.TargetErrors {
		codes[e.Target] = e.Code
	}
	if codes["remoto"] != "target.ssh_failed" || codes["otra"] != "target.unreachable" || len(codes) != 2 {
		t.Errorf("errores de los targets = %+v", res.TargetErrors)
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
	// Ocultar el nombre de la máquina no pierde el código.
	if len(res.TargetErrors) != 1 || res.TargetErrors[0].Code != "target.unreachable" || strings.Contains(res.TargetErrors[0].Message, "laptop") {
		t.Errorf("errores de los targets = %+v", res.TargetErrors)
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

// Spec workspaces, «Listado parcial de workspaces» y «Última apertura».
func TestWorkspaceListPartial(t *testing.T) {
	f := newLifecycleFixture(t, false)
	writeCatalog(t, f.fx, map[string]string{
		"projects/api/project.toml":   "id = \"api\"\nidentities = [\"cliente\"]\nlabels = [\"acme\"]\n",
		"projects/infra/project.toml": "id = \"infra\"\nidentities = [\"cliente\"]\nlabels = [\"globex\"]\n",
		"targets/vps.toml":            "id = \"vps\"\nssh = \"vps\"\n",
		"workspaces/infra.toml":       "id = \"infra\"\nproject = \"infra\"\ntarget = \"vps\"\nidentity = \"cliente\"\n",
	})
	f.docker.add("api-fix", f.wsDir, true)
	dials := 0
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		dials++
		return nil, NewError(CategoryGeneral, "target.ssh_failed", "falló la conexión SSH")
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	finds := 0
	find := f.deps.open.dockerFindContainers
	f.deps.open.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		finds++
		return find(ctx, labels)
	}
	when := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	f.deps.open.hostState.now = func() time.Time { return when }
	if _, err := f.deps.open.hostState.recordOpened(testWsID("api-fix")); err != nil {
		t.Fatal(err)
	}
	list := func(opts WorkspaceListOptions) (WorkspaceListResult, string) {
		t.Helper()
		res, err := workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, opts, f.deps)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, w := range res.Workspaces {
			got = append(got, w.Workspace+"="+w.State)
		}
		return res, strings.Join(got, " ")
	}

	// Un solo target: los otros no se contactan.
	res, got := list(WorkspaceListOptions{Target: "laptop"})
	if got != "api-fix=running" || dials != 0 || len(res.Warnings) != 0 {
		t.Fatalf("--target laptop = %q, %d conexiones, %q", got, dials, res.Warnings)
	}
	if lo := res.Workspaces[0].LastOpened; lo == nil || !lo.Equal(when) {
		t.Errorf("last_opened = %v", lo)
	}
	if !strings.Contains(res.Text(), "ÚLTIMA APERTURA") || !strings.Contains(res.Text(), when.Local().Format("2006-01-02 15:04")) {
		t.Errorf("texto:\n%s", res.Text())
	}
	if _, got := list(WorkspaceListOptions{Target: "vps", Labels: []string{"acme"}}); got != "" || dials != 0 {
		t.Errorf("--target vps --label acme = %q, %d conexiones", got, dials)
	}

	// Sin consultar: ninguna conexión, ni siquiera a la máquina actual.
	finds = 0
	res, got = list(WorkspaceListOptions{NoState: true})
	if got != "api-fix=unchecked api-remoto=unchecked infra=unchecked" || dials != 0 || finds != 0 || len(res.Warnings) != 0 {
		t.Fatalf("--no-state = %q, %d conexiones, %d consultas, %q", got, dials, finds, res.Warnings)
	}
	out, _ := json.Marshal(res)
	if !strings.Contains(string(out), `"workspace":"infra","project":"infra","labels":["globex"],"icon":"shapes:infra","target":"vps","identity":"cliente","state":"unchecked","last_opened":null`) {
		t.Errorf("json:\n%s", out)
	}
	if !strings.Contains(res.Text(), "sin consultar") {
		t.Errorf("texto:\n%s", res.Text())
	}
	if _, got := list(WorkspaceListOptions{NoState: true, Target: "vps", Labels: []string{"globex"}}); got != "infra=unchecked" || dials != 0 {
		t.Errorf("combinadas = %q", got)
	}

	// Un target que no existe nombra solo lo escrito, también con un filtro.
	for _, name := range []string{"nada", "No Válido"} {
		_, err := workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{Target: name, Labels: []string{"acme"}}, f.deps)
		e, ok := AsError(err)
		if !ok || e.Code != "target.not_found" || e.Category != CategoryGeneral {
			t.Fatalf("%q = %v", name, err)
		}
		for _, other := range []string{"vps", "laptop", "globex", "infra", "api"} {
			if strings.Contains(e.Message, other) {
				t.Errorf("el error nombra %q: %s", other, e.Message)
			}
		}
	}
}

// En Hyprland, la lista dice qué workspaces tienen su ventana principal
// abierta en este host; fuera de Hyprland, o si falla, no dice nada
// (ADR-0041).
func TestWorkspaceListWindows(t *testing.T) {
	windowsOf := func(res WorkspaceListResult) map[string]string {
		out := map[string]string{}
		for _, w := range res.Workspaces {
			switch {
			case w.Window == nil:
				out[w.Workspace] = "nil"
			case *w.Window:
				out[w.Workspace] = "sí"
			default:
				out[w.Workspace] = "no"
			}
		}
		return out
	}
	setup := func(t *testing.T) *lifecycleFixture {
		f := newLifecycleFixture(t, false)
		writeCatalog(t, f.fx, map[string]string{"workspaces/web.toml": wsTOML("web", f.target)})
		if err := os.Remove(filepath.Join(f.fx.catalogDir, "workspaces", "api-remoto.toml")); err != nil {
			t.Fatal(err)
		}
		return f
	}

	t.Run("en Hyprland", func(t *testing.T) {
		f := setup(t)
		calls := 0
		f.deps.open.windows = func(context.Context) ([]terminal.Window, error) {
			calls++
			return []terminal.Window{
				mainWindowOf("api-fix", "0xa", 1),
				{Address: "0xb", Class: "dev.yoby.ws-web", Title: "yoby · web · fix"},
			}, nil
		}
		for _, opts := range []WorkspaceListOptions{{}, {NoState: true}} {
			calls = 0
			res, err := workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, opts, f.deps)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(windowsOf(res)); got != "map[api-fix:sí web:no]" || calls != 1 || len(res.Warnings) != 0 {
				t.Fatalf("NoState=%v: ventanas %s, búsquedas %d, avisos %q", opts.NoState, got, calls, res.Warnings)
			}
			raw, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"window":true`) || !strings.Contains(string(raw), `"window":false`) {
				t.Fatalf("JSON: %s", raw)
			}
			if text := res.Text(); !strings.Contains(text, "VENTANA") || !strings.Contains(text, "abierta") {
				t.Fatalf("texto:\n%s", text)
			}
		}
	})

	for name, windows := range map[string]func(context.Context) ([]terminal.Window, error){
		"fuera de Hyprland": func(context.Context) ([]terminal.Window, error) { return nil, desktop.ErrUnavailable },
		"la búsqueda falla": func(context.Context) ([]terminal.Window, error) { return nil, fmt.Errorf("hyprctl no respondió") },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.deps.open.windows = windows
			res, _ := f.list(t, context.Background())
			if got := fmt.Sprint(windowsOf(res)); got != "map[api-fix:nil web:nil]" || len(res.Warnings) != 0 {
				t.Fatalf("ventanas %s, avisos %q", got, res.Warnings)
			}
			raw, _ := json.Marshal(res)
			if strings.Contains(string(raw), `"window"`) || strings.Contains(res.Text(), "VENTANA") {
				t.Fatalf("no debía decir nada de ventanas: %s\n%s", raw, res.Text())
			}
		})
	}
}

// El ícono de cada workspace, resuelto, en --json y no en el texto (ADR-0042).
func TestWorkspaceListIcon(t *testing.T) {
	f := newLifecycleFixture(t, false)
	writeCatalog(t, f.fx, map[string]string{
		"projects/pr-32/project.toml": "id = \"pr-32\"\nidentities = [\"cliente\"]\nicon = \"dogs:pr-32\"\n",
		"workspaces/pr-32-srv.toml":   "id = \"pr-32-srv\"\nproject = \"pr-32\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
		"workspaces/otro.toml":        "id = \"otro\"\nproject = \"pr-32\"\ntarget = \"laptop\"\nidentity = \"cliente\"\nicon = \"rings:remoto\"\n",
	})
	res, err := workspaceListAt(context.Background(), f.fx.catalogDir, f.fx.localFile, WorkspaceListOptions{NoState: true}, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, w := range res.Workspaces {
		got[w.Workspace] = w.Icon
	}
	if got["pr-32-srv"] != "dogs:pr-32-srv" || got["otro"] != "rings:remoto" || got["api-fix"] != "shapes:api-fix" {
		t.Errorf("íconos = %v", got)
	}
	if out, _ := json.Marshal(res); !strings.Contains(string(out), `"icon":"rings:remoto"`) {
		t.Errorf("--json sin el ícono: %s", out)
	}
	if strings.Contains(res.Text(), "rings:remoto") || strings.Contains(res.Text(), "dogs:") {
		t.Errorf("el texto no lleva el ícono:\n%s", res.Text())
	}
}

// «Producción en la lista»: solo con el registro del target, del arranque
// actual, y sin entrar al contenedor.
func TestWorkspaceListProduction(t *testing.T) {
	bothTunnelWorlds(t, twoTunnels, func(t *testing.T, w *tunnelsWorld) {
		if err := os.Remove(filepath.Join(w.fx.catalogDir, "workspaces", "api-remoto.toml")); err != nil && w.ws != "api-remoto" {
			t.Fatal(err)
		}
		production := func() (string, []string) {
			t.Helper()
			execs := w.execs
			res, err := workspaceListAt(context.Background(), w.fx.catalogDir, w.fx.localFile, WorkspaceListOptions{Target: w.target}, w.deps)
			if err != nil {
				t.Fatal(err)
			}
			if w.execs != execs {
				t.Fatal("la lista entró al contenedor")
			}
			for _, i := range res.Workspaces {
				if i.Workspace == w.ws {
					return strings.Join(i.Production, ","), res.Warnings
				}
			}
			t.Fatalf("sin %s: %+v", w.ws, res)
			return "", nil
		}
		check := func(when, want string) {
			t.Helper()
			if got, warnings := production(); got != want || len(warnings) != 0 {
				t.Fatalf("%s = %q, %q", when, got, warnings)
			}
		}
		w.mustUp("panel")
		check("uno que no es de producción", "")
		w.mustUp("pedidos")
		check("abierto", "pedidos")
		// Lo era al abrirlo, aunque ya no se declare.
		w.declare("")
		check("sin declarar", "pedidos")
		w.declare(twoTunnels)
		w.reboot("")
		check("otro arranque", "")
		w.mustUp("pedidos")
		if _, err := w.stop(); err != nil {
			t.Fatal(err)
		}
		check("apagado", "")
		// Un registro ilegible avisa y no oculta el estado.
		w.reboot("")
		writeFixture(t, filepath.Join(w.wsDir, ".yoby", "tunnels.json"), "{", 0o600)
		if got, warnings := production(); got != "" || len(warnings) != 1 {
			t.Fatalf("ilegible = %q, %q", got, warnings)
		}
	})
}
