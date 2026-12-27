package commands

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/yohanyflores/yoby/internal/target"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/experience"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// agentFixture es un catálogo con la máquina actual declarada y un aplicador
// que simula los contenedores efímeros: AgentInstallStep deja un archivo en la
// carpeta de la versión (o instala un Node falso) y AgentVersionStep escribe la
// siguiente versión de la lista del agente. Los demás pasos los aplica el
// ejecutor real.
type agentFixture struct {
	catalogDir string
	localFile  string
	root       string
	deps       agentDeps
	versions   map[string][]string // versiones que devolverá cada agente, en orden
	failing    map[string]bool     // agentes (o "node") cuyo instalador falla
	nodeVer    string
	installs   []plan.AgentInstallStep
	docker     int
}

func newAgentFixture(t *testing.T, catalogFiles map[string]string) *agentFixture {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))
	root := filepath.Join(t.TempDir(), "r")
	catDir := filepath.Join(xdg, "yoby", "catalog")
	files := map[string]string{
		"yoby.toml":           "format = 1\n",
		"targets/laptop.toml": "id = \"laptop\"\nroot = \"" + root + "\"\n",
	}
	for k, v := range catalogFiles {
		files[k] = v
	}
	for rel, content := range files {
		full := filepath.Join(catDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	localFile := filepath.Join(xdg, "yoby", "local.toml")
	if err := os.WriteFile(localFile, []byte("this_target = \"laptop\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fx := &agentFixture{
		catalogDir: catDir, localFile: localFile, root: root,
		versions: map[string][]string{}, failing: map[string]bool{}, nodeVer: "24.11.1",
	}
	realExec := local.NewExecutor()
	fx.deps = agentDeps{
		applier: &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
			var rest plan.Plan
			for _, s := range p.Steps {
				switch s := s.(type) {
				case plan.AgentInstallStep:
					if err := realExec.Apply(ctx, rest); err != nil {
						return err
					}
					rest = plan.Plan{}
					fx.installs = append(fx.installs, s)
					id := agentOf(s.Dir)
					if fx.failing[id] {
						return &local.CommandError{Op: "docker run", ExitCode: 6, Output: "curl: (6) Could not resolve host\n"}
					}
					if id == agent.NodeID {
						if err := os.MkdirAll(filepath.Join(s.Dir, "installs", "node", fx.nodeVer, "bin"), 0o755); err != nil {
							return err
						}
						continue
					}
					if err := os.WriteFile(filepath.Join(s.Dir, "instalado"), []byte(id), 0o644); err != nil {
						return err
					}
				case plan.AgentVersionStep:
					if err := realExec.Apply(ctx, rest); err != nil {
						return err
					}
					rest = plan.Plan{}
					id := agentOf(s.Dir)
					vs := fx.versions[id]
					v := "1.0.0"
					if len(vs) > 0 {
						v, fx.versions[id] = vs[0], vs[1:]
					}
					if err := os.WriteFile(s.Output, []byte(id+" "+v+"\n"), 0o600); err != nil {
						return err
					}
				case plan.ImagePullStep:
					t.Fatal("el canal local no descarga la imagen")
				default:
					rest.Add(s)
				}
			}
			return realExec.Apply(ctx, rest)
		}},
		dockerCheck: func(ctx context.Context) error { fx.docker++; return nil },
		dockerInspectImage: func(ctx context.Context, ref string) (string, error) {
			return testExperienceID, nil
		},
		dockerImageDetails: func(ctx context.Context, ref string) (local.ImageInfo, error) {
			return local.ImageInfo{Labels: map[string]string{
				experience.ContractLabel: experience.ContractVersion,
				experience.ToolsLabel:    "git,mise,zellij",
				experience.DotfilesLabel: "",
			}}, nil
		},
		dockerReadImageFile: testReadExperienceLockfile,
		lockBase:            filepath.Join(t.TempDir(), "yoby"),
		ownerUID:            os.Getuid(),
		ownerGID:            os.Getgid(),
	}
	return fx
}

// agentOf devuelve el agente de una carpeta …/<agente>/releases/<n> o "node"
// para …/runtimes/node/<n>.
func agentOf(dir string) string {
	parent := filepath.Base(filepath.Dir(dir))
	if parent == "releases" {
		return filepath.Base(filepath.Dir(filepath.Dir(dir)))
	}
	return parent
}

func (fx *agentFixture) install(t *testing.T, names ...string) (AgentResult, error) {
	t.Helper()
	return agentInstallAt(context.Background(), fx.catalogDir, fx.localFile, "", names, false, fx.deps)
}

func (fx *agentFixture) upgrade(t *testing.T, names ...string) (AgentResult, error) {
	t.Helper()
	return agentInstallAt(context.Background(), fx.catalogDir, fx.localFile, "", names, true, fx.deps)
}

func (fx *agentFixture) layout() agent.Layout { return agent.NewLayout(fx.root) }

func (fx *agentFixture) current(t *testing.T, id string) string {
	t.Helper()
	target, err := os.Readlink(fx.layout().Current(id))
	if err != nil {
		return ""
	}
	return target
}

