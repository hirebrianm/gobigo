package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

const fixedCountFile = `package demo

const Max = 4

type Rank int

func twice(n int) int { return n + n }

// Supported: the bound is the header's own literal, the index is declared fresh, and
// every body statement is straight-line local scalar work the allowlist covers.
func Fixed() int { total := 0; for i := 0; i < 12; i++ { total += i }; return total }
func Work(x int) int { for j := 0; j < 8; j++ { x++ }; return x }
func Blank() int { total := 0; for k := 0; k < 3; k++ { }; return total }
func Never() int { total := 0; for k := 0; k < 0; k++ { total++ }; return total }
func Grouped() int { total := 0; for k := 0; k < 1_0; k++ { total += k }; return total }
func (r Rank) Steps() int { total := 0; for k := 0; k < 6; k++ { total += k }; return total }

// Supported with a local the body declares itself: a short declaration of a scalar
// literal is on the same allowlist of straight-line work a range body is held to.
func Local() int { total := 0; for k := 0; k < 12; k++ { step := 1; total += step }; return total }

// Supported with a precondition beside the loop: the len read keeps its assumption, and
// the composition carries it into the declaration while the loop stays unconditional.
func Padded(xs []int) int { total := len(xs); for i := 0; i < 4; i++ { total += i }; return total }

// Supported with the post statement spelling one step other ways: the compound
// assignment and the sum in either order each advance the fresh index by one.
func PlusOne() int { total := 0; for i := 0; i < 12; i += 1 { total += i }; return total }
func ReverseSum() int { total := 0; for i := 0; i < 12; i = 1 + i { total += i }; return total }

// Supported with a named limit: the checker resolves Max to an untyped int constant,
// so the loop counts its four passes exactly as the literal would.
func Elsewhere() int { total := 0; for i := 0; i < Max; i++ { total += i }; return total }

// Refused headers: a dynamic or computed bound, an index the header does not declare
// fresh, a post statement over another counter, a bound written as a float literal,
// and a guard of another shape.
func Named(limit int) int { total := 0; for i := 0; i < limit+1; i++ { total += i }; return total }
func AlienPost(step int) int { total := 0; for i := 0; i < 5; step++ { total += i }; return total }
func Fraction() int { total := 0; for i := 0; i < 4.0; i++ { total += i }; return total }
func StartFromInput(n int) int { total := 0; for i := -n; i < 8; i++ { total += i }; return total }
func Started() int { total := 0; for i := 1; i < 12; i++ { total += i }; return total }
func Assigned() int { total := 0; var i int; for i = 0; i < 12; i++ { total += i }; return total }
func Ceiled() int { total := 0; for i := 0; i <= 12; i++ { total += i }; return total }
func Strided() int { total := 0; for i := 0; i < 12; i += 2 { total += i }; return total }
func SumStride() int { total := 0; for i := 0; i < 12; i = i + 2 { total += i }; return total }
func AlienAssign(step int) int { total := 0; for i := 0; i < 5; step = step + 1 { total += i }; return total }
func Backed() int { total := 0; for i := 0; i < 12; i-- { total += i }; return total }
func Alien(i int) int { total := 0; for k := 0; i < 4; k++ { total++ }; return total }
func Overflow() int { total := 0; for k := 0; k < 9223372036854775808; k++ { total++ }; return total }

// Refused bodies: the index is stored into or reset, and work that reads or writes
// somewhere the allowlist does not cover, whether it is the body's first statement or
// one it follows.
func Guarded() int { total := 0; for k := 0; k < 12; k++ { k++ }; return total }
func Reset() int { total := 0; for k := 0; k < 5; k++ { k = 0; total += k }; return total }
func Opaque(f func(int) int) int { total := 0; for k := 0; k < 5; k++ { total += k; total += f(k) }; return total }
func Indexed(xs []int) int { total := 0; for k := 0; k < 12; k++ { total += xs[k] }; return total }

// Scanned is the indexed sum's near miss: the element read is xs[i+1], not xs[i], so
// neither the fixed-count rule nor the indexed-sum rule accepts this body.
func Scanned(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i+1] }; return total }
func Called() int { total := 0; for k := 0; k < 12; k++ { total += twice(k) }; return total }
func Branched() int { total := 0; for k := 0; k < 12; k++ { if k > 3 { total++ } }; return total }
func Layered() int { total := 0; for k := 0; k < 12; k++ { for j := 0; j < 4; j++ { total += j } }; return total }
func Early() int { total := 0; for k := 0; k < 12; k++ { return total }; return total }

// Refused declarations: a type error, and a loop that is not a direct statement of the
// body of a non-generic declaration.
func Broken() int { total := 0; for k := 0; k < 12; k++ { total += k }; return total + missing }
func Wrapped() int { if true { for k := 0; k < 4; k++ { }; return 0 }; return 0 }
`

func TestFixedCountLoopConstantTime(t *testing.T) {
	report, _ := analyzeSource(t, fixedCountFile)
	for _, expectation := range []struct {
		anchor      string
		bound       string
		assumptions int
	}{
		{"func Fixed", establishedBound, 0},
		{"func Work", establishedBound, 0},
		{"func Blank", establishedBound, 0},
		{"func Never", establishedBound, 0},
		{"func Grouped", establishedBound, 0},
		{"func (r Rank) Steps", establishedBound, 0},
		{"func Local", establishedBound, 0},
		{"func Padded", conditionalBound, 1},
		{"func PlusOne", establishedBound, 0},
		{"func ReverseSum", establishedBound, 0},
		{"func Elsewhere", establishedBound, 0},
		{"func Named", boundUnknown, 0},
		{"func AlienPost", boundUnknown, 0},
		{"func Fraction", boundUnknown, 0},
		{"func Scanned", boundUnknown, 0},
		{"func StartFromInput", boundUnknown, 0},
		{"func Started", boundUnknown, 0},
		{"func Assigned", boundUnknown, 0},
		{"func Ceiled", boundUnknown, 0},
		{"func Strided", boundUnknown, 0},
		{"func SumStride", boundUnknown, 0},
		{"func AlienAssign", boundUnknown, 0},
		{"func Backed", boundUnknown, 0},
		{"func Alien", boundUnknown, 0},
		{"func Overflow", boundUnknown, 0},
		{"func Guarded", boundUnknown, 0},
		{"func Reset", boundUnknown, 0},
		{"func Opaque", boundUnknown, 0},
		{"func Indexed", boundUnknown, 0},
		{"func Called", boundUnknown, 0},
		{"func Branched", boundUnknown, 0},
		{"func Layered", boundUnknown, 0},
		{"func Early", boundUnknown, 0},
		{"func Broken", boundUnknown, 0},
		{"func Wrapped", boundUnknown, 0},
	} {
		result := findResult(t, report, fixedCountFile, analysis.TargetFunction, expectation.anchor)
		if result == nil {
			t.Fatalf("no function result for %q", expectation.anchor)
		}
		if got := describeBound(*result); got != expectation.bound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s",
				expectation.anchor, got, expectation.bound, result.Reason)
		}
		if expectation.bound != boundUnknown && len(result.Time.Evidence) == 0 {
			t.Errorf("%s: a supported bound carries no evidence", expectation.anchor)
		}
		if got := len(result.Time.Assumptions); got != expectation.assumptions {
			t.Errorf("%s: %d assumptions, want %d: %v", expectation.anchor, got,
				expectation.assumptions, result.Time.Assumptions)
		}
		if result.Space != nil {
			t.Errorf("%s: unexpected space measure", expectation.anchor)
		}
	}
}

