package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The imported callback fluent setter stores one callback parameter into one
// direct field whose declared type in this file is a zero-parameter function
// returning one exported member of an imported package, and returns the
// receiver. No import is ever loaded, so the member has no type on either
// side: the rule matches the one shared recorded qualifier binding and the
// exported member name, never a resolved type, and the bound is conditional on
// the copy of an existing function value and on the model's assumption that
// the member is a valid type and the assignment is well typed. The fixtures
// below are checked well typed before the rule is asked anything, and each
// near miss is either a real compiler refusal, pinned at its one operand, or
// the model's own, with the isolated checker reporting nothing against it.

// importedCallbackCopyAssumption is the copy assumption the imported callback
// form carries, worded as the analysis package words it for every callback
// proof.
func importedCallbackCopyAssumption() string {
	return "copying an already-created function value costs constant time independent of the " +
		"data the value captures, which this analysis assumes and cannot verify"
}

// importedCallbackImportAssumption is the import assumption the imported
// callback form carries, worded for the callback result: the shape's only
// pointer is the receiver's own, which is local, so the pointer form's wording
// — which names the pointer's package — does not fit this shape. The wording is
// stated here independently of the pointer form's helper, and is checked on
// both the method and the store.
func importedCallbackImportAssumption() string {
	return "the import of the callback result's package was not loaded, so the model " +
		"assumes the exported member denotes a valid type and the assignment is well typed, and claims no resolved " +
		"type for the member"
}

