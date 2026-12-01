// Package model loads and validates the generated Balena Cloud model that the
// provider builds its resources from.
package model

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

const (
	// KIND_INTEGER is the kind of whole-number fields.
	KIND_INTEGER = "integer"
	// KIND_FLOAT is the kind of fractional-number fields.
	KIND_FLOAT = "float"
	// KIND_STRING is the kind of text fields.
	KIND_STRING = "string"
	// KIND_BOOLEAN is the kind of true or false fields.
	KIND_BOOLEAN = "boolean"
	// KIND_DATETIME is the kind of timestamp fields.
	KIND_DATETIME = "datetime"
	// KIND_JSON is the kind of fields that hold JSON.
	KIND_JSON = "json"
	// KIND_WEBRESOURCE is the kind of fields that hold a file or link.
	KIND_WEBRESOURCE = "webresource"
)

// Model is the Balena Cloud model with its overlay. SchemaVersion is the Terraform schema version of every resource.
// The model refresh raises it whenever the entities change, so that Terraform runs the state upgrader.
type Model struct {
	Version       int      `json:"version"`
	SchemaVersion int64    `json:"schemaVersion"`
	Source        Source   `json:"source"`
	Entities      []Entity `json:"entities"`
	Overlay       Overlay  `json:"-"`
}

// Source says which package and API version the model was generated from.
type Source struct {
	Package    string `json:"package"`
	Version    string `json:"version"`
	APIVersion string `json:"apiVersion"`
}

// Entity is one Balena API entity. DocsURL is its page in the Balena API reference, or empty if it has none.
type Entity struct {
	Name          string   `json:"name"`
	Synonyms      []string `json:"synonyms"`
	TerraformName string   `json:"terraformName"`
	DocsURL       string   `json:"docsUrl"`
	Fields        []Field  `json:"fields"`
}

// Field is one field of an Entity.
type Field struct {
	APIName       string   `json:"apiName"`
	TerraformName string   `json:"terraformName"`
	DeclaredType  string   `json:"declaredType"`
	Kind          string   `json:"kind"`
	Nullable      bool     `json:"nullable"`
	Enum          []string `json:"enum"`
	Reference     string   `json:"reference"`
	Writable      bool     `json:"writable"`
}

// Load parses the embedded model, validates it and logs any warnings.
func Load() (*Model, error) {
	m, warnings, err := Parse(modelData, overlayData)
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		slog.With("warning", w).Warn("model validation warning")
	}
	return m, nil
}

// Parse decodes and validates a model, and returns the validation warnings.
func Parse(model, overlay []byte) (*Model, []string, error) {
	var m Model
	if err := json.Unmarshal(model, &m); err != nil {
		return nil, nil, fmt.Errorf("decode model: %w", err)
	}
	if err := json.Unmarshal(overlay, &m.Overlay); err != nil {
		return nil, nil, fmt.Errorf("decode overlay: %w", err)
	}
	warnings, err := Validate(&m)
	if err != nil {
		return nil, nil, err
	}
	return &m, warnings, nil
}

// HasID reports whether the entity has an id field.
func (e Entity) HasID() bool {
	for _, f := range e.Fields {
		if f.APIName == "id" {
			return true
		}
	}
	return false
}

// IsResource reports whether the entity has an id and a writable field.
func (e Entity) IsResource() bool {
	if !e.HasID() {
		return false
	}
	for _, f := range e.Fields {
		if f.Writable {
			return true
		}
	}
	return false
}

// EntityByName finds an entity by its API name.
func (m *Model) EntityByName(name string) (Entity, bool) {
	for _, e := range m.Entities {
		if e.Name == name {
			return e, true
		}
	}
	return Entity{}, false
}

// FieldByTerraformName finds a field by its Terraform name.
func (e Entity) FieldByTerraformName(name string) (Field, bool) {
	for _, f := range e.Fields {
		if f.TerraformName == name {
			return f, true
		}
	}
	return Field{}, false
}

// FirstField returns the id field when the entity has one, else the first field.
func (e Entity) FirstField() Field {
	for _, f := range e.Fields {
		if f.APIName == "id" {
			return f
		}
	}
	return e.Fields[0]
}
