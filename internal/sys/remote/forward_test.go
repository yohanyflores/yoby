package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// scriptRunner ejecuta como ssh un script de sh fijo y recuerda sus
// argumentos y su proceso.
type scriptRunner struct {
	script string
	args   []string
	cmd    *exec.Cmd
}

func (r *scriptRunner) Run(context.Context, []string, io.Reader) (Result, error) {
	return Result{}, errors.New("no se usa")
}

func (r *scriptRunner) Start(ctx context.Context, args []string) (Proc, error) {
	r.args = args
	r.cmd = exec.Command("sh", "-c", r.script)
	return StartProc(r.cmd)
}

func waitDone(t *testing.T, f *Forward) {
	t.Helper()
	select {
	case <-f.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("el reenvío no terminó")
	}
}

func TestForwardArgs(t *testing.T) {
	r := &scriptRunner{script: "sleep 30"}
	f, err := StartForward(r, "-oProxyCommand=algo", "/tmp/yoby-1001/fwd/ab/agent.sock", "/run/user/1000/yoby/agents/cliente/agent.sock", false)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := []string{"-N", "-a", "-o", "ControlPath=none", "-o", "StreamLocalBindUnlink=yes", "-o", "ExitOnForwardFailure=yes",
		"-R", "/tmp/yoby-1001/fwd/ab/agent.sock:/run/user/1000/yoby/agents/cliente/agent.sock", "--", "-oProxyCommand=algo"}
	if !slices.Equal(r.args, want) {
		t.Fatalf("argumentos:\n got  %q\n want %q", r.args, want)
	}
	// Sin preguntas (ADR-0038): lo mismo, con BatchMode antes del destino.
	batch := []string{"-N", "-a", "-o", "ControlPath=none", "-o", "StreamLocalBindUnlink=yes", "-o", "ExitOnForwardFailure=yes",
		"-o", "BatchMode=yes", "-R", "/r:/l", "--", "srv"}
	if got := ForwardArgs("srv", "/r", "/l", true); !slices.Equal(got, batch) {
		t.Errorf("con la marca:\n got  %q\n want %q", got, batch)
	}
}

func TestForwardCloseKillsAndWaits(t *testing.T) {
	r := &scriptRunner{script: "sleep 30"}
	f, err := StartForward(r, "srv", "/r", "/l", false)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.Done():
		t.Fatal("el reenvío terminó solo")
	case <-time.After(50 * time.Millisecond):
	}
	f.Close()
	waitDone(t, f)
	if err := f.Failure(); err != nil {
		t.Errorf("un cierre intencional no es una falla: %v", err)
	}
	if err := syscall.Kill(r.cmd.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("no debía quedar el proceso: %v", err)
	}
	f.Close() // cerrar dos veces no se bloquea
}

func TestForwardRejected(t *testing.T) {
	r := &scriptRunner{script: "echo 'Error: remote port forwarding failed for listen path /r' >&2; exit 255"}
	f, err := StartForward(r, "srv", "/r", "/l", false)
	if err != nil {
		t.Fatal(err)
	}
	waitDone(t, f)
	failure := f.Failure()
	var re *Error
	if !errors.As(failure, &re) || !errors.Is(failure, ErrSSHFailed) {
		t.Fatalf("Failure = %#v", failure)
	}
	if !strings.Contains(failure.Error(), "código 255") || !strings.Contains(failure.Error(), "remote port forwarding failed") {
		t.Errorf("la falla debía traer el código y el diagnóstico: %v", failure)
	}
	f.Close()
}

