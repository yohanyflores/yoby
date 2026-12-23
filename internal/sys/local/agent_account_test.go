package local

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/yohanyflores/yoby/internal/plan"
)

// accountFixture es una raíz con el perfil cliente.
type accountFixture struct {
	t    *testing.T
	root string
}

func newAccountFixture(t *testing.T) accountFixture {
	t.Helper()
	t.Cleanup(func() { accountRenameHook = nil })
	return accountFixture{t, t.TempDir()}
}

func (f accountFixture) ref(agent, account string) plan.AgentAccountRef {
	return plan.AgentAccountRef{Root: f.root, Identity: "cliente", Agent: agent, Account: account}
}

func (f accountFixture) sessionFile(agent string) string {
	return filepath.Join(f.root, "user/identities/cliente", agent, credentialKinds[agent].file)
}

func (f accountFixture) stateFile() string {
	return filepath.Join(f.root, "user/identities/cliente/claude/.claude.json")
}

func (f accountFixture) accountFile(agent, account string) string {
	return filepath.Join(f.root, "user/agent-accounts/cliente", agent, account+".json")
}

func (f accountFixture) write(path, content string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f accountFixture) read(path string) string {
	f.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f accountFixture) apply(steps ...plan.Step) error {
	return NewExecutor().Apply(context.Background(), plan.Plan{Steps: steps})
}

func (f accountFixture) mustApply(steps ...plan.Step) {
	f.t.Helper()
	if err := f.apply(steps...); err != nil {
		f.t.Fatal(err)
	}
}

func (f accountFixture) observe(agent string) AgentAccounts {
	f.t.Helper()
	obs, err := ObserveAgentAccounts(f.root, "cliente", agent)
	if err != nil {
		f.t.Fatal(err)
	}
	return obs
}

// save guarda la sesión en uso con ese nombre y devuelve su huella.
func (f accountFixture) save(agent, account, cred string) string {
	f.t.Helper()
	f.write(f.sessionFile(agent), cred)
	print := f.observe(agent).Session.Print
	f.mustApply(plan.AgentAccountSaveStep{AgentAccountRef: f.ref(agent, account), Session: print})
	return print
}

func (f accountFixture) perm(path string) fs.FileMode {
	f.t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		f.t.Fatal(err)
	}
	return info.Mode().Perm()
}

func label(account, org, name string) string {
	return `{"accountUuid":"` + account + `","organizationUuid":"` + org + `","organizationName":"` + name + `"}`
}

// noTokens falla si algún archivo bajo dir contiene la marca.
func (f accountFixture) noMark(dir, mark string) {
	f.t.Helper()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.Contains(f.read(p), mark) {
			f.t.Errorf("%s contiene %q", p, mark)
		}
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestObserveAgentAccounts(t *testing.T) {
	f := newAccountFixture(t)
	// Sin raíz ni carpetas, y sin crear nada.
	missing := filepath.Join(f.root, "falta")
	if obs, err := ObserveAgentAccounts(missing, "cliente", "claude"); err != nil || !reflect.DeepEqual(obs, AgentAccounts{Session: AgentSession{State: AgentSessionNone}}) {
		t.Fatalf("raíz ausente = %+v, %v", obs, err)
	}
	if obs := f.observe("codex"); obs.Session.State != AgentSessionNone || obs.Accounts != nil {
		t.Fatalf("vacío = %+v", obs)
	}
	if entries, _ := os.ReadDir(f.root); len(entries) != 0 {
		t.Fatalf("observar creó %v", entries)
	}

	personal := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
	work := f.save("claude", "trabajo", claudeCred("u1", "o2", "w"))
	f.write(f.accountFile("claude", "rota"), `{"credential":{"claudeAiOauth":{}}}`)
	f.write(f.accountFile("claude", "vacia"), "")
	// Válida, salvo por el tamaño.
	f.write(f.accountFile("claude", "grande"), f.read(f.accountFile("claude", "trabajo"))+strings.Repeat(" ", maxCredentialSize))
	if err := os.Symlink("personal.json", f.accountFile("claude", "enlace")); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(filepath.Dir(f.accountFile("claude", "x")), "nota.txt"), "x")
	want := AgentAccounts{
		Session: AgentSession{State: AgentSessionComplete, Print: work},
		Accounts: []StoredAgentAccount{
			{Name: "enlace", Damaged: true}, {Name: "grande", Damaged: true}, {Name: "personal", Print: personal},
			{Name: "rota", Damaged: true}, {Name: "trabajo", Print: work}, {Name: "vacia", Damaged: true},
		},
	}
	if obs := f.observe("claude"); !reflect.DeepEqual(obs, want) {
		t.Errorf("cuentas = %+v", obs)
	}
	for _, bad := range [][2]string{{"../x", "claude"}, {"", "claude"}, {"cliente", "opencode"}, {"cliente", "../claude"}} {
		if _, err := ObserveAgentAccounts(f.root, bad[0], bad[1]); err == nil {
			t.Errorf("%q debía rechazarse", bad)
		}
	}
}

