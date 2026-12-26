package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The two wordings the receiver proof can carry. A pointer, a fixed-width scalar
// and an empty struct keep the wording they were proved with; a struct with fields
// states the bounded number of fixed-size field copies instead, because that is
// what passing it does.
const (
	fieldCopy = "copies one value for each declared field"
	plainCopy = "a pointer, a scalar or an empty struct"
)

// A struct value receiver copies every field the type declares, so the fixed-cost
// rule reads each declared field and stops there. Every supported shape below is a
// method whose whole body is one return of a value the receiver already holds or
// of one compile-time string, which leaves the receiver as the only question.
const structReceiverFile = `package demo

type Failure struct{ msg string }
type Wrapped struct{ err error }
type Label string
type Count = int
type Tagged struct{ tag Label; count Count }
type Node struct{ next *Node }
type Bag struct{ items []int }
type Tally struct{ seen map[string]int }
type Stream struct{ Name string; done chan int }
type Tucked struct{ Name string; _ int }
type Logger interface{ Log() }
type Audited struct{ Logger; id int }
type Quiet struct{ _ int; pad float64 }
type Empty struct{}
type Rank int

func (f Failure) Error() string      { return f.msg }
func (w Wrapped) Unwrap() error      { return w.err }
func (t Tagged) Tag() Label          { return t.tag }
func (n Node) Next() *Node           { return n.next }
func (b Bag) Items() []int           { return b.items }
func (b Bag) View() []int            { return b.items[1:] }
func (t Tally) Seen() map[string]int { return t.seen }
func (s Stream) Text() string        { return s.Name }
func (u Tucked) Label() string       { return u.Name }
func (a Audited) Trace() string      { return "audited" }
func (q Quiet) Blank() string        { return "quiet" }
func (e Empty) Name() string         { return "empty" }
func (r Rank) Title() string         { return "rank" }
func (b *Bag) Head() []int           { return b.items[:1] }
`

// A malformed spec inside a grouped type declaration, beside a valid sibling and
// under a //line directive: the spec is diagnosed at its physical offset while the
// directive moves the logical lines away from it.
const groupedBrokenSpec = `//line ghost.go:500:2
type (
	R struct{ Name string; X int; X string }
	Failure struct{ msg string }
)
`

// wantAt asserts the bound of one anchored result and returns the result, so the
// caller can check the rest of its proof.
func wantAt(t *testing.T, report analysis.Report, src string, kind analysis.TargetKind,
	anchor, want string) analysis.Result {
	t.Helper()
	result := wantResult(t, report, src, kind, anchor)
	if got := describeBound(result); got != want {
		t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, want, result.Reason)
	}
	return result
}

// wantNoCarriedFacts asserts a bound the rules refuse carries neither an
// assumption nor a storage measure.
func wantNoCarriedFacts(t *testing.T, result analysis.Result) {
	t.Helper()
	if len(result.Time.Assumptions) != 0 || result.Space != nil {
		t.Errorf("carried facts: %+v", result)
	}
}

// TestStructValueReceiverReturns pins what a flat struct receiver earns and what
// the proof does not claim: no assumption, no storage measure, and no word about
// the data a field refers to, which the proof never reaches.
func TestStructValueReceiverReturns(t *testing.T) {
	report, _ := analyzeSource(t, structReceiverFile)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, tt := range []struct{ anchor, wording, reason string }{
		// A return of a field the receiver already holds.
		{"func (f Failure) Error", fieldCopy, "existing reference or descriptor"},
		{"func (w Wrapped) Unwrap", fieldCopy, "existing reference or descriptor"},
		{"func (t Tagged) Tag", fieldCopy, "existing reference or descriptor"},
		{"func (n Node) Next", fieldCopy, "existing reference or descriptor"},
		{"func (b Bag) Items", fieldCopy, "existing reference or descriptor"},
		{"func (t Tally) Seen", fieldCopy, "existing reference or descriptor"},
		{"func (s Stream) Text", fieldCopy, "existing reference or descriptor"},
		{"func (u Tucked) Label", fieldCopy, "existing reference or descriptor"},
		// A one-string body.
		{"func (a Audited) Trace", fieldCopy, "the method returns one string literal"},
		{"func (q Quiet) Blank", fieldCopy, "the method returns one string literal"},
		{"func (e Empty) Name", plainCopy, "the method returns one string literal"},
		{"func (r Rank) Title", plainCopy, "the method returns one string literal"},
		// A view of storage the receiver names.
		{"func (b Bag) View", fieldCopy, "subslice or substring"},
		{"func (b *Bag) Head", plainCopy, "subslice or substring"},
	} {
		t.Run(tt.anchor, func(t *testing.T) {
			result := wantAt(t, report, structReceiverFile, analysis.TargetFunction, tt.anchor, establishedBound)
			if !strings.Contains(result.Reason, tt.reason) {
				t.Errorf("reason %q does not name %q", result.Reason, tt.reason)
			}
			joined := strings.Join(result.Time.Evidence, " ")
			if !strings.Contains(joined, tt.wording) {
				t.Errorf("evidence does not state the receiver cost %q: %s", tt.wording, joined)
			}
			if !strings.Contains(joined, "receiver") {
				t.Errorf("evidence never names the receiver: %s", joined)
			}
			if strings.Contains(joined, "allocat") {
				t.Errorf("evidence claims something about allocation: %s", joined)
			}
			if len(result.Time.Assumptions) != 0 || result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("carried storage, assumptions or an unrelated fact: %+v", result)
			}
		})
	}
	// The direct-return proof is recorded on the declaration and on its one return,
	// so the statement agrees with the declaration it belongs to.
	wantAt(t, report, structReceiverFile, analysis.TargetStatement, "return f.msg", establishedBound)
}

