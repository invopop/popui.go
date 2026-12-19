package jsonui

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"testing"

	"github.com/invopop/popui.go/jsonui/expr"
)

// agentPanel is a workflow step's panel, whose summary names the agent
// chosen rather than its ID.
const agentPanel = `{
	"data": {"config": {"agent": "a2"}, "agents": [{"id": "a1", "label": "Sales"}, {"id": "a2", "label": "Purchases"}]},
	"computed": {
		"agent": "find(agents, 'id', config.agent)",
		"agent_label": "agent.label ?? config.agent",
		"chosen": "config.agent != ''"
	},
	"handlers": {
		"update": {"action": "step.update", "summary": "{{ find(agents, 'id', config.agent).label }}", "id": "{{config.agent}}"}
	},
	"components": [
		{"is": "select", "model": "config.agent", "on": {"change": "update"}, "children": [
			{"is": "option", "each": "agents", "bind": {"value": "item.id", "label": "item.label"}}
		]},
		{"is": "text", "show": "chosen", "bind": "agent_label"},
		{"is": "text", "bind": "agent.label"}
	]
}`

func renderPanel(t *testing.T, opts Options, doc string) string {
	t.Helper()
	out, err := render(t, opts, doc)
	if err != nil {
		t.Fatal(err)
	}
	return html.UnescapeString(out)
}

func TestActionTemplates(t *testing.T) {
	out := renderPanel(t, Options{Actions: []string{"step.update"}}, agentPanel)
	assertContains(t, out,
		// Expressions are rendered as trees for jsonui.js...
		`"summary":{"$template":[["get",["call","find",["var","agents"],["v","id"],["get",["var","config"],["v","agent"]]],["v","label"]]]}`,
		// ...and plain paths as they always were.
		`"id":"{{config.agent}}"`,
	)
}

func TestComputed(t *testing.T) {
	out := renderPanel(t, Options{Actions: []string{"step.update"}}, agentPanel)
	assertContains(t, out,
		`x-jsonui-computed="{"agent":["call","find"`,
		`"agent_label":["??",["get",["var","agent"],["v","label"]]`,
		// Values are worked out in Go for the first render...
		`<span x-text="agent_label">Purchases</span>`,
		// Paths into computed values, which may be null, read with ?.
		`<span x-text="(agent?.label ?? null)">Purchases</span>`,
		`<template x-if="chosen">`,
	)
	// ...and stay out of the data.
	if strings.Contains(out, `"agent_label":"`) {
		t.Errorf("computed value in the data:\n%s", out)
	}
}

func TestComputedNotYetLoaded(t *testing.T) {
	// The list is loaded later, so a member of the item found in it can't
	// be resolved yet, and is rendered empty.
	out := renderPanel(t, Options{}, `{
		"data": {"config": {"agent": "a2"}, "agents": []},
		"computed": {"agent": "find(agents, 'id', config.agent)"},
		"components": [{"is": "text", "bind": "agent.label"}]
	}`)
	assertContains(t, out, `<span x-text="(agent?.label ?? null)"></span>`)
}

