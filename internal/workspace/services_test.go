package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yohanyflores/yoby/internal/catalog"
	"github.com/yohanyflores/yoby/internal/plan"
)

func mustID(t *testing.T, s string) catalog.ID {
	t.Helper()
	id, err := catalog.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func requireServicesError(t *testing.T, err, kind error, wants ...string) {
	t.Helper()
	var se *ServicesError
	if !errors.As(err, &se) || !errors.Is(err, kind) {
		t.Fatalf("error = %v, se esperaba %v", err, kind)
	}
	for _, want := range wants {
		if !strings.Contains(se.Error(), want) {
			t.Errorf("el error no nombra %q:\n%s", want, se.Error())
		}
	}
}

func svcYAML(lines string) string {
	return "services:\n  postgres:\n    image: postgres:17\n" + lines
}

// Cada clave de la tabla del ADR-0049 y una desconocida.
func TestCheckServicesFragmentKeys(t *testing.T) {
	kept := map[string]string{
		"platform": "linux/amd64", "command": "[a, b]", "entrypoint": "x", "environment": "{A: b}",
		"healthcheck": "{test: x, interval: 5s}", "depends_on": "{}", "user": "\"999\"", "working_dir": "/x", "init": "true",
		"tmpfs": "/run", "shm_size": "64m", "ulimits": "{nofile: 5}", "mem_limit": "1g", "cpus": "0.5",
		"deploy": "{resources: {limits: {cpus: \"1\", memory: 1g, pids: 5}}}", "stop_signal": "SIGINT",
		"stop_grace_period": "1m", "volumes": "[\"pg:/data\"]", "configs": "[init]", "x-yoby": "{start: manual}",
	}
	for key, value := range kept {
		got, err := CheckServicesFragment([]byte(svcYAML("    "+key+": "+value+"\n")), catalog.ID{})
		if err != nil || len(got.Notices) != 0 || got.Empty {
			t.Errorf("%s = %+v, %v", key, got, err)
		}
	}
	for key, value := range map[string]string{
		"networks": "[interna]", "ports": "[\"5432:5432\"]", "expose": "[\"1\"]", "container_name": "x", "hostname": "x",
		"restart": "always", "labels": "{a: b}", "logging": "{driver: none}", "pull_policy": "always",
	} {
		got, err := CheckServicesFragment([]byte(svcYAML("    "+key+": "+value+"\n")), catalog.ID{})
		if err != nil || len(got.Notices) != 1 || got.Notices[0].Service != "postgres" || !slices.Equal(got.Notices[0].Keys, []string{key}) {
			t.Errorf("%s = %+v, %v", key, got.Notices, err)
		}
		if strings.Contains(string(got.Compose), "networks") {
			t.Errorf("las redes siguen: %s", got.Compose)
		}
	}
	for _, key := range []string{"build", "bind", "privileged", "network_mode", "pid", "ipc", "devices", "cap_add", "security_opt", "env_file",
		"extends", "secrets", "profiles", "extra_hosts", "inventada", "x-otra", "volumes_from", "develop", "links"} {
		_, err := CheckServicesFragment([]byte(svcYAML("    "+key+": x\n")), catalog.ID{})
		requireServicesError(t, err, ErrServicesUnsupported, "postgres", key)
	}
	for _, key := range []string{"include", "secrets", "x-base", "inventada"} {
		_, err := CheckServicesFragment([]byte(key+": [a]\n"+svcYAML("")), catalog.ID{})
		requireServicesError(t, err, ErrServicesUnsupported, key)
	}
	got, err := CheckServicesFragment([]byte("name: x\nversion: \"3\"\nnetworks: {interna: {external: true}}\n"+svcYAML("    networks: [interna]\n    container_name: pg\n")), catalog.ID{})
	if err != nil || len(got.Notices) != 2 || got.Notices[0].Service != "" || !slices.Equal(got.Notices[0].Keys, []string{"name", "version", "networks"}) {
		t.Errorf("avisos = %+v, %v", got.Notices, err)
	}
	if text := got.Notices[1].String(); !strings.Contains(text, "postgres") || !strings.Contains(text, "networks, container_name") {
		t.Errorf("aviso = %q", text)
	}
}

func TestCheckServicesFragmentUnsupported(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "comun.yaml")
	if err := os.WriteFile(other, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, yaml string
		wants      []string
	}{
		{"carpeta", svcYAML("    volumes: [\"./init:/docker-entrypoint-initdb.d:ro\"]\n"), []string{"postgres", "./init", "configs"}},
		{"carpeta larga", svcYAML("    volumes: [{type: bind, source: /srv/pg, target: /x}]\n"), []string{"postgres", "/srv/pg"}},
		{"home", svcYAML("    volumes: [\"~/pg:/x\"]\n"), []string{"~/pg"}},
		{"sin nombre", svcYAML("    volumes: [/data]\n"), []string{"postgres", "/data", "le falta un nombre"}},
		{"sin nombre, larga", svcYAML("    volumes: [{type: volume, target: /data}]\n"), []string{"/data", "le falta un nombre"}},
		{"tmpfs", svcYAML("    volumes: [{type: tmpfs, target: /data}]\n"), []string{"tmpfs"}},
		{"opción", svcYAML("    volumes: [{type: volume, source: pg, target: /data, volume: {nocopy: true}}]\n"), []string{"volume"}},
		{"driver_opts", svcYAML("") + "volumes:\n  pg:\n    driver_opts: {type: none, device: /srv/pg, o: bind}\n", []string{"pg", "driver_opts"}},
		{"name", svcYAML("") + "volumes: {pg: {name: otro}}\n", []string{"pg", "name"}},
		{"external", svcYAML("") + "volumes: {pg: {external: true}}\n", []string{"pg", "external"}},
		{"config de archivo", svcYAML("") + "configs: {init: {file: ./init.sql}}\n", []string{"init", "file", "content"}},
		{"config vacío", svcYAML("") + "configs: {init: }\n", []string{"init", "content"}},
		{"include", "include: [" + other + "]\n" + svcYAML(""), []string{"include"}},
		{"extends", svcYAML("    extends: {file: " + other + ", service: x}\n"), []string{"postgres", "extends"}},
		{"variable sin valor, lista", svcYAML("    environment: [HTTP_PROXY]\n"), []string{"postgres", "HTTP_PROXY"}},
		{"variable sin valor, mapa", svcYAML("    environment: {HTTP_PROXY: }\n"), []string{"postgres", "HTTP_PROXY"}},
		{"otra variable", svcYAML("    environment: {U: \"${DB_USER}\"}\n"), []string{"DB_USER"}},
		{"otra variable sin llaves", svcYAML("    environment: {U: $DB_USER}\n"), []string{"$DB_USER"}},
		{"contraseña sin llaves", svcYAML("    environment: {U: $YOBY_PASSWORD}\n"), []string{"$YOBY_PASSWORD"}},
		{"contraseña con otra forma", svcYAML("    environment: {U: \"${YOBY_PASSWORD:-x}\"}\n"), []string{"${YOBY_PASSWORD:-x}"}},
		{"deploy", svcYAML("    deploy: {replicas: 2}\n"), []string{"deploy.replicas"}},
		{"reservas", svcYAML("    deploy: {resources: {reservations: {devices: [{capabilities: [gpu]}]}}}\n"), []string{"deploy.resources.reservations"}},
		{"condición", svcYAML("    depends_on: {x: {condition: service_completed_successfully}}\n"), []string{"service_completed_successfully"}},
		{"required", svcYAML("    depends_on: {x: {condition: service_started, required: false}}\n"), []string{"depends_on.x.required"}},
		{"start", svcYAML("    x-yoby: {start: nunca}\n"), []string{"nunca"}},
		{"x-yoby", svcYAML("    x-yoby: {inicio: auto}\n"), []string{"x-yoby.inicio"}},
		{"mezcla", "services:\n  a: &a\n    image: x\n    privileged: true\n  b:\n    <<: *a\n", []string{"b: privileged"}},
		{"puerto", "services: {\"5432\": {image: x}}\n", []string{"5432"}},
		{"mayúsculas", "services: {Base: {image: x}}\n", []string{"Base"}},
		{"guion bajo", "services: {mi_pg: {image: x}}\n", []string{"mi_pg"}},
		{"workspace", "services: {workspace: {image: x}}\n", []string{"workspace"}},
		{"localhost", "services: {localhost: {image: x}}\n", []string{"localhost"}},
		{"el id", "services: {api-fix: {image: x}}\n", []string{"api-fix"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := CheckServicesFragment([]byte(c.yaml), mustID(t, "api-fix"))
			requireServicesError(t, err, ErrServicesUnsupported, c.wants...)
		})
	}
}