// TestStructValueReceiverRefusals covers the near misses the receiver rule refuses.
func TestStructValueReceiverRefusals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		anchor   string
		src      string
		illTyped bool
	}{
		{"nested struct field", "func (o Outer) Name", decl(
			"type Inner struct{ n int }", "type Outer struct{ inner Inner }",
			`func (o Outer) Name() string { return "outer" }`), false},
		{"array field", "func (p Padded) Name", decl(
			"type Padded struct{ data [8]byte }", `func (p Padded) Name() string { return "padded" }`), false},
		{"function field", "func (h Hooked) Name", decl(
			"type Hooked struct{ fn func() }", `func (h Hooked) Name() string { return "hooked" }`), false},
		// A blank field of a type the rule does not support, declared after the
		// supported string: the field list is read to the end, not until the
		// first unsupported shape.
		{"late blank field", "func (l Late) Text", decl(
			"type Late struct{ Name string; _ [8]byte }", `func (l Late) Text() string { return l.Name }`), false},
		{"unresolved field", "func (b Broken) Name", decl(
			"type Broken struct{ bad Missing }", `func (b Broken) Name() string { return "broken" }`), true},
		{"slice receiver", "func (n Names) Name", decl(
			"type Names []string", `func (n Names) Name() string { return "names" }`), false},
		{"map receiver", "func (d Dict) Name", decl(
			"type Dict map[string]int", `func (d Dict) Name() string { return "dict" }`), false},
		{"string receiver", "func (t Text) Name", decl(
			"type Text string", `func (t Text) Name() string { return "text" }`), false},
		{"generic receiver", "func (s Slot[T]) Name", decl(
			"type Slot[T any] struct{ v T }", `func (s Slot[T]) Name() string { return "slot" }`), false},
		{"struct parameter", "func (f Failure) With", decl(
			"type Inner struct{ n int }", "type Outer struct{ inner Inner }", "type Failure struct{ msg string }",
			`func (f Failure) With(o Outer) string { return f.msg }`), false},
		{"method call", "func Use", decl(
			"type Failure struct{ msg string }", `func (f Failure) Error() string { return f.msg }`,
			`func Use(f *Failure) string { return f.Error() }`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped != tc.illTyped {
				t.Fatalf("type errors = %v, want an ill typed fixture: %t", report.TypeErrors, tc.illTyped)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// TestGuardedStructValueReceiver covers the guard rule over the same receivers: a
// flat struct passes and a nested one does not. The declaration proof stays
// whole-body, so each guarded return keeps its own standalone record: the
// literal return carries the local bound of the literal-return rule and the
// field return keeps the standalone cost the rules give it.
func TestGuardedStructValueReceiver(t *testing.T) {
	src := decl(
		"type Failure struct{ msg string }",
		"type Inner struct{ n int }",
		"type Outer struct{ inner Inner }",
		`func (f Failure) Labeled() string { if f.msg == "" { return "unset" }; return f.msg }`,
		`func (o Outer) Picked() int { if o.inner.n > 0 { return o.inner.n }; return 0 }`,
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetFunction, "func (f Failure) Labeled", establishedBound))
	wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetFunction, "func (o Outer) Picked", boundUnknown))
	wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetStatement, `return "unset"`, establishedBound))
	wantAt(t, report, src, analysis.TargetStatement, "return f.msg", boundUnknown)
}

