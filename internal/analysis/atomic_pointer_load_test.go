package analysis_test

import (
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// atomicPointerLoadExpectedAssumption is what the pointer form states it assumes:
// the standard zero-argument Load signature of the field's atomic.Pointer type, a
// valid receiver and fixed work, with no latency or synchronization claim.
func atomicPointerLoadExpectedAssumption() string {
	return "the import of sync/atomic was not loaded, so the model assumes the standard zero-argument Load " +
		"signature of the field's atomic.Pointer type returning a pointer to its element, a valid receiver and " +
		"fixed Θ(1) work per pointer load, and claims no latency and no synchronization guarantee"
}

// atomicPointerLoadImportedExpectedAssumption adds the one clause the imported
// pointee form forces: that package is unloaded too, so the member's validity and
// the load's well-typedness are assumed rather than established.
func atomicPointerLoadImportedExpectedAssumption() string {
	return atomicPointerLoadExpectedAssumption() +
		". Additionally, the import of the pointee's package was not loaded either, so the model assumes the " +
		"imported member is a valid type and the load is well typed"
}

// These fixtures all load h.second. Each target needs its own conditional bound,
// carried by the one assumption the fixture's pointee form states.
func wantAtomicPointerLoadChain(t *testing.T, report analysis.Report, src, caller, assumption string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func (h *Holder) " + caller},
		{analysis.TargetStatement, "return h.second.Load()"},
		{analysis.TargetExpression, "h.second.Load()"},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v at %q: bound = %s, want %s\n  reason: %s",
				target.kind, target.anchor, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != assumption {
			t.Errorf("%v at %q: assumptions = %q, want the one modeled assumption",
				target.kind, target.anchor, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v at %q reports a measure the model does not prove", target.kind, target.anchor)
		}
	}
}

// The second field of the grouped declaration must be identified as second, and the
// pointee the field names must be the one the result points to.
func TestAtomicPointerLoadReport(t *testing.T) {
	const src = `package demo

import "sync/atomic"

type Item struct{ Name string }

type Holder struct{ first, second atomic.Pointer[Item] }

func (h *Holder) Get() *Item { return h.second.Load() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantAtomicPointerLoadChain(t, report, src, "Get", atomicPointerLoadExpectedAssumption())
	declaration := declarationOf(t, report, "Get")
	for _, evidence := range []string{
		"the declaration of Get is a non-generic method with one pointer receiver",
		"the field second is declared in this file as sync/atomic.Pointer[Item] behind the qualifier this file " +
			"imports as sync/atomic",
		"the result is a pointer to Item, the one local non-generic struct the field's atomic type names",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return h.second.Load()")
	if !contains(returned.Time.Evidence, "follows nothing that pointer refers to") {
		t.Errorf("the return's evidence does not state what the load reads: %q", returned.Time.Evidence)
	}
	call := wantResult(t, report, src, analysis.TargetExpression, "h.second.Load()")
	for _, evidence := range []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			"sync/atomic",
		"the selection names second at the receiver's own field index, and its object is the field definition " +
			"this file declares as sync/atomic.Pointer[Item]",
		"the element the field's atomic type names and the element the result points to are the same local " +
			"non-generic struct, resolved by the checker to one type name",
		"given a valid receiver, the atomic field is at a fixed offset and its Load method returns one pointer",
	} {
		if !contains(call.Time.Evidence, evidence) {
			t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
		}
	}
}

// atomicPointerLoadNilAssumption is the one assumption the nil-guarded shape adds
// to the pointer load assumption: the predeclared nil is not shadowed by a
// declaration in another file of the same package, which this analysis cannot read.
func atomicPointerLoadNilAssumption() string {
	return "the predeclared nil is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
}

// wantAtomicPointerLoadGuardedChain is the pointer load chain with the nil
// assumption the guarded shape adds to the declaration's bound. The return and the
// call carry the load assumption alone: the nil assumption qualifies the
// declaration's bound, not the one load.
func wantAtomicPointerLoadGuardedChain(t *testing.T, report analysis.Report, src, caller, assumption string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func (h *Holder) "+caller)
	if got := describeBound(declaration); got != conditionalBound {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	want := []string{atomicPointerLoadNilAssumption(), assumption}
	if got := declaration.Time.Assumptions; !slices.Equal(got, want) {
		t.Errorf("function: assumptions = %q, want %q", got, want)
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetStatement, "return h.second.Load()"},
		{analysis.TargetExpression, "h.second.Load()"},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v at %q: bound = %s, want %s\n  reason: %s",
				target.kind, target.anchor, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != assumption {
			t.Errorf("%v at %q: assumptions = %q, want the one modeled assumption",
				target.kind, target.anchor, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v at %q reports a measure the model does not prove", target.kind, target.anchor)
		}
	}
	if declaration.Space != nil || declaration.Trips != nil || declaration.Cumulative != nil {
		t.Error("function reports a measure the model does not prove")
	}
}

// The nil-guarded shape earns the same conditional bound as the bare shape, plus
// the one assumption the nil test carries. Both spellings of the test are read
// here: the receiver on the left of the comparison and nil on the right, and the
// reverse. The declaration states the guard, and the return states that the guard
// admits it while claiming nothing about the whole body.
func TestAtomicPointerLoadNilGuardedReceiver(t *testing.T) {
	tests := []struct {
		name   string
		method string
	}{
		{
			name:   "a nil receiver exits before the load",
			method: "func (h *Holder) Get() *Item { if h == nil { return nil }; return h.second.Load() }",
		},
		{
			name:   "a reversed nil test exits before the load",
			method: "func (h *Holder) Get() *Item { if nil == h { return nil }; return h.second.Load() }",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				tt.method)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantAtomicPointerLoadGuardedChain(t, report, src, "Get", atomicPointerLoadExpectedAssumption())
			declaration := declarationOf(t, report, "Get")
			for _, evidence := range []string{
				"the entire body is one nil test of the receiver itself and two returns",
				"the comparison runs once and at most one load runs",
			} {
				if !contains(declaration.Time.Evidence, evidence) {
					t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
				}
			}
			returned := wantResult(t, report, src, analysis.TargetStatement, "return h.second.Load()")
			if contains(returned.Time.Evidence, "the entire body is this one return") {
				t.Errorf("the return's evidence claims the whole body is one return: %q", returned.Time.Evidence)
			}
			if !contains(returned.Time.Evidence, "the nil guard admits this one return") {
				t.Errorf("the return's evidence does not state the guard: %q", returned.Time.Evidence)
			}
		})
	}
}

// The guarded shape reads an imported pointee the same way the bare shape does,
// under both aliases: the load assumption gains the one clause the unloaded import
// of the pointee's package forces, and the nil assumption is added on top of it.
func TestAtomicPointerLoadNilGuardedImportedPointee(t *testing.T) {
	src := atomicLoadFile(`import (
	a "sync/atomic"
	buf "bytes"
)`,
		"type Holder struct{ first, second a.Pointer[buf.Buffer] }",
		"func (h *Holder) Get() *buf.Buffer { if h == nil { return nil }; return h.second.Load() }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantAtomicPointerLoadGuardedChain(t, report, src, "Get", atomicPointerLoadImportedExpectedAssumption())
}

// Every one of these fixtures compiles, so each refusal is the model's own. None
// tests the receiver itself against the predeclared nil in the one direction and
// shape the guard admits: the test points the wrong way, the guard returns
// anything but the predeclared nil, an initializer, an else arm or extra work
// accompanies the guard, a foreign variable guards instead of the receiver, a
// statement precedes the guard, or the result is a scalar, which cannot return the
// predeclared nil. Every method declares its receiver as h, so that anchor is the
// declaration whose bound the model refused.
func TestAtomicPointerLoadNilGuardedRefusals(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			name: "the comparison points the wrong way",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Item { if h != nil { return nil }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			name: "the guard returns another pointer",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"var spare *Item",
				"func (h *Holder) Get() *Item { if h == nil { return spare }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			name: "the guard performs extra work",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Item { if h == nil { _ = 1; return nil }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			name: "an initializer accompanies the test",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Item { if x := h; x == nil { return nil }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			name: "an else arm accompanies the test",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Item { if h == nil { return nil } else { return nil }; "+
					"return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			// The test passes the general nil rule, but it is no test of the
			// receiver at all.
			name: "a foreign variable guards instead of the receiver",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"var probe *Holder",
				"func (h *Holder) Get() *Item { if probe == nil { return nil }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			name: "a statement precedes the guard",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Item { _ = h; if h == nil { return nil }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			// The two-statement shape is the pointer form's alone, so the scalar
			// form keeps the bare shape even behind a well-formed guard.
			name: "a scalar result reads no guard",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Holder struct{ first, second a.Int64 }",
				"func (h *Holder) Get() int64 { if h == nil { return 0 }; return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			call := wantResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			wantUnknown(t, call, "not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (h "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused load")
			}
		})
	}
}

// A package declaration may be named nil, so the test compares the receiver
// against that variable and not against the predeclared nil. The guard's own
// return is that variable too, and the receiver and the pointee are one type here
// so the fixture compiles. The refusal is the model's own: only the predeclared
// nil passes the test.
func TestAtomicPointerLoadNilGuardedRefusesAShadowedNil(t *testing.T) {
	src := atomicLoadFile(`import a "sync/atomic"`,
		"type Item struct{ Name string; next a.Pointer[Item] }",
		"var nil = &Item{}",
		"func (h *Item) Get() *Item { if h == nil { return nil }; return h.next.Load() }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	call := wantResult(t, report, src, analysis.TargetExpression, "h.next.Load()")
	wantUnknown(t, call, "not resolved to a supported operation")
	wantUnknown(t, wantResult(t, report, src, analysis.TargetFunction, "func (h "),
		"is not a supported constant-time")
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused load")
	}
}

// The pointee may be one exported member of an imported package. The evidence
// states what was checked — the one shared recorded qualifier binding and the
// exported member name — and never claims a resolved type, because the unloaded
// import leaves the member with none.
func TestAtomicPointerLoadReportWithAnImportedPointee(t *testing.T) {
	const src = `package demo

import (
	"bytes"
	"sync/atomic"
)

type Holder struct{ first, second atomic.Pointer[bytes.Buffer] }

func (h *Holder) Get() *bytes.Buffer { return h.second.Load() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantAtomicPointerLoadChain(t, report, src, "Get", atomicPointerLoadImportedExpectedAssumption())
	declaration := declarationOf(t, report, "Get")
	for _, evidence := range []string{
		"the field second is declared in this file as sync/atomic.Pointer[bytes.Buffer] behind the qualifier " +
			"this file imports as sync/atomic",
		"the one exported member of the package this file imports under the import path bytes that the field's " +
			"atomic type names",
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
	call := wantResult(t, report, src, analysis.TargetExpression, "h.second.Load()")
	for _, evidence := range []string{
		"the same exported member of the package this file imports under the import path bytes",
		"the result side's qualifier resolves to that same binding by identity",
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

func TestAtomicPointerLoadCoversImportAliases(t *testing.T) {
	src := atomicLoadFile(`import (
	at "sync/atomic"
	buf "bytes"
)`,
		"type Holder struct{ first, second at.Pointer[buf.Buffer] }",
		"func (h *Holder) Get() *buf.Buffer { return h.second.Load() }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	wantAtomicPointerLoadChain(t, report, src, "Get", atomicPointerLoadImportedExpectedAssumption())
	declaration := declarationOf(t, report, "Get")
	if !contains(declaration.Time.Evidence, "imports under the import path bytes") {
		t.Errorf("the declaration's evidence does not name the pointee's package: %q", declaration.Time.Evidence)
	}
}

// The near misses all compile, so each refusal is the model's own. Every one
// declares its method on a receiver named h, so that anchor is the declaration
// whose bound the model refused.
func TestAtomicPointerLoadRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			// An alias denotes the same struct, but it is a different type name,
			// so the pointee the field names and the pointee the result names are
			// not one object.
			name: "a local alias",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Entry = Item",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Entry { return h.second.Load() }"),
			anchor: "h.second.Load()",
		},
		{
			name: "another object's field",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"var spare *Holder",
				"func (h *Holder) Get() *Item { return spare.second.Load() }"),
			anchor: "spare.second.Load()",
		},
		{
			name: "a second statement",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Holder struct{ first, second a.Pointer[Item] }",
				"func (h *Holder) Get() *Item { v := h.second.Load(); return v }"),
			anchor: "h.second.Load()",
		},
		{
			name: "a promoted field",
			src: atomicLoadFile(`import a "sync/atomic"`,
				"type Item struct{ Name string }",
				"type Inner struct{ y a.Pointer[Item] }",
				"type Holder struct{ Inner }",
				"func (h *Holder) Get() *Item { return h.y.Load() }"),
			anchor: "h.y.Load()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			call := wantResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			wantUnknown(t, call, "not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (h "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused load")
			}
			if hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused load: %v", report.Limitations)
			}
		})
	}
}

// The two pointees are distinct local structs, so the program is invalid Go: a
// Load of an atomic.Pointer[Item] does not yield a *Other. The isolated checker
// loads no signature to reject it against, so it may report nothing here, and the
// refusal rests on the model's own comparison of the two type names.
func TestAtomicPointerLoadRefusesMismatchedPointees(t *testing.T) {
	const src = `package demo

import a "sync/atomic"

type Item struct{ Name string }

type Other struct{ Name string }

type Holder struct{ first, second a.Pointer[Item] }

func (h *Holder) Get() *Other { return h.second.Load() }
`
	report, _ := analyzeSource(t, src)
	call := wantResult(t, report, src, analysis.TargetExpression, "h.second.Load()")
	wantUnknown(t, call, "not resolved to a supported operation")
	wantUnknown(t, wantResult(t, report, src, analysis.TargetFunction, "func (h "),
		"is not a supported constant-time")
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused load")
	}
}
