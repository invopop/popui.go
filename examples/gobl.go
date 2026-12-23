package examples

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/invopop/gobl"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/num"
	"github.com/invopop/gobl/org"
	"github.com/invopop/gobl/tax"
	"github.com/invopop/gobl/uuid"
)

// The console's invoices are GOBL documents from the Invopop docs, in
// gobl/, so the examples show real data.
//
//go:embed gobl/*.json
var goblFS embed.FS

// ConsoleDocument is one of the console's invoices: the GOBL envelope it
// lives in, and what the list shows of it.
type ConsoleDocument struct {
	// Slug names the document's page, under /examples/invoices/.
	Slug     string
	Envelope *gobl.Envelope
	Invoice  *bill.Invoice
	// State is where the document is in its workflow. The examples don't
	// run one, so each document is given a state.
	State string
	// Signed documents show a signature mark in the list.
	Signed bool
}

// Code is the invoice's series and code together, as the list shows it.
func (d *ConsoleDocument) Code() string {
	inv := d.Invoice
	if inv.Series == "" {
		return inv.Code.String()
	}
	if inv.Code == "" {
		return inv.Series.String()
	}
	return inv.Series.String() + "-" + inv.Code.String()
}

// Total is the payable amount with its currency, as "1,234.00 EUR".
func (d *ConsoleDocument) Total() string {
	inv := d.Invoice
	if inv.Totals == nil {
		return ""
	}
	return consoleAmount(inv.Totals.Payable) + " " + inv.Currency.String()
}

// consoleAmount formats an amount as the console does, with a comma
// between thousands and the currency's code after it rather than its
// symbol: "2,928.87".
func consoleAmount(a num.Amount) string {
	return num.Formatter{DecimalMark: ".", ThousandsSeparator: ","}.Amount(a)
}

// IssueDate is the invoice's issue date, as "2025-06-18".
func (d *ConsoleDocument) IssueDate() string {
	return d.Invoice.IssueDate.Time().Format("2006-01-02")
}

// Day is a day counted from the issue date, as the activity list heads
// its days: "Jun 18th, 2025".
func (d *ConsoleDocument) Day(offset int) string {
	return consoleDate(d.Invoice.IssueDate.Time().AddDate(0, 0, offset))
}

// Type is the invoice's type, "Standard" or "Credit note".
func (d *ConsoleDocument) Type() string {
	return goblKeyLabel(d.Invoice.Type.String())
}

// ShortDigest is the envelope's digest value, shortened to its first ten
// characters for the activity list.
func (d *ConsoleDocument) ShortDigest() string {
	if d.Envelope.Head == nil || d.Envelope.Head.Digest == nil {
		return ""
	}
	v := d.Envelope.Head.Digest.Value
	if len(v) > 10 {
		v = v[:10]
	}
	return v
}

// Regime is the invoice's tax regime, "ES".
func (d *ConsoleDocument) Regime() string { return d.Invoice.GetRegime().String() }

// Addons lists the invoice's addons, "es-verifactu-v1".
func (d *ConsoleDocument) Addons() string {
	var keys []string
	for _, k := range d.Invoice.GetAddons() {
		keys = append(keys, k.String())
	}
	return strings.Join(keys, ", ")
}

// consoleDate formats a date as the console's activity list does,
// "Jul 30th, 2025".
func consoleDate(t time.Time) string {
	day := t.Day()
	suffix := "th"
	switch {
	case day%100 >= 11 && day%100 <= 13:
	case day%10 == 1:
		suffix = "st"
	case day%10 == 2:
		suffix = "nd"
	case day%10 == 3:
		suffix = "rd"
	}
	return fmt.Sprintf("%s %d%s, %d", t.Month().String()[:3], day, suffix, t.Year())
}

// Supplier is the supplier's name.
func (d *ConsoleDocument) Supplier() string { return partyName(d.Invoice.Supplier) }

// Customer is the customer's name, or a dash for a simplified invoice
// without one.
func (d *ConsoleDocument) Customer() string { return partyName(d.Invoice.Customer) }

