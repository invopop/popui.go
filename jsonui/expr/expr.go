// Package expr implements the small expression language of JSON UI panels.
//
// Expressions compute a value from a panel's data, such as a step summary
// naming the agent chosen from a list:
//
//	find(agents, 'id', config.agent).label ?? config.agent
//
// They are pure: they read the data and return a value, and can't assign,
// call the page, loop or recurse, so a panel from another source can't do
// anything through them that its actions don't allow. Every function runs
// in a single pass over its arguments, so evaluation time is bounded by
// the size of the expression and of the data.
//
// Expressions are parsed and checked in Go when a panel is built, and
// rendered into the page as a tree (see Expr.MarshalJSON) that jsonui.js
// evaluates with the same rules as Eval. The browser never parses or runs
// panel source.
//
// # Syntax
//
//   - Literals: numbers (12, 0.5), strings in single or double quotes
//     ('es', "es"), true, false and null.
//   - Data: names are read from the panel data, e.g. config.agent. Members
//     are read with a dot, digits included (lines.0.total), or with
//     brackets and any expression (labels[config.agent]). A list's length
//     is its "length" member. Reading a member that isn't there gives null.
//   - Operators, from loosest to tightest: c ? a : b, ??, ||, &&, == and
//     !=, < <= > >=, + and -, * / %, and the prefixes ! and -.
//   - Calls to the functions listed in Functions.
//
// # Values
//
// Values are those of JSON: null, booleans, numbers, strings, lists and
// objects. Operators never fail: an operation on values of the wrong type
// gives null, so an expression can be guarded with ??.
//
//   - == and != compare null, booleans, numbers and strings by type and
//     value, without conversion: 1 == '1' is false. Lists and objects are
//     never equal.
//   - < <= > >= compare two numbers or two strings; anything else is false.
//   - + adds numbers, and joins text when either side is a string, with
//     null as "". - * / % take numbers; dividing by zero gives null.
//   - !, &&, || and the condition of ?: test whether a value is truthy, as
//     JavaScript does: null, false, 0 and "" are falsy, and everything else,
//     empty lists included, is truthy. && and || give true or false.
//   - a ?? b is a unless it's null.
package expr

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Limits keep expressions small enough to read and cheap to check.
const (
	// MaxLength is the most bytes an expression's source may have.
	MaxLength = 1000
	// MaxDepth is how deeply operators, calls and members may nest.
	MaxDepth = 32
	// MaxString is the most characters a string built by an expression,
	// by "+", join, lower, upper or string, may have; longer results are
	// null, so values that build on each other can't exhaust memory.
	// Characters are counted as JavaScript counts them, in UTF-16 code
	// units, so the browser gives the same results.
	MaxString = 1 << 16
)

// unsafeKeys are names that reach JavaScript object prototypes, so they
// can't be read even where the data could hold them.
var unsafeKeys = []string{"__proto__", "prototype", "constructor"}

// Function describes a function expressions can call.
type Function struct {
	// Name is how expressions call it.
	Name string
	// Min and Max are how many arguments it takes.
	Min, Max int
	// Signature and Doc describe it for the documentation.
	Signature string
	Doc       string
	call      func(args []any) any
}

