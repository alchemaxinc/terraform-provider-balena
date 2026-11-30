// Command examples writes the Terraform examples that tfplugindocs puts in the docs: a data source example for every
// entity of the model, and a resource and import example for every resource. A file without GENERATED_HEADER as its
// first line is hand-written. The command never touches it, and keeps no generated example in its directory.
package main

import (
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

// GENERATED_HEADER marks a file that this command wrote and may replace or remove.
const GENERATED_HEADER = "# This example is generated from the Balena model."

func main() {
	m, err := model.Load()
	if err == nil {
		err = run("examples", m)
	}
	if err != nil {
		slog.With("error", err).Error("writing examples failed")
		os.Exit(1)
	}
}

func run(root string, m *model.Model) error {
	files := map[string]string{}
	for _, e := range m.Entities {
		name := "balena_" + e.TerraformName
		files[filepath.Join(root, "data-sources", name, "data-source.tf")] = dataSourceExample(e)
		if e.IsResource() {
			dir := filepath.Join(root, "resources", name)
			resourceFile := resourceExample(e, m)
			if m.Overlay.IsImportOnly(e.TerraformName) {
				files[filepath.Join(dir, "resource.tf")] = resourceFile + "\n" + importBlock(name)
			} else {
				files[filepath.Join(dir, "resource.tf")] = resourceFile
				files[filepath.Join(dir, "import-by-string-id.tf")] = GENERATED_HEADER + "\n" + importBlock(name)
			}
		}
	}
	for path := range files {
		if handWritten(filepath.Dir(path)) {
			delete(files, path)
		}
	}
	if err := removeStale(root, files); err != nil {
		return err
	}
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// removeStale removes the generated files that this run does not write, for example those of an entity that left the
// model, and the directories that are then empty.
func removeStale(root string, keep map[string]string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".tf") {
			return err
		}
		if _, ok := keep[path]; ok || !generated(path) {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		if rest, err := os.ReadDir(filepath.Dir(path)); err == nil && len(rest) == 0 {
			return os.Remove(filepath.Dir(path))
		}
		return nil
	})
}

func generated(path string) bool {
	data, err := os.ReadFile(path)
	return err == nil && strings.HasPrefix(string(data), GENERATED_HEADER+"\n")
}

// handWritten reports whether dir holds a .tf file that this command did not write.
func handWritten(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return strings.HasSuffix(e.Name(), ".tf") && !generated(filepath.Join(dir, e.Name()))
	})
}

func dataSourceExample(e model.Entity) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\ndata \"balena_%s\" \"example\" {\n", GENERATED_HEADER, e.TerraformName)
	if e.HasID() {
		b.WriteString("  id = 1\n")
	} else {
		f := e.FirstField()
		fmt.Fprintf(&b, "  filter = {\n    %s = %q\n  }\n", f.TerraformName, filterValue(f))
	}
	b.WriteString("}\n")
	return b.String()
}

// resourceExample sets each writable field that cannot be null, since a create most likely needs those. A reference
// reads its target from a data source.
func resourceExample(e model.Entity, m *model.Model) string {
	var lookups strings.Builder
	var attrs [][2]string
	for _, f := range e.Fields {
		if f.TerraformName == "id" || !f.Writable || f.Nullable || m.Overlay.IsComputedOnly(e.TerraformName, f.TerraformName) {
			continue
		}
		if f.Reference != "" {
			target, ok := entityByName(m, f.Reference)
			if !ok || !target.HasID() {
				continue
			}
			fmt.Fprintf(&lookups, "data \"balena_%s\" \"%s\" {\n  id = 1\n}\n\n", target.TerraformName, f.TerraformName)
			attrs = append(attrs, [2]string{f.TerraformName, fmt.Sprintf("data.balena_%s.%s.id", target.TerraformName, f.TerraformName)})
			continue
		}
		if v, ok := attributeValue(f); ok {
			attrs = append(attrs, [2]string{f.TerraformName, v})
		}
	}
	return fmt.Sprintf("%s\n%sresource \"balena_%s\" \"example\" {\n%s}\n",
		GENERATED_HEADER, lookups.String(), e.TerraformName, alignedAttributes(attrs))
}

// alignedAttributes writes one attribute per line with the equals signs aligned, as terraform fmt does.
func alignedAttributes(attrs [][2]string) string {
	width := 0
	for _, a := range attrs {
		width = max(width, len(a[0]))
	}
	var b strings.Builder
	for _, a := range attrs {
		fmt.Fprintf(&b, "  %-*s = %s\n", width, a[0], a[1])
	}
	return b.String()
}

func importBlock(typeName string) string {
	return fmt.Sprintf("import {\n  to = %s.example\n  id = \"1\"\n}\n", typeName)
}

func entityByName(m *model.Model, name string) (model.Entity, bool) {
	for _, e := range m.Entities {
		if e.Name == name {
			return e, true
		}
	}
	return model.Entity{}, false
}

func attributeValue(f model.Field) (string, bool) {
	switch {
	case len(f.Enum) > 0:
		return fmt.Sprintf("%q", f.Enum[0]), true
	case f.Kind == model.KIND_STRING:
		return `"example"`, true
	case f.Kind == model.KIND_INTEGER:
		return "1", true
	case f.Kind == model.KIND_FLOAT:
		return "1.5", true
	case f.Kind == model.KIND_BOOLEAN:
		return "true", true
	case f.Kind == model.KIND_DATETIME:
		return `"2026-01-01T00:00:00Z"`, true
	case f.Kind == model.KIND_JSON:
		return "jsonencode({})", true
	}
	return "", false
}

func filterValue(f model.Field) string {
	v, ok := attributeValue(f)
	if !ok {
		return "example"
	}
	return strings.Trim(v, `"`)
}