// TestFixedCountLoopStatesOnlyItsOwnTime covers what this proof adds and nothing
// else: the loop reports its own constant per entry, and no count, cumulative work or
// storage record rides beside it.
func TestFixedCountLoopStatesOnlyItsOwnTime(t *testing.T) {
	report, _ := analyzeSource(t, fixedCountFile)
	loop := findResult(t, report, fixedCountFile, analysis.TargetStatement, "for i := 0; i < 12; i++ {")
	if loop == nil {
		t.Fatal("no statement result for the loop of Fixed")
	}
	if got := describeBound(*loop); got != establishedBound {
		t.Errorf("the loop reports %s, want %s\n  reason: %s", got, establishedBound, loop.Reason)
	}
	if loop.Trips != nil || loop.Cumulative != nil || loop.Halving != nil || loop.Indexed != nil ||
		loop.Triangular != nil || loop.NestedRanges != nil || loop.Space != nil {
		t.Errorf("the fixed-count loop carries a fact this proof does not establish: trips=%v cumulative=%v "+
			"halving=%v indexed=%v triangular=%v nested=%v space=%v",
			loop.Trips, loop.Cumulative, loop.Halving, loop.Indexed, loop.Triangular, loop.NestedRanges,
			loop.Space)
	}
	if len(loop.Time.Assumptions) != 0 {
		t.Errorf("the loop carries assumptions it does not depend on: %v", loop.Time.Assumptions)
	}
}

// TestFixedCountLoopRefusalsKeepTheOrdinaryReason covers what a loop this rule declines
// is told. None of them is left with a reason of its own, so each names the ordinary
// unknown for a loop.
func TestFixedCountLoopRefusalsKeepTheOrdinaryReason(t *testing.T) {
	report, _ := analyzeSource(t, fixedCountFile)
	for _, anchor := range []string{
		"for i := 0; i < limit+1; i++ {",
		"for i := 0; i < 5; step++ {",
		"for i := 0; i < 4.0; i++ {",
		"for i := 0; i < len(xs); i++ {",
		"for i := 1; i < 12; i++ {",
		"for i = 0; i < 12; i++ {",
		"for i := 0; i <= 12; i++ {",
		"for i := 0; i < 12; i += 2 {",
		"for i := 0; i < 12; i-- {",
		"for k := 0; i < 4; k++ {",
		"for k := 0; k < 12; k++ { k++ }",
		"for k := 0; k < 5; k++ { k = 0; total += k }",
		"for k := 0; k < 5; k++ { total += k; total += f(k) }",
		"for k := 0; k < 12; k++ { total += xs[k] }",
		"for k := 0; k < 12; k++ { total += twice(k) }",
		"for k := 0; k < 12; k++ { if k > 3 { total++ } }",
		"for k := 0; k < 12; k++ { for j := 0; j < 4; j++ { total += j } }",
		"for k := 0; k < 12; k++ { return total }",
		// A problem elsewhere in the declaration leaves this loop's own shape intact, so
		// only the declaration's health check can refuse it.
		"for k := 0; k < 12; k++ { total += k }",
	} {
		loop := findResult(t, report, fixedCountFile, analysis.TargetStatement, anchor)
		if loop == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if describeBound(*loop) != boundUnknown {
			t.Errorf("%s: loop reports %s, want it to stay unknown", anchor, describeBound(*loop))
		}
		if !strings.Contains(loop.Reason, "could not prove this loop's total cost") {
			t.Errorf("%s: reason %q does not name the ordinary unknown for a loop", anchor, loop.Reason)
		}
	}
}

// TestFixedCountDescendingLoop covers the direct position's descending header: a
// fresh index counts down from a fixed start through one of the four positive guards
// and one of the three one-step decrements. The zero and MaxInt starts are the
// boundaries — the first runs no passes and only setup runs, the second is the
// largest start the guard stops at zero without a wrap — and both keep the proof.
// Each scope reports the same established Θ(1), and the loop's evidence words the
// descent and never the ascent.
func TestFixedCountDescendingLoop(t *testing.T) {
	for _, testCase := range []struct{ decl, fn string }{
		{"", "func Fixed() int { total := 0; for i := 4; i > 0; i-- { total += i }; return total }"},
		{"", "func Fixed() int { total := 0; for i := 4; 0 < i; i-- { total += i }; return total }"},
		{"", "func Fixed() int { total := 0; for i := 4; i >= 1; i -= 1 { total += i }; return total }"},
		{"", "func Fixed() int { total := 0; for i := 4; 1 <= i; i = i - 1 { total += i }; return total }"},
		{"const Passes = 2 * 4", "func Fixed() int { total := 0; for i := Passes; i > 0; i-- { total += i }; return total }"},
		// The boundaries: a zero start runs no passes and only setup runs, and a start
		// at the integer type's maximum is the largest the guard stops at zero.
		{"", "func Fixed() int { total := 0; for i := 0; i > 0; i-- { total += i }; return total }"},
		{"", "func Fixed() int { total := 0; for i := 9223372036854775807; i > 0; i-- { total += i }; return total }"},
	} {
		src := decl(testCase.decl, testCase.fn)
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.fn, report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "Fixed"),
			"loop":        resultAt(t, report, src, "for i := "),
		} {
			if got := describeBound(result); got != establishedBound {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					testCase.fn, label, got, establishedBound, result.Reason)
			}
			if len(result.Time.Evidence) == 0 || len(result.Time.Assumptions) != 0 ||
				carriesAForeignFact(result) {
				t.Errorf("%s %s: unexpected evidence or additional facts: %+v",
					testCase.fn, label, result)
			}
		}
		evidence := strings.Join(resultAt(t, report, src, "for i := ").Time.Evidence, " ")
		if !strings.Contains(evidence, "decreases by one") || strings.Contains(evidence, "increases by one") ||
			strings.Contains(evidence, "starts at zero") {
			t.Errorf("%s: the loop does not word its descent: %s", testCase.fn, evidence)
		}
	}
}

