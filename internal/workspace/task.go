package workspace

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// Tareas de mise en tabs de la sesión de zellij del workspace (ADR-0047).
//
// Cada ejecución lanzada por `yoby task run` corre un envoltorio fijo que
// anota su inicio y su final en un registro por tarea, dentro del contenedor y
// fuera de los montajes. El nombre de la tarea va siempre como argumento,
// nunca como texto de shell.

const (
	// TaskStateDir guarda un registro por tarea; se pierde al recrear el
	// contenedor.
	TaskStateDir = "/home/yoby/.local/state/yoby/tasks"
	// TaskTabPrefix es el comienzo del nombre del tab de una tarea.
	TaskTabPrefix = "tarea "
	// taskWrapperArg0 es el $0 del envoltorio, solo para mostrar.
	taskWrapperArg0 = "yoby-task"
)

// TaskWrapperScript es el envoltorio de cada ejecución: anota el inicio (un
// identificador propio, su PID, el inicio de su proceso y la instancia y el
// panel de zellij), corre `mise run <tarea>` y anota el código y el final.
// Como zellij repite con ⏎ el comando del panel, cada repetición también se
// anota. $1 es la tarea y $2, su registro.
const TaskWrapperScript = `name=$1 rec=$2
mkdir -p "${rec%/*}" || exit 125
run=$(cat /proc/sys/kernel/random/uuid 2>/dev/null) || run=$$-$(date +%s)
pstart=$(sed 's/^.*) //' /proc/$$/stat | cut -d' ' -f20)
printf 'start %s %s %s %s %s %s\n' "$run" "$(date +%s)" "$$" "$pstart" "${ZELLIJ_SESSION_ID:--}" "${ZELLIJ_PANE_ID:--}" > "$rec.tmp" && mv -f "$rec.tmp" "$rec"
mise run "$name"
code=$?
printf 'end %s %s %s\n' "$run" "$(date +%s)" "$code" >> "$rec"
exit $code`

// TaskRecordsScript imprime cada registro de dir precedido de `@file
// <nombre>` y, si el proceso de su último inicio sigue vivo, `@alive <inicio
// del proceso>`. $1 es la carpeta de los registros.
const TaskRecordsScript = `d=$1
[ -d "$d" ] || exit 0
for f in "$d"/*; do
  [ -f "$f" ] || continue
  case "${f##*/}" in *.*) continue ;; esac
  printf '@file %s\n' "${f##*/}"
  cat "$f"
  pid=$(sed -n 's/^start [^ ]* [^ ]* \([0-9][0-9]*\) .*/\1/p' "$f" | tail -n 1)
  if [ -n "$pid" ] && [ -r "/proc/$pid/stat" ]; then
    printf '@alive %s\n' "$(sed 's/^.*) //' "/proc/$pid/stat" | cut -d' ' -f20)"
  fi
done`

// SessionInstanceScript imprime la instancia viva de la sesión de zellij $1:
// el nombre del socket del proceso `zellij --server` que tiene
// ZELLIJ_SESSION_NAME=$1 en su entorno. Es lo que el panel ve como
// ZELLIJ_SESSION_ID.
const SessionInstanceScript = `for d in /proc/[0-9]*; do
  [ "$d" = "/proc/$$" ] && continue
  sock=$({ tr '\0' '\n' < "$d/cmdline"; } 2>/dev/null | sed -n '/^--server$/{n;p;q;}')
  [ -n "$sock" ] || continue
  { tr '\0' '\n' < "$d/environ"; } 2>/dev/null | grep -qx "ZELLIJ_SESSION_NAME=$1" || continue
  printf '%s\n' "${sock##*/}"
done; true`

// TaskTabName es el nombre del tab de la tarea.
func TaskTabName(task string) string { return TaskTabPrefix + task }

// TaskRecordName es el nombre del archivo del registro de la tarea: base64
// para URL sin relleno, porque un nombre de tarea de mise puede tener `:` o
// `/`.
func TaskRecordName(task string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(task))
}

// TaskRecordPath es la ruta del registro de la tarea en el contenedor.
func TaskRecordPath(task string) string {
	return path.Join(TaskStateDir, TaskRecordName(task))
}

// TaskRunAction son los argumentos de `zellij action` que abren el tab de la
// tarea con su panel de comando en dir.
func TaskRunAction(task, dir string) []string {
	return []string{"new-tab", "-n", TaskTabName(task), "-c", dir, "--",
		"sh", "-c", TaskWrapperScript, taskWrapperArg0, task, TaskRecordPath(task)}
}

