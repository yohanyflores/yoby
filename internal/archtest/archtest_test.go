package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulePath = "github.com/yohanyflores/yoby"

// allowedInternalImports refleja la tabla de paquetes de design.md y el ADR-0009.
// Si aparece un paquete nuevo en el módulo, debe agregarse explícitamente aquí.
var allowedInternalImports = map[string][]string{
	"cmd/yoby":            {"internal/cli", "internal/tui"},
	"internal/cli":        {"internal/commands"},
	"internal/tui":        {"internal/commands"},
	"internal/commands":   {"internal/agent", "internal/catalog", "internal/config", "internal/experience", "internal/icon", "internal/identity", "internal/interaction", "internal/plan", "internal/sys/clipboard", "internal/sys/desktop", "internal/sys/local", "internal/sys/remote", "internal/sys/svg", "internal/target", "internal/terminal", "internal/workspace"},
	"internal/agent":      {"internal/catalog", "internal/config", "internal/plan", "internal/target"},
	"internal/catalog":    {"internal/config", "internal/misetools", "internal/plan"},
	"internal/config":     {},
	"internal/experience": {"internal/misetools"},
	"internal/misetools":  {},
	// Íconos de DiceBear (ADR-0039): código puro, sin nada del módulo.
	"internal/icon":     {},
	"internal/identity": {"internal/catalog", "internal/config", "internal/plan"},
	// Núcleo puro de send, receive (ADR-0028) y forward (ADR-0030): no importa
	// nada del módulo.
	"internal/interaction":  {},
	"internal/plan":         {},
	"internal/target":       {"internal/catalog", "internal/config", "internal/plan"},
	"internal/terminal":     {"internal/catalog", "internal/config", "internal/plan"},
	"internal/workspace":    {"internal/agent", "internal/catalog", "internal/config", "internal/experience", "internal/identity", "internal/misetools", "internal/plan", "internal/target"},
	"internal/sys/local":    {"internal/plan", "internal/sys/desktop", "internal/sys/docker", "internal/sys/git", "internal/sys/gitrelay", "internal/sys/sshagent", "internal/sys/terminal"},
	"internal/sys/docker":   {},
	"internal/sys/git":      {},
	"internal/sys/gitrelay": {"internal/sys/git"},
	"internal/sys/sshagent": {},
	// Portapapeles, notificaciones y ventana activa del host (ADR-0028).
	"internal/sys/clipboard": {},
	// Abrir archivos y carpetas en el escritorio del host (ADR-0031).
	"internal/sys/desktop": {},
	// De SVG a PNG con rsvg-convert (ADR-0039 y ADR-0048).
	"internal/sys/svg": {},
	// Transporte hacia el target remoto (ADR-0023): mensajes con nombre y
	// JSON, sin tipos de dominio ni ejecución de planes.
	"internal/sys/remote":   {},
	"internal/sys/terminal": {},
	"internal/archtest":     {},
}

var planExecutors = map[string]bool{
	"internal/sys/local": true,
	"internal/sys/ssh":   true,
}

// transportAdapters solo mueven mensajes: no ejecutan planes ni conocen los
// tipos de dominio (design.md decisión 2).
var transportAdapters = []string{"internal/sys/remote"}

var forbiddenPackages = []string{
	"github.com/docker/docker",
	"golang.org/x/crypto/ssh",
}

