const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { test } = require("node:test");
const { runInNewContext } = require("node:vm");

// Expressions are parsed in Go; jsonui/expr/testdata holds the cases and
// the trees Go built for them, so this checks that jsonui.js evaluates
// each tree to what Go's evaluator gives.
const testdata = `${__dirname}/../expr/testdata`;
const cases = JSON.parse(readFileSync(`${testdata}/cases.json`, "utf8"));
const trees = JSON.parse(readFileSync(`${testdata}/trees.json`, "utf8"));

function load() {
  const magic = {};
  const directives = {};
  const window = {
    Alpine: {
      reactive: (s) => s,
      magic: (name, fn) => { magic[name] = fn; },
      directive: (name, fn) => { directives[name] = fn; },
      closestDataStack: (el) => [el.data],
    },
  };
  runInNewContext(readFileSync(`${__dirname}/../assets/jsonui.js`, "utf8"), {
    window,
    console: { warn() {}, error() {} },
    setTimeout() {},
    clearTimeout() {},
  });
  return { window, magic, directives };
}

// Results are compared through JSON, as values built in another context
// have other prototypes.
const same = (got, want, msg) => assert.equal(JSON.stringify(got), JSON.stringify(want), msg);

test("expressions evaluate as in Go", () => {
  const { window } = load();
  for (const { src, want } of cases.cases) {
    assert.ok(trees[src], `no tree for ${src}: run go test ./jsonui/expr -update`);
    same(window.popui.expr.evaluate(trees[src], cases.data), want, src);
  }
});

test("templates render as in Go", () => {
  const { window } = load();
  for (const { src, want } of cases.templates) {
    assert.equal(window.popui.expr.render(trees[src].$template, cases.data), want, src);
  }
});

test("expressions don't reach prototypes or globals", () => {
  const { window } = load();
  const { evaluate } = window.popui.expr;
  const data = { o: {}, l: [] };
  // Trees are built in Go, which rejects these names, but the evaluator
  // doesn't rely on it.
  assert.equal(evaluate(["var", "__proto__"], data), null);
  assert.equal(evaluate(["get", ["var", "o"], ["v", "constructor"]], data), null);
  assert.equal(evaluate(["get", ["var", "o"], ["v", "toString"]], data), null);
  assert.equal(evaluate(["get", ["var", "l"], ["v", "map"]], data), null);
  assert.equal(evaluate(["var", "window"], data), null);
  assert.throws(() => evaluate(["call", "constructor"], data), /unknown function/);
  assert.throws(() => evaluate(["call", "eval", ["v", "1"]], data), /unknown function/);
});

test("strings stop at the limit Go has", () => {
  const { window } = load();
  const { evaluate } = window.popui.expr;
  // As TestStringLimit in jsonui/expr, with the trees Go builds for them.
  const max = 1 << 16;
  const half = "x".repeat(max / 2);
  const data = { half, astral: "😀".repeat(max / 4), halves: [half, half], sharp: "ß".repeat(max / 2 + 1), long: "x".repeat(max + 1) };
  const v = (name) => ["var", name];
  const cases = [
    [["+", v("half"), v("half")], max],
    [["+", ["+", v("half"), v("half")], ["v", "y"]], -1],
    [["+", v("astral"), v("half")], max],
    [["+", ["+", v("astral"), v("half")], ["v", "y"]], -1],
    [["call", "join", v("halves"), ["v", ""]], max],
    [["call", "join", v("halves")], -1],
    [["call", "string", v("halves")], -1],
    [["call", "upper", v("sharp")], -1],
    [["call", "lower", v("sharp")], max / 2 + 1],
    [["call", "trim", v("long")], max + 1],
  ];
  for (const [tree, want] of cases) {
    const got = evaluate(tree, data);
    assert.equal(got === null ? -1 : got.length, want, JSON.stringify(tree));
  }
});