// TestFixedCountDescendingLoopRefusals states what the direct position's descending
// header declines when no other rule can apply: a dynamic start in a declaration the
// integer traversal rule cannot claim, a start the checker resolves to a shadowing
// local instead of the constant, and a body that writes the index. Each leaves the
// declaration and the loop unknown, and the loop keeps the ordinary unknown for a
// loop.
func TestFixedCountDescendingLoopRefusals(t *testing.T) {
	for _, testCase := range []struct{ decl, fn string }{
		{"", "func Fixed(n, limit int) int { total := 0; for i := limit; i > 0; i-- { total += i }; return total }"},
		{"const Passes = 2", "func Fixed() int { Passes := 3; total := 0; for i := Passes; i > 0; i-- { total += i }; return total }"},
		{"", "func Fixed() int { total := 0; for i := 4; i > 0; i-- { i = 0; total += i }; return total }"},
	} {
		src := decl(testCase.decl, testCase.fn)
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.fn, report.TypeErrors)
		}
		f := declarationOf(t, report, "Fixed")
		loop := resultAt(t, report, src, "for i := ")
		if describeBound(f) != boundUnknown || describeBound(loop) != boundUnknown ||
			len(f.Time.Assumptions) != 0 || len(loop.Time.Assumptions) != 0 ||
			!strings.Contains(loop.Reason, "could not prove this loop's total cost") {
			t.Errorf("%s: unexpected proof: %s / %s", testCase.fn, f.Reason, loop.Reason)
		}
	}
}

// TestFixedCountGuardSpelling covers the fixed-count header's strict comparison in its
// two spellings, against the canonical control, the zero and one boundaries and the
// near misses beside them.
//
// Reasoning: `i < 12` and `12 > i` test the same strict upper bound, so both spellings
// prove the same constant number of passes, whether the limit is a literal or a named
// constant.
func TestFixedCountGuardSpelling(t *testing.T) {
	for _, testCase := range []struct {
		loop string
		want string
	}{
		{"for i := 0; i < 12; i++ { total += i }", establishedBound},
		{"for i := 0; 12 > i; i++ { total += i }", establishedBound},
		{"for i := 0; 0 > i; i++ { total += i }", establishedBound},
		{"for i := 0; 1 > i; i++ { total += i }", establishedBound},
		{"for i := 0; Max > i; i++ { total += i }", establishedBound},
		{"for i := 0; 12 >= i; i++ { total += i }", boundUnknown},
	} {
		src := decl("const Max = 4", "func Fixed() int { total := 0; "+testCase.loop+"; return total }")
		report, _ := analyzeSource(t, src)
		scopes := []struct {
			name   string
			result analysis.Result
		}{
			{"declaration", wantResult(t, report, src, analysis.TargetFunction, "func Fixed")},
			{"loop", wantResult(t, report, src, analysis.TargetStatement, "for i := 0;")},
		}
		for _, scope := range scopes {
			if got := describeBound(scope.result); got != testCase.want {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					testCase.loop, scope.name, got, testCase.want, scope.result.Reason)
			}
			if testCase.want != boundUnknown && len(scope.result.Time.Evidence) == 0 {
				t.Errorf("%s %s: a supported bound carries no evidence", testCase.loop, scope.name)
			}
		}
	}
}

func TestIntegerRangeTime(t *testing.T) {
	const header = `package demo
const Max = 4
func twice(n int) int { return n + n }
func Probe(n int) int {
	total := 0
`
	for _, tc := range []struct {
		code string
		want string
	}{
		{"for range 5 { total += 2 }", establishedBound},
		{"for i := range 12 { total += i }", establishedBound},
		{"for i := range 0 { total += i }", establishedBound},
		{"for i := range 9223372036854775807 { total += i }", establishedBound},
		{"for range 9223372036854775808 { total++ }", boundUnknown},
		{"for range n+1 { total++ }", boundUnknown},
		{"for range -5 { total++ }", boundUnknown},
		{"for range 'x' { total++ }", boundUnknown},
		{"for range int64(5) { total++ }", boundUnknown},
		{"for range Max { total++ }", establishedBound},
		{"for n = range 5 { total += n }", boundUnknown},
		{"for i := range 5 { i++; total += i }", boundUnknown},
		{"for i := range 5 { total += twice(i) }", boundUnknown},
		{"for i := range 5 { if i > 2 { total++ } }", boundUnknown},
		{"for range 5 { for range 3 { total++ } }", boundUnknown},
		{"for i := range 5 { total += i }; total += missing", boundUnknown},
	} {
		src := header + tc.code + "\nreturn total\n}"
		report, _ := analyzeSource(t, src)
		decl := findResult(t, report, src, analysis.TargetFunction, "func Probe")
		loop := findResult(t, report, src, analysis.TargetStatement, "for ")
		if decl == nil || loop == nil {
			t.Fatalf("%s missing declaration or loop", tc.code)
		}
		for _, result := range []*analysis.Result{decl, loop} {
			if got := describeBound(*result); got != tc.want {
				t.Errorf("%s got %s, want %s (%s)", tc.code, got, tc.want, result.Reason)
			}
			if tc.want == establishedBound && len(result.Time.Evidence) == 0 {
				t.Errorf("%s missing evidence", tc.code)
			}
			if len(result.Time.Assumptions) != 0 || carriesAForeignFact(*result) {
				t.Errorf("%s has unexpected assumptions or additional facts", tc.code)
			}
		}
		if tc.want == boundUnknown &&
			!strings.Contains(loop.Reason, "the total cost of this range loop is not established") {
			t.Errorf("%s unexpected refusal reason %q", tc.code, loop.Reason)
		}
	}
}

