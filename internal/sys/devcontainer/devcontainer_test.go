package devcontainer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestUpArgsAndExecArgs(t *testing.T) {
	labels := map[string]string{
		"yoby.workspace": "api-fix",
		"yoby.project":   "api",
		"yoby.owner":     "1000",
	}

	gotUp := UpArgs(UpOptions{
		NodeBin:         "/rt/node/bin/node",
		CLIScript:       "/rt/cli/package/devcontainer.js",
		WorkspaceFolder: "/ws/.yoby",
		OverrideConfig:  "/ws/.yoby/devcontainer.json",
		IDLabels:        labels,
		Recreate:        false,
	})
	wantUp := []string{
		"/rt/cli/package/devcontainer.js",
		"up",
		"--workspace-folder", "/ws/.yoby",
		"--override-config", "/ws/.yoby/devcontainer.json",
		"--mount-workspace-git-root", "false",
		"--log-format", "json",
		"--id-label", "yoby.owner=1000",
		"--id-label", "yoby.project=api",
		"--id-label", "yoby.workspace=api-fix",
	}
	if !slices.Equal(gotUp, wantUp) {
		t.Fatalf("UpArgs sin recreate:\nobtuvo:   %v\nesperaba: %v", gotUp, wantUp)
	}

	gotRecreate := UpArgs(UpOptions{
		CLIScript:       "/rt/cli/package/devcontainer.js",
		WorkspaceFolder: "/ws/.yoby",
		OverrideConfig:  "/ws/.yoby/devcontainer.json",
		IDLabels:        labels,
		Recreate:        true,
	})
	if !slices.Contains(gotRecreate, "--remove-existing-container") {
		t.Errorf("UpArgs con Recreate=true debe incluir --remove-existing-container: %v", gotRecreate)
	}

	gotExec := ExecArgs(ExecOptions{
		CLIScript:       "/rt/cli/package/devcontainer.js",
		WorkspaceFolder: "/ws/.yoby",
		OverrideConfig:  "/ws/.yoby/devcontainer.json",
		IDLabels:        labels,
		Command:         []string{"zellij", "attach", "--create", "api-fix"},
	})
	wantExec := []string{
		"/rt/cli/package/devcontainer.js",
		"exec",
		"--workspace-folder", "/ws/.yoby",
		"--override-config", "/ws/.yoby/devcontainer.json",
		"--id-label", "yoby.owner=1000",
		"--id-label", "yoby.project=api",
		"--id-label", "yoby.workspace=api-fix",
		"zellij", "attach", "--create", "api-fix",
	}
	if !slices.Equal(gotExec, wantExec) {
		t.Fatalf("ExecArgs:\nobtuvo:   %v\nesperaba: %v", gotExec, wantExec)
	}
}

func TestParseUpOutputAndLogTail(t *testing.T) {
	raw := `{"outcome":"success","containerId":"cid-123","remoteUser":"yoby","remoteWorkspaceFolder":"/workspace/repositories/api"}`
	res, err := parseUpOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseUpOutput falló: %v", err)
	}
	if res.ContainerID != "cid-123" || res.Outcome != "success" || res.RemoteUser != "yoby" {
		t.Fatalf("UpResult inesperado: %+v", res)
	}

	ndjson := "{\"type\":\"text\",\"text\":\"linea 1\"}\n{\"type\":\"text\",\"text\":\"\"}\n{\"type\":\"error\",\"text\":\"fallo final\"}\n"
	tail := summarizeLogTail(ndjson, "", 5)
	if tail != "linea 1\nfallo final" {
		t.Errorf("summarizeLogTail = %q, esperaba %q", tail, "linea 1\nfallo final")
	}
}

func TestRunInteractiveForwardsSIGTERMToChild(t *testing.T) {
	dir := t.TempDir()
	readyFile := filepath.Join(dir, "ready")
	gotFile := filepath.Join(dir, "got-term")
	script := filepath.Join(dir, "child.sh")
	body := fmt.Sprintf(`#!/bin/sh
trap 'echo GOT_SIGTERM > %q; exit 0' TERM
echo READY > %q
while true; do
  sleep 0.05
done
`, gotFile, readyFile)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- runInteractive(script, nil, nil, nil, nil)
	}()

	waitForFile(t, readyFile, 3*time.Second)
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatalf("kill SIGTERM: %v", err)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runInteractive devolvió error tras SIGTERM manejado por el hijo: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout esperando a que el hijo recibiera SIGTERM y saliera")
	}

	data, err := os.ReadFile(gotFile)
	if err != nil || strings.TrimSpace(string(data)) != "GOT_SIGTERM" {
		t.Fatalf("el hijo no recibió SIGTERM (pudo haber recibido SIGKILL): err=%v data=%q", err, string(data))
	}
}

