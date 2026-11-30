package target

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

func TestResolveRuntimePathsAndUnsupportedArch(t *testing.T) {
	spec := DefaultRuntimeSpec()

	t.Run("amd64 y x86_64 resuelven a x64", func(t *testing.T) {
		for _, arch := range []string{"amd64", "x86_64"} {
			paths, art, err := ResolveRuntimePaths("/root/yoby", arch, spec)
			if err != nil {
				t.Fatalf("ResolveRuntimePaths(%q) falló: %v", arch, err)
			}
			wantNodeDir := filepath.Join("/root/yoby/user/runtime", "node-v"+PinnedNodeVersion+"-linux-x64")
			if paths.NodeDir != wantNodeDir {
				t.Errorf("NodeDir = %q, esperaba %q", paths.NodeDir, wantNodeDir)
			}
			if paths.NodeBin != filepath.Join(wantNodeDir, "bin", "node") {
				t.Errorf("NodeBin = %q inesperado", paths.NodeBin)
			}
			wantCLIDir := filepath.Join("/root/yoby/user/runtime", "devcontainer-cli-"+PinnedCLIVersion)
			if paths.CLIDir != wantCLIDir {
				t.Errorf("CLIDir = %q, esperaba %q", paths.CLIDir, wantCLIDir)
			}
			if paths.CLIScript != filepath.Join(wantCLIDir, "package", "devcontainer.js") {
				t.Errorf("CLIScript = %q inesperado", paths.CLIScript)
			}
			if !strings.Contains(art.URL, "linux-x64.tar.gz") {
				t.Errorf("URL inesperada para x64: %q", art.URL)
			}
		}
	})

	t.Run("arm64 y aarch64 resuelven a arm64", func(t *testing.T) {
		for _, arch := range []string{"arm64", "aarch64"} {
			paths, art, err := ResolveRuntimePaths("/root/yoby", arch, spec)
			if err != nil {
				t.Fatalf("ResolveRuntimePaths(%q) falló: %v", arch, err)
			}
			if !strings.HasSuffix(paths.NodeDir, "-linux-arm64") {
				t.Errorf("NodeDir = %q, esperaba sufijo -linux-arm64", paths.NodeDir)
			}
			if !strings.Contains(art.URL, "linux-arm64.tar.gz") {
				t.Errorf("URL inesperada para arm64: %q", art.URL)
			}
		}
	})

	t.Run("arquitectura sin runtime falla con UnsupportedArchError indicando las soportadas", func(t *testing.T) {
		_, _, err := ResolveRuntimePaths("/root/yoby", "riscv64", spec)
		if err == nil {
			t.Fatal("esperaba error para riscv64")
		}
		var archErr *UnsupportedArchError
		if !errors.As(err, &archErr) {
			t.Fatalf("esperaba *UnsupportedArchError, obtuvo %T: %v", err, err)
		}
		msg := err.Error()
		for _, want := range []string{"riscv64", "x86_64", "aarch64"} {
			if !strings.Contains(msg, want) {
				t.Errorf("mensaje %q debe mencionar %q", msg, want)
			}
		}
	})
}

func TestPlanRuntimeInstall(t *testing.T) {
	spec := DefaultRuntimeSpec()
	paths, nodeArt, err := ResolveRuntimePaths("/root/yoby", "amd64", spec)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("runtime ya instalado no planifica nada", func(t *testing.T) {
		steps, needs := PlanRuntimeInstall(paths, RuntimeState{NodeInstalled: true, CLIInstalled: true}, spec, nodeArt, "/cache")
		if needs {
			t.Fatal("needsInstall = true, esperaba false")
		}
		if len(steps) != 0 {
			t.Fatalf("esperaba 0 pasos, obtuvo %d: %#v", len(steps), steps)
		}
	})

	t.Run("sin runtime planifica mkdir, node y cli sin ningún RemoveStep sobre otras versiones", func(t *testing.T) {
		steps, needs := PlanRuntimeInstall(paths, RuntimeState{}, spec, nodeArt, "/cache")
		if !needs {
			t.Fatal("needsInstall = false, esperaba true")
		}
		if len(steps) != 3 {
			t.Fatalf("esperaba 3 pasos (mkdir + node + cli), obtuvo %d: %#v", len(steps), steps)
		}
		if steps[0].Kind() != plan.KindMkdir {
			t.Errorf("paso 0 = %s, esperaba mkdir", steps[0].Kind())
		}
		nodeStep, ok := steps[1].(plan.RuntimeInstallStep)
		if !ok || nodeStep.Name != "node" || nodeStep.StripComponents != 1 || nodeStep.DestDir != paths.NodeDir {
			t.Errorf("paso 1 inesperado: %#v", steps[1])
		}
		cliStep, ok := steps[2].(plan.RuntimeInstallStep)
		if !ok || cliStep.Name != "devcontainer-cli" || cliStep.StripComponents != 0 || cliStep.DestDir != paths.CLIDir {
			t.Errorf("paso 2 inesperado: %#v", steps[2])
		}
		for _, s := range steps {
			if s.Kind() == plan.KindRemove {
				t.Errorf("el plan del runtime nunca debe eliminar versiones existentes: %#v", s)
			}
		}
	})

	t.Run("otra versión ya instalada solo instala la pieza faltante en su propia carpeta", func(t *testing.T) {
		steps, needs := PlanRuntimeInstall(paths, RuntimeState{NodeInstalled: true, CLIInstalled: false}, spec, nodeArt, "/cache")
		if !needs {
			t.Fatal("needsInstall = false, esperaba true")
		}
		if len(steps) != 2 {
			t.Fatalf("esperaba 2 pasos (mkdir + cli), obtuvo %d", len(steps))
		}
		cliStep, ok := steps[1].(plan.RuntimeInstallStep)
		if !ok || cliStep.Name != "devcontainer-cli" {
			t.Errorf("paso 1 inesperado: %#v", steps[1])
		}
	})
}
