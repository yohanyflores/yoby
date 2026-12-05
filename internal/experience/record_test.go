package experience

import (
	"encoding/json"
	"strings"
	"testing"
)

func testIdentity(t *testing.T, digit string, published bool) Identity {
	t.Helper()
	id := "sha256:" + strings.Repeat(digit, 64)
	digest := ""
	if published {
		digest = publishedRepository + "@" + id
	}
	image, err := ParseIdentity(id, digest)
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func TestRecordRoundTripAndTransitions(t *testing.T) {
	local := testIdentity(t, "a", false)
	published := testIdentity(t, "b", true)
	third := testIdentity(t, "c", true)
	initial := (Record{}).Upgrade(local)
	if local.Ref() != local.ID() || published.Ref() != published.Digest() {
		t.Fatal("cada imagen debe ejecutar su referencia inmutable")
	}
	if got, ok := initial.Rollback(); ok || got != initial {
		t.Fatal("rollback sin experiencia anterior debe conservar el registro")
	}
	upgraded := initial.Upgrade(published)
	if upgraded.Current() != published || upgraded.Previous() != local {
		t.Fatalf("actualización = %+v", upgraded)
	}
	rolledBack, ok := upgraded.Rollback()
	if !ok || rolledBack.Current() != local || rolledBack.Previous() != published {
		t.Fatalf("rollback = %+v, %t", rolledBack, ok)
	}
	if got, ok := rolledBack.Rollback(); !ok || got != upgraded {
		t.Fatalf("segundo rollback = %+v, %t", got, ok)
	}
	if got := upgraded.Upgrade(third).Previous(); got != published {
		t.Fatalf("experiencia anterior después de una segunda actualización = %+v", got)
	}
	for _, record := range []Record{initial, upgraded, rolledBack} {
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if record == initial && (strings.Contains(string(data), "previous") || strings.Contains(string(data), "digest")) {
			t.Fatalf("el registro inicial incluyó datos ausentes: %s", data)
		}
		got, err := ParseRecord(data)
		if err != nil || got != record {
			t.Fatalf("ParseRecord(%s) = %+v, %v", data, got, err)
		}
	}
}

func TestParseRecordRejectsInvalidJSON(t *testing.T) {
	identity := `{"id":"` + testIdentity(t, "a", false).ID() + `"}`
	for name, data := range map[string]string{
		"ausente":             "",
		"truncado":            `{"current":`,
		"nulo":                `null`,
		"campo faltante":      `{}`,
		"actual nula":         `{"current":null}`,
		"identificador corto": `{"current":{"id":"sha256:1"}}`,
		"digest local":        `{"current":` + strings.TrimSuffix(identity, "}") + `,"digest":"localhost/yoby/experience@` + testIdentity(t, "a", false).ID() + `"}}`,
		"anterior incompleta": `{"current":` + identity + `,"previous":{}}`,
		"campo desconocido":   `{"current":` + identity + `,"extra":true}`,
		"campo duplicado":     `{"current":` + identity + `,"current":` + identity + `}`,
		"segundo documento":   `{"current":` + identity + `} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := ParseRecord([]byte(data)); err == nil || got != (Record{}) {
				t.Fatalf("ParseRecord(%s) = %+v, %v", data, got, err)
			}
		})
	}
}

func TestEffectiveRecord(t *testing.T) {
	initial := testIdentity(t, "a", false)
	current := testIdentity(t, "b", true)
	stored := (Record{}).Upgrade(initial).Upgrade(current)
	if got := EffectiveRecord(stored, initial); got != stored {
		t.Fatalf("el registro guardado debe prevalecer: %+v", got)
	}
	if got := EffectiveRecord(Record{}, initial); got.Current() != initial || got.Previous() != (Identity{}) {
		t.Fatalf("adopción desde el contenedor = %+v", got)
	}
	if got := EffectiveRecord(Record{}, Identity{}); got != (Record{}) {
		t.Fatalf("sin experiencia = %+v", got)
	}
}
