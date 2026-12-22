package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// ptyWindow es una ventana de yoby bajo un PTY, como la que abre la terminal.
type ptyWindow struct {
	t      *testing.T
	args   []string
	cmd    *exec.Cmd
	master *os.File
	exited chan error

	mu  sync.Mutex
	out bytes.Buffer
}

// startPTYWindow ejecuta args bajo un PTY y espera a que la sesión de zellij
// muestre readyMarker.
func startPTYWindow(t *testing.T, bin string, args, env []string, readyMarker string) *ptyWindow {
	t.Helper()
	master, slave := openLinuxPTY(t)
	master = pollablePTY(t, master)
	w := &ptyWindow{t: t, args: args, master: master, exited: make(chan error, 1)}
	w.cmd = exec.Command(bin, args...)
	w.cmd.Env = env
	w.cmd.Stdin, w.cmd.Stdout, w.cmd.Stderr = slave, slave, slave
	w.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	err := w.cmd.Start()
	_ = slave.Close()
	if err != nil {
		_ = master.Close()
		t.Fatalf("iniciar %v bajo PTY: %v", args, err)
	}
	t.Cleanup(func() { _ = w.cmd.Process.Kill(); _ = master.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			w.mu.Lock()
			w.out.Write(buf[:n])
			w.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	go func() { w.exited <- w.cmd.Wait() }()
	for deadline := time.Now().Add(120 * time.Second); ; time.Sleep(150 * time.Millisecond) {
		if s := w.output(); strings.Contains(s, "Zellij (") && strings.Contains(s, readyMarker) {
			break
		}
		select {
		case err := <-w.exited:
			t.Fatalf("yoby %v terminó antes de conectarse: %v\n%s", args, err, w.output())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("yoby %v no llegó a la sesión:\n%s", args, w.output())
		}
	}
	time.Sleep(800 * time.Millisecond)
	return w
}

// pollablePTY devuelve el maestro en modo no bloqueante. openLinuxPTY lo deja
// bloqueante al pedir su descriptor, y entonces Close espera a que termine la
// lectura en curso: con la pantalla quieta, la terminal nunca se cerraría y el
// SIGHUP no llegaría.
func pollablePTY(t *testing.T, master *os.File) *os.File {
	t.Helper()
	fd, err := syscall.Dup(int(master.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	_ = master.Close()
	syscall.CloseOnExec(fd)
	if err := syscall.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(fd), "ptmx")
}

func (w *ptyWindow) output() string { w.mu.Lock(); defer w.mu.Unlock(); return w.out.String() }

func (w *ptyWindow) wait() error {
	w.t.Helper()
	select {
	case err := <-w.exited:
		return err
	case <-time.After(60 * time.Second):
		w.t.Fatalf("yoby %v no terminó:\n%s", w.args, w.output())
		return nil
	}
}

// close cierra la terminal, como al cerrar la ventana.
func (w *ptyWindow) close() {
	w.t.Helper()
	_ = w.master.Close()
	_ = w.wait()
}

// kill termina yoby sin que pueda limpiar.
func (w *ptyWindow) kill() {
	w.t.Helper()
	_ = w.cmd.Process.Kill()
	_ = w.wait()
	_ = w.master.Close()
}

// TestIntegrationAgent prueba con Docker real que el agente SSH del perfil
// llega al contenedor mientras hay una ventana, y las claves de los servidores
// Git (ADR-0035). Usa la imagen de experiencia publicada: no reconstruye ni
// reetiqueta nada.
func TestIntegrationAgent(t *testing.T) {
	if os.Getenv("YOBY_INTEGRATION") != "1" {
		t.Skip("test de integración omitido (define YOBY_INTEGRATION=1 para ejecutarlo)")
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("test de integración omitido: el daemon de Docker no responde: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	ws := randomRunPrefix() + "-agente"
	other := ws + "2"
	assertNoConflictingWSContainers(t, []string{ws, other})
	t.Cleanup(func() { cleanupWorkspace(ws); cleanupWorkspace(other) })

	work := t.TempDir()
	base, err := os.MkdirTemp("", "yb-ag-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		killProcessesMentioning(t, base)
		_ = os.RemoveAll(base)
	})
	root := filepath.Join(base, "r")
	home := filepath.Join(work, "home")
	repo := filepath.Join(root, "workspaces", ws, "repositories", "api")
	otherRepo := filepath.Join(root, "workspaces", other, "repositories", "api")
	for _, d := range []string{filepath.Join(home, ".ssh"), filepath.Join(work, "xdg"), filepath.Join(work, "cache"), filepath.Join(work, "run"), root, repo, filepath.Dir(otherRepo)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(work, "yoby")
	build := exec.Command("go", "build", "-o", bin, "./cmd/yoby")
	build.Dir = findModuleRoot(t)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilar yoby: %v\n%s", err, out)
	}
	path, err := buildIsolatedPath(filepath.Join(work, "bin"), isolatedPathOpts{yobyBin: bin, extraBinaries: []string{"docker"}})
	if err != nil {
		t.Fatal(err)
	}
	gitCfg := filepath.Join(work, "gitconfig")
	key := filepath.Join(home, ".ssh", "cliente")
	// El prompt del panel muestra la rama: con ella, la sesión está lista.
	const branch = "rama-agente"
	const hostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	for file, content := range map[string]string{
		gitCfg: "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n",
		filepath.Join(home, ".ssh", "known_hosts"): "github.com,privado.example " + hostKey + " nota\ngitlab.com " + hostKey + "\n",
	} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{
		"PATH=" + path, "HOME=" + home, "TERM=xterm-256color",
		"XDG_CONFIG_HOME=" + filepath.Join(work, "xdg"), "XDG_CACHE_HOME=" + filepath.Join(work, "cache"), "XDG_RUNTIME_DIR=" + filepath.Join(work, "run"),
		"GIT_CONFIG_GLOBAL=" + gitCfg, "GIT_CONFIG_NOSYSTEM=1",
	}
	for _, args := range [][]string{
		{"ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "llave-de-prueba", "-f", key},
		{"git", "init", "-q", "-b", branch, repo},
		{"git", "-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "inicial"},
		{"git", "clone", "-q", repo, otherRepo},
	} {
		// Con el entorno aislado: ni los hooks ni la firma del usuario.
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	yoby := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("yoby %v: %v\n%s", args, err, out)
		}
	}
	yoby("init")
	yoby("identity", "add", "cliente", "--key", key)
	yoby("project", "create", "api", "--identity", "cliente", "--repo", "git@github.com:org/api.git")
	yoby("target", "add", "laptop", "--this-machine", "--root", root)
	for _, id := range []string{ws, other} {
		wsTOML := fmt.Sprintf("id = %q\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"cliente\"\n", id)
		if err := os.WriteFile(filepath.Join(work, "xdg", "yoby", "catalog", "workspaces", id+".toml"), []byte(wsTOML), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	agentDir := filepath.Join(root, "user", "ssh-agents", "cliente")
	inContainer := func(script string) (string, error) {
		out, err := exec.Command("docker", "exec", "-u", "yoby", wsContainerID(t, ws), "sh", "-c", script).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	// Con el SSH_AUTH_SOCK del contenedor, como cualquier proceso de adentro.
	requireKey := func(when string) {
		t.Helper()
		if out, err := inContainer("ssh-add -l"); err != nil || !strings.Contains(out, "llave-de-prueba") || strings.Contains(out, "\n") {
			t.Fatalf("%s, ssh-add -l en el contenedor: %v\n%s", when, err, out)
		}
	}
	requireNoKey := func(when string) {
		t.Helper()
		if out, err := inContainer("ssh-add -l"); err == nil {
			t.Fatalf("%s, el contenedor no debía alcanzar el agente:\n%s", when, out)
		}
		entries, err := os.ReadDir(agentDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s, la carpeta del agente debía quedar vacía: %v, %v", when, entries, err)
		}
	}
	pid := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(agentDir, "agent.pid"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	open := []string{"open", ws, "--here"}
	attach := []string{"attach", ws}

	first := startPTYWindow(t, bin, open, env, branch)
	requireKey("con la ventana de open")

	out, err := inContainer("ssh -G github.com 2>/dev/null | grep -i '^globalknownhostsfile'; cat /etc/ssh/ssh_config.d/known_hosts")
	if want := "globalknownhostsfile /etc/ssh/ssh_config.d/known_hosts\ngithub.com " + hostKey; err != nil || out != want {
		t.Errorf("claves en el contenedor: %v\n%s\nesperado:\n%s", err, out, want)
	}
	if out, err := inContainer("touch /etc/ssh/ssh_config.d/x"); err == nil {
		t.Errorf("ssh/ debía estar montada en solo lectura: %s", out)
	}

	// Otro workspace del mismo perfil, en marcha y sin ventana, también lo ve.
	pidBefore := pid()
	startPTYWindow(t, bin, []string{"open", other, "--here"}, env, branch).close()
	if out, err := exec.Command("docker", "exec", "-u", "yoby", wsContainerID(t, other), "ssh-add", "-l").CombinedOutput(); err != nil || !strings.Contains(string(out), "llave-de-prueba") {
		t.Errorf("desde %s, sin ventana: %v\n%s", other, err, out)
	}
	if pid() != pidBefore {
		t.Error("abrir otro workspace del perfil no debía cargar las llaves otra vez")
	}

	second := startPTYWindow(t, bin, attach, env, branch)
	first.close()
	requireKey("después de cerrar una de dos ventanas")
	second.close()
	requireNoKey("después de cerrar la última")
	if out, err := inContainer("zellij list-sessions --no-formatting"); err != nil || !strings.Contains(out, ws) {
		t.Errorf("el contenedor y la sesión debían seguir en marcha: %v\n%s", err, out)
	}

	// Una ventana terminada con kill -9 deja el agente; el siguiente open lo
	// reutiliza y limpia los sockets muertos.
	third := startPTYWindow(t, bin, open, env, branch)
	agent := pid()
	third.kill()
	requireKey("después de un kill -9, hasta el siguiente open")
	leaveDeadSocket(t, filepath.Join(agentDir, "agent-0000aa.sock"))
	fourth := startPTYWindow(t, bin, open, env, branch)
	if pid() != agent {
		t.Error("open debía reutilizar el agente")
	}
	requireKey("al reabrir")
	if _, err := os.Lstat(filepath.Join(agentDir, "agent-0000aa.sock")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no debía quedar el socket muerto: %v", err)
	}

	// Recrear cierra la ventana anterior sin perder el agente.
	oldContainer := wsContainerID(t, ws)
	fifth := startPTYWindow(t, bin, slices.Concat(open, []string{"--recreate"}), env, branch)
	_ = fourth.wait()
	if wsContainerID(t, ws) == oldContainer || pid() != agent {
		t.Error("--recreate debía cambiar el contenedor y conservar el agente")
	}
	requireKey("en la ventana del contenedor nuevo")
	fifth.close()
	requireNoKey("al terminar")
}

// leaveDeadSocket deja en path un socket en el que nadie escucha.
func leaveDeadSocket(t *testing.T, path string) {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: path}); err != nil {
		t.Fatal(err)
	}
}