func partyName(p *org.Party) string {
	if p == nil || p.Name == "" {
		return "—"
	}
	return p.Name
}

// JSON is the envelope, as the console's code view shows it.
func (d *ConsoleDocument) JSON() string {
	out, err := json.MarshalIndent(d.Envelope, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(out)
}

// The states a document can be in. The examples run no workflow, so the
// states are given to the documents in turn, and the list shows every
// one.
const (
	consoleStatePaid  = "Paid"
	consoleStateSent  = "Sent"
	consoleStateDraft = "Draft"
	consoleStateError = "Error"
	consoleStateEmpty = "Empty"
)

var consoleStates = []string{
	consoleStatePaid, consoleStateSent, consoleStateDraft, consoleStatePaid, consoleStateError,
	consoleStateSent, consoleStateEmpty, consoleStatePaid, consoleStateDraft, consoleStateSent,
}

// ConsoleDocuments are the console's invoices, newest first.
func ConsoleDocuments() []*ConsoleDocument {
	return consoleDocuments
}

var consoleDocuments = loadConsoleDocuments()

// loadConsoleDocuments reads every invoice in gobl/ into an envelope, so
// each has an ID and a digest, and sorts them by issue date.
func loadConsoleDocuments() []*ConsoleDocument {
	entries, err := fs.ReadDir(goblFS, "gobl")
	if err != nil {
		panic(err)
	}
	var docs []*ConsoleDocument
	for _, e := range entries {
		data, err := goblFS.ReadFile(path.Join("gobl", e.Name()))
		if err != nil {
			panic(err)
		}
		obj, err := gobl.Parse(data)
		if err != nil {
			panic(fmt.Errorf("%s: %w", e.Name(), err))
		}
		inv, ok := obj.(*bill.Invoice)
		if !ok {
			panic(fmt.Errorf("%s: not an invoice", e.Name()))
		}
		env := gobl.NewEnvelope()
		if err := env.Insert(inv); err != nil {
			panic(fmt.Errorf("%s: %w", e.Name(), err))
		}
		docs = append(docs, &ConsoleDocument{
			Slug:     strings.TrimSuffix(e.Name(), ".json"),
			Envelope: env,
			Invoice:  inv,
		})
	}
	sort.SliceStable(docs, func(i, j int) bool {
		return docs[i].Invoice.IssueDate.Time().After(docs[j].Invoice.IssueDate.Time())
	})
	for i, d := range docs {
		d.State = consoleStates[i%len(consoleStates)]
		d.Signed = d.State != consoleStateDraft
	}
	return docs
}

// goblNode is a section of a GOBL document as the console shows it: the
// scalar fields of a struct as labelled rows, and its nested structs and
// lists as child sections.
type goblNode struct {
	Title    string
	Rows     []goblRow
	Children []*goblNode
}

// goblRow is one labelled value of a section.
type goblRow struct {
	Label string
	Value string
	// Mono values are amounts, dates and identifiers.
	Mono bool
}

// goblTree lays a document out as sections: the document's own fields
// first, then one section per nested struct or list, in the order the
// schema declares them.
func goblTree(title string, doc any) *goblNode {
	return goblStruct(title, reflect.ValueOf(doc))
}

var (
	stringerType = reflect.TypeFor[fmt.Stringer]()
	jsonType     = reflect.TypeFor[json.Marshaler]()
	keyType      = reflect.TypeFor[cbc.Key]()
	extType      = reflect.TypeFor[tax.Extensions]()
	uuidType     = reflect.TypeFor[uuid.UUID]()
)

// goblStruct walks a struct's fields in order.
func goblStruct(title string, v reflect.Value) *goblNode {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	n := &goblNode{Title: title}
	if v.Kind() != reflect.Struct {
		return n
	}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		fv := v.Field(i)
		if f.Anonymous && fv.Kind() == reflect.Struct {
			// Embedded structs contribute their fields to this section.
			if sub := goblStruct("", fv); sub != nil {
				n.Rows = append(n.Rows, sub.Rows...)
				n.Children = append(n.Children, sub.Children...)
			}
			continue
		}
		if fv.IsZero() {
			continue
		}
		label := goblLabel(f, name)
		n.add(label, fv)
	}
	return n
}

