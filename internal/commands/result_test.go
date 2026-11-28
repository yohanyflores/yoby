package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

type sampleResult struct {
	Value string `json:"value"`
}

func (r sampleResult) Text() string {
	return "valor: " + r.Value
}

func TestResultContract(t *testing.T) {
	var r Result = sampleResult{Value: "ok"}
	if got := r.Text(); got != "valor: ok" {
		t.Fatalf("Text() = %q, esperaba %q", got, "valor: ok")
	}

	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("json.Marshal falló: %v", err)
	}
	if string(raw) != `{"value":"ok"}` {
		t.Fatalf("JSON = %s, esperaba %s", raw, `{"value":"ok"}`)
	}
}

func TestErrorCategoriesRecognized(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCat  ErrorCategory
		wantCode string
	}{
		{
			name:     "general",
			err:      NewError(CategoryGeneral, "internal.error", "fallo general"),
			wantCat:  CategoryGeneral,
			wantCode: "internal.error",
		},
		{
			name:     "usage",
			err:      NewError(CategoryUsage, "cli.usage", "uso inválido"),
			wantCat:  CategoryUsage,
			wantCode: "cli.usage",
		},
		{
			name:     "catalog_invalid",
			err:      NewError(CategoryCatalogInvalid, "catalog.invalid", "catálogo inválido"),
			wantCat:  CategoryCatalogInvalid,
			wantCode: "catalog.invalid",
		},
		{
			name:     "wrapped_error_preserves_category",
			err:      fmt.Errorf("contexto: %w", NewError(CategoryCatalogInvalid, "catalog.invalid", "catálogo roto")),
			wantCat:  CategoryCatalogInvalid,
			wantCode: "catalog.invalid",
		},
		{
			name:    "plain_error_defaults_to_general",
			err:     errors.New("error cualquiera"),
			wantCat: CategoryGeneral,
		},
	}

	allCategories := []ErrorCategory{CategoryGeneral, CategoryUsage, CategoryCatalogInvalid}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CategoryOf(tc.err); got != tc.wantCat {
				t.Fatalf("CategoryOf() = %q, esperaba %q", got, tc.wantCat)
			}
			for _, cat := range allCategories {
				want := cat == tc.wantCat
				if got := IsCategory(tc.err, cat); got != want {
					t.Errorf("IsCategory(%q) = %v, esperaba %v", cat, got, want)
				}
			}
			if tc.wantCode != "" {
				ce, ok := AsError(tc.err)
				if !ok {
					t.Fatalf("AsError() devolvió false")
				}
				if ce.Code != tc.wantCode {
					t.Errorf("Code = %q, esperaba %q", ce.Code, tc.wantCode)
				}
			}
		})
	}

	if CategoryOf(nil) != "" {
		t.Errorf("CategoryOf(nil) debe ser vacío")
	}
	if IsCategory(nil, CategoryGeneral) {
		t.Errorf("IsCategory(nil, CategoryGeneral) debe ser false")
	}
}

func TestErrorEnvelopeJSON(t *testing.T) {
	cause := errors.New("boom")
	err := WrapError(CategoryCatalogInvalid, "catalog.invalid", "catálogo inválido", cause).
		WithDetails([]string{"problema 1"})

	if !errors.Is(err, cause) {
		t.Fatal("WrapError debe preservar la causa para errors.Is")
	}

	raw, marshalErr := json.Marshal(ErrorEnvelope{Error: err})
	if marshalErr != nil {
		t.Fatalf("json.Marshal falló: %v", marshalErr)
	}

	var decoded map[string]map[string]any
	if unmarshalErr := json.Unmarshal(raw, &decoded); unmarshalErr != nil {
		t.Fatalf("json.Unmarshal falló: %v", unmarshalErr)
	}

	errObj := decoded["error"]
	if errObj["code"] != "catalog.invalid" {
		t.Errorf("error.code = %v, esperaba catalog.invalid", errObj["code"])
	}
	if errObj["message"] != "catálogo inválido" {
		t.Errorf("error.message = %v, esperaba catálogo inválido", errObj["message"])
	}
	if _, hasCategory := errObj["Category"]; hasCategory {
		t.Errorf("Category no debe serializarse en JSON")
	}
}
