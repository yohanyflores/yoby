package commands

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/agent"
	"github.com/yohanyflores/yoby/internal/plan"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

// claudeLogin y codexLogin son credenciales completas de la cuenta y la
// organización (o el usuario) dados, con tokens que terminan en mark.
func claudeLogin(account, org, mark string) string {
	return fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"at-%[3]s","refreshToken":"rt-%[3]s","accountUuid":%[1]q,"organizationUuid":%[2]q}}`, account, org, mark)
}

func codexLogin(account, user, mark string) string {
	claims := base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"https://api.openai.com/auth":{"chatgpt_user_id":%q}}`, user))
	return fmt.Sprintf(`{"tokens":{"id_token":"e30.%s.f","access_token":"at-%[2]s","refresh_token":"rt-%[2]s","account_id":%q}}`, claims, mark, account)
}

var agentLogins = map[string]func(account, org, mark string) string{"claude": claudeLogin, "codex": codexLogin}

// failingApplier aplica de verdad, salvo los pasos que fail nombra.
type failingApplier struct {
	fail map[plan.StepKind]error
	// after corre después de cada plan.
	after func(plan.Plan)
}

func (a *failingApplier) Apply(ctx context.Context, p plan.Plan) error {
	for i, s := range p.Steps {
		if err := a.fail[s.Kind()]; err != nil {
			return &local.StepError{Index: i, Step: s, Err: err}
		}
	}
	err := local.NewExecutor().Apply(ctx, p)
	if a.after != nil {
		a.after(p)
	}
	return err
}

// accountEnv es api-fix, del perfil cliente, en la máquina actual o en un
// target remoto, sin Docker.
type accountEnv struct {
	t       *testing.T
	fx      openFixture
	root    string
	lockDir string
	deps    accountDeps
	applier *failingApplier
	// ticks corre uno por cada espera del comando.
	ticks []func()
	// remote es nil en la máquina actual.
	remote *remoteOpenEnv
}

func newAccountEnv(t *testing.T, remote bool) *accountEnv {
	t.Helper()
	e := &accountEnv{t: t, applier: &failingApplier{fail: map[plan.StepKind]error{}}}
	if remote {
		e.remote = newRemoteOpenEnv(t, "", "")
		e.fx, e.root = e.remote.fx, e.remote.rootDir
		e.remote.port.applier = e.applier
		e.lockDir = e.remote.port.workspaceLockBase
		// Lo que hiciera el host en su propia raíz sería un error.
		e.deps.local = localTarget{}
	} else {
		e.fx = setupOpenFixture(t, "", "", "")
		e.root, e.lockDir = e.fx.rootDir, filepath.Join(t.TempDir(), "locks")
		e.deps.local = localTarget{info: targetInfo{UID: os.Getuid(), GID: os.Getgid()}, applier: e.applier, workspaceLockBase: e.lockDir}
	}
	if err := os.MkdirAll(e.root, 0o700); err != nil {
		t.Fatal(err)
	}
	e.deps.connect = connectAnyTarget
	e.deps.interactive = func() bool { return true }
	e.deps.wait = func(ctx context.Context, _ time.Duration) error {
		if len(e.ticks) == 0 {
			t.Error("esperó más de lo previsto")
			return errors.New("sin más esperas")
		}
		tick := e.ticks[0]
		e.ticks = e.ticks[1:]
		tick()
		return ctx.Err()
	}
	return e
}

func bothAccountEnvs(t *testing.T, fn func(t *testing.T, e *accountEnv)) {
	for name, remote := range map[string]bool{"local": false, "remoto": true} {
		t.Run(name, func(t *testing.T) { fn(t, newAccountEnv(t, remote)) })
	}
}

func (e *accountEnv) sessionFile(id string) string {
	return filepath.Join(e.root, "user/identities/cliente", id, map[string]string{"claude": ".credentials.json", "codex": "auth.json"}[id])
}

func (e *accountEnv) accountFile(id, name string) string {
	return filepath.Join(e.root, "user/agent-accounts/cliente", id, name+".json")
}

func (e *accountEnv) login(id, cred string) { writeFixture(e.t, e.sessionFile(id), cred, 0o600) }

func (e *accountEnv) read(path string) string {
	e.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		e.t.Fatal(err)
	}
	return string(data)
}

func (e *accountEnv) save(id, name string) (AgentAccountResult, error) {
	return agentAccountSaveAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AgentAccountOptions{Agent: id, Account: name, Workspace: "api-fix"}, e.deps)
}

func (e *accountEnv) use(id, name string) (AgentAccountResult, error) {
	return agentAccountUseAt(context.Background(), e.fx.catalogDir, e.fx.localFile, AgentAccountOptions{Agent: id, Account: name, Workspace: "api-fix"}, e.deps)
}

func (e *accountEnv) add(ctx context.Context, id, name string, edit ...func(*AgentAccountOptions)) (AgentAccountResult, error) {
	opts := AgentAccountOptions{Agent: id, Account: name, Workspace: "api-fix", New: true}
	for _, fn := range edit {
		fn(&opts)
	}
	return agentAccountUseAt(ctx, e.fx.catalogDir, e.fx.localFile, opts, e.deps)
}

