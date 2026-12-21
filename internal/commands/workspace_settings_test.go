package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/sys/local"
)

type settingsFixture struct {
	fx   openFixture
	home string
}

func newSettingsFixture(t *testing.T) settingsFixture {
	t.Helper()
	sf := settingsFixture{fx: readyFixture(t), home: t.TempDir()}
	cfg := filepath.Join(sf.home, ".config")
	writeFixture(t, filepath.Join(cfg, "user-dirs.dirs"), "XDG_DOWNLOAD_DIR=\"$HOME/Descargas\"\n", 0o644)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	return sf
}

func (sf settingsFixture) run(opts WorkspaceSettingsOptions) (WorkspaceSettingsResult, error) {
	return workspaceSettingsAt(context.Background(), sf.fx.catalogDir, sf.fx.localFile, opts,
		func() (string, error) { return sf.home, nil }, local.NewExecutor())
}

func (sf settingsFixture) local(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(sf.fx.localFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWorkspaceSettingsMostrar(t *testing.T) {
	sf := newSettingsFixture(t)
	before := sf.local(t)
	res, err := sf.run(WorkspaceSettingsOptions{Workspace: "api-fix"})
	if err != nil {
		t.Fatal(err)
	}
	want := WorkspaceSettingsResult{Workspace: "api-fix",
		OpenIn:    SettingValue{"floating", "default"},
		Downloads: SettingValue{filepath.Join(sf.home, "Descargas", "yoby", "api-fix"), "default"}}
	if res != want {
		t.Fatalf("res %+v", res)
	}
	data, _ := json.Marshal(res)
	for _, s := range []string{`"open_in":{"value":"floating","origin":"default"}`, `"origin":"default"`, `"changed":false`} {
		if !strings.Contains(string(data), s) {
			t.Fatalf("json %s sin %s", data, s)
		}
	}
	if !strings.Contains(res.Text(), "floating (default)") {
		t.Fatalf("texto %q", res.Text())
	}
	if sf.local(t) != before {
		t.Fatal("mostrar cambió local.toml")
	}

	// Los orígenes local y workspace.
	writeFixture(t, sf.fx.localFile, "this_target = \"laptop\"\n\n[interaction]\nopen_in = \"right\"\ndownloads_root = \"/datos/bajadas\"\n\n[interaction.workspaces.api-fix]\ndownloads = \"~/api\"\n", 0o644)
	res, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix"})
	if err != nil || res.OpenIn != (SettingValue{"right", "local"}) || res.Downloads != (SettingValue{filepath.Join(sf.home, "api"), "workspace"}) {
		t.Fatalf("res %+v, %v", res, err)
	}
	writeFixture(t, sf.fx.localFile, "this_target = \"laptop\"\n\n[interaction]\ndownloads_root = \"/datos/bajadas\"\n\n[interaction.workspaces.api-fix]\nopen_in = \"tab\"\n", 0o644)
	res, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix"})
	if err != nil || res.OpenIn != (SettingValue{"tab", "workspace"}) || res.Downloads != (SettingValue{"/datos/bajadas/api-fix", "local"}) {
		t.Fatalf("res %+v, %v", res, err)
	}
}

func TestWorkspaceSettingsCambiarYHeredar(t *testing.T) {
	sf := newSettingsFixture(t)
	base := "# mi máquina\nthis_target = \"laptop\"\n\n[identities.cliente]\nkeys = [\"~/.ssh/cliente\"]\n"
	writeFixture(t, sf.fx.localFile, base, 0o644)

	res, err := sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", OpenIn: "right", Downloads: "~/api/bajadas"})
	if err != nil || !res.Changed || res.OpenIn != (SettingValue{"right", "workspace"}) || res.Downloads != (SettingValue{filepath.Join(sf.home, "api", "bajadas"), "workspace"}) {
		t.Fatalf("res %+v, %v", res, err)
	}
	got := sf.local(t)
	if !strings.HasPrefix(got, base) || !strings.Contains(got, "[interaction.workspaces.api-fix]\n") ||
		!strings.Contains(got, "open_in = \"right\"\n") || !strings.Contains(got, "downloads = \"~/api/bajadas\"\n") {
		t.Fatalf("local.toml:\n%s", got)
	}

	res, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", OpenIn: "inherit"})
	if err != nil || res.OpenIn != (SettingValue{"floating", "default"}) {
		t.Fatalf("heredar: %+v, %v", res, err)
	}
	got = sf.local(t)
	if strings.Contains(got, "open_in") || !strings.Contains(got, "downloads = \"~/api/bajadas\"\n") || !strings.HasPrefix(got, base) {
		t.Fatalf("local.toml tras heredar:\n%s", got)
	}
	res, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", Downloads: "inherit"})
	if err != nil || res.Downloads.Origin != "default" {
		t.Fatalf("heredar descargas: %+v, %v", res, err)
	}
	// Heredar lo que ya se hereda no escribe.
	res, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", Downloads: "inherit"})
	if err != nil || res.Changed {
		t.Fatalf("sin cambios: %+v, %v", res, err)
	}
}

func TestWorkspaceSettingsErrores(t *testing.T) {
	sf := newSettingsFixture(t)
	before := sf.local(t)
	_, err := sf.run(WorkspaceSettingsOptions{Workspace: "nada", OpenIn: "tab"})
	requireCode(t, err, "workspace.not_found", CategoryGeneral)
	_, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", OpenIn: "izquierda"})
	requireCode(t, err, "usage.invalid_flag", CategoryUsage)
	_, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", Downloads: "bajadas"})
	requireCode(t, err, "usage.invalid_flag", CategoryUsage)
	if sf.local(t) != before {
		t.Fatal("un error cambió local.toml")
	}
}

func TestWorkspaceSettingsUserDirsIlegible(t *testing.T) {
	// user-dirs.dirs ilegible (una carpeta en su lugar): una carpeta
	// explícita no lo necesita, y heredar el valor por defecto falla antes de
	// escribir.
	sf := newSettingsFixture(t)
	userDirs := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "user-dirs.dirs")
	if err := os.Remove(userDirs); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(userDirs, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", Downloads: "/datos/descarga"})
	if err != nil || !res.Changed || res.Downloads != (SettingValue{"/datos/descarga", "workspace"}) {
		t.Fatalf("carpeta explícita: %+v, %v", res, err)
	}
	before := sf.local(t)
	_, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", Downloads: "inherit"})
	requireCode(t, err, "config.paths_error", CategoryGeneral)
	if sf.local(t) != before {
		t.Fatal("escribió local.toml antes de fallar")
	}
}

func TestWorkspaceSettingsOcupado(t *testing.T) {
	// Otra edición de local.toml en curso: la segunda falla sin escribir.
	sf := newSettingsFixture(t)
	release, err := acquireLocalConfigLock("web", os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	before := sf.local(t)
	_, err = sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", OpenIn: "right"})
	requireCode(t, err, "workspace.busy", CategoryGeneral)
	if sf.local(t) != before {
		t.Fatal("escribió local.toml con el candado tomado")
	}
	release()
	if _, err := sf.run(WorkspaceSettingsOptions{Workspace: "api-fix", OpenIn: "right"}); err != nil {
		t.Fatalf("tras liberar: %v", err)
	}
}
