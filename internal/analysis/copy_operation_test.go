package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The copy explanation states one relationship and grants no cost, so these
// expectations are the whole of what the rule may claim: the premise it rests
// on, the count it states over its two operands, the copy's own result count,
// and nothing else. They are restated here rather than shared with the rule, so
// a change to either wording fails a test.
const (
	// copyPremise is the one condition every explained copy carries, stated as
	// the condition it is: the explanation assumes the built-in rather than
	// asserting what no single file can show about its siblings.
	copyPremise = "assuming copy is the predeclared built-in, it writes into storage that already exists " +
		"and logically copies "
	// shorterOfTwo closes the count of two operands that are not one value.
	shorterOfTwo = "the shorter of the two lengths as they stand at this operation"
	// ownLength closes the count of one value copied into itself. It names the empty
	// case and refuses the reading the count does not support.
	ownLength = "its own length as it stands at this operation, which stays zero for an empty slice and " +
		"states nothing about how much data actually moves"
	// copyResult states the copy's own result count and keeps it apart from
	// whatever the enclosing declaration hands back.
	copyResult = ", and returns that count as the copy's own result, which is not a claim about what the " +
		"enclosing declaration hands back"
)

// copyExplains renders the one explanation a supported copy states.
func copyExplains(count, tail string) string {
	return copyPremise + count + ", " + tail + copyResult
}

// claimFreeOfMeasures asserts one result claims neither a bound nor any carried
// measure, whether or not it states the copy explanation.
func claimFreeOfMeasures(t *testing.T, result analysis.Result) {
	t.Helper()
	if result.Time.Supported() {
		t.Errorf("the result claims %s:\n  %s", describeBound(result), result.Reason)
	}
	if carriesAForeignFact(result) {
		t.Errorf("the result carries a fact: %+v", result)
	}
}

// refusesCopyFacts asserts one result states none of the copy explanation and
// claims neither a bound nor any carried measure.
func refusesCopyFacts(t *testing.T, result analysis.Result) {
	t.Helper()
	if strings.Contains(result.Reason, copyPremise) || strings.Contains(result.Reason, "logically copies") {
		t.Errorf("the result states the copy facts: %s", result.Reason)
	}
	claimFreeOfMeasures(t, result)
}

// TestCopyExplainsTheLogicalCountOfTwoOperands covers the shapes the rule reads
// and the one count each states.
//
// Reasoning: the predeclared copy writes into storage the caller already holds and
// moves the shorter of the two lengths, counted where the operation stands and in
// the unit the destination's own element type fixes. Two operands that name one
// value state that value's length alone, which is what an empty slice still has,
// and the same field reached through two different paths is two values even when
// the field object is one. Nothing here is a cost: the call, the statement holding
// it and the declaration around it all stay unknown, and the explanation is the
// only thing they gain.
func TestCopyExplainsTheLogicalCountOfTwoOperands(t *testing.T) {
	tests := []struct {
		name   string
		target string
		source string
		anchor string
		count  string
		tail   string
	}{
		{
			name:   "slice to slice",
			target: "Write",
			source: decl("func Write(dst, src []int) int { copy(dst, src); return len(dst) }"),
			anchor: "copy(dst, src)",
			count:  "min(len(dst), len(src)) elements",
			tail:   shorterOfTwo,
		},
		{
			name:   "byte slice from a string",
			target: "WriteToBuffer",
			source: decl("func WriteToBuffer(buffer []byte, str string) int { copy(buffer, str); return len(str) }"),
			anchor: "copy(buffer, str)",
			count:  "min(len(buffer), len(str)) bytes",
			tail:   shorterOfTwo,
		},
		{
			name:   "a slice into itself",
			target: "Self",
			source: decl("func Self(x []int) int { copy(x, x); return len(x) }"),
			anchor: "copy(x, x)",
			count:  "len(x) elements",
			tail:   ownLength,
		},
		{
			name:   "the same field of two values",
			target: "Merge",
			source: decl(
				"type P struct{ S []string }",
				"func Merge(a, b P) int { copy(a.S, b.S); return len(a.S) }",
			),
			anchor: "copy(a.S, b.S)",
			count:  "min(len(a.S), len(b.S)) elements",
			tail:   shorterOfTwo,
		},
		{
			name:   "the same field of one value",
			target: "Self",
			source: decl(
				"type P struct{ S []string }",
				"func Self(a P) int { copy(a.S, a.S); return len(a.S) }",
			),
			anchor: "copy(a.S, a.S)",
			count:  "len(a.S) elements",
			tail:   ownLength,
		},
		{
			name:   "one field through two paths",
			target: "Merge",
			source: decl(
				"type Inner struct{ S []int }",
				"type Mid struct{ I Inner }",
				"type Outer struct{ M Mid; I Inner }",
				"func Merge(o Outer) int { copy(o.M.I.S, o.I.S); return len(o.I.S) }",
			),
			anchor: "copy(o.M.I.S, o.I.S)",
			count:  "min(len(o.M.I.S), len(o.I.S)) elements",
			tail:   shorterOfTwo,
		},
		{
			name:   "a parenthesized reference",
			target: "Merge",
			source: decl(
				"type P struct{ S []string }",
				"func Merge(a, b P) int { copy((a).S, b.S); return len(a.S) }",
			),
			anchor: "copy((a).S, b.S)",
			count:  "min(len(a.S), len(b.S)) elements",
			tail:   shorterOfTwo,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			exact := copyExplains(tc.count, tc.tail)
			// The expression and the statement that holds it share a position, so the
			// kind is what tells the two apart. Each states the one explanation and
			// claims no bound and no measure from it.
			for _, kind := range []analysis.TargetKind{analysis.TargetExpression, analysis.TargetStatement} {
				result := onlyResultAt(t, report, tc.source, tc.anchor, kind, "")
				if !strings.Contains(result.Reason, exact) {
					t.Errorf("the %v states %q, want %q", kind, result.Reason, exact)
				}
				claimFreeOfMeasures(t, result)
			}
			// The enclosing refusal carries the same explanation, and the declaration
			// states no cost and no storage from it either.
			declaration := declarationOf(t, report, tc.target)
			if !strings.Contains(declaration.Reason, exact) {
				t.Errorf("the declaration states %q, want it to carry %q", declaration.Reason, exact)
			}
			claimFreeOfMeasures(t, declaration)
		})
	}
}