func outcome(t *testing.T, res AgentResult, id string) AgentOutcome {
	t.Helper()
	for _, o := range res.Agents {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("el resultado no incluye %s: %+v", id, res)
	return AgentOutcome{}
}

func TestAgentList(t *testing.T) {
	t.Run("Lista inicial", func(t *testing.T) {
		fx := newAgentFixture(t, map[string]string{"agents/mi-agente.toml": "install = \"i\"\nbin = \"b\"\n"})
		res, err := agentListAt(context.Background(), fx.catalogDir, fx.localFile, "", fx.deps)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, a := range res.Agents {
			ids = append(ids, a.ID)
			if a.Installed || a.Version != "" {
				t.Errorf("%s no está instalado: %+v", a.ID, a)
			}
		}
		if !slices.Equal(ids, []string{"claude", "codex", "agy", "opencode", "pi", "mi-agente"}) {
			t.Fatalf("agentes = %v", ids)
		}
		if res.Agents[0].Origin != agent.OriginYoby || res.Agents[5].Origin != agent.OriginCatalog {
			t.Errorf("orígenes = %+v", res.Agents)
		}
		data, _ := json.Marshal(res)
		if !strings.Contains(string(data), `{"id":"claude","name":"Claude Code","origin":"yoby","installed":false}`) {
			t.Errorf("JSON = %s", data)
		}
		if fx.docker != 0 {
			t.Error("list no usa Docker")
		}
	})
	t.Run("sin this_target", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		if err := os.WriteFile(fx.localFile, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := agentListAt(context.Background(), fx.catalogDir, fx.localFile, "", fx.deps)
		requireCode(t, err, "target.not_declared", CategoryGeneral)
	})
	// Sin estado: las definiciones, sin máquina actual ni conexión.
	t.Run("sin estado", func(t *testing.T) {
		fx := newAgentFixture(t, map[string]string{"agents/mi-agente.toml": "install = \"i\"\nbin = \"b\"\n"})
		if err := os.WriteFile(fx.localFile, []byte("this_target = \"nadie\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		fx.versions["claude"] = []string{"2.1.0"}
		res, err := agentDefinitionsAt(fx.catalogDir)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, a := range res.Agents {
			ids = append(ids, a.ID+":"+string(a.Origin))
			if a.Installed || a.Version != "" {
				t.Errorf("sin estado no hay versión: %+v", a)
			}
		}
		if !slices.Equal(ids, []string{"claude:yoby", "codex:yoby", "agy:yoby", "opencode:yoby", "pi:yoby", "mi-agente:" + string(agent.OriginCatalog)}) || res.Agents[0].Name != "Claude Code" {
			t.Errorf("agentes = %v", res.Agents)
		}
		if fx.docker != 0 || len(fx.installs) != 0 {
			t.Error("sin estado no usa Docker")
		}
	})
}

// Spec agentes: instalar, ya instalado, primera instalación en la máquina.
func TestAgentInstall(t *testing.T) {
	t.Run("Instalar Claude Code y Primera instalación en la máquina", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		fx.versions["claude"] = []string{"2.1.336"}
		res, err := fx.install(t, "claude")
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		if o := outcome(t, res, "claude"); o.Status != agent.StatusInstalled || o.Version != "2.1.336" {
			t.Fatalf("claude = %+v", o)
		}
		for _, dir := range []string{fx.root, filepath.Join(fx.root, "user", "agents")} {
			if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("%s debe existir con 0700: %v", dir, err)
			}
		}
		if got := fx.current(t, "claude"); got != "releases/1" {
			t.Errorf("current → %q", got)
		}
		info, err := os.Stat(fx.layout().Wrapper("claude"))
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("envoltorio: %v", err)
		}
		if _, err := os.Stat(filepath.Join(fx.layout().ReleaseDir("claude", 1), ".yoby-version-output")); !os.IsNotExist(err) {
			t.Error("la salida de --version no debe quedar en la versión")
		}
		list, _ := agentListAt(context.Background(), fx.catalogDir, fx.localFile, "", fx.deps)
		if list.Agents[0].Version != "2.1.336" || !list.Agents[0].Installed {
			t.Errorf("list = %+v", list.Agents[0])
		}
		if res.Text() != "claude: instalado (2.1.336)" {
			t.Errorf("Text() = %q", res.Text())
		}

		t.Run("Agente ya instalado: sin Docker, sin cambios y sugiere upgrade", func(t *testing.T) {
			fx.docker = 0
			fx.deps.dockerCheck = func(context.Context) error { return local.ErrDockerUnavailable }
			res, err := fx.install(t, "claude")
			if err != nil {
				t.Fatalf("install: %v", err)
			}
			if o := outcome(t, res, "claude"); o.Status != agent.StatusUnchanged || o.Version != "2.1.336" {
				t.Errorf("claude = %+v", o)
			}
			if !strings.Contains(res.Text(), "yoby agent upgrade claude") || fx.current(t, "claude") != "releases/1" {
				t.Errorf("Text() = %q", res.Text())
			}
		})
	})

	t.Run("Agente desconocido: agent.not_found sin Docker", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		_, err := fx.install(t, "nada")
		requireCode(t, err, "agent.not_found", CategoryGeneral)
		if fx.docker != 0 || len(fx.installs) != 0 {
			t.Error("no debía usar Docker ni instalar")
		}
	})

	t.Run("Sin Docker: docker.unavailable sin crear carpetas", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		fx.deps.dockerCheck = func(context.Context) error { return local.ErrDockerUnavailable }
		_, err := fx.install(t, "claude")
		requireCode(t, err, "docker.unavailable", CategoryGeneral)
		if _, err := os.Stat(fx.root); !os.IsNotExist(err) {
			t.Error("no debía crear la raíz")
		}
	})

	t.Run("raíz accesible por otros: falla sin modificar nada", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		if err := os.MkdirAll(fx.root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(fx.root, 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := fx.install(t, "claude")
		requireCode(t, err, "workspace.insecure_root", CategoryGeneral)
		if fx.docker != 0 {
			t.Error("los permisos de la raíz van antes que Docker")
		}
		if _, err := os.Stat(filepath.Join(fx.root, "user")); !os.IsNotExist(err) {
			t.Error("no debía crear user/")
		}
	})

	t.Run("Agente del catálogo", func(t *testing.T) {
		fx := newAgentFixture(t, map[string]string{"agents/mi-agente.toml": "install = \"curl -fsSL https://ejemplo.dev/i.sh | bash\"\nbin = \".local/bin/mi-agente\"\n"})
		fx.versions["mi-agente"] = []string{"0.3.0"}
		if _, err := fx.install(t, "mi-agente"); err != nil {
			t.Fatal(err)
		}
		list, _ := agentListAt(context.Background(), fx.catalogDir, fx.localFile, "", fx.deps)
		last := list.Agents[len(list.Agents)-1]
		if last.ID != "mi-agente" || last.Origin != agent.OriginCatalog || last.Version != "0.3.0" {
			t.Errorf("list = %+v", last)
		}
		if fx.installs[0].Script != "curl -fsSL https://ejemplo.dev/i.sh | bash" {
			t.Errorf("instalador = %q", fx.installs[0].Script)
		}
	})

	t.Run("Resultado mixto: agent.install_failed con el resultado por agente en details", func(t *testing.T) {
		fx := newAgentFixture(t, map[string]string{"agents/roto.toml": "install = \"false\"\nbin = \"x\"\n"})
		fx.failing["roto"] = true
		fx.versions["claude"] = []string{"2.1.336"}
		_, err := fx.install(t, "claude", "roto")
		cmdErr := requireCode(t, err, "agent.install_failed", CategoryGeneral)
		details, ok := cmdErr.Details.(AgentResult)
		if !ok {
			t.Fatalf("details = %#v", cmdErr.Details)
		}
		if o := outcome(t, details, "claude"); o.Status != agent.StatusInstalled {
			t.Errorf("claude = %+v", o)
		}
		if o := outcome(t, details, "roto"); o.Status != agent.StatusFailed || !strings.Contains(o.Error, "Could not resolve host") {
			t.Errorf("roto = %+v", o)
		}
		if !strings.Contains(cmdErr.Message, "roto") {
			t.Errorf("mensaje = %q", cmdErr.Message)
		}
		if _, err := os.Stat(fx.layout().ReleasesDir("roto")); err == nil {
			entries, _ := os.ReadDir(fx.layout().ReleasesDir("roto"))
			if len(entries) != 0 {
				t.Errorf("la versión fallida debía borrarse: %v", entries)
			}
		}
		data, _ := json.Marshal(ErrorEnvelope{Error: cmdErr})
		if !strings.Contains(string(data), `"details":{"agents":[{"id":"claude","status":"installed"`) {
			t.Errorf("JSON = %s", data)
		}
	})

	t.Run("Proyecto con otro Node: pi instala antes el Node de los agentes", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		fx.versions["pi"] = []string{"1.8.0"}
		res, err := fx.install(t, "pi")
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		if res.Node == nil || res.Node.Status != agent.StatusInstalled || res.Node.Version != "24.11.1" {
			t.Fatalf("node = %+v", res.Node)
		}
		if len(fx.installs) != 2 || agentOf(fx.installs[0].Dir) != agent.NodeID || agentOf(fx.installs[1].Dir) != "pi" {
			t.Fatalf("instalaciones = %+v", fx.installs)
		}
		if len(fx.installs[1].ReadOnly) != 1 {
			t.Errorf("pi debe montar el Node en solo lectura: %+v", fx.installs[1])
		}
		target, _ := os.Readlink(fx.layout().NodeCurrent())
		if target != "1/installs/node/24.11.1" {
			t.Errorf("node/current → %q", target)
		}

		t.Run("upgrade de pi actualiza también Node, que sigue igual si no cambió", func(t *testing.T) {
			fx.versions["pi"] = []string{"1.9.0"}
			res, err := fx.upgrade(t, "pi")
			if err != nil {
				t.Fatal(err)
			}
			if res.Node == nil || res.Node.Status != agent.StatusUnchanged {
				t.Errorf("node = %+v", res.Node)
			}
			if o := outcome(t, res, "pi"); o.Status != agent.StatusUpdated || o.Version != "1.9.0" {
				t.Errorf("pi = %+v", o)
			}
			if entries, _ := os.ReadDir(fx.layout().NodeDir()); len(entries) != 2 { // 1 y current
				t.Errorf("runtimes/node = %v", entries)
			}
		})
	})

	t.Run("Node que falla: pi falla y los demás siguen", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		fx.failing[agent.NodeID] = true
		_, err := fx.install(t, "pi", "claude")
		cmdErr := requireCode(t, err, "agent.install_failed", CategoryGeneral)
		details := cmdErr.Details.(AgentResult)
		if o := outcome(t, details, "pi"); o.Status != agent.StatusFailed {
			t.Errorf("pi = %+v", o)
		}
		if o := outcome(t, details, "claude"); o.Status != agent.StatusInstalled {
			t.Errorf("claude = %+v", o)
		}
		if details.Node == nil || details.Node.Status != agent.StatusFailed {
			t.Errorf("node = %+v", details.Node)
		}
	})
}

