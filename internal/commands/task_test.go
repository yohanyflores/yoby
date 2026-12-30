package commands

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/workspace"
)

// taskWorld simula mise y la sesión de zellij del contenedor de api-fix: las
// tareas, los registros, la instancia de la sesión, sus clientes y paneles.
// Aplicar el plan de task run cambia los paneles como lo haría zellij.
type taskWorld struct {
	t  *testing.T
	fx openFixture
	mu sync.Mutex

	tasks    string
	clients  string
	instance string
	panes    []workspace.SessionPane
	// records es el contenido del registro de cada tarea; alive, el inicio
	// del proceso que sigue vivo para su último inicio.
	records map[string]string
	alive   map[string]string
	// dropNewTab simula a zellij que no abre el tab.
	dropNewTab bool

	execs   [][]string
	miseDir string
	applied []plan.Plan
	focused int
	newTabs [][]string
	nextID  int
	deps    openDeps
}

func newTaskWorld(t *testing.T) *taskWorld {
	t.Helper()
	fx := readyFixture(t)
	w := &taskWorld{t: t, fx: fx, clients: oneClient, instance: "inst1", nextID: 10,
		tasks:   `[{"name":"test","description":"Pruebas","source":"/x","hide":false},{"name":"fmt","description":"","source":"/y","hide":false}]`,
		panes:   []workspace.SessionPane{{ID: 0, TabID: 0, TabName: "api-fix"}},
		records: map[string]string{}, alive: map[string]string{}, focused: -1}
	applier := &openRecordingApplier{fn: w.apply}
	w.deps = makeTestDeps(fx, applier, applier)
	w.deps.dockerFindContainers = findSequence(fx.wsDir, []local.ContainerInfo{projectContainer("cid", true, "healthy")})
	w.deps.dockerExec = w.exec
	return w
}

func (w *taskWorld) exec(_ context.Context, container, user, workDir string, env map[string]string, args ...string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.execs = append(w.execs, args)
	switch {
	case slices.Equal(args, []string{"mise", "tasks", "ls", "--json"}):
		w.miseDir = workDir
		return w.tasks, nil
	case len(args) == 5 && args[2] == workspace.TaskRecordsScript:
		var b strings.Builder
		for name, content := range w.records {
			b.WriteString("@file " + workspace.TaskRecordName(name) + "\n" + content)
			if a, ok := w.alive[name]; ok {
				b.WriteString("@alive " + a + "\n")
			}
		}
		return b.String(), nil
	case len(args) == 5 && args[2] == workspace.SessionInstanceScript:
		if args[4] != "api-fix" {
			w.t.Errorf("instancia de la sesión %q", args[4])
		}
		return w.instance + "\n", nil
	case slices.Contains(args, "list-clients"):
		return w.clients, nil
	case slices.Contains(args, "list-panes"):
		data, _ := json.Marshal(w.panes)
		return string(data), nil
	}
	w.t.Errorf("docker exec inesperado: %q", args)
	return "", nil
}

func (w *taskWorld) apply(_ context.Context, p plan.Plan) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.applied = append(w.applied, p)
	for _, step := range p.Steps {
		e, ok := step.(plan.ExecStep)
		if !ok || e.Container != "cid" {
			w.t.Errorf("paso inesperado: %#v", step)
			continue
		}
		i := slices.Index(e.Args, "action")
		if i < 0 || !slices.Equal(e.Args[:3], []string{"zellij", "--session", "api-fix"}) {
			w.t.Errorf("acción inesperada: %q", e.Args)
			continue
		}
		action := e.Args[i+1:]
		switch action[0] {
		case "go-to-tab-by-id":
			w.focused, _ = strconv.Atoi(action[1])
		case "close-tab-by-id":
			id, _ := strconv.Atoi(action[1])
			w.panes = slices.DeleteFunc(w.panes, func(p workspace.SessionPane) bool { return p.TabID == id })
		case "new-tab":
			w.newTabs = append(w.newTabs, action)
			if !w.dropNewTab {
				w.panes = append(w.panes, workspace.SessionPane{ID: w.nextID, TabID: w.nextID, TabName: action[2]})
				w.nextID++
			}
		default:
			w.t.Errorf("acción de zellij inesperada: %q", action)
		}
	}
	return nil
}

