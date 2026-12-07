//go:build !integration

package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func fixtureModel() (model.Entity, *model.Model) {
	e := model.Entity{
		Name:          "Device Environment Variable",
		TerraformName: "device_environment_variable",
		Fields: []model.Field{
			{APIName: "id", TerraformName: "id", DeclaredType: "Serial", Kind: model.KIND_INTEGER},
			{APIName: "created_at", TerraformName: "created_at", DeclaredType: "Date Time", Kind: model.KIND_DATETIME},
			{APIName: "name", TerraformName: "name", DeclaredType: "Short Text", Kind: model.KIND_STRING, Writable: true},
			{APIName: "value", TerraformName: "value", DeclaredType: "Text", Kind: model.KIND_STRING, Writable: true},
			{APIName: "is of-class", TerraformName: "is_of__class", DeclaredType: "Short Text", Kind: model.KIND_STRING, Writable: true, Enum: []string{"a", "b"}},
			{APIName: "device", TerraformName: "device", DeclaredType: "Concept Type", Kind: model.KIND_INTEGER, Writable: true, Reference: "device"},
		},
	}
	m := &model.Model{
		SchemaVersion: 3,
		Entities:      []model.Entity{e},
		Overlay:       model.Overlay{SensitiveNames: []string{"value"}, SensitiveTokens: []string{"secret"}},
	}
	return e, m
}

func TestResourceSchemaAttributes(t *testing.T) {
	e, m := fixtureModel()
	s := resourceSchema(e, m)

	if s.Version != 3 {
		t.Errorf("Version = %d, want 3", s.Version)
	}
	id := s.Attributes["id"]
	if !id.IsComputed() || id.IsOptional() {
		t.Error("id must be computed only")
	}
	created := s.Attributes["created_at"]
	if !created.IsComputed() || created.IsOptional() {
		t.Error("read-only field must be computed only")
	}
	name := s.Attributes["name"]
	if !name.IsOptional() || !name.IsComputed() {
		t.Error("writable field must be optional and computed")
	}
	if !s.Attributes["value"].IsSensitive() {
		t.Error("value must be sensitive")
	}
	if s.Attributes["name"].IsSensitive() {
		t.Error("name must not be sensitive")
	}
	if _, ok := s.Attributes["null_fields"]; !ok {
		t.Error("null_fields missing")
	}

	class, ok := s.Attributes["is_of__class"].(interface {
		StringValidators() []validator.String
	})
	if !ok {
		t.Fatal("is_of__class is not a string attribute")
	}
	want := stringvalidator.OneOf("a", "b").Description(context.Background())
	found := false
	for _, v := range class.StringValidators() {
		if v.Description(context.Background()) == want {
			found = true
		}
	}
	if !found {
		t.Error("is_of__class lacks the OneOf validator")
	}
}

func TestDataSourceSchemaAttributes(t *testing.T) {
	e, m := fixtureModel()
	s := dataSourceSchema(e, m)
	id := s.Attributes["id"]
	if !id.IsOptional() || !id.IsComputed() {
		t.Error("id must be optional and computed")
	}
	for _, k := range []string{"filter", "odata_filter", "select"} {
		if !s.Attributes[k].IsOptional() {
			t.Errorf("%s must be optional", k)
		}
	}
	if a := s.Attributes["name"]; !a.IsComputed() || a.IsOptional() {
		t.Error("name must be computed only")
	}
}

func TestSchemaFieldDescription(t *testing.T) {
	e, m := fixtureModel()
	f, _ := e.FieldByTerraformName("is_of__class")
	d := fieldDescription(f, m)
	if want := "One of: a, b. API name: is of-class."; d.plain != want {
		t.Errorf("description %q, want %q", d.plain, want)
	}
	if want := "One of: `a`, `b`. API name: `is of-class`."; d.markdown != want {
		t.Errorf("markdown description %q, want %q", d.markdown, want)
	}
	f, _ = e.FieldByTerraformName("created_at")
	if d := fieldDescription(f, m); d.plain != "RFC 3339 timestamp." {
		t.Errorf("description %q lacks the timestamp format", d.plain)
	}
}

func TestSchemaReferenceLinksToTheTargetPage(t *testing.T) {
	e, m := fixtureModel()
	m.Entities = append(m.Entities, model.Entity{
		Name:          "device__installs__application__has__service_name",
		TerraformName: "service_install",
		Fields:        []model.Field{{APIName: "id", TerraformName: "id", Kind: model.KIND_INTEGER}},
	})
	f, _ := e.FieldByTerraformName("device")
	f.Reference = "device__installs__application__has__service_name"
	d := fieldDescription(f, m)
	if want := "ID of a balena_service_install."; d.plain != want {
		t.Errorf("plain description %q, want %q", d.plain, want)
	}
	if want := "ID of a [`balena_service_install`](../data-sources/service_install)."; d.markdown != want {
		t.Errorf("markdown description %q, want %q", d.markdown, want)
	}
}

func TestSchemaEntityDescriptions(t *testing.T) {
	e, m := fixtureModel()
	e.Name = "device__has__env_var_name"
	e.DocsURL = "https://docs.balena.io/reference/api/resources/device_environment_variable"
	m.Overlay.ImportOnly = []string{e.TerraformName}
	m.Overlay.RetainOnDestroy = []string{e.TerraformName}

	r := resourceSchema(e, m).MarkdownDescription
	for _, want := range []string{
		"`device__has__env_var_name`", "Import an existing object.", "The object stays in Balena.",
		"[Balena API reference](" + e.DocsURL + ")",
	} {
		if !strings.Contains(r, want) {
			t.Errorf("resource description %q lacks %q", r, want)
		}
	}
	ds := dataSourceSchema(e, m)
	if want := "Set exactly one of `id`, `filter` and `odata_filter`."; !strings.Contains(ds.MarkdownDescription, want) {
		t.Errorf("data source description %q lacks %q", ds.MarkdownDescription, want)
	}
	if strings.Contains(ds.Description, "](") {
		t.Errorf("plain description %q has a Markdown link", ds.Description)
	}
}

func TestSchemasValidateForWholeModel(t *testing.T) {
	m, err := model.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, e := range m.Entities {
		if diags := resourceSchema(e, m).ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("resource schema %s: %v", e.TerraformName, diags)
		}
		if diags := dataSourceSchema(e, m).ValidateImplementation(ctx); diags.HasError() {
			t.Errorf("data source schema %s: %v", e.TerraformName, diags)
		}
	}
}