// La contraseña no puede ir en los campos de un config que no la reemplazan.
func TestParseServicesConfigOwnerPassword(t *testing.T) {
	for _, field := range []string{"target", "uid", "gid"} {
		checked, err := CheckServicesFragment([]byte("services:\n  a:\n    image: x\n    configs: [{source: c, "+field+": \"${YOBY_PASSWORD}\"}]\nconfigs: {c: {content: x}}\n"), catalog.ID{})
		if err != nil {
			requireServicesError(t, err, ErrServicesUnsupported, "YOBY_PASSWORD")
			continue
		}
		_, err = ParseServices(checked, []byte(`{"services":{"a":{"image":"x","configs":[{"source":"c","`+field+`":"${YOBY_PASSWORD}"}]}},"configs":{"c":{"content":"x"}}}`))
		requireServicesError(t, err, ErrServicesUnsupported, "a", "configs")
	}
}

func TestCheckServicesFragmentInvalid(t *testing.T) {
	for name, text := range map[string]string{
		"no es YAML":        "services: [\n",
		"dos documentos":    svcYAML("") + "---\nservices: {}\n",
		"segundo ilegible":  svcYAML("") + "---\n[\n",
		"no es un mapa":     "- a\n",
		"services es lista": "services: [a]\n",
	} {
		_, err := CheckServicesFragment([]byte(text), catalog.ID{})
		if !errors.Is(err, ErrServicesInvalid) {
			t.Errorf("%s = %v", name, err)
		}
	}
	for _, text := range []string{"", "# nada\n", "services: {}\n", "services:\n"} {
		if got, err := CheckServicesFragment([]byte(text), catalog.ID{}); err != nil || !got.Empty {
			t.Errorf("%q = %+v, %v", text, got, err)
		}
	}
	// Una bomba de alias termina enseguida.
	bomb := "services:\n  a: &a {image: x}\n"
	for i := range 40 {
		bomb += "  b" + strings.Repeat("b", i) + ": &b" + strings.Repeat("b", i) + "\n    <<: [" + strings.Repeat("*a, ", 200) + "*a]\n"
	}
	if _, err := CheckServicesFragment([]byte(bomb), catalog.ID{}); err != nil && !errors.Is(err, ErrServicesUnsupported) {
		t.Errorf("bomba = %v", err)
	}
}