func TestFixedBodyRangeScopes(t *testing.T) {
	for _, testCase := range []struct{ body, inner string }{
		{"for _,v:=range xs {for i:=0;i<4;i++ {total+=i*v}}", "for i:=0"},
		{"for range xs {for i:=0;i<3;i++ {total+=i}}", "for i:=0"},
		{"for k,v:=range xs {for i:=0;i<2;i++ {total+=k+v+i}}", "for i:=0"},
		{"for range xs {for i:=0;i<0;i++ {total++}}", "for i:=0"},
		{"for k:=range xs {for i:=0;i<4;i++ {total+=k}}", "for i:=0"},
		{"for _,v:=range xs {for j:=range 4 {total+=j*v}}", "for j:=range 4"},
		{"for _,v:=range xs {for range 4 {total+=v}}", "for range 4"},
		{"for _,v:=range xs {for j:=range 0x4 {total+=j*v}}", "for j:=range 0x4"},
		{"for range xs {for j:=range 0 {total+=j}}", "for j:=range 0"},
		{"for k,v:=range xs {for j:=range 2 {total+=k+v+j}}", "for j:=range 2"},
		// The same two inner forms under a named limit: the constant fixes the
		// inner block, and the outer scan keeps its own count and cumulative work.
		{"for _,v:=range xs {for i:=0;i<Passes;i++ {total+=i*v}}", "for i:=0"},
		{"for range xs {for j:=range Passes {total+=j}}", "for j:=range Passes"},
		// Zero is a fixed inner limit too: the block never runs and the entry still
		// pays its setup, so the outer scan keeps its own count and cumulative work.
		{"for _,v:=range xs {for i:=0;i<Zero;i++ {total+=i*v}}", "for i:=0"},
	} {
		body := testCase.body
		src := decl("const Passes = 2", "const Zero = 0", "func F(xs []int)int{total:=0;"+body+";return total}")
		report, _ := analyzeSource(t, src)
		f := declarationOf(t, report, "F")
		outer := resultAt(t, report, src, "for ")
		inner := resultAt(t, report, src, testCase.inner)
		statement := resultAt(t, report, src, "total+")
		if describeBound(f) != linearBound || carriesAForeignFact(f) ||
			len(f.Time.Evidence) == 0 || len(f.Time.Assumptions) != 0 {
			t.Fatalf("%s: declaration: %+v", body, f)
		}
		trips := outer.Trips
		if describeBound(outer) != linearBound || trips == nil || trips.Dimension != f.Time.Dimension ||
			trips.Dimension.Symbol != "n" || trips.Certainty != analysis.CertaintyEstablished ||
			trips.Scope != "per entry into this loop" || len(outer.Time.Evidence) == 0 ||
			len(outer.Time.Assumptions) != 0 || outer.Cumulative != nil || outer.NestedRanges != nil || outer.Space != nil {
			t.Fatalf("%s: traversal: %+v", body, outer)
		}
		evidence := strings.Join(trips.Evidence, " ")
		if !strings.Contains(evidence, "fixed-count") || strings.Contains(evidence, "straight-line") {
			t.Errorf("%s: traversal evidence: %s", body, evidence)
		}
		work := inner.Cumulative
		if describeBound(inner) != establishedBound || work == nil || work.Count != "n" ||
			work.Expression != "n" || work.Over != analysis.CumulativeRange || work.Dimension != trips.Dimension ||
			inner.Trips != nil || inner.NestedRanges != nil || inner.Space != nil || len(inner.Time.Assumptions) != 0 {
			t.Errorf("%s: counted loop: %+v, work: %+v", body, inner, work)
		}
		if describeBound(statement) != establishedBound || carriesAForeignFact(statement) {
			t.Errorf("%s: inner statement: %+v", body, statement)
		}
	}
}

// TestFixedBodyRangeRefusals states what the fixed-work-per-element proof declines. Every
// body except those marked illTyped type-checks, so for the others the refusal is this
// rule's own and not the checker's.
func TestFixedBodyRangeRefusals(t *testing.T) {
	const prefix = "func F(xs []int,limit int)int{total:=0;"
	for _, testCase := range []struct {
		body string
		// illTyped marks a body the checker refuses on its own, an undefined name and a
		// limit literal too large for an int, which is unproved before this rule is
		// reached and so proves nothing about the rule.
		illTyped bool
	}{
		{"for _,v:=range xs {for i:=0;i<4;i++ {total+=i*v};total++}", false},
		{"for range xs {for i:=0;i<4;i++ {for j:=0;j<2;j++ {total+=i*j}}}", false},
		{"for range xs {for i:=0;i<limit;i++ {total+=i}}", false},
		{"for range xs {for i:=1;i<4;i++ {total+=i}}", false},
		{"for _,v:=range xs {for i:=0;i<4;i++ {v=i;total+=v}}", false},
		{"for k,v:=range xs {for i:=0;i<4;i++ {k=i;total+=v+k}}", false},
		{"for range xs {for i:=0;i<4;i++ {i=0;total+=i}}", false},
		{"for range xs {for i:=0;i<4;i++ {total+=twice(i)}}", false},
		{"for range xs {for i:=0;i<4;i++ {total+=xs[i]}}", false},
		{"for range xs {for i:=0;i<4;i++ {if i>1{total+=i}}}", false},
		{"for range xs {for i:=0;i<4;i++ {total+=i}};total+=missing", true},
		{"var i int;for i=range xs {for j:=0;j<4;j++ {total+=i+j}}", false},
		{"local:=xs;for range local {for i:=0;i<4;i++ {total+=i}}", false},
		// The same refusals for the shorter range form of the inner loop: a limit that
		// is not a fixed integer bound, an index the header does not declare fresh, a
		// write to any loop variable of either loop, and an indexed read no key
		// licenses.
		{"for range xs {for range limit {total++}}", false},
		{"for _,v:=range xs {for range 'x' {total+=v}}", false},
		{"var j int;for range xs {for j=range 4 {total+=j}}", false},
		{"for range xs {for j:=range 9223372036854775808 {total+=j}}", true},
		{"for _,v:=range xs {for j:=range 4 {v=j;total+=v}}", false},
		{"for k,v:=range xs {for j:=range 4 {k=j;total+=v+k}}", false},
		{"for _,v:=range xs {for j:=range 4 {j=0;total+=j+v}}", false},
		{"for range xs {for j:=range 4 {total+=xs[j]}}", false},
		{"for k:=range xs {for range 3 {total+=xs[k]}}", false},
		// The named inner limits join the same refusals: a write to the counted index,
		// an indexed read no key licenses, and a local that shadows the constant at the
		// bound each leave the whole proof out.
		{"for range xs {for i:=0;i<Passes;i++ {i=0;total+=i}}", false},
		{"for range xs {for j:=range Passes {total+=xs[j]}}", false},
		{"Passes:=2;for range xs {for i:=0;i<Passes;i++ {total+=i}}", false},
	} {
		body := testCase.body
		src := decl("const Passes = 2", "func twice(n int)int{return n+n}", prefix+body+";return total}")
		report, _ := analyzeSource(t, src)
		if report.IllTyped != testCase.illTyped {
			t.Errorf("%s: type diagnostics = %v, want ill-typed %v", body, report.TypeErrors, testCase.illTyped)
		}
		f := declarationOf(t, report, "F")
		loop := resultAt(t, report, src, "for ")
		if f.Supported() || len(f.Time.Assumptions) != 0 || loop.Supported() || loop.Trips != nil || loop.Cumulative != nil ||
			!strings.Contains(loop.Reason, "the total cost of this range loop is not established") {
			t.Errorf("%s: unexpected declaration or loop proof: %s / %s", body, f.Reason, loop.Reason)
		}
	}
	src := decl("type Box[T any] struct{}", "func (b Box[T]) Probe(xs []int){for range xs {for i:=0;i<4;i++ {}}}")
	report, _ := analyzeSource(t, src)
	if r := resultAt(t, report, src, "for range"); r.Supported() || r.Trips != nil {
		t.Errorf("generic receiver: %+v", r)
	}
}