func TestExpressionErrors(t *testing.T) {
	for name, tc := range map[string]struct{ doc, err string }{
		"unknown name": {
			`{"data": {"a": 1}, "handlers": {"h": {"action": "alert", "message": "{{ b + 1 }}"}}, "components": []}`,
			`handler "h": action "alert": message: "b + 1": data has no "b"`,
		},
		"syntax": {
			`{"data": {"a": 1}, "components": [{"is": "button", "on": {"click": {"action": "alert", "message": "{{ a + }}"}}}]}`,
			`button on: click: action "alert": message: unexpected "}" at offset 7`,
		},
		"unknown function": {
			`{"data": {"a": 1}, "computed": {"b": "eval(a)"}, "components": []}`,
			`computed b: unknown function "eval" at offset 0`,
		},
		"prototype": {
			`{"data": {"a": {}}, "computed": {"b": "a.constructor"}, "components": []}`,
			`computed b: "constructor" can't be read at offset 2`,
		},
		"computed name unknown": {
			`{"data": {"a": 1}, "computed": {"b": "c"}, "components": []}`,
			`computed b: "c": data has no "c"`,
		},
		"computed without data": {
			`{"computed": {"b": "1"}, "components": []}`,
			`computed: panel data must be set`,
		},
		"computed name taken": {
			`{"data": {"a": 1}, "computed": {"a": "1"}, "components": []}`,
			`computed a: the data already has "a"`,
		},
		"computed name": {
			`{"data": {"a": 1}, "computed": {"b.c": "1"}, "components": []}`,
			`computed: "b.c" must be a plain identifier`,
		},
		"computed item": {
			`{"data": {"a": 1}, "computed": {"item": "1"}, "components": []}`,
			`computed: "item" is the name of an "each" item`,
		},
		"cycle": {
			`{"data": {"a": 1}, "computed": {"b": "c + 1", "c": "b"}, "components": []}`,
			`computed: b → c → b read each other`,
		},
		"computed model": {
			`{"data": {"a": 1}, "computed": {"b": "a"}, "components": [{"is": "input", "model": "b"}]}`,
			`input model: "b" is computed, so it can't be changed`,
		},
		"computed set": {
			`{"data": {"a": 1}, "computed": {"b": "a"}, "init": {"action": "set", "path": "b", "value": 2}, "components": []}`,
			`init: action "set": path "b" is computed, so it can't be changed`,
		},
		"computed into": {
			`{"data": {"a": 1}, "computed": {"b": "a"}, "init": {"action": "alert", "message": "x", "into": "b.c"}, "components": []}`,
			`init: action "alert": into "b.c" is computed, so it can't be changed`,
		},
		"computed destroy": {
			`{"data": {"a": "alert(1)"}, "computed": {"destroy": "a"}, "components": []}`,
			`computed: "destroy" is run by Alpine as script`,
		},
		"computed magic": {
			`{"data": {"a": 1}, "computed": {"$errors": "a"}, "components": []}`,
			`computed: "$errors" starts with $, which Alpine keeps for its magics`,
		},
		"computed keyword": {
			`{"data": {"a": 1}, "computed": {"class": "a"}, "components": []}`,
			`computed: "class" is a JavaScript keyword or global`,
		},
		"data init": {
			`{"data": {"init": "alert(1)"}, "components": []}`,
			`panel data: "init" is run by Alpine as script, so it can't be a member of the data`,
		},
		"computed list item model": {
			`{"data": {"rows": [{"name": "a", "on": true}]}, "computed": {"active": "filter(rows, 'on', true)"},
				"components": [{"is": "ul", "children": [{"is": "li", "each": "active", "children": [{"is": "input", "model": "item.name"}]}]}]}`,
			`input model: "item.name" is in an item of a computed list, so it can't be changed`,
		},
		"nested computed list item model": {
			`{"data": {"rows": [{"tags": [{"name": "a"}]}]}, "computed": {"all": "rows"},
				"components": [{"is": "ul", "children": [{"is": "li", "each": "all", "children": [
					{"is": "ul", "children": [{"is": "li", "each": "item.tags", "children": [{"is": "input", "model": "item.name"}]}]}
				]}]}]}`,
			`input model: "item.name" is in an item of a computed list, so it can't be changed`,
		},
		"computed String": {
			`{"data": {"a": 1}, "computed": {"String": "a"}, "components": []}`,
			`computed: "String" is a JavaScript keyword or global`,
		},
		"set destroy": {
			`{"data": {"n": 1}, "init": {"action": "set", "path": "destroy", "value": "alert(1)"}, "components": []}`,
			`init: action "set": path "destroy" is run by Alpine as script, so it can't be changed`,
		},
		"into init": {
			`{"data": {"n": 1}, "init": {"action": "alert", "message": "x", "into": "init"}, "components": []}`,
			`init: action "alert": into "init" is run by Alpine as script, so it can't be changed`,
		},
		"data proto": {
			`{"data": {"__proto__": {"init": "alert(1)"}}, "components": []}`,
			`panel data: "__proto__" would set an object's prototype in the browser, so it can't be a member of the data`,
		},
		"nested data proto": {
			`{"data": {"a": [{"__proto__": {}}]}, "components": []}`,
			`panel data: "__proto__" would set an object's prototype in the browser, so it can't be a member of the data`,
		},
		"action proto": {
			`{"data": {"n": 1}, "init": {"action": "alert", "message": "x", "__proto__": {"into": "destroy"}}, "components": []}`,
			`init: action "alert": "__proto__" would set an object's prototype in the browser, so it can't be a member of an action`,
		},
		"nested action proto": {
			`{"data": {"n": 1}, "components": [{"is": "button", "on": {"click": {"action": "alert", "message": "x", "detail": {"__proto__": {}}}}}]}`,
			`button on: click: action "alert": "__proto__" would set an object's prototype in the browser, so it can't be a member of an action`,
		},
		"list index with zeros": {
			`{"data": {"l": ["x", "y"]}, "components": [{"is": "text", "bind": "l.01"}]}`,
			`text bind: data has no "l.01"`,
		},
		"reserved": {
			`{"data": {"a": 1}, "init": {"action": "alert", "message": "x", "detail": {"$template": ["x"]}}, "components": []}`,
			`init: action "alert": detail: "$template" is reserved for templates`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := render(t, Options{}, tc.doc)
			if err == nil || err.Error() != tc.err {
				t.Errorf("error %v, want %q", err, tc.err)
			}
		})
	}
}

