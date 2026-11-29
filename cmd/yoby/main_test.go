package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestSecondSignalForcesExitHelper(t *testing.T) {
	if os.Getenv("YOBY_SIGNAL_HELPER") != "1" {
		return
	}
	ctx, stop := newSignalContext(context.Background())
	defer stop()

	fmt.Println("ready")
	<-ctx.Done()
	fmt.Println("cleaning")
	// Simula una limpieza colgada: una segunda señal debe terminar el proceso de inmediato.
	time.Sleep(10 * time.Second)
}

func TestSecondSignalForcesExit(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestSecondSignalForcesExitHelper$")
	cmd.Env = append(os.Environ(), "YOBY_SIGNAL_HELPER=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() || scanner.Text() != "ready" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("el proceso auxiliar no reportó ready (texto=%q, err=%v)", scanner.Text(), scanner.Err())
	}

	// Primera señal: cancela el contexto y dispara la limpieza.
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if !scanner.Scan() || scanner.Text() != "cleaning" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("el proceso auxiliar no entró en limpieza tras el primer SIGTERM (texto=%q)", scanner.Text())
	}

	// Dar un instante a que stop() restaure el manejador por defecto y enviar segunda señal.
	time.Sleep(50 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("esperaba terminación forzada por el segundo SIGTERM, pero salió con código 0")
		}
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok {
			if !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
				t.Fatalf("esperaba muerte por señal SIGTERM, obtuvo status=%v (err=%v)", ws, err)
			}
		}
	case <-time.After(1 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("el segundo SIGTERM fue ignorado; el proceso no terminó de inmediato")
	}
}