func TestRunInteractiveIgnoresTwoConsecutiveSIGINTs(t *testing.T) {
	dir := t.TempDir()
	readyFile := filepath.Join(dir, "ready")
	doneFile := filepath.Join(dir, "done")
	script := filepath.Join(dir, "child-int.sh")
	body := fmt.Sprintf(`#!/bin/sh
trap '' INT
echo READY > %q
sleep 0.35
echo DONE > %q
exit 0
`, readyFile, doneFile)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- runInteractive(script, nil, nil, nil, nil)
	}()

	waitForFile(t, readyFile, 3*time.Second)
	// Dos SIGINT seguidos no deben matar al padre (yoby).
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("primer SIGINT: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("segundo SIGINT: %v", err)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runInteractive devolvió error inesperado: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout esperando fin del hijo tras dos SIGINT")
	}

	data, err := os.ReadFile(doneFile)
	if err != nil || strings.TrimSpace(string(data)) != "DONE" {
		t.Fatalf("el hijo no terminó normalmente: err=%v data=%q", err, string(data))
	}
}

func TestRunInteractiveNonZeroExitReturnsAttachError(t *testing.T) {
	err := runInteractive("/bin/sh", []string{"-c", "exit 42"}, nil, nil, nil)
	if err == nil {
		t.Fatal("esperaba *AttachError")
	}
	var attachErr *AttachError
	if !errors.As(err, &attachErr) {
		t.Fatalf("esperaba *AttachError, obtuvo %T: %v", err, err)
	}
	if attachErr.ExitCode != 42 {
		t.Errorf("ExitCode = %d, esperaba 42", attachErr.ExitCode)
	}
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout esperando archivo %s", path)
}