func TestComputedLists(t *testing.T) {
	out := renderPanel(t, Options{}, `{
		"data": {"rows": [{"name": "a", "on": true}]},
		"computed": {"active": "filter(rows, 'on', true)"},
		"components": [
			{"is": "ul", "children": [{"is": "li", "each": "active", "children": [{"is": "text", "bind": "item.name"}]}]},
			{"is": "ul", "children": [{"is": "li", "each": "rows", "children": [{"is": "input", "model": "item.name"}]}]}
		]
	}`)
	assertContains(t, out,
		// A computed list may be null.
		`<template x-for="(item, index) in (active ?? [])">`,
		// Items of lists in the data can still be edited.
		`x-model="item.name"`,
	)
}

func TestComputedItems(t *testing.T) {
	out := renderPanel(t, Options{}, `{
		"data": {"rows": [{"agent": {"label": "a"}}, {}], "c": {"01": "zero one", "1": "one"}},
		"computed": {"agents": "map(rows, 'agent')", "cc": "c"},
		"components": [
			{"is": "ul", "children": [{"is": "li", "each": "agents", "show": {"item.label": [null]}, "children": [{"is": "text", "bind": "item.label"}]}]},
			{"is": "text", "bind": "cc.01"},
			{"is": "text", "bind": "c.01"}
		]
	}`)
	assertContains(t, out,
		// Items of a computed list may be null, and missing members are
		// null, as they are in expressions.
		`x-text="(item?.label ?? null)"`,
		`[null].includes((item?.label ?? null))`,
		// Digits that aren't a list index are object members.
		`<span x-text="(cc?.['01'] ?? null)">zero one</span>`,
		`<span x-text="c['01']">zero one</span>`,
	)
}

// computedPanel is the JSON of a panel with data, computed values and
// components.
func computedPanel(data map[string]any, defs map[string]string, components ...any) string {
	raw, _ := json.Marshal(map[string]any{"data": data, "computed": defs, "components": append([]any{}, components...)})
	return string(raw)
}

func TestComputedChain(t *testing.T) {
	defs := map[string]string{"c0": "n"}
	for i := 1; i <= expr.MaxDepth; i++ {
		defs[fmt.Sprintf("c%d", i)] = fmt.Sprintf("c%d", i-1)
	}
	doc := func(defs map[string]string) string { return computedPanel(map[string]any{"n": 1}, defs) }
	_, err := render(t, Options{}, doc(defs))
	want := fmt.Sprintf("computed: c%d reads values that read each other more than %d deep", expr.MaxDepth, expr.MaxDepth)
	if err == nil || err.Error() != want {
		t.Errorf("error %v, want %q", err, want)
	}
	delete(defs, fmt.Sprintf("c%d", expr.MaxDepth))
	if _, err := render(t, Options{}, doc(defs)); err != nil {
		t.Error(err)
	}
}

func TestComputedStringLimit(t *testing.T) {
	// Values doubling each other stop at expr.MaxString.
	defs := map[string]string{"c0": "'xxxxxxxx'"}
	for i := 1; i <= 16; i++ {
		defs[fmt.Sprintf("c%d", i)] = fmt.Sprintf("c%d + c%d", i-1, i-1)
	}
	out := renderPanel(t, Options{}, computedPanel(map[string]any{}, defs,
		map[string]any{"is": "text", "bind": "c13"}, map[string]any{"is": "text", "bind": "c16"}))
	assertContains(t, out, `<span x-text="c13">`+strings.Repeat("x", expr.MaxString)+`</span>`, `<span x-text="c16"></span>`)
}

func TestComputedCount(t *testing.T) {
	defs := map[string]string{}
	for i := range MaxComputed + 1 {
		defs[fmt.Sprintf("c%d", i)] = "n"
	}
	_, err := render(t, Options{}, computedPanel(map[string]any{"n": 1}, defs))
	if want := "computed: a panel may have at most 64 values"; err == nil || err.Error() != want {
		t.Errorf("error %v, want %q", err, want)
	}
}

func TestTrustedDataHooks(t *testing.T) {
	// Trusted panels may run script anyway.
	if _, err := render(t, Options{Trusted: true}, `{"data": {"init": "load()"}, "components": []}`); err != nil {
		t.Fatal(err)
	}
}

func TestTrustedExpressionNames(t *testing.T) {
	// Trusted panels may read names the data doesn't have yet, as they may
	// use Alpine expressions anyway.
	_, err := render(t, Options{Trusted: true}, `{"data": {"a": 1}, "computed": {"b": "c ?? a"}, "components": []}`)
	if err != nil {
		t.Fatal(err)
	}
}