func TestAgentAccountSwitch(t *testing.T) {
	for agent, cred := range map[string]func(string, string, string) string{"claude": claudeCred, "codex": codexCred} {
		t.Run(agent, func(t *testing.T) {
			f := newAccountFixture(t)
			a := f.save(agent, "personal", cred("u1", "o1", "p1"))
			b := f.save(agent, "trabajo", cred("u2", "o2", "w1"))
			// El agente renueva los tokens de la cuenta en uso.
			f.write(f.sessionFile(agent), cred("u2", "o2", "w2"))
			f.mustApply(
				plan.AgentAccountSaveStep{AgentAccountRef: f.ref(agent, "trabajo"), Session: b},
				plan.AgentAccountActivateStep{AgentAccountRef: f.ref(agent, "personal"), Print: a, Session: b},
			)
			if got := f.read(f.sessionFile(agent)); !strings.Contains(got, "rt-p1") || strings.Contains(got, "-w") {
				t.Errorf("sesión = %s", got)
			}
			f.noMark(filepath.Join(f.root, "user/identities"), "-w2")
			f.mustApply(
				plan.AgentAccountSaveStep{AgentAccountRef: f.ref(agent, "personal"), Session: a},
				plan.AgentAccountActivateStep{AgentAccountRef: f.ref(agent, "trabajo"), Print: b, Session: a},
			)
			if got := f.read(f.sessionFile(agent)); !strings.Contains(got, "rt-w2") {
				t.Errorf("la sesión renovada se perdió: %s", got)
			}
			for path, want := range map[string]fs.FileMode{
				f.sessionFile(agent): 0o600, f.accountFile(agent, "personal"): 0o600,
				filepath.Dir(f.accountFile(agent, "personal")): 0o700, filepath.Join(f.root, "user/agent-accounts/cliente"): 0o700,
				filepath.Join(f.root, "user/agent-accounts"): 0o700,
			} {
				if got := f.perm(path); got != want {
					t.Errorf("%s = %04o, esperaba %04o", path, got, want)
				}
			}
			if _, err := os.Lstat(filepath.Join(f.root, "user/agent-accounts", accountTempName)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("quedó el temporal: %v", err)
			}
		})
	}
}

