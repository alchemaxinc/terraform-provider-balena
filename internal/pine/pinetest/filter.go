package pinetest

import (
	"fmt"
	"strconv"
	"strings"
)

type condition struct {
	field string
	value any
}

// parseFilter reads `<field> eq <value>` terms joined by "and". Parentheses around terms are ignored.
func parseFilter(s string) ([]condition, error) {
	var out []condition
	p := &scanner{s: s}
	for {
		p.skipSpace()
		if p.done() {
			if len(out) == 0 && strings.TrimSpace(s) != "" {
				return nil, fmt.Errorf("empty filter")
			}
			return out, nil
		}
		if len(out) > 0 {
			if !p.word("and") {
				return nil, fmt.Errorf("expected and at %d", p.i)
			}
			p.skipSpace()
		}
		field := p.ident()
		if field == "" || !p.word("eq") {
			return nil, fmt.Errorf("expected <field> eq at %d", p.i)
		}
		p.skipSpace()
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, condition{field: field, value: v})
	}
}

type scanner struct {
	s string
	i int
}

func (p *scanner) done() bool { return p.i >= len(p.s) }

func (p *scanner) skipSpace() {
	for p.i < len(p.s) && strings.IndexByte(" \t()", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *scanner) ident() string {
	start := p.i
	for p.i < len(p.s) && strings.IndexByte(" \t()", p.s[p.i]) < 0 {
		p.i++
	}
	return p.s[start:p.i]
}

func (p *scanner) word(w string) bool {
	p.skipSpace()
	return p.ident() == w
}

func (p *scanner) value() (any, error) {
	if p.done() {
		return nil, fmt.Errorf("missing value")
	}
	if p.s[p.i] == '\'' {
		p.i++
		var b strings.Builder
		for p.i < len(p.s) {
			c := p.s[p.i]
			if c == '\'' {
				if p.i+1 < len(p.s) && p.s[p.i+1] == '\'' {
					b.WriteByte('\'')
					p.i += 2
					continue
				}
				p.i++
				return b.String(), nil
			}
			b.WriteByte(c)
			p.i++
		}
		return nil, fmt.Errorf("unterminated string")
	}
	tok := p.ident()
	switch tok {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}
	if n, err := strconv.ParseFloat(tok, 64); err == nil {
		return n, nil
	}
	return nil, fmt.Errorf("unsupported value %q", tok)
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
