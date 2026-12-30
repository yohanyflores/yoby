package workspace

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

// declaredTunnels carga un catálogo con los túneles de content.
func declaredTunnels(t *testing.T, content string) catalog.Project {
	t.Helper()
	dir := t.TempDir()
	for name, data := range map[string]string{
		"yoby.toml":                 "format = 1\n",
		"projects/api/project.toml": "id = \"api\"\n",
		"projects/api/tunnels.toml": content,
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cat.Projects()[mustID(t, "api")]
}

func declaredTunnel(t *testing.T, name, fields string) catalog.Tunnel {
	t.Helper()
	tunnel, ok := declaredTunnels(t, "[tunnels."+name+"]\n"+fields).Tunnel(name)
	if !ok {
		t.Fatalf("no se cargó %s", name)
	}
	return tunnel
}

// tunnelWrapper corre el envoltorio como lo haría su panel, en su propio grupo.
type tunnelWrapper struct {
	dir string
	// port es el que tiene que escuchar.
	port string
	cmd  *exec.Cmd
	out  *strings.Builder
}

func startTunnelWrapper(t *testing.T, env []string, command ...string) *tunnelWrapper {
	t.Helper()
	return startTunnelWrapperOn(t, "1", env, command...)
}

func startTunnelWrapperOn(t *testing.T, port string, env []string, command ...string) *tunnelWrapper {
	t.Helper()
	w := &tunnelWrapper{dir: t.TempDir(), port: port, out: &strings.Builder{}}
	args := append([]string{"-c", TunnelWrapperScript, tunnelArg0, "inst1", "pedidos", "api-fix", filepath.Join(w.dir, "tunnels", "pedidos"), w.port, "db.interna:5432 por deploy@bastion:22", "production"}, command...)
	w.cmd = exec.Command("sh", args...)
	w.cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "ZELLIJ_SESSION_ID=inst1", "ZELLIJ_PANE_ID=7", "D=" + w.dir}, env...)
	w.cmd.Stdout, w.cmd.Stderr = w.out, w.out
	w.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	w.cmd.WaitDelay = 5 * time.Second
	if err := w.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.stop)
	return w
}

func (w *tunnelWrapper) stop() {
	_ = syscall.Kill(-w.cmd.Process.Pid, syscall.SIGHUP)
	// Con nohup, sh hereda SIGHUP ignorada y no puede atraparla.
	kill := time.AfterFunc(5*time.Second, func() { _ = syscall.Kill(-w.cmd.Process.Pid, syscall.SIGKILL) })
	defer kill.Stop()
	_ = w.cmd.Wait()
}

func (w *tunnelWrapper) record(t *testing.T) (TunnelRecord, bool) {
	t.Helper()
	out, err := exec.Command("sh", "-c", TunnelObserveScript, "sh", filepath.Join(w.dir, "tunnels")).CombinedOutput()
	if err != nil {
		t.Fatalf("TunnelObserveScript: %v\n%s", err, out)
	}
	records, tcp := ParseTunnelRecords(string(out))
	if !strings.Contains(tcp, "local_address") {
		t.Fatalf("sin las escuchas: %q", out)
	}
	r, ok := records["pedidos"]
	return r, ok
}

func (w *tunnelWrapper) waitRecord(t *testing.T, what string, ok func(TunnelRecord) bool) TunnelRecord {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		r, found := w.record(t)
		if found && ok(r) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: último registro = %+v", what, r)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func lines(t *testing.T, file string) []string {
	t.Helper()
	data, _ := os.ReadFile(file)
	return strings.Fields(string(data))
}

