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
		},
	})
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
func cmdFakeDocker(ts *testscript.TestScript, neg bool, args []string) {
	if neg {
		ts.Fatalf("fakedocker no admite negación (!)")
	}
	if len(args) != 1 || (args[0] != "sin-compose" && args[0] != "imagen" && args[0] != "sin-imagen") {
		ts.Fatalf("uso: fakedocker <sin-compose|imagen|sin-imagen>")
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
