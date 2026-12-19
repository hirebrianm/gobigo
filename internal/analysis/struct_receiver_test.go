package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The two wordings the receiver proof can carry. A pointer, a fixed-width scalar
// and an empty struct keep the wording they were proved with. A struct with fields
// states the bounded number of fixed-size field copies instead, because that is
// what passing it does.
const (
	fieldCopy = "copies one value for each declared field"
	plainCopy = "a pointer, a scalar or an empty struct"
)

// A struct value receiver copies every field the type declares, so the fixed-cost
// rule reads each declared field and stops there. Every supported shape below is a
// method whose whole body is one return of a value the receiver already holds or of
// one compile-time string, which leaves the receiver as the only question.
const structReceiverFile = `package demo

type Failure struct{ msg string }
type Wrapped struct{ err error }
type Label string
type Count = int
type Tagged struct{ tag Label; count Count }
type Node struct{ next *Node }
type Bag struct{ items []int }
type Tally struct{ seen map[string]int }
type Logger interface{ Log() }
type Audited struct{ Logger; id int }
type Quiet struct {
	_   int
	pad float64
}
type Empty struct{}
type Rank int

func (f Failure) Error() string      { return f.msg }
func (w Wrapped) Unwrap() error      { return w.err }
func (t Tagged) Tag() Label          { return t.tag }
func (n Node) Next() *Node           { return n.next }
func (b Bag) Items() []int           { return b.items }
func (b Bag) View() []int            { return b.items[1:] }
func (t Tally) Seen() map[string]int { return t.seen }
func (a Audited) Trace() string      { return "audited" }
func (q Quiet) Blank() string        { return "quiet" }
func (e Empty) Name() string         { return "empty" }
func (r Rank) Title() string         { return "rank" }
func (b *Bag) Head() []int           { return b.items[:1] }
`

// TestStructValueReceiverReturns pins what a flat struct receiver earns and what
// the proof does not claim: no assumption, no storage measure, and no word about
// the data a field refers to, which the proof never reaches.
func TestStructValueReceiverReturns(t *testing.T) {
	report, _ := analyzeSource(t, structReceiverFile)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, tt := range []struct {
		anchor  string
		wording string
		reason  string
	}{
		{"func (f Failure) Error", fieldCopy, "existing reference or descriptor"},
		{"func (w Wrapped) Unwrap", fieldCopy, "existing reference or descriptor"},
		{"func (t Tagged) Tag", fieldCopy, "existing reference or descriptor"},
		{"func (n Node) Next", fieldCopy, "existing reference or descriptor"},
		{"func (b Bag) Items", fieldCopy, "existing reference or descriptor"},
		{"func (t Tally) Seen", fieldCopy, "existing reference or descriptor"},
		{"func (a Audited) Trace", fieldCopy, "the method returns one string literal"},
		{"func (q Quiet) Blank", fieldCopy, "the method returns one string literal"},
		{"func (e Empty) Name", plainCopy, "the method returns one string literal"},
		{"func (r Rank) Title", plainCopy, "the method returns one string literal"},
		{"func (b Bag) View", fieldCopy, "subslice or substring"},
		{"func (b *Bag) Head", plainCopy, "subslice or substring"},
	} {
		t.Run(tt.anchor, func(t *testing.T) {
			result := wantResult(t, report, structReceiverFile, analysis.TargetFunction, tt.anchor)
			if got := describeBound(result); got != establishedBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
			}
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
	returned := wantResult(t, report, structReceiverFile, analysis.TargetStatement, "return f.msg")
	if got := describeBound(returned); got != establishedBound {
		t.Errorf("the proved return reports %s, want %s\n  reason: %s", got, establishedBound, returned.Reason)
	}
}

// Each fixture below is a well-typed near miss except the unresolved-field case,
// which the checker refuses. A field whose type is outside the rule's supported
// set — a nested struct, an array, a function — a receiver that is itself a
// reference type, a generic receiver, a widened parameter and a call through a
// method all stay outside the rule.
func TestStructValueReceiverRefusals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		anchor   string
		src      string
		illTyped bool
	}{
		{"nested struct field", "func (o Outer) Name", decl(
			"type Inner struct{ n int }",
			"type Outer struct{ inner Inner }",
			`func (o Outer) Name() string { return "outer" }`,
		), false},
		{"array field", "func (p Padded) Name", decl(
			"type Padded struct{ data [8]byte }",
			`func (p Padded) Name() string { return "padded" }`,
		), false},
		{"function field", "func (h Hooked) Name", decl(
			"type Hooked struct{ fn func() }",
			`func (h Hooked) Name() string { return "hooked" }`,
		), false},
		{"unresolved field", "func (b Broken) Name", decl(
			"type Broken struct{ bad Missing }",
			`func (b Broken) Name() string { return "broken" }`,
		), true},
		{"slice receiver", "func (n Names) Name", decl(
			"type Names []string",
			`func (n Names) Name() string { return "names" }`,
		), false},
		{"map receiver", "func (d Dict) Name", decl(
			"type Dict map[string]int",
			`func (d Dict) Name() string { return "dict" }`,
		), false},
		{"string receiver", "func (t Text) Name", decl(
			"type Text string",
			`func (t Text) Name() string { return "text" }`,
		), false},
		{"generic receiver", "func (s Slot[T]) Name", decl(
			"type Slot[T any] struct{ v T }",
			`func (s Slot[T]) Name() string { return "slot" }`,
		), false},
		{"struct parameter", "func (f Failure) With", decl(
			"type Inner struct{ n int }",
			"type Outer struct{ inner Inner }",
			"type Failure struct{ msg string }",
			`func (f Failure) With(o Outer) string { return f.msg }`,
		), false},
		{"method call", "func Use", decl(
			"type Failure struct{ msg string }",
			`func (f Failure) Error() string { return f.msg }`,
			`func Use(f *Failure) string { return f.Error() }`,
		), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped != tc.illTyped {
				t.Fatalf("type errors = %v, want an ill typed fixture: %t", report.TypeErrors, tc.illTyped)
			}
			result := wantResult(t, report, tc.src, analysis.TargetFunction, tc.anchor)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
			}
			if len(result.Time.Assumptions) != 0 || result.Space != nil {
				t.Errorf("an unknown bound carried facts: %+v", result)
			}
		})
	}
}

