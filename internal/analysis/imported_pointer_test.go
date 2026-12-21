package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The imported pointer setter form stores one pointer parameter into one direct
// field whose declared type in this file is a pointer to one exported member of
// an imported package. No import is ever loaded, so the member has no type on
// either side: the rule matches the one shared recorded qualifier binding and
// the exported member name, never a resolved type, and the bound is conditional
// on the model's assumption that the member is a valid type and the assignment
// is well typed. The fixtures below are checked well typed before the rule is
// asked anything, and each near miss is either a real compiler refusal, pinned
// at its one operand, or the model's own, with the isolated checker reporting
// nothing against it.

// importedPointerAssumption is the one assumption the imported pointer form
// adds: the member's package is unloaded too, so the model assumes the member
// is a valid type and the assignment is well typed, and claims no resolved type
// for the member. It never claims an atomic operation, which the shape does not
// perform.
func importedPointerAssumption() string {
	return "the import of the pointer's package was not loaded, so the model assumes the exported member is a " +
		"valid type and the assignment is well typed, and claims no resolved type for the member"
}

// wantImportedPointerChain asserts the declaration and its assignment both take
// the conditional bound under the one assumption, with no foreign measure, and
// the report says the modeled operation was classified.
func wantImportedPointerChain(t *testing.T, report analysis.Report, src string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := declarationOf(t, report, "Set")
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.second = v")
	for _, result := range []analysis.Result{declaration, assign} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v: bound = %s, want %s\n  reason: %s", result.Kind, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != importedPointerAssumption() {
			t.Errorf("%v: assumptions = %q, want the one modeled assumption", result.Kind, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v reports a measure the model does not prove", result.Kind)
		}
	}
}