// Lo que no es de la cuenta se conserva, y una clave de cuenta que la nueva no
// tiene se quita.
func TestAgentAccountClaudeKeepsTheRest(t *testing.T) {
	f := newAccountFixture(t)
	secret := `{"api" : "s3cr3t", "n": 1.0}`
	with := func(cred string) string { return `{"pluginSecrets":` + secret + `,` + cred[1:] }
	b := f.save("claude", "trabajo", strings.Replace(claudeCred("u2", "o2", "w"), `,"trustedDeviceToken":"td-w"`, "", 1))
	a := f.save("claude", "personal", with(claudeCred("u1", "o1", "p")))
	if strings.Contains(f.read(f.accountFile("claude", "personal")), "s3cr3t") {
		t.Error("la cuenta guardada no debe llevar lo que no es suyo")
	}
	f.mustApply(plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "trabajo"), Print: b, Session: a})
	got := f.read(f.sessionFile("claude"))
	if !strings.Contains(got, secret) || !strings.Contains(got, "rt-w") || strings.Contains(got, "td-p") {
		t.Errorf("credencial = %s", got)
	}
	f.mustApply(plan.AgentAccountSignOutStep{AgentAccountRef: f.ref("claude", "trabajo"), Session: b})
	if got := f.read(f.sessionFile("claude")); !strings.Contains(got, secret) || strings.Contains(got, "claudeAiOauth") {
		t.Errorf("sin sesión = %s", got)
	}
	f.mustApply(plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "personal"), Print: a})
	if got := f.read(f.sessionFile("claude")); !strings.Contains(got, secret) || !strings.Contains(got, "td-p") {
		t.Errorf("reactivada = %s", got)
	}
}

func TestAgentAccountSignOutAndMissingFolder(t *testing.T) {
	f := newAccountFixture(t)
	a := f.save("codex", "personal", codexCred("u1", "o1", "p"))
	signOut := plan.AgentAccountSignOutStep{AgentAccountRef: f.ref("codex", "personal"), Session: a}
	f.mustApply(signOut)
	if _, err := os.Lstat(f.sessionFile("codex")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("auth.json debía borrarse: %v", err)
	}
	if err := f.apply(signOut); !errors.Is(err, errAccountSession) {
		t.Errorf("sin sesión: %v", err)
	}
	// La carpeta del agente también pudo desaparecer.
	if err := os.RemoveAll(filepath.Join(f.root, "user/identities")); err != nil {
		t.Fatal(err)
	}
	f.mustApply(plan.AgentAccountActivateStep{AgentAccountRef: f.ref("codex", "personal"), Print: a})
	if f.observe("codex").Session.Print != a {
		t.Error("la cuenta debía quedar activa")
	}
	// Una sesión que no está guardada no se quita.
	f.write(f.sessionFile("codex"), codexCred("u9", "o9", "z"))
	other := f.observe("codex").Session.Print
	if err := f.apply(plan.AgentAccountSignOutStep{AgentAccountRef: f.ref("codex", "personal"), Session: other}); !errors.Is(err, errAccountStored) {
		t.Errorf("sesión sin guardar: %v", err)
	}
}