// Spec agentes: actualizar todos, uno solo, nada instalado, conservar la
// anterior y una instalación fallida.
func TestAgentUpgrade(t *testing.T) {
	setup := func(t *testing.T) *agentFixture {
		fx := newAgentFixture(t, nil)
		fx.versions["claude"] = []string{"2.1.336", "2.2.0", "2.2.0", "2.3.0"}
		fx.versions["codex"] = []string{"0.174.0", "0.174.0"}
		if _, err := fx.install(t, "claude", "codex"); err != nil {
			t.Fatal(err)
		}
		return fx
	}

	t.Run("Actualizar todos", func(t *testing.T) {
		fx := setup(t)
		res, err := fx.upgrade(t)
		if err != nil {
			t.Fatal(err)
		}
		if o := outcome(t, res, "claude"); o.Status != agent.StatusUpdated || o.PreviousVersion != "2.1.336" || o.Version != "2.2.0" {
			t.Errorf("claude = %+v", o)
		}
		if o := outcome(t, res, "codex"); o.Status != agent.StatusUnchanged || o.Version != "0.174.0" {
			t.Errorf("codex = %+v", o)
		}
		if len(res.Agents) != 2 {
			t.Errorf("solo los instalados: %+v", res.Agents)
		}
		if !strings.Contains(res.Text(), "claude: actualizado de 2.1.336 a 2.2.0") || !strings.Contains(res.Text(), "codex: ya estaba en la última versión (0.174.0)") {
			t.Errorf("Text() = %q", res.Text())
		}
		// Sin cambios, la versión nueva se borra: codex sigue en releases/1.
		if entries, _ := os.ReadDir(fx.layout().ReleasesDir("codex")); len(entries) != 1 || fx.current(t, "codex") != "releases/1" {
			t.Errorf("codex: %v, current %q", entries, fx.current(t, "codex"))
		}
	})

	t.Run("Actualizar sin cortar sesiones: se conserva la anterior inmediata", func(t *testing.T) {
		fx := setup(t)
		if _, err := fx.upgrade(t, "claude"); err != nil { // 2.2.0 en releases/2
			t.Fatal(err)
		}
		if _, err := fx.upgrade(t, "claude"); err != nil { // 2.2.0 otra vez: sin cambios
			t.Fatal(err)
		}
		if _, err := fx.upgrade(t, "claude"); err != nil { // 2.3.0 en releases/3, borra la 1
			t.Fatal(err)
		}
		var got []string
		entries, _ := os.ReadDir(fx.layout().ReleasesDir("claude"))
		for _, e := range entries {
			got = append(got, e.Name())
		}
		if fx.current(t, "claude") != "releases/3" || !slices.Equal(got, []string{"2", "3"}) {
			t.Errorf("current %q, versiones %v", fx.current(t, "claude"), got)
		}
	})

	t.Run("Actualizar uno solo", func(t *testing.T) {
		fx := setup(t)
		res, err := fx.upgrade(t, "claude")
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Agents) != 1 || res.Agents[0].ID != "claude" {
			t.Errorf("resultado = %+v", res.Agents)
		}
		codex := 0
		for _, s := range fx.installs {
			if agentOf(s.Dir) == "codex" {
				codex++
			}
		}
		if codex != 1 || fx.current(t, "codex") != "releases/1" {
			t.Errorf("codex no debía instalarse de nuevo (%d instalaciones)", codex)
		}
	})

	t.Run("Nada instalado: código 0, sin Docker", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		res, err := fx.upgrade(t)
		if err != nil || len(res.Agents) != 0 || fx.docker != 0 {
			t.Fatalf("upgrade = %+v, %v, docker %d", res, err, fx.docker)
		}
		if res.Text() != "No hay agentes instalados que actualizar" {
			t.Errorf("Text() = %q", res.Text())
		}
	})

	t.Run("agente sin instalar: agent.not_installed", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		_, err := fx.upgrade(t, "codex")
		requireCode(t, err, "agent.not_installed", CategoryGeneral)
		if fx.docker != 0 {
			t.Error("no debía usar Docker")
		}
	})

	// Node falla al actualizarse, pero el anterior cumple y pi se actualiza:
	// el comando falla igual, porque Node no se pudo actualizar.
	t.Run("Node que falla al actualizar: agent.install_failed aunque pi se actualice", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		fx.versions["pi"] = []string{"1.8.0", "1.9.0"}
		if _, err := fx.install(t, "pi"); err != nil {
			t.Fatal(err)
		}
		fx.failing[agent.NodeID] = true
		_, err := fx.upgrade(t, "pi")
		cmdErr := requireCode(t, err, "agent.install_failed", CategoryGeneral)
		if !strings.Contains(cmdErr.Message, "node: ") {
			t.Errorf("el mensaje %q debe nombrar a node", cmdErr.Message)
		}
		details := cmdErr.Details.(AgentResult)
		if details.Node == nil || details.Node.Status != agent.StatusFailed {
			t.Errorf("node = %+v", details.Node)
		}
		if o := outcome(t, details, "pi"); o.Status != agent.StatusUpdated || o.Version != "1.9.0" {
			t.Errorf("pi = %+v", o)
		}
		if target, _ := os.Readlink(fx.layout().NodeCurrent()); target != "1/installs/node/24.11.1" {
			t.Errorf("el Node anterior debía seguir activo: current → %q", target)
		}
	})

	t.Run("Sin red al actualizar: agent.install_failed y la versión anterior intacta", func(t *testing.T) {
		fx := setup(t)
		wrapper, _ := os.ReadFile(fx.layout().Wrapper("claude"))
		fx.failing["claude"] = true
		_, err := fx.upgrade(t, "claude")
		requireCode(t, err, "agent.install_failed", CategoryGeneral)
		if fx.current(t, "claude") != "releases/1" {
			t.Errorf("current → %q", fx.current(t, "claude"))
		}
		if entries, _ := os.ReadDir(fx.layout().ReleasesDir("claude")); len(entries) != 1 {
			t.Errorf("la versión fallida debía borrarse: %v", entries)
		}
		if after, _ := os.ReadFile(fx.layout().Wrapper("claude")); string(after) != string(wrapper) {
			t.Error("el envoltorio no debía cambiar")
		}
	})
}

