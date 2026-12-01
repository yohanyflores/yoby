package experience

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestBuildScriptUsesDefaultImageRef(t *testing.T) {
	root := findModuleRoot(t)
	buildScript := filepath.Join(root, "experience", "build.sh")

	data, err := os.ReadFile(buildScript)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", buildScript, err)
	}

	re := regexp.MustCompile(`(?m)^IMAGE_REF="([^"]+)"$`)
	m := re.FindSubmatch(data)
	if m == nil {
		t.Fatalf("%s no declara IMAGE_REF=\"...\"", buildScript)
	}
	got := string(m[1])
	if got != DefaultImageRef {
		t.Fatalf("experience/build.sh declara IMAGE_REF=%q, pero internal/experience espera %q", got, DefaultImageRef)
	}
}

func TestDockerfileDeclaresContractVersion(t *testing.T) {
	root := findModuleRoot(t)
	dockerfile := filepath.Join(root, "experience", "Dockerfile")

	data, err := os.ReadFile(dockerfile)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", dockerfile, err)
	}

	re := regexp.MustCompile(`(?m)^LABEL ` + regexp.QuoteMeta(ContractLabel) + `="([^"]+)"$`)
	m := re.FindAllSubmatch(data, -1)
	if len(m) != 1 {
		t.Fatalf("%s debe declarar exactamente una vez LABEL %s=\"...\" (encontradas: %d)", dockerfile, ContractLabel, len(m))
	}
	if got := string(m[0][1]); got != ContractVersion {
		t.Fatalf("experience/Dockerfile declara %s=%q, pero internal/experience espera %q", ContractLabel, got, ContractVersion)
	}
}

func TestDockerfileUsesEntrypoint(t *testing.T) {
	root := findModuleRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "experience", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`(?m)^COPY --chmod=0755 entrypoint\.sh /usr/local/bin/yoby-entrypoint$`,
		`(?m)^ENTRYPOINT \["/usr/local/bin/yoby-entrypoint"\]$`,
	} {
		if !regexp.MustCompile(want).Match(data) {
			t.Errorf("experience/Dockerfile no cumple %s", want)
		}
	}
	// El último USER debe ser root: el entrypoint ajusta el usuario antes de
	// que yoby lance nada con `docker exec --user yoby`.
	users := regexp.MustCompile(`(?m)^USER (\S+)$`).FindAllSubmatch(data, -1)
	if len(users) == 0 || string(users[len(users)-1][1]) != "root" {
		t.Errorf("el último USER de experience/Dockerfile debe ser root")
	}
}

func findModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no se encontró go.mod")
		}
		dir = parent
	}
}
