//go:build integration

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine"
)

const (
	// VISIBILITY_FILE is the conformance baseline: the sorted Terraform names of the entities that the CI key can see.
	VISIBILITY_FILE = "../model/data/visibility.json"
	// WRITE_VISIBILITY_ENV names the environment variable that makes TestConformance write VISIBILITY_FILE when its
	// value is 1. Otherwise, TestConformance compares against the file.
	WRITE_VISIBILITY_ENV = "BALENA_WRITE_VISIBILITY"
)

// entityConformance is what TestConformance found for one entity.
type entityConformance struct {
	// visible is false when the API answers 401 to a $select of the first field alone.
	visible bool
	// empty is true when the key sees no row of the entity, so the test cannot compare the default view.
	empty bool
	// rejected holds the API names of the fields that the API rejects in a $select.
	rejected []string
	// coverage holds the keys of the default view that the model does not have.
	coverage []string
}

// TestConformance checks the model against the live API with GET requests only. For each entity, it selects the
// first field, and then all the fields of the model. If the API rejects the full $select, it selects each field
// alone. Pine answers 401 to an unknown field, even on an empty set. Thus the check needs no rows.
//
// Drift fails the test. A set is drift if the baseline lists it and the key cannot see it now. A field that the API
// rejects is also drift. The test only logs the default-view keys that the model does not have. With
// BALENA_WRITE_VISIBILITY=1, the test writes the baseline. In this mode, it logs drift and does not fail.
func TestConformance(t *testing.T) {
	requireAPI(t)
	m, err := model.Load()
	if err != nil {
		t.Fatal(err)
	}
	write := os.Getenv(WRITE_VISIBILITY_ENV) == "1"
	baseline, err := readVisibility()
	switch {
	case write && errors.Is(err, fs.ErrNotExist):
		// The first run in write mode has no baseline to compare with.
	case err != nil:
		t.Fatalf("%v. Run TestConformance with %s=1 to write the baseline.", err, WRITE_VISIBILITY_ENV)
	}

	visible := []string{}
	checked := true
	for _, e := range m.Entities {
		t.Run(e.TerraformName, func(t *testing.T) {
			got, err := checkConformance(t.Context(), testAccClient, e)
			if err != nil {
				checked = false
				t.Fatal(err)
			}
			if got.visible {
				visible = append(visible, e.TerraformName)
			}
			reportConformance(t, e, got, baseline, write)
		})
	}

	if write {
		if !checked {
			t.Fatalf("%s is not written, because some entities could not be checked", VISIBILITY_FILE)
		}
		if err := writeVisibility(visible); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d of %d entities to %s", len(visible), len(m.Entities), VISIBILITY_FILE)
		return
	}
	for _, name := range baseline {
		if !slices.ContainsFunc(m.Entities, func(e model.Entity) bool { return e.TerraformName == name }) {
			t.Logf("the baseline lists %s, which the model does not have", name)
		}
	}
	t.Logf("%d of %d entities are visible to this key", len(visible), len(m.Entities))
}

// checkConformance sends the requests of TestConformance for one entity. Each request asks for one row at most.
func checkConformance(ctx context.Context, c *pine.Client, e model.Entity) (entityConformance, error) {
	first := e.FirstField().APIName
	rows, err := c.List(ctx, e.TerraformName, pine.Query{Select: []string{first}, Top: 1})
	if pine.IsUnauthorized(err) {
		return entityConformance{}, nil
	}
	if err != nil {
		return entityConformance{}, err
	}
	out := entityConformance{visible: true, empty: len(rows) == 0}

	fields := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		fields[i] = f.APIName
	}
	_, err = c.List(ctx, e.TerraformName, pine.Query{Select: fields, Top: 1})
	switch {
	case pine.IsUnauthorized(err):
		for _, name := range fields {
			if name == first {
				continue
			}
			_, err := c.List(ctx, e.TerraformName, pine.Query{Select: []string{name}, Top: 1})
			switch {
			case pine.IsUnauthorized(err):
				out.rejected = append(out.rejected, name)
			case err != nil:
				return out, err
			}
		}
		if len(out.rejected) == 0 {
			return out, errors.New("the API answers 401 to the full $select, but accepts each field alone")
		}
	case err != nil:
		return out, err
	}

	if out.empty {
		return out, nil
	}
	defaults, err := c.List(ctx, e.TerraformName, pine.Query{Top: 1})
	if err != nil {
		return out, err
	}
	if len(defaults) > 0 {
		for key := range defaults[0] {
			if !slices.ContainsFunc(e.Fields, func(f model.Field) bool { return f.APIName == key }) {
				out.coverage = append(out.coverage, key)
			}
		}
		slices.Sort(out.coverage)
	}
	return out, nil
}

// reportConformance fails or logs what checkConformance found for e. A nil baseline means that there is none yet.
func reportConformance(t *testing.T, e model.Entity, got entityConformance, baseline []string, write bool) {
	t.Helper()
	listed := slices.Contains(baseline, e.TerraformName)
	first := e.FirstField().APIName
	switch {
	case !got.visible && listed && !write:
		t.Errorf("drift: the baseline lists %s, and the API now answers 401 to $select=%s", e.TerraformName, first)
	case !got.visible && listed:
		t.Logf("drift: the old baseline lists %s, and the API now answers 401 to $select=%s", e.TerraformName, first)
	case !got.visible:
		t.Logf("not visible to this key: the API answers 401 to $select=%s", first)
	case baseline != nil && !listed:
		t.Logf("visible to this key, and new to the baseline")
	}

	if len(got.rejected) > 0 {
		msg := fmt.Sprintf("drift: the API rejects these fields of %s in $select: %s",
			e.TerraformName, strings.Join(got.rejected, ", "))
		if write {
			t.Log(msg)
		} else {
			t.Error(msg)
		}
	}
	switch {
	case got.visible && got.empty:
		t.Logf("the key sees no row, so the default view is not compared")
	case len(got.coverage) > 0:
		t.Logf("coverage: the default view has keys that the model does not have: %s", strings.Join(got.coverage, ", "))
	}
}

func readVisibility() ([]string, error) {
	data, err := os.ReadFile(VISIBILITY_FILE)
	if err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("decode %s: %w", VISIBILITY_FILE, err)
	}
	return names, nil
}

// writeVisibility writes the names sorted and one per line, which is how Prettier formats a long JSON array.
func writeVisibility(names []string) error {
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	data, err := json.MarshalIndent(sorted, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(VISIBILITY_FILE, append(data, '\n'), 0o644)
}