// TestCopyRefusesOperandsItCannotName covers the operands and invocations the rule
// must leave without the facts.
//
// Reasoning: every one of these holds an operand the rules cannot resolve to one
// existing slice value, an invocation the predeclared copy does not take, or a
// dependency the checker rejected. A recovered type is still a type, so the
// refusal is what keeps a computed operand, a promoted or an indirect path, a
// generic element and an unresolved member from reading as the plain operation
// they resemble. Each keeps the ordinary unknown and states none of the new
// wording.
func TestCopyRefusesOperandsItCannotName(t *testing.T) {
	tests := []struct {
		name   string
		source string
		anchor string
	}{
		{
			name:   "a computed destination",
			source: decl("func produced() []int { return nil }", "func Write(dst []int) int { copy(produced(), dst); return 0 }"),
			anchor: "copy(produced(), dst)",
		},
		{
			name:   "a slice expression source",
			source: decl("func Write(dst, src []int) int { copy(dst, src[:]); return 0 }"),
			anchor: "copy(dst, src[:])",
		},
		{
			name:   "an opaque source",
			source: decl(`import "github.com/example/nope/nope"`, "func Write(dst []int) int { copy(dst, nope.Value); return 0 }"),
			anchor: "copy(dst, nope.Value)",
		},
		{
			name: "an indirect field path",
			source: decl(
				"type P struct{ S []int }",
				"func Merge(a *P, b P) int { copy(a.S, b.S); return 0 }",
			),
			anchor: "copy(a.S, b.S)",
		},
		{
			name: "a promoted field path",
			source: decl(
				"type Q struct{ S []int }",
				"type P struct{ Q }",
				"func Merge(a, b P) int { copy(a.S, b.S); return 0 }",
			),
			anchor: "copy(a.S, b.S)",
		},
		{
			name:   "an ellipsis",
			source: decl("func Write(dst []int, src []int) int { copy(dst, src...) ; return 0 }"),
			anchor: "copy(dst, src...)",
		},
		{
			name:   "one argument",
			source: decl("func Write(dst []int) int { copy(dst); return 0 }"),
			anchor: "copy(dst)",
		},
		{
			name:   "a generic element",
			source: decl("func Write[T any](dst, src []T) int { copy(dst, src); return 0 }"),
			anchor: "copy(dst, src)",
		},
		{
			name: "a generic receiver",
			source: decl(
				"type Box[T any] struct{ S []int }",
				"func (b Box[T]) Merge(a, c Box[T]) int { copy(a.S, c.S); return 0 }",
			),
			anchor: "copy(a.S, c.S)",
		},
		{
			name:   "a shadowed copy",
			source: decl("func copy(dst, src []int) {}", "func Write(dst, src []int) int { copy(dst, src); return 0 }"),
			anchor: "copy(dst, src)",
		},
		{
			name: "element types the copy does not accept",
			source: decl(
				"type P struct{ S []int; T []string }",
				"func Merge(a P) int { copy(a.S, a.T); return 0 }",
			),
			anchor: "copy(a.S, a.T)",
		},
		{
			name:   "storage the checker rejected",
			source: decl("var dst []int", "var dst []int", "func Write(src []int) int { copy(dst, src); return 0 }"),
			anchor: "copy(dst, src)",
		},
		{
			name: "an element the checker could not settle",
			source: decl(
				`import "github.com/example/nope/nope"`,
				"type P struct{ S []nope.Missing }",
				"func Merge(a, b P) int { copy(a.S, b.S); return 0 }",
			),
			anchor: "copy(a.S, b.S)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			refusesCopyFacts(t, onlyResultAt(t, report, tc.source, tc.anchor, analysis.TargetExpression, ""))
		})
	}
}

