package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Reglas de accesos al target por AST. Cada regla nombra los archivos que
// cubre (sin los `_test.go`) y lo que no pueden usar fuera de las funciones
// que exceptúa. Una excepción que su función no usa también es un error.

// accessRule es una lista blanca por AST.
type accessRule struct {
	name  string
	globs []string
	// forbiddenImports no tienen excepción.
	forbiddenImports []string
	// allowedOS son los símbolos de `os` que no reciben rutas; las
	// constantes `Mode*` también se permiten.
	allowedOS []string
	// forbiddenPkg son los símbolos prohibidos de los paquetes que, por lo
	// demás, solo operan sobre texto o tipos (path/filepath, io/fs).
	forbiddenPkg map[string][]string
	// forbiddenModule son, por paquete del módulo, los símbolos prohibidos:
	// un nombre exacto o un prefijo terminado en `*`.
	forbiddenModule map[string][]string
	// exceptions nombra, por función, los símbolos (`paquete.Símbolo`) que
	// puede usar.
	exceptions map[string][]string
	// hint completa el mensaje de cada violación.
	hint string
}

// Regla de accesos en el target de las lanes (ADR-0021, design.md
// "Controles mecánicos"). En los archivos donde pasan las operaciones de
// lanes, ningún acceso al sistema de archivos del target va por ruta: va por
// el observador anclado o por el relevo. Exceptúa la estructura que el
// contenedor no puede reemplazar (la raíz, la carpeta del workspace, y
// `repositories/` y `lanes/`, que son puntos de montaje).
var laneAccessRule = accessRule{
	name: "lanes",
	globs: []string{
		"internal/commands/lane*.go",
		"internal/commands/workspace_experience.go",
		"internal/sys/local/lane_integrate.go",
		"internal/sys/local/worktree_steps.go",
	},
	forbiddenImports: []string{"syscall", "golang.org/x/sys/unix", "io/ioutil", "os/exec"},
	allowedOS: []string{
		"Getuid", "Getgid", "Getpid", "Getenv", "LookupEnv", "UserHomeDir", "TempDir",
		"Stdin", "Stdout", "Stderr", "ErrNotExist", "ErrExist", "IsNotExist", "IsExist",
		"File", "FileInfo", "FileMode",
	},
	forbiddenPkg: map[string][]string{
		"path/filepath": {"EvalSymlinks", "Walk", "WalkDir", "Glob"},
		"io/fs":         {"ReadDir", "ReadFile", "Stat", "Lstat", "ReadLink", "Sub", "Glob", "WalkDir"},
	},
	exceptions: map[string][]string{
		// La estructura: la resolución de repositories/ y lanes/.
		"resolveStructurePath":    {"filepath.EvalSymlinks"},
		"canonicalLanesDir":       {},
		"checkTargetRootAndPaths": {"os.Stat"},
	},
	hint: "usa el observador anclado o el relevo",
}