func (e *accountEnv) list(ws string) AgentAccountListResult {
	e.t.Helper()
	res, err := agentAccountListAt(context.Background(), e.fx.catalogDir, e.fx.localFile, ws, e.deps)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

// state resume las cuentas de un agente: «personal* trabajo rota!», y «+» si la
// sesión en uso no está guardada.
func (e *accountEnv) state(id string) string {
	e.t.Helper()
	var out []string
	for _, a := range e.list("api-fix").Agents {
		if a.Agent != id {
			continue
		}
		for _, acc := range a.Accounts {
			out = append(out, acc.Name+strings.Repeat("*", btoi(acc.Active))+strings.Repeat("!", btoi(acc.Damaged)))
		}
		if a.Unsaved {
			out = append(out, "+")
		}
	}
	return strings.Join(out, " ")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (e *accountEnv) requireState(id, want string) {
	e.t.Helper()
	if got := e.state(id); got != want {
		e.t.Errorf("cuentas de %s = %q, esperaba %q", id, got, want)
	}
}

func requireStatus(t *testing.T, res AgentAccountResult, err error, want agent.AccountStatus) {
	t.Helper()
	if err != nil || res.Status != want {
		t.Fatalf("resultado = %+v, %v; esperaba %s", res, err, want)
	}
}

// requireRefused exige el código, los textos en el mensaje y que no cambie nada.
func (e *accountEnv) requireRefused(code string, texts []string, fn func() (AgentAccountResult, error)) {
	e.t.Helper()
	before := e.tree()
	_, err := fn()
	if !isCode(err, code) || !containsAll(err.Error(), texts...) || CategoryOf(err) != CategoryGeneral {
		e.t.Errorf("error = %v, esperaba %s con %q", err, code, texts)
	}
	if after := e.tree(); after != before {
		e.t.Errorf("%s cambió algo:\n%s\nantes:\n%s", code, after, before)
	}
}

func (e *accountEnv) tree() string {
	e.t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(e.root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %s\n", p, d.Type())
		if d.Type().IsRegular() {
			b.WriteString(e.read(p))
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return b.String()
}

func TestAgentAccountSave(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		// Sin sesión: no guarda nada ni crea carpetas.
		e.requireRefused("agent.account_no_session", []string{"codex", "cliente"}, func() (AgentAccountResult, error) { return e.save("codex", "personal") })

		// Primera cuenta.
		first := claudeLogin("u1", "o1", "p1")
		e.login("claude", first)
		e.requireState("claude", "+")
		res, err := e.save("claude", "personal")
		requireStatus(t, res, err, agent.AccountSaved)
		if res.Identity != "cliente" || res.Workspace != "api-fix" || !strings.Contains(res.Text(), "personal") {
			t.Errorf("resultado = %+v", res)
		}
		e.requireState("claude", "personal*")
		if e.read(e.sessionFile("claude")) != first {
			t.Error("save cambió la sesión")
		}
		// Otra vez: la actualiza.
		e.login("claude", claudeLogin("u1", "o1", "p2"))
		res, err = e.save("claude", "personal")
		requireStatus(t, res, err, agent.AccountUpdated)
		if !strings.Contains(e.read(e.accountFile("claude", "personal")), "rt-p2") {
			t.Error("lo guardado no quedó al día")
		}

		// El mismo usuario en otra organización es otra cuenta, y no puede
		// llevar el nombre de la primera.
		e.login("claude", claudeLogin("u1", "o2", "w1"))
		e.requireRefused("agent.account_exists", []string{"personal"}, func() (AgentAccountResult, error) { return e.save("claude", "personal") })
		res, err = e.save("claude", "trabjo")
		requireStatus(t, res, err, agent.AccountSaved)
		e.requireState("claude", "personal trabjo*")

		// Corregir el nombre.
		res, err = e.save("claude", "trabajo")
		requireStatus(t, res, err, agent.AccountRenamed)
		if res.Previous != "trabjo" {
			t.Errorf("nombre anterior = %q", res.Previous)
		}
		e.requireState("claude", "personal trabajo*")

		// Una cuenta dañada no se reemplaza, y el error dice qué archivo es.
		writeFixture(t, e.accountFile("claude", "rota"), "{", 0o600)
		e.requireRefused("agent.account_invalid", []string{e.accountFile("claude", "rota")}, func() (AgentAccountResult, error) { return e.save("claude", "rota") })
		e.requireState("claude", "personal rota! trabajo*")
		if text := e.list("api-fix").Text(); !containsAll(text, "trabajo (activa)", "rota (dañada: "+e.accountFile("claude", "rota")+")", "codex\n  sin cuentas") {
			t.Errorf("lista:\n%s", text)
		}

		// Una clave de API no es una cuenta.
		e.login("codex", `{"OPENAI_API_KEY":"sk-1"}`)
		e.requireRefused("agent.account_unsupported", []string{"codex"}, func() (AgentAccountResult, error) { return e.save("codex", "api") })
	})
}

func TestAgentAccountUse(t *testing.T) {
	for id, login := range agentLogins {
		t.Run(id, func(t *testing.T) {
			bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
				talk := filepath.Join(filepath.Dir(e.sessionFile(id)), "projects", "conversación.jsonl")
				writeFixture(t, talk, "hola", 0o600)
				e.login(id, login("u2", "o2", "w1"))
				if _, err := e.save(id, "trabajo"); err != nil {
					t.Fatal(err)
				}
				e.login(id, login("u1", "o1", "p1"))
				if _, err := e.save(id, "personal"); err != nil {
					t.Fatal(err)
				}
				// El agente renueva su sesión después de guardarla.
				e.login(id, login("u1", "o1", "p2"))

				res, err := e.use(id, "trabajo")
				requireStatus(t, res, err, agent.AccountActivated)
				if res.Previous != "personal" || res.Notice == "" || len(res.Warnings) != 0 {
					t.Errorf("resultado = %+v", res)
				}
				if id == "codex" && !containsAll(res.Text(), "anterior", "codex resume <ID>", "/rename") {
					t.Errorf("aviso = %s", res.Text())
				}
				e.requireState(id, "personal trabajo*")
				if !strings.Contains(e.read(e.sessionFile(id)), "rt-w1") || e.read(talk) != "hola" {
					t.Error("la sesión no es la de trabajo, o cambió la conversación")
				}

				// Ya activa: queda al día lo guardado.
				e.login(id, login("u2", "o2", "w2"))
				res, err = e.use(id, "trabajo")
				requireStatus(t, res, err, agent.AccountUnchanged)
				if !strings.Contains(e.read(e.accountFile(id, "trabajo")), "rt-w2") || !strings.Contains(e.read(e.sessionFile(id)), "rt-w2") {
					t.Error("lo guardado o la sesión no son los renovados")
				}

				// Volver, con la credencial renovada.
				res, err = e.use(id, "personal")
				requireStatus(t, res, err, agent.AccountActivated)
				if !strings.Contains(e.read(e.sessionFile(id)), "rt-p2") {
					t.Error("la sesión renovada se perdió")
				}

				e.requireRefused("agent.account_not_found", []string{"otra", "--new"}, func() (AgentAccountResult, error) { return e.use(id, "otra") })
				writeFixture(t, e.accountFile(id, "rota"), `{"credential":{}}`, 0o600)
				e.requireRefused("agent.account_invalid", []string{e.accountFile(id, "rota")}, func() (AgentAccountResult, error) { return e.use(id, "rota") })

				// Una sesión iniciada a mano, sin guardar.
				e.login(id, login("u9", "o9", "x"))
				e.requireRefused("agent.account_unsaved", []string{"account save " + id}, func() (AgentAccountResult, error) { return e.use(id, "trabajo") })
				// Una credencial a la que le falta un token.
				for _, bad := range []string{strings.Replace(login("u1", "o1", "x"), "rt-x", "", 1), "{"} {
					e.login(id, bad)
					e.requireRefused("agent.account_invalid", []string{e.sessionFile(id)}, func() (AgentAccountResult, error) { return e.use(id, "trabajo") })
				}
				// Sin sesión.
				if err := os.Remove(e.sessionFile(id)); err != nil {
					t.Fatal(err)
				}
				res, err = e.use(id, "personal")
				requireStatus(t, res, err, agent.AccountActivated)
				e.requireState(id, "personal* rota! trabajo")
			})
		})
	}
}

