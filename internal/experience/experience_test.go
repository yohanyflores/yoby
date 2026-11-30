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