type goListPackage struct {
	ImportPath   string   `json:"ImportPath"`
	Imports      []string `json:"Imports"`
	Deps         []string `json:"Deps"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

func TestArchitecturalBoundaries(t *testing.T) {
	pkgs := listAllPackages(t)
	if len(pkgs) == 0 {
		t.Fatal("go list no devolvió paquetes")
	}

	violations := checkBoundaries(pkgs)
	for _, v := range violations {
		t.Error(v)
	}
}

func listAllPackages(t *testing.T) []goListPackage {
	t.Helper()

	root := findModuleRoot(t)
	cmd := exec.Command("go", "list", "-deps", "-json", "./...")
	cmd.Dir = root

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("go list -deps -json ./... falló: %v\nstderr:\n%s", err, stderr.String())
	}

	dec := json.NewDecoder(&stdout)
	var pkgs []goListPackage
	for {
		var pkg goListPackage
		err := dec.Decode(&pkg)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("error decodificando salida de go list: %v", err)
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs
}

func findModuleRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no se encontró go.mod desde el directorio de trabajo")
		}
		dir = parent
	}
}

func checkBoundaries(pkgs []goListPackage) []string {
	var violations []string
	seenForbidden := map[string]bool{}

	for _, pkg := range pkgs {
		// Regla: prohibición de SDK de Docker y golang.org/x/crypto/ssh en cualquier paquete o dependencia.
		if isForbidden(pkg.ImportPath) && !seenForbidden[pkg.ImportPath] {
			seenForbidden[pkg.ImportPath] = true
			violations = append(violations, fmt.Sprintf("paquete prohibido presente en el grafo de dependencias: %s", pkg.ImportPath))
		}

		rel, ok := strings.CutPrefix(pkg.ImportPath, modulePath+"/")
		if !ok {
			continue
		}

		// Verifica prohibidos también en imports directos y de tests del módulo.
		for _, imp := range concat(pkg.Imports, pkg.TestImports, pkg.XTestImports) {
			if isForbidden(imp) {
				violations = append(violations, fmt.Sprintf("%s importa el paquete prohibido %s", rel, imp))
			}
		}

		allowed, known := allowedInternalImports[rel]
		if !known {
			violations = append(violations, fmt.Sprintf("paquete %s no está registrado en la tabla de fronteras de archtest", rel))
		}

		for _, imp := range pkg.Imports {
			// Regla: os/exec en código de producción solo en internal/sys/*.
			if imp == "os/exec" && !strings.HasPrefix(rel, "internal/sys/") {
				violations = append(violations, fmt.Sprintf("%s importa os/exec en código de producción (solo permitido en internal/sys/*)", rel))
			}

			impRel, isInternal := strings.CutPrefix(imp, modulePath+"/")
			if !isInternal {
				continue
			}

			// Regla: ejecutores del plan solo pueden ser importados por internal/commands.
			if planExecutors[impRel] && rel != "internal/commands" {
				violations = append(violations, fmt.Sprintf("%s importa el ejecutor de planes %s (solo permitido en internal/commands)", rel, impRel))
			}

			// Regla: importaciones internas permitidas según design.md.
			if known && !slices.Contains(allowed, impRel) {
				violations = append(violations, fmt.Sprintf("%s no puede importar %s (permitidos: %v)", rel, impRel, allowed))
			}
		}
	}

	return violations
}

func isForbidden(importPath string) bool {
	for _, prefix := range forbiddenPackages {
		if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
			return true
		}
	}
	return false
}

func concat(slicesIn ...[]string) []string {
	var out []string
	for _, s := range slicesIn {
		out = append(out, s...)
	}
	return out
}

// Un adaptador de transporte no es un ejecutor de planes ni importa paquetes
// del módulo: así no puede aplicar un plan ni conocer los tipos de dominio.
func TestTransportAdapters(t *testing.T) {
	for _, adapter := range transportAdapters {
		if planExecutors[adapter] {
			t.Errorf("%s es un adaptador de transporte y no puede ejecutar planes", adapter)
		}
		allowed, ok := allowedInternalImports[adapter]
		if !ok {
			t.Errorf("%s no está registrado en la tabla de fronteras", adapter)
		}
		if len(allowed) != 0 {
			t.Errorf("%s no puede importar paquetes del módulo: %v", adapter, allowed)
		}
	}
	// Mutación: un adaptador de transporte que importa el ejecutor.
	pkgs := []goListPackage{{ImportPath: modulePath + "/internal/sys/remote", Imports: []string{modulePath + "/internal/sys/local"}}}
	if v := checkBoundaries(pkgs); len(v) == 0 {
		t.Fatal("la frontera debía rechazar que internal/sys/remote importe internal/sys/local")
	}
}
