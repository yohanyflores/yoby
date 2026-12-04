package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

func TestToolName(t *testing.T) {
	cases := map[string]string{
		"jq":                                "jq",
		"JQ":                                "jq",
		"aqua:zellij-org/zellij":            "zellij",
		"ubi:zellij-org/zellij[exe=zellij]": "zellij",
		"ubi:BurntSushi/ripgrep[exe=rg,matching=musl]": "ripgrep",
		"npm:@scope/Herramienta":                       "herramienta",
		"npm:prettier":                                 "prettier",
		"cargo:ripgrep":                                "ripgrep",
		"go:github.com/org/repo/cmd/tool":              "tool",
		"asdf:zellij":                                  "zellij",
		"asdf:mise-plugins/mise-zellij":                "mise-zellij",
		"vfox:version-fox/vfox-nodejs":                 "vfox-nodejs",
		"core:node":                                    "node",
		" git ":                                        "git",
	}
	for key, want := range cases {
		if got := ToolName(key); got != want {
			t.Errorf("ToolName(%q) = %q, se esperaba %q", key, got, want)
		}
	}
}

func TestToolConflicts(t *testing.T) {
	exp := []string{"git", "mise", "zellij"}
	if got := ProfileExperienceConflicts([]string{"jq", "aqua:zellij-org/zellij", "ubi:zellij-org/zellij[exe=zellij]", "GIT"}, exp); !slices.Equal(got, []string{"git", "zellij"}) {
		t.Errorf("ProfileExperienceConflicts = %v", got)
	}
	if got := ProfileExperienceConflicts([]string{"jq"}, exp); len(got) != 0 {
		t.Errorf("sin conflictos = %v", got)
	}
	if got := SharedTools([]string{"jq", "fd"}, []string{"aqua:jqlang/jq", "node"}); !slices.Equal(got, []string{"jq"}) {
		t.Errorf("SharedTools = %v", got)
	}
}

func miseLayerFixture(t *testing.T, files map[string]string) catalog.MiseLayer {
	t.Helper()
	dir := t.TempDir()
	base := map[string]string{
		"yoby.toml":                 "format = 1\n",
		"identities/dev.toml":       "",
		"projects/api/project.toml": "identities = [\"dev\"]\n",
	}
	for k, v := range files {
		base[k] = v
	}
	for rel, body := range base {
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
	id, _ := catalog.ParseID("api")
	return cat.Projects()[id].Mise()
}

func TestMissingFromLock(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"sin mise.toml", nil, nil},
		{"sin herramientas", map[string]string{"projects/api/mise.toml": "[env]\nA = \"1\"\n"}, nil},
		{"sin lockfile", map[string]string{"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\nyq = \"4\"\n"}, []string{"jq", "yq"}},
		{"herramienta agregada sin lockfile al día", map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\nyq = \"4\"\n",
			"projects/api/mise.lock": "[[tools.jq]]\nversion = \"1.7.1\"\n",
		}, []string{"yq"}},
		{"al día, con otro backend", map[string]string{
			"projects/api/mise.toml": "[tools]\n\"aqua:jqlang/jq\" = \"1.7.1\"\n",
			"projects/api/mise.lock": "[[tools.\"aqua:jqlang/jq\"]]\nversion = \"1.7.1\"\n",
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MissingFromLock(miseLayerFixture(t, c.files)); !slices.Equal(got, c.want) {
				t.Errorf("MissingFromLock = %v, se esperaba %v", got, c.want)
			}
		})
	}
}

func TestRenderWorkspaceLayer(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	proj, _ := catalog.ParseID("api")
	got := string(RenderWorkspaceLayer(ws, proj))
	want := "# Generado por yoby en cada `yoby open`: capa del workspace (ADR-0014).\n[env]\nYOBY_WORKSPACE = \"api-fix\"\nYOBY_PROJECT = \"api\"\n"
	if got != want {
		t.Errorf("config.local.toml:\n got  %q\n want %q", got, want)
	}
}