// TestCopyRefusesWhatTheCheckerRejected covers the declarations the shared
// semantic premise refuses: a type the source declares twice, an element the
// checker rejected under a slice, a missing name ahead of the copy and a copy in
// a closure. A recovered operand can rest on any of these and still hold a usable
// type, so the copy rule reads the declaration's own premise before it states
// anything, and the healthy neighbor beside each keeps the bound it earns.
func TestCopyRefusesWhatTheCheckerRejected(t *testing.T) {
	const healthyPeer = "func Good(x int) int { return x + 1 }"
	tests := []struct {
		name     string
		declared string
		source   string
	}{
		{
			name:     "a type declared twice",
			declared: "Work",
			source: decl(
				"type P struct{ S []int }",
				"type P struct{ S []int }",
				"func Work(a, b P) int { copy(a.S, b.S); return 0 }",
				healthyPeer,
			),
		},
		{
			name:     "an alias over a type declared twice",
			declared: "Work",
			source: decl(
				"type P = Q",
				"type Q struct{ S []int }",
				"type Q struct{ S []int }",
				"func Work(a, b P) int { copy(a.S, b.S); return 0 }",
				healthyPeer,
			),
		},
		{
			name:     "a rejected element under a slice",
			declared: "Work",
			source: decl(
				"type I int",
				"type I int",
				"type P struct{ S []I }",
				"func Work(a, b P) int { copy(a.S, b.S); return 0 }",
				healthyPeer,
			),
		},
		{
			name:     "a missing name ahead of the copy",
			declared: "Work",
			source: decl(
				"type P struct{ S []int }",
				"func Work(a, b P) int { _ = missing; copy(a.S, b.S); return 0 }",
				healthyPeer,
			),
		},
		{
			name:     "a closure in a generic declaration",
			declared: "G",
			source: decl(
				"type P struct{ S []int }",
				"func G[T any](a, b P) int { _ = func() { copy(a.S, b.S) }; return 0 }",
				healthyPeer,
			),
		},
		{
			name:     "a copy in a closure beside a sound declaration",
			declared: "G",
			source: decl(
				"type P struct{ S []int }",
				"func G(a, b P) int { _ = func() { copy(a.S, b.S) }; return 0 }",
				healthyPeer,
			),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			refusesCopyFacts(t, onlyResultAt(t, report, tc.source, "copy(a.S, b.S)", analysis.TargetExpression, ""))
			refusesCopyFacts(t, declarationOf(t, report, tc.declared))
			if got := describeBound(declarationOf(t, report, "Good")); got != establishedBound {
				t.Errorf("Good states %s, want %s", got, establishedBound)
			}
		})
	}
}

