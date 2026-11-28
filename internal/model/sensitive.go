package model

import (
	"slices"
	"strings"
)

var (
	sensitiveNames  = []string{"value", "key", "code", "secret", "password", "token"}
	sensitiveTokens = []string{
		"secret", "password", "passwd", "token", "credential",
		"credentials", "private", "certificate", "signature",
	}
)

// IsSensitive reports whether a field must be marked sensitive in the schema.
func IsSensitive(f Field, entity string, o Overlay) bool {
	if slices.Contains(o.NotSensitive, entity+"."+f.TerraformName) {
		return false
	}
	if f.DeclaredType == "Hashed" || f.Kind == KIND_WEBRESOURCE {
		return true
	}
	if slices.Contains(sensitiveNames, f.TerraformName) {
		return true
	}
	for _, token := range strings.Split(f.TerraformName, "_") {
		if slices.Contains(sensitiveTokens, token) {
			return true
		}
	}
	return false
}