// Un comando que falla se repite, con sus argumentos tal cual; mientras corre
// y mientras espera, el registro lo dice.
func TestTunnelWrapperRetries(t *testing.T) {
	raro := `it's "raro" $(touch $D/no) ; *`
	w := startTunnelWrapper(t, nil, "sh", "-c", `printf '%s\n' "$1" > $D/arg; echo x >> $D/veces; [ $(wc -l < $D/veces) -ge 2 ] && exec sleep 300; exit 7`, "sh", raro)
	r := w.waitRecord(t, "espera", func(r TunnelRecord) bool { return !r.Running })
	if state, code := r.State(true); state != TunnelRetrying || code == nil || *code != 7 || !r.Alive || r.Session != "inst1" || r.Pane != "7" {
		t.Fatalf("esperando = %+v (%s)", r, state)
	}
	r = w.waitRecord(t, "segundo intento", func(r TunnelRecord) bool { return r.Running })
	if state, code := r.State(false); state != TunnelRetrying || *code != 7 {
		t.Errorf("segundo intento = %s", state)
	}
	if state, _ := r.State(true); state != TunnelOpen {
		t.Errorf("escuchando = %s", state)
	}
	if data, _ := os.ReadFile(filepath.Join(w.dir, "arg")); string(data) != raro+"\n" {
		t.Errorf("argumento = %q", data)
	}
	if _, err := os.Stat(filepath.Join(w.dir, "no")); err == nil {
		t.Error("un argumento se interpretó como shell")
	}
	w.stop()
	if !strings.Contains(w.out.String(), "pedidos se cortó (código 7). Vuelve a intentarlo en 1 s") || !strings.Contains(w.out.String(), "\033]2;◐ pedidos") || !strings.Contains(w.out.String(), " · reintentando (código 7) · 127.0.0.1:") {
		t.Errorf("el panel dice %q", w.out)
	}
	// Cerrado el panel, su proceso ya no vive.
	if r, _ := w.record(t); r.Alive {
		t.Errorf("sigue vivo: %+v", r)
	}
}

// El panel dice cuál es el túnel, adónde lleva y si es de producción, aunque su
// comando no escriba nada; y avisa cuando el puerto escucha, no antes.
func TestTunnelWrapperTellsWhatItIs(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	run := func(wait time.Duration) string {
		w := startTunnelWrapperOn(t, port, nil, "sleep", "300")
		w.waitRecord(t, "en marcha", func(r TunnelRecord) bool { return r.Running })
		time.Sleep(wait)
		w.stop()
		return w.out.String()
	}
	out := run(700 * time.Millisecond)
	for _, want := range []string{"pedidos", "túnel de api-fix", "PRODUCCIÓN", "127.0.0.1:" + port + " lleva a db.interna:5432 por deploy@bastion:22", "Conectando…",
		// El título del panel, que es lo que se ve de uno plegado.
		"\033]2;◐ pedidos · PRODUCCIÓN · conectando · 127.0.0.1:" + port + " → db.interna:5432 por deploy@bastion:22\a",
		"\033]2;● pedidos · PRODUCCIÓN · abierto · 127.0.0.1:" + port + " → db.interna:5432 por deploy@bastion:22\a", "127.0.0.1:" + port + " ya escucha"} {
		if !strings.Contains(out, want) {
			t.Errorf("al panel le falta %q: %q", want, out)
		}
	}
	_ = l.Close()
	if out := run(700 * time.Millisecond); !strings.Contains(out, "Conectando…") || strings.Contains(out, "ya escucha") {
		t.Errorf("sin escuchar, el panel dice %q", out)
	}
}

