package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

// El puerto local expande la raíz con el home del usuario y describe la
// máquina actual (design.md decisión 1).
func TestLocalTargetConnect(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cat := writeTestCatalog(t, map[string]string{
		"targets/laptop.toml": "id = \"laptop\"\nroot = \"~/datos/../yoby\"\n",
	})
	id, _ := catalog.ParseID("laptop")
	classified := target.Classify(cat.Targets()[id], config.LocalConfig{Exists: true, ThisTarget: "laptop"})
	if classified.RootDir != "" {
		t.Fatalf("la clasificación no debe resolver la raíz: %q", classified.RootDir)
	}
	port, resolved, err := connectTarget(classified, localTarget{info: targetInfo{UID: 1234, GID: 5678}})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "yoby"); resolved.RootDir != want {
		t.Errorf("RootDir = %q, esperaba %q", resolved.RootDir, want)
	}
	info := port.Info()
	if info.Home != home || info.UID != 1234 || info.GID != 5678 || info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Errorf("Info = %+v", info)
	}
	if port.TempDir() != os.TempDir() {
		t.Errorf("TempDir = %q", port.TempDir())
	}
}

func writeTestCatalog(t *testing.T, files map[string]string) catalog.Catalog {
	t.Helper()
	dir := t.TempDir()
	files["yoby.toml"] = "format = 1\n"
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// Las lecturas del puerto local conservan lo que hacían las funciones que
// reemplazan.
func TestLocalTargetObservations(t *testing.T) {
	port := localTarget{}

	t.Run("Stat sigue enlaces y devuelve el error del sistema", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "enlace")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		st, err := port.Stat(link)
		if err != nil || !st.IsDir || st.Perm != 0o750 {
			t.Fatalf("Stat = %+v, %v", st, err)
		}
		if _, err := port.Stat(filepath.Join(dir, "falta")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat de una ruta ausente = %v", err)
		}
	})

	t.Run("registro de la experiencia", func(t *testing.T) {
		ws := t.TempDir()
		if data, err := port.ReadExperienceRecord(ws); data != nil || err != nil {
			t.Fatalf("sin .yoby/ = %q, %v", data, err)
		}
		if err := os.Mkdir(filepath.Join(ws, ".yoby"), 0o755); err != nil {
			t.Fatal(err)
		}
		if data, err := port.ReadExperienceRecord(ws); data != nil || err != nil {
			t.Fatalf("sin experience.json = %q, %v", data, err)
		}
		if err := os.WriteFile(filepath.Join(ws, ".yoby", "experience.json"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if data, err := port.ReadExperienceRecord(ws); string(data) != "{}\n" || err != nil {
			t.Fatalf("con experience.json = %q, %v", data, err)
		}

		other := t.TempDir()
		if err := os.Symlink(t.TempDir(), filepath.Join(other, ".yoby")); err != nil {
			t.Fatal(err)
		}
		if _, err := port.ReadExperienceRecord(other); !errors.Is(err, errExperienceManagementDir) {
			t.Fatalf(".yoby/ fuera del workspace = %v, esperaba errExperienceManagementDir", err)
		}
		if dir, err := port.ExperienceDir(other); dir != "" || err == nil {
			t.Fatalf("ExperienceDir de .yoby/ fuera del workspace = %q, %v", dir, err)
		}
	})

	t.Run("fuente de un montaje", func(t *testing.T) {
		base := t.TempDir()
		real := filepath.Join(base, "repositories")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(base, "alias")
		if err := os.Symlink(real, alias); err != nil {
			t.Fatal(err)
		}
		if ok, _ := port.MountMatches(alias, real); !ok {
			t.Error("un enlace a la misma carpeta debe coincidir")
		}
		if ok, _ := port.MountMatches(base, real); ok {
			t.Error("otra carpeta no debe coincidir")
		}
		gone := filepath.Join(base, "borrada")
		if ok, _ := port.MountMatches(gone+"/", gone); !ok {
			t.Error("si las dos faltan, coincide la misma ruta literal")
		}
		if ok, _ := port.MountMatches(filepath.Join(base, "otra-borrada"), gone); ok {
			t.Error("si las dos faltan, otra ruta no coincide")
		}
	})

	t.Run("identidad de una carpeta", func(t *testing.T) {
		dir := t.TempDir()
		id, known, err := port.DirIdentity(dir)
		if err != nil || !known || id == "" {
			t.Fatalf("DirIdentity = %q, %v, %v", id, known, err)
		}
		file := filepath.Join(dir, "archivo")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := port.DirIdentity(file); err == nil {
			t.Error("un archivo no es una carpeta")
		}
		if _, _, err := port.DirIdentity(filepath.Join(dir, "falta")); err == nil {
			t.Error("una carpeta ausente debe fallar")
		}
	})

	t.Run("docker exec ausente se informa como errNoDockerExec", func(t *testing.T) {
		if _, err := port.DockerExec(context.Background(), "c", "u", "", nil); !errors.Is(err, errNoDockerExec) {
			t.Fatalf("DockerExec sin ejecutor = %v", err)
		}
	})
}

// Los candados del puerto local son los de hoy: el del workspace no espera.
func TestLocalTargetLocks(t *testing.T) {
	setupIsolatedEnv(t)
	base := filepath.Join(t.TempDir(), "runtime")
	port := localTarget{info: targetInfo{UID: os.Getuid()}, workspaceLockBase: base}
	release, err := port.LockWorkspace("yoby-1-api")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.LockWorkspace("yoby-1-api"); !isCode(err, "workspace.busy") {
		t.Fatalf("segundo candado del workspace = %v, esperaba workspace.busy", err)
	}
	release()
	again, err := port.LockWorkspace("yoby-1-api")
	if err != nil {
		t.Fatalf("después de soltarlo = %v", err)
	}
	again()

	shared, err := port.LockShared(context.Background(), "/srv/yoby", profileLockName)
	if err != nil {
		t.Fatal(err)
	}
	shared()
}

func isCode(err error, code string) bool {
	typed, ok := AsError(err)
	return ok && typed.Code == code
}

// El puerto local aplica con el aplicador inyectado.
func TestLocalTargetApply(t *testing.T) {
	applier := &openRecordingApplier{}
	port := localTarget{applier: applier}
	var p plan.Plan
	p.Add(plan.MkdirStep{Path: "/x", Perm: 0o700})
	if err := port.Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if len(applier.plans) != 1 {
		t.Fatalf("planes aplicados = %d", len(applier.plans))
	}
}

// Un origen local relativo se resuelve contra la carpeta actual que se le
// pasa; uno dentro de workspaces/ se rechaza.
func TestResolveCloneOriginsWith(t *testing.T) {
	root := t.TempDir()
	cat := writeTestCatalog(t, map[string]string{
		"projects/api/project.toml": "id = \"api\"\n\n[[repositories]]\nurl = \"../origen\"\n\n[[repositories]]\nname = \"ws\"\nurl = \"" + filepath.Join(root, "workspaces", "x") + "\"\n",
	})
	id, _ := catalog.ParseID("api")
	repos := cat.Projects()[id].Repositories()
	identity := func(p string) (string, error) { return filepath.Clean(p), nil }

	origins, err := resolveCloneOriginsWith(clonesOf(repos, func(name string) bool { return name != "ws" }), root,
		func() (string, error) { return "/home/ana/src", nil }, identity)
	if err != nil {
		t.Fatal(err)
	}
	if got := origins[repos[0].Name()]; got != "/home/ana/src/../origen" {
		t.Errorf("origen relativo = %q", got)
	}
	_, err = resolveCloneOriginsWith(clonesOf(repos, func(string) bool { return true }), root,
		func() (string, error) { return "/home/ana/src", nil }, identity)
	if !errors.Is(err, errOriginInWorkspaces) {
		t.Fatalf("origen dentro de workspaces/ = %v", err)
	}
}
