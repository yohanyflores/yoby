package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Salidas con la forma documentada (fuentes en engine.go); las versiones son
// ilustrativas.
const (
	dockerSecOpts   = `["name=apparmor","name=seccomp,profile=builtin","name=cgroupns"]`
	rootlessSecOpts = `["name=seccomp,profile=builtin","name=rootless","name=cgroupns"]`
	podmanSecOpts   = `["name=seccomp,profile=default","name=selinux"]`
	dockerComps     = `[{"Name":"Engine","Version":"29.1.3","Details":{"ApiVersion":"1.52"}},{"Name":"containerd","Version":"v2.2.0"},{"Name":"runc","Version":"1.3.4"},{"Name":"docker-init","Version":"0.19.0"}]`
	podmanComps     = `[{"Name":"Podman Engine","Version":"5.7.1","Details":{"KernelVersion":"6.17.0"}},{"Name":"Conmon","Version":"conmon version 2.1.13"},{"Name":"OCI Runtime (crun)","Version":"crun version 1.25"}]`
)

func TestEngineParsers(t *testing.T) {
	for _, tc := range []struct {
		out  string
		want bool
	}{{dockerSecOpts, false}, {rootlessSecOpts, true}, {`["name=rootlessness"]`, false}, {"null", false}} {
		got, err := RootlessFromSecurityOptions(tc.out + "\n")
		if err != nil || got != tc.want {
			t.Errorf("rootless(%s) = %v, %v; esperaba %v", tc.out, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		out  string
		want bool
	}{{dockerComps, false}, {podmanComps, true}, {"null", false}} {
		got, err := PodmanFromComponents(tc.out + "\n")
		if err != nil || got != tc.want {
			t.Errorf("podman(%s) = %v, %v; esperaba %v", tc.out, got, err, tc.want)
		}
	}
	if _, err := RootlessFromSecurityOptions("29.10.0"); err == nil {
		t.Error("una salida que no es JSON debía fallar")
	}
}

// engineFake deja un docker en el PATH (aislado) que responde las dos
// consultas de CheckEngine.
func engineFake(t *testing.T, secOpts, comps string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1 $3\" in\n" +
		"'info {{json .SecurityOptions}}') echo '" + secOpts + "' ;;\n" +
		"'version {{json .Server.Components}}') echo '" + comps + "' ;;\n" +
		"*) echo \"inesperado: $*\" >&2; exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestCheckEngine(t *testing.T) {
	ctx := context.Background()
	t.Run("Docker normal", func(t *testing.T) {
		engineFake(t, dockerSecOpts, dockerComps)
		if err := CheckEngine(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Docker rootless", func(t *testing.T) {
		engineFake(t, rootlessSecOpts, dockerComps)
		if err := CheckEngine(ctx); !errors.Is(err, ErrUnsupportedEngine) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("Podman con root", func(t *testing.T) {
		engineFake(t, podmanSecOpts, podmanComps)
		if err := CheckEngine(ctx); !errors.Is(err, ErrUnsupportedEngine) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("consulta que falla", func(t *testing.T) {
		engineFake(t, dockerSecOpts, dockerComps)
		t.Setenv("PATH", t.TempDir())
		if err := CheckEngine(ctx); err == nil || errors.Is(err, ErrUnsupportedEngine) {
			t.Fatalf("err = %v", err)
		}
	})
}
