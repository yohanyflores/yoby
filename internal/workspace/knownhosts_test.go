package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

func reposWithURLs(t *testing.T, urls ...string) []catalog.Repository {
	t.Helper()
	dir := t.TempDir()
	body := "id = \"api\"\n"
	for i, u := range urls {
		body += "\n[[repositories]]\nname = \"r" + string(rune('a'+i)) + "\"\nurl = \"" + u + "\"\n"
	}
	for rel, content := range map[string]string{"yoby.toml": "format = 1\n", "projects/api/project.toml": body} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := catalog.ParseID("api")
	return cat.Projects()[id].Repositories()
}

func TestSSHHostPattern(t *testing.T) {
	for raw, want := range map[string]string{
		"git@github.com:org/api.git":                 "github.com",
		"github.com:org/api.git":                     "github.com",
		"git@GitHub.com:org/api.git":                 "github.com",
		"ssh://git@git.cliente.com/org/api.git":      "git.cliente.com",
		"ssh://git@git.cliente.com:22/org/api.git":   "git.cliente.com",
		"ssh://git@git.cliente.com:2222/api.git":     "[git.cliente.com]:2222",
		"git+ssh://git@github.com/org/api.git":       "github.com",
		"ssh://git@[::1]:2222/api.git":               "[::1]:2222",
		"git@[::1]:api.git":                          "::1",
		"[git@git.cliente.com:2222]:api.git":         "[git.cliente.com]:2222",
		"git@10.0.0.4:api.git":                       "10.0.0.4",
		"https://github.com/org/api.git":             "",
		"http://git@github.com:8080/org/api.git":     "",
		"/srv/git/api.git":                           "",
		"../api.git":                                 "",
		"./a:b/api.git":                              "",
		"file:///srv/git/api.git":                    "",
		"git@*.com:org/api.git":                      "",
		"git@github.com,privado.example:org/api.git": "",
		"-oProxyCommand=x:org/api.git":               "",
	} {
		got, ok := sshHostPattern(raw)
		if got != want || ok != (want != "") {
			t.Errorf("%s = %q, %v; esperaba %q", raw, got, ok, want)
		}
	}
}

func TestSSHHostPatterns(t *testing.T) {
	repos := reposWithURLs(t, "git@github.com:org/a.git", "https://gitlab.com/org/b.git", "ssh://git@git.cliente.com:2222/c.git", "ssh://git@github.com/org/d.git", "/srv/e.git")
	if got := SSHHostPatterns(repos); !slices.Equal(got, []string{"github.com", "[git.cliente.com]:2222"}) {
		t.Errorf("servidores = %q", got)
	}
	if got := SSHHostPatterns(reposWithURLs(t, "https://github.com/org/a.git", "/srv/b.git")); len(got) != 0 {
		t.Errorf("sin repositorios SSH = %q", got)
	}
}

// Spec workspaces, «Forma de las claves copiadas».
func TestRenderKnownHosts(t *testing.T) {
	const key = "AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	content, missing := RenderKnownHosts([]KnownHostMatch{
		{Pattern: "github.com", Lines: []string{
			"# Host github.com found: line 3",
			"github.com,privado.example ssh-ed25519 " + key + " nota de ana",
			"@cert-authority *.com ssh-ed25519 " + key + " CA",
			"@revoked github.com ssh-rsa AAAAB3",
			"|1|c2FsdA==|aGFzaA== ecdsa-sha2-nistp256 AAAAE2",
			// La misma clave, de known_hosts2.
			"github.com ssh-ed25519 " + key,
			"@desconocido github.com ssh-ed25519 " + key,
			"github.com ssh-ed25519",
			"",
		}},
		{Pattern: "[git.cliente.com]:2222", Lines: []string{"[git.cliente.com]:2222,[10.0.0.4]:2222 ssh-ed25519 " + key}},
		{Pattern: "falta.example"},
	})
	want := strings.Join([]string{
		"github.com ssh-ed25519 " + key,
		"@cert-authority github.com ssh-ed25519 " + key,
		"@revoked github.com ssh-rsa AAAAB3",
		"github.com ecdsa-sha2-nistp256 AAAAE2",
		"[git.cliente.com]:2222 ssh-ed25519 " + key,
	}, "\n") + "\n"
	if content != want {
		t.Errorf("known_hosts:\n%s\nesperado:\n%s", content, want)
	}
	if !slices.Equal(missing, []string{"falta.example"}) {
		t.Errorf("faltan = %q", missing)
	}
	if content, missing := RenderKnownHosts(nil); content != "" || missing != nil {
		t.Errorf("sin servidores = %q, %q", content, missing)
	}
}