// Ningún paso escribe si algo no es lo que se observó o está dañado.
func TestAgentAccountStepsRefuse(t *testing.T) {
	f := newAccountFixture(t)
	b := f.save("claude", "trabajo", claudeCred("u2", "o2", "w"))
	a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
	f.write(f.accountFile("claude", "rota"), "{")
	ref := func(name string) plan.AgentAccountRef { return f.ref("claude", name) }
	bad := func(r plan.AgentAccountRef, edit func(*plan.AgentAccountRef)) plan.AgentAccountRef {
		edit(&r)
		return r
	}
	cases := []struct {
		name string
		step plan.Step
		want error
	}{
		{"guardar otra sesión", plan.AgentAccountSaveStep{AgentAccountRef: ref("nueva"), Session: b}, errAccountSession},
		{"guardar sobre otra cuenta", plan.AgentAccountSaveStep{AgentAccountRef: ref("trabajo"), Session: a}, errAccountStored},
		{"guardar sobre una dañada", plan.AgentAccountSaveStep{AgentAccountRef: ref("rota"), Session: a}, errAccountStored},
		{"renombrar con otra huella", plan.AgentAccountRenameStep{AgentAccountRef: ref("personal"), NewAccount: "x", Print: b}, errAccountStored},
		{"renombrar una ausente", plan.AgentAccountRenameStep{AgentAccountRef: ref("falta"), NewAccount: "x", Print: a}, errAccountStored},
		{"renombrar sobre otra", plan.AgentAccountRenameStep{AgentAccountRef: ref("personal"), NewAccount: "trabajo", Print: a}, errAccountExists},
		{"renombrar sobre una dañada", plan.AgentAccountRenameStep{AgentAccountRef: ref("personal"), NewAccount: "rota", Print: a}, errAccountExists},
		{"activar con otra huella", plan.AgentAccountActivateStep{AgentAccountRef: ref("trabajo"), Print: a, Session: a}, errAccountStored},
		{"activar una dañada", plan.AgentAccountActivateStep{AgentAccountRef: ref("rota"), Print: b, Session: a}, errAccountStored},
		{"activar sobre otra sesión", plan.AgentAccountActivateStep{AgentAccountRef: ref("trabajo"), Print: b, Session: b}, errAccountSession},
		{"activar donde no debía haber", plan.AgentAccountActivateStep{AgentAccountRef: ref("trabajo"), Print: b}, errAccountSession},
		{"cerrar otra sesión", plan.AgentAccountSignOutStep{AgentAccountRef: ref("trabajo"), Session: b}, errAccountSession},
		{"etiqueta de otra cuenta", plan.AgentAccountLabelStep{AgentAccountRef: ref("trabajo"), Print: b}, errAccountSession},
		{"cuenta con ruta", plan.AgentAccountSaveStep{AgentAccountRef: ref("../x"), Session: a}, errAccountName},
		{"nombre nuevo con ruta", plan.AgentAccountRenameStep{AgentAccountRef: ref("personal"), NewAccount: "a/b", Print: a}, errAccountName},
		{"perfil con ruta", plan.AgentAccountSaveStep{AgentAccountRef: bad(ref("x"), func(r *plan.AgentAccountRef) { r.Identity = ".." }), Session: a}, errAccountName},
		{"otro agente", plan.AgentAccountSaveStep{AgentAccountRef: bad(ref("x"), func(r *plan.AgentAccountRef) { r.Agent = "opencode" }), Session: a}, errAccountName},
	}
	before := f.snapshot()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := f.apply(c.step); !errors.Is(err, c.want) {
				t.Errorf("error = %v, esperaba %v", err, c.want)
			}
			if after := f.snapshot(); !reflect.DeepEqual(after, before) {
				t.Errorf("cambió algo: %v", after)
			}
		})
	}
}

// snapshot es el contenido de cada archivo de la raíz, sin seguir enlaces.
func (f accountFixture) snapshot() map[string]string {
	f.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(f.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out[p] = d.Type().String()
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			out[p] += string(data)
			return err
		}
		return nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// Un resultado que después no se podría leer no se publica.
func TestAgentAccountTooLarge(t *testing.T) {
	f := newAccountFixture(t)
	b := f.save("claude", "trabajo", claudeCred("u2", "o2", "w"))
	filler := strings.Repeat("x", maxCredentialSize-100)
	f.write(f.sessionFile("claude"), `{"pluginSecrets":"`+filler+`"}`)
	before := f.snapshot()
	if err := f.apply(plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "trabajo"), Print: b}); !errors.Is(err, errAccountSize) {
		t.Errorf("activar: %v", err)
	}
	if !reflect.DeepEqual(f.snapshot(), before) {
		t.Error("activar cambió algo")
	}
	cred := codexCred("u1", "o1", "p")
	f.write(f.sessionFile("codex"), `{"x":"`+strings.Repeat("x", maxCredentialSize-len(cred)-8)+`",`+cred[1:])
	session := f.observe("codex").Session
	if session.State != AgentSessionComplete {
		t.Fatalf("sesión = %+v", session)
	}
	if err := f.apply(plan.AgentAccountSaveStep{AgentAccountRef: f.ref("codex", "personal"), Session: session.Print}); !errors.Is(err, errAccountSize) {
		t.Errorf("guardar: %v", err)
	}
	if len(f.observe("codex").Accounts) != 0 {
		t.Error("guardar publicó la cuenta")
	}
}

