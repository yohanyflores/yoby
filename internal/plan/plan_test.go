package plan

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestPlanRoundTripJSON(t *testing.T) {
	var original Plan
	original.Add(
		MkdirStep{Path: "/tmp/cat/profile", Perm: 0o755},
		WriteFileStep{Path: "/tmp/cat/yoby.toml", Content: "format = 1\n", Perm: 0o644},
		WriteFileStep{Path: "/tmp/cat/profile/.gitkeep", Content: "", Perm: 0o644},
		GitInitStep{Dir: "/tmp/cat"},
		GitCloneStep{URL: "https://example.com/catalog.git", Dir: "/tmp/clone"},
		GitCommitStep{
			Dir:     "/tmp/cat",
			Files:   []string{"yoby.toml", "profile/.gitkeep"},
			Message: "chore: inicializar catálogo",
		},
	)

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("json.Marshal(Plan) falló: %v", err)
	}

	var decoded Plan
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(Plan) falló: %v", err)
	}

	if !reflect.DeepEqual(decoded, original) {
		t.Fatalf("Plan tras round-trip difiere:\nobtuvo:   %#v\nesperaba: %#v", decoded, original)
	}
}

func TestStepRoundTripJSON(t *testing.T) {
	steps := []Step{
		MkdirStep{Path: "/a/b", Perm: 0o750},
		WriteFileStep{Path: "/a/b/c.toml", Content: "k = \"v\"\n", Perm: 0o600},
		GitInitStep{Dir: "/a/b"},
		GitCloneStep{URL: "/origen/repo", Dir: "/destino/repo"},
		GitCommitStep{Dir: "/a/b", Files: []string{"c.toml"}, Message: "feat: agregar c"},
	}

	for _, want := range steps {
		t.Run(string(want.Kind()), func(t *testing.T) {
			if want.Describe() == "" {
				t.Errorf("Describe() no debe estar vacío")
			}
			raw, err := MarshalStep(want)
			if err != nil {
				t.Fatalf("MarshalStep falló: %v", err)
			}
			got, err := UnmarshalStep(raw)
			if err != nil {
				t.Fatalf("UnmarshalStep falló: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("paso difiere:\nobtuvo:   %#v\nesperaba: %#v", got, want)
			}
		})
	}
}

func TestUnmarshalUnknownStepKindFails(t *testing.T) {
	_, err := UnmarshalStep([]byte(`{"kind":"rm_rf","path":"/"}`))
	if err == nil {
		t.Fatal("esperaba error para tipo de paso desconocido")
	}
}
