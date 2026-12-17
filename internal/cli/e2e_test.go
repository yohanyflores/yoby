package cli_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/yohanyflores/yoby/internal/experience"
)

func TestE2E(t *testing.T) {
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
					"XDG_CONFIG_HOME", "HOME", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "PATH":
					continue
				default:
					filtered = append(filtered, kv)
				}
			}

			isolatedBinDir := filepath.Join(env.WorkDir, "bin")
			pathVal, err := buildIsolatedPath(isolatedBinDir, isolatedPathOpts{yobyBin: binPath})
			if err != nil {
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
			)
			env.Vars = filtered
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"exitcode":   cmdExitCode,
			"faketerm":   cmdFakeTerm,
			"fakedocker": cmdFakeDocker,
			"privdir":    cmdPrivDir,
		},
	})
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
info) echo 29.10.0; exit 0 ;;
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
