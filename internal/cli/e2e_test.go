package cli_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yohanyflores/yoby/internal/sys/remote"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/yohanyflores/yoby/internal/commands"
	"github.com/yohanyflores/yoby/internal/experience"
)

func TestE2E(t *testing.T) {
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "yoby")

	modRoot := findModuleRoot(t)
	// Con yobytest, cada script aísla sus candados (YOBY_TEST_LOCK_BASE): los
	// scripts corren en paralelo y usan los mismos workspaces.
	buildCmd := exec.Command("go", "build", "-tags", "yobytest", "-o", binPath, "./cmd/yoby")
	buildCmd.Dir = modRoot
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("falló la compilación del binario yoby: %v\n%s", err, out)
	}

	testscript.Run(t, testscript.Params{
		Dir: "testdata/script",
		Setup: func(env *testscript.Env) error {
			xdgDir := filepath.Join(env.WorkDir, "xdg")
			homeDir := filepath.Join(env.WorkDir, "home")
			if err := os.MkdirAll(xdgDir, 0o755); err != nil {
				return err
			}
			if err := os.MkdirAll(homeDir, 0o755); err != nil {
				return err
			}
			if err := writeLocalExperienceChannel(xdgDir); err != nil {
				return err
			}
			// Directorio corto en /tmp para targets en testscripts, evitando superar
			// el límite de 107 bytes de los sockets Unix por el nombre largo de WorkDir.
			shortBase, err := os.MkdirTemp("", "yb-*")
			if err != nil {
				return err
			}
			env.Defer(func() { _ = os.RemoveAll(shortBase) })
			// Los candados guardan también sockets (la conexión maestra de
			// SSH, el reenvío del agente): van en la carpeta corta, igual que
			// la carpeta de ejecución del usuario, que no es la del escritorio.
			env.Setenv("YOBY_TEST_LOCK_BASE", filepath.Join(shortBase, "l"))
			runDir := filepath.Join(shortBase, "run")
			if err := os.Mkdir(runDir, 0o700); err != nil {
				return err
			}
			shortRoot := filepath.Join(shortBase, "r")

			gitCfgPath := filepath.Join(env.WorkDir, "gitconfig")
			gitCfg := "[init]\n\tdefaultBranch = main\n[user]\n\tname = Yoby Test\n\temail = yoby@example.com\n"
			if err := os.WriteFile(gitCfgPath, []byte(gitCfg), 0o600); err != nil {
				return err
			}

			// Quitar variables de identidad de git que pudieran pisar gitconfig.
			filtered := make([]string, 0, len(env.Vars)+6)
			for _, kv := range env.Vars {
				k, _, _ := strings.Cut(kv, "=")
				switch k {
				case "GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL",
					"XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "HOME", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "PATH",
					// Ni las ventanas del escritorio del usuario (ADR-0041, ADR-0045).
					"HYPRLAND_INSTANCE_SIGNATURE":
					continue
				default:
					filtered = append(filtered, kv)
				}
			}

			isolatedBinDir := filepath.Join(env.WorkDir, "bin")
			testBinary, err := os.Executable()
			if err != nil {
				return err
			}
			pathVal, err := buildIsolatedPath(isolatedBinDir, isolatedPathOpts{yobyBin: binPath, fakeSSH: testBinary})
			if err != nil {
				return err
			}
			targetHome := filepath.Join(env.WorkDir, "target-home")
			if err := os.MkdirAll(targetHome, 0o755); err != nil {
				return err
			}

			filtered = append(filtered,
				"PATH="+pathVal,
				"YOBY_ISOLATED_BIN="+isolatedBinDir,
				"HOME="+homeDir,
				"XDG_CONFIG_HOME="+xdgDir,
				"GIT_CONFIG_GLOBAL="+gitCfgPath,
				"GIT_CONFIG_NOSYSTEM=1",
				"YOBY_TEST_ROOT="+shortRoot,
				"XDG_RUNTIME_DIR="+runDir,
				"YOBY_FAKESSH_HOME="+targetHome,
				"YOBY_FAKESSH_LOG="+filepath.Join(env.WorkDir, "ssh.log"),
			)
			env.Vars = filtered
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"exitcode":   cmdExitCode,
			"faketerm":   cmdFakeTerm,
			"fakedocker": cmdFakeDocker,
			"privdir":    cmdPrivDir,
			"ageday":     cmdAgeDays,
			"listentcp":  cmdListenTCP,
		},
	})
}