func TestScanVariables(t *testing.T) {
	var got []string
	out := scanVariables(`a $$X ${YOBY_PASSWORD} $U ${A:-${B}} $1 fin$`, func(raw, name string) string {
		got = append(got, raw+"="+name)
		return "<>"
	})
	if want := []string{"${YOBY_PASSWORD}=YOBY_PASSWORD", "$U=U", "${A:-${B}}=A"}; !slices.Equal(got, want) {
		t.Errorf("variables = %q", got)
	}
	if out != `a $$X <> <> <> $1 fin$` {
		t.Errorf("salida = %q", out)
	}
}

// composeOld es la forma de compose 2.24, que normaliza y quita las claves x-*;
// composeNew, la del 5.
const (
	composeOld = `{"configs":{"init":{"name":"yoby-fragment_init","content":"select '$$x' ${YOBY_PASSWORD};"}},
"services":{
 "api-mock":{"image":"mock","depends_on":{"postgres":{"condition":"service_healthy","required":true}},"command":null,"entrypoint":null},
 "postgres":{"image":"postgres:17","deploy":{"resources":{"limits":{"cpus":"0.5"}},"placement":{}},
  "environment":{"POSTGRES_PASSWORD":"${YOBY_PASSWORD}","D":"a$$b"},
  "configs":[{"source":"init","target":"/init/1.sql","mode":292}],
  "ports":[{"mode":"ingress","target":5432,"published":"1","protocol":"tcp"},{"target":53,"protocol":"udp"}],
  "expose":["9999","7000-7002","8","9/udp"],
  "restart":"always","networks":{"default":null},"labels":{"a":"b"},
  "volumes":[{"type":"volume","source":"pg","target":"/data","read_only":true,"volume":{}}]}},
"volumes":{"pg":{"name":"yoby-fragment_pg"}}}`
	composeNew = `{"services":{"postgres":{"image":"postgres:17","expose":[8],"depends_on":{},"x-yoby":{"start":"manual"}}}}`
)