// Los secretos de otras cosas en el mismo archivo no cambian, y la etiqueta de
// Claude se repone; si no se puede, es un aviso.
func TestAgentAccountUseClaudeFiles(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		state := filepath.Join(filepath.Dir(e.sessionFile("claude")), ".claude.json")
		label := func(account, org, name string) string {
			return fmt.Sprintf(`{"mcpServers":{"x":1},"oauthAccount":{"accountUuid":%q,"organizationUuid":%q,"organizationName":%q}}`, account, org, name)
		}
		for _, c := range [][4]string{{"u2", "o2", "w", "trabajo"}, {"u1", "o1", "p", "personal"}} {
			writeFixture(t, state, label(c[0], c[1], "Org-"+c[3]), 0o600)
			e.login("claude", `{"plugins":{"k":"intacto"},`+claudeLogin(c[0], c[1], c[2])[1:])
			if _, err := e.save("claude", c[3]); err != nil {
				t.Fatal(err)
			}
		}
		res, err := e.use("claude", "trabajo")
		requireStatus(t, res, err, agent.AccountActivated)
		if len(res.Warnings) != 0 || !containsAll(e.read(state), "Org-trabajo", "mcpServers") {
			t.Errorf("avisos %v, .claude.json = %s", res.Warnings, e.read(state))
		}
		if !strings.Contains(e.read(e.sessionFile("claude")), "intacto") {
			t.Error("se perdió un secreto que no es de la cuenta")
		}
		// Si la etiqueta falla, el cambio ya está hecho.
		if err := os.WriteFile(state, []byte("SECRETO{"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err = e.use("claude", "personal")
		requireStatus(t, res, err, agent.AccountActivated)
		if len(res.Warnings) != 1 || strings.Contains(res.Text(), "SECRETO") || !strings.Contains(res.Text(), "Aviso: la cuenta ya cambió") {
			t.Errorf("resultado = %s", res.Text())
		}
		e.requireState("claude", "personal* trabajo")
	})
}

// Si un paso falla, lo guardado sigue y la sesión no cambia.
func TestAgentAccountApplyFails(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		for _, c := range [][2]string{{"u2", "trabajo"}, {"u1", "personal"}} {
			e.login("codex", codexLogin(c[0], "o", c[1]))
			if _, err := e.save("codex", c[1]); err != nil {
				t.Fatal(err)
			}
		}
		e.applier.fail[plan.KindAgentAccountActivate] = errors.New("sin espacio")
		_, err := e.use("codex", "trabajo")
		if !isCode(err, "agent.account_failed") || !strings.Contains(err.Error(), "sin espacio") {
			t.Errorf("error = %v", err)
		}
		e.requireState("codex", "personal* trabajo")
	})
}