// Regla del puerto del target (ADR-0023, design.md decisión 2). Los comandos
// del alcance hablan con el target solo por el puerto: fuera de su versión
// local (target_local.go, que no se revisa) y de las funciones de host que
// nombra, no leen el disco por ruta, no toman candados con `syscall`, no
// llaman a los bordes de las slices que leen el target ni a Docker.
var targetPortRule = accessRule{
	name: "puerto del target",
	globs: []string{
		"internal/commands/open.go",
		"internal/commands/workspace.go",
		"internal/commands/agent.go",
		// Cuentas de los agentes (ADR-0036): las credenciales se leen y se
		// escriben en el target.
		"internal/commands/agent_account.go",
		"internal/commands/experience.go",
		"internal/commands/experience_apply.go",
		"internal/commands/workspace_experience.go",
		"internal/commands/mise_import.go",
		"internal/commands/image.go",
		"internal/commands/origin.go",
		// send y receive (ADR-0028): los archivos del host van por los
		// ayudantes de sys/local; el target, por el puerto.
		"internal/commands/send.go",
		"internal/commands/receive.go",
		"internal/commands/transfer_session.go",
		// inbox list y clean (ADR-0029): inbox/ solo por el puerto.
		"internal/commands/inbox.go",
		// Rutas señaladas (ADR-0031): se resuelven en el contenedor, por el
		// puerto.
		"internal/commands/pointed.go",
		"internal/commands/view.go",
		// Reenvío de puertos (ADR-0030): el contenedor, por el puerto; los
		// puertos locales y el proxy, por los ayudantes de sys/local.
		"internal/commands/forward.go",
		// Apagar, listar y borrar (ADR-0033): el target, por el puerto; la
		// revisión de los repositorios es de su versión local
		// (target_review.go).
		"internal/commands/workspace_lifecycle.go",
		// Servicios y túneles (ADR-0049, ADR-0050): el target, por el puerto.
		"internal/commands/service.go",
		"internal/commands/service_run.go",
		"internal/commands/service_open.go",
		"internal/commands/tunnel.go",
		"internal/commands/workspace_list.go",
		"internal/commands/workspace_delete.go",
	},
	forbiddenImports: []string{"syscall", "golang.org/x/sys/unix", "io/ioutil", "os/exec"},
	// Sin TempDir ni Getwd: son carpetas del target.
	allowedOS: []string{
		"Getuid", "Getgid", "Getpid", "Getenv", "LookupEnv", "UserHomeDir",
		"Stdin", "Stdout", "Stderr", "ErrNotExist", "ErrExist", "IsNotExist", "IsExist",
		"File", "FileInfo", "FileMode",
	},
	forbiddenPkg: map[string][]string{
		"path/filepath": {"EvalSymlinks", "Walk", "WalkDir", "Glob"},
		"io/fs":         {"ReadDir", "ReadFile", "Stat", "Lstat", "ReadLink", "Sub", "Glob", "WalkDir"},
	},
	forbiddenModule: map[string][]string{
		modulePath + "/internal/workspace": {"ObserveTarget", "ObserveForOpen", "ObserveForOpenRepos", "ObserveImport", "ObserveImportedDir",
			"ObserveWorkspaceReposFormat", "CheckWorkspacePaths", "WorkspaceCheckout", "ObserveTree"},
		modulePath + "/internal/agent":     {"ObserveAgent", "ObserveNode", "ReadNodeVersion", "ReadVersionOutput"},
		modulePath + "/internal/sys/local": {"RealPathNearest", "Docker*", "OpenInbox", "ObserveAgentAccounts"},
	},
	exceptions: map[string][]string{
		// Funciones de host: las llaves del perfil y el perfil del catálogo.
		"checkIdentityKeys":     {"os.Stat"},
		"observeCatalogProfile": {"workspace.ObserveTree"},
	},
	hint: "pasa por el puerto del target (target_local.go)",
}

// importName devuelve el nombre con que se usa un import en el archivo.
func importName(spec *ast.ImportSpec, importPath string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	return path.Base(importPath)
}

// funcName devuelve el nombre de una declaración de función o método.
func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	t := fn.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

// packageSelectors recorre file y llama a visit por cada `pkg.Símbolo` cuyo
// `pkg` es un import del archivo (no una variable local que lo tape), con la
// función que lo contiene ("" fuera de toda función).
func packageSelectors(file *ast.File, imports map[string]string, visit func(fn, importPath, sym string, pos token.Pos)) {
	var current string
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj != nil {
			return true
		}
		if importPath, ok := imports[id.Name]; ok {
			visit(current, importPath, sel.Sel.Name, sel.Pos())
		}
		return true
	}
	for _, decl := range file.Decls {
		current = ""
		if fn, ok := decl.(*ast.FuncDecl); ok {
			current = funcName(fn)
		}
		ast.Inspect(decl, walk)
	}
}

// parseImports devuelve, por nombre local, la ruta de cada import, y las
// violaciones de imports prohibidos y dot imports.
func parseImports(fset *token.FileSet, name string, file *ast.File, forbidden []string) (map[string]string, []string) {
	var violations []string
	imports := map[string]string{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local := importName(spec, importPath)
		pos := fset.Position(spec.Pos())
		// La ruta decodificada se comprueba antes que el nombre local: un
		// import en blanco o un dot import de un paquete prohibido también
		// cuenta (B3-B1).
		if slices.Contains(forbidden, importPath) {
			violations = append(violations, fmt.Sprintf("%s:%d: importa %q, prohibido en este archivo", name, pos.Line, importPath))
		}
		if local == "." {
			violations = append(violations, fmt.Sprintf("%s:%d: dot import de %q", name, pos.Line, importPath))
			continue
		}
		if local == "_" {
			continue
		}
		imports[local] = importPath
	}
	return imports, violations
}

