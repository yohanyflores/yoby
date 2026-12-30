package catalog

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yohanyflores/yoby/internal/config"
)

func writeCatalogFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("MkdirAll %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile %s: %v", full, err)
		}
	}
}

func requireValidationError(t *testing.T, err error) *ValidationError {
	t.Helper()
	if err == nil {
		t.Fatal("esperaba *ValidationError, obtuvo nil")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("esperaba *ValidationError, obtuvo %T: %v", err, err)
	}
	return ve
}

func TestLoadFormatAndStructure(t *testing.T) {
	t.Run("catálogo mínimo válido con directorios ausentes y archivos ocultos", func(t *testing.T) {
		root := t.TempDir()
		// Solo yoby.toml y targets/.gitkeep; faltan profile/, identities/, projects/, workspaces/.
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":        "format = 1\n",
			"targets/.gitkeep": "",
		})

		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló inesperadamente: %v", err)
		}
		if cat.Format() != 1 {
			t.Errorf("Format() = %d, esperaba 1", cat.Format())
		}
		if len(cat.Targets()) != 0 {
			t.Errorf("Targets() = %d, esperaba 0", len(cat.Targets()))
		}
	})

	t.Run("directorio inexistente devuelve ErrNotFound", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "no-existe")
		_, err := Load(missing)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("esperaba ErrNotFound, obtuvo %T: %v", err, err)
		}
		var ve *ValidationError
		if errors.As(err, &ve) {
			t.Fatalf("un directorio inexistente no debe devolverse como *ValidationError")
		}
		if !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "yoby init") {
			t.Errorf("el error %q debe incluir la ruta %s y sugerir yoby init", err.Error(), missing)
		}
	})

	t.Run("falta yoby.toml", func(t *testing.T) {
		root := t.TempDir()
		_, err := Load(root)
		ve := requireValidationError(t, err)
		if !strings.Contains(ve.Error(), "yoby.toml") {
			t.Errorf("error %q debe mencionar yoby.toml", ve.Error())
		}
	})

	t.Run("versión de formato no soportada indica encontrada y soportadas", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml": "format = 99\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		msg := ve.Error()
		if !strings.Contains(msg, "99") || !strings.Contains(msg, "1") {
			t.Errorf("error %q debe indicar versión encontrada (99) y soportadas (1)", msg)
		}
	})

	t.Run("archivo TOML con error de sintaxis indica archivo y línea", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":           "format = 1\n",
			"targets/dev-01.toml": "# comentario\nclave = [invalido\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("esperaba 1 problema, obtuvo %d: %v", len(ve.Problems), ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "targets/dev-01.toml" {
			t.Errorf("File = %q, esperaba targets/dev-01.toml", p.File)
		}
		if p.Line != 2 {
			t.Errorf("Line = %d, esperaba 2", p.Line)
		}
	})

	t.Run("campo desconocido rechazado con archivo y nombre del campo", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                 "format = 1\n",
			"identities/personal.toml":  "",
			"targets/dev-01.toml":       "",
			"projects/api/project.toml": `identities = ["personal"]` + "\n",
			"workspaces/api-fix.toml":   "projet = \"api\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)

		foundUnknown := false
		for _, p := range ve.Problems {
			if p.File == "workspaces/api-fix.toml" && p.Field == "projet" {
				foundUnknown = true
			}
		}
		if !foundUnknown {
			t.Errorf("esperaba problema por campo desconocido projet en workspaces/api-fix.toml, obtuvo: %+v", ve.Problems)
		}
	})

	t.Run("archivo inesperado que no es .toml es rechazado con su ruta", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":         "format = 1\n",
			"targets/.gitkeep":  "",
			"targets/README.md": "documentación\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("esperaba 1 problema, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		if ve.Problems[0].File != "targets/README.md" {
			t.Errorf("File = %q, esperaba targets/README.md", ve.Problems[0].File)
		}
	})
}

func TestValidateIdentifiers(t *testing.T) {
	t.Run("ParseID acepta kebab-case y rechaza otros formatos", func(t *testing.T) {
		for _, valid := range []string{"a", "dev-01", "sgaweb-issue-142", "personal", "v2"} {
			if _, err := ParseID(valid); err != nil {
				t.Errorf("ParseID(%q) falló inesperadamente: %v", valid, err)
			}
		}
		for _, invalid := range []string{"", "Dev_01", "Dev-01", "dev_01", "-dev", "dev-", "dev--01", "dev 01"} {
			if _, err := ParseID(invalid); err == nil {
				t.Errorf("ParseID(%q) debió fallar", invalid)
			}
		}
	})

	t.Run("escenario targets/Dev_01.toml indica que no está en kebab-case", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":           "format = 1\n",
			"targets/Dev_01.toml": "",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("esperaba 1 problema, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "targets/Dev_01.toml" {
			t.Errorf("File = %q, esperaba targets/Dev_01.toml", p.File)
		}
		if !strings.Contains(p.Message, "kebab-case") {
			t.Errorf("Message = %q debe indicar kebab-case", p.Message)
		}
	})

	t.Run("identificador de directorio de proyecto inválido", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                         "format = 1\n",
			"projects/Mi_Proyecto/project.toml": "identities = []\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if !strings.Contains(ve.Error(), "kebab-case") {
			t.Errorf("error %q debe indicar kebab-case", ve.Error())
		}
	})

	t.Run("campo id que no coincide con el nombre de archivo o directorio es rechazado", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                    "format = 1\n",
			"targets/dev-01.toml":          "id = \"otro-target\"\n",
			"projects/sgaweb/project.toml": "id = \"otro-proyecto\"\nidentities = []\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 2 {
			t.Fatalf("esperaba 2 problemas de coincidencia de id, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		for _, p := range ve.Problems {
			if p.Field != "id" {
				t.Errorf("esperaba Field=id, obtuvo %+v", p)
			}
		}
	})
}

func TestValidateReferencesAndAllowedIdentities(t *testing.T) {
	t.Run("catálogo completo válido construye tipos de dominio consistentes", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                    "format = 1\n",
			"identities/siriux.toml":       "",
			"targets/dev-01.toml":          "",
			"projects/sgaweb/project.toml": "identities = [\"siriux\"]\n",
			"workspaces/sgaweb-142.toml":   "project = \"sgaweb\"\ntarget = \"dev-01\"\nidentity = \"siriux\"\nbranch = \"issue-142\"\n",
		})

		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		if len(cat.Workspaces()) != 1 {
			t.Fatalf("Workspaces() = %d, esperaba 1", len(cat.Workspaces()))
		}
		wsID, _ := ParseID("sgaweb-142")
		ws := cat.Workspaces()[wsID]
		if ws.Project().String() != "sgaweb" || ws.Target().String() != "dev-01" || ws.Identity().String() != "siriux" || ws.Branch() != "issue-142" {
			t.Errorf("workspace inesperado: %+v", ws)
		}
	})

	t.Run("workspace con proyecto inexistente", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                "format = 1\n",
			"identities/personal.toml": "",
			"targets/dev-01.toml":      "",
			"workspaces/api-fix.toml":  "project = \"api\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("esperaba 1 problema, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "workspaces/api-fix.toml" || p.Field != "project" || !strings.Contains(p.Message, "api") {
			t.Errorf("problema inesperado: %+v", p)
		}
	})

	t.Run("varias referencias rotas en archivos distintos se informan todas", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                 "format = 1\n",
			"identities/personal.toml":  "",
			"projects/api/project.toml": "identities = [\"fantasma\"]\n",
			"workspaces/api-fix.toml":   "project = \"api\"\ntarget = \"no-existe\"\nidentity = \"personal\"\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) < 2 {
			t.Fatalf("esperaba al menos 2 problemas en archivos distintos, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}

		var sawProjectRef, sawWorkspaceTarget bool
		for _, p := range ve.Problems {
			if p.File == "projects/api/project.toml" && p.Field == "identities" && strings.Contains(p.Message, "fantasma") {
				sawProjectRef = true
			}
			if p.File == "workspaces/api-fix.toml" && p.Field == "target" && strings.Contains(p.Message, "no-existe") {
				sawWorkspaceTarget = true
			}
		}
		if !sawProjectRef || !sawWorkspaceTarget {
			t.Errorf("faltó reportar alguna referencia rota (project=%v, target=%v): %+v", sawProjectRef, sawWorkspaceTarget, ve.Problems)
		}
	})

	t.Run("identidad del workspace no permitida por su proyecto", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                    "format = 1\n",
			"identities/siriux.toml":       "",
			"identities/personal.toml":     "",
			"targets/dev-01.toml":          "",
			"projects/sgaweb/project.toml": "identities = [\"siriux\"]\n",
			"workspaces/sgaweb-1.toml":     "project = \"sgaweb\"\ntarget = \"dev-01\"\nidentity = \"personal\"\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("esperaba 1 problema, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "workspaces/sgaweb-1.toml" || p.Field != "identity" {
			t.Errorf("problema inesperado: %+v", p)
		}
		if !strings.Contains(p.Message, "personal") || !strings.Contains(p.Message, "sgaweb") {
			t.Errorf("el mensaje %q debe mencionar la identidad y el proyecto", p.Message)
		}
	})
}

