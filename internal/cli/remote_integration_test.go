package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/sys/remote"
)

// TestRemoteSSH es la suite optativa con un servidor real (design.md,
// «Pruebas»): YOBY_SSH_TARGET=<destino de ssh> (un alias o usuario@host al
// que el usuario ya entra sin preguntas). Crea un workspace en el servidor,
// clona por SSH con el agente del perfil reenviado, abre con --here bajo una
// PTY real, vuelve a conectarse con attach e instala un agente.
//
// Para el clon, el origen es un repositorio del propio servidor servido por su
// sshd en localhost: la suite agrega una llave de prueba a authorized_keys (con
// `restrict`) y, si falta, la llave de host de localhost a known_hosts. Las dos
// líneas llevan una marca y se borran al terminar, igual que la raíz, el
// origen, los contenedores y las copias de yoby que subió la prueba.
func TestRemoteSSH(t *testing.T) {
	dest := os.Getenv("YOBY_SSH_TARGET")
	if dest == "" {
		t.Skip("suite con SSH real omitida (define YOBY_SSH_TARGET=<alias o usuario@host>)")
	}
	sshOut := func(script string) (string, error) {
		cmd := exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ControlPath=none", "--", dest, script)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	sshMust := func(script string) string {
		t.Helper()
		out, err := sshOut(script)
		if err != nil {
			t.Fatalf("ssh %s %q: %v\n%s", dest, script, err, out)
		}
		return out
	}

	prefix := randomRunPrefix()
	marker := "yoby-ssh-test-" + prefix
	ws := prefix + "-ssh"
	remoteUser := sshMust("id -un")
	remoteUID := sshMust("id -u")
	remoteHome := sshMust(`printf '%s' "$HOME"`)
	rootRel := marker
	rootAbs := remoteHome + "/" + rootRel
	originDir := remoteHome + "/" + marker + "-origin"
	project := "yoby-" + remoteUID + "-" + ws
	binsBefore := sshMust("ls -1 ~/.cache/yoby/bin 2>/dev/null; true")
	// La carpeta de reenvío del servidor (defaultWorkspaceLockBase, sin
	// yobytest): lo que la prueba deje ahí debe desaparecer.
	fwdDir := "/tmp/yoby-" + remoteUID + "/fwd"
	fwdBefore := sshMust(fmt.Sprintf("ls -1 %q 2>/dev/null; true", fwdDir))
	// El nombre de la copia del binario de la prueba, que se conoce al
	// compilarlo; la limpieza borra solo esa, si no estaba al empezar.
	var copyName, toolCopy string

	t.Cleanup(func() {
		script := fmt.Sprintf(`docker compose -p %[1]s down --remove-orphans --volumes --timeout 1 >/dev/null 2>&1
for id in $(docker ps -aq --filter label=yoby.workspace=%[2]s); do docker rm -f "$id" >/dev/null; done
rm -rf %[3]q %[4]q
sed -i '/ %[5]s$/d' ~/.ssh/authorized_keys
[ -f ~/.ssh/known_hosts ] && sed -i '/ %[5]s$/d' ~/.ssh/known_hosts
true`, project, ws, rootAbs, originDir, marker)
		if out, err := sshOut(script); err != nil {
			t.Errorf("limpiar el servidor: %v\n%s", err, out)
		}
		for _, name := range []string{copyName, toolCopy} {
			if name != "" && !slices.Contains(strings.Fields(binsBefore), name) {
				_, _ = sshOut("rm -f ~/.cache/yoby/bin/'" + name + "'")
			}
		}
		left, _ := sshOut(fmt.Sprintf("ls -d %q %q 2>/dev/null; grep -c ' %s$' ~/.ssh/authorized_keys ~/.ssh/known_hosts 2>/dev/null | grep -v ':0$'; docker ps -aq --filter label=yoby.workspace=%s; true", rootAbs, originDir, marker, ws))
		if left != "" {
			t.Errorf("quedaron restos en el servidor:\n%s", left)
		}
	})

	// Host: carpetas propias, binario y PATH aislado con el ssh real y sin
	// terminales gráficas.
	modRoot := findModuleRoot(t)
	work := t.TempDir()
	shortBase, err := os.MkdirTemp("", "yb-ssh-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		killProcessesMentioning(t, shortBase)
		_ = os.RemoveAll(shortBase)
	})
	homeDir := filepath.Join(shortBase, "h")
	runDir := filepath.Join(shortBase, "run")
	xdgDir := filepath.Join(work, "xdg")
	cacheDir := filepath.Join(work, "cache")
	binDir := filepath.Join(work, "bin")
	for _, d := range []string{homeDir, runDir, xdgDir, cacheDir, binDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	binPath := filepath.Join(work, "yoby")
	build := exec.Command("go", "build", "-o", binPath, "./cmd/yoby")
	build.Dir = modRoot
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilar yoby: %v\n%s", err, out)
	}
	fingerprint, err := remote.FileFingerprint(binPath)
	if err != nil {
		t.Fatal(err)
	}
	copyName = "yoby-" + fingerprint
	for _, name := range append(append([]string{"ssh"}, defaultAllowedBinaries...), "yoby") {
		src := binPath
		if name != "yoby" {
			if src, err = exec.LookPath(name); err != nil {
				continue
			}
		}
		if err := os.Symlink(src, filepath.Join(binDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, term := range guardedTerminals {
		if _, err := os.Stat(filepath.Join(binDir, term)); err == nil {
			t.Fatalf("el PATH aislado no debía tener %s", term)
		}
	}
	gitCfg := filepath.Join(work, "gitconfig")
	if err := os.WriteFile(gitCfg, []byte("[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"PATH=" + binDir,
		"HOME=" + homeDir,
		"XDG_CONFIG_HOME=" + xdgDir,
		"XDG_CACHE_HOME=" + cacheDir,
		"XDG_RUNTIME_DIR=" + runDir,
		"GIT_CONFIG_GLOBAL=" + gitCfg,
		"GIT_CONFIG_NOSYSTEM=1",
		"TERM=xterm-256color",
	}
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		env = append(env, "SSH_AUTH_SOCK="+sock) // para entrar al servidor
	}
	yoby := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("yoby %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	// Lo que la TUI hace con el inbox; su copia en el servidor es otra.
	tool, toolBin := inboxTool(t, env)
	if fp, err := remote.FileFingerprint(toolBin); err != nil {
		t.Fatal(err)
	} else {
		toolCopy = "yoby-" + fp
	}

	// Llave del perfil, autorizada en el servidor solo para esta prueba.
	keyPath := filepath.Join(homeDir, "perfil")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", marker, "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(pub))
	authLine := "restrict " + fields[0] + " " + fields[1] + " " + marker
	sshMust(fmt.Sprintf(`umask 077; mkdir -p ~/.ssh; printf '%%s\n' %q >> ~/.ssh/authorized_keys
if ! ssh-keygen -F localhost >/dev/null 2>&1; then
  ssh-keyscan -t ed25519 localhost 2>/dev/null | sed 's/$/ %s/' >> ~/.ssh/known_hosts
fi
ssh-keygen -F localhost >/dev/null`, authLine, marker))

	// Origen en el servidor y la imagen de la experiencia ya descargada, para
	// que el arranque bajo la PTY no espere la descarga.
	sshMust(fmt.Sprintf(`set -e; mkdir -p %[1]q; cd %[1]q
git init -q -b main src; echo hola > src/README.md
git -C src add README.md; git -C src -c user.name=t -c user.email=t@example.com commit -qm inicial
git clone -q --bare src api.git`, originDir))
	if out, err := sshOut("docker pull -q " + experience.PublishedImage); err != nil {
		t.Fatalf("descargar la experiencia en el servidor: %v\n%s", err, out)
	}
	origin := fmt.Sprintf("ssh://%s@localhost%s/api.git", remoteUser, originDir)

	yoby("init")
	yoby("identity", "add", "perfil", "--key", keyPath)
	yoby("project", "create", "api", "--identity", "perfil", "--repo", origin)
	yoby("target", "add", "srv", "--ssh", dest, "--root", "~/"+rootRel)

	t.Run("crear y clonar con el agente reenviado", func(t *testing.T) {
		out := yoby("workspace", "create", ws, "--project", "api", "--target", "srv", "--branch", "feat-ssh", "--json")
		if !strings.Contains(out, `"`+ws+`"`) {
			t.Fatalf("salida inesperada: %s", out)
		}
		got := sshMust(fmt.Sprintf("cat %[1]q/workspaces/%[2]s/repositories/api/README.md; git -C %[1]q/workspaces/%[2]s/repositories/api branch --show-current", rootAbs, ws))
		if got != "hola\nfeat-ssh" {
			t.Fatalf("el clon en el servidor: %q", got)
		}
	})

	cid := func(t *testing.T) string {
		t.Helper()
		id := sshMust("docker ps -q --filter label=yoby.workspace=" + ws)
		if len(strings.Fields(id)) != 1 {
			t.Fatalf("esperaba un contenedor del workspace, hay: %q", id)
		}
		return id
	}
	session := func(t *testing.T, when string) {
		t.Helper()
		out := sshMust("docker exec -u yoby " + cid(t) + " zellij list-sessions --no-formatting")
		if !strings.Contains(out, ws) {
			t.Fatalf("%s, la sesión %s debía seguir viva: %q", when, ws, out)
		}
	}

	// El panel arranca en el repositorio clonado; el prompt muestra su rama.
	const readyMarker = "feat-ssh"
	t.Run("abrir con --here bajo una PTY", func(t *testing.T) {
		runPTYDetachExpecting(t, binPath, []string{"open", ws, "--here"}, env, readyMarker)
		session(t, "tras desconectar de open --here")
	})
	t.Run("volver a conectarse con attach", func(t *testing.T) {
		before := cid(t)
		runPTYDetachExpecting(t, binPath, []string{"attach", ws}, env, readyMarker)
		session(t, "tras desconectar de attach")
		if cid(t) != before {
			t.Fatal("attach no debía recrear el contenedor")
		}
	})
	t.Run("cerrar la ventana de attach", func(t *testing.T) {
		// Cortar la conexión no deja el cliente de zellij colgado en el
		// contenedor del servidor, y la sesión sigue viva.
		runPTYHangup(t, binPath, []string{"attach", ws}, env, readyMarker)
		var out string
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
			out = sshMust("docker exec -u yoby " + cid(t) + " zellij --session " + ws + " action list-clients")
			if len(strings.Split(strings.TrimSpace(out), "\n")) == 1 {
				break
			}
		}
		if n := len(strings.Split(strings.TrimSpace(out), "\n")) - 1; n != 0 {
			t.Fatalf("quedaron %d clientes conectados:\n%s", n, out)
		}
		session(t, "tras cerrar la ventana de attach")
	})
	t.Run("agente del perfil en las ventanas", func(t *testing.T) {
		// ADR-0035: cada ventana publica el agente del host por su conexión, la
		// reabre si cae y la retira al cerrarse.
		agentDir := rootAbs + "/user/ssh-agents/perfil"
		hostSocket := filepath.Join(runDir, "yoby", "agents", "perfil", "agent-local.sock")
		published := func() string {
			t.Helper()
			return sshMust(fmt.Sprintf("readlink %q/agent.sock; true", agentDir))
		}
		seesKey := func() bool {
			out, err := sshOut("docker exec -u yoby " + cid(t) + " ssh-add -l")
			return err == nil && strings.Contains(out, marker)
		}
		first := startPTYWindow(t, binPath, []string{"open", ws, "--here"}, env, readyMarker)
		if !seesKey() {
			t.Fatalf("el contenedor no ve la llave del perfil; agent.sock -> %q\n%s", published(), first.output())
		}
		firstSocket := published()

		second := startPTYWindow(t, binPath, []string{"attach", ws}, env, readyMarker)
		if got := published(); got == firstSocket || !seesKey() {
			t.Errorf("la segunda ventana debía publicar la suya: %q", got)
		}
		second.close()
		if got := published(); got != firstSocket || !seesKey() {
			t.Errorf("al cerrar la segunda, agent.sock -> %q, esperaba %q", got, firstSocket)
		}

		// Un corte del reenvío: se reabre con otro socket.
		killPublication(t, hostSocket)
		var after string
		for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
			if after = published(); after != "" && after != firstSocket && seesKey() {
				break
			}
		}
		if after == "" || after == firstSocket || !seesKey() {
			t.Fatalf("después del corte, agent.sock -> %q (antes %q)", after, firstSocket)
		}

		// Un proceso del contenedor con la conexión al agente abierta no impide
		// cerrarla.
		sshMust("docker exec -d -u yoby " + cid(t) + ` python3 -c 'import os,socket,time
s=socket.socket(socket.AF_UNIX); s.connect(os.environ["SSH_AUTH_SOCK"]); time.sleep(120)'`)
		time.Sleep(time.Second)
		first.close()
		if left := sshMust(fmt.Sprintf("ls -A %q", agentDir)); left != "" {
			t.Errorf("quedaron publicaciones en el servidor: %q", left)
		}
		if seesKey() {
			t.Error("sin ventanas, el contenedor no debía alcanzar el agente")
		}
		if pids := publicationPIDs(t, hostSocket); len(pids) != 0 {
			t.Errorf("quedaron conexiones que podrían firmar: %v", pids)
		}
		if _, err := os.Lstat(hostSocket); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el agente del host debía detenerse: %v", err)
		}
	})
	t.Run("enviar y traer un archivo", func(t *testing.T) {
		// ADR-0028: por una conexión propia de ssh con la copia de yoby del
		// servidor; sin cliente conectado ni portapapeles, las rutas solo se
		// muestran.
		photo := filepath.Join(t.TempDir(), "foto.png")
		if err := os.WriteFile(photo, []byte("PNGDATA"), 0o600); err != nil {
			t.Fatal(err)
		}
		out := yoby("send", "--workspace", ws, "--json", photo)
		if !strings.Contains(out, `"paths":["/workspace/inbox/foto.png"]`) || !strings.Contains(out, `"delivery":"none"`) {
			t.Fatalf("send: %s", out)
		}
		if got := sshMust(fmt.Sprintf("cat %q/workspaces/%s/inbox/foto.png", rootAbs, ws)); got != "PNGDATA" {
			t.Fatalf("el archivo en el servidor: %q", got)
		}
		dest := t.TempDir()
		out = yoby("receive", "--workspace", ws, "--json", "repositories/api/README.md", dest)
		if !strings.Contains(out, `"source":"/workspace/repositories/api/README.md"`) {
			t.Fatalf("receive: %s", out)
		}
		if data, err := os.ReadFile(filepath.Join(dest, "README.md")); err != nil || string(data) != "hola\n" {
			t.Fatalf("el archivo traído: %q, %v", data, err)
		}
	})
	t.Run("contenido repetido, inbox list e inbox clean", func(t *testing.T) {
		// ADR-0029: el mismo contenido con otro nombre reusa foto.png, y las
		// dos operaciones de inbox/ pasan por la copia de yoby del servidor.
		again := filepath.Join(t.TempDir(), "captura.png")
		if err := os.WriteFile(again, []byte("PNGDATA"), 0o600); err != nil {
			t.Fatal(err)
		}
		out := yoby("send", "--workspace", ws, "--json", again)
		if !strings.Contains(out, `"paths":["/workspace/inbox/foto.png"]`) || !strings.Contains(out, `"reused":true`) {
			t.Fatalf("send repetido: %s", out)
		}
		if got := sshMust(fmt.Sprintf("ls -A %q/workspaces/%s/inbox", rootAbs, ws)); got != "foto.png" {
			t.Fatalf("inbox/ en el servidor: %q", got)
		}
		out = yoby("inbox", "list", ws, "--json")
		if !strings.Contains(out, `"path":"/workspace/inbox/foto.png"`) || !strings.Contains(out, `"size":7`) {
			t.Fatalf("inbox list: %s", out)
		}
		out = yoby("inbox", "clean", ws, "--all", "--json")
		if !strings.Contains(out, `"removed":false`) || !strings.Contains(out, `"confirmed":false`) {
			t.Fatalf("inbox clean sin --yes: %s", out)
		}
		out = yoby("inbox", "clean", ws, "--all", "--yes", "--json")
		if !strings.Contains(out, `"removed":true`) {
			t.Fatalf("inbox clean: %s", out)
		}
		if got := sshMust(fmt.Sprintf("ls -A %q/workspaces/%s/inbox", rootAbs, ws)); got != "" {
			t.Fatalf("inbox/ en el servidor después de limpiar: %q", got)
		}
	})
	t.Run("subir al inbox desde la TUI", func(t *testing.T) {
		// ADR-0048: por la copia de yoby del servidor, sin escribir la ruta en
		// la sesión conectada; la ruta local trae el archivo.
		downloads := t.TempDir()
		yoby("workspace", "settings", ws, "--downloads", downloads)
		sshMust(fmt.Sprintf(`printf '\033[31mrojo\nfin\n' > %q/workspaces/%s/inbox/log.txt`, rootAbs, ws))
		captura := writeTestPNG(t, "captura.png", 30, 20)
		runPTYWhileAttached(t, binPath, []string{"attach", ws}, env, readyMarker, func(*os.File) {
			checkInboxUpload(t, tool, ws, captura)
			time.Sleep(time.Second)
			screen := sshMust("docker exec -u yoby " + cid(t) + " sh -c 'zellij --session " + ws + " action dump-screen --path /tmp/s.txt && cat /tmp/s.txt'")
			if strings.Contains(screen, "captura.png") {
				t.Fatalf("subir escribió en la sesión:\n%s", screen)
			}
		})
		v, ok := tool("host-path", ws, "captura.png")
		if path, _ := v["Path"].(string); !ok || path != filepath.Join(downloads, "captura.png") || v["Received"] != true {
			t.Fatalf("ruta local: %v", v)
		}
		want, _ := os.ReadFile(captura)
		if got, err := os.ReadFile(filepath.Join(downloads, "captura.png")); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("lo que se trajo: %d bytes, %v", len(got), err)
		}
	})
	t.Run("ver y descargar rutas señaladas", func(t *testing.T) {
		// ADR-0031: con la ventana conectada, view abre nvim en un panel de
		// la sesión del servidor, y receive --from-pane resuelve la ruta en
		// la carpeta del panel con foco (el repositorio clonado).
		downloads := t.TempDir()
		yoby("workspace", "settings", ws, "--downloads", downloads)
		runPTYWhileAttached(t, binPath, []string{"attach", ws}, env, readyMarker, func(*os.File) {
			out := yoby("view", "--workspace", ws, "--in", "floating", "--json", "README.md:1")
			var res struct {
				Path string `json:"path"`
				Pane string `json:"pane"`
			}
			if err := json.Unmarshal([]byte(out), &res); err != nil || res.Path != "/workspace/repositories/api/README.md" || !strings.HasPrefix(res.Pane, "terminal_") {
				t.Fatalf("view: %v\n%s", err, out)
			}
			var procs string
			for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
				procs = sshMust("docker exec -u yoby " + cid(t) + " sh -c 'pgrep -a -x nvim || true'")
				if strings.Contains(procs, "nvim +1 /workspace/repositories/api/README.md") {
					break
				}
			}
			if !strings.Contains(procs, "nvim +1 /workspace/repositories/api/README.md") {
				t.Fatalf("nvim en el servidor: %q", procs)
			}
			sshMust("docker exec -u yoby " + cid(t) + " zellij --session " + ws + " action close-pane --pane-id " + res.Pane)

			out = yoby("receive", "--from-pane", "--downloads", "--workspace", ws, "--json", "README.md")
			if !strings.Contains(out, `"source":"/workspace/repositories/api/README.md"`) {
				t.Fatalf("receive --from-pane --downloads: %s", out)
			}
			if data, err := os.ReadFile(filepath.Join(downloads, "README.md")); err != nil || string(data) != "hola\n" {
				t.Fatalf("lo descargado: %q, %v", data, err)
			}
		})
	})
	t.Run("reenviar puertos", func(t *testing.T) {
		// ADR-0030: ssh -L hacia la IP del contenedor en el servidor, en una
		// conexión propia. Una app en todas las interfaces no necesita puente.
		c := cid(t)
		sshMust("docker exec -u yoby " + c + ` sh -c 'mkdir -p /tmp/fa /tmp/fb && echo app-todas > /tmp/fa/index.html && echo app-local > /tmp/fb/index.html
cd /tmp/fa && setsid python3 -m http.server --bind 0.0.0.0 18080 </dev/null >/dev/null 2>&1 &
cd /tmp/fb && setsid python3 -m http.server --bind 127.0.0.1 15173 </dev/null >/dev/null 2>&1 &
for i in $(seq 100); do grep -q "00000000:46A0 00000000:0000 0A" /proc/net/tcp && grep -q "0100007F:3B45 00000000:0000 0A" /proc/net/tcp && exit 0; sleep 0.1; done; exit 1'`)

		out := yoby("forward", "--list", "--workspace", ws, "--json")
		if !strings.Contains(out, `{"port":18080,"scope":"all","listening":true,"reachable":true`) || !strings.Contains(out, `{"port":15173,"scope":"localhost","listening":true,"reachable":true`) {
			t.Fatalf("forward --list: %s", out)
		}

		hasSocat := sshMust("docker exec -u yoby "+c+" sh -c 'command -v socat || true'") != ""
		if !hasSocat {
			// Escenario: Imagen sin socat al empezar.
			cmd := exec.Command(binPath, "forward", "--workspace", ws, "--json", "15173")
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), `"code":"forward.bridge_unavailable"`) ||
				!strings.Contains(string(out), "yoby experience upgrade "+ws+" --target srv") {
				t.Fatalf("forward sin socat: %v\n%s", err, out)
			}
		}

		ports := []string{"18080:" + strconv.Itoa(freeHostPort(t))}
		if hasSocat {
			ports = append(ports, "15173:"+strconv.Itoa(freeHostPort(t)))
		}
		fwd := startForwardGroup(t, binPath, env, append([]string{"forward", "--workspace", ws}, ports...))
		local := strings.TrimPrefix(ports[0], "18080:")
		if body := httpGetUntil(t, local, 30*time.Second); body != "app-todas\n" {
			t.Fatalf("respuesta de 18080: %q", body)
		}
		var held net.Conn
		var localB string
		if hasSocat {
			localB = strings.TrimPrefix(ports[1], "15173:")
			if body := httpGetUntil(t, localB, 30*time.Second); body != "app-local\n" {
				t.Fatalf("respuesta de 15173: %q", body)
			}
			// Una conexión abierta a través del puente.
			var err error
			if held, err = net.DialTimeout("tcp4", "127.0.0.1:"+localB, 5*time.Second); err != nil {
				t.Fatal(err)
			}
			defer held.Close()
			sshMust("docker exec -u yoby " + c + ` sh -c 'for i in $(seq 100); do [ "$(pgrep -c -x socat)" -ge 2 ] && exit 0; sleep 0.1; done; exit 1'`)
		}
		// Ctrl+C: la señal llega al grupo de procesos de yoby forward, también
		// a sus ssh.
		fwd.interrupt(t)
		if code := fwd.wait(t); code != 0 {
			t.Fatalf("forward terminó con %d:\n%s", code, fwd.output())
		}
		if !strings.Contains(fwd.output(), "18080 → 127.0.0.1:"+local) {
			t.Fatalf("salida de forward:\n%s", fwd.output())
		}

		t.Run("puente remoto y Ctrl+C", func(t *testing.T) {
			if !hasSocat {
				t.Skip("la imagen publicada todavía no trae socat (llega con experience-v4): el puente remoto se prueba después de publicarla")
			}
			_ = held.SetReadDeadline(time.Now().Add(10 * time.Second))
			_, err := held.Read(make([]byte, 1))
			var ne net.Error
			if err == nil || (errors.As(err, &ne) && ne.Timeout()) {
				t.Fatalf("la conexión a través del puente sigue abierta (%v)", err)
			}
			// Y el puerto local quedó libre.
			if c, err := net.DialTimeout("tcp4", "127.0.0.1:"+localB, 2*time.Second); err == nil {
				_ = c.Close()
				t.Fatalf("el puerto local %s sigue aceptando después de terminar forward", localB)
			}
			if n := sshMust("docker exec -u yoby " + c + " sh -c 'pgrep -c -x socat || true'"); n != "0" {
				t.Fatalf("quedaron %s procesos socat en el contenedor del servidor", n)
			}
		})
	})
	t.Run("instalar un agente en el servidor", func(t *testing.T) {
		out := yoby("agent", "install", "codex", "--target", "srv", "--json")
		if !strings.Contains(out, `"id":"codex"`) || !strings.Contains(out, `"status":"installed"`) {
			t.Fatalf("salida inesperada: %s", out)
		}
		list := yoby("agent", "list", "--target", "srv", "--json")
		if !strings.Contains(list, `"id":"codex","name":"Codex CLI","origin":"yoby","installed":true`) {
			t.Fatalf("list --target srv: %s", list)
		}
		sshMust(fmt.Sprintf("test -L %q/user/agents/codex/current", rootAbs))
	})
	t.Run("revisar la experiencia en el servidor", func(t *testing.T) {
		out := yoby("experience", "upgrade", "--target", "srv", "--json")
		if !strings.Contains(out, `"workspace":"`+ws+`","status":"up_to_date"`) {
			t.Fatalf("salida inesperada: %s", out)
		}
	})
	t.Run("revisar import-mise desde el servidor", func(t *testing.T) {
		sshMust(fmt.Sprintf(`printf '[tools]\nnode = "22"\n' > %q/workspaces/%s/repositories/api/mise.toml`, rootAbs, ws))
		out := yoby("project", "import-mise", "api", "--from", ws, "--json")
		if !strings.Contains(out, `"added":[{"kind":"tool","name":"node","versions":["22"]}`) {
			t.Fatalf("salida inesperada: %s", out)
		}
	})
	t.Run("listar, apagar y volver a abrir", func(t *testing.T) {
		before := cid(t)
		state := func(want string) {
			t.Helper()
			if out := yoby("workspace", "list", "--json"); !strings.Contains(out, `"workspace":"`+ws+`"`) || !strings.Contains(out, `"state":"`+want+`"`) {
				t.Fatalf("workspace list, esperaba %s: %s", want, out)
			}
		}
		state("running")
		if out := yoby("workspace", "stop", ws, "--json"); !strings.Contains(out, `"previous":"running","stopped":true`) {
			t.Fatalf("workspace stop: %s", out)
		}
		state("stopped")
		checkInboxPreviewStopped(t, tool, ws, "captura.png", "log.txt")
		runPTYDetachExpecting(t, binPath, []string{"open", ws, "--here"}, env, readyMarker)
		if cid(t) != before {
			t.Fatal("open debía arrancar el mismo contenedor")
		}
	})
	t.Run("worktrees en el servidor", func(t *testing.T) {
		// ADR-0046: el mismo ciclo que en local, con Git en el servidor por
		// el relevo y la sesión propia en el contenedor remoto.
		wsRemote := rootAbs + "/workspaces/" + ws
		wt := wsRemote + "/worktrees/fix-r/api"
		if out := yoby("worktree", "create", ws, "fix-r", "--json"); !strings.Contains(out, `"worktree":"fix-r"`) {
			t.Fatalf("worktree create: %s", out)
		}
		if got := sshMust(fmt.Sprintf("git -C %q branch --show-current; git -C %q/repositories/api config branch.fix-r.yobyWorktree", wt, wsRemote)); got != "fix-r\nfix-r" {
			t.Fatalf("el worktree en el servidor: %q", got)
		}
		runPTYDetachExpecting(t, binPath, []string{"attach", ws, "--worktree", "fix-r"}, env, "fix-r")
		const stateFile = "/home/yoby/.local/state/yoby/worktrees/fix-r.sockdir"
		listSessions := fmt.Sprintf(`docker exec -u yoby %s sh -c 'ZELLIJ_SOCKET_DIR="$(cat %s)" zellij list-sessions --no-formatting'`, cid(t), stateFile)
		if out := sshMust(listSessions); !strings.Contains(out, "worktree--fix-r") || strings.Contains(out, "(EXITED") {
			t.Fatalf("la sesión del worktree debía seguir viva: %q", out)
		}
		if out := yoby("worktree", "list", ws, "--json"); !strings.Contains(out, `"name":"fix-r","complete":true`) || !strings.Contains(out, `"session":"alive"`) {
			t.Fatalf("worktree list: %s", out)
		}
		// mise ignora la configuración del repositorio dentro del worktree.
		sshMust(fmt.Sprintf(`printf '[tasks.intrusa]\nrun = "echo NO"\n' > %q/mise.toml`, wt))
		if out := sshMust(fmt.Sprintf("docker exec -u yoby -w /workspace/worktrees/fix-r/api %s mise tasks ls", cid(t))); strings.Contains(out, "intrusa") {
			t.Fatalf("mise leyó la configuración del worktree: %s", out)
		}
		if out := yoby("workspace", "repos", ws, "--json"); !strings.Contains(out, `"worktree":"fix-r","path":"worktrees/fix-r/api","branch":"fix-r","changes":1`) {
			t.Fatalf("workspace repos: %s", out)
		}
		cmd := exec.Command(binPath, "worktree", "delete", ws, "fix-r", "--yes", "--json")
		cmd.Env = env
		raw, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(raw), `"code":"worktree.unsaved_work"`) {
			t.Fatalf("--yes con trabajo en riesgo: %v\n%s", err, raw)
		}
		if out := yoby("worktree", "delete", ws, "fix-r", "--yes", "--discard-work", "fix-r", "--json"); !strings.Contains(out, `"deleted":true`) {
			t.Fatalf("worktree delete: %s", out)
		}
		left := sshMust(fmt.Sprintf(`ls -d %[1]q/worktrees/fix-r 2>/dev/null; git -C %[1]q/repositories/api branch --list fix-r
docker exec -u yoby %[2]s sh -c 'test -e %[3]s && echo referencia'; true`, wsRemote, cid(t), stateFile))
		if left != "" {
			t.Fatalf("quedaron restos del worktree en el servidor:\n%s", left)
		}
		session(t, "tras borrar el worktree")
	})
	t.Run("tareas en el servidor", func(t *testing.T) {
		// ADR-0047: las acciones de zellij y el registro van por el puerto
		// del target. La tarea se importa al catálogo y open publica la capa.
		repo := rootAbs + "/workspaces/" + ws + "/repositories/api"
		sshMust(fmt.Sprintf(`printf '[tasks.saludo]\nrun = "echo hola; exit 4"\n' > %q/mise.toml`, repo))
		yoby("project", "import-mise", "api", "--from", ws, "--yes", "--json")
		runPTYDetachExpecting(t, binPath, []string{"open", ws, "--here"}, env, readyMarker)
		c := cid(t)
		// Un cliente de zellij en el contenedor del servidor, sin ventanas.
		sshMust("docker exec -u yoby " + c + ` sh -c 'TERM=xterm-256color setsid script -qfc "stty cols 120 rows 40; zellij attach --create ` + ws + `" /dev/null </dev/null >/dev/null 2>&1 & echo $! > /tmp/yoby-cliente.pid
for i in $(seq 100); do [ "$(zellij --session ` + ws + ` action list-clients 2>/dev/null | wc -l)" -ge 2 ] && exit 0; sleep 0.1; done; exit 1'`)
		defer sshMust("docker exec -u yoby " + c + ` sh -c 'kill $(cat /tmp/yoby-cliente.pid) 2>/dev/null; true'`)
		if out := yoby("task", "list", ws, "--json"); !strings.Contains(out, `{"name":"saludo","description":"","last":null}`) {
			t.Fatalf("task list: %s", out)
		}
		if out := yoby("task", "run", ws, "saludo", "--json"); !strings.Contains(out, `"action":"open","tab":"tarea saludo"`) {
			t.Fatalf("task run: %s", out)
		}
		sshMust("docker exec -u yoby " + c + ` sh -c 'for i in $(seq 200); do grep -q "^end .* 4$" /home/yoby/.local/state/yoby/tasks/c2FsdWRv 2>/dev/null && exit 0; sleep 0.1; done; exit 1'`)
		if out := yoby("task", "list", ws, "--json"); !strings.Contains(out, `"name":"saludo","description":"","last":{"state":"finished"`) || !strings.Contains(out, `"code":4`) {
			t.Fatalf("task list después de correr: %s", out)
		}
		if out := sshMust("docker exec -u yoby " + c + " zellij --session " + ws + " action list-tabs --json"); !strings.Contains(out, `"tarea saludo"`) {
			t.Fatalf("la sesión del servidor no tiene el tab de la tarea: %s", out)
		}
	})
	t.Run("servicios y túneles en el servidor", func(t *testing.T) {
		// ADR-0049 y ADR-0050: compose, la salida, el reenvío y los paneles de
		// los túneles, por el puerto del target.
		const image = "alpine:3"
		if _, err := sshOut("docker image inspect " + image); err != nil {
			defer func() { _, _ = sshOut("docker rmi " + image) }()
		}
		projDir := filepath.Join(xdgDir, "yoby", "catalog", "projects", "api")
		for name, body := range map[string]string{
			"services.yaml": `services:
  eco:
    image: alpine:3
    command: ["sh", "-c", "echo listo >> /data/x; cat /data/x; exec nc -lk -p 7000 -e echo hola-eco"]
    expose: ["7000"]
    volumes: ["datos:/data"]
volumes:
  datos: {}
`,
			"tunnels.toml": "[tunnels.guion]\ncommand = [\"python3\", \"-m\", \"http.server\", \"--bind\", \"127.0.0.1\", \"18099\"]\nport = 18099\nproduction = true\n",
		} {
			if err := os.WriteFile(filepath.Join(projDir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if out := yoby("service", "start", ws, "--json"); !strings.Contains(out, `"action":"started","services":["eco"]`) {
			t.Fatalf("service start: %s", out)
		}
		if out := yoby("service", "list", ws, "--json"); !strings.Contains(out, `"name":"eco","image":"alpine:3","ports":[7000],"auto":true,"declared":true,"state":"running"`) {
			t.Fatalf("service list: %s", out)
		}
		if out := yoby("service", "logs", ws, "eco"); !strings.Contains(out, "listo") {
			t.Fatalf("service logs: %s", out)
		}
		follow := startForwardGroup(t, binPath, env, []string{"service", "logs", ws, "eco", "-f"})
		for deadline := time.Now().Add(30 * time.Second); !strings.Contains(follow.output(), "listo"); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("logs -f no mostró nada:\n%s", follow.output())
			}
		}
		follow.interrupt(t)
		follow.wait(t)
		if out := sshMust("sleep 1; pgrep -af '[d]ocker logs.*" + ws + "' || true"); out != "" {
			t.Fatalf("la salida siguió viva en el servidor: %s", out)
		}

		local := strconv.Itoa(freeHostPort(t))
		fwd := startForwardGroup(t, binPath, env, []string{"forward", "--workspace", ws, "eco:7000:" + local})
		got := ""
		for deadline := time.Now().Add(30 * time.Second); got == "" && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			if c, err := net.DialTimeout("tcp4", "127.0.0.1:"+local, 2*time.Second); err == nil {
				_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
				data, _ := io.ReadAll(c)
				_ = c.Close()
				got = string(data)
			}
		}
		if got != "hola-eco\n" {
			t.Fatalf("a través del reenvío: %q\n%s", got, fwd.output())
		}
		fwd.interrupt(t)
		if code := fwd.wait(t); code != 0 {
			t.Fatalf("forward terminó con %d:\n%s", code, fwd.output())
		}

		client := func() {
			t.Helper()
			sshMust("docker exec -u yoby " + cid(t) + ` sh -c 'TERM=xterm-256color setsid script -qfc "stty cols 160 rows 45; zellij attach --create ` + ws + `" /dev/null </dev/null >/dev/null 2>&1 &
for i in $(seq 100); do [ "$(zellij --session ` + ws + ` action list-clients 2>/dev/null | wc -l)" -ge 2 ] && exit 0; sleep 0.1; done; exit 1'`)
		}
		client()
		cmd := exec.Command(binPath, "tunnel", "up", ws, "guion", "--json")
		cmd.Env = env
		if raw, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(raw), `"code":"tunnel.confirmation_required"`) {
			t.Fatalf("producción sin confirmar: %v\n%s", err, raw)
		}
		if out := yoby("tunnel", "up", ws, "guion", "--yes", "--json"); !strings.Contains(out, `"state":"open"`) {
			t.Fatalf("tunnel up: %s", out)
		}
		if out := yoby("tunnel", "down", ws, "guion", "--json"); !strings.Contains(out, `"state":"closed"`) {
			t.Fatalf("tunnel down: %s", out)
		}
		if out := yoby("tunnel", "list", ws, "--json"); !strings.Contains(out, `"state":"closed"`) {
			t.Fatalf("tunnel list: %s", out)
		}
		yoby("tunnel", "up", ws, "guion", "--yes", "--json")

		// Apagar apaga el servicio; al abrir vuelve, con sus datos, y el túnel
		// queda por volver a abrir.
		yoby("workspace", "stop", ws, "--json")
		if out := sshMust("docker ps -q --filter label=com.docker.compose.project=" + project); out != "" {
			t.Fatalf("quedaron contenedores en marcha: %s", out)
		}
		runPTYDetachExpecting(t, binPath, []string{"open", ws, "--here"}, env, readyMarker)
		if out := yoby("service", "logs", ws, "eco"); strings.Count(out, "listo") < 2 {
			t.Fatalf("los datos no siguieron: %s", out)
		}
		if out := yoby("tunnel", "list", ws, "--json"); !strings.Contains(out, `"state":"reopen"`) {
			t.Fatalf("tunnel list después de apagar: %s", out)
		}
	})
	t.Run("borrar", func(t *testing.T) {
		// ADR-0033: la revisión corre en el servidor, con la copia de yoby de
		// ahí y los repositorios en solo lectura.
		wsRemote := rootAbs + "/workspaces/" + ws
		repo := wsRemote + "/repositories/api"
		// mise.toml, de la prueba de import-mise, ya es un cambio sin commitear.
		sshMust(fmt.Sprintf(`set -e; cd %[1]q; printf '*.md filter=x\n' > .git/info/attributes
git config filter.x.clean 'sh -c "touch %[2]s/sandbox/ESCRITO %[2]s/lanes/ESCRITO; cat"'
printf 'HOLA\n' > README.md`, repo, wsRemote))
		out := yoby("workspace", "delete", ws, "--json")
		if !strings.Contains(out, `"changes":2`) || !strings.Contains(out, `"services_data":["eco"]`) || !strings.Contains(out, `"at_risk":true,"deleted":false`) {
			t.Fatalf("revisión: %s", out)
		}
		if got := sshMust(fmt.Sprintf("ls %[1]q/sandbox/ESCRITO %[1]q/lanes/ESCRITO 2>/dev/null; true", wsRemote)); got != "" {
			t.Fatalf("el filtro escribió: %s", got)
		}
		cmd := exec.Command(binPath, "workspace", "delete", ws, "--yes", "--json")
		cmd.Env = env
		raw, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(raw), `"code":"workspace.unsaved_work"`) {
			t.Fatalf("--yes con trabajo en riesgo: %v\n%s", err, raw)
		}
		sshMust(fmt.Sprintf("test -f %q/README.md", repo))

		if out := yoby("workspace", "delete", ws, "--yes", "--discard-work", ws, "--json"); !strings.Contains(out, `"deleted":true`) {
			t.Fatalf("workspace delete: %s", out)
		}
		left := sshMust(fmt.Sprintf(`ls -d %[1]q %[2]q/workspaces/.deleting-%[3]s 2>/dev/null
docker ps -aq --filter label=yoby.workspace=%[3]s
for w in ps\ -a network\ ls volume\ ls; do docker $w -q --filter label=com.docker.compose.project=%[4]s; done; true`, wsRemote, rootAbs, ws, project))
		if left != "" {
			t.Fatalf("quedaron restos del workspace en el servidor:\n%s", left)
		}
		sshMust(fmt.Sprintf("test -d %q/user", rootAbs))
		if out := yoby("workspace", "list", "--json"); !strings.Contains(out, `"workspaces":[]`) {
			t.Fatalf("workspace list después de borrar: %s", out)
		}
	})
	t.Run("sin reenvío vivo al terminar", func(t *testing.T) {
		if out := sshMust(fmt.Sprintf("find %q -type s 2>/dev/null; true", rootAbs)); out != "" {
			t.Fatalf("quedaron sockets en la raíz del servidor: %s", out)
		}
		before := strings.Fields(fwdBefore)
		for _, d := range strings.Fields(sshMust(fmt.Sprintf("ls -1 %q 2>/dev/null; true", fwdDir))) {
			if !slices.Contains(before, d) {
				t.Errorf("quedó la carpeta de reenvío %s/%s en el servidor", fwdDir, d)
			}
		}
	})
}