// check aplica la regla a files (nombre → fuente).
func (r accessRule) check(files map[string][]byte) []string {
	violations, _ := r.checkUsage(files)
	return violations
}

// forbidsModuleSymbol dice si sym del paquete importPath está prohibido.
func (r accessRule) forbidsModuleSymbol(importPath, sym string) bool {
	for _, pattern := range r.forbiddenModule[importPath] {
		if prefix, ok := strings.CutSuffix(pattern, "*"); ok && strings.HasPrefix(sym, prefix) || pattern == sym {
			return true
		}
	}
	return false
}

// checkUsage aplica la regla y devuelve, además, qué excepciones
// (`función símbolo`) se usaron.
func (r accessRule) checkUsage(files map[string][]byte) ([]string, map[string]bool) {
	var violations []string
	used := map[string]bool{}
	names := sortedKeys(files)
	for _, name := range names {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, files[name], 0)
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: no se pudo analizar: %v", name, err))
			continue
		}
		imports, importViolations := parseImports(fset, name, file, r.forbiddenImports)
		violations = append(violations, importViolations...)
		packageSelectors(file, imports, func(fn, importPath, sym string, pos token.Pos) {
			qualified := path.Base(importPath) + "." + sym
			allowed := false
			switch {
			case importPath == "os":
				allowed = slices.Contains(r.allowedOS, sym) || strings.HasPrefix(sym, "Mode")
			case importPath == "path/filepath" || importPath == "io/fs":
				allowed = !slices.Contains(r.forbiddenPkg[importPath], sym)
			case r.forbiddenModule[importPath] != nil:
				allowed = !r.forbidsModuleSymbol(importPath, sym)
			default:
				return
			}
			if allowed {
				return
			}
			if except, ok := r.exceptions[fn]; ok && slices.Contains(except, qualified) {
				used[fn+" "+qualified] = true
				return
			}
			where := "fuera de toda función"
			if fn != "" {
				where = "en " + fn
			}
			violations = append(violations, fmt.Sprintf("%s:%d: %s %s accede al target por ruta; %s",
				name, fset.Position(pos).Line, qualified, where, r.hint))
		})
	}
	return violations, used
}

// unusedExceptions devuelve las excepciones que su función no usa.
func (r accessRule) unusedExceptions(used map[string]bool) []string {
	var out []string
	for fn, syms := range r.exceptions {
		for _, sym := range syms {
			if !used[fn+" "+sym] {
				out = append(out, fmt.Sprintf("la excepción de %s permite %s, que no usa: quítala", fn, sym))
			}
		}
	}
	sort.Strings(out)
	return out
}

func sortedKeys(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// readModuleFiles lee los archivos que cubren globs, sin los `_test.go`.
func readModuleFiles(t *testing.T, globs []string) map[string][]byte {
	t.Helper()
	root := findModuleRoot(t)
	files := map[string][]byte{}
	for _, g := range globs {
		matches, err := filepath.Glob(filepath.Join(root, g))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) == 0 {
			t.Fatalf("el patrón %s no cubre ningún archivo", g)
		}
		for _, m := range matches {
			if strings.HasSuffix(m, "_test.go") {
				continue
			}
			data, err := os.ReadFile(m)
			if err != nil {
				t.Fatal(err)
			}
			rel, _ := filepath.Rel(root, m)
			files[filepath.ToSlash(rel)] = data
		}
	}
	return files
}

func TestTargetAccessRule(t *testing.T) {
	for _, rule := range []accessRule{laneAccessRule, targetPortRule} {
		t.Run(rule.name, func(t *testing.T) {
			files := readModuleFiles(t, rule.globs)
			violations, used := rule.checkUsage(files)
			for _, v := range violations {
				t.Error(v)
			}
			// Cada excepción da solo los símbolos que su función usa.
			for _, u := range rule.unusedExceptions(used) {
				t.Error(u)
			}
		})
	}
}

// mutation agrega a propósito un acceso a un archivo y espera una violación.
type mutation struct {
	name   string
	file   string
	mutate func(t *testing.T, src string) string
	want   string
}

func addImport(src, imp string) string {
	return strings.Replace(src, "import (", "import (\n\t"+imp, 1)
}

func appendFunc(src, body string) string { return src + "\n" + body + "\n" }