// Task es una tarea de mise que ve el workspace.
type Task struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ParseMiseTasks lee la salida de `mise tasks ls --json`, sin las tareas
// ocultas, en orden por nombre.
func ParseMiseTasks(out string) ([]Task, error) {
	var raw []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Hide        bool   `json:"hide"`
	}
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return []Task{}, nil
	}
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("salida de mise tasks ls inválida: %w", err)
	}
	tasks := make([]Task, 0, len(raw))
	for _, t := range raw {
		if t.Hide || t.Name == "" {
			continue
		}
		tasks = append(tasks, Task{Name: t.Name, Description: t.Description})
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Name < tasks[j].Name })
	return tasks, nil
}

// Estados del último resultado de una tarea.
const (
	TaskRunning     = "running"
	TaskFinished    = "finished"
	TaskInterrupted = "interrupted"
)

// TaskResult es la última ejecución registrada de una tarea.
type TaskResult struct {
	State string    `json:"state"`
	Start time.Time `json:"start"`
	// Code y Seconds solo con State finished.
	Code    *int `json:"code,omitempty"`
	Seconds *int `json:"seconds,omitempty"`
	// Run identifica la ejecución; Session y Pane, la instancia de la sesión
	// de zellij y el panel en que corrió ("" si no se conocen).
	Run     string `json:"-"`
	Session string `json:"-"`
	Pane    string `json:"-"`
}

// ParseTaskRecords lee la salida de TaskRecordsScript: el último resultado de
// cada tarea por su nombre. Un registro ilegible o sin inicio se omite. Una
// ejecución sin final cuyo proceso ya no existe, o es otro, queda
// interrumpida.
func ParseTaskRecords(out string) map[string]TaskResult {
	results := map[string]TaskResult{}
	type pending struct {
		name   string
		lines  []string
		alive  string
		hasAlv bool
	}
	var cur *pending
	flush := func() {
		if cur == nil {
			return
		}
		if r, ok := taskResultFrom(cur.lines, cur.alive, cur.hasAlv); ok {
			results[cur.name] = r
		}
		cur = nil
	}
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "@file "):
			flush()
			raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(line, "@file "))
			if err != nil || len(raw) == 0 {
				continue
			}
			cur = &pending{name: string(raw)}
		case cur == nil:
		case strings.HasPrefix(line, "@alive "):
			cur.alive, cur.hasAlv = strings.TrimPrefix(line, "@alive "), true
		default:
			cur.lines = append(cur.lines, line)
		}
	}
	flush()
	return results
}

func taskResultFrom(lines []string, alive string, hasAlive bool) (TaskResult, bool) {
	var (
		r         TaskResult
		pstart    string
		startUnix int64
		found     bool
	)
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) == 7 && f[0] == "start" {
			unix, err := strconv.ParseInt(f[2], 10, 64)
			if err != nil {
				continue
			}
			r = TaskResult{State: TaskInterrupted, Start: time.Unix(unix, 0).UTC(), Run: f[1],
				Session: dashEmpty(f[5]), Pane: dashEmpty(f[6])}
			pstart, startUnix, found = f[4], unix, true
			continue
		}
		if found && len(f) == 4 && f[0] == "end" && f[1] == r.Run {
			end, err1 := strconv.ParseInt(f[2], 10, 64)
			code, err2 := strconv.Atoi(f[3])
			if err1 != nil || err2 != nil {
				continue
			}
			secs := int(end - startUnix)
			if secs < 0 {
				secs = 0
			}
			r.State, r.Code, r.Seconds = TaskFinished, &code, &secs
		}
	}
	if !found {
		return TaskResult{}, false
	}
	if r.State == TaskInterrupted && hasAlive && alive == pstart {
		r.State = TaskRunning
	}
	return r, true
}

func dashEmpty(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// SessionPane es un panel de `zellij action list-panes -a -j`.
type SessionPane struct {
	ID       int    `json:"id"`
	IsPlugin bool   `json:"is_plugin"`
	Exited   bool   `json:"exited"`
	TabID    int    `json:"tab_id"`
	TabName  string `json:"tab_name"`
	PaneCwd  string `json:"pane_cwd"`
	// Command es el comando con que se abrió, con sus argumentos; vacío en
	// una shell.
	Command string `json:"terminal_command"`
}

// ParseSessionPanes lee la salida de `list-panes -a -j`.
func ParseSessionPanes(out string) ([]SessionPane, error) {
	var panes []SessionPane
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &panes); err != nil {
		return nil, fmt.Errorf("salida de zellij list-panes inválida: %w", err)
	}
	return panes, nil
}