// cancelAt envuelve el aplicador del fixture: cancel corre antes del primer
// plan para el que before dice que sí, o después del primero para el que
// after dice que sí, como un `q` → cancelar del manager en ese momento.
func cancelAt(fx *agentFixture, cancel context.CancelFunc, before, after func(plan.Plan) bool) {
	inner := fx.deps.applier
	fx.deps.applier = &openRecordingApplier{fn: func(ctx context.Context, p plan.Plan) error {
		if before != nil && before(p) {
			cancel()
		}
		err := inner.Apply(ctx, p)
		if after != nil && after(p) {
			cancel()
		}
		return err
	}}
}

// activates dice si p activa una versión: cambia el enlace current.
func activates(p plan.Plan) bool {
	return slices.ContainsFunc(p.Steps, func(s plan.Step) bool {
		l, ok := s.(plan.SymlinkStep)
		return ok && filepath.Base(l.Link) == "current"
	})
}

// installs dice si p corre un instalador.
func installs(p plan.Plan) bool {
	return slices.ContainsFunc(p.Steps, func(s plan.Step) bool { _, ok := s.(plan.AgentInstallStep); return ok })
}

// Cancelar una actualización deja el agente usable: con la versión que estaba
// en uso si se cancela antes de que termine la activación, o con la nueva si
// ya había terminado. Una primera instalación cancelada se puede repetir.
func TestAgentCancelled(t *testing.T) {
	usable := func(t *testing.T, fx *agentFixture, current string) {
		t.Helper()
		if fx.current(t, "claude") != current {
			t.Errorf("current → %q, quiero %q", fx.current(t, "claude"), current)
		}
		if _, err := os.Stat(filepath.Join(fx.layout().Current("claude"), "instalado")); err != nil {
			t.Errorf("la versión en uso no sirve: %v", err)
		}
		if _, err := os.Stat(fx.layout().Wrapper("claude")); err != nil {
			t.Errorf("falta el envoltorio: %v", err)
		}
	}
	setup := func(t *testing.T) *agentFixture {
		fx := newAgentFixture(t, nil)
		fx.versions["claude"] = []string{"2.1.0", "2.2.0"}
		if _, err := fx.install(t, "claude"); err != nil {
			t.Fatal(err)
		}
		return fx
	}

	t.Run("antes de activar", func(t *testing.T) {
		fx := setup(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cancelAt(fx, cancel, activates, nil)
		_, err := agentInstallAt(ctx, fx.catalogDir, fx.localFile, "", []string{"claude"}, true, fx.deps)
		if err == nil {
			t.Fatal("la actualización cancelada no debía terminar bien")
		}
		usable(t, fx, "releases/1")
		if entries, _ := os.ReadDir(fx.layout().ReleasesDir("claude")); len(entries) != 1 {
			t.Errorf("la versión a medias debía borrarse: %v", entries)
		}
	})

	t.Run("después de activar", func(t *testing.T) {
		fx := setup(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cancelAt(fx, cancel, nil, activates)
		res, err := agentInstallAt(ctx, fx.catalogDir, fx.localFile, "", []string{"claude"}, true, fx.deps)
		if err != nil || outcome(t, res, "claude").Version != "2.2.0" {
			t.Fatalf("%+v, %v", res, err)
		}
		usable(t, fx, "releases/2")
	})

	t.Run("primera instalación", func(t *testing.T) {
		fx := newAgentFixture(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		inner := fx.deps.applier
		cancelAt(fx, cancel, nil, installs)
		if _, err := agentInstallAt(ctx, fx.catalogDir, fx.localFile, "", []string{"claude"}, false, fx.deps); err == nil {
			t.Fatal("la instalación cancelada no debía terminar bien")
		}
		if fx.current(t, "claude") != "" {
			t.Errorf("no debía quedar activa: %q", fx.current(t, "claude"))
		}
		fx.deps.applier = inner
		if res, err := fx.install(t, "claude"); err != nil || outcome(t, res, "claude").Status != agent.StatusInstalled {
			t.Fatalf("repetirla = %+v, %v", res, err)
		}
		usable(t, fx, "releases/1")
	})
}

// El flock de los agentes serializa install y upgrade: con el candado tomado
// por otro proceso, el comando espera.
func TestAgentInstallWaitsForLock(t *testing.T) {
	fx := newAgentFixture(t, nil)
	lockFile, err := acquireSharedLock(context.Background(), fx.deps.lockBase, fx.root, agentsLockName, fx.deps.ownerUID)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := fx.install(t, "claude")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("install no esperó el candado: %v", err)
	case <-timeAfter():
	}
	_ = lockFile.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if fx.current(t, "claude") == "" {
		t.Error("claude debía quedar instalado")
	}
}

func timeAfter() <-chan time.Time { return time.After(300 * time.Millisecond) }

// Si otro proceso actualiza un agente mientras upgrade espera el candado, la
// versión nueva se numera después de la suya y se compara con la que dejó
// activa.
func TestAgentUpgradeReobservesUnderLock(t *testing.T) {
	fx := newAgentFixture(t, nil)
	fx.versions["claude"] = []string{"2.1.336", "2.3.0"}
	if _, err := fx.install(t, "claude"); err != nil {
		t.Fatal(err)
	}
	lockFile, err := acquireSharedLock(context.Background(), fx.deps.lockBase, fx.root, agentsLockName, fx.deps.ownerUID)
	if err != nil {
		t.Fatal(err)
	}
	type out struct {
		res AgentResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		res, err := fx.upgrade(t, "claude")
		done <- out{res, err}
	}()
	<-timeAfter()
	// La otra actualización: releases/2 con 2.2.0, activa.
	l := fx.layout()
	if err := os.MkdirAll(l.ReleaseDir("claude", 2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.ReleaseDir("claude", 2), agent.VersionFile), []byte("2.2.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(l.Current("claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("releases/2", l.Current("claude")); err != nil {
		t.Fatal(err)
	}
	_ = lockFile.Close()
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	if o := outcome(t, r.res, "claude"); o.Status != agent.StatusUpdated || o.PreviousVersion != "2.2.0" || o.Version != "2.3.0" {
		t.Errorf("claude = %+v", o)
	}
	if fx.current(t, "claude") != "releases/3" {
		t.Errorf("current → %q, se esperaba releases/3", fx.current(t, "claude"))
	}
	if _, err := os.Stat(l.ReleaseDir("claude", 2)); err != nil {
		t.Error("la versión que dejó activa el otro proceso es la anterior inmediata y se conserva")
	}
}

// El candado de los agentes va bajo <base>/locks/ con la raíz como clave,
// sin depender de XDG_RUNTIME_DIR ni de TMPDIR, y la espera se cancela.
func TestAgentLockUnderBaseWithRootKey(t *testing.T) {
	fx := newAgentFixture(t, nil)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(t.TempDir(), "otro-run"))
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "otro-tmp"))
	held, err := acquireSharedLock(context.Background(), fx.deps.lockBase, fx.root, agentsLockName, fx.deps.ownerUID)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := os.Stat(sharedLockPath(fx.deps.lockBase, fx.root, agentsLockName)); err != nil {
		t.Fatalf("el candado no está bajo la base: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = fx.deps.localTarget().LockShared(ctx, fx.root, agentsLockName)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("la espera de un flock ocupado no se canceló: %v (%v)", err, time.Since(start))
	}
}

// Spec targets, «Lectura de una raíz de una versión más nueva».
func TestAgentListRootFormatUnsupported(t *testing.T) {
	fx := newAgentFixture(t, nil)
	if err := os.MkdirAll(fx.root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fx.root, "yoby.toml"), []byte("format = 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := agentListAt(context.Background(), fx.catalogDir, fx.localFile, "", fx.deps)
	requireCode(t, err, "target.format_unsupported", CategoryGeneral)
}

// remoteAgentFixture es newAgentFixture con un target remoto `server` cuyo
// servidor corre en el proceso, con su propio home y la raíz ~/yoby. Cada
// conexión es nueva, como dos hosts distintos.
type remoteAgentFixture struct {
	*agentFixture
	srvRoot string
	dials   atomic.Int32
	down    bool
	// cutOn corta la conexión al instalar esos agentes (o node) en el
	// servidor.
	cutOn map[string]bool
}

func newRemoteAgentFixture(t *testing.T) *remoteAgentFixture {
	t.Helper()
	fx := &remoteAgentFixture{agentFixture: newAgentFixture(t, map[string]string{
		"targets/server.toml": "id = \"server\"\nssh = \"srv\"\nroot = \"~/yoby\"\n",
	})}
	home := t.TempDir()
	fx.srvRoot = filepath.Join(home, "yoby")
	remoteDial = func(context.Context, target.Resolved) (*remoteTarget, error) {
		fx.dials.Add(1)
		if fx.down {
			return nil, NewError(CategoryGeneral, "target.ssh_failed", "ssh: connect to host srv: Connection refused")
		}
		lt := fx.deps.localTarget()
		lt.info = targetInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, UID: os.Getuid(), GID: os.Getgid(), Home: home}
		var conn *remoteConn
		inner := lt.applier
		lt.applier = applierFunc(func(ctx context.Context, p plan.Plan) error {
			for _, s := range p.Steps {
				if st, ok := s.(plan.AgentInstallStep); ok && fx.cutOn[agentOf(st.Dir)] {
					conn.cut()
					return errors.New("docker run: la instalación no terminó")
				}
			}
			return inner.Apply(ctx, p)
		})
		conn = connectRemote(t, lt)
		var once sync.Once
		conn.port.closeConn = func() error {
			once.Do(func() { _ = conn.toSrv.Close(); <-conn.done })
			return nil
		}
		return conn.port, nil
	}
	t.Cleanup(func() { remoteDial = dialRemoteTarget })
	return fx
}

func (fx *remoteAgentFixture) installOn(tgt string, names ...string) (AgentResult, error) {
	return agentInstallAt(context.Background(), fx.catalogDir, fx.localFile, tgt, names, false, fx.deps)
}

// Un corte de SSH al instalar un agente o Node interrumpe el lote con
// target.ssh_failed, no con agent.install_failed, y no sigue con el resto.
func TestAgentRemoteInstallCut(t *testing.T) {
	for _, tc := range []struct{ name, cut, first string }{{"agente", "claude", "claude"}, {"node", agent.NodeID, "pi"}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newRemoteAgentFixture(t)
			fx.cutOn = map[string]bool{tc.cut: true}
			_, err := fx.installOn("server", tc.first, "codex")
			requireCode(t, err, "target.ssh_failed", CategoryGeneral)
			typed, _ := AsError(err)
			if typed == nil || typed.Details == nil {
				t.Fatalf("el error debía llevar el resultado parcial: %#v", err)
			}
			for _, s := range fx.installs {
				if agentOf(s.Dir) == "codex" {
					t.Error("después del corte no debía seguir con codex")
				}
			}
		})
	}
}

