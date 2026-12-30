package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
	"github.com/yohanyflores/yoby/internal/target"
)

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

// «Dirección de la base» y «Proyecto sin servicios»: la contraseña va en una
// capa aparte, 0600, que solo está mientras el proyecto declara servicios.
func TestServicesLayer(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	secret := NewServicesSecret()
	want := "[env]\nYOBY_PASSWORD = \"" + secret.Password + "\"\n"
	if got := string(RenderServicesLayer(secret)); !strings.HasSuffix(got, want) {
		t.Errorf("capa = %q", got)
	}
	p := PlanServicesSecret("/r", ws, secret, false)
	if w, ok := p.Steps[len(p.Steps)-1].(plan.AnchoredWriteStep); !ok || w.Rel != "workspaces/api-fix/mise/conf.d/00-yoby.toml" || w.Perm != 0o600 {
		t.Errorf("escribe %+v", p.Steps)
	}
	p = PlanServicesLayerRemove("/r", ws)
	if r, ok := p.Steps[len(p.Steps)-1].(plan.AnchoredRemoveStep); !ok || r.Rel != "workspaces/api-fix/mise/conf.d/00-yoby.toml" {
		t.Errorf("quita %+v", p.Steps)
	}
	if strings.Contains(string(RenderWorkspaceLayer(ws, ws)), "YOBY_PASSWORD") {
		t.Error("la capa del workspace no lleva la contraseña")
	}
}

func TestAddProjectLayers(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	proj, _ := catalog.ParseID("api")
	local := RenderWorkspaceLayer(ws, proj)

	const m = "workspaces/api-fix/mise/"
	t.Run("con mise.toml y mise.lock", func(t *testing.T) {
		files := map[string]string{
			"projects/api/mise.toml": "[tools]\njq = \"1.7.1\"\n",
			"projects/api/mise.lock": "[[tools.jq]]\n",
		}
		p := projectLayersPlan(t, files)
		want := []plan.Step{
			plan.AnchoredMkdirStep{Root: "/r", Rel: "workspaces/api-fix/mise", Perm: 0o755},
			plan.AnchoredWriteStep{Root: "/r", Rel: m + "config.toml", Data: []byte(files["projects/api/mise.toml"]), Perm: 0o644},
			plan.AnchoredWriteStep{Root: "/r", Rel: m + "mise.lock", Data: []byte(files["projects/api/mise.lock"]), Perm: 0o644},
			plan.AnchoredWriteStep{Root: "/r", Rel: m + "config.local.toml", Data: local, Perm: 0o644},
		}
		if !reflect.DeepEqual(p.Steps, want) {
			t.Errorf("pasos:\n got  %#v\n want %#v", p.Steps, want)
		}
	})

	t.Run("sin mise.toml: capa vacía y se borra un mise.lock viejo", func(t *testing.T) {
		p := projectLayersPlan(t, nil)
		want := []plan.Step{
			plan.AnchoredMkdirStep{Root: "/r", Rel: "workspaces/api-fix/mise", Perm: 0o755},
			plan.AnchoredWriteStep{Root: "/r", Rel: m + "config.toml", Data: []byte{}, Perm: 0o644},
			plan.AnchoredRemoveStep{Root: "/r", Rel: m + "mise.lock"},
			plan.AnchoredWriteStep{Root: "/r", Rel: m + "config.local.toml", Data: local, Perm: 0o644},
		}
		if !reflect.DeepEqual(p.Steps, want) {
			t.Errorf("pasos:\n got  %#v\n want %#v", p.Steps, want)
		}
	})

	t.Run("con mise.toml y sin mise.lock", func(t *testing.T) {
		p := projectLayersPlan(t, map[string]string{"projects/api/mise.toml": "[tasks.x]\nrun = \"true\"\n"})
		if rm, ok := p.Steps[2].(plan.AnchoredRemoveStep); !ok || rm.Rel != m+"mise.lock" {
			t.Errorf("se esperaba borrar el mise.lock viejo: %#v", p.Steps[2])
		}
	})
}