func TestAddProjectLayers(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	proj, _ := catalog.ParseID("api")
	local := RenderWorkspaceLayer(ws, proj)

	t.Run("con mise.toml y mise.lock", func(t *testing.T) {
		files := map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": "[[tools.jq]]\n",
		}
		p := projectLayersPlan(t, files)
		want := []plan.Step{
			plan.WriteBytesStep{Path: "/w/mise/config.toml", Data: []byte(files["projects/api/mise.toml"]), Perm: 0o644},
			plan.WriteBytesStep{Path: "/w/mise/mise.lock", Data: []byte(files["projects/api/mise.lock"]), Perm: 0o644},
			plan.WriteBytesStep{Path: "/w/mise/config.local.toml", Data: local, Perm: 0o644},
		}
		if !reflect.DeepEqual(p.Steps, want) {
			t.Errorf("pasos:\n got  %#v\n want %#v", p.Steps, want)
		}
	})

	t.Run("sin mise.toml: capa vacía y se borra un mise.lock viejo", func(t *testing.T) {
		p := projectLayersPlan(t, nil)
		want := []plan.Step{
			plan.WriteBytesStep{Path: "/w/mise/config.toml", Data: []byte{}, Perm: 0o644},
			plan.RemoveStep{Path: "/w/mise/mise.lock"},
			plan.WriteBytesStep{Path: "/w/mise/config.local.toml", Data: local, Perm: 0o644},
		}
		if !reflect.DeepEqual(p.Steps, want) {
			t.Errorf("pasos:\n got  %#v\n want %#v", p.Steps, want)
		}
	})

	t.Run("con mise.toml y sin mise.lock", func(t *testing.T) {
		p := projectLayersPlan(t, map[string]string{"projects/api/mise.toml": "[tasks.x]\nrun = \"true\"\n"})
		if rm, ok := p.Steps[1].(plan.RemoveStep); !ok || rm.Path != "/w/mise/mise.lock" {
			t.Errorf("se esperaba borrar el mise.lock viejo: %#v", p.Steps[1])
		}
	})
}