// killProcessesMentioning termina los procesos del usuario cuya línea de
// comandos contiene s (los agentes que la prueba dejó vivos).
func killProcessesMentioning(t *testing.T, s string) {
	t.Helper()
	entries, _ := os.ReadDir("/proc")
	self := os.Getpid()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || !bytes.Contains(cmdline, []byte(s)) {
			continue
		}
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	time.Sleep(100 * time.Millisecond)
}

// publicationPIDs son los ssh del host que reenvían el agente de hostSocket.
func publicationPIDs(t *testing.T, hostSocket string) []int {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		data, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		argv := strings.Split(string(data), "\x00")
		if filepath.Base(argv[0]) == "ssh" && slices.ContainsFunc(argv, func(a string) bool { return strings.HasSuffix(a, ":"+hostSocket) }) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// killPublication corta de golpe el reenvío del agente de una ventana.
func killPublication(t *testing.T, hostSocket string) {
	t.Helper()
	pids := publicationPIDs(t, hostSocket)
	if len(pids) != 1 {
		t.Fatalf("esperaba un ssh publicando el agente, hay %v", pids)
	}
	if err := syscall.Kill(pids[0], syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

// freeHostPort devuelve un puerto libre de 127.0.0.1 del host.
func freeHostPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// httpGetUntil pide http://127.0.0.1:<puerto>/ hasta un 200 y devuelve el
// cuerpo.
func httpGetUntil(t *testing.T, port string, timeout time.Duration) string {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	var last string
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		resp, err := client.Get("http://127.0.0.1:" + port + "/")
		if err != nil {
			last = err.Error()
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return string(body)
		}
		last = resp.Status
	}
	t.Fatalf("sin respuesta 200 de 127.0.0.1:%s (%s)", port, last)
	return ""
}

// groupProc es un comando en su propio grupo de procesos, como el que la
// terminal interrumpe con Ctrl+C.
type groupProc struct {
	cmd  *exec.Cmd
	out  *lockedBuffer
	done chan struct{}
	code int
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startForwardGroup(t *testing.T, bin string, env, args []string) *groupProc {
	t.Helper()
	p := &groupProc{out: &lockedBuffer{}, done: make(chan struct{})}
	p.cmd = exec.Command(bin, args...)
	p.cmd.Env = env
	p.cmd.Stdout, p.cmd.Stderr = p.out, p.out
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = p.cmd.Wait()
		p.code = p.cmd.ProcessState.ExitCode()
		close(p.done)
	}()
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
			<-p.done
		}
	})
	return p
}

func (p *groupProc) interrupt(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(-p.cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
}

func (p *groupProc) wait(t *testing.T) int {
	t.Helper()
	select {
	case <-p.done:
		return p.code
	case <-time.After(30 * time.Second):
		t.Fatalf("el comando no terminó tras la señal:\n%s", p.output())
	}
	return -1
}

func (p *groupProc) output() string { return p.out.String() }
