package remote

import (
	"context"
	"errors"
	"io"
	"os/exec"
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
	f, err := StartForward(r, "-oProxyCommand=algo", "/tmp/yoby-1001/fwd/ab/agent.sock", "/run/user/1000/yoby/agents/cliente/agent.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := []string{"-N", "-a", "-o", "ControlPath=none", "-o", "StreamLocalBindUnlink=yes", "-o", "ExitOnForwardFailure=yes",
		"-R", "/tmp/yoby-1001/fwd/ab/agent.sock:/run/user/1000/yoby/agents/cliente/agent.sock", "--", "-oProxyCommand=algo"}
	if !slices.Equal(r.args, want) {
		t.Fatalf("argumentos:\n got  %q\n want %q", r.args, want)
	}
}

func TestForwardCloseKillsAndWaits(t *testing.T) {
	r := &scriptRunner{script: "sleep 30"}
	f, err := StartForward(r, "srv", "/r", "/l")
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
	f, err := StartForward(r, "srv", "/r", "/l")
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
