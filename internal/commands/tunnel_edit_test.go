package commands

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/sys/local"
)

const commentedTunnels = `# Túneles de api.

# La de siempre.
[tunnels.pedidos]
via = "deploy@bastion"
to = "db.interna:5432" # en la red privada
port = 15432

[tunnels.panel] # el panel
command = ["bash", "scripts/tunel.sh"]
port = 18080
`

// tunnelCatalog es un catálogo con el proyecto api y sus túneles.
func tunnelCatalog(t *testing.T, tunnels string) (dir string, save func(ProjectTunnelOptions) (ProjectTunnelResult, error)) {
	t.Helper()
	files := map[string]string{}
	if tunnels != "" {
		files["projects/api/tunnels.toml"] = tunnels
	}
	dir, _ = miseEditFixture(t, files)
	return dir, func(opts ProjectTunnelOptions) (ProjectTunnelResult, error) {
		opts.Project = "api"
		return projectTunnelAt(context.Background(), dir, opts, local.NewExecutor())
	}
}

func readTunnels(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "projects/api/tunnels.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// «Guardar un túnel sin editor».
func TestProjectTunnel(t *testing.T) {
	dir, save := tunnelCatalog(t, commentedTunnels)
	res, err := save(ProjectTunnelOptions{Name: "pedidos-local", Port: strp("15432"), To: strp("postgres:5432")})
	if err != nil || !res.Changed || res.Tunnel.Destination != "postgres:5432" || !strings.Contains(res.Text(), "127.0.0.1:15432 a postgres:5432") {
		t.Fatalf("crear = %+v, %v", res, err)
	}
	created := commentedTunnels + "\n[tunnels.pedidos-local]\nport = 15432\nto = \"postgres:5432\"\n"
	if got := readTunnels(t, dir); got != created {
		t.Fatalf("archivo:\n%s", got)
	}
	if got := runGit(t, dir, "show", "--pretty=format:%s", "--name-only", "HEAD"); got != "feat(catalog): guardar el túnel pedidos-local de api\nprojects/api/tunnels.toml" {
		t.Errorf("commit = %q", got)
	}
	// Lo mismo otra vez: ni commit ni cambios, y los comentarios de su tabla se
	// quedan.
	head := runGit(t, dir, "rev-parse", "HEAD")
	if res, err := save(ProjectTunnelOptions{Name: "pedidos", Port: strp("15432"), Production: new(bool)}); err != nil || res.Changed || !strings.Contains(res.Text(), "Ya estaba así") {
		t.Fatalf("sin cambios = %+v, %v", res, err)
	}
	if runGit(t, dir, "rev-parse", "HEAD") != head || readTunnels(t, dir) != created {
		t.Error("cambió sin cambios")
	}
	// Solo lo que se indica: el bastión y el destino siguen.
	yes := true
	res, err = save(ProjectTunnelOptions{Name: "pedidos", Production: &yes})
	if err != nil || !res.Tunnel.Production || res.Tunnel.Via != "deploy@bastion" || res.Tunnel.To != "db.interna:5432" {
		t.Fatalf("producción = %+v, %v", res, err)
	}
	if got := readTunnels(t, dir); !strings.Contains(got, "# La de siempre.\n[tunnels.pedidos]\nport = 15432\nvia = \"deploy@bastion\"\nto = \"db.interna:5432\"\nproduction = true\n\n[tunnels.panel] # el panel\n") {
		t.Errorf("archivo:\n%s", got)
	}
	// Sin bastión, directo; y de un destino a un comando y al revés.
	if res, err := save(ProjectTunnelOptions{Name: "pedidos", Via: strp("")}); err != nil || res.Tunnel.Destination != "db.interna:5432" {
		t.Fatalf("sin bastión = %+v, %v", res, err)
	}
	if res, err := save(ProjectTunnelOptions{Name: "pedidos", Command: []string{"sh", "-c", "a b"}}); err != nil || res.Tunnel.To != "" || res.Tunnel.CommandLine != "sh -c 'a b'" || !res.Tunnel.Production {
		t.Fatalf("a un comando = %+v, %v", res, err)
	}
	if res, err := save(ProjectTunnelOptions{Name: "pedidos", To: strp("h:1")}); err != nil || res.Tunnel.Command != nil || res.Tunnel.To != "h:1" {
		t.Fatalf("a un destino = %+v, %v", res, err)
	}
	// «Borrar».
	res, err = save(ProjectTunnelOptions{Name: "pedidos", Delete: true})
	if err != nil || !res.Changed || res.Tunnel != nil || !strings.Contains(res.Text(), "sigue así hasta que lo cierres") {
		t.Fatalf("borrar = %+v, %v", res, err)
	}
	if got := readTunnels(t, dir); strings.Contains(got, "[tunnels.pedidos]") || !strings.Contains(got, "[tunnels.panel] # el panel") {
		t.Errorf("archivo:\n%s", got)
	}
}

// En un proyecto sin tunnels.toml se crea.
func TestProjectTunnelFirst(t *testing.T) {
	dir, save := tunnelCatalog(t, "")
	if _, err := save(ProjectTunnelOptions{Name: "panel", Port: strp("18080"), CommandLine: strp(`bash "mis scripts/tunel.sh" -x`), Create: true}); err != nil {
		t.Fatal(err)
	}
	if got := readTunnels(t, dir); got != "[tunnels.panel]\nport = 18080\ncommand = [\"bash\", \"mis scripts/tunel.sh\", \"-x\"]\n" {
		t.Errorf("archivo = %q", got)
	}
	if got := runGit(t, dir, "status", "--porcelain"); got != "" {
		t.Errorf("sin registrar: %s", got)
	}
}

func TestProjectTunnelErrors(t *testing.T) {
	inline := "tunnels.raro = { port = 1, to = \"h:1\" }\n"
	dir, save := tunnelCatalog(t, inline+commentedTunnels)
	head := runGit(t, dir, "rev-parse", "HEAD")
	cases := []struct {
		name, code, field string
		opts              ProjectTunnelOptions
	}{
		{"puerto", "tunnel.invalid", "port", ProjectTunnelOptions{Name: "a", Port: strp("70000"), To: strp("h:1")}},
		{"sin puerto", "tunnel.invalid", "port", ProjectTunnelOptions{Name: "a", To: strp("h:1")}},
		{"puerto borrado", "tunnel.invalid", "port", ProjectTunnelOptions{Name: "pedidos", Port: strp("")}},
		{"destino", "tunnel.invalid", "to", ProjectTunnelOptions{Name: "a", Port: strp("1"), To: strp("h")}},
		{"a sí mismo", "tunnel.invalid", "to", ProjectTunnelOptions{Name: "a", Port: strp("80"), To: strp("127.0.0.1:80")}},
		{"bastión", "tunnel.invalid", "via", ProjectTunnelOptions{Name: "a", Port: strp("1"), To: strp("h:1"), Via: strp("-x")}},
		{"comando", "tunnel.invalid", "command", ProjectTunnelOptions{Name: "a", Port: strp("1"), Command: []string{}}},
		{"línea sin cerrar", "tunnel.invalid", "command", ProjectTunnelOptions{Name: "a", Port: strp("1"), CommandLine: strp(`sh "x`)}},
		{"nombre", "tunnel.invalid", "name", ProjectTunnelOptions{Name: "Mal", Port: strp("1"), To: strp("h:1")}},
		{"ya existe", "tunnel.invalid", "name", ProjectTunnelOptions{Name: "panel", Port: strp("1"), To: strp("h:1"), Create: true}},
		{"en una línea", "tunnels.edit_unsupported", "", ProjectTunnelOptions{Name: "raro", Port: strp("2")}},
		{"borrar uno que no está", "tunnel.not_found", "", ProjectTunnelOptions{Name: "nada", Delete: true}},
		{"borrar con datos", "cli.usage", "", ProjectTunnelOptions{Name: "panel", Delete: true, Port: strp("1")}},
		{"nada", "cli.usage", "", ProjectTunnelOptions{Name: "panel"}},
	}
	for _, c := range cases {
		_, err := save(c.opts)
		e, ok := AsError(err)
		if !ok || e.Code != c.code {
			t.Errorf("%s = %v", c.name, err)
			continue
		}
		if c.field != "" {
			d, _ := e.Details.(map[string]string)
			if d["field"] != c.field || d["reason"] == "" || !strings.HasPrefix(e.Message, c.field+": ") {
				t.Errorf("%s: %q, %+v", c.name, e.Message, e.Details)
			}
		}
	}
	if _, err := projectTunnelAt(context.Background(), dir, ProjectTunnelOptions{Project: "nada", Name: "a", Delete: true}, local.NewExecutor()); !isCode(err, "project.not_found") {
		t.Errorf("sin proyecto = %v", err)
	}
	if readTunnels(t, dir) != inline+commentedTunnels || runGit(t, dir, "rev-parse", "HEAD") != head {
		t.Error("un error cambió el catálogo")
	}
}

func TestCommandLine(t *testing.T) {
	for line, want := range map[string][]string{
		``:                             {},
		`  bash  scripts/tunel.sh `:    {"bash", "scripts/tunel.sh"},
		`sh -c 'a "b" $HOME \n'`:       {"sh", "-c", `a "b" $HOME \n`},
		`a "b \"c\" \\ \d" e\ f "" ''`: {"a", `b "c" \ \d`, "e f", "", ""},
		`x'y'"z"`:                      {"xyz"},
	} {
		got, err := splitCommandLine(line)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s = %q, %v", line, got, err)
		}
		if again, err := splitCommandLine(catalog.JoinCommandLine(got)); err != nil || !slices.Equal(again, got) {
			t.Errorf("ida y vuelta de %s = %q, %v", line, again, err)
		}
	}
	for _, line := range []string{`a "b`, `a 'b`, `a \`} {
		if got, err := splitCommandLine(line); err == nil {
			t.Errorf("%s = %q", line, got)
		}
	}
	raro := []string{`it's "x" \`, "a\nb", "$(x)"}
	if got, err := splitCommandLine(catalog.JoinCommandLine(raro)); err != nil || !slices.Equal(got, raro) {
		t.Errorf("raro = %q, %v", got, err)
	}
}

// Por puerto, para que los que lo comparten queden juntos.
func TestProjectTunnels(t *testing.T) {
	dir, _ := tunnelCatalog(t, commentedTunnels)
	res, err := projectTunnelsAt(dir, "api")
	if err != nil || len(res.Tunnels) != 2 || res.Tunnels[0].Via != "deploy@bastion" || res.Tunnels[1].CommandLine != "bash scripts/tunel.sh" || len(res.Services) != 0 {
		t.Fatalf("túneles = %+v, %v", res, err)
	}
	writeFixture(t, filepath.Join(dir, "projects/api/services.yaml"), postgresFragment, 0o644)
	if res, err := projectTunnelsAt(dir, "api"); err != nil || !slices.Equal(res.Services, []string{"postgres"}) {
		t.Errorf("servicios = %+v, %v", res, err)
	}
	if _, err := projectTunnelsAt(dir, "nada"); !isCode(err, "project.not_found") {
		t.Errorf("sin proyecto = %v", err)
	}
}