// TestFixedCountNamedLimits covers a named nonnegative int constant as the fixed limit
// of both header forms. A named constant fixes the count at its declaration, so its
// own value may be any expression the checker can evaluate, such as 2 * 4, while the
// header stays one name. The constant may be declared as untyped int, as int or
// through an alias of either, and the counted guard admits its two strict spellings
// alike. Zero is a count a fixed loop header itself states: the body never runs and
// the setup still runs, so an empty fixed loop keeps its Θ(1).
func TestFixedCountNamedLimits(t *testing.T) {
	const counted = "func Fixed() int { total := 0; for i := 0; i < Passes; i++ { total += i }; return total }"
	const swapped = "func Fixed() int { total := 0; for i := 0; Passes > i; i++ { total += i }; return total }"
	const indexed = "func Fixed() int { total := 0; for i := range Passes { total += i }; return total }"
	const bare = "func Fixed() int { total := 0; for range Passes { total++ }; return total }"
	for _, testCase := range []struct{ decl, fn string }{
		{"const Passes = 2 * 4", counted},
		{"const Passes = 2 * 4", swapped},
		{"const Passes int = 8", counted},
		{"type count = int\nconst Passes count = 8", counted},
		{"const Passes = 2 * 4", indexed},
		{"const Passes int = 8", indexed},
		{"const Passes = 0", counted},
		{"const Passes = 0", bare},
		{"const Passes = 9223372036854775807", bare},
	} {
		src := decl(testCase.decl, testCase.fn)
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("%s: %v", testCase.decl, report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "Fixed"),
			"loop":        resultAt(t, report, src, "for "),
		} {
			if got := describeBound(result); got != establishedBound {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					testCase.decl, label, got, establishedBound, result.Reason)
			}
			if len(result.Time.Evidence) == 0 {
				t.Errorf("%s %s: a supported bound carries no evidence", testCase.decl, label)
			}
			if len(result.Time.Assumptions) != 0 || carriesAForeignFact(result) {
				t.Errorf("%s %s: unexpected assumptions or additional facts: %+v",
					testCase.decl, label, result)
			}
		}
	}
}

// TestFixedCountNamedLimitRefusals covers the named limit's near misses. A bound that
// is not a nonnegative untyped int or int constant leaves both the loop and the
// declaration unknown: a negative, a rune, a float, a wider integer type, a name a
// local or parameter shadows, a dynamic variable, inline arithmetic at the bound and a
// write to the index. Every case states its own typing, so the well typed refusals are
// checked as such and the two spellings the checker refuses on its own — a typed wider
// constant at a guard and a count too large for int — stay apart as ill typed.
func TestFixedCountNamedLimitRefusals(t *testing.T) {
	const counted = "func Fixed() int { total := 0; for i := 0; i < Passes; i++ { total += i }; return total }"
	const indexed = "func Fixed() int { total := 0; for i := range Passes { total += i }; return total }"
	const bare = "func Fixed() int { total := 0; for range Passes { total++ }; return total }"
	for _, testCase := range []struct {
		decl, fn string
		illTyped bool
	}{
		{"const Passes = -8", counted, false},
		{"const Passes = -8", indexed, false},
		{"const Passes = -8", bare, false},
		{"const Passes = 'a'", counted, false},
		{"const Passes = 'a'", bare, false},
		{"const Passes = 8.0", counted, false},
		{"const Passes = 8.0", bare, true},
		{"const Passes int64 = 8", counted, true},
		{"const Passes int64 = 8", bare, false},
		{"const Passes = 9223372036854775808", counted, true},
		{"const Passes = 9223372036854775808", bare, true},
		// A parameter and a local each shadow the package constant at the bound, so
		// neither header names a count. The two-parameter declarations state no other
		// proof, and the shadowing local keeps the bare form well typed.
		{"const Passes = 8", "func Fixed(Passes, spare int) int { total := 0; for i := 0; i < Passes; i++ { total += i }; return total }", false},
		{"const Passes = 8", "func Fixed() int { Passes := 3; total := 0; for range Passes { total++ }; return total }", false},
		{"", "func Fixed(limit, spare int) int { total := 0; for i := 0; i < limit; i++ { total += i }; return total }", false},
		{"", "func Fixed() int { total := 0; for i := 0; i < 2 * 4; i++ { total += i }; return total }", false},
		{"", "func Fixed() int { total := 0; for range 2 * 4 { total++ }; return total }", false},
		{"const Passes = 8", "func Fixed() int { total := 0; for i := 0; i < Passes; i++ { i = 0; total += i }; return total }", false},
		{"const Passes = 8", "func Fixed() int { total := 0; for i := range Passes { i = 0; total += i }; return total }", false},
	} {
		src := decl(testCase.decl, testCase.fn)
		report, _ := analyzeSource(t, src)
		if report.IllTyped != testCase.illTyped {
			t.Errorf("%s %s: ill typed = %t, want %t: %v", testCase.decl, testCase.fn,
				report.IllTyped, testCase.illTyped, report.TypeErrors)
		}
		for label, result := range map[string]analysis.Result{
			"declaration": declarationOf(t, report, "Fixed"),
			"loop":        resultAt(t, report, src, "for "),
		} {
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					testCase.decl, label, got, boundUnknown, result.Reason)
			}
		}
	}
}

