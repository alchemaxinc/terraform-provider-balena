package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func entities(names ...string) *model.Model {
	m := &model.Model{}
	for _, n := range names {
		m.Entities = append(m.Entities, model.Entity{Name: n, TerraformName: n})
	}
	return m
}

func TestSubcategories(t *testing.T) {
	m := entities("device", "device__has__tag_key", "device_type", "release", "user__is_member_of__team", "delta")
	got := subcategories(m)
	want := map[string]string{
		"device":                   "Device",
		"device__has__tag_key":     "Device",
		"device_type":              "Device",
		"release":                  OTHER,
		"user__is_member_of__team": OTHER,
		"delta":                    OTHER,
	}
	for name, group := range want {
		if got[name] != group {
			t.Errorf("%s: got %q, want %q", name, got[name], group)
		}
	}
}

func TestRunFailsWithoutThePlaceholder(t *testing.T) {
	root := t.TempDir()
	m := entities("delta")
	dir := filepath.Join(root, "data-sources")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(dir, "delta.md")
	if err := os.WriteFile(page, []byte("---\n"+PLACEHOLDER+"\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setSubcategories(root, m); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(page)
	if !strings.Contains(string(data), `subcategory: "Other"`) {
		t.Errorf("page:\n%s", data)
	}
	if err := setSubcategories(root, m); err == nil {
		t.Error("a second run must fail, because the page has no placeholder")
	}
}