func TestAgentAccountBadRequests(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		for _, id := range []string{"opencode", "agy", "nada", ""} {
			_, err := e.save(id, "personal")
			if !isCode(err, "agent.account_unsupported") || !containsAll(err.Error(), "claude", "codex") {
				t.Errorf("%q: %v", id, err)
			}
		}
		for _, name := range []string{"", "../x", "Mi Cuenta", "a/b", ".x"} {
			if _, err := e.use("claude", name); !isCode(err, "cli.usage") {
				t.Errorf("%q: %v", name, err)
			}
		}
		if e.remote != nil && e.remote.dials != 0 {
			t.Error("se conectó antes de validar los argumentos")
		}
		opts := AgentAccountOptions{Agent: "claude", Account: "personal", Workspace: "nada"}
		if _, err := agentAccountSaveAt(context.Background(), e.fx.catalogDir, e.fx.localFile, opts, e.deps); !isCode(err, "workspace.not_found") {
			t.Errorf("workspace inexistente: %v", err)
		}

		// Una raíz que pueden leer otros, y una más nueva que yoby.
		e.login("claude", claudeLogin("u1", "o1", "p"))
		if err := os.Chmod(e.root, 0o755); err != nil {
			t.Fatal(err)
		}
		e.requireRefused("workspace.insecure_root", nil, func() (AgentAccountResult, error) { return e.save("claude", "personal") })
		if err := os.Chmod(e.root, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(e.root, "yoby.toml"), "format = 99\n", 0o600)
		e.requireRefused("target.format_unsupported", nil, func() (AgentAccountResult, error) { return e.save("claude", "personal") })
	})
}

