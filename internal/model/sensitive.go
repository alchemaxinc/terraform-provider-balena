package model

import (
	"slices"
	"strings"
)

// IsSensitive reports whether a field must be marked sensitive in the schema. Hashed and file fields always are.
// A text field is when its name is one of the overlay's sensitive_names or contains one of its sensitive_tokens,
// unless not_sensitive lists it. Other kinds, such as booleans, cannot hold a secret.
func IsSensitive(f Field, entity string, o Overlay) bool {
	if slices.Contains(o.NotSensitive, entity+"."+f.TerraformName) {
		return false
	}
	if f.DeclaredType == "Hashed" || f.Kind == KIND_WEBRESOURCE {
		return true
	}
	if f.Kind != KIND_STRING && f.Kind != KIND_JSON {
		return false
	}
	if slices.Contains(o.SensitiveNames, f.TerraformName) {
		return true
	}
	for _, token := range strings.Split(f.TerraformName, "_") {
		if slices.Contains(o.SensitiveTokens, token) {
			return true
		}
	}
	return false
}
