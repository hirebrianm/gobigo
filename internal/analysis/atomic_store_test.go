package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func atomicStoreExpectedAssumption() string {
	return "the import of sync/atomic was not loaded, so the model assumes the standard one-argument Store " +
		"signature of the field's atomic.Pointer type, a valid receiver and fixed Θ(1) work per pointer " +
		"store, and claims no latency and no synchronization guarantee"
}

// storeFile wraps the compiled baseline the store rule reads around one method: a
// local struct, a holder whose grouped declaration names a pointer to it second,
// and the method under test.
func storeFile(method string) string {
	return atomicLoadFile(`import a "sync/atomic"`,
		"type Item struct{ Name string }",
		"type Holder struct{ first, second a.Pointer[Item] }",
		method)
}

// These fixtures all store into h.second. Each target needs its own conditional bound.
func wantAtomicStoreChain(t *testing.T, report analysis.Report, src, caller string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func (h *Holder) "+caller)
	statement := wantResult(t, report, src, analysis.TargetStatement, "h.second.Store(v)")
	// The statement and the call of a bare call statement start at one position.
	call := atomicAddCallResult(t, report, src, "h.second.Store(v)")
	for _, result := range []analysis.Result{declaration, statement, call} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v: bound = %s, want %s\n  reason: %s", result.Kind, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != atomicStoreExpectedAssumption() {
			t.Errorf("%v: assumptions = %q, want the one modeled assumption", result.Kind, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v reports a measure the model does not prove", result.Kind)
		}
	}
}