func insertInFunc(t *testing.T, src, fn, stmt string) string {
	t.Helper()
	i := strings.Index(src, "\nfunc "+fn+"(")
	if i < 0 {
		t.Fatalf("no se encontró %s", fn)
	}
	j := strings.Index(src[i:], "{\n")
	if j < 0 {
		t.Fatalf("no se encontró el cuerpo de %s", fn)
	}
	at := i + j + 2
	return src[:at] + "\t" + stmt + "\n" + src[at:]
}

// runMutations comprueba que la regla esté en verde sobre la base y falle con
// cada mutación.
func runMutations(t *testing.T, rule accessRule, mutations []mutation) {
	t.Helper()
	base := readModuleFiles(t, rule.globs)
	if v := rule.check(base); len(v) != 0 {
		t.Fatalf("la base debe cumplir la regla: %v", v)
	}
	for _, m := range mutations {
		t.Run(m.name, func(t *testing.T) {
			files := map[string][]byte{}
			for k, v := range base {
				files[k] = v
			}
			src, ok := files[m.file]
			if !ok {
				t.Fatalf("falta %s", m.file)
			}
			files[m.file] = []byte(m.mutate(t, string(src)))
			violations := rule.check(files)
			found := false
			for _, v := range violations {
				if strings.Contains(v, m.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("la regla debía fallar con %q; violaciones: %v", m.want, violations)
			}
		})
	}
}

// La regla de lanes falla si se agrega a propósito un acceso por ruta.
func TestTargetAccessRuleCatchesMutations(t *testing.T) {
	const laneFile = "internal/commands/lane.go"
	runMutations(t, laneAccessRule, []mutation{
		{"os.Readlink", laneFile, func(t *testing.T, src string) string {
			return appendFunc(src, `func mutReadlink() { _, _ = os.Readlink("x") }`)
		}, "os.Readlink"},
		{"os.OpenRoot", laneFile, func(t *testing.T, src string) string {
			return appendFunc(src, `func mutOpenRoot() { _, _ = os.OpenRoot("x") }`)
		}, "os.OpenRoot"},
		{"os.Stat en laneOpenAt", laneFile, func(t *testing.T, src string) string {
			return insertInFunc(t, src, "laneOpenAt", `_, _ = os.Stat("x")`)
		}, "os.Stat en laneOpenAt"},
		{"ioutil.ReadFile", laneFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"io/ioutil"`), `func mutIoutil() { _, _ = ioutil.ReadFile("x") }`)
		}, `"io/ioutil"`},
		{"syscall.Open", "internal/sys/local/lane_integrate.go", func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"syscall"`), `func mutSyscall() { _, _ = syscall.Open("x", 0, 0) }`)
		}, `"syscall"`},
		{"os con alias", laneFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `xos "os"`), `func mutAlias() { _, _ = xos.ReadDir("x") }`)
		}, "os.ReadDir"},
		{"dot import de os", laneFile, func(t *testing.T, src string) string {
			return addImport(src, `. "os"`)
		}, "dot import"},
		{"import en blanco prohibido", laneFile, func(t *testing.T, src string) string {
			return addImport(src, `_ "syscall"`)
		}, `"syscall"`},
		{"filepath.EvalSymlinks fuera de las excepciones", laneFile, func(t *testing.T, src string) string {
			return insertInFunc(t, src, "laneOpenAt", `_, _ = filepath.EvalSymlinks("x")`)
		}, "filepath.EvalSymlinks en laneOpenAt"},
		{"fs.ReadFile", laneFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `iofs "io/fs"`), `func mutFS() { _, _ = iofs.ReadFile(nil, "x") }`)
		}, "fs.ReadFile"},
		{"símbolo no permitido dentro de una excepción", laneFile, func(t *testing.T, src string) string {
			return insertInFunc(t, src, "resolveStructurePath", `_, _ = os.Readlink("x")`)
		}, "os.Readlink en resolveStructurePath"},
	})
}

