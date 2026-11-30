package pinetest

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/CiscoM31/godata"
)

type condition struct {
	field string
	value any
}

// parseFilter reads `<field> eq <value>` terms joined by "and", the only filters the provider sends.
func parseFilter(s string) ([]condition, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	q, err := godata.ParseFilterString(context.Background(), s)
	if err != nil {
		return nil, err
	}
	var out []condition
	var walk func(n *godata.ParseNode) error
	walk = func(n *godata.ParseNode) error {
		switch {
		case n.Token.Value == "and" && len(n.Children) == 2:
			if err := walk(n.Children[0]); err != nil {
				return err
			}
			return walk(n.Children[1])
		case n.Token.Value == "eq" && len(n.Children) == 2 && n.Children[0].Token.Type == godata.ExpressionTokenLiteral:
			v, err := literal(n.Children[1].Token)
			if err != nil {
				return err
			}
			out = append(out, condition{field: n.Children[0].Token.Value, value: v})
			return nil
		}
		return fmt.Errorf("unsupported filter term %q", n.Token.Value)
	}
	if err := walk(q.Tree); err != nil {
		return nil, err
	}
	return out, nil
}

func literal(t *godata.Token) (any, error) {
	switch t.Type {
	case godata.ExpressionTokenString:
		return t.Value[1 : len(t.Value)-1], nil
	case godata.ExpressionTokenDuration:
		// godata reads a quoted ISO 8601 duration such as 'P1D' as a duration, without the quotes. Pine compares it as text.
		return t.Value, nil
	case godata.ExpressionTokenBoolean:
		return t.Value == "true", nil
	case godata.ExpressionTokenNull:
		return nil, nil
	case godata.ExpressionTokenInteger, godata.ExpressionTokenFloat:
		return strconv.ParseFloat(t.Value, 64)
	}
	return nil, fmt.Errorf("unsupported value %q", t.Value)
}

func matches(row map[string]any, conds []condition) bool {
	for _, c := range conds {
		if !equalValues(row[c.field], c.value) {
			return false
		}
	}
	return true
}

func equalValues(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if x, ok := toNumber(a); ok {
		y, ok := toNumber(b)
		return ok && x == y
	}
	return a == b
}