// cmdListenTCP ocupa un puerto libre de 127.0.0.1 hasta el final del guion
// y deja su número en la variable args[0] (forward.port_busy).
func cmdListenTCP(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: listentcp <variable>")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		ts.Fatalf("listentcp: %v", err)
	}
	ts.Defer(func() { _ = ln.Close() })
	ts.Setenv(args[0], strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
}

// cmdAgeDays deja la fecha de modificación de args[0] en hace args[1] días
// (inbox clean).
func cmdAgeDays(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("uso: ageday <archivo> <días>")
	}
	days, err := strconv.Atoi(args[1])
	if err != nil {
		ts.Fatalf("ageday: %v", err)
	}
	when := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	if err := os.Chtimes(ts.MkAbs(args[0]), when, when); err != nil {
		ts.Fatalf("ageday: %v", err)
	}
}

// cmdPrivDir comprueba que args[0] sea una carpeta real con 0700 y vacía,
// como la carpeta privada de clonado después de publicar (ADR-0021).
func cmdPrivDir(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("uso: privdir <carpeta>")
	}
	dir := ts.MkAbs(args[0])
	info, err := os.Lstat(dir)
	if err != nil {
		ts.Fatalf("privdir: %v", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		ts.Fatalf("privdir: %s debía ser una carpeta con 0700, es %v", dir, info.Mode())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		ts.Fatalf("privdir: %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		ts.Fatalf("privdir: %s debía estar vacía, contiene %v", dir, names)
	}
}

func cmdFakeTerm(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("faketerm no admite negación (!)")
	}
	if len(args) < 1 || len(args) > 2 {
		ts.Fatalf("uso: faketerm <kitty|ghostty> [archivo-log]")
	}
	name := args[0]
	if !isGuardedTerminal(name) {
		ts.Fatalf("faketerm solo acepta kitty o ghostty, recibió %q", name)
	}
	binDir := ts.Getenv("YOBY_ISOLATED_BIN")
	if binDir == "" {
		ts.Fatalf("YOBY_ISOLATED_BIN no está definido")
	}
	logFile := filepath.Join(ts.Getenv("WORK"), name+".log")
	if len(args) == 2 {
		logFile = args[1]
	}
	dst := filepath.Join(binDir, name)
	if err := os.WriteFile(dst, []byte(fakeTerminalScript(name, logFile)), 0o755); err != nil {
		ts.Fatalf("escribir %s: %v", dst, err)
	}
	if err := assertIsolatedTerminalPath(ts.Getenv("PATH"), binDir); err != nil {
		ts.Fatalf("guarda de PATH aislado: %v", err)
	}
}

