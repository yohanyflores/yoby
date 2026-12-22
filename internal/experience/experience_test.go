package experience

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestBuildScriptUsesLocalImageRef(t *testing.T) {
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
	if got != LocalImageRef {
		t.Fatalf("experience/build.sh declara IMAGE_REF=%q, pero internal/experience espera %q", got, LocalImageRef)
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

// experienceConfig es lo que los tests leen de experience/mise/config.toml, la
// capa de la experiencia que el Dockerfile copia a /etc/mise/config.toml.
type experienceConfig struct {
	Tools     map[string]any            `toml:"tools"`
	ToolAlias map[string]string         `toml:"tool_alias"`
	Dotfiles  map[string]map[string]any `toml:"dotfiles"`
}

func readExperienceConfig(t *testing.T) experienceConfig {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), "experience", "mise", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg experienceConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("experience/mise/config.toml no es TOML válido: %v", err)
	}
	return cfg
}

// pythonApps devuelve las aplicaciones de Python de la experiencia: una por
// cada experience/python/<app>.txt.
func pythonApps(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(findModuleRoot(t), "experience", "python", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var apps []string
	for _, f := range files {
		apps = append(apps, strings.TrimSuffix(filepath.Base(f), ".txt"))
	}
	return apps
}

func dockerfileLabel(t *testing.T, name string) string {
	t.Helper()
	re := regexp.MustCompile(`(?m)^LABEL ` + regexp.QuoteMeta(name) + `="([^"]*)"$`)
	m := re.FindAllSubmatch(readDockerfile(t), -1)
	if len(m) != 1 {
		t.Fatalf("experience/Dockerfile debe declarar exactamente una vez LABEL %s=\"...\" (encontradas: %d)", name, len(m))
	}
	return string(m[0][1])
}

// La etiqueta de herramientas es exactamente [tools] más git, mise, zellij y
// las aplicaciones de Python (spec experiencia, "Herramientas declaradas por
// la experiencia"), con el nombre con que el perfil las declararía.
func TestDockerfileToolsLabelMatchesConfig(t *testing.T) {
	cfg := readExperienceConfig(t)
	want := []string{"git", "mise", "zellij"}
	for k := range cfg.Tools {
		if k != strings.ToLower(k) || strings.ContainsAny(k, ":/[") {
			t.Errorf("la clave %q de [tools] no es un nombre simple; usar [tool_alias] para el backend", k)
		}
		want = append(want, k)
	}
	apps := pythonApps(t)
	if len(apps) == 0 {
		t.Fatal("no hay aplicaciones de Python en experience/python/")
	}
	want = append(want, apps...)
	slices.Sort(want)

	got := Tools(map[string]string{ToolsLabel: dockerfileLabel(t, ToolsLabel)})
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("la etiqueta %s del Dockerfile es %v, y config.toml más las fijas dan %v", ToolsLabel, got, want)
	}
	for alias := range cfg.ToolAlias {
		if _, ok := cfg.Tools[alias]; !ok {
			t.Errorf("[tool_alias] declara %q, que no está en [tools]", alias)
		}
	}
}

// Los clientes de plataformas no van en la experiencia: el perfil los declara
// (ADR-0032).
func TestExperienceHasNoPlatformClients(t *testing.T) {
	cfg := readExperienceConfig(t)
	label := Tools(map[string]string{ToolsLabel: dockerfileLabel(t, ToolsLabel)})
	for _, client := range []string{"gh", "gh-dash", "glab"} {
		if _, ok := cfg.Tools[client]; ok {
			t.Errorf("[tools] de config.toml declara %s, un cliente de plataforma", client)
		}
		if _, ok := cfg.ToolAlias[client]; ok {
			t.Errorf("[tool_alias] de config.toml declara %s, un cliente de plataforma", client)
		}
		if slices.Contains(label, client) {
			t.Errorf("la etiqueta %s del Dockerfile lista %s, un cliente de plataforma", ToolsLabel, client)
		}
	}
}

// Cada aplicación de Python se instala en el Dockerfile y tiene su fuente.
func TestDockerfileInstallsPythonApps(t *testing.T) {
	data := readDockerfile(t)
	m := regexp.MustCompile(`(?m)^\s+for app in ([a-z0-9 -]+); do \\$`).FindSubmatch(data)
	if m == nil {
		t.Fatal("experience/Dockerfile no tiene el bucle que instala las aplicaciones de Python")
	}
	got := strings.Fields(string(m[1]))
	slices.Sort(got)
	if want := pythonApps(t); !slices.Equal(got, want) {
		t.Fatalf("el Dockerfile instala %v, y experience/python/ tiene %v", got, want)
	}
	for _, app := range got {
		if _, err := os.Stat(filepath.Join(findModuleRoot(t), "experience", "python", app+".in")); err != nil {
			t.Errorf("falta experience/python/%s.in, la fuente de %s.txt", app, app)
		}
	}
}