// Las cuentas son del perfil en un target: las comparten sus workspaces, y no
// las ven otro perfil ni otro target.
func TestAgentAccountScope(t *testing.T) {
	e := newAccountEnv(t, false)
	writeCatalog(t, e.fx, map[string]string{
		"identities/personal.toml":  "id = \"personal\"\n",
		"projects/api/project.toml": "id = \"api\"\nidentities = [\"cliente\", \"personal\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n",
		"workspaces/otra-api.toml":  wsTOML("otra-api", "laptop"),
		"workspaces/web-fix.toml":   "id = \"web-fix\"\nproject = \"api\"\ntarget = \"laptop\"\nidentity = \"personal\"\n",
	})
	other := filepath.Join(e.root, "user/identities/personal/codex/auth.json")
	writeFixture(t, other, codexLogin("u7", "o7", "otro"), 0o600)
	for _, c := range [][2]string{{"u2", "trabajo"}, {"u1", "personal"}} {
		e.login("codex", codexLogin(c[0], "o", c[1]))
		if _, err := e.save("codex", c[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.use("codex", "trabajo"); err != nil {
		t.Fatal(err)
	}
	same, web := e.list("otra-api"), e.list("web-fix")
	if codex := same.Agents[1]; len(codex.Accounts) != 2 || !codex.Accounts[1].Active {
		t.Errorf("otra-api = %+v", same)
	}
	if codex := web.Agents[1]; len(codex.Accounts) != 0 || !codex.Unsaved || web.Identity != "personal" {
		t.Errorf("web-fix = %+v", web)
	}
	if !strings.Contains(e.read(other), "rt-otro") {
		t.Error("cambió la sesión de otro perfil")
	}

	// Un target remoto del mismo catálogo tiene las suyas.
	r := newAccountEnv(t, true)
	r.login("codex", codexLogin("u1", "o", "r"))
	if _, err := r.save("codex", "personal"); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(r.fx.rootDir); len(entries) != 0 {
		t.Errorf("escribió en la raíz de la máquina actual: %v", entries)
	}
}

// `use` nombra los otros workspaces que cambian: los del mismo perfil y target.
func TestAgentAccountAlsoAffected(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		ctx := context.Background()
		here, there := "laptop", "remoto"
		if e.remote != nil {
			here, there = there, here
		}
		for _, c := range [][2]string{{"u2", "trabajo"}, {"u1", "personal"}} {
			e.login("codex", codexLogin(c[0], "o", c[1]))
			if _, err := e.save("codex", c[1]); err != nil {
				t.Fatal(err)
			}
		}
		check := func(what string, res AgentAccountResult, err error, status agent.AccountStatus, line string, want ...string) {
			t.Helper()
			requireStatus(t, res, err, status)
			if !slices.Equal(res.AlsoAffected, want) {
				t.Errorf("%s: also_affected = %v, esperaba %v", what, res.AlsoAffected, want)
			}
			text := res.Text()
			if line == "" && strings.Contains(text, "También") || !strings.Contains(text, line) {
				t.Errorf("%s: texto = %s", what, text)
			}
			data, _ := json.Marshal(res)
			if strings.Contains(string(data), "also_affected") != (len(want) > 0) {
				t.Errorf("%s: json = %s", what, data)
			}
		}

		// Ninguno más con ese perfil y ese target: los de otro perfil y los de
		// otro target no cuentan.
		writeCatalog(t, e.fx, map[string]string{
			"identities/personal.toml":   "id = \"personal\"\n",
			"projects/api/project.toml":  "id = \"api\"\nidentities = [\"cliente\", \"personal\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n",
			"workspaces/api-remoto.toml": wsTOML("api-remoto", there),
			"workspaces/web-fix.toml":    "id = \"web-fix\"\nproject = \"api\"\ntarget = \"" + here + "\"\nidentity = \"personal\"\n",
		})
		res, err := e.use("codex", "trabajo")
		check("sin otros", res, err, agent.AccountActivated, "")

		writeCatalog(t, e.fx, map[string]string{
			"workspaces/web.toml":  wsTOML("web", here),
			"workspaces/docs.toml": wsTOML("docs", here),
		})
		res, err = e.use("codex", "personal")
		check("use", res, err, agent.AccountActivated, "También cambió en: docs, web.", "docs", "web")
		res, err = e.use("codex", "personal")
		check("ya activa", res, err, agent.AccountUnchanged, "")
		res, err = e.save("codex", "personal")
		check("save", res, err, agent.AccountUpdated, "")

		// --new sin espera: quita la sesión, y la segunda vez ya no hay ninguna.
		asJSON := func(o *AgentAccountOptions) { o.JSON = true }
		res, err = e.add(ctx, "codex", "nueva", asJSON)
		check("--new sin espera", res, err, agent.AccountSignedOut, "También quedó sin sesión en: docs, web.", "docs", "web")
		res, err = e.add(ctx, "codex", "nueva", asJSON)
		check("--new sin sesión previa", res, err, agent.AccountSignedOut, "")

		// --new con espera: avisa antes de esperar, y al terminar dice que cambió.
		if _, err := e.use("codex", "personal"); err != nil {
			t.Fatal(err)
		}
		var progress bytes.Buffer
		e.ticks = []func(){func() {
			said := progress.String()
			if i := strings.Index(said, "También quedó sin sesión en: docs, web.\n"); i < 0 || i > strings.Index(said, "Esperando") {
				t.Errorf("antes de esperar dijo: %s", said)
			}
			e.login("codex", codexLogin("u3", "o", "n"))
		}}
		res, err = e.add(ctx, "codex", "nueva", func(o *AgentAccountOptions) { o.Progress = &progress })
		check("--new con espera", res, err, agent.AccountSaved, "También cambió en: docs, web.", "docs", "web")

		// Sin sesión previa no se quitó nada, pero la nueva sí les llega.
		if err := os.Remove(e.sessionFile("codex")); err != nil {
			t.Fatal(err)
		}
		progress.Reset()
		e.ticks = []func(){func() { e.login("codex", codexLogin("u4", "o", "m")) }}
		res, err = e.add(ctx, "codex", "otra", func(o *AgentAccountOptions) { o.Progress = &progress })
		check("--new con espera y sin sesión previa", res, err, agent.AccountSaved, "También cambió en: docs, web.", "docs", "web")
		if strings.Contains(progress.String(), "También") {
			t.Errorf("no se quitó ninguna sesión: %s", &progress)
		}
	})
}

func TestAgentAccountNew(t *testing.T) {
	for id, login := range agentLogins {
		t.Run(id, func(t *testing.T) {
			bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
				ctx := context.Background()
				e.login(id, login("u1", "o1", "p"))
				// La cuenta en uso no está guardada.
				e.requireRefused("agent.account_unsaved", []string{"save " + id + " trabajo"}, func() (AgentAccountResult, error) { return e.add(ctx, id, "trabajo") })
				if _, err := e.save(id, "personal"); err != nil {
					t.Fatal(err)
				}
				e.requireRefused("agent.account_exists", []string{"personal"}, func() (AgentAccountResult, error) { return e.add(ctx, id, "personal") })

				// Un login a medias se sigue esperando, y mientras tanto otro
				// comando de cuentas no queda bloqueado.
				var progress bytes.Buffer
				e.ticks = []func(){
					func() { e.requireState(id, "personal") },
					func() { e.login(id, strings.Replace(login("u2", "o2", "w"), "rt-w", "", 1)) },
					func() { e.login(id, "{") },
					func() { e.login(id, login("u2", "o2", "w")) },
				}
				res, err := e.add(ctx, id, "trabajo", func(o *AgentAccountOptions) { o.Progress = &progress })
				requireStatus(t, res, err, agent.AccountSaved)
				if len(e.ticks) != 0 || res.Previous != "personal" {
					t.Errorf("esperas de más: %d; resultado %+v", len(e.ticks), res)
				}
				if !containsAll(progress.String(), "personal quedó guardada", "trabajo", "Ctrl+C") {
					t.Errorf("indicaciones = %s", &progress)
				}
				e.requireState(id, "personal trabajo*")

				// La misma cuenta otra vez: no la renombra ni la cierra.
				e.ticks = []func(){func() { e.login(id, login("u1", "o1", "p3")) }}
				_, err = e.add(ctx, id, "otra")
				if !isCode(err, "agent.account_exists") || !strings.Contains(err.Error(), "personal") {
					t.Errorf("misma cuenta: %v", err)
				}
				e.requireState(id, "personal* trabajo")

				// Otro comando se quedó con el nombre durante la espera.
				e.ticks = []func(){func() {
					e.login(id, login("u3", "o3", "z"))
					if _, err := e.save(id, "nueva"); err != nil {
						t.Error(err)
					}
				}}
				_, err = e.add(ctx, id, "otra")
				if !isCode(err, "agent.account_exists") || !strings.Contains(err.Error(), "nueva") {
					t.Errorf("segunda espera: %v", err)
				}
				e.requireState(id, "nueva* personal trabajo")
			})
		})
	}
}