// cmdFakeDocker pone en el PATH aislado un `docker` falso que anota cada
// invocación en $WORK/docker.log. Modos:
//   - sin-compose: el daemon responde (`docker info`) pero no hay plugin de
//     compose, como un Docker instalado sin `docker-compose-plugin`.
//   - imagen: el daemon y compose responden, y la imagen de experiencia existe
//     con el contrato y las herramientas que espera yoby; `docker run` (el
//     `mise lock` efímero) falla con un diagnóstico de mise.
//   - sin-imagen: el daemon y compose responden, y la imagen de experiencia no
//     existe; `docker pull` también falla.
//   - relevo: el daemon, compose y la imagen (con relative-worktrees=true)
//     responden, `ps`/`rm` atienden la limpieza de relevos y `run` comprueba
//     los flags y montajes de seguridad del relevo Git y ejecuta el binario
//     con el subcomando oculto en el target.
func cmdFakeDocker(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("fakedocker no admite negación (!)")
	}
	if len(args) != 1 || (args[0] != "sin-compose" && args[0] != "imagen" && args[0] != "sin-imagen" && args[0] != "relevo") {
		ts.Fatalf("uso: fakedocker <sin-compose|imagen|sin-imagen|relevo>")
	}
	binDir := ts.Getenv("YOBY_ISOLATED_BIN")
	if binDir == "" {
		ts.Fatalf("YOBY_ISOLATED_BIN no está definido")
	}
	logFile := filepath.Join(ts.Getenv("WORK"), "docker.log")
	cases := `compose) echo "docker: unknown command: docker compose" >&2; exit 1 ;;`
	if args[0] == "imagen" {
		labels := fmt.Sprintf(`[{"Config":{"Labels":{"%s":"%s","%s":"git,mise,zellij","%s":"~/.config/lazygit/config.yml"}}}]`,
			experience.ContractLabel, experience.ContractVersion, experience.ToolsLabel, experience.DotfilesLabel)
		cases = fmt.Sprintf(`compose) echo "Docker Compose version v5.0.0"; exit 0 ;;
image)
  if [ "$3" = --format ]; then echo sha256:1111111111111111111111111111111111111111111111111111111111111111; else echo '%s'; fi
  exit 0 ;;
ps) exit 0 ;;
create) echo container-temporal; exit 0 ;;
cp) echo "Error response from daemon: no existe el lockfile de prueba" >&2; exit 1 ;;
rm) exit 0 ;;
run) echo "mise ERROR no se pudo resolver jq@9.9.9 en GitHub" >&2; exit 1 ;;`, labels)
	}
	if args[0] == "sin-imagen" {
		cases = `compose) echo "Docker Compose version v5.0.0"; exit 0 ;;
ps) exit 0 ;;
image) echo "Error response from daemon: No such image: $5" >&2; exit 1 ;;
pull) echo "Error response from daemon: dial tcp: lookup ghcr.io: no such host" >&2; exit 1 ;;`
	}
	if args[0] == "relevo" {
		labels := fmt.Sprintf(`[{"Config":{"Labels":{"%s":"%s","%s":"git,mise,zellij","%s":"~/.config/lazygit/config.yml","%s":"true"}}}]`,
			experience.ContractLabel, experience.ContractVersion, experience.ToolsLabel, experience.DotfilesLabel, experience.RelativeWorktreesLabel)
		cases = fmt.Sprintf(`compose) echo "Docker Compose version v5.0.0"; exit 0 ;;
image)
  if [ "$3" = --format ]; then echo sha256:1111111111111111111111111111111111111111111111111111111111111111; else echo '%s'; fi
  exit 0 ;;
ps) exit 0 ;;
rm) exit 0 ;;
run)
  shift
  has_i=0; has_rm=0; has_pull_never=0; has_init=0; has_net_none=0
  has_ro=0; has_tmpfs=0; has_cap_drop=0; has_no_new_priv=0; has_user=0
  has_e_nosys=0; has_e_lc=0; has_e_prompt=0; has_e_tmpdir=0
  has_lbl_relay=0; has_lbl_root=0; has_lbl_ws=0; has_lbl_pid=0; has_lbl_start=0; has_lbl_ns=0
  has_mount_repos=0
  entrypoint=""
  bin_src=""
  while [ "$#" -gt 0 ]; do
    case "$1" in
      -i) has_i=1; shift ;;
      --rm) has_rm=1; shift ;;
      --init) has_init=1; shift ;;
      --read-only) has_ro=1; shift ;;
      --pull)
        [ "$2" = "never" ] || { echo "fakedocker relevo: --pull inesperado: $2" >&2; exit 1; }
        has_pull_never=1; shift 2 ;;
      --network)
        [ "$2" = "none" ] || { echo "fakedocker relevo: --network inesperado: $2" >&2; exit 1; }
        has_net_none=1; shift 2 ;;
      --user)
        [ -n "$2" ] || { echo "fakedocker relevo: --user vacío" >&2; exit 1; }
        has_user=1; shift 2 ;;
      --tmpfs)
        [ "$2" = "/tmp" ] || { echo "fakedocker relevo: --tmpfs inesperado: $2" >&2; exit 1; }
        has_tmpfs=1; shift 2 ;;
      --cap-drop)
        [ "$2" = "ALL" ] || { echo "fakedocker relevo: --cap-drop inesperado: $2" >&2; exit 1; }
        has_cap_drop=1; shift 2 ;;
      --security-opt)
        [ "$2" = "no-new-privileges" ] || { echo "fakedocker relevo: --security-opt inesperado: $2" >&2; exit 1; }
        has_no_new_priv=1; shift 2 ;;
      --mount)
        spec="$2"; shift 2
        case "$spec" in
          "type=bind,src="*",dst=/opt/yoby/yoby-relay,readonly")
            bin_src="${spec#type=bind,src=}"
            bin_src="${bin_src%%,dst=/opt/yoby/yoby-relay,readonly}"
            ;;
          "type=bind,\"src="*",dst=/opt/yoby/yoby-relay,readonly")
            bin_src="${spec#type=bind,\"src=}"
            bin_src="${bin_src%%\",dst=/opt/yoby/yoby-relay,readonly}"
            ;;
          "type=bind,\"src="*"\",\"dst="*"\"")
            m_src="${spec#type=bind,\"src=}"; m_src="${m_src%%\",\"dst=*}"
            m_dst="${spec#*\",\"dst=}"; m_dst="${m_dst%%\"}"
            ;;
          "type=bind,src="*",dst="*)
            m_src="${spec#type=bind,src=}"; m_src="${m_src%%,dst=*}"
            m_dst="${spec#*,dst=}"
            ;;
          *)
            echo "fakedocker relevo: --mount inesperado: $spec" >&2; exit 1 ;;
        esac
        case "$spec" in
          *",dst=/opt/yoby/yoby-relay,readonly") ;;
          *)
            # repositories/ y lanes/ se montan en la misma ruta que en el target.
            [ "$m_src" = "$m_dst" ] || { echo "fakedocker relevo: --mount con src distinto de dst: $spec" >&2; exit 1; }
            case "$m_dst" in
              */repositories) has_mount_repos=1 ;;
              */lanes) ;;
              *) echo "fakedocker relevo: --mount inesperado: $spec" >&2; exit 1 ;;
            esac
            ;;
        esac
        ;;
      -e)
        case "$2" in
          GIT_CONFIG_NOSYSTEM=1) has_e_nosys=1 ;;
          LC_ALL=C) has_e_lc=1 ;;
          GIT_TERMINAL_PROMPT=0) has_e_prompt=1 ;;
          TMPDIR=/tmp) has_e_tmpdir=1 ;;
          *) echo "fakedocker relevo: -e inesperado: $2" >&2; exit 1 ;;
        esac
        shift 2 ;;
      --label)
        case "$2" in
          yoby.relay=1) has_lbl_relay=1 ;;
          yoby.root=*) has_lbl_root=1 ;;
          yoby.workspace=*) has_lbl_ws=1 ;;
          yoby.pid=*) has_lbl_pid=1 ;;
          yoby.pid_start=*) has_lbl_start=1 ;;
          yoby.pid_ns=*) has_lbl_ns=1 ;;
          *) echo "fakedocker relevo: --label inesperada: $2" >&2; exit 1 ;;
        esac
        shift 2 ;;
      --name)
        shift 2 ;;
      --entrypoint)
        entrypoint="$2"; shift 2 ;;
      -*)
        echo "fakedocker relevo: flag inesperado: $1" >&2; exit 1 ;;
      *)
        break ;;
    esac
  done
  img="$1"
  subcmd="$2"
  if [ "$has_i" != 1 ] || [ "$has_rm" != 1 ] || [ "$has_pull_never" != 1 ] || [ "$has_init" != 1 ] || \
     [ "$has_net_none" != 1 ] || [ "$has_ro" != 1 ] || [ "$has_tmpfs" != 1 ] || [ "$has_cap_drop" != 1 ] || \
     [ "$has_no_new_priv" != 1 ] || [ "$has_user" != 1 ] || [ "$has_e_nosys" != 1 ] || [ "$has_e_lc" != 1 ] || \
     [ "$has_e_prompt" != 1 ] || [ "$has_e_tmpdir" != 1 ] || [ "$has_lbl_relay" != 1 ] || [ "$has_lbl_root" != 1 ] || \
     [ "$has_lbl_ws" != 1 ] || [ "$has_lbl_pid" != 1 ] || [ "$has_lbl_start" != 1 ] || [ "$has_lbl_ns" != 1 ] || \
     [ "$has_mount_repos" != 1 ] || \
     [ "$entrypoint" != "/opt/yoby/yoby-relay" ] || [ -z "$bin_src" ] || [ -z "$img" ] || [ "$subcmd" != "__git-relay" ]; then
    echo "fakedocker relevo: faltan flags obligatorios del relevo (img=$img subcmd=$subcmd bin=$bin_src ep=$entrypoint repos=$has_mount_repos)" >&2
    exit 1
  fi
  exec "$bin_src" "$subcmd"
  ;;`, labels)
	}
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
case "$1" in
info)
  if [ "$3" = '{{json .SecurityOptions}}' ]; then echo '["name=seccomp,profile=builtin","name=cgroupns"]'; else echo 29.10.0; fi
  exit 0 ;;