// El lockfile fija cada herramienta de [tools], en su versión, con URL y
// checksum para las dos arquitecturas (ADR-0016).
func TestExperienceLockCoversTools(t *testing.T) {
	cfg := readExperienceConfig(t)
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), "experience", "mise", "mise.lock"))
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Tools map[string][]map[string]any `toml:"tools"`
	}
	if err := toml.Unmarshal(data, &lock); err != nil {
		t.Fatalf("experience/mise/mise.lock no es TOML válido: %v", err)
	}
	for name, version := range cfg.Tools {
		entries := lock.Tools[name]
		if len(entries) != 1 {
			t.Errorf("mise.lock tiene %d entradas para %s; regenerarlo con experience/lock.sh", len(entries), name)
			continue
		}
		e := entries[0]
		if e["version"] != version {
			t.Errorf("mise.lock fija %s en %v, y config.toml pide %v", name, e["version"], version)
		}
		for _, platform := range []string{"linux-x64", "linux-arm64"} {
			p, _ := e["platforms."+platform].(map[string]any)
			if p["url"] == nil || !strings.HasPrefix(fmt.Sprint(p["checksum"]), "sha256:") {
				t.Errorf("mise.lock no tiene URL y checksum de %s para %s", name, platform)
			}
		}
	}
	for name := range lock.Tools {
		if _, ok := cfg.Tools[name]; !ok {
			t.Errorf("mise.lock fija %s, que no está en config.toml", name)
		}
	}
}

// La etiqueta de dotfiles es exactamente la lista de destinos del [dotfiles]
// de la capa de la experiencia, y cada entrada es un default con merge =
// "missing" y su fuente en experience/mise/dotfiles/ (ADR-0016).
func TestDockerfileDotfilesLabelMatchesConfig(t *testing.T) {
	cfg := readExperienceConfig(t)
	const id = "/yoby-experience"
	var want []string
	for key, entry := range cfg.Dotfiles {
		target, ok := strings.CutSuffix(key, id)
		if !ok {
			t.Errorf("la entrada %q de [dotfiles] no usa el identificador %s", key, id)
			continue
		}
		if entry["merge"] != "missing" {
			t.Errorf("la entrada %q de [dotfiles] debe usar merge = \"missing\"", key)
		}
		src, _ := entry["source"].(string)
		if !strings.HasPrefix(src, "dotfiles/") {
			t.Errorf("la entrada %q de [dotfiles] debe tomar su fuente de dotfiles/", key)
		} else if _, err := os.Stat(filepath.Join(findModuleRoot(t), "experience", "mise", src)); err != nil {
			t.Errorf("falta la fuente de %q: %v", key, err)
		}
		want = append(want, target)
	}
	slices.Sort(want)

	got, ok := Dotfiles(map[string]string{DotfilesLabel: dockerfileLabel(t, DotfilesLabel)})
	if !ok {
		t.Fatal("Dotfiles no encontró la etiqueta")
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("la etiqueta %s del Dockerfile es %v, y [dotfiles] de config.toml da %v", DotfilesLabel, got, want)
	}
	if !slices.Contains(got, "~/.config/lazygit/config.yml") {
		t.Error("la experiencia debe aplicar defaults a la configuración de lazygit (spec experiencia)")
	}
}

func TestDotfiles(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   []string
		ok     bool
	}{
		{"sin etiqueta", nil, nil, false},
		{"vacía", map[string]string{DotfilesLabel: ""}, nil, true},
		{"lista", map[string]string{DotfilesLabel: " ~/.config/Lazygit/config.yml, ,~/.config/starship.toml,"}, []string{"~/.config/Lazygit/config.yml", "~/.config/starship.toml"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := Dotfiles(c.labels)
			if !reflect.DeepEqual(got, c.want) || ok != c.ok {
				t.Fatalf("Dotfiles() = %v, %v; se esperaba %v, %v", got, ok, c.want, c.ok)
			}
		})
	}
}