// Functions lists what expressions can call. Arguments of the wrong type
// give null rather than an error. A field is the name of a member of each
// item, which may be a dotted path such as 'address.country'; items are
// compared with ==.
var Functions = []Function{
	{Name: "find", Min: 3, Max: 3, Signature: "find(list, field, value)", Doc: "The first item of the list whose field is the value, or null.", call: fnFind},
	{Name: "filter", Min: 3, Max: 3, Signature: "filter(list, field, value)", Doc: "The items of the list whose field is the value.", call: fnFilter},
	{Name: "map", Min: 2, Max: 2, Signature: "map(list, field)", Doc: "The field of every item of the list.", call: fnMap},
	{Name: "count", Min: 1, Max: 1, Signature: "count(value)", Doc: "The number of items in a list, members in an object or characters in a string.", call: fnCount},
	{Name: "join", Min: 1, Max: 2, Signature: "join(list, separator?)", Doc: "The items of the list as text, separated by \", \" or the separator.", call: fnJoin},
	{Name: "contains", Min: 2, Max: 2, Signature: "contains(list or string, value)", Doc: "Whether the list has an item equal to the value, or the string contains the value.", call: fnContains},
	{Name: "lower", Min: 1, Max: 1, Signature: "lower(string)", Doc: "The string in lower case.", call: strFn(func(s string) any { return built(lower(s)) })},
	{Name: "upper", Min: 1, Max: 1, Signature: "upper(string)", Doc: "The string in upper case.", call: strFn(func(s string) any { return built(upper(s)) })},
	{Name: "trim", Min: 1, Max: 1, Signature: "trim(string)", Doc: "The string without leading and trailing white space.", call: strFn(func(s string) any { return trim(s) })},
	{Name: "string", Min: 1, Max: 1, Signature: "string(value)", Doc: "The value as text, as a placeholder shows it.", call: func(a []any) any { return built(Display(a[0])) }},
	{Name: "number", Min: 1, Max: 1, Signature: "number(value)", Doc: "A number, or a string holding one such as '12.5', as a number; otherwise null.", call: fnNumber},
}

func function(name string) *Function {
	for i := range Functions {
		if Functions[i].Name == name {
			return &Functions[i]
		}
	}
	return nil
}

// Expr is a parsed expression.
type Expr struct {
	root *node
	src  string
}

// node is an operation of an expression's tree. Its JSON form is a list
// of the operation and its operands:
//
//	["v", value]            a literal
//	["var", name]           a name read from the data
//	["get", object, key]    a member of a value, key being an expression
//	["call", name, args...] a call to one of Functions
//	["!", a] ["neg", a]     prefix operators
//	["?:", c, a, b]         a condition
//	[op, a, b]              any other operator, e.g. ["??", a, b]
type node struct {
	op   string
	val  any // the literal, or the name of a var or call
	args []*node
}

func (n *node) MarshalJSON() ([]byte, error) {
	out := []any{n.op}
	switch n.op {
	case opLit, opVar, opCall:
		out = append(out, n.val)
	}
	for _, a := range n.args {
		out = append(out, a)
	}
	return json.Marshal(out)
}

const (
	opLit  = "v"
	opVar  = "var"
	opGet  = "get"
	opCall = "call"
	opNot  = "!"
	opNeg  = "neg"
	opCond = "?:"
)

// MarshalJSON writes the expression's tree, as jsonui.js evaluates it.
func (e *Expr) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.root)
}

// String returns the expression's source.
func (e *Expr) String() string {
	return e.src
}

// Names lists the names the expression reads from the data, in order and
// without repeats.
func (e *Expr) Names() []string {
	var names []string
	var walk func(n *node)
	walk = func(n *node) {
		if n.op == opVar {
			if s := n.val.(string); !slices.Contains(names, s) {
				names = append(names, s)
			}
		}
		for _, a := range n.args {
			walk(a)
		}
	}
	walk(e.root)
	return names
}

// Path returns the data path the expression reads when it's nothing more
// than one, such as "lines.0.total", and false otherwise.
func (e *Expr) Path() (string, bool) {
	var keys []string
	n := e.root
	for n.op == opGet {
		k := n.args[1]
		s, ok := k.val.(string)
		if k.op != opLit || !ok || !pathKey.MatchString(s) {
			return "", false
		}
		keys = append(keys, s)
		n = n.args[0]
	}
	if n.op != opVar {
		return "", false
	}
	keys = append(keys, n.val.(string))
	slices.Reverse(keys)
	return strings.Join(keys, "."), true
}

var pathKey = regexp.MustCompile(`^[\w$]+$`)

