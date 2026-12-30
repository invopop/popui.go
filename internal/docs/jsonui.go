package docs

import (
	"context"
	"io"

	"github.com/a-h/templ"
	"github.com/invopop/popui.go/jsonui"
)

// jsonuiDetailsExample is a data-driven card: every value comes from "data"
// through "bind".
const jsonuiDetailsExample = `{
  "data": {
    "invoice": {
      "code": "INV-2026-0142",
      "issued": "Issued 27 Oct 2026",
      "status": "Sent",
      "customer": "Sample Consumer S.A.",
      "total": "€1,815.00"
    }
  },
  "components": [
    {
      "is": "card",
      "children": [
        { "is": "card_header", "bind": { "title": "invoice.code", "subtitle": "invoice.issued" } },
        {
          "is": "card_content",
          "children": [
            {
              "is": "details",
              "children": [
                { "is": "detail", "props": { "label": "Status" }, "bind": { "value": "invoice.status" } },
                { "is": "detail", "props": { "label": "Customer" }, "bind": { "value": "invoice.customer" } },
                { "is": "detail", "props": { "label": "Total" }, "bind": { "value": "invoice.total" } }
              ]
            }
          ]
        }
      ]
    }
  ]
}`

// jsonuiFormExample binds form controls to the data with "model" and runs
// built-in actions from "on", one of them through a named handler.
const jsonuiFormExample = `{
  "data": { "customer": { "name": "Acme S.L.", "email": "billing@acme.com", "einvoice": true } },
  "handlers": {
    "save": { "action": "alert", "message": "Saving {{customer.name}} <{{customer.email}}>" }
  },
  "components": [
    {
      "is": "form",
      "on": { "submit.prevent": "save" },
      "children": [
        { "is": "input", "props": { "name": "name", "label": "Legal name" }, "model": "customer.name" },
        { "is": "input", "props": { "name": "email", "type": "email", "label": "Email" }, "model": "customer.email" },
        { "is": "checkbox", "props": { "name": "einvoice", "variant": "switch", "label": "Send e-invoices" }, "model": "customer.einvoice" },
        { "is": "description", "children": [{ "is": "text", "text": "Hello, " }, { "is": "text", "bind": "customer.name" }] },
        {
          "is": "button_group",
          "props": { "align": "right" },
          "children": [
            { "is": "button", "props": { "variant": "secondary", "type": "button" }, "on": { "click": { "action": "reset" } }, "children": [{ "is": "text", "text": "Reset" }] },
            { "is": "button", "children": [{ "is": "text", "text": "Save" }] }
          ]
        }
      ]
    }
  ]
}`

// jsonuiExpressionsExample works out a quote from the data with computed
// values, which follow the data as it's edited.
const jsonuiExpressionsExample = `{
  "data": {
    "plan": "pro",
    "seats": 3,
    "plans": [
      { "id": "starter", "name": "Starter", "price": 10 },
      { "id": "pro", "name": "Pro", "price": 25 }
    ]
  },
  "computed": {
    "chosen": "find(plans, 'id', plan)",
    "total": "(chosen.price ?? 0) * (number(seats) ?? 0)",
    "summary": "chosen ? chosen.name + ' for ' + seats + ' seats: €' + total + ' a month' : 'Choose a plan'",
    "large": "total >= 100"
  },
  "components": [
    {
      "is": "form",
      "on": { "submit.prevent": { "action": "alert", "message": "Ordering {{ chosen.name }} ({{ count(plans) }} plans available)" } },
      "children": [
        {
          "is": "select",
          "props": { "label": "Plan" },
          "model": "plan",
          "children": [{ "is": "option", "each": "plans", "bind": { "value": "item.id", "label": "item.name" } }]
        },
        { "is": "input", "props": { "label": "Seats", "type": "number" }, "model": "seats" },
        { "is": "description", "children": [{ "is": "text", "bind": "summary" }] },
        { "is": "description", "show": "large", "children": [{ "is": "text", "text": "Ask us about volume pricing." }] },
        { "is": "button_group", "props": { "align": "right" }, "children": [{ "is": "button", "children": [{ "is": "text", "text": "Order" }] }] }
      ]
    }
  ]
}`

// jsonuiSummaryExample names the item chosen from a list in a param, by
// looking it up with an expression.
const jsonuiSummaryExample = `{
  "data": { "config": { "agent": "" }, "agents": [] },
  "handlers": {
    "load": { "action": "app.request", "path": "/agents", "into": "agents" },
    "update": {
      "action": "step.update",
      "summary": "{{ find(agents, 'id', config.agent).label ?? config.agent }}"
    }
  },
  "init": "load",
  "components": [
    {
      "is": "select",
      "props": { "label": "Agent" },
      "model": "config.agent",
      "on": { "change": "update" },
      "children": [{ "is": "option", "each": "agents", "bind": { "value": "item.id", "label": "item.label" } }]
    }
  ]
}`

const jsonuiGoExample = `import "github.com/invopop/popui.go/jsonui"

// Strict by default: only the built-in actions plus the ones listed here.
opts := jsonui.Options{
	Actions: append(jsonui.BuiltinActions, "ui.notify"),
}

// Render writes the HTML for a panel straight to a response...
if err := opts.Render(ctx, body, w); err != nil {
	return err // invalid or unsafe panels are rejected with an error
}

// ...or Build returns a templ.Component to use inside other templates.
c, err := opts.Build(body)`