// La regla del puerto falla si un comando del alcance accede al target sin
// pasar por él (tarea 1.1).
func TestTargetPortRuleCatchesMutations(t *testing.T) {
	const (
		openFile   = "internal/commands/open.go"
		originFile = "internal/commands/origin.go"
		agentFile  = "internal/commands/agent.go"
	)
	runMutations(t, targetPortRule, []mutation{
		{"os.Stat", openFile, func(t *testing.T, src string) string {
			return insertInFunc(t, src, "openAt", `_, _ = os.Stat("x")`)
		}, "os.Stat en openAt"},
		{"os.Getwd", originFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"os"`), `func mutGetwd() { _, _ = os.Getwd() }`)
		}, "os.Getwd en mutGetwd"},
		{"os.TempDir", "internal/commands/workspace.go", func(t *testing.T, src string) string {
			return appendFunc(src, `func mutTempDir() string { return os.TempDir() }`)
		}, "os.TempDir en mutTempDir"},
		{"syscall.Flock", openFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"syscall"`), `func mutFlock() { _ = syscall.Flock(0, syscall.LOCK_EX) }`)
		}, `"syscall"`},
		{"workspace.ObserveTree fuera del perfil del catálogo", openFile, func(t *testing.T, src string) string {
			return insertInFunc(t, src, "syncProfile", `_, _ = workspace.ObserveTree("x", nil)`)
		}, "workspace.ObserveTree en syncProfile"},
		{"local.RealPathNearest", originFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"github.com/yohanyflores/yoby/internal/sys/local"`), `func mutReal() { _, _ = local.RealPathNearest("x") }`)
		}, "local.RealPathNearest en mutReal"},
		{"os.ReadDir en inbox", "internal/commands/inbox.go", func(t *testing.T, src string) string {
			return insertInFunc(t, src, "inboxListAt", `_, _ = os.ReadDir("x")`)
		}, "os.ReadDir en inboxListAt"},
		{"local.OpenInbox en inbox", "internal/commands/inbox.go", func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"github.com/yohanyflores/yoby/internal/sys/local"`), `func mutInbox() { _, _ = local.OpenInbox("x", "y") }`)
		}, "local.OpenInbox en mutInbox"},
		{"local.DockerCheckAvailable", agentFile, func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"github.com/yohanyflores/yoby/internal/sys/local"`), `func mutDocker() { _ = local.DockerCheckAvailable(nil) }`)
		}, "local.DockerCheckAvailable en mutDocker"},
		{"os.Stat en las rutas señaladas", "internal/commands/pointed.go", func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"os"`), `func mutPointed() { _, _ = os.Stat("x") }`)
		}, "os.Stat en mutPointed"},
		{"local.DockerExec en las rutas señaladas", "internal/commands/pointed.go", func(t *testing.T, src string) string {
			src = addImport(src, `"github.com/yohanyflores/yoby/internal/sys/local"`)
			return insertInFunc(t, src, "checkPointed", `_, _ = local.DockerExec(ctx, "c", "u", "", nil)`)
		}, "local.DockerExec en checkPointed"},
		{"local.ObserveAgentAccounts en las cuentas", "internal/commands/agent_account.go", func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"github.com/yohanyflores/yoby/internal/sys/local"`), `func mutAccounts() { _, _ = local.ObserveAgentAccounts("r", "i", "a") }`)
		}, "local.ObserveAgentAccounts en mutAccounts"},
		{"os.ReadFile en view", "internal/commands/view.go", func(t *testing.T, src string) string {
			return appendFunc(addImport(src, `"os"`), `func mutView() { _, _ = os.ReadFile("x") }`)
		}, "os.ReadFile en mutView"},
		{"workspace.ObserveTree en view", "internal/commands/view.go", func(t *testing.T, src string) string {
			return insertInFunc(t, src, "viewRun", `_, _ = workspace.ObserveTree("x", nil)`)
		}, "workspace.ObserveTree en viewRun"},
		{"agent.ObserveAgent", agentFile, func(t *testing.T, src string) string {
			return insertInFunc(t, src, "agentListAt", `_, _ = agent.ObserveAgent(agent.Layout{}, "x")`)
		}, "agent.ObserveAgent en agentListAt"},
	})
}

// Una excepción que su función no usa hace fallar la regla.
func TestTargetPortRuleRejectsUnusedException(t *testing.T) {
	rule := targetPortRule
	rule.exceptions = map[string][]string{}
	for fn, syms := range targetPortRule.exceptions {
		rule.exceptions[fn] = syms
	}
	rule.exceptions["openAt"] = []string{"os.Stat"}
	_, used := rule.checkUsage(readModuleFiles(t, rule.globs))
	unused := rule.unusedExceptions(used)
	if len(unused) != 1 || !strings.Contains(unused[0], "openAt permite os.Stat") {
		t.Fatalf("debía rechazar solo la excepción sin uso de openAt: %v", unused)
	}
}

// Regla del permiso del ejecutor del target: solo los archivos de clonado,
// identidad y catálogo dan permiso para ejecutar Git en el target, y ninguno
// lo usa sobre un repositorio expuesto (ADR-0021).

const sysGitImport = modulePath + "/internal/sys/git"

var targetExecutionFiles = []string{
	"internal/sys/local/clones.go",         // rama del clon privado, antes de publicarlo
	"internal/sys/local/target_clone.go",   // clonado, rama inicial y validación del nombre de rama
	"internal/sys/local/git_identity.go",   // identidad de Git del usuario
	"internal/sys/local/target_catalog.go", // init y commit del catálogo
}

// checkTargetExecutionGrants busca `git.AllowTargetExecution` (por la ruta de
// importación de sys/git) en files.
func checkTargetExecutionGrants(files map[string][]byte) []string {
	var violations []string
	for _, name := range sortedKeys(files) {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, files[name], 0)
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: no se pudo analizar: %v", name, err))
			continue
		}
		imports, _ := parseImports(fset, name, file, nil)
		for _, spec := range file.Imports {
			// Por la ruta decodificada, no por su grafía: un literal crudo
			// (`...`) no la esconde (B3-B1).
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err == nil && importPath == sysGitImport && spec.Name != nil && spec.Name.Name == "." {
				violations = append(violations, fmt.Sprintf("%s: dot import de sys/git", name))
			}
		}
		if slices.Contains(targetExecutionFiles, name) {
			continue
		}
		packageSelectors(file, imports, func(fn, importPath, sym string, pos token.Pos) {
			if importPath == sysGitImport && sym == "AllowTargetExecution" {
				violations = append(violations, fmt.Sprintf("%s:%d: da permiso al ejecutor del target fuera de los archivos de clonado, identidad y catálogo",
					name, fset.Position(pos).Line))
			}
		})
	}
	return violations
}

// moduleGoFiles lee todos los .go del módulo que no son tests, salvo los del
// propio sys/git, que define el permiso.
func moduleGoFiles(t *testing.T) map[string][]byte {
	t.Helper()
	root := findModuleRoot(t)
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" || d.Name() == "openspec" || d.Name() == "docs") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/sys/git/") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[rel] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestTargetExecutionGrants(t *testing.T) {
	files := moduleGoFiles(t)
	for _, f := range targetExecutionFiles {
		if _, ok := files[f]; !ok {
			t.Errorf("el archivo permitido %s no existe", f)
		}
	}
	for _, v := range checkTargetExecutionGrants(files) {
		t.Error(v)
	}

	t.Run("falla si se agrega un uso a propósito", func(t *testing.T) {
		const victim = "internal/sys/local/lane_integrate.go"
		mutated := map[string][]byte{}
		for k, v := range files {
			mutated[k] = v
		}
		src, ok := mutated[victim]
		if !ok {
			t.Fatalf("falta %s", victim)
		}
		body := string(src)
		if !strings.Contains(body, `"`+sysGitImport+`"`) {
			body = strings.Replace(body, "import (", "import (\n\tgit \""+sysGitImport+"\"", 1)
		}
		body += "\nfunc mutGrant(ctx context.Context) context.Context { return git.AllowTargetExecution(ctx) }\n"
		mutated[victim] = []byte(body)
		violations := checkTargetExecutionGrants(mutated)
		if len(violations) != 1 || !strings.Contains(violations[0], victim) {
			t.Fatalf("la regla debía fallar solo en %s: %v", victim, violations)
		}
	})

	t.Run("falla con un dot import de sys/git escrito como literal crudo", func(t *testing.T) {
		const victim = "internal/sys/local/lane_integrate.go"
		mutated := map[string][]byte{}
		for k, v := range files {
			mutated[k] = v
		}
		body := strings.Replace(string(mutated[victim]), "import (", "import (\n\t. `"+sysGitImport+"`", 1)
		mutated[victim] = []byte(body)
		violations := checkTargetExecutionGrants(mutated)
		if len(violations) != 1 || !strings.Contains(violations[0], "dot import de sys/git") {
			t.Fatalf("la regla debía fallar con el dot import crudo: %v", violations)
		}
	})
}
