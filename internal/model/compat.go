package model

import (
	"errors"
	"fmt"
	"slices"
)

// Class says how a model change affects existing users.
type Class int

const (
	// CLASS_NONE means the models do not differ in any way that matters.
	CLASS_NONE Class = iota
	// CLASS_ADDITIVE means the change cannot break an existing configuration.
	CLASS_ADDITIVE
	// CLASS_BREAKING means the change can break an existing configuration or state.
	CLASS_BREAKING
)

// String returns the class as the word the workflow reads.
func (c Class) String() string {
	switch c {
	case CLASS_ADDITIVE:
		return "additive"
	case CLASS_BREAKING:
		return "breaking"
	default:
		return "none"
	}
}

// Change is one difference between two models. Field is empty for entity-level changes.
type Change struct {
	Entity      string
	Field       string
	Description string
	Breaking    bool
}

var errEntityCount = errors.New("entity count changed by more than 20%")

// CheckEntityCount fails when the entity count changes by more than 20%.
// A large jump most likely means a broken dump, not a real API change.
func CheckEntityCount(old, next *Model) error {
	diff := len(next.Entities) - len(old.Entities)
	if diff < 0 {
		diff = -diff
	}
	if diff*5 > len(old.Entities) {
		return errEntityCount
	}
	return nil
}

// Compare lists the differences between two models and the highest class among them.
// Entities match by Name and fields match by APIName.
func Compare(old, next *Model) ([]Change, Class) {
	var changes []Change
	nextByName := make(map[string]Entity, len(next.Entities))
	for _, e := range next.Entities {
		nextByName[e.Name] = e
	}
	oldNames := make(map[string]bool, len(old.Entities))

	for _, oe := range old.Entities {
		oldNames[oe.Name] = true
		ne, ok := nextByName[oe.Name]
		if !ok {
			changes = append(changes, Change{Entity: oe.Name, Description: "entity removed", Breaking: true})
			continue
		}
		changes = append(changes, compareEntity(oe, ne)...)
	}
	for _, ne := range next.Entities {
		if !oldNames[ne.Name] {
			changes = append(changes, Change{Entity: ne.Name, Description: "entity added"})
		}
	}

	class := CLASS_NONE
	for _, c := range changes {
		if c.Breaking {
			return changes, CLASS_BREAKING
		}
		class = CLASS_ADDITIVE
	}
	return changes, class
}

func compareEntity(oe, ne Entity) []Change {
	var changes []Change
	if oe.TerraformName != ne.TerraformName {
		changes = append(changes, Change{
			Entity:      oe.Name,
			Description: fmt.Sprintf("terraform name changed from %s to %s", oe.TerraformName, ne.TerraformName),
			Breaking:    true,
		})
	}

	nextFields := make(map[string]Field, len(ne.Fields))
	for _, f := range ne.Fields {
		nextFields[f.APIName] = f
	}
	oldFields := make(map[string]bool, len(oe.Fields))
	for _, of := range oe.Fields {
		oldFields[of.APIName] = true
		nf, ok := nextFields[of.APIName]
		if !ok {
			changes = append(changes, Change{Entity: oe.Name, Field: of.APIName, Description: "field removed", Breaking: true})
			continue
		}
		for _, d := range compareField(of, nf) {
			changes = append(changes, Change{Entity: oe.Name, Field: of.APIName, Description: d.text, Breaking: d.breaking})
		}
	}
	for _, nf := range ne.Fields {
		if !oldFields[nf.APIName] {
			changes = append(changes, Change{Entity: oe.Name, Field: nf.APIName, Description: "field added"})
		}
	}
	return changes
}

type difference struct {
	text     string
	breaking bool
}

func compareField(of, nf Field) []difference {
	var out []difference
	if of.TerraformName != nf.TerraformName {
		out = append(out, difference{fmt.Sprintf("terraform name changed from %s to %s", of.TerraformName, nf.TerraformName), true})
	}
	if of.Kind != nf.Kind {
		out = append(out, difference{fmt.Sprintf("kind changed from %s to %s", of.Kind, nf.Kind), true})
	}
	if of.DeclaredType != nf.DeclaredType {
		out = append(out, difference{fmt.Sprintf("declared type changed from %s to %s", of.DeclaredType, nf.DeclaredType), false})
	}
	if of.Nullable != nf.Nullable {
		out = append(out, difference{fmt.Sprintf("nullable changed from %t to %t", of.Nullable, nf.Nullable), of.Nullable})
	}
	if of.Writable != nf.Writable {
		out = append(out, difference{fmt.Sprintf("writable changed from %t to %t", of.Writable, nf.Writable), of.Writable})
	}
	if of.Reference != nf.Reference {
		out = append(out, difference{fmt.Sprintf("reference changed from %q to %q", of.Reference, nf.Reference), true})
	}
	return append(out, compareEnum(of.Enum, nf.Enum)...)
}

func compareEnum(old, next []string) []difference {
	var out []difference
	if len(old) == 0 && len(next) > 0 {
		return []difference{{"enum added, values restricted", true}}
	}
	if len(old) > 0 && len(next) == 0 {
		return []difference{{"enum removed", false}}
	}
	for _, v := range old {
		if !slices.Contains(next, v) {
			out = append(out, difference{fmt.Sprintf("enum value %s removed", v), true})
		}
	}
	for _, v := range next {
		if !slices.Contains(old, v) {
			out = append(out, difference{fmt.Sprintf("enum value %s added", v), false})
		}
	}
	return out
}

// BumpVersions returns a copy of versions where each resource with a changed field kind
// has its schema version raised by one. It keeps entries of entities that are gone,
// because a lower version would break state upgrades.
func BumpVersions(old, next *Model, versions map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(versions))
	for k, v := range versions {
		out[k] = v
	}
	oldByName := make(map[string]Entity, len(old.Entities))
	for _, e := range old.Entities {
		oldByName[e.Name] = e
	}
	for _, ne := range next.Entities {
		oe, ok := oldByName[ne.Name]
		if !ok || !ne.IsResource() || !kindChanged(oe, ne) {
			continue
		}
		current, ok := out[ne.TerraformName]
		if !ok {
			current = DEFAULT_SCHEMA_VERSION
		}
		out[ne.TerraformName] = current + 1
	}
	return out
}

func kindChanged(oe, ne Entity) bool {
	oldFields := make(map[string]string, len(oe.Fields))
	for _, f := range oe.Fields {
		oldFields[f.APIName] = f.Kind
	}
	for _, f := range ne.Fields {
		if kind, ok := oldFields[f.APIName]; ok && kind != f.Kind {
			return true
		}
	}
	return false
}
