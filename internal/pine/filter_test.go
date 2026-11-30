//go:build !integration

package pine

import "testing"

func TestEq(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value any
		want  string
	}{
		{"string", "app_name", "O'Brien", "app_name eq 'O''Brien'"},
		{"int64", "id", int64(7), "id eq 7"},
		{"float64", "x", 1.5, "x eq 1.5"},
		{"bool", "is_public", true, "is_public eq true"},
		{"nil", "owns__device", nil, "owns__device eq null"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Eq(tt.field, tt.value); got != tt.want {
				t.Errorf("Eq() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAnd(t *testing.T) {
	if got := And("a eq 1", "", "b eq 2"); got != "(a eq 1) and (b eq 2)" {
		t.Errorf("And() = %q", got)
	}
	if got := And("a eq 1"); got != "a eq 1" {
		t.Errorf("And() single = %q", got)
	}
	if got := And(); got != "" {
		t.Errorf("And() empty = %q", got)
	}
}

func TestEncodeFilter(t *testing.T) {
	got := encodeFilter("a/b(c) eq 'x:y' and z eq 1+2&3#4%5 and n eq 'Zürich'")
	want := "a/b(c)%20eq%20%27x:y%27%20and%20z%20eq%201%2B2%263%234%255%20and%20n%20eq%20%27Z%C3%BCrich%27"
	if got != want {
		t.Errorf("encodeFilter()\n got %s\nwant %s", got, want)
	}
}
