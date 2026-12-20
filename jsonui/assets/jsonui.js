// jsonui.js: runs the actions declared in jsonui panels.
//
// A node's "on" handlers render as `x-on:<event>="$actions([...], $event)"`, so the
// JSON only names actions and their params; the behaviour lives here and in
// whatever the host page registers:
//
//   popui.actions.register("save", ({ params, data, event, el }) => { ... });
//
// String params may reference the panel data with {{path}} placeholders,
// e.g. "Hello {{customer.name}}", resolved when the action runs. Placeholders
// with expressions, such as "{{find(agents, 'id', config.agent).label}}",
// are parsed in Go when the panel is built and arrive here as templates of
// expression trees, {"$template": [...]}, which evaluate below with the
// rules of the Go package jsonui/expr; nothing here parses panel source.
// A panel's "computed" values are expressions too, read like data.
// Two params work with every action:
//
//   into: data path to store the action's result in (skipped when the
//         action returns undefined, e.g. a cancelled file picker);
//   busy: data path set to true while the action runs.
//
// Form controls with a "model" show the error for their path, kept by
// panel in $errors. Errors come from validating the data against the
// schemas the panel was rendered with, using popuiValidate from popui.wasm, as it changes, and
// from actions that throw an error with an "errors" list, such as a host
// whose server rejected the data:
//
//   throw Object.assign(new Error("invalid config"), {
//     errors: [{ path: "config.to", message: "Not a verified address" }],
//   });
//
// The action list stops there, and each error shows until its field is
// changed or the action runs again. Errors from schemas only show once their field has been changed
// or left, or after the "validate" action, which stops the list while there
// are any.
(function () {
  "use strict";

  const popui = (window.popui = window.popui || {});
  const registry = new Map();

  // Paths only follow the data's own properties: through inherited ones
  // such as "toString" or "__proto__" they would reach objects shared with
  // the host page, like Object.prototype.
  // "in" comes first so Alpine's reactive proxies track a member that isn't
  // there yet, and anything reading it runs again once it's added.
  const own = (v, k) => v != null && typeof v === "object" && k in v && Object.hasOwn(v, k);

  const get = (obj, path) => path.split(".").reduce((v, k) => (own(v, k) ? v[k] : undefined), obj);

  const unsafeKeys = new Set(["__proto__", "prototype", "constructor"]);

  const set = (obj, path, value) => {
    const keys = String(path).split(".");
    if (keys.some((k) => unsafeKeys.has(k))) throw new Error(`[jsonui] unsafe data path "${path}"`);
    const last = keys.pop();
    const target = keys.reduce((v, k) => {
      if (!own(v, k)) throw new Error(`[jsonui] data has no "${path}"`);
      return v[k];
    }, obj);
    if (target == null || typeof target !== "object") throw new Error(`[jsonui] data has no "${path}"`);
    target[last] = value;
  };

  // busy flags stay true while any action using them runs, so overlapping
  // actions don't clear each other's flag. Counts are kept per data object
  // and path.
  const running = new WeakMap();
  const busy = (data, path, delta) => {
    if (!running.has(data)) running.set(data, new Map());
    const counts = running.get(data);
    const n = (counts.get(path) ?? 0) + delta;
    if (n > 0) counts.set(path, n);
    else counts.delete(path);
    set(data, path, n > 0);
  };

  // Expressions, as trees built by the Go package jsonui/expr. Each node is
  // a list of an operation and its operands; evaluate follows the rules of
  // expr.Eval exactly, and both are tested against jsonui/expr/testdata.
  // Operations on values of the wrong type give null rather than failing.
  const isNum = (v) => typeof v === "number";
  const isStr = (v) => typeof v === "string";
  // Lists and objects are written as JSON with their members sorted, as Go
  // writes them, so they show the same before and after Alpine starts.
  const canonical = (v) => {
    if (v == null) return "null";
    if (Array.isArray(v)) return "[" + v.map(canonical).join(",") + "]";
    if (typeof v === "object") return "{" + Object.keys(v).sort().map((k) => JSON.stringify(k) + ":" + canonical(v[k])).join(",") + "}";
    return JSON.stringify(v);
  };
  const display = (v) => (v == null ? "" : typeof v === "object" ? canonical(v) : String(v));
  // Results JSON can't hold, such as 1e308 * 10, are null.
  const finite = (n) => (Number.isFinite(n) ? n : null);
  // Values read from the data are null where missing, as are numbers Go
  // couldn't read either, such as 1e400.
  const read = (v) => (v === undefined || (isNum(v) && !Number.isFinite(v)) ? null : v);
  // Strings an expression builds are null past maxString characters, as
  // expr.MaxString says, so values building on each other can't exhaust
  // memory.
  const maxString = 1 << 16;
  const built = (s) => (s.length <= maxString ? s : null);
  const truthy = (v) => Boolean(v);
  const index = /^(0|[1-9]\d*)$/;
  const member = (obj, key) => {
    if (isNum(key)) key = String(key);
    if (!isStr(key) || unsafeKeys.has(key)) return null;
    if (Array.isArray(obj)) {
      if (key === "length") return obj.length;
      return index.test(key) && Number(key) < obj.length && own(obj, key) ? read(obj[key]) : null;
    }
    return own(obj, key) ? read(obj[key]) : null;
  };
  const equal = (a, b) => (a == null ? b == null : typeof a === "object" ? false : a === b);
  const itemField = (item, path) => path.split(".").reduce(member, item);
  const list = (f) => (args) => (Array.isArray(args[0]) && isStr(args[1]) ? f(...args) : null);
  const str = (f) => ([s]) => (isStr(s) ? f(s) : null);
  const numberText = /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/;
  const functions = {
    find: list((l, f, v) => l.find((item) => equal(itemField(item, f), v)) ?? null),
    filter: list((l, f, v) => l.filter((item) => equal(itemField(item, f), v))),
    map: list((l, f) => l.map((item) => itemField(item, f))),
    count: ([v]) => (Array.isArray(v) || isStr(v) ? v.length : v != null && typeof v === "object" ? Object.keys(v).length : null),
    join: ([l, sep = ", "]) => {
      if (!Array.isArray(l) || !isStr(sep)) return null;
      let n = sep.length * Math.max(l.length - 1, 0);
      const parts = [];
      for (const item of l) {
        const s = display(item);
        if ((n += s.length) > maxString) return null;
        parts.push(s);
      }
      return parts.join(sep);
    },
    contains: ([v, x]) => (Array.isArray(v) ? v.some((item) => equal(item, x)) : isStr(v) ? (isStr(x) ? v.includes(x) : null) : null),
    lower: str((s) => built(s.toLowerCase())),
    upper: str((s) => built(s.toUpperCase())),
    trim: str((s) => s.trim()),
    string: ([v]) => built(display(v)),
    number: ([v]) => {
      if (isNum(v)) return v;
      if (!isStr(v) || !numberText.test(v.trim())) return null;
      const n = Number(v.trim());
      return Number.isFinite(n) ? n : null;
    },
  };
  const arithmetic = {
    "-": (a, b) => finite(a - b),
    "*": (a, b) => finite(a * b),
    "/": (a, b) => (b === 0 ? null : finite(a / b)),
    "%": (a, b) => (b === 0 ? null : finite(a % b)),
  };
  const compare = { "<": (a, b) => a < b, "<=": (a, b) => a <= b, ">": (a, b) => a > b, ">=": (a, b) => a >= b };
  const evaluate = (node, data) => {
    const [op, ...args] = node;
    const ev = (n) => evaluate(n, data);
    switch (op) {
      case "v":
        return args[0];
      case "var":
        return unsafeKeys.has(args[0]) ? null : own(data, args[0]) ? read(data[args[0]]) : null;
      case "get":
        return member(ev(args[0]), ev(args[1]));
      case "call": {
        const fn = Object.hasOwn(functions, args[0]) ? functions[args[0]] : null;
        if (!fn) throw new Error(`[jsonui] unknown function "${args[0]}"`);
        return fn(args.slice(1).map(ev));
      }
      case "!":
        return !truthy(ev(args[0]));
      case "neg": {
        const v = ev(args[0]);
        return isNum(v) ? -v : null;
      }
      case "?:":
        return truthy(ev(args[0])) ? ev(args[1]) : ev(args[2]);
      case "&&":
        return truthy(ev(args[0])) && truthy(ev(args[1]));
      case "||":
        return truthy(ev(args[0])) || truthy(ev(args[1]));
      case "??":
        return ev(args[0]) ?? ev(args[1]);
    }
    const a = ev(args[0]);
    const b = ev(args[1]);
    switch (op) {
      case "==":
        return equal(a, b);
      case "!=":
        return !equal(a, b);
      case "+":
        if (isNum(a) && isNum(b)) return finite(a + b);
        if (!isStr(a) && !isStr(b)) return null;
        const x = display(a);
        const y = display(b);
        return x.length + y.length <= maxString ? x + y : null;
    }
    if (op in compare) return (isNum(a) && isNum(b)) || (isStr(a) && isStr(b)) ? compare[op](a, b) : false;
    if (op in arithmetic) return isNum(a) && isNum(b) ? arithmetic[op](a, b) : null;
    throw new Error(`[jsonui] unknown operator "${op}"`);
  };

  // A template's parts are text, as strings, and expressions, as trees.
  const templateKey = "$template";
  const isTemplate = (v) => v != null && typeof v === "object" && !Array.isArray(v) && Object.hasOwn(v, templateKey) && Array.isArray(v[templateKey]);
  const render = (parts, data) => parts.map((p) => (isStr(p) ? p : display(evaluate(p, data)))).join("");

  popui.expr = { evaluate, render };

  // Computed values are defined on the panel data as getters, which read
  // the data like any other path, follow it as it changes, and stay out of
  // its JSON, so snapshots, "dispatch" and validation never see them.
  //
  // While one is read, each value it reads is worked out once and kept
  // until the read ends, so values that read each other several times,
  // such as c2 = c1 + c1 and c3 = c2 + c2, take linear time rather than
  // exponential. Nothing is kept between reads, so they see changes.
  const computedData = new WeakSet();
  let reading = 0;
  let memo = null;
  const computedValue = (tree, data) => {
    if (memo?.has(tree)) return memo.get(tree);
    if (reading++ === 0) memo = new Map();
    try {
      const v = evaluate(tree, data);
      memo.set(tree, v);
      return v;
    } finally {
      if (--reading === 0) memo = null;
    }
  };
  const defineComputed = (root, data) => {
    if (!root || computedData.has(data)) return;
    const raw = root.getAttribute("x-jsonui-computed");
    if (!raw) return;
    computedData.add(data);
    for (const [name, tree] of Object.entries(JSON.parse(raw))) {
      if (unsafeKeys.has(name)) continue;
      Object.defineProperty(data, name, { get: () => computedValue(tree, data), enumerable: false, configurable: true });
    }
  };

  // interpolate replaces {{path}} placeholders in strings, and fills in
  // templates, recursively.
  const interpolate = (value, data) => {
    if (isTemplate(value)) return render(value[templateKey], data);
    if (typeof value === "string") {
      return value.replace(/\{\{\s*([\w$.]+)\s*\}\}/g, (_, p) => {
        const v = get(data, p);
        return v == null ? "" : typeof v === "object" ? JSON.stringify(v) : String(v);
      });
    }
    if (Array.isArray(value)) return value.map((v) => interpolate(v, data));
    if (value && typeof value === "object") {
      return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, interpolate(v, data)]));
    }
    return value;
  };

  // snapshot returns a plain copy of the reactive data.
  const snapshot = (data) => JSON.parse(JSON.stringify(data));

  // STOP is returned by an action to end the list it runs in.
  const STOP = Symbol("stop");

  popui.actions = {
    STOP,
    register(name, fn) {
      registry.set(name, fn);
    },
    has(name) {
      return registry.has(name);
    },
    // run executes a list of actions in order, awaiting async ones.
    async run(list, ctx) {
      for (const { action, into, busy: busyPath, ...params } of list ?? []) {
        const fn = registry.get(action);
        if (!fn) {
          console.error(`[jsonui] unknown action "${action}"`);
          return;
        }
        if (busyPath) busy(ctx.data, busyPath, 1);
        retried(ctx.el, action);
        try {
          const result = await fn({ ...ctx, params: interpolate(params, ctx.data), snapshot: () => snapshot(ctx.data) });
          if (result === STOP) return;
          if (into && result !== undefined) set(ctx.data, into, result);
        } catch (err) {
          if (!Array.isArray(err?.errors)) throw err;
          reported(ctx.el, action, err.errors);
          return;
        } finally {
          if (busyPath) busy(ctx.data, busyPath, -1);
        }
      }
    },
  };

  // Built-in actions.
  popui.actions.register("alert", ({ params }) => window.alert(params.message ?? ""));
  popui.actions.register("set", ({ params, data }) => set(data, params.path, params.value));
  popui.actions.register("reset", ({ el, data }) => {
    // The panel root's x-data is the original JSON object. Keys added
    // since are removed. Panels without data have no root and nothing
    // to reset.
    const root = el.closest("[data-popui-panel]");
    if (!root) return;
    const initial = JSON.parse(root.getAttribute("x-data"));
    for (const key of Object.keys(data)) if (!(key in initial)) delete data[key];
    Object.assign(data, initial);
    const s = Object.assign(errorState(root), freshErrors(root));
    // Validate now: restoring values that hadn't changed doesn't trigger the
    // validation that follows data changes.
    validate(root, s, data);
  });
  popui.actions.register("dispatch", ({ params, el, snapshot }) => {
    el.dispatchEvent(new CustomEvent(params.event, { bubbles: true, detail: params.detail ?? snapshot() }));
  });

  popui.actions.register("validate", ({ params, el, data }) => {
    const root = el.closest("[data-popui-panel]");
    if (!root) return;
    const s = errorState(root);
    validate(root, s, data);
    if (!params.silent) s.revealed = true;
    if (!s.checked || Object.keys(s.schema).length > 0) return STOP;
  });

  // Errors are kept for each panel root: those found by validating the
  // data against its schemas, those reported by actions, and which fields
  // have been touched, by path.
  const errors = new WeakMap();
  // freshErrors is the error state of a panel that hasn't been edited or
  // validated: panels without schemas are already checked.
  const freshErrors = (root) => ({ schema: {}, host: {}, reporter: undefined, touched: {}, revealed: false, checked: !root.getAttribute("x-jsonui-errors"), failure: "" });
  const errorState = (root) => {
    let s = errors.get(root);
    if (!s) {
      s = window.Alpine.reactive(freshErrors(root));
      errors.set(root, s);
    }
    return s;
  };

  // hostFailure is shown when an action reports errors without a message.
  const hostFailure = "Something went wrong. Please try again.";

  // reported shows the errors an action reported, replacing any reported
  // before. Errors without a path, or an empty list, are shown for the
  // whole panel, so the action never stops without saying why.
  const reported = (el, action, list) => {
    const root = el.closest("[data-popui-panel]");
    if (!root) return console.error("[jsonui] errors reported outside a panel", list);
    const host = {};
    for (const { path, message } of list) {
      const key = path ? String(path) : "";
      if (!(key in host)) host[key] = String(message || hostFailure);
    }
    if (list.length === 0) host[""] = hostFailure;
    Object.assign(errorState(root), { host, reporter: action });
  };

  // retried clears the errors an action reported when it runs again.
  const retried = (el, action) => {
    const root = el.closest("[data-popui-panel]");
    const s = root && errors.get(root);
    if (s?.reporter === action) Object.assign(s, { host: {}, reporter: undefined });
  };

  let unavailable = false;
  // validate updates the errors found in the data by the schemas the panel
  // was rendered with.
  // It needs popuiValidate from popui.wasm.
  const validate = (root, s, data) => {
    const schemas = root.getAttribute("x-jsonui-errors");
    if (!schemas) {
      Object.assign(s, { schema: {}, checked: true, failure: "" });
      return;
    }
    s.checked = false;
    if (typeof window.popuiValidate !== "function") {
      if (!unavailable) console.warn("[jsonui] popui.wasm isn't loaded, so data isn't validated");
      unavailable = true;
      s.failure = "Unable to validate this form. Please try again.";
      return;
    }
    try {
      const res = window.popuiValidate(schemas, JSON.stringify(data));
      if (res.error) throw new Error(res.error);
      const found = {};
      for (const { path, message } of res.errors ?? []) found[path] = message;
      Object.assign(s, { schema: found, checked: true, failure: "" });
    } catch (err) {
      console.error("[jsonui] validation failed", err);
      s.failure = "Unable to validate this form. Please try again.";
    }
  };

  // The $errors API for a panel. Errors reported by actions show as soon
  // as they're reported, those from schemas once their path is touched or
  // the panel validated.
  const errorsAPI = (root, s) => ({
    shown(path) {
      if (path in s.host) return s.host[path];
      return (s.revealed || s.touched[path]) && path in s.schema ? s.schema[path] : "";
    },
    get checked() {
      return s.checked;
    },
    get valid() {
      return s.checked && Object.keys(s.schema).length === 0;
    },
    // unplaced lists the shown errors no field is showing.
    unplaced() {
      const fields = new Set([...root.querySelectorAll("[data-jsonui-field]")].map((f) => f.dataset.jsonuiField));
      const paths = new Set([...Object.keys(s.host), ...Object.keys(s.schema)]);
      const list = [...paths]
        .filter((p) => !fields.has(p))
        .map((path) => ({ path, message: this.shown(path) }))
        .filter((e) => e.message);
      if (s.revealed && s.failure) list.push({ path: "", message: s.failure });
      return list;
    },
  });
  const noErrors = { shown: () => "", checked: true, valid: true, unplaced: () => [] };

  // field finds the path of the field an event came from.
  const field = (e) => e.target?.closest?.("[data-jsonui-field]")?.dataset.jsonuiField;

  // Actions work on the panel's own data, the x-data of its root, rather
  // than the merged scope at the element: components such as tabs add scopes
  // inside the panel, and the host page may have scopes around it.
  // Panels without data have no root and use the element's scope.
  const install = (Alpine) => {
    Alpine.magic("actions", (el) => (list, event) => {
      const root = el.closest("[data-popui-panel]");
      const data = root ? Alpine.closestDataStack(root)[0] : Alpine.$data(el);
      // x-init runs before x-jsonui-computed, so its actions define them.
      defineComputed(root, data);
      return popui.actions.run(list, { el, event, data });
    });

    Alpine.magic("errors", (el) => {
      const root = el.closest("[data-popui-panel]");
      return root ? errorsAPI(root, errorState(root)) : noErrors;
    });

    // x-jsonui-computed is rendered on the root of panels with computed
    // values, with their trees by name.
    Alpine.directive("jsonui-computed", (el) => defineComputed(el, Alpine.closestDataStack(el)[0]));

    // x-jsonui-errors is rendered on the root of panels with fields, with
    // the panel's schemas, if any. The data is validated shortly after it
    // changes, a field is touched when it's changed or left, and an error an
    // action reported clears when its field is changed.
    Alpine.directive("jsonui-errors", (el, _, { effect, cleanup }) => {
      const s = errorState(el);
      const data = Alpine.closestDataStack(el)[0];
      let timer;
      effect(() => {
        JSON.stringify(data); // depend on all of it
        if (el.getAttribute("x-jsonui-errors")) s.checked = false;
        clearTimeout(timer);
        timer = setTimeout(() => validate(el, s, data), 100);
      });
      const touch = (e) => {
        const path = field(e);
        if (path) s.touched[path] = true;
      };
      const edit = (e) => {
        const path = field(e);
        if (path && path in s.host) delete s.host[path];
      };
      el.addEventListener("focusout", touch);
      el.addEventListener("change", touch);
      el.addEventListener("input", edit);
      el.addEventListener("change", edit);
      cleanup(() => {
        clearTimeout(timer);
        el.removeEventListener("focusout", touch);
        el.removeEventListener("change", touch);
        el.removeEventListener("input", edit);
        el.removeEventListener("change", edit);
      });
    });
  };

  if (window.Alpine) install(window.Alpine);
  else document.addEventListener("alpine:init", () => install(window.Alpine));
})();
