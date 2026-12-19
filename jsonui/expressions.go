package jsonui

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/invopop/popui.go/jsonui/expr"
)

// Expressions compute values from the panel data, in placeholders of action
// params and in the panel's "computed" values. They are parsed and checked
// here, rendered as trees that jsonui.js evaluates, and evaluated here too
// for the values rendered before Alpine starts. See package expr for the
// language.

// computed parses and checks the panel's computed values, evaluates them for
// rendering, and returns the JSON of their trees for x-jsonui-computed.
// Afterwards b.data holds the values beside the data, so binds, "show" and
// "each" read them as they read data paths.
func (b *panelBuilder) computed(defs map[string]string) (string, error) {
	if len(defs) == 0 {
		return "", nil
	}
	if b.data == nil {
		return "", errors.New("computed: panel data must be set")
	}
	exprs := make(map[string]*expr.Expr, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		switch {
		case !identifier.MatchString(name) || slices.Contains(unsafeKeys, name):
			return "", fmt.Errorf("computed: %q must be a plain identifier", name)
		case name == loopItem || name == loopIndex:
			return "", fmt.Errorf("computed: %q is the name of an \"each\" item", name)
		}
		if _, ok := b.data[name]; ok {
			return "", fmt.Errorf("computed %s: the data already has %q", name, name)
		}
		e, err := expr.Parse(defs[name])
		if err != nil {
			return "", fmt.Errorf("computed %s: %w", name, err)
		}
		exprs[name] = e
	}
	b.computedNames = exprs
	for name, e := range exprs {
		if err := b.checkNames(e); err != nil {
			return "", fmt.Errorf("computed %s: %w", name, err)
		}
	}

	// Values may read each other, in any order but not in a cycle, as
	// jsonui.js evaluates them as getters that would never return.
	data := maps.Clone(b.data)
	const (
		evaluating = 1
		done       = 2
	)
	state := map[string]int{}
	var vars expr.Vars
	var value func(name string, chain []string) error
	value = func(name string, chain []string) error {
		switch state[name] {
		case done:
			return nil
		case evaluating:
			return fmt.Errorf("computed: %s read each other", strings.Join(append(chain, name), " → "))
		}
		state[name] = evaluating
		for _, dep := range exprs[name].Names() {
			if _, ok := exprs[dep]; ok {
				if err := value(dep, append(chain, name)); err != nil {
					return err
				}
			}
		}
		data[name] = exprs[name].Eval(vars)
		state[name] = done
		return nil
	}
	vars = expr.Data(data)
	for _, name := range slices.Sorted(maps.Keys(exprs)) {
		if err := value(name, nil); err != nil {
			return "", err
		}
	}
	b.data = data

	out, err := json.Marshal(exprs)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// checkNames checks, in strict mode, that an expression only reads names
// the panel has, in its data or computed values, so a typo is found when
// the panel is built rather than showing nothing. Members aren't checked,
// as the data may be filled in later, e.g. by a list the host loads.
func (b *panelBuilder) checkNames(e *expr.Expr) error {
	if b.opts.Trusted {
		return nil
	}
	for _, name := range e.Names() {
		if _, ok := b.data[name]; ok {
			continue
		}
		if _, ok := b.computedNames[name]; ok {
			continue
		}
		return fmt.Errorf("%q: data has no %q", e, name)
	}
	return nil
}

// isComputed reports whether a data path is, or is in, a computed value.
func (b *panelBuilder) isComputed(path string) bool {
	root, _, _ := strings.Cut(path, ".")
	_, ok := b.computedNames[root]
	return ok
}

// lookup resolves a data path for rendering. Paths in a computed value may
// not resolve yet, e.g. a member of an item found in a list the host loads
// later, and are rendered empty until Alpine evaluates them.
func (b *panelBuilder) lookup(path string) (any, error) {
	v, err := lookup(b.data, path)
	if err != nil && b.isComputed(path) {
		return nil, nil
	}
	return v, err
}

// writable checks that a path the panel writes to isn't a computed value,
// which can only be read.
func (b *panelBuilder) writable(path string) error {
	if b.isComputed(path) {
		return fmt.Errorf("%q is computed, so it can't be changed", path)
	}
	return nil
}

// actionWrites checks that the data paths an action writes to, into and
// busy and the path of the built-in set action, aren't computed values.
func (b *panelBuilder) actionWrites(name string, action map[string]any) error {
	for _, key := range writtenParams(name) {
		if path, ok := action[key].(string); ok {
			if err := b.writable(path); err != nil {
				return fmt.Errorf("action %q: %s %w", name, key, err)
			}
		}
	}
	return nil
}

// actionTemplates replaces the string params of an action whose
// placeholders hold expressions with their parsed templates, which
// jsonui.js fills in. Params whose placeholders are all plain data paths
// are kept as they are, and filled in from the text as before.
func (b *panelBuilder) actionTemplates(action map[string]any) error {
	for k, v := range action {
		if k == "action" {
			continue
		}
		if k == expr.TemplateKey {
			return fmt.Errorf("%q is reserved for templates", k)
		}
		out, err := b.templates(k, v)
		if err != nil {
			return err
		}
		action[k] = out
	}
	return nil
}

func (b *panelBuilder) templates(at string, v any) (any, error) {
	switch v := v.(type) {
	case string:
		if !strings.Contains(v, "{{") || expr.PathsOnly(v) {
			return v, nil
		}
		t, err := expr.ParseTemplate(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", at, err)
		}
		for _, e := range t.Exprs() {
			if err := b.checkNames(e); err != nil {
				return nil, fmt.Errorf("%s: %w", at, err)
			}
		}
		return t, nil
	case map[string]any:
		if _, ok := v[expr.TemplateKey]; ok {
			// Only templates parsed here may be filled in as such.
			return nil, fmt.Errorf("%s: %q is reserved for templates", at, expr.TemplateKey)
		}
		for k, item := range v {
			out, err := b.templates(at+"."+k, item)
			if err != nil {
				return nil, err
			}
			v[k] = out
		}
	case []any:
		for i, item := range v {
			out, err := b.templates(fmt.Sprintf("%s[%d]", at, i), item)
			if err != nil {
				return nil, err
			}
			v[i] = out
		}
	}
	return v, nil
}
