package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runTaskWrapper corre el envoltorio como lo haría el panel de zellij, con un
// `mise` falso que escribe sus argumentos y termina con el código de
// $FAKE_CODE.
func runTaskWrapper(t *testing.T, dir, task, rec string, code string) *exec.Cmd {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > \"$FAKE_ARGS\"\n[ -n \"$FAKE_WAIT\" ] && while [ ! -e \"$FAKE_WAIT\" ]; do sleep 0.05; done\nexit \"$FAKE_CODE\"\n"
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", TaskWrapperScript, taskWrapperArg0, task, rec)
	cmd.Env = []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"FAKE_ARGS=" + filepath.Join(dir, "args"),
		"FAKE_CODE=" + code,
		"ZELLIJ_SESSION_ID=inst1",
		"ZELLIJ_PANE_ID=7",
	}
	return cmd
}

func readRecords(t *testing.T, dir string) map[string]TaskResult {
	t.Helper()
	out, err := exec.Command("sh", "-c", TaskRecordsScript, "sh", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("TaskRecordsScript: %v\n%s", err, out)
	}
	return ParseTaskRecords(string(out))
}

func TestTaskWrapper(t *testing.T) {
	for _, task := range []string{"test", "db:migrate", "build/web", `it's "raro" $(x)`} {
		t.Run(task, func(t *testing.T) {
			dir := t.TempDir()
			state := filepath.Join(dir, "state", "tasks")
			rec := filepath.Join(state, TaskRecordName(task))
			if strings.ContainsAny(TaskRecordName(task), "/:.") {
				t.Fatalf("nombre de registro inseguro: %q", TaskRecordName(task))
			}
			cmd := runTaskWrapper(t, dir, task, rec, "3")
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 3 {
				t.Fatalf("el envoltorio terminó con %v, esperaba 3", err)
			}
			args, _ := os.ReadFile(filepath.Join(dir, "args"))
			if string(args) != "run\n"+task+"\n" {
				t.Fatalf("mise recibió %q", args)
			}
			got := readRecords(t, state)
			r, ok := got[task]
			if !ok || r.State != TaskFinished || r.Code == nil || *r.Code != 3 || r.Seconds == nil ||
				r.Session != "inst1" || r.Pane != "7" || time.Since(r.Start) > time.Minute {
				t.Fatalf("registro = %+v (todos: %v)", r, got)
			}
			first := r.Run

			// Una repetición (⏎ en el panel) vuelve a anotar, con otro id.
			cmd = runTaskWrapper(t, dir, task, rec, "0")
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			r = readRecords(t, state)[task]
			if r.State != TaskFinished || *r.Code != 0 || r.Run == first {
				t.Fatalf("repetición = %+v (antes %s)", r, first)
			}
		})
	}
}