// El contenedor puede poner cualquier cosa en la carpeta del perfil.
func TestAgentAccountHostileFiles(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "f"), []byte(claudeCred("u1", "o1", "p")), 0o600); err != nil {
		t.Fatal(err)
	}
	hostile := map[string]func(path string) error{
		"enlace": func(p string) error { return os.Symlink(filepath.Join(outside, "f"), p) },
		"fifo":   func(p string) error { return syscall.Mkfifo(p, 0o600) },
		"grande": func(p string) error {
			// Válido como credencial y como .claude.json, salvo por el tamaño.
			return os.WriteFile(p, []byte(claudeCred("u1", "o1", "p")+strings.Repeat(" ", maxClaudeStateSize)), 0o600)
		},
		"carpeta": func(p string) error { return os.Mkdir(p, 0o700) },
	}
	for name, plant := range hostile {
		t.Run("credencial "+name, func(t *testing.T) {
			f := newAccountFixture(t)
			a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
			path := f.sessionFile("claude")
			if err := errors.Join(os.Remove(path), plant(path)); err != nil {
				t.Fatal(err)
			}
			if s := f.observe("claude").Session; s.State != AgentSessionInvalid || s.Print != "" {
				t.Errorf("sesión = %+v", s)
			}
			for _, step := range []plan.Step{
				plan.AgentAccountSaveStep{AgentAccountRef: f.ref("claude", "personal"), Session: a},
				plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "personal"), Print: a, Session: a},
				plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "personal"), Print: a},
				plan.AgentAccountSignOutStep{AgentAccountRef: f.ref("claude", "personal"), Session: a},
			} {
				if err := f.apply(step); !errors.Is(err, errAccountSession) {
					t.Errorf("%s: %v", step.Kind(), err)
				}
			}
		})
		t.Run(".claude.json "+name, func(t *testing.T) {
			f := newAccountFixture(t)
			f.write(f.stateFile(), `{"oauthAccount":`+label("u1", "o1", "Uno")+`}`)
			a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
			if err := errors.Join(os.Remove(f.stateFile()), plant(f.stateFile())); err != nil {
				t.Fatal(err)
			}
			// Guardar sigue funcionando y conserva la etiqueta que ya tenía.
			f.mustApply(plan.AgentAccountSaveStep{AgentAccountRef: f.ref("claude", "personal"), Session: a})
			if !strings.Contains(f.read(f.accountFile("claude", "personal")), "Uno") {
				t.Error("se perdió la etiqueta")
			}
			if err := f.apply(plan.AgentAccountLabelStep{AgentAccountRef: f.ref("claude", "personal"), Print: a}); !errors.Is(err, errAccountLabelFile) {
				t.Errorf("etiqueta: %v", err)
			}
		})
	}
	t.Run("carpeta del agente como enlace", func(t *testing.T) {
		f := newAccountFixture(t)
		a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
		dir := filepath.Dir(f.sessionFile("claude"))
		if err := errors.Join(os.RemoveAll(dir), os.Symlink(outside, dir)); err != nil {
			t.Fatal(err)
		}
		if s := f.observe("claude").Session; s.State != AgentSessionInvalid {
			t.Errorf("sesión = %+v", s)
		}
		if err := f.apply(plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "personal"), Print: a}); !errors.Is(err, errAccountSession) {
			t.Errorf("activar: %v", err)
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 1 {
			t.Errorf("se escribió fuera: %v", entries)
		}
	})
}

