package workspace

import (
	"encoding/json"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"
)

// El YAML que se muestra dice lo mismo que el JSON que usa compose, también
// con textos que parecen números, booleanos o comentarios.
func TestComposeYAML(t *testing.T) {
	src := `{"services":{"db":{"image":"postgres:17","environment":{"UID":"1000","SI":"yes","NO":"false","NADA":"","RARO":"a: b # c","PESO":"$${X}","HTML":"\u003c\u0026\u003e","LARGO":"uno\ndos\n"},` +
		`"init":true,"command":["-c","fsync=off"],"tmpfs":[],"ulimits":{"memlock":3221225472}}},"volumes":{"pg":{}}}`
	out, err := ComposeYAML([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal([]byte(src), &want); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("el YAML dice otra cosa:\n%s", out)
	}
	if first := "services:\n  db:\n    image: postgres:17\n    environment:\n      UID: \"1000\"\n"; len(out) < len(first) || out[:len(first)] != first {
		t.Errorf("empieza con:\n%s", out)
	}
	if _, err := ComposeYAML([]byte("{")); err == nil {
		t.Error("acepta un JSON cortado")
	}
}
