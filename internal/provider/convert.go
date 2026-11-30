package provider

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

// WEBRESOURCE_ATTR_TYPES is the attribute layout of a WebResource object.
var WEBRESOURCE_ATTR_TYPES = map[string]attr.Type{
	"filename":            types.StringType,
	"href":                types.StringType,
	"content_type":        types.StringType,
	"content_disposition": types.StringType,
	"size":                types.Int64Type,
	"checksum":            types.StringType,
}

func attrType(f model.Field) attr.Type {
	switch f.Kind {
	case model.KIND_INTEGER:
		return types.Int64Type
	case model.KIND_FLOAT:
		return types.Float64Type
	case model.KIND_BOOLEAN:
		return types.BoolType
	case model.KIND_DATETIME:
		return DateTimeType{}
	case model.KIND_JSON:
		return jsontypes.NormalizedType{}
	case model.KIND_WEBRESOURCE:
		return types.ObjectType{AttrTypes: WEBRESOURCE_ATTR_TYPES}
	default:
		return types.StringType
	}
}

func nullOf(t attr.Type) attr.Value {
	switch t := t.(type) {
	case types.ObjectType:
		return types.ObjectNull(t.AttrTypes)
	case DateTimeType:
		return DateTimeValue{StringValue: types.StringNull()}
	case jsontypes.NormalizedType:
		return jsontypes.NewNormalizedNull()
	}
	switch t {
	case types.Int64Type:
		return types.Int64Null()
	case types.Float64Type:
		return types.Float64Null()
	case types.BoolType:
		return types.BoolNull()
	}
	return types.StringNull()
}

func mismatch(entity string, f model.Field, v any) error {
	return fmt.Errorf("%s.%s: cannot convert %T to %s", entity, f.TerraformName, v, f.Kind)
}

func toTerraform(entity string, f model.Field, v any) (attr.Value, error) {
	if v == nil {
		return nullOf(attrType(f)), nil
	}
	switch f.Kind {
	case model.KIND_INTEGER:
		if ref, ok := v.(map[string]any); ok {
			v = ref["__id"]
		}
		// Pine sends Big Integer and Big Serial values as strings, because they can exceed the range of a JSON number.
		if s, ok := v.(string); ok && (f.DeclaredType == "Big Integer" || f.DeclaredType == "Big Serial") {
			i, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return nil, mismatch(entity, f, v)
			}
			return types.Int64Value(i), nil
		}
		n, ok := v.(float64)
		if !ok || n != math.Trunc(n) || math.IsInf(n, 0) {
			return nil, mismatch(entity, f, v)
		}
		return types.Int64Value(int64(n)), nil
	case model.KIND_FLOAT:
		n, ok := v.(float64)
		if !ok {
			return nil, mismatch(entity, f, v)
		}
		return types.Float64Value(n), nil
	case model.KIND_BOOLEAN:
		b, ok := v.(bool)
		if !ok {
			return nil, mismatch(entity, f, v)
		}
		return types.BoolValue(b), nil
	case model.KIND_DATETIME:
		s, ok := v.(string)
		if !ok {
			return nil, mismatch(entity, f, v)
		}
		return NewDateTimeValue(s), nil
	case model.KIND_JSON:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", entity, f.TerraformName, err)
		}
		return jsontypes.NewNormalizedValue(string(b)), nil
	case model.KIND_WEBRESOURCE:
		return webResourceToTerraform(entity, f, v)
	default:
		s, ok := v.(string)
		if !ok {
			return nil, mismatch(entity, f, v)
		}
		return types.StringValue(s), nil
	}
}

func webResourceToTerraform(entity string, f model.Field, v any) (attr.Value, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, mismatch(entity, f, v)
	}
	attrs := make(map[string]attr.Value, len(WEBRESOURCE_ATTR_TYPES))
	for name, t := range WEBRESOURCE_ATTR_TYPES {
		raw := m[name]
		if raw == nil {
			attrs[name] = nullOf(t)
			continue
		}
		switch t {
		case types.Int64Type:
			n, ok := raw.(float64)
			if !ok || n != math.Trunc(n) {
				return nil, mismatch(entity, f, raw)
			}
			attrs[name] = types.Int64Value(int64(n))
		default:
			s, ok := raw.(string)
			if !ok {
				return nil, mismatch(entity, f, raw)
			}
			attrs[name] = types.StringValue(s)
		}
	}
	obj, diags := types.ObjectValue(WEBRESOURCE_ATTR_TYPES, attrs)
	if diags.HasError() {
		return nil, fmt.Errorf("%s.%s: %v", entity, f.TerraformName, diags)
	}
	return obj, nil
}

func toAPI(f model.Field, v attr.Value) (any, error) {
	if v.IsNull() {
		return nil, nil
	}
	if v.IsUnknown() {
		return nil, fmt.Errorf("%s: value is unknown and cannot be sent", f.TerraformName)
	}
	switch f.Kind {
	case model.KIND_WEBRESOURCE:
		return nil, fmt.Errorf("%s: a web resource is computed only and cannot be sent", f.TerraformName)
	case model.KIND_JSON:
		s, ok := v.(interface{ ValueString() string })
		if !ok {
			return nil, fmt.Errorf("%s: unexpected value type %T", f.TerraformName, v)
		}
		var out any
		if err := json.Unmarshal([]byte(s.ValueString()), &out); err != nil {
			return nil, fmt.Errorf("%s: invalid JSON: %w", f.TerraformName, err)
		}
		return out, nil
	}
	switch tv := v.(type) {
	case types.Int64:
		return tv.ValueInt64(), nil
	case types.Float64:
		return tv.ValueFloat64(), nil
	case types.Bool:
		return tv.ValueBool(), nil
	case interface{ ValueString() string }:
		return tv.ValueString(), nil
	}
	return nil, fmt.Errorf("%s: unexpected value type %T", f.TerraformName, v)
}
