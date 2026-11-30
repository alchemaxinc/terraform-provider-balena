package pinetest

import (
	"reflect"
	"testing"
)

func TestParseFilter(t *testing.T) {
	for filter, want := range map[string][]condition{
		"":                                    nil,
		"name eq 'O''Brien' and (n eq 2)":     {{"name", "O'Brien"}, {"n", 2.0}},
		"value eq 'P1D'":                      {{"value", "P1D"}},
		"is_private eq true and note eq null": {{"is_private", true}, {"note", nil}},
		"city eq 'Zürich'":                    {{"city", "Zürich"}},
	} {
		got, err := parseFilter(filter)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("parseFilter(%q) = %v, %v; want %v", filter, got, err, want)
		}
	}
	for _, filter := range []string{"n gt 1", "name eq 'a' or name eq 'b'"} {
		if _, err := parseFilter(filter); err == nil {
			t.Errorf("parseFilter(%q) accepted a filter the provider never sends", filter)
		}
	}
}