// Cortada (el tab se cerró o el contenedor se detuvo): queda interrumpida,
// nunca en curso. Mientras corre, en curso.
func TestTaskWrapperInterrupted(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "tasks")
	rec := filepath.Join(state, TaskRecordName("larga"))
	cmd := runTaskWrapper(t, dir, "larga", rec, "0")
	cmd.Env = append(cmd.Env, "FAKE_WAIT="+filepath.Join(dir, "nunca"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if r, ok := readRecords(t, state)["larga"]; ok {
			if r.State != TaskRunning {
				t.Fatalf("en marcha = %+v", r)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("el envoltorio no anotó el inicio")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// SIGHUP, como cuando zellij cierra el tab.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
	_ = cmd.Wait()
	r := readRecords(t, state)["larga"]
	if r.State != TaskInterrupted || r.Code != nil {
		t.Fatalf("cortada = %+v", r)
	}
}

func TestParseTaskRecords(t *testing.T) {
	name := TaskRecordName("test")
	out := strings.Join([]string{
		"@file " + name,
		"start r1 1000 42 555 inst panel",
		"end r1 1012 1",
		"@file " + TaskRecordName("viva"),
		"start r2 2000 43 777 inst 9",
		"@alive 777",
		"@file " + TaskRecordName("otro-proceso"),
		"start r3 2000 44 777 - -",
		"@alive 778",
		"@file " + TaskRecordName("fin-ajeno"),
		"start r4 3000 45 1 inst 3",
		"end r3 3005 0",
		"@file %%%",
		"start x 1 1 1 a b",
		"@file " + TaskRecordName("vacio"),
	}, "\n")
	got := ParseTaskRecords(out)
	if r := got["test"]; r.State != TaskFinished || *r.Code != 1 || *r.Seconds != 12 || !r.Start.Equal(time.Unix(1000, 0)) {
		t.Errorf("test = %+v", r)
	}
	if r := got["viva"]; r.State != TaskRunning || r.Code != nil {
		t.Errorf("viva = %+v", r)
	}
	// El PID existe pero es otro proceso: interrumpida.
	if r := got["otro-proceso"]; r.State != TaskInterrupted || r.Session != "" || r.Pane != "" {
		t.Errorf("otro-proceso = %+v", r)
	}
	// Un final de otra ejecución no cierra esta.
	if r := got["fin-ajeno"]; r.State != TaskInterrupted {
		t.Errorf("fin-ajeno = %+v", r)
	}
	if len(got) != 4 {
		t.Errorf("registros = %v", got)
	}
}

func TestParseMiseTasks(t *testing.T) {
	out := `[{"name":"test","description":"Pruebas","source":"/x","hide":false},
	{"name":"db:migrate","description":"","source":"/y","hide":false},
	{"name":"oculta","description":"","source":"/y","hide":true}]`
	got, err := ParseMiseTasks(out)
	want := []Task{{Name: "db:migrate"}, {Name: "test", Description: "Pruebas"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseMiseTasks = %v, %v", got, err)
	}
	if got, err := ParseMiseTasks("\n"); err != nil || len(got) != 0 || got == nil {
		t.Fatalf("vacío = %#v, %v", got, err)
	}
	if _, err := ParseMiseTasks("no"); err == nil {
		t.Fatal("JSON inválido no falló")
	}
}

func TestTaskRunAction(t *testing.T) {
	got := TaskRunAction("db:migrate", "/workspace/repositories/api")
	want := []string{"new-tab", "-n", "tarea db:migrate", "-c", "/workspace/repositories/api", "--",
		"sh", "-c", TaskWrapperScript, "yoby-task", "db:migrate", TaskStateDir + "/" + TaskRecordName("db:migrate")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskRunAction = %q", got)
	}
}

func TestDecideTaskRun(t *testing.T) {
	own := &TaskResult{State: TaskFinished, Session: "inst", Pane: "7"}
	taskPane := SessionPane{ID: 7, TabID: 3, TabName: "tarea test"}
	shell := SessionPane{ID: 1, TabID: 0, TabName: "api-fix"}
	plugin := SessionPane{ID: 2, IsPlugin: true, TabID: 3}
	exited := taskPane
	exited.Exited = true
	renamed := exited
	renamed.TabName = "mío"
	cases := []struct {
		name string
		in   TaskRunInput
		want TaskRunDecision
	}{
		{"sin tab", TaskRunInput{Task: "test", Instance: "inst", Panes: []SessionPane{shell}}, TaskRunDecision{Action: TaskOpen}},
		{"ya corre", TaskRunInput{Task: "test", Result: own, Instance: "inst", Panes: []SessionPane{shell, taskPane}},
			TaskRunDecision{Action: TaskFocus, TabID: 3}},
		{"ya terminó", TaskRunInput{Task: "test", Result: own, Instance: "inst", Panes: []SessionPane{shell, exited, plugin}},
			TaskRunDecision{Action: TaskReplace, TabID: 3}},
		{"terminó, tab renombrado", TaskRunInput{Task: "test", Result: own, Instance: "inst", Panes: []SessionPane{renamed}},
			TaskRunDecision{Action: TaskReplace, TabID: 3}},
		{"tab con otro panel", TaskRunInput{Task: "test", Result: own, Instance: "inst",
			Panes: []SessionPane{exited, {ID: 8, TabID: 3, TabName: "tarea test"}}}, TaskRunDecision{Action: TaskTabInUse, TabID: 3}},
		{"sesión recreada", TaskRunInput{Task: "test", Result: own, Instance: "otra",
			Panes: []SessionPane{exited}}, TaskRunDecision{Action: TaskTabInUse, TabID: 3}},
		{"instancia desconocida", TaskRunInput{Task: "test", Result: own, Panes: []SessionPane{exited}},
			TaskRunDecision{Action: TaskTabInUse, TabID: 3}},
		{"tab a mano sin registro", TaskRunInput{Task: "test", Instance: "inst",
			Panes: []SessionPane{{ID: 4, TabID: 5, TabName: "tarea test"}}}, TaskRunDecision{Action: TaskTabInUse, TabID: 5}},
		{"panel cerrado, otra tarea con el nombre parecido", TaskRunInput{Task: "test", Result: own, Instance: "inst",
			Panes: []SessionPane{shell, {ID: 9, TabID: 6, TabName: "tarea test2"}}}, TaskRunDecision{Action: TaskOpen}},
	}
	for _, tc := range cases {
		if got := DecideTaskRun(tc.in); got != tc.want {
			t.Errorf("%s: %+v, esperaba %+v", tc.name, got, tc.want)
		}
	}
}

func TestParseSessionInstance(t *testing.T) {
	if got := ParseSessionInstance("abc123\n"); got != "abc123" {
		t.Errorf("una = %q", got)
	}
	if got := ParseSessionInstance("a\nb\n"); got != "" {
		t.Errorf("dos = %q", got)
	}
	if got := ParseSessionInstance(""); got != "" {
		t.Errorf("ninguna = %q", got)
	}
}
