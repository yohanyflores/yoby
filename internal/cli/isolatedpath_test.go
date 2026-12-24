package cli_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	pathGuardMu sync.Mutex

	// defaultAllowedBinaries son los binarios del sistema permitidos en el PATH
	// aislado de las pruebas. Nunca incluye kitty ni ghostty, ni el ssh real
	// (el target remoto se prueba con el ssh falso), ni docker por defecto
	// (los tests de integración lo piden explícitamente). uname, ln y wc los
	// usan los scripts que la copia de yoby corre en el target.
	defaultAllowedBinaries = []string{
		"git",
		"ssh-agent",
		"ssh-add",
		"ssh-keygen",
		"chmod",
		"sh",
		"env",
		"cat",
		"printf",
		"mkdir",
		"rm",
		"cp",
		"mv",
		"touch",
		"sleep",
		"ls",
		"grep",
		"sed",
		"uname",
		"ln",
		"wc",
	}

	guardedTerminals = []string{"kitty", "ghostty"}

	// guardedBinaries son los binarios reales que nunca deben quedar
	// alcanzables desde el PATH aislado: las terminales y ssh.
	guardedBinaries = append(append([]string{}, guardedTerminals...), "ssh")
)

type isolatedPathOpts struct {
	yobyBin       string
	extraBinaries []string
	fakeTerminals map[string]string
	// fakeSSH es el binario de prueba que hace de ssh (fakeSSHMain); vacío,
	// no hay ssh en el PATH.
	fakeSSH string
}