// TestFixedBodyCountdownInner covers the descending fixed inner loop: the sole
// statement of a slice traversal's body counts down from a fixed start through
// one of the four positive guards and one of the three one-step decrements.
// Each supported row keeps the traversal's own linear proof, the inner loop's
// established Θ(1) per entry and its cumulative work, and words the descent in
// the inner loop's own evidence — never the ascending index's wording.
func TestFixedBodyCountdownInner(t *testing.T) {
	const prefix = "func F(xs []int)int{total:=0;"
	for _, testCase := range []struct{ body, inner string }{
		{"for _,v:=range xs {for i:=4;i>0;i-- {total+=i*v}}", "for i:=4"},
		{"for _,v:=range xs {for i:=4;0<i;i-- {total+=i*v}}", "for i:=4"},
		{"for _,v:=range xs {for i:=4;i>=1;i-- {total+=i*v}}", "for i:=4"},
		{"for _,v:=range xs {for i:=4;1<=i;i-- {total+=i*v}}", "for i:=4"},
		{"for _,v:=range xs {for i:=4;i>0;i-=1 {total+=i*v}}", "for i:=4"},
		{"for _,v:=range xs {for i:=4;i>0;i=i-1 {total+=i*v}}", "for i:=4"},
		// Zero is a fixed inner start too: the block never runs and the entry
		// still pays its setup, so the outer scan keeps its own count.
		{"for _,v:=range xs {for i:=0;i>0;i-- {total+=i*v}}", "for i:=0"},
		// A named constant fixes the start the same way a literal does.
		{"for _,v:=range xs {for i:=Passes;i>0;i-- {total+=i*v}}", "for i:=Passes"},
		// The guard stops the index at zero, so the largest start cannot wrap.
		{"for _,v:=range xs {for i:=9223372036854775807;i>0;i-- {total+=i*v}}", "for i:=9223372036854775807"},
	} {
		src := decl("const Passes = 2", prefix+testCase.body+";return total}")
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		f := declarationOf(t, report, "F")
		outer := resultAt(t, report, src, "for ")
		inner := resultAt(t, report, src, testCase.inner)
		if describeBound(f) != linearBound || carriesAForeignFact(f) || len(f.Time.Evidence) == 0 ||
			len(f.Time.Assumptions) != 0 {
			t.Fatalf("%s: declaration: %+v", testCase.body, f)
		}
		if describeBound(outer) != linearBound || outer.Trips == nil || outer.Trips.Dimension != f.Time.Dimension ||
			len(outer.Time.Evidence) == 0 || len(outer.Time.Assumptions) != 0 ||
			outer.Cumulative != nil || outer.NestedRanges != nil || outer.Space != nil {
			t.Fatalf("%s: traversal: %+v", testCase.body, outer)
		}
		if !strings.Contains(strings.Join(outer.Trips.Evidence, " "), "fixed-count") {
			t.Errorf("%s: traversal evidence: %v", testCase.body, outer.Trips.Evidence)
		}
		work := inner.Cumulative
		if describeBound(inner) != establishedBound || work == nil || work.Count != "n" ||
			work.Expression != "n" || inner.Trips != nil || inner.NestedRanges != nil || inner.Space != nil ||
			len(inner.Time.Assumptions) != 0 {
			t.Fatalf("%s: counted loop: %+v, work: %+v", testCase.body, inner, work)
		}
		evidence := strings.Join(inner.Time.Evidence, " ")
		if !strings.Contains(evidence, "decreases by one") || strings.Contains(evidence, "increases by one") ||
			strings.Contains(evidence, "starts at zero") {
			t.Errorf("%s: the inner loop does not word its descent: %s", testCase.body, evidence)
		}
	}
}

// TestFixedBodyCountdownRefusals states what the descending inner loop declines:
// a post that ascends, an ascending guard over a descending start, a guard that
// is not exactly the positive integers, a stride other than one, a dynamic or
// shadowed start, a write to the index, and a float start the checker refuses on
// its own. Every well typed row keeps the whole proof out: the declaration, the
// outer traversal and the inner loop stay unknown.
func TestFixedBodyCountdownRefusals(t *testing.T) {
	const prefix = "func F(xs []int,limit int)int{total:=0;"
	for _, testCase := range []struct {
		body     string
		inner    string
		illTyped bool
	}{
		{"for _,v:=range xs {for i:=4;i>0;i++ {total+=i*v}}", "for i:=4", false},
		{"for _,v:=range xs {for i:=0;i<4;i-- {total+=i*v}}", "for i:=0", false},
		{"for _,v:=range xs {for i:=4;i>1;i-- {total+=i*v}}", "for i:=4", false},
		{"for _,v:=range xs {for i:=4;i>=0;i-- {total+=i*v}}", "for i:=4", false},
		{"for _,v:=range xs {for i:=4;i>0;i-=2 {total+=i*v}}", "for i:=4", false},
		{"for _,v:=range xs {for i:=limit;i>0;i-- {total+=i*v}}", "for i:=limit", false},
		{"for _,v:=range xs {for i:=4;i>0;i-- {i=0;total+=i*v}}", "for i:=4", false},
		{"Passes:=2;for _,v:=range xs {for i:=Passes;i>0;i-- {total+=i*v}}", "for i:=Passes", false},
		{"for _,v:=range xs {for i:=4.0;i>0;i-- {total+=i*v}}", "for i:=4.0", true},
	} {
		src := decl("const Passes = 2", prefix+testCase.body+";return total}")
		report, _ := analyzeSource(t, src)
		if report.IllTyped != testCase.illTyped {
			t.Errorf("%s: type diagnostics = %v, want ill-typed %v", testCase.body,
				report.TypeErrors, testCase.illTyped)
		}
		f := declarationOf(t, report, "F")
		loop := resultAt(t, report, src, "for ")
		if f.Supported() || len(f.Time.Assumptions) != 0 || loop.Supported() || loop.Trips != nil ||
			loop.Cumulative != nil ||
			!strings.Contains(loop.Reason, "the total cost of this range loop is not established") {
			t.Errorf("%s: unexpected declaration or loop proof: %s / %s", testCase.body, f.Reason, loop.Reason)
		}
		inner := resultAt(t, report, src, testCase.inner)
		if describeBound(inner) != boundUnknown || inner.Trips != nil || inner.Cumulative != nil ||
			inner.Space != nil || len(inner.Time.Assumptions) != 0 {
			t.Errorf("%s: the inner loop leaked a proof: %+v", testCase.body, inner)
		}
	}
}

// faultyCountDeclines states what one declaration block costs a loop whose bound is
// the named constant. A declaration the checker reported a problem in states no
// count, and neither does a constant derived from one, so the loop and the whole
// declaration stay unknown with the ordinary unknown for a loop and no assumption or
// additional fact beside them. A clean declaration in the same block keeps the proof.
func faultyCountDeclines(t *testing.T, label string, decls []string, bound, want string) {
	t.Helper()
	src := decl(append(append([]string{}, decls...),
		"func Fixed() int { total := 0; for i := 0; i < "+bound+"; i++ { total += i }; return total }")...)
	report, _ := analyzeSource(t, src)
	declaration, loop := declarationOf(t, report, "Fixed"), resultAt(t, report, src, "for i := 0;")
	if got := describeBound(declaration); got != want {
		t.Errorf("%s: declaration = %s, want %s\n  reason: %s", label, got, want, declaration.Reason)
	}
	if got := describeBound(loop); got != want {
		t.Errorf("%s: loop = %s, want %s\n  reason: %s", label, got, want, loop.Reason)
	}
	if want == boundUnknown {
		if !strings.Contains(loop.Reason, "could not prove this loop's total cost") {
			t.Errorf("%s: the loop keeps no ordinary unknown for a loop: %q", label, loop.Reason)
		}
	}
	for name, result := range map[string]analysis.Result{"declaration": declaration, "loop": loop} {
		if len(result.Time.Assumptions) != 0 || carriesAForeignFact(result) {
			t.Errorf("%s: %s carries an assumption or an unrelated fact: %+v", label, name, result)
		}
		if want != boundUnknown && len(result.Time.Evidence) == 0 {
			t.Errorf("%s: %s: a supported bound carries no evidence", label, name)
		}
	}
}