// The second field of the grouped declaration must be identified as second, and the
// element the field names must be the one the parameter points to. The default import
// form is read here; TestAtomicStoreCoversAnImportAlias reads the alias form.
func TestAtomicStoreReport(t *testing.T) {
	const src = `package demo

import "sync/atomic"

type Item struct{ Name string }

type Holder struct{ first, second atomic.Pointer[Item] }

func (h *Holder) Set(v *Item) { h.second.Store(v) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantAtomicStoreChain(t, report, src, "Set")
	declaration := declarationOf(t, report, "Set")
	for _, evidence := range []string{
		"the declaration of Set is a non-generic method with one pointer receiver",
		"the field second is declared in this file as sync/atomic.Pointer[Item] behind the qualifier this file " +
			"imports as sync/atomic",
		"the parameter points to Item, the one local non-generic struct the field's atomic type names",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	statement := wantResult(t, report, src, analysis.TargetStatement, "h.second.Store(v)")
	if !contains(statement.Time.Evidence, "the receiver and the field are the checker's own objects") {
		t.Errorf("the statement's evidence does not state the field identity: %q", statement.Time.Evidence)
	}
	call := atomicAddCallResult(t, report, src, "h.second.Store(v)")
	for _, evidence := range []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			"sync/atomic",
		"the selection names second at the receiver's own field index, and its object is the field definition " +
			"this file declares as sync/atomic.Pointer[Item]",
		"the element the field's atomic type names and the element the one parameter points to are the same " +
			"local non-generic struct, resolved by the checker to one type name",
		"the call is Store with the parameter as its one argument and no ellipsis",
	} {
		if !contains(call.Time.Evidence, evidence) {
			t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
		}
	}
}

func TestAtomicStoreCoversAnImportAlias(t *testing.T) {
	src := atomicLoadFile(`import at "sync/atomic"`,
		"type Item struct{ Name string }",
		"type Holder struct{ first, second at.Pointer[Item] }",
		"func (h *Holder) Set(v *Item) { h.second.Store(v) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantAtomicStoreChain(t, report, src, "Set")
}

// The near misses all compile, so each refusal is the model's own. Every one
// declares its method on a receiver named h, so that anchor is the declaration
// whose bound the model refused.
func TestAtomicStoreRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			name: "a promoted field",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Inner struct{ y a.Pointer[Item] }",
				"type Holder struct{ Inner }",
				"func (h *Holder) Set(v *Item) { h.y.Store(v) }"),
			anchor: "h.y.Store(v)",
		},
		{
			// The lookalike compiles for real: it declares its own Store and the
			// struct holds one real atomic field beside it, so the refusal is the
			// field's declared type and nothing the compiler could say.
			name: "a local type with its own Store",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Mirror struct{ value *Item }",
				"func (m *Mirror) Store(v *Item) { m.value = v }",
				"type Holder struct{ y Mirror; z a.Pointer[Item] }",
				"func (h *Holder) Set(v *Item) { h.y.Store(v) }"),
			anchor: "h.y.Store(v)",
		},
		{
			name:   "a value receiver",
			src:    storeFile("func (h Holder) Set(v *Item) { h.second.Store(v) }"),
			anchor: "h.second.Store(v)",
		},
		{
			name: "an argument that is not the parameter",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"var fallback *Item",
				"func (h *Holder) Set(v *Item) { h.second.Store(fallback) }"),
			anchor: "h.second.Store(fallback)",
		},
		{
			// The argument is the first of the two parameters, so only the grouped
			// name list refuses this shape.
			name:   "grouped parameters",
			src:    storeFile("func (h *Holder) Set(one, two *Item) { h.second.Store(one) }"),
			anchor: "h.second.Store(one)",
		},
		{
			name:   "a second parameter",
			src:    storeFile("func (h *Holder) Set(v *Item, n int) { h.second.Store(v) }"),
			anchor: "h.second.Store(v)",
		},
		{
			// An alias denotes the same struct, but it is a different type name, so
			// the element the field names and the element the parameter names are
			// not one object.
			name: "an alias of the element type",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"type Entry = Item",
				"func (h *Holder) Set(v *Entry) { h.second.Store(v) }"),
			anchor: "h.second.Store(v)",
		},
		{
			// The alias is on the field's side here. The program is valid Go and the
			// alias denotes the same struct, but the field's atomic type names a
			// different type name than the one the parameter points to.
			name: "an alias in the field's type argument",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Entry = Item",
				"type Holder struct{ first, second a.Pointer[Entry] }",
				"func (h *Holder) Set(v *Item) { h.second.Store(v) }"),
			anchor: "h.second.Store(v)",
		},
		{
			name:   "a second statement",
			src:    storeFile("func (h *Holder) Set(v *Item) { h.second.Store(v); h.first.Store(v) }"),
			anchor: "h.second.Store(v)",
		},
		{
			name:   "another operation",
			src:    storeFile("func (h *Holder) Set(v *Item) { h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			// The blank name declares nothing a caller can name, so no invocation
			// of the store can bind to it and the model refuses it.
			name:   "a blank method name",
			src:    storeFile("func (h *Holder) _(v *Item) { h.second.Store(v) }"),
			anchor: "h.second.Store(v)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			call := atomicAddCallResult(t, report, tt.src, tt.anchor)
			wantUnknown(t, call, "not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (h "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused store")
			}
			if hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused store: %v", report.Limitations)
			}
		})
	}
}

// The two elements are different local structs, so the program is invalid Go: a
// Store of a *Other into an atomic.Pointer[Item] is not assignable. The isolated
// checker loads no signature to reject it against, so it may report nothing here,
// and the refusal rests on the model's own comparison of the two type names.
func TestAtomicStoreRefusesADistinctElement(t *testing.T) {
	const src = `package demo

import a "sync/atomic"

type Item struct{ Name string }

type Other struct{ Name string }

type Holder struct{ first, second a.Pointer[Item] }

func (h *Holder) Set(v *Other) { h.second.Store(v) }
`
	report, _ := analyzeSource(t, src)
	call := atomicAddCallResult(t, report, src, "h.second.Store(v)")
	wantUnknown(t, call, "not resolved to a supported operation")
	wantUnknown(t, wantResult(t, report, src, analysis.TargetFunction, "func (h "),
		"is not a supported constant-time")
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused store")
	}
}

// atomicStoreImportedExpectedAssumption is the store assumption with the one clause
// the imported element form adds: the element's package is unloaded too, so the
// model assumes the imported member is a valid type and the store is well typed.
func atomicStoreImportedExpectedAssumption() string {
	return atomicStoreExpectedAssumption() +
		". Additionally, the import of the element's package was not loaded either, so the model assumes " +
		"the imported member is a valid type and the store is well typed"
}

// wantAtomicImportedStoreChain is the store chain with the one assumption the
// imported element form adds.
func wantAtomicImportedStoreChain(t *testing.T, report analysis.Report, src, caller string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func (h *Holder) "+caller)
	statement := wantResult(t, report, src, analysis.TargetStatement, "h.second.Store(v)")
	// The statement and the call of a bare call statement start at one position.
	call := atomicAddCallResult(t, report, src, "h.second.Store(v)")
	for _, result := range []analysis.Result{declaration, statement, call} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v: bound = %s, want %s\n  reason: %s", result.Kind, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != atomicStoreImportedExpectedAssumption() {
			t.Errorf("%v: assumptions = %q, want the one imported-element assumption", result.Kind, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v reports a measure the model does not prove", result.Kind)
		}
	}
}

// The element may be one exported member of an imported package. The default
// import form is read here; TestAtomicStoreImportedElementCoversAnAlias reads the
// alias form. The evidence states what was checked — the one shared recorded
// qualifier binding and the exported member name — and never claims a resolved
// type, because the unloaded import leaves the member with none.
func TestAtomicStoreReportWithAnImportedElement(t *testing.T) {
	const src = `package demo

import (
	"bytes"
	"sync/atomic"
)

type Holder struct{ first, second atomic.Pointer[bytes.Buffer] }

func (h *Holder) Set(v *bytes.Buffer) { h.second.Store(v) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantAtomicImportedStoreChain(t, report, src, "Set")
	declaration := declarationOf(t, report, "Set")
	for _, evidence := range []string{
		"the field second is declared in this file as sync/atomic.Pointer[bytes.Buffer] behind the qualifier " +
			"this file imports as sync/atomic",
		"the one exported member of the package this file imports under the import path bytes that the " +
			"field's atomic type names",
		"matched by the one shared recorded qualifier binding and the exported member name rather than by a " +
			"resolved type",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	if contains(declaration.Time.Evidence, "the one local non-generic struct the field's atomic type names") {
		t.Errorf("the declaration's evidence claims a resolved local struct: %q", declaration.Time.Evidence)
	}
	call := atomicAddCallResult(t, report, src, "h.second.Store(v)")
	for _, evidence := range []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			"sync/atomic",
		"the same exported member of the package this file imports under the import path bytes",
		"the field side's qualifier resolves to that same binding by identity",
		"the import was never loaded, so no type was resolved for the member",
	} {
		if !contains(call.Time.Evidence, evidence) {
			t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
		}
	}
	if contains(call.Time.Evidence, "resolved by the checker to one type name") {
		t.Errorf("the call's evidence claims a resolved type: %q", call.Time.Evidence)
	}
}

func TestAtomicStoreImportedElementCoversAnAlias(t *testing.T) {
	src := atomicLoadFile(`import (
	a "sync/atomic"
	buf "bytes"
)`,
		"type Holder struct{ first, second a.Pointer[buf.Buffer] }",
		"func (h *Holder) Set(v *buf.Buffer) { h.second.Store(v) }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantAtomicImportedStoreChain(t, report, src, "Set")
	declaration := declarationOf(t, report, "Set")
	if !contains(declaration.Time.Evidence, "imports under the import path bytes") {
		t.Errorf("the declaration's evidence does not name the element's package: %q", declaration.Time.Evidence)
	}
}

// Two legal aliases of one package. Both programs compile, so each refusal is the
// model's own: the file binds the element's package twice, which the one
// unambiguous binding of the path refuses, and in the first fixture the two sides
// also resolve through two different import specifications.
func TestAtomicStoreImportedElementRefusesDuplicateImportAliases(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			// One alias per side: the two qualifiers are two different
			// import specifications of one path.
			name: "one alias on each side",
			src: atomicLoadFile(`import (
	a "sync/atomic"
	buf "bytes"
	b "bytes"
)`,
				"type Holder struct{ first, second a.Pointer[buf.Buffer] }",
				"func (h *Holder) Set(v *b.Buffer) { h.second.Store(v) }"),
		},
		{
			// The same alias on both sides, so the binding identity alone
			// would pass: the duplicate specification of the path is what
			// refuses.
			name: "the same alias on both sides",
			src: atomicLoadFile(`import (
	a "sync/atomic"
	buf "bytes"
	b "bytes"
)`,
				"var _ *b.Buffer",
				"type Holder struct{ first, second a.Pointer[buf.Buffer] }",
				"func (h *Holder) Set(v *buf.Buffer) { h.second.Store(v) }"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			call := atomicAddCallResult(t, report, tt.src, "h.second.Store(v)")
			wantUnknown(t, call, "not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (h "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused store")
			}
		})
	}
}