// ssh acepta yoby.conf y toma de ahí el known_hosts.
func TestRenderSSHConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), SSHConfigFile)
	if err := os.WriteFile(file, []byte(RenderSSHConfig()), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ssh", "-F", file, "-G", "github.com").CombinedOutput()
	if err != nil {
		t.Fatalf("ssh -G: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "globalknownhostsfile /etc/ssh/ssh_config.d/known_hosts\n") {
		t.Errorf("ssh -G no usa el known_hosts generado:\n%s", out)
	}
}

// «Llave y servidor de un túnel»: con el bastión conocido, solo sus claves
// valen; si falta, ssh pregunta y la recuerda en el contenedor (ADR-0050).
func TestPlanTunnelSSH(t *testing.T) {
	files := func(tunnel catalog.Tunnel, lines ...string) (config, keys string) {
		pattern, _ := TunnelHostPattern(tunnel)
		p := PlanTunnelSSH("/r", mustID(t, "api-fix"), tunnel, KnownHostMatch{Pattern: pattern, Lines: lines})
		if len(p.Steps) != 2 {
			t.Fatalf("pasos = %+v", p.Steps)
		}
		for _, s := range p.Steps {
			w := s.(plan.AnchoredWriteStep)
			if strings.HasSuffix(w.Rel, ".conf") || !strings.HasPrefix(w.Rel, "workspaces/api-fix/ssh/tunnel-pedidos.") {
				t.Errorf("ruta = %s", w.Rel)
			}
			if strings.HasSuffix(w.Rel, ".config") {
				config = string(w.Data)
			} else {
				keys = string(w.Data)
			}
		}
		return config, keys
	}
	known := declaredTunnel(t, "pedidos", "via = \"deploy@Bastion.example.com:2222\"\nto = \"db:5432\"\nport = 15432\n")
	if p, _ := TunnelHostPattern(known); p != "[bastion.example.com]:2222" {
		t.Errorf("patrón = %s", p)
	}
	// Dos claves discordantes: valen las dos que tiene el target, y ninguna
	// otra, ni otros nombres de sus líneas.
	config, keys := files(known, "[bastion.example.com]:2222,otro ssh-ed25519 AAAA uno", "[bastion.example.com]:2222 ssh-ed25519 BBBB", "# comentario")
	if keys != "[bastion.example.com]:2222 ssh-ed25519 AAAA\n[bastion.example.com]:2222 ssh-ed25519 BBBB\n" {
		t.Errorf("claves = %q", keys)
	}
	unknownConfig, keys := files(known)
	if keys != "" {
		t.Errorf("sin claves = %q", keys)
	}
	if _, ok := TunnelHostPattern(declaredTunnel(t, "panel", "command = [\"x\"]\nport = 1\n")); ok {
		t.Error("un comando propio no tiene bastión")
	}

	dir := t.TempDir()
	parsed := func(content string) string {
		t.Helper()
		file := filepath.Join(dir, "config")
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("ssh", "-F", file, "-G", "--", "Bastion.example.com").CombinedOutput()
		if err != nil {
			t.Fatalf("ssh -G: %v\n%s", err, out)
		}
		return "\n" + string(out)
	}
	both := []string{"hostname bastion.example.com", "user deploy", "port 2222", "identityfile none", "identityagent /run/yoby/agent/agent.sock",
		"controlmaster false", "passwordauthentication no", "preferredauthentications publickey,keyboard-interactive", "exitonforwardfailure yes",
		"connecttimeout 15", "serveraliveinterval 15", "serveralivecountmax 2", "globalknownhostsfile /dev/null", "forwardagent no"}
	for name, c := range map[string]struct {
		config string
		want   []string
	}{
		"conocido":    {config, []string{"stricthostkeychecking true", "userknownhostsfile /etc/ssh/ssh_config.d/tunnel-pedidos.known_hosts"}},
		"desconocido": {unknownConfig, []string{"stricthostkeychecking ask", "userknownhostsfile /home/yoby/.ssh/known_hosts"}},
	} {
		out := parsed(c.config)
		for _, want := range append(c.want, both...) {
			if !strings.Contains(out, "\n"+want+"\n") {
				t.Errorf("%s: falta %q en\n%s", name, want, out)
			}
		}
		if strings.Contains(out, "\ncontrolpath ") {
			t.Errorf("%s: usa una conexión maestra", name)
		}
	}
	v6 := declaredTunnel(t, "pedidos", "via = \"[fd00::1]:22\"\nto = \"db:5432\"\nport = 15432\n")
	if p, _ := TunnelHostPattern(v6); p != "fd00::1" {
		t.Errorf("IPv6 = %s", p)
	}
}