// TestBrokenStructSpecReceivers covers the false positive the checker's field
// recovery made possible: a struct spec carrying a diagnostic of its own still
// yields recovered fields, and the recovered shapes alone cannot admit the
// receiver. The spec diagnostic is indexed by the checked struct's identity, and
// the well-typed sibling method stays proved.
func TestBrokenStructSpecReceivers(t *testing.T) {
	const (
		broken  = `func (r R) Text() string { return r.Name }`
		sibling = "type Failure struct{ msg string }"
		plain   = `func (f Failure) Error() string { return f.msg }`
	)
	for _, tc := range []struct{ name, src string }{
		{"duplicate field", decl(
			"type R struct{ Name string; X int; X string }", broken, sibling, plain)},
		{"unresolved method parameter", decl(
			"type R struct{ Name string; X interface{ M(Missing) } }", broken, sibling, plain)},
		{"unresolved element type", decl(
			"type R struct{ Name string; X []map[int]Missing }", broken, sibling, plain)},
		// The malformed spec sits in a grouped declaration under a //line
		// directive. Every position in the report stays physical, so the spec is
		// still the one the diagnostic names, and its valid sibling is proved.
		{"grouped spec under a line directive", decl(groupedBrokenSpec, broken, plain)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped {
				t.Fatalf("fixture is well typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, "func (r R) Text", boundUnknown))
			wantAt(t, report, tc.src, analysis.TargetFunction, "func (f Failure) Error", establishedBound)
		})
	}
}

// TestParenthesizedStructSpecReceiver covers the parenthesized spec form: a
// broken spec wrapped in parentheses is still indexed, and a valid one is still
// proved.
func TestParenthesizedStructSpecReceiver(t *testing.T) {
	for _, tc := range []struct {
		name, spec, want string
		illTyped         bool
	}{
		{"broken spec", "type R ((struct{X int; X int}))", boundUnknown, true},
		{"valid spec", "type R ((struct{X int}))", establishedBound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.spec, `func (r R) Tag() string { return "tag" }`)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tc.illTyped {
				t.Fatalf("type errors = %v, want an ill typed fixture: %t", report.TypeErrors, tc.illTyped)
			}
			result := wantAt(t, report, src, analysis.TargetFunction, "func (r R) Tag", tc.want)
			if tc.want == boundUnknown {
				wantNoCarriedFacts(t, result)
			}
		})
	}
}

// TestConditionalViewReceiver covers the view over a struct receiver: a bound
// that reads len stays conditional over a receiver the rule admits, and the same
// view over a receiver whose spec the checker rejected stays unknown.
func TestConditionalViewReceiver(t *testing.T) {
	src := decl(
		"type Bag struct{ items []int }",
		`func (b Bag) Full() []int { return b.items[:len(b.items)] }`,
		"type R struct{ Name string; items []int; X int; X string }",
		`func (r R) Full() []int { return r.items[:len(r.items)] }`,
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("fixture is well typed: %v", report.TypeErrors)
	}
	view := wantAt(t, report, src, analysis.TargetFunction, "func (b Bag) Full", conditionalBound)
	if view.Time.Certainty != analysis.CertaintyConditional || len(view.Time.Assumptions) != 1 {
		t.Errorf("valid receiver assumptions: %+v", view.Time)
	}
	if joined := strings.Join(view.Time.Evidence, " "); !strings.Contains(joined, fieldCopy) {
		t.Errorf("valid receiver evidence omits the field copies: %s", joined)
	}
	wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetFunction, "func (r R) Full", boundUnknown))
}

// TestBrokenStructSpecReceiverInPackage covers the split selection: the types are
// declared in one file and the methods in another, so the spec diagnostic must
// travel with the checked struct across the selection, in either sort order. A
// valid sibling is proved from the method file, a pointer receiver is not
// penalized for the same spec's diagnostic, and the len-bound view stays
// conditional over the valid receiver and unknown over the broken one.
func TestBrokenStructSpecReceiverInPackage(t *testing.T) {
	const types = `type Broken struct{ Name string; X int; X string }

type Sibling struct{ Name string }
`
	const methods = `func (b Broken) Text() string { return b.Name }
func (b *Broken) Head() string { return b.Name }
func (b Broken) Tail() string { return b.Name[:len(b.Name)] }
func (s Sibling) Label() string { return s.Name }
func (s Sibling) Tail() string { return s.Name[:len(s.Name)] }
`
	for _, tc := range []struct{ name, methodFile, typeFile string }{
		{"methods sorted first", "a_methods.go", "z_types.go"},
		{"methods sorted last", "z_methods.go", "a_types.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput(tc.typeFile, types),
				packageInput(tc.methodFile, methods),
			})
			reports := packageReports(t, files, set)
			if !reports[0].IllTyped {
				t.Fatalf("%s is well typed: %v", tc.typeFile, reports[0].TypeErrors)
			}
			if reports[1].IllTyped {
				t.Fatalf("%s reports errors of its own: %v", tc.methodFile, reports[1].TypeErrors)
			}
			src := "package p\n" + methods + "\n"
			for _, anchor := range []string{"func (b Broken) Text", "func (b Broken) Tail"} {
				wantNoCarriedFacts(t, wantAt(t, reports[1], src, analysis.TargetFunction, anchor, boundUnknown))
			}
			wantAt(t, reports[1], src, analysis.TargetFunction, "func (s Sibling) Label", establishedBound)
			wantAt(t, reports[1], src, analysis.TargetFunction, "func (b *Broken) Head", establishedBound)
			tail := wantAt(t, reports[1], src, analysis.TargetFunction, "func (s Sibling) Tail", conditionalBound)
			if tail.Time.Certainty != analysis.CertaintyConditional || len(tail.Time.Assumptions) != 1 {
				t.Errorf("sibling tail assumptions: %+v", tail.Time)
			}
		})
	}
}