// layerSummary resume los pasos anclados de un plan de capas.
func layerSummary(p plan.Plan) []string {
	var got []string
	for _, s := range p.Steps {
		switch st := s.(type) {
		case plan.AnchoredMkdirStep:
			got = append(got, "mkdir "+st.Rel)
		case plan.AnchoredWriteStep:
			got = append(got, fmt.Sprintf("write %s %o", st.Rel, st.Perm))
		case plan.AnchoredRemoveStep:
			got = append(got, "remove "+st.Rel)
		default:
			got = append(got, fmt.Sprintf("%T", s))
		}
	}
	return got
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
	addProjectLayers(&p, "/r", ws, proj, ManualProjectMise(cat.Projects()[proj]))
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

// PlanProfileSync crea la raíz (0700), declara su formato sin reemplazar otra
// declaración y crea user/profile/ (0700) antes de copiar.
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
		case plan.WriteFileStep:
			got = append(got, fmt.Sprintf("format %s %o %v", st.Path, st.Perm, st.IfMissing))
		default:
			got = append(got, fmt.Sprintf("%T", s))
		}
	}
	wantSteps := []string{
		"mkdir " + root + " 700",
		"format " + root + "/yoby.toml 600 true",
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

// applyUserDirs aplica, sobre la raíz temporal de resolved, los MkdirStep de
// user/ del plan y comprueba que user/mise/, user/profile/, user/agents/,
// user/home/, user/identity-home/, y las carpetas del perfil y de su agente
// SSH quedan con 0700 (ADR-0022 y ADR-0032).
func applyUserDirs(t *testing.T, p plan.Plan, resolved target.Resolved, identityID catalog.ID) {
	t.Helper()
	rootDir := resolved.RootDir
	want := []string{
		MiseDataDir(rootDir),
		ProfileDir(rootDir),
		agentsDir(rootDir),
		resolved.IdentityDir(identityID),
		resolved.SSHAgentDir(identityID),
		UserHomeDir(rootDir),
		IdentityHomesDir(rootDir),
		IdentityHomeDir(rootDir, identityID),
	}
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
		if slices.Contains(want, m.Path) {
			found[m.Path] = true
			if m.Perm != 0o700 {
				t.Errorf("%s debe crearse con 0700, tiene %o", m.Path, m.Perm)
			}
		}
	}
	if len(found) != len(want) {
		t.Fatalf("faltan carpetas de user/ en la estructura: esperaba %v, obtuvo %v", want, found)
	}
	if err := local.NewExecutor().Apply(context.Background(), mk); err != nil {
		t.Fatal(err)
	}
	for _, dir := range want {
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

const importURL = "git@example.com:org/api.git"

// importProject carga el proyecto api (principal api) con el TOML manual y el
// cuerpo del registro de importación dados; vacío significa que no existe.
func importProject(t *testing.T, manual, record, lock string) catalog.Project {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]byte{
		"yoby.toml":                 []byte("format = 1\n"),
		"identities/dev.toml":       []byte(""),
		"projects/api/project.toml": []byte("identities = [\"dev\"]\nrepositories = [{ url = \"" + importURL + "\" }]\n"),
	}
	if manual != "" {
		files["projects/api/mise.toml"] = []byte(manual)
	}
	if lock != "" {
		files["projects/api/mise.lock"] = []byte(lock)
	}
	if record != "" {
		files["projects/api/mise-imports.toml"] = []byte("format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
			catalog.URLFingerprint(importURL) + "\"\nfile = \"mise.toml\"\n\n" + record)
	}
	writeTree(t, dir, files, nil)
	cat, err := catalog.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := catalog.ParseID("api")
	return cat.Projects()[id]
}

func composeImport(t *testing.T, proj catalog.Project, unavailable map[string]bool) catalog.EffectiveProjectMise {
	t.Helper()
	eff, err := catalog.ComposeProjectMise(proj, unavailable, RenderImportedTask("api"))
	if err != nil {
		t.Fatal(err)
	}
	return eff
}

// "Lockfile al día" con herramientas importadas y el aviso por solapamiento
// del perfil con una herramienta importada.
func TestMissingFromLockWithImport(t *testing.T) {
	proj := importProject(t, "[tools]\njq = \"1.7.1\"\n", "[tools]\nnode = \"22\"\n", "[[tools.jq]]\nversion = \"1.7.1\"\n")
	layer := composeImport(t, proj, nil).Layer()
	if got := MissingFromLock(layer); !slices.Equal(got, []string{"node"}) {
		t.Errorf("MissingFromLock = %v", got)
	}
	if got := SharedTools([]string{"fd", "Node"}, layer.Config().Tools()); !slices.Equal(got, []string{"node"}) {
		t.Errorf("SharedTools = %v", got)
	}
	onlyImport := composeImport(t, importProject(t, "", "[tools]\nnode = \"22\"\n", ""), nil).Layer()
	if got := MissingFromLock(onlyImport); !slices.Equal(got, []string{"node"}) {
		t.Errorf("sin lockfile, MissingFromLock = %v", got)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{"a": "'a'", "": "''", "it's": `'it'\''s'`, "$HOME x": "'$HOME x'"} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

func TestRenderImportedTask(t *testing.T) {
	proj := importProject(t, "", `[tasks.test]
description = "Pruebas"
run = ["npm ci", "npm test"]
dir = "web app"
depends = ["build"]

[tasks.build]
file = "scripts/build.sh"
file_sha256 = "`+strings.Repeat("c", 64)+`"
`, "")
	render := RenderImportedTask("api")
	test, _ := proj.MiseImport().Task("test")
	table := render(test)
	guard := "'/workspace/.mise/imported/" + guardName() + "' '/workspace/repositories/api/web app' || exit 1\n"
	run, _ := table["run"].([]any)
	if len(run) != 2 || run[0] != guard+"npm ci" || run[1] != guard+"npm test" {
		t.Errorf("run = %q", run)
	}
	if table["dir"] != "/workspace/repositories/api/web app" || table["shell"] != "sh -c -o errexit" ||
		table["description"] != "Pruebas" || !slices.Equal(table["depends"].([]string), []string{"build"}) {
		t.Errorf("tabla = %#v", table)
	}

	build, _ := proj.MiseImport().Task("build")
	table = render(build)
	file, _ := table["file"].(string)
	if !strings.HasPrefix(file, "/workspace/.mise/imported/task-") || table["dir"] != "/workspace/repositories/api" || table["run"] != nil {
		t.Errorf("tabla = %#v", table)
	}
	artifacts := ImportedArtifacts("api", []catalog.ImportedTask{test, build}, map[string][]byte{"build": []byte("echo build\n")})
	names := slices.Sorted(func(yield func(string) bool) {
		for k := range artifacts {
			if !yield(k) {
				return
			}
		}
	})
	if len(names) != 3 || string(artifacts["script-"+strings.Repeat("c", 16)]) != "echo build\n" {
		t.Fatalf("artefactos = %v", names)
	}
	launcher := string(artifacts[strings.TrimPrefix(file, "/workspace/.mise/imported/")])
	rootGuard := "'/workspace/.mise/imported/" + guardName() + "' '/workspace/repositories/api' || exit 1"
	for _, want := range []string{rootGuard, "exec '/workspace/.mise/imported/script-" + strings.Repeat("c", 16) + "' \"$@\""} {
		if !strings.Contains(launcher, want) {
			t.Errorf("el lanzador debe incluir %q:\n%s", want, launcher)
		}
	}
	if len(ImportedArtifacts("api", nil, nil)) != 0 {
		t.Error("sin tareas activas no hay artefactos")
	}
}

// El guard corta antes de ejecutar si el directorio físico no es el aprobado.
func TestImportedGuardScript(t *testing.T) {
	dir := t.TempDir()
	guard := filepath.Join(dir, "guard")
	if err := os.WriteFile(guard, []byte(guardScript), 0o755); err != nil {
		t.Fatal(err)
	}
	approved := filepath.Join(dir, "repo", "web")
	other := filepath.Join(dir, "otro")
	for _, d := range []string{approved, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	redirected := filepath.Join(dir, "redirigido")
	if err := os.Symlink(other, redirected); err != nil {
		t.Fatal(err)
	}
	run := func(cwd string) error {
		cmd := exec.Command("sh", "-c", ShellQuote(guard)+" "+ShellQuote(approved)+" || exit 1\necho ejecutado")
		cmd.Dir = cwd
		out, err := cmd.CombinedOutput()
		if err == nil && !strings.Contains(string(out), "ejecutado") {
			return fmt.Errorf("salida %q", out)
		}
		if err != nil && strings.Contains(string(out), "ejecutado") {
			return fmt.Errorf("el comando se ejecutó tras fallar el guard: %q", out)
		}
		return err
	}
	if err := run(approved); err != nil {
		t.Errorf("en el directorio aprobado: %v", err)
	}
	if err := run(redirected); err == nil {
		t.Error("un directorio redirigido debe fallar antes de ejecutar")
	}
	// Una ruta física que solo difiere en saltos de línea finales tampoco
	// pasa (tercera revisión, hallazgo 6).
	newline := approved + "\n"
	if err := os.Mkdir(newline, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(newline); err == nil {
		t.Error("una ruta con un salto de línea final debe fallar")
	}
	if err := os.Mkdir(newline+"\n", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(newline + "\n"); err == nil {
		t.Error("una ruta con dos saltos de línea finales debe fallar")
	}
}

// La capa con importación: primero los archivos de imported/, después el TOML
// y al final se borra lo que sobra, sin borrar la carpeta. Todo anclado.
func TestAddProjectLayersWithImport(t *testing.T) {
	const m = "workspaces/api-fix/mise"
	proj := importProject(t, "", "[tools]\nnode = \"22\"\n", "[[tools.node]]\nversion = \"22.1.0\"\n")
	eff := composeImport(t, proj, nil)
	ws, _ := catalog.ParseID("api-fix")
	var p plan.Plan
	addProjectLayers(&p, "/r", ws, proj.ID(), ProjectMise{
		Layer:     eff.Layer(),
		Artifacts: map[string][]byte{"guard-x": []byte("g"), "task-y": []byte("t")},
		Existing:  ImportedDirState{Managed: []string{"guard-x", "script-0123456789abcdef", "task-0123456789abcdef"}},
	})
	want := []string{
		"mkdir " + m,
		"mkdir " + m + "/imported",
		"write " + m + "/imported/guard-x 755",
		"write " + m + "/imported/task-y 755",
		"write " + m + "/config.toml 644",
		"write " + m + "/mise.lock 644",
		"write " + m + "/config.local.toml 644",
		"remove " + m + "/imported/script-0123456789abcdef",
		"remove " + m + "/imported/task-0123456789abcdef",
	}
	if got := layerSummary(p); !slices.Equal(got, want) {
		t.Errorf("pasos:\n got  %q\n want %q", got, want)
	}
	for _, s := range p.Steps {
		switch st := s.(type) {
		case plan.AnchoredMkdirStep:
			if st.Root != "/r" {
				t.Errorf("raíz = %q", st.Root)
			}
		case plan.AnchoredWriteStep:
			if st.Root != "/r" {
				t.Errorf("raíz = %q", st.Root)
			}
		case plan.AnchoredRemoveStep:
			if st.Root != "/r" {
				t.Errorf("raíz = %q", st.Root)
			}
		default:
			t.Errorf("la capa solo usa pasos anclados: %#v", s)
		}
	}
	cfg := p.Steps[4].(plan.AnchoredWriteStep)
	if !strings.Contains(string(cfg.Data), "node") {
		t.Errorf("config.toml efectivo = %s", cfg.Data)
	}

	// Lockfile huérfano: sin TOML manual ni importación, la capa queda vacía y sin lockfile.
	orphan := importProject(t, "", "", "[[tools.node]]\nversion = \"22.1.0\"\n")
	p = plan.Plan{}
	addProjectLayers(&p, "/r", ws, orphan.ID(), ProjectMise{Layer: composeImport(t, orphan, nil).Layer(), Existing: ImportedDirState{Managed: []string{"task-0123456789abcdef"}}})
	want = []string{
		"mkdir " + m,
		"write " + m + "/config.toml 644",
		"remove " + m + "/mise.lock",
		"write " + m + "/config.local.toml 644",
		"remove " + m + "/imported/task-0123456789abcdef",
	}
	if got := layerSummary(p); !slices.Equal(got, want) {
		t.Errorf("huérfano:\n got  %q\n want %q", got, want)
	}
	if w := p.Steps[1].(plan.AnchoredWriteStep); len(w.Data) != 0 {
		t.Errorf("la capa debe quedar vacía: %q", w.Data)
	}
}

// "Aviso de desincronización de mise", "Rutas de una importación de mise" y
// "Disponibilidad de las tareas de mise importadas" sobre un checkout real.
func TestObserveAndAssessImport(t *testing.T) {
	script := "#!/bin/sh\necho test\n"
	record := `[tools]
node = "22"

[tasks.test]
file = "scripts/test.sh"
file_sha256 = "` + catalog.SHA256Hex([]byte(script)) + `"
dir = "web"

[tasks.lint]
run = ["npm run lint"]
`
	source := "[tools]\nnode = \"22\"\n\n[tasks.test]\nfile = \"scripts/test.sh\"\ndir = \"web\"\n\n[tasks.lint]\nrun = \"npm run lint\"\n"
	ws, _ := catalog.ParseID("api-fix")
	setup := func(t *testing.T, files map[string][]byte) (string, catalog.Project) {
		t.Helper()
		root := t.TempDir()
		wsDir := filepath.Join(root, "workspaces", "api-fix")
		base := map[string][]byte{
			"mise.toml":       []byte(source),
			"scripts/test.sh": []byte(script),
			"web":             nil,
		}
		for k, v := range files {
			if v == nil && k != "web" {
				delete(base, k)
				continue
			}
			base[k] = v
		}
		writeTree(t, CheckoutDir(wsDir, "api"), base, nil)
		return root, importProject(t, "", record, "")
	}

	t.Run("checkout al día", func(t *testing.T) {
		root, proj := setup(t, nil)
		a := AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if len(a.Warnings) != 0 || len(a.Unavailable) != 0 || string(a.Scripts["test"]) != script {
			t.Errorf("evaluación = %+v", a)
		}
	})

	t.Run("solo cambia el formato o se agrega una tarea no importada", func(t *testing.T) {
		root, proj := setup(t, map[string][]byte{"mise.toml": []byte(
			"# comentario\n[tasks.otra]\nrun = \"x\"\n\n[tasks]\nlint = [\"npm run lint\"]\n\n[tasks.test]\ndir = \"./web\"\nfile = \"scripts/test.sh\"\n\n[tools]\nnode = [\"22\"]\n[env]\nA = \"1\"\n")})
		a := AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if len(a.Warnings) != 0 || len(a.Unavailable) != 0 {
			t.Errorf("evaluación = %+v", a)
		}
	})

	t.Run("otra rama cambia una versión aprobada", func(t *testing.T) {
		root, proj := setup(t, map[string][]byte{"mise.toml": []byte(strings.Replace(source, `node = "22"`, `node = "24"`, 1))})
		a := AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "node pide 24 y lo aprobado es 22") ||
			!strings.Contains(a.Warnings[0], "yoby project import-mise api --from api-fix") || len(a.Unavailable) != 0 {
			t.Errorf("evaluación = %+v", a)
		}
	})

	t.Run("el script de la tarea cambia", func(t *testing.T) {
		root, proj := setup(t, map[string][]byte{"scripts/test.sh": []byte("echo otro\n")})
		a := AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if !a.Unavailable["test"] || a.Unavailable["lint"] || len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "scripts/test.sh cambió") {
			t.Errorf("evaluación = %+v", a)
		}
	})

	t.Run("origen no verificable", func(t *testing.T) {
		root, proj := setup(t, map[string][]byte{"mise.toml": nil})
		a := AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "no se puede verificar el origen") || len(a.Unavailable) != 0 ||
			!strings.Contains(a.Warnings[0], "sin contrastar las herramientas node y las tareas lint, test") {
			t.Errorf("evaluación = %+v", a)
		}
	})

	t.Run("directorio ausente o redirigido y script ausente", func(t *testing.T) {
		root, proj := setup(t, map[string][]byte{"scripts/test.sh": nil})
		a := AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if !a.Unavailable["test"] || !strings.Contains(strings.Join(a.Warnings, "\n"), "no existe") {
			t.Errorf("script ausente: %+v", a)
		}
		root, proj = setup(t, nil)
		checkout := CheckoutDir(filepath.Join(root, "workspaces", "api-fix"), "api")
		if err := os.Remove(filepath.Join(checkout, "web")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("scripts", filepath.Join(checkout, "web")); err != nil {
			t.Fatal(err)
		}
		a = AssessImport(ws, proj, ObserveImport(root, ws, proj))
		if !a.Unavailable["test"] || !strings.Contains(strings.Join(a.Warnings, "\n"), "enlace simbólico") {
			t.Errorf("directorio redirigido: %+v", a)
		}
	})

	t.Run("el repo principal cambia conservando su nombre", func(t *testing.T) {
		root, _ := setup(t, nil)
		dir := t.TempDir()
		writeTree(t, dir, map[string][]byte{
			"yoby.toml":                 []byte("format = 1\n"),
			"identities/dev.toml":       []byte(""),
			"projects/api/project.toml": []byte("identities = [\"dev\"]\nrepositories = [{ url = \"git@example.com:otra/api.git\" }]\n"),
			"projects/api/mise-imports.toml": []byte("format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
				catalog.URLFingerprint(importURL) + "\"\nfile = \"mise.toml\"\n\n" + record),
		}, nil)
		cat, err := catalog.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := catalog.ParseID("api")
		proj := cat.Projects()[id]
		obs := ObserveImport(root, ws, proj)
		a := AssessImport(ws, proj, obs)
		if !obs.Replaced || !a.Unavailable["test"] || !a.Unavailable["lint"] || len(a.Scripts) != 0 ||
			!strings.Contains(a.Warnings[0], "ya no es el principal") {
			t.Errorf("evaluación = %+v", a)
		}
		eff := composeImport(t, proj, a.Unavailable)
		if len(eff.Tasks()) != 0 || len(eff.Tools()) != 1 {
			t.Errorf("las herramientas siguen y las tareas quedan fuera: %+v", eff)
		}
	})
}

// La observación de imported/ y la publicación de la capa no siguen enlaces
// en ningún componente bajo la raíz del target, y solo cuentan los
// artefactos de yoby (revisión de la implementación, hallazgos 1 y 2).
func TestImportedDirAnchored(t *testing.T) {
	ws, _ := catalog.ParseID("api-fix")
	proj := importProject(t, "", "[tasks.t]\nrun = [\"x\"]\n", "")
	eff := composeImport(t, proj, nil)
	publish := func(root string, state ImportedDirState, extra ...plan.Step) error {
		var p plan.Plan
		addProjectLayers(&p, root, ws, proj.ID(), ProjectMise{
			Layer:     eff.Layer(),
			Artifacts: ImportedArtifacts("api", eff.Tasks(), nil),
			Existing:  state,
		})
		p.Add(extra...)
		return local.NewExecutor().Apply(context.Background(), p)
	}
	victimDir := func(t *testing.T) (string, string) {
		t.Helper()
		outside := t.TempDir()
		victim := filepath.Join(outside, "config.toml")
		if err := os.WriteFile(victim, []byte("ajeno"), 0o644); err != nil {
			t.Fatal(err)
		}
		return outside, victim
	}
	untouched := func(t *testing.T, outside, victim string) {
		t.Helper()
		if data, err := os.ReadFile(victim); err != nil || string(data) != "ajeno" {
			t.Errorf("el destino del enlace no debe tocarse: %q, %v", data, err)
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 1 {
			t.Errorf("no debe escribirse nada fuera de la raíz: %v", entries)
		}
	}

	t.Run("artefactos, archivos ajenos y subcarpetas", func(t *testing.T) {
		root := t.TempDir()
		writeTree(t, filepath.Join(root, importedRel(ws)), map[string][]byte{
			"guard-0123456789abcdef":  []byte("g"),
			"script-0123456789abcdef": []byte("s"),
			"task-0123456789ABCDEF":   []byte("t"),
			"notas.txt":               []byte("n"),
			"task-0123456789abcdef/x": []byte("x"),
			"guard-0123456789abcdef0": []byte("g"),
		}, nil)
		state, err := ObserveImportedDir(root, ws)
		if err != nil || !slices.Equal(state.Managed, []string{"guard-0123456789abcdef", "script-0123456789abcdef"}) {
			t.Errorf("estado = %+v, %v", state, err)
		}
	})

	t.Run("sin imported/", func(t *testing.T) {
		if state, err := ObserveImportedDir(t.TempDir(), ws); err != nil || len(state.Managed) != 0 {
			t.Errorf("estado = %+v, %v", state, err)
		}
	})

	for _, link := range []string{"workspaces/api-fix/mise/imported", "workspaces/api-fix/mise", "workspaces/api-fix", "workspaces"} {
		t.Run("componente enlazado: "+link, func(t *testing.T) {
			root := t.TempDir()
			outside, victim := victimDir(t)
			full := filepath.Join(root, filepath.FromSlash(link))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, full); err != nil {
				t.Fatal(err)
			}
			if _, err := ObserveImportedDir(root, ws); err == nil {
				t.Error("la observación debía fallar")
			}
			if err := publish(root, ImportedDirState{}); err == nil {
				t.Error("la publicación debía fallar antes de escribir")
			}
			untouched(t, outside, victim)
			if target, err := os.Readlink(full); err != nil || target != outside {
				t.Errorf("el enlace debía conservarse: %v", err)
			}
		})
	}

	t.Run("un componente se reemplaza entre la observación y la ejecución", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, importedRel(ws)), 0o755); err != nil {
			t.Fatal(err)
		}
		state, err := ObserveImportedDir(root, ws)
		if err != nil {
			t.Fatal(err)
		}
		outside, victim := victimDir(t)
		mise := filepath.Join(root, miseRel(ws))
		if err := os.RemoveAll(mise); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, mise); err != nil {
			t.Fatal(err)
		}
		if err := publish(root, state); err == nil {
			t.Error("la publicación debía fallar")
		}
		untouched(t, outside, victim)
	})
}

