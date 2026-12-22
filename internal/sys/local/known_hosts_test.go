package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// hostKey genera una clave y devuelve `<tipo> <clave>`.
func hostKey(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "k")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-C", "", "-f", file).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	pub, err := os.ReadFile(file + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(string(pub))[:2], " ")
}

func sshHome(t *testing.T, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(home, ".ssh", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestKnownHosts(t *testing.T) {
	ctx := context.Background()
	github, port, multi, second := hostKey(t), hostKey(t), hostKey(t), hostKey(t)

	t.Run("en claro, con puerto, con varios nombres y en known_hosts2", func(t *testing.T) {
		home := sshHome(t, map[string]string{
			"known_hosts": "# notas\n" +
				"github.com " + github + "\n" +
				"gitlab.com " + hostKey(t) + "\n" +
				"[git.cliente.com]:2222 " + port + "\n" +
				"multi.example,privado.example " + multi + " nota de ana\n" +
				"@cert-authority *.wild.example " + multi + " CA\n",
			"known_hosts2": "github.com " + second + "\n",
		})
		got, err := KnownHosts(ctx, home, []string{"github.com", "[git.cliente.com]:2222", "multi.example", "git.wild.example", "git.cliente.com", "falta.example"})
		if err != nil {
			t.Fatal(err)
		}
		want := []KnownHostMatch{
			{Pattern: "github.com", Lines: []string{"github.com " + github, "github.com " + second}},
			{Pattern: "[git.cliente.com]:2222", Lines: []string{"[git.cliente.com]:2222 " + port}},
			{Pattern: "multi.example", Lines: []string{"multi.example,privado.example " + multi + " nota de ana"}},
			{Pattern: "git.wild.example", Lines: []string{"@cert-authority *.wild.example " + multi + " CA"}},
			// El puerto 22 no es el 2222.
			{Pattern: "git.cliente.com"},
			{Pattern: "falta.example"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("resultado:\n%+v\nesperado:\n%+v", got, want)
		}
	})

	t.Run("entrada cifrada", func(t *testing.T) {
		home := sshHome(t, map[string]string{"known_hosts": "github.com " + github + "\ngitlab.com " + port + "\n"})
		file := filepath.Join(home, ".ssh", "known_hosts")
		if out, err := exec.Command("ssh-keygen", "-H", "-f", file).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		got, err := KnownHosts(ctx, home, []string{"github.com"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || len(got[0].Lines) != 1 || !strings.HasPrefix(got[0].Lines[0], "|1|") || !strings.HasSuffix(got[0].Lines[0], " "+github) {
			t.Errorf("resultado = %+v", got)
		}
	})

	t.Run("una línea inválida no esconde las demás", func(t *testing.T) {
		home := sshHome(t, map[string]string{"known_hosts": "esto no es una entrada\ngithub.com " + github + "\n"})
		got, err := KnownHosts(ctx, home, []string{"github.com", "falta.example"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got[0].Lines) != 1 || len(got[1].Lines) != 0 {
			t.Errorf("resultado = %+v", got)
		}
	})

	t.Run("sin archivos", func(t *testing.T) {
		got, err := KnownHosts(ctx, t.TempDir(), []string{"github.com"})
		if err != nil || !reflect.DeepEqual(got, []KnownHostMatch{{Pattern: "github.com"}}) {
			t.Errorf("resultado = %+v, %v", got, err)
		}
	})

	t.Run("un archivo que no se puede leer es un error", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root lee cualquier archivo")
		}
		home := sshHome(t, map[string]string{"known_hosts": "github.com " + github + "\n"})
		if err := os.Chmod(filepath.Join(home, ".ssh", "known_hosts"), 0); err != nil {
			t.Fatal(err)
		}
		if got, err := KnownHosts(ctx, home, []string{"github.com"}); err == nil {
			t.Errorf("debía fallar: %+v", got)
		}
	})
}
