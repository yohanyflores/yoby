package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHHosts(t *testing.T) {
	home := t.TempDir()
	ssh := filepath.Join(home, ".ssh")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(ssh, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := sshHostsAt(home); len(got) != 0 || got == nil {
		t.Errorf("sin config = %#v", got)
	}

	write("config", "# Mis servidores\nHost vps-1 vps-2\n  HostName 10.0.0.1\nHost *\n  ServerAliveInterval 30\n"+
		"host=\"con-igual\"\nHost !negado *.lan otro?\nInclude conf.d/*.conf ~/extra/hosts\nHOST\tvps-1 # repetido\n"+
		"Include config\n")
	write("conf.d/a.conf", "Host incluido-a\nInclude anidado\n")
	write("conf.d/b.txt", "Host no-incluido\n")
	write("anidado", "Host anidado\n")
	if err := os.MkdirAll(filepath.Join(home, "extra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "extra", "hosts"), []byte("Host desde-home\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Un archivo que no se puede leer se salta.
	write("conf.d/z.conf", "Host ilegible\n")
	if err := os.Chmod(filepath.Join(ssh, "conf.d", "z.conf"), 0); err != nil {
		t.Fatal(err)
	}

	got := strings.Join(sshHostsAt(home), " ")
	want := "anidado con-igual desde-home incluido-a vps-1 vps-2"
	if os.Getuid() == 0 {
		want = "anidado con-igual desde-home ilegible incluido-a vps-1 vps-2"
	}
	if got != want {
		t.Errorf("hosts = %q, esperaba %q", got, want)
	}
}