func TestValidateTargetsSchema(t *testing.T) {
	t.Run("target sin campos opcionales usa raíz por defecto", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":           "format = 1\n",
			"targets/laptop.toml": "id = \"laptop\"\n",
		})

		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		id, _ := ParseID("laptop")
		target := cat.Targets()[id]
		if target.Root() != DefaultTargetRoot {
			t.Errorf("Root() = %q, esperaba %q", target.Root(), DefaultTargetRoot)
		}
		if target.SSH() != "" {
			t.Errorf("SSH() = %q, esperaba vacío", target.SSH())
		}
	})

	t.Run("target con ssh y root válidos", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":           "format = 1\n",
			"targets/server.toml": "ssh = \"server\"\nroot = \"/srv/yoby\"\n",
			"targets/laptop.toml": "root = \"~/work/yoby\"\n",
		})

		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		srvID, _ := ParseID("server")
		srv := cat.Targets()[srvID]
		if srv.SSH() != "server" || srv.Root() != "/srv/yoby" {
			t.Errorf("server = %+v, esperaba ssh=server root=/srv/yoby", srv)
		}
		lapID, _ := ParseID("laptop")
		lap := cat.Targets()[lapID]
		if lap.Root() != "~/work/yoby" {
			t.Errorf("laptop.Root() = %q, esperaba ~/work/yoby", lap.Root())
		}
	})

	t.Run("raíz relativa falla indicando archivo y campo root", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":           "format = 1\n",
			"targets/laptop.toml": "root = \"yoby\"\n",
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("esperaba 1 problema, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "targets/laptop.toml" || p.Field != "root" {
			t.Errorf("problema inesperado: %+v", p)
		}
	})
}

func TestValidateProjectRepositories(t *testing.T) {
	t.Run("derivación de nombres, barra final, SCP sin organización y repositorio principal", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml": "format = 1\n",
			"projects/a/project.toml": `
[[repositories]]
url = "https://host/org/api/"

[[repositories]]
url = "git@github.com:org/shared.git"
`,
			"projects/b/project.toml": `
[[repositories]]
url = "git@host:web.git"
`,
			"projects/vacio/project.toml": "identities = []\n",
		})

		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}

		idA, _ := ParseID("a")
		projA := cat.Projects()[idA]
		reposA := projA.Repositories()
		if len(reposA) != 2 || reposA[0].Name() != "api" || reposA[1].Name() != "shared" {
			t.Fatalf("repos de a = %+v, esperaba [api, shared]", reposA)
		}
		primary, ok := projA.PrimaryRepository()
		if !ok || primary.Name() != "api" {
			t.Errorf("PrimaryRepository de a = (%+v, %v), esperaba api", primary, ok)
		}

		idB, _ := ParseID("b")
		reposB := cat.Projects()[idB].Repositories()
		if len(reposB) != 1 || reposB[0].Name() != "web" {
			t.Fatalf("repos de b = %+v, esperaba [web]", reposB)
		}

		idVacio, _ := ParseID("vacio")
		if _, ok := cat.Projects()[idVacio].PrimaryRepository(); ok {
			t.Errorf("proyecto sin repositorios no debe tener principal")
		}
	})

	t.Run("nombres repetidos se rechazan indicando el nombre repetido", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml": "format = 1\n",
			"projects/api/project.toml": `
[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "git@gitlab.com:otro/api.git"
`,
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if !strings.Contains(ve.Error(), "projects/api/project.toml") || !strings.Contains(ve.Error(), "api") {
			t.Errorf("error %q debe indicar archivo y nombre repetido api", ve.Error())
		}
	})

	t.Run("nombre que empieza con punto o caracteres inválidos es rechazado", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml": "format = 1\n",
			"projects/api/project.toml": `
[[repositories]]
name = ".config"
url = "git@github.com:org/config.git"
`,
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if !strings.Contains(ve.Error(), "projects/api/project.toml") || !strings.Contains(ve.Error(), ".config") {
			t.Errorf("error %q debe indicar archivo y nombre inválido .config", ve.Error())
		}
	})

	t.Run("URL vacía o que empieza con guion es rechazada", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml": "format = 1\n",
			"projects/a/project.toml": `
[[repositories]]
url = "--upload-pack=touch /tmp/x"
`,
			"projects/b/project.toml": `
[[repositories]]
url = ""
`,
		})

		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 2 {
			t.Fatalf("esperaba 2 problemas, obtuvo %d: %+v", len(ve.Problems), ve.Problems)
		}
		if !strings.Contains(ve.Error(), "projects/a/project.toml") || !strings.Contains(ve.Error(), "projects/b/project.toml") {
			t.Errorf("faltó algún archivo en el error: %q", ve.Error())
		}
	})

	t.Run("URLs con secretos se rechazan sin filtrar los secretos", func(t *testing.T) {
		cases := []struct {
			name   string
			url    string
			secret string
		}{
			{"token en HTTPS", "https://mi-token-secreto@github.com/org/api.git", "mi-token-secreto"},
			{"contraseña en SCP", "yo:clave-scp-999@github.com:org/api.git", "clave-scp-999"},
			{"contraseña en SSH", "ssh://git:clave-ssh-888@host/org/api.git", "clave-ssh-888"},
			{"consulta en URL", "https://github.com/org/api.git?token=qsecret777", "qsecret777"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				writeCatalogFiles(t, root, map[string]string{
					"yoby.toml":                 "format = 1\n",
					"projects/api/project.toml": "[[repositories]]\nurl = \"" + tc.url + "\"\n",
				})
				_, err := Load(root)
				ve := requireValidationError(t, err)
				msg := ve.Error()
				if !strings.Contains(msg, "projects/api/project.toml") {
					t.Errorf("error %q debe indicar el archivo", msg)
				}
				if strings.Contains(msg, tc.secret) {
					t.Errorf("el error filtra el secreto %q: %q", tc.secret, msg)
				}
			})
		}
	})

	t.Run("usuario SSH sin contraseña se acepta", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml": "format = 1\n",
			"projects/api/project.toml": `
[[repositories]]
url = "git@github.com:org/api.git"

[[repositories]]
url = "ssh://git@github.com:2222/org/web.git"
`,
		})
		if _, err := Load(root); err != nil {
			t.Fatalf("Load rechazó URLs SSH válidas: %v", err)
		}
	})
}

func TestValidateLocalRefs(t *testing.T) {
	root := t.TempDir()
	writeCatalogFiles(t, root, map[string]string{
		"yoby.toml":               "format = 1\n",
		"targets/desktop.toml":    "",
		"identities/cliente.toml": "",
	})
	cat, err := Load(root)
	if err != nil {
		t.Fatalf("Load falló: %v", err)
	}

	t.Run("referencias válidas pasan", func(t *testing.T) {
		local := config.LocalConfig{
			Path:       "/tmp/local.toml",
			Exists:     true,
			ThisTarget: "desktop",
			Identities: map[string]config.LocalIdentity{
				"cliente": {Keys: []string{"~/.ssh/cliente"}},
			},
		}
		got, err := ValidateLocalRefs(cat, local)
		if err != nil {
			t.Fatalf("ValidateLocalRefs falló inesperadamente: %v", err)
		}
		if got.ThisTarget != "desktop" || len(got.Identities) != 1 {
			t.Errorf("ValidateLocalRefs cambió referencias válidas: %+v", got)
		}
		if w := LocalOrphans(cat, local); len(w) != 0 {
			t.Errorf("LocalOrphans = %q, esperaba ninguno", w)
		}
	})

	// ADR-0033: el workspace pudo borrarse, también desde otro host.
	t.Run("la tabla de un workspace inexistente se ignora", func(t *testing.T) {
		local := config.LocalConfig{Path: "/tmp/local.toml", Exists: true, ThisTarget: "desktop"}
		local.Interaction.Workspaces = map[string]config.WorkspaceInteraction{"viejo": {}, "No_Es_Un_ID": {}}
		if _, err := ValidateLocalRefs(cat, local); err != nil {
			t.Fatalf("ValidateLocalRefs = %v", err)
		}
	})

	// ADR-0040: el target o la identidad pudieron borrarse desde otro host.
	t.Run("this_target huérfano queda como no declarado y se avisa", func(t *testing.T) {
		local := config.LocalConfig{
			Path:       "/tmp/local.toml",
			Exists:     true,
			ThisTarget: "laptop",
			Identities: map[string]config.LocalIdentity{},
		}
		got, err := ValidateLocalRefs(cat, local)
		if err != nil {
			t.Fatalf("ValidateLocalRefs = %v", err)
		}
		if got.ThisTarget != "" {
			t.Errorf("ThisTarget = %q, esperaba vacío", got.ThisTarget)
		}
		w := LocalOrphans(cat, local)
		if len(w) != 1 || !strings.Contains(w[0], "this_target") || !strings.Contains(w[0], "laptop") {
			t.Errorf("LocalOrphans = %q, esperaba un aviso de this_target con laptop", w)
		}
	})

	t.Run("identidad huérfana se quita sin tocar la del llamador", func(t *testing.T) {
		identities := map[string]config.LocalIdentity{
			"cliente":  {Keys: []string{"~/.ssh/cliente"}},
			"fantasma": {Keys: []string{"~/.ssh/fantasma"}},
		}
		local := config.LocalConfig{Path: "/tmp/local.toml", Exists: true, Identities: identities}
		got, err := ValidateLocalRefs(cat, local)
		if err != nil {
			t.Fatalf("ValidateLocalRefs = %v", err)
		}
		if _, ok := got.Identities["fantasma"]; ok || len(got.Identities) != 1 {
			t.Errorf("Identities = %v, esperaba solo cliente", got.Identities)
		}
		if len(identities) != 2 {
			t.Errorf("ValidateLocalRefs modificó el mapa del llamador: %v", identities)
		}
		w := LocalOrphans(cat, local)
		if len(w) != 1 || !strings.Contains(w[0], "identities.fantasma") {
			t.Errorf("LocalOrphans = %q, esperaba un aviso de identities.fantasma", w)
		}
	})

	t.Run("referencias que no son identificadores fallan indicando local.toml", func(t *testing.T) {
		for _, local := range []config.LocalConfig{
			{Path: "/tmp/local.toml", Exists: true, ThisTarget: "Mi_Laptop"},
			{Path: "/tmp/local.toml", Exists: true, Identities: map[string]config.LocalIdentity{"Mi_Laptop": {}}},
		} {
			_, err := ValidateLocalRefs(cat, local)
			var localErr *config.LocalConfigError
			if !errors.As(err, &localErr) {
				t.Fatalf("esperaba *config.LocalConfigError, obtuvo %T (%v)", err, err)
			}
			if !strings.Contains(err.Error(), "local.toml") || !strings.Contains(err.Error(), "Mi_Laptop") {
				t.Errorf("error %q debe indicar local.toml y Mi_Laptop", err.Error())
			}
		}
	})
}