func (w *taskWorld) list() (TaskListResult, error) {
	return taskListAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TaskListOptions{Workspace: "api-fix"}, w.deps)
}

func (w *taskWorld) run(task string) (TaskRunResult, error) {
	return taskRunAt(context.Background(), w.fx.catalogDir, w.fx.localFile, TaskRunOptions{Workspace: "api-fix", Task: task}, w.deps)
}

func (w *taskWorld) tabs(name string) []int {
	var ids []int
	for _, p := range w.panes {
		if p.TabName == name && !slices.Contains(ids, p.TabID) {
			ids = append(ids, p.TabID)
		}
	}
	return ids
}

func TestTaskList(t *testing.T) {
	t.Run("tareas sin resultado", func(t *testing.T) {
		w := newTaskWorld(t)
		res, err := w.list()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(res)
		want := `{"workspace":"api-fix","tasks":[{"name":"fmt","description":"","last":null},{"name":"test","description":"Pruebas","last":null}]}`
		if string(data) != want {
			t.Fatalf("json = %s", data)
		}
		if w.miseDir != "/workspace/repositories/api" {
			t.Errorf("mise corrió en %q", w.miseDir)
		}
		if !strings.Contains(res.Text(), "test — Pruebas") {
			t.Errorf("texto:\n%s", res.Text())
		}
	})
	t.Run("último resultado", func(t *testing.T) {
		w := newTaskWorld(t)
		w.records["test"] = "start r1 1000 42 555 inst1 7\nend r1 1012 1\n"
		w.records["fmt"] = "start r2 2000 43 777 inst1 8\n"
		res, err := w.list()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(res)
		if !strings.Contains(string(data), `{"name":"test","description":"Pruebas","last":{"state":"finished","start":"1970-01-01T00:16:40Z","code":1,"seconds":12}}`) ||
			!strings.Contains(string(data), `{"name":"fmt","description":"","last":{"state":"interrupted","start":"1970-01-01T00:33:20Z"}}`) {
			t.Fatalf("json = %s", data)
		}
		if text := res.Text(); !strings.Contains(text, "terminó con 1 en 12s") || !strings.Contains(text, "fmt · interrumpida") {
			t.Errorf("texto:\n%s", text)
		}
		w.alive["fmt"] = "777"
		res, _ = w.list()
		if res.Tasks[0].Last.State != workspace.TaskRunning {
			t.Errorf("con el proceso vivo = %+v", res.Tasks[0].Last)
		}
	})
	t.Run("contenedor apagado", func(t *testing.T) {
		w := newTaskWorld(t)
		w.deps.dockerFindContainers = findSequence(w.fx.wsDir, []local.ContainerInfo{projectContainer("cid", false, "")})
		_, err := w.list()
		cmdErr := requireCode(t, err, "workspace.not_running", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby open api-fix") {
			t.Errorf("mensaje = %q", cmdErr.Message)
		}
	})
	t.Run("sin tomar el candado", func(t *testing.T) {
		w := newTaskWorld(t)
		lock, err := acquireWorkspaceLock(w.deps.workspaceLockBase, testProject, os.Getuid())
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if _, err := w.list(); err != nil {
			t.Fatalf("task list con el candado tomado: %v", err)
		}
	})
}