// TestImportedPointerSetterReport covers the positive shape: an aliased import,
// grouped field names and one direct assignment. The evidence states what was
// checked — the one shared recorded qualifier binding and the exported member
// name — and never claims a resolved type, because the unloaded import leaves
// the member with none.
func TestImportedPointerSetterReport(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct {
	first, second *s.Reader
}

func (h *H) Set(v *s.Reader) { h.second = v }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantImportedPointerChain(t, report, src)
	declaration := declarationOf(t, report, "Set")
	for _, evidence := range []string{
		"the entire body is one assignment and performs no other work",
		"the field second is declared in this file as a pointer to Reader",
		"the one exported member of the package this file imports under the import path strings",
		"matched by the one shared recorded qualifier binding and the exported member name rather than by a " +
			"resolved type",
		"the store copies one fixed-size pointer and follows nothing the pointer refers to",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	if contains(declaration.Time.Evidence, "resolved by the checker to one type name") {
		t.Errorf("the declaration's evidence claims a resolved type: %q", declaration.Time.Evidence)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.second = v")
	if !contains(assign.Time.Evidence, "no promoted, nested or foreign field is written") {
		t.Errorf("the assignment's evidence does not state the field identity: %q", assign.Time.Evidence)
	}
}

// TestImportedPointerSetterCoversTheDefaultImportForm reads the default import
// form, where the qualifier is the path's own final component.
func TestImportedPointerSetterCoversTheDefaultImportForm(t *testing.T) {
	const src = `package demo

import "strings"

type H struct{ first, second *strings.Reader }

func (h *H) Set(v *strings.Reader) { h.second = v }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantImportedPointerChain(t, report, src)
	declaration := declarationOf(t, report, "Set")
	if !contains(declaration.Time.Evidence, "imports under the import path strings") {
		t.Errorf("the declaration's evidence does not name the member's package: %q", declaration.Time.Evidence)
	}
}

// TestImportedPointerSetterRefusesShapesOutsideTheModel covers the well-typed
// near misses. Each compiles for real, so each refusal is the model's own: the
// declaration keeps its unknown bound, the report earns no modeled-operation
// flag and the limitation never claims a modeled exception.
func TestImportedPointerSetterRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			// The promoted field has a longer index path, so the direct-field
			// match refuses.
			name: "a promoted field",
			src: `package demo

import s "strings"

type Inner struct{ second *s.Reader }

type H struct{ Inner }

func (h *H) Set(v *s.Reader) { h.second = v }
`,
		},
		{
			name: "an operand that is not the parameter",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

var fallback *s.Reader

func (h *H) Set(v *s.Reader) { h.second = fallback }
`,
		},
		{
			// The alias denotes the same pointer type, but the field's own
			// declaration is not the one star over the one selector the match
			// reads.
			name: "an alias of the pointer type",
			src: `package demo

import s "strings"

type H struct{ first, second HReader }

type HReader = *s.Reader

func (h *H) Set(v *s.Reader) { h.second = v }
`,
		},
		{
			// A second import specification of the path: the one unambiguous
			// binding of the import refuses, even though both spellings denote
			// the same member.
			name: "a duplicate import alias",
			src: `package demo

import (
	s "strings"
	t "strings"
)

var _ *t.Reader

type H struct{ first, second *s.Reader }

func (h *H) Set(v *s.Reader) { h.second = v }
`,
		},
		{
			name: "a second statement",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) Set(v *s.Reader) { h.second = v; h.first = v }
`,
		},
		{
			name: "a nil guard",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) Set(v *s.Reader) { if v != nil { h.second = v } }
`,
		},
		{
			name: "a returned receiver",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) Set(v *s.Reader) *H { h.second = v; return h }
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
			declaration := declarationOf(t, report, "Set")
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

// TestImportedPointerSetterRefusesADifferentMember covers the two distinct
// members of one package: the parameter points to strings.Builder while the
// field declares *strings.Reader. The real compiler rejects the assignment,
// pinned below at the one operand; the isolated checker loads no signature to
// reject it against, so it reports nothing here and the refusal is the model's
// own member match, never a comparison of the two invalid components.
func TestImportedPointerSetterRefusesADifferentMember(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct {
	first, second *s.Reader
}

func (h *H) Set(v *s.Builder) { h.second = v }
`
	checkFixtureIllTyped(t, src, "v }",
		"cannot use v (variable of type *strings.Builder) as *strings.Reader value in assignment")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the isolated checker reports nothing for this fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Set")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused setter")
	}
}

// TestImportedPointerSetterRefusesABlankMethodName covers the one requirement
// the declaration itself carries: the method must be named. The fixture keeps
// every other part of the proof — the single assignment body, the pointer
// receiver, the direct field and the one shared member spelling — and only the
// method name is blank, so the fixture compiles and type-checks and the refusal
// is the model's own: the declaration and its assignment both keep unknown
// bounds, the report earns no modeled-operation flag and the limitation never
// claims a modeled exception.
func TestImportedPointerSetterRefusesABlankMethodName(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) _(v *s.Reader) { h.second = v }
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
	assign := wantResult(t, report, src, analysis.TargetStatement, "h.second = v")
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

// The imported pointer getter form returns one direct field of its receiver
// whose declared type in this file is a pointer to one exported member of an
// imported package. Like the setter, it matches the one shared recorded
// qualifier binding and the exported member name on both sides, never a
// resolved type, and its bound is conditional on the model's assumption that
// the member is a valid type and the return is well typed. The fixtures below
// are checked well typed before the rule is asked anything, and each near miss
// is either a real compiler refusal, pinned at its one operand, or the model's
// own, with the isolated checker reporting nothing against it.

// importedPointerGetterAssumption is the one assumption the imported pointer
// getter adds: the member's package is unloaded too, so the model assumes the
// member is a valid type and the return is well typed, copying one fixed-size
// pointer without traversing the value the pointer refers to. It claims no
// resolved type for the member.
func importedPointerGetterAssumption() string {
	return "the import of the pointer's package was not loaded, so the model assumes the exported member is a " +
		"valid type and the return is well typed, copying one fixed-size pointer and traversing nothing the " +
		"pointer refers to, and claims no resolved type for the member"
}

// wantImportedPointerGetterChain asserts the declaration and its return both
// take the conditional bound under the one assumption, with no foreign measure,
// and the report says the modeled operation was classified.
func wantImportedPointerGetterChain(t *testing.T, report analysis.Report, src string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := declarationOf(t, report, "Get")
	returned := wantResult(t, report, src, analysis.TargetStatement, "return h.second")
	for _, result := range []analysis.Result{declaration, returned} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v: bound = %s, want %s\n  reason: %s", result.Kind, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != importedPointerGetterAssumption() {
			t.Errorf("%v: assumptions = %q, want the one modeled assumption", result.Kind, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v reports a measure the model does not prove", result.Kind)
		}
	}
}

// TestImportedPointerGetterReport covers the positive shape: an aliased import,
// grouped field names and one direct return. The evidence states what was
// checked — the one shared recorded qualifier binding and the exported member
// name — and never claims a resolved type, because the unloaded import leaves
// the member with none.
func TestImportedPointerGetterReport(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct {
	first, second *s.Reader
}

func (h *H) Get() *s.Reader { return h.second }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantImportedPointerGetterChain(t, report, src)
	declaration := declarationOf(t, report, "Get")
	for _, evidence := range []string{
		"the entire body is one return and performs no other work",
		"the receiver is a pointer to a non-generic struct this package declares",
		"the returned expression is one direct field of that struct at the checker's own field index",
		"the field second is declared in this file as a pointer to Reader",
		"the one exported member of the package this file imports under the import path strings",
		"matched by the one shared recorded qualifier binding and the exported member name rather than by a " +
			"resolved type",
		"the return copies one fixed-size pointer and traverses nothing the pointer refers to",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	if contains(declaration.Time.Evidence, "resolved by the checker to one type name") {
		t.Errorf("the declaration's evidence claims a resolved type: %q", declaration.Time.Evidence)
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return h.second")
	if !contains(returned.Time.Evidence, "no promoted, nested or foreign field is read") {
		t.Errorf("the return's evidence does not state the field identity: %q", returned.Time.Evidence)
	}
}

// TestImportedPointerGetterCoversTheDefaultImportForm reads the default import
// form, where the qualifier is the path's own final component.
func TestImportedPointerGetterCoversTheDefaultImportForm(t *testing.T) {
	const src = `package demo

import "strings"

type H struct{ first, second *strings.Reader }

func (h *H) Get() *strings.Reader { return h.second }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	wantImportedPointerGetterChain(t, report, src)
	declaration := declarationOf(t, report, "Get")
	if !contains(declaration.Time.Evidence, "imports under the import path strings") {
		t.Errorf("the declaration's evidence does not name the member's package: %q", declaration.Time.Evidence)
	}
}

// TestImportedPointerGetterRefusesShapesOutsideTheModel covers the well-typed
// near misses. Each compiles for real, so each refusal is the model's own: the
// declaration keeps its unknown bound, the report earns no modeled-operation
// flag and the limitation never claims a modeled exception.
func TestImportedPointerGetterRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name string
		decl string
		src  string
	}{
		{
			// The blank method name is the one requirement the
			// declaration itself carries; every other part of the proof
			// stays in place.
			name: "a blank method name",
			decl: "_",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) _() *s.Reader { return h.second }
`,
		},
		{
			// The base is a package variable, not the receiver object, so
			// the field read is not the receiver's own field.
			name: "a foreign base",
			decl: "Get",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

var other H

func (h *H) Get() *s.Reader { return other.second }
`,
		},
		{
			// The promoted field has a longer index path, so the direct-field
			// match refuses.
			name: "a promoted field",
			decl: "Get",
			src: `package demo

import s "strings"

type Inner struct{ second *s.Reader }

type H struct{ Inner }

func (h *H) Get() *s.Reader { return h.second }
`,
		},
		{
			// A second import specification of the path: the one unambiguous
			// binding of the import refuses, even though both spellings
			// denote the same member.
			name: "a duplicate path under two qualifiers",
			decl: "Get",
			src: `package demo

import (
	s "strings"
	t "strings"
)

var _ *t.Reader

type H struct{ first, second *s.Reader }

func (h *H) Get() *s.Reader { return h.second }
`,
		},
		{
			// The getter takes no arguments; the extra parameter refuses.
			name: "an extra argument",
			decl: "Get",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) Get(v int) *s.Reader { return h.second }
