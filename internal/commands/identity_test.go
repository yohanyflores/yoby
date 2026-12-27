package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// identityCatalog arma un catálogo con dos clientes y una identidad
// compartida, y devuelve las rutas del catálogo, de local.toml y el home.
func identityCatalog(t *testing.T) (catDir, localFile, home string) {
	t.Helper()
	xdg := setupIsolatedEnv(t)
	if _, err := InitCatalog(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	home = filepath.Dir(xdg)
	catDir = filepath.Join(xdg, "yoby", "catalog")
	localFile = filepath.Join(xdg, "yoby", "local.toml")
	writeCommitted(t, catDir, map[string]string{
		"identities/cliente.toml":     "# Cuenta del cliente\nid = \"cliente\"\n\n[git]\nname = \"Ana Pérez\"\nemail = \"ana@cliente.com\"\n",
		"identities/personal.toml":    "id = \"personal\"\n",
		"identities/globex-dev.toml":  "id = \"globex-dev\"\n",
		"identities/libre.toml":       "id = \"libre\"\n",
		"targets/laptop.toml":         "id = \"laptop\"\n",
		"targets/vps-1.toml":          "id = \"vps-1\"\nssh = \"vps-1\"\n",
		"projects/pagos/project.toml": "id = \"pagos\"\nidentities = [\"cliente\", \"personal\"]\nlabels = [\"acme\"]\n",
		"projects/infra/project.toml": "id = \"infra\"\nidentities = [\"personal\", \"globex-dev\"]\nlabels = [\"globex\"]\n",
		"workspaces/api-pagos.toml":   "id = \"api-pagos\"\nproject = \"pagos\"\ntarget = \"vps-1\"\nidentity = \"cliente\"\n",
		"workspaces/infra-ws.toml":    "id = \"infra-ws\"\nproject = \"infra\"\ntarget = \"laptop\"\nidentity = \"personal\"\n",
	})
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "cliente"), []byte("llave"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := "this_target = \"laptop\"\n\n# Llaves del cliente\n[identities.cliente]\nkeys = [\"~/.ssh/cliente\", \"~/.ssh/vieja\"]\n"
	if err := os.WriteFile(localFile, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	return catDir, localFile, home
}

func TestIdentityList(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)

	res, err := identityListAt(catDir, localFile, IdentityListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(res)
	const want = `{"identities":[` +
		`{"id":"cliente","git":{"name":"Ana Pérez","email":"ana@cliente.com"},"keys":[{"path":"~/.ssh/cliente","exists":true},{"path":"~/.ssh/vieja","exists":false}],"projects":["pagos"],"workspaces":["api-pagos"]},` +
		`{"id":"globex-dev","keys":[],"projects":["infra"],"workspaces":[]},` +
		`{"id":"libre","keys":[],"projects":[],"workspaces":[]},` +
		`{"id":"personal","keys":[],"projects":["infra","pagos"],"workspaces":["infra-ws"]}]}`
	if string(got) != want {
		t.Errorf("json =\n%s\nesperaba\n%s", got, want)
	}
	text := res.Text()
	for _, s := range []string{"Ana Pérez <ana@cliente.com>", "~/.ssh/vieja (falta)", "libre"} {
		if !strings.Contains(text, s) {
			t.Errorf("el texto no trae %q:\n%s", s, text)
		}
	}

	// Identidad compartida entre clientes: con acme no se nombra a globex.
	res, err = identityListAt(catDir, localFile, IdentityListOptions{Labels: []string{"acme"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = json.Marshal(res)
	for _, hidden := range []string{"infra", "globex", "libre"} {
		if strings.Contains(string(got), hidden) || strings.Contains(res.Text(), hidden) {
			t.Errorf("con --label acme no debía nombrar %q:\n%s\n%s", hidden, got, res.Text())
		}
	}
	if len(res.Identities) != 2 || res.Identities[1].ID != "personal" || strings.Join(res.Identities[1].Projects, ",") != "pagos" {
		t.Errorf("con filtro = %s", got)
	}

	// Sin resultados con el filtro.
	res, err = identityListAt(catDir, localFile, IdentityListOptions{Labels: []string{"nadie"}})
	if err != nil || len(res.Identities) != 0 || !strings.Contains(res.Text(), "nadie") {
		t.Errorf("sin resultados = %+v, %v", res, err)
	}
}

func TestIdentityListEmptyAndHidden(t *testing.T) {
	xdg := setupIsolatedEnv(t)
	if _, err := InitCatalog(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(xdg, "yoby", "catalog")
	localFile := filepath.Join(xdg, "yoby", "local.toml")
	res, err := identityListAt(catDir, localFile, IdentityListOptions{})
	if err != nil || res.Text() != "No hay identidades en el catálogo." {
		t.Fatalf("catálogo vacío = %+v, %v", res, err)
	}
	if out, _ := json.Marshal(res); string(out) != `{"identities":[]}` {
		t.Errorf("json = %s", out)
	}
	if _, err := identityListAt(catDir, localFile, IdentityListOptions{Labels: []string{"Acme SA"}}); err == nil {
		t.Error("una label inválida debía fallar")
	}

	writeCommitted(t, catDir, map[string]string{"projects/infra/project.toml": "id = \"infra\"\nlabels = [\"globex\", \"globex\"]\n"})
	_, err = identityListAt(catDir, localFile, IdentityListOptions{Labels: []string{"acme"}})
	if !isCode(err, "catalog.invalid") || strings.Contains(err.Error(), "globex") || !strings.Contains(err.Error(), "yoby catalog validate") {
		t.Errorf("error con filtro = %v", err)
	}
}

func strPtr(s string) *string { return &s }

func TestIdentityEditGit(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	ctx := context.Background()
	commits := func() string { return runGit(t, catDir, "rev-list", "--count", "HEAD") }
	edit := func(opts IdentityEditOptions) (IdentityEditResult, error) {
		return identityEditAt(ctx, catDir, localFile, opts, realApplier())
	}
	personal := filepath.Join(catDir, "identities", "personal.toml")
	cliente := filepath.Join(catDir, "identities", "cliente.toml")
	localBefore := readFile(t, localFile)

	res, err := edit(IdentityEditOptions{ID: "personal", GitName: strPtr("Ana Pérez"), GitEmail: strPtr("ana@personal.com")})
	if err != nil || !res.GitChanged || res.KeysChanged || !strings.Contains(res.Text(), "próximo `yoby open`") {
		t.Fatalf("poner [git] = %+v, %v", res, err)
	}
	if got, want := readFile(t, personal), "id = \"personal\"\n\n[git]\nname = \"Ana Pérez\"\nemail = \"ana@personal.com\"\n"; got != want {
		t.Errorf("personal.toml = %q, esperaba %q", got, want)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "identities/personal.toml" {
		t.Errorf("archivos del commit = %q", files)
	}
	if readFile(t, localFile) != localBefore {
		t.Error("cambiar [git] no debía tocar local.toml")
	}

	// Sin cambios: ni commit.
	before := commits()
	res, err = edit(IdentityEditOptions{ID: "personal", GitName: strPtr("Ana Pérez"), GitEmail: strPtr("ana@personal.com")})
	if err != nil || res.GitChanged || !strings.Contains(res.Text(), "nada que cambiar") || commits() != before {
		t.Errorf("sin cambios = %+v, %v", res, err)
	}

	// Quitar [git] conserva el comentario.
	res, err = edit(IdentityEditOptions{ID: "cliente", NoGit: true})
	if err != nil || !res.GitChanged || res.Git != nil || !strings.Contains(res.Text(), "Git: ninguna") {
		t.Fatalf("quitar [git] = %+v, %v", res, err)
	}
	if got := readFile(t, cliente); got != "# Cuenta del cliente\nid = \"cliente\"\n" {
		t.Errorf("cliente.toml = %q", got)
	}

	// Una edición cortada antes del commit se completa al repetirla.
	if err := os.WriteFile(personal, []byte("id = \"personal\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before = commits()
	res, err = edit(IdentityEditOptions{ID: "personal", NoGit: true})
	if err != nil || !res.GitChanged || commits() == before || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Errorf("edición cortada = %+v, %v", res, err)
	}
}

func TestIdentityEditKeys(t *testing.T) {
	catDir, localFile, home := identityCatalog(t)
	ctx := context.Background()
	commits := runGit(t, catDir, "rev-list", "--count", "HEAD")
	if err := os.WriteFile(filepath.Join(home, ".ssh", "nueva"), []byte("llave"), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := func(opts IdentityEditOptions) (IdentityEditResult, error) {
		return identityEditAt(ctx, catDir, localFile, opts, realApplier())
	}

	res, err := edit(IdentityEditOptions{ID: "cliente", Keys: []string{"~/.ssh/nueva"}})
	if err != nil || !res.KeysChanged || res.GitChanged || !strings.Contains(res.Text(), "agente del perfil vuelve a arrancar") {
		t.Fatalf("cambiar la llave = %+v, %v", res, err)
	}
	if got, want := readFile(t, localFile), "this_target = \"laptop\"\n\n# Llaves del cliente\n[identities.cliente]\nkeys = [\"~/.ssh/nueva\"]\n"; got != want {
		t.Errorf("local.toml = %q, esperaba %q", got, want)
	}

	// Una identidad sin llaves en esta máquina: agrega su tabla.
	if _, err := edit(IdentityEditOptions{ID: "personal", Keys: []string{"~/.ssh/nueva"}}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, localFile); !strings.HasSuffix(got, "[identities.personal]\nkeys = [\"~/.ssh/nueva\"]\n") {
		t.Errorf("local.toml = %q", got)
	}

	// Quitar las llaves deja el resto.
	res, err = edit(IdentityEditOptions{ID: "cliente", NoKeys: true})
	if err != nil || !res.KeysChanged || len(res.Keys) != 0 {
		t.Fatalf("quitar llaves = %+v, %v", res, err)
	}
	if got := readFile(t, localFile); strings.Contains(got, "identities.cliente") || !strings.Contains(got, "identities.personal") || !strings.Contains(got, "this_target") {
		t.Errorf("local.toml = %q", got)
	}
	if got := runGit(t, catDir, "rev-list", "--count", "HEAD"); got != commits {
		t.Errorf("cambiar llaves no debía commitear: %s, antes %s", got, commits)
	}
}

func TestIdentityEditBoth(t *testing.T) {
	catDir, localFile, home := identityCatalog(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(home, ".ssh", "nueva"), []byte("llave"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := IdentityEditOptions{ID: "cliente", GitName: strPtr("Ana P."), GitEmail: strPtr("ana@nueva.com"), Keys: []string{"~/.ssh/nueva"}}
	cliente := filepath.Join(catDir, "identities", "cliente.toml")
	clienteBefore, localBefore := readFile(t, cliente), readFile(t, localFile)

	// El commit falla: ninguno de los dos cambia.
	failCommits(t, catDir)
	if _, err := identityEditAt(ctx, catDir, localFile, opts, realApplier()); !isCode(err, "catalog.write_failed") {
		t.Fatalf("error = %v", err)
	}
	if readFile(t, cliente) != clienteBefore || readFile(t, localFile) != localBefore || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Fatal("una falla del commit debía dejar todo como estaba")
	}
	if err := os.Remove(filepath.Join(catDir, ".git", "hooks", "pre-commit")); err != nil {
		t.Fatal(err)
	}

	res, err := identityEditAt(ctx, catDir, localFile, opts, realApplier())
	if err != nil || !res.GitChanged || !res.KeysChanged {
		t.Fatalf("los dos = %+v, %v", res, err)
	}
	if !strings.Contains(readFile(t, cliente), "ana@nueva.com") || !strings.Contains(readFile(t, localFile), "~/.ssh/nueva") {
		t.Error("debían cambiar los dos")
	}
}

func TestIdentityEditRejected(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	writeCommitted(t, catDir, map[string]string{"identities/inline.toml": "id = \"inline\"\ngit = { name = \"Ana\", email = \"ana@x.com\" }\n"})
	head, localBefore := runGit(t, catDir, "rev-parse", "HEAD"), readFile(t, localFile)
	for name, c := range map[string]struct {
		opts     IdentityEditOptions
		category ErrorCategory
		code     string
		mention  []string
	}{
		"nada que editar":          {IdentityEditOptions{ID: "cliente"}, CategoryUsage, "cli.usage", []string{"--git-name", "--git-email", "--no-git", "--key", "--no-keys"}},
		"solo el nombre":           {IdentityEditOptions{ID: "cliente", GitName: strPtr("Ana")}, CategoryUsage, "cli.usage", []string{"--git-email"}},
		"git y no-git":             {IdentityEditOptions{ID: "cliente", GitName: strPtr("Ana"), GitEmail: strPtr("a@x.com"), NoGit: true}, CategoryUsage, "cli.usage", []string{"--no-git"}},
		"key y no-keys":            {IdentityEditOptions{ID: "cliente", Keys: []string{"~/.ssh/cliente"}, NoKeys: true}, CategoryUsage, "cli.usage", []string{"--no-keys"}},
		"no existe":                {IdentityEditOptions{ID: "nada", NoGit: true}, CategoryGeneral, "identity.not_found", nil},
		"id inválido":              {IdentityEditOptions{ID: "../cliente", NoGit: true}, CategoryGeneral, "identity.not_found", nil},
		"nombre vacío":             {IdentityEditOptions{ID: "cliente", GitName: strPtr(""), GitEmail: strPtr("a@x.com")}, CategoryGeneral, "identity.invalid", nil},
		"llave inexistente":        {IdentityEditOptions{ID: "cliente", Keys: []string{"~/.ssh/nada"}}, CategoryGeneral, "identity.key_not_found", []string{"~/.ssh/nada"}},
		"llave relativa":           {IdentityEditOptions{ID: "cliente", Keys: []string{".ssh/cliente"}}, CategoryGeneral, "identity.invalid_key", nil},
		"forma que no sabe editar": {IdentityEditOptions{ID: "inline", NoGit: true}, CategoryGeneral, "identity.edit_unsupported", []string{"inline.toml"}},
		// Las llaves se validan antes de tocar [git]: nada cambia.
		"git bien y llave mal": {IdentityEditOptions{ID: "cliente", NoGit: true, Keys: []string{"~/.ssh/nada"}}, CategoryGeneral, "identity.key_not_found", nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := identityEditAt(context.Background(), catDir, localFile, c.opts, realApplier())
			if !isCode(err, c.code) || !IsCategory(err, c.category) {
				t.Fatalf("error = %v", err)
			}
			for _, m := range c.mention {
				if !strings.Contains(err.Error(), m) {
					t.Errorf("debía nombrar %q: %v", m, err)
				}
			}
		})
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" || readFile(t, localFile) != localBefore {
		t.Error("un rechazo no debía cambiar nada")
	}
}

func TestIdentityDelete(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	ctx := context.Background()
	// cliente deja de usarse: se borra su workspace y se quita de pagos.
	runGit(t, catDir, "rm", "-q", "workspaces/api-pagos.toml")
	writeCommitted(t, catDir, map[string]string{"projects/pagos/project.toml": "id = \"pagos\"\nidentities = [\"personal\"]\nlabels = [\"acme\"]\n"})
	writeCommitted(t, catDir, map[string]string{"targets/vps-1.toml": "id = \"vps-1\"\nssh = \"vps-1\"\nroot = \"/srv/yoby/\"\n"})

	res, err := identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "cliente"}, realApplier())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(res)
	const want = `{"id":"cliente","deleted":true,"removed_keys":["~/.ssh/cliente","~/.ssh/vieja"],"remains":[` +
		`{"target":"laptop","dirs":["~/.local/share/yoby/user/identities/cliente/","~/.local/share/yoby/user/identity-home/cliente/","~/.local/share/yoby/user/agent-accounts/cliente/","~/.local/share/yoby/user/ssh-agents/cliente/"]},` +
		`{"target":"vps-1","dirs":["/srv/yoby/user/identities/cliente/","/srv/yoby/user/identity-home/cliente/","/srv/yoby/user/agent-accounts/cliente/","/srv/yoby/user/ssh-agents/cliente/"]}],` +
		`"notices":["Una identidad nueva que se llame cliente volvería a usarlas."]}`
	if string(got) != want {
		t.Errorf("json =\n%s\nesperaba\n%s", got, want)
	}
	if !strings.Contains(res.Text(), "volvería a usarlas") || !strings.Contains(res.Text(), "~/.ssh/cliente") {
		t.Errorf("texto =\n%s", res.Text())
	}
	if _, err := os.Stat(filepath.Join(catDir, "identities", "cliente.toml")); !os.IsNotExist(err) {
		t.Errorf("la ficha sigue: %v", err)
	}
	if files := runGit(t, catDir, "show", "--pretty=format:", "--name-only", "HEAD"); files != "identities/cliente.toml" {
		t.Errorf("archivos del commit = %q", files)
	}
	// El comentario antes de la tabla se conserva: yoby no sabe de quién es.
	if got := readFile(t, localFile); got != "this_target = \"laptop\"\n\n# Llaves del cliente\n" {
		t.Errorf("local.toml = %q", got)
	}
	if _, err := identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "cliente"}, realApplier()); !isCode(err, "identity.not_found") {
		t.Errorf("repetir después del commit = %v", err)
	}

	// Sin llaves en esta máquina: local.toml no cambia.
	localBefore := readFile(t, localFile)
	res, err = identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "libre"}, realApplier())
	if err != nil || len(res.RemovedKeys) != 0 || readFile(t, localFile) != localBefore {
		t.Errorf("sin llaves = %+v, %v", res, err)
	}
}

func TestIdentityDeleteInUse(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	head, localBefore := runGit(t, catDir, "rev-parse", "HEAD"), readFile(t, localFile)
	for id, want := range map[string]map[string][]string{
		"cliente":    {"projects": {"pagos"}, "workspaces": {"api-pagos"}},
		"globex-dev": {"projects": {"infra"}, "workspaces": {}},
	} {
		_, err := identityDeleteAt(context.Background(), catDir, localFile, IdentityDeleteOptions{ID: id}, realApplier())
		e, _ := AsError(err)
		if !isCode(err, "identity.in_use") || !strings.Contains(err.Error(), want["projects"][0]) {
			t.Fatalf("%s: error = %v", id, err)
		}
		if mentions := strings.Contains(err.Error(), "borra esos workspaces"); mentions != (len(want["workspaces"]) > 0) {
			t.Errorf("%s: el mensaje nombra borrar workspaces sin que haya: %v", id, err)
		}
		got, _ := json.Marshal(e.Details)
		if wantJSON, _ := json.Marshal(want); string(got) != string(wantJSON) {
			t.Errorf("%s: detalles = %s, esperaba %s", id, got, wantJSON)
		}
	}
	if _, err := identityDeleteAt(context.Background(), catDir, localFile, IdentityDeleteOptions{ID: "nada"}, realApplier()); !isCode(err, "identity.not_found") {
		t.Errorf("no existe = %v", err)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || runGit(t, catDir, "status", "--porcelain") != "" || readFile(t, localFile) != localBefore {
		t.Error("un rechazo no debía cambiar nada")
	}
}

func TestIdentityDeleteCommitFailsAndCut(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	ctx := context.Background()
	runGit(t, catDir, "rm", "-q", "workspaces/api-pagos.toml")
	writeCommitted(t, catDir, map[string]string{"projects/pagos/project.toml": "id = \"pagos\"\nidentities = [\"personal\"]\n"})
	localBefore := readFile(t, localFile)

	failCommits(t, catDir)
	if _, err := identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "cliente"}, realApplier()); !isCode(err, "catalog.write_failed") {
		t.Fatalf("error = %v", err)
	}
	if readFile(t, localFile) != localBefore || runGit(t, catDir, "status", "--porcelain") != "" {
		t.Fatalf("quedó a medias: %q", runGit(t, catDir, "status", "--porcelain"))
	}
	if err := os.Remove(filepath.Join(catDir, ".git", "hooks", "pre-commit")); err != nil {
		t.Fatal(err)
	}

	// Cortado después de quitar la ficha y antes del commit.
	if err := os.Remove(filepath.Join(catDir, "identities", "cliente.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "cliente"}, realApplier()); err != nil {
		t.Fatalf("repetir el borrado cortado = %v", err)
	}
	if runGit(t, catDir, "status", "--porcelain") != "" || strings.Contains(readFile(t, localFile), "identities.cliente") {
		t.Errorf("el borrado no se completó: %q\n%s", runGit(t, catDir, "status", "--porcelain"), readFile(t, localFile))
	}
}

func TestIdentityListRepeatedIdentity(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	writeCommitted(t, catDir, map[string]string{"projects/pagos/project.toml": "id = \"pagos\"\nidentities = [\"cliente\", \"cliente\", \"personal\"]\nlabels = [\"acme\"]\n"})
	res, err := identityListAt(catDir, localFile, IdentityListOptions{Labels: []string{"acme"}})
	if err != nil || len(res.Identities) == 0 || strings.Join(res.Identities[0].Projects, ",") != "pagos" {
		t.Errorf("identity list = %+v, %v", res, err)
	}
}

// Un ] en el comentario de la tabla siguiente no hace que se edite o se borre
// también la otra identidad.
func TestIdentityKeysNextTableComment(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	local := "[identities.cliente]\nkeys = [\"~/.ssh/cliente\"]\n[identities.personal] # [VPN] privada\nkeys = [\"~/.ssh/cliente\"]\n"
	if err := os.WriteFile(localFile, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := identityEditAt(context.Background(), catDir, localFile, IdentityEditOptions{ID: "cliente", NoKeys: true}, realApplier()); err != nil {
		t.Fatal(err)
	}
	want := "[identities.personal] # [VPN] privada\nkeys = [\"~/.ssh/cliente\"]\n"
	if got := readFile(t, localFile); got != want {
		t.Errorf("edit --no-keys: local.toml = %q, esperaba %q", got, want)
	}

	if err := os.WriteFile(localFile, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, catDir, "rm", "-q", "workspaces/api-pagos.toml")
	writeCommitted(t, catDir, map[string]string{"projects/pagos/project.toml": "id = \"pagos\"\nidentities = [\"personal\"]\n"})
	if _, err := identityDeleteAt(context.Background(), catDir, localFile, IdentityDeleteOptions{ID: "cliente"}, realApplier()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, localFile); got != want {
		t.Errorf("delete: local.toml = %q, esperaba %q", got, want)
	}
}

// Las comillas pegadas al cierre de un string de comillas triples son del
// texto: editar [git] y las llaves conserva los comentarios de esas líneas.
func TestIdentityEditKeepsCommentsAfterTripleQuotes(t *testing.T) {
	catDir, localFile, home := identityCatalog(t)
	writeCommitted(t, catDir, map[string]string{"identities/cliente.toml": "id = \"cliente\"\n\n[git]\nname = \"\"\"Ana \"Sol\"\"\"\" # Autora\nemail = \"ana@cliente.com\"\n"})
	if err := os.WriteFile(localFile, []byte("[identities.cliente]\nkeys = [\"\"\"~/llave \"VPN\"\"\"\"] # VPN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "nueva"), []byte("llave"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := IdentityEditOptions{ID: "cliente", GitName: strPtr("Ana"), GitEmail: strPtr("ana@x.com"), Keys: []string{"~/nueva"}}
	if _, err := identityEditAt(context.Background(), catDir, localFile, opts, realApplier()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(catDir, "identities", "cliente.toml")); !strings.Contains(got, "name = \"Ana\" # Autora\n") {
		t.Errorf("cliente.toml = %q", got)
	}
	if got := readFile(t, localFile); got != "[identities.cliente]\nkeys = [\"~/nueva\"] # VPN\n" {
		t.Errorf("local.toml = %q", got)
	}
}

// Pedir los mismos valores de [git] o las mismas llaves en otro formato no
// cambia nada ni hace commit.
func TestIdentityEditSameValuesOtherFormat(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	writeCommitted(t, catDir, map[string]string{"identities/personal.toml": "id = \"personal\"\n[git]\nname='Ana'\nemail='ana@x.com'\n"})
	if err := os.WriteFile(localFile, []byte("[identities.cliente]\nkeys=['~/.ssh/cliente']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	head, localBefore := runGit(t, catDir, "rev-parse", "HEAD"), readFile(t, localFile)
	for _, opts := range []IdentityEditOptions{
		{ID: "personal", GitName: strPtr("Ana"), GitEmail: strPtr("ana@x.com")},
		{ID: "cliente", Keys: []string{"~/.ssh/cliente"}},
	} {
		res, err := identityEditAt(context.Background(), catDir, localFile, opts, realApplier())
		if err != nil || res.GitChanged || res.KeysChanged {
			t.Errorf("%+v: %+v, %v", opts, res, err)
		}
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || readFile(t, localFile) != localBefore {
		t.Error("no debía cambiar nada")
	}
}

// Con [git] en una forma que yoby no sabe editar, pedir los mismos valores y
// otra llave falla sin tocar las llaves.
func TestIdentityEditInlineGitSameValuesWithKeys(t *testing.T) {
	catDir, localFile, home := identityCatalog(t)
	writeCommitted(t, catDir, map[string]string{"identities/personal.toml": "id = \"personal\"\ngit = { name = \"Ana\", email = \"ana@x.com\" }\n"})
	if err := os.WriteFile(filepath.Join(home, ".ssh", "nueva"), []byte("llave"), 0o600); err != nil {
		t.Fatal(err)
	}
	localBefore := readFile(t, localFile)
	opts := IdentityEditOptions{ID: "personal", GitName: strPtr("Ana"), GitEmail: strPtr("ana@x.com"), Keys: []string{"~/.ssh/nueva"}}
	if _, err := identityEditAt(context.Background(), catDir, localFile, opts, realApplier()); !isCode(err, "identity.edit_unsupported") {
		t.Fatalf("error = %v", err)
	}
	if readFile(t, localFile) != localBefore {
		t.Error("local.toml no debía cambiar")
	}
}

// Un borrado cuyo commit no quedaría como el catálogo validado se rechaza sin
// tocar nada: la ficha sin registrar, o una referencia quitada a mano sin
// commit.
func TestIdentityDeleteUncommitted(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	ctx := context.Background()
	localBefore := readFile(t, localFile)

	nueva := filepath.Join(catDir, "identities", "nueva.toml")
	if err := os.WriteFile(nueva, []byte("id = \"nueva\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "nueva"}, realApplier()); !isCode(err, "catalog.uncommitted") || !strings.Contains(err.Error(), "identities/nueva.toml") {
		t.Errorf("ficha sin registrar = %v", err)
	}
	if _, err := os.Stat(nueva); err != nil {
		t.Errorf("la ficha debía seguir: %v", err)
	}
	if err := os.Remove(nueva); err != nil {
		t.Fatal(err)
	}

	// cliente deja de usarse, pero quitarla de pagos no está registrado.
	runGit(t, catDir, "rm", "-q", "workspaces/api-pagos.toml")
	runGit(t, catDir, "commit", "-q", "-m", "sin api-pagos")
	if err := os.WriteFile(filepath.Join(catDir, "projects", "pagos", "project.toml"), []byte("id = \"pagos\"\nidentities = [\"personal\"]\nlabels = [\"acme\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	head := runGit(t, catDir, "rev-parse", "HEAD")
	if _, err := identityDeleteAt(ctx, catDir, localFile, IdentityDeleteOptions{ID: "cliente"}, realApplier()); !isCode(err, "catalog.uncommitted") || !strings.Contains(err.Error(), "projects/") {
		t.Errorf("referencia quitada sin commit = %v", err)
	}
	if runGit(t, catDir, "rev-parse", "HEAD") != head || readFile(t, localFile) != localBefore {
		t.Error("un rechazo no debía cambiar nada")
	}
	if _, err := os.Stat(filepath.Join(catDir, "identities", "cliente.toml")); err != nil {
		t.Errorf("la ficha debía seguir: %v", err)
	}
}

func TestIdentityEditNotices(t *testing.T) {
	catDir, localFile, home := identityCatalog(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(home, ".ssh", "nueva"), []byte("llave"), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := func(opts IdentityEditOptions) IdentityEditResult {
		t.Helper()
		res, err := identityEditAt(ctx, catDir, localFile, opts, realApplier())
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	notices := func(res IdentityEditResult) []string {
		var got struct {
			Notices []string `json:"notices"`
		}
		b, _ := json.Marshal(res)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		return got.Notices
	}

	git := edit(IdentityEditOptions{ID: "personal", GitName: strPtr("Ana Pérez"), GitEmail: strPtr("ana@personal.com")})
	if n := notices(git); len(n) != 1 || n[0] != identityGitNotice() || !strings.Contains(git.Text(), n[0]) {
		t.Errorf("aviso de git = %q; texto:\n%s", n, git.Text())
	}
	// Sin cambios: sin avisos, y el JSON no trae el campo.
	same := edit(IdentityEditOptions{ID: "personal", GitName: strPtr("Ana Pérez"), GitEmail: strPtr("ana@personal.com")})
	if b, _ := json.Marshal(same); strings.Contains(string(b), "notices") {
		t.Errorf("sin cambios = %s", b)
	}
	keys := edit(IdentityEditOptions{ID: "cliente", Keys: []string{"~/.ssh/nueva"}})
	if n := notices(keys); len(n) != 1 || !strings.Contains(n[0], "agente del perfil vuelve a arrancar") || !strings.Contains(n[0], "usan cliente") {
		t.Errorf("aviso de llaves = %q", n)
	}
	// La salida legible no cambia.
	const want = "Identidad cliente actualizada.\n  Llaves en esta máquina: ~/.ssh/nueva (en local.toml)\n" +
		"Las llaves nuevas se usan desde que el agente del perfil vuelve a arrancar: al cerrar todas las ventanas que usan cliente."
	if keys.Text() != want {
		t.Errorf("texto =\n%s\nesperaba\n%s", keys.Text(), want)
	}
}

func TestIdentityDeleteWithoutTargetsNoNotices(t *testing.T) {
	catDir, localFile, _ := identityCatalog(t)
	runGit(t, catDir, "rm", "-q", "workspaces/api-pagos.toml", "workspaces/infra-ws.toml", "targets/laptop.toml", "targets/vps-1.toml")
	runGit(t, catDir, "commit", "-q", "-m", "sin targets")
	res, err := identityDeleteAt(context.Background(), catDir, localFile, IdentityDeleteOptions{ID: "libre"}, realApplier())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), "notices") || strings.Contains(res.Text(), "volvería") {
		t.Errorf("sin targets = %s\n%s", b, res.Text())
	}
}
