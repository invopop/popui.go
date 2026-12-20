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
	if len(defs) > MaxComputed {
		return "", fmt.Errorf("computed: a panel may have at most %d values", MaxComputed)
	}
	exprs := make(map[string]*expr.Expr, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		switch {
		case !identifier.MatchString(name) || slices.Contains(unsafeKeys, name):
			return "", fmt.Errorf("computed: %q must be a plain identifier", name)
		case name == loopItem || name == loopIndex:
			return "", fmt.Errorf("computed: %q is the name of an \"each\" item", name)
		case strings.HasPrefix(name, "$"):
			return "", fmt.Errorf("computed: %q starts with $, which Alpine keeps for its magics", name)
		case slices.Contains(alpineHooks, name):
			return "", fmt.Errorf("computed: %q is run by Alpine as script", name)
		case slices.Contains(reservedNames, name):
			return "", fmt.Errorf("computed: %q is a JavaScript keyword or global", name)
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
	// jsonui.js evaluates them as getters that would never return, nor in
	// a chain longer than expr.MaxDepth, as each getter reads the next
	// within its own evaluation.
	data := maps.Clone(b.data)
	const (
		evaluating = 1
		done       = 2
	)
	state := map[string]int{}
	depth := map[string]int{} // the longest chain of values each reads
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
		depth[name] = 1
		for _, dep := range exprs[name].Names() {
			if _, ok := exprs[dep]; ok {
				if err := value(dep, append(chain, name)); err != nil {
					return err
				}
				depth[name] = max(depth[name], depth[dep]+1)
			}
		}
		if depth[name] > expr.MaxDepth {
			return fmt.Errorf("computed: %s reads values that read each other more than %d deep", name, expr.MaxDepth)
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

// MaxComputed is the most computed values a panel may have. With
// expr.MaxString, it bounds the memory their values take while the panel
// is rendered.
const MaxComputed = 64

// alpineHooks are the members of an x-data object that Alpine runs when
// the component starts and is removed: a string there is evaluated as
// JavaScript, so neither the data nor computed values may have them.
var alpineHooks = []string{"init", "destroy"}

// reservedNames can't name computed values, as Alpine expressions would
// read them as JavaScript rather than as the value, or as the bindings
// the panel renders use them, such as String.
var reservedNames = []string{
	"arguments", "await", "break", "case", "catch", "class", "const", "continue",
	"debugger", "default", "delete", "do", "else", "enum", "eval", "export",
	"extends", "false", "finally", "for", "function", "if", "implements",
	"import", "in", "Infinity", "instanceof", "interface", "let", "NaN", "new",
	"null", "package", "private", "protected", "public", "return", "static",
	"String", "super", "switch", "this", "throw", "true", "try", "typeof", "undefined",
	"var", "void", "while", "with", "yield",
}

// ReservedNames lists the names computed values can't have, besides those
// starting with $ and the "each" item's: Alpine's hooks, and JavaScript's
// keywords and globals.
func ReservedNames() []string {
	return append(slices.Clone(alpineHooks), reservedNames...)
}

// checkDataKeys rejects, in strict mode, data with members Alpine would run
// as script when the panel starts or is removed, and data with a
// "__proto__" member, which sets an object's prototype in x-data, as it's
// read as a JavaScript object, so the panel could give the data such
// members without having them.
func (b *panelBuilder) checkDataKeys() error {
	if b.opts.Trusted || b.data == nil {
		return nil
	}
	for _, k := range alpineHooks {
		if _, ok := b.data[k]; ok {
			return fmt.Errorf("panel data: %q is run by Alpine as script, so it can't be a member of the data", k)
		}
	}
	if hasProto(b.data) {
		return errors.New(`panel data: "__proto__" would set an object's prototype in the browser, so it can't be a member of the data`)
	}
	return nil
}

// checkActionKeys rejects, in strict mode, actions with a "__proto__"
// member: their params are rendered as a JavaScript object literal too,
// where it would give the action params, such as into, that Go doesn't
// see.
func (b *panelBuilder) checkActionKeys(action map[string]any) error {
	if !b.opts.Trusted && hasProto(action) {
		return errors.New(`"__proto__" would set an object's prototype in the browser, so it can't be a member of an action`)
	}
	return nil
}

func hasProto(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		for k, item := range v {
			if k == "__proto__" || hasProto(item) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, hasProto)
	}
	return false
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
// which can only be read, nor an item of a computed list, whose items may
// be those of another list in the data, nor, in strict mode, a member of
// the data that Alpine would run as script.
func (b *panelBuilder) writable(path string) error {
	if !b.opts.Trusted && slices.Contains(alpineHooks, path) {
		return fmt.Errorf("%q is run by Alpine as script, so it can't be changed", path)
	}
	if b.isComputed(path) {
		return fmt.Errorf("%q is computed, so it can't be changed", path)
	}
	if b.itemPath(path) && b.inComputedLoop() {
		return fmt.Errorf("%q is in an item of a computed list, so it can't be changed", path)
	}
	return nil
}

// itemPath reports whether a path is relative to the current "each" item.
func (b *panelBuilder) itemPath(path string) bool {
	root, _, _ := strings.Cut(path, ".")
	return len(b.loops) > 0 && (root == loopItem || root == loopIndex)
}

// inComputedLoop reports whether the current "each" item comes from a
// computed value.
func (b *panelBuilder) inComputedLoop() bool {
	return len(b.computedLoops) > 0 && b.computedLoops[len(b.computedLoops)-1]
}

// readPath writes a data path as the Alpine expression that reads it. A
// computed value may be null, such as an item not found in a list, as may
// the items of a computed list, such as those map gives for items without
// the field, so paths into them read each member with ?., and give null,
// as expressions do, rather than throwing.
func (b *panelBuilder) readPath(path string) string {
	nullable := b.isComputed(path) || b.itemPath(path) && b.inComputedLoop()
	if !nullable || !dataPath.MatchString(path) || !strings.Contains(path, ".") {
		return alpinePath(path)
	}
	var out strings.Builder
	out.WriteByte('(')
	for i, key := range strings.Split(path, ".") {
		switch {
		case i == 0:
			out.WriteString(key)
		case identifier.MatchString(key):
			out.WriteString("?." + key)
		case arrayIndex.MatchString(key):
			out.WriteString("?.[" + key + "]")
		default:
			out.WriteString("?.['" + key + "']")
		}
	}
	out.WriteString(" ?? null)")
	return out.String()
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