const miseLockJQ = `# @generated
lockfile_version = 5

[[tools.jq]]
version = "1.7.1"
backend = "aqua:jqlang/jq"

[tools.jq."platforms.linux-x64"]
checksum = "sha256:abc"
`

func miseBaseCatalog() map[string]string {
	return map[string]string{
		"yoby.toml":           "format = 1\n",
		"identities/dev.toml": "",
		"projects/api/project.toml": `identities = ["dev"]
repositories = [{ url = "git@example.com:org/api.git" }]
`,
	}
}

func TestValidateMiseFiles(t *testing.T) {
	t.Run("proyecto con mise.toml y mise.lock válidos", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/mise.toml"] = "[tools]\njq = \"1.7.1\"\n\n[env]\nPUERTO = \"8080\"\n\n[tasks.saludo]\nrun = \"echo hola\"\n"
		files["projects/api/mise.lock"] = miseLockJQ
		writeCatalogFiles(t, root, files)
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		layer := cat.Projects()[mustID(t, "api")].Mise()
		if layer.ConfigPath() != "projects/api/mise.toml" || layer.LockPath() != "projects/api/mise.lock" {
			t.Errorf("rutas = %q, %q", layer.ConfigPath(), layer.LockPath())
		}
		if !layer.Config().Exists() || !layer.Lock().Exists() || !layer.DeclaresTools() {
			t.Fatalf("se esperaban configuración y lockfile con herramientas: %+v", layer)
		}
		if got := layer.Config().Tools(); !slices.Equal(got, []string{"jq"}) {
			t.Errorf("Tools() = %v", got)
		}
		if got := layer.Lock().Tools(); !slices.Equal(got, []string{"jq"}) {
			t.Errorf("Lock().Tools() = %v", got)
		}
		if string(layer.Config().Content()) != files["projects/api/mise.toml"] {
			t.Error("Content() no conserva el contenido exacto")
		}
	})

	t.Run("proyecto sin archivos de mise", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, miseBaseCatalog())
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		layer := cat.Projects()[mustID(t, "api")].Mise()
		if layer.Config().Exists() || layer.Lock().Exists() || layer.DeclaresTools() {
			t.Errorf("se esperaba una capa vacía: %+v", layer)
		}
	})

	t.Run("herramientas con valores de distinta forma", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/mise.toml"] = "[tools]\njq = \"1.7.1\"\nnode = [\"22\", \"24\"]\nyq = { version = \"4.44.3\" }\n\"aqua:zellij-org/zellij\" = \"0.40.0\"\n"
		writeCatalogFiles(t, root, files)
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		got := cat.Projects()[mustID(t, "api")].Mise().Config().Tools()
		want := []string{"aqua:zellij-org/zellij", "jq", "node", "yq"}
		if !slices.Equal(got, want) {
			t.Errorf("Tools() = %v, se esperaba %v", got, want)
		}
	})

	t.Run("campo propio de mise", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/mise.toml"] = "[settings]\nexperimental = true\n"
		files["profile/config.toml"] = "[settings]\nexperimental = true\n[dotfiles.\"~/.bashrc\"]\nsource = \".bashrc\"\n"
		writeCatalogFiles(t, root, files)
		if _, err := Load(root); err != nil {
			t.Fatalf("Load falló: %v", err)
		}
	})

	t.Run("fragmento de compose", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/services.yaml"] = "services:\n  postgres:\n    build: .\n    inventada: 1\n"
		writeCatalogFiles(t, root, files)
		if _, err := Load(root); err != nil {
			t.Fatalf("Load falló: %v", err)
		}
	})

	invalid := []struct {
		name, file, content string
		wantLine            bool
	}{
		{"mise.toml inválido", "projects/api/mise.toml", "[tools\njq = 1\n", true},
		{"lockfile con conflicto de merge", "projects/api/mise.lock", "lockfile_version = 5\n<<<<<<< HEAD\n[[tools.jq]]\n=======\n>>>>>>> otra\n", true},
		{"config.toml del perfil inválido", "profile/config.toml", "[env\n", true},
		{"lockfile del perfil inválido", "profile/mise.lock", "x = = 1\n", true},
		{"[tools] que no es una tabla", "projects/api/mise.toml", "tools = \"jq\"\n", false},
	}
	for _, c := range invalid {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			files := miseBaseCatalog()
			files[c.file] = c.content
			writeCatalogFiles(t, root, files)
			_, err := Load(root)
			ve := requireValidationError(t, err)
			if len(ve.Problems) != 1 || ve.Problems[0].File != c.file {
				t.Fatalf("problemas = %+v, se esperaba uno en %s", ve.Problems, c.file)
			}
			if c.wantLine && ve.Problems[0].Line == 0 {
				t.Errorf("el problema debe indicar la línea: %+v", ve.Problems[0])
			}
		})
	}
	t.Run("la línea del conflicto de merge", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/mise.lock"] = "lockfile_version = 5\n<<<<<<< HEAD\n"
		writeCatalogFiles(t, root, files)
		_, err := Load(root)
		ve := requireValidationError(t, err)
		if ve.Problems[0].Line != 2 || !strings.Contains(ve.Error(), "projects/api/mise.lock:2") {
			t.Errorf("se esperaba projects/api/mise.lock:2, obtuvo %q", ve.Error())
		}
	})
}

func TestValidateProfile(t *testing.T) {
	t.Run("perfil con dotfiles, archivos ocultos y subcarpetas", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["profile/config.toml"] = "[tools]\nfd = \"10.2.0\"\n[env]\nEDITOR = \"nvim\"\n"
		files["profile/mise.lock"] = "[[tools.fd]]\nversion = \"10.2.0\"\n"
		files["profile/nvim/init.lua"] = "-- init\n"
		files["profile/.bashrc"] = "# bashrc\n"
		files["profile/.gitkeep"] = ""
		writeCatalogFiles(t, root, files)
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		layer := cat.Profile().Mise()
		if layer.ConfigPath() != "profile/config.toml" || layer.LockPath() != "profile/mise.lock" {
			t.Errorf("rutas = %q, %q", layer.ConfigPath(), layer.LockPath())
		}
		if got := layer.Config().Tools(); !slices.Equal(got, []string{"fd"}) {
			t.Errorf("Tools() = %v", got)
		}
		if !layer.Lock().Exists() {
			t.Error("se esperaba el lockfile del perfil")
		}
	})

	t.Run("sin perfil", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		writeCatalogFiles(t, root, files)
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		if cat.Profile().Mise().Config().Exists() {
			t.Error("no se esperaba configuración del perfil")
		}
	})

	t.Run("enlace simbólico en el perfil", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["profile/otros/init.lua"] = "-- init\n"
		files["profile/sub/a.txt"] = "a"
		writeCatalogFiles(t, root, files)
		if err := os.Symlink("otros", filepath.Join(root, "profile", "nvim")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("a.txt", filepath.Join(root, "profile", "sub", "b.txt")); err != nil {
			t.Fatal(err)
		}
		_, err := Load(root)
		ve := requireValidationError(t, err)
		var got []string
		for _, p := range ve.Problems {
			got = append(got, p.File)
		}
		if !slices.Equal(got, []string{"profile/nvim", "profile/sub/b.txt"}) {
			t.Errorf("problemas en %v, se esperaban profile/nvim y profile/sub/b.txt", got)
		}
	})

	t.Run("perfil que es un enlace simbólico", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["otro/config.toml"] = ""
		writeCatalogFiles(t, root, files)
		if err := os.Symlink("otro", filepath.Join(root, "profile")); err != nil {
			t.Fatal(err)
		}
		_, err := Load(root)
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 || ve.Problems[0].File != "profile" {
			t.Errorf("problemas = %+v", ve.Problems)
		}
	})
}