const jsonuiAssetsExample = `// jsonui.js runs the actions panels reference, and must be on the page
// alongside PopUI's own assets and Alpine.js.
e.StaticFS("/_jsonui", echo.MustSubFS(jsonui.Assets, "assets"))
// <script src="/_jsonui/jsonui.js"></script>`

const jsonuiListsExample = `{
  "data": {
    "config": { "connection_id": "" },
    "connections": [],
    "loading": { "connections": false }
  },
  "handlers": {
    "load": { "action": "app.request", "path": "/connections", "into": "connections", "busy": "loading.connections" }
  },
  "init": "load",
  "components": [
    {
      "is": "select",
      "props": { "label": "Connection" },
      "model": "config.connection_id",
      "bind": { "disabled": "loading.connections" },
      "children": [
        { "is": "option", "props": { "value": "", "label": "Default" } },
        { "is": "option", "each": "connections", "bind": { "value": "item.id", "label": "item.name" } }
      ]
    },
    { "is": "p", "show": "loading.connections", "children": [{ "is": "text", "text": "Loading…" }] }
  ]
}`

const jsonuiSchemasExample = `{
  "config": {
    "type": "object",
    "required": ["to"],
    "properties": {
      "to": {
        "type": "string",
        "format": "email",
        "errorMessage": { "format": "Enter an email address" }
      },
      "format": { "enum": ["html", "text"] }
    }
  }
}`

const jsonuiValidationExample = `{
  "data": { "config": { "to": "", "format": "html" } },
  "handlers": {
    "update": [{ "action": "validate", "silent": true }, { "action": "step.update" }]
  },
  "components": [
    { "is": "input", "model": "config.to", "props": { "label": "To" }, "on": { "change": "update" } },
    { "is": "select", "model": "config.format",
      "props": { "label": "Format", "options": [
        { "value": "html", "label": "HTML" },
        { "value": "text", "label": "Plain text" }
      ] },
      "on": { "change": "update" } }
  ]
}`

const jsonuiErrorsExample = `<script>
  // Errors a host action throws show on the fields with their paths.
  popui.actions.register("step.save", async ({ snapshot }) => {
    const res = await fetch("/config", { method: "PUT", body: JSON.stringify(snapshot().config) });
    if (res.status === 422) {
      const { errors } = await res.json(); // [{ path: "config.to", message: "…" }]
      throw Object.assign(new Error("invalid config"), { errors });
    }
  });
</script>`

const jsonuiValidatorExample = `// Schemas are kept with the data they describe, apart from any panel.
var schemas map[string]json.RawMessage
if err := json.Unmarshal(schemasJSON, &schemas); err != nil {
	return err
}
// Build the validator once, and reuse it.
v, err := jsonui.NewValidator(schemas)
if err != nil {
	return err
}

// Panels that edit the data validate it as it changes...
opts := jsonui.Options{Validator: v}
if err := opts.Render(ctx, panel, w); err != nil {
	return err
}

// ...and the app checks it again when it's saved. Data is JSON with each
// schema's value at its path, e.g. {"config": {...}} with the config.
errs, err := v.ValidateJSON(data)
if err != nil {
	return err
}
for _, e := range errs {
	fmt.Println(e.Path, e.Message) // config.to Enter an email address
}`

const jsonuiActionsExample = `<script src="/_jsonui/jsonui.js"></script>
<script>
  // Host actions receive the interpolated params, the panel's reactive
  // data, a snapshot() of it, the DOM event and the element.
  popui.actions.register("ui.notify", ({ params }) => showToast(params.message));

  // An action's return value is stored at its "into" path, and its "busy"
  // path is true while a promise it returns is pending.
  popui.actions.register("asset.choose", ({ params }) => chooseFile(params.accept));
</script>`

const jsonuiBrowserExample = `<link rel="stylesheet" href="https://assets.invopop.com/popui/v0.75.0/popui.css">
<script src="https://assets.invopop.com/popui/v0.75.0/popui.js"></script>
<script src="https://assets.invopop.com/popui/v0.75.0/jsonui.js"></script>
<script src="https://cdn.jsdelivr.net/npm/alpinejs@3.15.0/dist/cdn.min.js" defer></script>
<script src="https://assets.invopop.com/popui/v0.75.0/wasm_exec.js"></script>
<script type="module">
  const go = new Go();
  const ready = new Promise((r) => addEventListener("popui:ready", r, { once: true }));
  const wasm = fetch("https://assets.invopop.com/popui/v0.75.0/popui.wasm");
  const { instance } = await WebAssembly.instantiateStreaming(wasm, go.importObject);
  go.run(instance);
  await ready;

  const { html, error } = popuiRender(JSON.stringify(doc), {
    actions: ["alert", "set", "reset", "dispatch", "ui.notify"],
    schemas, // optional: data paths mapped to JSON Schemas, as an object or JSON
  });
  if (error) throw new Error(error);
  document.getElementById("app").innerHTML = html; // Alpine initialises it
</script>`

// jsonuiRender renders a docs example panel with the default, strict
// options, so the examples also show what strict mode accepts.
func jsonuiRender(doc string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		return jsonui.Options{}.Render(ctx, []byte(doc), w)
	})
}