`,
		},
		{
			// The body must be the one return; a second statement refuses.
			name: "a second statement",
			decl: "Get",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) Get() *s.Reader { h.first = h.second; return h.second }
`,
		},
		{
			// The control flow around the same return keeps the shape
			// outside the rule: the two-statement body reaches the guard
			// constructor, which refuses a method, and no other rule admits
			// the shape.
			name: "a nil-guarded getter",
			decl: "Get",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h *H) Get() *s.Reader {
	if h == nil {
		return nil
	}
	return h.second
}
`,
		},
		{
			// The receiver must be a pointer; the value receiver refuses.
			name: "a value receiver",
			decl: "Get",
			src: `package demo

import s "strings"

type H struct{ first, second *s.Reader }

func (h H) Get() *s.Reader { return h.second }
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
			declaration := declarationOf(t, report, tt.decl)
			if got := describeBound(declaration); got != boundUnknown {
				t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
			}
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused getter")
			}
			if hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused getter: %v", report.Limitations)
			}
		})
	}
}

// TestImportedPointerGetterRefusesADifferentMember covers the two distinct
// members of one package: the getter returns the *strings.Reader field as
// *strings.Builder. The real compiler rejects the return, pinned below at the
// one operand; the isolated checker loads no signature to reject it against, so
// it reports nothing here and the refusal is the model's own member match,
// never a comparison of the two invalid components.
func TestImportedPointerGetterRefusesADifferentMember(t *testing.T) {
	const src = `package demo

import s "strings"

type H struct {
	first, second *s.Reader
}

func (h *H) Get() *s.Builder { return h.second }
`
	checkFixtureIllTyped(t, src, "h.second",
		"cannot use h.second (variable of type *strings.Reader) as *strings.Builder value in return statement")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the isolated checker reports nothing for this fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Get")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused getter")
	}
}
