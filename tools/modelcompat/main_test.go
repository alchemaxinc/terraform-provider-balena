package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

// resource returns an entity with an id and a writable field, so that BumpVersions treats it as a resource.
func resource(name string, extra ...model.Field) model.Entity {
	fields := []model.Field{
		{APIName: "id", TerraformName: "id", DeclaredType: "Serial", Kind: model.KIND_INTEGER},
		{APIName: "name", TerraformName: "name", DeclaredType: "Short Text", Kind: model.KIND_STRING, Writable: true},
	}
	return model.Entity{Name: name, TerraformName: name, Fields: append(fields, extra...)}
}

func field(name, kind string) model.Field {
	return model.Field{APIName: name, TerraformName: name, DeclaredType: "Text", Kind: kind, Writable: true}
}

type paths struct {
	old, next, versions, summary string
}

func (p paths) args() []string {
	return []string{"-old", p.old, "-new", p.next, "-versions", p.versions, "-summary", p.summary}
}

// setUp writes the two models and the versions file to a new directory. The summary file does not exist yet.
func setUp(t *testing.T, old, next []model.Entity, versions string) paths {
	t.Helper()
	dir := t.TempDir()
	p := paths{
		old:      filepath.Join(dir, "v7-old.json"),
		next:     filepath.Join(dir, "v7.json"),
		versions: filepath.Join(dir, "schema-versions.json"),
		summary:  filepath.Join(dir, "summary.md"),
	}
	writeModel(t, p.old, old)
	writeModel(t, p.next, next)
	writeFile(t, p.versions, versions)
	return p
}

func writeModel(t *testing.T, path string, entities []model.Entity) {
	t.Helper()
	data, err := json.Marshal(model.Model{Version: 1, Entities: entities})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := model.Parse(data, []byte("{}"), []byte("{}")); err != nil {
		t.Fatalf("the test model does not parse: %v", err)
	}
	writeFile(t, path, string(data))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCLIClassifies(t *testing.T) {
	old := []model.Entity{resource("application", field("is_public", model.KIND_BOOLEAN))}
	for name, c := range map[string]struct {
		next           []model.Entity
		versionsBefore string
		stdout         string
		versionsAfter  string
		summary        string
	}{
		"identical models": {
			next:           old,
			versionsBefore: "{}",
			stdout:         "none\n",
			versionsAfter:  "{}\n",
			summary:        "**Classification:** none\n\nNo schema changes.\n",
		},
		"field kind change": {
			next:           []model.Entity{resource("application", field("is_public", model.KIND_STRING))},
			versionsBefore: `{"device":3}`,
			stdout:         "breaking\n",
			versionsAfter:  "{\n  \"application\": 2,\n  \"device\": 3\n}\n",
			summary: "**Classification:** breaking\n\n" +
				"- breaking: `application.is_public` — kind changed from boolean to string\n",
		},
		"added field": {
			next: []model.Entity{resource("application",
				field("is_public", model.KIND_BOOLEAN), field("description", model.KIND_STRING))},
			versionsBefore: "{}",
			stdout:         "additive\n",
			versionsAfter:  "{}\n",
			summary:        "**Classification:** additive\n\n- additive: `application.description` — field added\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := setUp(t, old, c.next, c.versionsBefore)
			var stdout bytes.Buffer

			if err := cli(p.args(), &stdout); err != nil {
				t.Fatal(err)
			}

			if stdout.String() != c.stdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), c.stdout)
			}
			if got := readFile(t, p.versions); got != c.versionsAfter {
				t.Errorf("versions file = %q, want %q", got, c.versionsAfter)
			}
			if got := readFile(t, p.summary); got != c.summary {
				t.Errorf("summary = %q, want %q", got, c.summary)
			}
		})
	}
}

func TestCLIRefusesLargeEntityDrop(t *testing.T) {
	old := []model.Entity{resource("application"), resource("device"), resource("release"), resource("image"),
		resource("service")}
	const versions = `{"application":3}`
	p := setUp(t, old, old[:3], versions)
	var stdout bytes.Buffer

	err := cli(p.args(), &stdout)

	if err == nil || !strings.Contains(err.Error(), "entity count changed by more than 20%") {
		t.Errorf("err = %v, want the entity count error", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", stdout.String())
	}
	if got := readFile(t, p.versions); got != versions {
		t.Errorf("versions file = %q, want it unchanged", got)
	}
	if _, err := os.Stat(p.summary); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the summary file exists, or cannot be read: %v", err)
	}
}

func TestCLIRequiresEveryFlag(t *testing.T) {
	models := []model.Entity{resource("application")}
	p := setUp(t, models, models, "{}")
	all := p.args()

	for i := 0; i < len(all); i += 2 {
		t.Run(all[i], func(t *testing.T) {
			var stdout bytes.Buffer

			err := cli(slices.Concat(all[:i], all[i+2:]), &stdout)

			if err == nil || !strings.Contains(err.Error(), "required") {
				t.Errorf("err = %v, want a missing flag error", err)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want nothing", stdout.String())
			}
			if got := readFile(t, p.versions); got != "{}" {
				t.Errorf("versions file = %q, want it unchanged", got)
			}
		})
	}
}