// TestCopyReadsTheWholeSelection covers the copy in either physical file order of
// the selection: a type declared twice in either file refuses the copy beside it
// in both orders, and the sound selection states the one explanation the isolated
// file does. The healthy neighbor keeps its bound in either state.
func TestCopyReadsTheWholeSelection(t *testing.T) {
	const work = "func Work(a, b P) int { copy(a.S, b.S); return 0 }\n\nfunc Good(x int) int { return x + 1 }"
	const sound = "type P struct{ S []int }"
	for _, tc := range []struct {
		name   string
		peers  string
		states bool
	}{
		{"a type declared twice", sound + "\n\n" + sound, false},
		{"a sound type declared once", sound, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, bodies := range [2][2]string{{tc.peers, work}, {work, tc.peers}} {
				files, set := syntax.DiscoverTogether([]source.Snapshot{
					packageInput("a.go", bodies[0]), packageInput("z.go", bodies[1])})
				reports := packageReports(t, files, set)
				index := -1
				for i, report := range reports {
					if declaresFunction(report, "Work") {
						index = i
					}
				}
				if index < 0 {
					t.Fatal("no report of the selection declares Work")
				}
				report := reports[index]
				src := "package p\n" + bodies[index] + "\n"
				call := onlyResultAt(t, report, src, "copy(a.S, b.S)", analysis.TargetExpression, "")
				if tc.states {
					want := copyExplains("min(len(a.S), len(b.S)) elements", shorterOfTwo)
					if !strings.Contains(call.Reason, want) {
						t.Errorf("the copy states %q, want %q", call.Reason, want)
					}
				} else if strings.Contains(call.Reason, copyPremise) ||
					strings.Contains(call.Reason, "logically copies") {
					t.Errorf("the refused copy states the copy facts: %s", call.Reason)
				}
				claimFreeOfMeasures(t, call)
				work := declarationOf(t, report, "Work")
				if !tc.states && strings.Contains(work.Reason, copyPremise) {
					t.Errorf("the refused declaration states the copy facts: %s", work.Reason)
				}
				claimFreeOfMeasures(t, work)
				if got := describeBound(declarationOf(t, report, "Good")); got != establishedBound {
					t.Errorf("Good states %s, want %s", got, establishedBound)
				}
			}
		})
	}
}

// TestCopyParensDoNotEnterTheClone covers the eligibility the clone family held
// before the copy explanation existed: both operands must be the bare objects the
// checker resolved for them, so a parenthesized operand keeps the family's
// unknown and states no storage. The copy explanation still reads the
// parenthesized path, which is the one reader transparency serves.
func TestCopyParensDoNotEnterTheClone(t *testing.T) {
	src := decl(
		"func Dup(xs []int) []int { out := make([]int, len(xs)); copy((out), (xs)); return out }",
		"func Plain(xs []int) []int { out := make([]int, len(xs)); copy(out, xs); return out }",
	)
	report, _ := analyzeSource(t, src)
	dup := declarationOf(t, report, "Dup")
	if got := describeBound(dup); got != boundUnknown {
		t.Errorf("Dup reports %s, want unknown:\n  %s", got, dup.Reason)
	}
	if dup.Space != nil {
		t.Errorf("Dup carries a storage measure: %+v", dup.Space)
	}
	call := onlyResultAt(t, report, src, "copy((out), (xs))", analysis.TargetExpression, "")
	if want := copyExplains("min(len(out), len(xs)) elements", shorterOfTwo); !strings.Contains(call.Reason, want) {
		t.Errorf("the copy states %q, want %q", call.Reason, want)
	}
	// The matched control: the bare form still earns the canonical clone bound.
	plain := declarationOf(t, report, "Plain")
	if got := describeBound(plain); got != "Θ(1 + n)/conditional" {
		t.Errorf("Plain reports %s, want the conditional clone bound:\n  %s", got, plain.Reason)
	}
	if plain.Space == nil {
		t.Error("Plain carries no storage measure")
	}
}

// TestCopyLeavesNeighborsAlone covers a supported declaration beside an explained
// copy. A copy the rules explain or refuse is one call, so the neighbor keeps the
// bound its own shape earns.
func TestCopyLeavesNeighborsAlone(t *testing.T) {
	src := decl(
		"func Good(a, b int) int { return a + b }",
		"func Write(dst, src []int) int { copy(dst, src); return len(dst) }",
	)
	report, _ := analyzeSource(t, src)
	good := declarationOf(t, report, "Good")
	if got := describeBound(good); got != establishedBound {
		t.Errorf("Good states %s, want %s:\n  %s", got, establishedBound, good.Reason)
	}
	if !strings.Contains(declarationOf(t, report, "Write").Reason, copyPremise) {
		t.Errorf("the copy declaration lost its explanation:\n%s", dumpResults(report))
	}
}
