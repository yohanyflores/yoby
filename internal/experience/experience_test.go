package experience

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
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

func readDockerfile(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), "experience", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDockerfileDeclaresTools(t *testing.T) {
	data := readDockerfile(t)
	re := regexp.MustCompile(`(?m)^LABEL ` + regexp.QuoteMeta(ToolsLabel) + `="([^"]*)"$`)
	m := re.FindAllSubmatch(data, -1)
	if len(m) != 1 {
		t.Fatalf("experience/Dockerfile debe declarar exactamente una vez LABEL %s=\"...\" (encontradas: %d)", ToolsLabel, len(m))
	}
	got := Tools(map[string]string{ToolsLabel: string(m[0][1])})
	for _, want := range RequiredTools {
		if !slices.Contains(got, want) {
			t.Errorf("la etiqueta %s del Dockerfile (%q) no incluye %q", ToolsLabel, m[0][1], want)
		}
	}
}

func TestDockerfileDeclaresMiseEnv(t *testing.T) {
	data := readDockerfile(t)
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^ENV (MISE_[A-Z_]+)=(\S*)$`).FindAllSubmatch(data, -1) {
		if _, dup := got[string(m[1])]; dup {
			t.Errorf("experience/Dockerfile declara dos veces %s", m[1])
		}
		got[string(m[1])] = string(m[2])
	}
	if !reflect.DeepEqual(got, MiseEnv) {
		t.Fatalf("el entorno de mise de experience/Dockerfile es %v, y internal/experience espera %v", got, MiseEnv)
	}
}

func TestDockerfileActivatesMiseInBash(t *testing.T) {
	data := readDockerfile(t)
	if !regexp.MustCompile(`eval "\$\(mise activate bash\)"\\n' >> /etc/bash\.bashrc`).Match(data) {
		t.Error("experience/Dockerfile no agrega `eval \"$(mise activate bash)\"` a /etc/bash.bashrc")
	}
	if !regexp.MustCompile(`(?m)^COPY --chmod=0644 mise/config\.toml /etc/mise/config\.toml$`).Match(data) {
		t.Error("experience/Dockerfile no copia la capa de la experiencia a /etc/mise/config.toml")
	}
}

func TestTools(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   []string
	}{
		{"sin etiqueta", nil, nil},
		{"vacía", map[string]string{ToolsLabel: ""}, nil},
		{"lista", map[string]string{ToolsLabel: "git,mise,zellij"}, []string{"git", "mise", "zellij"}},
		{"espacios, mayúsculas y vacíos", map[string]string{ToolsLabel: " Git , ,ZELLIJ,"}, []string{"git", "zellij"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Tools(c.labels); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Tools() = %v, se esperaba %v", got, c.want)
			}
		})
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

// Un `COPY --chmod` crea las carpetas que faltan con ese mismo permiso: con
// 0644, sin el bit de ejecución, el usuario del contenedor no puede entrar.
// Pasó con /etc/mise, y mise ignoraba la capa de la experiencia sin avisar.
// Cada COPY con --chmod tiene que caer en una carpeta que el Dockerfile crea
// antes con mkdir, o que ya trae la imagen base.
func TestDockerfileCopyChmodTargetsExistingDirs(t *testing.T) {
	baseDirs := []string{"/usr/local/bin"}
	data := string(readDockerfile(t))
	re := regexp.MustCompile(`(?m)^COPY --chmod=\S+ \S+ (\S+)$`)
	matches := re.FindAllStringSubmatchIndex(data, -1)
	if len(matches) == 0 {
		t.Fatal("experience/Dockerfile no tiene ningún COPY --chmod")
	}
	mkdirDir := regexp.MustCompile(`^\s+(/\S+) \\$`)
	for _, m := range matches {
		dst := data[m[2]:m[3]]
		dir := filepath.Dir(dst)
		if slices.Contains(baseDirs, dir) {
			continue
		}
		created := false
		for _, line := range regexp.MustCompile(`\n`).Split(data[:m[0]], -1) {
			if sm := mkdirDir.FindStringSubmatch(line); sm != nil && sm[1] == dir {
				created = true
			}
		}
		if !created {
			t.Errorf("COPY --chmod a %s: el Dockerfile no crea antes %s con mkdir; COPY la crearía con el permiso del archivo", dst, dir)
		}
	}
}