version) echo '[{"Name":"Engine","Version":"29.10.0"},{"Name":"containerd","Version":"v2.2.0"}]'; exit 0 ;;
volume) [ "$2" = ls ] && exit 0 ;; # sin datos de servicios
%s
esac
echo "fakedocker: comando inesperado: $*" >&2
exit 1
`, logFile, cases)
	dst := filepath.Join(binDir, "docker")
	if err := os.WriteFile(dst, []byte(script), 0o755); err != nil {
		ts.Fatalf("escribir %s: %v", dst, err)
	}
}

func cmdExitCode(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("exitcode no admite negación (!)")
	}
	if len(args) < 2 {
		ts.Fatalf("uso: exitcode <código> <comando> [args...]")
	}
	want, err := strconv.Atoi(args[0])
	if err != nil {
		ts.Fatalf("código de salida inválido %q: %v", args[0], err)
	}

	err = ts.Exec(args[1], args[2:]...)
	got := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			ts.Fatalf("error ejecutando %s: %v", args[1], err)
		}
		got = exitErr.ExitCode()
	}
	if got != want {
		ts.Fatalf("código de salida de %v = %d, esperaba %d", args[1:], got, want)
	}
}

func findModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no se encontró go.mod")
		}
		dir = parent
	}
}

// writeLocalExperienceChannel deja en xdgDir/yoby/local.toml el canal `local`
// de la experiencia, para que los tests usen la imagen de experience/build.sh
// y no dependan de experience.PublishedImage (ADR-0016). `yoby target add` e
// `identity add` conservan el resto del archivo.
func writeLocalExperienceChannel(xdgDir string) error {
	dir := filepath.Join(xdgDir, "yoby")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "local.toml"), []byte("experience = \"local\"\n"), 0o600)
}

// fakeSSHEnv marca que el binario de prueba corre como el ssh falso.
const fakeSSHEnv = "YOBY_FAKESSH_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(fakeSSHEnv) == "1" {
		os.Exit(fakeSSHMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeSSHWrapper es el `ssh` del PATH aislado: un script dentro de la carpeta
// aislada que ejecuta el binario de prueba como ssh falso.
func fakeSSHWrapper(testBinary string) string {
	return fmt.Sprintf("#!/bin/sh\n%s=1 exec %q \"$@\"\n", fakeSSHEnv, testBinary)
}

// sshValueFlags son las opciones de ssh que llevan un valor.
const sshValueFlags = "BbcDEeFIiJLlmOoPpQRSWw"

// fakeSSHInvocation es una invocación de ssh ya interpretada.
type fakeSSHInvocation struct {
	flags   map[byte]bool
	options map[string]string // -o Clave=valor
	remotes []string          // -R
	dest    string
	command string
}

func parseFakeSSH(args []string) (fakeSSHInvocation, error) {
	inv := fakeSSHInvocation{flags: map[byte]bool{}, options: map[string]string{}}
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || len(a) < 2 {
			break
		}
		for j := 1; j < len(a); j++ {
			c := a[j]
			if !strings.ContainsRune(sshValueFlags, rune(c)) {
				inv.flags[c] = true
				continue
			}
			value := a[j+1:]
			if value == "" {
				i++
				if i >= len(args) {
					return inv, fmt.Errorf("falta el valor de -%c", c)
				}
				value = args[i]
			}
			switch c {
			case 'o':
				k, v, _ := strings.Cut(value, "=")
				inv.options[k] = v
			case 'R':
				inv.remotes = append(inv.remotes, value)
			}
			break
		}
	}
	if i >= len(args) {
		return inv, errors.New("falta el destino")
	}
	inv.dest = args[i]
	inv.command = strings.Join(args[i+1:], " ")
	return inv, nil
}

// kind clasifica la conexión para los cortes: el reenvío, la PTY, el
// servidor del protocolo o una conexión corta.
func (inv fakeSSHInvocation) kind() string {
	switch {
	case len(inv.remotes) > 0:
		return "forward"
	case inv.flags['t']:
		return "pty"
	case strings.Contains(inv.command, commands.TargetServeHiddenSubcommand):
		return "server"
	}
	return "short"
}

// fakeSSHMain es el ssh falso (diseño, «Pruebas»). Lo configuran estas
// variables:
//   - YOBY_FAKESSH_HOME: el home del usuario del target (obligatoria).
//   - YOBY_FAKESSH_LOG: archivo donde anota cada invocación en JSON.
//   - YOBY_FAKESSH_FAIL=1: falla como un servidor apagado (código 255).
//   - YOBY_FAKESSH_REJECT_FORWARD=1: rechaza el reenvío -R (código 255).
//   - YOBY_FAKESSH_CUT=<server|pty|forward>:<n>: corta esa conexión (código
//     255) después de n bytes de salida, o en el reenvío, después de n
//     conexiones atendidas.
//   - YOBY_FAKESSH_HANGUP=<texto>[:<archivo>]: en la conexión del servidor,
//     la primera respuesta que contiene texto no llega: crea archivo (si se
//     da) y corta como un SSH que cae: cierra la entrada del servidor, lo
//     deja terminar y sale con 255.
//
// Ejecuta el comando remoto con `sh -c` en el home del target, como la
// shell de login, después de cargar el `.bashrc` del home si existe (como
// bash bajo sshd, que puede escribir en la salida). Con -N y -R, atiende el reenvío con un proxy hacia el
// socket local hasta recibir una señal.
func fakeSSHMain(args []string) int {
	inv, err := parseFakeSSH(args)
	if logFile := os.Getenv("YOBY_FAKESSH_LOG"); logFile != "" {
		entry, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "args": args})
		if f, ferr := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); ferr == nil {
			_, _ = f.Write(append(entry, '\n'))
			_ = f.Close()
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ssh falso: %v\n", err)
		return 255
	}
	if os.Getenv("YOBY_FAKESSH_FAIL") == "1" {
		fmt.Fprintf(os.Stderr, "ssh: connect to host %s port 22: Connection refused\n", inv.dest)
		return 255
	}
	cutKind, cutN := "", -1
	if v := os.Getenv("YOBY_FAKESSH_CUT"); v != "" {
		k, n, _ := strings.Cut(v, ":")
		cutKind = k
		cutN, _ = strconv.Atoi(n)
	}
	if inv.kind() == "forward" {
		return fakeSSHForward(inv, cutKind == "forward", cutN)
	}
	home := os.Getenv("YOBY_FAKESSH_HOME")
	if home == "" || inv.command == "" {
		fmt.Fprintln(os.Stderr, "ssh falso: falta YOBY_FAKESSH_HOME o el comando remoto")
		return 255
	}
	script := inv.command
	if _, err := os.Stat(filepath.Join(home, ".bashrc")); err == nil {
		script = ". ./.bashrc; " + script
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	// El yoby del target aísla sus candados (yobytest) en una carpeta
	// distinta de la del host, como otra máquina.
	if base := os.Getenv("YOBY_TEST_LOCK_BASE"); base != "" {
		cmd.Env = append(cmd.Env, "YOBY_TEST_LOCK_BASE="+base+"-target")
	}
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if v := os.Getenv("YOBY_FAKESSH_HANGUP"); v != "" && inv.kind() == "server" {
		text, touch, _ := strings.Cut(v, ":")
		return fakeSSHHangup(cmd, inv.dest, text, touch)
	}
	cut := cutKind == inv.kind()
	var stdout io.ReadCloser
	if cut {
		stdout, err = cmd.StdoutPipe()
		if err != nil {
			return 255
		}
	} else {
		cmd.Stdout = os.Stdout
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "ssh falso: %v\n", err)
		return 255
	}
	if cut {
		_, _ = io.CopyN(os.Stdout, stdout, int64(cutN))
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		fmt.Fprintf(os.Stderr, "Connection to %s closed by remote host.\n", inv.dest)
		return 255
	}
	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			return exitErr.ExitCode()
		}
		return 255
	}
	return 0
}

// fakeSSHHangup corre el servidor y pasa su salida mensaje por mensaje
// hasta la primera respuesta que contiene text, que no pasa: crea touch (si
// no es vacío), cierra la entrada del servidor, espera a que termine y sale
// con 255.
func fakeSSHHangup(cmd *exec.Cmd, dest, text, touch string) int {
	cmd.Stdin = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 255
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 255
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "ssh falso: %v\n", err)
		return 255
	}
	go func() { _, _ = io.Copy(stdin, os.Stdin) }()
	r := bufio.NewReader(stdout)
	if err := remote.SkipToMarker(r, remote.MaxNoise); err == nil {
		_, _ = io.WriteString(os.Stdout, remote.Marker)
		for {
			payload, err := remote.ReadFrame(r)
			if err != nil {
				break
			}
			if strings.Contains(string(payload), text) {
				if touch != "" {
					_ = os.WriteFile(touch, []byte("lo que el usuario dejó\n"), 0o600)
				}
				break
			}
			_ = remote.WriteFrame(os.Stdout, json.RawMessage(payload))
		}
	}
	_ = stdin.Close()
	_, _ = io.Copy(io.Discard, r)
	_ = cmd.Wait()
	fmt.Fprintf(os.Stderr, "Connection to %s closed by remote host.\n", dest)
	return 255
}

// fakeSSHForward atiende `-N -R <socket remoto>:<socket local>`: escucha en
// el socket remoto y pasa cada conexión al local. Como sshd, no borra el
// socket al terminar.
func fakeSSHForward(inv fakeSSHInvocation, cut bool, cutN int) int {
	remotePath, localPath, ok := strings.Cut(inv.remotes[0], ":")
	if !ok || !inv.flags['N'] {
		fmt.Fprintln(os.Stderr, "ssh falso: el reenvío espera -N y -R <remoto>:<local>")
		return 255
	}
	if os.Getenv("YOBY_FAKESSH_REJECT_FORWARD") == "1" {
		fmt.Fprintf(os.Stderr, "Error: remote port forwarding failed for listen path %s\n", remotePath)
		return 255
	}
	if inv.options["StreamLocalBindUnlink"] == "yes" {
		_ = os.Remove(remotePath)
	}
	ln, err := net.Listen("unix", remotePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: remote port forwarding failed for listen path %s\n", remotePath)
		return 255
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	done := make(chan int, 1)
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		<-sigs
		done <- 0
	}()
	go func() {
		served := 0
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if cut && served >= cutN {
				_ = conn.Close()
				done <- 255
				return
			}
			served++
			go func() {
				defer conn.Close()
				target, err := net.Dial("unix", localPath)
				if err != nil {
					return
				}
				defer target.Close()
				go func() { _, _ = io.Copy(target, conn) }()
				_, _ = io.Copy(conn, target)
			}()
		}
	}()
	code := <-done
	_ = ln.Close()
	return code
}

// fakeSSHEnvFor prepara un PATH aislado con el ssh falso y su entorno.
func fakeSSHEnvFor(t *testing.T) (dir string, env []string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err = os.MkdirTemp("", "fs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	bin := filepath.Join(dir, "bin")
	if _, err := buildIsolatedPath(bin, isolatedPathOpts{fakeSSH: self}); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home destino")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, []string{"PATH=" + bin, "YOBY_FAKESSH_HOME=" + home, "YOBY_FAKESSH_LOG=" + filepath.Join(dir, "ssh.log")}
}

func runFakeSSH(t *testing.T, env []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(strings.TrimPrefix(env[0], "PATH="), "ssh"), args...)
	cmd.Env = env
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), errOut.String(), code
}

func TestFakeSSH(t *testing.T) {
	dir, env := fakeSSHEnvFor(t)

	t.Run("comando corto en el home del target", func(t *testing.T) {
		out, errOut, code := runFakeSSH(t, env, "-a", "-T", "-o", "ControlPath=/tmp/x", "--", "-srv", `printf %s "$HOME"`)
		if code != 0 || out != filepath.Join(dir, "home destino") {
			t.Fatalf("código %d, salida %q, errores %q", code, out, errOut)
		}
		log, err := os.ReadFile(filepath.Join(dir, "ssh.log"))
		if err != nil || !strings.Contains(string(log), `"-srv"`) || !strings.Contains(string(log), `"ControlPath=/tmp/x"`) {
			t.Fatalf("registro = %s, %v", log, err)
		}
	})

	t.Run("servidor apagado", func(t *testing.T) {
		_, errOut, code := runFakeSSH(t, append(env, "YOBY_FAKESSH_FAIL=1"), "-T", "--", "srv", "true")
		if code != 255 || !strings.Contains(errOut, "Connection refused") {
			t.Fatalf("código %d, errores %q", code, errOut)
		}
	})

	t.Run("corte del servidor", func(t *testing.T) {
		out, _, code := runFakeSSH(t, append(env, "YOBY_FAKESSH_CUT=server:5"), "-T", "--", "srv",
			"echo "+commands.TargetServeHiddenSubcommand+"; sleep 30")
		if code != 255 || out != commands.TargetServeHiddenSubcommand[:5] {
			t.Fatalf("código %d, salida %q", code, out)
		}
	})

	t.Run("reenvío rechazado", func(t *testing.T) {
		_, errOut, code := runFakeSSH(t, append(env, "YOBY_FAKESSH_REJECT_FORWARD=1"),
			"-N", "-a", "-R", filepath.Join(dir, "r.sock")+":"+filepath.Join(dir, "l.sock"), "--", "srv")
		if code != 255 || !strings.Contains(errOut, "remote port forwarding failed") {
			t.Fatalf("código %d, errores %q", code, errOut)
		}
	})

	t.Run("proxy del reenvío", func(t *testing.T) {
		local := filepath.Join(dir, "l.sock")
		remote := filepath.Join(dir, "r.sock")
		ln, err := net.Listen("unix", local)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
			}
		}()
		cmd := exec.Command(filepath.Join(strings.TrimPrefix(env[0], "PATH="), "ssh"),
			"-N", "-a", "-o", "ControlPath=none", "-o", "StreamLocalBindUnlink=yes", "-o", "ExitOnForwardFailure=yes",
			"-R", remote+":"+local, "--", "srv")
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var conn net.Conn
		for i := 0; i < 200; i++ {
			if conn, err = net.Dial("unix", remote); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if conn == nil {
			t.Fatalf("el proxy no quedó vivo: %v", err)
		}
		if _, err := conn.Write([]byte("hola")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 4)
		if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "hola" {
			t.Fatalf("eco por el proxy = %q, %v", buf, err)
		}
		_ = conn.Close()
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		if c, err := net.Dial("unix", remote); err == nil {
			_ = c.Close()
			t.Fatal("el proxy sigue atendiendo después de cerrarlo")
		}
		if _, err := os.Lstat(remote); err != nil {
			t.Fatalf("como sshd, el socket viejo debía quedar: %v", err)
		}
	})
}