// Las sugerencias de un agente ya instalado en un servidor repiten su target.
func TestAgentRemoteSuggestionRepeatsTarget(t *testing.T) {
	fx := newRemoteAgentFixture(t)
	if _, err := fx.installOn("server", "claude"); err != nil {
		t.Fatal(err)
	}
	res, err := fx.installOn("server", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text(), "`yoby agent upgrade claude --target server`") {
		t.Errorf("la sugerencia debía repetir el target:\n%s", res.Text())
	}
}

// En un servidor, la sugerencia de una experiencia incompatible repite su
// target.
func TestIncompatibleExperienceSuggestionRepeatsTarget(t *testing.T) {
	wsID, _ := catalog.ParseID("api-fix")
	_, err := validateWorkspaceExperience(wsID, testExperienceIdentity(t, "4", false), nil, " --target remoto")
	requireCode(t, err, "experience.image_incompatible", CategoryGeneral)
	if !strings.Contains(err.Error(), "`yoby experience upgrade api-fix --target remoto`") {
		t.Errorf("mensaje = %v", err)
	}
	err = mapWorkspaceImageError(wsID, "ghcr.io/x@sha256:1", local.ErrDockerImageMissing, " --target remoto")
	requireCode(t, err, "experience.image_missing", CategoryGeneral)
	if !strings.Contains(err.Error(), "`yoby experience upgrade api-fix --target remoto`") {
		t.Errorf("mensaje = %v", err)
	}
}