// La primera de dos esperas pone el nombre; la otra dice cuál.
func TestAgentAccountTwoWaits(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		ctx := context.Background()
		inner := *e
		inner.ticks = []func(){func() { e.login("codex", codexLogin("u2", "o2", "w")) }}
		inner.deps.wait = func(ctx context.Context, _ time.Duration) error {
			tick := inner.ticks[0]
			inner.ticks = inner.ticks[1:]
			tick()
			return nil
		}
		e.ticks = []func(){func() {
			res, err := inner.add(ctx, "codex", "primera")
			requireStatus(t, res, err, agent.AccountSaved)
		}}
		if _, err := e.add(ctx, "codex", "segunda"); !isCode(err, "agent.account_exists") || !strings.Contains(err.Error(), "primera") {
			t.Errorf("segunda = %v", err)
		}
		e.requireState("codex", "primera*")
	})
}

func TestAgentAccountNewWithoutWaiting(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		ctx := context.Background()
		e.login("claude", claudeLogin("u1", "o1", "p"))
		if _, err := e.save("claude", "personal"); err != nil {
			t.Fatal(err)
		}
		// e.ticks está vacío: esperar sería un fallo.
		res, err := e.add(ctx, "claude", "trabajo", func(o *AgentAccountOptions) { o.JSON = true })
		requireStatus(t, res, err, agent.AccountSignedOut)
		if res.Previous != "personal" || !strings.Contains(res.Notice, "yoby agent account save claude trabajo --workspace api-fix") {
			t.Errorf("resultado = %+v", res)
		}
		e.requireState("claude", "personal")
		e.deps.interactive = func() bool { return false }
		res, err = e.add(ctx, "claude", "trabajo")
		requireStatus(t, res, err, agent.AccountSignedOut)
		if res.Previous != "" || !strings.Contains(res.Text(), "sin sesión") {
			t.Errorf("sin sesión previa = %+v", res)
		}
	})
}

// Una interrupción o un corte de SSH en cada estado de la espera deja algo que
// se sigue con un comando.
func TestAgentAccountNewInterrupted(t *testing.T) {
	half := strings.Replace(codexLogin("u2", "o2", "w"), "rt-w", "", 1)
	states := map[string]struct {
		cred  string
		state string
		check func(t *testing.T, e *accountEnv)
	}{
		"sin sesión": {"", "personal", func(t *testing.T, e *accountEnv) {
			res, err := e.use("codex", "personal")
			requireStatus(t, res, err, agent.AccountActivated)
			e.ticks = []func(){func() { e.login("codex", codexLogin("u2", "o2", "w")) }}
			res, err = e.add(context.Background(), "codex", "trabajo")
			requireStatus(t, res, err, agent.AccountSaved)
		}},
		"a medias": {half, "personal", func(t *testing.T, e *accountEnv) {
			e.requireRefused("agent.account_invalid", nil, func() (AgentAccountResult, error) { return e.save("codex", "trabajo") })
			e.requireRefused("agent.account_invalid", nil, func() (AgentAccountResult, error) { return e.use("codex", "personal") })
		}},
		"completa sin guardar": {codexLogin("u2", "o2", "w"), "personal +", func(t *testing.T, e *accountEnv) {
			e.requireRefused("agent.account_unsaved", []string{"save codex trabajo"}, func() (AgentAccountResult, error) {
				return e.add(context.Background(), "codex", "trabajo")
			})
			res, err := e.save("codex", "trabajo")
			requireStatus(t, res, err, agent.AccountSaved)
		}},
	}
	for name, st := range states {
		for _, cut := range []string{"interrupción", "corte"} {
			t.Run(name+" "+cut, func(t *testing.T) {
				bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
					if cut == "corte" && e.remote == nil {
						t.Skip("la máquina actual no tiene conexión que cortar")
					}
					e.login("codex", codexLogin("u1", "o1", "p"))
					if _, err := e.save("codex", "personal"); err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					e.ticks = []func(){func() {
						if st.cred != "" {
							e.login("codex", st.cred)
						}
						if cut == "corte" {
							e.remote.conn.cut()
						} else {
							cancel()
						}
					}}
					_, err := e.add(ctx, "codex", "trabajo")
					want := "agent.account_failed"
					if cut == "corte" {
						want = "target.ssh_failed"
					}
					if !isCode(err, want) || !containsAll(err.Error(), "save codex trabajo", "use codex personal") {
						t.Fatalf("error = %v", err)
					}
					e.requireState("codex", st.state)
					st.check(t, e)
				})
			})
		}
	}
}

