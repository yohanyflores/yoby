package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
