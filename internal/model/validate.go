package model

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
)

var (
	fieldNamePattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

	reservedFieldNames = []string{
		"connection", "count", "depends_on", "for_each", "lifecycle", "provider",
		"provisioner", "null_fields", "filter", "odata_filter", "select",
	}
)

// Validate checks the model and overlay. Problems that break the provider are
// returned as an error, and problems that are only suspicious as warnings.
func Validate(m *Model) (warnings []string, err error) {
	var errs []error
	entities := map[string]Entity{}

	if m.SchemaVersion < 1 {
		errs = append(errs, fmt.Errorf("schemaVersion %d: must be 1 or more", m.SchemaVersion))
	}
	if len(m.Overlay.SensitiveNames) == 0 || len(m.Overlay.SensitiveTokens) == 0 {
		errs = append(errs, errors.New("overlay sensitive_names and sensitive_tokens must not be empty"))
	}

	for _, e := range m.Entities {
		if _, dup := entities[e.TerraformName]; dup {
			errs = append(errs, fmt.Errorf("entity %q: duplicate terraform name", e.TerraformName))
		}
		entities[e.TerraformName] = e
		errs = append(errs, validateFields(e)...)
	}

	for _, name := range m.Overlay.ImportOnly {
		if _, ok := entities[name]; !ok {
			errs = append(errs, fmt.Errorf("overlay import_only: unknown entity %q", name))
		}
	}
	for _, name := range m.Overlay.RetainOnDestroy {
		if _, ok := entities[name]; !ok {
			errs = append(errs, fmt.Errorf("overlay retain_on_destroy: unknown entity %q", name))
		}
	}

	computedEntities := make([]string, 0, len(m.Overlay.ComputedOnly))
	for name := range m.Overlay.ComputedOnly {
		computedEntities = append(computedEntities, name)
	}
	sort.Strings(computedEntities)
	for _, name := range computedEntities {
		e, ok := entities[name]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("overlay computed_only: unknown entity %q", name))
			continue
		}
		for _, field := range m.Overlay.ComputedOnly[name] {
			if _, ok := e.FieldByTerraformName(field); !ok {
				warnings = append(warnings, fmt.Sprintf("overlay computed_only: entity %q has no field %q", name, field))
			}
		}
	}

	for _, entry := range m.Overlay.NotSensitive {
		if !notSensitiveResolves(entities, entry) {
			warnings = append(warnings, fmt.Sprintf("overlay not_sensitive: no entity and field match %q", entry))
		}
	}

	return warnings, errors.Join(errs...)
}

func validateFields(e Entity) []error {
	var errs []error
	if len(e.Fields) == 0 {
		return []error{fmt.Errorf("entity %q: has no fields", e.TerraformName)}
	}
	seen := map[string]bool{}
	for _, f := range e.Fields {
		switch {
		case !fieldNamePattern.MatchString(f.TerraformName):
			errs = append(errs, fmt.Errorf("entity %q field %q: invalid terraform name", e.TerraformName, f.TerraformName))
		case slices.Contains(reservedFieldNames, f.TerraformName):
			errs = append(errs, fmt.Errorf("entity %q field %q: reserved terraform name", e.TerraformName, f.TerraformName))
		}
		if seen[f.TerraformName] {
			errs = append(errs, fmt.Errorf("entity %q field %q: duplicate terraform name", e.TerraformName, f.TerraformName))
		}
		seen[f.TerraformName] = true
	}
	return errs
}

func notSensitiveResolves(entities map[string]Entity, entry string) bool {
	for name, e := range entities {
		for _, f := range e.Fields {
			if name+"."+f.TerraformName == entry {
				return true
			}
		}
	}
	return false
}