// Si se pierde la respuesta de lo último que se aplicó, el target ya terminó.
func TestAgentAccountCutAfterApply(t *testing.T) {
	e := newAccountEnv(t, true)
	e.login("codex", codexLogin("u1", "o1", "p"))
	if _, err := e.save("codex", "personal"); err != nil {
		t.Fatal(err)
	}
	e.ticks = []func(){func() {
		e.login("codex", codexLogin("u2", "o2", "w"))
		e.applier.after = func(plan.Plan) { e.remote.conn.cut() }
	}}
	if _, err := e.add(context.Background(), "codex", "trabajo"); !isCode(err, "target.ssh_failed") {
		t.Fatalf("error = %v", err)
	}
	e.applier.after = nil
	e.requireState("codex", "personal trabajo*")
	e.requireRefused("agent.account_exists", []string{"trabajo"}, func() (AgentAccountResult, error) {
		return e.add(context.Background(), "codex", "trabajo")
	})

	// Un corte al reponer la etiqueta: el cambio está hecho y repetir termina.
	for _, c := range [][2]string{{"u2", "trabajo"}, {"u1", "personal"}} {
		e.login("claude", claudeLogin(c[0], "o", c[1]))
		if _, err := e.save("claude", c[1]); err != nil {
			t.Fatal(err)
		}
	}
	e.applier.after = func(p plan.Plan) {
		if p.Steps[0].Kind() == plan.KindAgentAccountLabel {
			e.remote.conn.cut()
		}
	}
	if _, err := e.use("claude", "trabajo"); !isCode(err, "target.ssh_failed") {
		t.Fatalf("corte en la etiqueta: %v", err)
	}
	e.applier.after = nil
	res, err := e.use("claude", "trabajo")
	requireStatus(t, res, err, agent.AccountUnchanged)
}

func TestAgentAccountNewUnsupported(t *testing.T) {
	e := newAccountEnv(t, false)
	e.ticks = []func(){func() { e.login("codex", `{"OPENAI_API_KEY":"sk-1"}`) }}
	if _, err := e.add(context.Background(), "codex", "api"); !isCode(err, "agent.account_unsupported") {
		t.Errorf("error = %v", err)
	}
}

// Dos comandos a la vez: el segundo espera a que el primero suelte el candado
// y decide con lo que quedó.
func TestAgentAccountsWaitForLock(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		e.login("claude", claudeLogin("u1", "o1", "p"))
		holder := localTarget{workspaceLockBase: e.lockDir}
		release, err := holder.LockShared(context.Background(), e.root, accountsLockName)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := e.save("claude", "personal")
			done <- err
		}()
		select {
		case err := <-done:
			t.Fatalf("no esperó el candado: %v", err)
		case <-time.After(150 * time.Millisecond):
		}
		e.login("claude", claudeLogin("u2", "o2", "w"))
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(e.read(e.accountFile("claude", "personal")), "rt-w") {
			t.Error("observó antes de tener el candado")
		}

		// Cancelar mientras espera termina el comando.
		release, err = holder.LockShared(context.Background(), e.root, accountsLockName)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := e.add(ctx, "claude", "x"); !isCode(err, "agent.account_failed") {
			t.Errorf("cancelado = %v", err)
		}
	})
}

func TestAgentAccountListJSON(t *testing.T) {
	e := newAccountEnv(t, false)
	for _, c := range [][2]string{{"u2", "trabajo"}, {"u1", "personal"}} {
		e.login("claude", claudeLogin(c[0], "o", c[1]))
		if _, err := e.save("claude", c[1]); err != nil {
			t.Fatal(err)
		}
	}
	before := e.tree()
	res := e.list("api-fix")
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	want := `"agents":[{"agent":"claude","session":"complete","unsaved":false,"accounts":[{"name":"personal","active":true,"damaged":false},{"name":"trabajo","active":false,"damaged":false}]},{"agent":"codex","session":"none","unsaved":false,"accounts":[]}]`
	if !strings.Contains(string(data), want) {
		t.Errorf("json = %s", data)
	}
	if e.tree() != before {
		t.Error("list modificó algo")
	}
	e.login("claude", claudeLogin("u5", "o", "x"))
	res = e.list("api-fix")
	if claude := res.Agents[0]; !claude.Unsaved || slices.ContainsFunc(claude.Accounts, func(a AgentAccountEntry) bool { return a.Active }) {
		t.Errorf("sesión sin guardar = %+v", claude)
	}
	if !strings.Contains(res.Text(), "no está guardada") {
		t.Errorf("texto = %s", res.Text())
	}
}

// Escenarios «Workspaces que comparten las cuentas» y «Nadie más»: los de otro
// perfil y los de otro target no cuentan, y sin ninguno shared_with es [].
func TestAgentAccountListSharedWith(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		here, there := "laptop", "remoto"
		if e.remote != nil {
			here, there = there, here
		}
		check := func(what string, want ...string) {
			t.Helper()
			res := e.list("api-fix")
			if res.SharedWith == nil || !slices.Equal(res.SharedWith, append([]string{}, want...)) {
				t.Errorf("%s: shared_with = %#v, esperaba %v", what, res.SharedWith, want)
			}
			data, _ := json.Marshal(res)
			text := res.Text()
			if len(want) == 0 {
				if !strings.Contains(string(data), `"shared_with":[]`) || strings.Contains(text, "vale también") {
					t.Errorf("%s: json = %s\ntexto = %s", what, data, text)
				}
				return
			}
			if line := "Un cambio de cuenta vale también en: " + strings.Join(want, ", ") + "."; !strings.HasSuffix(text, "\n"+line) {
				t.Errorf("%s: texto = %s", what, text)
			}
		}
		writeCatalog(t, e.fx, map[string]string{
			"identities/personal.toml":   "id = \"personal\"\n",
			"projects/api/project.toml":  "id = \"api\"\nidentities = [\"cliente\", \"personal\"]\n\n[[repositories]]\nurl = \"git@github.com:org/api.git\"\n",
			"workspaces/api-remoto.toml": wsTOML("api-remoto", there),
			"workspaces/web-fix.toml":    "id = \"web-fix\"\nproject = \"api\"\ntarget = \"" + here + "\"\nidentity = \"personal\"\n",
		})
		check("otro perfil y otro target")
		writeCatalog(t, e.fx, map[string]string{
			"workspaces/web.toml":  wsTOML("web", here),
			"workspaces/docs.toml": wsTOML("docs", here),
		})
		check("tres del mismo perfil y target", "docs", "web")
	})
}