// La espera crece hasta 30 s y vuelve a 1 s después de una conexión de más de
// un minuto.
func TestTunnelWrapperWaits(t *testing.T) {
	bin := t.TempDir()
	for name, script := range map[string]string{
		// El reloj avanza lo que dura cada intento, según $D/dura.
		"date": `cat "$D/reloj" 2>/dev/null || echo 0`,
		// La espera de la escucha no cuenta.
		"sleep": `[ "$1" = 0.5 ] && exec tail -f /dev/null; echo "$1" >> "$D/esperas"; [ $(wc -l < "$D/esperas") -ge 9 ] && exec tail -f /dev/null; :`,
		"tunel": `echo x >> "$D/veces"; n=$(wc -l < "$D/veces"); d=1; [ $n -eq 8 ] && d=61; echo $(( $(cat "$D/reloj" 2>/dev/null || echo 0) + d )) > "$D/reloj"; exit 255`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := startTunnelWrapper(t, []string{"PATH=" + bin + ":" + os.Getenv("PATH")}, "tunel")
	deadline := time.Now().Add(20 * time.Second)
	for len(lines(t, filepath.Join(w.dir, "esperas"))) < 9 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := lines(t, filepath.Join(w.dir, "esperas")); !slices.Equal(got, []string{"1", "2", "4", "8", "16", "30", "30", "1", "2"}) {
		t.Fatalf("esperas = %v", got)
	}
}

// Ctrl+C corta el intento, no el túnel.
func TestTunnelWrapperInterrupt(t *testing.T) {
	w := startTunnelWrapper(t, nil, "sleep", "300")
	first := w.waitRecord(t, "primer intento", func(r TunnelRecord) bool { return r.Running })
	if state, _ := first.State(false); state != TunnelConnecting {
		t.Errorf("primer intento = %s", state)
	}
	w.waitRecord(t, "cuánto lleva", func(r TunnelRecord) bool { return r.Running && r.Trying >= time.Second })
	time.Sleep(100 * time.Millisecond)
	_ = syscall.Kill(-w.cmd.Process.Pid, syscall.SIGINT)
	r := w.waitRecord(t, "otro intento", func(r TunnelRecord) bool { return r.Code != nil && r.Running })
	if !r.Alive || r.PID != first.PID {
		t.Errorf("después de Ctrl+C = %+v", r)
	}
}

// «Panel de una sesión anterior»: en otra instancia no corre nada.
func TestTunnelWrapperOtherSession(t *testing.T) {
	for _, env := range []string{"ZELLIJ_SESSION_ID=inst2", "ZELLIJ_SESSION_ID="} {
		w := startTunnelWrapper(t, []string{env}, "sh", "-c", "touch $D/corrio")
		_ = w.cmd.Wait()
		if _, err := os.Stat(filepath.Join(w.dir, "corrio")); err == nil {
			t.Error("corrió el comando")
		}
		if !strings.Contains(w.out.String(), "yoby tunnel up api-fix pedidos") {
			t.Errorf("el panel dice %q", w.out)
		}
		if _, ok := w.record(t); ok {
			t.Error("anotó algo")
		}
	}
}

// Un comando que ignora el cierre del panel se termina igual; uno que ya no es
// el del registro no se toca.
func TestTunnelEndScript(t *testing.T) {
	w := startTunnelWrapper(t, nil, "sh", "-c", `trap '' HUP TERM; echo $$ > $D/pid; while :; do sleep 0.2; done`)
	r := w.waitRecord(t, "en marcha", func(r TunnelRecord) bool { return r.Running && len(lines(t, filepath.Join(w.dir, "pid"))) == 1 })
	child := lines(t, filepath.Join(w.dir, "pid"))[0]
	end := func(start string) {
		t.Helper()
		if out, err := exec.Command("sh", "-c", TunnelEndScript, "sh", r.PID, start).CombinedOutput(); err != nil {
			t.Fatalf("TunnelEndScript: %v\n%s", err, out)
		}
	}
	end("1")
	if _, err := os.Stat("/proc/" + child); err != nil {
		t.Fatal("terminó un proceso que no era el suyo")
	}
	_ = syscall.Kill(w.cmd.Process.Pid, syscall.SIGHUP)
	go func() { _ = w.cmd.Wait() }()
	end(r.Start)
	if data, err := os.ReadFile("/proc/" + child + "/stat"); err == nil && !strings.Contains(string(data), ") Z ") {
		t.Errorf("el comando sigue vivo: %s", data)
	}
}

func TestParseTunnelRecords(t *testing.T) {
	out := "@file abierto\nstart 10 555 inst 3\nrun 1000 -\n@alive 555 1004\n" +
		"@file pregunta\nstart 13 555 inst 5\nrun 1000 255\n@alive 555 1005\n" +
		"@file reusado\nstart 11 555 inst 4\nwait 1000 255\n@alive 556 1100\n" +
		"@file roto\nstart 11\n" +
		"@file sin-nota\nstart 12 555 inst 4\n@alive 555 1100\n" +
		"@tcp\n  sl  local_address\n"
	got, tcp := ParseTunnelRecords(out)
	code := 255
	want := map[string]TunnelRecord{
		"abierto":  {PID: "10", Start: "555", Session: "inst", Pane: "3", Alive: true, Running: true, Trying: 4 * time.Second},
		"pregunta": {PID: "13", Start: "555", Session: "inst", Pane: "5", Alive: true, Running: true, Code: &code, Trying: 5 * time.Second},
		"reusado":  {PID: "11", Start: "555", Session: "inst", Pane: "4", Code: &code},
	}
	if !reflect.DeepEqual(got, want) || tcp != "  sl  local_address\n" {
		t.Errorf("registros = %+v, %q", got, tcp)
	}
	// Solo un intento que corre hace rato y no escucha puede esperar una
	// respuesta; uno que espera para repetirse, no.
	for name, waiting := range map[string]bool{"abierto": false, "pregunta": true, "reusado": false} {
		if r := got[name]; r.Waiting(false) != waiting || r.Waiting(true) {
			t.Errorf("%s: Waiting = %v, %v", name, r.Waiting(false), r.Waiting(true))
		}
	}
	if (*TunnelRecord)(nil).Waiting(false) {
		t.Error("sin registro, espera")
	}
	if got, tcp := ParseTunnelRecords("@tcp\n"); len(got) != 0 || tcp != "" {
		t.Errorf("vacío = %v, %q", got, tcp)
	}
	if state, _ := (*TunnelRecord)(nil).State(true); state != TunnelConnecting {
		t.Errorf("sin registro = %s", state)
	}
}

func tunnelPane(id, tab int, instance, name string) SessionPane {
	return SessionPane{ID: id, TabID: tab, TabName: TunnelTab, Command: "sh -c " + TunnelWrapperScript + " " + tunnelArg0 + " " + instance + " " + name + " api-fix " + TunnelStateDir + "/" + name + " ssh -N"}
}

func TestPlanTunnelPane(t *testing.T) {
	ssh := declaredTunnel(t, "pedidos", "via = \"deploy@bastion:2222\"\nto = \"[::1]:5432\"\nport = 15432\n")
	script := declaredTunnel(t, "panel", "command = [\"bash\", \"a b.sh\"]\nport = 18080\n")
	actions := func(tunnel catalog.Tunnel, panes ...SessionPane) [][]string {
		var out [][]string
		for _, s := range PlanTunnelPane(TunnelUpInput{Workspace: mustID(t, "api-fix"), Tunnel: tunnel, Container: "cid", Dir: "/repo", Instance: "inst1", Panes: panes}).Steps {
			exec := s.(plan.ExecStep)
			if exec.Container != "cid" || !slices.Equal(exec.Args[:4], []string{"zellij", "--session", "api-fix", "action"}) {
				t.Fatalf("paso = %+v", exec)
			}
			out = append(out, exec.Args[4:])
		}
		return out
	}
	shell := SessionPane{ID: 1, TabName: "Tab #1"}
	wrapper := []string{"--", "sh", "-c", TunnelWrapperScript, "yoby-tunnel", "inst1", "pedidos", "api-fix", TunnelStateDir + "/pedidos",
		"15432", "[::1]:5432 por deploy@bastion:2222", "-", "ssh", "-F", "/etc/ssh/ssh_config.d/tunnel-pedidos.config", "-N", "-L", "127.0.0.1:15432:[::1]:5432", "--", "bastion"}
	if got := actions(ssh, shell); !reflect.DeepEqual(got, [][]string{append([]string{"new-tab", "--no-focus", "-n", "túneles", "-c", "/repo"}, wrapper...)}) {
		t.Errorf("el primero = %q", got)
	}
	// El segundo, en la misma pestaña; y se cierran el de otra sesión y el que
	// terminó.
	dead := tunnelPane(9, 4, "inst1", "viejo")
	dead.Exited = true
	got := actions(script, shell, tunnelPane(5, 4, "inst1", "pedidos"), tunnelPane(6, 4, "inst0", "panel"), dead)
	if len(got) != 3 || !slices.Equal(got[0][:9], []string{"new-pane", "--no-focus", "--stacked", "--tab-id", "4", "-n", "", "--cwd", "/repo"}) ||
		!slices.Equal(got[0][len(got[0])-2:], []string{"bash", "a b.sh"}) ||
		!slices.Equal(got[1], []string{"close-pane", "--pane-id", "6"}) || !slices.Equal(got[2], []string{"close-pane", "--pane-id", "9"}) {
		t.Errorf("el segundo = %q", got)
	}
	// Una pestaña con ese nombre que solo tiene los de antes se aprovecha: el
	// nuevo se abre antes de cerrarlos.
	if got := actions(script, tunnelPane(6, 4, "inst0", "panel")); got[0][0] != "new-pane" || got[1][0] != "close-pane" {
		t.Errorf("restaurada = %q", got)
	}
}

func TestTunnelPanes(t *testing.T) {
	plugin := tunnelPane(1, 1, "inst1", "plugin")
	plugin.IsPlugin = true
	panes := []SessionPane{{ID: 2, Command: "bash"}, {ID: 6, Command: "nvim yoby-tunnel a b c d"}, plugin, tunnelPane(3, 1, "inst1", "a"), tunnelPane(4, 1, "inst1", "a"), tunnelPane(5, 1, "inst0", "b")}
	live, stale := TunnelPanes(panes, "inst1")
	if len(live) != 1 || live["a"].ID != 3 || len(stale) != 2 {
		t.Errorf("vivos = %+v, sobran = %+v", live, stale)
	}
	if live, stale := TunnelPanes(panes, ""); len(live)+len(stale) != 0 {
		t.Error("sin instancia no se sabe de quién es cada uno")
	}
}

func TestOpenTunnels(t *testing.T) {
	boot, before := ContainerBoot{"c1", "t1"}, ContainerBoot{"c1", "t0"}
	open := OpenTunnels{"a": {ContainerBoot: boot, Production: true, Port: 1}, "b": {ContainerBoot: boot}, "viejo": {ContainerBoot: before}}
	p := PlanOpenTunnels("/r", mustID(t, "api-fix"), open)
	step := p.Steps[0].(plan.AnchoredWriteStep)
	if step.Rel != "workspaces/api-fix/.yoby/tunnels.json" {
		t.Errorf("ruta = %s", step.Rel)
	}
	read, err := ParseOpenTunnels(step.Data)
	if err != nil || !reflect.DeepEqual(read, open) {
		t.Errorf("leído = %+v, %v", read, err)
	}
	left, changed := open.Prune(boot, map[string]TunnelPane{"b": {}})
	if !changed || len(left) != 2 || len(open) != 3 || len(left.At(boot)) != 1 {
		t.Errorf("queda = %+v", left)
	}
	for _, empty := range []string{"", "{}"} {
		if got, err := ParseOpenTunnels([]byte(empty)); err != nil || got == nil || len(got) != 0 {
			t.Errorf("%q = %v, %v", empty, got, err)
		}
	}
	if _, err := ParseOpenTunnels([]byte("{")); err == nil {
		t.Error("aceptó un registro roto")
	}
	var fields map[string]map[string]map[string]any
	_ = json.Unmarshal(step.Data, &fields)
	if a := fields["tunnels"]["a"]; a["container"] != "c1" || a["started_at"] != "t1" || a["production"] != true {
		t.Errorf("formato = %s", step.Data)
	}
}

func TestPlanTunnelDown(t *testing.T) {
	ws := mustID(t, "api-fix")
	pane := TunnelPane{SessionPane: SessionPane{ID: 5}}
	p := PlanTunnelDown(ws, false, "cid", &pane, &TunnelRecord{PID: "10", Start: "555", Alive: true})
	if len(p.Steps) != 2 || !slices.Equal(p.Steps[0].(plan.ExecStep).Args[4:], []string{"close-pane", "--pane-id", "5"}) ||
		!slices.Equal(p.Steps[1].(plan.ExecStep).Args[3:], []string{"sh", "10", "555"}) {
		t.Errorf("cerrar = %+v", p)
	}
	if p := PlanTunnelDown(ws, false, "cid", nil, &TunnelRecord{PID: "10"}); len(p.Steps) != 0 {
		t.Errorf("sin nada = %+v", p)
	}
	if p := PlanTunnelFocus(ws, false, "cid", TunnelPane{SessionPane: SessionPane{ID: 5, TabID: 2}}); fmt.Sprint(p.Steps[0].(plan.ExecStep).Args[4:], p.Steps[1].(plan.ExecStep).Args[4:]) != "[go-to-tab-by-id 2] [focus-pane-id 5]" {
		t.Errorf("enfocar = %+v", p)
	}
}

// Un túnel directo no usa ssh ni llaves, y solo escucha en 127.0.0.1.
func TestTunnelCommandDirect(t *testing.T) {
	direct := declaredTunnel(t, "local", "to = \"postgres:5432\"\nport = 15432\n")
	if got := TunnelCommand(direct); !slices.Equal(got, []string{"socat", "TCP-LISTEN:15432,bind=127.0.0.1,fork,reuseaddr", "TCP:postgres:5432"}) {
		t.Errorf("comando = %q", got)
	}
	v6 := declaredTunnel(t, "local", "to = \"[2001:db8::1]:80\"\nport = 1080\n")
	if got := TunnelCommand(v6)[2]; got != "TCP:[2001:db8::1]:80" {
		t.Errorf("v6 = %q", got)
	}
	if _, ok := TunnelHostPattern(direct); ok {
		t.Error("tiene un bastión")
	}
	if p := PlanTunnelSSH("/raiz", mustID(t, "api-fix"), direct, KnownHostMatch{}); len(p.Steps) != 0 {
		t.Errorf("escribe %+v", p.Steps)
	}
}