func mustID(t *testing.T, raw string) ID {
	t.Helper()
	id, err := ParseID(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Spec capas: "Dotfiles del perfil sin choques entre sí" (ADR-0016).
func TestValidateProfileDotfiles(t *testing.T) {
	load := func(t *testing.T, config string) (Catalog, error) {
		t.Helper()
		root := t.TempDir()
		files := miseBaseCatalog()
		files["profile/config.toml"] = config
		writeCatalogFiles(t, root, files)
		return Load(root)
	}

	conflicts := map[string]string{
		"Bloque sobre un archivo reemplazado": "[dotfiles.\"~/.bashrc\"]\nsource = \"bashrc\"\n[dotfiles]\n\"~/.bashrc/alias\" = { block = \"alias ll='ls -l'\" }\n",
		"Forma abreviada y bloque":            "[dotfiles]\n\"~/.bashrc\" = \"bashrc\"\n\"~/.bashrc/alias\" = { block = \"alias ll='ls -l'\" }\n",
		"línea y contenido":                   "[dotfiles]\n\"~/.bashrc\" = { content = \"x\" }\n\"~/.bashrc/l\" = { line = \"export A=1\" }\n",
		"merge y mode absent":                 "[dotfiles]\n\"~/.bashrc\" = { mode = \"absent\" }\n\"~/.bashrc/m\" = { source = \"m\", merge = true }\n",
		"reemplazo en copy y edición":         "[dotfiles]\n\"~/.bashrc\" = { source = \"b\", mode = \"copy\" }\n\"~/.bashrc/a\" = { block = \"x\" }\n",
		"ruta absoluta y ruta con ~":          "[dotfiles]\n\"/home/yoby/.bashrc\" = \"bashrc\"\n\"~/.bashrc/alias\" = { block = \"x\" }\n",
	}
	for name, config := range conflicts {
		t.Run(name+": código 3 con profile/config.toml y el archivo", func(t *testing.T) {
			_, err := load(t, config)
			ve := requireValidationError(t, err)
			if len(ve.Problems) != 1 || ve.Problems[0].File != "profile/config.toml" ||
				!strings.Contains(ve.Problems[0].Message, ".bashrc") {
				t.Fatalf("problemas = %+v", ve.Problems)
			}
		})
	}

	valid := map[string]string{
		"Ediciones parciales del mismo archivo": "[dotfiles]\n\"~/.bashrc/a\" = { block = \"x\" }\n\"~/.bashrc/b\" = { block = \"y\" }\n",
		"track y edición":                       "[dotfiles]\n\"~/.bashrc\" = { source = \"b\", mode = \"track\" }\n\"~/.bashrc/a\" = { block = \"x\" }\n",
		"solo permisos y edición":               "[dotfiles]\n\"~/.bashrc\" = { permissions = \"0600\" }\n\"~/.bashrc/a\" = { block = \"x\" }\n",
		"reemplazos de archivos distintos":      "[dotfiles]\n\"~/.bashrc\" = \"bashrc\"\n\"~/.profile/a\" = { block = \"x\" }\n",
	}
	for name, config := range valid {
		t.Run(name+": válido", func(t *testing.T) {
			if _, err := load(t, config); err != nil {
				t.Fatalf("Load falló: %v", err)
			}
		})
	}

	t.Run("clasificación de las entradas", func(t *testing.T) {
		cat, err := load(t, "[dotfiles]\n"+
			"\"~/.bashrc\" = \"bashrc\"\n"+
			"\"~/.config/lazygit/config.yml/perfil\" = { source = \"lg.yml\", merge = true }\n"+
			"\"~/.config/starship.toml\" = { source = \"s.toml\", mode = \"symlink\" }\n"+
			"\"~/.gitconfig\" = { source = \"g\", mode = \"track\" }\n")
		if err != nil {
			t.Fatal(err)
		}
		type entry struct {
			key, target, display string
			kind                 DotfileKind
		}
		var got []entry
		for _, d := range cat.Profile().Dotfiles() {
			got = append(got, entry{d.Key(), d.Target(), d.DisplayTarget(), d.Kind()})
		}
		want := []entry{
			{"~/.bashrc", "/home/yoby/.bashrc", "~/.bashrc", DotfileReplace},
			{"~/.config/lazygit/config.yml/perfil", "/home/yoby/.config/lazygit/config.yml", "~/.config/lazygit/config.yml", DotfileEdit},
			{"~/.config/starship.toml", "/home/yoby/.config/starship.toml", "~/.config/starship.toml", DotfileReplace},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Dotfiles() = %+v\nse esperaba %+v", got, want)
		}
	})

	// Una edición necesita archivo e identificador; se informan todas juntas.
	t.Run("ediciones sin archivo o sin identificador", func(t *testing.T) {
		_, err := load(t, "[dotfiles]\n"+
			"\"~/.bashrc\" = { block = \"x\" }\n"+
			"\"~/.profile/\" = { line = \"y\" }\n"+
			"\"/alias\" = { block = \"z\" }\n"+
			"\"./alias\" = { block = \"z\" }\n"+
			"\"/home/yoby/m\" = { source = \"m\", merge = true }\n"+
			"\"~/.zshrc/bien\" = { block = \"ok\" }\n")
		ve := requireValidationError(t, err)
		var fields []string
		for _, p := range ve.Problems {
			if p.File != "profile/config.toml" || !strings.Contains(p.Message, "<archivo>/<identificador>") {
				t.Errorf("problema inesperado: %+v", p)
			}
			fields = append(fields, p.Field)
		}
		want := []string{"dotfiles../alias", "dotfiles./alias", "dotfiles./home/yoby/m", "dotfiles.~/.bashrc", "dotfiles.~/.profile/"}
		if !slices.Equal(fields, want) {
			t.Fatalf("campos = %q, se esperaba %q", fields, want)
		}
	})

	// Spec experiencia: "Configuración de zellij del perfil" (ADR-0025).
	t.Run("configuración de zellij del perfil", func(t *testing.T) {
		cases := map[string]struct {
			config string
			want   bool
		}{
			"archivo con source":         {"[dotfiles]\n\"~/.config/zellij/config.kdl\" = { source = \"zellij/config.kdl\" }\n", true},
			"archivo como plantilla":     {"[dotfiles]\n\"~/.config/zellij/config.kdl\" = { source = \"zellij/config.kdl\", mode = \"template\" }\n", true},
			"forma abreviada":            {"[dotfiles]\n\"~/.config/zellij/config.kdl\" = \"zellij/config.kdl\"\n", true},
			"ruta absoluta":              {"[dotfiles]\n\"/home/yoby/.config/zellij/config.kdl\" = \"zellij/config.kdl\"\n", true},
			"carpeta entera":             {"[dotfiles]\n\"~/.config/zellij\" = { source = \"zellij\", mode = \"symlink\" }\n", true},
			"archivo borrado":            {"[dotfiles]\n\"~/.config/zellij/config.kdl\" = { mode = \"absent\" }\n", false},
			"carpeta borrada":            {"[dotfiles]\n\"~/.config/zellij\" = { mode = \"absent\" }\n", false},
			"bloque sobre el archivo":    {"[dotfiles]\n\"~/.config/zellij/config.kdl/perfil\" = { block = \"theme \\\"menace\\\"\" }\n", false},
			"merge sobre el archivo":     {"[dotfiles]\n\"~/.config/zellij/config.kdl/perfil\" = { source = \"z.kdl\", merge = true }\n", false},
			"solo seguimiento":           {"[dotfiles]\n\"~/.config/zellij/config.kdl\" = { source = \"z.kdl\", mode = \"track\" }\n", false},
			"otro archivo de la carpeta": {"[dotfiles]\n\"~/.config/zellij/layouts/dev.kdl\" = \"zellij/dev.kdl\"\n", false},
			"perfil sin entradas":        {"", false},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				cat, err := load(t, c.config)
				if err != nil {
					t.Fatal(err)
				}
				if got := cat.Profile().DeploysZellijConfig(); got != c.want {
					t.Fatalf("DeploysZellijConfig() = %v, se esperaba %v", got, c.want)
				}
			})
		}
	})

	t.Run("borrar la configuración de zellij y editarla sigue siendo un choque", func(t *testing.T) {
		_, err := load(t, "[dotfiles]\n"+
			"\"~/.config/zellij/config.kdl\" = { mode = \"absent\" }\n"+
			"\"~/.config/zellij/config.kdl/perfil\" = { block = \"x\" }\n")
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 || !strings.Contains(ve.Problems[0].Message, "config.kdl") {
			t.Fatalf("problemas = %+v", ve.Problems)
		}
	})

	t.Run("[dotfiles] que no es una tabla", func(t *testing.T) {
		_, err := load(t, "dotfiles = 1\n")
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 || ve.Problems[0].Field != "dotfiles" {
			t.Fatalf("problemas = %+v", ve.Problems)
		}
	})
}