// Lo que hace `task run`.
const (
	// TaskOpen abre un tab nuevo.
	TaskOpen = "open"
	// TaskFocus enfoca el tab de la tarea, que sigue corriendo.
	TaskFocus = "focus"
	// TaskReplace cierra el tab terminado de la tarea y abre uno nuevo.
	TaskReplace = "replace"
	// TaskTabInUse no toca nada: hay un tab de la tarea que yoby no puede
	// dar por suyo.
	TaskTabInUse = "tab_in_use"
)

// TaskRunInput es lo observado para decidir `task run`.
type TaskRunInput struct {
	Task string
	// Result es el último registro de la tarea, si hay.
	Result *TaskResult
	// Instance es la instancia viva de la sesión del workspace ("" si no se
	// pudo saber).
	Instance string
	Panes    []SessionPane
}

// TaskRunDecision es lo que decide DecideTaskRun. TabID es el tab que se
// enfoca o se cierra.
type TaskRunDecision struct {
	Action string
	TabID  int
}

// DecideTaskRun decide si `task run` abre, enfoca o reemplaza el tab de la
// tarea (ADR-0047). El panel de la tarea es el del registro, en la misma
// instancia de la sesión: si sigue corriendo se enfoca; si terminó y es el
// único panel de su tab, se reemplaza. Cualquier otro tab con el nombre de la
// tarea, o un tab con más paneles, es tab_in_use.
func DecideTaskRun(in TaskRunInput) TaskRunDecision {
	if pane, ok := ownTaskPane(in); ok {
		if !pane.Exited {
			return TaskRunDecision{Action: TaskFocus, TabID: pane.TabID}
		}
		count := 0
		for _, p := range in.Panes {
			if !p.IsPlugin && p.TabID == pane.TabID {
				count++
			}
		}
		if count == 1 {
			return TaskRunDecision{Action: TaskReplace, TabID: pane.TabID}
		}
		return TaskRunDecision{Action: TaskTabInUse, TabID: pane.TabID}
	}
	name := TaskTabName(in.Task)
	for _, p := range in.Panes {
		if p.TabName == name {
			return TaskRunDecision{Action: TaskTabInUse, TabID: p.TabID}
		}
	}
	return TaskRunDecision{Action: TaskOpen}
}

// ownTaskPane busca el panel del último registro de la tarea en la instancia
// viva de la sesión.
func ownTaskPane(in TaskRunInput) (SessionPane, bool) {
	r := in.Result
	if r == nil || r.Session == "" || r.Pane == "" || in.Instance == "" || r.Session != in.Instance {
		return SessionPane{}, false
	}
	id, err := strconv.Atoi(r.Pane)
	if err != nil {
		return SessionPane{}, false
	}
	for _, p := range in.Panes {
		if !p.IsPlugin && p.ID == id {
			return p, true
		}
	}
	return SessionPane{}, false
}

// ParseSessionInstance lee la salida de SessionInstanceScript: la instancia,
// o "" si no hay una sola.
func ParseSessionInstance(out string) string {
	fields := strings.Fields(out)
	if len(fields) != 1 {
		return ""
	}
	return fields[0]
}

// PlanTaskRun arma las acciones de zellij sobre la sesión del workspace que
// cumplen la decisión: enfocar el tab, o cerrar el terminado y abrir uno
// nuevo, o abrir uno nuevo en dir. tab_in_use no hace nada.
func PlanTaskRun(wsID catalog.ID, ownZellijConfig bool, container, task, dir string, d TaskRunDecision) plan.Plan {
	var p plan.Plan
	action := func(args ...string) {
		user, env, cmd := SessionAction(wsID, ownZellijConfig, args...)
		p.Add(plan.ExecStep{Container: container, User: user, Env: env, Args: cmd})
	}
	switch d.Action {
	case TaskFocus:
		action("go-to-tab-by-id", strconv.Itoa(d.TabID))
	case TaskReplace:
		action("close-tab-by-id", strconv.Itoa(d.TabID))
		action(TaskRunAction(task, dir)...)
	case TaskOpen:
		action(TaskRunAction(task, dir)...)
	}
	return p
}