// wantImportedCallbackChain asserts the declaration and its assignment both
// take the conditional bound under the copy and import assumptions, with no
// foreign measure, that the receiver return keeps its own established bound,
// and the report says the modeled operation was classified.
func wantImportedCallbackChain(t *testing.T, report analysis.Report, src string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := declarationOf(t, report, "WithClock")
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.now = f")
	for _, result := range []analysis.Result{declaration, assign} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v: bound = %s, want %s\n  reason: %s", result.Kind, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 2 || got[0] != importedCallbackCopyAssumption() ||
			got[1] != importedCallbackImportAssumption() {
			t.Errorf("%v: assumptions = %q, want the copy and the import assumption", result.Kind, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v reports a measure the model does not prove", result.Kind)
		}
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return h")
	if got := describeBound(returned); got != establishedBound {
		t.Errorf("the receiver return: bound = %s, want %s\n  reason: %s", got, establishedBound, returned.Reason)
	}
	if len(returned.Time.Assumptions) != 0 {
		t.Errorf("the receiver return: assumptions = %q, want none", returned.Time.Assumptions)
	}
}

// TestImportedCallbackFluentSetterReport covers the positive shape: one direct
// field of a grouped declaration, one store of the parameter itself and one
// return of the receiver. The grouped declaration is the same shape the
// different-member refusal carries, so the accepted store rests on the same
// declaration shape as the refusal. The evidence states what was checked — the
// one shared recorded qualifier binding and the exported member name — and
// never claims a resolved type, because the unloaded import leaves the member
// with none.
func TestImportedCallbackFluentSetterReport(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct {
	first, now func() s.Reader
}

func (h *H) WithClock(f func() s.Reader) *H { h.now = f; return h }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantImportedCallbackChain(t, report, src)
	declaration := declarationOf(t, report, "WithClock")
	if carriesAForeignFact(declaration) {
		t.Errorf("the declaration carried foreign facts: %+v", declaration)
	}
	for _, evidence := range []string{
		"the entire body is one store and one return, and performs no other work",
		"the field now is declared in this file as a zero-parameter function returning Reader",
		"the one exported member of the package this file imports under the import path strings",
		"matched by the one shared recorded qualifier binding and the exported member name rather than by a " +
			"resolved type",
		"the store copies the existing function value itself and never invokes it",
		"the returned expression is the receiver itself",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	if contains(declaration.Time.Evidence, "resolved by the checker to one type name") {
		t.Errorf("the declaration's evidence claims a resolved type: %q", declaration.Time.Evidence)
	}
	if !strings.Contains(declaration.Reason, "return of the receiver") {
		t.Errorf("the declaration's reason does not name the receiver return: %q", declaration.Reason)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.now = f")
	if carriesAForeignFact(assign) {
		t.Errorf("the assignment carried foreign facts: %+v", assign)
	}
	if !contains(assign.Time.Evidence, "the store copies the existing function value itself and never invokes it") {
		t.Errorf("the assignment's evidence does not state the copy: %q", assign.Time.Evidence)
	}
	if !contains(assign.Time.Evidence, "the parameter's callback and the field declare the same one exported member Reader") {
		t.Errorf("the assignment's evidence does not state the one match: %q", assign.Time.Evidence)
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return h")
	if !strings.Contains(returned.Reason, "return of the receiver pointer") {
		t.Errorf("the return reason = %q, want it to name the receiver", returned.Reason)
	}
	for _, result := range []analysis.Result{declaration, assign, returned} {
		proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
		for _, forbidden := range setterForbidden {
			if strings.Contains(proof, forbidden) {
				t.Errorf("%v proof carries %q:\n%s", result.Kind, forbidden, proof)
			}
		}
	}
}

// TestImportedCallbackFluentSetterCoversTheDefaultImportForm reads the default
// import form, where the qualifier is the path's own final component.
func TestImportedCallbackFluentSetterCoversTheDefaultImportForm(t *testing.T) {
	const src = `package demo

import "strings"

type H struct{ now func() strings.Reader }

func (h *H) WithClock(f func() strings.Reader) *H { h.now = f; return h }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantImportedCallbackChain(t, report, src)
	declaration := declarationOf(t, report, "WithClock")
	if !contains(declaration.Time.Evidence, "imports under the import path strings") {
		t.Errorf("the declaration's evidence does not name the member's package: %q", declaration.Time.Evidence)
	}
}

// TestImportedCallbackFluentSetterRefusesShapesOutsideTheModel covers the
// well-typed near misses of the imported callback form. Each compiles for real,
// so each refusal is the model's own: the declaration keeps its unknown bound,
// the report earns no modeled-operation flag and the limitation never claims a
// modeled exception.
func TestImportedCallbackFluentSetterRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			// A named callback type is not the one explicit function spelling
			// the match reads, and callbackSignatureOf refuses the unresolved
			// member, so the ordinary admission never carries it either.
			name: "a named callback type",
			src: `package demo

import s "strings"

type Clock func() s.Reader

type H struct{ now Clock }

func (h *H) WithClock(f Clock) *H { h.now = f; return h }
`,
		},
		{
			name: "an aliased callback type",
			src: `package demo

import s "strings"

type Clock = func() s.Reader

type H struct{ now Clock }

func (h *H) WithClock(f Clock) *H { h.now = f; return h }
`,
		},
		{
			// The callback carries a parameter: the match reads zero-parameter
			// spellings only.
			name: "a callback with a parameter",
			src: `package demo

import s "strings"

type H struct{ now func(int) s.Reader }

func (h *H) WithClock(f func(int) s.Reader) *H { h.now = f; return h }
`,
		},
		{
			// The callback's result is named: the match reads one unnamed
			// result only.
			name: "a named callback result",
			src: `package demo

import s "strings"

type H struct{ now func() (reader s.Reader) }

func (h *H) WithClock(f func() (reader s.Reader)) *H { h.now = f; return h }
`,
		},
		{
			// The promoted field has a longer index path, so the direct-field
			// match refuses.
			name: "a promoted field",
			src: `package demo

import s "strings"

type Inner struct{ now func() s.Reader }

type H struct{ Inner }

func (h *H) WithClock(f func() s.Reader) *H { h.now = f; return h }
`,
		},
		{
			// A guard precedes the store: the fluent shape admits one store and
			// one return only.
			name: "a nil guard",
			src: `package demo

import s "strings"

type H struct{ now func() s.Reader }

func (h *H) WithClock(f func() s.Reader) *H { if f != nil { h.now = f }; return h }
`,
		},
		{
			// The returned object is another variable of the receiver's pointer
			// type, so it denotes something else.
			name: "a returned other pointer",
			src: `package demo

import s "strings"

type H struct{ now func() s.Reader }

var spare *H

func (h *H) WithClock(f func() s.Reader) *H { h.now = f; return spare }
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkFixtureClean(t, tt.src)
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "WithClock")
			if got := describeBound(declaration); got != boundUnknown {
				t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
			}
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused setter")
			}
			if hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused setter: %v", report.Limitations)
			}
		})
	}
}