// Si Compose falla, el ejecutor revierte la publicación: el TOML anterior y
// las copias que apuntaba vuelven (revisión de la implementación, hallazgo 2).
func TestPublishRollbackRestoresImportedCopies(t *testing.T) {
	ws, proj, resolved := composeOpenFixture(t)
	resolved.RootDir = t.TempDir()
	wsDir := resolved.WorkspaceDir(ws.ID())
	oldArtifact := filepath.Join(ImportedDir(wsDir), "script-0123456789abcdef")
	writeTree(t, ProjectMiseDir(wsDir), map[string][]byte{
		"config.toml":                      []byte("[tasks.t]\nfile = \"/workspace/.mise/imported/task-x\"\n"),
		"imported/script-0123456789abcdef": []byte("echo aprobado\n"),
	}, map[string]os.FileMode{"imported/script-0123456789abcdef": 0o755})
	state, err := ObserveImportedDir(resolved.RootDir, ws.ID())
	if err != nil {
		t.Fatal(err)
	}
	publish, err := PlanOpenPublish(OpenPlanInput{
		Workspace: ws, Project: proj, Target: resolved, OwnerUID: 1000, OwnerGID: 1000, ImageRef: "img",
		Mise: &ProjectMise{Layer: proj.Mise(), Existing: state},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Sustituir `compose up` por un paso que falla después de la limpieza.
	var p plan.Plan
	for _, s := range publish.Steps {
		if s.Kind() == plan.KindComposeUp {
			p.Add(plan.WriteBytesStep{Path: filepath.Join(oldArtifact, "no-es-carpeta"), Data: []byte("x")})
			continue
		}
		p.Add(s)
	}
	if err := local.NewExecutor().Apply(context.Background(), p); err == nil {
		t.Fatal("se esperaba que el plan fallara")
	}
	if data, err := os.ReadFile(oldArtifact); err != nil || string(data) != "echo aprobado\n" {
		t.Errorf("la copia borrada debía restaurarse: %q, %v", data, err)
	}
	if info, err := os.Stat(oldArtifact); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("la copia restaurada conserva su permiso: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(ProjectMiseDir(wsDir), "config.toml")); !strings.Contains(string(data), "task-x") {
		t.Errorf("el TOML anterior debía restaurarse: %q", data)
	}
}
