package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/target"
)

func loadCatalog(t *testing.T, agents map[string]string) catalog.Catalog {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{"yoby.toml": "format = 1\n"}
	for id, content := range agents {
		files["agents/"+id+".toml"] = content
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := catalog.LoadReservingAgents(root, ReservedIDs())
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// Spec agentes, "Agentes incorporados" y "Agentes propios".
func TestDefinitions(t *testing.T) {
	cat := loadCatalog(t, map[string]string{
		"zeta":      "install = \"i\"\nbin = \"z\"\n",
		"mi-agente": "name = \"Mío\"\ninstall = \"curl x | sh\"\nbin = \".local/bin/mi\"\nnode = \">=20.1\"\n",
	})
	defs := Definitions(cat)
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.ID)
	}
	if want := []string{"claude", "codex", "agy", "opencode", "pi", "mi-agente", "zeta"}; !slices.Equal(ids, want) {
		t.Fatalf("Definitions() = %v, se esperaba %v", ids, want)
	}
	for _, d := range defs[:5] {
		if d.Origin != OriginYoby || d.Install == "" || catalog.ValidateAgentPath(d.Bin) != nil {
			t.Errorf("definición incorporada inválida: %+v", d)
		}
		for k := range d.Env {
			if catalog.ValidateEnvName(k) != nil {
				t.Errorf("%s: variable inválida %q", d.ID, k)
			}
		}
		for _, l := range d.Links {
			if catalog.ValidateAgentPath(l) != nil {
				t.Errorf("%s: enlace inválido %q", d.ID, l)
			}
		}
		if d.Node != "" && catalog.ValidateNodeRequirement(d.Node) != nil {
			t.Errorf("%s: node inválido %q", d.ID, d.Node)
		}
	}
	mine, ok := Find(defs, "mi-agente")
	if !ok || mine.Origin != OriginCatalog || mine.Name != "Mío" || mine.Node != ">=20.1" {
		t.Fatalf("mi-agente = %+v", mine)
	}
	// Find devuelve una copia: cambiarla no cambia las definiciones.
	pi, _ := Find(defs, "pi")
	pi.Env["X"] = "1"
	if again, _ := Find(Definitions(cat), "pi"); again.Env["X"] != "" {
		t.Error("las definiciones incorporadas no deben compartir sus mapas")
	}
	if _, ok := Find(defs, "nada"); ok {
		t.Error("Find no debe encontrar un agente inexistente")
	}
	// Ningún agente incorporado apaga su autoactualización con un comando de
	// actualización propio: el envoltorio la apaga con su entorno o sus args.
	claude, _ := Find(defs, "claude")
	if claude.Env["DISABLE_AUTOUPDATER"] != "1" || claude.Env["CLAUDE_CONFIG_DIR"] != IdentityPlaceholder {
		t.Errorf("claude = %+v", claude)
	}
	codex, _ := Find(defs, "codex")
	if !slices.Equal(codex.Args, []string{"-c", "check_for_update_on_startup=false"}) {
		t.Errorf("codex = %+v", codex)
	}
}

