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

// Regla de accesos en el target (ADR-0021, design.md "Controles mecánicos").
// En los archivos donde pasan las operaciones de lanes, ningún acceso al
// sistema de archivos del target va por ruta: va por el observador anclado o
// por el relevo. La regla es una lista blanca por AST.

// targetAccessGlobs son los archivos que cubre la regla, relativos a la raíz
// del módulo. No se revisan los `_test.go`.
var targetAccessGlobs = []string{
	"internal/commands/lane*.go",
	"internal/commands/workspace_experience.go",
	"internal/sys/local/lane_integrate.go",
	"internal/sys/local/worktree_steps.go",
}

// forbiddenTargetImports no tienen excepción.
var forbiddenTargetImports = []string{"syscall", "golang.org/x/sys/unix", "io/ioutil", "os/exec"}

// allowedOSSymbols son los símbolos de `os` que no reciben rutas. Las
// constantes `Mode*` también se permiten.
var allowedOSSymbols = []string{
	"Getuid", "Getgid", "Getpid", "Getenv", "LookupEnv", "UserHomeDir", "TempDir",
	"Stdin", "Stdout", "Stderr", "ErrNotExist", "ErrExist", "IsNotExist", "IsExist",
	"File", "FileInfo", "FileMode",
}

// forbiddenPkgSymbols son los símbolos prohibidos de los paquetes que, por lo
// demás, solo operan sobre texto o tipos.
var forbiddenPkgSymbols = map[string][]string{
	"path/filepath": {"EvalSymlinks", "Walk", "WalkDir", "Glob"},
	"io/fs":         {"ReadDir", "ReadFile", "Stat", "Lstat", "ReadLink", "Sub", "Glob", "WalkDir"},
}

// targetAccessExceptions nombra, por función, los símbolos de `os` y
// `filepath` que puede usar: la estructura que el contenedor no puede
// reemplazar (la raíz, la carpeta del workspace, y `repositories/` y `lanes/`,
// que son puntos de montaje) y `.yoby/`, que no se monta.
var targetAccessExceptions = map[string][]string{
	// La estructura: la resolución de repositories/ y lanes/.
	"resolveStructurePath":   {"filepath.EvalSymlinks"},
	"canonicalLanesDir":      {},
	"ownsWorkspaceContainer": {"filepath.EvalSymlinks", "os.Lstat"},
	"hasValidLanesMount":     {"filepath.EvalSymlinks", "os.Lstat"},
	"checkLanesMount":        {"os.Stat"},
	// Lo que no es un repo expuesto.
	"workspaceExperienceDir":  {"os.Lstat", "filepath.EvalSymlinks", "os.Stat"},
	"readWorkspaceExperience": {"os.Lstat", "os.ReadFile"},
	"checkTargetRootAndPaths": {"os.Stat"},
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

// checkTargetAccess aplica la regla a files (nombre → fuente).
func checkTargetAccess(files map[string][]byte) []string {
	violations, _ := checkTargetAccessUsage(files)
	return violations
}

// checkTargetAccessUsage aplica la regla y devuelve, además, qué excepciones
// (`función símbolo`) se usaron.
func checkTargetAccessUsage(files map[string][]byte) ([]string, map[string]bool) {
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
		imports, importViolations := parseImports(fset, name, file, forbiddenTargetImports)
		violations = append(violations, importViolations...)
		packageSelectors(file, imports, func(fn, importPath, sym string, pos token.Pos) {
			qualified := path.Base(importPath) + "." + sym
			allowed := false
			switch importPath {
			case "os":
				allowed = slices.Contains(allowedOSSymbols, sym) || strings.HasPrefix(sym, "Mode")
			case "path/filepath", "io/fs":
				allowed = !slices.Contains(forbiddenPkgSymbols[importPath], sym)
			default:
				return
			}
			if allowed {
				return
			}
			if except, ok := targetAccessExceptions[fn]; ok && slices.Contains(except, qualified) {
				used[fn+" "+qualified] = true
				return
			}
			where := "fuera de toda función"
			if fn != "" {
				where = "en " + fn
			}
			violations = append(violations, fmt.Sprintf("%s:%d: %s %s accede al target por ruta; usa el observador anclado o el relevo",
				name, fset.Position(pos).Line, qualified, where))
		})
	}
	return violations, used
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
	files := readModuleFiles(t, targetAccessGlobs)
	violations, used := checkTargetAccessUsage(files)
	for _, v := range violations {
		t.Error(v)
	}
	// Cada excepción da solo los símbolos que su función usa.
	for fn, syms := range targetAccessExceptions {
		for _, sym := range syms {
			if !used[fn+" "+sym] {
				t.Errorf("la excepción de %s permite %s, que no usa: quítala", fn, sym)
			}
		}
	}
}

// La regla falla si se agrega a propósito un acceso por ruta.
func TestTargetAccessRuleCatchesMutations(t *testing.T) {
	base := readModuleFiles(t, targetAccessGlobs)
	const laneFile = "internal/commands/lane.go"
	if _, ok := base[laneFile]; !ok {
		t.Fatalf("falta %s", laneFile)
	}
	if v := checkTargetAccess(base); len(v) != 0 {
		t.Fatalf("la base debe cumplir la regla: %v", v)
	}
	addImport := func(src, imp string) string {
		return strings.Replace(src, "import (", "import (\n\t"+imp, 1)
	}
	appendFunc := func(src, body string) string { return src + "\n" + body + "\n" }
	insertInFunc := func(t *testing.T, src, fn, stmt string) string {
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

	mutations := []struct {
		name   string
		file   string
		mutate func(t *testing.T, src string) string
		want   string
	}{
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
		{"símbolo no permitido dentro de una excepción", "internal/commands/workspace_experience.go", func(t *testing.T, src string) string {
			return insertInFunc(t, src, "checkLanesMount", `_, _ = os.Readlink("x")`)
		}, "os.Readlink en checkLanesMount"},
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
			violations := checkTargetAccess(files)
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
