//go:build !integration

package provider

import (
	"context"
	"testing"
)

func TestDateTimeSemanticEquality(t *testing.T) {
	cases := []struct {
		name  string
		a, b  string
		equal bool
	}{
		{"offset", "2026-11-27T10:00:00Z", "2026-11-27T11:00:00+01:00", true},
		{"fraction", "2026-11-27T10:00:00.000Z", "2026-11-27T10:00:00Z", true},
		{"millisecond", "2026-11-27T10:00:00.001Z", "2026-11-27T10:00:00Z", false},
		{"unparsable", "not a time", "2026-11-27T10:00:00Z", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, diags := NewDateTimeValue(c.a).StringSemanticEquals(context.Background(), NewDateTimeValue(c.b))
			if got != c.equal {
				t.Fatalf("got %v, want %v", got, c.equal)
			}
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}

func TestDateTimeTypeRoundTrip(t *testing.T) {
	typ := DateTimeType{}
	v, diags := typ.ValueFromString(context.Background(), NewDateTimeValue("2026-11-27T10:00:00Z").StringValue)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if _, ok := v.(DateTimeValue); !ok {
		t.Fatalf("got %T", v)
	}
	if !typ.Equal(DateTimeType{}) || typ.Equal(typ.StringType) {
		t.Fatal("unexpected type equality")
	}
}
