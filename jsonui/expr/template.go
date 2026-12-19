package expr

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Template is text with {{expression}} placeholders, such as
// "Runs {{find(agents, 'id', config.agent).label}}".
type Template struct {
	// parts are strings and *Expr, in order.
	parts []any
}

// pathPlaceholder matches the placeholders of plain data paths, which
// jsonui.js has always filled in from text, without a tree.
var pathPlaceholder = regexp.MustCompile(`\{\{\s*[\w$.]+\s*\}\}`)

// PathsOnly reports whether every placeholder in s is a plain data path,
// such as "Hello {{customer.name}}", so s needs no parsing to be filled in.
func PathsOnly(s string) bool {
	return !strings.Contains(pathPlaceholder.ReplaceAllString(s, ""), "{{")
}

// ParseTemplate parses text with placeholders. Text with "{{" but no
// closing "}}" is an error, as is a placeholder that isn't an expression.
func ParseTemplate(s string) (*Template, error) {
	t := &Template{}
	pos := 0
	for {
		i := strings.Index(s[pos:], "{{")
		if i < 0 {
			if pos < len(s) {
				t.parts = append(t.parts, s[pos:])
			}
			return t, nil
		}
		if i > 0 {
			t.parts = append(t.parts, s[pos:pos+i])
		}
		start := pos + i + 2
		// The parser only sees as much as a placeholder may hold, with its
		// closing }}, so a long one isn't parsed before it's rejected.
		end := min(len(s), start+MaxLength+len("}}"))
		p := &parser{src: s[:end], pos: start}
		n, err := p.expression(0)
		if err == nil && !p.accept("}}") {
			err = p.errorf("expected }} to close the placeholder")
		}
		if err != nil {
			if end < len(s) && !strings.Contains(s[start:end], "}}") {
				return nil, &Error{Pos: start, Msg: fmt.Sprintf("placeholder is longer than %d characters", MaxLength)}
			}
			return nil, err
		}
		if err := checkDepth(n, start); err != nil {
			return nil, err
		}
		t.parts = append(t.parts, &Expr{root: n, src: strings.TrimSpace(s[start : p.pos-2])})
		pos = p.pos
	}
}

// Exprs lists the template's expressions.
func (t *Template) Exprs() []*Expr {
	var out []*Expr
	for _, p := range t.parts {
		if e, ok := p.(*Expr); ok {
			out = append(out, e)
		}
	}
	return out
}

// Render fills in the placeholders, writing values as Display does.
func (t *Template) Render(vars Vars) string {
	var b strings.Builder
	for _, p := range t.parts {
		switch p := p.(type) {
		case string:
			b.WriteString(p)
		case *Expr:
			b.WriteString(Display(p.Eval(vars)))
		}
	}
	return b.String()
}

// TemplateKey is the member that marks a template rendered for jsonui.js,
// in place of the text it was parsed from.
const TemplateKey = "$template"

// MarshalJSON writes the template as jsonui.js fills it in: an object
// with a list of its text, as strings, and its expressions, as trees, e.g.
// {"$template": ["Runs ", ["var", "agent"]]}.
func (t *Template) MarshalJSON() ([]byte, error) {
	parts := t.parts
	if parts == nil {
		parts = []any{}
	}
	return json.Marshal(map[string]any{TemplateKey: parts})
}