// Un corte antes de cualquier renombrado no deja la cuenta inactiva a la vista
// del contenedor ni cambia lo que había, y repetir termina el trabajo.
func TestAgentAccountCutBeforeRename(t *testing.T) {
	cut := errors.New("corte")
	f := newAccountFixture(t)
	f.write(f.stateFile(), `{"oauthAccount":`+label("u2", "o2", "Dos")+`}`)
	b := f.save("claude", "trabajo", claudeCred("u2", "o2", "w"))
	f.write(f.stateFile(), `{"oauthAccount":`+label("u1", "o1", "Uno")+`}`)
	a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
	steps := []plan.Step{
		plan.AgentAccountSaveStep{AgentAccountRef: f.ref("claude", "personal"), Session: a},
		plan.AgentAccountActivateStep{AgentAccountRef: f.ref("claude", "trabajo"), Print: b, Session: a},
		plan.AgentAccountLabelStep{AgentAccountRef: f.ref("claude", "trabajo"), Print: b},
	}
	for _, file := range []string{"personal.json", ".credentials.json", ".claude.json"} {
		var left string
		accountRenameHook = func(name string) error {
			if name != file {
				return nil
			}
			// Lo que quedaría si el proceso muriera aquí.
			left = f.read(filepath.Join(f.root, "user/agent-accounts", accountTempName))
			if file != ".claude.json" {
				f.noMark(filepath.Join(f.root, "user/identities"), "rt-w")
			}
			return cut
		}
		before := f.snapshot()
		if err := f.apply(steps...); !errors.Is(err, cut) || left == "" {
			t.Fatalf("%s: %v", file, err)
		}
		if file == "personal.json" && !reflect.DeepEqual(f.snapshot(), before) {
			t.Error("el corte cambió algo")
		}
	}
	accountRenameHook = nil
	// Un temporal que dejó otro corte no molesta.
	f.write(filepath.Join(f.root, "user/agent-accounts", accountTempName), "resto")
	f.mustApply(
		plan.AgentAccountSaveStep{AgentAccountRef: f.ref("claude", "trabajo"), Session: b},
		plan.AgentAccountLabelStep{AgentAccountRef: f.ref("claude", "trabajo"), Print: b},
	)
	if !strings.Contains(f.read(f.stateFile()), "Dos") {
		t.Error("repetir debía reponer la etiqueta")
	}
	if err := func() error {
		accountRenameHook = func(string) error { return cut }
		defer func() { accountRenameHook = nil }()
		return f.apply(plan.AgentAccountRenameStep{AgentAccountRef: f.ref("claude", "trabajo"), NewAccount: "work", Print: b})
	}(); !errors.Is(err, cut) || len(f.observe("claude").Accounts) != 2 {
		t.Errorf("corte al renombrar: %v", err)
	}
}

func TestAgentAccountLabel(t *testing.T) {
	f := newAccountFixture(t)
	ref := f.ref("claude", "trabajo")
	// Etiqueta de otra organización del mismo usuario: no es la suya.
	f.write(f.stateFile(), `{"oauthAccount":`+label("u2", "o9", "Otra")+`}`)
	b := f.save("claude", "trabajo", claudeCred("u2", "o2", "w"))
	if strings.Contains(f.read(f.accountFile("claude", "trabajo")), "Otra") {
		t.Error("guardó una etiqueta ajena")
	}
	step := plan.AgentAccountLabelStep{AgentAccountRef: ref, Print: b}
	if err := f.apply(step); !errors.Is(err, errAccountNoLabel) {
		t.Errorf("sin etiqueta guardada: %v", err)
	}
	// La suya se guarda, y después una ajena no la reemplaza.
	f.write(f.stateFile(), `{"oauthAccount":`+label("u2", "o2", "Dos")+`}`)
	f.save("claude", "trabajo", claudeCred("u2", "o2", "w"))
	rest := `{"numStartups" : 3, "projects":{"/w":{"x":[1,  2]}}}`
	f.write(f.stateFile(), `{"antes":`+rest+`,"oauthAccount":`+label("u1", "o1", "Uno")+`,"despues":1}`)
	if err := os.Chmod(f.stateFile(), 0o644); err != nil {
		t.Fatal(err)
	}
	f.save("claude", "trabajo", claudeCred("u2", "o2", "w"))
	// Un Claude abierto la vuelve a pisar: repetir la repone otra vez.
	for range 2 {
		f.mustApply(step)
		got := f.read(f.stateFile())
		if !strings.Contains(got, "Dos") || strings.Contains(got, "Uno") || !strings.Contains(got, rest) || f.perm(f.stateFile()) != 0o644 {
			t.Fatalf(".claude.json = %s", got)
		}
		f.write(f.stateFile(), strings.Replace(got, label("u2", "o2", "Dos"), label("u1", "o1", "Uno"), 1))
	}
	// Una que ya es de la cuenta no se toca, aunque diga otra cosa.
	f.write(f.stateFile(), `{"oauthAccount":`+label("u2", "o2", "Dos (nuevo)")+`}`)
	f.mustApply(step)
	if !strings.Contains(f.read(f.stateFile()), "Dos (nuevo)") {
		t.Error("reemplazó una etiqueta correcta")
	}
	// Sin .claude.json no hay nada que corregir.
	if err := os.Remove(f.stateFile()); err != nil {
		t.Fatal(err)
	}
	f.mustApply(step)
	if _, err := os.Lstat(f.stateFile()); !errors.Is(err, fs.ErrNotExist) {
		t.Error("creó .claude.json")
	}
	f.write(f.stateFile(), "{")
	if err := f.apply(step); !errors.Is(err, errAccountLabelFile) {
		t.Errorf("ilegible: %v", err)
	}
}