// add places a value under a section: scalars as rows, maps as rows per
// key, and structs and lists as child sections.
func (n *goblNode) add(label string, v reflect.Value) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Type() == extType {
		ext := v.Interface().(tax.Extensions)
		child := &goblNode{Title: label}
		for k, c := range ext.All() {
			child.Rows = append(child.Rows, goblRow{Label: k.String(), Value: c.String(), Mono: true})
		}
		n.Children = append(n.Children, child)
		return
	}
	if s, mono, ok := goblScalar(v); ok {
		n.Rows = append(n.Rows, goblRow{Label: label, Value: s, Mono: mono})
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		if child := goblStruct(label, v); child != nil && (len(child.Rows) > 0 || len(child.Children) > 0) {
			n.Children = append(n.Children, child)
		}
	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return
		}
		if s, mono, ok := goblScalar(v.Index(0)); ok {
			vals := []string{s}
			for i := 1; i < v.Len(); i++ {
				s, _, _ := goblScalar(v.Index(i))
				vals = append(vals, s)
			}
			n.Rows = append(n.Rows, goblRow{Label: label, Value: strings.Join(vals, ", "), Mono: mono})
			return
		}
		child := &goblNode{Title: label}
		for i := 0; i < v.Len(); i++ {
			item := goblStruct(fmt.Sprintf("#%d", i+1), v.Index(i))
			if item != nil {
				child.Children = append(child.Children, item)
			}
		}
		n.Children = append(n.Children, child)
	case reflect.Map:
		child := &goblNode{Title: label}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
		for _, k := range keys {
			s, mono, _ := goblScalar(v.MapIndex(k))
			child.Rows = append(child.Rows, goblRow{Label: fmt.Sprint(k), Value: s, Mono: mono})
		}
		n.Children = append(n.Children, child)
	}
}

// goblScalar formats a value that is shown on one row: strings, numbers,
// booleans, keys, and types that print themselves, such as amounts and
// dates. The second result says whether it is shown in the monospace face.
func goblScalar(v reflect.Value) (string, bool, bool) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return "", false, true
		}
		v = v.Elem()
	}
	t := v.Type()
	if t == keyType {
		return goblKeyLabel(v.String()), false, true
	}
	if t == uuidType {
		return v.String(), true, true
	}
	switch v.Kind() {
	case reflect.String:
		return v.String(), false, true
	case reflect.Bool:
		if v.Bool() {
			return "Yes", false, true
		}
		return "No", false, true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprint(v.Interface()), true, true
	case reflect.Struct:
		if t.Implements(stringerType) {
			return v.Interface().(fmt.Stringer).String(), true, true
		}
		if reflect.PointerTo(t).Implements(stringerType) && v.CanAddr() {
			return v.Addr().Interface().(fmt.Stringer).String(), true, true
		}
		// Dates and times marshal to a JSON string.
		if t.Implements(jsonType) {
			if b, err := v.Interface().(json.Marshaler).MarshalJSON(); err == nil && len(b) > 1 && b[0] == '"' {
				var s string
				if json.Unmarshal(b, &s) == nil {
					return s, true, true
				}
			}
		}
	}
	return "", false, false
}

// goblLabel is a field's title from its schema, or its JSON name in words.
func goblLabel(f reflect.StructField, jsonName string) string {
	for _, part := range strings.Split(f.Tag.Get("jsonschema"), ",") {
		if title, ok := strings.CutPrefix(part, "title="); ok {
			return title
		}
	}
	if jsonName == "" {
		jsonName = f.Name
	}
	jsonName = strings.TrimPrefix(jsonName, "$")
	return goblKeyLabel(jsonName)
}

// goblKeyLabel turns a key such as "credit-note" or "issue_date" into
// "Credit note".
func goblKeyLabel(key string) string {
	key = strings.NewReplacer("-", " ", "_", " ", "+", " + ").Replace(key)
	if key == "" {
		return key
	}
	return strings.ToUpper(key[:1]) + key[1:]
}