// publicationRunner hace de ssh con el servidor de prueba detrás: saluda y después
// corre after, un fragmento de sh.
func publicationRunner(t *testing.T, after string) *scriptRunner {
	t.Helper()
	hello, err := json.Marshal(Hello{Protocol: ProtocolVersion, Fingerprint: "ab12"})
	if err != nil {
		t.Fatal(err)
	}
	var frame bytes.Buffer
	frame.WriteString(Marker)
	if err := WriteFrame(&frame, json.RawMessage(hello)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "saludo")
	if err := os.WriteFile(file, frame.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return &scriptRunner{script: "cat " + file + "; " + after}
}

func publicationOptions(r Runner) PublicationOptions {
	return PublicationOptions{
		Alias: "-oProxyCommand=algo", CopyPath: "/home/u/.cache/yoby/bin/yoby-ab12", Fingerprint: "ab12", Subcommand: "__target-serve",
		LocalSocket: "/run/user/1000/yoby/agents/cliente/agent-local.sock", RemoteSocket: "/srv/y/user/ssh-agents/cliente/agent-1a2b3c.sock",
		Runner: r,
	}
}

// ADR-0035, «Reenvío en remoto»: los argumentos exactos de la conexión de una
// ventana, y su cierre.
func TestPublicationArgsAndClose(t *testing.T) {
	r := publicationRunner(t, "cat >/dev/null")
	o := publicationOptions(r)
	p, err := ConnectPublication(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	cmd, _ := RemoteCommand(serverScript, o.CopyPath, o.Subcommand)
	want := []string{"-a", "-T", "-o", "ControlPath=none", "-o", "BatchMode=yes", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"-o", "ExitOnForwardFailure=yes", "-R", o.RemoteSocket + ":" + o.LocalSocket, "--", o.Alias, cmd}
	if !slices.Equal(r.args, want) {
		t.Fatalf("argumentos:\n got  %q\n want %q", r.args, want)
	}
	select {
	case <-p.Done():
		t.Fatal("la conexión terminó sola")
	case <-time.After(50 * time.Millisecond):
	}
	start := time.Now()
	p.Close()
	if d := time.Since(start); d > time.Second {
		t.Errorf("un ssh que sale con la entrada cerrada no espera: %v", d)
	}
	requireDone(t, p)
	p.Close() // cerrar dos veces no se bloquea
}

func requireDone(t *testing.T, p *Publication) {
	t.Helper()
	select {
	case <-p.Done():
	case <-time.After(time.Second):
		t.Fatal("la conexión debía haber terminado")
	}
}

func TestPublicationCutIsReported(t *testing.T) {
	p, err := ConnectPublication(context.Background(), publicationOptions(publicationRunner(t, "echo 'Connection reset by peer' >&2; exit 255")))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("un ssh que termina debía informarse")
	}
	if !strings.Contains(p.Diagnostic(), "Connection reset") {
		t.Errorf("diagnóstico = %q", p.Diagnostic())
	}
	p.Close()
}

// Cierre acotado: 5 s en total desde que empieza, también si ssh no sale con
// la entrada cerrada ni con SIGTERM.
func TestPublicationCloseBudget(t *testing.T) {
	r := publicationRunner(t, "trap '' TERM; while :; do sleep 0.05; done")
	p, err := ConnectPublication(context.Background(), publicationOptions(r))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	p.Close()
	if d := time.Since(start); d >= publicationCloseBudget {
		t.Errorf("el cierre tardó %v", d)
	}
	requireDone(t, p)
	if err := syscall.Kill(r.cmd.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("no debía quedar el proceso: %v", err)
	}
}

func TestPublicationRejectedAndCancelled(t *testing.T) {
	r := &scriptRunner{script: "echo 'Error: remote port forwarding failed for listen path /r' >&2; exit 255"}
	if _, err := ConnectPublication(context.Background(), publicationOptions(r)); !errors.Is(err, ErrSSHFailed) || !strings.Contains(err.Error(), "remote port forwarding failed") {
		t.Errorf("reenvío rechazado = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r = &scriptRunner{script: "exec sleep 30"}
	if _, err := ConnectPublication(ctx, publicationOptions(r)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("sin saludo a tiempo = %v", err)
	}
	// Después del saludo, el contexto del arranque ya no la termina.
	ctx, cancel = context.WithCancel(context.Background())
	p, err := ConnectPublication(ctx, publicationOptions(publicationRunner(t, "cat >/dev/null")))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-p.Done():
		t.Error("cancelar el arranque no debía cortar una conexión ya hecha")
	case <-time.After(100 * time.Millisecond):
	}
	p.Close()
}

// El ssh de una ventana no recibe el SIGHUP de su terminal ni sobrevive a yoby.
func TestWindowRunnerProcess(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\nexec cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	proc, err := WindowRunner{}.Start(context.Background(), []string{"srv"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := proc.(*execProc).cmd
	if sid, err := getsid(cmd.Process.Pid); err != nil || sid != cmd.Process.Pid {
		t.Errorf("debía tener su propia sesión: %d, %v", sid, err)
	}
	if cmd.SysProcAttr.Pdeathsig != syscall.SIGTERM {
		t.Errorf("Pdeathsig = %v", cmd.SysProcAttr.Pdeathsig)
	}
	_ = proc.Stdin().Close()
	if _, err := proc.Wait(); err != nil {
		t.Error(err)
	}
}

func getsid(pid int) (int, error) {
	sid, _, errno := syscall.Syscall(syscall.SYS_GETSID, uintptr(pid), 0, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(sid), nil
}