func TestParseServices(t *testing.T) {
	set, err := ParseServices(CheckedFragment{manual: map[string]bool{"postgres": true}}, []byte(composeOld))
	if err != nil {
		t.Fatal(err)
	}
	list := set.List()
	if len(list) != 2 || list[0].Name() != "postgres" || list[1].Name() != "api-mock" {
		t.Fatalf("orden = %+v", list)
	}
	pg := list[0]
	if !pg.Manual() || !slices.Equal(pg.Ports(), []uint16{8, 5432, 7000, 7001, 7002, 9999}) || !slices.Equal(pg.Volumes(), []string{"pg"}) {
		t.Errorf("postgres = %+v", pg)
	}
	for _, key := range []string{"restart", "networks", "labels", "ports", "expose"} {
		if _, ok := pg.config[key]; ok {
			t.Errorf("%s sigue en la configuración", key)
		}
	}
	if deps := list[1].DependsOn(); len(deps) != 1 || deps[0] != (ServiceDependency{"postgres", true}) {
		t.Errorf("dependencias = %+v", deps)
	}
	if !slices.Equal(set.AutoStart(), []string{"api-mock"}) {
		t.Errorf("arrancan solos = %v", set.AutoStart())
	}
	// El que depende arrastra al que es a pedido.
	if order := set.StartOrder([]string{"api-mock"}); len(order) != 2 || order[0].Name() != "postgres" {
		t.Errorf("orden de encendido = %+v", order)
	}
	set, err = ParseServices(CheckedFragment{}, []byte(composeNew))
	if err != nil || !slices.Equal(set.List()[0].Ports(), []uint16{8}) {
		t.Errorf("compose 5 = %+v, %v", set, err)
	}
}

func TestParseServicesErrors(t *testing.T) {
	for name, c := range map[string]struct {
		json string
		kind error
		want string
	}{
		"dependencia que no existe": {`{"services":{"postgres":{"image":"x","depends_on":{"cache":{"condition":"service_started"}}}}}`, ErrServicesInvalid, "cache"},
		"ciclo":                     {`{"services":{"a":{"image":"x","depends_on":{"b":{}}},"b":{"image":"x","depends_on":{"a":{}}}}}`, ErrServicesInvalid, "depende de sí mismo"},
		"sin imagen":                {`{"services":{"a":{}}}`, ErrServicesUnsupported, "a: le falta image"},
		"contraseña en la imagen":   {`{"services":{"a":{"image":"x:${YOBY_PASSWORD}"}}}`, ErrServicesUnsupported, "image"},
		"contraseña en el usuario":  {`{"services":{"a":{"image":"x","user":"${YOBY_PASSWORD}"}}}`, ErrServicesUnsupported, "user"},
		"carpeta que apareció":      {`{"services":{"a":{"image":"x","volumes":[{"type":"bind","source":"/a","target":"/b"}]}}}`, ErrServicesUnsupported, "/b"},
		"config sin declarar":       {`{"services":{"a":{"image":"x","configs":[{"source":"init"}]}}}`, ErrServicesUnsupported, "init"},
		"ilegible":                  {`{`, ErrServicesInvalid, "ilegible"},
	} {
		_, err := ParseServices(CheckedFragment{}, []byte(c.json))
		t.Run(name, func(t *testing.T) { requireServicesError(t, err, c.kind, c.want) })
	}
}