func TestIntegrationDevcontainerUpAndExec(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker no está en el PATH")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skipf("daemon de Docker no disponible: %v", err)
	}

	// Buscar Node y CLI en caché de integración o en YOBY_TEST_RUNTIME, o saltar si no hay runtime preparado.
	// Nota: internal/sys/devcontainer no importa internal/target (regla de fronteras);
	// si YOBY_INTEGRATION_RUNTIME_DIR no está definido, busca una instalación ya presente en ~/.local/share/yoby/user/runtime
	// o descarga el runtime en t.TempDir() con curl/tar para probar el adaptador de forma autónoma.
	nodeBin, cliScript := prepareIntegrationRuntime(t)

	wsDir := t.TempDir()
	yobyDir := filepath.Join(wsDir, ".yoby")
	repoDir := filepath.Join(wsDir, "repositories", "api")
	for _, d := range []string{yobyDir, repoDir, filepath.Join(wsDir, "inbox"), filepath.Join(wsDir, "sandbox"), filepath.Join(wsDir, "state"), filepath.Join(wsDir, "agent")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfgPath := filepath.Join(yobyDir, "devcontainer.json")
	cfg := fmt.Sprintf(`{
  "image": "localhost/yoby/experience:dev",
  "remoteUser": "yoby",
  "updateRemoteUserUID": true,
  "workspaceMount": "source=%s,target=/workspace/repositories,type=bind",
  "workspaceFolder": "/workspace/repositories/api",
  "mounts": [
    "source=%s,target=/workspace/inbox,type=bind",
    "source=%s,target=/workspace/sandbox,type=bind",
    "source=%s,target=/persistent/state,type=bind",
    "source=%s,target=/run/yoby/agent,type=bind"
  ],
  "containerEnv": {
    "SSH_AUTH_SOCK": "/run/yoby/agent/agent.sock",
    "HISTFILE": "/persistent/state/bash_history"
  }
}`, filepath.Join(wsDir, "repositories"), filepath.Join(wsDir, "inbox"), filepath.Join(wsDir, "sandbox"), filepath.Join(wsDir, "state"), filepath.Join(wsDir, "agent"))
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	wsLabel := fmt.Sprintf("dc-test-%d", time.Now().UnixNano())
	labels := map[string]string{
		"yoby.workspace": wsLabel,
		"yoby.project":   "test",
		"yoby.owner":     fmt.Sprintf("%d", os.Getuid()),
	}

	res, err := Up(context.Background(), UpOptions{
		NodeBin:         nodeBin,
		CLIScript:       cliScript,
		WorkspaceFolder: yobyDir,
		OverrideConfig:  cfgPath,
		IDLabels:        labels,
	})
	if err != nil {
		t.Fatalf("Up falló: %v", err)
	}
	t.Cleanup(func() {
		imgOut, _ := exec.Command("docker", "inspect", "--format", "{{.Image}}", res.ContainerID).Output()
		imgID := strings.TrimSpace(string(imgOut))
		_ = exec.Command("docker", "rm", "-f", res.ContainerID).Run()
		if imgID != "" {
			tagsOut, err := exec.Command("docker", "image", "inspect", "--format", "{{range .RepoTags}}{{.}}\n{{end}}", imgID).Output()
			if err == nil {
				for _, tag := range strings.Split(strings.TrimSpace(string(tagsOut)), "\n") {
					if strings.HasPrefix(tag, "vsc-yoby-") {
						_ = exec.Command("docker", "rmi", tag).Run()
					}
				}
			}
		}
	})
	if res.ContainerID == "" {
		t.Fatal("Up devolvió containerId vacío")
	}

	stdout, stderr, err := Exec(context.Background(), ExecOptions{
		NodeBin:         nodeBin,
		CLIScript:       cliScript,
		WorkspaceFolder: yobyDir,
		OverrideConfig:  cfgPath,
		IDLabels:        labels,
		Command:         []string{"sh", "-c", "pwd && id -un"},
	})
	if err != nil {
		t.Fatalf("Exec falló: %v\nstderr: %s", err, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "/workspace/repositories/api" || strings.TrimSpace(lines[1]) != "yoby" {
		t.Fatalf("salida inesperada de Exec: %q", stdout)
	}
}

func prepareIntegrationRuntime(t *testing.T) (nodeBin, cliScript string) {
	t.Helper()
	cacheDir := os.Getenv("YOBY_INTEGRATION_CACHE")
	if cacheDir == "" {
		home, _ := os.UserHomeDir()
		cacheDir = filepath.Join(home, ".cache", "yoby", "downloads")
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}

	nodeArch := "x64"
	if runtime.GOARCH == "arm64" {
		nodeArch = "arm64"
	}
	nodeFile := fmt.Sprintf("node-v26.13.1-linux-%s.tar.gz", nodeArch)
	nodeTar := filepath.Join(cacheDir, nodeFile)
	cliTar := filepath.Join(cacheDir, "devcontainers-cli-0.91.0.tgz")
	if _, err := os.Stat(nodeTar); err != nil {
		if out, dlErr := exec.Command("curl", "-fsSL", "-o", nodeTar, "https://nodejs.org/dist/v26.13.1/"+nodeFile).CombinedOutput(); dlErr != nil {
			t.Fatalf("descargar node para test de integración: %v\n%s", dlErr, out)
		}
	}
	if _, err := os.Stat(cliTar); err != nil {
		if out, dlErr := exec.Command("curl", "-fsSL", "-o", cliTar, "https://registry.npmjs.org/@devcontainers/cli/-/cli-0.91.0.tgz").CombinedOutput(); dlErr != nil {
			t.Fatalf("descargar cli para test de integración: %v\n%s", dlErr, out)
		}
	}

	rtDir := t.TempDir()
	nodeDir := filepath.Join(rtDir, "node")
	cliDir := filepath.Join(rtDir, "cli")
	if err := os.MkdirAll(nodeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("tar", "-xzf", nodeTar, "-C", nodeDir, "--strip-components=1").CombinedOutput(); err != nil {
		t.Fatalf("extraer node: %v\n%s", err, out)
	}
	if out, err := exec.Command("tar", "-xzf", cliTar, "-C", cliDir).CombinedOutput(); err != nil {
		t.Fatalf("extraer cli: %v\n%s", err, out)
	}
	return filepath.Join(nodeDir, "bin", "node"), filepath.Join(cliDir, "package", "devcontainer.js")
}
