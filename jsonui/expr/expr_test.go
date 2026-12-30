package expr_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/invopop/popui.go/jsonui/expr"
)

// The cases in testdata/cases.json are shared with jsonui.js, whose tests
// evaluate the trees Go writes to testdata/trees.json, so both evaluators
// give the same results. Run with -update after changing the cases.
var update = flag.Bool("update", false, "rewrite testdata/trees.json")

type cases struct {
	Data  map[string]any `json:"data"`
	Cases []struct {
		Src  string `json:"src"`
		Want any    `json:"want"`
	} `json:"cases"`
	Templates []struct {
		Src  string `json:"src"`
		Want string `json:"want"`
	} `json:"templates"`
	Errors []struct {
		Src   string `json:"src"`
		Error string `json:"error"`
		OK    bool   `json:"ok"`
	} `json:"errors"`
	TemplateErrors []struct {
		Src   string `json:"src"`
		Error string `json:"error"`
	} `json:"templateErrors"`
}

func load(t *testing.T) *cases {
	t.Helper()
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	c := new(cases)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // as jsonui decodes panel data
	if err := dec.Decode(c); err != nil {
		t.Fatal(err)
	}
	return c
}

// jsonEqual compares values by their JSON, so float64 results match the
// json.Number of the cases.
func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