func TestTaskRun(t *testing.T) {
	t.Run("correr las pruebas", func(t *testing.T) {
		w := newTaskWorld(t)
		res, err := w.run("test")
		if err != nil {
			t.Fatal(err)
		}
		if res.Action != workspace.TaskOpen || res.Tab != "tarea test" || len(w.tabs("tarea test")) != 1 {
			t.Fatalf("res = %+v, paneles %+v", res, w.panes)
		}
		want := workspace.TaskRunAction("test", "/workspace/repositories/api")
		if len(w.newTabs) != 1 || !slices.Equal(w.newTabs[0], want) {
			t.Fatalf("new-tab = %q", w.newTabs)
		}
	})
	t.Run("tarea desconocida", func(t *testing.T) {
		w := newTaskWorld(t)
		_, err := w.run("desplegar")
		requireCode(t, err, "task.not_found", CategoryGeneral)
		if len(w.applied) != 0 {
			t.Fatal("abrió algo")
		}
	})
	t.Run("ya corre", func(t *testing.T) {
		w := newTaskWorld(t)
		w.records["test"] = "start r1 1000 42 555 inst1 7\n"
		w.alive["test"] = "555"
		w.panes = append(w.panes, workspace.SessionPane{ID: 7, TabID: 3, TabName: "tarea test"})
		res, err := w.run("test")
		if err != nil || res.Action != workspace.TaskFocus || w.focused != 3 || len(w.newTabs) != 0 {
			t.Fatalf("res = %+v, %v, foco %d, tabs nuevos %q", res, err, w.focused, w.newTabs)
		}
	})
	t.Run("ya terminó", func(t *testing.T) {
		w := newTaskWorld(t)
		w.records["test"] = "start r1 1000 42 555 inst1 7\nend r1 1012 1\n"
		w.panes = append(w.panes, workspace.SessionPane{ID: 7, TabID: 3, TabName: "tarea test", Exited: true})
		res, err := w.run("test")
		if err != nil || res.Action != workspace.TaskReplace {
			t.Fatalf("res = %+v, %v", res, err)
		}
		if tabs := w.tabs("tarea test"); len(tabs) != 1 || tabs[0] == 3 {
			t.Fatalf("tabs de la tarea = %v", tabs)
		}
	})
	for name, extra := range map[string]func(w *taskWorld){
		"tab con otro panel": func(w *taskWorld) {
			w.panes = append(w.panes, workspace.SessionPane{ID: 8, TabID: 3, TabName: "tarea test"})
		},
		"sesión recreada": func(w *taskWorld) { w.instance = "inst2" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newTaskWorld(t)
			w.records["test"] = "start r1 1000 42 555 inst1 7\nend r1 1012 1\n"
			w.panes = append(w.panes, workspace.SessionPane{ID: 7, TabID: 3, TabName: "tarea test", Exited: true})
			extra(w)
			before := slices.Clone(w.panes)
			_, err := w.run("test")
			cmdErr := requireCode(t, err, "task.tab_in_use", CategoryGeneral)
			if !strings.Contains(cmdErr.Message, "ciérralo a mano") {
				t.Errorf("mensaje = %q", cmdErr.Message)
			}
			if len(w.applied) != 0 || !slices.Equal(w.panes, before) {
				t.Fatalf("tocó la sesión: %+v", w.panes)
			}
		})
	}
	t.Run("ventana cerrada", func(t *testing.T) {
		w := newTaskWorld(t)
		w.clients = "CLIENT_ID  ZELLIJ_PANE_ID RUNNING_COMMAND\n"
		_, err := w.run("test")
		cmdErr := requireCode(t, err, "task.no_session", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "yoby open api-fix") || len(w.applied) != 0 {
			t.Fatalf("mensaje = %q, planes %d", cmdErr.Message, len(w.applied))
		}
	})
	t.Run("zellij no abre el tab", func(t *testing.T) {
		w := newTaskWorld(t)
		w.dropNewTab = true
		_, err := w.run("test")
		requireCode(t, err, "task.run_failed", CategoryGeneral)
	})
	t.Run("contenedor apagado", func(t *testing.T) {
		w := newTaskWorld(t)
		w.deps.dockerFindContainers = findSequence(w.fx.wsDir, []local.ContainerInfo{projectContainer("cid", false, "")})
		_, err := w.run("test")
		requireCode(t, err, "workspace.not_running", CategoryGeneral)
	})
}

// Exclusión al correr una tarea: con el candado tomado por otro comando,
// falla con workspace.busy sin abrir nada.
func TestTaskRunBusy(t *testing.T) {
	w := newTaskWorld(t)
	lock, err := acquireWorkspaceLock(w.deps.workspaceLockBase, testProject, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	_, err = w.run("test")
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if len(w.applied) != 0 || len(w.execs) != 0 {
		t.Fatalf("tocó la sesión: %d planes, %q", len(w.applied), w.execs)
	}
}
