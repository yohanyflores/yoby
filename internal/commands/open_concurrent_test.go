package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// nopHost es el aplicador del host de una ventana que no se lanza.
type nopHost struct{}

func (nopHost) Apply(context.Context, plan.Plan) error { return nil }

// captureOutput redirige los descriptores 1 y 2 del proceso a un archivo
// mientras corre fn, y devuelve lo que se escribió en ellos: también lo de los
// procesos hijos que los heredan.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "salida")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	saved := map[int]int{}
	for _, fd := range []int{1, 2} {
		dup, err := unix.Dup(fd)
		if err != nil {
			t.Fatal(err)
		}
		saved[fd] = dup
		if err := unix.Dup3(int(out.Fd()), fd, 0); err != nil {
			t.Fatal(err)
		}
	}
	func() {
		defer func() {
			for fd, dup := range saved {
				_ = unix.Dup3(dup, fd, 0)
				_ = unix.Close(dup)
			}
		}()
		fn()
	}()
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Dos aperturas a la vez en un mismo proceso, como las lanza el manager: dos
// workspaces del mismo perfil, sin preguntas, que comparten el agente. Las dos
// terminan bien y nada llega a la terminal fuera de Progress (ADR-0038).
func TestTwoOpensInOneProcess(t *testing.T) {
	e := newAgentEnv(t, clienteKey(t), "")
	writeCatalog(t, e.fx, map[string]string{
		"workspaces/web.toml": "id = \"web\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n",
	})
	webDir := filepath.Join(filepath.Dir(e.fx.wsDir), "web")
	if err := os.MkdirAll(filepath.Join(webDir, "repositories", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	containers := map[string]local.ContainerInfo{}
	for ws, dir := range map[string]string{"api-fix": e.fx.wsDir, "web": webDir} {
		c := projectContainer("cid-"+ws, true, "healthy")
		c.Labels[workspace.LabelWorkspace] = ws
		c.Labels[workspace.LabelComposeProject] = "yoby-1000-" + ws
		c.Mounts = []local.ContainerMount{{Type: "bind", Source: filepath.Join(dir, "repositories"), Destination: workspace.ContainerRepositoriesDir}}
		containers[c.Labels[workspace.LabelComposeProject]] = c
	}
	// Las dos llegan a Docker antes de que ninguna siga.
	var arrived sync.WaitGroup
	arrived.Add(2)
	var mu sync.Mutex
	first := map[string]bool{}
	e.deps.dockerFindContainers = func(ctx context.Context, labels map[string]string) ([]local.ContainerInfo, error) {
		project := labels[workspace.LabelComposeProject]
		c, ok := containers[project]
		if !ok {
			return nil, errors.New("contenedor inesperado: " + project)
		}
		mu.Lock()
		wait := !first[project]
		first[project] = true
		mu.Unlock()
		if wait {
			arrived.Done()
			both := make(chan struct{})
			go func() { arrived.Wait(); close(both) }()
			select {
			case <-both:
			case <-time.After(10 * time.Second):
				return nil, errors.New("las dos aperturas no se solaparon")
			}
		}
		return []local.ContainerInfo{c}, nil
	}
	// Y las dos lanzan su ventana con el agente ya tomado: la segunda lo
	// encuentra listo, porque la primera todavía lo sostiene.
	var launched sync.WaitGroup
	launched.Add(2)
	e.deps.hostApplier = barrierApplier{windowApplier{nopHost{}, e.deps.workspaceLockBase}, &launched}

	ctx := WithoutPrompts(context.Background())
	results := map[string]error{}
	progress := map[string]*strings.Builder{"api-fix": {}, "web": {}}
	written := captureOutput(t, func() {
		var wg sync.WaitGroup
		for ws, p := range progress {
			wg.Go(func() {
				_, err := openAt(ctx, e.fx.catalogDir, e.fx.localFile, OpenOptions{Workspace: ws, Progress: p}, e.deps)
				mu.Lock()
				results[ws] = err
				mu.Unlock()
			})
		}
		wg.Wait()
	})
	for ws, err := range results {
		if err != nil {
			t.Errorf("%s: %v", ws, err)
		}
		if !strings.Contains(progress[ws].String(), "Levantando contenedor") {
			t.Errorf("%s: el avance no llegó a Progress: %q", ws, progress[ws].String())
		}
		if e.deps.hostState.lastOpened(mustID(t, ws)).IsZero() {
			t.Errorf("%s: no se anotó la apertura", ws)
		}
	}
	if written != "" {
		t.Errorf("se escribió fuera de Progress:\n%s", written)
	}
	// El agente es uno: la llave se cargó una sola vez.
	if n := e.target.loadedKeys(); n != 1 {
		t.Errorf("la llave se cargó %d veces; planes:\n%s", n, e.target.planKinds())
	}
}

// barrierApplier espera, al lanzar una ventana, a que la otra apertura
// también la lance.
type barrierApplier struct {
	windowApplier
	launched *sync.WaitGroup
}

func (a barrierApplier) Apply(ctx context.Context, p plan.Plan) error {
	if launchedHandoff(p) != "" {
		a.launched.Done()
		both := make(chan struct{})
		go func() { a.launched.Wait(); close(both) }()
		select {
		case <-both:
		case <-time.After(10 * time.Second):
			return errors.New("las dos ventanas no se lanzaron a la vez")
		}
	}
	return a.windowApplier.Apply(ctx, p)
}