// Spec catalogo: "Definiciones de agentes" y "Campos opcionales de los agentes".
func TestValidateAgents(t *testing.T) {
	load := func(t *testing.T, files map[string]string) (Catalog, error) {
		t.Helper()
		root := t.TempDir()
		all := miseBaseCatalog()
		maps.Copy(all, files)
		writeCatalogFiles(t, root, all)
		return Load(root)
	}

	t.Run("Agente propio válido, con los campos opcionales", func(t *testing.T) {
		cat, err := load(t, map[string]string{"agents/mi-agente.toml": `id = "mi-agente"
name = "Mi agente"
install = "curl -fsSL https://ejemplo.dev/install.sh | bash"
bin = ".local/bin/mi-agente"
env = { MI_HOME = "{identity}", _X1 = "1" }
links = [".config/mi-agente", ".local/share/mi-agente"]
args = ["--sin-actualizar"]
node = ">=22.19"
`})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		a, ok := cat.Agents()[mustID(t, "mi-agente")]
		if !ok {
			t.Fatal("falta mi-agente")
		}
		if a.Name() != "Mi agente" || a.Bin() != ".local/bin/mi-agente" || a.Node() != ">=22.19" ||
			a.Env()["MI_HOME"] != "{identity}" || !slices.Equal(a.Links(), []string{".config/mi-agente", ".local/share/mi-agente"}) ||
			!slices.Equal(a.Args(), []string{"--sin-actualizar"}) || !strings.Contains(a.Install(), "install.sh") {
			t.Errorf("agente = %+v", a)
		}
	})

	t.Run("rutas con barra final o ./ quedan limpias", func(t *testing.T) {
		cat, err := load(t, map[string]string{"agents/mi-agente.toml": "install = \"i\"\nbin = \"./bin/mi-agente\"\nlinks = [\".mi-agente/\", \"./.config//mi-agente/\"]\n"})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		a := cat.Agents()[mustID(t, "mi-agente")]
		if a.Bin() != "bin/mi-agente" || !slices.Equal(a.Links(), []string{".mi-agente", ".config/mi-agente"}) {
			t.Errorf("bin = %q, links = %q", a.Bin(), a.Links())
		}
	})

	t.Run("Catálogo sin agentes propios", func(t *testing.T) {
		cat, err := load(t, nil)
		if err != nil || len(cat.Agents()) != 0 {
			t.Fatalf("Load: %v, agentes %v", err, cat.Agents())
		}
	})

	t.Run("archivo oculto en agents/", func(t *testing.T) {
		if _, err := load(t, map[string]string{"agents/.gitkeep": ""}); err != nil {
			t.Fatalf("Load: %v", err)
		}
	})

	invalid := []struct {
		name, content, field string
	}{
		{"sin install", "bin = \"x\"\n", "install"},
		{"install vacío", "install = \"  \"\nbin = \"x\"\n", "install"},
		{"sin bin", "install = \"i\"\n", "bin"},
		{"bin vacío", "install = \"i\"\nbin = \"\"\n", "bin"},
		{"bin punto", "install = \"i\"\nbin = \".\"\n", "bin"},
		{"bin absoluto", "install = \"i\"\nbin = \"/usr/bin/x\"\n", "bin"},
		{"Ejecutable fuera de la carpeta", "install = \"i\"\nbin = \"../bin/mi-agente\"\n", "bin"},
		{"Enlace fuera del home", "install = \"i\"\nbin = \"x\"\nlinks = [\"../../etc\"]\n", "links"},
		{"enlace vacío", "install = \"i\"\nbin = \"x\"\nlinks = [\"\"]\n", "links"},
		{"enlace punto", "install = \"i\"\nbin = \"x\"\nlinks = [\"./\"]\n", "links"},
		{"enlace absoluto", "install = \"i\"\nbin = \"x\"\nlinks = [\"/etc\"]\n", "links"},
		{"Variable inválida", "install = \"i\"\nbin = \"x\"\nenv = { \"MI-VAR\" = \"1\" }\n", "env"},
		{"variable que empieza con número", "install = \"i\"\nbin = \"x\"\nenv = { \"1A\" = \"1\" }\n", "env"},
		{"node sin >=", "install = \"i\"\nbin = \"x\"\nnode = \"22\"\n", "node"},
		{"node con texto", "install = \"i\"\nbin = \"x\"\nnode = \">=lts\"\n", "node"},
		{"id distinto del archivo", "id = \"otro\"\ninstall = \"i\"\nbin = \"x\"\n", "id"},
		{"campo desconocido", "install = \"i\"\nbin = \"x\"\nversion = \"1\"\n", "version"},
	}
	for _, c := range invalid {
		t.Run(c.name+": código 3 con el archivo y el campo", func(t *testing.T) {
			_, err := load(t, map[string]string{"agents/mi-agente.toml": c.content})
			ve := requireValidationError(t, err)
			found := false
			for _, p := range ve.Problems {
				if p.File == "agents/mi-agente.toml" && p.Field == c.field {
					found = true
				}
			}
			if !found {
				t.Fatalf("se esperaba un problema en agents/mi-agente.toml, campo %s: %+v", c.field, ve.Problems)
			}
		})
	}

	t.Run("archivo inesperado en agents/", func(t *testing.T) {
		_, err := load(t, map[string]string{"agents/README.md": "x"})
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 || ve.Problems[0].File != "agents/README.md" {
			t.Fatalf("problemas = %+v", ve.Problems)
		}
	})
}

const sampleSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// miseImportRecord arma un registro válido de projects/api con el cuerpo dado
// (herramientas y tareas) y la procedencia del repositorio api.
func miseImportRecord(body string) string {
	return "format = 1\n\n[source]\nrepository = \"api\"\nurl_sha256 = \"" +
		URLFingerprint("git@example.com:org/api.git") + "\"\nfile = \"mise.toml\"\n\n" + body
}