// Spec agentes, «Target de los comandos de agentes», y targets, «Agente
// desconocido en un servidor apagado» y «Dos instalaciones de agentes desde
// dos hosts».
func TestAgentRemoteTarget(t *testing.T) {
	ctx := context.Background()
	t.Run("instalar y listar en un servidor", func(t *testing.T) {
		fx := newRemoteAgentFixture(t)
		fx.versions["claude"] = []string{"2.1.0"}
		res, err := fx.installOn("server", "claude")
		if err != nil {
			t.Fatal(err)
		}
		if o := outcome(t, res, "claude"); o.Version != "2.1.0" {
			t.Fatalf("resultado: %+v", o)
		}
		if _, err := os.Stat(filepath.Join(fx.srvRoot, "user", "agents", "claude")); err != nil {
			t.Fatalf("claude debía quedar en user/agents/ del servidor: %v", err)
		}
		if _, err := os.Stat(fx.root); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("la raíz de la máquina actual no debía cambiar: %v", err)
		}
		remote, err := agentListAt(ctx, fx.catalogDir, fx.localFile, "server", fx.deps)
		if err != nil {
			t.Fatal(err)
		}
		local, err := agentListAt(ctx, fx.catalogDir, fx.localFile, "", fx.deps)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range remote.Agents {
			if e.ID == "claude" && e.Version != "2.1.0" {
				t.Errorf("list --target server: %+v", e)
			}
		}
		for _, e := range local.Agents {
			if e.ID == "claude" && e.Installed {
				t.Errorf("list sin --target no debía ver el agente del servidor: %+v", e)
			}
		}
	})
	t.Run("target desconocido", func(t *testing.T) {
		fx := newRemoteAgentFixture(t)
		_, err := fx.installOn("nada", "claude")
		requireCode(t, err, "target.not_found", CategoryGeneral)
		_, err = agentListAt(ctx, fx.catalogDir, fx.localFile, "nada", fx.deps)
		requireCode(t, err, "target.not_found", CategoryGeneral)
		if fx.dials.Load() != 0 || len(fx.installs) != 0 {
			t.Errorf("sin conexión ni instalación: %d conexiones, %d instalaciones", fx.dials.Load(), len(fx.installs))
		}
	})
	t.Run("agente desconocido en un servidor apagado", func(t *testing.T) {
		fx := newRemoteAgentFixture(t)
		fx.down = true
		_, err := fx.installOn("server", "nada")
		requireCode(t, err, "agent.not_found", CategoryGeneral)
		if fx.dials.Load() != 0 {
			t.Error("no debía conectarse")
		}
		_, err = fx.installOn("server", "claude")
		requireCode(t, err, "target.ssh_failed", CategoryGeneral)
	})
	t.Run("upgrade de un agente que no está en el servidor", func(t *testing.T) {
		fx := newRemoteAgentFixture(t)
		_, err := agentInstallAt(ctx, fx.catalogDir, fx.localFile, "server", []string{"claude"}, true, fx.deps)
		requireCode(t, err, "agent.not_installed", CategoryGeneral)
		if !strings.Contains(err.Error(), "--target server") {
			t.Errorf("la sugerencia debía repetir --target: %v", err)
		}
	})
	t.Run("dos instalaciones desde dos hosts", func(t *testing.T) {
		fx := newRemoteAgentFixture(t)
		// La primera instalación se detiene dentro del candado.
		inside, resume := make(chan struct{}), make(chan struct{})
		var once sync.Once
		rec := fx.deps.applier.(*openRecordingApplier)
		inner := rec.fn
		rec.fn = func(ctx context.Context, p plan.Plan) error {
			for _, s := range p.Steps {
				if st, ok := s.(plan.AgentInstallStep); ok && agentOf(st.Dir) == "claude" {
					once.Do(func() { close(inside); <-resume })
				}
			}
			return inner(ctx, p)
		}
		first := make(chan error, 1)
		go func() { _, err := fx.installOn("server", "claude"); first <- err }()
		<-inside
		second := make(chan error, 1)
		go func() { _, err := fx.installOn("server", "codex"); second <- err }()
		select {
		case err := <-second:
			t.Fatalf("la segunda no esperó a la primera: %v", err)
		case <-timeAfter():
		}
		close(resume)
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		if err := <-second; err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"claude", "codex"} {
			if _, err := os.Stat(filepath.Join(fx.srvRoot, "user", "agents", id)); err != nil {
				t.Errorf("%s debía quedar instalado: %v", id, err)
			}
		}
		if fx.dials.Load() != 2 {
			t.Errorf("esperaba dos conexiones, hubo %d", fx.dials.Load())
		}
	})
}

// agent list espera a un servidor lo mismo que workspace list: el manager lo
// consulta en segundo plano.
func TestAgentListConnectTimeout(t *testing.T) {
	fx := newRemoteAgentFixture(t)
	fx.down = true
	var got time.Duration
	remoteDial = func(ctx context.Context, _ target.Resolved) (*remoteTarget, error) {
		got = connectTimeout(ctx)
		return nil, NewError(CategoryGeneral, "target.ssh_failed", "ssh: connect to host srv: Connection timed out")
	}
	_, err := agentListAt(context.Background(), fx.catalogDir, fx.localFile, "server", fx.deps)
	requireCode(t, err, "target.ssh_failed", CategoryGeneral)
	if got != listConnectTimeout {
		t.Fatalf("plazo de conexión = %v", got)
	}
}
