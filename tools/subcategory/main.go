// Command subcategory sets the subcategory of each resource and data source page that tfplugindocs wrote, so that
// the registry groups the pages in its sidebar. The groups come from the API names of the entities, so a new entity
// needs no change here.
package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

const (
	// OTHER is the subcategory of an entity that is the only member of its group.
	OTHER = "Other"
	// PLACEHOLDER is the subcategory line that the templates write.
	PLACEHOLDER = `subcategory: ""`
)

func main() {
	m, err := model.Load()
	if err == nil {
		err = run("docs", m)
	}
	if err != nil {
		slog.With("error", err).Error("setting the subcategories failed")
		os.Exit(1)
	}
}

func run(root string, m *model.Model) error {
	groups := subcategories(m)
	for _, e := range m.Entities {
		dirs := []string{"data-sources"}
		if e.IsResource() {
			dirs = append(dirs, "resources")
		}
		for _, dir := range dirs {
			if err := setSubcategory(filepath.Join(root, dir, e.TerraformName+".md"), groups[e.Name]); err != nil {
				return err
			}
		}
	}
	return nil
}

func setSubcategory(path, group string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Count(data, []byte(PLACEHOLDER)) != 1 {
		return fmt.Errorf("%s does not have exactly one %s line", path, PLACEHOLDER)
	}
	return os.WriteFile(path, bytes.Replace(data, []byte(PLACEHOLDER), []byte(fmt.Sprintf("subcategory: %q", group)), 1), 0o644)
}

// subcategories maps the API name of each entity to its group. The group is the shortest entity name that starts the
// first term of the API name, so that device__has__tag_key and device_type both go to Device.
func subcategories(m *model.Model) map[string]string {
	names := map[string]bool{}
	for _, e := range m.Entities {
		names[e.Name] = true
	}
	keys := map[string]string{}
	members := map[string]int{}
	for _, e := range m.Entities {
		term, _, _ := strings.Cut(e.Name, "__")
		key := term
		words := strings.Split(term, "_")
		for i := 1; i <= len(words); i++ {
			if prefix := strings.Join(words[:i], "_"); names[prefix] {
				key = prefix
				break
			}
		}
		keys[e.Name] = key
		members[key]++
	}
	groups := make(map[string]string, len(keys))
	for name, key := range keys {
		if members[key] < 2 {
			groups[name] = OTHER
			continue
		}
		label := strings.ReplaceAll(key, "_", " ")
		groups[name] = strings.ToUpper(label[:1]) + label[1:]
	}
	return groups
}