// Los padres de ~/.local/share/yoby/agents quedan atravesables por cualquier
// UID, y los envoltorios de los agentes están en el PATH (contrato 3).
func TestDockerfileAgentsContract(t *testing.T) {
	data := readDockerfile(t)
	if !regexp.MustCompile(`(?m)^ENV PATH=/home/yoby/\.local/share/yoby/agents/bin:`).Match(data) {
		t.Error("experience/Dockerfile no antepone ~/.local/share/yoby/agents/bin al PATH")
	}
	m := regexp.MustCompile(`(?s)chmod 0755 \\\n((?:\s+/\S+(?: \\)?\n)+)`).FindSubmatch(data)
	if m == nil {
		t.Fatal("experience/Dockerfile no deja en 0755 los padres de los montajes de los agentes")
	}
	got := strings.Fields(strings.ReplaceAll(string(m[1]), `\`, ""))
	for _, want := range []string{"/home/yoby", "/home/yoby/.local", "/home/yoby/.local/share", "/home/yoby/.local/share/yoby"} {
		if !slices.Contains(got, want) {
			t.Errorf("experience/Dockerfile no deja %s en 0755", want)
		}
	}
}

// PublishedImage, si no está vacía, es una referencia de GHCR fijada por
// digest: nunca una etiqueta que pueda moverse (spec experiencia, "Imagen de
// experiencia de cada versión").
func TestPublishedImageIsPinnedByDigest(t *testing.T) {
	re := regexp.MustCompile(`^ghcr\.io/yohanyflores/yoby-experience(:experience-v[0-9]+)?@sha256:[0-9a-f]{64}$`)
	digest := "@sha256:" + strings.Repeat("ab", 32)
	for ref, ok := range map[string]bool{
		"ghcr.io/yohanyflores/yoby-experience:experience-v3" + digest: true,
		"ghcr.io/yohanyflores/yoby-experience" + digest:               true,
		"ghcr.io/yohanyflores/yoby-experience:main":                   false,
		"ghcr.io/yohanyflores/yoby-experience:experience-v3":          false,
		"ghcr.io/otro/yoby-experience" + digest:                       false,
	} {
		if re.MatchString(ref) != ok {
			t.Errorf("%q: se esperaba %v", ref, ok)
		}
	}
	if PublishedImage != "" && !re.MatchString(PublishedImage) {
		t.Fatalf("PublishedImage = %q no es una referencia de GHCR fijada por digest", PublishedImage)
	}
}

// El workflow de la experiencia fija una versión reescribiendo con sed la
// línea `const PublishedImage = "…"` de published.go: tiene que existir una
// sola vez y con esa forma exacta.
func TestPublishedImageLineMatchesWorkflow(t *testing.T) {
	root := findModuleRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "internal", "experience", "published.go"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(regexp.MustCompile(`(?m)^const PublishedImage = ".*"$`).FindAll(data, -1)); n != 1 {
		t.Fatalf("published.go debe tener una sola línea `const PublishedImage = \"…\"`, tiene %d", n)
	}
	wf, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "experience.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`s|^const PublishedImage = \".*\"$|const PublishedImage = \"$ref\"|`,
		"file=internal/experience/published.go",
		`ref="$IMAGE:$TAG@$DIGEST"`,
		"IMAGE: " + strings.SplitN(MainImageRef, ":", 2)[0],
	} {
		if !strings.Contains(string(wf), want) {
			t.Errorf("el workflow no contiene %q", want)
		}
	}
}

func TestSupportsRelativeWorktrees(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   bool
	}{
		{"sin etiquetas", nil, false},
		{"vacía", map[string]string{RelativeWorktreesLabel: ""}, false},
		{"falsa", map[string]string{RelativeWorktreesLabel: "false"}, false},
		{"inválida", map[string]string{RelativeWorktreesLabel: "1"}, false},
		{"verdadera", map[string]string{RelativeWorktreesLabel: "true"}, true},
		{"con espacios", map[string]string{RelativeWorktreesLabel: " true "}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SupportsRelativeWorktrees(c.labels); got != c.want {
				t.Fatalf("SupportsRelativeWorktrees(%v) = %v, se esperaba %v", c.labels, got, c.want)
			}
		})
	}
}

func TestDockerfileLanesSupport(t *testing.T) {
	data := string(readDockerfile(t))

	if got := dockerfileLabel(t, RelativeWorktreesLabel); got != "true" {
		t.Fatalf("experience/Dockerfile declara %s=%q, se esperaba \"true\"", RelativeWorktreesLabel, got)
	}
	if !regexp.MustCompile(`(?m)^\s+/workspace/lanes \\$`).MatchString(data) {
		t.Error("experience/Dockerfile no crea /workspace/lanes")
	}
	for _, want := range []string{
		`(?m)^ARG GIT_BACKPORTS_SNAPSHOT=[0-9]{8}T[0-9]{6}Z$`,
		`(?m)^ARG GIT_VERSION=1:2\.(4[89]|[5-9][0-9])\.[^[:space:]]+~bpo13\+`,
		`URIs: https://snapshot\.debian\.org/archive/debian/\$\{GIT_BACKPORTS_SNAPSHOT\}/`,
		`Suites: trixie-backports`,
		`Signed-By: /usr/share/keyrings/debian-archive-keyring\.gpg`,
		`"git=\$\{GIT_VERSION\}"`,
		`"git-man=\$\{GIT_VERSION\}"`,
		`rm -f /etc/apt/sources\.list\.d/trixie-backports-snapshot\.sources`,
	} {
		if !regexp.MustCompile(want).MatchString(data) {
			t.Errorf("experience/Dockerfile no cumple %s", want)
		}
	}
	for _, forbidden := range []string{"Trusted: yes", "allow-unauthenticated", "AllowInsecureRepositories"} {
		if strings.Contains(data, forbidden) {
			t.Errorf("experience/Dockerfile desactiva la validación de firmas APT con %q", forbidden)
		}
	}
}