func TestParseVersion(t *testing.T) {
	cases := map[string]string{
		"2.1.336 (Claude Code)\n":             "2.1.336",
		"codex-cli 0.174.0":                   "0.174.0",
		"opencode v2.4.4\nbuild abc":          "2.4.4",
		"\n  versión beta-7  \n":              "versión beta-7",
		"":                                    UnknownVersion,
		"   \n\n":                             UnknownVersion,
		strings.Repeat("x", 80):               strings.Repeat("x", 64),
		"agy 1.5.23\nnode 24.11.1 (ignorada)": "1.5.23",
	}
	for in, want := range cases {
		if got := ParseVersion(in); got != want {
			t.Errorf("ParseVersion(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

func TestNodeRequirement(t *testing.T) {
	defs := []Definition{{Node: ">=20.1"}, {Node: ""}, {Node: ">=22.19"}, {Node: ">=22.9.3"}}
	if got := NodeRequirement(defs); got != ">=22.19" {
		t.Fatalf("NodeRequirement = %q", got)
	}
	if NodeRequirement([]Definition{{}}) != "" {
		t.Fatal("sin mínimos no se necesita Node")
	}
	for _, c := range []struct {
		version, req string
		ok           bool
	}{
		{"24.11.1", ">=22.19", true},
		{"22.19.0", ">=22.19", true},
		{"22.18.9", ">=22.19", false},
		{"v22.20.0", ">=22.19.1", true},
		{"x", ">=22.19", false},
		{"20.0.0", "", true},
	} {
		if got := NodeSatisfies(c.version, c.req); got != c.ok {
			t.Errorf("NodeSatisfies(%q, %q) = %v", c.version, c.req, got)
		}
	}
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestObserve(t *testing.T) {
	l := NewLayout(t.TempDir())
	t.Run("sin instalar", func(t *testing.T) {
		inst, err := ObserveAgent(l, "claude")
		if err != nil || inst.Installed() || inst.Next() != 1 {
			t.Fatalf("ObserveAgent = %+v, %v", inst, err)
		}
	})
	t.Run("instalado con una versión anterior y restos", func(t *testing.T) {
		mkdirs(t, l.ReleaseDir("claude", 2), l.ReleaseDir("claude", 3), l.ReleaseDir("claude", 7), filepath.Join(l.ReleasesDir("claude"), "tmp"))
		if err := os.WriteFile(filepath.Join(l.ReleaseDir("claude", 3), VersionFile), []byte("2.1.336\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("releases/3", l.Current("claude")); err != nil {
			t.Fatal(err)
		}
		inst, err := ObserveAgent(l, "claude")
		if err != nil || inst.Current != 3 || inst.Version != "2.1.336" || !slices.Equal(inst.Releases, []int{2, 3, 7}) || inst.Next() != 8 {
			t.Fatalf("ObserveAgent = %+v, %v", inst, err)
		}
	})
	t.Run("current roto cuenta como no instalado", func(t *testing.T) {
		mkdirs(t, l.AgentDir("pi"))
		if err := os.Symlink("releases/9", l.Current("pi")); err != nil {
			t.Fatal(err)
		}
		inst, err := ObserveAgent(l, "pi")
		if err != nil || inst.Installed() {
			t.Fatalf("ObserveAgent = %+v, %v", inst, err)
		}
	})
	t.Run("Node", func(t *testing.T) {
		mkdirs(t, filepath.Join(l.NodeRelease(1), "installs", "node", "24.11.1"), filepath.Join(l.NodeRelease(2), "installs", "node", "24.12.0"))
		if err := os.Symlink("1/installs/node/24.11.1", l.NodeCurrent()); err != nil {
			t.Fatal(err)
		}
		inst, err := ObserveNode(l)
		if err != nil || inst.Current != 1 || inst.Version != "24.11.1" || !slices.Equal(inst.Releases, []int{1, 2}) {
			t.Fatalf("ObserveNode = %+v, %v", inst, err)
		}
		if v, err := ReadNodeVersion(l, 2); err != nil || v != "24.12.0" {
			t.Fatalf("ReadNodeVersion = %q, %v", v, err)
		}
	})
	t.Run("salida de --version", func(t *testing.T) {
		mkdirs(t, l.ReleaseDir("codex", 1))
		if err := os.WriteFile(filepath.Join(l.ReleaseDir("codex", 1), versionOutputFile), []byte("codex-cli 0.174.0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if v, err := ReadVersionOutput(l, "codex", 1); err != nil || v != "0.174.0" {
			t.Fatalf("ReadVersionOutput = %q, %v", v, err)
		}
	})
}

// Spec agentes, "Instalación aislada del host": solo la carpeta de la versión
// nueva tiene escritura, en su ruta de los workspaces, con un PATH limpio.
func TestPlanRelease(t *testing.T) {
	l := NewLayout("/r")
	r := Runner{Image: "img", UID: 1234, GID: 4321}
	pi, _ := Find(Definitions(catalog.Catalog{}), "pi")
	p := PlanRelease(l, pi, 2, r, true)
	kinds := []plan.StepKind{}
	for _, s := range p.Steps {
		kinds = append(kinds, s.Kind())
	}
	if want := []plan.StepKind{plan.KindMkdir, plan.KindCheckpoint, plan.KindAgentInstall, plan.KindAgentVersion}; !slices.Equal(kinds, want) {
		t.Fatalf("pasos = %v", kinds)
	}
	inst := p.Steps[2].(plan.AgentInstallStep)
	at := "/home/yoby/.local/share/yoby/agents/pi/releases/2"
	if inst.Dir != "/r/user/agents/pi/releases/2" || inst.MountAt != at || inst.UID != 1234 || inst.GID != 4321 || inst.Script != pi.Install {
		t.Errorf("AgentInstallStep = %+v", inst)
	}
	if inst.Env["HOME"] != at || inst.Env["YOBY_AGENT_DIR"] != at ||
		inst.Env["PATH"] != "/home/yoby/.local/share/yoby/agents/runtimes/node/current/bin:/usr/local/bin:/usr/bin:/bin" {
		t.Errorf("entorno = %v", inst.Env)
	}
	if strings.Contains(inst.Env["PATH"], "agents/bin") {
		t.Error("el PATH del instalador no debe incluir los envoltorios")
	}
	if len(inst.ReadOnly) != 1 || !inst.ReadOnly[0].ReadOnly || inst.ReadOnly[0].Source != "/r/user/agents/runtimes/node/current" {
		t.Errorf("montajes de solo lectura = %+v", inst.ReadOnly)
	}
	ver := p.Steps[3].(plan.AgentVersionStep)
	if !slices.Equal(ver.Args, []string{at + "/bin/pi", "--version"}) || ver.Output != "/r/user/agents/pi/releases/2/.yoby-version-output" {
		t.Errorf("AgentVersionStep = %+v", ver)
	}
	claude, _ := Find(Definitions(catalog.Catalog{}), "claude")
	if p := PlanRelease(l, claude, 1, r, false); len(p.Steps[2].(plan.AgentInstallStep).ReadOnly) != 0 ||
		p.Steps[2].(plan.AgentInstallStep).Env["PATH"] != "/usr/local/bin:/usr/bin:/bin" {
		t.Errorf("sin Node no se monta ni se antepone nada: %+v", p.Steps[2])
	}
}

// Spec agentes, "Actualizar sin cortar sesiones" y "Resultado de los comandos".
func TestPlanActivate(t *testing.T) {
	l := NewLayout("/r")
	claude, _ := Find(Definitions(catalog.Catalog{}), "claude")
	t.Run("primera instalación", func(t *testing.T) {
		p, st := PlanActivate(l, claude, 1, "2.1.336", Installation{Releases: []int{1}})
		if st != StatusInstalled {
			t.Fatalf("estado = %s", st)
		}
		link := p.Steps[2].(plan.SymlinkStep)
		if link.Target != "releases/1" || link.Link != "/r/user/agents/claude/current" || !link.Replace {
			t.Errorf("current = %+v", link)
		}
		w := p.Steps[4].(plan.WriteFileStep)
		if w.Path != "/r/user/agents/bin/claude" || w.Perm != 0o755 || w.Content != RenderWrapper(claude) {
			t.Errorf("envoltorio = %+v", w)
		}
		if v := p.Steps[0].(plan.WriteFileStep); v.Content != "2.1.336\n" || v.Path != "/r/user/agents/claude/releases/1/.yoby-version" {
			t.Errorf("versión = %+v", v)
		}
	})
	t.Run("actualización: conserva la anterior y borra las demás", func(t *testing.T) {
		p, st := PlanActivate(l, claude, 5, "2.2.0", Installation{Releases: []int{2, 3, 4, 5}, Current: 3, Version: "2.1.336"})
		if st != StatusUpdated {
			t.Fatalf("estado = %s", st)
		}
		var removed []string
		for _, s := range p.Steps {
			if r, ok := s.(plan.RemoveStep); ok && r.Recursive {
				removed = append(removed, r.Path)
			}
		}
		if want := []string{"/r/user/agents/claude/releases/2", "/r/user/agents/claude/releases/4"}; !slices.Equal(removed, want) {
			t.Errorf("borra %v, se esperaba %v", removed, want)
		}
	})
	t.Run("misma versión: borra la nueva y no cambia nada más", func(t *testing.T) {
		p, st := PlanActivate(l, claude, 4, "2.1.336", Installation{Releases: []int{3, 4}, Current: 3, Version: "2.1.336"})
		if st != StatusUnchanged || len(p.Steps) != 1 || p.Steps[0].(plan.RemoveStep).Path != "/r/user/agents/claude/releases/4" {
			t.Fatalf("estado %s, plan %+v", st, p.Steps)
		}
	})
	t.Run("Node", func(t *testing.T) {
		p, st := PlanNodeActivate(l, 3, "24.12.0", Installation{Releases: []int{1, 2, 3}, Current: 2, Version: "24.11.1"})
		if st != StatusUpdated {
			t.Fatalf("estado = %s", st)
		}
		if link := p.Steps[0].(plan.SymlinkStep); link.Target != "3/installs/node/24.12.0" || link.Link != "/r/user/agents/runtimes/node/current" || !link.Replace {
			t.Errorf("current = %+v", link)
		}
		if rm := p.Steps[1].(plan.RemoveStep); rm.Path != "/r/user/agents/runtimes/node/1" || len(p.Steps) != 2 {
			t.Errorf("poda = %+v", p.Steps)
		}
		if _, st := PlanNodeActivate(l, 4, "24.11.1", Installation{Releases: []int{1, 4}, Current: 1, Version: "24.11.1"}); st != StatusUnchanged {
			t.Errorf("misma versión de Node: %s", st)
		}
	})
	t.Run("Node se instala con mise, con MISE_DATA_DIR en la carpeta nueva", func(t *testing.T) {
		p := PlanNodeRelease(l, 2, Runner{Image: "img", UID: 1, GID: 1})
		inst := p.Steps[2].(plan.AgentInstallStep)
		if inst.Env["MISE_DATA_DIR"] != "/home/yoby/.local/share/yoby/agents/runtimes/node/2" || inst.Dir != "/r/user/agents/runtimes/node/2" ||
			!strings.Contains(inst.Script, "mise install node@lts") || inst.Env["HOME"] != "/tmp" {
			t.Errorf("AgentInstallStep = %+v", inst)
		}
	})
}

func TestPlanAgentsDir(t *testing.T) {
	p := PlanAgentsDir("/r", NewLayout("/r"))
	var got []string
	for _, s := range p.Steps {
		if w, ok := s.(plan.WriteFileStep); ok {
			if w != target.RootFormatStep("/r") {
				t.Errorf("declaración de formato = %#v", w)
			}
			got = append(got, "format")
			continue
		}
		m := s.(plan.MkdirStep)
		if m.Perm != 0o700 {
			t.Errorf("%s con %o", m.Path, m.Perm)
		}
		got = append(got, m.Path)
	}
	if !slices.Equal(got, []string{"/r", "format", "/r/user", "/r/user/agents"}) {
		t.Fatalf("carpetas = %v", got)
	}
}

// runWrapper ejecuta el envoltorio con sh, cambiando sus rutas absolutas del
// contenedor por carpetas temporales.
func runWrapper(t *testing.T, script, base string, args ...string) (string, error) {
	t.Helper()
	script = strings.ReplaceAll(script, ContainerIdentitiesDir, filepath.Join(base, "identities"))
	script = strings.ReplaceAll(script, ContainerAgentsDir, filepath.Join(base, "agents"))
	file := filepath.Join(base, "wrapper")
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", append([]string{file}, args...)...)
	cmd.Env = []string{"HOME=" + filepath.Join(base, "home"), "YOBY_IDENTITY=cliente", "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Envoltorio: comillas simples de POSIX, {identity}, enlaces idempotentes y
// error si el origen es una carpeta real.
func TestRenderWrapper(t *testing.T) {
	d := Definition{
		ID:    "mi-agente",
		Bin:   "bin/mi agente",
		Env:   map[string]string{"A": "it's $HOME `id` {identity}/x", "CFG": IdentityPlaceholder},
		Links: []string{".gemini", ".config/mi agente"},
		Args:  []string{"--modo", "a b", "'q'"},
		Node:  ">=22",
	}
	script := RenderWrapper(d)
	if !strings.HasPrefix(script, "#!/bin/sh\n") {
		t.Fatal("el envoltorio debe ser un script sh")
	}
	if err := exec.Command("/bin/sh", "-n", "-c", script).Run(); err != nil {
		t.Fatalf("sh -n: %v\n%s", err, script)
	}

	base := t.TempDir()
	mkdirs(t, filepath.Join(base, "home"), filepath.Join(base, "agents", "mi-agente", "current", "bin"))
	// El "agente" imprime sus argumentos, su entorno y el PATH.
	fake := "#!/bin/sh\nfor a in \"$@\"; do echo \"arg=$a\"; done\necho \"A=$A\"\necho \"CFG=$CFG\"\necho \"PATH=$PATH\"\n"
	if err := os.WriteFile(filepath.Join(base, "agents", "mi-agente", "current", "bin", "mi agente"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}

	for i := range 2 { // dos veces: los enlaces son idempotentes
		out, err := runWrapper(t, script, base, "extra arg")
		if err != nil {
			t.Fatalf("corrida %d: %v\n%s", i, err, out)
		}
		identity := filepath.Join(base, "identities", "cliente", "mi-agente")
		for _, want := range []string{
			"arg=--modo", "arg=a b", "arg='q'", "arg=extra arg",
			"A=it's $HOME `id` " + identity + "/x",
			"CFG=" + identity,
			"PATH=" + filepath.Join(base, "agents") + "/runtimes/node/current/bin:/usr/bin:/bin",
		} {
			if !strings.Contains(out, want+"\n") {
				t.Errorf("corrida %d: falta %q en:\n%s", i, want, out)
			}
		}
		for _, l := range d.Links {
			target, err := os.Readlink(filepath.Join(base, "home", l))
			if err != nil || target != filepath.Join(identity, l) {
				t.Errorf("~/%s → %q, %v", l, target, err)
			}
			if info, err := os.Stat(filepath.Join(identity, l)); err != nil || !info.IsDir() {
				t.Errorf("falta la carpeta de la sesión %s", l)
			}
		}
	}

	t.Run("carpeta real en el home", func(t *testing.T) {
		base := t.TempDir()
		mkdirs(t, filepath.Join(base, "home", ".gemini"), filepath.Join(base, "agents", "mi-agente", "current", "bin"))
		out, err := runWrapper(t, script, base)
		if err == nil || !strings.Contains(out, "~/.gemini es una carpeta real") {
			t.Fatalf("esperaba un error claro, obtuvo %v:\n%s", err, out)
		}
	})

	// Una ruta con "/" final (que el catálogo ya limpia) no puede dejar una
	// carpeta real en el lugar del enlace.
	t.Run("enlace con barra final", func(t *testing.T) {
		d := Definition{ID: "mi-agente", Bin: "./bin/mi agente/", Links: []string{".mi-agente/", "./.config/mi-agente/"}}
		script := RenderWrapper(d)
		base := t.TempDir()
		mkdirs(t, filepath.Join(base, "home"), filepath.Join(base, "agents", "mi-agente", "current", "bin"))
		if err := os.WriteFile(filepath.Join(base, "agents", "mi-agente", "current", "bin", "mi agente"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		for i := range 2 {
			out, err := runWrapper(t, script, base)
			if err != nil || !strings.Contains(out, "ok\n") {
				t.Fatalf("corrida %d: %v\n%s\n%s", i, err, out, script)
			}
		}
		identity := filepath.Join(base, "identities", "cliente", "mi-agente")
		for _, l := range []string{".mi-agente", ".config/mi-agente"} {
			if target, err := os.Readlink(filepath.Join(base, "home", l)); err != nil || target != filepath.Join(identity, l) {
				t.Errorf("~/%s → %q, %v", l, target, err)
			}
		}
	})

	t.Run("sin YOBY_IDENTITY", func(t *testing.T) {
		cmd := exec.Command("/bin/sh", "-c", script)
		cmd.Env = []string{"HOME=/nada", "PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "YOBY_IDENTITY") {
			t.Fatalf("esperaba un error que nombre YOBY_IDENTITY, obtuvo %v: %s", err, out)
		}
	})

	t.Run("cada envoltorio incorporado es sh válido", func(t *testing.T) {
		for _, d := range Definitions(catalog.Catalog{}) {
			if err := exec.Command("/bin/sh", "-n", "-c", RenderWrapper(d)).Run(); err != nil {
				t.Errorf("%s: %v", d.ID, err)
			}
		}
	})
}