// TestGuardedStructValueReceiver covers the guard rule over the same receivers: a
// flat struct passes and a nested one does not. The declaration proof stays
// whole-body, so each guarded return keeps the standalone cost the rules give it.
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
	labeled := declarationOf(t, report, "Labeled")
	if got := describeBound(labeled); got != establishedBound {
		t.Fatalf("Labeled = %s, want %s\n  reason: %s", got, establishedBound, labeled.Reason)
	}
	if len(labeled.Time.Assumptions) != 0 || labeled.Space != nil {
		t.Errorf("Labeled carried storage or assumptions: %+v", labeled)
	}
	picked := declarationOf(t, report, "Picked")
	if got := describeBound(picked); got != boundUnknown {
		t.Errorf("Picked = %s, want %s\n  reason: %s", got, boundUnknown, picked.Reason)
	}
	for _, anchor := range []string{`return "unset"`, "return f.msg"} {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result for %s", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("the guarded return %s reports %s, want %s", anchor, got, boundUnknown)
		}
	}
}

// TestBrokenStructSpecReceivers covers the false positive the checker's field
// recovery made possible: a struct spec carrying a diagnostic of its own still
// yields recovered fields, and the recovered shapes alone cannot admit the
// receiver. The spec diagnostic is indexed by the checked struct's identity, and
// the well-typed sibling method in the same source stays proved.
func TestBrokenStructSpecReceivers(t *testing.T) {
	for _, tc := range []struct{ name, spec string }{
		{"duplicate field", `type R struct {
	Name string
	X    int
	X    string
}`},
		{"unresolved method parameter", `type R struct {
	Name string
	X    interface{ M(Missing) }
}`},
		{"unresolved element type", `type R struct {
	Name string
	X    []map[int]Missing
}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.spec,
				`func (r R) Text() string { return r.Name }`,
				"type Failure struct{ msg string }",
				`func (f Failure) Error() string { return f.msg }`)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatalf("fixture is well typed: %v", report.TypeErrors)
			}
			result := wantResult(t, report, src, analysis.TargetFunction, "func (r R) Text")
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
			}
			if len(result.Time.Assumptions) != 0 || result.Space != nil {
				t.Errorf("an unknown bound carried facts: %+v", result)
			}
			sibling := wantResult(t, report, src, analysis.TargetFunction, "func (f Failure) Error")
			if got := describeBound(sibling); got != establishedBound {
				t.Errorf("sibling bound = %s, want %s\n  reason: %s", got, establishedBound, sibling.Reason)
			}
		})
	}
}

// TestParenthesizedStructSpecReceiver covers the parenthesized spec form: a
// broken spec wrapped in parentheses is still indexed, and a valid one is still
// proved.
func TestParenthesizedStructSpecReceiver(t *testing.T) {
	broken := decl(
		"type R ((struct{X int; X int}))",
		`func (r R) Tag() string { return "tag" }`,
	)
	report, _ := analyzeSource(t, broken)
	if !report.IllTyped {
		t.Fatalf("fixture is well typed: %v", report.TypeErrors)
	}
	result := wantResult(t, report, broken, analysis.TargetFunction, "func (r R) Tag")
	if got := describeBound(result); got != boundUnknown {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
	}
	if len(result.Time.Assumptions) != 0 || result.Space != nil {
		t.Errorf("an unknown bound carried facts: %+v", result)
	}

	valid := decl(
		"type R ((struct{X int}))",
		`func (r R) Tag() string { return "tag" }`,
	)
	report, _ = analyzeSource(t, valid)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result = wantResult(t, report, valid, analysis.TargetFunction, "func (r R) Tag")
	if got := describeBound(result); got != establishedBound {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
	}
}

// TestConditionalViewReceiver covers the view over a struct receiver: a bound
// that reads len stays conditional over a receiver the rule admits, and the same
// view over a receiver whose spec the checker rejected stays unknown.
func TestConditionalViewReceiver(t *testing.T) {
	src := decl(
		"type Bag struct{ items []int }",
		`func (b Bag) Full() []int { return b.items[:len(b.items)] }`,
		`type R struct {
	Name  string
	items []int
	X     int
	X     string
}`,
		`func (r R) Full() []int { return r.items[:len(r.items)] }`,
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("fixture is well typed: %v", report.TypeErrors)
	}
	view := wantResult(t, report, src, analysis.TargetFunction, "func (b Bag) Full")
	if got := describeBound(view); got != conditionalBound {
		t.Fatalf("valid receiver bound = %s, want %s\n  reason: %s", got, conditionalBound, view.Reason)
	}
	if view.Time.Certainty != analysis.CertaintyConditional || len(view.Time.Assumptions) != 1 {
		t.Errorf("valid receiver assumptions: %+v", view.Time)
	}
	joined := strings.Join(view.Time.Evidence, " ")
	if !strings.Contains(joined, fieldCopy) {
		t.Errorf("valid receiver evidence omits the field copies: %s", joined)
	}
	broken := wantResult(t, report, src, analysis.TargetFunction, "func (r R) Full")
	if got := describeBound(broken); got != boundUnknown {
		t.Errorf("broken receiver bound = %s, want %s\n  reason: %s", got, boundUnknown, broken.Reason)
	}
}

// TestBrokenStructSpecReceiverInPackage covers the split selection: the types are
// declared in one file and the methods in another, so the spec diagnostic must
// travel with the checked struct across the selection. A valid sibling type is
// proved from the method file, a pointer receiver is not penalized for the same
// spec's diagnostic, and the len-bound view stays conditional over the valid
// receiver and unknown over the broken one.
func TestBrokenStructSpecReceiverInPackage(t *testing.T) {
	const types = `type Broken struct {
	Name string
	X    int
	X    string
}

type Sibling struct{ Name string }
`
	const methods = `func (b Broken) Text() string { return b.Name }
func (b *Broken) Head() string { return b.Name }
func (b Broken) Tail() string { return b.Name[:len(b.Name)] }
func (s Sibling) Label() string { return s.Name }
func (s Sibling) Tail() string { return s.Name[:len(s.Name)] }
`
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("types.go", types),
		packageInput("methods.go", methods),
	})
	reports := packageReports(t, files, set)
	if !reports[0].IllTyped {
		t.Fatalf("types.go is well typed: %v", reports[0].TypeErrors)
	}
	if reports[1].IllTyped {
		t.Fatalf("methods.go reports errors of its own: %v", reports[1].TypeErrors)
	}
	src := "package p\n" + methods + "\n"
	for _, anchor := range []string{"func (b Broken) Text", "func (b Broken) Tail"} {
		result := wantResult(t, reports[1], src, analysis.TargetFunction, anchor)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", anchor, got, boundUnknown, result.Reason)
		}
	}
	label := wantResult(t, reports[1], src, analysis.TargetFunction, "func (s Sibling) Label")
	if got := describeBound(label); got != establishedBound {
		t.Errorf("sibling label bound = %s, want %s\n  reason: %s", got, establishedBound, label.Reason)
	}
	head := wantResult(t, reports[1], src, analysis.TargetFunction, "func (b *Broken) Head")
	if got := describeBound(head); got != establishedBound {
		t.Errorf("pointer receiver bound = %s, want %s\n  reason: %s", got, establishedBound, head.Reason)
	}
	tail := wantResult(t, reports[1], src, analysis.TargetFunction, "func (s Sibling) Tail")
	if got := describeBound(tail); got != conditionalBound {
		t.Fatalf("sibling tail bound = %s, want %s\n  reason: %s", got, conditionalBound, tail.Reason)
	}
	if tail.Time.Certainty != analysis.CertaintyConditional || len(tail.Time.Assumptions) != 1 {
		t.Errorf("sibling tail assumptions: %+v", tail.Time)
	}
}