// buildIsolatedPath crea una carpeta aislada con enlaces simbólicos solo a los
// binarios permitidos y a las terminales falsas indicadas, y verifica la guarda
// antes de devolverla como único valor de PATH.
func buildIsolatedPath(dir string, opts isolatedPathOpts) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir PATH aislado: %w", err)
	}

	if opts.yobyBin != "" {
		if err := os.Symlink(opts.yobyBin, filepath.Join(dir, "yoby")); err != nil && !os.IsExist(err) {
			return "", fmt.Errorf("symlink yoby: %w", err)
		}
	}

	// Resolver binarios permitidos usando el PATH del host bajo mutex para
	// evitar carreras con assertIsolatedTerminalPath en subtests paralelos.
	pathGuardMu.Lock()
	hostBinPaths := make(map[string]string)
	allBins := append([]string{}, defaultAllowedBinaries...)
	allBins = append(allBins, opts.extraBinaries...)
	for _, name := range allBins {
		if isGuardedBinary(name) {
			pathGuardMu.Unlock()
			return "", fmt.Errorf("no se permite enlazar el binario real %q en el PATH aislado", name)
		}
		if p, err := exec.LookPath(name); err == nil {
			hostBinPaths[name] = p
		}
	}
	pathGuardMu.Unlock()

	for name, realPath := range hostBinPaths {
		dst := filepath.Join(dir, name)
		if err := os.Symlink(realPath, dst); err != nil && !os.IsExist(err) {
			return "", fmt.Errorf("symlink %s -> %s: %w", name, realPath, err)
		}
	}

	if opts.fakeSSH != "" {
		if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(fakeSSHWrapper(opts.fakeSSH)), 0o755); err != nil {
			return "", fmt.Errorf("escribir el ssh falso: %w", err)
		}
	}

	for name, content := range opts.fakeTerminals {
		dst := filepath.Join(dir, name)
		if err := os.WriteFile(dst, []byte(content), 0o755); err != nil {
			return "", fmt.Errorf("escribir terminal falsa %s: %w", name, err)
		}
	}

	if err := assertIsolatedTerminalPath(dir, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// assertIsolatedTerminalPath verifica que pathEnv solo contenga carpetas dentro
// de allowedDir y que ninguna terminal (kitty o ghostty) ni ssh se resuelva
// mediante exec.LookPath o filepath.EvalSymlinks fuera de allowedDir.
func assertIsolatedTerminalPath(pathEnv, allowedDir string) error {
	allowedAbs, err := filepath.Abs(allowedDir)
	if err != nil {
		return fmt.Errorf("filepath.Abs(%q): %w", allowedDir, err)
	}
	allowedReal, err := filepath.EvalSymlinks(allowedAbs)
	if err != nil {
		return fmt.Errorf("filepath.EvalSymlinks(%q): %w", allowedAbs, err)
	}

	entries := filepath.SplitList(pathEnv)
	if len(entries) == 0 {
		return fmt.Errorf("PATH aislado vacío")
	}
	for _, entry := range entries {
		if entry == "" {
			return fmt.Errorf("PATH aislado contiene entrada vacía (directorio actual)")
		}
		entryAbs, err := filepath.Abs(entry)
		if err != nil {
			return fmt.Errorf("entrada de PATH inválida %q: %w", entry, err)
		}
		entryReal, err := filepath.EvalSymlinks(entryAbs)
		if err != nil {
			return fmt.Errorf("entrada de PATH no resoluble %q: %w", entry, err)
		}
		if !isWithinDir(allowedReal, entryReal) {
			return fmt.Errorf("PATH %q contiene directorio fuera del aislamiento %q: %q", pathEnv, allowedReal, entryReal)
		}
	}

	pathGuardMu.Lock()
	origPath, hadOrig := os.LookupEnv("PATH")
	if err := os.Setenv("PATH", pathEnv); err != nil {
		pathGuardMu.Unlock()
		return fmt.Errorf("os.Setenv(PATH): %w", err)
	}
	defer func() {
		if hadOrig {
			_ = os.Setenv("PATH", origPath)
		} else {
			_ = os.Unsetenv("PATH")
		}
		pathGuardMu.Unlock()
	}()

	for _, term := range guardedBinaries {
		found, err := exec.LookPath(term)
		if err != nil {
			continue
		}
		foundAbs, err := filepath.Abs(found)
		if err != nil {
			return fmt.Errorf("filepath.Abs(%q): %w", found, err)
		}
		if !isWithinDir(allowedAbs, foundAbs) {
			return fmt.Errorf("%q se resolvió fuera de %q: %q", term, allowedAbs, foundAbs)
		}
		realPath, err := filepath.EvalSymlinks(foundAbs)
		if err != nil {
			return fmt.Errorf("filepath.EvalSymlinks(%q): %w", foundAbs, err)
		}
		if !isWithinDir(allowedReal, realPath) {
			return fmt.Errorf("%q apunta mediante enlace simbólico fuera de %q: %q", term, allowedReal, realPath)
		}
	}
	return nil
}

func isWithinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func isGuardedBinary(name string) bool {
	for _, b := range guardedBinaries {
		if name == b {
			return true
		}
	}
	return false
}

func isGuardedTerminal(name string) bool {
	for _, t := range guardedTerminals {
		if name == t {
			return true
		}
	}
	return false
}

// fakeTerminalScript devuelve un script POSIX mínimo que registra sus
// argumentos y variables en logFile de forma atómica (tmp + mv) sin abrir ninguna ventana.
func fakeTerminalScript(name, logFile string) string {
	// Confirma el traspaso del agente como `yoby attach` (ADR-0035), para que
	// open no espere su plazo. No lo sostiene: open lo detiene al soltarlo.
	// La marca va en los argumentos (ghostty) o en la sesión de kitty, que
	// llega por la entrada (ADR-0041) y se anota con IN=.
	handoff := fmt.Sprintf(`"${YOBY_TEST_LOCK_BASE:-/tmp/yoby-%d}/locks/_agente-traspaso-$m"`, os.Getuid())
	return fmt.Sprintf(`#!/bin/sh
tmp=%q".tmp.$$"
{
  printf 'TERM=%%s\n' %q
  printf 'YOBY_WORKSPACE=%%s\n' "$YOBY_WORKSPACE"
  if [ -n "$YOBY_LANE" ]; then printf 'YOBY_LANE=%%s\n' "$YOBY_LANE"; fi
  for a in "$@"; do
    printf 'ARG=%%s\n' "$a"
  done
  while IFS= read -r l; do
    printf 'IN=%%s\n' "$l"
    case "$l" in *"'--agent-handoff' '"*)
      m=${l#*"'--agent-handoff' '"}; m=${m%%%%"'"*}; : > %s ;;
    esac
  done
} > "$tmp"
mv -f "$tmp" %q
prev=
for m in "$@"; do
  if [ "$prev" = --agent-handoff ]; then : > %s; fi
  prev=$m
done
`, logFile, name, handoff, logFile, handoff)
}

func TestIsolatedPathGuard(t *testing.T) {
	t.Run("falla con /usr/bin en PATH", func(t *testing.T) {
		dir := t.TempDir()
		pathWithUsrBin := dir + string(os.PathListSeparator) + "/usr/bin"
		if err := assertIsolatedTerminalPath(pathWithUsrBin, dir); err == nil {
			t.Fatalf("la guarda debía fallar con /usr/bin en PATH (%q)", pathWithUsrBin)
		}
	})

	t.Run("falla con terminal falsa enlazada fuera del directorio aislado", func(t *testing.T) {
		outsideDir := t.TempDir()
		outsideBin := filepath.Join(outsideDir, "real-kitty")
		if err := os.WriteFile(outsideBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		isolated := t.TempDir()
		if err := os.Symlink(outsideBin, filepath.Join(isolated, "kitty")); err != nil {
			t.Fatal(err)
		}
		if err := assertIsolatedTerminalPath(isolated, isolated); err == nil {
			t.Fatal("la guarda debía fallar cuando kitty es un enlace simbólico hacia fuera del directorio aislado")
		}
	})

	// El motor de compose no instala un runtime en el target (ADR-0013): tar y
	// gzip solo los usaba el instalador del motor anterior, y node nunca estuvo.
	t.Run("no enlaza binarios del runtime del motor anterior", func(t *testing.T) {
		isolated := t.TempDir()
		if _, err := buildIsolatedPath(isolated, isolatedPathOpts{}); err != nil {
			t.Fatalf("buildIsolatedPath: %v", err)
		}
		for _, name := range []string{"tar", "gzip", "node"} {
			if _, err := os.Lstat(filepath.Join(isolated, name)); err == nil {
				t.Errorf("el PATH aislado no debe incluir %s", name)
			}
		}
	})

	t.Run("falla si el ssh real queda alcanzable", func(t *testing.T) {
		realSSH, err := exec.LookPath("ssh")
		if err != nil {
			t.Skip("no hay ssh en el host")
		}
		isolated := t.TempDir()
		if err := os.Symlink(realSSH, filepath.Join(isolated, "ssh")); err != nil {
			t.Fatal(err)
		}
		if err := assertIsolatedTerminalPath(isolated, isolated); err == nil {
			t.Fatal("la guarda debía fallar con el ssh real enlazado en el PATH aislado")
		}
		if _, err := buildIsolatedPath(t.TempDir(), isolatedPathOpts{extraBinaries: []string{"ssh"}}); err == nil {
			t.Fatal("buildIsolatedPath debía rechazar ssh en extraBinaries")
		}
	})

	t.Run("sin el ssh real y con uname, ln, wc y el ssh falso", func(t *testing.T) {
		isolated := t.TempDir()
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := buildIsolatedPath(isolated, isolatedPathOpts{fakeSSH: self}); err != nil {
			t.Fatalf("buildIsolatedPath: %v", err)
		}
		for _, name := range []string{"uname", "ln", "wc"} {
			if _, err := os.Lstat(filepath.Join(isolated, name)); err != nil {
				t.Errorf("falta %s en el PATH aislado: %v", name, err)
			}
		}
		info, err := os.Lstat(filepath.Join(isolated, "ssh"))
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("el ssh del PATH aislado debía ser el envoltorio del falso: %v %v", info, err)
		}
		if err := assertIsolatedTerminalPath(isolated, isolated); err != nil {
			t.Fatalf("la guarda debía pasar con el ssh falso: %v", err)
		}
	})

	t.Run("falla si extraBinaries intenta enlazar kitty o ghostty", func(t *testing.T) {
		isolated := t.TempDir()
		if _, err := buildIsolatedPath(isolated, isolatedPathOpts{extraBinaries: []string{"kitty"}}); err == nil {
			t.Fatal("buildIsolatedPath debía rechazar kitty en extraBinaries")
		}
	})

	t.Run("pasa con PATH aislado y terminal falsa dentro de la carpeta", func(t *testing.T) {
		isolated := t.TempDir()
		logPath := filepath.Join(t.TempDir(), "kitty.log")
		gotPath, err := buildIsolatedPath(isolated, isolatedPathOpts{
			fakeTerminals: map[string]string{
				"kitty": fakeTerminalScript("kitty", logPath),
			},
		})
		if err != nil {
			t.Fatalf("buildIsolatedPath falló inesperadamente: %v", err)
		}
		if gotPath != isolated {
			t.Fatalf("PATH = %q, esperaba %q", gotPath, isolated)
		}
		if err := assertIsolatedTerminalPath(gotPath, isolated); err != nil {
			t.Fatalf("la guarda debía pasar con el PATH aislado: %v", err)
		}
	})
}