// Los errores no citan lo que escribió el contenedor.
func TestAgentAccountErrorsHideContent(t *testing.T) {
	f := newAccountFixture(t)
	a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
	for _, content := range []string{`{"claudeAiOauth":{"accessToken":"SECRETO"}}`, `{"claudeAiOauth":SECRETO`, claudeCred("SECRETO", "o1", "SECRETO")} {
		f.write(f.sessionFile("claude"), content)
		err := f.apply(plan.AgentAccountSaveStep{AgentAccountRef: f.ref("claude", "personal"), Session: a})
		if err == nil || strings.Contains(err.Error(), "SECRETO") {
			t.Errorf("error = %v", err)
		}
	}
}

// Una credencial con bytes dañados no pisa la copia buena, y una cuenta
// guardada así cuenta como dañada.
func TestAgentAccountBrokenBytes(t *testing.T) {
	for agent, cred := range map[string]func(string, string, string) string{"claude": claudeCred, "codex": codexCred} {
		t.Run(agent, func(t *testing.T) {
			f := newAccountFixture(t)
			a := f.save(agent, "personal", cred("u1", "o1", "p"))
			save := plan.AgentAccountSaveStep{AgentAccountRef: f.ref(agent, "personal"), Session: a}
			good := f.read(f.accountFile(agent, "personal"))

			f.write(f.sessionFile(agent), strings.Replace(cred("u1", "o1", "p"), "rt-p", "\xff", 1))
			if err := f.apply(save); !errors.Is(err, errAccountSession) || f.read(f.accountFile(agent, "personal")) != good {
				t.Errorf("sesión dañada: %v", err)
			}

			f.write(f.sessionFile(agent), cred("u1", "o1", "p"))
			bad := strings.Replace(good, "rt-p", "\xff", 1)
			f.write(f.accountFile(agent, "personal"), bad)
			if obs := f.observe(agent); !obs.Accounts[0].Damaged {
				t.Errorf("cuenta dañada = %+v", obs)
			}
			if err := f.apply(save); !errors.Is(err, errAccountStored) || f.read(f.accountFile(agent, "personal")) != bad {
				t.Errorf("cuenta dañada: %v", err)
			}
		})
	}
}

// Una etiqueta guardada que no es de la cuenta no se repone.
func TestAgentAccountForeignStoredLabel(t *testing.T) {
	f := newAccountFixture(t)
	a := f.save("claude", "personal", claudeCred("u1", "o1", "p"))
	good := f.read(f.accountFile("claude", "personal"))
	state := `{"oauthAccount":` + label("u2", "o2", "Dos") + `}`
	for _, foreign := range []string{`"roto"`, label("u9", "o9", "Nueve")} {
		f.write(f.accountFile("claude", "personal"), `{"oauthAccount":`+foreign+`,`+good[1:])
		f.write(f.stateFile(), state)
		err := f.apply(plan.AgentAccountLabelStep{AgentAccountRef: f.ref("claude", "personal"), Print: a})
		if !errors.Is(err, errAccountNoLabel) || f.read(f.stateFile()) != state {
			t.Errorf("%s: %v, .claude.json = %s", foreign, err, f.read(f.stateFile()))
		}
	}
}
