package target

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/config"
)

func loadTestTarget(t *testing.T, id, content string) catalog.Target {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"yoby.toml":               "format = 1\n",
		"targets/" + id + ".toml": content,
	}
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
		t.Fatalf("catalog.Load falló: %v", err)
	}
	tid, err := catalog.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	return cat.Targets()[tid]
}

func TestResolveTarget(t *testing.T) {
	t.Run("target que es esta máquina opera local aunque declare ssh", func(t *testing.T) {
		tgt := loadTestTarget(t, "laptop", "ssh = \"laptop\"\n")
		local := config.LocalConfig{Exists: true, ThisTarget: "laptop"}

		res := Resolve(tgt, local, "/home/ana")
		if res.Kind != KindThisMachine {
			t.Fatalf("Kind = %q, esperaba %q", res.Kind, KindThisMachine)
		}
		wantRoot := "/home/ana/.local/share/yoby"
		if res.RootDir != wantRoot {
			t.Errorf("RootDir = %q, esperaba %q", res.RootDir, wantRoot)
		}
		if res.SSH != "" {
			t.Errorf("SSH = %q, esperaba vacío para máquina actual", res.SSH)
		}

		wsID, _ := catalog.ParseID("api-fix")
		identID, _ := catalog.ParseID("cliente")
		if got := res.WorkspaceDir(wsID); got != filepath.Join(wantRoot, "workspaces", "api-fix") {
			t.Errorf("WorkspaceDir = %q", got)
		}
		if got := res.SSHAgentDir(identID); got != filepath.Join(wantRoot, "user", "ssh-agents", "cliente") {
			t.Errorf("SSHAgentDir = %q", got)
		}
		if got := res.IdentityDir(identID); got != filepath.Join(wantRoot, "user", "identities", "cliente") {
			t.Errorf("IdentityDir = %q", got)
		}
	})

	t.Run("target con raíz absoluta y con ~/ personalizada", func(t *testing.T) {
		absTgt := loadTestTarget(t, "server", "root = \"/srv/yoby\"\n")
		resAbs := Resolve(absTgt, config.LocalConfig{Exists: true, ThisTarget: "server"}, "/home/ana")
		if resAbs.RootDir != "/srv/yoby" {
			t.Errorf("RootDir absoluto = %q, esperaba /srv/yoby", resAbs.RootDir)
		}

		tildeTgt := loadTestTarget(t, "laptop", "root = \"~/work/yoby\"\n")
		resTilde := Resolve(tildeTgt, config.LocalConfig{Exists: true, ThisTarget: "laptop"}, "/home/ana")
		if resTilde.RootDir != "/home/ana/work/yoby" {
			t.Errorf("RootDir con ~/ = %q, esperaba /home/ana/work/yoby", resTilde.RootDir)
		}
	})

	t.Run("mismo catálogo en otra máquina: laptop no es esta máquina y es remoto si tiene ssh", func(t *testing.T) {
		tgt := loadTestTarget(t, "laptop", "ssh = \"laptop\"\n")
		local := config.LocalConfig{Exists: true, ThisTarget: "desktop"}

		res := Resolve(tgt, local, "/home/ana")
		if res.Kind != KindRemote {
			t.Fatalf("Kind = %q, esperaba %q", res.Kind, KindRemote)
		}
		if res.SSH != "laptop" {
			t.Errorf("SSH = %q, esperaba laptop", res.SSH)
		}
	})

	t.Run("otra máquina sin alias SSH es inalcanzable y lo explica", func(t *testing.T) {
		tgt := loadTestTarget(t, "laptop", "id = \"laptop\"\n")
		local := config.LocalConfig{Exists: true, ThisTarget: "desktop"}

		res := Resolve(tgt, local, "/home/ana")
		if res.Kind != KindUnreachable {
			t.Fatalf("Kind = %q, esperaba %q", res.Kind, KindUnreachable)
		}
		if !strings.Contains(res.Reason, "laptop") || !strings.Contains(res.Reason, "SSH") {
			t.Errorf("Reason = %q debe indicar laptop y que no tiene alias SSH", res.Reason)
		}
		if strings.Contains(res.Reason, `this_target = "laptop"`) {
			t.Errorf("no debe sugerir declarar this_target cuando local.toml ya declara desktop: %q", res.Reason)
		}
	})

	t.Run("máquina actual sin declarar sugiere this_target en local.toml", func(t *testing.T) {
		tgt := loadTestTarget(t, "laptop", "id = \"laptop\"\n")
		local := config.LocalConfig{Exists: false}

		res := Resolve(tgt, local, "/home/ana")
		if res.Kind != KindUnreachable {
			t.Fatalf("Kind = %q, esperaba %q", res.Kind, KindUnreachable)
		}
		if !strings.Contains(res.Reason, `this_target = "laptop"`) || !strings.Contains(res.Reason, "local.toml") {
			t.Errorf("Reason = %q debe sugerir this_target = \"laptop\" en local.toml", res.Reason)
		}
	})
}

// Classify no expande la raíz; Expand la resuelve con el home del target, que
// en un remoto no es el del host.
func TestClassifyAndExpand(t *testing.T) {
	cases := []struct {
		name     string
		id       string
		toml     string
		local    config.LocalConfig
		kind     Kind
		home     string
		wantRoot string
	}{
		{"máquina actual", "laptop", "", config.LocalConfig{Exists: true, ThisTarget: "laptop"}, KindThisMachine, "/home/ana", "/home/ana/.local/share/yoby"},
		{"remoto con el home del target", "server", "ssh = \"srv\"\nroot = \"~/datos/../yoby\"\n", config.LocalConfig{Exists: true, ThisTarget: "laptop"}, KindRemote, "/home/bea", "/home/bea/yoby"},
		{"remoto con raíz absoluta", "server", "ssh = \"srv\"\nroot = \"/srv/yoby/\"\n", config.LocalConfig{Exists: true, ThisTarget: "laptop"}, KindRemote, "/home/bea", "/srv/yoby"},
		{"inalcanzable sin raíz", "server", "", config.LocalConfig{Exists: true, ThisTarget: "laptop"}, KindUnreachable, "/home/bea", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tgt := loadTestTarget(t, c.id, c.toml)
			classified := Classify(tgt, c.local)
			if classified.Kind != c.kind {
				t.Fatalf("Kind = %q, esperaba %q", classified.Kind, c.kind)
			}
			if classified.RootDir != "" {
				t.Errorf("Classify no debe resolver la raíz: %q", classified.RootDir)
			}
			expanded := classified.Expand(c.home)
			if expanded.RootDir != c.wantRoot {
				t.Errorf("RootDir = %q, esperaba %q", expanded.RootDir, c.wantRoot)
			}
			if expanded.Kind != c.kind || expanded.SSH != classified.SSH || expanded.Reason != classified.Reason {
				t.Errorf("Expand cambió la clasificación: %+v → %+v", classified, expanded)
			}
			if got := Resolve(tgt, c.local, c.home); got.RootDir != c.wantRoot || got.Kind != c.kind {
				t.Errorf("Resolve = %+v, debe equivaler a Classify + Expand", got)
			}
		})
	}
}