func TestValidateMiseImport(t *testing.T) {
	t.Run("catálogo previo sin registro", func(t *testing.T) {
		root := t.TempDir()
		writeCatalogFiles(t, root, miseBaseCatalog())
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		imp := cat.Projects()[mustID(t, "api")].MiseImport()
		if imp.Exists() || imp.Path() != "projects/api/mise-imports.toml" {
			t.Errorf("se esperaba un proyecto sin registro: %+v", imp)
		}
	})

	t.Run("registro válido de un workspace que no existe en esta máquina", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/mise-imports.toml"] = miseImportRecord(`[tools]
node = "22"
jq = ["1.7.1", "1.6"]

[tasks.build]
run = ["npm ci", "npm run build"]

[tasks."test:unit"]
description = "Pruebas"
file = "scripts/test.sh"
file_sha256 = "` + sampleSHA + `"
dir = "packages/web"
depends = ["build", "manual"]
`)
		writeCatalogFiles(t, root, files)
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		imp := cat.Projects()[mustID(t, "api")].MiseImport()
		if !imp.Exists() || imp.Source().Repository() != "api" || imp.Source().File() != "mise.toml" {
			t.Fatalf("registro = %+v", imp)
		}
		if got := len(imp.Tools()); got != 2 {
			t.Fatalf("Tools() = %d", got)
		}
		jq, _ := imp.Tool("jq")
		if !slices.Equal(jq.Versions(), []string{"1.7.1", "1.6"}) {
			t.Errorf("jq = %v", jq.Versions())
		}
		task, ok := imp.Task("test:unit")
		if !ok || task.File() != "scripts/test.sh" || task.FileSHA256() != sampleSHA || task.Dir() != "packages/web" ||
			!slices.Equal(task.Depends(), []string{"build", "manual"}) || task.Description() != "Pruebas" {
			t.Errorf("tarea = %+v", task)
		}
		build, _ := imp.Task("build")
		if !slices.Equal(build.Run(), []string{"npm ci", "npm run build"}) {
			t.Errorf("build = %+v", build)
		}
		if !imp.Source().Matches(cat.Projects()[mustID(t, "api")].Repositories()[0]) {
			t.Error("la procedencia debe coincidir con el repositorio principal")
		}
		// El formato escrito se vuelve a leer igual.
		again, probs := parseMiseImport(imp.Path(), []byte(imp.Format()))
		if len(probs) > 0 || !again.Equal(imp) {
			t.Errorf("Format() no se relee igual: %v\n%s", probs, imp.Format())
		}
	})

	t.Run("el repo principal cambió de URL", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["projects/api/project.toml"] = "identities = [\"dev\"]\nrepositories = [{ url = \"git@example.com:otra/api.git\" }]\n"
		files["projects/api/mise-imports.toml"] = miseImportRecord("[tools]\nnode = \"22\"\n")
		writeCatalogFiles(t, root, files)
		cat, err := Load(root)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		proj := cat.Projects()[mustID(t, "api")]
		if proj.MiseImport().Source().Matches(proj.Repositories()[0]) {
			t.Error("la procedencia no debe coincidir con la URL nueva")
		}
	})

	invalid := []struct{ name, content, want string }{
		{"versión de formato desconocida", "format = 2\n[tools]\nnode = \"22\"\n", "formato 2"},
		{"sin versión de formato", "[tools]\nnode = \"22\"\n", "format"},
		{"TOML mal formado", "format = 1\n[tools\n", "projects/api/mise-imports.toml:2"},
		{"campo desconocido", miseImportRecord("extra = 1\n[tools]\nnode = \"22\"\n"), "extra"},
		{"sin procedencia", "format = 1\n[tools]\nnode = \"22\"\n", "source"},
		{"sin entradas", miseImportRecord(""), "no tiene herramientas ni tareas"},
		{"run y file", miseImportRecord("[tasks.t]\nrun = [\"x\"]\nfile = \"a.sh\"\nfile_sha256 = \"" + sampleSHA + "\"\n"), "combina run y file"},
		{"sin run ni file", miseImportRecord("[tasks.t]\ndescription = \"x\"\n"), "no declara run ni file"},
		{"interpolación de mise", miseImportRecord("[tasks.t]\nrun = [\"echo {{arg(name='x')}}\"]\n"), "plantilla"},
		{"shebang inline", miseImportRecord("[tasks.t]\nrun = [\"#!/usr/bin/env python\\nprint(1)\"]\n"), "shebang"},
		{"huella ausente", miseImportRecord("[tasks.t]\nfile = \"a.sh\"\n"), "file_sha256"},
		{"huella inválida", miseImportRecord("[tasks.t]\nfile = \"a.sh\"\nfile_sha256 = \"XYZ\"\n"), "file_sha256"},
		{"huella sin file", miseImportRecord("[tasks.t]\nrun = [\"x\"]\nfile_sha256 = \"" + sampleSHA + "\"\n"), "file_sha256"},
		{"script absoluto", miseImportRecord("[tasks.t]\nfile = \"/etc/a.sh\"\nfile_sha256 = \"" + sampleSHA + "\"\n"), "relativa"},
		{"script que escapa", miseImportRecord("[tasks.t]\nfile = \"../a.sh\"\nfile_sha256 = \"" + sampleSHA + "\"\n"), "escapa"},
		{"ruta sin normalizar", miseImportRecord("[tasks.t]\nrun = [\"x\"]\ndir = \"./a/b\"\n"), "normalizada"},
		{"dir con .. intermedio", miseImportRecord("[tasks.t]\nrun = [\"x\"]\ndir = \"ausente/../b\"\n"), "componentes `..`"},
		{"file con .. intermedio", miseImportRecord("[tasks.t]\nfile = \"ausente/../a.sh\"\nfile_sha256 = \"" + sampleSHA + "\"\n"), "componentes `..`"},
		{"dir que escapa", miseImportRecord("[tasks.t]\nrun = [\"x\"]\ndir = \"../otro\"\n"), "escapa"},
		{"ciclo", miseImportRecord("[tasks.a]\nrun = [\"x\"]\ndepends = [\"b\"]\n[tasks.b]\nrun = [\"y\"]\ndepends = [\"a\"]\n"), "ciclo de dependencias entre a, b"},
		{"dependencia de sí misma", miseImportRecord("[tasks.a]\nrun = [\"x\"]\ndepends = [\"a\"]\n"), "sí misma"},
		{"dependencia con argumentos", miseImportRecord("[tasks.a]\nrun = [\"x\"]\ndepends = [\"b --release\"]\n"), "literal"},
		{"herramienta duplicada por nombre", miseImportRecord("[tools]\nnode = \"22\"\nNode = \"24\"\n"), "repite el nombre"},
		{"herramienta con backend", miseImportRecord("[tools]\n\"aqua:jqlang/jq\" = \"1.7\"\n"), "clave simple"},
		{"solicitud dependiente del checkout", miseImportRecord("[tools]\nnode = \"path:./tools/node\"\n"), "versión numérica"},
		{"herramienta con opciones", miseImportRecord("[tools]\nnode = { version = \"22\" }\n"), "cadena o una lista"},
		{"repositorio inválido", strings.Replace(miseImportRecord("[tools]\nnode = \"22\"\n"), `repository = "api"`, `repository = ".api"`, 1), "source.repository"},
		{"huella de URL inválida", strings.Replace(miseImportRecord("[tools]\nnode = \"22\"\n"), URLFingerprint("git@example.com:org/api.git"), "abc", 1), "source.url_sha256"},
		{"archivo fuente que escapa", strings.Replace(miseImportRecord("[tools]\nnode = \"22\"\n"), `file = "mise.toml"`, `file = "../mise.toml"`, 1), "source.file"},
		{"run vacío", miseImportRecord("[tasks.t]\nrun = []\n"), "lista vacía"},
		{"run y file vacío", miseImportRecord("[tasks.t]\nrun = [\"x\"]\nfile = \"\"\n"), "combina run y file"},
		{"file vacío", miseImportRecord("[tasks.t]\nfile = \"\"\nfile_sha256 = \"" + sampleSHA + "\"\n"), "file no puede estar vacío"},
	}
	for _, c := range invalid {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			files := miseBaseCatalog()
			files["projects/api/mise-imports.toml"] = c.content
			writeCatalogFiles(t, root, files)
			_, err := Load(root)
			ve := requireValidationError(t, err)
			for _, p := range ve.Problems {
				if p.File != "projects/api/mise-imports.toml" {
					t.Errorf("problema fuera del registro: %+v", p)
				}
			}
			if !strings.Contains(ve.Error(), c.want) {
				t.Errorf("el error %q debe mencionar %q", ve.Error(), c.want)
			}
		})
	}
}

func TestNewImportedTaskFromSource(t *testing.T) {
	ok := []struct {
		name  string
		value any
		check func(ImportedTask) bool
	}{
		{"abreviada", "npm test", func(t ImportedTask) bool { return slices.Equal(t.Run(), []string{"npm test"}) }},
		{"lista abreviada", []any{"a", "b"}, func(t ImportedTask) bool { return slices.Equal(t.Run(), []string{"a", "b"}) }},
		{"tabla con file y dir raíz", map[string]any{"file": "./scripts/t.sh", "dir": "."}, func(t ImportedTask) bool { return t.File() == "scripts/t.sh" && t.Dir() == "" }},
		{"dependencia como cadena", map[string]any{"run": "x", "depends": "build"}, func(t ImportedTask) bool { return slices.Equal(t.Depends(), []string{"build"}) }},
	}
	for _, c := range ok {
		task, err := NewImportedTaskFromSource("t", c.value)
		if err != nil || !c.check(task) {
			t.Errorf("%s: tarea = %+v, err = %v", c.name, task, err)
		}
	}
	bad := []struct {
		name  string
		value any
		want  string
	}{
		{"entorno propio", map[string]any{"run": "x", "env": map[string]any{"A": "1"}}, "env"},
		{"intérprete propio", map[string]any{"run": "x", "shell": "bash -c"}, "shell"},
		{"alias", map[string]any{"run": "x", "alias": "t2"}, "alias"},
		{"run y file", map[string]any{"run": "x", "file": "a.sh"}, "combina"},
		{"run y file vacío", map[string]any{"run": "x", "file": ""}, "combina"},
		{"file vacío", map[string]any{"file": ""}, "vacío"},
		{"entrada de run que no es comando", map[string]any{"run": []any{map[string]any{"task": "b"}}}, "cadenas"},
		{"file fuera del repo", map[string]any{"file": "../a.sh"}, "escapa"},
		{"dir con plantilla", map[string]any{"run": "x", "dir": "{{cwd}}"}, "plantilla"},
		{"file con .. intermedio", map[string]any{"file": "ausente/../script.sh"}, "componentes `..`"},
		{"dir con .. intermedio", map[string]any{"run": "x", "dir": "ausente/../web"}, "componentes `..`"},
	}
	for _, c := range bad {
		if _, err := NewImportedTaskFromSource("t", c.value); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, se esperaba %q", c.name, err, c.want)
		}
	}
}

// Spec catalogo: "Ajustes del perfil para yoby", "Carpetas persistentes del
// perfil" y "Carpetas del home que usa yoby" (ADR-0026).
func TestValidateProfilePersist(t *testing.T) {
	load := func(t *testing.T, yoby string) (Catalog, error) {
		t.Helper()
		root := t.TempDir()
		files := miseBaseCatalog()
		files["profile/config.toml"] = "[tools]\n"
		if yoby != "" {
			files["profile/yoby.toml"] = yoby
		}
		writeCatalogFiles(t, root, files)
		return Load(root)
	}
	// wantProblem exige un único problema en profile/yoby.toml que contenga
	// cada fragmento.
	wantProblem := func(t *testing.T, err error, field string, fragments ...string) Problem {
		t.Helper()
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("problemas = %+v, se esperaba uno", ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "profile/yoby.toml" || p.Field != field {
			t.Errorf("problema en %q (%q), se esperaba profile/yoby.toml (%q): %+v", p.File, p.Field, field, p)
		}
		for _, f := range fragments {
			if !strings.Contains(p.Message, f) {
				t.Errorf("el mensaje %q no contiene %q", p.Message, f)
			}
		}
		return p
	}

	t.Run("carpetas válidas en las cuatro bases y los tres niveles", func(t *testing.T) {
		cat, err := load(t, `[persist]
"~/.local/state/nvim" = "workspace"
"~/.local/share/nvim" = "user"
"~/.config/git-ai-commit" = "user"
"~/.cache/zoxide" = "workspace"
"~/.config/gh" = "identity"
`)
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		var got []string
		for _, d := range cat.Profile().Persist() {
			got = append(got, d.Path()+"="+string(d.Level()))
		}
		want := []string{
			"~/.cache/zoxide=workspace",
			"~/.config/gh=identity",
			"~/.config/git-ai-commit=user",
			"~/.local/share/nvim=user",
			"~/.local/state/nvim=workspace",
		}
		if !slices.Equal(got, want) {
			t.Errorf("Persist() = %v, se esperaba %v", got, want)
		}
		d := cat.Profile().Persist()[3]
		if d.HomeRel() != ".local/share/nvim" || d.Base() != ".local/share" || d.ContainerPath() != "/home/yoby/.local/share/nvim" {
			t.Errorf("HomeRel/Base/ContainerPath = %q, %q, %q", d.HomeRel(), d.Base(), d.ContainerPath())
		}
	})

	for _, tc := range []struct{ name, dir string }{
		{"ruta a dos niveles de la base", "~/.local/share/nvim/lazy"},
		{"~/ sin base", "~/nvim"},
		{"base desconocida", "~/.var/nvim"},
		{"base sin nombre", "~/.config/"},
		{"punto como nombre", "~/.config/."},
		{"dos puntos como nombre", "~/.config/.."},
		{"ruta absoluta", "/home/yoby/.config/nvim"},
		{"nombre con salto de línea", "~/.config/a\nb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, "[persist]\n"+strconv.Quote(tc.dir)+" = \"user\"\n")
			wantProblem(t, err, "persist", strconv.Quote(tc.dir), "~/<base>/<nombre>", "~/.local/state")
		})
	}

	t.Run("nivel desconocido", func(t *testing.T) {
		_, err := load(t, "[persist]\n\"~/.cache/nvim\" = \"global\"\n")
		wantProblem(t, err, "persist", `"~/.cache/nvim"`, `"global"`, "user, identity, workspace")
	})

	for _, dir := range []string{"~/.config/mise", "~/.local/share/mise", "~/.local/share/yoby", "~/.local/state/yoby"} {
		t.Run("carpeta que usa yoby "+dir, func(t *testing.T) {
			_, err := load(t, "[persist]\n\""+dir+"\" = \"user\"\n")
			wantProblem(t, err, "persist", strconv.Quote(dir), "la usa yoby")
		})
	}

	t.Run("campo desconocido", func(t *testing.T) {
		_, err := load(t, "[persists]\n\"~/.cache/nvim\" = \"user\"\n")
		ve := requireValidationError(t, err)
		if len(ve.Problems) == 0 || ve.Problems[0].File != "profile/yoby.toml" || !strings.HasPrefix(ve.Problems[0].Field, "persists") {
			t.Errorf("problemas = %+v, se esperaba el campo persists en profile/yoby.toml", ve.Problems)
		}
	})

	t.Run("TOML inválido con su línea", func(t *testing.T) {
		_, err := load(t, "[persist]\n\"~/.cache/nvim\" = \n")
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 || ve.Problems[0].File != "profile/yoby.toml" || ve.Problems[0].Line != 2 {
			t.Errorf("problemas = %+v, se esperaba profile/yoby.toml en la línea 2", ve.Problems)
		}
	})

	t.Run("nivel que no es texto", func(t *testing.T) {
		_, err := load(t, "[persist]\n\"~/.cache/nvim\" = true\n")
		wantProblem(t, err, "persist", `"~/.cache/nvim"`, "debe ser un texto", "user, identity, workspace")
	})

	// Un yoby.toml que no es un archivo regular no se lee: un enlace lo
	// denuncia el recorrido del perfil, y una FIFO sin escritor bloquearía la
	// lectura.
	t.Run("enlace a una FIFO", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["profile/config.toml"] = "[tools]\n"
		writeCatalogFiles(t, root, files)
		fifo := filepath.Join(t.TempDir(), "fifo")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(fifo, filepath.Join(root, "profile", "yoby.toml")); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := Load(root); done <- err }()
		select {
		case err := <-done:
			ve := requireValidationError(t, err)
			if len(ve.Problems) != 1 || ve.Problems[0].File != "profile/yoby.toml" || !strings.Contains(ve.Problems[0].Message, "enlaces simbólicos") {
				t.Errorf("problemas = %+v, se esperaba solo el del enlace", ve.Problems)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Load se bloqueó leyendo el destino del enlace")
		}
	})

	t.Run("FIFO en lugar del archivo", func(t *testing.T) {
		root := t.TempDir()
		files := miseBaseCatalog()
		files["profile/config.toml"] = "[tools]\n"
		writeCatalogFiles(t, root, files)
		if err := syscall.Mkfifo(filepath.Join(root, "profile", "yoby.toml"), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := Load(root); done <- err }()
		select {
		case err := <-done:
			wantProblem(t, err, "", "debe ser un archivo regular")
		case <-time.After(5 * time.Second):
			t.Fatal("Load se bloqueó leyendo la FIFO")
		}
	})

	t.Run("perfil sin yoby.toml", func(t *testing.T) {
		cat, err := load(t, "")
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		if got := cat.Profile().Persist(); len(got) != 0 {
			t.Errorf("Persist() = %v, se esperaba vacío", got)
		}
	})
}

// Spec catalogo: "Identidad de git de un perfil de identidad" (ADR-0027).
func TestValidateIdentityGit(t *testing.T) {
	load := func(t *testing.T, identity string) (Catalog, error) {
		t.Helper()
		root := t.TempDir()
		files := miseBaseCatalog()
		files["identities/cliente.toml"] = identity
		writeCatalogFiles(t, root, files)
		return Load(root)
	}
	wantProblem := func(t *testing.T, err error, field, fragment string) {
		t.Helper()
		ve := requireValidationError(t, err)
		if len(ve.Problems) != 1 {
			t.Fatalf("problemas = %+v, se esperaba uno", ve.Problems)
		}
		p := ve.Problems[0]
		if p.File != "identities/cliente.toml" || p.Field != field || !strings.Contains(p.Message, fragment) {
			t.Errorf("problema = %+v, se esperaba identities/cliente.toml (%s) con %q", p, field, fragment)
		}
	}

	t.Run("los dos campos", func(t *testing.T) {
		cat, err := load(t, "id = \"cliente\"\n[git]\nname = \"Ana Pérez\"\nemail = \"ana@cliente.com\"\n")
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		git, ok := cat.Identities()[mustID(t, "cliente")].Git()
		if !ok || git.Name() != "Ana Pérez" || git.Email() != "ana@cliente.com" {
			t.Errorf("Git() = %+v, %v", git, ok)
		}
	})

	t.Run("falta el correo", func(t *testing.T) {
		_, err := load(t, "[git]\nname = \"Ana Pérez\"\n")
		wantProblem(t, err, "git.email", "falta el campo obligatorio git.email")
	})

	t.Run("nombre vacío", func(t *testing.T) {
		_, err := load(t, "[git]\nname = \"  \"\nemail = \"ana@cliente.com\"\n")
		wantProblem(t, err, "git.name", "vacío")
	})

	t.Run("correo con salto de línea", func(t *testing.T) {
		_, err := load(t, "[git]\nname = \"Ana\"\nemail = \"ana@cliente.com\\n[core]\"\n")
		wantProblem(t, err, "git.email", "caracteres de control")
	})

	t.Run("correo que no es texto", func(t *testing.T) {
		_, err := load(t, "[git]\nname = \"Ana\"\nemail = 12\n")
		wantProblem(t, err, "git.email", "git.email debe ser un texto")
	})

	t.Run("campo desconocido dentro de [git]", func(t *testing.T) {
		_, err := load(t, "[git]\nname = \"Ana\"\nemail = \"ana@cliente.com\"\nsigningkey = \"x\"\n")
		wantProblem(t, err, "git.signingkey", "campo desconocido")
	})

	t.Run("identidad sin [git]", func(t *testing.T) {
		cat, err := load(t, "id = \"cliente\"\n")
		if err != nil {
			t.Fatalf("Load falló: %v", err)
		}
		if git, ok := cat.Identities()[mustID(t, "cliente")].Git(); ok {
			t.Errorf("Git() = %+v, se esperaba sin identidad", git)
		}
	})
}

func TestValidateProjectLabelsAndIcon(t *testing.T) {
	load := func(t *testing.T, project string) (Catalog, error) {
		t.Helper()
		root := t.TempDir()
		writeCatalogFiles(t, root, map[string]string{
			"yoby.toml":                   "format = 1\n",
			"projects/pagos/project.toml": "id = \"pagos\"\n" + project,
		})
		return Load(root)
	}

	t.Run("declarados", func(t *testing.T) {
		cat, err := load(t, "labels = [\"acme\", \"interno-2\"]\nicon = \"rings:pagos-2\"\n")
		if err != nil {
			t.Fatal(err)
		}
		p := cat.Projects()[mustID(t, "pagos")]
		if got := p.Labels(); len(got) != 2 || got[0].String() != "acme" || got[1].String() != "interno-2" {
			t.Errorf("Labels() = %v", got)
		}
		if p.Icon().String() != "rings:pagos-2" || p.Icon().Style() != "rings" || p.Icon().Seed() != "pagos-2" {
			t.Errorf("Icon() = %v", p.Icon())
		}
	})

	t.Run("sin declarar", func(t *testing.T) {
		cat, err := load(t, "")
		if err != nil {
			t.Fatal(err)
		}
		p := cat.Projects()[mustID(t, "pagos")]
		if len(p.Labels()) != 0 || p.Icon().String() != "shapes:pagos" {
			t.Errorf("labels %v, ícono %v", p.Labels(), p.Icon())
		}
	})

	t.Run("semilla de 100 caracteres", func(t *testing.T) {
		seed := strings.Repeat("ab-", 33) + "c"
		cat, err := load(t, "icon = \"rings:"+seed+"\"\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := cat.Projects()[mustID(t, "pagos")].Icon().Seed(); got != seed {
			t.Errorf("semilla = %q", got)
		}
	})

	for name, c := range map[string]struct{ project, field, want string }{
		"label que no es kebab-case": {`labels = ["Acme SA"]`, "labels", `"Acme SA"`},
		"label vacía":                {`labels = [""]`, "labels", `""`},
		"label repetida":             {`labels = ["acme", "acme"]`, "labels", `repetida "acme"`},
		"estilo no admitido":         {`icon = "acuarela:api"`, "icon", "shapes, "},
		"sin semilla":                {`icon = "shapes"`, "icon", "<estilo>:<semilla>"},
		"ícono vacío":                {`icon = ""`, "icon", "<estilo>:<semilla>"},
		"semilla vacía":              {`icon = "shapes:"`, "icon", `""`},
		"semilla inválida":           {`icon = "shapes:Mi Proyecto"`, "icon", `"Mi Proyecto"`},
		"semilla larga inválida":     {`icon = "shapes:` + strings.Repeat("a", 99) + `-"`, "icon", "kebab-case"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, c.project+"\n")
			ve := requireValidationError(t, err)
			if len(ve.Problems) != 1 {
				t.Fatalf("problemas = %+v", ve.Problems)
			}
			p := ve.Problems[0]
			if p.File != "projects/pagos/project.toml" || p.Field != c.field || !strings.Contains(p.Message, c.want) {
				t.Errorf("problema = %+v, esperaba el campo %s y %q", p, c.field, c.want)
			}
		})
	}
}

func TestValidateWorkspaceIcon(t *testing.T) {
	load := func(t *testing.T, projectIcon string, workspaces map[string]string) (Catalog, error) {
		t.Helper()
		root := t.TempDir()
		files := map[string]string{
			"yoby.toml":                   "format = 1\n",
			"identities/personal.toml":    "",
			"targets/srv.toml":            "",
			"projects/pr-32/project.toml": "identities = [\"personal\"]\n" + projectIcon,
		}
		for id, extra := range workspaces {
			files["workspaces/"+id+".toml"] = "project = \"pr-32\"\ntarget = \"srv\"\nidentity = \"personal\"\n" + extra
		}
		writeCatalogFiles(t, root, files)
		return Load(root)
	}
	icon := func(t *testing.T, cat Catalog, ws string) string {
		t.Helper()
		w := cat.Workspaces()[mustID(t, ws)]
		return w.Icon(cat.Projects()[w.Project()]).String()
	}
	long := strings.Repeat("ab-", 33) + "c"

	t.Run("sin declarar toma el estilo del proyecto y su nombre", func(t *testing.T) {
		cat, err := load(t, "icon = \"dogs:pr-32\"\n", map[string]string{"pr-32": "", "pr-32-srv": "", long: ""})
		if err != nil {
			t.Fatal(err)
		}
		for ws, want := range map[string]string{"pr-32": "dogs:pr-32", "pr-32-srv": "dogs:pr-32-srv", long: "dogs:" + long} {
			if got := icon(t, cat, ws); got != want {
				t.Errorf("ícono de %s = %q, esperaba %q", ws, got, want)
			}
			if _, ok := cat.Workspaces()[mustID(t, ws)].DeclaredIcon(); ok {
				t.Errorf("%s no declara ícono", ws)
			}
		}
	})

	t.Run("sigue al proyecto si cambia de estilo", func(t *testing.T) {
		cat, err := load(t, "icon = \"cats:pr-32\"\n", map[string]string{"pr-32-srv": ""})
		if err != nil {
			t.Fatal(err)
		}
		if got := icon(t, cat, "pr-32-srv"); got != "cats:pr-32-srv" {
			t.Errorf("ícono = %q", got)
		}
	})

	t.Run("proyecto sin ícono", func(t *testing.T) {
		cat, err := load(t, "", map[string]string{"pr-32-srv": ""})
		if err != nil {
			t.Fatal(err)
		}
		if got := icon(t, cat, "pr-32-srv"); got != "shapes:pr-32-srv" {
			t.Errorf("ícono = %q", got)
		}
	})

	t.Run("declarado no sigue al proyecto, aunque coincida con el de por defecto", func(t *testing.T) {
		cat, err := load(t, "icon = \"cats:pr-32\"\n", map[string]string{
			"otro":      "icon = \"rings:remoto\"\n",
			"pr-32-srv": "icon = \"dogs:pr-32-srv\"\n",
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := icon(t, cat, "otro"); got != "rings:remoto" {
			t.Errorf("ícono de otro = %q", got)
		}
		if got := icon(t, cat, "pr-32-srv"); got != "dogs:pr-32-srv" {
			t.Errorf("ícono de pr-32-srv = %q", got)
		}
		if d, ok := cat.Workspaces()[mustID(t, "pr-32-srv")].DeclaredIcon(); !ok || d.String() != "dogs:pr-32-srv" {
			t.Errorf("DeclaredIcon() = %v, %v", d, ok)
		}
	})

	for name, c := range map[string]struct{ icon, want string }{
		"estilo no admitido": {`icon = "acuarela:api"`, "shapes, "},
		"sin semilla":        {`icon = "rings"`, "<estilo>:<semilla>"},
		"semilla inválida":   {`icon = "rings:Mi Semilla"`, "kebab-case"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, "", map[string]string{"pr-32-srv": c.icon + "\n"})
			ve := requireValidationError(t, err)
			if len(ve.Problems) != 1 {
				t.Fatalf("problemas = %+v", ve.Problems)
			}
			p := ve.Problems[0]
			if p.File != "workspaces/pr-32-srv.toml" || p.Field != "icon" || !strings.Contains(p.Message, c.want) {
				t.Errorf("problema = %+v, esperaba %q", p, c.want)
			}
		})
	}

	t.Run("ParseWorkspaceFile lee el ícono", func(t *testing.T) {
		ws, err := ParseWorkspaceFile(mustID(t, "otro"), []byte("project = \"pr-32\"\ntarget = \"srv\"\nidentity = \"personal\"\nicon = \"rings:remoto\"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if d, ok := ws.DeclaredIcon(); !ok || d.String() != "rings:remoto" {
			t.Errorf("DeclaredIcon() = %v, %v", d, ok)
		}
	})
}