// WaitLogin: el manager pide la espera sin terminal ni Progress, y SignedOut
// llega una vez, con la sesión ya quitada y antes de esperar.
func TestAgentAccountNewWaitLogin(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		ctx := context.Background()
		here, there := "laptop", "remoto"
		if e.remote != nil {
			here, there = there, here
		}
		writeCatalog(t, e.fx, map[string]string{"workspaces/web.toml": wsTOML("web", here), "workspaces/api-remoto.toml": wsTOML("api-remoto", there)})
		e.deps.interactive = func() bool { return false }
		var signed []AgentAccountResult
		manager := func(o *AgentAccountOptions) {
			o.WaitLogin = true
			o.SignedOut = func(res AgentAccountResult) {
				signed = append(signed, res)
				if e.read(e.sessionFile("codex")) != "" {
					t.Error("SignedOut llegó con la sesión todavía puesta")
				}
				if len(e.ticks) == 0 {
					t.Error("SignedOut llegó después de empezar a esperar")
				}
			}
		}

		// Sin cuenta anterior: Previous vacío y nadie más quedó sin sesión.
		e.ticks = []func(){func() { e.login("codex", codexLogin("u1", "o", "p")) }}
		res, err := e.add(ctx, "codex", "personal", manager)
		requireStatus(t, res, err, agent.AccountSaved)
		if len(signed) != 1 || signed[0].Status != agent.AccountSignedOut || signed[0].Previous != "" || len(signed[0].AlsoAffected) != 0 {
			t.Errorf("SignedOut sin anterior = %+v", signed)
		}
		e.requireState("codex", "personal*")

		// Con anterior: la nombra, con los otros workspaces que la perdieron.
		signed = nil
		e.ticks = []func(){func() { e.login("codex", codexLogin("u2", "o", "w")) }}
		res, err = e.add(ctx, "codex", "trabajo", manager)
		requireStatus(t, res, err, agent.AccountSaved)
		if len(signed) != 1 || signed[0].Previous != "personal" || !slices.Equal(signed[0].AlsoAffected, []string{"web"}) {
			t.Errorf("SignedOut con anterior = %+v", signed)
		}
		if res.Previous != "personal" || len(e.ticks) != 0 {
			t.Errorf("resultado = %+v, esperas sin usar %d", res, len(e.ticks))
		}
		e.requireState("codex", "personal trabajo*")

		// Nombre en uso y sesión sin guardar: falla antes, sin SignedOut.
		signed = nil
		e.requireRefused("agent.account_exists", []string{"personal"}, func() (AgentAccountResult, error) {
			return e.add(ctx, "codex", "personal", manager)
		})
		e.login("codex", codexLogin("u3", "o", "z"))
		e.requireRefused("agent.account_unsaved", nil, func() (AgentAccountResult, error) { return e.add(ctx, "codex", "otra", manager) })
		if len(signed) != 0 {
			t.Errorf("SignedOut sin haber quitado la sesión: %+v", signed)
		}

		// Sin WaitLogin y sin terminal, como hoy: no espera ni avisa.
		if _, err := e.save("codex", "tercera"); err != nil {
			t.Fatal(err)
		}
		res, err = e.add(ctx, "codex", "cuarta", func(o *AgentAccountOptions) {
			o.SignedOut = func(AgentAccountResult) { t.Error("SignedOut sin WaitLogin") }
		})
		requireStatus(t, res, err, agent.AccountSignedOut)
		if !strings.Contains(res.Notice, "save codex cuarta") {
			t.Errorf("sin WaitLogin = %+v", res)
		}
		if AgentLoginHint("codex") == "" || AgentLoginHint("claude") == "" {
			t.Error("AgentLoginHint vacío")
		}
	})
}

// OnlyUnsaved: si mientras tanto la sesión se guardó con otro nombre, save no
// la renombra.
func TestAgentAccountSaveOnlyUnsaved(t *testing.T) {
	bothAccountEnvs(t, func(t *testing.T, e *accountEnv) {
		onlyUnsaved := func(name string) (AgentAccountResult, error) {
			return agentAccountSaveAt(context.Background(), e.fx.catalogDir, e.fx.localFile,
				AgentAccountOptions{Agent: "claude", Account: name, Workspace: "api-fix", OnlyUnsaved: true}, e.deps)
		}
		e.login("claude", claudeLogin("u1", "o", "p"))
		if _, err := e.save("claude", "trabajo"); err != nil {
			t.Fatal(err)
		}
		before := e.tree()
		res, err := onlyUnsaved("personal")
		requireStatus(t, res, err, agent.AccountUnchanged)
		if res.Account != "trabajo" {
			t.Errorf("cuenta = %q, esperaba trabajo", res.Account)
		}
		if e.tree() != before {
			t.Error("save con OnlyUnsaved cambió algo")
		}
		e.requireState("claude", "trabajo*")

		// Sin guardar, guarda como siempre.
		e.login("claude", claudeLogin("u2", "o", "w"))
		res, err = onlyUnsaved("personal")
		requireStatus(t, res, err, agent.AccountSaved)
		e.requireState("claude", "personal* trabajo")
	})
}