// Parse parses an expression.
func Parse(src string) (*Expr, error) {
	p := &parser{src: src}
	if len(src) > MaxLength {
		return nil, fmt.Errorf("expression is longer than %d characters", MaxLength)
	}
	n, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos < len(p.src) {
		return nil, p.errorf("unexpected %q", p.src[p.pos:])
	}
	if err := checkDepth(n, 0); err != nil {
		return nil, err
	}
	return &Expr{root: n, src: strings.TrimSpace(src)}, nil
}

// checkDepth checks a parsed tree nests no more than MaxDepth operators,
// calls and members, however they're written: the parser counts them as
// it goes, but brackets start its count again.
func checkDepth(n *node, pos int) error {
	if height(n) > MaxDepth {
		return &Error{Pos: pos, Msg: fmt.Sprintf("expression nests more than %d levels", MaxDepth)}
	}
	return nil
}

// height is how deeply a tree's operators, calls and members nest.
func height(n *node) int {
	h := 0
	for _, a := range n.args {
		h = max(h, height(a))
	}
	if n.op == opLit || n.op == opVar {
		return h
	}
	return h + 1
}

// MustParse parses an expression and panics if it can't.
func MustParse(src string) *Expr {
	e, err := Parse(src)
	if err != nil {
		panic(err)
	}
	return e
}

// parser is a recursive descent parser that reads tokens straight from
// the source.
type parser struct {
	src string
	pos int
}

// Error is a mistake in an expression's source.
type Error struct {
	// Pos is the byte offset in the source where it was found.
	Pos int
	Msg string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s at offset %d", e.Msg, e.Pos)
}