func projectLayersPlan(t *testing.T, files map[string]string) plan.Plan {
	t.Helper()
	dir := t.TempDir()
	base := map[string]string{
		"yoby.toml":                 "format = 1\n",
		"identities/dev.toml":       "",
		"projects/api/project.toml": "identities = [\"dev\"]\n",
	}
	for k, v := range files {
		base[k] = v
	}
	for rel, body := range base {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ws, _ := catalog.ParseID("api-fix")
	proj, _ := catalog.ParseID("api")
	var p plan.Plan
	addProjectLayers(&p, "/w", ws, cat.Projects()[proj])
	return p
}

// writeTree crea en dir los archivos indicados: un valor nil es una carpeta.
func writeTree(t *testing.T, dir string, files map[string][]byte, perms map[string]os.FileMode) {
	t.Helper()
	for rel, data := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if data == nil {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		perm := os.FileMode(0o644)
		if p, ok := perms[rel]; ok {
			perm = p
		}
		if err := os.WriteFile(full, data, perm); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, perm); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileSync(t *testing.T) {
	binary := []byte{0xff, 0xfe, 0x00, 0x01, 'x'}
	catDir := t.TempDir()
	dest := filepath.Join(t.TempDir(), "user", "profile")
	writeTree(t, catDir, map[string][]byte{
		"config.toml":   []byte("[tools]\njq = \"1.6\"\n"),
		".bashrc":       []byte("# bashrc\n"),
		".gitkeep":      []byte(""),
		"nvim/init.lua": []byte("-- nuevo\n"),
		"nvim/.gitkeep": []byte(""),
		"bin/hola":      []byte("#!/bin/sh\necho hola\n"),
		"bin/ya-no":     []byte("#!/bin/sh\n"),
		"fondo.bin":     binary,
		"era-archivo/a": []byte("a"),
		"era-carpeta":   []byte("ahora archivo"),
		"igual.txt":     []byte("igual"),
		"carpeta-vacia": nil,
	}, map[string]os.FileMode{"bin/hola": 0o755, "bin/ya-no": 0o644})
	writeTree(t, dest, map[string][]byte{
		"config.toml":    []byte("[tools]\njq = \"1.5\"\n"),
		"nvim/init.lua":  []byte("-- viejo\n"),
		"nvim/viejo.lua": []byte("-- quitar\n"),
		"bin/hola":       []byte("#!/bin/sh\necho hola\n"),
		"bin/ya-no":      []byte("#!/bin/sh\n"),
		"borrada/sub/x":  []byte("x"),
		"era-archivo":    []byte("archivo"),
		"era-carpeta/b":  []byte("b"),
		"igual.txt":      []byte("igual"),
		"quitado.txt":    []byte("q"),
	}, map[string]os.FileMode{"bin/hola": 0o644, "bin/ya-no": 0o755})
	if err := os.Symlink("igual.txt", filepath.Join(dest, "enlace")); err != nil {
		t.Fatal(err)
	}

	want, err := ObserveTree(catDir, SkipGitkeep)
	if err != nil {
		t.Fatal(err)
	}
	have, err := ObserveTree(dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	var p plan.Plan
	addProfileSync(&p, dest, want, have)

	for _, s := range p.Steps {
		if w, ok := s.(plan.WriteBytesStep); ok && filepath.Base(w.Path) == "igual.txt" {
			t.Error("un archivo igual no debe reescribirse")
		}
	}

	if err := local.NewExecutor().Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got, err := ObserveTree(dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	// El resultado es el perfil del catálogo sin sus .gitkeep, con 0755 para
	// los ejecutables y 0644 para el resto.
	expected := Tree{}
	for rel, e := range want {
		if e.Kind == EntryFile {
			e.Perm = profileFilePerm(e.Perm)
		}
		expected[rel] = e
	}
	if !reflect.DeepEqual(got, expected) {
		t.Errorf("user/profile/ después de sincronizar:\n got  %v\n want %v", treeSummary(got), treeSummary(expected))
	}
	if string(got["fondo.bin"].Data) != string(binary) {
		t.Error("el archivo binario debe copiarse idéntico")
	}
	if got["bin/hola"].Perm != 0o755 || got["bin/ya-no"].Perm != 0o644 {
		t.Errorf("permisos: bin/hola %o, bin/ya-no %o", got["bin/hola"].Perm, got["bin/ya-no"].Perm)
	}

	// Una segunda pasada no tiene nada que hacer.
	var again plan.Plan
	addProfileSync(&again, dest, want, got)
	if len(again.Steps) != 0 {
		t.Errorf("con el perfil al día no queda nada que hacer: %v", stepKinds(again))
	}
}

// PlanProfileSync crea la raíz (0700) y user/profile/ (0700) antes de copiar.
func TestPlanProfileSync(t *testing.T) {
	root := filepath.Join(t.TempDir(), "yoby")
	want := Tree{"config.toml": {Kind: EntryFile, Data: []byte("[env]\n"), Perm: 0o644}}
	have := Tree{"viejo.toml": {Kind: EntryFile, Data: []byte("x"), Perm: 0o644}}
	p := PlanProfileSync(root, want, have)
	profile := ProfileDir(root)
	var got []string
	for _, s := range p.Steps {
		switch st := s.(type) {
		case plan.MkdirStep:
			got = append(got, fmt.Sprintf("mkdir %s %o", st.Path, st.Perm))
		case plan.RemoveStep:
			got = append(got, "remove "+st.Path)
		case plan.WriteBytesStep:
			got = append(got, "write "+st.Path)
		default:
			got = append(got, fmt.Sprintf("%T", s))
		}
	}
	wantSteps := []string{
		"mkdir " + root + " 700",
		"mkdir " + profile + " 700",
		"remove " + profile + "/viejo.toml",
		"write " + profile + "/config.toml",
	}
	if !reflect.DeepEqual(got, wantSteps) {
		t.Errorf("pasos:\n got  %q\n want %q", got, wantSteps)
	}
}

func treeSummary(t Tree) []string {
	var out []string
	for _, k := range sortedKeys(t) {
		e := t[k]
		switch e.Kind {
		case EntryDir:
			out = append(out, k+"/")
		case EntryFile:
			out = append(out, k+" "+e.Perm.String())
		default:
			out = append(out, k+" (otro)")
		}
	}
	return out
}

func TestObserveTreeMissingDir(t *testing.T) {
	tree, err := ObserveTree(filepath.Join(t.TempDir(), "no-existe"), nil)
	if err != nil || len(tree) != 0 {
		t.Fatalf("ObserveTree de una carpeta que no existe = %v, %v", tree, err)
	}
}

func TestLayersPlan(t *testing.T) {
	ready := Container{ID: "c0ffee", ImageID: "sha256:actual"}
	p, ok := LayersPlan(ready, "sha256:actual")
	if !ok {
		t.Fatal("con la imagen actual se aplican las capas")
	}
	want := []plan.Step{
		plan.ExecStep{
			Container: "c0ffee", User: "yoby", WorkDir: "/workspace",
			Args: []string{"flock", "/home/yoby/.local/share/mise/.yoby-install.lock", "mise", "install", "--locked"},
		},
		plan.ExecStep{
			Container: "c0ffee", User: "yoby", WorkDir: "/workspace",
			Args: []string{"mise", "dot", "apply", "--yes", "--force"},
		},
	}
	if !reflect.DeepEqual(p.Steps, want) {
		t.Fatalf("plan de las capas:\n got  %#v\n want %#v", p.Steps, want)
	}
	if len(p.AlwaysSteps) != 0 {
		t.Error("el plan de las capas no tiene AlwaysSteps")
	}
	if _, ok := p.Steps[LayersInstallStep].(plan.ExecStep); !ok {
		t.Error("LayersInstallStep no apunta a la instalación")
	}

	if p, ok := LayersPlan(ready, "sha256:otra"); ok || len(p.Steps) != 0 {
		t.Error("con otra imagen no se aplican las capas")
	}
}

// applyUserDirs aplica, sobre una raíz temporal, los MkdirStep de user/ del
// plan y comprueba que user/mise/ y user/profile/ quedan con 0700.
func applyUserDirs(t *testing.T, p plan.Plan, rootDir string) {
	t.Helper()
	var mk plan.Plan
	found := map[string]bool{}
	for _, s := range p.Steps {
		m, ok := s.(plan.MkdirStep)
		if !ok {
			continue
		}
		if m.Path == rootDir || strings.HasPrefix(m.Path, rootDir+"/user/") {
			mk.Add(m)
		}
		if m.Path == MiseDataDir(rootDir) || m.Path == ProfileDir(rootDir) || m.Path == agentsDir(rootDir) {
			found[m.Path] = true
			if m.Perm != 0o700 {
				t.Errorf("%s debe crearse con 0700, tiene %o", m.Path, m.Perm)
			}
		}
	}
	if len(found) != 3 {
		t.Fatalf("faltan user/mise/, user/profile/ o user/agents/ en la estructura: %v", found)
	}
	if err := local.NewExecutor().Apply(context.Background(), mk); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{MiseDataDir(rootDir), ProfileDir(rootDir), agentsDir(rootDir)} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Errorf("%s quedó con %o, se esperaba 0700", dir, info.Mode().Perm())
		}
	}
}

// agentsDir es user/agents/ de una raíz (ADR-0015).
func agentsDir(rootDir string) string { return filepath.Join(rootDir, "user", "agents") }
