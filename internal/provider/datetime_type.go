package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var (
	_ basetypes.StringTypable                    = DateTimeType{}
	_ basetypes.StringValuableWithSemanticEquals = DateTimeValue{}
)

// DateTimeType is the string type of RFC 3339 timestamps. Its values compare
// by the instant they name, not by their text.
type DateTimeType struct {
	basetypes.StringType
}

// DateTimeValue is a timestamp string that is equal to another timestamp
// that names the same instant.
type DateTimeValue struct {
	basetypes.StringValue
}

// NewDateTimeValue returns a known DateTimeValue for s.
func NewDateTimeValue(s string) DateTimeValue {
	return DateTimeValue{StringValue: basetypes.NewStringValue(s)}
}

// String returns the name of the type.
func (t DateTimeType) String() string {
	return "DateTimeType"
}

// ValueType returns an empty DateTimeValue.
func (t DateTimeType) ValueType(_ context.Context) attr.Value {
	return DateTimeValue{}
}

// Equal reports whether o is also a DateTimeType.
func (t DateTimeType) Equal(o attr.Type) bool {
	other, ok := o.(DateTimeType)
	if !ok {
		return false
	}
	return t.StringType.Equal(other.StringType)
}

// ValueFromString wraps a string value in a DateTimeValue.
func (t DateTimeType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return DateTimeValue{StringValue: in}, nil
}

// ValueFromTerraform converts a Terraform value to a DateTimeValue.
func (t DateTimeType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	attrValue, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	s, ok := attrValue.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", attrValue)
	}
	v, diags := t.ValueFromString(ctx, s)
	if diags.HasError() {
		return nil, fmt.Errorf("unexpected error converting StringValue to StringValuable: %v", diags)
	}
	return v, nil
}

// Equal reports whether o is a DateTimeValue with the same text.
func (v DateTimeValue) Equal(o attr.Value) bool {
	other, ok := o.(DateTimeValue)
	if !ok {
		return false
	}
	return v.StringValue.Equal(other.StringValue)
}

// Type returns DateTimeType.
func (v DateTimeValue) Type(_ context.Context) attr.Type {
	return DateTimeType{}
}

// StringSemanticEquals reports whether both values name the same instant.
// A value that is not valid RFC 3339 is never equal to another value.
func (v DateTimeValue) StringSemanticEquals(_ context.Context, o basetypes.StringValuable) (bool, diag.Diagnostics) {
	other, ok := o.(DateTimeValue)
	if !ok {
		return false, nil
	}
	a, err := time.Parse(time.RFC3339Nano, v.ValueString())
	if err != nil {
		return false, nil
	}
	b, err := time.Parse(time.RFC3339Nano, other.ValueString())
	if err != nil {
		return false, nil
	}
	return a.Equal(b), nil
}