// TestFixedCountFaultyConstantDeclines covers the count a faulty declaration cannot
// state, in one file.
//
// Reasoning: go/types keeps a usable object and value for a package name the source
// declares twice and still reports the redeclaration for, so the recovered figure
// would otherwise certify a fixed loop over a program that does not compile. The
// reader of a count therefore declines that constant and every constant derived from
// it. The control rows show the refusal is the declaration's fault and not the shape:
// a literal bound, an independent valid declaration beside the conflict, a clean
// derived constant and a valid iota grouping all keep the proof, and a local that
// shadows the name is still resolved to the local.
func TestFixedCountFaultyConstantDeclines(t *testing.T) {
	const conflict = "const Passes = 4\nconst Passes = 0"
	for _, testCase := range []struct {
		label string
		decls []string
		bound string
		want  string
	}{
		{"a clean declaration", []string{"const Passes = 4"}, "Passes", establishedBound},
		{"a conflicting redeclaration", []string{conflict}, "Passes", boundUnknown},
		{"the conflict in the other order", []string{"const Passes = 0\nconst Passes = 4"}, "Passes", boundUnknown},
		{"a sibling variable", []string{"const Passes = 4\nvar Passes = 0"}, "Passes", boundUnknown},
		{"a duplicate that agrees", []string{"const Passes = 4\nconst Passes = 4"}, "Passes", boundUnknown},
		{"a count derived from the conflict", []string{conflict + "\nconst Steps = Passes + 1"}, "Steps", boundUnknown},
		{"a chain of derived counts", []string{conflict + "\nconst Steps = Passes + 1\nconst More = Steps * 2"},
			"More", boundUnknown},
		// The controls: none of these reads the faulty declaration.
		{"an unrelated literal beside the conflict", []string{conflict}, "4", establishedBound},
		{"an independent declaration beside the conflict", []string{conflict + "\nconst Other = 4"},
			"Other", establishedBound},
		{"a clean derived constant", []string{"const Passes = 4\nconst Steps = Passes + 1"}, "Steps", establishedBound},
		{"a valid iota grouping", []string{"const (\n\tZero = iota\n\tPasses = 4\n)"}, "Passes", establishedBound},
		// The grouped forms: an implicit repetition states no value of its own, so it
		// repeats the group's first value and inherits its conflict, while a clean
		// value beside a faulty one in the same group keeps its proof.
		{"an implicit repetition of the conflict",
			[]string{conflict + "\nconst (\n\tFirst = Passes + iota\n\tSteps\n)"}, "Steps", boundUnknown},
		{"a clean implicit repetition",
			[]string{"const (\n\tBase = 4\n\tSteps = Base + iota\n\tMore\n)"}, "More", establishedBound},
		{"a clean value beside a faulty one in one group",
			[]string{conflict + "\nconst (\n\tBad = Passes + 1\n\tClean = 7\n)"}, "Clean", establishedBound},
	} {
		faultyCountDeclines(t, testCase.label, testCase.decls, testCase.bound, testCase.want)
	}
	// A local declaration that hides the name resolves to the local, so the refusal
	// follows the checker's object and never the spelling: the loop states the local
	// constant's count exactly as it would in a package with no conflict at all.
	src := decl(conflict,
		"func Fixed() int { const Passes = 4; total := 0; for i := 0; i < Passes; i++ { total += i }; return total }")
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Fixed")); got != establishedBound {
		t.Errorf("a hiding local constant: bound = %s, want %s\n  reason: %s",
			got, establishedBound, declarationOf(t, report, "Fixed").Reason)
	}
}

// TestFixedCountFaultyConstantSiblings covers one multi-name declaration beside the
// conflict: the value that reads the faulty constant declines, and the independent
// value declared beside it in the same spec keeps its proof. The refusal follows the
// value expression each name declares, never the whole declaration.
func TestFixedCountFaultyConstantSiblings(t *testing.T) {
	src := decl("const Passes = 4\nconst Passes = 0\nconst Bad, Clean = Passes + 1, 7",
		"func Faulty() int { total := 0; for i := 0; i < Bad; i++ { total += i }; return total }",
		"func Kept() int { total := 0; for i := 0; i < Clean; i++ { total += i }; return total }")
	report, _ := analyzeSource(t, src)
	for _, testCase := range []struct{ name, want string }{
		{"Faulty", boundUnknown},
		{"Kept", establishedBound},
	} {
		result := declarationOf(t, report, testCase.name)
		if got := describeBound(result); got != testCase.want {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", testCase.name, got, testCase.want, result.Reason)
		}
	}
}

// TestFixedCountInvalidValueListDeclines covers a value list the names cannot map.
//
// Reasoning: one value never declares several names and one name never takes
// several values, so a list of any other length states no count for any name the
// spec declares, even where the checker recovered an int value for the first of
// them and still holds a usable object for it. The checker names only the name or
// the value the list miscounts, so the reader of a count declines the whole spec
// rather than the one name the diagnostic touched. A clean spec beside an invalid
// one keeps its proof: the refusal is that spec's list, never the group or the file.
func TestFixedCountInvalidValueListDeclines(t *testing.T) {
	const shortList = "const Passes, Extra = 4"
	const longList = "const Passes = 4, 8"
	const shortRepetition = "const (\n\tBase = 4\n\tSteps, More\n)"
	for _, testCase := range []struct {
		label string
		decls []string
		bound string
		want  string
	}{
		{"one value for two names", []string{shortList}, "Passes", boundUnknown},
		{"the peer of the short list", []string{shortList}, "Extra", boundUnknown},
		{"one name for two values", []string{longList}, "Passes", boundUnknown},
		{"a repetition with too many names", []string{shortRepetition}, "Steps", boundUnknown},
		{"the other name of that repetition", []string{shortRepetition}, "More", boundUnknown},
		{"a clean spec beside the short list", []string{"const Base = 4", shortList}, "Base", establishedBound},
		{"a clean group beside the short repetition", []string{"const (\n\tClean = 4\n)", shortRepetition},
			"Clean", establishedBound},
	} {
		faultyCountDeclines(t, testCase.label, testCase.decls, testCase.bound, testCase.want)
	}
}