func (p *parser) errorf(format string, args ...any) error {
	return &Error{Pos: p.pos, Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) space() {
	for p.pos < len(p.src) && strings.IndexByte(" \t\r\n", p.src[p.pos]) >= 0 {
		p.pos++
	}
}

// accept consumes tok if it comes next.
func (p *parser) accept(tok string) bool {
	p.space()
	if !strings.HasPrefix(p.src[p.pos:], tok) {
		return false
	}
	// Don't read "=" of "==" as the end of something else, nor "?" of "??"
	// as a condition.
	rest := p.src[p.pos+len(tok):]
	switch tok {
	case "?":
		if strings.HasPrefix(rest, "?") {
			return false
		}
	case "<", ">", "!":
		if strings.HasPrefix(rest, "=") {
			return false
		}
	}
	p.pos += len(tok)
	return true
}

func (p *parser) expect(tok string) error {
	if !p.accept(tok) {
		return p.errorf("expected %q", tok)
	}
	return nil
}

// binary lists the binary operators by precedence, loosest first.
var binary = [][]string{
	{"??"},
	{"||"},
	{"&&"},
	{"==", "!="},
	{"<=", ">=", "<", ">"},
	{"+", "-"},
	{"*", "/", "%"},
}

func (p *parser) expression(depth int) (*node, error) {
	if depth > MaxDepth {
		return nil, p.errorf("expression nests more than %d levels", MaxDepth)
	}
	c, err := p.binary(0, depth)
	if err != nil {
		return nil, err
	}
	if !p.accept("?") {
		return c, nil
	}
	a, err := p.expression(depth + 1)
	if err != nil {
		return nil, err
	}
	if err := p.expect(":"); err != nil {
		return nil, err
	}
	b, err := p.expression(depth + 1)
	if err != nil {
		return nil, err
	}
	return &node{op: opCond, args: []*node{c, a, b}}, nil
}

func (p *parser) binary(level, depth int) (*node, error) {
	if level == len(binary) {
		return p.unary(depth)
	}
	left, err := p.binary(level+1, depth)
	if err != nil {
		return nil, err
	}
	for {
		op := ""
		for _, o := range binary[level] {
			if p.accept(o) {
				op = o
				break
			}
		}
		if op == "" {
			return left, nil
		}
		if depth++; depth > MaxDepth {
			return nil, p.errorf("expression nests more than %d levels", MaxDepth)
		}
		right, err := p.binary(level+1, depth)
		if err != nil {
			return nil, err
		}
		left = &node{op: op, args: []*node{left, right}}
	}
}

func (p *parser) unary(depth int) (*node, error) {
	if depth > MaxDepth {
		return nil, p.errorf("expression nests more than %d levels", MaxDepth)
	}
	for _, op := range []string{"!", "-"} {
		if p.accept(op) {
			a, err := p.unary(depth + 1)
			if err != nil {
				return nil, err
			}
			if op == "-" {
				op = opNeg
			}
			return &node{op: op, args: []*node{a}}, nil
		}
	}
	return p.postfix(depth)
}

func (p *parser) postfix(depth int) (*node, error) {
	n, err := p.primary(depth)
	if err != nil {
		return nil, err
	}
	for {
		switch {
		case p.accept("."):
			// Members after a dot are read as data path segments, so
			// "lines.0.total" works as it does in "bind".
			start := p.pos
			for p.pos < len(p.src) && isWord(p.src[p.pos]) {
				p.pos++
			}
			key := p.src[start:p.pos]
			if key == "" {
				return nil, p.errorf("expected a member name")
			}
			if slices.Contains(unsafeKeys, key) {
				p.pos = start
				return nil, p.errorf("%q can't be read", key)
			}
			n = &node{op: opGet, args: []*node{n, {op: opLit, val: key}}}
		case p.accept("["):
			k, err := p.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			if s, ok := k.val.(string); k.op == opLit && ok && slices.Contains(unsafeKeys, s) {
				return nil, p.errorf("%q can't be read", s)
			}
			if err := p.expect("]"); err != nil {
				return nil, err
			}
			n = &node{op: opGet, args: []*node{n, k}}
		default:
			return n, nil
		}
		if depth++; depth > MaxDepth {
			return nil, p.errorf("expression nests more than %d levels", MaxDepth)
		}
	}
}

func isWord(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func (p *parser) primary(depth int) (*node, error) {
	p.space()
	if p.pos >= len(p.src) {
		return nil, p.errorf("expected a value")
	}
	c := p.src[p.pos]
	switch {
	case c == '(':
		p.pos++
		n, err := p.expression(depth + 1)
		if err != nil {
			return nil, err
		}
		return n, p.expect(")")
	case c == '\'' || c == '"':
		return p.str(c)
	case c >= '0' && c <= '9' || c == '.' && p.pos+1 < len(p.src) && p.src[p.pos+1] >= '0' && p.src[p.pos+1] <= '9':
		return p.number()
	case isWord(c):
		start := p.pos
		for p.pos < len(p.src) && isWord(p.src[p.pos]) {
			p.pos++
		}
		name := p.src[start:p.pos]
		switch name {
		case "true":
			return &node{op: opLit, val: true}, nil
		case "false":
			return &node{op: opLit, val: false}, nil
		case "null":
			return &node{op: opLit, val: nil}, nil
		}
		if p.accept("(") {
			return p.call(name, start, depth)
		}
		if slices.Contains(unsafeKeys, name) {
			p.pos = start
			return nil, p.errorf("%q can't be read", name)
		}
		return &node{op: opVar, val: name}, nil
	}
	return nil, p.errorf("unexpected %q", string(c))
}

func (p *parser) call(name string, start, depth int) (*node, error) {
	f := function(name)
	if f == nil {
		p.pos = start
		return nil, p.errorf("unknown function %q", name)
	}
	n := &node{op: opCall, val: name}
	if !p.accept(")") {
		for {
			a, err := p.expression(depth + 1)
			if err != nil {
				return nil, err
			}
			n.args = append(n.args, a)
			if p.accept(")") {
				break
			}
			if err := p.expect(","); err != nil {
				return nil, err
			}
		}
	}
	if len(n.args) < f.Min || len(n.args) > f.Max {
		p.pos = start
		want := strconv.Itoa(f.Min)
		if f.Max != f.Min {
			want = fmt.Sprintf("%d to %d", f.Min, f.Max)
		}
		return nil, p.errorf("%s takes %s arguments, not %d", name, want, len(n.args))
	}
	return n, nil
}

var numberToken = regexp.MustCompile(`^(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?`)

func (p *parser) number() (*node, error) {
	tok := numberToken.FindString(p.src[p.pos:])
	f, err := strconv.ParseFloat(tok, 64)
	if err != nil || math.IsInf(f, 0) {
		return nil, p.errorf("invalid number %q", tok)
	}
	p.pos += len(tok)
	if p.pos < len(p.src) && isWord(p.src[p.pos]) {
		return nil, p.errorf("invalid number")
	}
	return &node{op: opLit, val: f}, nil
}

func (p *parser) str(quote byte) (*node, error) {
	start := p.pos
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == quote:
			p.pos++
			return &node{op: opLit, val: b.String()}, nil
		case c == '\\' && p.pos+1 < len(p.src):
			p.pos++
			switch e := p.src[p.pos]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '\\', '\'', '"':
				b.WriteByte(e)
			default:
				return nil, p.errorf("unknown escape \\%c", e)
			}
		default:
			b.WriteByte(c)
		}
		p.pos++
	}
	p.pos = start
	return nil, p.errorf("unterminated string")
}