// None of these fixtures is valid Go: real compilation rejects each store, and
// the isolated checker loads no signature to reject it against, so it may report
// nothing here. Each refusal is the model's own check, kept apart from the near
// misses above, which all compile.
func TestAtomicStoreImportedElementRefusesInvalidPrograms(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			// The same member name from two different packages, so only the
			// recorded binding objects tell the two apart.
			name: "the same member name from different packages",
			src: atomicLoadFile(`import (
	"net/http"
	"net/rpc"
	"sync/atomic"
)`,
				"type Holder struct{ first, second atomic.Pointer[http.Client] }",
				"func (h *Holder) Set(v *rpc.Client) { h.second.Store(v) }"),
		},
		{
			// Two distinct types of one package.
			name: "distinct types of one package",
			src: atomicLoadFile(`import (
	"bytes"
	"sync/atomic"
)`,
				"type Holder struct{ first, second atomic.Pointer[bytes.Buffer] }",
				"func (h *Holder) Set(v *bytes.Reader) { h.second.Store(v) }"),
		},
		{
			// An unexported member is not reachable from another package.
			name: "an unexported imported member",
			src: atomicLoadFile(`import (
	"bytes"
	"sync/atomic"
)`,
				"type Holder struct{ first, second atomic.Pointer[bytes.buffer] }",
				"func (h *Holder) Set(v *bytes.buffer) { h.second.Store(v) }"),
		},
		{
			// A generic index over the member: the shape the model never
			// admits, whether or not the member is generic.
			name: "a generic element spelling",
			src: atomicLoadFile(`import (
	"bytes"
	"sync/atomic"
)`,
				"type Holder struct{ first, second atomic.Pointer[bytes.Buffer[int]] }",
				"func (h *Holder) Set(v *bytes.Buffer) { h.second.Store(v) }"),
		},
		{
			// A mixed spelling: the field names a local struct and the
			// parameter an imported member.
			name: "a mixed spelling",
			src: atomicLoadFile(`import (
	"bytes"
	a "sync/atomic"
)`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Set(v *bytes.Buffer) { h.second.Store(v) }"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			call := atomicAddCallResult(t, report, tt.src, "h.second.Store(v)")
			wantUnknown(t, call, "not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (h "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused store")
			}
		})
	}
}
