package model

import (
	"strings"
	"testing"
)

func TestLoadEmbeddedModel(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(m.Entities) == 0 {
		t.Fatal("no entities loaded")
	}
	for _, e := range m.Entities {
		if e.TerraformName == "" {
			t.Errorf("entity %q has no terraform name", e.Name)
		}
		if e.IsResource() && !e.HasID() {
			t.Errorf("resource entity %q has no id field", e.TerraformName)
		}
	}
}

func entityJSON(name string, fields ...string) string {
	var fs []string
	for _, f := range fields {
		fs = append(fs, `{"apiName":"`+f+`","terraformName":"`+f+`","kind":"string","writable":true}`)
	}
	return `{"name":"` + name + `","terraformName":"` + name + `","fields":[` + strings.Join(fs, ",") + `]}`
}

func modelJSON(entities ...string) []byte {
	return []byte(`{"version":1,"entities":[` + strings.Join(entities, ",") + `]}`)
}

func TestValidateRejectsInvalidNames(t *testing.T) {
	tests := []struct {
		name     string
		entities []string
		wantErr  []string
	}{
		{"uppercase", []string{entityJSON("device", "Bad")}, []string{"device", "Bad"}},
		{"reserved", []string{entityJSON("device", "count")}, []string{"device", "count"}},
		{"duplicate field", []string{entityJSON("device", "name", "name")}, []string{"device", "name"}},
		{"no fields", []string{entityJSON("device")}, []string{"device", "no fields"}},
		{"duplicate entity", []string{entityJSON("device", "id"), entityJSON("device", "id")}, []string{"device"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := Parse(modelJSON(tt.entities...), []byte(`{}`), []byte(`{}`))
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
		})
	}
}

func TestValidateOverlay(t *testing.T) {
	v7 := modelJSON(entityJSON("device", "id", "name"))

	t.Run("import_only unknown entity", func(t *testing.T) {
		_, _, err := Parse(v7, []byte(`{"import_only":["nope"]}`), []byte(`{}`))
		if err == nil || !strings.Contains(err.Error(), "nope") {
			t.Fatalf("expected error naming nope, got %v", err)
		}
	})
	t.Run("retain_on_destroy unknown entity", func(t *testing.T) {
		_, _, err := Parse(v7, []byte(`{"retain_on_destroy":["nope"]}`), []byte(`{}`))
		if err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("computed_only unknown field", func(t *testing.T) {
		_, warnings, err := Parse(v7, []byte(`{"computed_only":{"device":["nope"]}}`), []byte(`{}`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(warnings) != 1 {
			t.Fatalf("want 1 warning, got %v", warnings)
		}
	})
	t.Run("not_sensitive unknown", func(t *testing.T) {
		_, warnings, err := Parse(v7, []byte(`{"not_sensitive":["device.nope","ghost.value"]}`), []byte(`{}`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(warnings) != 2 {
			t.Fatalf("want 2 warnings, got %v", warnings)
		}
	})
}

func TestIsSensitive(t *testing.T) {
	overlay := Overlay{NotSensitive: []string{"application_tag.value"}}
	tests := []struct {
		name   string
		entity string
		field  Field
		want   bool
	}{
		{"value", "device", Field{TerraformName: "value"}, true},
		{"value exempt", "application_tag", Field{TerraformName: "value"}, false},
		{"tag_key", "device", Field{TerraformName: "tag_key"}, false},
		{"asset_key", "device", Field{TerraformName: "asset_key"}, false},
		{"public_key", "device", Field{TerraformName: "public_key"}, false},
		{"private_key_pem", "device", Field{TerraformName: "private_key_pem"}, true},
		{"client_secret", "device", Field{TerraformName: "client_secret"}, true},
		{"credentials", "device", Field{TerraformName: "credentials"}, true},
		{"hashed", "device", Field{TerraformName: "other", DeclaredType: "Hashed"}, true},
		{"webresource", "device", Field{TerraformName: "other", Kind: KIND_WEBRESOURCE}, true},
		{"key", "device", Field{TerraformName: "key"}, true},
		{"plain", "device", Field{TerraformName: "name"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsSensitive(tt.field, tt.entity, overlay); got != tt.want {
				t.Errorf("IsSensitive() = %v, want %v", got, tt.want)
			}
		})
	}
}