// Vars resolves the names an expression reads, reporting false for those
// it doesn't have.
type Vars func(name string) (any, bool)

// Data resolves names from the members of a data object.
func Data(data map[string]any) Vars {
	return func(name string) (any, bool) {
		v, ok := data[name]
		return v, ok
	}
}

// Eval evaluates the expression with the names in vars. Names vars doesn't
// have are null. Values are those encoding/json decodes, json.Number
// included; numbers come back as float64.
func (e *Expr) Eval(vars Vars) any {
	return eval(e.root, vars)
}

func eval(n *node, vars Vars) any {
	switch n.op {
	case opLit:
		return n.val
	case opVar:
		v, _ := vars(n.val.(string))
		return normal(v)
	case opGet:
		return member(eval(n.args[0], vars), eval(n.args[1], vars))
	case opCall:
		args := make([]any, len(n.args))
		for i, a := range n.args {
			args[i] = eval(a, vars)
		}
		return function(n.val.(string)).call(args)
	}
	return evalOperator(n, vars)
}

// evalOperator evaluates the operators.
func evalOperator(n *node, vars Vars) any {
	switch n.op {
	case opNot:
		return !Truthy(eval(n.args[0], vars))
	case opNeg:
		if f, ok := eval(n.args[0], vars).(float64); ok {
			return -f
		}
		return nil
	case opCond:
		if Truthy(eval(n.args[0], vars)) {
			return eval(n.args[1], vars)
		}
		return eval(n.args[2], vars)
	case "&&":
		return Truthy(eval(n.args[0], vars)) && Truthy(eval(n.args[1], vars))
	case "||":
		return Truthy(eval(n.args[0], vars)) || Truthy(eval(n.args[1], vars))
	case "??":
		if v := eval(n.args[0], vars); v != nil {
			return v
		}
		return eval(n.args[1], vars)
	}
	return evalBinary(n.op, eval(n.args[0], vars), eval(n.args[1], vars))
}

