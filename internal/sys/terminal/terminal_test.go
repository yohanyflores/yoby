package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// assertIsolatedPath verifica la misma guarda de la tarea 1.4:
// el PATH solo contiene allowedDir y ninguna terminal (kitty/ghostty) se resuelve
// por exec.LookPath o filepath.EvalSymlinks fuera de allowedDir.
func assertIsolatedPath(t *testing.T, allowedDir string) {
	t.Helper()

	allowedAbs, err := filepath.Abs(allowedDir)
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	allowedReal, err := filepath.EvalSymlinks(allowedAbs)
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks: %v", err)
	}

	pathEnv := os.Getenv("PATH")
	entries := filepath.SplitList(pathEnv)
	if len(entries) != 1 {
		t.Fatalf("PATH debe tener exactamente 1 entrada aislada, obtuvo %q", pathEnv)
	}
	entryReal, err := filepath.EvalSymlinks(entries[0])
	if err != nil || entryReal != allowedReal {
		t.Fatalf("PATH %q no coincide con el directorio aislado %q (err=%v)", pathEnv, allowedReal, err)
	}

	for _, name := range []string{"kitty", "ghostty"} {
		found, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		realPath, err := filepath.EvalSymlinks(found)
		if err != nil {
			t.Fatalf("EvalSymlinks(%q): %v", found, err)
		}
		rel, err := filepath.Rel(allowedReal, realPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			t.Fatalf("la terminal %q se resolvió fuera de %q: %q", name, allowedReal, realPath)
		}
	}
}

func TestDetectAndLaunchFakeTerminalsInIsolatedPath(t *testing.T) {
	sleepPath, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatalf("sleep no encontrado en el sistema: %v", err)
	}

	isolatedDir := t.TempDir()
	// Solo enlazamos sleep (nunca /usr/bin ni terminales reales).
	if err := os.Symlink(sleepPath, filepath.Join(isolatedDir, "sleep")); err != nil {
		t.Fatal(err)
	}

	logDir := t.TempDir()
	for _, name := range []string{"kitty", "ghostty"} {
		logFile := filepath.Join(logDir, name+".log")
		pidFile := filepath.Join(logDir, name+".pid")
		// El script escribe PID, YOBY_WORKSPACE y argumentos y duerme 30s para
		// demostrar que Launch no espera a que la ventana termine.
		// También anota su entrada, línea por línea (la sesión de kitty).
		script := fmt.Sprintf("#!/bin/sh\necho \"$$\" > %q\n{\n  printf 'YOBY_WORKSPACE=%%s\\n' \"$YOBY_WORKSPACE\"\n  for a in \"$@\"; do\n    printf 'ARG=%%s\\n' \"$a\"\n  done\n  while IFS= read -r l; do\n    printf 'IN=%%s\\n' \"$l\"\n  done\n  printf 'FIN\\n'\n} > %q\nexec sleep 30\n", pidFile, logFile)
		if err := os.WriteFile(filepath.Join(isolatedDir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		pFile := pidFile
		t.Cleanup(func() {
			if raw, err := os.ReadFile(pFile); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		})
	}

	t.Setenv("PATH", isolatedDir)
	assertIsolatedPath(t, isolatedDir)

	inst := Detect()
	if inst.KittyPath != filepath.Join(isolatedDir, "kitty") {
		t.Fatalf("KittyPath = %q, esperaba %q", inst.KittyPath, filepath.Join(isolatedDir, "kitty"))
	}
	if inst.GhosttyPath != filepath.Join(isolatedDir, "ghostty") {
		t.Fatalf("GhosttyPath = %q, esperaba %q", inst.GhosttyPath, filepath.Join(isolatedDir, "ghostty"))
	}

	cases := []struct {
		name    string
		bin     string
		args    []string
		stdin   string
		logFile string
	}{
		{
			name:    "kitty",
			bin:     inst.KittyPath,
			args:    []string{"--session", "-"},
			stdin:   "os_window_class dev.yoby.ws-api-fix\nlaunch '/abs/yoby' 'attach' 'api-fix'\n",
			logFile: filepath.Join(logDir, "kitty.log"),
		},
		{
			name:    "ghostty",
			bin:     inst.GhosttyPath,
			args:    []string{"--class=dev.yoby.ws-api-fix", "--title=yoby · api-fix", "-e", "/abs/yoby", "attach", "api-fix"},
			logFile: filepath.Join(logDir, "ghostty.log"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertIsolatedPath(t, isolatedDir)
			start := time.Now()
			if err := Launch(tc.bin, tc.args, map[string]string{"YOBY_WORKSPACE": "api-fix"}, tc.stdin); err != nil {
				t.Fatalf("Launch(%s) falló: %v", tc.name, err)
			}
			// Debe regresar de inmediato sin esperar el sleep 30.
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("Launch(%s) tardó %v; no debe esperar al proceso lanzado", tc.name, elapsed)
			}

			var content string
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if data, err := os.ReadFile(tc.logFile); err == nil && strings.Contains(string(data), "FIN") {
					content = string(data)
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if content == "" {
				t.Fatalf("la terminal falsa %s no escribió su registro en %s", tc.name, tc.logFile)
			}
			if !strings.Contains(content, "YOBY_WORKSPACE=api-fix") {
				t.Errorf("registro de %s sin YOBY_WORKSPACE=api-fix:\n%s", tc.name, content)
			}
			for _, arg := range tc.args {
				if !strings.Contains(content, "ARG="+arg) {
					t.Errorf("registro de %s sin argumento %q:\n%s", tc.name, arg, content)
				}
			}
			// La entrada llega entera; sin ella, /dev/null.
			var in strings.Builder
			for _, l := range strings.Split(content, "\n") {
				if v, ok := strings.CutPrefix(l, "IN="); ok {
					in.WriteString(v + "\n")
				}
			}
			if in.String() != tc.stdin {
				t.Errorf("entrada de %s = %q, esperaba %q", tc.name, in.String(), tc.stdin)
			}
		})
	}
}

// Una entrada que no cabe en el tubo sin lector no lanza nada.
func TestLaunchRejectsLongStdin(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := Launch("/nonexistent/kitty", []string{"--session", "-"}, nil, strings.Repeat("x", maxStdin+1))
	if err == nil || !strings.Contains(err.Error(), "máximo") {
		t.Fatalf("err = %v", err)
	}
}
