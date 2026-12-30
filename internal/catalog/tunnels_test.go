package catalog

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func loadTunnels(t *testing.T, text string) ([]Tunnel, error) {
	t.Helper()
	cat, err := portsCatalog(t, map[string]string{"projects/demo/tunnels.toml": text})
	if err != nil {
		return nil, err
	}
	return cat.Projects()[mustParseID(t, "demo")].Tunnels(), nil
}

func TestTunnelsDeclared(t *testing.T) {
	got, err := loadTunnels(t, `
[tunnels.pedidos]
via = "deploy@bastion.example.com"
to = "db.interna:5432"
port = 15432
production = true

[tunnels.panel]
command = ["bash", "scripts/tunel.sh", "-x", "a b"]
port = 18080

[tunnels.v6]
via = "[2001:db8::1]:2222"
to = "[::1]:80"
port = 1080

[tunnels.v6-sin-puerto]
via = "yo@2001:db8::2"
to = "10.0.0.1:80"
port = 1081
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Name().String() != "panel" || got[1].Name().String() != "pedidos" {
		t.Fatalf("túneles = %+v", got)
	}
	panel, pedidos, v6, bare := got[0], got[1], got[2], got[3]
	if _, _, ok := panel.Via(); ok || panel.Port() != 18080 || panel.Production() ||
		!slices.Equal(panel.Command(), []string{"bash", "scripts/tunel.sh", "-x", "a b"}) {
		t.Errorf("panel = %+v", panel)
	}
	via, to, ok := pedidos.Via()
	if !ok || via.User() != "deploy" || via.Host() != "bastion.example.com" || via.Port() != 22 || to.HostPort() != "db.interna:5432" || !pedidos.Production() {
		t.Errorf("pedidos = %+v", pedidos)
	}
	if d := pedidos.Destination(); d != "db.interna:5432 por deploy@bastion.example.com:22" {
		t.Errorf("destino = %q", d)
	}
	if via, to, _ := v6.Via(); via.Host() != "2001:db8::1" || via.Port() != 2222 || via.HostPort() != "[2001:db8::1]:2222" || to.HostPort() != "[::1]:80" {
		t.Errorf("v6 = %+v", v6)
	}
	if via, _, _ := bare.Via(); via.Host() != "2001:db8::2" || via.Port() != 22 || via.User() != "yo" {
		t.Errorf("v6 sin puerto = %+v", bare)
	}
}

func TestTunnelsInvalid(t *testing.T) {
	const ssh = "via = \"b\"\nto = \"h:1\"\n"
	cases := []struct{ name, text, field, want string }{
		{"las dos formas", "[tunnels.pedidos]\nport = 1\nvia = \"b\"\ncommand = [\"x\"]\n", "tunnels.pedidos", "las dos formas"},
		{"ninguna", "[tunnels.pedidos]\nport = 1\n", "tunnels.pedidos", "falta adónde lleva"},
		{"sin to", "[tunnels.a]\nport = 1\nvia = \"b\"\n", "tunnels.a.to", "falta el destino"},
		{"a su propio puerto", "[tunnels.a]\nport = 5432\nto = \"localhost:5432\"\n", "tunnels.a.to", "su propio puerto"},
		{"a su propio puerto, por IP", "[tunnels.a]\nport = 5432\nto = \"[::1]:5432\"\n", "tunnels.a.to", "su propio puerto"},
		{"a su propio puerto, abreviado", "[tunnels.a]\nport = 5432\nto = \"127.1:5432\"\n", "tunnels.a.to", "IPv4 completa"},
		{"a su propio puerto, en un número", "[tunnels.a]\nport = 5432\nto = \"2130706433:5432\"\n", "tunnels.a.to", "IPv4 completa"},
		{"a su propio puerto, con ceros", "[tunnels.a]\nport = 5432\nto = \"127.0.0.01:5432\"\n", "tunnels.a.to", "IPv4 completa"},
		{"a su propio puerto, en hexadecimal", "[tunnels.a]\nport = 5432\nto = \"0x7f000001:5432\"\n", "tunnels.a.to", "IPv4 completa"},
		{"nombre", "[tunnels.Mal_Nombre]\nport = 1\n" + ssh, "tunnels.Mal_Nombre", "nombre de túnel inválido"},
		{"sin puerto", "[tunnels.a]\n" + ssh, "tunnels.a.port", "falta el puerto"},
		{"puerto", "[tunnels.a]\nport = 70000\n" + ssh, "tunnels.a.port", "70000"},
		{"via con guion", "[tunnels.a]\nport = 1\nvia = \"-oProxyCommand=x\"\nto = \"h:1\"\n", "tunnels.a.via", "inválido"},
		{"usuario con guion", "[tunnels.a]\nport = 1\nvia = \"-l@b\"\nto = \"h:1\"\n", "tunnels.a.via", "inválido"},
		{"to con guion", "[tunnels.a]\nport = 1\nvia = \"b\"\nto = \"-h:1\"\n", "tunnels.a.to", "inválido"},
		{"to sin puerto", "[tunnels.a]\nport = 1\nvia = \"b\"\nto = \"h\"\n", "tunnels.a.to", "falta el puerto"},
		{"via con espacio", "[tunnels.a]\nport = 1\nvia = \"b x\"\nto = \"h:1\"\n", "tunnels.a.via", "inválido"},
		{"via con puerto vacío", "[tunnels.a]\nport = 1\nvia = \"b:\"\nto = \"h:1\"\n", "tunnels.a.via", "falta el puerto"},
		{"v6 con zona", "[tunnels.a]\nport = 1\nvia = \"[fe80::1%eth0]\"\nto = \"h:1\"\n", "tunnels.a.via", "IPv6"},
		{"comando vacío", "[tunnels.a]\nport = 1\ncommand = []\n", "tunnels.a.command", "vacío"},
		{"comando con guion", "[tunnels.a]\nport = 1\ncommand = [\"-x\"]\n", "tunnels.a.command", "empezar con -"},
		{"clave desconocida", "[tunnels.a]\nport = 1\nprod = true\n" + ssh, "tunnels.a.prod", ""},
		{"tipo", "[tunnels.a]\nport = \"1\"\n" + ssh, "tunnels.a.port", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadTunnels(t, c.text)
			ve := requireValidationError(t, err)
			found := false
			for _, p := range ve.Problems {
				found = found || p.File == "projects/demo/tunnels.toml" && p.Field == c.field && strings.Contains(p.Message, c.want)
			}
			if !found {
				t.Errorf("problemas = %+v", ve.Problems)
			}
		})
	}
}

// Varios destinos para el mismo puerto, uno de ellos directo.
func TestTunnelsSharePort(t *testing.T) {
	got, err := loadTunnels(t, `
[tunnels.pedidos-local]
to = "postgres:5432"
port = 15432

[tunnels.pedidos-qa]
via = "deploy@bastion"
to = "qa.interna:5432"
port = 15432

[tunnels.otro-puerto]
to = "localhost:5433"
port = 5432
`)
	if err != nil || len(got) != 3 {
		t.Fatalf("túneles = %+v, %v", got, err)
	}
	local, qa := got[1], got[2]
	to, ok := local.Direct()
	if _, _, via := local.Via(); !ok || via || to.Host() != "postgres" || local.Destination() != "postgres:5432" || local.Command() != nil {
		t.Errorf("directo = %+v", local)
	}
	if _, ok := qa.Direct(); ok || qa.Port() != local.Port() {
		t.Errorf("por un bastión = %+v", qa)
	}
}

const tunnelsWithComments = `# Los túneles de demo.

# La de siempre.
[tunnels.pedidos] # producción
# por el bastión
via = "deploy@bastion"
to = "db:5432"
port = 15432

# El panel.
[tunnels."panel"]
command = ["bash", "x y.sh"]
port = 18080 # fijo
`

func TestEditProjectTunnelTOML(t *testing.T) {
	parse := func(name string, s TunnelSpec) *Tunnel {
		t.Helper()
		tun, err := ParseTunnel(name, s)
		if err != nil {
			t.Fatal(err)
		}
		return &tun
	}
	edit := func(existing, name string, tun *Tunnel) string {
		t.Helper()
		out, err := EditProjectTunnelTOML([]byte(existing), mustParseID(t, name), tun)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return string(out)
	}
	local := parse("pedidos-local", TunnelSpec{Port: "15432", To: "postgres:5432"})
	if got, want := edit("", "pedidos-local", local), "[tunnels.pedidos-local]\nport = 15432\nto = \"postgres:5432\"\n"; got != want {
		t.Errorf("en un archivo nuevo = %q", got)
	}
	if got, want := edit(tunnelsWithComments, "pedidos-local", local), tunnelsWithComments+"\n[tunnels.pedidos-local]\nport = 15432\nto = \"postgres:5432\"\n"; got != want {
		t.Errorf("agregado = %s", got)
	}
	// En su lugar: solo pierde los comentarios de su tabla.
	qa := parse("pedidos", TunnelSpec{Port: "15432", Via: "deploy@bastion:2222", To: "qa:5432", Production: true})
	want := strings.Replace(tunnelsWithComments, `[tunnels.pedidos] # producción
# por el bastión
via = "deploy@bastion"
to = "db:5432"
port = 15432
`, `[tunnels.pedidos]
port = 15432
via = "deploy@bastion:2222"
to = "qa:5432"
production = true
`, 1)
	if got := edit(tunnelsWithComments, "pedidos", qa); got != want {
		t.Errorf("cambiado = %s", got)
	}
	command := parse("panel", TunnelSpec{Port: "18080", Command: []string{"sh", "-c", `echo "a\b"`}})
	got := edit(tunnelsWithComments, "panel", command)
	if !strings.HasSuffix(got, "# El panel.\n[tunnels.panel]\nport = 18080\ncommand = [\"sh\", \"-c\", \"echo \\\"a\\\\b\\\"\"]\n") {
		t.Errorf("comando = %s", got)
	}
	if got := edit(tunnelsWithComments, "pedidos", nil); got != "# Los túneles de demo.\n\n# La de siempre.\n\n# El panel.\n[tunnels.\"panel\"]\ncommand = [\"bash\", \"x y.sh\"]\nport = 18080 # fijo\n" {
		t.Errorf("borrado = %s", got)
	}
	if got := edit("[tunnels.pedidos]\r\nport = 1\r\nto = \"h:1\"\r\n", "pedidos-local", local); strings.Count(got, "\r\n") != strings.Count(got, "\n") {
		t.Errorf("fin de línea = %q", got)
	}
	// Escrito de otra forma: no se toca.
	for _, text := range []string{"tunnels.pedidos = { port = 1, to = \"h:1\" }\n", "[tunnels]\npedidos = { port = 1, to = \"h:1\" }\n"} {
		for _, tun := range []*Tunnel{qa, nil} {
			if out, err := EditProjectTunnelTOML([]byte(text), mustParseID(t, "pedidos"), tun); !errors.Is(err, ErrEntityEditUnsupported) {
				t.Errorf("%q = %q, %v", text, out, err)
			}
		}
	}
	// Lo que se lee para editar se vuelve a escribir igual.
	for _, tun := range []*Tunnel{local, qa, command} {
		again := parse(tun.Name().String(), tun.Spec())
		if again.Destination() != tun.Destination() || again.Port() != tun.Port() || again.Production() != tun.Production() {
			t.Errorf("ida y vuelta de %s = %+v", tun.Name(), again)
		}
	}
	if s := parse("a", TunnelSpec{Port: "1", Via: "yo@[2001:db8::1]", To: "h:1"}).Spec(); s.Via != "yo@[2001:db8::1]" {
		t.Errorf("via sin puerto = %q", s.Via)
	}
}

func TestParseTunnelFields(t *testing.T) {
	cases := []struct {
		name, field string
		spec        TunnelSpec
	}{
		{"Mal", "name", TunnelSpec{Port: "1", To: "h:1"}},
		{"a", "port", TunnelSpec{To: "h:1"}},
		{"a", "port", TunnelSpec{Port: "70000", To: "h:1"}},
		{"a", "port", TunnelSpec{Port: "x", To: "h:1"}},
		{"a", "to", TunnelSpec{Port: "1", To: "h"}},
		{"a", "to", TunnelSpec{Port: "1", Via: "b"}},
		{"a", "via", TunnelSpec{Port: "1", Via: "b x", To: "h:1"}},
		{"a", "command", TunnelSpec{Port: "1", Command: []string{"-x"}}},
		{"a", "", TunnelSpec{Port: "1", To: "h:1", Command: []string{"x"}}},
		{"a", "", TunnelSpec{Port: "1"}},
	}
	for _, c := range cases {
		_, err := ParseTunnel(c.name, c.spec)
		var fe *TunnelFieldError
		if !errors.As(err, &fe) || fe.Field != c.field {
			t.Errorf("%s %+v = %v", c.name, c.spec, err)
		}
	}
}
