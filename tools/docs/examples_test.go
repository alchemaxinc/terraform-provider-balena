package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func testModel(t *testing.T) *model.Model {
	t.Helper()
	m, _, err := model.Parse([]byte(`{"version":1,"schemaVersion":1,"entities":[
		{"name":"organization","terraformName":"organization","fields":[
			{"apiName":"id","terraformName":"id","kind":"integer"},
			{"apiName":"name","terraformName":"name","kind":"string","writable":true}]},
		{"name":"application","terraformName":"application","fields":[
			{"apiName":"id","terraformName":"id","kind":"integer"},
			{"apiName":"app_name","terraformName":"app_name","kind":"string","writable":true},
			{"apiName":"is_of__class","terraformName":"is_of__class","kind":"string","writable":true,"enum":["fleet","block"]},
			{"apiName":"description","terraformName":"description","kind":"string","writable":true,"nullable":true},
			{"apiName":"organization","terraformName":"organization","kind":"integer","writable":true,"reference":"organization"},
			{"apiName":"is_online","terraformName":"is_online","kind":"boolean","writable":true}]},
		{"name":"api_key","terraformName":"api_key","fields":[
			{"apiName":"id","terraformName":"id","kind":"integer"},
			{"apiName":"name","terraformName":"name","kind":"string","writable":true}]},
		{"name":"public_organization","terraformName":"public_organization","fields":[
			{"apiName":"name","terraformName":"name","kind":"string"}]}]}`),
		[]byte(`{"sensitive_names":["value"],"sensitive_tokens":["secret"],
			"computed_only":{"application":["is_online"]},"import_only":["api_key"]}`))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRunWritesExamples(t *testing.T) {
	root := t.TempDir()
	if err := writeExamples(root, testModel(t)); err != nil {
		t.Fatal(err)
	}

	want := GENERATED_HEADER + `
data "balena_organization" "organization" {
  id = 1
}

resource "balena_application" "example" {
  app_name     = "example"
  is_of__class = "fleet"
  organization = data.balena_organization.organization.id
}
`
	if got := read(t, filepath.Join(root, "resources", "balena_application", "resource.tf")); got != want {
		t.Errorf("resource example:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, filepath.Join(root, "resources", "balena_application", "import-by-string-id.tf")); !strings.Contains(got, "to = balena_application.example") {
		t.Errorf("import example:\n%s", got)
	}
	if got := read(t, filepath.Join(root, "data-sources", "balena_public_organization", "data-source.tf")); !strings.Contains(got, "filter = {\n    name = \"example\"\n  }") {
		t.Errorf("id-less data source example:\n%s", got)
	}
	if got := read(t, filepath.Join(root, "resources", "balena_api_key", "resource.tf")); !strings.Contains(got, "import {") {
		t.Errorf("import-only resource example has no import block:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(root, "resources", "balena_api_key", "import-by-string-id.tf")); err == nil {
		t.Error("an import-only resource has a separate import example")
	}
	if _, err := os.Stat(filepath.Join(root, "resources", "balena_public_organization")); err == nil {
		t.Error("an entity without an id has a resource example")
	}
}

func TestRunKeepsHandWrittenAndRemovesStale(t *testing.T) {
	root := t.TempDir()
	hand := filepath.Join(root, "resources", "balena_application", "resource.tf")
	stale := filepath.Join(root, "resources", "balena_gone", "resource.tf")
	besideHand := filepath.Join(root, "resources", "balena_application", "import-by-string-id.tf")
	for path, text := range map[string]string{
		hand:       "resource \"balena_application\" \"fleet\" {}\n",
		stale:      GENERATED_HEADER + "\n",
		besideHand: GENERATED_HEADER + "\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := writeExamples(root, testModel(t)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, hand); got != "resource \"balena_application\" \"fleet\" {}\n" {
		t.Errorf("hand-written example changed:\n%s", got)
	}
	if _, err := os.Stat(besideHand); err == nil {
		t.Error("a generated example is left next to a hand-written example")
	}
	if _, err := os.Stat(filepath.Dir(stale)); err == nil {
		t.Error("the stale example directory is still there")
	}
}