func TestCases(t *testing.T) {
	c := load(t)
	trees := map[string]json.RawMessage{}
	for _, tc := range c.Cases {
		e, err := expr.Parse(tc.Src)
		if err != nil {
			t.Errorf("%s: %v", tc.Src, err)
			continue
		}
		if got := e.Eval(expr.Data(c.Data)); !jsonEqual(t, got, tc.Want) {
			t.Errorf("%s = %#v, want %v", tc.Src, got, tc.Want)
		}
		tree, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		trees[tc.Src] = tree
	}
	for _, tc := range c.Templates {
		tpl, err := expr.ParseTemplate(tc.Src)
		if err != nil {
			t.Errorf("%s: %v", tc.Src, err)
			continue
		}
		if got := tpl.Render(expr.Data(c.Data)); got != tc.Want {
			t.Errorf("%s = %q, want %q", tc.Src, got, tc.Want)
		}
		tree, err := json.Marshal(tpl)
		if err != nil {
			t.Fatal(err)
		}
		trees[tc.Src] = tree
	}
	out, err := treesJSON(trees)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile("testdata/trees.json", out, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	cur, err := os.ReadFile("testdata/trees.json")
	if err != nil || !bytes.Equal(cur, out) {
		t.Error("testdata/trees.json is out of date: run go test ./jsonui/expr -update")
	}
}

// treesJSON writes one tree to a line, in the order of their sources.
func treesJSON(trees map[string]json.RawMessage) ([]byte, error) {
	srcs := slices.Sorted(maps.Keys(trees))
	var b bytes.Buffer
	b.WriteString("{\n")
	for i, src := range srcs {
		k, err := json.Marshal(src)
		if err != nil {
			return nil, err
		}
		b.WriteString("\t" + string(k) + ": " + string(trees[src]))
		if i < len(srcs)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.Bytes(), nil
}

func TestErrors(t *testing.T) {
	c := load(t)
	for _, tc := range c.Errors {
		_, err := expr.Parse(tc.Src)
		switch {
		case tc.OK && err != nil:
			t.Errorf("%s: %v", tc.Src, err)
		case !tc.OK && err == nil:
			t.Errorf("%s: no error, want %q", tc.Src, tc.Error)
		case !tc.OK && err.Error() != tc.Error:
			t.Errorf("%s: error %q, want %q", tc.Src, err, tc.Error)
		}
	}
	for _, tc := range c.TemplateErrors {
		_, err := expr.ParseTemplate(tc.Src)
		if err == nil || err.Error() != tc.Error {
			t.Errorf("%s: error %v, want %q", tc.Src, err, tc.Error)
		}
	}
}

func TestLimits(t *testing.T) {
	if _, err := expr.Parse(strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40)); err == nil {
		t.Error("deep nesting parsed")
	}
	if _, err := expr.Parse(strings.Repeat("!", 40) + "a"); err == nil {
		t.Error("deep prefixes parsed")
	}
	if _, err := expr.Parse(strings.Repeat("a.", 40) + "b"); err == nil {
		t.Error("deep members parsed")
	}
	if _, err := expr.Parse("'" + strings.Repeat("x", expr.MaxLength) + "'"); err == nil {
		t.Error("long source parsed")
	}
	// Brackets start the parser's count again, so the finished tree is
	// checked too.
	grouped := "(" + strings.Repeat("a.", 31) + "b)" + strings.Repeat(".c", 32)
	if _, err := expr.Parse(grouped); err == nil || !strings.Contains(err.Error(), "nests more than 32 levels") {
		t.Errorf("grouped members: %v", err)
	}
	if _, err := expr.ParseTemplate("x {{ " + grouped + " }}"); err == nil {
		t.Error("grouped members parsed in a template")
	}
	if _, err := expr.Parse(strings.Repeat("a.", 31) + "b"); err != nil {
		t.Errorf("32 members: %v", err)
	}
	// A placeholder may hold MaxLength bytes besides its }}, and the parser
	// doesn't see any more of a longer one.
	fits := "'" + strings.Repeat("x", expr.MaxLength-2) + "'"
	if _, err := expr.ParseTemplate("{{" + fits + "}} and more"); err != nil {
		t.Errorf("placeholder at the limit: %v", err)
	}
	if _, err := expr.ParseTemplate("{{ " + fits + "}}"); err == nil {
		t.Error("placeholder over the limit parsed")
	}
	args := "{{count(" + strings.Repeat("0,", 1000) + "0)}}"
	if _, err := expr.ParseTemplate(args); err == nil || err.Error() != "placeholder is longer than 1000 characters at offset 2" {
		t.Errorf("long placeholder: %v", err)
	}
	if _, err := expr.ParseTemplate("{{ a + }}" + strings.Repeat("x", 2000)); err == nil || err.Error() != `unexpected "}" at offset 7` {
		t.Errorf("error before long text: %v", err)
	}
}

// stringLimitCases check expr.MaxString, counted in UTF-16 code units as
// JavaScript counts them, with the lengths of the results, or -1 for null.
// jsonui/tests/expr.test.cjs checks the same cases.
var stringLimitCases = []struct {
	src  string
	want int
}{
	{"half + half", expr.MaxString},
	{"half + half + 'y'", -1},
	{"astral + half", expr.MaxString},
	{"astral + half + 'y'", -1},
	{"join(halves, '')", expr.MaxString},
	{"join(halves)", -1},
	{"string(halves)", -1},
	{"upper(sharp)", -1},
	{"lower(sharp)", expr.MaxString/2 + 1},
	// trim never makes a string longer, so it isn't limited.
	{"trim(long)", expr.MaxString + 1},
}

func TestStringLimit(t *testing.T) {
	half := strings.Repeat("x", expr.MaxString/2)
	data := expr.Data(map[string]any{
		"half":   half,
		"astral": strings.Repeat("😀", expr.MaxString/4),
		"halves": []any{half, half},
		"sharp":  strings.Repeat("ß", expr.MaxString/2+1),
		"long":   strings.Repeat("x", expr.MaxString+1),
	})
	for _, tc := range stringLimitCases {
		got := -1
		if s, ok := expr.MustParse(tc.src).Eval(data).(string); ok {
			got = len(utf16.Encode([]rune(s)))
		}
		if got != tc.want {
			t.Errorf("%s: length %d, want %d", tc.src, got, tc.want)
		}
	}
}

func TestNamesAndPath(t *testing.T) {
	e := expr.MustParse("find(agents, 'id', config.agent).label ?? config.agent")
	if got := strings.Join(e.Names(), ","); got != "agents,config" {
		t.Errorf("names %q", got)
	}
	if _, ok := e.Path(); ok {
		t.Error("an expression is a path")
	}
	p, ok := expr.MustParse(" lines.0.total ").Path()
	if !ok || p != "lines.0.total" {
		t.Errorf("path %q %v", p, ok)
	}
	if _, ok := expr.MustParse("labels[config.agent]").Path(); ok {
		t.Error("a computed member is a path")
	}
}

func TestPathsOnly(t *testing.T) {
	for s, want := range map[string]bool{
		"Hello {{customer.name}}":      true,
		"{{ lines.0.total }}":          true,
		"plain":                        true,
		"{{labels[config.agent]}}":     false,
		"{{a}} and {{count(list)}}":    false,
		"{{ unclosed":                  false,
		"{{ find(a, 'id', b).label }}": false,
	} {
		if got := expr.PathsOnly(s); got != want {
			t.Errorf("PathsOnly(%q) = %v", s, got)
		}
	}
}

func TestTemplateJSON(t *testing.T) {
	tpl, err := expr.ParseTemplate("Runs {{ labels[config.agent] ?? '?' }}.")
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(tpl)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"$template":["Runs ",["??",["get",["var","labels"],["get",["var","config"],["v","agent"]]],["v","?"]],"."]}`
	if string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
}
