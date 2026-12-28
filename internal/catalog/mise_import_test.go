package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// loadImportProject carga el proyecto api con el TOML manual y el registro dados
// (cadenas vacías: el archivo no existe).
func loadImportProject(t *testing.T, manual, record string) Project {
	t.Helper()
	root := t.TempDir()
	files := miseBaseCatalog()
	if manual != "" {
		files["projects/api/mise.toml"] = manual
	}
	if record != "" {
		files["projects/api/mise-imports.toml"] = miseImportRecord(record)
	}
	writeCatalogFiles(t, root, files)
	cat, err := Load(root)
	if err != nil {
		t.Fatalf("Load falló: %v", err)
	}
	return cat.Projects()[mustID(t, "api")]
}

// testRender deja la tarea con sus comandos y un dir fijo, para ver qué tareas
// llegan a la capa.
func testRender(task ImportedTask) map[string]any {
	table := map[string]any{"dir": "/repo/" + task.Dir()}
	if task.IsFile() {
		table["file"] = "/launch/" + task.Name()
	} else {
		table["run"] = task.Run()
	}
	if deps := task.Depends(); len(deps) > 0 {
		table["depends"] = deps
	}
	return table
}

func decodeEffective(t *testing.T, eff EffectiveProjectMise) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := toml.Unmarshal(eff.Layer().Config().Content(), &doc); err != nil {
		t.Fatalf("la capa efectiva no es TOML: %v\n%s", err, eff.Layer().Config().Content())
	}
	return doc
}