// TestImportedCallbackFluentSetterRefusesADifferentMember covers the two
// distinct members of one package: the parameter's callback returns
// strings.Builder while the field's callback returns strings.Reader, behind a
// grouped field name. The real compiler rejects the assignment, pinned below at
// the one operand; the isolated checker loads no signature to reject it
// against, so it reports nothing here and the refusal is the model's own member
// match, never a comparison of the two unresolved result types.
func TestImportedCallbackFluentSetterRefusesADifferentMember(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct {
	first, second func() s.Reader
}

func (h *H) WithClock(f func() s.Builder) *H { h.second = f; return h }
`
	checkFixtureIllTyped(t, src, "f; return h",
		"cannot use f (variable of type func() strings.Builder) as func() strings.Reader value in assignment")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the isolated checker reports nothing for this fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "WithClock")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused setter")
	}
	if hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the limitation claims a modeled exception for a refused setter: %v", report.Limitations)
	}
}

// TestImportedCallbackFluentSetterRefusesADuplicateImport covers a second
// import specification of the path: the one unambiguous binding of the import
// refuses, even though both spellings denote the same member. The fixture is
// isolated so the refusal rests on the import binding alone.
func TestImportedCallbackFluentSetterRefusesADuplicateImport(t *testing.T) {
	const src = `package demo

import (
	s "strings"
	t "strings"
)

var _ func() t.Reader

type H struct{ now func() s.Reader }

func (h *H) WithClock(f func() s.Reader) *H { h.now = f; return h }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "WithClock")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused setter")
	}
}

// TestImportedCallbackFluentSetterRefusesABlankMethodName covers the one
// requirement the declaration itself carries: the method must be named. The
// fixture keeps every other part of the proof — the store, the direct field,
// the one shared member spelling and the receiver return — and only the method
// name is blank, so the fixture compiles and type-checks and the refusal is the
// model's own: the declaration and its assignment both keep unknown bounds, the
// report earns no modeled-operation flag and the limitation never claims a
// modeled exception.
func TestImportedCallbackFluentSetterRefusesABlankMethodName(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct{ now func() s.Reader }

func (h *H) _(f func() s.Reader) *H { h.now = f; return h }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "_")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.now = f")
	if got := describeBound(assign); got != boundUnknown {
		t.Errorf("statement: bound = %s, want %s\n  reason: %s", got, boundUnknown, assign.Reason)
	}
	for _, result := range []analysis.Result{declaration, assign} {
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("%v: assumptions = %q, want none for a refused setter", result.Kind, result.Time.Assumptions)
		}
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a blank-named setter")
	}
	if hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the limitation claims a modeled exception for a blank-named setter: %v", report.Limitations)
	}
}

// TestImportedCallbackFluentSetterIsNotAZeroResultForm pins the boundary the
// exception never crosses: the same callback spelling with no receiver return
// and one assignment keeps its unknown bounds, because the imported callback
// form is proved for the fluent shape alone. The callbackSignatureOf protection
// stays in force: the unresolved member never enters the ordinary callback
// shape either.
func TestImportedCallbackFluentSetterIsNotAZeroResultForm(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct{ now func() s.Reader }

func (h *H) Set(f func() s.Reader) { h.now = f }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Set")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.now = f")
	if got := describeBound(assign); got != boundUnknown {
		t.Errorf("statement: bound = %s, want %s\n  reason: %s", got, boundUnknown, assign.Reason)
	}
	for _, result := range []analysis.Result{declaration, assign} {
		if len(result.Time.Assumptions) != 0 {
			t.Errorf("%v: assumptions = %q, want none for a refused setter", result.Kind, result.Time.Assumptions)
		}
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a zero-result callback setter")
	}
	if hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the limitation claims a modeled exception for a zero-result setter: %v", report.Limitations)
	}
}
