package pine

import (
	"fmt"
	"strconv"
	"strings"
)

// Eq builds an OData equality expression. Strings are quoted with single quotes doubled, numbers and booleans are
// literals, and nil becomes null.
func Eq(field string, value any) string {
	switch v := value.(type) {
	case nil:
		return field + " eq null"
	case string:
		return field + " eq '" + strings.ReplaceAll(v, "'", "''") + "'"
	case int64:
		return field + " eq " + strconv.FormatInt(v, 10)
	case int:
		return field + " eq " + strconv.Itoa(v)
	case float64:
		return field + " eq " + strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return field + " eq " + strconv.FormatBool(v)
	default:
		return field + " eq " + fmt.Sprint(v)
	}
}

// And joins the non-empty parts with "and". A single part is returned unchanged and several are parenthesised.
func And(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	switch len(kept) {
	case 0:
		return ""
	case 1:
		return kept[0]
	}
	return "(" + strings.Join(kept, ") and (") + ")"
}

// encodeFilter percent-encodes an OData filter byte by byte. Pine rejects a percent-encoded "/", "(", ")" or ":",
// so those stay literal.
func encodeFilter(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isFilterLiteral(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0f])
	}
	return b.String()
}

func isFilterLiteral(c byte) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("-._~/():,@!*$=", c) >= 0
}