// evalBinary applies the operators that take both their operands'
// values.
func evalBinary(op string, a, b any) any {
	switch op {
	case "==":
		return equal(a, b)
	case "!=":
		return !equal(a, b)
	case "<", "<=", ">", ">=":
		return compare(op, a, b)
	case "+":
		x, xok := a.(float64)
		y, yok := b.(float64)
		if xok && yok {
			return finite(x + y)
		}
		_, xs := a.(string)
		_, ys := b.(string)
		if xs || ys {
			da, db := Display(a), Display(b)
			if textLen(da)+textLen(db) > MaxString {
				return nil
			}
			return da + db
		}
		return nil
	}
	x, xok := a.(float64)
	y, yok := b.(float64)
	if !xok || !yok {
		return nil
	}
	switch op {
	case "-":
		return finite(x - y)
	case "*":
		return finite(x * y)
	case "/":
		if y == 0 {
			return nil
		}
		return finite(x / y)
	case "%":
		if y == 0 {
			return nil
		}
		return finite(math.Mod(x, y))
	}
	panic("expr: unknown operator " + op)
}

// finite gives null for results JSON can't hold, such as 1e308 * 10, so
// every number an expression gives can be shown and encoded.
func finite(f float64) any {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return nil
	}
	return f
}

// normal converts the numbers encoding/json may decode to float64, at the
// top level of a value; lists and objects are converted as they're read.
func normal(v any) any {
	switch v := v.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return nil
		}
		return f
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case float32:
		return float64(v)
	}
	return v
}

// member reads a member of a value: an object's own member, or a list's
// item at an index, or its length.
func member(obj, key any) any {
	switch o := obj.(type) {
	case map[string]any:
		k, ok := keyString(key)
		if !ok || slices.Contains(unsafeKeys, k) {
			return nil
		}
		return normal(o[k])
	case []any:
		k, ok := keyString(key)
		if !ok {
			return nil
		}
		if k == "length" {
			return float64(len(o))
		}
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || i >= len(o) || strconv.Itoa(i) != k {
			return nil
		}
		return normal(o[i])
	}
	return nil
}

// keyString converts a member key to the string JavaScript would use.
func keyString(key any) (string, bool) {
	switch k := key.(type) {
	case string:
		return k, true
	case float64:
		return formatNumber(k), true
	}
	return "", false
}

func equal(a, b any) bool {
	switch a := a.(type) {
	case nil:
		return b == nil
	case bool, float64, string:
		return a == b
	}
	return false
}

func compare(op string, a, b any) bool {
	var c int
	switch a := a.(type) {
	case float64:
		b, ok := b.(float64)
		if !ok {
			return false
		}
		c = cmpFloat(a, b)
	case string:
		b, ok := b.(string)
		if !ok {
			return false
		}
		// JavaScript compares strings by UTF-16 code units.
		c = slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
	default:
		return false
	}
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	}
	return c >= 0
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Truthy reports whether a value counts as true, as JavaScript decides:
// null, false, 0 and "" don't, and everything else does.
func Truthy(v any) bool {
	switch v := normal(v).(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0 && !math.IsNaN(v)
	case string:
		return v != ""
	}
	return true
}

// Display formats a value as text, as placeholders show it: null as "",
// strings as they are, numbers as JavaScript writes them, and lists and
// objects as JSON.
func Display(v any) string {
	switch v := normal(v).(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return formatNumber(v)
	default:
		var b strings.Builder
		writeJSON(&b, v)
		return b.String()
	}
}

// writeJSON writes a value as JSON the way jsonui.js does, so lists and
// objects show the same before and after Alpine starts: members sorted by
// their names' UTF-16 code units, as JavaScript sorts, and strings escaped
// as JSON.stringify escapes them. Go's encoding/json would also escape <,
// > and &, and U+2028 and U+2029.
func writeJSON(b *strings.Builder, v any) {
	switch v := normal(v).(type) {
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case float64:
		b.WriteString(formatNumber(v))
	case string:
		quote(b, v)
	case []any:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, item)
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(x, y string) int {
			return slices.Compare(utf16.Encode([]rune(x)), utf16.Encode([]rune(y)))
		})
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			quote(b, k)
			b.WriteByte(':')
			writeJSON(b, v[k])
		}
		b.WriteByte('}')
	default:
		b.WriteString("null")
	}
}