func tableKeys(doc map[string]any, key string) []string {
	table, _ := doc[key].(map[string]any)
	var keys []string
	for k := range table {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestComposeProjectMise(t *testing.T) {
	t.Run("sin importación conserva los bytes del TOML manual", func(t *testing.T) {
		manual := "# comentario\n[tools]\njq = \"1.7.1\"\n\n[tasks.saludo]\nrun = \"echo hola\"\n"
		proj := loadImportProject(t, manual, "")
		eff, err := ComposeProjectMise(proj, nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		if string(eff.Layer().Config().Content()) != manual || eff.Layer().ConfigPath() != "projects/api/mise.toml" {
			t.Errorf("capa = %q", eff.Layer().Config().Content())
		}
		if len(eff.Displaced())+len(eff.Excluded())+len(eff.Tasks())+len(eff.Tools()) != 0 {
			t.Errorf("sin importación no hay entradas importadas: %+v", eff)
		}
	})

	t.Run("sin TOML manual ni importación la capa no existe", func(t *testing.T) {
		proj := loadImportProject(t, "", "")
		eff, err := ComposeProjectMise(proj, nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		if eff.Layer().Config().Exists() || eff.Layer().DeclaresTools() {
			t.Errorf("capa = %+v", eff.Layer())
		}
	})

	t.Run("solo la importación", func(t *testing.T) {
		proj := loadImportProject(t, "", "[tools]\nnode = \"22\"\njq = [\"1.7.1\", \"1.6\"]\n\n[tasks.test]\nrun = [\"npm test\"]\ndir = \"web\"\n")
		eff, err := ComposeProjectMise(proj, nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		layer := eff.Layer()
		if !layer.Config().Exists() || !slices.Equal(layer.Config().Tools(), []string{"jq", "node"}) {
			t.Fatalf("capa = %+v", layer)
		}
		doc := decodeEffective(t, eff)
		tools := doc["tools"].(map[string]any)
		if tools["node"] != "22" || !slices.Equal(toStrings(tools["jq"]), []string{"1.7.1", "1.6"}) {
			t.Errorf("tools = %v", tools)
		}
		task := doc["tasks"].(map[string]any)["test"].(map[string]any)
		if task["dir"] != "/repo/web" || !slices.Equal(toStrings(task["run"]), []string{"npm test"}) {
			t.Errorf("tarea = %v", task)
		}
	})

	t.Run("la configuración manual tiene prioridad", func(t *testing.T) {
		manual := `[env]
PUERTO = "8080"

[tools]
"aqua:nodejs/node" = "20"
yq = { version = "4.44.3" }

[tasks.test]
run = "make test"

[tasks.lint]
run = "make lint"
alias = "fmt"

[tasks.check]
run = "make check"
alias = ["verify", "ci"]
`
		record := `[tools]
node = "22"
jq = "1.7.1"

[tasks.test]
run = ["npm test"]

[tasks.fmt]
run = ["npm run fmt"]

[tasks.ci]
run = ["npm run ci"]

[tasks.build]
run = ["npm run build"]
depends = ["test", "verify"]
`
		proj := loadImportProject(t, manual, record)
		eff, err := ComposeProjectMise(proj, nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		wantDisplaced := []MiseDisplaced{
			{Kind: MiseEntryTool, Name: "node", By: "aqua:nodejs/node"},
			{Kind: MiseEntryTask, Name: "ci", By: "check (alias ci)"},
			{Kind: MiseEntryTask, Name: "fmt", By: "lint (alias fmt)"},
			{Kind: MiseEntryTask, Name: "test", By: "test"},
		}
		if got := eff.Displaced(); !slices.Equal(got, wantDisplaced) {
			t.Errorf("Displaced() = %+v\nse esperaba %+v", got, wantDisplaced)
		}
		if len(eff.Excluded()) != 0 {
			t.Errorf("las dependencias hacia tareas manuales siguen disponibles: %+v", eff.Excluded())
		}
		doc := decodeEffective(t, eff)
		if got := tableKeys(doc, "tools"); !slices.Equal(got, []string{"aqua:nodejs/node", "jq", "yq"}) {
			t.Errorf("tools = %v", got)
		}
		if got := tableKeys(doc, "tasks"); !slices.Equal(got, []string{"build", "check", "lint", "test"}) {
			t.Errorf("tasks = %v", got)
		}
		tasks := doc["tasks"].(map[string]any)
		if tasks["test"].(map[string]any)["run"] != "make test" {
			t.Errorf("la tarea manual test cambió: %v", tasks["test"])
		}
		if doc["env"].(map[string]any)["PUERTO"] != "8080" {
			t.Errorf("env = %v", doc["env"])
		}
		if doc["tools"].(map[string]any)["aqua:nodejs/node"] != "20" {
			t.Errorf("la herramienta manual cambió: %v", doc["tools"])
		}
		if !slices.Equal(eff.Layer().Config().Tools(), []string{"aqua:nodejs/node", "jq", "yq"}) {
			t.Errorf("Tools() = %v", eff.Layer().Config().Tools())
		}
	})

	t.Run("todo desplazado conserva los bytes del TOML manual", func(t *testing.T) {
		manual := "[tools]\nNode = \"20\"\n"
		proj := loadImportProject(t, manual, "[tools]\nnode = \"22\"\n")
		eff, err := ComposeProjectMise(proj, nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		if string(eff.Layer().Config().Content()) != manual || len(eff.Displaced()) != 1 {
			t.Errorf("capa = %q, desplazadas = %+v", eff.Layer().Config().Content(), eff.Displaced())
		}
	})

	t.Run("exclusión en cascada por una dependencia que ya no está", func(t *testing.T) {
		record := `[tasks.a]
run = ["a"]
depends = ["borrada"]

[tasks.b]
run = ["b"]
depends = ["a"]

[tasks.c]
run = ["c"]
depends = ["b"]

[tasks.d]
file = "d.sh"
file_sha256 = "` + sampleSHA + `"

[tasks.e]
run = ["e"]
depends = ["d"]

[tasks.f]
run = ["f"]
`
		proj := loadImportProject(t, "[tasks.otra]\nrun = \"x\"\n", record)
		eff, err := ComposeProjectMise(proj, map[string]bool{"d": true}, testRender)
		if err != nil {
			t.Fatal(err)
		}
		want := []MiseExcluded{
			{Task: "a", Dependency: "borrada"},
			{Task: "b", Dependency: "a"},
			{Task: "c", Dependency: "b"},
			{Task: "e", Dependency: "d"},
		}
		if got := eff.Excluded(); !slices.Equal(got, want) {
			t.Errorf("Excluded() = %+v\nse esperaba %+v", got, want)
		}
		if got := tableKeys(decodeEffective(t, eff), "tasks"); !slices.Equal(got, []string{"f", "otra"}) {
			t.Errorf("tasks = %v", got)
		}
		if len(eff.Tasks()) != 1 || eff.Tasks()[0].Name() != "f" {
			t.Errorf("Tasks() = %+v", eff.Tasks())
		}
	})

	t.Run("[tasks] manual que no es tabla", func(t *testing.T) {
		proj := loadImportProject(t, "tasks = 1\n", "[tasks.a]\nrun = [\"a\"]\n")
		if _, err := ComposeProjectMise(proj, nil, testRender); err == nil {
			t.Fatal("se esperaba un error")
		}
	})
}

func toStrings(v any) []string {
	switch val := v.(type) {
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			s, _ := item.(string)
			out = append(out, s)
		}
		return out
	case []string:
		return val
	}
	return nil
}

// La composición conserva el texto del TOML manual: mise evalúa [env] en el
// orden escrito (revisión de la implementación, hallazgo 3).
func TestComposeProjectMiseKeepsManualText(t *testing.T) {
	record := "[tools]\nnode = \"22\"\njq = [\"1.7.1\", \"1.6\"]\n\n[tasks.test]\nrun = [\"npm test\"]\n"

	t.Run("orden de [env] y comentarios intactos", func(t *testing.T) {
		manual := "# manual\n[env]\nZ_BASE = \"/opt\"\nA_DERIVADA = \"{{env.Z_BASE}}/bin\"\n\n[tools] # herramientas\nyq = \"4\"\n\n[tasks.saludo]\nrun = \"echo hola\"\n"
		eff, err := ComposeProjectMise(loadImportProject(t, manual, record), nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		got := string(eff.Layer().Config().Content())
		for _, frag := range []string{
			"[env]\nZ_BASE = \"/opt\"\nA_DERIVADA = \"{{env.Z_BASE}}/bin\"\n",
			"[tools] # herramientas\njq = [\"1.7.1\", \"1.6\"]\nnode = \"22\"\nyq = \"4\"\n",
			"[tasks.saludo]\nrun = \"echo hola\"\n",
			"# manual\n",
		} {
			if !strings.Contains(got, frag) {
				t.Errorf("la capa debe conservar %q:\n%s", frag, got)
			}
		}
		if strings.Index(got, "[env]") > strings.Index(got, "[tools]") || !strings.Contains(got, "\n[tasks.test]\n") {
			t.Errorf("orden alterado:\n%s", got)
		}
	})

	cases := []struct{ name, manual string }{
		{"sin [tools] en el manual", "[env]\nB = \"1\"\nA = \"2\"\n"},
		{"[tools] solo con subtablas", "[tools.yq]\nversion = \"4\"\n"},
		{"[tools] en la última línea sin salto", "[env]\nA = \"1\"\n[tools]"},
		{"sin salto de línea final", "[tasks.saludo]\nrun = \"echo hola\""},
		{"tareas con claves con puntos en una tabla", "[tasks]\nsaludo.run = \"echo hola\"\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eff, err := ComposeProjectMise(loadImportProject(t, c.manual, record), nil, testRender)
			if err != nil {
				t.Fatal(err)
			}
			got := decodeEffective(t, eff)
			if keys := tableKeys(got, "tools"); !slices.Contains(keys, "node") || !slices.Contains(keys, "jq") {
				t.Errorf("tools = %v\n%s", keys, eff.Layer().Config().Content())
			}
			if keys := tableKeys(got, "tasks"); !slices.Contains(keys, "test") {
				t.Errorf("tasks = %v", keys)
			}
			if !strings.Contains(string(eff.Layer().Config().Content()), strings.TrimSuffix(c.manual, "\n")) {
				t.Errorf("el texto manual debe quedar intacto:\n%s", eff.Layer().Config().Content())
			}
		})
	}

	// Todas las formas válidas de [tools] y [tasks] se combinan sin cambiar el
	// texto manual (segunda revisión, hallazgo 3).
	forms := []struct{ name, manual string }{
		{"tools con claves con puntos en la raíz", "tools.yq = \"4\"\n[env]\nA = \"1\"\n"},
		{"tools en línea", "tools = { yq = \"4\" }\n"},
		{"tools en línea vacía", "tools = {}\n"},
		{"tasks con claves con puntos en la raíz", "tasks.saludo.run = \"x\"\n"},
		{"tasks en línea", "tasks = { saludo = \"echo hola\" }\n"},
		{"tools y tasks en línea y con puntos", "tools.yq = \"4\"\ntasks = { saludo = { run = \"x\", alias = \"s\" } }\n"},
		{"encabezado comentado sin salto final", "[env]\nA = \"1\"\n[tools] # herramientas"},
		{"encabezado entre comillas con CRLF", "[env]\r\nA = \"1\"\r\n[\"tools\"]\r\nyq = \"4\"\r\n"},
		{"cadenas multilínea", "[tasks.largo]\nrun = \"\"\"\n[tools]\necho hola\n\"\"\"\n"},
		{"NaN en vars", "[vars]\nx = nan\n[tools]\nyq = \"4\"\n"},
		{"[[env]] como lista de tablas", "[[env]]\nA = \"1\"\n[[env]]\nB = \"{{env.A}}\"\n"},
		{"tools en línea con coma final", "tools = { yq = \"4\", }\n"},
		{"tools en línea vacía con un comentario", "tools = {\n  # nada todavía\n}\n"},
		{"tasks en línea con coma final", "tasks = { saludo = \"echo hola\", }\n"},
		{"tasks en línea multilínea", "tasks = {\n  saludo = \"echo hola\",\n  otra = { run = \"x\" },\n}\n"},
	}
	for _, c := range forms {
		t.Run("forma: "+c.name, func(t *testing.T) {
			eff, err := ComposeProjectMise(loadImportProject(t, c.manual, record), nil, testRender)
			if err != nil {
				t.Fatal(err)
			}
			content := string(eff.Layer().Config().Content())
			got := decodeEffective(t, eff)
			if keys := tableKeys(got, "tools"); !slices.Contains(keys, "node") || !slices.Contains(keys, "jq") {
				t.Errorf("tools = %v\n%s", keys, content)
			}
			if keys := tableKeys(got, "tasks"); !slices.Contains(keys, "test") {
				t.Errorf("tasks = %v\n%s", keys, content)
			}
			// Cada línea del manual sigue en el mismo orden.
			pos := 0
			for _, line := range strings.Split(strings.ReplaceAll(c.manual, "\r\n", "\n"), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if strings.HasSuffix(line, "}") && strings.Contains(line, "= {") {
					line = line[:strings.Index(line, "{")+1]
				}
				i := strings.Index(content[pos:], line)
				if i < 0 {
					t.Errorf("falta o cambió de orden %q:\n%s", line, content)
					break
				}
				pos += i + len(line)
			}
		})
	}
}

func TestResolveProjectMise(t *testing.T) {
	t.Run("resuelve aunque el TOML fusionado no se pueda armar", func(t *testing.T) {
		proj := loadImportProject(t, "tasks = 1\n", "[tools]\nnode = \"22\"\n\n[tasks.a]\nrun = [\"a\"]\n")
		if _, err := ComposeProjectMise(proj, nil, testRender); err == nil {
			t.Fatal("ComposeProjectMise debía fallar con [tasks] manual que no es tabla")
		}
		res := ResolveProjectMise(proj, nil)
		if len(res.Tools()) != 1 || len(res.Tasks()) != 1 || res.Tasks()[0].Name() != "a" {
			t.Errorf("resolución = %+v", res)
		}
		if got := res.ToolKeys(); !slices.Equal(got, []string{"node"}) {
			t.Errorf("claves = %v", got)
		}
	})

	t.Run("coincide con ComposeProjectMise", func(t *testing.T) {
		manual := "[tools]\njq = \"1.7.1\"\n\n[tasks.build]\nrun = \"make\"\n"
		record := "[tools]\njq = \"1.6\"\nnode = \"22\"\n\n[tasks.test]\nrun = [\"t\"]\ndepends = [\"build\"]\n\n[tasks.lint]\nrun = [\"l\"]\ndepends = [\"falta\"]\n"
		proj := loadImportProject(t, manual, record)
		eff, err := ComposeProjectMise(proj, nil, testRender)
		if err != nil {
			t.Fatal(err)
		}
		res := ResolveProjectMise(proj, nil)
		if !slices.Equal(res.ToolKeys(), eff.Layer().Config().Tools()) {
			t.Errorf("claves = %v, compose = %v", res.ToolKeys(), eff.Layer().Config().Tools())
		}
		if len(res.Displaced()) != 1 || res.Displaced()[0].Name != "jq" || len(res.Excluded()) != 1 || res.Excluded()[0].Task != "lint" {
			t.Errorf("desplazadas = %+v, excluidas = %+v", res.Displaced(), res.Excluded())
		}
		layer := res.ToolsLayer()
		if !slices.Equal(layer.Config().Tools(), []string{"jq", "node"}) || string(layer.Config().Content()) != manual {
			t.Errorf("capa de herramientas = %v %q", layer.Config().Tools(), layer.Config().Content())
		}
	})
}
