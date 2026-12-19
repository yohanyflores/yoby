package remote

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestAttachArgs(t *testing.T) {
	args, err := AttachArgs("srv", "/home/u/.cache/yoby/bin/yoby-ab", "__target-attach", "eyJr")
	if err != nil {
		t.Fatal(err)
	}
	cmd, _ := RemoteCommand(serverScript, "/home/u/.cache/yoby/bin/yoby-ab", "__target-attach", "eyJr")
	want := []string{"-t", "-a", "-o", "ControlPath=none", "--", "srv", cmd}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %q\nwant %q", args, want)
	}
	if _, err := AttachArgs("srv", "/con'comilla", "__target-attach", "x"); err == nil {
		t.Error("una ruta que no es literal entre comillas simples debía rechazarse")
	}
}

// fakeAttachSSH deja en el PATH (aislado: solo esta carpeta) un ssh que anota sus
// argumentos y sale con code.
func fakeAttachSSH(t *testing.T, code string) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + log + "\nexit " + code + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return log
}

func TestAttach(t *testing.T) {
	t.Run("éxito con los argumentos exactos", func(t *testing.T) {
		log := fakeAttachSSH(t, "0")
		if err := Attach("srv", []string{"-t", "--", "srv", "sh -c 'x' sh 'a b'"}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(log)
		if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); !reflect.DeepEqual(got, []string{"-t", "--", "srv", "sh -c 'x' sh 'a b'"}) {
			t.Errorf("argumentos = %q", got)
		}
	})
	t.Run("255 es de SSH", func(t *testing.T) {
		fakeAttachSSH(t, "255")
		err := Attach("srv", []string{"--", "srv", "x"})
		if !errors.Is(err, ErrSSHFailed) || !strings.Contains(err.Error(), "srv") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("otro código vuelve", func(t *testing.T) {
		fakeAttachSSH(t, "2")
		err := Attach("srv", []string{"--", "srv", "x"})
		var ae *AttachExitError
		if !errors.As(err, &ae) || ae.Code != 2 || errors.Is(err, ErrSSHFailed) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("ssh que no arranca", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if err := Attach("srv", []string{"--", "srv", "x"}); !errors.Is(err, ErrSSHFailed) {
			t.Fatalf("err = %v", err)
		}
	})
}

// La línea remota del attach, ejecutada por una shell real: los argumentos
// llegan intactos a la copia, y un 255 de la copia sale como 1 para no
// confundirse con un 255 de SSH.
func TestAttachRemoteCommandInShell(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	copyPath := filepath.Join(dir, "yoby copia")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + out + "\nexit \"$CODIGO\"\n"
	if err := os.WriteFile(copyPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ code, want int }{{0, 0}, {2, 2}, {255, 1}} {
		args, err := AttachArgs("srv", copyPath, "__target-attach", "eyJr-_x")
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", args[len(args)-1])
		cmd.Env = append(os.Environ(), "CODIGO="+strconv.Itoa(tc.code))
		err = cmd.Run()
		got := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			got = exitErr.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("la copia salió con %d y la línea con %d, esperaba %d", tc.code, got, tc.want)
		}
		data, _ := os.ReadFile(out)
		if string(data) != "__target-attach\neyJr-_x\n" {
			t.Errorf("argumentos = %q", data)
		}
	}
}