// TestFixedCountSharedValueListDeclines covers one value list that serves several
// names and reads several constants, with a repetition of it beside the group.
//
// Reasoning: an implicit repetition shares the expression node of the value it
// repeats, so one list declares every name of the group at its own ordinal. The
// list here reads two constants, one of them faulty through the conflict and the
// other faulty by derivation from it, so both the list's own names and the
// repetition's decline; the clean ordinal beside them and its repetition read only
// a literal and keep their proofs.
func TestFixedCountSharedValueListDeclines(t *testing.T) {
	const group = "const Passes = 4\nconst Passes = 0\nconst Steps = Passes * 2\n" +
		"const (\n\tBad, Good = Passes + Steps, 7\n\tMore, Kept\n)"
	for _, testCase := range []struct{ bound, want string }{
		{"Bad", boundUnknown},
		{"More", boundUnknown},
		{"Good", establishedBound},
		{"Kept", establishedBound},
	} {
		faultyCountDeclines(t, "a shared value list at "+testCase.bound, []string{group}, testCase.bound, testCase.want)
	}
}

// TestFixedCountFaultyConstantAcrossFiles covers the same refusal in a package
// selection, where the conflicting declarations and the loop sit in different files
// and the check order is by path rather than by the caller's order.
//
// Reasoning: the recovered object is the checker's, not the file's, so a caller in a
// third file must see a fault declared in either of the other two. A conflict is
// diagnosed at both declaration names — once as the redeclaration and once as the
// other declaration — so each declaration file owns one diagnostic and the caller
// owns none, and the caller's loop keeps the ordinary unknown for a loop rather
// than the refusal a problem inside its own subtree would carry.
func TestFixedCountFaultyConstantAcrossFiles(t *testing.T) {
	const counted = "func Fixed() int { total := 0; for i := 0; i < Passes; i++ { total += i }; return total }"
	const derived = "const Steps = Passes + 1\n" +
		"func Fixed() int { total := 0; for i := 0; i < Steps; i++ { total += i }; return total }"
	const repeated = "const (\n\tFirst = Passes + iota\n\tSteps\n)\n" +
		"func Fixed() int { total := 0; for i := 0; i < Steps; i++ { total += i }; return total }"
	const independent = "const Other = 4\n" +
		"func Fixed() int { total := 0; for i := 0; i < Other; i++ { total += i }; return total }"
	for _, testCase := range []struct {
		label   string
		first   string
		sibling string
		use     string
		anchor  string
		want    string
	}{
		{label: "the conflict split across two files", first: "const Passes = 4", sibling: "const Passes = 0",
			use: counted, anchor: "for i := 0; i < Passes;", want: boundUnknown},
		{label: "the conflict in the other order", first: "const Passes = 0", sibling: "const Passes = 4",
			use: counted, anchor: "for i := 0; i < Passes;", want: boundUnknown},
		{label: "a count derived across files", first: "const Passes = 4", sibling: "const Passes = 0",
			use: derived, anchor: "for i := 0; i < Steps;", want: boundUnknown},
		{label: "an implicit repetition across files", first: "const Passes = 4", sibling: "const Passes = 0",
			use: repeated, anchor: "for i := 0; i < Steps;", want: boundUnknown},
		// The control: an independent valid declaration beside the conflict keeps its
		// proof even though the two declaration files still own their diagnostics.
		{label: "an independent declaration beside the conflict", first: "const Passes = 4", sibling: "const Passes = 0",
			use: independent, anchor: "for i := 0; i < Other;", want: establishedBound},
	} {
		t.Run(testCase.label, func(t *testing.T) {
			snaps := []source.Snapshot{
				packageInput("a.go", testCase.first),
				packageInput("b.go", testCase.sibling),
				packageInput("c.go", testCase.use),
			}
			files, set := syntax.DiscoverTogether(snaps)
			group := files
			for range 2 {
				reports := packageReports(t, group, set)
				byPath := map[string]analysis.Report{}
				for _, report := range reports {
					byPath[report.Path] = report
				}
				// Each declaration file owns one diagnostic of the conflict and the
				// caller file owns none in any row, so the fault is attributed to the
				// files that declare it and never to the caller.
				for _, path := range []string{"/fixtures/a.go", "/fixtures/b.go"} {
					if !byPath[path].IllTyped {
						t.Errorf("%s: %s owns no declaration diagnostic: %v", testCase.label, path,
							byPath[path].TypeErrors)
					}
				}
				caller := byPath["/fixtures/c.go"]
				if caller.IllTyped {
					t.Errorf("the caller file owns a diagnostic it does not carry: %v", caller.TypeErrors)
				}
				declaration := declarationOf(t, caller, "Fixed")
				if got := describeBound(declaration); got != testCase.want {
					t.Errorf("declaration = %s, want %s\n  reason: %s", got, testCase.want, declaration.Reason)
				}
				if testCase.want == boundUnknown {
					// The refusal is the count's, not a problem inside the loop's own
					// subtree, so the loop keeps the ordinary unknown for a loop.
					loop := resultAt(t, caller, string(snaps[2].Data), testCase.anchor)
					if describeBound(loop) != boundUnknown ||
						!strings.Contains(loop.Reason, "could not prove this loop's total cost") {
						t.Errorf("the loop keeps no ordinary unknown for a loop: %s / %q",
							describeBound(loop), loop.Reason)
					}
				}
				slices.Reverse(group)
			}
		})
	}
}

// TestFixedCountFaultyConstantSiblingsAcrossFiles covers the multi-name case across a
// package selection: the conflict sits in the sibling files and one declaration in
// the second of them declares a faulty value beside an independent one. Only the
// faulty value declines, the caller file owns no diagnostic, and the check order is
// by path rather than by the caller's order.
func TestFixedCountFaultyConstantSiblingsAcrossFiles(t *testing.T) {
	snaps := []source.Snapshot{
		packageInput("a.go", "const Passes = 4"),
		packageInput("b.go", "const Passes = 0\nconst Bad, Clean = Passes + 1, 7"),
		packageInput("c.go", "func Faulty() int { total := 0; for i := 0; i < Bad; i++ { total += i }; return total }\n"+
			"func Kept() int { total := 0; for i := 0; i < Clean; i++ { total += i }; return total }"),
	}
	files, set := syntax.DiscoverTogether(snaps)
	group := files
	for range 2 {
		reports := packageReports(t, group, set)
		byPath := map[string]analysis.Report{}
		for _, report := range reports {
			byPath[report.Path] = report
		}
		for _, path := range []string{"/fixtures/a.go", "/fixtures/b.go"} {
			if !byPath[path].IllTyped {
				t.Errorf("%s owns no declaration diagnostic: %v", path, byPath[path].TypeErrors)
			}
		}
		caller := byPath["/fixtures/c.go"]
		if caller.IllTyped {
			t.Errorf("the caller file owns a diagnostic it does not carry: %v", caller.TypeErrors)
		}
		for _, testCase := range []struct{ name, want string }{
			{"Faulty", boundUnknown},
			{"Kept", establishedBound},
		} {
			result := declarationOf(t, caller, testCase.name)
			if got := describeBound(result); got != testCase.want {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", testCase.name, got, testCase.want, result.Reason)
			}
		}
		slices.Reverse(group)
	}
}
