package main

import (
	"strings"

	"github.com/a-h/templ"
	"github.com/invopop/popui.go/examples"
)

// exampleRoute is an example page, served by `popui serve` at Path and
// written by `popui build` to Path + ".html" under the output folder.
type exampleRoute struct {
	Path      string
	Component templ.Component
}

// exampleRoutes lists the example pages. Both commands read it, so the
// served and the published site have the same pages.
//
// Pages are published as Path + ".html" rather than Path + "/index.html":
// Netlify serves "foo.html" at "/foo", without a trailing slash, so the
// wizard's relative links, such as "step-three" from
// /examples/wizard/step-two, resolve as they do on the local server.
var exampleRoutes = []exampleRoute{
	{"/examples/admin", examples.Admin()},
	{"/examples/console", examples.Console()},
	{"/examples/prose", examples.Prose()},
	{"/examples/stress", examples.Stress()},

	{"/examples/wizard", examples.Wizard()},
	{"/examples/wizard/start", examples.Wizard()},
	{"/examples/wizard/step-one", examples.WizardStepOne()},
	{"/examples/wizard/step-two", examples.WizardStepTwo()},
	{"/examples/wizard/step-three", examples.WizardStepThree()},
	{"/examples/wizard/step-four", examples.WizardStepFour()},
	{"/examples/wizard/confirm", examples.WizardConfirm()},
	{"/examples/wizard/success", examples.WizardSuccess()},
	{"/examples/wizard/error", examples.WizardError()},
}

// The console's invoices each have a page, linked from its list.
func init() {
	for _, d := range examples.ConsoleDocuments() {
		exampleRoutes = append(exampleRoutes, exampleRoute{"/examples/invoices/" + d.Slug, examples.ConsoleInvoice(d)})
	}
}

// file is the route's page in the published site, relative to its root.
func (r exampleRoute) file() string {
	return strings.TrimPrefix(r.Path, "/") + ".html"
}