func TestRenderServices(t *testing.T) {
	set, err := ParseServices(CheckedFragment{}, []byte(composeOld))
	if err != nil {
		t.Fatal(err)
	}
	secret := ServicesSecret{ID: "0123456789abcdef", Password: "Secreto1234567890"}
	render := func(project string, owners map[string]string) map[string]any {
		data, err := RenderServices(set, ServicesRender{Project: project, RootHash: "raiz", Secret: secret, VolumeOwners: owners})
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	a, b := render("yoby-1000-api-fix", nil), render("yoby-1000-api-main", map[string]string{"yoby-1000-api-main_pg": "viejo"})
	pg := a["services"].(map[string]any)["postgres"].(map[string]any)
	labels := pg["labels"].(map[string]any)
	if labels[LabelService] != "postgres" || labels[LabelServiceRoot] != "raiz" || labels[LabelServicePassword] != secret.ID ||
		labels[LabelServiceConfig] != set.list[0].ConfigHash() || labels[LabelWorkspace] != nil || pg["restart"] != "no" {
		t.Errorf("postgres = %+v", pg)
	}
	env := pg["environment"].(map[string]any)
	if env["POSTGRES_PASSWORD"] != secret.Password || env["D"] != "a$$b" {
		t.Errorf("entorno = %+v", env)
	}
	if c := a["configs"].(map[string]any)["init"].(map[string]any)["content"]; c != "select '$$x' "+secret.Password+";" {
		t.Errorf("config = %q", c)
	}
	for _, key := range []string{"networks", "ports", "expose", "depends_on", "container_name"} {
		if pg[key] != nil {
			t.Errorf("%s = %v", key, pg[key])
		}
	}
	va := a["volumes"].(map[string]any)["pg"].(map[string]any)
	vb := b["volumes"].(map[string]any)["pg"].(map[string]any)
	if va["name"] != "yoby-1000-api-fix_pg" || vb["name"] != "yoby-1000-api-main_pg" {
		t.Errorf("volúmenes = %v, %v", va, vb)
	}
	if va["labels"].(map[string]any)[LabelService] != "postgres" || vb["labels"].(map[string]any)[LabelService] != "viejo" ||
		va["labels"].(map[string]any)[LabelServicePassword] != secret.ID {
		t.Errorf("etiquetas = %v, %v", va, vb)
	}
}

// El hash no cambia con la contraseña ni con cuándo arranca; sí con la imagen
// y con el texto de un config.
func TestServiceConfigHash(t *testing.T) {
	hash := func(text string, manual bool) string {
		set, err := ParseServices(CheckedFragment{manual: map[string]bool{"postgres": manual}}, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		svc, _ := set.Get("postgres")
		return svc.ConfigHash()
	}
	base := hash(composeOld, false)
	if hash(composeOld, true) != base {
		t.Error("x-yoby cambió el hash")
	}
	if hash(strings.Replace(composeOld, "postgres:17", "postgres:18", 1), false) == base ||
		hash(strings.Replace(composeOld, "select", "SELECT", 1), false) == base {
		t.Error("la configuración no cambió el hash")
	}
}

func TestServicesSecret(t *testing.T) {
	a, b := NewServicesSecret(), NewServicesSecret()
	if a == b || a.ID == b.ID {
		t.Fatal("dos contraseñas iguales")
	}
	if n := len(a.Password); n > 30 || n < 20 {
		t.Errorf("la contraseña tiene %d caracteres: Oracle admite hasta 30", n)
	}
	data, _ := json.Marshal(a)
	got, err := ParseServicesSecret(data)
	if err != nil || got != a {
		t.Fatalf("ParseServicesSecret = %v, %v", got, err)
	}
	for _, bad := range []string{"", "{", `{"id":"0123456789abcdef","password":"1abcdefghijklmnop"}`, `{"id":"x","password":"` + a.Password + `"}`,
		`{"id":"0123456789abcdef","password":"` + a.Password + `$"}`} {
		if _, err := ParseServicesSecret([]byte(bad)); err == nil || strings.Contains(err.Error(), a.Password) {
			t.Errorf("%q = %v", bad, err)
		}
	}
	if s := a.Hide("x " + a.Password + " y"); s != "x ••• y" {
		t.Errorf("Hide = %q", s)
	}
	if (ServicesSecret{}).Hide("abc") != "abc" {
		t.Error("sin contraseña no oculta nada")
	}

	ws := mustID(t, "api-fix")
	for _, created := range []bool{true, false} {
		p := PlanServicesSecret("/r", ws, a, created)
		p.Add(PlanServicesFile("/r", ws, []byte(a.Password)).Steps...)
		var printed strings.Builder
		writes := 0
		for _, s := range p.Steps {
			printed.WriteString(s.Describe())
			if w, ok := s.(plan.AnchoredWriteStep); ok {
				writes++
				if w.Perm != 0o600 {
					t.Errorf("%s con %o", s.Describe(), w.Perm)
				}
			}
		}
		if want := map[bool]int{true: 3, false: 2}[created]; writes != want {
			t.Errorf("created=%v escribe %d archivos", created, writes)
		}
		if strings.Contains(printed.String(), a.Password) {
			t.Error("la contraseña está en el plan impreso")
		}
	}
}