// quote writes a JSON string as JSON.stringify does.
func quote(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// formatNumber writes a number as JavaScript's String does.
func formatNumber(f float64) string {
	if f == 0 {
		return "0" // and not "-0"
	}
	if a := math.Abs(f); a >= 1e21 || a < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		sign := exp[0]
		exp = strings.TrimLeft(exp[1:], "0")
		return mant + "e" + string(sign) + exp
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// field reads a field of an item: a member, or a dotted path of members.
func field(item any, path string) any {
	for k := range strings.SplitSeq(path, ".") {
		item = member(item, k)
	}
	return item
}

func fnFind(a []any) any {
	list, ok := a[0].([]any)
	f, fok := a[1].(string)
	if !ok || !fok {
		return nil
	}
	for _, item := range list {
		if equal(field(item, f), a[2]) {
			return normal(item)
		}
	}
	return nil
}

func fnFilter(a []any) any {
	list, ok := a[0].([]any)
	f, fok := a[1].(string)
	if !ok || !fok {
		return nil
	}
	out := []any{}
	for _, item := range list {
		if equal(field(item, f), a[2]) {
			out = append(out, item)
		}
	}
	return out
}

func fnMap(a []any) any {
	list, ok := a[0].([]any)
	f, fok := a[1].(string)
	if !ok || !fok {
		return nil
	}
	out := make([]any, len(list))
	for i, item := range list {
		out[i] = field(item, f)
	}
	return out
}

func fnCount(a []any) any {
	switch v := a[0].(type) {
	case []any:
		return float64(len(v))
	case map[string]any:
		return float64(len(v))
	case string:
		return float64(textLen(v))
	}
	return nil
}

func fnJoin(a []any) any {
	list, ok := a[0].([]any)
	if !ok {
		return nil
	}
	sep := ", "
	if len(a) > 1 {
		s, ok := a[1].(string)
		if !ok {
			return nil
		}
		sep = s
	}
	parts := make([]string, len(list))
	n := textLen(sep) * max(len(list)-1, 0)
	for i, item := range list {
		parts[i] = Display(item)
		if n += textLen(parts[i]); n > MaxString {
			return nil
		}
	}
	return strings.Join(parts, sep)
}

func fnContains(a []any) any {
	switch v := a[0].(type) {
	case []any:
		for _, item := range v {
			if equal(normal(item), a[1]) {
				return true
			}
		}
		return false
	case string:
		s, ok := a[1].(string)
		if !ok {
			return nil
		}
		return strings.Contains(v, s)
	}
	return nil
}

// Strings are converted as JavaScript converts them, so values don't
// change when Alpine starts: lower and upper use Unicode's full case
// mappings, such as ß to SS, and trim removes JavaScript's white space.
func lower(s string) string { return cases.Lower(language.Und).String(s) }
func upper(s string) string { return cases.Upper(language.Und).String(s) }
func trim(s string) string  { return strings.TrimFunc(s, jsSpace) }

// jsSpace reports whether JavaScript's trim removes a character: its
// WhiteSpace and LineTerminator characters.
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func strFn(fn func(string) any) func([]any) any {
	return func(a []any) any {
		s, ok := a[0].(string)
		if !ok {
			return nil
		}
		return fn(s)
	}
}

// textLen is the length of a string as JavaScript counts it, in UTF-16
// code units.
func textLen(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// built is a string an expression built, or null if it's longer than
// MaxString.
func built(s string) any {
	if textLen(s) > MaxString {
		return nil
	}
	return s
}

var numberText = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

func fnNumber(a []any) any {
	switch v := a[0].(type) {
	case float64:
		return v
	case string:
		s := trim(v)
		if !numberText.MatchString(s) {
			return nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsInf(f, 0) {
			return nil
		}
		return f
	}
	return nil
}