test("reads give null for inherited list items and numbers JSON can't hold", () => {
  const { window } = load();
  const { evaluate } = window.popui.expr;
  const lines = [];
  lines.length = 1;
  Object.setPrototypeOf(lines, Object.assign(Object.create(Array.prototype), { 0: "inherited" }));
  const data = { lines, n: Infinity, o: { n: -Infinity }, l: [NaN] };
  assert.equal(evaluate(["get", ["var", "lines"], ["v", 0]], data), null);
  assert.equal(evaluate(["??", ["var", "n"], ["v", 0]], data), 0);
  assert.equal(evaluate(["??", ["get", ["var", "o"], ["v", "n"]], ["v", 0]], data), 0);
  assert.equal(evaluate(["??", ["get", ["var", "l"], ["v", 0]], ["v", 0]], data), 0);
});

test("action params fill in templates", async () => {
  const { window } = load();
  let got;
  window.popui.actions.register("step.update", ({ params }) => { got = params; });
  const data = { agents: [{ id: "a1", label: "Sales" }], config: { agent: "a1" } };
  await window.popui.actions.run([{
    action: "step.update",
    summary: { $template: ["Runs ", trees["find(agents, 'id', config.agent).label"]] },
    legacy: "{{config.agent}}",
  }], { el: { closest: () => null }, data });
  same(got, { summary: "Runs Sales", legacy: "a1" });
});

test("computed values read like data and stay out of its JSON", async () => {
  const { window, magic, directives } = load();
  const data = { agents: [{ id: "a1", label: "Sales" }, { id: "a2", label: "Purchases" }], config: { agent: "a1" } };
  const root = {
    data,
    getAttribute: (name) => name === "x-jsonui-computed" ? JSON.stringify({
      agent_label: trees["find(agents, 'id', config.agent).label"],
    }) : null,
    closest() { return this; },
  };
  directives["jsonui-computed"](root);
  assert.equal(data.agent_label, "Sales");
  data.config.agent = "a2";
  assert.equal(data.agent_label, "Purchases", "computed values follow the data");
  assert.equal(JSON.stringify(data).includes("agent_label"), false);

  let summary;
  window.popui.actions.register("step.update", ({ params }) => { summary = params.summary; });
  await magic.actions(root)([{ action: "step.update", summary: "{{agent_label}}" }]);
  assert.equal(summary, "Purchases");
});

test("actions define computed values before the directive runs", async () => {
  const { window, magic } = load();
  const data = { n: 2 };
  const root = {
    data,
    getAttribute: (name) => name === "x-jsonui-computed" ? JSON.stringify({ twice: ["*", ["var", "n"], ["v", 2]] }) : null,
    closest() { return this; },
  };
  let got;
  window.popui.actions.register("save", ({ params }) => { got = params.value; });
  await magic.actions(root)([{ action: "save", value: "{{twice}}" }]);
  assert.equal(got, "4");
});

test("computed values that read each other are worked out once a read", () => {
  const { directives } = load();
  let reads = 0;
  const data = {};
  Object.defineProperty(data, "n", { get: () => { reads++; return 1; }, enumerable: true });
  // c0 = n, and each further value adds the one before it to itself, so
  // without memoising c30 would read n over a billion times.
  const computed = { c0: ["var", "n"] };
  for (let i = 1; i <= 30; i++) computed[`c${i}`] = ["+", ["var", `c${i - 1}`], ["var", `c${i - 1}`]];
  const root = { data, getAttribute: (name) => name === "x-jsonui-computed" ? JSON.stringify(computed) : null, closest() { return this; } };
  directives["jsonui-computed"](root);
  assert.equal(data.c30, 2 ** 30);
  assert.equal(reads, 1);
  // Nothing is kept between reads, so changes are seen.
  assert.equal(data.c1, 2);
  assert.equal(reads, 2);
});

test("reads ask whether a member is there, so reactive proxies track it", () => {
  const { window } = load();
  const asked = [];
  const config = new Proxy({}, { has(target, key) { asked.push(key); return Reflect.has(target, key); } });
  assert.equal(window.popui.expr.evaluate(["??", ["get", ["var", "config"], ["v", "name"]], ["v", "missing"]], { config }), "missing");
  assert.deepEqual(asked, ["name"]);
});
