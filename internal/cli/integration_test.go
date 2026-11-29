package cli_test

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

func TestIntegrationSSHIsolation(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}

	sshdBin := findSSHDBinary()
	if sshdBin == "" {
		t.Skip("test de integración omitido: no se encontró el binario sshd en el sistema")
	}

	curUser, err := user.Current()
	if err != nil {
		t.Fatalf("user.Current: %v", err)
	}

	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "yoby")

	modRoot := findModuleRoot(t)
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/yoby")
	buildCmd.Dir = modRoot
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("falló la compilación del binario yoby: %v\n%s", err, out)
	}

	testscript.Run(t, testscript.Params{
		Dir: "testdata/integration",
		Setup: func(env *testscript.Env) error {
			xdgDir := filepath.Join(env.WorkDir, "xdg")
			homeDir := filepath.Join(env.WorkDir, "home")
			sshDir := filepath.Join(homeDir, ".ssh")
			sshdDir := filepath.Join(env.WorkDir, "sshd")
			for _, d := range []string{xdgDir, sshDir, sshdDir} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					return err
				}
			}

			shortBase, err := os.MkdirTemp("", "yb-int-*")
			if err != nil {
				return err
			}
			env.Defer(func() { _ = os.RemoveAll(shortBase) })
			shortRoot := filepath.Join(shortBase, "r")

			// Generar host key para sshd.
			hostKeyPath := filepath.Join(sshdDir, "ssh_host_ed25519_key")
			if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-f", hostKeyPath).CombinedOutput(); err != nil {
				return fmt.Errorf("ssh-keygen host key: %w\n%s", err, out)
			}
			hostPubBytes, err := os.ReadFile(hostKeyPath + ".pub")
			if err != nil {
				return err
			}
			hostPubFields := strings.Fields(string(hostPubBytes))
			if len(hostPubFields) < 2 {
				return fmt.Errorf("formato inesperado de host key pública: %q", string(hostPubBytes))
			}

			authKeysPath := filepath.Join(sshdDir, "authorized_keys")
			if err := os.WriteFile(authKeysPath, nil, 0o600); err != nil {
				return err
			}

			// Reservar puerto libre en 127.0.0.1.
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return err
			}
			port := ln.Addr().(*net.TCPAddr).Port
			_ = ln.Close()

			sshdCfgPath := filepath.Join(sshdDir, "sshd_config")
			sshdCfg := fmt.Sprintf(
				"Port %d\n"+
					"ListenAddress 127.0.0.1\n"+
					"HostKey %s\n"+
					"PidFile %s\n"+
					"AuthorizedKeysFile %s\n"+
					"PubkeyAuthentication yes\n"+
					"PasswordAuthentication no\n"+
					"KbdInteractiveAuthentication no\n"+
					"UsePAM no\n"+
					"StrictModes no\n"+
					"AllowUsers %s\n"+
					"LogLevel ERROR\n",
				port,
				hostKeyPath,
				filepath.Join(sshdDir, "sshd.pid"),
				authKeysPath,
				curUser.Username,
			)
			if err := os.WriteFile(sshdCfgPath, []byte(sshdCfg), 0o600); err != nil {
				return err
			}

			// Iniciar sshd sin privilegios en primer plano.
			var sshdErr bytes.Buffer
			sshdCmd := exec.Command(sshdBin, "-D", "-e", "-f", sshdCfgPath)
			sshdCmd.Stderr = &sshdErr
			if err := sshdCmd.Start(); err != nil {
				return fmt.Errorf("no se pudo iniciar sshd: %w", err)
			}
			env.Defer(func() {
				if sshdCmd.Process != nil {
					_ = sshdCmd.Process.Kill()
				}
				_ = sshdCmd.Wait()
			})

			addr := fmt.Sprintf("127.0.0.1:%d", port)
			deadline := time.Now().Add(3 * time.Second)
			ready := false
			for time.Now().Before(deadline) {
				conn, dialErr := net.DialTimeout("tcp", addr, 100*time.Millisecond)
				if dialErr == nil {
					_ = conn.Close()
					ready = true
					break
				}
				time.Sleep(30 * time.Millisecond)
			}
			if !ready {
				return fmt.Errorf("sshd no abrió %s a tiempo: %s", addr, strings.TrimSpace(sshdErr.String()))
			}

			// Preparar llave personal en ~/.ssh/id_ed25519, ~/.ssh/config apuntando a ella
			// y un agente personal cargado con ella en SSH_AUTH_SOCK para verificar aislamiento real.
			personalKey := filepath.Join(sshDir, "id_ed25519")
			if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-C", "personal", "-f", personalKey).CombinedOutput(); err != nil {
				return fmt.Errorf("ssh-keygen personal: %w\n%s", err, out)
			}
			userSSHCfg := fmt.Sprintf("Host *\n  IdentityFile %s\n", personalKey)
			if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(userSSHCfg), 0o600); err != nil {
				return err
			}

			personalAgentSock := filepath.Join(shortBase, "personal-agent.sock")
			agentOut, err := exec.Command("ssh-agent", "-s", "-a", personalAgentSock, "-t", "300").CombinedOutput()
			if err != nil {
				return fmt.Errorf("ssh-agent personal: %w\n%s", err, agentOut)
			}
			if pid := extractAgentPID(string(agentOut)); pid > 0 {
				env.Defer(func() {
					killCmd := exec.Command("ssh-agent", "-k")
					killCmd.Env = append(os.Environ(), "SSH_AGENT_PID="+strconv.Itoa(pid))
					_ = killCmd.Run()
				})
			}
			addPersonal := exec.Command("ssh-add", personalKey)
			addPersonal.Env = append(os.Environ(), "SSH_AUTH_SOCK="+personalAgentSock, "SSH_ASKPASS_REQUIRE=never")
			if out, err := addPersonal.CombinedOutput(); err != nil {
				return fmt.Errorf("ssh-add personal: %w\n%s", err, out)
			}

			knownHostLine := fmt.Sprintf("[127.0.0.1]:%d %s %s\n", port, hostPubFields[0], hostPubFields[1])
			knownHostFixture := filepath.Join(sshdDir, "known_hosts.fixture")
			if err := os.WriteFile(knownHostFixture, []byte(knownHostLine), 0o600); err != nil {
				return err
			}

			gitCfgPath := filepath.Join(env.WorkDir, "gitconfig")
			gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
			if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
				return err
			}

			filtered := make([]string, 0, len(env.Vars)+12)
			for _, kv := range env.Vars {
				k, _, _ := strings.Cut(kv, "=")
				switch k {
				case "GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL",
					"XDG_CONFIG_HOME", "HOME", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "PATH", "SSH_AUTH_SOCK":
					continue
				default:
					filtered = append(filtered, kv)
				}
			}

			pathVal := binDir
			if hostPath := os.Getenv("PATH"); hostPath != "" {
				pathVal = binDir + string(os.PathListSeparator) + hostPath
			}

			filtered = append(filtered,
				"PATH="+pathVal,
				"HOME="+homeDir,
				"XDG_CONFIG_HOME="+xdgDir,
				"GIT_CONFIG_GLOBAL="+gitCfgPath,
				"GIT_CONFIG_NOSYSTEM=1",
				"SSH_AUTH_SOCK="+personalAgentSock,
				"YOBY_TEST_ROOT="+shortRoot,
				"SSHD_PORT="+strconv.Itoa(port),
				"SSHD_USER="+curUser.Username,
				"SSHD_AUTH_KEYS="+authKeysPath,
				"SSHD_KNOWN_HOSTS_FIXTURE="+knownHostFixture,
			)
			env.Vars = filtered
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"exitcode": cmdExitCode,
		},
	})
}

func findSSHDBinary() string {
	if p, err := exec.LookPath("sshd"); err == nil {
		return p
	}
	for _, candidate := range []string{"/usr/sbin/sshd", "/usr/bin/sshd"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func extractAgentPID(out string) int {
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "SSH_AGENT_PID="); ok {
			pidStr, _, _ := strings.Cut(rest, ";")
			if pid, err := strconv.Atoi(pidStr); err == nil {
				return pid
			}
		}
	}
	return 0
}