func TestExperienceWorkflowVerifiesLanesPerArchByDigest(t *testing.T) {
	wfBytes, err := os.ReadFile(filepath.Join(findModuleRoot(t), ".github", "workflows", "experience.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(wfBytes)
	mergeIdx := strings.Index(wf, "\n  merge:")
	if mergeIdx < 0 {
		t.Fatal("el workflow no define el job merge")
	}
	buildJob := wf[:mergeIdx]
	for _, want := range []string{
		`ref="$IMAGE@$DIGEST"`,
		`docker pull "$ref"`,
		RelativeWorktreesLabel,
		`test -d /workspace/lanes`,
		`git --version`,
		`worktree.useRelativePaths true`,
		`extensions.relativeWorktrees`,
		`worktree list --porcelain`,
	} {
		if !strings.Contains(buildJob, want) {
			t.Errorf("el job build del workflow no verifica %q por digest antes de merge", want)
		}
	}
}

// ADR-0026: bases persistibles que declara la imagen.
func TestPersistBases(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   []string
	}{
		{"etiqueta ausente", map[string]string{}, nil},
		{"etiqueta vacía", map[string]string{PersistBasesLabel: ""}, nil},
		{
			"las cuatro bases",
			map[string]string{PersistBasesLabel: "~/.config, ~/.local/share,~/.local/state ,~/.cache"},
			[]string{".config", ".local/share", ".local/state", ".cache"},
		},
		{
			"base mal escrita",
			map[string]string{PersistBasesLabel: "~/.confg,.local/share,~/,~/.cache/"},
			[]string{".confg", ".cache"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PersistBases(tc.labels); !slices.Equal(got, tc.want) {
				t.Errorf("PersistBases() = %q, se esperaba %q", got, tc.want)
			}
		})
	}
}

// ADR-0027: la imagen declara que incluye la identidad de git.
func TestIncludesGitIdentity(t *testing.T) {
	cases := []struct {
		labels map[string]string
		want   bool
	}{
		{map[string]string{}, false},
		{map[string]string{GitIdentityLabel: "true"}, true},
		{map[string]string{GitIdentityLabel: " true "}, true},
		{map[string]string{GitIdentityLabel: "yes"}, false},
		{map[string]string{GitIdentityLabel: ""}, false},
	}
	for _, tc := range cases {
		if got := IncludesGitIdentity(tc.labels); got != tc.want {
			t.Errorf("IncludesGitIdentity(%v) = %v, se esperaba %v", tc.labels, got, tc.want)
		}
	}
}

// ADR-0034: el editor por defecto de la imagen es yoby-editor, que está en el
// PATH del sistema, sin depender de mise.
func TestDockerfileDefaultEditor(t *testing.T) {
	content := string(readDockerfile(t))
	for _, want := range []string{
		"\nCOPY --chmod=0755 yoby-editor.sh /usr/local/bin/yoby-editor\n",
		"\nENV EDITOR=yoby-editor\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("el Dockerfile no contiene %q", want)
		}
	}
}

// ADR-0026 y ADR-0027: el Dockerfile declara las cuatro bases persistibles y
// la identidad de git, crea sus carpetas, incluye la identidad desde
// /etc/gitconfig e instala el compilador de C.
func TestDockerfileEnvironmentSupport(t *testing.T) {
	content := string(readDockerfile(t))
	persistBases := strings.Join([]string{"~/.config", "~/.local/share", "~/.local/state", "~/.cache"}, ",")
	for _, want := range []string{
		`LABEL ` + PersistBasesLabel + `="` + persistBases + `"`,
		`LABEL ` + GitIdentityLabel + `="true"`,
		`/home/yoby/.local/state`,
		`/home/yoby/.cache`,
		`/etc/yoby/git \`,
		`printf '[include]\n\tpath = /etc/yoby/git/config\n' > /etc/gitconfig`,
		"        gcc \\\n",
		"        libc6-dev \\\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("el Dockerfile no contiene %q", want)
		}
	}
	labels := map[string]string{PersistBasesLabel: persistBases}
	if got := PersistBases(labels); !slices.Equal(got, []string{".config", ".local/share", ".local/state", ".cache"}) {
		t.Errorf("PersistBases de la etiqueta del Dockerfile = %v", got)
	}
}
