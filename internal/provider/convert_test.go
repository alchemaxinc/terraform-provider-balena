//go:build !integration

package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func TestToTerraformReference(t *testing.T) {
	f := model.Field{TerraformName: "application", Kind: model.KIND_INTEGER, Reference: "application"}
	got, err := toTerraform("device", f, map[string]any{"__id": 42.0})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(types.Int64Value(42)) {
		t.Fatalf("got %v", got)
	}
}

func TestToTerraformBigInteger(t *testing.T) {
	f := model.Field{TerraformName: "image_size", DeclaredType: "Big Integer", Kind: model.KIND_INTEGER}
	got, err := toTerraform("image", f, "9007199254740993")
	if err != nil || !got.Equal(types.Int64Value(9007199254740993)) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := toTerraform("image", f, "12.5"); err == nil {
		t.Error("a string that is not a whole number converted")
	}
}

func TestToTerraformJSON(t *testing.T) {
	f := model.Field{TerraformName: "meta", Kind: model.KIND_JSON}
	got, err := toTerraform("device", f, map[string]any{"a": 1.0})
	if err != nil {
		t.Fatal(err)
	}
	want := jsontypes.NewNormalizedValue("{\"a\":1}")
	if !got.Equal(want) {
		t.Fatalf("got %v", got)
	}
	api, err := toAPI(f, want)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(api, map[string]any{"a": 1.0}) {
		t.Fatalf("got %#v", api)
	}
}

func TestToTerraformTypeMismatch(t *testing.T) {
	cases := []struct {
		name string
		f    model.Field
		v    any
	}{
		{"string given number", model.Field{TerraformName: "name", Kind: model.KIND_STRING}, 12.0},
		{"integer given string", model.Field{TerraformName: "count", Kind: model.KIND_INTEGER}, "12"},
		{"integer given fraction", model.Field{TerraformName: "count", Kind: model.KIND_INTEGER}, 1.5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := toTerraform("device", c.f, c.v)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), "device") || !strings.Contains(err.Error(), c.f.TerraformName) {
				t.Fatalf("error does not name entity and field: %v", err)
			}
		})
	}
}

func TestToTerraformNull(t *testing.T) {
	for _, kind := range []string{
		model.KIND_INTEGER, model.KIND_FLOAT, model.KIND_STRING, model.KIND_BOOLEAN,
		model.KIND_DATETIME, model.KIND_JSON, model.KIND_WEBRESOURCE,
	} {
		t.Run(kind, func(t *testing.T) {
			f := model.Field{TerraformName: "x", Kind: kind}
			got, err := toTerraform("device", f, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !got.IsNull() || !got.Type(t.Context()).Equal(attrType(f)) {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestToTerraformScalars(t *testing.T) {
	cases := []struct {
		kind string
		in   any
		want attr.Value
	}{
		{model.KIND_INTEGER, 7.0, types.Int64Value(7)},
		{model.KIND_FLOAT, 1.5, types.Float64Value(1.5)},
		{model.KIND_STRING, "a", types.StringValue("a")},
		{model.KIND_BOOLEAN, true, types.BoolValue(true)},
		{model.KIND_DATETIME, "2026-11-27T10:00:00Z", NewDateTimeValue("2026-11-27T10:00:00Z")},
	}
	for _, c := range cases {
		got, err := toTerraform("device", model.Field{TerraformName: "x", Kind: c.kind}, c.in)
		if err != nil {
			t.Fatal(c.kind, err)
		}
		if !got.Equal(c.want) {
			t.Fatalf("%s: got %v want %v", c.kind, got, c.want)
		}
	}
}

func TestToTerraformWebResource(t *testing.T) {
	f := model.Field{TerraformName: "logo", Kind: model.KIND_WEBRESOURCE}
	got, err := toTerraform("application", f, map[string]any{"filename": "a.png", "size": 3.0})
	if err != nil {
		t.Fatal(err)
	}
	obj := got.(types.Object).Attributes()
	if !obj["filename"].Equal(types.StringValue("a.png")) || !obj["size"].Equal(types.Int64Value(3)) || !obj["href"].IsNull() {
		t.Fatalf("got %v", got)
	}
}

func TestToAPI(t *testing.T) {
	f := func(kind string) model.Field { return model.Field{TerraformName: "x", Kind: kind} }
	if v, err := toAPI(f(model.KIND_STRING), types.StringNull()); err != nil || v != nil {
		t.Fatalf("null: %v %v", v, err)
	}
	if _, err := toAPI(f(model.KIND_STRING), types.StringUnknown()); err == nil {
		t.Fatal("unknown must error")
	}
	if _, err := toAPI(f(model.KIND_WEBRESOURCE), types.ObjectNull(WEBRESOURCE_ATTR_TYPES)); err != nil {
		t.Fatalf("null webresource: %v", err)
	}
	if _, err := toAPI(f(model.KIND_WEBRESOURCE), types.ObjectValueMust(WEBRESOURCE_ATTR_TYPES, map[string]attr.Value{
		"filename": types.StringValue("a"), "href": types.StringNull(), "content_type": types.StringNull(),
		"content_disposition": types.StringNull(), "size": types.Int64Null(), "checksum": types.StringNull(),
	})); err == nil {
		t.Fatal("webresource must error")
	}
	if v, _ := toAPI(f(model.KIND_INTEGER), types.Int64Value(3)); v != int64(3) {
		t.Fatalf("got %#v", v)
	}
	if v, _ := toAPI(f(model.KIND_DATETIME), NewDateTimeValue("2026-11-27T10:00:00Z")); v != "2026-11-27T10:00:00Z" {
		t.Fatalf("got %#v", v)
	}
}
