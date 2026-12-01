package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// OVERLAY_JSON is the smallest overlay that model.Parse accepts.
const OVERLAY_JSON = `{"sensitive_names":["value"],"sensitive_tokens":["secret"]}`

func modelFile(t *testing.T, dir, name, sdk, api string, schemaVersion int, fields ...string) string {
	t.Helper()
	all := append([]string{"id"}, fields...)
	var fs []string
	for _, f := range all {
		fs = append(fs, fmt.Sprintf(`        {"apiName": %q, "terraformName": %q, "kind": "string", "enum": [], "writable": true}`, f, f))
	}
	text := fmt.Sprintf(`{
  "version": 1,
  "schemaVersion": %d,
  "source": { "package": "balena-sdk", "version": %q, "apiVersion": %q },
  "entities": [
    {
      "name": "device",
      "synonyms": [],
      "terraformName": "device",
      "fields": [
%s
      ]
    }
  ]
}
`, schemaVersion, sdk, api, strings.Join(fs, ",\n"))
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

type result struct {
	title, major, body string
	newModel           string
}

func compat(t *testing.T, oldPath, newPath string) (result, error) {
	t.Helper()
	dir := filepath.Dir(newPath)
	overlayPath := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayPath, []byte(OVERLAY_JSON), 0o644); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "github-output")
	err := cli([]string{
		"-old", oldPath, "-new", newPath, "-overlay", overlayPath, "-github-output", output,
		"-run-url", "https://example.com/run",
	})
	if err != nil {
		return result{}, err
	}
	data, _ := os.ReadFile(output)
	m := regexp.MustCompile(`(?s)^title=(.*)\nmajor=(.*)\nbody<<(BODY_\w+)\n(.*)\n(BODY_\w+)\n$`).FindStringSubmatch(string(data))
	if m == nil || m[3] != m[5] {
		t.Fatalf("GITHUB_OUTPUT has an unexpected form:\n%s", data)
	}
	model, _ := os.ReadFile(newPath)
	return result{title: m[1], major: m[2], body: m[4], newModel: string(model)}, nil
}

func TestSDKVersionOnlyOpensNoPullRequest(t *testing.T) {
	dir := t.TempDir()
	old := modelFile(t, dir, "old.json", "1.0.0", "v7", 3, "name")
	next := modelFile(t, dir, "new.json", "1.0.1", "v7", 3, "name")
	before, _ := os.ReadFile(next)

	got, err := compat(t, old, next)
	if err != nil {
		t.Fatal(err)
	}
	if got.title != "" || got.major != "false" || got.body != "" {
		t.Errorf("got %+v, want no pull request", got)
	}
	if got.newModel != string(before) {
		t.Error("the new model changed")
	}
}

func TestDocsURLOnlyOpensNoPullRequest(t *testing.T) {
	dir := t.TempDir()
	old := modelFile(t, dir, "old.json", "1.0.0", "v7", 3, "name")
	next := modelFile(t, dir, "new.json", "1.0.0", "v7", 3, "name")
	data, _ := os.ReadFile(next)
	data = []byte(strings.Replace(string(data), `"synonyms": [],`, `"synonyms": [], "docsUrl": "https://docs.balena.io/x",`, 1))
	if err := os.WriteFile(next, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := compat(t, old, next)
	if err != nil {
		t.Fatal(err)
	}
	if got.title != "" {
		t.Errorf("got %+v, want no pull request", got)
	}
}

func TestEntityChangeIsMinorAndRaisesTheSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	old := modelFile(t, dir, "old.json", "1.0.0", "v7", 3, "name", "gone")
	next := modelFile(t, dir, "new.json", "1.1.0", "v7", 3, "name", "client_secret", "note")

	got, err := compat(t, old, next)
	if err != nil {
		t.Fatal(err)
	}
	if got.title != TITLE || got.major != "false" {
		t.Errorf("title %q, major %q", got.title, got.major)
	}
	if !strings.Contains(got.newModel, `  "schemaVersion": 4,`) {
		t.Errorf("schema version not raised:\n%s", got.newModel)
	}
	for _, want := range []string{
		"This updates the Balena API model to balena-sdk `1.1.0`.",
		"- Added field `device.client_secret` (sensitive)\n- Added field `device.note` (not sensitive)\n- Removed field `device.gone`",
		"[Workflow run](https://example.com/run)",
	} {
		if !strings.Contains(got.body, want) {
			t.Errorf("body lacks %q:\n%s", want, got.body)
		}
	}
}

func TestAddedEntityListsItsFields(t *testing.T) {
	dir := t.TempDir()
	old := modelFile(t, dir, "old.json", "1.0.0", "v7", 1, "name")
	next := modelFile(t, dir, "new.json", "1.1.0", "v7", 1, "name")
	data, _ := os.ReadFile(next)
	entity := `{"name": "team", "synonyms": [], "terraformName": "team", "fields": [
        {"apiName": "id", "terraformName": "id", "kind": "integer", "enum": [], "writable": false},
        {"apiName": "invite_secret", "terraformName": "invite_secret", "kind": "string", "enum": [], "writable": true}]},
    {
      "name": "device",`
	data = []byte(strings.Replace(string(data), `{
      "name": "device",`, entity, 1))
	if err := os.WriteFile(next, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := compat(t, old, next)
	if err != nil {
		t.Fatal(err)
	}
	want := "- Added entity `team`\n- Added field `team.id` (not sensitive)\n- Added field `team.invite_secret` (sensitive)\n"
	if got.title != TITLE || !strings.Contains(got.body, want) {
		t.Errorf("title %q, body:\n%s\nwant it to contain:\n%s", got.title, got.body, want)
	}
}

func TestAPIVersionChangeIsMajor(t *testing.T) {
	dir := t.TempDir()
	old := modelFile(t, dir, "old.json", "1.0.0", "v7", 1, "name")
	next := modelFile(t, dir, "new.json", "2.0.0", "v8", 1, "name")

	got, err := compat(t, old, next)
	if err != nil {
		t.Fatal(err)
	}
	if got.title != MAJOR_TITLE || got.major != "true" {
		t.Errorf("title %q, major %q", got.title, got.major)
	}
	if !strings.Contains(got.body, "changes from v7 to v8") || !strings.Contains(got.newModel, `"schemaVersion": 2,`) {
		t.Errorf("body:\n%s\nmodel:\n%s", got.body, got.newModel)
	}
}

func TestInvalidNewModelFails(t *testing.T) {
	dir := t.TempDir()
	old := modelFile(t, dir, "old.json", "1.0.0", "v7", 1, "name")
	next := modelFile(t, dir, "new.json", "1.1.0", "v7", 1, "count")
	if _, err := compat(t, old, next); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Errorf("err = %v, want a validation error", err)
	}
}

func TestEveryRequiredFlag(t *testing.T) {
	all := []string{"-old", "a", "-new", "b", "-overlay", "c", "-github-output", "d"}
	for i := 0; i < len(all); i += 2 {
		args := append(append([]string{}, all[:i]...), all[i+2:]...)
		if err := cli(args); err == nil || !strings.Contains(err.Error(), "required") {
			t.Errorf("without %s: err = %v", all[i], err)
		}
	}
}
