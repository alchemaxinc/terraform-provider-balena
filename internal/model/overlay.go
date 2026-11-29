package model

import "slices"

// Overlay holds the hand-written rules that adjust the generated model. SensitiveNames and SensitiveTokens drive
// IsSensitive.
type Overlay struct {
	ComputedOnly    map[string][]string `json:"computed_only"`
	ImportOnly      []string            `json:"import_only"`
	RetainOnDestroy []string            `json:"retain_on_destroy"`
	SensitiveNames  []string            `json:"sensitive_names"`
	SensitiveTokens []string            `json:"sensitive_tokens"`
	NotSensitive    []string            `json:"not_sensitive"`
}

// IsComputedOnly reports whether the field is never set by the user.
func (o Overlay) IsComputedOnly(entity, field string) bool {
	return slices.Contains(o.ComputedOnly[entity], field)
}

// IsImportOnly reports whether the entity can only be imported.
func (o Overlay) IsImportOnly(entity string) bool {
	return slices.Contains(o.ImportOnly, entity)
}

// RetainsOnDestroy reports whether destroy leaves the remote object in place.
func (o Overlay) RetainsOnDestroy(entity string) bool {
	return slices.Contains(o.RetainOnDestroy, entity)
}
